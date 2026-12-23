#!/usr/bin/env python3
"""Writes standin/gi/api.json: which classes, calls, properties and signals GTK 3 and 4 and WebKitGTK 4.1 and
6.0 really have, as Ubuntu 26.04's own files say. The stand-in for PyGObject (standin/gi) offers those and
nothing else, so a call the window program makes up, or gives too few or too many arguments, fails here
rather than on someone's computer.

    python3 -I make_api.py <folder with the .typelib files> <libwebkitgtk-6.0.so.4>

A class's row says what it comes from, its calls ("set_title(i)", "*new()Widget": a letter for each argument, what
it gives back, * for one that needs no object), its properties ("title:rw", ! for one that's only set as it's made)
and its signals ("close-request:0bool": how many arguments a handler gets after the object, what it answers).

On Ubuntu the first are in /usr/lib/x86_64-linux-gnu/girepository-1.0 (packages gir1.2-gtk-3.0, gir1.2-gtk-4.0,
gir1.2-webkit2-4.1 and their like), the second in /usr/lib/x86_64-linux-gnu (libwebkitgtk-6.0-4). WebKitGTK
6.0's own type library isn't in Ubuntu's desktop, so its calls are 4.1's, less the ones its library doesn't
have, with the few that differ written out below."""

import json
import os
import struct
import sys

TAGS = ("void", "bool", "int8", "uint8", "int16", "uint16", "int32", "uint32", "int64", "uint64", "float", "double",
        "gtype", "utf8", "filename", "array", "interface", "glist", "gslist", "ghash", "error", "unichar")

GTK = """Application ApplicationWindow Window HeaderBar MenuButton Button Label Image Box Overlay Spinner SearchEntry
Entry MessageDialog FileChooserNative CssProvider StyleContext Settings EventControllerKey Align Justification Orientation
MessageType ButtonsType ResponseType FileChooserAction IconSize PropagationPhase DropControllerMotion SelectionData EventControllerScroll EventControllerScrollFlags STYLE_PROVIDER_PRIORITY_APPLICATION"""
GDK = """Display Screen Monitor Window Drop FileList ScrollDirection ScrollUnit RGBA AppLaunchContext ModifierType WindowState KEY_Return KEY_KP_Enter set_program_class"""
WEB = """WebView WebContext CacheModel WebsiteDataManager Settings UserContentManager UserScript UserContentInjectedFrames
UserScriptInjectionTime JavascriptResult PolicyDecisionType NavigationPolicyDecision ResponsePolicyDecision
NavigationAction NavigationType URIRequest ScriptDialog ScriptDialogType FileChooserRequest PermissionRequest
PointerLockPermissionRequest ContextMenu ContextMenuItem ContextMenuAction FindController FindOptions LoadEvent
WebProcessTerminationReason PrintOperation Download HardwareAccelerationPolicy get_major_version
get_minor_version get_micro_version"""
WANTED = {
    "Gtk-3.0": GTK, "Gtk-4.0": GTK, "Gdk-3.0": GDK, "Gdk-4.0": GDK, "WebKit2-4.1": WEB,
    "Pango-1.0": "EllipsizeMode",
    "JavaScriptCore-4.1": "Value",
    "Gio-2.0": """Application ActionMap SimpleAction Menu AppInfo DBusConnection bus_get_sync BusType DBusCallFlags
ApplicationFlags File ListModel AsyncResult""",
    "GLib-2.0": """PRIORITY_DEFAULT set_prgname set_application_name get_language_names get_user_special_dir UserDirectory
filename_to_uri""",
}


# Interfaces with nothing in them the window has a use for.
LEFT_OUT = """Buildable ConstraintTarget Accessible AccessibleText AccessibleHypertext CellEditable Activatable
ShortcutManager AsyncInitable Initable""".split()


