// Package runs records the history of ingestion source runs (email polls,
// cloud syncs, Takeout imports) for the sources status view.
package runs

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// Run is one execution of a source.
type Run struct {
	ID         string     `json:"id"`
	SourceType string     `json:"sourceType"`
	SourceID   string     `json:"sourceId"`
	Status     string     `json:"status"` // running, ok, error
	Imported   int        `json:"imported"`
	Skipped    int        `json:"skipped"`
	Failed     int        `json:"failed"`
	Message    string     `json:"message"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`

	mu sync.Mutex
}

// AddImported, AddSkipped and AddFailed are safe for concurrent use.
func (r *Run) AddImported(n int) { r.mu.Lock(); r.Imported += n; r.mu.Unlock() }
func (r *Run) AddSkipped(n int)  { r.mu.Lock(); r.Skipped += n; r.mu.Unlock() }
func (r *Run) AddFailed(n int)   { r.mu.Lock(); r.Failed += n; r.mu.Unlock() }

// Tracker persists runs.
type Tracker struct{ st *store.Store }

func New(st *store.Store) *Tracker { return &Tracker{st: st} }

// Start records a new running run.
func (t *Tracker) Start(ctx context.Context, sourceType, sourceID string) *Run {
	r := &Run{ID: store.NewID(), SourceType: sourceType, SourceID: sourceID, Status: "running", StartedAt: time.Now().UTC()}
	_, _ = t.st.Exec(ctx, `INSERT INTO source_runs (id, source_type, source_id, status, started_at) VALUES (?, ?, ?, ?, ?)`,
		r.ID, sourceType, sourceID, r.Status, t.st.TS(r.StartedAt))
	return r
}

// Finish marks the run done (or failed when err is set) and prunes old runs
// for the same source.
func (t *Tracker) Finish(ctx context.Context, r *Run, err error) {
	ctx = context.WithoutCancel(ctx)
	r.mu.Lock()
	now := time.Now().UTC()
	r.FinishedAt = &now
	r.Status = "ok"
	if err != nil {
		r.Status = "error"
		r.Message = err.Error()
		if errors.Is(err, context.Canceled) {
			r.Message = "cancelled"
		}
	}
	if len(r.Message) > 2000 {
		r.Message = r.Message[:2000]
	}
	imported, skipped, failed, status, msg := r.Imported, r.Skipped, r.Failed, r.Status, r.Message
	r.mu.Unlock()
	_, _ = t.st.Exec(ctx, `UPDATE source_runs SET status = ?, imported = ?, skipped = ?, failed = ?, message = ?, finished_at = ? WHERE id = ?`,
		status, imported, skipped, failed, msg, t.st.TS(now), r.ID)
	_, _ = t.st.Exec(ctx, `DELETE FROM source_runs WHERE source_type = ? AND source_id = ? AND id NOT IN (
		SELECT id FROM source_runs WHERE source_type = ? AND source_id = ? ORDER BY started_at DESC LIMIT 50)`,
		r.SourceType, r.SourceID, r.SourceType, r.SourceID)
}

// Summary is the latest run plus totals for one source.
type Summary struct {
	Last          *Run `json:"lastRun"`
	TotalImported int  `json:"totalImported"`
}

// Summaries returns per-source summaries keyed by "type:id".
func (t *Tracker) Summaries(ctx context.Context) (map[string]*Summary, error) {
	rows, err := t.st.Query(ctx, `SELECT id, source_type, source_id, status, imported, skipped, failed, message, started_at, finished_at
		FROM source_runs ORDER BY started_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*Summary{}
	for rows.Next() {
		r := &Run{}
		var st, ft store.NullTime
		if err := rows.Scan(&r.ID, &r.SourceType, &r.SourceID, &r.Status, &r.Imported, &r.Skipped, &r.Failed, &r.Message, &st, &ft); err != nil {
			return nil, err
		}
		r.StartedAt, r.FinishedAt = st.Time, ft.Ptr()
		key := r.SourceType + ":" + r.SourceID
		s := out[key]
		if s == nil {
			s = &Summary{Last: r}
			out[key] = s
		}
		s.TotalImported += r.Imported
	}
	return out, rows.Err()
}

// List returns recent runs for a source, newest first.
func (t *Tracker) List(ctx context.Context, sourceType, sourceID string, limit int) ([]*Run, error) {
	rows, err := t.st.Query(ctx, `SELECT id, source_type, source_id, status, imported, skipped, failed, message, started_at, finished_at
		FROM source_runs WHERE source_type = ? AND source_id = ? ORDER BY started_at DESC LIMIT ?`, sourceType, sourceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Run{}
	for rows.Next() {
		r := &Run{}
		var st, ft store.NullTime
		if err := rows.Scan(&r.ID, &r.SourceType, &r.SourceID, &r.Status, &r.Imported, &r.Skipped, &r.Failed, &r.Message, &st, &ft); err != nil {
			return nil, err
		}
		r.StartedAt, r.FinishedAt = st.Time, ft.Ptr()
		out = append(out, r)
	}
	return out, rows.Err()
}

// Recent returns the newest runs across every source.
func (t *Tracker) Recent(ctx context.Context, limit int) ([]*Run, error) {
	if limit <= 0 {
		limit = 8
	}
	rows, err := t.st.Query(ctx, `SELECT id, source_type, source_id, status, imported, skipped, failed, message, started_at, finished_at
		FROM source_runs ORDER BY started_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Run{}
	for rows.Next() {
		r := &Run{}
		var st, ft store.NullTime
		if err := rows.Scan(&r.ID, &r.SourceType, &r.SourceID, &r.Status, &r.Imported, &r.Skipped, &r.Failed, &r.Message, &st, &ft); err != nil {
			return nil, err
		}
		r.StartedAt, r.FinishedAt = st.Time, ft.Ptr()
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkInterrupted flags runs left "running" by a previous process.
func (t *Tracker) MarkInterrupted(ctx context.Context) {
	_, _ = t.st.Exec(ctx, `UPDATE source_runs SET status = 'error', message = 'interrupted by restart', finished_at = started_at WHERE status = 'running'`)
}
