"""Run the binary for this operating system and architecture."""

import json
import math
import platform
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path

system = platform.system().lower()
arch = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}[
    platform.machine().lower()
]
archive = Path(sys.argv[1]) / f"coulombtrail-{system}-{arch}.zip"
print(archive, flush=True)
with tempfile.TemporaryDirectory() as tmp:
    root = Path(tmp)
    with zipfile.ZipFile(archive) as package:
        package.extractall(root)
    cli = root / ("coulombtrail.exe" if system == "windows" else "coulombtrail")
    cli.chmod(0o755)
    subprocess.run([cli, "demo", "-out", "demo"], cwd=root, check=True)
    pair = ["demo/before.csv", "demo/after.csv"]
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
