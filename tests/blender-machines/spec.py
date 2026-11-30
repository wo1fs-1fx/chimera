"""A short spec sheet for each machine, in the model's coordinates (metres, facing +X): the
wheels or tracks, cab, arms and tool, how far the body reaches and how high it goes. The prompt shows it and
check.py measures the build against it, so both read this one table. The numbers are the
layout of hand-built versions that render as their machine."""

SHEETS = {
    "excavator": dict(
        tracks=dict(x=0.0, length=4.2, height=0.9, width=0.55, spread=2.25),
        cab=dict(x0=-0.1, x1=1.45, z0=1.35, top=3.0, width=1.0, y=0.85),
        arms=[dict(label="Boom and stick", points=[(0.9, 1.6), (2.9, 4.0), (5.2, 2.6), (5.6, 0.86)])],
        buckets=[dict(label="Bucket", pin=(5.6, 0.86), width=1.2, depth=1.1, height=1.1, facing=-1)],
        body=(-2.9, 2.1),
        body_top=2.4,
        extra=["Upper house: a swing ring on the tracks, a deck from z = 1.05 to 1.35 (x = -2.6 to 1.4), and the engine and counterweight behind the cab (x = -2.9 to -0.2) up to z = 2.3."],
    ),
    "skid-steer": dict(
        wheels=[dict(label="Front wheels", x=0.55, radius=0.42, width=0.35, spread=1.45),
                dict(label="Rear wheels", x=-0.55, radius=0.42, width=0.35, spread=1.45)],
        cab=dict(x0=-0.55, x1=0.55, z0=0.95, top=2.05, width=0.95, open=True),
        arms=[dict(label="Lift arms", points=[(-1.05, 1.25), (-0.9, 1.85), (0.6, 1.3), (1.35, 0.55)], spread=1.25)],
        buckets=[dict(label="Bucket", pin=(1.35, 0.55), width=1.75, depth=0.75, height=0.6, facing=1)],
        body=(-1.35, 0.97),
        body_top=1.45,
        extra=["Body: from x = -1.25 to 0.9, z = 0.3 to 0.95, 1.15 wide, with the engine behind the cab (x = -1.35 to -0.55) up to z = 1.35."],
    ),
    "backhoe": dict(
        wheels=[dict(label="Front wheels", x=1.6, radius=0.5, width=0.35, spread=1.85),
                dict(label="Rear wheels", x=-0.9, radius=0.85, width=0.5, spread=1.8)],
        cab=dict(x0=-1.15, x1=0.55, z0=1.0, top=3.3, width=1.4),
        arms=[dict(label="Front loader arms", points=[(0.4, 1.7), (2.3, 1.4), (2.9, 0.65)], spread=1.35),
              dict(label="Rear digging arm", points=[(-1.9, 1.1), (-2.7, 3.0), (-3.6, 1.6)])],
        buckets=[dict(label="Front bucket", pin=(2.9, 0.65), width=2.2, depth=0.8, height=0.75, facing=1),
                 dict(label="Rear bucket", pin=(-3.6, 1.6), width=0.6, depth=0.6, height=0.6, facing=1)],
        stabilisers=dict(x=-1.85, width=1.6, z0=0.9),
        body=(-1.9, 2.3),
        body_top=2.0,
        extra=["Frame: x = -1.9 to 2.3, z = 0.45 to 1.0, 1.1 wide. Engine hood: in front of the cab, x = 0.55 to 2.3, up to z = 1.75."],
    ),
    "wheel-loader": dict(
        wheels=[dict(label="Front wheels", x=1.5, radius=0.85, width=0.65, spread=2.1),
                dict(label="Rear wheels", x=-1.6, radius=0.85, width=0.65, spread=2.1)],
        cab=dict(x0=-1.15, x1=0.15, z0=1.35, top=3.3, width=1.5),
        arms=[dict(label="Lift arms", points=[(0.8, 2.0), (1.35, 2.05), (3.35, 1.0)], spread=1.3)],
        buckets=[dict(label="Bucket", pin=(3.35, 1.0), width=2.8, depth=1.25, height=1.2, facing=1)],
        body=(-3.2, 2.35),
        body_top=2.25,
        extra=["Front frame x = 0.4 to 2.2 and rear frame x = -2.9 to 0, z = 0.7 to 1.3, with a joint between them at x = 0.2.",
               "Engine hood behind the cab, x = -2.9 to -1.15, up to z = 2.15; counterweight at the very back, x = -3.2 to -2.8."],
    ),
    "bulldozer": dict(
        tracks=dict(x=-0.2, length=3.6, height=1.0, width=0.55, spread=2.0),
        cab=dict(x0=-1.45, x1=0.1, z0=1.15, top=3.0, width=1.45),
        arms=[dict(label="Push arms", points=[(-0.2, 0.55), (2.0, 0.6)], spread=2.65)],
        blade=dict(x=2.0, width=3.3, height=1.25),
        ripper=dict(x=-1.95, z0=0.95),
        body=(-2, 1.65),
        body_top=2.1,
        extra=["Frame: x = -1.9 to 1.4, z = 0.65 to 1.15. Engine hood in front of the cab, x = 0.1 to 1.65, up to z = 2.05."],
    ),
    "telehandler": dict(
        wheels=[dict(label="Front wheels", x=1.6, radius=0.6, width=0.45, spread=1.9),
                dict(label="Rear wheels", x=-1.4, radius=0.6, width=0.45, spread=1.9)],
        cab=dict(x0=-0.6, x1=1.05, z0=1.05, top=2.5, width=0.85, y=0.72),
        arms=[dict(label="Telescopic boom, beside the cab", points=[(-2.1, 2.05), (2.9, 1.4), (2.95, 0.6)], y=-0.15)],
        forks=dict(pin=(2.95, 0.05), width=1.25, length=1.1),
        body=(-2.35, 2.2),
        body_top=2.25,
        extra=["Frame: x = -2.3 to 2.2, z = 0.55 to 1.05, 1.3 wide. A boom pivot block at the back, x = -2.35 to -1.9, up to z = 2.2."],
    ),
    "dump-truck": dict(
        wheels=[dict(label="Front wheels", x=3.2, radius=0.85, width=0.6, spread=2.3),
                dict(label="Middle wheels", x=-1.4, radius=0.85, width=0.6, spread=2.3),
                dict(label="Rear wheels", x=-3.25, radius=0.85, width=0.6, spread=2.3)],
        cab=dict(x0=1.95, x1=3.4, z0=1.3, top=3.25, width=2.0),
        dump_body=dict(x0=-4.6, x1=1.25, z0=1.55, width=2.9, height=1.55),
        body=(-4.2, 4.8),
        body_top=2.3,
        extra=["Front frame x = 2.0 to 4.4 and rear frame x = -4.2 to 1.3, z = 0.75 to 1.3, joined by a narrow pivot block (x = 1.2 to 2.1).",
               "Engine hood in front of the cab, x = 3.4 to 4.8, z = 1.3 to 2.2."],
    ),
}


