package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// Gap statuses.
const (
	GapOpen      = "open"
	GapDismissed = "dismissed"
	GapSnoozed   = "snoozed"
	GapResolved  = "resolved"
)

// Gap is one detected missing document or renewal.
type Gap struct {
	ID              string          `json:"id"`
	Kind            string          `json:"kind"` // period | renewal
	DedupeKey       string          `json:"-"`
	Title           string          `json:"title"`
	Summary         string          `json:"summary"`
	CorrespondentID *string         `json:"correspondentId"`
	Correspondent   string          `json:"correspondent"`
	DocumentTypeID  *string         `json:"kindId"`
	KindName        string          `json:"kindName"`
	Cadence         string          `json:"cadence"`
	PeriodLabel     string          `json:"periodLabel"`
	ExpectedDate    *string         `json:"expectedDate"`
	Status          string          `json:"status"`
	SnoozedUntil    *time.Time      `json:"snoozedUntil"`
	Data            json.RawMessage `json:"data"`
	FirstSeenAt     time.Time       `json:"firstSeenAt"`
	LastSeenAt      time.Time       `json:"lastSeenAt"`
	ResolvedAt      *time.Time      `json:"resolvedAt"`
}

// EffectiveStatus treats a snooze that has run out as open.
func (g *Gap) EffectiveStatus(now time.Time) string {
	if g.Status == GapSnoozed && (g.SnoozedUntil == nil || !g.SnoozedUntil.After(now)) {
		return GapOpen
	}
	return g.Status
}

const gapCols = `g.id, g.kind, g.dedupe_key, g.title, g.summary, g.correspondent_id, COALESCE(c.name, ''), g.document_type_id, COALESCE(k.name, ''),
	g.cadence, g.period_label, g.expected_date, g.status, g.snoozed_until, g.data, g.first_seen_at, g.last_seen_at, g.resolved_at`

const gapFrom = ` FROM series_gaps g LEFT JOIN correspondents c ON c.id = g.correspondent_id LEFT JOIN document_types k ON k.id = g.document_type_id`

func scanGap(row scanner) (*Gap, error) {
	var (
		g              Gap
		data           string
		snooze, resolv nullTime
		first, last    nullTime
	)
	if err := row.Scan(&g.ID, &g.Kind, &g.DedupeKey, &g.Title, &g.Summary, &g.CorrespondentID, &g.Correspondent, &g.DocumentTypeID, &g.KindName,
		&g.Cadence, &g.PeriodLabel, &g.ExpectedDate, &g.Status, &snooze, &data, &first, &last, &resolv); err != nil {
		return nil, mapErr(err)
	}
	g.Data = json.RawMessage(data)
	if !json.Valid(g.Data) {
		g.Data = json.RawMessage(`{}`)
	}
	g.SnoozedUntil, g.ResolvedAt = snooze.ptr(), resolv.ptr()
	g.FirstSeenAt, g.LastSeenAt = first.Time, last.Time
	return &g, nil
}

// GapInput is what a detection run knows about a gap.
type GapInput struct {
	Kind            string
	DedupeKey       string
	Title           string
	Summary         string
	CorrespondentID string
	DocumentTypeID  string
	Cadence         string
	PeriodLabel     string
	ExpectedDate    string
	Data            json.RawMessage
}

