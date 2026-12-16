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

# Docker publishes its official Python image in both registries. Resolve the
# image before running the smoke checks so an unavailable registry can fall
# back without ever treating a failed installation or upgrade as success.
IMAGE=public.ecr.aws/docker/library/python:3.12-slim
if ! docker pull "$IMAGE"; then
  IMAGE=python:3.12-slim
  docker pull "$IMAGE"
fi
IMAGE_ID=$(docker image inspect --format '{{.Id}}' "$IMAGE")
test -n "$IMAGE_ID"

for mode in fresh upgrade; do
  if [ "$mode" = upgrade ]; then
    set -- --previous /previous/mu
  else
    set --
  fi
  docker run --rm --pull=never \
    --mount "type=bind,src=$CANDIDATE,dst=/candidate/mu,readonly" \
    --mount "type=bind,src=$WORK/mu-v2,dst=/previous/mu,readonly" \
    --mount "type=bind,src=$REPOSITORY/scripts/release/check.py,dst=/check.py,readonly" \
    "$IMAGE_ID" python /check.py /candidate/mu "$@"
done
