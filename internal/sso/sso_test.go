package sso

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

func TestRedirectURL(t *testing.T) {
	for _, c := range []struct{ origin, public, base, want string }{
		{"https://crate.example.com", "", "", "https://crate.example.com/api/v1/auth/oidc/callback"},
		{"http://192.168.1.5:8080", "", "", "http://192.168.1.5:8080/api/v1/auth/oidc/callback"},
		{"https://lab.example.com", "", "/crate", "https://lab.example.com/crate/api/v1/auth/oidc/callback"},
		{"http://internal:8080", "https://crate.example.com/", "", "https://crate.example.com/api/v1/auth/oidc/callback"},
		{"http://internal:8080", "https://example.com", "/crate", "https://example.com/crate/api/v1/auth/oidc/callback"},
		// A public URL that already carries the base path is not doubled.
		{"http://internal:8080", "https://example.com/crate", "/crate", "https://example.com/crate/api/v1/auth/oidc/callback"},
	} {
		if got := RedirectURL(c.origin, c.public, c.base); got != c.want {
			t.Errorf("RedirectURL(%q,%q,%q) = %q, want %q", c.origin, c.public, c.base, got, c.want)
		}
	}
}

func TestSafeNext(t *testing.T) {
	ok := []string{"/", "/documents", "/documents/12?tab=text", "/settings#account", "/search?q=a%2Fb"}
	for _, n := range ok {
		if got := SafeNext(n); got != n {
			t.Errorf("SafeNext(%q) = %q, want it kept", n, got)
		}
	}
	bad := []string{
		"", "evil.com", "//evil.com", "///evil.com", "/\\evil.com", "\\\\evil.com", "https://evil.com", "http://evil.com/x",
		"javascript:alert(1)", "data:text/html,x", "/ok\nLocation: x", "/ok\r\n", "/a\tb", "/login", "/login?next=/x",
		"/api/v1/auth/me", "/%00", "/" + strings.Repeat("a", 3000), "/\x7f",
	}
	for _, n := range bad {
		if got := SafeNext(n); got != "/" {
			t.Errorf("SafeNext(%q) = %q, want /", n, got)
		}
	}
}

func TestRoleFor(t *testing.T) {
	c := Default()
	c.GroupRoles = []GroupRole{{"crate-admins", "owner"}, {"crate-family", "adult"}, {"crate-teens", "teen"}, {"crate-guests", "guest"}}
	for _, tc := range []struct {
		groups  []string
		want    access.Role
		matched bool
	}{
		{nil, access.RoleAdult, false},
		{[]string{"unrelated"}, access.RoleAdult, false},
		{[]string{"crate-admins"}, access.RoleOwner, true},
		{[]string{"crate-teens"}, access.RoleTeen, true},
		{[]string{"crate-guests", "crate-teens"}, access.RoleTeen, true},
		{[]string{"CRATE-FAMILY", "crate-teens"}, access.RoleAdult, true},
		{[]string{"crate-teens", "crate-admins", "crate-family"}, access.RoleOwner, true},
	} {
		got, matched := c.RoleFor(tc.groups)
		if got != tc.want || matched != tc.matched {
			t.Errorf("RoleFor(%v) = %s,%v want %s,%v", tc.groups, got, matched, tc.want, tc.matched)
		}
	}
	c.DefaultRole = "teen"
	if got, _ := c.RoleFor(nil); got != access.RoleTeen {
		t.Errorf("default role = %s", got)
	}
}

func TestAllowed(t *testing.T) {
	c := Default()
	if !c.Allowed("", false, nil) {
		t.Error("no restrictions must allow everyone")
	}
	c.AllowedDomains = []string{"example.com"}
	if c.Allowed("a@other.org", true, nil) || c.Allowed("a@example.com", false, nil) || c.Allowed("", true, nil) || !c.Allowed("A@Example.COM", true, nil) {
		t.Error("domain rule")
	}
	c.RequiredGroup = "crate"
	if c.Allowed("a@example.com", true, []string{"x"}) || !c.Allowed("a@example.com", true, []string{"Crate"}) {
		t.Error("group rule")
	}
}

func TestNormalize(t *testing.T) {
	c := Default()
	c.Issuer = " https://auth.example.com/application/o/crate/ "
	c.Scopes = []string{"profile email", "profile"}
	c.DefaultRole = ""
	c.AllowedDomains = []string{" @Example.com", "example.com", ""}
	c.GroupRoles = []GroupRole{{" crate-admins ", "OWNER"}, {"", "adult"}}
	if err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	if c.Issuer != "https://auth.example.com/application/o/crate" || strings.Join(c.Scopes, " ") != "openid profile email" ||
		c.DefaultRole != "adult" || len(c.AllowedDomains) != 1 || c.AllowedDomains[0] != "example.com" ||
		len(c.GroupRoles) != 1 || c.GroupRoles[0] != (GroupRole{"crate-admins", "owner"}) {
		t.Fatalf("%+v", c)
	}
	for _, bad := range []func(*Config){
		func(c *Config) { c.Issuer = "auth.example.com" },
		func(c *Config) { c.Issuer = "ftp://x" },
		func(c *Config) { c.PublicURL = "https://x/?q=1" },
		func(c *Config) { c.DefaultRole = "root" },
		func(c *Config) { c.GroupRoles = []GroupRole{{"g", "root"}} },
		func(c *Config) { c.Name = strings.Repeat("x", 41) },
	} {
		c := Default()
		bad(&c)
		if err := c.Normalize(); err == nil {
			t.Errorf("expected an error for %+v", c)
		}
	}
}

