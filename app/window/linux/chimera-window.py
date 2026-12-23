#!/usr/bin/python3 -I
"""Chimera's window on Linux: a small GTK program that shows the page Chimera's own program serves, in a
window of its own (WebKitGTK), with storage of its own.

Everything Chimera does is in that program and its page. What's here is what a page can't be: the window,
its keys and its menu, dialogs, downloads, second windows, and coming forward when Chimera is opened
again. window/mac is the same for a Mac, with one difference: here Chimera's program runs by itself (as a
systemd service, or as the program someone started), so a window comes and goes and Chimera goes on.

linux_window.go writes this file into Chimera's data folder and starts it. It needs nothing but Ubuntu's
own packages, one of two sets: GTK 4 with WebKitGTK 6.0 (gir1.2-webkit-6.0), or GTK 3 with WebKitGTK 4.1
(gir1.2-webkit2-4.1, which Ubuntu 26.04's desktop comes with).

    chimera-window.py --check                       says whether it can run here, as JSON
    chimera-window.py --port 7470 --data <folder>   opens the window

To the program that started it, it says how it's going, a line of JSON at a time: "starting", "up" (the
page has been on the screen for a moment), "other" (another window on this folder came forward instead) or
"cannot" (why). Its log is window.log in the data folder."""

import argparse
import fcntl
import http.client
import json
import os
import secrets
import signal
import subprocess
import sys
import threading
import time
import traceback
import warnings
from urllib.parse import urlsplit

NAME = "chimera"  # what the desktop knows it by: chimera.desktop, and the window's app id or class
HOST = "127.0.0.1"
GRAPHITE = "#1b1e21"  # the page's background (app.css's --graphite) and its header's, for the window around
HEADER = "#1d2024"  # it: no white flash, and a title bar that belongs to the page
SILVER = "#dadde0"  # its text
GUIDE = "https://github.com/wo1fs-1fx/chimera/blob/main/docs/guide.md"
OUTSIDE = ("http", "https", "mailto", "tel")  # what may be handed to the browser and the mail program

# The packages it can run with, the first ones first: WebKitGTK's name and version, and GTK's.
SETS = (("WebKit", "6.0", "4.0"), ("WebKit2", "4.1", "3.0"))

# How careful it is, from one try to the next. Some graphics drivers can't do what WebKitGTK asks of them,
# and the window (or the page in it) then ends as soon as it draws.
PLAIN, NO_SHARING, NO_CARD = range(3)

READY_AFTER = 2500  # ms on the screen before it counts as up
ONE_OUT = 1  # s: a click opens one window or one address, as in a browser
NOTE_FOR = 8000  # ms a line in the title bar stays
ZOOMS = (0.5, 0.67, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3)

UNSAVED = """(() => { try {
  if (typeof chimeraUnsaved === "function") return chimeraUnsaved();
  if (typeof edit3d !== "undefined" && edit3d && edit3d.dirty) return "your changes to a 3D model";
  if (typeof codeDrafts !== "undefined" && codeDrafts.size > 0) return "code you changed by hand";
} catch (e) {} return ""; })()"""

# What runs in Chimera's own page before its scripts do. A page in a chat never has it: that one is in a
# frame, or in a window of its own, with an origin of its own.
PAGE_SCRIPT = """(() => {
  if (window !== window.top || window.origin !== __ORIGIN__ || location.pathname !== "/") return;
  const mark = __MARK__;
  // The page asks this rather than guess from what the web view can do (app.js's inApp); held is why pages in chats
  // wait for a click this time, if they do (held.js).
  window.chimeraApp = Object.freeze({ kind: "linux", version: __VERSION__, held: __HELD__ });
  // Its questions carry a mark no other page knows, so another page's words are never taken for Chimera's.
  for (const kind of ["alert", "confirm", "prompt"]) {
    const ask = window[kind].bind(window);
    window[kind] = (words = "", ...rest) => ask(mark + words, ...rest);
  }
  // The logo's clips for Safari have see-through parts, which come out black here: the page draws its flat
  // logo instead, as it does wherever they can't play.
  const can = HTMLMediaElement.prototype.canPlayType;
  HTMLMediaElement.prototype.canPlayType = function (type) { return /hvc1|hev1/i.test(type) ? "" : can.call(this, type); };
  // WebKitGTK's file dialog picks files, never a folder: the window is told when a folder is meant, and
  // hands over the files in it, whose places in the folder are put on them here.
  const tell = (word) => window.webkit.messageHandlers.chimera.postMessage(mark + word);
  let places = null, kept = null;
  addEventListener("click", (e) => {
    const t = e.target;
    if (t instanceof HTMLInputElement && t.type === "file" && t.hasAttribute("webkitdirectory")) tell("folder");
  }, true);
  addEventListener("change", (e) => {
    const t = e.target;
    if (!places || !(t instanceof HTMLInputElement) || t.type !== "file" || t.files.length !== places.length) return;
    kept = [...t.files];
    kept.forEach((f, i) => Object.defineProperty(f, "webkitRelativePath", { value: places[i] }));
    places = null;
  }, true);
  Object.defineProperty(window, "chimeraFolderPlaces", { value: (key, list) => { if (key === mark) places = list; } });
  if (!__BOXED__) return;
  // This page's process is in a sandbox that shows it nothing of the person's files: it can't look into a folder
  // that's dropped on it. The window can, and says when it knows what's being dragged (chimeraDragged): what's
  // dropped on the message box then comes from it, as the files of a picked folder do. Anything else is taken as
  // it is, without a look behind it (webkitGetAsEntry), which could only fail.
  DataTransferItem.prototype.webkitGetAsEntry = () => null;
  let known = false;
  Object.defineProperty(window, "chimeraDragged", { value: (key, yes) => { if (key === mark) known = yes; } });
  addEventListener("drop", (e) => {
    const d = e.dataTransfer;
    if (!known || !d || ![...d.types].includes("Files") || !(e.target instanceof Element && e.target.closest("#composer"))) return;
    known = false;
    kept = d;
    for (const what of ["files", "items"]) Object.defineProperty(d, what, { value: [] });
    tell("dropped");
  }, true);
})();"""

# What runs in the pages in it: a chat's page, a 3D model's preview. Their questions say which page asks, so that one can
# be stopped: WebKitGTK doesn't tell.
FRAME_SCRIPT = """(() => {
  if (window === window.top) return;
  for (const kind of ["alert", "confirm", "prompt"]) {
    const ask = window[kind].bind(window);
    window[kind] = (...given) => ask(__TAG__ + location.href + "\\n" + (given.length ? given[0] : ""), ...given.slice(1));
  }
})();"""

STYLE = """
window.chimera { background-color: %(graphite)s; }
.chimera-cover { background-color: %(graphite)s; color: %(silver)s; }
.chimera-cover label.chimera-head { font-size: 130%%; font-weight: bold; }
headerbar.chimera-bar { background: %(header)s; border: none; box-shadow: none; min-height: 34px; padding: 0 6px; }
headerbar.chimera-bar, headerbar.chimera-bar button, box.chimera-find, box.chimera-find button { color: %(silver)s; }
headerbar.chimera-bar label.chimera-note { font-size: 90%%; opacity: 0.8; }
box.chimera-find { background: %(header)s; padding: 4px 12px 6px 12px; }
box.chimera-find label { font-size: 90%%; opacity: 0.8; }
""" % {"graphite": GRAPHITE, "header": HEADER, "silver": SILVER}


# ---------- what it can run with ----------


def choose():
    """The set of packages the window runs with here, and whether its pages get a sandbox of their own: None,
    with the packages that are missing, when there's no set."""
    try:
        import gi
    except ImportError:
        return None, False, ["python3-gi", "gir1.2-webkit-6.0"]
    boxed = None
    for kit, version, gtk in SETS:
        try:
            gi.require_version(kit, version)
        except ValueError:
            continue
        if boxed is None:
            boxed = sandbox_works()
        if version == "6.0" and not boxed:
            continue  # it shows no page without one
        try:
            gi.require_version("Gtk", gtk)
            gi.require_version("Gdk", gtk)
        except ValueError:
            continue
        return (kit, version, gtk), boxed, []
    return None, False, ["gir1.2-webkit-6.0"]


def sandbox_works():
    """Whether WebKitGTK can put its pages in a sandbox here (it makes one with bubblewrap)."""
    bwrap = "/usr/bin/bwrap"
    if not os.path.exists(bwrap) or not os.path.exists("/usr/bin/xdg-dbus-proxy"):
        return False
    try:
        quiet = subprocess.DEVNULL
        done = subprocess.run([bwrap, "--unshare-user", "--unshare-pid", "--ro-bind", "/", "/", "--proc", "/proc",
                               "--dev", "/dev", "/usr/bin/true"], stdin=quiet, stdout=quiet, stderr=quiet, timeout=5)
        return done.returncode == 0
    except (OSError, subprocess.SubprocessError):
        return False


def check():
    """What --check prints."""
    kit, boxed, needs = choose()
    if kit is None:
        return {"ok": False, "needs": needs}
    return {"ok": True, "webkit": kit[1], "gtk": kit[2], "sandbox": boxed}


# ---------- small things ----------


class Log:
    """window.log in the data folder: when the window started, what Chimera told it, why something failed.
    Only ever a few lines a day."""

    def __init__(self, path):
        self.path = path

    def note(self, words):
        try:
            if os.path.getsize(self.path) > 1 << 20:
                os.replace(self.path, self.path + ".1")
        except OSError:
            pass
        try:
            with open(self.path, "a", encoding="utf-8", errors="replace") as f:
                f.write(time.strftime("%Y/%m/%d %H:%M:%S ") + words + "\n")
        except OSError:
            pass


