package email

import "github.com/crate-docs/crate/internal/ingest"

func ingestOpts() ingest.Options { return ingest.Options{Source: "upload"} }
