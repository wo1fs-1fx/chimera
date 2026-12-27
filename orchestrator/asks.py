#!/usr/bin/env python3
"""New requests to make training runs of, written by a teacher model (see README.md).

    python3 asks.py --by kimi-k3.1 --url http://127.0.0.1:8000 --model kimi-k3.1 --n 300

Each comes from a shape and a subject in topics.json, with the checks that tell whether its result is right. One that
has no form, checks nothing, asks for what its shape doesn't say, or is too much like another or like a test request
goes back to the teacher with what's wrong, twice at most. They go in .work/asks/asks.json, which measure.py whole takes
as a --set, and one that's stopped goes on where it was. The teacher may be any model but Claude."""
import argparse
import itertools
import json
import os
import random
import re
import sys
import tempfile

import chimera
import data
from chimera import Wrong

SYSTEM = """You write requests for trying out an assistant on a person's own computers. It can write files, look things up on the web, make pictures, songs and 3D models, and use a few apps. You write what a person would type, and how a program can tell that what comes back is right."""

ASK = """Write one request for this: {what}.
Its subject: {subject}. (When the two don't go together, take a subject that's near.)

- One to four sentences, as people type them: plain, with the few details that matter, and not a word on how to go about it.
- All of it is made up or common knowledge. No real person, company or brand, and nothing private.
- When the result is files, the request says what each is to be called, like opening-hours.html: small letters, dashes, no folders. "gives" lists them. When the answer is words, "gives" is [].
{file}- "result" is what a program checks, two to four checks. Each has to hold for every good answer and to fail for a wrong one: a name or an id the request asks for, a number that can only be that one. Never a wording that might as well be another.

The checks there are, and what each is of:
{checks}

Answer with JSON and nothing else, in this form:
{form}"""

FORMS = {
    "": '{"request": "…", "gives": ["opening-hours.html"], "result": [{"kind": "page"}, {"kind": "has", "words": ["Monday", "closed"]}]}',
    "csv": '{"request": "… visits.csv …", "files": {"visits.csv": "day,visitors\\nMonday,31\\n…"}, "gives": ["visits.html"], "result": [{"kind": "page"}, {"kind": "has", "words": ["Monday"]}]}',
    "md": '{"request": "… club-rules.md …", "files": {"club-rules.md": "# The club\\n\\n…"}, "gives": [], "result": [{"kind": "has", "words": ["Tuesday"]}, {"kind": "length", "max": 80}]}',
    "py": '{"request": "… rent.py …", "files": {"rent.py": "import sys\\n…"}, "gives": ["rent.py"], "result": [{"kind": "runs", "args": ["3"], "words": ["42"]}]}',
}
FILES = {"csv": "a table as .csv, 6 to 30 rows", "md": "a text as .md, 120 to 500 words", "py": "a Python program, 15 to 60 lines"}


def jobs(n, seed=1):
    """So many shapes with a subject each: every shape as often as every other, and no pair twice."""
    with open(os.path.join(chimera.HERE, "topics.json"), encoding="utf-8") as f:
        t = json.load(f)
    dice, out = random.Random(seed), []
    per = {i: dice.sample(t["subjects"], len(t["subjects"])) for i in range(len(t["shapes"]))}
    for n in range(min(n, len(t["shapes"]) * len(t["subjects"]))):
        turn, at = divmod(n, len(t["shapes"]))
        shape = t["shapes"][at]
        out.append({"id": f"{shape['group']}-t{n + 1:04}", "shape": shape, "subject": per[at][turn]})
    return out


def read(text):
    """The JSON in what a model said."""
    text = text.rsplit("</think>", 1)[-1]
    at = text.find("{")
    if at < 0:
        raise ValueError("there's no JSON in it")
    return json.JSONDecoder(strict=False).raw_decode(text, at)[0]


def request_of(job, got):
    """A request as the test set has them, out of what the teacher said, or a ValueError with what's wrong."""
    shape = job["shape"]
    if not isinstance(got, dict) or not isinstance(got.get("request"), str) or not got["request"].strip():
        raise ValueError('it has no "request"')
    files, gives, result = got.get("files") or {}, got.get("gives") or [], got.get("result")
    if not isinstance(files, dict) or not all(isinstance(v, str) and v.strip() for v in files.values()):
        raise ValueError('"files" is each file\'s name with the whole of its text')
    if not isinstance(gives, list) or not isinstance(result, list) or not all(isinstance(r, dict) for r in result):
        raise ValueError('"gives" is a list of names and "result" a list of checks')
    for name in [*files, *gives]:
        if not isinstance(name, str) or not re.fullmatch(r"[a-z0-9][a-z0-9_-]*\.[a-z0-9]{1,5}", name):
            raise ValueError(f"{name!r} isn't a file's name in small letters, without a folder")
        if name not in got["request"].lower():
            raise ValueError(f"the request doesn't name {name}")
    if want := shape.get("file"):
        if len(files) != 1 or not next(iter(files)).endswith("." + want):
            raise ValueError(f"it comes with one file, {FILES[want]}")
    elif files:
        raise ValueError("it comes with no file")
    if not 2 <= len(result) <= 4:
        raise ValueError("it has two to four checks")
    if shape["plan"].get("alone") and gives:
        raise ValueError('its answer is words: "gives" is []')
    if len(data.words(got["request"])) > 140:
        raise ValueError("it's too long: one to four sentences")
    q = {"id": job["id"], "group": shape["group"], "request": got["request"].strip(), "plan": shape["plan"], "gives": gives, "result": result}
    if files:
        q["files"] = list(files)
    return q, files


