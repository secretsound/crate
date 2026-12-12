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
| `CRATE_ACME_DOMAIN` / `CRATE_ACME_EMAIL` | (empty) | Built-in HTTPS with a Let's Encrypt certificate (see [Reverse proxy and TLS](#reverse-proxy-and-tls)) |
| `CRATE_UPDATE_URL` | build-time default | Release source for the opt-in update check (forks) |
| `CRATE_BACKUP_PASSPHRASE` | (empty) | Passphrase for `crate backup` / `crate restore` when not typed |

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

## Backups, integrity and operations

Settings for everything below are under Admin → System, Admin → Import & export and Admin → Logs.

### Encrypted backups

A backup is one streamed file (`crate-YYYYMMDD-HHMMSS.crbk`) holding a consistent database snapshot (SQLite online backup; for Postgres Crate runs `pg_dump`, which must be on the `PATH`, and says so if it is missing), the settings, the secret key when it lives in the data folder and, optionally, originals, archive PDFs and thumbnails. The archive is `tar.zst` or `tar.gz`, cut into 64 KiB chunks and sealed with AES-256-GCM under a key derived from your passphrase with Argon2id. Truncated, reordered or edited files fail to open. The passphrase is stored sealed with Crate's secret key so scheduled runs work; **if you lose it the backups cannot be read by anyone.**

Targets: a folder (default `/data/backups`), S3-compatible storage, SFTP, or any cloud account already connected under Sources. Choose daily, weekly, monthly or a cron expression, and how many backups to keep. Home warns administrators when there is no successful backup within twice the schedule (or none at all), and a failed run emits the `backup.failed` event so automations can notify you. "Verify" decrypts a stored backup and reads its contents without restoring it.

```sh
crate backup --out crate.crbk          # asks for the passphrase (or CRATE_BACKUP_PASSPHRASE)
crate restore --in crate.crbk          # refuses to touch a non-empty data folder
crate restore --in crate.crbk --force  # replace it
```

On a brand-new instance the first setup screen offers "Restore from a backup instead": upload the file, enter the passphrase, then sign in with your old account.

### Layout of `/data` (restic and borg)

```
/data/crate.db            SQLite database (use the backup above, or stop Crate, before copying a live file)
/data/secret.key          encrypts stored secrets; keep it with the database
/data/originals/ab/<sha>  original files, named by SHA-256, never modified
/data/archive/<id>.pdf    searchable archive copies (can be regenerated)
/data/thumbnails/         previews (can be regenerated)
/data/export-mirror/      readable metadata, see below
/data/backups/            local backup target
/data/certs/              ACME certificates
/data/consume/            drop folder
```

`originals/` is append-only, so restic or borg deduplicate it perfectly; exclude `thumbnails/` and `archive/` to save space. Point them at `/data/backups/` and the `export-mirror/` folder, or back up the whole data folder while Crate is stopped. With Postgres, back up the database separately (the `.crbk` already contains a dump).

### Readable metadata (no lock-in)

When "Write metadata files" is on (the default), Crate keeps a small JSON file per document in a separate tree:

```
/data/export-mirror/<folder path>/<original filename>.crate.json
/data/export-mirror/_unfiled/<original filename>.crate.json
```

Each file holds the title, dates, tags, sender and recipient, kind, entities, custom fields, ASN, notes, source and the SHA-256 that names the original in `originals/`. Only these small files are written, never a second copy of your documents, so it costs almost no disk. They update a few seconds after any change, are reconciled daily, and can be rebuilt on demand. Documents marked secret or sensitive are left out.

### Integrity checks

Weekly by default (or on demand), Crate re-reads every original and archive PDF and compares it with the stored SHA-256, reporting missing, changed and unreadable files on Admin → System. Reads are throttled and pause while the queue is busy. A failure emits the `integrity.failed` event (usable as an automation trigger) and shows a warning on Home.

### Metrics and logs

`/metrics` (Prometheus format: documents, queue depth by state, job failures, stored bytes, last backup and check times, Go runtime) is off until an administrator enables it on Admin → System, and can require a bearer token. Admin → Logs shows the last few thousand log lines from memory with level and text filters, live follow and download.

### Reverse proxy and TLS

