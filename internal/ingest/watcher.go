package ingest

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Watcher polls the consume directory and ingests files once their size and
// modification time are stable across two scans. Polling (rather than
// inotify) works on SMB/NFS mounts, which is where scanners usually drop
// files.
type Watcher struct {
	dir              string
	interval         time.Duration
	subdirsAsFolders bool
	svc              *Service
	log              *slog.Logger
	seen             map[string]fileState
}

type fileState struct {
	size  int64
	mtime time.Time
}

func NewWatcher(dir string, interval time.Duration, subdirsAsFolders bool, svc *Service, log *slog.Logger) *Watcher {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	return &Watcher{dir: dir, interval: interval, subdirsAsFolders: subdirsAsFolders, svc: svc, log: log.With("component", "consume"), seen: map[string]fileState{}}
}

// Run scans until ctx is cancelled.
func (w *Watcher) Run(ctx context.Context) {
	if err := os.MkdirAll(w.dir, 0o755); err != nil {
		w.log.Error("cannot create consume dir", "dir", w.dir, "err", err)
		return
	}
	w.log.Info("watching consume folder", "dir", w.dir, "interval", w.interval)
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		w.Scan(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Scan performs one pass over the consume directory.
func (w *Watcher) Scan(ctx context.Context) {
	current := map[string]fileState{}
	_ = filepath.WalkDir(w.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil
		}
		name := d.Name()
		if path != w.dir && strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() || isPartial(name) {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		st := fileState{size: fi.Size(), mtime: fi.ModTime()}
		current[path] = st
		if prev, ok := w.seen[path]; ok && prev == st && st.size > 0 {
			w.consume(ctx, path)
			delete(current, path)
		}
		return nil
	})
	w.seen = current
}

func isPartial(name string) bool {
	lower := strings.ToLower(name)
	for _, suf := range []string{".part", ".tmp", ".crdownload", ".partial", ".download", "~"} {
		if strings.HasSuffix(lower, suf) {
			return true
		}
	}
	return false
}

func (w *Watcher) consume(ctx context.Context, path string) {
	log := w.log.With("file", path)
	f, err := os.Open(path)
	if err != nil {
		log.Warn("open", "err", err)
		return
	}
	sp, err := w.svc.Spool(f, filepath.Base(path))
	f.Close()
	if err != nil {
		log.Error("spool", "err", err)
		return
	}

	opts := Options{Source: "consume"}
	if w.subdirsAsFolders {
		if rel, err := filepath.Rel(w.dir, filepath.Dir(path)); err == nil && rel != "." {
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if folder, err := w.svc.store.EnsureFolderPath(ctx, parts); err == nil {
				opts.FolderID = &folder.ID
			} else {
				log.Warn("could not create folder for subdirectory", "err", err)
			}
		}
	}

	doc, err := w.svc.Ingest(ctx, sp, opts)
	if err != nil {
		if errors.Is(err, ErrEmptyFile) {
			_ = os.Remove(path)
			return
		}
		log.Error("ingest failed; moving to .failed", "err", err)
		w.moveToFailed(path)
		return
	}
	if doc.Duplicate {
		log.Info("duplicate of existing document; removing", "document", doc.ID)
	}
	if err := os.Remove(path); err != nil {
		log.Warn("could not remove consumed file", "err", err)
	}
}

func (w *Watcher) moveToFailed(path string) {
	dir := filepath.Join(w.dir, ".failed")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	dst := filepath.Join(dir, time.Now().Format("20060102-150405-")+filepath.Base(path))
	if err := os.Rename(path, dst); err != nil {
		w.log.Warn("could not move failed file", "file", path, "err", err)
	}
}
