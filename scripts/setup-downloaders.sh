#!/bin/sh
set -eu
PATH="$PATH:$PWD/.local/tools/bin"
if command -v gallery-dl >/dev/null && { [ "${1:-}" = gallery ] || command -v yt-dlp >/dev/null; }; then
  exit 0
fi
if [ "$(uname -s)-$(uname -m)" = Linux-x86_64 ]; then
  exec sh deploy/install-tools.sh .local/tools
fi
echo "Install yt-dlp and gallery-dl on PATH for this platform before running setup." >&2
exit 1
