#!/usr/bin/env python3
"""What a model is trained on, out of runs that worked (see README.md).

    python3 data.py collect --from kimi-k3.1 --out .work/data/first
    python3 data.py show .work/data/first --n 20
    python3 data.py check .work/data/first

collect takes the runs that measure.py whole made of requests from asks.py, and no others: never the person's own
chats. It keeps one only if its plan was carried out, every check of its own passed, the request's checks that it never
saw passed too, and its plan is what the request calls for. show prints some, for a person to read: do that before many
more are made, and again before training. A bad one is left out by putting its id on a line of dropped.txt beside them.
check looks a finished folder over once more; train/pack.py does too, before anything leaves this computer."""
import argparse
import collections
import hashlib
import json
import os
import random
import re
import sys

import chimera
import measure
from chimera import Wrong

CLAUDE = re.compile(r"claude|anthropic|\b(?:opus|sonnet|haiku|fable)\b", re.I)  # nothing it wrote is trained on
MARKS = re.compile(r"<\|[^|<>\s]{1,40}\|>|</?(?:think|tool_call|tool_response|tts_\w+)>")  # a model takes these for its own signs, not for text
PRIVATE = {
    "a home folder": re.compile(r"(?:/Users/|/home/|[A-Z]:\\Users\\)(?!you\b|name\b)[\w.-]+"),
    "an e-mail address": re.compile(r"\b[\w.+-]+@(?!example\.)[\w-]+\.[a-z]{2,}\b", re.I),
    "a network address": re.compile(r"\b(?!127\.0\.0\.1\b|0\.0\.0\.0\b)(?:10|100|172|192)(?:\.\d{1,3}){3}\b|\b[\w-]+\.ts\.net\b|\b[\w-]+\.local\b"),
    "a key": re.compile(r"\b(?:sk|pk|ghp|gho|hf|xox[a-z])[-_][A-Za-z0-9_-]{16,}\b|-----BEGIN"),
}
KINDS = ("plan", "again", "build")


# ---------- what may not be in it ----------

def words(s):
    return re.findall(r"\w+", s.lower())


def runs_of(w, n):
    return {tuple(w[i:i + n]) for i in range(len(w) - n + 1)}


class Tests:
    """The test requests, which nothing to train on may have in it: not one whole, not half of one in the same words."""

    def __init__(self, n=8, most=0.5):
        self.n, self.most, self.canaries, self.whole, self.by, self.size = n, most, [], {}, collections.defaultdict(set), {}
        texts = []
        for name in ("requests", "held-out"):
            with open(os.path.join(chimera.HERE, name + ".json"), encoding="utf-8") as f:
                got = json.load(f)
            self.canaries.append(got["canary"].split()[-1])
            texts += [(q["id"], q["request"]) for q in got["requests"]] + [(q["id"] + ", why", q["plan"]["why"]) for q in got["requests"] if q["plan"].get("why")]
        files = os.path.join(chimera.HERE, "files")
        for name in sorted(os.listdir(files)):
            if name.endswith((".md", ".csv", ".txt", ".py", ".json", ".html")):
                with open(os.path.join(files, name), encoding="utf-8") as f:
                    texts.append((name, f.read()))
        for name, text in texts:
            w = words(text)
            if len(w) < n:
                self.whole[" ".join(w)] = name
                continue
            for r in (got := runs_of(w, n)):
                self.by[r].add(name)
            self.size[name] = len(got)

    def found(self, text):
        """Which of them a text has in it."""
        if any(c in text for c in self.canaries):
            return "the tests' canary"
        w = words(text)
        if name := self.whole.get(" ".join(w)):
            return name
        hits = collections.Counter(name for r in runs_of(w, self.n) for name in self.by.get(r, ()))
        return next((name for name, k in hits.most_common() if k >= self.most * self.size[name]), "")


def private(text, own=()):
    """What a text has in it that's nobody else's business."""
    for what, at in PRIVATE.items():
        if at.search(text):
            return what
    for w in own:
        if re.search(rf"(?<!\w){re.escape(w)}(?!\w)", text, re.I):
            return "a word from private.txt"
    return ""


def own_words():
    """Words the person wants in no example, a line each: names, streets, clients."""
    try:
        with open(os.path.join(chimera.WORK, "private.txt"), encoding="utf-8") as f:
            return [w.strip() for w in f if w.strip()]
    except FileNotFoundError:
        return []


