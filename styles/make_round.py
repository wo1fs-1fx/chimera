"""Makes a round of style pages for Chimera's style lab (Library → Styles).

    python3 styles/make_round.py styles/round-1

reads base.html (the page every style shows: the same parts, built on tokens alone) and the
round's styles.json (each style's tokens over the round's defaults, and its own rules), checks
that every token the page uses is set and that text and accents read on what they sit on, and
writes <id>.html for each style and round.json (what Chimera lists). Copy the round's folder
into the data folder's styles/ for Chimera to show it (styles.go).

Styles can share: "use": ["blocks"] adds the tokens of the round's "sets"."blocks" (under the
style's own) and the rules in <round>/blocks.css; after them come the style's "rules" and its
own <round>/<id>.css."""
import json, os, re, sys

PARTS = [("colours", "Colours"), ("type", "Type"), ("buttons", "Buttons"), ("forms", "Forms"), ("cards", "Cards"),
         ("tables", "Tables"), ("charts", "Numbers and charts"), ("alerts", "Alerts"), ("dialog", "Dialog"), ("game", "Game menu")]

# What has to read on what (WCAG contrast): text pairs at 4.5:1 or more, body text at 7.
PAIRS = [("text", "bg", 7), ("text", "surface", 7), ("text", "raised", 4.5), ("text", "overlay", 4.5),
         ("muted", "bg", 4.5), ("muted", "surface", 4.5), ("accent", "bg", 4.5), ("accent", "surface", 4.5),
         ("accent-ink", "accent", 4.5), ("danger-ink", "danger", 4.5),
         ("ok", "surface", 4.5), ("warn", "surface", 4.5), ("danger", "surface", 4.5)]


def color(v):
    v = v.strip()
    m = re.fullmatch(r"#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})", v)
    if m:
        h = m.group(1)
        if len(h) == 3:
            h = "".join(c * 2 for c in h)
        return [int(h[i:i + 2], 16) for i in (0, 2, 4)] + [1.0]
    m = re.fullmatch(r"rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*(?:,\s*([\d.]+)\s*)?\)", v)
    if m:
        return [int(m.group(1)), int(m.group(2)), int(m.group(3)), float(m.group(4) or 1)]
    return None


def over(top, below):  # a see-through colour on an opaque one
    a = top[3]
    return [round(top[i] * a + below[i] * (1 - a)) for i in range(3)] + [1.0]


def lum(c):
    def ch(x):
        x /= 255
        return x / 12.92 if x <= 0.03928 else ((x + 0.055) / 1.055) ** 2.4
    return 0.2126 * ch(c[0]) + 0.7152 * ch(c[1]) + 0.0722 * ch(c[2])


def contrast(a, b):
    x, y = sorted([lum(a), lum(b)], reverse=True)
    return (x + 0.05) / (y + 0.05)


def main(folder):
    here = os.path.dirname(os.path.abspath(__file__))
    base = open(os.path.join(here, "base.html")).read()
    spec = json.load(open(os.path.join(folder, "styles.json")))
    used = set(re.findall(r"var\(--([a-z0-9-]+)", base)) - {"c"}
    listed, bad = [], []
    for st in spec["styles"]:
        tok, rules = dict(spec["defaults"]), []
        for name in st.get("use", []):
            shared = os.path.join(folder, name + ".css")
            if name not in spec.get("sets", {}) and not os.path.exists(shared):
                bad.append("%s: no set or rules called %s" % (st["id"], name))
            tok.update(spec.get("sets", {}).get(name, {}))
            if os.path.exists(shared):
                rules.append(open(shared).read())
        tok.update(st.get("tokens", {}))
        rules.append(st.get("rules", ""))
        own = os.path.join(folder, st["id"] + ".css")
        if os.path.exists(own):
            rules.append(open(own).read())
        rules = "\n".join(r.rstrip() for r in rules if r.strip())
        asked = set(re.findall(r"var\(--([a-z0-9-]+)", rules)) - set(re.findall(r"--([a-z0-9-]+)\s*:", rules))
        missing = sorted(k for k in (used | asked) - {"c"} if k not in tok)
        if missing:
            bad.append("%s: no %s" % (st["id"], ", ".join(missing)))
        bg = color(tok["bg"])
        solid = {"bg": bg}
        for k in ("surface", "raised", "overlay", "accent", "danger"):
            c = color(tok[k])
            solid[k] = over(c, bg) if c else None
        lines = []
        for fg, on, need in PAIRS:
            f, b = color(tok[fg]), solid.get(on) or color(tok[on])
            if not f or not b:
                bad.append("%s: can't read %s or %s as a colour" % (st["id"], fg, on))
                continue
            r = contrast(over(f, b), b)
            lines.append("%s on %s %.1f" % (fg, on, r))
            if r < need:
                bad.append("%s: %s on %s is %.2f:1, under %s" % (st["id"], fg, on, r, need))
        tokens = "\n".join("  --%s: %s;" % (k, tok[k]) for k in tok)
        page = base.replace("{{NAME}}", st["name"]).replace("{{TAGLINE}}", st["tagline"]).replace("{{TOKENS}}", tokens).replace("{{RULES}}", rules)
        name = st["id"] + ".html"
        open(os.path.join(folder, name), "w").write(page)
        listed.append({"id": st["id"], "name": st["name"], "description": st["description"], "file": name})
        print("%-15s %6d bytes  %s" % (st["id"], len(page.encode()), ", ".join(lines[:4])))
    round_json = {"name": spec["name"], "made": spec.get("made", ""), "about": spec.get("about", ""),
                  "parts": [{"id": i, "name": n} for i, n in PARTS], "styles": listed}
    json.dump(round_json, open(os.path.join(folder, "round.json"), "w"), indent=1)
    if bad:
        print("\n".join(["NOT READY:"] + bad))
        sys.exit(1)
    print("%d styles, every token set and every pair readable" % len(listed))


if __name__ == "__main__":
    main(sys.argv[1])