class Kept:
    """What the window remembers for next time, window.json: its size, the page's zoom, how careful to be."""

    def __init__(self, path):
        self.path = path
        try:
            with open(path, encoding="utf-8") as f:
                self.all = json.load(f)
        except (OSError, ValueError):
            self.all = {}
        if not isinstance(self.all, dict):
            self.all = {}

    def number(self, key, least, most, otherwise):
        n = self.all.get(key)
        fits = isinstance(n, (int, float)) and not isinstance(n, bool) and least <= n <= most
        return n if fits else otherwise

    def set(self, **new):
        if all(self.all.get(k) == v for k, v in new.items()):
            return
        self.all.update(new)
        try:
            with open(self.path + ".new", "w", encoding="utf-8") as f:
                json.dump(self.all, f, indent=2)
            os.replace(self.path + ".new", self.path)
        except OSError:
            pass


def running(data):
    """The Chimera on this data folder, from the running.json it keeps: its port and pid, and why it ended."""
    try:
        with open(os.path.join(data, "running.json"), encoding="utf-8") as f:
            r = json.load(f)
        return r if isinstance(r, dict) else {}
    except (OSError, ValueError):
        return {}


def ask_chimera(port, path, body=None, timeout=5):
    """Asks the running Chimera something, as its page does: its answer, or None."""
    c = http.client.HTTPConnection(HOST, port, timeout=timeout)
    try:
        c.request("POST", path, json.dumps(body or {}), {"X-Chimera": "1", "Content-Type": "application/json"})
        r = c.getresponse()
        words = r.read(1 << 20)
        return json.loads(words) if r.status == 200 else None
    except (OSError, http.client.HTTPException, ValueError):
        return None
    finally:
        c.close()


def click_token():
    """The desktop's word that this start is someone's click: a window may come forward with it."""
    return os.environ.get("XDG_ACTIVATION_TOKEN") or os.environ.get("DESKTOP_STARTUP_ID") or ""


def split(words):
    """The first sentence or line of some words, and the rest: a dialog says the first in bold."""
    cut = words.find("\n")
    for end in ("? ", ". ", "! ", ": "):
        at = words.find(end)
        if at > 0 and (cut < 0 or at + len(end) < cut):
            cut = at + len(end)
    if cut < 0 or cut > 160:
        return words, ""
    return words[:cut].strip(), words[cut:].strip()


def brief(words, most=1500, lines=24):
    """Words that fit in a dialog on any screen."""
    words = words.strip()
    short = "\n".join(words[:most].split("\n")[:lines])
    return short if short == words else short.rstrip() + " …"


def free_name(name, folder, taken=()):
    """Where a download goes: a name that isn't taken there ("report.pdf", then "report 2.pdf"), nor by one
    that's on its way, and that can't lead anywhere else."""
    name = "".join("-" if c == "/" else c for c in name if c >= " " and c != "\x7f").strip(". ") or "download"
    stem, ext = os.path.splitext(name)
    if len(ext.encode("utf-8", "replace")) > 40:
        stem, ext = name, ""
    while len(stem.encode("utf-8", "replace")) > 180:
        stem = stem[:-1]
    path = os.path.join(folder, stem + ext)
    n = 2
    while os.path.lexists(path) or path in taken:
        path = os.path.join(folder, "%s %d%s" % (stem, n, ext))
        n += 1
    return path


def in_words(path):
    """Whether a path is text, as WebKitGTK wants them: a name on this disk may be any bytes."""
    try:
        path.encode("utf-8")
        return True
    except UnicodeEncodeError:
        return False


def files_in(folder, most=2001):
    """The files in a folder and in the folders in it, each with its place ("site/img/a.png"): no hidden
    ones, no links."""
    top = os.path.basename(folder.rstrip("/")) or "folder"
    out = []
    for where, folders, names in os.walk(folder):
        folders[:] = sorted(d for d in folders if not d.startswith("."))
        for n in sorted(names):
            path = os.path.join(where, n)
            if n.startswith(".") or not in_words(path) or os.path.islink(path) or not os.path.isfile(path):
                continue
            out.append((path, os.path.join(top, os.path.relpath(path, folder))))
            if len(out) >= most:
                return out
    return out


class Waits:
    """That a page didn't answer is remembered until the next start, in a file: opened on the same chat, it would be kept
    busy again at once."""

    def __init__(self, path):
        self.path = path

    def mark(self, why):
        try:
            if why:
                with open(self.path, "w") as f:
                    f.write(why + "\n")
            else:
                os.remove(self.path)
        except OSError:
            pass

    def take(self):
        """Why pages in chats wait for a click this time ("" when they don't), once."""
        try:
            with open(self.path) as f:
                why = f.read(20).strip()
        except (OSError, ValueError):
            return ""
        self.mark("")
        return why if why in ("stuck", "ended", "stopped") else ""


def in_background(work, *args):
    threading.Thread(target=work, args=args, daemon=True).start()


# ---------- GTK 3 and 4, WebKitGTK 4.1 and 6.0 ----------


