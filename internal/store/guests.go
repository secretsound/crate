package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

// GrantRow is one explicit access grant with the name of its target.
type GrantRow struct {
	ID         string    `json:"id"`
	UserID     string    `json:"userId"`
	Kind       string    `json:"kind"` // document | folder | tag
	TargetID   string    `json:"targetId"`
	TargetName string    `json:"targetName"`
	Level      string    `json:"level"` // view | edit
	CreatedAt  time.Time `json:"createdAt"`
}

// ListGrants lists a user's explicit grants.
func (s *Store) ListGrants(ctx context.Context, userID string) ([]GrantRow, error) {
	rows, err := s.r.query(ctx, `SELECT g.id, g.user_id, g.target_kind, g.target_id, g.level, g.created_at,
			COALESCE(d.title, f.name, t.name, '')
		FROM access_grants g
		LEFT JOIN documents d ON g.target_kind = 'document' AND d.id = g.target_id
		LEFT JOIN folders f ON g.target_kind = 'folder' AND f.id = g.target_id
		LEFT JOIN tags t ON g.target_kind = 'tag' AND t.id = g.target_id
		WHERE g.user_id = ? ORDER BY g.created_at, g.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GrantRow{}
	for rows.Next() {
		var g GrantRow
		var ct nullTime
		if err := rows.Scan(&g.ID, &g.UserID, &g.Kind, &g.TargetID, &g.Level, &ct, &g.TargetName); err != nil {
			return nil, err
		}
		g.CreatedAt = ct.Time
		out = append(out, g)
	}
	return out, rows.Err()
}

// ListDocumentGrants lists everyone a document was shared with directly.
func (s *Store) ListDocumentGrants(ctx context.Context, docID string) ([]GrantRow, error) {
	rows, err := s.r.query(ctx, `SELECT g.id, g.user_id, g.target_kind, g.target_id, g.level, g.created_at, u.display_name
		FROM access_grants g JOIN users u ON u.id = g.user_id
		WHERE g.target_kind = 'document' AND g.target_id = ? ORDER BY g.created_at, g.id`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GrantRow{}
	for rows.Next() {
		var g GrantRow
		var ct nullTime
		if err := rows.Scan(&g.ID, &g.UserID, &g.Kind, &g.TargetID, &g.Level, &ct, &g.TargetName); err != nil {
			return nil, err
		}
		g.CreatedAt = ct.Time
		out = append(out, g)
	}
	return out, rows.Err()
}

// SetGrant gives a user view or edit access to a document, folder or tag.
func (s *Store) SetGrant(ctx context.Context, userID, kind, targetID, level string, by *string) error {
	switch kind {
	case access.TargetDocument, access.TargetFolder, access.TargetTag:
	default:
		return fmt.Errorf("%w: grant kind must be document, folder or tag", ErrInvalidInput)
	}
	if level != access.LevelView && level != access.LevelEdit {
		return fmt.Errorf("%w: level must be view or edit", ErrInvalidInput)
	}
	table := map[string]string{access.TargetDocument: "documents", access.TargetFolder: "folders", access.TargetTag: "tags"}[kind]
	var n int
	if err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM `+table+` WHERE id = ?`, targetID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	res, err := s.r.exec(ctx, `UPDATE access_grants SET level = ? WHERE user_id = ? AND target_kind = ? AND target_id = ?`, level, userID, kind, targetID)
	if err != nil {
		return mapErr(err)
	}
	if c, _ := res.RowsAffected(); c > 0 {
		return nil
	}
	_, err = s.r.exec(ctx, `INSERT INTO access_grants (id, user_id, target_kind, target_id, level, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		NewID(), userID, kind, targetID, level, by, s.ts(now()))
	return mapErr(err)
}

// RemoveGrant deletes one grant by ID.
func (s *Store) RemoveGrant(ctx context.Context, id string) error {
	res, err := s.r.exec(ctx, `DELETE FROM access_grants WHERE id = ?`, id)
	return affected(res, err)
}

// GetGrant returns one grant.
func (s *Store) GetGrant(ctx context.Context, id string) (*GrantRow, error) {
	var g GrantRow
	var ct nullTime
	err := s.r.queryRow(ctx, `SELECT id, user_id, target_kind, target_id, level, created_at FROM access_grants WHERE id = ?`, id).
		Scan(&g.ID, &g.UserID, &g.Kind, &g.TargetID, &g.Level, &ct)
	if err != nil {
		return nil, mapErr(err)
	}
	g.CreatedAt = ct.Time
	return &g, nil
}

// --- advisor / guest access ---

// Guest is a time-boxed advisor (accountant, lawyer) with access to chosen
// folders, tags or documents.
type Guest struct {
	UserID         string     `json:"userId"`
	Email          string     `json:"email"`
	Name           string     `json:"name"`
	Note           string     `json:"note"`
	AccessExpires  time.Time  `json:"accessExpiresAt"`
	RevokedAt      *time.Time `json:"revokedAt"`
	CreatedAt      time.Time  `json:"createdAt"`
	Status         string     `json:"status"` // active | expired | revoked
	Grants         []GrantRow `json:"grants"`
	ReceiptCount   int        `json:"receiptCount"`
	LastAccessedAt *time.Time `json:"lastAccessedAt"`
}

// GuestInput describes an invitation.
type GuestInput struct {
	Email     string
	Name      string
	Note      string
	ExpiresAt time.Time
	Grants    []access.Grant
	CreatedBy *string
}

func guestStatus(exp time.Time, rev *time.Time) string {
	switch {
	case rev != nil:
		return "revoked"
	case !exp.After(time.Now()):
		return "expired"
	}
	return "active"
}

// InviteGuest creates (or extends) a guest account for an email address and
// stores the grants. The returned guest has no password; it signs in with
// magic links.
func (s *Store) InviteGuest(ctx context.Context, in GuestInput, passwordHash string) (*Guest, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" || !strings.Contains(email, "@") || len(email) > 254 {
		return nil, fmt.Errorf("%w: a valid email address is required", ErrInvalidInput)
	}
	if !in.ExpiresAt.After(time.Now()) {
		return nil, fmt.Errorf("%w: access must end in the future", ErrInvalidInput)
	}
	if len(in.Grants) == 0 {
		return nil, fmt.Errorf("%w: choose at least one folder, tag or document", ErrInvalidInput)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = email
	}
	var userID string
	err := s.tx(ctx, func(r runner) error {
		err := r.queryRow(ctx, `SELECT user_id FROM guest_access WHERE lower(email) = ? AND revoked_at IS NULL`, email).Scan(&userID)
		switch {
		case mapErr(err) == ErrNotFound:
			u := &User{Username: "guest-" + strings.ToLower(NewID()[24:]), DisplayName: name, Email: email, PasswordHash: passwordHash, FamilyRole: access.RoleGuest}
			if err := createUser(ctx, r, u); err != nil {
				return err
			}
			userID = u.ID
			if _, err := r.exec(ctx, `INSERT INTO guest_access (user_id, email, note, access_expires_at, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
				userID, email, in.Note, tsFor(r.d, in.ExpiresAt), in.CreatedBy, tsFor(r.d, now())); err != nil {
				return mapErr(err)
			}
		case err != nil:
			return err
		default:
			if _, err := r.exec(ctx, `UPDATE guest_access SET access_expires_at = ?, note = ? WHERE user_id = ?`, tsFor(r.d, in.ExpiresAt), in.Note, userID); err != nil {
				return mapErr(err)
			}
		}
		for _, g := range in.Grants {
			level := g.Level
			if level == "" {
				level = access.LevelView
			}
			if _, err := r.exec(ctx, `DELETE FROM access_grants WHERE user_id = ? AND target_kind = ? AND target_id = ?`, userID, g.Kind, g.TargetID); err != nil {
				return mapErr(err)
			}
			if _, err := r.exec(ctx, `INSERT INTO access_grants (id, user_id, target_kind, target_id, level, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				NewID(), userID, g.Kind, g.TargetID, level, in.CreatedBy, tsFor(r.d, now())); err != nil {
				return mapErr(err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetGuest(ctx, userID)
}

const guestCols = `ga.user_id, ga.email, u.display_name, ga.note, ga.access_expires_at, ga.revoked_at, ga.created_at,
	(SELECT COUNT(*) FROM access_receipts r WHERE r.guest_user_id = ga.user_id),
	(SELECT MAX(r.created_at) FROM access_receipts r WHERE r.guest_user_id = ga.user_id)`

func scanGuest(row scanner) (*Guest, error) {
	var (
		g             Guest
		exp, rev, cre nullTime
		lastAccess    nullTime
	)
	if err := row.Scan(&g.UserID, &g.Email, &g.Name, &g.Note, &exp, &rev, &cre, &g.ReceiptCount, &lastAccess); err != nil {
		return nil, mapErr(err)
	}
	g.AccessExpires, g.RevokedAt, g.CreatedAt, g.LastAccessedAt = exp.Time, rev.ptr(), cre.Time, lastAccess.ptr()
	g.Status = guestStatus(g.AccessExpires, g.RevokedAt)
	g.Grants = []GrantRow{}
	return &g, nil
}

// GetGuest returns one guest with its grants.
func (s *Store) GetGuest(ctx context.Context, userID string) (*Guest, error) {
	g, err := scanGuest(s.r.queryRow(ctx, `SELECT `+guestCols+` FROM guest_access ga JOIN users u ON u.id = ga.user_id WHERE ga.user_id = ?`, userID))
	if err != nil {
		return nil, err
	}
	g.Grants, err = s.ListGrants(ctx, userID)
	return g, err
}

// ListGuests lists all guests, newest first.
func (s *Store) ListGuests(ctx context.Context) ([]*Guest, error) {
	rows, err := s.r.query(ctx, `SELECT `+guestCols+` FROM guest_access ga JOIN users u ON u.id = ga.user_id ORDER BY ga.created_at DESC, ga.user_id`)
	if err != nil {
		return nil, err
	}
	var out []*Guest
	for rows.Next() {
		g, err := scanGuest(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, g)
	}
	rows.Close()
	for _, g := range out {
		if g.Grants, err = s.ListGrants(ctx, g.UserID); err != nil {
			return nil, err
		}
	}
	if out == nil {
		out = []*Guest{}
	}
	return out, nil
}

// UpdateGuestExpiry changes when a guest's access ends.
func (s *Store) UpdateGuestExpiry(ctx context.Context, userID string, exp time.Time) error {
	res, err := s.r.exec(ctx, `UPDATE guest_access SET access_expires_at = ? WHERE user_id = ? AND revoked_at IS NULL`, s.ts(exp), userID)
	return affected(res, err)
}

// RevokeGuest ends a guest's access at once: signs them out and invalidates
// their links. Receipts are kept.
func (s *Store) RevokeGuest(ctx context.Context, userID string) error {
	res, err := s.r.exec(ctx, `UPDATE guest_access SET revoked_at = COALESCE(revoked_at, ?) WHERE user_id = ?`, s.ts(now()), userID)
	if err := affected(res, err); err != nil {
		return err
	}
	if _, err := s.r.exec(ctx, `DELETE FROM guest_links WHERE user_id = ?`, userID); err != nil {
		return err
	}
	return s.DeleteUserSessions(ctx, userID)
}

// CreateGuestLink stores a magic-link secret hash for a guest.
func (s *Store) CreateGuestLink(ctx context.Context, userID, tokenHash string, ttl time.Duration) (time.Time, error) {
	exp := now().Add(ttl)
	_, err := s.r.exec(ctx, `INSERT INTO guest_links (id, user_id, token_hash, expires_at, created_at) VALUES (?, ?, ?, ?, ?)`,
		NewID(), userID, tokenHash, s.ts(exp), s.ts(now()))
	return exp, mapErr(err)
}

// ConsumeGuestLink validates a magic link and marks it used. It returns
// ErrNotFound for unknown, used or expired links and for guests whose access
// ended.
func (s *Store) ConsumeGuestLink(ctx context.Context, tokenHash string) (*User, error) {
	var userID string
	err := s.tx(ctx, func(r runner) error {
		var exp, used nullTime
		var id string
		err := r.queryRow(ctx, `SELECT id, user_id, expires_at, used_at FROM guest_links WHERE token_hash = ?`, tokenHash).Scan(&id, &userID, &exp, &used)
		if err != nil {
			return mapErr(err)
		}
		if used.Valid || !exp.Time.After(time.Now()) {
			return ErrNotFound
		}
		res, err := r.exec(ctx, `UPDATE guest_links SET used_at = ? WHERE id = ? AND used_at IS NULL`, tsFor(r.d, now()), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	g, err := s.GetGuest(ctx, userID)
	if err != nil {
		return nil, err
	}
	if g.Status != "active" {
		return nil, ErrNotFound
	}
	u, err := s.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if u.Disabled {
		return nil, ErrNotFound
	}
	return u, nil
}

// AccessReceipt records one open, preview or download by a guest.
type AccessReceipt struct {
	ID            string    `json:"id"`
	GuestUserID   string    `json:"guestUserId"`
	GuestName     string    `json:"guestName"`
	DocumentID    *string   `json:"documentId"`
	DocumentTitle string    `json:"documentTitle"`
	Action        string    `json:"action"`
	IP            string    `json:"ip"`
	UserAgent     string    `json:"userAgent"`
	CreatedAt     time.Time `json:"createdAt"`
}

// RecordAccessReceipt stores a receipt.
func (s *Store) RecordAccessReceipt(ctx context.Context, rc *AccessReceipt) error {
	if rc.ID == "" {
		rc.ID = NewID()
	}
	rc.CreatedAt = now()
	_, err := s.r.exec(ctx, `INSERT INTO access_receipts (id, guest_user_id, document_id, document_title, action, ip, user_agent, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		rc.ID, rc.GuestUserID, rc.DocumentID, truncate(rc.DocumentTitle, 300), rc.Action, rc.IP, truncate(rc.UserAgent, 512), s.ts(rc.CreatedAt))
	return mapErr(err)
}

// ListAccessReceipts lists receipts newest first, for one guest or all.
func (s *Store) ListAccessReceipts(ctx context.Context, guestID string, limit int) ([]AccessReceipt, error) {
	if limit < 1 || limit > 1000 {
		limit = 200
	}
	q := `SELECT r.id, r.guest_user_id, u.display_name, r.document_id, r.document_title, r.action, r.ip, r.user_agent, r.created_at
		FROM access_receipts r JOIN users u ON u.id = r.guest_user_id`
	var args []any
	if guestID != "" {
		q += ` WHERE r.guest_user_id = ?`
		args = append(args, guestID)
	}
	rows, err := s.r.query(ctx, q+` ORDER BY r.created_at DESC, r.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccessReceipt{}
	for rows.Next() {
		var rc AccessReceipt
		var ct nullTime
		if err := rows.Scan(&rc.ID, &rc.GuestUserID, &rc.GuestName, &rc.DocumentID, &rc.DocumentTitle, &rc.Action, &rc.IP, &rc.UserAgent, &ct); err != nil {
			return nil, err
		}
		rc.CreatedAt = ct.Time
		out = append(out, rc)
	}
	return out, rows.Err()
}

// RecentReceiptExists reports whether the same guest already opened the same
// document with the same action within the window; used to collapse the
// flurry of requests one viewer makes (pdf ranges, thumbnails) into one receipt.
func (s *Store) RecentReceiptExists(ctx context.Context, guestID, docID, action string, window time.Duration) (bool, error) {
	var n int
	err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM access_receipts WHERE guest_user_id = ? AND document_id = ? AND action = ? AND created_at > ?`,
		guestID, docID, action, s.ts(now().Add(-window))).Scan(&n)
	return n > 0, err
}
