#!/usr/bin/env python3
"""How well a model leads: the same requests for every model, asked, read and judged by Chimera's own code.

    python3 measure.py plans  --as qwen4-q8 --url http://127.0.0.1:11434 --model qwen4:q8 --runs 3
    python3 measure.py whole  --as qwen4-q8 --model qwen4:q8 --group Tests
    python3 measure.py report qwen4-q8 kimi-k3.1

plans has a model write plans and nothing else: minutes, not hours, and no other computer is asked for anything. Every
model gets the same made-up computers (catalogue.json). whole has requests done from start to end by the Chimera that's
running here, on the computers there are, and then checks what came of each with checks the model never saw. report
says how the models did, and whether one is clearly better than the first one named.

Each result is written down as it comes, in .work/results/<name>/: a run that was stopped goes on where it was."""
import argparse
import concurrent.futures
import json
import os
import random
import re
import statistics
import sys
import time
import urllib.parse

import chimera
from chimera import Wrong

RESULTS = os.path.join(chimera.WORK, "results")
BIG_LEFT = 3  # answers in a row that may fail before a run stops


def rows_of(name, kind):
    return chimera.Rows(os.path.join(RESULTS, chimera.label(name), kind + ".jsonl"))


def picked(requests, only):
    """The requests of a set, or those of some groups or ids."""
    if not only:
        return requests
    want = [w.strip() for w in only.split(",")]
    got = [q for q in requests if q["id"] in want or q["group"] in want]
    gone = [w for w in want if not any(w in (q["id"], q["group"]) for q in requests)]
    if gone:
        raise Wrong("no request or group is called " + ", ".join(gone))
    return got


# ---------- plans ----------

def one_plan(app, server, q, folder, catalogue):
    """What a model makes of one request, with as many tries as the app gives it."""
    files = q.get("files") or []
    asked = app("ask", catalogue=catalogue, request=q["request"], files=files, folder=folder)
    talk, tries, got = asked["talk"], [], None
    for _ in range(asked["tries"]):
        said = server.ask(talk, asked["room"])
        got = app("plan", catalogue=catalogue, said=said["text"], cut=said["cut"], files=files, expect=q["plan"], talk=talk)
        tries.append({**said, "wrong": got["wrong"]})
        if not got["wrong"]:
            break
        talk = got["again"]
    works = not got["wrong"]
    return {"words": asked["words"], "works": works, "first": works and len(tries) == 1, "judged": got["judged"], "good": works and not got["judged"], "plan": got.get("plan", ""),
            "pieces": got["pieces"], "secs": round(sum(t["secs"] for t in tries), 1), "tokens": sum(t["tokens"] for t in tries), "tries": tries}


def plans(a):
    asked = chimera.Requests(a.set)
    rows = rows_of(a.name, "plans")
    more = {k: v for k, v in (("temperature", a.temperature), ("top_p", a.top_p)) if v is not None}
    server = chimera.Server(a.url, a.model, a.thinking, a.window, more, a.key_env)
    how = {"model": a.model or a.url, "thinking": a.thinking, **more}
    for r in rows.rows:
        if r["how"] != how:
            raise Wrong(f"{a.name} was measured another way before ({r['how']}, now {how}): give this one another name with --as")
    with chimera.Chimera(a.app) as app:
        words = app("ask", catalogue=a.catalogue, request="x")["words"]
        there = {(r["set"], r["id"], r["run"]) for r in rows.rows if r["words"] == words}
        todo = [(q, n) for n in range(1, a.runs + 1) for q in picked(asked.list, a.only) if (asked.name, q["id"], n) not in there]
        print(f"{a.name}: {len(todo)} plans to write, {len(there)} there already")
        began, failed = time.time(), 0

        def do(job):
            q, n = job
            return {"set": asked.name, "id": q["id"], "group": q["group"], "run": n, "how": how, **one_plan(app, server, q, asked.files(q), a.catalogue), "at": time.strftime("%Y-%m-%dT%H:%M:%S")}

        with concurrent.futures.ThreadPoolExecutor(a.at_once) as pool:
            waiting, todo = set(), iter(todo)
            n = 0
            while True:
                for job in todo:
                    waiting.add(pool.submit(do, job))
                    if len(waiting) >= a.at_once:
                        break
                if not waiting:
                    break
                over, waiting = concurrent.futures.wait(waiting, return_when=concurrent.futures.FIRST_COMPLETED)
                for f in over:
                    try:
                        row = f.result()
                    except Wrong as e:
                        failed += 1
                        print("  " + str(e))
                        if failed >= BIG_LEFT:
                            raise Wrong("that's too often in a row. The same command goes on from here") from None
                        continue
                    failed, n = 0, n + 1
                    rows.add(row)
                    print(f"  {row['id']:14} {'good' if row['good'] else 'works' if row['works'] else 'no':5} {row['secs']:7.1f} s  {'; '.join(row['tries'][-1]['wrong'] or row['judged'])[:140]}")
        print(f"{n} written in {(time.time() - began) / 60:.1f} minutes")
    report_of([a.name], ["plans"])


