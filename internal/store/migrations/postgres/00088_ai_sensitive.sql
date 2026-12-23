-- +goose Up
-- Personal opt-in for letting this user's own AI read sensitive documents.
-- Default off: sensitive documents stay out of AI until the user says otherwise.
ALTER TABLE users ADD COLUMN ai_include_sensitive BOOLEAN NOT NULL DEFAULT FALSE;

-- Per-user explicit choice for one document. A row means the user turned
-- Exclude from AI on (true) or off (false). No row means "follow the bulk setting".
CREATE TABLE user_document_ai (
    user_id     TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    document_id TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    exclude_ai  BOOLEAN NOT NULL,
    PRIMARY KEY (user_id, document_id)
);
CREATE INDEX user_document_ai_doc_idx ON user_document_ai (document_id);

-- +goose Down
DROP INDEX user_document_ai_doc_idx;
DROP TABLE user_document_ai;
ALTER TABLE users DROP COLUMN ai_include_sensitive;
