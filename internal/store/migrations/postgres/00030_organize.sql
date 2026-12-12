-- +goose Up
-- Document processing and organization: pages, versions, custom fields,
-- relations, people, saved views, duplicate detection and job priorities.

ALTER TABLE documents ADD COLUMN needs_review BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE documents ADD COLUMN to_correspondent_id TEXT REFERENCES correspondents (id) ON DELETE SET NULL;
ALTER TABLE documents ADD COLUMN possible_duplicate_of TEXT REFERENCES documents (id) ON DELETE SET NULL;
ALTER TABLE documents ADD COLUMN version_key TEXT; -- current edited version; NULL = original
ALTER TABLE documents ADD COLUMN current_version INTEGER NOT NULL DEFAULT 1;
CREATE INDEX documents_needs_review_idx ON documents (needs_review) WHERE needs_review;
CREATE INDEX documents_to_correspondent_idx ON documents (to_correspondent_id);
CREATE INDEX documents_dup_idx ON documents (possible_duplicate_of) WHERE possible_duplicate_of IS NOT NULL;

ALTER TABLE pages ADD COLUMN width DOUBLE PRECISION;
ALTER TABLE pages ADD COLUMN height DOUBLE PRECISION;
ALTER TABLE pages ADD COLUMN rotation INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pages ADD COLUMN thumbnail_key TEXT;
ALTER TABLE pages ADD COLUMN blank BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE document_versions (
    id          TEXT PRIMARY KEY,
    document_id TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    version     INTEGER NOT NULL,
    file_key    TEXT NOT NULL,
    mime_type   TEXT NOT NULL,
    size        BIGINT NOT NULL DEFAULT 0,
    page_count  INTEGER,
    reason      TEXT NOT NULL DEFAULT '',
    created_by  TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX document_versions_doc_idx ON document_versions (document_id, version);
CREATE INDEX document_versions_key_idx ON document_versions (file_key);

CREATE TABLE field_definitions (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    key         TEXT NOT NULL,
    type        TEXT NOT NULL,
    options     TEXT NOT NULL DEFAULT '{}',
    description TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX field_definitions_key_idx ON field_definitions (lower(key));

CREATE TABLE kind_fields (
    document_type_id TEXT NOT NULL REFERENCES document_types (id) ON DELETE CASCADE,
    field_id         TEXT NOT NULL REFERENCES field_definitions (id) ON DELETE CASCADE,
    required         BOOLEAN NOT NULL DEFAULT FALSE,
    position         INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (document_type_id, field_id)
);
CREATE INDEX kind_fields_field_idx ON kind_fields (field_id);

CREATE TABLE document_field_values (
    document_id  TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    field_id     TEXT NOT NULL REFERENCES field_definitions (id) ON DELETE CASCADE,
    value_text   TEXT,
    value_number DOUBLE PRECISION,
    value_date   TEXT, -- YYYY-MM-DD
    value_bool   BOOLEAN,
    value_json   TEXT,
    PRIMARY KEY (document_id, field_id)
);
CREATE INDEX dfv_text_idx ON document_field_values (field_id, value_text);
CREATE INDEX dfv_number_idx ON document_field_values (field_id, value_number);
CREATE INDEX dfv_date_idx ON document_field_values (field_id, value_date);

CREATE TABLE document_relations (
    id         TEXT PRIMARY KEY,
    from_id    TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    to_id      TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    type       TEXT NOT NULL,
    created_by TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX document_relations_uniq_idx ON document_relations (from_id, to_id, type);
CREATE INDEX document_relations_to_idx ON document_relations (to_id, type);

CREATE TABLE people (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    color        TEXT NOT NULL DEFAULT '',
    relationship TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX people_name_idx ON people (lower(name));

CREATE TABLE document_people (
    document_id TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    person_id   TEXT NOT NULL REFERENCES people (id) ON DELETE CASCADE,
    PRIMARY KEY (document_id, person_id)
);
CREATE INDEX document_people_person_idx ON document_people (person_id);

CREATE TABLE saved_views (
    id               TEXT PRIMARY KEY,
    name             TEXT NOT NULL,
    query            TEXT NOT NULL DEFAULT '',
    view             TEXT NOT NULL DEFAULT '',
    icon             TEXT NOT NULL DEFAULT '',
    show_in_sidebar  BOOLEAN NOT NULL DEFAULT FALSE,
    pin_to_dashboard BOOLEAN NOT NULL DEFAULT FALSE,
    position         INTEGER NOT NULL DEFAULT 0,
    owner_id         TEXT REFERENCES users (id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL,
    updated_at       TIMESTAMPTZ NOT NULL
);
CREATE INDEX saved_views_owner_idx ON saved_views (owner_id, position);

CREATE TABLE document_fingerprints (
    document_id TEXT PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    dhash       BIGINT,
    simhash     BIGINT,
    text_len    INTEGER NOT NULL DEFAULT 0,
    updated_at  TIMESTAMPTZ NOT NULL
);

CREATE TABLE duplicate_ignores (
    document_id TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    other_id    TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    PRIMARY KEY (document_id, other_id)
);

ALTER TABLE jobs ADD COLUMN priority INTEGER NOT NULL DEFAULT 0;
CREATE INDEX jobs_status_priority_idx ON jobs (status, priority, run_at);

CREATE TABLE processing_log (
    id          TEXT PRIMARY KEY,
    document_id TEXT NOT NULL,
    job_id      TEXT,
    level       TEXT NOT NULL DEFAULT 'info',
    stage       TEXT NOT NULL DEFAULT '',
    message     TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX processing_log_doc_idx ON processing_log (document_id, created_at);

-- +goose Down
DROP TABLE processing_log;
DROP INDEX jobs_status_priority_idx;
ALTER TABLE jobs DROP COLUMN priority;
DROP TABLE duplicate_ignores;
DROP TABLE document_fingerprints;
DROP TABLE saved_views;
DROP TABLE document_people;
DROP TABLE people;
DROP TABLE document_relations;
DROP TABLE document_field_values;
DROP TABLE kind_fields;
DROP TABLE field_definitions;
DROP TABLE document_versions;
ALTER TABLE pages DROP COLUMN blank;
ALTER TABLE pages DROP COLUMN thumbnail_key;
ALTER TABLE pages DROP COLUMN rotation;
ALTER TABLE pages DROP COLUMN height;
ALTER TABLE pages DROP COLUMN width;
DROP INDEX documents_dup_idx;
DROP INDEX documents_to_correspondent_idx;
DROP INDEX documents_needs_review_idx;
ALTER TABLE documents DROP COLUMN current_version;
ALTER TABLE documents DROP COLUMN version_key;
ALTER TABLE documents DROP COLUMN possible_duplicate_of;
ALTER TABLE documents DROP COLUMN to_correspondent_id;
ALTER TABLE documents DROP COLUMN needs_review;
