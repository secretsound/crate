package store

import (
	"context"
	"testing"
	"time"
)

func TestStuckDocuments(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		types := []string{"process_document", "barcode"}

		orphan := mustDoc(t, s, "orphan", func(d *Document) { d.Status = StatusProcessing })
		hung := mustDoc(t, s, "hung", func(d *Document) { d.Status = StatusProcessing })
		job, err := s.EnqueueJob(ctx, "process_document", &hung.ID, []byte(`{}`), 3)
		if err != nil {
			t.Fatal(err)
		}
		claimed, err := s.ClaimJob(ctx)
		if err != nil || claimed == nil || claimed.ID != job.ID {
			t.Fatalf("claim = %+v %v", claimed, err)
		}
		if _, err := s.Exec(ctx, `UPDATE jobs SET locked_at = ? WHERE id = ?`, s.ts(time.Now().Add(-2*time.Hour)), job.ID); err != nil {
			t.Fatal(err)
		}

		waiting := mustDoc(t, s, "waiting", func(d *Document) { d.Status = StatusPending })
		if _, err := s.EnqueueJob(ctx, "process_document", &waiting.ID, []byte(`{}`), 3); err != nil {
			t.Fatal(err)
		}
		barcode := mustDoc(t, s, "barcode", func(d *Document) { d.Status = StatusPending })
		if _, err := s.EnqueueJob(ctx, "barcode", &barcode.ID, []byte(`{}`), 3); err != nil {
			t.Fatal(err)
		}
		mustDoc(t, s, "ready", func(d *Document) { d.Status = StatusReady })
		mustDoc(t, s, "failed", func(d *Document) { d.Status = StatusFailed })
		trashed := mustDoc(t, s, "trashed", func(d *Document) { d.Status = StatusPending })
		if err := s.TrashDocument(ctx, trashed.ID); err != nil {
			t.Fatal(err)
		}

		stuck, err := s.DocumentsWithoutLiveJob(ctx, types)
		if err != nil {
			t.Fatal(err)
		}
		if len(stuck) != 1 || stuck[0] != orphan.ID {
			t.Fatalf("stuck = %v, want %s", stuck, orphan.ID)
		}
		stale, err := s.StaleRunningJobs(ctx, types, time.Now().Add(-30*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if len(stale) != 1 || stale[0] != job.ID {
			t.Fatalf("stale = %v, want %s", stale, job.ID)
		}
		if err := s.FailJobs(ctx, stale, InterruptedJobError); err != nil {
			t.Fatal(err)
		}
		stuck, err = s.DocumentsWithoutLiveJob(ctx, types)
		if err != nil {
			t.Fatal(err)
		}
		if len(stuck) != 2 || stuck[0] != orphan.ID || stuck[1] != hung.ID {
			t.Fatalf("stuck after abandon = %v", stuck)
		}
		live, err := s.LiveDocumentJobs(ctx, waiting.ID, types)
		if err != nil || len(live) != 1 || live[0].Status != JobPending {
			t.Fatalf("waiting jobs = %+v %v", live, err)
		}
	})
}
