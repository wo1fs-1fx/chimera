#!/usr/bin/env python3
"""What moves in Chimera's page and what it draws, view by view, in headless Chrome:

    cd app && go build -o /tmp/chimera . && cd ..
    python3 tests/window/still.py /tmp/chimera [--secs 4] [--names] [--ports <the first of 20 free ones, when stack.py's are taken>]
    python3 tests/window/still.py --at 18470      (a test copy that runs already: it's only looked at)

A made-up network of three computers (tests/screenshots/stack.py) goes about its work meanwhile: one of the others
asks for something in each view, so the page keeps hearing news. For each view it says how many animations run and
videos play, how often the page drew something (each function of its own named render...), how many things in it
changed, and how much news came (--names: which). Models, Activity, Settings and a finished chat have nothing that moves; no view draws
what another one shows; and once nobody can see the page nothing moves, is drawn or changes, until it's seen again.
Ends with 1 when that isn't so. About a minute and a half; power.py measures what it costs in the Mac's own window."""
import http.client, json, os, shutil, sys, tempfile, threading, time

here = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(here, "..", "screenshots"))
import stack
from cdp import Chrome

READY = "document.readyState === 'complete' && document.querySelector('#state-word') && document.querySelector('#state-word').textContent.length > 0"
# Before the page's own code: the news its stream brings is counted, whatever kinds there are.
HEAR = """(() => { const ES = window.EventSource; window.__heard = 0; window.EventSource = class extends ES {
  addEventListener(kind, f, o) { super.addEventListener(kind, kind === "open" || kind === "error" ? f : (e) => { window.__heard++; f.call(this, e); }, o); } }; })()"""
# After it: every function named render... counts its calls (the page calls them by name, so these are what it calls).
COUNT = """(() => { window.__drew = {}; window.__changed = {};
  for (const k of Object.keys(window)) { const f = window[k]; if (/^render[A-Z]?/.test(k) && typeof f === "function") window[k] = function (...a) { __drew[k] = (__drew[k] || 0) + 1; return f.apply(this, a); }; }
  const name = (e) => (e ? (e.id ? "#" + e.id : e.tagName.toLowerCase() + (e.getAttribute("class") ? "." + e.getAttribute("class").trim().split(/\\s+/)[0] : "")) : "");
  new MutationObserver((ms) => { for (const m of ms) { // one written with what it held already isn't a change
    if (m.type === "attributes" && m.target.getAttribute(m.attributeName) === m.oldValue || m.type === "characterData" && m.target.data === m.oldValue) continue;
    const e = m.target.nodeType === 1 ? m.target : m.target.parentElement, k = name(e) + (m.attributeName ? "[" + m.attributeName + "]" : "");
    __changed[k] = (__changed[k] || 0) + 1; } }).observe(document, { subtree: true, childList: true, attributes: true, attributeOldValue: true, characterData: true, characterDataOldValue: true }); return 1; })()"""
START = "(() => { window.__drew = {}; window.__changed = {}; window.__heard = 0; return 1; })()"
LOOK = """(() => { const a = document.getAnimations().filter((x) => x.playState === "running"), v = [...document.querySelectorAll("video")].filter((x) => !x.paused && !x.ended);
  const names = [...a.map((x) => x.animationName || x.transitionProperty || "an animation"), ...v.map((x) => x.currentSrc.split("/").pop())];
  return { animations: a.length, videos: v.length, names: [...new Set(names)].slice(0, 5), drew: __drew, changed: __changed, heard: __heard }; })()"""
SEEN = """((on) => { Object.defineProperty(document, "hidden", { configurable: true, get: () => !on }); Object.defineProperty(document, "visibilityState", { configurable: true, get: () => (on ? "visible" : "hidden") });
  document.dispatchEvent(new Event("visibilitychange")); return 1; })(%s)"""
# Which view shows what these draw.
SHOWN_IN = {**dict.fromkeys(["renderDeck", "renderRack", "renderHelp", "renderMine"], "network"), **dict.fromkeys(["renderModels", "renderOwned", "renderDrives", "renderCable"], "models"),
            **dict.fromkeys(["renderMessages", "renderRail", "renderContext"], "chat"), **dict.fromkeys(["renderLibrary", "renderSkills", "renderStyles", "renderShelf", "renderDocs"], "library"),
            "renderActivity": "activity", "renderSettings": "settings"}
# name, the view it's in, how to get there, whether something may move there
VIEWS = [("Network", "network", "setView('network')", True), ("Models", "models", "setView('models'), setModelsTab('mine')", False), ("Models, Browse", "models", "setModelsTab('browse')", False),
         ("Models, Advanced", "models", "setModelsTab('advanced')", True), ("Library", "library", "setView('library')", True), ("Activity", "activity", "setView('activity')", False),
         ("Settings", "settings", "setView('settings')", False), ("A finished chat", "chat", "setView('chat')", False), ("An empty chat", "chat", "newChat()", True), ("Activity, after that", "activity", "setView('activity')", False)]


