package store

import (
	"context"
	"time"
)

// EnqueueJob adds a job to the queue.
func (s *Store) EnqueueJob(ctx context.Context, typ string, documentID *string, payload []byte, maxAttempts int) (*Job, error) {
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	t := now()
	j := &Job{ID: NewID(), Type: typ, Payload: payload, Status: JobPending, DocumentID: documentID, MaxAttempts: maxAttempts, RunAt: t}
	_, err := s.r.exec(ctx, `INSERT INTO jobs (id, type, payload, status, document_id, attempts, max_attempts, run_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`, j.ID, typ, string(payload), string(JobPending), documentID, maxAttempts, s.ts(t), s.ts(t), s.ts(t))
	return j, mapErr(err)
}

// ClaimJob atomically takes the next due pending job, or returns nil.
func (s *Store) ClaimJob(ctx context.Context) (*Job, error) {
	t := s.ts(now())
	lock := ""
	if s.Dialect == Postgres {
		lock = " FOR UPDATE SKIP LOCKED"
	}
	row := s.r.queryRow(ctx, `UPDATE jobs SET status = 'running', attempts = attempts + 1, locked_at = ?, updated_at = ?
		WHERE id = (SELECT id FROM jobs WHERE status = 'pending' AND run_at <= ? ORDER BY priority DESC, run_at, id LIMIT 1`+lock+`)
		RETURNING id, type, payload, status, document_id, attempts, max_attempts, last_error, run_at`, t, t, t)
	var (
		j       Job
		payload string
		runAt   nullTime
	)
	if err := row.Scan(&j.ID, &j.Type, &payload, &j.Status, &j.DocumentID, &j.Attempts, &j.MaxAttempts, &j.LastError, &runAt); err != nil {
		if err = mapErr(err); err == ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	j.Payload, j.RunAt = []byte(payload), runAt.Time
	return &j, nil
}

func (s *Store) CompleteJob(ctx context.Context, id string) error {
	_, err := s.r.exec(ctx, `UPDATE jobs SET status = 'done', locked_at = NULL, last_error = NULL, updated_at = ? WHERE id = ?`, s.ts(now()), id)
	return err
}

// RetryJob records a failure and schedules another attempt at runAt.
func (s *Store) RetryJob(ctx context.Context, id, msg string, runAt time.Time) error {
	_, err := s.r.exec(ctx, `UPDATE jobs SET status = 'pending', locked_at = NULL, last_error = ?, run_at = ?, updated_at = ? WHERE id = ?`,
		msg, s.ts(runAt), s.ts(now()), id)
	return err
}

// FailJob marks a job permanently failed.
func (s *Store) FailJob(ctx context.Context, id, msg string) error {
	_, err := s.r.exec(ctx, `UPDATE jobs SET status = 'failed', locked_at = NULL, last_error = ?, updated_at = ? WHERE id = ?`, msg, s.ts(now()), id)
	return err
}

// ReleaseJob returns an interrupted job to the queue without counting the
// attempt (used on shutdown).
func (s *Store) ReleaseJob(ctx context.Context, id string) error {
	_, err := s.r.exec(ctx, `UPDATE jobs SET status = 'pending', locked_at = NULL, attempts = CASE WHEN attempts > 0 THEN attempts - 1 ELSE 0 END, updated_at = ? WHERE id = ?`,
		s.ts(now()), id)
	return err
}

// ResetRunningJobs requeues jobs left running by a previous process.
func (s *Store) ResetRunningJobs(ctx context.Context) (int64, error) {
	res, err := s.r.exec(ctx, `UPDATE jobs SET status = 'pending', locked_at = NULL, updated_at = ? WHERE status = 'running'`, s.ts(now()))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteFinishedJobs removes completed jobs older than t.
func (s *Store) DeleteFinishedJobs(ctx context.Context, before time.Time) error {
	_, err := s.r.exec(ctx, `DELETE FROM jobs WHERE status = 'done' AND updated_at < ?`, s.ts(before))
	return err
}

func (s *Store) QueueCounts(ctx context.Context) (QueueCounts, error) {
	var c QueueCounts
	rows, err := s.r.query(ctx, `SELECT status, COUNT(*) FROM jobs WHERE status IN ('pending', 'running', 'failed') GROUP BY status`)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			st string
			n  int
		)
		if err := rows.Scan(&st, &n); err != nil {
			return c, err
		}
		switch JobStatus(st) {
		case JobPending:
			c.Pending = n
		case JobRunning:
			c.Running = n
		case JobFailed:
			c.Failed = n
		}
	}
	return c, rows.Err()
}
