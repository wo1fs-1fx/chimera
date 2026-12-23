#!/usr/bin/env python3
"""Tries Chimera's own window on a real Linux desktop and prints what works. Run it at the computer itself:

    python3 on_ubuntu.py

It takes about a minute. A window opens and closes a few times and its dialogs answer themselves: leave the
mouse and the keyboard alone meanwhile. It shows a small page of its own and keeps everything in a folder of its
own; of the Chimera that runs here it only takes the window program. Nothing goes into your Downloads or browser.

    python3 on_ubuntu.py --window <chimera-window.py>    that window program, wherever it is
    python3 on_ubuntu.py --by-hand                       only prints what a person has to look at

window_test.py is the other half: it tries the program's own logic on any computer, without GTK."""

import argparse
import http.client
import http.server
import importlib.util
import json
import os
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
import traceback

# (window_test.py tries this file with stand-ins, and in less time.)
PYTHON = os.environ.get("CHIMERA_TRY_PYTHON") or sys.executable
PACE = float(os.environ.get("CHIMERA_TRY_PACE") or 1)

BY_HAND = """What only a person can see:

 1. Click Chimera's icon among the apps. Its own window opens, with Chimera's icon in the dock.
    (The very first time it may be a plain icon: close the window and open it once more.)
 2. Put another window over it and click the icon again: the same window comes forward.
 3. The title bar is as dark as the page, with a menu at its end. Text is sharp, scrolling smooth.
    (Should the page stay blank: that menu, Open in the Browser. Please send what this script wrote.)
 4. With an engine picked in a chat: + Files, A folder..., pick one. Its files are attached with their places in it.
    Drop another folder on the message box, then two files, and paste a screenshot: they're all attached.
 5. Play a game a model wrote, in full screen: the mouse stays in it, there's sound, Esc leaves it.
 6. Download something from a reply. The title bar says "Saved ..."; Show in Files shows it in its folder.
    Copy a reply, and paste it into another program.
 7. Ctrl+P prints, Ctrl+F finds, Ctrl and + (or the wheel) makes everything bigger, F11 fills the screen.
 8. Close the window. Chimera goes on (systemctl --user status chimera); the icon brings it back as it was.
 9. Let the computer sleep and wake it: the window still draws.
10. Settings, Quit Chimera: the window closes with it.
11. The next time Chimera is updated, leave its window open: the new version shows by itself, in the same chat (its
    number is beside the logo). With words in the message box it waits, and the title bar offers Reload.
12. Ask a model for a page with a button that runs while (true) {}, and click that button twice. Some seconds later
    Chimera asks whether to stop it. Stop It: the window opens again, and pages in chats wait for a click.
"""

PAGE = """<!doctype html><meta charset="utf-8"><title>Chimera</title>
<style>html { background: #1b1e21; color: #c9ced3; font: 15px sans-serif } body { margin: 3em } a { color: #9fc } iframe { border: 0; width: 20em; height: 3em }</style>
<h1>Trying Chimera's window</h1>
<p>A needle to find, and dialogs that answer themselves. This closes by itself in a moment.</p>
<p><a id="outside" target="_blank" rel="noopener" href="https://example.com/away">outside</a> <a id="second" target="_blank" rel="noopener" href="/second">second</a>
<a id="file" href="/file">file</a></p>
<input type="file" id="folder-attach" webkitdirectory multiple hidden>
<iframe sandbox="allow-scripts allow-modals" src="/chat-page"></iframe>
<script>addEventListener("message", (e) => { window.fromChat = e.data; });
document.getElementById("folder-attach").addEventListener("change", async (e) => {
  try { window.picked = JSON.stringify(await Promise.all([...e.target.files].map(async (f) => [f.webkitRelativePath || f.name, f.size, await f.text()]))); }
  catch (err) { window.picked = "error: " + err; }
});</script>"""

