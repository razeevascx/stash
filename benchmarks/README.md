# Stash performance tests

Run each experiment on an otherwise idle host. Use fresh output directories. Never point tests at a live queue, state directory or media library. Results here were collected on 19 December 2026. Times are seconds. CPU seconds add work across cores.

## Public Docker comparison (#1, #2, #3, #12, #21)

Requires Linux with cgroup v2, Docker access, UID 1000, Python 3.11 or newer and at least 2 GB free plus image storage. Use a local writable filesystem supporting bind mounts and SELinux relabeling. The runner creates fresh temporary directories, binds random loopback ports, reads only its own containers' cgroups and removes each container and temporary directory in a finally block. Each run uses a 1450 MiB memory cap. Keep the machine powered on through cleanup.

From the repository root, pull the exact images and start the comparison. The baseline uses about 4.35 GB of public W3C media before retries or image pulls. The optional worker matrix uses another 140 MB.

```sh
docker pull ghcr.io/razeevascx/stash@sha256:093a9ae9868c070a22b346837ca0f1e3d113f7066290056c5f6ceda274a98088
docker pull ghcr.io/alexta69/metube@sha256:a1e9f7e68fe269eaacd4d6cead981dc2c740f8fe338e1064041a61bd80f65bf8
runner="$PWD/benchmarks/docker.py"
mkdir -p "$HOME/stash-tests"
cd "$(mktemp -d "$HOME/stash-tests/run.XXXXXXXX")"
python3 "$runner" --run
python3 "$runner" --workers
```

The runner writes versions.txt, trials.csv, summary.csv and workers.csv. To regenerate a summary, copy a trial CSV to trials.csv in a new directory and run `python3 "$runner" --summary`. Failed rows retain a category, never downloader output. Inspect the error column and failure counts before using results. Timing starts just before inspection or MeTube submission and ends at the expected file sizes. Each file must then match the known SHA-256. Startup to HTTP readiness and idle memory after one second are separate. Working memory is memory.current minus inactive_file. Anonymous memory and working memory are sampled every 25 ms, so short peaks can be missed. The sampler checks aria2c process names against the requested engine. PID counts include short-lived invocations and do not measure connections.

[Four balanced rounds](results/fedora.csv) covered one Sintel trailer, three simultaneous files and one Bunny movie. All 80 hashes matched across 48 trials. Fedora 45, Intel i3-5005U, Docker 29.10.1, Stash v0.1.2 and MeTube 2026.12.17, both using yt-dlp 2026.12.12. Stash used aria2c 1.36.0 and FFmpeg 7.1.1. MeTube used aria2c 1.37.0 and FFmpeg n8.1.4-42-g989534991c. Public network variation affects these medians.

| Stash workload | Native elapsed | aria2c elapsed | Native CPU | aria2c CPU |
|---|---:|---:|---:|---:|
| 4.37 MB | 3.93 | 4.05 | 3.49 | 3.57 |
| Three files | 5.83 | 6.20 | 14.50 | 14.64 |
| 249 MB | 10.87 | 13.51 | 5.24 | 7.73 |

The [worker matrix](results/workers.csv) first inspected eight uniquely tagged Sintel URLs sequentially, then submitted the backlog at Native settings. HTTP probes fetched the app page every 250 ms. One run per setting gives a starting point for tuning.

| Workers | Elapsed | CPU | Peak working MiB | Median page ms | Worst page ms |
|---:|---:|---:|---:|---:|---:|
| 1 | 16.55 | 14.19 | 49.38 | 1.83 | 2.84 |
| 2 | 9.15 | 14.93 | 89.92 | 2.38 | 3.54 |
| 4 | 7.57 | 24.30 | 167.05 | 3.54 | 5.50 |
| 8 | 7.39 | 25.65 | 326.74 | 4.33 | 10.50 |

Four to eight saved 0.18 s while almost doubling peak working memory. Keep the configured ceiling. These runs do not establish an adaptive scheduling policy.

## Docker runtime comparison (#10, #11)

Build the current Dockerfile for Linux AMD64 and follow the network-disabled smoke step from `.github/workflows/image.yml`. To reproduce the older standalone run, add `--build-arg DOWNLOADER_RUNTIME=standalone` at build time and supply the gallery tmpfs documented in the root README for the smoke test. Both benchmark runners mount it for compatibility. On the same host, run these from a new writable directory, with `runner` set as above. The comparison uses about 1.1 GB of public media. The startup test runs offline.

