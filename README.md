<div align="center">

<img src="web/public/favicon.svg" alt="" width="72">

# STASH

*Queue a download, close the tab and pick it up on any device.*

![Last commit](https://img.shields.io/github/last-commit/razeevascx/stash?style=for-the-badge&logo=git&logoColor=D9E0EE&labelColor=1E202B&color=8ad7eb)
![Latest release](https://img.shields.io/github/v/release/razeevascx/stash?style=for-the-badge&logo=git&logoColor=D9E0EE&labelColor=1E202B&color=86dbd7)

**Built with**

![Go](https://img.shields.io/badge/Go-1E202B?style=for-the-badge&logo=go&logoColor=00ADD8)
![React](https://img.shields.io/badge/React-1E202B?style=for-the-badge&logo=react&logoColor=61DAFB)
![TypeScript](https://img.shields.io/badge/TypeScript-1E202B?style=for-the-badge&logo=typescript&logoColor=3178C6)

</div>

Stash downloads videos, audio and images to a shared library on your own server. Everyone with access can manage downloads and delete files. **Stash has no login**, so keep it private or use an authenticated reverse proxy.

## Features

- **Queue** — Select items from playlists and galleries, pause transfers and retry failed jobs.
- **Library** — Search, stream or save completed files from any browser.
- **Subscriptions** — Automatically download new playlist entries that match a title filter.

## Direct MP4 benchmarks

| Metric | v0.1.5 | v0.1.6 | Reduction |
|---|---:|---:|---:|
| Repeated preview | 1,639 ms | **1.82 ms** | 99.9% |
| Three-file queue (18.18 MB) | 2.97 s | **0.76 s** | 74.4% |
| Queue CPU time | 6.44 CPU-s | **0.21 CPU-s** | 96.7% |
| Queue peak memory | 115.1 MiB | **9.3 MiB** | 92.0% |

Medians of four runs on Fedora 45 with an Intel Core i3-5005U, SSD storage and two workers. The v0.1.6 measurements used the pre-release build.

## Getting started

### Docker image

**Pull the Linux AMD64 release**

```sh
docker pull ghcr.io/razeevascx/stash:v0.1.6
```

**Start Stash with persistent storage**

```sh
sudo install -d -m 0700 -o 1000 -g 1000 /srv/stash/media /srv/stash/state
docker run -d --name stash --restart unless-stopped --init \
  -p 127.0.0.1:8080:8080 -e WORKERS=2 \
  -v /srv/stash/media:/data/media:Z -v /srv/stash/state:/data/state:Z \
  --read-only --tmpfs /tmp:mode=1777,noexec \
  --cap-drop ALL --security-opt no-new-privileges:true \
  ghcr.io/razeevascx/stash:v0.1.6
```

Open [Stash](http://127.0.0.1:8080/), paste a link into **Queue** and select **Download**. Find the file in **Library**.

### Local development

From the repository root, use Bun, Go 1.27.5+ with CGO, a C compiler, FFmpeg, ffprobe, yt-dlp and gallery-dl.

```sh
bun run setup
bun run dev
```

Open the [development server](http://127.0.0.1:5173/).

## License

[Apache 2.0](LICENSE)

## Support

[User guide](GUIDE.md) · [Deployment](GUIDE.md#test-deployment-on-fedora) · [Report an issue](https://github.com/razeevascx/stash/issues)
