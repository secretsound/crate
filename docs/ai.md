# AI, MCP and extras

Crate is a document archive first. These features sit on top of it, and they
are off until an administrator turns them on under Admin → AI.

What they add is a way for a model to use the archive. Crate can suggest a
title, tags and dates when a document arrives, answer a question in Ask with
the page it used, and let your own assistant search the same documents. That
assistant might be the Ask box, or an MCP client you already run: a chat app,
a coding agent, a workflow. Point it at `POST /mcp` with an API token. A read
token can search and read. A write token can also file and update. The
documents never have to leave your machine if the model is local (Ollama).
An OpenAI-compatible endpoint or Anthropic works too. Local-only mode refuses
cloud providers.

Secrets are encrypted at rest. A document can be excluded from suggestions,
embeddings and chat, and anything marked sensitive or secret is left out.

Two models are configured separately, each with its own provider (Ollama or an
OpenAI-compatible endpoint; Anthropic for the assistant only), base URL, API
key and model:

- **Matching model** (embeddings): small and fast, ideally local. Used for semantic search, the similarity graph, and automatic matching.
- **Assistant model** (chat): used for Ask, metadata extraction, and as the fallback when matching is unsure.

## Automatic matching

When a document is processed, Crate scores your existing tags, entities,
senders, kinds (and optionally folders) by combining the similarity of the
option name to the document with a vote from the nearest already-labeled
documents. A score at or above the auto-apply threshold (default 82%) is
applied and logged. Between the suggest threshold (default 60%) and that, it
appears as a suggestion chip. Below it, and if the assistant is enabled, the
assistant receives an excerpt and the closest options and either picks one or
proposes a new name. Proposals for new options show as **New** and are only
created when you accept them. Thresholds, targets and the fallback are tunable
on the AI page, which also shows recent activity, can re-run matching on
existing documents, and has a dry-run box to see what a document would match.

Ask the archive at `/ask`, or connect a client to `POST /mcp` (streamable
HTTP) with `Authorization: Bearer crate_…`. A token's scope is `read` or
`write`. Existing tokens are read-only for MCP until you create one with write
scope. Read-only tokens cannot update metadata or upload. The default SQLite
build stores embeddings as blobs and ranks them in process. sqlite-vec is used
when the database provides it.

`upload_document` takes the file and its filing in one call: `title`,
`documentDate`, `notes`, `location`, `folder`, `tags`, `entities`,
`correspondent`, `documentType`, `spaceId` and `sensitivity`. Each of those
is an id or a name (`folder` may also be a path such as `/Taxes/2025`).
`update_metadata` accepts the same names in `folderId`, `correspondentId`,
`documentTypeId`, `tagIds` and `entityIds`. Search filters are names inside
the query (`entity:Nova`, `tag:tax`, `from:acme`, `type:receipt`,
`folder:Taxes`).

`search_documents` returns the matching passage. Semantic hits, and hybrid
hits that matched an embedding, also include `score` (cosine similarity from
0 to 1, where 1 is the same meaning) and `page` (the 1-based page of that
passage). Keyword hits have no score. Set `minScore` to drop embedding hits
below a floor. Passages under about 0.2 are weak, which is the same cutoff
Ask uses before it ignores a passage. Each hit also includes the document
date, folder path, correspondent, kind, tags, entities, and custom fields
keyed by field key. Use those fields for amounts and dates. A passage can
place a label next to the wrong amount when OCR read the page column by
column, and a score does not repair that.

`GET /api/v1/documents?entity=Nova` accepts a name too; an unknown name is an
error, not an empty list. A second upload of the same bytes returns the
existing document and does not change its metadata.

## Smart extras

- **Calendar feed.** Notifications → Calendar creates a secret subscription URL (`/cal/<token>.ics`, or `webcal://`) with every date custom field as an all-day event, reminders 7 days and 1 day before, and a link back to the document. A feed can be limited to people, kinds and tags. Only a hash of the token is stored, so rotate the feed to get a new URL. The old one stops working at once. The URL is the credential (no cookie), which is how calendar apps can subscribe. CalDAV (two-way sync) is out of scope.
- **Key facts.** A card at the top of a document shows an AI summary and the key fields. Each Kind can define which fields to extract and an extra prompt (Kinds page). Excluded documents are never sent to the model.
- **Missing documents.** A daily job finds recurring series per sender (monthly, quarterly or yearly, from at least three documents) and flags missing periods and missing renewals. Findings can be dismissed or snoozed (`/gaps`) and fire the `gap.detected` automation trigger.
- **Life event checklists.** Templates for moving, a new baby, buying a car, taxes and a death in the family. Items tick themselves when matching documents already exist.
- **Year in review** (`/year-in-review/<year>`): documents added, spend from money fields, top senders, busiest month and longest upload streak.
- **Translation.** The Text tab of a document can translate it with the assistant model. The translation is a second, searchable text layer. The original is never changed.
- **Starter packs.** US, UK and DE presets of folders, kinds, fields and tags (first-run checklist and Import & export). Applying a pack only adds. Nothing you already have is changed or removed.
- **Text recognition engines** (AI page). Scanned pages go through an ordered chain: the built-in OCR (ocrmypdf/tesseract, default), a vision model through the assistant role (handwriting, poor scans) and a remote HTTP OCR service. The next engine takes over when one is unavailable, fails or reads poorly (confidence below the threshold). The vision engine respects AI on/off, local-only and excluded documents.
- **Voice memos.** Upload m4a, mp3, wav or ogg and Crate sends it to an OpenAI-compatible `POST {url}/audio/transcriptions` (Whisper; AI page). The transcript becomes the searchable text and a one-page PDF preview. With no service configured, or for documents excluded from AI, the audio is kept and the processing log says transcription was skipped.

## Remote OCR contract

The remote engine sends `POST <url>` as `multipart/form-data` with the page
file in `file` (PDF or image) and the language codes in `languages` (for
example `eng+deu`), plus `Authorization: Bearer <token>` when a token is set.
It expects `200` with JSON `{"text": "…", "confidence": 0.0-1.0}`.
`confidence` is optional. Any other reply counts as a failure and the next
engine runs.

## Home Assistant

`GET /api/v1/ha/summary` returns a small JSON document for Home Assistant (or
anything that polls). It needs only a **read** API token (Automate → API
tokens) and counts what that user can see.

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
- `backup.status` is `ok`, `overdue`, `failed`, `never`, `running` or `disabled`. `backup` is `null` when backups are unavailable.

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
