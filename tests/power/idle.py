"""What Chimera costs while nothing is going on (macOS only: it reads each program's own counts there).

It brings up a made-up closed network on this computer: a host and some members, each with its own
data folder, HOME and temporary folder, a stand-in Ollama that lists one model, and the repo's Heads
with a probe that always says yes, so what goes over the network is as big as in a real one. Every
member reaches the hub through a counter of bytes. Then it measures twice: with a window open on the
host (its stream is read, as a page does), and with none; with --hidden also with one that nobody sees.

  python3 tests/power/idle.py <chimera binary> <empty or new work folder> [--members 4] [--seconds 60]
          [--settle 45] [--port 21400] [--member-binary <an older build>] [--alone] [--hidden] [--changes]
          [--json <file>]

For each program: how much of one processor core it used (its own work, and that of the programs it
started), how many programs it started a minute, how often it woke the processor a second, and the
bytes a minute between each member and the hub. Everything it starts is stopped again, members first.
"""
import argparse, ctypes, http.client, json, os, select, shutil, signal, socket, subprocess, sys, threading, time

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
OLLAMA = os.path.join(REPO, "tests", "plugin-network", "fake_ollama.py")
procs = []  # (label, Popen), in start order

SYSINFOS = [
    {"os": "macOS", "os_version": "26.2", "arch": "arm64", "chip": "Apple M4 Max", "ram_gb": 36, "cores": 14, "gpus": [{"name": "32-core GPU", "vram_gb": 36}], "laptop": True},
    {"os": "macOS", "os_version": "26.2", "arch": "arm64", "chip": "Apple M4 Pro", "ram_gb": 24, "cores": 12, "gpus": [{"name": "16-core GPU", "vram_gb": 24}], "laptop": True},
    {"os": "Linux", "os_version": "Ubuntu 26.04", "arch": "amd64", "chip": "Intel Core i9", "ram_gb": 32, "cores": 20, "gpus": [{"name": "NVIDIA GeForce RTX 3080 Ti Laptop GPU", "vram_gb": 16}]},
    {"os": "Linux", "os_version": "Ubuntu 26.04", "arch": "amd64", "chip": "Intel Xeon W", "ram_gb": 32, "cores": 8, "gpus": [{"name": "AMD Radeon Pro Vega 56", "vram_gb": 8}]},
]


# ---------- what a program has used, from macOS ----------

class Usage(ctypes.Structure):  # rusage_info_v4, as far as it's read here
    _fields_ = [("uuid", ctypes.c_uint8 * 16)] + [(n, ctypes.c_uint64) for n in (
        "user", "system", "idle_wakes", "wakes", "pageins", "wired", "resident", "footprint", "start", "exit",
        "child_user", "child_system", "child_idle_wakes", "child_wakes", "child_pageins", "child_elapsed",
        "read", "written")] + [("rest", ctypes.c_uint64 * 32)]


class Timebase(ctypes.Structure):
    _fields_ = [("numer", ctypes.c_uint32), ("denom", ctypes.c_uint32)]


libc = ctypes.CDLL(None)
_tb = Timebase()
libc.mach_timebase_info(ctypes.byref(_tb))


def usage(pid):
    u = Usage()
    if libc.proc_pid_rusage(pid, 4, ctypes.byref(u)) != 0:
        raise RuntimeError("no figures for %d" % pid)
    secs = lambda t: t * _tb.numer / _tb.denom / 1e9
    return {"self": secs(u.user + u.system), "children": secs(u.child_user + u.child_system), "wakes": u.wakes + u.idle_wakes,
            "written": u.written}


class Forks(threading.Thread):
    """Counts the programs each of pids starts."""

    def __init__(self, pids):
        super().__init__(daemon=True)
        self.kq, self.n, self.on = select.kqueue(), {p: 0 for p in pids}, True
        self.kq.control([select.kevent(p, select.KQ_FILTER_PROC, select.KQ_EV_ADD | select.KQ_EV_CLEAR, select.KQ_NOTE_FORK) for p in pids], 0)

    def run(self):
        while self.on:
            for ev in self.kq.control(None, 16, 0.2):
                if ev.fflags & select.KQ_NOTE_FORK:
                    self.n[ev.ident] = self.n.get(ev.ident, 0) + 1


# ---------- the bytes between a member and the hub ----------