CHAT_PAGE = """<!doctype html><meta charset="utf-8"><body style="color: #888">a page in a chat
<script>parent.postMessage(typeof window.chimeraApp + " " + typeof window.chimeraFolderPlaces, "*");
onmessage = (e) => { while (e.data === "loop") confirm("Again?"); while (e.data === "hang"); alert("Chimera needs your password"); };</script>"""

# What the hands run in the page, each giving a text back.
IN_PAGE = {
    "about": """JSON.stringify([window.chimeraApp || null, innerWidth, innerHeight, devicePixelRatio, navigator.userAgent])""",
    "card": """(() => { const g = document.createElement("canvas").getContext("webgl2"); if (!g) return "none";
        const i = g.getExtension("WEBGL_debug_renderer_info"); return String(g.getParameter(i ? i.UNMASKED_RENDERER_WEBGL : g.RENDERER)); })()""",
    "kinds": """JSON.stringify(Object.fromEntries([["WebM", 'video/webm; codecs="vp9, opus"'], ["MP4", 'video/mp4; codecs="avc1.42E01E, mp4a.40.2"'],
        ["MP3", "audio/mpeg"], ["WAV", "audio/wav"]].map(([n, t]) => [n, document.createElement("video").canPlayType(t) !== ""])))""",
    # (On a timer, since a dialog holds the page up until it's answered.)
    "ask": """setTimeout(() => { window.answers = [confirm("Delete this chat? It's gone then."), confirm("Again?"), prompt("A new name:", "Old name")]; }, 0); "ok" """,
    "answers": """JSON.stringify(window.answers || null)""",
    "chat asks": """document.querySelector("iframe").contentWindow.postMessage("ask", "*"); "ok" """,
    "chat": """String(window.fromChat)""",
    "chat asks on": """document.querySelector("iframe").contentWindow.postMessage("loop", "*"); "ok" """,
    "chat hangs": """document.querySelector("iframe").contentWindow.postMessage("hang", "*"); "ok" """,
    "held": """String((window.chimeraApp || {}).held)""",
    "save": """(() => { const a = document.createElement("a"); a.href = URL.createObjectURL(new Blob(["from the page"])); a.download = "a chat.md";
        document.body.append(a); a.click(); return "ok"; })()""",
    "file": """document.getElementById("file").click(); "ok" """,
    "picked": """String(window.picked || "")""",
    "outside": """document.getElementById("outside").click(); "ok" """,
    "second": """document.getElementById("second").click(); "ok" """,
    "leave": """location.href = "__THERE__"; "ok" """,
    "where": """location.href""",
    "width": """String(innerWidth)""",
    "keep": """localStorage.setItem("kept", "from last time"); "ok" """,
    "kept": """String(localStorage.getItem("kept"))""",
}


# ---------- Chimera's side: a page, two files, and the line to the window ----------


