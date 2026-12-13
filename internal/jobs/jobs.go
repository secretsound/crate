// Package jobs runs background work from the database-backed queue with a
// fixed-size worker pool and exponential-backoff retries.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// Handler processes one job. Returning an error schedules a retry unless
// the error is wrapped with Permanent or attempts are exhausted.
type Handler func(ctx context.Context, job *store.Job) error

// FailureHook is called after a handler error; final is true when the job
// will not be retried.
type FailureHook func(ctx context.Context, job *store.Job, err error, final bool)

type permanentError struct{ err error }

func (p permanentError) Error() string { return p.err.Error() }
func (p permanentError) Unwrap() error { return p.err }

// Permanent marks an error as non-retryable.
func Permanent(err error) error { return permanentError{err} }

// Queue dispatches jobs to registered handlers.
type Queue struct {
	store      *store.Store
	log        *slog.Logger
	workers    int
	handlers   map[string]Handler
	onFailure  FailureHook
	wake       chan struct{}
	poll       time.Duration
	backoff    func(attempt int) time.Duration
	stall      time.Duration
	stallTypes map[string]bool
	mu         sync.Mutex
	inflight   map[string]context.CancelFunc
}

func New(s *store.Store, log *slog.Logger, workers int) *Queue {
	if workers < 1 {
		workers = 1
	}
	return &Queue{
		store:      s,
		log:        log,
		workers:    workers,
		handlers:   map[string]Handler{},
		wake:       make(chan struct{}, 1),
		poll:       2 * time.Second,
		inflight:   map[string]context.CancelFunc{},
		stallTypes: map[string]bool{},
		backoff: func(attempt int) time.Duration {
			return time.Duration(attempt*attempt) * 15 * time.Second
		},
	}
}

// SetStall limits how long a job of one of the named types may run. When the
// limit is hit the job is returned to the queue without using an attempt.
// Call before Run.
func (q *Queue) SetStall(types []string, d time.Duration) {
	q.stall = d
	q.stallTypes = map[string]bool{}
	for _, t := range types {
		q.stallTypes[t] = true
	}
}

// InFlight reports whether this process is currently running the job.
func (q *Queue) InFlight(id string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	_, ok := q.inflight[id]
	return ok
}

// Cancel asks the worker running id to stop. It reports whether this process
// was running the job.
func (q *Queue) Cancel(id string) bool {
	q.mu.Lock()
	cancel := q.inflight[id]
	q.mu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

func (q *Queue) track(id string, cancel context.CancelFunc) {
	q.mu.Lock()
	q.inflight[id] = cancel
	q.mu.Unlock()
}

func (q *Queue) untrack(id string) {
	q.mu.Lock()
	delete(q.inflight, id)
	q.mu.Unlock()
}

// Register sets the handler for a job type. Call before Run.
func (q *Queue) Register(typ string, h Handler) { q.handlers[typ] = h }

// OnFailure sets a hook invoked on handler errors.
func (q *Queue) OnFailure(h FailureHook) { q.onFailure = h }

// SetBackoff overrides the retry delay function (useful in tests).
func (q *Queue) SetBackoff(f func(attempt int) time.Duration) { q.backoff = f }

// Enqueue stores a job and wakes an idle worker.
func (q *Queue) Enqueue(ctx context.Context, typ string, documentID *string, payload any) (*store.Job, error) {
	var raw []byte
	if payload != nil {
		var err error
		if raw, err = json.Marshal(payload); err != nil {
			return nil, err
		}
	}
	j, err := q.store.EnqueueJob(ctx, typ, documentID, raw, 3)
	if err != nil {
		return nil, err
	}
	q.Wake()
	return j, nil
}

// Wake nudges the workers to check for new jobs.
func (q *Queue) Wake() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Run processes jobs until ctx is cancelled, then waits for in-flight jobs
// to stop. Interrupted jobs are returned to the queue.
func (q *Queue) Run(ctx context.Context) {
	if n, err := q.store.ResetRunningJobs(ctx); err != nil {
		q.log.Error("reset running jobs", "err", err)
	} else if n > 0 {
		q.log.Info("requeued interrupted jobs", "count", n)
	}
	var wg sync.WaitGroup
	for i := range q.workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q.worker(ctx, i)
		}()
	}
	wg.Wait()
}

func (q *Queue) worker(ctx context.Context, id int) {
	log := q.log.With("worker", id)
	ticker := time.NewTicker(q.poll)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		job, err := q.store.ClaimJob(ctx)
		if err != nil {
			if ctx.Err() == nil {
				log.Error("claim job", "err", err)
			}
		}
		if job != nil {
			q.execute(ctx, log, job)
			// Wake a sibling in case more work is waiting.
			q.Wake()
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-q.wake:
		case <-ticker.C:
		}
	}
}

func (q *Queue) execute(ctx context.Context, log *slog.Logger, job *store.Job) {
	log = log.With("job", job.ID, "type", job.Type, "attempt", job.Attempts)
	h, ok := q.handlers[job.Type]
	if !ok {
		log.Error("no handler for job type")
		_ = q.store.FailJob(context.Background(), job.ID, "no handler for job type "+job.Type)
		return
	}
	jobCtx, cancel := q.jobContext(ctx, job)
	defer func() {
		q.untrack(job.ID)
		cancel()
	}()
	start := time.Now()
	err := runSafely(jobCtx, h, job)
	bg := context.WithoutCancel(ctx)
	if err == nil {
		if err := q.store.CompleteJob(bg, job.ID); err != nil {
			log.Error("complete job", "err", err)
		}
		log.Debug("job done", "took", time.Since(start).Round(time.Millisecond))
		return
	}
	if ctx.Err() != nil {
		log.Info("job interrupted by shutdown; requeueing")
		_ = q.store.ReleaseJob(bg, job.ID)
		return
	}
	if jobCtx.Err() != nil {
		log.Warn("job interrupted; requeueing", "err", err)
		_ = q.store.ReleaseJob(bg, job.ID)
		return
	}
	var perm permanentError
	final := errors.As(err, &perm) || job.Attempts >= job.MaxAttempts
	if final {
		log.Warn("job failed", "err", err)
		_ = q.store.FailJob(bg, job.ID, err.Error())
	} else {
		delay := q.backoff(job.Attempts)
		log.Warn("job failed; will retry", "err", err, "in", delay)
		_ = q.store.RetryJob(bg, job.ID, err.Error(), time.Now().Add(delay))
	}
	if q.onFailure != nil {
		q.onFailure(bg, job, err, final)
	}
}

// jobContext applies the stall limit for selected job types and records the
// cancel function so a manual retry can stop the run.
func (q *Queue) jobContext(parent context.Context, job *store.Job) (context.Context, context.CancelFunc) {
	if q.stall <= 0 || !q.stallTypes[job.Type] {
		return parent, func() {}
	}
	ctx, cancel := context.WithTimeout(parent, q.stall)
	q.track(job.ID, cancel)
	return ctx, cancel
}

func runSafely(ctx context.Context, h Handler, job *store.Job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return h(ctx, job)
}
