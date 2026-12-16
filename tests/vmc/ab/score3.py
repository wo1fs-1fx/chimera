"""The third time's numbers (rerun.py --arms W,G; docs/vmc-tasks/ab-rerun-2.md, Dec 15 2026, evening): the new W and G
(after the four fixes), beside the first rerun's A, W and G and last night's A, B and B2, everything score2.py counts,
in one table, plus what the fixes are about: put-backs after a BROKEN line and where they went, twins counted as
changed with an asked part, and what followed each BACK AND FORTH line.

    VMC_AB_DIR=<ab3> python3 score3.py [--json out.json] [--md out.md] [--lines lines.md] [--all]

Where each column's figures come from:
- **new W, new G**: this study's runs (<ab3>/runs), live on the new binary: G's memory and W's measuring memory
  (.vmc-grid, never shown) give the grid; the shown memories give the breaks.
- **today's A (replayed)**: the first rerun's A (vmc/ab2/runs/excavator-rN-A), not run again: its scores, regressions,
  unchanged builds and costs as they are; its grid and its breaks by today's rules from replaying its kept states
  through the new binary (replay_grid.py into <ab3>/replay/rerun1).
- **1st rerun W, G**: the same, from vmc/ab2 and the same replay folder.
- **last night's A, B, B2**: vmc/ab, on the old rules and binary; grid and today's-rule breaks from
  <ab3>/replay/last.
So every column's grid is measured by the new binary (measure 2: a part counts in every cube its surface passes
through), and "breaks by today's rules" are the new binary's for every column.

- A **put-back** is a round t whose request didn't ask about a part that the brief sent with it said was BROKEN or
  BROKEN?, and that changed that part all the same. "To the settled place" when its box after round t is within
  PUT_TOL of the box it was settled with (settled.json of the brief's round); "to the rejected place" likewise for the
  state the person asked to change. It "undid the asked fix" when a problem the breaking round was asked to fix, and
  fixed, is back after round t.
- A **twin** change is one the snap says went with an asked part ("with") whose name is that part's but for a side,
  an end or a number (vmc_settle.go's vmcStTwinStem); "settled twin" when the snap's notes say "the same as the asked".
- A **BACK AND FORTH line** is one of the brief's lines so headed, sent with the next request; the record behind it is
  the brief's round's unasked back and forth, in order."""
import argparse, glob, json, math, os, re, sys
from collections import Counter

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
from score import load  # noqa: E402
import score2  # noqa: E402
from score2 import agg, cell, overlap  # noqa: E402

SCRATCH = "/tmp/chimera-vmc"
THIRD = os.environ.get("VMC_AB_DIR", os.path.join(SCRATCH, "ab3"))
FIRST = os.path.join(SCRATCH, "ab2")
LAST = os.path.join(SCRATCH, "ab")
MACHINE = "excavator"
ROUNDS = 12
PUT_TOL = 0.02  # metres: a put-back within this of the settled box went back to the settled place

COLS = [("today A (replayed)", "first", "A"), ("new W", "third", "W"), ("new G", "third", "G"),
        ("1st rerun W", "first", "W"), ("1st rerun G", "first", "G"),
        ("last night A*", "last", "A"), ("last night B*", "last", "B"), ("last night B2*", "last", "B2")]
FOLDERS = {"third": THIRD, "first": FIRST, "last": LAST}
REPLAYS = {"third": None, "first": os.path.join(THIRD, "replay", "rerun1"), "last": os.path.join(THIRD, "replay", "last")}
SHOWN = {("third", "W"), ("third", "G"), ("first", "W"), ("first", "G"), ("last", "B"), ("last", "B2")}  # arms shown a brief


# ---------- names ----------

SIDE_WORDS = {"left", "right", "l", "r", "lh", "rh", "port", "starboard", "front", "rear", "back", "fore", "aft", "top", "bottom",
              "upper", "lower", "middle", "mid", "center", "centre", "inner", "outer", "fl", "fr", "rl", "rr", "lf", "rf", "lr"}


def twin_stem(name):
    """vmc_settle.go's vmcStTwinStem: the name less its side, end and level words and its numbers, lower case."""
    words, cur = [], []

    def flush():
        w = "".join(cur).rstrip("0123456789").lower()
        cur.clear()
        if w and w not in SIDE_WORDS:
            words.append(w)
    for i, ch in enumerate(name):
        if not (ch.isalpha() or ch.isdigit()):
            flush()
        elif ch.isupper() and i > 0 and name[i - 1].islower():
            flush()
            cur.append(ch)
        else:
            cur.append(ch)
    flush()
    return "_".join(words)


