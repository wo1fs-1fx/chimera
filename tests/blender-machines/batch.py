"""Runs the machine tests through the real Chimera app: a model on one computer writes each
machine's build(k), it's rendered here (render.py, sandboxed) and its shape checked (check.py);
errors and shape problems go back to the same chat to be fixed (five times at most, stopping
when three in a row don't improve). The best build is rendered on a job site (backdrop.py) and
that render goes to the picture Head to become photos, one per --keep. Every chat lands in the
chat group given, so it can be watched.

    python3 batch.py --out <folder> --group <id> --target <device id> --model qwen3.5:9b [kinds...]

With --from <an earlier run's folder>, no model writes anything: that run's best builds are
rendered on the job site and photographed again.

    python3 batch.py --out <folder> --group <id> --from <earlier folder> [kinds...]
"""
import argparse, base64, html, http.client, json, os, re, shutil, sys, time, urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from check import feedback, problems, score
from prompts import MACHINES, VIEWS, photo_words, prompt
from render import render

PORT = int(os.environ.get("CHIMERA_PORT", "7470"))
DATA = os.path.expanduser("~/Library/Application Support/Chimera")
TRIES = 6


def api(path, body=None, method=None):
    req = urllib.request.Request("http://127.0.0.1:%d%s" % (PORT, path), headers={"X-Chimera": "1", "Content-Type": "application/json"},
                                 data=None if body is None else json.dumps(body).encode(), method=method)
    return json.loads(urllib.request.urlopen(req, timeout=30).read() or b"null")


def rename(sid, title):
    try:
        api("/api/sessions/" + sid, {"title": title}, "PATCH")
    except OSError as e:
        print("   couldn't rename the chat: %s" % e, flush=True)


def chat(body, title="", timeout=1800):
    """Sends one message and waits for the reply; returns (session id, reply message, seconds)."""
    t0 = time.time()
    c = http.client.HTTPConnection("127.0.0.1", PORT, timeout=timeout)
    c.request("POST", "/api/chat", json.dumps(body), {"Content-Type": "application/json", "X-Chimera": "1"})
    res = c.getresponse()
    if res.status != 200:
        raise RuntimeError("Chimera said %d: %s" % (res.status, res.read()[:300]))
    sid, end = body.get("session_id", ""), ""
    while True:
        line = res.fp.readline()
        if not line:
            break
        line = line.decode("utf-8", "replace").strip()
        if not line.startswith("data: "):
            continue
        ev = json.loads(line[6:])
        if ev.get("type") == "started":
            sid = ev.get("session_id", sid)
            if title:
                rename(sid, title)
        if ev.get("type") in ("done", "error", "cancelled"):
            end = ev.get("error", "") if ev.get("type") != "done" else ""
            break
    time.sleep(2)
    reply = api("/api/sessions/" + sid)["messages"][-1]
    if end and not reply.get("error"):
        reply["error"] = end
    if title:
        rename(sid, title)
    return sid, reply, round(time.time() - t0)


def code_in(reply):
    """The reply's build function: from a Python block, or, when a small model wraps it in a web
    page or leaves it unfenced, from its def build line to where the function ends."""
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


def note(results, out, kind, **kw):
    results.setdefault(kind, {}).update(kw)
    with open(os.path.join(out, "results.json"), "w") as f:
        json.dump(results, f, indent=1)


def attempt(kind, a, n, reply, secs, sid):
    """Renders and checks one reply; returns its record and the problems found."""
    code = code_in(reply.get("content") or "")
    info = {"try": n, "seconds": secs, "chat": sid, "words": len(reply.get("content") or ""), "skill": bool(reply.get("skills"))}
    if reply.get("note"):
        info["note"] = reply["note"]
    if not code:
        info.update(ok=False, error=reply.get("error") or "the reply had no def build(k):")
        return info, []
    path = os.path.join(a.out, "%s-%d.py" % (kind, n))
    with open(path, "w") as f:
        f.write(code)
    png = os.path.join(a.out, "%s-%d.png" % (kind, n))
    done = render(path, png, base=a.runs)
    info.update({k: done.get(k) for k in ("ok", "error", "parts", "size", "warnings", "shape_error")})
    if not done.get("ok"):
        return info, []
    with open(os.path.join(a.out, "%s-%d.json" % (kind, n)), "w") as f:
        json.dump(done, f)
    found = problems(kind, done)
    info.update(render=png, score=score(found), problems=[s for _, s in found])
    return info, found