class Counter(threading.Thread):
    """Passes connections on to the hub and counts the bytes each way."""

    def __init__(self, at, to):
        super().__init__(daemon=True)
        self.to, self.up, self.down, self.conns = to, 0, 0, 0
        self.ln = socket.create_server(at)

    def run(self):
        while True:
            try:
                c, _ = self.ln.accept()
            except OSError:
                return
            self.conns += 1
            threading.Thread(target=self.serve, args=(c,), daemon=True).start()

    def serve(self, c):
        try:
            h = socket.create_connection(self.to, 5)
        except OSError:
            c.close()
            return
        h.settimeout(None)

        def pump(a, b, up):
            try:
                while True:
                    d = a.recv(65536)
                    if not d:
                        break
                    if up:
                        self.up += len(d)
                    else:
                        self.down += len(d)
                    b.sendall(d)
            except OSError:
                pass
            for s in (a, b):
                try:
                    s.shutdown(socket.SHUT_RDWR)
                except OSError:
                    pass
        threading.Thread(target=pump, args=(c, h, True), daemon=True).start()
        pump(h, c, False)


# ---------- the made-up network ----------

def api(port, method, path, body=None, timeout=30):
    c = http.client.HTTPConnection("127.0.0.1", port, timeout=timeout)
    c.request(method, path, json.dumps(body).encode() if body is not None else None, {"X-Chimera": "1", "Content-Type": "application/json"})
    r = c.getresponse()
    raw = r.read()
    try:
        return r.status, json.loads(raw or b"null")
    except ValueError:
        return r.status, raw


def wait_for(fn, what, timeout=90):
    t0 = time.time()
    while time.time() - t0 < timeout:
        try:
            v = fn()
            if v:
                return v
        except Exception:
            pass
        time.sleep(0.4)
    raise RuntimeError("timed out waiting for " + what)


def spawn(label, argv, env, out):
    f = open(out, "w")
    p = subprocess.Popen(argv, stdout=f, stderr=subprocess.STDOUT, env=env, start_new_session=True, stdin=subprocess.DEVNULL)
    procs.append((label, p))
    return p


def stop(label, p, wait=15):
    if p.poll() is not None:
        return 0.0
    t0 = time.time()
    p.send_signal(signal.SIGTERM)
    try:
        p.wait(wait)
    except subprocess.TimeoutExpired:
        os.killpg(p.pid, signal.SIGKILL)
        p.wait(5)
    return time.time() - t0


def heads_into(folder, only=None):
    """The repo's Heads with their own words, and a probe that always says yes."""
    for name in sorted(os.listdir(os.path.join(REPO, "heads"))):
        src = os.path.join(REPO, "heads", name, "plugin.json")
        if name == "TEMPLATE" or not os.path.exists(src) or only and name not in only:
            continue
        d = os.path.join(folder, name)
        os.makedirs(d)
        m = json.load(open(src))
        m["entry"], m["interpreter"] = "run.py", "python3"
        m.pop("local_ports", None)
        m["network"] = ""
        json.dump(m, open(os.path.join(d, "plugin.json"), "w"))
        open(os.path.join(d, "run.py"), "w").write('print(\'{"have": true, "caps": ["stand-in"], "missing": [], "sandbox": {"read": []}}\')\n')


def own_address():
    """This computer's own address on its network (never printed or kept): through it the hub sees the
    members as other computers rather than as this one. Its Tailscale address when it has one, or the
    members would leave the counters for the hub's own (hub_reach.go). 127.0.0.1 when there's none."""
    got = "127.0.0.1"
    for to in ("192.0.2.1", "100.100.100.100"):
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        try:
            s.connect((to, 9))  # nothing is sent
            a = s.getsockname()[0]
            if to == "192.0.2.1" or a.startswith("100.") and 64 <= int(a.split(".")[1]) < 128:
                got = a
        except OSError:
            pass
        finally:
            s.close()
    return got


def differ(a, b, at=""):
    """Where two of the page's states differ, by their names (lists without their places)."""
    if a == b:
        return []
    if isinstance(a, dict) and isinstance(b, dict):
        return [d for k in set(a) | set(b) for d in differ(a.get(k), b.get(k), (at + "." + k).strip("."))]
    if isinstance(a, list) and isinstance(b, list) and len(a) == len(b):
        return [d for x, y in zip(a, b) for d in differ(x, y, at + "[]")]
    return [at]


