"""The 12-round test again (docs/vmc-tasks/ab-rerun.md, Dec 15 2026, afternoon): the excavator's runs 1 to 5,
each from last night's shared first build of that run (copied in, so the arms start where last night's did),
arms A, W and G of a run one after another (A, W, G, then the next run), so that stopping early leaves the arms
even. A run that has started is always finished; no new run starts once the model time so far passes
--model-hours, or once a whole run wouldn't end before --stop (by the longest run so far, plus a quarter).

    VMC_AB_DIR=<folder> VMC_AB_CHIMERA=<chimera with the cube grid> \\
        python3 rerun.py --from <last night's folder> --runs 5 --stop 17:30 [--arms A,W,G] [--model-hours 3]

Each run is its own process (ab.py run), so one that fails doesn't stop the rest; a run started again picks up
where it stopped. At the end: the tables (score2.py, or --score's script) and the model let go (ab.py unload).

The third time (docs/vmc-tasks/ab-rerun-2.md, Dec 15 2026, evening): arms W and G only, after the four fixes,

    VMC_AB_DIR=<ab3> VMC_AB_CHIMERA=<chimera-fix2> python3 rerun.py --arms W,G --model-hours 2 --stop 19:10 --score score3.py

and every file of a reused first build is checked byte for byte (done.json but for its rewritten paths)."""
import argparse, datetime, glob, hashlib, json, os, shutil, subprocess, sys, time

HERE = os.path.dirname(os.path.abspath(__file__))
SCRATCH = os.environ.get("VMC_AB_DIR", "/tmp/chimera-vmc/ab2")
MACHINE = "excavator"


def say(line):
    line = "%s %s" % (time.strftime("%H:%M:%S"), line)
    print(line, flush=True)
    with open(os.path.join(SCRATCH, "logs", "rerun.log"), "a") as f:
        f.write(line + "\n")


def sha(path):
    return hashlib.sha256(open(path, "rb").read()).hexdigest()


def reuse_round0(src_runs, n):
    """Last night's first build of run n, copied into this study's runs/ with its paths made this copy's."""
    name = "%s-r%d" % (MACHINE, n)
    dst = os.path.join(SCRATCH, "runs", name, "round0")
    if os.path.exists(os.path.join(dst, "done.json")):
        return True
    src = os.path.join(src_runs, name, "round0")
    if not os.path.exists(os.path.join(src, "done.json")):
        say("%s: last night has no first build in %s" % (name, src))
        return False
    shutil.copytree(src, dst + ".tmp", dirs_exist_ok=True)
    # Every file byte for byte (done.json is rewritten below, so it's compared as JSON but for its paths).
    for base, _, files in os.walk(src):
        for fn in files:
            rel = os.path.relpath(os.path.join(base, fn), src)
            if rel != "done.json" and sha(os.path.join(src, rel)) != sha(os.path.join(dst + ".tmp", rel)):
                raise SystemExit("%s: the copy of %s differs" % (name, rel))
    d = json.load(open(os.path.join(dst + ".tmp", "done.json")))
    orig = json.load(open(os.path.join(src, "done.json")))
    if {k: v for k, v in d.items() if k not in ("build", "info")} != {k: v for k, v in orig.items() if k not in ("build", "info")}:
        raise SystemExit("%s: the copy of done.json differs" % name)
    for k in ("build", "info"):
        old = d[k]
        d[k] = os.path.join(dst, os.path.relpath(old, src))
        if sha(old) != sha(os.path.join(dst + ".tmp", os.path.relpath(old, src))):
            raise SystemExit("%s: the copy of %s differs" % (name, old))
    d["reused_from"] = src
    with open(os.path.join(dst + ".tmp", "done.json"), "w") as f:
        json.dump(d, f, indent=1)
    os.replace(dst + ".tmp", dst)
    say("%s: last night's first build reused (score %s, %d problems)" % (name, d["final"].get("score"), len(d["final"].get("problems") or [])))
    return True


