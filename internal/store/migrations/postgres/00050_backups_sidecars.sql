-- +goose Up
-- Backup history and the index of metadata sidecar files written to
-- $DATA/export-mirror.

CREATE TABLE backup_runs (
    id            TEXT PRIMARY KEY,
    started_at    TIMESTAMPTZ NOT NULL,
    finished_at   TIMESTAMPTZ,
    status        TEXT NOT NULL, -- running, ok, failed
    triggered_by  TEXT NOT NULL DEFAULT 'manual', -- manual, schedule
    name          TEXT NOT NULL DEFAULT '',
    target        TEXT NOT NULL DEFAULT '',
    size_bytes    BIGINT NOT NULL DEFAULT 0,
    documents     INTEGER NOT NULL DEFAULT 0,
    includes      TEXT NOT NULL DEFAULT '{}',
    error         TEXT NOT NULL DEFAULT '',
    available     BOOLEAN NOT NULL DEFAULT TRUE, -- false once retention removed the file
    verified_at   TIMESTAMPTZ,
    verify_error  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX backup_runs_started_idx ON backup_runs (started_at);

CREATE TABLE sidecar_files (
    document_id TEXT PRIMARY KEY,
    path        TEXT NOT NULL,
    hash        TEXT NOT NULL,
    written_at  TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE sidecar_files;
DROP INDEX backup_runs_started_idx;
DROP TABLE backup_runs;
