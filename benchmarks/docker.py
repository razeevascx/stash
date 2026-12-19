import concurrent.futures
import csv
import hashlib
import json
import os
import subprocess as sp
import tempfile
import threading
import time
import urllib.request
from pathlib import Path
from statistics import median

clock = time.monotonic
images = {
    "Stash": "ghcr.io/razeevascx/stash@sha256:093a9ae9868c070a22b346837ca0f1e3d113f7066290056c5f6ceda274a98088",
    "MeTube": "ghcr.io/alexta69/metube@sha256:a1e9f7e68fe269eaacd4d6cead981dc2c740f8fe338e1064041a61bd80f65bf8",
}
names = [
    "sintel/trailer.mp4",
    "bunny/trailer.mp4",
    "video/movie_300.mp4",
    "bunny/movie.mp4",
]
sizes = [4372373, 11053871, 2757913, 249224577]
hashes = [
    "b670602fa00934ca27c4351bb0efe7ea7a07fae57284e44226025eeed7c51254",
    "b2ded9ae5a20fa36ca8cec49ef923bffb5e1a51d9e8c1f8336273d2fa9d35ff0",
    "80c548058688a577ce9ca501cf9807311b95cc526cc82d292ec7e138e42257de",
    "4deeba5c85bffc43af78857bb7bbfeb8dd09d34d11759e644a0f63815013fac1",
]
work = {"single": [0], "queue": [0, 1, 2], "large": [3]}


def cmd(*args):
    return sp.check_output(args, text=True).strip()


def docker(*a):
    return cmd("docker", *a)


def stats(p):
    return dict(s.split() for s in p.read_text().splitlines())


