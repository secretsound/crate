-- +goose Up
-- MCP filings created before processing skipped the inbox are still marked
-- for review. Clear those rows. ZIP unpack and barcode split keep the mcp
-- detail and append a suffix ("mcp taxes.zip", "mcp · split 1/2").
UPDATE documents
SET needs_review = FALSE
WHERE source = 'api'
  AND (source_detail = 'mcp' OR substr(source_detail, 1, 4) = 'mcp ')
  AND needs_review
  AND deleted_at IS NULL;

-- +goose Down
-- Inbox flags cannot be restored: some of these documents may already have
-- been reviewed by a person.
SELECT 1;