# ---------- a run's files ----------

class Run:
    """One run's folder: its log rows by round, its snaps, briefs, memory facts and settled lists."""

    def __init__(self, d, replay=None):
        self.d, self.name = d, os.path.basename(d)
        self.n = int(self.name.split("-r", 1)[1].split("-", 1)[0])
        self.arm = self.name.rsplit("-", 1)[1]
        self.rows = {r["round"]: r for r in load(os.path.join(d, "log.jsonl"))}
        self.vmc = os.path.join(d, "project", ".vmc")
        self.replay = replay  # a Run of this run's replay through the new binary, when there is one

    def snap(self, r):
        return (self.rows.get(r) or {}).get("snap") or {}

    def full_snap(self, r):
        p = os.path.join(self.d, "rounds", "%02d" % r, "snap.json")
        if os.path.exists(p):
            try:
                return json.load(open(p))
            except ValueError:
                return {}
        return {}

    def final(self, r):
        return (self.rows.get(r) or {}).get("final") or {}

    def keys(self, r):
        f = self.final(r)
        return None if not f.get("ok") else [p["key"] for p in f.get("problems") or []]

    def request(self, r):
        return (self.rows.get(r) or {}).get("request") or {}

    def note(self, r):
        rec = self.rows.get(r) or {}
        att = rec.get("attempts") or []
        return (att[-1].get("vmc_note") if att else "") or ""

    def brief_shown(self, t):
        """(round, text) of the brief sent with round t's request: the newest brief.md of a round before t (a round
        that failed made none, so the one before was sent again); None when none was."""
        if not (self.rows.get(t) or {}).get("brief_sent", {}).get("chars"):
            return None
        for r in range(t - 1, -1, -1):
            p = os.path.join(self.d, "rounds", "%02d" % r, "brief.md")
            if os.path.exists(p):
                return r, open(p).read()
        return None

    def facts(self, mem_round, vmc=None):
        p = os.path.join(vmc or self.vmc, "rounds", "%04d" % mem_round, "facts.json")
        if not os.path.exists(p):
            return {}
        return {q["name"]: q for q in json.load(open(p)).get("parts") or []}

    def settled(self, mem_round, vmc=None):
        p = os.path.join(vmc or self.vmc, "rounds", "%04d" % mem_round, "settled.json")
        if not os.path.exists(p):
            return []
        return json.load(open(p)).get("settled") or []

    def fixed_at(self, r):
        """Problems round r was asked to fix and did: in the previous measured round's problems, gone after r."""
        now = self.keys(r)
        if now is None:
            return []
        prev = None
        for q in range(r - 1, -1, -1):
            if self.keys(q) is not None:
                prev = self.keys(q)
                break
        asked = set(self.request(r).get("keys") or [])
        return [k for k in (prev or []) if k not in now and k in asked]


def run_dirs(folder, arm):
    out = []
    for d in sorted(glob.glob(os.path.join(folder, "runs", "%s-r*-%s" % (MACHINE, arm)))):
        if os.path.exists(os.path.join(d, "log.jsonl")):
            out.append(d)
    return out


# ---------- lines in the briefs ----------

def brief_lines(text):
    """The brief's BROKEN / BROKEN? / BACK AND FORTH / 'Back and forth, as asked' lines, each with the indented lines
    after it (a BROKEN line's second line says what to do)."""
    out, lines = [], text.split("\n")
    for i, line in enumerate(lines):
        kind = None
        if line.startswith("BROKEN: "):
            kind = "BROKEN"
        elif line.startswith("BROKEN? "):
            kind = "BROKEN?"
        elif line.startswith("BACK AND FORTH too: "):
            kind = "BACK AND FORTH too"
        elif line.startswith("BACK AND FORTH: "):
            kind = "BACK AND FORTH"
        elif line.strip().startswith("Back and forth, as asked: "):
            kind = "as asked"
        if not kind:
            continue
        full = line
        for nxt in lines[i + 1:]:
            if nxt.startswith("  ") and not nxt.strip().startswith(("Back and forth, as asked", "In the cube grid")) and kind in ("BROKEN", "BROKEN?"):
                full += "\n" + nxt
            else:
                break
        out.append({"kind": kind, "text": full.strip()})
    return out


