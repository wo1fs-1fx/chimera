"""Does a replay measure what the live memory did? This study's new W and G replayed through the same binary
(replay_grid.py --from <ab3> --out <ab3>/replay/third), against their live memories: G's own (the grid on) and W's
measuring memory (.vmc-grid), round by round: the snap's memory round, its breaks (part, since), its back and forth
(parts, back, asked) and its cube regions. W's breaks are compared with its shown memory (grid off), which settles
by the same rules.

    python3 replay_check.py [--third <ab3>]"""
import argparse, glob, json, os

SCRATCH = "/tmp/chimera-vmc"


def rows_of(path):
    out = {}
    for line in open(path):
        if line.strip():
            r = json.loads(line)
            out[r["round"]] = r
    return out


def key_breaks(s):
    return sorted((b["part"], b.get("since"), bool(b.get("near"))) for b in s.get("broken") or [])


def key_bf(s):
    return sorted((tuple(b.get("parts") or []), b.get("back"), b.get("times"), bool(b.get("asked"))) for b in s.get("back_and_forth") or [])


def key_cubes(s):
    return sorted((c.get("cubes"), tuple(c.get("lo") or []), tuple(c.get("hi") or [])) for c in s.get("cubes") or [])


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--third", default=os.path.join(SCRATCH, "ab3"))
    x = a.parse_args()
    same = diff = 0
    for live_p in sorted(glob.glob(os.path.join(x.third, "runs", "excavator-r*-[WG]", "log.jsonl"))):
        name = os.path.basename(os.path.dirname(live_p))
        rp = os.path.join(x.third, "replay", "third", name, "log.jsonl")
        if not os.path.exists(rp):
            print("%s: no replay" % name)
            continue
        live, rep = rows_of(live_p), rows_of(rp)
        arm = name.rsplit("-", 1)[1]
        notes = []
        for r in sorted(rep):
            s = (live.get(r) or {}).get("snap") or {}
            g = s.get("grid_measure") if arm == "W" else s
            t = rep[r]["snap"]
            checks = [("breaks", key_breaks(s), key_breaks(t)), ("back and forth", key_bf(g or {}), key_bf(t)),
                      ("cube regions", key_cubes(g or {}), key_cubes(t))]
            for what, lv, rv in checks:
                if lv == rv:
                    same += 1
                else:
                    diff += 1
                    notes.append("round %d %s: live %s, replay %s" % (r, what, lv, rv))
        print("%s: %s" % (name, "the same in every round" if not notes else "; ".join(notes)))
    print("checks the same: %d; different: %d" % (same, diff))


if __name__ == "__main__":
    main()
