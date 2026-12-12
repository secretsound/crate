// Package sso holds the single sign-on (OpenID Connect) configuration: the
// administrator-editable settings stored in the database, the settings-as-code
// overrides from crate.yaml / CRATE_OIDC_* variables (which win and lock the
// matching fields in the UI), the mapping from provider groups to Crate
// roles, and the redirect URL computation.
package sso

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

// NoPassword is stored as the password hash of accounts created by SSO. It is
// not a valid hash, so password sign-in can never succeed for them.
const NoPassword = "!sso"

// Key is the reserved settings key (hidden from the generic /settings API).
const Key = "sys.sso"

// CallbackPath is appended to the external base URL (and base path) to form
// the redirect URI registered at the identity provider.
const CallbackPath = "/api/v1/auth/oidc/callback"

// GroupRole maps a provider group to a Crate role.
type GroupRole struct {
	Group string `json:"group"`
	Role  string `json:"role"`
}

// Config is the stored configuration. The client secret is only ever kept
// sealed with the secrets box and never leaves the server.
type Config struct {
	Enabled            bool        `json:"enabled"`
	Name               string      `json:"name"`
	Issuer             string      `json:"issuer"`
	ClientID           string      `json:"clientId"`
	ClientSecretSealed string      `json:"clientSecretSealed,omitempty"`
	Scopes             []string    `json:"scopes"`
	PublicURL          string      `json:"publicUrl"`
	CAFile             string      `json:"caFile"`
	UsernameClaim      string      `json:"usernameClaim"`
	EmailClaim         string      `json:"emailClaim"`
	NameClaim          string      `json:"nameClaim"`
	GroupsClaim        string      `json:"groupsClaim"`
	AutoProvision      bool        `json:"autoProvision"`
	DefaultRole        string      `json:"defaultRole"`
	DefaultSpaceID     string      `json:"defaultSpaceId"`
	GroupRoles         []GroupRole `json:"groupRoles"`
	SyncRoles          bool        `json:"syncRoles"`
	RequiredGroup      string      `json:"requiredGroup"`
	AllowedDomains     []string    `json:"allowedDomains"`
	LinkByEmail        bool        `json:"linkByEmail"`
	DisablePassword    bool        `json:"disablePassword"`
	SkipLoginPage      bool        `json:"skipLoginPage"`
	RPLogout           bool        `json:"rpLogout"`
}

// Default returns the built-in defaults.
func Default() Config {
	return Config{
		Name:          "Single sign-on",
		Scopes:        slices.Clone(auth.DefaultScopes),
		UsernameClaim: auth.DefaultUsernameClaim,
		EmailClaim:    auth.DefaultEmailClaim,
		NameClaim:     auth.DefaultNameClaim,
		GroupsClaim:   auth.DefaultGroupsClaim,
		AutoProvision: true,
		DefaultRole:   string(access.RoleAdult),
		GroupRoles:    []GroupRole{},
	}
}

// Field names (JSON keys) that settings-as-code can lock.
const (
	FEnabled         = "enabled"
	FName            = "name"
	FIssuer          = "issuer"
	FClientID        = "clientId"
	FClientSecret    = "clientSecret"
	FScopes          = "scopes"
	FPublicURL       = "publicUrl"
	FCAFile          = "caFile"
	FUsernameClaim   = "usernameClaim"
	FEmailClaim      = "emailClaim"
	FNameClaim       = "nameClaim"
	FGroupsClaim     = "groupsClaim"
	FAutoProvision   = "autoProvision"
	FDefaultRole     = "defaultRole"
	FGroupRoles      = "groupRoles"
	FSyncRoles       = "syncRoles"
	FRequiredGroup   = "requiredGroup"
	FAllowedDomains  = "allowedDomains"
	FLinkByEmail     = "linkByEmail"
	FDisablePassword = "disablePassword"
)

