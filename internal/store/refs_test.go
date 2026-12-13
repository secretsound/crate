package store

import (
	"context"
	"errors"
	"testing"
)

func TestResolveFiling(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		taxes, err := s.CreateFolder(ctx, "Taxes", nil)
		if err != nil {
			t.Fatal(err)
		}
		year, err := s.CreateFolder(ctx, "2025", &taxes.ID)
		if err != nil {
			t.Fatal(err)
		}
		home, err := s.CreateFolder(ctx, "Home", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateFolder(ctx, "2025", &home.ID); err != nil {
			t.Fatal(err)
		}
		tag, err := s.CreateTag(ctx, "Tax", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		kind, err := s.CreateEntity(ctx, DocumentTypes, "Receipt")
		if err != nil {
			t.Fatal(err)
		}
		from, err := s.CreateEntity(ctx, Correspondents, "ACME")
		if err != nil {
			t.Fatal(err)
		}
		nova, err := s.CreatePerson(ctx, &Person{Name: "Nova"})
		if err != nil {
			t.Fatal(err)
		}

		got, err := s.ResolveFiling(ctx, FilingRefs{
			Folder: "taxes/2025", Correspondent: "acme", DocumentType: kind.ID,
			Tags: []string{"TAX"}, Entities: []string{nova.ID, "nova"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.FolderID == nil || *got.FolderID != year.ID || got.CorrespondentID == nil || *got.CorrespondentID != from.ID ||
			got.DocumentTypeID == nil || *got.DocumentTypeID != kind.ID || len(got.TagIDs) != 1 || got.TagIDs[0] != tag.ID ||
			len(got.EntityIDs) != 1 || got.EntityIDs[0] != nova.ID {
			t.Fatalf("filing = %+v", got)
		}
		if _, err := s.ResolveFolderID(ctx, "2025"); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("ambiguous folder err = %v", err)
		}
		if _, err := s.ResolvePersonID(ctx, "Nope"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("missing entity err = %v", err)
		}
	})
}