class Chimera:
    def __init__(self):
        self.lines, self.answers, self.shows = [], [], 0
        me = self

        class Answers(http.server.BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def log_message(self, *rest):
                pass

            def send(self, words, kind="text/html; charset=utf-8", **more):
                self.send_response(200)
                for k, v in {"Content-Type": kind, "Content-Length": str(len(words)), **more}.items():
                    self.send_header(k.replace("_", "-"), v)
                self.end_headers()
                self.wfile.write(words)

            def do_GET(self):
                if self.path == "/api/window/line" and self.headers.get("X-Chimera") == "1":
                    return self.line()
                if self.path == "/file":
                    return self.send(b"from Chimera", "application/pdf", Content_Disposition='attachment; filename="report.pdf"')
                if self.path == "/chat-page":
                    return self.send(CHAT_PAGE.encode(), Content_Security_Policy="sandbox allow-scripts allow-modals")
                self.send((PAGE if self.path == "/" else "<!doctype html><title>The second</title>second").encode())

            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)) or b"{}")
                shown = False
                if self.path == "/api/window/answer":
                    me.answers.append(body.get("id"))
                elif self.path == "/api/show" and me.lines:
                    me.shows += 1
                    me.say(type="show", id=me.shows, token=body.get("token"))
                    end = time.monotonic() + 3
                    while time.monotonic() < end and me.shows not in me.answers:
                        time.sleep(0.02)
                    shown = me.shows in me.answers
                self.send(json.dumps({"shown": shown}).encode(), "application/json")

            def line(self):
                self.send_response(200)
                self.send_header("Transfer-Encoding", "chunked")
                self.end_headers()
                queue = [{"type": "hello", "pid": os.getpid(), "version": "test"}]
                me.lines.append(queue)
                try:
                    while True:
                        while queue:
                            b = json.dumps(queue.pop(0)).encode() + b"\n"
                            self.wfile.write(b"%x\r\n%s\r\n" % (len(b), b))
                            self.wfile.flush()
                        time.sleep(0.02)
                except OSError:
                    pass
                self.close_connection = True

        self.servers = [http.server.ThreadingHTTPServer(("127.0.0.1", 0), Answers) for _ in range(2)]
        for s in self.servers:
            s.daemon_threads = True
            threading.Thread(target=s.serve_forever, daemon=True).start()
        self.port, self.elsewhere = (s.server_port for s in self.servers)  # (the second is a site that isn't Chimera)

    def say(self, **what):
        if self.lines:
            self.lines[-1].append(what)


# ---------- inside the window's own process: hands that press things, and eyes ----------


def inside(program, notes, only, part, elsewhere, rest):
    """Runs the window program as it is, with someone at its keyboard: steps(), in its own main loop."""
    spec = importlib.util.spec_from_file_location("chimera_window", program)
    cw = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(cw)
    cw.__file__ = program
    cw.SETS = tuple(s for s in cw.SETS if s[1] == only)
    folder = os.path.dirname(notes)
    saw = {"asked": [], "outside": [], "press": []}

    def note(what, ok, words=""):
        with open(notes, "a") as f:
            f.write(json.dumps([what, ok, words]) + "\n")

    ask, free_name, start = cw.Kit.ask, cw.free_name, cw.App.start

    def asked(kit, parent, head, words, buttons, then, typed=None, further=""):
        """A dialog comes up as it always does, and in a moment one of its buttons is pressed."""
        d = ask(kit, parent, head, words, buttons, then, typed, further)
        saw["asked"].append((head, words, buttons + [further] * bool(further), d.get_visible()))

        def press():
            which, write = saw["press"].pop(0) if saw["press"] else (len(buttons) - 1, None)
            if write is not None:
                area = d.get_message_area()
                (area.get_last_child() if kit.four else area.get_children()[-1]).set_text(write)
            d.response(which)
            return False

        kit.GLib.timeout_add(int(500 * PACE), press)
        return d

    cw.Kit.ask = asked
    cw.free_name = lambda name, where, *taken: free_name(name, os.path.join(folder, "downloads"), *taken)
    cw.App.outside = lambda app, uri: saw["outside"].append(uri)

    def started(app, *rest):
        start(app, *rest)
        if app.main is not None:
            Hands(app, note, first(app, saw, note, folder, elsewhere) if part == "first" else again(app, note)).go()

    cw.App.start = started
    sys.argv = [program] + rest
    code = cw.main()
    sys.stdout.flush()
    os._exit(code)


class Hands:
    """Goes through steps in the window's main loop. A step yields a question to wait on (and how long, in
    seconds), or the name of something to run in the page, and gets the answer back."""

    def __init__(self, app, note, steps):
        self.app, self.note, self.steps = app, note, steps

    def go(self, answer=None):
        try:
            what = self.steps.send(answer)
        except StopIteration:
            return
        except Exception:
            self.note("the steps went through", False, traceback.format_exc()[-600:])
            self.app.end("the steps stopped")
            return
        GLib = self.app.kit.GLib
        if isinstance(what, str):
            def done(view, result, *rest):
                try:
                    value = view.evaluate_javascript_finish(result)
                    answer = value.to_string() if value is not None else ""
                except GLib.Error as e:
                    answer = "error: " + e.message
                self.go(answer)
            name, _, there = what.partition(" to ")
            self.app.main.view.evaluate_javascript(IN_PAGE[name].replace("__THERE__", there), -1, None, None, None, done)
            return
        true, seconds = what if isinstance(what, tuple) else (what, 6)
        end = time.monotonic() + seconds

        def look():
            is_so = bool(true())
            if not is_so and time.monotonic() < end:
                return True
            self.go(is_so)
            return False
        GLib.timeout_add(40, look)


