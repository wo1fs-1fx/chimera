"""A small ComfyUI client for Chimera's Heads that make 3D with it (standard library only; trellis-3d and room-3d
carry the same file).

Which ComfyUI: Chimera's own, when it's installed (Models → Browse → Picture and 3D tools). Chimera gives its folder
as CHIMERA_COMFYUI. It isn't running while a Head is only asked whether it can run here (--probe), so what it has is
read from its folder; a Head that answers "comfyui": true gets it started for the run, at COMFYUI_URL. Without it, a
ComfyUI the person runs themselves, at COMFYUI_URL or http://127.0.0.1:8188, as before Chimera had one.

The calls: POST /upload/image, POST /prompt, GET /history/<id>, GET /view, and the WebSocket /ws, which says how far
a job is.
"""
import base64, json, os, random, socket, struct, subprocess, sys, threading, time, urllib.error, urllib.parse, urllib.request

URL = (os.environ.get("COMFYUI_URL") or "http://127.0.0.1:8188").rstrip("/")
CLIENT = os.environ.get("CHIMERA_COMFYUI_CLIENT") or "chimera-%d-%x" % (os.getpid(), random.getrandbits(32))
INSTALL = "Models → Browse → Picture and 3D tools → Install, in Chimera"

# Where ComfyUI keeps the file each of its loaders names.
FOLDERS = {"UNETLoader": "diffusion_models", "CLIPLoader": "text_encoders", "VAELoader": "vae", "CLIPVisionLoader": "clip_vision",
           "LoadBackgroundRemovalModel": "background_removal", "LoadMoGeModel": "geometry_estimation"}

_open = urllib.request.build_opener(urllib.request.ProxyHandler({})).open  # it's on this computer: never through a proxy

PROMPT = ""   # this Head's job in ComfyUI, while it's there
NOW = {"node": "", "step": 0, "steps": 0}  # the node at work in it, and its own progress


class Gone(RuntimeError):
    """ComfyUI went away in the middle of a job."""


# ---------- which ComfyUI, and what it has ----------

def own():
    """The folder of Chimera's own ComfyUI ("" when Chimera gave none)."""
    d = os.environ.get("CHIMERA_COMFYUI") or ""
    return d if d and os.path.isfile(os.path.join(d, "ComfyUI", "main.py")) else ""


def venv_python(folder):
    """The Python of a folder's venv: Scripts\\python.exe on Windows, bin/python elsewhere."""
    for venv in ("venv", ".venv"):
        for p in (os.path.join(folder, venv, "Scripts", "python.exe"), os.path.join(folder, venv, "bin", "python")):
            if os.path.isfile(p):
                return p
    return ""


def their_python():
    """The Python of a ComfyUI the person set up themselves, where it's usually put."""
    for d in ("~/.local/share/comfyui", "~/ComfyUI", "~/Documents/ComfyUI", "~/comfyui"):
        p = venv_python(os.path.expanduser(d))
        if p:
            return p
    return ""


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


def load_workflow(path):
    """A workflow in ComfyUI's API format, and the notes kept in it under _chimera."""
    with open(path, encoding="utf-8") as f:
        wf = json.load(f)
    return wf, (wf.pop("_chimera", None) or {})


def missing_in(folder, workflows):
    """What Chimera's own ComfyUI, in that folder, lacks for these workflows: read from the disk, as it may not run now."""
    missing, files = [], set()
    for path in workflows:
        wf, _ = load_workflow(path)
        for node in wf.values():
            for v in node["inputs"].values():
                if isinstance(v, str) and v.endswith(".safetensors") and node["class_type"] in FOLDERS:
                    files.add((FOLDERS[node["class_type"]], v))
    gone = sorted(f for d, f in files if not os.path.isfile(os.path.join(folder, "models", d, f)))
    if gone:
        missing.append("%d of its %d model files (%s) %s downloaded yet: %s"
                       % (len(gone), len(files), ", ".join(gone[:3]) + (", …" if len(gone) > 3 else ""), "isn't" if len(gone) == 1 else "aren't", INSTALL))
    if not venv_python(folder):
        missing.append("ComfyUI's Python isn't installed: " + INSTALL)
    if sys.platform == "darwin" and not os.path.isfile(os.path.join(folder, "ComfyUI", "custom_nodes", "chimera_mps_fixes", "__init__.py")):
        missing.append("ComfyUI lacks Chimera's fix for 3D convolutions on Apple's GPU: " + INSTALL)
    return missing


def missing_at(workflows):
    """What the ComfyUI that answers at URL lacks for these workflows: its node types and the model files its loaders name."""
    missing, infos = [], {}
    for path in workflows:
        wf, _ = load_workflow(path)
        for node in wf.values():
            cls = node["class_type"]
            if cls not in infos:
                try:
                    infos[cls] = get_json("/object_info/" + cls, timeout=10).get(cls)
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
    if sys.platform == "darwin" and not missing:
        try:
            fixed = bool(get_json("/object_info/ChimeraMPSConv3dFix", timeout=10).get("ChimeraMPSConv3dFix"))
        except Exception:
            fixed = False
        if not fixed:
            missing.append("ComfyUI on this Mac lacks Chimera's fix for 3D convolutions on Apple's GPU, without which "
                           "TRELLIS.2 makes no shapes: put the room-3d Head's comfyui/chimera_mps_fixes into ComfyUI's "
                           "custom_nodes, then restart ComfyUI")
    return sorted(set(missing))


