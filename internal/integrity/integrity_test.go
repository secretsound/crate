package integrity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/sysconf"
)

type env struct {
	dir   string
	store *store.Store
	files *storage.Local
	svc   *Service
	br    *events.Broker
	fired chan events.DomainEvent
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	e := &env{dir: t.TempDir(), fired: make(chan events.DomainEvent, 4)}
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
	e.br = events.NewBroker()
	e.br.OnDomain(func(ev events.DomainEvent) {
		if ev.Type == events.IntegrityFailed {
			e.fired <- ev
		}
	})
	e.svc = New(Options{Store: e.store, Files: e.files, Broker: e.br,
		Config: func() sysconf.ScrubConfig {
			return sysconf.ScrubConfig{Enabled: true, Schedule: "weekly", RateMBps: 1000}
		}})
	return e
}

// addDoc stores content as an original and records its true SHA-256.
func (e *env) addDoc(t *testing.T, name, content string) (*store.Document, string) {
	t.Helper()
	sum := sha256.Sum256([]byte(content))
	hexSum := hex.EncodeToString(sum[:])
	key := "originals/" + hexSum
	if err := e.files.Put(context.Background(), key, bytes.NewReader([]byte(content))); err != nil {
		t.Fatal(err)
	}
	d := &store.Document{Title: name, OriginalFilename: name, MimeType: "text/plain", Size: int64(len(content)), Checksum: hexSum, OriginalKey: key}
	if err := e.store.CreateDocument(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	return d, key
}

func TestScrubCleanThenDetectsTamperingAndMissing(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	good, _ := e.addDoc(t, "good.txt", "all fine here")
	bad, badKey := e.addDoc(t, "bad.txt", "will be tampered")
	gone, goneKey := e.addDoc(t, "gone.txt", "will vanish")

	run, err := e.svc.RunNow(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "ok" || run.FilesChecked != 3 || run.ProblemCount != 0 {
		t.Fatalf("clean run = %+v", run)
	}
	select {
	case <-e.fired:
		t.Fatal("event emitted for a clean run")
	default:
	}

	// Flip a byte on disk without changing the size, and delete another file.
	p := filepath.Join(e.dir, filepath.FromSlash(badKey))
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	b[0] ^= 0xff
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(e.dir, filepath.FromSlash(goneKey))); err != nil {
		t.Fatal(err)
	}

	run, err = e.svc.RunNow(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "failed" || run.ProblemCount != 2 {
		t.Fatalf("tampered run = %+v", run)
	}
	kinds := map[string]string{}
	for _, pr := range run.Problems {
		kinds[pr.DocumentID] = pr.Kind
	}
	if kinds[bad.ID] != KindCorrupt || kinds[gone.ID] != KindMissing || kinds[good.ID] != "" {
		t.Fatalf("problems = %+v", run.Problems)
	}
	select {
	case ev := <-e.fired:
		if ev.Type != events.IntegrityFailed || ev.Error == "" {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("integrity.failed was not emitted")
	}

	latest, err := e.svc.Latest(ctx)
	if err != nil || latest.ID != run.ID || latest.ProblemCount != 2 {
		t.Fatalf("latest = %+v %v", latest, err)
	}
	full, err := e.svc.Get(ctx, run.ID)
	if err != nil || len(full.Problems) != 2 {
		t.Fatalf("get = %+v %v", full, err)
	}
}

func TestScrubWithoutStoredChecksumUsesBaseline(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	// Archives have no stored hash: the first run records one, a later silent
	// change (same size and mtime, different bytes) is reported.
	d, _ := e.addDoc(t, "doc.txt", "original")
	akey := "archive/" + d.ID + ".pdf"
	if err := e.files.Put(ctx, akey, bytes.NewReader([]byte("archive-v1"))); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Exec(ctx, `UPDATE documents SET archive_key = ? WHERE id = ?`, akey, d.ID); err != nil {
		t.Fatal(err)
	}
	run, err := e.svc.RunNow(ctx, "manual")
	if err != nil || run.Status != "ok" || run.FilesChecked != 2 {
		t.Fatalf("first run = %+v %v", run, err)
	}

	p := filepath.Join(e.dir, filepath.FromSlash(akey))
	info, _ := os.Stat(p)
	if err := os.WriteFile(p, []byte("archive-XX"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	run, err = e.svc.RunNow(ctx, "manual")
	if err != nil || run.Status != "failed" || run.ProblemCount != 1 || run.Problems[0].File != "archive" {
		t.Fatalf("second run = %+v %v", run, err)
	}
}

func TestBusyAndCancel(t *testing.T) {
	e := newEnv(t)
	e.addDoc(t, "a.txt", "a")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	run, err := e.svc.RunNow(ctx, "manual")
	if err == nil && (run == nil || run.Status == "ok") {
		// A cancelled context must not be reported as a clean pass.
		t.Fatalf("cancelled run = %+v, %v", run, err)
	}
	if e.svc.Status().Running {
		t.Fatal("still marked running")
	}
}
