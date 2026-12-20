#!/usr/bin/env python3
"""Mixxer Head for Chimera, built into Chimera (app/heads/mixxer): Mixxer's jobs for one of your songs, on a Mac.

Mixxer is called chimeraMX since its version 57. The Head, and most names inside the app, are still Mixxer. Chimera
installs this Head by itself on a Mac with the chimeraMX folder (its agent/toolkit) and the app built from it.
The words of a request pick one job for a song named in them:

  video      an audio-reactive music visualizer (MP4 with the song) and a moving preview picture of it
  still      one frame as a picture: a poster, an album cover, a wallpaper, a thumbnail
  analysis   the song measured: length, tempo, key, loudness, sections, drops (and a report)
  beats      its beat grid: CSV, a MIDI tempo map, Audacity labels or JSON
  envelopes  per-frame curves (kick, snare, bass, energy ...) as JSON, for pages and games
  stems      its stems (vocals, drums, bass, other ...) or an instrumental, as AAC (.m4a) files

Each job is one or two calls of the `mixxer` toolkit (agent/toolkit/mixxer in the chimeraMX folder; MIXXER_TOOLS.md
there says what it does) with --home in this Head's cache, so nothing of the person's own Mixxer is written: Mixxer's
analyses, renders and settings land there, with their Mixxer runtime (stem splitter, beat tracker, weights) linked in
to be read.

The sandbox: Chimera runs this Head under sandbox-exec with "network": "local-ports": no internet; the home folder
hidden except the folders --probe names; writes only to the run's folder, this Head's cache and the temp folders; and
on this Mac only two ports: the run's own (CHIMERA_PORT, where the Mixxer this run opens listens) and Ollama's 11434
(the toolkit's search by meaning). Chimera's own ports, every other Mixxer or Blender door and Unix sockets are
refused, so a Mixxer started by someone else can't be driven from here.

Input: {"request": "the words", "image": {"name": "song.wav", "data_base64": "..."}}. "image" is what Chimera calls
an attached file; a chat attaches only pictures, so there the song is named in the words and looked up in Mixxer's
Demo folder and the folders in song-folders.txt. Python's standard library only (Python 3.9 and newer).
"""
import base64
import fcntl
import glob
import hashlib
import json
import os
import re
import shutil
import signal
import struct
import subprocess
import sys
import threading
import time
import zlib

HOME = os.path.expanduser("~")
HEAD = os.path.dirname(os.path.abspath(__file__))
AUDIO_EXTS = (".wav", ".mp3", ".aif", ".aiff", ".aifc", ".flac", ".m4a", ".ogg")
FPS = 24.0                     # Mixxer's projects
CLIP_SECONDS = 20.0            # the default video: this long...
LEAD_SECONDS = 5.0             # ...starting this long before the first drop
# Seconds a frame on an M4 Pro, by quality (a busy preset takes longer): only to cut a long request to Chimera's
# 2 hours before it starts. Other sizes scale with their pixels.
SECONDS_PER_FRAME = {"draft": 0.9, "hd": 2.0, "4k": 6.0}
DRAFT_PIXELS = 960 * 540
CHUNK_FRAMES, CHUNK_START = 240, 25.0          # a render starts a fresh Mixxer every 240 frames
JOB_LIMIT = 7200               # plugin.json's timeout_s
FILE_MAX = 31 * 1024 * 1024    # Chimera carries files up to 32 MB...
STEP_MAX = 62 * 1024 * 1024    # ...and 64 MB a step
# The moving preview: a silent loop of the video around the drop as an animated PNG, which plays in a chat.
LOOP_SECONDS, LOOP_FPS, LOOP_WIDTH = 8.0, 12.0, 480
LOOP_MAX = 8 * 1024 * 1024
PNG_SIG, PNG_END = b"\x89PNG\r\n\x1a\n", b"\x00\x00\x00\x00IEND\xaeB`\x82"
REAL_DIRECTOR_CACHE = os.path.join(HOME, "Library", "Caches", "Mixxer", "director")
DEFAULT_LOOK = "moody atmospheric glow"
LOG = []
T0 = time.time()


class JobError(Exception):
    def __init__(self, msg, retryable=False, code=1):
        Exception.__init__(self, msg)
        self.retryable, self.code = retryable, code


class Stopped(BaseException):      # Chimera's stop: never swallowed by an "except Exception"
    pass


def note(msg):
    LOG.append("%s %s" % (time.strftime("%H:%M:%S"), msg))


LAST = {"at": 0.0, "fraction": 0.0}


def progress(fraction, message):
    fraction = round(max(0.0, min(1.0, fraction)), 4)
    LAST.update(at=time.time(), fraction=fraction)
    note("%3.0f%% %s" % (fraction * 100, message))
    sys.stderr.write(json.dumps({"event": "progress", "fraction": fraction, "message": message}) + "\n")
    sys.stderr.flush()


