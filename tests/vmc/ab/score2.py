"""The rerun's numbers (rerun.py; docs/vmc-tasks/ab-rerun.md): today's excavator arms A, W and G beside last
night's A, B and B2 (runs 1 to 5), with everything score.py counts plus the cube grid's back and forth and the
seesaws.

    python3 score2.py [--json out.json] [--md out.md] [--today <folder>] [--last <folder>] [--all]

Today's runs are in $VMC_AB_DIR/runs (default: this session's vmc/ab2), last night's in vmc/ab/runs. The grid's
records: A's and G's own memory (the grid on), W's measuring memory (.vmc-grid, never shown); last night's arms
ran without a grid, so theirs come from replay_grid.py's replay of their kept states through the same binary
(<today>/replay/<run>/log.jsonl), when it has run.

- A **back** is a round in which a grid region went back to how an earlier kept round had it (the binary's
  VMCRound.BackAndForth record; "asked" when the round's request named its parts). A **warning** is one not
  asked: what G's brief leads with as "BACK AND FORTH: ...", sent with the next request.
- A **region** joins a run's backs whose cubes overlap; a **seesaw region** went back in 2 or more rounds (or
  one record says it has gone back and forth 2 or more times).
- A **seesaw key** is a check.py problem (score.py's key) that came back after a fix 2 or more times in a run.
- A **break** is score.py's (a settled part changed without being asked, from the round it's first flagged), split
  into "BROKEN" and "BROKEN?" (the binary's Near: a part next to the asked one, worded as a question). For W it's
  the shown memory's (grid off)."""
import argparse, glob, json, os, re, statistics, sys
from collections import Counter

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
from score import load, run_stats  # noqa: E402

TODAY = os.environ.get("VMC_AB_DIR", "/tmp/chimera-vmc/ab2")
LAST = "/tmp/chimera-vmc/ab"
MACHINE = "excavator"
TODAY_ARMS = ("A", "W", "G")
LAST_ARMS = ("A", "B", "B2")


def grid_rounds(rows, arm):
    """[(round, back_and_forth, cubes)] from the arm's grid memory: rounds its snaps made (fresh)."""
    out = []
    for r in rows:
        s = r.get("snap") or {}
        g = s.get("grid_measure") if arm == "W" else s
        if not g or g.get("round") is None or g.get("fresh") is False:
            continue
        if not g.get("cubes_compared") and not g.get("back_and_forth"):
            out.append((r["round"], [], []))
            continue
        out.append((r["round"], g.get("back_and_forth") or [], g.get("cubes") or []))
    return out


def overlap(a, b):
    return all(a["lo"][i] <= b["hi"][i] and b["lo"][i] <= a["hi"][i] for i in range(3))


def regions(backs):
    """The run's backs [(round, record)] joined into regions by overlapping cubes."""
    groups = []
    for rnd, bf in backs:
        item = {"lo": list(bf["lo"]), "hi": list(bf["hi"]), "items": [(rnd, bf)]}
        hit = [g for g in groups if overlap(g, item)]
        for g in hit:
            item["lo"] = [min(a, b) for a, b in zip(item["lo"], g["lo"])]
            item["hi"] = [max(a, b) for a, b in zip(item["hi"], g["hi"])]
            item["items"] += g["items"]
        groups = [g for g in groups if g not in hit] + [item]
    out = []
    for g in groups:
        rounds = sorted({rnd for rnd, _ in g["items"]})
        times = max(bf.get("times") or 0 for _, bf in g["items"])
        parts = Counter(p for _, bf in g["items"] for p in (bf.get("parts") or []))
        out.append({"rounds": rounds, "times": times, "parts": [p for p, _ in parts.most_common(4)],
                    "unasked_rounds": sorted({rnd for rnd, bf in g["items"] if not bf.get("asked")}),
                    "seesaw": len(rounds) >= 2 or times >= 2, "lo": g["lo"], "hi": g["hi"]})
    out.sort(key=lambda g: g["rounds"][0])
    return out


def after_warnings(backs, last_round=12):
    """Each unasked back (a BACK AND FORTH warning, shown to G with the next request) and whether the same cubes
    went back again in the next 3 rounds (as asked or not)."""
    out = []
    for rnd, bf in backs:
        if bf.get("asked"):
            continue
        again = sorted({r2 for r2, b2 in backs if rnd < r2 <= rnd + 3 and overlap(bf, b2)})
        out.append({"round": rnd, "parts": bf.get("parts"), "again": again, "followed": min(3, last_round - rnd)})
    return out


