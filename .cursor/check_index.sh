#!/bin/sh
# Builds, vets and tests the staged index in isolation.
set -e
root=$(git rev-parse --show-toplevel)
dir=/tmp/crate-idx
rm -rf "$dir" && mkdir -p "$dir"
git checkout-index -a --prefix="$dir/"
cd "$dir"
go build ./... && go vet ./... && go test ${TESTS:-./internal/...} 2>&1 | grep -v "no test files" | tail -40
