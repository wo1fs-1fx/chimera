"""Makes the perception study's pictures: builds and renders the three machines in background Blender
(vmc_scene.py), checks which changes the camera shows, and composes every pair's presentations and the
filmstrips. Writes <scratch>/manifest.json, which ask.py runs.

    python3 make_study.py [--scratch DIR] [--blender PATH] [--skip-render]

Presentations of a pair (BEFORE and AFTER of the same view):
  A   two separate pictures, the clay pass
  B   one picture, BEFORE | AFTER side by side, labelled
  C   as B, with the changed area boxed in red on AFTER (from the clay pass's pixel difference)
  D   as C, plus the measured line in words
  E   the measured line alone, no picture
  BP  as B in the parts pass, with its legend under the panels
Repaints show only in the parts pass, so their pairs are asked in BP alone.
"""
import argparse, json, os, random, subprocess, sys, time
from collections import deque

import numpy as np
from PIL import Image, ImageDraw, ImageFilter, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import machines as M  # noqa: E402

# Where renders, pictures and answers go; VMC_PERCEPTION_DIR moves them.
SCRATCH = os.environ.get("VMC_PERCEPTION_DIR", "/tmp/chimera-vmc/perception")
BLENDER = "/Applications/Blender 3.app/Contents/MacOS/Blender"
W, H = 1024, 640
GREY = (128, 128, 128)
BAR = (32, 32, 32)
FONT = "/System/Library/Fonts/Supplemental/Arial.ttf"
BOLD = "/System/Library/Fonts/Supplemental/Arial Bold.ttf"

# The parts pass's colours, biggest part first (distinct hues; grey is "not in the legend").
PALETTE = [(230, 25, 75), (60, 180, 75), (67, 99, 216), (255, 225, 25), (245, 130, 49), (145, 30, 180),
           (66, 212, 244), (240, 50, 230), (191, 239, 69), (250, 190, 212), (70, 153, 144), (220, 190, 255),
           (154, 99, 36), (255, 250, 200), (128, 0, 0), (170, 255, 195), (128, 128, 0), (255, 216, 177),
           (0, 0, 117), (255, 255, 255)]
REPAINT = [(0, 0, 117), (128, 128, 0), (255, 216, 177), (255, 255, 255), (0, 0, 0)]

STRIP_LENGTHS = (8, 12)
TILES = (96, 128)  # the tile's long side in pixels


def font(size, bold=False):
    return ImageFont.truetype(BOLD if bold else FONT, size)


def render_machine(name, scratch, blender, states):
    m = M.MACHINES[name]
    out = os.path.join(scratch, "renders", name)
    job = {"kit": os.path.join(M.KIT_DIR, "kit.py"), "build": m["build"], "names": m["names"],
           "blend": os.path.join(scratch, "blend", name + ".blend"), "out": out, "width": W, "height": H,
           "states": states, "palette": [list(c) for c in PALETTE], "repaint": [list(c) for c in REPAINT]}
    os.makedirs(out, exist_ok=True)
    path = os.path.join(scratch, "jobs", name + ".json")
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        json.dump(job, f, indent=1)
    t0 = time.time()
    log = os.path.join(scratch, "jobs", name + ".log")
    with open(log, "w") as f:
        p = subprocess.run([blender, "-b", "--factory-startup", "--python-exit-code", "1",
                            "--python", os.path.join(HERE, "vmc_scene.py"), "--", path],
                           stdout=f, stderr=subprocess.STDOUT, timeout=3600)
    if p.returncode != 0:
        raise SystemExit("Blender failed for %s, see %s" % (name, log))
    print("rendered %s in %.0f s" % (name, time.time() - t0), flush=True)


def states_for(name):
    st = [{"id": "base"}, {"id": "base2", "kind": "none"}]
    for cid, part, kind, view, p in M.CHANGES[name] + M.STRIP_CHANGES.get(name, []):
        st.append(dict({"id": cid, "part": part, "kind": kind, "view": view}, **p))
    return st


def load(path, bg=GREY):
    im = Image.open(path)
    if im.mode == "RGBA":
        back = Image.new("RGBA", im.size, bg + (255,))
        back.alpha_composite(im)
        im = back
    return im.convert("RGB")


