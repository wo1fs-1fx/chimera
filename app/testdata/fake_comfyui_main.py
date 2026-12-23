"""A stand-in for ComfyUI's main.py, for Chimera's tests: started with the same options, it answers the calls Chimera and
its Heads make, and makes small made-up pictures and models in no time. Unknown options end it, as they end ComfyUI.

What it's told to do is in standin.json beside it:
  "starts"  a file it adds a line to at each start (its pid and port)
  "refuse"  {"times": n, "words": w}: the first n starts print w and end
  "slow"    seconds before it answers
  "takes"   {"words": w, "seconds": n}: a job with these words in its workflow takes so long, unless it's stopped
  "memory"  {"mac", "model", "keeps", "back"}: GB there are for it, that a job takes, that it never gives back after one,
            and the seconds it takes to give back the rest once it's asked (/free). GET /memory says what it holds, and what's free
A job's workflow is ComfyUI's; a node of class TestJob says how it goes: {"seconds", "stuck" (it ignores a stop),
"fail" (words), "die" (words, and all of it ends)}. What it was asked and what it was started with is at GET /seen.
"""
import argparse
import base64
import hashlib
import json
import math
import os
import struct
import sys
import threading
import time
import urllib.parse
import uuid
import zlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
try:
    with open(os.path.join(HERE, "standin.json")) as f:
        TOLD = json.load(f) or {}
except OSError:
    TOLD = {}

ap = argparse.ArgumentParser(allow_abbrev=False)
ap.add_argument("--listen", required=True)
ap.add_argument("--port", type=int, required=True)
for flag in ("disable-auto-launch", "offline", "disable-metadata", "disable-product-tips", "disable-all-custom-nodes"):
    ap.add_argument("--" + flag, action="store_true")
for flag in ("front-end-root", "models-directory", "input-directory", "output-directory", "temp-directory", "user-directory"):
    ap.add_argument("--" + flag, required=True)
ap.add_argument("--whitelist-custom-nodes", nargs="+", default=[])
args = ap.parse_args()

starts = 0
if TOLD.get("starts"):
    with open(TOLD["starts"], "a+") as f:
        f.write("%d %d\n" % (os.getpid(), args.port))
        f.seek(0)
        starts = len(f.read().splitlines())
print("Total VRAM made up MB, a stand-in for ComfyUI", flush=True)
if "refuse" in TOLD and starts <= TOLD["refuse"]["times"]:
    print("\x1b[31m" + TOLD["refuse"]["words"] + "\x1b[0m", flush=True)
    os._exit(1)
time.sleep(TOLD.get("slow", 0))

# What ComfyUI's loaders take, and the folder of its models each lists.
LOADERS = {"UNETLoader": ("unet_name", "diffusion_models"), "CLIPLoader": ("clip_name", "text_encoders"), "VAELoader": ("vae_name", "vae"),
           "CLIPVisionLoader": ("clip_name", "clip_vision"), "LoadBackgroundRemovalModel": ("bg_removal_name", "background_removal"),
           "LoadMoGeModel": ("model_name", "geometry_estimation")}

MEMORY = dict({"mac": 64, "model": 0, "keeps": 0, "back": 0}, **TOLD.get("memory", {}))
HOLDS = {"gb": 0.5 if "memory" in TOLD else 0, "until": 0}  # (as it starts: PyTorch)


def holds():
    if HOLDS["until"] and time.time() >= HOLDS["until"]:
        HOLDS.update(gb=MEMORY["keeps"], until=0)
    return HOLDS["gb"]


LOCK = threading.Condition()
WAITING, RUNNING, HISTORY, STOP, SEEN = [], [], {}, set(), []
SOCKETS = {}


def png(w, h, px):
    """A PNG of w x h whose pixels px(x, y) gives as (r, g, b)."""
    raw = b"".join(b"\0" + b"".join(bytes(px(x, y)) for x in range(w)) for y in range(h))

    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b"")


