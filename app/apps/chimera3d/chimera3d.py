"""Chimera3D for Chimera: runs a few of its commands on a copy of a model, with no window. One JSON object comes in on
the standard input and one goes out (apps/README.md):

    {"action": "look", "file": "/a/crate.glb", "new": "/out/looks/crate-look.png"}
    {"action": "edit", "file": "/a/crate.glb", "commands": "size crate 2,1,1\\ncolor crate red", "new": "/out/crate-edited.glb"}
    {"action": "help", "commands": "decimate"}

The commands run one after another in a scene of this call's own. When one doesn't work nothing is kept, so a model
sends all of them again: a scene half changed is one more thing it would have to remember.
"""
import itertools
import json
import os
import re
import shutil
import subprocess
import sys

ASK = json.load(sys.stdin)
WORK = os.path.join(os.environ["TMPDIR"], "scene")
os.makedirs(WORK, exist_ok=True)

# Lines that this script writes itself, or that aren't a model's to give.
OWN = {"open", "import", "export", "save", "views", "render", "turntable"}
NOT = {"agent": "it would start another model", "models": "it downloads", "studio": "it opens a window"}
# The parts of its long list of commands that shape and paint a model.
PARTS = ("shape", "text", "edit", "mesh", "color")


def answer(ok, say="", **more):
    print(json.dumps({"ok": ok, "say" if ok else "error": say, **more}))
    sys.exit(0 if ok else 1)


def run(lines):
    """Runs command lines in Chimera3D: its answer to each, and the first that failed (None: all worked)."""
    steps = os.path.join(WORK, "steps.txt")
    with open(steps, "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")
    env = dict(os.environ, CHIMERA3D_DATA=os.path.join(WORK, "data"))
    p = subprocess.run([sys.executable, "-B", "-m", "chimera3d", "--json", "--scene", os.path.join(WORK, "scene.c3d"), "run", steps],
                       cwd=WORK, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    try:
        said = json.loads(p.stdout.decode("utf-8", "replace").strip().splitlines()[-1])
    except (ValueError, IndexError):
        answer(False, "Chimera3D stopped: " + p.stderr.decode("utf-8", "replace").strip()[-400:])
    results = said.get("results") or []
    bad = next((i for i, r in enumerate(results) if not r.get("ok")), None)
    return results, bad


def words(r):
    return re.sub(r"^error: ", "", str(r.get("message") or "")).strip()


def cleaned(text):
    """The commands as Chimera3D reads them, from the ways models write them down: in a code fence, numbered, with a
    dash or the program's name in front, in quotes."""
    if os.path.isfile(os.path.join(sys.path[0], os.path.basename(__file__))):
        del sys.path[0]  # this script's own folder, where the program's name stands for the script
    from chimera3d.registry import split_line, split_script

    def told(line):
        """A command's words, none when its quotes don't match."""
        try:
            return split_line(line)
        except Exception:
            return []

    lines, round_all = [], ""
    for line in text.strip().splitlines():
        line = line.strip()
        if line.startswith("```"):
            continue
        line = re.sub(r"^(?:\d+[.)]|[-*•$>])\s+", "", line).strip("`").strip()
        line = re.sub(r"^c3d\s+(?:do\s+)?", "", line)
        # No command begins with a quote: one there stands round the line, or round all of them. Any other belongs to
        # a command's own words.
        if line[:1] in ("'", '"'):
            if line[-1] == line[0] and told(line[1:-1]):
                line = line[1:-1]
            else:
                line, round_all = line[1:], line[0]
        elif round_all and line.endswith(round_all) and not told(line):
            line, round_all = line[:-1], ""
        lines.append(line)
    # Cut up as Chimera3D does it itself, until that changes nothing more: what's looked at here is what will run.
    while True:
        parts = split_script("\n".join(lines))
        if parts == lines:
            break
        lines = parts
    out, left = [], []
    for line in lines:
        first = (told(line) or [""])[0].lower()
        if first in NOT:
            answer(False, "%s can't be used here: %s. Leave it out." % (first, NOT[first]))
        if first in OWN:
            left.append(first)
        else:
            out.append(line)
    return out, left


def scene_name(path):
    """A model's own name as one a command can hold: Chimera3D calls the model by its file's."""
    stem, ext = os.path.splitext(os.path.basename(path))
    stem = re.sub(r"[^A-Za-z0-9_-]+", "_", stem).strip("_-") or "model"
    return stem + ext.lower()


def brought():
    """The model's copy in the scene's own folder, with the materials and pictures an .obj names, and the command
    that opens it."""
    name = scene_name(ASK["file"])
    shutil.copyfile(ASK["file"], os.path.join(WORK, name))
    for rel in ASK.get("beside") or []:
        there = os.path.join(WORK, rel)
        if not os.path.exists(there):
            os.makedirs(os.path.dirname(there), exist_ok=True)
            shutil.copyfile(os.path.join(os.path.dirname(ASK["file"]), rel), there)
    return "open ./" + name


def lacks():
    """What there is to say of an .obj whose colours are in a file that isn't there."""
    if not ASK.get("file", "").lower().endswith(".obj") or ASK.get("beside"):
        return []
    with open(ASK["file"], encoding="utf-8", errors="replace") as f:
        named = any(line.startswith("mtllib") for line in itertools.islice(f, 5000))
    return ["The file with its materials isn't beside it, so its colours are missing."] if named else []


action = ASK.get("action")
if action == "help":
    about = (ASK.get("commands") or "").split()
    results, bad = run(["help " + about[0] if about else "help"])
    said = words(results[0]) if results else ""
    if bad is not None:
        answer(False, said)
    if not about:
        kept, on = [], False
        for line in said.splitlines():
            m = re.match(r"\[(\w+)\]", line)
            if m:
                on = m.group(1) in PARTS
            if on or line.startswith("c3d "):
                kept.append(line)
        said = "\n".join(kept) + "\nhelp with a command's name in commands says more of it."
    answer(True, said)

if action == "look":
    results, bad = run([brought(), "info", "views ./look.png"])
    if bad is not None:
        answer(False, words(results[bad]))
    os.replace(os.path.join(WORK, "look.png"), ASK["new"])
    answer(True, words(results[1]), notes=lacks())

lines, left = cleaned(ASK["commands"])
if not lines:
    answer(False, "There was no command in it to run. help lists them.")
start = [brought()] if ASK.get("file") else ["new"]
results, bad = run(start + lines + ["info", "views ./look.png", "export ./model.glb web"])
if bad is not None:
    n = bad - len(start)
    if 0 <= n < len(lines):
        answer(False, "line %d, \"%s\": %s" % (n + 1, lines[n], words(results[bad])), next="Nothing was saved. Put that line right and send all of them again.")
    answer(False, words(results[bad]))
os.replace(os.path.join(WORK, "model.glb"), ASK["new"])
looks = os.path.join(ASK["out"], "looks")
os.makedirs(looks, exist_ok=True)
os.replace(os.path.join(WORK, "look.png"), os.path.join(looks, os.path.splitext(os.path.basename(ASK["new"]))[0] + ".png"))
did = [words(r).splitlines()[0] for r in results[len(start):len(start) + len(lines)]]
notes = ["%s was left out: the model is opened and saved without it." % ", ".join(sorted(set(left)))] if left else []
answer(True, "\n".join(did[-12:]) + "\nNow: " + words(results[len(start) + len(lines)]), notes=notes + lacks())