def ids_diff(a, b):
    x = np.asarray(Image.open(a).convert("RGB"), np.int16)
    y = np.asarray(Image.open(b).convert("RGB"), np.int16)
    return int(np.count_nonzero(np.abs(x - y).max(axis=2) > 12))


def regions(before, after, thresh=16, grow=9):
    """Where the clay pictures differ: grown a little, joined, as boxes (x0, y0, x1, y1)."""
    x = np.asarray(before, np.int16)
    y = np.asarray(after, np.int16)
    diff = np.abs(x - y).max(axis=2) > thresh
    changed = int(np.count_nonzero(diff))
    if not changed:
        return [], 0
    mask = Image.fromarray((diff * 255).astype(np.uint8)).filter(ImageFilter.MaxFilter(grow))
    m = np.asarray(mask) > 0
    # components on a 4x smaller grid (an 8-neighbour flood fill)
    s = 4
    hh, ww = m.shape[0] // s, m.shape[1] // s
    g = m[:hh * s, :ww * s].reshape(hh, s, ww, s).any(axis=(1, 3))
    seen = np.zeros_like(g)
    boxes = []
    for i in range(hh):
        for j in range(ww):
            if g[i, j] and not seen[i, j]:
                q = deque([(i, j)])
                seen[i, j] = True
                y0, y1, x0, x1 = i, i, j, j
                while q:
                    a, b = q.popleft()
                    y0, y1, x0, x1 = min(y0, a), max(y1, a), min(x0, b), max(x1, b)
                    for da in (-1, 0, 1):
                        for db in (-1, 0, 1):
                            na, nb = a + da, b + db
                            if 0 <= na < hh and 0 <= nb < ww and g[na, nb] and not seen[na, nb]:
                                seen[na, nb] = True
                                q.append((na, nb))
                boxes.append([x0 * s, y0 * s, (x1 + 1) * s, (y1 + 1) * s])
    # pad and join boxes that touch
    pad = 6
    boxes = [[max(0, b[0] - pad), max(0, b[1] - pad), min(W - 1, b[2] + pad), min(H - 1, b[3] + pad)] for b in boxes]
    merged = True
    while merged:
        merged = False
        for a in range(len(boxes)):
            for b in range(a + 1, len(boxes)):
                p, q = boxes[a], boxes[b]
                if p[0] <= q[2] + 4 and q[0] <= p[2] + 4 and p[1] <= q[3] + 4 and q[1] <= p[3] + 4:
                    boxes[a] = [min(p[0], q[0]), min(p[1], q[1]), max(p[2], q[2]), max(p[3], q[3])]
                    del boxes[b]
                    merged = True
                    break
            if merged:
                break
    return boxes, changed


