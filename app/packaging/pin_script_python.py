#!/usr/bin/env python3
"""Writes the lists of packages that Pythons made by Chimera get, each package with the hashes of its wheels for the
computers the list is for:

    app/script_python.txt          its own Python for scripts (script_python.go)
    app/asset_tools_chimera3d.txt  Chimera3D's (asset_tools_chimera3d.go)

    python3 app/packaging/pin_script_python.py <the list's name> [a date: nothing newer than it, such as 2026-11-30]

It needs uv on the PATH, and asks pypi.org. Run it to bring a list up to date, then try it: the tests in
script_python_test.go and asset_tools_chimera3d_test.go say how.
"""
import json
import pathlib
import re
import subprocess
import sys
import tempfile
import urllib.request

MAC = {"aarch64-apple-darwin": r"macosx_\d+_\d+_(arm64|universal2)"}
LINUX = {"x86_64-unknown-linux-gnu": r"manylinux[\w.]*_x86_64"}
WINDOWS = {"x86_64-pc-windows-msvc": r"win_amd64"}
LISTS = {
    "script_python": (["pillow", "numpy", "pandas", "matplotlib", "openpyxl", "python-docx", "python-pptx", "pypdf", "reportlab"], MAC | LINUX),
    # its requirements.txt without onnxruntime, which only its photo to 3D uses
    "asset_tools_chimera3d": (["numpy", "pillow", "fonttools", "brotli"], MAC | LINUX | WINDOWS),
}
PYTHON = "3.12"
APP = pathlib.Path(__file__).resolve().parent.parent


def resolve(names, platform, newest):
    with tempfile.TemporaryDirectory() as d:
        wanted = pathlib.Path(d) / "in.txt"
        wanted.write_text("\n".join(names) + "\n")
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
    if len(sys.argv) < 2 or sys.argv[1] not in LISTS:
        sys.exit("which list: " + " or ".join(LISTS))
    names, platforms = LISTS[sys.argv[1]]
    newest = sys.argv[2] if len(sys.argv) > 2 else ""
    pins = {}
    for platform in platforms:
        for name, version in resolve(names, platform, newest).items():
            if pins.setdefault(name, version) != version:
                sys.exit(f"{name}: {pins[name]} on one platform, {version} on another")
    lines, sizes = [], dict.fromkeys(platforms, 0)
    for name, version in sorted(pins.items()):
        with urllib.request.urlopen(f"https://pypi.org/pypi/{name}/{version}/json") as r:
            files = [f for f in json.load(r)["urls"] if f["packagetype"] == "bdist_wheel"]
        hashes = set()
        for platform, tag in platforms.items():
            mine = [f for f in files if fits(f["filename"], tag)]
            if not mine:
                sys.exit(f"{name} {version} has no wheel for {platform}")
            sizes[platform] += max(f["size"] for f in mine)
            hashes |= {f["digests"]["sha256"] for f in mine}
        lines.append(f"{name}=={version} " + " ".join(f"--hash=sha256:{h}" for h in sorted(hashes)))
    (APP / (sys.argv[1] + ".txt")).write_text("\n".join(lines) + "\n")
    for platform, n in sizes.items():
        print(f"{platform}: {len(pins)} packages, {n / 1e6:.1f} MB")


main()