```sh
candidate=$(docker image inspect --format '{{.Id}}' stash:local)
python3 "$runner" --candidate "$candidate"
python3 "$(dirname "$runner")/startup.py" "$candidate"
```

[One alternating pair per workload](results/candidate.csv) compared the local standalone build with v0.1.2. All 22 outputs matched. The candidate used more CPU in every pair. Peak working memory rose from 124 to 177 MiB for the Native queue and from 34 to 75 MiB for the PNG. Single-file wall times varied. The [follow-up](results/current.md) uses the installed packages with the native guard. The pinned CLI versions match but the embedded runtimes and dependency sets differ. The standalone build removed the bridge, not the embedded Python runtimes.

## Controlled host measurements

On macOS arm64 with Apple M4, yt-dlp 2026.12.12, gallery-dl 1.32.22 and FFmpeg 9.1. Use Python 3.11+, ffmpeg, ffprobe, yt-dlp, gallery-dl and aria2c on PATH. Each script writes CSV in the current directory, refuses to overwrite results and uses disposable generated media. No external origin is needed. Run the following separately from a fresh output directory with `bench` set to the absolute benchmarks directory.

```sh
python3 "$bench/media.py" streams
python3 "$bench/media.py" direct
python3 "$bench/media.py" processing
python3 "$bench/media.py" extraction
python3 "$bench/conversion.py"
python3 "$bench/batch.py"
```

**Large transfers are opt-in.** `python3 "$bench/media.py" large --rounds 1` writes about 48 GB cumulatively over loopback. Allow at least 7 GB free on the temporary filesystem. It pads a valid MP4 with an ISO BMFF free-space box, streams zeros without allocating a multi-GB buffer, verifies SHA-256 and removes each trial before the next. The default two rounds reverse engine order. [One large round](results/large.csv) used the earlier CSV schema before adding response and RSS counters. Treat this as a throughput control. Dropped connections, automatic recovery and production use of the Go prototype are separate questions.

The generated media is ten seconds of testsrc2, 640×360 at 24 fps, x264 ultrafast with a keyframe interval of 24 and 440 Hz AAC audio. A local HTTP/1.0 server supports ranges and controlled delay. The cap applies per response. First write measures time to the server's first body write. Peak HTTP counts concurrent request handlers, including abandoned requests. Child CPU excludes the fixture server. The CLI suite reports cumulative maximum child RSS in KiB. Batch and conversion tables report per-child peak RSS in native units, bytes on macOS.

- [Direct HTTP](results/direct.csv) and [large transfers](results/large.csv) tested byte ranges on and off with and without a connection cap. Native usually won uncapped. At 5 GB and 64 MiB/s per connection, ranges let aria2c finish in 17.35 s versus 75.72 s for Native, using 12.38 versus 7.30 CPU-seconds. Without ranges both took about 76 s.
- [Streams](results/streams.csv) tested one and three concurrent jobs, reversing fragment order in round two. All 96 files passed packet hashes and playback checks. With three jobs and 80 ms delay, HLS averaged 2.51, 1.59 and 1.63 s at 1, 4 and 8 fragments. DASH averaged 2.03, 1.37 and 1.30 s. With no delay HLS averaged 0.98, 0.99 and 1.10 s. No retry messages appeared. Eight fragments reached 24 simultaneous requests. Keep the current setting.
- [Extraction](results/extraction.csv) used an HTML video page. Three normal downloads made six requests. Complete fixture metadata reduced a single transfer from two requests to one. [Direct processing](results/processing.csv) restricted matching only after confirming the exact generic URL. The generic step took 0.75–0.78 s compared with 1.05–1.09 s normally. The metadata file exists only in the private temporary fixture directory. Production keeps re-extraction for sites, incomplete playlists, credentials, signed links and changed choices.
- [Conversion](results/conversion.csv) isolates the FFmpeg children. Each row includes output bytes and peak RSS. Median serial CPU for audio stream copy, 192 kbps MP3 and MKV remux was 0.047, 0.107 and 0.050 s. Mixed three-job costs were similar. All outputs passed format, stream, duration, title and decode checks. Cancellation and a file-size ceiling must fail. A separate offline Docker check writing ten seconds of MP3 to a 64 KiB tmpfs returned ENOSPC.
- [Bounded CLI batches](results/batch.csv) cover single files and three same-option URLs, comparing fresh commands with one invocation per batch. A batch amortizes startup, but one process cannot independently cancel its middle item or enforce per-job credential, progress and retry boundaries using this command interface. Keep isolated commands. There is no persistent production pool to expire. The results do not establish that a long-lived session is safe.

