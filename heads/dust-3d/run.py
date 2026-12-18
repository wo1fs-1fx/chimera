#!/usr/bin/env python3
"""Dust Head for Chimera: words about an object, or one picture of it, in; a GLB built from a Sand3D program out.

Dust 9B (Sandflow, CC BY-NC 4.0, post-trained from Qwen3.5-9B) writes the object as a Sand3D program: Python whose
named parts, in real millimetres, build it. This Head runs Dust with llama.cpp's server on this Mac's GPU, on the
run's own port (nothing else on the network, no internet), prompts it exactly as its model card says, and builds
the program with Sand3D 1.7 in Blender (build.py): a program that only defines functions gets a call of its first
one. A program that doesn't build is written again, sampled this time, up to `tries` times in all. The GLB, a
preview picture and the program come back; change a number in the program and build it again for a variant.

It needs only the standard library. Environment: DUST_DIR (the folder of Dust's GGUF and its vision projector,
default /Volumes/EnvoyStripe/Dust-9B/gguf), DUST_MODEL and DUST_MMPROJ (files, else found in DUST_DIR),
DUST_LLAMA_SERVER (llama.cpp's llama-server, default ~/chimera-tools/llama.cpp-nemochonk/build/bin/llama-server),
SAND3D_DIR (the folder holding sand3d/, default ~/chimera-tools/sand3d/v1.7.0).
"""
import base64, http.client, json, os, random, re, shutil, signal, struct, subprocess, sys, threading, time

HERE = os.path.dirname(os.path.abspath(__file__))
HOME = os.path.expanduser("~")
DIR = os.path.expanduser(os.environ.get("DUST_DIR") or "/Volumes/EnvoyStripe/Dust-9B/gguf")
SERVER = os.path.expanduser(os.environ.get("DUST_LLAMA_SERVER") or "~/chimera-tools/llama.cpp-nemochonk/build/bin/llama-server")
SAND3D = os.path.expanduser(os.environ.get("SAND3D_DIR") or "~/chimera-tools/sand3d/v1.7.0")
OLDEST = (4, 5)          # Sand3D runs on bpy 4.5 (Python 3.11) and 5.2 (Python 3.13)
CONTEXT = 16384          # the card's max_model_len
MOST = 15000             # the card's max_tokens
BUILD_SECONDS = 600      # a program that takes longer than this to build doesn't count
SYSTEM = "You are a Sandflow 3D model."
MEDIA = "<__media__>"    # where a picture goes: llama.cpp puts <|vision_start|>, the picture and <|vision_end|>
                         # there. Newer servers pick a marker of their own at start (/props' media_marker).

# Units a size may be given in, to millimetres (Dust's unit).
UNIT = {"mm": 1, "millimeter": 1, "millimetre": 1, "cm": 10, "centimeter": 10, "centimetre": 10, "m": 1000,
        "meter": 1000, "metre": 1000, "in": 25.4, "inch": 25.4, '"': 25.4, "ft": 304.8, "foot": 304.8, "feet": 304.8, "'": 304.8}
NUM = r"(\d+(?:[.,]\d+)?)"
UNITS = r"(mm|millimet(?:er|re)s?|cm|centimet(?:er|re)s?|m|met(?:er|re)s?|in|inch(?:es)?|ft|feet|foot)\b"
DIMWORD = r"(?:tall|long|wide|high|deep|thick|across|in (?:length|height|width|diameter)|diameter|in size)"
SIZE_RES = [  # a size of the object, never any number with a unit ("a 35 mm camera" isn't 35 mm long)
    re.compile(NUM + r"\s*(?:" + UNITS + r")?\s*[x×*]\s*" + NUM + r"\s*(?:" + UNITS + r")?(?:\s*[x×*]\s*" + NUM + r"\s*(?:" + UNITS + r")?)?", re.I),
    re.compile(NUM + r"\s*" + UNITS + r"\s+" + DIMWORD, re.I),
    re.compile(r"\b(?:tall|long|wide|high|deep|height|length|width|diameter|size|measures|measuring)\s+(?:(?:of|is|about|around|roughly|approximately|just|over|under|~)\s+)*" + NUM + r"\s*" + UNITS, re.I),
]

