-- +goose Up
-- Per-document audit: who/what/where, with indexes for the activity tab and admin audit page.

ALTER TABLE audit_log ADD COLUMN doc_id TEXT;
ALTER TABLE audit_log ADD COLUMN ip TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_log ADD COLUMN user_agent TEXT NOT NULL DEFAULT '';
CREATE INDEX audit_log_doc_idx ON audit_log (doc_id, created_at);
CREATE INDEX audit_log_user_idx ON audit_log (user_id, created_at);
CREATE INDEX audit_log_action_idx ON audit_log (action, created_at);

-- +goose Down
DROP INDEX audit_log_action_idx;
DROP INDEX audit_log_user_idx;
DROP INDEX audit_log_doc_idx;
