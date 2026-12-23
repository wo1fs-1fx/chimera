"""What two of Chimera's Heads that work through its own ComfyUI share: picture-edit and songs carry the same file (a test
checks it: change both). Standard library only.
"""
import json, os, re, signal, subprocess, sys, time, urllib.error

import comfy

OOM = ("out of memory", "allocation on device", "failed to allocate", "invalid buffer size", "mtlbuffer")


class Sorry(Exception):
    """A plain sentence for the person: this can't be done as it was asked. again: it may work later."""

    def __init__(self, words, again=False):
        super().__init__(words)
        self.again = again


# ---------- what the person sees while it works ----------

def progress(f, msg):
    sys.stderr.write(json.dumps({"event": "progress", "fraction": round(max(0.0, min(1.0, f)), 4), "message": msg}) + "\n")
    sys.stderr.flush()


def clock(s):
    s = int(s + 0.5)
    return "%dm%02ds" % (s // 60, s % 60) if s >= 60 else "%ds" % s


def teller(steps, begin, end, t0):
    """What comfy.run calls while a job runs: it says which step it's at, between two fractions of the whole. steps are
    (node, words, about how many seconds it takes; only their shares count), in the order ComfyUI takes them."""
    total = float(sum(s[2] for s in steps))
    seen = {"node": "", "since": time.time(), "done": 0.0, "said": 0.0, "words": ""}

    def tick(secs):
        node, now = comfy.NOW["node"], time.time()
        if node != seen["node"]:
            seen["node"], seen["since"] = node, now
        before, words, share = 0.0, seen["words"] or steps[0][1], 0.0
        for k, w, s in steps:
            if k == node:
                words, share = w, s
                break
            before += s
        else:
            before = seen["done"] * total
        part = comfy.NOW["step"] / comfy.NOW["steps"] if comfy.NOW["steps"] else min(0.9, (now - seen["since"]) / max(1, 1.5 * share))
        seen["done"] = max(seen["done"], min(1.0, (before + share * part) / total))
        if words != seen["words"] or now - seen["said"] >= 5:  # a new step at once, a clock now and then
            seen["words"], seen["said"] = words, now
            if comfy.NOW["steps"] > 1 and share:
                words += " (%d%%)" % (100 * part)
            progress(begin + (end - begin) * seen["done"], "%s, %s so far" % (words, clock(now - t0)))
    return tick


# ---------- its input ----------

def fill(obj, p):
    """{{name}} placeholders in a workflow; numbers stay numbers, and a placeholder inside a longer text is filled in it."""
    if isinstance(obj, dict):
        return {k: fill(v, p) for k, v in obj.items()}
    if isinstance(obj, list):
        return [fill(v, p) for v in obj]
    if isinstance(obj, str) and "{{" in obj:
        m = re.fullmatch(r"\{\{(\w+)\}\}", obj)
        if m:
            return p[m.group(1)]
        return re.sub(r"\{\{(\w+)\}\}", lambda k: str(p[k.group(1)]), obj)
    return obj


def workflow(name, p):
    """One of this Head's workflows, filled in."""
    wf, _ = comfy.load_workflow(os.path.join(os.path.dirname(os.path.abspath(__file__)), "workflows", name))
    return fill(wf, p)


def asked_seed(words):
    """The seed the words ask for, to make the same again (None), and the words without it."""
    m = re.search(r"[,(\s]*\b(?:with |using |use )?(?:the )?(?:same )?seed\s*(?:of |is |=|:|#|number )?\s*(\d{1,18})\b\)?", words, re.I)
    if not m:
        return None, words
    return int(m.group(1)) % 2**63, (words[:m.start()] + " " + words[m.end():]).strip(" ,;")


def plain_name(name, other):
    """A file's name without its ending, as one Chimera's files may have."""
    return re.sub(r"[^\w-]+", "_", os.path.splitext(os.path.basename(name or ""))[0], flags=re.ASCII).strip("_")[:40] or other


# ---------- memory ----------

def free_gb():
    """Memory macOS could give out now (None elsewhere: a graphics card has its own, and ComfyUI fits itself into it)."""
    if sys.platform != "darwin":
        return None
    try:
        out = subprocess.run(["/usr/bin/vm_stat"], capture_output=True, text=True, timeout=10).stdout
        page = int(re.search(r"page size of (\d+)", out).group(1))
        return sum(int(n) for n in re.findall(r"^Pages (?:free|inactive|speculative|purgeable):\s+(\d+)", out, re.M)) * page / 1e9
    except (OSError, AttributeError, subprocess.SubprocessError):
        return None


def room_for(least, wants, what):
    """Refuses in plain words, before anything is loaded, when there isn't the memory. (Behind another job of ComfyUI's,
    what that one holds comes back.)"""
    free = free_gb()
    if free is not None and free < least and not comfy.busy():
        raise Sorry("There's only %.0f GB of memory free here, too little for %s, which wants about %d. Close other big programs, or wait for "
                    "big models to stop, and ask again." % (free, what, wants), again=True)


def let_go():
    """Has ComfyUI let go of the models of the job that's done before the next one loads its own, unless somebody else's
    job is there, which may need them."""
    if not comfy.busy():
        comfy.free()
        time.sleep(1)  # it does that once it's idle: a job that's there first would run with both in memory


# ---------- running ----------

def stopped(sig, frame):
    """Chimera stops a Head with SIGTERM: this run's job in ComfyUI stops with it."""
    comfy.interrupt()
    os._exit(1)


def run(main):
    """Runs a Head's job with what Chimera sends it, and answers as Chimera reads it: one JSON line, and an exit code (3:
    it may work on another try or computer)."""
    out_dir = sys.argv[1] if len(sys.argv) > 1 else os.environ.get("CHIMERA_OUT", ".")
    signal.signal(signal.SIGTERM, stopped)
    try:
        result, code = dict(main(json.load(sys.stdin), out_dir), ok=True), 0
    except Sorry as e:
        result, code = {"ok": False, "error": str(e), "retryable": e.again}, 3 if e.again else 2
    except comfy.Gone as e:
        result, code = {"ok": False, "error": str(e) + ".", "retryable": True}, 3
    except urllib.error.URLError as e:
        result, code = {"ok": False, "error": "Couldn't reach ComfyUI: %s." % getattr(e, "reason", e), "retryable": True}, 3
    except Exception as e:
        why = (str(e).strip().splitlines() or [""])[0][:500] or type(e).__name__
        full = any(s in str(e).lower() for s in OOM)
        if full:
            why = "It ran out of memory: try again once other big models and programs are closed. (%s)" % why[:200]
        result, code = {"ok": False, "error": why, "retryable": full}, 1
    print(json.dumps(result))
    sys.exit(code)
