#!/usr/bin/env python3
"""3D scene Head for Chimera: a picture of a room or any other scene in, a 3D scene of its objects out.

Hydra's way (plan, split, work, combine) inside one Head, all on this computer:
  plan     a vision model in Ollama (qwen3.5:9b, or qwen3.8:27b) lists the objects in the picture, with boxes and
           sizes, and says whether it's indoors
  measure  MoGe-2 in ComfyUI turns the picture into a 3D surface in metres (camera, floor or ground, walls)
  split    each object is cut from the picture; FLUX.2 klein keeps only it and fills in hidden parts
  work     Pixal3D + TRELLIS.2 in ComfyUI make each one a textured 3D object
  combine  Blender thins every object to a game budget, puts each where the picture shows it, builds the
           room (indoors) or the ground, the far background and the sky from the picture (outdoors), renders it
           in EEVEE and saves one GLB of the whole scene (and a .blend in the cache)

This file is what Chimera runs. --probe checks the parts with the standard library only (it runs outside
the sandbox, so it also finds Blender and the Python to unlock for the run). A run hands over to
pipeline.py on ComfyUI's own venv Python, which has Pillow and numpy.

Its ComfyUI is Chimera's own, once Models → Browse → Picture and 3D tools has installed it (3D scenes from a
picture), else one the person runs themselves (comfy.py).

Environment: CHIMERA_COMFYUI and COMFYUI_URL (Chimera sets them for its own ComfyUI), COMFYUI_URL (the person's,
default http://127.0.0.1:8188), OLLAMA_HOST (default 127.0.0.1:11434), ROOM3D_VISION (a vision model in Ollama;
default qwen3.5:9b, else any with vision), ROOM3D_BLENDER, ROOM3D_PYTHON (a Python with Pillow and numpy, for a
ComfyUI of the person's own; default ~/.local/share/comfyui/venv/bin/python).
"""
import glob, json, os, re, sys, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import comfy  # noqa: E402  (standard library only)

PYTHON = os.path.expanduser(os.environ.get("ROOM3D_PYTHON") or "")
# The last one draws what's too small in the picture from its words: a ComfyUI of the person's own may do without it.
WORKFLOWS = [os.path.join(HERE, "workflows", w) for w in ("depth_api.json", "klein_edit_api.json", "image_to_3d_api.json", "concept_api.json")]


def ollama_url():
    h = (os.environ.get("OLLAMA_HOST") or "127.0.0.1:11434").strip()
    if not h.startswith("http"):
        h = "http://" + h
    return h.rstrip("/")


def blender_version(path):
    """Blender's version from where it's installed: Info.plist in a macOS app, the folder name of a Linux tarball."""
    real = os.path.realpath(path)
    v = ""
    if "/Contents/MacOS/" in real:
        try:
            import plistlib
            with open(real.split("/Contents/MacOS/")[0] + "/Contents/Info.plist", "rb") as f:
                v = plistlib.load(f).get("CFBundleShortVersionString", "")
        except Exception:
            v = ""
    else:
        m = re.search(r"blender-(\d+(?:\.\d+)*)", real)
        v = m.group(1) if m else ""
    return tuple(int(x) for x in re.findall(r"\d+", v)[:3])


def blender():
    """ROOM3D_BLENDER or Chimera's own Blender first; else the newest installed one (by version, not by name:
    a Mac can have Blender.app 5.0 beside "Blender 3.app" 5.2)."""
    for p in (os.environ.get("ROOM3D_BLENDER") or "", os.environ.get("CHIMERA_BLENDER") or ""):
        if p and os.path.isfile(p) and os.access(p, os.X_OK):
            return p
    found = glob.glob(os.path.expanduser("~/Downloads/blender-*-linux-*/blender")) + glob.glob("/opt/blender*/blender")
    for apps in ("/Applications", os.path.expanduser("~/Applications")):  # macOS
        found += glob.glob(apps + "/Blender*.app/Contents/MacOS/Blender")
    found = [p for p in found if os.path.isfile(p) and os.access(p, os.X_OK)]
    if found:
        return max(found, key=blender_version)
    for p in ("/usr/bin/blender", "/snap/bin/blender", "/usr/local/bin/blender"):
        if os.path.isfile(p) and os.access(p, os.X_OK):
            return p
    return ""


def vision_model():
    """A model in Ollama that reads pictures: ROOM3D_VISION, else qwen3.5:9b, else qwen3.8:27b (a Mac Studio's; it boxed
    a winter landscape's castle, trees, stairs and rocks well), else another Qwen with vision (the plan asks for boxes in
    Qwen's 0-1000 form), else any model with vision."""
    try:
        with urllib.request.urlopen(ollama_url() + "/api/tags", timeout=5) as r:
            names = [m["name"] for m in json.load(r).get("models", [])]
    except Exception:
        return "", "Ollama isn't answering at %s" % ollama_url()
    want = [os.environ.get("ROOM3D_VISION") or "", "qwen3.5:9b", "qwen3.8:27b"] + [n for n in names if "qwen" in n.lower()] + names
    for name in [n for n in want if n]:
        if name not in names:
            continue
        try:
            req = urllib.request.Request(ollama_url() + "/api/show", json.dumps({"model": name}).encode(), {"Content-Type": "application/json"})
            with urllib.request.urlopen(req, timeout=10) as r:
                if "vision" in (json.load(r).get("capabilities") or []):
                    return name, ""
        except Exception:
            continue
    return "", "no model in Ollama can read pictures yet: get qwen3.5:9b (Models → Browse, in Chimera)"


def probe():
    c = comfy.look(WORKFLOWS, PYTHON, WORKFLOWS[:3])
    missing, reads = list(c["missing"]), list(c["read"])
    model, why = vision_model()
    if not model:
        missing.append(why)
    b = blender()
    if not b:
        missing.append("Blender isn't installed (Models → Browse → Picture and 3D tools has it; or set ROOM3D_BLENDER)")
    else:
        real = os.path.realpath(b)
        app = real.split("/Contents/MacOS/")[0] if "/Contents/MacOS/" in real else ""
        reads.append(app or os.path.dirname(real))  # on macOS the whole Blender.app (its Resources too)
    caps = [] if missing else ["scene-reconstruction", "room-to-3d", "scene-to-3d"]
    return {"have": not missing, "caps": caps, "missing": missing, "comfyui": c["own"], "sandbox": {"read": sorted(set(reads))}}


def main():
    if sys.argv[1:2] == ["--probe"]:
        print(json.dumps(probe()))
        return 0
    py = comfy.run_python(PYTHON)
    if not py:
        print(json.dumps({"ok": False, "error": "There's no ComfyUI for this on this computer: " + comfy.INSTALL + ".", "retryable": True}))
        return 3
    env = dict(os.environ, ROOM3D_BLENDER_FOUND=blender(), ROOM3D_OLLAMA=ollama_url())
    comfy.hand_over(py, os.path.join(HERE, "pipeline.py"), sys.argv[1:], env)


if __name__ == "__main__":
    sys.exit(main())
