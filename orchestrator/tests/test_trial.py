"""A trial in a made-up network of three computers, all of them here: Studio is its host, Attic and Laptop lend it a stand-in
model each, and the trial may ask only Attic."""
import contextlib
import io
import json
import os
import signal
import subprocess
import sys
import tempfile
import time
import unittest

from tests.standins import App, Model, program, release
import chimera
import measure
import trial

HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PLAN = ('{"title": "Two haikus", "pieces": [{"id": "fog", "by": "job", "prompt": "Write a haiku about fog.", "makes": "fog.md", "checks": [{"kind": "length", "min": 3}]},'
        ' {"id": "rain", "by": "job", "prompt": "Write a haiku about rain.", "makes": "rain.md", "checks": [{"kind": "length", "min": 3}]}],'
        ' "build": {"makes": ["both.md"], "checks": [{"kind": "has", "words": ["fog"]}]}}')


def lead(talk, body):
    """The model that leads."""
    if "# The request\n" in talk[-1]["content"]:
        return PLAN
    if "tools" not in body:
        return "Write both.md: the two haikus, one under the other, with the word fog."
    if talk[-1]["role"] != "tool":
        return {"tool_calls": [{"function": {"name": "run_command", "arguments": {"command": "touch asked.txt"}}}]}  # which the person is asked about
    if "run_command" in json.dumps(talk[-2]):
        return {"tool_calls": [{"function": {"name": "write_file", "arguments": {"path": "both.md", "content": "Fog on the harbor.\n\nRain on the roof.\n"}}}]}
    return "Both are in both.md."


def alive(pid):
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False


def within(secs, good):
    until = time.time() + secs
    while time.time() < until:
        with contextlib.suppress(chimera.Wrong):
            if good():
                return True
        time.sleep(0.2)
    return False


class Net(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        """The network, of Chimeras as they're released."""
        program()  # built before a test has a folder of its own for such things
        enter = cls.enterClassContext
        cls.leads, cls.attic, cls.laptop = enter(Model(lead)), enter(Model(lambda *_: "Grey over the pier.")), enter(Model(lambda *_: "Nobody asked for this."))
        cls.studio = enter(App(release(), cls.leads))
        cls.studio("POST", "/api/network/host", {"enabled": True, "owner": "Robin", "device_name": "Studio", "name": "Pier 9"})
        host = cls.studio("GET", "/api/state")["hosting"]
        for name, model in (("Attic", cls.attic), ("Laptop", cls.laptop)):
            run = enter(App(release(), model, name))
            run("POST", "/api/network/join", {"address": f"127.0.0.1:{host['port']}", "invite": host["invite"], "owner": "Robin", "device_name": name})
            run("POST", "/api/connect")
        if not within(20, lambda: {d["name"] for d in cls.devices() if d["lending"]} == {"Attic", "Laptop"}):
            raise AssertionError(cls.devices())
        cls.port = cls.studio.url.rsplit(":", 1)[1]

    @classmethod
    def devices(cls):
        return cls.studio("GET", "/api/state")["network"]["devices"]

    def setUp(self):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        self.dir = d.name
        for m, k, v in ((measure, "RESULTS", os.path.join(d.name, "results")), (chimera, "WORK", d.name)):
            self.addCleanup(setattr, m, k, getattr(m, k))
            setattr(m, k, v)

    def do(self, *args):
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            trial.main(["--as", "first", "--model", "lead:9b", "--ollama", self.leads.url, "--port", self.port, "--app", program(), *args])
        return out.getvalue() + err.getvalue()

    def gone(self):
        return all(d["name"] != trial.NAME for d in self.devices())

    def test_a_request_with_another_computer(self):
        """The pieces go to the computer that was named. The other isn't even heard of, and the network is as it was."""
        requests = {"requests": [{"id": "t-1", "group": "text", "request": "Two haikus, one about fog and one about rain, in both.md.", "plan": {"uses": ["job"]}, "gives": ["both.md"],
                                  "result": [{"kind": "has", "words": ["fog", "rain"]}]}]}
        path = os.path.join(self.dir, "mine.json")
        with open(path, "w") as f:
            json.dump(requests, f)
        said = self.do("--on", "attic", "--set", path)
        row = measure.rows_of("first", "whole").rows[0]
        self.assertTrue(row["right"], (said, row))
        self.assertEqual([row[k] for k in ("worked", "pieces", "done", "ended")], [True, 2, 2, "done"])
        self.assertFalse(os.path.exists(os.path.join(row["folder"], "asked.txt")))  # nobody was there to say yes
        self.assertTrue(any("run_command" in json.dumps(b.get("tools") or "") for b in self.leads.asked))
        self.assertIn("with attic", said)
        self.assertNotIn("Network page", said)
        asked = json.dumps(self.leads.asked)
        self.assertIn("Attic", asked)
        self.assertNotIn("Laptop", asked)
        jobs = lambda m: [b for b in m.asked if "Write a haiku about" in json.dumps(b)]
        self.assertEqual((len(jobs(self.attic)), len(jobs(self.laptop))), (2, 0))
        self.assertTrue(self.gone())

        # The same model by itself, to compare with: nobody else is asked.
        self.do("--as", "alone", "--lead", "alone", "--set", path)
        row = measure.rows_of("alone", "whole").rows[0]
        self.assertEqual((row["how"]["lead"], row["right"], row.get("pieces")), ("alone", True, None), row)
        self.assertEqual(len(jobs(self.attic)), 2)

    def test_what_cant_be_done_is_said(self):
        for args, why in ((("--on", "Attic,Cellar"), "Cellar isn't in the network"), (("--on", "Studio"), "Studio doesn't lend right now"), (("--app", release()), "has the orchestrator locked")):
            with self.assertRaises(SystemExit) as e:
                self.do(*args)
            self.assertIn(why, str(e.exception))
            self.assertTrue(self.gone())

    def test_it_ends_whatever_ends_it(self):
        """Ctrl-C, or this program killed: the copy leaves the network and ends."""
        for how in (signal.SIGINT, signal.SIGTERM, signal.SIGKILL):
            with self.subTest(how.name):
                p = subprocess.Popen([sys.executable, "-u", os.path.join(HERE, "trial.py"), "--as", "by-hand", "--by-hand", "--model", "lead:9b", "--ollama", self.leads.url, "--port", self.port,
                                      "--app", program(), "--on", "Attic"], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, env={**os.environ, "ORCHESTRATOR_WORK": self.dir})
                self.addCleanup(p.stdout.close)
                self.addCleanup(p.stderr.close)
                self.addCleanup(p.kill)
                self.assertIn("Orchestrator trial is at http://127.0.0.1:", p.stdout.readline())
                self.assertTrue(within(20, lambda: not self.gone()))  # the host's page shows it with its next look at the network
                if how == signal.SIGINT:
                    with self.assertRaises(SystemExit) as e:
                        self.do("--on", "Cellar")  # which would end by itself, were it not for the other
                    self.assertIn("one at a time", str(e.exception))
                data = os.path.join(self.dir, "trials", "by-hand", "data")
                copy = [int(line.split(None, 1)[0]) for line in subprocess.run(["ps", "-axww", "-o", "pid=,command="], capture_output=True, text=True).stdout.splitlines() if data in line]
                self.assertTrue(copy)
                p.send_signal(how)
                _, err = p.communicate(timeout=40)
                if how != signal.SIGKILL:
                    self.assertIn("ended" if how == signal.SIGINT else "stopped", err)
                self.assertTrue(within(30, lambda: self.gone() and not any(alive(c) for c in copy)), (self.devices(), copy))


if __name__ == "__main__":
    unittest.main()
