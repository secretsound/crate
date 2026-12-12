VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
# Container image name/tag. Override to match your registry: make docker IMAGE=registry.example/crate
IMAGE   ?= crate
TAG     ?= dev
# podman when installed (Fedora), otherwise docker.
ENGINE  ?= $(shell command -v podman >/dev/null 2>&1 && echo podman || echo docker)
# podman defaults to the OCI image format, which drops HEALTHCHECK; docker format keeps it.
BUILD_FLAGS ?= $(if $(filter podman,$(ENGINE)),--format docker,)
# Host port and data directory for `make docker-run`.
PORT    ?= 8080
DATA    ?= $(HOME)/crate-data
# Set PG_CLIENT=17 to add pg_dump/pg_restore to the image (PostgreSQL backups).
PG_CLIENT ?=
PG_URL  ?= postgres://crate:crate@localhost:55432/crate?sslmode=disable

.PHONY: all build build-go web dev run test test-pg pg-up pg-down vet fmt lint docker docker-full docker-run docker-smoke clean

all: build

## build: frontend + backend into ./bin/crate
build: web build-go

## build-go: backend only (embeds whatever is in web/dist)
build-go:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/crate ./cmd/crate

## web: build the Vue app into web/dist
web:
	cd web && deno install && deno task build

## dev: run the backend with ./data (use `deno task dev` in web/ for the UI)
dev:
	CRATE_DATA_DIR=./data go run ./cmd/crate serve

run: build
	CRATE_DATA_DIR=./data ./bin/crate serve

## test: unit + API tests on SQLite
test:
	go test -race ./...

## test-pg: tests against SQLite and a throwaway Postgres container
test-pg: pg-up
	CRATE_TEST_POSTGRES_URL="$(PG_URL)" go test -race -count=1 -p 1 ./...

pg-up:
	@# A stopped or half-dead leftover container made the readiness loop spin forever; replace it.
	@if [ "$$(docker inspect -f '{{.State.Running}}' crate-test-pg 2>/dev/null)" != "true" ]; then \
		docker rm -f crate-test-pg >/dev/null 2>&1 || true; \
		docker run -d --rm --name crate-test-pg -e POSTGRES_USER=crate -e POSTGRES_PASSWORD=crate \
			-e POSTGRES_DB=crate -p 55432:5432 postgres:17-alpine >/dev/null; \
	fi
	@for i in $$(seq 1 120); do docker exec crate-test-pg pg_isready -U crate >/dev/null 2>&1 && exit 0; sleep 0.5; done; \
		echo "postgres did not become ready" >&2; exit 1

pg-down:
	-docker rm -f crate-test-pg

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal web/embed.go

lint: vet
	@test -z "$$(gofmt -l cmd internal web/embed.go)" || (gofmt -l cmd internal web/embed.go; exit 1)

## docker: build the container image (IMAGE:TAG, also tagged IMAGE:latest-local)
docker:
	$(ENGINE) build $(BUILD_FLAGS) --build-arg VERSION=$(VERSION) --build-arg PG_CLIENT=$(PG_CLIENT) \
		-t $(IMAGE):$(TAG) -t $(IMAGE):latest-local .

## docker-full: same, plus LibreOffice for Office/ODF conversion (IMAGE:TAG-full)
docker-full:
	$(ENGINE) build $(BUILD_FLAGS) --target full --build-arg VERSION=$(VERSION) --build-arg PG_CLIENT=$(PG_CLIENT) \
		-t $(IMAGE):$(TAG)-full -t $(IMAGE):latest-local-full .

## docker-run: run the image on http://localhost:$(PORT) with data in $(DATA)
## (rootless podman: files appear owned by you; :Z relabels the folder for SELinux)
docker-run:
	mkdir -p "$(DATA)"
	$(ENGINE) run -d --name crate --restart unless-stopped -p $(PORT):8080 \
		$(if $(filter podman,$(ENGINE)),--userns=keep-id -e PUID=$$(id -u) -e PGID=$$(id -g),-e PUID=$$(id -u) -e PGID=$$(id -g)) \
		-v "$(DATA):/data:Z" $(IMAGE):$(TAG)
	@echo "Crate is starting on http://localhost:$(PORT)"

## docker-smoke: start the image, set it up, upload a scan and check OCR, then clean up
docker-smoke:
	ENGINE=$(ENGINE) ./scripts/smoke.sh $(IMAGE):$(TAG)

clean:
	rm -rf bin
