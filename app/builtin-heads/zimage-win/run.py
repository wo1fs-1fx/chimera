#!/usr/bin/env python3
"""Picture maker Head for Chimera, for PCs with an NVIDIA card (Windows or Linux): words in, a picture out,
with Z-Image Turbo run by diffusers on the GPU. With a picture attached it reworks that picture
instead (diffusers' image-to-image), keeping as much of its layout as "keep" says.

Chimera installs what it needs from Models → Browse → Picture and 3D tools: a Python of its own with
PyTorch for CUDA and diffusers, and the model as plain files, in ~/chimera-tools/zimage-win
(%USERPROFILE%\\chimera-tools\\zimage-win on Windows).
No server: each job starts that Python on job.py, which loads the model, makes the pictures and exits.
This file is the part Chimera runs; it needs the standard library only. It reads its options the
way the Mac Head (zimage-mac) does, so a request means the same on either.

Environment: ZIMAGE_WIN_DIR (default ~/chimera-tools/zimage-win)."""
import base64, json, math, os, random, re, shutil, struct, subprocess, sys, time

TOOL = os.path.expanduser(os.environ.get("ZIMAGE_WIN_DIR") or os.path.join("~", "chimera-tools", "zimage-win"))
MODEL = os.path.join(TOOL, "model")
JOB = os.path.join(os.path.dirname(os.path.abspath(__file__)), "job.py")
INSTALL = "Models \u2192 Browse \u2192 Picture and 3D tools \u2192 Install, in Chimera"
SHAPES = {"square": (1024, 1024), "landscape": (1344, 768), "portrait": (832, 1216), "wide": (1536, 640), "tall": (768, 1344)}
TQDM = re.compile(r"(\d+)/(\d+) \[")
OOM = ("out of memory", "failed to allocate", "unable to allocate", "metal::malloc", "insufficient memory")
# Only the plain "make me a picture of …" opening is dropped; anything that might be a style
# ("a watercolour of", "draw") stays as written.
OPENING = re.compile(r"^\s*(?:please\s+)?(?:(?:can|could|would) you\s+(?:please\s+)?)?(?:make|generate|create|render|show|give)(?:\s+me)?\s+"
                     r"(?:an?\s+)?(?:picture|image)\s+(?:of|showing)\s+", re.I)
EDIT_OPENING = re.compile(r"^\s*(?:please\s+)?(?:(?:can|could|would) you\s+(?:please\s+)?)?(?:make|turn|change|restyle|redo|convert)\s+"
                          r"(?:(?:this|it|the picture|the image|this picture|this image)\s+)?(?:(?:look like|into|as|like|to)\s+)?", re.I)


# The words that ask for each option. Chimera reads the options with a small model, which
# sometimes fills in ones nobody asked for (a size that stretches an attached picture).
SAYS = {
    # words about the picture's shape, not the thing in it ("a wide bucket" isn't one)
    "shape": r"\b(banner|panorama|panoramic|wide ?screen|poster|phone (?:wallpaper|screen)|story format|(?:wide|tall|square|landscape|portrait|vertical|horizontal) (?:picture|image|photo|format|shot|poster|orientation|wallpaper))\b",
    "width": r"\d{3,4}|\b4k\b|\bhd\b", "height": r"\d{3,4}|\b4k\b|\bhd\b",
    # how many pictures, not how many tyres: the number has to be of pictures
    "count": r"\b(?:[2-4]|two|three|four|several|a few|some) (?:\w+ )?(?:pictures?|images?|photos?|versions?|variations?|options?|shots?)\b|\bvariations\b",
    "keep": r"\b(keep|keeping|close|closely|exact|exactly|faithful|subtle|subtly|slight|slightly|small (?:touches|changes)|loose|loosely|completely|totally|reimagine|inspired|new take|very different)\b",
    "steps": r"\bsteps?\b", "seed": r"\bseed\b",
}


def asked(opts, words):
    """The options the words ask for, and the names of the others. With no words at all the
    options are a caller's own and stand."""
    if not words.strip():
        return dict(opts), []
    kept = {k: v for k, v in opts.items() if k not in SAYS or re.search(SAYS[k], words, re.I)}
    left = [k for k in opts if k not in kept and (k, opts[k]) not in (("count", 1), ("steps", 9))]
    return kept, left


LOOSE = r"\b(loose|loosely|new take|reimagine|completely|totally|very different)\b"
CLOSE = r"\b(close|closely|exact|exactly|faithful|subtle|subtly|slight|slightly|small (?:touches|changes))\b"
KEEP_CLAUSE = re.compile(r",?\s*(?:but |and )?keep(?:ing)? (?:it|the picture) (?:loose|close|\d{1,2}\s*%)[.!]?", re.I)