class Typelib:
    """A GObject type library: the file PyGObject reads to know what a library has."""

    def __init__(self, path):
        with open(path, "rb") as f:
            b = self.b = f.read()
        if b[:16] != b"GOBJ\nMETADATA\r\n\032":
            raise ValueError(path + " is no type library")
        head = "<BBHHHIIIIIIIII"
        self.count, self.directory = struct.unpack_from(head, b, 16)[3], struct.unpack_from(head, b, 16)[5]
        names = ("entry function callback signal vfunc arg property field value attribute constant error_domain signature "
                 "enum struct object interface union").split()
        self.size = dict(zip(names, struct.unpack_from("<18H", b, 16 + struct.calcsize(head))))
        self.entries = []
        for i in range(self.count):
            kind, local, name, at = struct.unpack_from("<HHII", b, self.directory + i * self.size["entry"])
            self.entries.append((kind, local & 1, self.words(name), at))

    def words(self, at):
        return self.b[at:self.b.index(b"\0", at)].decode() if at else ""

    def named(self, i):
        if i == 0:
            return ""
        kind, local, name, at = self.entries[i - 1]
        return name if local else self.words(at) + "." + name

    def type(self, at):
        v = struct.unpack_from("<I", self.b, at)[0]
        if v & 0xffffff == 0:
            return TAGS[v >> 27]
        name = TAGS[self.b[v] >> 3]
        if name == "interface":
            return self.named(struct.unpack_from("<H", self.b, v + 2)[0])
        if name == "array":
            flags, n = struct.unpack_from("<BH", self.b, v + 1)
            self.length = n if flags & 2 else None
        return name

    def call(self, at):
        """A signature: what it gives back, and a letter for each argument a Python program sees: i goes in, o comes
        out, m goes in and may be left out at the end (PyGObject allows that for those that can be NULL)."""
        n = struct.unpack_from("<H", self.b, at + 6)[0]
        self.length = None
        gives = self.type(at)
        args, hidden = [], {self.length}
        for i in range(n):
            a = at + self.size["signature"] + i * self.size["arg"]
            _, flags, closure, destroy, _ = struct.unpack_from("<IIbbH", self.b, a)
            self.length = None
            kind = self.type(a + 12)
            hidden.add(self.length)
            if destroy >= 0:
                hidden.add(destroy)
            data = closure >= 0 and kind == "void"  # a callback's own data: may be left out
            args.append("o" if flags & 2 and not flags & 1 else "m" if flags & 8 or data else "i")
        return gives, "".join(a for i, a in enumerate(args) if i not in hidden)

    def function(self, at):
        _, _, name, symbol, signature = struct.unpack_from("<HHIII", self.b, at)
        gives, args = self.call(signature)
        return self.words(name), {"args": args, "gives": gives, "static": bool(self.b[at + 16] & 1 or struct.unpack_from("<H", self.b, at + 2)[0] & 8),
                                  "symbol": self.words(symbol)}

    def functions(self, at, n):
        return dict(self.function(at + i * self.size["function"]) for i in range(n))

    def properties(self, at, n):
        out = {}
        for i in range(n):
            name, flags = struct.unpack_from("<II", self.b, at + i * self.size["property"])
            out[self.words(name)] = ("r" if flags & 2 else "") + ("w" if flags & 4 else "") + ("!" if flags & 16 else "")
        return out

    def signals(self, at, n):
        out = {}
        for i in range(n):
            _, _, name, _, signature = struct.unpack_from("<HHIII", self.b, at + i * self.size["signal"])
            gives, args = self.call(signature)
            out[self.words(name)] = [len(args), gives]
        return out

    def after_fields(self, at, n):
        for _ in range(n):
            at += self.size["field"] + (self.size["callback"] if self.b[at + 4] >> 2 & 1 else 0)
        return at

    def look(self, name):
        for kind, local, n, at in self.entries:
            if local and n == name:
                return self.read(kind, at)
        raise KeyError(name)

    def read(self, kind, at):
        b, size = self.b, self.size
        if kind == 1:
            return {"function": self.function(at)[1]}
        if kind in (3, 4):
            fields, methods = struct.unpack_from("<HH", b, at + 20)
            p = self.after_fields(at + size["struct"], fields)
            return {"from": [], "do": self.functions(p, methods), "has": {}, "says": {}}
        if kind in (5, 6):
            values, methods = struct.unpack_from("<HH", b, at + 16)
            p, out = at + size["enum"], {}
            for i in range(values):
                _, name, v = struct.unpack_from("<IIi", b, p + i * size["value"])
                out[self.words(name).upper()] = v
            return {"enum": out, "flags": kind == 6}
        if kind == 7:
            parent, _, faces, fields, props, methods, signals = struct.unpack_from("<7H", b, at + 16)
            p = at + size["object"]
            names = [self.named(parent)] + [self.named(x) for x in struct.unpack_from("<%dH" % faces, b, p)]
            p = self.after_fields(p + 2 * (faces + faces % 2), fields)
            has = self.properties(p, props)
            p += props * size["property"]
            do = self.functions(p, methods)
            return {"from": [n for n in names if n], "do": do, "has": has, "says": self.signals(p + methods * size["function"], signals)}
        if kind == 8:
            _, needs, props, methods, signals = struct.unpack_from("<5H", b, at + 16)
            p = at + size["interface"] + 2 * (needs + needs % 2)
            has = self.properties(p, props)
            p += props * size["property"]
            do = self.functions(p, methods)
            return {"from": [], "do": do, "has": has, "says": self.signals(p + methods * size["function"], signals)}
        if kind == 9:
            long, value = struct.unpack_from("<II", b, at + 12)
            return {"constant": int.from_bytes(b[value:value + long], "little")}
        raise ValueError("a type library entry of kind %d" % kind)


