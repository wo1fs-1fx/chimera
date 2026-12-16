"""Asks each model again five tasks it has answered (the B presentation of the first five pairs in the
run's order) and says whether the answers came back the same: temperature 0 should make the study's
numbers reproducible. Answers go to results/<model>.repeat.jsonl; the 700-call cap counts them.

    python3 repeat.py [--n 5]
"""
import argparse, json, os, sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import ask  # noqa: E402


def count_all():
    n = 0
    d = os.path.join(ask.SCRATCH, "results")
    for f in os.listdir(d):
        if f.endswith(".jsonl") and f != "waits.jsonl":
            n += sum(1 for _ in open(os.path.join(d, f)))
    return n


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--n", type=int, default=5)
    a = ap.parse_args()
    plan = json.load(open(os.path.join(ask.SCRATCH, "run.json")))
    tasks = [t for t in plan["tasks"] if t["type"] == "pair" and t["pres"] == "B"][:a.n]
    # ask.run writes to results/<model>.jsonl; point it at the repeat file for this run
    for m in ask.MODELS:
        if count_all() + len(tasks) > ask.MAX_CALLS:
            print("not enough calls left under the cap for", m)
            break
        first = ask.read_results(m)
        orig = ask.results_path
        ask.results_path = lambda model, _o=orig: _o(model).replace(".jsonl", ".repeat.jsonl")
        try:
            plan_tasks = {"tasks": tasks}
            with open(os.path.join(ask.SCRATCH, "run.repeat.json"), "w") as f:
                json.dump(plan_tasks, f)
            run_json = os.path.join(ask.SCRATCH, "run.json")
            # ask.run reads run.json; give it the repeat list through a temporary swap
            os.rename(run_json, run_json + ".main")
            os.rename(os.path.join(ask.SCRATCH, "run.repeat.json"), run_json)
            try:
                ask.run(m, len(tasks))
            finally:
                os.rename(run_json, os.path.join(ask.SCRATCH, "run.repeat.json"))
                os.rename(run_json + ".main", run_json)
            again = ask.read_results(m)
        finally:
            ask.results_path = orig
        ask.unload(m)
        same = sum(1 for t in tasks if (first.get(t["task"]) or {}).get("answer") == (again.get(t["task"]) or {}).get("answer"))
        print("%s: %d of %d answers the same as the first time" % (m, same, len(tasks)))


if __name__ == "__main__":
    main()
