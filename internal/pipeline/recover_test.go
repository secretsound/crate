package pipeline

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/store"
)

func recoverStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "recover.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestRecoverStuckRequeuesOrphansOnly(t *testing.T) {
	ctx := context.Background()
	st := recoverStore(t)
	q := jobs.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	orphan := &store.Document{Title: "orphan", OriginalFilename: "orphan.pdf", MimeType: "application/pdf", Checksum: store.NewID(), OriginalKey: "originals/orphan", Status: store.StatusProcessing}
	if err := st.CreateDocument(ctx, orphan); err != nil {
		t.Fatal(err)
	}
	waiting := &store.Document{Title: "waiting", OriginalFilename: "waiting.pdf", MimeType: "application/pdf", Checksum: store.NewID(), OriginalKey: "originals/waiting", Status: store.StatusPending}
	if err := st.CreateDocument(ctx, waiting); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnqueueJob(ctx, JobType, &waiting.ID, []byte(`{"documentId":"`+waiting.ID+`"}`), 3); err != nil {
		t.Fatal(err)
	}
	n, err := RecoverStuck(ctx, st, q, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("requeued = %d, want 1", n)
	}
	var pending int
	if err := st.QueryRow(ctx, `SELECT COUNT(*) FROM jobs WHERE document_id = ? AND status = 'pending'`, waiting.ID).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("waiting jobs = %d %v", pending, err)
	}
	got, err := st.GetDocument(ctx, orphan.ID)
	if err != nil || got.Status != store.StatusPending {
		t.Fatalf("orphan status = %s %v", got.Status, err)
	}
	n, err = RecoverStuck(ctx, st, q, nil)
	if err != nil || n != 0 {
		t.Fatalf("second pass = %d %v", n, err)
	}
}

func TestRecoverStuckAbandonsStaleRun(t *testing.T) {
	ctx := context.Background()
	st := recoverStore(t)
	q := jobs.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	doc := &store.Document{Title: "hung", OriginalFilename: "hung.pdf", MimeType: "application/pdf", Checksum: store.NewID(), OriginalKey: "originals/hung", Status: store.StatusProcessing}
	if err := st.CreateDocument(ctx, doc); err != nil {
		t.Fatal(err)
	}
	job, err := st.EnqueueJob(ctx, JobType, &doc.ID, []byte(`{}`), 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ClaimJob(ctx); err != nil {
		t.Fatal(err)
	}
	locked := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Microsecond).Format("2006-01-02T15:04:05.000000Z")
	if _, err := st.Exec(ctx, `UPDATE jobs SET locked_at = ? WHERE id = ?`, locked, job.ID); err != nil {
		t.Fatal(err)
	}
	n, err := RecoverStuck(ctx, st, q, nil)
	if err != nil || n != 1 {
		t.Fatalf("requeued = %d %v", n, err)
	}
	var failed, pending int
	if err := st.QueryRow(ctx, `SELECT COUNT(*) FROM jobs WHERE document_id = ? AND status = 'failed'`, doc.ID).Scan(&failed); err != nil || failed != 1 {
		t.Fatalf("failed = %d %v", failed, err)
	}
	if err := st.QueryRow(ctx, `SELECT COUNT(*) FROM jobs WHERE document_id = ? AND status = 'pending'`, doc.ID).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("pending = %d %v", pending, err)
	}
}

func TestKickBumpsPendingAndRefusesFreshRun(t *testing.T) {
	ctx := context.Background()
	st := recoverStore(t)
	q := jobs.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	doc := &store.Document{Title: "later", OriginalFilename: "later.pdf", MimeType: "application/pdf", Checksum: store.NewID(), OriginalKey: "originals/later", Status: store.StatusPending}
	if err := st.CreateDocument(ctx, doc); err != nil {
		t.Fatal(err)
	}
	job, err := q.Enqueue(ctx, JobType, &doc.ID, Payload{DocumentID: doc.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RetryJob(ctx, job.ID, "boom", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := Kick(ctx, st, q, doc.ID); err != nil {
		t.Fatal(err)
	}
	claimed, err := st.ClaimJob(ctx)
	if err != nil || claimed == nil || claimed.ID != job.ID {
		t.Fatalf("claim = %+v %v", claimed, err)
	}
	if err := Kick(ctx, st, q, doc.ID); !errors.Is(err, store.ErrBusy) {
		t.Fatalf("fresh run err = %v", err)
	}
}
