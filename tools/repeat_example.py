"""Generate three independent synthetic capture pairs with a known outlier."""

import csv
import sys
from pathlib import Path


def make_series(root):
    root.mkdir(parents=True)
    with (root / "pairs.csv").open("w", newline="") as manifest:
        writer = csv.writer(manifest, lineterminator="\n")
        writer.writerow(["before", "after"])
        for index, change in enumerate((-100, 50, 500), start=1):
            # Ten 2 ms windows per second. A 50 µA change costs 0.1 µC per call.
            paths = [f"old-{index}.csv", f"new-{index}.csv"]
            writer.writerow(paths)
            for name, current in zip(paths, (500, 500 + change)):
                with (root / name).open("w", newline="") as stream:
                    rows = csv.writer(stream, lineterminator="\n")
                    rows.writerow(["Time(ms)", "Current(uA)", "D0"])
                    for tick in range(1001):
                        high = (tick - 10 * index) % 100 < 2
                        rows.writerow([tick, 3 + current * high, int(high)])


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("Usage: python3 tools/repeat_example.py NEW_DIRECTORY")
    make_series(Path(sys.argv[1]))
