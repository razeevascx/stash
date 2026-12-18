# Stash — self-hosted media downloader

**Status** Draft for review · **Name** Stash · **Target** Fedora homelab

## Product goal

Let someone on the home LAN or Tailscale paste a public media link from a phone or desktop, choose a format and leave the page while the server downloads it. They can return later to play or save the file, or open it from the existing read-only Samba share.

Stash will replace MeTube once it can handle the household’s everyday downloads and preserve access to existing files. Everyone using the shared login sees the same queue and can delete files.

## First release

### Add a download

- Put the URL field and paste action at the top of the page. Show a loading state while inspecting a link, then display the title, thumbnail, source and duration when available.
- Default to Video at Best quality. Offer available resolution limits up to 2160p, including 720p and 1080p when supported. Choose the best stream within the limit without upscaling.
- Offer Audio as original audio or MP3. Explain when conversion is required. Show estimated size when known.
- Keep the URL editable after an error. Explain unsupported, private and unavailable links in plain language.
- Require an explicit Download action. Warn about matching active or completed items. Never overwrite an existing file.
- For links containing both a video and a playlist, queue only the selected video. Explain that playlist-only links are unsupported in the first release.

### Manage the queue

- Show queued, downloading, processing, complete, failed and cancelled states. Display progress, transfer speed and remaining time when available. Use an indeterminate indicator for unknown totals.
- Start jobs in submission order with four concurrent jobs by default. Count conversion and merging toward the limit. Closing a tab has no effect on a job.
- Allow cancellation of queued and running jobs. Stop related child processes and clean up partial output. Allow retry of failed or cancelled jobs without duplicating active work.
- Restore queued jobs after restart. Mark interrupted work as failed with a retry action. Reconcile files already finalized before the interruption.

### Find and manage files

- List completed files newest first. Search by title or filename. Show size, format and completion date when known.
- Index existing media in the downloads folder without moving, renaming or rewriting it. Exclude hidden files, symlinks, temporary files and MeTube state.
- Support inline playback with seeking for browser-compatible media. Always offer a file download. Explain when playback is unavailable.
- Separate clearing a history entry from deleting a file. Confirm permanent deletion with the filename, size and a warning that it disappears for everyone, including Samba users.
- Show available disk space. Reject new jobs below a configurable free-space reserve and explain how to free space. Handle disk exhaustion during a job without publishing incomplete files.

## Interface

Use a dark, responsive layout with a prominent URL field, a compact active queue and a searchable library. Use standard cards for previews and simple rows for jobs. Keep common actions visible on touchscreens. Support keyboard navigation, visible focus, labelled controls and status text independent of colour. Preserve the current view when progress updates arrive.

## Implementation

| Component | Decision |
| --- | --- |
| Server | Go with `net/http`, serving the API and built frontend from one binary via `go:embed` |
| Client | React, TypeScript and Tailwind CSS built with Bun and Vite |
| Storage | SQLite in a persistent volume outside the shared media directory |
| Workers | Bounded Go worker pool running yt-dlp and FFmpeg as child processes |
| Updates | Server-Sent Events for progress, with a fresh queue snapshot on reconnect |
| Runtime | One Docker Compose service running as UID and GID 1000 |

Persist job IDs, source links, requested settings, status, timestamps, safe error summaries and final file references. Use machine-readable downloader output. Keep tool versions pinned and independently updatable. Stage work in a private directory on the same filesystem and publish finished files atomically. Keep staging inaccessible through Samba and HTTP.

## Access and safety

- Preserve the authenticated `/downloads/` prefix for assets, API calls, events, playback and downloads on both networks. Caddy terminates TLS and strips the incoming Authorization header. Do not publish a direct host port.
- Accept public HTTP and HTTPS media links only. Enforce outbound restrictions for inspection, redirects, thumbnails, manifests and downloads. Block access to loopback, private networks, link-local addresses and internal services, including after DNS changes.
- Pass validated arguments directly to executables. Do not accept arbitrary command flags, cookies or output paths. Resolve files by server-managed IDs and enforce directory containment.
- Protect state-changing requests against cross-site submission. Keep credentials, signed URLs and raw subprocess output out of logs and user-facing errors.

## Rollout and rollback

1. Run Stash alongside MeTube at an authenticated test path with a separate media folder and database. Keep the current dashboard links unchanged.
2. Test existing media discovery with copies. Verify the release criteria below on LAN and Tailscale.
3. Drain the MeTube queue, stop its writer and back up its state. Mount `/srv/files/downloads` into Stash and index existing files. Leave MeTube history in its original volume.
4. Switch the shared Caddy route, both Homepage entries and monitors. Update the setup and recovery instructions in the [README](README.md). Verify Samba remains read-only.
5. To roll back, stop Stash, restore the previous routes and dashboard entries, and restart MeTube with its original volume. Retain Stash’s database and completed files. MeTube may lack history for files created by Stash.

## Release criteria

| Test | Expected result |
| --- | --- |
| Submit a video and an MP3 from a phone, then close the tab | Both finish server-side and appear on desktop after reopening |
| Submit five long jobs with default settings | At most four run at once. Cancelling one starts the waiting job and leaves no partial file visible |
| Disconnect and reconnect during a transfer | The queue reflects current server state without duplicate jobs |
| Restart with queued, active and finished jobs | Queued jobs resume scheduling, interrupted jobs offer retry and finished files remain available |
| Open an existing file and clear a job history entry | The file remains readable over HTTP and Samba. Confirmed file deletion removes it from both |
| Try an unsupported link, a private-network redirect and a full disk | Each fails safely with a useful message and no published partial output |
| Visit both routes without credentials | Caddy challenges access to the page, API, event stream and files |
| Use a real browser at 375 px and 1440 px widths | Add, cancel, retry, search, play and delete work without horizontal scrolling |

## Later releases

Prioritize playlist preview with individual selection and batch submission, then pause and resume where supported, per-job speed limits and saved format preferences. Public hosting, separate user accounts, DRM bypass and importing MeTube’s internal queue are outside the first release.
