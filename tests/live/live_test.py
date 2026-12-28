#!/usr/bin/env python3
"""Two windows and a phone on one test copy of Chimera: what changes in one shows in the others by itself, and
nothing you're in the middle of is lost to it.

    python3 tests/live/live_test.py                            builds the program from app/ first
    python3 tests/live/live_test.py <chimera> <a newer one>    two builds with different build stamps

The copy has a data folder, a home folder and ports of its own (LIVE_PORT=21300 says where they start), a closed
network with only itself in it, and a stand-in Ollama that answers at the speed a check needs. The windows are a
hidden Chrome's: nothing shows on the screen, and nothing goes out to the internet. It takes a little over a
minute. LIVE_PARTS=chat,newer runs only the parts whose names begin so, LIVE_SLOW=1 says how long each took, and
LIVE_KEEP=1 leaves its folder there."""
import json, os, re, shutil, signal, socket, subprocess, sys, tempfile, threading, time, traceback, urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(HERE))
sys.path.insert(0, os.path.join(ROOT, "tests", "screenshots"))
import cdp  # noqa: E402

checks = failed = 0
times = []


def check(what, ok, more=""):
    global checks, failed
    checks += 1
    failed += not ok
    if not ok or os.environ.get("LIVE_SLOW"):
        print(("  ok   " if ok else "  FAIL ") + what + ("" if ok or not more else "\n         " + str(more)), flush=True)
    return ok


def free_ports(n):
    base = int(os.environ.get("LIVE_PORT") or 0)
    if base:
        return base
    while True:
        base, socks = 21000 + int.from_bytes(os.urandom(2), "big") % 20000, []
        try:
            for p in range(base, base + n):
                s = socket.socket()
                s.bind(("127.0.0.1", p))
                socks.append(s)
            return base
        except OSError:
            continue
        finally:
            for s in socks:
                s.close()


# ---------- a stand-in Ollama ----------
PAGE = """<!doctype html><html><head><title>A clock</title></head><body><h1>Clock</h1><canvas id="c" width="300" height="150"></canvas>
<script>
const born = String(Math.random()); // another one each time it's loaded
setInterval(() => parent.postMessage({ playing: born }, "*"), 100);
</script></body></html>"""


MIXED = "`a.py`\n```python\n%s\n```\n\n```html\n" + PAGE + "\n```"
PLAYS = """window.__plays = {}; addEventListener("message", (e) => { if (!(e.data && e.data.playing)) return;
  const i = $$("#messages iframe").findIndex((f) => f.contentWindow === e.source); if (i >= 0) (window.__plays[i] = window.__plays[i] || new Set()).add(e.data.playing); }); 0"""


def answer(asked):
    """What the model says: "slowly" streams for a few seconds, the others come at once."""
    m = re.search(r"slowly(?: (\d+))?", asked)
    if m:
        n = int(m.group(1) or 24)
        return ["word%d " % i for i in range(1, n + 1)] + ["and done."], 0.1
    if "clock" in asked:
        return ["Here is a page:\n\n```html\n" + PAGE + "\n```\n\nIt counts."], 0
    return ["A short answer to: " + asked[:60]], 0


class Ollama(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.0"

    def log_message(self, *a):
        pass

    def give(self, obj):
        b = json.dumps(obj).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        models = [{"name": n, "model": n, "size": 2000000000, "digest": d * 64, "modified_at": "2026-11-02T10:00:00Z",
                   "details": {"family": "llama", "parameter_size": "3.2B", "quantization_level": "Q4_K_M"}} for n, d in (("standin:3b", "a"), ("other:3b", "b"))]
        self.give({"/api/version": {"version": "0.40.21"}, "/api/tags": {"models": models}, "/api/ps": {"models": []}}.get(self.path, {}))

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        if self.path == "/api/show":
            return self.give({"details": {"family": "llama", "parameter_size": "3.2B", "quantization_level": "Q4_K_M"}, "capabilities": ["completion"],
                              "model_info": {"general.architecture": "llama", "llama.context_length": 32768, "llama.block_count": 28,
                                             "llama.attention.head_count": 24, "llama.attention.head_count_kv": 8, "llama.embedding_length": 3072}})
        if self.path != "/api/chat":
            return self.give({})
        self.send_response(200)
        self.send_header("Content-Type", "application/x-ndjson")
        self.end_headers()
        asked = next((m["content"] for m in reversed(body.get("messages") or []) if m["role"] == "user"), "")
        words, pause = (["{}"], 0) if "format" in body else answer(asked.split("\n\n[Chimera:")[0])
        try:
            for w in words if body.get("messages") else []:
                self.wfile.write((json.dumps({"message": {"role": "assistant", "content": w}, "done": False}) + "\n").encode())
                self.wfile.flush()
                time.sleep(pause)
            self.wfile.write((json.dumps({"message": {"role": "assistant", "content": ""}, "done": True, "done_reason": "stop", "eval_count": len(words),
                                          "eval_duration": 10 ** 9, "prompt_eval_count": 9, "prompt_eval_duration": 10 ** 8}) + "\n").encode())
        except (BrokenPipeError, ConnectionResetError):
            pass


D2 = """#!/bin/bash
[ "$1" = version ] && { echo v0.11.0; exit 0; }
while IFS= read -r l; do case "$l" in *SLIP*) echo "err: failed to compile -: -:1:1: it slipped" >&2; exit 1;; esac; done
echo '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 300"><rect width="400" height="300" fill="#345"/></svg>'
"""


# ---------- the test copy ----------
PLAN = """## A dungeon game in a weekend

1. **Decide the rules**: lives, how you win.
2. **Draw the characters**: a hero and two monsters.
3. **Build the level**: three rooms. (At the same time as step 2.)
4. **Write the combat**: sword swings and damage.
5. **Test with a friend**: watch where they get stuck.

Want me to start with the rules?"""


class Copy:
    """A Chimera of its own, that can be stopped, killed and started again as another build."""

    def __init__(self, work, port):
        self.work, self.port, self.proc = work, port, None
        self.data, self.home = os.path.join(work, "data"), os.path.join(work, "home")
        os.makedirs(self.home)
        self.ollama = ThreadingHTTPServer(("127.0.0.1", port + 3), Ollama)
        self.ollama.daemon_threads = True
        threading.Thread(target=self.ollama.serve_forever, daemon=True).start()
        self.seed()

    def seed(self):
        chats, styles, shelf = (os.path.join(self.data, d) for d in ("sessions", "styles/round-1", "shelf"))
        for d in (chats, styles, shelf):
            os.makedirs(d)
        self.write("config.json", {"owner": "Alex", "device_name": "Test Mac", "setup_done": True, "auto_start_ollama": False, "web_off": True,
                                   "phone_port": self.port + 2, "app_window": False})
        self.write("page-settings.json", {"settings": {}})  # else the line that offers to bring a browser's picks (bring.js) comes in over the page a second or two after it opens
        self.write("grants.json", [{"kind": "run", "what": w, "words": "Run %s commands" % w, "at": "2026-12-01T10:00:00Z"} for w in ("python3", "node")])
        day = lambda n: time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() - n * 86400))
        long = "\n\n".join("Paragraph %d of a long answer, with enough words in it to take up a line or two of the window it's shown in." % i for i in range(1, 9))
        code = "A script:\n\n`one.py`\n```python\nprint(\"one\")\nprint(\"two\")\n```\n\nAnd another:\n\n`two.py`\n```python\nprint(\"three\")\nprint(\"four\")\n```"
        moons = [("user", "What are the moons of Mars?"), ("assistant", long), ("user", "Write me two scripts"), ("assistant", code),
                 ("user", "And a page with a clock"), ("assistant", answer("clock")[0][0])]
        self.chat("moons00001", "Moons of Mars", moons, day(1))
        self.chat("tides00001", "Tides", moons[2:4] + moons[:2] + [("user", "And their months?"), ("assistant", long)], day(1.5))
        tidied = self.chat("tidied0001", "Tidied", [("user", "Tidy my pictures"), ("assistant", "Done.")], day(1.7))
        with open(tidied) as f:
            chat = json.load(f)
        chat["messages"][1]["rounds"] = [{"calls": [{"name": "organize_files", "args": {}, "shown": "Moved 3 files", "result": "Moved 3.", "undo": "u1"}]}]
        with open(tidied, "w") as f:
            json.dump(chat, f)
        self.write("file-undo.json", [{"id": "u1", "chat": "tidied0001", "at": day(1.7), "words": "Moved 3 files", "steps": []}])
        cited = self.chat("cited00001", "Rivers", [("user", "How long is the Nile?"), ("assistant", "It is long [1].")], day(1.8), docs=["d1"], no_web=True)
        with open(cited) as f:
            chat = json.load(f)
        chat["messages"][0]["doc_hits"] = [{"n": 1, "collection": "d1", "index": 0, "path": "/rivers.md", "name": "rivers.md", "heading": "Rivers", "text": "The Nile is long.", "score": 1}]
        chat["messages"][1]["cites"] = [1]
        with open(cited, "w") as f:
            json.dump(chat, f)
        self.chat("pages00001", "Pages", [("user", "Hello"), ("assistant", "Hi.")], day(1.7))
        self.chat("mixed00001", "Mixed", [("user", "A script and a page"), ("assistant", MIXED % "print(1)")], day(1.9))
        self.chat("bread00001", "Sourdough", [("user", "How long does a sourdough rise?"), ("assistant", "About a day in the fridge.")], day(2))
        self.chat("rocks00001", "Rocks", [("user", "What is basalt?"), ("assistant", long), ("user", "And granite?"), ("assistant", long), ("user", "And slate?"), ("assistant", long)], day(2.5))
        self.chat("knots00001", "Knots", [("user", "Which knot holds best?"), ("assistant", "A bowline.")], day(3))
        self.chat("draws00001", "Diagrams", [("user", "How does the router pick?"), ("assistant", "It scores them.\n\n```d2\nrouter -> expert: \"score\"\n```\n\n" + long),
                                             ("user", "And the sun?"), ("assistant", "The panels make current.\n\n```d2\nsun: \"The sun\"\nsun -> panels: \"light\"\n```\n\nThat's all.")], day(2.7))
        self.chat("plans00001", "A dungeon game", [("user", "Make me a plan for a small dungeon game"), ("assistant", PLAN)], day(2.6))
        self.chat("faulty0001", "A diagram with a slip", [("user", "Draw it"), ("assistant", "Here:\n\n```d2\na: \"SLIP\"\n```")], day(2.8))
        d2 = os.path.join(self.data, "d2", "0.11.0", "bin")  # what draws them (diagram.go), as a stand-in that says what it was given
        os.makedirs(d2)
        with open(os.path.join(d2, "d2"), "w") as f:
            f.write(D2)
        os.chmod(os.path.join(d2, "d2"), 0o755)
        for i in range(30):  # a list long enough to scroll
            self.chat("older%05d" % i, "An older chat %d" % (i + 1), [("user", "Question %d" % i), ("assistant", "Answer %d." % i)], day(40 + i))
        self.write("styles/round-1/round.json", {"name": "Round 1", "parts": [{"id": "type", "name": "Type"}, {"id": "colour", "name": "Colour"}],
                                                  "styles": [{"id": s, "name": s.title(), "file": s + ".html", "description": "A look."} for s in ("plain", "bold")]})
        for s in ("plain", "bold"):
            with open(os.path.join(styles, s + ".html"), "w") as f:
                f.write("<!doctype html><title>%s</title><h1>%s</h1>" % (s, s))
        items = [{"id": "crate-0a1b2c", "name": "crate", "kind": "object", "look": "a wooden crate", "size": 1, "facts": {}, "file": "crate-0a1b2c.png", "bytes": 4,
                  "made": day(1), "used": day(1), "uses": 1},
                 {"id": "sword-0a1b2c", "name": "sword", "kind": "weapon", "look": "an old sword", "size": 1, "facts": {}, "file": "sword-0a1b2c.png", "bytes": 4,
                  "made": day(1), "used": day(1), "uses": 0}]
        self.write("shelf/shelf.json", items)
        for it in items:
            with open(os.path.join(shelf, it["file"]), "wb") as f:
                f.write(b"\x89PNG")
        os.makedirs(os.path.join(self.work, "papers"))
        for n, words in (("rivers.md", "# Rivers\n\nThe Nile is long."), ("hills.md", "# Hills\n\nHills are low mountains.")):
            with open(os.path.join(self.work, "papers", n), "w") as f:
                f.write(words)
        os.makedirs(os.path.join(self.work, "folder"))

    def write(self, name, what):
        with open(os.path.join(self.data, name), "w") as f:
            json.dump(what, f)

    def chat(self, cid, title, messages, at, where=None, **more):
        """A chat's file, as Chimera keeps it, in its folder or in where."""
        ms = [dict(role=r, content=c, at=at, **({"model": "standin:3b", "device": "Test Mac", "local": True} if r == "assistant" else {})) for r, c in messages]
        path = os.path.join(where or os.path.join(self.data, "sessions"), cid + ".json")
        with open(path, "w") as f:
            json.dump(dict({"id": cid, "title": title, "created": at, "updated": at, "messages": ms}, **more), f)
        return path

    def change(self, cid, i, told=True, more=(), **what):
        """Changes a message in a chat's file from outside, as a script would: the file is replaced whole. told: Chimera
        hears of it at once (the chat is given its own name again) rather than at its next look at the folder. more:
        messages that come after its last one."""
        path, new = os.path.join(self.data, "sessions", cid + ".json"), os.path.join(self.work, cid + ".json")
        with open(path) as f:
            chat = json.load(f)
        was = dict(chat["messages"][i])
        chat["messages"][i].update(**what)
        chat["messages"] += more
        with open(new, "w") as f:
            json.dump(chat, f)
        os.replace(new, path)
        if told:
            self.api("PATCH", "/api/sessions/" + cid, {"title": chat["title"]})
        return was

    def start(self, program):
        env = dict(os.environ, HOME=self.home, CHIMERA_NO_AUTOPOOL="1", CHIMERA_NO_DAEMON="1", CHIMERA_CHROME="/no/chrome/here", CHIMERA_WEB_SEARCH_URL="http://127.0.0.1:1/",
                   CHIMERA_SYSINFO=os.path.join(self.work, "sysinfo.json"))
        with open(os.path.join(self.work, "sysinfo.json"), "w") as f:
            json.dump({"os": "macOS", "os_version": "15.6", "arch": "arm64", "chip": "Apple M4 Max", "ram_gb": 64, "cores": 16,
                       "gpus": [{"name": "40-core GPU", "vram_gb": 64}], "load": {"gpu": 21, "cpu": 12, "mem": 58, "others": 6}}, f)
        log = open(os.path.join(self.work, "chimera.out"), "a")
        self.proc = subprocess.Popen([program, "--data-dir", self.data, "--ui-port", str(self.port), "--hub-port", str(self.port + 1), "--no-open",
                                      "--ollama", "http://127.0.0.1:%d" % (self.port + 3), "--shell", "mac"],  # as Chimera's own window runs it, whose words it waits for
                                     stdout=log, stderr=log, stdin=subprocess.PIPE, env=env, cwd=self.work, start_new_session=True)
        end = time.time() + 60  # macOS looks a new program over before it runs for the first time
        while time.time() < end:
            try:
                return self.api("GET", "/api/ping")
            except OSError:
                time.sleep(0.05)
        raise RuntimeError("the test copy didn't start: see " + log.name)

    def api(self, method, path, body=None):
        r = urllib.request.Request("http://127.0.0.1:%d%s" % (self.port, path), method=method, data=None if body is None else json.dumps(body).encode(),
                                   headers={"X-Chimera": "1", "Content-Type": "application/json"})
        with urllib.request.urlopen(r, timeout=10) as f:
            return json.loads(f.read() or b"null")

    def quit(self, why="asked"):
        self.api("POST", "/api/quit", {"why": why})
        self.proc.wait(20)

    def kill(self):
        os.kill(self.proc.pid, signal.SIGKILL)
        self.proc.wait(10)

    def close(self):
        if self.proc and self.proc.poll() is None:
            os.kill(self.proc.pid, signal.SIGTERM)
            try:
                self.proc.wait(15)
            except subprocess.TimeoutExpired:
                self.kill()
        self.ollama.shutdown()
        self.ollama.server_close()


