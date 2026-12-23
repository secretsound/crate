package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

// HouseholdSpaceID is the fixed ID of the built-in Household space (seeded by migration 00080).
const HouseholdSpaceID = "00000000-0000-7000-8000-000000000001"

// Space is a Personal, Household or custom space.
type Space struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Kind        access.SpaceKind `json:"kind"`
	OwnerUserID *string          `json:"ownerUserId"`
	ASNPrefix   string           `json:"asnPrefix"`
	Color       string           `json:"color"`
	CreatedAt   time.Time        `json:"createdAt"`
	// Role is the caller's role in the space (set by ListSpacesFor).
	Role          access.SpaceRole `json:"role,omitempty"`
	DocumentCount int              `json:"documentCount"`
	Members       []SpaceMember    `json:"members,omitempty"`
}

// SpaceMember is one member of a custom space.
type SpaceMember struct {
	UserID      string           `json:"userId"`
	Username    string           `json:"username"`
	DisplayName string           `json:"displayName"`
	Role        access.SpaceRole `json:"role"`
}

const spaceCols = `s.id, s.name, s.kind, s.owner_user_id, s.asn_prefix, s.color, s.created_at`

func scanSpace(row interface{ Scan(...any) error }, extra ...any) (*Space, error) {
	var (
		sp   Space
		kind string
		ct   nullTime
	)
	dest := append([]any{&sp.ID, &sp.Name, &kind, &sp.OwnerUserID, &sp.ASNPrefix, &sp.Color, &ct}, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, mapErr(err)
	}
	sp.Kind = access.SpaceKind(kind)
	sp.CreatedAt = ct.Time
	return &sp, nil
}

