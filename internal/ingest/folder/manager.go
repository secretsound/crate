package folder

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/runs"
	"github.com/crate-docs/crate/internal/store"
)

// ErrRunning is returned when a folder is already being checked.
var ErrRunning = errors.New("this folder is already being checked")

// Config is the consume-folder settings from the process configuration.
type Config struct {
	DataDir        string
	ConsumeDir     string
	ConsumeEnabled bool
	ConsumePoll    time.Duration
	ConsumeSubdirs bool
}

// Listed is a folder source plus its latest run.
type Listed struct {
	*Source
	LastRun       *runs.Run `json:"lastRun"`
	TotalImported int       `json:"totalImported"`
	Running       bool      `json:"running"`
}

// Manager polls folder sources and imports files.
type Manager struct {
	repo *Repo
	ing  *ingest.Service
	st   *store.Store
	runs *runs.Tracker
	log  *slog.Logger
	cfg  Config

	runMu   sync.Mutex
	running map[string]bool

	mu       sync.Mutex
	watchers map[string]*watcher
}

type watcher struct {
	cancel  context.CancelFunc
	key     string
	seen    map[string]fileState
	lastErr string
}

// NewManager returns a manager. cfg.DataDir is used to reject paths inside
// Crate's own storage.
func NewManager(repo *Repo, ing *ingest.Service, tracker *runs.Tracker, cfg Config, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	if cfg.DataDir != "" {
		if abs, err := filepath.Abs(cfg.DataDir); err == nil {
			cfg.DataDir = abs
		}
	}
	return &Manager{
		repo: repo, ing: ing, st: ing.Store(), runs: tracker, log: log, cfg: cfg,
		running: map[string]bool{}, watchers: map[string]*watcher{},
	}
}

// DataDir is the data directory paths are checked against.
func (m *Manager) DataDir() string { return m.cfg.DataDir }

