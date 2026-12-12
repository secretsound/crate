package scanner

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/ipv4"
)

// Found is a scanner announced over mDNS.
type Found struct {
	Name    string `json:"name"`
	Model   string `json:"model,omitempty"`
	Address string `json:"address"`
}

var mdnsAddr = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

var browseNames = []string{"_uscan._tcp.local.", "_uscans._tcp.local."}

// Discover browses the local network for _uscan._tcp and _uscans._tcp
// services for the given time. It needs multicast to reach the network, so
// it finds nothing from a container on the default Docker bridge; add scanners
// by address there.
func Discover(ctx context.Context, wait time.Duration) ([]Found, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()

	records := make(chan dns.RR, 256)
	opened := 0
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagMulticast == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
		if err != nil {
			continue
		}
		pc := ipv4.NewPacketConn(conn)
		if err := pc.SetMulticastInterface(&ifi); err != nil {
			conn.Close()
			continue
		}
		_ = pc.SetMulticastTTL(1)
		opened++
		go listen(ctx, conn, records)
		for _, n := range browseNames {
			query(conn, n, dns.TypePTR)
		}
		// Retry once: the first packet is often lost while the interface wakes up.
		go func() {
			select {
			case <-ctx.Done():
			case <-time.After(wait / 3):
				for _, n := range browseNames {
					query(conn, n, dns.TypePTR)
				}
			}
		}()
	}
	if opened == 0 {
		return []Found{}, nil
	}
	var all []dns.RR
	for {
		select {
		case rr := <-records:
			all = append(all, rr)
			continue
		case <-ctx.Done():
		}
		break
	}
	return Assemble(all), nil
}

func listen(ctx context.Context, conn *net.UDPConn, out chan<- dns.RR) {
	go func() { <-ctx.Done(); conn.Close() }()
	buf := make([]byte, 9000)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		var m dns.Msg
		if m.Unpack(buf[:n]) != nil || !m.Response {
			continue
		}
		for _, rr := range append(append([]dns.RR{}, m.Answer...), m.Extra...) {
			select {
			case out <- rr:
			default:
			}
		}
	}
}

// query sends a legacy-unicast mDNS question (source port other than 5353),
// to which responders must reply directly to us.
func query(conn *net.UDPConn, name string, qtype uint16) {
	m := new(dns.Msg)
	m.SetQuestion(name, qtype)
	m.RecursionDesired = false
	b, err := m.Pack()
	if err != nil {
		return
	}
	_, _ = conn.WriteToUDP(b, mdnsAddr)
}

// Assemble turns mDNS records into scanners. Instances without a usable
// address (no SRV or no A record for the target) are skipped.
func Assemble(rrs []dns.RR) []Found {
	type inst struct {
		tls    bool
		target string
		port   int
		txt    map[string]string
	}
	insts := map[string]*inst{}
	addrs := map[string]net.IP{}
	get := func(name string) *inst {
		if insts[name] == nil {
			insts[name] = &inst{txt: map[string]string{}}
		}
		return insts[name]
	}
	order := []string{}
	for _, rr := range rrs {
		switch v := rr.(type) {
		case *dns.PTR:
			svc := strings.ToLower(v.Hdr.Name)
			if svc != browseNames[0] && svc != browseNames[1] {
				continue
			}
			if insts[v.Ptr] == nil {
				order = append(order, v.Ptr)
			}
			get(v.Ptr).tls = svc == browseNames[1]
		case *dns.SRV:
			i := get(v.Hdr.Name)
			i.target, i.port = strings.ToLower(v.Target), int(v.Port)
		case *dns.TXT:
			i := get(v.Hdr.Name)
			for _, kv := range v.Txt {
				if k, val, ok := strings.Cut(kv, "="); ok {
					i.txt[strings.ToLower(k)] = val
				}
			}
		case *dns.A:
			addrs[strings.ToLower(v.Hdr.Name)] = v.A
		}
	}
	out := []Found{}
	seen := map[string]bool{}
	for _, name := range order {
		i := insts[name]
		ip := addrs[i.target]
		if i.target == "" || ip == nil || i.port == 0 {
			continue
		}
		scheme := "http"
		if i.tls {
			scheme = "https"
		}
		path := strings.Trim(i.txt["rs"], "/")
		if path == "" {
			path = "eSCL"
		}
		addr := scheme + "://" + net.JoinHostPort(ip.String(), strconv.Itoa(i.port)) + "/" + path
		if seen[addr] {
			continue
		}
		seen[addr] = true
		label := name
		if parts := dns.SplitDomainName(name); len(parts) > 0 {
			label = unescapeLabel(parts[0])
		}
		out = append(out, Found{Name: label, Model: i.txt["ty"], Address: addr})
	}
	return out
}

// unescapeLabel undoes the \032-style escapes miekg/dns uses in labels.
func unescapeLabel(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && isDigit(s[i+1]) && isDigit(s[i+2]) && isDigit(s[i+3]) {
			n, _ := strconv.Atoi(s[i+1 : i+4])
			b.WriteByte(byte(n))
			i += 3
			continue
		}
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
