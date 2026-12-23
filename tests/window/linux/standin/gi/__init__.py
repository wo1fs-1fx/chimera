"""A stand-in for PyGObject, GTK (3 and 4) and WebKitGTK (4.1 and 6.0), so that Chimera's window for Linux
can be tried on a computer that has none of them. It shows nothing. It has the classes, calls, properties
and signals the real ones have on Ubuntu 26.04 (api.json, written by make_api.py) and raises an error for
anything else, keeps what it's told, and does the little of what the real ones do that the window counts on:
a main loop, a page that's fetched from a real server, dialogs that wait for an answer.

What a test looks at and does is at the end: `made`, `played`, `press`, and the calls with "person" in
their comment."""

import heapq
import http.client
import importlib
import json
import os
import re
import threading
import time
from urllib.parse import quote, unquote, urlsplit

version_info = (3, 56, 2)
__version__ = "3.56.2"

with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "api.json")) as f:
    API = json.load(f)

# What's installed: "3 4.1 4 6.0" has everything. Without STANDIN_GI, everything is.
HAS = os.environ.get("STANDIN_GI", "3 4.1 4 6.0").split()
INSTALLED = {"Gtk": [v for v, k in (("3.0", "3"), ("4.0", "4")) if k in HAS], "Gdk": [v for v, k in (("3.0", "3"), ("4.0", "4")) if k in HAS],
             "WebKit2": ["4.1"] if "4.1" in HAS else [], "WebKit": ["6.0"] if "6.0" in HAS else [],
             "GLib": ["2.0"], "Gio": ["2.0"], "Pango": ["1.0"]}
required = {}
spaces = {}
speed = float(os.environ.get("STANDIN_SPEED", "1"))  # what a timeout's time is multiplied with


def require_version(name, version):
    if required.get(name, version) != version:
        raise ValueError("Namespace %s already requires version %s" % (name, required[name]))
    if version not in INSTALLED.get(name, []):
        raise ValueError("Namespace %s not available for version %s" % (name, version))
    required[name] = version


def space(name):
    if name not in spaces:
        version = required.get(name) or (INSTALLED.get(name) or [""])[-1]
        if name in ("Gtk", "Gdk") and name not in required:
            raise AssertionError("%s is imported without saying which version first" % name)
        if name + "-" + version not in API:
            raise ImportError("cannot import name %s, introspection typelib not found" % name)
        spaces[name] = Space(name, version)
    return spaces[name]


class Space:
    """A library: gi.repository.Gtk and its like."""

    def __init__(self, name, version):
        self._name, self._version = name, version
        self._rows = API[name + "-" + version]

    def __getattr__(self, name):
        extra = EXTRA.get((self._name, name))
        if extra is not None:
            value = extra
        elif name in self._rows:
            value = self._make(name, self._rows[name])
        else:
            raise AttributeError("%s %s has no %s" % (self._name, self._version, name))
        setattr(self, name, value)
        return value

    def _make(self, name, row):
        if "constant" in row:
            return row["constant"]
        if "enum" in row:
            return type(name, (), {k: v for k, v in row["enum"].items()})
        if "function" in row:
            how = calls_of(row["function"])[name]
            do = FUNCTIONS.get(name)
            return lambda *given: called(None, "%s.%s" % (self._name, name), how, given, do)
        bases = []
        for parent in row.get("from", []):
            where, plain = parent.split(" ")
            where, version = where.rsplit("-", 1)
            if where in ("Gtk", "Gdk", "WebKit", "WebKit2") and version != required.get(where, version):
                continue
            bases.append(getattr(space(where), plain))
        mine = tuple(m for m in (BEHAVES.get(name),) if m and not any(issubclass(b, m) for b in bases))
        body = {"_name": name, "_calls": calls_of(row.get("do", "")), "_props": pairs_of(row.get("has", "")), "_signals": pairs_of(row.get("says", ""))}
        for call, how in body["_calls"].items():
            body[call] = make_call(call, how)
        return type(name, mine + tuple(bases or [Thing]), body)


def calls_of(words):
    """"set_title(i)" and "*new()Widget" to {name: (letters, gives, static)}."""
    out = {}
    for w in words.split():
        m = re.fullmatch(r"(\*?)([^(]+)\(([iom]*)\)(.*)", w)
        out[m[2]] = (m[3], m[4], bool(m[1]))
    return out


def pairs_of(words):
    return dict(w.split(":", 1) for w in words.split())


made = []  # every object, in the order they were made
log = []  # every call: (object or None, name, arguments)


def called(thing, name, how, given, do):
    letters, gives, _ = how
    inside = letters.replace("o", "")
    if not len(inside.rstrip("m")) <= len(given) <= len(inside):
        raise TypeError("%s takes %s arguments, not %d" % (name, inside or "no", len(given)))
    log.append((thing, name.rsplit(".", 1)[-1], given))
    if do is not None:
        return do(*given) if thing is None else do(thing, *given)
    n = letters.count("o")
    empty = {"bool": False, "int32": 0, "uint32": 0, "uint64": 0, "double": 0.0, "array": [], "glist": []}.get(gives)
    if n:
        return tuple([empty] if gives else []) + (0,) * n if n + bool(gives) > 1 else 0
    return empty