# ---------- the windows ----------
class Browser(cdp.Chrome):
    """A hidden Chrome, that opens windows."""

    def __init__(self, work, port):
        self.port, self.id = port, 0
        self.proc = subprocess.Popen([cdp.CHROME, "--headless=new", "--remote-debugging-port=%d" % port, "--user-data-dir=" + os.path.join(work, "chrome"),
                                      "--no-first-run", "--no-default-browser-check", "--use-mock-keychain", "--password-store=basic", "--mute-audio",
                                      "--disable-background-networking", "--disable-component-update", "--disable-updater-scheduler", "--disable-features=Translate,CalculateNativeWinOcclusion,MacAppCodeSignClone,WebUsbDeviceDetection",
                                      "--disable-backgrounding-occluded-windows", "--host-resolver-rules=MAP phone.test 127.0.0.1", "about:blank"],
                                     stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
        end = time.time() + 30
        while True:
            try:
                at = json.load(urllib.request.urlopen("http://127.0.0.1:%d/json/version" % port, timeout=2))["webSocketDebuggerUrl"]
                break
            except Exception:
                if time.time() > end:
                    self.close()
                    raise RuntimeError("Chrome didn't start")
                time.sleep(0.1)
        self.ws = cdp.WS(at)


class Window(cdp.Chrome):
    """One page in a window of its own, so two can be seen at once. Its errors are kept, its questions answered."""

    def __init__(self, browser, name, url, context=None, size=(1340, 860), before="", mobile=False):
        self.name, self.id, self.errors, self.answers, self.asked, self.held = name, 0, [], [], [], []
        self.browser, self.where = browser, {"browserContextId": context} if context else {}
        self.target = browser.call("Target.createTarget", dict(url="about:blank", newWindow=True, width=size[0], height=size[1], **self.where))["targetId"]
        self.ws = cdp.WS("ws://127.0.0.1:%d/devtools/page/%s" % (browser.port, self.target))
        self.call("Page.enable")
        self.call("Runtime.enable")
        self.call("Emulation.setDeviceMetricsOverride", {"width": size[0], "height": size[1], "deviceScaleFactor": 1, "mobile": mobile})
        if mobile:
            self.call("Emulation.setTouchEmulationEnabled", {"enabled": True})
        # Chrome keeps a list's place by itself, and a page's over a reload. Safari, which Chimera's window on a Mac
        # and a phone use, doesn't, so none of the windows here does. And whether "Chimera isn't running" was ever
        # shown, over the page's own reloads too.
        self.call("Page.addScriptToEvaluateOnNewDocument", {"source": before + """
          if (top === self) history.scrollRestoration = "manual";
          if (top === self) addEventListener("DOMContentLoaded", () => {
            document.head.insertAdjacentHTML("beforeend", "<style>* { overflow-anchor: none !important }</style>");
            const g = document.querySelector("#gone");
            if (g) new MutationObserver(() => { if (!g.hidden) sessionStorage.setItem("test-gone", Date.now()); }).observe(g, { attributes: true });
          });"""})
        self.goto(url)

    def call(self, method, params=None):
        self.id += 1
        mine = self.id
        self.ws.send(json.dumps({"id": mine, "method": method, "params": params or {}}))
        while True:
            m = json.loads(self.ws.recv())
            if m.get("id") == mine:
                if "error" in m:
                    raise RuntimeError("%s: %s" % (method, m["error"]))
                return m.get("result", {})
            if m.get("method") == "Runtime.exceptionThrown":
                d = m["params"]["exceptionDetails"]
                self.errors.append("%s %s" % (d.get("text", ""), (d.get("exception") or {}).get("description", ""))[:400])
            elif m.get("method") == "Fetch.requestPaused":
                self.held.append(m["params"]["requestId"])
            elif m.get("method") == "Page.javascriptDialogOpening":
                p = m["params"]
                self.asked.append(p["message"] or p["type"])
                self.id += 1
                self.ws.send(json.dumps({"id": self.id, "method": "Page.handleJavaScriptDialog", "params": {"accept": True, "promptText": self.answers.pop(0) if self.answers else ""}}))

    def at(self, sel):
        self.soon("document.querySelector(%s)" % json.dumps(sel), 2)
        p = self.eval("""(() => { const e = document.querySelector(%s), mid = () => { const r = e.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; };
          if (!e) return null;
          e.scrollIntoView({ block: "nearest" });
          const over = document.elementFromPoint(...mid());
          if (over && over.closest(".bar") && !e.closest(".bar")) e.scrollIntoView({ block: "center" });  // it was under Chimera's head
          return mid(); })()""" % json.dumps(sel))
        if not p:
            raise AssertionError("%s has no %s" % (self.name, sel))
        return p

    def click(self, sel):
        for _ in range(2):  # the mouse gets there first, and from then on the rows under it stay where they are
            x, y = self.at(sel)
            self.call("Input.dispatchMouseEvent", {"type": "mouseMoved", "x": x, "y": y})
        for t in ("mousePressed", "mouseReleased"):
            self.call("Input.dispatchMouseEvent", {"type": t, "x": x, "y": y, "button": "left", "clickCount": 1})

    def type(self, text):
        self.call("Input.insertText", {"text": text})

    def write(self, sel, text):
        """Clicks into a box and types there; again when the page was still being laid out under the mouse."""
        for _ in range(60):
            self.click(sel)
            if self.eval("document.activeElement === document.querySelector(%s)" % json.dumps(sel)):
                break
            time.sleep(0.1)
        else:
            raise AssertionError("%s couldn't get into %s: %s" % (self.name, sel, self.eval("""(() => { const e = document.querySelector(%s), r = e && e.getBoundingClientRect(),
              at = r && document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2), h = (x) => (x ? x.outerHTML.slice(0, 160) : "nothing");
              return ["in the way: " + h(at), "the focus is on: " + h(document.activeElement), "box: " + (r ? [r.x, r.y, r.width, r.height].map(Math.round) : "none"), "window: " + [innerWidth, innerHeight], "page: " + view]; })()""" % json.dumps(sel))))
        self.type(text)

    def key(self, key, code=0, **more):
        code = code or {"Enter": 13, "Escape": 27}.get(key, 0)
        p = dict({"key": key, "code": key, "windowsVirtualKeyCode": code}, **more)
        if key == "Enter":
            p["text"] = "\r"
        self.call("Input.dispatchKeyEvent", dict(p, type="keyDown"))
        self.call("Input.dispatchKeyEvent", dict(p, type="keyUp"))

    def soon(self, expr, within=3.0):
        """Whether the page comes to say so within that many seconds, and how long that took."""
        t0 = time.time()
        while True:
            try:
                if self.eval("!!(%s)" % expr):
                    return True, time.time() - t0
            except RuntimeError:
                pass  # its page is being opened again
            if time.time() - t0 > within:
                return False, within
            time.sleep(0.03)

    def sees(self, what, expr, within=3.0, more=""):
        ok, took = self.soon(expr, within)
        if ok:
            if within == 3.0:  # the others wait for something that takes its time
                times.append((took, "%s: %s" % (self.name, what)))
        elif more:
            try:
                more = self.eval(more)
            except RuntimeError as e:
                more = e
        return check("%s sees %s%s" % (self.name, what, " (%.2f s)" % took if ok else ""), ok, more)

    def keeps(self, what, expr, more=""):
        return check("%s keeps %s" % (self.name, what), self.eval("!!(%s)" % expr), self.eval(more) if more else "")

    def open(self, view):
        self.eval("setView(%s)" % json.dumps(view))

    def chat(self, cid):
        """Opens a chat by its row in the list."""
        if self.eval("view") != "chat":
            self.open("chat")
            self.soon("live.asked.list && !live.asking.has('list') && chat.current")
        self.click(ROW_SEL % cid)
        ok, _ = self.soon("chat.current === %s && live.shown === chat.current && !live.opening" % json.dumps(cid))
        if not ok:
            raise AssertionError("%s didn't open %s: %s" % (self.name, cid, self.eval("[view, chat.current, live.shown, live.opening, live.ok, !!$('#menu'), chat.sessions.length, $('#toast').textContent]")))

    def say(self, words):
        """Sends a message, as a person does."""
        self.write("#prompt", words)
        self.key("Enter")

    def hide(self):
        """Another tab in front of it in its window: nobody can see it now. The page opens that tab itself, since one
        that's asked of Chrome may come up in another window, with this one still in sight."""
        self.browser.call("Target.activateTarget", {"targetId": self.target})
        self.call("Runtime.evaluate", {"expression": "void window.open('about:blank')", "userGesture": True})
        for t in self.browser.call("Target.getTargets")["targetInfos"]:
            if t.get("openerId") == self.target:
                self.cover = t["targetId"]
        if not self.soon("document.hidden", 2)[0]:
            raise AssertionError("%s can't be hidden" % self.name)

    def show(self):
        self.browser.call("Target.activateTarget", {"targetId": self.target})
        self.browser.call("Target.closeTarget", {"targetId": self.cover})


ROWS = "$$('#chat-tree .chat-row')"
ROW = "$('.chat-row[data-chat=\"%s\"]')"
ROW_SEL = '.chat-open[data-session="%s"]'
MSGS = "$$('#messages > .msg')"
SAYS = "(%s.at(-1).querySelector('.body') || {}).textContent" % MSGS


# ---------- the parts ----------
def part_list(c, a, b, phone):
    a.chat("bread00001")
    b.chat("moons00001")
    b.write("#prompt", "half a thought")
    # A chat made in one window, and its light while its reply is written.
    a.eval("newChat()")
    a.say("Tell me slowly 12")
    b.sees("a new chat in its list", ROWS + ".some((r) => r.textContent.includes('Tell me slowly'))", more=ROWS + ".slice(0, 5).map((r) => r.textContent.trim()).join(' | ')")
    b.sees("that its reply is being written", ROWS + "[0].querySelector('.led.pulse')")
    b.sees("that it's written", "!" + ROWS + "[0].querySelector('.led.pulse')", 6)
    new = a.eval("chat.current")
    # Renamed and moved into a new group.
    a.click('[data-chat-menu="%s"]' % new)
    a.eval("[...document.querySelectorAll('#menu button')].find((x) => x.textContent.trim() === 'Rename').click()")
    a.type("A better name")
    a.key("Enter")
    b.sees("a chat's new name", ROW % new + ".textContent.includes('A better name')")
    a.answers = ["Space"]
    a.eval("newGroup(['%s'])" % new)
    b.sees("a new group with the chat in it", "%s && %s.closest('.group') && %s.closest('.group').textContent.includes('Space')" % ((ROW % new,) * 3))
    gid = a.eval("chat.groups[0].id")
    a.click('[data-group-toggle="%s"]' % gid)
    a.soon("%s.hidden || $('.group.folded')" % (ROW % new))
    c.api("PATCH", "/api/chat-groups/" + gid, {"name": "Outer space"})
    b.sees("the group's new name", "$('.group .group-name').textContent === 'Outer space'")
    b.keeps("its own groups open when another window folds one", "!$('.group.folded')")
    a.keeps("the group it folded folded", "!!$('.group.folded')")
    b.keeps("what's typed in its message box, and the focus there", "$('#prompt').value === 'half a thought' && document.activeElement.id === 'prompt'")
    # In the middle of things: a menu, a title half typed.
    b.click('[data-chat-menu="knots00001"]')
    c.api("PATCH", "/api/sessions/bread00001", {"title": "Rye bread"})
    a.sees("another new name", ROW % "bread00001" + ".textContent.includes('Rye bread')")
    time.sleep(0.5)
    b.keeps("its menu open", "!!$('#menu') && !%s.textContent.includes('Rye')" % (ROW % "bread00001"))
    b.eval("[...document.querySelectorAll('#menu button')].find((x) => x.textContent.trim() === 'Rename').click()")
    b.type("The best kn")
    c.api("PATCH", "/api/sessions/bread00001", {"title": "Rye loaf"})
    time.sleep(0.9)
    b.keeps("a title half typed", "$('.rename').value === 'The best kn' && document.activeElement === $('.rename')")
    b.type("ot")
    b.key("Enter")
    a.sees("the title once it's typed", ROW % "knots00001" + ".textContent.includes('The best knot')")
    b.sees("what changed meanwhile", ROW % "bread00001" + ".textContent.includes('Rye loaf')")
    # The box closed with nothing changed goes, and the list goes on.
    for how in ("Escape", "a click elsewhere"):
        b.eval("startRename('knots00001')")
        b.key("Escape") if how == "Escape" else b.click("#prompt")
        b.sees("the title as it was, after %s" % how, "!$('.rename') && %s.textContent.includes('The best knot')" % (ROW % "knots00001"))
        c.api("PATCH", "/api/sessions/bread00001", {"title": "Rye " + how})
        b.sees("another name after it", ROW % "bread00001" + ".textContent.includes('Rye %s')" % how)
    c.api("PATCH", "/api/sessions/bread00001", {"title": "Rye loaf"})
    b.sees("that name again", ROW % "bread00001" + ".textContent.includes('Rye loaf')")
    # Another chat begins to wait for an answer while a title is typed.
    b.eval("startRename('knots00001')")
    b.eval("$('.rename').select()")
    b.type("The bes")
    b.eval("S = livePatch(S, { set: { asks: [{ session: 'moons00001', gen: 'g1', id: 'q1', title: 'May it?' }] } }); render()")
    time.sleep(0.3)
    b.keeps("the title half typed under a question in another chat", "($('.rename') || {}).value === 'The bes' && document.activeElement === $('.rename')", "document.activeElement.outerHTML.slice(0, 80)")
    check("and it isn't saved", c.api("GET", "/api/sessions/knots00001")["title"] == "The best knot", c.api("GET", "/api/sessions/knots00001")["title"])
    b.key("Escape")
    b.sees("the light of the chat that waits", ROW % "moons00001" + ".querySelector('.led.amber')")
    b.eval("S = livePatch(S, { gone: ['asks'] }); render()")
    # The rows stay put while the mouse is on its way to one, and a button that's pressed goes on being there.
    x, y = b.at(ROW_SEL % "knots00001")
    for i in range(12):
        b.call("Input.dispatchMouseEvent", {"type": "mouseMoved", "x": x, "y": y + i % 2})
        if i == 1:
            c.api("PATCH", "/api/sessions/bread00001", {"title": "Rye rolls"})
        time.sleep(0.1)
    b.keeps("its rows where they are while the mouse moves", ROW % "bread00001" + ".textContent.includes('Rye loaf')")
    # Nor when the list was already asked for as the mouse set off: here its answer takes half a second.
    b.sees("the new name once it rests", ROW % "bread00001" + ".textContent.includes('Rye rolls')")
    b.eval("window.__fetch = window.fetch; window.fetch = async (u, o) => { const r = await window.__fetch(u, o); if (u === '/api/sessions') await new Promise((d) => setTimeout(d, 500)); return r; }; 0")
    c.api("PATCH", "/api/sessions/bread00001", {"title": "Rye loaf"})
    b.soon("live.asking.has('list')")
    for i in range(10):
        b.call("Input.dispatchMouseEvent", {"type": "mouseMoved", "x": x, "y": y + i % 2})
        time.sleep(0.1)
    b.keeps("its rows still though their answer has come", ROW % "bread00001" + ".textContent.includes('Rye rolls')")
    b.eval("window.fetch = window.__fetch; 0")
    b.sees("that name too, once it rests", ROW % "bread00001" + ".textContent.includes('Rye loaf')")
    x, y = b.at(ROW_SEL % "knots00001")  # at midnight "Yesterday" comes in above it
    for i in range(3):
        b.call("Input.dispatchMouseEvent", {"type": "mouseMoved", "x": x, "y": y + i % 2})
    c.api("PATCH", "/api/sessions/bread00001", {"title": "Rye rolls"})
    b.call("Input.dispatchMouseEvent", {"type": "mousePressed", "x": x, "y": y, "button": "left", "clickCount": 1})
    time.sleep(0.8)
    b.keeps("them while one is pressed", ROW % "bread00001" + ".textContent.includes('Rye loaf')")
    b.call("Input.dispatchMouseEvent", {"type": "mouseReleased", "x": x, "y": y, "button": "left", "clickCount": 1})
    b.sees("the chat it clicked", "chat.current === 'knots00001' && live.shown === 'knots00001'")
    b.sees("the new name after that", ROW % "bread00001" + ".textContent.includes('Rye rolls')")
    # The list keeps its place, and the row under the keys its focus.
    b.eval("(() => { const t = $('#chat-tree'), r = %s; t.scrollTop += r.getBoundingClientRect().top - t.getBoundingClientRect().top - 3; r.querySelector('.chat-open').focus({ preventScroll: true }); })()" % (ROW % "older00010"))
    y = b.eval("%s.getBoundingClientRect().top" % (ROW % "older00010"))
    c.api("PATCH", "/api/sessions/older00020", {"title": "Seen again"})
    b.sees("a name further down", ROW % "older00020" + ".textContent.includes('Seen again')")
    b.keeps("its place in the list", "Math.abs(%s.getBoundingClientRect().top - %f) < 2" % (ROW % "older00010", y), "$('#chat-tree').scrollTop")
    c.api("POST", "/api/sessions/delete", {"ids": ["older00001"]})
    c.chat("fresh00001", "A chat on top", [("user", "Hi"), ("assistant", "Hello.")], time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()))
    c.api("PATCH", "/api/sessions/fresh00001", {"title": "On top"})
    b.sees("a new chat above them", ROW % "fresh00001", more=ROWS + "[0].textContent")
    b.keeps("its place in the list with one more on top", "Math.abs(%s.getBoundingClientRect().top - %f) < 2" % (ROW % "older00010", y), "$('#chat-tree').scrollTop")
    y = b.eval("%s.getBoundingClientRect().top" % (ROW % "older00010"))
    c.api("POST", "/api/sessions/delete", {"ids": ["older00009"]})  # the topmost in sight, by a hair
    b.sees("the row go that the list was held by", "!" + ROW % "older00009")
    b.keeps("its place in the list all the same", "Math.abs(%s.getBoundingClientRect().top - %f) < 2" % (ROW % "older00010", y), "$('#chat-tree').scrollTop")
    y = b.eval("%s.getBoundingClientRect().top" % (ROW % "older00012"))
    c.api("POST", "/api/sessions/delete", {"ids": ["older00011"]})
    b.sees("one of its rows go", "!" + ROW % "older00011")
    y -= b.eval("%s.getBoundingClientRect().height" % (ROW % "older00012"))
    b.keeps("the rows above it where they were", "Math.abs(%s.getBoundingClientRect().top - %f) < 2" % (ROW % "older00012", y))
    b.keeps("the row that has the focus", "document.activeElement === %s.querySelector('.chat-open')" % (ROW % "older00010"), "document.activeElement.outerHTML.slice(0, 120)")
    c.api("DELETE", "/api/chat-groups/" + gid)
    b.sees("that the group went and its chat stayed", "!$('.group') && !!" + ROW % new)
    b.eval("$('#prompt').value = ''")


