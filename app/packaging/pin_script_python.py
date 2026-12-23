#!/usr/bin/env python3
"""Writes app/script_python.txt: the packages Chimera's own Python for scripts gets (script_python.go), each with
the hashes of its wheels for the computers Chimera runs scripts on (a Mac with Apple silicon, Linux on x86-64).

    python3 app/packaging/pin_script_python.py [a date: nothing newer than it, such as 2026-11-30]

It needs uv on the PATH, and asks pypi.org. Run it to bring the list up to date, then try it: the tests in
script_python_test.go say how.
"""
import json
import pathlib
import re
import subprocess
import sys
import tempfile
import urllib.request

WANTED = ["pillow", "numpy", "pandas", "matplotlib", "openpyxl", "python-docx", "python-pptx", "pypdf", "reportlab"]
PYTHON = "3.12"
PLATFORMS = {"aarch64-apple-darwin": r"macosx_\d+_\d+_(arm64|universal2)", "x86_64-unknown-linux-gnu": r"manylinux[\w.]*_x86_64"}
OUT = pathlib.Path(__file__).resolve().parent.parent / "script_python.txt"


def resolve(platform, newest):
    with tempfile.TemporaryDirectory() as d:
        wanted = pathlib.Path(d) / "in.txt"
        wanted.write_text("\n".join(WANTED) + "\n")
        cmd = ["uv", "pip", "compile", str(wanted), "--no-config", "--python-version", PYTHON, "--python-platform", platform,
               "--only-binary", ":all:", "--no-header", "--no-annotate", "-q"]
        if newest:
            cmd += ["--exclude-newer", newest]
        out = subprocess.run(cmd, check=True, capture_output=True, text=True).stdout
    return dict(line.split("==") for line in out.split())


def fits(name, platform):
    """Whether a wheel is one this Python takes on a platform."""
    tags = name.removesuffix(".whl").split("-")[-3:]
    py, abi, plat = tags
    if plat != "any" and not any(re.fullmatch(platform, p) for p in plat.split(".")):
        return False
    if any(p in ("py3", "cp312") for p in py.split(".")) and abi in ("none", "cp312", "abi3"):
        return True
    old = re.fullmatch(r"cp3(\d+)", py)
    return bool(abi == "abi3" and old and int(old[1]) <= 12)


def main():
    newest = sys.argv[1] if len(sys.argv) > 1 else ""
    pins = {}
    for platform in PLATFORMS:
        for name, version in resolve(platform, newest).items():
            if pins.setdefault(name, version) != version:
                sys.exit(f"{name}: {pins[name]} on one platform, {version} on another")
    lines, sizes = [], dict.fromkeys(PLATFORMS, 0)
    for name, version in sorted(pins.items()):
        with urllib.request.urlopen(f"https://pypi.org/pypi/{name}/{version}/json") as r:
            files = [f for f in json.load(r)["urls"] if f["packagetype"] == "bdist_wheel"]
        hashes = set()
        for platform, tag in PLATFORMS.items():
            mine = [f for f in files if fits(f["filename"], tag)]
            if not mine:
                sys.exit(f"{name} {version} has no wheel for {platform}")
            sizes[platform] += max(f["size"] for f in mine)
            hashes |= {f["digests"]["sha256"] for f in mine}
        lines.append(f"{name}=={version} " + " ".join(f"--hash=sha256:{h}" for h in sorted(hashes)))
    OUT.write_text("\n".join(lines) + "\n")
    for platform, n in sizes.items():
        print(f"{platform}: {len(pins)} packages, {n / 1e6:.1f} MB")


main()
