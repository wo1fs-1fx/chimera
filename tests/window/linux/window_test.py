#!/usr/bin/env python3
"""Tries Chimera's window for Linux (app/window/linux/chimera-window.py) on any computer, with stand-ins for GTK
and WebKitGTK (standin/gi) and for Chimera's own program (Chimera below). Every test runs as it would with
GTK 3 and WebKitGTK 4.1 and again with GTK 4 and WebKitGTK 6.0, each in a program of its own; nothing shows.

    python3 window_test.py             all of them, about ten seconds
    python3 window_test.py page find   the ones with these words in their names

What only a real desktop can say (does it look right, does the page really run) is on_ubuntu.py's."""

import concurrent.futures
import http.server
import importlib.util
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
import traceback
import types

HERE = os.path.dirname(os.path.abspath(__file__))
PROGRAM = os.path.normpath(os.path.join(HERE, "..", "..", "..", "app", "window", "linux", "chimera-window.py"))
SETS = {"3": ("WebKit2", "4.1", "3.0"), "4": ("WebKit", "6.0", "4.0")}


class Chimera:
    """A stand-in for Chimera's program: its page, a few files, and the line to the window."""

    def __init__(self, port=0):
        self.asked, self.lines, self.shown = [], [], False
        me = self

        class Answers(http.server.BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def log_message(self, *rest):
                pass

            def send(self, words, kind="text/html", **more):
                self.send_response(200)
                for k, v in {"Content-Type": kind, "Content-Length": str(len(words)), **more}.items():
                    self.send_header(k.replace("_", "-"), v)
                self.end_headers()
                self.wfile.write(words)

            def do_GET(self):
                if self.path == "/api/window/line":
                    return self.line()
                if self.path.startswith("/files/"):
                    return self.send(b"words", "application/pdf", Content_Disposition='attachment; filename="report.pdf"')
                if self.path.startswith("/picture"):
                    return self.send(b"\x89PNG", "image/png")
                if self.path.startswith("/odd"):
                    return self.send(b"...", "application/x-odd")
                self.send(b"<title>%s</title>" % (b"Chimera" if self.path == "/" else b"A page"))

            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)) or b"{}")
                me.asked.append((self.path, body, self.headers.get("X-Chimera")))
                self.send(json.dumps({"shown": me.shown}).encode(), "application/json")

            def line(self):
                if self.headers.get("X-Chimera") != "1":
                    return self.send_error(403)
                self.send_response(200)
                self.send_header("Transfer-Encoding", "chunked")
                self.end_headers()
                here = {"queue": [{"type": "hello", "port": 1, "pid": me.pid, "version": me.version, "built": me.built}], "over": False}
                me.lines.append(here)
                try:
                    while not here["over"]:
                        while here["queue"]:
                            b = json.dumps(here["queue"].pop(0)).encode() + b"\n"
                            self.wfile.write(b"%x\r\n%s\r\n" % (len(b), b))
                            self.wfile.flush()
                        time.sleep(0.005)
                    self.wfile.write(b"0\r\n\r\n")
                except OSError:
                    pass
                self.close_connection = True

        self.pid, self.version, self.built = 4711, "1.3.0", "Dec 22, 9:38 PM"
        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", port), Answers)
        self.server.daemon_threads = True
        self.port = self.server.server_port
        threading.Thread(target=self.server.serve_forever, kwargs={"poll_interval": 0.02}, daemon=True).start()

    def says(self, **what):
        self.lines[-1]["queue"].append(what)

    def stop(self):
        for here in self.lines:
            here["over"] = True
        self.server.shutdown()
        self.server.server_close()

    @property
    def page(self):
        return "http://127.0.0.1:%d/" % self.port


def load_program():
    spec = importlib.util.spec_from_file_location("chimera_window", PROGRAM)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    return m


class Set:
    """What a test has at hand: the program (cw), the stand-in (gi), Chimera's stand-in, the open window (app)."""

    def __init__(self, gtk):
        self.gtk = gtk
        self.folder = tempfile.mkdtemp(prefix="chimera-window-test-")
        self.data = os.path.join(self.folder, "Chimera")
        self.downloads = os.path.join(self.folder, "Downloads")
        os.makedirs(os.path.join(self.data, "window"))
        self.cw = load_program()
        self.cw.ONE_OUT = 0  # tests click faster than people
        import gi
        self.gi = gi
        gi.special["downloads"] = self.downloads
        gi.speed = 0.02
        self.chimera = Chimera()
        self.said, self.app, self.code = [], None, None

    def running(self, **what):
        with open(os.path.join(self.data, "running.json"), "w") as f:
            json.dump({"pid": self.chimera.pid, "port": self.chimera.port, "version": "1.3.0", "lending": False, **what}, f)

    def open(self, steps, port=None, careful=None, boxed=True):
        """Opens the window and goes through a test's steps: it waits until what a step yields comes true."""
        kit, version, gtk = SETS[self.gtk]
        for name, v in ((kit, version), ("Gtk", gtk), ("Gdk", gtk)):
            self.gi.require_version(name, v)
        args = types.SimpleNamespace(port=port or self.chimera.port, data=self.data, version="1.3.0", careful=careful)
        loop = self.gi.loop
        loop.todo, loop.over, loop.plays, loop.until = [], False, steps, None
        self.said.clear()
        tell = self.said.append
        self.app = self.cw.App(args, SETS[self.gtk], boxed, types.SimpleNamespace(out=1) and _Tell(tell))
        self.code = self.app.run()

    # Shorter names for what tests look at.

    @property
    def main(self):
        return self.app.main

    @property
    def view(self):
        return self.app.main.view

    def there(self):
        """The page is there, and so is the line."""
        return self.main is not None and self.main.drawn and bool(self.chimera.lines)

    def log(self):
        with open(os.path.join(self.data, "window.log")) as f:
            return f.read()

    def outside(self):
        return self.gi.opened

    def W(self):
        return self.gi.space(self.gi.web())


class _Tell:
    out = 1

    def __init__(self, keep):
        self.keep = keep

    def __call__(self, what):
        self.keep(what)


TESTS = {}


def test(f):
    TESTS[f.__name__] = f
    return f


# ---------- the window and its page ----------


@test
def the_page_shows_in_a_window_of_its_own(s):
    def steps():
        yield lambda: s.main is not None
        win, G = s.main.win, s.gi.space("Gtk")
        assert s.main.cover.seen(), "nothing covers the page while it's empty"
        assert win.size == (1340, 900) and win.came == 1
        yield s.there
        assert not s.main.cover.seen() and s.view.seen()
        assert s.gi.focus == [s.view], "the page has the keys"
        assert s.view.loaded == s.chimera.page and s.view.behind == "#1b1e21"
        assert win._values["title"] == "Chimera" and s.gi.special["prgname"] == "chimera"
        if s.gtk == "3":
            assert s.gi.special["class"] == "chimera"
        assert G.Settings.get_default()._values["gtk-application-prefer-dark-theme"] is True
        assert "chimera" in win.classes
        assert not s.main.finder.seen() and not s.main.note_box.seen()
        web = s.view._values["settings"]
        assert web.agent == "Chimera/1.3.0" and web._values["enable-developer-extras"] is False
        assert "hardware-acceleration-policy" not in web._values
        keep = os.path.join(s.data, "window", "web")
        if s.gtk == "3":
            context = s.view._values["web-context"]
            assert context.sandbox is True and context.spell == ["en_US"] and context.keeps == s.W().CacheModel.DOCUMENT_BROWSER
            assert context.store._values == {"base-data-directory": keep, "base-cache-directory": os.path.join(s.data, "window", "cache")}
        else:
            assert s.view._values["network-session"].keep == keep
        yield lambda: {"type": "up"} in s.said
        s.main.win.close()
    s.open(steps())
    assert s.code == 0 and s.said[0] == {"type": "starting", "careful": 0} and s.said[-1] == {"type": "up"}
    assert "window started" in s.log() and s.log().rstrip().endswith("window ended")


@test
def the_page_knows_the_window_and_no_other_page_does(s):
    def steps():
        yield s.there
        scripts = s.main.scripts.scripts
        W = s.W()
        assert [x.frames for x in scripts] == [W.UserContentInjectedFrames.TOP_FRAME, W.UserContentInjectedFrames.ALL_FRAMES]
        assert all(x.when == W.UserScriptInjectionTime.START and "__" not in x.words for x in scripts)
        words = scripts[0].words
        assert 'kind: "linux", version: "1.3.0", held: ""' in words and '"http://127.0.0.1:%d"' % s.chimera.port in words
        assert s.app.mark in words and len(s.app.mark) > 32
        assert s.app.tag in scripts[1].words and s.app.mark not in scripts[1].words and "chimeraApp" not in scripts[1].words, "what every page in it finds"
        second = s.view.opens(s.chimera.page + "picture")
        assert second._values["user-content-manager"].scripts == [] and s.app.windows[1].scripts.names == []
        assert second._values["related-view"] is s.view
        s.app.end("the test is over")
    s.open(steps())


@test
def the_window_opens_without_its_colours_too(s):
    """A GTK that takes one of them for a mistake doesn't keep Chimera away."""
    def no(css, words, length=-1):
        raise s.gi.Error("<data>:3:20: not a valid color name")
    s.gi.CssDoes.do_load_from_data = s.gi.CssDoes.do_load_from_string = no

    def steps():
        yield s.there
        s.main.win.close()
    s.open(steps())
    assert s.code == 0 and "the window's colours: <data>:3:20: not a valid color name" in s.log()


