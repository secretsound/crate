package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	yamlPath := filepath.Join(t.TempDir(), "crate.yaml")
	if err := os.WriteFile(yamlPath, []byte("listen: \":9000\"\nworkers: 3\nocrLanguages: deu\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		env   map[string]string
		check func(t *testing.T, c Config)
		err   string
	}{
		{"defaults", map[string]string{"CRATE_DATA_DIR": dir}, func(t *testing.T, c Config) {
			if c.Listen != ":8080" || c.DataDir != dir || !c.ConsumeEnabled {
				t.Fatalf("%+v", c)
			}
			if c.DatabaseURL != "sqlite://"+filepath.Join(dir, "crate.db") || c.DatabaseDialect() != "sqlite" {
				t.Fatalf("db url %q", c.DatabaseURL)
			}
			if c.ConsumeDir != filepath.Join(dir, "consume") || c.Workers < 1 {
				t.Fatalf("%+v", c)
			}
		}, ""},
		{"yaml then env", map[string]string{"CRATE_CONFIG": yamlPath, "CRATE_DATA_DIR": dir, "CRATE_WORKERS": "5"}, func(t *testing.T, c Config) {
			if c.Listen != ":9000" || c.Workers != 5 || c.OCRLanguages != "deu" || c.ConfigFile != yamlPath {
				t.Fatalf("%+v", c)
			}
		}, ""},
		{"low resource forces one worker", map[string]string{"CRATE_DATA_DIR": dir, "CRATE_LOW_RESOURCE": "true", "CRATE_WORKERS": "8"}, func(t *testing.T, c Config) {
			if !c.LowResource || c.Workers != 1 {
				t.Fatalf("%+v", c)
			}
		}, ""},
		{"postgres + base path", map[string]string{"CRATE_DATA_DIR": dir, "CRATE_DATABASE_URL": "postgres://u@h/db", "CRATE_BASE_PATH": "crate/"}, func(t *testing.T, c Config) {
			if c.DatabaseDialect() != "postgres" || c.BasePath != "/crate" {
				t.Fatalf("%+v", c)
			}
		}, ""},
		{"durations", map[string]string{"CRATE_DATA_DIR": dir, "CRATE_CONSUME_POLL_INTERVAL": "750ms"}, func(t *testing.T, c Config) {
			if c.ConsumePollInterval != 750*time.Millisecond {
				t.Fatalf("%v", c.ConsumePollInterval)
			}
		}, ""},
		{"bad bool", map[string]string{"CRATE_DATA_DIR": dir, "CRATE_LOW_RESOURCE": "maybe"}, nil, "CRATE_LOW_RESOURCE"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := load(func(k string) string { return tc.env[k] })
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, c)
		})
	}
}
