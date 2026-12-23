#!/usr/bin/env python3
"""One picture to one textured 3D model, run by run.py on ComfyUI's own Python (Pillow and numpy).

In:  JSON on stdin, as Chimera sends a Head: {"request": words, "image": {"name", "data_base64"}, "options": {...}}
Out: the files in the output folder (argv[1]) and one JSON line on stdout: {"ok", "summary", "files"}.
Progress goes to stderr as {"event": "progress", "fraction", "message"} lines.

ComfyUI does the work in two jobs: BiRefNet cuts the object out (workflows/cutout_api.json), then TRELLIS.2 makes its
structure, its shape and its texture, and ComfyUI's mesh tools make a closed surface of it, thin it and bake its
colours, metal, roughness and bumps onto it (workflows/model_api.json). Here, between them, the cut-out is centred on
black as TRELLIS.2 was trained on; after them the model's colours are brought to the picture's (colours.py), it's
stood on the ground, its textures packed as JPEGs, and four sides of it drawn as a preview.
"""
import base64, io, json, os, random, re, signal, struct, subprocess, sys, time, urllib.error

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import colours as hues  # noqa: E402
import comfy  # noqa: E402
import numpy as np  # noqa: E402
from PIL import Image, ImageFilter, ImageOps  # noqa: E402

MAX_FILE = 30 << 20   # Chimera takes files up to 32 MB from a Head
MAX_SIDE = 2048       # the picture is worked on at most this big
SIDE = 1024           # what TRELLIS.2 looks at
LEAST = 10            # GB of a Mac's memory free, under which it isn't started: it takes 16, and takes up to 24 where they are
WAIT = 20             # seconds for that much to come free, where a model or a program before this one is just letting go of it

# How many triangles the model keeps, the side of its textures, and how fine the closed surface is that it's thinned
# from (its bumps are baked from that one too). A bare model has no bumps to show its detail with: it keeps more triangles.
DETAIL = {"low": (6000, 1024, 512), "mid": (20000, 2048, 512), "high": (80000, 4096, 768)}
BARE = {"low": (20000, 0, 512), "mid": (100000, 0, 768), "high": (400000, 0, 768)}

# What Chimera asks for when a game needs a prop's bare shape, where no other Head makes those: it thins and paints the
# shape itself, so a light one does.
PROP = "make a 3D mesh"

# The words that ask for each option. Chimera reads options with a small model, which sometimes fills in ones nobody
# asked for; only those the words mention count.
SAYS = {"detail": r"\b(low|high|mid|medium|detail|detailed|poly|polys|polygons?|triangles?|tris|lods?|simple|fine|finer|game)\b",
        "texture": r"\b(un-?textured?|textured?|textures|paint|painted|colou?rs?|colou?red|plain|gr[ae]y|clay|bare|print\w*|3d.?print\w*)\b",
        "remove_background": r"\b(cut.?out|background|backdrop|transparent)\b",
        "seed": r"\bseed\b"}

# What each step of the model's workflow is called while it runs, in the order ComfyUI takes them, and about how long it
# takes (seconds on a Mac Studio with an M3 Ultra; only their shares count).
STEPS = [
    ("shape_vae", "Loading TRELLIS.2", 1), ("vision", "Loading TRELLIS.2", 2), ("look", "Looking at the object", 2),
    ("trellis", "Loading TRELLIS.2", 2), ("structure", "Finding its form", 22), ("structure_decode", "Finding its form", 1),
    ("shape", "Building its shape", 17), ("fine_stage", "Building its shape", 3), ("fine", "Building its fine shape", 79),
    ("shape_decode", "Making a surface of it", 5), ("solid", "Closing the surface", 29), ("thin", "Thinning it", 2),
    ("unwrap", "Laying out its texture", 7), ("bumps", "Baking its bumps", 5), ("shade", "Baking its shadows", 7),
    ("texture", "Painting it", 45), ("texture_decode", "Painting it", 9), ("colours", "Baking its colours", 9),
    ("view_colours", "Drawing a preview", 3), ("view_normals", "Drawing a preview", 3),
]


