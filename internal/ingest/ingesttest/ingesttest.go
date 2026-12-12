// Package ingesttest builds an in-process ingest stack (SQLite, local
// storage, job queue that is not running) for source package tests.
package ingesttest

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

// Env is a test ingest environment.
type Env struct {
	Store   *store.Store
	Storage storage.Storage
	Ingest  *ingest.Service
	Broker  *events.Broker
	Queue   *jobs.Queue
	Box     *secrets.Box
	DataDir string
	Log     *slog.Logger
}

// New returns a migrated environment cleaned up with t.
func New(t testing.TB) *Env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(dir, "crate.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	files, err := storage.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	broker := events.NewBroker()
	queue := jobs.New(st, log, 1)
	box, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return &Env{
		Store: st, Storage: files, Broker: broker, Queue: queue, Box: box, DataDir: dir, Log: log,
		Ingest: ingest.New(st, files, queue, broker, log, filepath.Join(dir, "tmp")),
	}
}

// Docs returns all live documents, oldest first.
func (e *Env) Docs(t testing.TB) []*store.Document {
	t.Helper()
	docs, _, _, err := e.Store.ListDocuments(context.Background(), store.DocumentFilter{Sort: "createdAt", Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	return docs
}

// Content reads a document's original file.
func (e *Env) Content(t testing.TB, d *store.Document) []byte {
	t.Helper()
	r, _, err := e.Storage.Open(context.Background(), d.OriginalKey)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
