"""Run the binary for this operating system and architecture."""

import json
import math
import platform
import posixpath
import re
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path


def check_guides(package):
    """Check the local file links in the guides shipped with each archive."""
    names = set(package.namelist())
    for doc in sorted(name for name in names if name.endswith(".md")):
        text = package.read(doc).decode("utf-8")
        for link in re.findall(r"\]\(([^)\s]+)\)", text):
            path = link.partition("#")[0]
            if not path or "://" in path:
                continue
            member = posixpath.normpath(posixpath.join(posixpath.dirname(doc), path))
            if member not in names:
                raise ValueError(f"Missing {member} linked from {doc} in {package.filename}")


system = platform.system().lower()
arch = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}[
    platform.machine().lower()
]
archive = Path(sys.argv[1]) / f"coulombtrail-{system}-{arch}.zip"
print(archive, flush=True)
with tempfile.TemporaryDirectory() as tmp:
    root = Path(tmp)
    cli = root / ("coulombtrail.exe" if system == "windows" else "coulombtrail")
    with zipfile.ZipFile(archive) as package:
        check_guides(package)
        shared = set(package.namelist()) - {cli.name, "GO-LICENSE.txt"}
        package.extractall(root)
    with zipfile.ZipFile(archive.with_name("joulescope-tools.zip")) as tools:
        check_guides(tools)
        for name in sorted(shared | {"USAGE.md"}):
            if tools.read(name) != (root / name).read_bytes():
                raise ValueError(f"CLI and JLS packages disagree on {name}")
    cli.chmod(0o755)
    subprocess.run([cli, "demo", "-out", "demo"], cwd=root, check=True)
    pair = ["demo/before.csv", "demo/after.csv"]
    verified = subprocess.run(
        [cli, "compare", "-conditions", "examples/conditions/demo.json",
         "-marker", "D0", "-budget-ua", "3", "-json", "-", *pair],
        cwd=root, check=True, stdout=subprocess.PIPE,
    )
    assert json.loads(verified.stdout)["status"] == "pass"
    for limit, code in [("3", 0), ("1", 1)]:
        result = subprocess.run(
            [
                cli,
                "compare",
                "-group-by-amplitude",
                "-marker",
                "D0",
                "-budget-ua",
                limit,
                "-json",
                "-",
                *pair,
            ],
            cwd=root,
            stdout=subprocess.PIPE,
        )
        assert result.returncode == code, result.returncode
        report = json.loads(result.stdout)
        assert report["status"] == ("fail" if code else "pass")
        assert math.isclose(report["delta_ua"], 2)
        assert report["group_by_amplitude"] and report["marker"]["column"] == "D0"
        assert len(report["groups"]) == 2
    result = subprocess.run(
        [
            cli,
            "compare",
            "-marker",
            "D0",
            "-expect-operations",
            "20",
            "-min-operation-us",
            "1100",
            "-json",
            "-",
            *pair,
        ],
        cwd=root,
        stdout=subprocess.PIPE,
    )
    assert result.returncode == 3
    assert json.loads(result.stdout)["marker"]["after"]["too_short_count"] == 20
