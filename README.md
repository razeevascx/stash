<div align="center">

<img src="web/public/favicon.svg" alt="Stash logo" width="112" height="112">

# STASH

*Queue media from any device and keep it in one shared library.*

![Last commit](https://img.shields.io/github/last-commit/razeevascx/stash?style=for-the-badge&logo=git&logoColor=D9E0EE&labelColor=1E202B&color=8ad7eb)
![License](https://img.shields.io/github/license/razeevascx/stash?style=for-the-badge&logo=git&logoColor=D9E0EE&labelColor=1E202B&color=86dbd7)

**Built with**

![Go](https://img.shields.io/badge/Go-1E202B?style=for-the-badge&logo=go&logoColor=00ADD8)
![React](https://img.shields.io/badge/React-1E202B?style=for-the-badge&logo=react&logoColor=61DAFB)
![TypeScript](https://img.shields.io/badge/TypeScript-1E202B?style=for-the-badge&logo=typescript&logoColor=3178C6)
![Docker](https://img.shields.io/badge/Docker-1E202B?style=for-the-badge&logo=docker&logoColor=6172FF)

</div>

Stash is a self-hosted media downloader for households. Paste a link, choose what to save and close the tab. The server keeps downloading, and everyone with access can play or save completed files from the Library.

**Access is shared.** Stash has no built-in login. Keep it local or use an authenticated reverse proxy. Anyone with access can cancel jobs, use uploaded cookies and permanently delete files.

## Features

- **Downloads** — Save video, audio, thumbnails, captions or images. Rename files before downloading or from the Library.
- **Playlists and galleries** — Preview entries and select the ones you want to keep.
- **Queue** — Follow live progress, pause or resume transfers and retry failed jobs in bulk.
- **Library** — Search, filter and sort files, preview images and stream audio or video in the browser.
- **Subscriptions** — Watch playlists for new uploads and filter them by title.

## Tech stack

| Layer | Components |
| --- | --- |
| Web | React, TypeScript, Vite and Bun |
| Server | Go, SQLite, server-sent events and HTTP range requests |
| Media | yt-dlp, gallery-dl, FFmpeg and ffprobe |
| Deployment | Docker Compose and an authenticated reverse proxy such as Caddy |

## Getting started

Use Bun, Go 1.27.5 or newer with CGO and a C compiler, FFmpeg and ffprobe. Install yt-dlp and gallery-dl on PATH. Linux x86-64 setup can fetch both standalone tools with curl, sha256sum and unzip. From the repository root, run the following commands.

```sh
bun run setup
bun run dev
```

Stash runs commands on PATH directly. Linux x86-64 setup installs the pinned pair under `.local/tools` when needed. Existing PATH commands take precedence. There is no Python module fallback. Both official standalone programs bundle their own Python interpreter.

Open http://127.0.0.1:5173/ for frontend hot reload. Vite forwards API, event stream and file requests to Go on port 8080. Restart after Go changes. Local media and state live in `.local/dev`.

- `bun run dev:web` and `bun run dev:server` run the services in separate terminals.
- `bun run build` embeds the latest frontend in the Go binary. Run `bun run start` to serve that build at http://127.0.0.1:8080/.
- Build the frontend with `bun run build:web` before standalone Go checks. Run `(cd web && bun run lint)` and `(cd server && go test -race ./... && go vet ./...)`.

Native development uses a loopback proxy on port 18493 and lacks the container's Linux syscall restrictions. Keep it local and use trusted test media.

## Install Stash as an app

Open the built app over HTTPS or on localhost. In a supported desktop or Android browser, choose **Install Stash** from the browser menu. On iPhone or iPad, use **Share → Add to Home Screen** in Safari. The installed app opens in its own window.

The service worker runs in production builds, including `bun run build && bun run start`. It shows a retry page when the server is unreachable. It does not store media or queue data for offline access. Use the trailing slash when deploying under a path such as `/downloads/`.

## Using Stash

1. Open **Queue** and paste a link. For a gallery page, choose **Gallery** as the download type. Direct image links switch automatically. Pinterest boards open directly in the gallery picker. For other public links, Stash tries gallery-dl’s site extractors if video inspection fails. Choose Gallery explicitly to scan a generic webpage for images.
2. Edit the title and choose an output. For video, choose a resolution limit or lowest quality. Keep the original container, remux to MP4 or MKV, or choose iOS compatible. Advanced options let you prefer H.264, H.265, AV1 or VP9. For audio, choose Original, MP3, M4A, Opus, FLAC or WAV. MP3 and M4A offer target bitrates. Thumbnails support JPG and PNG. Captions support SRT, VTT, plain text and source-provided TTML, SBV, SCC and DFXP. Choose manual or automatic captions in Advanced options. For playlists and channels, enter a language code such as `en` or `de`. Individual videos may lack the requested tracks.
3. For a single image, keep **Original** to preserve the file or export a JPG or PNG still. Quality limits the longest edge to 480, 720, 1080 or 2160 pixels without upscaling. Galleries show up to 200 images. All available gallery and playlist items start selected. Tap a thumbnail to exclude it, Shift-click to change a range, or turn off **Select all** to start with an empty selection.
4. Select **Download**. New items start as soon as a worker is available. Use **Pause** or **Resume** on a card, or use the bulk controls when multiple jobs are active.
5. Open **Library** to play, save or share a file. Use **Select items** for batch controls on each tab. Saving several files may require browser permission for multiple downloads. **Clear** removes a failed or cancelled queue entry. Deleting a Library file removes it from disk.

Completed jobs leave the queue automatically. At startup Stash removes older completed queue records, preserving Library titles, covers and a one-way fingerprint for duplicate checks. Back up the state folder before upgrading if you need to retain old job records.

## Advanced options

- **Output** selects an existing or new top-level folder under the media directory and an optional filename prefix. Clip times accept seconds, m:ss and h:mm:ss. Stash downloads the source first and copies encoded frames with FFmpeg, so boundaries can differ slightly from the requested times. Clipping runs separately from chapter splitting and SponsorBlock. Splitting keeps the full file and adds numbered chapter files when the source has chapters. Sponsor removal queries the public SponsorBlock service.
- **Behavior** lets URL imports and new subscriptions start paused. This setting has no effect on the Download button. Items limit applies to each playlist batch, text import or subscription check. A subscription watches a playlist for new entries after the initial snapshot. It stores its original settings and seen links in SQLite, checks every 60 minutes by default and supports Go regular expressions for title matching. Members-only filtering relies on availability information supplied by the source. Open **Subscriptions** to search feeds, see the next scheduled check, check now or unsubscribe. **Add playlist** opens the Queue input with Advanced options expanded. Use **Edit** to rename a subscription, change its folder, interval or filters, or pause checks. You can check all enabled feeds or select several to check or unsubscribe. Unsubscribing leaves queued jobs intact.
- **yt-dlp** includes format preferences, a transfer speed limit and optional metadata, chapters, subtitles and artwork where supported. Video passwords are passed through standard input and held in memory for the job. Re-add protected jobs after a server restart. Passwords are excluded from subscriptions and URL imports.
- **Cookies** accepts a Netscape-format cookies.txt file up to 4 MB through **Advanced options → Tools → Upload Cookies**. Uploading enables the file for the current form. Everyone with Stash access can use or replace the shared session. Supply only the site cookies needed. The server stores the file privately in its state directory. Removing it stops future use. Running downloads can retain a temporary copy until they finish.
- **Bulk actions** imports individual media URLs, playlists and galleries from pasted text or a text file, one per line. Review the list before starting. Duplicates and already downloaded links are skipped. Export URLs saves a text file and Copy URLs copies the same queue links. Completed jobs, password-protected jobs, cookie-enabled jobs, fragments and unrecognized query strings are excluded. YouTube watch links retain only the video ID. Review exported links before sharing them.

## Docker image

Build the Linux image from the repository root with Docker BuildKit.

```sh
docker build --target runtime -t stash:local .
```

The [Dockerfile](Dockerfile) targets Linux AMD64. The default image installs yt-dlp 2026.12.12 and gallery-dl 1.32.22 on Python 3.13 at build time to reduce worker memory and gallery startup time. Stash runs as UID and GID 1000. The native guard installs the Unix-only filter before starting either downloader. Compose keeps `/tmp` non-executable.

For the standalone executables, build with `--build-arg DOWNLOADER_RUNTIME=standalone`. With a read-only root and non-executable `/tmp`, that variant also requires the tmpfs mount `/run/stash-gallery:exec,nosuid,nodev,uid=1000,gid=1000,mode=0700,size=512m` for gallery-dl to load its bundled libraries.

The [image workflow](.github/workflows/image.yml) runs only when triggered manually. In GitHub, open **Actions → Build Stash image → Run workflow** and select a branch. After the tests and runtime checks pass, the workflow publishes a Linux AMD64 image to GitHub Container Registry using the built-in `GITHUB_TOKEN`.

Every run publishes `sha-<full commit SHA>`. Runs from `main` also update `latest`. To use the latest build, sign in to GHCR first if the package is private, then run

```sh
docker pull ghcr.io/razeevascx/stash:latest
```

The Compose deployment below builds directly from source.

## Test deployment on Fedora

Use Docker Compose on a Linux host with seccomp, a filesystem supporting hard links, and a private Docker network shared with Caddy. Only Caddy should have access to the app. The backend has no authentication of its own. Compose publishes no host ports.

1. Start with separate test directories. Set the absolute paths and existing Caddy network name in a local `.env` file. Use a fresh directory for the state of each deployment.

   ```dotenv
   MEDIA_DIR=/srv/stash-test/media
   STATE_DIR=/srv/stash-test/state
   CADDY_NETWORK=caddy
   WORKERS=4
   RESERVE_MB=1024
   ```

   ```sh
   sudo install -d -o 1000 -g 1000 -m 0755 /srv/stash-test/media
   sudo install -d -o 1000 -g 1000 -m 0700 /srv/stash-test/state
   ```

   The service runs as UID and GID 1000. Grant write and traversal access to media and keep state private. The database stores original links, which can include signed query strings. The state mount uses a private SELinux label. Configure SELinux to allow the container to write media and Samba to read it before rollout. Compose leaves the media label unchanged to preserve existing share access. Keep space available for SQLite on a separate volume. The reserve is measured in MiB on the media filesystem at admission and dispatch.

2. Prepare the Samba share before exposing the folder. Reserve `.stash` exclusively for private staging. Merge these settings with any existing veto patterns and verify the resulting configuration with `testparm`.

   ```ini
   read only = yes
   veto files = /.stash/
   follow symlinks = no
   ```

   Use a separate read-only Samba identity. Check that listing or opening `.stash` directly fails. The server creates that directory with mode 0700, excludes hidden paths from HTTP and publishes finished files with unique names by hard link.

3. Configure the existing Caddy container with a password hash generated interactively by `caddy hash-password` in its `STASH_HASH` environment variable. Import [deploy/Caddyfile](deploy/Caddyfile) inside both TLS site blocks. For the parallel test, replace every occurrence of `/downloads` in a copy of that snippet with `/stash-test`. Keep the current MeTube routes and Homepage entries intact. Validate and reload Caddy. The snippet uses the username `household`, challenges the entire prefix, strips the prefix and Authorization header, and streams events.

4. Start the service and check the authenticated test path from both networks.

   ```sh
   docker compose config --quiet
   docker compose up -d --build
   docker compose ps
   ```

   Confirm unauthenticated requests to the page, assets, API, events and files all return 401. Run the [release checks](Prd.md#release-criteria) with copies of media. Include a reserve test by temporarily setting RESERVE_MB above available space. Verify playback and seeking, file deletion from the share, reconnects, and restarting while jobs are in different states. Check staging after cancellation.

### Direct MP4 inspection and resume

Stash checks up to 512 bytes of an anonymous public `.mp4` link before launching yt-dlp. If the server confirms the MP4 type, length, strong ETag and file signature, the preview uses the filename and size. The lightweight probe cannot report precise track details or duration. Unsupported responses fall back to normal inspection.

For a public single-format MP4 in Best quality, Stash can reuse the inspected format for up to one minute. The selected address must match the original address and the server must confirm a strong ETag, MP4 content type and length. Credentials, user-supplied cookies, query strings, redirects, playlists and format changes use ordinary extraction.

A fresh, unrestricted job can stream that MP4 through Stash’s validated HTTP transport without launching yt-dlp for the download. Stash sends no cookies, follows no redirects and checks the file signature and length before publishing. A response that sets cookies or varies by encoding cannot supply a reusable partial file. Unsupported responses fall back to yt-dlp before writing. If the transfer fails after writing starts, retry the job to run normal extraction.

For eligible files Stash checks the source version before reusing partial downloads and checks it again after resume. If the version changed or cannot be verified, Stash discards the unverified checkpoint and starts fresh. For other sources, the original downloader controls resume. If a file may have changed, cancel the old job and start a fresh download.

The preview API reuses a successful anonymous single-video inspection for up to one minute. Concurrent requests for the same URL share that inspection. Passwords, server cookies, gallery requests and playlist results stay outside this cache. A known caption preference can be resolved from the preview. Jobs without track metadata still inspect when needed.

## Lower CPU use on a shared server

Stash runs up to two preview inspections at once. Three additional requests can wait for capacity. Download worker settings are independent. Native MP4 and yt-dlp progress updates are spaced about half a second apart, with completion reported immediately.

For small direct MP4s, try two workers. Stash chooses the native transfer path automatically.

Wait for the queue to drain before recreating the service. From the Compose project directory, record the current worker setting and whether it came from the shell or `.env`. The default is four. Check only this setting to keep other configuration private.

```sh
docker compose exec -T stash printenv WORKERS
```

Set `WORKERS=2` in `.env` and remove any conflicting shell override. Apply and verify the change.

```sh
docker compose up -d --no-deps stash
docker compose exec -T stash printenv WORKERS
```

To roll back, restore the original value or remove the entry if it was unset, restore any shell override, and repeat both commands.

Workers limit simultaneous jobs. Fragment concurrency controls how many pieces of a segmented HLS or DASH stream a single job fetches at once. At launch, Stash requests four fragments for one active job, two for two jobs, and one for three or more. Rate-limited jobs stay at one. Running transfers keep their initial setting. Multiple fragments helped delayed streams in controlled tests, but they also multiplied simultaneous requests. Direct MP4s do not use that setting.

On a four-thread Fedora host, eight pre-inspected 4.37 MB MP4s took **9.15 s with two workers** and **7.57 s with four**. Two workers used 14.93 instead of 24.30 container CPU-seconds. Median HTTP response time for the app page under load was 2.38 ms and 3.54 ms respectively. These are single runs on this host. Browser rendering and inspection time are excluded. See the [benchmark instructions and results](benchmarks/README.md).

Open **Queue performance** to see waiting jobs, active workers, selected HTTP engines, reported speed and accumulated stage times. Simultaneous jobs contribute separately. Timers reset on server restart. The panel uses the existing event stream. Only the downloader knows the actual protocol used for each stream.

## Operation and recovery

- **Pause all** pauses waiting and downloading jobs. **Resume all** returns paused jobs to the queue. **Cancel all** requires confirmation and stops all unfinished work, including processing, while retaining completed files.
- **Pause** holds a queued job or stops an active transfer and releases its worker. Paused jobs keep their private partial files across restarts. **Resume** returns the job to the queue in its original position. Sources that lack resume support may restart the transfer. Merging and conversion cannot be paused. **Cancel** discards the saved partial files.

- Restart with `docker compose restart stash`. Queued jobs keep their order. Interrupted downloads become retryable. A published file linked just before a crash is reconciled on startup. An existing file is never overwritten. Scan results include nested regular media files. Hidden paths, symlinks and temporary files are excluded.
- The container runs yt-dlp and gallery-dl through a Unix socket adapter with a seccomp filter inherited by child processes. The Go proxy checks public IPv4 addresses on each new dial, then connects to the checked IP. Only HTTP and HTTPS on standard ports are supported. Sites requiring login, external network downloaders, special JavaScript runtimes or IPv6-only access may fail. Use a network egress policy to exclude any internal services using globally routable addresses.
- Update one tool at a time with `docker compose build --build-arg YTDLP_VERSION=VERSION stash` or `--build-arg FFMPEG_VERSION=VERSION`, followed by `docker compose up -d`. Keep the tested pins in the Dockerfile. Repeat media and network checks after upgrades.
- For a consistent backup, drain the queue, stop Stash and back up both the state directory and completed media. Restore them together with their ownership and permissions before starting the service. With only the media folder, a fresh database still lists files but has no job history.

## Cutover and rollback

Drain MeTube, stop its writer and back up its original state volume. Stop the trial deployment. Point MEDIA_DIR at `/srv/files/downloads` and STATE_DIR at a new private persistent directory. Confirm permissions, SELinux access and the Samba veto rule. Start Stash, check existing media, then switch both Caddy sites to the authenticated `/downloads/` snippet. Update both Homepage entries and monitors, and repeat the unauthenticated and read-only Samba checks.

To roll back, stop Stash first, restore the previous Caddy routes, Homepage entries and monitors, then restart MeTube with its original volume. Retain the Stash database and completed files. MeTube may lack history for newer files.

## License

Stash is licensed under the [Apache License 2.0](LICENSE).


## Telegram bot

Create a dedicated bot with [BotFather](https://t.me/BotFather) using `/newbot`. In **Settings → Integrations**, turn on **Telegram bot**, enter its token and click **Connect**. Choose **Open Telegram** and press **Start**, or choose **Copy code** and send the entire copied `/start` command to your bot in a private Telegram chat. The pairing code expires after ten minutes. Keep it private.

Send public links or playlists, one URL per line. Telegram playlists have no fixed file-count cap. Stash starts up to four uploads per second and waits when Telegram requests a retry delay. TikTok photo links inside playlists expand into individual photos and a soundtrack when available. Stash replies with the file up to [Telegram’s 50 MB upload limit](https://core.telegram.org/bots/api#senddocument). By default, it saves bot downloads in the Library’s **Telegram** folder, including larger files. Turn off **Save Telegram downloads to Library** to use temporary storage for new requests. Temporary files are deleted after the delivery attempt, including failed and oversized uploads. Use the web interface to choose individual items. The bot ignores groups and other chats. It uses outbound polling and requires no public webhook.

Protect access to Stash. Anyone with access can manage the integration. The token and pairing are stored in `state/telegram.json` with owner-only permissions. Switch the bot off to pause new requests while retaining its token, pairing and storage preference across restarts. Queued work and replies continue. Telegram may deliver messages sent during the pause when you resume. Choose **Remove bot** while paused to delete its credentials and stop pending replies. Downloads already queued remain in Stash.

## Apple Shortcuts

Enable **Settings → Integrations → Apple Shortcuts** and copy the endpoint from a Stash address reachable by your Apple device. Use your trusted network or authenticated HTTPS proxy. A phone cannot reach your computer through localhost. If your proxy requires authentication, the shortcut must authenticate there too. The X-Stash header is a request safeguard, not a password.

1. In Shortcuts, create **Save to Stash**. Enable **Show in Share Sheet** and accept URLs.
2. Add **Get Contents of URL**, paste the copied endpoint and choose **POST**. Add the header `X-Stash` with value `1`.
3. Choose **JSON** for the request body. Add a Text field called `URL` and insert the **Shortcut Input** variable as its value.
4. Add **Show Result**. Share one public link from Safari and choose **Save to Stash**.

The response includes the number of files queued in `Added` and any warnings in `Notice`. Stash selects the best available video or audio, expands playlists and galleries, and skips existing downloads. Each request accepts up to 50 files. Completed downloads appear in **Library → Shortcuts**. Disabling the integration blocks new requests and leaves existing jobs intact.