def progress(f, msg):
    sys.stderr.write(json.dumps({"event": "progress", "fraction": round(max(0.0, min(1.0, f)), 4), "message": msg}) + "\n")
    sys.stderr.flush()


def clock(s):
    s = int(s)
    return "%dm%02ds" % (s // 60, s % 60) if s >= 60 else "%ds" % s


def fill(obj, p):
    """{{name}} placeholders in a workflow; numbers stay numbers, and a placeholder inside a longer text is filled in it."""
    if isinstance(obj, dict):
        return {k: fill(v, p) for k, v in obj.items()}
    if isinstance(obj, list):
        return [fill(v, p) for v in obj]
    if isinstance(obj, str) and "{{" in obj:
        m = re.fullmatch(r"\{\{(\w+)\}\}", obj)
        if m:
            return p.get(m.group(1), obj)
        return re.sub(r"\{\{(\w+)\}\}", lambda k: str(p.get(k.group(1), k.group(0))), obj)
    return obj


def png(im):
    b = io.BytesIO()
    im.save(b, "PNG")
    return b.getvalue()


# ---------- the picture ----------

def cut_out(im, prefix):
    """The object's mask (L, the picture's size): BiRefNet's, less whatever the picture itself already leaves see-through."""
    wf, _ = comfy.load_workflow(os.path.join(HERE, "workflows", "cutout_api.json"))
    name = comfy.upload(png(im.convert("RGB")), prefix + "-picture.png")
    out, _ = comfy.run(fill(wf, {"image": name, "prefix": prefix + "-mask"}), "Cutting the object out", 900)
    got = comfy.files(out, (".png",))
    if not got:
        raise RuntimeError("no mask came back")
    mask = Image.open(io.BytesIO(comfy.fetch(got[0]))).convert("L")
    if mask.size != im.size:
        mask = mask.resize(im.size, Image.LANCZOS)
    return mask


def centred(im, mask):
    """The object on black, filling a square, as TRELLIS.2's own preparation does it: cropped to where it's solid. And its
    outline there. (None when there's nothing in it.)"""
    a = np.asarray(mask, dtype=np.float32) / 255
    ys, xs = np.nonzero(a > 0.8)
    if len(xs) < a.size * 0.002 or xs.max() - xs.min() < 12 or ys.max() - ys.min() < 12:
        return None, None
    side = int(max(xs.max() - xs.min(), ys.max() - ys.min())) + 1
    x0, y0 = int(round((xs.min() + xs.max() + 1 - side) / 2)), int(round((ys.min() + ys.max() + 1 - side) / 2))
    rgb = np.asarray(im.convert("RGB"), dtype=np.float32) * a[..., None]
    flat = Image.fromarray(np.clip(rgb + 0.5, 0, 255).astype(np.uint8))
    box = (x0, y0, x0 + side, y0 + side)
    return flat.crop(box).resize((SIDE, SIDE), Image.LANCZOS), mask.crop(box).resize((SIDE, SIDE), Image.LANCZOS)


# ---------- the model ----------

def read_glb(b):
    if b[:4] != b"glTF" or len(b) < 20:
        raise RuntimeError("what came back isn't a GLB")
    doc, body, at = None, b"", 12
    while at + 8 <= len(b):
        n, kind = struct.unpack_from("<II", b, at)
        chunk = b[at + 8:at + 8 + n]
        if kind == 0x4E4F534A:
            doc = json.loads(chunk.decode())
        elif kind == 0x004E4942:
            body = chunk
        at += 8 + n
    if not doc:
        raise RuntimeError("what came back isn't a GLB")
    return doc, body


def write_glb(doc, views):
    """A GLB of these buffer views' bytes, in order."""
    body = bytearray()
    for v, data in zip(doc["bufferViews"], views):
        v["buffer"], v["byteOffset"], v["byteLength"] = 0, len(body), len(data)
        body += data + b"\0" * (-len(data) % 4)
    doc["buffers"] = [{"byteLength": len(body)}]
    js = json.dumps(doc, separators=(",", ":")).encode()
    js += b" " * (-len(js) % 4)
    return (struct.pack("<4sII", b"glTF", 2, 12 + 8 + len(js) + 8 + len(body)) + struct.pack("<II", len(js), 0x4E4F534A) + js +
            struct.pack("<II", len(body), 0x004E4942) + bytes(body))


def parts(glb):
    """A GLB's description and the bytes of each of its buffer views."""
    doc, body = read_glb(glb)
    return doc, [body[v.get("byteOffset", 0):v.get("byteOffset", 0) + v["byteLength"]] for v in doc["bufferViews"]]


def painted_with(doc):
    """Which of its pictures holds the model's colours (None: it has none)."""
    try:
        return doc["textures"][doc["materials"][0]["pbrMetallicRoughness"]["baseColorTexture"]["index"]]["source"]
    except (KeyError, IndexError):
        return None


def to_picture(glb, picture, outline):
    """What brings the model's colours to the picture's (colours.py), or None. A model is never lost over it."""
    try:
        doc, views = parts(glb)
        prim = doc["meshes"][0]["primitives"][0]

        def numbers(i, kind, wide):
            a = doc["accessors"][i]
            return np.frombuffer(views[a["bufferView"]], dtype=kind, count=a["count"] * wide, offset=a.get("byteOffset", 0)).reshape(-1, wide)
        corners = {5125: "<u4", 5123: "<u2"}[doc["accessors"][prim["indices"]]["componentType"]]
        im = Image.open(io.BytesIO(views[doc["images"][painted_with(doc)]["bufferView"]])).convert("RGB")
        return hues.matched(numbers(prim["attributes"]["POSITION"], "<f4", 3), numbers(prim["attributes"]["TEXCOORD_0"], "<f4", 2),
                            numbers(prim["indices"], corners, 1).reshape(-1, 3).astype(np.int64), np.asarray(im), picture, outline)
    except Exception as e:
        sys.stderr.write("its colours stay as they are: %s: %s\n" % (type(e).__name__, e))
        return None


def finish(glb, name, quality=90, bring=None):
    """The model stood on the ground at the middle of its base, named, its colours brought to the picture's, its textures
    as JPEGs (ComfyUI embeds PNGs, five times the size) and with mipmaps asked for, so it doesn't shimmer from afar.
    Returns it and its facts."""
    doc, views = parts(glb)
    prim = doc["meshes"][0]["primitives"][0]
    pos = doc["accessors"][prim["attributes"]["POSITION"]]
    p = np.frombuffer(views[pos["bufferView"]], dtype="<f4", count=pos["count"] * 3, offset=pos.get("byteOffset", 0)).reshape(-1, 3).copy()
    lo, hi = p.min(axis=0), p.max(axis=0)
    p -= np.array([(lo[0] + hi[0]) / 2, lo[1], (lo[2] + hi[2]) / 2], dtype=np.float32)
    pos.pop("byteOffset", None)
    pos["min"], pos["max"] = p.min(axis=0).tolist(), p.max(axis=0).tolist()
    views[pos["bufferView"]] = p.astype("<f4").tobytes()
    for i, im in enumerate(doc.get("images", [])):
        pic = Image.open(io.BytesIO(views[im["bufferView"]])).convert("RGB")
        if bring and i == painted_with(doc):
            pic = pic.filter(bring)
        b = io.BytesIO()
        pic.save(b, "JPEG", quality=quality, subsampling=0)
        views[im["bufferView"]], im["mimeType"] = b.getvalue(), "image/jpeg"
    for s in doc.get("samplers", []):
        s["minFilter"] = 9987
    doc["meshes"][0]["name"] = name
    for n in doc.get("nodes", []):
        n["name"] = name
    for m in doc.get("materials", []):
        m["name"] = name
    doc.setdefault("asset", {}).update(version="2.0", generator="Chimera, with TRELLIS.2 in ComfyUI")
    tris = doc["accessors"][prim["indices"]]["count"] // 3
    return write_glb(doc, views), {"triangles": tris, "size": [round(float(x), 3) for x in hi - lo], "textures": len(doc.get("images", []))}


def preview(colours, normals, textured, bring=None):
    """Four sides of the model beside each other, lit from the upper left, on Chimera's grey."""
    tiles = []
    for c, n in zip(colours, normals):
        c = Image.open(io.BytesIO(c)).convert("RGB")
        c = np.asarray(c.filter(bring) if bring else c, dtype=np.float32) / 255
        n = np.asarray(Image.open(io.BytesIO(n)).convert("RGB"), dtype=np.float32) / 255
        there = n.sum(axis=2) > 0.05
        v = n * 2 - 1
        v /= np.maximum(np.linalg.norm(v, axis=2, keepdims=True), 1e-6)
        key = np.clip(v @ np.array([-0.45, 0.6, 0.66], dtype=np.float32), 0, 1)
        fill_ = np.clip(v @ np.array([0.7, 0.1, 0.7], dtype=np.float32), 0, 1)
        light = 0.42 + 0.62 * key + 0.18 * fill_
        lit = np.clip((c if textured else np.full_like(c, 0.72)) * light[..., None], 0, 1)
        h, w = there.shape
        back = np.linspace(0.27, 0.17, h, dtype=np.float32)[:, None, None] * np.ones((1, w, 3), dtype=np.float32)
        soft = np.asarray(Image.fromarray((there * 255).astype(np.uint8)).filter(ImageFilter.GaussianBlur(0.8)), dtype=np.float32)[..., None] / 255
        soft = np.where(there[..., None], np.maximum(soft, 0.6), 0)
        tiles.append(np.clip((lit * soft + back * (1 - soft)) * 255 + 0.5, 0, 255).astype(np.uint8))
    return Image.fromarray(np.concatenate(tiles, axis=1))


def make(picture, prefix, seed, faces, texture_px, solid, textured, tell):
    wf, _ = comfy.load_workflow(os.path.join(HERE, "workflows", "model_api.json"))
    if not textured:  # its bare surface: nothing is painted, unwrapped or baked
        for k in ("texture_stage", "texture", "texture_decode", "texture_vae", "unwrap", "colours", "bumps", "shade", "painted"):
            del wf[k]
        wf["model"]["inputs"]["mesh"] = ["thin", 0]
    name = comfy.upload(png(picture), prefix + "-object.png")
    wf = fill(wf, {"image": name, "prefix": prefix, "seed0": seed, "seed1": (seed + 1) % 2**31, "seed2": (seed + 2) % 2**31,
                   "faces": faces, "texture_px": texture_px, "solid": solid})
    steps = [s for s in STEPS if s[0] in wf]
    total = sum(s[2] for s in steps)
    seen = {"node": "", "since": time.time(), "done": 0.0, "times": {}}

    def tick(secs):
        node = comfy.NOW["node"]
        if node != seen["node"]:
            now = time.time()
            if seen["node"]:
                seen["times"][seen["node"]] = seen["times"].get(seen["node"], 0) + now - seen["since"]
            seen["node"], seen["since"] = node, now
        done, words, share = 0.0, "TRELLIS.2 is at work", 0.0
        for k, w, s in steps:
            if k == node:
                words, share = w, s
                break
            done += s
        else:
            done = seen["done"] * total
        part = comfy.NOW["step"] / comfy.NOW["steps"] if comfy.NOW["steps"] else min(0.9, (time.time() - seen["since"]) / max(1, 1.5 * share))
        seen["done"] = max(seen["done"], (done + share * part) / total)
        if comfy.NOW["steps"] > 1 and node in ("structure", "shape", "fine", "texture"):
            words += " (step %d of %d)" % (comfy.NOW["step"], comfy.NOW["steps"])
        tell(seen["done"], words)

    out, secs = comfy.run(wf, "TRELLIS.2", 5400, tick)
    glbs = comfy.files(out, (".glb",))
    if not glbs:
        raise RuntimeError("no model came back")
    glb = comfy.fetch(glbs[-1])
    pics = {k: [comfy.fetch(f) for f in comfy.files({k: out.get(k) or {}}, (".png",))] for k in ("save_colours", "save_normals")}
    return glb, pics["save_colours"], pics["save_normals"], secs, seen["times"]


def free_gb():
    """Memory macOS could give out now (None elsewhere: a graphics card has its own, and ComfyUI fits itself into it)."""
    if sys.platform != "darwin":
        return None
    try:
        out = subprocess.run(["/usr/bin/vm_stat"], capture_output=True, text=True, timeout=10).stdout
        page = int(re.search(r"page size of (\d+)", out).group(1))
        return sum(int(n) for n in re.findall(r"^Pages (?:free|inactive|speculative|purgeable):\s+(\d+)", out, re.M)) * page / 1e9
    except (OSError, AttributeError, subprocess.SubprocessError):
        return None


def too_little():
    """How many GB of this Mac's memory are free, when that's too little for TRELLIS.2 (None: it isn't). What was in use a
    moment ago comes back over some seconds, so ComfyUI is asked to let go of a model it still holds, and it's looked at
    again for a while."""
    until = 0
    while True:
        free = free_gb()
        if free is None or free >= LEAST or comfy.busy():  # behind another job of ComfyUI's, what that one holds comes back
            return None
        if not until:
            until = time.time() + WAIT
            progress(0, "Waiting for enough memory to come free")
            comfy.free()
        elif time.time() >= until:
            return free
        time.sleep(0.5)


def stopped(sig, frame):
    """Chimera stops a Head with SIGTERM: this run's job in ComfyUI stops with it."""
    comfy.interrupt()
    os._exit(1)


OOM = ("out of memory", "allocation on device", "failed to allocate", "invalid buffer size", "mtlbuffer")


def main():
    out_dir = sys.argv[1] if len(sys.argv) > 1 else os.environ.get("CHIMERA_OUT", ".")
    signal.signal(signal.SIGTERM, stopped)
    req = json.load(sys.stdin)
    img = req.get("image") or {}
    if not img.get("data_base64"):
        return {"ok": False, "error": "Attach a picture of the object to turn into a 3D model.", "retryable": False}, 2
    try:
        im = ImageOps.exif_transpose(Image.open(io.BytesIO(base64.b64decode(img["data_base64"]))))
        im.load()
    except Exception as e:
        return {"ok": False, "error": "That file isn't a picture this can read (%s)." % type(e).__name__, "retryable": False}, 2
    words = (req.get("request") or "").strip()
    opts = req.get("options") or {}
    if words == PROP:
        opts = dict({"detail": "low"}, **opts)
    elif words:
        opts = {k: v for k, v in opts.items() if k not in SAYS or re.search(SAYS[k], words, re.I)}
    textured = bool(opts.get("texture", True))
    sizes = DETAIL if textured else BARE
    faces, texture_px, solid = sizes.get(str(opts.get("detail", "mid")).lower(), sizes["mid"])
    seed = int(opts.get("seed", random.randint(0, 2**31 - 8))) % 2**31
    base = re.sub(r"[^A-Za-z0-9_-]+", "_", os.path.splitext(os.path.basename(img.get("name") or "model"))[0]).strip("_")[:40] or "model"
    prefix = "chimera-%d-%x" % (os.getpid(), random.getrandbits(40))
    t0 = time.time()

    free = too_little()
    if free is not None:
        return {"ok": False, "error": "There's only %.0f GB of memory free here, too little for TRELLIS.2, which wants about 16. Close other big programs, or wait for big models to stop, and ask again." % free, "retryable": True}, 3

    im = im.convert("RGBA")
    im.thumbnail((MAX_SIDE, MAX_SIDE), Image.LANCZOS)
    alpha = im.getchannel("A")
    already = np.asarray(alpha).min() < 128  # a cut-out: its see-through parts aren't the object
    mask = alpha
    if not already or opts.get("remove_background", True):
        progress(0.01, "Cutting the object out of its background")
        mask = cut_out(im, prefix)
        if already:
            mask = Image.fromarray((np.asarray(mask, dtype=np.float32) * np.asarray(alpha, dtype=np.float32) / 255 + 0.5).astype(np.uint8))
    square, outline = centred(im, mask)
    if square is None:
        return {"ok": False, "error": "Nothing was left after cutting out the background: use a picture with one clear object in it.", "retryable": False}, 2

    last = [0.0, ""]

    def tell(done, what):
        if what.split(" (")[0] != last[1] or time.time() - last[0] >= 5:  # a new step at once, a clock now and then
            last[:] = [time.time(), what.split(" (")[0]]
            progress(0.03 + 0.94 * done, "%s, %s so far" % (what, clock(time.time() - t0)))
    glb, colours, normals, secs, times = make(square, prefix, seed, faces, texture_px, solid, textured, tell)
    if os.environ.get("TRELLIS3D_TIMES"):
        sys.stderr.write("times: %s\n" % json.dumps({k: round(v, 1) for k, v in times.items()}))

    bring = None
    if textured:
        progress(0.97, "Matching its colours to the picture")
        bring = to_picture(glb, square, outline)
    progress(0.98, "Packing the model")
    for quality in (90, 80, 65):
        done, facts = finish(glb, base, quality, bring)
        if len(done) <= MAX_FILE:
            break
    else:
        return {"ok": False, "error": "The model came out larger than Chimera carries (%.0f MB): ask for it with less detail." % (len(done) / 1e6), "retryable": False}, 1
    name = "%s_%s.glb" % (base, "3d" if textured else "mesh")
    with open(os.path.join(out_dir, name), "wb") as f:
        f.write(done)
    files = [{"path": name}]
    if colours and len(colours) == len(normals):
        preview(colours, normals, textured, bring).save(os.path.join(out_dir, base + "_preview.png"))
        files.append({"path": base + "_preview.png"})
    progress(1.0, "Done")
    w, h, d = facts["size"]
    return {"ok": True, "files": files, "summary":
            "TRELLIS.2 made %s (%.1f MB, %s triangles, %s) in %s, seed %d. It stands on the ground, %.2f m wide, %.2f m tall and %.2f m deep as it is: "
            "scale it to its real size. Open it in Blender with File > Import > glTF 2.0."
            % (name, len(done) / 1e6, "{:,}".format(facts["triangles"]),
               "%d px textures: colours, metal, roughness and bumps" % texture_px if textured else "untextured",
               clock(time.time() - t0), seed, w, h, d)}, 0


if __name__ == "__main__":
    try:
        result, code = main()
    except comfy.Gone as e:
        result, code = {"ok": False, "error": str(e) + ".", "retryable": True}, 3
    except urllib.error.URLError as e:
        result, code = {"ok": False, "error": "Couldn't reach ComfyUI: %s." % getattr(e, "reason", e), "retryable": True}, 3
    except Exception as e:
        why = (str(e).strip().splitlines() or [""])[0][:500] or type(e).__name__
        if any(s in str(e).lower() for s in OOM):
            why = "It ran out of memory: try again once other big models and programs are closed, or ask for it with low detail. (%s)" % why[:200]
        result, code = {"ok": False, "error": why, "retryable": any(s in str(e).lower() for s in OOM)}, 1
    print(json.dumps(result))
    sys.exit(code)
