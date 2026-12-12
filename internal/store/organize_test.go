package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/search"
)

func TestFieldFiltersAndOrganization(t *testing.T) {
	prev := today
	today = func() time.Time { return time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { today = prev })

	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		due, err := s.CreateFieldDefinition(ctx, &FieldDefinition{Name: "Due date", Type: FieldDate})
		if err != nil {
			t.Fatal(err)
		}
		if due.Key != "due_date" {
			t.Fatalf("key = %q", due.Key)
		}
		amount, err := s.CreateFieldDefinition(ctx, &FieldDefinition{Name: "Amount", Key: "amount", Type: FieldNumber})
		if err != nil {
			t.Fatal(err)
		}
		kind, err := s.CreateEntity(ctx, DocumentTypes, "Invoice")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetKindFields(ctx, kind.ID, []KindField{{FieldID: due.ID, Required: true}}); err != nil {
			t.Fatal(err)
		}

		soon := mustDoc(t, s, "Soon", func(d *Document) { d.DocumentTypeID = &kind.ID })
		later := mustDoc(t, s, "Later", func(d *Document) { d.DocumentTypeID = &kind.ID })
		past := mustDoc(t, s, "Past", nil)
		mustDoc(t, s, "Bare", func(d *Document) { d.DocumentTypeID = &kind.ID })
		low := mustDoc(t, s, "Low", nil)
		high := mustDoc(t, s, "High", nil)

		set := func(id, key string, v any) {
			t.Helper()
			if err := s.SetDocumentFieldValue(ctx, id, key, v); err != nil {
				t.Fatal(err)
			}
		}
		set(soon.ID, "due_date", "2026-12-20")
		set(later.ID, "due_date", "2027-03-01")
		set(past.ID, "due_date", "2026-12-01")
		set(low.ID, "amount", 10)
		set(high.ID, "amount", 200)

		got, err := s.GetDocumentFieldValues(ctx, soon.ID)
		if err != nil || got["due_date"] != "2026-12-20" {
			t.Fatalf("field lookup = %#v %v", got, err)
		}
		byID, err := s.GetDocumentFieldValuesByID(ctx, high.ID)
		if err != nil || byID[amount.ID] != float64(200) {
			t.Fatalf("lookup by id = %#v %v", byID, err)
		}

		ids := func(f DocumentFilter) []string {
			t.Helper()
			f.Limit = 50
			docs, _, _, err := s.ListDocuments(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			out := make([]string, len(docs))
			for i, d := range docs {
				out[i] = d.Title
			}
			return out
		}
		has := func(list []string, title string) bool {
			for _, s := range list {
				if s == title {
					return true
				}
			}
			return false
		}
		only := func(f DocumentFilter, want ...string) {
			t.Helper()
			got := ids(f)
			if len(got) != len(want) {
				t.Fatalf("filter %+v = %v, want %v", f.Org.Fields, got, want)
			}
			for _, title := range want {
				if !has(got, title) {
					t.Fatalf("filter = %v, missing %s", got, title)
				}
			}
		}

		date := func(op, value string) DocumentFilter {
			return DocumentFilter{Org: OrgFilter{Fields: []FieldFilter{{Field: "due_date", Op: op, Value: value}}}}
		}
		only(date("lte", "+30d"), "Soon", "Past")
		only(date("within", "30"), "Soon")
		only(date("within", "-20"), "Past")
		only(date("eq", "today"))
		only(date("gte", "today"), "Soon", "Later")
		only(date("empty", ""), "Bare", "Low", "High")
		only(DocumentFilter{Org: OrgFilter{Fields: []FieldFilter{{Field: "amount", Op: "gte", Value: "100"}}}}, "High")

		sorted := ids(DocumentFilter{
			Sort: "field.amount",
			Org:  OrgFilter{Fields: []FieldFilter{{Field: "amount", Op: "gte", Value: "0"}}},
		})
		if len(sorted) != 2 || sorted[0] != "Low" || sorted[1] != "High" {
			t.Fatalf("amount sort = %v", sorted)
		}
		if _, _, _, err := s.ListDocuments(ctx, DocumentFilter{Sort: "field.nope"}); err == nil {
			t.Fatal("expected unknown sort field to fail")
		}

		missing := ids(DocumentFilter{Org: OrgFilter{MissingFields: true}})
		if !has(missing, "Bare") || has(missing, "Soon") {
			t.Fatalf("missing required = %v", missing)
		}
		loaded, _, _, err := s.ListDocuments(ctx, DocumentFilter{Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range loaded {
			if d.Title == "Bare" && (len(d.MissingFields) != 1 || d.MissingFields[0] != due.ID) {
				t.Fatalf("bare missing = %#v", d.MissingFields)
			}
		}

		// People, relations, superseded hiding.
		person, err := s.CreatePerson(ctx, &Person{Name: "Sam", Relationship: "child"})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.UpdateDocument(ctx, soon.ID, DocumentPatch{Org: OrgPatch{PersonIDs: Optional[[]string]{Set: true, Value: &[]string{person.ID}}, NeedsReview: Optional[bool]{Set: true, Value: ptr(true)}}}); err != nil {
			t.Fatal(err)
		}
		reviewed := ids(DocumentFilter{Org: OrgFilter{NeedsReview: ptr(true), EntityIDs: []string{person.ID}}})
		if len(reviewed) != 1 || reviewed[0] != "Soon" {
			t.Fatalf("person+review = %v", reviewed)
		}

		newer := mustDoc(t, s, "Newer policy", nil)
		if _, err := s.CreateRelation(ctx, newer.ID, soon.ID, "supersedes", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateRelation(ctx, soon.ID, later.ID, "pays", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateRelation(ctx, soon.ID, later.ID, "pays", nil); !errors.Is(err, ErrConflict) {
			t.Fatalf("dup relation err = %v", err)
		}
		rels, err := s.ListRelations(ctx, soon.ID)
		if err != nil || len(rels) != 2 {
			t.Fatalf("relations = %+v %v", rels, err)
		}
		hidden := ids(DocumentFilter{Org: OrgFilter{HideSuperseded: true}})
		if has(hidden, "Soon") {
			t.Fatalf("superseded doc still listed: %v", hidden)
		}
		var flagged *Document
		for _, d := range loaded {
			if d.ID == soon.ID {
				flagged = d
			}
		}
		// reload after the relation
		again, err := s.GetDocument(ctx, soon.ID)
		if err != nil || again.SupersededBy == nil || *again.SupersededBy != newer.ID {
			t.Fatalf("supersededBy = %#v %v", again, err)
		}
		_ = flagged

		// Saved views.
		view, err := s.CreateSavedView(ctx, &SavedView{Name: "Due soon", Query: "field=due_date:lte:+30d", ShowInSidebar: true, PinToDashboard: true})
		if err != nil {
			t.Fatal(err)
		}
		views, err := s.ListSavedViews(ctx, "")
		if err != nil || len(views) != 1 || views[0].ID != view.ID {
			t.Fatalf("views = %+v %v", views, err)
		}
		q := "field=due_date:lte:+7d"
		if _, err := s.UpdateSavedView(ctx, view.ID, "", SavedViewPatch{Query: &q, ShowInSidebar: ptr(false)}); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteSavedView(ctx, view.ID, ""); err != nil {
			t.Fatal(err)
		}

		// Versions.
		if created, err := s.EnsureOriginalVersion(ctx, soon); err != nil || !created {
			t.Fatalf("original version created=%v %v", created, err)
		}
		if created, err := s.EnsureOriginalVersion(ctx, soon); err != nil || created {
			t.Fatalf("second ensure created=%v %v", created, err)
		}
		if _, err := s.AddVersion(ctx, soon, "originals/soon-v2", "application/pdf", 20, ptr(2), "pages edited", nil); err != nil {
			t.Fatal(err)
		}
		vs, err := s.ListVersions(ctx, soon.ID)
		if err != nil || len(vs) != 2 || !vs[0].Current || vs[0].Version != 2 || vs[1].Current {
			t.Fatalf("versions = %+v %v", vs, err)
		}

		// Jobs: priority, retry, delete.
		lowJob, err := s.EnqueueJob(ctx, "process_document", &low.ID, []byte(`{"documentId":"x"}`), 3)
		if err != nil {
			t.Fatal(err)
		}
		highJob, err := s.EnqueueJob(ctx, "process_document", &high.ID, []byte(`{}`), 3)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetJobPriority(ctx, lowJob.ID, 1); err != nil {
			t.Fatal(err)
		}
		if err := s.SetJobPriority(ctx, highJob.ID, 10); err != nil {
			t.Fatal(err)
		}
		if err := s.SetJobPriority(ctx, highJob.ID, 1000); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("priority err = %v", err)
		}
		claimed, err := s.ClaimJob(ctx)
		if err != nil || claimed == nil || claimed.ID != highJob.ID {
			t.Fatalf("claimed = %+v %v", claimed, err)
		}
		if err := s.DeleteJob(ctx, claimed.ID); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("delete running = %v", err)
		}
		if err := s.FailJob(ctx, claimed.ID, "ocr failed"); err != nil {
			t.Fatal(err)
		}
		if err := s.RetryJobNow(ctx, claimed.ID); err != nil {
			t.Fatal(err)
		}
		againJob, err := s.GetJob(ctx, claimed.ID)
		if err != nil || againJob.Status != JobPending || againJob.Attempts != 0 || againJob.Priority != 10 {
			t.Fatalf("retried = %+v %v", againJob, err)
		}
		if err := s.DeleteJob(ctx, lowJob.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.GetJob(ctx, lowJob.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("deleted job err = %v", err)
		}
		listed, n, err := s.ListJobs(ctx, JobFilter{Status: "pending"})
		if err != nil || n != 1 || len(listed) != 1 || listed[0].ID != highJob.ID {
			t.Fatalf("jobs = %+v n=%d %v", listed, n, err)
		}
	})
}

func TestResolveDate(t *testing.T) {
	base := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	cases := map[string]string{
		"today": "2026-12-11", "+30d": "2027-01-10", "-2w": "2026-11-27", "+1m": "2027-01-11", "2026-01-02": "2026-01-02",
	}
	for in, want := range cases {
		got, ok := ResolveDate(in, base)
		if !ok || got != want {
			t.Fatalf("ResolveDate(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	if _, ok := ResolveDate("nope", base); ok {
		t.Fatal("expected invalid date")
	}
}

func TestEntitiesTypesAndMultiSelect(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		ada, err := s.CreatePerson(ctx, &Entity{Name: "Ada"})
		if err != nil {
			t.Fatal(err)
		}
		if ada.Type != "person" {
			t.Fatalf("default type = %q", ada.Type)
		}
		cat, err := s.CreatePerson(ctx, &Entity{Name: "Miso", Type: "pet"})
		if err != nil {
			t.Fatal(err)
		}
		car, err := s.CreatePerson(ctx, &Entity{Name: "Golf", Type: "Vehicle"})
		if err != nil || car.Type != "vehicle" {
			t.Fatalf("vehicle = %+v %v", car, err)
		}
		if _, err := s.CreatePerson(ctx, &Entity{Name: "Boat", Type: "yacht"}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("bad type err = %v", err)
		}
		home := "property"
		if upd, err := s.UpdatePerson(ctx, car.ID, PersonPatch{Type: &home}); err != nil || upd.Type != "property" {
			t.Fatalf("update type = %+v %v", upd, err)
		}

		vet := mustDoc(t, s, "Vet bill", nil)
		other := mustDoc(t, s, "Other", nil)
		setEntities := func(id string, ids ...string) {
			t.Helper()
			if err := s.UpdateDocument(ctx, id, DocumentPatch{Org: OrgPatch{PersonIDs: Optional[[]string]{Set: true, Value: &ids}}}); err != nil {
				t.Fatal(err)
			}
		}
		setEntities(vet.ID, ada.ID, cat.ID, car.ID)
		got, err := s.GetDocument(ctx, vet.ID)
		if err != nil || len(got.EntityIDs) != 3 || len(got.PersonIDs) != 3 {
			t.Fatalf("entities = %v / %v %v", got.EntityIDs, got.PersonIDs, err)
		}
		// PATCH replaces the whole set.
		setEntities(vet.ID, cat.ID)
		got, _ = s.GetDocument(ctx, vet.ID)
		if len(got.EntityIDs) != 1 || got.EntityIDs[0] != cat.ID {
			t.Fatalf("replaced entities = %v", got.EntityIDs)
		}
		setEntities(other.ID, ada.ID, cat.ID)

		list := func(ids ...string) int {
			t.Helper()
			_, _, total, err := s.ListDocuments(ctx, DocumentFilter{Org: OrgFilter{EntityIDs: ids}})
			if err != nil {
				t.Fatal(err)
			}
			return total
		}
		if n := list(cat.ID); n != 2 {
			t.Fatalf("cat docs = %d", n)
		}
		if n := list(cat.ID, ada.ID); n != 1 {
			t.Fatalf("cat+ada docs = %d", n)
		}

		if _, err := s.BulkUpdate(ctx, BulkAction{IDs: []string{vet.ID, other.ID}, Action: "addEntities", EntityIDs: []string{car.ID}}); err != nil {
			t.Fatal(err)
		}
		if n := list(car.ID); n != 2 {
			t.Fatalf("bulk add = %d", n)
		}
		if _, err := s.BulkUpdate(ctx, BulkAction{IDs: []string{vet.ID}, Action: "removeEntities", EntityIDs: []string{car.ID, cat.ID}}); err != nil {
			t.Fatal(err)
		}
		got, _ = s.GetDocument(ctx, vet.ID)
		if len(got.EntityIDs) != 0 {
			t.Fatalf("bulk remove left %v", got.EntityIDs)
		}

		hits, _, err := s.Search.Search(ctx, SearchParams{Query: search.Parse("entity:miso"), Limit: 10})
		if err != nil || len(hits) != 1 || hits[0].Document.ID != other.ID {
			t.Fatalf("entity search = %+v %v", hits, err)
		}
	})
}

func TestListDocumentsDateRange(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		dated := func(title, date string, created time.Time) {
			t.Helper()
			d := mustDoc(t, s, title, func(d *Document) {
				if date != "" {
					d.DocumentDate = &date
				}
			})
			if _, err := s.r.exec(ctx, `UPDATE documents SET created_at = ? WHERE id = ?`, s.ts(created), d.ID); err != nil {
				t.Fatal(err)
			}
		}
		dated("Jan bill", "2025-01-15", time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC))
		dated("Mar bill", "2025-03-31", time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC))
		dated("Undated", "", time.Date(2025, 2, 10, 23, 30, 0, 0, time.UTC))
		titles := func(from, to string) []string {
			t.Helper()
			docs, _, total, err := s.ListDocuments(ctx, DocumentFilter{DateFrom: from, DateTo: to, Sort: "title"})
			if err != nil {
				t.Fatal(err)
			}
			out := []string{}
			for _, d := range docs {
				out = append(out, d.Title)
			}
			if total != len(out) {
				t.Fatalf("total %d != %d", total, len(out))
			}
			return out
		}
		check := func(got []string, want ...string) {
			t.Helper()
			if len(got) != len(want) {
				t.Fatalf("got %v, want %v", got, want)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("got %v, want %v", got, want)
				}
			}
		}
		check(titles("2025-01-15", "2025-03-31"), "Jan bill", "Mar bill", "Undated")
		check(titles("2025-02-01", ""), "Mar bill", "Undated")
		check(titles("", "2025-02-10"), "Jan bill", "Undated")
		check(titles("2025-02-11", "2025-03-30"))
	})
}
