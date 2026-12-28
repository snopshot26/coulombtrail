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
MEAN_TOL_UA = 1e-8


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
            if keysight:
                # The pinned headers identify the channel and period, but
                # seconds and amperes are assumptions made by this audit.
                if (
                    next(records) != ["14585A Exported Waveform"]
                    or next(records) != ["Sampling Period:2.048E-05"]
                    or not next(records)[0].startswith("Date:")
                    or next(records)
                    != ["Time", "File1 Instrument A Channel 2 Current Avg"]
                ):
                    raise ValueError(f"Unexpected waveform header in {path.name}")
            elif next(records) != ["Timestamp(ms)", "Current(uA)"]:
                raise ValueError(f"Unexpected columns or units in {path.name}")
            previous = None
            for t, value in records:
                seconds = float(t) if keysight else float(t) * 1e-3
                if not math.isclose(seconds, count * dt, abs_tol=1e-12, rel_tol=0):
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
    checked = {}
    with (
        (args.output / "audit.csv").open("x", newline="") as f,
        (args.output / "quality.csv").open("x", newline="", encoding="utf-8") as q,
    ):
        writer = csv.writer(f, lineterminator="\n")
        quality = csv.writer(q, lineterminator="\n")
        quality.writerow(
            ["before", "after", "status", "delta_ua", "scope", "reason", "code"]
        )
        writer.writerow(
            ["file", "samples", "duration_s", "reference_ua", "cli_ua", "status"]
        )
        for a, b in ((0, 1), (2, 2), (3, 4), (6, 5)):
            _, report, digest = run(args.binary, args.cache, a, b)
            for key, index in (("before", a), ("after", b)):
                path = args.cache / f"{index}.csv"
                first = index not in checked
                if first:
                    checked[index] = reference(path, index < 3)
                n, duration, mean = checked[index]
                trace = report[key]
                if (
                    trace["name"] != path.name
                    or trace["samples"] != n
                    or not math.isclose(
                        trace["duration_s"], duration, abs_tol=1e-10, rel_tol=0
                    )
                    or not math.isclose(
                        trace["interval_us"],
                        duration * 1e6 / (n - 1),
                        abs_tol=1e-6,
                        rel_tol=0,
                    )
                    or not math.isclose(
                        trace["mean_ua"], mean, abs_tol=MEAN_TOL_UA, rel_tol=0
                    )
                ):
                    raise ValueError(f"Reference mismatch for {key} {path.name}")
                if not first:
                    continue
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
            delta = report["delta_ua"]
            if a == b and delta != 0:
                raise ValueError("Nonzero self-comparison")
            if not math.isclose(
                delta, checked[b][2] - checked[a][2], abs_tol=MEAN_TOL_UA, rel_tol=0
            ):
                raise ValueError(f"Delta mismatch for {a} vs {b}")
            for warning, detail in zip(
                report["warnings"], report.get("warning_details", []), strict=True
            ):
                scope = detail["scope"]
                if (
                    scope not in ("before", "after", "pair")
                    or not detail["code"]
                    or not detail["action"]
                ):
                    raise ValueError("Missing warning scope, code or action")
                # Only the display column depends on the original wording.
                reason = warning.removeprefix(scope.title() + ": ")
                quality.writerow(
                    [
                        f"{a}.csv",
                        f"{b}.csv",
                        report["status"],
                        delta,
                        scope,
                        reason,
                        detail["code"],
                    ]
                )
        if sum(rows for rows, _, _ in checked.values()) != 23_275_976:
            raise ValueError("Unexpected unique sample count")
    # Older CLIs omit the extra diagnostics. Compare all original fields,
    # including warning text and order, and still verify both raw byte streams.
    report.pop("warning_details")
    return digest, report  # 6 vs 5


def timings(args, expected):
    current_digest, shared = expected
    with (HERE / "times.csv").open(encoding="utf-8") as previous:
        baseline_digests = {
            row["json_sha256"]
            for row in csv.DictReader(previous)
            if row["engine"] == "v0.7.0"
        }
    if len(baseline_digests) != 1:
        raise ValueError("Expected one pinned v0.7.0 JSON digest")
    binaries = [
        ("v0.7.0", args.baseline, baseline_digests.pop()),
        ("current", args.binary, current_digest),
    ]
    with (args.output / "times.csv").open("x", newline="") as f:
        writer = csv.writer(f, lineterminator="\n")
        writer.writerow(["pair", "engine", "wall_s", "json_sha256"])
        for pair in range(7):  # discard one warm-up of each executable
            for label, binary, expected_digest in (
                binaries[::-1] if pair % 2 else binaries
            ):
                elapsed, report, digest = run(binary, args.cache, 6, 5)
                if label == "current":
                    report.pop("warning_details")
                if digest != expected_digest or report != shared:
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
