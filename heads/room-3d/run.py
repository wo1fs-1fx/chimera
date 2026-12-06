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

Environment: COMFYUI_URL (default http://127.0.0.1:8188), OLLAMA_HOST (default 127.0.0.1:11434),
ROOM3D_VISION (a vision model in Ollama; default qwen3.5:9b, else any with vision), ROOM3D_BLENDER,
ROOM3D_PYTHON (default ~/.local/share/comfyui/venv/bin/python).
"""
import glob, json, os, re, subprocess, sys, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import comfy  # noqa: E402  (standard library only)

PY = os.environ.get("ROOM3D_PYTHON") or os.path.expanduser("~/.local/share/comfyui/venv/bin/python")
WORKFLOWS = {"depth": "depth_api.json", "isolate": "klein_edit_api.json", "make": "image_to_3d_api.json", "words": "concept_api.json"}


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
    return "", "no model in Ollama can read pictures (get qwen3.5:9b: ollama pull qwen3.5:9b)"


def link_dirs(path):
    """The folders a chain of symlinks passes through, ending with the real Python install it points at (a uv venv's
    python links to uv's own Python, which macOS's sandbox must be allowed to read; bubblewrap makes the links again)."""
    dirs, p = [], os.path.abspath(path)
    for _ in range(16):
        dirs.append(os.path.dirname(p))
        if not os.path.islink(p):
            break
        t = os.readlink(p)
        p = os.path.normpath(t if os.path.isabs(t) else os.path.join(os.path.dirname(p), t))
    real = os.path.realpath(path)
    dirs.append(os.path.dirname(os.path.dirname(real)))  # .../cpython-3.12.x/bin/python3.12 -> .../cpython-3.12.x
    return dirs


def mps_fix_loaded():
    """Whether ComfyUI has chimera_mps_fixes (comfyui/chimera_mps_fixes here): its do-nothing node says so."""
    try:
        return bool(comfy.get_json("/object_info/ChimeraMPSConv3dFix", timeout=10).get("ChimeraMPSConv3dFix"))
    except Exception:
        return False


def missing_for(name):
    """What a workflow needs that ComfyUI here lacks: its node types and the model files its loaders name."""
    with open(os.path.join(HERE, "workflows", WORKFLOWS[name])) as f:
        wf = json.load(f)
    wf.pop("_chimera", None)
    missing, infos = [], {}
    for node in wf.values():
        cls = node["class_type"]
        if cls not in infos:
            try:
                infos[cls] = comfy.get_json("/object_info/" + cls, timeout=10).get(cls)
            except Exception:
                infos[cls] = None
        info = infos[cls]
        if not info:
            missing.append("ComfyUI has no %s node (update ComfyUI to v0.47 or later)" % cls)
            continue
        req = (info.get("input") or {}).get("required") or {}
        for k, v in node["inputs"].items():
            spec = req.get(k)
            if isinstance(v, str) and v.endswith(".safetensors") and spec and isinstance(spec[0], list) and v not in spec[0]:
                missing.append("the model file %s isn't in ComfyUI's models folder" % v)
    return sorted(set(missing))


def probe():
    missing, reads = [], []
    if not comfy.up():
        missing.append("ComfyUI isn't answering at %s. Start ComfyUI, or set COMFYUI_URL." % comfy.URL)
    else:
        for name in ("depth", "isolate", "make"):
            missing += missing_for(name)
        if sys.platform == "darwin" and not mps_fix_loaded():
            missing.append("ComfyUI on this Mac lacks Chimera's fix for 3D convolutions on Apple's GPU, without which "
                           "TRELLIS.2 makes no shapes: run install.sh (it puts chimera_mps_fixes into ComfyUI's "
                           "custom_nodes), then restart ComfyUI")
    model, why = vision_model()
    if not model:
        missing.append(why)
    b = blender()
    if not b:
        missing.append("Blender isn't installed (looked in ~/Downloads/blender-*-linux-*, /opt, /usr/bin and /Applications; or set ROOM3D_BLENDER)")
    else:
        real = os.path.realpath(b)
        app = real.split("/Contents/MacOS/")[0] if "/Contents/MacOS/" in real else ""
        reads.append(app or os.path.dirname(real))  # on macOS the whole Blender.app (its Resources too)
    if not os.path.isfile(PY):
        missing.append("no Python with Pillow and numpy at %s (set ROOM3D_PYTHON)" % PY)
    else:
        ok = subprocess.run([PY, "-c", "import PIL, numpy"], capture_output=True, timeout=60).returncode == 0
        if not ok:
            missing.append("%s has no Pillow or numpy" % PY)
        reads.append(os.path.dirname(os.path.dirname(os.path.abspath(PY))))  # the venv folder, not its python's target
        reads += [d for d in link_dirs(PY) if d not in reads]  # and the Python it links to (macOS's sandbox needs it)
    caps = [] if missing else ["scene-reconstruction", "room-to-3d", "scene-to-3d"]
    return {"have": not missing, "caps": caps, "missing": missing, "sandbox": {"read": reads}}


def main():
    if sys.argv[1:2] == ["--probe"]:
        print(json.dumps(probe()))
        return 0
    if not os.path.isfile(PY):
        print(json.dumps({"ok": False, "error": "No Python with Pillow and numpy at %s (set ROOM3D_PYTHON)." % PY, "retryable": False}))
        return 3
    b = blender()
    env = dict(os.environ, ROOM3D_BLENDER_FOUND=b, ROOM3D_OLLAMA=ollama_url())
    os.execve(PY, [PY, os.path.join(HERE, "pipeline.py")] + sys.argv[1:], env)


if __name__ == "__main__":
    sys.exit(main())