def run(i, test, app, engine, workers=4):
    backlog = test == "backlog"
    ids = [0] if test == "soak" else [0] * 8 if backlog else work[test]
    stash = app != "MeTube"
    aria = engine == "aria2c"
    port = "8080" if stash else "8081"
    row = {
        "pair": i,
        "test": test,
        "app": app,
        "engine": engine,
        "bytes": sum(sizes[j] for j in ids),
        "verified": 0,
    }
    with (
        tempfile.TemporaryDirectory(dir=drive) as folder,
        tempfile.TemporaryDirectory(dir=drive) as state,
    ):
        path = Path(folder)
        dest = "/data/media" if stash else "/downloads"
        sdest = "/data/state" if stash else "/downloads/.metube"
        opts = [
            "-v",
            folder + ":" + dest + ":Z",
            "-v",
            str(Path(state).resolve()) + ":" + sdest + ":Z",
            "-p",
            "127.0.0.1::" + port,
            "--memory=1450m",
        ]
        if stash:
            opts += [
                "--init",
                "--user",
                "1000:1000",
                "--read-only",
                "--cap-drop",
                "ALL",
                "--security-opt",
                "no-new-privileges:true",
                "--tmpfs",
                "/tmp:mode=1777",
                "-e",
                f"WORKERS={workers}",
            ]
        else:
            y = {"concurrent_fragment_downloads": 4}
            if aria:
                y.update(
                    external_downloader={
                        "http": "aria2c",
                        "https": "aria2c",
                        "default": "aria2c",
                    },
                    external_downloader_args={
                        "aria2c": [
                            "--no-conf=true",
                            "--no-netrc=true",
                            "--check-certificate=true",
                            "--follow-metalink=false",
                            "--follow-torrent=false",
                        ]
                    },
                )
            opts += [
                "-e",
                "YTDL_OPTIONS=" + json.dumps(y),
                "-e",
                "MAX_CONCURRENT_DOWNLOADS=4",
                "-e",
                "UID=1000",
                "-e",
                "GID=1000",
            ]
        if app == "Candidate":
            opts += [
                "--tmpfs",
                "/run/stash-gallery:exec,nosuid,nodev,uid=1000,gid=1000,mode=0700,size=512m",
            ]
        cid = docker(
            "create",
            "--pull",
            "never",
            "--label",
            "stash.benchmark=isolated",
            *opts,
            images[app],
        )
        stop = threading.Event()
        th = None
        try:
            start = clock()
            docker("start", cid)
            info = json.loads(docker("inspect", "--format", "{{json .State.Pid}}", cid))
            cg = Path("/sys/fs/cgroup") / Path(
                f"/proc/{info}/cgroup"
            ).read_text().strip().split("::")[1].lstrip("/")
            url = (
                "http://127.0.0.1:" + docker("port", cid, port + "/tcp").split(":")[-1]
            )
            for k in range(300):
                try:
                    with urllib.request.urlopen(url + "/", timeout=1) as res:
                        res.read(64)
                    break
                except OSError:
                    time.sleep(0.05)
            else:
                raise RuntimeError("startup")
            row["start_s"] = round(clock() - start, 3)
            time.sleep(1)

            def mem():
                m = stats(cg / "memory.stat")
                return int(m["anon"]) / 1048576, (
                    int((cg / "memory.current").read_text()) - int(m["inactive_file"])
                ) / 1048576

            row["idle_anon_MiB"], row["idle_working_MiB"] = (round(a, 2) for a in mem())

            def cpu():
                return int(stats(cg / "cpu.stat")["usage_usec"])

            if test == "soak":
                soak(url, path, Path(state), cg, mem)
                return row

            def prepare(index):
                j = ids[index]
                source = "https://media.w3.org/2010/05/" + names[j]
                if backlog:
                    source += f"?stash_batch={index}"
                body = (
                    {"URL": source, "Mode": "best", "Options": {"Downloader": engine}}
                    if stash
                    else {
                        "url": source,
                        "quality": "best",
                        "download_type": "video",
                        "format": "mp4",
                        "custom_name_prefix": str(j) + "-",
                    }
                )

                def post(endpoint):
                    request = urllib.request.Request(
                        url + endpoint,
                        json.dumps(body).encode(),
                        {"Content-Type": "application/json", "X-Stash": "1"},
                    )
                    with urllib.request.urlopen(request, timeout=45) as response:
                        return response.read()

                if test == "gallery":
                    body = {"URL": names[j], "Mode": "gallery"}
                    preview = json.loads(post("/api/inspect"))
                    body = {
                        "ID": preview["Playlist"],
                        "Mode": "gallery",
                        "Indices": [0],
                    }
                    return lambda: post("/api/playlist")
                if stash:
                    body["Inspection"] = json.loads(post("/api/inspect")).get(
                        "Inspection", ""
                    )
                return lambda: post("/api/add" if stash else "/add")

            if backlog:
                row["workers"] = workers
                before = clock()
                inspection_cpu = cpu()
                pending = [prepare(index) for index in range(len(ids))]
                row["inspect_s"] = round(clock() - before, 3)
                row["inspect_cpu_s"] = round((cpu() - inspection_cpu) / 1e6, 3)

            def submit(index):
                if backlog:
                    pending[index]()
                else:
                    prepare(index)()

            seen = set()
            samples = []
            peak = 0

            def collect():
                nonlocal peak
                while not stop.is_set():
                    n = 0
                    for pid in (cg / "cgroup.procs").read_text().split():
                        try:
                            if (
                                Path("/proc/" + pid + "/comm").read_text().strip()
                                == "aria2c"
                            ):
                                seen.add(pid)
                                n += 1
                        except (FileNotFoundError, ProcessLookupError):
                            pass
                    peak = max(peak, n)
                    samples.append(mem())
                    stop.wait(0.025)

            th = threading.Thread(target=collect, daemon=True)
            th.start()
            c0 = cpu()
            t = clock()
            with concurrent.futures.ThreadPoolExecutor(4) as pool:
                list(pool.map(submit, range(len(ids))))
            probes = []
            completions = []
            next_probe = t
            expected = sorted(sizes[j] for j in ids)
            while clock() - t < 90:
                if backlog and clock() >= next_probe:
                    probe = clock()
                    with urllib.request.urlopen(url + "/", timeout=5) as res:
                        res.read()
                    probes.append((clock() - probe) * 1000)
                    next_probe = clock() + 0.25
                files = [
                    p
                    for p in path.rglob("*.png" if test == "gallery" else "*.mp4")
                    if not any(a.startswith(".") for a in p.relative_to(path).parts)
                ]
                try:
                    actual = sorted(p.stat().st_size for p in files)
                    if backlog:
                        while len(completions) < actual.count(sizes[0]):
                            completions.append(round(clock() - t, 3))
                    if actual == expected:
                        break
                except FileNotFoundError:
                    pass
                time.sleep(0.025)
            else:
                raise RuntimeError("transfer timeout")
            row["time_s"] = round(clock() - t, 3)
            row["cpu_s"] = round((cpu() - c0) / 1e6, 3)
            if backlog:
                row.update(
                    ui_median_ms=round(median(probes), 2),
                    ui_max_ms=round(max(probes), 2),
                    finished_s=json.dumps(completions),
                )
            stop.set()
            th.join()
            row["peak_anon_MiB"], row["peak_working_MiB"] = [
                round(max(v), 2) for v in zip(*samples)
            ]
            row.update(aria_pids=len(seen), concurrent_aria=peak, samples=len(samples))
            for f in files:
                with f.open("rb") as inp:
                    if (
                        hashlib.file_digest(inp, "sha256").hexdigest()
                        != hashes[sizes.index(f.stat().st_size)]
                    ):
                        raise ValueError("checksum")
                row["verified"] += 1
            if bool(seen) != aria:
                row["error"] = "engine-mismatch"
        except (OSError, ValueError, RuntimeError, sp.SubprocessError, KeyError) as e:
            row["error"] = type(e).__name__
            stop.set()

        finally:
            stop.set()
            if th and th.is_alive():
                th.join()
            docker("rm", "-fv", cid)
    return row


