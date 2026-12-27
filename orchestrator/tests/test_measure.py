import contextlib
import io
import json
import os
import random
import tempfile
import unittest

from tests.standins import ALONE, App, Model, program
import chimera
import measure

HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def run(*args):
    """A command, and what it says."""
    out, was = io.StringIO(), measure.sys.argv
    measure.sys.argv = ["measure.py", *map(str, args)]
    try:
        with contextlib.redirect_stdout(out):
            measure.main()
    finally:
        measure.sys.argv = was
    return out.getvalue()


class Case(unittest.TestCase):
    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.dir, was = d.name, measure.RESULTS
        measure.RESULTS = os.path.join(d.name, "results")
        self.addCleanup(lambda: setattr(measure, "RESULTS", was))


class Plans(Case):
    def test_a_model_is_measured_and_goes_on_where_it_was(self):
        """A bad plan is told what's wrong and gets another try; what's there already isn't asked again."""
        def say(talk, body):
            if talk[-1]["content"].endswith("Write a haiku about a lighthouse in fog.") or len(talk) > 2:
                return ALONE
            return '{"pieces": [{"id": "a", "by": "job", "prompt": "x", "makes": "a.md"}]}'
        requests = {"requests": [
            {"id": "a-1", "group": "simple", "request": "Write a haiku about a lighthouse in fog.", "plan": {"alone": True}, "result": [{"kind": "length", "min": 5}]},
            {"id": "a-2", "group": "page", "request": "Make a page.", "plan": {"alone": False}, "result": [{"kind": "length", "min": 5}]}]}
        path = os.path.join(self.dir, "mine.json")
        with open(path, "w") as f:
            json.dump(requests, f)
        with Model(say) as m:
            args = ("plans", "--as", "one", "--url", m.url, "--model", "lead:9b", "--set", path, "--app", program())
            said = run(*args, "--runs", 1)
            self.assertIn("| one | 2 | 2 | 50%", said)
            self.assertIn("- a-2 (1): it does alone what needs", said)
            self.assertEqual(len(m.asked), 3)
            self.assertEqual([m.asked[0][k] for k in ("model", "think", "stream")], ["lead:9b", False, True])
            self.assertEqual(m.asked[0]["options"], {"num_ctx": 32768, "num_predict": 6000})
            self.assertEqual(len(m.asked[2]["messages"]), 4)
            run(*args, "--runs", 2)
            self.assertEqual(len(m.asked), 6)
            rows = measure.rows_of("one", "plans").rows
            self.assertEqual([(r["id"], r["run"], r["first"], r["good"], len(r["tries"])) for r in rows], [("a-1", 1, True, True, 1), ("a-2", 1, False, False, 2), ("a-1", 2, True, True, 1), ("a-2", 2, False, False, 2)])
            with self.assertRaises(SystemExit) as e:
                run(*args, "--thinking", "on")
            self.assertIn("another way before", str(e.exception))

    def test_a_server_like_openais(self):
        with Model(lambda talk, body: {"content": ALONE, "why": "length" if body["max_tokens"] < 7000 else "stop"}, ollama=False) as m:
            s = chimera.Server(m.url + "/v1", "k3", "high")
            self.assertFalse(s.ollama)
            got = s.ask([{"role": "user", "content": "hi"}], 6000)
            self.assertEqual((got["text"], got["cut"], got["tokens"]), (ALONE, False, len(ALONE) // 4))
            self.assertEqual({k: m.asked[0][k] for k in ("model", "max_tokens", "chat_template_kwargs", "reasoning_effort")},
                             {"model": "k3", "max_tokens": 18000, "chat_template_kwargs": {"enable_thinking": True}, "reasoning_effort": "high"})
            self.assertTrue(chimera.Server(m.url).ask([{"role": "user", "content": "hi"}], 6000)["cut"])
            self.assertNotIn("reasoning_effort", m.asked[1])

    def test_a_server_that_breaks_isnt_a_models_miss(self):
        with Model(lambda *_: ALONE, breaks=1) as m:
            said = run("plans", "--as", "two", "--url", m.url, "--model", "lead:9b", "--only", "simple", "--runs", 1, "--app", program())
            self.assertIn("in the middle of an answer", said)
            self.assertEqual(len(measure.rows_of("two", "plans").rows), 3)
            m.breaks = 99
            with self.assertRaises(SystemExit) as e:
                run("plans", "--as", "two", "--url", m.url, "--model", "lead:9b", "--runs", 1, "--app", program())
            self.assertIn("too often in a row", str(e.exception))
        with self.assertRaises(SystemExit) as e:
            run("plans", "--as", "two", "--url", m.url, "--only", "nothing", "--app", program())
        self.assertTrue(str(e.exception))


class Whole(Case):
    def test_a_request_from_start_to_end(self):
        """The whole way through a real Chimera: the plan, a piece, its checks, the build and what came of it."""
        def say(talk, body):
            last = talk[-1]["content"]
            if "# The request\n" in last:
                return ('{"title": "Minutes", "pieces": [{"id": "read", "by": "tool", "tool": "read_file", "args": {"path": "harbor-minutes.md"}, "uses": ["harbor-minutes.md"], "checks": [{"kind": "length", "min": 5}]}],'
                        ' "build": {"makes": ["short.md"], "checks": [{"kind": "has", "words": ["ferry"]}]}}')
            if "tools" not in body:
                return "Write short.md: what the minutes say, in one line, with the word ferry."
            if talk[-1]["role"] != "tool":
                return {"tool_calls": [{"function": {"name": "write_file", "arguments": {"path": "short.md", "content": "The ferry was talked about.\n"}}}]}
            return "It's in short.md."
        requests = {"requests": [{"id": "t-1", "group": "text", "request": "Sum up harbor-minutes.md in short.md.", "files": ["harbor-minutes.md"], "plan": {"most": 2, "never": ["job"]}, "gives": ["short.md"],
                                  "result": [{"kind": "has", "words": ["ferry"]}, {"kind": "length", "max": 20}]}]}
        path = os.path.join(self.dir, "mine.json")
        with open(path, "w") as f:
            json.dump(requests, f)
        os.symlink(os.path.join(HERE, "files"), os.path.join(self.dir, "files"))
        with Model(say) as m, App(program(), m) as app:
            app("POST", "/api/chat-groups", {"name": "Tests"})
            args = ("--port", app.url.rsplit(":", 1)[1], "--set", path, "--model", "lead:9b", "--group", "Tests", "--work", os.path.join(self.dir, "work"), "--app", program())
            said = run("whole", "--as", "three", *args)
            row = measure.rows_of("three", "whole").rows[0]
            self.assertTrue(row["right"], (row, [b["messages"][-1]["content"][:300] for b in m.asked]))
            self.assertIn("| three | 1 | 1 | 100%", said)
            self.assertEqual([row[k] for k in ("worked", "judged", "pieces", "done", "rounds", "ended", "plans")], [True, [], 1, 1, 1, "done", 1])
            self.assertGreaterEqual(row["words"], 2)
            session, _ = app.last(row["chat"])
            self.assertEqual((session["title"], session["group"]), ("three: t-1, 1", app.group("Tests")))
            with open(row["file"]) as f:
                self.assertEqual(json.load(f)["model"], "lead:9b")
            # the same by itself, and a second start has nothing left to do
            run("whole", "--as", "four", "--lead", "alone", *args)
            row = measure.rows_of("four", "whole").rows[0]
            self.assertTrue(row["right"], row)
            self.assertNotIn("worked", row)
            asked = len(m.asked)
            self.assertIn("0 requests to do, 1 done already", run("whole", "--as", "four", "--lead", "alone", *args))
            self.assertEqual(len(m.asked), asked)
            self.assertIn("| three | 1 | 1 | 100% (21% to 100%) | 100%", run("report", "four", "three"))


class Sets(unittest.TestCase):
    def test_what_judges_a_result_is_there(self):
        named = [measure.script_of(q) for s in ("requests", "held-out") for q in chimera.Requests(s).list if q.get("script")]
        self.assertTrue(len(named) > 3 and all(map(os.path.isfile, named)), named)


class Numbers(unittest.TestCase):
    def test_shares_and_differences(self):
        self.assertEqual(tuple(round(x, 3) for x in measure.between(0.5, 10)), (0.237, 0.763))
        self.assertEqual(measure.between(1.0, 15)[1], 1.0)
        rows = lambda good: [{"set": "s", "id": str(i), "run": n, "good": g} for i, g in enumerate(good) for n in (1, 2)]
        self.assertEqual(measure.share(rows([1, 0]) + [{"set": "s", "id": "1", "run": 3, "good": 1}], "good"), {("s", "0"): 1.0, ("s", "1"): 1 / 3})
        d, low, high, both = measure.compared(rows([0] * 12 + [1] * 3), rows([1] * 15), "good")
        self.assertEqual((round(d, 2), low > 0.4, both), (0.8, True, 15))
        dice = random.Random(3)
        same = [measure.compared(rows([dice.random() < 0.6 for _ in range(30)]), rows([dice.random() < 0.6 for _ in range(30)]), "good", 800) for _ in range(120)]
        wrong = sum(low > 0 or high < 0 for _, low, high, _ in same)
        self.assertLess(wrong, 16, "two that are the same are called different too often")

    def test_the_files_in_a_long_tasks_answer(self):
        answer = "Here it is.\n\n**roman.py**\n```python\nprint(1)\n```\n\nand the page:\n```html\n<p>short</p>\n```\n```html\n<!-- index.html -->\n<p>x</p>\n```\n"
        self.assertEqual(measure.files_in(answer, ["roman.py", "index.html"]), {"roman.py": "print(1)\n", "index.html": "<!-- index.html -->\n<p>x</p>\n"})
        self.assertEqual(measure.files_in("```python\na\n```\nor\n```python\nabc\n```", ["x.py"]), {"x.py": "abc\n"})
        self.assertEqual(measure.files_in("no code", ["x.py"]), {})

    def test_a_file_of_rows_that_was_cut_off(self):
        with tempfile.TemporaryDirectory() as d:
            p = os.path.join(d, "x", "rows.jsonl")
            chimera.Rows(p).add({"a": 1})
            with open(p, "a") as f:
                f.write('{"a": 2')
            r = chimera.Rows(p)
            r.add({"a": 3})
            self.assertEqual(chimera.Rows(p).rows, [{"a": 1}, {"a": 3}])
            with open(p, "a") as f:
                f.write("x\n{}\n")
            with self.assertRaises(chimera.Wrong):
                chimera.Rows(p)


if __name__ == "__main__":
    unittest.main()
