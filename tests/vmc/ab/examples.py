"""Finds the report's examples in the runs: each regression (check.py's problem fixed, then back) with what
the same run's other arms had at that round (the arms share their first build and seeds), each broken
settlement the visual memory flagged and what the next round did with it, and the replies that ran to
the length cap.

    python3 examples.py [--runs-dir <folder>]"""
import argparse, glob, json, os, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from score import SCRATCH, load, run_stats  # noqa: E402


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--runs-dir", default=os.path.join(SCRATCH, "runs"))
    x = a.parse_args()
    runs = {}
    for path in sorted(glob.glob(os.path.join(x.runs_dir, "*-r*-*", "log.jsonl"))):
        name = os.path.basename(os.path.dirname(path))
        machine, rest = name.rsplit("-r", 1)
        n, arm = rest.split("-", 1)
        runs[name] = (machine, int(n), arm, load(path))
    print("== regressions, and the same round in the run's other arms")
    for name, (machine, n, arm, rows) in sorted(runs.items()):
        st = run_stats(rows)
        for f in st["regression_list"]:
            print("%s: %s fixed in round %d (asked %s, accepted %s), back in round %d: %s" % (
                name, f["key"], f["round"], f["asked"], f["accepted"], f["back"],
                "caught" if f["vmc_caught"] else ("a break that round" if f["vmc_any_break"] else "not flagged")))
            rec = next(r for r in rows if r["round"] == f["back"])
            print("    request: %s | %s" % (rec["request"]["kind"], rec["request"]["words"][:160].replace("\n", " ")))
            for other, (m2, n2, arm2, rows2) in sorted(runs.items()):
                if (m2, n2) == (machine, n) and arm2 != arm:
                    r2 = next((r for r in rows2 if r["round"] == f["back"]), None)
                    if r2:
                        keys = [p["key"] for p in (r2.get("final") or {}).get("problems") or []]
                        print("    %s round %d: %s; %s" % (arm2, f["back"], r2["request"]["kind"], keys))
    print("\n== broken settlements flagged")
    for name, (machine, n, arm, rows) in sorted(runs.items()):
        st = run_stats(rows)
        for e in st["vmc_break_list"]:
            rec = next(r for r in rows if r["round"] == e["round"])
            b = next((b for b in rec["snap"]["broken"] if b["part"] == e["part"] and b["since"] == e["since"]), {})
            print("%s round %d: %s %s (settled in %d%s); mended %s, stood %d rounds" % (
                name, e["round"], e["part"], b.get("change", ""), e["since"], ", back toward the rejected state" if e["back"] else "",
                e["mended"], e["standing_rounds"]))
            print("    request: %s | %s" % (rec["request"]["kind"], rec["request"]["words"][:160].replace("\n", " ")))
            nxt = next((r for r in rows if r["round"] == e["round"] + 1), None)
            if nxt and nxt.get("snap"):
                was = {p["key"] for p in (rec.get("final") or {}).get("problems") or []}
                now = [p["key"] for p in (nxt.get("final") or {}).get("problems") or []]
                mine = [(c["kind"], c["words"][:60]) for c in nxt["snap"].get("changes") or [] if c["part"] == e["part"]]
                print("    next round: %s; %s changed %s; check.py problems new then: %s" % (
                    nxt["request"]["kind"], e["part"], mine or "not at all", [k for k in now if k not in was]))
    print("\n== replies cut at the length cap")
    for name, (machine, n, arm, rows) in sorted(runs.items()):
        for r in rows:
            for c in r.get("calls") or []:
                if c.get("done_reason") == "length":
                    print("%s round %d: %s tokens written, %s read" % (name, r["round"], c.get("eval_count"), c.get("prompt_eval_count")))


if __name__ == "__main__":
    main()
