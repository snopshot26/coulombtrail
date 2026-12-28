"""Cross-build command-line archives from this checkout with the Go toolchain."""

from pathlib import Path
import os
from subprocess import check_call, check_output
import sys
from tempfile import TemporaryDirectory
from zipfile import ZipFile, ZipInfo


# Keep the offline guides, their relative links and the small reference
# checks together. Raw instrument captures stay with their upstream hosts.
GUIDES = tuple(map(Path, (
    "USAGE.md",
    "FIELD-CHECK.md",
    "WARNINGS.md",
    "examples/conditions/README.md",
    "examples/conditions/demo.json",
    "tools/check_ppk2.py",
    "tools/check_markers.py",
    "benchmarks/README.md",
    "benchmarks/audit.csv",
    "benchmarks/captures.csv",
    "benchmarks/field.py",
    "benchmarks/quality.csv",
    "benchmarks/times.csv",
    "benchmarks/operations/README.md",
    "benchmarks/operations/signals.json",
    "benchmarks/operations/expected.csv",
    "benchmarks/operations/reference.py",
    "benchmarks/operations/check_journal.py",
)))


def build(out):
    out.mkdir(parents=True, exist_ok=True)
    license_file = (
        Path(check_output(["go", "env", "GOROOT"], text=True).strip()) / "LICENSE"
    )
    if not license_file.is_file():
        license_file = Path("docs/go-license.txt")
    with TemporaryDirectory() as tmp:
        for system, arch in (
            ("linux", "amd64"),
            ("linux", "arm64"),
            ("darwin", "arm64"),
            ("darwin", "amd64"),
            ("windows", "amd64"),
        ):
            binary = Path(tmp) / (
                "coulombtrail.exe" if system == "windows" else "coulombtrail"
            )
            check_call(
                [
                    "go",
                    "build",
                    "-buildvcs=false",
                    "-trimpath",
                    "-ldflags=-s -w",
                    "-o",
                    str(binary),
                    "./cmd/coulombtrail",
                ],
                env={**os.environ, "GOOS": system, "GOARCH": arch, "CGO_ENABLED": "0"},
            )
            target = out / f"coulombtrail-{system}-{arch}.zip"
            with ZipFile(target, "w") as pkg:
                members = [(binary.name, binary), ("GO-LICENSE.txt", license_file)]
                members.extend((guide.as_posix(), guide) for guide in GUIDES)
                for name, source in members:
                    entry = ZipInfo(name)
                    entry.create_system = 3
                    entry.external_attr = (
                        0o100755 if source == binary else 0o100644
                    ) << 16
                    pkg.writestr(entry, source.read_bytes())
            print(target, flush=True)


if __name__ == "__main__":
    build(Path(sys.argv[1]))
