// Package proxy implements reverse proxy awareness: which peers are trusted
// to set X-Forwarded-* headers, the real client address, scheme and host
// behind them, and the identity headers of forward-auth proxies (Authelia,
// Authentik, oauth2-proxy, ...).
//
// Untrusted peers can never influence any of it: the middleware strips every
// forwarded and identity header from requests that do not come from a
// trusted proxy.
package proxy

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"

	"github.com/crate-docs/crate/internal/sysconf"
)

type ctxKey struct{}

// Info describes how a request reached the server.
type Info struct {
	// Trusted reports that the direct peer is a configured trusted proxy.
	Trusted bool
	// Peer is the direct TCP peer.
	Peer netip.Addr
	// Client is the effective client address.
	Client netip.Addr
	// HTTPS is the effective scheme.
	HTTPS bool
}

// From returns the Info recorded by Middleware (zero value when absent).
func From(ctx context.Context) Info {
	i, _ := ctx.Value(ctxKey{}).(Info)
	return i
}

// Settings is the immutable snapshot the middleware works from.
type Settings struct {
	Trusted     []netip.Prefix
	ForwardAuth sysconf.ForwardAuthConfig
}

// Settings builds a snapshot from stored configuration. Invalid entries are
// skipped (sysconf validates on write).
func NewSettings(c sysconf.ProxyConfig) *Settings {
	s := &Settings{ForwardAuth: c.ForwardAuth}
	for _, raw := range c.TrustedProxies {
		if p, err := sysconf.ParseProxy(raw); err == nil {
			s.Trusted = append(s.Trusted, p)
		}
	}
	return s
}

// IsTrusted reports whether addr is inside a trusted network.
func (s *Settings) IsTrusted(addr netip.Addr) bool {
	addr = addr.Unmap()
	for _, p := range s.Trusted {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// Handler applies the proxy settings, which can change at runtime.
type Handler struct {
	cur atomic.Pointer[Settings]
}

// New returns a Handler with the given initial configuration.
func New(c sysconf.ProxyConfig) *Handler {
	h := &Handler{}
	h.Update(c)
	return h
}

// Update swaps in new configuration.
func (h *Handler) Update(c sysconf.ProxyConfig) { h.cur.Store(NewSettings(c)) }

// Settings returns the current snapshot.
func (h *Handler) Settings() *Settings { return h.cur.Load() }

// forwardedHeaders are removed from requests of untrusted peers.
var forwardedHeaders = []string{
	"X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Host", "X-Forwarded-Port",
	"X-Forwarded-Prefix", "X-Real-Ip", "Forwarded", "X-Forwarded-Ssl", "Front-End-Https",
}

// Middleware normalizes the request according to the trusted proxy list.
//
// For a trusted peer, RemoteAddr becomes the client address taken from
// X-Forwarded-For (the right-most address that is not itself a trusted
// proxy), Host follows X-Forwarded-Host and X-Forwarded-Proto is reduced to
// http or https. For any other peer the forwarded and identity headers are
// removed, so downstream code that reads them is safe by construction.
func (h *Handler) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := h.cur.Load()
		peer := peerAddr(r.RemoteAddr)
		info := Info{Peer: peer, Client: peer, HTTPS: r.TLS != nil}
		if peer.IsValid() && s.IsTrusted(peer) {
			info.Trusted = true
			if c := clientFromXFF(r.Header.Values("X-Forwarded-For"), s); c.IsValid() {
				info.Client = c
				r.RemoteAddr = net.JoinHostPort(c.String(), "0")
			}
			switch strings.ToLower(strings.TrimSpace(firstValue(r.Header.Get("X-Forwarded-Proto")))) {
			case "https":
				info.HTTPS = true
				r.Header.Set("X-Forwarded-Proto", "https")
			case "http":
				r.Header.Set("X-Forwarded-Proto", "http")
			default:
				r.Header.Del("X-Forwarded-Proto")
			}
			if info.HTTPS && r.TLS == nil {
				r.Header.Set("X-Forwarded-Proto", "https")
			}
			if host := validHost(firstValue(r.Header.Get("X-Forwarded-Host"))); host != "" {
				r.Host = host
			}
		} else {
			for _, name := range forwardedHeaders {
				r.Header.Del(name)
			}
			if info.HTTPS {
				r.Header.Set("X-Forwarded-Proto", "https")
			}
			for _, name := range s.identityHeaders() {
				r.Header.Del(name)
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, info)))
	})
}

func (s *Settings) identityHeaders() []string {
	fa := s.ForwardAuth
	return []string{fa.UserHeader, fa.EmailHeader, fa.GroupsHeader}
}

// Identity is a user asserted by a forward-auth proxy.
type Identity struct {
	Username string
	Email    string
	Groups   []string
}

// InGroup reports whether the identity lists group (case-insensitive).
func (i Identity) InGroup(group string) bool {
	for _, g := range i.Groups {
		if strings.EqualFold(g, group) {
			return true
		}
	}
	return false
}

// ForwardAuth extracts the identity asserted by the proxy. It returns false
// unless forward auth is enabled, the request came from a trusted proxy and
// the user header is set.
func (h *Handler) ForwardAuth(r *http.Request) (Identity, bool) {
	s := h.cur.Load()
	fa := s.ForwardAuth
	if !fa.Enabled || !From(r.Context()).Trusted {
		return Identity{}, false
	}
	user := strings.TrimSpace(r.Header.Get(fa.UserHeader))
	if user == "" || len(user) > 200 {
		return Identity{}, false
	}
	id := Identity{Username: user, Email: strings.TrimSpace(r.Header.Get(fa.EmailHeader))}
	for _, g := range strings.FieldsFunc(r.Header.Get(fa.GroupsHeader), func(c rune) bool { return c == ',' || c == '|' || c == ';' }) {
		if g = strings.TrimSpace(g); g != "" {
			id.Groups = append(id.Groups, g)
		}
	}
	return id, true
}

// HTTPS reports whether the request reached the proxy (or us) over TLS.
func HTTPS(r *http.Request) bool {
	if i := From(r.Context()); i.Peer.IsValid() {
		return i.HTTPS
	}
	return r.TLS != nil
}

func peerAddr(remote string) netip.Addr {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	a, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap().WithZone("")
}

// clientFromXFF walks X-Forwarded-For from the right, skipping trusted
// proxies, and returns the first other address. When every hop is trusted
// the left-most address is the client.
func clientFromXFF(values []string, s *Settings) netip.Addr {
	var hops []netip.Addr
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			a, err := netip.ParseAddr(strings.Trim(part, "[]"))
			if err != nil {
				// "ip:port" form.
				if ap, err2 := netip.ParseAddrPort(part); err2 == nil {
					a = ap.Addr()
				} else {
					// Garbage in the chain: nothing to the left of it can be trusted.
					hops = hops[:0]
					continue
				}
			}
			hops = append(hops, a.Unmap().WithZone(""))
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		if !s.IsTrusted(hops[i]) {
			return hops[i]
		}
	}
	if len(hops) > 0 {
		return hops[0]
	}
	return netip.Addr{}
}

func firstValue(v string) string {
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

// validHost accepts host or host:port and rejects anything else, so a
// forwarded host can never smuggle a path or credentials.
func validHost(h string) string {
	if h == "" || len(h) > 255 {
		return ""
	}
	for _, r := range h {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '-', r == ':', r == '[', r == ']':
		default:
			return ""
		}
	}
	return h
}
