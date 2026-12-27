#!/usr/bin/env python3
"""A copy of Chimera whose orchestrator is on, to try it with real models beside the Chimera that's in use.

    python3 trial.py --as first --model qwen4:q8 --only simple-04,page-02
    python3 trial.py --as first --model qwen4:q8 --on "Attic,Laptop" --only text-03,page-01
    python3 trial.py --as first --model qwen4:q8 --on Attic --by-hand

It uses the models of this computer's Ollama, and has a folder of its own for its chats and settings, .work/trials/<name>/.
measure.py has it do the requests, one after another; its chats can be watched at the address it says, and with --by-hand it
stays there to be tried, until Ctrl-C. Nobody is asked anything meanwhile: a question a reply has for the person gets a no.

Without --on it has this computer alone. With --on it goes into the network of the Chimera that's running here: it's one more
computer on the Network page there, called "Orchestrator trial", that lends nothing. It asks the computers named and no
others, and neither knows of those nor could ask them. When it's over it leaves the network and ends, also when it's stopped,
when something goes wrong or when this program is killed.

Ask first whoever works on those computers: it takes their graphics chips, and this one's. On a Mac or Linux."""
import argparse
import contextlib
import fcntl
import json
import os
import signal
import subprocess
import sys
import tempfile
import time

import chimera
import measure
from chimera import Wrong

NAME = "Orchestrator trial"  # in the network. Its id is always the same, so a second trial isn't a second computer there

# Ends the copy when this program is gone without having done so: it's held by a pipe, which closes then.
WATCH = """import os, signal, sys, time, urllib.request
url, pid = sys.argv[1], int(sys.argv[2])
if sys.stdin.buffer.read(4):
    sys.exit()
try:
    urllib.request.urlopen(urllib.request.Request(url + "/api/network/leave", b"{}", {"X-Chimera": "1", "Content-Type": "application/json"}), timeout=10).read()
except OSError:
    pass
for s, tries in ((signal.SIGTERM, 40), (signal.SIGKILL, 1)):
    for n in range(tries):
        try:
            os.kill(pid, 0 if n else s)
        except ProcessLookupError:
            sys.exit()
        time.sleep(0.5)
"""


class Trial:
    """The copy: with Trial(…) as run, run is asked as the one that's in use would be."""

    def __init__(self, program, folder, ollama, on=(), beside=None):
        self.on, self.port, self.data = [n for n in on if n], chimera.free_port(), os.path.join(folder, "data")
        self.run, self.beside = chimera.Running(self.port), chimera.Running(beside)
        self.joined, self.process, self.watch, self.tmp = False, None, None, None
        self.network = self.asked_in() if self.on else None
        home = os.path.join(folder, "home")
        os.makedirs(home, exist_ok=True)
        os.makedirs(self.data, exist_ok=True)
        # What a first start asks a person is answered, and what a Chimera does by itself is off: it lends nothing, hosts
        # nothing and helps nobody. It looks things up in the web if the one in use may.
        with open(os.path.join(self.data, "config.json"), "w", encoding="utf-8") as f:
            json.dump({"device_id": "orchestrator-trial", "device_name": NAME, "owner": (self.network or {}).get("owner") or "Trial", "setup_done": True, "defaults_applied": True, "plugins_init": True,
                       "auto_join": False, "auto_help_init": True, "auto_help": False, "connect_on_launch": False, "check_results_init": True, "check_results": True,
                       "web_off": bool((self.network or {}).get("web_off")), "orchestrator": True}, f)
        self.args = [program, "--data-dir", self.data, "--ui-port", str(self.port), "--no-open", "--ollama", ollama]
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("CHIMERA_") and k != "OLLAMA_HOST"}
        self.env.update(HOME=home, CHIMERA_NO_AUTOPOOL="1", CHIMERA_NO_BUILTIN_OLLAMA="1", CHIMERA_NO_DAEMON="1", CHIMERA_TEST_QUIET="1", CHIMERA_TRIAL_ON=",".join(self.on))
        self.log = os.path.join(folder, "chimera.log")

    def asked_in(self):
        """What it takes to get into the network of the Chimera that's in use, which has to be its host."""
        state = self.beside("GET", "/api/state")
        host, mine = state.get("hosting") or {}, state.get("settings") or {}
        if not host.get("enabled") or not host.get("invite"):
            raise Wrong(f"the Chimera at {self.beside.url} isn't the host of its network: start this on the computer that is")
        return {"address": f"127.0.0.1:{host['port']}", "invite": host["invite"], "owner": mine.get("owner") or "", "web_off": not (mine.get("web_search") or {}).get("on", True)}

    def __enter__(self):
        try:
            self.start()
        except BaseException:
            self.end()
            raise
        return self.run

    def __exit__(self, *_):
        self.end()

    def start(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="orch-")  # a short path: a hidden Chrome keeps a socket in it
        self.env["TMPDIR"] = self.tmp.name
        # A session of its own: Ctrl-C is for this program, which then lets the copy leave first.
        with open(self.log, "ab") as out:
            self.process = subprocess.Popen(self.args, env=self.env, stdin=subprocess.DEVNULL, stdout=out, stderr=out, start_new_session=True)
        self.watch = subprocess.Popen([sys.executable, "-c", WATCH, self.run.url, str(self.process.pid)], stdin=subprocess.PIPE, start_new_session=True)
        self.wait(60, lambda s: (s.get("ollama") or {}).get("models"), "it didn't start, or its Ollama has no models")
        if not self.network:
            return
        self.joined = True
        self.run("POST", "/api/network/join", {k: self.network[k] for k in ("address", "invite", "owner")} | {"device_name": NAME})
        want = {n.casefold(): n for n in self.on}
        there = lambda s: {d["name"].casefold(): d for d in (s.get("network") or {}).get("devices") or []}
        self.wait(20, there, "it's in the network, and hears nothing of it")
        try:
            self.wait(3, lambda s: all(there(s).get(n, {}).get("lending") for n in want), "")
        except Wrong:
            seen = there(self.run("GET", "/api/state"))
            raise Wrong("; ".join(f"{name} " + ("doesn't lend right now" if n in seen else "isn't in the network") for n, name in want.items() if not seen.get(n, {}).get("lending"))) from None

    def wait(self, secs, good, else_say):
        until, state = time.time() + secs, None
        while time.time() < until and self.process.poll() is None:
            with contextlib.suppress(Wrong, ValueError):
                state = self.run("GET", "/api/state")
                if good(state):
                    return state
            time.sleep(0.25)
        raise Wrong(f"{else_say} ({self.log})")

    def end(self):
        """Out of the network and ended, whatever the state it's in."""
        was = [(s, signal.signal(s, signal.SIG_IGN)) for s in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP)]  # this has to come to its end
        try:
            if self.joined:
                with contextlib.suppress(Wrong, ValueError):
                    self.run("POST", "/api/network/leave", {})
            if self.process:
                self.process.terminate()
                try:
                    self.process.wait(20)
                except subprocess.TimeoutExpired:
                    self.process.kill()
                    self.process.wait()
            if self.watch:
                self.watch.communicate(b"over")
            if self.tmp:
                with contextlib.suppress(OSError):
                    self.tmp.cleanup()
            if self.joined and self.still_there():
                print(f"“{NAME}” is still on the Network page of {self.beside.url}: it couldn't leave by itself. Remove it there.", file=sys.stderr)
        finally:
            self.joined, self.process, self.watch, self.tmp = False, None, None, None
            for s, f in was:
                signal.signal(s, f)

    def still_there(self):
        with contextlib.suppress(Wrong, ValueError):
            for _ in range(24):  # it hears of its network every few seconds
                if all(d.get("name") != NAME for d in (self.beside("GET", "/api/state").get("network") or {}).get("devices") or []):
                    return False
                time.sleep(0.5)
        return True


