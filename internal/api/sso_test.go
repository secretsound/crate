package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/sso"
	"github.com/crate-docs/crate/internal/store"
)

// ssoTestKind is the database the SSO tests run on (see TestSSOOnPostgres).
var ssoTestKind = "sqlite"

// ssoEnv is a Crate server wired to a fake identity provider.
type ssoEnv struct {
	*testEnv
	idp  *fakeIdP
	body map[string]any // the last full settings document sent to PUT /admin/sso
}

func newSSOEnv(t *testing.T, mod func(*config.Config, *fakeIdP)) *ssoEnv {
	t.Helper()
	idp := newFakeIdP(t)
	e := &ssoEnv{idp: idp}
	e.testEnv = newTestEnvCfg(t, ssoTestKind, func(c *config.Config) {
		if mod != nil {
			mod(c, idp)
		}
	})
	e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
	e.body = map[string]any{
		"enabled": true, "name": "Authentik", "issuer": idp.URL(), "clientId": idp.ClientID, "clientSecret": idp.Secret,
		"scopes": []string{"openid", "profile", "email", "groups"}, "autoProvision": true, "defaultRole": "adult",
		"groupRoles": []map[string]string{
			{"group": "crate-admins", "role": "owner"}, {"group": "crate-family", "role": "adult"},
			{"group": "crate-teens", "role": "teen"}, {"group": "crate-guests", "role": "guest"},
		},
	}
	// Settings-as-code environments do not need the UI step.
	if idp.srv != nil && e.configuredFromEnv() {
		return e
	}
	e.put(nil)
	return e
}

func (e *ssoEnv) configuredFromEnv() bool {
	var v struct {
		Locked []string `json:"locked"`
	}
	e.do("GET", "/admin/sso", nil, 200, &v)
	return len(v.Locked) > 0
}

// put merges patch into the settings document and saves it as the owner (password session).
func (e *ssoEnv) put(patch map[string]any) {
	e.t.Helper()
	for k, v := range patch {
		e.body[k] = v
	}
	e.do("PUT", "/admin/sso", e.body, 200, nil)
}

// browser is a fresh cookie jar that does not follow redirects, so a test
// can look at every hop.
func (e *ssoEnv) browser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (e *ssoEnv) call(b *http.Client, method, path string, body any) (int, []byte, http.Header) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, e.base+path, rd)
	req.Header.Set("X-Requested-With", "crate")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := b.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data, resp.Header
}

