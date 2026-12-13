---
name: Crate document archive
overview: "Plan a modern, self-hosted, single-container document archive (\"Crate\") to replace paperless-ngx: Go backend (SQLite default, Postgres optional), Vue 3 PWA frontend for desktop and mobile, OCR, AI/RAG, built-in MCP server, email ingestion, plus home-user \"life admin\" features drawn from other archival tools."
todos:
  - id: scaffold
    content: "Scaffold repo: Go module (cmd/crate, internal/*), Vue 3 + Vite app in web/ using Deno tooling, Makefile/taskfile, CI"
    status: completed
  - id: design-system
    content: "Build design system: Tailwind v4 tokens, light/dark themes, shadcn-vue components, typography, app shell (desktop sidebar + mobile bottom nav), command palette, toasts with undo, empty states, Histoire catalog, vue-i18n"
    status: completed
  - id: db-layer
    content: Build DB layer with ORM schema + goose migrations for SQLite (ncruces, FTS5, sqlite-vec) and Postgres (tsvector, pgvector)
    status: completed
  - id: auth-setup
    content: Implement auth (local users, API tokens, OIDC) and first-run setup wizard with DB-backed settings
    status: completed
  - id: storage-jobs
    content: Implement storage abstraction (local FS + S3) and DB-backed job queue with SSE progress
    status: completed
  - id: pipeline
    content: "Build ingest pipeline: OCRmyPDF/Tesseract, text extraction, thumbnails, hashing/dedupe, FTS indexing"
    status: completed
  - id: docs-ui
    content: "Build responsive Vue UI: document list (virtualized, cursor pagination), detail/viewer, metadata editing, search, saved views"
    status: completed
  - id: folders-view
    content: Add folders (nested, materialized path), smart folders, optional mirror-to-disk, Drive-style UI with tree, breadcrumbs, drag-and-drop
    status: in_progress
  - id: views
    content: Add shared filter/query model plus search, table, gallery, timeline, calendar, and board views
    status: completed
  - id: similarity-graph
    content: "Add similarity graph: top-K neighbor background job (embeddings or TF-IDF fallback), /api/graph, sigma.js neighborhood + explore modes with clustering"
    status: completed
  - id: formats-pdf-tools
    content: Add broad format support (HEIC, TIFF, Office, eml/msg, ZIP), page-level model, PDF tools (split/merge/rotate/redact), password-PDF unlock, version diffs
    status: in_progress
  - id: reliability
    content: Add sidecar JSON metadata, integrity scrubbing, scheduled encrypted backups, low-resource mode, metrics/log viewer, update notifier
    status: completed
  - id: capture-extras
    content: Add network scanner (eSCL/SANE) scanning from UI, FTP/SMB targets, file request links, Telegram bot, web clipper, physical location + ASN QR labels
    status: completed
  - id: smart-extras
    content: Add ICS calendar feed, gap detection, life event checklists, key facts card, translation, year in review, Home Assistant integration, plugins
    status: completed
  - id: cloud-sources
    content: "Add cloud storage sources via embedded rclone (Google Drive, OneDrive, Dropbox, Box, Nextcloud, S3): one-time import + ongoing watch, folder mapping, post-actions, encrypted tokens, Google OAuth setup guide, Takeout import, cloud backup targets"
    status: in_progress
  - id: automations
    content: "Build Automations (When/If/Then rule builder): triggers incl. date-reached and scheduled, AND/OR conditions, actions, reusable notification destinations (SMTP, webhooks w/ templates+HMAC, ntfy, Gotify, Pushover, Discord, Slack, Telegram, Matrix, Teams, Home Assistant, Web Push, Apprise), message templates, dry run, run history, starter templates, per-user quiet hours"
    status: completed
  - id: research-round2
    content: "Add research round 2 features: inbox split/merge queue, duplex collation, cover sheets, payment QR, entity records, spaces, correspondent roles, typed relations, starter packs, field rules, extraction schemas, OCR routing, pocket wallet, sensitivity levels, advisor access, keepsakes, price-creep detection, job queue UI, settings-as-code, auto-export"
    status: in_progress
  - id: ingest-sources
    content: Add consume folder, IMAP email rules, WebDAV, barcode separator splitting
    status: completed
  - id: automation
    content: Add matching rules, workflows, custom fields, bulk edit, sharing links, audit log
    status: in_progress
  - id: ai-mcp
    content: Add AI provider layer, metadata suggestions, embeddings/semantic search, RAG chat, built-in MCP server
    status: completed
  - id: pwa-mobile
    content: "Make it an installable PWA: camera scan with edge detection, share target, offline upload queue, mobile review queue"
    status: in_progress
  - id: life-admin
    content: "Add life admin features: expirations/reminders, notifications, people, binders, warranties/bills, tax export, retention, emergency access"
    status: pending
  - id: container
    content: Ship multi-arch Docker images (latest + full), compose examples, healthcheck, PUID/PGID, backup/restore
    status: completed
  - id: migration
    content: Build paperless-ngx importer and compatible REST API subset
    status: pending
