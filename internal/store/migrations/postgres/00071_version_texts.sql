-- +goose Up
-- The extracted text of a version, saved when a newer version replaces it so
-- two versions can be compared. The current version's text is documents.content.
CREATE TABLE document_version_texts (
    document_id TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    version     INTEGER NOT NULL,
    content     TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (document_id, version)
);

-- +goose Down
DROP TABLE document_version_texts;
