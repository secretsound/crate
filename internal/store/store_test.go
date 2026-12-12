package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/search"
)

// testStores returns a migrated SQLite store and, when CRATE_TEST_POSTGRES_URL
// is set, a Postgres store isolated in its own schema.
func testStores(t *testing.T) map[string]*Store {
	t.Helper()
	ctx := context.Background()
	out := map[string]*Store{}

	s, err := Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	out["sqlite"] = s

	if base := os.Getenv("CRATE_TEST_POSTGRES_URL"); base != "" {
		out["postgres"] = OpenTestPostgres(t, base)
	}
	return out
}

// OpenTestPostgres creates a throwaway schema and returns a migrated store
// bound to it.
func OpenTestPostgres(t *testing.T, base string) *Store {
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
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func forEachStore(t *testing.T, fn func(t *testing.T, s *Store)) {
	for name, s := range testStores(t) {
		t.Run(name, func(t *testing.T) { fn(t, s) })
	}
}

func mustDoc(t *testing.T, s *Store, title string, mod func(*Document)) *Document {
	t.Helper()
	d := &Document{Title: title, OriginalFilename: title + ".pdf", MimeType: "application/pdf", Size: 100,
		Checksum: NewID(), OriginalKey: "originals/" + title}
	if mod != nil {
		mod(d)
	}
	if err := s.CreateDocument(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	return d
}

func ptr[T any](v T) *T { return &v }

func TestUsersAndSessions(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		u := &User{Username: "Alice", PasswordHash: "x"}
		if err := s.CreateFirstAdmin(ctx, u); err != nil {
			t.Fatal(err)
		}
		if u.Role != RoleAdmin {
			t.Fatalf("role = %s", u.Role)
		}
		if err := s.CreateFirstAdmin(ctx, &User{Username: "bob"}); !errors.Is(err, ErrConflict) {
			t.Fatalf("second setup err = %v", err)
		}
		if err := s.CreateUser(ctx, &User{Username: "alice"}); !errors.Is(err, ErrConflict) {
			t.Fatalf("duplicate username err = %v", err)
		}
		got, err := s.GetUserByUsername(ctx, "ALICE")
		if err != nil || got.ID != u.ID {
			t.Fatalf("lookup: %v %+v", err, got)
		}

		if err := s.CreateSession(ctx, "hash1", u.ID, time.Hour, "ua", "1.2.3.4"); err != nil {
			t.Fatal(err)
		}
		su, _, err := s.SessionUser(ctx, "hash1")
		if err != nil || su.ID != u.ID {
			t.Fatalf("session user: %v", err)
		}
		if err := s.CreateSession(ctx, "expired", u.ID, -time.Hour, "", ""); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.SessionUser(ctx, "expired"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expired session err = %v", err)
		}
		_ = s.DeleteSession(ctx, "hash1")
		if _, _, err := s.SessionUser(ctx, "hash1"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("deleted session err = %v", err)
		}

		tok := &APIToken{UserID: u.ID, Name: "cli", Prefix: "crate_ab"}
		if err := s.CreateAPIToken(ctx, tok, "tokhash"); err != nil {
			t.Fatal(err)
		}
		tu, err := s.TokenUser(ctx, "tokhash")
		if err != nil || tu.ID != u.ID {
			t.Fatalf("token user: %v", err)
		}
		toks, _ := s.ListAPITokens(ctx, u.ID)
		if len(toks) != 1 || toks[0].LastUsedAt == nil {
			t.Fatalf("tokens = %+v", toks)
		}
	})
}

