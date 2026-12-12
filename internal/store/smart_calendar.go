package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

// CalendarFilters narrow what a calendar feed contains. Empty lists mean
// no restriction; entities and tags match any of the listed IDs.
type CalendarFilters struct {
	EntityIDs []string `json:"entityIds"`
	KindIDs   []string `json:"kindIds"`
	TagIDs    []string `json:"tagIds"`
}

// CalendarFeed is one secret ICS feed. Only a hash of the token is stored.
type CalendarFeed struct {
	ID         string          `json:"id"`
	UserID     string          `json:"-"`
	Name       string          `json:"name"`
	Prefix     string          `json:"prefix"`
	Filters    CalendarFilters `json:"filters"`
	CreatedAt  time.Time       `json:"createdAt"`
	RotatedAt  *time.Time      `json:"rotatedAt"`
	LastUsedAt *time.Time      `json:"lastUsedAt"`
}

// CalendarDate is a date custom field value of a live document.
type CalendarDate struct {
	DocumentID    string
	Title         string
	FieldKey      string
	FieldName     string
	Date          string // YYYY-MM-DD
	Kind          string // document type name
	Correspondent string
}

const calendarFeedCols = `id, user_id, name, token_prefix, filters, created_at, rotated_at, last_used_at`

func scanCalendarFeed(row scanner) (*CalendarFeed, error) {
	var (
		f           CalendarFeed
		raw         string
		ct, rt, lut nullTime
	)
	if err := row.Scan(&f.ID, &f.UserID, &f.Name, &f.Prefix, &raw, &ct, &rt, &lut); err != nil {
		return nil, mapErr(err)
	}
	_ = json.Unmarshal([]byte(raw), &f.Filters)
	f.Filters.normalize()
	f.CreatedAt, f.RotatedAt, f.LastUsedAt = ct.Time, rt.ptr(), lut.ptr()
	return &f, nil
}

func (f *CalendarFilters) normalize() {
	if f.EntityIDs == nil {
		f.EntityIDs = []string{}
	}
	if f.KindIDs == nil {
		f.KindIDs = []string{}
	}
	if f.TagIDs == nil {
		f.TagIDs = []string{}
	}
}

func (f CalendarFilters) json() string {
	f.normalize()
	b, _ := json.Marshal(f)
	return string(b)
}

