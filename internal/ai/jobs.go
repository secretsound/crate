package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/store"
)

type jobPayload struct {
	DocumentID string `json:"documentId"`
}

func docID(job *store.Job) (string, error) {
	var p jobPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil || p.DocumentID == "" {
		return "", jobs.Permanent(fmt.Errorf("bad payload"))
	}
	return p.DocumentID, nil
}

func classify(err error) error {
	var he *HTTPError
	if errors.As(err, &he) && he.Status >= 400 && he.Status < 500 && he.Status != 429 {
		return jobs.Permanent(err)
	}
	return err
}

func (s *Service) handleSuggest(ctx context.Context, job *store.Job) error {
	id, err := docID(job)
	if err != nil {
		return err
	}
	doc, err := s.eligible(ctx, id)
	if err != nil || doc == nil {
		return err
	}
	if err := s.runSuggest(ctx, doc); err != nil {
		return classify(err)
	}
	if s.broker != nil {
		s.broker.Document("updated", doc.ID)
	}
	return nil
}

func (s *Service) handleEmbed(ctx context.Context, job *store.Job) error {
	id, err := docID(job)
	if err != nil {
		return err
	}
	doc, err := s.eligible(ctx, id)
	if err != nil || doc == nil {
		return err
	}
	if err := s.runEmbed(ctx, doc); err != nil {
		if errors.Is(err, ErrNoEmbeddings) || errors.Is(err, ErrDisabled) {
			return nil
		}
		return classify(err)
	}
	s.enqueue(ctx, JobNeighbors, doc.ID)
	if cfg, err := s.LoadConfig(ctx); err == nil && cfg.matchingActive() {
		s.enqueue(ctx, JobMatch, doc.ID)
	}
	return nil
}

func (s *Service) handleNeighbors(ctx context.Context, job *store.Job) error {
	id, err := docID(job)
	if err != nil {
		return err
	}
	return s.computeNeighbors(ctx, id)
}

// eligible returns the document when suggestions and embeddings should run.
// A nil document and nil error means the job should succeed without work.
func (s *Service) eligible(ctx context.Context, id string) (*store.Document, error) {
	doc, err := s.st.GetDocument(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if doc.DeletedAt != nil || s.st.ExcludedFromAI(ctx, doc) {
		return nil, nil
	}
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, nil
	}
	return doc, nil
}
