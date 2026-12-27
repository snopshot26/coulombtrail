"""Inject known timing windows into two pinned current traces. Python 3.11+."""
import argparse
import hashlib
import json
import math
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

from check_ppk2 import CASES

RATE = 100_000
# 25 ms high every second starting 100 ms in. Keep both edges in the file.
OFFSET, WIDTH = RATE // 10, RATE // 40


def mark(path, output, rows, digest):
    with path.open("rb") as src:
        if hashlib.file_digest(src, "sha256").hexdigest() != digest:
            raise ValueError(f"Unexpected source: {path}")
    count = (rows - 1 - OFFSET - WIDTH) // RATE + 1
    active_na = rest_na = 0
    windows = [0] * count
    with path.open("rb") as src, output.open("xb") as dst:
        dst.write(src.readline().rstrip() + b",D0\n")
        for index, line in enumerate(src):
            raw = line.rstrip()
            high = (index - OFFSET) % RATE < WIDTH and index < count * RATE
            dst.write(raw + (b",1\n" if high else b",0\n"))
            if index == rows - 1:
                continue
            # Both exports use exactly three fractional digits in microamps.
            current = raw.partition(b",")[2]
            if len(current.partition(b".")[2]) != 3:
                raise ValueError(f"Expected nA precision at row {index}")
            na = int(current.replace(b".", b""))
            if high:
                active_na += na
                windows[index // RATE] += na
            else:
                rest_na += na
    charge = active_na / (RATE * 1000)
    start = windows.index(max(windows)) + OFFSET / RATE
    return dict(complete_count=count, incomplete_count=0,
                max_operation=dict(start_s=start, end_s=start + WIDTH / RATE,
                                   charge_uc=max(windows) / (RATE * 1000)),
                active_charge_uc=charge, rest_charge_uc=rest_na / (RATE * 1000),
                active_duration_s=count * WIDTH / RATE,
                rest_duration_s=(rows - 1 - count * WIDTH) / RATE,
                mean_duration_s=WIDTH / RATE, mean_charge_uc=charge / count)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("traces", type=Path, nargs=2)
    args = parser.parse_args()
    with TemporaryDirectory() as tmp:
        paths, expected = [], {}
        for src, (key, rows, digest) in zip(args.traces, CASES):
            out = Path(tmp) / (key + ".csv")
            expected[key] = mark(src, out, rows, digest)
            paths.append(out)
        result = subprocess.run(
            [args.binary.resolve(), "compare", "-marker", "D0", "-json", "-", *paths],
            capture_output=True, text=True, check=False,
        )
    if result.returncode != 3:
        raise RuntimeError(f"Expected review (3), got {result.returncode}: {result.stderr}")
    report = json.loads(result.stdout)
    marker = report["marker"]
    if report["status"] != "review" or marker["column"] != "D0":
        raise ValueError("Unexpected verdict or marker")
    for side, values in expected.items():
        for field, reference in values.pop("max_operation").items():
            value = marker[side]["max_operation"][field]
            if not math.isclose(value, reference, abs_tol=1e-8, rel_tol=0):
                raise ValueError(f"{side}.max_operation.{field}: {value} vs {reference}")
        for field, reference in values.items():
            value = marker[side][field]
            if not math.isclose(value, reference, abs_tol=1e-8, rel_tol=0):
                raise ValueError(f"{side}.{field}: {value} vs {reference}")
        print(f"{side}: {values['complete_count']} windows, {values['mean_charge_uc']:.8f} µC/window")
    delta = expected["after"]["mean_charge_uc"] - expected["before"]["mean_charge_uc"]
    if not math.isclose(marker["delta_mean_charge_uc"], delta, abs_tol=1e-8, rel_tol=0):
        raise ValueError("Unexpected charge delta")


if __name__ == "__main__":
    main()
