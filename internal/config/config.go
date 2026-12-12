// Package config loads Crate's runtime configuration.
//
// Precedence (lowest to highest): built-in defaults, an optional crate.yaml
// file, then CRATE_* environment variables. No variable is required.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config holds all static configuration. User-editable settings live in the
// database instead (see store.Settings).
type Config struct {
	DataDir     string `yaml:"dataDir"`
	DatabaseURL string `yaml:"databaseUrl"`
	Listen      string `yaml:"listen"`
	BasePath    string `yaml:"basePath"`
	LowResource bool   `yaml:"lowResource"`

	// Workers is the number of concurrent processing jobs. 0 means auto.
	Workers int `yaml:"workers"`

	LogLevel  string `yaml:"logLevel"`
	LogFormat string `yaml:"logFormat"` // text or json

	ConsumeDir          string        `yaml:"consumeDir"`
	ConsumeEnabled      bool          `yaml:"consumeEnabled"`
	ConsumePollInterval time.Duration `yaml:"consumePollInterval"`
	// ConsumeSubdirsAsFolders files documents dropped into consume/A/B into folder /A/B.
	ConsumeSubdirsAsFolders bool `yaml:"consumeSubdirsAsFolders"`

	// OCRLanguages is the default tesseract language list (e.g. "eng+deu").
	// It can be overridden at runtime via the ocrLanguages setting.
	OCRLanguages string `yaml:"ocrLanguages"`

	MaxUploadMB int64 `yaml:"maxUploadMb"`

	// SessionTTL is how long an idle login session stays valid.
	SessionTTL time.Duration `yaml:"sessionTtl"`

	// OIDC configures single sign-on from crate.yaml or CRATE_OIDC_* variables.
	// Whatever is set here overrides (and locks in the UI) the same field in
	// Admin > Single sign-on.
	OIDC OIDC `yaml:"oidc"`
	// ForcePasswordLogin keeps password sign-in available even when SSO is
	// configured to replace it (CRATE_FORCE_PASSWORD_LOGIN). It is the
	// break-glass for a broken identity provider.
	ForcePasswordLogin bool `yaml:"forcePasswordLogin"`

	// ConfigFile is the path the config was loaded from (informational).
	ConfigFile string `yaml:"-"`
}

// StringList is a YAML list or a comma/space separated string.
type StringList []string

// UnmarshalYAML accepts both forms.
func (l *StringList) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		*l = SplitList(n.Value)
	case yaml.SequenceNode:
		var v []string
		if err := n.Decode(&v); err != nil {
			return err
		}
		*l = StringList(v)
	default:
		return fmt.Errorf("line %d: expected a list or a string", n.Line)
	}
	return nil
}

