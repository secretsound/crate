package ai

import (
	"sort"
	"strings"
	"unicode"

	"github.com/crate-docs/crate/internal/dedupe"
)

// Ranked is one neighbor of a document.
type Ranked struct {
	ID     string
	Score  float64
	Reason string // embedding, fingerprint, or tokens
}

// NeighborInput is the evidence available for one document.
type NeighborInput struct {
	ID        string
	Embedding []float32
	SimHash   *uint64
	TextLen   int
	Text      string
}

// DefaultNeighborK is how many neighbors the background job stores per document.
const DefaultNeighborK = 8

// RankNeighbors returns the top-k other documents. When self has an embedding,
// scores are cosine similarity against other embeddings of the same length.
// Otherwise scores are the better of SimHash similarity and token overlap.
func RankNeighbors(self NeighborInput, others []NeighborInput, k int) []Ranked {
	if k < 1 {
		k = DefaultNeighborK
	}
	var out []Ranked
	if len(self.Embedding) > 0 {
		for _, o := range others {
			if o.ID == "" || o.ID == self.ID || len(o.Embedding) != len(self.Embedding) {
				continue
			}
			score := Cosine(self.Embedding, o.Embedding)
			if score <= 0 {
				continue
			}
			out = append(out, Ranked{ID: o.ID, Score: score, Reason: "embedding"})
		}
		return topK(out, k)
	}
	selfTokens := tokenSet(self.Text)
	for _, o := range others {
		if o.ID == "" || o.ID == self.ID {
			continue
		}
		var score float64
		reason := ""
		if self.SimHash != nil && o.SimHash != nil && self.TextLen >= dedupe.MinTextLen && o.TextLen >= dedupe.MinTextLen {
			fp := fingerprintScore(dedupe.Distance(*self.SimHash, *o.SimHash))
			if fp > 0 {
				score, reason = fp, "fingerprint"
			}
		}
		if tok := tokenOverlap(selfTokens, tokenSet(o.Text)); tok > score {
			score, reason = tok, "tokens"
		}
		if score <= 0 {
			continue
		}
		out = append(out, Ranked{ID: o.ID, Score: score, Reason: reason})
	}
	return topK(out, k)
}

func topK(in []Ranked, k int) []Ranked {
	sort.Slice(in, func(i, j int) bool {
		if in[i].Score != in[j].Score {
			return in[i].Score > in[j].Score
		}
		return in[i].ID < in[j].ID
	})
	if len(in) > k {
		in = in[:k]
	}
	return in
}

// fingerprintScore maps a Hamming distance in 0..64 to a similarity in 1..0.
func fingerprintScore(dist int) float64 {
	if dist < 0 || dist > 64 {
		return 0
	}
	return 1 - float64(dist)/64
}

// TokenOverlap is the Jaccard similarity of the words in a and b.
func TokenOverlap(a, b string) float64 {
	return tokenOverlap(tokenSet(a), tokenSet(b))
}

func tokenOverlap(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for t := range a {
		if _, ok := b[t]; ok {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func tokenSet(s string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len(w) < 3 {
			continue
		}
		out[w] = struct{}{}
	}
	return out
}
