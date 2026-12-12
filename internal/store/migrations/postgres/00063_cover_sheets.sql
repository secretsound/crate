-- +goose Up
-- Printable cover sheets: a QR payload (CRATE-COVER:<token>) that pre-assigns
-- metadata to the pages scanned after it.
CREATE TABLE cover_sheets (
    id               TEXT PRIMARY KEY,
    token            TEXT NOT NULL,
    name             TEXT NOT NULL DEFAULT '',
    folder_id        TEXT REFERENCES folders (id) ON DELETE SET NULL,
    document_type_id TEXT REFERENCES document_types (id) ON DELETE SET NULL,
    tag_ids          TEXT NOT NULL DEFAULT '[]',
    entity_ids       TEXT NOT NULL DEFAULT '[]',
    location         TEXT NOT NULL DEFAULT '',
    one_time         BOOLEAN NOT NULL DEFAULT FALSE,
    use_count        INTEGER NOT NULL DEFAULT 0,
    used_at          TIMESTAMPTZ,
    expires_at       TIMESTAMPTZ,
    created_by       TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX cover_sheets_token_idx ON cover_sheets (token);

-- +goose Down
DROP TABLE cover_sheets;