func newManager(t *testing.T, mod func(*config.Config)) *Manager {
	t.Helper()
	st, err := store.Open(context.Background(), "sqlite://"+filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	box, _ := secrets.New(bytes.Repeat([]byte{3}, 32))
	cfg := config.Default()
	if mod != nil {
		mod(&cfg)
	}
	return New(st, box, cfg)
}

func TestSaveSealsSecretAndKeepsItWhenEmpty(t *testing.T) {
	m := newManager(t, nil)
	ctx := context.Background()
	w := Write{Config: Default(), ClientSecret: "hunter2-secret"}
	w.Enabled, w.Issuer, w.ClientID = true, "https://auth.example.com", "crate"
	r, err := m.Save(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if r.ClientSecret != "hunter2-secret" || !r.SecretSet || !r.Active() {
		t.Fatalf("%+v", r)
	}
	stored, _ := m.Stored(ctx)
	if stored.ClientSecretSealed == "" || strings.Contains(stored.ClientSecretSealed, "hunter2") {
		t.Fatalf("secret not sealed: %q", stored.ClientSecretSealed)
	}
	// An empty secret keeps the existing one, a client-supplied sealed value is ignored.
	w.ClientSecret = ""
	w.ClientSecretSealed = "v1:forged"
	r, err = m.Save(ctx, w)
	if err != nil || r.ClientSecret != "hunter2-secret" {
		t.Fatalf("%+v %v", r, err)
	}
	w.ClearClientSecret = true
	r, _ = m.Save(ctx, w)
	if r.SecretSet {
		t.Fatal("secret not cleared")
	}
}

func TestEnvOverridesAndLocks(t *testing.T) {
	yes := true
	m := newManager(t, func(c *config.Config) {
		c.OIDC = config.OIDC{Issuer: "https://env.example.com", ClientID: "env-id", ClientSecret: "env-secret", AdminGroup: "adm", AutoProvision: &yes, Name: "Env"}
	})
	ctx := context.Background()
	w := Write{Config: Default()}
	w.Issuer, w.ClientID, w.Name = "https://db.example.com", "db-id", "DB"
	w.AutoProvision = false
	r, err := m.Save(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if r.Issuer != "https://env.example.com" || r.ClientID != "env-id" || r.ClientSecret != "env-secret" || r.Name != "Env" || !r.AutoProvision || !r.Enabled {
		t.Fatalf("env must win: %+v", r)
	}
	for _, f := range []string{FIssuer, FClientID, FClientSecret, FName, FAutoProvision, FGroupRoles, FEnabled} {
		if !r.IsLocked(f) {
			t.Errorf("%s should be locked: %v", f, r.Locked)
		}
	}
	if r.IsLocked(FScopes) {
		t.Error("scopes are not set in the environment")
	}
	if len(r.GroupRoles) != 1 || r.GroupRoles[0] != (GroupRole{"adm", "owner"}) {
		t.Errorf("group roles = %+v", r.GroupRoles)
	}
	// The stored values are untouched by a save under lock.
	stored, _ := m.Stored(ctx)
	if stored.Issuer != "" || stored.Name != Default().Name {
		t.Errorf("locked fields were written to the database: %+v", stored)
	}
}

func TestPasswordDisabledSemantics(t *testing.T) {
	r := &Resolved{Config: Config{Enabled: true, Issuer: "https://x", ClientID: "c", DisablePassword: true}}
	if !r.PasswordDisabled() {
		t.Fatal("active SSO + disablePassword must disable passwords")
	}
	r.ForcePassword = true
	if r.PasswordDisabled() {
		t.Fatal("CRATE_FORCE_PASSWORD_LOGIN must win")
	}
	r.ForcePassword = false
	r.Enabled = false
	if r.PasswordDisabled() {
		t.Fatal("with SSO off, password login can never be disabled")
	}
	r.Enabled, r.ClientID = true, ""
	if r.PasswordDisabled() {
		t.Fatal("with SSO unconfigured, password login can never be disabled")
	}
}

func TestDisablePasswordOff(t *testing.T) {
	m := newManager(t, nil)
	ctx := context.Background()
	w := Write{Config: Default()}
	w.Enabled, w.Issuer, w.ClientID, w.DisablePassword = true, "https://auth.example.com", "crate", true
	if r, err := m.Save(ctx, w); err != nil || !r.PasswordDisabled() {
		t.Fatalf("%+v %v", r, err)
	}
	if err := m.DisablePasswordOff(ctx); err != nil {
		t.Fatal(err)
	}
	r, _ := m.Resolve(ctx)
	if r.PasswordDisabled() || !r.Enabled || r.Issuer == "" {
		t.Fatalf("break-glass must only flip disablePassword: %+v", r)
	}
}