# The words that ask for each option. Chimera reads the options with a small model, which sometimes fills in
# ones nobody asked for: an option stands only when the words ask for it (with no words, a caller's own stand).
SAYS = {
    "form": r"\b(cad|flat|feature[- ]tree|one solid|single solid|machined|machine part|solid part)\b",
    "joints": r"\b(joints?|hinge[sd]?|hinged|articulated|moving parts?|movable|moveable|moves?|opens?|opening|open and close|slides?|sliding|spins?|spinning|rotat\w*|swivel\w*|pivot\w*)\b",
    "tries": r"\b(tries|try \d|attempts?|\d+ times)\b",
    "seed": r"\bseed\b",
}


def progress(fraction, message):
    sys.stderr.write(json.dumps({"event": "progress", "fraction": max(0.0, min(1.0, fraction)), "message": message}) + "\n")
    sys.stderr.flush()


def clock(s):
    s = int(s)
    return "%dm%02ds" % (s // 60, s % 60) if s >= 60 else "%ds" % s


def model_files():
    """Dust's GGUF and its vision projector: the ones named in the environment, else the ones in DUST_DIR."""
    model = os.path.expanduser(os.environ.get("DUST_MODEL") or "")
    mmproj = os.path.expanduser(os.environ.get("DUST_MMPROJ") or "")
    try:
        names = sorted(n for n in os.listdir(DIR) if n.lower().endswith(".gguf") and not n.startswith("."))
    except OSError:
        names = []
    if not model:
        mains = [n for n in names if not n.lower().startswith("mmproj")]
        best = sorted(mains, key=lambda n: (0 if "bf16" in n.lower() else 1 if "q8" in n.lower() else 2, n))
        model = os.path.join(DIR, best[0]) if best else ""
    if not mmproj:
        projs = [n for n in names if n.lower().startswith("mmproj")]
        mmproj = os.path.join(DIR, projs[0]) if projs else ""
    return (model if os.path.isfile(model) else ""), (mmproj if os.path.isfile(mmproj) else "")


def blender():
    path = os.environ.get("CHIMERA_BLENDER") or ""
    if path.endswith(".app"):
        path = os.path.join(path, "Contents", "MacOS", "Blender")
    return path if os.path.isfile(path) else ""


def blender_home(path):
    """What the sandbox has to let Blender read: its whole .app on a Mac, else the folder its program is in."""
    real = os.path.realpath(path)
    if ".app/" in real:
        return real[:real.index(".app/") + 4]
    return os.path.dirname(real)


def blender_version(path):
    home = blender_home(path)
    real = os.path.realpath(path)
    for place in (os.path.join(home, "Contents", "Resources"), home,
                  os.path.join(os.path.dirname(os.path.dirname(real)), "share", "blender")):
        try:
            names = os.listdir(place)
        except OSError:
            continue
        found = sorted((tuple(int(x) for x in n.split(".")) for n in names if re.fullmatch(r"\d+\.\d+", n)), reverse=True)
        if found:
            return found[0]
    return None


def sand3d_version():
    try:
        with open(os.path.join(SAND3D, "sand3d", "__init__.py"), encoding="utf-8") as f:
            m = re.search(r'__version__\s*=\s*"([^"]+)"', f.read())
        return m.group(1) if m else "?"
    except OSError:
        return ""


def probe():
    missing, reads = [], []
    if not (os.path.isfile(SERVER) and os.access(SERVER, os.X_OK)):
        missing.append("llama.cpp's llama-server isn't at %s: build llama.cpp (with Metal) there, or set DUST_LLAMA_SERVER" % SERVER)
    else:
        reads += [os.path.dirname(SERVER), os.path.dirname(os.path.realpath(SERVER))]
    model, mmproj = model_files()
    if not model:
        missing.append("Dust's GGUF isn't in %s: convert Sandflow/dust-research-v1-9b with llama.cpp's convert_hf_to_gguf.py there, or set DUST_DIR (see this Head's README)" % DIR)
    for f in (model, mmproj):
        if f:
            reads += [os.path.dirname(f), os.path.dirname(os.path.realpath(f))]
    v = sand3d_version()
    if not v:
        missing.append("Sand3D isn't at %s/sand3d: unpack Sand3D 1.7 (github.com/Sandflow-ai/sand3d) there, or set SAND3D_DIR" % SAND3D)
    elif not v.startswith("1."):
        missing.append("Dust writes for Sand3D 1.7, and %s has Sand3D %s" % (SAND3D, v))
    else:
        reads += [SAND3D, os.path.realpath(SAND3D)]
    b = blender()
    if not b:
        missing.append("Blender isn't installed on this computer, or Chimera hasn't found it: install Blender 5.2 (Models → Browse → Blender)")
    else:
        reads.append(blender_home(b))
        bv = blender_version(b)
        if bv and bv < OLDEST:
            missing.append("Chimera found Blender %d.%d, and Sand3D needs 4.5 or newer (5.2 is best)" % bv)
    reads = sorted(set(d for d in reads if os.path.isabs(d) and os.path.exists(d)))
    have = not missing
    caps = ["sand3d", "text-to-3d"] + (["picture-to-3d"] if have and mmproj else [])
    if have and not mmproj:
        missing.append("pictures: Dust's vision projector (mmproj-….gguf) isn't in %s, so only words work" % DIR)
    return {"have": have, "caps": caps, "missing": missing, "sandbox": {"read": reads}}


# ---- the request ----------------------------------------------------------------------------------------------

def asked(opts, words):
    """The options the words ask for, and the names of the others."""
    if not words.strip():
        return dict(opts), []
    kept = {k: v for k, v in opts.items()
            if (k not in SAYS or re.search(SAYS[k], words, re.I)) and (k != "size_mm" or size_from(words))}
    left = [k for k in opts if k not in kept and (k, opts[k]) not in (("form", "parts"), ("joints", False), ("tries", 3))]
    return kept, left


def to_mm(number, unit):
    unit = (unit or "").lower()
    unit = {"inches": "inch", "meters": "meter", "metres": "metre", "millimeters": "millimeter", "millimetres": "millimetre",
            "centimeters": "centimeter", "centimetres": "centimetre"}.get(unit, unit)
    return float(number.replace(",", ".")) * UNIT.get(unit, 0)


def size_from(words):
    """The longest side the words give the object, in millimetres, or 0."""
    best = 0.0
    for rx in SIZE_RES:
        for m in rx.finditer(words):
            g = m.groups()
            pairs = [(g[i], g[i + 1]) for i in range(0, len(g), 2) if g[i]]
            last = next((u for _, u in reversed(pairs) if u), "")
            best = max([best] + [to_mm(n, u or last) for n, u in pairs])
    return int(round(best))


LEAD = re.compile(r"^\s*(?:(?:hey|hi|ok|okay|please|pls|now|so|can you|could you|would you|will you|i want|i'd like|i would like|i need|let's|lets)\b[\s,]*)+", re.I)
DUST = re.compile(r"\b(?:use|using|ask|have|let)\s+(?:the\s+)?dust(?:\s*9b)?(?:\s+head)?(?:\s+(?:to|and|for))?\b|^\s*dust(?:\s*9b)?\s*[:,\-]\s*", re.I)
WORK = r"(?:(?:editable|simple|detailed|quick|procedural|low[- ]?poly|game[- ]?ready|parametric|3d|3-d|cad|sand3d|dust)\s+)*(?:models?|mesh(?:es)?|assets?|objects?|glbs?|programs?|parts?|props?|versions?)"
MAKE = re.compile(r"^\s*(?:make|create|generate|build|model|design|write|produce|give|get|draft|craft)\b(?:\s+(?:me|us))?\s*(?:(?:(?:a|an|the|some)\s+)?" + WORK + r"\s*(?:of|for|:|-|showing)\s*)?", re.I)
BARE = re.compile(r"^\s*(?:(?:a|an|the)\s+)?" + WORK + r"\s*(?:of|for|:|-)\s*", re.I)
TRAIL = re.compile(r"[\s,]*(?:in 3-?d|as an? (?:3-?d\s+)?(?:model|mesh|glb|asset)|as a glb|(?:using|via|with) (?:the )?(?:dust 9b|dust head|sand3d)|(?:using|via) dust)\s*[.!?]*\s*$", re.I)


def description(words):
    """The object as the person put it, for Dust's text prompt: what it is, then what it looks like."""
    d = words.strip()
    for _ in range(3):
        d = DUST.sub(" ", LEAD.sub("", d)).strip()
        d = re.sub(r"\s{2,}", " ", d)
    if re.match(r"(?:turn|convert|change|make|rebuild|recreate|model)\s+(?:this|it|that|these|them|the (?:picture|image|photo))\b", d, re.I):
        return ""  # about a picture that isn't here
    d = BARE.sub("", MAKE.sub("", d)).strip()
    d = re.sub(r"[\s,]*\b(?:please|pls|thanks|thank you)\b[\s.!]*$", "", d, flags=re.I)
    d = TRAIL.sub("", d).strip(" ,;:-")
    if len(d) < 3 or re.fullmatch(r"(?:(?:a|an|the|some|this|that|it)\s+)?(?:" + WORK + r"|it|this|that|one)\s*[.!?]*", d, re.I):
        return ""  # nothing but the asking ("make a 3d model")
    d = d[0].upper() + d[1:].rstrip("?! ")
    return d if d.endswith(".") else d + "."


def exif_turn(data):
    """A JPEG's EXIF orientation (1-8), 1 when it has none."""
    if data[:2] != b"\xff\xd8":
        return 1
    i = 2
    while i + 4 <= len(data):
        if data[i] != 0xFF:
            return 1
        marker, size = data[i + 1], struct.unpack(">H", data[i + 2:i + 4])[0]
        if marker == 0xE1 and data[i + 4:i + 10] == b"Exif\0\0":
            t = data[i + 10:i + 2 + size]
            try:
                end = "<" if t[:2] == b"II" else ">"
                ifd = struct.unpack(end + "I", t[4:8])[0]
                for k in range(struct.unpack(end + "H", t[ifd:ifd + 2])[0]):
                    e = t[ifd + 2 + 12 * k:ifd + 14 + 12 * k]
                    if struct.unpack(end + "H", e[:2])[0] == 0x0112:
                        v = struct.unpack(end + "H", e[8:10])[0]
                        return v if 1 <= v <= 8 else 1
            except struct.error:
                return 1
            return 1
        if marker in (0xDA, 0xD9):
            return 1
        i += 2 + size
    return 1


def slug(text, fallback="object"):
    words = re.findall(r"[a-z0-9]+", text.lower())
    words = [w for w in words if w not in ("a", "an", "the", "of", "with", "and", "for", "in", "on", "to")][:5]
    return "-".join(words)[:48].strip("-") or fallback


# ---- Dust on llama.cpp ----------------------------------------------------------------------------------------

def free_gb():
    """Memory a new program could have now: free, inactive, speculative and purgeable pages (vm_stat)."""
    try:
        out = subprocess.run(["/usr/bin/vm_stat"], capture_output=True, text=True, timeout=10).stdout
        page = int(re.search(r"page size of (\d+)", out).group(1))
        pages = sum(int(m.group(2)) for m in re.finditer(r"Pages (free|inactive|speculative|purgeable):\s+(\d+)", out))
        return pages * page / 1e9
    except Exception:
        return None


class Server:
    def __init__(self, model, mmproj, port, log_path):
        self.port, self.log_path = port, log_path
        cmd = [SERVER, "-m", model, "--host", "127.0.0.1", "--port", str(port), "-c", str(CONTEXT), "-ngl", "99",
               "-np", "1", "-fa", "on", "--cache-ram", "0"]
        if mmproj:
            cmd += ["--mmproj", mmproj]
        env = {k: v for k, v in os.environ.items() if k in ("HOME", "PATH", "TMPDIR", "LANG")}
        self.log = open(log_path, "wb")
        self.proc = subprocess.Popen(cmd, stdin=subprocess.DEVNULL, stdout=self.log, stderr=subprocess.STDOUT, env=env,
                                     cwd=os.path.dirname(log_path))

    def tail(self, n=3000):
        try:
            with open(self.log_path, "rb") as f:
                f.seek(0, 2)
                f.seek(max(0, f.tell() - n))
                return f.read().decode("utf-8", "replace")
        except OSError:
            return ""

    def why(self):
        lines = [l for l in self.tail().splitlines() if l.strip()]
        bad = [l for l in lines if re.search(r"error|failed|abort|out of memory|unable", l, re.I)]
        return (bad or lines or ["(no log)"])[-1].strip()[:300]

    def marker(self):
        """The text this server reads as a picture's place (its /props say; newer servers choose one at start)."""
        try:
            c = http.client.HTTPConnection("127.0.0.1", self.port, timeout=10)
            c.request("GET", "/props")
            r = c.getresponse()
            props = json.loads(r.read() or b"{}") if r.status == 200 else {}
            c.close()
            return props.get("media_marker") or MEDIA
        except (OSError, ValueError, http.client.HTTPException):
            return MEDIA

    def wait_ready(self, limit, t0, span):
        while time.time() - t0 < limit:
            if self.proc.poll() is not None:
                raise RuntimeError("llama.cpp's server stopped while loading Dust (exit %d): %s" % (self.proc.returncode, self.why()))
            try:
                c = http.client.HTTPConnection("127.0.0.1", self.port, timeout=5)
                c.request("GET", "/health")
                r = c.getresponse()
                body = r.read()
                c.close()
                if r.status == 200 and b"ok" in body:
                    return
            except (OSError, http.client.HTTPException):
                pass
            a, b = span
            if int(time.time() - t0) % 4 == 0:
                progress(a + (b - a) * min(1.0, (time.time() - t0) / 40), "Loading Dust 9B on this Mac's GPU, %s so far" % clock(time.time() - t0))
            time.sleep(1.0)
        raise RuntimeError("Dust didn't finish loading in %s: %s" % (clock(limit), self.why()))

    def write(self, prompt, pictures, temperature, seed, span, label):
        """Dust's program for the prompt, streamed: (text, facts about how it went)."""
        body = {"prompt": {"prompt_string": prompt, "multimodal_data": pictures} if pictures else prompt,
                "n_predict": MOST, "temperature": temperature, "seed": seed, "stream": True, "cache_prompt": True}
        if temperature > 0:
            body.update(top_k=40, top_p=0.95, min_p=0.05)
        c = http.client.HTTPConnection("127.0.0.1", self.port, timeout=600)
        c.request("POST", "/completion", json.dumps(body), {"Content-Type": "application/json"})
        r = c.getresponse()
        if r.status != 200:
            raise RuntimeError("llama.cpp's server refused the prompt (%d): %s" % (r.status, r.read()[:400].decode("utf-8", "replace")))
        text, last, t0, tokens, final, buf = [], 0.0, time.time(), 0, {}, b""
        while True:
            chunk = r.read1(65536)
            if not chunk:
                break
            buf += chunk
            while b"\n" in buf:
                line, buf = buf.split(b"\n", 1)
                line = line.strip()
                if not line.startswith(b"data:"):
                    continue
                try:
                    ev = json.loads(line[5:])
                except ValueError:
                    continue
                if ev.get("content"):
                    text.append(ev["content"])
                    tokens += 1
                if ev.get("stop"):
                    final = ev
            if time.time() - last >= 4:
                a, b = span
                got = "".join(text)
                progress(a + (b - a) * min(1.0, tokens / 3500), "%s: %d lines, %s tokens, %s so far"
                         % (label, got.count("\n") + 1 if got else 0, "{:,}".format(tokens), clock(time.time() - t0)))
                last = time.time()
        c.close()
        t = final.get("timings") or {}
        return "".join(text), {"tokens": final.get("tokens_predicted") or tokens, "prompt_tokens": final.get("tokens_evaluated"),
                               "seconds": round(time.time() - t0, 1), "tok_s": t.get("predicted_per_second"),
                               "cut": final.get("stop_type") == "limit" or bool(final.get("truncated"))}

    def stop(self):
        if self.proc.poll() is None:
            self.proc.send_signal(signal.SIGINT)
            try:
                self.proc.wait(10)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                self.proc.wait()
        self.log.close()


def the_program(text):
    """The program in Dust's reply (the reply is the program, but a fence around it is taken off)."""
    m = re.search(r"```(?:python|py)?[ \t]*\n(.*?)(?:```|\Z)", text, re.S)
    return (m.group(1) if m else text).strip() + "\n"


# ---- Blender ------------------------------------------------------------------------------------------------

def blender_run(script, args, cache, span, limit):
    env = dict(os.environ, BLENDER_USER_RESOURCES=os.path.join(cache, "blender"))
    env.pop("PYTHONPATH", None)
    cmd = [blender(), "-b", "--factory-startup", "--disable-autoexec", "--python-exit-code", "1", "--python", script, "--"] + args
    proc = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env, start_new_session=False)
    log, fired = [], []

    def kill():
        fired.append(True)
        proc.kill()

    timer = threading.Timer(limit, kill)
    timer.start()
    try:
        for raw in proc.stdout:
            line = raw.decode("utf-8", "replace").rstrip()
            if line.startswith("PROGRESS "):
                _, fraction, message = line.split(" ", 2)
                a, b = span
                progress(a + (b - a) * float(fraction), message)
            else:
                log.append(line)
        proc.wait()
    finally:
        timer.cancel()
    return proc.returncode, log, bool(fired)