def make_call(name, how):
    def call(self, *given):
        # What the stand-in does for it is in a class beside this one, as do_<name>.
        do = next((k.__dict__["do_" + name] for k in type(self).__mro__ if "do_" + name in k.__dict__), None)
        if do is None and name[:4] in ("set_", "get_"):
            prop = name[4:].replace("_", "-")
            if self._prop(prop) is not None:
                do = (lambda me, value: me._set(prop, value)) if name[0] == "s" else (lambda me: me._values.get(prop))
        return called(self, "%s.%s" % (self._name, name), how, given, do)

    def static(cls, *given):
        do = next((k.__dict__["do_" + name] for k in cls.__mro__ if "do_" + name in k.__dict__), None)
        if do is None and name.startswith("new"):
            return called(None, name, how, given, lambda *g: cls._new(name, *g))
        return called(None, "%s.%s" % (cls.__name__, name), how, given, (lambda *g: do(cls, *g)) if do else None)

    return classmethod(static) if how[2] else call


class Thing:
    """GObject.Object: properties, signals, and the calls of its class."""

    _props, _signals, _calls = {}, {}, {}

    def __init__(self, **about):
        self._values, self._handlers = {}, []
        made.append(self)
        for name, value in about.items():
            prop = name.replace("_", "-")
            how = self._prop(prop)
            if how is None or "w" not in how:
                raise TypeError("%s has no property %s to set" % (type(self).__name__, prop))
            self._values[prop] = value
        self.begin()

    def begin(self):
        pass

    @classmethod
    def _new(cls, name, *given):
        """What new() and new_with_...() give: the arguments become the properties they're named after, where that's
        simple; the rest is in a class's own do_new."""
        thing = cls()
        thing.made_with = given
        return thing

    @classmethod
    def _prop(cls, name):
        return next((k._props[name] for k in cls.__mro__ if name in k.__dict__.get("_props", {})), None)

    @classmethod
    def _signal(cls, name):
        return next((k._signals[name] for k in cls.__mro__ if name in k.__dict__.get("_signals", {})), None)

    def _set(self, prop, value):
        changed = self._values.get(prop) != value
        self._values[prop] = value
        if changed:
            self.emit("notify::" + prop, None)

    def set_property(self, name, value):
        name = name.replace("_", "-")
        if "w" not in (self._prop(name) or "") or "!" in self._prop(name):
            raise TypeError("%s has no property %s to set" % (type(self).__name__, name))
        self._set(name, value)

    def get_property(self, name):
        name = name.replace("_", "-")
        if self._prop(name) is None:
            raise TypeError("%s has no property %s" % (type(self).__name__, name))
        return self._values.get(name)

    def connect(self, signal, do, *data):
        name, _, detail = signal.partition("::")
        if name == "notify":
            if self._prop(detail) is None:
                raise TypeError("%s has no property %s" % (type(self).__name__, detail))
        elif self._signal(name) is None:
            raise TypeError("%s has no signal %s" % (type(self).__name__, name))
        self._handlers.append((signal, do, data))
        return len(self._handlers)

    def emit(self, signal, *given):
        """Tells whoever listens; the first one that says True has the last word."""
        name = signal.partition("::")[0]
        if name != "notify":
            n = int(re.match(r"\d+", self._signal(name))[0])
            assert len(given) == n, "%s gives %d arguments, not %d" % (name, n, len(given))
        answer = None
        for s, do, data in list(self._handlers):
            if s == signal or s == name:
                answer = do(self, *given, *data)
                if answer is True or name == "create" and answer is not None:
                    break
        return answer


# ---------- the main loop ----------


class Loop:
    def __init__(self):
        self.todo, self.wake, self.n, self.over = [], threading.Condition(), 0, False
        self.plays, self.until, self.limit = None, None, 0

    def add(self, ms, do, given):
        with self.wake:
            self.n += 1
            heapq.heappush(self.todo, (time.monotonic() + ms / 1000 * (speed if ms else 1), self.n, ms, do, given))
            self.wake.notify()
        return self.n

    def run(self):
        while not self.over:
            self.play()
            with self.wake:
                now = time.monotonic()
                if not self.todo or self.todo[0][0] > now:
                    self.wake.wait(min(0.01 if self.plays else 1, self.todo[0][0] - now if self.todo else 1))
                    continue
                _, _, ms, do, given = heapq.heappop(self.todo)
            if do(*given):
                self.add(ms, do, given)

    def play(self):
        """Goes on with a test once what it waits for has come."""
        if self.plays is None or self.over:
            return
        if self.until is not None and not self.until():
            if time.monotonic() > self.limit:
                until, self.until = self.until, None
                self.plays.throw(AssertionError("waited too long for " + words_of(until)))
            return
        try:
            self.until = next(self.plays)
            self.limit = time.monotonic() + 30
        except StopIteration:
            self.plays, self.until = the_end(), None


def waited(seconds):
    """A step of a test: some time goes by."""
    end = time.monotonic() + seconds
    return lambda: time.monotonic() > end


