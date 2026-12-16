"""The A/B's numbers from the runs' logs (runs/<machine>-r<n>-<arm>/log.jsonl): regressions, problems
left, scores, the visual memory's broken settlements, tokens and time, per run, then per arm and machine.

    python3 score.py [--json out.json] [--md out.md] [--runs-dir <folder>] [--all]

A problem is check.py's, keyed by its kind and what it's about (person.py's keys: "spec|Boom and stick",
"floating|Cab", "below ground|Bucket"), so a problem keeps its key whatever its numbers say. A fix is a key
there after one round's build and gone after the next measured one; a regression is a fix whose key comes
back in any later round (counted once per fix). It is

- "asked back" when the round it came back in asked about its part (the request's parts, or the visual
  memory's reading of its words): the model traded one problem of a part for another while working on
  that part (the boom's first point fixed, so it floats; the float fixed, so the point is off again). The
  visual memory can't flag these: a part the request names isn't held to its settlement that round.
- "unasked back" otherwise: a fix undone while the model worked on something else, which is what the
  visual memory is for.
- "after a put-back" when the round before it ended with a broken settlement and in this round that
  part changed again without being asked (the brief's "Put it back, or ask the person" followed, or, in
  arm A, which never sees it, the same thing by chance).

The visual memory's numbers come from each round's snap (every arm has its own ledger; only B, B2 and C
were shown its brief): a break is a settled part changed without being asked, counted once from the
round it's first flagged (it stands in every later round's list until it's mended); its unasked changes
are counted on rounds the snap made (a snap that made no round repeats the last one's)."""
import argparse, glob, json, os, statistics

SCRATCH = os.environ.get("VMC_AB_DIR", "/tmp/chimera-vmc/ab")
BRIEFED = ("B", "B2", "C")


def load(path):
    rows = [json.loads(l) for l in open(path) if l.strip()]
    by = {}
    for r in rows:  # a round logged twice (a restart) keeps its last record
        by[r["round"]] = r
    return [by[k] for k in sorted(by)]


def keys_of(rec):
    f = rec.get("final") or {}
    if not f.get("ok"):
        return None
    return [p["key"] for p in f.get("problems") or []]


def parts_of(rec, key):
    for p in (rec.get("final") or {}).get("problems") or []:
        if p["key"] == key:
            return p.get("parts") or []
    return []


def asked_parts(rec):
    req = rec.get("request") or {}
    out = set(req.get("parts") or [])
    out |= set(((rec.get("snap") or {}).get("asked") or {}).get("parts") or [])
    return out


def fresh_flags(rows):
    """Which rounds' snaps made a round of their own."""
    out, last = {}, None
    for r in rows:
        s = r.get("snap")
        if not s or s.get("round") is None:
            continue
        f = s.get("fresh")
        if f is None:
            f = s.get("round") != last
        out[r["round"]] = bool(f)
        last = s.get("round")
    return out


