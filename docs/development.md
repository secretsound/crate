# Development

Develop inside the [dev container](../.devcontainer/README.md). It already has
Go, Deno, the OCR tools, and the editor extensions, so the host only needs
Docker or Podman.

## Dev container

- **Cursor or VS Code:** install the Dev Containers extension, open this repo, and run **Dev Containers: Reopen in Container**.
- **GitHub Codespaces:** **Code → Codespaces → Create codespace**.

The first start runs `post-create.sh`, which downloads Go modules and the frontend dependencies. Data goes to `/workspaces/crate/data`.

```sh
go run ./cmd/crate serve      # API on http://localhost:8080 (or: air, for live reload)
cd web && deno task dev       # UI on http://localhost:5173, proxied to the API
cd web && deno task story     # component catalog on http://localhost:6006
```

Ports 8080, 5173, and 6006 are forwarded. To use Postgres instead of SQLite, follow the profile steps in the [dev container readme](../.devcontainer/README.md).

## Make targets

`make` is how you test, build, and produce the container image. Run these inside the dev container, or on a host that already has Go 1.26+ and Deno 2. On a host, OCR is optional (`poppler-utils`, `ocrmypdf`, `tesseract`, `libvips-tools`). Crate starts without them and logs what is missing.

```sh
make dev          # backend on :8080, data in ./data
make test         # Go tests on SQLite
make test-pg      # Go tests on SQLite and a throwaway Postgres
make build        # production binary with the UI embedded
make docker       # container image crate:dev
```

Frontend checks, from `web/`:

```sh
deno task check && deno task test && deno task build
deno task dev     # after `deno install`, if you are not using the dev container's post-create step
```

The UI can also run alone against an in-browser mock API, with no backend: `cd web && VITE_MOCK=1 deno task dev`.

## Repository layout

```
cmd/crate/          CLI: serve, migrate, backup, restore, auth, healthcheck, version
internal/api/       REST handlers, auth middleware, SSE, SPA serving
internal/store/     database layer, migrations (sqlite/ and postgres/), FTS
internal/search/    search query syntax parser
internal/pipeline/  text extraction, OCR, thumbnails
internal/ingest/    uploads, email, cloud, WebDAV, FTP, file requests, barcodes
internal/jobs/      database-backed job queue and workers
internal/auth/      passwords, sessions, tokens, OpenID Connect
internal/sso/       SSO settings, group mapping, redirect URL
internal/access/    roles, spaces, sensitivity
internal/storage/   local filesystem and S3-compatible storage
internal/events/    in-process pub/sub for SSE
web/                Vue 3 frontend (embedded into the binary)
docker/             compose examples and container entrypoint
docs/               the guides linked from the README
extensions/clipper/ browser extension (no build step)
```
