package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/term"

	"github.com/crate-docs/crate/internal/backup"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

// passphraseEnv supplies the backup passphrase to the CLI without a prompt.
const passphraseEnv = "CRATE_BACKUP_PASSPHRASE"

// readPassphrase takes the passphrase from the flag, the environment or an
// interactive prompt (stdin is read as a line when it is not a terminal).
func readPassphrase(flagVal string, confirm bool) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	if v := os.Getenv(passphraseEnv); v != "" {
		return v, nil
	}
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, "Backup passphrase: ")
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		if confirm {
			fmt.Fprint(os.Stderr, "Repeat passphrase: ")
			b2, err := term.ReadPassword(fd)
			fmt.Fprintln(os.Stderr)
			if err != nil {
				return "", err
			}
			if string(b) != string(b2) {
				return "", errors.New("the passphrases do not match")
			}
		}
		if len(b) == 0 {
			return "", errors.New("the passphrase is empty")
		}
		return string(b), nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("no passphrase given (use --passphrase, %s or a terminal)", passphraseEnv)
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return "", errors.New("the passphrase is empty")
	}
	return line, nil
}

// backupCmd writes an encrypted backup of the local instance to a file.
// It reads the database and files directly, so it works while Crate runs.
func backupCmd(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	out := fs.String("out", "", "file to write (required)")
	pass := fs.String("passphrase", "", "encryption passphrase (or "+passphraseEnv+"; prompts if omitted)")
	comp := fs.String("compression", "zstd", "zstd or gzip")
	noOrig := fs.Bool("no-originals", false, "leave out original files")
	noArch := fs.Bool("no-archives", false, "leave out archive (searchable PDF) files")
	thumbs := fs.Bool("thumbnails", false, "include thumbnails")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return errors.New("usage: crate backup --out FILE [--passphrase P] [--compression zstd|gzip] [--no-originals] [--no-archives] [--thumbnails]")
	}
	p, err := readPassphrase(*pass, true)
	if err != nil {
		return err
	}
	if len(p) < 8 {
		return errors.New("use a passphrase of at least 8 characters")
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
	files, err := storage.NewLocal(cfg.DataDir)
	if err != nil {
		return err
	}
	tmp := filepath.Join(cfg.DataDir, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}

	tmpOut := *out + ".partial"
	f, err := os.OpenFile(tmpOut, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			_ = os.Remove(tmpOut)
		}
	}()
	c := backup.CompressionByName(*comp)
	enc, err := backup.NewEncryptWriter(f, p, c, backup.DefaultKDF)
	if err != nil {
		return err
	}
	sum, err := backup.WriteArchive(ctx, backup.Source{
		Store: st, Files: files, DataDir: cfg.DataDir, TmpDir: tmp, DatabaseURL: cfg.DatabaseURL, Version: fullVersion(),
	}, backup.Includes{Originals: !*noOrig, Archives: !*noArch, Thumbnails: *thumbs}, c, cfg.LowResource, enc)
	if err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpOut, *out); err != nil {
		return err
	}
	ok = true
	fmt.Printf("backup written to %s: %d documents, %d files\n", *out, sum.Documents, sum.Files)
	if sum.Missing > 0 {
		fmt.Printf("warning: %d files referenced by documents were missing and are not in the backup\n", sum.Missing)
	}
	fmt.Println("Keep the passphrase safe: without it the backup cannot be read.")
	return nil
}

// restoreCmd restores a backup into the configured data directory while
// Crate is stopped. It refuses to touch existing data without --force.
func restoreCmd(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	in := fs.String("in", "", "backup file to read (required)")
	pass := fs.String("passphrase", "", "passphrase (or "+passphraseEnv+"; prompts if omitted)")
	force := fs.Bool("force", false, "replace existing data (the current database and files are kept as .bak)")
	verifyOnly := fs.Bool("verify", false, "only check the passphrase and the file, change nothing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *in == "" {
		return errors.New("usage: crate restore --in FILE [--passphrase P] [--force] [--verify]")
	}
	p, err := readPassphrase(*pass, false)
	if err != nil {
		return err
	}
	f, err := os.Open(*in)
	if err != nil {
		return err
	}
	defer f.Close()
	if *verifyOnly {
		c, err := backup.Verify(f, p)
		if err != nil {
			return friendlyBackupErr(err)
		}
		fmt.Printf("backup is readable: created %s by Crate %s, %d documents, %d files\n",
			c.Manifest.CreatedAt.Format("2006-01-02 15:04"), c.Manifest.CrateVersion, c.Summary.Documents, c.Summary.Files)
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c, err := backup.Restore(ctx, f, p, backup.RestoreOptions{DataDir: cfg.DataDir, DatabaseURL: cfg.DatabaseURL, Force: *force})
	if err != nil {
		return friendlyBackupErr(err)
	}
	fmt.Printf("restored %d documents (%d files) from a backup made %s by Crate %s into %s\n",
		c.Summary.Documents, c.Summary.Files, c.Manifest.CreatedAt.Format("2006-01-02 15:04"), c.Manifest.CrateVersion, cfg.DataDir)
	fmt.Println("Start Crate again; pending migrations are applied on startup.")
	return nil
}

func friendlyBackupErr(err error) error {
	switch {
	case errors.Is(err, backup.ErrWrongPassphrase):
		return errors.New("wrong passphrase (or the file is not a Crate backup)")
	case errors.Is(err, backup.ErrNotEmpty):
		return fmt.Errorf("%w (pass --force to replace it)", err)
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, backup.ErrCorrupt):
		return errors.New("the backup file is damaged or incomplete; nothing was changed")
	}
	return err
}
