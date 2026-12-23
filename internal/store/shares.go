package store

import (
	"context"
	"fmt"
	"time"
)

// Share link kinds.
const (
	ShareDocument  = "document"
	ShareFolder    = "folder"
	ShareSelection = "selection"
)

// ShareLink is a public /s/<token> link to a document, a folder or a
// hand-picked selection of documents.
type ShareLink struct {
	ID            string     `json:"id"`
	Token         string     `json:"token"`
	Kind          string     `json:"kind"`
	Title         string     `json:"title"`
	DocumentID    *string    `json:"documentId"`
	FolderID      *string    `json:"folderId"`
	HasPassword   bool       `json:"hasPassword"`
	AllowDownload bool       `json:"allowDownload"`
	MaxViews      int        `json:"maxViews"`
	ViewCount     int        `json:"viewCount"`
	LastViewedAt  *time.Time `json:"lastViewedAt"`
	ExpiresAt     *time.Time `json:"expiresAt"`
	RevokedAt     *time.Time `json:"revokedAt"`
	CreatedBy     *string    `json:"createdBy"`
	CreatedByName string     `json:"createdByName"`
	CreatedAt     time.Time  `json:"createdAt"`
	// ItemCount is the number of documents in a selection link.
	ItemCount int `json:"itemCount"`
	// Status is active, expired, revoked or used_up.
	Status       string `json:"status"`
	PasswordHash string `json:"-"`
}

const shareCols = `l.id, l.token, l.kind, l.title, l.document_id, l.folder_id, l.password_hash, l.allow_download,
	l.max_views, l.view_count, l.last_viewed_at, l.expires_at, l.revoked_at, l.created_by, COALESCE(u.display_name, ''), l.created_at,
	(SELECT COUNT(*) FROM share_link_items i WHERE i.link_id = l.id)`

func scanShare(row scanner) (*ShareLink, error) {
	var (
		l                 ShareLink
		lv, exp, rev, cre nullTime
	)
	if err := row.Scan(&l.ID, &l.Token, &l.Kind, &l.Title, &l.DocumentID, &l.FolderID, &l.PasswordHash, &l.AllowDownload,
		&l.MaxViews, &l.ViewCount, &lv, &exp, &rev, &l.CreatedBy, &l.CreatedByName, &cre, &l.ItemCount); err != nil {
		return nil, mapErr(err)
	}
	l.LastViewedAt, l.ExpiresAt, l.RevokedAt, l.CreatedAt = lv.ptr(), exp.ptr(), rev.ptr(), cre.Time
	l.HasPassword = l.PasswordHash != ""
	l.Status = l.state(time.Now())
	return &l, nil
}

func (l *ShareLink) state(at time.Time) string {
	switch {
	case l.RevokedAt != nil:
		return "revoked"
	case l.ExpiresAt != nil && !at.Before(*l.ExpiresAt):
		return "expired"
	case l.MaxViews > 0 && l.ViewCount >= l.MaxViews:
		return "used_up"
	}
	return "active"
}

// Usable reports whether the link may still be opened.
func (l *ShareLink) Usable() bool { return l.state(time.Now()) == "active" }

