// Package storetest holds helpers for tests that run against a throwaway
// Postgres schema when CRATE_TEST_POSTGRES_URL is set.
package storetest

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"
)

// PostgresURL returns the base Postgres URL for tests ("" when unset).
func PostgresURL() string { return os.Getenv("CRATE_TEST_POSTGRES_URL") }

// SchemaURL creates a throwaway schema on base and returns a URL whose
// search_path points at it; the schema is dropped when the test ends.
func SchemaURL(t testing.TB, base string) string {
	t.Helper()
	schema := fmt.Sprintf("t_%d", time.Now().UnixNano())
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db, err := sql.Open("pgx", base); err == nil {
			_, _ = db.Exec("DROP SCHEMA " + schema + " CASCADE")
			db.Close()
		}
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}