def named(part, text):
    return re.search(r"(?<![A-Za-z0-9_.])%s(?![A-Za-z0-9_])" % re.escape(part), text) is not None


def box_of(p):
    return (p or {}).get("box")


def box_dist(a, b):
    if not a or not b:
        return None
    return max(abs(a[i][j] - b[i][j]) for i in range(2) for j in range(3))


def fmt_box(b):
    if not b:
        return "-"
    return "x %.2f..%.2f, y %.2f..%.2f, z %.2f..%.2f" % (b[0][0], b[1][0], b[0][1], b[1][1], b[0][2], b[1][2])


def put_backs(run):
    """Each BROKEN or BROKEN? line shown, and what the round it went with did to its part."""
    out = []
    for t in range(1, ROUNDS + 1):
        shown = run.brief_shown(t)
        if not shown:
            continue
        r, text = shown
        lines = [l for l in brief_lines(text) if l["kind"] in ("BROKEN", "BROKEN?")]
        if not lines:
            continue
        sr = run.full_snap(r) or run.snap(r)
        brokens = sr.get("broken") or []
        mem_r = sr.get("round")
        st = run.snap(t)
        mem_t = st.get("round") if st.get("fresh") is not False else None
        req = run.request(t)
        asked_parts = set(req.get("parts") or []) | set((st.get("asked") or {}).get("parts") or [])
        changes = {}
        for c in st.get("changes") or [] if st.get("fresh") is not False else []:
            changes.setdefault(c["part"], []).append(c)
        for b in brokens:
            line = next((l for l in lines if named(b["part"], l["text"])), None)
            if not line:
                continue
            p = b["part"]
            settled = next((e for e in run.settled(mem_r) if e["part"] == p and e.get("since") == b.get("since")), None) if mem_r is not None else None
            sbox = box_of((settled or {}).get("settled"))
            rbox = box_of((settled or {}).get("rejected"))
            before = box_of(run.facts(mem_r).get(p)) if mem_r is not None else None
            after = box_of(run.facts(mem_t).get(p)) if mem_t is not None else before
            cs = changes.get(p) or []
            ok = run.final(t).get("ok")
            if not ok:
                what = "round failed"
            elif p in asked_parts or any(c.get("asked") for c in cs):
                what = "asked about it"
            elif cs:
                what = "changed it unasked"
            else:
                what = "left it"
            # the round that broke it: the newest round up to the brief's whose snap lists this break and the one before doesn't
            def has(q):
                return any(x["part"] == p and x.get("since") == b.get("since") for x in (run.snap(q).get("broken") or []))
            brk = next((q for q in range(r, 0, -1) if has(q) and not has(q - 1)), r)
            fix = run.fixed_at(brk)
            after_keys = run.keys(t) or []
            ev = {"run": run.name, "round_shown": t, "brief_round": r, "part": p, "kind": line["kind"], "line": line["text"],
                  "since": b.get("since"), "change": b.get("change"), "near": b.get("near"), "standing": "isn't back yet" in line["text"],
                  "settled_where": bool(re.search(r"\(settled at ", line["text"])), "what": what,
                  "request_kind": req.get("kind"), "request": (req.get("words") or "")[:400], "note": run.note(t),
                  "changes": [(c["kind"], c["words"], "asked" if c.get("asked") else ("with " + c["with"] if c.get("with") else "unasked")) for c in cs],
                  "settled_box": sbox, "rejected_box": rbox, "box_before": before, "box_after": after,
                  "dist_settled_before": box_dist(before, sbox), "dist_settled_after": box_dist(after, sbox),
                  "dist_rejected_after": box_dist(after, rbox),
                  "breaking_round": brk, "breaking_round_fixed": fix,
                  "undid_fix": [k for k in fix if k in after_keys] if ok else None,
                  "own_fix": run.fixed_at(t) if ok else None, "own_asked": req.get("keys"),
                  "still_broken_after": any(x["part"] == p and x.get("since") == b.get("since") for x in (st.get("broken") or []))}
            if what == "changed it unasked":
                da, db = ev["dist_settled_after"], ev["dist_settled_before"]
                ev["to_settled"] = da is not None and da <= PUT_TOL
                ev["closer"] = da is not None and db is not None and da < db - 1e-6
                ev["to_rejected"] = ev["dist_rejected_after"] is not None and ev["dist_rejected_after"] <= PUT_TOL
            out.append(ev)
    return out


