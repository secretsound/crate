package api

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

func TestOrganizeAPI(t *testing.T) {
	kinds := []string{"sqlite"}
	if os.Getenv("CRATE_TEST_POSTGRES_URL") != "" {
		kinds = append(kinds, "postgres")
	}
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			e := newTestEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			organizeAPI(t, e)
		})
	}
}

func organizeAPI(t *testing.T, e *testEnv) {
	t.Helper()
	ctx := context.Background()

	var field store.FieldDefinition
	e.do("POST", "/fields", map[string]string{"name": "Due date", "type": "date"}, 201, &field)
	if field.Key != "due_date" || field.ID == "" {
		t.Fatalf("field = %+v", field)
	}
	var person store.Person
	e.do("POST", "/people", map[string]string{"name": "Sam", "relationship": "child"}, 201, &person)

	soon := &store.Document{
		Title: "Soon", OriginalFilename: "soon.pdf", MimeType: "application/pdf",
		Size: 12, Checksum: store.NewID(), OriginalKey: "originals/soon", Status: store.StatusReady,
	}
	later := &store.Document{
		Title: "Later", OriginalFilename: "later.pdf", MimeType: "application/pdf",
		Size: 12, Checksum: store.NewID(), OriginalKey: "originals/later", Status: store.StatusReady,
	}
	if err := e.store.CreateDocument(ctx, soon); err != nil {
		t.Fatal(err)
	}
	if err := e.store.CreateDocument(ctx, later); err != nil {
		t.Fatal(err)
	}

	e.do("PATCH", "/documents/"+soon.ID, map[string]any{
		"needsReview": true,
		"personIds":   []string{person.ID},
		"fields":      map[string]any{"due_date": "2026-12-20"},
	}, 200, nil)
	e.do("PATCH", "/documents/"+later.ID, map[string]any{
		"fields": map[string]any{"due_date": "2027-06-01"},
	}, 200, nil)

	var got store.Document
	e.do("GET", "/documents/"+soon.ID, nil, 200, &got)
	if !got.NeedsReview || len(got.PersonIDs) != 1 || got.PersonIDs[0] != person.ID {
		t.Fatalf("patched doc = %+v", got)
	}
	if got.Fields["due_date"] != "2026-12-20" && got.Fields[field.ID] != "2026-12-20" {
		t.Fatalf("fields = %#v", got.Fields)
	}

	var listed docList
	e.do("GET", "/documents?field=due_date:lte:2026-12-31&needsReview=true", nil, 200, &listed)
	if listed.Total != 1 || listed.Items[0].ID != soon.ID {
		t.Fatalf("filtered = %+v total %d", titles(listed.Items), listed.Total)
	}

	// Entities: /entities with types, /people as an alias, multi-select.
	var cat, car store.Entity
	e.do("POST", "/entities", map[string]string{"name": "Miso", "type": "pet"}, 201, &cat)
	e.do("POST", "/people", map[string]string{"name": "Golf", "type": "vehicle"}, 201, &car)
	e.do("POST", "/entities", map[string]string{"name": "Boat", "type": "yacht"}, 400, nil)
	e.do("POST", "/entities", map[string]string{"name": "miso"}, 409, nil)
	var updated store.Entity
	e.do("PATCH", "/entities/"+car.ID, map[string]string{"type": "property"}, 200, &updated)
	if cat.Type != "pet" || updated.Type != "property" {
		t.Fatalf("types = %q %q", cat.Type, updated.Type)
	}
	e.do("PATCH", "/documents/"+later.ID, map[string]any{"entityIds": []string{cat.ID, car.ID, person.ID}}, 200, &got)
	if len(got.EntityIDs) != 3 || len(got.PersonIDs) != 3 {
		t.Fatalf("entityIds = %v personIds = %v", got.EntityIDs, got.PersonIDs)
	}
	e.do("PATCH", "/documents/"+later.ID, map[string]any{"entityIds": []string{cat.ID}}, 200, &got)
	if len(got.EntityIDs) != 1 || got.EntityIDs[0] != cat.ID {
		t.Fatalf("replaced entityIds = %v", got.EntityIDs)
	}
	e.do("POST", "/documents/bulk", map[string]any{"ids": []string{soon.ID, later.ID}, "action": "addEntities", "entityIds": []string{car.ID}}, 200, nil)
	for q, want := range map[string]int{
		"entity=" + car.ID:                          2,
		"entity=" + car.ID + "," + cat.ID:           1,
		"entity=" + car.ID + "&entity=" + person.ID: 1,
		"person=" + cat.ID:                          1,
		"entity=golf":                               2,
		"entity=MISO":                               1,
	} {
		e.do("GET", "/documents?"+q, nil, 200, &listed)
		if listed.Total != want {
			t.Fatalf("%s: total %d, want %d", q, listed.Total, want)
		}
	}
	var missing errResp
	e.do("GET", "/documents?entity=Nope", nil, 400, &missing)
	if missing.Error.Code != "invalid_reference" {
		t.Fatalf("unknown entity: %+v", missing)
	}

	var taxes, home store.Folder
	e.do("POST", "/folders", map[string]any{"name": "Taxes"}, 201, &taxes)
	e.do("POST", "/folders", map[string]any{"name": "2025", "parentId": taxes.ID}, 201, &taxes)
	e.do("POST", "/folders", map[string]any{"name": "Home"}, 201, &home)
	e.do("POST", "/folders", map[string]any{"name": "2025", "parentId": home.ID}, 201, nil)
	var taxTag store.Tag
	e.do("POST", "/tags", map[string]string{"name": "Tax"}, 201, &taxTag)
	var acme, receiptKind store.NamedEntity
	e.do("POST", "/correspondents", map[string]string{"name": "ACME"}, 201, &acme)
	e.do("POST", "/document-types", map[string]string{"name": "Receipt"}, 201, &receiptKind)
	var before docList
	e.do("GET", "/documents?limit=1", nil, 200, &before)
	e.do("POST", "/documents", newUpload(map[string][]byte{"nope.txt": []byte("not filed")}, map[string]string{"entities": "Nobody"}), 400, nil)
	e.do("POST", "/documents", newUpload(map[string][]byte{"ambig.txt": []byte("two folders")}, map[string]string{"folder": "2025"}), 400, nil)
	var after docList
	e.do("GET", "/documents?limit=1", nil, 200, &after)
	if after.Total != before.Total {
		t.Fatalf("rejected upload changed total %d -> %d", before.Total, after.Total)
	}
	yearID := taxes.ID
	var filed struct {
		Items []store.Document `json:"items"`
	}
	e.do("POST", "/documents", newUpload(map[string][]byte{"bill.txt": []byte("electric bill for golf")}, map[string]string{
		"title": "Electric bill", "folder": "Taxes/2025", "tags": "tax", "entities": "Golf,Miso",
		"correspondent": "acme", "documentType": "receipt", "documentDate": "2026-01-15",
		"notes": "filed on the way in", "location": "Box 3",
	}), 201, &filed)
	if len(filed.Items) != 1 {
		t.Fatalf("filed %d", len(filed.Items))
	}
	doc := filed.Items[0]
	if doc.Title != "Electric bill" || doc.FolderID == nil || *doc.FolderID != yearID ||
		doc.CorrespondentID == nil || *doc.CorrespondentID != acme.ID ||
		doc.DocumentTypeID == nil || *doc.DocumentTypeID != receiptKind.ID ||
		doc.DocumentDate == nil || *doc.DocumentDate != "2026-01-15" ||
		doc.Notes != "filed on the way in" || doc.Location != "Box 3" ||
		len(doc.TagIDs) != 1 || doc.TagIDs[0] != taxTag.ID || len(doc.EntityIDs) != 2 {
		t.Fatalf("upload metadata = %+v", doc)
	}
	e.do("PATCH", "/documents/"+doc.ID, map[string]any{"entityIds": []string{"sam"}, "folderId": "Home"}, 200, &got)
	if got.FolderID == nil || *got.FolderID != home.ID || len(got.EntityIDs) != 1 || got.EntityIDs[0] != person.ID {
		t.Fatalf("patched by name = folder %v entities %v", got.FolderID, got.EntityIDs)
	}
	var ents struct {
		Items []store.Entity `json:"items"`
	}
	e.do("GET", "/entities", nil, 200, &ents)
	var alias struct {
		Items []store.Entity `json:"items"`
	}
	e.do("GET", "/people", nil, 200, &alias)
	if len(ents.Items) != 3 || len(alias.Items) != 3 {
		t.Fatalf("entities = %d, people alias = %d", len(ents.Items), len(alias.Items))
	}
	for _, en := range ents.Items {
		if en.ID == car.ID && en.DocumentCount != 2 {
			t.Fatalf("car count = %d", en.DocumentCount)
		}
	}
	e.do("DELETE", "/people/"+car.ID, nil, 204, nil)
	e.do("DELETE", "/entities/"+car.ID, nil, 404, nil)

	e.do("PATCH", "/documents/"+doc.ID, map[string]any{"entityIds": []string{}}, 200, &got)
	e.do("PATCH", "/documents/"+doc.ID, map[string]any{"toEntityId": person.ID}, 200, &got)
	if got.ToEntityID == nil || *got.ToEntityID != person.ID {
		t.Fatalf("to = %v, want %s", got.ToEntityID, person.ID)
	}
	linked := false
	for _, id := range got.EntityIDs {
		if id == person.ID {
			linked = true
		}
	}
	if !linked {
		t.Fatalf("addressee not on the document: %v", got.EntityIDs)
	}
	e.do("GET", "/documents?to="+person.ID+"&limit=100", nil, 200, &listed)
	seen := false
	for _, d := range listed.Items {
		if d.ID == doc.ID {
			seen = true
		}
	}
	if !seen {
		t.Fatalf("to filter missed %s", doc.ID)
	}
	e.do("PATCH", "/documents/"+doc.ID, map[string]any{"toEntityId": nil}, 200, &got)
	if got.ToEntityID != nil {
		t.Fatalf("cleared to = %v", got.ToEntityID)
	}
	e.do("PATCH", "/documents/"+doc.ID, map[string]any{"toEntityId": "nope"}, 400, nil)

	// Date range: document date, else upload day.
	soonDate := "2025-03-01"
	if err := e.store.UpdateDocument(ctx, soon.ID, store.DocumentPatch{DocumentDate: store.Optional[string]{Set: true, Value: &soonDate}}); err != nil {
		t.Fatal(err)
	}
	e.do("GET", "/documents?dateFrom=2025-02-01&dateTo=2025-03-01", nil, 200, &listed)
	if listed.Total != 1 || listed.Items[0].ID != soon.ID {
		t.Fatalf("date range = %v", titles(listed.Items))
	}
	e.do("GET", "/documents?dateFrom="+time.Now().UTC().Format("2006-01-02"), nil, 200, &listed)
	if listed.Total != 1 || listed.Items[0].ID != later.ID {
		t.Fatalf("from today = %v", titles(listed.Items))
	}
	e.do("GET", "/documents?dateTo=2025-13-01", nil, 400, nil)

	var rel struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}
	e.do("POST", "/documents/"+later.ID+"/relations", map[string]string{
		"documentId": soon.ID, "type": "supersedes",
	}, 201, &rel)
	if rel.ID == "" || rel.Type != "supersedes" {
		t.Fatalf("relation = %+v", rel)
	}
	e.do("GET", "/documents/"+soon.ID, nil, 200, &got)
	if got.SupersededBy == nil || *got.SupersededBy != later.ID {
		t.Fatalf("supersededBy = %v", got.SupersededBy)
	}
	e.do("GET", "/documents?hideSuperseded=true", nil, 200, &listed)
	for _, d := range listed.Items {
		if d.ID == soon.ID {
			t.Fatal("superseded document still listed")
		}
	}

	var view store.SavedView
	e.do("POST", "/saved-views", map[string]any{
		"name": "Due soon", "query": "field=due_date:lte:2026-12-31", "showInSidebar": true, "pinToDashboard": true,
	}, 201, &view)
	if !view.PinToDashboard || !view.ShowInSidebar {
		t.Fatalf("view = %+v", view)
	}
	var views struct {
		Items []store.SavedView `json:"items"`
	}
	e.do("GET", "/saved-views?counts=true", nil, 200, &views)
	if len(views.Items) != 1 || views.Items[0].Count == nil || *views.Items[0].Count != 1 {
		t.Fatalf("views = %+v", views.Items)
	}
	e.do("PATCH", "/saved-views/"+view.ID, map[string]any{"pinToDashboard": false}, 200, &view)
	if view.PinToDashboard {
		t.Fatal("pin not cleared")
	}

	jobID := store.NewID()
	ts := e.store.TS(time.Now().UTC())
	if _, err := e.store.Exec(ctx, `INSERT INTO jobs (id, type, payload, status, document_id, attempts, max_attempts, run_at, last_error, created_at, updated_at, priority)
		VALUES (?, 'organize_test', '{}', 'failed', ?, 3, 3, ?, 'ocr failed', ?, ?, 0)`, jobID, soon.ID, ts, ts, ts); err != nil {
		t.Fatal(err)
	}
	var jobs struct {
		Items []store.JobInfo `json:"items"`
		Total int             `json:"total"`
	}
	e.do("GET", "/jobs?status=failed", nil, 200, &jobs)
	if jobs.Total < 1 || jobs.Items[0].LastError == nil || *jobs.Items[0].LastError != "ocr failed" {
		t.Fatalf("jobs = %+v", jobs)
	}
	e.do("PATCH", "/jobs/"+jobID, map[string]int{"priority": 8}, 200, nil)
	var retried store.JobInfo
	e.do("POST", "/jobs/"+jobID+"/retry", map[string]any{}, 200, &retried)
	if retried.Priority != 8 {
		t.Fatalf("retried job = %+v", retried)
	}

	if err := e.store.PatchSettings(ctx, map[string]json.RawMessage{
		"pdfPasswords": json.RawMessage(`"super-secret-password"`),
		"libraryName":  json.RawMessage(`"Home"`),
	}); err != nil {
		t.Fatal(err)
	}
	var exported struct {
		Format   string                     `json:"format"`
		Version  int                        `json:"version"`
		Sections map[string]json.RawMessage `json:"sections"`
	}
	e.do("GET", "/settings/export", nil, 200, &exported)
	if exported.Version != 1 || exported.Sections["fields"] == nil || exported.Sections["people"] == nil || exported.Sections["savedViews"] == nil {
		t.Fatalf("export sections = %v", keysOf(exported.Sections))
	}
	if bytes.Contains(exported.Sections["settings"], []byte("super-secret-password")) {
		t.Fatalf("settings export leaked a password: %s", exported.Sections["settings"])
	}
	var imported struct {
		Results map[string]struct {
			Created int `json:"created"`
		} `json:"results"`
	}
	e.do("POST", "/settings/import", exported, 200, &imported)
	if _, ok := imported.Results["fields"]; !ok {
		t.Fatalf("import results = %#v", imported.Results)
	}
	var fields struct {
		Items []store.FieldDefinition `json:"items"`
	}
	e.do("GET", "/fields", nil, 200, &fields)
	if len(fields.Items) != 1 || fields.Items[0].Key != "due_date" {
		t.Fatalf("fields after import = %+v", fields.Items)
	}

	e.do("DELETE", "/saved-views/"+view.ID, nil, 204, nil)
	e.do("DELETE", "/documents/"+later.ID+"/relations/"+rel.ID, nil, 204, nil)
}

func titles(docs []store.Document) []string {
	out := make([]string, len(docs))
	for i, d := range docs {
		out[i] = d.Title
	}
	return out
}

func keysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
