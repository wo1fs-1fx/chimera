#!/usr/bin/env python3
r"""Hunyuan3D shape Head for Chimera, for PCs with an NVIDIA card (Windows or Linux): one picture in, an
untextured 3D model (GLB) out, made with Hunyuan3D 2.1's shape model on the GPU.

Chimera installs what it needs from Models → Browse → Picture and 3D tools, in
~/chimera-tools/hunyuan3d-win (%USERPROFILE%\chimera-tools\hunyuan3d-win on Windows): Tencent's code (only its hy3dshape part is used), a Python
of its own with PyTorch for CUDA, and the shape model's weights; rembg's background model goes to
~\.u2net. No server: each job starts that Python on job.py, which cuts the object out of its
picture, builds the shape and exits. Texturing isn't installed (game assets don't use it, and it
wants more than a 16 GB card). This file is the part Chimera runs; it needs the standard library only.

Environment: HUNYUAN3D_WIN_DIR (default ~/chimera-tools/hunyuan3d-win), U2NET_HOME (default ~/.u2net)."""
import base64, json, os, queue, random, re, shutil, subprocess, sys, threading, time

TOOL = os.path.expanduser(os.environ.get("HUNYUAN3D_WIN_DIR") or os.path.join("~", "chimera-tools", "hunyuan3d-win"))
REPO = os.path.join(TOOL, "Hunyuan3D-2.1")
WEIGHTS = os.path.join(TOOL, "weights", "Hunyuan3D-2.1")
U2NET = os.path.expanduser(os.environ.get("U2NET_HOME") or os.path.join("~", ".u2net"))
JOB = os.path.join(os.path.dirname(os.path.abspath(__file__)), "job.py")
INSTALL = "Models → Browse → Picture and 3D tools → Install, in Chimera"
TQDM = re.compile(r"(\d+)/(\d+) \[")
# Where each stage sits on the progress bar.
SPANS = {"load": (0.02, 0.10), "cutout": (0.10, 0.14), "shape": (0.14, 0.96)}


def progress(fraction, message):
    sys.stderr.write(json.dumps({"event": "progress", "fraction": max(0.0, min(1.0, fraction)), "message": message}) + "\n")
    sys.stderr.flush()