func TestDocumentsListAndPatch(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		f, err := s.CreateFolder(ctx, "Finance", nil)
		if err != nil {
			t.Fatal(err)
		}
		tag, err := s.CreateTag(ctx, "Tax", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		corr, err := s.CreateEntity(ctx, Correspondents, "ACME")
		if err != nil {
			t.Fatal(err)
		}
		var docs []*Document
		for i := range 7 {
			docs = append(docs, mustDoc(t, s, fmt.Sprintf("doc %c", 'g'-i), func(d *Document) {
				if i%2 == 0 {
					d.FolderID = &f.ID
				}
			}))
		}

		// Patch: tags, correspondent, date, asn.
		if err := s.UpdateDocument(ctx, docs[0].ID, DocumentPatch{
			TagIDs:          Optional[[]string]{Set: true, Value: &[]string{tag.ID}},
			CorrespondentID: Optional[string]{Set: true, Value: &corr.ID},
			DocumentDate:    Optional[string]{Set: true, Value: ptr("2025-03-01")},
			ASN:             Optional[int64]{Set: true, Value: ptr(int64(42))},
			Notes:           Optional[string]{Set: true, Value: ptr("hello")},
		}); err != nil {
			t.Fatal(err)
		}
		if err := s.UpdateDocument(ctx, docs[1].ID, DocumentPatch{ASN: Optional[int64]{Set: true, Value: ptr(int64(42))}}); !errors.Is(err, ErrConflict) {
			t.Fatalf("duplicate asn err = %v", err)
		}
		if err := s.UpdateDocument(ctx, docs[1].ID, DocumentPatch{FolderID: Optional[string]{Set: true, Value: ptr("nope")}}); !errors.Is(err, ErrInvalidRef) {
			t.Fatalf("bad folder err = %v", err)
		}
		got, _ := s.GetDocument(ctx, docs[0].ID)
		if len(got.TagIDs) != 1 || *got.CorrespondentID != corr.ID || *got.ASN != 42 || *got.DocumentDate != "2025-03-01" || got.Notes != "hello" {
			t.Fatalf("patched doc = %+v", got)
		}
		// Clearing with null.
		if err := s.UpdateDocument(ctx, docs[0].ID, DocumentPatch{CorrespondentID: Optional[string]{Set: true}}); err != nil {
			t.Fatal(err)
		}
		got, _ = s.GetDocument(ctx, docs[0].ID)
		if got.CorrespondentID != nil {
			t.Fatal("correspondent not cleared")
		}
		// A tagged but unfiled doc is not in the inbox.
		if err := s.UpdateDocument(ctx, docs[1].ID, DocumentPatch{TagIDs: Optional[[]string]{Set: true, Value: &[]string{tag.ID}}}); err != nil {
			t.Fatal(err)
		}

		tests := []struct {
			name   string
			filter DocumentFilter
			want   int
		}{
			{"all", DocumentFilter{}, 7},
			{"folder", DocumentFilter{FolderID: f.ID}, 4},
			{"unfiled", DocumentFilter{Unfiled: true}, 3},
			{"inbox", DocumentFilter{Inbox: true}, 2},
			{"tag", DocumentFilter{TagID: tag.ID}, 2},
			{"status", DocumentFilter{Status: "pending"}, 7},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				items, _, total, err := s.ListDocuments(ctx, tc.filter)
				if err != nil {
					t.Fatal(err)
				}
				if total != tc.want || len(items) != tc.want {
					t.Fatalf("got %d/%d want %d", len(items), total, tc.want)
				}
			})
		}

		// Cursor pagination for every sort visits all docs exactly once in order.
		for sort := range ValidSorts {
			t.Run("paginate "+sort, func(t *testing.T) {
				seen := map[string]bool{}
				var titles []string
				cur := ""
				for page := 0; page < 10; page++ {
					items, next, total, err := s.ListDocuments(ctx, DocumentFilter{Sort: sort, Limit: 3, Cursor: cur})
					if err != nil {
						t.Fatal(err)
					}
					if total != 7 {
						t.Fatalf("total = %d", total)
					}
					for _, d := range items {
						if seen[d.ID] {
							t.Fatalf("duplicate %s", d.ID)
						}
						seen[d.ID] = true
						titles = append(titles, d.Title)
					}
					if next == "" {
						break
					}
					cur = next
				}
				if len(seen) != 7 {
					t.Fatalf("saw %d docs", len(seen))
				}
				if sort == "title" && titles[0] != "doc a" {
					t.Fatalf("title order: %v", titles)
				}
				if sort == "-title" && titles[0] != "doc g" {
					t.Fatalf("-title order: %v", titles)
				}
			})
		}

		// Trash and restore.
		if err := s.TrashDocument(ctx, docs[2].ID); err != nil {
			t.Fatal(err)
		}
		trash, _ := s.ListTrash(ctx)
		if len(trash) != 1 || trash[0].DeletedAt == nil {
			t.Fatalf("trash = %v", trash)
		}
		_, _, total, _ := s.ListDocuments(ctx, DocumentFilter{})
		if total != 6 {
			t.Fatalf("total after trash = %d", total)
		}
		if err := s.RestoreDocument(ctx, docs[2].ID); err != nil {
			t.Fatal(err)
		}
		if err := s.RestoreDocument(ctx, docs[2].ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("double restore err = %v", err)
		}

		// Bulk.
		ids := []string{docs[3].ID, docs[4].ID}
		if n, err := s.BulkUpdate(ctx, BulkAction{IDs: ids, Action: "addTags", TagIDs: []string{tag.ID}}); err != nil || n != 2 {
			t.Fatalf("addTags: %d %v", n, err)
		}
		if n, _ := s.BulkUpdate(ctx, BulkAction{IDs: ids, Action: "addTags", TagIDs: []string{tag.ID}}); n != 2 {
			t.Fatalf("idempotent addTags: %d", n)
		}
		tg, _ := s.GetTag(ctx, tag.ID)
		if tg.DocumentCount != 4 {
			t.Fatalf("tag count = %d", tg.DocumentCount)
		}
		if n, err := s.BulkUpdate(ctx, BulkAction{IDs: ids, Action: "move", FolderID: &f.ID}); err != nil || n != 2 {
			t.Fatalf("move: %d %v", n, err)
		}
		if n, err := s.BulkUpdate(ctx, BulkAction{IDs: ids, Action: "delete"}); err != nil || n != 2 {
			t.Fatalf("delete: %d %v", n, err)
		}
		if _, err := s.BulkUpdate(ctx, BulkAction{IDs: ids, Action: "explode"}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("bad action err = %v", err)
		}

		st, err := s.GetStats(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.Documents != 5 || st.Folders != 1 || st.Tags != 1 || st.StorageBytes != 700 {
			t.Fatalf("stats = %+v", st)
		}

		// Deleting a correspondent unsets it on documents.
		_ = s.UpdateDocument(ctx, docs[5].ID, DocumentPatch{CorrespondentID: Optional[string]{Set: true, Value: &corr.ID}})
		if err := s.DeleteEntity(ctx, Correspondents, corr.ID); err != nil {
			t.Fatal(err)
		}
		got, _ = s.GetDocument(ctx, docs[5].ID)
		if got.CorrespondentID != nil {
			t.Fatal("correspondent FK not cleared")
		}
	})
}

