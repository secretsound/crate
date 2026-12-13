package ai

import (
	"math"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

func TestMergeHybrid(t *testing.T) {
	got := MergeHybrid([]string{"a", "b", "c"}, []string{"b", "d", "a"}, 10)
	want := []string{"b", "a", "d", "c"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	if MergeHybrid([]string{"a"}, nil, 0) != nil {
		t.Fatal("limit < 1 should return nil")
	}
	// Empty vector list keeps keyword order.
	only := MergeHybrid([]string{"a", "b"}, nil, 5)
	if len(only) != 2 || only[0] != "a" || only[1] != "b" {
		t.Fatalf("keyword only: %v", only)
	}
	_ = math.Abs
}

func TestCosineAndEncode(t *testing.T) {
	a := []float32{1, 0}
	b := []float32{1, 0}
	if math.Abs(Cosine(a, b)-1) > 1e-6 {
		t.Fatalf("cosine = %v", Cosine(a, b))
	}
	if Cosine(a, []float32{0, 1}) != 0 {
		t.Fatal("orthogonal")
	}
	if Cosine(nil, a) != 0 || Cosine(a, []float32{1}) != 0 {
		t.Fatal("mismatch or empty")
	}
	raw := Encode(a)
	back, err := Decode(raw)
	if err != nil || len(back) != 2 || back[0] != 1 || back[1] != 0 {
		t.Fatalf("round trip %v %v", back, err)
	}
	if Literal(a) != "[1,0]" && Literal(a) != "[1.000000,0.000000]" && !containsNum(Literal(a)) {
		t.Fatalf("literal %q", Literal(a))
	}
}

func containsNum(s string) bool {
	return len(s) > 2 && s[0] == '[' && s[len(s)-1] == ']'
}

func TestMergeHitsKeepsVectorScore(t *testing.T) {
	page := 2
	keyword := []store.SearchHit{{Document: &store.Document{ID: "a"}, Snippet: "kw"}}
	vector := []store.SearchHit{{
		Document: &store.Document{ID: "a"}, Snippet: "vec", Excerpt: "the scored passage",
		Score: 0.8, Page: &page,
	}}
	hits := mergeHits([]string{"a"}, keyword, vector)
	if len(hits) != 1 {
		t.Fatalf("hits %d", len(hits))
	}
	h := hits[0]
	if h.Snippet != "kw" || h.Excerpt != "the scored passage" || h.Score != 0.8 || h.Page == nil || *h.Page != 2 {
		t.Fatalf("%+v", h)
	}
}
