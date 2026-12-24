#!/usr/bin/env python3
"""run_it.py <chimera program> <empty or new folder>: two made-up computers in a network of their own time the models they
share, each with a stand-in Ollama whose models load, read and write as fast as they're said to (twelve times faster).
One is a Mac; the other an old iMac on Linux with an 8 GB graphics card and the figures of a real one (Dec 22 2026).
Nothing of the computer it runs on is used but the program and Chrome: own data folders, HOME, ports and network. 40 s."""
import hashlib, json, os, re, signal, subprocess, sys, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

FAST = 12
CHAT, SEES = ["completion", "tools"], ["completion", "vision", "tools"]
IMAC = [dict(name="qwen3.5:2b", gb=2.7, params="1.9B", writes=55.5, reads=1592, load=5.3, card=100, caps=CHAT),
        dict(name="qwen3.5:9b", gb=6.6, params="9.0B", writes=15.9, reads=293, load=10.1, card=68, caps=SEES),
        dict(name="gemma4:26b", gb=18.7, params="25.8B", writes=31.2, reads=171, load=23.6, card=40, caps=SEES),
        dict(name="flint-1.1:40b", gb=24.2, params="40.0B", writes=21.2, reads=87, load=27.8, card=30, caps=CHAT),
        dict(name="deepseek-r1:32b", gb=19.9, params="32.8B", writes=2.3, reads=40, load=26, card=35, caps=CHAT),
        dict(name="gpt-oss:120b", gb=65.4, params="116.8B", writes=1, reads=10, load=90, card=10, caps=CHAT),
        dict(name="qwen3-embedding:0.6b", gb=0.6, params="595M", writes=1, reads=1, load=1, card=100, caps=["embedding"])]
MAC = [dict(name="qwen3:14b", gb=9.3, params="14.8B", writes=48, reads=900, load=4, card=100, caps=CHAT)]
BIG = ("gemma4:26b", "flint-1.1:40b", "deepseek-r1:32b")


def ollama(port, models):
    """A stand-in Ollama. GET /asked gives the chats it was sent, and which of them were given up."""
    loaded, asked = {}, []

    class H(BaseHTTPRequestHandler):
        def log_message(self, *a): pass

        def send(self, v, code=200):
            self.send_response(code); self.send_header("Content-Type", "application/json"); self.end_headers()
            self.wfile.write(json.dumps(v).encode())

        def do_GET(self):
            if self.path == "/api/version": return self.send({"version": "0.40.25"})
            if self.path == "/api/tags": return self.send({"models": [{"name": m["name"], "model": m["name"], "digest": "sha256:" + hashlib.sha256(m["name"].encode()).hexdigest(), "size": int(m["gb"] * 1e9), "details": {"parameter_size": m["params"], "quantization_level": "Q4_K_M", "family": "x"}} for m in models]})
            if self.path == "/api/ps": return self.send({"models": [{"name": n, "model": n, "size": 1000, "size_vram": 10 * v["card"], "context_length": v["ctx"]} for n, v in list(loaded.items())]})
            if self.path == "/asked": return self.send(asked)
            self.send({}, 404)

        def do_POST(self):
            b = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
            m = next((x for x in models if x["name"] == b.get("model")), None)
            if self.path == "/api/show": return self.send({"capabilities": m["caps"], "model_info": {"general.architecture": "x", "x.context_length": 262144, "x.block_count": 40, "x.attention.head_count": 40, "x.attention.head_count_kv": 2, "x.embedding_length": 2560}})
            if self.path != "/api/chat" or not b.get("messages"):
                loaded.pop(b.get("model"), None)
                return self.send({"done": True, "response": ""})
            text = "".join(x["content"] for x in b["messages"]); n = len(text) // 3
            page = re.search(r"its bay and its weight(?:, each written like [^”]+”)?: ([^.]+)\.", text)
            me = {"model": m["name"], "page": bool(page), "window": (b.get("options") or {}).get("num_ctx"), "from": time.time()}; asked.append(me)
            load = 0 if m["name"] in loaded else m["load"]
            loaded.clear(); loaded[m["name"]] = {"card": m["card"], "ctx": me["window"] or 4096}
            time.sleep((load + n / m["reads"]) / FAST)
            out = "".join(f"K-{k}: bay {i}, {kg} kg\n" for i, k, kg in re.findall(r"(?m)^Bay (\d+): crate K-(\d+), (\d+) kg", text) if k in page[1]) if page else ""
            out += "People who run a warehouse write down where each thing stands. " * 12 if page else "An old iMac still writes you a decent answer, most of it on its processor."
            words = re.findall(r"\S+\s*", out)
            try:
                self.send_response(200); self.send_header("Content-Type", "application/x-ndjson"); self.end_headers()
                for w in words:
                    self.wfile.write((json.dumps({"message": {"role": "assistant", "content": w}}) + "\n").encode()); self.wfile.flush(); time.sleep(1 / m["writes"] / FAST)
                self.wfile.write((json.dumps({"done": True, "done_reason": "stop", "message": {"role": "assistant", "content": ""}, "prompt_eval_count": n, "prompt_eval_duration": int(n / m["reads"] * 1e9),
                                              "eval_count": len(words), "eval_duration": int(len(words) / m["writes"] * 1e9), "load_duration": int(load * 1e9)}) + "\n").encode())
            except OSError: me["given_up"] = True
            me["to"] = time.time()
            loaded.pop(m["name"], None)  # Ollama's lets one go after some minutes; that Chimera waits for that is timing_test.go's to check
    ThreadingHTTPServer(("127.0.0.1", port), H).serve_forever()


