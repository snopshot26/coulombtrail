"""Check the optional operation CSV against the independent interval reference."""

import argparse
import csv
from fractions import Fraction
import json
from math import fsum
from pathlib import Path
import subprocess
import tempfile

from reference import calculate, matches, signals


COLUMNS = "side,index,start_s,end_s,duration_s,charge_uc,complete,clipped_start,clipped_end".split(
    ","
)


def check_side(side, journal, samples):
    events = calculate(samples)["events"]
    for i, (start, end, charge, complete) in enumerate(events, 1):
        row = next(journal)
        flags = [complete, start == 0, i == len(events) and samples[-1][2] == "1"]
        if (
            row[:2] != [side, str(i)]
            or row[6:] != [str(b).lower() for b in flags]
            or not all(
                matches(float(value), exact)
                for value, exact in zip(
                    row[2:6], (start, end, end - start, charge), strict=True
                )
            )
        ):
            raise ValueError(f"{side} event {i}: {row}")


def check_current_change(report, before, after):
    """Rebuild the split from exact GPIO intervals and two change orders."""
    marker = report["marker"]
    change = marker["current_change"]
    means = []
    for side, samples in (("before", before), ("after", after)):
        ref = calculate(samples)
        seconds = (Fraction(samples[-1][0]) - Fraction(samples[0][0])) / 1000
        full = sum(q for _, _, q, complete in ref["events"] if complete)
        clipped = ref["active_charge_uc"] - full
        low = ref["rest_charge_uc"]
        stats = marker[side]
        rate = ref["complete_count"] / seconds
        if not all(
            (
                matches(stats["complete_charge_uc"], full),
                matches(stats["incomplete_charge_uc"], clipped),
                matches(stats["rest_charge_uc"], low),
                matches(report[side]["mean_ua"], (full + clipped + low) / seconds),
                matches(change[side + "_rate_hz"], rate),
            )
        ):
            raise ValueError(f"{side}: charge partition or rate")
        means.append(
            (
                full / seconds,
                clipped / seconds,
                low / seconds,
                rate,
                ref["mean_charge_uc"],
            )
        )
    (c0, i0, l0, f0, q0), (c1, i1, l1, f1, q1) = means
    rate = cost = None
    if q0 is not None and q1 is not None:
        rate = ((f1 * q0 - c0) + (c1 - f0 * q1)) / 2
        cost = ((f0 * q1 - c0) + (c1 - f1 * q0)) / 2
    for key, expected in (
        ("complete_ua", c1 - c0),
        ("incomplete_ua", i1 - i0),
        ("rest_ua", l1 - l0),
        ("rate_ua", rate),
        ("charge_ua", cost),
    ):
        if not matches(change[key], expected):
            raise ValueError(f"{key}: {change[key]} vs {expected}")
    total = change["complete_ua"] + change["incomplete_ua"] + change["rest_ua"]
    if not matches(total, report["delta_ua"]):
        raise ValueError("marker contributions disagree with whole recording")


def reconstruct(side, rows, stats):
    complete = [r for r in rows if r[6] == "true"]
    count = len(complete)
    peak = max(complete, key=lambda r: float(r[5]), default=None)
    maximum = (
        {
            key: float(peak[COLUMNS.index(key)])
            for key in ("start_s", "end_s", "charge_uc")
        }
        if peak
        else None
    )
    if (
        stats["complete_count"] != count
        or stats["incomplete_count"] != len(rows) - count
        or stats["max_operation"] != maximum
        or not matches(stats["active_charge_uc"], fsum(float(r[5]) for r in rows))
        or not matches(
            stats["mean_charge_uc"],
            fsum(float(r[5]) for r in complete) / count if count else None,
        )
        or not matches(
            stats["mean_duration_s"],
            fsum(float(r[4]) for r in complete) / count if count else None,
        )
    ):
        raise ValueError(f"{side}: summary disagrees with journal")


def write_signal(path, samples):
    with path.open("w", encoding="utf-8", newline="") as f:
        writer = csv.writer(f)
        writer.writerow(["Time(ms)", "Current(uA)", "D0"])
        writer.writerows(
            [t, "" if a == "NA" else a, "" if b == "-" else b] for t, a, b in samples
        )


def verify(binary, directory):
    before = directory / "before.csv"
    after = directory / "after.csv"
    cases = list(signals())
    valid = [rows for _, rows, result in cases if result == "ok"]
    for i, (name, samples, expected) in enumerate(cases):
        # A different, valid first side also tests rollback on late errors.
        first = valid[(i + 1) % len(valid)]
        write_signal(before, first)
        write_signal(after, samples)
        path = directory / f"{name}.csv"
        cmd = [binary, "compare", "-marker", "D0", "-json", "-"]
        p = subprocess.run(
            [*cmd, "-operations", path, before, after], capture_output=True
        )
        if list(directory.glob(".coulombtrail-*")):
            raise ValueError(f"{name}: leaked staging file")
        if expected != "ok":
            if (
                p.returncode != 2
                or p.stdout
                or path.exists()
                or b"after:" not in p.stderr
            ):
                raise ValueError(f"{name}: expected rejection after first side")
            print(name, "rejected", expected)
            continue
        default = subprocess.run([*cmd, before, after], capture_output=True)
        if p.returncode != 3 or default.returncode != 3 or p.stdout != default.stdout:
            raise ValueError(f"{name}: expected unchanged review report")
        with path.open(encoding="utf-8", newline="") as f:
            reader = csv.reader(f)
            if next(reader) != COLUMNS:
                raise ValueError(f"{name}: unexpected header")
            rows = list(reader)
        journal = iter(rows)
        report = json.loads(p.stdout)
        check_current_change(report, first, samples)
        for side, data in (("before", first), ("after", samples)):
            check_side(side, journal, data)
            reconstruct(side, [r for r in rows if r[0] == side], report["marker"][side])
        if next(journal, None) is not None:
            raise ValueError(f"{name}: extra event")
        print(name, "matched", len(rows), "rows across both sides")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", required=True, type=Path)
    with tempfile.TemporaryDirectory() as tmp:
        verify(parser.parse_args().cli.resolve(), Path(tmp))
