package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/crate-docs/crate/internal/access"
)

// Paper (shred-safety) statuses. A document's own PaperStatus overrides the
// default of its Kind; "" means "follow the Kind".
const (
	PaperShredOK      = "shred_ok"
	PaperKeepOriginal = "keep_original"
	PaperUnknown      = "unknown"
)

// ValidPaper reports whether v is an accepted explicit paper status.
func ValidPaper(v string) bool {
	return v == PaperShredOK || v == PaperKeepOriginal || v == PaperUnknown
}

// paperExpr is the effective paper status: the document's own value, else
// its Kind's default, else unknown.
const paperExpr = `COALESCE(NULLIF(d.paper_status, ''), NULLIF((SELECT rp.paper_default FROM retention_policies rp
	WHERE rp.document_type_id = d.document_type_id), ''), 'unknown')`

// loadCapture fills the capture fields (clip source, location, paper status)
// on docs.
func (s *Store) loadCapture(ctx context.Context, docs []*Document) error {
	if len(docs) == 0 {
		return nil
	}
	byID := make(map[string]*Document, len(docs))
	ids := make([]any, 0, len(docs))
	for _, d := range docs {
		byID[d.ID] = d
		ids = append(ids, d.ID)
	}
	rows, err := s.r.query(ctx, `SELECT d.id, d.source_url, d.location, d.paper_status, `+paperExpr+`
		FROM documents d WHERE d.id IN (`+placeholders(len(ids))+`)`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, src, loc, paper, eff string
		if err := rows.Scan(&id, &src, &loc, &paper, &eff); err != nil {
			return err
		}
		if d := byID[id]; d != nil {
			d.SourceURL, d.Location, d.PaperStatus, d.Paper = src, loc, paper, eff
		}
	}
	return rows.Err()
}

// applyCaptureFilter adds location and paper-status conditions.
func (s *Store) applyCaptureFilter(w *where, f OrgFilter) {
	if loc := strings.TrimSpace(f.Location); loc != "" {
		w.add(`(lower(d.location) = lower(?) OR lower(d.location) LIKE lower(?) || ' > %' ESCAPE '\')`, loc, escapeLike(loc))
	}
	if f.PaperStatus != "" {
		w.add(paperExpr+" = ?", f.PaperStatus)
	}
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ValidLocation trims and validates a physical location name.
func ValidLocation(v string) (string, error) {
	v = strings.Join(strings.Fields(v), " ")
	if utf8.RuneCountInString(v) > 120 {
		return "", fmt.Errorf("%w: location is too long (max 120 characters)", ErrInvalidInput)
	}
	return v, nil
}

// capturePatchSets appends the SET clauses for location, paper status and
// source URL of a document PATCH.
func capturePatchSets(ctx context.Context, r runner, p OrgPatch, sets []string, args []any) ([]string, []any, error) {
	if p.Location.Set {
		loc := ""
		if p.Location.Value != nil {
			var err error
			if loc, err = ValidLocation(*p.Location.Value); err != nil {
				return nil, nil, err
			}
		}
		sets, args = append(sets, "location = ?"), append(args, loc)
		if loc != "" {
			if err := ensureLocation(ctx, r, loc); err != nil {
				return nil, nil, err
			}
		}
	}
	if p.PaperStatus.Set {
		v := ""
		if p.PaperStatus.Value != nil {
			v = strings.TrimSpace(*p.PaperStatus.Value)
		}
		if v != "" && !ValidPaper(v) {
			return nil, nil, fmt.Errorf("%w: paperStatus must be shred_ok, keep_original, unknown or empty", ErrInvalidInput)
		}
		sets, args = append(sets, "paper_status = ?"), append(args, v)
	}
	if p.SourceURL.Set {
		v := ""
		if p.SourceURL.Value != nil {
			v = strings.TrimSpace(*p.SourceURL.Value)
		}
		sets, args = append(sets, "source_url = ?"), append(args, v)
	}
	return sets, args, nil
}

// bulkCapture implements the setLocation and setPaperStatus bulk actions.
func bulkCapture(ctx context.Context, s *Store, r runner, b BulkAction, t any, updated *int) error {
	in := placeholders(len(b.IDs))
	edit := access.FromContext(ctx).DocEdit("documents")
	live := ` WHERE deleted_at IS NULL AND ` + edit.SQL + ` AND id IN (` + in + `)`
	var (
		col string
		val string
	)
	switch b.Action {
	case "setLocation":
		col = "location"
		if b.Location != nil {
			var err error
			if val, err = ValidLocation(*b.Location); err != nil {
				return err
			}
		}
		if val != "" {
			if err := ensureLocation(ctx, r, val); err != nil {
				return err
			}
		}
	case "setPaperStatus":
		col = "paper_status"
		if b.PaperStatus != nil {
			val = strings.TrimSpace(*b.PaperStatus)
		}
		if val != "" && !ValidPaper(val) {
			return fmt.Errorf("%w: paperStatus must be shred_ok, keep_original, unknown or empty", ErrInvalidInput)
		}
	}
	res, err := r.exec(ctx, `UPDATE documents SET `+col+` = ?, updated_at = ?`+live, append(append([]any{val, t}, edit.Args...), toAny(b.IDs)...)...)
	if err != nil {
		return mapErr(err)
	}
	n, _ := res.RowsAffected()
	*updated = int(n)
	return nil
}

// --- locations ---

// Location is an entry of the managed list of physical locations.
type Location struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	DocumentCount int       `json:"documentCount"`
	CreatedAt     time.Time `json:"createdAt"`
}

