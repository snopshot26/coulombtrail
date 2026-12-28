"""Recalculate the two walkthrough examples from CSV with Python 3.11+."""

import argparse
import csv
from fractions import Fraction
import hashlib
import json
from math import isclose
from pathlib import Path
from typing import NamedTuple

from field import reference
from operations.reference import calculate

HERE = Path(__file__).resolve().parent
SIDES = ("before", "after")


class Reading(NamedTuple):
    samples: int
    duration: float | Fraction
    mean: float | Fraction
    marker: dict | None = None


def verify(path, size, digest):
    if path.stat().st_size != size:
        raise ValueError(f"{path.name}: unexpected size")
    with path.open("rb") as f:
        if hashlib.file_digest(f, "sha256").hexdigest() != digest:
            raise ValueError(f"{path.name}: SHA-256 mismatch")


def demo(folder):
    conditions = json.loads(
        (HERE.parent / "examples/conditions/demo.json").read_text(encoding="utf-8")
    )
    result = {}
    for side, size in zip(SIDES, (1_089_542, 1_090_142)):
        path = folder / f"{side}.csv"
        verify(path, size, conditions[side]["sha256"])
        with path.open(encoding="utf-8", newline="") as f:
            reader = csv.reader(f)
            if next(reader) != ["Timestamp(ms)", "Current(µA)", "D0"]:
                raise ValueError("Unexpected demo columns")
            rows = list(reader)
        stats = calculate(rows)
        duration = (Fraction(rows[-1][0]) - Fraction(rows[0][0])) / 1000
        mean = (stats["active_charge_uc"] + stats["rest_charge_uc"]) / duration
        result[side] = Reading(len(rows), duration, mean, stats)
        print(
            f"{side}: {float(mean):.6f} µA, {stats['complete_count']} complete, "
            f"{float(stats['mean_charge_uc']):.6f} µC each on average, "
            f"{float(stats['rest_charge_uc']):.6f} µC with D0 low"
        )
    return result


def nordic(path):
    with (HERE / "captures.csv").open(encoding="utf-8", newline="") as f:
        record = next(row for row in csv.DictReader(f) if row["file"] == "4.csv")
    verify(path, 44_776_568, record["sha256"])
    count, duration, mean = reference(path, keysight=False)
    print(f"PPK2: {count:,} samples, {duration:.5f} s, {mean:.12f} µA")
    return dict.fromkeys(SIDES, Reading(count, duration, mean))


def check(label, value, expected, tolerance=0):
    if isinstance(value, bool) or not isclose(
        value, expected, rel_tol=0, abs_tol=tolerance
    ):
        raise ValueError(f"{label}: expected {expected}, got {value}")


def compare(report, result, marked):
    for side, (count, duration, mean, stats) in result.items():
        trace = report[side]
        check("samples", trace["samples"], count)
        check("duration_s", trace["duration_s"], duration, 1e-10)
        check("mean_ua", trace["mean_ua"], mean, 1e-8)
        if marked:
            marker = report["marker"][side]
            for key in ("complete_count", "incomplete_count"):
                check(key, marker[key], stats[key])
            for key in ("active_charge_uc", "rest_charge_uc", "mean_charge_uc"):
                check(key, marker[key], stats[key], 1e-8)
    delta = result["after"].mean - result["before"].mean
    check("delta_ua", report["delta_ua"], delta, 1e-8 if marked else 0)
    if marked:
        marker = report["marker"]
        if report["status"] != "fail" or marker["column"] != "D0":
            raise ValueError("Expected the D0 budget failure")
        check("budget_uc", marker["budget_uc"], 0.5)
        check("expect_operations", marker["expect_operations"], 20)
        charges = [result[side].marker["mean_charge_uc"] for side in SIDES]
        check(
            "delta_mean_charge_uc",
            marker["delta_mean_charge_uc"],
            charges[1] - charges[0],
            1e-8,
        )
        change = marker["current_change"]
        check("charge_ua", change["charge_ua"], delta, 1e-8)
        for key in ("rate_ua", "incomplete_ua", "rest_ua"):
            check(key, change[key], 0, 1e-8)
    else:
        check("budget_ua", report["budget_ua"], 0)
        codes = ("pulse_boundary", "sparse_group", "irregular_spacing", "narrow_pulse")
        warnings = sorted((d["scope"], d["code"]) for d in report["warning_details"])
        if report["status"] != "review" or warnings != sorted(
            (side, code) for side in SIDES for code in codes
        ):
            raise ValueError("Expected four quality warnings per side and review")
    print(f"CSV arithmetic matches the report. Expected status: {report['status']}.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    inputs = parser.add_mutually_exclusive_group(required=True)
    inputs.add_argument(
        "--demo", type=Path, help="directory created by the demo command"
    )
    inputs.add_argument("--ppk2", type=Path, help="file 4 from captures.csv")
    parser.add_argument("--report", type=Path, help="also check the walkthrough JSON")
    args = parser.parse_args()
    try:
        result = demo(args.demo) if args.demo else nordic(args.ppk2)
        if args.report:
            report = json.loads(args.report.read_text(encoding="utf-8"))
            compare(report, result, bool(args.demo))
    except (ValueError, KeyError, TypeError, OSError) as exc:
        raise SystemExit(f"Check failed: {exc}") from None
