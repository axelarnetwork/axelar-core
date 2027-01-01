#!/usr/bin/env bash

container_id=$(docker create axelar/core:binaries) || exit $?
copy_status=0
docker cp "$container_id":/go/src/github.com/axelarnetwork/axelar-core/bin ./ || copy_status=$?
cleanup_status=0
docker rm -v "$container_id" || cleanup_status=$?

if (( copy_status != 0 )); then
  exit "$copy_status"
fi
exit "$cleanup_status"
