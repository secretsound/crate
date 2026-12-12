package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/term"

	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/sso"
	"github.com/crate-docs/crate/internal/store"
)

const newPasswordEnv = "CRATE_NEW_PASSWORD"

const authUsage = `usage: crate auth enable-password --user NAME [--password P]

Break-glass for single sign-on: turns password sign-in back on (after "Disable
password login" locked you out, for example because the identity provider is
down). If the account has no password (it was created by SSO) a new one is set;
it is read from --password, ` + newPasswordEnv + ` or a prompt.
Alternatively start Crate with CRATE_FORCE_PASSWORD_LOGIN=true.`

// authCmd implements "crate auth ...".
func authCmd(args []string) error {
	if len(args) == 0 || args[0] != "enable-password" {
		return errors.New(authUsage)
	}
	fs := flag.NewFlagSet("auth enable-password", flag.ContinueOnError)
	user := fs.String("user", "", "username of the account to sign in with (required)")
	pass := fs.String("password", "", "new password (or "+newPasswordEnv+"; prompts if needed)")
	setPass := fs.Bool("set-password", false, "set a new password even if the account already has one")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *user == "" {
		return errors.New(authUsage)
	}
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
	if err := st.Migrate(ctx); err != nil {
		return err
	}
	u, err := st.GetUserByUsername(ctx, strings.TrimSpace(*user))
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("no user named %q", *user)
	}
	if err != nil {
		return err
	}
	box, err := secrets.Load(cfg.DataDir)
	if err != nil {
		return err
	}
	if err := sso.New(st, box, cfg).DisablePasswordOff(ctx); err != nil {
		return err
	}
	if u.Disabled {
		fmt.Fprintf(os.Stderr, "note: %s is disabled; enable the account on the Users page.\n", u.Username)
	}
	if *setPass || strings.HasPrefix(u.PasswordHash, "!") || u.PasswordHash == "" {
		pw, err := readNewPassword(*pass)
		if err != nil {
			return err
		}
		if err := auth.ValidatePassword(pw); err != nil {
			return err
		}
		hash, err := auth.HashPassword(pw)
		if err != nil {
			return err
		}
		if err := st.UpdateUserPassword(ctx, u.ID, hash); err != nil {
			return err
		}
		_ = st.ClearProvisioned(ctx, u.ID)
		fmt.Printf("set a new password for %s\n", u.Username)
	}
	_ = st.Audit(ctx, &u.ID, "auth.enable_password", "user", u.ID, map[string]string{"by": "cli"})
	fmt.Println("password sign-in is enabled again.")
	if cfg.OIDC.DisablePassword != nil && *cfg.OIDC.DisablePassword {
		fmt.Println("warning: CRATE_OIDC_DISABLE_PASSWORD / oidc.disablePassword is set in the environment or crate.yaml and")
		fmt.Println("         still disables password login; remove it, or start Crate with CRATE_FORCE_PASSWORD_LOGIN=true.")
	}
	return nil
}

func readNewPassword(flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	if v := os.Getenv(newPasswordEnv); v != "" {
		return v, nil
	}
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, "New password: ")
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		fmt.Fprint(os.Stderr, "Repeat password: ")
		b2, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		if string(b) != string(b2) {
			return "", errors.New("the passwords do not match")
		}
		return string(b), nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("no password given (use --password, %s or a terminal)", newPasswordEnv)
	}
	return strings.TrimRight(line, "\r\n"), nil
}