def look(workflows, python="", at_least=None):
    """Which ComfyUI can run these workflows here, for a Head's probe: {"own": it's Chimera's, "python": one with Pillow
    and numpy, "missing": what's missing ([] when it can run), "read": the folders a run needs}. For a ComfyUI of the
    person's own: python is their choice of one, and at_least the workflows it must have, where the Head can do without
    the others."""
    mine, lacks = own(), []
    if mine:
        lacks = missing_in(mine, workflows)
        if not lacks:
            py = venv_python(mine)
            return {"own": True, "python": py, "missing": [], "read": [mine] + link_dirs(py)}
    if up():
        py = python or their_python()
        theirs = missing_at(at_least or workflows)
        if not py or not os.path.isfile(py):
            theirs.append("no Python with Pillow and numpy for it (looked in ComfyUI's usual folders)")
        elif subprocess.run([py, "-c", "import PIL, numpy"], capture_output=True, timeout=60).returncode != 0:
            theirs.append("%s has no Pillow or numpy" % py)
        if not theirs or not mine:
            venv = os.path.dirname(os.path.dirname(os.path.abspath(py))) if py else ""
            return {"own": False, "python": py, "missing": theirs, "read": [d for d in [venv] + (link_dirs(py) if py else []) if d]}
    if not mine:
        lacks = ["ComfyUI isn't installed: %s (or start your own at %s)" % (INSTALL, URL)]
    return {"own": bool(mine), "python": "", "missing": lacks, "read": []}


def run_python(python=""):
    """The Python for a run: Chimera's own ComfyUI's when this run is on it, else the person's."""
    return (venv_python(own()) if own() else "") or python or their_python()


def hand_over(python, script, argv, env=None):
    """Goes on as another script on that Python: in place of this one where the system can, else beside it (Windows,
    whose exec leaves the caller thinking it ended)."""
    env = dict(os.environ if env is None else env)
    cmd = [python, script] + list(argv)
    if os.name != "nt":
        os.execve(python, cmd, env)
    # Its input and output have to be named: started without a window, it would get those of a hidden one of its own
    # instead of these, and wait there for its job.
    sys.exit(subprocess.call(cmd, env=env, stdin=sys.stdin, stdout=sys.stdout, stderr=sys.stderr,
                             creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0)))


# ---------- talking to it ----------

def _get(path, timeout=30):
    with _open(URL + path, timeout=timeout) as r:
        return r.read()


def get_json(path, timeout=30):
    return json.loads(_get(path, timeout).decode())


def post_json(path, body, timeout=60):
    req = urllib.request.Request(URL + path, json.dumps(body).encode(), {"Content-Type": "application/json"})
    with _open(req, timeout=timeout) as r:
        raw = r.read().decode()
        return json.loads(raw) if raw.strip() else {}


def up():
    try:
        get_json("/system_stats", timeout=5)
        return True
    except Exception:
        return False


def upload(data, name):
    """Puts a picture in ComfyUI's input folder; returns the name to give LoadImage."""
    boundary = "----chimera%x" % random.getrandbits(64)
    body = b"".join([
        ("--%s\r\nContent-Disposition: form-data; name=\"image\"; filename=\"%s\"\r\n"
         "Content-Type: application/octet-stream\r\n\r\n" % (boundary, name)).encode(),
        data,
        ("\r\n--%s\r\nContent-Disposition: form-data; name=\"overwrite\"\r\n\r\ntrue\r\n--%s--\r\n" % (boundary, boundary)).encode(),
    ])
    req = urllib.request.Request(URL + "/upload/image", body, {"Content-Type": "multipart/form-data; boundary=" + boundary})
    try:
        with _open(req, timeout=120) as r:
            res = json.loads(r.read().decode())
    except urllib.error.URLError as e:
        if _refused(e):
            raise Gone("ComfyUI isn't there any more")
        raise
    return (res.get("subfolder") + "/" if res.get("subfolder") else "") + res["name"]


