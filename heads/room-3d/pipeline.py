#!/usr/bin/env python3
"""The room-3d Head's pipeline: any picture of a scene (a room, a street, a landscape) becomes a 3D scene.
run.py starts it on ComfyUI's venv Python (Pillow, numpy).

In:  JSON on stdin, as Chimera sends a Head: {"request": words, "image": {"name", "data_base64"}, "options": {...}}
Out: the files in the output folder (argv[1]) and one JSON line on stdout: {"ok", "summary", "files"}.
Progress goes to stderr as {"event": "progress", "fraction", "message"} lines.

Everything it makes is kept in Chimera's cache folder for this Head (CHIMERA_CACHE): runs/<photo>/ holds
the plan, the depth, every picture, the meshes, scene.blend and the renders; meshes/ and clean/ hold the
3D objects and cleaned-up pictures by content, so asking again about the same photo (another detail level,
more objects) only makes what's new.
"""
import base64, glob, hashlib, io, json, os, re, shutil, signal, subprocess, sys, time, urllib.error, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import comfy  # noqa: E402
import run as head  # noqa: E402  (the probe's helpers: vision model, Blender)
from PIL import Image, ImageDraw, ImageFont, ImageOps  # noqa: E402

OLLAMA = os.environ.get("ROOM3D_OLLAMA") or head.ollama_url()
CACHE = os.environ.get("CHIMERA_CACHE") or os.path.expanduser("~/.cache/chimera-room-3d")
BLENDER = os.environ.get("ROOM3D_BLENDER_FOUND") or head.blender()
MAX_FILE = 30 << 20      # Chimera takes files up to 32 MB from a Head, 64 MB in all
MAX_SIDE = 2000          # the photo is worked on at most this big (renders follow it)
TINY_PX = 70             # objects smaller than this in the photo are made from their description
FACES = 150000           # faces Pixal3D/TRELLIS.2 keeps before texturing (reduce_polys thins them later)
KEEP_RUNS = 4            # runs kept in the cache (each holds a ~100 MB .blend)
KEEP_BYTES = 3 << 30     # meshes and pictures kept in the cache by content
LOOK_V, ISOLATE_V = 4, 2  # bump when a prompt changes, so cached answers are made again (a room's clean-up words
                          # are unchanged since 0.1.1, so its cleaned pictures still count)
CHILD = []

# Words that ask for a 3D scene. Chimera hands an attached picture to the best-matching Head with no yes/no
# check, and "room" alone makes this Head the only match for "add a lamp to this room" (a change to the picture):
# without one of these words a chat request stops at once instead of starting a 20-minute job.
WANTS_3D = re.compile(r"\b(3d|3-d|three.?d|scenes?|models?|mesh(es)?|levels?|blender|environments?|diorama|rebuild|recreate|"
                      r"reconstruct|replicate|game|unity|unreal|godot|glb|gltf|fbx|vr|walk.?through|digital twin)\b", re.I)

# The words that ask for each option. Chimera reads options with a small model, which sometimes fills in
# ones nobody asked for; only those the words mention count.
SAYS = {"detail": r"\b(low|high|mid|medium|detail|detailed|poly|polys|polygons?|triangles?|tris|lods?)\b",
        "max_objects": r"\b(\d+|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|fifteen|twenty)\b",
        "seed": r"\bseed\b"}


_last = [0.0, ""]


def progress(f, msg):
    """A progress line for Chimera; ticking clocks go out every 3 s, new steps at once."""
    step = msg.split("…")[0]
    if step == _last[1] and time.time() - _last[0] < 3:
        return
    _last[0], _last[1] = time.time(), step
    sys.stderr.write(json.dumps({"event": "progress", "fraction": round(max(0.0, min(1.0, f)), 4), "message": msg}) + "\n")
    sys.stderr.flush()


