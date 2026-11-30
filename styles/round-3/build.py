"""Builds round 3 of the style lab: whole pages made after the user's reference screenshots.

    python3 styles/round-3/build.py --out <folder> [--cache <folder>] [--only page,...]

Pictures are rendered by Blender from scenes/*.py (only when missing or older than their
scripts), graded here (black and white, contrast, grain), and packed into each page as data
URIs, so a page is one file under Chimera's 2 MB. pages/<id>.html are the templates:
{{img:name}} is a picture, {{wireframe}} the pavilion's line drawing."""
import argparse, base64, io, json, math, os, subprocess, sys

sys.dont_write_bytecode = True

import numpy as np
from PIL import Image

HERE = os.path.dirname(os.path.abspath(__file__))
SCENES = os.path.join(HERE, "scenes")
BLENDER = os.environ.get("BLENDER", "/Applications/Blender.app/Contents/MacOS/Blender")

# render name: (scene script, extra arguments)
RENDERS = {
    "drone-hero": ("drone.py", ["hero"]), "drone-close": ("drone.py", ["close"]), "drone-field": ("drone.py", ["field"]),
    "climb": ("climb.py", []), "watch": ("watch.py", []), **{"watch-%d" % i: ("watch.py", [str(i)]) for i in range(6)},
    "port": ("port.py", []), "toys": ("toys.py", []), "helmet": ("helmet.py", []), "pavilion": ("pavilion.py", []),
    **{"still-%s" % s: ("stills.py", [s]) for s in ("vase", "mug", "lamp", "shapes")},
}
DEPENDS = {"pavilion.py": ["pavilion_geo.py"]}

# picture name: (render, width, quality, grade)
PICTURES = {
    "drone_hero": ("drone-hero", 1600, 70, {"mono": True, "levels": (0.02, 0.93, 0.95), "grain": 0.018}),
    "drone_close": ("drone-close", 760, 74, {"mono": True, "levels": (0.0, 0.85, 0.85), "grain": 0.022}),
    "drone_field": ("drone-field", 720, 70, {"mono": True, "levels": (0.04, 0.75, 0.9), "grain": 0.02}),
    "climb": ("climb", 820, 78, {"levels": (0.02, 0.92, 0.95), "grain": 0.012}),
    "watch": ("watch", 1500, 72, {"levels": (0.03, 1.02, 1.22), "saturation": 0.82, "grain": 0.028, "vignette": 0.45}),
    **{"watch_%d" % i: ("watch-%d" % i, 360, 72, {"levels": (0.03, 1.0, 1.2), "saturation": 0.8, "grain": 0.02}) for i in range(6)},
    "port": ("port", 1500, 66, {"levels": (0.0, 0.85, 0.9), "grain": 0.012}),
    "toys": ("toys", 1600, 80, {}),
    "helmet": ("helmet", 1500, 76, {"levels": (0.0, 0.97, 1.02), "grain": 0.014}),
    "pavilion": ("pavilion", 600, 76, {"levels": (0.0, 0.95, 0.95), "grain": 0.014}),
    "still_vase": ("still-vase", 440, 76, {"mono": True, "levels": (0.04, 0.82, 0.85), "grain": 0.02}),
    "still_mug": ("still-mug", 440, 76, {"mono": True, "levels": (0.04, 0.82, 0.85), "grain": 0.02}),
    "still_lamp": ("still-lamp", 440, 76, {"mono": True, "levels": (0.0, 0.8, 0.85), "grain": 0.02}),
    "still_shapes": ("still-shapes", 440, 76, {"mono": True, "levels": (0.04, 0.82, 0.85), "grain": 0.02}),
}


def render(name, cache):
    scene, extra = RENDERS[name]
    out = os.path.join(cache, name + ".png")
    deps = [os.path.join(SCENES, f) for f in [scene, "lib.py"] + DEPENDS.get(scene, [])]
    if os.path.exists(out) and os.path.getmtime(out) >= max(map(os.path.getmtime, deps)):
        return out
    print("rendering %s…" % name, flush=True)
    r = subprocess.run([BLENDER, "-b", "--factory-startup", "--python", os.path.join(SCENES, scene), "--", out] + extra,
                       capture_output=True, text=True)
    if not os.path.exists(out) or "Traceback" in r.stdout + r.stderr:
        sys.exit("render %s failed:\n%s" % (name, (r.stdout + r.stderr)[-2000:]))
    return out


def grade(path, width, quality, g):
    im = Image.open(path).convert("RGB")
    im = im.resize((width, round(im.height * width / im.width)), Image.LANCZOS)
    a = np.asarray(im, dtype=np.float32) / 255.0
    lum = (a @ np.array([0.2126, 0.7152, 0.0722], dtype=np.float32))[..., None]
    if g.get("mono"):
        a = np.repeat(lum, 3, axis=2)
    elif "saturation" in g:
        a = lum + (a - lum) * g["saturation"]
    if "levels" in g:
        lo, hi, gamma = g["levels"]
        a = np.clip((a - lo) / (hi - lo), 0, 1) ** gamma
    if "vignette" in g:
        h, w = a.shape[:2]
        y, x = np.mgrid[0:h, 0:w]
        r = np.sqrt(((x - w / 2) / (w / 2)) ** 2 + ((y - h / 2) / (h / 2)) ** 2)
        a *= (1 - g["vignette"] * np.clip(r - 0.35, 0, 1))[..., None]
    if "grain" in g:
        rng = np.random.default_rng(7)
        a = np.clip(a + rng.normal(0, g["grain"], a.shape[:2])[..., None], 0, 1)
    buf = io.BytesIO()
    Image.fromarray((a * 255 + 0.5).astype(np.uint8)).save(buf, "WEBP", quality=quality, method=6)
    return "data:image/webp;base64," + base64.b64encode(buf.getvalue()).decode()


