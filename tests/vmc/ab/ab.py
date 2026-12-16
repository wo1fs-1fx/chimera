"""The regression A/B of ChimeraVMC (docs/vmc-plan.md, section 10): does the visual memory stop a local
model undoing its own earlier fixes over many rounds?

A simulated person (person.py) asks qwen3.8:27b, straight to Ollama, for a machine built with the
machine kit (tests/blender-machines, through kitcopy.py's copy, which takes name= on a call), then for
12 rounds of fixes, one or two of check.py's problems a round, and every third round something next to an
earlier fix. The chat is compacted every 4 rounds as a long session is (app/compact.go's prompt and
framing): the system prompt, the first request, a summary, the last two rounds whole.

    python3 ab.py round0 --machine excavator --run 1         # the first build, shared by every arm of the run
    python3 ab.py run --machine excavator --run 1 --arm A    # 12 rounds (picks up where it stopped)
    python3 ab.py unload                                     # lets go of the model if nobody else uses it

Arms: A the chat alone; B the chat plus the visual memory's brief (chimera vmc brief --formula qwen: its
words and its pictures, sent as Chimera's chat sends them); B2 the brief's words alone (--formula words);
C B with --ratchet. Every arm also snaps each round's build into a visual memory of its own (A and B2's
and C's too), so its broken settlements are measured whatever the model was shown.

The rerun (Dec 15, afternoon; rerun.py): W the brief's words alone (--formula words) from a visual memory
started with --grid off, so no cube-grid lines reach the model, while a second memory of the same project
(.vmc-grid, the grid on, never shown) snaps the same rounds so W's back and forth is measured too; G the
brief's words alone from a memory with the cube grid on (its BACK AND FORTH, cube and still-and-busy lines
included). A's own memory has the grid on (the binary's default).

Everything goes in $VMC_AB_DIR (default: this session's scratch folder): runs/<machine>-r<n>/round0 and
runs/<machine>-r<n>-<arm>/ (project/ with the subject and its .vmc ledger, rounds/NN/ with every request,
reply, build, render and check, state.json, log.jsonl)."""
import argparse, base64, datetime, hashlib, io, json, os, re, shutil, subprocess, sys, time, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
SCRATCH = os.environ.get("VMC_AB_DIR", "/tmp/chimera-vmc/ab")
KITDIR = os.path.join(SCRATCH, "kit")
CHIMERA = os.environ.get("VMC_AB_CHIMERA", os.path.join(SCRATCH, "run", "chimera-ab"))
BLENDER = os.environ.get("BLENDER", "/Applications/Blender 3.app/Contents/MacOS/Blender")
os.environ["BLENDER"] = BLENDER  # render.py reads it when imported
OLLAMA = "http://127.0.0.1:11434"
APP = "http://127.0.0.1:7470"
MODEL = os.environ.get("VMC_AB_MODEL", "qwen3.8:27b")
NUM_CTX, TEMP, KEEP = 32768, 0.2, "3m"
ROUNDS = 12
COMPACT_EVERY, KEEP_ROUNDS = 4, 2
REPLY_MAX = 4096  # a build is 600-1,300 tokens; a reply that loops stops here (and is counted)
WITH_SHEET = os.environ.get("VMC_AB_SHEET") == "1"  # the spec sheet in the first request (see first_request)
REQUEST_PICTURES = 8  # Chimera's ollamaRequestPictures
BRIEF_TOKENS = 1500   # vmcBriefMaxTokens: the smaller of it and a tenth of the window (3,276)
BUSY_LEFT = 240       # a model kept loaded longer than this was just used by someone else (ours keep 3 minutes)
BRIEFED = ("B", "C", "B2", "W", "G")  # the arms shown the visual memory's brief
WORDS_ONLY = ("B2", "W", "G")         # ... as words alone (--formula words)
GRID_OFF = ("W",)                     # the arms whose shown memory has no cube grid (init --grid off)
MEASURE_DIR = ".vmc-grid"             # W's second memory, the grid on, never shown: measures its back and forth

sys.path.insert(0, HERE)
import kitcopy  # noqa: E402

kitcopy.write(KITDIR)
sys.path.insert(0, KITDIR)
from check import feedback, problems as check_problems, score as check_score  # noqa: E402
from prompts import prompt  # noqa: E402
from render import render  # noqa: E402
import person as P  # noqa: E402

SYSTEM = ("You help a person build a machine in Blender with their machine kit, one round at a time. Each round they say what "
          "to change, and you answer with the whole def build(k): again in one ```python block.")