func (m *Manager) consumeDir() string {
	dir := m.cfg.ConsumeDir
	if dir == "" {
		dir = filepath.Join(m.cfg.DataDir, "consume")
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return filepath.Clean(dir)
}

// Run polls enabled folders until ctx is cancelled. One poller per folder.
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	defer m.stopAll()
	for {
		m.reconcile(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) stopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, w := range m.watchers {
		w.cancel()
		delete(m.watchers, id)
	}
}

func (m *Manager) reconcile(ctx context.Context) {
	if err := m.EnsureBuiltin(ctx); err != nil {
		m.log.Warn("consume folder", "err", err)
	}
	list, err := m.repo.List(ctx)
	if err != nil {
		m.log.Warn("list folder sources", "err", err)
		return
	}
	want := map[string]string{}
	byID := map[string]*Source{}
	for _, s := range list {
		if s.Enabled {
			want[s.ID] = fingerprint(s)
			byID[s.ID] = s
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, w := range m.watchers {
		if want[id] != w.key {
			w.cancel()
			delete(m.watchers, id)
		}
	}
	for id, key := range want {
		if _, ok := m.watchers[id]; ok {
			continue
		}
		wctx, cancel := context.WithCancel(ctx)
		w := &watcher{cancel: cancel, key: key, seen: map[string]fileState{}}
		m.watchers[id] = w
		src := *byID[id]
		go m.watch(wctx, &src, w)
	}
}

func fingerprint(s *Source) string {
	b, _ := json.Marshal(struct {
		Name, Path, Post, Pattern  string
		Poll, Age                  int
		Sub                        bool
		Folder, Kind, Owner, Space *string
		Tags, Ents                 []string
	}{
		s.Name, s.Path, s.PostAction, s.Pattern, s.PollSeconds, s.MinAgeSeconds, s.SubdirsAsFolders,
		s.FolderID, s.DocumentTypeID, s.OwnerID, s.SpaceID, s.TagIDs, s.EntityIDs,
	})
	return string(b)
}

func (m *Manager) watch(ctx context.Context, src *Source, w *watcher) {
	interval := time.Duration(src.PollSeconds) * time.Second
	if interval < time.Second {
		interval = time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		m.scanWatch(ctx, src, w)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) scanWatch(ctx context.Context, src *Source, w *watcher) {
	if !m.tryLock(src.ID) {
		return
	}
	defer m.unlock(src.ID)
	next, err := m.pass(ctx, src, w.seen, true, &runs.Run{})
	if err != nil {
		if w.lastErr != err.Error() {
			m.log.Warn("folder watch", "folder", src.Name, "path", src.Path, "err", err)
			w.lastErr = err.Error()
		}
		return
	}
	w.lastErr = ""
	w.seen = next
}

func (m *Manager) tryLock(id string) bool {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	if m.running[id] {
		return false
	}
	m.running[id] = true
	return true
}

func (m *Manager) unlock(id string) {
	m.runMu.Lock()
	delete(m.running, id)
	m.runMu.Unlock()
}

// IsRunning reports whether a folder is being checked.
func (m *Manager) IsRunning(id string) bool {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	return m.running[id]
}

// EnsureBuiltin inserts the consume-folder row, or refreshes its path from
// configuration. Enabled and the other settings are left as the user set them.
func (m *Manager) EnsureBuiltin(ctx context.Context) error {
	dir := m.consumeDir()
	cur, err := m.repo.Builtin(ctx)
	if errors.Is(err, store.ErrNotFound) {
		sec := int(m.cfg.ConsumePoll / time.Second)
		if sec < 1 {
			sec = DefaultPollSeconds
		}
		s := &Source{
			ID: BuiltinID, Name: BuiltinName, Path: dir, Enabled: m.cfg.ConsumeEnabled, Builtin: true,
			PollSeconds: sec, SubdirsAsFolders: m.cfg.ConsumeSubdirs, PostAction: PostDelete, MinAgeSeconds: 0,
		}
		if err := m.repo.Insert(ctx, s); err != nil {
			if errors.Is(err, store.ErrConflict) {
				return nil
			}
			return err
		}
		return nil
	}
	if err != nil {
		return err
	}
	if filepath.Clean(cur.Path) != dir {
		cur.Path = dir
		return m.repo.Update(ctx, cur)
	}
	return nil
}

// List returns folder sources with their latest run. The built-in consume
// folder is included.
func (m *Manager) List(ctx context.Context) ([]Listed, error) {
	if err := m.EnsureBuiltin(ctx); err != nil {
		return nil, err
	}
	items, err := m.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	sums, err := m.runs.Summaries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Listed, 0, len(items))
	for _, s := range items {
		row := Listed{Source: s, Running: m.IsRunning(s.ID)}
		if sum := sums[RunType+":"+s.ID]; sum != nil {
			row.LastRun = sum.Last
			row.TotalImported = sum.TotalImported
		}
		out = append(out, row)
	}
	return out, nil
}

// Get returns one source.
func (m *Manager) Get(ctx context.Context, id string) (*Source, error) {
	if err := m.EnsureBuiltin(ctx); err != nil {
		return nil, err
	}
	return m.repo.Get(ctx, id)
}

// Check validates a path without saving it.
func (m *Manager) Check(path, postAction string) (string, error) {
	if postAction == "" {
		postAction = PostMove
	}
	switch postAction {
	case PostKeep, PostMove, PostDelete:
	default:
		return "", invalid("postAction must be keep, move or delete")
	}
	return CheckPath(path, m.cfg.DataDir, postAction)
}

// Create validates and stores a new folder. The path must not be the built-in
// consume directory or another source's path.
func (m *Manager) Create(ctx context.Context, s *Source, minAge *int) (*Source, error) {
	if err := m.EnsureBuiltin(ctx); err != nil {
		return nil, err
	}
	s.Builtin = false
	s.ID = ""
	if minAge == nil {
		s.MinAgeSeconds = DefaultMinAge
	} else {
		s.MinAgeSeconds = *minAge
	}
	if err := s.normalize(); err != nil {
		return nil, err
	}
	clean, err := m.Check(s.Path, s.PostAction)
	if err != nil {
		return nil, err
	}
	s.Path = clean
	if err := m.rejectDuplicate(ctx, "", clean); err != nil {
		return nil, err
	}
	if err := m.repo.Insert(ctx, s); err != nil {
		return nil, err
	}
	return m.repo.Get(ctx, s.ID)
}

// Update applies a patch. The built-in consume path cannot be changed.
func (m *Manager) Update(ctx context.Context, cur *Source, patch map[string]json.RawMessage) (*Source, error) {
	if err := applyPatch(cur, patch); err != nil {
		return nil, err
	}
	if cur.Builtin {
		dir := m.consumeDir()
		if path, ok := patch["path"]; ok {
			var p string
			_ = json.Unmarshal(path, &p)
			clean, err := cleanAbsolute(p)
			if err != nil {
				return nil, err
			}
			if clean != dir {
				return nil, invalid("the consume folder path is set by CRATE_CONSUME_DIR")
			}
		}
		cur.Path = dir
	} else if _, ok := patch["path"]; ok {
		clean, err := m.Check(cur.Path, cur.PostAction)
		if err != nil {
			return nil, err
		}
		cur.Path = clean
		if err := m.rejectDuplicate(ctx, cur.ID, clean); err != nil {
			return nil, err
		}
	}
	if err := m.repo.Update(ctx, cur); err != nil {
		return nil, err
	}
	return m.repo.Get(ctx, cur.ID)
}

func (m *Manager) rejectDuplicate(ctx context.Context, self, clean string) error {
	list, err := m.repo.List(ctx)
	if err != nil {
		return err
	}
	for _, s := range list {
		if s.ID == self {
			continue
		}
		if filepath.Clean(s.Path) == clean {
			if s.Builtin {
				return invalid("that folder is already the built-in consume folder")
			}
			return invalid("a source already watches that folder")
		}
	}
	return nil
}

// Delete removes a folder source. The built-in row cannot be removed.
func (m *Manager) Delete(ctx context.Context, id string) error {
	return m.repo.Delete(ctx, id)
}

// RunSource checks one folder now. Files older than the minimum age are
// imported in this pass; a file that is still being written is left for later.
func (m *Manager) RunSource(ctx context.Context, id string) (*runs.Run, error) {
	if err := m.EnsureBuiltin(ctx); err != nil {
		return nil, err
	}
	src, err := m.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !m.tryLock(id) {
		return nil, ErrRunning
	}
	defer m.unlock(id)
	run := m.runs.Start(ctx, RunType, id)
	_, err = m.pass(ctx, src, nil, false, run)
	m.runs.Finish(ctx, run, err)
	return run, err
}

func applyPatch(s *Source, raw map[string]json.RawMessage) error {
	setString := func(key string, dst *string) error {
		v, ok := raw[key]
		if !ok {
			return nil
		}
		if err := json.Unmarshal(v, dst); err != nil {
			return invalid("%s must be a string", key)
		}
		return nil
	}
	if err := setString("name", &s.Name); err != nil {
		return err
	}
	if err := setString("path", &s.Path); err != nil {
		return err
	}
	if err := setString("postAction", &s.PostAction); err != nil {
		return err
	}
	if err := setString("pattern", &s.Pattern); err != nil {
		return err
	}
	if v, ok := raw["enabled"]; ok {
		if err := json.Unmarshal(v, &s.Enabled); err != nil {
			return invalid("enabled must be a boolean")
		}
	}
	if v, ok := raw["subdirsAsFolders"]; ok {
		if err := json.Unmarshal(v, &s.SubdirsAsFolders); err != nil {
			return invalid("subdirsAsFolders must be a boolean")
		}
	}
	if v, ok := raw["pollSeconds"]; ok {
		if err := json.Unmarshal(v, &s.PollSeconds); err != nil {
			return invalid("pollSeconds must be a number")
		}
	}
	if v, ok := raw["minAgeSeconds"]; ok {
		if err := json.Unmarshal(v, &s.MinAgeSeconds); err != nil {
			return invalid("minAgeSeconds must be a number")
		}
	}
	setPtr := func(key string, dst **string) error {
		v, ok := raw[key]
		if !ok {
			return nil
		}
		var p *string
		if string(v) == "null" {
			*dst = nil
			return nil
		}
		if err := json.Unmarshal(v, &p); err != nil {
			return invalid("%s must be a string or null", key)
		}
		if p != nil && strings.TrimSpace(*p) == "" {
			p = nil
		}
		*dst = p
		return nil
	}
	if err := setPtr("folderId", &s.FolderID); err != nil {
		return err
	}
	if err := setPtr("documentTypeId", &s.DocumentTypeID); err != nil {
		return err
	}
	if err := setPtr("ownerId", &s.OwnerID); err != nil {
		return err
	}
	if err := setPtr("spaceId", &s.SpaceID); err != nil {
		return err
	}
	setList := func(key string, dst *[]string) error {
		v, ok := raw[key]
		if !ok {
			return nil
		}
		var ids []string
		if err := json.Unmarshal(v, &ids); err != nil {
			return invalid("%s must be a list", key)
		}
		if ids == nil {
			ids = []string{}
		}
		*dst = ids
		return nil
	}
	if err := setList("tagIds", &s.TagIDs); err != nil {
		return err
	}
	return setList("entityIds", &s.EntityIDs)
}
