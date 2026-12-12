package cloud

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/runs"
	"github.com/crate-docs/crate/internal/store"
)

// TakeoutSourceType is the source_runs type for Google Takeout imports.
const TakeoutSourceType = "takeout"

// TakeoutOptions control a Takeout import.
type TakeoutOptions struct {
	MapFolders     bool
	TargetFolderID *string
	TagIDs         []string
	OwnerID        *string
}

// drivePath returns the path below the Drive folder of a Takeout archive
// ("Takeout/Drive/Taxes/2025.pdf" -> "Taxes/2025.pdf"), or false for
// entries outside Drive.
func drivePath(name string) (string, bool) {
	name = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, "\\", "/")), "/")
	parts := strings.Split(name, "/")
	if len(parts) < 3 || !strings.EqualFold(parts[0], "Takeout") {
		return "", false
	}
	if !strings.Contains(strings.ToLower(parts[1]), "drive") {
		return "", false
	}
	rel := strings.Join(parts[2:], "/")
	base := path.Base(rel)
	if strings.HasPrefix(base, ".") || strings.EqualFold(base, "archive_browser.html") {
		return "", false
	}
	return rel, true
}

// ImportTakeout imports Drive files from a Takeout .zip or .tgz archive at
// archivePath. The archive is deleted afterwards.
func (m *Manager) ImportTakeout(ctx context.Context, archivePath, filename string, opts TakeoutOptions, run *runs.Run) error {
	defer os.Remove(archivePath)
	var baseFolder []string
	if opts.TargetFolderID != nil {
		if f, err := m.st.GetFolder(ctx, *opts.TargetFolderID); err == nil {
			baseFolder = splitPath(f.Path)
		}
	}
	found := 0
	handle := func(name string, r io.Reader) error {
		rel, ok := drivePath(name)
		if !ok {
			return nil
		}
		found++
		o := ingest.Options{
			Source: SourceType, SourceDetail: "Google Takeout: " + rel, OwnerID: opts.OwnerID,
			TagIDs: slices.Clone(opts.TagIDs), FolderID: opts.TargetFolderID,
		}
		if dir := path.Dir(rel); opts.MapFolders && dir != "." {
			folder, err := m.st.EnsureFolderPath(ctx, append(slices.Clone(baseFolder), splitPath(dir)...))
			if err != nil {
				return err
			}
			o.FolderID = &folder.ID
		}
		doc, err := m.ing.IngestReader(ctx, r, path.Base(rel), o)
		switch {
		case errors.Is(err, ingest.ErrEmptyFile):
			run.AddSkipped(1)
		case err != nil:
			run.AddFailed(1)
			m.log.Warn("takeout import failed", "file", rel, "err", err)
		case doc.Duplicate:
			run.AddSkipped(1)
		default:
			run.AddImported(1)
		}
		return ctx.Err()
	}

	lower := strings.ToLower(filename)
	var err error
	switch {
	case strings.HasSuffix(lower, ".zip"):
		err = walkZip(archivePath, handle)
	case strings.HasSuffix(lower, ".tgz"), strings.HasSuffix(lower, ".tar.gz"):
		err = walkTarGz(archivePath, handle)
	default:
		return errors.New("upload a Takeout .zip or .tgz archive")
	}
	if err != nil {
		return err
	}
	if found == 0 {
		return errors.New("no Google Drive files found in this archive (expected a Takeout/Drive folder)")
	}
	return nil
}

func walkZip(p string, fn func(string, io.Reader) error) error {
	zr, err := zip.OpenReader(p)
	if err != nil {
		return fmt.Errorf("not a valid zip file: %w", err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		err = fn(f.Name, rc)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func walkTarGz(p string, fn func(string, io.Reader) error) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("not a valid .tgz file: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if err := fn(h.Name, tr); err != nil {
			return err
		}
	}
}

// StartTakeout runs an import in the background and returns its run.
func (m *Manager) StartTakeout(ctx context.Context, archivePath, filename string, opts TakeoutOptions) *runs.Run {
	run := m.runs.Start(ctx, TakeoutSourceType, store.NewID())
	go func() {
		bg := context.WithoutCancel(ctx)
		err := m.ImportTakeout(bg, archivePath, filename, opts, run)
		m.runs.Finish(bg, run, err)
	}()
	return run
}
