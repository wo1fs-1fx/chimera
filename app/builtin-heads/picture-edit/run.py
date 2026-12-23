#!/usr/bin/env python3
"""Changing a picture, a Head for Chimera: a picture and what should be different in it ("make it night", "remove the
lamp") in, the changed picture out, made with FLUX.2 klein 4B through Chimera's own ComfyUI.

This file is what Chimera runs; it needs the standard library only. --probe says whether it can run here: Chimera installs
its own ComfyUI and the model from Models → Browse → Picture and 3D tools → Changing a picture, and starts it only for a
run. A run goes on as job.py on that ComfyUI's own Python, which has Pillow and numpy.

Environment: CHIMERA_COMFYUI and COMFYUI_URL, which Chimera sets.
"""
import json, os, sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import comfy  # noqa: E402  (standard library only)

WORKFLOWS = [os.path.join(HERE, "workflows", w) for w in ("words_api.json", "edit_api.json")]


def probe():
    mine = comfy.own()
    missing = comfy.missing_in(mine, WORKFLOWS) if mine else ["ComfyUI isn't installed: " + comfy.INSTALL]
    if missing:
        return {"have": False, "caps": [], "missing": missing, "comfyui": False, "sandbox": {"read": []}}
    # "image-edit" puts it before the Heads that can only draw when words ask for a change to a picture
    return {"have": True, "caps": ["image-edit"], "missing": [], "comfyui": True,
            "sandbox": {"read": sorted(set([mine] + comfy.link_dirs(comfy.venv_python(mine))))}}


def main():
    if sys.argv[1:2] == ["--probe"]:
        print(json.dumps(probe()))
        return 0
    py = comfy.venv_python(comfy.own()) if comfy.own() else ""
    if not py:
        print(json.dumps({"ok": False, "error": "There's no ComfyUI for this on this computer: " + comfy.INSTALL + ".", "retryable": True}))
        return 3
    comfy.hand_over(py, os.path.join(HERE, "job.py"), sys.argv[1:])


if __name__ == "__main__":
    sys.exit(main())
