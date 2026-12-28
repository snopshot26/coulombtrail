"""Reproduce the field audit and optional paired CLI timing. Python 3.11+."""

import argparse
import csv
import hashlib
import json
import math
from pathlib import Path
import shutil
import statistics
import subprocess
import time
import urllib.parse
import urllib.request

HERE = Path(__file__).resolve().parent
ROOT = "https://raw.githubusercontent.com/xaver-zak/openthread-sleepy-device-power-consumption/a3daa2934e9096a821c4158ce92ae907c8236561/"


def verify(cache, fetch):
    with (HERE / "captures.csv").open(encoding="utf-8") as f:
        for row in csv.DictReader(f):
            path = cache / row["file"]
            if fetch and not path.exists():
                cache.mkdir(parents=True, exist_ok=True)
                tmp = path.with_suffix(".part")
                with urllib.request.urlopen(
                    ROOT + urllib.parse.quote(row["path"]), timeout=120
                ) as source:
                    with tmp.open("wb") as target:
                        shutil.copyfileobj(source, target)
                with tmp.open("rb") as source:
                    if (
                        hashlib.file_digest(source, "sha256").hexdigest()
                        != row["sha256"]
                    ):
                        raise ValueError(f"Download mismatch for {path.name}")
                tmp.replace(path)
            with path.open("rb") as source:
                if hashlib.file_digest(source, "sha256").hexdigest() != row["sha256"]:
                    raise ValueError(f"Checksum mismatch for {path.name}")


def reference(path, keysight):
    # All seven captures have a uniform clock. Each current applies up
    # to the following sample. The last value has no measured duration.
    dt = 20.48e-6 if keysight else 1e-5
    count = 0

    def complete_intervals():
        nonlocal count
        with path.open(newline="", encoding="utf-8") as f:
            records = csv.reader(f)
            for _ in range(4 if keysight else 1):
                next(records)
            previous = None
            for t, value in records:
                seconds = float(t) if keysight else float(t) * 1e-3
                if abs(seconds - count * dt) > 1e-12:
                    raise ValueError(f"Unexpected time at {path.name} row {count}")
                if previous is not None:
                    yield previous
                previous = float(value) * (1e6 if keysight else 1)
                count += 1

    mean = statistics.fmean(complete_intervals())
    return count, (count - 1) * dt, mean


def run(binary, cache, a, b):
    command = [binary.resolve(), "compare", "-json", "-"]
    if a < 3:
        command.append("-keysight")
    command.extend([f"{a}.csv", f"{b}.csv"])
    start = time.perf_counter_ns()
    result = subprocess.run(command, cwd=cache, capture_output=True)
    seconds = (time.perf_counter_ns() - start) / 1e9
    if result.returncode != 3:
        raise RuntimeError(
            f"Expected review (3), got {result.returncode}. {result.stderr[:500]}"
        )
    report = json.loads(result.stdout)
    if (
        report["status"] != "review"
        or not report["warnings"]
        or report.get("keysight", False) != (a < 3)
    ):
        raise ValueError("Unexpected verdict or units")
    return seconds, report, hashlib.sha256(result.stdout).hexdigest()


def audit(args):
    checked = set()
    with (args.output / "audit.csv").open("x", newline="") as f:
        writer = csv.writer(f, lineterminator="\n")
        writer.writerow(
            ["file", "samples", "duration_s", "reference_ua", "cli_ua", "status"]
        )
        for a, b in ((0, 1), (2, 2), (3, 4), (6, 5)):
            _, report, digest = run(args.binary, args.cache, a, b)
            for key, index in (("before", a), ("after", b)):
                if index in checked:
                    if report["delta_ua"] != 0:
                        raise ValueError("Nonzero self-comparison")
                    continue
                path = args.cache / f"{index}.csv"
                n, duration, mean = reference(path, a < 3)
                trace = report[key]
                if (
                    trace["samples"] != n
                    or abs(trace["duration_s"] - duration) > 1e-10
                    or not math.isclose(trace["mean_ua"], mean, abs_tol=1e-8, rel_tol=0)
                ):
                    raise ValueError(f"Reference mismatch for {path.name}")
                writer.writerow(
                    [
                        path.name,
                        n,
                        round(duration, 10),
                        mean,
                        trace["mean_ua"],
                        report["status"],
                    ]
                )
                f.flush()
                checked.add(index)
    return digest  # 6 vs 5


def timings(args, expected):
    binaries = [("v0.7.0", args.baseline), ("current", args.binary)]
    with (args.output / "times.csv").open("x", newline="") as f:
        writer = csv.writer(f, lineterminator="\n")
        writer.writerow(["pair", "engine", "wall_s", "json_sha256"])
        for pair in range(7):  # discard one warm-up of each executable
            for label, binary in binaries[::-1] if pair % 2 else binaries:
                elapsed, _, digest = run(binary, args.cache, 6, 5)
                if digest != expected:
                    raise ValueError("Comparison output changed")
                if pair:
                    writer.writerow([pair, label, elapsed, digest])
                    f.flush()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("cache", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--fetch", action="store_true")
    parser.add_argument("--baseline", type=Path)
    args = parser.parse_args()
    verify(args.cache, args.fetch)
    args.output.mkdir(parents=True)
    expected = audit(args)
    if args.baseline:
        timings(args, expected)
