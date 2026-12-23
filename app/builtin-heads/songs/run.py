#!/usr/bin/env python3
"""Songs, a Head for Chimera: words to a song, sung or instrumental, and words after a song to a new version of it, made
with ACE-Step 1.5 through Chimera's own ComfyUI.

This file is what Chimera runs; it needs the standard library only. --probe says whether it can run here: Chimera installs
its own ComfyUI and the model from Models → Browse → Picture and 3D tools → Songs, and starts it only for a run. A run
goes on as job.py on that ComfyUI's own Python, which has PyAV and numpy.

Environment: CHIMERA_COMFYUI, COMFYUI_URL and OLLAMA_HOST, which Chimera sets.
"""
import json, os, sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import comfy  # noqa: E402  (standard library only)

comfy.FOLDERS["CheckpointLoaderSimple"] = "checkpoints"  # where that loader looks
WORKFLOWS = [os.path.join(HERE, "workflows", w) for w in ("song_api.json", "cover_api.json")]


def probe():
    mine = comfy.own()
    missing = comfy.missing_in(mine, WORKFLOWS) if mine else ["ComfyUI isn't installed: " + comfy.INSTALL]
    if missing:
        return {"have": False, "caps": [], "missing": missing, "comfyui": False, "sandbox": {"read": []}}
    return {"have": True, "caps": ["song-generation"], "missing": [], "comfyui": True,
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
