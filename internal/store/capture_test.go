package store

import (
	"context"
	"errors"
	"testing"

	"github.com/crate-docs/crate/internal/search"
)

func TestLocationsPaperAndASN(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		kind, err := s.CreateEntity(ctx, DocumentTypes, "Deed")
		if err != nil {
			t.Fatal(err)
		}
		a := mustDoc(t, s, "Mortgage", func(d *Document) { d.Location = "Box 3"; d.DocumentTypeID = &kind.ID })
		b := mustDoc(t, s, "Receipt", nil)
		c := mustDoc(t, s, "Lease", nil)

		// Setting a location registers it in the managed list.
		locs, err := s.ListLocations(ctx, "")
		if err != nil || len(locs) != 1 || locs[0].Name != "Box 3" || locs[0].DocumentCount != 1 {
			t.Fatalf("locations = %+v %v", locs, err)
		}
		loc := "box 3 > Taxes"
		if err := s.UpdateDocument(ctx, b.ID, DocumentPatch{Org: OrgPatch{Location: Optional[string]{Set: true, Value: &loc}}}); err != nil {
			t.Fatal(err)
		}
		got, _ := s.GetDocument(ctx, b.ID)
		if got.Location != "box 3 > Taxes" {
			t.Fatalf("location = %q", got.Location)
		}
		if locs, _ = s.ListLocations(ctx, "tax"); len(locs) != 1 {
			t.Fatalf("autocomplete = %+v", locs)
		}

		list := func(f OrgFilter) []string {
			t.Helper()
			docs, _, _, err := s.ListDocuments(ctx, DocumentFilter{Limit: 50, Org: f})
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, d := range docs {
				ids = append(ids, d.Title)
			}
			return ids
		}
		// A parent location includes its children.
		if ids := list(OrgFilter{Location: "BOX 3"}); len(ids) != 2 {
			t.Fatalf("location filter = %v", ids)
		}
		if ids := list(OrgFilter{Location: "Box 3 > Taxes"}); len(ids) != 1 || ids[0] != "Receipt" {
			t.Fatalf("child location filter = %v", ids)
		}

		// Bulk set and clear.
		bulk := "Attic"
		if n, err := s.BulkUpdate(ctx, BulkAction{IDs: []string{a.ID, c.ID}, Action: "setLocation", Location: &bulk}); err != nil || n != 2 {
			t.Fatalf("bulk setLocation = %d %v", n, err)
		}
		if ids := list(OrgFilter{Location: "Attic"}); len(ids) != 2 {
			t.Fatalf("after bulk = %v", ids)
		}
		if _, err := s.BulkUpdate(ctx, BulkAction{IDs: []string{c.ID}, Action: "setLocation"}); err != nil {
			t.Fatal(err)
		}
		if ids := list(OrgFilter{Location: "Attic"}); len(ids) != 1 {
			t.Fatalf("after clear = %v", ids)
		}

		// Rename cascades to documents.
		var attic *Location
		locs, _ = s.ListLocations(ctx, "attic")
		attic = locs[0]
		if _, err := s.RenameLocation(ctx, attic.ID, "Loft"); err != nil {
			t.Fatal(err)
		}
		if ids := list(OrgFilter{Location: "Loft"}); len(ids) != 1 || ids[0] != "Mortgage" {
			t.Fatalf("after rename = %v", ids)
		}

		// Paper status: the Kind default applies until the document overrides it.
		if _, err := s.Exec(ctx, `INSERT INTO retention_policies (id, document_type_id, paper_default, created_at, updated_at) VALUES (?, ?, 'keep_original', ?, ?)`,
			NewID(), kind.ID, s.TS(now()), s.TS(now())); err != nil {
			t.Fatal(err)
		}
		got, _ = s.GetDocument(ctx, a.ID)
		if got.Paper != PaperKeepOriginal || got.PaperStatus != "" {
			t.Fatalf("effective paper = %q own = %q", got.Paper, got.PaperStatus)
		}
		if ids := list(OrgFilter{PaperStatus: PaperKeepOriginal}); len(ids) != 1 {
			t.Fatalf("paper filter = %v", ids)
		}
		if ids := list(OrgFilter{PaperStatus: PaperUnknown}); len(ids) != 2 {
			t.Fatalf("unknown filter = %v", ids)
		}
		shred := PaperShredOK
		if err := s.UpdateDocument(ctx, a.ID, DocumentPatch{Org: OrgPatch{PaperStatus: Optional[string]{Set: true, Value: &shred}}}); err != nil {
			t.Fatal(err)
		}
		got, _ = s.GetDocument(ctx, a.ID)
		if got.Paper != PaperShredOK {
			t.Fatalf("override paper = %q", got.Paper)
		}
		bad := "nope"
		if err := s.UpdateDocument(ctx, a.ID, DocumentPatch{Org: OrgPatch{PaperStatus: Optional[string]{Set: true, Value: &bad}}}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("bad paper err = %v", err)
		}

		// Search syntax.
		q := search.Parse(`location:"Box 3 > Taxes" paper:shred`)
		if q.Location != "Box 3 > Taxes" || q.Paper != PaperShredOK {
			t.Fatalf("parsed = %+v", q)
		}
		hits, total, err := s.Search.Search(ctx, SearchParams{Query: q, Limit: 10})
		if err != nil || total != 0 || len(hits) != 0 {
			t.Fatalf("search = %v %d %v", hits, total, err)
		}
		hits, _, err = s.Search.Search(ctx, SearchParams{Query: search.Parse(`location:loft`), Limit: 10})
		if err != nil || len(hits) != 1 {
			t.Fatalf("location search = %v %v", hits, err)
		}

		// ASN helpers.
		next, err := s.NextFreeASN(ctx)
		if err != nil || next != 1 {
			t.Fatalf("next asn = %d %v", next, err)
		}
		n, err := s.AssignNextASN(ctx, a.ID)
		if err != nil || n != 1 {
			t.Fatalf("assign = %d %v", n, err)
		}
		if again, _ := s.AssignNextASN(ctx, a.ID); again != 1 {
			t.Fatalf("assign keeps existing, got %d", again)
		}
		if n, _ = s.AssignNextASN(ctx, b.ID); n != 2 {
			t.Fatalf("second asn = %d", n)
		}
		free, err := s.FreeASNs(ctx, 1, 3)
		if err != nil || len(free) != 3 || free[0] != 3 || free[2] != 5 {
			t.Fatalf("free asns = %v %v", free, err)
		}
		d, err := s.DocumentByASN(ctx, 2)
		if err != nil || d.ID != b.ID {
			t.Fatalf("by asn = %v %v", d, err)
		}
		if _, err := s.DocumentByASN(ctx, 99); !errors.Is(err, ErrNotFound) {
			t.Fatalf("missing asn err = %v", err)
		}
	})
}
