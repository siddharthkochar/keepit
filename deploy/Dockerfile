# Build on a PC, for a Pi too:
#   (cd web && npm ci && npm run build)
#   CGO_ENABLED=0 GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/arm64/keepit ./cmd/keepit
#   podman build --format docker --platform linux/arm64 -f deploy/Dockerfile -t keepit:arm64 .
FROM docker.io/library/python:3.13-slim
ARG TARGETARCH
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates ffmpeg ripgrep fd-find fzf nodejs tini \
 && ln -s /usr/bin/fdfind /usr/local/bin/fd \
 && rm -rf /var/lib/apt/lists/*
RUN pip install --no-cache-dir "yt-dlp[default]" gallery-dl trafilatura
COPY dist/${TARGETARCH}/keepit /usr/local/bin/keepit
ENV KEEPIT_DATA=/data KEEPIT_CONFIG=/config KEEPIT_ADDR=:8080
USER 1000:1000
EXPOSE 8080
HEALTHCHECK --interval=60s --timeout=5s --start-period=30s \
  CMD ["python3","-c","import urllib.request as u;u.urlopen('http://127.0.0.1:8080/healthz',timeout=4)"]
ENTRYPOINT ["tini","--","keepit"]