# ---------- whole requests ----------

def files_in(answer, wanted):
    """The files that an answer has in it as blocks of code: a long task gives them so. A block is the file its first
    line or the line above it names, or the longest one of its kind where only one file of that kind was asked for."""
    kinds = {"py": "python py", "html": "html", "md": "markdown md", "js": "javascript js", "css": "css", "csv": "csv", "json": "json", "svg": "svg xml", "txt": "text txt"}
    blocks = [(m.group(1), m.group(3).lower(), m.group(4)) for m in re.finditer(r"([^\n]*)\n(`{3,})([^\n`]*)\n(.*?)\n\2(?=\s|$)", "\n" + answer, re.S)]
    out = {}
    for name in wanted:
        end = name.rsplit(".", 1)[-1].lower()
        named = [b for b in blocks if name.lower() in (b[0] + " " + b[1] + " " + b[2].split("\n", 1)[0]).lower()]
        alike = [b for b in blocks if (b[1].split() or [""])[0] in kinds.get(end, end).split()] if sum(w.lower().endswith("." + end) for w in wanted) == 1 else []
        for b in (named or sorted(alike, key=lambda b: -len(b[2])))[:1]:
            out[name] = b[2] + "\n"
    return out


def script_of(q):
    """The program that judges what came of a request, for those that have one."""
    return os.path.join(chimera.HERE, "checks", q["script"]) if q.get("script") else None


def one_whole(run, app, a, q, folder, files_at, title):
    """One request done by the running app, and what came of it."""
    began, kind = time.time(), a.lead
    named = lambda chat: run("PATCH", f"/api/sessions/{chat}", {"title": title})
    os.makedirs(folder)
    row = {"folder": folder}
    if kind == "hydra":  # a long task takes no files: words can go along with the request, as a person would paste them in
        goal = q["request"]
        for f in q.get("files") or []:
            try:
                with open(os.path.join(files_at, f), encoding="utf-8") as r:
                    goal += f"\n\n{f}:\n```\n{r.read().strip()}\n```"
            except UnicodeDecodeError:
                return {**row, "ended": "none", "right": False, "why": f"a long task can't be given {f}"}
        chat, ended = run.follow("/api/task", {"goal": goal}, a.minutes, named)
        if a.group:
            run("PATCH", f"/api/sessions/{chat}", {"group": a.group})
    else:
        sent = []
        for f in q.get("files") or []:
            with open(os.path.join(files_at, f), "rb") as r:
                sent.append({"upload": run("POST", "/api/uploads?name=" + urllib.parse.quote(f), raw=r.read())["id"], "path": f})
        body = {"message": q["request"], "model": a.model, "folder": folder, "thinking": a.thinking, "attachments": sent, "group": a.group, "no_notes": True, "orchestra": kind == "orchestra"}
        if not a.model.startswith("engine:"):  # a model in Ollama here, with Chimera's tools
            body.update(here=True, tools_on=True)
        chat, ended = run.follow("/api/chat", body, a.minutes, named, a.nobody)
    session, last = run.last(chat)
    answer = last.get("content") or ""
    if kind == "hydra":
        for name, text in files_in(answer, q.get("gives") or []).items():
            os.makedirs(os.path.dirname(os.path.join(folder, name)), exist_ok=True)
            with open(os.path.join(folder, name), "w", encoding="utf-8") as f:
                f.write(text)
    row.update(chat=chat, ended=ended, secs=round(time.time() - began, 1), tokens=last.get("tokens") or 0, note=last.get("note") or last.get("error") or "")
    if id := (last.get("orchestra") or {}).get("run"):
        row["file"] = os.path.join(run("GET", "/api/state")["data_dir"], "orchestra", "runs", chat, id + ".json")
        told = app("run", file=row["file"], expect=q["plan"])
        row.update({k: told.get(k) for k in ("worked", "why", "plans", "plan", "judged", "pieces", "done", "rounds", "lead_secs", "words")})
        row["lead_tokens"] = told["tokens"]
    found = app("check", folder=folder, answer=answer, gives=q.get("gives"), result=q["result"], script=script_of(q))
    row.update(right=found["right"], unknown=found["unknown"], found=[f"{v['check']['kind']} {v['check'].get('file', '')}: {v['state']}" + (f", {v['why']}" if v.get("why") else "") for v in found["found"]])
    return row


