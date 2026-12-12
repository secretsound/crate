VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
IMAGE   ?= ghcr.io/crate-docs/crate
PG_URL  ?= postgres://crate:crate@localhost:55432/crate?sslmode=disable

.PHONY: all build build-go web dev run test test-pg pg-up pg-down vet fmt lint docker clean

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

## docker: build the container image
docker:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):dev .

clean:
	rm -rf bin
