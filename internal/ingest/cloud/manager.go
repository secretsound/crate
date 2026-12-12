package cloud

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"
	"github.com/rclone/rclone/fs/walk"

	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/runs"
	"github.com/crate-docs/crate/internal/store"
)

// SourceType is the source_runs type and document source.
const SourceType = "cloud"

// ErrRunning is returned when a source is already syncing.
var ErrRunning = errors.New("this source is already syncing")

// ErrNotConnected is returned for sources without credentials.
var ErrNotConnected = errors.New("this source is not connected yet")

// maxFileBytes skips huge files that are unlikely to be documents.
const maxFileBytes = 2 << 30

// Manager syncs cloud sources.
type Manager struct {
	Repo *Repo
	ing  *ingest.Service
	st   *store.Store
	runs *runs.Tracker
	log  *slog.Logger

	oauthMu sync.Mutex
	pending map[string]*pendingAuth

	mu      sync.Mutex
	running map[string]bool
}

func NewManager(repo *Repo, ing *ingest.Service, tracker *runs.Tracker, log *slog.Logger) *Manager {
	return &Manager{Repo: repo, ing: ing, st: ing.Store(), runs: tracker, log: log,
		pending: map[string]*pendingAuth{}, running: map[string]bool{}}
}

// Run syncs watched sources on their interval until ctx is cancelled.
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		m.syncDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) syncDue(ctx context.Context) {
	list, err := m.Repo.List(ctx)
	if err != nil {
		return
	}
	sums, _ := m.runs.Summaries(ctx)
	for _, s := range list {
		if !s.Enabled || !s.Connected || ctx.Err() != nil {
			continue
		}
		last := sums[SourceType+":"+s.ID]
		if s.Mode == ModeOnce {
			if last != nil && last.Last != nil && last.Last.Status == "ok" {
				continue
			}
			if last != nil && last.Last != nil && time.Since(last.Last.StartedAt) < time.Hour {
				continue // failed recently; retry hourly
			}
		} else if last != nil && last.Last != nil && time.Since(last.Last.StartedAt) < time.Duration(s.IntervalMinutes)*time.Minute {
			continue
		}
		if _, err := m.RunSource(ctx, s.ID); err != nil && !errors.Is(err, ErrRunning) {
			m.log.Warn("cloud sync failed", "source", s.Name, "err", err)
		}
	}
}

// IsRunning reports whether a source is syncing.
func (m *Manager) IsRunning(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running[id]
}

// RunSource syncs one source now.
func (m *Manager) RunSource(ctx context.Context, id string) (*runs.Run, error) {
	m.mu.Lock()
	if m.running[id] {
		m.mu.Unlock()
		return nil, ErrRunning
	}
	m.running[id] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.running, id)
		m.mu.Unlock()
	}()
	src, err := m.Repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !src.Connected {
		return nil, ErrNotConnected
	}
	run := m.runs.Start(ctx, SourceType, id)
	err = m.Sync(ctx, src, run)
	m.runs.Finish(ctx, run, err)
	return run, err
}

type entry struct {
	obj fs.Object
	rel string
}

