package ai

import (
	"context"

	"github.com/crate-docs/crate/internal/store"
)

func (s *Service) computeNeighbors(ctx context.Context, docID string) error {
	doc, err := s.st.GetDocument(ctx, docID)
	if err != nil {
		if err == store.ErrNotFound {
			return nil
		}
		return err
	}
	if doc.DeletedAt != nil || doc.ExcludeFromAI {
		return s.st.ReplaceNeighbors(ctx, docID, nil)
	}
	k := DefaultNeighborK
	if cfg, err := s.LoadConfig(ctx); err == nil && cfg.NeighborK > 0 {
		k = cfg.NeighborK
	}
	self, others, err := s.neighborInputs(ctx, docID)
	if err != nil {
		return err
	}
	ranked := RankNeighbors(self, others, k)
	edges := make([]store.NeighborEdge, len(ranked))
	for i, r := range ranked {
		edges[i] = store.NeighborEdge{OtherID: r.ID, Score: r.Score, Reason: r.Reason}
	}
	return s.st.ReplaceNeighbors(ctx, docID, edges)
}

func (s *Service) neighborInputs(ctx context.Context, docID string) (NeighborInput, []NeighborInput, error) {
	chunks, err := s.st.AllChunks(ctx)
	if err != nil {
		return NeighborInput{}, nil, err
	}
	means := meanVectors(chunks)
	if vec, ok := means[docID]; ok && len(vec) > 0 {
		self := NeighborInput{ID: docID, Embedding: vec}
		others := make([]NeighborInput, 0, len(means))
		for id, v := range means {
			if id == docID {
				continue
			}
			others = append(others, NeighborInput{ID: id, Embedding: v})
		}
		return self, others, nil
	}
	fp, ok, err := s.st.AIFingerprintOf(ctx, docID)
	if err != nil {
		return NeighborInput{}, nil, err
	}
	text, err := s.st.GetDocumentContent(ctx, docID)
	if err != nil {
		return NeighborInput{}, nil, err
	}
	self := NeighborInput{ID: docID, Text: clip(text, 8000)}
	if ok {
		self.SimHash = fp.SimHash
		self.TextLen = fp.TextLen
	}
	fps, err := s.st.ListAIFingerprints(ctx, docID)
	if err != nil {
		return NeighborInput{}, nil, err
	}
	var ids []string
	byID := map[string]store.AIFingerprint{}
	if len(fps) > 0 {
		for _, f := range fps {
			byID[f.DocumentID] = f
			ids = append(ids, f.DocumentID)
		}
		if len(ids) > 80 {
			ids = ids[:80]
		}
	}
	samples := map[string]string{}
	if len(ids) > 0 {
		samples, err = s.st.TextSamples(ctx, ids, 4000)
	} else {
		samples, err = s.st.RecentTextSamples(ctx, docID, 200, 4000)
	}
	if err != nil {
		return NeighborInput{}, nil, err
	}
	others := make([]NeighborInput, 0, len(samples))
	for id, sample := range samples {
		in := NeighborInput{ID: id, Text: sample}
		if f, ok := byID[id]; ok {
			in.SimHash = f.SimHash
			in.TextLen = f.TextLen
		}
		others = append(others, in)
	}
	return self, others, nil
}

func meanVectors(chunks []store.ChunkRow) map[string][]float32 {
	type acc struct {
		sum  []float64
		n    int
		dims int
	}
	by := map[string]*acc{}
	for _, c := range chunks {
		vec, err := Decode(c.Embedding)
		if err != nil || len(vec) == 0 {
			continue
		}
		a := by[c.DocumentID]
		if a == nil {
			a = &acc{sum: make([]float64, len(vec)), dims: len(vec)}
			by[c.DocumentID] = a
		}
		if a.dims != len(vec) {
			continue
		}
		for i, x := range vec {
			a.sum[i] += float64(x)
		}
		a.n++
	}
	out := map[string][]float32{}
	for id, a := range by {
		if a.n == 0 {
			continue
		}
		v := make([]float32, a.dims)
		for i, x := range a.sum {
			v[i] = float32(x / float64(a.n))
		}
		out[id] = v
	}
	return out
}
