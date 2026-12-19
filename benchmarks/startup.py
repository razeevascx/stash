"""Measure installed launcher cost in disposable, offline Linux containers."""

import csv
import re
import subprocess as sp
import sys
import time
from pathlib import Path

from docker import docker, images, stats


def trial(candidate, tool, count):
    launcher = "/opt/stash/guard" if candidate else "/opt/stash/media-tool"
    image = sys.argv[1] if candidate else images["Stash"]
    cid = docker(
        "create",
        "--pull",
        "never",
        "--network",
        "none",
        "--user",
        "1000:1000",
        "--read-only",
        "--cap-drop",
        "ALL",
        "--security-opt",
        "no-new-privileges:true",
        "--tmpfs",
        "/tmp:mode=1777,noexec",
        "--tmpfs",
        "/run/stash-gallery:exec,nosuid,nodev,uid=1000,gid=1000,mode=0700,size=512m",
        "--entrypoint",
        "sleep",
        image,
        "180",
    )
    try:
        docker("start", cid)
        pid = docker("inspect", "--format", "{{.State.Pid}}", cid)
        cg = Path("/sys/fs/cgroup") / Path(
            "/proc", pid, "cgroup"
        ).read_text().strip().split("::")[1].lstrip("/")

        def cpu():
            return int(stats(cg / "cpu.stat")["usage_usec"])

        before = cpu()
        start = time.monotonic()
        children = [
            sp.Popen(
                ["docker", "exec", cid, launcher, tool, "--version"],
                stdout=sp.PIPE,
                text=True,
            )
            for _ in range(count)
        ]
        anon = tmp = 0
        while any(c.poll() is None for c in children):
            if time.monotonic() - start > 30:
                raise TimeoutError("command timeout")
            m = stats(cg / "memory.stat")
            anon = max(anon, int(m["anon"]))
            tmp = max(tmp, int(m["shmem"]))
            time.sleep(0.02)
        elapsed = time.monotonic() - start
        cost = (cpu() - before) / 1e6
        for c in children:
            if c.returncode or c.communicate()[0].strip() != versions[tool]:
                raise ValueError("version mismatch")
        remaining = int(stats(cg / "memory.stat")["shmem"])
        return [
            "guard" if candidate else "bridge",
            tool,
            count,
            round(elapsed, 4),
            cost,
            anon,
            tmp,
            remaining,
        ]
    finally:
        docker("rm", "-fv", cid)


versions = {"yt-dlp": "2026.12.12", "gallery-dl": "1.32.22"}
if __name__ == "__main__":
    if len(sys.argv) != 2 or not re.fullmatch("sha256:[a-f0-9]{64}", sys.argv[1]):
        sys.exit("Supply the local candidate image ID")
    with open("startup.csv", "x") as out:
        writer = csv.writer(out)
        writer.writerow(
            [
                "round",
                "app",
                "tool",
                "parallel",
                "elapsed_s",
                "cpu_s",
                "anon_bytes",
                "shmem_bytes",
                "remaining_shmem",
            ]
        )
        for r in range(1, 4):
            for tool in versions:
                for count in [1, 3]:
                    for candidate in [r % 2 == 1, r % 2 == 0]:
                        row = trial(candidate, tool, count)
                        writer.writerow([r, *row])
                        out.flush()