def box(textured):
    """A GLB of a box floating off its place, as TRELLIS.2's comes: 0.4 wide, 1 tall, 0.2 deep, 12 triangles."""
    corners = [(x, y, z) for x in (0.1, 0.5) for y in (-0.5, 0.5) for z in (0.3, 0.5)]
    faces = [(0, 1, 3), (0, 3, 2), (4, 6, 7), (4, 7, 5), (0, 4, 5), (0, 5, 1), (2, 3, 7), (2, 7, 6), (0, 2, 6), (0, 6, 4), (1, 5, 7), (1, 7, 3)]
    pos = b"".join(struct.pack("<3f", *c) for c in corners)
    idx = b"".join(struct.pack("<3I", *f) for f in faces)
    parts = [pos, idx]
    doc = {"asset": {"version": "2.0", "generator": "ComfyUI"}, "scene": 0, "scenes": [{"nodes": [0]}], "nodes": [{"mesh": 0}],
           "meshes": [{"primitives": [{"attributes": {"POSITION": 0}, "indices": 1}]}],
           "accessors": [{"bufferView": 0, "componentType": 5126, "count": 8, "type": "VEC3", "min": [0.1, -0.5, 0.3], "max": [0.5, 0.5, 0.5]},
                         {"bufferView": 1, "componentType": 5125, "count": 36, "type": "SCALAR"}]}
    if textured:
        parts.append(b"".join(struct.pack("<2f", x, y) for x, y, z in corners))
        doc["accessors"].append({"bufferView": 2, "componentType": 5126, "count": 8, "type": "VEC2"})
        doc["meshes"][0]["primitives"][0]["attributes"]["TEXCOORD_0"] = 2
        doc["meshes"][0]["primitives"][0]["material"] = 0
        parts.append(png(8, 8, lambda x, y: (200, 40 * (x % 4), 10)))
        doc["images"] = [{"bufferView": 3, "mimeType": "image/png"}]
        doc["samplers"] = [{"magFilter": 9729, "minFilter": 9729}]
        doc["textures"] = [{"source": 0, "sampler": 0}]
        doc["materials"] = [{"pbrMetallicRoughness": {"baseColorTexture": {"index": 0}}}]
    body, views = b"", []
    for p in parts:
        views.append({"buffer": 0, "byteOffset": len(body), "byteLength": len(p)})
        body += p + b"\0" * (-len(p) % 4)
    doc["bufferViews"], doc["buffers"] = views, [{"byteLength": len(body)}]
    js = json.dumps(doc).encode()
    js += b" " * (-len(js) % 4)
    return struct.pack("<4sII", b"glTF", 2, 28 + len(js) + len(body)) + struct.pack("<II", len(js), 0x4E4F534A) + js + struct.pack("<II", len(body), 0x004E4942) + body


def save(prefix, ext, data):
    folder, name = os.path.split(prefix)
    d = os.path.join(args.output_directory, folder)
    os.makedirs(d, exist_ok=True)
    n = 1
    while os.path.exists(os.path.join(d, "%s_%05d_%s" % (name, n, ext))):
        n += 1
    name = "%s_%05d_%s" % (name, n, ext)
    with open(os.path.join(d, name), "wb") as f:
        f.write(data)
    return {"filename": name, "subfolder": folder, "type": "output"}


def tell(client, kind, data):
    text = json.dumps({"type": kind, "data": data}).encode()
    head = bytes([0x81, len(text)]) if len(text) < 126 else bytes([0x81, 126]) + struct.pack(">H", len(text))
    for s in list(SOCKETS.get(client, [])):
        try:
            s.sendall(head + text)
        except OSError:
            pass


def whole(path):
    """Whether a picture isn't cut off (a PNG has its end; of another kind it only isn't empty)."""
    with open(path, "rb") as f:
        b = f.read()
    return b.endswith(b"IEND\xaeB`\x82") if b.startswith(b"\x89PNG") else len(b) > 0


