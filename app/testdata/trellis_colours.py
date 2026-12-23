"""What the TRELLIS.2 Head does with colours that drifted: trellis_colours.py <the Head's folder>

A toy of six boxes, its colours turned as TRELLIS.2 turns them (a teal comes back green), and a picture of it as it
should be, drawn here in a way of its own. Prints one JSON line of what came out.
"""
import colorsys, io, json, math, sys

sys.path.insert(0, sys.argv[1])
import job  # noqa: E402
import numpy as np  # noqa: E402
from PIL import Image, ImageDraw  # noqa: E402

COLOURS = {"teal": (39, 149, 154), "orange": (237, 124, 39), "cream": (237, 228, 203), "grey": (150, 150, 150), "red": (200, 40, 40), "dark": (40, 40, 44), "iron": (95, 95, 95)}
TOY = [("teal", (0, .55, 0), (.6, .5, .4)), ("orange", (0, 1.05, 0), (.45, .35, .38)), ("cream", (-.05, .58, .21), (.34, .26, .04)),
       ("grey", (.45, .75, .02), (.3, .12, .12)), ("red", (.1, 1.33, 0), (.1, .22, .1)), ("dark", (0, .15, .05), (.5, .3, .55)),
       ("iron", (0, .6, -.23), (.3, .3, .08))]  # on its back
OTHER = [("red", (0, .1, 0), (2, .2, .3)), ("grey", (.8, .5, 0), (.1, .8, .1))]
SIDES = [((0, 0, 1), (1, 0, 0), (0, 1, 0)), ((0, 0, -1), (-1, 0, 0), (0, 1, 0)), ((1, 0, 0), (0, 0, -1), (0, 1, 0)),
         ((-1, 0, 0), (0, 0, 1), (0, 1, 0)), ((0, 1, 0), (1, 0, 0), (0, 0, -1)), ((0, -1, 0), (1, 0, 0), (0, 0, 1))]


def boxes(toy):
    """Each side of each box: its colour, the way it faces, and its corners, the way a clock doesn't go."""
    for name, mid, size in toy:
        mid, half = np.array(mid, float), np.array(size, float) / 2
        for n, u, v in SIDES:
            n, u, v = (np.array(a, float) * half for a in (n, u, v))
            yield name, n / np.linalg.norm(n), [mid + n - u - v, mid + n + u - v, mid + n + u + v, mid + n - u + v]


def model(toy, colours):
    """A GLB of it, its colours in one picture."""
    names = list(COLOURS)
    pos, uv, tri = [], [], []
    for name, _, corners in boxes(toy):
        at = len(pos)
        pos += corners
        uv += [((names.index(name) + .5) / len(names), .5)] * 4
        tri += [(at, at + 1, at + 2), (at, at + 2, at + 3)]
    tex = np.zeros((16, 16 * len(names), 3), dtype=np.uint8)
    for i, name in enumerate(names):
        tex[:, 16 * i:16 * (i + 1)] = colours[name]
    b = io.BytesIO()
    Image.fromarray(tex).save(b, "PNG")
    pos, uv, tri = np.array(pos, dtype="<f4"), np.array(uv, dtype="<f4"), np.array(tri, dtype="<u4")
    return job.write_glb({
        "asset": {"version": "2.0"}, "scene": 0, "scenes": [{"nodes": [0]}], "nodes": [{"mesh": 0}],
        "meshes": [{"primitives": [{"attributes": {"POSITION": 0, "TEXCOORD_0": 1}, "indices": 2, "material": 0}]}],
        "materials": [{"pbrMetallicRoughness": {"baseColorTexture": {"index": 0}}}], "textures": [{"source": 0}], "images": [{"bufferView": 3, "mimeType": "image/png"}],
        "accessors": [{"bufferView": 0, "componentType": 5126, "count": len(pos), "type": "VEC3"}, {"bufferView": 1, "componentType": 5126, "count": len(uv), "type": "VEC2"},
                      {"bufferView": 2, "componentType": 5125, "count": tri.size, "type": "SCALAR"}],
        "bufferViews": [{}, {}, {}, {}]}, [pos.tobytes(), uv.tobytes(), tri.tobytes(), b.getvalue()])


def picture(toy, yaw, pitch):
    """It as a camera sees it, on black, with a light from the upper left; and its outline."""
    t, f = math.radians(yaw), math.radians(pitch)
    to = np.array([math.sin(t) * math.cos(f), math.sin(f), math.cos(t) * math.cos(f)])
    right, up = np.array([math.cos(t), 0, -math.sin(t)]), None
    up = np.cross(to, right)
    im, out = Image.new("RGB", (700, 700)), Image.new("L", (700, 700))
    mid = np.array([0, .7, 0])
    for name, n, corners in sorted(boxes(toy), key=lambda s: np.mean([c @ to for c in s[2]])):  # the furthest first
        flat = [((c - mid) @ right, (c - mid) @ up, 4 - (c - mid) @ to) for c in corners]
        flat = [(350 + 1500 * x / z, 350 - 1500 * y / z) for x, y, z in flat]
        if n @ to > 0:
            light = .78 + .22 * max(0, n @ np.array([-.5, .7, .5]))
            ImageDraw.Draw(im).polygon(flat, fill=tuple(int(c * light) for c in COLOURS[name]))
            ImageDraw.Draw(out).polygon(flat, fill=255)
    return im, out


def drifted(c):
    h, s, v = colorsys.rgb_to_hsv(*(x / 255 for x in c))
    return tuple(round(255 * x) for x in colorsys.hsv_to_rgb((h - .1) % 1, s, v * .8))


def base_colours(glb):
    doc, views = job.parts(glb)
    a = np.asarray(Image.open(io.BytesIO(views[doc["images"][0]["bufferView"]])).convert("RGB"))
    return {name: [int(x) for x in a[8, 16 * i + 8]] for i, name in enumerate(COLOURS)}


def after(glb, im, out):
    bring = job.to_picture(glb, im, out)
    done, _ = job.finish(glb, "toy", 95, bring)
    return {"changed": bring is not None, "colours": base_colours(done)}


def shown(bring):
    """The preview's colour for a side of the teal that faces the camera."""
    flat, normal = Image.new("RGB", (64, 64), wrong["teal"]), Image.new("RGB", (64, 64), (128, 128, 255))
    return list(job.preview([job.png(flat)], [job.png(normal)], True, bring).getpixel((32, 32)))


wrong = {k: drifted(c) for k, c in COLOURS.items()}
im, out = picture(TOY, 34, 17)
print(json.dumps({
    "should": COLOURS, "were": wrong, "shown": shown(job.to_picture(model(TOY, wrong), im, out)),
    "drifted": after(model(TOY, wrong), im, out),
    "behind": after(model(TOY, wrong), *picture(TOY, -142, 25)),
    "right already": after(model(TOY, COLOURS), im, out),
    "something else": after(model(TOY, wrong), *picture(OTHER, 10, 10)),
    "nothing in it": job.to_picture(model(TOY, wrong), Image.new("RGB", (64, 64)), Image.new("L", (64, 64))) is None,
    "not a model": job.to_picture(b"glTF but not really, at some length", im, out) is None,
}))
