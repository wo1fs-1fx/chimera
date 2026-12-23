"""ChimeraMX for Chimera: what a song is made of, the looks there are, and a visualizer of a song, with no window.
It runs in the app's own Python. One JSON object comes in on the standard input and one goes out (apps/README.md):

    {"action": "facts", "song": "/a/song.wav"}
    {"action": "looks", "look": "tunnel"}
    {"action": "make", "song": "/a/song.wav", "look": "Glitch Tunnel", "new": "/out/song-visualizer.blend"}

A song is listened to by the app's own analysis, a program of its own. The looks are the app's too: it's started
without a window for them, with this same file as what it runs (inside() below).
"""
import glob
import json
import os
import re
import subprocess
import sys

NO_WINDOW = "--chimera-inside"  # what this file is given when the app runs it


def answer(ok, say="", **more):
    print(json.dumps({"ok": ok, "say" if ok else "error": say, **more}), flush=True)
    sys.exit(0 if ok else 1)


def progress(fraction, message):
    print(json.dumps({"event": "progress", "fraction": fraction, "message": message}), file=sys.stderr, flush=True)


def inside(job):
    """In the app, with no window: finds looks, or puts one on an analysed song and saves it with a picture."""
    sys.path.insert(0, job["kit"])
    out = {}
    try:
        import mixxer_kit as mk
        words = " ".join((job.get("look") or "").lower().split())
        # The one by that name first, then those with the words in their name, then those told of in them.
        found = sorted(mk.presets(words, limit=1000)["presets"], key=lambda p: (p["label"].lower() != words, words not in p["label"].lower()))
        if job["action"] == "looks":
            out = {"looks": found}
        elif not found:
            out = {"error": "There's no look called \"%s\". Call looks with one word of it to see some." % words}
        else:
            mk.open_song_folder(job["folder"])
            look = found[0]
            mk.put_on(look["key"])
            mk.goto(frame=mk.moments().get("first_drop") or 1)
            mk.shot(job["picture"], percent=50)
            mk.save_project(job["blend"])
            out = {"look": look, "others": [p["label"] for p in found[1:6]]}
    except Exception as e:
        out = {"error": "ChimeraMX stopped: %s" % (str(e) or repr(e))}
    with open(job["answer"], "w", encoding="utf-8") as f:
        json.dump(out, f)


if NO_WINDOW in sys.argv:
    with open(sys.argv[sys.argv.index(NO_WINDOW) + 1], encoding="utf-8") as f:
        inside(json.load(f))
    sys.exit(0)

ASK = json.load(sys.stdin)
APP, TMP = ASK["app"], os.environ["TMPDIR"]
RES = os.path.join(APP, "Contents", "Resources")


def one(pattern):
    found = glob.glob(os.path.join(glob.escape(RES), pattern))
    if not found:
        answer(False, "This ChimeraMX is built another way than Chimera knows.")
    return found[0]


def listen():
    """The song's analysis, in a folder of its own: the app's way of keeping a song."""
    folder = os.path.join(TMP, "song")
    os.makedirs(folder, exist_ok=True)
    runtime = os.path.join(RES, "mixxer_runtime")
    name = os.path.splitext(os.path.basename(ASK["song"]))[0]
    job = {"inputs": [{"path": ASK["song"], "role": "MIX", "use": True}], "out_dir": folder, "status": os.path.join(folder, "status.json"),
           "fps": 24, "separate": False, "song_name": name, "sep_site": os.path.join(runtime, "site"),
           "beats_site": os.path.join(runtime, "site_beats"), "torch_home": os.path.join(runtime, "torch_home")}
    with open(os.path.join(TMP, "listen.json"), "w", encoding="utf-8") as f:
        json.dump(job, f)
    progress(0.1, "listening to " + name)
    p = subprocess.run([sys.executable, "-B", "-s", "-E", one("*/scripts/startup/bl_app_templates_system/ChimeraMX/src/mixxer/engine/pipeline.py"),
                        os.path.join(TMP, "listen.json")], stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    try:
        with open(job["status"], encoding="utf-8") as f:
            status = json.load(f)
    except (OSError, ValueError):
        status = {"error": p.stderr.decode("utf-8", "replace").strip()[-300:] or "it stopped"}
    if p.returncode or status.get("error"):
        answer(False, "ChimeraMX couldn't listen to %s: %s" % (os.path.basename(ASK["song"]), status.get("error") or status.get("message") or "it stopped"))
    return folder


def in_app(**job):
    job.update(action=ASK["action"], look=ASK.get("look"), kit=os.path.join(APP, "..", "agent"), answer=os.path.join(TMP, "answer.json"))
    with open(os.path.join(TMP, "job.json"), "w", encoding="utf-8") as f:
        json.dump(job, f)
    p = subprocess.run([os.path.join(APP, "Contents", "MacOS", "Mixxer"), "--app-template", "ChimeraMX", "-b", "--python", os.path.abspath(__file__),
                        "--", NO_WINDOW, os.path.join(TMP, "job.json")], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    try:
        with open(job["answer"], encoding="utf-8") as f:
            out = json.load(f)
    except (OSError, ValueError):
        answer(False, "ChimeraMX ended early: " + p.stdout.decode("utf-8", "replace").strip()[-400:])
    if out.get("error"):
        answer(False, out["error"])
    return out


def short(words):
    """What a look is, in a line: to the end of its first part, or of a word."""
    words = re.split(r"[:;.] ", words)[0]
    return words if len(words) <= 100 else words[:100].rsplit(" ", 1)[0]


def clock(s):
    return "%d:%04.1f" % (s // 60, s % 60)


if ASK["action"] == "facts":
    with open(os.path.join(listen(), "analysis.json"), encoding="utf-8") as f:
        a = json.load(f)
    say = ["%s long, %.0f BPM, %s (by ear: a guess), %.1f LUFS." % (clock(a["duration"]), a["beats"]["bpm"], a["key"]["name"], a["loudness"]["integrated"])]
    for s in a.get("sections") or []:
        say.append("%s-%s %s%s" % (clock(s["start"]), clock(s["end"]), s.get("label") or "part", ", a drop" if s.get("drop_start") else ""))
    answer(True, "\n".join(say))

if ASK["action"] == "looks":
    out = in_app()
    if not out["looks"]:
        answer(False, "No look has \"%s\" in it. Try one plain word, like %s." % (ASK["look"], "tunnel, city or water"))
    say = ["%s: %s" % (p["label"], short(p["what"])) for p in out["looks"][:12]]
    if len(out["looks"]) > 12:
        say.append("and %d more: a word in look finds others." % (len(out["looks"]) - 12))
    answer(True, "\n".join(say))

folder = listen()
progress(0.4, "putting the look on")
looks = os.path.join(ASK["out"], "looks")
os.makedirs(looks, exist_ok=True)
stem = os.path.splitext(os.path.basename(ASK["new"]))[0]
out = in_app(folder=folder, blend=ASK["new"], picture=os.path.join(looks, stem + ".png"))
others = " Others like it: %s." % ", ".join(out["others"]) if out["others"] else ""
answer(True, "Made a visualizer with the look %s.%s" % (out["look"]["label"], others), next="Opened in ChimeraMX, it can be changed and rendered.")
