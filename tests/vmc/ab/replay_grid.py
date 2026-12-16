"""Last night's runs measured by the cube grid (no model calls): each run's kept states (round 0's shared first
build, then every round's final build that rendered) snapped into a fresh visual memory with the grid on, with
that round's asked words and parts, as the grid's builder replayed excavator run 5 arm B. Last night's binary
had no grid, so this is how their back and forth is counted with today's (score2.py reads it).

    VMC_AB_CHIMERA=<chimera with the grid> python3 replay_grid.py [--from <last night's folder>] [--out <folder>]
        [--arms A,B,B2] [--runs 1-5]

Writes <out>/<run>/log.jsonl ({"round", "snap": the snap's JSON, as ab.py logs it}) and keeps the memory in
<out>/<run>/project/.vmc."""
import argparse, json, os, shutil, subprocess, time

HERE = os.path.dirname(os.path.abspath(__file__))
SCRATCH = os.environ.get("VMC_AB_DIR", "/tmp/chimera-vmc/ab2")
CHIMERA = os.environ.get("VMC_AB_CHIMERA", os.path.join(SCRATCH, "bin", "chimera-grid"))
BLENDER = os.environ.get("BLENDER", "/Applications/Blender 3.app/Contents/MacOS/Blender")
SNAP_KEYS = ("round", "fresh", "broken", "settled", "unsettled", "changes", "claims", "rejected", "best", "base", "notes", "open",
             "cubes_compared", "cubes", "back_and_forth")


def vmc(args):
    p = subprocess.run([CHIMERA, "vmc"] + args, capture_output=True, text=True, timeout=600)
    return p.returncode, p.stdout, p.stderr


def replay(src_runs, out, machine, n, arm):
    name = "%s-r%d-%s" % (machine, n, arm)
    src = os.path.join(src_runs, name)
    dst = os.path.join(out, name)
    if os.path.exists(os.path.join(dst, "done.json")):
        return "kept"
    shutil.rmtree(dst, ignore_errors=True)
    proj = os.path.join(dst, "project")
    os.makedirs(proj)
    kit = os.path.join(os.path.dirname(src_runs), "kit", "kit.py")
    shutil.copy(os.path.join(HERE, "machine.py"), proj)
    shutil.copy(kit, proj)
    r0 = json.load(open(os.path.join(src_runs, "%s-r%d" % (machine, n), "round0", "done.json")))
    shutil.copy(r0["build"], os.path.join(proj, "build.py"))
    code, so, se = vmc(["init", proj, "--subject", "machine.py", "--kind", "script", "--view", "blender-front", "--view", "three-quarter",
                        "--main", "blender-front", "--blender", BLENDER, "--json"])
    if code != 0:
        raise SystemExit("%s: init failed: %s" % (name, se))
    rows = {}
    for line in open(os.path.join(src, "log.jsonl")):
        if line.strip():
            d = json.loads(line)
            rows[d["round"]] = d
    with open(os.path.join(dst, "log.jsonl"), "w") as log:
        for r in sorted(rows):
            if r == 0:
                continue
            rec = rows[r]
            f = rec.get("final") or {}
            if not f.get("ok"):
                continue
            shutil.copy(os.path.join(src, "rounds", "%02d" % r, f["tag"] + ".py"), os.path.join(proj, "build.py"))
            req = rec.get("request") or {}
            args = ["snap", proj, "--asked", req.get("words") or "", "--json"]
            if req.get("parts"):
                args += ["--asked-parts", ",".join(req["parts"])]
            code, so, se = vmc(args)
            res = {"exit": code}
            try:
                d = json.loads(so)
                res.update({k: d.get(k) for k in SNAP_KEYS})
                res["asked"] = d.get("asked")
            except ValueError:
                res["error"] = (se or "no JSON").strip()[:500]
            log.write(json.dumps({"round": r, "final": f, "request": req, "snap": res}) + "\n")
    with open(os.path.join(dst, "done.json"), "w") as f:
        json.dump({"at": time.strftime("%Y-%m-%d %H:%M:%S"), "from": src}, f)
    return "done"


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--from", dest="src", default="/tmp/chimera-vmc/ab")
    a.add_argument("--out", default=os.path.join(SCRATCH, "replay"))
    a.add_argument("--machine", default="excavator")
    a.add_argument("--arms", default="A,B,B2")
    a.add_argument("--runs", default="1-5")
    x = a.parse_args()
    lo, hi = map(int, x.runs.split("-"))
    for n in range(lo, hi + 1):
        for arm in x.arms.split(","):
            t0 = time.time()
            what = replay(os.path.join(x.src, "runs"), x.out, x.machine, n, arm)
            print("%s %s-r%d-%s: %s in %.0f s" % (time.strftime("%H:%M:%S"), x.machine, n, arm, what, time.time() - t0), flush=True)


if __name__ == "__main__":
    main()
