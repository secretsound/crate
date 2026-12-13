-- +goose Up
-- Who a document is addressed to. That is an entity (a person, a household,
-- a company), not a sender. to_correspondent_id is left in place for older
-- rows and is no longer written.
ALTER TABLE documents ADD COLUMN to_entity_id TEXT REFERENCES people (id) ON DELETE SET NULL;
CREATE INDEX documents_to_entity_idx ON documents (to_entity_id);

-- +goose Down
DROP INDEX documents_to_entity_idx;
ALTER TABLE documents DROP COLUMN to_entity_id;
