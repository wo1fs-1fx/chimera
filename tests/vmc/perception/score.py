"""Scores the perception study's answers (results/<model>.jsonl from ask.py) and writes
results/tables.md and results/summary.json in the scratch folder.

    python3 score.py

A pair's answer is right on the part when its name matches the changed part's (case, spaces and
underscores ignored), right on the kind when "how" is the change's kind; both is both. A false alarm is
changed: true on a pair where nothing changed. Seconds are Ollama's own time for the call without
loading the model; prompt tokens are Ollama's prompt_eval_count.

Two counts were added by the audit (Dec 15 2026), beside the ones the report first gave:
- False alarms on distinct pictures. Unchanged pairs of one machine and view are the same pictures (the
  renders are deterministic), so excavator-threequarter-n01 and -n03 are one pair asked twice; "distinct"
  counts each machine and view once (5 in the run set, not 6).
- The kind with "turned" also taken for a mirror. Every mirrored part here is symmetric left to right about
  its own centre, so mirroring it front to back gives exactly the shape a 180-degree turn about the vertical
  axis gives: "turned" is as right as "mirrored" for those pairs.
"""
import json, os, re, statistics
from collections import Counter, defaultdict

# Where renders, pictures and answers go; VMC_PERCEPTION_DIR moves them.
SCRATCH = os.environ.get("VMC_PERCEPTION_DIR", "/tmp/chimera-vmc/perception")
MODELS = ["qwen3.8:27b", "gemma4:12b-it-q4_K_M", "qwen4-uncensored:q8"]
SHORT = {"qwen3.8:27b": "qwen3.8:27b", "gemma4:12b-it-q4_K_M": "gemma4:12b", "qwen4-uncensored:q8": "qwen4 q8"}
PRES = ["A", "B", "C", "D", "E", "BP"]
PRES_WORDS = {"A": "A two pictures", "B": "B side by side", "C": "C + red boxes", "D": "D + boxes + words",
              "E": "E words alone", "BP": "BP parts pass + legend"}
BIG = 0.05  # a part with at least 5% of the machine's pixels in that view is big


def norm(s):
    return re.sub(r"[^a-z0-9]", "", (s or "").lower())


def results(model):
    out = {}
    path = os.path.join(SCRATCH, "results", model.replace(":", "_") + ".jsonl")
    if os.path.exists(path):
        for line in open(path):
            r = json.loads(line)
            out[r["task"]] = r  # a task run again keeps its last answer
    return out


def pct(a, b):
    return "%d/%d (%d%%)" % (a, b, round(100 * a / b)) if b else "-"


def med(xs):
    xs = [x for x in xs if x is not None]
    return statistics.median(xs) if xs else None


def judge(p, ans):
    if not isinstance(ans, dict):
        return {"ok": False}
    changed = ans.get("changed") is True
    part, how = ans.get("part"), ans.get("how")
    return {"ok": True, "changed": changed, "part_right": norm(part) == norm(p["part"]),
            "kind_right": how == p["kind"], "how": how, "part": part,
            # a mirror of these left-right symmetric parts is the same shape as a 180-degree turn about Z
            "kind_right_turn_ok": how == p["kind"] or (p["kind"] == "mirrored" and how == "turned"),
            "consistent": changed == (how not in (None, "none"))}


def distinct_none(pairs):
    """One unchanged pair per machine and view: the others are the same pictures asked again."""
    seen, out = set(), []
    for p in pairs:
        if (p["machine"], p["view"]) not in seen:
            seen.add((p["machine"], p["view"]))
            out.append(p)
    return out