def soak(url, media, state, cg, mem):
    def post(op, body):
        req = urllib.request.Request(
            url + "/api/" + op,
            json.dumps(body).encode(),
            {"Content-Type": "application/json", "X-Stash": "1"},
        )
        with urllib.request.urlopen(req, timeout=45) as res:
            return res.read()

    def status():
        with urllib.request.urlopen(url + "/events", timeout=5) as res:
            return json.loads(res.readline().removeprefix(b"data: "))["jobs"]

    def wait_for(expected):
        deadline = clock() + 40
        while clock() < deadline:
            jobs = status()
            if jobs and jobs[0]["Status"] == expected:
                return jobs[0]["ID"]
            time.sleep(0.25)
        raise RuntimeError("queue timeout")

    peak = [0, 0, 0]

    def sample():
        current = [*mem(), len((cg / "cgroup.procs").read_text().split())]
        peak[:] = map(max, peak, current)
        return current

    def measure(label):
        before = clock()
        queue = status()
        latency = round((clock() - before) * 1000, 2)
        staged = list((media / ".stash").glob("**/*"))
        disk = sum(f.stat().st_size for f in state.rglob("*") if f.is_file())
        writer.writerow(
            [
                label,
                *sample(),
                *peak,
                len(queue),
                len(staged),
                len(known),
                disk,
                latency,
            ]
        )
        out.flush()

    def finish():
        deadline = clock() + 60
        while clock() < deadline:
            sample()
            new = set(media.glob("*.mp4")) - known
            if new:
                if len(new) != 1:
                    raise ValueError("duplicate output")
                f = new.pop()
                with f.open("rb") as inp:
                    if hashlib.file_digest(inp, "sha256").hexdigest() != hashes[0]:
                        raise ValueError("checksum")
                known.add(f)
                return
            time.sleep(0.05)
        raise RuntimeError("job timeout")

    known = set()
    with open("soak.csv", "x") as out:
        writer = csv.writer(out)
        writer.writerow(
            [
                "checkpoint",
                "anon_MiB",
                "working_MiB",
                "processes",
                "peak_anon_MiB",
                "peak_working_MiB",
                "peak_processes",
                "queued",
                "staged",
                "files",
                "state_bytes",
                "events_ms",
            ]
        )
        measure("ready")
        body = {
            "URL": "https://media.w3.org/2010/05/" + names[0],
            "Mode": "best",
            "Options": {"Downloader": "native"},
            "Confirm": True,
        }
        body["Inspection"] = json.loads(post("inspect", body))["Inspection"]
        for n in range(1, 101):
            post("add", body)
            finish()
            if n % 10 == 0:
                time.sleep(1.1)
                measure(str(n))
        time.sleep(10)
        measure("idle")
        body["Options"]["Paused"] = True
        post("add", body)
        job = {"ID": wait_for("paused")}
        post("cancel", job)
        wait_for("cancelled")
        post("retry", {**job, "Confirm": True})
        finish()
        time.sleep(1.1)
        measure("retry")
        if len(known) != 101 or status() or list((media / ".stash").iterdir()):
            raise ValueError("cleanup")
    print("101 hashes verified", flush=True)


def summarize(path):
    with path.open() as f:
        rows = list(csv.DictReader(f))
    with open("summary.csv", "x") as out:
        writer = csv.writer(out)
        writer.writerow(
            [
                "test",
                "app",
                "engine",
                "metric",
                "successes",
                "failures",
                "min",
                "median",
                "max",
            ]
        )
        for test in work:
            for app, engine in configs:
                group = [
                    r
                    for r in rows
                    if (r["test"], r["app"], r["engine"]) == (test, app, engine)
                ]
                for key in columns[5:12]:
                    values = [float(r[key]) for r in group if not r["error"]]
                    stats = (
                        [min(values), median(values), max(values)]
                        if values
                        else [""] * 3
                    )
                    writer.writerow(
                        [
                            test,
                            app,
                            engine,
                            key,
                            len(values),
                            len(group) - len(values),
                            *stats,
                        ]
                    )


