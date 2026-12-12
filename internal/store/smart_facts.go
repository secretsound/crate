package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Fact is one label/value pair on a document's key facts card.
type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
	// Key is the custom field key when the fact mirrors a field; AI-only
	// facts leave it empty.
	Key string `json:"key,omitempty"`
}

// DocumentSummary is the stored TL;DR and extracted facts for a document.
type DocumentSummary struct {
	DocumentID string    `json:"documentId"`
	Summary    string    `json:"summary"`
	Facts      []Fact    `json:"facts"`
	Model      string    `json:"model"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// GetDocumentSummary returns the stored summary or ErrNotFound.
func (s *Store) GetDocumentSummary(ctx context.Context, docID string) (*DocumentSummary, error) {
	var (
		out      DocumentSummary
		facts    string
		ct, upat nullTime
	)
	err := s.r.queryRow(ctx, `SELECT document_id, summary, facts, model, created_at, updated_at FROM document_summaries WHERE document_id = ?`, docID).
		Scan(&out.DocumentID, &out.Summary, &facts, &out.Model, &ct, &upat)
	if err != nil {
		return nil, mapErr(err)
	}
	_ = json.Unmarshal([]byte(facts), &out.Facts)
	if out.Facts == nil {
		out.Facts = []Fact{}
	}
	out.CreatedAt, out.UpdatedAt = ct.Time, upat.Time
	return &out, nil
}

// SaveDocumentSummary inserts or replaces a document's summary.
func (s *Store) SaveDocumentSummary(ctx context.Context, docID, summary string, facts []Fact, model string) error {
	if facts == nil {
		facts = []Fact{}
	}
	raw, _ := json.Marshal(facts)
	t := s.ts(now())
	_, err := s.r.exec(ctx, `INSERT INTO document_summaries (document_id, summary, facts, model, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (document_id) DO UPDATE SET summary = excluded.summary, facts = excluded.facts,
			model = excluded.model, updated_at = excluded.updated_at`, docID, summary, string(raw), model, t, t)
	return mapErr(err)
}

// DeleteDocumentSummary removes a stored summary (used when AI data is forgotten).
func (s *Store) DeleteDocumentSummary(ctx context.Context, docID string) error {
	_, err := s.r.exec(ctx, `DELETE FROM document_summaries WHERE document_id = ?`, docID)
	return mapErr(err)
}

// ExtractionField is one entry of a Kind's key-facts schema. Key may name a
// custom field (its stored value is shown and the model is asked to fill it)
// or be free text used only as a label for a model-extracted fact.
type ExtractionField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Hint  string `json:"hint"`
}

// KindExtraction is the editable extraction schema for one Kind.
type KindExtraction struct {
	KindID    string            `json:"kindId"`
	Fields    []ExtractionField `json:"fields"`
	Prompt    string            `json:"prompt"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

// Limits for a Kind extraction schema.
const (
	MaxExtractionFields = 20
	MaxExtractionPrompt = 2000
	maxExtractionLabel  = 80
	maxExtractionHint   = 300
)

// Normalize trims and validates an extraction schema in place.
func (k *KindExtraction) Normalize() error {
	k.Prompt = strings.TrimSpace(k.Prompt)
	if len(k.Prompt) > MaxExtractionPrompt {
		return errors.New("prompt is too long")
	}
	if len(k.Fields) > MaxExtractionFields {
		return errors.New("too many fields")
	}
	seen := map[string]bool{}
	out := make([]ExtractionField, 0, len(k.Fields))
	for _, f := range k.Fields {
		f.Key = strings.TrimSpace(f.Key)
		f.Label = strings.TrimSpace(f.Label)
		f.Hint = strings.TrimSpace(f.Hint)
		if f.Label == "" && f.Key == "" {
			continue
		}
		if f.Label == "" {
			f.Label = f.Key
		}
		if len(f.Label) > maxExtractionLabel || len(f.Hint) > maxExtractionHint || len(f.Key) > maxExtractionLabel {
			return errors.New("field label or hint is too long")
		}
		id := strings.ToLower(f.Key + "\x00" + f.Label)
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, f)
	}
	k.Fields = out
	return nil
}

// GetKindExtraction returns a Kind's schema or ErrNotFound.
func (s *Store) GetKindExtraction(ctx context.Context, kindID string) (*KindExtraction, error) {
	var (
		out KindExtraction
		raw string
		ut  nullTime
	)
	err := s.r.queryRow(ctx, `SELECT document_type_id, fields, prompt, updated_at FROM kind_extraction WHERE document_type_id = ?`, kindID).
		Scan(&out.KindID, &raw, &out.Prompt, &ut)
	if err != nil {
		return nil, mapErr(err)
	}
	_ = json.Unmarshal([]byte(raw), &out.Fields)
	if out.Fields == nil {
		out.Fields = []ExtractionField{}
	}
	out.UpdatedAt = ut.Time
	return &out, nil
}

// PutKindExtraction stores a Kind's schema. An empty schema removes the row.
func (s *Store) PutKindExtraction(ctx context.Context, k *KindExtraction) error {
	if err := k.Normalize(); err != nil {
		return err
	}
	if len(k.Fields) == 0 && k.Prompt == "" {
		_, err := s.r.exec(ctx, `DELETE FROM kind_extraction WHERE document_type_id = ?`, k.KindID)
		return mapErr(err)
	}
	raw, _ := json.Marshal(k.Fields)
	_, err := s.r.exec(ctx, `INSERT INTO kind_extraction (document_type_id, fields, prompt, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (document_type_id) DO UPDATE SET fields = excluded.fields, prompt = excluded.prompt, updated_at = excluded.updated_at`,
		k.KindID, string(raw), k.Prompt, s.ts(now()))
	return mapErr(err)
}