// SplitList splits on commas, semicolons and whitespace.
func SplitList(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' }) {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// OIDC is the settings-as-code layer for single sign-on. Empty strings and
// nil pointers mean "not set here" (the database setting applies).
type OIDC struct {
	Enabled         *bool      `yaml:"enabled"`
	Name            string     `yaml:"name"`
	Issuer          string     `yaml:"issuer"`
	ClientID        string     `yaml:"clientId"`
	ClientSecret    string     `yaml:"clientSecret"`
	Scopes          StringList `yaml:"scopes"`
	PublicURL       string     `yaml:"publicUrl"`
	CAFile          string     `yaml:"caFile"`
	UsernameClaim   string     `yaml:"usernameClaim"`
	EmailClaim      string     `yaml:"emailClaim"`
	NameClaim       string     `yaml:"nameClaim"`
	GroupsClaim     string     `yaml:"groupsClaim"`
	AutoProvision   *bool      `yaml:"autoProvision"`
	DefaultRole     string     `yaml:"defaultRole"`
	AdminGroup      string     `yaml:"adminGroup"`
	AdultGroup      string     `yaml:"adultGroup"`
	TeenGroup       string     `yaml:"teenGroup"`
	GuestGroup      string     `yaml:"guestGroup"`
	SyncRoles       *bool      `yaml:"syncRoles"`
	RequiredGroup   string     `yaml:"requiredGroup"`
	AllowedDomains  StringList `yaml:"allowedDomains"`
	LinkByEmail     *bool      `yaml:"linkByEmail"`
	DisablePassword *bool      `yaml:"disablePassword"`
}

// Default returns the built-in defaults. DataDir is resolved by Load.
func Default() Config {
	return Config{
		Listen:              ":8080",
		LogLevel:            "info",
		LogFormat:           "text",
		ConsumeEnabled:      true,
		ConsumePollInterval: 5 * time.Second,
		OCRLanguages:        "eng",
		MaxUploadMB:         1024,
		SessionTTL:          30 * 24 * time.Hour,
	}
}

// Load builds the configuration from defaults, an optional YAML file and the
// environment. The YAML file is taken from CRATE_CONFIG, ./crate.yaml or
// $CRATE_DATA_DIR/crate.yaml, whichever exists first.
func Load() (Config, error) {
	return load(os.Getenv)
}

func load(getenv func(string) string) (Config, error) {
	cfg := Default()

	path := getenv("CRATE_CONFIG")
	if path == "" {
		candidates := []string{"crate.yaml"}
		if d := getenv("CRATE_DATA_DIR"); d != "" {
			candidates = append(candidates, filepath.Join(d, "crate.yaml"))
		}
		candidates = append(candidates, "/data/crate.yaml")
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				path = c
				break
			}
		}
	}
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return cfg, fmt.Errorf("read config %s: %w", path, err)
		}
		if err := yaml.Unmarshal(b, &cfg); err != nil {
			return cfg, fmt.Errorf("parse config %s: %w", path, err)
		}
		cfg.ConfigFile = path
	}

	if err := applyEnv(&cfg, getenv); err != nil {
		return cfg, err
	}

	if cfg.DataDir == "" {
		cfg.DataDir = defaultDataDir()
	}
	abs, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return cfg, err
	}
	cfg.DataDir = abs

	if cfg.DatabaseURL == "" {
		cfg.DatabaseURL = "sqlite://" + filepath.Join(cfg.DataDir, "crate.db")
	}
	if cfg.ConsumeDir == "" {
		cfg.ConsumeDir = filepath.Join(cfg.DataDir, "consume")
	}
	cfg.BasePath = normalizeBasePath(cfg.BasePath)
	if cfg.Workers <= 0 {
		cfg.Workers = min(max(runtime.NumCPU()/2, 1), 4)
	}
	if cfg.LowResource {
		cfg.Workers = 1
	}
	if cfg.MaxUploadMB <= 0 {
		cfg.MaxUploadMB = 1024
	}
	return cfg, nil
}

