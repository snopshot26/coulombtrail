"""Exact independent GPIO interval reference for the small labelled fixtures."""

import argparse
import csv
from fractions import Fraction as Q
from itertools import groupby, pairwise
import json
from math import isclose
from pathlib import Path
from statistics import median
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
TOLERANCE = 1e-10


def signals():
    for name, clocks, currents, bits, expected in json.loads(
        (HERE / "signals.json").read_text(encoding="utf-8")
    ):
        rows = list(zip(clocks.split(), currents.split(), bits, strict=True))
        yield name, rows, expected


def calculate(rows):
    """Return exact seconds and microcoulombs, grouping adjacent equal levels."""
    if any(level not in ("0", "1") for _, _, level in rows):
        raise ValueError("bit")
    first = Q(rows[0][0])
    times = [(Q(t) - first) / 1000 for t, _, _ in rows]
    steps = [b - a for a, b in pairwise(times)]
    if not steps or min(steps) <= 0:
        raise ValueError("clock")
    if max(steps) > Q(3, 2) * median(steps):
        raise ValueError("gap")
    try:
        amps = [Q(v) for _, v, _ in rows]
    except ValueError:
        raise ValueError("current") from None
    steps.append(Q(0))
    charge = [a * t for a, t in zip(amps, steps, strict=True)]
    events = []
    rest = Q(0)
    for high, indices in groupby(range(len(rows)), lambda i: rows[i][2] == "1"):
        block = list(indices)
        q = sum(charge[i] for i in block)
        if not high:
            rest += q
            continue
        start, stop = block[0], block[-1] + 1
        events.append(
            (
                times[start],
                times[min(stop, len(rows) - 1)],
                q,
                start > 0 and stop < len(rows),
            )
        )
    active = sum((x[2] for x in events), Q(0))
    if rest + active != sum(charge):
        raise ArithmeticError("charge partition mismatch")
    complete = [op for op in events if op[3]]
    return dict(
        events=events,
        complete_count=len(complete),
        incomplete_count=len(events) - len(complete),
        active_charge_uc=active,
        rest_charge_uc=rest,
        mean_charge_uc=sum(op[2] for op in complete) / len(complete)
        if complete
        else None,
        max_operation=max(complete, key=lambda op: op[2], default=None),
    )


def decimal(x):
    return "" if x is None else str(float(x))


def table(destination):
    writer = csv.writer(destination, lineterminator="\n")
    writer.writerow(
        [
            "case",
            "result",
            "complete",
            "incomplete",
            "active_uc",
            "rest_uc",
            "mean_complete_uc",
            "max_uc",
            "start_s:end_s:charge_uc:complete",
        ]
    )
    for name, rows, expected in signals():
        try:
            truth = calculate(rows)
        except ValueError as exc:
            if expected != str(exc):
                raise
            writer.writerow([name, expected] + [""] * 7)
            continue
        if expected != "ok":
            raise ValueError(f"{name}: expected a rejection")
        peak = truth["max_operation"]
        writer.writerow(
            [
                name,
                expected,
                truth["complete_count"],
                truth["incomplete_count"],
                decimal(truth["active_charge_uc"]),
                decimal(truth["rest_charge_uc"]),
                decimal(truth["mean_charge_uc"]),
                decimal(peak[2] if peak else None),
                " ".join(
                    f"{decimal(a)}:{decimal(b)}:{decimal(q)}:{int(ok)}"
                    for a, b, q, ok in truth["events"]
                ),
            ]
        )


def matches(value, expected):
    if expected is None or value is None:
        return value is expected
    return not isinstance(value, bool) and isclose(
        value, expected, rel_tol=0, abs_tol=TOLERANCE
    )


def verify(binary):
    with tempfile.TemporaryDirectory() as tmp:
        path = Path(tmp) / "case.csv"
        for name, rows, expected in signals():
            with path.open("w", encoding="utf-8", newline="") as output:
                writer = csv.writer(output)
                writer.writerow(["Time(ms)", "Current(uA)", "D0"])
                writer.writerows(
                    [t, "" if a == "NA" else a, "" if b == "-" else b]
                    for t, a, b in rows
                )
            p = subprocess.run(
                [binary, "compare", "-marker", "D0", "-json", "-", path, path],
                capture_output=True,
            )
            if expected != "ok":
                reason = {
                    "gap": b"gap at",
                    "bit": b"expected 0 or 1",
                    "clock": b"timestamps must increase",
                    "current": b"current:",
                }[expected]
                if p.returncode != 2 or p.stdout or reason not in p.stderr:
                    raise ValueError(f"{name}: expected input error")
                print(name, "invalid", expected)
                continue
            truth = calculate(rows)
            if p.returncode != 3:
                raise ValueError(f"{name}: short traces should require review")
            report = json.loads(p.stdout)
            if report["status"] != "review":
                raise ValueError(f"{name}: status")
            peak = truth["max_operation"]
            for side in ("before", "after"):
                got = report["marker"][side]
                for key in truth.keys() - {"events", "max_operation"}:
                    if not matches(got[key], truth[key]):
                        raise ValueError(
                            f"{name}/{side}: {key} disagrees with reference"
                        )
                best = got["max_operation"]
                if (peak is None) != (best is None) or (
                    best is not None
                    and any(
                        not matches(best[key], peak[i])
                        for i, key in enumerate(("start_s", "end_s", "charge_uc"))
                    )
                ):
                    raise ValueError(f"{name}/{side}: max operation")
                total = got["active_charge_uc"] + got["rest_charge_uc"]
                trace = report[side]
                if not matches(total, trace["mean_ua"] * trace["duration_s"]):
                    raise ValueError(f"{name}/{side}: total charge")
            print(name, "matched", len(truth["events"]), "intervals")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", type=Path, help="also check both CLI summaries")
    parser.add_argument("--write", type=Path, help="save the reference at a new path")
    args = parser.parse_args()
    if args.write:
        with args.write.open("x", newline="", encoding="utf-8") as out:
            table(out)
    else:
        import io

        output = io.StringIO()
        table(output)
        if output.getvalue() != (HERE / "expected.csv").read_text(encoding="utf-8"):
            raise ValueError("the reference table changed")
    if args.cli:
        verify(args.cli.resolve())
