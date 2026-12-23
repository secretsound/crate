package ai

import (
	"net"
	"net/url"
	"strings"
)

// IsLocalURL reports whether raw is an http(s) URL on loopback, a private or
// link-local address, localhost, or a .local name. An OpenAI-compatible
// server on one of these addresses often has no API key. It does not decide
// whether requests are queued.
func IsLocalURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}
