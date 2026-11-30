"""What's wrong with a machine's shape, said so a model can fix it, from the facts kit.py
writes. No Blender.

    python3 check.py <kind> <info.json>"""
import json, math, sys

from spec import SHEETS

# size: length, width, height of the real machine (m). tall: how many times its height an arm
# may reach. wheels, crawlers, cabs: how many it needs. front/rear: tools that must be there.
SPECS = {
    "excavator": dict(size=(9.5, 2.8, 3.0), tall=1.8, crawlers=2, segments=2, front=["bucket"], bucket_down=True),
    "skid-steer": dict(size=(3.5, 1.8, 2.0), wheels=4, arm=True, front=["bucket"]),
    "backhoe": dict(size=(7.0, 2.3, 3.5), tall=1.5, wheels=4, front=["bucket"], rear=["bucket"], stabilisers=True, bigger_rear=True),
    "wheel-loader": dict(size=(8.0, 2.8, 3.4), wheels=4, arm=True, front=["bucket"]),
    "bulldozer": dict(size=(5.5, 3.3, 3.0), crawlers=2, front=["blade"], rear=["ripper"]),
    "telehandler": dict(size=(6.0, 2.4, 2.5), wheels=4, arm=True, front=["forks"]),
    "dump-truck": dict(size=(10.0, 3.0, 3.6), wheels=6, body=True, cab_front=True),
}

WEIGHT = {"missing": 4, "floating": 3, "facing": 3, "warning": 2, "size": 1, "ground": 1, "wheels": 2, "buried": 2, "spec": 2}


def say(p):
    return "k.%s on line %d (x %.1f to %.1f, height %.1f to %.1f)" % (p["name"], p["line"], p["lo"][0], p["hi"][0], p["lo"][2], p["hi"][2])


def count(parts, kinds):
    return sum(kinds.get(p["name"], 0) for p in parts)


def off(have, want, tolerances):
    """Whether any of the named facts is further from the sheet than its tolerance."""
    return any(abs(have.get(k, 1e9) - want[k]) > t for k, t in tolerances.items())


def pick(parts, distance):
    """The part closest to the sheet's, and takes it so two sheet lines don't share one."""
    if not parts:
        return None
    best = min(parts, key=distance)
    parts.remove(best)
    return best


