-- +goose Up
-- Retention rules per Kind plus the paper (shred-safe) default of each Kind.
-- A row with keep_years = 0 only carries the paper default.
CREATE TABLE retention_policies (
    id               TEXT PRIMARY KEY,
    document_type_id TEXT NOT NULL REFERENCES document_types (id) ON DELETE CASCADE,
    keep_years       INTEGER NOT NULL DEFAULT 0,
    basis            TEXT NOT NULL DEFAULT 'documentDate',
    action           TEXT NOT NULL DEFAULT 'review',
    paper_default    TEXT NOT NULL DEFAULT '',
    note             TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL,
    updated_at       TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX retention_policies_kind_idx ON retention_policies (document_type_id);

-- Documents already flagged or notified, so a daily run does not repeat itself.
CREATE TABLE retention_flags (
    document_id TEXT PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    policy_id   TEXT REFERENCES retention_policies (id) ON DELETE SET NULL,
    action      TEXT NOT NULL,
    due_on      TEXT NOT NULL,
    flagged_at  TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE retention_flags;
DROP TABLE retention_policies;