if sys.argv[1] == "--ollama": ollama(int(sys.argv[2]), {"imac": IMAC, "mac": MAC}[sys.argv[3]])

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "screenshots"))
import stack
from cdp import Chrome
stack.BIN, stack.WORK = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2]); os.makedirs(stack.WORK, exist_ok=True)
A = dict(key="A", name="Den Mac", ui=18670, ollama=18634, models="mac", sys={"os": "macOS", "os_version": "15.6", "arch": "arm64", "chip": "Apple M4 Max", "ram_gb": 64, "cores": 16, "gpus": [{"name": "40-core GPU", "vram_gb": 64}], "load": {"gpu": 3, "cpu": 4, "mem": 40, "others": 2}})
B = dict(key="B", name="Old iMac", ui=18671, ollama=18635, models="imac", sys={"os": "Linux", "os_version": "Ubuntu 26.04", "arch": "amd64", "chip": "Intel(R) Xeon(R) W-2150B CPU @ 3.00GHz", "ram_gb": 30.6, "cores": 20, "gpus": [{"name": "AMD Radeon Pro Vega 56", "vram_gb": 8}], "load": {"gpu": 4, "cpu": 6, "mem": 30, "vram": 20, "others": 0}})
T0, rows = time.time(), []


def ck(name, ok, said=""):
    rows.append(bool(ok))
    if not ok or os.environ.get("SAY"): print(f"{time.time() - T0:5.1f} s  {'ok  ' if ok else 'FAIL'} {name}" + (f": {said}" if said != "" else ""), flush=True)


def until(what, f, secs=30):
    end = time.time() + secs
    while time.time() < end:
        try: v = f()
        except (OSError, KeyError, TypeError, ValueError): v = None
        if v: return v
        time.sleep(.05)
    raise SystemExit(f"timed out waiting until {what}")


