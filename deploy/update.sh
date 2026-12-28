#!/bin/sh
# Puts a new KeepIt program on a server that already has the image; sends only the program.
# Usage: deploy/update.sh user@server folder-of-the-compose-file [arm64|amd64]
set -eu
cd "$(dirname "$0")/.."
ssh "$1" "cat > '$2/keepit.new'" < "dist/${3:-arm64}/keepit"
ssh -n "$1" "cd '$2' && chmod 755 keepit.new && mkdir -p update && mv keepit.new update/keepit &&
  printf 'FROM localhost/keepit:latest\nUSER 0\nCOPY keepit /usr/local/bin/keepit\nUSER 1000:1000\n' > update/Dockerfile &&
  docker build -q -t localhost/keepit:latest update && rm -r update && docker compose up -d"
