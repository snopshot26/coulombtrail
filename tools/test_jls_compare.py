"""Run with a built CLI and the optional pyjls package."""

import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest

import numpy as np
from pyjls import Writer, DataType, SignalType

import jls_compare


def generate(
    path, *, extra=0, more=False, offset=1001, gap=False, clipped=False, rate=10_000
):
    # Synthetic. A pulse spans the converter's 65,536-sample boundary.
    tick = np.arange(100_000)
    gate = (tick % 1000 >= 530) & (tick % 1000 < 550)
    current = np.where(gate, 503 + extra, 3).astype(np.float32) * 1e-6
    if gap:
        current[69_000] = np.nan
    if clipped:
        # The current pulse stays intact. A lost marker bit shortens a
        # window straddling the converter block boundary without losing a rise.
        gate[65549] = False
    with Writer(str(path)) as w:
        w.source_def(1, "Synthetic")
        for i in [1, 3] if more else [1]:
            w.signal_def(
                i, 1, SignalType.FSR, DataType.F32, rate, name="current", units="A"
            )
            w.fsr(i, 1001, current)
        w.signal_def(2, 1, SignalType.FSR, DataType.U1, rate, name="gpi[0]", units="")
        w.fsr(2, offset, np.packbits(gate, bitorder="little"))


class TestJls(unittest.TestCase):
    def setUp(self):
        self.root = Path(self.enterContext(TemporaryDirectory()))

    def test_duplicate_options_before_conversion(self):
        for options in (
            ["--marker-id", "2", "--budget-uc", "0.5", "--budget-uc=2"],
            ["--budget-ua=-1", "--budget-ua", "0"],
            ["--marker-id=2", "--expect-operations=1", "--expect-operations", "2"],
            ["--cli", "first", "--cli=second"],
            ["--json", "--json"],
        ):
            with self.subTest(options=options):
                run = subprocess.run(
                    [sys.executable, jls_compare.__file__, *options, "a.jls", "b.jls"],
                    text=True,
                    capture_output=True,
                )
                self.assertEqual(run.returncode, 2, run.stderr)
                self.assertIn("only once", run.stderr)
                self.assertEqual(run.stdout, "")

    def test_real_reader_and_cli(self):
        for sub, extra in [("a", 0), ("b", 500)]:
            (self.root / sub).mkdir()
            generate(self.root / sub / "test.jls", extra=extra)
        inputs = [self.root / sub / "test.jls" for sub in ("a", "b")]
        original = [p.read_bytes() for p in inputs]
        run = subprocess.run(
            [
                sys.executable,
                jls_compare.__file__,
                "--cli",
                os.environ.get("COULOMBTRAIL", "./coulombtrail"),
                "--marker-id",
                "2",
                "--budget-uc",
                "0.5",
                "--json",
                *inputs,
            ],
            text=True,
            capture_output=True,
            check=False,
        )
        self.assertEqual(run.returncode, 1, run.stderr)
        report = json.loads(run.stdout)
        self.assertEqual(report["status"], "fail")
        for side in ("before", "after"):
            self.assertEqual(report[side]["samples"], 100000)
            self.assertEqual(report["marker"][side]["complete_count"], 100)
        self.assertAlmostEqual(report["marker"]["delta_mean_charge_uc"], 1, places=5)
        self.assertEqual(original, [p.read_bytes() for p in inputs])

    def test_exact_duration_over_long_recording(self):
        source = self.root / "exact.jls"
        generate(source, rate=1000)
        run = subprocess.run(
            [
                sys.executable,
                jls_compare.__file__,
                "--cli",
                os.environ.get("COULOMBTRAIL", "./coulombtrail"),
                "--marker-id",
                "2",
                "--expect-operations",
                "100",
                "--min-operation-us",
                "20000",
                "--max-operation-us",
                "20000",
                "--budget-ua",
                "0",
                "--json",
                source,
                source,
            ],
            text=True,
            capture_output=True,
        )
        self.assertEqual(run.returncode, 0, run.stderr)
        marker = json.loads(run.stdout)["marker"]
        for side in ("before", "after"):
            self.assertEqual(marker[side]["complete_count"], 100)
            self.assertEqual(marker[side].get("too_short_count", 0), 0)
            self.assertEqual(marker[side].get("too_long_count", 0), 0)

    def test_clipped_marker_keeps_count(self):
        before, after = self.root / "before.jls", self.root / "after.jls"
        generate(before)
        generate(after, clipped=True)
        run = subprocess.run(
            [
                sys.executable,
                jls_compare.__file__,
                "--cli",
                os.environ.get("COULOMBTRAIL", "./coulombtrail"),
                "--marker-id",
                "2",
                "--expect-operations",
                "100",
                "--min-operation-us",
                "1950",
                "--max-operation-us",
                "2050",
                "--json",
                before,
                after,
            ],
            text=True,
            capture_output=True,
        )
        self.assertEqual(run.returncode, 3, run.stderr)
        report = json.loads(run.stdout)
        self.assertEqual(report["status"], "review")
        marker = report["marker"]
        self.assertEqual(marker["before"].get("too_short_count", 0), 0)
        self.assertEqual(marker["after"]["complete_count"], 100)
        self.assertEqual(marker["after"]["too_short_count"], 1)

    def test_known_marker_count(self):
        source = self.root / "complete.jls"
        generate(source)
        jls_compare.convert(source, self.root / "ok", 1, 2, 100)
        with self.assertRaisesRegex(ValueError, "expected 101"):
            jls_compare.convert(source, self.root / "missing", 1, 2, 101)

    def test_reject_repaired_capture(self):
        source = self.root / "partial.jls"
        generate(source)
        partial = source.read_bytes()[:-10000]
        source.write_bytes(partial)
        # Different reader versions can either reject the file or repair a copy.
        with self.assertRaises((RuntimeError, ValueError)):
            jls_compare.convert(source, self.root / "recovery", 1, None)
        self.assertEqual(source.read_bytes(), partial)

    def test_reject_offset_gap_and_ambiguous_channel(self):
        source = self.root / "test.jls"
        for i, (kwargs, error) in enumerate(
            [
                (dict(offset=1000), "sample_id_offset"),
                (dict(gap=True), "non-finite"),
                (dict(more=True), "expected one"),
            ]
        ):
            generate(source, **kwargs)
            with self.assertRaisesRegex(ValueError, error):
                jls_compare.convert(source, self.root / str(i), None, 2)
        result = jls_compare.convert(source, self.root / "current", 3, None)
        with result.open() as stream:
            self.assertEqual(stream.readline(), "Time(s),Current(A)\n")


if __name__ == "__main__":
    unittest.main()
