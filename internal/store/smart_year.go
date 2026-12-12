package store

import (
	"context"
	"fmt"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

// YearDoc is what the year in review needs to know about one document.
type YearDoc struct {
	ID     string
	Title  string
	Sender string
	Kind   string
	Tags   []string
	// Added is when the document came into the archive.
	Added time.Time
	// Date is the document date, else the day it was added.
	Date time.Time
	// Spend is the largest money field of the document, by currency.
	Spend map[string]float64
}

// YearDocuments lists the live documents the viewer can see that were added
// in year or are dated in it. Documents excluded from AI are included: the
// review only counts, it never sends text to a model.
func (s *Store) YearDocuments(ctx context.Context, year int) ([]*YearDoc, error) {
	// Sensitive and secret documents are left out: the top lists show titles
	// and senders, and a recap is the kind of page people show to others.
	vis := access.FromContext(ctx).DocView("d")
	vis.SQL += " AND d.sensitivity = 'normal'"
	from := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(1, 0, 0)
	// Dated documents may have been added in any year, so the filter covers both.
	scope := ` FROM documents d WHERE d.deleted_at IS NULL AND d.status = 'ready' AND ` + vis.SQL + `
		AND ((d.created_at >= ? AND d.created_at < ?) OR (d.document_date >= ? AND d.document_date < ?))`
	scopeArgs := append(append([]any{}, vis.Args...), s.ts(from), s.ts(to),
		from.Format("2006-01-02"), to.Format("2006-01-02"))

	rows, err := s.r.query(ctx, `SELECT d.id, d.title, COALESCE((SELECT c.name FROM correspondents c WHERE c.id = d.correspondent_id), ''),
		COALESCE((SELECT k.name FROM document_types k WHERE k.id = d.document_type_id), ''), d.document_date, d.created_at`+scope+` ORDER BY d.id`, scopeArgs...)
	if err != nil {
		return nil, err
	}
	byID := map[string]*YearDoc{}
	var order []*YearDoc
	for rows.Next() {
		var (
			d       YearDoc
			docDate *string
			created nullTime
		)
		if err := rows.Scan(&d.ID, &d.Title, &d.Sender, &d.Kind, &docDate, &created); err != nil {
			rows.Close()
			return nil, err
		}
		d.Added, d.Date = created.Time, created.Time
		if docDate != nil {
			if t, ok := parseDayPrefix(*docDate); ok {
				d.Date = t
			}
		}
		byID[d.ID] = &d
		order = append(order, &d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(order) == 0 {
		return order, nil
	}

	each := func(q string, fn func(row scanner) error) error {
		rows, err := s.r.query(ctx, q, scopeArgs...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := fn(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	if err := each(`SELECT dt.document_id, t.name FROM document_tags dt JOIN tags t ON t.id = dt.tag_id WHERE dt.document_id IN (SELECT d.id`+scope+`)`, func(r scanner) error {
		var id, name string
		if err := r.Scan(&id, &name); err != nil {
			return err
		}
		if d := byID[id]; d != nil {
			d.Tags = append(d.Tags, name)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("year tags: %w", err)
	}
	if err := each(`SELECT v.document_id, COALESCE(v.value_text, ''), v.value_number
		FROM document_field_values v JOIN field_definitions f ON f.id = v.field_id AND f.type = 'money'
		WHERE v.value_number IS NOT NULL AND v.document_id IN (SELECT d.id`+scope+`)`, func(r scanner) error {
		var (
			id, cur string
			amount  float64
		)
		if err := r.Scan(&id, &cur, &amount); err != nil {
			return err
		}
		d := byID[id]
		if d == nil {
			return nil
		}
		if d.Spend == nil {
			d.Spend = map[string]float64{}
		}
		// A document can carry several money fields (total, tax, deposit);
		// counting the largest avoids adding the same purchase twice.
		if amount > d.Spend[cur] {
			d.Spend[cur] = amount
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("year spend: %w", err)
	}
	return order, nil
}
