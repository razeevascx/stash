# Diagnostic image only. Freeze exactly the release installation to separate
# packaging costs from interpreter and media package version differences.
ARG BASE=ghcr.io/razeevascx/stash@sha256:093a9ae9868c070a22b346837ca0f1e3d113f7066290056c5f6ceda274a98088
ARG CANDIDATE
FROM ${CANDIDATE} AS standalone
FROM ${BASE} AS freeze
USER root
WORKDIR /build
RUN apt-get update && apt-get install -y --no-install-recommends binutils
RUN python3 -m pip install --no-cache-dir --disable-pip-version-check pyinstaller==6.16.0
RUN for pair in "yt-dlp yt_dlp" "gallery-dl gallery_dl"; do \
      set -- $pair; \
      python3 -m PyInstaller --log-level ERROR --clean --onedir --collect-all "$2" --name "$1" "/usr/local/bin/$1" || exit 1; \
    done
FROM ${BASE}
USER root
COPY --from=standalone /opt/stash/guard /opt/stash/media-proxy.so /opt/stash/
COPY --from=freeze /build/dist/ /opt/diagnostic/
RUN ln -sf /opt/diagnostic/yt-dlp/yt-dlp /usr/local/bin/yt-dlp && \
    ln -sf /opt/diagnostic/gallery-dl/gallery-dl /usr/local/bin/gallery-dl
USER 1000:1000
