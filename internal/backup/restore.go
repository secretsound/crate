package backup

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// ErrNotEmpty is returned when a restore would overwrite existing data and
// Force is not set.
var ErrNotEmpty = errors.New("the data directory already contains data; stop Crate and use --force to replace it")

// Contents is what reading through an archive found.
type Contents struct {
	Manifest Manifest
	Summary  Summary
	Header   Header
	// HasDatabase reports the presence of the database snapshot.
	HasDatabase bool
}

// walk decrypts, decompresses and iterates the archive entries. handle is
// called for each regular file entry with its cleaned name; it must consume
// or ignore body. The whole stream (including the authentication tag of the
// last chunk) is read, so a nil error means the backup is intact.
func walk(in io.Reader, passphrase string, handle func(name string, size int64, body io.Reader) error) (Contents, error) {
	var c Contents
	dec, hdr, err := NewDecryptReader(in, passphrase)
	if err != nil {
		return c, err
	}
	c.Header = hdr
	zr, err := newDecompressor(dec, hdr.Compression)
	if err != nil {
		return c, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	sawManifest := false
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return c, corrupt(err)
		}
		if h.Typeflag != tar.TypeReg {
			if h.Typeflag == tar.TypeDir {
				continue
			}
			return c, fmt.Errorf("%w: unexpected entry type in %s", ErrCorrupt, h.Name)
		}
		name := path.Clean(h.Name)
		if !strings.HasPrefix(name, root) || strings.Contains(name, "..") {
			return c, fmt.Errorf("%w: unexpected entry %q", ErrCorrupt, h.Name)
		}
		switch name {
		case entryManifest:
			if err := readJSON(tr, &c.Manifest); err != nil {
				return c, corrupt(err)
			}
			sawManifest = true
			continue
		case entrySummary:
			if err := readJSON(tr, &c.Summary); err != nil {
				return c, corrupt(err)
			}
			continue
		case entrySQLite, entryPgDump:
			c.HasDatabase = true
		}
		if err := handle(name, h.Size, tr); err != nil {
			return c, err
		}
	}
	// Reading past the tar end marker drains the remaining padding so the
	// decryptor reaches the final chunk and verifies it.
	if _, err := io.Copy(io.Discard, zr); err != nil {
		return c, corrupt(err)
	}
	if !sawManifest {
		return c, fmt.Errorf("%w: manifest is missing", ErrCorrupt)
	}
	if c.Manifest.Format != 1 {
		return c, fmt.Errorf("unsupported backup contents format %d", c.Manifest.Format)
	}
	if !c.HasDatabase {
		return c, fmt.Errorf("%w: no database in the backup", ErrCorrupt)
	}
	return c, nil
}

// corrupt keeps a wrapped ErrCorrupt and turns other decoding failures into one.
func corrupt(err error) error {
	if errors.Is(err, ErrCorrupt) {
		return err
	}
	return fmt.Errorf("%w: %v", ErrCorrupt, err)
}

func readJSON(r io.Reader, v any) error {
	return json.NewDecoder(io.LimitReader(r, 64<<20)).Decode(v)
}

// Verify reads the entire backup with the passphrase and reports its
// contents. It writes nothing.
func Verify(in io.Reader, passphrase string) (Contents, error) {
	return walk(in, passphrase, func(string, int64, io.Reader) error { return nil })
}

// RestoreOptions control Restore.
type RestoreOptions struct {
	DataDir     string
	DatabaseURL string
	// Force allows replacing existing data.
	Force bool
	// Live restores into the running database of this store instead of
	// replacing the database file (used by the setup wizard on a fresh
	// instance). The caller must have checked the instance is empty.
	Live *store.Store
}

