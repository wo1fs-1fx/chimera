#!/usr/bin/env python3
"""TRELLIS.2 Head for Chimera: a picture of one object in, a textured 3D model (GLB) out, made through ComfyUI.

This file is what Chimera runs; it needs the standard library only. --probe says whether it can run here: on Chimera's
own ComfyUI, which Chimera installs from Models → Browse → Picture and 3D tools and starts only for a run, or on one the
person runs themselves (comfy.py). A run goes on as job.py on that ComfyUI's own Python, which has Pillow and numpy.

Environment: CHIMERA_COMFYUI and COMFYUI_URL (Chimera sets them for its own ComfyUI), COMFYUI_URL (the person's, default
http://127.0.0.1:8188), TRELLIS3D_PYTHON (a Python with Pillow and numpy, for a ComfyUI of the person's own).
"""
import json, os, sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import comfy  # noqa: E402  (standard library only)

PYTHON = os.path.expanduser(os.environ.get("TRELLIS3D_PYTHON") or "")
WORKFLOWS = [os.path.join(HERE, "workflows", w) for w in ("cutout_api.json", "model_api.json")]


def probe():
    c = comfy.look(WORKFLOWS, PYTHON)
    have = not c["missing"]
    return {"have": have, "caps": ["textured-model"] if have else [], "missing": c["missing"], "comfyui": c["own"],
            "sandbox": {"read": sorted(set(c["read"]))}}


def main():
    if sys.argv[1:2] == ["--probe"]:
        print(json.dumps(probe()))
        return 0
    py = comfy.run_python(PYTHON)
    if not py:
        print(json.dumps({"ok": False, "error": "There's no ComfyUI for this on this computer: " + comfy.INSTALL + ".", "retryable": True}))
        return 3
    comfy.hand_over(py, os.path.join(HERE, "job.py"), sys.argv[1:])


if __name__ == "__main__":
    sys.exit(main())
