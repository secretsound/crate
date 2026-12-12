package docops

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/store"
)

var zipTypes = []string{"application/zip", "application/x-zip-compressed"}

const (
	maxZipEntries   = 500
	maxZipEntrySize = 512 << 20
	maxZipTotal     = 2 << 30
)

// ErrEmptyZip is returned for archives without importable files.
var ErrEmptyZip = errors.New("the ZIP archive contains no files")

// expandZip imports each file of a ZIP archive as its own document (in the
// same folder, with the same tags and source) instead of storing the
// archive. Nested archives and hidden/system files are skipped. It returns
// the first imported document.
func (s *Service) expandZip(ctx context.Context, sp *ingest.Spooled, opts ingest.Options) (*store.Document, error) {
	defer sp.Cleanup()
	zr, err := zip.OpenReader(sp.Path)
	if err != nil {
		return nil, fmt.Errorf("read ZIP %s: %w", sp.Filename, err)
	}
	defer zr.Close()

	var first *store.Document
	var total int64
	count := 0
	var lastErr error
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || skipZipEntry(f.Name) {
			continue
		}
		if count >= maxZipEntries {
			s.log.Warn("ZIP has too many files; rest skipped", "file", sp.Filename, "limit", maxZipEntries)
			break
		}
		size := int64(f.UncompressedSize64)
		if size > maxZipEntrySize || total+size > maxZipTotal {
			s.log.Warn("ZIP entry too large; skipped", "file", sp.Filename, "entry", f.Name)
			continue
		}
		total += size
		rc, err := f.Open()
		if err != nil {
			lastErr = err
			continue
		}
		name := path.Base(f.Name)
		eo := opts
		eo.Title = ""
		eo.SourceDetail = strings.TrimSpace(strings.TrimSpace(opts.SourceDetail+" ") + sp.Filename)
		doc, err := s.ingest.IngestReader(ctx, io.LimitReader(rc, maxZipEntrySize), name, eo)
		rc.Close()
		if err != nil {
			if !errors.Is(err, ingest.ErrEmptyFile) {
				s.log.Warn("import ZIP entry", "file", sp.Filename, "entry", f.Name, "err", err)
				lastErr = err
			}
			continue
		}
		count++
		if first == nil {
			first = doc
		}
	}
	if first == nil {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, ErrEmptyZip
	}
	s.log.Info("expanded ZIP archive", "file", sp.Filename, "documents", count)
	return first, nil
}

func skipZipEntry(name string) bool {
	base := path.Base(name)
	if strings.HasPrefix(name, "__MACOSX/") || strings.HasPrefix(base, ".") || base == "Thumbs.db" || base == "desktop.ini" {
		return true
	}
	ext := strings.ToLower(path.Ext(base))
	return ext == ".zip"
}
