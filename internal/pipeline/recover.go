package pipeline

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/store"
)

// ProcessStall is how long a processing job may run before it is treated as
// interrupted and put back on the queue. OCR and transcription each give up
// sooner than this.
const ProcessStall = 30 * time.Minute

// waitingJobTypes are the jobs that hold a document in pending or processing.
// "barcode" is the separator pre-stage.
func waitingJobTypes() []string {
	return []string{JobType, "barcode"}
}

// RecoverStuck puts interrupted documents back on the queue. A running job
// that this process is still working on is cancelled once it is older than
// ProcessStall. A running job with no worker is failed and the document is
// queued again. Documents left pending or processing with no live job are
// queued again.
func RecoverStuck(ctx context.Context, st *store.Store, q *jobs.Queue, log *slog.Logger) (int, error) {
	if log == nil {
		log = slog.Default()
	}
	types := waitingJobTypes()
	staleBefore := time.Now().Add(-ProcessStall)
	stale, err := st.StaleRunningJobs(ctx, types, staleBefore)
	if err != nil {
		return 0, err
	}
	abandoned := 0
	for _, id := range stale {
		if q.Cancel(id) {
			continue
		}
		if err := st.FailJobs(ctx, []string{id}, store.InterruptedJobError); err != nil {
			return 0, err
		}
		abandoned++
	}
	docs, err := st.DocumentsWithoutLiveJob(ctx, types)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range docs {
		if err := st.SetDocumentStatus(ctx, id, store.StatusPending, nil); err != nil {
			log.Warn("reset stuck document", "document", id, "err", err)
			continue
		}
		if _, err := q.Enqueue(ctx, JobType, &id, Payload{DocumentID: id}); err != nil {
			log.Warn("requeue stuck document", "document", id, "err", err)
			continue
		}
		n++
	}
	if n > 0 || abandoned > 0 {
		log.Info("requeued stuck documents", "requeued", n, "abandoned", abandoned)
	}
	return n, nil
}

// Kick runs processing for one document now. A worker already inside the job
// is asked to stop so the same job can start over. A job this process is not
// running, and that started recently, returns store.ErrBusy.
func Kick(ctx context.Context, st *store.Store, q *jobs.Queue, documentID string) error {
	types := waitingJobTypes()
	live, err := st.LiveDocumentJobs(ctx, documentID, types)
	if err != nil {
		return err
	}
	staleBefore := time.Now().Add(-ProcessStall)
	for _, j := range live {
		if j.Status == store.JobRunning && !q.InFlight(j.ID) && jobFresh(j, staleBefore) {
			return store.ErrBusy
		}
	}
	var pending, stale []string
	cancelled := false
	for _, j := range live {
		if j.Status != store.JobRunning {
			pending = append(pending, j.ID)
			continue
		}
		if q.Cancel(j.ID) {
			cancelled = true
			continue
		}
		stale = append(stale, j.ID)
	}
	if err := st.FailJobs(ctx, stale, store.InterruptedJobError); err != nil {
		return err
	}
	if cancelled {
		for _, id := range pending {
			if err := st.DeleteJob(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
		return markWaiting(ctx, st, q, documentID)
	}
	if len(pending) > 0 {
		if err := st.RetryJobNow(ctx, pending[0]); err != nil {
			if errors.Is(err, store.ErrInvalidInput) {
				return store.ErrBusy
			}
			return err
		}
		for _, id := range pending[1:] {
			if err := st.DeleteJob(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
		return markWaiting(ctx, st, q, documentID)
	}
	if err := markWaiting(ctx, st, q, documentID); err != nil {
		return err
	}
	_, err = q.Enqueue(ctx, JobType, &documentID, Payload{DocumentID: documentID})
	return err
}

func markWaiting(ctx context.Context, st *store.Store, q *jobs.Queue, documentID string) error {
	if err := st.SetDocumentStatus(ctx, documentID, store.StatusPending, nil); err != nil {
		return err
	}
	q.Wake()
	return nil
}

func jobFresh(j store.LiveJob, staleBefore time.Time) bool {
	return j.LockedAt != nil && !j.LockedAt.Before(staleBefore)
}