// CreateCalendarFeed stores a feed for userID. tokenHash is the hash of the
// secret URL token.
func (s *Store) CreateCalendarFeed(ctx context.Context, userID, name string, filters CalendarFilters, tokenHash, prefix string) (*CalendarFeed, error) {
	id := NewID()
	t := now()
	if _, err := s.r.exec(ctx, `INSERT INTO calendar_feeds (id, user_id, name, token_hash, token_prefix, filters, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, id, userID, name, tokenHash, prefix, filters.json(), s.ts(t)); err != nil {
		return nil, mapErr(err)
	}
	return s.GetCalendarFeed(ctx, userID, id)
}

// GetCalendarFeed returns a feed owned by userID.
func (s *Store) GetCalendarFeed(ctx context.Context, userID, id string) (*CalendarFeed, error) {
	return scanCalendarFeed(s.r.queryRow(ctx, `SELECT `+calendarFeedCols+` FROM calendar_feeds WHERE id = ? AND user_id = ?`, id, userID))
}

// ListCalendarFeeds returns the feeds owned by userID, oldest first.
func (s *Store) ListCalendarFeeds(ctx context.Context, userID string) ([]*CalendarFeed, error) {
	rows, err := s.r.query(ctx, `SELECT `+calendarFeedCols+` FROM calendar_feeds WHERE user_id = ? ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*CalendarFeed{}
	for rows.Next() {
		f, err := scanCalendarFeed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// UpdateCalendarFeed changes a feed's name and filters.
func (s *Store) UpdateCalendarFeed(ctx context.Context, userID, id, name string, filters CalendarFilters) (*CalendarFeed, error) {
	if err := affected(s.r.exec(ctx, `UPDATE calendar_feeds SET name = ?, filters = ? WHERE id = ? AND user_id = ?`,
		name, filters.json(), id, userID)); err != nil {
		return nil, err
	}
	return s.GetCalendarFeed(ctx, userID, id)
}

// RotateCalendarFeed replaces the token hash, which invalidates the old URL.
func (s *Store) RotateCalendarFeed(ctx context.Context, userID, id, tokenHash, prefix string) (*CalendarFeed, error) {
	if err := affected(s.r.exec(ctx, `UPDATE calendar_feeds SET token_hash = ?, token_prefix = ?, rotated_at = ?, last_used_at = NULL
		WHERE id = ? AND user_id = ?`, tokenHash, prefix, s.ts(now()), id, userID)); err != nil {
		return nil, err
	}
	return s.GetCalendarFeed(ctx, userID, id)
}

// DeleteCalendarFeed removes a feed.
func (s *Store) DeleteCalendarFeed(ctx context.Context, userID, id string) error {
	return affected(s.r.exec(ctx, `DELETE FROM calendar_feeds WHERE id = ? AND user_id = ?`, id, userID))
}

// CalendarFeedByToken looks a feed up by token hash and records the fetch.
func (s *Store) CalendarFeedByToken(ctx context.Context, tokenHash string) (*CalendarFeed, error) {
	f, err := scanCalendarFeed(s.r.queryRow(ctx, `SELECT `+calendarFeedCols+` FROM calendar_feeds WHERE token_hash = ?`, tokenHash))
	if err != nil {
		return nil, err
	}
	// Disabled owners lose their feeds.
	var disabled bool
	if err := s.r.queryRow(ctx, `SELECT disabled FROM users WHERE id = ?`, f.UserID).Scan(&disabled); err != nil {
		return nil, mapErr(err)
	}
	if disabled {
		return nil, ErrNotFound
	}
	_, _ = s.r.exec(ctx, `UPDATE calendar_feeds SET last_used_at = ? WHERE id = ?`, s.ts(now()), f.ID)
	return f, nil
}

// CalendarDates lists date custom field values on or after since for live
// documents that match the filters. At most limit rows are returned.
func (s *Store) CalendarDates(ctx context.Context, f CalendarFilters, since string, limit int) ([]CalendarDate, error) {
	if limit < 1 || limit > 20000 {
		limit = 5000
	}
	var (
		conds = []string{`v.value_date IS NOT NULL`, `v.value_date >= ?`, `d.deleted_at IS NULL`}
		args  = []any{since}
	)
	if len(f.KindIDs) > 0 {
		conds = append(conds, `d.document_type_id IN (`+placeholders(len(f.KindIDs))+`)`)
		args = append(args, toAny(f.KindIDs)...)
	}
	if len(f.EntityIDs) > 0 {
		conds = append(conds, `EXISTS (SELECT 1 FROM document_people dp WHERE dp.document_id = d.id AND dp.person_id IN (`+placeholders(len(f.EntityIDs))+`))`)
		args = append(args, toAny(f.EntityIDs)...)
	}
	if len(f.TagIDs) > 0 {
		conds = append(conds, `EXISTS (SELECT 1 FROM document_tags dt WHERE dt.document_id = d.id AND dt.tag_id IN (`+placeholders(len(f.TagIDs))+`))`)
		args = append(args, toAny(f.TagIDs)...)
	}
	if vis := access.FromContext(ctx).DocSearch("d"); vis.SQL != access.True.SQL {
		conds = append(conds, vis.SQL)
		args = append(args, vis.Args...)
	}
	args = append(args, limit)
	rows, err := s.r.query(ctx, fmt.Sprintf(`SELECT d.id, d.title, f.key, f.name, v.value_date, COALESCE(k.name, ''), COALESCE(c.name, '')
		FROM document_field_values v
		JOIN field_definitions f ON f.id = v.field_id AND f.type = 'date'
		JOIN documents d ON d.id = v.document_id
		LEFT JOIN document_types k ON k.id = d.document_type_id
		LEFT JOIN correspondents c ON c.id = d.correspondent_id
		WHERE %s ORDER BY v.value_date, d.id, f.key LIMIT ?`, strings.Join(conds, " AND ")), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CalendarDate
	for rows.Next() {
		var c CalendarDate
		if err := rows.Scan(&c.DocumentID, &c.Title, &c.FieldKey, &c.FieldName, &c.Date, &c.Kind, &c.Correspondent); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
