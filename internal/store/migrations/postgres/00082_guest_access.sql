-- +goose Up
-- Explicit access grants (teens, guests) and time-boxed advisor guests with access receipts.

CREATE TABLE access_grants (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    target_kind TEXT NOT NULL CHECK (target_kind IN ('document', 'folder', 'tag')),
    target_id   TEXT NOT NULL,
    level       TEXT NOT NULL DEFAULT 'view' CHECK (level IN ('view', 'edit')),
    created_by  TEXT,
    created_at  TIMESTAMPTZ NOT NULL,
    UNIQUE (user_id, target_kind, target_id)
);
CREATE INDEX access_grants_target_idx ON access_grants (target_kind, target_id);

CREATE TABLE guest_access (
    user_id           TEXT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    email             TEXT NOT NULL,
    note              TEXT NOT NULL DEFAULT '',
    access_expires_at TIMESTAMPTZ NOT NULL,
    revoked_at        TIMESTAMPTZ NULL,
    created_by        TEXT,
    created_at        TIMESTAMPTZ NOT NULL
);

CREATE TABLE guest_links (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE, -- sha256 of the secret in /g/<token>
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX guest_links_user_idx ON guest_links (user_id);

CREATE TABLE access_receipts (
    id             TEXT PRIMARY KEY,
    guest_user_id  TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    document_id    TEXT,
    document_title TEXT NOT NULL DEFAULT '',
    action         TEXT NOT NULL, -- open | download | preview
    ip             TEXT NOT NULL DEFAULT '',
    user_agent     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL
);
CREATE INDEX access_receipts_guest_idx ON access_receipts (guest_user_id, created_at);

-- +goose Down
DROP TABLE access_receipts;
DROP TABLE guest_links;
DROP TABLE guest_access;
DROP TABLE access_grants;
