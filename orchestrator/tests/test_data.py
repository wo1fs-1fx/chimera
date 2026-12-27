import contextlib
import io
import json
import os
import tempfile
import unittest

from tests.standins import ALONE, App, Model, program
import asks
import chimera
import data
import measure

MINUTES = "# Rowing club\n\nThe shed is painted on Friday by Ada. Tea is on Bo. The boats go in on the 4th.\n"


def run(module, *args):
    out, was = io.StringIO(), module.sys.argv
    module.sys.argv = [module.__name__ + ".py", *map(str, args)]
    try:
        with contextlib.redirect_stdout(out):
            module.main()
    finally:
        module.sys.argv = was
    return out.getvalue()


def talk(answer="{}", request="Make a table of six kites.", more=()):
    return {"messages": [{"role": "system", "content": "s"}, {"role": "user", "content": "computers\n\n# The request\n" + request}, *more, {"role": "assistant", "content": answer}]}


class Forms(unittest.TestCase):
    def test_every_shape_and_subject_comes_up(self):
        got = asks.jobs(10_000)
        self.assertEqual(len(got), 32 * 110)
        self.assertEqual(len({j["id"] for j in got}), len(got))
        self.assertEqual(asks.jobs(50), got[:50])
        self.assertEqual(len({(j["shape"]["what"], j["subject"]) for j in got}), len(got))

    def test_what_a_teacher_gets_wrong(self):
        shapes = {s: next(j for j in asks.jobs(32) if s in j["shape"]["what"]) for s in ("a question about a text", "a page that lays out", "a simple 2D game")}
        good = {"request": "Lay out rules.md as rules.html.", "files": {"rules.md": "# x"}, "gives": ["rules.html"], "result": [{"kind": "page"}, {"kind": "has", "words": ["x"]}]}
        q, files = asks.request_of(shapes["a page that lays out"], good)
        self.assertEqual((q["files"], files), (["rules.md"], {"rules.md": "# x"}))
        for change, says in (({"request": ""}, "no \"request\""), ({"files": {}}, "comes with one file"), ({"files": {"rules.csv": "a"}}, "rules.csv"), ({"gives": ["Rules.html"]}, "small letters"), ({"gives": ["a/b.html"]}, "small letters"),
                             ({"gives": ["other.html"]}, "doesn't name other.html"), ({"result": [{"kind": "page"}]}, "two to four"), ({"result": "x"}, "a list of checks"), ({"request": "rules.md rules.html " + "word " * 150}, "too long")):
            with self.assertRaises(ValueError) as e:
                asks.request_of(shapes["a page that lays out"], {**good, **change})
            self.assertIn(says, str(e.exception))
        with self.assertRaises(ValueError) as e:
            asks.request_of(shapes["a question about a text"], good)
        self.assertIn("its answer is words", str(e.exception))
        with self.assertRaises(ValueError) as e:
            asks.request_of(shapes["a simple 2D game"], good)
        self.assertIn("comes with no file", str(e.exception))
        self.assertEqual(asks.read('<think>{"no": 1}</think>Here:\n```json\n{"a": "line\none"}\n```'), {"a": "line\none"})
        with self.assertRaises(ValueError):
            asks.read("I'd rather not")
        a = asks.Alike()
        a.add("one", "Make a page about the night trains of the north with a table of their times.")
        self.assertEqual(a.to("Please make a page about the night trains of the north with a table of times"), "one")
        self.assertEqual(a.to("Which owls hunt by day? One line does."), "")

    def test_what_cant_be_trained_on(self):
        tests = data.Tests()
        self.assertEqual(data.wrong_with(talk(), tests, []), "")
        with open(os.path.join(chimera.HERE, "requests.json"), encoding="utf-8") as f:
            theirs = json.load(f)
        for example, says in ((talk(""), "ends in an answer"), ({"messages": talk()["messages"][1:]}, "ends in an answer"), (talk("<think></think>{}"), "own mark in it: <think>"), (talk(request="What does <|im_end|> do?"), "own mark in it: <|im_end|>"), (talk("As Claude, I"), "speaks of Claude"),
                              (talk(request=theirs["requests"][0]["request"]), "a test request in it: page-01"), (talk(request="What's 17% of 2,340?"), "a test request in it: simple-01"), (talk(request=theirs["canary"]), "canary"),
                              (talk("see /Users/robin/x"), "a home folder"), (talk(request="mail robin@mail.net"), "an e-mail address"), (talk("Say hello to Wilhelmina."), "private.txt")):
            self.assertIn(says, data.wrong_with(example, tests, ["wilhelmina"]))

    def test_which_runs_teach(self):
        good = {"how": {"lead": "orchestra", "model": "kimi-k3.1"}, "by": "kimi-k3.1", "set": "asks", "file": "x.json", "worked": True, "right": True, "judged": [], "plan": '{"title": "x", "pieces": []}', "alone": None}
        self.assertEqual(data.why_not(good), "")
        for change, says in (({"how": {"lead": "alone", "model": "x"}}, "nothing was planned"), ({"how": {"lead": "orchestra", "model": "claude-opus"}}, "Claude"), ({"by": "claude"}, "Claude"), ({"by": ""}, "who wrote them"), ({"set": "held-out"}, "test request"),
                             ({"file": None}, "wasn't kept"), ({"worked": False}, "didn't work"), ({"right": False}, "right"), ({"judged": ["x"]}, "calls for"), ({"plan": ALONE}, "alone")):
            self.assertIn(says, data.why_not({**good, **change}))
        self.assertEqual(data.why_not({**good, "plan": ALONE, "alone": True}), "")


