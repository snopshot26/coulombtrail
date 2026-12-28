"""Replay a known pulse train across CSV and JLS. Optionally check pinned exports."""

import argparse
import csv
import hashlib
import json
import math
import struct
import subprocess
import sys
from decimal import Decimal
from pathlib import Path
from tempfile import TemporaryDirectory

import numpy as np
from pyjls import DataType, SignalType, Writer

ROOT = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(ROOT / "tools"), str(ROOT / "benchmarks")]

RATE, N = 8000, 1024
STARTS = range(101, N, 256)
WIDTH = 37
CHANNEL = "Time,File1 Instrument A Channel 2 Current Avg"
UNITS_ERROR = "expected Time or Timestamp"
GATE = (np.arange(N) % 256 >= 101) & (np.arange(N) % 256 < 138)
NANOAMPS = np.where(GATE, 503125, 3200)


def check(value, expected, tolerance=0):
    if isinstance(value, bool) or not math.isclose(
        value, expected, abs_tol=tolerance, rel_tol=0
    ):
        raise ValueError(f"{value} differs from {expected} by more than {tolerance}")


def compare(cli, path, *flags, code=0, error=None):
    p = subprocess.run(
        [cli, "compare", "-json", "-", *flags, path, path], capture_output=True
    )
    if error:
        if p.returncode != 2 or p.stdout or error.encode() not in p.stderr:
            raise ValueError(
                f"{path.name}: expected refusal for {error}, got {p.stderr}"
            )
        print(path.name, "rejected:", error)
        return
    if p.returncode != code:
        raise ValueError(f"{path.name}: exit {p.returncode}, {p.stderr}")
    report = json.loads(p.stdout)
    if report["status"] != ("review" if code == 3 else "compared"):
        raise ValueError(f"{path.name}: unexpected status")
    check(report["delta_ua"], 0)
    return report


def write_csv(path, time_unit, current_unit, *, keysight=False):
    t, ticks = time_unit
    i, scale = current_unit
    with path.open("w", encoding="utf-8", newline="") as f:
        if keysight:
            f.write("14585A Exported Waveform\nSampling Period:0.000125\n")
            f.write(f"Date:synthetic\n{CHANNEL}\n")
        else:
            f.write(f"Time({t}),Current({i}),D0\n")
        for n, value in enumerate(NANOAMPS):
            bit = "" if keysight else f",{int(GATE[n])}"
            f.write(f"{Decimal(n * ticks) / RATE},{Decimal(int(value)) / scale}{bit}\n")


def write_jls(path, shift):
    with Writer(str(path)) as w:
        w.source_def(1, "Synthetic")
        w.signal_def(
            1, 1, SignalType.FSR, DataType.F32, RATE, name="current", units="A"
        )
        w.signal_def(2, 1, SignalType.FSR, DataType.U1, RATE, name="gpi", units="")
        w.fsr(1, 1001, (NANOAMPS / 1e9).astype(np.float32))
        w.fsr(2, 1001 + shift, np.packbits(GATE, bitorder="little"))


def verify(cli, path, *, f32=False, keysight=False):
    # Reference the two levels independently of the generated arrays and adapter.
    low, high = 3.2, 503.125
    if f32:
        low, high = [
            struct.unpack("f", struct.pack("f", u / 1e6))[0] * 1e6 for u in (low, high)
        ]
    event = WIDTH * high / RATE
    active = 4 * event
    rest = (N - 1 - 4 * WIDTH) * low / RATE
    duration = (N - 1) / RATE
    journal = path.with_suffix(".events")
    flags = ["-keysight"] if keysight else ["-marker", "D0", "-operations", journal]
    report = compare(cli, path, *flags)
    if report.get("keysight", False) != keysight or ("marker" in report) == keysight:
        raise ValueError(f"{path.name}: source flags")
    (group,) = report["groups"]
    for side in ("before", "after"):
        trace = report[side]
        check(trace["samples"], N)
        check(trace["duration_s"], duration, 1e-12)
        check(trace["interval_us"], 125, 1e-9)
        check(trace["mean_ua"], (active + rest) / duration, 1e-10)
        check(trace["mean_ua"] * trace["duration_s"], active + rest, 1e-10)
        check(group[side + "_count"], 4)
        pulse = group[side + "_window"]
        check(pulse["start_s"], 101 / RATE, 1e-12)
        check(pulse["end_s"], 138 / RATE, 1e-12)
        check(pulse["charge_uc"], WIDTH * (high - low) / RATE, 1e-10)
        if not keysight:
            marker = report["marker"][side]
            check(marker["complete_count"], 4)
            check(marker["incomplete_count"], 0)
            check(marker["active_charge_uc"], active, 1e-10)
            check(marker["rest_charge_uc"], rest, 1e-10)
            check(marker["mean_charge_uc"], event, 1e-10)
    if not keysight:
        with journal.open(newline="") as f:
            rows = csv.DictReader(f)
            for side in ("before", "after"):
                for index, tick in enumerate(STARTS, 1):
                    row = next(rows)
                    if (
                        (row["side"], row["index"], row["complete"])
                        != (side, str(index), "true")
                        or row["clipped_start"] != "false"
                        or row["clipped_end"] != "false"
                    ):
                        raise ValueError(row)
                    check(float(row["start_s"]), tick / RATE, 1e-12)
                    check(float(row["end_s"]), (tick + WIDTH) / RATE, 1e-12)
                    check(float(row["duration_s"]), WIDTH / RATE, 1e-12)
                    check(float(row["charge_uc"]), event, 1e-10)
            if next(rows, None) is not None:
                raise ValueError("extra operation")
    print(
        path.name,
        "4 pulses",
        "no marker" if keysight else f"4 operations, active {active:.15g} µC",
        f"reference {active + rest:.15g} µC, CLI {trace['mean_ua'] * trace['duration_s']:.15g} µC",
    )


