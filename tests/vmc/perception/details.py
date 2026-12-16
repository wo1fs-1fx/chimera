"""Per-pair detail for reading the study's results: for each pair, what each model said in each
presentation (+ both right, p part only, k kind only, . neither, F a false alarm, - not asked), and how
the picture-only presentations did against the size of the change in pixels. Also the reproducibility
check's answers (results/<model>.repeat.jsonl) against the first ones.

    python3 details.py
"""
import json, os, sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
from score import MODELS, SCRATCH, SHORT, judge, norm, results  # noqa: E402

PRES = ["A", "B", "C", "D", "E", "BP"]


def mark(p, r):
    if r is None:
        return "-"
    j = judge(p, r.get("answer"))
    if not j.get("ok"):
        return "?"
    if p["kind"] == "none":
        return "F" if j["changed"] else "+"
    if j["part_right"] and j["kind_right"]:
        return "+"
    if j["part_right"]:
        return "p"
    if j["kind_right"]:
        return "k"
    return "."


def main():
    man = json.load(open(os.path.join(SCRATCH, "manifest.json")))
    run = json.load(open(os.path.join(SCRATCH, "run.json")))
    pairs = {p["id"]: p for p in man["pairs"]}
    res = {m: results(m) for m in MODELS}
    print("%-34s %-16s %-9s %6s  " % ("pair", "part", "kind", "px") + "  ".join("%-6s" % SHORT[m][:6] for m in MODELS))
    print("%-34s %-16s %-9s %6s  " % ("", "", "", "") + "  ".join("ABCDEP" for m in MODELS))
    rows = sorted((pairs[i] for i in run["run_pairs"]), key=lambda p: (p["kind"], -p["clay_changed_px"]))
    for p in rows:
        cells = []
        for m in MODELS:
            cells.append("".join(mark(p, res[m].get("%s/%s" % (p["id"], pres))) for pres in PRES))
        print("%-34s %-16s %-9s %6d  " % (p["id"], p["part"], p["kind"], p["clay_changed_px"]) + "  ".join(cells))
    # by size of the change in pixels, picture-only presentations pooled over models
    print("\nboth right by how many clay pixels changed (A, B, C, BP; all models):")
    bands = [(0, 1000), (1000, 3000), (3000, 10000), (10000, 10 ** 7)]
    for lo, hi in bands:
        ps = [p for p in rows if p["kind"] not in ("none", "repainted") and lo <= p["clay_changed_px"] < hi]
        for pres in ("A", "B", "C", "BP"):
            n = right = 0
            for p in ps:
                for m in MODELS:
                    r = res[m].get("%s/%s" % (p["id"], pres))
                    if r is None:
                        continue
                    n += 1
                    j = judge(p, r.get("answer"))
                    right += bool(j.get("part_right") and j.get("kind_right"))
            print("  %6d-%-8d %-3s %3d/%-3d" % (lo, hi, pres, right, n), end="")
        print("   (%d pairs)" % len(ps))
    # what the models answered on unchanged pairs
    print("\nunchanged pairs: what was said")
    for p in rows:
        if p["kind"] != "none":
            continue
        for m in MODELS:
            said = []
            for pres in PRES:
                r = res[m].get("%s/%s" % (p["id"], pres))
                a = (r or {}).get("answer") or {}
                said.append("%s:%s/%s" % (pres, a.get("part"), a.get("how")))
            print("  %-34s %-10s %s" % (p["id"], SHORT[m], "  ".join(said)))
    # reproducibility
    print("\nreproducibility (asked again):")
    for m in MODELS:
        path = os.path.join(SCRATCH, "results", m.replace(":", "_") + ".repeat.jsonl")
        if not os.path.exists(path):
            continue
        again = [json.loads(l) for l in open(path)]
        first = res[m]
        same = sum(1 for r in again if (first.get(r["task"]) or {}).get("answer") == r.get("answer"))
        print("  %s: %d of %d the same" % (SHORT[m], same, len(again)))
        for r in again:
            print("    %-40s first %s   again %s" % (r["task"], json.dumps((first.get(r["task"]) or {}).get("answer")), json.dumps(r.get("answer"))))


if __name__ == "__main__":
    main()