def clock(s):
    s = int(s)
    return "%dm%02ds" % (s // 60, s % 60) if s >= 60 else "%ds" % s


def sha(*parts):
    h = hashlib.sha256()
    for p in parts:
        h.update(p if isinstance(p, bytes) else str(p).encode())
        h.update(b"\0")
    return h.hexdigest()


def b64(data):
    return base64.b64encode(data).decode()


def put(path, data):
    """Keeps a file whole or not at all: it's written beside its place, then moved there. A job can end at any moment, and
    the next one for the same photo goes on from what's kept."""
    part = "%s.%d.part" % (path, os.getpid())
    with open(part, "wb") as f:
        f.write(data)
    os.replace(part, path)


def kept(path):
    """Whether there's a whole picture there. An empty one or a cut-off one, which jobs that ended as they wrote it have
    left, counts as none."""
    try:
        with Image.open(path) as im:
            im.load()
        return True
    except (OSError, SyntaxError, ValueError):  # Pillow's words for those, and for one that isn't there
        return False


def stopped(sig, frame):
    """Chimera stops a Head with SIGTERM: stop ComfyUI's job and Blender too."""
    comfy.interrupt()
    comfy.free()
    for p in CHILD:
        try:
            p.kill()
        except Exception:
            pass
    os._exit(1)


class Job:
    def __init__(self, photo_bytes):
        im = ImageOps.exif_transpose(Image.open(io.BytesIO(photo_bytes))).convert("RGB")  # phone photos stand up
        if max(im.size) > MAX_SIDE:
            k = MAX_SIDE / max(im.size)
            im = im.resize((round(im.width * k), round(im.height * k)), Image.LANCZOS)
        buf = io.BytesIO()
        im.save(buf, "PNG")
        self.photo_png = buf.getvalue()
        self.key = sha(self.photo_png)[:16]
        self.dir = os.path.join(CACHE, "runs", self.key)
        for d in ("crops", "clean", "meshes"):
            os.makedirs(os.path.join(self.dir, d), exist_ok=True)
        for d in ("meshes", "clean", "blender"):
            os.makedirs(os.path.join(CACHE, d), exist_ok=True)
        self.photo = self.path("photo.png")
        put(self.photo, self.photo_png)
        os.utime(self.dir)
        self.W, self.H = im.size
        self.t0 = time.time()
        self.times = {}

    def path(self, *p):
        return os.path.join(self.dir, *p)

    def load(self, name):
        try:
            with open(self.path(name), "rb") as f:
                return json.load(f)
        except (OSError, ValueError):  # not there, or cut off
            return None

    def save(self, name, data):
        put(self.path(name), json.dumps(data, indent=1).encode())


def ollama_chat(model, prompt, images, schema, timeout=900):
    body = {"model": model, "stream": False, "think": False, "keep_alive": 0, "format": schema,
            "options": {"temperature": 0.1, "num_ctx": 12288},
            "messages": [{"role": "user", "content": prompt, "images": images}]}
    req = urllib.request.Request(OLLAMA + "/api/chat", json.dumps(body).encode(), {"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.load(r)["message"]["content"]


def slug(s):
    return re.sub(r"[^a-z0-9]+", "-", s.lower()).strip("-")[:40] or "object"


def load_workflow(name):
    with open(os.path.join(HERE, "workflows", name)) as f:
        wf = json.load(f)
    return wf, (wf.pop("_chimera", None) or {})


def fill(obj, p):
    """{{name}} placeholders in a workflow; numbers stay numbers."""
    if isinstance(obj, dict):
        return {k: fill(v, p) for k, v in obj.items()}
    if isinstance(obj, list):
        return [fill(v, p) for v in obj]
    if isinstance(obj, str) and obj.startswith("{{") and obj.endswith("}}"):
        return p.get(obj[2:-2].strip(), obj)
    return obj


# ------------------------------------------------------------------ plan: what is in the photo

LOOK_PROMPT = """You are the planner of a picture-to-3D pipeline. Look at this picture: a photo, a render or a painting
of any scene (a room, a shop, a street, a garden, a landscape, a table top).
List every separate thing in it that should become its own 3D model, from big to small: furniture and objects,
trees and plants, rocks, buildings and towers, bridges, stairs, fences, statues, vehicles, lamps, animals and people.
- Things that stand apart are separate objects, each with its own tight box, even when they match
  (a pair of speakers is two objects: "left speaker" and "right speaker"; two trees are two objects).
- Something built as one piece stays one object (a desk with a shelf unit fixed on top of it; a castle with its towers).
- Include objects cut off by the edge of the picture (a bin or a box in a corner).
- Be precise with names: an open laptop is a laptop, not a monitor.
- Leave out what is built separately as the setting: the floor or the ground, a room's walls and ceiling, water,
  the sky and everything in it (clouds, the moon, stars), and far mountains, hills, forests and crowds. Leave out
  cables and anything you can't make out.
For each object give:
- name: short, lowercase, unique, saying what it is and never where it is (e.g. "office chair", "desk lamp",
  "drawer unit", "bare oak tree", "stone stairs"; not "cabinet under printer" or "tree on the left")
- kind: furniture, object, plant, tree, rock, building, structure, vehicle, statue, animal or person
- look: one sentence describing it so an artist could model it (material, colour, shape)
- box: its bounding box in the picture as [x1, y1, x2, y2], each 0-1000 (0,0 is the top left)
- size_m: its real size in metres [width, depth, height]
- on: what it stands on: "floor" (indoors) or "ground" (outdoors), "wall", or exactly the name of another object
  in your list
- whole: true if the whole object is visible, false if part is hidden or cut off by the picture's edge
Also describe the setting: whether it's indoors, the floor or ground, the walls and ceiling if indoors, the sky and
the far background if outdoors, where the light comes from, the time of day, and the scene's rough size in metres."""

KINDS = ["furniture", "object", "plant", "tree", "rock", "building", "structure", "vehicle", "statue", "animal", "person"]

LOOK_SCHEMA = {"type": "object", "properties": {
    "setting": {"type": "object", "properties": {
        "indoors": {"type": "boolean"}, "ground": {"type": "string"}, "walls": {"type": "string"},
        "sky": {"type": "string"}, "background": {"type": "string"}, "light": {"type": "string"},
        "time_of_day": {"type": "string"}, "size_m": {"type": "array", "items": {"type": "number"}}},
        "required": ["indoors", "ground", "walls", "sky", "background", "light", "time_of_day", "size_m"]},
    "objects": {"type": "array", "items": {"type": "object", "properties": {
        "name": {"type": "string"}, "kind": {"type": "string", "enum": KINDS}, "look": {"type": "string"},
        "box": {"type": "array", "items": {"type": "number"}},
        "size_m": {"type": "array", "items": {"type": "number"}},
        "on": {"type": "string"}, "whole": {"type": "boolean"}},
        "required": ["name", "kind", "look", "box", "size_m", "on", "whole"]}}},
    "required": ["setting", "objects"]}


def look(job, model):
    plan = job.load("look.json")
    if plan and plan.get("version") == LOOK_V and plan.get("model") == model:
        return plan
    progress(0.01, "Looking at the photo with %s" % model)
    small = Image.open(job.photo)
    small.thumbnail((1280, 1280))
    buf = io.BytesIO()
    small.save(buf, "JPEG", quality=92)
    t = time.time()
    plan = json.loads(ollama_chat(model, LOOK_PROMPT, [b64(buf.getvalue())], LOOK_SCHEMA))
    W, H = job.W, job.H
    seen, objs = {}, []
    for o in plan.get("objects", []):
        b = [max(0.0, min(1000.0, float(v))) for v in (o.get("box") or [])[:4]]
        if len(b) != 4 or b[2] - b[0] < 3 or b[3] - b[1] < 3:
            continue
        oid = slug(o.get("name") or "object")
        seen[oid] = seen.get(oid, 0) + 1
        if seen[oid] > 1:
            oid += "-%d" % seen[oid]
        size = [max(0.02, float(v)) for v in (o.get("size_m") or [])[:3]]
        o.update(id=oid, box=b, size_m=size + [0.5] * (3 - len(size)),
                 box_px=[round(b[0] * W / 1000), round(b[1] * H / 1000), round(b[2] * W / 1000), round(b[3] * H / 1000)])
        objs.append(o)
    for o in objs:
        o["on_id"] = support_id(o.get("on") or "floor", o, objs)
    setting = plan.get("setting") if isinstance(plan.get("setting"), dict) else {}
    setting["indoors"] = bool(setting.get("indoors", True))
    plan.update(objects=objs, setting=setting, photo=job.photo, size_px=[W, H], model=model, version=LOOK_V,
                seconds=round(time.time() - t, 1))
    job.save("look.json", plan)
    return plan


NAME_STOP = set("the a an of on in at under with and near next to top small big large left right front back".split())
# What the vision model calls the ground it stands on ("snowy ground", "the grass"): never another object, even one
# whose name shares a word ("snowy bush").
GROUND = set("floor ground carpet rug terrain earth dirt soil grass lawn field snow sand gravel road street pavement "
             "sidewalk path courtyard hill hillside slope beach bedrock mud floorboards tiles".split())


def support_id(on, o, objs):
    """What an object stands on, as an object id: the vision model often says "desk" for "desk with hutch"."""
    on = on.strip().lower()
    if on in ("floor", "ground", "carpet", "rug", ""):
        return "floor"
    for q in objs:  # an object of that exact name wins ("rock" when there is one)
        if q is not o and (q["name"].lower() == on or q["id"] == slug(on)):
            return q["id"]
    if set(re.findall(r"[a-z]+", on)) & GROUND:
        return "floor"
    others = [q for q in objs if q is not o]
    for q in others:
        if q["name"].lower() == on or q["id"] == slug(on):
            return q["id"]
    if "wall" in on.split():
        return "wall"
    words = lambda s: {w for w in re.findall(r"[a-z]+", s.lower()) if w not in NAME_STOP and len(w) > 2}
    area = lambda q: (q["box_px"][2] - q["box_px"][0]) * (q["box_px"][3] - q["box_px"][1])
    best = max(others, key=lambda q: (len(words(on) & words(q["name"])), area(q)), default=None)
    return best["id"] if best and words(on) & words(best["name"]) else "floor"


def pick(plan, most):
    """The biggest objects first, up to most."""
    objs = sorted(plan["objects"], key=lambda o: -(o["box_px"][2] - o["box_px"][0]) * (o["box_px"][3] - o["box_px"][1]))
    keep = {o["id"] for o in objs[:most]}
    return [o for o in plan["objects"] if o["id"] in keep]


# ------------------------------------------------------------------ measure: MoGe-2 depth of the photo

def depth(job):
    cam = job.load("camera.json")
    if cam and os.path.exists(job.path("depth.glb")):
        return cam
    progress(0.035, "Measuring the room with MoGe-2")
    wf, _ = load_workflow("depth_api.json")
    name = comfy.upload(job.photo_png, "room3d-%s.png" % job.key)
    out, secs = comfy.run(fill(wf, {"image": name, "prefix": "room3d/%s-depth" % job.key}), "MoGe-2")
    glb = comfy.files(out, (".glb",))
    if not glb:
        raise RuntimeError("MoGe-2 saved no depth")
    put(job.path("depth.glb"), comfy.fetch(glb[0]))

    def num(node):
        for s in comfy.texts(out, node):
            m = re.search(r"[-+]?\d+(\.\d+)?", str(s))
            if m:
                return float(m.group(0))
        return None
    cam = {"fov_x_deg": num("7"), "fov_y_deg": num("9"), "width": job.W, "height": job.H, "seconds": round(secs, 1)}
    job.save("camera.json", cam)
    return cam


# ------------------------------------------------------------------ split: crops and cleaned-up pictures

def overlap(a, b):
    ix = max(0, min(a[2], b[2]) - max(a[0], b[0]))
    iy = max(0, min(a[3], b[3]) - max(a[1], b[1]))
    return ix * iy / max(1, (a[2] - a[0]) * (a[3] - a[1]))


def crops(job, plan, objs):
    info = {}
    im = Image.open(job.photo).convert("RGB")
    W, H = im.size
    for o in objs:
        x1, y1, x2, y2 = o["box_px"]
        side = int(max(x2 - x1, y2 - y1) * 1.25) + 16
        cx, cy = (x1 + x2) / 2, (y1 + y2) / 2
        sq = [int(cx - side / 2), int(cy - side / 2), int(cx - side / 2) + side, int(cy - side / 2) + side]
        p = job.path("crops", o["id"] + ".png")
        canvas = Image.new("RGB", (side, side), (200, 200, 200))  # outside the photo: plain grey to fill in
        canvas.paste(im.crop((max(0, sq[0]), max(0, sq[1]), min(W, sq[2]), min(H, sq[3]))), (max(0, sq[0]) - sq[0], max(0, sq[1]) - sq[1]))
        if side < 512:
            canvas = canvas.resize((768, 768), Image.LANCZOS)
        canvas.save(p)
        info[o["id"]] = {"square_px": sq, "tiny": max(x2 - x1, y2 - y1) < TINY_PX,
                         "touches_edge": x1 <= 2 or y1 <= 2 or x2 >= W - 2 or y2 >= H - 2,
                         "others": [q["name"] for q in plan["objects"] if q is not o and overlap(q["box_px"], sq) > 0.15]}
    return info


def isolate_prompt(o, c, W, H, indoors=True):
    others = [n for n in c["others"] if n != o["name"]]
    x1, y1, x2, y2 = o["box_px"]
    where = "the room" if indoors else "the scene"
    if indoors and (x2 - x1) * (y2 - y1) > 0.18 * W * H and (c["touches_edge"] or not o.get("whole", True) or len(others) >= 3):
        # Big cut-off furniture asked to stand alone gets redrawn from another side: only take away what's in front.
        # Not outdoors: a big tree or building kept in its scene goes to the 3D step with the sky, the ground and the
        # hills around it (a winter landscape's two trees came back as the whole landscape), so it stands alone too.
        return ("Remove %s from this photo and fill in what was behind them. Keep the %s and %s exactly as they are: "
                "same shape, colours, materials, position and camera angle. Change nothing else."
                % (", ".join("the " + n for n in others) or "everything in front of the " + o["name"], o["name"], where))
    # The look words stay out: they steer colours ("light wood" made a honey-coloured desk pale).
    setting = "the walls, the floor" if indoors else "the ground, the sky"
    text = ("Keep only the %s and remove everything else%s, %s and the background. Put the %s alone on a "
            "plain flat light grey background. Keep the %s exactly as it is in the photo: same shape, the same colours and "
            "materials as in the photo, same size, position and camera angle."
            % (o["name"], (": " + ", ".join(others)) if others else "", setting, o["name"], o["name"]))
    if not o.get("whole", True) or c["touches_edge"] or others:
        text += " Fill in the parts of the %s that are hidden or cut off, so the whole %s is visible." % (o["name"], o["name"])
    return text


def isolate(job, objs, info, seed, span, indoors=True):
    todo = [o for o in objs if not info[o["id"]]["tiny"]]
    wf0, meta = load_workflow("klein_edit_api.json")
    d = meta.get("defaults") or {}
    for i, o in enumerate(todo):
        dst = job.path("clean", o["id"] + ".png")
        with open(job.path("crops", o["id"] + ".png"), "rb") as f:
            crop = f.read()
        prompt = isolate_prompt(o, info[o["id"]], job.W, job.H, indoors)
        cached = os.path.join(CACHE, "clean", sha("isolate", ISOLATE_V, crop, prompt, seed) + ".png")
        a, b = span[0] + (span[1] - span[0]) * i / len(todo), span[0] + (span[1] - span[0]) * (i + 1) / len(todo)
        if not kept(cached):
            what = "Cleaning up the %s (%d of %d, FLUX.2 klein)" % (o["name"], i + 1, len(todo))
            progress(a, what)
            name = comfy.upload(crop, "room3d-%s-%s.png" % (job.key, o["id"]))
            wf = fill(wf0, {"prompt": prompt, "image": name, "seed": seed, "steps": d.get("steps", 4), "cfg": d.get("cfg", 1.0), "count": 1})
            out, _ = comfy.run(wf, "FLUX.2 klein", 900, lambda s: progress(a + (b - a) * min(0.9, s / 20), "%s… %ds" % (what, s)))
            pics = comfy.files(out, (".png", ".jpg", ".webp"))
            if not pics:
                raise RuntimeError("FLUX.2 klein made no picture of the %s" % o["name"])
            put(cached, comfy.fetch(pics[0]))
        shutil.copyfile(cached, dst)
        info[o["id"]]["prompt"] = prompt
    comfy.free()


# ------------------------------------------------------------------ work: one 3D object each

def configure_3d(wf, image, seed):
    for n in wf.values():
        if n["class_type"] == "LoadImage":
            n["inputs"]["image"] = image
        if n["class_type"] == "DecimateMesh":
            n["inputs"]["target_face_count"] = FACES
        if n["class_type"] == "PrimitiveBoolean" and (n.get("_meta") or {}).get("title") == "Boolean (Switch to Trellis2)":
            n["inputs"]["value"] = False  # Pixal3D: posed as the photo saw it, which the placing relies on
    ks = sorted([n for n in wf.values() if n["class_type"] == "KSampler"], key=lambda n: json.dumps(n["inputs"].get("seed")))
    for i, n in enumerate(ks):
        n["inputs"]["seed"] = (seed + i) % (2 ** 31)
    for k in [k for k, n in wf.items() if n["class_type"] == "Save3DAdvanced" and (n.get("_meta") or {}).get("title") == "untextured"]:
        del wf[k]
    return wf


def concept(o, seed, tick):
    """A picture of a small object drawn from its description (Z-Image Turbo), to model from."""
    wf, _ = load_workflow("concept_api.json")
    words = ("%s: %s. One single complete object, the whole of it in view and centred, seen from the front at a slight angle "
             "from above, on a plain light grey background, soft even studio lighting, sharp focus, no text, no other objects."
             % (o["name"], o.get("look", "").rstrip(".")))
    wf = fill(wf, {"prompt": words})
    for n in wf.values():
        if n["class_type"] == "KSampler":
            n["inputs"]["seed"] = seed
    out, _ = comfy.run(wf, "Z-Image Turbo", 600, tick)
    pics = comfy.files(out, (".png", ".jpg", ".webp"))
    if not pics:
        raise RuntimeError("Z-Image made no picture of the %s" % o["name"])
    return comfy.fetch(pics[0])


def make(job, objs, info, seed, span):
    wf0, meta = load_workflow("image_to_3d_api.json")
    expect = float(meta.get("expect_s", 90))
    made, failed = [], []
    for i, o in enumerate(objs):
        a, b = span[0] + (span[1] - span[0]) * i / len(objs), span[0] + (span[1] - span[0]) * (i + 1) / len(objs)
        what = "Making the %s in 3D (%d of %d, Pixal3D + TRELLIS.2)" % (o["name"], i + 1, len(objs))
        t = time.time()

        def tick(s, a=a, b=b, what=what):
            progress(a + (b - a) * min(0.95, (time.time() - t) / expect), "%s… %s" % (what, clock(time.time() - t)))
        try:
            pic_path = job.path("clean", o["id"] + ".png")
            if info[o["id"]]["tiny"]:
                drawn = job.path("clean", o["id"] + "-drawn.png")
                if not kept(drawn):
                    progress(a, "Drawing the %s from its description (too small in the photo)" % o["name"])
                    put(drawn, concept(o, seed, tick))
                pic_path = drawn
            with open(pic_path, "rb") as f:
                pic = f.read()
            cached = os.path.join(CACHE, "meshes", sha("make", pic, seed, FACES) + ".glb")
            if not os.path.exists(cached):
                progress(a, what)
                name = comfy.upload(pic, "room3d-%s-%s.png" % (job.key, o["id"]))
                out, _ = comfy.run(configure_3d(json.loads(json.dumps(wf0)), name, seed), "Pixal3D", 1800, tick)
                glbs = comfy.files(out, (".glb",))
                if not glbs:
                    raise RuntimeError("no GLB came back")
                put(cached, comfy.fetch(glbs[-1]))
            shutil.copyfile(cached, job.path("meshes", o["id"] + ".glb"))
            made.append(o)
            job.times[o["id"]] = round(time.time() - t, 1)
        except comfy.Gone:  # ComfyUI ended: none of the others would work out either
            raise
        except Exception as e:  # one object failing doesn't stop the room
            failed.append("%s (%s)" % (o["name"], str(e)[:120]))
            progress(b, "The %s didn't work out: %s" % (o["name"], str(e)[:100]))
    comfy.free()
    return made, failed


# ------------------------------------------------------------------ combine: Blender

def assemble(job, detail, span):
    """Runs blender/assemble_scene.py: on the NVIDIA GPU when the sandbox lets Blender see it (Vulkan), on a Mac's GPU
    (Metal, Blender's only backend there), else EEVEE in software (llvmpipe), which takes about a minute a picture."""
    gpu = os.path.exists("/dev/nvidia0")
    mac = sys.platform == "darwin"
    os.makedirs(job.path("tmp"), exist_ok=True)
    env = dict(os.environ, BLENDER_USER_RESOURCES=os.path.join(CACHE, "blender"), TMPDIR=job.path("tmp"))
    for f in ("render_photo_view.png", "render_orbit.png", "scene.glb", "assemble.json"):
        if os.path.exists(job.path(f)):
            os.remove(job.path(f))
    for use_gpu in ([True, False] if gpu else [False]):
        cmd = [BLENDER, "-b", "--factory-startup", "--disable-autoexec", "--python-exit-code", "1"]
        if use_gpu:
            cmd += ["--gpu-backend", "vulkan"]
        cmd += ["--python", os.path.join(HERE, "blender", "assemble_scene.py"), "--", job.dir, "--preset", detail,
                "--samples", "64" if use_gpu or mac else "32"]
        progress(span[0], "Building the scene in Blender: thinning and placing each object")
        t = time.time()
        with open(job.path("assemble.log"), "w", encoding="utf-8") as log:  # Blender's words, whatever this computer's own code page
            p = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env, encoding="utf-8", errors="replace")
            CHILD.append(p)
            for line in p.stdout:
                log.write(line)
                if line.startswith("room3d:"):
                    msg = line[len("room3d:"):].strip()
                    frac = span[0] + (span[1] - span[0]) * min(0.9, (time.time() - t) / (120 if use_gpu else 240))
                    progress(frac, ("Rendering in EEVEE" if msg.startswith("rendered") else "Blender: ") + ("" if msg.startswith("rendered") else msg[:150]))
            p.wait()
        if p.returncode == 0 and os.path.exists(job.path("render_photo_view.png")):
            shutil.rmtree(job.path("tmp"), ignore_errors=True)
            return job.load("assemble.json") or {}
    tail = open(job.path("assemble.log"), encoding="utf-8").read()[-1500:]
    if "no floor found" in tail or "no ground found" in tail:
        raise ValueError("I couldn't find the floor or the ground in this picture, so I couldn't stand anything on it. "
                         "For one object, ask for a 3D model instead.")
    raise RuntimeError("Blender failed: " + " ".join(tail.strip().splitlines()[-3:])[:400])


# ------------------------------------------------------------------ the files for the chat

def jpeg(src, dst, most=None, quality=90):
    im = Image.open(src).convert("RGB")
    if most:
        im.thumbnail((most, most))
    im.save(dst, "JPEG", quality=quality)


def sheets(job, objs, out_dir):
    photo = Image.open(job.photo).convert("RGB")
    rend = Image.open(job.path("render_photo_view.png")).convert("RGB").resize(photo.size)
    s = Image.new("RGB", (photo.width * 2 + 20, photo.height), (255, 255, 255))
    s.paste(photo, (0, 0))
    s.paste(rend, (photo.width + 20, 0))
    s.thumbnail((2000, 2000))
    s.save(os.path.join(out_dir, "photo-and-render.jpg"), "JPEG", quality=90)
    tiles = []
    for o in objs:
        for p in (job.path("crops", o["id"] + ".png"), job.path("clean", o["id"] + ".png"), job.path("clean", o["id"] + "-drawn.png")):
            if os.path.exists(p) and not (p.endswith("-drawn.png") and os.path.exists(job.path("clean", o["id"] + ".png"))):
                tiles.append((o["name"], Image.open(p).convert("RGB").resize((240, 240))))
    if tiles:
        cols = 6
        rows = (len(tiles) + cols - 1) // cols
        sheet = Image.new("RGB", (cols * 244, rows * 268), (28, 30, 33))
        d = ImageDraw.Draw(sheet)
        font = None
        for face in ("/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf", "/System/Library/Fonts/Supplemental/Arial.ttf",
                     "/Library/Fonts/Arial.ttf"):
            try:
                font = ImageFont.truetype(face, 15)
                break
            except Exception:
                continue
        for i, (name, t) in enumerate(tiles):
            x, y = (i % cols) * 244 + 2, (i // cols) * 268 + 2
            sheet.paste(t, (x, y + 24))
            d.text((x + 4, y + 4), name[:28], fill=(230, 230, 230), font=font)
        sheet.save(os.path.join(out_dir, "objects.jpg"), "JPEG", quality=88)


def prune():
    runs = sorted(glob.glob(os.path.join(CACHE, "runs", "*")), key=os.path.getmtime, reverse=True)
    for old in runs[KEEP_RUNS:]:
        shutil.rmtree(old, ignore_errors=True)
    files = sorted(glob.glob(os.path.join(CACHE, "meshes", "*")) + glob.glob(os.path.join(CACHE, "clean", "*")), key=os.path.getmtime, reverse=True)
    total = 0
    for f in files:
        total += os.path.getsize(f)
        if total > KEEP_BYTES:
            os.remove(f)


def nice(n):
    return "{:,}".format(int(n))


def main():
    out_dir = sys.argv[1] if len(sys.argv) > 1 else os.environ.get("CHIMERA_OUT", ".")
    signal.signal(signal.SIGTERM, stopped)
    try:
        req = json.load(sys.stdin)
    except Exception as e:
        print(json.dumps({"ok": False, "error": "bad input: %s" % e}))
        return 2
    img = req.get("image") or {}
    if not img.get("data_base64"):
        print(json.dumps({"ok": False, "error": "Attach a photo of the room or the scene to turn into a 3D scene.", "retryable": False}))
        return 2
    words = (req.get("request") or "").strip()
    tried = (os.environ.get("CHIMERA_STEP") or "").startswith("try-")  # picked by hand in the Heads window
    if words and not tried and not WANTS_3D.search(words):
        print(json.dumps({"ok": False, "retryable": False, "error":
                          "I turn a picture of a room or any other scene into a 3D scene, and your words don't ask for one "
                          "(they sound like a change to the picture), so I didn't start: it takes about 20 minutes. To get "
                          "the 3D scene, ask for it, for example \"turn this into a 3D scene\"."}))
        return 2
    opts = req.get("options") or {}
    if words:
        opts = {k: v for k, v in opts.items() if k not in SAYS or re.search(SAYS[k], words, re.I)}
    detail = {"low": "low", "high": "high"}.get(str(opts.get("detail", "mid")).lower(), "mid")
    most = max(1, min(24, int(opts.get("max_objects", 12))))
    seed = int(opts.get("seed", 1234))
    model, why = head.vision_model()
    if not model:
        print(json.dumps({"ok": False, "error": why, "retryable": True}))
        return 3
    if not BLENDER:
        print(json.dumps({"ok": False, "error": "Blender isn't installed on this computer.", "retryable": False}))
        return 3
    try:
        job = Job(base64.b64decode(img["data_base64"]))
        comfy.free()  # room on the GPU for the vision model
        plan = look(job, model)
        if not plan["objects"]:
            raise ValueError("I couldn't make out anything in this picture to make in 3D (%s looked at it)." % model)
        indoors = plan["setting"]["indoors"]
        cam = depth(job)
        objs = pick(plan, most)
        progress(0.055, "Found %d objects (%s): %s" % (len(objs), "indoors" if indoors else "outdoors",
                                                       ", ".join(o["name"] for o in objs)))
        info = crops(job, plan, objs)
        isolate(job, objs, info, seed, (0.06, 0.16), indoors)
        made, failed = make(job, objs, info, seed, (0.16, 0.9))
        if not made:
            raise RuntimeError("None of the objects could be made in 3D: " + "; ".join(failed))
        for f in os.listdir(job.path("meshes")):  # objects left out this time aren't placed
            if f.endswith(".glb") and f[:-4] not in {o["id"] for o in made}:
                os.remove(job.path("meshes", f))
        facts = assemble(job, detail, (0.9, 0.99))
        progress(0.995, "Packing the scene for the chat")
        files = []
        glb = "room.glb" if facts.get("mode") != "open" else "scene.glb"
        if os.path.exists(job.path("scene.glb")) and os.path.getsize(job.path("scene.glb")) <= MAX_FILE:
            shutil.copyfile(job.path("scene.glb"), os.path.join(out_dir, glb))
            files.append(glb)
        sheets(job, made, out_dir)
        files.append("photo-and-render.jpg")
        jpeg(job.path("render_orbit.png"), os.path.join(out_dir, "orbit-view.jpg"))
        files.append("orbit-view.jpg")
        if os.path.exists(os.path.join(out_dir, "objects.jpg")):
            files.append("objects.jpg")
        job.save("result.json", {"objects": [o["id"] for o in made], "failed": failed, "times": job.times, "seconds": round(time.time() - job.t0, 1)})
        tb, ta = facts.get("triangles_before", 0), facts.get("triangles_after", 0)
        camf = facts.get("camera", {})
        if facts.get("mode") == "open":
            setting = ("stood on the ground measured from the picture, with the rest of the picture (the far background and the "
                       "sky) around them")
        else:
            setting = "in a room built in colours sampled from the photo"
        tilt = camf.get("tilt_down_deg", 0) or 0
        summary = ("Rebuilt the %s as a 3D scene of %d objects: %s. Each was cut from the picture, cleaned up with FLUX.2 klein, "
                   "made in 3D with Pixal3D + TRELLIS.2 and placed where the picture shows it, %s (measured with MoGe-2: camera "
                   "%.2f m up, tilted %.0f degrees %s). Thinned for games (%s detail): %s -> %s triangles. %s opens in Blender, "
                   "Godot, Unity or Unreal; the Blender file with the lights and both cameras is %s. Took %s."
                   % ("room" if facts.get("mode") != "open" else "scene", len(made), ", ".join(o["name"] for o in made), setting,
                      camf.get("height_m", 0) or 0, abs(tilt), "down" if tilt >= 0 else "up", detail, nice(tb), nice(ta), glb,
                      job.path("scene.blend"), clock(time.time() - job.t0)))
        if facts.get("note"):
            summary += " " + facts["note"]
        if failed:
            summary += " Couldn't make: %s." % "; ".join(failed)
        if glb not in files:
            summary += " The scene's GLB came out larger than Chimera carries (32 MB), so it's only in the folder above."
        prune()
        progress(1.0, "Done")
        print(json.dumps({"ok": True, "summary": summary, "files": [{"path": f} for f in files]}))
        return 0
    except ValueError as e:
        comfy.free()
        print(json.dumps({"ok": False, "error": str(e), "retryable": False}))
        return 1
    except comfy.Gone as e:
        print(json.dumps({"ok": False, "error": "%s. Ask again: what's made so far is kept, and it goes on from there." % e, "retryable": True}))
        return 3
    except urllib.error.URLError as e:
        comfy.free()
        print(json.dumps({"ok": False, "error": "Couldn't reach ComfyUI or Ollama: %s" % e, "retryable": True}))
        return 3
    except Exception as e:
        comfy.free()
        print(json.dumps({"ok": False, "error": "%s: %s" % (type(e).__name__, str(e)[:500]), "retryable": False}))
        return 1


if __name__ == "__main__":
    sys.exit(main())
