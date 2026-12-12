-- +goose Up
-- WebAuthn passkeys: login and re-authentication for sensitive documents.

CREATE TABLE webauthn_credentials (
    id           TEXT PRIMARY KEY, -- base64url credential id
    user_id      TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT NOT NULL DEFAULT '',
    credential   TEXT NOT NULL, -- JSON webauthn.Credential (public data only)
    created_at   TIMESTAMPTZ NOT NULL,
    last_used_at TIMESTAMPTZ NULL
);
CREATE INDEX webauthn_credentials_user_idx ON webauthn_credentials (user_id);

-- +goose Down
DROP TABLE webauthn_credentials;
