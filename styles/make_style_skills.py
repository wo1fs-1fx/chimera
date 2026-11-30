"""Makes the style skills' pages (app/skills/<style>/templates/<style>.html) from round 3's,
the pages the person graded: the same CSS and layout, with each Blender render as a picture
slot drawn in CSS (class ph), so a model has a small whole page to copy. Calling a style in a
chat (/signal) sends it. SKILL.md and tests/ beside each are written by hand.

    python3 styles/make_style_skills.py          # writes them
    python3 styles/make_style_skills.py --check  # says which are out of date, writes nothing
"""
import math, os, re, sys

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "round-3", "pages")
OUT = os.path.join(HERE, "..", "app", "skills")
MOST = 16_500  # bytes: what a local model rewrites quickly (TestChimerasOwnSkillsPassTheirTests)

IMG = re.compile(r'<img src="\{\{img:[a-z0-9_]+\}\}" alt="([^"]*)"((?: style="[^"]*")?)>')

SLOTS = "/* Picture slots, drawn in CSS: a real picture goes in as <img class=\"ph\" src=\"…\" alt=\"…\">. */\n.ph { width: 100%; height: 100%; min-height: 40px; object-fit: cover; }\n"

# Each style: its made-up name (the page's title), the selectors that styled its <img>s, now
# its slots, and how its slots are drawn.
STYLES = {
    "signal": {
        "brand": "Korvid",
        "css": [(".hero > img {", ".hero > .ph {"), (".photo img {", ".photo .ph {")],
        "art": """.photo .ph { position: absolute; inset: 0; }
div.ph { background:
  radial-gradient(ellipse 30% 12% at 68% 30%, rgba(232,232,228,.55), transparent),
  linear-gradient(180deg, #c6c7c3 0, #97999b 30%, #5a5c5e 45%, transparent 45.2%),
  linear-gradient(0deg, rgba(10,11,12,.6), transparent 40%),
  repeating-conic-gradient(from 2deg at 60% 41%, #2b2c2e 0 2.6deg, #4a4b4d 2.6deg 5.2deg); }
""",
    },
    "acid": {
        "brand": "Crux",
        "css": [(".shot > img {", ".shot > .ph {")],
        "art": """div.ph { background:
  radial-gradient(ellipse 34px 22px at 22% 18%, #141517 96%, transparent), radial-gradient(ellipse 18px 26px at 62% 12%, #f4f4ef 96%, transparent),
  radial-gradient(ellipse 30px 30px at 82% 34%, #d6ff3d 96%, transparent), radial-gradient(ellipse 52px 30px at 40% 52%, #f4f4ef 96%, transparent),
  radial-gradient(ellipse 24px 18px at 12% 66%, #d6ff3d 96%, transparent), radial-gradient(ellipse 22px 34px at 74% 68%, #141517 96%, transparent),
  radial-gradient(ellipse 40px 20px at 30% 84%, #141517 96%, transparent), radial-gradient(ellipse 16px 16px at 56% 82%, #d6ff3d 96%, transparent),
  linear-gradient(115deg, transparent 49.6%, rgba(0,0,0,.25) 50%, transparent 50.4%), linear-gradient(20deg, transparent 32%, rgba(255,255,255,.12) 32% 33%, transparent 33%),
  radial-gradient(rgba(0,0,0,.35) 2px, transparent 3px) 0 0 / 44px 44px, linear-gradient(160deg, #a9aaa4, #6e6f6a); }
""",
    },
    "lens": {
        "brand": "Hora",
        "css": [(".hero > img {", ".hero > .ph {"), (".wall figure img {", ".wall figure .ph {"), (".svc.pic img {", ".svc.pic > .ph {")],
        "art": """div.ph { background:
  radial-gradient(circle at 36% 60%, #9a2c1e 0 6px, #e2c08a 7px 11px, transparent 12px 38px, #b08a4c 39px 50px, #3b2b16 51px 54px, transparent 55px 104px, rgba(205,166,100,.6) 105px 108px, transparent 109px),
  radial-gradient(circle at 62% 38%, #7e2318 0 4px, #c9c2b2 5px 9px, transparent 10px 24px, #8c8272 25px 30px, transparent 31px 66px, #a07c45 67px 80px, transparent 81px),
  radial-gradient(circle at 74% 72%, #cfc8b9 0 3px, #6f695e 4px 22px, transparent 23px 34px, rgba(190,184,170,.55) 35px 37px, transparent 38px),
  linear-gradient(128deg, transparent 31%, rgba(160,156,146,.24) 32% 35%, rgba(90,86,80,.3) 36%, transparent 37% 64%, rgba(214,180,120,.18) 70%, transparent 76%),
  radial-gradient(circle at 16% 30%, #8c2a1e 0 3px, #d9b37a 4px 6px, transparent 7px),
  radial-gradient(90% 90% at 42% 54%, #4a3720, #1c140b 55%, #070503); }
""",
    },
    "harbor": {
        "brand": "Pelorus",
        "css": [(".port img {", ".port .ph {")],
        "art": """div.ph { background:
  linear-gradient(180deg, #000 0 38%, transparent 38%),
  repeating-linear-gradient(0deg, rgba(0,0,0,.55) 0 3px, transparent 3px 34px),
  repeating-linear-gradient(90deg, #2e6f8f 0 50px, #000 50px 53px, #9a5a48 53px 104px, #000 104px 107px, #3f8f8a 107px 158px, #000 158px 161px, #c19a5e 161px 212px, #000 212px 215px, #28477c 215px 270px); }
""",
    },
    "club": {
        "brand": "Wonk",
        "css": [(".photo img {", ".photo .ph {"), (".arch img {", ".arch .ph {")],
        "art": """div.ph { background:
  radial-gradient(circle at 13% 46%, #ffe0ee 0 9px, transparent 10px), radial-gradient(circle at 15% 56%, #ee5f9e 0 64px, transparent 65px),
  radial-gradient(circle at 33% 72%, #fff 0 5px, transparent 6px), radial-gradient(circle at 34% 78%, #d9f86a 0 42px, transparent 43px),
  radial-gradient(circle at 52% 52%, #ffd0c4 0 8px, transparent 9px), radial-gradient(circle at 54% 64%, #f0603a 0 58px, transparent 59px),
  radial-gradient(circle at 70% 76%, transparent 0 26px, #b6a0f6 27px 50px, transparent 51px),
  radial-gradient(circle at 85% 42%, #fff 0 7px, transparent 8px), radial-gradient(circle at 87% 52%, #b6a0f6 0 40px, transparent 41px),
  linear-gradient(180deg, #8ba9f2 0, #4a6fe0 58%, #2f4fc4 58.3%, #3c5ecf); }
""",
    },
    "race": {
        "brand": "Nightside",
        "css": [(".stage > img {", ".stage > .ph {")],
        "art": """.stage > .ph { height: auto; aspect-ratio: 32 / 19; }
div.ph { background:
  radial-gradient(ellipse 3% 7% at 42% 32%, rgba(255,255,255,.7), transparent),
  radial-gradient(ellipse 9% 1% at 47% 26%, rgba(255,255,255,.4), transparent),
  radial-gradient(ellipse 18% 32% at 50% 48%, transparent 0 88%, rgba(224,51,31,.45) 93%, transparent 99%),
  radial-gradient(ellipse 17% 31% at 50% 48%, #4a1012 0, #1b0607 55%, #070102 96%, transparent 100%),
  radial-gradient(ellipse 30% 9% at 50% 83%, rgba(224,51,31,.6), transparent),
  radial-gradient(ellipse at 50% 48%, #6a0f0f, #240406 45%, #0b0102 72%); }
""",
    },
    "blueprint": {
        "brand": "Atelier Vik",
        "css": [(".thumb img {", ".thumb .ph {"),
                # the line drawing below is in tenths of a metre, ten times the source's units
                (".wire path { stroke-width: .045; }", ".wire path { stroke-width: .45; }"),
                (".wire path.thin { stroke-width: .028; opacity: .75; }", ".wire path.thin { stroke-width: .3; opacity: .75; }"),
                (".wire path.plot { stroke-width: .03; opacity: .45; }", ".wire path.plot { stroke-width: .3; opacity: .45; }")],
        "art": """div.ph { background:
  repeating-linear-gradient(90deg, #f3b56c 0 13px, #1a1a19 13px 16px) 50% 60% / 64% 13% no-repeat,
  repeating-linear-gradient(90deg, #d8955a 0 9px, #1a1a19 9px 12px) 30% 74% / 52% 9% no-repeat,
  linear-gradient(#121212, #121212) 50% 50% / 80% 3% no-repeat, linear-gradient(#121212, #121212) 34% 67% / 66% 3% no-repeat,
  linear-gradient(#121212, #121212) 50% 81% / 90% 3% no-repeat,
  linear-gradient(180deg, #27304a 0, #7f6372 42%, #cc9576 58%, #1f2129 81%, #0e0f12); }
""",
    },
    "mosaic": {
        "brand": "Mira Studio",
        "css": [(".cell img {", ".cell .ph {"), (".shot figure img {", ".shot figure .ph {"), (".shot:hover figure img {", ".shot:hover figure .ph {")],
        "art": """div.ph { background:
  radial-gradient(ellipse 22% 22% at 50% 60%, #b9b9c2 0, #6f6f79 70%, transparent 72%),
  radial-gradient(ellipse 30% 5% at 54% 83%, rgba(40,40,52,.45), transparent),
  linear-gradient(180deg, #dcdce2 0 72%, #bcbcc6 72%, #cacad2); }
.shot:nth-child(2) div.ph, .cell:nth-child(3n) div.ph { background:
  linear-gradient(90deg, #83838d 50%, #9c9ca5 50%) 34% 74% / 26% 26% no-repeat,
  radial-gradient(ellipse 15% 15% at 66% 69%, #b6b6bf 0, #74747e 96%, transparent),
  radial-gradient(ellipse 34% 4% at 50% 87%, rgba(40,40,52,.45), transparent),
  linear-gradient(180deg, #cfcfd7 0 72%, #b0b0ba 72%, #c0c0c9); }
.shot:nth-child(3) div.ph, .cell:nth-child(5n) div.ph { background:
  radial-gradient(ellipse 15% 4% at 50% 40%, #a8a8b1 96%, transparent),
  linear-gradient(90deg, #6c6c76, #a2a2ab 45%, #62626c) 50% 68% / 30% 38% no-repeat,
  radial-gradient(ellipse 30% 4% at 52% 86%, rgba(40,40,52,.5), transparent),
  linear-gradient(180deg, #d6d6dd 0 72%, #b8b8c2 72%, #c6c6ce); }
.shot:nth-child(4) div.ph, .cell:nth-child(7n) div.ph { background:
  conic-gradient(from 150deg at 50% 0, #6a6a74 0 30deg, #8e8e98 30deg 60deg, transparent 0) 50% 66% / 52% 44% no-repeat,
  radial-gradient(ellipse 28% 4% at 50% 84%, rgba(40,40,52,.5), transparent),
  radial-gradient(ellipse 30% 20% at 50% 36%, rgba(255,250,240,.7), transparent),
  linear-gradient(180deg, #c4c4cd 0 72%, #a8a8b3 72%, #b8b8c2); }
""",
    },
}