class Kit:
    """GTK and WebKitGTK as they are here: every place where the two sets of packages differ is in this
    class."""

    def __init__(self, chosen):
        name, self.version, gtk = chosen
        self.four = gtk == "4.0"
        from gi.repository import GLib
        # Before GTK starts. It's what ties the window to chimera.desktop, and so to Chimera's icon.
        GLib.set_prgname(NAME)
        GLib.set_application_name("Chimera")
        from gi.repository import Gdk, Gio, Gtk, Pango
        if name == "WebKit":
            from gi.repository import WebKit
        else:
            from gi.repository import WebKit2 as WebKit
            Gdk.set_program_class(NAME)
        self.GLib, self.Gdk, self.Gio, self.Gtk, self.Pango, self.WebKit = GLib, Gdk, Gio, Gtk, Pango, WebKit
        self.whole = "%d.%d.%d" % (WebKit.get_major_version(), WebKit.get_minor_version(), WebKit.get_micro_version())
        self.native = None  # a file dialog that's open: nothing else holds on to it

    def display(self):
        return self.Gdk.Display.get_default()

    def fit(self, size):
        """A window's size, no bigger than the biggest screen here: the one it was last on may be gone."""
        d = self.display()
        if self.four:
            screens = d.get_monitors()
            screens = [screens.get_item(i) for i in range(screens.get_n_items())]
        else:
            screens = [d.get_monitor(i) for i in range(d.get_n_monitors())]
        most = max((s.get_geometry() for s in screens if s is not None), key=lambda g: g.width * g.height, default=None)
        return size if most is None else (min(size[0], most.width), min(size[1], most.height))

    def dress(self):
        """Dark, as Chimera is, with its colours around the page."""
        Gtk = self.Gtk
        Gtk.Settings.get_default().set_property("gtk-application-prefer-dark-theme", True)
        Gtk.Window.set_default_icon_name(NAME)
        css = Gtk.CssProvider()
        if hasattr(css, "load_from_string"):
            css.load_from_string(STYLE)
        else:
            css.load_from_data(STYLE.encode())
        if self.four:
            Gtk.StyleContext.add_provider_for_display(self.display(), css, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
        else:
            Gtk.StyleContext.add_provider_for_screen(self.Gdk.Screen.get_default(), css, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)

    # The parts of a window.

    def put(self, parent, child):
        """Makes child what's in parent: a window, a button, an overlay."""
        if self.four:
            parent.set_child(child)
        else:
            parent.add(child)

    def into(self, box, child, grow=False):
        """Adds child at the end of a box; one that grows takes the room that's left."""
        if self.four:
            across = box.get_orientation() == self.Gtk.Orientation.HORIZONTAL
            child.set_hexpand(grow or not across)
            child.set_vexpand(grow and not across)
            box.append(child)
        else:
            box.pack_start(child, grow, grow, 0)

    def box(self, across=False, space=0):
        way = self.Gtk.Orientation.HORIZONTAL if across else self.Gtk.Orientation.VERTICAL
        return self.Gtk.Box.new(way, space)

    def style(self, widget, name):
        if self.four:
            widget.add_css_class(name)
        else:
            widget.get_style_context().add_class(name)

    def built(self, widget):
        """GTK 3 shows nothing that isn't asked for; GTK 4 shows everything."""
        if not self.four:
            widget.show_all()

    def icon(self, name, tip, do):
        Gtk = self.Gtk
        b = Gtk.Button.new_from_icon_name(name) if self.four else Gtk.Button.new_from_icon_name(name, Gtk.IconSize.BUTTON)
        b.set_tooltip_text(tip)
        self.style(b, "flat")
        b.connect("clicked", lambda *rest: do())
        return b

    def menu_button(self, menu, tip):
        b = self.Gtk.MenuButton()
        if self.four:
            b.set_icon_name("open-menu-symbolic")
        else:
            b.add(self.Gtk.Image.new_from_icon_name("open-menu-symbolic", self.Gtk.IconSize.BUTTON))
        b.set_menu_model(menu)
        b.set_tooltip_text(tip)
        self.style(b, "flat")
        return b

    def bar(self, titled):
        """The title bar: the window's buttons, and its title if it has one to show."""
        bar = self.Gtk.HeaderBar()
        self.style(bar, "chimera-bar")
        if self.four:
            bar.set_show_title_buttons(True)
            if not titled:
                bar.set_title_widget(self.box())
        else:
            bar.set_show_close_button(True)
            if not titled:
                bar.set_custom_title(self.box())
        return bar

    def name(self, win, bar, words):
        win.set_title(words)
        if not self.four:
            bar.set_title(words)

    def keys(self, widget, press):
        """press(key, shift) hears the keys pressed in a widget before it does, and takes the ones it returns
        True for."""
        SHIFT = self.Gdk.ModifierType.SHIFT_MASK
        if self.four:
            c = self.Gtk.EventControllerKey.new()
            c.set_propagation_phase(self.Gtk.PropagationPhase.CAPTURE)
            c.connect("key-pressed", lambda c, key, code, state: press(key, bool(state & SHIFT)))
            widget.add_controller(c)
        else:
            widget.connect("key-press-event", lambda w, e: press(e.keyval, bool(e.state & SHIFT)))

    def on_wheel(self, view, turned):
        """turned(notches) hears the wheel over a page while Ctrl is held, and the page doesn't: below 0 is up."""
        CTRL = self.Gdk.ModifierType.CONTROL_MASK
        if self.four:
            def scrolled(c, across, down):
                if c.get_current_event_state() & CTRL:
                    turned(down if c.get_unit() == self.Gdk.ScrollUnit.WHEEL else down / 30)  # a touchpad says points
                    return True
                return False

            c = self.Gtk.EventControllerScroll.new(self.Gtk.EventControllerScrollFlags.VERTICAL)
            c.set_propagation_phase(self.Gtk.PropagationPhase.CAPTURE)
            c.connect("scroll", scrolled)
            view.add_controller(c)
        else:
            way = self.Gdk.ScrollDirection

            def scrolled(view, e):
                if e.state & CTRL:
                    turned(e.delta_y if e.direction == way.SMOOTH else {way.UP: -1, way.DOWN: 1}.get(e.direction, 0))
                    return True
                return False

            view.connect("scroll-event", scrolled)

    # A window's state.

    def on_close(self, win, asked):
        """asked() hears that the window should close, and closes it itself."""
        def stop(*rest):
            asked()
            return True
        win.connect("close-request" if self.four else "delete-event", stop)

    def is_full(self, win):
        if self.four:
            return win.is_fullscreen()
        inside = win.get_window()
        return inside is not None and bool(inside.get_state() & self.Gdk.WindowState.FULLSCREEN)

    def on_size(self, win, keep):
        """keep(width, height) hears the window's own size: not a maximized one's, or full screen's."""
        def said(*rest):
            if self.four:
                keep(*win.get_default_size())
            elif not win.is_maximized() and not self.is_full(win):
                keep(*win.get_size())
            return False
        if self.four:
            win.connect("notify::default-width", said)
            win.connect("notify::default-height", said)
        else:
            win.connect("configure-event", said)

    # Dialogs.

    def ask(self, parent, head, rest, buttons, then, typed=None, further=""):
        """Asks something on a window. then(which, words) gets the button that was pressed, by its place in
        buttons (Esc is the last), and what was typed when typed is what a field starts with. further is one more
        button, before the others, whose place comes after theirs."""
        Gtk = self.Gtk
        d = Gtk.MessageDialog(transient_for=parent, modal=True, destroy_with_parent=True,
                              message_type=Gtk.MessageType.OTHER, buttons=Gtk.ButtonsType.NONE,
                              text=head, secondary_text=rest or None)
        if further:
            d.add_button(further, len(buttons))
        for i in reversed(range(len(buttons))):  # the one that goes on is at the end, as everywhere on this desktop
            d.add_button(buttons[i], i)
        field = None
        if typed is not None:
            field = Gtk.Entry()
            field.set_text(typed)
            field.set_activates_default(True)
            area = d.get_message_area()
            if self.four:
                area.append(field)
            else:
                area.pack_start(field, False, False, 0)
                field.show()
        d.set_default_response(0)
        answered = []

        def answer(dialog, which):
            if answered:
                return
            answered.append(which)
            words = field.get_text() if field is not None else ""
            dialog.destroy()
            then(which if 0 <= which < len(buttons) + bool(further) else len(buttons) - 1, words)

        d.connect("response", answer)
        d.present()
        if field is not None:
            field.grab_focus()
        return d

    def folder(self, parent, words, then, file=False):
        """The desktop's own dialog for a folder, or for a file: then(path), "" when it's cancelled."""
        Gtk = self.Gtk
        action = Gtk.FileChooserAction.OPEN if file else Gtk.FileChooserAction.SELECT_FOLDER
        d = Gtk.FileChooserNative.new(words, parent, action, "Choose", "Cancel")
        d.set_modal(True)

        def answer(dialog, which):
            f = dialog.get_file() if which == Gtk.ResponseType.ACCEPT else None
            self.native = None
            dialog.destroy()
            then((f.get_path() or "") if f is not None else "")

        d.connect("response", answer)
        self.native = d
        d.show()

    def on_dragged(self, view, hear):
        """hear(paths) gets the files and folders that are dragged over a page, before they're dropped on it: "" for
        what isn't on this disk."""
        if self.four:
            def entered(c, x, y):
                hear([])
                drop = c.get_drop()
                if drop is not None:
                    drop.read_value_async(self.Gdk.FileList, self.GLib.PRIORITY_DEFAULT, None, read)

            def read(drop, result, *rest):
                try:
                    hear([f.get_path() or "" for f in drop.read_value_finish(result).get_files()])
                except self.GLib.Error:
                    pass  # something else is dragged

            c = self.Gtk.DropControllerMotion()
            c.connect("enter", entered)
            view.add_controller(c)
        else:
            def received(view, context, x, y, data, *rest):
                paths = [self.Gio.File.new_for_uri(u).get_path() or "" for u in data.get_uris() or []]
                if paths:
                    hear(paths)
            view.connect("drag-data-received", received)

    # WebKitGTK.

    def start_web(self, data, boxed, level, inspect, version, on_download):
        """What every page here shares: storage in the data folder, a sandbox, the settings."""
        WebKit = self.WebKit
        self.boxed = self.four or boxed  # (also when the page keeps stopping: a page in a chat may be why)
        keep, cache = os.path.join(data, "window", "web"), os.path.join(data, "window", "cache")
        self.session = None
        if self.four:
            self.context = WebKit.WebContext()
            self.session = WebKit.NetworkSession.new(keep, cache)
            self.session.connect("download-started", on_download)
        else:
            store = WebKit.WebsiteDataManager(base_data_directory=keep, base_cache_directory=cache)
            self.context = WebKit.WebContext.new_with_website_data_manager(store)
            self.context.set_sandbox_enabled(self.boxed)
            self.context.connect("download-started", on_download)
        # What's kept beside what Chimera serves: the libraries that games and pages load from the web, not a browser's
        # gigabyte.
        self.context.set_cache_model(WebKit.CacheModel.DOCUMENT_BROWSER)
        spell = [n for n in self.GLib.get_language_names() if len(n) == 5 and n[2] == "_"]
        if spell:
            self.context.set_spell_checking_languages(spell)
            self.context.set_spell_checking_enabled(True)
        s = WebKit.Settings()
        s.set_user_agent_with_application_details("Chimera", version)
        s.set_enable_developer_extras(inspect)
        if level >= NO_CARD:
            s.set_hardware_acceleration_policy(WebKit.HardwareAccelerationPolicy.NEVER)
        self.settings = s

    def web_view(self, scripts, beside=None):
        """A web view: Chimera's own page's, or one for a window that page opens (beside it)."""
        about = {"settings": self.settings, "user_content_manager": scripts}
        if beside is not None:
            about["related_view"] = beside
        elif self.four:
            about.update(web_context=self.context, network_session=self.session)
        else:
            about["web_context"] = self.context
        v = self.WebKit.WebView(**about)
        behind = self.Gdk.RGBA()
        behind.parse(GRAPHITE)
        v.set_background_color(behind)
        return v

    def script(self, words, everywhere=False):
        """A script of the window's own in a page, or in the pages in it as well."""
        F, W = self.WebKit.UserContentInjectedFrames, self.WebKit
        return W.UserScript.new(words, F.ALL_FRAMES if everywhere else F.TOP_FRAME, W.UserScriptInjectionTime.START, None, None)

    def words(self, text, name=""):
        """A few words in the middle of the window, on as many lines as they need."""
        label = self.Gtk.Label.new(text)
        label.set_max_width_chars(56)
        label.set_justify(self.Gtk.Justification.CENTER)
        if self.four:
            label.set_wrap(True)
        else:
            label.set_line_wrap(True)
        if name:
            self.style(label, name)
        return label

    def on_word(self, scripts, hear):
        """hear(words) gets what the page says through window.webkit.messageHandlers.chimera."""
        def said(manager, value, *rest):
            value = value if self.four else value.get_js_value()
            hear(value.to_string() if value.is_string() else "")
        scripts.connect("script-message-received::chimera", said)
        if self.four:
            scripts.register_script_message_handler("chimera", None)
        else:
            scripts.register_script_message_handler("chimera")

    def download_to(self, download, path):
        download.set_destination(path if self.four else self.GLib.filename_to_uri(path, None))


# ---------- a window with a page in it ----------


class PageWindow:
    """A window with a page in it. By itself it's one that Chimera's page opened beside its own: a picture, a
    chat's page. MainWindow is Chimera's."""

    size, least = (1100, 760), (320, 240)
    titled = True

    def __init__(self, app, view, scripts):
        self.app, self.kit, self.view, self.scripts = app, app.kit, view, scripts
        self.clicked = ("", 0)  # the last link that was clicked and when: a page may go somewhere by itself, too
        self.gone = False
        self.asking = False
        self.question = None  # what the page asks: from which page in a chat ("" is Chimera's own), and the dialog
        self.insists = ("", 0, 0)  # the page that asked last, how often in a row, and when
        self.stopped = set()  # pages the person stopped
        self.shows = ""  # Chimera's own address that's in it
        self.ended = -60  # when its page's process last ended
        self.wanted = False  # it ends because the person asked for the page again
        self.printing = None
        self.away = None
        self.notches = 0
        kit, Gtk = self.kit, self.kit.Gtk

        self.win = Gtk.ApplicationWindow(application=app.application)
        kit.style(self.win, "chimera")
        self.win.set_default_size(*kit.fit(self.size))
        self.bar = kit.bar(self.titled)
        kit.name(self.win, self.bar, "Chimera")
        self.win.set_titlebar(self.bar)
        self.build_menu()
        self.build_note()

        whole = kit.box()
        whole.set_size_request(*self.least)
        kit.into(whole, self.build_find())
        over = Gtk.Overlay()
        kit.put(over, view)
        self.cover = kit.box()
        kit.style(self.cover, "chimera-cover")
        self.wait = Gtk.Spinner()
        self.wait.set_halign(Gtk.Align.CENTER)
        self.wait.set_valign(Gtk.Align.CENTER)
        kit.into(self.cover, self.wait, True)
        self.told = kit.box(False, 12)  # a few words in the page's place, and a button
        self.told.set_halign(Gtk.Align.CENTER)
        self.told.set_valign(Gtk.Align.CENTER)
        self.told_words = (kit.words("", "chimera-head"), kit.words(""))
        self.told_button = Gtk.Button.new_with_label("")
        self.told_button.set_halign(Gtk.Align.CENTER)
        self.told_button.connect("clicked", lambda *rest: self.open_again())
        for part in (*self.told_words, self.told_button):
            kit.into(self.told, part)
        kit.into(self.cover, self.told, True)
        over.add_overlay(self.cover)
        kit.into(whole, over, True)
        kit.put(self.win, whole)
        kit.built(whole)
        kit.built(self.bar)
        for hidden in (self.finder, self.note_box, self.cover, self.told):
            hidden.set_visible(False)

        for name, do in self.actions():
            a = kit.Gio.SimpleAction.new(name, None)
            a.connect("activate", lambda a, p, do=do: do())
            self.win.add_action(a)
        kit.on_close(self.win, self.close)
        kit.on_wheel(view, self.wheel)

        view.connect("decide-policy", self.decide)
        view.connect("create", self.create)
        view.connect("close", lambda *rest: self.page_closes())
        view.connect("script-dialog", self.dialog)
        view.connect("run-file-chooser", self.pick_files)
        view.connect("permission-request", self.permit)
        view.connect("context-menu", self.context_menu)
        view.connect("load-changed", self.load_changed)
        view.connect("load-failed", self.load_failed)
        view.connect("web-process-terminated", self.crashed)
        view.connect("enter-fullscreen", self.page_full)
        view.connect("notify::title", lambda *rest: self.name_it())

    def actions(self):
        return (("find", self.find), ("find-next", self.look), ("find-before", lambda: self.look(back=True)),
                ("print", self.print_page), ("reload", self.reload), ("full", self.full), ("close", self.close),
                ("zoom-in", lambda: self.zoom(1)), ("zoom-out", lambda: self.zoom(-1)), ("zoom-none", lambda: self.zoom(0)))

    def present(self):
        if not self.gone:
            self.win.present()

    def name_it(self):
        words = self.view.get_title() or (self.view.get_uri() or "").rstrip("/").rsplit("/", 1)[-1]
        self.kit.name(self.win, self.bar, words[:200] or "Chimera")

    # Where the page may go.

    def may_show(self, uri):
        return not uri or self.app.is_ours(uri) or uri.startswith(("about:", "blob:"))

    def decide(self, view, decision, kind):
        W = self.kit.WebKit
        kinds = W.PolicyDecisionType
        if kind == kinds.RESPONSE:
            return self.decide_answer(decision)
        action = decision.get_navigation_action()
        uri = action.get_request().get_uri() or ""
        clicked = action.is_user_gesture()
        if kind == kinds.NEW_WINDOW_ACTION:
            if self.may_show(uri):
                return False  # create makes the window
            decision.ignore()
            if clicked:
                self.app.let_out(uri)
            return True
        # In the page, or in a page in the page: which of the two isn't said until the answer comes.
        if self.may_show(uri) or uri.split(":", 1)[0].lower() in ("http", "https", "data"):
            if clicked and action.get_navigation_type() == W.NavigationType.LINK_CLICKED:
                self.clicked = (uri, time.monotonic())
            return False
        decision.ignore()
        if clicked:
            self.app.let_out(uri)
        return True

    def decide_answer(self, decision):
        whole = decision.is_main_frame_main_resource()
        uri = decision.get_request().get_uri() or ""
        if whole and not self.may_show(uri):
            decision.ignore()  # this window never leaves Chimera
            self.follow_outside()
            return True
        if whole and not decision.is_mime_type_supported():
            decision.download()
            return True
        return False  # an attachment is downloaded, everything else shown

    def follow_outside(self):
        """The window doesn't go where its page wanted to: a link that was clicked opens in the browser."""
        link, at = self.clicked
        self.clicked = ("", 0)
        if link and not self.may_show(link) and time.monotonic() - at < 30:
            self.app.outside(link)

    def create(self, view, action):
        """The page opens a window; one for somewhere else is the browser's. (Most of those went there from decide:
        "Open Link in New Window" in WebKitGTK's own menu comes straight here.)"""
        uri = action.get_request().get_uri() or ""
        if self.may_show(uri):
            return self.app.open_beside(view) if self.app.one_out() else None
        self.app.let_out(uri)
        return None

    def permit(self, view, request):
        """What a page may ask for: to hold the mouse in a game, and nothing else."""
        if isinstance(request, self.kit.WebKit.PointerLockPermissionRequest):
            request.allow()
        else:
            request.deny()
        return True

    def context_menu(self, view, menu, *rest):
        """WebKitGTK's own menu, without the ways to other pages and its Reload, which asks nothing first."""
        A = self.kit.WebKit.ContextMenuAction
        for item in menu.get_items():
            if item.get_stock_action() in (A.GO_BACK, A.GO_FORWARD, A.STOP, A.RELOAD):
                menu.remove(item)
        while menu.get_n_items() and menu.first().is_separator():
            menu.remove(menu.first())
        return menu.get_n_items() == 0  # True: there's nothing to show

    # Loading.

    def load_changed(self, view, event):
        E = self.kit.WebKit.LoadEvent
        if event == E.STARTED:
            self.failed = False
        elif event == E.COMMITTED and not self.may_show(view.get_uri() or ""):
            view.stop_loading()
            self.strayed()
        elif event == E.FINISHED and not self.failed:
            self.loaded()

    failed = False

    def load_failed(self, view, event, uri, error):
        self.failed = True
        if error.code in (102, 302):
            pass  # stopped by the rules above or for a download, or another load came in its place
        elif self.may_show(uri):
            self.not_loaded(error.message)
        else:
            self.follow_outside()  # nothing answers there: the page is still here
        return True  # and none of WebKit's own error pages

    def loaded(self):
        uri = self.view.get_uri() or ""
        self.shows = uri if self.app.is_ours(uri) else ""

    def not_loaded(self, why):
        pass

    def strayed(self):
        self.leave()

    def page_closes(self):
        self.leave()

    def crashed(self, view, reason):
        """Its page's process ended, often with that of Chimera's page, which it can share. A picture is shown again. A
        page from a chat may be what ended it, so that one asks first, and so does anything that ends twice in a
        minute."""
        if self.gone:
            return
        self.app.log.note("a page's process ended (%s)" % reason)
        self.drop_question()
        now = time.monotonic()
        again, asked = now - self.ended < 60, self.wanted
        self.ended, self.wanted = now, False
        if self.shows and (asked or not again and not urlsplit(self.shows).path.startswith("/preview/")):
            self.view.load_uri(self.shows)
        else:
            self.tell("This page stopped", "It may have used too much memory, or kept Chimera's window from answering.", "Open It Again" if self.shows else "")

    def tell(self, head, rest, button):
        """A few words in the page's place."""
        for label, words in zip(self.told_words, (head, rest)):
            label.set_text(words)
        self.told_button.set_label(button)
        self.told_button.set_visible(bool(button))
        self.told.set_visible(True)
        self.wait.set_visible(False)
        self.cover.set_visible(True)

    def open_again(self):
        self.told.set_visible(False)
        self.wait.set_visible(True)
        self.cover.set_visible(False)
        self.view.load_uri(self.shows)

    def run(self, script, then=None):
        """Runs something in the page; then(words) gets what it gives back, "" when it can't."""
        GLib = self.kit.GLib

        def done(view, result, *rest):
            words = ""
            try:
                value = view.evaluate_javascript_finish(result)
                words = value.to_string() if value is not None and value.is_string() else ""
            except GLib.Error:
                pass
            if then is not None:
                then(words)

        self.view.evaluate_javascript(script, -1, None, None, None, done)

    def in_time(self, script, then, ms=2000):
        """Runs something in the page; then(words) gets None when it doesn't answer for that long."""
        answered = []

        def answer(words):
            if not answered:
                answered.append(words)
                then(words)

        self.run(script, answer)
        Later(self.kit, ms, lambda: answer(None))

    # What's asked.

    def whose(self, words):
        """Which page some words come from that aren't Chimera's, and the words themselves."""
        return self.view.get_uri() or "a page", words

    def dialog(self, view, dialog):
        """The page's alert, confirm and prompt, as this desktop's own dialogs. A page in a chat is said to be
        one, so that its words aren't taken for Chimera's. One that asks again and again would hold Chimera for good:
        from its second question in a row on it can be stopped."""
        T = self.kit.WebKit.ScriptDialogType
        kind = dialog.get_dialog_type()
        if kind == T.BEFORE_UNLOAD_CONFIRM:
            dialog.confirm_set_confirmed(True)  # asked already (unsaved), in words that say what's lost
            return True
        words, page = dialog.get_message() or "", ""
        if words.startswith(self.app.mark):
            head, rest = split(brief(words[len(self.app.mark):], 4000, 40))
        else:
            page, words = self.whose(words)
            head, rest = "A page in this chat says:", brief(words)
        kept = dialog.ref()  # the page waits until it's closed, long after this returns
        buttons = ["OK"] if kind == T.ALERT else ["OK", "Cancel"]

        def answer(which, typed):
            if kind == T.CONFIRM:
                kept.confirm_set_confirmed(which == 0)
            elif kind == T.PROMPT and which == 0:
                kept.prompt_set_text(typed)
            kept.close()

        if page in self.stopped:  # it asks on in a loop: it gets its answers, not too fast, and nobody sees the questions
            Later(self.kit, 200, lambda: answer(len(buttons), ""))
            return True
        before, times, last = self.insists
        times = times + 1 if page == before and time.monotonic() - last < 30 else 1

        def pressed(which, typed):
            self.question = None
            self.insists = (page, times, time.monotonic())
            if which == len(buttons):
                self.stop(page)
            answer(which, typed)

        typed = (dialog.prompt_get_default_text() or "") if kind == T.PROMPT else None
        self.question = (page, self.kit.ask(self.win, head, rest, buttons, pressed, typed, "Stop This Page" if page and times > 1 else ""))
        return True

    def drop_question(self):
        """The page a question came from is gone: it's answered as if it had been cancelled."""
        if self.question is not None:
            self.question[1].response(self.kit.Gtk.ResponseType.DELETE_EVENT)

    def stop(self, page):
        self.app.log.note("a page in a chat was stopped by the person")
        self.stopped.add(page)
        self.leave()

    def pick_files(self, view, request):
        return False  # WebKitGTK shows the desktop's dialog itself

    def unsaved(self, then):
        then("")

    def close(self):
        """Closes the window, unless something in the page would be lost and the person would rather not."""
        self.ask_first("Close the window?", "Close", self.leave)

    def ask_first(self, question, yes, go):
        if self.asking:
            return
        self.asking = True

        def answer(lost):
            if self.gone:
                return
            if lost is None:
                self.hangs = True
            if not lost:
                self.asking = False
                return go()

            def answered(which, typed):
                self.asking = False
                if which == 0:
                    go()

            self.present()
            whole = lost[:1].isupper() and lost.endswith(".")  # a sentence already
            self.kit.ask(self.win, question, lost if whole else "You'd lose %s." % lost, [yes, "Cancel"], answered)

        self.unsaved(answer)

    hangs = False  # the page didn't answer when it was asked something

    def leave(self):
        if not self.gone:
            self.gone = True
            self.let_go()

    def let_go(self):
        if self in self.app.windows:
            self.win.destroy()
            self.app.closed(self)

    # Zoom, find, print, reload, full screen.

    def zoom(self, step):
        now = self.view.get_zoom_level()
        level = 1
        if step > 0:
            level = next((z for z in ZOOMS if z > now + 0.01), ZOOMS[-1])
        elif step < 0:
            level = next((z for z in reversed(ZOOMS) if z < now - 0.01), ZOOMS[0])
        self.view.set_zoom_level(level)
        return level

    def wheel(self, notches):
        """Ctrl and the wheel: a step for each notch, or for as many small moves as make one."""
        self.notches += notches
        if abs(self.notches) >= 1:
            self.zoom(-1 if self.notches > 0 else 1)
            self.notches = 0

    def build_find(self):
        """A line under the title bar that finds words in the page."""
        kit, Gtk = self.kit, self.kit.Gtk
        self.finder = kit.box(True, 6)
        kit.style(self.finder, "chimera-find")
        self.not_found = Gtk.Label.new("")
        self.not_found.set_xalign(1)
        self.words = Gtk.SearchEntry()
        self.words.set_placeholder_text("Find in this page")
        self.words.set_size_request(260, -1)
        done = Gtk.Button.new_with_label("Done")
        done.connect("clicked", lambda *rest: self.find_no_more())
        kit.into(self.finder, self.not_found, True)
        kit.into(self.finder, self.words)
        kit.into(self.finder, kit.icon("go-up-symbolic", "The one before", lambda: self.look(back=True)))
        kit.into(self.finder, kit.icon("go-down-symbolic", "The next one", self.look))
        kit.into(self.finder, done)
        self.words.connect("search-changed", lambda *rest: self.look())
        self.words.connect("activate", lambda *rest: self.look())
        self.words.connect("next-match", lambda *rest: self.look())
        self.words.connect("previous-match", lambda *rest: self.look(back=True))
        self.words.connect("stop-search", lambda *rest: self.find_no_more())
        kit.keys(self.words, self.find_key)
        self.looked = ""  # what the page was last searched for
        self.search = self.view.get_find_controller()
        self.search.connect("found-text", lambda *rest: self.not_found.set_text(""))
        self.search.connect("failed-to-find-text", lambda *rest: self.not_found.set_text("Not found"))
        return self.finder

    def find_key(self, key, shift):
        if shift and key in (self.kit.Gdk.KEY_Return, self.kit.Gdk.KEY_KP_Enter):
            self.look(back=True)
            return True
        return False

    def find(self):
        self.finder.set_visible(True)
        self.words.grab_focus()
        self.words.select_region(0, -1)

    def find_no_more(self):
        self.finder.set_visible(False)
        self.look()
        self.view.grab_focus()

    def look(self, back=False):
        words = self.words.get_text() if self.finder.get_visible() else ""
        if not words:
            self.not_found.set_text("")
            if self.looked:
                self.search.search_finish()
            self.looked = ""
            return
        O = self.kit.WebKit.FindOptions
        how = O.CASE_INSENSITIVE | O.WRAP_AROUND
        if words != self.looked:
            self.looked = words
            self.search.search(words, int(how | O.BACKWARDS if back else how), 1000)
        elif back:
            self.search.search_previous()
        else:
            self.search.search_next()

    def print_page(self):
        self.printing = self.kit.WebKit.PrintOperation.new(self.view)
        self.printing.run_dialog(self.win)

    def reload(self):
        self.ask_first("Reload the page?", "Reload", self.reload_now)

    def reload_now(self):
        """Loads the page again; one that doesn't answer is ended first."""
        def answered(words):
            if self.gone:
                return
            if words is None:
                self.wanted = True
                self.view.terminate_web_process()
            else:
                self.view.reload()

        if self.told.get_visible():
            return self.open_again() if self.shows else None
        self.in_time("'yes'", answered)

    def full(self):
        if self.kit.is_full(self.win):
            self.win.unfullscreen()
        else:
            self.win.fullscreen()

    def page_full(self, *rest):
        self.finder.set_visible(False)  # a page's own full screen has the whole screen
        return False

    # The title bar: a menu in Chimera's own window, and a few words for a moment.

    def build_menu(self):
        pass

    def build_note(self):
        kit, Gtk = self.kit, self.kit.Gtk
        self.note_box = kit.box(True, 8)
        self.note_words = Gtk.Label.new("")
        kit.style(self.note_words, "chimera-note")
        self.note_words.set_ellipsize(kit.Pango.EllipsizeMode.MIDDLE)
        self.note_words.set_max_width_chars(56)
        self.note_button = Gtk.Button.new_with_label("")
        kit.style(self.note_button, "flat")
        self.note_button.connect("clicked", lambda *rest: self.note_pressed())
        self.note_do = None
        kit.into(self.note_box, self.note_words)
        kit.into(self.note_box, self.note_button)
        self.bar.pack_end(self.note_box)

    def say(self, words, button="", do=None, tip=""):
        """Says something at the end of the title bar for a moment, with a button when there's something to do."""
        self.note_words.set_text(words)
        self.note_words.set_tooltip_text(tip or words)
        self.note_do = do
        self.note_button.set_label(button)
        self.note_button.set_visible(do is not None)
        self.note_box.set_visible(True)
        if self.away is not None:
            self.away.off()
        self.away = Later(self.kit, NOTE_FOR, lambda: self.gone or self.note_box.set_visible(False))

    def note_pressed(self):
        self.note_box.set_visible(False)
        do, self.note_do = self.note_do, None
        if do is not None:
            do()


class Later:
    """Something to do in a moment, that can still be called off."""

    def __init__(self, kit, ms, do):
        self.do = do
        kit.GLib.timeout_add(ms, self.now)

    def now(self):
        do, self.do = self.do, None
        if do is not None:
            do()
        return False

    def off(self):
        self.do = None


# ---------- Chimera's own window ----------

MENU = (
    (("New Chat", "win.new-chat"), ("Settings", "win.view-6")),
    (("Find…", "win.find"), ("Print…", "win.print")),
    (("Zoom In", "win.zoom-in"), ("Zoom Out", "win.zoom-out"), ("Actual Size", "win.zoom-none")),
    (("Reload", "win.reload"), ("Full Screen", "win.full"), ("Open in the Browser", "win.browser")),  # (for a page a driver leaves blank)
    (("Chimera Guide", "win.guide"), ("Show Chimera's Log", "win.log")),
)

VIEWS = ("network", "models", "chat", "library", "activity", "settings")

# (Ctrl+S, Ctrl+K, Ctrl+Enter and Esc aren't here: the page has its own uses for them.)
KEYS = {
    "win.new-chat": ("<Control>n",),
    "win.find": ("<Control>f",),
    "win.find-next": ("<Control>g",),
    "win.find-before": ("<Control><Shift>g",),
    "win.print": ("<Control>p",),
    "win.reload": ("<Control>r", "F5"),
    "win.zoom-in": ("<Control>plus", "<Control>equal", "<Control>KP_Add"),
    "win.zoom-out": ("<Control>minus", "<Control>KP_Subtract"),
    "win.zoom-none": ("<Control>0", "<Control>KP_0"),
    "win.full": ("F11",),
    "win.close": ("<Control>w", "<Control>q"),
    "win.view-1": ("<Control>1",),
    "win.view-2": ("<Control>2",),
    "win.view-3": ("<Control>3",),
    "win.view-4": ("<Control>4",),
    "win.view-5": ("<Control>5",),
    "win.view-6": ("<Control>comma", "<Control>6"),
}


class MainWindow(PageWindow):
    """Chimera's window: its page, under a title bar in its header's colour."""

    size, least = (1340, 900), (380, 420)
    titled = False

    def __init__(self, app):
        kit = app.kit
        self.drawn = False
        self.tries = 0
        self.address = ""
        self.held = ""  # why pages in chats wait for a click in the page that's loaded
        self.began = 0  # how often it was loaded from here
        self.others = False  # a page in a chat, or the like, has run beside Chimera's since
        self.ending = ""  # why the page's process was just ended from here
        self.overdue = -60  # when nobody had said that it ended
        self.silent = False  # the page doesn't answer
        self.asked = None  # "Chimera's window isn't answering"
        self.folder_at = -10  # when the page last asked for a folder
        self.dragged = []  # the files and folders that are dragged over the page
        self.handed = ([], 0)  # files that were dropped, for the page to ask for, and since when
        kept = app.kept
        self.size = (int(kept.number("width", 380, 16000, 1340)), int(kept.number("height", 420, 16000, 900)))
        scripts = kit.WebKit.UserContentManager()
        super().__init__(app, kit.web_view(scripts), scripts)
        kit.on_word(scripts, self.word)
        self.view.connect("notify::is-web-process-responsive", lambda *rest: self.page_answers(self.view.get_is_web_process_responsive()))
        if kit.boxed:
            kit.on_dragged(self.view, self.dragging)
        self.view.set_zoom_level(kept.number("zoom", 0.5, 3, 1))
        if kept.all.get("maximized") is True:
            self.win.maximize()
        kit.on_size(self.win, self.sized)
        self.cover.set_visible(True)

    def build_menu(self):
        Gio = self.kit.Gio
        menu = Gio.Menu()
        for part in MENU:
            section = Gio.Menu()
            for words, action in part:
                section.append(words, action)
            menu.append_section(None, section)
        self.bar.pack_end(self.kit.menu_button(menu, "Menu"))

    def actions(self):
        def go(view):
            return lambda: self.run("if (typeof setView === 'function') setView('%s')" % view)
        new = "if (typeof setView === 'function' && typeof newChat === 'function') { setView('chat'); newChat(); }"
        return super().actions() + (("new-chat", lambda: self.run(new)), ("guide", lambda: self.app.outside(GUIDE)),
                                    ("log", self.app.show_log), ("browser", self.app.in_browser)) + tuple(("view-%d" % (i + 1), go(v)) for i, v in enumerate(VIEWS))

    def sized(self, width, height):
        if width >= self.least[0] and height >= self.least[1]:
            self.size = (width, height)

    def name_it(self):
        pass  # it's Chimera, whatever its page is called

    # The page.

    def load(self, port):
        """Shows the page on a port. One that's there already stays: it picks its stream up again by itself."""
        address = "http://%s:%d/" % (HOST, port)
        if address == self.address and (self.drawn or self.tries == 0):
            return
        # One that didn't answer when the window was last closed: whatever kept it busy would do so again.
        held = self.app.waits.take() if not self.address else ""
        self.address = address
        self.drawn = False
        self.tries = 0
        self.wait_for_page()
        self.reload_now(held)

    def dress_page(self):
        """What Chimera's page and the pages in it find in this window (PAGE_SCRIPT, FRAME_SCRIPT), from the next load on."""
        self.scripts.remove_all_scripts()
        for words, everywhere in ((PAGE_SCRIPT, False), (FRAME_SCRIPT, True)):
            for name, value in (("__ORIGIN__", self.address.rstrip("/")), ("__MARK__", self.app.mark), ("__VERSION__", self.app.version),
                                ("__HELD__", self.held), ("__BOXED__", self.kit.boxed), ("__TAG__", self.app.tag)):
                words = words.replace(name, json.dumps(value))
            self.scripts.add_script(self.kit.script(words, everywhere))

    def decide(self, view, decision, kind):
        if kind == self.kit.WebKit.PolicyDecisionType.NAVIGATION_ACTION:
            uri = decision.get_navigation_action().get_request().get_uri() or ""
            self.others = uri.split("#")[0].split("?")[0] != self.address
        return super().decide(view, decision, kind)

    def wait_for_page(self):
        self.cover.set_visible(True)
        Later(self.kit, 1200, lambda: None if self.drawn or self.gone else self.wait.start())  # one that comes at once needs none

    def loaded(self):
        self.tries = 0
        if self.drawn:
            return
        self.drawn = True
        self.look_after(self.began)
        self.wait.stop()
        self.cover.set_visible(False)
        self.view.grab_focus()
        Later(self.kit, READY_AFTER, self.app.up)

    def not_loaded(self, why):
        """Chimera may be starting again: the page is asked for once more in a moment."""
        if self.tries == 0:
            self.app.log.note("the page didn't load: %s" % why)
        self.tries += 1
        address = self.address
        Later(self.kit, 500 if self.tries < 120 else 5000,
              lambda: self.view.load_uri(address) if not self.gone and address == self.address else None)

    def strayed(self):
        self.reload_now()

    def page_closes(self):
        pass

    def reload(self):
        # A question of a page in a chat goes with the page; one of Chimera's own wants its answer first.
        if self.question is None:
            super().reload()
        elif self.question[0]:
            self.start_over("stopped")

    def reload_now(self, held=""):
        """Loads the page, whose pages in chats wait for a click when held says why. One that doesn't answer is ended
        first: it would never hear of it."""
        if self.silent or self.hangs:
            return self.start_over("stuck")
        self.held, self.others = held, False
        self.began += 1
        self.stopped.clear()
        self.dress_page()
        self.view.load_uri(self.address)

    # A page that ends, or doesn't answer. (As a Mac's window does it: window/mac/Sources/MainWindow.swift.)

    def crashed(self, view, reason):
        """The page's process ended: a page in a chat may have used up its memory. Chimera's is loaded again, and pages in
        chats wait for a click then, or it would end again."""
        now, by_us = time.monotonic(), reason == self.kit.WebKit.WebProcessTerminationReason.TERMINATED_BY_API
        if self.gone or by_us and not self.ending and now - self.overdue < 10:
            return  # (the second: that word comes after all, and the page is loaded again already)
        if reason is None:
            self.overdue = now
        why, self.ending = self.ending or "ended", ""
        self.app.log.note("the page's process ended (%s, %s)" % (reason, why))
        self.page_answers(True)
        self.drop_question()
        self.hangs = self.drawn = False
        self.wait_for_page()
        alone = not self.others and len(self.app.windows) == 1 and reason != self.kit.WebKit.WebProcessTerminationReason.EXCEEDED_MEMORY_LIMIT
        if why != "ended" or self.app.crashed(alone):
            self.reload_now(why)

    def start_over(self, why):
        """Ends a page that doesn't answer, or a page in a chat that can't be stopped alone, and loads Chimera's again."""
        if self.ending or self.gone:
            return
        self.app.log.note("the page is ended and loaded again (%s)" % why)
        self.ending = why
        self.view.terminate_web_process()
        # WebKitGTK says when it has ended. Nobody says so when there was nothing left to end.
        Later(self.kit, 2000, lambda: self.crashed(self.view, None) if self.ending == why else None)

    def page_answers(self, yes):
        """WebKitGTK tells that the page has left a click or a key without an answer for 3 seconds, and when it answers
        again. It may only be busy for a moment, so a little later the person is asked."""
        if self.gone or yes != self.silent:
            return
        self.silent = not yes
        self.app.waits.mark("" if yes else "stuck")
        if not yes:
            self.app.log.note("the page doesn't answer")
            Later(self.kit, 3000, self.ask_to_stop)
        elif self.asked is not None:
            self.asked.response(1)

    def ask_to_stop(self):
        if self.gone or not self.silent or self.asked is not None:
            return
        if self.asking or self.question is not None:
            Later(self.kit, 3000, self.ask_to_stop)
            return

        def answered(which, typed):
            self.asked = None
            if which == 0:
                self.start_over("stuck")
            elif self.silent:
                Later(self.kit, 30000, self.ask_to_stop)

        self.asked = self.kit.ask(self.win, "Chimera's window isn't answering", "A page in this chat may be keeping it busy. Chimera can stop it "
                                  "and open its window again. A message you haven't sent yet would be lost.", ["Stop It", "Wait"], answered)

    def look_after(self, began):
        """WebKitGTK tells of one process that didn't answer, and may keep that word once it's ended: of the next one it
        says nothing then, and the page is asked itself every few seconds."""
        if self.gone or began != self.began or self.view.get_is_web_process_responsive():
            return

        def heard(words):
            if began == self.began and self.question is None:
                self.page_answers(words is not None)
            Later(self.kit, 5000, lambda: self.look_after(began))

        self.in_time("'yes'", heard, 3000)

    def whose(self, words):
        if words.startswith(self.app.tag):
            page, _, words = words[len(self.app.tag):].partition("\n")
            return page or "a page", words
        return "a page", words

    def stop(self, page):
        """Takes a page in a chat away, frame and all (held.js). One that asks in a loop lets nothing else run, Chimera's
        own page included: that one goes with the process it runs in."""
        self.app.log.note("a page in a chat was stopped by the person")
        self.stopped.add(page)
        began = self.began

        def gone(words):
            if words != "true" and began == self.began:
                self.start_over("stopped")

        self.in_time("String(typeof stopPage === 'function' && stopPage(%s))" % json.dumps(page), gone, 1500)

    def unsaved(self, then):
        """What in the page would be lost now, in words ("" for nothing): code changed by hand and not saved,
        a 3D model being edited. None when the page doesn't answer: one that hangs doesn't keep the window open."""
        if not self.drawn:
            return then("")
        if self.question is not None and self.question[0]:
            return then(None)  # it waits for the answer to a page in a chat
        self.in_time(UNSAVED, then)

    # Files to pick.

    def word(self, words):
        if words == self.app.mark + "folder":
            self.folder_at = time.monotonic()
        elif words == self.app.mark + "dropped" and self.dragged:
            dropped, self.dragged = self.dragged, []
            in_background(lambda: self.kit.GLib.idle_add(self.hand_over, [f for path in dropped for f in (
                files_in(path) if os.path.isdir(path) else [(path, os.path.basename(path))])]))

    def pick_files(self, view, request):
        now = time.monotonic()
        if now - self.folder_at > 3:
            return False
        self.folder_at = -10
        (dropped, at), self.handed = self.handed, ([], 0)
        if dropped and now - at < 3:
            self.give(request, dropped)
            return True

        def picked(folder):
            if folder:
                in_background(lambda: self.kit.GLib.idle_add(self.give, request, files_in(folder)))
            else:
                request.cancel()

        self.kit.folder(self.win, "Choose a folder", picked)
        return True

    def give(self, request, files):
        """Gives the page the files it asked for, each with its place in their folder."""
        if files:
            places = "chimeraFolderPlaces(%s, %s)" % (json.dumps(self.app.mark), json.dumps([place for _, place in files]))
            self.run(places, lambda words: request.select_files([path for path, _ in files]))
        else:
            request.cancel()
            self.say("That folder has no files in it.")
        return False

    def dragging(self, paths):
        """Files or folders are dragged over the page, which hears whether they'll come from here (PAGE_SCRIPT)."""
        self.dragged = paths if all(p and in_words(p) for p in paths) else []
        self.run("chimeraDragged(%s, %s)" % (json.dumps(self.app.mark), json.dumps(bool(self.dragged))))

    def hand_over(self, files):
        """What was dropped on the message box goes to the page as a picked folder does: through its own button."""
        self.handed = (files, time.monotonic())
        if files:
            self.run("document.getElementById('folder-attach').click()")
        else:
            self.say("That folder has no files in it.")
        return False

    # The window.

    def zoom(self, step):
        self.app.kept.set(zoom=super().zoom(step))

    def keep(self):
        self.app.kept.set(width=self.size[0], height=self.size[1], maximized=self.win.is_maximized())

    def leave(self):
        """Puts the window away at once, and lets go of it when the page has closed what it had open."""
        if self.gone:
            return
        # A page that doesn't answer now, or that keeps asking, would do the same when the window is opened again.
        if self.silent or self.hangs or self.question is not None and self.question[0]:
            self.app.waits.mark("stuck")
        self.gone = True
        self.keep()
        self.app.main = None
        if not self.drawn:
            return self.let_go()
        self.win.set_visible(False)
        self.run("if (typeof closeEdit3D === 'function') closeEdit3D()", lambda words: self.let_go())
        Later(self.kit, 400, self.let_go)


# ---------- the line to Chimera ----------


class Line(threading.Thread):
    """Listens to the running Chimera (GET /api/window/line, a JSON object a line): that this window should
    come forward, that the page wants a folder, that Chimera quits. When the line breaks it's taken up again
    as soon as a Chimera runs on the same data folder, on whatever port. (linux_window.go is the other end.)"""

    def __init__(self, app):
        super().__init__(daemon=True)
        self.app = app
        self.pid = 0

    def run(self):
        port, tries = self.app.port, 0
        while not self.app.over:
            if self.listen(port):
                tries = 0
            r = running(self.app.data)
            if self.pid and r.get("pid") == self.pid and r.get("ended") == "asked":
                self.hear({"type": "quitting", "why": "asked"})  # it went before it could say so
            if isinstance(r.get("port"), int) and not r.get("ended"):
                port = r["port"]
            tries += 1
            time.sleep(0.5 if tries < 40 else 3)

    def hear(self, said):
        self.app.kit.GLib.idle_add(self.app.heard, said)

    def listen(self, port):
        """Listens until the line breaks: whether there was one."""
        c = http.client.HTTPConnection(HOST, port, timeout=45)
        heard = False
        try:
            c.request("GET", "/api/window/line", headers={"X-Chimera": "1"})
            r = c.getresponse()
            while r.status == 200:
                words = r.readline(1 << 16)
                if not words:
                    break
                said = json.loads(words)
                if not isinstance(said, dict):
                    break
                if said.get("type") == "hello":
                    self.pid = said.get("pid") or 0
                    said["port"] = port
                heard = True
                if said.get("type") != "still":
                    self.hear(said)
        except (OSError, http.client.HTTPException, ValueError):
            pass
        finally:
            c.close()
        return heard


# ---------- the whole ----------


class App:
    """Holds the parts together: the windows, the line to Chimera, downloads, and the end."""

    def __init__(self, args, chosen, boxed, say):
        self.data, self.port, self.version = args.data, args.port, args.version
        self.folder = os.path.join(args.data, "window")
        self.log = Log(os.path.join(args.data, "window.log"))
        self.kept = Kept(os.path.join(self.folder, "window.json"))
        self.boxed, self.tell = boxed, say
        self.waits = Waits(os.path.join(args.data, "window-waits"))
        self.mark = secrets.token_hex(16) + ":"
        self.tag = secrets.token_hex(8) + "@"  # what the words of pages in chats begin with (FRAME_SCRIPT)
        self.windows, self.main = [], None
        self.downloads = {}
        self.crashes = []  # when the page's process ended, in the last minute, and whether nothing but Chimera's own page had run in it
        self.out = -ONE_OUT  # when a page last opened a window, or an address in the browser
        self.said_up = self.over = False
        self.started_by_it = False  # the running Chimera opened this window itself: it isn't a service
        self.build = None  # which Chimera runs
        self.broken = ""
        self.kit = Kit(chosen)
        # Once it had to be careful, it is from the start, until there's another WebKitGTK.
        self.with_ = "%s %s" % (self.kit.version, self.kit.whole)
        kept = self.kept.number("careful", PLAIN, NO_CARD, PLAIN) if self.kept.all.get("careful_with") == self.with_ else PLAIN
        self.level = args.careful if args.careful is not None else int(kept)
        if self.level >= NO_SHARING:
            os.environ.setdefault("WEBKIT_DISABLE_DMABUF_RENDERER", "1")

    def run(self):
        kit = self.kit
        if kit.display() is None:
            self.tell({"type": "cannot", "why": "there's no display"})
            return 3
        if not hasattr(kit.WebKit.WebView, "evaluate_javascript"):
            self.tell({"type": "cannot", "why": "WebKitGTK %s is too old" % kit.whole})
            return 3
        self.log.note("Chimera's window started (pid %d, WebKitGTK %s, GTK %s%s%s)" % (
            os.getpid(), kit.whole, "4" if kit.four else "3", "" if self.boxed else ", no sandbox",
            ", careful %d" % self.level if self.level else ""))
        self.tell({"type": "starting", "careful": self.level})
        try:
            kit.dress()
        except (kit.GLib.Error, TypeError) as e:  # a GTK that won't have them: the window is there without
            self.log.note("the window's colours: %s" % e)
        inspect = os.environ.get("CHIMERA_WINDOW_INSPECT", "") not in ("", "0")
        kit.start_web(self.data, self.boxed, self.level, inspect, self.version, self.download_started)
        self.application = kit.Gtk.Application(application_id=None, flags=kit.Gio.ApplicationFlags.NON_UNIQUE)
        self.application.connect("activate", self.start)
        for s in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):
            signal.signal(s, lambda n, frame: kit.GLib.idle_add(self.end, "signal %d" % n))
        self.application.run([])
        self.log.note("Chimera's window ended" + (": " + self.broken if self.broken else ""))
        return 5 if self.broken else 0

    def start(self, *rest):
        if self.windows:
            return
        try:
            self.application.hold()  # it ends when end() says so, not between two windows
            for action, keys in KEYS.items():
                self.application.set_accels_for_action(action, list(keys))
            self.show("")
        except Exception:
            self.broken = traceback.format_exc()
            self.application.quit()
            return
        Line(self).start()

    # The windows.

    def show(self, token):
        """Brings Chimera's window forward, or opens it again when only a second one is left."""
        if self.main is None:
            self.main = MainWindow(self)
            self.windows.append(self.main)
            self.main.load(self.port)
        if token:
            self.main.win.set_startup_id(token)
        self.main.present()

    def open_beside(self, view):
        """The window for a page that a page opens."""
        scripts = self.kit.WebKit.UserContentManager()
        w = PageWindow(self, self.kit.web_view(scripts, view), scripts)
        self.windows.append(w)
        w.view.connect("ready-to-show", lambda *rest: w.present())
        return w.view

    def closed(self, window):
        self.windows.remove(window)
        self.end_if_done()

    def end_if_done(self):
        if not self.windows and not self.downloads:
            Later(self.kit, 200, self.end_now)  # WebKitGTK puts away what the page kept

    def end_now(self):
        if self.windows and not self.over:
            return  # opened again meanwhile
        self.over = True
        self.up()
        self.application.quit()

    def end(self, why):
        """Closes everything without a question: Chimera was quit, or the computer is being shut down."""
        if not self.over:
            self.log.note("closing (%s)" % why)
            self.over = True
            for w in list(self.windows):
                w.leave()
            Later(self.kit, 300, self.end_now)
        return False

    def up(self):
        """The window has been there for a moment: whoever opened it can go."""
        if not self.said_up:
            self.said_up = True
            if self.level:
                self.kept.set(careful=self.level, careful_with=self.with_)
            elif "careful" in self.kept.all:
                self.kept.set(careful=PLAIN, careful_with=self.with_)
            self.tell({"type": "up"})

    def crashed(self, alone):
        """The page's process ended by itself: whether to load the page again. When it keeps ending with nothing but
        Chimera's own page in it (alone), it's this computer's graphics: the window starts itself again more carefully,
        and in the end offers the browser. With a page in a chat there it's likely that one, and being careful wouldn't
        help: a page that fills the memory would only cost the person their graphics card."""
        now = time.monotonic()
        self.crashes = [c for c in self.crashes if now - c[0] < 60] + [(now, alone)]
        drivers = sum(own for _, own in self.crashes) >= 3
        if not drivers and len(self.crashes) <= 3:
            return True
        self.crashes = []
        if drivers and self.level < NO_CARD:
            self.again(self.level + 1)
            return False

        def answered(which, typed):
            if which == 0:
                self.in_browser()
                self.end("the page keeps stopping")
            elif self.main is not None:
                self.main.reload_now("ended")

        words = ("Chimera's page keeps stopping in this window", "Its graphics may not work with this computer's driver. "
                 "Chimera itself goes on, and works in your browser too.")
        if not drivers:
            words = ("Chimera's page keeps stopping", "It was opened again three times in a minute and stopped each time. Chimera itself goes on "
                     "with its work. Something very big in the chat that's open may be the reason.")
        if self.main is not None:
            self.kit.ask(self.main.win, *words, ["Open in the Browser", "Try Again"], answered)
        return False

    def again(self, level):
        self.log.note("the page keeps stopping: starting the window again, more carefully (%d)" % level)
        if self.main is not None:
            self.main.keep()
        self.waits.mark("ended")
        self.kept.set(careful=level, careful_with=self.with_)
        os.environ.pop("XDG_ACTIVATION_TOKEN", None)
        os.environ.pop("DESKTOP_STARTUP_ID", None)
        os.dup2(self.tell.out, 1)  # whoever opened it still listens
        os.execv(sys.executable, [sys.executable, "-I", os.path.abspath(__file__), "--data", self.data, "--port", str(self.port),
                                  "--version", self.version, "--careful", str(level)])

    # What Chimera says.

    def heard(self, said):
        if self.over:
            return False
        kind = said.get("type")
        if kind == "hello":
            build = (str(said.get("version") or self.version)[:40], said.get("built"))
            updated = self.build is not None and build != self.build
            self.build, self.version, self.port = build, build[0], said["port"]
            self.started_by_it = said.get("pid") == os.getppid()
            if self.main is not None:
                if updated:  # its page loads itself again when nobody would miss anything (web/live.js), and finds the new version
                    self.main.dress_page()
                self.main.load(self.port)
        elif kind == "show":
            self.show(str(said.get("token") or ""))
            self.answer(said)
        elif kind == "open":  # a folder of Chimera's, or a chat's page: as a service it has no desktop to open it on
            self.xdg_open(str(said.get("path") or "/"))
            self.answer(said)
        elif kind == "pick":
            self.pick(said)
        elif kind == "quitting" and (said.get("why") == "asked" or said.get("why") == "signal" and self.started_by_it):
            self.end("Chimera was quit")  # one that's updated or started again comes back, and the window waits for it
        return False

    def answer(self, said, path=""):
        """Tells Chimera that something it asked for is done, or what the person picked."""
        in_background(ask_chimera, self.port, "/api/window/answer", {"id": said.get("id"), "path": path})

    def pick(self, said):
        """The page's "Pick a folder…" or "Choose a file…", asked through Chimera: the desktop's own dialog, on the window."""
        if self.kit.native is not None:
            return self.answer(said)
        self.show("")
        self.kit.folder(self.main.win, str(said.get("text") or "Choose a folder"), lambda path: self.answer(said, path), bool(said.get("file")))

    # Outside Chimera.

    def one_out(self):
        """Whether a page may open a window, or an address in the browser, now: one click opens one, so a page in a chat
        can't fill the person's browser with tabs."""
        now = time.monotonic()
        if now - self.out < ONE_OUT:
            return False
        self.out = now
        return True

    def let_out(self, uri):
        """Opens an address a page wants opened outside."""
        if self.one_out():
            self.outside(uri)

    def is_ours(self, uri):
        """Whether an address is Chimera's own."""
        for host in (HOST, "localhost"):
            start = "http://%s:%d" % (host, self.port)
            if uri == start or uri.lower().startswith((start + "/", start + "?", start + "#")):
                return True
        return False

    def outside(self, uri):
        """Opens an address where it belongs: the web in the person's browser, mail in their mail program."""
        if uri.split(":", 1)[0].lower() not in OUTSIDE:
            return
        Gio, GLib = self.kit.Gio, self.kit.GLib

        def done(source, result, *rest):
            try:
                Gio.AppInfo.launch_default_for_uri_finish(result)
            except GLib.Error as e:
                self.log.note("couldn't open an address (%s); trying xdg-open" % e.message)
                self.xdg_open(uri)

        Gio.AppInfo.launch_default_for_uri_async(uri, self.kit.display().get_app_launch_context(), None, done)

    def in_browser(self):
        self.outside("http://%s:%d/" % (HOST, self.port))

    def xdg_open(self, what):
        quiet = subprocess.DEVNULL
        try:
            subprocess.Popen(["xdg-open", what], stdin=quiet, stdout=quiet, stderr=quiet, start_new_session=True)
        except OSError as e:
            self.log.note("xdg-open: %s" % e)

    def show_log(self):
        self.xdg_open(os.path.join(self.data, "chimera.log"))

    def show_file(self, path):
        """Shows a file in the desktop's own file manager, picked out in its folder."""
        Gio, GLib = self.kit.Gio, self.kit.GLib
        name, where = "org.freedesktop.FileManager1", "/org/freedesktop/FileManager1"

        def done(bus, result, *rest):
            try:
                bus.call_finish(result)
            except GLib.Error:
                self.xdg_open(os.path.dirname(path))

        try:
            bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
            what = GLib.Variant("(ass)", ([GLib.filename_to_uri(path, None)], ""))
            bus.call(name, where, name, "ShowItems", what, None, Gio.DBusCallFlags.NONE, 5000, None, done)
        except GLib.Error:
            self.xdg_open(os.path.dirname(path))

    # Downloads: they go to the Downloads folder, and the title bar says so for a moment.

    def download_started(self, source, download):
        self.downloads[download] = ""
        download.connect("decide-destination", self.download_where)
        download.connect("failed", self.download_failed)
        download.connect("finished", self.download_finished)

    def download_where(self, download, name):
        folder = self.kit.GLib.get_user_special_dir(self.kit.GLib.UserDirectory.DIRECTORY_DOWNLOAD) or os.path.expanduser("~/Downloads")
        try:
            os.makedirs(folder, exist_ok=True)
        except OSError:
            pass  # it fails, and says why
        path = free_name(name or "", folder, self.downloads.values())
        self.downloads[download] = path
        self.kit.download_to(download, path)
        return True

    def download_failed(self, download, error):
        path = self.downloads.get(download)
        self.downloads[download] = None
        if error.code != 400:  # (400: it was called off)
            self.log.note("a download failed: %s" % error.message)
            self.say("%s couldn't be saved: %s" % (os.path.basename(path or "") or "The file", error.message))

    def download_finished(self, download):
        path = self.downloads.pop(download, None)
        if path:
            self.say("Saved %s" % os.path.basename(path), "Show in Files", lambda: self.show_file(path), path)
        self.end_if_done()

    def say(self, words, *more):
        window = self.main or (self.windows[-1] if self.windows else None)
        if window is not None:
            window.say(words, *more)