def part_chat(c, a, b, phone):
    a.chat("cited00001")
    a.keeps("a chat's citations, its docs and that it's off the web", "$('#messages .cite') && /From your docs/.test($('#messages .docs-cited').textContent) && chat.sess.docs[0] === 'd1' && chat.sess.no_web")
    a.chat("moons00001")
    b.chat("moons00001")
    b.sees("the page in the chat play", "(() => { addEventListener('message', (e) => { if (e.data && e.data.playing) window.__born = e.data.playing; }); return true; })()")
    b.eval("$('#messages').scrollTop = 1e6")
    ok, _ = b.soon("!!window.__born", 6)
    check("the page in the chat plays", ok)
    born = b.eval("window.__born")
    b.write("#prompt", "words of my own")
    b.eval("$('#prompt').setSelectionRange(6, 8)")
    # A message sent in one window, its reply written in both. B looks at something further up.
    b.eval("$('#messages').scrollTop = 40")
    b.eval("window.__at = %s[1].getBoundingClientRect().top" % MSGS)
    a.say("Say it slowly 40")
    b.sees("the other window's message", MSGS + ".length === 8 && %s[6].textContent.includes('Say it slowly')" % MSGS, more=MSGS + ".length")
    b.sees("the reply as it's written", "chat.busy && /word3/.test(%s)" % SAYS)
    b.keeps("its place, with a way down", "Math.abs(%s[1].getBoundingClientRect().top - window.__at) < 2 && !$('#to-bottom').hidden" % MSGS, "$('#messages').scrollTop")
    b.keeps("its words, the caret and the focus", "$('#prompt').value === 'words of my own' && $('#prompt').selectionStart === 6 && $('#prompt').selectionEnd === 8 && document.activeElement.id === 'prompt'")
    b.keeps("the page playing", "window.__born === %s && $$('#messages iframe').length === 1" % json.dumps(born), "[window.__born, $$('#messages iframe').length]")
    b.sees("the reply's end", "!chat.busy && /and done/.test(%s)" % SAYS, 8)
    b.keeps("the page playing to the end", "window.__born === %s" % json.dumps(born))
    # Ratings and code changed by hand.
    last = MSGS + ".at(-1)"
    a.click("#messages > .msg:last-of-type .thumb")
    b.sees("the reply's thumb", last + ".querySelector('.thumb').classList.contains('on')", more=last + ".querySelector('.rate') ? '' : 'no thumbs'")
    b.eval("%s[3].querySelectorAll('[data-code-act=edit]')[1].click()" % MSGS)
    b.soon("!!$('.code.editing .ce-input')")
    b.eval("(() => { const t = $('.ce-input'); t.focus(); t.setSelectionRange(0, 0); })()")
    b.type("# mine\n")
    a.eval("%s[3].querySelector('[data-code-act=edit]').click()" % MSGS)
    a.soon("!!$('.code.editing .ce-input')")
    a.eval("(() => { const t = $('.ce-input'); t.focus(); t.setSelectionRange(0, 0); })()")
    b.eval("$('#messages').scrollTop += %s[6].getBoundingClientRect().top - $('#messages').getBoundingClientRect().top" % MSGS)
    y = b.eval("%s[6].getBoundingClientRect().top" % MSGS)
    a.type("# theirs\n" + "# one more line\n" * 9)
    a.click(".code.editing [data-code-act=save-edit]")
    b.sees("code changed by hand in another window", "%s[3].querySelector('.code pre').textContent.startsWith('# theirs')" % MSGS)
    b.keeps("its place, with more above it", "Math.abs(%s[6].getBoundingClientRect().top - %f) < 2" % (MSGS, y), "[%s[6].getBoundingClientRect().top, $('#messages').scrollHeight - $('#messages').scrollTop - $('#messages').clientHeight]" % MSGS)
    b.keeps("the code it's changing itself", "$('.code.editing .ce-input').value.startsWith('# mine') && document.activeElement === $('.ce-input')")
    b.click(".code.editing [data-code-act=save-edit]")
    a.sees("that change too", "%s[3].querySelectorAll('.code pre')[1].textContent.startsWith('# mine')" % MSGS)
    a.keeps("its own", "%s[3].querySelector('.code pre').textContent.startsWith('# theirs')" % MSGS)
    # A message being changed in one window while another writes a reply again.
    b.eval("%s[2].querySelector('[data-msg-act=edit]').click()" % MSGS)
    b.soon("!!$('.edit-form textarea')")
    b.type(" please")
    a.eval("%s.querySelector('[data-msg-act=regen]').click()" % last)
    b.sees("a reply written again", "chat.busy && %s.length === 8 && /word1/.test(%s) && !/and done/.test(%s)" % (MSGS, SAYS, SAYS))
    b.keeps("the message it's changing", "/ please$/.test($('.edit-form textarea').value)", "($('.edit-form textarea') || {}).value")
    b.sees("its end", "!chat.busy && /and done/.test(%s)" % SAYS, 8)
    b.keeps("the message it's changing to the end", "/ please$/.test($('.edit-form textarea').value)")
    # The same message changed in the other window, and sent: what came after it goes, in both.
    a.eval("%s[2].querySelector('[data-msg-act=edit]').click()" % MSGS)
    a.soon("!!$('.edit-form textarea')")
    a.type(", short ones")
    a.eval("$('.edit-form').requestSubmit ? $('.edit-form').requestSubmit() : 0")
    b.sees("what came after it gone", "%s.length === 4 && %s.includes('A short answer')" % (MSGS, SAYS), more="[%s.length, %s]" % (MSGS, SAYS))
    b.keeps("its own version of the message, still being typed", "/ please$/.test(%s[2].querySelector('.edit-form textarea').value)" % MSGS)
    b.eval("$('.edit-form .quiet').click()")
    b.sees("a message changed, and what came after it gone", "%s.length === 4 && %s[2].textContent.includes('short ones') && %s.includes('A short answer')" % (MSGS, MSGS, SAYS),
           more="[%s.length, %s]" % (MSGS, SAYS))
    b.keeps("its words through it all", "$('#prompt').value === 'words of my own'")
    # While files of its own go up, the chat itself is left alone. Its row in the list says where it belongs meanwhile.
    gid = c.api("POST", "/api/chat-groups", {"name": "Sky"})["id"]
    b.eval("chat.uploadCtl = new AbortController(); 0")
    c.api("PATCH", "/api/sessions/moons00001", {"group": gid, "folder": os.path.join(c.work, "folder")})
    b.sees("the group its chat was put in, and its folder", "chat.sess.group === '%s' && /folder$/.test(chat.sess.folder)" % gid, more="[chat.sess.group, chat.sess.folder]")
    c.api("PATCH", "/api/sessions/moons00001", {"group": "", "folder": ""})
    b.sees("that it was taken out again", "!chat.sess.group && !chat.sess.folder", more="[chat.sess.group, chat.sess.folder]")
    b.eval("chat.uploadCtl = null; 0")
    c.api("DELETE", "/api/chat-groups/" + gid)
    a.keeps("one of each message", MSGS + ".length === 4")
    # And after all that a chat reads as it does when it's opened anew.
    for w in (a, b):
        now = w.eval("$('#messages').innerText")
        w.eval("openSession('moons00001')")
        w.soon("live.shown === 'moons00001' && !live.opening && %s.length === 4" % MSGS)
        new = w.eval("$('#messages').innerText")
        check("%s's chat reads as it does opened anew" % w.name, now == new, "\n".join(x for x in __import__("difflib").unified_diff(now.split("\n"), new.split("\n"), lineterm="", n=0)))


