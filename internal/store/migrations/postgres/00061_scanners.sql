-- +goose Up
-- Network scanners (eSCL / AirScan) and the saved scan profiles used to run them.
CREATE TABLE scanners (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    address      TEXT NOT NULL,
    capabilities TEXT NOT NULL DEFAULT '{}',
    created_at   TIMESTAMPTZ NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL
);

CREATE TABLE scan_profiles (
    id               TEXT PRIMARY KEY,
    scanner_id       TEXT NOT NULL REFERENCES scanners (id) ON DELETE CASCADE,
    name             TEXT NOT NULL,
    source           TEXT NOT NULL DEFAULT 'flatbed',
    duplex           BOOLEAN NOT NULL DEFAULT FALSE,
    dpi              INTEGER NOT NULL DEFAULT 300,
    color_mode       TEXT NOT NULL DEFAULT 'color',
    format           TEXT NOT NULL DEFAULT 'pdf',
    folder_id        TEXT REFERENCES folders (id) ON DELETE SET NULL,
    document_type_id TEXT REFERENCES document_types (id) ON DELETE SET NULL,
    tag_ids          TEXT NOT NULL DEFAULT '[]',
    entity_ids       TEXT NOT NULL DEFAULT '[]',
    created_at       TIMESTAMPTZ NOT NULL,
    updated_at       TIMESTAMPTZ NOT NULL
);
CREATE INDEX scan_profiles_scanner_idx ON scan_profiles (scanner_id);

-- +goose Down
DROP TABLE scan_profiles;
DROP TABLE scanners;
