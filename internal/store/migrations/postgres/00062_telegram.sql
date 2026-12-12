-- +goose Up
-- Telegram bot: one configuration row, the Telegram IDs allowed to upload
-- (mapped to Crate users) and replies still owed once a document is processed.
CREATE TABLE telegram_config (
    id            TEXT PRIMARY KEY,
    enabled       BOOLEAN NOT NULL DEFAULT FALSE,
    token_sealed  TEXT NOT NULL DEFAULT '',
    bot_username  TEXT NOT NULL DEFAULT '',
    update_offset BIGINT NOT NULL DEFAULT 0,
    last_error    TEXT NOT NULL DEFAULT '',
    updated_at    TIMESTAMPTZ NOT NULL
);

CREATE TABLE telegram_allowed (
    id          TEXT PRIMARY KEY,
    telegram_id BIGINT NOT NULL,
    label       TEXT NOT NULL DEFAULT '',
    user_id     TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX telegram_allowed_tid_idx ON telegram_allowed (telegram_id);

CREATE TABLE telegram_pending (
    document_id TEXT PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    chat_id     BIGINT NOT NULL,
    message_id  BIGINT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE telegram_pending;
DROP TABLE telegram_allowed;
DROP TABLE telegram_config;
