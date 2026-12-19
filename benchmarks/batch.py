"""Compare isolated commands to one bounded CLI batch of generated files."""

import csv
import hashlib
import http.server
import os
import signal
import subprocess as sp
import tempfile
import threading
import time
from pathlib import Path


class Origin(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        ext = self.path.rsplit(".", 1)[-1]
        if ext not in data:
            return self.send_error(404)
        if self.path == "/1.mp4" and stalled.is_set():
            reached.set()
            release.wait(10)
            return
        self.send_response(200)
        self.send_header("Content-Length", str(len(data[ext])))
        self.send_header("Content-Type", "image/png" if ext == "png" else "video/mp4")
        self.end_headers()
        self.wfile.write(data[ext])


def run(tool, ext, count, batch, inspect):
    links = [base + str(i) + "." + ext for i in range(count)]
    with tempfile.TemporaryDirectory(dir=root) as tmp:
        if tool == "gallery-dl":
            cmd = [
                tool,
                "--config-ignore",
                "--no-input",
                "--no-postprocessors",
                "--cache-file",
                ":memory:",
                "--proxy",
                "",
                "-o",
                "extractor.modules=directlink",
                "-D",
                tmp,
                "-f",
                "{filename}.{extension}",
            ]
            if inspect:
                cmd += ["-J"]
        else:
            cmd = [
                tool,
                "--ignore-config",
                "--no-plugin-dirs",
                "--no-cache-dir",
                "--proxy",
                "",
                "-o",
                "%(id)s.%(ext)s",
            ]
            if inspect:
                cmd += ["-J"]
        start = time.monotonic()
        cost = 0
        peak = 0
        for group in [links] if batch else [[link] for link in links]:
            proc = sp.Popen(
                [*cmd, "--", *group], cwd=tmp, stdout=sp.DEVNULL, stderr=sp.DEVNULL
            )
            try:
                _, status, usage = os.wait4(proc.pid, 0)
                proc.returncode = os.waitstatus_to_exitcode(status)
                if proc.returncode:
                    raise RuntimeError(tool + " failed")
                cost += usage.ru_utime + usage.ru_stime
                peak = max(peak, usage.ru_maxrss)
            finally:
                proc.wait()
        elapsed = time.monotonic() - start
        outputs = list(Path(tmp).glob("*." + ext))
        if len(outputs) != (0 if inspect else count) or any(
            hashlib.sha256(p.read_bytes()).digest()
            != hashlib.sha256(data[ext]).digest()
            for p in outputs
        ):
            raise ValueError("output verification failed")
        return [
            tool,
            count,
            batch,
            "inspect" if inspect else "transfer",
            round(elapsed, 4),
            round(cost, 4),
            peak,
        ]


def restart_check(reason):
    # A batch only shares one option set. Restart from verified output
    # boundaries rather than replaying completed URLs.
    with tempfile.TemporaryDirectory(dir=root) as tmp:
        cmd = [
            "yt-dlp",
            "--ignore-config",
            "--no-plugin-dirs",
            "--no-cache-dir",
            "--proxy",
            "",
            "-o",
            "%(id)s.%(ext)s",
            "--",
        ]
        links = [base + str(i) + ".mp4" for i in range(3)]
        stalled.set()
        reached.clear()
        release.clear()
        proc = sp.Popen(
            [*cmd, *links],
            cwd=tmp,
            start_new_session=True,
            stdout=sp.DEVNULL,
            stderr=sp.DEVNULL,
        )
        try:
            if not reached.wait(10):
                raise RuntimeError("second item never started")
            if reason == "timeout":
                try:
                    proc.wait(timeout=0.2)
                except sp.TimeoutExpired:
                    pass
                else:
                    raise RuntimeError("worker unexpectedly finished")
        finally:
            if proc.poll() is None:
                os.killpg(proc.pid, signal.SIGKILL)
            proc.wait(timeout=5)
            stalled.clear()
            release.set()
        try:
            os.killpg(proc.pid, 0)
        except ProcessLookupError:
            pass
        else:
            raise RuntimeError("worker left children")
        initial = list(Path(tmp).glob("*.mp4"))
        if len(initial) != 1 or initial[0].read_bytes() != data["mp4"]:
            raise ValueError("invalid checkpoint")
        prior = initial[0].stat().st_mtime_ns
        sp.run([*cmd, *links[1:]], cwd=tmp, check=True, timeout=15, stdout=sp.DEVNULL)
        outputs = list(Path(tmp).glob("*.mp4"))
        if (
            len(outputs) != 3
            or initial[0].stat().st_mtime_ns != prior
            or any(p.read_bytes() != data["mp4"] for p in outputs)
        ):
            raise ValueError("restart failed")
        print(reason, "recovered three outputs")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp, open("batch.csv", "x") as out:
        stalled, reached, release = (
            threading.Event(),
            threading.Event(),
            threading.Event(),
        )
        root = Path(tmp)
        data = {}
        for ext in ["png", "mp4"]:
            path = root / ("source." + ext)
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
                    "1" if ext == "png" else "24",
                    path,
                ],
                check=True,
            )
            data[ext] = path.read_bytes()
        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Origin)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        base = f"http://127.0.0.1:{server.server_port}/"
        writer = csv.writer(out)
        writer.writerow(
            [
                "round",
                "tool",
                "files",
                "batch",
                "stage",
                "wall_s",
                "cpu_s",
                "maxrss_platform_units",
            ]
        )
        for r in [1, 2]:
            for tool, ext in [("gallery-dl", "png"), ("yt-dlp", "mp4")]:
                for count in [1, 3]:
                    for inspect in [True, False]:
                        for batch in [False] if count == 1 else [r == 1, r != 1]:
                            row = run(tool, ext, count, batch, inspect)
                            writer.writerow([r, *row])
                            out.flush()
        for reason in ["crash", "timeout"]:
            restart_check(reason)
        server.shutdown()
        server.server_close()
