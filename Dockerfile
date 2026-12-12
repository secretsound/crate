# syntax=docker/dockerfile:1.7
#
# Crate: single-container document archive.
#   docker build -t crate .
#   docker run -p 8080:8080 -v crate-data:/data crate

ARG DENO_VERSION=2.9.9
ARG GO_VERSION=1.27

# --- 1. Frontend -------------------------------------------------------------
FROM --platform=$BUILDPLATFORM denoland/deno:${DENO_VERSION} AS web
WORKDIR /web
COPY web/deno.json web/deno.lock* web/package.json* ./
RUN deno install
COPY web/ ./
RUN deno task build && test -f dist/index.html

# --- 2. Backend (static, CGO-free, cross-compiled) ---------------------------
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-bookworm AS build
WORKDIR /src
ENV GOTOOLCHAIN=auto
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY web/embed.go ./web/embed.go
COPY --from=web /web/dist ./web/dist
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/crate ./cmd/crate

# --- 3. Runtime --------------------------------------------------------------
FROM debian:bookworm-slim

ARG DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates tini tzdata \
        ocrmypdf ghostscript unpaper pngquant \
        tesseract-ocr tesseract-ocr-eng tesseract-ocr-deu tesseract-ocr-fra \
        tesseract-ocr-spa tesseract-ocr-ita tesseract-ocr-nld tesseract-ocr-por \
        poppler-utils libvips-tools \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 1000 crate \
    && useradd --uid 1000 --gid crate --home-dir /home/crate --create-home --shell /usr/sbin/nologin crate \
    && mkdir -p /data && chown crate:crate /data

COPY --from=build /out/crate /usr/local/bin/crate
COPY --chmod=755 docker/entrypoint.sh /usr/local/bin/entrypoint.sh

ENV CRATE_DATA_DIR=/data \
    CRATE_LISTEN=:8080 \
    PUID=1000 \
    PGID=1000

VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 CMD ["crate", "healthcheck"]

ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/entrypoint.sh"]
CMD ["crate", "serve"]
