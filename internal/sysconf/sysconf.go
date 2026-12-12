// Package sysconf holds the administrator-editable system settings used by
// the reliability features: metadata sidecars, integrity scrubbing, metrics,
// the update notifier and reverse proxy handling.
//
// Everything lives in one JSON value under the reserved settings key
// "sys.config" (hidden from the generic /settings endpoint) with safe
// defaults, so a fresh install needs no configuration.
package sysconf

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"

	"github.com/crate-docs/crate/internal/automation"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

// Settings keys reserved for the reliability features. The generic settings
// endpoint hides and refuses them.
const (
	KeyConfig = "sys.config"
	KeyBackup = "sys.backup"
	KeyUpdate = "sys.update"
	Prefix    = "sys."
)

// Config is the stored configuration.
type Config struct {
	Sidecars SidecarConfig `json:"sidecars"`
	Scrub    ScrubConfig   `json:"scrub"`
	Metrics  MetricsConfig `json:"metrics"`
	Updates  UpdatesConfig `json:"updates"`
	Proxy    ProxyConfig   `json:"proxy"`
}

// SidecarConfig controls the <name>.crate.json metadata files.
type SidecarConfig struct {
	Enabled bool `json:"enabled"`
}

// ScrubConfig controls the scheduled integrity check.
type ScrubConfig struct {
	Enabled bool `json:"enabled"`
	// Schedule is daily, weekly, monthly or a 5-field cron expression.
	Schedule string `json:"schedule"`
	// RateMBps throttles reading; 0 picks a default (lower in low-resource mode).
	RateMBps int `json:"rateMbps"`
}

// MetricsConfig controls the Prometheus endpoint.
type MetricsConfig struct {
	Enabled bool `json:"enabled"`
	// TokenSealed is the bearer token, encrypted with the secrets box.
	TokenSealed string `json:"tokenSealed,omitempty"`
}

// UpdatesConfig controls the opt-in update notifier.
type UpdatesConfig struct {
	Enabled bool `json:"enabled"`
}

// ProxyConfig controls reverse proxy handling.
type ProxyConfig struct {
	// TrustedProxies are CIDRs (or single addresses) whose forwarded headers are honoured.
	TrustedProxies []string          `json:"trustedProxies"`
	ForwardAuth    ForwardAuthConfig `json:"forwardAuth"`
}

// ForwardAuthConfig logs users in from headers set by an authenticating
// proxy such as Authelia or Authentik. Only honoured from trusted proxies.
type ForwardAuthConfig struct {
	Enabled       bool   `json:"enabled"`
	UserHeader    string `json:"userHeader"`
	EmailHeader   string `json:"emailHeader"`
	GroupsHeader  string `json:"groupsHeader"`
	AutoProvision bool   `json:"autoProvision"`
	// AdminGroup makes provisioned users (and existing ones logging in) administrators
	// when the groups header lists it. Empty: never promote.
	AdminGroup string `json:"adminGroup"`
}

// Default returns the built-in defaults.
func Default() Config {
	return Config{
		Sidecars: SidecarConfig{Enabled: true},
		Scrub:    ScrubConfig{Enabled: true, Schedule: "weekly"},
		Proxy: ProxyConfig{
			TrustedProxies: []string{},
			ForwardAuth: ForwardAuthConfig{
				UserHeader: "Remote-User", EmailHeader: "Remote-Email", GroupsHeader: "Remote-Groups",
			},
		},
	}
}

// Normalize fills blanks and validates c.
func (c *Config) Normalize() error {
	c.Scrub.Schedule = strings.TrimSpace(c.Scrub.Schedule)
	if c.Scrub.Schedule == "" {
		c.Scrub.Schedule = "weekly"
	}
	if err := ValidateSchedule(c.Scrub.Schedule); err != nil {
		return fmt.Errorf("scrub schedule: %w", err)
	}
	if c.Scrub.RateMBps < 0 || c.Scrub.RateMBps > 10000 {
		return errors.New("scrub rate must be between 0 and 10000 MB/s")
	}
	list, err := CleanProxies(c.Proxy.TrustedProxies)
	if err != nil {
		return err
	}
	c.Proxy.TrustedProxies = list
	fa := &c.Proxy.ForwardAuth
	d := Default().Proxy.ForwardAuth
	fa.UserHeader = headerName(fa.UserHeader, d.UserHeader)
	fa.EmailHeader = headerName(fa.EmailHeader, d.EmailHeader)
	fa.GroupsHeader = headerName(fa.GroupsHeader, d.GroupsHeader)
	for _, h := range []string{fa.UserHeader, fa.EmailHeader, fa.GroupsHeader} {
		if !validHeader(h) {
			return fmt.Errorf("%q is not a valid header name", h)
		}
	}
	fa.AdminGroup = strings.TrimSpace(fa.AdminGroup)
	if len(fa.AdminGroup) > 128 {
		return errors.New("admin group is too long")
	}
	if fa.Enabled && len(list) == 0 {
		return errors.New("forward authentication needs at least one trusted proxy")
	}
	return nil
}

