-- +goose Up
-- Sensitive and secret documents used to stay out of AI because reads ignored
-- exclude_from_ai. Store that default so the document switch can include them.
UPDATE documents SET exclude_from_ai = TRUE WHERE sensitivity IN ('sensitive', 'secret');

-- +goose Down
SELECT 1;
