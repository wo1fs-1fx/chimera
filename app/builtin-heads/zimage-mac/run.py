#!/usr/bin/env python3
"""Picture maker Head for Chimera, for Macs: words in, a picture out, with Z-Image Turbo run by
mflux (MLX on the GPU). With a picture attached it reworks that picture instead (mflux's
image-to-image), keeping as much of its layout as "keep" says.

Chimera installs mflux and the model: Models → Browse → Picture and 3D tools. By hand that's
  uv tool install mflux  and  hf download Tongyi-MAI/Z-Image-Turbo
No server and no network: each job runs mflux once and exits. Needs the standard library only.

Environment: MFLUX_BIN (default ~/.local/bin/mflux-generate-z-image-turbo), HF_HUB_CACHE
(default ~/.cache/huggingface/hub)."""
import base64, json, math, os, random, re, shutil, struct, subprocess, sys, threading, time

HOME = os.path.expanduser("~")
MODEL_REPO = "models--Tongyi-MAI--Z-Image-Turbo"
INSTALL = "Models → Browse → Picture and 3D tools → Install, in Chimera"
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


def binary():
    return os.path.expanduser(os.environ.get("MFLUX_BIN") or "~/.local/bin/mflux-generate-z-image-turbo")


def hub():
    return os.path.expanduser(os.environ.get("HF_HUB_CACHE") or "~/.cache/huggingface/hub")


def link_dirs(path):
    """The folders a chain of symlinks passes through, and the install the last one is in."""
    dirs, p = [], path
    for _ in range(16):
        dirs.append(os.path.dirname(p))
        if not os.path.islink(p):
            break
        t = os.readlink(p)
        p = os.path.normpath(t if os.path.isabs(t) else os.path.join(os.path.dirname(p), t))
    dirs.append(os.path.dirname(os.path.dirname(os.path.realpath(path))))
    return dirs


def interpreter(script):
    try:
        with open(script, "rb") as f:
            line = f.readline(512).decode("utf-8", "replace").strip()
    except OSError:
        return ""
    return line[2:].split()[0] if line.startswith("#!") and line[2:].split() else ""


def model_missing(root):
    """Why the downloaded model isn't usable yet, or "" when every file mflux needs is there."""
    if not os.path.isdir(root):
        return "the model isn't downloaded: " + INSTALL
    blobs = os.path.join(root, "blobs")
    if os.path.isdir(blobs) and any(n.endswith(".incomplete") for n in os.listdir(blobs)):
        return "the model is still downloading (or its download stopped part-way: run it again)"
    try:
        with open(os.path.join(root, "refs", "main")) as f:
            snap = os.path.join(root, "snapshots", f.read().strip())
    except OSError:
        return "the model download isn't finished"
    for part in ("transformer", "text_encoder", "vae"):
        d = os.path.join(snap, part)
        if not os.path.isdir(d):
            return "the model download lacks %s/" % part
        indexes = [n for n in os.listdir(d) if n.endswith(".safetensors.index.json")]
        if indexes:
            try:
                with open(os.path.join(d, indexes[0])) as f:
                    want = set(json.load(f).get("weight_map", {}).values())
            except (OSError, ValueError):
                return "the model download is damaged: %s/%s can't be read" % (part, indexes[0])
        else:
            want = {n for n in os.listdir(d) if n.endswith(".safetensors")} or {"*.safetensors"}
        gone = [n for n in want if not os.path.isfile(os.path.join(d, n))]
        if gone:
            return "the model download lacks %s/%s" % (part, sorted(gone)[0])
    if not os.path.isdir(os.path.join(snap, "tokenizer")) or not os.listdir(os.path.join(snap, "tokenizer")):
        return "the model download lacks tokenizer/"
    return ""


