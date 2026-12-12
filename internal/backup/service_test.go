package backup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

type env struct {
	dir   string
	store *store.Store
	files *storage.Local
	svc   *Service
	box   *secrets.Box
	clock atomic.Int64
	doc   *store.Document
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	e := &env{dir: t.TempDir()}
	e.clock.Store(time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC).Unix())
	var err error
	if e.store, err = store.Open(ctx, "sqlite://"+filepath.Join(e.dir, "crate.db")); err != nil {
		t.Fatal(err)
	}
	if err := e.store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.store.Close() })
	if e.files, err = storage.NewLocal(e.dir); err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{7}, 32)
	if e.box, err = secrets.New(key); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.dir, "secret.key"), []byte("abcd\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	content := []byte("%PDF-1.4 hello backup")
	sum := "deadbeef"
	okey := "originals/" + sum
	if err := e.files.Put(ctx, okey, bytes.NewReader(content)); err != nil {
		t.Fatal(err)
	}
	e.doc = &store.Document{Title: "Invoice", OriginalFilename: "invoice.pdf", MimeType: "application/pdf",
		Size: int64(len(content)), Checksum: sum, OriginalKey: okey}
	if err := e.store.CreateDocument(ctx, e.doc); err != nil {
		t.Fatal(err)
	}
	e.svc, err = New(ctx, Options{
		Store: e.store, Files: e.files, Box: e.box, DataDir: e.dir, TmpDir: filepath.Join(e.dir, "tmp"),
		DatabaseURL: "sqlite://" + filepath.Join(e.dir, "crate.db"), Version: "test",
		Now: func() time.Time { return time.Unix(e.clock.Add(1), 0).UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) configure(t *testing.T, keep int) {
	t.Helper()
	cfg := e.svc.DefaultConfig()
	cfg.Enabled, cfg.Keep = true, keep
	cfg.Target.Dir = filepath.Join(e.dir, "backups")
	if err := e.svc.SetConfig(context.Background(), cfg, Secrets{Passphrase: "correct horse battery"}); err != nil {
		t.Fatal(err)
	}
}

func TestBackupRoundtripRestoreToTempDir(t *testing.T) {
	ctx := context.Background()
	for _, comp := range []string{"zstd", "gzip"} {
		t.Run(comp, func(t *testing.T) {
			e := newEnv(t)
			e.configure(t, 5)
			cfg := e.svc.Config()
			cfg.Compression = "zstd"
			if comp == "gzip" {
				cfg.Compression = "gzip"
			}
			if err := e.svc.SetConfig(ctx, cfg, Secrets{}); err != nil {
				t.Fatal(err)
			}
			run, err := e.svc.RunNow(ctx, "manual")
			if err != nil {
				t.Fatal(err)
			}
			if run.Status != "ok" || run.SizeBytes == 0 || run.Documents != 1 {
				t.Fatalf("run = %+v", run)
			}
			if _, c, err := e.svc.Verify(ctx, run.ID); err != nil || !c.Manifest.SecretKey || c.Summary.Files != 1 {
				t.Fatalf("verify: %v %+v", err, c)
			}

			rc, _, _, err := e.svc.Open(ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			blob := new(bytes.Buffer)
			if _, err := blob.ReadFrom(rc); err != nil {
				t.Fatal(err)
			}
			rc.Close()
			if bytes.Contains(blob.Bytes(), []byte("hello backup")) || bytes.Contains(blob.Bytes(), []byte("SQLite format")) {
				t.Fatal("backup is not encrypted")
			}

			dest := t.TempDir()
			dbURL := "sqlite://" + filepath.Join(dest, "crate.db")
			if _, err := Restore(ctx, bytes.NewReader(blob.Bytes()), "correct horse battery", RestoreOptions{DataDir: dest, DatabaseURL: dbURL}); err != nil {
				t.Fatal(err)
			}
			st, err := store.Open(ctx, dbURL)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			got, err := st.GetDocument(ctx, e.doc.ID)
			if err != nil || got.Title != "Invoice" {
				t.Fatalf("restored doc = %+v, %v", got, err)
			}
			b, err := os.ReadFile(filepath.Join(dest, e.doc.OriginalKey))
			if err != nil || string(b) != "%PDF-1.4 hello backup" {
				t.Fatalf("restored file = %q, %v", b, err)
			}
			if k, _ := os.ReadFile(filepath.Join(dest, "secret.key")); string(k) != "abcd\n" {
				t.Fatalf("secret.key = %q", k)
			}
			if ents, _ := filepath.Glob(filepath.Join(dest, ".restore-*")); len(ents) != 0 {
				t.Fatalf("staging left behind: %v", ents)
			}

			// A second restore into the same (now populated) directory is refused.
			_, err = Restore(ctx, bytes.NewReader(blob.Bytes()), "correct horse battery", RestoreOptions{DataDir: dest, DatabaseURL: dbURL})
			if !errors.Is(err, ErrNotEmpty) {
				t.Fatalf("want ErrNotEmpty, got %v", err)
			}
			st.Close()
			if _, err := Restore(ctx, bytes.NewReader(blob.Bytes()), "correct horse battery", RestoreOptions{DataDir: dest, DatabaseURL: dbURL, Force: true}); err != nil {
				t.Fatalf("forced restore: %v", err)
			}
			if m, _ := filepath.Glob(filepath.Join(dest, "crate.db.before-restore-*")); len(m) != 1 {
				t.Fatalf("old database was not kept aside: %v", m)
			}
		})
	}
}

func TestRestoreLiveDatabase(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.configure(t, 5)
	run, err := e.svc.RunNow(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	rc, _, _, _ := e.svc.Open(ctx, run.ID)
	defer rc.Close()

	// A fresh instance with its own empty, migrated database.
	dest := t.TempDir()
	fresh, err := store.Open(ctx, "sqlite://"+filepath.Join(dest, "crate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	if err := fresh.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(ctx, rc, "correct horse battery", RestoreOptions{DataDir: dest, Live: fresh}); err != nil {
		t.Fatal(err)
	}
	if got, err := fresh.GetDocument(ctx, e.doc.ID); err != nil || got.Title != "Invoice" {
		t.Fatalf("live restore: %+v %v", got, err)
	}
}

func TestWrongPassphraseAndTamper(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.configure(t, 5)
	run, err := e.svc.RunNow(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.dir, "backups", run.Name)
	blob, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(bytes.NewReader(blob), "not the passphrase"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("want ErrWrongPassphrase, got %v", err)
	}
	// Restoring with a wrong passphrase must not touch the destination.
	dest := t.TempDir()
	if _, err := Restore(ctx, bytes.NewReader(blob), "nope nope nope", RestoreOptions{DataDir: dest, DatabaseURL: "sqlite://" + filepath.Join(dest, "crate.db")}); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("restore: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "crate.db")); err == nil {
		t.Fatal("database written despite wrong passphrase")
	}

	bad := append([]byte(nil), blob...)
	bad[len(bad)/2] ^= 0x55
	if _, err := Verify(bytes.NewReader(bad), "correct horse battery"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("tampered: want ErrCorrupt, got %v", err)
	}
	if _, err := Verify(bytes.NewReader(blob[:len(blob)-40]), "correct horse battery"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("truncated: want ErrCorrupt, got %v", err)
	}
	if _, err := Verify(strings.NewReader("hello world, definitely not a backup"), "x"); !errors.Is(err, ErrNotBackup) {
		t.Fatalf("garbage: want ErrNotBackup, got %v", err)
	}

	// The service records a failed verification.
	if err := os.WriteFile(path, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Verify(ctx, run.ID); err == nil {
		t.Fatal("service verify accepted a tampered backup")
	}
	if r, _ := e.svc.GetRun(ctx, run.ID); r.VerifyError == "" || r.VerifiedAt == nil {
		t.Fatalf("verification result not recorded: %+v", r)
	}
}

func TestRetentionPruning(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.configure(t, 2)
	var names []string
	for i := 0; i < 4; i++ {
		run, err := e.svc.RunNow(ctx, "schedule")
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, run.Name)
	}
	ents, _ := filepath.Glob(filepath.Join(e.dir, "backups", "*"+FileExt))
	if len(ents) != 2 {
		t.Fatalf("want 2 files kept, got %v", ents)
	}
	for _, n := range names[2:] {
		if _, err := os.Stat(filepath.Join(e.dir, "backups", n)); err != nil {
			t.Fatalf("newest backup %s was pruned", n)
		}
	}
	hist, _ := e.svc.History(ctx, 10)
	avail := 0
	for _, r := range hist {
		if r.Available {
			avail++
		}
	}
	if len(hist) != 4 || avail != 2 {
		t.Fatalf("history: %d runs, %d available", len(hist), avail)
	}
}

func TestHealthOverdue(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.configure(t, 3)
	if h := e.svc.Health(ctx); !h.Never || !h.Overdue {
		t.Fatalf("no backup yet should be overdue: %+v", h)
	}
	if _, err := e.svc.RunNow(ctx, "manual"); err != nil {
		t.Fatal(err)
	}
	if h := e.svc.Health(ctx); h.Never || h.Overdue || h.LastSuccess == nil {
		t.Fatalf("fresh backup should be healthy: %+v", h)
	}
	e.clock.Add(int64(3 * 24 * time.Hour / time.Second)) // > 2x a daily schedule
	if h := e.svc.Health(ctx); !h.Overdue {
		t.Fatalf("3 days later a daily backup is overdue: %+v", h)
	}
}

func TestFailedBackupIsRecordedAndCleanedUp(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.configure(t, 3)
	// Make the target folder impossible to create.
	blocker := filepath.Join(e.dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := e.svc.Config()
	cfg.Target.Dir = filepath.Join(blocker, "sub")
	if err := e.svc.SetConfig(ctx, cfg, Secrets{}); err != nil {
		t.Fatal(err)
	}
	run, err := e.svc.RunNow(ctx, "manual")
	if err == nil || run == nil || run.Status != "failed" || run.Error == "" {
		t.Fatalf("want a recorded failure, got %+v, %v", run, err)
	}
	if h := e.svc.Health(ctx); h.LastFailure == "" {
		t.Fatal("health should show the last failure")
	}
}

func TestConfigSecretsAreSealed(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	cfg := e.svc.DefaultConfig()
	cfg.Enabled = true
	if err := e.svc.SetConfig(ctx, cfg, Secrets{}); !errors.Is(err, ErrNoPassphrase) {
		t.Fatalf("enabling without passphrase: %v", err)
	}
	cfg.Enabled = false
	cfg.Target = TargetConfig{Kind: TargetS3, Bucket: "b", AccessKey: "AK"}
	if err := e.svc.SetConfig(ctx, cfg, Secrets{Passphrase: "short"}); err == nil {
		t.Fatal("short passphrase accepted")
	}
	if err := e.svc.SetConfig(ctx, cfg, Secrets{Passphrase: "long enough passphrase", S3Secret: "SECRET-VALUE"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := e.store.GetSettings(ctx)
	stored := string(raw[KeyConfig])
	for _, leak := range []string{"long enough passphrase", "SECRET-VALUE"} {
		if strings.Contains(stored, leak) {
			t.Fatalf("settings contain plaintext %q: %s", leak, stored)
		}
	}
	v := e.svc.View()
	if !v.HasPassphrase || !v.HasSecretKey || v.PassphraseSealed != "" || v.Target.SecretKeySealed != "" {
		t.Fatalf("view leaks or misreports secrets: %+v", v)
	}
	// Unrelated saves keep the stored secrets.
	if err := e.svc.SetConfig(ctx, e.svc.Config(), Secrets{}); err != nil {
		t.Fatal(err)
	}
	if !e.svc.View().HasPassphrase {
		t.Fatal("passphrase lost on save without secrets")
	}
}

func TestTargetValidation(t *testing.T) {
	for _, tc := range []TargetConfig{
		{Kind: "ftp"}, {Kind: TargetLocal}, {Kind: TargetS3, Bucket: "b"}, {Kind: TargetSFTP, Host: "h"}, {Kind: TargetRemote},
		{Kind: TargetS3, Bucket: "b", AccessKey: "a", SecretKeySealed: "s", Dir: "../x"},
	} {
		if err := tc.Validate(); err == nil {
			t.Errorf("%+v should be invalid", tc)
		}
	}
	if !IsBackupName(Name(time.Now())) || IsBackupName("../crate-x.crbk") || IsBackupName("notes.txt") {
		t.Error("IsBackupName")
	}
}

func TestRestoreRejectsPathEscape(t *testing.T) {
	if validFileKey("originals/../../etc/passwd") || validFileKey("/etc/passwd") || validFileKey("other/x") {
		t.Fatal("unsafe file keys accepted")
	}
	if !validFileKey("originals/ab/cd") || !validFileKey("thumbnails/x.webp") {
		t.Fatal("safe file keys rejected")
	}
}