def ask(port, message):
    """Sends a chat message to that computer and waits for its answer."""
    c = http.client.HTTPConnection("127.0.0.1", port, timeout=60)
    c.request("POST", "/api/chat", json.dumps({"message": message, "model": "", "session_id": ""}).encode(), {"X-Chimera": "1", "Content-Type": "application/json"})
    r = c.getresponse()
    while True:
        line = r.fp.readline()
        if not line or line.startswith(b"data: ") and json.loads(line[6:]).get("type") in ("done", "error", "cancelled"):
            return


def main():
    args = sys.argv[1:]

    def opt(name, d=None):
        if name not in args: return d
        i = args.index(name); v = args[i + 1]; del args[i:i + 2]
        return v

    at, secs, base, names = opt("--at"), float(opt("--secs", "4")), int(opt("--ports", "0")), "--names" in args
    if names: args.remove("--names")
    if not at and not args: sys.exit(__doc__)
    work, wrong, chrome = tempfile.mkdtemp(prefix="chimera-still-"), [], None
    if base:
        for i, d in enumerate(stack.DEVICES): d["ui"], d["ollama"] = base + i, base + 14 + i
        stack.HUB = base + 10
    if not at: stack.up(args[0], os.path.join(work, "pool"))
    try:
        port, others = int(at) if at else stack.DEVICES[0]["ui"], None if at else stack.DEVICES[2]["ui"]
        if others: ask(port, "What's the difference between a CPU and a GPU? Two sentences, please.")
        chrome = Chrome(work, port=int(os.environ.get("CHROME_PORT", "19223")), size=(1440, 900), scale=1)
        chrome.call("Page.addScriptToEvaluateOnNewDocument", {"source": HEAR})
        chrome.goto(f"http://127.0.0.1:{port}/", ready=READY)
        chrome.eval(COUNT)
        print("over %g s" % secs, "animations".rjust(22), "videos".rjust(7), "draws".rjust(6), "changes".rjust(8), "news".rjust(5))

        def look(name, wait=2.5):
            time.sleep(wait)  # what a view does as it opens is over
            if others: threading.Thread(target=lambda: ask(others, "Give me five names for a bakery."), daemon=True).start()
            chrome.eval(START)
            time.sleep(secs)
            v = chrome.eval(LOOK)
            v["drew"].pop("render", None)  # the door the news comes in by: whether it draws anything is up to it
            print(name.ljust(24), "%5d %7d %6d %8d %5d  " % (v["animations"], v["videos"], sum(v["drew"].values()), sum(v["changed"].values()), v["heard"]), ", ".join(v["names"]))
            if names: print("    drawn:   " + ", ".join(f"{k} {n}" for k, n in sorted(v["drew"].items()))); print("    changed: " + ", ".join(f"{k} {n}" for k, n in sorted(v["changed"].items(), key=lambda x: -x[1])[:12]))
            return v

        def fault(name, what):
            wrong.append(f"{name}: {what}")

        for name, view, js, moves in VIEWS:
            chrome.eval(f"({js}, 1)")
            v = look(name, 4 if view in ("network", "library") else 2.5)
            if not moves and v["animations"] + v["videos"]: fault(name, "something moves: " + ", ".join(v["names"]))
            strays = sorted(k for k in v["drew"] if SHOWN_IN.get(k, view) != view)
            if strays: fault(name, "draws what isn't shown: " + ", ".join(strays))
        for name, js in (("Network, unseen", "setView('network')"), ("An empty chat, unseen", "setView('chat'), newChat()")):
            chrome.eval(f"({js}, 1)"); time.sleep(3)
            chrome.eval(SEEN % "false")
            v = look(name, 1)
            for k, what in (("animations", "move"), ("videos", "play")):
                if v[k]: fault(name, f"{v[k]} {what}")
            for k, what in (("drew", "still drawn"), ("changed", "still changing")):
                if v[k]: fault(name, f"{what}: " + ", ".join(v[k]))
            chrome.eval(START); chrome.eval(SEEN % "true"); time.sleep(1.5)
            v = chrome.eval(LOOK)
            if v["animations"] + v["videos"] == 0: fault(name, "seen again, nothing goes on")
    finally:
        if chrome: chrome.close()
        if not at: stack.down()
        shutil.rmtree(work, ignore_errors=True)
    print("\n".join(["", *wrong]) if wrong else "\nall still where it should be")
    sys.exit(1 if wrong else 0)


main()