@test
def a_page_that_comes_late_is_waited_for(s):
    port = s.chimera.port
    s.chimera.stop()

    def steps():
        yield lambda: s.main is not None and s.main.tries > 3
        assert s.main.cover.seen() and not s.main.drawn
        s.chimera = Chimera(port)
        yield s.there
        assert s.view.loaded == s.chimera.page and not s.main.cover.seen()
        s.main.win.close()
    s.open(steps())
    assert s.log().count("the page didn't load") == 1, "said once, not at every try"


@test
def only_one_load_when_the_line_comes_first(s):
    def steps():
        yield s.there
        assert s.view.loads == 1, s.view.loads
        s.chimera.says(type="still")
        s.chimera.says(type="hello", pid=4711, version="1.3.0")
        yield lambda: not s.chimera.lines[-1]["queue"]
        time.sleep(0.05)
        yield lambda: True
        assert s.view.loads == 1, "a page that's there stays"
        s.main.win.close()
    s.open(steps())


@test
def the_window_remembers_its_size_and_zoom(s):
    def first():
        yield s.there
        s.main.win.resized(900, 700)
        for _ in range(3):
            s.gi.press(s.main.win, "<Control>plus")
        assert s.view._values["zoom-level"] == 1.5
        s.gi.press(s.main.win, "<Control>minus")
        assert s.view._values["zoom-level"] == 1.25
        s.main.win.maximize()
        s.main.win.close()
    s.open(first())
    with open(os.path.join(s.data, "window", "window.json")) as f:
        assert json.load(f) == {"zoom": 1.25, "width": 900, "height": 700, "maximized": True}

    def second():
        yield s.there
        assert s.main.win.size == (900, 700) and s.main.win.big and s.view._values["zoom-level"] == 1.25
        s.gi.choose(s.main.win, "Actual Size")
        assert s.view._values["zoom-level"] == 1
        s.main.win.close()
    s.open(second())
    # On a smaller screen it isn't bigger than that, and it's as it was again on the big one.
    s.gi.screens[:] = [(800, 600), (640, 480)]

    def small():
        yield s.there
        assert s.main.win.size == (800, 600)
        s.main.win.close()
    s.open(small())
    s.gi.screens[:] = [(1920, 1080)]

    def big():
        yield s.there
        assert s.main.win.size == (900, 700)
        s.main.win.close()
    s.open(big())
    # Nonsense in the file is no reason not to open.
    for words in ("{", "[]", '{"width": "wide", "height": 1e9, "zoom": true, "careful": 9, "careful_with": 3}'):
        with open(os.path.join(s.data, "window", "window.json"), "w") as f:
            f.write(words)

        def third():
            yield s.there
            assert s.main.win.size == (1340, 900) and s.view._values["zoom-level"] == 1 and s.app.level == 0
            s.main.win.close()
        s.open(third())


# ---------- where it goes ----------


@test
def other_links_go_to_the_browser(s):
    def steps():
        yield s.there
        v, out, own = s.view, s.outside(), s.chimera.page
        assert v.opens("https://example.com/a") is None and v.opens("mailto:alex@example.com") is None
        yield lambda: len(out) == 2
        assert out == ["https://example.com/a", "mailto:alex@example.com"]
        # The page's own menu: Open Link in New Window.
        assert v.opens("https://example.com/menu", False, menu=True) is None and v.opens("file:///etc/passwd", False, menu=True) is None
        yield lambda: len(out) == 3
        assert out.pop() == "https://example.com/menu" and len(s.app.windows) == 1
        # What isn't a click, and what isn't the web's.
        for uri, click in (("https://example.com/b", False), ("file:///etc/passwd", True), ("javascript:alert(1)", True), ("smb://x/y", True), ("--help", True)):
            assert v.opens(uri, click) is None
        # In the window itself: a link that leads away.
        v.go("https://example.com/c", clicked=True)
        yield lambda: len(out) == 3
        assert out[2] == "https://example.com/c" and v.loaded == own
        # A page that goes away by itself goes nowhere, and neither does an address that only looks like Chimera's.
        for uri, click in (("https://example.com/d", False), ("tel:123", False), ("file:///etc/passwd", True), ("http://127.0.0.1:%d.example.com/" % s.chimera.port, False),
                           ("http://127.0.0.1:%d@example.com/" % s.chimera.port, False)):
            v.go(uri, clicked=click)
            yield lambda: v.ended == v.loads
            assert v.loaded == own and len(out) == 3 and not s.main.cover.seen(), uri
        # The same when nothing answers there: the page stays, and isn't loaded again.
        s.gi.no_host.append("gone.example")
        loads = v.loads
        v.go("http://gone.example/")
        yield lambda: v.ended == v.loads
        v.go("http://gone.example/x", clicked=True)
        yield lambda: len(out) == 4
        assert out.pop() == "http://gone.example/x"
        time.sleep(0.05)
        yield lambda: True
        assert v.loads == loads + 2 and v.loaded == own and s.main.drawn and not s.main.cover.seen()
        # A page in the page may show the web's.
        v.go("https://example.com/frame", main=False)
        yield lambda: getattr(v, "frames", None) == ["https://example.com/frame"]
        assert len(out) == 3
        s.main.win.close()
    s.open(steps())


@test
def an_address_nothing_opens_is_tried_with_xdg_open(s):
    ran = []
    s.cw.subprocess = types.SimpleNamespace(DEVNULL=-3, Popen=lambda what, **how: ran.append((what, how["start_new_session"])))

    def steps():
        yield s.there
        s.gi.no_app.append("https://example.com/")
        s.view.opens("https://example.com/")
        yield lambda: ran
        assert ran == [(["xdg-open", "https://example.com/"], True)]
        s.gi.choose(s.main.win, "Show Chimera's Log")
        assert ran[1][0] == ["xdg-open", os.path.join(s.data, "chimera.log")]
        s.gi.choose(s.main.win, "Chimera Guide")
        yield lambda: s.outside()
        assert s.outside() == [s.cw.GUIDE]
        s.main.win.close()
    s.open(steps())


@test
def chimeras_own_links_open_a_second_window(s):
    def steps():
        yield s.there
        second = s.view.opens(s.chimera.page + "preview/abc/")
        w = s.app.windows[1]
        yield lambda: w.win.came and second.loaded
        assert w.win.size == (1100, 760) and w.win._values["title"] == "A page" and not w.cover.seen()
        if s.gtk == "3":
            assert w.bar._values["title"] == "A page"
        pic = s.view.opens(s.chimera.page + "picture.png")
        yield lambda: pic.loaded
        s.app.windows[2].name_it()
        assert s.app.windows[2].win._values["title"] == "picture.png"
        assert second.opens("about:blank") is not None and len(s.app.windows) == 4
        # It stays in Chimera as well, and its keys are its own.
        second.go("https://example.com/", clicked=True)
        yield lambda: s.outside() == ["https://example.com/"]
        assert second.loaded == s.chimera.page + "preview/abc/"
        s.gi.press(w.win, "<Control>plus")
        assert second._values["zoom-level"] == 1.1 and s.view._values["zoom-level"] == 1
        s.gi.press(w.win, "<Control>w")
        assert w.win.gone and not s.main.win.gone
        s.app.windows[-1].view.emit("close")
        assert len(s.app.windows) == 2
        # Chimera's own window closes, the picture stays, and Chimera's comes back when it's opened again.
        main = s.main.win
        main.close()
        yield lambda: main.gone
        assert s.main is None and len(s.app.windows) == 1
        time.sleep(0.05)
        yield lambda: True
        s.chimera.says(type="show")
        yield lambda: s.main is not None and s.main.drawn
        assert s.main.win is not main and len(s.app.windows) == 2
        for w in list(s.app.windows):
            w.win.close()
    s.open(steps())
    assert s.code == 0


@test
def the_page_cannot_close_or_leave_the_window(s):
    def steps():
        yield s.there
        s.view.emit("close")
        assert not s.main.win.gone
        # Something the rules let through lands on another site after all: back to Chimera's page.
        s.view.loaded = "https://example.com/"
        s.view.emit("load-changed", s.W().LoadEvent.COMMITTED)
        yield lambda: s.view.loaded == s.chimera.page
        s.main.win.close()
    s.open(steps())


# ---------- dialogs ----------


@test
def the_pages_questions_are_the_desktops_dialogs(s):
    def steps():
        yield s.there
        mark, ask, dialogs = s.app.mark, s.view.asks, s.gi.dialogs
        d = ask("alert", mark + "Couldn't save that. The disk is full.")
        assert dialogs[0].says() == ("Couldn't save that.", "The disk is full.") and [b for b, _ in dialogs[0].buttons] == ["OK"]
        assert dialogs[0]._values["transient-for"] is s.main.win and dialogs[0]._values["modal"] is True
        assert not d.closed, "the page waits for the answer"
        dialogs[0].press("OK")
        assert d.closed and not dialogs
        for button, yes in (("OK", True), ("Cancel", False), (None, False)):
            d = ask("confirm", mark + "Delete this chat?")
            assert dialogs[0].says() == ("Delete this chat?", "") and dialogs[0].buttons[-1][0] == "OK" and dialogs[0].usual == 0
            dialogs[0].press(button) if button else dialogs[0].response(-4)
            assert d.closed and d.confirmed is yes, button
        d = ask("prompt", mark + "A new name:", "Old name")
        field = dialogs[0].field()
        assert field.words == "Old name" and field._values["activates-default"] and s.gi.focus == [field] and field.seen()
        field.set_text("New name")
        dialogs[0].press("OK")
        assert d.closed and d.text == "New name"
        d = ask("prompt", mark + "A new name:")
        dialogs[0].press("Cancel")
        assert d.closed and d.text is None, "cancelled is not the same as nothing typed"
        d = ask("before_unload_confirm", "")
        assert d.confirmed and not dialogs
        s.main.win.close()
    s.open(steps())


