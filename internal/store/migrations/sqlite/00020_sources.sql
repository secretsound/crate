-- +goose Up
ALTER TABLE documents ADD COLUMN source TEXT NOT NULL DEFAULT 'upload';
ALTER TABLE documents ADD COLUMN source_detail TEXT NOT NULL DEFAULT '';
ALTER TABLE documents ADD COLUMN payment_info TEXT;
CREATE INDEX documents_source_idx ON documents (source);

CREATE TABLE email_accounts (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    enabled    INTEGER NOT NULL DEFAULT 1,
    config     TEXT NOT NULL DEFAULT '{}',
    secret     TEXT NOT NULL DEFAULT '',
    owner_id   TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE email_rules (
    id         TEXT PRIMARY KEY,
    account_id TEXT NOT NULL REFERENCES email_accounts (id) ON DELETE CASCADE,
    position   INTEGER NOT NULL DEFAULT 0,
    enabled    INTEGER NOT NULL DEFAULT 1,
    config     TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX email_rules_account_idx ON email_rules (account_id, position);

CREATE TABLE email_processed (
    account_id   TEXT NOT NULL REFERENCES email_accounts (id) ON DELETE CASCADE,
    mailbox      TEXT NOT NULL,
    uid_validity INTEGER NOT NULL,
    uid          INTEGER NOT NULL,
    processed_at TEXT NOT NULL,
    PRIMARY KEY (account_id, mailbox, uid_validity, uid)
);

CREATE TABLE cloud_sources (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    provider   TEXT NOT NULL,
    enabled    INTEGER NOT NULL DEFAULT 1,
    config     TEXT NOT NULL DEFAULT '{}',
    secret     TEXT NOT NULL DEFAULT '',
    owner_id   TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE cloud_objects (
    source_id    TEXT NOT NULL REFERENCES cloud_sources (id) ON DELETE CASCADE,
    path         TEXT NOT NULL,
    fingerprint  TEXT NOT NULL,
    document_id  TEXT,
    processed_at TEXT NOT NULL,
    PRIMARY KEY (source_id, path)
);

CREATE TABLE file_requests (
    id            TEXT PRIMARY KEY,
    token         TEXT NOT NULL UNIQUE,
    title         TEXT NOT NULL,
    message       TEXT NOT NULL DEFAULT '',
    folder_id     TEXT REFERENCES folders (id) ON DELETE SET NULL,
    tag_ids       TEXT NOT NULL DEFAULT '[]',
    password_hash TEXT NOT NULL DEFAULT '',
    expires_at    TEXT,
    max_files     INTEGER NOT NULL DEFAULT 0,
    max_file_mb   INTEGER NOT NULL DEFAULT 0,
    enabled       INTEGER NOT NULL DEFAULT 1,
    owner_id      TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);

CREATE TABLE file_request_uploads (
    id            TEXT PRIMARY KEY,
    request_id    TEXT NOT NULL REFERENCES file_requests (id) ON DELETE CASCADE,
    document_id   TEXT,
    filename      TEXT NOT NULL,
    size          INTEGER NOT NULL DEFAULT 0,
    uploader_name TEXT NOT NULL DEFAULT '',
    note          TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL
);
CREATE INDEX file_request_uploads_request_idx ON file_request_uploads (request_id, created_at);

CREATE TABLE source_runs (
    id          TEXT PRIMARY KEY,
    source_type TEXT NOT NULL,
    source_id   TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'running',
    imported    INTEGER NOT NULL DEFAULT 0,
    skipped     INTEGER NOT NULL DEFAULT 0,
    failed      INTEGER NOT NULL DEFAULT 0,
    message     TEXT NOT NULL DEFAULT '',
    started_at  TEXT NOT NULL,
    finished_at TEXT
);
CREATE INDEX source_runs_source_idx ON source_runs (source_type, source_id, started_at);

-- +goose Down
DROP TABLE source_runs;
DROP TABLE file_request_uploads;
DROP TABLE file_requests;
DROP TABLE cloud_objects;
DROP TABLE cloud_sources;
DROP TABLE email_processed;
DROP TABLE email_rules;
DROP TABLE email_accounts;
DROP INDEX documents_source_idx;
ALTER TABLE documents DROP COLUMN payment_info;
ALTER TABLE documents DROP COLUMN source_detail;
ALTER TABLE documents DROP COLUMN source;
