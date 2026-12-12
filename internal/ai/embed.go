package ai

import (
	"context"
	"fmt"

	"github.com/crate-docs/crate/internal/store"
)

func (s *Service) runEmbed(ctx context.Context, doc *store.Document) error {
	p, model, err := s.embedder(ctx)
	if err != nil {
		return err
	}
	pages, err := s.st.ListPages(ctx, doc.ID, true)
	if err != nil {
		return err
	}
	text, err := s.st.GetDocumentContent(ctx, doc.ID)
	if err != nil {
		return err
	}
	pageTexts := make([]PageText, len(pages))
	for i, pg := range pages {
		pageTexts[i] = PageText{Number: pg.Number, Content: pg.Content}
	}
	pieces := ChunkDocument(pageTexts, text)
	if len(pieces) == 0 {
		defer s.means.clear()
		return s.st.ReplaceChunks(ctx, doc.ID, nil)
	}
	texts := make([]string, len(pieces))
	for i, piece := range pieces {
		texts[i] = piece.Text
	}
	var vecs [][]float32
	const batch = 16
	for i := 0; i < len(texts); i += batch {
		end := min(i+batch, len(texts))
		part, err := p.Embed(ctx, model, texts[i:end])
		if err != nil {
			return err
		}
		vecs = append(vecs, part...)
	}
	if len(vecs) != len(pieces) {
		return fmt.Errorf("embedding model returned %d vectors for %d chunks", len(vecs), len(pieces))
	}
	rows := make([]store.ChunkRow, 0, len(pieces))
	for i, piece := range pieces {
		if len(vecs[i]) == 0 {
			continue
		}
		rows = append(rows, store.ChunkRow{
			Page:      piece.Page,
			Content:   piece.Text,
			Embedding: Encode(vecs[i]),
			Literal:   Literal(vecs[i]),
			Dims:      len(vecs[i]),
			Model:     model,
		})
	}
	err = s.st.ReplaceChunks(ctx, doc.ID, rows)
	s.means.clear()
	return err
}
