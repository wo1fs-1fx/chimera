#!/usr/bin/env python3
"""Tries updates over the network with real Chimeras, all on this computer:

    python3 tests/updates/run_it.py <a scratch folder> [--port 21200] [--old <a 1.2.0 chimera program>]

It builds a few Chimeras with made-up build times and a key made for this run, starts them as one closed
network (each on a data folder, home folder and ports of its own) and has them update: one that's writing a
reply and lending, then all of them with the host last, while the host is killed in the middle of a download
and another computer is off; then a new build that crashes, one that hangs, the power going while one that's no
good is being tried, one whose finisher is killed, and one during which Chimera is opened again.
A 1.2.0 is in the network too: --old, or built from the commit it was released with. Needs Go. Safe beside a
running Chimera. About two minutes."""
import argparse, hashlib, http.client, json, os, re, shutil, signal, socket, subprocess, sys, threading, time, urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
APP = os.path.join(HERE, "..", "..", "app")
V120 = "5f8673a"  # the last build without updates over the network
SECONDS = "5"     # how long a new build gets to answer, and is watched after that (update_swap.go)
stamp = lambda day: f"2026-12-{day:02d}T10:00:00Z"
OLD, NEW, CRASH, HANG, LAST = (stamp(d) for d in range(1, 6))
CUT = "2026-12-04T12:00:00Z"
SYSTEM = {"darwin": "darwin/arm64", "linux": "linux/amd64", "win32": "windows/amd64"}[sys.platform]

checks = failed = 0


def check(what, ok, more=""):
    global checks, failed
    checks += 1
    failed += not ok
    print(("  ok   " if ok else "  FAIL ") + what + ("" if ok else f"\n         {more}"), flush=True)
    return ok


def wait(what, ok, secs=40):
    end = time.time() + secs
    while time.time() < end:
        try:
            v = ok()
            if v:
                return v
        except (OSError, ValueError, KeyError, http.client.HTTPException):
            pass
        time.sleep(.05)
    check(what, False, f"waited {secs} s")
    return None


def alive(pid):
    try:
        os.kill(pid, 0)
        return True
    except (ProcessLookupError, TypeError):
        return False


def sha(file):
    with open(file, "rb") as f:
        return hashlib.sha256(f.read()).hexdigest()


class SlowOllama(BaseHTTPRequestHandler):
    """An Ollama with one small model, which writes a word every 0.1 s until it's told to end."""
    end = threading.Event()

    def log_message(self, *a): pass

    def send(self, b):
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.end_headers(); self.wfile.write(b)

    def do_GET(self):
        self.send({"/api/version": b'{"version":"0.40.21"}', "/api/ps": b'{"models":[]}',
                   "/api/tags": b'{"models":[{"name":"stub:1b","model":"stub:1b","size":900000000,"digest":"q","details":{"parameter_size":"1.0B"}}]}'}.get(self.path, b"{}"))

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)) or b"{}")
        if self.path == "/api/show":
            return self.send(b'{"capabilities":["completion"],"model_info":{"general.architecture":"x","x.context_length":40960}}')
        if self.path != "/api/chat" or body.get("stream") is False:
            return self.send(b'{"message":{"role":"assistant","content":"{}"},"done":true}')
        self.send_response(200); self.end_headers()
        try:
            for i in range(600):
                if self.end.is_set():
                    break
                self.wfile.write(json.dumps({"message": {"role": "assistant", "content": f"word{i} "}, "done": False}).encode() + b"\n"); self.wfile.flush()
                time.sleep(.1)
            self.wfile.write(b'{"message":{"role":"assistant","content":"the end"},"done":true,"done_reason":"stop","eval_count":5}\n')
        except OSError:
            pass


