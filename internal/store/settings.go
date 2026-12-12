package store

import (
	"context"
	"encoding/json"

	"github.com/crate-docs/crate/internal/access"
)

// GetSettings returns all stored settings.
func (s *Store) GetSettings(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := s.r.query(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = json.RawMessage(v)
	}
	return out, rows.Err()
}

// PatchSettings upserts the given keys; JSON null deletes a key.
func (s *Store) PatchSettings(ctx context.Context, patch map[string]json.RawMessage) error {
	return s.tx(ctx, func(r runner) error {
		t := tsFor(r.d, now())
		for k, v := range patch {
			if string(v) == "null" {
				if _, err := r.exec(ctx, `DELETE FROM settings WHERE key = ?`, k); err != nil {
					return err
				}
				continue
			}
			if _, err := r.exec(ctx, `INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
				ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`, k, string(v), t); err != nil {
				return err
			}
		}
		return nil
	})
}

// Audit records an action in the audit log. Failures are returned but
// callers typically only log them. Document actions (entityType "document")
// are indexed by document, and the request's address and user agent are
// taken from the context (access.WithClient).
func (s *Store) Audit(ctx context.Context, userID *string, action, entityType, entityID string, data any) error {
	b := []byte("{}")
	if data != nil {
		var err error
		if b, err = json.Marshal(data); err != nil {
			return err
		}
	}
	var docID *string
	if entityType == "document" && entityID != "" {
		docID = &entityID
	}
	c := access.ClientFrom(ctx)
	_, err := s.r.exec(ctx, `INSERT INTO audit_log (id, user_id, action, entity_type, entity_id, data, created_at, doc_id, ip, user_agent)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		NewID(), userID, action, entityType, entityID, string(b), s.ts(now()), docID, c.IP, truncate(c.UserAgent, 512))
	return err
}

// GetStats returns dashboard counters for what the caller may see.
func (s *Store) GetStats(ctx context.Context) (Stats, error) {
	var st Stats
	dv := access.FromContext(ctx).DocView("d")
	tv, fv := taxVis(ctx, taxTag, "t"), taxVis(ctx, taxFolder, "f")
	args := []any{}
	for i := 0; i < 5; i++ {
		args = append(args, dv.Args...)
	}
	args = append(args, tv.Args...)
	args = append(args, fv.Args...)
	err := s.r.queryRow(ctx, `SELECT
		(SELECT COUNT(*) FROM documents d WHERE d.deleted_at IS NULL AND `+dv.SQL+`),
		(SELECT COUNT(*) FROM documents d WHERE d.deleted_at IS NULL AND d.folder_id IS NULL AND `+dv.SQL+`
			AND NOT EXISTS (SELECT 1 FROM document_tags dt WHERE dt.document_id = d.id)),
		(SELECT COUNT(*) FROM documents d WHERE d.deleted_at IS NULL AND d.needs_review = TRUE AND `+dv.SQL+`),
		(SELECT COUNT(*) FROM documents d WHERE d.deleted_at IS NULL AND d.status IN ('pending', 'processing') AND `+dv.SQL+`),
		(SELECT CAST(COALESCE(SUM(d.size), 0) AS BIGINT) FROM documents d WHERE `+dv.SQL+`),
		(SELECT COUNT(*) FROM tags t WHERE `+tv.SQL+`),
		(SELECT COUNT(*) FROM folders f WHERE `+fv.SQL+`)`, args...).Scan(&st.Documents, &st.Inbox, &st.NeedsReview, &st.Processing, &st.StorageBytes, &st.Tags, &st.Folders)
	return st, err
}
