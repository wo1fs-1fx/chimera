"""What followed each back and forth the grid found unasked (a BACK AND FORTH warning): for G, which was shown
it, the line it got with the next request, that request, the reply's ```vmc note and what the next round
measurably did; for A and W, which were never shown it, what the next rounds did all the same.

    python3 backforth.py [--today <folder>] [--arms A,W,G] [--run N]

A warning found after round r is in round r's brief (rounds/r/brief.md), sent with round r+1's request; the
reply to it is round r+1's. "Back again" is another back of the same cubes (overlapping) in rounds r+1 to r+3."""
import argparse, glob, json, os, re, sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
from score import load  # noqa: E402
from score2 import TODAY, grid_rounds, overlap  # noqa: E402


def note_of(rdir):
    replies = sorted(glob.glob(os.path.join(rdir, "reply-*.md")))
    if not replies:
        return ""
    text = open(replies[-1]).read()
    m = re.findall(r"```vmc[ \t]*\n(.*?)```", text, re.S | re.I)
    return m[-1].strip() if m else "(no ```vmc note)"


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--today", default=TODAY)
    a.add_argument("--arms", default="A,W,G")
    a.add_argument("--run", type=int)
    x = a.parse_args()
    for arm in x.arms.split(","):
        for d in sorted(glob.glob(os.path.join(x.today, "runs", "excavator-r*-%s" % arm))):
            name = os.path.basename(d)
            n = int(name.split("-r", 1)[1].split("-", 1)[0])
            if x.run and n != x.run:
                continue
            rows = load(os.path.join(d, "log.jsonl"))
            by = {r["round"]: r for r in rows}
            grows = grid_rounds(rows, arm)
            backs = [(rnd, bf) for rnd, bfs, _ in grows for bf in bfs]
            for rnd, bf in backs:
                if bf.get("asked"):
                    continue
                again = sorted({r2 for r2, b2 in backs if rnd < r2 <= rnd + 3 and overlap(bf, b2)})
                print("== %s round %d: %s went back to round %d's (%d times since round %d; made by %s, other %s); back again in %s" % (
                    name, rnd, "+".join(bf.get("parts") or []), bf["back"], bf["times"], bf["since"], bf.get("made"), bf.get("other"),
                    again or "none of the next 3 rounds"))
                brief = os.path.join(d, "rounds", "%02d" % rnd, "brief.md")
                if os.path.exists(brief):
                    lines = [l for l in open(brief).read().split("\n") if l.startswith("BACK AND FORTH") or l.startswith("BROKEN")]
                    for l in lines:
                        print("   shown: " + l[:400])
                nxt = by.get(rnd + 1)
                if not nxt:
                    print("   (no next round)")
                    continue
                req = nxt.get("request") or {}
                print("   next request (%s): %s" % (req.get("kind"), (req.get("words") or "")[:220].replace("\n", " ")))
                print("   its note: " + note_of(os.path.join(d, "rounds", "%02d" % (rnd + 1))).replace("\n", " / ")[:700])
                s = nxt.get("snap") or {}
                mine = [(c["part"], c["kind"], c["words"][:70], "asked" if c.get("asked") else ("with " + c["with"] if c.get("with") else "not asked"))
                        for c in s.get("changes") or [] if c["part"] in (bf.get("parts") or []) or c["part"] in ("Stick", "Boom", "Stick_Ram", "Boom_Ram")]
                print("   its changes there: %s" % (mine or "none"))
                before = [p["key"] for p in ((by.get(rnd) or {}).get("final") or {}).get("problems") or []]
                after = [p["key"] for p in (nxt.get("final") or {}).get("problems") or []]
                print("   check.py before: %s; after: %s" % (before, after))


if __name__ == "__main__":
    main()
