package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

// Archive layout (inside the compressed tar).
const (
	root          = "crate-backup/"
	entryManifest = root + "manifest.json"
	entrySummary  = root + "summary.json"
	entrySQLite   = root + "db/crate.db"
	entryPgDump   = root + "db/postgres.dump"
	entrySettings = root + "settings.json"
	entrySecret   = root + "secret.key"
	filesPrefix   = root + "files/"
)

// allowedFileRoots are the only top-level directories restored from files/.
var allowedFileRoots = []string{"originals", "versions", "archive", "thumbnails"}

// Includes selects which document files go into a backup. The database and
// settings are always included.
type Includes struct {
	Originals  bool `json:"originals"`
	Archives   bool `json:"archives"`
	Thumbnails bool `json:"thumbnails"`
}

// Manifest describes a backup; it is the first entry of the archive.
type Manifest struct {
	Format       int       `json:"format"`
	CreatedAt    time.Time `json:"createdAt"`
	CrateVersion string    `json:"crateVersion"`
	Dialect      string    `json:"dialect"`
	Includes     Includes  `json:"includes"`
	// SecretKey reports whether secret.key is in the archive (it is not when
	// the key comes from CRATE_SECRET_KEY).
	SecretKey bool `json:"secretKey"`
}

// Summary is the last entry of the archive.
type Summary struct {
	Documents int   `json:"documents"`
	Files     int   `json:"files"`
	Bytes     int64 `json:"bytes"`
	Missing   int   `json:"missing"`
}

// Source is everything needed to read the live system.
type Source struct {
	Store       *store.Store
	Files       storage.Storage
	DataDir     string
	TmpDir      string
	DatabaseURL string
	Version     string
}

// newCompressor wraps w; level favours speed in low-resource mode.
func newCompressor(w io.Writer, comp byte, lowRes bool) (io.WriteCloser, error) {
	switch comp {
	case CompZstd:
		level, conc := zstd.SpeedDefault, 0
		if lowRes {
			level, conc = zstd.SpeedFastest, 1
		}
		opts := []zstd.EOption{zstd.WithEncoderLevel(level)}
		if conc > 0 {
			opts = append(opts, zstd.WithEncoderConcurrency(conc))
		}
		return zstd.NewWriter(w, opts...)
	case CompGzip:
		level := gzip.DefaultCompression
		if lowRes {
			level = gzip.BestSpeed
		}
		return gzip.NewWriterLevel(w, level)
	}
	return nil, fmt.Errorf("unknown compression %d", comp)
}

func newDecompressor(r io.Reader, comp byte) (io.ReadCloser, error) {
	switch comp {
	case CompZstd:
		d, err := zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(1<<30))
		if err != nil {
			return nil, err
		}
		return d.IOReadCloser(), nil
	case CompGzip:
		return gzip.NewReader(r)
	}
	return nil, fmt.Errorf("unknown compression %d", comp)
}

// CompressionByName maps "zstd"/"gzip" to the header value.
func CompressionByName(name string) byte {
	if strings.EqualFold(name, "gzip") {
		return CompGzip
	}
	return CompZstd
}