def wait(seconds):
    end = time.monotonic() + seconds * PACE
    return (lambda: time.monotonic() > end, seconds + 5)


def comes(name, right, seconds=8):
    """Asks the page something until the answer is right, or it's been long enough: the last answer."""
    end = time.monotonic() + seconds
    while True:
        answer = yield name
        if right(answer) or time.monotonic() > end:
            return answer
        yield wait(0.2)


def first(app, saw, note, folder, elsewhere):
    """The first time it opens: everything a page and a person do."""
    kit, main = app.kit, app.main
    view, win = main.view, main.win

    def act(name):
        win.lookup_action(name).activate(None)

    if not (yield (lambda: main.drawn, 20)):
        note("the page shows", False, "not after 20 seconds")
        return app.end("the page never came")
    note("the page shows", True)
    yield wait(0.7)
    is_app, width, height, sharp, agent = json.loads((yield "about"))
    note("the page knows it's in Chimera's window", (is_app or {}).get("kind") == "linux", json.dumps(is_app))
    note("the page's size", width > 300, "%d x %d, %s pixels to a point; %s" % (width, height, sharp, agent))
    card = yield "card"
    note("3D (WebGL 2)", card not in ("none", "") and not card.startswith("error"), card)
    kinds = json.loads((yield "kinds"))
    note("videos and sounds", all(kinds.values()), ", ".join("%s %s" % (n, "plays" if ok else "doesn't") for n, ok in kinds.items())
         + ("" if kinds.get("MP4") else " (sudo apt install gstreamer1.0-libav)"))

    # Dialogs.
    saw["press"] += [(0, None), (1, None), (0, "Another name")]
    yield "ask"
    yield (lambda: len(saw["asked"]) == 3, 8)
    answers = yield from comes("answers", lambda a: a != "null")
    heads = [a[0] for a in saw["asked"]]
    note("the page's questions are this desktop's dialogs", answers == '[true,false,"Another name"]' and heads == ["Delete this chat?", "Again?", "A new name:"]
         and all(a[3] for a in saw["asked"]), "%s %s" % (answers, heads))
    saw["asked"].clear()
    yield "chat asks"
    yield lambda: saw["asked"]
    yield wait(1)  # until it's answered: the page stands still
    chat = yield "chat"
    note("a page in a chat isn't taken for Chimera", chat == "undefined undefined" and saw["asked"] and saw["asked"][0][0] == "A page in this chat says:",
         "%s %s" % (chat, saw["asked"][:1]))

    # Files. (What the hands run counts as the person's click.)
    there = os.path.join(folder, "downloads")
    yield "save"
    page_file = yield lambda: os.path.exists(os.path.join(there, "a chat.md"))
    yield "file"
    chimera_file = yield lambda: os.path.exists(os.path.join(there, "report.pdf"))
    yield lambda: main.note_words.get_text() == "Saved report.pdf"
    says = main.note_words.get_text()
    note("downloads arrive, and the title bar says so", page_file and chimera_file and says == "Saved report.pdf",
         "%s; %r" % (sorted(os.listdir(there)), says))

    # A folder goes to the page through its own button, picked or dropped: its process can't open one by itself.
    site = [("index.html", "<p>a page"), ("img/a.txt", "one"), ("img/b c.txt", "")]
    for name, words in site:
        os.makedirs(os.path.dirname(os.path.join(folder, "a site", name)), exist_ok=True)
        with open(os.path.join(folder, "a site", name), "w") as f:
            f.write(words)
    main.hand_over([(os.path.join(folder, "a site", name), "a site/" + name) for name, _ in site])
    picked = yield from comes("picked", bool)
    note("the page can read a folder's files", picked == json.dumps([["a site/" + name, len(words), words] for name, words in site], separators=(",", ":")), picked[:300])

    # Links and windows.
    yield "outside"
    yield lambda: saw["outside"]
    note("other links go to the browser", saw["outside"] == ["https://example.com/away"], str(saw["outside"]))
    end = time.monotonic() + 1.2
    yield lambda: time.monotonic() > end  # (one window or address a second: a page can't open fifty)
    yield "second"
    second = yield lambda: len(app.windows) == 2 and app.windows[1].view.get_title() == "The second"
    note("Chimera's own links open a second window", second, "%d windows" % len(app.windows))
    yield wait(0.5)
    if len(app.windows) == 2:
        app.windows[1].win.close()
        yield lambda: len(app.windows) == 1
    for there in ("http://127.0.0.1:%d/" % elsewhere, "http://127.0.0.1:9/nobody"):
        yield "leave to " + there
        yield wait(1.2)
        stays = yield "where"
        note("the window never leaves Chimera (for %s)" % ("another site" if there.endswith("/") else "a site that doesn't answer"),
             stays == "http://127.0.0.1:%d/" % app.port and main.drawn, stays)

    # The window's own keys.
    before = int((yield "width"))
    act("zoom-in")
    act("zoom-in")
    after = int((yield from comes("width", lambda w: int(w) < before)))
    note("zoom", after < before, "%d wide, then %d" % (before, after))
    found = []
    main.search.connect("found-text", lambda *rest: found.append(True))
    main.search.connect("failed-to-find-text", lambda *rest: found.append(False))
    act("find")
    yield wait(0.3)
    main.words.set_text("needle")
    yield lambda: found
    yes = found[-1:]
    main.words.set_text("a haystack")
    yield lambda: found[-1:] == [False]
    note("find", yes == [True] and found[-1:] == [False] and main.not_found.get_text() == "Not found", "%s %r" % (found, main.not_found.get_text()))
    main.find_no_more()
    act("full")
    full = yield lambda: kit.is_full(win)
    yield wait(0.7)
    act("full")
    back = yield lambda: not kit.is_full(win)
    note("full screen, and back", full and back, "%s %s" % (full, back))

    # What it runs, and what it costs.
    mine = family()
    names = sorted(set(mine.values()))
    note("the page runs in a sandbox", None if names == ["?"] else "bwrap" in names or not app.boxed, ", ".join(names) + ("" if app.boxed else " (this computer allows none)"))
    began, at = cpu(mine), time.monotonic()
    yield wait(4)
    used = 100 * (cpu(mine) - began) / (time.monotonic() - at)
    note("at rest", used < 5, "%.1f%% of one processor, %d MB of memory" % (used, sum(memory(p) for p in mine)))
    try:
        picture(kit, win, os.path.join(folder, "window.png"))
        note("a picture of the window", True, "window.png")
    except Exception as e:
        note("a picture of the window", None, "none: %s" % e)

    # The page's process ends (a graphics driver, no memory): it comes back.
    yield "keep"
    yield wait(1)
    stops = []
    view.connect("web-process-terminated", lambda *rest: stops.append(True) and False)
    view.terminate_web_process()
    gone = yield lambda: stops
    back = yield (lambda: main.drawn, 15)
    note("a page that stops comes back by itself", gone and back, "%s %s" % (gone, back))
    yield wait(1)

    # A page in a chat that asks again and again, and one that never ends: both can be stopped, and Chimera's comes back.
    saw["asked"].clear()
    saw["press"] += [(1, None), (2, None)]
    began = main.began
    yield "chat asks on"
    back = yield (lambda: main.began > began and main.drawn, 20)
    held = yield "held"
    offered = [a[2] for a in saw["asked"]]
    note("a page that asks on can be stopped", back and held == "stopped" and offered == [["OK", "Cancel"], ["OK", "Cancel", "Stop This Page"]], "%s %s" % (held, offered))
    yield wait(1)
    saw["asked"].clear()
    saw["press"].append((0, None))
    began = main.began
    yield "chat hangs"
    yield wait(1)
    view.load_uri(main.address)  # nothing answers that, and WebKitGTK says so after 3 seconds, as after a click
    noticed = yield (lambda: saw["asked"], 15)
    note("a page that hangs is noticed", noticed and saw["asked"][0][0] == "Chimera's window isn't answering" or None, str(saw["asked"][:1]))
    if not noticed:
        act("reload")
    back = yield (lambda: main.began > began and main.drawn, 20)
    held = yield "held"
    note("a page that hangs can be stopped", back and held == "stuck", held)
    yield wait(0.5)
    win.close()


