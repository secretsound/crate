-- +goose Up
CREATE TABLE automation_rules (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    enabled         INTEGER NOT NULL DEFAULT 1,
    trigger_type    TEXT NOT NULL,
    trigger_config  TEXT NOT NULL DEFAULT '{}',
    conditions      TEXT NOT NULL DEFAULT '{}',
    actions         TEXT NOT NULL DEFAULT '[]',
    position        INTEGER NOT NULL DEFAULT 0,
    created_by      TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    last_run_at     TEXT,
    last_run_status TEXT NOT NULL DEFAULT ''
);
CREATE INDEX automation_rules_trigger_idx ON automation_rules (trigger_type, enabled);

CREATE TABLE automation_runs (
    id          TEXT PRIMARY KEY,
    rule_id     TEXT NOT NULL REFERENCES automation_rules (id) ON DELETE CASCADE,
    document_id TEXT,
    trigger     TEXT NOT NULL,
    status      TEXT NOT NULL, -- success, failed, skipped
    error       TEXT NOT NULL DEFAULT '',
    actions     TEXT NOT NULL DEFAULT '[]',
    duration_ms INTEGER NOT NULL DEFAULT 0,
    depth       INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL
);
CREATE INDEX automation_runs_rule_idx ON automation_runs (rule_id, created_at);
CREATE INDEX automation_runs_created_idx ON automation_runs (created_at);

-- date.reached fires once per rule, document and target date.
CREATE TABLE automation_date_fired (
    rule_id     TEXT NOT NULL REFERENCES automation_rules (id) ON DELETE CASCADE,
    document_id TEXT NOT NULL,
    target_date TEXT NOT NULL,
    fired_at    TEXT NOT NULL,
    PRIMARY KEY (rule_id, document_id, target_date)
);

-- How a document arrived, and whether its document.added rules still have
-- to run (they wait until processing has finished).
CREATE TABLE automation_document_sources (
    document_id   TEXT PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    source        TEXT NOT NULL DEFAULT '',
    pending_added INTEGER NOT NULL DEFAULT 1,
    depth         INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL
);

-- +goose Down
DROP TABLE automation_document_sources;
DROP TABLE automation_date_fired;
DROP TABLE automation_runs;
DROP TABLE automation_rules;
