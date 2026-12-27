"""Independent reference check for the two pinned nRF5340DK recordings."""
import argparse
import csv
import hashlib
import json
import math
from pathlib import Path
import statistics
import subprocess

CASES = (
    ("before", 4209088, "7655336519768e85693056861f44b72ca582978ca43a3d21acf3efc704d947a4"),
    ("after", 3749984, "a0eba78e03a22e28ed11dc0f0e9c1a8946271349b7f9e2f3bec88d473aba2048"),
)


def readings(path):
    # A uniform clock permits an arithmetic mean over all complete intervals.
    with path.open(newline="", encoding="utf8") as src:
        records = csv.reader(src)
        if next(records) != ["Timestamp(ms)", "Current(uA)"]:
            raise ValueError("Unexpected columns")
        last = None
        for index, (timestamp, current) in enumerate(records):
            if abs(float(timestamp) * 100 - index) >= 1e-6:
                raise ValueError(f"Unexpected sample time at index {index}")
            if last is not None:
                yield last
            last = float(current)


def check():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("traces", type=Path, nargs=2)
    args = parser.parse_args()
    for path, (_, _, expected) in zip(args.traces, CASES):
        with path.open("rb") as handle:
            digest = hashlib.file_digest(handle, "sha256").hexdigest()
        if digest != expected:
            raise ValueError(f"Incorrect capture or file order: {path.name}")
    process = subprocess.run(
        [str(args.binary.resolve()), "compare", "-json", "-", *args.traces],
        capture_output=True, text=True, check=False,
    )
    if process.returncode != 3:
        raise RuntimeError(f"Expected review (3), got {process.returncode}: {process.stderr}")
    report = json.loads(process.stdout)
    if report["status"] != "review" or not report["warnings"]:
        raise ValueError("Expected explicit quality warnings")
    means = []
    for path, (key, rows, _) in zip(args.traces, CASES):
        mean = statistics.fmean(readings(path))
        trace = report[key]
        if trace["samples"] != rows or abs(mean - trace["mean_ua"]) > 1e-8:
            raise ValueError(f"Reference mismatch for {key}")
        print(f"{key}: {rows:,} samples, {mean:.6f} µA")
        means.append(mean)
    delta = means[1] - means[0]
    if not math.isclose(report["delta_ua"], delta, abs_tol=1e-8, rel_tol=0):
        raise ValueError("Delta does not match independent means")
    print(f"Delta {delta:+.6f} µA, review required")


if __name__ == "__main__":
    check()