def wrong_with(example, tests, own):
    """Why an example can't be trained on, "" when it can."""
    m = example.get("messages")
    if not isinstance(m, list) or len(m) < 3 or [x.get("role") for x in m] != ["system"] + ["user", "assistant"] * (len(m) // 2) or not all(isinstance(x.get("content"), str) and x["content"].strip() for x in m):
        return "it isn't a talk that ends in an answer"
    if mark := next((g[0] for x in m if (g := MARKS.search(x["content"]))), ""):
        return "it has a model's own mark in it: " + mark
    said = "\n".join(x["content"] for x in m[1:])  # (what comes first is Chimera's own words, the same in all)
    if CLAUDE.search(m[-1]["content"]):
        return "its answer speaks of Claude"
    for x in m[1:]:  # each by itself: a request that's one of theirs is lost in a long talk
        part = x["content"].rsplit("# The request\n", 1)[-1]
        if name := tests.found(part) or tests.found(x["content"]):
            return "it has a test request in it: " + name
    if what := private(said, own):
        return "it has something private in it: " + what
    return ""


# ---------- which runs ----------

def why_not(row):
    """Why a run is none to learn from, "" when it is one."""
    if row["how"]["lead"] != "orchestra":
        return "nothing was planned in it"
    if CLAUDE.search(row["how"]["model"]) or CLAUDE.search(row.get("by") or ""):
        return "Claude wrote it"
    if row["set"] in ("requests", "held-out"):
        return "it's of a test request"
    if not row.get("by"):
        return "its set of requests doesn't say who wrote them"
    if not row.get("file"):
        return "it wasn't kept"
    if not row.get("worked"):
        return "it didn't work"
    if not row.get("right"):
        return "its result isn't known to be right"
    if row.get("judged"):
        return "its plan isn't what the request calls for"
    if row.get("alone") is not True and json.loads(row.get("plan") or "{}").get("alone"):
        return "it did alone what others could have done"
    return ""


def collect(a):
    tests, own, dropped = Tests(), own_words(), set()
    out = os.path.abspath(a.out)
    os.makedirs(out, exist_ok=True)
    try:
        with open(os.path.join(out, "dropped.txt"), encoding="utf-8") as f:
            dropped = {line.split()[0] for line in f if line.strip()}
    except FileNotFoundError:
        pass
    left, good, all_rows = collections.Counter(), collections.defaultdict(list), 0
    for name in a.names:
        for row in measure.rows_of(name, "whole").rows:
            all_rows += 1
            why = why_not(row)
            left[why] += bool(why)
            if not why:
                good[(row["set"], row["id"])].append(row)
    examples, versions = [], set()
    with chimera.Chimera(a.app) as app:
        for key, rows in sorted(good.items()):
            rows.sort(key=lambda r: (r.get("plans", 1), r.get("secs", 0)))
            left["there are enough of the same request"] += max(0, len(rows) - a.each)
            for row in rows[:a.each]:
                for variant in range(a.variants):
                    try:
                        got = app("example", file=row["file"], variant=variant)
                    except Wrong as e:
                        got = {"examples": [], "why": str(e)}
                    if not got["examples"]:
                        left[got["why"].split(":")[0]] += 1
                        break
                    versions.add(got["words"])
                    for x in got["examples"]:
                        if variant and x["kind"] != "plan":
                            continue  # what else there is on the computers makes no difference to those
                        x.update(id=f"{os.path.basename(row['file']).removesuffix('.json')}-{variant}-{x['kind']}", of=list(key), group=row["group"], model=row["how"]["model"])
                        why = "somebody read it and left it out" if x["id"] in dropped or x["id"].rsplit("-", 2)[0] in dropped else wrong_with(x, tests, own)
                        left[why] += bool(why)
                        if not why:
                            examples.append(x)
    if not examples:
        raise Wrong(f"none of the {all_rows} runs is one to learn from:\n" + "\n".join(f"  {n} {why}" for why, n in left.most_common() if n))
    sides = collections.defaultdict(list)
    asked = sorted({tuple(x["of"]) for x in examples}, key=lambda of: hashlib.sha256("/".join(of).encode()).digest())
    kept = set(asked[:max(1, round(a.valid * len(asked)))]) if len(asked) > 1 else set()
    for x in examples:  # everything of one request on one side: else what it's checked with was seen
        sides["valid" if tuple(x["of"]) in kept else "train"].append(x)
    for side in ("train", "valid"):
        random.Random(1).shuffle(sides[side])
        with open(os.path.join(out, side + ".jsonl"), "w", encoding="utf-8") as f, open(os.path.join(out, side + ".meta.jsonl"), "w", encoding="utf-8") as g:
            for x in sides[side]:
                f.write(json.dumps({"messages": x["messages"]}, ensure_ascii=False) + "\n")
                g.write(json.dumps({k: x[k] for k in ("id", "kind", "of", "group", "model", "tokens")}, ensure_ascii=False) + "\n")
    about = {"words": sorted(versions), "from": a.names, "models": sorted({x["model"] for x in examples}), "requests": len({tuple(x["of"]) for x in examples}), "train": len(sides["train"]), "valid": len(sides["valid"]),
             "sums": {side + ".jsonl": sum_of(os.path.join(out, side + ".jsonl")) for side in ("train", "valid")}}
    with open(os.path.join(out, "about.json"), "w", encoding="utf-8") as f:
        json.dump(about, f, indent=1)
    print(f"{len(examples)} examples of {about['requests']} requests, out of {all_rows} runs: {about['train']} to train on, {about['valid']} to check with\n")
    groups = sorted({x["group"] for x in examples})
    print("| | " + " | ".join(groups) + " | all |\n|" + "---|" * (len(groups) + 2))
    for kind in KINDS:
        n = collections.Counter(x["group"] for x in examples if x["kind"] == kind)
        print(f"| {kind} | " + " | ".join(str(n[g]) for g in groups) + f" | {sum(n.values())} |")
    size = sorted(x["tokens"] for x in examples)
    print(f"\nAbout {size[len(size) // 2]:,} tokens in the middle one, {size[int(len(size) * 0.95)]:,} or fewer in 19 of 20, {size[-1]:,} in the longest. (Counted as three letters each, which is more than there are.)")
    if any(left.values()):
        print("\nLeft out:\n" + "\n".join(f"- {n}: {why}" for why, n in left.most_common() if n))
    if len(versions) > 1:
        print("\nThey're of different versions of the words: a model is trained on one.")
    print(f"\nRead some before going on: python3 data.py show {a.out}")


def sum_of(path):
    with open(path, "rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest() if hasattr(hashlib, "file_digest") else hashlib.sha256(f.read()).hexdigest()


# ---------- looking at them ----------

def read(folder, side):
    """The examples of a folder with what's known of each."""
    try:
        with open(os.path.join(folder, side + ".jsonl"), encoding="utf-8") as f, open(os.path.join(folder, side + ".meta.jsonl"), encoding="utf-8") as g:
            rows, about = [json.loads(line) for line in f], [json.loads(line) for line in g]
    except (OSError, ValueError) as e:
        raise Wrong(f"{folder}: {e}") from None
    if len(rows) != len(about):
        raise Wrong(f"{folder}: {side}.jsonl and {side}.meta.jsonl don't go together")
    return [{**b, **a} for a, b in zip(rows, about)]


def show(a):
    got = [x for side in ("train", "valid") for x in read(a.folder, side) if not a.kind or x["kind"] == a.kind]
    for x in random.Random(a.seed).sample(got, min(a.n, len(got))):
        m = x["messages"]
        ask = m[1]["content"].rsplit("# The request\n", 1)
        print(f"\n---\n\n## {x['id']} ({x['group']}, {x['kind']}, {x['tokens']:,} tokens)\n\n**Asked:** {ask[-1].strip()}\n")
        if x["kind"] != "plan":
            print(f"**Then told:**\n\n{m[-2]['content'].strip()}\n")
        print(f"**Learns to answer:**\n\n````\n{m[-1]['content'].strip()}\n````")


def look_over(folder):
    """What's wrong with a finished folder, a line each."""
    tests, own, wrong, seen = Tests(), own_words(), [], set()
    with open(os.path.join(folder, "about.json"), encoding="utf-8") as f:
        about = json.load(f)
    sides = {side: read(folder, side) for side in ("train", "valid")}
    for side, rows in sides.items():
        if sum_of(os.path.join(folder, side + ".jsonl")) != about["sums"][side + ".jsonl"]:
            wrong.append(f"{side}.jsonl was changed after it was made")
        for x in rows:
            if why := wrong_with(x, tests, own):
                wrong.append(f"{x['id']}: {why}")
            if CLAUDE.search(x["model"]):
                wrong.append(f"{x['id']}: Claude wrote it")
            if x["id"] in seen:
                wrong.append(f"{x['id']} is there twice")
            seen.add(x["id"])
    if both := {tuple(x["of"]) for x in sides["train"]} & {tuple(x["of"]) for x in sides["valid"]}:
        wrong.append(f"{len(both)} requests are both trained on and checked with")
    if len(about["words"]) != 1:
        wrong.append("the examples are of different versions of the words")
    if not sides["train"] or not sides["valid"]:
        wrong.append("there's nothing to train on, or nothing to check with")
    return wrong


def check(a):
    if wrong := look_over(a.folder):
        raise Wrong("\n".join(wrong[:40]))
    print("nothing wrong with it")


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = p.add_subparsers(dest="do", required=True)
    s = sub.add_parser("collect")
    s.add_argument("--from", dest="names", required=True, action="append", type=chimera.label, help="a name from measure.py whole (more than one: again)")
    s.add_argument("--out", required=True)
    s.add_argument("--variants", type=int, default=3, help="how many ways each plan is told: with other names, and less that it had no use for")
    s.add_argument("--each", type=int, default=2, help="runs of one request, at most")
    s.add_argument("--valid", type=float, default=0.06, help="the share of requests kept to check with")
    s.add_argument("--app")
    s = sub.add_parser("show")
    s.add_argument("folder")
    s.add_argument("--n", type=int, default=20)
    s.add_argument("--kind", choices=KINDS)
    s.add_argument("--seed", type=int, default=1)
    s = sub.add_parser("check")
    s.add_argument("folder")
    a = p.parse_args()
    try:
        {"collect": collect, "show": show, "check": check}[a.do](a)
    except Wrong as e:
        sys.exit(str(e))


if __name__ == "__main__":
    main()