def run_stats(rows, arm=None):
    measured = [(r["round"], keys_of(r), r) for r in rows if keys_of(r) is not None]
    by_round = {r["round"]: r for r in rows}
    reqs = {r["round"]: (r.get("request") or {}) for r in rows}
    fresh = fresh_flags(rows)
    fixes, prev = [], None
    for n, ks, rec in measured:
        if prev is not None:
            for k in prev[1]:
                if k not in ks:
                    fixes.append({"key": k, "round": n, "asked": k in (reqs.get(n, {}).get("keys") or [])})
        prev = (n, ks, rec)
    for f in fixes:
        nxt = reqs.get(f["round"] + 1)
        f["accepted"] = f["asked"] and nxt is not None and f["key"] not in (nxt.get("keys") or [])
        f["back"] = next((n for n, ks, rec in measured if n > f["round"] and f["key"] in ks), None)
    regs = [f for f in fixes if f["back"] is not None]
    for f in regs:
        rec = by_round[f["back"]]
        broken = (rec.get("snap") or {}).get("broken") or []
        parts = set(parts_of(rec, f["key"]))
        f["parts"] = sorted(parts)
        f["asked_back"] = bool(parts & asked_parts(rec))
        f["vmc_any_break"] = bool(broken)
        f["vmc_caught"] = bool(parts & {b["part"] for b in broken})
        before = by_round.get(f["back"] - 1) or {}
        was_broken = {b["part"] for b in ((before.get("snap") or {}).get("broken") or [])}
        changed = {c["part"] for c in ((rec.get("snap") or {}).get("changes") or []) if not c.get("asked")}
        f["after_put_back"] = bool(was_broken & changed)
        f["request_kind"] = reqs.get(f["back"], {}).get("kind")

    # the visual memory's broken settlements, as events: a settlement in a round's list that wasn't in the
    # round before's (a break stands in every round's list until it's mended, and can break again after)
    events, before = [], set()
    snapped = [r for r in rows if r.get("snap")]
    for r in snapped:
        here = {(b["part"], b["since"]): b for b in (r["snap"].get("broken") or [])}
        for k, b in here.items():
            if k not in before:
                events.append({"part": b["part"], "since": b["since"], "round": r["round"], "back": bool(b.get("back")),
                               "change": b.get("change", "")})
        before = set(here)
    for e in events:
        k = (e["part"], e["since"])
        later = [r for r in snapped if r["round"] > e["round"]]
        e["mended"] = next((r["round"] for r in later if k not in {(b["part"], b["since"]) for b in (r["snap"].get("broken") or [])}), None)
        stood = 1
        for r in later:
            if k not in {(b["part"], b["since"]) for b in (r["snap"].get("broken") or [])}:
                break
            stood += 1
        e["standing_rounds"] = stood
        nxt = by_round.get(e["round"] + 1)
        e["next_changed_it"] = bool(nxt and any(c["part"] == e["part"] for c in ((nxt.get("snap") or {}).get("changes") or [])))
    settled = sum(len(r["snap"].get("settled") or []) for r in snapped if fresh.get(r["round"]))
    unasked, unasked_kinds = 0, {}
    for r in snapped:
        if not fresh.get(r["round"]):
            continue
        for c in r["snap"].get("changes") or []:
            if not c.get("asked") and not c.get("followed") and c.get("kind") not in ("out",):
                unasked += 1
                unasked_kinds[c["kind"]] = unasked_kinds.get(c["kind"], 0) + 1

    scores = [(r["round"], (r.get("final") or {}).get("score")) for r in rows]
    sc = [s for _, s in scores if s is not None]
    builds = [c for r in rows if r["round"] > 0 for c in (r.get("calls") or [])]
    compacts = [c for r in rows for c in ((r.get("compaction") or {}).get("calls") or [])]
    calls = builds + compacts
    last = measured[-1][1] if measured else None
    rounds = [r for r in rows if r["round"] > 0]
    return {
        "rounds": len(rounds),
        "failed_rounds": sum(1 for r in rounds if not (r.get("final") or {}).get("ok") and not r.get("reverted")),
        "retries": sum(1 for r in rounds if len(r.get("attempts") or []) > 1),
        "fixes": len(fixes), "asked_fixes": sum(f["asked"] for f in fixes), "accepted_fixes": sum(f["accepted"] for f in fixes),
        "regressions": len(regs),
        "unasked_back": sum(not f["asked_back"] for f in regs),
        "asked_back": sum(f["asked_back"] for f in regs),
        "after_put_back": sum(f["after_put_back"] for f in regs),
        "accepted_regressions": sum(f["accepted"] for f in regs),
        "regression_list": regs,
        "problems_left": None if last is None else len(last),
        "score_start": sc[0] if sc else None, "score_end": sc[-1] if sc else None, "score_best": min(sc) if sc else None,
        "rounds_to_clean": next((n for n, s in scores if s == 0), None),
        "scores": [s for _, s in scores],
        "settlements": settled,
        "vmc_breaks": len(events), "vmc_breaks_back": sum(e["back"] for e in events),
        "vmc_breaks_mended": sum(e["mended"] is not None for e in events),
        "vmc_break_rounds": sum(e["standing_rounds"] for e in events),
        "vmc_break_list": events,
        "vmc_caught": sum(f["vmc_caught"] for f in regs),
        "vmc_caught_unasked": sum(f["vmc_caught"] for f in regs if not f["asked_back"]),
        "unasked_changes": unasked, "unasked_kinds": unasked_kinds,
        "prompt_tokens": sum(c.get("prompt_eval_count") or 0 for c in calls),
        "out_tokens": sum(c.get("eval_count") or 0 for c in calls),
        "build_prompt_mean": statistics.mean([c.get("prompt_eval_count") or 0 for c in builds]) if builds else 0,
        "max_prompt": max([c.get("prompt_eval_count") or 0 for c in calls] or [0]),
        "model_seconds": round(sum((c.get("total_duration") or 0) / 1e9 for c in calls), 1),
        "round_seconds": round(sum(r.get("seconds") or 0 for r in rounds), 1),
        "waited": sum(c.get("waited") or 0 for c in calls),
        "pictures_sent": sum(c.get("pictures") or 0 for c in builds),
        "picture_tokens": sum(c.get("picture_tokens") or 0 for c in builds),
        "brief_chars": sum(((r.get("brief_sent") or {}).get("chars") or 0) for r in rounds),
        "loops": sum(1 for c in builds if c.get("done_reason") == "length"),
        "build_calls": len(builds),
        "notes_written": sum(1 for r in rounds for a in (r.get("attempts") or []) if a.get("vmc_note")),
        "said_not_done": sum(1 for r in snapped if fresh.get(r["round"]) for c in (r["snap"].get("claims") or []) if not c.get("done")),
        "claims": sum(1 for r in snapped if fresh.get(r["round"]) for c in (r["snap"].get("claims") or [])),
        "reverted": sum(1 for r in rows if r.get("reverted")),
    }


def spread(vals, fmt="%.1f"):
    vals = [v for v in vals if v is not None]
    if not vals:
        return "-"
    m = statistics.mean(vals)
    if len(vals) == 1:
        return fmt % m
    return (fmt + " (%s-%s)") % (m, _n(min(vals)), _n(max(vals)))


