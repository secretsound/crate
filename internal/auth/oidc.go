package auth

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Errors returned by the OIDC client. They carry no provider detail so they
// are safe to map onto friendly messages; details go to the server log only.
var (
	ErrOIDCNotConfigured = errors.New("auth: OIDC is not configured")
	ErrOIDCDiscovery     = errors.New("auth: OIDC discovery failed")
	ErrOIDCExchange      = errors.New("auth: OIDC code exchange failed")
	ErrOIDCToken         = errors.New("auth: OIDC ID token is not valid")
	ErrOIDCNonce         = errors.New("auth: OIDC nonce mismatch")
	ErrOIDCClaims        = errors.New("auth: OIDC claims are incomplete")
)

// Identity is the subset of OIDC claims Crate maps onto a local user.
type Identity struct {
	Issuer        string
	Subject       string
	Username      string
	Email         string
	EmailVerified bool
	DisplayName   string
	Groups        []string
}

// ClaimMap names the claims Crate reads.
type ClaimMap struct {
	Username string
	Email    string
	Name     string
	Groups   string
}

// Default claim names.
const (
	DefaultUsernameClaim = "preferred_username"
	DefaultEmailClaim    = "email"
	DefaultNameClaim     = "name"
	DefaultGroupsClaim   = "groups"
)

// DefaultScopes is requested when none are configured.
var DefaultScopes = []string{"openid", "profile", "email", "groups"}

// OIDCConfig is everything the protocol client needs.
type OIDCConfig struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	Scopes       []string
	RedirectURL  string
	// CAFile is an extra PEM bundle trusted when talking to the provider
	// (self-signed home-lab CAs). The system roots, including SSL_CERT_FILE,
	// stay trusted.
	CAFile string
	Claims ClaimMap
}

// Key identifies a configuration for client caching.
func (c OIDCConfig) Key() string {
	return strings.Join([]string{c.Issuer, c.ClientID, c.ClientSecret, c.RedirectURL, c.CAFile, strings.Join(c.Scopes, " ")}, "\x00")
}

// AuthRequest is the state of one login attempt. Verifier and Nonce must be
// kept server-side (Crate seals them into a short-lived cookie).
type AuthRequest struct {
	URL      string
	State    string
	Nonce    string
	Verifier string
}

// Discovery describes a provider's discovery document for the admin UI.
type Discovery struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorizationEndpoint"`
	TokenEndpoint         string   `json:"tokenEndpoint"`
	UserinfoEndpoint      string   `json:"userinfoEndpoint"`
	JWKSURI               string   `json:"jwksUri"`
	EndSessionEndpoint    string   `json:"endSessionEndpoint"`
	ScopesSupported       []string `json:"scopesSupported"`
	PKCE                  bool     `json:"pkce"`
}

// OIDCClient performs an OpenID Connect authorization-code login with PKCE.
type OIDCClient struct {
	cfg  OIDCConfig
	http *http.Client

	mu       sync.Mutex
	provider *oidc.Provider
	oauth    *oauth2.Config
	endSess  string
	fetched  time.Time
}

// NewOIDCClient builds a client. Nothing is fetched until first use.
func NewOIDCClient(cfg OIDCConfig) (*OIDCClient, error) {
	if cfg.Issuer == "" || cfg.ClientID == "" {
		return nil, ErrOIDCNotConfigured
	}
	if len(cfg.Scopes) == 0 {
		cfg.Scopes = DefaultScopes
	}
	cm := &cfg.Claims
	if cm.Username == "" {
		cm.Username = DefaultUsernameClaim
	}
	if cm.Email == "" {
		cm.Email = DefaultEmailClaim
	}
	if cm.Name == "" {
		cm.Name = DefaultNameClaim
	}
	if cm.Groups == "" {
		cm.Groups = DefaultGroupsClaim
	}
	hc, err := HTTPClient(cfg.CAFile)
	if err != nil {
		return nil, err
	}
	return &OIDCClient{cfg: cfg, http: hc}, nil
}