// parseDayPrefix reads the YYYY-MM-DD at the start of a date or timestamp.
func parseDayPrefix(v string) (time.Time, bool) {
	v = strings.TrimSpace(v)
	if len(v) < 10 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", v[:10])
	return t, err == nil
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ListGaps returns every gap, newest first. Callers filter by status.
func (s *Store) ListGaps(ctx context.Context) ([]*Gap, error) {
	rows, err := s.r.query(ctx, `SELECT `+gapCols+gapFrom+` ORDER BY g.first_seen_at DESC, g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Gap{}
	for rows.Next() {
		g, err := scanGap(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// GetGap returns one gap.
func (s *Store) GetGap(ctx context.Context, id string) (*Gap, error) {
	return scanGap(s.r.queryRow(ctx, `SELECT `+gapCols+gapFrom+` WHERE g.id = ?`, id))
}

// GapByKey returns the gap with a dedupe key, or ErrNotFound.
func (s *Store) GapByKey(ctx context.Context, key string) (*Gap, error) {
	return scanGap(s.r.queryRow(ctx, `SELECT `+gapCols+gapFrom+` WHERE g.dedupe_key = ?`, key))
}

// InsertGap stores a newly detected gap as open.
func (s *Store) InsertGap(ctx context.Context, in GapInput) (*Gap, error) {
	id := NewID()
	t := s.ts(now())
	data := in.Data
	if len(data) == 0 {
		data = json.RawMessage(`{}`)
	}
	if _, err := s.r.exec(ctx, `INSERT INTO series_gaps (id, kind, dedupe_key, title, summary, correspondent_id, document_type_id, cadence,
		period_label, expected_date, status, data, first_seen_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'open', ?, ?, ?)`,
		id, in.Kind, in.DedupeKey, in.Title, in.Summary, nilIfEmpty(in.CorrespondentID), nilIfEmpty(in.DocumentTypeID), in.Cadence,
		in.PeriodLabel, nilIfEmpty(in.ExpectedDate), string(data), t, t); err != nil {
		return nil, mapErr(err)
	}
	return s.GetGap(ctx, id)
}

// RefreshGap updates the descriptive fields of an existing gap. When reopen
// is true the gap goes back to open (a new period went missing or a resolved
// gap came back).
func (s *Store) RefreshGap(ctx context.Context, id string, in GapInput, reopen bool) error {
	data := in.Data
	if len(data) == 0 {
		data = json.RawMessage(`{}`)
	}
	q := `UPDATE series_gaps SET title = ?, summary = ?, cadence = ?, period_label = ?, expected_date = ?, data = ?, last_seen_at = ?`
	args := []any{in.Title, in.Summary, in.Cadence, in.PeriodLabel, nilIfEmpty(in.ExpectedDate), string(data), s.ts(now())}
	if reopen {
		q += `, status = 'open', snoozed_until = NULL, resolved_at = NULL`
	}
	_, err := s.r.exec(ctx, q+` WHERE id = ?`, append(args, id)...)
	return mapErr(err)
}

// SetGapStatus changes a gap's status. until applies to snoozes.
func (s *Store) SetGapStatus(ctx context.Context, id, status string, until *time.Time) error {
	var snooze any
	if until != nil {
		snooze = s.ts(*until)
	}
	var resolved any
	if status == GapResolved {
		resolved = s.ts(now())
	}
	return affected(s.r.exec(ctx, `UPDATE series_gaps SET status = ?, snoozed_until = ?, resolved_at = ? WHERE id = ?`, status, snooze, resolved, id))
}

// ResolveGapsExcept marks open and snoozed gaps whose dedupe key is not in
// keep as resolved, because the missing documents have since appeared. It
// returns how many were resolved.
func (s *Store) ResolveGapsExcept(ctx context.Context, keep map[string]bool) (int, error) {
	rows, err := s.r.query(ctx, `SELECT id, dedupe_key FROM series_gaps WHERE status IN ('open', 'snoozed')`)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id, key string
		if err := rows.Scan(&id, &key); err != nil {
			rows.Close()
			return 0, err
		}
		if !keep[key] {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := s.SetGapStatus(ctx, id, GapResolved, nil); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// CountResolvedGaps counts gaps resolved between from (inclusive) and to (exclusive).
func (s *Store) CountResolvedGaps(ctx context.Context, from, to time.Time) (int, error) {
	var n int
	err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM series_gaps WHERE status = 'resolved' AND resolved_at >= ? AND resolved_at < ?`,
		s.ts(from), s.ts(to)).Scan(&n)
	return n, mapErr(err)
}

// GapDoc is a live document with a From, for series detection.
type GapDoc struct {
	ID              string
	Title           string
	CorrespondentID string
	Correspondent   string
	KindID          string
	Kind            string
	Date            time.Time // document date, else the day it was added
}

// GapDocuments lists live, ready documents that have a From.
func (s *Store) GapDocuments(ctx context.Context) ([]GapDoc, error) {
	rows, err := s.r.query(ctx, `SELECT d.id, d.title, d.correspondent_id, c.name, COALESCE(d.document_type_id, ''), COALESCE(k.name, ''), d.document_date, d.created_at
		FROM documents d JOIN correspondents c ON c.id = d.correspondent_id LEFT JOIN document_types k ON k.id = d.document_type_id
		WHERE d.deleted_at IS NULL AND d.status = 'ready' AND d.sensitivity = 'normal'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GapDoc
	for rows.Next() {
		var (
			g       GapDoc
			docDate *string
			created nullTime
		)
		if err := rows.Scan(&g.ID, &g.Title, &g.CorrespondentID, &g.Correspondent, &g.KindID, &g.Kind, &docDate, &created); err != nil {
			return nil, err
		}
		g.Date = created.Time
		if docDate != nil {
			if t, ok := parseDayPrefix(*docDate); ok {
				g.Date = t
			}
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// GapExpiry is a date field value, for renewal detection.
type GapExpiry struct {
	GapDoc
	FieldKey  string
	FieldName string
	Expiry    time.Time
}

// GapExpiries lists date custom field values of live documents (the caller
// keeps those that look like expiries).
func (s *Store) GapExpiries(ctx context.Context) ([]GapExpiry, error) {
	rows, err := s.r.query(ctx, `SELECT d.id, d.title, COALESCE(d.correspondent_id, ''), COALESCE(c.name, ''), COALESCE(d.document_type_id, ''), COALESCE(k.name, ''),
			d.document_date, d.created_at, f.key, f.name, v.value_date
		FROM document_field_values v
		JOIN field_definitions f ON f.id = v.field_id AND f.type = 'date'
		JOIN documents d ON d.id = v.document_id
		LEFT JOIN correspondents c ON c.id = d.correspondent_id
		LEFT JOIN document_types k ON k.id = d.document_type_id
		WHERE d.deleted_at IS NULL AND d.status = 'ready' AND v.value_date IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GapExpiry
	for rows.Next() {
		var (
			e       GapExpiry
			docDate *string
			created nullTime
			val     string
		)
		if err := rows.Scan(&e.ID, &e.Title, &e.CorrespondentID, &e.Correspondent, &e.KindID, &e.Kind, &docDate, &created, &e.FieldKey, &e.FieldName, &val); err != nil {
			return nil, err
		}
		e.Date = created.Time
		if docDate != nil {
			if t, ok := parseDayPrefix(*docDate); ok {
				e.Date = t
			}
		}
		t, ok := parseDayPrefix(val)
		if !ok {
			continue
		}
		e.Expiry = t
		out = append(out, e)
	}
	return out, rows.Err()
}