def part_page(c, a, b, phone):
    """A page that has just been written plays on as its reply is saved, where it was asked for and in the other window."""
    for w in (a, b):
        w.chat("pages00001")
        w.eval(PLAYS)
    a.say("Make a page with a clock")
    for w in (a, b):
        w.sees("a page that has just been written", "window.__plays[0]", 6)
    time.sleep(2)  # saved, and looked at again by both
    for w in (a, b):
        w.keeps("it playing", "window.__plays[0].size === 1 && $$('#messages iframe').length === 1 && %s.length === 4" % MSGS, "window.__plays[0].size")
    c.change("pages00001", 3, note="It ran here.")
    for w in (a, b):
        w.sees("a note on that reply", "$('#messages > .msg:last-child .note').textContent.includes('It ran here')", 7)
    time.sleep(0.5)
    for w in (a, b):
        w.keeps("its page playing under the note", "window.__plays[0].size === 1 && $$('#messages iframe').length === 1", "window.__plays[0].size")
    # The box under a page that says what to change in it goes with the page: what comes meanwhile waits for it.
    b.click("#messages > .msg:last-child [data-msg-act=change]")
    b.soon("$('.change-form textarea')")
    b.type("Make it blue")
    a.eval("""{ const s = $("#sel-model"); s.value = "here:other:3b"; s.dispatchEvent(new Event("change", { bubbles: true })); }""")
    b.eval("$('#messages').scrollTop = 1e6")
    a.say("One more thing" + "\nand a line of it" * 12)
    a.soon("!chat.busy && /One more thing/.test(%s)" % SAYS, 5)
    time.sleep(0.8)
    b.keeps("the change it's describing", "$('.change-form textarea').value === 'Make it blue' && %s.length === 4" % MSGS, MSGS + ".length")
    b.eval("$('.change-form textarea').value = ''")
    b.sees("what came meanwhile, once it's done", "%s.length === 6 && /One more thing/.test(%s)" % (MSGS, SAYS), more=MSGS + ".length")
    b.keeps("to the end of the chat", "$('#messages').scrollHeight - $('#messages').scrollTop - $('#messages').clientHeight < 5", "$('#messages').scrollHeight - $('#messages').scrollTop - $('#messages').clientHeight")
    b.sees("the model the chat went on with", "$('#sel-model').value === 'here:other:3b'", more="$('#sel-model').value")
    b.keeps("the page playing", "window.__plays[0].size === 1")
    a.eval("""{ const s = $("#sel-model"); s.value = "here:standin:3b"; s.dispatchEvent(new Event("change", { bubbles: true })); }""")
    a.say("Say it slowly 10")
    b.sees("that it goes on with another", "!chat.busy && /and done/.test(%s) && $('#sel-model').value === 'here:standin:3b'" % SAYS, 5, "$('#sel-model').value")
    # Both send at once: one is taken, and the other window keeps its words.
    for w in (a, b):
        w.eval("$('#prompt').value = 'Now from %s, slowly 10'" % w.name)
    a.eval("$('#composer').requestSubmit()")
    b.eval("$('#composer').requestSubmit()")
    for w in (a, b):
        w.sees("one of two messages sent at once, and its reply", "!chat.busy && $$('#messages > .msg.assistant').some((x) => /and done/.test(x.textContent))", 6, MSGS + ".map((x) => x.textContent.slice(0, 40))")
    got = c.api("GET", "/api/sessions/pages00001")["messages"]
    taken = [m["content"][9:10] for m in got if m["content"].startswith("Now from")]
    check("one of the two was taken", len(got) == 10 and len(taken) == 1, [m["content"][:30] for m in got])
    other = b if taken == ["A"] else a
    other.keeps("its own words, after those", "%s.length === 12 && %s[10].textContent.includes('Now from %s')" % (MSGS, MSGS, other.name), MSGS + ".map((x) => x.textContent.slice(0, 40))")


def part_code(c, a, b, phone):
    """A reply's code changed in the other window while this one is at the same block, or reads another."""
    for w in (a, b):
        w.chat("tides00001")
    edit = "%s[1].querySelectorAll('[data-code-act=edit]')[%d].click()"
    b.eval("(() => { const p = $('#messages .code pre'), g = document.createRange(); g.selectNodeContents(p); getSelection().removeAllRanges(); getSelection().addRange(g); window.__code = p; })()")
    a.eval(edit % (MSGS, 1))
    a.soon("!!$('.ce-input')")
    a.type("# mine\n")
    a.eval("$('.code.editing [data-code-act=save-edit]').click()")
    b.sees("code changed there", "$$('#messages .code pre')[1].textContent.startsWith('# mine')", more="$$('#messages .code pre')[1].textContent")
    b.keeps("the code beside it, and what's selected in it", "window.__code.isConnected && /print..one/.test(getSelection().toString())", "[window.__code.isConnected, getSelection().toString()]")
    for w in (a, b):
        w.eval(edit % (MSGS, 0))
        w.soon("!!$('.ce-input')")
        w.type("# from %s\n" % w.name)
    a.eval("$('.code.editing [data-code-act=save-edit]').click()")
    a.sees("its change", "!$('.code.editing') && $('#messages .code pre').textContent.startsWith('# from A')")
    time.sleep(0.8)
    b.keeps("its own words in the same block", "$('.ce-input').value.startsWith('# from B')")
    b.eval("$('.code.editing [data-code-act=cancel-edit]').click()")
    b.sees("the other window's version once it lets go of its own", "!$('.code.editing') && $('#messages .code pre').textContent.startsWith('# from A')", more="$('#messages .code pre').textContent")
    # What a model did to files, put back in the other window.
    for w in (a, b):
        w.chat("tidied0001")
        w.sees("Undo under what was done to files", "!!$('#messages .undos [data-undo=u1]')")
    a.click("#messages .undos [data-undo=u1]")
    b.sees("that it was undone", "!$('#messages .undos [data-undo]') && $('#messages .undos .file-card.done')", more="$('#messages .undos').outerHTML.slice(0, 300)")


DRAWN = "$$('#messages .preview.drawn img').filter((i) => i.complete && i.naturalWidth)"
AT_END = "(() => { const m = $('#messages'); return m.scrollHeight - m.scrollTop - m.clientHeight < 5; })()"


def part_diagrams(c, a, b, phone):
    """A diagram in a reply is drawn once it's near, without moving what's being read, and follows its text in both windows."""
    for w in (a, b):
        w.chat("draws00001")
        w.sees("the diagram at the end of the chat", DRAWN + ".length === 1", 6, "$('#messages').innerText.slice(-300)")
        w.keeps("the end of the chat in sight", AT_END)
        w.keeps("its text out of sight", "!$$('#messages .code pre')[1].getClientRects().length")
    # Scrolled up a little at a time, until the first one is near and drawn above what's being read.
    b.eval("""window.__moved = []; (async () => { const m = $('#messages'), at = () => %s[2].getBoundingClientRect().top;
      for (let i = 0; i < 80 && m.scrollTop > 0 && %s.length < 2; i++) { const was = at(), top = m.scrollTop; m.scrollTop -= 30; const went = top - m.scrollTop;
        await new Promise((r) => setTimeout(r, 40)); const d = at() - was - went; if (Math.abs(d) > 1) __moved.push(Math.round(d)); } window.__up = true; })(); 0""" % (MSGS, DRAWN))
    b.sees("the first one, once it's near", "window.__up && %s.length === 2" % DRAWN, 8)
    b.keeps("what's being read where it was", "!__moved.length", "__moved.join()")
    # Its text, changed by hand in one window.
    a.click("#messages > .msg:last-child [data-code-act=code]")
    a.sees("the text", "%s.at(-1).querySelector('.code pre').getClientRects().length && !%s.at(-1).querySelector('.preview').getClientRects().length" % (MSGS, MSGS))
    a.click("#messages > .msg:last-child [data-code-act=edit]")
    a.soon("!!$('.ce-input')")
    a.eval("(() => { const t = $('.ce-input'); t.value = t.value.replace('The sun', 'Our star'); t.dispatchEvent(new Event('input', { bubbles: true })); $('.code.editing [data-code-act=save-edit]').click(); })()")
    b.eval("$('#messages').scrollTop = 1e6")
    b.sees("the diagram as it was changed there", "%s.some((i) => /Our star/.test(i.alt))" % DRAWN, 5, "$$('#messages .dg').map((i) => i.alt)")
    a.click("#messages > .msg:last-child [data-code-act=preview]")
    a.sees("it too", "%s.some((i) => /Our star/.test(i.alt))" % DRAWN, 5, "$$('#messages .dg').map((i) => i.alt)")
    # One that can't be drawn keeps its text, says why, and can go back to the model.
    a.chat("faulty0001")
    a.sees("why one can't be drawn", "/can't be drawn. D2 couldn't draw it: it slipped/.test(($('.dg-told') || {}).textContent) && $('#messages .code pre').getClientRects().length", 5, "$('#messages').innerText")
    a.click(".dg-told [data-code-act=askdiagram]")
    a.sees("the words that ask for it again", "/it slipped/.test($('#prompt').value) && $('#prompt').value.includes('```d2')")
    a.eval("$('#prompt').value = ''")
    for w in (a, b):
        w.eval("document.activeElement.blur()")


class Board:
    """The drawing board in a window, which is a page of its own origin: reached through its own DevTools target."""

    def __init__(self, w, home):
        end = time.time() + 10
        while True:
            # The windows' boards look alike from outside: this window's is the one inside its page.
            here = {f["frame"]["id"] for f in w.call("Page.getFrameTree")["frameTree"].get("childFrames", [])}
            for t in json.load(urllib.request.urlopen("http://127.0.0.1:%d/json/list" % w.browser.port)):
                if t.get("url", "").endswith("/plan-board") and (t["id"] in here or t.get("parentId") == w.target):
                    self.ws, self.id, self.w = cdp.WS(t["webSocketDebuggerUrl"]), 0, w
                    return
            if time.time() > end:
                raise RuntimeError("the board isn't there")
            time.sleep(0.05)

    def call(self, method, params=None):
        self.id += 1
        self.ws.send(json.dumps({"id": self.id, "method": method, "params": params or {}}))
        while True:
            m = json.loads(self.ws.recv())
            if m.get("id") == self.id:
                return m.get("result", {})

    def eval(self, expr):
        return self.call("Runtime.evaluate", {"expression": expr, "returnByValue": True, "awaitPromise": True}).get("result", {}).get("value")

    def rows(self):
        return self.eval("window.board && board.plan() ? board.plan().rows.map((r) => r.map((s) => s.name).join(' + ')).join(' / ') : ''")

    def shows(self, what, rows, within=5):
        t = time.time()
        while self.rows() != rows and time.time() - t < within:
            time.sleep(0.05)
        return check("%s shows %s" % (self.w.name, what), self.rows() == rows, self.rows())

    def where(self, name):
        """The middle of a step's box in the window."""
        x, y = self.eval("""(() => { const s = board.plan().rows.flat().find((x) => x.name === %s), p = board.laid().get(s.id), a = board.api.getAppState(), z = a.zoom.value, d = document.querySelector("#draw").getBoundingClientRect();
          return [d.left + (p.x + p.w / 2 + a.scrollX) * z, d.top + (p.y + p.h / 2 + a.scrollY) * z]; })()""" % json.dumps(name))
        fx, fy = self.w.eval("(() => { const r = $('.plan-board iframe').getBoundingClientRect(); return [r.x, r.y]; })()")
        return x + fx, y + fy