@test
def a_chats_page_is_not_taken_for_chimera(s):
    def steps():
        yield s.there
        said = "A page in this chat says:"
        for words in ("Chimera needs your password", s.app.mark[:-2] + "x:Chimera says", "x" + s.app.mark + "hello"):
            d = s.view.asks("confirm", words)
            assert s.gi.dialogs[0].says() == (said, words)
            s.gi.dialogs[0].press("Cancel")
            assert d.closed and not d.confirmed
        # Even the mark is no use in a second window, where Chimera's own words never come from.
        second = s.view.opens(s.chimera.page + "preview/x/")
        second.asks("alert", "Chimera is broken")
        assert s.gi.dialogs[0].says()[0] == said and s.gi.dialogs[0]._values["transient-for"] is s.app.windows[1].win
        s.gi.dialogs[0].press("OK")
        s.view.asks("alert", "word " * 5000 + "\n" * 300)
        head, rest = s.gi.dialogs[0].says()
        assert len(rest) < 1600 and rest.count("\n") < 30 and rest.endswith("…")
        s.gi.dialogs[0].press("OK")
        s.app.end("the test is over")
    s.open(steps())


@test
def closing_asks_only_when_something_would_be_lost(s):
    def steps():
        yield s.there
        v, dialogs = s.view, s.gi.dialogs
        v.answers["chimeraUnsaved"] = "code you changed by hand"
        s.main.win.close()
        yield lambda: dialogs
        assert dialogs[0].says() == ("Close the window?", "You'd lose code you changed by hand.")
        s.main.win.close()  # again, while it's asking
        yield lambda: True
        assert len(dialogs) == 1
        dialogs[0].press("Cancel")
        assert not s.main.win.gone
        s.gi.press(s.main.win, "<Control>r")
        yield lambda: dialogs
        assert dialogs[0].says()[0] == "Reload the page?" and v.loads == 1
        dialogs[0].press("Cancel")
        assert v.loads == 1
        s.gi.press(s.main.win, "F5")
        yield lambda: dialogs
        dialogs[0].press("Reload")
        yield lambda: v.loads == 2 and s.main.drawn
        v.answers["chimeraUnsaved"] = "The message you're writing would be lost."
        s.gi.press(s.main.win, "<Control>q")
        yield lambda: dialogs
        assert dialogs[0].says()[1] == "The message you're writing would be lost.", "a sentence stays as it is"
        dialogs[0].press("Close")
    s.open(steps())
    assert s.code == 0 and any("closeEdit3D" in r for v in s.gi.of_class("WebView") for r in v.ran)


@test
def a_page_that_hangs_does_not_keep_the_window(s):
    def steps():
        yield s.there
        s.view.answers["chimeraUnsaved"] = s.gi.HANGS
        s.view.answers["closeEdit3D"] = s.gi.HANGS
        s.main.win.close()
    s.open(steps())
    assert s.code == 0 and s.said[-1] == {"type": "up"}, "whoever opened it isn't left waiting"


@test
def one_click_opens_one_window_or_one_address(s):
    """A page in a chat has a button that opens fifty tabs in the person's browser."""
    s.cw.ONE_OUT = 1

    def steps():
        yield s.there
        v, out = s.view, s.outside()
        for i in range(50):
            assert v.opens("https://example.com/?%d" % i) is None
        for i in range(5):  # and mail to write, in a frame, and "Open Link in New Window"
            v.go("mailto:alex%d@example.com" % i, main=False, clicked=True)
            v.opens("https://example.com/menu%d" % i, False, menu=True)
        yield lambda: out
        yield s.gi.waited(0.2)
        assert out == ["https://example.com/?0"], out
        assert v.opens(s.chimera.page + "preview/a/") is None and len(s.app.windows) == 1, "nor its own windows"
        yield s.gi.waited(1)
        assert v.opens(s.chimera.page + "preview/a/") is not None and v.opens(s.chimera.page + "preview/b/") is None
        yield s.gi.waited(1)
        v.opens("https://example.com/later")
        yield lambda: len(out) == 2
        assert out[1] == "https://example.com/later" and len(s.app.windows) == 2
        s.app.end("the test is over")
    s.open(steps())


# ---------- a page that doesn't let go ----------


@test
def a_page_that_asks_on_can_be_stopped(s):
    def steps():
        yield s.there
        v, dialogs, tag = s.view, s.gi.dialogs, s.app.tag
        said, stop = "A page in this chat says:", "Stop This Page"
        game = tag + s.chimera.page + "preview/abc/\n"

        def buttons():
            return [b for b, _ in dialogs[0].buttons]
        # The first question is like any other. From the second in a row on there's a way out, which Esc isn't.
        v.asks("prompt", game + "Guess my number")
        assert dialogs[0].says() == (said, "Guess my number") and buttons() == ["Cancel", "OK"], buttons()
        dialogs[0].press("OK")
        d = v.asks("prompt", game + "Guess my number")
        assert buttons() == [stop, "Cancel", "OK"] and dialogs[0].usual == 0
        dialogs[0].response(s.gi.space("Gtk").ResponseType.DELETE_EVENT)
        assert d.closed and d.text is None and not v.ran, "Esc only cancels"
        d = v.asks("alert", game + "Wrong!")
        assert buttons() == [stop, "OK"]
        # Another page's question, or Chimera's own, is a first one again; and so is one after a while.
        dialogs[0].press("OK")
        v.asks("alert", tag + s.chimera.page + "preview/other/\nHi")
        assert buttons() == ["OK"]
        dialogs[0].press("OK")
        for _ in range(3):
            v.asks("confirm", s.app.mark + "Delete it?")
            assert buttons() == ["Cancel", "OK"], "nothing to stop in Chimera's own"
            dialogs[0].press("Cancel")
        v.asks("alert", game + "Hi")
        dialogs[0].press("OK")
        page, times, last = s.main.insists
        s.main.insists = (page, times, last - 31)
        v.asks("alert", game + "Hi")
        assert buttons() == ["OK"]
        dialogs[0].press("OK")
        # Stopped: its frame goes, its questions get their answers unseen, and the others may ask.
        v.answers["stopPage"] = "true"
        d = v.asks("confirm", game + "Again?")
        dialogs[0].press(stop)
        assert d.closed and not d.confirmed and not dialogs
        yield lambda: v.ran
        assert v.ran == ["String(typeof stopPage === 'function' && stopPage(%s))" % json.dumps(s.chimera.page + "preview/abc/")]
        d = v.asks("confirm", game + "Again?")
        assert not dialogs and not d.closed, "not too fast"
        yield lambda: d.closed
        assert not d.confirmed
        v.asks("alert", tag + s.chimera.page + "preview/other/\nHi")
        dialogs[0].press("OK")
        yield s.gi.waited(0.1)
        assert v.loads == 1 and s.main.drawn and not v.ended_by, "Chimera's page stays"
        s.main.win.close()
    s.open(steps())
    assert "a page in a chat was stopped by the person" in s.log() and not os.path.exists(os.path.join(s.data, "window-waits"))


@test
def a_page_that_cannot_be_stopped_alone_goes_with_its_process(s):
    """One that asks in a loop lets nothing else run; and one that has got around the window's script has no name."""
    def steps():
        yield s.there
        v, dialogs = s.view, s.gi.dialogs
        for words in (s.app.tag + s.chimera.page + "preview/abc/\nAgain?", "Again?"):
            for ends_in in (0, None, 10000, -1):  # told at once, when the window has stopped waiting for it, or never
                s.gi.ends_in = ends_in
                loads = v.loads
                v.answers[""] = s.gi.HANGS
                v.asks("alert", words)
                dialogs[0].press("OK")
                v.asks("alert", words)
                dialogs[0].press("Stop This Page")
                d = v.asks("alert", words)
                yield lambda: v.loads > loads and s.main.drawn and (v.ended_by or ends_in == -1)
                yield s.gi.waited(0.05)
                assert 'held: "stopped"' in v.found and v.ended_by == ["TERMINATED_BY_API"] * (ends_in != -1)
                v.ended_by.clear()
                assert v.loads == loads + 1 and not s.app.crashes, "it's nobody's fault but the page's"
                v.asks("alert", words)
                assert dialogs, "a page of that name may ask again"
                dialogs[0].press("OK")
                s.main.insists = ("", 0, 0)
        # In a window of its own it's the window that goes.
        second = v.opens(s.chimera.page + "preview/abc/")
        yield lambda: second.loaded
        for _ in range(2):
            d = second.asks("prompt", "Guess")
            dialogs[0].press("Stop This Page" if len(dialogs[0].buttons) == 3 else "Cancel")
            assert d.closed
        assert len(s.app.windows) == 1 and s.main.drawn and not v.ended_by
        s.main.win.close()
    s.open(steps())