// HTTPClient returns an HTTP client that trusts the system roots (honouring
// SSL_CERT_FILE) plus the optional PEM bundle caFile.
func HTTPClient(caFile string) (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("read OIDC CA file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("OIDC CA file contains no certificates")
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: tr, Timeout: 15 * time.Second}, nil
}

func (c *OIDCClient) ctx(ctx context.Context) context.Context {
	return oidc.ClientContext(ctx, c.http)
}

// discover loads (and caches for ten minutes) the provider configuration.
func (c *OIDCClient) discover(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.provider != nil && time.Since(c.fetched) < 10*time.Minute {
		return c.provider, c.oauth, nil
	}
	p, err := oidc.NewProvider(c.ctx(ctx), c.cfg.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrOIDCDiscovery, err)
	}
	var extra struct {
		EndSession string `json:"end_session_endpoint"`
	}
	_ = p.Claims(&extra)
	c.provider, c.endSess, c.fetched = p, extra.EndSession, time.Now()
	c.oauth = &oauth2.Config{
		ClientID:     c.cfg.ClientID,
		ClientSecret: c.cfg.ClientSecret,
		Endpoint:     p.Endpoint(),
		RedirectURL:  c.cfg.RedirectURL,
		Scopes:       c.cfg.Scopes,
	}
	return c.provider, c.oauth, nil
}

// EndSessionEndpoint returns the provider's RP-initiated logout endpoint ("" if none).
func (c *OIDCClient) EndSessionEndpoint(ctx context.Context) string {
	if _, _, err := c.discover(ctx); err != nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.endSess
}

// Start builds the authorization URL with fresh state, nonce and PKCE verifier.
func (c *OIDCClient) Start(ctx context.Context) (*AuthRequest, error) {
	_, oc, err := c.discover(ctx)
	if err != nil {
		return nil, err
	}
	req := &AuthRequest{State: RandomToken(24), Nonce: RandomToken(24), Verifier: oauth2.GenerateVerifier()}
	req.URL = oc.AuthCodeURL(req.State,
		oauth2.S256ChallengeOption(req.Verifier),
		oidc.Nonce(req.Nonce))
	return req, nil
}

// Complete exchanges the code and returns the verified identity. The ID token
// signature, issuer, audience and expiry are checked by go-oidc; the nonce is
// checked here. Missing claims are filled in from the userinfo endpoint.
func (c *OIDCClient) Complete(ctx context.Context, code, verifier, nonce string) (*Identity, error) {
	p, oc, err := c.discover(ctx)
	if err != nil {
		return nil, err
	}
	cctx := c.ctx(ctx)
	tok, err := oc.Exchange(cctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrOIDCExchange, err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return nil, fmt.Errorf("%w: no id_token in response", ErrOIDCToken)
	}
	idt, err := p.Verifier(&oidc.Config{ClientID: c.cfg.ClientID}).Verify(cctx, raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrOIDCToken, err)
	}
	if nonce == "" || idt.Nonce != nonce {
		return nil, ErrOIDCNonce
	}
	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrOIDCToken, err)
	}
	id := c.identityFrom(idt.Issuer, idt.Subject, claims)
	if id.Username == "" || id.Email == "" || len(id.Groups) == 0 {
		// Many providers keep profile data out of the ID token.
		if ui, err := p.UserInfo(cctx, oauth2.StaticTokenSource(tok)); err == nil && ui.Subject == idt.Subject {
			var uc map[string]any
			if ui.Claims(&uc) == nil {
				for k, v := range uc {
					if _, have := claims[k]; !have {
						claims[k] = v
					}
				}
				id = c.identityFrom(idt.Issuer, idt.Subject, claims)
			}
		}
	}
	if id.Subject == "" {
		return nil, ErrOIDCClaims
	}
	return id, nil
}