func ensureLocation(ctx context.Context, r runner, name string) error {
	var n int
	if err := r.queryRow(ctx, `SELECT COUNT(*) FROM locations WHERE lower(name) = lower(?)`, name).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err := r.exec(ctx, `INSERT INTO locations (id, name, created_at) VALUES (?, ?, ?)`, NewID(), name, tsFor(r.d, now()))
	return mapErr(err)
}

// EnsureLocation adds name to the managed list when it is not there yet.
func (s *Store) EnsureLocation(ctx context.Context, name string) error {
	name, err := ValidLocation(name)
	if err != nil || name == "" {
		return err
	}
	return ensureLocation(ctx, s.r, name)
}

// ListLocations returns the managed locations with document counts, most
// used first when q is empty, filtered by substring otherwise.
func (s *Store) ListLocations(ctx context.Context, q string) ([]*Location, error) {
	query := `SELECT l.id, l.name, l.created_at,
		(SELECT COUNT(*) FROM documents d WHERE d.deleted_at IS NULL AND lower(d.location) = lower(l.name)) FROM locations l`
	var args []any
	if q = strings.TrimSpace(q); q != "" {
		query += ` WHERE lower(l.name) LIKE '%' || lower(?) || '%' ESCAPE '\'`
		args = append(args, escapeLike(q))
	}
	rows, err := s.r.query(ctx, query+` ORDER BY lower(l.name)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Location{}
	for rows.Next() {
		var (
			l  Location
			ct nullTime
		)
		if err := rows.Scan(&l.ID, &l.Name, &ct, &l.DocumentCount); err != nil {
			return nil, err
		}
		l.CreatedAt = ct.Time
		out = append(out, &l)
	}
	return out, rows.Err()
}

// CreateLocation adds a location to the managed list.
func (s *Store) CreateLocation(ctx context.Context, name string) (*Location, error) {
	name, err := ValidLocation(name)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	id := NewID()
	if _, err := s.r.exec(ctx, `INSERT INTO locations (id, name, created_at) VALUES (?, ?, ?)`, id, name, s.ts(now())); err != nil {
		return nil, mapErr(err)
	}
	return s.GetLocation(ctx, id)
}

// GetLocation returns one managed location.
func (s *Store) GetLocation(ctx context.Context, id string) (*Location, error) {
	var (
		l  Location
		ct nullTime
	)
	err := s.r.queryRow(ctx, `SELECT l.id, l.name, l.created_at,
		(SELECT COUNT(*) FROM documents d WHERE d.deleted_at IS NULL AND lower(d.location) = lower(l.name)) FROM locations l WHERE l.id = ?`, id).
		Scan(&l.ID, &l.Name, &ct, &l.DocumentCount)
	if err != nil {
		return nil, mapErr(err)
	}
	l.CreatedAt = ct.Time
	return &l, nil
}

// RenameLocation renames a location and every document that uses it.
func (s *Store) RenameLocation(ctx context.Context, id, name string) (*Location, error) {
	name, err := ValidLocation(name)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	err = s.tx(ctx, func(r runner) error {
		var old string
		if err := r.queryRow(ctx, `SELECT name FROM locations WHERE id = ?`, id).Scan(&old); err != nil {
			return mapErr(err)
		}
		if _, err := r.exec(ctx, `UPDATE locations SET name = ? WHERE id = ?`, name, id); err != nil {
			return mapErr(err)
		}
		_, err := r.exec(ctx, `UPDATE documents SET location = ?, updated_at = ? WHERE lower(location) = lower(?)`, name, tsFor(r.d, now()), old)
		return mapErr(err)
	})
	if err != nil {
		return nil, err
	}
	return s.GetLocation(ctx, id)
}

// DeleteLocation removes a location from the managed list. Documents keep
// their text; the name simply stops being suggested.
func (s *Store) DeleteLocation(ctx context.Context, id string) error {
	return affected(s.r.exec(ctx, `DELETE FROM locations WHERE id = ?`, id))
}

// --- archive serial numbers ---

// NextFreeASN returns one more than the highest archive serial number.
func (s *Store) NextFreeASN(ctx context.Context) (int64, error) {
	var n int64
	if err := s.r.queryRow(ctx, `SELECT COALESCE(MAX(asn), 0) FROM documents`).Scan(&n); err != nil {
		return 0, err
	}
	return n + 1, nil
}

// FreeASNs returns up to limit unused numbers starting at from.
func (s *Store) FreeASNs(ctx context.Context, from int64, limit int) ([]int64, error) {
	if from < 1 {
		from = 1
	}
	rows, err := s.r.query(ctx, `SELECT asn FROM documents WHERE asn >= ? AND asn < ? ORDER BY asn`, from, from+int64(limit)*4+1000)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	used := map[int64]bool{}
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		used[n] = true
	}
	out := make([]int64, 0, limit)
	for n := from; len(out) < limit; n++ {
		if !used[n] {
			out = append(out, n)
		}
	}
	return out, rows.Err()
}

// AssignNextASN gives the document the next free archive serial number
// unless it already has one. It retries when another writer wins the race.
func (s *Store) AssignNextASN(ctx context.Context, docID string) (int64, error) {
	for range 5 {
		next, err := s.NextFreeASN(ctx)
		if err != nil {
			return 0, err
		}
		res, err := s.r.exec(ctx, `UPDATE documents SET asn = ?, updated_at = ? WHERE id = ? AND asn IS NULL`, next, s.ts(now()), docID)
		if err != nil {
			if errors.Is(mapErr(err), ErrConflict) {
				continue
			}
			return 0, mapErr(err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			var cur *int64
			if err := s.r.queryRow(ctx, `SELECT asn FROM documents WHERE id = ?`, docID).Scan(&cur); err != nil {
				return 0, mapErr(err)
			}
			if cur != nil {
				return *cur, nil
			}
			continue
		}
		return next, nil
	}
	return 0, fmt.Errorf("%w: could not reserve an archive serial number", ErrConflict)
}

// DocumentByASN returns the live document with the archive serial number.
func (s *Store) DocumentByASN(ctx context.Context, asn int64) (*Document, error) {
	vis := access.FromContext(ctx).DocView("d")
	d, err := scanDocument(ctx, s.r.queryRow(ctx, `SELECT `+docCols+` FROM documents d WHERE d.asn = ? AND d.deleted_at IS NULL AND `+vis.SQL, append([]any{asn}, vis.Args...)...))
	if err != nil {
		return nil, err
	}
	if err := s.loadTags(ctx, []*Document{d}); err != nil {
		return nil, err
	}
	return d, nil
}
