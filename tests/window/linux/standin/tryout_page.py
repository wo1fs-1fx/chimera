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


def run(view, script):
    for name, words in tryout.IN_PAGE.items():
        if script == words or name == "leave" and script.startswith(words.split("__THERE__")[0]):
            return PAGE[name](view, script)
    return None  # one of the window's own


def width(view, *rest):
    return str(int(1340 / view.get_zoom_level()))


def ask(view, *rest):
    """The page's confirm, confirm and prompt, each once the one before it is answered."""
    mark = re.search(r'const mark = "(\w+:)"', view._values["user-content-manager"].scripts[0].words)[1]
    left = [("confirm", "Delete this chat? It's gone then.", ""), ("confirm", "Again?", ""), ("prompt", "A new name:", "Old name")]
    waiting = []

    def go():
        if waiting and waiting[0].closed:
            d = waiting.pop()
            answers.append(d.text if d.kind == "prompt" else d.confirmed)
        if not waiting and left:
            kind, words, typed = left.pop(0)
            waiting.append(view.asks(kind, mark + words, typed))
        return bool(waiting)
    gi.timeout_add(20, go)
    return "ok"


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
    "answers": lambda *rest: json.dumps(answers, separators=(",", ":")),
    "chat asks": then(lambda view, script: view.asks("alert", "Chimera needs your password")),
    "chat": lambda *rest: "undefined undefined",
    "save": then(lambda view, script: gi.downloads(view, "a chat.md", b"from the page")),
    "file": then(lambda view, script: view.go(view.loaded + "file", clicked=True)),
    "outside": then(lambda view, script: view.opens("https://example.com/away")),
    "second": then(lambda view, script: view.opens(view.loaded + "second")),
    "leave": then(lambda view, script: view.go(re.search(r'"(http.*?)"', script)[1])),
    "where": lambda view, script: view.loaded,
    "width": width,
    "keep": lambda view, script: kept(view, "from last time"),
    "kept": lambda view, script: kept(view),
}
