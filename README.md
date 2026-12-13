# Crate

Crate is a self-hosted document archive with modern features: OCR, folders,
search, and the ways paper actually shows up (email, a scanner, a phone). It
is the filing cabinet. AI is one more way to use it.

You upload or scan a document. Crate reads it, files it with tags, senders and
kinds, and keeps the original. Search works whether or not a model is
configured. When you do turn AI on, that same archive is what the model
searches. That is retrieval over your own documents, usually called RAG. Ask
a question in Crate, or connect your own assistant, and the answer comes from
your documents, with the page it used. Household paperwork
fits. So do the notes and PDFs you want a coding agent or a home assistant to
be able to look up. The archive is still yours, on your machine, if you never
enable any of that.

![Crate home screen: stats, recently added documents and the inbox](web/docs/screenshots/home.png)

<p align="center">
  <img src="web/docs/screenshots/search.png" alt="Search with highlighted matches and facets" width="49%">
  <img src="web/docs/screenshots/document-dark.png" alt="Document viewer in dark mode" width="49%">
</p>

- **One container, one volume.** A setup wizard creates the first account. No environment variables are required.
- **SQLite by default, Postgres if you want it.** Full-text search works on both.
- **OCR that keeps the original.** OCRmyPDF and Tesseract produce a searchable PDF. The file you uploaded is stored unchanged, by content hash.
- **The ways paper actually arrives.** Email, cloud drives, network scanners, a consume folder, a phone camera, and a browser clipper.
- **An archive an AI can search.** Suggestions and Ask can use a local model (Ollama) or a cloud one. Any MCP client can search and read the archive with a token you scope. Sensitive documents stay out of it. Details are in [docs/ai.md](docs/ai.md).

This is early software. It is usable as a home archive. A paperless-ngx importer and a few life-admin extras are still planned.

## Run the image

The image is how you run Crate. One container serves the site and the API, OCR included. Everything you keep lives in a single `/data` volume. No environment variables are required. Open <http://localhost:8080> and the setup wizard creates the first account.

Nothing is published to a registry yet, so build the image from a checkout. Docker:

```sh
docker build -t crate:dev .
docker run -d --name crate --restart unless-stopped \
  -p 8080:8080 \
  -e PUID="$(id -u)" -e PGID="$(id -g)" \
  -v crate-data:/data \
  crate:dev
```

Podman, including rootless on Fedora:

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

From this repo, `make docker` and `make docker-run` do the same thing and pick Podman when it is installed. Compose is the other way:

```sh
docker compose -f docker/compose.yaml up -d --build
```

`PUID` and `PGID` are the user that owns files in the volume (the commands above use your account). Drop files into `consume` inside the volume and Crate imports them. Rebuild and recreate the container to update. The volume keeps the database and the documents.

`make docker-full` is the same image plus LibreOffice, for Word, Excel, and other Office files. Postgres, scan-to-folder shares, and the rest of the settings are in [docs/install.md](docs/install.md).

## Develop

Use the dev container. In Cursor or VS Code, run **Dev Containers: Reopen in Container**. GitHub Codespaces works the same way. Go, Deno, and the OCR tools are already installed, and the first start downloads dependencies.

```sh
go run ./cmd/crate serve    # API on http://localhost:8080
cd web && deno task dev     # UI on http://localhost:5173
```

`make` is how you test and build from there: `make test`, `make build`, `make docker`. Host setup and the rest of the targets are in [docs/development.md](docs/development.md).

## Documentation

The longer guides live in [docs/](docs/README.md), next to the code:

| | |
| --- | --- |
| [Install and configuration](docs/install.md) | Container, environment, Postgres |
| [Operations](docs/operations.md) | Backups, `/data` layout, integrity, metrics, reverse proxy |
| [Access](docs/access.md) | Roles, spaces, sharing, guests, audit |
| [Single sign-on](docs/sso.md) | OpenID Connect |
| [Sources](docs/sources.md) | Email, cloud, scanners, clipper, labels, retention |
| [AI](docs/ai.md) | Suggestions, Ask, and connecting your own assistant |
| [API](docs/api.md) | Tokens and document filters |
| [Development](docs/development.md) | Dev container, then the make targets |

## License

[AGPL-3.0](LICENSE)
