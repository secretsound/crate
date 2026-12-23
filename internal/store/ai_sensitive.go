package store

import (
	"context"
	"database/sql"

	"github.com/crate-docs/crate/internal/access"
)

// SetUserDocumentAI stores this user's explicit include or exclude for one document.
// exclude true means they turned Exclude from AI on. false means they turned it off.
func (s *Store) SetUserDocumentAI(ctx context.Context, userID, docID string, exclude bool) error {
	_, err := s.r.exec(ctx, `INSERT INTO user_document_ai (user_id, document_id, exclude_ai) VALUES (?, ?, ?)
		ON CONFLICT (user_id, document_id) DO UPDATE SET exclude_ai = ?`, userID, docID, exclude, exclude)
	return mapErr(err)
}

// optedInAdults returns full-role users who turned the bulk setting on or
// explicitly included at least one document.
func (s *Store) optedInAdults(ctx context.Context) ([]*User, error) {
	rows, err := s.r.query(ctx, `SELECT `+userCols+` FROM users
		WHERE disabled = ? AND family_role IN ('owner', 'adult')
		AND (
			ai_include_sensitive = ?
			OR EXISTS (SELECT 1 FROM user_document_ai c WHERE c.user_id = users.id AND c.exclude_ai = ?)
		)`, false, true, false)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// AnyUserIncludesSensitive reports whether any adult who can see the document
// has opted it into their own AI. Secret documents count only for their owner,
// matching search. Background jobs use this so embeddings exist for someone
// who asked, without sending a document nobody opted into.
func (s *Store) AnyUserIncludesSensitive(ctx context.Context, docID string) (bool, error) {
	var (
		owner sql.NullString
		sens  string
	)
	err := s.r.queryRow(ctx, `SELECT owner_id, sensitivity FROM documents WHERE id = ? AND deleted_at IS NULL`, docID).Scan(&owner, &sens)
	if err != nil {
		if mapErr(err) == ErrNotFound {
			return false, nil
		}
		return false, mapErr(err)
	}
	level, _ := access.ParseSensitivity(sens)
	if !level.Protected() {
		return false, nil
	}
	users, err := s.optedInAdults(ctx)
	if err != nil {
		return false, err
	}
	for _, u := range users {
		if level == access.Secret && (!owner.Valid || owner.String != u.ID) {
			continue
		}
		v, err := s.LoadViewer(ctx, u)
		if err != nil {
			return false, err
		}
		if !v.IncludesSensitiveAI(docID) {
			continue
		}
		vis := v.DocView("d")
		var n int
		if err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM documents d WHERE d.id = ? AND d.deleted_at IS NULL AND `+vis.SQL, append([]any{docID}, vis.Args...)...).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

// ListProtectedIDs returns sensitive and secret documents the acting viewer can see.
func (s *Store) ListProtectedIDs(ctx context.Context) ([]string, error) {
	vis := access.FromContext(ctx).DocView("d")
	rows, err := s.r.query(ctx, `SELECT d.id FROM documents d WHERE d.deleted_at IS NULL AND d.sensitivity IN ('sensitive', 'secret') AND `+vis.SQL, vis.Args...)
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

// sensitiveIDsForEmbed lists protected documents some adult who can see them
// has opted into, so a model change can rebuild those embeddings too.
func (s *Store) sensitiveIDsForEmbed(ctx context.Context) ([]string, error) {
	users, err := s.optedInAdults(ctx)
	if err != nil || len(users) == 0 {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, u := range users {
		v, err := s.LoadViewer(ctx, u)
		if err != nil {
			return nil, err
		}
		ctxU := access.WithViewer(ctx, v)
		ids, err := s.ListProtectedIDs(ctxU)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if seen[id] || !v.IncludesSensitiveAI(id) {
				continue
			}
			var sens string
			var owner sql.NullString
			if err := s.r.queryRow(ctx, `SELECT sensitivity, owner_id FROM documents WHERE id = ?`, id).Scan(&sens, &owner); err != nil {
				return nil, err
			}
			if sens == string(access.Secret) && (!owner.Valid || owner.String != u.ID) {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}