// Resolved is the configuration in force: the stored settings with the
// environment/crate.yaml values applied on top.
type Resolved struct {
	Config
	// ClientSecret is the decrypted secret. It must never be serialized.
	ClientSecret string `json:"-"`
	// SecretSet reports whether a client secret exists (from any source).
	SecretSet bool
	// Locked lists the fields supplied by crate.yaml or the environment.
	Locked []string
	// ForcePassword is the CRATE_FORCE_PASSWORD_LOGIN break-glass.
	ForcePassword bool
}

// Configured reports whether the provider details needed to log in exist.
func (r *Resolved) Configured() bool { return r.Issuer != "" && r.ClientID != "" }

// Active reports whether SSO is switched on and usable.
func (r *Resolved) Active() bool { return r.Enabled && r.Configured() }

// PasswordDisabled reports whether password sign-in is currently refused.
// It can only be true while SSO is active (turning SSO off, or removing its
// configuration, always brings password sign-in back) and never when the
// break-glass is set.
func (r *Resolved) PasswordDisabled() bool {
	return r.Active() && r.DisablePassword && !r.ForcePassword
}

// IsLocked reports whether a field is controlled by the environment.
func (r *Resolved) IsLocked(field string) bool { return slices.Contains(r.Locked, field) }

// Manager reads, validates and stores the configuration.
type Manager struct {
	st  *store.Store
	box *secrets.Box
	cfg config.Config

	mu      sync.Mutex
	clients map[string]*auth.OIDCClient
}

// Box returns the secrets box (used to seal the short-lived login cookie).
func (m *Manager) Box() *secrets.Box { return m.box }

// New creates a Manager. The static configuration supplies the
// settings-as-code overrides.
func New(st *store.Store, box *secrets.Box, cfg config.Config) *Manager {
	return &Manager{st: st, box: box, cfg: cfg, clients: map[string]*auth.OIDCClient{}}
}

// Stored returns the database settings (defaults when none were saved).
func (m *Manager) Stored(ctx context.Context) (Config, error) {
	c := Default()
	all, err := m.st.GetSettings(ctx)
	if err != nil {
		return c, err
	}
	if raw, ok := all[Key]; ok {
		_ = json.Unmarshal(raw, &c)
	}
	if c.GroupRoles == nil {
		c.GroupRoles = []GroupRole{}
	}
	return c, nil
}

// Resolve returns the effective configuration.
func (m *Manager) Resolve(ctx context.Context) (*Resolved, error) {
	stored, err := m.Stored(ctx)
	if err != nil {
		return nil, err
	}
	r := &Resolved{Config: stored, ForcePassword: m.cfg.ForcePasswordLogin}
	if b, err := m.box.Open(stored.ClientSecretSealed); err == nil {
		r.ClientSecret = string(b)
	}
	m.applyEnv(r)
	r.SecretSet = r.ClientSecret != ""
	return r, nil
}