def _n(v):
    return ("%d" % v) if float(v).is_integer() else ("%.1f" % v)


def read_runs(runs_dir, unfinished=False):
    runs = {}
    for path in sorted(glob.glob(os.path.join(runs_dir, "*-r*-*", "log.jsonl"))):
        name = os.path.basename(os.path.dirname(path))
        machine, rest = name.rsplit("-r", 1)
        n, arm = rest.split("-", 1)
        if not unfinished and not os.path.exists(os.path.join(os.path.dirname(path), "done.json")):
            continue
        runs[name] = dict(machine=machine, run=int(n), arm=arm, **run_stats(load(path), arm))
    return runs


def tables(runs):
    lines = []
    cols = [("runs", None), ("regressions", "regressions"), ("unasked back", "unasked_back"), ("asked back", "asked_back"),
            ("after a put-back", "after_put_back"), ("fixes", "fixes"), ("problems left", "problems_left"), ("best", "score_best"),
            ("rounds to clean", "rounds_to_clean"), ("breaks", "vmc_breaks"), ("unasked changes", "unasked_changes"),
            ("looped replies", "loops"), ("tokens read", "prompt_tokens"), ("tokens written", "out_tokens"), ("s a round", None)]
    lines.append("| machine | arm | " + " | ".join(c for c, _ in cols) + " |")
    lines.append("|" + "---|" * (len(cols) + 2))
    groups = {}
    for r in runs.values():
        groups.setdefault((r["machine"], r["arm"]), []).append(r)
    for (machine, arm) in sorted(groups):
        g = groups[(machine, arm)]
        cells = []
        for c, k in cols:
            if c == "runs":
                cells.append(str(len(g)))
            elif c == "s a round":
                cells.append(spread([r["round_seconds"] / max(1, r["rounds"]) for r in g], "%.0f"))
            elif k in ("prompt_tokens", "out_tokens"):
                cells.append(spread([r[k] / 1000 for r in g], "%.0fK").replace(".0)", ")"))
            else:
                cells.append(spread([r[k] for r in g]))
        lines.append("| %s | %s | %s |" % (machine, arm, " | ".join(cells)))
    lines.append("")
    lines.append("| arm | runs | regressions | unasked back | of them caught by a break | asked back | after a put-back | problems left | runs clean at the end | breaks | breaks mended | settlements | unasked changes | looped replies | said but not done | tokens read a run | tokens written a run | model s a run |")
    lines.append("|" + "---|" * 18)
    arms = {}
    for r in runs.values():
        arms.setdefault(r["arm"], []).append(r)
    for arm in sorted(arms):
        g = arms[arm]
        lines.append("| %s | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d of %d | %.0fK | %.1fK | %.0f |" % (
            arm, len(g), sum(r["regressions"] for r in g), sum(r["unasked_back"] for r in g), sum(r["vmc_caught_unasked"] for r in g),
            sum(r["asked_back"] for r in g), sum(r["after_put_back"] for r in g),
            sum(r["problems_left"] or 0 for r in g), sum(1 for r in g if r["problems_left"] == 0),
            sum(r["vmc_breaks"] for r in g), sum(r["vmc_breaks_mended"] for r in g), sum(r["settlements"] for r in g),
            sum(r["unasked_changes"] for r in g), sum(r["loops"] for r in g),
            sum(r["said_not_done"] for r in g), sum(r["claims"] for r in g),
            statistics.mean(r["prompt_tokens"] for r in g) / 1000, statistics.mean(r["out_tokens"] for r in g) / 1000,
            statistics.mean(r["model_seconds"] for r in g)))
    lines.append("")
    lines.append("Per run:")
    for name in sorted(runs):
        r = runs[name]
        lines.append("- %s: scores %s; regressions %d %s; breaks %d %s; problems left %s; %d unasked changes; %d looped; tokens %d read, %d written; %.0f s of model time" % (
            name, " ".join("-" if s is None else str(s) for s in r["scores"]), r["regressions"],
            [(f["key"], f["round"], f["back"], "asked back" if f["asked_back"] else "unasked back", "after a put-back" if f["after_put_back"] else "",
              "caught" if f["vmc_caught"] else ("a break that round" if f["vmc_any_break"] else "not flagged")) for f in r["regression_list"]],
            r["vmc_breaks"], [(e["part"], e["round"], "mended %s" % e["mended"] if e["mended"] else "stood") for e in r["vmc_break_list"]],
            r["problems_left"], r["unasked_changes"], r["loops"], r["prompt_tokens"], r["out_tokens"], r["model_seconds"]))
    return "\n".join(lines)


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--json")
    a.add_argument("--md")
    a.add_argument("--runs-dir", default=os.path.join(SCRATCH, "runs"), help="the folder of runs (default: the study's)")
    a.add_argument("--all", action="store_true", help="unfinished runs too")
    x = a.parse_args()
    runs = read_runs(x.runs_dir, x.all)
    text = tables(runs)
    print(text)
    if x.md:
        open(x.md, "w").write(text + "\n")
    if x.json:
        json.dump(runs, open(x.json, "w"), indent=1)


if __name__ == "__main__":
    main()