def fit_picture(image, work, cache):
    data = base64.b64decode(image["data_base64"])
    ext = os.path.splitext(image.get("name") or "")[1].lower()
    if ext not in (".png", ".jpg", ".jpeg", ".webp"):
        ext = ".png" if data[:8] == b"\x89PNG\r\n\x1a\n" else ".jpg" if data[:2] == b"\xff\xd8" else ".webp"
    src, dst = os.path.join(work, "input" + ext), os.path.join(work, "fitted.png")
    with open(src, "wb") as f:
        f.write(data)
    code, log, _ = blender_run(os.path.join(HERE, "picture.py"), [src, dst, str(exif_turn(data))], cache, (0.03, 0.06), 180)
    ok = [l for l in log if l.startswith("PICTURE_OK ")]
    if code != 0 or not ok or not os.path.isfile(dst):
        raise ValueError("Blender couldn't read the picture: " + ("\n".join(l for l in log if "Error" in l or "FAILED" in l)[-400:] or "exit %d" % code))
    w, h, W, H = (int(x) for x in ok[-1].split()[1:5])
    with open(dst, "rb") as f:
        return base64.b64encode(f.read()).decode(), (w, h, W, H)


def build(program, work, name, cache, span, k):
    """Build the program in Blender, in a folder of this try's own: (facts, None, folder) or (facts, why it didn't, folder)."""
    stage = os.path.join(work, "build-%d" % k)
    path = os.path.join(work, "try-%d.py" % k)
    with open(path, "w", encoding="utf-8") as f:
        f.write(program)
    shutil.rmtree(stage, ignore_errors=True)
    os.makedirs(stage)
    code, log, timed_out = blender_run(os.path.join(HERE, "build.py"), [path, stage, SAND3D, name], cache, span, BUILD_SECONDS)
    try:
        with open(os.path.join(cache, "last-build.log"), "w") as f:
            f.write("\n".join(log))
    except OSError:
        pass
    try:
        with open(os.path.join(stage, "facts.json")) as f:
            facts = json.load(f)
    except (OSError, ValueError):
        facts = {}
    if timed_out:
        return facts, "it took over %s to build" % clock(BUILD_SECONDS), stage
    if code != 0 or facts.get("error") or not os.path.isfile(os.path.join(stage, name + ".glb")):
        errs = [l for l in log if "Error" in l or "error" in l][-3:]
        return facts, facts.get("error") or ("Blender stopped (exit %d): %s" % (code, " / ".join(errs) or "no message")), stage
    return facts, None, stage