def keep_from(words, option):
    """How much of an attached picture to keep: a percentage the words give ("keep 30%"),
    else "loose" or "close" from them, else the option, else 40%."""
    m = re.search(r"\bkeep(?:ing)?\b[^.,;]{0,20}?\b(\d{1,2})\s*%", words, re.I)
    if m:
        return min(0.9, max(0.1, int(m.group(1)) / 100.0))
    if re.search(LOOSE, words, re.I):
        return 0.3
    if re.search(CLOSE, words, re.I):
        return 0.65
    return float(option) if option is not None else 0.4


def progress(fraction, message):
    sys.stderr.write(json.dumps({"event": "progress", "fraction": max(0.0, min(1.0, fraction)), "message": message}) + "\n")
    sys.stderr.flush()




def venv_python():
    """The tool's own Python: Scripts\\python.exe on Windows, bin/python on Linux."""
    for p in (os.path.join(TOOL, "venv", "Scripts", "python.exe"), os.path.join(TOOL, "venv", "bin", "python")):
        if os.path.isfile(p):
            return p
    return ""


def gpu():
    """What the install found of the NVIDIA card (asset_tools.go writes it), or None."""
    try:
        with open(os.path.join(TOOL, "venv", ".chimera-cuda.json")) as f:
            return json.load(f)
    except (OSError, ValueError):
        return None


def model_missing():
    """Why the model isn't usable yet, or "" when every file diffusers needs is there."""
    if not os.path.isfile(os.path.join(MODEL, "model_index.json")):
        return "the model isn't downloaded"
    for part in ("transformer", "text_encoder", "vae"):
        d = os.path.join(MODEL, part)
        if not os.path.isdir(d):
            return "the model lacks %s/" % part
        indexes = [n for n in os.listdir(d) if n.endswith(".safetensors.index.json")]
        if indexes:
            try:
                with open(os.path.join(d, indexes[0])) as f:
                    want = set(json.load(f).get("weight_map", {}).values())
            except (OSError, ValueError):
                return "the model is damaged: %s/%s can't be read" % (part, indexes[0])
        else:
            want = {n for n in os.listdir(d) if n.endswith(".safetensors")} or {"*.safetensors"}
        gone = [n for n in want if not os.path.isfile(os.path.join(d, n))]
        if gone:
            return "the model lacks %s/%s" % (part, sorted(gone)[0])
    tok = os.path.join(MODEL, "tokenizer")
    if not os.path.isdir(tok) or not os.listdir(tok):
        return "the model lacks tokenizer/"
    return ""


def link_dirs(path):
    """The folders a chain of symlinks passes through, ending with the Python install it points at:
    what a sandbox has to let the job read (bubblewrap's on Linux, a Mac's when this Head is tried there; Windows has none)."""
    dirs, p = [], path
    for _ in range(16):
        dirs.append(os.path.dirname(p))
        if not os.path.islink(p):
            break
        t = os.readlink(p)
        p = os.path.normpath(t if os.path.isabs(t) else os.path.join(os.path.dirname(p), t))
    dirs.append(os.path.dirname(os.path.dirname(os.path.realpath(path))))
    return dirs


def probe():
    missing = []
    py = venv_python()
    if not py:
        missing.append("its Python isn't installed: " + INSTALL)
    why = model_missing()
    if why:
        missing.append(why + ": " + INSTALL)
    g = gpu()
    if py and g is not None and not g.get("cuda"):
        missing.append("PyTorch can't use an NVIDIA card on this computer (%s): update the NVIDIA driver, then Install again" % (g.get("why") or "no CUDA device"))
    have = not missing
    reads = [TOOL] + (link_dirs(py) if py else [])
    return {"have": have, "caps": ["image-generation", "image-to-image"] if have else [], "missing": missing, "sandbox": {"read": sorted(set(reads))}}


# ---------- the attached picture ----------

def picture_size(data):
    """Width and height as shown (EXIF turn applied) of a PNG, JPEG or WebP, or None."""
    if data[:8] == b"\x89PNG\r\n\x1a\n" and len(data) >= 24:
        return struct.unpack(">II", data[16:24])
    if data[:4] == b"RIFF" and data[8:12] == b"WEBP" and len(data) >= 30:
        kind = data[12:16]
        if kind == b"VP8X":
            return int.from_bytes(data[24:27], "little") + 1, int.from_bytes(data[27:30], "little") + 1
        if kind == b"VP8L":
            bits = int.from_bytes(data[21:25], "little")
            return (bits & 0x3FFF) + 1, ((bits >> 14) & 0x3FFF) + 1
        if kind == b"VP8 ":
            return struct.unpack("<H", data[26:28])[0] & 0x3FFF, struct.unpack("<H", data[28:30])[0] & 0x3FFF
        return None
    if data[:2] == b"\xff\xd8":
        i, turned = 2, False
        while i + 9 < len(data):
            if data[i] != 0xFF:
                i += 1
                continue
            marker = data[i + 1]
            if marker == 0xFF or 0xD0 <= marker <= 0xD9 or marker == 0x01:
                i += 2 if marker != 0xFF else 1
                continue
            length = struct.unpack(">H", data[i + 2:i + 4])[0]
            if marker == 0xE1 and data[i + 4:i + 10] == b"Exif\x00\x00":
                turned = exif_turn(data[i + 10:i + 2 + length]) in (5, 6, 7, 8)
            if 0xC0 <= marker <= 0xCF and marker not in (0xC4, 0xC8, 0xCC):
                h, w = struct.unpack(">HH", data[i + 5:i + 9])
                return (h, w) if turned else (w, h)
            i += 2 + length
    return None