def spec_problems(kind, parts):
    """Where the build differs from the spec sheet, each with the call the sheet asks for."""
    sheet, out = SHEETS[kind], []
    wheels = [p for p in parts if p["name"] in ("wheels", "wheel")]
    for w in sheet.get("wheels", []):
        m = pick(wheels, lambda p: abs(p.get("x", 0) - w["x"]))
        if m and (off(m, w, {"x": 0.35, "radius": 0.12}) or (m["name"] == "wheels" and off(m, w, {"spread": 0.25, "width": 0.15}))):
            out.append("%s: the sheet says k.wheels(x=%g, radius=%g, width=%g, spread=%g), but line %d has x=%g, radius=%g, width=%g, spread=%g."
                       % (w["label"], w["x"], w["radius"], w["width"], w["spread"], m["line"], m.get("x", 0), m.get("radius", 0), m.get("width", 0), m.get("spread", 0)))
    if "tracks" in sheet:
        t = sheet["tracks"]
        m = next((p for p in parts if p["name"] == "tracks"), None)
        want = "k.tracks(length=%g, height=%g, width=%g, spread=%g, x=%g)" % (t["length"], t["height"], t["width"], t["spread"], t["x"])
        if m is None:
            out.append("The sheet asks for %s." % want)
        elif off(m, t, {"length": 0.6, "height": 0.15, "width": 0.15, "spread": 0.25, "x": 0.4}):
            out.append("Tracks: the sheet says %s, but line %d has length=%g, height=%g, width=%g, spread=%g, x=%g."
                       % (want, m["line"], m.get("length", 0), m.get("height", 0), m.get("width", 0), m.get("spread", 0), m.get("x", 0)))
    cabs = [p for p in parts if p["name"] == "cab"]
    if cabs and "cab" in sheet:
        c, m = sheet["cab"], cabs[0]
        if off(m, c, {"x0": 0.35, "x1": 0.35, "z0": 0.3, "top": 0.35, "width": 0.35}) or (abs(c.get("y", 0)) > 0.3 and abs(m.get("y", 0) - c["y"]) > 0.35):
            out.append("Cab: the sheet says k.cab(x0=%g, x1=%g, z0=%g, height=%g, width=%g%s), but line %d has x0=%g, x1=%g, z0=%g, height=%g, width=%g, y=%g."
                       % (c["x0"], c["x1"], c["z0"], c["top"] - c["z0"], c["width"], ", y=%g" % c["y"] if c.get("y") else "", m["line"],
                          m.get("x0", 0), m.get("x1", 0), m.get("z0", 0), m.get("top", 0) - m.get("z0", 0), m.get("width", 0), m.get("y", 0)))
    corners = [tuple(q) for p in parts if p["name"] in ("arm", "arms") for q in p.get("points", [])]
    for a in sheet.get("arms", []):
        missed = [pt for pt in a["points"] if not any(math.dist(pt, q) <= 0.5 for q in corners)]
        if missed and corners:
            out.append("%s: no k.arm or k.arms passes through %s; the sheet's points are %s."
                       % (a["label"], " or ".join("(%g, %g)" % p for p in missed[:2]), ", ".join("(%g, %g)" % p for p in a["points"])))
    buckets = [p for p in parts if p["name"] == "bucket"]
    for b in sheet.get("buckets", []):
        m = pick(buckets, lambda p: math.dist(p.get("pin", (99, 99)), b["pin"]))
        if m and (math.dist(m["pin"], b["pin"]) > 0.4 or abs(m["width"] - b["width"]) > 0.35 * b["width"]
                  or abs(m["height"] - b["height"]) > 0.35 * b["height"] or (m.get("facing", 1) > 0) != (b["facing"] > 0)):
            out.append("%s: the sheet says k.bucket(at=(%g, %g), width=%g, depth=%g, height=%g, facing=%d), but line %d has at=(%g, %g), width=%g, height=%g, facing=%d."
                       % (b["label"], *b["pin"], b["width"], b["depth"], b["height"], b["facing"], m["line"], *m["pin"], m["width"], m["height"], m.get("facing", 1)))
    for name, label, keys in (("blade", "Blade", {"back": 0.35, "width": 0.4, "height": 0.3}),
                              ("dump_body", "Tipping body", {"x0": 0.5, "x1": 0.5, "z0": 0.3, "width": 0.35, "height": 0.35})):
        if name not in sheet:
            continue
        want = dict(sheet[name], back=sheet[name].get("x"))
        m = next((p for p in parts if p["name"] == name), None)
        if m and off(m, want, keys):
            call = ("k.blade(x=%g, width=%g, height=%g)" % (want["x"], want["width"], want["height"]) if name == "blade" else
                    "k.dump_body(x0=%g, x1=%g, z0=%g, width=%g, height=%g)" % (want["x0"], want["x1"], want["z0"], want["width"], want["height"]))
            out.append("%s: the sheet says %s, but line %d differs: %s." % (label, call, m["line"], ", ".join("%s=%g" % ("x" if k == "back" else k, m.get(k, 0)) for k in keys)))
    if "forks" in sheet:
        f = sheet["forks"]
        m = next((p for p in parts if p["name"] == "forks"), None)
        if m and (abs(m["pin"][0] - f["pin"][0]) > 0.4 or abs(m["pin"][1] - f["pin"][1]) > 0.35 or abs(m["width"] - f["width"]) > 0.4):
            out.append("Forks: the sheet says k.forks(at=(%g, %g), width=%g, length=%g), but line %d has at=(%g, %g), width=%g."
                       % (*f["pin"], f["width"], f["length"], m["line"], *m["pin"], m["width"]))
    for name, key, label, them in (("stabilisers", "x", "Stabilisers", "them"), ("ripper", "mount", "Ripper", "it")):
        if name in sheet:
            m = next((p for p in parts if p["name"] == name), None)
            if m and abs(m.get(key, 0) - sheet[name]["x"]) > 0.4:
                out.append("%s: the sheet puts %s at x = %g, but line %d has x = %g." % (label, them, sheet[name]["x"], m["line"], m.get(key, 0)))
    tall = sorted((p for p in parts if p["name"] in ("block", "box", "shape") and p["hi"][2] > sheet["body_top"] + 0.3), key=lambda p: -p["hi"][2])
    for p in tall[:2]:
        out.append("%s reaches %.1f m up, but apart from the cab, arms and tool nothing goes above %g here." % (say(p), p["hi"][2], sheet["body_top"]))
    return out + stray(sheet, parts)