def the_end():
    """A test is through: the window should be ending by itself."""
    yield lambda: False


def words_of(until):
    code = until.__code__
    return "line %d of %s" % (code.co_firstlineno, os.path.basename(code.co_filename))


loop = Loop()


# ---------- GLib and Gio ----------


class Error(RuntimeError):
    def __init__(self, message="", domain="", code=0):
        super().__init__(message)
        self.message, self.domain, self.code = message, domain, code


class Variant:
    def __init__(self, kind, value):
        self.kind, self.value = kind, value


def idle_add(do, *given):
    return loop.add(0, do, given)


def timeout_add(ms, do, *given):
    return loop.add(ms, do, given)


opened = []  # what was opened outside: addresses and files
bus_calls = []
no_app = []  # addresses that nothing opens
no_host = []  # sites that don't answer


class AppInfo:
    @staticmethod
    def launch_default_for_uri_async(uri, context, cancellable, done, *data):
        assert context is None or isinstance(context, Thing)
        idle_add(lambda: done(None, uri, *data) and False)

    @staticmethod
    def launch_default_for_uri_finish(uri):
        if uri in no_app:
            raise Error("No application is registered as handling this", "g-io-error-quark", 15)
        opened.append(uri)
        return True


class ApplicationDoes:
    def begin(self):
        self.windows, self.accels, self.held = [], {}, 0

    def do_run(self, argv=None):
        self.emit("activate")
        loop.run()
        return 0

    def do_quit(self):
        loop.over = True

    def do_hold(self):
        self.held += 1

    def do_set_accels_for_action(self, action, keys):
        for k in keys:
            assert re.fullmatch(r"(<(Control|Shift|Alt)>)*\w+", k), k
        self.accels[action] = keys


class ActionMapDoes:
    def do_add_action(self, action):
        self.__dict__.setdefault("actions", {})[action.name] = action

    def do_lookup_action(self, name):
        return self.actions.get(name)


class SimpleActionDoes:
    @classmethod
    def _new(cls, call, name, kind=None):
        a = cls()
        a.name = name
        return a

    def do_activate(self, given=None):
        self.emit("activate", given)


class MenuDoes:
    def begin(self):
        self.items = []

    def do_append(self, words=None, action=None):
        self.items.append((words, action))

    def do_append_section(self, words, section):
        self.items.append(section)


class Bus:
    def call(self, *given):
        assert len(given) == 10, "DBusConnection.call takes the callback as its tenth argument"
        bus_calls.append(given[:5])
        idle_add(lambda: given[9](self, None) and False)

    def call_finish(self, result):
        if "FileManager1" in no_app:
            raise Error("The name is not activatable")


# ---------- GTK ----------

displays = [True]  # empty it for a computer with nobody at it
screens = [(1920, 1080)]
state = {"fullscreen": set(), "active": set()}


class DisplayDoes:
    one = None

    def do_get_default(cls):
        if not displays:
            return None
        if DisplayDoes.one is None:
            DisplayDoes.one = space("Gdk").Display()
        return DisplayDoes.one

    def do_get_app_launch_context(self):
        return space("Gdk").AppLaunchContext()

    def do_get_n_monitors(self):
        return len(screens)

    def do_get_monitor(self, i):
        m = space("Gdk").Monitor()
        m.size = screens[i]
        return m

    def do_get_monitors(self):
        return Screens()


class Screens:
    def get_n_items(self):
        return len(screens)

    def get_item(self, i):
        return DisplayDoes.do_get_monitor(None, i)


class MonitorDoes:
    def do_get_geometry(self):
        class Rectangle:
            x = y = 0
            width, height = self.size
        return Rectangle


class ScreenDoes:
    def do_get_default(cls):
        return cls()


class SettingsDoes:
    one = None

    def do_get_default(cls):
        if SettingsDoes.one is None:
            SettingsDoes.one = cls()
        return SettingsDoes.one


class CssDoes:
    def do_load_from_data(self, words, length=-1):
        self.css = words.decode() if isinstance(words, bytes) else words
        assert self.css.count("{") == self.css.count("}")

    do_load_from_string = do_load_from_data


class StyleDoes:
    def begin(self):
        self.names = []

    def do_add_class(self, name):
        self.names.append(name)


