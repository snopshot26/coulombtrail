"""Exercise the installed CoulombTrail CLI on deterministic, synthetic inputs."""

import argparse
import hashlib
import json
import math
from pathlib import Path
import subprocess
import tempfile


LIMITS = ["-marker", "D0", "-expect-operations", "10", "-budget-ua", "1", "-budget-uc", "0.05"]
STATUS = {0: "pass", 1: "fail", 2: "error", 3: "review"}


def capture(path, idle, pulse, build, case=""):
    rows = ["Time(ms),Current(uA),D0"]
    for ms in range(1001):
        high = 20 <= ms % 100 < 30 and not (case == "review" and ms >= 900)
        current = idle + pulse * high
        bit = 2 if case == "invalid" and ms == 500 else int(high)
        rows.append(f"{ms},{current},{bit}")
    data = ("\n".join(rows) + "\n").encode("ascii")
    path.write_bytes(data)
    # The target count comes from the schedule, even when the capture loses work.
    return dict(
        sha256=hashlib.sha256(data).hexdigest(),
        firmware=build,
        source="operator",
        board="synthetic",
        scenario="ten events",
        supply_v=3,
        sample_rate_hz=1000,
        channel="I1",
        time_unit="ms",
        current_unit="uA",
        marker="D0",
        duty_cycle=0.1,
        expected_operations=10,
    )


def fixtures(directory):
    def conditions(name, before, after):
        doc = dict(version=1, goal="firmware", before=before, after=after)
        (directory / f"{name}.json").write_bytes((json.dumps(doc, indent=2) + "\n").encode())

    # Vary idle current between runs and keep it fixed within each pair.
    clean = ["pass"] + [f"ok{i}" for i in range(2, 11)]
    changes = dict(zip(clean, [-5, -4, -3, -2, -1, 1, 2, 3, 4, 5]))
    changes.update(fail=8, invalid=8, review=8)
    for idle, (name, delta) in enumerate(changes.items(), start=3):
        before = capture(directory / f"{name}-before.csv", idle, 100, "reference")
        after = capture(directory / f"{name}-after.csv", idle, 100 + delta, "candidate", name)
        conditions(name, before, after)
        if name == "fail":
            conditions("mismatch", before, dict(after, supply_v=3.3))
            conditions("reused", before, dict(before, firmware="candidate"))

    def manifest(name, pairs):
        rows = [f"{pair}-before.csv,{pair}-after.csv\n" for pair in pairs]
        (directory / f"{name}.csv").write_bytes(("before,after\n" + "".join(rows)).encode())

    manifest("one", clean[:1])
    manifest("two", clean[:2])
    manifest("repeated", ["pass", "pass"])
    manifest("nine", clean[:9])
    manifest("pass", clean)
    manifest("fail", clean[:9] + ["fail"])
    manifest("review", clean[:9] + ["review"])
    mixed = clean[:8] + ["fail", "review"]
    manifest("mixed", mixed)
    manifest("reverse", reversed(mixed))
    manifest("invalid", mixed + ["invalid"])
    return clean


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def check(cli, directory):
    clean = fixtures(directory)

    def run(command, expected, *args, error=None):
        cmd = [command, *LIMITS, "-json", "-", *args]
        result = subprocess.run([cli, *cmd], cwd=directory, capture_output=True, text=True)
        print(f"{' '.join(cmd)} -> {result.returncode}", flush=True)
        require(result.returncode == expected, f"Expected exit {expected}. {result.stderr}")
        if expected == 2:
            require(
                not result.stdout and error in result.stderr,
                f"Expected no verdict and diagnostic containing {error!r}. {result.stderr}",
            )
            return
        report = json.loads(result.stdout)
        require(report["status"] == STATUS[expected], "JSON status disagrees with exit code")
        require(report["marker"]["expect_operations"] == 10, "Missing operation target")
        return report

    def compare(name, expected, *, setup=None, reuse=False, error=None):
        after = "before" if reuse else "after"
        report = run(
            "compare",
            expected,
            "-conditions",
            f"{setup or name}.json",
            f"{name}-before.csv",
            f"{name}-{after}.csv",
            error=error,
        )
        if report:
            require(report["conditions"]["goal"] == "firmware", "Missing firmware check")
        return report

    def warning(report, code):
        require(any(w["code"] == code for w in report["warning_details"]), f"Missing {code}")

    def close(value, expected):
        require(
            math.isclose(value, expected, abs_tol=1e-9, rel_tol=0),
            f"Expected {expected}, got {value}",
        )

    for name in clean:
        compare(name, 0)
    fail = compare("fail", 1)
    close(fail["delta_ua"], 0.8)
    close(fail["marker"]["delta_mean_charge_uc"], 0.08)
    compare("invalid", 2, error="expected 0 or 1")
    review = compare("review", 3)
    warning(review, "marker_count")
    close(review["delta_ua"], -0.28)
    close(review["marker"]["delta_mean_charge_uc"], 0.08)
    require(review["marker"]["current_change"]["fewer_operations"], "Missing workload loss")
    warning(compare("fail", 3, setup="mismatch"), "conditions_mismatch")
    warning(compare("fail", 3, setup="reused", reuse=True), "conditions_reused")
    compare("fail", 2, setup="pass", error="sha256 does not match")

    run("batch", 2, "one.csv", error="at least two")
    two = run("batch", 0, "two.csv")
    require(two["pair_count"] == 2 and "bootstrap" not in two, "Expected two ordinary pairs")
    run("batch", 2, "repeated.csv", error="conflicts with")
    run("batch", 2, "-conditions", "pass.json", "two.csv", error="-conditions")
    bootstrap = ["-bootstrap", "1000"]
    run("batch", 2, *bootstrap, "nine.csv", error="at least 10")
    run("batch", 2, *bootstrap, "invalid.csv", error="expected 0 or 1")

    def series(name, expected, statuses):
        report = run("batch", expected, *bootstrap, f"{name}.csv")
        require([p["status"] for p in report["pairs"]] == statuses, "Unexpected pair decisions")
        intervals = report["bootstrap"]
        metrics = ("delta_ua", "delta_mean_charge_uc")
        if expected == 3:
            require(
                intervals.get("unavailable_reason") and all(k not in intervals for k in metrics),
                "Review must withhold both intervals and give a reason",
            )
            warning(next(p for p in report["pairs"] if p["status"] == "review"), "marker_count")
        else:
            # In fail.csv the last pulse increment rises from 5 to 8 µA.
            means = (0, 0) if expected == 0 else (0.03, 0.003)
            for key, mean in zip(metrics, means):
                ci = intervals[key]
                close(ci["mean"], mean)
                require(ci["lower"] < ci["mean"] < ci["upper"], f"Unexpected {key} interval")

    series("pass", 0, ["pass"] * 10)
    series("fail", 1, ["pass"] * 9 + ["fail"])
    series("review", 3, ["pass"] * 9 + ["review"])
    mixed = ["pass"] * 8 + ["fail", "review"]
    series("mixed", 3, mixed)
    series("reverse", 3, mixed[::-1])
    print("All synthetic firmware checks passed.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path, help="path to the built CLI")
    parser.add_argument("--keep", type=Path, help="create a new directory and retain the inputs")
    args = parser.parse_args()
    cli = args.cli.resolve(strict=True)
    if args.keep:
        args.keep.mkdir()
        check(cli, args.keep)
    else:
        with tempfile.TemporaryDirectory() as temp:
            check(cli, Path(temp))


if __name__ == "__main__":
    main()
