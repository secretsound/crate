package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Matching targets as stored in document_suggestions.target.
const (
	MatchTag    = "tag"
	MatchEntity = "entity"
	MatchSender = "sender"
	MatchKind   = "kind"
	MatchFolder = "folder"
)

// MatchTargets lists every target in a stable order.
var MatchTargets = []string{MatchTag, MatchEntity, MatchSender, MatchKind, MatchFolder}

// SuggestionActivity counts matching outcomes since a point in time.
type SuggestionActivity struct {
	// AutoApplied were applied without asking.
	AutoApplied int `json:"autoApplied"`
	// Suggested are proposals for existing options (pending, accepted or dismissed).
	Suggested int `json:"suggested"`
	// New are proposals for options that do not exist yet.
	New int `json:"new"`
	// Accepted counts proposals a person accepted; Dismissed the ones declined.
	Accepted  int `json:"accepted"`
	Dismissed int `json:"dismissed"`
}

// MatchActivity summarizes matching suggestions created since the given time.
func (s *Store) MatchActivity(ctx context.Context, since time.Time) (SuggestionActivity, error) {
	rows, err := s.r.query(ctx, `SELECT status, is_new, auto, COUNT(*) FROM document_suggestions
		WHERE target <> '' AND created_at >= ? GROUP BY status, is_new, auto`, s.ts(since))
	if err != nil {
		return SuggestionActivity{}, err
	}
	defer rows.Close()
	var out SuggestionActivity
	for rows.Next() {
		var (
			status string
			isNew  bool
			auto   bool
			n      int
		)
		if err := rows.Scan(&status, &isNew, &auto, &n); err != nil {
			return out, err
		}
		switch {
		case auto:
			out.AutoApplied += n
		case isNew:
			out.New += n
		default:
			out.Suggested += n
		}
		if !auto {
			switch status {
			case "applied":
				out.Accepted += n
			case "dismissed":
				out.Dismissed += n
			}
		}
	}
	return out, rows.Err()
}