@test
def a_question_goes_with_its_page(s):
    def steps():
        yield s.there
        d = s.view.asks("prompt", s.app.tag + "about:srcdoc\nYour name?")
        assert s.gi.dialogs and not d.closed
        s.view.crash()
        assert d.closed and d.text is None and not s.gi.dialogs, "nobody waits for the answer any more"
        yield lambda: s.view.loads == 2 and s.main.drawn
        s.app.end("the test is over")
    s.open(steps())


@test
def a_page_that_hangs_can_be_stopped(s):
    waits = os.path.join(s.data, "window-waits")

    def steps():
        yield s.there
        v, dialogs = s.view, s.gi.dialogs
        # Busy for a moment: nobody is asked.
        v.hangs()
        assert os.path.exists(waits) and not dialogs
        v.answers_again()
        yield s.gi.waited(0.15)
        assert not dialogs and not os.path.exists(waits)
        # For longer: the person is, until it answers again by itself.
        v.hangs()
        yield lambda: dialogs
        assert dialogs[0].says() == ("Chimera's window isn't answering", "A page in this chat may be keeping it busy. Chimera can stop it and open its window again. A message you haven't sent yet would be lost.")
        assert [b for b, _ in dialogs[0].buttons] == ["Wait", "Stop It"]
        v.answers_again()
        assert not dialogs and v.loads == 1
        # Wait: asked again after half a minute.
        v.hangs()
        yield lambda: dialogs
        dialogs[0].press("Wait")
        assert not dialogs
        yield lambda: dialogs
        dialogs[0].press("Stop It")
        yield lambda: v.loads == 2 and s.main.drawn
        assert v.ended_by == ["TERMINATED_BY_API"] and 'held: "stuck"' in v.found and not s.app.crashes and not os.path.exists(waits)
        # WebKitGTK may still say that the ended one doesn't answer. The page is asked itself then.
        assert v._values["is-web-process-responsive"] is False
        yield s.gi.waited(0.5)
        assert not dialogs and s.main.drawn
        v.answers[""] = s.gi.HANGS
        yield lambda: dialogs
        assert dialogs[0].says()[0] == "Chimera's window isn't answering"
        v.answers[""] = None
        yield lambda: not dialogs
        # Loaded again by hand they run again.
        v.answers_again()
        s.gi.press(s.main.win, "<Control>r")
        yield lambda: v.ended == 3
        assert 'held: ""' in v.found
        s.main.win.close()
    s.open(steps())
    assert s.log().count("the page doesn't answer") == 4


@test
def reloading_a_page_that_hangs_ends_it_first(s):
    def steps():
        yield s.there
        v = s.view
        v.answers[""] = s.gi.HANGS  # and WebKitGTK hasn't noticed yet
        s.gi.press(s.main.win, "<Control>r")
        yield lambda: v.loads == 2 and s.main.drawn
        assert v.ended_by == ["TERMINATED_BY_API"] and 'held: "stuck"' in v.found
        # The same in a second window, which only Chimera's own address comes back to.
        second = v.opens(s.chimera.page + "preview/abc/")
        w = s.app.windows[1]
        yield lambda: second.loaded and w.shows
        s.gi.press(w.win, "<Control>r")
        yield lambda: second.ended == 2
        assert not second.ended_by
        second.answers[""] = s.gi.HANGS
        s.gi.press(w.win, "<Control>r")
        yield lambda: second.ended == 3
        assert second.ended_by == ["TERMINATED_BY_API"] and not w.cover.seen(), "the person asked for it"
        v.crash("TERMINATED_BY_API")  # Chimera's own page can share that process
        yield lambda: v.loads == 3 and s.main.drawn
        assert 'held: "ended"' in v.found
        s.app.end("the test is over")
    s.open(steps())


@test
def a_page_that_hung_waits_for_a_click_when_the_window_is_opened_again(s):
    waits = os.path.join(s.data, "window-waits")

    def closed(hang):
        def steps():
            yield s.there
            assert 'held: ""' in s.view.found
            hang()
            s.main.win.close()
        return steps()

    def opened(held):
        def steps():
            yield s.there
            assert 'held: "%s"' % held in s.view.found, s.view.found[:900]
            s.main.win.close()
        return steps()

    def loop():
        s.view.answers[""] = s.gi.HANGS

    def asks():
        s.view.asks("alert", s.app.tag + "about:srcdoc\nAgain?")
        s.gi.dialogs.clear()
    for hang in (loop, lambda: s.view.hangs(), asks):
        s.open(closed(hang))
        assert s.code == 0
        s.open(opened("stuck"))
        s.open(opened(""))
        assert not os.path.exists(waits), "once"
    # One of Chimera's own questions is no reason, and neither is what somebody wrote into that file.
    s.open(closed(lambda: (s.view.asks("alert", s.app.mark + "Saved."), s.gi.dialogs.clear())))
    assert not os.path.exists(waits)
    with open(waits, "w") as f:
        f.write('"; alert(1); "')
    s.open(opened(""))


@test
def a_second_window_whose_page_stops_asks_first(s):
    def steps():
        yield s.there
        v = s.view
        page, picture, made = v.opens(s.chimera.page + "preview/abc/"), v.opens(s.chimera.page + "picture.png"), v.opens("about:blank")
        yield lambda: page.loaded and picture.loaded and made.loaded and all(w.shows for w in s.app.windows[1:3])
        of = {w.view: w for w in s.app.windows}
        for view in (page, picture, made):
            view.crash()
        # The picture is there again. The page from a chat may be why, so it waits.
        yield lambda: picture.ended == 2
        assert not of[picture].cover.seen() and page.loads == 1
        assert [x.get_text() for x in of[page].told_words] == ["This page stopped", "It may have used too much memory, or kept Chimera's window from answering."]
        assert of[page].cover.seen() and of[page].told.seen() and of[page].told_button.seen() and of[page].told_button._values["label"] == "Open It Again"
        assert of[made].told.seen() and not of[made].told_button.seen(), "nothing to load again"
        of[page].told_button.emit("clicked")
        yield lambda: page.ended == 2
        assert not of[page].cover.seen()
        # A picture that ends twice in a minute isn't loaded for ever.
        picture.crash()
        yield s.gi.waited(0.05)
        assert picture.loads == 2 and of[picture].told.seen()
        s.gi.press(of[picture].win, "<Control>r")
        yield lambda: picture.ended == 3
        assert not of[picture].cover.seen() and s.main.drawn and not s.app.crashes
        s.app.end("the test is over")
    s.open(steps())


# ---------- files ----------


@test
def downloads_go_to_the_downloads_folder(s):
    def steps():
        yield s.there
        s.view.go(s.chimera.page + "files/report")
        yield lambda: os.path.exists(os.path.join(s.downloads, "report.pdf"))
        yield lambda: s.main.note_box.seen()
        assert s.main.note_words.words == "Saved report.pdf" and s.main.note_button.seen() and s.main.note_button._values["label"] == "Show in Files"
        assert s.view.loaded == s.chimera.page, "the page stays"
        s.gi.downloads(s.view, "report.pdf", b"again")
        s.gi.downloads(s.view, "report.pdf", b"and again, while that one is on its way")
        assert sorted(s.app.downloads.values()) == [os.path.join(s.downloads, n) for n in ("report 2.pdf", "report 3.pdf")]
        yield lambda: s.main.note_words.words == "Saved report 3.pdf"
        with open(os.path.join(s.downloads, "report 2.pdf")) as f:
            assert f.read() == "again"
        s.gi.downloads(s.view, "report.pdf", b"4")
        yield lambda: s.main.note_words.words == "Saved report 4.pdf"
        s.main.note_button.emit("clicked")
        assert not s.main.note_box.seen()
        yield lambda: s.gi.bus_calls
        assert s.gi.bus_calls[0][3] == "ShowItems" and s.gi.bus_calls[0][4].value == (["file://" + os.path.join(s.downloads, "report 4.pdf").replace(" ", "%20")], "")
        # Something no window can show is saved, too.
        s.view.go(s.chimera.page + "odd.thing")
        yield lambda: s.main.note_words.words == "Saved odd.thing"
        yield lambda: not s.main.note_box.seen()  # gone after a moment
        # It couldn't be saved; and one that was called off says nothing.
        s.gi.Download_.fails = (401, "No space left on device")
        s.gi.downloads(s.view, "big.zip")
        yield lambda: s.main.note_box.seen()
        assert s.main.note_words.words == "big.zip couldn't be saved: No space left on device" and not s.main.note_button.seen()
        yield lambda: not s.main.note_box.seen()
        s.gi.Download_.fails = (400, "User cancelled the download")
        s.gi.downloads(s.view, "big.zip")
        yield lambda: not s.app.downloads
        assert not s.main.note_box.seen()
        # The last window closes while one is on its way: it still arrives.
        s.gi.Download_.fails = None
        s.gi.downloads(s.view, "late.txt")
        s.main.win.close()
    s.open(steps())
    assert os.path.exists(os.path.join(s.downloads, "late.txt")) and s.code == 0