def grid_stats(grows):
    backs = [(rnd, bf) for rnd, bfs, _ in grows for bf in bfs]
    regs = regions(backs)
    warned = after_warnings(backs)
    return {
        "warnings_followed": sum(1 for w in warned if w["followed"] > 0),
        "warnings_back_again": sum(1 for w in warned if w["again"]),
        "warning_list": warned,
        "grid_rounds": len(grows),
        "cube_changes": sum(len(c) for _, _, c in grows),
        "back_rounds": len({rnd for rnd, _ in backs}),
        "backs": len(backs),
        "backs_unasked": sum(1 for _, bf in backs if not bf.get("asked")),
        "warning_rounds": len({rnd for rnd, bf in backs if not bf.get("asked")}),
        "back_regions": len(regs),
        "seesaw_regions": sum(1 for g in regs if g["seesaw"]),
        "max_times": max([g["times"] for g in regs] or [0]),
        "region_list": regs,
    }


def break_split(rows, st):
    near = 0
    for e in st["vmc_break_list"]:
        rec = next((r for r in rows if r["round"] == e["round"]), None)
        b = next((b for b in ((rec or {}).get("snap") or {}).get("broken") or [] if b["part"] == e["part"] and b["since"] == e["since"]), {})
        if b.get("near"):
            near += 1
    return {"breaks_question": near, "breaks_plain": len(st["vmc_break_list"]) - near}


def put_backs(rows, st):
    """Breaks after which the next round changed that part again unasked (a put-back, or the same thing by
    chance in an arm never shown it), and of those, the ones where a fixed problem came back that round."""
    by = {r["round"]: r for r in rows}
    n = brought = 0
    for e in st["vmc_break_list"]:
        nxt = by.get(e["round"] + 1)
        if not nxt:
            continue
        ch = [c for c in ((nxt.get("snap") or {}).get("changes") or []) if c["part"] == e["part"] and not c.get("asked")]
        if ch:
            n += 1
            if any(f["back"] == e["round"] + 1 and f["after_put_back"] for f in st["regression_list"]):
                brought += 1
    return {"put_backs": n, "put_backs_regressed": brought}


def code_of(path):
    """A build's code without its comments and spacing, so a reply that only rewords a comment counts as unchanged."""
    out = []
    for line in open(path):
        line = line.split("#", 1)[0].strip()
        if line:
            out.append(re.sub(r"\s+", "", line))
    return "\n".join(out)


def unchanged_builds(folder, d, n, rows):
    """Rounds that asked for a fix (check.py's problems, or a problem next to an earlier fix) and got the build
    back unchanged: (how many, of how many such rounds)."""
    r0 = json.load(open(os.path.join(folder, "runs", "%s-r%d" % (MACHINE, n), "round0", "done.json")))
    prev = code_of(r0["build"]) if os.path.exists(r0["build"]) else None
    same = asked = 0
    for r in rows:
        f = r.get("final") or {}
        if r["round"] == 0 or not f.get("ok") or r.get("reverted"):
            continue
        code = code_of(os.path.join(d, "rounds", "%02d" % r["round"], f["tag"] + ".py"))
        if (r.get("request") or {}).get("kind") in ("problems", "tempt"):
            asked += 1
            same += code == prev
        prev = code
    return same, asked


def seesaw_keys(st):
    c = Counter(f["key"] for f in st["regression_list"])
    return sorted(k for k, n in c.items() if n >= 2)


def read(folder, arms, replay=None, unfinished=False):
    runs = {}
    for arm in arms:
        for path in sorted(glob.glob(os.path.join(folder, "runs", "%s-r*-%s" % (MACHINE, arm), "log.jsonl"))):
            d = os.path.dirname(path)
            name = os.path.basename(d)
            n = int(name.split("-r", 1)[1].split("-", 1)[0])
            if n > 5:
                continue
            if not unfinished and not os.path.exists(os.path.join(d, "done.json")):
                continue
            rows = load(path)
            st = run_stats(rows, arm)
            st.update(break_split(rows, st))
            st.update(put_backs(rows, st))
            st["seesaw_keys"] = seesaw_keys(st)
            st["unchanged_builds"], st["fix_rounds"] = unchanged_builds(folder, d, n, rows)
            grows = None
            if replay is None:
                grows = grid_rounds(rows, arm)
                st["breaks_today_rules"], st["breaks_today_rules_question"] = st["vmc_breaks"], st["breaks_question"]
            else:
                rp = os.path.join(replay, name, "log.jsonl")
                if os.path.exists(rp) and os.path.exists(os.path.join(replay, name, "done.json")):
                    rrows = load(rp)
                    grows = grid_rounds(rrows, "replay")
                    # last night's builds under today's rules: the replay's own breaks
                    rst = run_stats(rrows, arm)
                    split = break_split(rrows, rst)
                    st["breaks_today_rules"] = rst["vmc_breaks"]
                    st["breaks_today_rules_question"] = split["breaks_question"]
            if grows is not None:
                st.update(grid_stats(grows))
            st["machine"], st["run"], st["arm"] = MACHINE, n, arm
            st["waited_calls"] = st.pop("waited")
            runs[name] = st
    return runs


