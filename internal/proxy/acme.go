package proxy

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"path/filepath"
	"strings"
	"time"

	"github.com/caddyserver/certmagic"
)

// ACME configures the optional built-in automatic HTTPS. It is off unless
// Domain is set.
type ACME struct {
	Domain string
	Email  string
	// Staging uses the CA's staging directory (untrusted certificates, high rate limits).
	Staging bool
	// CertDir is where certificates and account keys are stored (/data/certs).
	CertDir string
	// HTTPAddr serves HTTP-01 challenges and redirects to HTTPS (default ":80").
	HTTPAddr string
	// HTTPSAddr serves the application over TLS, answering TLS-ALPN-01 (default ":443").
	HTTPSAddr string
}

// Enabled reports whether automatic HTTPS is configured.
func (a ACME) Enabled() bool { return strings.TrimSpace(a.Domain) != "" }

// Validate checks the configuration without touching the network.
func (a ACME) Validate() error {
	if !a.Enabled() {
		return nil
	}
	d := strings.TrimSpace(a.Domain)
	switch {
	case strings.ContainsAny(d, "/: *@ "):
		return fmt.Errorf("acme domain %q must be a bare host name (no scheme, port or wildcard)", d)
	case !strings.Contains(d, "."):
		return fmt.Errorf("acme domain %q must be a fully qualified domain name", d)
	case len(d) > 253:
		return errors.New("acme domain is too long")
	}
	if _, err := netip.ParseAddr(d); err == nil {
		return fmt.Errorf("acme domain %q is an IP address; certificates need a domain name", d)
	}
	for _, label := range strings.Split(strings.TrimSuffix(d, "."), ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return fmt.Errorf("acme domain %q is not a valid host name", d)
		}
		for _, r := range strings.ToLower(label) {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return fmt.Errorf("acme domain %q is not a valid host name", d)
			}
		}
	}
	if e := strings.TrimSpace(a.Email); e != "" {
		if addr, err := mail.ParseAddress(e); err != nil || addr.Address != e {
			return fmt.Errorf("acme email %q is not a valid address", e)
		}
	}
	if strings.TrimSpace(a.CertDir) == "" {
		return errors.New("acme certificate directory is not set")
	}
	for name, addr := range map[string]string{"http": a.HTTPAddr, "https": a.HTTPSAddr} {
		if addr == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(addr); err != nil {
			return fmt.Errorf("acme %s listen address %q: %w", name, addr, err)
		}
	}
	return nil
}

func (a ACME) withDefaults() ACME {
	a.Domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(a.Domain), "."))
	a.Email = strings.TrimSpace(a.Email)
	if a.CertDir == "" {
		a.CertDir = "certs"
	}
	a.CertDir = filepath.Clean(a.CertDir)
	if a.HTTPAddr == "" {
		a.HTTPAddr = ":80"
	}
	if a.HTTPSAddr == "" {
		a.HTTPSAddr = ":443"
	}
	return a
}

// Manager wires certmagic for one domain.
type Manager struct {
	cfg    ACME
	magic  *certmagic.Config
	issuer *certmagic.ACMEIssuer
}

// NewManager builds the certmagic configuration. It validates but does not
// start any listener or contact the CA.
func NewManager(a ACME) (*Manager, error) {
	if err := a.Validate(); err != nil {
		return nil, err
	}
	if !a.Enabled() {
		return nil, errors.New("acme is not enabled")
	}
	a = a.withDefaults()

	var magic *certmagic.Config
	cache := certmagic.NewCache(certmagic.CacheOptions{
		GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) { return magic, nil },
	})
	magic = certmagic.New(cache, certmagic.Config{Storage: &certmagic.FileStorage{Path: a.CertDir}})
	ca := certmagic.LetsEncryptProductionCA
	if a.Staging {
		ca = certmagic.LetsEncryptStagingCA
	}
	issuer := certmagic.NewACMEIssuer(magic, certmagic.ACMEIssuer{
		CA:     ca,
		Email:  a.Email,
		Agreed: true, // configuring a domain is the opt-in to the CA's terms
	})
	magic.Issuers = []certmagic.Issuer{issuer}
	return &Manager{cfg: a, magic: magic, issuer: issuer}, nil
}

// Config returns the effective (defaulted) settings.
func (m *Manager) Config() ACME { return m.cfg }

// TLSConfig returns the server TLS configuration (includes the ALPN
// challenge protocol).
func (m *Manager) TLSConfig() *tls.Config {
	c := m.magic.TLSConfig()
	c.MinVersion = tls.VersionTLS12
	c.NextProtos = append([]string{"h2", "http/1.1"}, c.NextProtos...)
	return c
}

// Serve obtains certificates and serves app over HTTPS, plus an HTTP
// listener that answers ACME HTTP-01 challenges and redirects everything
// else to HTTPS. It blocks until ctx is cancelled or a listener fails.
func (m *Manager) Serve(ctx context.Context, app http.Handler, log *slog.Logger) error {
	if err := m.magic.ManageAsync(ctx, []string{m.cfg.Domain}); err != nil {
		return fmt.Errorf("acme: %w", err)
	}
	redirect := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := m.cfg.Domain
		if _, port, err := net.SplitHostPort(m.cfg.HTTPSAddr); err == nil && port != "443" {
			host = net.JoinHostPort(host, port)
		}
		http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusPermanentRedirect)
	})
	httpSrv := &http.Server{
		Addr: m.cfg.HTTPAddr, Handler: m.issuer.HTTPChallengeHandler(redirect),
		ReadHeaderTimeout: 10 * time.Second,
	}
	httpsSrv := &http.Server{
		Addr: m.cfg.HTTPSAddr, Handler: app, TLSConfig: m.TLSConfig(),
		ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute,
	}
	errCh := make(chan error, 2)
	go func() {
		log.Info("acme: http challenge listener", "addr", httpSrv.Addr)
		errCh <- httpSrv.ListenAndServe()
	}()
	go func() {
		ln, err := net.Listen("tcp", httpsSrv.Addr)
		if err != nil {
			errCh <- err
			return
		}
		log.Info("acme: https listener", "addr", httpsSrv.Addr, "domain", m.cfg.Domain, "certDir", m.cfg.CertDir)
		errCh <- httpsSrv.Serve(tls.NewListener(ln, httpsSrv.TLSConfig))
	}()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(sctx)
		_ = httpsSrv.Shutdown(sctx)
		return nil
	}
}
