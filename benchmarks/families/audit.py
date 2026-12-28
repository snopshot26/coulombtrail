"""Measure pair errors on synthetic, source-labelled pulses with the native CLI."""

import argparse
import csv
import json
import math
import subprocess
import sys
import tempfile
from itertools import combinations
from pathlib import Path

IDLE, STEP = 100, 48


def cases():
    # Each slot contains one or two (source, width, excess current) pulses.
    a = [("A", 4, 10)]
    b = [("B", 4, 30)]
    yield "widths", [a, [("B", 8, 10)]] * 3
    yield "levels", [a, b] * 3
    for name, values in [("up", range(10, 16)), ("down", range(15, 9, -1))]:
        yield "width-" + name, [[("A", x, 10)] for x in values]
        yield "level-" + name, [[("A", 4, x)] for x in values]
    yield "sparse", [a] * 5 + [b]
    yield "overlap", [a, b, a + b, a, b]
    yield "faint", [a, b, [("A", 4, 0.25)], a, b]
    for n in (96, 97):
        yield f"limit-{n}", [[(str(i), 2, round(4 * 1.25**i))] for i in range(n)]


def compare(cli, path, amps, raw, reject):
    path.write_text(
        "Time(s),Current(uA)\n" + "".join(f"{t},{u}\n" for t, u in enumerate(raw)), encoding="ascii"
    )
    flags = ["-group-by-amplitude"] if amps else []
    p = subprocess.run(
        [cli, "compare", *flags, "-json", "-", path, path], capture_output=True, check=False
    )
    if reject:
        if p.returncode != 2 or p.stdout or b"too many pulse groups (limit 96)" not in p.stderr:
            raise ValueError("expected a group limit rejection without JSON")
        return None
    if p.returncode not in (0, 3):
        raise ValueError(p.stderr.decode())
    report = json.loads(p.stdout)
    status = "review" if p.returncode == 3 else "compared"
    if report["status"] != status or report.get("group_by_amplitude", False) != amps:
        raise ValueError("unexpected status or grouping mode")
    # One second per interval. The last row closes the recording.
    expected = math.fsum(raw[:-1])
    for side in ("before", "after"):
        trace = report[side]
        if (
            trace["duration_s"] != len(raw) - 1
            or trace["floor_ua"] != 1
            or trace["threshold_ua"] != 1.5
            or report["delta_ua"] != 0
            or trace["mean_ua"] != report["before"]["mean_ua"]
            or not math.isclose(
                trace["mean_ua"] * trace["duration_s"], expected, rel_tol=1e-12, abs_tol=1e-10
            )
        ):
            raise ValueError("integral or detector mismatch")
    return report


def score(members):
    merges = splits = different = same = 0
    for (a, g), (b, h) in combinations(members, 2):
        if a == b:
            same += 1
            splits += g != h
        else:
            different += 1
            merges += g == h
    return merges, different, splits, same


def measure(cli, path, name, slots, amps):
    raw = [1] * IDLE
    counts = {}
    members = []
    means = []
    mode = "both" if amps else "width"
    labels = sum(map(len, slots))
    ladder = name.startswith("limit-")
    for i, slot in enumerate(slots):
        start = len(raw)
        raw.extend([1] * STEP)
        for j, (_, width, current) in enumerate(slot):
            for t in range(start + 2 * j, start + 2 * j + width):
                raw[t] += current
        # At the limit, every pulse either stands alone or shares one group.
        if ladder and i + 1 < labels:
            continue
        report = compare(cli, path, amps, raw, amps and name == "limit-97")
        if report is None:
            return [name, mode, labels, "error", *([None] * 7), math.fsum(raw[:-1])], None
        means.append(report["before"]["mean_ua"])
        new = {g["before_window"]["start_s"]: g["before_count"] for g in report["groups"]}
        if len(new) != len(report["groups"]):
            raise ValueError("duplicate first window")
        if ladder:
            starts = [IDLE + STEP * k for k in range(labels)]
            if new == {IDLE: labels}:
                keys = [IDLE] * labels
            elif new == dict.fromkeys(starts, 1):
                keys = starts
            else:
                raise ValueError("unexpected partition at group limit")
            members = [(s[0][0], k) for s, k in zip(slots, keys, strict=True)]
        else:
            # Self-comparisons preserve every before group even when row IDs change.
            changed = [k for k in new if counts.get(k, 0) != new[k]]
            expected = counts.copy()
            if slot[0][2] > 0.5:
                if len(changed) != 1:
                    raise ValueError("expected one added pulse")
                key = changed[0]
                if key not in counts and key != start:
                    raise ValueError("new group starts at the wrong pulse")
                expected[key] = counts.get(key, 0) + 1
                if len(slot) == 1:
                    members.append((slot[0][0], key))
            if new != expected:
                raise ValueError("prefix counts changed unexpectedly")
        counts = new
    return [
        name,
        mode,
        labels,
        report["status"],
        sum(counts.values()),
        len(members),
        len(counts),
        *score(members),
        math.fsum(raw[:-1]),
    ], means


def main(cli):
    writer = csv.writer(sys.stdout, lineterminator="\n")
    writer.writerow(
        (
            "case mode labels status detected scored groups "
            "false_merges different_pairs false_splits same_pairs raw_uc"
        ).split()
    )
    with tempfile.TemporaryDirectory() as tmp:
        path = Path(tmp) / "trace.csv"
        for name, slots in cases():
            width, baseline = measure(cli, path, name, slots, False)
            both, actual = measure(cli, path, name, slots, True)
            if actual is not None and baseline != actual:
                raise ValueError(f"{name}: regrouping changed the mean")
            writer.writerow(width)
            writer.writerow(both)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", type=Path, required=True)
    main(parser.parse_args().cli.resolve())
