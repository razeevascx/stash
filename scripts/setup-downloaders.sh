#!/bin/sh
set -eu

install_missing() {
  tool=$1
  shift
  if command -v "$tool" >/dev/null 2>&1 || [ -x ".local/gallery/bin/$tool" ]; then
    return
  fi
  if [ ! -x .local/gallery/bin/python ]; then
    python3 -m venv .local/gallery
  fi
  .local/gallery/bin/python -m pip install "$@"
}

install_missing gallery-dl -r deploy/gallery-requirements.txt
if [ "${1:-}" != gallery ]; then
  install_missing yt-dlp "yt-dlp==2026.12.12"
fi