def whole(a):
    asked = chimera.Requests(a.set)
    rows, run = rows_of(a.name, "whole"), chimera.Running(a.port)
    state = run("GET", "/api/state")
    if a.lead == "orchestra" and not (state.get("settings") or {}).get("orchestrator"):
        raise Wrong("the orchestrator is off in that Chimera, or it's a release, which has it locked (README.md). Whether it's on is for its person to say")
    if a.group:
        a.group = run.group(a.group)
    how = {"model": a.model if a.lead != "hydra" else "hydra", "lead": a.lead, "thinking": a.thinking}
    for r in rows.rows:
        if r["how"] != how:
            raise Wrong(f"{a.name} was measured another way before ({r['how']}, now {how}): give this one another name with --as")
    there = {(r["set"], r["id"], r["run"]) for r in rows.rows}
    todo = [(q, n) for n in range(1, a.runs + 1) for q in picked(asked.list, a.only) if (asked.name, q["id"], n) not in there]
    print(f"{a.name}: {len(todo)} requests to do, {len(there)} done already, in Chimera {state.get('version', '')}")
    with chimera.Chimera(a.app, a.eyes) as app:
        for q, n in todo:
            folder = os.path.join(os.path.expanduser(a.work), a.name, f"{q['id']}-{n}" + time.strftime("-%m%d-%H%M%S"))
            row = {"set": asked.name, "by": asked.by, "id": q["id"], "group": q["group"], "alone": q["plan"].get("alone"), "run": n, "how": how, "chimera": state.get("version", ""),
                   **one_whole(run, app, a, q, folder, asked.files(q), f"{a.name}: {q['id']}, {n}"), "at": time.strftime("%Y-%m-%dT%H:%M:%S")}
            rows.add(row)
            print(f"  {row['id']:14} {'right' if row['right'] else 'not known' if row.get('unknown') and not any(': wrong' in f for f in row['found']) else 'no':9} {row.get('secs', 0) / 60:6.1f} min  "
                  + "; ".join(f for f in row.get("found", []) if not f.endswith(": right"))[:160])
    report_of([a.name], ["whole"])


# ---------- what it comes to ----------

def between(p, n):
    """Where a share really is, 19 times in 20, when p of n came out well (Wilson)."""
    if not n:
        return 0.0, 1.0
    z = 1.96
    mid, half = (p + z * z / (2 * n)) / (1 + z * z / n), z / (1 + z * z / n) * (p * (1 - p) / n + z * z / (4 * n * n)) ** 0.5
    return max(0.0, mid - half), min(1.0, mid + half)


def share(rows, what):
    """The share of the requests that came out well, each request counted once however often it was run."""
    by = {}
    for r in rows:
        by.setdefault((r["set"], r["id"]), []).append(bool(r.get(what)))
    return {k: sum(v) / len(v) for k, v in by.items()}


def told(rows, what):
    by = share(rows, what)
    if not by:
        return "-"
    p = statistics.fmean(by.values())
    low, high = between(p, len(by))
    return f"{p:.0%} ({low:.0%} to {high:.0%})"


def compared(old, new, what, draws=5000):
    """How much better the new one does on the requests both did, and between what and what that really is."""
    a, b = share(old, what), share(new, what)
    both = sorted(a.keys() & b.keys())
    if len(both) < 2:
        return None
    d = [b[k] - a[k] for k in both]
    dice = random.Random(1)
    means = sorted(statistics.fmean(dice.choices(d, k=len(d))) for _ in range(draws))
    return statistics.fmean(d), means[int(draws * 0.025)], means[int(draws * 0.975)], len(both)


def middle(rows, what, by=1.0):
    v = [r[what] for r in rows if r.get(what)]
    return f"{statistics.median(v) / by:.1f}" if v else "-"


COLUMNS = {
    "plans": ("good", [("good for the request", lambda r: told(r, "good")), ("can be carried out", lambda r: told(r, "works")), ("at the first try", lambda r: told(r, "first")),
                       ("seconds", lambda r: middle(r, "secs")), ("tokens", lambda r: middle(r, "tokens"))]),
    "whole": ("right", [("the result is right", lambda r: told(r, "right")), ("its own checks passed", lambda r: told(r, "worked") if any("worked" in x for x in r) else "-"), ("good plan", lambda r: told([{**x, "g": x.get("judged") == []} for x in r], "g") if any("worked" in x for x in r) else "-"),
                        ("minutes", lambda r: middle(r, "secs", 60)), ("tokens it wrote", lambda r: middle(r, "tokens"))]),
}