class WidgetDoes:
    """Any widget: whether it shows, what's in it. In GTK 3 one that nobody showed doesn't."""

    def begin(self):
        self.children, self.parent, self.classes = [], None, []
        self._values.setdefault("visible", required.get("Gtk") == "4.0" and not isinstance(self, space("Gtk").Window))
        self.size_request = None

    def own(self, child):
        assert isinstance(child, WidgetDoes) and child.parent is None, "a widget goes in one place"
        child.parent = self
        self.children.append(child)

    def seen(self):
        """Whether a person sees it."""
        return bool(self._values["visible"]) and (self.parent is None or self.parent.seen())

    def do_set_visible(self, on):
        self._set("visible", bool(on))

    def do_get_visible(self):
        return self._values["visible"]

    def do_show(self):
        self._set("visible", True)

    def do_show_all(self):
        self._set("visible", True)
        for c in self.children:
            c.do_show_all()

    def do_add(self, child):
        assert not isinstance(self, space("Gtk").Window) or not getattr(self, "content", None)
        self.content = child
        self.own(child)

    do_set_child = do_append = do_add_overlay = do_pack_end = do_add

    def do_pack_start(self, child, *how):
        self.own(child)

    def do_set_size_request(self, w, h):
        self.size_request = (w, h)

    def do_add_css_class(self, name):
        self.classes.append(name)

    def do_get_style_context(self):
        s = space("Gtk").StyleContext()
        s.names = self.classes
        return s

    def do_add_controller(self, c):
        self.__dict__.setdefault("controllers", []).append(c)

    def do_grab_focus(self):
        focus[:] = [self]
        return True

    def do_destroy(self):
        self.gone = True
        self._values["visible"] = False

    def do_get_children(self):
        return list(self.children)

    def do_get_last_child(self):
        return self.children[-1] if self.children else None

    def find(self, kind, **has):
        """Every widget of a class under this one, with these properties."""
        out = [self] if isinstance(self, getattr(space("Gtk"), kind)) and all(self._values.get(k) == v for k, v in has.items()) else []
        for c in self.children:
            out += c.find(kind, **has)
        return out


focus = [None]


class BoxDoes(WidgetDoes):
    @classmethod
    def _new(cls, call, way, space_):
        b = cls()
        b._values["orientation"] = way
        return b

    do_append = WidgetDoes.do_pack_start

    def do_get_orientation(self):
        return self._values["orientation"]


class LabelDoes(WidgetDoes):
    @classmethod
    def _new(cls, call, words=None):
        w = cls()
        w.words = words or ""
        return w

    def do_set_text(self, words):
        self.words = words

    def do_get_text(self):
        return self.words


class ButtonDoes(WidgetDoes):
    @classmethod
    def _new(cls, call, words=None, size=None):
        w = cls()
        w._values["label" if call == "new_with_label" else "icon-name"] = words
        return w


class HeaderDoes(WidgetDoes):
    def begin(self):
        super().begin()
        self.ends = []

    def do_pack_end(self, child):
        self.ends.append(child)
        self.own(child)

    def do_set_custom_title(self, w):
        self.own(w)
        self.own_title = w

    do_set_title_widget = do_set_custom_title


class EntryDoes(WidgetDoes):
    def begin(self):
        super().begin()
        self.words, self.picked = "", None

    def do_get_text(self):
        return self.words

    def do_set_text(self, words):
        self.words = words
        if self._signal("search-changed"):
            timeout_add(150, lambda: self.emit("search-changed") and False)

    def do_select_region(self, a, b):
        self.picked = (a, b)


class KeyDoes:
    pass


class WindowDoes(WidgetDoes):
    def begin(self):
        super().begin()
        self.gone, self.token, self.came, self.big = False, "", 0, False
        self.size = (0, 0)
        app = self._values.get("application")
        if app is not None:
            app.windows.append(self)

    def do_set_titlebar(self, bar):
        self.bar = bar
        bar.parent = self

    def do_present(self):
        assert not self.gone, "a window that's gone was brought forward"
        if required["Gtk"] == "3.0" and not self._values["visible"] and self.children:
            assert self.children[0]._values["visible"], "GTK 3 shows an empty window: its contents were never shown"
        self._set("visible", True)
        self.came += 1

    def do_set_startup_id(self, token):
        self.token = token

    def do_set_default_size(self, w, h):
        self.size = (w, h)

    def do_get_default_size(self):
        return self.size

    do_get_size = do_get_default_size

    def do_maximize(self):
        self.big = True

    def do_is_maximized(self):
        return self.big

    def do_fullscreen(self):
        state["fullscreen"].add(self)

    def do_unfullscreen(self):
        state["fullscreen"].discard(self)

    def do_is_fullscreen(self):
        return self in state["fullscreen"]

    def do_is_active(self):
        """Whether it's the window the person is in: a test says so."""
        return self in state["active"]

    def do_get_window(self):
        return GdkWindow(self) if self._values["visible"] else None

    def do_close(self):
        """The person presses the window's close button."""
        if self.emit("close-request" if required["Gtk"] == "4.0" else "delete-event", *([] if required["Gtk"] == "4.0" else [None])) is not True:
            self.do_destroy()

    def resized(self, w, h):
        """The person drags the window's edge."""
        self.size = (w, h)
        if required["Gtk"] == "4.0":
            self.emit("notify::default-width", None)
        else:
            self.emit("configure-event", None)

    def do_destroy(self):
        assert not self.gone, "a window was let go of twice"
        super().do_destroy()
        app = self._values.get("application")
        if app is not None:
            app.windows.remove(self)
        for d in list(dialogs):
            if d._values.get("transient-for") is self:
                dialogs.remove(d)
        for v in self.find_views():
            v.gone = True

    def find_views(self):
        out, todo = [], [self]
        while todo:
            w = todo.pop()
            todo += w.children
            if isinstance(w, WebViewDoes):
                out.append(w)
        return out


