package store

import (
	"context"
	"database/sql"
	"time"
)

// Exec, Query and QueryRow run "?"-placeholder SQL against either dialect.
// They let feature packages that own their tables (automation, notify) share
// the connection without reimplementing dialect handling.
func (s *Store) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	res, err := s.r.exec(ctx, query, args...)
	return res, mapErr(err)
}

func (s *Store) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return s.r.query(ctx, query, args...)
}

func (s *Store) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return s.r.queryRow(ctx, query, args...)
}

// TS converts a time to the dialect's storage representation.
func (s *Store) TS(t time.Time) any { return s.ts(t) }

// NullTime scans timestamps written by TS from either dialect.
type NullTime = nullTime

// Ptr returns the time or nil when NULL.
func (n NullTime) Ptr() *time.Time { return n.ptr() }

// MapErr translates driver errors into the store sentinel errors.
func MapErr(err error) error { return mapErr(err) }

// Affected returns ErrNotFound when a statement touched no rows.
func Affected(res sql.Result, err error) error { return affected(res, err) }

// Placeholders returns "?, ?, ?" for n parameters.
func Placeholders(n int) string { return placeholders(n) }