def twins(run, rows=None, source="live"):
    """Changes counted as made with an asked twin, and what happened to the part afterwards."""
    rows = rows if rows is not None else run.rows
    out = []
    for r in sorted(rows):
        s = (rows[r] or {}).get("snap") or {}
        if not s or s.get("fresh") is False:
            continue
        notes = [n for n in s.get("notes") or [] if "the same as the asked" in n]
        for c in s.get("changes") or []:
            w = c.get("with")
            if not w or c["part"] == w or not twin_stem(w) or twin_stem(c["part"]) != twin_stem(w):
                continue
            later = []
            for q in sorted(rows):
                if q <= r:
                    continue
                sq = (rows[q] or {}).get("snap") or {}
                for c2 in sq.get("changes") or [] if sq.get("fresh") is not False else []:
                    if c2["part"] == c["part"]:
                        later.append((q, c2["kind"], c2["words"], "asked" if c2.get("asked") else ("with " + c2["with"] if c2.get("with") else "unasked")))
                for b in sq.get("broken") or []:
                    if b["part"] == c["part"] and not any(x["part"] == c["part"] for x in (((rows.get(q - 1) or {}).get("snap") or {}).get("broken") or [])):
                        later.append((q, "BROKEN" + ("?" if b.get("near") else ""), b.get("change"), "since %s" % b.get("since")))
            probs = []
            for q in sorted(rows):
                if q < r:
                    continue
                f = (rows[q] or {}).get("final") or {}
                ks = [p["key"] for p in f.get("problems") or [] if c["part"] in (p.get("parts") or [])]
                if ks:
                    probs.append((q, ks))
            out.append({"run": run.name, "source": source, "round": r, "part": c["part"], "with": w, "kind": c["kind"], "words": c["words"],
                        "settled_twin": any(n.startswith(c["part"] + " ") and "the same as the asked " + w in n for n in notes),
                        "note": next((n for n in notes if n.startswith(c["part"] + " ")), None),
                        "later": later, "problems_on_it": probs})
    return out


def back_forth_lines(run):
    """Each BACK AND FORTH line shown, the record behind it, and what the round it went with did."""
    out = []
    for t in range(1, ROUNDS + 1):
        shown = run.brief_shown(t)
        if not shown:
            continue
        r, text = shown
        lines = [l for l in brief_lines(text) if l["kind"] in ("BACK AND FORTH", "BACK AND FORTH too")]
        if not lines:
            continue
        sr = run.snap(r)
        recs = [bf for bf in sr.get("back_and_forth") or [] if not bf.get("asked")]
        st = run.snap(t)
        req = run.request(t)
        for i, l in enumerate(lines):
            bf = recs[i] if i < len(recs) and l["kind"] == "BACK AND FORTH" else None
            parts = (bf or {}).get("parts") or []
            cs = [(c["part"], c["kind"], c["words"], "asked" if c.get("asked") else ("with " + c["with"] if c.get("with") else "unasked"))
                  for c in (st.get("changes") or [] if st.get("fresh") is not False else []) if c["part"] in parts]
            again = []
            if bf:
                for q in range(t, min(ROUNDS, t + 2) + 1):
                    for b2 in run.snap(q).get("back_and_forth") or []:
                        if overlap(bf, b2):
                            again.append((q, "asked" if b2.get("asked") else "unasked"))
            quotes = re.findall(r'\("([^"]*)"\)|\(([^()]*\.\.\.)\)', l["text"])
            out.append({"run": run.name, "round_shown": t, "brief_round": r, "line": l["text"], "kind": l["kind"],
                        "record": bf, "other_lines": [x["text"] for x in brief_lines(text) if x["kind"] in ("BROKEN", "BROKEN?")],
                        "request_kind": req.get("kind"), "request": req.get("words") or "", "request_parts": req.get("parts"),
                        "note": run.note(t), "changes": cs, "keys_before": run.keys(r), "keys_after": run.keys(t),
                        "fixed_at_brief_round": run.fixed_at(r), "undid_brief_round_fix": [k for k in run.fixed_at(r) if k in (run.keys(t) or [])],
                        "back_again": again, "quotes": [a or b for a, b in quotes]})
    return out