func TestFolderMoves(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		a, _ := s.CreateFolder(ctx, "A", nil)
		b, _ := s.CreateFolder(ctx, "B", &a.ID)
		c, _ := s.CreateFolder(ctx, "C", &b.ID)
		x, _ := s.CreateFolder(ctx, "X", nil)
		if c.Path != "/A/B/C" {
			t.Fatalf("path = %s", c.Path)
		}
		if _, err := s.CreateFolder(ctx, "b", &a.ID); !errors.Is(err, ErrConflict) {
			t.Fatalf("sibling dup err = %v", err)
		}
		if _, err := s.CreateFolder(ctx, "a/b", nil); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("slash err = %v", err)
		}

		tests := []struct {
			name    string
			id      string
			rename  *string
			move    Optional[string]
			wantErr error
			want    map[string]string // folder id -> path
		}{
			{"cycle self", a.ID, nil, Optional[string]{Set: true, Value: &a.ID}, ErrCycle, nil},
			{"cycle descendant", a.ID, nil, Optional[string]{Set: true, Value: &c.ID}, ErrCycle, nil},
			{"missing parent", a.ID, nil, Optional[string]{Set: true, Value: ptr("missing")}, ErrInvalidRef, nil},
			{"move B under X", b.ID, nil, Optional[string]{Set: true, Value: &x.ID}, nil,
				map[string]string{b.ID: "/X/B", c.ID: "/X/B/C", a.ID: "/A"}},
			{"rename X", x.ID, ptr("Archive"), Optional[string]{}, nil,
				map[string]string{x.ID: "/Archive", b.ID: "/Archive/B", c.ID: "/Archive/B/C"}},
			{"move B to root", b.ID, nil, Optional[string]{Set: true}, nil,
				map[string]string{b.ID: "/B", c.ID: "/B/C"}},
			{"rename+move C under A", c.ID, ptr("Ünïcode"), Optional[string]{Set: true, Value: &a.ID}, nil,
				map[string]string{c.ID: "/A/Ünïcode"}},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := s.UpdateFolder(ctx, tc.id, tc.rename, tc.move)
				if tc.wantErr != nil {
					if !errors.Is(err, tc.wantErr) {
						t.Fatalf("err = %v, want %v", err, tc.wantErr)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				for id, want := range tc.want {
					f, err := s.GetFolder(ctx, id)
					if err != nil {
						t.Fatal(err)
					}
					if f.Path != want {
						t.Errorf("folder %s path = %q, want %q", f.Name, f.Path, want)
					}
					if !strings.HasSuffix(f.IDPath, "/"+f.ID+"/") {
						t.Errorf("bad id_path %q", f.IDPath)
					}
				}
			})
		}

		// Recursive delete unfiles documents.
		d := mustDoc(t, s, "inC", func(d *Document) { d.FolderID = &c.ID })
		affected, err := s.DeleteFolder(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(affected) != 1 || affected[0] != d.ID {
			t.Fatalf("affected = %v", affected)
		}
		if _, err := s.GetFolder(ctx, c.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("descendant not deleted: %v", err)
		}
		got, _ := s.GetDocument(ctx, d.ID)
		if got.FolderID != nil {
			t.Fatal("document not unfiled")
		}
		all, _ := s.ListFolders(ctx)
		if len(all) != 2 {
			t.Fatalf("remaining folders = %d", len(all))
		}

		ef, err := s.EnsureFolderPath(ctx, []string{"Taxes", "2025"})
		if err != nil || ef.Path != "/Taxes/2025" {
			t.Fatalf("ensure: %v %v", ef, err)
		}
		ef2, _ := s.EnsureFolderPath(ctx, []string{"taxes", "2025"})
		if ef2.ID != ef.ID {
			t.Fatal("EnsureFolderPath not idempotent")
		}
	})
}

