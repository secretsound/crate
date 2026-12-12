package automation

import (
	"context"
	"encoding/json"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// repo persists rules, runs and scheduling state.
type repo struct {
	st *store.Store
}

const ruleCols = `id, name, description, enabled, trigger_type, trigger_config, conditions, actions, created_by, created_at, updated_at,
	last_run_at, last_run_status`

func scanRule(row interface{ Scan(...any) error }) (*Rule, error) {
	var (
		r                 Rule
		trigType          string
		trig, cond, acts  string
		ct, ut, lastRunAt store.NullTime
	)
	if err := row.Scan(&r.ID, &r.Name, &r.Description, &r.Enabled, &trigType, &trig, &cond, &acts, &r.CreatedBy, &ct, &ut,
		&lastRunAt, &r.LastRunStatus); err != nil {
		return nil, store.MapErr(err)
	}
	_ = json.Unmarshal([]byte(trig), &r.Trigger)
	r.Trigger.Type = trigType
	_ = json.Unmarshal([]byte(cond), &r.Conditions)
	_ = json.Unmarshal([]byte(acts), &r.Actions)
	if r.Actions == nil {
		r.Actions = []Action{}
	}
	r.CreatedAt, r.UpdatedAt, r.LastRunAt = ct.Time, ut.Time, lastRunAt.Ptr()
	return &r, nil
}

func (p *repo) list(ctx context.Context) ([]*Rule, error) {
	return p.query(ctx, `SELECT `+ruleCols+` FROM automation_rules ORDER BY position, created_at, id`)
}

func (p *repo) enabledByTrigger(ctx context.Context, typ string) ([]*Rule, error) {
	return p.query(ctx, `SELECT `+ruleCols+` FROM automation_rules WHERE trigger_type = ? AND enabled = ? ORDER BY position, created_at, id`, typ, true)
}

func (p *repo) query(ctx context.Context, q string, args ...any) ([]*Rule, error) {
	rows, err := p.st.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Rule{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *repo) get(ctx context.Context, id string) (*Rule, error) {
	return scanRule(p.st.QueryRow(ctx, `SELECT `+ruleCols+` FROM automation_rules WHERE id = ?`, id))
}

func encodeRule(r *Rule) (trig, cond, acts string) {
	t := r.Trigger
	t.Type = ""
	tb, _ := json.Marshal(t)
	cb, _ := json.Marshal(r.Conditions)
	ab, _ := json.Marshal(r.Actions)
	return string(tb), string(cb), string(ab)
}

func (p *repo) create(ctx context.Context, r *Rule) error {
	trig, cond, acts := encodeRule(r)
	t := time.Now().UTC()
	var pos int
	_ = p.st.QueryRow(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM automation_rules`).Scan(&pos)
	_, err := p.st.Exec(ctx, `INSERT INTO automation_rules (id, name, description, enabled, trigger_type, trigger_config, conditions, actions,
		position, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Name, r.Description, r.Enabled, r.Trigger.Type, trig, cond, acts, pos, r.CreatedBy, p.st.TS(t), p.st.TS(t))
	return err
}

func (p *repo) update(ctx context.Context, r *Rule) error {
	trig, cond, acts := encodeRule(r)
	return store.Affected(p.st.Exec(ctx, `UPDATE automation_rules SET name = ?, description = ?, enabled = ?, trigger_type = ?, trigger_config = ?,
		conditions = ?, actions = ?, updated_at = ? WHERE id = ?`,
		r.Name, r.Description, r.Enabled, r.Trigger.Type, trig, cond, acts, p.st.TS(time.Now()), r.ID))
}

func (p *repo) delete(ctx context.Context, id string) error {
	return store.Affected(p.st.Exec(ctx, `DELETE FROM automation_rules WHERE id = ?`, id))
}

func (p *repo) recordRun(ctx context.Context, run *Run) error {
	acts, _ := json.Marshal(run.Actions)
	if _, err := p.st.Exec(ctx, `INSERT INTO automation_runs (id, rule_id, document_id, trigger, status, error, actions, duration_ms, depth, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, run.ID, run.RuleID, run.DocumentID, run.Trigger, run.Status, run.Error, string(acts),
		run.DurationMs, run.Depth, p.st.TS(run.CreatedAt)); err != nil {
		return err
	}
	_, err := p.st.Exec(ctx, `UPDATE automation_rules SET last_run_at = ?, last_run_status = ? WHERE id = ?`,
		p.st.TS(run.CreatedAt), run.Status, run.RuleID)
	return err
}

func (p *repo) runs(ctx context.Context, ruleID string, limit int) ([]Run, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := p.st.Query(ctx, `SELECT r.id, r.rule_id, r.document_id, r.trigger, r.status, r.error, r.actions, r.duration_ms, r.depth, r.created_at,
		COALESCE(d.title, '') FROM automation_runs r LEFT JOIN documents d ON d.id = r.document_id
		WHERE r.rule_id = ? ORDER BY r.created_at DESC, r.id DESC LIMIT ?`, ruleID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		var (
			run  Run
			acts string
			ct   store.NullTime
		)
		if err := rows.Scan(&run.ID, &run.RuleID, &run.DocumentID, &run.Trigger, &run.Status, &run.Error, &acts, &run.DurationMs,
			&run.Depth, &ct, &run.DocumentTitle); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(acts), &run.Actions)
		if run.Actions == nil {
			run.Actions = []ActionResult{}
		}
		run.CreatedAt = ct.Time
		out = append(out, run)
	}
	return out, rows.Err()
}

func (p *repo) pruneRuns(ctx context.Context, before time.Time) error {
	_, err := p.st.Exec(ctx, `DELETE FROM automation_runs WHERE created_at < ?`, p.st.TS(before))
	return err
}

// claimDate records that a date.reached rule fired for a document and date.
// It returns false if it already had.
func (p *repo) claimDate(ctx context.Context, ruleID, docID, date string) (bool, error) {
	res, err := p.st.Exec(ctx, `INSERT INTO automation_date_fired (rule_id, document_id, target_date, fired_at) VALUES (?, ?, ?, ?)
		ON CONFLICT DO NOTHING`, ruleID, docID, date, p.st.TS(time.Now()))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (p *repo) recordSource(ctx context.Context, docID, source string, depth int) error {
	_, err := p.st.Exec(ctx, `INSERT INTO automation_document_sources (document_id, source, pending_added, depth, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (document_id) DO NOTHING`, docID, source, true, depth, p.st.TS(time.Now()))
	return err
}

// claimAdded atomically takes the pending document.added for a document.
func (p *repo) claimAdded(ctx context.Context, docID string) (source string, depth int, ok bool, err error) {
	res, err := p.st.Exec(ctx, `UPDATE automation_document_sources SET pending_added = ? WHERE document_id = ? AND pending_added = ?`, false, docID, true)
	if err != nil {
		return "", 0, false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", 0, false, nil
	}
	err = p.st.QueryRow(ctx, `SELECT source, depth FROM automation_document_sources WHERE document_id = ?`, docID).Scan(&source, &depth)
	return source, depth, err == nil, store.MapErr(err)
}

func (p *repo) source(ctx context.Context, docID string) string {
	var s string
	_ = p.st.QueryRow(ctx, `SELECT source FROM automation_document_sources WHERE document_id = ?`, docID).Scan(&s)
	return s
}