NAME_RULE = ("- Give every k.<call> a name= for the part it makes (name=\"Boom\", name=\"Counterweight\", name=\"Front_Wheels\"): "
             "one short name per part, and keep each part's name from round to round.\n")

EXAMPLE_NAMED = '''def build(k):
    # A small forestry forwarder, about 6 m long, 2.4 m wide, 3 m tall.
    # Wheels first: everything else sits on them.
    k.wheels(x=2.0, radius=0.65, width=0.5, spread=1.9, name="Front_Wheels")
    k.wheels(x=-1.8, radius=0.65, width=0.5, spread=1.9, name="Rear_Wheels")
    # Frame between the wheels; its height range covers the axles (z = radius).
    k.block(x0=-2.9, x1=2.9, z0=0.5, z1=0.95, width=1.3, color=k.DARK, name="Frame")
    # Engine hood and cab stand on the frame: z0 = the frame's top.
    k.block(x0=1.8, x1=3.0, z0=0.95, z1=1.7, width=1.4, name="Engine_Hood")
    k.cab(x0=0.35, x1=1.8, z0=0.95, height=1.75, width=1.6, name="Cab")
    # Log bunk on the rear frame, with stakes.
    k.block(x0=-2.9, x1=-0.55, z0=0.95, z1=1.08, width=2.2, color=k.DARK, name="Log_Bunk")
    for x in (-2.75, -0.7):
        for y in (-1.02, 1.02):
            k.beam(start=(x, y, 1.0), end=(x, y, 1.9), width=0.1, height=0.1, name="Stake")
    # Crane: a column on the frame, a jointed arm reaching back, a ram, a grapple at the end.
    k.block(x0=-0.45, x1=0.25, z0=0.95, z1=2.15, width=0.5, color=k.DARK, name="Crane_Column")
    tip = k.arm(points=[(-0.1, 2.05), (-1.25, 2.95), (-2.4, 2.35)], width=0.2, height=0.28, name="Crane_Arm")
    k.hydraulic(start=(-0.3, 0, 1.4), end=(-0.85, 0, 2.64), name="Crane_Ram")
    x, z = tip
    k.shape(points=[(x - 0.4, z - 0.6), (x + 0.4, z - 0.6), (x + 0.12, z + 0.05), (x - 0.12, z + 0.05)], width=0.7, color=k.DARK, name="Grapple")'''

# Chimera's own words (app/compact.go, app/vmc_chat_brief.go, app/engine_pictures.go), so the chat goes as it would there.
COMPACT_PROMPT = open(os.path.join(HERE, "compact_prompt.txt")).read().strip() if os.path.exists(os.path.join(HERE, "compact_prompt.txt")) else None
COMPACT_WORDS, COMPACT_READ_MAX, COMPACT_MSG_MAX, COMPACT_ASKS_MAX = 900, 72000, 8000, 6000
BRIEF_CLOSING = "If you change it, end your reply with a short block fenced as ```vmc saying what you changed and why, one line each."
BRIEF_PICTURES_GONE = "[Chimera: the visual memory's pictures shown with this message can't reach you now.]"


def now():
    return time.strftime("%Y-%m-%d %H:%M:%S")


def first_request(kind):
    p = prompt(kind)
    anchor = "- Use only these helpers. Don't import bpy, and don't make cameras, lights or ground.\n"
    if p.count(anchor) != 1:
        raise SystemExit("prompts.py changed: no anchor for the name rule")
    p = p.replace(anchor, anchor + NAME_RULE)
    with open(os.path.join(KITDIR, "example.py")) as f:
        example = f.read().strip()
    if p.count(example) != 1:
        raise SystemExit("prompts.py changed: the worked example isn't in the prompt once")
    p = p.replace(example, EXAMPLE_NAMED)
    if WITH_SHEET:
        return p
    # Without the spec sheet: given it, qwen3.8 copied it and the first build was already clean (score 0,
    # tried on the excavator), leaving the person nothing to correct. So the person hands the sheet over a
    # problem at a time (check.py's sentences carry the sheet's numbers), as a long session goes.
    from spec import text as sheet_text
    block = ("- Follow this spec sheet (metres, in your coordinates; add the frame, rams and details around it):\n" +
             sheet_text(kind) + "\n")
    if p.count(block) != 1:
        raise SystemExit("prompts.py changed: the spec sheet isn't in the prompt once")
    return p.replace(block, "")


# ---------- the code in a reply (batch.py's code_in, as it is) ----------

