package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

func TestMCPInboxMigrationClearsExistingRows(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	assertMCPInboxMigration(t, s)

	if base := os.Getenv("CRATE_TEST_POSTGRES_URL"); base != "" {
		assertMCPInboxMigration(t, openUnmigratedPostgres(t, base))
	}
}

func openUnmigratedPostgres(t *testing.T, base string) *Store {
	t.Helper()
	ctx := context.Background()
	schema := fmt.Sprintf("t_%d", time.Now().UnixNano())
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		a, err := sql.Open("pgx", base)
		if err == nil {
			_, _ = a.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
			a.Close()
		}
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	s, err := Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func assertMCPInboxMigration(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	p, err := s.migrationProvider()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 88); err != nil {
		t.Fatal(err)
	}

	mcp := seedInboxDoc(t, s, "MCP letter", "api", "mcp", access.Sensitive, true)
	zip := seedInboxDoc(t, s, "MCP zip page", "api", "mcp taxes.zip", access.Normal, false)
	split := seedInboxDoc(t, s, "MCP split", "api", "mcp · split 1/2", access.Normal, false)
	human := seedInboxDoc(t, s, "Human scan", "upload", "", access.Normal, false)
	apiUp := seedInboxDoc(t, s, "Token upload", "api", "", access.Normal, false)
	email := seedInboxDoc(t, s, "Email bill", "email", "Home · a@b.test", access.Normal, false)
	consume := seedInboxDoc(t, s, "Consume drop", "consume", "", access.Normal, false)
	scan := seedInboxDoc(t, s, "Hallway scan", "scanner", "Hallway", access.Normal, false)
	almost := seedInboxDoc(t, s, "Not mcp prefix", "api", "mcpfoo", access.Normal, false)
	trashed := seedInboxDoc(t, s, "Trashed MCP", "api", "mcp", access.Normal, false)
	if err := s.TrashDocument(ctx, trashed.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}

	assertReview(t, s, mcp.ID, false)
	assertReview(t, s, zip.ID, false)
	assertReview(t, s, split.ID, false)
	assertReview(t, s, human.ID, true)
	assertReview(t, s, apiUp.ID, true)
	assertReview(t, s, email.ID, true)
	assertReview(t, s, consume.ID, true)
	assertReview(t, s, scan.ID, true)
	assertReview(t, s, almost.ID, true)
	assertReview(t, s, trashed.ID, true)

	got, err := s.GetDocument(ctx, mcp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "MCP letter" || got.Sensitivity != access.Sensitive {
		t.Fatalf("mcp metadata changed: %+v", got)
	}
	var exclude bool
	if err := s.r.queryRow(ctx, `SELECT exclude_from_ai FROM documents WHERE id = ?`, mcp.ID).Scan(&exclude); err != nil {
		t.Fatal(err)
	}
	if !exclude {
		t.Fatal("exclude_from_ai was cleared")
	}
}

func seedInboxDoc(t *testing.T, s *Store, title, source, detail string, sens access.Sensitivity, excludeAI bool) *Document {
	t.Helper()
	ctx := context.Background()
	d := mustDoc(t, s, title, func(doc *Document) {
		doc.Source = source
		doc.SourceDetail = detail
		doc.Sensitivity = sens
	})
	if _, err := s.SetNeedsReview(ctx, []string{d.ID}, true); err != nil {
		t.Fatal(err)
	}
	if excludeAI {
		if _, err := s.r.exec(ctx, `UPDATE documents SET exclude_from_ai = ? WHERE id = ?`, true, d.ID); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func assertReview(t *testing.T, s *Store, id string, want bool) {
	t.Helper()
	got, err := s.GetDocument(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.NeedsReview != want {
		t.Fatalf("%s needs_review = %v, want %v (source %s %q deleted %v)", got.Title, got.NeedsReview, want, got.Source, got.SourceDetail, got.DeletedAt != nil)
	}
}
