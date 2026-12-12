-- +goose Up
-- Single sign-on: external (OIDC) identities linked to local users, and how
-- each session was created (needed to guard "disable password login").

CREATE TABLE user_identities (
    id            TEXT PRIMARY KEY,
    user_id       TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    issuer        TEXT NOT NULL,
    subject       TEXT NOT NULL,
    email         TEXT NOT NULL DEFAULT '',
    provisioned   BOOLEAN NOT NULL DEFAULT FALSE, -- account was created by SSO and has no usable password
    created_at    TIMESTAMPTZ NOT NULL,
    last_login_at TIMESTAMPTZ NULL,
    UNIQUE (issuer, subject)
);
CREATE INDEX user_identities_user_idx ON user_identities (user_id);

ALTER TABLE sessions ADD COLUMN method TEXT NOT NULL DEFAULT 'password';

-- +goose Down
ALTER TABLE sessions DROP COLUMN method;
DROP TABLE user_identities;
