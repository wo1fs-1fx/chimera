"""The study's copy of the machine kit (tests/blender-machines): every file as it is, except that kit.py
takes name="..." on any k.<call> and keeps it with the part's facts ("label"), so a part keeps the
build's own name from round to round. The visual memory knows parts by name, as it knows a .blend's
objects: without names the kit's parts would be block_3, block_4, and one block added in the middle
would rename every block after it.

    python3 kitcopy.py <folder>      # writes the kit there (render.py, check.py and the rest beside it)

check.py reads the same facts as before (it never looks at "label"), so a build's problems and score
are the kit's own."""
import os, shutil, sys

HERE = os.path.dirname(os.path.abspath(__file__))
KIT = os.path.normpath(os.path.join(HERE, "..", "..", "blender-machines"))
FILES = ["kit.py", "backdrop.py", "render.py", "check.py", "spec.py", "prompts.py", "example.py"]

PATCHES = [
    # The part decorator takes the name before the call runs (no call has a name parameter of its own,
    # so it would land in **extra and be warned about as ignored).
    ("""        line = build_line()
        outer = self._part is None
        if outer:
            self._part = {"name": fn.__name__, "line": line, "objects": [], "facts": {}}
""",
     """        line = build_line()
        outer = self._part is None
        label = kwargs.pop("name", None)
        if outer:
            self._part = {"name": fn.__name__, "line": line, "objects": [], "facts": {},
                          "label": None if label is None else str(label)}
"""),
    ("""        self.name, self.line, self.facts = record["name"], record["line"], record["facts"]
""",
     """        self.name, self.line, self.facts = record["name"], record["line"], record["facts"]
        self.label = record.get("label")
"""),
    ("""        out.update({k: round(v, 2) if isinstance(v, float) else v for k, v in s.facts.items()})
        return out
""",
     """        out.update({k: round(v, 2) if isinstance(v, float) else v for k, v in s.facts.items()})
        if s.label:
            out["label"] = s.label
        return out
"""),
]


def write(dst):
    os.makedirs(dst, exist_ok=True)
    for name in FILES:
        shutil.copy(os.path.join(KIT, name), os.path.join(dst, name))
    path = os.path.join(dst, "kit.py")
    src = open(path).read()
    for old, new in PATCHES:
        if src.count(old) != 1:
            raise SystemExit("kit.py changed: a patch's anchor isn't there once:\n" + old)
        src = src.replace(old, new)
    with open(path, "w") as f:
        f.write(src)
    return dst


if __name__ == "__main__":
    print(write(sys.argv[1]))