def chimera(d, again=""):
    home = f"{stack.WORK}/home-{d['key']}"; os.makedirs(home + "/tmp", exist_ok=True)
    json.dump(d["sys"], open(home + "/sys.json", "w"))
    env = {k: v for k, v in os.environ.items() if not k.startswith("CHIMERA")}
    env.update(HOME=home, TMPDIR=home + "/tmp", CHIMERA_NO_AUTOPOOL="1", CHIMERA_NO_DAEMON="1", CHIMERA_NO_BUILTIN_OLLAMA="1", CHIMERA_TEST_QUIET="1", CHIMERA_TIME_MODELS="1s", CHIMERA_SYSINFO=home + "/sys.json")
    stack.spawn(f"chimera-{d['key']}{again}", [stack.BIN, "--data-dir", f"{stack.WORK}/{d['key']}", "--ui-port", str(d["ui"]), "--no-open", "--ollama", f"http://127.0.0.1:{d['ollama']}"] + (["--hub-port", "18680"] if d is A else []), env)
    until(f"{d['name']} is up", lambda: state(d)["ollama"].get("models"), 40)


def state(d): return stack.api(d["ui"], "GET", "/api/state")[1]
def post(d, path, body): return stack.api(d["ui"], "POST", path, body, timeout=60)
def models(d): return {m["name"]: m for m in state(d)["ollama"]["models"]}
def lent(): return {m["name"]: m for m in next(x for x in state(A)["network"]["devices"] if x["name"] == B["name"]).get("models") or []}
def asked(d=B): return stack.api(d["ollama"], "GET", "/asked")[1]
def perf(): return json.load(open(f"{stack.WORK}/B/perf.json"))