// applyEnv lays crate.yaml / CRATE_OIDC_* values over the stored settings.
func (m *Manager) applyEnv(r *Resolved) {
	o := m.cfg.OIDC
	lock := func(f string) { r.Locked = append(r.Locked, f) }
	str := func(field string, v string, dst *string) {
		if strings.TrimSpace(v) != "" {
			*dst = strings.TrimSpace(v)
			lock(field)
		}
	}
	flag := func(field string, v *bool, dst *bool) {
		if v != nil {
			*dst = *v
			lock(field)
		}
	}
	str(FName, o.Name, &r.Name)
	str(FIssuer, o.Issuer, &r.Issuer)
	str(FClientID, o.ClientID, &r.ClientID)
	if o.ClientSecret != "" {
		r.ClientSecret = o.ClientSecret
		lock(FClientSecret)
	}
	if len(o.Scopes) > 0 {
		r.Scopes = slices.Clone(o.Scopes)
		lock(FScopes)
	}
	str(FPublicURL, o.PublicURL, &r.PublicURL)
	str(FCAFile, o.CAFile, &r.CAFile)
	str(FUsernameClaim, o.UsernameClaim, &r.UsernameClaim)
	str(FEmailClaim, o.EmailClaim, &r.EmailClaim)
	str(FNameClaim, o.NameClaim, &r.NameClaim)
	str(FGroupsClaim, o.GroupsClaim, &r.GroupsClaim)
	flag(FAutoProvision, o.AutoProvision, &r.AutoProvision)
	str(FDefaultRole, o.DefaultRole, &r.DefaultRole)
	flag(FSyncRoles, o.SyncRoles, &r.SyncRoles)
	str(FRequiredGroup, o.RequiredGroup, &r.RequiredGroup)
	if len(o.AllowedDomains) > 0 {
		r.AllowedDomains = normalizeDomains(o.AllowedDomains)
		lock(FAllowedDomains)
	}
	flag(FLinkByEmail, o.LinkByEmail, &r.LinkByEmail)
	flag(FDisablePassword, o.DisablePassword, &r.DisablePassword)

	var gr []GroupRole
	add := func(group string, role access.Role) {
		if group = strings.TrimSpace(group); group != "" {
			gr = append(gr, GroupRole{Group: group, Role: string(role)})
		}
	}
	add(o.AdminGroup, access.RoleOwner)
	add(o.AdultGroup, access.RoleAdult)
	add(o.TeenGroup, access.RoleTeen)
	add(o.GuestGroup, access.RoleGuest)
	if len(gr) > 0 {
		r.GroupRoles = gr
		lock(FGroupRoles)
	}

	// Supplying issuer and client id through the environment switches SSO on
	// unless it is explicitly turned off there.
	if o.Enabled != nil {
		r.Enabled = *o.Enabled
		lock(FEnabled)
	} else if o.Issuer != "" && o.ClientID != "" {
		r.Enabled = true
		lock(FEnabled)
	}
}

// Write is a settings update from the admin UI. ClientSecret is optional:
// empty keeps the stored secret.
type Write struct {
	Config
	ClientSecret      string `json:"clientSecret"`
	ClearClientSecret bool   `json:"clearClientSecret"`
}

// Normalize validates and cleans c.
func (c *Config) Normalize() error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		c.Name = Default().Name
	}
	if len([]rune(c.Name)) > 40 {
		return errors.New("the button label is too long (max 40 characters)")
	}
	c.Issuer = strings.TrimRight(strings.TrimSpace(c.Issuer), "/")
	if c.Issuer != "" {
		u, err := url.Parse(c.Issuer)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return errors.New("the issuer must be a full URL such as https://auth.example.com/application/o/crate")
		}
	}
	c.ClientID = strings.TrimSpace(c.ClientID)
	if len(c.ClientID) > 512 {
		return errors.New("the client ID is too long")
	}
	scopes := []string{}
	for _, s := range c.Scopes {
		for _, f := range strings.Fields(s) {
			if !slices.Contains(scopes, f) {
				scopes = append(scopes, f)
			}
		}
	}
	if len(scopes) == 0 {
		scopes = slices.Clone(auth.DefaultScopes)
	}
	if !slices.Contains(scopes, "openid") {
		scopes = append([]string{"openid"}, scopes...)
	}
	if len(scopes) > 20 {
		return errors.New("too many scopes")
	}
	c.Scopes = scopes
	c.PublicURL = strings.TrimRight(strings.TrimSpace(c.PublicURL), "/")
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("the public URL must look like https://crate.example.com")
		}
	}
	c.CAFile = strings.TrimSpace(c.CAFile)
	d := Default()
	for _, p := range []*string{&c.UsernameClaim, &c.EmailClaim, &c.NameClaim, &c.GroupsClaim} {
		*p = strings.TrimSpace(*p)
		if len(*p) > 100 {
			return errors.New("claim names are limited to 100 characters")
		}
	}
	for _, f := range []struct{ v, def *string }{
		{&c.UsernameClaim, &d.UsernameClaim}, {&c.EmailClaim, &d.EmailClaim}, {&c.NameClaim, &d.NameClaim}, {&c.GroupsClaim, &d.GroupsClaim},
	} {
		if *f.v == "" {
			*f.v = *f.def
		}
	}
	if strings.TrimSpace(c.DefaultRole) == "" {
		c.DefaultRole = string(access.RoleAdult)
	}
	role, ok := access.ParseRole(c.DefaultRole)
	if !ok {
		return errors.New("the default role must be owner, adult, teen or guest")
	}
	c.DefaultRole = string(role)
	c.DefaultSpaceID = strings.TrimSpace(c.DefaultSpaceID)
	gr := make([]GroupRole, 0, len(c.GroupRoles))
	for _, g := range c.GroupRoles {
		g.Group = strings.TrimSpace(g.Group)
		if g.Group == "" {
			continue
		}
		role, ok := access.ParseRole(g.Role)
		if !ok {
			return fmt.Errorf("group %q: the role must be owner, adult, teen or guest", g.Group)
		}
		gr = append(gr, GroupRole{Group: g.Group, Role: string(role)})
	}
	if len(gr) > 50 {
		return errors.New("too many group mappings (max 50)")
	}
	c.GroupRoles = gr
	c.RequiredGroup = strings.TrimSpace(c.RequiredGroup)
	c.AllowedDomains = normalizeDomains(c.AllowedDomains)
	return nil
}

