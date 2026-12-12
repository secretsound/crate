package store

import (
	"context"
	"encoding/json"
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
// callers typically only log them.
func (s *Store) Audit(ctx context.Context, userID *string, action, entityType, entityID string, data any) error {
	b := []byte("{}")
	if data != nil {
		var err error
		if b, err = json.Marshal(data); err != nil {
			return err
		}
	}
	_, err := s.r.exec(ctx, `INSERT INTO audit_log (id, user_id, action, entity_type, entity_id, data, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		NewID(), userID, action, entityType, entityID, string(b), s.ts(now()))
	return err
}

// GetStats returns dashboard counters.
func (s *Store) GetStats(ctx context.Context) (Stats, error) {
	var st Stats
	err := s.r.queryRow(ctx, `SELECT
		(SELECT COUNT(*) FROM documents WHERE deleted_at IS NULL),
		(SELECT COUNT(*) FROM documents d WHERE d.deleted_at IS NULL AND d.folder_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM document_tags dt WHERE dt.document_id = d.id)),
		(SELECT COUNT(*) FROM documents WHERE deleted_at IS NULL AND needs_review = TRUE),
		(SELECT COUNT(*) FROM documents WHERE deleted_at IS NULL AND status IN ('pending', 'processing')),
		(SELECT CAST(COALESCE(SUM(size), 0) AS BIGINT) FROM documents),
		(SELECT COUNT(*) FROM tags),
		(SELECT COUNT(*) FROM folders)`).Scan(&st.Documents, &st.Inbox, &st.NeedsReview, &st.Processing, &st.StorageBytes, &st.Tags, &st.Folders)
	return st, err
}
