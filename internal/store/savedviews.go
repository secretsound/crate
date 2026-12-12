package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// SavedView is a named, bookmarked view state. Query is the URL query string
// of the documents/search page (e.g. "tagId=...&view=table" or "q=tag:tax").
type SavedView struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Query          string    `json:"query"`
	View           string    `json:"view"`
	Icon           string    `json:"icon"`
	ShowInSidebar  bool      `json:"showInSidebar"`
	PinToDashboard bool      `json:"pinToDashboard"`
	Position       int       `json:"position"`
	OwnerID        *string   `json:"ownerId"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
	// Count is filled by the API when requested.
	Count *int `json:"count,omitempty"`
}

const savedViewCols = `id, name, query, view, icon, show_in_sidebar, pin_to_dashboard, position, owner_id, created_at, updated_at`

func scanSavedView(row scanner) (*SavedView, error) {
	var v SavedView
	var ct, ut nullTime
	if err := row.Scan(&v.ID, &v.Name, &v.Query, &v.View, &v.Icon, &v.ShowInSidebar, &v.PinToDashboard, &v.Position, &v.OwnerID, &ct, &ut); err != nil {
		return nil, mapErr(err)
	}
	v.CreatedAt, v.UpdatedAt = ct.Time, ut.Time
	return &v, nil
}

func validateSavedView(v *SavedView) error {
	var err error
	if v.Name, err = validName(v.Name); err != nil {
		return err
	}
	v.Query = strings.TrimPrefix(strings.TrimSpace(v.Query), "?")
	if len(v.Query) > 4000 {
		return fmt.Errorf("%w: query too long", ErrInvalidInput)
	}
	if len(v.View) > 32 || len(v.Icon) > 64 {
		return fmt.Errorf("%w: view or icon too long", ErrInvalidInput)
	}
	return nil
}

// ListSavedViews returns views owned by userID plus shared (ownerless) views.
func (s *Store) ListSavedViews(ctx context.Context, userID string) ([]*SavedView, error) {
	rows, err := s.r.query(ctx, `SELECT `+savedViewCols+` FROM saved_views WHERE owner_id IS NULL OR owner_id = ?
		ORDER BY position, lower(name)`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*SavedView{}
	for rows.Next() {
		v, err := scanSavedView(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// GetSavedView returns a view visible to userID ("" skips the owner check).
func (s *Store) GetSavedView(ctx context.Context, id, userID string) (*SavedView, error) {
	v, err := scanSavedView(s.r.queryRow(ctx, `SELECT `+savedViewCols+` FROM saved_views WHERE id = ?`, id))
	if err != nil {
		return nil, err
	}
	if userID != "" && v.OwnerID != nil && *v.OwnerID != userID {
		return nil, ErrNotFound
	}
	return v, nil
}

func (s *Store) CreateSavedView(ctx context.Context, v *SavedView) (*SavedView, error) {
	if err := validateSavedView(v); err != nil {
		return nil, err
	}
	if v.ID == "" {
		v.ID = NewID()
	}
	if v.Position == 0 {
		_ = s.r.queryRow(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM saved_views`).Scan(&v.Position)
	}
	t := s.ts(now())
	if _, err := s.r.exec(ctx, `INSERT INTO saved_views (`+savedViewCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.ID, v.Name, v.Query, v.View, v.Icon, v.ShowInSidebar, v.PinToDashboard, v.Position, v.OwnerID, t, t); err != nil {
		return nil, mapErr(err)
	}
	return s.GetSavedView(ctx, v.ID, "")
}

// SavedViewPatch is a partial saved view update.
type SavedViewPatch struct {
	Name           *string
	Query          *string
	View           *string
	Icon           *string
	ShowInSidebar  *bool
	PinToDashboard *bool
	Position       *int
}

func (s *Store) UpdateSavedView(ctx context.Context, id, userID string, p SavedViewPatch) (*SavedView, error) {
	v, err := s.GetSavedView(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = *src
		}
	}
	set(&v.Name, p.Name)
	set(&v.Query, p.Query)
	set(&v.View, p.View)
	set(&v.Icon, p.Icon)
	if p.ShowInSidebar != nil {
		v.ShowInSidebar = *p.ShowInSidebar
	}
	if p.PinToDashboard != nil {
		v.PinToDashboard = *p.PinToDashboard
	}
	if p.Position != nil {
		v.Position = *p.Position
	}
	if err := validateSavedView(v); err != nil {
		return nil, err
	}
	if err := affected(s.r.exec(ctx, `UPDATE saved_views SET name = ?, query = ?, view = ?, icon = ?, show_in_sidebar = ?, pin_to_dashboard = ?,
		position = ?, updated_at = ? WHERE id = ?`, v.Name, v.Query, v.View, v.Icon, v.ShowInSidebar, v.PinToDashboard, v.Position, s.ts(now()), id)); err != nil {
		return nil, err
	}
	return s.GetSavedView(ctx, id, "")
}

func (s *Store) DeleteSavedView(ctx context.Context, id, userID string) error {
	if _, err := s.GetSavedView(ctx, id, userID); err != nil {
		return err
	}
	return affected(s.r.exec(ctx, `DELETE FROM saved_views WHERE id = ?`, id))
}