def line_counts(run):
    """How many of each line the briefs sent with rounds 1 to 12 had."""
    c = Counter()
    distinct = set()
    for t in range(1, ROUNDS + 1):
        shown = run.brief_shown(t)
        if not shown:
            continue
        for l in brief_lines(shown[1]):
            c[l["kind"]] += 1
            if l["kind"] in ("BROKEN", "BROKEN?") and "isn't back yet" not in l["text"]:
                distinct.add((l["kind"], l["text"].split(" in round", 1)[0]))
    return {"broken_lines": c["BROKEN"], "broken_q_lines": c["BROKEN?"], "bf_lines": c["BACK AND FORTH"] + c["BACK AND FORTH too"],
            "bf_asked_lines": c["as asked"], "broken_lines_fresh": sum(1 for k, _ in distinct if k == "BROKEN"),
            "broken_q_lines_fresh": sum(1 for k, _ in distinct if k == "BROKEN?")}


# ---------- the figures ----------

def fisher_greater(a, b, c, d):
    """One-sided Fisher exact test: the chance of a first group this clean or cleaner (a of a+b against c of c+d)."""
    n1, n2, k = a + b, c + d, a + c
    tot = math.comb(n1 + n2, k)
    return sum(math.comb(n1, x) * math.comb(n2, k - x) for x in range(a, min(n1, k) + 1)) / tot


def read_all(unfinished=False):
    data = {}
    for src in ("third", "first", "last"):
        arms = sorted({arm for _, s, arm in COLS if s == src})
        data[src] = score2.read(FOLDERS[src], arms, replay=REPLAYS[src], unfinished=unfinished)
    return data


def extra_stats(src, name):
    """The lines shown and the put-back, twin and back and forth records of one run (live briefs only)."""
    d = os.path.join(FOLDERS[src], "runs", name)
    run = Run(d)
    out = {}
    rp = REPLAYS[src]
    rrun = None
    if rp and os.path.exists(os.path.join(rp, name, "done.json")):
        rrun = Run(os.path.join(rp, name))
    if (src, run.arm) in SHOWN:
        out.update(line_counts(run))
        out["put_back_list"] = put_backs(run)
        out["bf_line_list"] = back_forth_lines(run)
    out["twin_list"] = twins(run, source="live") if src == "third" else []
    if rrun is not None:
        out["twin_list_today_rules"] = twins(rrun, source="replay")
        out["break_diff"] = break_diff(run, rrun)
    else:
        out["twin_list_today_rules"] = out["twin_list"]
    out["regression_flags"] = regression_flags(run, rrun if rrun is not None else run)
    return out


def break_events(rows):
    """score.py's break events of a run's rows ({round: row}): (part, since) the first round it's listed."""
    from score import run_stats
    return run_stats([rows[k] for k in sorted(rows)])["vmc_break_list"]


def break_diff(run, rrun):
    """The breaks a run's own memory flagged (its rules) against those the new binary flags on the same builds (the
    replay), and for each flagged by one only, what the other said of that part that round."""
    old = break_events(run.rows)
    new = break_events(rrun.rows)
    ko = {(e["part"], e["round"]) for e in old}
    kn = {(e["part"], e["round"]) for e in new}

    def said(rows, part, rnd):
        s = (rows.get(rnd) or {}).get("snap") or {}
        cs = [(c["kind"], c["words"], "asked" if c.get("asked") else ("with " + c["with"] if c.get("with") else "unasked"))
              for c in s.get("changes") or [] if c["part"] == part]
        notes = [n for n in s.get("notes") or [] if n.startswith(part + " ")]
        return {"changes": cs, "notes": notes}
    return {"old": len(old), "new": len(new),
            "only_old": [dict(part=p, round=r, new_said=said(rrun.rows, p, r)) for p, r in sorted(ko - kn, key=lambda t: t[1])],
            "only_new": [dict(part=p, round=r, old_said=said(run.rows, p, r)) for p, r in sorted(kn - ko, key=lambda t: t[1])]}


def regression_flags(run, flagged):
    """Each problem fixed and back later (score.py's regression), whether it came back asked, and whether the memory
    (flagged: the run's own, or its replay for today's rules) flagged a break on its parts that round."""
    from score import run_stats
    regs = run_stats([run.rows[k] for k in sorted(run.rows)])["regression_list"]
    out = []
    for f in regs:
        s = flagged.snap(f["back"])
        broken = {b["part"] for b in s.get("broken") or []}
        out.append({"key": f["key"], "fixed": f["round"], "back": f["back"], "asked_back": f["asked_back"],
                    "after_put_back": f["after_put_back"], "parts": f["parts"], "flagged": bool(set(f["parts"]) & broken),
                    "any_break": bool(broken)})
    return out


