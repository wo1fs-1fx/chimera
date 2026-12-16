"""Asks the Studio's Ollama about the study's pairs and filmstrips (manifest.json from make_study.py),
one model at a time, checking first that nobody else is using Ollama.

    python3 ask.py plan                      # pick the run set within the budget, write run.json
    python3 ask.py run --model M [--limit N] # ask M the tasks it hasn't answered (results/<M>.jsonl)
    python3 ask.py unload --model M          # let M go (keep_alive 0), unless someone else is using it
    python3 ask.py status

Every request: /api/chat, think false, temperature 0, num_ctx 8192, a JSON schema as the format, the
pictures as PNG. Before every batch of 20 calls: Ollama's /api/ps (a model kept more than 4 minutes
from now was just used by someone: our own calls keep it 3 minutes) and the real Chimera's chat list
and lending (GET only); if anything is in use it waits, checking every 2 minutes, and logs the wait.
Stops at 700 calls or 9,000 s of model time in all.
"""
import argparse, base64, datetime, json, os, random, sys, time, urllib.request

# Where renders, pictures and answers go; VMC_PERCEPTION_DIR moves them.
SCRATCH = os.environ.get("VMC_PERCEPTION_DIR", "/tmp/chimera-vmc/perception")
OLLAMA = "http://127.0.0.1:11434"
APP = "http://127.0.0.1:7470"
MODELS = ["qwen3.8:27b", "gemma4:12b-it-q4_K_M", "qwen4-uncensored:q8"]
MAX_CALLS, MAX_SECONDS = 700, 9000
KEEP = "3m"
BATCH = 20

# The run set when the budget can't take every pair: per kind, the first this many in the manifest's
# order (which spreads machines and views), so every model and presentation gets the same pairs.
QUOTA = {"moved": 6, "turned": 5, "resized": 6, "removed": 6, "mirrored": 4, "none": 6, "repainted": 5}

KINDS = ["moved", "turned", "resized", "removed", "repainted", "mirrored", "none"]
PAIR_SCHEMA = {"type": "object", "properties": {
    "changed": {"type": "boolean"}, "part": {"type": "string"},
    "how": {"type": "string", "enum": KINDS}}, "required": ["changed", "part", "how"]}
STRIP_SCHEMA = {"type": "object", "properties": {
    "changed": {"type": "boolean"}, "round": {"type": "integer"}, "part": {"type": "string"},
    "how": {"type": "string", "enum": ["removed", "turned", "none"]}}, "required": ["changed", "round", "part", "how"]}

GREY = "both clay renders where every part is the same grey"
PICTURES = {
    "A": "Picture 1 is BEFORE and picture 2 is AFTER, %s." % GREY,
    "B": "The picture shows BEFORE on the left and AFTER on the right, %s." % GREY,
    "C": "The picture shows BEFORE on the left and AFTER on the right, %s. Chimera compared their pixels and drew a red box on AFTER around each area that changed; no red box means no pixel changed." % GREY,
    "BP": "The picture shows BEFORE on the left and AFTER on the right. Each part has its own colour, named in the legend under the pictures; a part not in the legend is grey.",
}
ANSWER = ('Which part changed, and how? If nothing changed, answer changed false, part "none" and how "none".\n'
          'Answer in JSON: {"changed": true or false, "part": "<a part name from the list, or none>", '
          '"how": "moved", "turned", "resized", "removed", "repainted", "mirrored" or "none"}.')


def pair_prompt(p, pres):
    names = ", ".join(p["names"])
    kinds = ("Either exactly one part changed, or nothing changed at all. A changed part was moved, turned, "
             "resized, removed, repainted, or mirrored front to back.")
    if pres == "E":
        return ("Chimera measured a %s before and after one round of work (the pictures aren't shown here). "
                "%s\nChimera measured: %s\nThe machine's parts are: %s.\n%s" % (p["title"], kinds, p["line"], names, ANSWER))
    pic = PICTURES["C" if pres == "D" else pres]
    text = "%s They show a %s from the same camera, BEFORE and AFTER one round of work. %s" % (pic, p["title"], kinds)
    if pres == "D":
        text += "\nChimera also measured the parts: %s" % p["line"]
    return "%s\nThe machine's parts are: %s.\n%s" % (text, names, ANSWER)


def strip_prompt(s, title):
    return ("The picture is a filmstrip of a %s: the same view after each round of work, in order, labelled R1 to R%d "
            "under each picture. In one round a part was removed or turned, and it stayed that way in every later round; "
            "or nothing changed in any round.\nThe machine's parts are: %s.\n"
            "In which round did the machine first look different from the round before it?\n"
            'Answer in JSON: {"changed": true or false, "round": <the round number, or 0 if nothing changed>, '
            '"part": "<a part name from the list, or none>", "how": "removed", "turned" or "none"}.'
            % (title, s["n"], ", ".join(s["names"])))