By default Crate trusts no forwarded headers. List your proxy's address or CIDR range under Admin → System → Reverse proxy and `X-Forwarded-For`, `-Proto` and `-Host` are honoured only for connections from it, which also makes cookies `Secure` behind HTTPS. The page shows how the current request arrived so you can check.

Forward-auth login (Authelia, Authentik, Caddy `forward_auth`, ...) reads the user, email and groups from headers you name, only from trusted proxies, and is off by default. It can create member accounts automatically and promote members of one group to administrator.

To let Crate terminate TLS itself, set `CRATE_ACME_DOMAIN` and `CRATE_ACME_EMAIL`. Certificates are requested with HTTP-01 or TLS-ALPN-01 (ports 80 and 443 must reach Crate; override with `CRATE_ACME_HTTP_ADDR` / `CRATE_ACME_HTTPS_ADDR`) and stored under `/data/certs`. `CRATE_ACME_STAGING=true` uses Let's Encrypt's staging service.

### Update notice

Off by default. When an administrator turns it on, Crate asks the configured release source (GitHub releases) once a day for the latest version and sends nothing else. A badge appears on System and administrators can dismiss the notice on Home. Crate never updates itself. Builds set the source with `-ldflags "-X github.com/crate-docs/crate/internal/updates.ReleaseURL=https://github.com/OWNER/REPO/releases"`; forks can use `CRATE_UPDATE_URL`. With no source the feature is hidden.

### Memory budget (`CRATE_LOW_RESOURCE=true`)

For a Raspberry Pi or small NAS. Crate runs one worker, one OCR job at a time, 240 px thumbnails instead of 400, no automatic AI jobs, one heavy task (backup, integrity check, sidecar rebuild) at a time, slower integrity reads (10 MB/s) with a short pause between files, and lighter Argon2id settings for backups. Plan roughly 150-250 MB for Crate itself while idle, plus 300-600 MB while OCR runs on a large scan; 1 GB of RAM is workable, 2 GB comfortable. Admin → System shows resident memory (against the container limit when there is one), CPU, queue, storage, database size and free disk, read straight from `/proc`.

## Users, spaces, roles

Every user has a family role (Admin → Users):

| Role | Can do |
| --- | --- |
| **Owner** (the setup user) | Everything, including admin pages, sources and settings |
| **Adult** | Full use of the archive, no admin pages |
| **Teen** | Sees and edits only documents they own, that sit in spaces they were added to, or that were shared with them. Never sees sensitive or secret documents |
| **Guest** | Read-only access to the folders, tags and documents shared with them, for a limited time (see Guests below) |

Existing administrators became owners and other users adults. The old admin flag still works.

