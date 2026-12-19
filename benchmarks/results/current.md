# Working tree benchmark, 19 December 2026

The [local queue](current-local.log) ran eight 1,820,516-byte generated MP4s with four workers per trial. Engine order was Native, aria2c, aria2c, Native, Native, aria2c. All 48 outputs matched SHA-256. The three-run medians were 2.328 s and 7.723 CPU-seconds for Native and 2.206 s and 7.152 CPU-seconds for aria2c. The observed time ranges overlap. All post-idle samples showed four goroutines, nine descriptors and no staged files.

[Direct MP4](current-resume.log) used the same engine order. Timing covers the download call after inspection, including the version check. Fresh metadata always followed expired metadata so warm caches may affect the comparison. Native medians fell from 1.035 s to 0.640 s (3 to 2 requests) and aria2c from 1.110 s to 0.713 s (4 to 3 requests). All changed and unchanged partials produced matching hashes.

[Artwork](current-artwork.log) measured only the inspection step. With a simulated 100 ms image delay, the median single preview took 101.66 ms for eager loading and 1.06 microseconds when deferred. The deferred measurement excludes subsequent image delivery.

Run these in server for each engine in the order above, then run the artwork benchmark once.

```sh
STASH_BENCH=1 BENCH_ENGINE="$engine" WORKERS=4 BENCH_JOBS=8 go test -count=1 -v ./internal/app -run '^TestLocalWorkload$'
STASH_BENCH=1 BENCH_ENGINE="$engine" BENCH_RESUME=1 go test -count=1 -v ./internal/app -run '^TestLocalWorkload$'
go test ./internal/app -run '^$' -bench '^BenchmarkInspectionArtwork$' -benchmem -count=3
```

## Fedora Docker comparison

[One alternating pair per case](current-fedora.csv) compared v0.1.2 with the current Linux amd64 binary embedded in the earlier standalone cleanup image. Built locally with CGO enabled, Zig 0.14.1 targeting glibc 2.36, stripped symbols and embedded web assets. Binary SHA-256 was 3c51e1ddd004dc4706df2f8330612dbbb61c233513b1c676873cabaf42a67512. An initial CGO-disabled build failed SQLite startup and was excluded. The corrected run verified all 22 outputs. Summed wall time went from 45.834 to 48.460 s, summed CPU from 50.856 to 52.023 s and maximum sampled working memory from 132.59 to 162.05 MiB. Public network variability and launcher differences prevent attributing the change to the Go code alone.

## Installed packages with the native guard

[The follow-up run](installed-fedora.csv) used the same Stash binary as above, the installed Python 3.13 downloader packages from the pinned release, and the candidate guard, proxy adapter and aria2c launcher. This isolated packaging without transferring repository source. The image was assembled from existing layers on Fedora. A clean build of the edited Dockerfile remains unverified. Offline Native, aria2c and gallery checks passed with non-executable /tmp and no gallery mount. The comparison runner supplied the optional gallery mount to the candidate as in the earlier run.

| Measure | Prior standalone | Installed | Paired v0.1.2 |
|---|---:|---:|---:|
| Seven elapsed times summed (s) | 48.460 | 46.162 | 46.095 |
| CPU sum (s) | 52.023 | 50.418 | 49.682 |
| Maximum working memory (MiB) | 162.05 | 126.49 | 150.69 |
| Gallery elapsed (s) | 2.074 | 0.887 | 1.005 |
| Gallery peak working memory (MiB) | 74.71 | 28.28 | 33.11 |

All 22 paired downloads matched expected sizes and hashes. Each workload ran once per image over the public network. The release peak varied between runs, from 132.59 to 150.69 MiB. The installed build reduced peak working memory in every workload compared with the earlier standalone trial. Total elapsed time was within 0.2% of the paired release with 1.5% higher CPU usage.

The first single-file aria2c pair was unusually slow. [Three more alternating pairs](installed-single.csv) brought the four-pair median to 4.192 s installed versus 4.024 s for the release (+4.2%). Median CPU was 3.675 versus 3.585 s. All six additional hashes matched. The time ranges overlap, and the single-file result remains a limitation. Repeat trials are excluded from the seven-workload totals.
