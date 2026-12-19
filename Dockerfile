ARG DOWNLOADER_RUNTIME=installed
ARG FFMPEG_VERSION=7.1.1
FROM mwader/static-ffmpeg:${FFMPEG_VERSION} AS ffmpeg
FROM oven/bun:1.4.5 AS web
WORKDIR /app/web
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile
COPY web/ ./
RUN bun test && bun run lint && bun run build

FROM golang:1.27.5-bookworm AS server
WORKDIR /app
COPY server/go.* ./
RUN go mod download
COPY server/ ./
COPY --from=web /app/server/dist ./dist
RUN go test ./... && go build -o /stash .

COPY deploy/guard.c deploy/media-proxy.c ./
RUN apt-get update && apt-get install -y --no-install-recommends libseccomp-dev \
 && cc -O2 -Wall -Wextra -Werror -o /guard guard.c -lseccomp \
 && cc -O2 -Wall -Wextra -Werror -fPIC -shared -o /media-proxy.so media-proxy.c

FROM debian:bookworm-slim AS tools
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl unzip
COPY deploy/install-tools.sh /install-tools.sh
RUN test "$(dpkg --print-architecture)" = amd64 && sh /install-tools.sh /tools

FROM debian:bookworm-slim AS standalone
COPY --from=tools /tools/ /usr/local/

# Install once at build time. Each invocation reuses the interpreter and
# bytecode on disk without unpacking a private copy of the libraries.
FROM python:3.13-slim-bookworm AS installed
ENV PYTHONDONTWRITEBYTECODE=1
RUN python3 -m pip install --no-cache-dir --disable-pip-version-check \
    "yt-dlp==2026.12.12" "gallery-dl==1.32.22" \
 && python3 -m compileall -q --invalidation-mode timestamp /usr/local/lib/python3.13

FROM ${DOWNLOADER_RUNTIME} AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends aria2 libseccomp2 ca-certificates \
 && rm -rf /var/lib/apt/lists/*
COPY --from=ffmpeg /ffmpeg /ffprobe /usr/local/bin/
COPY --from=server /stash /usr/local/bin/
COPY --from=server /guard /media-proxy.so /opt/stash/
COPY --chmod=755 deploy/aria2c /usr/local/bin/aria2c
WORKDIR /data
ENV LISTEN=:8080 STASH_UNIX_PROXY=1 HOME=/tmp
USER 1000:1000
ENTRYPOINT ["stash"]