def exif_turn(tiff):
    try:
        order = "<" if tiff[:2] == b"II" else ">"
        start = struct.unpack(order + "I", tiff[4:8])[0]
        for k in range(struct.unpack(order + "H", tiff[start:start + 2])[0]):
            e = start + 2 + k * 12
            if struct.unpack(order + "H", tiff[e:e + 2])[0] == 0x0112:
                return struct.unpack(order + "H", tiff[e + 8:e + 10])[0]
    except (struct.error, IndexError):
        pass
    return 1


def round16(v):
    return max(256, min(2048, int(round(v / 16.0)) * 16))


def output_size(opts, input_size):
    """The size to make: what was asked for, else the shape asked for, else the attached
    picture's shape, else square; about one megapixel by default, never more than 2.4."""
    shape = SHAPES.get(opts.get("shape"))
    if shape:
        aspect = shape[0] / float(shape[1])
    elif input_size and input_size[0] and input_size[1]:
        aspect = min(3.0, max(1 / 3.0, input_size[0] / float(input_size[1])))
    else:
        aspect = 1.0
    w, h = opts.get("width"), opts.get("height")
    if w and not h:
        h = w / aspect
    elif h and not w:
        w = h * aspect
    elif not w and not h:
        if shape:
            w, h = shape
        else:
            w = math.sqrt(1024 * 1024 * aspect)
            h = w / aspect
    if w * h > 2.4e6:
        k = math.sqrt(2.4e6 / (w * h))
        w, h = w * k, h * k
    return round16(w), round16(h)