# ---------- the start ----------


def one_window(folder):
    """The window's place in the data folder: held for as long as it's open. None when another has it."""
    f = os.open(os.path.join(folder, "window.lock"), os.O_RDWR | os.O_CREAT, 0o600)
    try:
        fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        return f
    except OSError:
        os.close(f)
        return None


def take_place(port, data, tries=12):
    """The window's place in the data folder, or None and whether the window that has it came forward: Chimera
    asks it to, once it has found its way there. One that's just closing makes room."""
    for _ in range(tries):
        place = one_window(os.path.join(data, "window"))
        if place is not None:
            return place, False
        said = ask_chimera(running(data).get("port") or port, "/api/show", {"token": click_token()})
        if isinstance(said, dict) and said.get("shown") is True:
            return None, True
        time.sleep(0.4)
    return None, False


def keep_short(log, most=1 << 20, every=60):
    """Empties a log that has grown too big, now and then: a graphics driver may complain about every picture it
    draws, and a window may stay open for weeks."""
    while True:
        try:
            if os.fstat(log).st_size > most:
                os.ftruncate(log, 0)
        except OSError:
            return
        time.sleep(every)


def quiet_output(folder):
    """Hands back a way to talk to the program that started this one, and keeps standard output and error away
    from it: the web's processes inherit those, and outlive that program. What GTK and WebKit complain about goes
    to errors.log."""
    out = os.dup(1)
    nothing = os.open(os.devnull, os.O_RDWR)
    try:
        errors = os.open(os.path.join(folder, "errors.log"), os.O_WRONLY | os.O_CREAT | os.O_APPEND, 0o600)
        in_background(keep_short, errors)
    except OSError:
        errors = nothing
    os.dup2(nothing, 0)
    os.dup2(nothing, 1)
    os.dup2(errors, 2)

    def say(what):
        try:
            os.write(out, json.dumps(what).encode() + b"\n")
        except OSError:
            pass  # it has gone: nobody needs to hear this any more
    say.out = out
    return say