// Sync imports new and changed files from the source.
func (m *Manager) Sync(ctx context.Context, src *Source, run *runs.Run) error {
	f, tm, err := m.openFs(ctx, src, src.RemotePath)
	if err != nil {
		return err
	}
	defer m.persistChanges(ctx, src, tm)

	match := newMatcher(src.Include, src.Exclude)
	var files []entry
	err = walk.ListR(ctx, f, "", false, -1, walk.ListObjects, func(entries fs.DirEntries) error {
		for _, e := range entries {
			o, ok := e.(fs.Object)
			if !ok {
				continue
			}
			rel := o.Remote()
			if src.PostAction == PostMove && (rel == src.ProcessedPath || strings.HasPrefix(rel, src.ProcessedPath+"/")) {
				continue
			}
			if !match.Allowed(rel) {
				continue
			}
			files = append(files, entry{o, rel})
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("list files: %w", err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })

	known, err := m.Repo.Fingerprints(ctx, src.ID)
	if err != nil {
		return err
	}
	var baseFolder []string
	if src.TargetFolderID != nil {
		if folder, err := m.st.GetFolder(ctx, *src.TargetFolderID); err == nil {
			baseFolder = splitPath(folder.Path)
		}
	}
	var errs []error
	for _, e := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fp := fingerprint(ctx, e.obj)
		if known[e.rel] == fp {
			continue
		}
		if e.obj.Size() > maxFileBytes {
			run.AddSkipped(1)
			continue
		}
		doc, err := m.importObject(ctx, src, e, baseFolder)
		if err != nil {
			run.AddFailed(1)
			if len(errs) < 10 {
				errs = append(errs, fmt.Errorf("%s: %w", e.rel, err))
			}
			continue
		}
		if doc.Duplicate {
			run.AddSkipped(1)
		} else {
			run.AddImported(1)
		}
		if err := m.Repo.MarkObject(ctx, src.ID, e.rel, fp, &doc.ID); err != nil {
			return err
		}
		if err := m.postAction(ctx, f, src, e); err != nil {
			m.log.Warn("cloud post-action failed", "source", src.Name, "file", e.rel, "err", err)
			errs = append(errs, fmt.Errorf("%s: %s failed: %w", e.rel, src.PostAction, err))
		}
	}
	return errors.Join(errs...)
}

func fingerprint(ctx context.Context, o fs.Object) string {
	fp := fmt.Sprintf("%d:%d", o.Size(), o.ModTime(ctx).Unix())
	if ider, ok := o.(fs.IDer); ok {
		if id := ider.ID(); id != "" {
			fp += ":" + id
		}
	}
	return fp
}

func splitPath(p string) []string {
	var out []string
	for _, s := range strings.Split(p, "/") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (m *Manager) importObject(ctx context.Context, src *Source, e entry, baseFolder []string) (*store.Document, error) {
	opts := ingest.Options{
		Source:       SourceType,
		SourceDetail: src.Name + ": " + e.rel,
		OwnerID:      src.OwnerID,
		TagIDs:       slices.Clone(src.TagIDs),
		FolderID:     src.TargetFolderID,
	}
	if owner, space := m.ing.Store().SourceAccess(ctx, "cloud_sources", src.ID); space != nil {
		opts.SpaceID = space
		if owner != nil {
			opts.OwnerID = owner
		}
	}
	if src.MapFolders {
		if dir := path.Dir(e.rel); dir != "." {
			names := append(slices.Clone(baseFolder), splitPath(dir)...)
			folder, err := m.st.EnsureFolderPath(ctx, names)
			if err != nil {
				return nil, fmt.Errorf("create folder: %w", err)
			}
			opts.FolderID = &folder.ID
		}
	}
	rc, err := e.obj.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return m.ing.IngestReader(ctx, rc, path.Base(e.rel), opts)
}

func (m *Manager) postAction(ctx context.Context, f fs.Fs, src *Source, e entry) error {
	switch src.PostAction {
	case PostDelete:
		return operations.DeleteFile(ctx, e.obj)
	case PostMove:
		_, err := operations.Move(ctx, f, nil, path.Join(src.ProcessedPath, e.rel), e.obj)
		return err
	}
	return nil
}

// BrowseEntry is a file or folder in a remote listing.
type BrowseEntry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	IsDir   bool      `json:"isDir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// Browse lists one directory of the source's remote (relative to the
// remote root, not the configured folder).
func (m *Manager) Browse(ctx context.Context, src *Source, dir string) ([]BrowseEntry, error) {
	dir = strings.Trim(path.Clean("/"+dir), "/")
	if !src.Connected {
		return nil, ErrNotConnected
	}
	root := ""
	if src.Provider == "local" {
		root = "/"
	}
	f, tm, err := m.openFs(ctx, src, root)
	if err != nil {
		return nil, err
	}
	defer m.persistChanges(ctx, src, tm)
	entries, err := f.List(ctx, dir)
	if err != nil {
		return nil, err
	}
	out := make([]BrowseEntry, 0, len(entries))
	for _, e := range entries {
		be := BrowseEntry{Name: path.Base(e.Remote()), Path: e.Remote(), ModTime: e.ModTime(ctx)}
		switch x := e.(type) {
		case fs.Directory:
			be.IsDir = true
		case fs.Object:
			be.Size = x.Size()
		}
		if strings.HasPrefix(be.Name, ".") {
			continue
		}
		out = append(out, be)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// Remote is a configured cloud location that other features (backups,
// exports) can write to.
type Remote struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Path      string `json:"path"`
	Connected bool   `json:"connected"`
}

// Remotes lists configured sources as reusable remotes.
func (m *Manager) Remotes(ctx context.Context) ([]Remote, error) {
	list, err := m.Repo.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Remote, 0, len(list))
	for _, s := range list {
		out = append(out, Remote{ID: s.ID, Name: s.Name, Provider: s.Provider, Path: s.RemotePath, Connected: s.Connected})
	}
	return out, nil
}

// OpenRemote returns an rclone Fs rooted at sub inside the remote's
// configured path, for use by backups and exports. Callers should call the
// returned done function afterwards so refreshed tokens are saved.
func (m *Manager) OpenRemote(ctx context.Context, id, sub string) (f fs.Fs, done func(), err error) {
	src, err := m.Repo.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if !src.Connected {
		return nil, nil, ErrNotConnected
	}
	f, tm, err := m.openFs(ctx, src, path.Join(src.RemotePath, sub))
	if err != nil {
		return nil, nil, err
	}
	return f, func() { m.persistChanges(ctx, src, tm) }, nil
}