def gather(libraries):
    """What's wanted, and every class it comes from."""
    out = {}
    todo = [(ns, name) for ns in WANTED for name in WANTED[ns].split()]
    while todo:
        ns, name = todo.pop()
        if name in out.setdefault(ns, {}):
            continue
        try:
            e = out[ns][name] = libraries[ns].look(name)
        except KeyError:
            continue  # one of the two GTKs has it
        for i, parent in enumerate(e.get("from", [])):
            space, _, plain = parent.rpartition(".")
            if space in ("GObject", "Atk", "GLib") or plain in LEFT_OUT:
                e["from"][i] = ""
                continue
            where = ns if not space else next((k for k in libraries if k.startswith(space + "-") and (k[-3:] == ns[-3:] or space in ("Gio", "Gdk"))), None)
            if where is None:
                where = {"Gtk": "Gtk-3.0"}[space]
            e["from"][i] = where + " " + plain
            todo.append((where, plain))
        if "from" in e:
            e["from"] = [p for p in e["from"] if p]
    return out


def webkit6(four, library):
    """WebKitGTK 6.0's calls: 4.1's that its library has too, and the ones that are its own."""
    with open(library, "rb") as f:
        b = f.read()

    def there(name):
        return b.find(name.encode() + b"\0") >= 0

    out = {}
    for name, e in four.items():
        if "function" in e:
            if there(e["function"]["symbol"]):
                out[name] = e
            continue
        if "enum" in e:
            out[name] = json.loads(json.dumps(e))
            continue
        e = json.loads(json.dumps(e))
        e["do"] = {k: v for k, v in e["do"].items() if there(v["symbol"])}
        if not e["do"] and name not in ("PointerLockPermissionRequest", "WebViewBase"):
            continue
        e["has"] = {k: v for k, v in e["has"].items() if there(k)}
        e["says"] = {k: v for k, v in e["says"].items() if there(k)}
        e["from"] = [p.replace("WebKit2-4.1", "WebKit-6.0").replace("Gtk-3.0 Container", "Gtk-4.0 Widget") for p in e["from"]]
        out[name] = e
    out["HardwareAccelerationPolicy"] = {"enum": {"ALWAYS": 0, "NEVER": 1}, "flags": False}
    out["NetworkSession"] = {"from": [], "has": {}, "says": {"download-started": [1, "void"]}, "do": {
        "new": {"args": "mm", "gives": "NetworkSession", "static": True, "symbol": "webkit_network_session_new"}}}
    assert there("webkit_network_session_new") and there("download-started") and there("network-session")
    out["WebView"]["has"]["network-session"] = "rw!"
    out["WebView"]["says"]["context-menu"] = [2, "bool"]
    for name in ("register_script_message_handler", "unregister_script_message_handler"):
        out["UserContentManager"]["do"][name]["args"] = "im"
    for gone in ("website-data-manager",):
        out["WebContext"]["has"].pop(gone, None)
    return out


def main():
    folder, library = sys.argv[1:3]
    libraries = {ns: Typelib(os.path.join(folder, ns + ".typelib")) for ns in WANTED}
    all_ = gather(libraries)
    all_["WebKit-6.0"] = webkit6(all_["WebKit2-4.1"], library)
    all_["JavaScriptCore-6.0"] = json.loads(json.dumps(all_["JavaScriptCore-4.1"]))

    def call(name, f):
        return "%s%s(%s)%s" % ("*" if f["static"] else "", name, f["args"], "" if f["gives"] == "void" else f["gives"])

    lines = []
    for ns in sorted(all_):
        rows = []
        for name in sorted(all_[ns]):
            e = dict(all_[ns][name])
            if "function" in e:
                e["function"] = call(name, e["function"])
            if "do" in e:
                e["do"] = " ".join(call(n, f) for n, f in sorted(e["do"].items()))
                e["has"] = " ".join("%s:%s" % p for p in sorted(e["has"].items()))
                e["says"] = " ".join("%s:%d%s" % (n, k, "" if gives == "void" else gives) for n, (k, gives) in sorted(e["says"].items()))
                e = {k: v for k, v in e.items() if v}
            rows.append("  %s: %s" % (json.dumps(name), json.dumps(e, separators=(",", ":"))))
        lines.append("%s: {\n%s\n}" % (json.dumps(ns), ",\n".join(rows)))
    out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "standin", "gi", "api.json")
    with open(out, "w") as f:
        f.write("{\n" + ",\n".join(lines) + "\n}\n")
    print("%s: %d bytes, %s" % (out, os.path.getsize(out), ", ".join("%s %d" % (ns, len(all_[ns])) for ns in sorted(all_))))


if __name__ == "__main__":
    main()
