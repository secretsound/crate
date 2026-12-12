// Package integrity re-hashes stored files against the checksums recorded in
// the database to catch bit rot, truncated copies, accidental deletions and
// tampering. Originals are verified against the SHA-256 recorded at ingest.
// Derived files (archive PDFs, edited versions) have no ingest checksum, so
// their hash is recorded the first time they are seen and compared later; a
// file that changed on disk is accepted as a legitimate rewrite, while
// content that changed with the same size and modification time is reported.
package integrity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/gate"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/sysconf"
)

// Problem kinds.
const (
	KindMissing    = "missing"
	KindCorrupt    = "corrupt"
	KindUnreadable = "unreadable"
)

// maxProblems bounds the stored report; ProblemCount is always exact.
const maxProblems = 200

// ErrBusy is returned when a scrub is already running.
var ErrBusy = errors.New("an integrity check is already running")

// Problem is one file that failed verification.
type Problem struct {
	Kind       string `json:"kind"`
	File       string `json:"file"` // original, archive or version
	Key        string `json:"key"`
	DocumentID string `json:"documentId"`
	Title      string `json:"title"`
	Detail     string `json:"detail,omitempty"`
}

// Run is a scrub report.
type Run struct {
	ID           string     `json:"id"`
	StartedAt    time.Time  `json:"startedAt"`
	FinishedAt   *time.Time `json:"finishedAt"`
	Status       string     `json:"status"` // running, ok, failed, error
	TriggeredBy  string     `json:"triggeredBy"`
	FilesChecked int        `json:"filesChecked"`
	BytesChecked int64      `json:"bytesChecked"`
	ProblemCount int        `json:"problemCount"`
	Problems     []Problem  `json:"problems"`
	Error        string     `json:"error,omitempty"`
}

// Progress describes a running scrub.
type Progress struct {
	Running bool `json:"running"`
	Checked int  `json:"checked"`
	Total   int  `json:"total"`
}

// Options configure a Service.
type Options struct {
	Store  *store.Store
	Files  storage.Storage
	Broker *events.Broker
	Gate   *gate.Gate
	Log    *slog.Logger
	Config func() sysconf.ScrubConfig
	LowRes bool
	// Busy reports that the system is processing documents; scheduled scrubs
	// wait while it does in low-resource mode.
	Busy func(context.Context) bool
	// Now overrides the clock in tests.
	Now func() time.Time
}

// Service runs and schedules scrubs.
type Service struct {
	o       Options
	mu      sync.Mutex
	running bool
	checked int
	total   int
	started time.Time
}

// New creates a Service.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{o: o, started: o.Now()}
}

// Status returns the progress of the current run.
func (s *Service) Status() Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Progress{Running: s.running, Checked: s.checked, Total: s.total}
}

type item struct {
	key, file, docID, title string
	sum                     string // expected SHA-256; empty = trust on first use
}

// RunNow scrubs every stored file and records the report. It blocks until
// done and returns ErrBusy if another scrub is in progress.
func (s *Service) RunNow(ctx context.Context, trigger string) (*Run, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil, ErrBusy
	}
	s.running, s.checked, s.total = true, 0, 0
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	if s.o.Gate != nil {
		if err := s.o.Gate.Acquire(ctx); err != nil {
			return nil, err
		}
		defer s.o.Gate.Release()
	}

	run := &Run{ID: store.NewID(), StartedAt: s.o.Now(), Status: "running", TriggeredBy: trigger, Problems: []Problem{}}
	if err := s.insert(ctx, run); err != nil {
		return nil, err
	}
	s.o.Log.Info("integrity scrub started", "run", run.ID, "trigger", trigger)

	err := s.scrub(ctx, run)
	now := s.o.Now()
	run.FinishedAt = &now
	switch {
	case err != nil:
		run.Status, run.Error = "error", err.Error()
	case run.ProblemCount > 0:
		run.Status = "failed"
	default:
		run.Status = "ok"
	}
	// The scrub may have been cancelled by shutdown; still record the outcome.
	if uerr := s.update(context.WithoutCancel(ctx), run); uerr != nil {
		s.o.Log.Warn("integrity: save report", "err", uerr)
	}
	s.o.Log.Info("integrity scrub finished", "run", run.ID, "status", run.Status,
		"files", run.FilesChecked, "problems", run.ProblemCount, "took", now.Sub(run.StartedAt).Round(time.Millisecond))

	if run.Status == "failed" && s.o.Broker != nil {
		s.o.Broker.Emit(events.DomainEvent{
			Type:  events.IntegrityFailed,
			Error: fmt.Sprintf("%d file(s) failed the integrity check: %s", run.ProblemCount, summarize(run.Problems)),
			Data:  map[string]any{"runId": run.ID, "problems": run.ProblemCount, "files": run.FilesChecked},
		})
	}
	return run, err
}