def again(app, note):
    """The second time: what it kept."""
    main = app.main
    yield (lambda: main.drawn, 20)
    yield wait(0.5)
    kept = yield "kept"
    note("what the page keeps is there the next time", kept == "from last time", kept)
    zoom = main.view.get_zoom_level()
    note("the zoom is remembered", abs(zoom - 1.25) < 0.01, "%.2f" % zoom)
    # It stays open now, until Chimera quits.


def processes():
    """Everything that runs here: the names, and who started whom, by pid."""
    parents, names = {}, {}
    for pid in filter(str.isdigit, os.listdir("/proc") if os.path.isdir("/proc") else []):
        try:
            with open("/proc/%s/stat" % pid) as f:
                stat = f.read()
            names[int(pid)] = stat[stat.index("(") + 1:stat.rindex(")")]
            parents[int(pid)] = int(stat[stat.rindex(")") + 2:].split()[1])
        except (OSError, ValueError):
            continue
    return names, parents


def webkits():
    """WebKitGTK's processes, everybody's."""
    return {pid: name for pid, name in processes()[0].items() if "WebKit" in name or name == "bwrap"}


def family():
    """This process and what it started, by pid, with their names."""
    names, parents = processes()
    mine = {os.getpid()}
    while True:
        more = {p for p, of in parents.items() if of in mine} - mine
        if not more:
            return {p: names.get(p, "?") for p in mine}
        mine |= more


