package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/docops"
	"github.com/crate-docs/crate/internal/store"
)

func TestPIIAPI(t *testing.T) {
	for _, kind := range smartKinds() {
		t.Run(kind, func(t *testing.T) {
			e := newTestEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			piiAPI(t, e)
		})
	}
}

func piiAPI(t *testing.T, e *testEnv) {
	ctx := context.Background()
	d := &store.Document{Title: "Application", OriginalFilename: "a.txt", MimeType: "text/plain", Size: 1,
		Checksum: store.NewID(), OriginalKey: "originals/" + store.NewID(), Status: store.StatusReady}
	if err := e.store.CreateDocument(ctx, d); err != nil {
		t.Fatal(err)
	}
	text := "Applicant jane@example.com, SSN 123-45-6789, card 4111 1111 1111 1111, nothing else 2024-01-15."
	if err := e.store.SaveProcessingResult(ctx, d.ID, store.ProcessingResult{Content: text}); err != nil {
		t.Fatal(err)
	}

	var rep docops.PIIReport
	e.do("GET", "/documents/"+d.ID+"/pii", nil, 200, &rep)
	if rep.Mode != "text" || len(rep.Findings) != 3 {
		t.Fatalf("report = %+v", rep)
	}
	got := map[string]string{}
	for _, f := range rep.Findings {
		got[f.Kind] = f.Preview
		if f.Page != 0 || len(f.Boxes) != 0 {
			t.Errorf("text-only findings have no position: %+v", f)
		}
	}
	if got["card"] != "•••• 1111" || got["ssn"] != "•••-••-6789" || got["email"] != "j•••@example.com" {
		t.Fatalf("previews = %v", got)
	}
	// Raw values never leave the server.
	var rawJSON json.RawMessage
	e.do("GET", "/documents/"+d.ID+"/pii", nil, 200, &rawJSON)
	raw := string(rawJSON)
	for _, secret := range []string{"4111 1111", "123-45", "jane@"} {
		if strings.Contains(raw, secret) {
			t.Errorf("response leaks %q: %s", secret, raw)
		}
	}

	// The test server has no document tools, so redaction is unavailable.
	e.do("POST", "/documents/"+d.ID+"/redact", map[string]any{"confirm": true,
		"regions": []map[string]any{{"page": 1, "x": 0.1, "y": 0.1, "w": 0.2, "h": 0.05}}}, 503, nil)
	e.do("GET", "/documents/nope/pii", nil, 404, nil)
}
