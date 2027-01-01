# Build from the repository root: docker build -f helper/Dockerfile .
FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /helper ./cmd/helper

FROM denoland/deno:bin AS deno

# Debian, not Alpine: deno needs glibc
FROM python:3.13-slim
LABEL org.opencontainers.image.source=https://github.com/Y4JS0N/hymnarr \
      org.opencontainers.image.description="Downloads and files music for the Hymnarr plugin of HolyArrs" \
      org.opencontainers.image.licenses=AGPL-3.0-only
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg && rm -rf /var/lib/apt/lists/* \
 && pip install --no-cache-dir "yt-dlp[default,curl-cffi]" mutagen
# yt-dlp needs a JavaScript runtime for YouTube; deno runs it without file or network access
COPY --from=deno /deno /usr/local/bin/deno
COPY --from=build /helper /usr/local/bin/helper
COPY LICENSE helper/NOTICE.md /usr/share/doc/hymnarr/
COPY --from=build /usr/local/go/LICENSE /usr/share/doc/hymnarr/LICENSE.go
COPY internal/scripts/tag.py internal/scripts/scan.py /usr/local/lib/
ENV HOME=/tmp PYTHONDONTWRITEBYTECODE=1
USER 1000:1000
ENTRYPOINT ["helper"]