class SlowLine:
    """A connection to the host that brings at most rate bytes a second. The host's Tailscale address isn't one
    to whoever is behind it: with Tailscale here, they would move over to that."""

    def __init__(self, port, to, rate):
        self.to, self.rate, self.brought = to, rate, 0
        self.s = socket.socket()
        self.s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        self.s.bind(("127.0.0.1", port)); self.s.listen(16)
        threading.Thread(target=self.take, daemon=True).start()

    def take(self):
        while True:
            try:
                a, _ = self.s.accept()
            except OSError:
                return
            try:
                b = socket.create_connection(("127.0.0.1", self.to), 5)
            except OSError:
                a.close()
                continue
            b.settimeout(None)
            threading.Thread(target=self.pump, args=(a, b, False), daemon=True).start()
            threading.Thread(target=self.pump, args=(b, a, True), daemon=True).start()

    def pump(self, a, b, slow):
        try:
            while d := a.recv(1 << 16):
                b.sendall(d.replace(b'"kind":"tailscale"', b'"kind":"elsewhere"') if slow else d)
                if slow:
                    self.brought += len(d)
                    time.sleep(len(d) / self.rate)
        except OSError:
            pass
        for s in (a, b):
            try: s.shutdown(socket.SHUT_RDWR)
            except OSError: pass
            s.close()