def build(kind, a, results):
    name = MACHINES[kind][0].capitalize()
    title = "%s: %s" % (a.title, name)
    base = {"model": a.model, "target": a.target, "group": a.group}
    sid, reply, secs = chat(dict(base, message=prompt(kind)), title)
    tries, best, stale = [], None, 0
    for n in range(1, TRIES + 1):
        info, found = attempt(kind, a, n, reply, secs, sid)
        tries.append(info)
        note(results, a.out, kind, tries=tries)
        if info.get("ok"):
            print("   try %d (%d s): rendered, %d problems, score %d, %s m" % (n, secs, len(found), info["score"], info.get("size")), flush=True)
        else:
            print("   try %d (%d s): %s" % (n, secs, (info.get("error") or "")[:200]), flush=True)
        if info.get("ok") and (best is None or info["score"] < best["score"]):
            best, stale = info, 0
        else:
            stale += 1
        if (info.get("ok") and info["score"] == 0) or n == TRIES or (best and stale >= 3):
            break
        if info.get("ok"):
            fix = feedback(found)
        else:
            fix = ("Running that in Blender failed:\n```\n%s\n```\nThis is Blender Python, not a web page. Fix it and send the whole def build(k): again "
                   "in one ```python block, using only the helpers listed." % (info.get("error") or "")[:900])
        sid, reply, secs = chat(dict(base, session_id=sid, message=fix), title)
    if best:
        note(results, a.out, kind, best=best["try"], score=best["score"], render=best["render"])
    return best


def photos(kind, a, results, code):
    """Renders the build in 'code' on the job site and photographs that render."""
    png = os.path.join(a.out, "%s-site.png" % kind)
    done = render(code, png, base=a.runs, view=dict(VIEWS.get(kind, {}), site=True))
    if not done.get("ok"):
        print("   the job-site render failed: %s" % (done.get("error") or "")[:200], flush=True)
        note(results, a.out, kind, site_error=done.get("error"))
        return
    note(results, a.out, kind, site=png)
    with open(png, "rb") as f:
        data = base64.b64encode(f.read()).decode()
    name = MACHINES[kind][0].capitalize()
    for keep in a.keep:
        words = photo_words(kind, "keep it loose" if keep == "loose" else "keep it %s%%" % keep)
        sid, reply, secs = chat({"message": words, "model": "", "group": a.group, "images": [{"name": kind + ".png", "data": data}]},
                                "%s photo: %s (keep %s)" % (a.title, name, "loose" if keep == "loose" else keep + "%"))
        files = reply.get("files") or []
        if not files:
            print("   no photo (keep %s): %s" % (keep, reply.get("error") or reply.get("content", "")[:200]), flush=True)
            note(results, a.out, kind, **{"photo_error_" + keep: reply.get("error") or reply.get("content", "")[:200]})
            continue
        path = os.path.join(a.out, "%s-photo-%s.png" % (kind, keep))
        shutil.copy(os.path.join(DATA, "sessions", "files", sid, files[0]["id"]), path)
        note(results, a.out, kind, **{"photo_" + keep: path})
        print("   photo (keep %s) in %d s" % (keep, secs), flush=True)


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--out", required=True)
    p.add_argument("--runs", default=None, help="where render runs are made (outside /Users)")
    p.add_argument("--group", required=True)
    p.add_argument("--target", help="the computer whose model writes the builds")
    p.add_argument("--from", dest="earlier", help="an earlier run's folder: photograph its best builds again")
    p.add_argument("--model", default="qwen3.5:9b")
    p.add_argument("--title", default="Machines", help="the start of each chat's title")
    p.add_argument("--keep", default="loose,50", type=lambda s: s.split(","), help="how much of the render each photo keeps")
    p.add_argument("kinds", nargs="*", default=list(MACHINES))
    a = p.parse_args()
    if not a.target and not a.earlier:
        p.error("--target is needed unless --from is given")
    os.makedirs(a.out, exist_ok=True)
    path = os.path.join(a.out, "results.json")
    results = json.load(open(path)) if os.path.exists(path) else {}
    earlier = json.load(open(os.path.join(a.earlier, "results.json"))) if a.earlier else {}
    for kind in a.kinds:
        print("== %s (%s)" % (kind, time.strftime("%H:%M:%S")), flush=True)
        try:
            if a.earlier:
                n = earlier.get(kind, {}).get("best")
                if not n:
                    print("   no build that rendered in %s" % a.earlier, flush=True)
                    continue
                folder = a.earlier
            else:
                best = build(kind, a, results)
                if not best:
                    continue
                n, folder = best["try"], a.out
            photos(kind, a, results, os.path.join(folder, "%s-%d.py" % (kind, n)))
        except Exception as e:  # one machine failing doesn't stop the others
            note(results, a.out, kind, crashed="%s: %s" % (type(e).__name__, e))
            print("   crashed: %s: %s" % (type(e).__name__, e), flush=True)
    print("done", time.strftime("%H:%M:%S"), flush=True)


if __name__ == "__main__":
    main()