class Alike:
    """Requests that say much the same as one there is."""

    def __init__(self, most=0.4, n=3):
        self.most, self.n, self.seen = most, n, []

    def to(self, text):
        got = data.runs_of(data.words(text), self.n)
        for name, other in self.seen:
            if got and len(got & other) >= self.most * min(len(got), len(other)):
                return name
        return ""

    def add(self, name, text):
        self.seen.append((name, data.runs_of(data.words(text), self.n)))


def write(a):
    if data.CLAUDE.search(a.by) or data.CLAUDE.search(a.model):
        raise Wrong("nothing Claude wrote is trained on, its requests neither")
    out = os.path.abspath(a.out)
    rows, tests, own, alike = chimera.Rows(os.path.join(out, "asks.jsonl")), data.Tests(), data.own_words(), Alike()
    if by := {r["by"] for r in rows.rows} - {a.by}:
        raise Wrong(f"{a.out} has requests by {', '.join(by)}: give these a folder of their own with --out")
    done = {r["id"] for r in rows.rows}
    for r in rows.rows:
        if r.get("ask"):
            alike.add(r["id"], r["ask"]["request"])
    server = chimera.Server(a.url, a.model, a.thinking, 0, {"temperature": a.temperature} if a.temperature is not None else {}, a.key_env)
    with chimera.Chimera(a.app) as app, tempfile.TemporaryDirectory() as tmp:
        one = os.path.join(tmp, "one.json")
        checks = app("requests", file=os.path.join(chimera.HERE, "requests.json"))["checks"]
        for job in itertools.islice((j for j in jobs(a.n, a.seed) if j["id"] not in done), a.n):
            shape, want = job["shape"], job["shape"].get("file", "")
            talk = [{"role": "system", "content": SYSTEM}, {"role": "user", "content": ASK.format(
                what=shape["what"], subject=job["subject"], checks=checks, form=FORMS[want],
                file=f'- It comes with one file, {FILES[want]}. The request names it, and "files" has the whole of its text.\n' if want else "")}]
            why = ""
            for _ in range(3):
                said = server.ask(talk, 4000)
                try:
                    q, files = request_of(job, read(said["text"]))
                    with open(one, "w", encoding="utf-8") as f:
                        json.dump({"requests": [q]}, f)
                    if wrong := app("requests", file=one)["wrong"]:
                        raise ValueError("; ".join(wrong))
                    everything = "\n".join([q["request"], *files.values()])
                    if name := tests.found(q["request"]) or tests.found(everything) or alike.to(q["request"]):
                        raise ValueError("there's one much like it already: take something else about the subject")
                    if what := data.private(everything, own):
                        raise ValueError(f"it has {what} in it")
                except ValueError as e:
                    why = str(e)
                    talk = talk[:2] + [{"role": "assistant", "content": said["text"] or "{}"}, {"role": "user", "content": f"That can't be used: {why}. Write it again, the JSON and nothing else."}]
                    continue
                for name, text in files.items():
                    os.makedirs(os.path.join(out, "files", q["id"]), exist_ok=True)
                    with open(os.path.join(out, "files", q["id"], name), "w", encoding="utf-8") as f:
                        f.write(text)
                rows.add({"id": q["id"], "by": a.by, "subject": job["subject"], "ask": q})
                alike.add(q["id"], q["request"])
                print(f"  {q['id']:16} {q['request'][:110]}")
                break
            else:
                rows.add({"id": job["id"], "by": a.by, "subject": job["subject"], "why": why})
                print(f"  {job['id']:16} none: {why[:110]}")
    good = [r["ask"] for r in rows.rows if r.get("ask")]
    with open(os.path.join(out, "asks.json"), "w", encoding="utf-8") as f:
        json.dump({"by": a.by, "requests": good}, f, ensure_ascii=False, indent=1)
    print(f"{len(good)} requests in {os.path.join(a.out, 'asks.json')}, {len(rows.rows) - len(good)} that came to nothing. Read some before they're done: a request nobody would make teaches nothing.")


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--by", required=True, type=chimera.label, help="the teacher's name, which is kept with them")
    p.add_argument("--url", required=True)
    p.add_argument("--model", default="")
    p.add_argument("--n", type=int, default=40, help="how many in all (start with 40, and read them)")
    p.add_argument("--out", default=os.path.join(chimera.WORK, "asks"))
    p.add_argument("--thinking", default="off")
    p.add_argument("--temperature", type=float)
    p.add_argument("--seed", type=int, default=1)
    p.add_argument("--key-env", help="the environment variable that holds a hosted server's key")
    p.add_argument("--app")
    a = p.parse_args()
    try:
        write(a)
    except Wrong as e:
        sys.exit(str(e))
    except KeyboardInterrupt:
        sys.exit("stopped: the same command goes on from here")


if __name__ == "__main__":
    main()
