// Package store is Crate's persistence layer. It speaks plain database/sql
// and supports SQLite (default) and PostgreSQL from one set of repositories;
// dialect differences are confined to small helpers and per-dialect
// migrations.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver
	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/fts5"
	"github.com/pressly/goose/v3"
)

// Dialect identifies the SQL backend.
type Dialect string

const (
	SQLite   Dialect = "sqlite"
	Postgres Dialect = "postgres"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrInvalidRef   = errors.New("invalid reference")
	ErrCycle        = errors.New("folder cannot be moved into itself or a descendant")
	ErrInvalidInput = errors.New("invalid input")
	// ErrBusy means a worker is already processing the document.
	ErrBusy = errors.New("busy")
)

//go:embed migrations
var migrationsFS embed.FS

// dbtx is satisfied by *sql.DB, *sql.Tx and *sql.Conn.
type dbtx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// runner executes queries written with "?" placeholders against either
// dialect, rebinding them to "$n" for Postgres.
type runner struct {
	q dbtx
	d Dialect
}

func (r runner) exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return r.q.ExecContext(ctx, r.d.rebind(query), args...)
}

func (r runner) query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return r.q.QueryContext(ctx, r.d.rebind(query), args...)
}

func (r runner) queryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return r.q.QueryRowContext(ctx, r.d.rebind(query), args...)
}

// Store is the entry point to all repositories.
type Store struct {
	DB      *sql.DB
	Dialect Dialect
	Search  Searcher
	r       runner

	// vecOnce detects sqlite-vec or pgvector once. vecMode is blob when
	// neither extension is available (the default SQLite build).
	vecOnce sync.Once
	vecMode string
}

// Open connects to the database described by url. Supported forms:
//
//	sqlite:///abs/path/crate.db, sqlite://relative.db, file:crate.db, /path/crate.db
//	postgres://user:pass@host/db, postgresql://...
func Open(ctx context.Context, dbURL string) (*Store, error) {
	lower := strings.ToLower(dbURL)
	var (
		db      *sql.DB
		dialect Dialect
		err     error
	)
	switch {
	case strings.HasPrefix(lower, "postgres://"), strings.HasPrefix(lower, "postgresql://"):
		dialect = Postgres
		db, err = sql.Open("pgx", dbURL)
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(20)
		db.SetMaxIdleConns(5)
		db.SetConnMaxIdleTime(5 * time.Minute)
	default:
		dialect = SQLite
		path := sqlitePath(dbURL)
		if path != ":memory:" {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return nil, fmt.Errorf("create database dir: %w", err)
			}
		}
		dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
			"?_pragma=busy_timeout(15000)&_pragma=journal_mode(wal)&_pragma=foreign_keys(on)" +
			"&_pragma=synchronous(normal)&_txlock=immediate"
		db, err = driver.Open(dsn, func(c *sqlite3.Conn) error { return fts5.Register(c) })
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(8)
		db.SetMaxIdleConns(8)
		db.SetConnMaxIdleTime(0)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to %s database: %w", dialect, err)
	}

	s := &Store{DB: db, Dialect: dialect, r: runner{q: db, d: dialect}}
	if dialect == Postgres {
		s.Search = &pgSearcher{s: s}
	} else {
		s.Search = &sqliteSearcher{s: s}
	}
	return s, nil
}

func sqlitePath(u string) string {
	switch {
	case strings.HasPrefix(u, "sqlite://"):
		u = strings.TrimPrefix(u, "sqlite://")
	case strings.HasPrefix(u, "sqlite3://"):
		u = strings.TrimPrefix(u, "sqlite3://")
	case strings.HasPrefix(u, "sqlite:"):
		u = strings.TrimPrefix(u, "sqlite:")
	case strings.HasPrefix(u, "file:"):
		u = strings.TrimPrefix(u, "file:")
	}
	if i := strings.IndexByte(u, '?'); i >= 0 {
		u = u[:i]
	}
	return u
}

// Close closes the underlying database.
func (s *Store) Close() error { return s.DB.Close() }

// Migrate applies all pending migrations.
func (s *Store) Migrate(ctx context.Context) error {
	p, err := s.migrationProvider()
	if err != nil {
		return err
	}
	_, err = p.Up(ctx)
	return err
}

