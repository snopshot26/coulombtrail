"""Cross-build command-line archives from this checkout with the Go toolchain."""

from pathlib import Path
import os
from subprocess import check_call, check_output
import sys
from tempfile import TemporaryDirectory
from zipfile import ZipFile, ZipInfo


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
                for source in (
                    binary,
                    Path("USAGE.md"),
                    Path("FIELD-CHECK.md"),
                    license_file,
                ):
                    entry = ZipInfo(
                        "GO-LICENSE.txt" if source == license_file else source.name
                    )
                    entry.create_system = 3
                    entry.external_attr = (
                        0o100755 if source == binary else 0o100644
                    ) << 16
                    pkg.writestr(entry, source.read_bytes())
            print(target, flush=True)


if __name__ == "__main__":
    build(Path(sys.argv[1]))
