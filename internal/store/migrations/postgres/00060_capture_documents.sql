-- +goose Up
-- Capture and organizing: where a clipped page came from, where the paper
-- copy lives, whether the paper may be shredded, and the managed list of
-- physical locations ("Box 3", "Filing cabinet > Taxes").
ALTER TABLE documents ADD COLUMN source_url TEXT NOT NULL DEFAULT '';
ALTER TABLE documents ADD COLUMN location TEXT NOT NULL DEFAULT '';
-- paper_status is '' (follow the Kind default), shred_ok, keep_original or unknown.
ALTER TABLE documents ADD COLUMN paper_status TEXT NOT NULL DEFAULT '';
CREATE INDEX documents_location_idx ON documents (location) WHERE location <> '';
CREATE INDEX documents_paper_status_idx ON documents (paper_status) WHERE paper_status <> '';

CREATE TABLE locations (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX locations_name_idx ON locations (lower(name));

-- +goose Down
DROP TABLE locations;
DROP INDEX documents_paper_status_idx;
DROP INDEX documents_location_idx;
ALTER TABLE documents DROP COLUMN paper_status;
ALTER TABLE documents DROP COLUMN location;
ALTER TABLE documents DROP COLUMN source_url;