def main():
    p = argparse.ArgumentParser(description="Chimera's window. Chimera opens it by itself.")
    p.add_argument("--check", action="store_true", help="say whether the window can run here, as JSON")
    p.add_argument("--port", type=int, default=7470, help="where Chimera's page is, on this computer")
    p.add_argument("--data", default="", help="Chimera's data folder")
    p.add_argument("--version", default="", help="Chimera's version")
    p.add_argument("--careful", type=int, choices=range(NO_CARD + 1), help="how much of the graphics driver to go without")
    args = p.parse_args()
    if args.check:
        print(json.dumps(check()))
        return 0
    if not args.data:
        p.error("--data is missing")
    args.data = os.path.abspath(args.data)
    folder = os.path.join(args.data, "window")
    os.makedirs(folder, mode=0o700, exist_ok=True)
    say = quiet_output(folder)
    log = Log(os.path.join(args.data, "window.log"))
    warnings.simplefilter("ignore")  # GTK 4 calls the dialogs both sets have old
    sys.excepthook = lambda *what: log.note("something went wrong in the window: " + "".join(traceback.format_exception(*what)))

    place, shown = take_place(args.port, args.data)
    if shown:
        say({"type": "other"})
        return 0
    if place is None:
        say({"type": "cannot", "why": "another window has it open and doesn't answer"})
        return 4
    chosen, boxed, needs = choose()
    if chosen is None:
        say({"type": "cannot", "why": "missing " + " ".join(needs), "needs": needs})
        return 3
    return App(args, chosen, boxed, say).run()


if __name__ == "__main__":
    code = main()
    sys.stdout.flush()
    os._exit(code)  # at once: taking WebKitGTK apart piece by piece only gives it a chance to stumble