**Spaces** group documents with their folders, tags, kinds, senders, entities and fields. Each person has a private *Personal* space, everyone shares *Household*, and Admin → Spaces creates custom spaces (a business, a relative's affairs) with viewer, editor or manager members. Pick the active space, or "All spaces", from the switcher at the top of the sidebar (or the account menu on mobile); the choice is remembered per user. Documents carry a space and an owner. Every way documents arrive (upload, API, watched folder, email, cloud, WebDAV, FTP, scanners, upload links) assigns an owner and a space: the source's own setting under Sources, otherwise the uploader's choice, otherwise Household. A space's ASN prefix (for example `BIZ-`) is a display label; numeric ASNs stay unique across all spaces.

**Sensitivity** is set per document (document page, bulk action, or a kind's default): *Normal*, *Sensitive* (blurred thumbnail, a password or passkey check within the last five minutes to open, preview or download, never sent to AI, hidden from teens and guests) and *Secret* (the same, and hidden from search, similar documents and the graph for everyone but its owner; notifications and emails never carry its title or preview).

**Shared links** (`/s/<token>`, no sign-in) are created from a document, a folder or a selection, with an expiry (1 hour to never), an optional password (Argon2id), a download switch, a view limit and revocation. They are rate limited, and sensitive or secret documents can only be shared after re-confirming your password. Library → Shared links lists them with views and expiry.

**Guests** (Admin → Guests) are advisers such as an accountant. Invite them by email with an expiry and the folders, tags or documents they may read; they sign in with a one-time magic link (`/g/<token>`; the link is shown for copying when email is not configured). Every open and download writes an access receipt and notifies you; revoke at any time.

**Audit log** (Admin → Audit log, and the Activity tab of each document) records views, downloads, shares, sensitivity and permission changes, sign-ins and passkey changes with IP and browser, filterable and exportable as CSV. Entries are kept 365 days by default; change it on the same page.

**Passkeys** (Settings → Account) can be registered for passwordless sign-in and for confirming access to sensitive documents (WebAuthn needs HTTPS or `localhost`).

How it is enforced: one `access.Viewer` travels in the request context and is turned into SQL predicates on the indexed `documents.space_id`, `owner_id` and `sensitivity` columns inside the same statement that lists, searches, counts or graphs documents, so there is no per-row permission check and no N+1 queries. Search, graph, chat and MCP retrieval, automations (they run with the rule owner's permissions and never see sensitive documents), exports and the statistics all use it. The model is documented at the top of `internal/access/access.go` and tested by the authorization matrix in `internal/api/access_test.go`.

**Not included: encryption at rest.** Originals, archive PDFs and thumbnails are stored unencrypted on disk, so protect `/data` with disk or volume encryption (LUKS, FileVault, encrypted ZFS). Per-file vault encryption of sensitive documents was left out because the OCR text that powers search lives in the database and would remain readable, while encrypting it would disable search and snippets for those documents.

## Sources

Every document records how it arrived: `upload`, `consume`, `email`, `cloud`, `webdav`, `ftp`, `filerequest` or `api`. Settings → Sources configures them.

- **Email** checks an IMAP mailbox. The wizard includes Gmail, Outlook, iCloud Mail, Fastmail and Yahoo. iCloud Mail is not iCloud Drive.
- **Cloud** syncs Google Drive, OneDrive, Dropbox, Box, pCloud, WebDAV, S3, SFTP or a folder on the server through rclone, which is compiled into the binary. Google Drive needs an OAuth client you create; the others can use a shared client. A Google Takeout zip can be uploaded from Sources or `POST /api/v1/sources/takeout`.
- **WebDAV** accepts scanner uploads at `/dav/inbox/` using an API token or the scanner password.
- **FTP** is off until you enable it. It is not encrypted. Prefer WebDAV when the scanner supports it.
- **Upload links** (`/u/<token>`) let someone send files without an account, with an optional password, expiry and file cap.
- **Barcodes** on a new scan can split it (a page that says `PATCHT` or `CRATE-SPLIT`), set the archive serial number, or store an EPC / Swiss QR payment. PDF detection needs `pdftoppm`; without it the scan is still filed.
- **Network scanners** (AirScan / eSCL) are driven from the browser; see [Network scanners](#network-scanners-airscan--escl).
- **Scan-to-folder printers** use SMB, FTP or WebDAV; see [Scan-to-folder printers](#scan-to-folder-printers-smbftpwebdav).
- **Telegram** files photos and documents you send to a private bot; see [Telegram bot](#telegram-bot).
- **Web clipper** saves the page you are reading; see [Web clipper](#web-clipper).

### Network scanners (AirScan / eSCL)

Most scanners and multifunction printers made since about 2015 speak eSCL (Apple AirScan, Mopria Scan). Crate talks to them directly over HTTP and XML; no SANE, drivers or extra packages are needed. SANE-only scanners (USB or old network models) are out of scope; if one is all you have, use its scan-to-folder feature below.

1. Sources → Scanners → **Add scanner**. Enter the address, `http://host/eSCL` or `https://host:443/eSCL` (a bare host like `192.168.1.40` works too), and press Check to read what it can do. **Search the network** lists scanners that announce themselves over mDNS (`_uscan._tcp` and `_uscans._tcp`); that only works when Crate is on the same network segment as the scanner (use host networking in Docker) and is otherwise optional.
2. Add one or more **scan profiles**: flatbed or document feeder (ADF), duplex, resolution, colour / grey / black and white, PDF or JPEG, and where the result goes (folder, Kind, tags, entities). Only settings the scanner reports are offered.
3. **Scan** (Sources, or the Scan button in the top bar) runs a profile, shows progress, supports Cancel, and files the result through the normal pipeline as `source=scanner`, with the scanner's name as the detail. The feeder scans every sheet in the tray as one document.

Duplex on a feeder that cannot scan both sides in one pass is done in two rounds: Crate scans the fronts, asks you to flip the stack, scans the backs and interleaves the two (the same collation as the PDF tools: reverse-order backs are handled). Scanner addresses and profiles can be edited by administrators; every signed-in user may scan.

### Scan-to-folder printers (SMB/FTP/WebDAV)

Older and office printers push files to a shared folder instead. Crate offers three targets and shows each one's host, port and user on Sources → Scanners → Scan to folder:

| Target | Where files go | Set up |
| --- | --- | --- |
| **SMB** (Windows share) | `consume/`, imported automatically | `docker compose -f docker/compose.yaml -f docker/compose.smb.yaml up -d` adds a Samba sidecar sharing `./data/consume` as `\\<host>\crate`. Set `SMB_USER` / `SMB_PASSWORD` first. |
| **FTP** | the scanner inbox | Sources → Scanners → FTP, enable and set the port. Not encrypted; trusted networks only. |
| **WebDAV** | the scanner inbox | `https://<host>/dav/inbox/`, user `scanner` plus the scanner password (or an API token). Best choice when the device supports it. |

Crate creates the consume folder group-writable with the setgid bit (mode 2775), so whichever user your share, FTP account or file manager writes as can drop files in. Files are picked up once they stop growing, so half-written scans are not imported. Set `CRATE_CONSUME_SUBDIRS_AS_FOLDERS=true` to turn sub-folders into Crate folders, so a scanner profile that saves to `Taxes/2025` files documents there.

Settings on common brands (menu names vary by model and firmware):

- **Brother**: Web Based Management → Scan → Scan to FTP/SFTP/Network/SharePoint → profile. For SMB (Scan to Network): host = Docker host, path `crate`, user = `SMB_USER`, password = `SMB_PASSWORD`; leave the authentication method on Auto or NTLMv2. Pick PDF; searchable PDF is not needed since Crate runs OCR.
- **HP** (Embedded Web Server): Scan → Scan to Network Folder → Add. Network path `\\<host>\crate`, the same credentials, file type PDF. On newer models enable SMB 2/3; very old ones need SMBv1, which the Samba sidecar does not allow by default (see `docker/compose.smb.yaml`).
- **Canon** (Remote UI): Address Book → New → Destination type File (SMB). Host, path `crate`, user and password, "Use PASV mode" is for FTP only. For FTP enter the Crate host, port, user `scanner`, and path `/`.
- **Epson** (Web Config): Scan/Copy → Network Folder/FTP → Destination → add. Choose SMB (host, `crate`, user and password) or FTP (host, port, user, password). Epson asks for the folder as `\\<host>\crate`.
- **Xerox / Ricoh / Konica Minolta / Kyocera**: create an address book entry or scan template of type SMB, FTP or WebDAV (Kyocera: "SMB" or "FTP", Konica: "Scan to SMB"), with the host, share `crate` or the FTP/WebDAV path from the table, and the credentials.

If a printer cannot reach the share, check from another machine first (`smbclient //host/crate -U scanner`, or Windows Explorer), then check the firewall for port 445 (SMB), your FTP port, or the Crate port (WebDAV).

### Telegram bot

Send a photo or file to your own bot and it lands in Crate's inbox. Create a bot with @BotFather, paste its token under Sources → Chat bot, and add the Telegram user or chat IDs allowed to use it, each mapped to a Crate user (send `/start` to the bot to see your ID). Anyone else is ignored. Crate polls Telegram's `getUpdates` over HTTPS, so there is no inbound port, webhook or public URL to set up. The token is stored encrypted.

- Photos and documents are filed with `source=telegram`; the bot replies when processing finishes, with the document title.
- Photos sent within 20 seconds of each other become one multi-page document.
- `/start` greets and shows your ID, `/status` shows the queue, `/search <words>` returns the top three results with links. Commands are read-only.

Matrix and Signal are not supported.

### Web clipper

`extensions/clipper/` is a Manifest V3 browser extension for Chrome, Edge and Firefox (128 or newer) with no build step. It saves the page you are looking at as a single self-contained HTML file (stylesheets inlined, small images and fonts embedded, scripts removed) along with the address, title and any text you selected.

1. Create an API token with the **write** scope (API tokens).
2. Load the extension: Chrome/Edge `chrome://extensions` → Developer mode → Load unpacked → pick `extensions/clipper`; Firefox `about:debugging` → This Firefox → Load Temporary Add-on → pick `extensions/clipper/manifest.json`.
3. Open the extension's options, enter your Crate address and the token, and press Save and test. The browser asks for access to your Crate server only.
4. On any page, click the Crate button, choose a folder, tags and a note, and Save.

The extension posts to `POST /api/v1/clip` (write scope): `{url, html, title?, selection?, notes?, folderId?, tagIds?, tags?}`. Crate stores the snapshot as the original, produces a PDF when LibreOffice is available (otherwise from the page's text), records the address as the document's **Source** link, and files it with `source=clip`.

### Physical location, ASN labels and cover sheets

- **Location** is a free text field per document (for example `Box 3`), with a managed list for autocomplete (`/api/v1/locations`), a filter (`location:"Box 3"` in search, or the Location filter), and a bulk action ("Location and paper status").
- **ASN labels** (`/labels`): choose a range of archive numbers (`1-90, 120`) and a sheet (Avery 5160, Avery L7160, Avery L4731 or a plain list), skip positions on a part-used sheet, and print. The QR code encodes `…/asn/<n>`; scanning it opens the document, and the barcode reader also uses it to assign the archive number to a scan. "Next free ASN" fills the range with unused numbers, and the setting "Assign the next ASN to new documents" numbers everything on arrival. Print with margins set to None and scale 100%.
- **Cover sheets** (`/cover-sheets`): a printable page whose QR code (`CRATE-COVER:<token>`) tells Crate that the pages after it belong in a chosen folder, Kind, tags, entities and location. Put it on top of the stack; the cover page is dropped and the settings apply until the next separator. A sheet can be reusable, one-time, or expire after a number of days.

### Retention and shred-safe

Organize → Retention sets, per Kind, how long to keep documents (counted from the document date or from when it was added) and what to do afterwards: move to Trash, flag for review, or only notify. Presets for the US, UK and Germany fill in common tax-record periods. They are general guidance, not legal advice; check the rules that apply to you.

Each document also has a **paper** status: *Shred OK*, *Keep original* or *Unknown*, defaulting from its Kind (deeds and birth certificates default to Keep original). It shows as a badge and a filter.

A daily job applies the rules once an administrator turns it on, after a confirmation. It never deletes anything permanently: it moves documents to Trash (recoverable until you empty it), adds review flags, and sends one summary notification. The page shows a dry run of what would happen. Low-resource mode runs the job on a smaller batch. The `retention.due` event is available to automations.

## AI and MCP

AI is off until an administrator turns it on under Admin → AI. Secrets are encrypted at rest. Local-only mode refuses cloud providers. A document can be excluded from suggestions, embeddings, and chat.

Two models are configured separately, each with its own provider (Ollama or an OpenAI-compatible endpoint; Anthropic for the assistant only), base URL, API key and model:

- **Matching model** (embeddings): small and fast, ideally local. Used for semantic search, the similarity graph, and automatic matching.
- **Assistant model** (chat): used for Ask, metadata extraction, and as the fallback when matching is unsure.

**Automatic matching.** When a document is processed, Crate scores your existing tags, entities, senders, kinds (and optionally folders) by combining the similarity of the option name to the document with a vote from the nearest already-labeled documents. A score at or above the auto-apply threshold (default 82%) is applied and logged; between the suggest threshold (default 60%) and that, it appears as a suggestion chip; below it, and if the assistant is enabled, the assistant receives an excerpt and the closest options and either picks one or proposes a new name. Proposals for new options show as **New** and are only created when you accept them. Thresholds, targets and the fallback are tunable on the AI page, which also shows recent activity, can re-run matching on existing documents, and has a dry-run box to see what a document would match.

Ask the archive at `/ask`, or connect a client to `POST /mcp` (streamable HTTP) with `Authorization: Bearer crate_…`. A token’s scope is `read` or `write`. Existing tokens are read-only for MCP until you create one with write scope. Read-only tokens cannot update metadata or upload. The default SQLite build stores embeddings as blobs and ranks them in process; sqlite-vec is used when the database provides it.

## Smart extras

- **Calendar feed.** Notifications → Calendar creates a secret subscription URL (`/cal/<token>.ics`, or `webcal://`) with every date custom field as an all-day event, reminders 7 days and 1 day before, and a link back to the document. A feed can be limited to people, kinds and tags. Only a hash of the token is stored, so rotate the feed to get a new URL; the old one stops working at once. The URL is the credential (no cookie), which is how calendar apps can subscribe. CalDAV (two-way sync) is out of scope.
- **Key facts.** A card at the top of a document shows an AI summary and the key fields. Each Kind can define which fields to extract and an extra prompt (Kinds page). Excluded documents are never sent to the model.
- **Missing documents.** A daily job finds recurring series per sender (monthly, quarterly or yearly, from at least three documents) and flags missing periods and missing renewals. Findings can be dismissed or snoozed (`/gaps`) and fire the `gap.detected` automation trigger.
- **Life event checklists.** Templates for moving, a new baby, buying a car, taxes and a death in the family; items tick themselves when matching documents already exist.
- **Year in review** (`/year-in-review/<year>`): documents added, spend from money fields, top senders, busiest month and longest upload streak.
- **Translation.** The Text tab of a document can translate it with the assistant model. The translation is a second, searchable text layer; the original is never changed.

- **Starter packs.** US, UK and DE presets of folders, kinds, fields and tags (first-run checklist and Import & export). Applying a pack only adds; nothing you already have is changed or removed.
- **Text recognition engines** (AI page). Scanned pages go through an ordered chain: the built-in OCR (ocrmypdf/tesseract, default), a vision model through the assistant role (handwriting, poor scans) and a remote HTTP OCR service. The next engine takes over when one is unavailable, fails or reads poorly (confidence below the threshold). The vision engine respects AI on/off, local-only and excluded documents.
- **Voice memos.** Upload m4a, mp3, wav or ogg and Crate sends it to an OpenAI-compatible `POST {url}/audio/transcriptions` (Whisper; AI page). The transcript becomes the searchable text and a one-page PDF preview. With no service configured, or for documents excluded from AI, the audio is kept and the processing log says transcription was skipped.

### Remote OCR contract

The remote engine sends `POST <url>` as `multipart/form-data` with the page file in `file` (PDF or image) and the language codes in `languages` (for example `eng+deu`), plus `Authorization: Bearer <token>` when a token is set. It expects `200` with JSON `{"text": "…", "confidence": 0.0-1.0}`; `confidence` is optional. Any other reply counts as a failure and the next engine runs.

### Home Assistant

`GET /api/v1/ha/summary` returns a small JSON document for Home Assistant (or anything that polls). It needs only a **read** API token (Settings → API tokens) and counts what that user can see.

```json
{
  "inbox": 4,
  "needsReview": 1,
  "documents": 812,
  "expiringSoon": { "count": 2, "next": [{ "documentId": "…", "title": "Passport", "field": "Expiry date", "date": "2026-12-21", "days": 10 }] },
  "billsDue": { "count": 1, "next": [{ "documentId": "…", "title": "Electricity", "field": "Due date", "date": "2026-12-14", "days": 3 }] },
  "gaps": 3,
  "backup": { "enabled": true, "status": "ok", "lastSuccess": "2026-12-11T03:00:00Z" },
  "generatedAt": "2026-12-11T20:00:00Z"
}
```

- *Expiring soon* counts documents with a date field whose name contains expir, renew, valid until or end, within `?expiringDays=` (default 30).
- *Bills due* counts documents with a date field named like due, deadline or pay by, within `?billsDays=` (default 14).
- `backup.status` is `ok`, `overdue`, `failed`, `never`, `running` or `disabled`; `backup` is `null` when backups are unavailable.

```yaml
# configuration.yaml
rest:
  - resource: https://crate.example.com/api/v1/ha/summary
    headers:
      Authorization: "Bearer crate_xxxxxxxx"
    scan_interval: 900
    sensor:
      - name: "Crate inbox"
        value_template: "{{ value_json.inbox }}"
        unit_of_measurement: "documents"
      - name: "Crate expiring soon"
        value_template: "{{ value_json.expiringSoon.count }}"
        json_attributes_path: "$.expiringSoon"
        json_attributes: ["next"]
      - name: "Crate bills due"
        value_template: "{{ value_json.billsDue.count }}"
        json_attributes_path: "$.billsDue"
        json_attributes: ["next"]
      - name: "Crate missing documents"
        value_template: "{{ value_json.gaps }}"
    binary_sensor:
      - name: "Crate backup problem"
        device_class: problem
        value_template: "{{ value_json.backup is not none and value_json.backup.status in ['failed', 'overdue', 'never'] }}"
```

## License

[AGPL-3.0](LICENSE)