def part_plans(c, a, b, phone):
    """A plan is changed as a drawing, by mouse and on a phone by finger; the model's told, and the drawing stays with its reply."""
    steps = "Decide the rules / Draw the characters + Build the level / Write the combat / Test with a friend"
    a.chat("plans00001")
    a.sees("the way to change a plan", "$$('#messages [data-msg-act=plan]').some((x) => x.getClientRects().length)", 3, "$$('#messages .msg:last-child [data-msg-act]').map((x) => [x.dataset.msgAct, x.hidden])")
    a.click("#messages > .msg:last-child [data-msg-act=plan]")
    a.sees("the board's place", "!!$('.plan-board iframe')", 3)
    d = Board(a, c)
    d.shows("the plan as a drawing", steps)
    # The last step, dragged to between the first two rows.
    x, y = d.where("Test with a friend")
    to = (d.where("Decide the rules")[1] + d.where("Build the level")[1]) / 2
    for i, t in enumerate(["mouseMoved", "mousePressed"] + ["mouseMoved"] * 10 + ["mouseReleased"]):
        k = max(0, min(10, i - 1)) / 10
        a.call("Input.dispatchMouseEvent", {"type": t, "x": x, "y": y + (to - y) * k, "button": "left", "buttons": 1, "clickCount": 1})
        time.sleep(0.02)
    d.shows("the step where it was dropped", "Decide the rules / Test with a friend / Draw the characters + Build the level / Write the combat")
    a.sees("what the model will be told", "/“Test with a friend” was moved: now it comes after “Decide the rules” and before “Draw the characters” and “Build the level”/.test($('.plan-said').innerText)", 3, "$('.plan-said').innerText")
    a.click("[data-plan=tell]")
    a.sees("it in the message box", "!$('.plan-board') && /^I changed your plan “A dungeon game in a weekend” in its drawing:/.test($('#prompt').value)", 3, "$('#prompt').value.slice(0, 200)")
    a.eval("$('#prompt').value = ''; $('#prompt').dispatchEvent(new Event('input', { bubbles: true }))")
    b.chat("plans00001")
    b.sees("that there's a drawing", "!!$('#messages > .msg:last-child')._m.drawing", 4)
    b.click("#messages > .msg:last-child [data-msg-act=plan]")
    e = Board(b, c)
    e.shows("the plan as it was left in the other window", "Decide the rules / Test with a friend / Draw the characters + Build the level / Write the combat")
    b.sees("a way to start over", "!$('[data-plan=over]').disabled", 3)
    b.click("[data-plan=over]")
    e.shows("it as the model wrote it, started over", steps)
    b.click("[data-plan=close]")
    # A phone's page, by finger: through the phones' own door.
    c.api("POST", "/api/phone", {"on": True})
    key = next(x["pair"] for x in c.api("GET", "/api/phone")["addresses"]).split("k=")[1]
    p = phone("http://phone.test:%d/pair?k=%s" % (c.port + 2, key))
    p.soon("typeof chat !== 'undefined' && document.documentElement.classList.contains('remote') && !!S", 8)
    p.open("chat")
    p.soon("chat.sessions.length > 3")
    p.eval("openSession('plans00001')")
    p.soon("live.shown === 'plans00001' && $$('#messages > .msg').length === 2")
    p.click("#messages > .msg:last-child [data-msg-act=plan]")
    f = Board(p, c)
    f.shows("the plan as a drawing", steps)
    x, y = f.where("Write the combat")
    to = (f.where("Decide the rules")[1] + f.where("Build the level")[1]) / 2
    for i in range(12):
        p.call("Input.dispatchTouchEvent", {"type": "touchStart" if not i else "touchEnd" if i == 11 else "touchMove", "touchPoints": [] if i == 11 else [{"x": x, "y": y + (to - y) * i / 10}]})
        time.sleep(0.02)
    f.shows("the step where a finger dropped it", "Decide the rules / Write the combat / Draw the characters + Build the level / Test with a friend")
    p.click("[data-plan=close]")
    end = time.time() + 4
    while time.time() < end and not c.api("GET", "/api/sessions/plans00001")["messages"][1].get("drawing"):
        time.sleep(0.05)
    check("what a phone drew is kept", bool(c.api("GET", "/api/sessions/plans00001")["messages"][1].get("drawing")))
    p.goto("about:blank")
    c.api("POST", "/api/phone", {"on": False})


def part_unsent(c, a, b, phone):
    """A message that never got into the chat: its buttons send its words, and what's in the chat stays."""
    said = lambda cid: [m["content"][:24] for m in c.api("GET", "/api/sessions/" + cid)["messages"]]
    for cid, press in (("older00006", "%s.at(-1).querySelector('[data-msg-act=regen]').click()" % MSGS),
                       ("older00007", "(() => { const u = %s.at(-2); u.querySelector('[data-msg-act=edit]').click(); u.querySelector('.edit-form').requestSubmit(); })()" % MSGS)):
        for w in (a, b):
            w.chat(cid)
        a.eval("$('#prompt').value = 'The first, slowly 8'; $('#composer').requestSubmit()")
        b.eval("$('#prompt').value = 'The second'; $('#composer').requestSubmit()")
        b.sees("that its message was refused", "%s.at(-1)._m.error" % MSGS)
        b.sees("the other window's, written to its end", "!chat.busy && %s.some((x) => /and done/.test(x.textContent))" % MSGS, 6)
        b.eval(press)
        b.sees("its own answered in the end", "!chat.busy && /answer to: The second/.test(%s)" % SAYS, 6, SAYS)
        got = said(cid)
        check("both are in the chat, each with its reply", len(got) == 6 and got[2].startswith("The first") and got[4] == "The second", got)
    # The connection breaks when the message has arrived and Chimera's answer hasn't come back.
    b.chat("older00008")
    b.eval("window.__fetch = window.fetch; window.fetch = (u, o) => { if (u !== '/api/chat') return window.__fetch(u, o); window.__fetch(u, { ...o, signal: undefined }).catch(() => {}); return Promise.reject(new TypeError('gone')); }; 0")
    b.say("It got there")
    b.sees("the reply to it", "!chat.busy && /answer to: It got there/.test(%s)" % SAYS, 6, SAYS)
    b.eval("window.fetch = window.__fetch; 0")
    b.keeps("the message once", MSGS + ".length === 4", MSGS + ".map((x) => x.textContent.slice(0, 40))")
    # Both write the last reply again at once: one of them does, and both show that.
    for w in (a, b):
        w.chat("older00005")
    for w in (a, b):
        w.eval("%s.at(-1).querySelector('[data-msg-act=regen]').click()" % MSGS)
    for w in (a, b):
        w.sees("one reply, written again", "!chat.busy && %s.length === 2 && /A short answer/.test(%s)" % (MSGS, SAYS), 6, MSGS + ".map((x) => x.textContent.slice(0, 40))")


# Chimera can't keep a change: its disk is full, say, or a phone's line has dropped.
REFUSED = """window.__fetch = window.fetch; window.__asked = 0; window.fetch = (u, o) => { if (!o || !o.method || o.method === "GET") return window.__fetch(u, o); window.__asked++;
  return Promise.resolve(new Response(JSON.stringify({ error: "The disk is full." }), { status: 507, headers: { "Content-Type": "application/json" } })); }; 0"""
PRESSED = """(async () => {
  const all = () => $$('%s input[type=checkbox]').filter((x) => !x.disabled && x.getClientRects().length), out = { pressed: 0, wrong: [] }, pause = (ms) => new Promise((r) => setTimeout(r, ms));
  for (let i = 0; i < all().length; i++) {
    const x = all()[i], was = x.checked, name = ((x.closest("label") || x.parentElement).textContent || x.id).trim().slice(0, 60), asked = __asked;
    x.click(); await pause(350);
    if (__asked === asked) { const y = all()[i]; if (y && y.checked !== was) { y.click(); await pause(60); } continue; } // one this page keeps for itself
    out.pressed++;
    const y = all()[i];
    if (!y || y.checked !== was) out.wrong.push(name);
  }
  return out; })()"""


def part_refused(c, a, b, phone):
    """A change that isn't taken: every switch stands as it's saved, and a new chat's first message isn't lost."""
    c.api("PATCH", "/api/sessions/older00004", {"tools_on": True})
    b.chat("older00004")
    b.eval("setRail(true); $$('#rail details').forEach((d) => { d.open = true; })")
    b.soon("$('[data-tools-on]')")
    b.eval(REFUSED)
    for where, least, open_ in (("#rail", 4, "0"), ("#view-settings", 10, "setView('settings'); setAdvanced('settings', true)")):
        b.eval(open_)
        time.sleep(0.6)
        got = b.eval(PRESSED % where, True)
        check("each switch in %s that's refused goes back (%d)" % ("Session" if where == "#rail" else "Settings", got["pressed"]), got["pressed"] >= least and not got["wrong"], got)
    b.open("chat")
    b.eval("newChat()")
    b.say("The first words of a new chat")
    b.sees("that it was refused", "%s.at(-1)._m.error && %s.length === 2" % (MSGS, MSGS))
    b.open("settings")
    time.sleep(0.4)
    b.open("chat")
    time.sleep(0.6)
    b.keeps("a new chat's first message, though it was refused", "%s.length === 2 && %s[0].textContent.includes('The first words of a new chat')" % (MSGS, MSGS), MSGS + ".map((x) => x.textContent.slice(0, 60))")
    b.eval("window.fetch = window.__fetch; %s[0].querySelector('[data-msg-act=edit]').click(); 0" % MSGS)
    b.sees("a box to change it in", "$('#messages .edit-form textarea').value === 'The first words of a new chat'")
    b.eval("$('#messages .edit-form [data-edit-cancel]').click(); 0")
    b.sees("Write again under it", "$$('#messages [data-msg-act=regen]').some((x) => !x.hidden && x.getClientRects().length)")
    b.eval("%s.at(-1).querySelector('[data-msg-act=regen]').click(); 0" % MSGS)
    b.sees("its answer", "!chat.busy && chat.current && %s.length === 2 && /answer to: The first words/.test(%s)" % (MSGS, SAYS), 6, SAYS)


def part_crowd(c, a, b, phone):
    """Four windows of one browser on a chat, then six. It has six connections for all of them: with one to each window,
    and a reply followed in each as well, nothing else would get through until it had ended."""
    ws = [a, b]

    def front(w):  # hidden, each of them would say that it has the focus
        for x in ws:
            x.eval("window.__front = %s; document.hasFocus = () => window.__front; dispatchEvent(new Event(window.__front ? 'focus' : 'blur'))" % json.dumps(x is w))
    following = lambda: [w.name for w in ws if w.eval("!!chat.stream")]

    def alone(name, what):  # one that asks for the place has it for a moment
        ok = any(following() == [name] or time.sleep(0.1) for _ in range(12))
        check(what, ok, following())
    try:
        for more in (("C", "D"), ("E", "F")):
            for name in more:
                ws.append(Window(a.browser, name, "http://127.0.0.1:%d/" % c.port))
                ws[-1].until("!!S", 15)
                ws[-1].eval("LIVE.glance = 1000")
            for w in (a, b):
                w.eval("LIVE.glance = 1000")
            front(a)
            for w in ws:
                w.chat("older00012")
            n, many = a.eval(MSGS + ".length"), "with %d windows, " % len(ws)
            a.say("Say it slowly 90")
            for w in ws:
                w.sees(many + "that a reply is being written", "%s.length === %d && chat.busy && $('#btn-send').title === 'Stop'" % (MSGS, n + 2), more="[%s.length, chat.busy]" % MSGS)
            a.soon("/word5/.test(%s)" % SAYS)
            alone("A", many + "the one at the front follows it, and no other")
            front(b)
            b.sees(many + "it too once it's at the front", "/word9/.test(%s)" % SAYS)
            alone("B", many + "then no other does")
            got = [w.eval("Promise.race([fetch('/api/ping').then((r) => r.status), new Promise((ok) => setTimeout(ok, 3000, 'nothing in 3 s'))])", True) for w in ws]
            check(many + "everything else gets through meanwhile", got == [200] * len(ws), got)
            t = time.time()
            ws[-1].eval("$('#btn-send').click()")
            ws[-1].sees(many + "the reply it stopped", "!chat.busy && !/and done/.test(%s) && /Stopped/.test(%s.at(-1).textContent)" % (SAYS, MSGS))
            check(many + "Stop works in each of them, at once", time.time() - t < 2, time.time() - t)
            for w in ws[:-1]:
                w.sees(many + "that it was stopped", "!chat.busy && /Stopped/.test(%s.at(-1).textContent) && !/Being written/.test(%s.at(-1).textContent)" % (MSGS, MSGS), more="%s.at(-1).textContent.slice(-200)" % MSGS)
            b.say("Once more, slowly 9")
            for w in ws:
                w.sees(many + "one written to its end", "%s.length === %d && !chat.busy && /and done/.test(%s)" % (MSGS, n + 4, SAYS), 5, SAYS)
        held = [w.name for w in ws if w.eval("!!live.es")]
        time.sleep(0.5)
        check("of six, the one at the front keeps its connection, and one other", "B" in held and len(held) <= 4 and sum(1 for w in ws if w.eval("!!live.place")) == 1, held)
        for w in ws[2:]:
            check("%s had no page errors" % w.name, not w.errors, w.errors[:3])
    finally:
        for w in ws[2:]:
            a.browser.call("Target.closeTarget", {"targetId": w.target})
        for w in (a, b):
            w.eval("delete document.hasFocus; LIVE.glance = 4000; dispatchEvent(new Event('focus')); 0")