// WriteArchive writes the plain (unencrypted) compressed tar to w.
func WriteArchive(ctx context.Context, src Source, inc Includes, comp byte, lowRes bool, w io.Writer) (Summary, error) {
	var sum Summary
	if err := os.MkdirAll(src.TmpDir, 0o755); err != nil {
		return sum, err
	}
	work, err := os.MkdirTemp(src.TmpDir, "backup-")
	if err != nil {
		return sum, err
	}
	defer os.RemoveAll(work)

	cw, err := newCompressor(w, comp, lowRes)
	if err != nil {
		return sum, err
	}
	tw := tar.NewWriter(cw)

	secretPath := filepath.Join(src.DataDir, "secret.key")
	_, serr := os.Stat(secretPath)
	hasSecret := serr == nil
	man := Manifest{Format: 1, CreatedAt: time.Now().UTC(), CrateVersion: src.Version, Dialect: string(src.Store.Dialect),
		Includes: inc, SecretKey: hasSecret}
	if err := addJSON(tw, entryManifest, man); err != nil {
		return sum, err
	}

	// Database snapshot first, so every file it references still exists.
	dbFile := filepath.Join(work, "db")
	dbEntry := entrySQLite
	if src.Store.Dialect == store.Postgres {
		dbEntry = entryPgDump
		err = pgDump(ctx, src.DatabaseURL, dbFile)
	} else {
		err = sqliteSnapshot(ctx, src.Store.DB, dbFile)
	}
	if err != nil {
		return sum, fmt.Errorf("database snapshot: %w", err)
	}
	if err := addFile(tw, dbEntry, dbFile); err != nil {
		return sum, err
	}
	_ = os.Remove(dbFile)

	settings, err := src.Store.GetSettings(ctx)
	if err != nil {
		return sum, err
	}
	if err := addJSON(tw, entrySettings, settings); err != nil {
		return sum, err
	}
	if hasSecret {
		if err := addFile(tw, entrySecret, secretPath); err != nil {
			return sum, err
		}
	}

	_ = src.Store.QueryRow(ctx, `SELECT COUNT(*) FROM documents WHERE deleted_at IS NULL`).Scan(&sum.Documents)
	keys, err := fileKeys(ctx, src.Store, inc)
	if err != nil {
		return sum, err
	}
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		n, err := addStored(ctx, tw, src.Files, key)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			sum.Missing++
		case err != nil:
			return sum, fmt.Errorf("add %s: %w", key, err)
		default:
			sum.Files++
			sum.Bytes += n
		}
	}
	if err := addJSON(tw, entrySummary, sum); err != nil {
		return sum, err
	}
	if err := tw.Close(); err != nil {
		return sum, err
	}
	return sum, cw.Close()
}

// fileKeys lists the storage keys to include, sorted.
func fileKeys(ctx context.Context, st *store.Store, inc Includes) ([]string, error) {
	var queries []string
	if inc.Originals {
		queries = append(queries,
			`SELECT original_key FROM documents`,
			`SELECT file_key FROM document_versions`)
	}
	if inc.Archives {
		queries = append(queries, `SELECT archive_key FROM documents WHERE archive_key IS NOT NULL`)
	}
	if inc.Thumbnails {
		queries = append(queries,
			`SELECT thumbnail_key FROM documents WHERE thumbnail_key IS NOT NULL`,
			`SELECT thumbnail_key FROM pages WHERE thumbnail_key IS NOT NULL`)
	}
	set := map[string]struct{}{}
	for _, q := range queries {
		rows, err := st.Query(ctx, q)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				rows.Close()
				return nil, err
			}
			if k != "" && validFileKey(k) {
				set[k] = struct{}{}
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys, nil
}

// validFileKey accepts relative, clean keys under the allowed roots.
func validFileKey(k string) bool {
	if k != path.Clean(k) || strings.HasPrefix(k, "/") || strings.Contains(k, "\\") || strings.Contains(k, "..") {
		return false
	}
	first, _, ok := strings.Cut(k, "/")
	return ok && slices.Contains(allowedFileRoots, first)
}

func addJSON(tw *tar.Writer, name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(b)), ModTime: time.Now()}); err != nil {
		return err
	}
	_, err = tw.Write(b)
	return err
}

func addFile(tw *tar.Writer, name, file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: fi.Size(), ModTime: fi.ModTime()}); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}

func addStored(ctx context.Context, tw *tar.Writer, files storage.Storage, key string) (int64, error) {
	r, info, err := files.Open(ctx, key)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	if err := tw.WriteHeader(&tar.Header{Name: filesPrefix + key, Mode: 0o644, Size: info.Size, ModTime: info.ModTime}); err != nil {
		return 0, err
	}
	n, err := io.CopyN(tw, r, info.Size)
	if err != nil {
		return n, fmt.Errorf("file changed while reading: %w", err)
	}
	return n, nil
}
