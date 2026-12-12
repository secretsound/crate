package api

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeIdP is a minimal OpenID Connect provider: discovery, JWKS (a generated
// RSA key), authorize (driven by the tests), token (with PKCE and client
// authentication checks) and userinfo.
type fakeIdP struct {
	t   *testing.T
	srv *httptest.Server
	key *rsa.PrivateKey

	ClientID, Secret string

	mu     sync.Mutex
	grants map[string]*idpGrant
	tokens map[string]map[string]any

	// Misbehaviour switches.
	AudOverride   string
	IssOverride   string
	Expired       bool
	NonceOverride *string
	// Minimal puts only "sub" into the ID token; the rest comes from userinfo.
	Minimal    bool
	EndSession bool

	// LastToken is the last token request form (to check PKCE reached the provider).
	LastToken url.Values
}

type idpGrant struct {
	challenge, nonce, redirect, scope string
	claims                            map[string]any
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeIdP{t: t, key: key, ClientID: "crate", Secret: "s3cret-value", EndSession: true,
		grants: map[string]*idpGrant{}, tokens: map[string]map[string]any{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("/jwks", p.jwks)
	mux.HandleFunc("/token", p.token)
	mux.HandleFunc("/userinfo", p.userinfo)
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

func (p *fakeIdP) URL() string { return p.srv.URL }

func (p *fakeIdP) discovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	doc := map[string]any{
		"issuer":                                p.srv.URL,
		"authorization_endpoint":                p.srv.URL + "/authorize",
		"token_endpoint":                        p.srv.URL + "/token",
		"userinfo_endpoint":                     p.srv.URL + "/userinfo",
		"jwks_uri":                              p.srv.URL + "/jwks",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"code_challenge_methods_supported":      []string{"S256"},
		"scopes_supported":                      []string{"openid", "profile", "email", "groups"},
	}
	if p.EndSession {
		doc["end_session_endpoint"] = p.srv.URL + "/logout"
	}
	_ = json.NewEncoder(w).Encode(doc)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (p *fakeIdP) jwks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
		"n": b64(p.key.N.Bytes()), "e": b64(big.NewInt(int64(p.key.E)).Bytes()),
	}}})
}

// authorize plays the user's visit to the provider: it validates the
// authorization request Crate redirected to and returns the callback URL.
func (p *fakeIdP) authorize(location string, claims map[string]any) *url.URL {
	p.t.Helper()
	u, err := url.Parse(location)
	if err != nil || !strings.HasPrefix(location, p.srv.URL+"/authorize") {
		p.t.Fatalf("not a provider authorization redirect: %q", location)
	}
	q := u.Query()
	if q.Get("response_type") != "code" || q.Get("client_id") != p.ClientID {
		p.t.Fatalf("bad authorization request: %v", q)
	}
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		p.t.Fatalf("PKCE is missing from the authorization request: %v", q)
	}
	if q.Get("state") == "" || q.Get("nonce") == "" {
		p.t.Fatalf("state or nonce missing: %v", q)
	}
	if !strings.Contains(q.Get("scope"), "openid") {
		p.t.Fatalf("scope lacks openid: %q", q.Get("scope"))
	}
	code := b64(randBytes(16))
	p.mu.Lock()
	p.grants[code] = &idpGrant{challenge: q.Get("code_challenge"), nonce: q.Get("nonce"), redirect: q.Get("redirect_uri"), scope: q.Get("scope"), claims: claims}
	p.mu.Unlock()
	cb, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		p.t.Fatal(err)
	}
	cq := cb.Query()
	cq.Set("code", code)
	cq.Set("state", q.Get("state"))
	cb.RawQuery = cq.Encode()
	return cb
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func (p *fakeIdP) token(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = r.ParseForm()
	p.mu.Lock()
	p.LastToken = r.PostForm
	p.mu.Unlock()
	fail := func(msg string) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant", "error_description": msg})
	}
	id, secret, basic := r.BasicAuth()
	if !basic {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != p.ClientID || secret != p.Secret {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_client"})
		return
	}
	p.mu.Lock()
	g := p.grants[r.PostForm.Get("code")]
	p.mu.Unlock()
	if g == nil {
		fail("unknown or reused code")
		return
	}
	if r.PostForm.Get("redirect_uri") != g.redirect {
		fail("redirect_uri mismatch")
		return
	}
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if b64(sum[:]) != g.challenge {
		fail("PKCE verification failed")
		return
	}
	p.mu.Lock()
	delete(p.grants, r.PostForm.Get("code")) // single use
	p.mu.Unlock()
	now := time.Now()
	claims := map[string]any{"iss": p.srv.URL, "aud": p.ClientID, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "nonce": g.nonce}
	if p.Minimal {
		claims["sub"] = g.claims["sub"]
	} else {
		for k, v := range g.claims {
			claims[k] = v
		}
	}
	if p.AudOverride != "" {
		claims["aud"] = p.AudOverride
	}
	if p.IssOverride != "" {
		claims["iss"] = p.IssOverride
	}
	if p.Expired {
		claims["exp"] = now.Add(-time.Hour).Unix()
		claims["iat"] = now.Add(-2 * time.Hour).Unix()
	}
	if p.NonceOverride != nil {
		claims["nonce"] = *p.NonceOverride
	}
	access := b64(randBytes(16))
	p.mu.Lock()
	p.tokens[access] = g.claims
	p.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": access, "token_type": "Bearer", "expires_in": 3600, "id_token": p.sign(claims),
	})
}

func (p *fakeIdP) userinfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	p.mu.Lock()
	claims := p.tokens[tok]
	p.mu.Unlock()
	if claims == nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	_ = json.NewEncoder(w).Encode(claims)
}

func (p *fakeIdP) sign(claims map[string]any) string {
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"})
	body, _ := json.Marshal(claims)
	signing := b64(hdr) + "." + b64(body)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	if err != nil {
		p.t.Fatal(err)
	}
	return signing + "." + b64(sig)
}
