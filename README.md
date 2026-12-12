# Crate

Crate is a self-hosted document archive, built as a modern alternative to
paperless-ngx. You upload or scan documents, and Crate OCRs them, makes them
searchable, and helps you organize them with folders, tags, correspondents and
document types.

![Crate home screen: stats, recently added documents and the inbox](web/docs/screenshots/home.png)

<p align="center">
  <img src="web/docs/screenshots/search.png" alt="Search with highlighted matches and facets" width="49%">
  <img src="web/docs/screenshots/document-dark.png" alt="Document viewer in dark mode" width="49%">
</p>

- **One container, one volume.** No required environment variables. A setup
  wizard in the browser creates the first admin.
- **SQLite by default, Postgres if you want it.** Full-text search works on both
  (FTS5 on SQLite, `tsvector` on Postgres).
- **Real OCR pipeline.** OCRmyPDF and Tesseract produce searchable PDF/A
  archive copies. Originals are kept unchanged and stored by content hash, so
  duplicate uploads are detected.
- **Live progress.** Processing status is pushed to the UI over Server-Sent
  Events.
- **Consume folder.** Anything dropped into `/data/consume` (for example from a
  scanner over SMB) is imported automatically.

> Status: early development (Phase 1–2: foundation and documents MVP).

## Quick start (Docker Compose)

```sh
mkdir crate && cd crate
curl -fsSLO https://raw.githubusercontent.com/crate-docs/crate/main/docker/compose.yaml
docker compose up -d
```

Then open <http://localhost:8080> and create your admin account.

No image is published yet. To build and run it from a checkout instead:

```sh
make docker   # builds ghcr.io/crate-docs/crate:dev (UI, OCR and all tools included)
docker run -d --name crate -p 8080:8080 -v crate-data:/data ghcr.io/crate-docs/crate:dev
```

- Data lives in `./data`: the database, `originals/`, `archive/`, `thumbnails/`
  and `consume/`.
- To use Postgres instead of SQLite, use
  [`docker/compose.postgres.yaml`](docker/compose.postgres.yaml).
- `PUID`/`PGID` control which user owns the files (default `1000:1000`).

### Configuration

Everything is optional. Settings are read from defaults, then an optional
`crate.yaml` (in the working directory or `$CRATE_DATA_DIR`), then environment
variables:

| Variable | Default | Purpose |
| --- | --- | --- |
| `CRATE_DATA_DIR` | `/data` (falls back to `./data`) | All persistent data |
| `CRATE_DATABASE_URL` | `sqlite://$DATA/crate.db` | Or `postgres://user:pass@host/db` |
| `CRATE_LISTEN` | `:8080` | HTTP listen address |
| `CRATE_BASE_PATH` | (empty) | Serve under a sub-path, e.g. `/crate` |
| `CRATE_LOW_RESOURCE` | `false` | One worker and lighter processing (Raspberry Pi/NAS) |
| `CRATE_WORKERS` | auto | Number of concurrent processing jobs |
| `CRATE_OCR_LANGUAGES` | `eng` | Tesseract languages, e.g. `eng+deu` |
| `CRATE_CONSUME_ENABLED` | `true` | Watch `$DATA/consume` |
| `CRATE_CONSUME_SUBDIRS_AS_FOLDERS` | `false` | `consume/Taxes/2025/x.pdf` goes into folder `/Taxes/2025` |
| `CRATE_MAX_UPLOAD_MB` | `1024` | Maximum upload request size |
| `CRATE_LOG_LEVEL` / `CRATE_LOG_FORMAT` | `info` / `text` | Logging (`json` for log shippers) |

With `CRATE_BASE_PATH=/crate` the UI, API and PWA all live under
`http://host/crate/`; point your reverse proxy at Crate without stripping the
prefix.

OCR language and mode can also be changed at runtime in the settings
(`ocrLanguages`, `ocrMode`: `skip`, `redo`, `force` or `off`).

## API

The REST API lives under `/api/v1`. It accepts a session cookie (from the web
UI) or an API token: create one with `POST /api/v1/auth/tokens` and send it as
`Authorization: Bearer crate_...`. Cookie-authenticated write requests must
include the header `X-Requested-With: crate`. API tokens can also be created
and revoked under **Settings → API tokens**. A token has `read` (the default)
or `write` scope; read tokens get `403 insufficient_scope` on `POST`, `PUT`,
`PATCH` and `DELETE` (except `POST /auth/logout`).

`GET /api/v1/documents` filters with `folderId`, `unfiled=true` (no folder),
`inbox=true` (no folder and no tags, the same rule as the dashboard's inbox
count), `tagId`, `correspondentId`, `documentTypeId`, `status`,
`entity` (repeat it or pass a comma list; documents about every listed entity)
and `dateFrom` / `dateTo` (inclusive `YYYY-MM-DD`, on the document date or the
upload day when there is none).

