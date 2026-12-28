"""Compare two local Joulescope JLS v2 recordings with the CoulombTrail CLI."""

import argparse
import hashlib
import math
import subprocess
import sys
from functools import partial
from pathlib import Path
from tempfile import TemporaryDirectory

import numpy as np
from pyjls import DataType, Reader, SignalType

BLOCK = 65_536  # Multiple of eight for packed digital channels.


def current_signal(signals, requested):
    candidates = [
        s
        for s in signals.values()
        if s.signal_type == SignalType.FSR
        and s.data_type in (DataType.F32, DataType.F64)
        and s.units == "A"
        and s.sample_rate > 0
        and s.length >= 2
    ]
    if requested is not None:
        candidates = [s for s in candidates if s.signal_id == requested]
    if len(candidates) != 1:
        ids = [s.signal_id for s in candidates]
        raise ValueError(
            f"expected one fixed-rate float channel in amperes, found {ids}"
        )
    return candidates[0]


def check_marker(signals, current, signal_id):
    bit = signals.get(signal_id)
    if bit is None or bit.data_type != DataType.U1 or bit.signal_type != SignalType.FSR:
        raise ValueError("marker must be a fixed-rate U1 channel")
    for key in ("source_id", "sample_id_offset", "sample_rate", "length"):
        if getattr(current, key) != getattr(bit, key):
            raise ValueError(f"marker and current differ in {key}")


def convert(source, folder, current_id, marker_id, expected=None):
    folder.mkdir()
    snapshot = folder / "input.jls"
    # A reader may repair an unclosed recording. Never open the original for repair.
    if not source.is_file():
        raise ValueError(f"expected a file: {source}")
    digest = hashlib.sha256()
    with source.open("rb") as input_file, snapshot.open("xb") as copy:
        while block := input_file.read(1024 * 1024):
            digest.update(block)
            copy.write(block)
    dest = folder / (source.name + ".csv")
    with Reader(str(snapshot)) as reader, dest.open("x", encoding="ascii") as out:
        signal = current_signal(reader.signals, current_id)
        rate = int(signal.sample_rate)
        marked = marker_id is not None
        if marked:
            check_marker(reader.signals, signal, marker_id)
            previous = rises = 0
        out.write("Time(s),Current(A)" + (",D0" if marked else "") + "\n")
        for start in range(0, signal.length, BLOCK):
            size = min(BLOCK, signal.length - start)
            values = reader.fsr(signal.signal_id, start, size)
            if len(values) != size or not np.isfinite(values).all():
                raise ValueError(f"missing or non-finite current near sample {start}")
            if marked:
                raw = reader.fsr(marker_id, start, size)
                bits = np.unpackbits(raw, bitorder="little")[:size]
                if len(bits) != size:
                    raise ValueError(f"short marker read near sample {start}")
                if expected is not None:
                    if start == 0 and bits[0]:
                        raise ValueError("marker is high at the start of the recording")
                    rises += int(not previous and bits[0])
                    rises += int(np.count_nonzero(bits[1:] > bits[:-1]))
                    previous = int(bits[-1])
            for i, current in enumerate(values):
                suffix = f",{bits[i]}" if marked else ""
                # Form the decimal timestamp from integer ticks. Rounding to
                # float seconds first can move equal widths across a bound.
                seconds, fraction = divmod((start + i) * 10**18 // rate, 10**18)
                out.write(f"{seconds}.{fraction:018d},{float(current):.17g}{suffix}\n")
        if expected is not None and (previous or rises != expected):
            raise ValueError(
                f"{source.name}: expected {expected} complete operations, saw {rises} starts and final level {previous}"
            )
    with snapshot.open("rb") as copy:
        if hashlib.file_digest(copy, "sha256").digest() != digest.digest():
            raise ValueError(
                f"reader modified {source.name} during recovery. Use a complete recording"
            )
    snapshot.unlink()
    return dest


class Once(argparse.Action):
    """Reject a second value before it can replace a gate or signal selection."""

    def __call__(self, parser, namespace, values, option_string=None):
        if getattr(namespace, self.dest) is not None:
            raise argparse.ArgumentError(self, "specify this option only once")
        setattr(namespace, self.dest, True if self.nargs == 0 else values)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("before", type=Path)
    p.add_argument("after", type=Path)
    option = partial(p.add_argument, action=Once)
    option("--cli", help="path to a CoulombTrail executable")
    option("--current-id", type=int, help="current signal ID in both files")
    option("--marker-id", type=int, help="aligned U1 signal ID, presented as D0")
    option("--budget-ua", type=float)
    option(
        "--expect-operations",
        type=int,
        help="expected complete marker cycles in each capture",
    )
    option(
        "--min-operation-us",
        type=float,
        help="shortest expected marker duration in microseconds",
    )
    option(
        "--max-operation-us",
        type=float,
        help="longest expected marker duration in microseconds",
    )
    option("--budget-uc", type=float)
    option("--json", nargs=0, help="emit only report JSON on stdout")
    args = p.parse_args()
    if args.expect_operations is not None and (
        args.expect_operations < 1 or args.marker_id is None
    ):
        p.error("--expect-operations needs a positive count and --marker-id")
    if args.budget_uc is not None and args.marker_id is None:
        p.error("--budget-uc requires --marker-id")
    cmd = [args.cli if args.cli is not None else "coulombtrail", "compare"]
    for flag, value in (("-budget-ua", args.budget_ua), ("-budget-uc", args.budget_uc)):
        if value is not None:
            if not math.isfinite(value):
                p.error(f"{flag} must be finite")
            cmd.extend([flag, str(value)])
    for flag, value in (
        ("-min-operation-us", args.min_operation_us),
        ("-max-operation-us", args.max_operation_us),
    ):
        if value is not None:
            if args.marker_id is None or not math.isfinite(value) or value <= 0:
                p.error(f"-{flag} requires --marker-id and a positive finite duration")
            cmd.extend([flag, str(value)])
    if (
        args.min_operation_us is not None
        and args.max_operation_us is not None
        and args.min_operation_us > args.max_operation_us
    ):
        p.error("minimum duration exceeds maximum duration")
    if args.json:
        cmd.extend(["-json", "-"])
    if args.marker_id is not None:
        cmd.extend(["-marker", "D0"])
    try:
        with TemporaryDirectory() as tmp:
            for side in ("before", "after"):
                path = convert(
                    getattr(args, side),
                    Path(tmp) / side,
                    args.current_id,
                    args.marker_id,
                    args.expect_operations,
                )
                cmd.append(str(path))
            return subprocess.run(cmd, check=False).returncode
    except (OSError, RuntimeError, ValueError, OverflowError) as err:
        print(f"jls_compare: {err}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