def stored_files(root):
    """The model's files where they really are, when that's outside its folder: newer Hugging
    Face caches link them into a store shared by all models, which the sandbox must also
    let mflux read (these files only, not the other models')."""
    inside = os.path.realpath(root) + os.sep
    out = set()
    try:
        with open(os.path.join(root, "refs", "main")) as f:
            snap = os.path.join(root, "snapshots", f.read().strip())
    except OSError:
        return out
    tops = ["model_index.json"] + [os.path.join(part, n) for part in ("transformer", "text_encoder", "vae", "tokenizer", "scheduler")
                                    if os.path.isdir(os.path.join(snap, part)) for n in os.listdir(os.path.join(snap, part))]
    for name in tops:
        real = os.path.realpath(os.path.join(snap, name))
        if os.path.isfile(real) and not real.startswith(inside):
            out.add(real)
    return out


def probe():
    missing, reads = [], []
    exe = binary()
    if not os.path.isfile(exe):
        missing.append("mflux isn't installed (looked for %s): %s" % (exe, INSTALL))
    else:
        real = os.path.realpath(exe)
        py = interpreter(real)
        reads += [os.path.dirname(exe), os.path.dirname(real), os.path.dirname(os.path.dirname(real))]
        if py and os.path.exists(py):
            reads += link_dirs(py) + [os.path.dirname(os.path.dirname(py))]
    root = os.path.join(hub(), MODEL_REPO)
    why = model_missing(root)
    if why:
        missing.append(why)
    reads.append(root)
    reads += stored_files(root)
    reads = sorted(set(d for d in reads if os.path.isabs(d) and d.startswith(HOME + os.sep) and os.path.exists(d)))
    have = not missing
    return {"have": have, "caps": ["image-generation", "image-to-image"] if have else [], "missing": missing, "sandbox": {"read": reads}}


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


# ---------- memory ----------

def free_gb():
    """Memory macOS could give out now: free, inactive, speculative and purgeable pages."""
    try:
        out = subprocess.run(["/usr/bin/vm_stat"], capture_output=True, text=True, timeout=10).stdout
        page = int(re.search(r"page size of (\d+)", out).group(1))
        pages = 0
        for name in ("Pages free", "Pages inactive", "Pages speculative", "Pages purgeable"):
            m = re.search(re.escape(name) + r":\s+(\d+)", out)
            pages += int(m.group(1)) if m else 0
        return pages * page / 1e9
    except (OSError, AttributeError, subprocess.SubprocessError):
        return None


def quantize_for(free):
    """(mflux's -q bits or None, or a refusal) for the memory there is."""
    if free is None or free >= 36:
        return None, ""
    if free >= 22:
        return 8, ""
    if free >= 13:
        return 4, ""
    return None, "There's only %.0f GB of memory free, too little to load Z-Image (it needs about 13 GB even compressed). Unload big models (stop DeepSeek, or wait for Ollama) and ask again." % free


# ---------- the job ----------

