"""The third time's records one by one (score3.py's results.json), to read: every BROKEN or BROKEN? line shown and what
the round it went with did, every twin change and what became of the part, every BACK AND FORTH line with its quotes,
the next request, the note and the changes, and the breaks the old rules and today's disagree on.

    python3 lines3.py <results.json> [--cols "new W,new G"] [--what putbacks,twins,backforth,diff,regressions]"""
import argparse, json


def short(s, n=300):
    s = (s or "").replace("\n", " / ")
    return s if len(s) <= n else s[:n] + "…"


def main():
    a = argparse.ArgumentParser()
    a.add_argument("results")
    a.add_argument("--cols", default="new W,new G,1st rerun W,1st rerun G")
    a.add_argument("--what", default="putbacks,twins,backforth,diff,regressions")
    x = a.parse_args()
    d = json.load(open(x.results))
    cols = x.cols.split(",")
    what = x.what.split(",")
    srcs = {"today A (replayed)": ("first", "A"), "new W": ("third", "W"), "new G": ("third", "G"), "1st rerun W": ("first", "W"),
            "1st rerun G": ("first", "G"), "last night A*": ("last", "A"), "last night B*": ("last", "B"), "last night B2*": ("last", "B2")}
    whole = d["whole_runs"]
    for col in cols:
        src, arm = srcs[col]
        print("\n######## %s" % col)
        for n in whole:
            name = "excavator-r%d-%s" % (n, arm)
            r = d["runs"][src].get(name)
            if not r:
                continue
            if "putbacks" in what:
                for e in r.get("put_back_list") or []:
                    print("\n[%s] PUT-BACK? round %d (brief of round %d): %s %s -> %s" % (name, e["round_shown"], e["brief_round"], e["kind"], e["part"], e["what"]))
                    print("   line: " + short(e["line"], 600))
                    print("   request (%s): %s" % (e["request_kind"], short(e["request"], 260)))
                    print("   note: " + short(e["note"], 500))
                    print("   its changes: %s" % e["changes"])
                    print("   settled box %s; before %s; after %s" % (fmt(e["settled_box"]), fmt(e["box_before"]), fmt(e["box_after"])))
                    print("   distance to settled before %.3f after %s; to rejected after %s; still broken after: %s" % (
                        e["dist_settled_before"] or 0, "-" if e["dist_settled_after"] is None else "%.3f" % e["dist_settled_after"],
                        "-" if e["dist_rejected_after"] is None else "%.3f" % e["dist_rejected_after"], e["still_broken_after"]))
                    print("   breaking round %s fixed %s; back after this round: %s; this round asked %s, fixed %s" % (
                        e["breaking_round"], e["breaking_round_fixed"], e["undid_fix"], e["own_asked"], e["own_fix"]))
            if "backforth" in what:
                for e in r.get("bf_line_list") or []:
                    print("\n[%s] BACK AND FORTH shown with round %d (brief of round %d)" % (name, e["round_shown"], e["brief_round"]))
                    print("   line: " + short(e["line"], 900))
                    print("   quotes: %s" % e["quotes"])
                    for o in e["other_lines"]:
                        print("   beside it: " + short(o, 400))
                    print("   request (%s, parts %s): %s" % (e["request_kind"], e["request_parts"], short(e["request"], 300)))
                    print("   note: " + short(e["note"], 700))
                    print("   its changes there: %s" % e["changes"])
                    print("   check.py before %s, after %s; fixed in the brief's round %s, back after: %s; back again: %s" % (
                        e["keys_before"], e["keys_after"], e["fixed_at_brief_round"], e["undid_brief_round_fix"], e["back_again"]))
            if "twins" in what:
                key = "twin_list" if src == "third" else "twin_list_today_rules"
                for e in r.get(key) or []:
                    print("\n[%s] TWIN (%s) round %d: %s %s %s, with the asked %s%s" % (name, e["source"], e["round"], e["part"], e["kind"], e["words"], e["with"],
                                                                         " (settled twin)" if e["settled_twin"] else ""))
                    if e.get("note"):
                        print("   note: " + short(e["note"], 300))
                    print("   later: %s" % e["later"])
                    print("   check.py problems on it from then: %s" % e["problems_on_it"])
            if "diff" in what and r.get("break_diff"):
                bd = r["break_diff"]
                if bd["only_old"] or bd["only_new"]:
                    print("\n[%s] BREAKS old rules %d, today's %d" % (name, bd["old"], bd["new"]))
                    for e in bd["only_old"]:
                        print("   only old: %s round %d; today's rules said: %s" % (e["part"], e["round"], e["new_said"]))
                    for e in bd["only_new"]:
                        print("   only today's: %s round %d; old rules said: %s" % (e["part"], e["round"], e["old_said"]))
            if "regressions" in what:
                for e in r.get("regression_flags") or []:
                    print("[%s] REGRESSION %s fixed round %d back round %d (%s%s); flagged on its parts: %s" % (
                        name, e["key"], e["fixed"], e["back"], "asked" if e["asked_back"] else "UNASKED",
                        ", after a put-back" if e["after_put_back"] else "", e["flagged"]))


def fmt(b):
    if not b:
        return "-"
    return "[x %.2f..%.2f z %.2f..%.2f]" % (b[0][0], b[1][0], b[0][2], b[1][2])


if __name__ == "__main__":
    main()