class GdkWindow:
    def __init__(self, win):
        self.win = win

    def get_state(self):
        S = space("Gdk").WindowState
        return (S.FULLSCREEN if self.win in state["fullscreen"] else 0) | (S.MAXIMIZED if self.win.big else 0)


dialogs = []  # the ones that wait for an answer


class DialogDoes(WindowDoes):
    def begin(self):
        super().begin()
        self.buttons, self.area = [], space("Gtk").Box.new(space("Gtk").Orientation.VERTICAL, 0)
        self.area._values["visible"] = True

    def do_add_button(self, words, which):
        self.buttons.append((words, which))

    def do_set_default_response(self, which):
        assert which in [n for _, n in self.buttons]
        self.usual = which

    def do_get_message_area(self):
        return self.area

    def do_present(self):
        self._set("visible", True)
        dialogs.append(self)

    def do_response(self, which):
        """The person presses a button."""
        self.emit("response", which)

    def do_destroy(self):
        self.gone = True
        if self in dialogs:
            dialogs.remove(self)

    def says(self):
        return self._values["text"], self._values.get("secondary-text") or ""

    def press(self, words):
        self.do_response(dict(self.buttons)[words])

    def field(self):
        return self.area.children[0] if self.area.children else None


class ChooserDoes:
    @classmethod
    def _new(cls, call, title, parent, action, yes, no):
        d = cls()
        d.title, d.parent, d.action, d.path = title, parent, action, None
        return d

    def do_show(self):
        dialogs.append(self)
        if os.environ.get("STANDIN_FOLDER"):  # with nobody there: this one is picked
            idle_add(self.choose, os.environ["STANDIN_FOLDER"])

    def do_destroy(self):
        if self in dialogs:
            dialogs.remove(self)

    def do_get_file(self):
        return File(self.path) if self.path else None

    def choose(self, path):
        """The person picks a folder, or None: they press Cancel."""
        self.path = path
        R = space("Gtk").ResponseType
        self.emit("response", R.ACCEPT if path else R.CANCEL)


class ScrollDoes:
    """The wheel over a widget: a test sets what's held and by what, and emits "scroll"."""
    state = unit = 0

    def do_get_current_event_state(self):
        return self.state

    def do_get_unit(self):
        return self.unit


class DropsDoes:
    """What's dragged over a widget: a test sets `drop`, and emits "enter"."""
    drop = None

    def do_get_drop(self):
        return self.drop


class DropDoes:
    paths = None  # not files: nothing to read as a list of them

    def do_read_value_async(self, kind, priority, cancellable, done, *data):
        assert kind is space("Gdk").FileList and priority == 0
        idle_add(lambda: done(self, self.paths, *data) and False)

    def do_read_value_finish(self, paths):
        if paths is None:
            raise Error("No compatible formats to transfer")
        files = space("Gdk").FileList()
        files.paths = paths
        return files


class FileListDoes:
    def do_get_files(self):
        return [File(p) for p in self.paths]


class File:
    def __init__(self, path):
        self.path = path

    @staticmethod
    def new_for_uri(uri):
        return File(unquote(urlsplit(uri).path) if uri.startswith("file://") else None)

    def get_path(self):
        return self.path


# ---------- WebKitGTK ----------


