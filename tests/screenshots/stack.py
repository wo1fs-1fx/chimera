"""Brings up a small made-up Chimera pool for documentation screenshots: three computers of one person
(A hosts, B and C join) with different names, hardware and models, each with its own fake Ollama, plus a fourth,
fresh computer (D) for the first-run screen. Everything uses its own ports, data folders and HOME, the pool
is closed (it never merges with a real one nearby), and on the way out the workers stop before the host.
Used by screenshots.py (up() and down()). On its own, `python3 stack.py <chimera binary> <empty or new workdir>` keeps
the pool up until <workdir>/STOP exists, or Ctrl-C or SIGTERM, so a person can look around in it. Ports: the four
computers' interfaces on 18470 to 18473, the hub on 18480, their fake Ollamas on 18434 to 18437."""
import http.client, json, os, signal, subprocess, sys, time

BIN = WORK = STOP = None  # set by up()
HERE = os.path.dirname(os.path.abspath(__file__))
FAKE = os.path.join(HERE, "fake_ollama_shots.py")
HUB = 18480
procs = []  # (label, Popen), in start order

MODELS = {
    "qwen4:35b-a3b": dict(size_gb=37.0, params="35.0B", arch="qwen4exp", layers=40, heads=32, kv=2, emb=2048, ctx=1048576, tps=82, caps=["completion", "vision", "tools", "thinking"],
                          think=[False, "low", "high", "xhigh"], think_first="high"),
    "gemma4:26b": dict(size_gb=18.0, params="25.8B", arch="gemma4", layers=48, heads=16, kv=4, emb=2816, ctx=262144, tps=104, caps=["completion", "vision", "tools", "thinking"], think=[False, True], think_first=False),
    "qwen3.5:9b": dict(size_gb=6.6, params="9.0B", arch="qwen35", layers=36, heads=32, kv=4, emb=4096, ctx=262144, tps=88, caps=["completion", "vision", "tools", "thinking"], think=[False, True], think_first=True),
    "gemma4:12b": dict(size_gb=8.0, params="12.0B", arch="gemma4", layers=48, heads=16, kv=4, emb=3840, ctx=262144, tps=36, caps=["completion", "vision", "tools", "thinking"], think=[False, True], think_first=False),
    "qwen3.5:4b": dict(size_gb=3.3, params="4.0B", arch="qwen35", layers=32, heads=20, kv=4, emb=2560, ctx=262144, tps=71, caps=["completion", "vision", "tools", "thinking"], think=[False, True], think_first=True),
    "hydra:1.0": dict(size_gb=2.9, params="4.0B", arch="qwen3", layers=36, heads=32, kv=8, emb=2560, ctx=262144, tps=110, caps=["completion"]),
}
MAC_M4PRO = {"os": "macOS", "os_version": "26.2", "arch": "arm64", "chip": "Apple M4 Pro", "ram_gb": 24, "cores": 12, "gpus": [{"name": "16-core GPU", "vram_gb": 24}],
             "load": {"gpu": 8, "cpu": 6, "mem": 49, "others": 8}}
DEVICES = [
    dict(key="A", owner="Maya", name="MacBook Pro", ui=18470, ollama=18434, step_seconds=5,
         sysinfo={"os": "macOS", "os_version": "26.2", "arch": "arm64", "chip": "Apple M4 Max", "ram_gb": 128, "cores": 16, "laptop": True, "gpus": [{"name": "40-core GPU", "vram_gb": 128}], "load": {"gpu": 21, "cpu": 12, "mem": 44, "others": 6}},
         models=[("qwen4:35b-a3b", True), ("gemma4:12b", False), ("hydra:1.0", False), ("qwen3.5:4b", False)]),
    dict(key="B", owner="Maya", name="Gaming PC", ui=18471, ollama=18435, step_seconds=3,
         sysinfo={"os": "Windows", "os_version": "Windows 11 Pro", "arch": "amd64", "chip": "Intel(R) Core(TM) i9-13900K", "ram_gb": 64, "cores": 24,
                  "gpus": [{"name": "NVIDIA GeForce RTX 4090", "vram_gb": 24}], "load": {"gpu": 17, "cpu": 9, "mem": 41, "vram": 38, "temp": 52, "others": 3}},
         models=[("gemma4:26b", True), ("qwen3.5:9b", False)]),
    dict(key="C", owner="Maya", name="Mac mini", ui=18472, ollama=18436, step_seconds=6, sysinfo=MAC_M4PRO,
         models=[("gemma4:12b", True), ("qwen3.5:4b", False)]),
    dict(key="D", owner="", name="", ui=18473, ollama=18437, step_seconds=1, sysinfo=MAC_M4PRO, models=[("gemma4:12b", True)]),
]


def api(port, method, path, body=None, timeout=30):
    c = http.client.HTTPConnection("127.0.0.1", port, timeout=timeout)
    data = json.dumps(body).encode() if body is not None else None
    c.request(method, path, data, {"X-Chimera": "1", "Content-Type": "application/json"})
    r = c.getresponse()
    raw = r.read()
    try:
        return r.status, json.loads(raw or b"null")
    except ValueError:
        return r.status, raw


def wait_for(fn, what, timeout=60):
    t0 = time.time()
    while time.time() - t0 < timeout:
        try:
            v = fn()
            if v:
                return v
        except Exception:
            pass
        time.sleep(0.5)
    raise RuntimeError("timed out waiting for " + what)