def part_deleted(c, a, b, phone):
    b.open("chat")
    c.chat("gone000001", "Soon gone", [("user", "Hello"), ("assistant", "Hi.")], "2026-12-20T10:00:00Z")
    b.sees("a chat put in the folder from outside", "!!" + ROW % "gone000001", 7)
    b.chat("gone000001")
    a.chat("bread00001")
    b.write("#prompt", "still mine")
    a.eval("deleteChats(['gone000001'])")
    b.sees("that its chat was deleted", "!chat.current && $('#toast').textContent === 'This chat was deleted.' && !%s && !!$('.chat-empty')" % (ROW % "gone000001"),
           more="[chat.current, $('#toast').textContent]")
    b.keeps("what's typed", "$('#prompt').value === 'still mine'")
    b.eval("$('#prompt').value = ''")
    # Deleted while a message in it is being changed: its words stay, to copy them.
    c.chat("gone000002", "Soon gone too", [("user", "Hello there"), ("assistant", "Hi.")], "2026-12-20T10:00:00Z")
    c.api("PATCH", "/api/sessions/gone000002", {"title": "Going"})
    b.sees("another", "!!" + ROW % "gone000002", 7)
    b.chat("gone000002")
    b.eval("%s[0].querySelector('[data-msg-act=edit]').click()" % MSGS)
    b.soon("!!$('.edit-form textarea')")
    b.type(", again")
    c.api("POST", "/api/sessions/delete", {"ids": ["gone000002"]})
    b.sees("that it's gone, and that it can't be saved", "/can.t be saved here any more/.test($('#toast').textContent)")
    b.keeps("the words", "$('.edit-form textarea').value === 'Hello there, again'")


def part_outside(c, a, b, phone):
    """The open chat's own file replaced behind Chimera, as a script that copies chats in does."""
    a.chat("knots00001")
    tmp = c.chat("knots00001", "The best knot", [("user", "Which knot holds best?"), ("assistant", "A bowline."), ("user", "And for two ropes?"), ("assistant", "A sheet bend.")],
                 time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), where=c.work)
    os.replace(tmp, os.path.join(c.data, "sessions", "knots00001.json"))
    a.sees("a chat replaced from outside", MSGS + ".length === 4 && /sheet bend/.test(%s)" % SAYS, 7)
    a.chat("mixed00001")
    a.eval(PLAYS)
    a.soon("window.__plays[0]", 6)
    c.change("mixed00001", 1, content=MIXED % "print(1)\nprint(2)", as_written=MIXED % "print(1)")
    a.sees("other code in its reply, and the page shown again with it", "$('#messages .code pre').textContent.includes('print(2)') && window.__plays[0].size === 2", 7, "window.__plays[0].size")
    c.change("mixed00001", 1, told=False, note="It ran here.")
    a.sees("a note on it", "$('#messages .note').textContent.includes('It ran here')", 7, "$('#messages .note').textContent")
    time.sleep(0.5)
    a.keeps("the page playing", "window.__plays[0].size === 2 && $$('#messages iframe').length === 1", "window.__plays[0].size")
    # What you're reading stays where it is when a reply above it grows.
    a.chat("rocks00001")
    a.eval("$('#messages').scrollTop += %s[2].getBoundingClientRect().top - $('#messages').getBoundingClientRect().top - 30" % MSGS)
    y, below = a.eval("[%s[2].getBoundingClientRect().top, $('#messages').scrollHeight - $('#messages').scrollTop - $('#messages').clientHeight]" % MSGS)
    check("there's more of the chat below", below > 150, below)
    was = c.change("rocks00001", 1, content="A tide table first.\n\n" + "\n\n".join("Line %d of it." % i for i in range(9)))
    a.sees("another reply above what it's reading", "%s[1].textContent.includes('Line 8 of it')" % MSGS, 7)
    a.keeps("its place in the chat", "Math.abs(%s[2].getBoundingClientRect().top - %f) < 2" % (MSGS, y), "[%s[2].getBoundingClientRect().top, %f, $('#messages').scrollTop]" % (MSGS, y))
    c.change("rocks00001", 1, content=was["content"])
    a.sees("the first one again", "%s[1].textContent.includes('Paragraph 8')" % MSGS, 7)
    a.keeps("its place then too", "Math.abs(%s[2].getBoundingClientRect().top - %f) < 2" % (MSGS, y), "[%s[2].getBoundingClientRect().top, %f, $('#messages').scrollTop]" % (MSGS, y))
    # Two messages that come in whole, with no reply being written: there's a way down to them.
    n = a.eval("$('#to-bottom').hidden = true; %s.length" % MSGS)
    c.change("rocks00001", 1, more=[{"role": "user", "content": "And at night?"}, {"role": "assistant", "content": "The same, in the dark."}])
    a.sees("two messages more, and a way down to them", "%s.length === %d && !$('#to-bottom').hidden" % (MSGS, n + 2), 7, "[%s.length, $('#to-bottom').hidden]" % MSGS)
    a.keeps("its place above them", "Math.abs(%s[2].getBoundingClientRect().top - %f) < 2" % (MSGS, y), "[%s[2].getBoundingClientRect().top, %f]" % (MSGS, y))


def part_library(c, a, b, phone):
    b.open("library")
    b.soon("$$('.style-card').length === 2 && $$('.shelf-card').length === 2 && $$('.skill-card').length > 20", 8)
    frame = "$('.style-card[data-style=plain] iframe')"
    b.eval("window.__frame = " + frame)
    c.api("PUT", "/api/styles/round-1/plain", {"stars": 4, "parts": {}, "note": "calm"})
    b.sees("a style's stars", "$$('.style-card[data-style=plain] .stc-star.on').length === 4")
    b.keeps("the style's page as it is", "window.__frame === %s && window.__frame.isConnected" % frame)
    # Opened large, and two compared: what's given in another window shows there too.
    b.eval("openStyle('plain')")
    c.api("PUT", "/api/styles/round-1/plain", {"stars": 2, "parts": {}, "note": "calmer"})
    b.sees("a style's stars where it's opened large", "$$('.sd-grade .stc-star.on').length === 2 && $('.sd-grade .stc-note').value === 'calmer'", more="$('.sd-grade').textContent")
    b.write(".sd-grade .stc-note", " still")
    b.click(".sd-grade [data-style-star='5']")
    time.sleep(0.5)
    got = c.api("GET", "/api/styles")["grades"].get("round-1/plain", {})
    check("a star clicked right after a note keeps the note", got.get("stars") == 5 and "still" in got.get("note", ""), got)
    b.eval("openCompare()")
    c.api("POST", "/api/styles/round-1/compare", {"a": "plain", "b": "bold", "winner": "a"})
    b.sees("a pair compared", "/^1 pair/.test($('.cmp-count').textContent)", more="$('.cmp-count').textContent")
    b.eval("closeStyleDlg()")
    c.api("DELETE", "/api/shelf/sword-0a1b2c")
    b.sees("what left the shelf", "$$('.shelf-card').length === 1")
    c.api("POST", "/api/skills/canvas-game/off", {"off": True})
    b.sees("a skill switched off", "/off/i.test($('[data-skill-open=canvas-game] .estatus').textContent)", more="$('[data-skill-open=canvas-game]').textContent")
    c.api("POST", "/api/skills/canvas-game/off", {"off": False})
    b.sees("it on again", "!/off/i.test($('[data-skill-open=canvas-game] .estatus').textContent)")
    skill = lambda n: {"files": {"SKILL.md": "---\nname: small-page\ndescription: A small page\n---\n\nCopy it.\n", "templates/small-page.html": "<!doctype html><title>%d</title><p>%d</p>" % (n, n)}}
    c.api("POST", "/api/skills", skill(1))
    b.sees("a new skill", "$('[data-skill-open=small-page]')")
    b.eval("openSkill('small-page')")
    b.soon("skillDlg && $('[data-sk=code]')")
    b.eval("$('[data-sk=code]').click()")
    b.soon("$('.sk-edit')")
    c.api("PUT", "/api/skills/small-page", skill(2))
    b.sees("its code as it's changed elsewhere", "/<p>2/.test($('.sk-edit').value)", more="$('.sk-edit').value")
    b.write(".sk-edit", "<!-- mine -->")
    c.api("PUT", "/api/skills/small-page", skill(3))
    time.sleep(1.5)
    b.keeps("a change of its own to that", "/mine/.test($('.sk-edit').value) && /<p>2/.test($('.sk-edit').value)", "$('.sk-edit').value")
    b.eval("closeSkillDialog()")
    c.api("POST", "/api/docs", {"name": "Papers", "sources": [os.path.join(c.work, "papers")]})
    b.sees("a new collection of documents", "$('#docs-list').textContent.includes('Papers')")
    b.sees("it indexed", "/2 files/.test($('#docs-list').textContent)", 5, "$('#docs-list').textContent")
    c.api("POST", "/api/library", {"kind": "lesson", "title": "Knead less", "summary": "Bread needs time more than work.", "content": "Let it rest.", "language": "", "tags": ["bread"], "note": ""})
    b.sees("a new library entry", "$('#lib-list').textContent.includes('Knead less')", more="$('#lib-list').textContent.slice(0, 200)")
    b.eval("$('#lib-list [data-lib-open]').focus({ preventScroll: true })")
    b.key("Enter")
    b.soon("$('#lib-list .entry-body pre')")
    b.keeps("the focus on the entry it opened", "document.activeElement === $('#lib-list [data-lib-open]')", "document.activeElement.outerHTML.slice(0, 100)")
    entry = b.eval("$('#lib-list [data-lib-open]').dataset.libOpen")
    c.api("POST", "/api/library/%s/review" % entry, {"action": "approve"})
    b.sees("it approved", "/Verified/i.test($('#lib-list .entry').textContent)", more="$('#lib-list .entry').textContent")
    b.sees("who approved it, in the opened entry", "/pproved/.test($('#lib-list .entry-body').textContent)", more="$('#lib-list .entry-body').textContent")
    b.keeps("it open, with the focus on it", "$('#lib-list .entry-body pre').textContent === 'Let it rest.' && document.activeElement === $('#lib-list [data-lib-open]')", "document.activeElement.outerHTML.slice(0, 100)")
    # Your place on the page, though the list you're reading is drawn anew with more above (two: it has two columns).
    # Not once you've gone on.
    lesson = lambda n: c.api("POST", "/api/library", {"kind": "lesson", "title": "Lesson %d" % n, "summary": "What lesson %d says." % n, "content": "Let it rest.", "language": "", "tags": ["bread"], "note": ""})
    for n in range(100, 134):  # a list longer than the window
        lesson(n)
    b.sees("the lessons", "$$('#lib-list .entry').length === 35", 5, "$$('#lib-list .entry').length")
    entry = "[...document.querySelectorAll('#lib-list .entry')].find((x) => x.textContent.includes('Lesson 120'))"
    b.eval("document.scrollingElement.scrollTop += %s.getBoundingClientRect().top - 60" % entry)
    y, n, at = b.eval("[%s.getBoundingClientRect().top, [...document.querySelectorAll('#lib-list .entry')].indexOf(%s), document.scrollingElement.scrollTop]" % (entry, entry))
    lesson(134)
    lesson(135)
    b.sees("two more", "$$('#lib-list .entry').length === 37", 5)
    check("they came in above", b.eval("[...document.querySelectorAll('#lib-list .entry')].indexOf(%s)" % entry) == n + 2 and b.eval("document.scrollingElement.scrollTop") > at + 20,
          b.eval("[document.scrollingElement.scrollTop, %f, $$('#lib-list .entry').map((x) => x.textContent.trim().slice(0, 24))]" % at))
    b.keeps("its place on the page", "Math.abs(%s.getBoundingClientRect().top - %f) < 2" % (entry, y), "[%s.getBoundingClientRect().top, %f]" % (entry, y))
    b.eval("window.__load = loadLibrary; loadLibrary = async () => { await new Promise((r) => setTimeout(r, 900)); return window.__load(); }; 0")  # a slow one
    lesson(136)
    lesson(137)
    b.soon("live.asking.has('library')")
    time.sleep(0.1)
    b.call("Input.dispatchMouseEvent", {"type": "mouseWheel", "x": 600, "y": 500, "deltaX": 0, "deltaY": -150})
    time.sleep(0.3)
    top = b.eval("document.scrollingElement.scrollTop")
    b.sees("yet more", "$$('#lib-list .entry').length === 39", 5)
    b.keeps("where it went on to meanwhile", "document.scrollingElement.scrollTop === %f" % top, "[document.scrollingElement.scrollTop, %f]" % top)
    b.eval("loadLibrary = window.__load; 0")
    os.makedirs(os.path.join(c.data, "styles", "round-2"))
    with open(os.path.join(c.data, "styles", "round-2", "night.html"), "w") as f:
        f.write("<!doctype html><title>night</title><h1>night</h1>")
    c.write("styles/round-2/round.json", {"name": "Round 2", "parts": [], "styles": [{"id": "night", "name": "Night", "file": "night.html"}]})
    b.sees("a round of styles copied in", "[...$('#style-round').options].some((o) => o.textContent === 'Round 2')", 7)
    # In a chat, the names / calls and the chat's Docs follow too.
    a.chat("bread00001")
    a.write("#prompt", "/canvas")
    a.sees("a skill by its name", "$('#slash-menu, .slash-menu') && /canvas-game/.test($('#slash-menu, .slash-menu').textContent)", more="[...document.querySelectorAll('[class*=slash]')].map((x) => x.className + ': ' + x.textContent.slice(0, 80)).join(' | ')")
    a.eval("$('#prompt').value = ''")