isProject: false
---

# Crate: Modern Self-Hosted Document Archive

## Goals

- Same capabilities as paperless-ngx: ingest, OCR, tags, correspondents, document types, custom fields, full-text search, email ingestion, workflows. On top of that: first-class AI, MCP and a mobile-friendly UI.
- **Easy to run**: one container, one `/data` volume, zero required env vars, and a first-run setup wizard in the browser. Most settings can be edited in the UI and are stored in the database, so the config file stays small.
- Fast with 100k+ documents: indexed queries, FTS, cursor pagination, pre-generated thumbnails, HTTP range/ETag caching.

## Stack

- **Backend**: Go 1.23+, `chi` router, `ent` or `bun` ORM (supports SQLite + Postgres from one schema), `goose` migrations per dialect.
- **Database**: SQLite by default via `ncruces/go-sqlite3` (no CGO, includes FTS5 + `sqlite-vec`), WAL mode. Postgres is optional (tsvector + `pgvector`). MySQL/MariaDB later if anyone asks.
- **Jobs**: a job queue stored in the database (works on both DBs, no Redis needed), with a worker pool, retries and progress pushed to the UI over SSE.
- **Storage**: local filesystem by default, S3-compatible (MinIO, B2, R2) optional. Originals are stored unchanged and addressed by content hash. Each document also gets an archival PDF/A and WebP thumbnails.
- **OCR/processing**: OCRmyPDF + Tesseract (the container ships common language packs), Ghostscript, `unpaper`, `pdftotext`. Office files are converted with LibreOffice in a "full" image variant. Optional vision-LLM OCR for handwriting and poor scans.
- **Frontend**: Vue 3 + Vite + TypeScript, Pinia, TanStack Query (Vue), Tailwind + shadcn-vue (Reka UI), `vite-plugin-pwa`. Deno handles tooling (`deno install`, `deno task dev/build`). The built SPA is embedded into the Go binary with `embed`.
- **Auth**: local users (argon2id), OIDC SSO (Authentik, Authelia, Keycloak), passkeys, API tokens, multi-user with per-document permissions.

## Architecture

```mermaid
flowchart LR
  subgraph clients [Clients]
    WebPWA[Vue PWA desktop and mobile]
    MCPClient[AI agents via MCP]
    PaperlessApps[Paperless-compatible mobile apps]
  end
  subgraph container [Crate container]
    API[Go HTTP API and SSE]
    MCPServer[MCP endpoint]
    Ingest[Ingest sources]
    Queue[DB job queue]
    Workers[Workers: OCR, thumbnails, classify, embed]
  end
  subgraph sources [Ingest sources]
    Upload[Upload and camera]
    Email[IMAP and forwarding]
    Watch[Watch folder SMB or NFS]
    WebDAV[WebDAV for scanners]
  end
  DB[(SQLite or Postgres)]
  Files[(Local FS or S3)]
  LLM[LLM provider: Ollama or OpenAI-compatible or Anthropic]

  WebPWA --> API
  PaperlessApps --> API
  MCPClient --> MCPServer
  sources --> Ingest --> Queue --> Workers
  API --> DB
  Workers --> DB
  Workers --> Files
  Workers --> LLM
  MCPServer --> API
```



## Proposed repo layout