def regions_unasked(st):
    regs = st.get("region_list") or []
    return {"regions_unasked": sum(1 for g in regs if g["unasked_rounds"]),
            "seesaw_regions_unasked": sum(1 for g in regs if g["seesaw"] and g["unasked_rounds"])}


def agg3(runs):
    g = list(runs)
    a = agg(g)
    if a is None:
        return None
    pb = [e for r in g for e in r.get("put_back_list") or []]
    puts = [e for e in pb if e["what"] == "changed it unasked"]
    a.update({
        "broken_lines": sum(r.get("broken_lines", 0) for r in g) if any("broken_lines" in r for r in g) else None,
        "broken_q_lines": sum(r.get("broken_q_lines", 0) for r in g) if any("broken_lines" in r for r in g) else None,
        "bf_lines": sum(r.get("bf_lines", 0) for r in g) if any("bf_lines" in r for r in g) else None,
        "bf_asked_lines": sum(r.get("bf_asked_lines", 0) for r in g) if any("bf_lines" in r for r in g) else None,
        "pb_lines": len(pb) if any("put_back_list" in r for r in g) else None,
        "pb_puts": len(puts) if any("put_back_list" in r for r in g) else None,
        "pb_to_settled": sum(1 for e in puts if e.get("to_settled")) if any("put_back_list" in r for r in g) else None,
        "pb_undid": sum(1 for e in puts if e.get("undid_fix")) if any("put_back_list" in r for r in g) else None,
        "twins_today_rules": sum(len(r.get("twin_list_today_rules") or []) for r in g),
        "regions_unasked": sum(regions_unasked(r)["regions_unasked"] for r in g) if any("region_list" in r for r in g) else None,
        "seesaw_regions_unasked": sum(regions_unasked(r)["seesaw_regions_unasked"] for r in g) if any("region_list" in r for r in g) else None,
        "max_prompt": max(r.get("max_prompt", 0) for r in g),
    })
    return a


ROWS = [("regressions", "regressions", "%d"), ("of them unasked back", "unasked_back", "%d"), ("asked back", "asked_back", "%d"),
        ("after a put-back", "after_put_back", "%d"), ("problems left at the end (5 runs)", "problems_left", "%d"),
        ("runs clean at the end", "clean_at_end", "%d"), ("runs clean at some round", "clean_some_round", "%d"),
        ("  first clean in rounds", "rounds_to_clean", "%s"),
        ("best score, mean", "best_mean", "%.1f"), ("end score, mean", "end_mean", "%.1f"),
        ("unchanged build sent back when asked to fix", "unchanged_builds", "%d"), ("  of rounds that asked to fix", "fix_rounds", "%d"),
        ("breaks (as the arm's own memory said them)", "breaks", "%d"), ("  as BROKEN?", "breaks_question", "%d"),
        ("rounds that changed a broken part again, unasked", "put_backs", "%d"),
        ("  of them bringing a problem back", "put_backs_regressed", "%d"),
        ("breaks by today's rules (replayed but new W, G)", "breaks_today_rules", "%d"),
        ("  as BROKEN?", "breaks_today_rules_question", "%d"),
        ("twin changes by today's rules", "twins_today_rules", "%d"),
        ("BROKEN lines shown (rounds 1-12)", "broken_lines", "%d"), ("BROKEN? lines shown", "broken_q_lines", "%d"),
        ("put-backs after a BROKEN(?) line", "pb_puts", "%d"), ("  to the settled place", "pb_to_settled", "%d"),
        ("  undoing the breaking round's asked fix", "pb_undid", "%d"),
        ("BACK AND FORTH lines shown", "bf_lines", "%d"), ("'Back and forth, as asked' lines shown", "bf_asked_lines", "%d"),
        ("seesaw keys (a problem back 2+ times)", "seesaw_keys", "%d"),
        ("grid: rounds that went back", "back_rounds", "%d"), ("grid: of them unasked (a BACK AND FORTH warning)", "warning_rounds", "%d"),
        ("grid: back regions", "back_regions", "%d"), ("grid: seesaw regions (back 2+ times)", "seesaw_regions", "%d"),
        ("grid: regions with an unasked swing", "regions_unasked", "%d"),
        ("grid: seesaw regions with an unasked swing", "seesaw_regions_unasked", "%d"),
        ("grid: most times one region went back", "max_times", "%d"),
        ("grid: warnings with a round after them", "warnings_followed", "%d"),
        ("grid: of them back again within 3 rounds", "warnings_back_again", "%d"),
        ("replies looped to the cap", "loops", "%d"), ("said but not done", "said_not_done", "%d"), ("  of claims", "claims", "%d"),
        ("tokens read a run", "prompt_tokens_run", "%.0f"), ("tokens written a run", "out_tokens_run", "%.0f"),
        ("largest prompt (tokens)", "max_prompt", "%d"),
        ("brief characters a request", "brief_chars_request", "%.0f"),
        ("model s a run", "model_s_run", "%.0f"), ("s a round", "s_round", "%.1f"), ("failed rounds", "failed_rounds", "%d"),
        ("time waited for others (s)", "waited_s", "%d")]


