# Server performance and reuse review

Reviewed the Go entry point and both internal packages on 19 December 2026. The baseline includes the shared one-second event snapshot introduced before this review.

## Local measurements

Two runs of ten iterations per benchmark on an Apple M4, macOS arm64. Times below are the range of the two run averages. Tests use temporary files, an isolated SQLite database and in-process HTTP handlers.

| Work per iteration | Before | After |
| --- | ---: | ---: |
| Enqueue 50 distinct Telegram jobs | 19.08–19.40 ms | 0.70–0.77 ms |
| Serve a two-byte range near the middle of 500 files | 1.49–1.65 ms | 0.56–0.69 ms |
| Serve one Library update to five clients with 500 files | 1.82–1.88 ms | 1.84–1.90 ms |

The event results overlap. The change reduced allocations from about 4,950 to 4,440 per five clients. These measurements exclude network transfers, Telegram delivery, downloader subprocesses and transcoding.

## Findings by area

| Area | Changes and remaining costs |
| --- | --- |
| Startup, HTTP routes and live updates | Kept the embedded frontend and shared snapshot. Each refresh still reads Library metadata and walks the media tree while clients are connected. External file changes remain visible. |
| Library, file serving and renames | Shared file visibility checks and IDs. Individual lookups stop at the matching path and skip unrelated file metadata. Playback skips title queries. Late matches and missing IDs still require a directory walk. |
| Queue, actions and persistence | Shared job construction, duplicate checks, batch writes and scheduling. Multi-job writes reuse a prepared statement inside one transaction. The queue lock still covers database commits. |
| Telegram | Replaced repeated queue scans and individual commits with a source lookup and a single transaction. A failed write now rolls back the entire batch. Mixed playlist expansion remains bounded by time and file count. |
| Playlists and subscriptions | Reused batch validation, job creation and feed loading. Subscriptions check disk space once per batch. Workers still check space before starting a download. |
| Network and proxy | Parsed reserved networks once. Successful DNS checks are shared within one batch. New outbound connections still resolve and validate their destination. |
| Cookies, gallery and downloader commands | Shared temporary file writing, private settings replacement and cookie arguments. Each subprocess keeps its own cookie copy and cleanup. |
| Formats, output and worker lifecycle | Kept format-specific validation, conversion, cancellation, staging and publication paths separate. No change to default quality, concurrency or encoder settings. |

## Verification

From the repository root, build web assets first if needed. Run the following inside the server directory.

```sh
go test -race -shuffle=on -cover ./...
go vet ./...
go build -o stash .
go test ./internal/app -run '^$' -bench 'PlaybackSeek|TelegramQueue|EventFanout' -benchtime=10x -count=2
```

Statement coverage was 74.3% in the app package and 60.0% in outbound. The executable entry point has no automated coverage. Regression tests include batch rollback, duplicate job accounting, range requests, private file handling and per-batch URL validation.

The next measurement worth taking is a production-sized Library refresh on the storage device used for deployment. A persistent index would need to handle external changes, deletions and restarts correctly. The current measurements do not establish a need for that extra state.
