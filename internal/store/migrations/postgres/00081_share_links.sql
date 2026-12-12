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
    allow_download BOOLEAN NOT NULL DEFAULT TRUE,
    max_views      INTEGER NOT NULL DEFAULT 0,
    view_count     INTEGER NOT NULL DEFAULT 0,
    last_viewed_at TIMESTAMPTZ NULL,
    expires_at     TIMESTAMPTZ NULL,
    revoked_at     TIMESTAMPTZ NULL,
    created_by     TEXT REFERENCES users (id) ON DELETE CASCADE,
    created_at     TIMESTAMPTZ NOT NULL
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
