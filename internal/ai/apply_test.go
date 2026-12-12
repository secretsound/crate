package ai

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "crate.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	backend := st.VectorBackend(ctx)
	if backend != "blob" && backend != "sqlite-vec" {
		t.Fatalf("vector backend %q", backend)
	}
	return st
}

func TestApplySuggestions(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	box, err := secrets.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(st, box, nil)
	if _, err := st.CreateFieldDefinition(ctx, &store.FieldDefinition{Name: "Amount", Key: "amount", Type: store.FieldNumber}); err != nil {
		t.Fatal(err)
	}
	doc := &store.Document{
		Title: "scan", OriginalFilename: "scan.pdf", MimeType: "application/pdf",
		Checksum: "c1", Status: store.StatusReady, OriginalKey: "k1",
	}
	if err := st.CreateDocument(ctx, doc); err != nil {
		t.Fatal(err)
	}
	raw := func(v any) json.RawMessage {
		b, _ := json.Marshal(v)
		return b
	}
	err = st.ReplacePendingSuggestions(ctx, doc.ID, []store.Suggestion{
		{Field: "title", Value: raw("Tax bill"), Label: "Tax bill"},
		{Field: "documentDate", Value: raw("2024-05-01"), Label: "2024-05-01"},
		{Field: "correspondent", Value: raw("Acme"), Label: "Acme"},
		{Field: "tags", Value: raw([]string{"Bills", "Tax"}), Label: "Bills, Tax"},
		{Field: "field:amount", Value: raw(12.5), Label: "12.5"},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Apply(ctx, doc.ID, []string{"title", "documentDate", "correspondent", "tags", "field:amount"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) > 0 {
		t.Fatalf("errors %#v", res.Errors)
	}
	if len(res.Applied) != 5 {
		t.Fatalf("applied %v", res.Applied)
	}
	got, err := st.GetDocument(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Tax bill" || got.DocumentDate == nil || *got.DocumentDate != "2024-05-01" {
		t.Fatalf("doc title %q date %v", got.Title, got.DocumentDate)
	}
	if got.CorrespondentID == nil {
		t.Fatal("missing correspondent")
	}
	ent, err := st.EntityByName(ctx, store.Correspondents, "Acme")
	if err != nil || ent.ID != *got.CorrespondentID {
		t.Fatalf("correspondent %v %v", ent, err)
	}
	if len(got.TagIDs) != 2 {
		t.Fatalf("tags %v", got.TagIDs)
	}
	fields, err := st.GetDocumentFieldValues(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fields["amount"] != 12.5 {
		t.Fatalf("amount %#v", fields["amount"])
	}
	pending, err := st.ListSuggestions(ctx, doc.ID, "pending")
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending %v %v", pending, err)
	}
}