- `cmd/crate/` - main binary with `serve`, `migrate`, `import-paperless`, `export`, `reindex` subcommands
- `internal/api/` - REST handlers, OpenAPI spec (generated TS client for the frontend)
- `internal/compat/paperless/` - paperless-ngx REST API subset, so existing apps and scripts keep working
- `internal/store/` - ORM schema, repositories, FTS and vector abstraction per dialect
- `internal/ingest/` - upload, IMAP, watch folder, WebDAV, barcode/separator-page splitting
- `internal/pipeline/` - OCR, text extraction, thumbnails, dedupe, classification, embeddings
- `internal/ai/` - provider interface, prompts, RAG chat, metadata extraction
- `internal/mcp/` - MCP server (official `modelcontextprotocol/go-sdk`, streamable HTTP at `/mcp`)
- `internal/jobs/`, `internal/storage/`, `internal/auth/`, `internal/notify/` (Apprise-style: email, ntfy, Gotify, webhooks)
- `web/` - Vue app (`deno.json`, `vite.config.ts`, `src/`)
- `docker/` - `Dockerfile` (multi-stage), `compose.yaml` examples (SQLite, Postgres, Ollama)

## Core feature set (paperless-ngx parity)

- Documents: upload (drag-drop, multi-file, folders), preview (pdf.js), download original or archive, versions, notes, trash with retention.
- Metadata: tags (nested, colored), correspondents, document types, storage paths, custom fields (text, number, money, date, URL, document link, select), ASN (archive serial number).
- Matching rules: auto-assign by keyword, regex or fuzzy match, plus a learned classifier, plus AI suggestions.
- **Automations ("if this, then that")** (P3, differentiator): a visual rule builder (When, If, Then) replacing paperless "workflows".
  - **Triggers**: document added (from any or a specific source), processed, updated, tagged, moved to folder, field changed, date reached (expiration/due/renewal with offsets like "30 days before"), scheduled (cron-style), processing failed, backup failed, storage low, gap detected.
  - **Conditions**: AND/OR groups on source, folder, tags, From, Kind, person, custom fields (including relative dates), content text/regex, file type, size, sensitivity.
  - **Actions**: assign metadata (tags, folder, From, Kind, fields, person, entity), move/rename, run AI extraction, share/export (email, rclone remote), add note, and **notify**.
  - **Notification destinations**: configured once and reused. Email (SMTP), webhooks (custom JSON body templates, HMAC signing, retries), ntfy, Gotify, Pushover, Discord, Slack, Telegram, Matrix, Microsoft Teams, Home Assistant, in-app/browser push (PWA Web Push), and Apprise URLs as a catch-all.
  - **Message templates** with variables (`{{document.title}}`, `{{field.due_date}}`, `{{link}}`).
  - **UX**: plain-language rule preview ("When a document from Comcast is added, tag it Bills and notify Luke on ntfy"), "test with a document" dry run, run history per rule with errors, enable/disable, and starter templates (e.g. "Remind me 30 days before anything expires", "Notify family when a new bill arrives", "Send tax docs to accountant").
  - Per-user notification preferences and quiet hours.
- Search: FTS with highlights, filters, saved views on the dashboard, "more like this", semantic search.
- Email: multiple IMAP accounts, rules (folder, sender, subject), attachment or full-mail-as-PDF, post-actions (mark read, move, delete).
- Bulk edit, sharing links with expiry and password, audit log, full export/import, paperless-ngx importer.

## Design and UX

Priorities, in order: **easy to use, then professional, then pretty**. The look should be calm and content-first, like Linear, Immich or Things: polished, but never flashy.

### Principles

- **Plain language**: friendly labels with the paperless terms in tooltips (for example "From" instead of "Correspondent", "Kind" instead of "Document type"). No settings page should need docs to understand.
- **Documents are the visuals**: thumbnails do the heavy lifting, while the chrome stays quiet (neutral surfaces, one accent color).
- **Forgiving**: undo toasts instead of "are you sure?" dialogs, trash instead of delete, optimistic updates that roll back on error.
- **Progressive disclosure**: simple by default, with advanced options (regex rules, query syntax, storage paths) tucked behind "Advanced".
- **Fast-feeling**: skeleton loaders, instant navigation from the TanStack Query cache, prefetch on hover, virtualized lists.

