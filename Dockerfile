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

COPY deploy/aria-proxy.c ./
RUN cc -O2 -Wall -Wextra -Werror -fPIC -shared -o /aria-proxy.so aria-proxy.c

FROM python:3.13-slim-bookworm AS runtime
COPY deploy/gallery-requirements.txt /tmp/gallery-requirements.txt
ARG YTDLP_VERSION=2026.12.12
RUN apt-get update && apt-get install -y --no-install-recommends aria2 libseccomp2 ca-certificates && rm -rf /var/lib/apt/lists/* \
 && pip install --no-cache-dir -r /tmp/gallery-requirements.txt "yt-dlp==${YTDLP_VERSION}"
COPY --from=ffmpeg /ffmpeg /ffprobe /usr/local/bin/
COPY --from=server /stash /usr/local/bin/
COPY --from=server /aria-proxy.so /opt/stash/aria-proxy.so
COPY --chmod=755 deploy/aria2c /usr/local/bin/aria2c
COPY --chmod=755 deploy/yt-dlp /opt/stash/media-tool
WORKDIR /data
ENV LISTEN=:8080 STASH_UNIX_PROXY=1 HOME=/tmp PYTHONDONTWRITEBYTECODE=1
USER 1000:1000
ENTRYPOINT ["stash"]