func (c *OIDCClient) identityFrom(issuer, sub string, claims map[string]any) *Identity {
	cm := c.cfg.Claims
	id := &Identity{
		Issuer: issuer, Subject: sub,
		Username:    claimString(claims, cm.Username),
		Email:       strings.TrimSpace(claimString(claims, cm.Email)),
		DisplayName: claimString(claims, cm.Name),
		Groups:      claimStrings(claims, cm.Groups),
	}
	// email_verified is a bool for most providers and a string for a few.
	switch v := claims["email_verified"].(type) {
	case bool:
		id.EmailVerified = v
	case string:
		id.EmailVerified = strings.EqualFold(v, "true")
	}
	if cm.Email != DefaultEmailClaim && claimString(claims, DefaultEmailClaim) != id.Email {
		// A custom email claim carries no verification guarantee.
		id.EmailVerified = false
	}
	return id
}

func claimString(claims map[string]any, name string) string {
	if name == "" {
		return ""
	}
	if s, ok := claims[name].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// claimStrings reads a groups-like claim: a JSON array or a delimited string.
func claimStrings(claims map[string]any, name string) []string {
	var out []string
	switch v := claims[name].(type) {
	case []any:
		for _, e := range v {
			if s, ok := e.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	case string:
		for _, s := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
			out = append(out, s)
		}
	}
	return out
}

// Discover fetches the discovery document for the admin "Test discovery"
// button. It does not need a client ID and reports problems as errors with
// a short, safe description.
func FetchDiscovery(ctx context.Context, issuer, caFile string) (*Discovery, error) {
	issuer = strings.TrimRight(strings.TrimSpace(issuer), "/")
	u, err := url.Parse(issuer)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("the issuer must be a full URL such as https://auth.example.com/application/o/crate")
	}
	hc, err := HTTPClient(caFile)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach the provider: %s", shortNetErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the provider answered HTTP %d for .well-known/openid-configuration; check the issuer URL", resp.StatusCode)
	}
	var doc struct {
		Issuer                string   `json:"issuer"`
		AuthorizationEndpoint string   `json:"authorization_endpoint"`
		TokenEndpoint         string   `json:"token_endpoint"`
		UserinfoEndpoint      string   `json:"userinfo_endpoint"`
		JWKSURI               string   `json:"jwks_uri"`
		EndSessionEndpoint    string   `json:"end_session_endpoint"`
		ScopesSupported       []string `json:"scopes_supported"`
		CodeChallengeMethods  []string `json:"code_challenge_methods_supported"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return nil, errors.New("the provider's discovery document is not valid JSON")
	}
	if strings.TrimRight(doc.Issuer, "/") != issuer {
		return nil, fmt.Errorf("the provider reports issuer %q, which differs from the URL you entered; use exactly that issuer", doc.Issuer)
	}
	if doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" || doc.JWKSURI == "" {
		return nil, errors.New("the discovery document lacks the authorization, token or JWKS endpoint")
	}
	d := &Discovery{
		Issuer: doc.Issuer, AuthorizationEndpoint: doc.AuthorizationEndpoint, TokenEndpoint: doc.TokenEndpoint,
		UserinfoEndpoint: doc.UserinfoEndpoint, JWKSURI: doc.JWKSURI, EndSessionEndpoint: doc.EndSessionEndpoint,
		ScopesSupported: doc.ScopesSupported,
	}
	for _, m := range doc.CodeChallengeMethods {
		if m == "S256" {
			d.PKCE = true
		}
	}
	return d, nil
}

// shortNetErr trims a network error to something an admin can act on.
func shortNetErr(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "x509"):
		return "the TLS certificate is not trusted (mount your CA and set CRATE_OIDC_CA_FILE or SSL_CERT_FILE): " + msg
	case strings.Contains(msg, "no such host"):
		return "the host name does not resolve from inside Crate"
	case strings.Contains(msg, "connection refused"):
		return "connection refused"
	case strings.Contains(msg, "deadline exceeded"), strings.Contains(msg, "timeout"):
		return "the request timed out"
	}
	return msg
}

// RandomToken returns n random bytes, base64url encoded.
func RandomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
