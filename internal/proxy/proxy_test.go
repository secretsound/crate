package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/sysconf"
)

func cfg(trusted ...string) sysconf.ProxyConfig {
	c := sysconf.Default().Proxy
	c.TrustedProxies = trusted
	return c
}

// run sends a request from remote with headers through the middleware and
// returns what the downstream handler saw.
func run(t *testing.T, c sysconf.ProxyConfig, remote string, hdr map[string]string) (*http.Request, Info) {
	t.Helper()
	var seen *http.Request
	var info Info
	h := New(c).Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, info = r, From(r.Context())
	}))
	req := httptest.NewRequest("GET", "http://crate.local/x", nil)
	req.RemoteAddr = remote
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return seen, info
}

func TestUntrustedPeerHeadersAreStripped(t *testing.T) {
	r, info := run(t, cfg(), "203.0.113.9:5555", map[string]string{
		"X-Forwarded-For": "1.2.3.4", "X-Forwarded-Proto": "https", "X-Forwarded-Host": "evil.example",
		"Remote-User": "admin", "Remote-Groups": "admins",
	})
	if info.Trusted || r.RemoteAddr != "203.0.113.9:5555" {
		t.Fatalf("peer must not be trusted: %+v %s", info, r.RemoteAddr)
	}
	for _, h := range []string{"X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Host", "Remote-User", "Remote-Groups"} {
		if r.Header.Get(h) != "" {
			t.Errorf("%s survived for an untrusted peer", h)
		}
	}
	if r.Host != "crate.local" || info.HTTPS {
		t.Errorf("host/scheme changed: %q https=%v", r.Host, info.HTTPS)
	}
}

func TestTrustedPeerClientSchemeHost(t *testing.T) {
	r, info := run(t, cfg("10.0.0.0/8"), "10.1.2.3:4000", map[string]string{
		"X-Forwarded-For": "198.51.100.7, 10.9.9.9", "X-Forwarded-Proto": "https", "X-Forwarded-Host": "docs.example.org",
	})
	if !info.Trusted || !info.HTTPS {
		t.Fatalf("expected trusted https, got %+v", info)
	}
	if got := info.Client.String(); got != "198.51.100.7" {
		t.Errorf("client = %s", got)
	}
	if !strings.HasPrefix(r.RemoteAddr, "198.51.100.7:") {
		t.Errorf("RemoteAddr = %s", r.RemoteAddr)
	}
	if r.Host != "docs.example.org" {
		t.Errorf("host = %s", r.Host)
	}
	if r.Header.Get("X-Forwarded-Proto") != "https" {
		t.Error("proto header should be normalized to https")
	}
}

func TestSpoofedLeftHopsIgnored(t *testing.T) {
	// The client prepended a fake address; the right-most untrusted hop wins.
	_, info := run(t, cfg("10.0.0.1"), "10.0.0.1:1", map[string]string{"X-Forwarded-For": "6.6.6.6, 198.51.100.7"})
	if info.Client.String() != "198.51.100.7" {
		t.Errorf("client = %s", info.Client)
	}
}

func TestAllHopsTrustedUsesLeftmost(t *testing.T) {
	_, info := run(t, cfg("10.0.0.0/8"), "10.0.0.1:1", map[string]string{"X-Forwarded-For": "10.5.5.5, 10.6.6.6"})
	if info.Client.String() != "10.5.5.5" {
		t.Errorf("client = %s", info.Client)
	}
}

func TestBadForwardedValues(t *testing.T) {
	r, info := run(t, cfg("127.0.0.1"), "127.0.0.1:1", map[string]string{
		"X-Forwarded-For": "not-an-ip", "X-Forwarded-Proto": "gopher", "X-Forwarded-Host": "a.example/path?x",
	})
	if info.HTTPS || r.Header.Get("X-Forwarded-Proto") != "" {
		t.Error("invalid proto must be dropped")
	}
	if r.Host != "crate.local" {
		t.Errorf("invalid host accepted: %s", r.Host)
	}
	if info.Client.String() != "127.0.0.1" {
		t.Errorf("client = %s", info.Client)
	}
}

