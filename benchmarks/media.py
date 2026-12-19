"""Controlled CLI experiments. Only generated fixtures are served on loopback."""

import argparse
import concurrent.futures
import csv
import hashlib
import http.server
import json
import os
import resource
import shutil
import struct
import subprocess as sp
import sys
import tempfile
import threading
import time
import urllib.parse
from pathlib import Path

clock = time.monotonic
lock = threading.Lock()


class Origin(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_HEAD(self):
        self.do_GET()

    def do_GET(self):
        global peak, active, requests, first, sent
        name = urllib.parse.urlsplit(self.path).path[1:]
        if name not in files:
            return self.send_error(404)
        data = files[name]
        size = total if name == "source.mp4" else len(data)
        with lock:
            active += 1
            requests += 1
            peak = max(peak, active)
        try:
            time.sleep(delay / 1000)
            a, b = 0, size - 1
            if ranges and "Range" in self.headers:
                a, b = self.headers["Range"].split("=")[1].split("-")
                a, b = int(a), min(int(b or size - 1), size - 1)
                if a > b:
                    return self.send_error(416)
                self.send_response(206)
                self.send_header("Content-Range", f"bytes {a}-{b}/{size}")
            else:
                self.send_response(200)
            if ranges:
                self.send_header("Accept-Ranges", "bytes")
            self.send_header(
                "Content-Type", self.server.types.get(name, "application/octet-stream")
            )
            self.send_header("Content-Length", str(b - a + 1))
            self.end_headers()
            if self.command == "HEAD":
                return
            start = clock()
            for offset in range(a, b + 1, 262144):
                length = min(262144, b - offset + 1)
                self.wfile.write(data[offset : offset + length].ljust(length, b"\0"))
                with lock:
                    if not first:
                        first = clock()
                    if offset == a:
                        sent += 1
                if cap:
                    time.sleep(max(0, (offset - a + length) / cap - (clock() - start)))
        except (BrokenPipeError, ConnectionResetError):
            pass
        finally:
            with lock:
                active -= 1


def cpu():
    return sum(os.times()[2:4])


def ff(*args):
    return sp.check_output(["ffmpeg", "-nostdin", "-loglevel", "error", *args])


def video(path):
    return ff(
        "-i", path, "-map", "0:v:0", "-c", "copy", "-f", "hash", "-hash", "sha256", "-"
    )


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").digest()


def trial(kind, n, jobs, engine):
    global peak, requests, first, sent
    peak = requests = first = sent = 0
    stream = kind in ("HLS", "DASH")
    name = {"HLS": "media_0.m3u8", "DASH": "d.mpd"}.get(kind, "source.mp4")
    if kind in ("page", "page_metadata"):
        name = "page.html"
    opts = {
        "audio": ["-x"],
        "mp3": ["-x", "--audio-format", "mp3"],
        "mkv": ["--remux-video", "mkv"],
    }.get(kind, [])
    with tempfile.TemporaryDirectory(dir=root) as tmp:
        folder = Path(tmp)

        retries = [0] * jobs

        def job(i):
            if engine == "go":
                env = dict(
                    os.environ,
                    STASH_FIXTURE_PORT=str(server.server_port),
                    STASH_FIXTURE_BYTES=str(total),
                )
                sp.run(
                    [args_binary, "-test.run", "^TestLoopbackTransfer$"],
                    cwd=folder,
                    env=env,
                    check=True,
                    timeout=240,
                    stdout=sp.DEVNULL,
                )
                return folder / "media" / "0.mp4"

            addr = base + name + f"?id={i}"
            args = [
                "yt-dlp",
                "--ignore-config",
                "--no-plugin-dirs",
                "--no-cache-dir",
                "--no-playlist",
                "--proxy",
                "",
                "--no-progress",
                "--abort-on-unavailable-fragments",
                "--downloader",
                engine,
                "-N",
                str(n),
                "-f",
                "bestvideo/best" if stream else "best",
                "-o",
                str(folder / f"{i}.%(ext)s"),
            ]
            if kind == "generic":
                args += ["--ies", "generic"]
            if kind in ("metadata", "page_metadata"):
                args += ["--load-info-json", str(info)]
            else:
                args += ["--", addr]
            result = sp.run(
                [*args[:1], "-v", *opts, *args[1:]],
                capture_output=True,
                timeout=240,
                check=True,
            )
            if (b"Invoking aria2c downloader" in result.stderr) != (engine == "aria2c"):
                raise ValueError("engine")
            retries[i] = result.stderr.count(b"Retrying") + result.stdout.count(
                b"Retrying"
            )
            return next(folder.glob(f"{i}.*"))

        before = cpu()
        start = clock()
        with concurrent.futures.ThreadPoolExecutor(jobs) as pool:
            paths = list(pool.map(job, range(jobs)))
        elapsed = clock() - start
        cost = cpu() - before
        for p in paths:
            if stream or kind == "mkv":
                if video(p) != expected:
                    raise ValueError("video packets")
            elif kind in ("audio", "mp3"):
                probe = json.loads(
                    sp.check_output(
                        ["ffprobe", "-v", "error", "-show_streams", "-of", "json", p]
                    )
                )["streams"]
                if (
                    len(probe) != 1
                    or probe[0]["codec_name"] != ("mp3" if kind == "mp3" else "aac")
                    or abs(float(probe[0]["duration"]) - 10) > 0.2
                ):
                    raise ValueError("audio")
            elif digest(p) != reference:
                raise ValueError("sha256")
            if stream or opts:
                ff("-xerror", "-i", p, "-f", "null", "-")
        row = [
            r,
            kind,
            delay,
            engine,
            n,
            jobs,
            total,
            ranges,
            cap,
            round(elapsed, 4),
            round(cost, 3),
            peak,
            requests,
            round(first - start, 4),
            round(total * jobs / elapsed / 1e6, 3) if not stream else "",
            round(cost / (total * jobs / 1e9), 3) if not stream else "",
            sum(p.stat().st_size for p in paths),
            sent,
            sum(retries),
            resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss
            // (1024 if sys.platform == "darwin" else 1),
        ]
        print(*row, flush=True)
        writer.writerow(row)
        output.flush()


def fixture(size):
    global total, reference
    data = source
    total = size or len(data)
    if size:
        data += struct.pack(">I4sQ", 1, b"free", size - len(data))
    files["source.mp4"] = data
    h = hashlib.sha256(data)
    block = bytes(1 << 20)
    for i in range(len(data), total, len(block)):
        h.update(block[: min(total - i, len(block))])
    reference = h.digest()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "suite", choices=["streams", "direct", "processing", "large", "extraction"]
    )
    parser.add_argument("--rounds", type=int, default=2)
    parser.add_argument(
        "--reverse", action="store_true", help="Start with aria2c in round one"
    )
    parser.add_argument(
        "--go-binary",
        type=Path,
        help="Go test binary for isolated Go transfer trials only",
    )
    args = parser.parse_args()
    if args.go_binary:
        if args.suite not in ("large", "direct"):
            parser.error("Go trials require large or direct")
        args_binary = args.go_binary.resolve(strict=True)
    if args.rounds < 1:
        parser.error("positive rounds required")
    with (
        tempfile.TemporaryDirectory() as directory,
        open(args.suite + ("-go" if args.go_binary else "") + ".csv", "x") as output,
    ):
        root = Path(directory)
        src = root / "source.mp4"
        ff(
            "-f",
            "lavfi",
            "-i",
            "testsrc2=size=640x360:rate=24",
            "-f",
            "lavfi",
            "-i",
            "sine=frequency=440",
            "-t",
            "10",
            "-c:v",
            "libx264",
            "-preset",
            "ultrafast",
            "-g",
            "24",
            "-c:a",
            "aac",
            "-movflags",
            "+faststart",
            src,
        )
        ff(
            "-i",
            src,
            "-map",
            "0:v",
            "-c",
            "copy",
            "-f",
            "dash",
            "-seg_duration",
            "1",
            "-hls_playlist",
            "1",
            root / "d.mpd",
        )
        expected = video(src)
        files = {f.name: f.read_bytes() for f in root.iterdir() if f.is_file()}
        source = files["source.mp4"]
        fixture(0)
        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Origin)
        server.types = {
            "page.html": "text/html",
            "source.mp4": "video/mp4",
            "d.mpd": "application/dash+xml",
            "media_0.m3u8": "application/vnd.apple.mpegurl",
        }
        threading.Thread(target=server.serve_forever, daemon=True).start()
        base = f"http://127.0.0.1:{server.server_port}/"
        writer = csv.writer(output)
        writer.writerow(
            [
                "round",
                "protocol",
                "delay_ms",
                "engine",
                "fragments",
                "files",
                "source_bytes",
                "ranges",
                "cap_Bps",
                "seconds",
                "cpu_seconds",
                "peak_http",
                "requests",
                "first_write_s",
                "source_MBps",
                "cpu_s_per_source_GB",
                "output_bytes",
                "responses_started",
                "retry_messages",
                "children_high_water_kib",
            ]
        )
        active = peak = requests = first = sent = cap = 0
        ranges = True
        delay = 80
        for r in range(1, args.rounds + 1):
            if args.suite == "streams":
                for jobs in [1, 3]:
                    for delay in [80, 0]:
                        for kind in ["HLS", "DASH"]:
                            for n in [1, 4, 8] if r % 2 else [8, 4, 1]:
                                trial(kind, n, jobs, "native")
            elif args.suite in ("processing", "extraction"):
                files["page.html"] = (
                    b'<html><head><title>Fixture</title></head><body><video controls src="/source.mp4"></video></body></html>'
                )
                page = args.suite == "extraction"
                info = root / "info.json"
                start = clock()
                before = cpu()
                requests = 0
                info.write_bytes(
                    sp.check_output(
                        [
                            "yt-dlp",
                            "--ignore-config",
                            "--no-plugin-dirs",
                            "--proxy",
                            "",
                            "-J",
                            base + ("page.html?id=0" if page else "source.mp4?id=0"),
                        ]
                    )
                )
                print("inspect", clock() - start, cpu() - before, requests, flush=True)
                result = json.loads(info.read_bytes())
                if not page and (
                    result.get("extractor") != "generic"
                    or result.get("url") != base + "source.mp4?id=0"
                ):
                    raise ValueError("unexpected extractor")
                if page:
                    trial("page", 1, 1, "native")
                    trial("page_metadata", 1, 1, "native")
                    trial("page", 1, 3, "native")
                    continue
                for kind in ["MP4", "generic", "metadata", "audio", "mp3", "mkv"]:
                    trial(kind, 1, 1, "native")
            else:
                for size in (
                    [10**9, 5 * 10**9] if args.suite == "large" else [32 * 1024**2]
                ):
                    if shutil.disk_usage(root).free < size + 2 * 10**9:
                        raise SystemExit("insufficient free space")
                    fixture(size)
                    for ranges in [True, False]:
                        for cap in [0, 64 * 1024**2 if size >= 10**9 else 8 * 1024**2]:
                            for engine in (
                                ["go"]
                                if args.go_binary
                                else (
                                    ["native", "aria2c"]
                                    if bool(r % 2) != args.reverse
                                    else ["aria2c", "native"]
                                )
                            ):
                                trial("MP4", 1, 1, engine)
        server.shutdown()
        server.server_close()