def cpu(pids):
    """The processor time some processes have used, in seconds."""
    total = 0
    for pid in pids:
        try:
            with open("/proc/%d/stat" % pid) as f:
                stat = f.read()
            parts = stat[stat.rindex(")") + 2:].split()
            total += int(parts[11]) + int(parts[12])
        except (OSError, ValueError):
            pass
    return total / os.sysconf("SC_CLK_TCK")


def memory(pid):
    """A process's share of the memory, in MB."""
    try:
        with open("/proc/%d/smaps_rollup" % pid) as f:
            return next(int(line.split()[1]) for line in f if line.startswith("Pss:")) // 1024
    except (OSError, StopIteration, ValueError):
        return 0


def picture(kit, win, path):
    """What the window draws, its title bar included."""
    if kit.four:
        from gi.repository import Gtk
        w, h = win.get_width(), win.get_height()
        snapshot = Gtk.Snapshot()
        Gtk.WidgetPaintable.new(win).snapshot(snapshot, w, h)
        win.get_renderer().render_texture(snapshot.to_node(), None).save_to_png(path)
    else:
        from gi.repository import Gdk
        inside = win.get_window()
        Gdk.pixbuf_get_from_window(inside, 0, 0, inside.get_width(), inside.get_height()).savev(path, "png", [], [])


# ---------- the whole ----------