func TestIPv6AndMappedPeers(t *testing.T) {
	_, info := run(t, cfg("::1", "192.168.0.0/16"), "[::1]:80", map[string]string{"X-Forwarded-For": "2001:db8::5"})
	if !info.Trusted || info.Client.String() != "2001:db8::5" {
		t.Errorf("%+v", info)
	}
	_, info = run(t, cfg("192.168.0.0/16"), "[::ffff:192.168.1.1]:80", nil)
	if !info.Trusted {
		t.Error("IPv4-mapped peer should match an IPv4 CIDR")
	}
}

func TestForwardAuth(t *testing.T) {
	c := cfg("10.0.0.0/8")
	c.ForwardAuth.Enabled = true
	hdr := map[string]string{"Remote-User": "alice", "Remote-Email": "alice@example.org", "Remote-Groups": "admins, family"}

	check := func(remote string, want bool) {
		t.Helper()
		h := New(c)
		var ok bool
		var id Identity
		h.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, ok = h.ForwardAuth(r)
		})).ServeHTTP(httptest.NewRecorder(), func() *http.Request {
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = remote
			for k, v := range hdr {
				req.Header.Set(k, v)
			}
			return req
		}())
		if ok != want {
			t.Fatalf("remote %s: ok=%v want %v", remote, ok, want)
		}
		if want && (id.Username != "alice" || id.Email != "alice@example.org" || !id.InGroup("ADMINS") || len(id.Groups) != 2) {
			t.Errorf("identity %+v", id)
		}
	}
	check("10.0.0.5:1", true)
	check("8.8.8.8:1", false)

	c.ForwardAuth.Enabled = false
	check("10.0.0.5:1", false)
}

func TestHTTPSHelper(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	if HTTPS(r) {
		t.Error("plain request is not https")
	}
}

func TestACMEValidate(t *testing.T) {
	ok := ACME{Domain: "docs.example.org", Email: "me@example.org", CertDir: "/data/certs"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (ACME{}).Validate(); err != nil {
		t.Fatalf("disabled config must validate: %v", err)
	}
	bad := []ACME{
		{Domain: "https://docs.example.org", CertDir: "/c"},
		{Domain: "docs", CertDir: "/c"},
		{Domain: "*.example.org", CertDir: "/c"},
		{Domain: "192.0.2.1", CertDir: "/c"},
		{Domain: "docs.example.org:443", CertDir: "/c"},
		{Domain: "-bad.example.org", CertDir: "/c"},
		{Domain: "docs.example.org", Email: "not an email", CertDir: "/c"},
		{Domain: "docs.example.org"},
		{Domain: "docs.example.org", CertDir: "/c", HTTPAddr: "80"},
	}
	for _, a := range bad {
		if err := a.Validate(); err == nil {
			t.Errorf("expected error for %+v", a)
		}
	}
}

func TestACMEManagerBuilds(t *testing.T) {
	m, err := NewManager(ACME{Domain: "Docs.Example.org.", Email: "me@example.org", CertDir: t.TempDir(), Staging: true})
	if err != nil {
		t.Fatal(err)
	}
	if m.Config().Domain != "docs.example.org" || m.Config().HTTPAddr != ":80" || m.Config().HTTPSAddr != ":443" {
		t.Errorf("defaults: %+v", m.Config())
	}
	var alpn bool
	for _, p := range m.TLSConfig().NextProtos {
		alpn = alpn || p == "acme-tls/1"
	}
	if !alpn {
		t.Error("TLS config must answer the TLS-ALPN-01 challenge")
	}
	if _, err := NewManager(ACME{}); err == nil {
		t.Error("disabled config must not build a manager")
	}
}
