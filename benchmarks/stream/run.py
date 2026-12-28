"""Run the Linux stream probe from the repository root in separate processes."""

import argparse
import csv
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import time


def sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def table(name):
    with (Path("benchmarks") / name).open() as f:
        return {row["file"]: row for row in csv.DictReader(f)}


def build(out):
    overlay = out / "overlay.json"
    overlay.write_text(
        json.dumps(
            {
                "Replace": {
                    "cmd/coulombtrail/stream_probe_test.go": "benchmarks/stream/probe_test.go"
                }
            }
        )
    )
    flags = ["-trimpath", "-buildvcs=false"]
    subprocess.run(
        ["go", "build", *flags, "-o", out / "ct", "./cmd/coulombtrail"], check=True
    )
    subprocess.run(
        [
            "go",
            "test",
            "-c",
            *flags,
            "-overlay",
            overlay,
            "-tags",
            "streambench",
            "-o",
            out / "probe",
            "./cmd/coulombtrail",
        ],
        check=True,
    )


def require(test, message):
    if not test:
        raise RuntimeError(message)


def verify(data, cli):
    total = 0
    captures = table("captures.csv")
    require(set(captures) == {f"{i}.csv" for i in range(7)}, "wrong capture set")
    for name, row in captures.items():
        src = data / name
        size = src.stat().st_size
        total += size
        digest = sha(src)
        print(name, size, digest)
        require(digest == row["sha256"], "capture mismatch")
        if row["format"] == "14585A":
            p = subprocess.run(
                [cli, "compare", "-json", "-", name, name],
                cwd=data,
                capture_output=True,
            )
            print("without opt-in", name, p.returncode, p.stderr.decode().strip())
            require(
                p.returncode == 2 and not p.stdout and b"line 1" in p.stderr,
                "expected refusal",
            )
    require(total == 523608983, "wrong total size")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("data", type=Path)
    parser.add_argument("out", type=Path)
    parser.add_argument(
        "--full",
        action="store_true",
        help="include real comparisons and 10M/100M synthetic rows",
    )
    args = parser.parse_args()
    out = args.out.resolve()
    out.mkdir()
    build(out)
    print(
        platform.release(),
        platform.machine(),
        os.sched_getaffinity(0),
        os.getenv("GOMAXPROCS"),
    )
    print(
        subprocess.check_output(["go", "version"], text=True).strip(),
        platform.python_version(),
    )
    print("SHA256", sha(out / "ct"), sha(out / "probe"))
    if args.full:
        verify(args.data, out / "ct")

    def run(stage, trial, **config):
        free = shutil.disk_usage(out).free
        require(free > 16 * 1024 * 1024, "less than 16 MiB free")
        start = time.perf_counter_ns()
        p = subprocess.run(
            [out / "probe", "-test.run", "^TestStreamProbe$"],
            env={**os.environ, "STREAM_CONFIG": json.dumps(config)},
            cwd=args.data if stage == "field" else None,
            capture_output=True,
            text=True,
        )
        ns = time.perf_counter_ns() - start
        require(
            p.returncode == 0,
            f"{stage} {trial} {config}: {p.returncode} {p.stdout} {p.stderr}",
        )
        m = json.loads(p.stdout.splitlines()[0])
        m.update(
            stage=stage,
            trial=trial,
            config=config,
            command_ns=ns,
            exit=p.returncode,
            free_bytes=free,
        )
        if stage != "cancel":
            m["samples_s"] = round(sum(m["Rows"]) * 1e9 / ns, 2)
        with (out / "runs.jsonl").open("a") as log:
            print(json.dumps(m), file=log)
        print(stage, trial, config, ns / 1e9, m["PeakRSSKiB"], m["Status"], flush=True)
        require(
            m["PeakRSSKiB"] < 128 * 1024 or stage == "field",
            "synthetic RSS limit exceeded",
        )
        return m

    if args.full:
        audit = table("audit.csv")
        for trial, (a, b) in enumerate(["01", "22", "34", "65"], 1):
            names = [a + ".csv", b + ".csv"]
            keysight = a in "02"
            m = run("field", trial, Left=names[0], Right=names[1], Keysight=keysight)
            require(m["Status"] == "review", "expected review")
            means = []
            for i, name in enumerate(names):
                ref = audit[name]
                means.append(float(ref["reference_ua"]))
                require(
                    m["Rows"][i] == int(ref["samples"])
                    and abs(m["MeanUA"][i] - means[i]) <= 1e-8
                    and abs(m["DurationS"][i] - float(ref["duration_s"])) <= 1e-10
                    and abs(m["IntervalUS"][i] - (20.48 if keysight else 10)) <= 1e-6,
                    "reference mismatch",
                )
            require(
                abs(m["DeltaUA"] - (means[1] - means[0])) <= 1e-8
                and (a != b or m["DeltaUA"] == 0),
                "delta mismatch",
            )

    for n in [100000, 10000000, 100000000] if args.full else [100000]:
        expected = None
        for trial, journal in enumerate(
            [False, True] if n == 100000 else [False, True, True, False], 1
        ):
            m = run("warm" if n == 100000 else "scale", trial, Rows=n, Journal=journal)
            expected = expected or m["ReportSHA256"]
            require(
                m["ReportSHA256"] == expected and bool(m["CSVBytes"]) == journal,
                "mode mismatch",
            )
    for target in (1, 2):
        for journal in (False, True):
            for trial in range(1, 4):
                run("cancel", trial, Rows=100000, Journal=journal, CancelPass=target)


if __name__ == "__main__":
    main()