class WebViewDoes(WidgetDoes):
    """A page. It's fetched from a real server; no script of it runs."""

    def begin(self):
        super().begin()
        self._values.setdefault("zoom-level", 1.0)
        self._values.setdefault("is-web-process-responsive", True)
        beside = self._values.get("related-view")
        if beside is not None:
            for prop in ("web-context", "network-session"):
                if self._prop(prop):
                    self._values.setdefault(prop, beside._values.get(prop))
        self.finds = space(web()).FindController()
        self.gone, self.loads, self.ended, self.ran, self.answers = False, 0, 0, [], {"": None}
        self.ended_by = []  # how its process has ended
        self.loaded = None  # the address of the page that shows
        self.found = ""  # the window's own scripts, as that page found them

    def do_load_uri(self, uri):
        self.go(uri)

    def do_reload(self):
        self.go(self.loaded)

    def do_stop_loading(self):
        self.loads += 1

    def do_get_uri(self):
        return self.loaded

    def do_get_title(self):
        return self._values.get("title") or ""

    def do_get_find_controller(self):
        return self.finds

    def do_set_background_color(self, color):
        self.behind = color.words

    def go(self, uri, main=True, clicked=False, gesture=None):
        """The page, or a page in it, goes somewhere (a person's click: clicked)."""
        if self.answers.get("") is HANGS:
            return  # a process that hangs never hears of it
        self.loads += 1
        load = self.loads
        if main:
            idle_add(self.emit, "load-changed", space(web()).LoadEvent.STARTED)
        idle_add(self.asked, uri, main, clicked, clicked if gesture is None else gesture, load)

    def asked(self, uri, main, clicked, gesture, load):
        W = space(web())
        d = Decision.of(W.NavigationPolicyDecision, uri, clicked, gesture)
        if self.emit("decide-policy", d, W.PolicyDecisionType.NAVIGATION_ACTION) is True and d.did != "use":
            if main:
                self.stopped(uri, 102)
            return
        threading.Thread(target=lambda: idle_add(self.answered, uri, main, fetch(uri), load), daemon=True).start()

    def answered(self, uri, main, got, load):
        W, E = space(web()), space(web()).LoadEvent
        if self.gone:
            return
        if main and load != self.loads:
            return self.stopped(uri, 302)
        if isinstance(got, Exception):
            if main:
                self.stopped(uri, 399, str(got))
            return
        status, head, words = got
        d = Decision.of(W.ResponsePolicyDecision, uri, main=main, shows=head.get("Content-Type", "").startswith(("text/", "image/")))
        done = self.emit("decide-policy", d, W.PolicyDecisionType.RESPONSE)
        if done is not True:
            d.did = "download" if head.get("Content-Disposition", "").startswith("attachment") else "use" if d.shows else "ignore"
        if d.did == "download":
            Download_.of(self, uri, head, words)
        if d.did != "use":
            if main:
                self.stopped(uri, 102)
            return
        if not main:
            self.frames = getattr(self, "frames", []) + [uri]
            return
        self.loaded = uri
        self.found = "\n".join(s.words for s in self._values["user-content-manager"].scripts)
        self.emit("load-changed", E.COMMITTED)
        if load != self.loads:
            return self.stopped(uri, 302)
        m = re.search(rb"<title>(.*?)</title>", words)
        self._set("title", m[1].decode() if m else "")
        self.emit("load-changed", E.FINISHED)
        self.ended = self.loads

    def stopped(self, uri, code, words="stopped"):
        E = space(web()).LoadEvent
        self.emit("load-failed", E.STARTED, uri, Error(words, "WebKitNetworkError", code))
        self.emit("load-changed", E.FINISHED)
        if code != 302:
            self.ended = self.loads

    def opens(self, uri, gesture=True, menu=False):
        """The page opens a window: a link with target=_blank, or window.open; or the person does, with "Open Link in
        New Window" in the page's own menu, which asks nobody first."""
        W = space(web())
        d = Decision.of(W.NavigationPolicyDecision, uri, True, gesture)
        if not menu and self.emit("decide-policy", d, W.PolicyDecisionType.NEW_WINDOW_ACTION) is True and d.did != "use":
            return None
        view = self.emit("create", d.do_get_navigation_action())
        if view is not None:
            view.go(uri)
            idle_add(view.emit, "ready-to-show")
        return view

    def do_evaluate_javascript(self, script, length, world, source, cancellable, done, *data):
        assert length == -1 and isinstance(script, str)
        self.ran.append(script)
        value = HANGS if self.answers.get("") is HANGS else next((v for k, v in self.answers.items() if k and k in script), "yes" if script == "'yes'" else None)
        if value is not HANGS and os.environ.get("STANDIN_PAGE"):
            value = importlib.import_module(os.environ["STANDIN_PAGE"]).run(self, script)
        if value is not HANGS:
            idle_add(lambda: done(self, value, *data) and False)

    def do_evaluate_javascript_finish(self, result):
        if isinstance(result, Exception):
            raise result
        return Value(result)

    def asks(self, kind, words, typed=""):
        """The page calls alert, confirm or prompt (a page of Chimera's own puts its mark before the words)."""
        d = space(web()).ScriptDialog()
        d.kind, d.words, d.typed = kind, words, typed
        d.refs = 0
        if self.emit("script-dialog", d) is not True or not d.refs:
            d.closed = True
        return d

    def picks(self, folder=False):
        """The person presses a button that picks files."""
        r = space(web()).FileChooserRequest()
        r.taken = self.emit("run-file-chooser", r) is True
        return r

    def crash(self, why="CRASHED"):
        """The page's process ends."""
        self.answers = {k: v for k, v in self.answers.items() if v is not HANGS}
        self.ended_by.append(why)
        self.emit("web-process-terminated", getattr(space(web()).WebProcessTerminationReason, why))

    def do_terminate_web_process(self):
        self.answers = {k: v for k, v in self.answers.items() if v is not HANGS}
        if ends_in is None:
            self.crash("TERMINATED_BY_API")
        elif ends_in >= 0:
            timeout_add(ends_in, self.crash, "TERMINATED_BY_API")

    def hangs(self):
        """The page leaves a click without an answer for 3 seconds: a loop in it never ends."""
        self.answers[""] = HANGS
        self._set("is-web-process-responsive", False)

    def answers_again(self):
        self.answers = {"": None}
        self._set("is-web-process-responsive", True)


HANGS = object()  # an answer that never comes
ends_in = 0  # ms until it's told that a process was ended (None: before the call that ends it comes back; -1: never)


def web():
    return "WebKit" if required.get("WebKit") and required.get("Gtk") == "4.0" else "WebKit2"


def fetch(uri):
    u = urlsplit(uri)
    if u.hostname in no_host:
        return OSError("Could not connect")
    if u.scheme != "http" or not re.fullmatch(r"127\.0\.0\.1:\d+", u.netloc):
        return 200, {"Content-Type": "text/html"}, b"<title>elsewhere</title>"
    try:
        c = http.client.HTTPConnection(u.hostname, u.port, timeout=5)
        c.request("GET", (u.path or "/") + ("?" + u.query if u.query else ""))
        r = c.getresponse()
        return r.status, dict(r.getheaders()), r.read()
    except OSError as e:
        return e