### Visual language

- Tailwind v4 + CSS-variable design tokens (color, radius, spacing, shadow, motion), with shadcn-vue/Reka UI components themed from those tokens.
- Neutral zinc/stone base plus one accent color (default indigo, user-selectable). Light, dark and system themes, with dark mode designed alongside light, not added later.
- Typography: Inter (UI) + JetBrains Mono (ASN, codes), self-hosted with no Google Fonts calls. A clear type scale and an 8px spacing grid.
- Lucide icons, subtle radius (`rounded-lg`), soft shadows, hairline borders.
- Motion at 150-200ms ease-out for panels, sheets and toasts, respecting `prefers-reduced-motion`.
- Tag colors from a curated accessible palette (no random neon). The graph view, charts and calendar use the same tokens.

### Interaction patterns

- **Command palette** (Ctrl/Cmd+K): search docs, jump to folders, run actions ("Tag selection as Tax"). Keyboard shortcuts with a `?` cheat sheet.
- **Desktop**: collapsible sidebar (folders, smart folders, binders), top search bar, right-side detail/metadata panel, drag-and-drop everywhere, and drop anywhere to upload.
- **Mobile**: bottom navigation (Home, Browse, Scan, Search, Inbox), a big Scan button, bottom sheets instead of modals, swipe actions, 44px minimum touch targets.
- **Empty states and onboarding**: every empty view explains itself with one clear action. A first-run checklist covers upload a doc, connect email, install on phone and set up backups.
- **Upload feedback**: a live processing tray (uploading, OCR, classifying, done) over SSE, so users always know what's happening.

### Quality bar

- WCAG 2.2 AA: accessible Reka primitives, visible focus rings, contrast-checked tokens, `axe` checks in CI.
- i18n from day one with `vue-i18n` (no hardcoded strings), RTL-safe layout, and locale-aware dates and currency.
- Component catalog in **Histoire** (Vue-native Storybook) and Playwright visual regression screenshots in CI, light + dark, desktop + mobile.
- Brand kit: simple logo/wordmark, favicon/PWA icons, and a **VitePress** docs and landing site (Vue-based) with real screenshots, a GIF tour in the README and a read-only public demo instance.

## Document views

All views share one filter/query model (URL-encoded, so any view state can be bookmarked or saved). Users switch views with a toolbar toggle, and the app remembers the last view per location.

- **Folders (Drive-style)**: nested folders with breadcrumbs, a sidebar tree, drag-and-drop move/upload, right-click menus, multi-select, and list or grid toggles. Uses the `folders` table (adjacency list + materialized `path` column for fast subtree queries). Each document sits in at most one folder (`folder_id` nullable). Unfiled docs show up in an "Unfiled" root.
  - **Smart folders**: saved searches shown as folders (for example "Tax 2026" or "Expiring soon"), so a doc can appear in many places without being copied.
  - Optional per-folder **mirror to disk**: original filenames follow the folder path on the filesystem (paperless "storage paths", but driven by the UI).
  - Folder-level permissions and share links, inherited by children. Rules and workflows can "move to folder".
- **Search**: one search bar with FTS + semantic results merged, facet sidebar (tags, correspondent, type, date, folder, person), highlighted snippets, and query syntax (`tag:tax after:2025 "policy number"`).
- **List/table**: dense, sortable, column picker, virtualized for 100k+ rows, bulk edit.
- **Gallery**: thumbnail grid (Immich-style), good for receipts and photos of docs.
- **Timeline**: documents grouped by document date, with year/month scrubber. Also used for per-person timelines.
- **Calendar**: due dates, expirations, and renewals from custom fields.
- **Inbox/board**: kanban-style status columns (Inbox, To do, Done/Paid), mirroring the mobile swipe queue.
- **Similarity graph**: an interactive force-directed graph showing how documents connect. Nodes are documents (or correspondents/tags as hub nodes). Edges are weighted by similarity.
  - Edge sources: embedding cosine similarity (when AI is enabled), otherwise FTS/TF-IDF text similarity, plus shared correspondent, tags, and explicit document links.
  - Modes: "neighborhood" (start from one doc, expand N hops, slider for similarity threshold) and "explore" (whole folder or search result set, auto-clustered with community detection and colored, with AI-generated cluster labels).
  - Uses: finding related paperwork (all docs about one car), spotting duplicates, discovering forgotten docs, suggesting tags/folders for a cluster ("apply tag to cluster").
  - Rendering: `sigma.js` + `graphology` (WebGL, handles thousands of nodes). The backend serves `/api/graph` with precomputed top-K neighbors per doc (refreshed by a background job), so the graph loads fast.
