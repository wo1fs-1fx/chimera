#!/usr/bin/env python3
"""Make the pages' 8-bit parts from the design kit's icons.json.

Writes web/icons.js (the icons the pages use, each a 16 x 16 block drawing in the
text's colour), the lights and fold arrows at the top of web/pixels.css (between its
two marker lines), and the small animations in web/icons/px-*.png (one row of frames
each, a block a pixel, scaled up by the page).

The kit (chimera-design/chimera-handoff/ui-icons) isn't in the repo; what this writes
is. Needs Pillow. Usage: python3 make_pixels.py path/to/icons.json
"""
import json, os, random, re, sys
from PIL import Image

HERE = os.path.dirname(os.path.abspath(__file__))
WEB = os.path.join(os.path.dirname(HERE), "web")

# The kit's icons in use, by where they show.
NAMES = """thumbs-up thumbs-down edit refresh search check close more-h sliders sidebar download users eye arrow-down
arrow-left arrow-right wrench link globe pool hourglass borrow folder folder-open file file-text file-html
file-css file-js file-json file-py file-md file-code file-csv file-zip file-audio file-video image model
terminal window computer laptop plug transfer""".split()

# Drawn here, on the kit's grid.
OWN = {
    # how hard a computer works (the user's pick, Dec 22 2026): app.js's loadIcon lights the faint blocks from
    # the bottom up, the bar on the card and the core of the chip
    "gpu": """
................
##..............
##############..
.#............##
.#...####....-.#
.#..##..##...-.#
.#.####.###..-.#
.#.#..###.#..-.#
.#.#.###..#..-.#
.#.###.####..-.#
.#..##..##...-.#
.#...####....-.#
.#............##
.##############.
..=.=.=.=.=.....
................""",
    "chip": """
................
...##..##..##...
...##..##..##...
.##############.
.###........###.
...#.------.#...
...#.------.#...
.###.------.###.
.###.------.###.
...#.------.#...
...#.------.#...
.###........###.
.##############.
...##..##..##...
...##..##..##...
................""",
    # the kit's, smaller, for a row that waits beside the computers'
    "hourglass-small": """
................
................
................
....########....
....########....
.....######.....
......####......
.......##.......
.......##.......
......#..#......
.....#.##.#.....
....########....
....########....
................
................
................""",
    # a chat's blocks packed into one full row, the rest thinning out below it
    "defrag": """
................
.###.###.###.###
.###.###.###.###
.###.###.###.###
................
.===.....===.===
.===.....===.===
.===.....===.===
................
.....===.....---
.....===.....---
.....===.....---
................
.---.....---....
.---.....---....
.---.....---....""",
    "star": """
................
.......##.......
.......##.......
......####......
......####......
.....######.....
.##############.
.##############.
..############..
...##########...
....########....
....########....
...##########...
...####..####...
..###......###..
................""",
}
LEVEL = {"#": 1, "=": .7, "-": .4}


def runs(cells):
    """Cells as horizontal runs (x, y, length), top to bottom."""
    out = []
    for x, y in sorted(set(cells), key=lambda c: (c[1], c[0])):
        if out and out[-1][1] == y and out[-1][0] + out[-1][2] == x:
            out[-1][2] += 1
        else:
            out.append([x, y, 1])
    return out


def blocks(cells):
    """The runs as path data, a run repeated on the rows below it drawn once, taller."""
    tall, done = [], {}
    for x, y, n in runs(cells):
        k = done.get((x, n))
        if k is not None and tall[k][1] + tall[k][3] == y:
            tall[k][3] += 1
        else:
            done[(x, n)] = len(tall)
            tall.append([x, y, n, 1])
    return "".join(f"M{x} {y}h{n}v{h}h-{n}z" for x, y, n, h in tall)


def bitmap(text):
    return [r.ljust(16, ".") for r in text.strip("\n").split("\n")]