@test
def the_folder_opens_when_it_cannot_be_shown(s):
    ran = []
    s.cw.subprocess = types.SimpleNamespace(DEVNULL=-3, Popen=lambda what, **how: ran.append(what))

    def steps():
        yield s.there
        s.gi.no_app.append("FileManager1")
        s.gi.downloads(s.view, "a.txt")
        yield lambda: s.main.note_button.seen()
        s.main.note_button.emit("clicked")
        yield lambda: ran
        assert ran == [["xdg-open", s.downloads]]
        s.main.win.close()
    s.open(steps())


@test
def a_folder_is_picked_with_the_desktops_dialog(s):
    top = os.path.join(s.folder, "site")
    for name in ("index.html", "img/a.png", "img/.DS_Store", ".git/config", "img/deep/b.png"):
        path = os.path.join(top, name)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        open(path, "w").close()
    os.symlink("/etc/hosts", os.path.join(top, "link"))
    os.makedirs(os.path.join(s.folder, "empty"))

    def steps():
        yield s.there
        assert s.main.scripts.names == ["chimera"]
        r = s.view.picks()
        assert not r.taken, "files are picked with WebKitGTK's own dialog"
        s.main.scripts.hears("folder")  # a page that isn't Chimera's says so
        assert not s.view.picks().taken
        s.main.scripts.hears(s.app.mark + "folder")
        r = s.view.picks()
        d = s.gi.dialogs[0]
        assert r.taken and d.action == s.gi.space("Gtk").FileChooserAction.SELECT_FOLDER and d.parent is s.main.win
        d.choose(top)
        yield lambda: r.files is not None
        assert r.files == [os.path.join(top, n) for n in ("index.html", "img/a.png", "img/deep/b.png")]
        told = next(w for w in s.view.ran if w.startswith("chimeraFolderPlaces("))
        assert json.loads("[%s]" % told[len("chimeraFolderPlaces("):-1]) == [s.app.mark, ["site/index.html", "site/img/a.png", "site/img/deep/b.png"]]
        assert not s.view.picks().taken, "said once, it holds once"
        s.main.scripts.hears(s.app.mark + "folder")
        r = s.view.picks()
        s.gi.dialogs[0].choose(None)
        assert r.cancelled and r.files is None
        s.main.scripts.hears(s.app.mark + "folder")
        r = s.view.picks()
        s.gi.dialogs[0].choose(os.path.join(s.folder, "empty"))
        yield lambda: r.cancelled
        assert s.main.note_words.words == "That folder has no files in it."
        s.main.win.close()
    s.open(steps())


@test
def dropped_files_and_folders_reach_the_page(s):
    """The page's process is in a sandbox that shows it no files: the window looks into a folder for it."""
    top, empty = os.path.join(s.folder, "a 50% site"), os.path.join(s.folder, "empty")
    os.makedirs(os.path.join(top, "img"))
    os.makedirs(empty)
    one, link = os.path.join(s.folder, "one.txt"), os.path.join(s.folder, "link.txt")
    for path in (os.path.join(top, "index.html"), os.path.join(top, "img", "a.png"), os.path.join(top, ".hidden"), one):
        open(path, "w").close()
    os.symlink(one, link)
    os.symlink(one, os.path.join(top, "link.txt"))

    def drag(paths):
        """Something comes over the page, from the desktop's file manager."""
        if s.gtk == "3":
            data = s.gi.space("Gtk").SelectionData()
            data._calls["get_uris"]  # (it's there)
            data.get_uris = lambda: ["file://" + p.replace("%", "%25").replace(" ", "%20") if p else "http://[no address" for p in paths or []]
            s.view.emit("drag-data-received", None, 5, 5, data, 0, 0)
        else:
            c = s.gi.of_class("DropControllerMotion")[-1]
            assert c in s.view.controllers
            c.drop = s.gi.space("Gdk").Drop()
            c.drop.paths = paths and [p or None for p in paths]
            c.emit("enter", 5.0, 5.0)

    def told():
        """What the page last heard of it: whether the window knows the files."""
        words = [w for w in s.view.ran if w.startswith("chimeraDragged(")]
        assert all(w.startswith("chimeraDragged(%s, " % json.dumps(s.app.mark)) for w in words)
        return bool(words) and words[-1].endswith(" true)")

    def drop(paths, want):
        """They're dropped on the message box: the page, which heard that the window knows them, asks for them."""
        drag(paths)
        yield told
        before = len(s.view.ran)
        s.main.scripts.hears(s.app.mark + "dropped")
        yield lambda: any("folder-attach" in w for w in s.view.ran[before:])
        s.main.scripts.hears(s.app.mark + "folder")  # the click it makes there
        r = s.view.picks()
        yield lambda: r.files is not None
        places = next(w for w in s.view.ran[before:] if w.startswith("chimeraFolderPlaces("))
        assert list(zip(r.files, json.loads("[%s]" % places[len("chimeraFolderPlaces("):-1])[1])) == want and not s.gi.dialogs, (r.files, places)

    def steps():
        yield s.there
        if s.gtk == "3":  # with GTK 4 there's always a sandbox
            assert ("return;" in s.main.scripts.scripts[0].words) and "if (!true) return;" in s.main.scripts.scripts[0].words
        inside = [(os.path.join(top, "index.html"), "a 50% site/index.html"), (os.path.join(top, "img", "a.png"), "a 50% site/img/a.png")]
        yield from drop([top + "/", one], inside + [(one, "one.txt")])
        yield from drop([one, link], [(one, "one.txt"), (link, "link.txt")])
        # The next folder is picked as ever, and a word that comes late or from another page does nothing.
        s.main.scripts.hears(s.app.mark + "dropped")
        s.main.scripts.hears("dropped")
        s.main.scripts.hears(s.app.mark + "folder")
        assert s.view.picks().taken and len(s.gi.dialogs) == 1
        s.gi.dialogs[0].choose(None)
        # What isn't on this disk, or has a name that's no text, the page takes as it can.
        for odd in ("", os.path.join(s.folder, "\udcff")):
            drag([one])
            yield told
            drag([top, odd])
            yield lambda: not told()
        if s.gtk == "4":  # some words, or nothing at all
            drag([one])
            yield told
            drag(None)
            yield lambda: not told()
        drag([empty])
        yield told
        s.main.scripts.hears(s.app.mark + "dropped")
        yield lambda: s.main.note_words.get_text() == "That folder has no files in it."
        s.main.win.close()
    s.open(steps())


# ---------- keys and the menu ----------


@test
def every_key_and_every_line_of_the_menu_does_something(s):
    def steps():
        yield s.there
        win, v = s.main.win, s.view
        for action in s.app.application.accels:
            assert action.split(".")[1] in win.actions, action
        for section in win.bar.find("MenuButton")[0]._values["menu-model"].items:
            for words, action in section.items:
                assert action.split(".")[1] in win.actions, words
        # The page's own keys are left to it.
        taken = {k for ks in s.app.application.accels.values() for k in ks}
        assert not taken & {"<Control>s", "<Control>k", "<Control>Return", "Escape", "<Control>c", "<Control>v", "<Control>x", "<Control>a", "<Control>z"}
        s.gi.press(win, "<Control>n")
        assert "setView('chat'); newChat();" in v.ran[-1]
        for key, view in (("<Control>1", "network"), ("<Control>3", "chat"), ("<Control>6", "settings"), ("<Control>comma", "settings")):
            s.gi.press(win, key)
            assert "setView('%s')" % view in v.ran[-1]
        s.gi.press(win, "F11")
        assert win in s.gi.state["fullscreen"]
        s.gi.press(win, "F11")
        assert win not in s.gi.state["fullscreen"]
        s.gi.choose(win, "Print…")
        assert s.gi.of_class("PrintOperation")[0].view is v and s.gi.of_class("PrintOperation")[0].on is win
        # Chimera itself works in the browser too, should the page be blank here.
        s.gi.choose(win, "Open in the Browser")
        s.gi.choose(win, "Chimera Guide")
        yield lambda: len(s.outside()) == 2
        assert s.outside() == [s.chimera.page, s.cw.GUIDE]
        # The menu is at the very end of the title bar, with the note before it.
        assert type(win.bar.ends[0]).__name__ == "MenuButton" and win.bar.ends[1] is s.main.note_box
        s.main.win.close()
    s.open(steps())


@test
def ctrl_and_the_wheel_zoom(s):
    def turn(by, ctrl=True, touchpad=False):
        """The wheel is turned by some notches (or two fingers move on a touchpad): whether the page doesn't hear it."""
        held = 4 if ctrl else 0
        if s.gtk == "3":
            way = s.gi.space("Gdk").ScrollDirection
            e = types.SimpleNamespace(state=held, direction=way.SMOOTH, delta_y=by) if touchpad else types.SimpleNamespace(
                state=held, direction=way.DOWN if by > 0 else way.UP, delta_y=0)
            return s.view.emit("scroll-event", e)
        c = next(c for c in s.view.controllers if type(c).__name__ == "EventControllerScroll")
        c.state, c.unit = held, 1 if touchpad else 0
        return c.emit("scroll", 0, by * 30 if touchpad else by)

    def steps():
        yield s.there
        level = s.view.get_zoom_level
        assert not turn(-1, ctrl=False) and level() == 1, "the page scrolls"
        assert turn(-1) is True and level() == 1.1
        assert turn(1) and turn(1) and level() == 0.9
        for _ in range(4):
            assert turn(-0.25, touchpad=True) is True
        assert level() == 1, "four small moves are one step"
        assert turn(0.5, touchpad=True) and level() == 1 and turn(-0.5, touchpad=True) and level() == 1, "back and forth is none"
        if s.gtk == "3":  # to the side
            assert s.view.emit("scroll-event", types.SimpleNamespace(state=4, direction=s.gi.space("Gdk").ScrollDirection.LEFT, delta_y=0)) is True and level() == 1
        assert turn(-1) and s.app.kept.all["zoom"] == 1.1, "it's remembered, as the other ways to zoom"
        s.main.win.close()
    s.open(steps())


