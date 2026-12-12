# Crate Dev Container

A ready-to-code environment with everything Crate needs, so you don't have to install Go, Deno, or the OCR stack locally.

**Included:** Go 1.27.5, Deno 2.9.9, golangci-lint, goose, air, delve, OCRmyPDF, Tesseract (eng/deu/fra/spa), Ghostscript, unpaper, poppler-utils, libvips, ImageMagick, sqlite3, psql, plus the Docker CLI (talks to the host daemon) and the GitHub CLI.

## Open it

- **VS Code / Cursor:** install the Dev Containers extension, open the repo, then run **"Dev Containers: Reopen in Container"**.
- **GitHub Codespaces:** go to **Code → Codespaces → Create codespace**.

On first start, `post-create.sh` runs `go mod download` and `cd web && deno install`.

## Run

```sh
# Backend (http://localhost:8080)
go run ./cmd/crate serve      # or: air   (live reload)

# Frontend (http://localhost:5173, proxies /api to :8080)
cd web && deno task dev

# Component stories (http://localhost:6006)
cd web && deno task story
```

Data (SQLite DB, documents) goes to `CRATE_DATA_DIR=/workspaces/crate/data`.

## Ports

| Port | Service                 |
| ---- | ----------------------- |
| 8080 | Crate API (Go)          |
| 5173 | Vite dev server (opens) |
| 6006 | Histoire                |

## Using Postgres instead of SQLite

SQLite is the default. To add a Postgres 17 + pgvector service:

1. Create `.devcontainer/.env` containing `COMPOSE_PROFILES=postgres` (this file is gitignored).
2. Run **"Dev Containers: Rebuild Container"**.
3. Point Crate at it:

   ```sh
   export CRATE_DATABASE_URL='postgres://crate:crate@postgres:5432/crate?sslmode=disable'
   psql "$CRATE_DATABASE_URL"   # sanity check
   ```

   To make this permanent, uncomment `CRATE_DATABASE_URL` in `compose.yaml`.

## Notes

- Go module, build, and Deno caches live in named volumes, so they survive rebuilds.
- `docker` inside the container uses the host daemon (docker-outside-of-docker), so you can build the production image from here. Bind-mount paths in those commands refer to the *host* filesystem.
- Rootless Podman: set `"dev.containers.dockerPath": "podman"` in your editor. If you hit file-permission errors on the workspace, add `userns_mode: keep-id` to the `dev` service.