def icon_paths(rows):
    by = {}
    for y, r in enumerate(rows):
        for x, c in enumerate(r):
            if c != ".":
                by.setdefault(c, []).append((x, y))
    out = ""
    for c in sorted(by, key="#a=-kwe".index):
        d = blocks(by[c])
        if c == "a":
            out += f'<path class="chi-a" d="{d}"/>'
        elif LEVEL.get(c, 1) != 1:
            out += f'<path opacity="{LEVEL[c]:g}" d="{d}"/>'
        else:
            out += f'<path d="{d}"/>'
    return out


# ---------- the lights: 3 x 3 blocks ----------
RING = [(0, 0), (1, 0), (2, 0), (2, 1), (2, 2), (1, 2), (0, 2), (0, 1)]
ALL = [(x, y) for y in range(3) for x in range(3)]


def light_frames(state):
    """Each frame of a state: {block: how lit}."""
    if state == "on":
        return [{c: 1 for c in ALL}]
    if state == "off":
        return [{c: .4 for c in RING}]
    if state == "idle":
        return [{**{c: .4 for c in RING}, (1, 1): 1}]
    if state == "warn":
        return [{c: 1 if 1 in c else .3 for c in ALL}]
    if state == "err":
        return [{c: 1 if (c[0] + c[1]) % 2 == 0 else .25 for c in ALL}]
    if state == "pause":
        return [{c: .25 if c[0] == 1 else 1 for c in ALL}]
    if state == "wait":  # the middle block blinks
        return [{**{c: .4 for c in RING}, (1, 1): v} for v in (1, 1, .15, .15)]
    if state == "load":  # one block and its tail go round
        tail = [1, .7, .5, .35, .22, .22, .22, .22]
        return [{RING[i]: tail[(k - i) % 8] for i in range(8)} for k in range(8)]
    if state == "busy":  # out from the middle: the middle, the sides, the corners
        near = lambda c: 0 if c == (1, 1) else 1 if 1 in c else 2
        lit = [[1, .3, .3], [.5, 1, .3], [.3, .5, 1], [.3, .3, .5]]
        return [{c: f[near(c)] for c in ALL} for f in lit]
    raise SystemExit("no light called " + state)


LIGHTS = ["on", "off", "idle", "warn", "err", "pause", "wait", "load", "busy"]


def light_svg(state, b, gap):
    """Its frames side by side, blocks of b with gap between them."""
    fr, size, by = light_frames(state), 3 * b + 2 * gap, {}
    for k, f in enumerate(fr):
        for (x, y), v in f.items():
            by.setdefault(v, []).append((k * size + x * (b + gap), y * (b + gap)))
    body = ""
    for v in sorted(by, reverse=True):
        d = "".join(f"M{x} {y}h{b}v{b}h-{b}z" for x, y in by[v])
        body += f"<path d='{d}'" + (f" opacity='{v:g}'" if v != 1 else "") + "/>"
    return svg_url(size * len(fr), size, body)


def svg_url(w, h, body):
    s = f"<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 {w} {h}' shape-rendering='crispEdges'>{body}</svg>"
    return 'url("data:image/svg+xml,' + s.replace("%", "%25").replace("<", "%3C").replace(">", "%3E").replace("#", "%23") + '")'


# The fold arrows: 8 x 8, a block a pixel, so they sit in a line of small text.
FOLD = {
    "right": ["........", "..#.....", "..##....", "..###...", "..####..", "..###...", "..##....", "..#....."],
    "down": ["........", "........", ".#######", "..#####.", "...###..", "....#...", "........", "........"],
}


def fold_svg(rows, fill=""):
    cells = [(x, y) for y, r in enumerate(rows) for x, c in enumerate(r) if c == "#"]
    return svg_url(8, 8, f"<path{' fill=' + repr(fill) if fill else ''} d='{blocks(cells)}'/>")