## Go experiments

From `server/`, run each command in a fresh test process. Leave the local app stopped and port 18493 free. The first two use only a generated loopback fixture. Public profiles use only fixed W3C media and require network access. The tests never use a live library.

```sh
STASH_BENCH=1 BENCH_SERIAL=1 BENCH_JOBS=100 BENCH_IDLE=10 WORKERS=2 go test -count=1 -v ./internal/app -run '^TestLocalWorkload$'
STASH_BENCH=1 BENCH_RECOVERY=1 BENCH_JOBS=3 WORKERS=2 go test -race -count=1 -v ./internal/app -run '^TestLocalWorkload$'
STASH_NETWORK_BENCH=1 go test -count=1 -v ./internal/outbound -run '^TestPublicTransportProfile$'
STASH_NETWORK_BENCH=1 go test -count=1 -v ./internal/app -run '^TestPublicDirectFixtures$'
go test ./internal/app -run '^$' -bench BenchmarkInspectionArtwork -benchtime=10x
go test ./internal/app -run '^$' -bench BenchmarkPerformance
```

The [earlier Fedora profiling](https://github.com/razeevascx/stash/issues/1) attributed 1.34 child CPU-seconds to setup and 1.88 to extraction on one MP4. Imports and transfer are nested in these totals. In a separate M4 trial, inspection took 1.042 s and 0.840 child CPU-seconds. An already inspected Native transfer took 1.299 s and 0.885 child CPU-seconds. Normal combined cost was 2.341 s and 1.725 child CPU-seconds. Go parent CPU for the Native transfer was 0.016 s.

The test-only Go prototype downloaded that MP4 in 0.301 s with 0.016 CPU-seconds and the PNG in 0.164 s with 0.005 CPU-seconds. The reference aria2c transfer took 1.486 s and the gallery command took 0.273 s. Hashes matched. Only preselected unprotected public files with a known exact size, MIME, signature and expiry qualify in this experiment. It rejects redirects and checks strong ETags and exact ranges on resume. The application continues to use its existing downloaders. Real site results may require headers, credentials, cookies or a specific representation. Never persist transient links for this optimization.

In the network profile, HTTPS MP4 first-byte latency fell from 176 to 34 ms direct and from 176 to 42 ms via CONNECT. Each origin needed one cold DNS lookup and TLS handshake, then reused the connection. Plain HTTP returned redirects, so no HTTP media throughput conclusion is available. The proxy closes response bodies and uses the Go transport's default per-host idle limit. No transport change was made.

The artwork benchmark isolates cover handling and JSON encoding. With a 128 KiB image and 100 ms delay, eager cover work took 101.6–101.8 ms across single links, galleries and playlists. Fast images cost 0.63–0.88 ms. Missing images still cost one request. Deferred inspection made zero image requests in all cases. Viewing or saving a cover can still fetch it. The shared performance sampler measured 19 ns idle and 154 ns with four jobs, allocating 16 bytes in that active case. Opening the panel adds no HTTP requests.

## Recovery, memory and scheduling

- From a fresh Docker output directory, run `python3 "$runner" --soak`. This downloads about 442 MB of repeated public media, reusing a single inspection in one isolated v0.1.2 container. The [successful repeat](results/soak.csv) verified 100 serial downloads and one retry after cancellation. At two configured workers and 10 seconds idle, anonymous memory rose from 2.63 to 7.58 MiB and working memory from 3.88 to 10.32 MiB. A hundred retained files and 86,016 bytes of state remained. The queue, staging and child processes drained. No unbounded growth established. Local Go sampling separately found four goroutines and nine descriptors at every ten-job checkpoint. The first Docker attempt reached 100 but the retry required duplicate confirmation. The repeat used confirmation and verified all 101 outputs.
- Reproduce the mixed workload with `STASH_BENCH=1 BENCH_JOBS=32 BENCH_MIXED=1 WORKERS=4 go test -count=1 -v ./internal/app -run '^TestLocalWorkload$'` from server. Repeat with `BENCH_PRESSURE=1`. The test lowers the cap to two after one second, then adds one slot at seven and eight seconds. Existing transfers continue. Fixed and simulated pressure runs respectively took 14.11 and 13.86 seconds, 41.52 and 31.92 CPU-seconds and 64 requests each. The test checks FIFO admission, ceiling, direct hashes and converted stream readability. This synthetic schedule tests recovery. It is not a detector of actual system pressure.
- [Offline container startup](results/startup.csv) used three alternating rounds at one and three parallel launches. The single standalone gallery executable used about 46 MiB of temporary shared memory and three used about 138 MiB. Normal exits released it. Killing a launch after 200 ms left 25,772 KiB. With parent-owned directories, three concurrent cancelled inspections went from 0 to 97,152 KiB and back to 0. The Go test also checks that cleanup leaves another job intact. These startup trials overlapped part of a repeat soak, so use CPU and memory as diagnostics only. The bridge has Python 3.13.18, while standalone yt-dlp embeds 3.14. Isolating dependency cost needs a matched build.
- The batch script also terminates a worker on the second item, simulates a timeout, checks that its process group exits and restarts only remaining fixture items. Both cases preserved the first output and produced exactly three matching files. Production still exits workers after every command, leaving no idle pool.

The Go prototype can use the same large fixture in a separate process. Build it in a private scratch directory and run from a fresh output directory. Allow another 24 GB of cumulative temporary writes per round.

```sh
binary="$PWD/direct.test"
(cd "$bench/../server" && go test -c -o "$binary" ./internal/app)
python3 "$bench/media.py" large --rounds 1 --go-binary "$binary"
```

**Resume warning.** Run `python3 "$bench/recovery.py"` on generated 12 MiB media. Inspect the hash column even when the exit code is zero. In the [first run](results/recovery.csv), Native returned success after a resource changed during interruption, but the resumed output mixed versions. Unchanged resumes and dropped connections passed. The test-only Go path requires an exact range and matching validator. It rejects changed resources. Do not use the current CLI result as evidence of safe resume on mutable URLs. When a source changes, cancel the old job and start a fresh download.

### Large transfer repeat and recovery

Use `--reverse --rounds 1` in a fresh directory for the [opposite order](results/large-reverse.csv). Each trial starts a fresh process with potentially warm OS caches. No cache flush was forced. Across both CLI rounds, uncapped 5 GB range transfers took 3.28–3.97 s with Native and 15.24–18.67 s with aria2c. With a 64 MiB/s connection cap they took about 76 s and 17.35–19.24 s respectively. The [single Go round](results/large-go.csv) took 2.29 s uncapped and 74.61 s capped with ranges. Keep Auto unchanged given the dependence on server behavior. First write measures server response timing. Peak HTTP measures simultaneous requests. Child RSS is a cumulative high-water mark. Budget one full output plus temporary overhead per trial.

Stash checks validators for eligible anonymous single-format direct MP4s and discards stale partials. Other inputs still depend on downloader recovery. From server run `STASH_BENCH=1 BENCH_RESUME=1 BENCH_ENGINE=native go test -count=1 -v ./internal/app -run '^TestLocalWorkload$'` and repeat with aria2c. Replace BENCH_RESUME with BENCH_SITE to exercise generated site pages or BENCH_RESTART with BENCH_IDLE=10 to time the next job after idle. Each command exits immediately on completion so low-memory hosts retain no idle downloader.

### Matched launcher diagnostic

Build from the repository root with `docker build --build-arg CANDIDATE=stash:local -t stash:matched - < benchmarks/launcher.Dockerfile`. From a fresh directory run `python3 "$bench/startup.py" "$(docker image inspect --format '{{.Id}}' stash:matched)"`. In [three alternating rounds](results/matched.csv) with Python 3.13.18, single-launch medians for the bridge and matched standalone build were 0.735 and 0.757 s for yt-dlp and 0.327 and 0.388 s for gallery. Keep the release launcher.
