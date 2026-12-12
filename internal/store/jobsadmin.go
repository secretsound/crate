package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// JobInfo is a job as shown in the admin queue view.
type JobInfo struct {
	ID            string          `json:"id"`
	Type          string          `json:"type"`
	Status        JobStatus       `json:"status"`
	DocumentID    *string         `json:"documentId"`
	DocumentTitle *string         `json:"documentTitle"`
	Attempts      int             `json:"attempts"`
	MaxAttempts   int             `json:"maxAttempts"`
	Priority      int             `json:"priority"`
	LastError     *string         `json:"lastError"`
	Payload       json.RawMessage `json:"payload"`
	RunAt         time.Time       `json:"runAt"`
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedAt     time.Time       `json:"updatedAt"`
}

// JobFilter selects jobs for the admin view.
type JobFilter struct {
	Status     string
	Type       string
	DocumentID string
	Limit      int
	Offset     int
}

const jobInfoCols = `j.id, j.type, j.status, j.document_id, d.title, j.attempts, j.max_attempts, j.priority, j.last_error, j.payload,
	j.run_at, j.created_at, j.updated_at`

func scanJobInfo(row scanner) (*JobInfo, error) {
	var (
		j          JobInfo
		payload    string
		ra, ct, ut nullTime
	)
	if err := row.Scan(&j.ID, &j.Type, &j.Status, &j.DocumentID, &j.DocumentTitle, &j.Attempts, &j.MaxAttempts, &j.Priority,
		&j.LastError, &payload, &ra, &ct, &ut); err != nil {
		return nil, mapErr(err)
	}
	if json.Valid([]byte(payload)) {
		j.Payload = json.RawMessage(payload)
	} else {
		j.Payload = json.RawMessage("{}")
	}
	j.RunAt, j.CreatedAt, j.UpdatedAt = ra.Time, ct.Time, ut.Time
	return &j, nil
}

// ListJobs returns jobs, newest first, and the total count.
func (s *Store) ListJobs(ctx context.Context, f JobFilter) ([]*JobInfo, int, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	var w where
	if f.Status != "" {
		w.add("j.status = ?", f.Status)
	}
	if f.Type != "" {
		w.add("j.type = ?", f.Type)
	}
	if f.DocumentID != "" {
		w.add("j.document_id = ?", f.DocumentID)
	}
	var total int
	if err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM jobs j`+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.r.query(ctx, `SELECT `+jobInfoCols+` FROM jobs j LEFT JOIN documents d ON d.id = j.document_id`+w.sql()+
		` ORDER BY CASE j.status WHEN 'running' THEN 0 WHEN 'failed' THEN 1 WHEN 'pending' THEN 2 ELSE 3 END, j.priority DESC, j.updated_at DESC, j.id DESC
		LIMIT ? OFFSET ?`, append(w.args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []*JobInfo{}
	for rows.Next() {
		j, err := scanJobInfo(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, j)
	}
	return out, total, rows.Err()
}

func (s *Store) GetJob(ctx context.Context, id string) (*JobInfo, error) {
	return scanJobInfo(s.r.queryRow(ctx, `SELECT `+jobInfoCols+` FROM jobs j LEFT JOIN documents d ON d.id = j.document_id WHERE j.id = ?`, id))
}

// RetryJobNow resets a failed (or pending) job so it runs immediately with
// a fresh attempt budget.
func (s *Store) RetryJobNow(ctx context.Context, id string) error {
	t := s.ts(now())
	res, err := s.r.exec(ctx, `UPDATE jobs SET status = 'pending', attempts = 0, run_at = ?, locked_at = NULL, updated_at = ?
		WHERE id = ? AND status IN ('failed', 'pending', 'done')`, t, t, id)
	if err := affected(res, err); err != nil {
		if err == ErrNotFound {
			if _, gerr := s.GetJob(ctx, id); gerr == nil {
				return fmt.Errorf("%w: a running job cannot be retried", ErrInvalidInput)
			}
		}
		return err
	}
	return nil
}

// DeleteJob removes a job that is not currently running.
func (s *Store) DeleteJob(ctx context.Context, id string) error {
	err := affected(s.r.exec(ctx, `DELETE FROM jobs WHERE id = ? AND status <> 'running'`, id))
	if err == ErrNotFound {
		if _, gerr := s.GetJob(ctx, id); gerr == nil {
			return fmt.Errorf("%w: a running job cannot be deleted", ErrInvalidInput)
		}
	}
	return err
}

// SetJobPriority changes a job's priority; higher runs first.
func (s *Store) SetJobPriority(ctx context.Context, id string, priority int) error {
	if priority < -100 || priority > 100 {
		return fmt.Errorf("%w: priority must be between -100 and 100", ErrInvalidInput)
	}
	return affected(s.r.exec(ctx, `UPDATE jobs SET priority = ?, updated_at = ? WHERE id = ?`, priority, s.ts(now()), id))
}

// JobTypes lists distinct job types seen in the queue.
func (s *Store) JobTypes(ctx context.Context) ([]string, error) {
	rows, err := s.r.query(ctx, `SELECT DISTINCT type FROM jobs ORDER BY type`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