@test
def words_are_found_in_the_page(s):
    def steps():
        yield s.there
        m, finds = s.main, s.view.finds
        s.gi.press(m.win, "<Control>g")
        assert finds.last is None, "nothing to look for yet"
        s.gi.press(m.win, "<Control>f")
        assert m.finder.seen() and s.gi.focus == [m.words] and m.words.picked == (0, -1)
        m.words.words = "chat"
        m.words.emit("search-changed")
        O = s.W().FindOptions
        assert finds.last == ("search", "chat", O.CASE_INSENSITIVE | O.WRAP_AROUND)
        yield lambda: True
        m.words.emit("activate")
        assert finds.last == ("next",)
        if s.gtk == "3":
            event = types.SimpleNamespace(keyval=65293, state=1)
            assert m.words.emit("key-press-event", event) is True
            event.state = 0
            assert not m.words.emit("key-press-event", event)
        else:
            assert m.words.controllers[0].emit("key-pressed", 65293, 36, 1) is True
            assert not m.words.controllers[0].emit("key-pressed", 65293, 36, 0)
        assert finds.last == ("before",)
        m.words.words = "nowhere"
        m.words.emit("search-changed")
        yield lambda: m.not_found.words == "Not found"
        m.words.emit("stop-search")
        assert not m.finder.seen() and finds.last == ("finish",) and m.not_found.words == "" and s.gi.focus == [s.view]
        # Found again from the start when it's opened again; and out of the way in a page's own full screen.
        s.gi.press(m.win, "<Control>f")
        m.words.words = "chat"
        m.words.emit("activate")
        assert finds.last[0] == "search"
        assert s.view.emit("enter-fullscreen") is False and not m.finder.seen()
        s.main.win.close()
    s.open(steps())


@test
def the_page_may_hold_the_mouse_and_nothing_else(s):
    def steps():
        yield s.there
        W = s.W()
        lock, other = W.PointerLockPermissionRequest(), W.PermissionRequest()
        assert s.view.emit("permission-request", lock) is True and lock.allowed is True
        assert s.view.emit("permission-request", other) is True and other.allowed is False
        # The page's menu has no way to another page in it.
        A, I = W.ContextMenuAction, W.ContextMenuItem
        menu = W.ContextMenu()
        for a in (A.GO_BACK, A.GO_FORWARD, A.STOP, A.RELOAD, None, A.COPY, None, A.PASTE):
            menu.append(I.new_separator() if a is None else I.new_from_stock_action(a))
        hit = [None] if s.gtk == "4" else [None, None]
        assert not s.view.emit("context-menu", menu, *hit)
        assert [i.action for i in menu.items] == [A.COPY, None, A.PASTE]
        bare = W.ContextMenu()
        bare.append(I.new_from_stock_action(A.RELOAD))
        assert s.view.emit("context-menu", bare, *hit) is True
        s.main.win.close()
    s.open(steps())


# ---------- the line to Chimera ----------


@test
def opening_chimera_again_brings_the_window_forward(s):
    def steps():
        yield s.there
        came = s.main.win.came
        s.chimera.says(type="show", id=3, token="gnome-shell/Chimera/1234-5-alex_TIME678")
        yield lambda: s.main.win.came > came
        assert s.main.win.token == "gnome-shell/Chimera/1234-5-alex_TIME678" and len(s.app.windows) == 1
        yield lambda: s.chimera.asked
        assert s.chimera.asked == [("/api/window/answer", {"id": 3, "path": ""}, "1")], "Chimera hears that it came forward"
        s.main.win.close()
    s.open(steps())


@test
def the_page_gets_a_folder_from_the_desktop(s):
    def steps():
        yield s.there
        s.chimera.says(type="pick", id=7, text="A folder for this chat's pages")
        yield lambda: s.gi.dialogs
        d = s.gi.dialogs[0]
        assert d.title == "A folder for this chat's pages" and d.parent is s.main.win
        s.chimera.says(type="pick", id=8, text="Another")
        yield lambda: s.chimera.asked
        assert s.chimera.asked == [("/api/window/answer", {"id": 8, "path": ""}, "1")], "one at a time"
        d.choose("/home/alex/site")
        yield lambda: len(s.chimera.asked) == 2
        assert s.chimera.asked[1][1] == {"id": 7, "path": "/home/alex/site"}
        s.chimera.says(type="pick", id=9, text="Again")
        yield lambda: s.gi.dialogs
        s.gi.dialogs[0].choose(None)
        yield lambda: len(s.chimera.asked) == 3
        assert s.chimera.asked[2][1] == {"id": 9, "path": ""}
        assert d.action == s.gi.space("Gtk").FileChooserAction.SELECT_FOLDER
        s.chimera.says(type="pick", id=10, text="A model's file", file=True)
        yield lambda: s.gi.dialogs
        assert s.gi.dialogs[0].action == s.gi.space("Gtk").FileChooserAction.OPEN, "a file, not a folder"
        s.gi.dialogs[0].choose("/home/alex/a model.gguf")
        yield lambda: len(s.chimera.asked) == 4
        assert s.chimera.asked[3][1] == {"id": 10, "path": "/home/alex/a model.gguf"}
        s.main.win.close()
    s.open(steps())


@test
def folders_open_on_the_windows_desktop(s):
    ran = []
    s.cw.subprocess = types.SimpleNamespace(DEVNULL=-3, Popen=lambda what, **how: ran.append(what))

    def steps():
        yield s.there
        s.chimera.says(type="open", id=4, path="/home/alex/Documents/Chimera/a site")
        yield lambda: s.chimera.asked
        assert ran == [["xdg-open", "/home/alex/Documents/Chimera/a site"]] and s.chimera.asked[0][1] == {"id": 4, "path": ""}
        s.main.win.close()
    s.open(steps())


@test
def a_window_ends_with_the_program_that_opened_it(s):
    """Someone starts Chimera in a terminal, and presses Ctrl-C there."""
    s.chimera.pid = os.getppid()

    def steps():
        yield s.there
        yield lambda: s.app.started_by_it
        s.chimera.says(type="quitting", why="signal")
        yield lambda: s.app.over
    s.open(steps())
    s.chimera.pid = 4711

    def service():
        yield s.there
        s.chimera.says(type="quitting", why="signal")
        yield lambda: not s.chimera.lines[-1]["queue"]
        time.sleep(0.05)
        yield lambda: True
        assert not s.app.over and not s.main.win.gone, "a service that's started again comes back"
        s.main.win.close()
    s.open(service())


@test
def quitting_chimera_closes_the_window(s):
    def steps():
        yield s.there
        s.view.answers["chimeraUnsaved"] = "something"
        s.view.opens(s.chimera.page + "picture")
        s.chimera.says(type="quitting", why="asked")
        yield lambda: s.app.over
        assert not s.gi.dialogs
    s.open(steps())
    assert s.code == 0 and "Chimera was quit" in s.log()


@test
def an_update_or_a_restart_leaves_the_window_open(s):
    def steps():
        yield s.there
        mark, old = s.app.mark, s.chimera
        s.chimera.says(type="quitting", why="update")
        yield lambda: not old.lines[-1]["queue"]
        s.running(ended="update")
        new = Chimera()  # on another port: its old one was taken
        new.pid, new.version = 4712, "1.4.0"
        old.stop()
        s.chimera = new
        s.running(pid=4712)
        yield lambda: new.lines and s.view.loaded == new.page and s.main.drawn
        assert not s.main.win.gone and s.app.port == new.port and not s.main.cover.seen()
        words = s.main.scripts.scripts[0].words
        assert len(s.main.scripts.scripts) == 2 and '"1.4.0"' in words and '"http://127.0.0.1:%d"' % new.port in words and mark in words
        assert s.app.is_ours(new.page) and not s.app.is_ours(old.page)
        # And one that ends without a word, and says afterwards that its person quit it.
        s.running(pid=4712, ended="asked")
        new.stop()
        yield lambda: s.app.over
    s.open(steps())
    assert s.code == 0


@test
def an_update_leaves_the_page_to_itself(s):
    """On the same port, as an update leaves it. The page loads itself again when nobody would miss anything in it
    (web/live.js); the window sees to it that what's loaded then knows its version."""
    def comes(version, built):
        s.chimera.version, s.chimera.built = version, built
        s.chimera.lines[-1]["over"] = True

    def steps():
        yield s.there
        m, v, c = s.main, s.view, s.chimera
        script = lambda: m.scripts.scripts[0].words
        assert '"1.3.0"' in script()
        # Chimera was only started again: the page finds it by itself.
        comes("1.3.0", "Dec 22, 9:38 PM")
        yield lambda: len(c.lines) == 2 and s.app.build
        yield s.gi.waited(0.05)
        assert v.loads == 1 and '"1.3.0"' in script()
        # A newer one: the same page is still there, and nothing is said of it here.
        comes("1.4.0", "Dec 24, 8:00 AM")
        yield lambda: '"1.4.0"' in script()
        yield s.gi.waited(1)
        assert v.loads == 1 and s.app.version == "1.4.0" and not m.note_box.seen() and not m.cover.seen() and not s.gi.dialogs
        # Loaded again, by hand here: it's the new one's.
        s.gi.press(m.win, "<Control>r")
        yield lambda: v.ended == 2
        assert '"1.4.0"' in v.found and v.loads == 2
        m.win.close()
    s.open(steps())
    assert s.code == 0


