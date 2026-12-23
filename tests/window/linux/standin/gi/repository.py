"""gi.repository, as `from gi.repository import Gtk` finds it: see __init__.py."""
import gi


def __getattr__(name):
    if name.startswith("__"):
        raise AttributeError(name)
    return gi.space(name)
