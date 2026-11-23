#!/usr/bin/env bash
# Copies the private security fix modules (our mirrors axelarnetwork/wasmd-private, wasmvm-private,
# cometbft-private and cosmos-sdk-private) from the local Go module cache into .modcache/, so the Docker build can
# use them without access to the private repositories.
# Needs git access to those repositories (see https://go.dev/doc/faq#git_https).
set -euo pipefail

cd "$(dirname "$0")/.."

export GOPRIVATE=github.com/axelarnetwork/wasmd-private,github.com/axelarnetwork/wasmvm-private,github.com/axelarnetwork/cometbft-private,github.com/axelarnetwork/cosmos-sdk-private

go mod download
rm -rf .modcache
mkdir -p .modcache/github.com/axelarnetwork
cp -r "$(go env GOMODCACHE)"/cache/download/github.com/axelarnetwork/wasmd-private \
  "$(go env GOMODCACHE)"/cache/download/github.com/axelarnetwork/wasmvm-private \
  "$(go env GOMODCACHE)"/cache/download/github.com/axelarnetwork/cometbft-private \
  "$(go env GOMODCACHE)"/cache/download/github.com/axelarnetwork/cosmos-sdk-private \
  .modcache/github.com/axelarnetwork/
echo "staged the private modules in .modcache/"