def agg(group):
    g = list(group)
    if not g:
        return None

    def tot(k):
        vals = [r.get(k) for r in g if r.get(k) is not None]
        return sum(vals) if vals else None

    def mean(k):
        vals = [r.get(k) for r in g if r.get(k) is not None]
        return statistics.mean(vals) if vals else None

    rounds = sum(r["rounds"] for r in g)
    return {
        "runs": len(g), "regressions": tot("regressions"), "unasked_back": tot("unasked_back"), "asked_back": tot("asked_back"),
        "after_put_back": tot("after_put_back"), "problems_left": tot("problems_left"),
        "clean_at_end": sum(1 for r in g if r["problems_left"] == 0),
        "clean_some_round": sum(1 for r in g if r["rounds_to_clean"] is not None),
        "rounds_to_clean": sorted(r["rounds_to_clean"] for r in g if r["rounds_to_clean"] is not None),
        "best_mean": mean("score_best"), "end_mean": mean("score_end"),
        "breaks": tot("vmc_breaks"), "breaks_question": tot("breaks_question"), "breaks_plain": tot("breaks_plain"),
        "breaks_mended": tot("vmc_breaks_mended"),
        "put_backs": tot("put_backs"), "put_backs_regressed": tot("put_backs_regressed"),
        "unchanged_builds": tot("unchanged_builds"), "fix_rounds": tot("fix_rounds"),
        "breaks_today_rules": tot("breaks_today_rules"), "breaks_today_rules_question": tot("breaks_today_rules_question"),
        "seesaw_keys": sum(len(r["seesaw_keys"]) for r in g),
        "seesaw_key_list": [(r["run"], k) for r in g for k in r["seesaw_keys"]],
        "backs": tot("backs"), "backs_unasked": tot("backs_unasked"), "back_rounds": tot("back_rounds"),
        "warning_rounds": tot("warning_rounds"), "back_regions": tot("back_regions"), "seesaw_regions": tot("seesaw_regions"),
        "max_times": max([r.get("max_times") or 0 for r in g]) if any("max_times" in r for r in g) else None,
        "warnings_followed": tot("warnings_followed"), "warnings_back_again": tot("warnings_back_again"),
        "loops": tot("loops"), "claims": tot("claims"), "said_not_done": tot("said_not_done"),
        "prompt_tokens_run": mean("prompt_tokens"), "out_tokens_run": mean("out_tokens"), "model_s_run": mean("model_seconds"),
        "s_round": sum(r["round_seconds"] for r in g) / max(1, rounds), "waited_s": tot("waited_calls"),
        "brief_chars_request": sum(r["brief_chars"] for r in g) / max(1, rounds),
        "failed_rounds": tot("failed_rounds"),
    }


def cell(v, fmt="%d"):
    if v is None:
        return "-"
    if isinstance(v, list):
        return ", ".join(map(str, v)) or "-"
    if isinstance(v, float) and fmt == "%d":
        return "%.1f" % v
    return fmt % v


def table(arms_today, arms_last):
    rows = [("regressions", "regressions", "%d"), ("of them unasked back", "unasked_back", "%d"), ("asked back", "asked_back", "%d"),
            ("after a put-back", "after_put_back", "%d"), ("problems left at the end (5 runs)", "problems_left", "%d"),
            ("runs clean at the end", "clean_at_end", "%d"), ("runs clean at some round", "clean_some_round", "%d"),
            ("  first clean in rounds", "rounds_to_clean", "%s"),
            ("best score, mean", "best_mean", "%.1f"), ("end score, mean", "end_mean", "%.1f"),
            ("unchanged build sent back when asked to fix", "unchanged_builds", "%d"), ("  of rounds that asked to fix", "fix_rounds", "%d"),
            ("breaks", "breaks", "%d"), ("  as BROKEN?", "breaks_question", "%d"),
            ("rounds that changed a broken part again, unasked", "put_backs", "%d"),
            ("  of them bringing a problem back", "put_backs_regressed", "%d"),
            ("breaks by today's rules (last night: replayed)", "breaks_today_rules", "%d"),
            ("  as BROKEN?", "breaks_today_rules_question", "%d"),
            ("seesaw keys (a problem back 2+ times)", "seesaw_keys", "%d"),
            ("grid: rounds that went back", "back_rounds", "%d"), ("grid: of them unasked (a BACK AND FORTH warning)", "warning_rounds", "%d"),
            ("grid: back regions", "back_regions", "%d"), ("grid: seesaw regions (back 2+ times)", "seesaw_regions", "%d"),
            ("grid: most times one region went back", "max_times", "%d"),
            ("grid: warnings with a round after them", "warnings_followed", "%d"),
            ("grid: of them back again within 3 rounds", "warnings_back_again", "%d"),
            ("replies looped to the cap", "loops", "%d"), ("said but not done", "said_not_done", "%d"),
            ("tokens read a run", "prompt_tokens_run", "%.0f"), ("tokens written a run", "out_tokens_run", "%.0f"),
            ("brief characters a request", "brief_chars_request", "%.0f"),
            ("model s a run", "model_s_run", "%.0f"), ("s a round", "s_round", "%.1f")]
    heads = ["today A", "today W", "today G", "last night A", "last night B", "last night B2"]
    cols = [arms_today.get(a) for a in TODAY_ARMS] + [arms_last.get(a) for a in LAST_ARMS]
    out = ["| | " + " | ".join(heads) + " |", "|---|" + "---|" * len(heads)]
    out.append("| runs | " + " | ".join(cell((c or {}).get("runs")) for c in cols) + " |")
    for label, k, fmt in rows:
        vals = []
        for c in cols:
            v = (c or {}).get(k)
            if k.endswith("_run") and v is not None and "tokens" in k:
                vals.append("%.1fK" % (v / 1000))
            else:
                vals.append(cell(v, fmt))
        out.append("| %s | %s |" % (label, " | ".join(vals)))
    return "\n".join(out)


