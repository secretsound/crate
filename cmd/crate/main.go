// Command crate is the Crate document archive server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/store"
)

// version is set at build time with -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "crate:", err)
		os.Exit(1)
	}
}

const usage = `Crate - self-hosted document archive

Usage:
  crate serve              Start the server (default)
  crate migrate [up|down|status]
                           Manage database migrations
  crate backup --out FILE  Write an encrypted backup (passphrase from --passphrase,
                           CRATE_BACKUP_PASSPHRASE or a prompt)
  crate restore --in FILE  Restore a backup into an empty data dir (--force replaces data)
  crate auth enable-password --user NAME
                           Break-glass: turn password sign-in back on (SSO lock-out)
  crate healthcheck        Exit 0 if the local server is healthy (for Docker)
  crate version            Print the version

Configuration comes from defaults, an optional crate.yaml and CRATE_*
environment variables (CRATE_DATA_DIR, CRATE_DATABASE_URL, CRATE_LISTEN,
CRATE_BASE_PATH, CRATE_LOW_RESOURCE, ...). Nothing is required.
`

func run(args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		_ = fs.Parse(args)
		return serveCmd()
	case "migrate":
		action := "up"
		if len(args) > 0 {
			action = args[0]
		}
		return migrateCmd(action)
	case "backup":
		return backupCmd(args)
	case "restore":
		return restoreCmd(args)
	case "auth":
		return authCmd(args)
	case "healthcheck":
		return healthcheckCmd()
	case "version", "--version", "-v":
		fmt.Println(fullVersion())
		return nil
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("unknown command %q", cmd)
}

func fullVersion() string {
	v := version
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 && v == "dev" {
				v += "+" + s.Value[:7]
			}
		}
	}
	return v
}

func newLogger(cfg config.Config) *slog.Logger {
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		level = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler
	if strings.EqualFold(cfg.LogFormat, "json") {
		h = slog.NewJSONHandler(os.Stderr, opts)
	} else {
		h = slog.NewTextHandler(os.Stderr, opts)
	}
	return slog.New(h)
}

// healthcheckCmd probes /healthz on the configured listen port.
func healthcheckCmd() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	_, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return fmt.Errorf("parse listen address %q: %w", cfg.Listen, err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: HTTP %d", resp.StatusCode)
	}
	return nil
}

func migrateCmd(action string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	switch action {
	case "up":
		if err := st.Migrate(ctx); err != nil {
			return err
		}
		fmt.Println("migrations applied")
	case "down":
		if err := st.MigrateDown(ctx); err != nil {
			return err
		}
		fmt.Println("rolled back one migration")
	case "status":
		lines, err := st.MigrationStatus(ctx)
		if err != nil {
			return err
		}
		for _, l := range lines {
			fmt.Println(l)
		}
	default:
		return errors.New("usage: crate migrate [up|down|status]")
	}
	return nil
}