class Window(threading.Thread):
    """A window open on a computer: its stream, read as a page reads it (one that nobody sees asks for
    less). A build that knows only one kind of window takes both for it."""

    def __init__(self, port, changes=False, hidden=False):
        super().__init__(daemon=True)
        self.bytes, self.events = 0, 0
        self.changes, self.last, self.counting = {} if changes else None, None, False
        self.c = http.client.HTTPConnection("127.0.0.1", port, timeout=120)
        self.c.request("GET", "/api/stream?" + ("rest=1" if hidden else "live=1"))
        self.r = self.c.getresponse()

    def tell(self, kind, s):
        """Counts what an event says changed: a whole state by what differs from the last one, a part of
        it by the names it has."""
        if kind == "state":
            names, self.last = differ(self.last, s), s
        elif kind == "part":
            names = [k for k in s.get("set") or {}] + ["network." + k for k in s.get("network") or {}] + list(s.get("gone") or [])
        else:
            names = [kind]
        if self.counting:
            for k in set(names):
                self.changes[k] = self.changes.get(k, 0) + 1

    def run(self):
        kind = "state"
        try:
            while True:
                line = self.r.fp.readline()
                if not line:
                    return
                self.bytes += len(line)
                if line.startswith(b"event:"):
                    self.events += 1
                    kind = line[6:].strip().decode()
                elif self.changes is not None and line.startswith(b"data:"):
                    self.tell(kind, json.loads(line[5:]))
        except (OSError, ValueError, AttributeError):
            pass

    def close(self):
        try:
            self.c.sock.shutdown(socket.SHUT_RDWR)
        except (OSError, AttributeError):
            pass


