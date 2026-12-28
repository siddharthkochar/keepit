#!/bin/sh
# Builds the web screens and then the server with the screens inside.
# Usage: scripts/build.sh [arm64|amd64]   (default: this machine)
set -eu
cd "$(dirname "$0")/.."

(cd web && { [ -d node_modules ] || npm ci; } && npm run build)
find internal/api/webdist -mindepth 1 ! -name .gitignore ! -name placeholder.html -delete
cp -R web/dist/. internal/api/webdist/

CGO_ENABLED=0 GOARCH="${1:-$(go env GOARCH)}" go build -trimpath -ldflags="-s -w" -o keepit ./cmd/keepit