func normalizeDomains(in []string) []string {
	out := []string{}
	for _, d := range in {
		d = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(d), "@")))
		if d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// Save validates w and stores it. Fields locked by the environment keep
// their stored value (the environment wins when resolving anyway).
func (m *Manager) Save(ctx context.Context, w Write) (*Resolved, error) {
	cur, err := m.Stored(ctx)
	if err != nil {
		return nil, err
	}
	res, _ := m.Resolve(ctx)
	next := w.Config
	next.ClientSecretSealed = cur.ClientSecretSealed
	if res != nil {
		keep(res, &next, &cur)
	}
	if err := next.Normalize(); err != nil {
		return nil, err
	}
	switch {
	case w.ClearClientSecret:
		next.ClientSecretSealed = ""
	case w.ClientSecret != "":
		if len(w.ClientSecret) > 4096 {
			return nil, errors.New("the client secret is too long")
		}
		sealed, err := m.box.Seal([]byte(w.ClientSecret))
		if err != nil {
			return nil, err
		}
		next.ClientSecretSealed = sealed
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	if err := m.st.PatchSettings(ctx, map[string]json.RawMessage{Key: raw}); err != nil {
		return nil, err
	}
	return m.Resolve(ctx)
}

// keep restores the stored value of every locked field.
func keep(res *Resolved, next, cur *Config) {
	for _, f := range res.Locked {
		switch f {
		case FEnabled:
			next.Enabled = cur.Enabled
		case FName:
			next.Name = cur.Name
		case FIssuer:
			next.Issuer = cur.Issuer
		case FClientID:
			next.ClientID = cur.ClientID
		case FScopes:
			next.Scopes = cur.Scopes
		case FPublicURL:
			next.PublicURL = cur.PublicURL
		case FCAFile:
			next.CAFile = cur.CAFile
		case FUsernameClaim:
			next.UsernameClaim = cur.UsernameClaim
		case FEmailClaim:
			next.EmailClaim = cur.EmailClaim
		case FNameClaim:
			next.NameClaim = cur.NameClaim
		case FGroupsClaim:
			next.GroupsClaim = cur.GroupsClaim
		case FAutoProvision:
			next.AutoProvision = cur.AutoProvision
		case FDefaultRole:
			next.DefaultRole = cur.DefaultRole
		case FGroupRoles:
			next.GroupRoles = cur.GroupRoles
		case FSyncRoles:
			next.SyncRoles = cur.SyncRoles
		case FRequiredGroup:
			next.RequiredGroup = cur.RequiredGroup
		case FAllowedDomains:
			next.AllowedDomains = cur.AllowedDomains
		case FLinkByEmail:
			next.LinkByEmail = cur.LinkByEmail
		case FDisablePassword:
			next.DisablePassword = cur.DisablePassword
		}
	}
}

// DisablePasswordOff turns "disable password login" off in the stored
// settings (the CLI break-glass `crate auth enable-password`).
func (m *Manager) DisablePasswordOff(ctx context.Context) error {
	cur, err := m.Stored(ctx)
	if err != nil {
		return err
	}
	cur.DisablePassword = false
	raw, err := json.Marshal(cur)
	if err != nil {
		return err
	}
	return m.st.PatchSettings(ctx, map[string]json.RawMessage{Key: raw})
}

// Client returns the (cached) OIDC client for the current configuration.
func (m *Manager) Client(r *Resolved, redirectURL string) (*auth.OIDCClient, error) {
	cfg := auth.OIDCConfig{
		Issuer: r.Issuer, ClientID: r.ClientID, ClientSecret: r.ClientSecret, Scopes: r.Scopes,
		RedirectURL: redirectURL, CAFile: r.CAFile,
		Claims: auth.ClaimMap{Username: r.UsernameClaim, Email: r.EmailClaim, Name: r.NameClaim, Groups: r.GroupsClaim},
	}
	key := cfg.Key() + "\x00" + cfg.Claims.Username + cfg.Claims.Email + cfg.Claims.Name + cfg.Claims.Groups
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok := m.clients[key]; ok {
		return c, nil
	}
	c, err := auth.NewOIDCClient(cfg)
	if err != nil {
		return nil, err
	}
	if len(m.clients) > 8 {
		clear(m.clients)
	}
	m.clients[key] = c
	return c, nil
}

// RoleFor picks the role for a user's provider groups: the most privileged
// mapped role wins and falls back to the default role. matched reports
// whether any mapping applied.
func (c *Config) RoleFor(groups []string) (role access.Role, matched bool) {
	rank := func(r access.Role) int { return len(access.Roles) - slices.Index(access.Roles, r) }
	best := access.Role("")
	for _, gr := range c.GroupRoles {
		for _, g := range groups {
			if strings.EqualFold(g, gr.Group) {
				if r, ok := access.ParseRole(gr.Role); ok && (best == "" || rank(r) > rank(best)) {
					best = r
				}
			}
		}
	}
	if best != "" {
		return best, true
	}
	def, ok := access.ParseRole(c.DefaultRole)
	if !ok {
		def = access.RoleAdult
	}
	return def, false
}

// Allowed applies the optional email-domain and required-group rules. The
// domain rule only trusts verified addresses.
func (c *Config) Allowed(email string, verified bool, groups []string) bool {
	if c.RequiredGroup != "" {
		found := false
		for _, g := range groups {
			if strings.EqualFold(g, c.RequiredGroup) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	if len(c.AllowedDomains) > 0 {
		if !verified {
			return false
		}
		_, domain, ok := strings.Cut(strings.ToLower(strings.TrimSpace(email)), "@")
		if !ok || !slices.Contains(c.AllowedDomains, domain) {
			return false
		}
	}
	return true
}

// RedirectURL computes the redirect URI to register at the provider.
// origin is the scheme and host the request arrived on (already corrected for
// trusted proxies); publicURL, when set, overrides it and may include a path
// prefix. basePath is CRATE_BASE_PATH.
func RedirectURL(origin, publicURL, basePath string) string {
	base := strings.TrimRight(origin, "/")
	if p := strings.TrimRight(strings.TrimSpace(publicURL), "/"); p != "" {
		base = p
	}
	if basePath != "" {
		if u, err := url.Parse(base); err == nil && !strings.HasSuffix(strings.TrimRight(u.Path, "/"), basePath) {
			base += basePath
		}
	}
	return base + CallbackPath
}

// SafeNext validates a post-login destination: only an app-relative path
// (one leading slash, no scheme, no host, no backslashes or control
// characters) is accepted; anything else becomes "/".
func SafeNext(next string) string {
	if next == "" || len(next) > 2000 || next[0] != '/' || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return "/"
	}
	for _, r := range next {
		if r < 0x20 || r == 0x7f {
			return "/"
		}
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	for _, r := range u.Path {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return "/"
		}
	}
	if strings.HasPrefix(u.Path, "//") {
		return "/"
	}
	// /login would just bounce back here.
	if strings.HasPrefix(u.Path, "/login") || strings.HasPrefix(u.Path, "/api/") {
		return "/"
	}
	return next
}