def per_run(runs):
    lines = []
    for name in sorted(runs, key=lambda n: (runs[n]["run"], TODAY_ARMS.index(runs[n]["arm"]) if runs[n]["arm"] in TODAY_ARMS else 9)):
        r = runs[name]
        regs = [(f["key"], f["round"], f["back"], "asked" if f["asked_back"] else "unasked", "after a put-back" if f["after_put_back"] else "")
                for f in r["regression_list"]]
        bfs = [("%s r%s x%d" % ("+".join(g["parts"][:2]) or "?", ",".join(map(str, g["rounds"])), g["times"])) for g in r.get("region_list") or []]
        lines.append("- %s: scores %s; regressions %d %s; seesaw keys %s; breaks %d (%d as BROKEN?) %s; grid backs %s in regions %s; problems left %s; %d looped; %.0f s of model time" % (
            name, " ".join("-" if s is None else str(s) for s in r["scores"]), r["regressions"], regs, r["seesaw_keys"],
            r["vmc_breaks"], r["breaks_question"], [(e["part"], e["round"], "mended %s" % e["mended"] if e["mended"] else "stood") for e in r["vmc_break_list"]],
            r.get("backs", "-"), bfs or "-", r["problems_left"], r["loops"], r["model_seconds"]))
    return "\n".join(lines)


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--json")
    a.add_argument("--md")
    a.add_argument("--today", default=TODAY)
    a.add_argument("--last", default=LAST)
    a.add_argument("--all", action="store_true", help="unfinished runs too")
    x = a.parse_args()
    today = read(x.today, TODAY_ARMS, unfinished=x.all)
    last = read(x.last, LAST_ARMS, replay=os.path.join(x.today, "replay"))
    # Only whole runs (all three of today's arms) go in the arms' figures, so they stay even.
    whole = sorted({r["run"] for r in today.values() if all(("%s-r%d-%s" % (MACHINE, r["run"], arm)) in today for arm in TODAY_ARMS)})
    arms_today = {arm: agg(r for r in today.values() if r["arm"] == arm and r["run"] in whole) for arm in TODAY_ARMS}
    arms_last = {arm: agg(r for r in last.values() if r["arm"] == arm and r["run"] in whole) for arm in LAST_ARMS}
    waits = []
    wp = os.path.join(x.today, "logs", "waits.jsonl")
    if os.path.exists(wp):
        waits = [json.loads(l) for l in open(wp) if l.strip()]
    text = ["Runs counted: excavator %s (whole runs, all of A, W and G)." % (", ".join(map(str, whole)) or "none"),
            "Last night's arms ran on the old rules and binary (chimera built 2026-12-15T09:17:28Z); their grid figures come from replaying their kept states through today's binary.",
            "", table(arms_today, arms_last), "",
            "Time waited for others before model calls: %d s over %d checks that found someone else using Ollama or the app." % (
                sum((r.get("waited_calls") or 0) for r in today.values()), len(waits)),
            "", "Per run, today:", per_run(today), "", "Per run, last night:", per_run(last)]
    out = "\n".join(text)
    print(out)
    if x.md:
        open(x.md, "w").write(out + "\n")
    if x.json:
        json.dump({"whole_runs": whole, "arms_today": arms_today, "arms_last_night": arms_last, "today": today, "last_night": last,
                   "waits": waits}, open(x.json, "w"), indent=1, default=str)


if __name__ == "__main__":
    main()
