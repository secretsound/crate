package store

import (
	"context"
	"time"
)

// InterruptedJobError is recorded when a running job is abandoned because its
// worker stopped responding.
const InterruptedJobError = "interrupted: worker stopped responding"

// LiveJob is a pending or running job tied to one document.
type LiveJob struct {
	ID       string
	Status   JobStatus
	LockedAt *time.Time
}

// LiveDocumentJobs returns pending and running jobs of the given types for one document.
func (s *Store) LiveDocumentJobs(ctx context.Context, documentID string, types []string) ([]LiveJob, error) {
	if documentID == "" || len(types) == 0 {
		return nil, nil
	}
	q := `SELECT id, status, locked_at FROM jobs
		WHERE document_id = ? AND status IN ('pending', 'running') AND type IN (` + placeholders(len(types)) + `)
		ORDER BY created_at, id`
	args := append([]any{documentID}, toAny(types)...)
	rows, err := s.r.query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LiveJob
	for rows.Next() {
		var (
			j    LiveJob
			st   string
			lock nullTime
		)
		if err := rows.Scan(&j.ID, &st, &lock); err != nil {
			return nil, err
		}
		j.Status = JobStatus(st)
		j.LockedAt = lock.ptr()
		out = append(out, j)
	}
	return out, rows.Err()
}

// StaleRunningJobs returns running jobs of the given types that have been
// locked since before staleBefore. The document must still be waiting.
func (s *Store) StaleRunningJobs(ctx context.Context, types []string, staleBefore time.Time) ([]string, error) {
	if len(types) == 0 {
		return nil, nil
	}
	q := `SELECT id FROM jobs WHERE status = 'running' AND type IN (` + placeholders(len(types)) + `)
		AND (locked_at IS NULL OR locked_at < ?)
		AND document_id IN (
			SELECT id FROM documents WHERE deleted_at IS NULL AND status IN ('pending', 'processing')
		)
		ORDER BY id`
	args := append(toAny(types), s.ts(staleBefore))
	rows, err := s.r.query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// DocumentsWithoutLiveJob returns documents left pending or processing with
// no pending or running job of the given types.
func (s *Store) DocumentsWithoutLiveJob(ctx context.Context, types []string) ([]string, error) {
	if len(types) == 0 {
		return nil, nil
	}
	q := `SELECT d.id FROM documents d
		WHERE d.deleted_at IS NULL AND d.status IN ('pending', 'processing')
		  AND NOT EXISTS (
			SELECT 1 FROM jobs j
			WHERE j.document_id = d.id AND j.status IN ('pending', 'running') AND j.type IN (` + placeholders(len(types)) + `)
		  )
		ORDER BY d.created_at, d.id`
	rows, err := s.r.query(ctx, q, toAny(types)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// FailJobs marks the given running jobs as failed. Jobs that are no longer
// running are left alone.
func (s *Store) FailJobs(ctx context.Context, ids []string, msg string) error {
	if len(ids) == 0 {
		return nil
	}
	args := append([]any{msg, s.ts(now())}, toAny(ids)...)
	_, err := s.r.exec(ctx, `UPDATE jobs SET status = 'failed', last_error = ?, locked_at = NULL, updated_at = ?
		WHERE status = 'running' AND id IN (`+placeholders(len(ids))+`)`, args...)
	return err
}