// Restore applies a backup to the data directory and database.
func Restore(ctx context.Context, in io.Reader, passphrase string, o RestoreOptions) (Contents, error) {
	var zero Contents
	if o.DataDir == "" {
		return zero, errors.New("data directory is not set")
	}
	if o.Live == nil && !o.Force {
		if why, nonEmpty := dataNonEmpty(ctx, o.DataDir, o.DatabaseURL); nonEmpty {
			return zero, fmt.Errorf("%w (%s)", ErrNotEmpty, why)
		}
	}
	if err := os.MkdirAll(o.DataDir, 0o755); err != nil {
		return zero, err
	}
	var idb [4]byte
	_, _ = rand.Read(idb[:])
	stage := filepath.Join(o.DataDir, ".restore-"+hex.EncodeToString(idb[:]))
	if err := os.MkdirAll(stage, 0o700); err != nil {
		return zero, err
	}
	defer os.RemoveAll(stage)

	var dbStaged, secretStaged string
	var dbKind string
	contents, err := walk(in, passphrase, func(name string, size int64, body io.Reader) error {
		switch {
		case name == entrySQLite || name == entryPgDump:
			dbStaged = filepath.Join(stage, "db")
			dbKind = name
			return writeStaged(dbStaged, body)
		case name == entrySecret:
			secretStaged = filepath.Join(stage, "secret.key")
			return writeStaged(secretStaged, body)
		case strings.HasPrefix(name, filesPrefix):
			key := strings.TrimPrefix(name, filesPrefix)
			if !validFileKey(key) {
				return fmt.Errorf("%w: refusing unexpected path %q", ErrCorrupt, key)
			}
			return writeStaged(filepath.Join(stage, "files", filepath.FromSlash(key)), body)
		}
		return nil // settings.json and unknown entries are informational
	})
	if err != nil {
		return contents, err
	}

	// The archive is verified end to end; nothing live has been touched yet.
	suffix := ".before-restore-" + time.Now().Format("20060102-150405")

	// Database.
	switch {
	case dbKind == entryPgDump:
		if o.Live != nil && o.Live.Dialect != store.Postgres || o.Live == nil && !isPostgresURL(o.DatabaseURL) {
			return contents, errors.New("this backup is of a PostgreSQL database but Crate is configured for SQLite")
		}
		if err := pgRestore(ctx, o.DatabaseURL, dbStaged); err != nil {
			return contents, fmt.Errorf("restore database: %w", err)
		}
	case o.Live != nil:
		if o.Live.Dialect != store.SQLite {
			return contents, errors.New("this backup is of a SQLite database but Crate is configured for PostgreSQL")
		}
		if err := sqliteRestoreInto(ctx, o.Live.DB, dbStaged); err != nil {
			return contents, fmt.Errorf("restore database: %w", err)
		}
	default:
		if isPostgresURL(o.DatabaseURL) {
			return contents, errors.New("this backup is of a SQLite database but Crate is configured for PostgreSQL")
		}
		if err := replaceSQLiteFile(sqlitePathFromURL(o.DatabaseURL), dbStaged, suffix); err != nil {
			return contents, fmt.Errorf("restore database: %w", err)
		}
	}

	// Secret key.
	if secretStaged != "" {
		dst := filepath.Join(o.DataDir, "secret.key")
		if old, err := os.ReadFile(dst); err == nil {
			if nb, _ := os.ReadFile(secretStaged); string(nb) != string(old) {
				_ = os.Rename(dst, dst+suffix)
			}
		}
		if err := os.Rename(secretStaged, dst); err != nil {
			return contents, err
		}
		_ = os.Chmod(dst, 0o600)
	}

	// Files: renames within one filesystem, so this is quick.
	filesRoot := filepath.Join(stage, "files")
	err = filepath.WalkDir(filesRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(filesRoot, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(o.DataDir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.Rename(p, dst)
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return contents, fmt.Errorf("restore files: %w", err)
	}
	return contents, nil
}

func writeStaged(dst string, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// replaceSQLiteFile swaps a staged database in for dbPath, moving the old
// one (and removing its WAL/SHM files, which belong to it) aside.
func replaceSQLiteFile(dbPath, staged, suffix string) error {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(dbPath); err == nil {
		if err := os.Rename(dbPath, dbPath+suffix); err != nil {
			return err
		}
	}
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")
	return os.Rename(staged, dbPath)
}

func isPostgresURL(u string) bool {
	l := strings.ToLower(u)
	return strings.HasPrefix(l, "postgres://") || strings.HasPrefix(l, "postgresql://")
}

func sqlitePathFromURL(u string) string {
	for _, p := range []string{"sqlite://", "sqlite3://", "sqlite:", "file:"} {
		if strings.HasPrefix(u, p) {
			u = strings.TrimPrefix(u, p)
			break
		}
	}
	if i := strings.IndexByte(u, '?'); i >= 0 {
		u = u[:i]
	}
	return u
}

// dataNonEmpty reports whether restoring would overwrite existing data.
func dataNonEmpty(ctx context.Context, dataDir, dbURL string) (string, bool) {
	if !isPostgresURL(dbURL) {
		if fi, err := os.Stat(sqlitePathFromURL(dbURL)); err == nil && fi.Size() > 0 {
			return "a database already exists at " + sqlitePathFromURL(dbURL), true
		}
	} else if st, err := store.Open(ctx, dbURL); err == nil {
		defer st.Close()
		if n, err := st.CountUsers(ctx); err == nil && n > 0 {
			return "the PostgreSQL database already has users", true
		}
	}
	for _, d := range allowedFileRoots {
		if ents, err := os.ReadDir(filepath.Join(dataDir, d)); err == nil && len(ents) > 0 {
			return d + "/ already contains files", true
		}
	}
	return "", false
}