try:
    for d in (A, B): stack.spawn("ollama-" + d["key"], [sys.executable, os.path.abspath(__file__), "--ollama", str(d["ollama"]), d["models"]])
    for d in (A, B): chimera(d); post(d, "/api/settings", {"owner": "Maya", "device_name": d["name"], "setup_done": True, "auto_join": False})
    st, home = post(A, "/api/network/host", {"enabled": True, "owner": "Maya", "device_name": A["name"], "name": "Maya's network"}); ck("the Mac hosts", st == 200, home)
    st, out = post(B, "/api/network/join", {"address": "127.0.0.1:18680", "invite": home["invite"], "owner": "Maya", "device_name": B["name"]}); ck("the iMac joins", st == 200, out)
    time.sleep(2.5); ck("nothing's timed before it lends", not asked())
    rows0 = models(B); ck("the ones bigger than the card wait to be timed", all(rows0[n].get("spill") == "untimed" for n in BIG) and rows0["gpt-oss:120b"].get("spill") is None, {n: m.get("spill") for n, m in rows0.items()})

    # Something else comes in the middle of it: that has the computer at once.
    post(B, "/api/connect", {}); until("a big one is timed", lambda: state(B).get("timing") in BIG and asked()[-1]["model"] in BIG, 40); big, t = asked()[-1]["model"], time.time()
    st, r = post(B, "/api/chat", {"message": "Say something about yourself.", "model": "qwen3.5:2b", "here": True, "no_web": True}); ck("a chat is taken", st in (200, 202), r)
    until("it's asked", lambda: asked()[-1]["model"] == "qwen3.5:2b" and not asked()[-1]["page"], 10); ck("a chat's asked within a second or so of the one that was timed", time.time() - t < 2, f"{time.time() - t:.1f} s")
    until("the timing was given up", lambda: any(x["model"] == big and x.get("given_up") for x in asked()), 10); ck("and that says nothing about the model", not (perf().get(big) or {}).get("test"), perf().get(big))

    # The computer is stopped hard in the middle of a big one. It isn't put through that again.
    big = until("a big one is timed again", lambda: state(B).get("timing") if state(B).get("timing") in BIG and asked()[-1]["model"] in BIG else "", 40)
    pid = json.load(open(f"{stack.WORK}/B/running.json"))["pid"]; os.kill(pid, signal.SIGKILL); time.sleep(.3)
    ck("the mark is on the drive", perf()[big].get("begun"), perf()[big]); n = sum(x["model"] == big for x in asked())
    chimera(B, "-again"); post(B, "/api/connect", {})
    others = [m for m in BIG if m != big]
    until("the others are timed", lambda: all((perf().get(m) or {}).get("test") for m in others + ["qwen3.5:9b", "qwen3.5:2b"]), 40); time.sleep(2.5)
    now, net = models(B), until("the Mac hears of them", lambda: lent() if any(m in lent() for m in others) else None, 15)
    ck("that one wasn't tried again", sum(x["model"] == big for x in asked()) == n and not state(B).get("timing"), asked()[-3:])
    ck("its row says why", "stopped in the middle" in now[big].get("fault", "") and big not in net, now[big])
    st, r = post(B, "/api/benchmark", {"model": big}); ck("Test speed tries it", st == 200 and r["tok_s"] > 0, r)

    # What's known now, here and in the network.
    now = models(B); net = until("the Mac hears of that one too", lambda: (lambda v: v if (big in v) == (big != "deepseek-r1:32b") and len(v) >= 4 else None)(lent()), 15)
    want = {m["name"]: m for m in IMAC}
    ck("every one has its own figures", all(abs(now[m]["tok_s"] - want[m]["writes"]) < .2 and abs(now[m]["read_s"] - want[m]["reads"]) < 2 and abs(now[m]["start_s"] - want[m]["load"]) < .2 for m in BIG), {m: (now[m].get("tok_s"), now[m].get("read_s"), now[m].get("start_s")) for m in BIG})
    ck("quick ones are shared though they're bigger than the card", "gemma4:26b" in net and "flint-1.1:40b" in net and net["flint-1.1:40b"]["tok_s"] == 21.2 and net["flint-1.1:40b"]["read_s"] == 87, list(net))
    ck("one that crawls isn't, nor one that fits nowhere", "deepseek-r1:32b" not in net and "gpt-oss:120b" not in net, list(net))
    ck("neither that nor one that can't chat was asked", not any(x["model"] in ("gpt-oss:120b", "qwen3-embedding:0.6b") for x in asked()))
    pages = [x for x in asked() if x["page"] and not x.get("given_up")]; ck("one at a time, in a small window", all(x["window"] == 8192 for x in pages) and all(a["to"] <= b["from"] + .3 for a, b in zip(pages, pages[1:])), pages)
    ck("the small ones first", [x["model"] for x in asked()][0] in ("qwen3.5:2b", "qwen3.5:9b"), [x["model"] for x in asked()])
    st, r = post(A, "/api/chat", {"message": "Hello, old friend.", "model": "flint-1.1:40b", "target": state(B)["device_id"] if "device_id" in state(B) else next(d["id"] for d in state(A)["network"]["devices"] if d["name"] == B["name"]), "no_web": True})
    until("the iMac answers the Mac", lambda: asked()[-1]["model"] == "flint-1.1:40b" and not asked()[-1]["page"], 20); ck("a chat on the Mac names it, and the iMac answers", True)

    # The iMac's own page.
    c = Chrome(stack.WORK + "/chrome", port=19778, size=(1280, 900), scale=1); c.goto(f"http://127.0.0.1:{B['ui']}/"); time.sleep(1.2); c.eval("setView('network')"); time.sleep(.4)
    says = c.eval("Object.fromEntries([...document.querySelectorAll('#mine-models .model')].map(e => [e.querySelector('.mname span').title, e.textContent.replace(/\\s+/g, ' ')]))") or {}
    ck("its page says it all", "31 tokens/s" in says.get("gemma4:26b", "") and "Shared" in says["gemma4:26b"] and "Too slow to lend" in says["deepseek-r1:32b"] and "Too big to lend" in says["gpt-oss:120b"] and "Not a chat model" in says["qwen3-embedding:0.6b"], says)
    ck("without an error", not c.errors if hasattr(c, "errors") else True); c.close()
finally: stack.shutdown()
print(f"{sum(rows)} of {len(rows)} checks passed in {time.time() - T0:.0f} s")
sys.exit(sum(rows) != len(rows))