func TestSearch(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		fin, _ := s.CreateFolder(ctx, "Finance", nil)
		sub, _ := s.CreateFolder(ctx, "2025", &fin.ID)
		tax, _ := s.CreateTag(ctx, "Tax", "#ff0000", nil)
		acme, _ := s.CreateEntity(ctx, Correspondents, "ACME Insurance")

		index := func(d *Document, content string) {
			if err := s.SaveProcessingResult(ctx, d.ID, ProcessingResult{Content: content}); err != nil {
				t.Fatal(err)
			}
		}
		d1 := mustDoc(t, s, "Home insurance policy", func(d *Document) {
			d.FolderID = &sub.ID
			d.CorrespondentID = &acme.ID
			d.DocumentDate = ptr("2025-06-15")
		})
		index(d1, "Your policy number is 12345. Coverage <b>includes</b> fire and flood damage.")
		d2 := mustDoc(t, s, "Electricity invoice", func(d *Document) { d.DocumentDate = ptr("2024-01-10") })
		index(d2, "Invoice for electricity usage in January. Amount due 120 EUR.")
		_ = s.UpdateDocument(ctx, d2.ID, DocumentPatch{TagIDs: Optional[[]string]{Set: true, Value: &[]string{tax.ID}}})
		d3 := mustDoc(t, s, "Trashed invoice", nil)
		index(d3, "invoice that was deleted")
		_ = s.TrashDocument(ctx, d3.ID)

		tests := []struct {
			q        string
			folderID string
			want     []string
		}{
			{"invoice", "", []string{d2.ID}},
			{"invoi", "", []string{d2.ID}},
			{`"policy number"`, "", []string{d1.ID}},
			{`"number policy"`, "", nil},
			{"flood", "", []string{d1.ID}},
			{"insurance", "", []string{d1.ID}},
			{"tag:tax", "", []string{d2.ID}},
			{"tag:Tax invoice", "", []string{d2.ID}},
			{"tag:tax policy", "", nil},
			{`from:"acme insurance"`, "", []string{d1.ID}},
			{"folder:finance", "", []string{d1.ID}},
			{"folder:/Finance/2025", "", []string{d1.ID}},
			{"after:2025-01-01", "", []string{d1.ID}},
			{"before:2024", "", []string{d2.ID}},
			{"after:2024-01-10 before:2024-01-10", "", []string{d2.ID}},
			{"", fin.ID, []string{d1.ID}},
			{"invoice", fin.ID, nil},
			{"nonexistentword", "", nil},
			{"AND OR NOT", "", nil},
		}
		for _, tc := range tests {
			t.Run(tc.q, func(t *testing.T) {
				hits, total, err := s.Search.Search(ctx, SearchParams{Query: search.Parse(tc.q), FolderID: tc.folderID, Limit: 20})
				if err != nil {
					t.Fatal(err)
				}
				var got []string
				for _, h := range hits {
					got = append(got, h.Document.ID)
				}
				if fmt.Sprint(got) != fmt.Sprint(tc.want) || total != len(tc.want) {
					t.Fatalf("got %v (total %d), want %v", got, total, tc.want)
				}
			})
		}

		hits, _, _ := s.Search.Search(ctx, SearchParams{Query: search.Parse("coverage"), Limit: 5})
		// Raw HTML in content must never come through unescaped (Postgres'
		// ts_headline strips tags, SQLite's snippet keeps them escaped).
		if len(hits) != 1 || !strings.Contains(hits[0].Snippet, "<mark>") || strings.Contains(hits[0].Snippet, "<b>") {
			t.Fatalf("snippet = %q", hits[0].Snippet)
		}

		// Rename updates the indexed title.
		_ = s.UpdateDocument(ctx, d2.ID, DocumentPatch{Title: Optional[string]{Set: true, Value: ptr("Power bill zebra")}})
		hits, _, _ = s.Search.Search(ctx, SearchParams{Query: search.Parse("zebra"), Limit: 5})
		if len(hits) != 1 {
			t.Fatalf("renamed title not searchable: %v", hits)
		}
	})
}