func summarize(ps []Problem) string {
	out := ""
	for i, p := range ps {
		if i == 3 {
			out += ", ..."
			break
		}
		if i > 0 {
			out += ", "
		}
		out += p.Kind + " " + p.File + " of " + fmt.Sprintf("%q", p.Title)
	}
	return out
}

func (s *Service) items(ctx context.Context) ([]item, error) {
	rows, err := s.o.Store.Query(ctx, `SELECT id, title, original_key, checksum, archive_key FROM documents`)
	if err != nil {
		return nil, err
	}
	var out []item
	titles := map[string]string{}
	seen := map[string]bool{}
	for rows.Next() {
		var id, title, key, sum string
		var archive *string
		if err := rows.Scan(&id, &title, &key, &sum, &archive); err != nil {
			rows.Close()
			return nil, err
		}
		titles[id] = title
		if !seen[key] {
			seen[key] = true
			out = append(out, item{key: key, file: "original", docID: id, title: title, sum: sum})
		}
		if archive != nil && *archive != "" && !seen[*archive] {
			seen[*archive] = true
			out = append(out, item{key: *archive, file: "archive", docID: id, title: title})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	vr, err := s.o.Store.Query(ctx, `SELECT document_id, file_key FROM document_versions ORDER BY document_id, version`)
	if err != nil {
		return nil, err
	}
	defer vr.Close()
	for vr.Next() {
		var id, key string
		if err := vr.Scan(&id, &key); err != nil {
			return nil, err
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, item{key: key, file: "version", docID: id, title: titles[id]})
	}
	return out, vr.Err()
}

func (s *Service) scrub(ctx context.Context, run *Run) error {
	items, err := s.items(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.total = len(items)
	s.mu.Unlock()

	th := newThrottle(s.rate(), s.o.Now)
	for i, it := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		prob, n, err := s.check(ctx, it, th)
		if err != nil {
			return err
		}
		run.FilesChecked++
		run.BytesChecked += n
		if prob != nil {
			run.ProblemCount++
			if len(run.Problems) < maxProblems {
				run.Problems = append(run.Problems, *prob)
			}
		}
		s.mu.Lock()
		s.checked = i + 1
		s.mu.Unlock()
		if s.o.LowRes {
			if err := sleep(ctx, 20*time.Millisecond); err != nil {
				return err
			}
		}
	}
	return nil
}

// rate returns the read throttle in bytes per second.
func (s *Service) rate() int64 {
	mb := 0
	if s.o.Config != nil {
		mb = s.o.Config().RateMBps
	}
	if mb <= 0 {
		mb = 50
		if s.o.LowRes {
			mb = 10
		}
	}
	return int64(mb) << 20
}

func (s *Service) check(ctx context.Context, it item, th *throttle) (*Problem, int64, error) {
	prob := func(kind, detail string) *Problem {
		return &Problem{Kind: kind, File: it.file, Key: it.key, DocumentID: it.docID, Title: it.title, Detail: detail}
	}
	info, err := s.o.Files.Stat(ctx, it.key)
	if errors.Is(err, storage.ErrNotFound) {
		return prob(KindMissing, "the file is not in storage"), 0, nil
	}
	if err != nil {
		return prob(KindUnreadable, err.Error()), 0, nil
	}

	var rec *fileRecord
	if it.sum == "" {
		if rec, err = s.record(ctx, it.key); err != nil {
			return nil, 0, err
		}
	}

	sum, n, err := s.hash(ctx, it.key, th)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, n, cerr
		}
		if errors.Is(err, storage.ErrNotFound) {
			return prob(KindMissing, "the file is not in storage"), 0, nil
		}
		return prob(KindUnreadable, err.Error()), n, nil
	}

	if it.sum != "" {
		if sum != it.sum {
			return prob(KindCorrupt, fmt.Sprintf("SHA-256 is %s, expected %s", short(sum), short(it.sum))), n, nil
		}
		return nil, n, nil
	}

	mtime := info.ModTime.UnixNano()
	switch {
	case rec == nil:
		// First sighting: trust and remember.
	case rec.size == info.Size && rec.mtime == mtime && rec.sum != sum:
		return prob(KindCorrupt, fmt.Sprintf("content changed without the file being rewritten (SHA-256 %s, recorded %s)", short(sum), short(rec.sum))), n, nil
	}
	if err := s.saveRecord(ctx, it.key, sum, info.Size, mtime); err != nil {
		return nil, n, err
	}
	return nil, n, nil
}