def stray(sheet, parts):
    """Big frames, hoods and decks that stand on the ground or stick out past the machine's
    ends: a slab behind it, or a hood over the tool."""
    x0, x1, out = *sheet["body"], []
    for p in parts:
        lo, hi = p["lo"], p["hi"]
        if p["name"] not in ("block", "box", "shape") or math.prod(h - l for l, h in zip(lo, hi)) < 0.25:  # not a pad or a light
            continue
        back, front = x0 - lo[0], hi[0] - x1
        faults = ["stands on the ground"] if lo[2] < 0.15 else []
        if max(back, front) > 0.4:
            faults.append("sticks out %.1f m past the %s" % (max(back, front), "back" if back > front else "front"))
        if faults:
            out.append((max(back, front), "%s %s. Keep frames, hoods and decks between x = %g and x = %g and off the ground: move it, shorten it or leave it out."
                        % (say(p), " and ".join(faults), x0, x1)))
    return [sentence for _, sentence in sorted(out, key=lambda t: -t[0])[:3]]


def problems(kind, info):
    """[(weight name, sentence)], the most telling first."""
    spec, shape = SPECS[kind], info.get("shape")
    if not shape:
        return []
    parts, found = shape["parts"], []
    names = {p["name"] for p in parts}
    lo, hi = shape["lo"], shape["hi"]
    for w in info.get("warnings", [])[:3]:  # first: a left-out part often explains what's missing
        if "left out" in w:
            found.append(("warning", w + "."))
    length, width, height = (hi[i] - lo[i] for i in range(3))

    if "cab" not in names:
        found.append(("missing", "There's no cab: add one with k.cab."))
    if spec.get("wheels"):
        have = count(parts, {"wheels": 2, "wheel": 1})
        if have < spec["wheels"]:
            found.append(("missing", "It has %d wheels; it needs %d. Each k.wheels call makes a left and a right wheel." % (have, spec["wheels"])))
    if spec.get("crawlers") and count(parts, {"tracks": 2, "track": 1}) < spec["crawlers"]:
        found.append(("missing", "It needs two crawler tracks: use k.tracks."))
    if spec.get("arm") and not names & {"arm", "arms"}:
        found.append(("missing", "There are no lift arms or boom: use k.arm or k.arms."))
    if spec.get("segments"):
        segments = sum(p.get("segments", 0) for p in parts if p["name"] in ("arm", "arms"))
        if segments < spec["segments"]:
            found.append(("missing", "It needs a boom and a stick: k.arm with at least three (x, z) points, from the body up to the boom's knee and down to the bucket."))
    if spec.get("body") and "dump_body" not in names:
        found.append(("missing", "There's no tipping body: use k.dump_body."))
    if spec.get("stabilisers") and "stabilisers" not in names:
        found.append(("missing", "There are no stabiliser legs: use k.stabilisers near the rear."))
    for end, sign, where in (("front", 1, "front (+X)"), ("rear", -1, "rear (-X)")):
        for tool in spec.get(end, []):
            these = [p for p in parts if p["name"] == tool]
            if not these:
                found.append(("missing", "There %s no %s at the %s: use k.%s." % ("are" if tool.endswith("s") else "is", tool, where, tool)))
            elif not any(p.get("x", 0) * sign > 0 for p in these):
                words = ("are", "they belong", "they're") if tool.endswith("s") else ("is", "it belongs", "it's")
                found.append(("facing", "The %s %s at the wrong end: %s at the %s, but %s at x = %.1f." % (tool, words[0], words[1], where, words[2], these[0].get("x", 0))))
    if spec.get("cab_front"):
        cabs = [p for p in parts if p["name"] == "cab"]
        if cabs and max(p.get("x", 0) for p in cabs) <= 0:
            found.append(("facing", "The cab belongs at the front (+X), but it's at x = %.1f." % cabs[0].get("x", 0)))
    if spec.get("bigger_rear"):
        front = [p.get("radius", 0) for p in parts if p["name"] in ("wheels", "wheel") and p.get("x", 0) > 0]
        rear = [p.get("radius", 0) for p in parts if p["name"] in ("wheels", "wheel") and p.get("x", 0) <= 0]
        if front and rear and max(rear) < 1.15 * max(front):
            found.append(("wheels", "The rear wheels must be clearly bigger than the front wheels (now radius %.2f rear, %.2f front)." % (max(rear), max(front))))

    found += [("spec", s) for s in spec_problems(kind, parts)]

    for f in shape["floating"]:
        mine = [parts[i] for i in f["parts"]]
        what = say(mine[0]) if len(mine) == 1 else "%s and %d more joined to it" % (say(mine[0]), len(mine) - 1)
        floats = "floats" if len(mine) == 1 else "float"
        if f["near"] is None:
            found.append(("floating", "%s touches nothing else; move it onto the machine." % what))
        else:
            by, near = parts[f["by"]], parts[f["near"]]
            gap = "" if by is mine[0] else " (its %s is the closest part)" % ("k.%s on line %d" % (by["name"], by["line"]))
            found.append(("floating", "%s %s%s: the nearest part of the rest is %s, %.2f m away. Make them touch or overlap." % (what, floats, gap, say(near), f["gap"])))

    if spec.get("bucket_down"):
        front = [p for p in parts if p["name"] == "bucket" and p.get("x", 0) > 0]
        if front and min(p["lo"][2] for p in front) > 0.4:
            found.append(("ground", "The bucket must rest on the ground in front, but it's %.1f m up: bring the stick's end down. A bucket's floor is 0.75*height below its pin." % min(p["lo"][2] for p in front)))
    target = spec["size"]
    for i, (got, real, word) in enumerate(((length, target[0], "long"), (width, target[1], "wide"), (height, target[2], "tall"))):
        most = real * (spec.get("tall", 1.35) if i == 2 else 1.3)
        if got > most or got < real * 0.75:
            low, high = min(parts, key=lambda p: p["lo"][i]), max(parts, key=lambda p: p["hi"][i])
            name = lambda p: "k.%s on line %d" % (p["name"], p["line"])
            if i == 0:
                where = " (from x = %.1f, %s, to x = %.1f, %s)" % (lo[0], name(low), hi[0], name(high))
            elif i == 1:
                where = " (the widest part is %s, from y = %.2f to %.2f; for wheels and tracks the width is spread + width)" % (name(high), high["lo"][1], high["hi"][1])
            else:
                where = " (the highest part is %s, up to %.1f m)" % (name(high), hi[2])
            found.append(("size", "It's %.1f m %s%s; a real one is about %.1f m." % (got, word, where, real)))
    for p in parts:
        if p["lo"][2] < -0.12:
            found.append(("ground", "%s goes %.1f m below the ground (z = 0). Raise it." % (say(p), -p["lo"][2])))
            break
    for p in parts:
        if p["name"] in ("wheel", "track") and p["lo"][2] > 0.12:
            found.append(("ground", "%s doesn't reach the ground." % say(p)))
            break
    for w in [p for p in parts if p["name"] in ("wheels", "wheel")]:
        axle, x = w.get("radius", 0), w.get("x", (w["lo"][0] + w["hi"][0]) / 2)
        for p in parts:
            if p["name"] in ("block", "box", "shape") and p["lo"][0] < x < p["hi"][0] and p["lo"][2] < axle * 0.8 < p["hi"][2] \
                    and p["lo"][1] <= w["lo"][1] + 0.1 and p["hi"][1] >= w["hi"][1] - 0.1:
                found.append(("buried", "%s swallows the wheels on line %d: make it narrower than the wheels' spread, or start it above their axle." % (say(p), w["line"])))
                break
    return found


def score(found):
    """Lower is better; 0 is nothing found."""
    return sum(WEIGHT[w] for w, _ in found)


def feedback(found):
    lines = "\n".join("- " + s for _, s in found[:10])
    more = "" if len(found) <= 10 else "\n- and %d more." % (len(found) - 10)
    return ("It renders, but the shape has these problems:\n%s%s\n\nKeep what's right and fix these. "
            "Send the whole def build(k): again in one ```python block." % (lines, more))


if __name__ == "__main__":
    facts = json.load(open(sys.argv[2]))
    for weight, sentence in problems(sys.argv[1], facts):
        print("%-8s %s" % (weight, sentence))
    print("score", score(problems(sys.argv[1], facts)))
