-- +goose Up
-- Integrity scrub reports and the recorded hashes of derived files
-- (archive PDFs) so later scrubs can tell bit rot from a legitimate rewrite.

CREATE TABLE integrity_runs (
    id            TEXT PRIMARY KEY,
    started_at    TIMESTAMPTZ NOT NULL,
    finished_at   TIMESTAMPTZ,
    status        TEXT NOT NULL, -- running, ok, failed, error
    triggered_by  TEXT NOT NULL DEFAULT 'schedule', -- manual, schedule
    files_checked INTEGER NOT NULL DEFAULT 0,
    bytes_checked BIGINT NOT NULL DEFAULT 0,
    problem_count INTEGER NOT NULL DEFAULT 0,
    problems      TEXT NOT NULL DEFAULT '[]', -- JSON, capped
    error         TEXT NOT NULL DEFAULT ''
);
CREATE INDEX integrity_runs_started_idx ON integrity_runs (started_at);

CREATE TABLE file_hashes (
    key         TEXT PRIMARY KEY,
    sha256      TEXT NOT NULL,
    size        BIGINT NOT NULL,
    mtime       BIGINT NOT NULL,
    verified_at TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE file_hashes;
DROP INDEX integrity_runs_started_idx;
DROP TABLE integrity_runs;
