"""Cross-build command-line archives from this checkout with the Go toolchain."""
from pathlib import Path
import os
from subprocess import check_call
import sys
from tempfile import TemporaryDirectory
from zipfile import ZIP_DEFLATED, ZipFile


def build(out):
    out.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory() as tmp:
        for system, arch in (("linux","amd64"), ("linux","arm64"), ("darwin","arm64"),
                             ("darwin","amd64"), ("windows","amd64")):
            binary = Path(tmp) / ("coulombtrail.exe" if system == "windows" else "coulombtrail")
            check_call(
                ["go","build","-buildvcs=false","-trimpath","-ldflags=-s -w",
                 "-o", str(binary), "./cmd/coulombtrail"],
                env={**os.environ, "GOOS": system, "GOARCH": arch, "CGO_ENABLED":"0"},
            )
            target = out / f"coulombtrail-{system}-{arch}.zip"
            with ZipFile(target, "w", ZIP_DEFLATED) as pkg:
                pkg.write(binary, binary.name)
                pkg.write("USAGE.md")
                pkg.write("FIELD-CHECK.md")
                pkg.write("docs/go-license.txt", "GO-LICENSE.txt")
            print(target, flush=True)


if __name__ == "__main__":
    build(Path(sys.argv[1]))