class TheWholeWay(unittest.TestCase):
    def test_from_a_teacher_to_what_is_trained_on(self):
        """Requests a teacher writes are done by a real Chimera, and what worked becomes examples."""
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        was, work, jobs = measure.RESULTS, chimera.WORK, asks.jobs
        measure.RESULTS, chimera.WORK = os.path.join(d.name, "results"), d.name
        asks.jobs = lambda n, seed: [j for j in jobs(32) if "a question about a text" in j["shape"]["what"] or "written anew" in j["shape"]["what"]][:n]

        def back():
            measure.RESULTS, chimera.WORK, asks.jobs = was, work, jobs
        self.addCleanup(back)
        tries = []

        def say(talk, body):
            last = talk[-1]["content"]
            if talk[0]["content"] == asks.SYSTEM:
                tries.append(last)
                if "written anew" in talk[1]["content"]:
                    return json.dumps({"request": "Write minutes.md anew for parents (parents.md) and for the town (town.md).", "files": {"minutes.md": MINUTES}, "gives": ["parents.md", "town.md"],
                                       "result": [{"kind": "has", "file": "town.md", "words": ["Friday"]}, {"kind": "has", "file": "parents.md", "words": ["Ada"]}]})
                kind = "nothing" if len(talk) < 3 else "has"
                return "Sure!\n" + json.dumps({"request": "Who paints the shed, going by minutes.md?", "files": {"minutes.md": MINUTES}, "gives": [], "result": [{"kind": kind, "words": ["Ada"]}, {"kind": "length", "max": 30}]})
            if "Who paints the shed, going by minutes.md?" in last:
                return ALONE if "# The request\n" in last else "Ada does, on Friday."
            if "# The request\n" in last:
                return '{"title": "Two", "pieces": [{"id": "read", "by": "tool", "tool": "read_minutes", "args": {"path": "minutes.md"}}]}'
            if len(talk) == 4 and "tools" not in body and talk[2]["content"].startswith('{"title": "Two"') and "read_minutes" in talk[2]["content"]:
                return ('{"title": "Two", "pieces": [{"id": "read", "by": "tool", "tool": "read_file", "args": {"path": "minutes.md"}, "checks": [{"kind": "length", "min": 5}]}],'
                        ' "build": {"makes": ["parents.md", "town.md"], "checks": [{"kind": "has", "words": ["Friday"]}]}}')
            if "tools" not in body:
                return "Write parents.md and town.md, each with Friday and Ada in it."
            n = sum(m["role"] == "tool" for m in talk)
            if n < 2:
                return {"tool_calls": [{"function": {"name": "write_file", "arguments": {"path": ("parents.md", "town.md")[n], "content": "Ada paints the shed on Friday.\n"}}}]}
            return "Both are there."
        out = os.path.join(d.name, "asks")
        with Model(say) as m, App(program(), m) as app:
            said = run(asks, "--by", "kimi-k3.1", "--url", m.url, "--model", "lead:9b", "--n", 2, "--out", out, "--app", program())
            self.assertIn("2 requests in", said)
            self.assertEqual(len(tries), 3)
            self.assertIn('there\'s no check "nothing"', tries[1])
            self.assertIn("2 requests in", run(asks, "--by", "kimi-k3.1", "--url", m.url, "--model", "lead:9b", "--n", 2, "--out", out, "--app", program()))
            self.assertEqual(len(tries), 3)
            with self.assertRaises(SystemExit):
                run(asks, "--by", "claude-opus", "--url", m.url, "--out", out)
            with self.assertRaises(SystemExit):
                run(asks, "--by", "another", "--url", m.url, "--out", out, "--app", program())
            run(measure, "whole", "--as", "kimi", "--port", app.url.rsplit(":", 1)[1], "--set", os.path.join(out, "asks.json"), "--model", "lead:9b", "--work", os.path.join(d.name, "work"), "--app", program())
            rows = measure.rows_of("kimi", "whole").rows
            self.assertEqual([(r["right"], r["worked"], r["judged"], r["by"], r["alone"]) for r in rows], [(True, True, [], "kimi-k3.1", True), (True, True, [], "kimi-k3.1", None)], rows)
            folder = os.path.join(d.name, "data")
            args = ("collect", "--from", "kimi", "--out", folder, "--app", program())
            said = run(data, *args)
            self.assertIn("8 examples of 2 requests, out of 2 runs", said)
            self.assertIn("| plan | 6 | 6 |\n| again | 1 | 1 |\n| build | 1 | 1 |", said)
            self.assertIn("nothing wrong with it", run(data, "check", folder))
            shown = run(data, "show", folder, "--n", 20)
            self.assertEqual(shown.count("**Learns to answer:**"), 8)
            sides = {side: data.read(folder, side) for side in ("train", "valid")}
            everything = sides["train"] + sides["valid"]
            self.assertEqual({len({tuple(x["of"]) for x in s}) for s in sides.values()}, {1})
            self.assertNotIn("Studio", json.dumps(everything))
            again = next(x for x in everything if x["kind"] == "again")["messages"]
            self.assertEqual([m["role"] for m in again], ["system", "user", "assistant", "user", "assistant"])
            self.assertIn("there's no tool", again[3]["content"])
            plans = {x["messages"][-1]["content"] for x in everything if x["kind"] == "plan"}
            self.assertEqual(len(plans), 2)
            self.assertIn(again[-1]["content"], plans)
            # one that somebody read and found bad stays out, and a file that was changed is noticed
            with open(os.path.join(folder, "dropped.txt"), "w") as f:
                f.write(again and next(x for x in everything if x["kind"] == "build")["id"] + " it's dull\n")
            self.assertIn("7 examples", run(data, *args))
            with open(os.path.join(folder, "train.jsonl"), "a") as f:
                f.write("{}\n")
            with self.assertRaises(SystemExit):
                run(data, "check", folder)


if __name__ == "__main__":
    unittest.main()
