"""Report downloader behavior on interrupted synthetic transfers, including hash failures."""

import csv
import hashlib
import http.server as h
import os
import signal
import subprocess as sp
import tempfile
import threading
import time
from pathlib import Path

size = 12 * 1024**2


class Origin(h.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        global drop
        current = version
        self.send_response(206 if "Range" in self.headers else 200)
        a, b = 0, size - 1
        if "Range" in self.headers:
            a, b = self.headers["Range"].split("=")[1].split("-")
            a, b = int(a), min(int(b or size - 1), size - 1)
            self.send_header("Content-Range", f"bytes {a}-{b}/{size}")
        self.send_header("Accept-Ranges", "bytes")
        self.send_header("Content-Type", "video/mp4")
        self.send_header("Content-Length", str(b - a + 1))
        self.send_header("ETag", '"v' + str(current) + '"')
        self.end_headers()
        try:
            for pos in range(a, b + 1, 65536):
                self.wfile.write(payload[current][pos : min(pos + 65536, b + 1)])
                time.sleep(0.012)
                if drop and pos - a >= 1024**2:
                    drop = False
                    return
        except OSError:
            pass


with tempfile.TemporaryDirectory() as tmp, open("recovery.csv", "x") as out:
    root = Path(tmp)
    source = root / "src.mp4"
    sp.run(
        [
            "ffmpeg",
            "-v",
            "error",
            "-f",
            "lavfi",
            "-i",
            "testsrc=size=320x180:rate=24",
            "-frames:v",
            "24",
            source,
        ],
        check=True,
    )
    raw = source.read_bytes()
    payload = [
        raw
        + (size - len(raw)).to_bytes(4, "big")
        + b"free"
        + bytes([i]) * (size - len(raw) - 8)
        for i in [0, 1]
    ]
    service = h.ThreadingHTTPServer(("127.0.0.1", 0), Origin)
    threading.Thread(target=service.serve_forever, daemon=True).start()
    writer = csv.writer(out)
    writer.writerow(["engine", "scenario", "checkpoint_bytes", "exit", "hash_matches"])
    for engine in ["native", "aria2c"]:
        for scenario in ["resume", "changed", "drop"]:
            version = 0
            drop = scenario == "drop"
            folder = root / (scenario + engine)
            folder.mkdir()
            cmd = [
                "yt-dlp",
                "--ignore-config",
                "--no-plugin-dirs",
                "--no-cache-dir",
                "--proxy",
                "",
                "--continue",
                "--downloader",
                engine,
                "-o",
                "clip.mp4",
                "--",
                f"http://127.0.0.1:{service.server_port}/video.mp4",
            ]
            checkpoint = 0
            if not drop:
                proc = sp.Popen(
                    cmd,
                    cwd=folder,
                    stdout=sp.DEVNULL,
                    stderr=sp.DEVNULL,
                    start_new_session=True,
                )
                deadline = time.monotonic() + 10
                try:
                    while time.monotonic() < deadline:
                        checkpoint = sum(
                            p.stat().st_size for p in folder.glob("*.part")
                        )
                        if checkpoint >= 524288:
                            break
                        time.sleep(0.01)
                finally:
                    if proc.poll() is None:
                        os.killpg(proc.pid, signal.SIGKILL)
                    proc.wait()
                if checkpoint < 524288:
                    raise ValueError("no partial file")
                if scenario == "changed":
                    version = 1
            result = sp.run(
                cmd,
                cwd=folder,
                stdout=sp.DEVNULL,
                stderr=sp.DEVNULL,
                timeout=45,
                check=False,
            )
            final = folder / "clip.mp4"
            ok = (
                final.exists()
                and hashlib.sha256(final.read_bytes()).digest()
                == hashlib.sha256(payload[version]).digest()
            )
            writer.writerow([engine, scenario, checkpoint, result.returncode, ok])
            out.flush()
    service.shutdown()
    service.server_close()
