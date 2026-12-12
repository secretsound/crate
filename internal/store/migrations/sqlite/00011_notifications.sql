-- +goose Up
CREATE TABLE notification_destinations (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    provider   TEXT NOT NULL,
    config     TEXT NOT NULL DEFAULT '{}',
    secrets    TEXT NOT NULL DEFAULT '', -- AES-GCM encrypted JSON object
    enabled    INTEGER NOT NULL DEFAULT 1,
    created_by TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    last_used_at TEXT,
    last_error TEXT NOT NULL DEFAULT ''
);

CREATE TABLE notifications (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title       TEXT NOT NULL,
    body        TEXT NOT NULL DEFAULT '',
    link        TEXT NOT NULL DEFAULT '',
    level       TEXT NOT NULL DEFAULT 'info',
    rule_id     TEXT,
    document_id TEXT,
    read_at     TEXT,
    created_at  TEXT NOT NULL
);
CREATE INDEX notifications_user_idx ON notifications (user_id, created_at);

CREATE TABLE notification_preferences (
    user_id    TEXT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    prefs      TEXT NOT NULL DEFAULT '{}',
    updated_at TEXT NOT NULL
);

CREATE TABLE push_subscriptions (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    endpoint   TEXT NOT NULL UNIQUE,
    p256dh     TEXT NOT NULL,
    auth       TEXT NOT NULL,
    user_agent TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX push_subscriptions_user_idx ON push_subscriptions (user_id);

-- Push and email held back by quiet hours.
CREATE TABLE notification_outbox (
    id            TEXT PRIMARY KEY,
    user_id       TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    channel       TEXT NOT NULL, -- push, email
    payload       TEXT NOT NULL,
    deliver_after TEXT NOT NULL,
    created_at    TEXT NOT NULL
);
CREATE INDEX notification_outbox_due_idx ON notification_outbox (deliver_after);

-- Encrypted server-side key material (VAPID keys).
CREATE TABLE notify_keys (
    name       TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    created_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE notify_keys;
DROP TABLE notification_outbox;
DROP TABLE push_subscriptions;
DROP TABLE notification_preferences;
DROP TABLE notifications;
DROP TABLE notification_destinations;