// DocumentChunks returns the stored embeddings of one document.
func (s *Store) DocumentChunks(ctx context.Context, docID string) ([]ChunkRow, error) {
	rows, err := s.r.query(ctx, `SELECT id, document_id, page_number, chunk_index, content, embedding, dims, model
		FROM document_chunks WHERE document_id = ? ORDER BY chunk_index`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChunkRow
	for rows.Next() {
		row, err := scanChunk(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// LabelsByDocument maps each live, AI-eligible document to the ids of the
// options of the given target it carries.
func (s *Store) LabelsByDocument(ctx context.Context, target string) (map[string][]string, error) {
	live := `d.deleted_at IS NULL AND d.exclude_from_ai = FALSE AND d.sensitivity = 'normal'`
	var q string
	switch target {
	case MatchTag:
		q = `SELECT x.document_id, x.tag_id FROM document_tags x JOIN documents d ON d.id = x.document_id WHERE ` + live
	case MatchEntity:
		q = `SELECT x.document_id, x.person_id FROM document_people x JOIN documents d ON d.id = x.document_id WHERE ` + live
	case MatchSender:
		q = `SELECT d.id, d.correspondent_id FROM documents d WHERE d.correspondent_id IS NOT NULL AND ` + live
	case MatchKind:
		q = `SELECT d.id, d.document_type_id FROM documents d WHERE d.document_type_id IS NOT NULL AND ` + live
	case MatchFolder:
		q = `SELECT d.id, d.folder_id FROM documents d WHERE d.folder_id IS NOT NULL AND ` + live
	default:
		return nil, fmt.Errorf("unknown match target %q", target)
	}
	rows, err := s.r.query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var doc, opt string
		if err := rows.Scan(&doc, &opt); err != nil {
			return nil, err
		}
		out[doc] = append(out[doc], opt)
	}
	return out, rows.Err()
}

// ListMatchableDocuments returns ready, live, AI-eligible documents. With
// onlyUnlabeled it keeps those missing a label for at least one of targets.
func (s *Store) ListMatchableDocuments(ctx context.Context, onlyUnlabeled bool, targets []string) ([]string, error) {
	q := `SELECT d.id FROM documents d WHERE d.deleted_at IS NULL AND d.exclude_from_ai = FALSE AND d.sensitivity = 'normal' AND d.status = 'ready'`
	if onlyUnlabeled {
		var missing []string
		for _, t := range targets {
			switch t {
			case MatchTag:
				missing = append(missing, `NOT EXISTS (SELECT 1 FROM document_tags x WHERE x.document_id = d.id)`)
			case MatchEntity:
				missing = append(missing, `NOT EXISTS (SELECT 1 FROM document_people x WHERE x.document_id = d.id)`)
			case MatchSender:
				missing = append(missing, `d.correspondent_id IS NULL`)
			case MatchKind:
				missing = append(missing, `d.document_type_id IS NULL`)
			case MatchFolder:
				missing = append(missing, `d.folder_id IS NULL`)
			}
		}
		if len(missing) == 0 {
			return nil, nil
		}
		q += ` AND (` + strings.Join(missing, ` OR `) + `)`
	}
	rows, err := s.r.query(ctx, q+` ORDER BY d.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// OptionEmbedding is a cached vector for one taxonomy option.
type OptionEmbedding struct {
	OptionID  string
	Model     string
	TextHash  string
	Dims      int
	Embedding []byte
}

// ListOptionEmbeddings returns the cached vectors of a target by option id.
func (s *Store) ListOptionEmbeddings(ctx context.Context, target string) (map[string]OptionEmbedding, error) {
	rows, err := s.r.query(ctx, `SELECT option_id, model, text_hash, dims, embedding FROM ai_option_embeddings WHERE target = ?`, target)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]OptionEmbedding{}
	for rows.Next() {
		var e OptionEmbedding
		if err := rows.Scan(&e.OptionID, &e.Model, &e.TextHash, &e.Dims, &e.Embedding); err != nil {
			return nil, err
		}
		out[e.OptionID] = e
	}
	return out, rows.Err()
}

// PutOptionEmbeddings inserts or replaces cached vectors.
func (s *Store) PutOptionEmbeddings(ctx context.Context, target string, rows []OptionEmbedding) error {
	if len(rows) == 0 {
		return nil
	}
	return s.tx(ctx, func(r runner) error {
		t := tsFor(r.d, now())
		for _, e := range rows {
			if _, err := r.exec(ctx, `DELETE FROM ai_option_embeddings WHERE target = ? AND option_id = ?`, target, e.OptionID); err != nil {
				return err
			}
			if _, err := r.exec(ctx, `INSERT INTO ai_option_embeddings (target, option_id, model, text_hash, dims, embedding, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)`, target, e.OptionID, e.Model, e.TextHash, e.Dims, e.Embedding, t); err != nil {
				return err
			}
		}
		return nil
	})
}

// PruneOptionEmbeddings drops cached vectors of options that no longer exist.
func (s *Store) PruneOptionEmbeddings(ctx context.Context, target string, keep []string) error {
	have, err := s.ListOptionEmbeddings(ctx, target)
	if err != nil {
		return err
	}
	live := map[string]bool{}
	for _, id := range keep {
		live[id] = true
	}
	for id := range have {
		if live[id] {
			continue
		}
		if _, err := s.r.exec(ctx, `DELETE FROM ai_option_embeddings WHERE target = ? AND option_id = ?`, target, id); err != nil {
			return err
		}
	}
	return nil
}

// ClearOptionEmbeddings drops every cached option vector.
func (s *Store) ClearOptionEmbeddings(ctx context.Context) error {
	_, err := s.r.exec(ctx, `DELETE FROM ai_option_embeddings`)
	return err
}