def clock(s):
    s = int(max(0, s))
    return "%dm%02ds" % (s // 60, s % 60) if s >= 60 else "%ds" % s


def mmss(s):
    s = int(round(max(0.0, s)))
    return "%d:%02d" % (s // 60, s % 60)


def mb(n):
    return "%.1f MB" % (n / 1e6) if n < 10e6 else "%.0f MB" % (n / 1e6)


# ------------------------------------------------------------------------------------------------ finding chimeraMX
# The folder and the app, by their names since version 57 and then the ones before. A clone of the repository is called
# chimeraMX, its zip from GitHub unpacks as chimeraMX-main. Inside, the app's program is still Contents/MacOS/Mixxer,
# and its folders in Library, Movies and Music are still called Mixxer.
# Chimera looks in the same places (app/heads_builtin.go) before it installs this Head.
FOLDERS = ("chimeraMX", "chimeraMX-main", "Mixxer")
APPS = ("ChimeraMX.app", "Mixxer.app")
PLACES = ("~/Desktop", "~", "~/Documents", "~/Developer")
GITHUB = "https://github.com/wo1fs-1fx/chimeraMX"


def mixxer_folders():
    """Where the chimeraMX folder may be: $MIXXER_HOME, then every place under each name, the new ones first."""
    dirs = [os.environ.get("MIXXER_HOME")] + [os.path.join(p, n) for n in FOLDERS for p in PLACES]
    return [os.path.abspath(os.path.expanduser(d)) for d in dirs if d]


def mixxer_home():
    """The chimeraMX folder with the toolkit: agent/toolkit/mixxer, the Demo song, often the app too."""
    for d in mixxer_folders():
        if os.path.isfile(os.path.join(d, "agent", "toolkit", "mixxer")) and \
                os.path.isfile(os.path.join(d, "agent", "toolkit", "toolkit.py")):
            return d
    return None


def without_toolkit():
    """A chimeraMX folder that is here but has no toolkit (the app can be built from it, this Head can't use it)."""
    for d in mixxer_folders():
        if os.path.isfile(os.path.join(d, "build", "build_app.py")):
            return d
    return None


def mixxer_app(home):
    """The built app, in the chimeraMX folder, /Applications or ~/Applications: the new name in all three first."""
    places = [p for p in (home, "/Applications", "~/Applications") if p]
    for a in [os.environ.get("MIXXER_APP")] + [os.path.join(p, n) for n in APPS for p in places]:
        if a:
            a = os.path.abspath(os.path.expanduser(a))
            if os.path.isfile(os.path.join(a, "Contents", "MacOS", "Mixxer")):
                return a
    return None


def tilde(path):
    """A path with ~ for the home folder: what --probe says is missing goes to every computer in the network."""
    h = HOME.rstrip(os.sep)
    return "~" + path[len(h):] if h and path.startswith(h + os.sep) else path


def mixxer_python(app):
    for p in sorted(glob.glob(os.path.join(app, "Contents", "Resources", "*", "python", "bin", "python3.*"))):
        if not p.endswith("-config") and os.access(p, os.X_OK):
            return p
    return None


def runtime_dir():
    d = os.path.join(HOME, "Library", "Application Support", "Mixxer", "runtime")
    return d if os.path.isdir(d) else None


def song_folders(home, check=True):
    """Mixxer's Demo folder, then the folders in song-folders.txt (beside this file; Chimera keeps your edits)."""
    out = []
    if home and os.path.isdir(os.path.join(home, "Demo")):
        out.append(os.path.join(home, "Demo"))
    try:
        with open(os.path.join(HEAD, "song-folders.txt"), encoding="utf-8") as f:
            lines = f.read().splitlines()
    except OSError:
        lines = ["~/Music", "~/Downloads"]
    for ln in lines:
        ln = ln.strip()
        if not ln or ln.startswith("#"):
            continue
        d = os.path.abspath(os.path.expanduser(ln))
        if d not in out and (not check or os.path.isdir(d)):
            out.append(d)
    return out


def probe():
    missing = []
    home = mixxer_home()
    folder = home or without_toolkit()
    app = mixxer_app(folder)
    if not folder:
        missing.append("chimeraMX (called Mixxer before its version 57) isn't in your Desktop, home, Documents or "
                       "Developer folder: put a copy that has its toolkit (agent/toolkit) in one of them, from %s, or "
                       "set MIXXER_HOME" % GITHUB)
    elif not home:
        missing.append("%s has no toolkit (agent/toolkit/mixxer), which this Head runs: get a version of chimeraMX "
                       "that has one, or set MIXXER_HOME to a folder that does" % tilde(folder))
    if not app:
        missing.append("ChimeraMX.app isn't built: run python3 build/build_app.py in %s, or set MIXXER_APP"
                       % (tilde(folder) if folder else "the chimeraMX folder"))
    elif not mixxer_python(app):
        missing.append("%s has no Python of its own (Contents/Resources/*/python): build it again" % tilde(app))
    # Song folders aren't looked into here: listing Downloads from a probe would make macOS ask about it every time.
    reads = [home, app, runtime_dir(), REAL_DIRECTOR_CACHE] + song_folders(home, check=False)
    keep = []
    for r in reads:
        if r and os.path.isabs(r):
            for q in (r, os.path.realpath(r)):
                if q not in keep:
                    keep.append(q)
    caps = ["music-visualizer", "audio-to-video", "audio-analysis", "beat-grid", "audio-envelopes", "stems"]
    return {"have": not missing, "caps": caps if not missing else [], "missing": missing, "sandbox": {"read": keep}}


# ------------------------------------------------------------------------------------------------ the song
def sniff_audio(data):
    h = data[:16]
    if h[:4] == b"RIFF" and h[8:12] == b"WAVE":
        return ".wav"
    if h[:4] == b"FORM" and h[8:12] in (b"AIFF", b"AIFC"):
        return ".aiff" if h[8:12] == b"AIFF" else ".aifc"
    if h[:4] == b"fLaC":
        return ".flac"
    if h[:4] == b"OggS":
        return ".ogg"
    if h[4:8] == b"ftyp":
        return ".m4a"
    if h[:3] == b"ID3" or (len(h) > 1 and h[0] == 0xFF and (h[1] & 0xE0) == 0xE0):
        return ".mp3"
    return None


def safe_name(s, n=100):
    s = re.sub(r'[\\/:*?"<>|\x00-\x1f]+', "_", str(s or "")).strip(" ._")
    return s[:n].strip(" ._")


def save_song(att, cache):
    """An attached song, kept in the cache by its contents, so the same song again reuses Mixxer's analysis."""
    try:
        data = base64.b64decode(att.get("data_base64") or "")
    except Exception:
        raise JobError("The attached file didn't arrive in one piece.", code=2)
    ext = sniff_audio(data)
    if not ext:
        raise JobError("The attached file isn't a song this Head can read: send a WAV, MP3, AIFF, FLAC, M4A or OGG "
                       "file.", code=2)
    stem = safe_name(os.path.splitext(os.path.basename(att.get("name") or ""))[0]) or "song"
    d = os.path.join(cache, "songs", hashlib.sha256(data).hexdigest()[:16])
    os.makedirs(d, exist_ok=True)
    path = os.path.join(d, stem + ext)
    if not (os.path.isfile(path) and os.path.getsize(path) == len(data)):
        with open(path + ".part", "wb") as f:
            f.write(data)
        os.replace(path + ".part", path)
    os.utime(d, None)
    return path


WORD = re.compile(r"[a-z0-9]+")
# Words that don't name a song (in a phrase like "the stems of my new song Wraith").
FILLER = set("""a an the my our your his her their this that these those its new latest old song songs track tracks
tune tunes music audio file mp3 wav called named titled visualizer visualiser visualizers visuals video videos clip
some please me us make give render whole full entire complete hd draft 4k seconds second secs sec minutes minute
mins min first last part of for to from with and in on at by it what whats what's is are how fast slow loud long
tempo bpm key keys chord chords loudness sections section structure drop drops analysis analyse analyze analysed
analyzed report beat beats bar bars grid map midi csv json audacity labels envelope envelopes curves stem stems
vocals vocal drums bass other instrumental karaoke acapella still poster picture image cover album art artwork
wallpaper thumbnail banner frame mixxer chimeramx""".split())


def words(s):
    return WORD.findall(str(s).lower())


def list_songs(folders):
    """Audio files in the folders (five levels down, so the Music app's Artist/Album folders count)."""
    found, budget = [], [60000]

    def walk(d, depth):
        try:
            entries = list(os.scandir(d))
        except OSError:
            return
        for e in entries:
            budget[0] -= 1
            if budget[0] <= 0:
                return
            n = e.name.lower()
            if n.startswith("."):
                continue
            try:
                if e.is_dir(follow_symlinks=False):
                    if depth <= 0 or n in ("stems", "node_modules", "audio music apps") or \
                            n.endswith((".app", ".logicx", ".band", ".photoslibrary", ".musiclibrary", ".bundle")):
                        continue
                    if os.path.isfile(os.path.join(e.path, "analysis.json")):    # a song Mixxer analysed: stems
                        continue
                    walk(e.path, depth - 1)
                elif n.endswith(AUDIO_EXTS) and e.is_file():
                    found.append(e.path)
            except OSError:
                continue

    for f in folders:
        walk(f, 5)
    return found


def songlike(path, folders):
    """How much a file looks like a song rather than a sound effect: its size (a song is megabytes, a sound effect
    kilobytes), the folder's place in the list (Mixxer's Demo first) and how deep it sits."""
    try:
        size = os.path.getsize(path)
        mtime = os.path.getmtime(path)
    except OSError:
        size, mtime = 0, 0
    rank = next((i for i, f in enumerate(folders) if path.startswith(f.rstrip(os.sep) + os.sep)), len(folders))
    return (size >= 1500000, -rank, -path.count(os.sep), mtime)


def name_parts(path):
    stem = os.path.splitext(os.path.basename(path))[0].lower()
    segs = [set(words(p)) for p in re.split(r"\s+[-–—]\s+|[()\[\]_]", stem) if words(p)]
    return segs or [set(words(stem))], set(words(stem))


def phrases(text):
    """Bits of the words that may name the song: in quotes, or after 'for', 'of', 'called', 'song' ..."""
    out = [m.group(1) for m in re.finditer(r'["“”«»]([^"“”«»]{1,100})["“”«»]', text)]
    for m in re.finditer(r"(?i)\b(?:for|of|to|from|on|called|named|titled|song|track|tune)\s+(.{1,100}?)"
                         r"(?=\s+(?:with|in|using|but|that|which|where|plus|please|at|as|is|into|and\s+(?:make|add|give|"
                         r"use|put|then))\b|[,.;:!?\n]|$)", text):
        out.append(m.group(1))
    return out


def pick_best(scored):
    if not scored:
        return None
    scored.sort(key=lambda x: x[0], reverse=True)
    return scored[0][1]


def find_song(text, folders):
    """The audio file the words name, from a path or by its name. Returns (path, the words that named it), or
    (None, every song file seen)."""
    for m in re.finditer(r"((?:~|/Users/[^/\s]+|/Volumes)/[^\n\"“”]+?\.(?:wav|mp3|aiff?|aifc|flac|m4a|ogg))"
                         r"\b", text, re.I):
        p = os.path.realpath(os.path.expanduser(m.group(1)))
        inside = any(p == f or p.startswith(os.path.realpath(f) + os.sep) for f in folders)
        if not inside:
            raise JobError("%s isn't in a folder this Head may read songs from (Mixxer's Demo folder and the ones in "
                           "song-folders.txt in the Head's folder). Move it into one of them." % m.group(1), code=2)
        if not os.path.isfile(p):
            raise JobError("There's no song at %s." % m.group(1), code=2)
        return p, [m.group(1)]
    # One folder at a time, stopping at the first that has it: Downloads and Desktop are folders macOS asks the
    # person about (Files and Folders) the first time an app reads them, and the read waits for the answer.
    files = []
    for folder in folders:
        files += list_songs([folder])
        hit = match_song(text, files, folders)
        if hit:
            return hit
    return None, files


def match_song(text, files, folders):
    for ph in phrases(text):
        want = set(w for w in words(ph) if w not in FILLER)
        if not want or not any(len(w) >= 3 and not w.isdigit() for w in want):
            continue
        scored = []
        for f in files:
            segs, every = name_parts(f)
            if want <= every:
                cover = max(len(want & s) / float(len(s)) for s in segs)
                like = songlike(f, folders)
                scored.append(((len(want), like[0], cover >= 0.99, like[1:], cover, -len(every)), f))
        best = pick_best(scored)
        if best:
            return best, [ph]
    # No phrase named one: a file whose name (or one part of it, like "Wraith" in "Wraith - wo1fs") the words cover.
    req = set(w for w in words(text) if w not in FILLER)
    scored = []
    for f in files:
        segs, every = name_parts(f)
        hit = req & every
        if not hit or max(len(w) for w in hit) < 4:
            continue
        cover = max(len(hit & s) / float(len(s)) for s in segs)
        if cover >= 0.6:
            like = songlike(f, folders)
            scored.append(((len(hit), like[0], cover >= 0.99, like[1:], cover, -len(every)), f))
    best = pick_best(scored)
    if best:
        segs, every = name_parts(best)
        return best, sorted(req & every)
    return None


# ------------------------------------------------------------------------------------------------ which job
# Words that say a job outright count 3, words that hint at one count 1; the most points win, ties going to the job
# earlier in JOB_ORDER (a file asked for by name over a video). No job words at all: a video, the words being its look.
STRONG = {
    "stems": r"\b(?:stems?|acapp?ellas?|a\s+capp?ella|instrumentals?|karaoke|backing\s+tracks?|vocals?\s+only|"
             r"only\s+the\s+vocals|without\s+(?:the\s+)?vocals|no\s+vocals|isolat\w*\s+(?:the\s+)?(?:vocals?|drums|bass)|"
             r"(?:split|separat\w*|extract\w*)\b[^.?!]{0,40}\b(?:vocals?|drums|bass|parts|instruments|tracks))\b",
    "envelopes": r"\b(?:envelopes?|curves?|per[- ]frame|frame[- ]by[- ]frame|amplitudes?|audio\s+data|"
                 r"reactive\s+data|(?:kick|snare|bass|energy|hats)\s+values)\b",
    "beats": r"\b(?:beat\s*(?:grid|map|times|markers|positions|list)s?|tempo\s*maps?|midi|audacity|label\s*tracks?|"
             r"downbeats?|bar\s*(?:grids?|lines|times|markers)|grids?|cue\s*points?|beats?\s+(?:and|&)\s+bars|"
             r"bars?\s+(?:and|&)\s+beats?)\b",
    "analysis": r"\b(?:analy[sz](?:e|es|ed|is|ing)|report|song\s+facts|break\s*down|camelot|lufs|loudness)\b",
    "still": r"\b(?:still|stills|poster|album\s+(?:cover|art(?:work)?)|cover\s+(?:art|image|picture)|artwork|"
             r"thumbnail|wallpaper|banner|png|jpe?g|screenshot|snapshot)\b",
    "video": r"\b(?:visuali[sz](?:er|ers|ation|ations|e|ed)|videos?|clips?|mp4|movie|animation|animated|visuals|vj|"
             r"render)\b",
}
WEAK = {
    "analysis": r"\b(?:bpm|tempo|key|keys|chords?|sections?|structure|drops?|how\s+(?:fast|loud|long)|"
                r"time\s+signature|length|duration|tuning|peak)\b",
    "beats": r"\b(?:beats|bars|csv)\b",
    "still": r"\b(?:picture|image|photo|frame|cover)\b",
}
JOB_ORDER = ["stems", "envelopes", "beats", "still", "analysis", "video"]


def pick_job(text):
    t = text.lower()
    score = dict((j, 0) for j in JOB_ORDER)
    for j, pat in STRONG.items():
        score[j] += 3 * len(re.findall(pat, t))
    for j, pat in WEAK.items():
        score[j] += len(re.findall(pat, t))
    best = max(JOB_ORDER, key=lambda j: (score[j], -JOB_ORDER.index(j)))
    return best if score[best] > 0 else "video"


# ------------------------------------------------------------------------------------------------ what was asked
TIME = r"(\d{1,2}:\d{2}(?:\.\d+)?|\d{1,4}(?:\.\d+)?)\s*(?:s|secs?|seconds?)?"
WHOLE_RE = r"\b(?:whole|full|entire|complete)\s+(?:song|track|tune|thing|length|video|mix)\b|\bfull[- ]length\b|" \
           r"\b(?:start|beginning)\s+to\s+(?:finish|end)\b|\ball\s+of\s+(?:it|the\s+song)\b"
RANGE_RE = r"\bfrom\s+" + TIME + r"\s*(?:to|-|–|until|till|through)\s*" + TIME
SECS_RE = r"\b(\d{1,3}(?:\.\d+)?)[ -]?(?:s|secs?|seconds?)\b(?:\s+(?:long|clip|video|of\s+it))?"
MINS_RE = r"\b(\d{1,2}(?:\.\d+)?|a|one|two|half\s+a)[ -]?(?:mins?|minutes?)\b(?:\s+(?:long|clip|video|of\s+it))?"
START_RE = r"\bfrom\s+the\s+(?:start|beginning|top)\b|\b(?:the\s+)?(?:intro|opening)\b"
HD_RE = r"\b(?:full\s*hd|hd|1080p?|high\s+quality|full\s+size)\b"
UHD_RE = r"\b(?:4k|uhd|2160p?)\b"
SUBTLE_RE = r"\b(?:subtle|subtly|gentle|gently|slight|slightly|lightly|a\s+little|a\s+touch\s+of|a\s+hint\s+of)\b"
STRONG_RE = r"\b(?:strong|strongly|heavy|heavily|intense|intensely|extreme|lots\s+of|loads\s+of|maximum|max|crazy)\b"
VERTICAL_RE = r"\b(?:vertical|portrait|stor(?:y|ies)|reels?|tik\s*toks?|shorts|9\s*[:x/]\s*16)\b"
SQUARE_RE = r"\b(?:square|1\s*[:x/]\s*1|instagram\s+posts?)\b"
WXH_RE = r"\b(\d{2,4})\s*[x×]\s*(\d{2,4})\b"
TRANSPARENT_RE = r"\b(?:transparent|see[- ]through|alpha\s+channel|with\s+alpha|overlays?|green\s*screen)\b"


def seconds_of(s):
    s = s.strip()
    if ":" in s:
        m, sec = s.split(":", 1)
        return int(m) * 60 + float(sec)
    return float(s)


def read_plan(text):
    """What a video request asks for besides the look: how much of the song, the size, how strong the effects."""
    t = text.lower()
    plan = {"whole": bool(re.search(WHOLE_RE, t)), "range": None, "clip": None, "from_start": bool(re.search(START_RE, t)),
            "quality": "4k" if re.search(UHD_RE, t) else ("hd" if re.search(HD_RE, t) else "draft"),
            "intensity": "subtle" if re.search(SUBTLE_RE, t) else ("strong" if re.search(STRONG_RE, t) else "medium"),
            "shape": "vertical" if re.search(VERTICAL_RE, t) else ("square" if re.search(SQUARE_RE, t) else ""),
            "wxh": None, "transparent": bool(re.search(TRANSPARENT_RE, t))}
    m = re.search(WXH_RE, t)
    if m and 16 <= int(m.group(1)) <= 8192 and 16 <= int(m.group(2)) <= 8192:
        plan["wxh"] = "%sx%s" % (m.group(1), m.group(2))
    m = re.search(RANGE_RE, t)
    if m:
        a, b = seconds_of(m.group(1)), seconds_of(m.group(2))
        if b > a:
            plan["range"] = (a, b)
    if not plan["range"]:
        m = re.search(SECS_RE, t)
        if m:
            plan["clip"] = float(m.group(1))
        else:
            m = re.search(MINS_RE, t)
            if m:
                n = {"a": 1.0, "one": 1.0, "two": 2.0}.get(m.group(1), None)
                if n is None:
                    n = 0.5 if m.group(1).startswith("half") else float(m.group(1))
                plan["clip"] = n * 60.0
    if plan["clip"] is not None:
        plan["clip"] = max(4.0, plan["clip"])
    return plan


def video_size(plan):
    """(--size for the toolkit or None, --quality, pixels a frame, words for the reply)."""
    q = plan["quality"]
    if plan["wxh"]:
        w, h = [int(x) for x in plan["wxh"].split("x")]
        return plan["wxh"], q, w * h, plan["wxh"]
    scale = {"draft": 1, "hd": 2, "4k": 4}[q]
    if plan["shape"] == "vertical":
        w, h = 540 * scale, 960 * scale
        return "%dx%d" % (w, h), q, w * h, "%dx%d, vertical" % (w, h)
    if plan["shape"] == "square":
        w = 540 * scale
        return "%dx%d" % (w, w), q, w * w, "%dx%d, square" % (w, w)
    w, h = {"draft": (960, 540), "hd": (1920, 1080), "4k": (3840, 2160)}[q]
    return None, q, w * h, "%dx%d%s" % (w, h, ", draft" if q == "draft" else "")


STILL_SIZES = [  # (words, the toolkit's size name, what the reply calls it)
    (r"\balbum\b|\bcover\s+art\b|\bcover\b", "album", "album cover"),
    (r"\bphone\b|\biphone\b|\block\s*screen\b", "phone", "phone wallpaper"),
    (r"\bwallpapers?\b|\bdesktop\b|\bbackground\b", "wallpaper", "wallpaper"),
    (r"\bthumbnails?\b", "thumbnail", "thumbnail"),
    (r"\bbanners?\b|\bheader\b", "banner", "banner"),
    (r"\bposters?\b", "poster", "poster"),
    (VERTICAL_RE, "story", "vertical picture"),
    (SQUARE_RE, "square", "square picture"),
    (UHD_RE, "4k", "4K still"),
]


def still_plan(text):
    t = text.lower()
    m = re.search(WXH_RE, t)
    if m and 16 <= int(m.group(1)) <= 8192 and 16 <= int(m.group(2)) <= 8192:
        size, what = "%sx%s" % (m.group(1), m.group(2)), "%sx%s picture" % (m.group(1), m.group(2))
    else:
        size, what = "large", "still"
        for pat, name, said in STILL_SIZES:
            if re.search(pat, t):
                size, what = name, said
                break
    at = "drop"
    m = re.search(r"\bat\s+(\d{1,2}:\d{2}(?:\.\d+)?|\d{1,4}(?:\.\d+)?)\s*(?:s|secs?|seconds?)?\b", t)
    if m:
        at = m.group(1)
    else:
        m = re.search(r"\b(?:start|beginning|intro|opening|middle|end|ending|outro|build|break|verse|groove)\b", t)
        if m:
            at = {"beginning": "start", "intro": "start", "opening": "start", "ending": "end",
                  "outro": "end"}.get(m.group(0), m.group(0))
    return size, what, at


def beats_plan(text):
    t = text.lower()
    if re.search(r"\b(?:midi|tempo\s*maps?|daw|ableton|logic|fl\s+studio|reaper|cubase|bitwig)\b", t):
        return "midi", ".mid", "a MIDI tempo map"
    if re.search(r"\b(?:audacity|label\s*tracks?|labels)\b", t):
        return "audacity", " labels.txt", "an Audacity label track"
    if re.search(r"\bjson\b", t):
        return "json", ".json", "JSON"
    return "csv", ".csv", "CSV (seconds, kind, label: every beat and downbeat, the sections and drops)"


ENVELOPE_CHANNELS = ["kick", "snare", "hats", "bass", "bass_hit", "drums", "vocals", "vocals_gate", "vocals_pitch",
                     "other", "other_hit", "mix", "energy", "drop", "build", "beat_pulse", "bar_pulse", "bright",
                     "width", "section", "guitar", "guitar_hit", "keys", "keys_hit"]


def envelopes_plan(text):
    t = text.lower().replace("-", " ")
    fps = 30.0
    m = re.search(r"\b(\d{1,3}(?:\.\d+)?)\s*(?:fps|frames?\s+(?:a|per)\s+second)\b", t)
    if m:
        fps = max(1.0, min(120.0, float(m.group(1))))
    named = []
    for ch in ENVELOPE_CHANNELS:
        spoken = ch.replace("_", " ")
        if re.search(r"\b%ss?\b" % re.escape(spoken), t) and ch not in named:
            named.append(ch)
    if "bass_hit" in named and "bass" in named and not re.search(r"\bbass\b(?!\s+hit)", t):
        named.remove("bass")
    spectrum = None
    m = re.search(r"\b(\d{1,2})\s*(?:frequency\s+)?bands?\b", t)
    if m:
        spectrum = max(2, min(64, int(m.group(1))))
    elif re.search(r"\b(?:spectrum|frequenc(?:y|ies)|bands)\b", t):
        spectrum = 8
    return fps, named, spectrum


def stems_plan(text):
    t = text.lower()
    stem_set = "fast"
    if re.search(r"\broformer\b", t):
        stem_set = "roformer"
    elif re.search(r"\b(?:six|6)\s+stems\b|\bguitars?\b|\bpiano\b", t):
        stem_set = "six"
    elif re.search(r"\b(?:best|cleanest|cleaner|high(?:est)?\s+quality)\b", t):
        stem_set = "best"
    only = []
    for name, pat in (("vocals", r"\b(?:vocals?|voice|singing|acapp?ellas?|a\s+capp?ella)\b"),
                      ("drums", r"\b(?:drums?|percussion)\b"), ("bass", r"\bbass\b"),
                      ("other", r"\bother\b"), ("guitar", r"\bguitars?\b"), ("piano", r"\b(?:piano|keys)\b")):
        if re.search(pat, t):
            only.append(name)
    instrumental = bool(re.search(r"\b(?:instrumentals?|karaoke|backing\s+tracks?|without\s+(?:the\s+)?vocals|"
                                  r"no\s+vocals|minus\s+(?:the\s+)?vocals)\b", t))
    if instrumental and "vocals" in only and not re.search(r"\b(?:and|plus|&)\s+(?:the\s+)?vocals\b|\bvocals?\s+"
                                                           r"(?:and|plus|&)\b", t):
        only.remove("vocals")        # "without the vocals" names them but doesn't ask for them
    just_instrumental = instrumental and not only and not re.search(r"\bstems?\b", t)
    return stem_set, only, instrumental, just_instrumental


PROMPT_DROP = [
    r"(?:~|/Users/[^/\s]+|/Volumes)/\S+?\.(?:wav|mp3|aiff?|aifc|flac|m4a|ogg)\b",
    RANGE_RE, SECS_RE, MINS_RE, WHOLE_RE, START_RE, HD_RE, UHD_RE, SUBTLE_RE, STRONG_RE, VERTICAL_RE, SQUARE_RE, WXH_RE,
    r"\bat\s+(?:\d{1,2}:\d{2}|\d+(?:\.\d+)?\s*(?:s|secs?|seconds?)?)(?=\s|$|[,.;!?])",
    r"\b(?:at|from|of)\s+the\s+(?:start|beginning|middle|end|drop|intro|outro|build|break|verse|groove)\b",
    r"['’]s\s+(?:first\s+)?drop\b|\b(?:at|from|around|after|on|of)\s+(?:the\s+)?(?:first\s+)?drop\b", r"['’]s\b",
    r"\b(?:please|pls|can\s+you|could\s+you|would\s+you|will\s+you|i\s+want|i'd\s+like|i\s+would\s+like|give\s+me|"
    r"make\s+me|show\s+me|let's|lets)\b",
    r"\b(?:make|create|render|generate|build|produce|turn|put|set|do|draw|design)\b",
    r"\b(?:music|audio|song|sound)[ -]?(?:visuali[sz](?:er|ers|ation|ations)|reactive|videos?)\b",
    r"\bvisuali[sz](?:er|ers|ation|ations|e)\b", r"\bvideos?\b", r"\bvisuals?\b", r"\bclips?\b", r"\bmp4\b",
    r"\b(?:album\s+(?:cover|art(?:work)?)|cover\s+art|artwork|posters?|wallpapers?|thumbnails?|banners?|stills?|"
    r"pictures?|images?|png|frame|phone|desktop|square|vertical|story|reels?)\b",
    r"\b(?:in|with|using|by|from)\s+(?:mixxer|chimera\s?mx)\b", r"\b(?:mixxer|chimera\s?mx)\b", r"\bvj\b",
    r"\b(?:my|the|this|that|our|your|an?|some)\b", r"\b(?:song|track|tune|file|audio|music)\b",
]
CONNECTOR = {"for", "of", "to", "from", "with", "and", "in", "using", "plus", "by", "on", "at", "as", ",", "+", "&",
             "into", "it", "please"}


def style_prompt(text, named):
    """The words about the look, for Mixxer: without the song's name, the render settings and the asking."""
    s = " " + text + " "
    for n in sorted(named or [], key=len, reverse=True):
        s = re.sub(r"(?i)" + re.escape(n), " ", s)
    s = re.sub(r'["“”«»]', " ", s)
    for pat in PROMPT_DROP:
        s = re.sub(r"(?i)" + pat, " ", s)
    toks = re.findall(r"[\w'#-]+|[,+&]", s)
    out = []
    for tk in toks:          # connectors only between two ideas, never doubled or at the ends
        if tk.lower() in CONNECTOR and (not out or out[-1].lower() in CONNECTOR):
            continue
        out.append(tk)
    while out and out[-1].lower() in CONNECTOR:
        out.pop()
    p = re.sub(r"\s+,", ",", " ".join(out)).strip(" ,")
    return p if re.search(r"[A-Za-z]{3}", p) else ""


def clip_range(plan, length, drop):
    """(start, end, why) in seconds; (None, None, why) for the whole song."""
    if plan["range"]:
        a, b = plan["range"]
        a, b = max(0.0, min(a, length)), min(b, length) if length else b
        if b - a >= 1.0:
            return a, b, "%s to %s, as asked" % (mmss(a), mmss(b))
    if plan["whole"]:
        return None, None, "the whole song"
    want = plan["clip"] or CLIP_SECONDS
    if length and length <= want + 2.0:
        return None, None, "the whole song (it is only %s)" % mmss(length)
    if plan["from_start"] or drop is None:
        a, why = 0.0, "from the start" if plan["from_start"] else "from the start (the song has no drop)"
    else:                    # a short clip gets a shorter run-up, so the drop is in it
        a, why = max(0.0, float(drop) - min(LEAD_SECONDS, want / 4.0)), "around the first drop at %s" % mmss(drop)
    if length:
        a = max(0.0, min(a, length - want))
    return a, a + want, why


def per_frame(quality, pixels):
    return max(SECONDS_PER_FRAME.get(quality, 0.9), SECONDS_PER_FRAME["draft"] * pixels / float(DRAFT_PIXELS))


def estimate(seconds, quality, pixels):
    frames = seconds * FPS
    return frames * per_frame(quality, pixels) + (frames / CHUNK_FRAMES + 1) * CHUNK_START + 45


# ------------------------------------------------------------------------------------------------ processes
def ere(s):
    """s as a literal in pgrep's extended regular expression."""
    return re.sub(r"([.\[\](){}*+?|^$\\])", r"\\\1", s)


def pids_matching(pattern):
    """pgrep (the sandbox won't run /bin/ps: it is setuid)."""
    try:
        out = subprocess.run(["/usr/bin/pgrep", "-f", pattern], capture_output=True, text=True, timeout=10).stdout
    except Exception:
        return []
    return [int(x) for x in out.split() if x.isdigit() and int(x) != os.getpid()]


def alive(pid):
    try:
        os.kill(pid, 0)
        return True
    except OSError:
        return False


def kill_all(pids, patience=2.0):
    """SIGTERM to each process's group (a Mixxer runs in a session of its own), then SIGKILL what is left."""
    pids = [p for p in pids if alive(p)]
    for sig, wait in ((signal.SIGTERM, patience), (signal.SIGKILL, 1.0)):
        for p in pids:
            try:
                os.killpg(os.getpgid(p), sig)
            except OSError:
                try:
                    os.kill(p, sig)
                except OSError:
                    pass
        t = time.time()
        while time.time() - t < wait and any(alive(p) for p in pids):
            time.sleep(0.1)
        pids = [p for p in pids if alive(p)]
        if not pids:
            return


class Toolkit:
    """The `mixxer` toolkit, one command at a time, with Mixxer's home in this Head's cache and its door on this
    run's own port."""

    def __init__(self, home, app, cache, port, work):
        self.script = os.path.join(home, "agent", "toolkit", "mixxer")
        self.mhome = os.path.join(cache, "home")
        self.port, self.work = port, work
        os.makedirs(self.mhome, exist_ok=True)
        os.makedirs(work, exist_ok=True)
        self.env = {"HOME": HOME, "PATH": os.environ.get("PATH") or "/usr/bin:/bin:/usr/sbin:/sbin",
                    "TMPDIR": os.environ.get("TMPDIR") or "/tmp", "LANG": "en_US.UTF-8",
                    "MIXXER_APP": app, "MIXXER_TOOLKIT_HOME": self.mhome, "MIXXER_TOOLKIT_PORT": str(port),
                    "OLLAMA_HOST": os.environ.get("OLLAMA_HOST") or "http://127.0.0.1:11434",
                    "NUMBA_CACHE_DIR": os.path.join(cache, "numba"), "MPLCONFIGDIR": os.path.join(cache, "matplotlib"),
                    "XDG_CACHE_HOME": os.path.join(self.mhome, "Library", "Caches")}
        if os.environ.get("MIXXER_DIRECTOR_EMBED"):
            self.env["MIXXER_DIRECTOR_EMBED"] = os.environ["MIXXER_DIRECTOR_EMBED"]
        self.rendering = False       # a render runs (this Head renders one at a time: the mixxer lock)

    def run(self, args, f, what, timeout, on_line=None, tick=None):
        """Runs `mixxer <args>` and returns its answer. on_line(line) gets its progress lines (stderr), tick() runs
        every few seconds. Stopped (Chimera's stop) stops it and whatever it started, within Chimera's 20 s."""
        cmd = ["/bin/sh", self.script, "--home", self.mhome] + [str(a) for a in args]
        note("$ mixxer %s" % " ".join(str(a) for a in args))
        p = subprocess.Popen(cmd, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                             env=self.env, cwd=self.work)
        out, tail = [], []

        def read_out():
            out.append(p.stdout.read())

        def read_err():
            for raw in iter(p.stderr.readline, b""):
                line = raw.decode("utf-8", "replace").rstrip()
                if not line:
                    continue
                note("  " + line[:400])
                tail.append(line)
                del tail[:-12]
                if on_line:
                    try:
                        on_line(line)
                    except Exception as e:  # noqa: BLE001 (progress is never worth failing a job over)
                        note("progress line: %s" % e)
        threads = [threading.Thread(target=read_out, daemon=True), threading.Thread(target=read_err, daemon=True)]
        for th in threads:
            th.start()
        t0, last_tick = time.time(), 0.0
        try:
            while p.poll() is None:
                time.sleep(0.5)
                now = time.time()
                if now - t0 > timeout:
                    raise JobError("Mixxer didn't finish %s within %s." % (what, clock(timeout)), retryable=True)
                if tick and now - last_tick >= 4:
                    last_tick = now
                    tick()
                if now - LAST["at"] >= 15:
                    progress(LAST["fraction"] or f, "%s, %s so far" % (what[:1].upper() + what[1:], clock(now - t0)))
        except BaseException as e:
            self.stop(p, signalled=isinstance(e, Stopped))
            raise
        for th in threads:
            th.join(10)
        if tick:
            tick()
        raw = (out[0] if out else b"").decode("utf-8", "replace").strip()
        ans = None
        for ln in reversed(raw.splitlines()):
            ln = ln.strip()
            if ln.startswith("{"):
                try:
                    ans = json.loads(ln)
                    break
                except ValueError:
                    continue
        if not isinstance(ans, dict):
            raise JobError("Mixxer's toolkit stopped while %s (exit %s): %s" % (what, p.returncode,
                                                                               " | ".join(tail[-4:])[-600:]),
                           retryable=True, code=3 if p.returncode == 3 else 1)
        if p.returncode != 0 or not ans.get("ok", True):
            msg = str(ans.get("error") or "it failed")
            hint = ans.get("next")
            if hint and "<" not in str(hint) and "mixxer " not in str(hint):
                msg += " (%s)" % hint
            raise JobError("Mixxer couldn't finish %s: %s" % (what, msg), code=2 if p.returncode == 2 else 1)
        return ans

    def stop(self, p, signalled):
        """Stops the toolkit's command. Chimera's stop (signalled) reaches the toolkit too, as it signals the whole
        process group: then it is left to stop its render and close its Mixxer, about 4 s (a second signal would cut
        that short); a job this Head gives up on itself is signalled here. Whatever outlives it in a session of its
        own goes after, all within Chimera's 20 s."""
        for sig in (signal.SIGTERM, signal.SIGINT):
            signal.signal(sig, signal.SIG_IGN)
        if p.poll() is None:
            if not signalled:
                try:
                    p.send_signal(signal.SIGTERM)
                except OSError:
                    pass
            try:
                p.wait(13)
            except subprocess.TimeoutExpired:
                p.kill()
                try:
                    p.wait(2)
                except subprocess.TimeoutExpired:
                    pass
        self.strays()

    def strays(self):
        """Mixxers on this run's port, and (while this Head renders) the render's own processes."""
        pids = pids_matching(r"blender_mcp --port %d( |$)" % self.port)
        if self.rendering:
            pids += [x for x in pids_matching(ere(os.path.join(self.mhome, "Movies", "Mixxer")) + "/") if x not in pids]
        if pids:
            note("stopping %d process(es) left behind: %s" % (len(pids), pids))
            kill_all(pids)


# ------------------------------------------------------------------------------------------------ locks
def wait_lock(cache, name, what, limit=3600):
    f = open(os.path.join(cache, name + ".lock"), "w")
    t0, last = time.time(), 0
    while True:
        try:
            fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
            return f
        except OSError:
            if time.time() - t0 > limit:
                f.close()
                raise JobError("Another Mixxer job is still running on this Mac after %s." % clock(limit),
                               retryable=True)
            if time.time() - last >= 10:
                last = time.time()
                progress(0.0, "Waiting for the Mixxer job before this one (%s), %s so far" % (
                    what, clock(time.time() - t0)))
            time.sleep(1)


# ------------------------------------------------------------------------------------------------ files back
# macOS's own converter, from the best picture to the smallest file. A draft is 2 to 10 Mbit/s depending on the look,
# HD about 45 Mbit/s. All of them write an MP4 brand Chimera reads as video/mp4.
SHRINK_HD = [("Preset1920x1080", ".mp4", "1920x1080 at a lower bitrate"),
             ("PresetHEVC1920x1080", ".mp4", "1920x1080 in HEVC"), ("Preset1280x720", ".mp4", "1280x720")]
SHRINK = [("Preset960x540", ".mp4", "960x540, less sharp"), ("Preset640x480", ".mp4", "640x360"),
          ("PresetAppleM4VWiFi", ".m4v", "a small low-bitrate copy"), ("PresetAppleM4VCellular", ".m4v", "a tiny copy")]


def shrink(path, full_copy, big_picture):
    """A video over Chimera's 32 MB a file, made smaller (the full one stays at full_copy on this Mac)."""
    big = os.path.getsize(path)
    if big <= FILE_MAX:
        return ""
    for preset, ext, what in (SHRINK_HD if big_picture else []) + SHRINK:
        out = os.path.splitext(path)[0] + " (smaller)" + ext
        try:
            subprocess.run(["/usr/bin/avconvert", "--source", path, "--preset", preset, "--output", out, "--replace"],
                           capture_output=True, timeout=1800)
        except Exception:
            continue
        if os.path.isfile(out) and 0 < os.path.getsize(out) <= FILE_MAX:
            os.replace(out, path)
            return ("The video was %s, more than Chimera carries (32 MB), so this is %s (%s); the full one stays on the "
                    "Mac that made it, at %s." % (mb(big), what, mb(os.path.getsize(path)), full_copy))
        if os.path.exists(out):
            os.remove(out)
    raise JobError("The video is %s, more than Chimera carries (32 MB), and couldn't be made small enough. It is on "
                   "this Mac at %s; ask for a shorter part to get one here." % (mb(big), full_copy))


class Loop:
    """Copies frames of the render as it writes them (it deletes them once the MP4 is made), made small with macOS's
    sips, and stitches them into an animated PNG: the PNGs' own compressed data, repackaged."""

    def __init__(self, movies, since, work, drop, clip_start, count):
        self.movies, self.since = movies, since - 2
        self.drop, self.clip_start, self.count = drop, clip_start, count
        self.work = os.path.join(work, "loop")
        os.makedirs(self.work, exist_ok=True)
        self.frames_dir, self.got, self.wanted = None, {}, None
        self.step = max(1, int(round(FPS / LOOP_FPS)))

    def find(self):
        """This render's <name>_frames folder: the newest one made since the job started."""
        best = None
        for d in glob.glob(os.path.join(self.movies, "*", "*_frames")):
            try:
                t = os.path.getmtime(d)
            except OSError:
                continue
            if t >= self.since and (best is None or t > best[0]):
                best = (t, d)
        if best:
            self.frames_dir = best[1]
            note("loop: frames in %s" % self.frames_dir)
        return bool(best)

    def plan(self):
        """Which frames: the render writes them in order as f_<number>.png, so the first file is the first frame."""
        if not self.frames_dir and not self.find():
            return False
        try:
            nums = [int(f[2:-4]) for f in os.listdir(self.frames_dir) if re.match(r"f_\d+\.png$", f)]
        except OSError:
            nums = []
        if not nums:
            return False
        first = min(nums)
        last = first + max(1, self.count) - 1
        length = int(round(LOOP_SECONDS * FPS))
        a = first
        if self.drop is not None:       # from a second before the first drop, when the drop is in the video
            at = first + int(round((float(self.drop) - 1.0 - (self.clip_start or 0.0)) * FPS))
            if first <= at <= last:
                a = at
        a = max(first, min(a, last - length + 1))
        self.wanted = list(range(a, min(last, a + length - 1) + 1, self.step))
        note("loop: frames %d to %d, every %d (of %d to %d)" % (self.wanted[0], self.wanted[-1], self.step, first,
                                                                 last))
        return True

    def frames_written(self):
        """How many frames the render has written so far."""
        if not self.frames_dir and not self.find():
            return 0
        try:
            return sum(1 for f in os.listdir(self.frames_dir) if f.startswith("f_") and f.endswith(".png"))
        except OSError:
            return 0

    def grab(self):
        """Makes small copies of the wanted frames that are written by now."""
        if self.wanted is None and not self.plan():
            return
        for n in self.wanted:
            if n in self.got:
                continue
            src = os.path.join(self.frames_dir, "f_%04d.png" % n)
            try:
                with open(src, "rb") as f:
                    f.seek(-len(PNG_END), 2)
                    if f.read() != PNG_END:              # still being written
                        continue
            except OSError:
                continue
            dst = os.path.join(self.work, "f_%04d.png" % n)
            try:
                subprocess.run(["/usr/bin/sips", "-Z", str(LOOP_WIDTH), src, "--out", dst], capture_output=True,
                               timeout=60)
            except Exception:
                continue
            if os.path.isfile(dst):
                self.got[n] = dst

    def make(self, out):
        """The animated PNG at out (looping); "" when there are too few frames."""
        paths = [self.got[n] for n in self.wanted or [] if n in self.got]
        note("loop: %d of %d frames copied" % (len(paths), len(self.wanted or [])))
        if len(paths) < 12:
            return ""
        step = self.step

        def size():
            return sum(os.path.getsize(p) for p in paths)
        # Too big for a picture that plays at once (busy looks with grain or scanlines are ~4x a calm one):
        # a shorter loop first, then smaller frames, then fewer frames a second.
        if size() > LOOP_MAX:
            paths = paths[:max(12, int(len(paths) * 5.0 / LOOP_SECONDS))]
        if size() > LOOP_MAX:
            for p in paths:
                subprocess.run(["/usr/bin/sips", "-Z", "360", p, "--out", p], capture_output=True, timeout=60)
        while size() > LOOP_MAX and len(paths) > 24:
            paths, step = paths[::2], step * 2
        if not write_apng(paths, out, step, int(round(FPS))):
            return ""
        return "%.0f-second" % (len(paths) * step / FPS)


def png_chunks(data):
    i = 8
    while i + 8 <= len(data):
        n, t = struct.unpack(">I4s", data[i:i + 8])
        yield t, data[i + 8:i + 8 + n]
        i += 12 + n


def png_chunk(kind, body):
    return struct.pack(">I", len(body)) + kind + body + struct.pack(">I", zlib.crc32(kind + body) & 0xffffffff)


def write_apng(paths, out, delay_num, delay_den):
    """An animated PNG (APNG, loops for ever) from PNG files of one size and kind; each frame delay_num/delay_den s."""
    head, keep, body, seq, count = None, [], [], 0, 0
    for p in paths:
        with open(p, "rb") as f:
            data = f.read()
        if data[:8] != PNG_SIG:
            continue
        cs = list(png_chunks(data))
        ihdr = next((b for t, b in cs if t == b"IHDR"), None)
        idat = [b for t, b in cs if t == b"IDAT"]
        if not ihdr or not idat:
            continue
        if head is None:
            head = ihdr
            keep = [png_chunk(t, b) for t, b in cs if t in (b"sRGB", b"gAMA", b"cHRM", b"iCCP", b"pHYs")]
        elif ihdr != head:
            continue                    # another size or kind of PNG: left out
        w, h = struct.unpack(">II", head[:8])
        body.append(png_chunk(b"fcTL", struct.pack(">IIIIIHHBB", seq, w, h, 0, 0, delay_num, delay_den, 0, 0)))
        seq += 1
        for b in idat:
            if count == 0:
                body.append(png_chunk(b"IDAT", b))           # the first frame is also the still picture
            else:
                body.append(png_chunk(b"fdAT", struct.pack(">I", seq) + b))
                seq += 1
        count += 1
    if count < 2:
        return False
    with open(out + ".part", "wb") as f:
        f.write(PNG_SIG + png_chunk(b"IHDR", head) + b"".join(keep) + png_chunk(b"acTL", struct.pack(">II", count, 0)))
        for b in body:
            f.write(b)
        f.write(png_chunk(b"IEND", b""))
    os.replace(out + ".part", out)
    return True


def newest(pattern, since):
    best = None
    for f in glob.glob(pattern):
        try:
            t = os.path.getmtime(f)
        except OSError:
            continue
        if t >= since - 2 and (best is None or t > best[0]):
            best = (t, f)
    return best[1] if best else None


def prune(mhome, cache):
    """Keeps the cache from growing: the last 8 renders, 12 analysed songs, 16 attached songs, a few days of stills."""
    def newest_first(paths):
        return sorted(paths, key=lambda p: os.path.getmtime(p) if os.path.exists(p) else 0, reverse=True)
    try:
        groups = {}
        for f in glob.glob(os.path.join(mhome, "Movies", "Mixxer", "*", "*")):
            m = re.match(r"(.+? \d{8}-\d{6})", os.path.basename(f))
            if m:
                groups.setdefault(os.path.join(os.path.dirname(f), m.group(1)), []).append(f)
        for g in newest_first(list(groups))[8:]:
            for f in groups[g]:
                shutil.rmtree(f, ignore_errors=True) if os.path.isdir(f) else os.remove(f)
        for d in newest_first(glob.glob(os.path.join(mhome, "Music", "Mixxer", "*", "")))[12:]:
            shutil.rmtree(d, ignore_errors=True)
        for d in newest_first(glob.glob(os.path.join(cache, "songs", "*", "")))[16:]:
            shutil.rmtree(d, ignore_errors=True)
        for sub in ("director_previews", "stills"):
            for f in glob.glob(os.path.join(mhome, "Movies", "Mixxer", sub, "*.png")):
                if time.time() - os.path.getmtime(f) > 2 * 86400:
                    os.remove(f)
    except OSError:
        pass


def keep_file(src, out_dir, name):
    """src copied into the output folder as name; its name there (what the reply lists)."""
    dst = os.path.join(out_dir, safe_name(name, 150) or "file")
    shutil.copyfile(src, dst)
    return os.path.basename(dst)


# ------------------------------------------------------------------------------------------------ the jobs
def facts_line(f):
    """The song in one sentence, from the toolkit's analysis."""
    bits = ["%s long" % mmss(f.get("seconds") or 0)]
    if f.get("bpm"):
        t = "%g BPM" % f["bpm"]
        if f.get("tempo") and f["tempo"] != "steady":
            lo, hi = (f.get("bpm_range") or [None, None])[:2]
            t += " (the tempo %s%s)" % ("changes" if f["tempo"] == "map" else "drifts a little",
                                       ", %g to %g" % (lo, hi) if lo and hi else "")
        bits.append(t)
    if f.get("time_signature"):
        bits.append(f["time_signature"])
    if f.get("key"):
        k = "key %s (Camelot %s)" % (f["key"], f.get("camelot") or "?")
        conf = f.get("key_confidence")
        if isinstance(conf, (int, float)) and conf < 0.3:
            k += (", though with low confidence (%.2f): another key, often the same root in the other mode, scored "
                  "almost as high, so check it by ear" % conf)
        bits.append(k)
    loud = f.get("loudness") or {}
    if loud.get("integrated_lufs") is not None:
        bits.append("loudness %s LUFS integrated, true peak %s dBTP" % (loud.get("integrated_lufs"),
                                                                       loud.get("true_peak_db")))
    return ", ".join(bits)


def sections_line(f):
    secs = f.get("sections") or []
    if not secs:
        return ""
    s = "; ".join("%s %s-%s" % (x.get("label"), mmss(x.get("start") or 0), mmss(x.get("end") or 0)) for x in secs[:10])
    if len(secs) > 10:
        s += " and %d more" % (len(secs) - 10)
    drop = f.get("first_drop_seconds")
    return "Sections: %s.%s" % (s, " The first drop is at %s." % mmss(drop) if drop is not None else " No drop.")


class Job:
    def __init__(self, request, song, song_name, named, out_dir, cache, tk):
        self.request, self.song, self.song_name, self.named = request, song, song_name, named
        self.out_dir, self.cache, self.tk = out_dir, cache, tk
        self.base = safe_name(song_name, 80) or "song"
        self.facts = {}
        self.files, self.bits = [], []

    def add(self, name):
        if name not in self.files:
            self.files.append(name)

    def total_bytes(self):
        return sum(os.path.getsize(os.path.join(self.out_dir, n)) for n in self.files
                   if os.path.isfile(os.path.join(self.out_dir, n)))

    # -------------------------------------------------------------------------------- song facts
    def analyse(self, f0, f1, md=None, js=None, full=False):
        """The toolkit's analysis (instant for a song analysed before; else 10 to 30 s in a Mixxer of its own). One
        analysis at a time on this Mac, so two jobs never analyse the same new song at once."""
        lock = wait_lock(self.cache, "analysis", "analysing a song")
        try:
            progress(f0, "Measuring %s (tempo, key, sections), or reading what Mixxer measured before" % self.song_name)
            args = ["analyze", self.song]
            if md:
                args += ["--md", md]
            if js:
                args += ["--out", js]
            if full:
                args.append("--full")

            def line(ln):
                if "analysing" in ln:
                    progress(f0 + (f1 - f0) * 0.2, "Mixxer is analysing %s: stems, beats, key, sections (10 to 30 s)"
                             % self.song_name)
            self.facts = self.tk.run(args, f0, "measuring the song", 1800, on_line=line)
        finally:
            lock.close()
        progress(f1, "%s: %s" % (self.song_name, facts_line(self.facts)))
        return self.facts

    def analysis(self):
        t = self.request.lower()
        md = os.path.join(self.out_dir, "%s - report.md" % self.base)
        js = os.path.join(self.out_dir, "%s - analysis.json" % self.base) if re.search(r"\bjson\b", t) else None
        f = self.analyse(0.05, 0.95, md=md, js=js, full=bool(re.search(r"\b(?:all|every|full)\b.{0,20}\bchords\b", t)))
        self.bits.append("%s: %s." % (f.get("song") or self.song_name, facts_line(f)))
        sl = sections_line(f)
        if sl:
            self.bits.append(sl)
        chords = [c for c in f.get("chords") or [] if c.get("chord") and c.get("chord") != "N"]
        if chords:
            self.bits.append("Chords from %s: %s%s." % (mmss(chords[0].get("start") or 0), ", ".join(
                c["chord"] for c in chords[:8]), " ..." if len(chords) > 8 else ""))
        tg = [x for x in f.get("loudness_targets") or [] if x.get("where") and x.get("means")]
        if tg:
            self.bits.append("Streaming: %s." % "; ".join("%s: %s" % (x["where"], x["means"]) for x in tg[:2]))
        if f.get("beat_grid_warning"):
            self.bits.append("Check the beat grid by ear: %s." % str(f["beat_grid_warning"]).rstrip("."))
        if os.path.isfile(md):
            self.add(os.path.basename(md))
            self.bits.append("The full report is attached.")
        if js and os.path.isfile(js):
            self.add(os.path.basename(js))

    def beats(self):
        fmt, ext, said = beats_plan(self.request)
        f = self.analyse(0.05, 0.6)
        out = os.path.join(self.out_dir, "%s - beats%s" % (self.base, ext))
        progress(0.65, "Writing the beat grid of %s as %s" % (self.song_name, fmt.upper()))
        r = self.tk.run(["beats", self.song, "--format", fmt, "--out", out], 0.65, "writing the beat grid", 600)
        self.add(os.path.basename(r.get("saved") or out))
        self.bits.append("The beat grid of %s: %s beats in %s bars at %g BPM (%s, %s), first downbeat at %.2f s, as %s."
                         % (r.get("song") or self.song_name, r.get("beats"), r.get("bars"), r.get("bpm") or 0,
                            f.get("tempo") or "steady", f.get("time_signature") or "4/4",
                            f.get("first_downbeat_seconds") or 0.0, said))
        if fmt == "midi" and r.get("bars_note"):
            n = str(r["bars_note"]).rstrip(".")
            self.bits.append("%s%s: open it in a DAW for the tempo and the section markers." % (n[:1].upper(), n[1:]))
        if r.get("beat_grid_warning"):
            self.bits.append("Check it by ear: %s." % str(r["beat_grid_warning"]).rstrip("."))

    def envelopes(self):
        fps, named, spectrum = envelopes_plan(self.request)
        self.analyse(0.05, 0.6)
        out = os.path.join(self.out_dir, "%s - envelopes.json" % self.base)
        args = ["envelopes", self.song, "--fps", "%g" % fps, "--out", out]
        if named:
            args += ["--channels", ",".join(named)]
        if spectrum:
            args += ["--spectrum", str(spectrum)]
        progress(0.65, "Writing %s's envelopes, %g frames a second" % (self.song_name, fps))
        r = self.tk.run(args, 0.65, "writing the envelopes", 900)
        saved = r.get("saved") or out
        if os.path.getsize(saved) > FILE_MAX:
            raise JobError("The envelopes are %s, more than Chimera carries (32 MB): ask for fewer frames a second or "
                           "fewer channels." % mb(os.path.getsize(saved)), code=2)
        self.add(os.path.basename(saved))
        self.bits.append("Envelopes of %s: %s frames at %g a second, one value from 0 to 1 per frame for %s%s, plus "
                         "the beats, downbeats and sections. Play the song beside it and read frame seconds x %g."
                         % (r.get("song") or self.song_name, r.get("frames"), r.get("fps") or fps,
                            ", ".join(r.get("channels") or named or []),
                            " and %d frequency bands" % spectrum if spectrum else "", r.get("fps") or fps))

    def stems(self):
        stem_set, only, instrumental, just_instrumental = stems_plan(self.request)
        self.analyse(0.03, 0.12)
        lock = wait_lock(self.cache, "mixxer", "a render or stems")
        try:
            folder = os.path.join(self.tk.work, "stems")
            shutil.rmtree(folder, ignore_errors=True)
            args = ["stems", self.song, "--set", stem_set, "--out", folder]
            if only:
                args += ["--only", ",".join(only)]
            if instrumental:
                args.append("--instrumental")
            progress(0.15, "Splitting %s into stems (%s)%s" % (self.song_name, stem_set,
                                                               "" if stem_set == "fast" else ": a few minutes"))

            def line(ln):
                if "split" in ln.lower() or "stem" in ln.lower():
                    progress(0.3, ln.replace("mixxer: ", "")[:160])
            r = self.tk.run(args, 0.15, "splitting the stems", 3600, on_line=line)
        finally:
            lock.close()
        wavs = []
        if not just_instrumental:
            wavs += [(s.get("stem"), s.get("file")) for s in r.get("stems") or [] if s.get("file")]
        inst = r.get("instrumental") or {}
        if inst.get("file"):
            wavs.append(("instrumental", inst["file"]))
        wavs = [(n, p) for n, p in wavs if p and os.path.isfile(p)]
        if not wavs:
            raise JobError("Mixxer made no stems for %s." % self.song_name)
        # AAC at up to 256 kbps, lower when that is what keeps them under Chimera's 64 MB a step
        secs = float(self.facts.get("seconds") or 0) or 300.0
        rate = int(min(256000, max(96000, STEP_MAX * 8 * 0.95 / (len(wavs) * secs))))
        made = []
        for i, (name, wav) in enumerate(wavs):
            progress(0.8 + 0.18 * i / len(wavs), "Making %s small enough to send (AAC, %d kbps)" % (name, rate // 1000))
            dst = os.path.join(self.out_dir, "%s - %s.m4a" % (self.base, name))
            res = subprocess.run(["/usr/bin/afconvert", "-f", "m4af", "-d", "aac", "-b", str(rate), "-q", "127",
                                  "-s", "2", wav, dst], capture_output=True, text=True, timeout=1800)
            if res.returncode != 0 or not os.path.isfile(dst):
                raise JobError("Couldn't make %s smaller for Chimera: %s" % (name, (res.stderr or "").strip()[-300:]))
            made.append(os.path.basename(dst))
            self.add(os.path.basename(dst))
        if self.total_bytes() > STEP_MAX:
            raise JobError("The stems of %s are %s together, more than Chimera carries in one reply (64 MB): ask for "
                           "fewer of them (like \"the vocals and drums of %s\")." % (
                               self.song_name, mb(self.total_bytes()), self.song_name), code=2)
        what = "an instrumental (every stem but the vocals)" if just_instrumental else \
            "%d stems (%s)" % (len(made), ", ".join(n for n, _ in wavs))
        self.bits.append("Mixxer split %s into %s with %s, as AAC files (%d kbps) for Chimera; the WAVs stay in this "
                         "Head's cache on the Mac that made them." % (self.song_name, what, r.get("model") or stem_set,
                                                                      rate // 1000))

    # -------------------------------------------------------------------------------- pictures and videos
    def look_words(self):
        return style_prompt(self.request, self.named + [self.song_name]) or DEFAULT_LOOK

    def still(self):
        size, what, at = still_plan(self.request)
        look = self.look_words()
        self.analyse(0.03, 0.12)
        lock = wait_lock(self.cache, "mixxer", "a render or stems")
        try:
            out = os.path.join(self.tk.work, "still.png")
            progress(0.15, "Making the look for %s from \"%s\", then a %s (%s) at %s" % (self.song_name, look, what,
                                                                                       size, at))

            def line(ln):
                if "draft" in ln or "connected" in ln:
                    progress(0.3, "Mixxer is building the scene (the preset that fits your words, its effects)")
            args = ["still", "--song", self.song, "--look", look, "--size", size, "--at", at, "--out", out]
            try:
                r = self.tk.run(args, 0.15, "making the picture", 1800, on_line=line)
            except JobError as e:
                if at in ("start", "middle", "end", "drop") or not re.search(r"\bat\b|section|time", str(e)):
                    raise
                note("--at %s refused (%s): the drop instead" % (at, e))
                at = "drop"
                r = self.tk.run(args[:-4] + ["--at", at, "--out", out], 0.15, "making the picture", 1800, on_line=line)
        finally:
            lock.close()
        pic = r.get("saved") or out
        w, h = (r.get("size") or [0, 0])[:2]
        name = "%s - Mixxer %s.png" % (self.base, what)
        dst = os.path.join(self.out_dir, name)
        shutil.copyfile(pic, dst)
        if os.path.getsize(dst) > FILE_MAX:          # a huge busy PNG: a JPEG of it
            jpg = os.path.splitext(dst)[0] + ".jpg"
            subprocess.run(["/usr/bin/sips", "-s", "format", "jpeg", "-s", "formatOptions", "92", dst, "--out", jpg],
                           capture_output=True, timeout=300)
            os.remove(dst)
            if not os.path.isfile(jpg) or os.path.getsize(jpg) > FILE_MAX:
                raise JobError("The picture is too big for Chimera (32 MB) even as a JPEG: ask for a smaller size.",
                               code=2)
            dst = jpg
        self.add(os.path.basename(dst))
        lk = r.get("look") or {}
        moment = str(r.get("moment") or at)
        if not re.match(r"\d|the\b", moment):
            moment = "the " + moment               # "the first drop"
        self.bits.append("Mixxer made a %dx%d %s of %s at %s: %s, from your words \"%s\"." % (
            w, h, what, self.song_name, moment, look_said(lk), look))

    def video(self):
        plan = read_plan(self.request)
        if plan["transparent"]:
            raise JobError("A see-through overlay is a ProRes 4444 video of 20 to 35 MB a second, far more than Chimera "
                           "carries (32 MB a file). Make it on the Mac itself: mixxer video \"%s\" \"<look>\" "
                           "--transparent --seconds 10 --out overlay.mov (agent/toolkit in the chimeraMX folder)."
                           % self.song_name, code=2)
        look = self.look_words()
        f = self.analyse(0.02, 0.1)
        length = float(f.get("seconds") or 0.0)
        drop = f.get("first_drop_seconds")
        size, quality, pixels, size_said = video_size(plan)
        start, end, why = clip_range(plan, length, drop)
        span = (end - start) if start is not None else length
        left = JOB_LIMIT - (time.time() - T0) - 300
        if estimate(span, quality, pixels) > left:          # cut to what a Chimera job has time for
            fit = max(4.0, (left - 120) / (FPS * per_frame(quality, pixels) + FPS * CHUNK_START / CHUNK_FRAMES))
            if start is None:
                start = max(0.0, min(float(drop or 0) - LEAD_SECONDS, length - fit)) if drop else 0.0
            end = start + fit
            span = fit
            why += ", cut to %s to fit Chimera's 2-hour limit" % mmss(fit)
        frames = int(round(span * FPS))
        guess = estimate(span, quality, pixels)
        lock = wait_lock(self.cache, "mixxer", "a render or stems")
        try:
            self.tk.rendering = True
            work_video = os.path.join(self.tk.work, "video.mp4")
            args = ["video", self.song, look]
            args += ["--whole"] if start is None else ["--start", "%.3f" % start, "--end", "%.3f" % end]
            args += ["--size", size] if size else ["--quality", quality]
            args += ["--intensity", plan["intensity"], "--out", work_video]
            t_start = time.time()
            loop = Loop(os.path.join(self.tk.mhome, "Movies", "Mixxer"), t_start, self.tk.work, drop, start, frames)
            progress(0.11, "Making the look for %s from \"%s\" (%s, %s)" % (self.song_name, look, size_said, why))
            state = {"render": None, "most": 0}

            def line(ln):
                if "render:" in ln and state["render"] is None:
                    state["render"] = time.time()
                    progress(0.18, "Rendering %d frames (%s, %s): about %s" % (frames, size_said, why, clock(guess)))
                elif "first draft" in ln:
                    progress(0.13, "Mixxer is building the scene: the preset that fits \"%s\", its effects" % look)
                elif "connected:" in ln:
                    progress(0.12, "Mixxer is open (no window) on this run's own port")

            def tick():
                """The frames written so far (the render deletes them once the MP4 is made), as progress."""
                loop.grab()
                n = loop.frames_written()
                if n <= state["most"]:
                    return
                state["most"] = n
                if state["render"] is None:
                    state["render"] = time.time()
                el = time.time() - state["render"]
                if n >= frames:
                    msg = "Putting the frames and the song together"
                else:
                    msg = "Rendering frame %d of %d, %s so far, about %s to go" % (
                        n, frames, clock(el), clock(el / n * (frames - n)))
                progress(0.18 + 0.78 * min(1.0, n / float(max(1, frames))), msg)
            r = self.tk.run(args, 0.11, "the video", JOB_LIMIT, on_line=line, tick=tick)
        finally:
            self.tk.rendering = False
            lock.close()
        video = r.get("saved") or r.get("video")
        if not video or not os.path.isfile(video):
            raise JobError("Mixxer said the video is done but it isn't there: %s" % video)
        progress(0.97, "The video is made; packing it for Chimera")
        part = "" if start is None else " %s-%s" % (mmss(start).replace(":", "m"), mmss(end).replace(":", "m"))
        name = keep_file(video, self.out_dir, "%s - Mixxer%s.mp4" % (self.base, part))
        dst = os.path.join(self.out_dir, name)
        smaller = shrink(dst, r.get("video") or video, quality != "draft" or pixels > DRAFT_PIXELS * 1.5)
        self.add(name)
        pic = os.path.join(self.out_dir, "%s - Mixxer preview.png" % self.base)
        try:
            looped = loop.make(pic)         # the moving preview; else the still from the draft
        except Exception as e:  # noqa: BLE001
            note("the moving preview failed: %s" % e)
            looped = ""
        if looped:
            self.add(os.path.basename(pic))
        else:
            still = newest(os.path.join(self.tk.mhome, "Movies", "Mixxer", "director_previews", "*.png"), t_start)
            if still:
                shutil.copyfile(still, pic)
                self.add(os.path.basename(pic))
        lk = r.get("look") or {}
        length_said = "%d-second" % round(span) if start is not None else mmss(length)
        self.bits.append("Mixxer made a %s music visualizer (%s) of %s, %s, in %s on this Mac." % (
            length_said, size_said, self.song_name, why if start is not None else "the whole song",
            clock(time.time() - T0)))
        self.bits.append("Look: %s, from your words \"%s\"." % (look_said(lk), look))
        if start is not None and length:
            self.bits.append("The whole song (%s) would take about %s; ask for \"the whole song\", or for HD." % (
                mmss(length), clock(estimate(length, "draft", DRAFT_PIXELS))))
        if looped:
            self.bits.append("The picture plays a silent %s loop of it around the drop; the MP4 has the whole video "
                             "with the song." % looped)
        if r.get("note"):
            self.bits.append(str(r["note"]).rstrip(".") + ".")
        if smaller:
            self.bits.append(smaller)


def look_said(lk):
    """'Wireframe Neon with 10 screen effects (Lens Warp, Wave Warp, Black & White and more)'."""
    fx = [str(e) for e in lk.get("effects") or [] if e]
    preset = lk.get("preset") or "a preset"
    if len(fx) > 4:
        return "%s with %d screen effects (%s and more)" % (preset, len(fx), ", ".join(fx[:3]))
    return preset + ((" with " + ", ".join(fx)) if fx else "")


def run(req, out_dir):
    request = (req.get("request") or "").strip()
    att = req.get("image") or req.get("audio") or req.get("file")
    p = probe()
    if not p["have"]:
        raise JobError("The Mixxer Head can't run on this computer: " + "; ".join(p["missing"]), retryable=True, code=3)
    try:
        port = int(os.environ.get("CHIMERA_PORT") or 0)
    except ValueError:
        port = 0
    if not 1024 <= port <= 65535:
        raise JobError("This Chimera gives the Head no port of its own (CHIMERA_PORT), which Mixxer needs inside the "
                       "sandbox: update Chimera.", retryable=True, code=3)
    home = mixxer_home()
    app = mixxer_app(home)
    cache = os.environ.get("CHIMERA_CACHE") or os.path.join(out_dir, ".cache")
    os.makedirs(cache, exist_ok=True)
    tk = Toolkit(home, app, cache, port, os.path.join(out_dir, ".work"))

    job_name = pick_job(request)
    named = []
    if att and att.get("data_base64"):
        song = save_song(att, cache)
    else:
        folders = song_folders(home)
        song, named = find_song(request, folders)
        if not song:
            some = []
            for f in sorted(named, key=lambda f: songlike(f, folders), reverse=True):   # songs first, not effects
                n = os.path.splitext(os.path.basename(f))[0]
                if n not in some and len(some) < 6:
                    some.append(n)
            hint = (" Songs it can find: %s." % "; ".join(some)) if some else ""
            raise JobError("Which song? Name it in the words, like \"a music visualizer for Wraith with dark storm "
                           "clouds\" or \"the tempo and key of Wraith\". Songs are looked up in Mixxer's Demo folder and "
                           "the folders in song-folders.txt in this Head's folder.%s" % hint, code=2)
    song_name = os.path.splitext(os.path.basename(song))[0]
    note("job %s; song %s; request %r" % (job_name, song, request))
    job = Job(request, song, song_name, named, out_dir, cache, tk)
    getattr(job, job_name)()
    shutil.rmtree(tk.work, ignore_errors=True)
    prune(tk.mhome, cache)
    if job.total_bytes() > STEP_MAX:
        raise JobError("The files are %s together, more than Chimera carries in one reply (64 MB)." % mb(
            job.total_bytes()), code=2)
    progress(1.0, "Done")
    return {"ok": True, "summary": " ".join(b for b in job.bits if b), "files": [{"path": n} for n in job.files]}


def save_log(cache):
    try:
        os.makedirs(cache, exist_ok=True)
        with open(os.path.join(cache, "last-job.log"), "w", encoding="utf-8") as f:
            f.write("\n".join(LOG) + "\n")
    except OSError:
        pass


def main():
    if sys.argv[1:2] == ["--probe"]:
        print(json.dumps(probe()))
        return 0
    if sys.argv[1:2] == ["--job"]:          # which job some words pick (for tests): --job "the words"
        print(json.dumps({"job": pick_job(" ".join(sys.argv[2:]))}))
        return 0
    out_dir = sys.argv[1] if len(sys.argv) > 1 else os.environ.get("CHIMERA_OUT", ".")

    def stop(signum, frame):
        raise Stopped()
    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    try:
        req = json.load(sys.stdin)
    except Exception as e:
        print(json.dumps({"ok": False, "error": "bad input: %s" % e}))
        return 2
    cache = os.environ.get("CHIMERA_CACHE") or os.path.join(out_dir, ".cache")
    try:
        result, code = run(req, out_dir), 0
    except Stopped:
        result, code = {"ok": False, "error": "Stopped.", "retryable": False}, 1
    except JobError as e:
        result, code = {"ok": False, "error": str(e), "retryable": e.retryable}, e.code
    except Exception as e:
        result, code = {"ok": False, "error": "%s: %s" % (type(e).__name__, e), "retryable": False}, 1
    note("result %s" % json.dumps(result)[:2000])
    save_log(cache)
    print(json.dumps(result))
    return code


if __name__ == "__main__":
    sys.exit(main())