def report_of(names, kinds, say=print):
    """The tables, in Markdown. Of the held-out requests it tells only how many came out well: what goes wrong there is no
    help for making a prompt better."""
    for kind in kinds:
        main, columns = COLUMNS[kind]
        have = {n: rows_of(n, kind).rows for n in names}
        have = {n: r for n, r in have.items() if r}
        for name in sorted({r["set"] for rows in have.values() for r in rows}):
            sets = {n: [r for r in rows if r["set"] == name] for n, rows in have.items()}
            sets = {n: r for n, r in sets.items() if r}
            versions = {r.get("words") for rows in sets.values() for r in rows if r.get("words")}
            say(f"\n## {'Plans' if kind == 'plans' else 'Whole requests'}, {name}\n")
            if len(versions) > 1:
                say(f"These were asked in different words (versions {', '.join(map(str, sorted(versions)))}), so they can't be compared.\n")
            say("| | requests | runs | " + " | ".join(c for c, _ in columns) + " |\n|" + "---|" * (len(columns) + 3))
            for n, rows in sets.items():
                say(f"| {n} | {len({r['id'] for r in rows})} | {len(rows)} | " + " | ".join(f(rows) for _, f in columns) + " |")
            first = next(iter(sets))
            for n, rows in list(sets.items())[1:]:
                got = compared(sets[first], rows, main)
                if got and len(versions) < 2:
                    d, low, high, both = got
                    clear = "clearly better" if low > 0 else "clearly worse" if high < 0 else "no clear difference"
                    say(f"\n{n} against {first}, on the {both} requests both did: {100 * d:+.0f} points ({100 * low:+.0f} to {100 * high:+.0f}), {clear}.")
            if name == "held-out":
                continue
            groups = sorted({r["group"] for rows in sets.values() for r in rows})
            say(f"\n| {main} | " + " | ".join(groups) + " |\n|" + "---|" * (len(groups) + 1))
            for n, rows in sets.items():
                cells = [share([r for r in rows if r["group"] == g], main) for g in groups]
                say(f"| {n} | " + " | ".join(f"{sum(c.values()):.1f} of {len(c)}".replace(".0 ", " ") if c else "-" for c in cells) + " |")
            for n, rows in sets.items():
                bad = [r for r in rows if not r.get(main)]
                if bad:
                    say(f"\n{n}, what went wrong:\n")
                for r in bad[:20]:
                    why = (r["tries"][-1]["wrong"] or r["judged"]) if kind == "plans" else [f for f in r.get("found", []) if not f.endswith(": right")] or [r.get("why", "")]
                    say(f"- {r['id']} ({r['run']}): " + "; ".join(why)[:300])


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = p.add_subparsers(dest="do", required=True)
    for name in ("plans", "whole"):
        s = sub.add_parser(name)
        s.add_argument("--as", dest="name", required=True, type=chimera.label, help="what this model is called in the results")
        s.add_argument("--set", default="requests", help="requests, held-out, or a file of requests")
        s.add_argument("--only", help="groups or ids, with commas")
        s.add_argument("--runs", type=int, default=3 if name == "plans" else 1, help="how often each is done")
        s.add_argument("--app", help="Chimera's program (else it's built from ../app)")
        s.add_argument("--thinking", default="off", help='off, on, a level, or "" to leave it to the model')
        if name == "plans":
            s.add_argument("--url", default="http://127.0.0.1:11434", help="Ollama, or a server with OpenAI's chat completions")
            s.add_argument("--model", default="", help="its name there")
            s.add_argument("--catalogue", default=chimera.CATALOGUE)
            s.add_argument("--window", type=int, default=0, help="Ollama's num_ctx (else big enough for any of them)")
            s.add_argument("--temperature", type=float)
            s.add_argument("--top-p", type=float)
            s.add_argument("--at-once", type=int, default=1, help="how many answers the server writes at a time")
            s.add_argument("--key-env", help="the environment variable that holds a hosted server's key")
        else:
            s.add_argument("--model", default="", help='as Chimera calls it: "engine:…", or a model in Ollama here')
            s.add_argument("--lead", choices=("orchestra", "alone", "hydra"), default="orchestra", help="alone: the model by itself, with its tools; hydra: a long task as it is today")
            s.add_argument("--minutes", type=float, default=45, help="a reply that takes longer is stopped")
            s.add_argument("--group", help="the group in Chimera's sidebar the chats go in")
            s.add_argument("--work", default="~/Documents/Chimera/Orchestrator", help="where each request gets a folder of its own")
            s.add_argument("--eyes", help="an Ollama with a model that sees, for checks of how something looks (else they stay open)")
            s.add_argument("--port", type=int)
            s.add_argument("--nobody", action="store_true", help="nobody is there to answer: what a reply asks the person gets a no")
    s = sub.add_parser("report")
    s.add_argument("names", nargs="+", help="the first is what the others are compared with")
    a = p.parse_args(argv)
    if a.do == "whole" and a.lead != "hydra" and not a.model:
        p.error("--model is needed")
    try:
        {"plans": plans, "whole": whole, "report": lambda a: report_of(a.names, ["plans", "whole"])}[a.do](a)
    except Wrong as e:
        sys.exit(str(e))
    except KeyboardInterrupt:
        sys.exit("stopped: the same command goes on from here")


if __name__ == "__main__":
    main()