drive = Path.cwd()
configs = [
    ("Stash", "aria2c"),
    ("MeTube", "native"),
    ("Stash", "native"),
    ("MeTube", "aria2c"),
]
columns = [
    "pair",
    "test",
    "app",
    "engine",
    "bytes",
    "start_s",
    "idle_anon_MiB",
    "idle_working_MiB",
    "time_s",
    "cpu_s",
    "peak_anon_MiB",
    "peak_working_MiB",
    "aria_pids",
    "concurrent_aria",
    "samples",
    "verified",
    "error",
]
if __name__ == "__main__":
    import sys

    if len(sys.argv) == 3 and sys.argv[1] == "--candidate" and os.getuid() == 1000:
        import re

        if not re.fullmatch("sha256:[a-f0-9]{64}", sys.argv[2]):
            sys.exit("Expected a local image ID")
        images["Candidate"] = sys.argv[2]
        work["gallery"] = [len(names)]
        names.append(
            "https://www.w3.org/assets/logos/w3c-2025-transitional/w3c-72x48.png"
        )
        sizes.append(1848)
        hashes.append(
            "590608bf256237f22d84bbab2a0a1afc0d4f20db6350bbac2c6841f1f3e13b01"
        )
        with open("candidate.csv", "x") as out:
            writer = csv.DictWriter(out, fieldnames=columns)
            writer.writeheader()
            for idx, test in enumerate(["gallery", "single", "queue", "large"]):
                for e, engine in enumerate(
                    ["gallery-dl"] if test == "gallery" else ["native", "aria2c"]
                ):
                    for app in (
                        ["Candidate", "Stash"]
                        if (idx + e) % 2 == 0
                        else ["Stash", "Candidate"]
                    ):
                        row = run(1, test, app, engine)
                        writer.writerow(row)
                        out.flush()
                        print(
                            test,
                            engine,
                            app,
                            row.get("time_s"),
                            row.get("error", "ok"),
                            flush=True,
                        )
        sys.exit()
    if sys.argv[1:] == ["--soak"] and os.getuid() == 1000:
        if Path("soak.csv").exists():
            sys.exit("Use a fresh directory")
        result = run(1, "soak", "Stash", "native", 2)
        if result.get("error"):
            sys.exit(result["error"])
        sys.exit()
    if sys.argv[1:] == ["--workers"] and os.getuid() == 1000:
        with open("workers.csv", "x") as out:
            writer = csv.DictWriter(
                out,
                fieldnames=columns
                + [
                    "workers",
                    "inspect_s",
                    "inspect_cpu_s",
                    "ui_median_ms",
                    "ui_max_ms",
                    "finished_s",
                ],
            )
            writer.writeheader()
            for count in (2, 4, 1, 8):
                row = run(1, "backlog", "Stash", "native", count)
                writer.writerow(row)
                out.flush()
                print(count, row.get("time_s"), row.get("error", "ok"), flush=True)
                if row.get("error"):
                    sys.exit(2)
        sys.exit()
    if sys.argv[1:] == ["--summary"]:
        summarize(Path("trials.csv"))
        sys.exit()
    if sys.argv[1:] != ["--run"] or os.getuid() != 1000:
        raise SystemExit("Use --run as UID 1000 in a fresh directory")
    if any(Path(x).exists() for x in ["trials.csv", "summary.csv", "versions.txt"]):
        raise SystemExit("Use an empty output directory")
    with open("versions.txt", "x") as v:
        print("Docker", docker("version", "--format", "{{.Server.Version}}"), file=v)
        for app, image in images.items():
            print(
                app,
                image,
                docker("image", "inspect", "--format", "{{.Id}}", image),
                file=v,
            )
            for tool in ["yt-dlp", "aria2c", "ffmpeg"]:
                flag = "-version" if tool == "ffmpeg" else "--version"
                print(
                    tool,
                    docker(
                        "run",
                        "--rm",
                        "--pull",
                        "never",
                        "--network",
                        "none",
                        "--entrypoint",
                        tool,
                        image,
                        flag,
                    ).splitlines()[0],
                    file=v,
                )
    try:
        with open("trials.csv", "x") as out:
            w = csv.DictWriter(out, fieldnames=columns)
            w.writeheader()
            for i in range(4):
                for idx, test in enumerate(work):
                    for offset in [0, 1, 3, 2]:
                        app, engine = configs[(i + offset + idx) % 4]

                        r = run(i + 1, test, app, engine)
                        w.writerow(r)
                        out.flush()
                        print(
                            i + 1,
                            test,
                            app,
                            engine,
                            r.get("time_s"),
                            r.get("aria_pids"),
                            r.get("error", "ok"),
                            flush=True,
                        )

        print("finished", flush=True)
    finally:
        summarize(Path("trials.csv"))