func applyEnv(cfg *Config, getenv func(string) string) error {
	str := func(key string, dst *string) {
		if v := getenv(key); v != "" {
			*dst = v
		}
	}
	var errs []error
	boolean := func(key string, dst *bool) {
		if v := getenv(key); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", key, err))
				return
			}
			*dst = b
		}
	}
	integer := func(key string, dst *int64) {
		if v := getenv(key); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", key, err))
				return
			}
			*dst = n
		}
	}
	duration := func(key string, dst *time.Duration) {
		if v := getenv(key); v != "" {
			d, err := time.ParseDuration(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", key, err))
				return
			}
			*dst = d
		}
	}

	str("CRATE_DATA_DIR", &cfg.DataDir)
	str("CRATE_DATABASE_URL", &cfg.DatabaseURL)
	str("CRATE_LISTEN", &cfg.Listen)
	str("CRATE_BASE_PATH", &cfg.BasePath)
	boolean("CRATE_LOW_RESOURCE", &cfg.LowResource)
	var workers = int64(cfg.Workers)
	integer("CRATE_WORKERS", &workers)
	cfg.Workers = int(workers)
	str("CRATE_LOG_LEVEL", &cfg.LogLevel)
	str("CRATE_LOG_FORMAT", &cfg.LogFormat)
	str("CRATE_CONSUME_DIR", &cfg.ConsumeDir)
	boolean("CRATE_CONSUME_ENABLED", &cfg.ConsumeEnabled)
	duration("CRATE_CONSUME_POLL_INTERVAL", &cfg.ConsumePollInterval)
	boolean("CRATE_CONSUME_SUBDIRS_AS_FOLDERS", &cfg.ConsumeSubdirsAsFolders)
	str("CRATE_OCR_LANGUAGES", &cfg.OCRLanguages)
	integer("CRATE_MAX_UPLOAD_MB", &cfg.MaxUploadMB)
	duration("CRATE_SESSION_TTL", &cfg.SessionTTL)
	boolean("CRATE_FORCE_PASSWORD_LOGIN", &cfg.ForcePasswordLogin)

	o := &cfg.OIDC
	optBool := func(key string, dst **bool) {
		if v := getenv(key); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", key, err))
				return
			}
			*dst = &b
		}
	}
	list := func(key string, dst *StringList) {
		if v := getenv(key); v != "" {
			*dst = SplitList(v)
		}
	}
	optBool("CRATE_OIDC_ENABLED", &o.Enabled)
	str("CRATE_OIDC_NAME", &o.Name)
	str("CRATE_OIDC_ISSUER", &o.Issuer)
	str("CRATE_OIDC_CLIENT_ID", &o.ClientID)
	str("CRATE_OIDC_CLIENT_SECRET", &o.ClientSecret)
	list("CRATE_OIDC_SCOPES", &o.Scopes)
	str("CRATE_OIDC_PUBLIC_URL", &o.PublicURL)
	str("CRATE_OIDC_CA_FILE", &o.CAFile)
	str("CRATE_OIDC_USERNAME_CLAIM", &o.UsernameClaim)
	str("CRATE_OIDC_EMAIL_CLAIM", &o.EmailClaim)
	str("CRATE_OIDC_NAME_CLAIM", &o.NameClaim)
	str("CRATE_OIDC_GROUPS_CLAIM", &o.GroupsClaim)
	optBool("CRATE_OIDC_AUTO_PROVISION", &o.AutoProvision)
	str("CRATE_OIDC_DEFAULT_ROLE", &o.DefaultRole)
	str("CRATE_OIDC_ADMIN_GROUP", &o.AdminGroup)
	str("CRATE_OIDC_ADULT_GROUP", &o.AdultGroup)
	str("CRATE_OIDC_TEEN_GROUP", &o.TeenGroup)
	str("CRATE_OIDC_GUEST_GROUP", &o.GuestGroup)
	optBool("CRATE_OIDC_SYNC_ROLES", &o.SyncRoles)
	str("CRATE_OIDC_REQUIRED_GROUP", &o.RequiredGroup)
	list("CRATE_OIDC_ALLOWED_DOMAINS", &o.AllowedDomains)
	optBool("CRATE_OIDC_LINK_BY_EMAIL", &o.LinkByEmail)
	optBool("CRATE_OIDC_DISABLE_PASSWORD", &o.DisablePassword)
	return errors.Join(errs...)
}

// defaultDataDir prefers /data (the container volume) and falls back to
// ./data for local development.
func defaultDataDir() string {
	if fi, err := os.Stat("/data"); err == nil && fi.IsDir() {
		if f, err := os.CreateTemp("/data", ".crate-write-test-*"); err == nil {
			name := f.Name()
			f.Close()
			os.Remove(name)
			return "/data"
		}
	}
	return "data"
}

func normalizeBasePath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, "/")
	if p == "" {
		return ""
	}
	return "/" + p
}

// DatabaseDialect reports "sqlite" or "postgres" for the configured URL.
func (c Config) DatabaseDialect() string {
	u := strings.ToLower(c.DatabaseURL)
	if strings.HasPrefix(u, "postgres://") || strings.HasPrefix(u, "postgresql://") {
		return "postgres"
	}
	return "sqlite"
}