def clock(s):
    s = int(s)
    return "%dm%02ds" % (s // 60, s % 60) if s >= 60 else "%ds" % s


def prompt_for(request, editing):
    text = (request or "").strip()
    cut = KEEP_CLAUSE.sub("", (EDIT_OPENING if editing else OPENING).sub("", text, count=1)).strip().rstrip(".!")
    return cut if len(cut) >= 3 else text




def job_env(cache):
    env = dict(os.environ)  # Windows needs SYSTEMROOT and the rest for Python and CUDA to start at all
    for k in ("PYTHONPATH", "PYTHONHOME", "VIRTUAL_ENV"):
        env.pop(k, None)
    env.update({
        "PYTHONUNBUFFERED": "1", "PYTHONDONTWRITEBYTECODE": "1", "PYTHONNOUSERSITE": "1",
        # The model is already there: no downloads.
        "HF_HUB_OFFLINE": "1", "TRANSFORMERS_OFFLINE": "1", "HF_HUB_DISABLE_TELEMETRY": "1",
        "HF_HOME": os.path.join(cache, "hf"), "TOKENIZERS_PARALLELISM": "false",
        # less fragmentation on a 16 GB card, where the text encoder and the transformer take turns
        "PYTORCH_CUDA_ALLOC_CONF": "expandable_segments:True",
    })
    return env


def run(req, out_dir):
    p = probe()
    if not p["have"]:
        return {"ok": False, "error": "The picture maker can't run on this computer yet: " + "; ".join(p["missing"]), "retryable": True}, 3
    img = req.get("image") or {}
    editing = bool(img.get("data_base64"))
    request = (req.get("request") or "").strip()
    opts, left_out = asked(req.get("options") or {}, request)
    if not request and not editing:
        return {"ok": False, "error": "Say what the picture should show.", "retryable": False}, 2
    prompt = prompt_for(request, editing) or "a high quality photograph"

    work = os.path.join(out_dir, ".work")
    os.makedirs(work, exist_ok=True)
    source, input_size = "", None
    if editing:
        data = base64.b64decode(img["data_base64"])
        input_size = picture_size(data)
        if not input_size:
            return {"ok": False, "error": "That picture couldn't be read: attach a PNG, JPEG or WebP.", "retryable": False}, 2
        ext = {b"\x89P": ".png", b"\xff\xd8": ".jpg", b"RI": ".webp"}.get(data[:2], ".png")
        source = os.path.join(work, "_attached" + ext)  # no result can be named like this
        with open(source, "wb") as f:
            f.write(data)
    width, height = output_size(opts, input_size)
    steps = int(opts.get("steps", 9))
    keep = keep_from(request, opts.get("keep"))
    count = int(opts.get("count", 1))
    seed = int(opts.get("seed", random.randint(0, 2**31 - 8)))
    seeds = [seed + k for k in range(count)]

    words = re.findall(r"[A-Za-z0-9]+", prompt.lower())[:5]
    slug = "_".join(words)[:40] or "picture"
    job = {"model": MODEL, "prompt": prompt, "width": width, "height": height, "steps": steps, "seeds": seeds,
           "image": source, "strength": round(1 - keep, 3), "work": work, "slug": slug}
    cache = os.environ.get("CHIMERA_CACHE") or os.path.join(work, "cache")
    env = job_env(cache)
    os.makedirs(env["HF_HOME"], exist_ok=True)
    logpath = os.path.join(work, "job.log")
    what = "%d picture%s, %d\u00d7%d" % (count, "" if count == 1 else "s", width, height)
    progress(0.02, "Loading Z-Image Turbo for %s" % what)
    t0 = time.time()
    made, failure = [], None
    with open(logpath, "wb") as log:
        proc = subprocess.Popen([venv_python(), "-u", JOB], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=log,
                                cwd=work, env=env, creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
        proc.stdin.write(json.dumps(job).encode())
        proc.stdin.close()
        for raw in proc.stdout:
            try:
                ev = json.loads(raw.decode("utf-8", "replace"))
            except ValueError:
                continue
            if "step" in ev:
                k, n, i = ev["step"]
                frac = 0.2 + 0.78 * (i + k / float(max(1, n))) / count
                progress(min(0.98, frac), "Making picture %d of %d, step %d of %d (%s so far)" % (i + 1, count, k, n, clock(time.time() - t0)))
            elif ev.get("stage") == "load":
                progress(0.05, "Loading Z-Image Turbo for %s" % what)
            elif "saved" in ev:
                made.append((ev["saved"], ev.get("seed", seeds[0])))
            elif "error" in ev:
                failure = ev
        code = proc.wait()

    try:  # the run folder is thrown away; keep the last log where the owner can read it
        os.makedirs(cache, exist_ok=True)
        shutil.copyfile(logpath, os.path.join(cache, "last-job.log"))
    except OSError:
        pass
    if failure or code != 0 or not made:
        with open(logpath, "rb") as f:
            text = f.read().decode("utf-8", "replace").replace("\r", "\n")
        if (failure and failure.get("oom")) or "out of memory" in text.lower():
            return {"ok": False, "error": "Z-Image ran out of memory on the graphics card. Close other programs using it (or let Ollama unload its models) and ask again.", "retryable": True}, 1
        lines = [line for line in text.splitlines() if line.strip()][-10:]
        why = failure["error"] if failure else "it stopped (exit %s) without a picture" % code
        return {"ok": False, "error": "Z-Image: %s. Last lines of its log:\n%s" % (why, "\n".join(lines)), "retryable": False}, 1

    files = []
    for path, s in made:
        name = "%s_%s.png" % (slug, s)
        shutil.move(path, os.path.join(out_dir, name))
        files.append({"path": name})
    shutil.rmtree(work, ignore_errors=True)
    how = "%d\u00d7%d, %d steps, seed %s" % (width, height, steps, ", ".join(str(s) for s in seeds))
    if source:
        how += ", from your picture keeping %d%%" % round(keep * 100)
    g = gpu() or {}
    if g.get("name"):
        how += ", on %s" % g["name"]
    progress(1.0, "Done")
    summary = "Z-Image Turbo made %s in %s (%s). Its words: \u201c%s\u201d." % (
        "%d picture%s" % (len(files), "" if len(files) == 1 else "s"), clock(time.time() - t0), how, prompt[:300])
    if left_out:
        summary += " Not used, since your words didn't ask: %s." % ", ".join(left_out)
    return {"ok": True, "summary": summary, "files": files}, 0


def main():
    if sys.argv[1:2] == ["--probe"]:
        print(json.dumps(probe()))
        return 0
    out_dir = sys.argv[1] if len(sys.argv) > 1 else os.environ.get("CHIMERA_OUT", ".")
    try:
        req = json.load(sys.stdin)
    except Exception as e:
        print(json.dumps({"ok": False, "error": "bad input: %s" % e}))
        return 2
    try:
        result, code = run(req, out_dir)
    except Exception as e:
        result, code = {"ok": False, "error": "%s: %s" % (type(e).__name__, e), "retryable": False}, 1
    print(json.dumps(result))
    return code


if __name__ == "__main__":
    sys.exit(main())