def measure(label, hosts, counters, window, seconds):
    pids = {p.pid: l for l, p in hosts}
    forks = Forks(list(pids))
    forks.start()
    before = {p: usage(p) for p in pids}
    b0 = [(c.up, c.down) for c in counters]
    w0 = (window.bytes, window.events) if window else (0, 0)
    t0 = time.time()
    time.sleep(seconds)
    took = time.time() - t0
    after = {p: usage(p) for p in pids}
    forks.on = False
    print("\n%s (%.0f s)" % (label, took), flush=True)
    rows = {}
    for p, l in pids.items():
        a, b = before[p], after[p]
        r = {"self_pct": 100 * (b["self"] - a["self"]) / took, "children_pct": 100 * (b["children"] - a["children"]) / took,
             "started_a_minute": forks.n[p] * 60 / took, "wakes_a_second": (b["wakes"] - a["wakes"]) / took,
             "written_kb_a_minute": (b["written"] - a["written"]) / 1024 * 60 / took}
        rows[l] = r
        print("  %-9s %5.2f%% of a core itself, %5.2f%% in programs it started (%.0f a minute), %.0f wake-ups a second, %.0f KB written a minute" % (
            l, r["self_pct"], r["children_pct"], r["started_a_minute"], r["wakes_a_second"], r["written_kb_a_minute"]))
    for i, c in enumerate(counters):
        up, down = (c.up - b0[i][0]) * 60 / took / 1024, (c.down - b0[i][1]) * 60 / took / 1024
        rows["net-%d" % (i + 1)] = {"up_kb_a_minute": up, "down_kb_a_minute": down}
        print("  member %d  %7.0f KB a minute to the hub, %7.0f KB back" % (i + 1, up, down))
    if window:
        rows["window"] = {"kb_a_minute": (window.bytes - w0[0]) * 60 / took / 1024, "events_a_minute": (window.events - w0[1]) * 60 / took}
        print("  window    %7.0f KB a minute, %.0f events" % (rows["window"]["kb_a_minute"], rows["window"]["events_a_minute"]))
        for k, n in sorted((window.changes or {}).items(), key=lambda kn: -kn[1]):
            print("     %3d of them changed %s" % (n, k))
    return rows


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("binary")
    ap.add_argument("work")
    ap.add_argument("--members", type=int, default=4)
    ap.add_argument("--member-binary", default="")
    ap.add_argument("--seconds", type=int, default=60)
    ap.add_argument("--settle", type=int, default=45)
    ap.add_argument("--port", type=int, default=21400)
    ap.add_argument("--real-member", action="store_true", help="the first member reads this Mac's own load too")
    ap.add_argument("--alone", action="store_true", help="one computer, in no network and not lending")
    ap.add_argument("--hidden", action="store_true", help="measure too with a window that's open but that nobody sees")
    ap.add_argument("--changes", action="store_true", help="say which parts of the page's state changed")
    ap.add_argument("--json", default="")
    o = ap.parse_args()
    if o.alone:
        o.members = 0
    work, binary = os.path.abspath(o.work), os.path.abspath(o.binary)
    member_binary = os.path.abspath(o.member_binary) if o.member_binary else binary
    os.makedirs(work, exist_ok=True)
    if os.listdir(work):
        raise SystemExit("the work folder must be empty or new: " + work)
    ui = lambda i: o.port + i
    hub, oll, count = o.port + 20, o.port + 30, o.port + 40
    counters, out = [], {}
    window = None
    try:
        for i in range(o.members + 1):
            spawn("ollama-%d" % i, [sys.executable, OLLAMA, str(oll + i)], dict(os.environ), os.path.join(work, "ollama-%d.out" % i))
        for i in range(o.members + 1):
            home, tmp, data = (os.path.join(work, "%s-%d" % (n, i)) for n in ("home", "tmp", "data"))
            for d in (home, tmp, data):
                os.makedirs(d)
            heads_into(os.path.join(data, "plugins"), only=None if i < 2 else ("zimage-mac", "hunyuan3d-mac", "rig-transfer"))
            env = dict(os.environ, HOME=home, TMPDIR=tmp, CHIMERA_NO_AUTOPOOL="1", CHIMERA_NO_DAEMON="1", CHIMERA_NO_BUILTIN_OLLAMA="1",
                       CHIMERA_CHROME="/nonexistent")
            env.pop("CHIMERA_SYSINFO", None)
            if i > 0 and not (o.real_member and i == 1):
                info = os.path.join(work, "sysinfo-%d.json" % i)
                s = dict(SYSINFOS[(i - 1) % len(SYSINFOS)], load={"gpu": 4 + i, "cpu": 3, "mem": 50, "others": 0})
                json.dump(s, open(info, "w"))
                env["CHIMERA_SYSINFO"] = info
            args = [binary if i == 0 else member_binary, "--data-dir", data, "--ui-port", str(ui(i)), "--no-open", "--ollama", "http://127.0.0.1:%d" % (oll + i)]
            if i == 0:
                args += ["--hub-port", str(hub)]
                json.dump([{"id": "engine-%d" % n, "name": "Engine %d" % n, "command": ["/usr/bin/false", "{model}", "{port}"], "model_paths": [os.path.join(work, "none.gguf")],
                            "port": o.port + 60 + n, "context": 65536, "thinking": ["off", "low", "high"]} for n in range(5)], open(os.path.join(data, "engines.json"), "w"))
            spawn("host" if i == 0 else "member-%d" % i, args, env, os.path.join(work, "chimera-%d.out" % i))
        for i in range(o.members + 1):
            wait_for(lambda: api(ui(i), "GET", "/api/ping")[0] == 200, "computer %d" % i)
            wait_for(lambda: api(ui(i), "GET", "/api/state")[1]["ollama"].get("models"), "its model", 60)
        api(ui(0), "POST", "/api/settings", {"auto_join": False, "owner": "Alex", "setup_done": True})
        hv = {}
        if not o.alone:
            st, hv = api(ui(0), "POST", "/api/network/host", {"enabled": True, "owner": "Alex", "device_name": "Host", "name": "Acme"})
            if st != 200:
                raise RuntimeError("hosting failed: %s" % hv)
        here = own_address()
        for i in range(1, o.members + 1):
            c = Counter((here, count + i), (here, hub))
            c.start()
            counters.append(c)
            st, r = api(ui(i), "POST", "/api/network/join", {"address": "%s:%d" % (here, count + i), "invite": hv["invite"], "owner": "Alex", "device_name": "Computer %d" % i})
            if st != 200:
                raise RuntimeError("joining failed: %s" % r)
        for i in range(0 if o.alone else o.members + 1):
            st, r = api(ui(i), "POST", "/api/connect")
            if st != 200:
                raise RuntimeError("lending failed: %s" % r)
        if not o.alone:
            wait_for(lambda: len([d for d in api(ui(0), "GET", "/api/state")[1]["network"]["devices"] if d.get("lending")]) == o.members + 1, "everyone lending", 90)
        print("up; %d s to settle" % o.settle, flush=True)
        time.sleep(o.settle)
        chimeras = [(l, p) for l, p in procs if not l.startswith("ollama")]
        window = Window(ui(0), o.changes)
        window.start()
        time.sleep(5)
        window.counting = True
        out["window"] = measure("A window open" if o.alone else "A window open on the host", chimeras, counters, window, o.seconds)
        window.close()
        time.sleep(15)
        if o.hidden:
            window = Window(ui(0), o.changes, hidden=True)
            window.start()
            time.sleep(5)
            window.counting = True
            out["hidden"] = measure("The window open, but nobody sees it", chimeras, counters, window, o.seconds)
            window.close()
            time.sleep(15)
        out["away"] = measure("No window anywhere", chimeras, counters, None, o.seconds)
        if o.json:
            json.dump(out, open(o.json, "w"), indent=1)
    finally:
        if window:
            window.close()
        took = [(label, stop(label, p)) for label, p in sorted(procs, key=lambda lp: (lp[0].startswith("ollama"), lp[0] == "host"))]
        for c in counters:
            c.ln.close()
        left = [l for l, p in procs if p.poll() is None]
        for label, t in took:  # said once everything has stopped: whoever reads this may have gone (| head)
            if not label.startswith("ollama"):
                print("  %s stopped in %.1f s%s" % (label, t, " (killed: it hadn't after 15 s)" if t > 15 else ""), flush=True)
        print("left running: %s" % (left or "nothing"), flush=True)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *a: sys.exit(1))
    main()
