package ai

import "testing"

func u64(n uint64) *uint64 { return &n }

func TestRankNeighbors(t *testing.T) {
	self := NeighborInput{ID: "self", Embedding: []float32{1, 0}, Text: "cat dog policy"}
	others := []NeighborInput{
		{ID: "b", Embedding: []float32{1, 0}, Text: "unrelated words here"},
		{ID: "a", Embedding: []float32{1, 0}, Text: "also unrelated words"},
		{ID: "far", Embedding: []float32{0, 1}, Text: "cat dog policy number extra"},
	}
	got := RankNeighbors(self, others, 8)
	if len(got) != 2 {
		t.Fatalf("embedding path returned %v", got)
	}
	if got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("tie break by id: %v", got)
	}
	if got[0].Reason != "embedding" {
		t.Fatalf("reason %s", got[0].Reason)
	}
	for _, r := range got {
		if r.ID == "far" {
			t.Fatal("orthogonal neighbor kept")
		}
	}

	fpSelf := NeighborInput{ID: "self", SimHash: u64(0), TextLen: 200, Text: "cat dog"}
	fpOthers := []NeighborInput{
		{ID: "near", SimHash: u64(0), TextLen: 200, Text: "zzzz"},
		{ID: "mid", SimHash: u64(0xffff), TextLen: 200, Text: "zzzz"},
	}
	// Distance 0 -> 1. A non-zero hash should score lower.
	ranked := RankNeighbors(fpSelf, fpOthers, 2)
	if len(ranked) == 0 || ranked[0].ID != "near" || ranked[0].Reason != "fingerprint" {
		t.Fatalf("fingerprint order %v", ranked)
	}
	if fingerprintScore(0) != 1 || fingerprintScore(64) != 0 || fingerprintScore(16) != 0.75 {
		t.Fatalf("scores %v %v %v", fingerprintScore(0), fingerprintScore(64), fingerprintScore(16))
	}
	if TokenOverlap("cat dog", "dog bird") != 1.0/3 {
		t.Fatalf("jaccard %v", TokenOverlap("cat dog", "dog bird"))
	}
}

func TestLocalURL(t *testing.T) {
	ok := []string{
		"http://127.0.0.1:11434",
		"http://localhost:11434/v1",
		"https://archive.local/v1",
		"http://10.1.2.3:8080",
		"http://192.168.1.9",
		"http://[::1]:11434",
	}
	for _, u := range ok {
		if !IsLocalURL(u) {
			t.Errorf("want local %s", u)
		}
	}
	bad := []string{
		"https://api.openai.com/v1",
		"https://api.anthropic.com",
		"http://example.com",
		"ftp://127.0.0.1",
		"",
	}
	for _, u := range bad {
		if IsLocalURL(u) {
			t.Errorf("want remote %s", u)
		}
	}
}
