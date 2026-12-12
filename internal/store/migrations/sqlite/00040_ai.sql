-- +goose Up
-- AI suggestions, embeddings, chat, similarity neighbors, and API token scope.
-- Embeddings are float32 little-endian blobs. The default SQLite build does
-- not include sqlite-vec; Crate ranks the blobs in Go unless vec_distance_cosine
-- is available. embedding_lit is a pgvector-style text literal used when a
-- vector extension is present.

ALTER TABLE documents ADD COLUMN exclude_from_ai INTEGER NOT NULL DEFAULT 0;
CREATE INDEX documents_exclude_ai_idx ON documents (exclude_from_ai) WHERE exclude_from_ai = 1;

ALTER TABLE api_tokens ADD COLUMN scope TEXT NOT NULL DEFAULT 'read';

CREATE TABLE document_suggestions (
    id           TEXT PRIMARY KEY,
    document_id  TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    field        TEXT NOT NULL,
    proposed     TEXT NOT NULL,
    label        TEXT NOT NULL DEFAULT '',
    confidence   REAL,
    status       TEXT NOT NULL DEFAULT 'pending',
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
CREATE INDEX document_suggestions_doc_idx ON document_suggestions (document_id, status);

CREATE TABLE document_chunks (
    id            TEXT PRIMARY KEY,
    document_id   TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    page_number   INTEGER,
    chunk_index   INTEGER NOT NULL,
    content       TEXT NOT NULL,
    embedding     BLOB NOT NULL,
    embedding_lit TEXT NOT NULL DEFAULT '',
    dims          INTEGER NOT NULL,
    model         TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL
);
CREATE INDEX document_chunks_doc_idx ON document_chunks (document_id);
CREATE INDEX document_chunks_dims_idx ON document_chunks (dims);

CREATE TABLE chat_conversations (
    id         TEXT PRIMARY KEY,
    user_id    TEXT REFERENCES users (id) ON DELETE CASCADE,
    title      TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX chat_conversations_user_idx ON chat_conversations (user_id, updated_at);

CREATE TABLE chat_messages (
    id              TEXT PRIMARY KEY,
    conversation_id TEXT NOT NULL REFERENCES chat_conversations (id) ON DELETE CASCADE,
    role            TEXT NOT NULL,
    content         TEXT NOT NULL,
    citations       TEXT NOT NULL DEFAULT '[]',
    created_at      TEXT NOT NULL
);
CREATE INDEX chat_messages_conv_idx ON chat_messages (conversation_id, created_at);

CREATE TABLE document_neighbors (
    doc_id     TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    other_id   TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    score      REAL NOT NULL,
    reason     TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (doc_id, other_id)
);
CREATE INDEX document_neighbors_other_idx ON document_neighbors (other_id);

-- +goose Down
DROP TABLE document_neighbors;
DROP TABLE chat_messages;
DROP TABLE chat_conversations;
DROP TABLE document_chunks;
DROP TABLE document_suggestions;
DROP INDEX documents_exclude_ai_idx;
ALTER TABLE api_tokens DROP COLUMN scope;
ALTER TABLE documents DROP COLUMN exclude_from_ai;