class Computer:
    def __init__(self, name, program, port, hub=0, ollama="http://127.0.0.1:1"):
        self.name, self.port, self.pids = name, port, set()
        self.home = os.path.join(WORK, name)
        self.data = os.path.join(self.home, "data")
        self.bin = os.path.join(self.home, "bin")
        os.makedirs(self.bin); os.makedirs(self.data)
        self.program = os.path.join(self.bin, "chimera")
        shutil.copy2(program, self.program)
        self.args = ["--no-open", "--data-dir", self.data, "--ui-port", str(port), "--hub-port", str(hub or port + 5), "--ollama", ollama]
        computers.append(self)
        self.start()

    def open(self):
        """Starts its Chimera. One that runs already is shown then: in a browser, which SHOWS stands in for."""
        env = {k: v for k, v in os.environ.items() if not k.startswith("CHIMERA_") and k not in ("DISPLAY", "WAYLAND_DISPLAY")}
        env.update(HOME=self.home, CHIMERA_NO_AUTOPOOL="1", CHIMERA_TEST_QUIET="1", CHIMERA_TEST_UPDATE_SECONDS=SECONDS,
                   CHIMERA_SYSINFO=os.path.join(WORK, "sysinfo.json"), CHIMERA_CHROME="/nowhere", PATH=SHOWS + os.pathsep + env["PATH"])
        p = subprocess.Popen([self.program] + self.args, env=env, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
        threading.Thread(target=p.wait, daemon=True).start()
        return p

    def start(self):
        self.p = self.open()
        return wait(f"{self.name} starts", lambda: self.get("/api/ping"))

    def shown(self):
        try:
            with open(os.path.join(self.home, "shown")) as f:
                return f.read()
        except OSError:
            return ""

    def call(self, method, path, body=None, secs=10):
        r = urllib.request.Request(f"http://127.0.0.1:{self.port}{path}", None if body is None else json.dumps(body).encode(),
                                   {"X-Chimera": "1", "Content-Type": "application/json"}, method=method)
        try:
            return json.load(urllib.request.urlopen(r, timeout=secs))
        except urllib.error.HTTPError as e:
            return json.load(e)

    def get(self, path): return self.call("GET", path)
    def post(self, path, body=None): return self.call("POST", path, body or {})

    def ping(self):
        try:
            p = self.get("/api/ping")
            self.pids.add(p.get("pid"))
            return p
        except (OSError, ValueError, http.client.HTTPException):
            return {}

    def built(self): return self.ping().get("built", "")

    def updates(self): return self.get("/api/updates")

    def row(self, of): return self.updates().get("rows", {}).get(of.id, {})

    def sees(self, of):
        """Whether its Network page shows another computer as online."""
        return any(d["online"] for d in self.get("/api/state")["network"]["devices"] if d["id"] == of.id)

    def join(self, address, invite):
        got = self.post("/api/network/join", {"address": address, "invite": invite, "owner": "Alex", "device_name": self.name})
        self.id = self.get("/api/state")["device"]["id"]
        return got

    def quit(self):
        pid = self.ping().get("pid")
        try:
            self.post("/api/quit")
        except (OSError, ValueError, http.client.HTTPException):
            pass
        wait(f"{self.name} quits", lambda: not alive(pid), 20)

    def plan(self):
        try:
            with open(os.path.join(self.data, "updates", "plan.json")) as f:
                return json.load(f)
        except (OSError, ValueError):
            return {}


computers = []


def ours():
    """What still runs from the scratch folder: (pid, command)."""
    out = subprocess.run(["ps", "-axww", "-o", "pid=,command="], capture_output=True, text=True).stdout
    return [(int(l.split(None, 1)[0]), l.split(None, 1)[1]) for l in out.splitlines() if WORK in l and "run_it.py" not in l and " ps " not in l]


def build(name, built, key):
    out = os.path.join(BUILDS, name)
    flags = f"-s -w -X main.buildStamp={built} -X main.updateKeyExtra={key}" if built else ""
    subprocess.run(["go", "build", "-trimpath", "-ldflags", flags, "-o", out, "."], cwd=APP, check=True)
    return out


def run(*args):
    p = subprocess.run(args, capture_output=True, text=True)
    return p.returncode, (p.stdout + p.stderr).strip()


def make_update(program, built, name):
    """The folder and the zip that build.sh makes, for this system alone. A Mac's holds an app; where Chimera
    runs as a program without one, as here, only the program is taken from it."""
    folder, zip_ = os.path.join(BUILDS, name), os.path.join(BUILDS, name + ".zip")
    if sys.platform == "darwin":
        app = os.path.join(BUILDS, name + "-app", "Chimera.app")
        os.makedirs(os.path.join(app, "Contents", "MacOS"))
        shutil.copy2(program, os.path.join(app, "Contents", "MacOS", "chimera"))
        shutil.copy2(os.path.join(APP, "packaging", "Info.plist"), os.path.join(app, "Contents", "Info.plist"))
        program = app
    code, said = run(TOOL, "--make-update", KEY, built, folder, zip_, f"{SYSTEM}={program}")
    if code:
        raise SystemExit(said)
    return folder, zip_


def broken(name, built, public, does):
    """A new build that runs when it's asked which one it is, and to put itself in place, and then doesn't."""
    file = os.path.join(BUILDS, name, "chimera")
    os.makedirs(os.path.dirname(file))
    with open(file, "w") as f:
        f.write(f"""#!/bin/sh
# {public}
case "$1" in
--version) echo "chimera {VERSION} built {built}" ;;
--finish-update) exec '{PROGRAMS["new"]}' "$@" ;;
*) {does} ;;
esac
""")
    os.chmod(file, 0o755)
    return make_update(file, built, name + "-update")


def main():
    global TOOL, KEY, VERSION
    t0 = time.time()
    lap = lambda what: print(f"\n{what}  ({time.time() - t0:.0f} s)", flush=True)
    with open(os.path.join(WORK, "sysinfo.json"), "w") as f:
        json.dump({"os": "Linux", "os_version": "test", "arch": "amd64", "chip": "Test CPU", "ram_gb": 64, "cores": 8, "gpus": [{"name": "NVIDIA RTX test", "vram_gb": 24}]}, f)
    os.makedirs(SHOWS)
    for name in ("open", "xdg-open", "google-chrome", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"):
        with open(os.path.join(SHOWS, name), "w") as f:
            f.write('#!/bin/sh\necho "$@" >> "$HOME/shown"\n')
        os.chmod(os.path.join(SHOWS, name), 0o755)

    lap("The builds")
    TOOL, KEY = build("tool", "", ""), os.path.join(BUILDS, "key.txt")
    code, said = run(TOOL, "--update-key", "make", KEY)
    check("a key is made, for its owner alone", code == 0 and os.stat(KEY).st_mode & 0o777 == 0o600, said)
    check("and never over another one", run(TOOL, "--update-key", "make", KEY)[0] == 1)
    public = run(TOOL, "--update-key", "public", KEY)[1]
    for name, built in (("old", OLD), ("new", NEW), ("cut", CUT), ("last", LAST)):
        PROGRAMS[name] = build(name, built, public)
    VERSION = run(PROGRAMS["new"], "--version")[1].split()[1]
    v120 = ARGS.old
    if not v120:
        src = os.path.join(BUILDS, "src-1.2.0")
        os.makedirs(src)
        got = subprocess.run(f"git archive {V120} app | tar -x -C '{src}'", shell=True, cwd=os.path.join(HERE, "..", ".."), capture_output=True)
        if os.path.exists(os.path.join(src, "app", "main.go")):
            v120 = os.path.join(BUILDS, "chimera-1.2.0")
            subprocess.run(["go", "build", "-trimpath", "-ldflags", "-s -w", "-o", v120, "."], cwd=os.path.join(src, "app"), check=True)
        else:
            print("  no 1.2.0 to try: the commit isn't here", got.stderr.decode()[:200])
    folder, zipped = make_update(PROGRAMS["new"], NEW, "new-update")
    crash, _ = broken("crash", CRASH, public, "exit 3")
    hang, _ = broken("hang", HANG, public, "trap '' TERM; sleep 40")
    cut, _ = broken("cut-off", CUT, public, f"exec '{PROGRAMS['cut']}' \"$@\" --ui-port 99999")  # (it stops as it starts: there's no such port)
    last, _ = make_update(PROGRAMS["last"], LAST, "last-update")

    lap("What isn't taken")
    nowhere = os.path.join(WORK, "nowhere")
    add = lambda program, update: run(program, "--add-update", update, "--data-dir", nowhere)
    for what, change, says in (("an update without a signature", lambda d: os.remove(d + "/manifest.sig"), "isn't signed"),
                               ("one with a changed word", lambda d: open(d + "/manifest.json", "ab").write(b" "), "isn't signed"),
                               ("one with a changed file", lambda d: spoil(d), "isn't the one that was signed")):
        bad = os.path.join(BUILDS, "bad")
        shutil.rmtree(bad, ignore_errors=True)
        shutil.copytree(folder, bad)
        change(bad)
        code, said = add(PROGRAMS["old"], bad)
        check(what, code == 1 and says in said, said)
    code, said = add(PROGRAMS["last"], folder)
    check("one that's older than the Chimera that's asked", code == 1 and "that's an older Chimera" in said, said)
    code, said = add(TOOL, folder)
    check("any at all, by a build without a key", code == 1 and "without an update key" in said, said)
    check("and nothing of them stays", not os.path.isdir(nowhere + "/updates") or not [d for d in os.listdir(nowhere + "/updates")])

    lap("The network")
    ollama = ThreadingHTTPServer(("127.0.0.1", PORT + 41), SlowOllama)
    threading.Thread(target=ollama.serve_forever, daemon=True).start()
    hub = PORT + 40
    host = Computer("FX3", PROGRAMS["old"], PORT, hub)
    host.post("/api/settings", {"auto_join": False})
    invite = host.post("/api/network/host", {"enabled": True, "owner": "Alex", "device_name": "FX3", "name": "Updates"})["invite"]
    host.id = host.get("/api/state")["device"]["id"]
    line = SlowLine(PORT + 42, hub, 4e6)
    fx1 = Computer("FX1", PROGRAMS["old"], PORT + 6, ollama=f"http://127.0.0.1:{PORT + 41}")
    fx4 = Computer("FX4", PROGRAMS["old"], PORT + 12)
    fx5 = Computer("FX5", PROGRAMS["old"], PORT + 18)
    fx1.join(f"127.0.0.1:{hub}", invite)
    fx4.join(f"127.0.0.1:{PORT + 42}", invite)
    fx5.join(f"127.0.0.1:{hub}", invite)
    fx2 = Computer("FX2", v120, PORT + 24) if v120 else None
    if fx2:
        fx2.join(f"127.0.0.1:{hub}", invite)
    wait("they're all in it", lambda: all(host.sees(c) for c in computers))
    u = host.updates()
    check("all on one build: nothing to see" if not fx2 else "nothing newer: nothing to see", not u.get("ready") and not u.get("rows") and u["takes"], u)

    lap("An update is put on one of them, and comes to the host")
    code, said = run(PROGRAMS["old"], "--add-update", zipped, "--data-dir", fx1.data)
    check("it's taken there", code == 0 and "offers it now" in said, said)
    t = time.time()
    u = wait("the host has it", lambda: (lambda u: u if u.get("ready") else None)(host.updates())) or {}
    check(f"the host offers it, {time.time() - t:.1f} s later", u.get("ready", {}).get("built") == NEW and u["ready"].get("from") == "FX1", u.get("ready"))
    check("with a button beside each computer that can", [host.row(c).get("press") for c in (host, fx1, fx4, fx5)] == ["update"] * 4, u.get("rows"))
    if fx2:
        check("a 1.2.0 is to be updated by hand once", host.row(fx2).get("words") == "Update this one by hand once" and not host.row(fx2).get("press"), host.row(fx2))
        check("and can't be asked", "too old" in str(host.post("/api/updates/send", {"devices": [fx2.id]}).get("error")))
    u = wait("FX4 hears of it", lambda: (lambda u: u if u.get("mine") else None)(fx4.updates())) or {"mine": {}}
    check("another computer's page has a button for itself alone", u["mine"].get("press") == "update" and not u.get("all") and not fx4.row(fx1).get("press"), u)
    check("and can't ask the others", "Only the computer that hosts" in str(fx4.post("/api/updates/send", {"devices": [fx5.id]}).get("error")))

    lap("One of them, which writes a reply and lends")
    fx5.quit()  # (for later: it takes a while until the host takes it for off)
    wait("FX1 sees its model", lambda: fx1.get("/api/state")["ollama"].get("models"))
    wait("FX1 lends", lambda: fx1.post("/api/connect") and fx1.get("/api/state")["lending"]["state"] == "connected")
    r = urllib.request.Request(f"http://127.0.0.1:{fx1.port}/api/chat", json.dumps({"message": "count for me", "model": "stub:1b", "here": True}).encode(), {"X-Chimera": "1", "Content-Type": "application/json"})
    stream = urllib.request.urlopen(r, timeout=20)
    was = fx1.ping()["pid"]
    check("Update beside it", host.post("/api/updates/send", {"devices": [fx1.id]}).get("asked") == 1)
    row = wait("its row says what it waits for", lambda: (lambda r: r if r.get("state") == "waiting" else None)(host.row(fx1))) or {}
    check("it waits for the reply", row.get("words") == "Waiting: a reply is being written", row)
    time.sleep(1)
    check("and nothing is cut off", fx1.ping().get("pid") == was and fx1.get("/api/state")["lending"]["state"] == "connected")
    SlowOllama.end.set()
    wait("FX1 is back", lambda: fx1.built() == NEW)
    stream.close()
    chat = fx1.get("/api/sessions")
    chat = chat["sessions"] if isinstance(chat, dict) else chat
    words = fx1.get("/api/sessions/" + chat[0]["id"])["messages"][-1]["content"]
    check("the reply is there to its end", words.startswith("word0 word1 ") and words.endswith("the end"), words[-60:])
    wait("it lends again", lambda: fx1.get("/api/state")["lending"]["state"] == "connected")
    check("its row says so", wait("the row", lambda: host.row(fx1).get("words", "").startswith("Updated to ")))
    check("the program was replaced, and the one before lies beside it", sha(fx1.program) == sha(PROGRAMS["new"]) and any(n.startswith(".Chimera-update-") for n in os.listdir(fx1.bin)), os.listdir(fx1.bin))
    check("it runs as it did", fx1.ping()["pid"] != was and all(a in command(fx1.ping()["pid"]) for a in fx1.args), command(fx1.ping()["pid"]))

    lap("All of them; one is off, and the host is killed while it sends")
    wait("the host sees that FX5 is gone", lambda: not host.sees(fx5), 25)
    line.brought = 0
    n = host.post("/api/updates/send", {"all": True}).get("asked")
    check("Update all asks the three that need it", n == 3, n)
    row = wait("FX4 fetches it", lambda: (lambda r: r if re.match(r"Downloading [2-9]\d%", r.get("words", "")) else None)(fx4.updates()["mine"])) or {}
    check(f"FX4: {row.get('words')}; the host: {host.row(host).get('words')}", host.row(host).get("words") == "Waiting: the other computers go first", host.row(host))
    check("the one that's off gets it later", host.row(fx5).get("words") == "Updates when it's back", host.row(fx5))
    os.kill(host.ping()["pid"], signal.SIGKILL)
    time.sleep(1.5)
    host.start()
    wait("FX4 is back", lambda: fx4.built() == NEW, 60)
    size = os.path.getsize(PROGRAMS["new"])
    check("it went on where it had stopped", size < line.brought < 1.2 * size, f"{line.brought} bytes for a file of {size}")
    four = started(fx4)
    wait("the host is back", lambda: host.built() == NEW, 60)
    check("the host went last", started(host) > four, (started(host), four))
    check("and it hosts again", wait("the network", lambda: host.sees(fx4)))
    fx5.start()
    check("FX5 comes back as it was", fx5.built() in (OLD, NEW))
    wait("and updates by itself", lambda: fx5.built() == NEW, 60)
    wait("all rows are quiet again", lambda: not [r for r in host.updates().get("rows", {}).values() if r["state"] not in ("updated", "old")])
    check("no Update all any more", not host.updates().get("all"), host.updates())
    if fx2:
        check("the 1.2.0 went on as it was", fx2.ping().get("version") == "1.2.0" and len(fx2.pids) == 1, fx2.pids)

    lap("New builds that are no good")
    bad = ((crash, CRASH, fx1, "the new build stopped as soon as it was started"), (hang, HANG, fx4, "the new build didn't answer within"))
    for update, built, on, says in bad:
        code, said = run(PROGRAMS["new"], "--add-update", update, "--data-dir", host.data)
        check(f"one that {'crashes' if on is fx1 else 'hangs'} is put on the host", code == 0, said)
        wait("it's offered", lambda: host.updates().get("ready", {}).get("built") == built)
        host.post("/api/updates/send", {"devices": [on.id]})
        row = wait(f"{on.name} says that it failed", lambda: (lambda r: r if r.get("state") == "failed" else None)(host.row(on)), 60) or {}
        check(f"{on.name} went back by itself: {row.get('words')}", says in row.get("words", "") and on.built() == NEW and row.get("press") == "again", row)
        check("the build before is in its place again", sha(on.program) == sha(PROGRAMS["new"]))
    check("the first one's row is about the newer one now", host.row(fx1).get("state") == "old" and host.row(fx1).get("press") == "update", host.row(fx1))
    check("FX1 lends as before", wait("lending", lambda: fx1.get("/api/state")["lending"]["state"] == "connected"))
    time.sleep(4)
    check("and nobody tries again without being asked", fx1.built() == NEW and fx4.built() == NEW and host.row(fx4).get("state") == "failed", host.row(fx4))

    lap("The power goes while one that's no good is being tried")
    run(PROGRAMS["new"], "--add-update", cut, "--data-dir", host.data)
    wait("it's offered", lambda: host.updates().get("ready", {}).get("built") == CUT)
    host.post("/api/updates/send", {"devices": [fx5.id]})
    if at_step(fx5, CUT, ("start",)):
        for _ in range(4):  # (all at once, as far as that goes: one may just have started another)
            for pid, cmd in ours():
                if fx5.home in cmd:
                    try: os.kill(pid, signal.SIGKILL)
                    except ProcessLookupError: pass
    check("it's in its place, and nothing of FX5 runs", sha(fx5.program) != sha(PROGRAMS["new"]) and not [c for _, c in ours() if fx5.home in c], [c for _, c in ours() if fx5.home in c])
    fx5.start()
    check("opened again, FX5 goes back by itself", fx5.built() == NEW and sha(fx5.program) == sha(PROGRAMS["new"]), (fx5.built(), fx5.plan()))
    check("and the host hears why", wait("its row", lambda: host.row(fx5).get("state") == "failed"), host.row(fx5))

    lap("The finisher is killed in the middle, three times")
    run(PROGRAMS["new"], "--add-update", last, "--data-dir", host.data)
    wait("the last one is offered", lambda: host.updates().get("ready", {}).get("built") == LAST)
    check("a failed one can be tried again with it", host.row(fx1).get("press") in ("update", "again"), host.row(fx1))
    before = fx1.ping()["pid"]
    host.post("/api/updates/send", {"devices": [fx1.id]})
    # Its steps can take a few hundredths of a second, and finding its process as long. So the old Chimera is held
    # as it ends: twice it's killed while it waits for that, and the third time as it goes on.
    killed = []
    part = lambda: next((pid for pid, cmd in ours() if cmd.endswith(" go-on") and fx1.data in cmd and pid not in killed), None)
    if quits(fx1, LAST):
        os.kill(before, signal.SIGSTOP)
        at_step(fx1, LAST, ("stop",))
        for _ in range(2):
            pid = wait("the finisher is there", part)
            os.kill(pid, signal.SIGKILL)
            killed.append(pid)
        pid = wait("the finisher is there", part)
        os.kill(before, signal.SIGCONT)
        if at_step(fx1, LAST, ("place", "start")):
            os.kill(pid, signal.SIGKILL)
            killed.append(pid)
    check("it was killed", len(killed) == 3, (killed, fx1.plan()))
    wait("FX1 is on the last one all the same", lambda: fx1.built() == LAST)
    check("and it's the one in its place", sha(fx1.program) == sha(PROGRAMS["last"]))

    lap("Chimera is opened again just as it restarts")
    host.post("/api/updates/send", {"devices": [fx4.id]})
    again, step = None, ""
    pid = at_step(fx4, LAST, ("ready",)) and finisher(fx4)
    if pid and at_step(fx4, LAST, ("stop", "place", "start", "prove")):
        os.kill(pid, signal.SIGSTOP)  # (it would be done before the other one is there)
        step = fx4.plan().get("step")
        again = fx4.open()
        time.sleep(1.5)
        os.kill(pid, signal.SIGCONT)
    wait("FX4 is on the last one", lambda: fx4.built() == LAST)
    shows = lambda: f"http://127.0.0.1:{fx4.port}/" in fx4.shown() and again.poll() == 0
    check(f"the one that was opened at step {step!r} shows that one, or is it", again and wait("it", lambda: shows() or fx4.ping().get("pid") == again.pid), (fx4.shown(), again and again.poll()))
    check("and the host hears that all went well", wait("its row", lambda: host.row(fx4).get("words", "").startswith("Updated to ")), host.row(fx4))

    lap("What's left")
    keeps = [d for d in os.listdir(os.path.join(host.data, "updates")) if re.match(r"\d{8}T\d{6}Z$", d)]
    check("the host keeps two updates", len(keeps) == 2, keeps)
    wait("nothing lies beside the programs any more", lambda: not [n for c in computers for n in os.listdir(c.bin) if n.startswith(".")], 60)
    wait("no finisher runs any more", lambda: not [c for _, c in ours() if "--finish-update" in c], 40)


def at_step(c, built, steps, secs=40):
    """Waits, without a pause, until a computer's update to a build is at one of these steps."""
    end = time.time() + secs
    while time.time() < end:
        plan = c.plan()
        if plan.get("to") == built and plan.get("step") in steps:
            return True
    return False


def quits(c, built, secs=40):
    """Waits, without a pause, until a computer's Chimera has said that it quits for an update to a build. It's
    still there then for a moment, and may not be any more once the finisher is a step further."""
    end = time.time() + secs
    while time.time() < end:
        plan = c.plan()
        if plan.get("to") == built and os.path.exists(os.path.join(plan["stage"], "go")):
            return True
    return False


def finisher(c, secs=10):
    """The process that puts a new build in place, as soon as it's there."""
    end = time.time() + secs
    while time.time() < end:
        try:
            with open(os.path.join(c.plan()["stage"], "up")) as f:
                return int(f.read())
        except (OSError, KeyError, ValueError):
            pass


def spoil(update):
    blobs = os.path.join(update, "blobs")
    file = os.path.join(blobs, os.listdir(blobs)[0])
    with open(file, "r+b") as f:
        f.seek(1000); f.write(b"changed")


def command(pid):
    return subprocess.run(["ps", "-ww", "-o", "command=", "-p", str(pid)], capture_output=True, text=True).stdout


def started(c):
    """When the Chimera that answers now was started: it writes that down a moment after its first answer."""
    def its():
        with open(os.path.join(c.data, "running.json")) as f:
            r = json.load(f)
        return r["started"] if r.get("pid") == c.ping().get("pid") else None
    return wait("running.json", its)


if __name__ == "__main__":
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("folder")
    ap.add_argument("--port", type=int, default=21200, help="it uses the 45 ports from this one on")
    ap.add_argument("--old", default="", help="a chimera 1.2.0 for this system")
    ARGS = ap.parse_args()
    PORT, PROGRAMS = ARGS.port, {}
    WORK = os.path.join(os.path.realpath(os.path.abspath(ARGS.folder)), "updates-it")
    if os.path.isdir(WORK):
        shutil.rmtree(WORK)
    BUILDS, SHOWS = os.path.join(WORK, "builds"), os.path.join(WORK, "shows")
    os.makedirs(BUILDS)
    t0 = time.time()
    try:
        main()
    finally:
        # Everything it started, the members before the host: a new build was started by its finisher.
        for c in computers[1:] + computers[:1]:
            c.ping()
            try: c.post("/api/quit")
            except Exception: pass
        end = time.time() + 20
        while time.time() < end and ours():
            time.sleep(.2)
        for pid, cmd in ours():
            print("  still runs, ending it:", pid, cmd[:120])
            try: os.kill(pid, signal.SIGKILL)
            except ProcessLookupError: pass
    print(f"\n{checks - failed} of {checks} checks passed in {time.time() - t0:.0f} s")
    sys.exit(1 if failed else 0)
