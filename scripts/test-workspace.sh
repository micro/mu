#!/bin/sh
# Exercise the actual installed workspace with a temporary data directory.
set -eu
cd "$(dirname "$0")/.."

if [ -z "${CHROME_PATH:-}" ]; then
    CHROME_PATH=$(command -v google-chrome || command -v chromium || command -v chromium-browser || true)
fi
if [ -z "$CHROME_PATH" ] || [ ! -x "$CHROME_PATH" ]; then
    echo "Set CHROME_PATH to a working Chromium/Chrome or Chrome headless shell binary." >&2
    exit 1
fi
export CHROME_PATH
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT HUP INT TERM
go build -buildvcs=false -o "$work/mu" .
MU_TEST_BINARY="$work/mu" go test . -run '^TestWorkspaceOnboardingBrowser$' -count=1 -timeout=5m
