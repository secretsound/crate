package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/gate"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/sysconf"
)

// KeyConfig is the reserved settings key holding the backup configuration.
const KeyConfig = "sys.backup"

// ErrBusy is returned when a backup is already running.
var ErrBusy = errors.New("a backup is already running")

// ErrNoPassphrase is returned when backups are run without a passphrase.
var ErrNoPassphrase = errors.New("set a backup passphrase first")

// Config is the stored backup configuration.
type Config struct {
	Enabled bool `json:"enabled"`
	// Schedule is daily, weekly, monthly or a 5-field cron expression.
	Schedule    string       `json:"schedule"`
	Keep        int          `json:"keep"`
	Compression string       `json:"compression"` // zstd or gzip
	Includes    Includes     `json:"includes"`
	Target      TargetConfig `json:"target"`
	// PassphraseSealed is encrypted with the secrets box. Losing the
	// passphrase makes backups unreadable.
	PassphraseSealed string `json:"passphraseSealed,omitempty"`
}

// Secrets carries plaintext values submitted with a configuration change.
// Empty means keep the stored value.
type Secrets struct {
	Passphrase   string
	S3Secret     string
	SFTPPassword string
	SFTPKey      string
}

// View is the configuration as shown in the UI: no secrets, only whether
// they are set.
type View struct {
	Config
	HasPassphrase bool `json:"hasPassphrase"`
	HasSecretKey  bool `json:"hasSecretKey"`
	HasPassword   bool `json:"hasPassword"`
	HasKey        bool `json:"hasKey"`
}

// Run is one backup attempt.
type Run struct {
	ID          string     `json:"id"`
	StartedAt   time.Time  `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt"`
	Status      string     `json:"status"` // running, ok, failed
	TriggeredBy string     `json:"triggeredBy"`
	Name        string     `json:"name"`
	Target      string     `json:"target"`
	SizeBytes   int64      `json:"sizeBytes"`
	Documents   int        `json:"documents"`
	Includes    Includes   `json:"includes"`
	Error       string     `json:"error,omitempty"`
	// Available is false once retention removed the file.
	Available   bool       `json:"available"`
	VerifiedAt  *time.Time `json:"verifiedAt"`
	VerifyError string     `json:"verifyError,omitempty"`
}

// Health summarises backup status for the dashboard.
type Health struct {
	Enabled     bool       `json:"enabled"`
	Schedule    string     `json:"schedule"`
	LastSuccess *time.Time `json:"lastSuccess"`
	LastFailure string     `json:"lastFailure,omitempty"`
	Never       bool       `json:"never"`
	Overdue     bool       `json:"overdue"`
	Next        *time.Time `json:"next"`
	Running     bool       `json:"running"`
}

// Options configure a Service.
type Options struct {
	Store       *store.Store
	Files       storage.Storage
	Box         *secrets.Box
	Broker      *events.Broker
	Gate        *gate.Gate
	Log         *slog.Logger
	DataDir     string
	TmpDir      string
	DatabaseURL string
	Version     string
	LowRes      bool
	Remote      RemoteOpener
	// Busy reports that documents are being processed (low-resource mode
	// postpones scheduled backups meanwhile).
	Busy func(context.Context) bool
	Now  func() time.Time
}

// Service runs, schedules and manages backups.
type Service struct {
	o       Options
	mu      sync.Mutex
	cfg     Config
	running bool
	started time.Time
}