def model_seconds():
    """Model time so far in this study: every call's total_duration in every run's log."""
    total = 0.0
    for path in glob.glob(os.path.join(SCRATCH, "runs", "*-r*-*", "log.jsonl")):
        by = {}
        for line in open(path):
            if line.strip():
                r = json.loads(line)
                by[r["round"]] = r
        for r in by.values():
            if r["round"] == 0:
                continue  # the shared first build, made last night
            for c in (r.get("calls") or []) + ((r.get("compaction") or {}).get("calls") or []):
                total += (c.get("total_duration") or 0) / 1e9
    return total


def deadline(stop):
    h, m = map(int, stop.split(":"))
    t = datetime.datetime.now().replace(hour=h, minute=m, second=0, microsecond=0)
    if t < datetime.datetime.now() - datetime.timedelta(hours=12):
        t += datetime.timedelta(days=1)
    return t


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--from", dest="src", default="/tmp/chimera-vmc/ab",
                   help="last night's study folder (its runs/<machine>-r<n>/round0 are reused)")
    a.add_argument("--runs", type=int, default=5)
    a.add_argument("--first", type=int, default=1)
    a.add_argument("--arms", default="A,W,G")
    a.add_argument("--stop", default="17:30", help="no run starts that wouldn't end by then (HH:MM, today)")
    a.add_argument("--model-hours", type=float, default=3.0)
    a.add_argument("--score", default="score2.py", help="the script that writes the tables at the end (score3.py for the third time)")
    x = a.parse_args()
    os.makedirs(os.path.join(SCRATCH, "logs"), exist_ok=True)
    arms = x.arms.split(",")
    stop = deadline(x.stop)
    longest = 0.0
    say("rerun: runs %d to %d, arms %s, stop starting runs that wouldn't end by %s or after %.1f h of model time" % (
        x.first, x.runs, " ".join(arms), stop.strftime("%H:%M"), x.model_hours))
    for n in range(x.first, x.runs + 1):
        name = "%s-r%d" % (MACHINE, n)
        todo = [arm for arm in arms if not os.path.exists(os.path.join(SCRATCH, "runs", "%s-%s" % (name, arm), "done.json"))]
        if not todo:
            continue
        ms = model_seconds()
        if ms >= x.model_hours * 3600:
            say("stop: %.0f min of model time so far, past %.1f h" % (ms / 60, x.model_hours))
            break
        expect = max(longest * 1.25, 20 * 60) if longest else 45 * 60
        if datetime.datetime.now() + datetime.timedelta(seconds=expect) > stop:
            say("stop: run %d would take about %.0f min (the longest so far, plus a quarter) and end past %s" % (n, expect / 60, stop.strftime("%H:%M")))
            break
        if not reuse_round0(os.path.join(x.src, "runs"), n):
            continue
        t_run = time.time()
        for arm in todo:
            say("%s arm %s" % (name, arm))
            t0 = time.time()
            p = subprocess.run([sys.executable, os.path.join(HERE, "ab.py"), "run", "--machine", MACHINE, "--run", str(n), "--arm", arm],
                               stdout=open(os.path.join(SCRATCH, "logs", "%s-%s.out" % (name, arm)), "a"), stderr=subprocess.STDOUT)
            say("%s arm %s: exit %d in %.0f s (model time so far %.0f min)" % (name, arm, p.returncode, time.time() - t0, model_seconds() / 60))
        longest = max(longest, time.time() - t_run)
    else:
        say("all runs done")
    p = subprocess.run([sys.executable, os.path.join(HERE, x.score), "--json", os.path.join(SCRATCH, "results.json"),
                        "--md", os.path.join(SCRATCH, "tables.md")],
                       stdout=open(os.path.join(SCRATCH, "logs", os.path.splitext(x.score)[0] + ".out"), "w"), stderr=subprocess.STDOUT)
    say("%s: exit %d" % (x.score, p.returncode))
    p = subprocess.run([sys.executable, os.path.join(HERE, "ab.py"), "unload"], capture_output=True, text=True)
    say("unload: " + (p.stdout + p.stderr).strip().replace("\n", " | "))


if __name__ == "__main__":
    main()
