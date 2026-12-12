-- +goose Up
-- Smart extras: calendar feeds, key facts, gap detection, life event
-- checklists and translations.

CREATE TABLE calendar_feeds (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT NOT NULL DEFAULT '',
    token_hash   TEXT NOT NULL UNIQUE, -- sha256 of the secret in /cal/<token>.ics
    token_prefix TEXT NOT NULL DEFAULT '',
    filters      TEXT NOT NULL DEFAULT '{}', -- {"entityIds":[],"kindIds":[],"tagIds":[]}
    created_at   TIMESTAMPTZ NOT NULL,
    rotated_at   TIMESTAMPTZ,
    last_used_at TIMESTAMPTZ
);
CREATE INDEX calendar_feeds_user_idx ON calendar_feeds (user_id);

CREATE TABLE document_summaries (
    document_id  TEXT PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    summary      TEXT NOT NULL DEFAULT '',
    facts        TEXT NOT NULL DEFAULT '[]', -- [{"label":"","value":""}]
    model        TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL
);

CREATE TABLE kind_extraction (
    document_type_id TEXT PRIMARY KEY REFERENCES document_types (id) ON DELETE CASCADE,
    fields           TEXT NOT NULL DEFAULT '[]', -- [{"key":"","label":"","hint":""}]
    prompt           TEXT NOT NULL DEFAULT '',
    updated_at       TIMESTAMPTZ NOT NULL
);

CREATE TABLE series_gaps (
    id               TEXT PRIMARY KEY,
    kind             TEXT NOT NULL, -- period | renewal
    dedupe_key       TEXT NOT NULL UNIQUE,
    title            TEXT NOT NULL,
    summary          TEXT NOT NULL DEFAULT '',
    correspondent_id TEXT REFERENCES correspondents (id) ON DELETE CASCADE,
    document_type_id TEXT REFERENCES document_types (id) ON DELETE SET NULL,
    cadence          TEXT NOT NULL DEFAULT '',
    period_label     TEXT NOT NULL DEFAULT '',
    expected_date    TEXT,
    status           TEXT NOT NULL DEFAULT 'open', -- open | dismissed | snoozed | resolved
    snoozed_until    TIMESTAMPTZ,
    data             TEXT NOT NULL DEFAULT '{}',
    first_seen_at    TIMESTAMPTZ NOT NULL,
    last_seen_at     TIMESTAMPTZ NOT NULL,
    resolved_at      TIMESTAMPTZ
);
CREATE INDEX series_gaps_status_idx ON series_gaps (status);

CREATE TABLE checklists (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    template_id TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    person_id   TEXT REFERENCES people (id) ON DELETE SET NULL,
    due_date    TEXT,
    owner_id    TEXT REFERENCES users (id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);

CREATE TABLE checklist_items (
    id           TEXT PRIMARY KEY,
    checklist_id TEXT NOT NULL REFERENCES checklists (id) ON DELETE CASCADE,
    position     INTEGER NOT NULL DEFAULT 0,
    title        TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    rule         TEXT NOT NULL DEFAULT '{}', -- {"kind":"","tag":"","entity":"","field":""}
    done         BOOLEAN NOT NULL DEFAULT FALSE,
    done_at      TIMESTAMPTZ,
    due_date     TEXT
);
CREATE INDEX checklist_items_list_idx ON checklist_items (checklist_id, position);

CREATE TABLE checklist_item_documents (
    item_id     TEXT NOT NULL REFERENCES checklist_items (id) ON DELETE CASCADE,
    document_id TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, document_id)
);
CREATE INDEX checklist_item_documents_doc_idx ON checklist_item_documents (document_id);

CREATE TABLE document_translations (
    id          TEXT PRIMARY KEY,
    document_id TEXT NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    language    TEXT NOT NULL,
    content     TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'pending', -- pending | running | ready | failed
    progress    INTEGER NOT NULL DEFAULT 0,
    error       TEXT,
    model       TEXT NOT NULL DEFAULT '',
    indexed     BOOLEAN NOT NULL DEFAULT FALSE, -- included in full-text search
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX document_translations_lang_idx ON document_translations (document_id, language);

-- +goose Down
DROP TABLE document_translations;
DROP TABLE checklist_item_documents;
DROP TABLE checklist_items;
DROP TABLE checklists;
DROP TABLE series_gaps;
DROP TABLE kind_extraction;
DROP TABLE document_summaries;
DROP TABLE calendar_feeds;
