package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

// Retention actions and bases.
const (
	RetentionTrash  = "trash"
	RetentionReview = "review"
	RetentionNotify = "notify"

	RetentionBasisDocumentDate = "documentDate"
	RetentionBasisAdded        = "added"
)

// ValidRetentionAction reports whether v is a known action.
func ValidRetentionAction(v string) bool {
	return v == RetentionTrash || v == RetentionReview || v == RetentionNotify
}

// ValidRetentionBasis reports whether v is a known date basis.
func ValidRetentionBasis(v string) bool {
	return v == RetentionBasisDocumentDate || v == RetentionBasisAdded
}

// RetentionPolicy is the retention rule and paper default of one Kind.
// KeepYears 0 means "no retention rule", only the paper default applies.
type RetentionPolicy struct {
	ID             string    `json:"id"`
	DocumentTypeID string    `json:"kindId"`
	KindName       string    `json:"kindName"`
	KeepYears      int       `json:"keepYears"`
	Basis          string    `json:"basis"`
	Action         string    `json:"action"`
	PaperDefault   string    `json:"paperDefault"`
	Note           string    `json:"note"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

const retentionPolicyCols = `rp.id, rp.document_type_id, dt.name, rp.keep_years, rp.basis, rp.action, rp.paper_default, rp.note, rp.created_at, rp.updated_at`

func scanRetentionPolicy(row interface{ Scan(...any) error }) (*RetentionPolicy, error) {
	var (
		p      RetentionPolicy
		ca, ua nullTime
	)
	if err := row.Scan(&p.ID, &p.DocumentTypeID, &p.KindName, &p.KeepYears, &p.Basis, &p.Action, &p.PaperDefault, &p.Note, &ca, &ua); err != nil {
		return nil, mapErr(err)
	}
	p.CreatedAt, p.UpdatedAt = ca.Time, ua.Time
	return &p, nil
}

// ListRetentionPolicies returns every policy with its Kind name.
func (s *Store) ListRetentionPolicies(ctx context.Context) ([]*RetentionPolicy, error) {
	rows, err := s.r.query(ctx, `SELECT `+retentionPolicyCols+` FROM retention_policies rp
		JOIN document_types dt ON dt.id = rp.document_type_id ORDER BY lower(dt.name)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*RetentionPolicy{}
	for rows.Next() {
		p, err := scanRetentionPolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetRetentionPolicy returns the policy of a Kind.
func (s *Store) GetRetentionPolicy(ctx context.Context, kindID string) (*RetentionPolicy, error) {
	return scanRetentionPolicy(s.r.queryRow(ctx, `SELECT `+retentionPolicyCols+` FROM retention_policies rp
		JOIN document_types dt ON dt.id = rp.document_type_id WHERE rp.document_type_id = ?`, kindID))
}

// PutRetentionPolicy creates or replaces the policy of a Kind.
func (s *Store) PutRetentionPolicy(ctx context.Context, p RetentionPolicy) (*RetentionPolicy, error) {
	if p.KeepYears < 0 || p.KeepYears > 200 {
		return nil, fmt.Errorf("%w: keep years must be between 0 and 200", ErrInvalidInput)
	}
	if p.Basis == "" {
		p.Basis = RetentionBasisDocumentDate
	}
	if p.Action == "" {
		p.Action = RetentionReview
	}
	if !ValidRetentionBasis(p.Basis) {
		return nil, fmt.Errorf("%w: basis must be documentDate or added", ErrInvalidInput)
	}
	if !ValidRetentionAction(p.Action) {
		return nil, fmt.Errorf("%w: action must be trash, review or notify", ErrInvalidInput)
	}
	if p.PaperDefault != "" && !ValidPaper(p.PaperDefault) {
		return nil, fmt.Errorf("%w: unknown paper status", ErrInvalidInput)
	}
	p.Note = strings.TrimSpace(p.Note)
	if len(p.Note) > 500 {
		return nil, fmt.Errorf("%w: note is too long", ErrInvalidInput)
	}
	if _, err := s.GetEntity(ctx, DocumentTypes, p.DocumentTypeID); err != nil {
		return nil, err
	}
	t := s.ts(now())
	_, err := s.r.exec(ctx, `INSERT INTO retention_policies (id, document_type_id, keep_years, basis, action, paper_default, note, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (document_type_id) DO UPDATE SET keep_years = EXCLUDED.keep_years, basis = EXCLUDED.basis, action = EXCLUDED.action,
			paper_default = EXCLUDED.paper_default, note = EXCLUDED.note, updated_at = EXCLUDED.updated_at`,
		NewID(), p.DocumentTypeID, p.KeepYears, p.Basis, p.Action, p.PaperDefault, p.Note, t, t)
	if err != nil {
		return nil, mapErr(err)
	}
	return s.GetRetentionPolicy(ctx, p.DocumentTypeID)
}

// DeleteRetentionPolicy removes the policy of a Kind (and thereby its paper
// default).
func (s *Store) DeleteRetentionPolicy(ctx context.Context, kindID string) error {
	return affected(s.r.exec(ctx, `DELETE FROM retention_policies WHERE document_type_id = ?`, kindID))
}

// RetentionCandidate is a live document whose retention period has passed.
type RetentionCandidate struct {
	DocumentID string `json:"documentId"`
	Title      string `json:"title"`
	KindID     string `json:"kindId"`
	KindName   string `json:"kindName"`
	PolicyID   string `json:"policyId"`
	Action     string `json:"action"`
	BasisDate  string `json:"basisDate"`
	DueOn      string `json:"dueOn"`
	KeepYears  int    `json:"keepYears"`
}

// RetentionCandidates returns up to limit documents of policy p that are due
// on or before today and have not been flagged yet, plus the total count.
func (s *Store) RetentionCandidates(ctx context.Context, p RetentionPolicy, today time.Time, limit int) ([]RetentionCandidate, int, error) {
	if p.KeepYears <= 0 {
		return nil, 0, nil
	}
	cutoff := today.AddDate(-p.KeepYears, 0, 0)
	cutoffDay := cutoff.Format("2006-01-02")
	cond := `d.created_at <= ?`
	args := []any{p.DocumentTypeID, s.ts(cutoff)}
	if p.Basis != RetentionBasisAdded {
		cond = `((d.document_date IS NOT NULL AND d.document_date <> '' AND d.document_date <= ?)
			OR ((d.document_date IS NULL OR d.document_date = '') AND d.created_at <= ?))`
		args = []any{p.DocumentTypeID, cutoffDay, s.ts(cutoff)}
	}
	// The daily job runs as the system and sees everything; user-facing calls
	// (the preview) only list what the signed-in viewer may see.
	vis := access.FromContext(ctx).DocSearch("d")
	from := ` FROM documents d LEFT JOIN retention_flags f ON f.document_id = d.id
		WHERE d.deleted_at IS NULL AND d.document_type_id = ? AND f.document_id IS NULL AND ` + cond + ` AND ` + vis.SQL
	args = append(args, vis.Args...)
	var total int
	if err := s.r.queryRow(ctx, `SELECT COUNT(*)`+from, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if limit <= 0 {
		return nil, total, nil
	}
	rows, err := s.r.query(ctx, `SELECT d.id, d.title, d.document_date, d.created_at`+from+` ORDER BY d.created_at, d.id LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []RetentionCandidate
	for rows.Next() {
		var (
			c    RetentionCandidate
			date *string
			ct   nullTime
		)
		if err := rows.Scan(&c.DocumentID, &c.Title, &date, &ct); err != nil {
			return nil, 0, err
		}
		basis := ct.Time
		if p.Basis != RetentionBasisAdded && date != nil && *date != "" {
			if t, err := time.Parse("2006-01-02", *date); err == nil {
				basis = t
			}
		}
		c.BasisDate = basis.Format("2006-01-02")
		c.DueOn = basis.AddDate(p.KeepYears, 0, 0).Format("2006-01-02")
		c.KindID, c.KindName, c.PolicyID, c.Action, c.KeepYears = p.DocumentTypeID, p.KindName, p.ID, p.Action, p.KeepYears
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// RetentionFlag marks a document the retention job already acted on.
type RetentionFlag struct {
	DocumentID string    `json:"documentId"`
	Title      string    `json:"title"`
	KindName   string    `json:"kindName"`
	Action     string    `json:"action"`
	DueOn      string    `json:"dueOn"`
	FlaggedAt  time.Time `json:"flaggedAt"`
}

// SetRetentionFlag records that a document was handled by the retention job.
func (s *Store) SetRetentionFlag(ctx context.Context, docID, policyID, action, dueOn string) error {
	_, err := s.r.exec(ctx, `INSERT INTO retention_flags (document_id, policy_id, action, due_on, flagged_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (document_id) DO UPDATE SET policy_id = EXCLUDED.policy_id, action = EXCLUDED.action, due_on = EXCLUDED.due_on, flagged_at = EXCLUDED.flagged_at`,
		docID, nullableID(policyID), action, dueOn, s.ts(now()))
	return mapErr(err)
}

// RetentionKept is the flag action of a document the user decided to keep.
const RetentionKept = "kept"

// KeepRetentionFlag records the decision to keep a flagged document. The flag
// stays so the daily job does not raise it again.
func (s *Store) KeepRetentionFlag(ctx context.Context, docID string) error {
	return affected(s.r.exec(ctx, `UPDATE retention_flags SET action = ? WHERE document_id = ?`, RetentionKept, docID))
}

// ListRetentionFlags returns flagged documents that are still live, newest first.
func (s *Store) ListRetentionFlags(ctx context.Context, limit int) ([]RetentionFlag, error) {
	if limit <= 0 {
		limit = 100
	}
	vis := access.FromContext(ctx).DocSearch("d")
	rows, err := s.r.query(ctx, `SELECT f.document_id, d.title, COALESCE(dt.name, ''), f.action, f.due_on, f.flagged_at
		FROM retention_flags f JOIN documents d ON d.id = f.document_id LEFT JOIN document_types dt ON dt.id = d.document_type_id
		WHERE d.deleted_at IS NULL AND f.action <> 'kept' AND `+vis.SQL+` ORDER BY f.flagged_at DESC, f.document_id LIMIT ?`, append(vis.Args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RetentionFlag{}
	for rows.Next() {
		var (
			f  RetentionFlag
			ft nullTime
		)
		if err := rows.Scan(&f.DocumentID, &f.Title, &f.KindName, &f.Action, &f.DueOn, &ft); err != nil {
			return nil, err
		}
		f.FlaggedAt = ft.Time
		out = append(out, f)
	}
	return out, rows.Err()
}

func nullableID(id string) any {
	if id == "" {
		return nil
	}
	return id
}