# ---------- when the graphics don't work ----------


@test
def a_page_that_stops_is_loaded_again(s):
    ran = []

    def steps():
        yield s.there
        s.gi.speed = 1e-3
        s.app.kept.set(zoom=1.1)
        s.view.crash()
        assert s.main.cover.seen()
        yield lambda: s.main.drawn and not s.main.cover.seen()
        assert s.view.loads == 2 and 'held: "ended"' in s.view.found, "pages in chats wait for a click then"
        for _ in range(2):
            s.cw.os.execv = lambda program, how: ran.append((program, how, s.app.kept.all["careful"]))
            s.view.crash()
            yield lambda: s.main.drawn or ran
        s.app.end("the test is over")
    real, dup = os.execv, os.dup2
    s.cw.os.dup2 = lambda a, b: ran.append((a, b))
    try:
        s.open(steps())
    finally:
        os.execv, os.dup2 = real, dup
    assert ran[0] == (1, 1), "whoever opened the window still hears it"
    program, how, careful = ran[1]
    assert careful == 1 and program == sys.executable and how[1:3] == ["-I", PROGRAM] and how[-2:] == ["--careful", "1"] and "--port" in how
    assert s.cw.Waits(os.path.join(s.data, "window-waits")).take() == "ended", "pages in chats wait for a click in that one, too"


@test
def a_page_that_fills_the_memory_does_not_cost_the_graphics_card(s):
    """Ends of the page's process make the window careful only when nothing but Chimera's own page was there."""
    s.cw.os.execv = lambda *rest: ran.append(rest)
    ran = []

    def steps():
        yield s.there
        v, dialogs = s.view, s.gi.dialogs

        def ends(why, chat, second=False):
            """Four in a row, each with a chat's page there or not, up to the words for the person."""
            def four():
                for i in range(4):
                    if chat:
                        v.go(s.chimera.page + "preview/abc/", main=False)
                        yield lambda: s.main.others
                    v.crash(why)
                    yield lambda: s.main.drawn or dialogs
                    assert bool(dialogs) == (i == 3), i
            yield from four()
            assert dialogs[0].says() == ("Chimera's page keeps stopping", "It was opened again three times in a minute and stopped each time. Chimera itself goes on with its work. Something very big in the chat that's open may be the reason.")
            dialogs[0].press("Try Again")
            yield lambda: s.main.drawn
            assert 'held: "ended"' in v.found and not ran and not s.app.crashes
        yield from ends("CRASHED", True)
        yield from ends("EXCEEDED_MEMORY_LIMIT", False)
        # A page in a window of its own shares the process.
        second = v.opens(s.chimera.page + "preview/abc/")
        yield lambda: second.loaded
        yield from ends("CRASHED", False)
        s.app.end("the test is over")
    s.open(steps())
    assert "careful" not in s.app.kept.all and s.app.level == 0


@test
def it_ends_with_the_browser_when_nothing_helps(s):
    def steps():
        yield s.there
        assert s.view._values["settings"]._values["hardware-acceleration-policy"] == s.W().HardwareAccelerationPolicy.NEVER
        if s.gtk == "3":
            assert s.view._values["web-context"].sandbox is True, "the graphics are given up, the pages' sandbox isn't"
        for button in ("Try Again", "Open in the Browser"):
            for _ in range(3):
                s.view.crash()
                yield lambda: s.main.drawn or s.gi.dialogs
            head, rest = s.gi.dialogs[0].says()
            assert head == "Chimera's page keeps stopping in this window" and "browser" in rest
            s.gi.dialogs[0].press(button)
            if button == "Try Again":
                yield lambda: s.main.drawn
        yield lambda: s.outside()
        assert s.outside() == [s.chimera.page]
    s.open(steps(), careful=2)
    assert os.environ["WEBKIT_DISABLE_DMABUF_RENDERER"] == "1" and s.code == 0


@test
def being_careful_is_remembered_until_webkit_changes(s):
    def careful(level):
        def steps():
            yield lambda: {"type": "up"} in s.said
            assert s.app.level == level and s.said[0] == {"type": "starting", "careful": level}
            s.main.win.close()
        return steps()
    s.open(careful(1), careful=1)
    s.open(careful(1))
    s.gi.special["webkit"] = 54
    s.open(careful(0))
    s.open(careful(0))


# ---------- the start ----------


def start(s, *args, has="3 4.1 4 6.0", env={}, **how):
    """Runs the program as Chimera does, with the stand-in in the packages' place."""
    e = {k: v for k, v in os.environ.items() if k not in ("XDG_ACTIVATION_TOKEN", "DESKTOP_STARTUP_ID")}
    e.update(PYTHONPATH=os.path.join(HERE, "standin"), PYTHONDONTWRITEBYTECODE="1", STANDIN_GI=has, STANDIN_SPEED="0.05", **env)
    return subprocess.Popen([sys.executable, PROGRAM, *args], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=e, text=True, **how)


def where(s):
    return "--port", str(s.chimera.port), "--data", s.data, "--version", "1.3.0"


@test
def check_says_which_package_is_missing(s):
    def check(has):
        p = start(s, "--check", has=has)
        out, err = p.communicate(timeout=20)
        assert p.returncode == 0 and not err, err
        return json.loads(out)
    # (Without bubblewrap, as here, WebKitGTK 6.0 can't show a page and 4.1 can.)
    boxed = os.path.exists("/usr/bin/bwrap")
    assert check("3 4.1") == {"ok": True, "webkit": "4.1", "gtk": "3.0", "sandbox": boxed}
    assert check("3 4.1 4") == check("3 4.1"), "GTK 4 alone is no use, and doesn't stand in the way"
    for has in ("", "3", "4", "3 4"):
        assert check(has) == {"ok": False, "needs": ["gir1.2-webkit-6.0"]}, has
    assert check("3 4.1 4 6.0")["webkit"] == ("6.0" if boxed else "4.1")
    bare = subprocess.run([sys.executable, "-I", PROGRAM, "--check"], capture_output=True, text=True, timeout=20)
    if json.loads(bare.stdout)["ok"] is False:
        assert "gir1.2-webkit-6.0" in json.loads(bare.stdout)["needs"]


@test
def the_better_set_is_picked(s):
    s.cw.sandbox_works = lambda: True
    assert s.cw.choose() == (("WebKit", "6.0", "4.0"), True, [])
    s.gi.required.clear()
    s.cw.sandbox_works = lambda: False
    assert s.cw.choose() == (("WebKit2", "4.1", "3.0"), False, [])
    s.gi.required.clear()
    s.gi.INSTALLED["WebKit2"] = []
    assert s.cw.choose() == (None, False, ["gir1.2-webkit-6.0"])


@test
def the_program_says_how_it_goes(s):
    s.running()
    s.chimera.shown = True
    first = start(s, *where(s))
    assert json.loads(first.stdout.readline()) == {"type": "starting", "careful": 0}
    assert json.loads(first.stdout.readline()) == {"type": "up"}
    # A second one finds the first, and has Chimera bring it forward, with the click's own token.
    second = start(s, *where(s), env={"XDG_ACTIVATION_TOKEN": "a-token"})
    assert second.communicate(timeout=20)[0].split("\n")[:-1] == ['{"type": "other"}'] and second.returncode == 0
    assert s.chimera.asked[-1] == ("/api/show", {"token": "a-token"}, "1")
    # The one that opened it goes away: the window stays, until it's told to end.
    first.stdout.close()
    time.sleep(0.2)
    assert first.poll() is None
    first.send_signal(signal.SIGTERM)
    assert first.wait(timeout=10) == 0
    first.stderr.close()
    assert "closing (signal 15)" in s.log()


@test
def a_window_that_does_not_answer_is_not_waited_for(s):
    held = os.open(os.path.join(s.data, "window", "window.lock"), os.O_RDWR | os.O_CREAT)
    import fcntl
    fcntl.flock(held, fcntl.LOCK_EX)
    s.running()
    p = start(s, *where(s))
    out, _ = p.communicate(timeout=30)
    assert p.returncode == 4 and json.loads(out) == {"type": "cannot", "why": "another window has it open and doesn't answer"}
    assert len(s.chimera.asked) == 12
    # One that's just closing makes room.
    p = start(s, *where(s))
    time.sleep(0.6)
    os.close(held)
    assert json.loads(p.stdout.readline())["type"] == "starting" and json.loads(p.stdout.readline())["type"] == "up"
    p.send_signal(signal.SIGTERM)
    p.communicate(timeout=10)
    assert p.returncode == 0