def text(kind):
    s, out = SHEETS[kind], []
    if "tracks" in s:
        t = s["tracks"]
        out.append("Tracks: k.tracks(length=%g, height=%g, width=%g, spread=%g, x=%g)" % (t["length"], t["height"], t["width"], t["spread"], t["x"]))
    for w in s.get("wheels", []):
        out.append("%s: k.wheels(x=%g, radius=%g, width=%g, spread=%g)" % (w["label"], w["x"], w["radius"], w["width"], w["spread"]))
    if "cab" in s:
        c = s["cab"]
        more = (", y=%g" % c["y"] if c.get("y") else "") + (", open=True" if c.get("open") else "")
        out.append("Cab: k.cab(x0=%g, x1=%g, z0=%g, height=%g, width=%g%s)" % (c["x0"], c["x1"], c["z0"], c["top"] - c["z0"], c["width"], more))
    for a in s.get("arms", []):
        pts = ", ".join("(%g, %g)" % p for p in a["points"])
        if a.get("spread"):
            out.append("%s: k.arms through %s, spread %g" % (a["label"], pts, a["spread"]))
        else:
            out.append("%s: k.arm through %s%s" % (a["label"], pts, ", y=%g" % a["y"] if a.get("y") else ""))
    for b in s.get("buckets", []):
        out.append("%s: k.bucket(at=(%g, %g), width=%g, depth=%g, height=%g, facing=%d)" % (b["label"], *b["pin"], b["width"], b["depth"], b["height"], b["facing"]))
    if "blade" in s:
        b = s["blade"]
        out.append("Blade: k.blade(x=%g, width=%g, height=%g)" % (b["x"], b["width"], b["height"]))
    if "forks" in s:
        f = s["forks"]
        out.append("Forks: k.forks(at=(%g, %g), width=%g, length=%g)" % (*f["pin"], f["width"], f["length"]))
    if "dump_body" in s:
        d = s["dump_body"]
        out.append("Tipping body: k.dump_body(x0=%g, x1=%g, z0=%g, width=%g, height=%g)" % (d["x0"], d["x1"], d["z0"], d["width"], d["height"]))
    if "stabilisers" in s:
        t = s["stabilisers"]
        out.append("Stabilisers: k.stabilisers(x=%g, width=%g, z0=%g)" % (t["x"], t["width"], t["z0"]))
    if "ripper" in s:
        r = s["ripper"]
        out.append("Ripper: k.ripper(x=%g, z0=%g)" % (r["x"], r["z0"]))
    out += s.get("extra", [])
    out.append("Frames, hoods and decks (k.block, k.box, k.shape) stay between x = %g and x = %g and don't reach the ground." % s["body"])
    out.append("Apart from the cab, arms and tool, nothing goes above z = %g." % s["body_top"])
    return "\n".join("- " + line for line in out)
