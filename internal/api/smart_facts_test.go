package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

type factsView struct {
	State       string       `json:"state"`
	Summary     string       `json:"summary"`
	Facts       []store.Fact `json:"facts"`
	CanGenerate bool         `json:"canGenerate"`
}

func TestKeyFactsAPI(t *testing.T) {
	for _, kind := range smartKinds() {
		t.Run(kind, func(t *testing.T) {
			e := newAIEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			keyFactsAPI(t, e)
		})
	}
}

func keyFactsAPI(t *testing.T, e *testEnv) {
	ctx := context.Background()

	// A fake Ollama that records the prompt and answers with facts.
	var (
		mu     sync.Mutex
		prompt string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		prompt = string(raw)
		mu.Unlock()
		reply := `{"summary":"Home policy with Acme, renews yearly.","facts":[` +
			`{"label":"Policy no.","key":"policy_number","value":"WRONG-AI-VALUE"},` +
			`{"label":"Insurer","key":null,"value":"Acme Insurance"},` +
			`{"label":"Empty","value":""}]}`
		if strings.Contains(string(raw), "suggest") {
			reply = `{}`
		}
		out, _ := json.Marshal(map[string]any{"message": map[string]string{"content": reply}})
		_, _ = w.Write(out)
	}))
	defer srv.Close()

	var field store.FieldDefinition
	e.do("POST", "/fields", map[string]string{"name": "Policy number", "type": "text"}, 201, &field)
	var kind, other store.NamedEntity
	e.do("POST", "/document-types", map[string]string{"name": "Insurance"}, 201, &kind)
	e.do("POST", "/document-types", map[string]string{"name": "Receipt"}, 201, &other)

	mk := func(title, text string) *store.Document {
		d := &store.Document{Title: title, OriginalFilename: title + ".pdf", MimeType: "application/pdf", Size: 1,
			Checksum: store.NewID(), OriginalKey: "originals/" + store.NewID(), Status: store.StatusReady}
		if err := e.store.CreateDocument(ctx, d); err != nil {
			t.Fatal(err)
		}
		if err := e.store.SaveProcessingResult(ctx, d.ID, store.ProcessingResult{Content: text}); err != nil {
			t.Fatal(err)
		}
		return d
	}
	doc := mk("Home insurance", "Acme Insurance policy POL-123 covers the home at 1 Main St.")
	e.do("PATCH", "/documents/"+doc.ID, map[string]any{"documentTypeId": kind.ID, "fields": map[string]any{"policy_number": "POL-123"}}, 200, nil)

	// Extraction schema: empty by default, validated, round-trips.
	var ex store.KindExtraction
	e.do("GET", "/document-types/"+kind.ID+"/extraction", nil, 200, &ex)
	if len(ex.Fields) != 0 || ex.Prompt != "" {
		t.Fatalf("default schema = %+v", ex)
	}
	e.do("GET", "/document-types/nope/extraction", nil, 404, nil)
	tooMany := make([]store.ExtractionField, store.MaxExtractionFields+1)
	for i := range tooMany {
		tooMany[i] = store.ExtractionField{Label: "f" + strings.Repeat("x", i+1)}
	}
	e.do("PUT", "/document-types/"+kind.ID+"/extraction", map[string]any{"fields": tooMany}, 400, nil)
	e.do("PUT", "/document-types/"+kind.ID+"/extraction", map[string]any{
		"fields": []store.ExtractionField{{Key: "policy_number", Label: "Policy no."}, {Label: "Insurer", Hint: "the company"}, {Label: ""}},
		"prompt": " Focus on coverage. ",
	}, 200, &ex)
	if len(ex.Fields) != 2 || ex.Prompt != "Focus on coverage." {
		t.Fatalf("saved schema = %+v", ex)
	}

	// AI off: field facts still show, with the disabled state.
	var v factsView
	e.do("GET", "/documents/"+doc.ID+"/facts", nil, 200, &v)
	if v.State != "disabled" || v.CanGenerate || len(v.Facts) != 1 || v.Facts[0].Label != "Policy no." || v.Facts[0].Value != "POL-123" {
		t.Fatalf("AI off facts = %+v", v)
	}
	e.do("POST", "/documents/"+doc.ID+"/facts/regenerate", nil, 409, nil)

	e.do("PUT", "/ai/settings", map[string]any{"enabled": true, "language": map[string]any{"provider": "ollama", "baseUrl": srv.URL, "model": "m"}}, 200, nil)
	e.do("GET", "/documents/"+doc.ID+"/facts", nil, 200, &v)
	if v.State != "empty" || !v.CanGenerate {
		t.Fatalf("empty = %+v", v)
	}

	e.do("POST", "/documents/"+doc.ID+"/facts/regenerate", nil, 200, &v)
	if v.State != "ready" || v.Summary != "Home policy with Acme, renews yearly." {
		t.Fatalf("regenerated = %+v", v)
	}
	mu.Lock()
	p := prompt
	mu.Unlock()
	for _, want := range []string{"Insurer", "the company", "Focus on coverage.", "POL-123 covers the home", "Kind: Insurance"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt is missing %q:\n%s", want, p)
		}
	}
	// The stored custom field wins over the model's guess; empty facts are dropped.
	got := map[string]string{}
	for _, f := range v.Facts {
		got[f.Label] = f.Value
	}
	if len(v.Facts) != 2 || got["Policy no."] != "POL-123" || got["Insurer"] != "Acme Insurance" {
		t.Fatalf("facts = %+v", v.Facts)
	}
	// A second read is served from storage.
	var again factsView
	e.do("GET", "/documents/"+doc.ID+"/facts", nil, 200, &again)
	if again.State != "ready" || again.Summary != v.Summary {
		t.Fatalf("stored = %+v", again)
	}

	// Excluded documents are never summarized and hide a stored summary.
	e.do("PATCH", "/documents/"+doc.ID, map[string]any{"excludeFromAi": true}, 200, nil)
	e.do("POST", "/documents/"+doc.ID+"/facts/regenerate", nil, 400, nil)
	e.do("GET", "/documents/"+doc.ID+"/facts", nil, 200, &v)
	if v.State != "excluded" || v.Summary != "" || v.CanGenerate {
		t.Fatalf("excluded = %+v", v)
	}

	// No text yet.
	empty := mk("Scan", "  ")
	e.do("POST", "/documents/"+empty.ID+"/facts/regenerate", nil, 409, nil)
	e.do("GET", "/documents/missing/facts", nil, 404, nil)

	// Clearing the schema removes it.
	e.do("PUT", "/document-types/"+kind.ID+"/extraction", map[string]any{"fields": []any{}, "prompt": ""}, 200, &ex)
	if _, err := e.store.GetKindExtraction(ctx, kind.ID); err != store.ErrNotFound {
		t.Fatalf("schema should be gone, err = %v", err)
	}
}