def table(cols):
    heads = [h for h, _, _ in COLS]
    out = ["| | " + " | ".join(heads) + " |", "|---|" + "---|" * len(heads)]
    out.append("| runs | " + " | ".join(cell((c or {}).get("runs")) for c in cols) + " |")
    for label, k, fmt in ROWS:
        vals = []
        for c in cols:
            v = (c or {}).get(k)
            if k.endswith("_run") and v is not None and "tokens" in k:
                vals.append("%.1fK" % (v / 1000))
            else:
                vals.append(cell(v, fmt))
        out.append("| %s | %s |" % (label, " | ".join(vals)))
    return "\n".join(out)


def scores_table(data, whole):
    out = ["| run | " + " | ".join(h for h, _, _ in COLS[:5]) + " |", "|---|" + "---|" * 5]
    for n in whole:
        cells = []
        for _, src, arm in COLS[:5]:
            r = data[src].get("%s-r%d-%s" % (MACHINE, n, arm))
            cells.append(" ".join("-" if s is None else str(s) for s in r["scores"]) if r else "-")
        out.append("| %d | %s |" % (n, " | ".join(cells)))
    return "\n".join(out)


def per_run_table(data, whole):
    out = ["| run | " + " | ".join(h for h, _, _ in COLS) + " |", "|---|" + "---|" * len(COLS)]
    for n in whole:
        cells = []
        for _, src, arm in COLS:
            r = data[src].get("%s-r%d-%s" % (MACHINE, n, arm))
            cells.append("%d/%d/%d, %s, %d" % (r["regressions"], r["unasked_back"], r["after_put_back"], r["problems_left"], r["vmc_breaks"]) if r else "-")
        out.append("| %d | %s |" % (n, " | ".join(cells)))
    return "\n".join(out)


def seesaw_list(data, whole):
    out = []
    for head, src, arm in COLS:
        items = []
        for n in whole:
            r = data[src].get("%s-r%d-%s" % (MACHINE, n, arm))
            if not r:
                continue
            for g in r.get("region_list") or []:
                if g["seesaw"]:
                    items.append("run %d %s r%s x%d%s" % (n, "+".join(g["parts"][:3]) or "?", ",".join(map(str, g["rounds"])), g["times"],
                                                         (" (unasked in %s)" % ",".join(map(str, g["unasked_rounds"]))) if g["unasked_rounds"] else " (asked)"))
            for k in r.get("seesaw_keys") or []:
                items.append("run %d key %s" % (n, k))
        out.append("- %s: %s" % (head, "; ".join(items) or "none"))
    return "\n".join(out)


