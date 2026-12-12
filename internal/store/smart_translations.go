package store

import (
	"context"
	"strings"
	"time"
)

// Translation statuses.
const (
	TranslationPending = "pending"
	TranslationRunning = "running"
	TranslationReady   = "ready"
	TranslationFailed  = "failed"
)

// Translation is an extra text layer of a document in another language.
// Ready translations are part of the full-text index.
type Translation struct {
	ID         string    `json:"id"`
	DocumentID string    `json:"documentId"`
	Language   string    `json:"language"`
	Content    string    `json:"content,omitempty"`
	Status     string    `json:"status"`
	Progress   int       `json:"progress"`
	Error      string    `json:"error,omitempty"`
	Model      string    `json:"model"`
	Indexed    bool      `json:"indexed"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

const translationCols = `id, document_id, language, content, status, progress, COALESCE(error, ''), model, indexed, created_at, updated_at`

func scanTranslation(row scanner) (*Translation, error) {
	var (
		t        Translation
		ct, upat nullTime
	)
	if err := row.Scan(&t.ID, &t.DocumentID, &t.Language, &t.Content, &t.Status, &t.Progress, &t.Error, &t.Model, &t.Indexed, &ct, &upat); err != nil {
		return nil, mapErr(err)
	}
	t.CreatedAt, t.UpdatedAt = ct.Time, upat.Time
	return &t, nil
}

// GetTranslation returns one translation or ErrNotFound. Callers check that
// the viewer may see the document first.
func (s *Store) GetTranslation(ctx context.Context, docID, lang string) (*Translation, error) {
	return scanTranslation(s.r.queryRow(ctx, `SELECT `+translationCols+` FROM document_translations WHERE document_id = ? AND language = ?`, docID, lang))
}

// ListTranslations returns a document's translations without their text.
func (s *Store) ListTranslations(ctx context.Context, docID string) ([]*Translation, error) {
	rows, err := s.r.query(ctx, `SELECT `+translationCols+` FROM document_translations WHERE document_id = ? ORDER BY language`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Translation{}
	for rows.Next() {
		t, err := scanTranslation(rows)
		if err != nil {
			return nil, err
		}
		t.Content = ""
		out = append(out, t)
	}
	return out, rows.Err()
}

// BeginTranslation creates a translation or resets an existing one to
// pending. The previous text is kept until the new one replaces it.
func (s *Store) BeginTranslation(ctx context.Context, docID, lang string) error {
	t := s.ts(now())
	if _, err := s.r.exec(ctx, `INSERT INTO document_translations (id, document_id, language, content, status, progress, model, indexed, created_at, updated_at)
		VALUES (?, ?, ?, '', ?, 0, '', ?, ?, ?)
		ON CONFLICT (document_id, language) DO UPDATE SET status = EXCLUDED.status, progress = 0, error = NULL, updated_at = EXCLUDED.updated_at`,
		NewID(), docID, lang, TranslationPending, false, t, t); err != nil {
		return mapErr(err)
	}
	return nil
}

// SetTranslationProgress records that a translation is running.
func (s *Store) SetTranslationProgress(ctx context.Context, docID, lang string, progress int) error {
	return affected(s.r.exec(ctx, `UPDATE document_translations SET status = ?, progress = ?, updated_at = ? WHERE document_id = ? AND language = ?`,
		TranslationRunning, min(max(progress, 0), 99), s.ts(now()), docID, lang))
}

// FailTranslation records why a translation stopped.
func (s *Store) FailTranslation(ctx context.Context, docID, lang, msg string) error {
	if len(msg) > 500 {
		msg = msg[:500]
	}
	_, err := s.r.exec(ctx, `UPDATE document_translations SET status = ?, error = ?, updated_at = ? WHERE document_id = ? AND language = ?`,
		TranslationFailed, msg, s.ts(now()), docID, lang)
	return err
}

// SaveTranslation stores the finished text and adds it to the search index.
func (s *Store) SaveTranslation(ctx context.Context, docID, lang, content, model string) error {
	if err := affected(s.r.exec(ctx, `UPDATE document_translations SET content = ?, status = ?, progress = 100, error = NULL, model = ?, indexed = ?, updated_at = ?
		WHERE document_id = ? AND language = ?`, content, TranslationReady, model, true, s.ts(now()), docID, lang)); err != nil {
		return err
	}
	return s.ReindexDocument(ctx, docID)
}

// DeleteTranslation removes one translation, or all of a document's when
// lang is empty, and drops them from the search index.
func (s *Store) DeleteTranslation(ctx context.Context, docID, lang string) error {
	q, args := `DELETE FROM document_translations WHERE document_id = ?`, []any{docID}
	if lang != "" {
		q, args = q+` AND language = ?`, append(args, lang)
	}
	res, err := s.r.exec(ctx, q, args...)
	if err != nil {
		return mapErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 && lang != "" {
		return ErrNotFound
	}
	return s.ReindexDocument(ctx, docID)
}

// indexedTranslationText joins the text of the document's searchable
// translations, ready to append to the content in the full-text index.
func indexedTranslationText(ctx context.Context, r runner, docID string) string {
	rows, err := r.query(ctx, `SELECT content FROM document_translations WHERE document_id = ? AND indexed = ? AND status = ? ORDER BY language`, docID, true, TranslationReady)
	if err != nil {
		return ""
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil && c != "" {
			b.WriteString("\n\n")
			b.WriteString(c)
		}
	}
	return b.String()
}

// ReindexDocument rebuilds the document's full-text row from its text and
// searchable translations. Documents that are not indexed yet stay out.
func (s *Store) ReindexDocument(ctx context.Context, docID string) error {
	var (
		title, content, status string
	)
	if err := s.r.queryRow(ctx, `SELECT title, content, status FROM documents WHERE id = ?`, docID).Scan(&title, &content, &status); err != nil {
		return mapErr(err)
	}
	if status != string(StatusReady) {
		return nil
	}
	return s.Search.Index(ctx, docID, title, content+indexedTranslationText(ctx, s.r, docID))
}