class Value:
    def __init__(self, v):
        self.v = v

    def is_string(self):
        return isinstance(self.v, str)

    def to_string(self):
        return self.v if isinstance(self.v, str) else "undefined"

    def get_js_value(self):
        assert required["Gtk"] == "3.0", "WebKitGTK 6.0 gives the value itself"
        return self


class Decision:
    did = ""

    @staticmethod
    def of(kind, uri, clicked=False, gesture=False, main=True, shows=True):
        d = kind()
        d.uri, d.clicked, d.gesture, d.main, d.shows = uri, clicked, gesture, main, shows
        return d

    def do_use(self):
        self.did = "use"

    def do_ignore(self):
        self.did = "ignore"

    def do_download(self):
        self.did = "download"

    def do_get_request(self):
        r = space(web()).URIRequest()
        r._values["uri"] = self.uri
        return r

    def do_is_main_frame_main_resource(self):
        return self.main

    def do_is_mime_type_supported(self):
        return self.shows

    def do_get_navigation_action(self):
        a = space(web()).NavigationAction()
        a.of = self
        return a


class ActionDoes:
    def do_get_request(self):
        return self.of.do_get_request()

    def do_is_user_gesture(self):
        return self.of.gesture

    def do_get_navigation_type(self):
        T = space(web()).NavigationType
        return T.LINK_CLICKED if self.of.clicked else T.OTHER


class ScriptDialogDoes:
    closed, confirmed, text, refs = False, False, None, 0

    def do_ref(self):
        self.refs += 1
        return self

    def do_get_dialog_type(self):
        return getattr(space(web()).ScriptDialogType, self.kind.upper())

    def do_get_message(self):
        return self.words

    def do_prompt_get_default_text(self):
        return self.typed

    def do_prompt_set_text(self, words):
        self.text = words

    def do_confirm_set_confirmed(self, yes):
        self.confirmed = yes

    def do_close(self):
        assert self.refs and not self.closed
        self.closed = True


class ManagerDoes:
    def begin(self):
        self.scripts, self.names = [], []

    def do_add_script(self, script):
        self.scripts.append(script)

    def do_remove_all_scripts(self):
        self.scripts.clear()

    def do_register_script_message_handler(self, name, world=None):
        assert any(s == "script-message-received::" + name for s, _, _ in self._handlers), "WebKit says to listen first"
        self.names.append(name)
        return True

    def hears(self, words):
        """The page says something through window.webkit.messageHandlers.chimera."""
        self.emit("script-message-received::chimera", Value(words))


class ScriptDoes:
    @classmethod
    def _new(cls, call, words, frames, when, allow=None, block=None):
        s = cls()
        s.words, s.frames, s.when = words, frames, when
        return s


class ColorDoes:
    def do_parse(self, words):
        self.words = words
        return bool(re.fullmatch(r"#[0-9a-f]{6}", words))


class FindDoes:
    def begin(self):
        self.last = None

    def do_search(self, words, how, most):
        assert isinstance(how, int)
        self.last = ("search", words, how)
        idle_add(self.said, words)

    def said(self, words):
        self.emit("found-text", 1) if words in ("chat", "needle") else self.emit("failed-to-find-text")

    def do_search_next(self):
        self.last = ("next",)

    def do_search_previous(self):
        self.last = ("before",)

    def do_search_finish(self):
        self.last = ("finish",)


class RequestDoes:
    files, cancelled = None, False

    def do_select_files(self, files):
        assert all(isinstance(f, str) for f in files)
        self.files = files

    def do_cancel(self):
        self.cancelled = True


class PermissionDoes:
    allowed = None

    def do_allow(self):
        self.allowed = True

    def do_deny(self):
        self.allowed = False


class ContextMenuDoes:
    def begin(self):
        self.items = []

    def do_append(self, item):
        self.items.append(item)

    def do_get_items(self):
        return list(self.items)

    def do_get_n_items(self):
        return len(self.items)

    def do_first(self):
        return self.items[0]

    def do_remove(self, item):
        self.items.remove(item)


class MenuItemDoes:
    @classmethod
    def _new(cls, call, action=None):
        i = cls()
        i.action = action
        return i

    def do_get_stock_action(self):
        return self.action or 0

    def do_is_separator(self):
        return self.action is None


class PrintDoes:
    @classmethod
    def _new(cls, call, view):
        p = cls()
        p.view, p.on = view, None
        return p

    def do_run_dialog(self, parent=None):
        self.on = parent


class SessionDoes:
    @classmethod
    def _new(cls, call, keep=None, cache=None):
        s = cls()
        s.keep, s.cache = keep, cache
        return s


class ContextDoes:
    @classmethod
    def _new(cls, call, store=None):
        c = cls()
        c.store = store
        return c

    def do_set_sandbox_enabled(self, on):
        self.sandbox = on

    def do_set_cache_model(self, model):
        self.keeps = model

    def do_set_spell_checking_languages(self, languages):
        self.spell = languages