def spawn(label, argv, env=None, log=None):
    f = open(os.path.join(WORK, log or (label + ".out")), "w")
    p = subprocess.Popen(argv, stdout=f, stderr=subprocess.STDOUT, env=env, start_new_session=True)
    procs.append((label, p))
    return p


def stop(label_prefixes):
    """Stop the processes whose label starts with one of the prefixes, newest first."""
    for label, p in reversed(procs):
        if p.poll() is None and any(label.startswith(x) for x in label_prefixes):
            try:
                os.killpg(p.pid, signal.SIGTERM)
            except ProcessLookupError:
                pass
    t0 = time.time()
    for label, p in procs:
        if any(label.startswith(x) for x in label_prefixes):
            try:
                p.wait(max(0.1, 6 - (time.time() - t0)))
            except subprocess.TimeoutExpired:
                try:
                    os.killpg(p.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass


def shutdown():
    # workers first, then the host, so a worker never sees its hub vanish and goes looking for another pool
    stop(["chimera-D", "chimera-C", "chimera-B"])
    stop(["ollama-D", "ollama-C", "ollama-B"])
    stop(["chimera-A"])
    stop(["ollama-A"])


def up(binary, work):
    """Start the made-up pool and return once its three computers are lending. If that fails part-way it stops
    what it started and raises; after it succeeds, call down()."""
    global BIN, WORK, STOP
    BIN, WORK = os.path.abspath(binary), os.path.abspath(work)
    STOP = os.path.join(WORK, "STOP")
    os.makedirs(WORK, exist_ok=True)
    if os.listdir(WORK):
        raise SystemExit("the work folder must be empty or new: " + WORK)
    try:
        for d in DEVICES:
            json.dump(d["sysinfo"], open(os.path.join(WORK, d["key"] + "-sysinfo.json"), "w"))
            ms = [dict(MODELS[n], name=n, loaded=loaded) for n, loaded in d["models"]]
            json.dump({"models": ms, "step_seconds": d["step_seconds"]}, open(os.path.join(WORK, d["key"] + "-ollama.json"), "w"))
            spawn("ollama-" + d["key"], [sys.executable, FAKE, str(d["ollama"]), os.path.join(WORK, d["key"] + "-ollama.json")])
        for d in DEVICES:
            home = os.path.join(WORK, "home-" + d["key"])
            os.makedirs(home)
            env = dict(os.environ, CHIMERA_NO_AUTOPOOL="1", CHIMERA_NO_DAEMON="1", HOME=home,
                       CHIMERA_SYSINFO=os.path.join(WORK, d["key"] + "-sysinfo.json"))
            args = [BIN, "--data-dir", os.path.join(WORK, d["key"]), "--ui-port", str(d["ui"]), "--no-open",
                    "--ollama", "http://127.0.0.1:%d" % d["ollama"]]
            if d["key"] == "A":
                args += ["--hub-port", str(HUB)]
            spawn("chimera-" + d["key"], args, env)
        for d in DEVICES:
            wait_for(lambda: api(d["ui"], "GET", "/api/ping")[0] == 200, "chimera " + d["key"])
        for d in DEVICES:
            wait_for(lambda: api(d["ui"], "GET", "/api/state")[1]["ollama"].get("models"), "models listed on " + d["key"], 40)
        for d in DEVICES[:3]:
            api(d["ui"], "POST", "/api/settings", {"owner": d["owner"], "device_name": d["name"], "setup_done": True})
        A, B, C = DEVICES[:3]
        api(A["ui"], "POST", "/api/settings", {"auto_join": False})  # a closed pool: never merged with a real one
        st, hv = api(A["ui"], "POST", "/api/network/host", {"enabled": True, "owner": A["owner"], "device_name": A["name"], "name": "Home"})
        if st != 200:
            raise RuntimeError("host failed: %s %s" % (st, hv))
        for d in (B, C):
            st, out = api(d["ui"], "POST", "/api/network/join", {"address": "127.0.0.1:%d" % HUB, "invite": hv["invite"], "owner": d["owner"], "device_name": d["name"]})
            if st != 200:
                raise RuntimeError("join failed: %s %s" % (st, out))
        for d in (B, C, A):
            api(d["ui"], "POST", "/api/connect")
        print("pool up; waiting for everyone to be lending", flush=True)
        wait_for(lambda: len([m for m in (api(A["ui"], "GET", "/api/state")[1].get("network") or {}).get("devices", []) if m.get("lending")]) >= 3,
                 "three lending devices", 60)
        print("READY " + json.dumps({"ui": {d["key"]: d["ui"] for d in DEVICES}, "hub": HUB}), flush=True)
    except BaseException:
        down()
        raise


def down():
    """Stop everything up() started: the workers first, then the host."""
    print("shutting down", flush=True)
    shutdown()
    left = [l for l, p in procs if p.poll() is None]
    print("still running after shutdown: %s" % (left or "nothing"), flush=True)


def main():
    signal.signal(signal.SIGTERM, lambda *a: (_ for _ in ()).throw(KeyboardInterrupt()))
    try:
        up(sys.argv[1], sys.argv[2])
        while not os.path.exists(STOP):
            time.sleep(0.5)
    except KeyboardInterrupt:
        pass
    finally:
        down()


if __name__ == "__main__":
    main()