// New creates a Service and loads its configuration.
func New(ctx context.Context, o Options) (*Service, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.TmpDir == "" {
		o.TmpDir = filepath.Join(o.DataDir, "tmp")
	}
	s := &Service{o: o, started: o.Now()}
	if err := s.Reload(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// DefaultConfig is used until an admin configures backups.
func (s *Service) DefaultConfig() Config {
	return Config{
		Schedule: "daily", Keep: 7, Compression: "zstd",
		Includes: Includes{Originals: true, Archives: true},
		Target:   TargetConfig{Kind: TargetLocal, Dir: filepath.Join(s.o.DataDir, "backups")},
	}
}

// Reload re-reads the stored configuration.
func (s *Service) Reload(ctx context.Context) error {
	cfg := s.DefaultConfig()
	if _, err := sysconf.ReadJSON(ctx, s.o.Store, KeyConfig, &cfg); err != nil {
		return err
	}
	s.normalize(&cfg)
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()
	return nil
}

func (s *Service) normalize(c *Config) {
	d := s.DefaultConfig()
	if c.Schedule = strings.TrimSpace(c.Schedule); c.Schedule == "" {
		c.Schedule = d.Schedule
	}
	if c.Keep < 1 {
		c.Keep = d.Keep
	}
	if c.Compression != "gzip" {
		c.Compression = "zstd"
	}
	if c.Target.Kind == "" {
		c.Target.Kind = TargetLocal
	}
	if c.Target.Kind == TargetLocal && strings.TrimSpace(c.Target.Dir) == "" {
		c.Target.Dir = d.Target.Dir
	}
}

// Config returns the current configuration (with sealed secrets).
func (s *Service) Config() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// View returns the configuration for the UI.
func (s *Service) View() View {
	c := s.Config()
	v := View{
		HasPassphrase: c.PassphraseSealed != "", HasSecretKey: c.Target.SecretKeySealed != "",
		HasPassword: c.Target.PasswordSealed != "", HasKey: c.Target.KeyPEMSealed != "",
	}
	c.PassphraseSealed, c.Target.SecretKeySealed, c.Target.PasswordSealed, c.Target.KeyPEMSealed = "", "", "", ""
	v.Config = c
	return v
}

// SetConfig validates and stores in. Sealed values already stored are kept
// unless replaced by a non-empty entry in sec.
func (s *Service) SetConfig(ctx context.Context, in Config, sec Secrets) error {
	old := s.Config()
	in.PassphraseSealed = old.PassphraseSealed
	if in.Target.Kind == old.Target.Kind {
		in.Target.SecretKeySealed = old.Target.SecretKeySealed
		in.Target.PasswordSealed = old.Target.PasswordSealed
		in.Target.KeyPEMSealed = old.Target.KeyPEMSealed
	} else {
		in.Target.SecretKeySealed, in.Target.PasswordSealed, in.Target.KeyPEMSealed = "", "", ""
	}
	seal := func(dst *string, v string) error {
		if v == "" {
			return nil
		}
		x, err := s.o.Box.Seal([]byte(v))
		if err != nil {
			return err
		}
		*dst = x
		return nil
	}
	if len(sec.Passphrase) > 0 && len(sec.Passphrase) < 8 {
		return errors.New("use a passphrase of at least 8 characters")
	}
	for _, p := range []struct {
		dst *string
		v   string
	}{
		{&in.PassphraseSealed, sec.Passphrase}, {&in.Target.SecretKeySealed, sec.S3Secret},
		{&in.Target.PasswordSealed, sec.SFTPPassword}, {&in.Target.KeyPEMSealed, sec.SFTPKey},
	} {
		if err := seal(p.dst, p.v); err != nil {
			return err
		}
	}
	s.normalize(&in)
	if err := sysconf.ValidateSchedule(in.Schedule); err != nil {
		return fmt.Errorf("schedule: %w", err)
	}
	if in.Keep > 1000 {
		return errors.New("keep at most 1000 backups")
	}
	if err := in.Target.Validate(); err != nil {
		return err
	}
	if in.Enabled && in.PassphraseSealed == "" {
		return ErrNoPassphrase
	}
	if err := sysconf.WriteJSON(ctx, s.o.Store, KeyConfig, in); err != nil {
		return err
	}
	s.mu.Lock()
	s.cfg = in
	s.mu.Unlock()
	return nil
}

func (s *Service) passphrase(c Config) (string, error) {
	if c.PassphraseSealed == "" {
		return "", ErrNoPassphrase
	}
	b, err := s.o.Box.Open(c.PassphraseSealed)
	if err != nil {
		return "", fmt.Errorf("the stored passphrase cannot be read: %w", err)
	}
	return string(b), nil
}

func (s *Service) openTarget(ctx context.Context, c Config) (*Target, error) {
	return OpenTarget(ctx, c.Target, s.o.Box, s.o.Remote)
}

// TestTarget checks that the configured storage can be reached and written.
func (s *Service) TestTarget(ctx context.Context) error {
	t, err := s.openTarget(ctx, s.Config())
	if err != nil {
		return err
	}
	defer t.Close()
	if _, err := t.List(ctx); err != nil {
		return err
	}
	return nil
}

// Running reports whether a backup is in progress.
func (s *Service) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func (s *Service) kdf() KDF {
	if s.o.LowRes {
		return KDF{Time: 3, MemKiB: 32 * 1024, Threads: 2}
	}
	return DefaultKDF
}

// RunNow creates a backup and stores it on the target, then applies
// retention. It blocks until done.
func (s *Service) RunNow(ctx context.Context, trigger string) (*Run, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil, ErrBusy
	}
	s.running = true
	cfg := s.cfg
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	pass, err := s.passphrase(cfg)
	if err != nil {
		return nil, err
	}
	if s.o.Gate != nil {
		if err := s.o.Gate.Acquire(ctx); err != nil {
			return nil, err
		}
		defer s.o.Gate.Release()
	}

	now := s.o.Now()
	run := &Run{
		ID: store.NewID(), StartedAt: now, Status: "running", TriggeredBy: trigger,
		Name: Name(now), Target: cfg.Target.Label(), Includes: cfg.Includes, Available: true,
	}
	if _, err := s.o.Store.Exec(ctx, `INSERT INTO backup_runs (id, started_at, status, triggered_by, name, target, includes, available)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1)`, run.ID, s.o.Store.TS(now), run.Status, trigger, run.Name, run.Target, mustJSON(cfg.Includes)); err != nil {
		return nil, err
	}
	s.o.Log.Info("backup started", "run", run.ID, "target", run.Target, "trigger", trigger)

	size, docs, err := s.execute(ctx, cfg, pass, run.Name)
	done := s.o.Now()
	run.FinishedAt, run.SizeBytes, run.Documents = &done, size, docs
	if err != nil {
		run.Status, run.Error = "failed", err.Error()
		s.o.Log.Error("backup failed", "run", run.ID, "err", err)
	} else {
		run.Status = "ok"
		s.o.Log.Info("backup finished", "run", run.ID, "name", run.Name, "bytes", size, "took", done.Sub(now).Round(time.Millisecond))
	}
	if _, uerr := s.o.Store.Exec(context.WithoutCancel(ctx), `UPDATE backup_runs SET finished_at = ?, status = ?, size_bytes = ?, documents = ?, error = ? WHERE id = ?`,
		s.o.Store.TS(done), run.Status, run.SizeBytes, run.Documents, run.Error, run.ID); uerr != nil {
		s.o.Log.Warn("backup: save result", "err", uerr)
	}
	if err != nil {
		if s.o.Broker != nil {
			s.o.Broker.Emit(events.DomainEvent{Type: events.BackupFailed, Error: err.Error(),
				Data: map[string]any{"runId": run.ID, "target": run.Target, "trigger": trigger}})
		}
		return run, err
	}
	s.prune(context.WithoutCancel(ctx), cfg)
	return run, nil
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// execute streams the archive through encryption into the target.
func (s *Service) execute(ctx context.Context, cfg Config, pass, name string) (int64, int, error) {
	tgt, err := s.openTarget(ctx, cfg)
	if err != nil {
		return 0, 0, err
	}
	defer tgt.Close()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pr, pw := io.Pipe()
	type result struct {
		sum Summary
		err error
	}
	ch := make(chan result, 1)
	comp := CompressionByName(cfg.Compression)
	go func() {
		enc, err := NewEncryptWriter(pw, pass, comp, s.kdf())
		var sum Summary
		if err == nil {
			sum, err = WriteArchive(ctx, Source{
				Store: s.o.Store, Files: s.o.Files, DataDir: s.o.DataDir, TmpDir: s.o.TmpDir,
				DatabaseURL: s.o.DatabaseURL, Version: s.o.Version,
			}, cfg.Includes, comp, s.o.LowRes, enc)
			if cerr := enc.Close(); err == nil {
				err = cerr
			}
		}
		pw.CloseWithError(err)
		ch <- result{sum, err}
	}()
	size, perr := tgt.Put(ctx, name, pr)
	if perr != nil {
		cancel()
		pr.CloseWithError(perr)
	}
	res := <-ch
	switch {
	case res.err != nil && !errors.Is(res.err, io.ErrClosedPipe) && !errors.Is(res.err, context.Canceled):
		_ = tgt.Delete(context.WithoutCancel(ctx), name)
		return 0, 0, res.err
	case perr != nil:
		_ = tgt.Delete(context.WithoutCancel(ctx), name)
		return 0, 0, perr
	}
	return size, res.sum.Documents, nil
}

// prune applies retention on the target and marks removed runs.
func (s *Service) prune(ctx context.Context, cfg Config) {
	tgt, err := s.openTarget(ctx, cfg)
	if err != nil {
		return
	}
	defer tgt.Close()
	removed, err := tgt.Prune(ctx, cfg.Keep)
	if err != nil {
		s.o.Log.Warn("backup: retention", "err", err)
	}
	for _, n := range removed {
		_, _ = s.o.Store.Exec(ctx, `UPDATE backup_runs SET available = 0 WHERE name = ? AND target = ?`, n, cfg.Target.Label())
	}
}

const runCols = `id, started_at, finished_at, status, triggered_by, name, target, size_bytes, documents, includes, error, available, verified_at, verify_error`

func scanRun(sc interface{ Scan(...any) error }) (*Run, error) {
	var r Run
	var started, finished, verified store.NullTime
	var inc string
	var avail int
	if err := sc.Scan(&r.ID, &started, &finished, &r.Status, &r.TriggeredBy, &r.Name, &r.Target, &r.SizeBytes,
		&r.Documents, &inc, &r.Error, &avail, &verified, &r.VerifyError); err != nil {
		return nil, err
	}
	r.StartedAt, r.FinishedAt, r.VerifiedAt, r.Available = started.Time, finished.Ptr(), verified.Ptr(), avail != 0
	_ = json.Unmarshal([]byte(inc), &r.Includes)
	return &r, nil
}

// History lists the most recent runs, newest first.
func (s *Service) History(ctx context.Context, limit int) ([]*Run, error) {
	rows, err := s.o.Store.Query(ctx, `SELECT `+runCols+` FROM backup_runs ORDER BY started_at DESC LIMIT ?`, limit)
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
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRun returns one run.
func (s *Service) GetRun(ctx context.Context, id string) (*Run, error) {
	r, err := scanRun(s.o.Store.QueryRow(ctx, `SELECT `+runCols+` FROM backup_runs WHERE id = ?`, id))
	if err != nil {
		return nil, store.MapErr(err)
	}
	return r, nil
}

// Open streams the stored (still encrypted) backup of a run for download.
func (s *Service) Open(ctx context.Context, id string) (io.ReadCloser, *Run, int64, error) {
	r, err := s.GetRun(ctx, id)
	if err != nil {
		return nil, nil, 0, err
	}
	if r.Status != "ok" || !r.Available {
		return nil, r, 0, store.ErrNotFound
	}
	tgt, err := s.openTarget(ctx, s.Config())
	if err != nil {
		return nil, r, 0, err
	}
	rc, size, err := tgt.Get(ctx, r.Name)
	if err != nil {
		tgt.Close()
		return nil, r, 0, err
	}
	return &closer{ReadCloser: rc, extra: tgt.Close}, r, size, nil
}

type closer struct {
	io.ReadCloser
	extra func()
}

func (c *closer) Close() error {
	err := c.ReadCloser.Close()
	c.extra()
	return err
}

// Verify test-decrypts a stored backup with the configured passphrase,
// reading every byte, and records the outcome.
func (s *Service) Verify(ctx context.Context, id string) (*Run, Contents, error) {
	var c Contents
	rc, run, _, err := s.Open(ctx, id)
	if err != nil {
		return run, c, err
	}
	defer rc.Close()
	pass, err := s.passphrase(s.Config())
	if err == nil {
		c, err = Verify(rc, pass)
	}
	now := s.o.Now()
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	_, _ = s.o.Store.Exec(context.WithoutCancel(ctx), `UPDATE backup_runs SET verified_at = ?, verify_error = ? WHERE id = ?`, s.o.Store.TS(now), msg, id)
	if run != nil {
		run.VerifiedAt, run.VerifyError = &now, msg
	}
	return run, c, err
}

// period estimates the time between scheduled runs.
func period(schedule string, now time.Time) time.Duration {
	a, err := sysconf.NextRun(schedule, now, 2)
	if err != nil {
		return 24 * time.Hour
	}
	b, err := sysconf.NextRun(schedule, a, 2)
	if err != nil {
		return 24 * time.Hour
	}
	return b.Sub(a)
}

// lastSuccess returns the finish time of the newest successful backup.
func (s *Service) lastSuccess(ctx context.Context) *time.Time {
	var t store.NullTime
	err := s.o.Store.QueryRow(ctx, `SELECT finished_at FROM backup_runs WHERE status = 'ok' AND finished_at IS NOT NULL ORDER BY finished_at DESC LIMIT 1`).Scan(&t)
	if err != nil {
		return nil
	}
	return t.Ptr()
}

// Health reports whether backups are current: overdue means no successful
// backup within twice the schedule period, or none at all.
func (s *Service) Health(ctx context.Context) Health {
	cfg := s.Config()
	now := s.o.Now()
	h := Health{Enabled: cfg.Enabled, Schedule: cfg.Schedule, Running: s.Running()}
	h.LastSuccess = s.lastSuccess(ctx)
	if h.LastSuccess == nil {
		h.Never, h.Overdue = true, true
	} else if now.Sub(*h.LastSuccess) > 2*period(cfg.Schedule, now) {
		h.Overdue = true
	}
	var msg string
	var status string
	err := s.o.Store.QueryRow(ctx, `SELECT status, error FROM backup_runs WHERE finished_at IS NOT NULL ORDER BY started_at DESC LIMIT 1`).Scan(&status, &msg)
	if err == nil && status == "failed" {
		h.LastFailure = msg
	}
	if n := s.Next(ctx); !n.IsZero() {
		h.Next = &n
	}
	return h
}

// Next returns when the next scheduled backup is due (zero when disabled).
func (s *Service) Next(ctx context.Context) time.Time {
	cfg := s.Config()
	if !cfg.Enabled {
		return time.Time{}
	}
	base := s.started
	var t store.NullTime
	if err := s.o.Store.QueryRow(ctx, `SELECT started_at FROM backup_runs ORDER BY started_at DESC LIMIT 1`).Scan(&t); err == nil && !t.Time.IsZero() {
		base = t.Time
	}
	n, err := sysconf.NextRun(cfg.Schedule, base, 2)
	if err != nil {
		return time.Time{}
	}
	return n
}

// LastSuccessAt exposes the last successful backup time (for metrics).
func (s *Service) LastSuccessAt(ctx context.Context) *time.Time { return s.lastSuccess(ctx) }

// Start runs the scheduler until ctx ends.
func (s *Service) Start(ctx context.Context) {
	_, _ = s.o.Store.Exec(ctx, `UPDATE backup_runs SET status = 'failed', error = 'interrupted by restart', finished_at = started_at WHERE finished_at IS NULL`)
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
			s.o.Log.Warn("backup: scheduled run failed", "err", err)
		}
	}
}