def wireframe(azimuth=-34.0, elevation=24.0):
    """The pavilion's boxes as lines, seen from the front left, with the plot around it."""
    sys.path.insert(0, SCENES)
    from pavilion_geo import boxes
    a, e = math.radians(azimuth), math.radians(elevation)

    def project(x, y, z):
        sx = x * math.cos(a) - y * math.sin(a)
        depth = x * math.sin(a) + y * math.cos(a)
        return sx, -(z * math.cos(e) + depth * math.sin(e))

    lines, points = [], []

    def line(p, q, cls=""):
        p, q = project(*p), project(*q)
        points.extend((p, q))
        lines.append((p, q, cls))

    def edges(c, s, cls=""):
        (cx, cy, cz), (sx, sy, sz) = c, s
        xs, ys, zs = (cx - sx / 2, cx + sx / 2), (cy - sy / 2, cy + sy / 2), (cz - sz / 2, cz + sz / 2)
        for y in ys:
            for z in zs:
                line((xs[0], y, z), (xs[1], y, z), cls)
        for x in xs:
            for z in zs:
                line((x, ys[0], z), (x, ys[1], z), cls)
        for x in xs:
            for y in ys:
                line((x, y, zs[0]), (x, y, zs[1]), cls)

    for kind, c, s in boxes():
        if kind == "glass":
            continue
        edges(c, s, "thin" if kind in ("mullion", "furniture", "stair") else "")
    for w, d, cls in ((19.0, 13.0, "plot"), (20.2, 14.0, "plot")):
        corners = [(-w / 2, -d / 2 - 0.5, 0), (w / 2, -d / 2 - 0.5, 0), (w / 2, d / 2 - 0.5, 0), (-w / 2, d / 2 - 0.5, 0)]
        for i in range(4):
            line(corners[i], corners[(i + 1) % 4], cls)
    xs, ys = [p[0] for p in points], [p[1] for p in points]
    x0, y0, x1, y1 = min(xs) - 0.4, min(ys) - 0.4, max(xs) + 0.4, max(ys) + 0.4
    body = "".join('<path class="%s" d="M%.3f %.3fL%.3f %.3f"/>' % (cls, p[0], p[1], q[0], q[1]) for p, q, cls in lines)
    return ('<svg class="wire" viewBox="%.2f %.2f %.2f %.2f" fill="none" stroke="currentColor" role="img" '
            'aria-label="Line drawing of the pavilion">%s</svg>' % (x0, y0, x1 - x0, y1 - y0, body))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", required=True)
    ap.add_argument("--cache", default=os.path.expanduser("~/Library/Caches/chimera-styles/round-3"))
    ap.add_argument("--only", default="")
    opt = ap.parse_args()
    os.makedirs(opt.cache, exist_ok=True)
    os.makedirs(opt.out, exist_ok=True)
    spec = json.load(open(os.path.join(HERE, "round.src.json")))
    only = set(filter(None, opt.only.split(",")))
    pictures = {}

    def picture(name):
        if name not in pictures:
            r, width, quality, g = PICTURES[name]
            pictures[name] = grade(render(r, opt.cache), width, quality, g)
        return pictures[name]

    listed, bad = [], []
    for st in spec["styles"]:
        src = os.path.join(HERE, "pages", st["id"] + ".html")
        listed.append({"id": st["id"], "name": st["name"], "description": st["description"], "file": st["id"] + ".html"})
        if only and st["id"] not in only:
            continue
        if not os.path.exists(src):
            bad.append("%s: no page template" % st["id"])
            continue
        page = open(src).read()
        while "{{img:" in page:
            i = page.index("{{img:")
            j = page.index("}}", i)
            page = page[:i] + picture(page[i + 6:j]) + page[j + 2:]
        if "{{wireframe}}" in page:
            page = page.replace("{{wireframe}}", wireframe())
        size = len(page.encode())
        open(os.path.join(opt.out, st["id"] + ".html"), "w").write(page)
        print("%-10s %7.0f KB" % (st["id"], size / 1024))
        if size >= 2 << 20:
            bad.append("%s: %d bytes, over Chimera's 2 MB" % (st["id"], size))
    json.dump({"name": spec["name"], "made": spec["made"], "about": spec["about"], "parts": spec["parts"], "styles": listed},
              open(os.path.join(opt.out, "round.json"), "w"), indent=1)
    if bad:
        sys.exit("NOT READY:\n" + "\n".join(bad))
    print("%d pages in %s" % (len(listed), opt.out))


if __name__ == "__main__":
    main()