# A request for several things, whose pieces needn't touch ("a set of three bowls").
SEVERAL = re.compile(r"\b(?:set|pair|collection|group|kit|stack|pile|row|couple) of\b|\b(?:two|three|four|five|six|seven|eight|nine|ten|\d+) (?:separate |loose |matching )?\w+s\b", re.I)


def apart_words(facts):
    names = facts.get("apart") or []
    return "%d pieces that don't touch%s" % (facts.get("pieces") or 0, (" (" + ", ".join(names[:5]) + (" and more" if len(names) > 5 else "") + " stand apart)") if names else "")


# ---- the run ------------------------------------------------------------------------------------------------

def run(req, out_dir):
    t0 = time.time()
    p = probe()
    if not p["have"]:
        return {"ok": False, "error": "Dust can't run on this computer: " + "; ".join(p["missing"]), "retryable": True}, 3
    image = req.get("image") if (req.get("image") or {}).get("data_base64") else None
    words = (req.get("request") or "").strip()
    opts, left = asked(req.get("options") or {}, words)
    if image and "picture-to-3d" not in p["caps"]:
        return {"ok": False, "error": "Dust can't take pictures on this computer: " + "; ".join(p["missing"]), "retryable": True}, 3
    what = "" if image else description(words)
    if not image and not what:
        return {"ok": False, "error": "Say what object to make (what it is, then what it looks like), or attach a picture of one.", "retryable": False}, 2

    form = opts.get("form") if opts.get("form") in ("parts", "flat") else "parts"
    joints = bool(opts.get("joints")) if isinstance(opts.get("joints"), bool) else False
    size = size_from(words)  # the words' own size, never the reader's reading of it
    if not words.strip() and isinstance(opts.get("size_mm"), (int, float)) and 1 <= opts["size_mm"] <= 1e6:
        size = int(opts["size_mm"])
    tries = max(1, min(5, int(opts.get("tries") or 3)))
    seed = int(opts["seed"]) if isinstance(opts.get("seed"), int) else random.randint(1, 2**31 - 1)
    header = {"task": "generate", "lang": "sand3d", "version": "1.x.x", "form": form, "joints": joints}
    if size:
        header["largest_dimension"] = size
    header = json.dumps(header, separators=(",", ":"))

    work = os.path.join(out_dir, ".work")
    os.makedirs(work, exist_ok=True)
    cache = os.environ.get("CHIMERA_CACHE") or os.path.join(work, "cache")
    os.makedirs(os.path.join(cache, "blender"), exist_ok=True)
    progress(0.01, "Starting Dust")

    pictures, fitted = [], None
    if image:
        try:
            b64, fitted = fit_picture(image, work, cache)
        except ValueError as e:
            return {"ok": False, "error": str(e), "retryable": False}, 2
        pictures = [b64]
    user = header + "\n\n" + ("\n".join([MEDIA] * len(pictures)) if pictures else what)
    prompt = "<|im_start|>system\n%s<|im_end|>\n<|im_start|>user\n%s<|im_end|>\n<|im_start|>assistant\n" % (SYSTEM, user)
    name = slug(os.path.splitext(image.get("name") or "")[0] if image else what)

    model, mmproj = model_files()
    need = (os.path.getsize(model) + (os.path.getsize(mmproj) if mmproj else 0)) / 1e9 + 1.5
    have = free_gb()
    if have is not None and have < need:
        return {"ok": False, "error": "Dust needs about %.0f GB of memory and %.0f GB is free right now: try again once a big model has been let go." % (need, have), "retryable": True}, 1

    port = int(os.environ.get("CHIMERA_PORT") or 0)
    if not port:
        return {"ok": False, "error": "Chimera gave this run no port of its own (CHIMERA_PORT): the Head needs \"network\": \"local-ports\".", "retryable": False}, 3
    server = Server(model, mmproj if pictures else "", port, os.path.join(work, "server.log"))
    several = bool(SEVERAL.search(words))
    tried, best, program, gap_tries, made = [], None, "", 0, 0  # best: (pieces, try, facts, program, folder, how it was written)
    try:
        server.wait_ready(600, time.time(), (0.06, 0.14))
        if pictures:
            prompt = prompt.replace(MEDIA, server.marker())
        for k in range(tries):
            made = k + 1
            label = "Dust is writing the program" if k == 0 else "Writing it again (try %d of %d)" % (k + 1, tries)
            top = 0.14 + 0.7 * (k + 1) / tries
            span_write = (0.14 + 0.7 * k / tries, top - 0.12 / tries)
            text, wrote = server.write(prompt, pictures, 0.0 if k == 0 else 0.6, seed + k, span_write, label)
            program = the_program(text)
            if wrote["cut"]:
                tried.append((k, "was cut off at %s tokens" % "{:,}".format(wrote["tokens"])))
                continue
            facts, why, stage = build(program, work, name, cache, (top - 0.12 / tries, top), k)
            if why is not None:
                tried.append((k, "didn't build (%s)" % why[:240] if not why.startswith("it took") else why[3:]))
                continue
            n = facts.get("pieces") or 1
            if best is None or n < best[0]:
                best = (n, k, facts, program, stage, wrote)
            if n <= 1 or several:
                break
            tried.append((k, "came out in %d pieces that don't touch" % n))
            gap_tries += 1  # a model that came apart is written again while tries are left; the one in fewest pieces is kept
    except (OSError, http.client.HTTPException, RuntimeError) as e:
        return {"ok": False, "error": "%s: %s" % (type(e).__name__, e) if isinstance(e, http.client.HTTPException) else str(e), "retryable": True}, 1
    finally:
        server.stop()
        try:
            shutil.copyfile(os.path.join(work, "server.log"), os.path.join(cache, "last-server.log"))
        except OSError:
            pass

    if best is None:
        keep = os.path.join(cache, "last-programs")
        shutil.rmtree(keep, ignore_errors=True)
        os.makedirs(keep, exist_ok=True)
        with open(os.path.join(keep, name + ".py"), "w", encoding="utf-8") as f:
            f.write(program)
        return {"ok": False, "error": "None of Dust's %d programs built: %s. The last one is in %s." % (
            len(tried), "; ".join("try %d %s" % (k + 1, why) for k, why in tried), keep), "retryable": False}, 1

    pieces, chosen, facts, program, stage, wrote = best
    for f in os.listdir(stage):
        if f != "facts.json":
            shutil.move(os.path.join(stage, f), os.path.join(out_dir, f))
    head = ("# Written by Dust 9B (Sandflow) from %s\n# Build it with Sand3D 1.7 in Blender 5.2: run it (a program that only defines functions gets a call\n"
            "# of its first one, the whole object), then s3d.export(<what it returned>, \"%s.glb\").\n") % (
        "a picture." if image else "the words " + json.dumps(what), name)
    with open(os.path.join(out_dir, name + ".py"), "w", encoding="utf-8") as f:
        f.write(head + program)
    files = [{"path": name + ".glb"}]
    if facts.get("preview") and os.path.isfile(os.path.join(out_dir, facts["preview"])):
        files.append({"path": facts["preview"]})
    files.append({"path": name + ".py"})
    for extra in (name + ".trace.json",):
        try:
            os.remove(os.path.join(out_dir, extra))
        except OSError:
            pass
    shutil.rmtree(work, ignore_errors=True)

    size_m = facts.get("size_m")
    dims = " × ".join("%.2f" % v for v in size_m) + " m" if size_m else "its size unknown"
    parts = facts.get("parts") or []
    said = "Dust 9B wrote a Sand3D program of %d lines for %s (%s tokens in %s), and Blender built it: %s, %s triangles, %d part%s. It's %s; the program is %s: change a number in it and build it again with Sand3D 1.7 for a variant." % (
        facts.get("lines", program.count("\n")), "the picture" if image else "“%s”" % what, "{:,}".format(wrote.get("tokens") or 0),
        clock(wrote.get("seconds") or 0), dims, "{:,}".format(facts.get("triangles", 0)), len(parts), "" if len(parts) == 1 else "s",
        name + ".glb", name + ".py")
    if tried:
        said += " Dust wrote it %d times (%s); the model here is from try %d." % (
            made, "; ".join("try %d %s" % (k + 1, why) for k, why in tried), chosen + 1)
    if pieces > 1 and not several:
        said += " It has %s: look at it before using it, or ask again." % apart_words(facts)
    if fitted and (fitted[0], fitted[1]) != (fitted[2], fitted[3]):
        said += " It saw the picture at %d × %d, as Dust was trained." % (fitted[2], fitted[3])
    if size:
        said += " Its longest side was asked to be %s mm." % "{:,}".format(size)
    if left:
        said += " Left out, since the words didn't ask for them: %s." % ", ".join(left)
    said += " %s in all." % clock(time.time() - t0)
    progress(1.0, "Done")
    return {"ok": True, "summary": said, "files": files}, 0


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