def synthetic(cli, folder):
    import jls_compare

    for time, current in [
        (("s", 1), ("A", 10**9)),
        (("ms", 1000), ("µA", 1000)),
        (("us", 10**6), ("mA", 10**6)),
        (("ns", 10**9), ("nA", 1)),
    ]:
        path = folder / f"{time[0]}.csv"
        write_csv(path, time, current)
        verify(cli, path)
    unlabelled = folder / "unitless.csv"
    unlabelled.write_text(
        path.read_text(encoding="utf-8").replace("Current(nA)", "Current")
    )
    compare(cli, unlabelled, error=UNITS_ERROR)
    source = folder / "signal.jls"
    write_jls(source, 0)
    verify(cli, jls_compare.convert(source, folder / "converted", 1, 2, 4), f32=True)
    shifted = folder / "shifted.jls"
    write_jls(shifted, 1)
    adapter = [sys.executable, jls_compare.__file__, "--cli", cli, "--json"]
    p = subprocess.run(
        [*adapter, "--marker-id", "2", source, shifted],
        capture_output=True,
    )
    if (
        p.returncode != 2
        or p.stdout
        or b"marker and current differ in sample_id_offset" not in p.stderr
    ):
        raise ValueError(f"expected misalignment error, got {p.stderr}")
    print(shifted.name, "rejected: sample_id_offset")
    path = folder / "synthetic-14585A.csv"
    write_csv(path, ("s", 1), ("A", 10**9), keysight=True)
    verify(cli, path, keysight=True)
    compare(cli, path, error=UNITS_ERROR)
    compare(cli, path, "-keysight", "-marker", "D0", error="does not support -marker")
    wrong = folder / "wrong-channel.csv"
    wrong.write_text(path.read_text().replace("Channel 2", "Channel 3"))
    compare(cli, wrong, "-keysight", error="File1 Instrument A Channel 2 Current Avg")


def recordings(cli, cache):
    import field

    with (ROOT / "benchmarks/captures.csv").open(encoding="utf-8") as f:
        manifest = {r["file"]: r for r in csv.DictReader(f)}
    for name, size in [
        ("0.csv", 97043505),
        ("1.csv", 97616617),
        ("2.csv", 97990978),
        ("4.csv", 44776568),
    ]:
        path = cache / name
        with path.open("rb") as f:
            if (
                path.stat().st_size != size
                or hashlib.file_digest(f, "sha256").hexdigest()
                != manifest[name]["sha256"]
            ):
                raise ValueError(f"{name}: capture mismatch")
        if name != "4.csv":
            # The field audit assumes seconds and amperes. No such confirmation here.
            with path.open(encoding="utf-8") as f:
                header = [next(f).strip() for _ in range(4)]
            if (
                header[0] != "14585A Exported Waveform"
                or header[1] != "Sampling Period:2.048E-05"
                or not header[2].startswith("Date:")
                or header[3] != CHANNEL
            ):
                raise ValueError(f"{name}: unexpected channel or layout")
            compare(cli, path, error=UNITS_ERROR)
            continue
        n, duration, mean = field.reference(path, False)
        report = compare(cli, path, code=3)
        if "marker" in report or not report["warnings"]:
            raise ValueError("expected review without marker")
        for side in ("before", "after"):
            trace = report[side]
            check(trace["samples"], n)
            check(trace["duration_s"], duration, 1e-10)
            check(trace["interval_us"], 10, 1e-6)
            check(trace["mean_ua"], mean, 1e-8)
            check(trace["duration_s"] * trace["mean_ua"], duration * mean, 1e-8)
        pulses = sum(g["before_count"] for g in report["groups"])
        check(sum(g["after_count"] for g in report["groups"]), pulses)
        print(
            name,
            "review",
            pulses,
            "pulses",
            n,
            "samples, no marker",
            f"reference {mean * duration:.15g} µC, CLI {trace['mean_ua'] * trace['duration_s']:.15g} µC",
        )


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", type=Path, required=True)
    parser.add_argument(
        "--cache", type=Path, help="also verify field files 0, 1, 2 and 4"
    )
    args = parser.parse_args()
    with TemporaryDirectory() as tmp:
        synthetic(args.cli.resolve(), Path(tmp))
    if args.cache:
        recordings(args.cli.resolve(), args.cache)