// ensurePersonalSpace gives a user their private Personal space.
func ensurePersonalSpace(ctx context.Context, r runner, userID string) error {
	var n int
	if err := r.queryRow(ctx, `SELECT COUNT(*) FROM spaces WHERE kind = 'personal' AND owner_user_id = ?`, userID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	t := tsFor(r.d, now())
	_, err := r.exec(ctx, `INSERT INTO spaces (id, name, kind, owner_user_id, created_at, updated_at) VALUES (?, 'Personal', 'personal', ?, ?, ?)`,
		NewID(), userID, t, t)
	return mapErr(err)
}

// EnsurePersonalSpaces creates missing Personal spaces (users created before spaces existed).
func (s *Store) EnsurePersonalSpaces(ctx context.Context) error {
	rows, err := s.r.query(ctx, `SELECT id FROM users WHERE id NOT IN (SELECT owner_user_id FROM spaces WHERE kind = 'personal' AND owner_user_id IS NOT NULL)`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := ensurePersonalSpace(ctx, s.r, id); err != nil {
			return err
		}
	}
	return nil
}

// PersonalSpaceID returns a user's Personal space ID.
func (s *Store) PersonalSpaceID(ctx context.Context, userID string) (string, error) {
	var id string
	err := s.r.queryRow(ctx, `SELECT id FROM spaces WHERE kind = 'personal' AND owner_user_id = ?`, userID).Scan(&id)
	if mapErr(err) == ErrNotFound {
		if err := ensurePersonalSpace(ctx, s.r, userID); err != nil {
			return "", err
		}
		err = s.r.queryRow(ctx, `SELECT id FROM spaces WHERE kind = 'personal' AND owner_user_id = ?`, userID).Scan(&id)
	}
	return id, mapErr(err)
}

// LoadViewer builds the access.Viewer for a user: their spaces with the
// effective role in each, and their explicit grants. Two to four small
// indexed queries; call it once per request.
func (s *Store) LoadViewer(ctx context.Context, u *User) (*access.Viewer, error) {
	v := &access.Viewer{UserID: u.ID, Role: u.FamilyRole, Spaces: map[string]access.SpaceRole{}, HouseholdSpaceID: HouseholdSpaceID}
	if v.Role == "" {
		v.Role = access.RoleAdult
	}
	if v.Role != access.RoleGuest {
		pid, err := s.PersonalSpaceID(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		v.PersonalSpaceID = pid
		v.Spaces[pid] = access.SpaceManager
	}
	switch v.Role {
	case access.RoleOwner:
		v.Spaces[HouseholdSpaceID] = access.SpaceManager
		rows, err := s.r.query(ctx, `SELECT id FROM spaces WHERE kind = 'custom'`)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			v.Spaces[id] = access.SpaceManager
		}
		rows.Close()
	case access.RoleAdult:
		v.Spaces[HouseholdSpaceID] = access.SpaceEditor
	}
	if v.Role != access.RoleOwner && v.Role != access.RoleGuest {
		rows, err := s.r.query(ctx, `SELECT space_id, role FROM space_members WHERE user_id = ?`, u.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, role string
			if err := rows.Scan(&id, &role); err != nil {
				rows.Close()
				return nil, err
			}
			if sr, ok := access.ParseSpaceRole(role); ok && sr.Rank() > v.Spaces[id].Rank() {
				v.Spaces[id] = sr
			}
		}
		rows.Close()
	}
	// Explicit grants (teens, guests, or anyone a document was shared with).
	rows, err := s.r.query(ctx, `SELECT target_kind, target_id, level FROM access_grants WHERE user_id = ?`, u.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var g access.Grant
		if err := rows.Scan(&g.Kind, &g.TargetID, &g.Level); err != nil {
			rows.Close()
			return nil, err
		}
		v.Grants = append(v.Grants, g)
	}
	rows.Close()
	if v.Role == access.RoleGuest {
		var exp nullTime
		var rev nullTime
		err := s.r.queryRow(ctx, `SELECT access_expires_at, revoked_at FROM guest_access WHERE user_id = ?`, u.ID).Scan(&exp, &rev)
		switch {
		case mapErr(err) == ErrNotFound:
			v.ExpiresAt = time.Unix(1, 0) // a guest without an invite has no access
		case err != nil:
			return nil, err
		case rev.Valid:
			v.ExpiresAt = time.Unix(1, 0)
		default:
			v.ExpiresAt = exp.Time
		}
	}
	if v.Role.Full() {
		v.AIIncludeSensitive = u.AIIncludeSensitive
		v.AIDocChoice = map[string]bool{}
		choiceRows, err := s.r.query(ctx, `SELECT document_id, exclude_ai FROM user_document_ai WHERE user_id = ?`, u.ID)
		if err != nil {
			return nil, err
		}
		for choiceRows.Next() {
			var id string
			var exclude bool
			if err := choiceRows.Scan(&id, &exclude); err != nil {
				choiceRows.Close()
				return nil, err
			}
			v.AIDocChoice[id] = exclude
		}
		choiceRows.Close()
		if err := choiceRows.Err(); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// ListSpaces returns the spaces v can use with the caller's role and document
// counts. all lists every non-personal space (admin view).
func (s *Store) ListSpaces(ctx context.Context, v *access.Viewer, all bool) ([]Space, error) {
	rows, err := s.r.query(ctx, `SELECT `+spaceCols+`, (SELECT COUNT(*) FROM documents d WHERE d.space_id = s.id AND d.deleted_at IS NULL)
		FROM spaces s ORDER BY CASE s.kind WHEN 'personal' THEN 0 WHEN 'household' THEN 1 ELSE 2 END, lower(s.name)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Space{}
	for rows.Next() {
		var n int
		sp, err := scanSpace(rows, &n)
		if err != nil {
			return nil, err
		}
		sp.DocumentCount = n
		if all && sp.Kind != access.KindPersonal {
			sp.Role = access.SpaceManager
		} else if v != nil {
			role := v.Spaces[sp.ID]
			if role == "" {
				continue
			}
			sp.Role = role
		}
		if sp.Kind == access.KindPersonal && v != nil && (sp.OwnerUserID == nil || *sp.OwnerUserID != v.UserID) {
			continue
		}
		out = append(out, *sp)
	}
	return out, rows.Err()
}

// GetSpace returns one space with its members.
func (s *Store) GetSpace(ctx context.Context, id string) (*Space, error) {
	sp, err := scanSpace(s.r.queryRow(ctx, `SELECT `+spaceCols+` FROM spaces s WHERE s.id = ?`, id))
	if err != nil {
		return nil, err
	}
	sp.Members, err = s.SpaceMembers(ctx, id)
	return sp, err
}

// SpaceMembers lists the explicit members of a space.
func (s *Store) SpaceMembers(ctx context.Context, spaceID string) ([]SpaceMember, error) {
	rows, err := s.r.query(ctx, `SELECT m.user_id, u.username, u.display_name, m.role FROM space_members m
		JOIN users u ON u.id = m.user_id WHERE m.space_id = ? ORDER BY lower(u.display_name)`, spaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SpaceMember{}
	for rows.Next() {
		var m SpaceMember
		var role string
		if err := rows.Scan(&m.UserID, &m.Username, &m.DisplayName, &role); err != nil {
			return nil, err
		}
		m.Role = access.SpaceRole(role)
		out = append(out, m)
	}
	return out, rows.Err()
}

// SpaceInput holds editable space attributes.
type SpaceInput struct {
	Name      *string
	ASNPrefix *string
	Color     *string
}

func cleanPrefix(p string) (string, error) {
	p = strings.ToUpper(strings.TrimSpace(p))
	if len(p) > 12 {
		return "", fmt.Errorf("%w: ASN prefix is too long", ErrInvalidInput)
	}
	return p, nil
}

// CreateSpace adds a custom space with creatorID as its manager.
func (s *Store) CreateSpace(ctx context.Context, name, asnPrefix, color, creatorID string) (*Space, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return nil, fmt.Errorf("%w: name must be 1-80 characters", ErrInvalidInput)
	}
	prefix, err := cleanPrefix(asnPrefix)
	if err != nil {
		return nil, err
	}
	id := NewID()
	t := tsFor(s.Dialect, now())
	err = s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `INSERT INTO spaces (id, name, kind, asn_prefix, color, created_at, updated_at) VALUES (?, ?, 'custom', ?, ?, ?, ?)`,
			id, name, prefix, color, t, t); err != nil {
			return mapErr(err)
		}
		if creatorID != "" {
			_, err := r.exec(ctx, `INSERT INTO space_members (space_id, user_id, role, created_at) VALUES (?, ?, 'manager', ?)`, id, creatorID, t)
			return mapErr(err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetSpace(ctx, id)
}

// UpdateSpace changes a space's name, ASN prefix or color. Built-in spaces keep their names.
func (s *Store) UpdateSpace(ctx context.Context, id string, in SpaceInput) (*Space, error) {
	sp, err := s.GetSpace(ctx, id)
	if err != nil {
		return nil, err
	}
	if in.Name != nil && sp.Kind == access.KindCustom {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 80 {
			return nil, fmt.Errorf("%w: name must be 1-80 characters", ErrInvalidInput)
		}
		sp.Name = n
	}
	if in.ASNPrefix != nil {
		if sp.ASNPrefix, err = cleanPrefix(*in.ASNPrefix); err != nil {
			return nil, err
		}
	}
	if in.Color != nil {
		sp.Color = *in.Color
	}
	_, err = s.r.exec(ctx, `UPDATE spaces SET name = ?, asn_prefix = ?, color = ?, updated_at = ? WHERE id = ?`,
		sp.Name, sp.ASNPrefix, sp.Color, s.ts(now()), id)
	if err != nil {
		return nil, mapErr(err)
	}
	return sp, nil
}

// DeleteSpace removes a custom space. Its documents move to moveTo (the
// Household when empty); its taxonomy and sources become global.
func (s *Store) DeleteSpace(ctx context.Context, id, moveTo string) error {
	sp, err := s.GetSpace(ctx, id)
	if err != nil {
		return err
	}
	if sp.Kind != access.KindCustom {
		return fmt.Errorf("%w: only custom spaces can be deleted", ErrInvalidInput)
	}
	if moveTo == "" {
		moveTo = HouseholdSpaceID
	}
	if moveTo == id {
		return fmt.Errorf("%w: choose another space to move documents to", ErrInvalidInput)
	}
	return s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `UPDATE documents SET space_id = ? WHERE space_id = ?`, moveTo, id); err != nil {
			return mapErr(err)
		}
		_, err := r.exec(ctx, `DELETE FROM spaces WHERE id = ?`, id)
		return mapErr(err)
	})
}

// SetSpaceMember adds or changes a member's role in a custom space.
func (s *Store) SetSpaceMember(ctx context.Context, spaceID, userID string, role access.SpaceRole) error {
	sp, err := s.GetSpace(ctx, spaceID)
	if err != nil {
		return err
	}
	if sp.Kind != access.KindCustom {
		return fmt.Errorf("%w: only custom spaces have members", ErrInvalidInput)
	}
	if !role.CanEdit() && role != access.SpaceViewer {
		return fmt.Errorf("%w: invalid role", ErrInvalidInput)
	}
	t := s.ts(now())
	res, err := s.r.exec(ctx, `UPDATE space_members SET role = ? WHERE space_id = ? AND user_id = ?`, string(role), spaceID, userID)
	if err != nil {
		return mapErr(err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = s.r.exec(ctx, `INSERT INTO space_members (space_id, user_id, role, created_at) VALUES (?, ?, ?, ?)`, spaceID, userID, string(role), t)
	return mapErr(err)
}

// RemoveSpaceMember removes a member from a custom space.
func (s *Store) RemoveSpaceMember(ctx context.Context, spaceID, userID string) error {
	res, err := s.r.exec(ctx, `DELETE FROM space_members WHERE space_id = ? AND user_id = ?`, spaceID, userID)
	return affected(res, err)
}

// SetActiveSpace persists the user's space switcher choice (nil: all spaces).
func (s *Store) SetActiveSpace(ctx context.Context, userID string, spaceID *string) error {
	_, err := s.r.exec(ctx, `UPDATE users SET active_space_id = ? WHERE id = ?`, spaceID, userID)
	return mapErr(err)
}

// SpaceASNPrefix returns the display prefix of a space ("" when none).
func (s *Store) SpaceASNPrefix(ctx context.Context, spaceID string) string {
	var p string
	_ = s.r.queryRow(ctx, `SELECT asn_prefix FROM spaces WHERE id = ?`, spaceID).Scan(&p)
	return p
}