func (e *ssoEnv) get(b *http.Client, rawURL string) *http.Response {
	e.t.Helper()
	resp, err := b.Get(rawURL)
	if err != nil {
		e.t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

// claimsFor builds provider claims.
func claimsFor(sub, username, email string, verified bool, groups ...string) map[string]any {
	c := map[string]any{"sub": sub, "preferred_username": username, "name": strings.ToUpper(username[:1]) + username[1:], "groups": groups}
	if email != "" {
		c["email"], c["email_verified"] = email, verified
	}
	return c
}

// outcome is where a finished login attempt ended.
type outcome struct {
	Path, Query, Err string
	Raw              string
}

func (e *ssoEnv) outcome(resp *http.Response) outcome {
	loc := resp.Header.Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		e.t.Fatalf("bad Location %q", loc)
	}
	if u.Host != "" || u.Scheme != "" {
		e.t.Fatalf("redirect leaves the site: %q", loc)
	}
	return outcome{Path: u.Path, Query: u.RawQuery, Err: u.Query().Get("sso_error"), Raw: loc}
}

// flow runs a complete login: Crate -> provider -> callback. mod can tamper
// with the callback URL.
func (e *ssoEnv) flow(b *http.Client, claims map[string]any, next string, mod func(*url.URL)) outcome {
	e.t.Helper()
	start := e.base + "/auth/oidc/login"
	if next != "" {
		start += "?next=" + url.QueryEscape(next)
	}
	resp := e.get(b, start)
	if resp.StatusCode != http.StatusFound {
		e.t.Fatalf("login start: status %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, e.idp.URL()+"/authorize") {
		return e.outcome(resp) // failed before reaching the provider
	}
	cb := e.idp.authorize(loc, claims)
	if mod != nil {
		mod(cb)
	}
	resp = e.get(b, cb.String())
	if resp.StatusCode != http.StatusFound {
		e.t.Fatalf("callback: status %d", resp.StatusCode)
	}
	return e.outcome(resp)
}

func (e *ssoEnv) login(claims map[string]any) (*http.Client, outcome) {
	e.t.Helper()
	b := e.browser()
	return b, e.flow(b, claims, "", nil)
}

func (e *ssoEnv) me(b *http.Client) (store.User, int) {
	e.t.Helper()
	var u store.User
	code, data, _ := e.call(b, "GET", "/auth/me", nil)
	if code == 200 {
		_ = json.Unmarshal(data, &u)
	}
	return u, code
}

func (e *ssoEnv) mustLogin(claims map[string]any) (*http.Client, store.User) {
	e.t.Helper()
	b, out := e.login(claims)
	if out.Err != "" || out.Path != "/" {
		e.t.Fatalf("login failed: %+v", out)
	}
	u, code := e.me(b)
	if code != 200 {
		e.t.Fatalf("no session after SSO login (status %d)", code)
	}
	return b, u
}

func (e *ssoEnv) expectErr(claims map[string]any, want string) {
	e.t.Helper()
	b, out := e.login(claims)
	if out.Err != want || out.Path != "/login" {
		e.t.Fatalf("outcome = %+v, want sso_error=%s", out, want)
	}
	if _, code := e.me(b); code == 200 {
		e.t.Fatalf("a failed login (%s) still created a session", want)
	}
}

func TestSSOHappyPathProvisions(t *testing.T) {
	e := newSSOEnv(t, nil)
	b, u := e.mustLogin(claimsFor("sub-1", "alice", "alice@example.com", true, "crate-family"))
	if u.Username != "alice" || u.FamilyRole != "adult" || u.Email != "alice@example.com" {
		t.Fatalf("provisioned user = %+v", u)
	}
	// The same crate_session cookie as local login, method recorded as sso.
	var sess store.Session
	for _, c := range b.Jar.Cookies(mustURL(e.srv.URL)) {
		if c.Name == "crate_session" {
			sess.ID = c.Value
		}
	}
	if sess.ID == "" {
		t.Fatal("no crate_session cookie after SSO login")
	}
	// PKCE and the client secret reached the provider.
	if e.idp.LastToken.Get("code_verifier") == "" {
		t.Error("token request lacked the PKCE code_verifier")
	}
	// Audit entry with method=sso.
	entries, _, err := e.store.ListAudit(context.Background(), store.AuditFilter{Action: "auth.login", UserID: u.ID})
	var ad map[string]string
	if err != nil || len(entries) != 1 || json.Unmarshal(entries[0].Data, &ad) != nil || ad["method"] != "sso" {
		t.Fatalf("audit = %+v, %v", entries, err)
	}
	// A second login reuses the account (identity link by issuer+sub).
	_, u2 := e.mustLogin(claimsFor("sub-1", "alice-renamed", "alice@example.com", true, "crate-family"))
	if u2.ID != u.ID {
		t.Fatalf("second login created %q, want the same user %q", u2.ID, u.ID)
	}
	// SSO users have no password: password login fails and the account is not locked in.
	e.do("POST", "/auth/login", map[string]string{"username": "alice", "password": "anything-goes-1"}, 401, nil)
	// Same-named local users are not hijacked: a different sub gets a distinct username.
	_, u3 := e.mustLogin(claimsFor("sub-2", "alice", "", false))
	if u3.Username == "alice" || u3.ID == u.ID {
		t.Fatalf("second identity = %+v", u3)
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func TestSSORoleMappingFromGroups(t *testing.T) {
	e := newSSOEnv(t, nil)
	cases := []struct {
		name   string
		groups []string
		want   string
	}{
		{"owen", []string{"crate-admins"}, "owner"},
		{"fay", []string{"crate-family"}, "adult"},
		{"tess", []string{"crate-teens"}, "teen"},
		{"gus", []string{"crate-guests"}, "guest"},
		{"none", nil, "adult"},                                      // default role
		{"mixed", []string{"crate-teens", "CRATE-FAMILY"}, "adult"}, // most privileged wins, case-insensitive
	}
	for _, c := range cases {
		_, u := e.mustLogin(claimsFor("sub-"+c.name, c.name, "", false, c.groups...))
		if string(u.FamilyRole) != c.want {
			t.Errorf("%s with %v: role %q, want %q", c.name, c.groups, u.FamilyRole, c.want)
		}
	}
}

func TestSSORoleSyncOnLogin(t *testing.T) {
	e := newSSOEnv(t, nil)
	// Off by default: the role from the first login sticks.
	_, u := e.mustLogin(claimsFor("sub-d", "dave", "", false, "crate-family"))
	_, u = e.mustLogin(claimsFor("sub-d", "dave", "", false, "crate-teens"))
	if u.FamilyRole != "adult" {
		t.Fatalf("role changed without syncRoles: %q", u.FamilyRole)
	}
	e.put(map[string]any{"syncRoles": true})
	_, u = e.mustLogin(claimsFor("sub-d", "dave", "", false, "crate-teens"))
	if u.FamilyRole != "teen" {
		t.Fatalf("syncRoles: role = %q, want teen", u.FamilyRole)
	}
	_, u = e.mustLogin(claimsFor("sub-d", "dave", "", false, "crate-admins"))
	if u.FamilyRole != "owner" {
		t.Fatalf("syncRoles: role = %q, want owner", u.FamilyRole)
	}

	// The last owner is never demoted: link the local owner by email, then
	// log in without admin groups.
	adminID := ""
	var users struct {
		Items []store.User `json:"items"`
	}
	e.do("GET", "/users", nil, 200, &users)
	for _, it := range users.Items {
		if it.Username == "admin" {
			adminID = it.ID
		}
	}
	// dave is an owner now, so demote him first so that admin is the only owner.
	var dave store.User
	for _, it := range users.Items {
		if it.Username == "dave" {
			dave = it
		}
	}
	e.do("PATCH", "/users/"+dave.ID, map[string]any{"familyRole": "adult"}, 200, nil)
	e.do("PATCH", "/users/"+adminID, map[string]any{"email": "admin@example.com"}, 200, nil)
	e.put(map[string]any{"linkByEmail": true})
	_, u = e.mustLogin(claimsFor("sub-admin", "admin", "admin@example.com", true))
	if u.Username != "admin" || u.FamilyRole != "owner" {
		t.Fatalf("the last owner was demoted or not linked: %+v", u)
	}
}

func TestSSOLinkBySubFromSettings(t *testing.T) {
	e := newSSOEnv(t, nil)
	e.put(map[string]any{"autoProvision": false})
	e.do("POST", "/users", map[string]string{"username": "carol", "password": "carol-password-1"}, 201, nil)

	// Unknown identity and no auto-provisioning: friendly refusal.
	e.expectErr(claimsFor("sub-carol", "carol", "carol@example.com", true), "no_account")

	// carol signs in with her password and links from Settings > Account.
	b := e.browser()
	if code, _, _ := e.call(b, "POST", "/auth/login", map[string]string{"username": "carol", "password": "carol-password-1"}); code != 200 {
		t.Fatalf("password login = %d", code)
	}
	resp := e.get(b, e.base+"/auth/oidc/link")
	if resp.StatusCode != 302 {
		t.Fatalf("link start = %d", resp.StatusCode)
	}
	cb := e.idp.authorize(resp.Header.Get("Location"), claimsFor("sub-carol", "carol", "carol@example.com", true))
	out := e.outcome(e.get(b, cb.String()))
	if out.Path != "/settings" || !strings.Contains(out.Query, "sso=linked") {
		t.Fatalf("link outcome = %+v", out)
	}
	var ids struct {
		Items []struct {
			ID, Issuer string
			Email      string
		} `json:"items"`
		Enabled     bool
		HasPassword bool
	}
	code, data, _ := e.call(b, "GET", "/auth/oidc/identities", nil)
	if code != 200 || json.Unmarshal(data, &ids) != nil || len(ids.Items) != 1 || !ids.Enabled || !ids.HasPassword {
		t.Fatalf("identities = %d %s", code, data)
	}
	if strings.Contains(string(data), "sub-carol") {
		t.Error("the provider subject must not be exposed")
	}

	// Now SSO signs her in as the same local account.
	_, u := e.mustLogin(claimsFor("sub-carol", "carol", "carol@example.com", true))
	if u.Username != "carol" {
		t.Fatalf("SSO login as %q, want carol", u.Username)
	}

	// Someone else cannot claim the same identity.
	e.do("POST", "/users", map[string]string{"username": "dora", "password": "dora-password-1"}, 201, nil)
	b2 := e.browser()
	e.call(b2, "POST", "/auth/login", map[string]string{"username": "dora", "password": "dora-password-1"})
	resp = e.get(b2, e.base+"/auth/oidc/link")
	cb = e.idp.authorize(resp.Header.Get("Location"), claimsFor("sub-carol", "carol", "carol@example.com", true))
	out = e.outcome(e.get(b2, cb.String()))
	if !strings.Contains(out.Query, "sso=already_linked") {
		t.Fatalf("linking a taken identity: %+v", out)
	}

	// Unlink works for an account that has a password.
	if code, _, _ := e.call(b, "DELETE", "/auth/oidc/identities/"+ids.Items[0].ID, nil); code != 204 {
		t.Fatalf("unlink = %d", code)
	}
	e.expectErr(claimsFor("sub-carol", "carol", "carol@example.com", true), "no_account")
}

func TestSSOUnlinkKeepsPasswordlessAccountsReachable(t *testing.T) {
	e := newSSOEnv(t, nil)
	b, _ := e.mustLogin(claimsFor("sub-p", "pat", "", false))
	var ids struct {
		Items []struct{ ID string } `json:"items"`
	}
	_, data, _ := e.call(b, "GET", "/auth/oidc/identities", nil)
	_ = json.Unmarshal(data, &ids)
	code, data, _ := e.call(b, "DELETE", "/auth/oidc/identities/"+ids.Items[0].ID, nil)
	if code != 409 || !strings.Contains(string(data), "last_login_method") {
		t.Fatalf("unlinking the only way in = %d %s", code, data)
	}
}

func TestSSOLinkByVerifiedEmailPolicy(t *testing.T) {
	e := newSSOEnv(t, nil)
	e.do("POST", "/users", map[string]string{"username": "bob", "password": "bob-password-1", "email": "bob@example.com"}, 201, nil)

	// Policy off (default): a matching email is NOT enough to take over bob.
	_, u := e.mustLogin(claimsFor("sub-b1", "bobby", "bob@example.com", true))
	if u.Username == "bob" {
		t.Fatal("linked by email although the policy is off")
	}

	e.put(map[string]any{"linkByEmail": true})
	// Unverified email: rejected, no session, no new account.
	e.expectErr(claimsFor("sub-b2", "mallory", "bob@example.com", false), "email_unverified")
	// Verified: linked to the existing account.
	_, u = e.mustLogin(claimsFor("sub-b3", "bobby3", "bob@example.com", true))
	if u.Username != "bob" {
		t.Fatalf("verified email did not link: %+v", u)
	}
	// The identity stays linked even if the email later changes at the provider.
	_, u = e.mustLogin(claimsFor("sub-b3", "bobby3", "other@example.com", true))
	if u.Username != "bob" {
		t.Fatalf("link by sub lost: %+v", u)
	}
	// An email_verified string "false" (some providers) also counts as unverified.
	c := claimsFor("sub-b4", "mal2", "bob@example.com", false)
	c["email_verified"] = "false"
	e.expectErr(c, "email_unverified")
}

func TestSSORejectsBadTokensAndState(t *testing.T) {
	e := newSSOEnv(t, nil)
	good := claimsFor("sub-x", "xena", "", false)

	// state mismatch
	b := e.browser()
	out := e.flow(b, good, "", func(cb *url.URL) {
		q := cb.Query()
		q.Set("state", "tampered")
		cb.RawQuery = q.Encode()
	})
	if out.Err != "state" {
		t.Errorf("state mismatch: %+v", out)
	}
	if _, code := e.me(b); code == 200 {
		t.Error("session created after state mismatch")
	}

	// no cookie at all (callback from another browser)
	b = e.browser()
	resp := e.get(b, e.base+"/auth/oidc/login")
	cb := e.idp.authorize(resp.Header.Get("Location"), good)
	other := e.browser()
	if out := e.outcome(e.get(other, cb.String())); out.Err != "expired" {
		t.Errorf("callback without the login cookie: %+v", out)
	}

	// provider-side error
	b = e.browser()
	resp = e.get(b, e.base+"/auth/oidc/login")
	loc, _ := url.Parse(resp.Header.Get("Location"))
	denied := e.base + "/auth/oidc/callback?error=access_denied&state=" + url.QueryEscape(loc.Query().Get("state"))
	if out := e.outcome(e.get(b, denied)); out.Err != "denied" {
		t.Errorf("access_denied: %+v", out)
	}

	// nonce mismatch
	wrong := "not-the-nonce"
	e.idp.NonceOverride = &wrong
	e.expectErr(good, "nonce")
	e.idp.NonceOverride = nil

	// expired ID token
	e.idp.Expired = true
	e.expectErr(good, "token")
	e.idp.Expired = false

	// wrong audience
	e.idp.AudOverride = "another-client"
	e.expectErr(good, "token")
	e.idp.AudOverride = ""

	// wrong issuer
	e.idp.IssOverride = "https://evil.example.com"
	e.expectErr(good, "token")
	e.idp.IssOverride = ""

	// wrong client secret at the provider
	e.idp.Secret = "rotated"
	e.expectErr(good, "exchange")
	e.idp.Secret = "s3cret-value"

	// and the happy path still works afterwards
	e.mustLogin(good)
}

func TestSSOCodeReplayAndCookieSingleUse(t *testing.T) {
	e := newSSOEnv(t, nil)
	b := e.browser()
	resp := e.get(b, e.base+"/auth/oidc/login")
	cb := e.idp.authorize(resp.Header.Get("Location"), claimsFor("sub-r", "rita", "", false))
	if out := e.outcome(e.get(b, cb.String())); out.Err != "" {
		t.Fatalf("first use: %+v", out)
	}
	// Replaying the callback (same browser) fails: the state cookie is gone.
	if out := e.outcome(e.get(b, cb.String())); out.Err != "expired" {
		t.Errorf("replay: %+v", out)
	}
}

func TestSSOCallbackIsRateLimited(t *testing.T) {
	e := newSSOEnv(t, nil)
	var last outcome
	for i := 0; i < 12; i++ {
		last = e.outcome(e.get(e.browser(), e.base+"/auth/oidc/callback?code=x&state=y"))
	}
	if last.Err != "rate_limited" {
		t.Fatalf("after repeated failures: %+v", last)
	}
}

func TestSSODisabledProvider(t *testing.T) {
	e := newSSOEnv(t, nil)
	e.put(map[string]any{"enabled": false})
	var p struct {
		Password bool `json:"password"`
		SSO      struct {
			Enabled bool `json:"enabled"`
		} `json:"sso"`
	}
	e.do("GET", "/auth/providers", nil, 200, &p)
	if p.SSO.Enabled || !p.Password {
		t.Fatalf("providers = %+v", p)
	}
	e.expectErr(claimsFor("s", "x", "", false), "not_configured")
	// Not configured at all behaves the same.
	e2 := newSSOEnv(t, nil)
	e2.put(map[string]any{"issuer": "", "clientId": "", "enabled": true})
	e2.expectErr(claimsFor("s", "x", "", false), "not_configured")
}

func TestSSOProvidersEndpointIsPublic(t *testing.T) {
	e := newSSOEnv(t, nil)
	anon := e.browser()
	code, data, _ := e.call(anon, "GET", "/auth/providers", nil)
	if code != 200 {
		t.Fatalf("providers = %d", code)
	}
	var p struct {
		Password bool `json:"password"`
		SSO      struct {
			Enabled bool   `json:"enabled"`
			Name    string `json:"name"`
		} `json:"sso"`
		Passkeys bool `json:"passkeys"`
	}
	_ = json.Unmarshal(data, &p)
	if !p.Password || !p.SSO.Enabled || p.SSO.Name != "Authentik" || !p.Passkeys {
		t.Fatalf("providers = %s", data)
	}
	for _, leak := range []string{"s3cret", "clientId", "issuer", e.idp.URL()} {
		if strings.Contains(string(data), leak) {
			t.Errorf("public providers response leaks %q: %s", leak, data)
		}
	}
}

func TestSSOOpenRedirectIsBlocked(t *testing.T) {
	e := newSSOEnv(t, nil)
	for _, next := range []string{
		"//evil.example/steal", "https://evil.example/", "/\\evil.example", "javascript:alert(1)",
		"/login", "/api/v1/auth/me", "evil", "/ok\r\nSet-Cookie: a=b", "///evil.example", "http:evil.example",
	} {
		b := e.browser()
		out := e.flow(b, claimsFor("sub-n", "nina", "", false), next, nil)
		if out.Err != "" || out.Path != "/" || strings.Contains(out.Raw, "evil") {
			t.Errorf("next=%q -> %+v", next, out)
		}
	}
	// A legitimate in-app destination is honoured, query included.
	out := e.flow(e.browser(), claimsFor("sub-n", "nina", "", false), "/documents?folder=3", nil)
	if out.Path != "/documents" || out.Query != "folder=3" {
		t.Errorf("valid next: %+v", out)
	}
}

func TestSSOAllowedDomainsAndRequiredGroup(t *testing.T) {
	e := newSSOEnv(t, nil)
	e.put(map[string]any{"allowedDomains": []string{"@Example.com"}, "requiredGroup": "crate-users"})
	e.expectErr(claimsFor("s1", "u1", "u1@other.org", true, "crate-users"), "not_allowed")
	e.expectErr(claimsFor("s2", "u2", "u2@example.com", false, "crate-users"), "not_allowed") // unverified
	e.expectErr(claimsFor("s3", "u3", "u3@example.com", true, "something-else"), "not_allowed")
	e.expectErr(claimsFor("s4", "u4", "", false, "crate-users"), "not_allowed") // no email at all
	e.mustLogin(claimsFor("s5", "u5", "u5@EXAMPLE.com", true, "crate-users"))
}

func TestSSOUserinfoFillsMissingClaims(t *testing.T) {
	e := newSSOEnv(t, nil)
	e.idp.Minimal = true
	_, u := e.mustLogin(claimsFor("sub-ui", "ursula", "ursula@example.com", true, "crate-teens"))
	if u.Username != "ursula" || u.FamilyRole != "teen" || u.Email != "ursula@example.com" {
		t.Fatalf("userinfo claims not applied: %+v", u)
	}
}

func TestSSOCustomClaimNames(t *testing.T) {
	e := newSSOEnv(t, nil)
	e.put(map[string]any{"usernameClaim": "nickname", "groupsClaim": "roles", "emailClaim": "mail"})
	c := map[string]any{"sub": "sub-c", "nickname": "casey", "roles": []string{"crate-teens"}}
	_, u := e.mustLogin(c)
	if u.Username != "casey" || u.FamilyRole != "teen" {
		t.Fatalf("custom claims: %+v", u)
	}
}

func TestSSOSecretIsSealedAndNeverReturned(t *testing.T) {
	e := newSSOEnv(t, nil)
	_, raw, _ := e.call(e.client, "GET", "/admin/sso", nil)
	for _, bad := range []string{e.idp.Secret, "clientSecretSealed", "v1:"} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("GET /admin/sso contains %q: %s", bad, raw)
		}
	}
	var v struct {
		ClientSecretSet bool   `json:"clientSecretSet"`
		RedirectURL     string `json:"redirectUrl"`
	}
	_ = json.Unmarshal(raw, &v)
	if !v.ClientSecretSet || v.RedirectURL != e.srv.URL+"/api/v1/auth/oidc/callback" {
		t.Fatalf("view = %s", raw)
	}
	// Stored sealed, not in plaintext.
	all, err := e.store.GetSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stored := string(all["sys.sso"])
	if strings.Contains(stored, e.idp.Secret) || !strings.Contains(stored, "v1:") {
		t.Fatalf("stored settings = %s", stored)
	}
	// The generic settings API cannot read or write it.
	var gs map[string]json.RawMessage
	e.do("GET", "/settings", nil, 200, &gs)
	if _, ok := gs["sys.sso"]; ok {
		t.Error("GET /settings exposes sys.sso")
	}
	e.do("PATCH", "/settings", map[string]any{"sys.sso": map[string]any{"enabled": false}}, 400, nil)

	// An empty secret keeps the stored one (login still works); an explicit clear removes it.
	e.put(map[string]any{"clientSecret": ""})
	e.mustLogin(claimsFor("s", "sally", "", false))
	e.put(map[string]any{"clientSecret": "", "clearClientSecret": true})
	e.expectErr(claimsFor("s", "sally", "", false), "exchange")
}

func TestSSOAdminOnly(t *testing.T) {
	e := newSSOEnv(t, nil)
	b, _ := e.mustLogin(claimsFor("s-fam", "fam", "", false, "crate-family"))
	for _, c := range [][2]string{{"GET", "/admin/sso"}, {"PUT", "/admin/sso"}, {"POST", "/admin/sso/test"}} {
		if code, _, _ := e.call(b, c[0], c[1], map[string]any{}); code != 403 {
			t.Errorf("%s %s as adult = %d, want 403", c[0], c[1], code)
		}
	}
	if code, _, _ := e.call(e.browser(), "GET", "/admin/sso", nil); code != 401 {
		t.Errorf("anonymous GET /admin/sso = %d", code)
	}
}

func TestSSORedirectURLOverride(t *testing.T) {
	e := newSSOEnv(t, nil)
	e.put(map[string]any{"publicUrl": "https://crate.lab.example/docs/"})
	var v struct {
		RedirectURL string `json:"redirectUrl"`
	}
	e.do("GET", "/admin/sso", nil, 200, &v)
	if v.RedirectURL != "https://crate.lab.example/docs/api/v1/auth/oidc/callback" {
		t.Fatalf("redirectUrl = %q", v.RedirectURL)
	}
	e.do("PUT", "/admin/sso", mergeMap(e.body, map[string]any{"publicUrl": "not a url"}), 400, nil)
}

func mergeMap(a, b map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func TestSSOTestDiscovery(t *testing.T) {
	e := newSSOEnv(t, nil)
	var r struct {
		OK        bool   `json:"ok"`
		Error     string `json:"error"`
		Discovery struct {
			Issuer, TokenEndpoint string
			PKCE                  bool `json:"pkce"`
			EndSessionEndpoint    string
		} `json:"discovery"`
	}
	e.do("POST", "/admin/sso/test", map[string]string{"issuer": e.idp.URL()}, 200, &r)
	if !r.OK || r.Discovery.Issuer != e.idp.URL() || !r.Discovery.PKCE || r.Discovery.TokenEndpoint == "" {
		t.Fatalf("discovery = %+v", r)
	}
	e.do("POST", "/admin/sso/test", map[string]string{"issuer": "http://127.0.0.1:1/nope"}, 200, &r)
	if r.OK || r.Error == "" {
		t.Fatalf("unreachable issuer = %+v", r)
	}
	e.do("POST", "/admin/sso/test", map[string]string{"issuer": "not-a-url"}, 200, &r)
	if r.OK || !strings.Contains(r.Error, "full URL") {
		t.Fatalf("malformed issuer = %+v", r)
	}
}

func TestSSOPasswordLoginGuardAndBreakGlass(t *testing.T) {
	e := newSSOEnv(t, nil)
	var tok struct {
		Token string `json:"token"`
	}
	e.do("POST", "/auth/tokens", map[string]any{"name": "t", "scope": "read"}, 201, &tok)

	// 1. A password session cannot turn password login off.
	code, data, _ := e.call(e.client, "PUT", "/admin/sso", mergeMap(e.body, map[string]any{"disablePassword": true}))
	if code != 409 || !strings.Contains(string(data), "sso_session_required") {
		t.Fatalf("disable from a password session = %d %s", code, data)
	}
	// 2. Neither can a non-owner SSO session.
	fam, _ := e.mustLogin(claimsFor("s-fam", "fam", "", false, "crate-family"))
	if code, _, _ := e.call(fam, "PUT", "/admin/sso", mergeMap(e.body, map[string]any{"disablePassword": true})); code != 403 {
		t.Fatalf("disable as an adult = %d", code)
	}
	// 3. An owner who signed in through SSO can.
	owner, ou := e.mustLogin(claimsFor("s-own", "olga", "olga@example.com", true, "crate-admins"))
	if ou.FamilyRole != "owner" {
		t.Fatalf("owner = %+v", ou)
	}
	var view struct {
		CanDisablePassword bool `json:"canDisablePassword"`
		PasswordDisabled   bool `json:"passwordDisabled"`
	}
	_, data, _ = e.call(owner, "GET", "/admin/sso", nil)
	_ = json.Unmarshal(data, &view)
	if !view.CanDisablePassword {
		t.Fatalf("view = %s", data)
	}
	if code, data, _ := e.call(owner, "PUT", "/admin/sso", mergeMap(e.body, map[string]any{"disablePassword": true})); code != 200 {
		t.Fatalf("disable as SSO owner = %d %s", code, data)
	}

	// Password login is now refused (valid credentials too), advertised as off.
	e.do("POST", "/auth/login", map[string]string{"username": "admin", "password": "supersecret"}, 403, nil)
	var p struct {
		Password bool `json:"password"`
		SSO      struct {
			Enabled bool `json:"enabled"`
		} `json:"sso"`
		Passkeys bool `json:"passkeys"`
	}
	e.do("GET", "/auth/providers", nil, 200, &p)
	if p.Password || !p.SSO.Enabled || !p.Passkeys {
		t.Fatalf("providers = %+v", p)
	}
	// API tokens and existing sessions keep working; SSO login still works.
	e.do("GET", "/auth/me", nil, 200, nil, bearer(tok.Token))
	if _, code := e.me(fam); code != 200 {
		t.Errorf("existing session broke: %d", code)
	}
	e.mustLogin(claimsFor("s-fam", "fam", "", false, "crate-family"))

	// Turning SSO off brings password login back (no lock-out).
	if code, _, _ := e.call(owner, "PUT", "/admin/sso", mergeMap(e.body, map[string]any{"disablePassword": true, "enabled": false})); code != 200 {
		t.Fatalf("disable SSO = %d", code)
	}
	e.do("POST", "/auth/login", map[string]string{"username": "admin", "password": "supersecret"}, 200, nil)
	// Re-enable SSO: password login is off again until the CLI/env break-glass.
	if code, _, _ := e.call(owner, "PUT", "/admin/sso", mergeMap(e.body, map[string]any{"disablePassword": true, "enabled": true})); code != 200 {
		t.Fatal("re-enable failed")
	}
	e.do("POST", "/auth/login", map[string]string{"username": "admin", "password": "supersecret"}, 403, nil)
	if err := sso.New(e.store, nil, config.Default()).DisablePasswordOff(context.Background()); err != nil { // what `crate auth enable-password` does
		t.Fatal(err)
	}
	e.do("POST", "/auth/login", map[string]string{"username": "admin", "password": "supersecret"}, 200, nil)
}

func TestSSOForcePasswordLoginEnvIsBreakGlass(t *testing.T) {
	e := newSSOEnv(t, func(c *config.Config, _ *fakeIdP) { c.ForcePasswordLogin = true })
	// Stored settings say "disable password login"; the environment wins.
	raw, _ := json.Marshal(map[string]any{"enabled": true, "issuer": e.idp.URL(), "clientId": "crate", "disablePassword": true})
	if err := e.store.PatchSettings(context.Background(), map[string]json.RawMessage{"sys.sso": raw}); err != nil {
		t.Fatal(err)
	}
	e.do("POST", "/auth/login", map[string]string{"username": "admin", "password": "supersecret"}, 200, nil)
	var p struct {
		Password bool `json:"password"`
	}
	e.do("GET", "/auth/providers", nil, 200, &p)
	if !p.Password {
		t.Fatal("providers must advertise password login while the break-glass is set")
	}
}

func TestSSOSettingsAsCodeLocksFields(t *testing.T) {
	var secret = "env-secret-value"
	e := newSSOEnv(t, func(c *config.Config, idp *fakeIdP) {
		idp.Secret = secret
		c.OIDC = config.OIDC{
			Issuer: idp.URL(), ClientID: idp.ClientID, ClientSecret: secret, Name: "Pocket ID",
			AdminGroup: "crate-admins", TeenGroup: "crate-teens",
		}
	})
	var v struct {
		Name            string   `json:"name"`
		Issuer          string   `json:"issuer"`
		Locked          []string `json:"locked"`
		ClientSecretSet bool     `json:"clientSecretSet"`
		Enabled         bool     `json:"enabled"`
		GroupRoles      []struct{ Group, Role string }
	}
	_, raw, _ := e.call(e.client, "GET", "/admin/sso", nil)
	if strings.Contains(string(raw), secret) {
		t.Fatalf("env secret returned: %s", raw)
	}
	_ = json.Unmarshal(raw, &v)
	for _, f := range []string{"issuer", "clientId", "clientSecret", "name", "groupRoles", "enabled"} {
		found := false
		for _, l := range v.Locked {
			found = found || l == f
		}
		if !found {
			t.Errorf("field %q is not marked locked: %v", f, v.Locked)
		}
	}
	if v.Name != "Pocket ID" || v.Issuer != e.idp.URL() || !v.ClientSecretSet || !v.Enabled || len(v.GroupRoles) != 2 {
		t.Fatalf("view = %s", raw)
	}
	// The UI cannot override what the environment sets.
	e.do("PUT", "/admin/sso", map[string]any{"autoProvision": true, "enabled": false, "name": "Hacked", "issuer": "https://evil.example.com", "clientId": "x", "clientSecret": "other"}, 200, &v)
	if v.Name != "Pocket ID" || v.Issuer != e.idp.URL() || !v.Enabled {
		t.Fatalf("locked fields changed: %+v", v)
	}
	// And login works from the environment alone.
	_, u := e.mustLogin(claimsFor("sub-env", "erin", "", false, "crate-admins"))
	if u.FamilyRole != "owner" {
		t.Fatalf("env group mapping: %+v", u)
	}
}

func TestSSORPInitiatedLogout(t *testing.T) {
	e := newSSOEnv(t, nil)
	sb, _ := e.mustLogin(claimsFor("sub-l", "lena", "", false))
	// Default off: plain local logout.
	if code, _, _ := e.call(sb, "POST", "/auth/logout", nil); code != 204 {
		t.Fatalf("logout = %d", code)
	}
	e.put(map[string]any{"rpLogout": true})
	sb, _ = e.mustLogin(claimsFor("sub-l", "lena", "", false))
	code, data, _ := e.call(sb, "POST", "/auth/logout", nil)
	var r struct {
		URL string `json:"endSessionUrl"`
	}
	_ = json.Unmarshal(data, &r)
	u, _ := url.Parse(r.URL)
	if code != 200 || u == nil || u.Path != "/logout" || u.Query().Get("client_id") != "crate" ||
		u.Query().Get("post_logout_redirect_uri") != e.srv.URL+"/login" {
		t.Fatalf("logout = %d %s", code, data)
	}
	if _, c := e.me(sb); c == 200 {
		t.Error("local session survived logout")
	}
	// A password session never goes to the provider.
	pw := e.browser()
	e.call(pw, "POST", "/auth/login", map[string]string{"username": "admin", "password": "supersecret"})
	if code, _, _ := e.call(pw, "POST", "/auth/logout", nil); code != 204 {
		t.Fatalf("password logout = %d", code)
	}
}

func TestSSODefaultSpaceMembership(t *testing.T) {
	e := newSSOEnv(t, nil)
	var sp struct {
		ID string `json:"id"`
	}
	e.do("POST", "/spaces", map[string]string{"name": "Lab"}, 201, &sp)
	e.put(map[string]any{"defaultSpaceId": sp.ID})
	b, _ := e.mustLogin(claimsFor("sub-sp", "sam", "", false, "crate-family"))
	var list struct {
		Items []struct{ ID string } `json:"items"`
	}
	_, data, _ := e.call(b, "GET", "/spaces", nil)
	_ = json.Unmarshal(data, &list)
	found := false
	for _, s := range list.Items {
		found = found || s.ID == sp.ID
	}
	if !found {
		t.Fatalf("new SSO user is not a member of the default space: %s", data)
	}
	// Guests never get one.
	g, _ := e.mustLogin(claimsFor("sub-g", "gail", "", false, "crate-guests"))
	_, data, _ = e.call(g, "GET", "/spaces", nil)
	if strings.Contains(string(data), sp.ID) {
		t.Fatalf("guest sees the default space: %s", data)
	}
}

func TestSSODisabledAccountCannotLogIn(t *testing.T) {
	e := newSSOEnv(t, nil)
	_, u := e.mustLogin(claimsFor("sub-z", "zed", "", false))
	e.do("PATCH", "/users/"+u.ID, map[string]any{"disabled": true}, 200, nil)
	e.expectErr(claimsFor("sub-z", "zed", "", false), "disabled")
}

func TestSSOLoginErrorsLeakNoSecrets(t *testing.T) {
	e := newSSOEnv(t, nil)
	e.idp.Secret = "rotated"
	b := e.browser()
	resp := e.get(b, e.base+"/auth/oidc/login")
	cb := e.idp.authorize(resp.Header.Get("Location"), claimsFor("s", "x", "", false))
	resp = e.get(b, cb.String())
	loc := resp.Header.Get("Location")
	if strings.Contains(loc, "rotated") || strings.Contains(loc, "s3cret") || strings.Contains(loc, "code=") {
		t.Fatalf("error redirect leaks details: %q", loc)
	}
	if loc != "/login?sso_error=exchange" {
		t.Fatalf("error redirect = %q", loc)
	}
}

// TestSSOOnPostgres repeats the database-heavy flows (provisioning, identity
// linking, role sync, sessions with a method) on Postgres when it is available.
func TestSSOOnPostgres(t *testing.T) {
	if os.Getenv("CRATE_TEST_POSTGRES_URL") == "" {
		t.Skip("CRATE_TEST_POSTGRES_URL is not set")
	}
	ssoTestKind = "postgres"
	defer func() { ssoTestKind = "sqlite" }()
	t.Run("provision", TestSSOHappyPathProvisions)
	t.Run("roles", TestSSORoleSyncOnLogin)
	t.Run("link", TestSSOLinkBySubFromSettings)
	t.Run("email", TestSSOLinkByVerifiedEmailPolicy)
	t.Run("space", TestSSODefaultSpaceMembership)
	t.Run("guard", TestSSOPasswordLoginGuardAndBreakGlass)
}