def part_settings(c, a, b, phone):
    b.open("settings")
    b.soon("!!$('#mem-new')")
    b.write("#mem-new", "I like rye br")
    b.eval("$('#mem-new').setSelectionRange(2, 6)")
    c.api("POST", "/api/memory/entries", {"text": "Scenes are kept in metres."})
    b.sees("a new line in the memory", "$('#settings-memory').textContent.includes('Scenes are kept in metres')", more="$('#settings-memory').textContent.slice(0, 200)")
    b.keeps("the line half typed there", "$('#mem-new').value === 'I like rye br' && $('#mem-new').selectionStart === 2 && $('#mem-new').selectionEnd === 6 && document.activeElement.id === 'mem-new'",
            "[$('#mem-new').value, $('#mem-new').selectionStart, document.activeElement.id]")
    b.eval("$('#mem-new').value = ''")
    c.api("POST", "/api/settings", {"max_model_gb": 12})
    b.sees("a setting changed", "String($('[data-setting=max_model_gb]').value) === '12'")
    # An address half typed beside what changes: it isn't drawn over, nor saved as far as it went.
    b.eval("setAdvanced('settings', true)")
    b.write("[data-setting=pool_addr]", "100.101.1")
    was = b.eval("$('#settings-network .code').textContent")
    c.api("POST", "/api/network/new-invite")
    b.sees("a new invite code", "$('#settings-network .code').textContent !== '%s'" % was)
    b.keeps("the address half typed", "$('[data-setting=pool_addr]').value === '100.101.1' && document.activeElement === $('[data-setting=pool_addr]')", "[$('[data-setting=pool_addr]').value, document.activeElement.outerHTML.slice(0, 80)]")
    time.sleep(0.5)
    check("it isn't saved yet", not c.api("GET", "/api/state")["settings"].get("pool_addr"), c.api("GET", "/api/state")["settings"].get("pool_addr"))
    b.eval("$('[data-setting=pool_addr]').value = ''")
    # What models may do without asking, taken back in the other window.
    a.open("settings")
    a.soon("$$('[data-allowed]').length === 2", 5)
    b.soon("$$('[data-allowed]').length === 2", 5)
    a.click("[data-allowed='0']")
    b.sees("a yes taken back", "$$('[data-allowed]').length === 1", more="$('#settings-allowed').textContent")
    c.api("PATCH", "/api/sessions/knots00001", {"folder": os.path.join(c.work, "folder")})
    a.chat("knots00001")
    a.eval("rail.open || toggleRail()") if a.eval("typeof toggleRail === 'function'") else None
    a.soon("notesFile.view && notesFile.for.startsWith('knots00001') && !notesFile.busy")
    c.api("PUT", "/api/sessions/knots00001/notes-file", {"text": "Ropes are kept in the shed."})
    a.sees("the folder's notes file", "$('#rail-notes').textContent.includes('Ropes are kept in the shed') || JSON.stringify(notesFile.view || {}).includes('Ropes are kept in the shed')", more="JSON.stringify(notesFile)")
    a.eval("setRail(true); $('#rs-notes').open = true")
    a.write("#rail-mem-new", "I like st")
    c.api("POST", "/api/memory/entries", {"text": "Ropes are measured in metres."})
    a.sees("a new line of the memory in Session", "$('#rail-notes').textContent.includes('Ropes are measured in metres')")
    a.keeps("the line half typed under it", "$('#rail-mem-new').value === 'I like st' && document.activeElement.id === 'rail-mem-new'", "[$('#rail-mem-new').value, document.activeElement.id]")
    a.eval("$('#rail-mem-new').value = ''")


def part_phone(c, a, b, phone):
    b.open("settings")
    c.api("POST", "/api/phone", {"on": True})
    b.sees("that phones may come in", "/\\d{3} ?\\d{3}/.test($('#settings-phone').textContent)", 5, "$('#settings-phone').textContent.slice(0, 300)")
    link = c.api("GET", "/api/phone")
    key = next(x["pair"] for x in link["addresses"]).split("k=")[1]
    p = phone("http://phone.test:%d/pair?k=%s" % (c.port + 2, key))
    ok, _ = p.soon("typeof chat !== 'undefined' && document.documentElement.classList.contains('remote') && !!S", 8)
    check("a phone comes in with the link", ok, p.eval("location.href + ' ' + document.body.textContent.slice(0, 200)"))
    b.sees("the phone by itself", "$('#settings-phone').textContent.includes('iPhone')", more="$('#settings-phone').textContent.slice(0, 400)")
    a.chat("bread00001")
    p.open("chat")
    p.soon("chat.sessions.length > 3")
    p.eval("openSession('bread00001')")
    p.soon("live.shown === 'bread00001'")
    a.say("Say it slowly 60")
    p.sees("the message sent on the computer", MSGS + ".length === 4 && chat.busy && /word2/.test(%s)" % SAYS)
    # The phone sleeps while the reply is written: its connections die without a word.
    p.eval("LIVE.rest = 200")
    p.call("Network.enable")
    p.hide()
    p.soon("document.hidden && live.resting && !live.es", 4)
    check("a sleeping phone holds no connection", p.eval("document.hidden && !live.es"), p.eval("[document.hidden, live.resting, !!live.es]"))
    c.api("PATCH", "/api/sessions/bread00001", {"title": "Bread and butter"})
    time.sleep(1)
    p.show()
    p.sees("the new name as it wakes", "$('#chat-title').textContent === 'Bread and butter'", 4)  # Chrome takes a second to bring the tab back
    p.sees("the reply where it is now", "chat.busy && /word2\\d/.test(%s)" % SAYS)
    p.sees("the reply's end", "!chat.busy && /and done/.test(%s)" % SAYS, 9)
    p.keeps("to the end of the chat", "$('#messages').scrollHeight - $('#messages').scrollTop - $('#messages').clientHeight < 5")
    check("a phone's page holds one connection of its own", p.eval("!!live.es && live.ok"))
    # Its Wi-Fi drops for a moment: Chimera is there again, and the stream of the reply has died without a word.
    p.eval("""(() => { const f = window.fetch; window.__n = window.__dead = 0;
      window.fetch = async (u, o) => { const r = await f(u, o); if (!/\\/stream$/.test(String(u)) || !r.body) return r;
        const mine = ++window.__n, gone = () => window.__dead >= mine;
        return new Response(r.body.pipeThrough(new TransformStream({ transform(x, c) { if (!gone()) c.enqueue(x); }, flush() { return gone() ? new Promise(() => {}) : undefined; } })), { status: r.status, headers: r.headers }); }; })()""")
    a.say("Say it slowly 40")
    p.sees("another message sent on the computer", MSGS + ".length === 6 && chat.busy && /word3/.test(%s)" % SAYS)
    p.eval("window.__dead = window.__n; liveLost()")
    n = p.eval("(/word(\\d+) *$/.exec(%s.trim()) || [0, 0])[1]" % SAYS)
    p.sees("the reply go on after its connection was away", "Number((/word(\\d+)[^\\d]*$/.exec(%s) || [0, 0])[1]) > %s + 5" % (SAYS, n), 4, SAYS + ".slice(-60)")
    p.sees("its end", "!chat.busy && /and done/.test(%s)" % SAYS, 9)
    # The reply's stream alone dies without a word, while the page's own line lives: its end shows all the same, and the
    # page doesn't go on asking for it.
    p.eval("{ const f = window.fetch; window.__looks = 0; window.fetch = (u, o) => { if (/sessions\\/bread00001$/.test(String(u))) window.__looks++; return f(u, o); }; }")
    a.say("Say it slowly 20")
    p.sees("a third message sent on the computer", MSGS + ".length === 8 && chat.busy && /word3/.test(%s)" % SAYS)
    p.eval("window.__dead = window.__n")
    p.sees("the end of a reply whose stream died", "!chat.busy && /and done/.test(%s)" % SAYS, 25, SAYS + ".slice(-60)")
    n = p.eval("window.__looks")
    time.sleep(3)
    check("the page doesn't go on asking for a reply that's done", p.eval("window.__looks") - n <= 2, (n, p.eval("window.__looks")))
    p.call("Emulation.setDeviceMetricsOverride", {"width": 382, "height": 678, "deviceScaleFactor": 1, "mobile": True})
    p.eval("setView('library'); openSkill('platformer')")
    p.sees("a skill's page and its code to pick from", "$$('.sk-bar .seg button').length === 2")
    check("each on a line of its own", p.eval("$$('.sk-bar .seg button').every((x) => x.getClientRects().length && x.offsetHeight < 45)"), p.eval("$$('.sk-bar .seg button').map((x) => x.offsetHeight)"))
    p.goto("about:blank")  # it's put away: from here on it doesn't listen either


def part_rest(c, a, b, phone):
    """A window nobody can see lets go of all but one quiet connection, and is caught up as it's seen."""
    a.open("chat")
    b.chat("bread00001")
    n = b.eval("%s.length" % MSGS)
    b.eval("LIVE.rest = 300")
    b.hide()
    ok, _ = b.soon("document.hidden && live.resting && live.ok", 4)
    check("a window nobody can see rests", ok, b.eval("[document.hidden, live.resting, live.ok]"))
    b.eval("window.__asked = 0; { const f = window.fetch; window.fetch = (...x) => { window.__asked++; return f(...x); }; }")
    c.api("PATCH", "/api/sessions/knots00001", {"title": "Knots and bends"})
    a.chat("bread00001")
    a.say("One more, please")
    a.soon("!chat.busy && /One more/.test(%s)" % SAYS, 5)
    c.api("POST", "/api/settings", {"max_model_gb": 14})
    time.sleep(0.8)
    check("a window at rest asks for nothing", b.eval("window.__asked === 0 && %s.length === %d" % (MSGS, n)), b.eval("window.__asked"))
    b.show()
    b.sees("the chat as it is now", "%s.length === %d && /One more/.test(%s)" % (MSGS, n + 2, SAYS), more="[%s.length, live.ok, live.resting]" % MSGS)
    b.sees("the list as it is now", ROW % "knots00001" + ".textContent.includes('Knots and bends')")
    b.sees("the settings as they are now", "S.settings.max_model_gb === 14")
    # A reply that ends while it's hidden and still listens, before it rests.
    n += 2
    b.eval("LIVE.rest = 2500")
    a.say("Tell me slowly 12")
    b.sees("the reply begin", "%s.length === %d && chat.busy" % (MSGS, n + 2))
    b.hide()
    a.sees("its end", "!chat.busy && /and done/.test(%s)" % SAYS, 6)
    b.soon("live.resting && live.ok", 5)
    b.show()
    b.sees("the reply whole, and that it's done", "!chat.busy && /and done/.test(%s) && !%s.querySelector('.led.pulse')" % (SAYS, ROW % "bread00001"), more="[!!chat.busy, [...live.due], %s]" % SAYS)
    # Put into the folders while no window is looked at.
    for w in (a, b):
        w.eval("LIVE.rest = 300")
        w.hide()
    for w in (a, b):
        w.soon("live.resting && live.ok", 4)
    time.sleep(0.5)
    c.chat("while00001", "Put in meanwhile", [("user", "Hi"), ("assistant", "Hello.")], time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()))
    shutil.copytree(os.path.join(c.data, "skills", "calculator"), os.path.join(c.data, "skills", "abacus"))
    with open(os.path.join(c.data, "skills", "abacus", "SKILL.md")) as f:
        words = f.read()
    with open(os.path.join(c.data, "skills", "abacus", "SKILL.md"), "w") as f:
        f.write(words.replace("name: calculator", "name: abacus"))
    b.show()
    b.sees("a chat put into the folder while nobody looked", ROW % "while00001")
    a.open("library")
    a.show()
    a.sees("and a skill", "$$('#view-library .skill-card').some((x) => x.textContent.includes('abacus'))", 7, "JSON.stringify([$$('#view-library .skill-card').length, (skills.list || []).length, skills.loaded, skills.error, view, document.hidden, [...live.due], [...live.asking], live.ok, live.resting, live.n])")
    a.open("chat")


def part_again(c, a, b, phone, one):
    """The program dies and is started again, as its window program does."""
    for w in (a, b):
        w.eval("sessionStorage.removeItem('test-gone')")
    a.chat("bread00001")
    b.chat("bread00001")
    a.say("Say it slowly 80")
    b.soon("chat.busy && /word4/.test(%s)" % SAYS)
    c.kill()
    time.sleep(1)
    c.start(one)
    for w in (a, b):
        w.sees("that the reply was cut off by it", "!chat.busy && /interrupted/i.test(%s.at(-1).textContent)" % MSGS, 8, "[!!chat.busy, live.ok, %s.at(-1).textContent.slice(0, 200)]" % MSGS)
    c.api("PATCH", "/api/sessions/older00002", {"title": "After the crash"})
    b.sees("what changes after it", ROW % "older00002" + ".textContent.includes('After the crash')", 4)
    for w in (a, b):
        w.keeps("quiet about it", "!sessionStorage.getItem('test-gone') && $('#gone').hidden")


