package api

import (
	"context"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

func TestVersionTextAPI(t *testing.T) {
	for _, kind := range smartKinds() {
		t.Run(kind, func(t *testing.T) {
			e := newTestEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			versionTextAPI(t, e)
		})
	}
}

func versionTextAPI(t *testing.T, e *testEnv) {
	ctx := context.Background()
	d := &store.Document{Title: "Contract", OriginalFilename: "c.pdf", MimeType: "application/pdf", Size: 1,
		Checksum: store.NewID(), OriginalKey: "originals/" + store.NewID(), Status: store.StatusReady}
	if err := e.store.CreateDocument(ctx, d); err != nil {
		t.Fatal(err)
	}
	save := func(text string) {
		t.Helper()
		if err := e.store.SaveProcessingResult(ctx, d.ID, store.ProcessingResult{Content: text}); err != nil {
			t.Fatal(err)
		}
	}
	addVersion := func(reason string) {
		t.Helper()
		cur, err := e.store.GetDocument(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.store.AddVersion(ctx, cur, "versions/"+store.NewID(), "application/pdf", 1, nil, reason, nil); err != nil {
			t.Fatal(err)
		}
	}
	base := "/documents/" + d.ID + "/versions/"

	// A document without edits: version 1 is current and live.
	save("Rent is 1000 euros.")
	if _, err := e.store.EnsureOriginalVersion(ctx, d); err != nil {
		t.Fatal(err)
	}
	var v versionTextResponse
	e.do("GET", base+"1/text", nil, 200, &v)
	if !v.Available || v.Text != "Rent is 1000 euros." || v.Version != 1 {
		t.Fatalf("v1 = %+v", v)
	}

	// Each new version saves the text it replaces; the new one is processed after.
	addVersion("page edit")
	save("Rent is 1200 euros.")
	addVersion("page edit")
	save("Rent is 1200 euros per month.")

	for n, want := range map[int]string{1: "Rent is 1000 euros.", 2: "Rent is 1200 euros.", 3: "Rent is 1200 euros per month."} {
		e.do("GET", base+itoa(n)+"/text", nil, 200, &v)
		if !v.Available || v.Text != want {
			t.Fatalf("v%d = %+v, want %q", n, v, want)
		}
	}
	// Reprocessing the current version must not touch the saved older texts.
	save("Rent is 1250 euros per month.")
	e.do("GET", base+"2/text", nil, 200, &v)
	if v.Text != "Rent is 1200 euros." {
		t.Fatalf("v2 changed: %+v", v)
	}
	e.do("GET", base+"3/text", nil, 200, &v)
	if v.Text != "Rent is 1250 euros per month." {
		t.Fatalf("v3 = %+v", v)
	}

	// A version replaced before snapshots existed has no text.
	if _, err := e.store.AddVersion(ctx, mustDoc(t, e, d.ID), "versions/x", "application/pdf", 1, nil, "x", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Exec(ctx, `DELETE FROM document_version_texts WHERE document_id = ? AND version = 3`, d.ID); err != nil {
		t.Fatal(err)
	}
	e.do("GET", base+"3/text", nil, 200, &v)
	if v.Available || v.Text != "" {
		t.Fatalf("missing snapshot = %+v", v)
	}

	e.do("GET", base+"9/text", nil, 404, nil)
	e.do("GET", base+"0/text", nil, 400, nil)
	e.do("GET", "/documents/missing/versions/1/text", nil, 404, nil)
}

func mustDoc(t *testing.T, e *testEnv, id string) *store.Document {
	t.Helper()
	d, err := e.store.GetDocument(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func itoa(n int) string { return string(rune('0' + n)) }
