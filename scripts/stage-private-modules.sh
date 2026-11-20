#!/usr/bin/env bash
# Copies the private CosmWasm security hotfix modules (our mirrors axelarnetwork/wasmd-private and
# axelarnetwork/wasmvm-private) from the local Go module cache into .modcache/, so the Docker build can
# use them without access to the private repositories.
# Needs git access to those repositories (see https://go.dev/doc/faq#git_https).
set -euo pipefail

cd "$(dirname "$0")/.."

export GOPRIVATE=github.com/axelarnetwork/wasmd-private,github.com/axelarnetwork/wasmvm-private

go mod download
rm -rf .modcache
mkdir -p .modcache/github.com/axelarnetwork
cp -r "$(go env GOMODCACHE)"/cache/download/github.com/axelarnetwork/wasmd-private \
  "$(go env GOMODCACHE)"/cache/download/github.com/axelarnetwork/wasmvm-private \
  .modcache/github.com/axelarnetwork/
echo "staged the private modules in .modcache/"
