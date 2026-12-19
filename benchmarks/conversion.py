"""Separate FFmpeg child costs from inspection and network transfer."""

import concurrent.futures
import csv
import json
import os
import resource
import subprocess as sp
import tempfile
import time
from pathlib import Path

presets = {
    "audio": ("m4a", ["-vn", "-c:a", "copy"], ["aac"]),
    "mp3": ("mp3", ["-vn", "-c:a", "libmp3lame", "-b:a", "192k"], ["mp3"]),
    "mkv": ("mkv", ["-c", "copy"], ["h264", "aac"]),
}


def command(mode):
    ext, opts, _ = presets[mode]
    return [
        "ffmpeg",
        "-nostdin",
        "-loglevel",
        "error",
        "-y",
        "-i",
        source,
        *opts,
        "-metadata",
        "title=Fixture",
        root / ("clip." + ext),
    ]


def convert(mode):
    cmd = command(mode)
    start = time.monotonic()
    proc = sp.Popen(cmd)
    _, status, u = os.wait4(proc.pid, 0)
    proc.returncode = os.waitstatus_to_exitcode(status)
    if proc.returncode:
        raise ValueError("conversion failed")
    return [
        mode,
        time.monotonic() - start,
        u.ru_utime + u.ru_stime,
        u.ru_maxrss,
        cmd[-1].stat().st_size,
    ]


def verify(mode):
    path = command(mode)[-1]
    probe = json.loads(
        sp.check_output(
            [
                "ffprobe",
                "-v",
                "error",
                "-show_format",
                "-show_streams",
                "-of",
                "json",
                path,
            ]
        )
    )
    fmt = probe["format"]
    expected = {"audio": "m4a", "mp3": "mp3", "mkv": "matroska"}[mode]
    if (
        expected not in fmt["format_name"].split(",")
        or fmt["tags"]["title"] != "Fixture"
        or abs(float(fmt["duration"]) - 10) > 0.2
        or [s["codec_name"] for s in probe["streams"]] != presets[mode][2]
    ):
        raise ValueError("invalid output")
    sp.run(
        ["ffmpeg", "-nostdin", "-v", "error", "-xerror", "-i", path, "-f", "null", "-"],
        check=True,
    )
    path.unlink()


def limit():
    resource.setrlimit(resource.RLIMIT_FSIZE, (65536, 65536))


with tempfile.TemporaryDirectory() as directory, open("conversion.csv", "x") as out:
    root = Path(directory)
    source = root / "source.mp4"
    sp.run(
        [
            "ffmpeg",
            "-nostdin",
            "-loglevel",
            "error",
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
            source,
        ],
        check=True,
    )
    writer = csv.writer(out)
    writer.writerow(
        [
            "round",
            "jobs",
            "mode",
            "elapsed_s",
            "cpu_s",
            "maxrss_platform_units",
            "output_bytes",
        ]
    )
    for r in range(1, 4):
        for jobs in [1, 3]:
            with concurrent.futures.ThreadPoolExecutor(jobs) as pool:
                results = list(pool.map(convert, presets))
            for result in results:
                verify(result[0])
                writer.writerow([r, jobs, *result])
    cmd = command("mp3")
    proc = sp.Popen([*cmd[:5], "-re", *cmd[5:]])
    time.sleep(0.3)
    if proc.poll() is not None:
        raise ValueError("conversion exited early")
    proc.terminate()
    if proc.wait(timeout=5) == 0:
        raise ValueError("cancellation returned success")
    cmd[-1].unlink(missing_ok=True)
    if sp.run(cmd, check=False, preexec_fn=limit, stderr=sp.DEVNULL).returncode == 0:
        raise ValueError("file size limit ignored")
    print("cancel and output limit checks passed")