def wireframe(azimuth=-34.0, elevation=24.0):
    """The pavilion's main lines, compact: its slabs, columns and glass walls, in tenths of a metre."""
    sys.path.insert(0, os.path.join(HERE, "round-3", "scenes"))
    from pavilion_geo import boxes
    a, e = math.radians(azimuth), math.radians(elevation)

    def project(x, y, z):
        sx = x * math.cos(a) - y * math.sin(a)
        depth = x * math.sin(a) + y * math.cos(a)
        return round(sx * 10), round(-(z * math.cos(e) + depth * math.sin(e)) * 10)

    paths, points = {"": [], "thin": [], "plot": []}, []

    def line(p, q, cls=""):
        p, q = project(*p), project(*q)
        points.extend((p, q))
        paths[cls].append("M%d %dL%d %d" % (p + q))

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

    for kind, (cx, cy, cz), (sx, sy, sz) in boxes():
        if kind == "slab":
            edges((cx, cy, cz), (sx, sy, sz))
        elif kind == "column":
            line((cx, cy, cz - sz / 2), (cx, cy, cz + sz / 2))
        elif kind == "glass":
            z0, z1 = cz - sz / 2, cz + sz / 2
            if sx > sy:  # a wall facing the front or the back
                p, q = (cx - sx / 2, cy), (cx + sx / 2, cy)
            else:
                p, q = (cx, cy - sy / 2), (cx, cy + sy / 2)
            for z in (z0, z1):
                line((p[0], p[1], z), (q[0], q[1], z), "thin")
            n = 4
            for k in range(n + 1):
                x, y = p[0] + (q[0] - p[0]) * k / n, p[1] + (q[1] - p[1]) * k / n
                line((x, y, z0), (x, y, z1), "thin")
    corners = [(-9.5, -7, 0), (9.5, -7, 0), (9.5, 6, 0), (-9.5, 6, 0)]
    for i in range(4):
        line(corners[i], corners[(i + 1) % 4], "plot")
    xs, ys = [p[0] for p in points], [p[1] for p in points]
    x0, y0, x1, y1 = min(xs) - 4, min(ys) - 4, max(xs) + 4, max(ys) + 4
    body = "".join('<path%s d="%s"/>' % (' class="%s"' % c if c else "", "".join(d)) for c, d in paths.items() if d)
    return ('<svg class="wire" viewBox="%d %d %d %d" fill="none" stroke="currentColor" role="img" '
            'aria-label="Line drawing of the pavilion">%s</svg>' % (x0, y0, x1 - x0, y1 - y0, body))