Entities are the people, pets, vehicles, properties, organizations and other
things documents are about (`/api/v1/entities`, with `/people` kept as an
alias). A document can have several; `entityIds` on a document `PATCH`
replaces the set, and `/documents/bulk` accepts `addEntities`,
`removeEntities` and `setEntities`. Search understands `entity:Name`.

## Development

Requirements: Go 1.26+ and [Deno](https://deno.com) 2.x. Optional tools that
enable more features locally: `poppler-utils` (text extraction and PDF
thumbnails), `ocrmypdf` + `tesseract` (OCR), `libvips-tools` (WebP thumbnails).
Crate runs without them and logs which features are degraded. The
[dev container](.devcontainer/README.md) has everything installed.

```sh
# Backend on :8080, data in ./data
make dev

# Frontend dev server on :5173 (proxies /api to :8080); open http://localhost:5173
cd web && deno install && deno task dev

# Or the UI alone against an in-browser mock API (no backend needed)
cd web && VITE_MOCK=1 deno task dev

# Frontend checks
cd web && deno task check && deno task test && deno task build

# Tests (SQLite); `make test-pg` also runs them against Postgres in Docker
make test

# Production binary with the UI embedded, or the container image
make build
make docker
```

Repository layout:

```
cmd/crate/          CLI: serve, migrate, healthcheck, version
internal/api/       REST handlers, auth middleware, SSE, SPA serving
internal/store/     database layer, migrations (sqlite/ and postgres/), FTS
internal/search/    search query syntax parser
internal/pipeline/  text extraction, OCR, thumbnails
internal/ingest/    uploads, email, cloud, WebDAV, FTP, file requests, barcodes
internal/jobs/      database-backed job queue and workers
internal/auth/      argon2id passwords, tokens, OIDC (planned)
internal/storage/   local filesystem storage (S3 planned)
internal/events/    in-process pub/sub for SSE
web/                Vue 3 frontend (embedded into the binary)
docker/             compose examples and container entrypoint
```

## Sources

Every document records how it arrived: `upload`, `consume`, `email`, `cloud`, `webdav`, `ftp`, `filerequest` or `api`. Settings → Sources configures them.

- **Email** checks an IMAP mailbox. The wizard includes Gmail, Outlook, iCloud Mail, Fastmail and Yahoo. iCloud Mail is not iCloud Drive.
- **Cloud** syncs Google Drive, OneDrive, Dropbox, Box, pCloud, WebDAV, S3, SFTP or a folder on the server through rclone, which is compiled into the binary. Google Drive needs an OAuth client you create; the others can use a shared client. A Google Takeout zip can be uploaded from Sources or `POST /api/v1/sources/takeout`.
- **WebDAV** accepts scanner uploads at `/dav/inbox/` using an API token or the scanner password.
- **FTP** is off until you enable it. It is not encrypted. Prefer WebDAV when the scanner supports it.
- **Upload links** (`/u/<token>`) let someone send files without an account, with an optional password, expiry and file cap.
- **Barcodes** on a new scan can split it (a page that says `PATCHT` or `CRATE-SPLIT`), set the archive serial number, or store an EPC / Swiss QR payment. PDF detection needs `pdftoppm`; without it the scan is still filed.
- **SMB** is not served by Crate. Share the consume folder (`$DATA/consume`, or `/data/consume` in Docker) from the host if a scanner only speaks SMB.

## AI and MCP

AI is off until an administrator turns it on under Admin → AI. Secrets are encrypted at rest. Local-only mode refuses cloud providers. A document can be excluded from suggestions, embeddings, and chat.

Two models are configured separately, each with its own provider (Ollama or an OpenAI-compatible endpoint; Anthropic for the assistant only), base URL, API key and model:

- **Matching model** (embeddings): small and fast, ideally local. Used for semantic search, the similarity graph, and automatic matching.
- **Assistant model** (chat): used for Ask, metadata extraction, and as the fallback when matching is unsure.

**Automatic matching.** When a document is processed, Crate scores your existing tags, entities, senders, kinds (and optionally folders) by combining the similarity of the option name to the document with a vote from the nearest already-labeled documents. A score at or above the auto-apply threshold (default 82%) is applied and logged; between the suggest threshold (default 60%) and that, it appears as a suggestion chip; below it, and if the assistant is enabled, the assistant receives an excerpt and the closest options and either picks one or proposes a new name. Proposals for new options show as **New** and are only created when you accept them. Thresholds, targets and the fallback are tunable on the AI page, which also shows recent activity, can re-run matching on existing documents, and has a dry-run box to see what a document would match.

Ask the archive at `/ask`, or connect a client to `POST /mcp` (streamable HTTP) with `Authorization: Bearer crate_…`. A token’s scope is `read` or `write`. Existing tokens are read-only for MCP until you create one with write scope. Read-only tokens cannot update metadata or upload. The default SQLite build stores embeddings as blobs and ranks them in process; sqlite-vec is used when the database provides it.

## License

[AGPL-3.0](LICENSE)