# ---------- the animations: one row of frames, a block a pixel ----------
SILVER, ICE, TEAL, GREY = (218, 221, 224), (147, 212, 238), (95, 196, 180), (143, 150, 157)
WHITE, LEAD, ROOM_LIT, ICON = (255, 255, 255), (91, 98, 106), (179, 157, 219), (179, 186, 192)  # ICON: app.css's .unit-ic


def strip(name, frames, w, h, pitch=1, mark=1, off=None):
    """frames: {colour: cells} each; a cell is mark pixels wide, pitch apart."""
    step = w * pitch  # with a gap, the last one separates the frames
    im = Image.new("RGBA", (step * len(frames), h * pitch), (0, 0, 0, 0))
    put = im.load()

    def cell(k, x, y, c):
        for dy in range(mark):
            for dx in range(mark):
                put[k * step + x * pitch + dx, y * pitch + dy] = c

    for k, f in enumerate(frames):
        if off:
            for y in range(h):
                for x in range(w):
                    cell(k, x, y, off if len(off) == 4 else off + (255,))
        for c, cells in f.items():
            for x, y in cells:
                if 0 <= x < w and 0 <= y < h:
                    cell(k, x, y, c if len(c) == 4 else c + (255,))
    path = os.path.join(WEB, "icons", f"px-{name}.png")
    im.save(path, optimize=True)
    print(f"icons/px-{name}.png  {len(frames)} frames of {step} x {im.height}, {os.path.getsize(path)} bytes")


def defrag(w=23, h=10, n=14):
    """A chat being summed up, the way a disk was tidied: its blocks are read one after another till none are left."""
    rnd = random.Random(3)
    order = [(x, y) for y in range(h) for x in range(w)]
    kind = {}
    for c in order[:int(w * h * .78)]:
        r = rnd.random()
        if r < .82:
            kind[c] = SILVER if r < .3 else ICE if r < .42 else TEAL if r < .66 else GREY
    used, out = [c for c in order if c in kind], []
    for k in range(n):
        done, f = int(max(0, k - 1) / (n - 2) * len(used)), {}
        for c in used[done:]:
            f.setdefault(kind[c], []).append(c)
        if 1 < k < n - 1:
            f[WHITE] = used[done:done + 3]
        out.append(f)
    return out


def cells_of(rows, dx=0, dy=0):
    return [(x + dx, y + dy) for y, r in enumerate(rows) for x, c in enumerate(r) if c == "#"]


def cable_out(kit):
    """Two computers and the cable between them, its plugs apart: one still picture, 44 x 13."""
    f = {ICON: cells_of(kit["laptop"], -2, -2) + cells_of(kit["laptop"], 30, -2)}
    f[LEAD] = [(x, y) for x in (*range(12, 16), *range(28, 32)) for y in (9, 10)]
    f[WHITE] = [(x, y) for x in range(16, 19) for y in range(7, 13)] + [(x, y) for x in (19, 20) for y in (8, 11)]
    f[WHITE] += [(x, y) for x in range(25, 28) for y in range(8, 12)]
    return [f]


def tethered(kit, name, n=12):
    """One of a pair's computers, the icon every other computer has: at rest, then with the other's work filling
    its screen, block by block."""
    screen = [(x, y) for y in range(4, 9) for x in range(*((5, 11) if name == "laptop" else (3, 13)))]
    out = [{ICON: cells_of(kit[name])}]
    for k in range(n):
        got = 3 + int(k / n * len(screen))
        out.append({SILVER: cells_of(kit[name]), ROOM_LIT: screen[:got], WHITE: screen[got:got + 1]})
    return out