@contextlib.contextmanager
def only_one():
    """One trial at a time: two would be the same computer in the network. The lock goes with this program, however it ends."""
    os.makedirs(os.path.join(chimera.WORK, "trials"), exist_ok=True)
    with open(os.path.join(chimera.WORK, "trials", "lock"), "w") as f:
        try:
            fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError:
            raise Wrong("another trial is on: one at a time") from None
        yield


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--as", dest="name", required=True, type=chimera.label, help="what this trial is called in the results")
    p.add_argument("--model", required=True, help="the model that leads: one in this computer's Ollama")
    p.add_argument("--on", default="", help="the computers it may ask, by their names in Chimera, with commas between them")
    p.add_argument("--only", help="groups or ids of requests, with commas")
    p.add_argument("--set", default="requests", help="requests, held-out, or a file of requests")
    p.add_argument("--by-hand", action="store_true", help="do no requests: leave it on until Ctrl-C")
    p.add_argument("--lead", choices=("orchestra", "alone"), default="orchestra", help="alone: the same model with its tools and without a plan, to compare with (give it another --as)")
    p.add_argument("--thinking", default="off", help='off, on, a level, or "" to leave it to the model')
    p.add_argument("--minutes", type=float, default=45, help="a reply that takes longer is stopped")
    p.add_argument("--ollama", default="http://127.0.0.1:11434")
    p.add_argument("--port", type=int, help="the port of the Chimera that's in use (7470)")
    p.add_argument("--app", help="Chimera's program, built with -tags orchestra (else it's built from ../app)")
    a = p.parse_args(argv)
    for s in (signal.SIGTERM, signal.SIGHUP):
        signal.signal(s, lambda *_: sys.exit("stopped: the same command goes on from here"))
    signal.signal(signal.SIGINT, signal.default_int_handler)  # a shell has what it starts in the background ignore Ctrl-C
    folder = os.path.join(chimera.WORK, "trials", a.name)
    try:
        app = chimera.binary(a.app)
        if "trial build" not in subprocess.run([app, "--version"], capture_output=True, text=True).stdout:  # (build_stamp.go)
            raise Wrong(f"{app} is a release, which has the orchestrator locked and sees its whole network: leave --app out, or name one built with -tags orchestra")
        with only_one(), Trial(app, folder, a.ollama, [n.strip() for n in a.on.split(",")], a.port) as run:
            print(f"{NAME} is at {run.url}, " + (f"with {a.on}" if a.on else "with this computer alone"), flush=True)
            if a.by_hand:
                print("Ctrl-C ends it", flush=True)
                while True:
                    time.sleep(1)
            measure.main(["whole", "--as", a.name, "--model", a.model, "--lead", a.lead, "--set", a.set, "--thinking", a.thinking, "--minutes", str(a.minutes), "--port", run.url.rsplit(":", 1)[1], "--app", app,
                          "--nobody", "--eyes", a.ollama, "--work", os.path.join(folder, "made")] + (["--only", a.only] if a.only else []))
    except Wrong as e:
        sys.exit(str(e))
    except KeyboardInterrupt:
        sys.exit("ended" if a.by_hand else "stopped: the same command goes on from here")


if __name__ == "__main__":
    main()
