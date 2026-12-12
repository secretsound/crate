package configio

import (
	"context"
	"encoding/json"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	s, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "crate.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestExportImportRoundTrip(t *testing.T) {
	ctx := context.Background()
	src := openStore(t)

	parent, err := src.CreateTag(ctx, "Tax", "#ef4444", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src.CreateTag(ctx, "Federal", "#b91c1c", &parent.ID); err != nil {
		t.Fatal(err)
	}
	fin, err := src.CreateFolder(ctx, "Finance", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src.CreateFolder(ctx, "Taxes", &fin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := src.CreateEntity(ctx, store.Correspondents, "Northwind Bank"); err != nil {
		t.Fatal(err)
	}
	kind, err := src.CreateEntity(ctx, store.DocumentTypes, "Invoice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src.CreatePerson(ctx, &store.Person{Name: "Sam", Relationship: "child", Color: "#6366f1"}); err != nil {
		t.Fatal(err)
	}
	due, err := src.CreateFieldDefinition(ctx, &store.FieldDefinition{Name: "Due date", Type: store.FieldDate, Description: "When it must be paid"})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.SetKindFields(ctx, kind.ID, []store.KindField{{FieldID: due.ID, Required: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := src.CreateSavedView(ctx, &store.SavedView{
		Name: "Due soon", Query: "tagId=" + parent.ID + "&sort=-createdAt", ShowInSidebar: true, PinToDashboard: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := src.PatchSettings(ctx, map[string]json.RawMessage{
		"siteName":     json.RawMessage(`"Home office"`),
		"smtpPassword": json.RawMessage(`"secret"`),
		"pdfPasswords": json.RawMessage(`"sealed"`),
	}); err != nil {
		t.Fatal(err)
	}

	reg := New(src)
	doc, err := reg.Export(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Format != "crate-config" || doc.Version != FormatVersion {
		t.Fatalf("document = %+v", doc)
	}
	for _, secret := range []string{"smtpPassword", "pdfPasswords"} {
		if _, ok := decodeMap(t, doc.Sections[SectionSettings])[secret]; ok {
			t.Fatalf("exported secret %s", secret)
		}
	}
	if decodeMap(t, doc.Sections[SectionSettings])["siteName"] == nil {
		t.Fatal("siteName missing")
	}
	// A name reference, not the source id, so the file applies elsewhere.
	views := decodeViews(t, doc.Sections[SectionSavedViews])
	if len(views) != 1 || views[0].Query == "" {
		t.Fatalf("views = %+v", views)
	}
	q, err := url.ParseQuery(views[0].Query)
	if err != nil {
		t.Fatal(err)
	}
	if q.Get("tagId") != "~tag:Tax" {
		t.Fatalf("exported query = %q", views[0].Query)
	}

	dst := openStore(t)
	res, err := New(dst).Import(ctx, doc, nil, &ImportContext{})
	if err != nil {
		t.Fatal(err)
	}
	if res[SectionTags].Created != 2 || res[SectionFolders].Created != 2 || res[SectionPeople].Created != 1 || res[SectionFields].Created != 1 {
		t.Fatalf("import results = %+v", res)
	}

	tags, _ := dst.ListTags(ctx)
	byName := map[string]*store.Tag{}
	for _, tag := range tags {
		byName[tag.Name] = tag
	}
	if byName["Federal"] == nil || byName["Federal"].ParentID == nil || *byName["Federal"].ParentID != byName["Tax"].ID {
		t.Fatalf("tag parent not restored: %+v", byName["Federal"])
	}
	folders, _ := dst.ListFolders(ctx)
	foundPath := false
	for _, f := range folders {
		if f.Path == "/Finance/Taxes" || f.Path == "Finance/Taxes" {
			foundPath = true
		}
	}
	if !foundPath {
		var paths []string
		for _, f := range folders {
			paths = append(paths, f.Path)
		}
		t.Fatalf("folder paths = %v", paths)
	}
	people, _ := dst.ListPeople(ctx)
	if len(people) != 1 || people[0].Relationship != "child" {
		t.Fatalf("people = %+v", people)
	}
	field, err := dst.GetFieldDefinition(ctx, "due_date")
	if err != nil || field.Type != store.FieldDate {
		t.Fatalf("field = %+v %v", field, err)
	}
	kinds, _ := dst.ListEntities(ctx, store.DocumentTypes)
	var invoice string
	for _, k := range kinds {
		if k.Name == "Invoice" {
			invoice = k.ID
		}
	}
	kfs, err := dst.GetKindFields(ctx, invoice)
	if err != nil || len(kfs) != 1 || !kfs[0].Required || kfs[0].FieldID != field.ID {
		t.Fatalf("kind fields = %+v %v", kfs, err)
	}
	importedViews, _ := dst.ListSavedViews(ctx, "")
	if len(importedViews) != 1 {
		t.Fatalf("views = %+v", importedViews)
	}
	iq, _ := url.ParseQuery(importedViews[0].Query)
	if iq.Get("tagId") != byName["Tax"].ID || iq.Get("sort") != "-createdAt" {
		t.Fatalf("imported query = %q", importedViews[0].Query)
	}
	if !importedViews[0].ShowInSidebar || !importedViews[0].PinToDashboard {
		t.Fatalf("view flags = %+v", importedViews[0])
	}
	settings, _ := dst.GetSettings(ctx)
	if string(settings["siteName"]) != `"Home office"` {
		t.Fatalf("siteName = %s", settings["siteName"])
	}
	if _, ok := settings["smtpPassword"]; ok {
		t.Fatal("secret was imported")
	}

	// A second import merges without creating duplicates.
	again, err := New(dst).Import(ctx, doc, nil, &ImportContext{})
	if err != nil {
		t.Fatal(err)
	}
	if again[SectionTags].Created != 0 || again[SectionFields].Created != 0 || again[SectionPeople].Created != 0 {
		t.Fatalf("second import = %+v", again)
	}
	tags, _ = dst.ListTags(ctx)
	if len(tags) != 2 {
		t.Fatalf("tags after second import = %d", len(tags))
	}

	// Unknown sections are reported and do not fail the import.
	doc.Sections["nope"] = json.RawMessage(`{}`)
	res, err = New(dst).Import(ctx, doc, nil, &ImportContext{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res["nope"].Warnings) == 0 {
		t.Fatal("expected a warning for the unknown section")
	}

	// A newer format is refused.
	doc.Version = FormatVersion + 1
	if _, err := New(dst).Import(ctx, doc, nil, &ImportContext{}); err == nil {
		t.Fatal("expected newer format to be rejected")
	}
}

func decodeMap(t *testing.T, raw json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func decodeViews(t *testing.T, raw json.RawMessage) []savedViewOut {
	t.Helper()
	var v []savedViewOut
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