func headerName(v, def string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return def
	}
	return v
}

func validHeader(h string) bool {
	if h == "" || len(h) > 100 {
		return false
	}
	for _, r := range h {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// ValidateSchedule accepts daily, weekly, monthly and cron expressions.
func ValidateSchedule(s string) error {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "daily", "weekly", "monthly":
		return nil
	}
	if _, err := automation.ParseCron(s); err != nil {
		return fmt.Errorf("%q is not daily, weekly, monthly or a cron expression", s)
	}
	return nil
}

// CleanProxies validates and normalizes a list of CIDRs or addresses.
func CleanProxies(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		p, err := ParseProxy(raw)
		if err != nil {
			return nil, fmt.Errorf("trusted proxy %q: %w", raw, err)
		}
		s := p.String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) > 64 {
		return nil, errors.New("too many trusted proxies (max 64)")
	}
	return out, nil
}

// ParseProxy parses a CIDR or a single address.
func ParseProxy(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, errors.New("not a valid CIDR such as 10.0.0.0/8")
		}
		return p.Masked(), nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, errors.New("not a valid IP address or CIDR")
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// Manager reads and writes the configuration and caches the current value.
type Manager struct {
	st    *store.Store
	box   *secrets.Box
	cur   atomic.Pointer[Config]
	hooks []func(Config)
}

// New creates a Manager and loads the stored configuration.
func New(ctx context.Context, st *store.Store, box *secrets.Box) (*Manager, error) {
	m := &Manager{st: st, box: box}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return m, nil
}

// OnChange registers a function called after every successful Set.
func (m *Manager) OnChange(fn func(Config)) { m.hooks = append(m.hooks, fn) }

// Reload re-reads the stored configuration.
func (m *Manager) Reload(ctx context.Context) error {
	cfg := Default()
	all, err := m.st.GetSettings(ctx)
	if err != nil {
		return err
	}
	if raw, ok := all[KeyConfig]; ok {
		_ = json.Unmarshal(raw, &cfg)
	}
	if cfg.Proxy.TrustedProxies == nil {
		cfg.Proxy.TrustedProxies = []string{}
	}
	if err := cfg.Normalize(); err != nil {
		// A stored value that no longer validates must not lock the admin out.
		cfg = Default()
	}
	m.cur.Store(&cfg)
	return nil
}

// Get returns the current configuration.
func (m *Manager) Get() Config { return *m.cur.Load() }

// Set validates, stores and publishes cfg.
func (m *Manager) Set(ctx context.Context, cfg Config) error {
	if err := cfg.Normalize(); err != nil {
		return err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := m.st.PatchSettings(ctx, map[string]json.RawMessage{KeyConfig: raw}); err != nil {
		return err
	}
	m.cur.Store(&cfg)
	for _, h := range m.hooks {
		h(cfg)
	}
	return nil
}

// MetricsToken returns the decrypted metrics bearer token ("" when unset).
func (m *Manager) MetricsToken() string {
	b, err := m.box.Open(m.Get().Metrics.TokenSealed)
	if err != nil {
		return ""
	}
	return string(b)
}

// SealToken encrypts a metrics token for storage in Config.
func (m *Manager) SealToken(tok string) (string, error) { return m.box.Seal([]byte(tok)) }

// Box exposes the secrets box to sibling features.
func (m *Manager) Box() *secrets.Box { return m.box }

// ReadJSON loads a reserved settings key into v (leaving v untouched when absent).
func ReadJSON(ctx context.Context, st *store.Store, key string, v any) (bool, error) {
	all, err := st.GetSettings(ctx)
	if err != nil {
		return false, err
	}
	raw, ok := all[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, v)
}

// WriteJSON stores v under a reserved settings key.
func WriteJSON(ctx context.Context, st *store.Store, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return st.PatchSettings(ctx, map[string]json.RawMessage{key: raw})
}

// NextRun returns the first scheduled time after "after". The presets run at
// the given hour (local time): daily every day, weekly on Sunday, monthly on
// the 1st; anything else is a 5-field cron expression.
func NextRun(schedule string, after time.Time, hour int) (time.Time, error) {
	spec := strings.TrimSpace(schedule)
	switch strings.ToLower(spec) {
	case "daily":
		spec = fmt.Sprintf("0 %d * * *", hour)
	case "weekly":
		spec = fmt.Sprintf("0 %d * * 0", hour)
	case "monthly":
		spec = fmt.Sprintf("0 %d 1 * *", hour)
	}
	s, err := automation.ParseCron(spec)
	if err != nil {
		return time.Time{}, err
	}
	return s.Next(after), nil
}
