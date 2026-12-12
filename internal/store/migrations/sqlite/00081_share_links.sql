-- +goose Up
-- Public share links: /s/<token> for a document, a folder or a hand-picked selection.

CREATE TABLE share_links (
    id             TEXT PRIMARY KEY,
    token          TEXT NOT NULL UNIQUE,
    kind           TEXT NOT NULL CHECK (kind IN ('document', 'folder', 'selection')),
    title          TEXT NOT NULL DEFAULT '',
    document_id    TEXT REFERENCES documents (id) ON DELETE CASCADE,
    folder_id      TEXT REFERENCES folders (id) ON DELETE CASCADE,
    password_hash  TEXT NOT NULL DEFAULT '',
    allow_download INTEGER NOT NULL DEFAULT 1,
    max_views      INTEGER NOT NULL DEFAULT 0,
    view_count     INTEGER NOT NULL DEFAULT 0,
    last_viewed_at TEXT NULL,
    expires_at     TEXT NULL,
    revoked_at     TEXT NULL,
    created_by     TEXT REFERENCES users (id) ON DELETE CASCADE,
    created_at     TEXT NOT NULL
);
CREATE INDEX share_links_created_by_idx ON share_links (created_by, created_at);
CREATE INDEX share_links_document_idx ON share_links (document_id);

CREATE TABLE share_link_items (
    link_id     TEXT NOT NULL REFERENCES share_links (id) ON DELETE CASCADE,
    document_id TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    PRIMARY KEY (link_id, document_id)
);

-- +goose Down
DROP TABLE share_link_items;
DROP TABLE share_links;
