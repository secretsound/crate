package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

func TestTranslationsAPI(t *testing.T) {
	for _, kind := range smartKinds() {
		t.Run(kind, func(t *testing.T) {
			e := newAIEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			translationsAPI(t, e)
		})
	}
}

func translationsAPI(t *testing.T, e *testEnv) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, _ := json.Marshal(map[string]any{"message": map[string]string{"content": "The landlord charges 1200 euros."}})
		_, _ = w.Write(out)
	}))
	defer srv.Close()

	d := &store.Document{Title: "Mietvertrag", OriginalFilename: "m.pdf", MimeType: "application/pdf", Size: 1,
		Checksum: store.NewID(), OriginalKey: "originals/" + store.NewID(), Status: store.StatusReady}
	if err := e.store.CreateDocument(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := e.store.SaveProcessingResult(ctx, d.ID, store.ProcessingResult{Content: "Die Miete beträgt 1200 Euro."}); err != nil {
		t.Fatal(err)
	}
	base := "/documents/" + d.ID + "/translations"

	var list translationsResponse
	e.do("GET", base, nil, 200, &list)
	if list.State != "disabled" || len(list.Translations) != 0 {
		t.Fatalf("AI off = %+v", list)
	}
	e.do("POST", base, map[string]string{"language": "en"}, 409, nil)

	e.do("PUT", "/ai/settings", map[string]any{"enabled": true, "language": map[string]any{"provider": "ollama", "baseUrl": srv.URL, "model": "m"}}, 200, nil)
	e.do("GET", base, nil, 200, &list)
	if list.State != "available" {
		t.Fatalf("available = %+v", list)
	}
	e.do("POST", base, map[string]string{"language": "nope!"}, 400, nil)
	e.do("GET", "/documents/missing/translations", nil, 404, nil)

	var found struct {
		Total int `json:"total"`
	}
	e.do("GET", "/search?q=landlord", nil, 200, &found)
	if found.Total != 0 {
		t.Fatalf("nothing is translated yet: %+v", found)
	}
	var tr store.Translation
	e.do("POST", base, map[string]string{"language": "EN"}, 202, &tr)
	if tr.Language != "en" {
		t.Fatalf("started = %+v", tr)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		e.do("GET", base+"/en", nil, 200, &tr)
		if tr.Status == store.TranslationReady || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if tr.Status != store.TranslationReady || tr.Content != "The landlord charges 1200 euros." || tr.Progress != 100 {
		t.Fatalf("translation = %+v", tr)
	}
	e.do("GET", base, nil, 200, &list)
	if len(list.Translations) != 1 || list.Translations[0].Content != "" {
		t.Fatalf("list omits text: %+v", list)
	}

	// The translated words find the document.
	e.do("GET", "/search?q=landlord", nil, 200, &found)
	if found.Total != 1 {
		t.Fatalf("search by translation: %+v", found)
	}

	e.do("GET", base+"/fr", nil, 404, nil)
	e.do("DELETE", base+"/en", nil, 204, nil)
	e.do("DELETE", base+"/en", nil, 404, nil)
	e.do("GET", "/search?q=landlord", nil, 200, &found)
	if found.Total != 0 {
		t.Fatalf("deleted layer still searchable: %+v", found)
	}

	// Excluded documents are never sent to the model.
	e.do("PATCH", "/documents/"+d.ID, map[string]any{"excludeFromAi": true}, 200, nil)
	e.do("POST", base, map[string]string{"language": "en"}, 400, nil)
	e.do("GET", base, nil, 200, &list)
	if list.State != "excluded" {
		t.Fatalf("excluded = %+v", list)
	}
}
