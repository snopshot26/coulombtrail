"""Rebuild release assets from a clean checkout in a new directory."""

import argparse
import hashlib
import tempfile
import zipfile
from pathlib import Path

import build_cli
from repeat_example import make_series
from test_jls_compare import generate


def archive(dest, entries):
    # Fixed timestamps, permissions and uncompressed bytes avoid host zlib differences.
    with zipfile.ZipFile(dest, "x") as output:
        for name, value in sorted(entries.items()):
            entry = zipfile.ZipInfo(name)
            entry.create_system = 3
            entry.external_attr = 0o100644 << 16
            output.writestr(
                entry, value.read_bytes() if isinstance(value, Path) else value
            )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="new output directory")
    parser.add_argument("--verify", type=Path, help="directory of downloaded assets")
    args = parser.parse_args()
    dest = args.output.resolve()
    dest.mkdir(parents=True)
    with tempfile.TemporaryDirectory() as tmp:
        build(dest, Path(tmp))
    files = sorted(dest.iterdir())
    if not files:
        raise ValueError("empty distribution")
    sums = dest / "SHA256SUMS.txt"
    with sums.open("w", encoding="ascii", newline="\n") as stream:
        for path in files:
            digest = hashlib.sha256(path.read_bytes()).hexdigest()
            print(digest, path.name, sep="  ")
            print(digest, path.name, sep="  ", file=stream)
    if args.verify:
        if {p.name for p in args.verify.iterdir()} != {p.name for p in [*files, sums]}:
            raise ValueError("different set of release assets")
        for path in [*files, sums]:
            if (args.verify / path.name).read_bytes() != path.read_bytes():
                raise ValueError(f"release mismatch for {path.name}")
            print(f"Identical: {path.name}")


def example(period, baseline, offset, change=0):
    rows = ["Time(ms),Current(uA),D0"]
    for tick in range(1001):
        high = int((tick - offset) % period < 2)
        rows.append(f"{tick},{3 + (baseline + change) * high},{high}")
    return ("\n".join(rows) + "\n").encode("ascii")


def build(dest, tmp):
    build_cli.build(dest)
    archive(
        dest / "same-mean.zip",
        {
            "before.csv": example(100, 500, 10),
            "after.csv": example(200, 1000, 10),
        },
    )
    repeats = tmp / "repeats"
    make_series(repeats)
    archive(
        dest / "repeats.zip", {"repeats/" + p.name: p for p in repeats.glob("*.csv")}
    )

    pairs = ["before,after"]
    paired = {}
    for i in range(20):
        pairs.append(f"b{i}.csv,a{i}.csv")
        paired[f"paired-demo/b{i}.csv"] = example(100, 500, 10 + i)
        paired[f"paired-demo/a{i}.csv"] = example(
            100, 500, 10 + i, -50 if i % 2 else 150
        )
    paired["paired-demo/pairs.csv"] = ("\n".join(pairs) + "\n").encode("ascii")
    archive(dest / "paired-demo.zip", paired)
    tools = {
        p: Path(p)
        for p in ("tools/jls_compare.py", "tools/test_jls_compare.py", "USAGE.md")
    }
    for name, extra in (("before.jls", 0), ("after.jls", 500)):
        tools[name] = tmp / name
        generate(tmp / name, extra=extra)
    archive(dest / "joulescope-tools.zip", tools)


if __name__ == "__main__":
    main()