- **Document detail**: viewer + metadata side panel, with a "Similar documents" strip and a mini graph.

## AI and MCP

- Pluggable providers: Ollama (local first), any OpenAI-compatible endpoint, Anthropic. Everything is off by default and toggled in Settings.
- On ingest: suggested title, date, correspondent, tags, type and custom field values (amounts, due dates, policy numbers), shown as one-click "accept" chips or auto-applied by a rule.
- Embeddings (`sqlite-vec` / `pgvector`) for semantic search and "Ask your archive" chat with citations that link to pages.
- MCP tools: `search_documents`, `get_document`, `get_document_text`, `update_metadata`, `list_tags`, `upload_document`, `ask_archive`, `list_expiring`. Uses per-token scopes (read-only by default).

## Home-user "life admin" features (from researching Docspell, Mayan EDMS, Papermerge, Teedy, Papra, paperless-gpt/paperless-ai, Immich, HomeBox, Monica)

- **Expirations and reminders**: passports, licenses, insurance, warranties, subscriptions. AI-extracted dates feed a "Coming up" dashboard plus notifications.
- **Warranty and receipt tracking**: link a receipt to an item, store purchase price, track the warranty end date, and optionally import from or link to HomeBox.
- **Bills and finances**: extract amount, due date and vendor; "unpaid / paid" status; yearly spend per correspondent; **tax-year package export** (ZIP + CSV of tagged docs).
- **Household members and "about whom"**: tag docs by person or pet, with per-person timelines (medical, school, employment).
- **Life binders**: curated collections such as Emergency, Estate/Will, Home, Vehicle, Medical. One-click printable index plus an export bundle.
- **Emergency / trusted-contact access**: a time-delayed "break glass" share of chosen binders (dead-man's-switch style).
- **Sensitive vault**: extra per-document encryption at rest with re-auth to view (SSNs, IDs).
- **Asset records**: vehicles (maintenance history), home (mortgage, improvements for capital-gains basis), appliances.
- **Mobile capture**: camera scan with edge detection, perspective correction and multi-page, plus a PWA share target ("Share to Crate" from any app), with offline queued uploads.
- **Inbox zero flow**: a swipe-style review queue on mobile for new docs and their AI suggestions.
- **Duplicate and near-duplicate detection** (hash + perceptual + text similarity).
- **Retention policies**: "keep 7 years then trash" per document type.
- **Backups**: scheduled encrypted export to local disk or S3, plus restore in the setup wizard.

## Additional features (brainstorm, tagged with target phase)

### File format and PDF handling

- **Broad format support** (P2-P3): PDF, images (JPEG, PNG, HEIC from iPhones, WebP, multi-page TIFF), Office/ODF (docx, xlsx, pptx, odt via LibreOffice in `:full`), `.eml`/`.msg` (body becomes the doc, attachments become linked child docs), HTML, Markdown/TXT, ZIP (extract and ingest each file). Unknown types are still stored and searchable by filename/metadata.
- **Page-level model** (P2): documents are made of pages, so split, merge, reorder, rotate and delete-page are non-destructive edits. The original file is always kept.
- **Built-in PDF tools** (P3): split/merge, rotate, reorder via drag-and-drop thumbnails, redact (with auto-detect of SSNs, account numbers and other PII before sharing), annotate/highlight, simple signature stamp, compress.
- **Password-protected PDFs** (P3): a stored password list is tried automatically on ingest (bank statements are often locked with a known password).
- **Version history with text diff** (P3): upload a new version of a lease or policy and see what changed.
- **Voice memos and audio** (P4): optional Whisper transcription, so "note about the roof repair" becomes searchable.

### Self-hosting and reliability

- **No lock-in guarantee** (P2, differentiator): optional sidecar `.json` metadata next to each original, plus a readable folder layout, so the archive stays usable even if Crate is gone.
- **Integrity scrubbing** (P3): scheduled hash verification to detect bit rot or missing files, with a report and notifications.
- **Backups** (P3): scheduled encrypted snapshots (local, S3, SFTP), restore from the setup wizard, a "last successful backup" warning on the dashboard, and documented restic/borg-friendly layout.
- **Low-resource mode** (P1): a preset for Raspberry Pi/NAS that limits OCR concurrency, uses lighter thumbnails and turns AI off. A "status" page shows CPU/RAM/queue/storage use.
- **Reverse-proxy friendly** (P1): base path support, trusted proxies, forward-auth headers (Authelia/Authentik). Optional built-in auto-HTTPS (certmagic) for people without a proxy.
- **Observability** (P3): Prometheus `/metrics`, a log viewer in the admin UI, and job history with retry.
- **App store templates** (P7): Unraid, TrueNAS, CasaOS, Umbrel, Synology, Proxmox helper script, Helm.
- **Update notifier** (P3): shows when a new release is out, with release notes. Never auto-updates.
- **Optional encryption at rest** (P6): for the whole archive or only vault docs.

### Getting documents in (home-friendly)

- **Scan from network scanner in the UI** (P5, differentiator): SANE/eSCL (AirScan) support, so a "Scan" button in the browser drives the home scanner directly (like scanservjs) with saved profiles (duplex, DPI, color).
- **Legacy scanner targets** (P3): built-in FTP/SFTP and SMB-friendly consume share for older scan-to-folder printers, alongside WebDAV.
- **Chat bot upload** (P5): send a photo to a Telegram (later Signal/Matrix) bot and it lands in the inbox.
- **File request links** (P3): "Upload to me" links for an accountant, landlord or family member, which drop files into a chosen folder without an account.
- **Browser extension / web clipper** (P5): save a web page or order confirmation as a PDF snapshot with source URL.
- **Cloud storage sources** (P3): Google Drive, OneDrive, Dropbox, Box, pCloud, Nextcloud/WebDAV and S3, using embedded `rclone` (a Go library) so one integration covers them all. Modes: one-time import (optionally mapping the cloud folder tree to Crate folders) or ongoing watch of a chosen folder (delta/changes APIs where available). Post-action: keep, move to "processed", or delete. Dedupe by checksum, with OAuth tokens encrypted in the DB. Google Drive needs a user-supplied OAuth client, with a guided setup in the wizard; Google Takeout import is also offered. The same remotes double as backup targets. iCloud is out of scope.
- **Personal email-in address** (P3): forward-to address via IMAP catch-all (`docs+tax@yourdomain`), where the plus tag maps to a tag or folder.

### Organizing paper originals

- **Physical location tracking** (P3, differentiator): "Where is the paper copy?" field (Box 3, Filing cabinet > Taxes) plus printable **ASN QR labels** (Avery sheets). Scanning the label pulls up the digital doc.
- **Shred-safe indicator** (P6): marks docs where the digital copy is legally fine and the paper can be shredded, versus docs where you must keep the original (deeds, birth certificates).

### Smart, stand-out features

- **Key facts card + summary per doc** (P4): AI TL;DR plus extracted fields (policy #, amount, renewal date) shown at the top of the detail view.
- **Calendar feed (ICS/CalDAV)** (P6, differentiator): subscribe from a phone calendar to due dates, expirations and renewals.
- **Gap detection** (P6, differentiator): "You have monthly statements from this bank for 2025 except March" and "Your car insurance renewal is missing this year."
- **Life event checklists** (P6): templates for moving, new baby, buying a car, filing taxes, death in the family. Each lists the documents needed and links the ones you already have.
- **Translate foreign-language docs** (P4): AI translation stored as an extra text layer, so it's searchable.
- **Year in review** (P6, fun): "Your 2026 in paperwork" covering docs added, spend by category and top correspondents.
- **Home Assistant integration** (P7): sensors for inbox count, expiring docs and bills due, plus a notify service.
- **Plugin and webhook system** (P7): outbound webhooks first, then sandboxed WASM plugins for custom parsers (e.g. a specific bank's statement to CSV).
- **Family roles** (P3): owner, adult, teen (own docs only), guest (shared binders only), and a per-person private space.

### From research round 2 (paperless-ngx votes, r/selfhosted, Papra, Docspell, Trustworthy, Genius Scan)

- **Inbox review queue with visual split/merge** (P3): triage view with drag-to-split pages and auto-split on blank pages or AI-detected boundaries.
- **Manual duplex collation** (P3): "interleave + reverse" two single-sided scans.
- **Printable cover sheets** (P3): a QR sheet that pre-assigns folder/person/tags to the scan that follows.
- **Payment QR/barcode extraction** (P3): EPC and Swiss QR-bill read into amount/IBAN/reference fields.
- **Entity records** (P6, differentiator): Vehicles, Properties, Pets, Policies and Accounts as first-class "things" with key facts. Docs attach to them.
- **Spaces** (P2): separate Personal / Business / "Mum's affairs" spaces with their own taxonomy and ASN prefix.
- **Multiple correspondent roles** (P2): From / To / About per document.
- **Typed document relations** (P2): pays, supersedes, attachment-of. Superseded docs are dimmed automatically.
- **Taxonomy starter packs** (P2): country presets (US/UK/DE) for folders/kinds/fields, plus import/export.
- **Field rules** (P2): required fields per kind, multi-select fields, relative-date conditions.
- **Extraction schemas per kind** (P4): editable per-type field schemas/prompts for AI extraction.
- **Pluggable OCR routing** (P4): Tesseract / Docling / vision LLM / remote, with fallback.
- **Per-document AI exclusion + local-only AI mode** (P4).
- **Offline pocket wallet** (P5, differentiator): pinned docs and fact cards (insurance card, passport #, allergies) cached offline in the PWA.
- **Price-creep and subscription detection** (P6).
- **Retention rules engine with jurisdiction presets** (P6), feeding the shred-safe flag.
- **Advisor guest access with access receipts** (P6): time-boxed scoped access, notification on open, share-link manager.
- **Keepsakes mode** (P6): report cards and kids' art in a memory box with a yearly album.
- **Sensitivity levels** (P2): blurred thumbnails, re-auth to open, excluded from AI, hidden from kid roles.
- **Per-document view/download audit** (P2).
- **PII masking in previews** (P4): reversible masking, separate from permanent redaction.
- **Job queue UI** (P3): retry/delete/prioritize with readable errors.
- **Settings-as-code** (P3): export/import of rules, fields and settings.
- **Auto-export rules + budget-app linking** (P7): push tagged docs to rclone remotes or email, and link receipts to Firefly III / Actual Budget.

### paperless-ngx pain points to avoid

- Tags-only organization: we have Drive-style folders.
- UI that only the admin can use: design for the least technical family member first.
- Bolted-on permissions: ownership is applied on every ingest path (web, mobile, email, consume, API).
- Env-var-only configuration: every option is editable in the UI.
- Heavy footprint: keep a documented memory budget for the low-resource profile.

## Container and configuration

- Images: `ghcr.io/<org>/crate:latest` (OCR included, around 400 MB) and `:full` (adds LibreOffice for Office files). Multi-arch amd64/arm64 for Raspberry Pi and NAS boxes.
- Single volume `/data` (db, originals, archive, thumbnails, consume dir). Supports `PUID`/`PGID` and a healthcheck at `/healthz`.
- Config precedence: defaults, then `crate.yaml` (optional), then `CRATE_*` env, then DB-backed UI settings. Only needed for Postgres: `CRATE_DATABASE_URL=postgres://...`.
- Compose examples: minimal (SQLite), Postgres, plus Ollama sidecar.

## Phased roadmap

1. **Foundation**: repo scaffold, Go server, DB layer for both dialects + migrations, auth, setup wizard, design system + app shell (themes, tokens, components, command palette, i18n), Dockerfile, CI (lint, test against SQLite and Postgres, multi-arch build).
2. **Documents MVP**: upload, storage, job queue, OCR pipeline, thumbnails, FTS, folder view (Drive-style), search view, list/gallery views, detail/viewer, tags/correspondents/types, mobile-responsive layout.
3. **Ingestion and automation**: consume folder, IMAP, WebDAV, barcode splitting, matching rules, workflows, custom fields, saved views, bulk edit.
4. **AI and MCP**: provider settings, metadata suggestions, embeddings and semantic search, chat with citations, MCP server, similarity neighbors job + graph view, timeline/calendar/board views.
5. **Mobile and PWA**: installable app, camera scanning, share target, offline upload queue, review swipe queue.
6. **Life admin**: expirations/reminders, notifications, people, binders, warranties/bills, tax export, retention, emergency access.
7. **Migration and ecosystem**: paperless-ngx importer and API compat layer, backup/restore, docs site, Helm chart.

## Status audit (2026-12-12, checked against the code)

**Built**: scaffold, design system, DB layer (SQLite + Postgres, migrations 00001-00085), auth (local, API tokens with scopes, OIDC SSO, passkeys), storage (local + S3), job queue with SSE, pipeline (OCR with routing, thumbnails, dedupe, voice memo transcription), documents UI, folders and smart folders, all views, page edit and PDF tools (split, merge, rotate, reorder, collate, unlock, redact), email/cloud/WebDAV/FTP/upload-link/barcode intake, payment QR, automations with notification destinations, AI (two model roles, matching, RAG chat, suggestions, key facts, translation, vision), MCP, entities, relations, field rules, saved views, duplicates, versions with text diff, settings-as-code, PWA share target and camera scan sheet, PUID/PGID image, multi-arch CI.

**OIDC single sign-on (done, 2026-12-12)**: authorization code + PKCE (go-oidc), Admin > Single sign-on with discovery test, sealed client secret, claim and group-to-role mapping, auto-provision, linking by sub or verified email, allowed domains/required group, password-login guard with break-glass (`crate auth enable-password`, CRATE_FORCE_PASSWORD_LOGIN), CRATE_OIDC_* settings-as-code, linked identities in Settings, optional RP logout. Tested against a fake provider (httptest) only; no real IdP was available.

**Container image (done, 2026-12-12)**: image built and smoke-tested with rootless podman (`make docker`, `scripts/smoke.sh`: setup, OCR of an image-only PDF, tools, non-root, health, restart; 618 MB). `docker/compose.lab.yaml`, Quadlet `docker/crate.container`, optional `PG_CLIENT` build arg for pg_dump, CI builds amd64, smoke-tests it, then pushes multi-arch runtime and full images on non-PR runs. The CI workflow itself has only been linted (actionlint), not run, and nothing has been pushed to a registry.

**Reliability (done)**: backups with restore (CLI and setup wizard), integrity scrubs, metadata sidecars, metrics, log viewer, update notifier, low-resource gate, reverse proxy awareness.

**Capture and organizing (done)**: eSCL scanners, SMB compose file, Telegram bot, web clipper extension, locations and ASN labels (/asn/:n), cover sheets, retention flags.

**Smart extras (done)**: ICS calendar feeds, key facts and summaries, gaps, checklists, year in review, translation, version diff, PII detect/redact, starter packs, OCR routing, voice memos, Home Assistant summary.

**Access (done)**: roles (owner, adult, teen, guest), spaces, three sensitivity tiers with re-authentication, share links, expiring guests, extended audit log, passkeys. Feeds, HA summary, year in review, gaps, sidecars and notifications never expose sensitive or secret documents; scans and cover sheets are per creator.

**Remaining / not done**: vault-style at-rest encryption of originals (intentionally not built); Postgres coverage is a throwaway-container run (`make test-pg`), not in CI; real eSCL scanners, Whisper transcription and vision models are only tested against fakes; CalDAV is out of scope (ICS feed only); checklists are household-wide (items and names visible to all roles, attached documents are filtered); PWA offline queue and review swipe queue (`pwa-mobile`, in progress).

**Parked**: paperless-ngx importer and compat API (`migration`), life-admin package (binders, warranties and bills, tax export, emergency access, price creep, keepsakes, wallet), docs site and app-store templates.