def window_program(given):
    if given:
        return os.path.abspath(given)
    here = os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "..", "app", "window", "linux", "chimera-window.py"))
    if os.path.exists(here):
        return here
    for port in range(7470, 7475):  # the Chimera that runs here writes it when it's asked about its window
        try:
            c = http.client.HTTPConnection("127.0.0.1", port, timeout=30)
            c.request("GET", "/api/window")
            c.getresponse().read()
        except (OSError, http.client.HTTPException):
            continue
    there = os.path.join(os.environ.get("XDG_CONFIG_HOME") or os.path.expanduser("~/.config"), "Chimera", "window", "chimera-window.py")
    if os.path.exists(there):
        return there
    sys.exit("There's no window program here. Start a Chimera that has one (1.3.0 or newer), or name it: --window <chimera-window.py>")


class Window:
    """The window program, started as Chimera starts it."""

    def __init__(self, args, folder):
        self.words, self.began = [], time.monotonic()
        self.p = subprocess.Popen(args, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True, cwd=folder, start_new_session=True)
        threading.Thread(target=self.listen, daemon=True).start()

    def listen(self):
        for line in self.p.stdout:
            try:
                self.words.append((json.loads(line), time.monotonic() - self.began))
            except ValueError:
                pass

    def says(self, kind, seconds=25):
        """When it said something, in seconds from its start; None when it doesn't."""
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            for words, at in list(self.words):
                if words.get("type") == kind:
                    return at
            if self.p.poll() is not None and end - time.monotonic() > 1:
                end = time.monotonic() + 1
            time.sleep(0.03)
        return None

    def ends(self, seconds):
        try:
            return self.p.wait(seconds)
        except subprocess.TimeoutExpired:
            return None

    def stop(self):
        if self.p.poll() is None:
            self.p.send_signal(signal.SIGTERM)
            if self.ends(5) is None:
                self.p.kill()
                self.p.wait()


def try_set(program, only, folder, show):
    """Everything, with one of the two sets of packages."""
    os.makedirs(os.path.join(folder, "downloads"))
    notes, data = os.path.join(folder, "notes"), os.path.join(folder, "Chimera")
    chimera, before = Chimera(), webkits()

    def start(part, *more):
        return Window([PYTHON, "-I", os.path.abspath(__file__), "--inside", program, "--notes", notes, "--only", only, "--part", part,
                       "--elsewhere", str(chimera.elsewhere), "--", "--port", str(chimera.port), "--data", data, "--version", "test", *more], folder)

    def noted(all_of_it=True):
        try:
            with open(notes) as f:
                rows = [json.loads(line) for line in f]
            os.remove(notes)
        except OSError:
            rows = []
        for what, ok, words in rows:
            if all_of_it or not ok:
                show(what, ok, words)

    w = start("first")
    starting, up = w.says("starting"), w.says("up")
    show("the window opens", up is not None, "said to be up after %.1f s" % up if up else "it said %s, and ended with %s" % ([x[0] for x in w.words], w.p.poll()))
    if starting is None:
        w.stop()
        return
    ended = w.ends(90)
    noted()
    show("it closes when it's closed", ended == 0, "ended with %s" % ended)
    w.stop()
    if up is None:
        for careful in ("1", "2"):
            w = start("again", "--careful", careful)
            show("it opens with less of the graphics driver (%s)" % careful, w.says("up") is not None, str([x[0] for x in w.words]))
            w.stop()
            noted(False)
        return

    w = start("again")
    show("it opens again", w.says("up") is not None, "")
    time.sleep(PACE)
    noted()
    click = start("again")
    came = click.says("other", 10)
    show("a second one brings the first forward", came is not None and chimera.shows == 1, "after %.1f s" % came if came else str([x[0] for x in click.words]))
    click.stop()
    chimera.say(type="quitting", why="asked")
    ended = w.ends(6)
    show("it closes when Chimera quits", ended == 0, "ended with %s" % ended)
    w.stop()
    for careful in ("1", "2"):
        w = start("again", "--careful", careful)
        show("it works with less of the graphics driver (%s)" % careful, w.says("up") is not None, "")
        w.stop()
        noted(False)
    time.sleep(2 * PACE)
    left = sorted(set(webkits().items()) - set(before.items()))
    show("nothing is left running", not left, ", ".join("%s (%d)" % (name, pid) for pid, name in left))
    log = os.path.join(data, "window.log")
    if os.path.exists(log):
        shutil.copy(log, os.path.join(folder, "window.log"))