func short(h string) string {
	if len(h) > 12 {
		return h[:12] + "…"
	}
	return h
}

func (s *Service) hash(ctx context.Context, key string, th *throttle) (string, int64, error) {
	r, _, err := s.o.Files.Open(ctx, key)
	if err != nil {
		return "", 0, err
	}
	defer r.Close()
	h := sha256.New()
	buf := make([]byte, 256<<10)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return "", total, err
		}
		n, rerr := r.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			total += int64(n)
			if err := th.wait(ctx, int64(n)); err != nil {
				return "", total, err
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return "", total, rerr
		}
	}
	return hex.EncodeToString(h.Sum(nil)), total, nil
}

type fileRecord struct {
	sum         string
	size, mtime int64
}

func (s *Service) record(ctx context.Context, key string) (*fileRecord, error) {
	var r fileRecord
	err := s.o.Store.QueryRow(ctx, `SELECT sha256, size, mtime FROM file_hashes WHERE key = ?`, key).Scan(&r.sum, &r.size, &r.mtime)
	if err != nil {
		if store.MapErr(err) == store.ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &r, nil
}

func (s *Service) saveRecord(ctx context.Context, key, sum string, size, mtime int64) error {
	_, err := s.o.Store.Exec(ctx, `INSERT INTO file_hashes (key, sha256, size, mtime, verified_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET sha256 = EXCLUDED.sha256, size = EXCLUDED.size, mtime = EXCLUDED.mtime, verified_at = EXCLUDED.verified_at`,
		key, sum, size, mtime, s.o.Store.TS(s.o.Now()))
	return err
}

func (s *Service) insert(ctx context.Context, r *Run) error {
	_, err := s.o.Store.Exec(ctx, `INSERT INTO integrity_runs (id, started_at, status, triggered_by) VALUES (?, ?, ?, ?)`,
		r.ID, s.o.Store.TS(r.StartedAt), r.Status, r.TriggeredBy)
	return err
}

func (s *Service) update(ctx context.Context, r *Run) error {
	pj, _ := json.Marshal(r.Problems)
	_, err := s.o.Store.Exec(ctx, `UPDATE integrity_runs SET finished_at = ?, status = ?, files_checked = ?, bytes_checked = ?,
		problem_count = ?, problems = ?, error = ? WHERE id = ?`,
		s.o.Store.TS(*r.FinishedAt), r.Status, r.FilesChecked, r.BytesChecked, r.ProblemCount, string(pj), r.Error, r.ID)
	return err
}

const runCols = `id, started_at, finished_at, status, triggered_by, files_checked, bytes_checked, problem_count, problems, error`

func scanRun(sc interface{ Scan(...any) error }) (*Run, error) {
	var r Run
	var started, finished store.NullTime
	var problems string
	if err := sc.Scan(&r.ID, &started, &finished, &r.Status, &r.TriggeredBy, &r.FilesChecked, &r.BytesChecked, &r.ProblemCount, &problems, &r.Error); err != nil {
		return nil, err
	}
	r.StartedAt, r.FinishedAt = started.Time, finished.Ptr()
	r.Problems = []Problem{}
	_ = json.Unmarshal([]byte(problems), &r.Problems)
	return &r, nil
}

// Latest returns the most recent finished report, or nil.
func (s *Service) Latest(ctx context.Context) (*Run, error) {
	r, err := scanRun(s.o.Store.QueryRow(ctx, `SELECT `+runCols+` FROM integrity_runs WHERE finished_at IS NOT NULL ORDER BY started_at DESC LIMIT 1`))
	if err != nil {
		if store.MapErr(err) == store.ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	return r, nil
}

// Get returns one report including its problems.
func (s *Service) Get(ctx context.Context, id string) (*Run, error) {
	r, err := scanRun(s.o.Store.QueryRow(ctx, `SELECT `+runCols+` FROM integrity_runs WHERE id = ?`, id))
	if err != nil {
		return nil, store.MapErr(err)
	}
	return r, nil
}

// History lists recent reports, newest first, without the problem details.
func (s *Service) History(ctx context.Context, limit int) ([]*Run, error) {
	rows, err := s.o.Store.Query(ctx, `SELECT `+runCols+` FROM integrity_runs WHERE finished_at IS NOT NULL ORDER BY started_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		r.Problems = []Problem{}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Prune keeps the newest keep reports.
func (s *Service) Prune(ctx context.Context, keep int) {
	_, _ = s.o.Store.Exec(ctx, `DELETE FROM integrity_runs WHERE finished_at IS NOT NULL AND id NOT IN
		(SELECT id FROM integrity_runs WHERE finished_at IS NOT NULL ORDER BY started_at DESC LIMIT ?)`, keep)
}

// Next returns when the next scheduled scrub is due ("zero" when disabled).
func (s *Service) Next(ctx context.Context) time.Time {
	cfg := s.o.Config()
	if !cfg.Enabled {
		return time.Time{}
	}
	base := s.started
	if last, err := s.Latest(ctx); err == nil && last != nil {
		base = last.StartedAt
	}
	t, err := sysconf.NextRun(cfg.Schedule, base, 3)
	if err != nil {
		return time.Time{}
	}
	return t
}

// Start runs the scheduler until ctx ends. A scrub that is overdue (the
// server was off at the scheduled time) runs shortly after start.
func (s *Service) Start(ctx context.Context) {
	// Anything left "running" by a crash is closed out.
	_, _ = s.o.Store.Exec(ctx, `UPDATE integrity_runs SET status = 'error', error = 'interrupted by restart', finished_at = started_at WHERE finished_at IS NULL`)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		next := s.Next(ctx)
		if next.IsZero() || s.o.Now().Before(next) {
			continue
		}
		if s.o.LowRes && s.o.Busy != nil && s.o.Busy(ctx) {
			continue
		}
		if _, err := s.RunNow(ctx, "schedule"); err != nil && !errors.Is(err, ErrBusy) && ctx.Err() == nil {
			s.o.Log.Warn("integrity: scheduled scrub failed", "err", err)
		}
		s.Prune(ctx, 30)
	}
}

// throttle limits read speed to bytesPerSec.
type throttle struct {
	rate  int64
	start time.Time
	read  int64
	now   func() time.Time
}

func newThrottle(rate int64, now func() time.Time) *throttle {
	return &throttle{rate: rate, start: now(), now: now}
}

func (t *throttle) wait(ctx context.Context, n int64) error {
	t.read += n
	if t.rate <= 0 {
		return nil
	}
	due := time.Duration(float64(t.read) / float64(t.rate) * float64(time.Second))
	if ahead := due - time.Since(t.start); ahead > 5*time.Millisecond {
		return sleep(ctx, ahead)
	}
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	tm := time.NewTimer(d)
	defer tm.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-tm.C:
		return nil
	}
}