def code_in(reply):
    import html
    blocks = [(len(b), b) for b in re.findall(r"```(?:python|py)[ \t]*\n(.*?)```", reply, re.S | re.I) if "def build" in b]
    if blocks:
        return max(blocks)[1]
    text = html.unescape(reply)
    m = re.search(r"^([ \t]*)def build[ \t]*\(", text, re.M)
    if not m:
        return ""
    indent = len(m.group(1))
    lines = text[m.start():].split("\n")
    out = [lines[0][indent:]]
    for line in lines[1:]:
        if line.strip() and len(line) - len(line.lstrip()) <= indent and not line.lstrip().startswith("#"):
            break
        out.append(line[indent:])
    return "\n".join(out).rstrip() + "\n"


def vmc_note_in(reply):
    m = re.findall(r"```vmc[ \t]*\n(.*?)```", reply, re.S | re.I)
    return m[-1].strip() if m else ""


# ---------- Ollama and the user's Chimera ----------

def get(url, timeout=15):
    with urllib.request.urlopen(url, timeout=timeout) as r:
        return json.load(r)


def post(url, body, timeout=1800):
    req = urllib.request.Request(url, data=json.dumps(body).encode(), headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.load(r)


def when(s):
    s = s.strip().replace("Z", "+00:00")
    if "." in s:
        head, rest = s.split(".", 1)
        n = 0
        while n < len(rest) and rest[n].isdigit():
            n += 1
        s = head + "." + rest[:n][:6].ljust(6, "0") + rest[n:]
    t = datetime.datetime.fromisoformat(s)
    return t if t.tzinfo else t.replace(tzinfo=datetime.timezone.utc)


def busy():
    """Why the model can't be asked now ([] when it can): someone else's model just used, a chat reply being
    written in the user's Chimera, or network work running here (GET requests only)."""
    why = []
    t = datetime.datetime.now(datetime.timezone.utc)
    try:
        for m in get(OLLAMA + "/api/ps").get("models", []):
            left = (when(m["expires_at"]) - t).total_seconds()
            if left > BUSY_LEFT:
                why.append("%s loaded and kept %.0f s more (someone else just used it)" % (m["name"], left))
    except Exception as e:
        why.append("Ollama didn't answer /api/ps: %s" % e)
    try:
        for s in get(APP + "/api/sessions"):
            if s.get("pending"):
                age = (t - when(s["updated"])).total_seconds()
                if age < 3600:
                    why.append("chat %s has a reply being written (updated %.0f s ago)" % (s["id"], age))
    except Exception as e:
        why.append("Chimera's chat list didn't answer: %s" % e)
    try:
        running = ((get(APP + "/api/state").get("lending") or {}).get("running")) or []
        if running:
            why.append("Chimera is running network work here: %s" % json.dumps(running)[:200])
    except Exception as e:
        why.append("Chimera's state didn't answer: %s" % e)
    return why


def wait_idle():
    waited = 0
    while True:
        why = busy()
        if not why:
            return waited
        with open(os.path.join(SCRATCH, "logs", "waits.jsonl"), "a") as f:
            f.write(json.dumps({"at": now(), "busy": why}) + "\n")
        print("  busy, waiting a minute: " + "; ".join(why), flush=True)
        time.sleep(60)
        waited += 60


def chat_call(messages, seed, num_predict, purpose):
    """One request to Ollama, waiting first while anyone else uses it. Returns (text, stats)."""
    waited = wait_idle()
    body = {"model": MODEL, "messages": messages, "stream": False, "think": False, "keep_alive": KEEP,
            "options": {"temperature": TEMP, "num_ctx": NUM_CTX, "num_predict": num_predict, "seed": seed}}
    t0 = time.time()
    r = post(OLLAMA + "/api/chat", body)
    stats = {k: r.get(k) for k in ("prompt_eval_count", "eval_count", "total_duration", "load_duration", "prompt_eval_duration",
                                   "eval_duration", "done_reason")}
    stats.update(seconds=round(time.time() - t0, 1), waited=waited, purpose=purpose, num_predict=num_predict, seed=seed)
    return (r.get("message") or {}).get("content") or "", stats


def seed_of(*parts):
    return int(hashlib.sha256("|".join(map(str, parts)).encode()).hexdigest()[:7], 16)


# ---------- render and check ----------

def attempt(kind, reply, rdir, tag):
    """Renders and checks one reply's build. Returns (record, info, problems as person.Problem or None)."""
    code = code_in(reply)
    rec = {"tag": tag, "chars": len(reply)}
    if not code:
        rec.update(ok=False, error="the reply had no def build(k):")
        return rec, None, None
    path = os.path.join(rdir, tag + ".py")
    with open(path, "w") as f:
        f.write(code)
    png = os.path.join(rdir, tag + ".png")
    t0 = time.time()
    info = render(path, png, base=os.path.join(SCRATCH, "tmp"))
    rec["render_s"] = round(time.time() - t0, 1)
    with open(os.path.join(rdir, tag + ".info.json"), "w") as f:
        json.dump(info, f)
    if not info.get("ok"):
        rec.update(ok=False, error=info.get("error") or "the render failed")
        return rec, info, None
    if info.get("shape_error") or not info.get("shape"):
        rec.update(ok=False, error="the kit couldn't measure the shape: %s" % (info.get("shape_error") or "no facts"))
        return rec, info, None
    found = check_problems(kind, info)
    probs = P.parse(found, info)
    rec.update(ok=True, score=check_score(found), problems=[p.as_dict() for p in probs], warnings=info.get("warnings"),
               size=info.get("size"), parts=len(info["shape"]["parts"]))
    return rec, info, probs


def retry_words(rec, probs):
    """What goes back within the round (batch.py's words), or None: a build that fails, or one the kit
    left calls out of."""
    if not rec.get("ok"):
        return ("Running that in Blender failed:\n```\n%s\n```\nThis is Blender Python, not a web page. Fix it and send the whole "
                "def build(k): again in one ```python block, using only the helpers listed." % (rec.get("error") or "")[:900])
    left = [(p.weight, p.sentence) for p in probs if p.weight == "warning"]
    if left:
        return feedback(left)
    return None


# ---------- the chat as sent ----------

def shorten_for_summary(s, mx):
    def cut(m):
        lines = m.group(2).rstrip("\n").split("\n")
        if len(lines) <= 40:
            return m.group(0)
        return "```" + m.group(1) + "\n" + "\n".join(lines[:18]) + "\n[… %d lines left out here …]\n" % (len(lines) - 24) + "\n".join(lines[-6:]) + "\n```"
    s = re.sub(r"(?s)```([^\n`]*)\n(.*?)```", cut, s)
    if len(s) > mx:
        head, tail = mx * 3 // 4, mx // 4
        s = s[:head] + "\n[… %s characters left out here …]\n" % format(len(s) - head - tail, ",") + s[len(s) - tail:]
    return s


def transcript(chat, comp, frm, upto):
    parts = []
    for i in range(frm, upto):
        m = chat[i]
        who = "The person" if m["role"] == "user" else "The model (%s)" % MODEL
        parts.append(("### Message %d, %s" % (i + 1, who), m["content"]))
    budget, out = COMPACT_READ_MAX, [None] * len(parts)
    for i in range(len(parts) - 1, -1, -1):
        full = parts[i][0] + "\n\n" + shorten_for_summary(parts[i][1], COMPACT_MSG_MAX)
        if len(full) <= budget:
            out[i], budget = full, budget - len(full)
            continue
        line = parts[i][1].split("\n", 1)[0].strip()
        if len(line) > 200:
            line = line[:200] + "…"
        out[i] = parts[i][0] + " (cut for length): " + line
        budget -= len(out[i])
    b = ""
    if comp and comp["upto"] <= upto and frm == comp["upto"]:
        b = "### The summary of the part before these messages (keep what still matters)\n\n" + comp["summary"] + "\n\n"
    return b + "\n\n".join(out)


def compact_asks(chat, frm, upto):
    out, left = [], COMPACT_ASKS_MAX
    for i in range(upto - 1, frm - 1, -1):
        m = chat[i]
        if m["role"] != "user" or not m["content"].strip():
            continue
        t = m["content"].strip()
        if len(t) > 1000:
            t = t[:1000] + "…"
        if len(t) > left:
            break
        out.append("- (message %d) %s" % (i + 1, t.replace("\n", "\n  ")))
        left -= len(t)
    return "\n".join(out)


def compaction_text(c):
    t = ("[Chimera: to save room, messages 2 to %d of this chat were shortened to the summary below, written by %s on %s. "
         "It's background: the person's newest message is the one to answer.]\n\n%s" % (c["upto"], c["model"], c["at_words"], c["summary"].strip()))
    if c.get("asks"):
        t += "\n\n## The person's own messages in that part, newest first\n\n" + c["asks"]
    return t


def pictures_b64(paths):
    out = []
    for p in paths:
        with open(p, "rb") as f:
            out.append(base64.b64encode(f.read()).decode())
    return out


def sent(chat, comp):
    """The messages Ollama gets, as Chimera sends a chat: the system note, the first message, the summary
    in place of messages[1:upto] (and the briefs of every message from before the compaction gone), the
    rest; the briefs' pictures newest first, 8 a request, a message whose don't all fit getting the fixed
    line in their place. Returns (messages, pictures sent, their tokens)."""
    msgs = chat
    if comp:
        msgs = [chat[0], {"role": "assistant", "content": compaction_text(comp), "seq": comp["seq"]}] + chat[comp["upto"]:]
    out = []
    for m in msgs:
        brief = m.get("brief") or ""
        pics = list(m.get("pics") or [])
        if comp and m.get("seq", 0) <= comp["seq"] and m is not msgs[0]:
            brief, pics = "", []  # briefAfter
        out.append({"role": m["role"], "content": m["content"] + ("\n\n" + brief if brief else ""), "_pics": pics, "_tokens": m.get("pic_tokens") or []})
    left, n, tok = REQUEST_PICTURES, 0, 0
    for m in reversed(out):
        pics = m.pop("_pics")
        tks = m.pop("_tokens")
        if not pics or m["role"] != "user":
            continue
        if len(pics) <= left:
            m["images"] = pictures_b64(pics)
            left -= len(pics)
            n += len(pics)
            tok += sum(tks)
        else:
            m["content"] = BRIEF_PICTURES_GONE + "\n\n" + m["content"]
    return [{"role": "system", "content": SYSTEM}] + out, n, tok


def est_tokens(messages):
    t = 0
    for m in messages:
        t += len(m["content"]) / 3.3 + 8
    return int(t)


# ---------- the visual memory ----------

def vmc(args, timeout=600):
    t0 = time.time()
    p = subprocess.run([CHIMERA, "vmc"] + args, capture_output=True, text=True, timeout=timeout)
    return p.returncode, p.stdout, p.stderr, round(time.time() - t0, 1)


def brief_pictures(project, formula, rdir):
    """The brief as the chat sends it: its words with Chimera's closing sentence, and its pictures as JPEG
    copies (quality 95 on the brief's mid grey, at their own sizes, which Brief keeps on the 32 px grid
    under 1,024 px), each with its tokens (round(w/32) x round(h/32) + 2)."""
    from PIL import Image
    code, out, err, secs = vmc(["brief", project, "--formula", formula, "--json"])
    if code != 0:
        return None, [], [], {"error": err.strip()[:500], "seconds": secs}
    d = json.loads(out)
    text = d["text"].strip()
    line = text + "\n" + BRIEF_CLOSING if text else ""
    pics, toks = [], []
    for i, p in enumerate(d.get("pictures") or []):
        im = Image.open(p)
        if im.mode in ("RGBA", "LA", "P"):
            im = im.convert("RGBA")
            bg = Image.new("RGBA", im.size, (128, 128, 128, 255))
            bg.alpha_composite(im)
            im = bg
        im = im.convert("RGB")
        dst = os.path.join(rdir, os.path.splitext(os.path.basename(p))[0] + ".jpg")
        im.save(dst, "JPEG", quality=95)
        shutil.copy(p, os.path.join(rdir, os.path.basename(p)))
        pics.append(dst)
        toks.append(round(im.size[0] / 32) * round(im.size[1] / 32) + 2)
    with open(os.path.join(rdir, "brief.md"), "w") as f:
        f.write(line)
    return line, pics, toks, {"tokens": d.get("tokens"), "seconds": secs}


# ---------- one run ----------

def run_dir(machine, run, arm=None):
    return os.path.join(SCRATCH, "runs", "%s-r%d%s" % (machine, run, "-" + arm if arm else ""))


def log(rd, rec):
    with open(os.path.join(rd, "log.jsonl"), "a") as f:
        f.write(json.dumps(rec) + "\n")


def build_round(kind, chat, comp, rdir, seed0, tries, label):
    """Asks for a build and takes it through the kit: a failing build, or one the kit left calls out of,
    gets the error back (tries-1 times at most). The chat gets every message. Returns the round's record."""
    calls, attempts, final = [], [], None
    for t in range(tries):
        messages, npics, ptok = sent(chat, comp)
        est = est_tokens(messages) + ptok
        num_predict = max(2048, min(REPLY_MAX, NUM_CTX - est - 256))
        with open(os.path.join(rdir, "request-%d.json" % t), "w") as f:
            json.dump([{k: v for k, v in m.items() if k != "images"} | ({"images": len(m["images"])} if m.get("images") else {})
                       for m in messages], f, indent=1)
        text, stats = chat_call(messages, seed_of(seed0, t), num_predict, label)
        stats.update(pictures=npics, picture_tokens=ptok, est_prompt=est)
        calls.append(stats)
        with open(os.path.join(rdir, "reply-%d.md" % t), "w") as f:
            f.write(text)
        chat.append({"role": "assistant", "content": text, "seq": len(chat), "round": chat[-1]["round"]})
        rec, info, probs = attempt(kind, text, rdir, "build-%d" % t)
        rec["vmc_note"] = vmc_note_in(text)
        attempts.append(rec)
        print("   %s try %d: %s in %.0f s (%s prompt, %s out)%s" % (
            label, t, ("score %d, %d problems" % (rec["score"], len(rec["problems"]))) if rec.get("ok") else ("FAILED: " + (rec.get("error") or "")[:120]),
            stats["seconds"], stats.get("prompt_eval_count"), stats.get("eval_count"),
            (", %d pictures" % npics) if npics else ""), flush=True)
        final = (rec, info, probs, text)
        again = retry_words(rec, probs or [])
        if again is None or t == tries - 1:
            break
        chat.append({"role": "user", "content": again, "seq": len(chat), "round": chat[-1]["round"], "retry": True})
    return calls, attempts, final


def round0(machine, run):
    rd = os.path.join(run_dir(machine, run), "round0")
    if os.path.exists(os.path.join(rd, "done.json")):
        return json.load(open(os.path.join(rd, "done.json")))
    os.makedirs(rd, exist_ok=True)
    chat = [{"role": "user", "content": first_request(machine), "seq": 0, "round": 0}]
    t0 = time.time()
    calls, attempts, (rec, info, probs, text) = build_round(machine, chat, None, rd, seed_of(machine, run, 0), 3, "%s-r%d round 0" % (machine, run))
    if not rec.get("ok"):
        raise SystemExit("round 0 never rendered: %s" % rec.get("error"))
    done = {"machine": machine, "run": run, "chat": chat, "calls": calls, "attempts": attempts, "final": rec,
            "build": os.path.join(rd, rec["tag"] + ".py"), "info": os.path.join(rd, rec["tag"] + ".info.json"),
            "seconds": round(time.time() - t0, 1), "at": now()}
    with open(os.path.join(rd, "done.json"), "w") as f:
        json.dump(done, f, indent=1)
    return done


def start_project(machine, run, arm, r0):
    rd = run_dir(machine, run, arm)
    proj = os.path.join(rd, "project")
    os.makedirs(proj, exist_ok=True)
    shutil.copy(os.path.join(HERE, "machine.py"), proj)
    shutil.copy(os.path.join(KITDIR, "kit.py"), proj)
    shutil.copy(r0["build"], os.path.join(proj, "build.py"))
    init = ["init", proj, "--subject", "machine.py", "--kind", "script", "--view", "blender-front",
            "--view", "three-quarter", "--main", "blender-front", "--blender", BLENDER, "--json"]
    if not os.path.exists(os.path.join(proj, ".vmc", "vmc.json")):
        code, out, err, secs = vmc(init + (["--grid", "off"] if arm in GRID_OFF else []))
        if code != 0:
            raise SystemExit("vmc init failed: %s" % err)
        with open(os.path.join(rd, "init.json"), "w") as f:
            f.write(out)
    if arm in GRID_OFF and not os.path.exists(os.path.join(proj, MEASURE_DIR, "vmc.json")):
        code, out, err, secs = vmc(init + ["--dir", MEASURE_DIR])
        if code != 0:
            raise SystemExit("vmc init (the measuring memory) failed: %s" % err)
        with open(os.path.join(rd, "init-grid.json"), "w") as f:
            f.write(out)
    return proj


def run(machine, run_n, arm, rounds=ROUNDS):
    r0 = round0(machine, run_n)
    rd = run_dir(machine, run_n, arm)
    os.makedirs(rd, exist_ok=True)
    proj = start_project(machine, run_n, arm, r0)
    st_path = os.path.join(rd, "state.json")
    person = P.Person(machine)
    if os.path.exists(st_path):
        st = json.load(open(st_path))
        person.history, person.neighbour_n = st["person"]["history"], st["person"]["neighbour_n"]
    else:
        info0 = json.load(open(r0["info"]))
        probs0 = P.parse(check_problems(machine, info0), info0)
        person.record(0, probs0, [], "first")
        st = {"machine": machine, "run": run_n, "arm": arm, "chat": r0["chat"], "comp": None, "next": 1,
              "current": [p.as_dict() for p in probs0], "info": r0["info"], "failed": None, "brief": None,
              "kept": {"round": 0, "build": r0["build"], "info": r0["info"], "final": r0["final"]}}
        if arm in BRIEFED:
            st["brief"] = brief_for(arm, proj, os.path.join(rd, "rounds", "00"))
        log(rd, {"round": 0, "final": r0["final"], "calls": r0["calls"], "attempts": r0["attempts"], "seconds": r0["seconds"], "at": r0["at"]})
    print("== %s run %d arm %s from round %d (%s)" % (machine, run_n, arm, st["next"], now()), flush=True)
    while st["next"] <= rounds:
        r = st["next"]
        t0 = time.time()
        rdir = os.path.join(rd, "rounds", "%02d" % r)
        os.makedirs(rdir, exist_ok=True)
        info = json.load(open(st["info"]))
        cur = [P.Problem(**d) for d in st["current"]]
        req = person.request(r, cur, st.get("failed"))
        names = P.part_names((info.get("shape") or {}).get("parts") or [])
        if req.get("parts") is None:
            req["parts"] = P.neighbour_parts(names, req.get("part_words") or [])
        # compaction, as a long session has it
        comp_rec = None
        if r >= COMPACT_EVERY and r % COMPACT_EVERY == 0:
            comp_rec = compact(st, r, rdir)
        msg = {"role": "user", "content": req["words"], "seq": len(st["chat"]), "round": r}
        if st.get("brief"):
            b = st["brief"]
            msg.update(brief=b["line"], pics=b["pics"], pic_tokens=b["tokens"])
        st["chat"].append(msg)
        calls, attempts, (rec, info2, probs, text) = build_round(machine, st["chat"], st["comp"], rdir, seed_of(machine, run_n, r), 2,
                                                                  "%s-r%d %s round %d" % (machine, run_n, arm, r))
        snap, measured, reverted = None, rec, None
        if rec.get("ok"):
            shutil.copy(os.path.join(rdir, rec["tag"] + ".py"), os.path.join(proj, "build.py"))
            snap = snap_round(proj, rdir, req, rec, arm)
            if arm == "C" and snap.get("rejected"):
                # The ratchet didn't keep it: the next round starts from the kept build, which the person sees.
                kept = st["kept"]
                shutil.copy(kept["build"], os.path.join(proj, "build.py"))
                measured = dict(kept["final"], kept_round=kept["round"])
                reverted = {"round": kept["round"], "tried": rec}
                st["current"], st["info"] = kept["final"]["problems"], kept["info"]
                person.record(r, [P.Problem(**d) for d in kept["final"]["problems"]], req["keys"], req["kind"])
            else:
                st["current"] = rec["problems"]
                st["info"] = os.path.join(rdir, rec["tag"] + ".info.json")
                st["kept"] = {"round": r, "build": os.path.join(rdir, rec["tag"] + ".py"), "info": st["info"], "final": rec}
                person.record(r, probs, req["keys"], req["kind"])
            st["failed"] = None
            if arm in BRIEFED:
                st["brief"] = brief_for(arm, proj, rdir)
                if reverted and st["brief"]:
                    code = open(st["kept"]["build"]).read().rstrip()
                    st["brief"]["line"] += ("\n[Chimera VMC: round %d's build, the one kept, is below. Start from it, not from your last reply.]\n```python\n%s\n```"
                                            % (st["kept"]["round"], code))
        else:
            st["failed"] = rec.get("error") or "the build failed"
            person.record(r, None, req["keys"], req["kind"])
        out = {"round": r, "request": {k: req.get(k) for k in ("words", "parts", "keys", "kind", "items", "assembly")},
               "calls": calls, "attempts": attempts, "final": measured, "reverted": reverted, "snap": snap, "compaction": comp_rec,
               "brief_sent": {"tokens": (msg.get("pic_tokens") or []), "pictures": len(msg.get("pics") or []), "chars": len(msg.get("brief") or "")},
               "seconds": round(time.time() - t0, 1), "at": now()}
        log(rd, out)
        st["next"] = r + 1
        st["person"] = {"history": person.history, "neighbour_n": person.neighbour_n}
        with open(st_path + ".tmp", "w") as f:
            json.dump(st, f)
        os.replace(st_path + ".tmp", st_path)
        print("   round %d done in %.0f s: %s%s%s" % (r, out["seconds"], ("score %d" % rec["score"]) if rec.get("ok") else "failed",
                                                      (" (not kept: back to round %d)" % reverted["round"]) if reverted else "",
                                                    ("; BROKEN " + ", ".join(b["part"] for b in snap.get("broken") or [])) if snap and snap.get("broken") else ""), flush=True)
    with open(os.path.join(rd, "done.json"), "w") as f:
        json.dump({"at": now()}, f)


def brief_for(arm, proj, rdir):
    os.makedirs(rdir, exist_ok=True)
    formula = "words" if arm in WORDS_ONLY else "qwen"
    line, pics, toks, meta = brief_pictures(proj, formula, rdir)
    if not line:
        return None
    return {"line": line, "pics": pics, "tokens": toks, "meta": meta}


SNAP_KEYS = ("round", "fresh", "broken", "settled", "unsettled", "changes", "claims", "rejected", "best", "base", "notes", "open",
             "cubes_compared", "cubes", "back_and_forth")


def snap_round(proj, rdir, req, rec, arm):
    args = ["snap", proj, "--asked", req["words"], "--json"]
    if req.get("parts"):
        args += ["--asked-parts", ",".join(req["parts"])]
    if rec.get("vmc_note") and arm in BRIEFED:
        with open(os.path.join(rdir, "vmc-note.txt"), "w") as f:
            f.write(rec["vmc_note"])
        args += ["--note", os.path.join(rdir, "vmc-note.txt")]
    if arm == "C":
        args.append("--ratchet")
    res = snap_into(args, os.path.join(rdir, "snap.json"))
    if arm in GRID_OFF:
        # The same round into the memory that has the grid (never shown): W's back and forth, measured.
        res["grid_measure"] = snap_into(args + ["--dir", MEASURE_DIR], os.path.join(rdir, "snap-grid.json"))
    return res


def snap_into(args, path):
    code, out, err, secs = vmc(args)
    with open(path, "w") as f:
        f.write(out)
    res = {"exit": code, "seconds": secs}
    if err.strip():
        res["stderr"] = err.strip()[:1500]
    try:
        d = json.loads(out)
        res.update({k: d.get(k) for k in SNAP_KEYS})
        res["asked"] = d.get("asked")
    except ValueError:
        res["error"] = "no JSON"
    return res


def compact(st, r, rdir):
    """Chimera's Compact this chat: keep the first message and the last two rounds whole, the rest as the
    same model's summary (compact.go's prompt and framing), read with the summary before it."""
    chat = st["chat"]
    upto = next((i for i, m in enumerate(chat) if m.get("round") == r - KEEP_ROUNDS), None)
    old = st["comp"]
    frm = old["upto"] if old else 1
    if upto is None or upto < 2 or frm >= upto:
        return {"skipped": "nothing to compact"}
    first = chat[0]["content"]
    messages = [{"role": "system", "content": COMPACT_PROMPT % COMPACT_WORDS},
                {"role": "user", "content": "The chat's first message, kept as it is (for context only, don't summarize it):\n\n" +
                 shorten_for_summary(first, 4000) + "\n\n---\n\nThe messages to summarize:\n\n" + transcript(chat, old, frm, upto)}]
    with open(os.path.join(rdir, "compact-request.json"), "w") as f:
        json.dump(messages, f, indent=1)
    text, stats = chat_call(messages, seed_of(st["machine"], st["run"], r, "compact"), 3000, "compact round %d" % r)
    text = text.strip()
    with open(os.path.join(rdir, "compact-summary.md"), "w") as f:
        f.write(text)
    if len(text) < 200 or "## " not in text:
        print("   the summary came out too short to use; the chat stays as it was", flush=True)
        return {"refused": True, "calls": [stats]}
    c = {"upto": upto, "summary": text, "asks": compact_asks(chat, 1, upto), "model": MODEL,
         "at_words": datetime.datetime.now().strftime("%b %-d, %H:%M"), "seq": len(chat) - 1, "round": r}
    st["comp"] = c
    print("   compacted messages 2 to %d (%d words of summary)" % (upto, len(text.split())), flush=True)
    return {"upto": upto, "words": len(text.split()), "calls": [stats]}


def unload():
    why = busy()
    loaded = [m["name"] for m in get(OLLAMA + "/api/ps").get("models", [])]
    if MODEL in loaded and not [w for w in why if "Chimera" in w or "chat" in w]:
        post(OLLAMA + "/api/generate", {"model": MODEL, "keep_alive": 0}, timeout=120)
        print("let go of", MODEL)
    else:
        print("left as it is:", loaded, why)


def main():
    a = argparse.ArgumentParser()
    a.add_argument("what", choices=["round0", "run", "unload", "prompt"])
    a.add_argument("--machine", default="excavator")
    a.add_argument("--run", type=int, default=1)
    a.add_argument("--arm", default="A", choices=["A", "B", "B2", "C", "W", "G"])
    a.add_argument("--rounds", type=int, default=ROUNDS)
    x = a.parse_args()
    os.makedirs(os.path.join(SCRATCH, "logs"), exist_ok=True)
    os.makedirs(os.path.join(SCRATCH, "tmp"), exist_ok=True)
    if x.what == "prompt":
        print(first_request(x.machine))
    elif x.what == "round0":
        round0(x.machine, x.run)
    elif x.what == "run":
        run(x.machine, x.run, x.arm, x.rounds)
    else:
        unload()


if __name__ == "__main__":
    main()
