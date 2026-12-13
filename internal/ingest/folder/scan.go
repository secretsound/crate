package folder

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/runs"
)

// supportedExt is the default file filter: documents, images, office files
// and common audio. An explicit glob replaces it. The built-in consume
// folder with an empty pattern still accepts every regular file, which is
// what the original consume watcher did.
var supportedExt = map[string]bool{
	".pdf": true, ".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".tif": true, ".tiff": true, ".bmp": true, ".heic": true, ".heif": true,
	".txt": true, ".text": true, ".md": true, ".csv": true, ".json": true, ".xml": true,
	".html": true, ".htm": true, ".rtf": true,
	".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".odt": true, ".ods": true, ".odp": true,
	".mp3": true, ".wav": true, ".m4a": true, ".ogg": true, ".oga": true, ".flac": true,
	".aac": true, ".opus": true,
}

type fileState struct {
	size  int64
	mtime time.Time
	// done is set after a successful import so a "keep" file is not imported
	// again on every poll while its size and mtime stay the same.
	done bool
}

// pass walks src once. When stable is set, a file is imported only after its
// size and modification time have stayed the same since the previous pass
// (the original consume watcher). Run now passes stable=false and imports
// files that are already old enough.
func (m *Manager) pass(ctx context.Context, src *Source, seen map[string]fileState, stable bool, run *runs.Run) (map[string]fileState, error) {
	if src.Builtin {
		if err := os.MkdirAll(src.Path, 0o755); err != nil {
			return seen, pathAccessError(err)
		}
	}
	fi, err := os.Stat(src.Path)
	if err != nil {
		return seen, pathAccessError(err)
	}
	if !fi.IsDir() {
		return seen, invalid("not a directory")
	}
	root := filepath.Clean(src.Path)
	next := map[string]fileState{}
	var errs []error
	walkErr := filepath.WalkDir(root, func(fpath string, d fs.DirEntry, err error) error {
		if err != nil {
			if fpath == root {
				return err
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := d.Name()
		if fpath != root && skipEntry(name) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() || isPartial(name) {
			return nil
		}
		rel, err := filepath.Rel(root, fpath)
		if err != nil || rel == "." {
			return nil
		}
		if !allows(src, rel) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		st := fileState{size: info.Size(), mtime: info.ModTime()}
		next[fpath] = st
		if !oldEnough(src, st.mtime) {
			return nil
		}
		if stable {
			prev, ok := seen[fpath]
			if !ok || prev.size != st.size || !prev.mtime.Equal(st.mtime) {
				return nil
			}
			if prev.done {
				st.done = true
				next[fpath] = st
				return nil
			}
		}
		if err := m.importFile(ctx, src, fpath, rel, run); err != nil {
			delete(next, fpath)
			if len(errs) < 8 {
				errs = append(errs, err)
			}
			return nil
		}
		st.done = true
		next[fpath] = st
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, context.Canceled) {
		return next, pathAccessError(walkErr)
	}
	return next, errors.Join(errs...)
}

func skipEntry(name string) bool {
	return name == ProcessedDir || strings.EqualFold(name, ProcessedDir) || strings.HasPrefix(name, ".")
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

func oldEnough(src *Source, mtime time.Time) bool {
	if src.MinAgeSeconds <= 0 {
		return true
	}
	return time.Since(mtime) >= time.Duration(src.MinAgeSeconds)*time.Second
}

func allows(src *Source, rel string) bool {
	if src.Pattern == "" {
		if src.Builtin {
			return true
		}
		return supportedExt[strings.ToLower(filepath.Ext(rel))]
	}
	pat := strings.ToLower(src.Pattern)
	target := strings.ToLower(filepath.Base(rel))
	if strings.Contains(pat, "/") {
		target = strings.ToLower(filepath.ToSlash(rel))
	}
	ok, err := path.Match(pat, target)
	return err == nil && ok
}

func (m *Manager) importFile(ctx context.Context, src *Source, fpath, rel string, run *runs.Run) error {
	// Drop the HTTP viewer so checksum lookup and source defaults see the
	// whole archive, the same way the background poller does.
	ctx = access.WithViewer(ctx, nil)
	f, err := os.Open(fpath)
	if err != nil {
		run.AddFailed(1)
		return err
	}
	sp, err := m.ing.Spool(f, filepath.Base(fpath))
	f.Close()
	if err != nil {
		run.AddFailed(1)
		return err
	}
	opts := ingest.Options{
		Source:         src.DocumentSource(),
		SourceDetail:   src.Name,
		OwnerID:        src.OwnerID,
		SpaceID:        src.SpaceID,
		TagIDs:         append([]string(nil), src.TagIDs...),
		EntityIDs:      append([]string(nil), src.EntityIDs...),
		FolderID:       src.FolderID,
		DocumentTypeID: src.DocumentTypeID,
	}
	if src.SubdirsAsFolders {
		if dir := filepath.Dir(rel); dir != "." {
			names := splitPath(filepath.ToSlash(dir))
			if src.FolderID != nil {
				if base, err := m.st.GetFolder(ctx, *src.FolderID); err == nil {
					names = append(splitPath(base.Path), names...)
				}
			}
			if folder, err := m.st.EnsureFolderPath(ctx, names); err == nil {
				opts.FolderID = &folder.ID
			} else {
				m.log.Warn("could not create folder for subdirectory", "folder", src.Name, "err", err)
			}
		}
	}
	doc, err := m.ing.Ingest(ctx, sp, opts)
	if err != nil {
		if errors.Is(err, ingest.ErrEmptyFile) {
			_ = os.Remove(fpath)
			run.AddSkipped(1)
			return nil
		}
		run.AddFailed(1)
		m.moveFailed(src, fpath)
		return err
	}
	if doc.Duplicate {
		run.AddSkipped(1)
	} else {
		run.AddImported(1)
	}
	if err := m.postAction(src, fpath, rel); err != nil {
		return err
	}
	return nil
}

func splitPath(p string) []string {
	var out []string
	for _, s := range strings.Split(p, "/") {
		if s != "" && s != "." {
			out = append(out, s)
		}
	}
	return out
}

func (m *Manager) postAction(src *Source, fpath, rel string) error {
	switch src.PostAction {
	case PostDelete:
		return os.Remove(fpath)
	case PostMove:
		dir := filepath.Join(src.Path, ProcessedDir)
		if parent := filepath.Dir(rel); parent != "." {
			dir = filepath.Join(dir, parent)
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		dst := filepath.Join(dir, filepath.Base(fpath))
		if _, err := os.Stat(dst); err == nil {
			dst = filepath.Join(dir, time.Now().Format("20060102-150405-")+filepath.Base(fpath))
		}
		return os.Rename(fpath, dst)
	default:
		return nil
	}
}

func (m *Manager) moveFailed(src *Source, fpath string) {
	dir := filepath.Join(src.Path, ".failed")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	dst := filepath.Join(dir, time.Now().Format("20060102-150405-")+filepath.Base(fpath))
	_ = os.Rename(fpath, dst)
}
