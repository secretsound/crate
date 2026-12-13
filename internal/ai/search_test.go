package ai

import (
	"math"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

func TestSemanticSearchReportsScoreAndPage(t *testing.T) {
	e := newMatchEnv(t, nil)
	invoice := e.doc("Electric bill", "ignored by the chunk")
	other := e.doc("Vet note", "also ignored")
	page := 3
	storeChunk := func(doc *store.Document, text string, page *int) {
		t.Helper()
		vecs, err := e.emb.Embed(e.ctx, "fake-1", []string{text})
		if err != nil || len(vecs) != 1 {
			t.Fatalf("embed %v %v", vecs, err)
		}
		err = e.st.ReplaceChunks(e.ctx, doc.ID, []store.ChunkRow{{
			Page: page, Content: text, Embedding: Encode(vecs[0]), Literal: Literal(vecs[0]),
			Dims: len(vecs[0]), Model: "fake-1",
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	storeChunk(invoice, "acme tax invoice", &page)
	one := 1
	storeChunk(other, "dog bark", &one)

	hits, total, err := e.svc.Search(e.ctx, "acme", "semantic", "", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(hits) != 1 {
		t.Fatalf("hits %d total %d", len(hits), total)
	}
	h := hits[0]
	if h.Document == nil || h.Document.ID != invoice.ID {
		t.Fatalf("doc %+v", h.Document)
	}
	// "acme" against "acme tax" is 1/sqrt(2).
	if math.Abs(h.Score-1/math.Sqrt(2)) > 1e-4 {
		t.Fatalf("score %v", h.Score)
	}
	if h.Page == nil || *h.Page != 3 || h.Excerpt != "acme tax invoice" {
		t.Fatalf("page %v excerpt %q", h.Page, h.Excerpt)
	}

	none, n, err := e.svc.Search(e.ctx, "nothing related", "semantic", "", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 || len(none) != 0 {
		t.Fatalf("orthogonal query returned %d", len(none))
	}
}