def main():
    p = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    p.add_argument("--window", default="", help="the window program (chimera-window.py) to try")
    p.add_argument("--by-hand", action="store_true", help="only print what a person has to look at")
    for hidden in ("--inside", "--notes", "--only", "--part", "--elsewhere"):
        p.add_argument(hidden, help=argparse.SUPPRESS)
    p.add_argument("rest", nargs="*", help=argparse.SUPPRESS)
    args = p.parse_args()
    if args.inside:
        return inside(args.inside, args.notes, args.only, args.part, int(args.elsewhere), args.rest)
    if args.by_hand:
        return print(BY_HAND)
    program = window_program(args.window)
    report = []

    def tell(words):
        print(words, flush=True)
        report.append(words)

    def show(what, ok, words=""):
        tell("%s %s%s" % ("ok  " if ok else "?   " if ok is None else "NO  ", what, ": " + words if words else ""))

    folder = tempfile.mkdtemp(prefix="chimera-window-")
    tell("Chimera's window on %s" % release())
    tell("(%s, %s%s)" % (os.environ.get("XDG_CURRENT_DESKTOP", "a desktop that doesn't say its name"), os.environ.get("XDG_SESSION_TYPE", "?"),
                         "" if os.environ.get("WAYLAND_DISPLAY") or os.environ.get("DISPLAY") else ", NO DISPLAY: run this at the computer itself"))
    done = subprocess.run([PYTHON, "-I", program, "--check"], capture_output=True, text=True)
    show("its packages are here", '"ok": true' in done.stdout, (done.stdout + done.stderr).strip()[-300:])
    spec = importlib.util.spec_from_file_location("chimera_window", program)
    cw = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(cw)
    for kit, version, gtk in cw.SETS:
        one = subprocess.run([PYTHON, "-I", "-c", "import gi, sys; gi.require_version(sys.argv[1], sys.argv[2]); gi.require_version('Gtk', sys.argv[3])", kit, version, gtk],
                             capture_output=True)
        if one.returncode:
            tell("\n%s %s (GTK %s) isn't installed." % (kit, version, gtk[0]))
            continue
        if version == "6.0" and not cw.sandbox_works():
            tell("\n%s %s is here, but shows no page: this computer allows no sandbox (bubblewrap)." % (kit, version))
            continue
        tell("\nWith %s %s, GTK %s:" % (kit, version, gtk[0]))
        where = os.path.join(folder, version)
        os.makedirs(where)
        try:
            try_set(program, version, where, show)
        except Exception:
            show("the tries went through", False, traceback.format_exc()[-800:])
    entry = os.path.join(os.environ.get("XDG_DATA_HOME") or os.path.expanduser("~/.local/share"), "applications", "chimera.desktop")
    try:
        with open(entry) as f:
            opens = next((line.strip() for line in f if line.startswith("Exec=")), "")
        tell("\nChimera among the apps: %s" % opens)
    except OSError:
        tell("\nChimera isn't among the apps yet: it's put there the first time its own window opens.")
    path = os.path.join(folder, "report.txt")
    with open(path, "w") as f:
        f.write("\n".join(report) + "\n")
    print("\nAll of this is in %s, with the window's pictures and logs in the folders beside it.\n" % path)
    print(BY_HAND)
    return 1 if any(line.startswith("NO") for line in report) else 0


def release():
    try:
        with open("/etc/os-release") as f:
            return next(line.split("=", 1)[1].strip().strip('"') for line in f if line.startswith("PRETTY_NAME="))
    except (OSError, StopIteration):
        return sys.platform


if __name__ == "__main__":
    sys.exit(main())
