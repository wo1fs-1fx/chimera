"""The page on_ubuntu.py shows, for its own test on a computer without WebKitGTK: what each thing it runs there
gives back, and does. The stand-in for WebKitGTK asks run() when STANDIN_PAGE names this file."""

import importlib.util
import json
import os
import re

import gi

spec = importlib.util.spec_from_file_location("on_ubuntu", os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "on_ubuntu.py"))
tryout = importlib.util.module_from_spec(spec)
spec.loader.exec_module(tryout)
answers = []
picks = []


def run(view, script):
    for name, words in tryout.IN_PAGE.items():
        if script == words or name == "leave" and script.startswith(words.split("__THERE__")[0]):
            return PAGE[name](view, script)
    if script == "document.getElementById('folder-attach').click()":
        view._values["user-content-manager"].hears(mark(view) + "folder")
        picks.append(view.picks())
    return None  # one of the window's own


def mark(view):
    return re.search(r'const mark = "(\w+:)"', view._values["user-content-manager"].scripts[0].words)[1]


def picked(view, *rest):
    """The files the page got, with the places the window put on them. Nothing until it has them."""
    if not picks or picks[-1].files is None:
        return ""
    places = json.loads("[%s]" % [s for s in view.ran if s.startswith("chimeraFolderPlaces(")][-1][len("chimeraFolderPlaces("):-1])[1]
    out = []
    for path, place in zip(picks[-1].files, places):
        with open(path) as f:
            words = f.read()
        out.append([place, len(words), words])
    return json.dumps(out, separators=(",", ":"))


def width(view, *rest):
    return str(int(1340 / view.get_zoom_level()))


def ask(view, *rest):
    """The page's confirm, confirm and prompt, each once the one before it is answered."""
    before = mark(view)
    left = [("confirm", "Delete this chat? It's gone then.", ""), ("confirm", "Again?", ""), ("prompt", "A new name:", "Old name")]
    waiting = []

    def go():
        if waiting and waiting[0].closed:
            d = waiting.pop()
            answers.append(d.text if d.kind == "prompt" else d.confirmed)
        if not waiting and left:
            kind, words, typed = left.pop(0)
            waiting.append(view.asks(kind, before + words, typed))
        return bool(waiting)
    gi.timeout_add(20, go)
    return "ok"


def asks_on(view, *rest):
    """A page in a chat that asks again as soon as it's answered: nothing else in the page runs meanwhile."""
    ends, waiting = len(view.ended_by), []
    tag = re.search(r'ask\("(\w+@)"', view._values["user-content-manager"].scripts[1].words)[1]
    view.answers[""] = gi.HANGS

    def go():
        if len(view.ended_by) > ends:
            return False
        if not waiting or waiting[-1].closed:
            waiting.append(view.asks("confirm", tag + view.loaded + "chat-page\nAgain?"))
        return True
    gi.timeout_add(20, go)


def kept(view, words=None):
    """What localStorage holds: with the rest the page keeps, in the folder the window gave it."""
    folder = view._values["network-session"].keep if "network-session" in view._values else view._values["web-context"].store._values["base-data-directory"]
    path = os.path.join(folder, "standin")
    if words is None:
        with open(path) as f:
            return f.read()
    os.makedirs(folder, exist_ok=True)
    with open(path, "w") as f:
        f.write(words)
    return "ok"


def then(do):
    return lambda view, script: (do(view, script), "ok")[1]


PAGE = {
    "about": lambda view, *rest: json.dumps([{"kind": "linux", "version": "test"}, int(width(view)), 860, 2, "a stand-in"]),
    "card": lambda *rest: "a stand-in's card",
    "kinds": lambda *rest: json.dumps({"WebM": True, "MP4": False, "MP3": True, "WAV": True}),
    "ask": ask,
    "answers": lambda *rest: json.dumps(answers if len(answers) == 3 else None, separators=(",", ":")),
    "chat asks": then(lambda view, script: view.asks("alert", "Chimera needs your password")),
    "chat": lambda *rest: "undefined undefined",
    "chat asks on": then(asks_on),
    "chat hangs": then(lambda view, script: view.hangs()),
    "held": lambda view, *rest: re.search(r'held: "(\w*)"', view.found)[1],
    "save": then(lambda view, script: gi.downloads(view, "a chat.md", b"from the page")),
    "file": then(lambda view, script: view.go(view.loaded + "file", clicked=True)),
    "picked": picked,
    "outside": then(lambda view, script: view.opens("https://example.com/away")),
    "second": then(lambda view, script: view.opens(view.loaded + "second")),
    "leave": then(lambda view, script: view.go(re.search(r'"(http.*?)"', script)[1])),
    "where": lambda view, script: view.loaded,
    "width": width,
    "keep": lambda view, script: kept(view, "from last time"),
    "kept": lambda view, script: kept(view),
}