def coming_up(w=14, h=10, n=12):
    """A picture on its way: hills, a sun and water coming out of noise, over and over."""
    bayer = [[0, 8, 2, 10], [12, 4, 14, 6], [3, 11, 1, 9], [15, 7, 13, 5]]
    rnd, img, out = random.Random(2), {}, []
    for y in range(h):
        for x in range(w):
            hill = 6.2 - 3.4 * max(0, 1 - abs(x - 4) / 3.4) - 2.2 * max(0, 1 - abs(x - 10) / 3)
            sun = (x - 11) ** 2 + (y - 2) ** 2 <= 2
            img[x, y] = 1 if sun else .62 if hill <= y < 8 else .34 if y >= 8 and (x + y) % 3 else 0
    noise = {c: rnd.random() for c in img}
    for k in range(n):
        t = min(1, k / (n - 4))
        f = {ICE: [], GREY: [], LEAD: []}
        for (x, y), v in img.items():
            lvl = v * t + noise[x, y] * .75 * (1 - t)
            if lvl > (bayer[y % 4][x % 4] + .5) / 16 * .9 + .08:
                f[ICE if v == 1 and t > .5 else GREY if lvl > .5 else LEAD].append((x, y))
        out.append(f)
    return out


def main(kit_path):
    kit = {i["name"]: i["bitmap"] for i in json.load(open(kit_path))["icons"] if i.get("bitmap")}
    rows = {**{n: kit[n] for n in NAMES}, **{n: bitmap(t) for n, t in OWN.items()}}
    with open(os.path.join(WEB, "icons.js"), "w") as f:
        f.write("// icons.js: the 8-bit icons the pages use, from the design kit, 16 × 16 blocks each, drawn in the text's\n"
                "// colour. Made by packaging/make_pixels.py: change the list there, not here. Loaded before app.js.\n"
                "const CHI = {\n")
        for n in sorted(rows):
            f.write(f"  {json.dumps(n)}: '{icon_paths(rows[n])}',\n")
        f.write("};\n// chi draws one of them.\n"
                "function chi(name, cls) {\n"
                "  return `<svg class=\"chi${cls ? \" \" + cls : \"\"}\" viewBox=\"0 0 16 16\" aria-hidden=\"true\">${CHI[name] || \"\"}</svg>`;\n}\n")
    css = ":root {\n"
    for s in LIGHTS:
        css += f"  --l-{s}: {light_svg(s, 3, 1)};\n  --s-{s}: {light_svg(s, 2, 1)};\n"
    for s, r in FOLD.items():
        css += f"  --fold-{s}: {fold_svg(r)};\n"
    # Two that can't be a mask: a menu's arrow and the icon before "Made room", in colours of their own.
    css += f"  --fold-menu: {fold_svg(FOLD['down'], '#8f969d')};\n"
    css += f"  --i-defrag: {svg_url(16, 16, icon_paths(rows['defrag']).replace(chr(34), chr(39)).replace('<path ', chr(60) + 'path fill=' + chr(39) + '#c7b8e6' + chr(39) + ' '))};\n"
    css += "}\n"
    path = os.path.join(WEB, "pixels.css")
    old = open(path).read() if os.path.exists(path) else "/* made: begin */\n/* made: end */\n"
    new = re.sub(r"(/\* made: begin[^\n]*\*/\n).*?(/\* made: end)", lambda m: m.group(1) + css + m.group(2), old, flags=re.S)
    open(path, "w").write(new)
    # Each twice the size it shows at, so its blocks are as sharp on a Retina screen.
    strip("defrag", defrag(), 23, 10, pitch=8, mark=6, off=(199, 184, 230, 30))
    # A block a pixel, nothing behind them: they stand in a row of ordinary icons.
    strip("cable-out", cable_out(kit), 44, 13)
    for n in ("laptop", "computer"):
        strip("tether-" + n, tethered(kit, n), 16, 16)
    strip("picture", coming_up(), 14, 10, pitch=3, mark=2, off=(218, 221, 224, 16))
    print("icons.js", os.path.getsize(os.path.join(WEB, "icons.js")), "bytes;", "pixels.css", len(new), "bytes")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit(__doc__)
    main(sys.argv[1])