class SettingsWebDoes:
    def do_set_user_agent_with_application_details(self, name, version):
        self.agent = "%s/%s" % (name, version)


class DownloadDoes:
    def do_set_destination(self, where):
        if required["Gtk"] == "3.0":
            assert where.startswith("file:///"), "WebKitGTK 4.1 wants an address"
        else:
            assert where.startswith("/"), "WebKitGTK 6.0 wants a path"
        self.where = where


class Download_:
    fails = None

    @staticmethod
    def of(view, uri, head, words):
        """The page downloads something."""
        d = space(web()).Download()
        d.where = None
        source = view._values.get("network-session") if required["Gtk"] == "4.0" else view._values.get("web-context")
        source.emit("download-started", d)
        m = re.search(r'filename="(.*?)"', head.get("Content-Disposition", ""))
        name = m[1] if m else unquote(urlsplit(uri).path.rsplit("/", 1)[-1])
        assert d.emit("decide-destination", name) is True and d.where

        def end():
            if Download_.fails:
                d.emit("failed", Error(Download_.fails[1], "WebKitDownloadError", Download_.fails[0]))
            else:
                with open(unquote(d.where[7:]) if d.where.startswith("file:") else d.where, "xb") as f:
                    f.write(words)
            d.emit("finished")  # also after it failed
        idle_add(end)
        return d


def downloads(view, name, words=b"x"):
    return Download_.of(view, "http://127.0.0.1/" + quote(name.replace("/", "")), {"Content-Disposition": 'attachment; filename="%s"' % name}, words)


# What the stand-in does itself, by class. (Settings is a name in both GTK and WebKitGTK.)
class SettingsBoth(SettingsDoes, SettingsWebDoes):
    pass


BEHAVES = {
    "Application": ApplicationDoes, "ActionMap": ActionMapDoes, "SimpleAction": SimpleActionDoes, "Menu": MenuDoes,
    "Display": DisplayDoes, "Monitor": MonitorDoes, "Screen": ScreenDoes, "RGBA": ColorDoes, "Settings": SettingsBoth, "CssProvider": CssDoes, "StyleContext": StyleDoes,
    "Widget": WidgetDoes, "Box": BoxDoes, "Label": LabelDoes, "Button": ButtonDoes, "Image": ButtonDoes, "MenuButton": WidgetDoes,
    "HeaderBar": HeaderDoes, "Entry": EntryDoes, "SearchEntry": EntryDoes, "Window": WindowDoes, "ApplicationWindow": WindowDoes,
    "MessageDialog": DialogDoes, "FileChooserNative": ChooserDoes, "EventControllerScroll": ScrollDoes, "DropControllerMotion": DropsDoes, "Drop": DropDoes, "FileList": FileListDoes,
    "WebView": WebViewDoes, "PolicyDecision": Decision, "NavigationPolicyDecision": Decision, "ResponsePolicyDecision": Decision,
    "NavigationAction": ActionDoes, "ScriptDialog": ScriptDialogDoes, "UserContentManager": ManagerDoes, "UserScript": ScriptDoes,
    "FindController": FindDoes, "FileChooserRequest": RequestDoes, "PermissionRequest": PermissionDoes, "ContextMenu": ContextMenuDoes,
    "ContextMenuItem": MenuItemDoes, "PrintOperation": PrintDoes, "NetworkSession": SessionDoes, "WebContext": ContextDoes, "Download": DownloadDoes,
}
special = {}
FUNCTIONS = {
    "set_prgname": lambda name: special.__setitem__("prgname", name),
    "set_application_name": lambda name: None,
    "set_program_class": lambda name: special.__setitem__("class", name),
    "get_language_names": lambda: ["en_US.UTF-8", "en_US", "en.UTF-8", "en", "C"],
    "get_user_special_dir": lambda which: special.get("downloads"),
    "filename_to_uri": lambda path, host=None: "file://" + quote(path),
    "bus_get_sync": lambda which, cancellable=None: Bus(),
    "get_major_version": lambda: 2, "get_minor_version": lambda: special.get("webkit", 52), "get_micro_version": lambda: 3,
}
EXTRA = {("GLib", "Error"): Error, ("GLib", "Variant"): Variant, ("GLib", "idle_add"): idle_add, ("GLib", "timeout_add"): timeout_add,
         ("Gio", "AppInfo"): AppInfo, ("Gio", "File"): File}


# ---------- for a test ----------


def of_class(name):
    """Every object of a class there is, in the order they were made."""
    return [m for m in made if type(m).__name__ == name]


def press(window, keys):
    """The person presses a key with a meaning: what the window does by it. Raises KeyError for one without."""
    app = window._values["application"]
    action = next(a for a, ks in app.accels.items() if keys in ks)
    window.actions[action.split(".", 1)[1]].emit("activate", None)


def choose(window, words):
    """The person picks something in the window's menu."""
    for section in window.bar.find("MenuButton")[0]._values["menu-model"].items:
        for item, action in section.items:
            if item == words:
                return window.actions[action.split(".", 1)[1]].emit("activate", None)
    raise KeyError(words)