def run(workflow, label="ComfyUI", timeout_s=1800, on_wait=None):
    """Queues a workflow and waits for it; returns (outputs, seconds). on_wait(seconds) is called while it runs, for
    progress (NOW says which node is at work, and how far)."""
    global PROMPT
    NOW.update(node="", step=0, steps=0)
    ws = _follow()
    try:
        try:
            q = post_json("/prompt", {"prompt": workflow, "client_id": CLIENT}, timeout=120)
        except urllib.error.HTTPError as e:
            raise RuntimeError("ComfyUI refused the workflow: %s" % e.read().decode(errors="replace")[:800])
        except urllib.error.URLError as e:
            if _refused(e):
                raise Gone("ComfyUI isn't there any more")
            raise
        PROMPT = pid = q["prompt_id"]
        t0, refused = time.time(), 0
        while True:
            time.sleep(0.5)
            try:
                hist = get_json("/history/" + pid, timeout=60)
                refused = 0
            except Exception as e:
                hist = {}
                # Slow to answer in the middle of a big step is one thing; nothing listening there any more is another.
                refused = refused + 1 if _refused(e) else 0
                if refused >= 4:
                    raise Gone("ComfyUI stopped in the middle of the job")
            if pid in hist:
                break
            if on_wait:
                on_wait(time.time() - t0)
            if time.time() - t0 > timeout_s:
                interrupt()
                raise RuntimeError("%s took longer than %d minutes" % (label, timeout_s // 60))
    finally:
        PROMPT = ""
        if ws:
            try:
                ws.close()
            except OSError:
                pass
    st = hist[pid].get("status", {})
    if st.get("status_str") == "error":
        detail = ""
        for m in st.get("messages", []):
            if m and m[0] == "execution_error":
                e = m[1] or {}
                detail = "%s: %s" % (e.get("node_type", "?"), (e.get("exception_message") or "").strip()[:400])
            elif m and m[0] == "execution_interrupted":
                detail = "it was stopped"
        raise RuntimeError("%s failed in ComfyUI: %s" % (label, detail or json.dumps(st.get("messages"))[:400]))
    return hist[pid].get("outputs", {}), time.time() - t0


def _refused(e):
    return isinstance(getattr(e, "reason", e), (ConnectionRefusedError, ConnectionResetError))


def _follow():
    """Listens to ComfyUI's WebSocket for this Head's jobs, keeping NOW up to date. None when it won't: the job runs all
    the same, only its steps aren't shown."""
    u = urllib.parse.urlsplit(URL)
    try:
        s = socket.create_connection((u.hostname, u.port or 80), timeout=10)
        s.sendall(("GET /ws?clientId=%s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"
                   "Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n"
                   % (urllib.parse.quote(CLIENT), u.netloc, base64.b64encode(os.urandom(16)).decode())).encode())
        f = s.makefile("rb")
        if b" 101 " not in f.readline(4096):
            s.close()
            return None
        while f.readline(8192).strip():  # the rest of its headers
            pass
        s.settimeout(None)
    except OSError:
        return None
    threading.Thread(target=_listen, args=(s, f), daemon=True).start()
    return s


def _listen(s, f):
    try:
        while True:
            head = f.read(2)
            if len(head) < 2:
                return
            kind, n = head[0] & 15, head[1] & 127
            if n > 125:
                n = struct.unpack(">H", f.read(2))[0] if n == 126 else struct.unpack(">Q", f.read(8))[0]
            data = f.read(n)
            if len(data) < n or kind == 8:
                return
            if kind == 9:  # a ping: its pong, masked as a client's has to be
                s.sendall(bytes([0x8A, 0x80 | len(data)]) + b"\0\0\0\0" + data)
            if kind != 1:
                continue
            m = json.loads(data.decode("utf-8", "replace"))
            d = m.get("data") or {}
            if m.get("type") == "executing" and d.get("node"):
                NOW.update(node=str(d["node"]), step=0, steps=0)
            elif m.get("type") == "progress":
                NOW.update(node=str(d.get("node") or NOW["node"]), step=int(d.get("value") or 0), steps=int(d.get("max") or 0))
    except (OSError, ValueError, struct.error):
        return


def files(outputs, exts):
    """The files a finished workflow saved with these extensions, in node order."""
    out = []

    def walk(v):
        if isinstance(v, dict):
            if isinstance(v.get("filename"), str) and v["filename"].lower().endswith(exts):
                out.append(v)
            for x in v.values():
                walk(x)
        elif isinstance(v, list):
            for x in v:
                walk(x)
    walk(outputs)
    return out


def texts(outputs, node_id):
    """What a PreviewAny node showed (its 'text' list)."""
    ui = outputs.get(node_id) or {}
    return ui.get("text") or []


def fetch(f):
    qs = urllib.parse.urlencode({"filename": f["filename"], "subfolder": f.get("subfolder", ""), "type": f.get("type", "output")})
    return _get("/view?" + qs, timeout=300)


def interrupt():
    """Stops this Head's own job in ComfyUI, running or waiting, and nobody else's (when the Head is cancelled)."""
    if not PROMPT:
        return
    for path, body in (("/queue", {"delete": [PROMPT]}), ("/interrupt", {"prompt_id": PROMPT})):
        try:
            post_json(path, body, timeout=10)
        except Exception:
            pass


def busy():
    """Whether ComfyUI has a job at work or waiting, anyone's."""
    try:
        q = get_json("/queue", timeout=10)
        return bool(q.get("queue_running") or q.get("queue_pending"))
    except Exception:
        return False


def free():
    """Unloads ComfyUI's models so the GPU is free for the next program."""
    try:
        post_json("/free", {"unload_models": True, "free_memory": True})
    except Exception as e:
        sys.stderr.write("free failed: %s\n" % e)