// CreateShareLink stores a link. docIDs fills a selection link.
func (s *Store) CreateShareLink(ctx context.Context, l *ShareLink, docIDs []string) error {
	if l.ID == "" {
		l.ID = NewID()
	}
	l.CreatedAt = now()
	err := s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `INSERT INTO share_links (id, token, kind, title, document_id, folder_id, password_hash, allow_download,
			max_views, expires_at, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			l.ID, l.Token, l.Kind, l.Title, l.DocumentID, l.FolderID, l.PasswordHash, l.AllowDownload,
			l.MaxViews, tsPtr(s.Dialect, l.ExpiresAt), l.CreatedBy, tsFor(s.Dialect, l.CreatedAt)); err != nil {
			return mapErr(err)
		}
		for _, id := range docIDs {
			if _, err := r.exec(ctx, `INSERT INTO share_link_items (link_id, document_id) VALUES (?, ?)`, l.ID, id); err != nil {
				return mapErr(err)
			}
		}
		return nil
	})
	return err
}

// ListShareLinks lists links newest first. createdBy restricts to one user
// (nil lists everyone's).
func (s *Store) ListShareLinks(ctx context.Context, createdBy *string) ([]*ShareLink, error) {
	q := `SELECT ` + shareCols + ` FROM share_links l LEFT JOIN users u ON u.id = l.created_by`
	var args []any
	if createdBy != nil {
		q += ` WHERE l.created_by = ?`
		args = append(args, *createdBy)
	}
	rows, err := s.r.query(ctx, q+` ORDER BY l.created_at DESC, l.id DESC LIMIT 1000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ShareLink{}
	for rows.Next() {
		l, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetShareLink returns a link by ID.
func (s *Store) GetShareLink(ctx context.Context, id string) (*ShareLink, error) {
	return scanShare(s.r.queryRow(ctx, `SELECT `+shareCols+` FROM share_links l LEFT JOIN users u ON u.id = l.created_by WHERE l.id = ?`, id))
}

// ShareLinkByToken returns a link by its public token.
func (s *Store) ShareLinkByToken(ctx context.Context, token string) (*ShareLink, error) {
	return scanShare(s.r.queryRow(ctx, `SELECT `+shareCols+` FROM share_links l LEFT JOIN users u ON u.id = l.created_by WHERE l.token = ?`, token))
}

// RevokeShareLink disables a link. Already revoked links stay revoked.
func (s *Store) RevokeShareLink(ctx context.Context, id string) error {
	res, err := s.r.exec(ctx, `UPDATE share_links SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ?`, s.ts(now()), id)
	return affected(res, err)
}

// DeleteShareLink removes a link and its history.
func (s *Store) DeleteShareLink(ctx context.Context, id string) error {
	res, err := s.r.exec(ctx, `DELETE FROM share_links WHERE id = ?`, id)
	return affected(res, err)
}

// RevokeSharesForDocument revokes every link that points at a document, and
// drops it from selections. Called when a document becomes sensitive.
func (s *Store) RevokeSharesForDocument(ctx context.Context, docID string) error {
	t := s.ts(now())
	if _, err := s.r.exec(ctx, `UPDATE share_links SET revoked_at = COALESCE(revoked_at, ?) WHERE document_id = ?`, t, docID); err != nil {
		return err
	}
	_, err := s.r.exec(ctx, `UPDATE share_links SET revoked_at = COALESCE(revoked_at, ?)
		WHERE kind = 'selection' AND id IN (SELECT link_id FROM share_link_items WHERE document_id = ?)`, t, docID)
	return err
}

// RecordShareView counts one open of a link. It returns false (and counts
// nothing) when the link is revoked, expired or out of views, so concurrent
// openers cannot exceed the view limit.
func (s *Store) RecordShareView(ctx context.Context, id string) (bool, error) {
	t := now()
	res, err := s.r.exec(ctx, `UPDATE share_links SET view_count = view_count + 1, last_viewed_at = ?
		WHERE id = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?) AND (max_views = 0 OR view_count < max_views)`,
		s.ts(t), id, s.ts(t))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ShareDocuments returns the live documents a link exposes. It runs without
// a viewer (public access); folder links skip sensitive and secret documents.
func (s *Store) ShareDocuments(ctx context.Context, l *ShareLink) ([]*Document, error) {
	var where string
	var args []any
	switch l.Kind {
	case ShareDocument:
		if l.DocumentID == nil {
			return nil, nil
		}
		where, args = `d.id = ?`, []any{*l.DocumentID}
	case ShareFolder:
		if l.FolderID == nil {
			return nil, nil
		}
		where = `d.sensitivity = 'normal' AND d.folder_id IN (SELECT c.id FROM folders c JOIN folders gf ON c.id_path LIKE gf.id_path || '%' WHERE gf.id = ?)`
		args = []any{*l.FolderID}
	case ShareSelection:
		where, args = `d.id IN (SELECT document_id FROM share_link_items WHERE link_id = ?)`, []any{l.ID}
	default:
		return nil, fmt.Errorf("%w: unknown share kind", ErrInvalidInput)
	}
	rows, err := s.r.query(ctx, `SELECT `+docCols+` FROM documents d WHERE d.deleted_at IS NULL AND `+where+` ORDER BY d.title, d.id LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Document{}
	for rows.Next() {
		d, err := scanDocument(ctx, rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ShareHasDocument reports whether a link exposes the document (for the
// public file endpoints). It is a single indexed probe.
func (s *Store) ShareHasDocument(ctx context.Context, l *ShareLink, docID string) (*Document, error) {
	docs, err := s.ShareDocuments(ctx, l)
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		if d.ID == docID {
			return d, nil
		}
	}
	return nil, ErrNotFound
}

// PruneShareLinks deletes links that expired or were revoked more than the
// grace period ago.
func (s *Store) PruneShareLinks(ctx context.Context, grace time.Duration) (int64, error) {
	cut := s.ts(now().Add(-grace))
	res, err := s.r.exec(ctx, `DELETE FROM share_links WHERE (expires_at IS NOT NULL AND expires_at < ?) OR (revoked_at IS NOT NULL AND revoked_at < ?)`, cut, cut)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
