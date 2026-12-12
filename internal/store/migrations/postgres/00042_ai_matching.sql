-- +goose Up
-- Automatic matching: suggestions record where they came from and whether
-- they were applied automatically, and option embeddings (tags, entities,
-- senders, kinds, folders) are cached so they are only recomputed when an
-- option is renamed or the matching model changes.

ALTER TABLE document_suggestions ADD COLUMN source TEXT NOT NULL DEFAULT 'llm';
ALTER TABLE document_suggestions ADD COLUMN target TEXT NOT NULL DEFAULT '';
ALTER TABLE document_suggestions ADD COLUMN is_new BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE document_suggestions ADD COLUMN auto BOOLEAN NOT NULL DEFAULT FALSE;
CREATE INDEX document_suggestions_activity_idx ON document_suggestions (target, created_at);

CREATE TABLE ai_option_embeddings (
    target     TEXT NOT NULL,
    option_id  TEXT NOT NULL,
    model      TEXT NOT NULL,
    text_hash  TEXT NOT NULL,
    dims       INTEGER NOT NULL,
    embedding  BYTEA NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (target, option_id)
);

-- +goose Down
DROP TABLE ai_option_embeddings;
DROP INDEX document_suggestions_activity_idx;
ALTER TABLE document_suggestions DROP COLUMN auto;
ALTER TABLE document_suggestions DROP COLUMN is_new;
ALTER TABLE document_suggestions DROP COLUMN target;
ALTER TABLE document_suggestions DROP COLUMN source;
