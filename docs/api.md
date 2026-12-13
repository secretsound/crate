# API

The REST API lives under `/api/v1`. It accepts a session cookie (from the web
UI) or an API token. Create one with `POST /api/v1/auth/tokens` and send it as
`Authorization: Bearer crate_...`. Cookie-authenticated write requests must
include the header `X-Requested-With: crate`. API tokens can also be created
and revoked under Automate → API tokens. A token has `read` (the default) or
`write` scope. Read tokens get `403 insufficient_scope` on `POST`, `PUT`,
`PATCH` and `DELETE` (except `POST /auth/logout`).

`GET /api/v1/documents` filters with `folderId`, `unfiled=true` (no folder),
`inbox=true` (no folder and no tags, the same rule as the dashboard's inbox
count), `tagId`, `correspondentId`, `documentTypeId`, `status`, `entity`
(repeat it or pass a comma list; documents about every listed entity) and
`dateFrom` / `dateTo` (inclusive `YYYY-MM-DD`, on the document date or the
upload day when there is none).

`entity` accepts an id or a name (`entity=Nova` and `entity=<id>` both work;
matching ignores case). An unknown name is `400 invalid_reference`, so a typo
does not look like an empty archive. Search uses the same names as
`entity:Nova`.

`POST /api/v1/documents` is `multipart/form-data`. Repeat `file` for several
files. Optional fields file each document in the same request, so an ingest
script does not have to upload and then patch: `title` (applied only when the
request has one file), `documentDate` (`YYYY-MM-DD`), `notes`, `location`,
`folderId` or `folder` (an id, a unique name, or a path such as
`Taxes/2025`), `tagIds` or `tags`, `entityIds` or `entities`,
`correspondentId` or `correspondent`, `documentTypeId` or `documentType`
(also `kind`), `spaceId` and `sensitivity` (`normal`, `sensitive` or
`secret`). Names are matched case-insensitively. A name that matches nothing
is `400 invalid_reference` and nothing is stored. A folder name that matches
more than one folder needs an id or a path. Repeat a field or separate values
with commas. A document `PATCH` accepts the same ids or names for folder,
correspondent, kind, `tagIds` and `entityIds`.

Entities are the people, pets, vehicles, properties, organizations and other
things documents are about (`/api/v1/entities`, with `/people` kept as an
alias). A document can have several. `entityIds` on a document `PATCH`
replaces the set, and `/documents/bulk` accepts `addEntities`,
`removeEntities` and `setEntities`. Search understands `entity:Name`.

Home Assistant and other pollers can use `GET /api/v1/ha/summary` with a read
token. The response shape and a sample `configuration.yaml` are in
[AI and extras](ai.md#home-assistant).
