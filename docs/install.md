# Install and configuration

Run the container image. It contains the server, the web app, and the OCR tools. One volume, `/data`, holds the database, originals, archive PDFs, thumbnails, and the consume folder. The process listens on port 8080. A health check calls `crate healthcheck`.

No image is published yet. Build `crate:dev` from a checkout, then start it. When a release image exists it will be `ghcr.io/secretsound/crate` (and `ghcr.io/secretsound/crate:full` for the LibreOffice build). Until then, use the commands below.

## Docker

```sh
docker build -t crate:dev .
docker run -d --name crate --restart unless-stopped \
  -p 8080:8080 \
  -e PUID="$(id -u)" -e PGID="$(id -g)" \
  -v crate-data:/data \
  crate:dev
```

Open <http://localhost:8080> and create the admin account. `docker logs crate` shows startup. `docker volume inspect crate-data` finds the volume on the host.

## Podman

Rootless Podman maps the container user to you, and SELinux needs the volume labeled:

```sh
podman build --format docker -t crate:dev .
mkdir -p "$HOME/crate-data"
podman run -d --name crate --restart unless-stopped \
  --userns=keep-id \
  -p 8080:8080 \
  -e PUID="$(id -u)" -e PGID="$(id -g)" \
  -v "$HOME/crate-data:/data:Z" \
  crate:dev
```

`--format docker` keeps the image health check, which Podman's default OCI format drops. `--userns=keep-id` plus `PUID` and `PGID` makes files in `~/crate-data` yours. `:Z` is the SELinux label. Skip it on a host that does not use SELinux.

## Make and Compose

From this repository, `make docker` builds `crate:dev` and `make docker-run` starts it. `make` uses Podman when `podman` is on the path, otherwise Docker. Override the port and data directory with `PORT` and `DATA`.

Compose builds the same image and stores data in `./data` next to the compose file:

```sh
docker compose -f docker/compose.yaml up -d --build
# podman compose -f docker/compose.yaml up -d --build
```

| File | What it runs |
| --- | --- |
| [`docker/compose.yaml`](../docker/compose.yaml) | Crate with SQLite |
| [`docker/compose.postgres.yaml`](../docker/compose.postgres.yaml) | Crate plus Postgres. Change the password in that file first |
| [`docker/compose.lab.yaml`](../docker/compose.lab.yaml) | Home-lab version of `compose.yaml`: Podman friendly (`keep-id`, `:Z`), commented single sign-on and proxy settings, and optional `--profile postgres` and `--profile ollama` |
| [`docker/crate.container`](../docker/crate.container) | Podman Quadlet for a systemd user service on Fedora. Copy it to `~/.config/containers/systemd/` and run `systemctl --user daemon-reload && systemctl --user start crate` |
| [`docker/compose.smb.yaml`](../docker/compose.smb.yaml) | Adds a Samba share of the consume folder. Use it with `compose.yaml`. See [Sources](sources.md) |

## After it starts

- The setup wizard creates the owner account. Later visits go to the login page.
- Put files in the `consume` directory inside the volume (`~/crate-data/consume`, `./data/consume`, or `docker exec` into a named volume). Crate imports them once they stop growing.
- `PUID` and `PGID` are the user and group that own those files. The default in the image is `1000:1000`. Set them to your account when the volume is a folder you want to browse from the host.
- Mount extra host folders when you want another directory scanned, for example `-v /mnt/nas/scans:/mnt/scans:Z`, then add `/mnt/scans` as a folder source in the app.

## Updating

The volume is the archive. Rebuilding the image does not touch it.

```sh
docker build -t crate:dev .
docker rm -f crate
# then the same docker run or podman run as above
```

With Compose, `docker compose -f docker/compose.yaml up -d --build` recreates the container and leaves `./data` in place. Take a backup from Admin → Import & export before you update. See [Operations](operations.md).

## Image variants

| Image | Build | Includes |
| --- | --- | --- |
| `crate:dev` | `docker build -t crate:dev .` or `make docker` | OCR, thumbnails, the web app |
| `crate:dev-full` | `docker build --target full -t crate:dev-full .` or `make docker-full` | The same, plus LibreOffice for Office and ODF files |

To tag a name you will push later:

```sh
make docker IMAGE=ghcr.io/secretsound/crate TAG=dev
```

Postgres backups from inside the image need a matching `pg_dump`. The default image does not include it. Build with `--build-arg PG_CLIENT=17` (or `make docker PG_CLIENT=17`) when Crate itself should dump a Postgres 17 database. With SQLite you do not need it.

## Configuration

Everything is optional. Settings are read from defaults, then an optional
`crate.yaml` (in the working directory or `$CRATE_DATA_DIR`), then environment
variables. Most day-to-day options are edited in the browser and stored in the
database.

| Variable | Default | Purpose |
| --- | --- | --- |
| `CRATE_DATA_DIR` | `/data` (falls back to `./data`) | All persistent data |
| `CRATE_DATABASE_URL` | `sqlite://$DATA/crate.db` | Or `postgres://user:pass@host/db` |
| `CRATE_LISTEN` | `:8080` | HTTP listen address |
| `CRATE_BASE_PATH` | (empty) | Serve under a sub-path, e.g. `/crate` |
| `CRATE_LOW_RESOURCE` | `false` | One worker and lighter processing (Raspberry Pi or NAS). See [Operations](operations.md#memory-budget) |
| `CRATE_WORKERS` | auto | Number of concurrent processing jobs |
| `CRATE_OCR_LANGUAGES` | `eng` | Tesseract languages, e.g. `eng+deu` |
| `CRATE_CONSUME_ENABLED` | `true` | Watch `$DATA/consume` |
| `CRATE_CONSUME_SUBDIRS_AS_FOLDERS` | `false` | `consume/Taxes/2025/x.pdf` goes into folder `/Taxes/2025` |
| `CRATE_MAX_UPLOAD_MB` | `1024` | Maximum upload request size |
| `CRATE_LOG_LEVEL` / `CRATE_LOG_FORMAT` | `info` / `text` | Logging (`json` for log shippers) |
| `CRATE_ACME_DOMAIN` / `CRATE_ACME_EMAIL` | (empty) | Built-in HTTPS. See [Reverse proxy and TLS](operations.md#reverse-proxy-and-tls) |
| `CRATE_UPDATE_URL` | build-time default | Release source for the opt-in update check |
| `CRATE_BACKUP_PASSPHRASE` | (empty) | Passphrase for `crate backup` / `crate restore` when not typed |

With `CRATE_BASE_PATH=/crate` the UI, API and PWA all live under
`http://host/crate/`. Point the reverse proxy at Crate without stripping the
prefix.

OCR language and mode can also be changed in the app (`ocrLanguages`,
`ocrMode`: `skip`, `redo`, `force` or `off`).

Single sign-on variables are listed in [Single sign-on](sso.md).

## Check an image

`make docker-smoke` (or `scripts/smoke.sh crate:dev`) starts the image on a spare port, runs the setup, uploads a scan, waits for OCR, checks the tools, the non-root user and the health check, restarts it, and deletes everything again. Pass `SMOKE_RUN_ARGS="--userns=keep-id -e PUID=$(id -u) -e PGID=$(id -g)"` to test the rootless Podman layout.