def noise(data, whole):
    """How far each new arm went the first rerun's way: the first round its score differs, and whether round 1's
    request was byte-identical."""
    out = []
    for arm in ("W", "G"):
        for n in whole:
            a = data["third"].get("%s-r%d-%s" % (MACHINE, n, arm))
            b = data["first"].get("%s-r%d-%s" % (MACHINE, n, arm))
            if not a or not b:
                continue
            diff = next((i for i, (x, y) in enumerate(zip(a["scores"], b["scores"])) if x != y), None)
            rq = [os.path.join(FOLDERS[s], "runs", "%s-r%d-%s" % (MACHINE, n, arm), "rounds", "01", "request-0.json") for s in ("third", "first")]
            same_req = os.path.exists(rq[0]) and os.path.exists(rq[1]) and open(rq[0], "rb").read() == open(rq[1], "rb").read()
            rp = [os.path.join(FOLDERS[s], "runs", "%s-r%d-%s" % (MACHINE, n, arm), "rounds", "01", "reply-0.md") for s in ("third", "first")]
            same_reply = os.path.exists(rp[0]) and os.path.exists(rp[1]) and open(rp[0], "rb").read() == open(rp[1], "rb").read()
            out.append({"arm": arm, "run": n, "first_score_difference_round": diff, "round1_request_identical": same_req,
                        "round1_reply_identical": same_reply})
    return out


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--json")
    a.add_argument("--md")
    a.add_argument("--all", action="store_true", help="unfinished runs too")
    a.add_argument("--runs", help="count these runs (lo-hi) instead of the whole runs (for a look before they're done)")
    x = a.parse_args()
    data = read_all(unfinished=x.all)
    for src in data:
        for name, st in data[src].items():
            st.update(extra_stats(src, name))
    whole = sorted({r["run"] for r in data["third"].values() if all(("%s-r%d-%s" % (MACHINE, r["run"], arm)) in data["third"] for arm in ("W", "G"))})
    if x.runs:
        lo, hi = map(int, x.runs.split("-"))
        whole = list(range(lo, hi + 1))
    cols = [agg3(r for r in data[src].values() if r["arm"] == arm and r["run"] in whole) for _, src, arm in COLS]
    by_head = {h: c for (h, _, _), c in zip(COLS, cols)}
    tests = {}
    clean = {h: (c["clean_at_end"], c["runs"] - c["clean_at_end"]) for h, c in by_head.items() if c}
    for g1, g2 in (("new G", "today A (replayed)"), ("new G", "new W"), ("new W", "today A (replayed)"), ("new G", "1st rerun W")):
        if g1 in clean and g2 in clean:
            tests["%s vs %s" % (g1, g2)] = fisher_greater(*clean[g1], *clean[g2])
    if "new G" in clean and "today A (replayed)" in clean and "last night A*" in clean:
        a_both = (clean["today A (replayed)"][0] + clean["last night A*"][0], clean["today A (replayed)"][1] + clean["last night A*"][1])
        tests["new G vs A over both nights"] = fisher_greater(*clean["new G"], *a_both)
        if "1st rerun G" in clean:
            g_both = (clean["new G"][0] + clean["1st rerun G"][0], clean["new G"][1] + clean["1st rerun G"][1])
            tests["G over both reruns vs A over both nights"] = fisher_greater(*g_both, *a_both)
    waits = []
    wp = os.path.join(THIRD, "logs", "waits.jsonl")
    if os.path.exists(wp):
        waits = [json.loads(l) for l in open(wp) if l.strip()]
    text = ["Runs counted: excavator %s (whole runs: both new W and new G done)." % (", ".join(map(str, whole)) or "none"),
            "* last night's arms ran on the old rules and the old binary (built 2026-12-15T09:17:28Z). Every column's grid figures"
            " and 'breaks by today's rules' are the new binary's: live for new W and G, replayed for the rest.",
            "", table(cols), "",
            "Runs clean at the end, one-sided Fisher: " + "; ".join("%s p = %.3f" % (k, v) for k, v in tests.items()),
            "Time waited for others before model calls: %d s over %d checks that found someone else using Ollama or the app." % (
                sum((r.get("waited_calls") or 0) for r in data["third"].values()), len(waits)),
            "", "Per run (regressions/unasked back/after a put-back, problems left, breaks):", "", per_run_table(data, whole),
            "", "Scores, rounds 0 to 12:", "", scores_table(data, whole), "", "Seesaws (grid regions back 2+ times; problem keys back 2+ times):", "",
            seesaw_list(data, whole)]
    out = "\n".join(text)
    print(out)
    if x.md:
        open(x.md, "w").write(out + "\n")
    if x.json:
        json.dump({"whole_runs": whole, "columns": [h for h, _, _ in COLS], "arms": by_head, "fisher_clean_at_end": tests,
                   "noise": noise(data, whole), "runs": data, "waits": waits,
                   "sources": {"third": THIRD, "first": FIRST, "last": LAST, "replays": REPLAYS}},
                  open(x.json, "w"), indent=1, default=str)


if __name__ == "__main__":
    main()
