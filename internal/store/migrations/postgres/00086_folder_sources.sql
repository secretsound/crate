-- +goose Up
-- Local folder sources. Each row is a directory Crate polls.
-- The built-in row (builtin = true) is the CRATE_CONSUME_DIR consume folder;
-- its path is refreshed from config and is not editable in the UI.
-- Mount a host folder into the container, then add the container path:
--   podman run -v /mnt/nas/scans:/mnt/scans:Z
-- (docker accepts the same -v flag). Then add /mnt/scans as a source.
CREATE TABLE folder_sources (
    id                 TEXT PRIMARY KEY,
    name               TEXT NOT NULL,
    path               TEXT NOT NULL DEFAULT '',
    enabled            BOOLEAN NOT NULL DEFAULT TRUE,
    builtin            BOOLEAN NOT NULL DEFAULT FALSE,
    poll_seconds       INTEGER NOT NULL DEFAULT 5,
    subdirs_as_folders BOOLEAN NOT NULL DEFAULT FALSE,
    post_action        TEXT NOT NULL DEFAULT 'move', -- keep, move, delete
    pattern            TEXT NOT NULL DEFAULT '',
    min_age_seconds    INTEGER NOT NULL DEFAULT 5,
    folder_id          TEXT REFERENCES folders (id) ON DELETE SET NULL,
    document_type_id   TEXT REFERENCES document_types (id) ON DELETE SET NULL,
    tag_ids            TEXT NOT NULL DEFAULT '[]',
    entity_ids         TEXT NOT NULL DEFAULT '[]',
    owner_id           TEXT REFERENCES users (id) ON DELETE SET NULL,
    space_id           TEXT REFERENCES spaces (id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ NOT NULL,
    updated_at         TIMESTAMPTZ NOT NULL
);
-- At most one built-in consume folder.
CREATE UNIQUE INDEX folder_sources_builtin_idx ON folder_sources (builtin) WHERE builtin = TRUE;

-- +goose Down
DROP INDEX folder_sources_builtin_idx;
DROP TABLE folder_sources;
