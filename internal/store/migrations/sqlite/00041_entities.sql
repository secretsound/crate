-- +goose Up
-- People become entities: anything documents can be about (people, pets,
-- vehicles, properties, organizations). The table keeps its name.

ALTER TABLE people ADD COLUMN type TEXT NOT NULL DEFAULT 'person';

-- +goose Down
ALTER TABLE people DROP COLUMN type;