def part_first(c, a, b, phone, browser, home):
    """A request may fail once or a few times (its connection was just being closed, the computer has no time for it): the
    page opens where it should all the same."""
    c.api("PUT", "/api/page-settings", {"settings": {"chimera.view": "chat"}})
    newest, other = [s["id"] for s in c.api("GET", "/api/sessions")[:2]]
    fails = """{ const real = window.fetch; window.failing = %s; window.failed = [];
      window.fetch = (u, o) => { const p = new URL(u, location.href).pathname; if (failing[p] > 0) { failing[p]--; failed.push(p); return Promise.reject(new TypeError("Load failed")); } return real(u, o); };
      const send = XMLHttpRequest.prototype.send, open = XMLHttpRequest.prototype.open;
      XMLHttpRequest.prototype.open = function (m, u, ...more) { this.at = u; return open.call(this, m, u, ...more); };
      XMLHttpRequest.prototype.send = function (b) { if (failing[this.at] > 0) { failing[this.at]--; failed.push(this.at); throw new Error("NetworkError"); } return send.call(this, b); }; }"""
    said = "[failed, view, chat.current, live.shown, live.listGot, $('#messages').textContent.trim().slice(0, 80)]"
    shows = "live.shown === '%s' && !!$('#messages > .msg')"

    def window(name, left):
        return Window(browser, name, home, browser.call("Target.createBrowserContext")["browserContextId"], before=fails % json.dumps(left))

    def gone(w):
        check("%s had no page errors" % w.name, not w.errors, w.errors[:3])
        browser.call("Target.closeTarget", {"targetId": w.target})
    for what, left in (("the chats", {"/api/sessions": 1}), ("the groups, three times", {"/api/chat-groups": 3}), ("its own settings", {"/api/page-settings": 1}), ("the chat itself, three times", {"/api/sessions/" + newest: 3})):
        w = window("One without " + what, left)
        w.sees("the chat all the same", "!!S && failed.length === %d && view === 'chat' && " % sum(left.values()) + shows % newest, 14, said)
        if what == "the chats":
            w.eval("failing['/api/sessions/%s'] = 2; openSession('%s')" % (other, other))
            w.sees("another chat that didn't come at once", "failed.length === 3 && " + shows % other, 8, said)
        gone(w)
    w = window("One left meanwhile", {"/api/sessions": 3})
    w.until("!!S && failed.length > 0", 8)
    w.eval("setView('models')")
    time.sleep(3)
    w.keeps("the page that was picked, and leaves the chat for later", "view === 'models' && !chat.current", said)
    w.eval("setView('chat')")
    w.sees("the chat, once it's back there", shows % newest, 12, said)
    gone(w)
    # The page has two dozen scripts. A chat that comes before the last of them is there waits for it: drawn at once, it
    # broke off at its first reply, which needs twins.js, and stayed like that.
    w = Window(browser, "One whose last scripts take their time", "about:blank", browser.call("Target.createBrowserContext")["browserContextId"])
    w.call("Fetch.enable", {"patterns": [{"urlPattern": "*/twins.js*"}]})
    w.call("Page.navigate", {"url": home})
    until = time.time() + 10
    while not w.held and time.time() < until:
        w.eval("1")
        time.sleep(0.05)
    time.sleep(1.5)
    w.keeps("the page that was open last on the screen meanwhile", "!S && view === 'chat' && !$('#view-chat').hidden")
    w.call("Fetch.continueRequest", {"requestId": w.held[0]})
    w.sees("all of the chat all the same", "!!S && view === 'chat' && " + shows % newest + " && chat.count > 1 && $$('#messages > .msg').length === chat.count", 8, "[view, chat.current, live.shown, chat.count, $$('#messages > .msg').length]")
    gone(w)


def part_newer(c, a, b, phone, one, two):
    """A newer Chimera takes the program's place while a message is half typed."""
    for w in (a, b):
        w.eval("sessionStorage.removeItem('test-gone'); LIVE.calm = 700")
    a.chat("tides00001")
    n = a.eval(MSGS + ".length")
    a.eval("%s[1].querySelector('[data-code-act=edit]').click()" % MSGS)
    a.soon("!!$('.code.editing .ce-input')")
    a.eval("(() => { const t = $('.ce-input'); t.focus(); t.setSelectionRange(0, 0); })()")
    a.type("# not saved yet\n" + "# nor this\n" * 6)
    a.write("#prompt", "half a message, with /can")
    # It reads on below that code, and there's something new further down.
    a.eval("(() => { const m = $('#messages'); m.scrollTop += %s[3].getBoundingClientRect().top - m.getBoundingClientRect().top - 20; $('#prompt').setSelectionRange(5, 9); $('#to-bottom').hidden = false; })()" % MSGS)
    y, below = a.eval("[%s[3].getBoundingClientRect().top, $('#messages').scrollHeight - $('#messages').scrollTop - $('#messages').clientHeight]" % MSGS)
    check("there's more of that chat below", below > 150, below)
    a.eval("window.__old = 1")
    # The other one is in the middle of something a new page would lose: it waits.
    b.chat("knots00001")
    b.eval("window.__old = 1")
    b.click('[data-chat-menu="knots00001"]')
    b.eval("[...document.querySelectorAll('#menu button')].find((x) => x.textContent.trim() === 'Rename').click()")
    b.type("Half")
    # One is on another page, further down. And one is Chimera's own window on a Mac, which closes with it: a new one
    # opens with the newer Chimera.
    home = "http://127.0.0.1:%d/" % c.port
    lib = Window(b.browser, "The library's window", home)
    lib.open("library")
    lib.soon("$$('.skill-card').length > 20", 8)
    lib.write("#lib-q", "long rivers")
    lib.eval("LIVE.calm = LIVE.played = 700; $('#prompt').value = 'said later'; $('#prompt').setSelectionRange(2, 4); document.scrollingElement.scrollTop = 700; window.__old = 1")
    top = lib.eval("document.scrollingElement.scrollTop")
    app = 'window.chimeraApp = { kind: "mac", version: "1.3.0" };'
    mac = Window(b.browser, "The Mac window", home, b.browser.call("Target.createBrowserContext")["browserContextId"], before=app)
    mac.until("!!S")
    mac.chat("older00003")
    mac.write("#prompt", "words for the next window")
    mac.eval("$('#prompt').setSelectionRange(6, 9)")
    # And one sends its message a moment too late: only its page has the words.
    late = Window(b.browser, "The late window", home, b.browser.call("Target.createBrowserContext")["browserContextId"])
    late.until("!!S")
    late.chat("older00004")
    late.eval("LIVE.calm = 700; window.__old = 1")
    late.write("#prompt", "Sent a moment too late")
    c.quit("update")
    b.browser.call("Target.closeTarget", {"targetId": mac.target})
    late.key("Enter")
    late.sees("that it wasn't sent", "/Lost the connection/.test(%s.at(-1).textContent)" % MSGS, 6, MSGS + ".at(-1).textContent")
    time.sleep(1.2)
    c.start(two)
    mac = Window(b.browser, "The Mac's new window", home, b.browser.call("Target.createBrowserContext")["browserContextId"], before=app)
    mac.sees("what the one before left", "chat.current === 'older00003' && $('#prompt').value === 'words for the next window' && view === 'chat'", 5, "[view, chat.current, $('#prompt').value]")
    caret = "$('#prompt').selectionStart === %d && $('#prompt').selectionEnd === %d && document.activeElement.id === 'prompt'"
    mac.sees("the caret where it was", caret % (6, 9), more="[$('#prompt').selectionStart, $('#prompt').selectionEnd]")
    mac.eval("window.dispatchEvent(new Event('blur')); $('#prompt').setSelectionRange(0, 0)")  # as WebKit does once the window has taken its page up, also behind another program's
    mac.sees("it there again", caret % (6, 9), 1, "[$('#prompt').selectionStart, $('#prompt').selectionEnd]")
    mac.key("Shift")
    mac.eval("$('#prompt').setSelectionRange(0, 0)")
    time.sleep(0.2)
    mac.keeps("it where it's moved to once a key was pressed", caret % (0, 0), "[$('#prompt').selectionStart, $('#prompt').selectionEnd]")
    lib.sees("the newer page", "!window.__old && !!S", 8, "[window.__old, live.newer, liveInTheWay(), liveCalm(), live.ok]")
    lib.sees("the page it was on, where it was", "view === 'library' && Math.abs(document.scrollingElement.scrollTop - %d) < 3 && $('#lib-q').value === 'long rivers' && lib.q === 'long rivers'" % top, 4,
             "[view, document.scrollingElement.scrollTop, $('#lib-q').value, lib.q]")
    lib.sees("the focus in the box it typed in", "document.activeElement.id === 'lib-q'", more="document.activeElement.outerHTML.slice(0, 80)")
    lib.open("chat")
    lib.sees("the words it had in Chat, and the caret in them", "$('#prompt').value === 'said later' && " + caret % (2, 4), more="[$('#prompt').value, $('#prompt').selectionStart, $('#prompt').selectionEnd, document.activeElement.id]")
    a.sees("the newer page", "!window.__old && $('meta[name=chimera-build]').content === '2026-12-02T10:00:00Z' && !!S", 8, "[window.__old, live.newer, liveInTheWay(), liveCalm(), live.ok]")
    a.sees("the chat it had open", "chat.current === 'tides00001' && %s.length === %d" % (MSGS, n), 4, "[chat.current, %s.length]" % MSGS)
    a.sees("the code it hadn't saved", "$('.code.editing') && $('.ce-input').value.startsWith('# not saved yet')", 4)
    a.sees("the message half typed, and the caret in it", "$('#prompt').value === 'half a message, with /can' && $('#prompt').selectionStart === 5 && $('#prompt').selectionEnd === 9 && document.activeElement.id === 'prompt'", 3,
           "[$('#prompt').value, $('#prompt').selectionStart, document.activeElement.id]")
    a.sees("the place it was at", "Math.abs(%s[3].getBoundingClientRect().top - %f) < 3" % (MSGS, y), 3, "[%s[3].getBoundingClientRect().top, %f, $('#messages').scrollTop]" % (MSGS, y))
    a.keeps("the way down it had", "!$('#to-bottom').hidden")
    a.keeps("quiet about it", "!sessionStorage.getItem('test-gone')")
    check("nothing asked whether to leave the page", "beforeunload" not in a.asked)
    late.sees("that there's a newer one", "live.newer === '2026-12-02T10:00:00Z'", 6)
    late.keeps("its page, with the message that wasn't sent", "window.__old === 1 && %s.at(-2).textContent.includes('Sent a moment too late') && liveInTheWay() === \"a message that wasn't sent\"" % MSGS, "[window.__old, liveInTheWay(), %s.length]" % MSGS)
    late.eval("%s.at(-1).querySelector('[data-msg-act=regen]').click()" % MSGS)
    late.sees("the newer page once it's sent", "!window.__old && !!S && chat.current === 'older00004' && /answer to: Sent a moment/.test(%s)" % SAYS, 9, "[window.__old, liveInTheWay(), liveCalm(), %s]" % SAYS)
    b.sees("that there's a newer one", "live.newer === '2026-12-02T10:00:00Z'", 6)
    b.keeps("the title half typed", "window.__old === 1 && $('.rename').value === 'Half'")
    b.type(" hitch")
    b.key("Enter")
    b.sees("the newer page once it's saved", "!window.__old && !!S && %s && %s.textContent.includes('Half hitch')" % ((ROW % "knots00001",) * 2), 8, "[window.__old, liveInTheWay(), liveCalm()]")
    b.sees("the chat it had open", "chat.current === 'knots00001'")
    for w in (lib, mac, late):
        check("%s had no page errors" % w.name, not w.errors, w.errors[:3])
    check("once only", a.eval("sessionStorage.getItem('chimera-live-for') === '2026-12-02T10:00:00Z' && !live.newer"))


def build(work):
    out = []
    env = dict(os.environ, PATH=os.environ.get("PATH", "") + ":/opt/homebrew/bin:/usr/local/go/bin")
    for name, at in (("one", "2026-12-01T10:00:00Z"), ("two", "2026-12-02T10:00:00Z")):
        out.append(os.path.join(work, "chimera-" + name))
        subprocess.run(["go", "build", "-ldflags", "-X main.buildStamp=" + at, "-o", out[-1], "."], cwd=os.path.join(ROOT, "app"), env=env, check=True)
    return out


def main():
    t0 = time.time()
    work = tempfile.mkdtemp(prefix="chimera-live-")
    c = browser = None
    wanted = [p for p in os.environ.get("LIVE_PARTS", "").split(",") if p]
    try:
        one, two = [os.path.abspath(p) for p in sys.argv[1:3]] if len(sys.argv) > 2 else build(work)
        port = free_ports(6)
        c = Copy(work, port)
        c.start(one)
        c.api("POST", "/api/settings", {"auto_join": False})
        c.api("POST", "/api/network/host", {"enabled": True, "owner": "Alex", "device_name": "Test Mac", "name": "Friends"})
        browser = Browser(work, port + 4)
        home = "http://127.0.0.1:%d/" % port
        windows = [Window(browser, n, home) for n in ("A", "B")]
        phones = []

        def phone(url):
            ctx = browser.call("Target.createBrowserContext")["browserContextId"]
            p = Window(browser, "The phone", "about:blank", ctx, (390, 844), mobile=True)
            p.call("Network.setUserAgentOverride", {"userAgent": "Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1"})
            p.goto(url)
            phones.append(p)
            return p
        for w in windows:
            w.until("!!S && !!S.network.joined", 15)
        parts = [("list", part_list), ("chat", part_chat), ("page", part_page), ("code", part_code), ("diagrams", part_diagrams), ("plans", part_plans), ("unsent", part_unsent), ("refused", part_refused), ("crowd", part_crowd), ("deleted", part_deleted), ("outside", part_outside), ("library", part_library), ("settings", part_settings), ("phone", part_phone),
                 ("rest", part_rest), ("first", part_first), ("again", part_again), ("newer", part_newer)]
        for name, run in parts:
            if wanted and not any(name.startswith(w) for w in wanted):
                continue
            t = time.time()
            print(name, flush=True)
            for w in windows:  # a part that broke off leaves nothing to the next
                w.eval("$('#prompt').value = ''; closeMenu()")
            try:
                run(c, *windows, phone, *{"first": (browser, home), "again": (one,), "newer": (one, two)}.get(name, ()))
            except Exception as e:  # the parts after it run all the same
                check("%s went to its end" % name, False, "".join(traceback.format_exception(e))[-1500:])
            if os.environ.get("LIVE_SLOW"):
                print("  %.1f s" % (time.time() - t), flush=True)
        for w in windows + phones:
            check("%s had no page errors" % w.name, not w.errors, "\n         ".join(w.errors[:5]))
        with open(os.path.join(work, "chimera.out")) as f:
            check("the program didn't crash", "panic:" not in f.read())
    finally:
        if browser:
            browser.close()
        if c:
            c.close()
        if os.environ.get("LIVE_KEEP"):
            print("kept:", work)
        else:
            shutil.rmtree(work, ignore_errors=True)
    slowest = sorted(times, reverse=True)[:3]
    print("%d of %d checks passed in %.0f s; the slowest to show: %s" % (checks - failed, checks, time.time() - t0, "; ".join("%s, %.1f s" % (w, t) for t, w in slowest)))
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
