# Crate development image: Go + Deno + the same document-processing tools
# the production image ships, plus Go dev tooling.
ARG VARIANT=bookworm
ARG DENO_VERSION=2.9.9

FROM denoland/deno:bin-${DENO_VERSION} AS deno

FROM mcr.microsoft.com/devcontainers/base:${VARIANT}

ARG GO_VERSION=1.27.5
ARG GOLANGCI_LINT_VERSION=2.16.0
ARG GOOSE_VERSION=3.30.2
ARG AIR_VERSION=1.67.5
ARG DELVE_VERSION=1.27.2

SHELL ["/bin/bash", "-o", "pipefail", "-c"]

# Runtime processing tools (match production) + database clients.
RUN apt-get update \
    && export DEBIAN_FRONTEND=noninteractive \
    && apt-get install -y --no-install-recommends \
        ocrmypdf \
        tesseract-ocr \
        tesseract-ocr-eng \
        tesseract-ocr-deu \
        tesseract-ocr-fra \
        tesseract-ocr-spa \
        ghostscript \
        unpaper \
        pngquant \
        poppler-utils \
        libvips-tools \
        imagemagick \
        sqlite3 \
        postgresql-client \
        file \
        jq \
        unzip \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/*

# Go (official tarball, checksum-verified, arch-aware).
ENV GOROOT=/usr/local/go \
    GOPATH=/home/vscode/go \
    GOTOOLCHAIN=local
ENV PATH=${GOPATH}/bin:${GOROOT}/bin:${PATH}
RUN ARCH="$(dpkg --print-architecture)" \
    && case "${ARCH}" in amd64|arm64) ;; *) echo "unsupported arch ${ARCH}" >&2; exit 1 ;; esac \
    && TARBALL="go${GO_VERSION}.linux-${ARCH}.tar.gz" \
    && curl -fsSLo "/tmp/${TARBALL}" "https://dl.google.com/go/${TARBALL}" \
    && echo "$(curl -fsSL "https://dl.google.com/go/${TARBALL}.sha256")  /tmp/${TARBALL}" | sha256sum -c - \
    && tar -C /usr/local -xzf "/tmp/${TARBALL}" \
    && rm "/tmp/${TARBALL}" \
    && printf 'export GOPATH=%s\nexport GOTOOLCHAIN=local\nexport PATH="%s/bin:%s/bin:$PATH"\n' \
        "${GOPATH}" "${GOPATH}" "${GOROOT}" > /etc/profile.d/go.sh

# Deno (official binary image).
COPY --from=deno /deno /usr/local/bin/deno

# golangci-lint + goose (release binaries, arch-aware).
RUN ARCH="$(dpkg --print-architecture)" \
    && GL="golangci-lint-${GOLANGCI_LINT_VERSION}-linux-${ARCH}" \
    && curl -fsSLo "/tmp/${GL}.tar.gz" "https://github.com/golangci/golangci-lint/releases/download/v${GOLANGCI_LINT_VERSION}/${GL}.tar.gz" \
    && curl -fsSL "https://github.com/golangci/golangci-lint/releases/download/v${GOLANGCI_LINT_VERSION}/golangci-lint-${GOLANGCI_LINT_VERSION}-checksums.txt" \
        | grep " ${GL}.tar.gz\$" | sed "s#  #  /tmp/#" | sha256sum -c - \
    && tar -xzf "/tmp/${GL}.tar.gz" -C /tmp \
    && install -m 0755 "/tmp/${GL}/golangci-lint" /usr/local/bin/golangci-lint \
    && rm -rf "/tmp/${GL}" "/tmp/${GL}.tar.gz" \
    && case "${ARCH}" in amd64) GA=x86_64 ;; arm64) GA=arm64 ;; esac \
    && curl -fsSLo /usr/local/bin/goose "https://github.com/pressly/goose/releases/download/v${GOOSE_VERSION}/goose_linux_${GA}" \
    && chmod 0755 /usr/local/bin/goose

# air (live reload) + delve (debugger), built with the pinned toolchain.
RUN GOBIN=/usr/local/bin GOPATH=/tmp/gopath GOCACHE=/tmp/gocache \
        go install "github.com/air-verse/air@v${AIR_VERSION}" \
    && GOBIN=/usr/local/bin GOPATH=/tmp/gopath GOCACHE=/tmp/gocache \
        go install "github.com/go-delve/delve/cmd/dlv@v${DELVE_VERSION}" \
    && rm -rf /tmp/gopath /tmp/gocache

# Pre-create cache dirs owned by vscode so named volumes inherit the ownership.
ENV DENO_DIR=/home/vscode/.cache/deno
RUN mkdir -p /home/vscode/go/pkg/mod /home/vscode/.cache/go-build /home/vscode/.cache/deno \
    && chown -R vscode:vscode /home/vscode/go /home/vscode/.cache

USER vscode