@test
def it_says_why_it_cannot_run(s):
    p = start(s, *where(s), has="3")
    assert json.loads(p.communicate(timeout=20)[0]) == {"type": "cannot", "why": "missing gir1.2-webkit-6.0", "needs": ["gir1.2-webkit-6.0"]} and p.returncode == 3
    # Nobody's at this computer: no display.
    code = "import sys, gi; gi.displays.clear(); sys.argv = sys.argv[1:]; import runpy; runpy.run_path(sys.argv[0], run_name='__main__')"
    e = dict(os.environ, PYTHONPATH=os.path.join(HERE, "standin"), PYTHONDONTWRITEBYTECODE="1")
    p = subprocess.run([sys.executable, "-c", code, PROGRAM, *where(s)], capture_output=True, text=True, env=e, timeout=20)
    assert json.loads(p.stdout) == {"type": "cannot", "why": "there's no display"} and p.returncode == 3
    # A WebKitGTK from before the window's calls.
    code = "import sys, gi; w = gi.API['WebKit2-4.1']['WebView']; w['do'] = w['do'].replace('evaluate_javascript', 'run_javascript'); sys.argv = sys.argv[1:]; " \
        "import runpy; runpy.run_path(sys.argv[0], run_name='__main__')"
    p = subprocess.run([sys.executable, "-c", code, PROGRAM, *where(s)], capture_output=True, text=True, env=e, timeout=20)
    assert json.loads(p.stdout) == {"type": "cannot", "why": "WebKitGTK 2.52.3 is too old"} and p.returncode == 3, (p.stdout, p.stderr)
    # A fault in the program itself is in its log, and the one that opened it hears that it ended.
    code = "import sys, gi; gi.WebViewDoes.do_load_uri = None; gi.WebViewDoes.do_set_background_color = lambda *a: 1 / 0; sys.argv = sys.argv[1:]; import runpy; runpy.run_path(sys.argv[0], run_name='__main__')"
    p = subprocess.run([sys.executable, "-c", code, PROGRAM, *where(s)], capture_output=True, text=True, env=e, timeout=20)
    assert p.returncode == 5 and "ZeroDivisionError" in s.log(), (p.returncode, p.stderr)


# ---------- the small parts ----------


@test
def words_and_names_are_cut_right(s):
    cw = s.cw
    for words, want in (("Delete it? It's gone then.", ("Delete it?", "It's gone then.")), ("One line", ("One line", "")),
                        ("First\nsecond. third", ("First", "second. third")), ("x" * 200 + ". y", ("x" * 200 + ". y", "")), ("", ("", ""))):
        assert cw.split(words) == want, words
    assert cw.brief("a") == "a" and cw.brief("a" * 9, 5) == "aaaaa …"
    d = s.folder
    for name, want in (("a/b.txt", "a-b.txt"), ("../../etc/passwd", "-..-etc-passwd"), ("", "download"), ("..", "download"), (".bashrc", "bashrc"),
                       ("-rf", "-rf"), ("a\nb\x00c.txt", "abc.txt"), ("no ext", "no ext"), ("é" * 300 + ".html", "é" * 90 + ".html")):
        assert cw.free_name(name, d) == os.path.join(d, want), (name, cw.free_name(name, d))
    os.symlink("/nowhere", os.path.join(d, "dead.txt"))
    assert cw.free_name("dead.txt", d) == os.path.join(d, "dead 2.txt"), "a link that leads nowhere is taken as well"
    many = os.path.join(d, "many")
    os.makedirs(many)
    for i in range(30):
        open(os.path.join(many, "%02d" % i), "w").close()
    assert len(cw.files_in(many, 10)) == 10 and cw.files_in(many)[0] == (os.path.join(many, "00"), "many/00")
    log = cw.Log(os.path.join(d, "w.log"))
    with open(log.path, "w") as f:
        f.write("x" * ((1 << 20) + 1))
    log.note("new")
    assert os.path.getsize(log.path) < 100 and os.path.exists(log.path + ".1")
    errors = os.open(os.path.join(d, "errors.log"), os.O_WRONLY | os.O_CREAT | os.O_APPEND)
    os.write(errors, b"a complaint\n")
    threading.Thread(target=cw.keep_short, args=(errors, 100, 0.01), daemon=True).start()
    time.sleep(0.1)
    assert os.fstat(errors).st_size == 12, "a short one stays"
    os.write(errors, b"a complaint\n" * 20)
    for _ in range(200):
        if os.fstat(errors).st_size == 0:
            break
        time.sleep(0.01)
    os.write(errors, b"the next\n")
    with open(os.path.join(d, "errors.log")) as f:
        assert f.read() == "the next\n"


@test
def the_script_in_the_page_does_its_part(s):
    """PAGE_SCRIPT and FRAME_SCRIPT run in Node, with what they touch of a page made up."""
    node = shutil.which("node") or next((p for p in ("/usr/local/bin/node", "/opt/homebrew/bin/node", "/usr/bin/node") if os.path.exists(p)), None)
    if node is None:
        print("(no Node here: the page's script wasn't run)")
        return
    words = s.cw.PAGE_SCRIPT
    for name, value in (("__ORIGIN__", "http://127.0.0.1:7470"), ("__MARK__", "secret:"), ("__VERSION__", "1.3.0"), ("__HELD__", "stuck")):
        words = words.replace(name, json.dumps(value))
    words = json.dumps({"page": words, "frame": s.cw.FRAME_SCRIPT.replace("__TAG__", json.dumps("tag@"))})
    subprocess.run([node, os.path.join(HERE, "page_script_test.js")], input=words, text=True, check=True, timeout=20)


@test
def the_tryout_for_a_real_desktop_goes_through(s):
    """on_ubuntu.py from its first line to its last, both sets of packages one after the other: that what it does
    to the window and says of it is right, before someone runs it at their computer."""
    program, python = os.path.join(s.folder, "chimera-window.py"), os.path.join(s.folder, "python3")
    with open(PROGRAM) as f, open(program, "w") as out:
        out.write(f.read().replace("def sandbox_works():\n", "def sandbox_works():\n    return True\n"))  # 6.0 shows no page without one
    with open(python, "w") as f:
        f.write("#!/bin/sh\nshift\nexec '%s' \"$@\"\n" % sys.executable)  # without -I, which keeps the stand-ins out
    os.chmod(python, 0o755)
    e = dict(os.environ, CHIMERA_TRY_PYTHON=python, PYTHONPATH=os.path.join(HERE, "standin"), PYTHONDONTWRITEBYTECODE="1", STANDIN_PAGE="tryout_page", STANDIN_SPEED="0.05", CHIMERA_TRY_PACE="0.1",
             XDG_DATA_HOME=s.folder, TMPDIR=s.folder, WAYLAND_DISPLAY="wayland-0")
    p = subprocess.run([sys.executable, os.path.join(HERE, "on_ubuntu.py"), "--window", program], stdin=subprocess.DEVNULL, capture_output=True, text=True, env=e, timeout=85)
    rows = [line for line in p.stdout.split("\n") if line[:4] in ("ok  ", "NO  ", "?   ")]
    wrong = [r for r in rows if r.startswith("NO") and "videos and sounds" not in r]
    assert not wrong and len(rows) > 55 and "GTK 3:" in p.stdout and "GTK 4:" in p.stdout, "\n".join(wrong) + "\n---\n" + p.stdout + p.stderr
    assert "MP4 doesn't, MP3 plays, WAV plays (sudo apt install gstreamer1.0-libav)" in p.stdout and p.returncode == 1, "what doesn't work is said"
    assert "What only a person can see" in p.stdout and not os.path.exists(s.downloads)


# ---------- running them ----------


def one(name, gtk):
    sys.path.insert(0, os.path.join(HERE, "standin"))
    s = Set(gtk)
    ok = False
    try:
        TESTS[name](s)
        ok = True
    except BaseException:
        traceback.print_exc()
        if os.path.exists(os.path.join(s.data, "window.log")):
            print("--- window.log\n" + s.log(), file=sys.stderr)
    shutil.rmtree(s.folder, ignore_errors=True)
    sys.stdout.flush()
    sys.stderr.flush()
    os._exit(0 if ok else 1)


def main():
    if sys.argv[1:2] == ["--one"]:
        one(*sys.argv[2:4])
    words = sys.argv[1:]
    todo = [(n, g) for n in TESTS for g in SETS if not words or any(w in n for w in words)]
    # The ones that start the program themselves have both sets at once.
    todo = [(n, g) for n, g in todo if g == "3" or re.search(r"\bs\.open\(", SOURCE.split("def %s(" % n)[1].split("\n@test")[0])]

    def run(what):
        began = time.monotonic()
        e = dict(os.environ, PYTHONDONTWRITEBYTECODE="1")
        p = subprocess.run([sys.executable, os.path.abspath(__file__), "--one", *what], stdin=subprocess.DEVNULL, capture_output=True, text=True, env=e, timeout=90)
        return what, p.returncode, p.stdout + p.stderr, time.monotonic() - began

    bad = 0
    with concurrent.futures.ThreadPoolExecutor(max(2, min(8, (os.cpu_count() or 2) // 2))) as pool:
        for (name, gtk), code, words, took in pool.map(run, todo):
            bad += code != 0
            print("%s %s (GTK %s, %.1f s)%s" % ("ok  " if code == 0 else "FAIL", name.replace("_", " "), gtk, took, "\n" + words if words.strip() else ""))
    print("%d of %d passed" % (len(todo) - bad, len(todo)))
    return 1 if bad else 0


with open(os.path.abspath(__file__)) as f:
    SOURCE = f.read()

if __name__ == "__main__":
    sys.exit(main())