func TestJobQueue(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		j, err := s.EnqueueJob(ctx, "process", nil, []byte(`{"a":1}`), 2)
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.ClaimJob(ctx)
		if err != nil || got == nil || got.ID != j.ID || got.Attempts != 1 || strings.ReplaceAll(string(got.Payload), " ", "") != `{"a":1}` {
			t.Fatalf("claim: %+v %v", got, err)
		}
		if again, _ := s.ClaimJob(ctx); again != nil {
			t.Fatal("claimed running job twice")
		}
		qc, _ := s.QueueCounts(ctx)
		if qc.Running != 1 {
			t.Fatalf("counts = %+v", qc)
		}
		_ = s.RetryJob(ctx, j.ID, "boom", time.Now().Add(time.Hour))
		if again, _ := s.ClaimJob(ctx); again != nil {
			t.Fatal("claimed job before run_at")
		}
		_ = s.RetryJob(ctx, j.ID, "boom", time.Now().Add(-time.Second))
		got, _ = s.ClaimJob(ctx)
		if got == nil || got.Attempts != 2 || got.LastError == nil || *got.LastError != "boom" {
			t.Fatalf("retry claim: %+v", got)
		}
		_ = s.FailJob(ctx, j.ID, "final")
		qc, _ = s.QueueCounts(ctx)
		if qc.Failed != 1 || qc.Pending != 0 || qc.Running != 0 {
			t.Fatalf("counts = %+v", qc)
		}
	})
}

func TestSettings(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		if err := s.PatchSettings(ctx, map[string]json.RawMessage{"a": json.RawMessage(`{"x":1}`), "b": json.RawMessage(`"s"`)}); err != nil {
			t.Fatal(err)
		}
		if err := s.PatchSettings(ctx, map[string]json.RawMessage{"a": json.RawMessage(`2`), "b": json.RawMessage(`null`)}); err != nil {
			t.Fatal(err)
		}
		got, err := s.GetSettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || string(got["a"]) != "2" {
			t.Fatalf("settings = %s", got)
		}
	})
}
