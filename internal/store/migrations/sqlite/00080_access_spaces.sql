-- +goose Up
-- Family roles, spaces, document ownership/space/sensitivity and space-scoped taxonomy.

ALTER TABLE users ADD COLUMN family_role TEXT NOT NULL DEFAULT 'adult';
UPDATE users SET family_role = 'owner' WHERE role = 'admin';
ALTER TABLE users ADD COLUMN active_space_id TEXT;
ALTER TABLE sessions ADD COLUMN reauth_at TEXT;

CREATE TABLE spaces (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    kind          TEXT NOT NULL CHECK (kind IN ('personal', 'household', 'custom')),
    owner_user_id TEXT REFERENCES users (id) ON DELETE CASCADE, -- personal spaces only
    asn_prefix    TEXT NOT NULL DEFAULT '',
    color         TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE UNIQUE INDEX spaces_personal_idx ON spaces (owner_user_id) WHERE kind = 'personal';
CREATE UNIQUE INDEX spaces_household_idx ON spaces (kind) WHERE kind = 'household';
CREATE UNIQUE INDEX spaces_custom_name_idx ON spaces (lower(name)) WHERE kind = 'custom';

CREATE TABLE space_members (
    space_id   TEXT NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('viewer', 'editor', 'manager')),
    created_at TEXT NOT NULL,
    PRIMARY KEY (space_id, user_id)
);
CREATE INDEX space_members_user_idx ON space_members (user_id);

INSERT INTO spaces (id, name, kind, created_at, updated_at)
VALUES ('00000000-0000-7000-8000-000000000001', 'Household', 'household',
        strftime('%Y-%m-%dT%H:%M:%f000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000Z', 'now'));
INSERT INTO spaces (id, name, kind, owner_user_id, created_at, updated_at)
SELECT 'personal-' || id, 'Personal', 'personal', id,
       strftime('%Y-%m-%dT%H:%M:%f000Z', 'now'), strftime('%Y-%m-%dT%H:%M:%f000Z', 'now')
FROM users;

ALTER TABLE documents ADD COLUMN space_id TEXT REFERENCES spaces (id);
UPDATE documents SET space_id = '00000000-0000-7000-8000-000000000001';
ALTER TABLE documents ADD COLUMN sensitivity TEXT NOT NULL DEFAULT 'normal' CHECK (sensitivity IN ('normal', 'sensitive', 'secret'));
CREATE INDEX documents_space_idx ON documents (space_id, created_at);
CREATE INDEX documents_owner_idx ON documents (owner_id);
CREATE INDEX documents_sensitivity_idx ON documents (sensitivity) WHERE sensitivity <> 'normal';

ALTER TABLE folders ADD COLUMN space_id TEXT REFERENCES spaces (id) ON DELETE SET NULL;
ALTER TABLE tags ADD COLUMN space_id TEXT REFERENCES spaces (id) ON DELETE SET NULL;
ALTER TABLE correspondents ADD COLUMN space_id TEXT REFERENCES spaces (id) ON DELETE SET NULL;
ALTER TABLE document_types ADD COLUMN space_id TEXT REFERENCES spaces (id) ON DELETE SET NULL;
ALTER TABLE document_types ADD COLUMN default_sensitivity TEXT NOT NULL DEFAULT 'normal';
ALTER TABLE people ADD COLUMN space_id TEXT REFERENCES spaces (id) ON DELETE SET NULL;
ALTER TABLE field_definitions ADD COLUMN space_id TEXT REFERENCES spaces (id) ON DELETE SET NULL;
CREATE INDEX folders_space_idx ON folders (space_id);
CREATE INDEX tags_space_idx ON tags (space_id);
CREATE INDEX correspondents_space_idx ON correspondents (space_id);
CREATE INDEX document_types_space_idx ON document_types (space_id);
CREATE INDEX people_space_idx ON people (space_id);
CREATE INDEX field_definitions_space_idx ON field_definitions (space_id);

-- Where each ingest source puts what it imports (NULL: the owner's default).
ALTER TABLE email_accounts ADD COLUMN space_id TEXT REFERENCES spaces (id) ON DELETE SET NULL;
ALTER TABLE cloud_sources ADD COLUMN space_id TEXT REFERENCES spaces (id) ON DELETE SET NULL;
ALTER TABLE file_requests ADD COLUMN space_id TEXT REFERENCES spaces (id) ON DELETE SET NULL;

-- +goose Down
SELECT 1;