def main():
    man = json.load(open(os.path.join(SCRATCH, "manifest.json")))
    run = json.load(open(os.path.join(SCRATCH, "run.json")))
    pairs = {p["id"]: p for p in man["pairs"]}
    strips = {s["id"]: s for s in man["strips"]}
    run_pairs = [pairs[i] for i in run["run_pairs"]]
    summary = {"pairs": {}, "strips": {}, "by_size": {}, "by_view": {}, "by_kind": {}, "confusion": {},
               "repaint": {}, "errors": {}, "calls": {}}
    lines = []
    W = lines.append

    W("### Pairs: right part, right kind, both, false alarms\n")
    W("Change pairs asked in every presentation: %d (moved, turned, resized, removed, mirrored); unchanged pairs: %d. "
      "Repaints (asked in BP only) are scored apart below.\n" % (
          sum(1 for p in run_pairs if p["kind"] not in ("none", "repainted")), sum(1 for p in run_pairs if p["kind"] == "none")))
    W("False alarms are given on the distinct unchanged pictures (one pair per machine and view) and, in "
      "brackets, on every unchanged pair as asked. \"Kind, turn ok\" also takes \"turned\" for a mirror.\n")
    W("| model | presentation | part | kind | kind, turn ok | both | both, turn ok | saw a change | false alarms, distinct (as asked) | median s | median prompt tokens |")
    W("|---|---|---|---|---|---|---|---|---|---|---|")
    distinct = {p["id"] for p in distinct_none([p for p in run_pairs if p["kind"] == "none"])}
    for m in MODELS:
        res = results(m)
        summary["calls"][m] = len(res)
        summary["errors"][m] = sorted(t for t, r in res.items() if r.get("error") or r.get("answer") is None)
        for pres in PRES:
            ch = [p for p in run_pairs if p["kind"] not in ("none", "repainted")]
            no = [p for p in run_pairs if p["kind"] == "none"]
            js, secs, toks = [], [], []
            for p in ch + no:
                r = res.get("%s/%s" % (p["id"], pres))
                if not r:
                    continue
                secs.append(r.get("total_s"))
                toks.append(r.get("prompt_eval_count"))
                js.append((p, judge(p, r.get("answer"))))
            c = [(p, j) for p, j in js if p["kind"] != "none"]
            n = [(p, j) for p, j in js if p["kind"] == "none"]
            part = sum(1 for _, j in c if j.get("part_right"))
            kind = sum(1 for _, j in c if j.get("kind_right"))
            both = sum(1 for _, j in c if j.get("part_right") and j.get("kind_right"))
            kind2 = sum(1 for _, j in c if j.get("kind_right_turn_ok"))
            both2 = sum(1 for _, j in c if j.get("part_right") and j.get("kind_right_turn_ok"))
            saw = sum(1 for _, j in c if j.get("changed"))
            fa = sum(1 for _, j in n if j.get("changed"))
            nd = [(p, j) for p, j in n if p["id"] in distinct]
            fad = sum(1 for _, j in nd if j.get("changed"))
            s, t = med(secs), med(toks)
            summary["pairs"]["%s|%s" % (m, pres)] = {"n": len(c), "part": part, "kind": kind, "both": both, "saw": saw,
                                                     "kind_turn_ok": kind2, "both_turn_ok": both2,
                                                     "none_n": len(n), "false_alarms": fa,
                                                     "none_distinct_n": len(nd), "false_alarms_distinct": fad,
                                                     "median_s": s, "median_tokens": t}
            W("| %s | %s | %s | %s | %s | %s | %s | %s | %s (%d/%d) | %s | %s |" % (
                SHORT[m], PRES_WORDS[pres], pct(part, len(c)), pct(kind, len(c)), pct(kind2, len(c)),
                pct(both, len(c)), pct(both2, len(c)), pct(saw, len(c)), pct(fad, len(nd)), fa, len(n),
                "%.1f" % s if s is not None else "-", "%d" % t if t is not None else "-"))
            # splits
            for key, fn, out in (("size", lambda p: "big" if p["part_share"] >= BIG else "small", summary["by_size"]),
                                 ("view", lambda p: p["view"], summary["by_view"]),
                                 ("kind", lambda p: p["kind"], summary["by_kind"])):
                for p, j in c:
                    k = "%s|%s|%s" % (m, pres, fn(p))
                    d = out.setdefault(k, {"n": 0, "part": 0, "kind": 0, "both": 0})
                    d["n"] += 1
                    d["part"] += bool(j.get("part_right"))
                    d["kind"] += bool(j.get("kind_right"))
                    d["both"] += bool(j.get("part_right") and j.get("kind_right"))
            for p, j in c:
                conf = summary["confusion"].setdefault(pres, Counter())
                conf["%s>%s" % (p["kind"], j.get("how"))] += 1
        # repaints, BP only
        rp = [p for p in run_pairs if p["kind"] == "repainted"]
        js = [judge(p, (res.get("%s/BP" % p["id"]) or {}).get("answer")) for p in rp]
        summary["repaint"][m] = {"n": len(rp), "part": sum(1 for j in js if j.get("part_right")),
                                 "kind": sum(1 for j in js if j.get("kind_right")),
                                 "both": sum(1 for j in js if j.get("part_right") and j.get("kind_right")),
                                 "answers": [(p["part"], j.get("part"), j.get("how")) for p, j in zip(rp, js)]}

    W("\n### All three models together\n")
    W("| presentation | part | kind | kind, turn ok | both | both, turn ok | saw a change | false alarms, distinct (as asked) |")
    W("|---|---|---|---|---|---|---|---|")
    for pres in PRES:
        d = [summary["pairs"]["%s|%s" % (m, pres)] for m in MODELS]
        n = sum(x["n"] for x in d)
        W("| %s | %s | %s | %s | %s | %s | %s | %s (%d/%d) |" % (
            PRES_WORDS[pres], pct(sum(x["part"] for x in d), n), pct(sum(x["kind"] for x in d), n),
            pct(sum(x["kind_turn_ok"] for x in d), n), pct(sum(x["both"] for x in d), n),
            pct(sum(x["both_turn_ok"] for x in d), n), pct(sum(x["saw"] for x in d), n),
            pct(sum(x["false_alarms_distinct"] for x in d), sum(x["none_distinct_n"] for x in d)),
            sum(x["false_alarms"] for x in d), sum(x["none_n"] for x in d)))

    W("\n### Repaints (parts pass, BP only)\n")
    W("| model | part | kind | both | answers (truth: said part, said kind) |")
    W("|---|---|---|---|---|")
    for m in MODELS:
        d = summary["repaint"][m]
        W("| %s | %s | %s | %s | %s |" % (SHORT[m], pct(d["part"], d["n"]), pct(d["kind"], d["n"]), pct(d["both"], d["n"]),
                                          "; ".join("%s: %s, %s" % a for a in d["answers"])))

    W("\n### Both right, by part size (big: 5% or more of the machine's pixels in that view)\n")
    W("| model | presentation | big | small |")
    W("|---|---|---|---|")
    for m in MODELS:
        for pres in PRES:
            b = summary["by_size"].get("%s|%s|big" % (m, pres), {"n": 0, "both": 0})
            s = summary["by_size"].get("%s|%s|small" % (m, pres), {"n": 0, "both": 0})
            W("| %s | %s | %s | %s |" % (SHORT[m], PRES_WORDS[pres], pct(b["both"], b["n"]), pct(s["both"], s["n"])))

    W("\n### Both right, by view\n")
    W("| model | presentation | three-quarter | side (orthographic) |")
    W("|---|---|---|---|")
    for m in MODELS:
        for pres in PRES:
            a = summary["by_view"].get("%s|%s|threequarter" % (m, pres), {"n": 0, "both": 0})
            b = summary["by_view"].get("%s|%s|side" % (m, pres), {"n": 0, "both": 0})
            W("| %s | %s | %s | %s |" % (SHORT[m], PRES_WORDS[pres], pct(a["both"], a["n"]), pct(b["both"], b["n"])))

    W("\n### Kind right, by the kind of change (all three models together)\n")
    kinds = ["moved", "turned", "resized", "removed", "mirrored"]
    W("| presentation | " + " | ".join(kinds) + " |")
    W("|---|" + "---|" * len(kinds))
    for pres in PRES:
        cells = []
        for k in kinds:
            n = sum(summary["by_kind"].get("%s|%s|%s" % (m, pres, k), {"n": 0})["n"] for m in MODELS)
            r = sum(summary["by_kind"].get("%s|%s|%s" % (m, pres, k), {"kind": 0})["kind"] for m in MODELS)
            cells.append(pct(r, n))
        W("| %s | %s |" % (PRES_WORDS[pres], " | ".join(cells)))

    W("\n### What the kind was taken for (all three models, pictures only: A, B, C, BP)\n")
    conf = Counter()
    for pres in ("A", "B", "C", "BP"):
        conf.update(summary["confusion"].get(pres, Counter()))
    W("| truth | " + " | ".join(["moved", "turned", "resized", "removed", "repainted", "mirrored", "none"]) + " |")
    W("|---|" + "---|" * 7)
    for k in kinds:
        W("| %s | %s |" % (k, " | ".join(str(conf.get("%s>%s" % (k, h), 0)) for h in ["moved", "turned", "resized", "removed", "repainted", "mirrored", "none"])))

    # filmstrips
    W("\n### Filmstrips: the round that changed\n")
    W("Each cell: right round, out of the strips with a change; then false alarms on the strip with none.\n")
    W("| model | 8 tiles, 96 px | 8 tiles, 128 px | 12 tiles, 96 px | 12 tiles, 128 px | right part (all) | off by one | median s | median prompt tokens |")
    W("|---|---|---|---|---|---|---|---|---|")
    for m in MODELS:
        res = results(m)
        cells, parts, offby, secs, toks, nall = [], 0, 0, [], [], 0
        for n in (8, 12):
            for tile in (96, 128):
                ss = [s for s in strips.values() if s["n"] == n and s["tile"] == tile]
                right = fa = nch = 0
                for s in ss:
                    r = res.get("strip/" + s["id"])
                    if not r:
                        continue
                    a = r.get("answer") or {}
                    secs.append(r.get("total_s"))
                    toks.append(r.get("prompt_eval_count"))
                    rnd = a.get("round")
                    if s["kind"] == "none":
                        fa += bool(a.get("changed")) or (isinstance(rnd, int) and rnd > 0)
                    else:
                        nch += 1
                        nall += 1
                        right += rnd == s["round"]
                        parts += norm(a.get("part")) == norm(s["part"])
                        offby += isinstance(rnd, int) and abs(rnd - s["round"]) == 1
                summary["strips"]["%s|n%d|t%d" % (m, n, tile)] = {"n": nch, "right": right, "false_alarm": fa}
                cells.append("%s, FA %d/1" % (pct(right, nch), fa))
        W("| %s | %s | %s | %s | %s | %s | %s | %.1f | %d |" % (SHORT[m], *cells, pct(parts, nall), pct(offby, nall),
                                                               med(secs) or 0, med(toks) or 0))

    W("\n### Calls and errors\n")
    for m in MODELS:
        W("- %s: %d calls; no answer or unreadable: %s" % (SHORT[m], summary["calls"][m], ", ".join(summary["errors"][m]) or "none"))

    summary["confusion"] = {k: dict(v) for k, v in summary["confusion"].items()}
    with open(os.path.join(SCRATCH, "results", "summary.json"), "w") as f:
        json.dump(summary, f, indent=1)
    with open(os.path.join(SCRATCH, "results", "tables.md"), "w") as f:
        f.write("\n".join(lines) + "\n")
    print("\n".join(lines))


if __name__ == "__main__":
    main()
