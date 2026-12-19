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

FROM python:3.13-slim-bookworm AS runtime
COPY deploy/gallery-requirements.txt /tmp/gallery-requirements.txt
ARG YTDLP_VERSION=2026.12.12
RUN apt-get update && apt-get install -y --no-install-recommends libseccomp2 ca-certificates && rm -rf /var/lib/apt/lists/* \
 && pip install --no-cache-dir -r /tmp/gallery-requirements.txt "yt-dlp==${YTDLP_VERSION}"
COPY --from=ffmpeg /ffmpeg /ffprobe /usr/local/bin/
COPY --from=server /stash /usr/local/bin/
COPY --chmod=755 deploy/yt-dlp /usr/local/bin/yt-dlp
COPY --chmod=755 deploy/yt-dlp /usr/local/bin/gallery-dl
WORKDIR /data
ENV LISTEN=:8080 STASH_UNIX_PROXY=1 HOME=/tmp PYTHONDONTWRITEBYTECODE=1
USER 1000:1000
ENTRYPOINT ["stash"]