def slot(m):
    alt, style = m.group(1), m.group(2)
    if alt:
        return '<div class="ph" role="img" aria-label="%s"%s></div>' % (alt, style)
    return '<div class="ph"%s></div>' % style


def must(text, old, new, where):
    if old not in text:
        raise SystemExit("%s: %r isn't there" % (where, old))
    return text.replace(old, new)


def make(name):
    spec = STYLES[name]
    s = open(os.path.join(SRC, name + ".html"), encoding="utf-8").read()
    s = re.sub(r' data-part="[a-z]+"', "", s)  # what the grading page marked
    s = re.sub(r"<title>[^<]*</title>", "<title>%s</title>" % spec["brand"], s, count=1)
    head, rest = s.split("</style>", 1)
    head = must(head, "img { display: block; max-width: 100%; }", "img, .ph { display: block; max-width: 100%; }", name)
    for old, new in spec["css"]:
        head = must(head, old, new, name)
    left = re.findall(r"[^,{}\n]*(?<![\w.#-])img\b[^,{}]*\{", head.replace("img, .ph {", ""))
    if left:
        raise SystemExit("%s: still styling <img>: %s" % (name, left))
    rest = IMG.sub(slot, rest)
    if "{{wireframe}}" in rest:
        rest = rest.replace("{{wireframe}}", wireframe())
    if "{{" in rest:
        raise SystemExit("%s: a placeholder is left" % name)
    page = head + SLOTS + spec["art"] + "</style>" + rest
    # Indentation and blank lines cost a model tokens and say nothing here (no <pre>).
    page = "\n".join(line.strip() for line in page.split("\n") if line.strip()) + "\n"
    if len(page.encode()) > MOST:
        raise SystemExit("%s: %d bytes, over %d" % (name, len(page.encode()), MOST))
    return page


def main():
    check = "--check" in sys.argv[1:]
    stale = []
    for name in STYLES:
        page = make(name)
        path = os.path.join(OUT, name, "templates", name + ".html")
        old = open(path, encoding="utf-8").read() if os.path.exists(path) else ""
        if old == page:
            continue
        stale.append(name)
        if not check:
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "w", encoding="utf-8") as f:
                f.write(page)
        print("%s %s: %d bytes" % ("out of date" if check else "wrote", name, len(page.encode())))
    if check and stale:
        sys.exit(1)


if __name__ == "__main__":
    sys.dont_write_bytecode = True
    main()