// MigrateDown rolls back the most recent migration.
func (s *Store) MigrateDown(ctx context.Context) error {
	p, err := s.migrationProvider()
	if err != nil {
		return err
	}
	_, err = p.Down(ctx)
	return err
}

// MigrationStatus returns a human-readable list of migrations and their state.
func (s *Store) MigrationStatus(ctx context.Context) ([]string, error) {
	p, err := s.migrationProvider()
	if err != nil {
		return nil, err
	}
	st, err := p.Status(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(st))
	for _, m := range st {
		out = append(out, fmt.Sprintf("%-8s %s", m.State, m.Source.Path))
	}
	return out, nil
}

func (s *Store) migrationProvider() (*goose.Provider, error) {
	dir := "migrations/sqlite"
	gd := goose.DialectSQLite3
	if s.Dialect == Postgres {
		dir = "migrations/postgres"
		gd = goose.DialectPostgres
	}
	sub, err := fs.Sub(migrationsFS, dir)
	if err != nil {
		return nil, err
	}
	// Feature branches add migrations in reserved version ranges, so a lower
	// version may land after a higher one was already applied.
	return goose.NewProvider(gd, s.DB, sub, goose.WithAllowOutofOrder(true))
}

// tx runs fn in a transaction, committing on success.
func (s *Store) tx(ctx context.Context, fn func(r runner) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(runner{q: tx, d: s.Dialect}); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// rebind converts "?" placeholders to "$n" for Postgres. Question marks
// inside single-quoted literals are left alone.
func (d Dialect) rebind(q string) string {
	if d != Postgres || !strings.Contains(q, "?") {
		return q
	}
	var b strings.Builder
	b.Grow(len(q) + 16)
	n := 0
	inQuote := false
	for i := 0; i < len(q); i++ {
		c := q[i]
		switch {
		case c == '\'':
			inQuote = !inQuote
			b.WriteByte(c)
		case c == '?' && !inQuote:
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// sqliteTimeLayout is fixed-width so that lexical order equals time order.
const sqliteTimeLayout = "2006-01-02T15:04:05.000000Z"

// ts converts a time to the dialect's storage representation.
func (s *Store) ts(t time.Time) any { return tsFor(s.Dialect, t) }

func tsFor(d Dialect, t time.Time) any {
	t = t.UTC().Truncate(time.Microsecond)
	if d == Postgres {
		return t
	}
	return t.Format(sqliteTimeLayout)
}

func tsPtr(d Dialect, t *time.Time) any {
	if t == nil {
		return nil
	}
	return tsFor(d, *t)
}

func now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

// nullTime scans timestamps from either dialect.
type nullTime struct {
	Time  time.Time
	Valid bool
}

func (n *nullTime) Scan(v any) error {
	switch x := v.(type) {
	case nil:
		n.Valid = false
		return nil
	case time.Time:
		n.Time, n.Valid = x.UTC(), true
		return nil
	case string:
		return n.parse(x)
	case []byte:
		return n.parse(string(x))
	case int64:
		n.Time, n.Valid = time.Unix(x, 0).UTC(), true
		return nil
	}
	return fmt.Errorf("cannot scan %T into time", v)
}

func (n *nullTime) parse(s string) error {
	for _, layout := range []string{sqliteTimeLayout, time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			n.Time, n.Valid = t.UTC(), true
			return nil
		}
	}
	return fmt.Errorf("cannot parse time %q", s)
}

func (n nullTime) ptr() *time.Time {
	if !n.Valid {
		return nil
	}
	t := n.Time
	return &t
}

// mapErr translates driver errors into store sentinel errors.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return fmt.Errorf("%w: %s", ErrConflict, pgErr.ConstraintName)
		case "23503":
			return fmt.Errorf("%w: %s", ErrInvalidRef, pgErr.ConstraintName)
		}
		return err
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "UNIQUE constraint failed"):
		return fmt.Errorf("%w: %s", ErrConflict, msg)
	case strings.Contains(msg, "FOREIGN KEY constraint failed"):
		return fmt.Errorf("%w: %s", ErrInvalidRef, msg)
	}
	return err
}

// placeholders returns "?, ?, ?" for n parameters.
func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

func toAny[T any](xs []T) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}