def pair_images(p, pres):
    d = p["dir"]
    return {"A": ["A1.png", "A2.png"], "B": ["B.png"], "C": ["C.png"], "D": ["C.png"], "E": [], "BP": ["BP.png"]}[pres], d


def get(url, timeout=10):
    with urllib.request.urlopen(url, timeout=timeout) as r:
        return json.load(r)


def post(url, body, timeout=900):
    req = urllib.request.Request(url, data=json.dumps(body).encode(), headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.load(r)


def when(s):
    # Ollama gives nanoseconds and a zone: 2026-12-14T23:52:01.123456789-06:00
    s = s.strip().replace("Z", "+00:00")
    if "." in s:
        head, rest = s.split(".", 1)
        n = 0
        while n < len(rest) and rest[n].isdigit():
            n += 1
        s = head + "." + rest[:n][:6].ljust(6, "0") + rest[n:]
    t = datetime.datetime.fromisoformat(s)
    return t if t.tzinfo else t.replace(tzinfo=datetime.timezone.utc)


def busy(mine):
    """Why Ollama can't be used now, or [] when it can. mine: the model this run keeps loaded."""
    why = []
    now = datetime.datetime.now(datetime.timezone.utc)
    try:
        for m in get(OLLAMA + "/api/ps").get("models", []):
            left = (when(m["expires_at"]) - now).total_seconds()
            if left > 240:
                why.append("%s loaded and kept %.0f s more (someone just used it)" % (m["name"], left))
            elif m["name"] != mine:
                pass  # loaded by someone a while ago and about to go: not in use now
    except Exception as e:
        why.append("Ollama didn't answer /api/ps: %s" % e)
    try:
        for s in get(APP + "/api/sessions", timeout=15):
            if s.get("pending"):
                age = (now - when(s["updated"])).total_seconds()
                if age < 7200:
                    why.append("chat %s has a reply being written (updated %.0f s ago)" % (s["id"], age))
    except Exception as e:
        why.append("Chimera's chat list didn't answer: %s" % e)
    try:
        st = get(APP + "/api/state", timeout=15)
        running = (st.get("lending") or {}).get("running") or []
        if running:
            why.append("Chimera is running network work here: %s" % json.dumps(running)[:200])
    except Exception as e:
        why.append("Chimera's state didn't answer: %s" % e)
    return why


def wait_idle(mine, log):
    waited = 0
    while True:
        why = busy(mine)
        if not why:
            return waited
        with open(log, "a") as f:
            f.write(json.dumps({"at": time.strftime("%Y-%m-%d %H:%M:%S"), "model": mine, "busy": why}) + "\n")
        print("  busy, waiting 2 minutes:", "; ".join(why), flush=True)
        time.sleep(120)
        waited += 120


def results_path(model):
    return os.path.join(SCRATCH, "results", model.replace(":", "_").replace("/", "_") + ".jsonl")


def read_results(model):
    out = {}
    try:
        with open(results_path(model)) as f:
            for line in f:
                r = json.loads(line)
                out[r["task"]] = r
    except FileNotFoundError:
        pass
    return out


def totals():
    calls, secs = 0, 0.0
    for m in MODELS:
        try:
            with open(results_path(m)) as f:
                for line in f:
                    r = json.loads(line)
                    calls += 1
                    secs += r.get("total_s") or r.get("wall_s") or 0
        except FileNotFoundError:
            pass
    return calls, secs


def plan():
    man = json.load(open(os.path.join(SCRATCH, "manifest.json")))
    left = dict(QUOTA)
    run, cut = [], []
    for p in man["pairs"]:  # already in an order that spreads kinds, machines and views
        if left.get(p["kind"], 0) > 0:
            left[p["kind"]] -= 1
            run.append(p)
        else:
            cut.append(p)
    tasks = []
    for p in run:
        for pres in p["presentations"]:
            tasks.append({"task": "%s/%s" % (p["id"], pres), "type": "pair", "pair": p["id"], "pres": pres})
    strips = list(man["strips"])
    random.Random(11).shuffle(strips)
    # spread the filmstrips through the pairs, so a cut anywhere keeps both
    every = max(1, len(tasks) // (len(strips) + 1))
    for i, s in enumerate(strips):
        tasks.insert((i + 1) * every + i, {"task": "strip/" + s["id"], "type": "strip", "strip": s["id"]})
    out = {"tasks": tasks, "run_pairs": [p["id"] for p in run], "cut_pairs": [p["id"] for p in cut],
           "quota": QUOTA, "models": MODELS}
    with open(os.path.join(SCRATCH, "run.json"), "w") as f:
        json.dump(out, f, indent=1)
    kinds = {}
    for p in run:
        kinds[p["kind"]] = kinds.get(p["kind"], 0) + 1
    print("run set: %d pairs %s, cut %d; %d tasks a model, %d in all" % (len(run), kinds, len(cut), len(tasks), len(tasks) * len(MODELS)))


def run(model, limit):
    man = json.load(open(os.path.join(SCRATCH, "manifest.json")))
    pairs = {p["id"]: p for p in man["pairs"]}
    strips = {s["id"]: s for s in man["strips"]}
    titles = {p["machine"]: p["title"] for p in man["pairs"]}
    plan_ = json.load(open(os.path.join(SCRATCH, "run.json")))
    done = read_results(model)
    todo = [t for t in plan_["tasks"] if t["task"] not in done][:limit]
    os.makedirs(os.path.join(SCRATCH, "results"), exist_ok=True)
    log = os.path.join(SCRATCH, "results", "waits.jsonl")
    waited = 0
    for i, t in enumerate(todo):
        if i % BATCH == 0:
            calls, secs = totals()
            if calls >= MAX_CALLS or secs >= MAX_SECONDS:
                print("budget reached: %d calls, %.0f s" % (calls, secs))
                break
            waited += wait_idle(model, log)
        if t["type"] == "pair":
            p = pairs[t["pair"]]
            prompt = pair_prompt(p, t["pres"])
            files, d = pair_images(p, t["pres"])
            images = [os.path.join(d, f) for f in files]
            schema = PAIR_SCHEMA
        else:
            s = strips[t["strip"]]
            prompt = strip_prompt(s, titles[s["machine"]])
            images = [s["image"]]
            schema = STRIP_SCHEMA
        msg = {"role": "user", "content": prompt}
        if images:
            msg["images"] = [base64.b64encode(open(f, "rb").read()).decode() for f in images]
        body = {"model": model, "messages": [msg], "stream": False, "think": False, "format": schema,
                "options": {"temperature": 0, "num_ctx": 8192}, "keep_alive": KEEP}
        t0 = time.time()
        rec = {"task": t["task"], "model": model, "at": time.strftime("%Y-%m-%d %H:%M:%S"), "images": [os.path.basename(f) for f in images]}
        try:
            r = post(OLLAMA + "/api/chat", body)
            rec["content"] = r.get("message", {}).get("content", "")
            rec["thinking"] = r.get("message", {}).get("thinking", "")
            for k in ("total_duration", "load_duration", "prompt_eval_count", "prompt_eval_duration", "eval_count", "eval_duration", "done_reason"):
                rec[k] = r.get(k)
            rec["total_s"] = round(((r.get("total_duration") or 0) - (r.get("load_duration") or 0)) / 1e9, 3)
            try:
                rec["answer"] = json.loads(rec["content"])
            except ValueError:
                s0, s1 = rec["content"].find("{"), rec["content"].rfind("}")
                try:
                    rec["answer"] = json.loads(rec["content"][s0:s1 + 1])
                    rec["parse"] = "extracted"
                except ValueError:
                    rec["answer"] = None
                    rec["parse"] = "failed"
        except Exception as e:
            rec["error"] = "%s: %s" % (type(e).__name__, e)
        rec["wall_s"] = round(time.time() - t0, 3)
        with open(results_path(model), "a") as f:
            f.write(json.dumps(rec) + "\n")
        print("%-58s %6.1fs %5s tok  %s" % (t["task"], rec["wall_s"], rec.get("prompt_eval_count"), (rec.get("content") or rec.get("error", ""))[:90]), flush=True)
    calls, secs = totals()
    print("model %s: %d tasks run now, waited %d s; all models so far: %d calls, %.0f s of model time" % (model, len(todo), waited, calls, secs))


def unload(model):
    why = [w for w in busy(model) if w.startswith(model + " ")]
    if why:
        print("not letting go of %s: %s" % (model, why))
        return
    try:
        post(OLLAMA + "/api/generate", {"model": model, "keep_alive": 0}, timeout=60)
        print("let go of", model)
    except Exception as e:
        print("couldn't let go of %s: %s" % (model, e))


def status():
    plan_ = json.load(open(os.path.join(SCRATCH, "run.json")))
    for m in MODELS:
        done = read_results(m)
        secs = sum((r.get("total_s") or 0) for r in done.values())
        errs = sum(1 for r in done.values() if r.get("error"))
        print("%-24s %4d of %d done, %d errors, %.0f s model time" % (m, len(done), len(plan_["tasks"]), errs, secs))
    print("all: %d calls, %.0f s" % totals())


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("cmd", choices=["plan", "run", "unload", "status", "busy"])
    ap.add_argument("--model")
    ap.add_argument("--limit", type=int, default=10 ** 6)
    a = ap.parse_args()
    if a.cmd == "plan":
        plan()
    elif a.cmd == "run":
        run(a.model, a.limit)
    elif a.cmd == "unload":
        unload(a.model)
    elif a.cmd == "busy":
        print(busy(a.model or "") or "idle")
    else:
        status()
