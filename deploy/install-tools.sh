#!/bin/sh
set -eu
dest=${1:?expected installation directory}
mkdir -p "$dest/bin" "$dest/lib"
dest=$(cd "$dest" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
curl -fsSL --retry 3 https://github.com/yt-dlp/yt-dlp/releases/download/2026.12.12/yt-dlp_linux.zip -o yt.zip
curl -fsSL --retry 3 https://codeberg.org/mikf/gallery-dl/releases/download/v1.32.22/gallery-dl.bin -o gallery-dl
sha256sum -c <<'SUMS'
37490532c844b62736f0625b355ef7af7f9006ffc7a7fcb51a4a0edd07294367  yt.zip
f9f8826628f6787ebec03a1077b318b11131ff2e3bbb37abfabf535c78f801f5  gallery-dl
SUMS
unzip -qo yt.zip -d "$dest/lib/yt-dlp"
chmod 755 "$dest/lib/yt-dlp/yt-dlp_linux"
ln -sfn ../lib/yt-dlp/yt-dlp_linux "$dest/bin/yt-dlp"
install -m 755 gallery-dl "$dest/bin/gallery-dl"
