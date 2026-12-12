#!/usr/bin/env bash
# Runs once after the dev container is created: fetch Go modules and frontend deps.
set -euo pipefail

cd "$(dirname "$0")/.."

# Named volumes can come up root-owned on some engines; make sure caches are writable.
for d in "$HOME/go/pkg/mod" "$HOME/.cache/go-build" "${DENO_DIR:-$HOME/.cache/deno}"; do
  if [ -d "$d" ] && [ ! -w "$d" ]; then
    sudo chown "$(id -u):$(id -g)" "$d"
  fi
done

mkdir -p "${CRATE_DATA_DIR:-data}"

if [ -f go.mod ]; then
  echo "==> go mod download"
  go mod download
fi

if [ -f web/deno.json ]; then
  echo "==> deno install (web/)"
  (cd web && deno install)
fi

echo
echo "Crate dev container ready."
echo "  Backend:  go run ./cmd/crate serve   (or: air)"
echo "  Frontend: cd web && deno task dev     -> http://localhost:5173"
