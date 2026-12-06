"""A small ComfyUI client for the room-3d Head (standard library only).

Same HTTP calls the Chimera Heads use: POST /upload/image, POST /prompt, GET /history/<id>,
GET /view, POST /free. COMFYUI_URL overrides the address (default http://127.0.0.1:8188).
"""
import json, os, random, sys, time, urllib.error, urllib.parse, urllib.request

URL = os.environ.get("COMFYUI_URL", "http://127.0.0.1:8188").rstrip("/")


def _get(path, timeout=30):
    with urllib.request.urlopen(URL + path, timeout=timeout) as r:
        return r.read()


def get_json(path, timeout=30):
    return json.loads(_get(path, timeout).decode())


def post_json(path, body, timeout=60):
    req = urllib.request.Request(URL + path, json.dumps(body).encode(), {"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as r:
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
    boundary = "----room2scene%x" % random.getrandbits(64)
    body = b"".join([
        ("--%s\r\nContent-Disposition: form-data; name=\"image\"; filename=\"%s\"\r\n"
         "Content-Type: application/octet-stream\r\n\r\n" % (boundary, name)).encode(),
        data,
        ("\r\n--%s\r\nContent-Disposition: form-data; name=\"overwrite\"\r\n\r\ntrue\r\n--%s--\r\n" % (boundary, boundary)).encode(),
    ])
    req = urllib.request.Request(URL + "/upload/image", body, {"Content-Type": "multipart/form-data; boundary=" + boundary})
    with urllib.request.urlopen(req, timeout=120) as r:
        res = json.loads(r.read().decode())
    return (res.get("subfolder") + "/" if res.get("subfolder") else "") + res["name"]


def run(workflow, label="ComfyUI", timeout_s=1800, on_wait=None):
    """Queues a workflow and waits for it; returns (outputs, seconds). on_wait(seconds) is called
    while it runs, for progress."""
    try:
        q = post_json("/prompt", {"prompt": workflow, "client_id": "room2scene-%d" % os.getpid()}, timeout=120)
    except urllib.error.HTTPError as e:
        raise RuntimeError("ComfyUI refused the workflow: %s" % e.read().decode(errors="replace")[:800])
    pid = q["prompt_id"]
    t0 = time.time()
    while True:
        time.sleep(1.0)
        try:
            hist = get_json("/history/" + pid, timeout=30)
        except Exception:
            hist = {}
        if pid in hist:
            break
        if on_wait:
            on_wait(time.time() - t0)
        if time.time() - t0 > timeout_s:
            raise RuntimeError("%s took longer than %d s" % (label, timeout_s))
    st = hist[pid].get("status", {})
    if st.get("status_str") == "error":
        detail = ""
        for m in st.get("messages", []):
            if m and m[0] == "execution_error":
                e = m[1] or {}
                detail = "%s: %s" % (e.get("node_type", "?"), (e.get("exception_message") or "").strip()[:400])
        raise RuntimeError("%s failed in ComfyUI: %s" % (label, detail or json.dumps(st.get("messages"))[:400]))
    return hist[pid].get("outputs", {}), time.time() - t0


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
    """Stops the job ComfyUI is running now (when the Head is cancelled)."""
    try:
        post_json("/interrupt", {}, timeout=10)
    except Exception:
        pass


def free():
    """Unloads ComfyUI's models so the GPU is free for the next program."""
    try:
        post_json("/free", {"unload_models": True, "free_memory": True})
    except Exception as e:
        sys.stderr.write("free failed: %s\n" % e)
