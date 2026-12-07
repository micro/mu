#!/bin/sh
# Run real binaries in fresh containers with no host credentials or data mounted.
set -eu
CANDIDATE=$(realpath "$1")
REPOSITORY=$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
trap 'exit 1' HUP INT TERM
curl -fsSL https://github.com/micro/mu/releases/download/v2.23.0/mu-linux-amd64 -o "$WORK/mu-v2"
chmod +x "$WORK/mu-v2"
for mode in fresh upgrade; do
  if [ "$mode" = upgrade ]; then
    set -- --previous /previous/mu
  else
    set --
  fi
  docker run --rm \
    --mount "type=bind,src=$CANDIDATE,dst=/candidate/mu,readonly" \
    --mount "type=bind,src=$WORK/mu-v2,dst=/previous/mu,readonly" \
    --mount "type=bind,src=$REPOSITORY/scripts/release/check.py,dst=/check.py,readonly" \
    python:3.12-slim python /check.py /candidate/mu "$@"
done