def side_by_side(left, right, boxes=None, legend=None):
    gap, bar = 16, 48
    w = left.width + gap + right.width
    legend_h = 0
    if legend:
        rows = (len(legend) + 3) // 4
        legend_h = 16 + rows * 34
    im = Image.new("RGB", (w, bar + left.height + legend_h), BAR)
    im.paste(left, (0, bar))
    im.paste(right, (left.width + gap, bar))
    d = ImageDraw.Draw(im)
    f = font(30, bold=True)
    for text, x0, pw in (("BEFORE", 0, left.width), ("AFTER", left.width + gap, right.width)):
        tw = d.textlength(text, font=f)
        d.text((x0 + (pw - tw) / 2, 8), text, fill=(255, 255, 255), font=f)
    for b in boxes or []:
        ox = left.width + gap
        d.rectangle([ox + b[0], bar + b[1], ox + b[2], bar + b[3]], outline=(255, 0, 0), width=4)
    if legend:
        f = font(22)
        y0 = bar + left.height + 12
        for i, (name, col) in enumerate(legend):
            r, c = divmod(i, 4)
            x, y = 16 + c * (w // 4), y0 + r * 34
            d.rectangle([x, y + 2, x + 24, y + 26], fill=tuple(col), outline=(255, 255, 255), width=1)
            d.text((x + 34, y + 1), name, fill=(255, 255, 255), font=f)
    return im


def strip(tiles, tile):
    th = round(tile * H / W)
    gap, lab = 6, 16 if tile >= 128 else 14
    f = font(lab - 2, bold=True)
    im = Image.new("RGB", (gap + len(tiles) * (tile + gap), gap + th + 4 + lab + gap), BAR)
    d = ImageDraw.Draw(im)
    for i, t in enumerate(tiles):
        x = gap + i * (tile + gap)
        im.paste(t.resize((tile, th), Image.LANCZOS), (x, gap))
        text = "R%d" % (i + 1)
        tw = d.textlength(text, font=f)
        d.text((x + (tile - tw) / 2, gap + th + 3), text, fill=(255, 255, 255), font=f)
    return im


def order_pairs(pairs, seed=7):
    """A stable order whose every prefix mixes the kinds, machines and views: if the run must be cut,
    it's cut from the end, evenly."""
    rng = random.Random(seed)
    by = {}
    for p in pairs:
        by.setdefault(p["kind"], []).append(p)
    for k, lst in by.items():
        rng.shuffle(lst)
        groups = {}
        for p in lst:
            groups.setdefault(p["machine"], []).append(p)
        spread = []  # round robin over the machines inside each kind
        while any(groups.values()):
            for name in sorted(groups):
                if groups[name]:
                    spread.append(groups[name].pop(0))
        by[k] = spread
    kinds = ["moved", "turned", "resized", "removed", "mirrored", "none", "repainted"]
    out = []
    while any(by.get(k) for k in kinds):
        for k in kinds:
            if by.get(k):
                out.append(by[k].pop(0))
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--scratch", default=SCRATCH)
    ap.add_argument("--blender", default=BLENDER)
    ap.add_argument("--skip-render", action="store_true")
    a = ap.parse_args()
    scratch = a.scratch
    if not a.skip_render:
        for name in M.MACHINES:
            render_machine(name, scratch, a.blender, states_for(name))

    pairs, strips, notes = [], [], []
    det = {}
    for name, m in M.MACHINES.items():
        rd = os.path.join(scratch, "renders", name)
        facts = json.load(open(os.path.join(rd, "facts.json")))
        # determinism: the base rendered twice
        for v in ("threequarter", "side"):
            for p in ("clay", "ids", "parts"):
                x = np.asarray(Image.open(os.path.join(rd, "base", "%s.%s.png" % (v, p))), np.int16)
                y = np.asarray(Image.open(os.path.join(rd, "base2", "%s.%s.png" % (v, p))), np.int16)
                det["%s/%s/%s" % (name, v, p)] = int(np.abs(x - y).max())
        names = m["names"]
        for cid, part, kind, view, p in M.CHANGES[name]:
            pid = "%s-%s-%s" % (name, view, cid)
            base_ids = os.path.join(rd, "base", view + ".ids.png")
            st_ids = os.path.join(rd, cid, view + ".ids.png")
            before = load(os.path.join(rd, "base", view + ".clay.png"))
            after = load(os.path.join(rd, cid, view + ".clay.png"))
            pb = load(os.path.join(rd, "base", view + ".parts.png"))
            pa = load(os.path.join(rd, cid, view + ".parts.png"))
            idd = ids_diff(base_ids, st_ids)
            boxes, clay_px = regions(before, after)
            parts_px = int(np.count_nonzero(np.abs(np.asarray(pb, np.int16) - np.asarray(pa, np.int16)).max(axis=2) > 16))
            px = facts["pixels"]["base"][view]
            machine_px = sum(px.values())
            share = px.get(part, 0) / machine_px if part else 0.0
            # A change counts only if the picture it's asked in shows it: the clay pass for every kind but
            # a repaint (the parts pass). A part hidden behind another that looks the same (a stake behind
            # its twin) changes the ids pass but not the clay pass, so it's left out.
            if kind == "repainted":
                shows = parts_px >= 150
            elif kind == "none":
                shows = True
            else:
                shows = clay_px >= 150
            d = os.path.join(scratch, "pairs", pid)
            os.makedirs(d, exist_ok=True)
            before.save(os.path.join(d, "A1.png"))
            after.save(os.path.join(d, "A2.png"))
            side_by_side(before, after).save(os.path.join(d, "B.png"))
            side_by_side(before, after, boxes=boxes).save(os.path.join(d, "C.png"))
            legend = [(n, c) for n, c in sorted(facts["parts_colors"][view].items(), key=lambda kv: PALETTE.index(tuple(kv[1])))]
            side_by_side(pb, pa, legend=legend).save(os.path.join(d, "BP.png"))
            pairs.append({
                "id": pid, "machine": name, "title": m["title"], "view": view, "state": cid, "part": part or "none",
                "kind": kind, "params": p, "names": names, "line": M.measured_line(part, kind, p),
                "ids_changed_px": idd, "clay_changed_px": clay_px, "parts_changed_px": parts_px, "boxes": boxes,
                "part_px": px.get(part, 0) if part else 0, "part_share": round(share, 4), "machine_px": machine_px,
                "shows": shows, "dir": d,
                "presentations": (["BP"] if kind == "repainted" else ["A", "B", "C", "D", "E", "BP"]),
            })
            if not shows:
                notes.append("%s: %s %s left out, the %s view doesn't show it (ids %d px, clay %d px, parts %d px)" % (pid, part, kind, view, idd, clay_px, parts_px))
        # filmstrips
        for sid, part, kind, view, p in M.STRIP_CHANGES.get(name, []):
            base_t = load(os.path.join(rd, "base", view + ".clay.png"))
            after_t = load(os.path.join(rd, sid, view + ".clay.png"))
            for n in STRIP_LENGTHS:
                k = random.Random("%s-%s-%d" % (name, sid, n)).randint(2, n)
                for tile in TILES:
                    tid = "%s-%s-%s-n%d-t%d" % (name, view, sid, n, tile)
                    path = os.path.join(scratch, "strips", tid + ".png")
                    os.makedirs(os.path.dirname(path), exist_ok=True)
                    strip([base_t] * (k - 1) + [after_t] * (n - k + 1), tile).save(path)
                    strips.append({"id": tid, "machine": name, "view": view, "state": sid, "part": part, "kind": kind,
                                   "params": p, "n": n, "tile": tile, "round": k, "names": names, "image": path})
    # one strip per configuration where nothing changed
    nones = [("forwarder", "side"), ("excavator", "threequarter"), ("wheel-loader", "side"), ("forwarder", "threequarter")]
    for i, (n, tile) in enumerate([(n, t) for n in STRIP_LENGTHS for t in TILES]):
        name, view = nones[i]
        base_t = load(os.path.join(scratch, "renders", name, "base", view + ".clay.png"))
        tid = "%s-%s-none-n%d-t%d" % (name, view, n, tile)
        path = os.path.join(scratch, "strips", tid + ".png")
        strip([base_t] * n, tile).save(path)
        strips.append({"id": tid, "machine": name, "view": view, "state": "none", "part": "none", "kind": "none",
                       "params": {}, "n": n, "tile": tile, "round": 0, "names": M.MACHINES[name]["names"], "image": path})

    shown = [p for p in pairs if p["shows"]]
    ordered = order_pairs(shown)
    for i, p in enumerate(ordered):
        p["order"] = i
    man = {"made": time.strftime("%Y-%m-%d %H:%M:%S"), "size": [W, H], "pairs": ordered,
           "left_out": [p for p in pairs if not p["shows"]], "strips": strips, "notes": notes, "determinism": det}
    with open(os.path.join(scratch, "manifest.json"), "w") as f:
        json.dump(man, f, indent=1)
    kinds = {}
    for p in ordered:
        kinds[p["kind"]] = kinds.get(p["kind"], 0) + 1
    print("pairs shown:", len(ordered), kinds)
    print("left out:", len(man["left_out"]))
    for n in notes:
        print("  ", n)
    print("strips:", len(strips))
    print("determinism (max level difference, base vs base2):", sorted(set(det.values())))


if __name__ == "__main__":
    main()