def clock(s):
    s = int(s)
    return "%dm%02ds" % (s // 60, s % 60) if s >= 60 else "%ds" % s


def venv_python():
    """The tool's own Python: Scripts\\python.exe on Windows, bin/python on Linux."""
    for p in (os.path.join(TOOL, "venv", "Scripts", "python.exe"), os.path.join(TOOL, "venv", "bin", "python")):
        if os.path.isfile(p):
            return p
    return ""


def gpu():
    """What the install found of the NVIDIA card (asset_tools.go writes it), or None."""
    try:
        with open(os.path.join(TOOL, "venv", ".chimera-cuda.json")) as f:
            return json.load(f)
    except (OSError, ValueError):
        return None


def link_dirs(path):
    """The folders a chain of symlinks passes through, ending with the Python install it points at:
    what a sandbox has to let the job read (bubblewrap's on Linux, a Mac's when this Head is tried there; Windows has none)."""
    dirs, p = [], path
    for _ in range(16):
        dirs.append(os.path.dirname(p))
        if not os.path.islink(p):
            break
        t = os.readlink(p)
        p = os.path.normpath(t if os.path.isabs(t) else os.path.join(os.path.dirname(p), t))
    dirs.append(os.path.dirname(os.path.dirname(os.path.realpath(path))))
    return dirs


def probe():
    missing = []
    py = venv_python()
    if not py:
        missing.append("its Python isn't installed: " + INSTALL)
    if not os.path.isfile(os.path.join(REPO, "hy3dshape", "hy3dshape", "pipelines.py")):
        missing.append("Tencent's Hunyuan3D 2.1 code isn't at %s: %s" % (REPO, INSTALL))
    for part in ("hunyuan3d-dit-v2-1", "hunyuan3d-vae-v2-1"):
        if not os.path.isfile(os.path.join(WEIGHTS, part, "model.fp16.ckpt")) or not os.path.isfile(os.path.join(WEIGHTS, part, "config.yaml")):
            missing.append("the shape model (%s) isn't downloaded: %s" % (part, INSTALL))
            break
    if not os.path.isfile(os.path.join(U2NET, "u2net.onnx")):
        missing.append("rembg's background model isn't downloaded: " + INSTALL)
    g = gpu()
    if py and g is not None and not g.get("cuda"):
        missing.append("PyTorch can't use an NVIDIA card on this computer (%s): update the NVIDIA driver, then Install again" % (g.get("why") or "no CUDA device"))
    have = not missing
    reads = [TOOL, U2NET] + (link_dirs(py) if py else [])
    return {"have": have, "caps": ["mesh-gen", "image-to-3d"] if have else [], "missing": missing, "sandbox": {"read": sorted(set(reads))}}


def job_env(cache):
    env = dict(os.environ)  # Windows needs SYSTEMROOT and the rest for Python and CUDA to start at all
    for k in ("PYTHONPATH", "PYTHONHOME", "VIRTUAL_ENV"):
        env.pop(k, None)
    env.update({
        "PYTHONUNBUFFERED": "1", "PYTHONDONTWRITEBYTECODE": "1", "PYTHONNOUSERSITE": "1",
        "HF_HUB_OFFLINE": "1", "TRANSFORMERS_OFFLINE": "1", "HF_HUB_DISABLE_TELEMETRY": "1",
        "HF_HOME": os.path.join(cache, "hf"), "U2NET_HOME": U2NET, "TQDM_MININTERVAL": "2",
        "NUMBA_CACHE_DIR": os.path.join(cache, "numba"),  # rembg -> pymatting compiles with numba
        "PYTORCH_CUDA_ALLOC_CONF": "expandable_segments:True",
    })
    return env


def log_tail(path, n=4000):
    try:
        with open(path, "rb") as f:
            f.seek(0, 2)
            f.seek(max(0, f.tell() - n))
            return f.read().decode("utf-8", "replace").replace("\r", "\n")
    except OSError:
        return ""


def run(req, out_dir):
    p = probe()
    if not p["have"]:
        return {"ok": False, "error": "The 3D shape maker can't run on this computer yet: " + "; ".join(p["missing"]), "retryable": True}, 3
    opts = req.get("options") or {}
    if opts.get("texture"):
        return {"ok": False, "error": "This PC's Hunyuan3D makes untextured shapes only (texturing isn't installed here). Ask again for an untextured mesh.", "retryable": False}, 2
    img = req.get("image") or {}
    if not img.get("data_base64"):
        return {"ok": False, "error": "Attach a picture of one object to make a 3D model of.", "retryable": False}, 2
    data = base64.b64decode(img["data_base64"])
    work = os.path.join(out_dir, ".work")
    os.makedirs(work, exist_ok=True)
    ext = {b"\x89P": ".png", b"\xff\xd8": ".jpg", b"RI": ".webp"}.get(data[:2], ".png")
    source = os.path.join(work, "_input" + ext)
    with open(source, "wb") as f:
        f.write(data)
    base = re.sub(r"[^A-Za-z0-9_-]+", "_", os.path.splitext(os.path.basename(img.get("name") or "model"))[0]).strip("_")[:40] or "model"
    job = {"input": source, "work": work, "repo": REPO, "weights": WEIGHTS, "u2net": U2NET,
           "octree": int(opts.get("octree_resolution", 256)), "steps": int(opts.get("steps", 30)),
           "guidance": float(opts.get("guidance", 5.0)), "seed": int(opts.get("seed", random.randint(0, 2**31 - 8))),
           "remove_bg": bool(opts.get("remove_background", True))}
    cache = os.environ.get("CHIMERA_CACHE") or os.path.join(work, "cache")
    env = job_env(cache)
    for k in ("HF_HOME", "NUMBA_CACHE_DIR"):
        os.makedirs(env[k], exist_ok=True)
    logpath = os.path.join(work, "job.log")
    progress(0.02, "Loading Hunyuan3D 2.1")
    t0 = time.time()
    done, failure, stage = None, None, "load"
    events = queue.Queue()
    with open(logpath, "wb") as log:
        proc = subprocess.Popen([venv_python(), "-u", JOB], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=log,
                                cwd=work, env=env, creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
        proc.stdin.write(json.dumps(job).encode())
        proc.stdin.close()

        def read():  # its events, a line each, while the main loop also reads the log's progress bar
            for raw in proc.stdout:
                events.put(raw)
            events.put(None)

        threading.Thread(target=read, daemon=True).start()
        last, ended = 0.0, False
        while not ended:
            try:
                raw = events.get(timeout=1)
            except queue.Empty:
                raw = b""
            if raw is None:
                ended = True
            elif raw:
                try:
                    ev = json.loads(raw.decode("utf-8", "replace"))
                except ValueError:
                    ev = {}
                if "stage" in ev:
                    stage = ev["stage"]
                    a, _ = SPANS.get(stage, (0.5, 0.5))
                    progress(a, {"load": "Loading Hunyuan3D 2.1", "cutout": "Cutting the object out of its background",
                                 "shape": "Building the shape"}.get(stage, stage))
                elif "done" in ev:
                    done = ev["done"]
                elif "error" in ev:
                    failure = ev
            if stage == "shape" and time.time() - last >= 3:
                last = time.time()
                bars = [(int(a), int(b)) for a, b in TQDM.findall(log_tail(logpath)) if int(b) > 0]
                if bars:
                    k, n = bars[-1]
                    a, b = SPANS["shape"]
                    progress(a + (b - a) * k / float(n), "Building the shape, step %d of %d (%s so far)" % (k, n, clock(time.time() - t0)))
        code = proc.wait()
    tail = log_tail(logpath)
    try:
        os.makedirs(cache, exist_ok=True)
        shutil.copyfile(logpath, os.path.join(cache, "last-job.log"))
    except OSError:
        pass
    if failure or code != 0 or not done or not os.path.isfile(done.get("glb", "")):
        if failure and failure.get("bad_input"):
            return {"ok": False, "error": failure["error"], "retryable": False}, 2
        if (failure and failure.get("oom")) or "out of memory" in tail.lower():
            return {"ok": False, "error": "Hunyuan3D ran out of memory on the graphics card. Close other programs using it (or let Ollama unload its models) and ask again.", "retryable": True}, 1
        lines = [line for line in tail.splitlines() if line.strip() and not TQDM.search(line)][-10:]
        why = failure["error"] if failure else "it stopped (exit %s) without a model" % code
        return {"ok": False, "error": "Hunyuan3D: %s. Last lines of its log:\n%s" % (why, "\n".join(lines)), "retryable": False}, 1
    name = "%s_mesh.glb" % base
    shutil.move(done["glb"], os.path.join(out_dir, name))
    size = os.path.getsize(os.path.join(out_dir, name))
    shutil.rmtree(work, ignore_errors=True)
    g = gpu() or {}
    progress(1.0, "Done")
    summary = "Hunyuan3D 2.1 made %s (%.1f MB, %s faces, untextured) in %s: %d steps at octree %d, seed %d%s." % (
        name, size / 1e6, "{:,}".format(int(done.get("faces", 0))), clock(time.time() - t0), job["steps"], job["octree"], job["seed"],
        ", on " + g["name"] if g.get("name") else "")
    return {"ok": True, "summary": summary, "files": [{"path": name}]}, 0


def main():
    if sys.argv[1:2] == ["--probe"]:
        print(json.dumps(probe()))
        return 0
    out_dir = sys.argv[1] if len(sys.argv) > 1 else os.environ.get("CHIMERA_OUT", ".")
    try:
        req = json.load(sys.stdin)
    except Exception as e:
        print(json.dumps({"ok": False, "error": "bad input: %s" % e}))
        return 2
    try:
        result, code = run(req, out_dir)
    except Exception as e:
        result, code = {"ok": False, "error": "%s: %s" % (type(e).__name__, e), "retryable": False}, 1
    print(json.dumps(result))
    return code


if __name__ == "__main__":
    sys.exit(main())