def clock(s):
    s = int(s)
    return "%dm%02ds" % (s // 60, s % 60) if s >= 60 else "%ds" % s


def prompt_for(request, editing):
    text = (request or "").strip()
    cut = KEEP_CLAUSE.sub("", (EDIT_OPENING if editing else OPENING).sub("", text, count=1)).strip().rstrip(".!")
    return cut if len(cut) >= 3 else text


def job_env(cache):
    env = {k: v for k, v in os.environ.items() if k in ("HOME", "PATH", "TMPDIR", "LANG")}
    env.update({
        "PYTHONUNBUFFERED": "1", "PYTHONDONTWRITEBYTECODE": "1", "PYTHONNOUSERSITE": "1",
        # The model is already there: no downloads (the sandbox has no network anyway).
        "HF_HUB_OFFLINE": "1", "TRANSFORMERS_OFFLINE": "1", "HF_HUB_DISABLE_TELEMETRY": "1",
        "HF_HUB_CACHE": hub(), "HF_HOME": os.path.join(cache, "hf"), "XDG_CACHE_HOME": os.path.join(cache, "xdg"),
        "MFLUX_CACHE_DIR": os.path.join(cache, "mflux"), "TOKENIZERS_PARALLELISM": "false",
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
    free = free_gb()
    bits, refusal = quantize_for(free)
    if refusal:
        return {"ok": False, "error": refusal, "retryable": True}, 3

    words = re.findall(r"[A-Za-z0-9]+", prompt.lower())[:5]
    slug = "_".join(words)[:40] or "picture"
    stem = os.path.join(work, slug)
    cmd = [binary(), "--prompt", prompt, "--width", str(width), "--height", str(height), "--steps", str(steps),
           "--seed"] + [str(s) for s in seeds] + ["--output", stem + ".png", "--no-exif"]
    if source:
        cmd += ["--image", source, "%.2f" % keep]
    if bits:
        cmd += ["--quantize", str(bits)]

    cache = os.environ.get("CHIMERA_CACHE") or os.path.join(work, "cache")
    env = job_env(cache)
    for k in ("HF_HOME", "XDG_CACHE_HOME", "MFLUX_CACHE_DIR"):
        os.makedirs(env[k], exist_ok=True)
    logpath = os.path.join(work, "mflux.log")
    what = "%d picture%s, %d×%d" % (count, "" if count == 1 else "s", width, height)
    progress(0.02, "Loading Z-Image Turbo%s for %s" % (" (%d-bit, to fit in memory)" % bits if bits else "", what))
    t0 = time.time()
    state = {"done_images": 0, "step": 0, "of": steps, "tail": b""}

    with open(logpath, "wb") as log:
        proc = subprocess.Popen(cmd, stdout=log, stderr=subprocess.STDOUT, cwd=work, env=env, stdin=subprocess.DEVNULL)
        last = 0.0
        while proc.poll() is None:
            time.sleep(0.5)
            if time.time() - last < 5:
                continue
            last = time.time()
            made = sum(1 for n in os.listdir(work) if n.startswith(slug) and n.endswith(".png"))
            with open(logpath, "rb") as f:
                f.seek(max(0, os.path.getsize(logpath) - 3000))
                tail = f.read().decode("utf-8", "replace")
            bars = [(int(a), int(b)) for a, b in TQDM.findall(tail) if int(b) > 0]
            if bars:
                k, n = bars[-1]
                frac = 0.2 + 0.78 * (made + (0 if made >= count else k / float(n))) / count
                progress(min(0.98, frac), "Making picture %d of %d, step %d of %d (%s so far)" % (min(made + 1, count), count, k, n, clock(time.time() - t0)))
            else:
                progress(0.05, "Loading Z-Image Turbo, %s so far" % clock(time.time() - t0))
        code = proc.returncode

    try:  # the run folder is thrown away; keep the last log where the owner can read it
        shutil.copyfile(logpath, os.path.join(cache, "last-job.log"))
    except OSError:
        pass
    made = sorted(n for n in os.listdir(work) if n.startswith(slug) and n.endswith(".png"))
    if code != 0 or not made:
        with open(logpath, "rb") as f:
            text = f.read().decode("utf-8", "replace").replace("\r", "\n")
        if any(s in text.lower() for s in OOM):
            return {"ok": False, "error": "Z-Image ran out of memory. Unload big models (stop DeepSeek, or wait for Ollama) or ask for a smaller picture.", "retryable": True}, 1
        lines = [line for line in text.splitlines() if line.strip() and not TQDM.search(line)][-10:]
        return {"ok": False, "error": "mflux stopped (exit %s) without a picture. Last lines of its log:\n%s" % (code, "\n".join(lines)), "retryable": False}, 1

    files = []
    for n in made:
        m = re.search(r"_seed_(\d+)\.png$", n)
        name = "%s_%s.png" % (slug, m.group(1) if m else seeds[0])
        shutil.move(os.path.join(work, n), os.path.join(out_dir, name))
        files.append({"path": name})
    shutil.rmtree(work, ignore_errors=True)
    how = "%d×%d, %d steps, seed %s" % (width, height, steps, ", ".join(str(s) for s in seeds))
    if source:
        how += ", from your picture keeping %d%%" % round(keep * 100)
    if bits:
        how += ", in %d-bit to fit in memory" % bits
    progress(1.0, "Done")
    summary = "Z-Image Turbo made %s in %s (%s). Its words: “%s”." % (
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