def work(number, pid, wf, extra):
    """Goes through a job's nodes. What it can't do is an error, as in ComfyUI."""
    out = {}
    if "takes" in TOLD and TOLD["takes"]["words"] in json.dumps(wf):
        wf = dict({"takes": {"class_type": "TestJob", "inputs": {"seconds": TOLD["takes"]["seconds"]}}}, **wf)
    for node, d in wf.items():
        kind, inputs = d["class_type"], d.get("inputs", {})
        tell(extra.get("client_id"), "executing", {"node": node, "prompt_id": pid})
        if kind == "TestJob":
            end = time.time() + inputs.get("seconds", 0)
            while time.time() < end:
                if pid in STOP and not inputs.get("stuck"):
                    return out, ["execution_interrupted", {"prompt_id": pid}]
                time.sleep(0.02)
            if inputs.get("die"):
                print(inputs["die"], flush=True)
                os._exit(3)
            if inputs.get("fail"):
                return out, ["execution_error", {"node_type": kind, "exception_message": inputs["fail"]}]
        elif kind == "LoadImage":
            p = os.path.join(args.input_directory, inputs["image"])
            if not os.path.isfile(p):
                return out, ["execution_error", {"node_type": kind, "exception_message": "Invalid image file: " + inputs["image"]}]
            if not whole(p):
                return out, ["execution_error", {"node_type": kind, "exception_message": "cannot identify image file '%s'" % p}]
        elif kind.endswith("KSampler") or kind == "KSampler":
            for i in range(1, 4):
                tell(extra.get("client_id"), "progress", {"node": node, "value": i, "max": 3, "prompt_id": pid})
        elif kind == "SaveGLB":
            out[node] = {"3d": [save(inputs["filename_prefix"], ".glb", box("texture" in wf))]}
        elif kind == "Save3DAdvanced":
            out[node] = {"3d": [save(inputs["filename_prefix"], ".glb", box(True))]}
        elif kind == "PreviewAny":
            out[node] = {"text": ["48.5"]}
        elif kind == "SaveImage":
            if "colours" in node or "normals" in node:  # the preview's four views
                tone = (128, 128, 255) if "normals" in node else (180, 120, 60)
                pics = [png(64, 64, lambda x, y: tone if 16 < x < 48 and 8 < y < 60 else (0, 0, 0)) for _ in range(4)]
            else:  # a mask: a disc in the middle (of a workflow whose nodes have numbers for names a picture, each its own)
                tone = tuple(hashlib.sha1(json.dumps(wf).encode()).digest()[:3]) if node.isdigit() else (255,) * 3
                pics = [png(96, 96, lambda x, y: tone if math.hypot(x - 48, y - 48) < 30 else (0,) * 3)]
            out[node] = {"images": [save(inputs["filename_prefix"], ".png", p) for p in pics]}
    return out, None


