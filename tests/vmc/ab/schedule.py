"""Runs the A/B's runs in turn until a set time: for run 1, 2, ... and each machine, the first build, then
every arm on it, the arms' order turned by one each time (so no arm always goes first or last in the
night). A run that has started is always finished; none starts after --stop. Each run is its own process
(ab.py), so one that fails doesn't stop the rest; a run started again picks up where it stopped.

    python3 schedule.py --runs 8 --stop 07:30 [--arms A,B,B2,C] [--machines excavator,wheel-loader]"""
import argparse, datetime, os, subprocess, sys, time

HERE = os.path.dirname(os.path.abspath(__file__))
SCRATCH = os.environ.get("VMC_AB_DIR", "/tmp/chimera-vmc/ab")


def past(stop):
    h, m = map(int, stop.split(":"))
    now = datetime.datetime.now()
    return (now.hour, now.minute) >= (h, m) and now.hour < 12


def say(line):
    line = "%s %s" % (time.strftime("%H:%M:%S"), line)
    print(line, flush=True)
    with open(os.path.join(SCRATCH, "logs", "schedule.log"), "a") as f:
        f.write(line + "\n")


def main():
    a = argparse.ArgumentParser()
    a.add_argument("--runs", type=int, default=8)
    a.add_argument("--first", type=int, default=1)
    a.add_argument("--stop", default="07:30")
    a.add_argument("--arms", default="A,B,B2,C")
    a.add_argument("--machines", default="excavator,wheel-loader")
    x = a.parse_args()
    arms, machines = x.arms.split(","), x.machines.split(",")
    g = 0
    for n in range(x.first, x.runs + 1):
        for machine in machines:
            order = arms[g % len(arms):] + arms[:g % len(arms)]
            g += 1
            if past(x.stop):
                say("stop: it's past %s" % x.stop)
                return
            name = "%s-r%d" % (machine, n)
            if not os.path.exists(os.path.join(SCRATCH, "runs", name, "round0", "done.json")):
                say("%s: the first build" % name)
                p = subprocess.run([sys.executable, os.path.join(HERE, "ab.py"), "round0", "--machine", machine, "--run", str(n)],
                                   stdout=open(os.path.join(SCRATCH, "logs", name + "-round0.out"), "a"), stderr=subprocess.STDOUT)
                if p.returncode != 0:
                    say("%s: the first build failed (exit %d); skipping this run" % (name, p.returncode))
                    continue
            for arm in order:
                if os.path.exists(os.path.join(SCRATCH, "runs", "%s-%s" % (name, arm), "done.json")):
                    continue
                if past(x.stop):
                    say("stop: it's past %s" % x.stop)
                    return
                say("%s arm %s" % (name, arm))
                t0 = time.time()
                p = subprocess.run([sys.executable, os.path.join(HERE, "ab.py"), "run", "--machine", machine, "--run", str(n), "--arm", arm],
                                   stdout=open(os.path.join(SCRATCH, "logs", "%s-%s.out" % (name, arm)), "a"), stderr=subprocess.STDOUT)
                say("%s arm %s: exit %d in %.0f s" % (name, arm, p.returncode, time.time() - t0))
    say("all runs done")


if __name__ == "__main__":
    main()