def worker():
    number = 0
    while True:
        with LOCK:
            while not WAITING:
                LOCK.wait()
            job = WAITING.pop(0)
            RUNNING.append(job)
            HOLDS.update(gb=MEMORY["model"], until=0)
        out, error = work(*job)
        pid = job[1]
        with LOCK:
            RUNNING.remove(job)
            HISTORY[pid] = {"outputs": out, "status": {"status_str": "error" if error else "success", "completed": not error, "messages": [error] if error else []}}
            LOCK.notify_all()
        number += 1


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def send(self, body, code=200, kind="application/json"):
        if not isinstance(body, bytes):
            body = json.dumps(body).encode()
        self.send_response(code)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        u = urllib.parse.urlsplit(self.path)
        q = {k: v[0] for k, v in urllib.parse.parse_qs(u.query).items()}
        if u.path == "/system_stats":
            self.send({"system": {"comfyui_version": "0.0.0"}, "devices": [{"name": "made up", "vram_total": 1 << 30, "torch_vram_total": 0}]})
        elif u.path == "/ws":
            key = self.headers["Sec-WebSocket-Key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
            self.send_response(101)
            self.send_header("Upgrade", "websocket")
            self.send_header("Connection", "Upgrade")
            self.send_header("Sec-WebSocket-Accept", base64.b64encode(hashlib.sha1(key.encode()).digest()).decode())
            self.end_headers()
            self.wfile.flush()
            SOCKETS.setdefault(q.get("clientId"), []).append(self.connection)
            try:
                while self.connection.recv(4096):
                    pass
            except OSError:
                pass
            self.close_connection = True
        elif u.path.startswith("/object_info/"):
            node = u.path.rsplit("/", 1)[1]
            fixes = node == "ChimeraMPSConv3dFix"
            lacks = node in TOLD.get("lacks", []) or fixes and "chimera_mps_fixes" not in args.whitelist_custom_nodes
            required = {}
            if node in LOADERS:
                name, folder = LOADERS[node]
                d = os.path.join(args.models_directory, folder)
                required[name] = [sorted(os.listdir(d)) if os.path.isdir(d) else [], {}]
            self.send({} if lacks else {node: {"input": {"required": required}}})
        elif u.path == "/queue":
            with LOCK:
                self.send({"queue_running": [list(j) + [[]] for j in RUNNING], "queue_pending": [list(j) + [[]] for j in WAITING]})
        elif u.path.startswith("/history/"):
            pid = u.path.rsplit("/", 1)[1]
            with LOCK:
                self.send({pid: HISTORY[pid]} if pid in HISTORY else {})
        elif u.path == "/view":
            p = os.path.join({"output": args.output_directory, "input": args.input_directory}[q.get("type", "output")], q.get("subfolder", ""), q["filename"])
            with open(p, "rb") as f:
                self.send(f.read(), kind="application/octet-stream")
        elif u.path == "/memory":
            with LOCK:
                self.send({"holds": holds(), "free": MEMORY["mac"] - holds()})
        elif u.path == "/seen":
            with LOCK:
                self.send({"asked": SEEN, "argv": sys.argv, "env": dict(os.environ), "pid": os.getpid(), "cwd": os.getcwd(),
                           "files": sorted(os.path.relpath(os.path.join(d, f), os.path.dirname(args.output_directory)) for d, _, fs in os.walk(os.path.dirname(args.output_directory)) for f in fs)})
        else:
            self.send({}, 404)

    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.path == "/upload/image":
            head, _, rest = raw.partition(b"\r\n\r\n")
            name = head.split(b'filename="')[1].split(b'"')[0].decode()
            with open(os.path.join(args.input_directory, name), "wb") as f:
                f.write(rest.split(b"\r\n--" + self.headers["Content-Type"].split("boundary=")[1].encode())[0])
            with LOCK:
                SEEN.append(["/upload/image", name])
            self.send({"name": name, "subfolder": "", "type": "input"})
            return
        body = json.loads(raw or b"{}")
        with LOCK:
            SEEN.append([self.path, body])
        if self.path == "/prompt":
            pid = str(uuid.uuid4())
            with LOCK:
                WAITING.append((len(SEEN), pid, body["prompt"], {"client_id": body.get("client_id", "")}))
                LOCK.notify_all()
            self.send({"prompt_id": pid, "number": 0, "node_errors": {}})
        elif self.path == "/queue":
            with LOCK:
                WAITING[:] = [j for j in WAITING if j[1] not in body.get("delete", [])]
            self.send(b"")
        elif self.path == "/interrupt":
            with LOCK:
                STOP.add(body.get("prompt_id"))
            self.send(b"")
        elif self.path == "/free":
            with LOCK:
                if holds() > MEMORY["keeps"] and not HOLDS["until"]:
                    HOLDS["until"] = time.time() + MEMORY["back"]
            self.send(b"")
        else:
            self.send({}, 404)


threading.Thread(target=worker, daemon=True).start()
srv = ThreadingHTTPServer((args.listen, args.port), Handler)
srv.daemon_threads = True
print("To see the GUI go to: http://%s:%d" % (args.listen, args.port), flush=True)
srv.serve_forever()
