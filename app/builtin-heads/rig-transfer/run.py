#!/usr/bin/env python3
"""Rigged-character Head for Chimera: a front picture of a character standing like a rig template in,
a rigged, textured, animated GLB out, with a viewer page and a sheet of poses. On a Mac with Apple
silicon, or a PC (Windows or Linux) with an NVIDIA card.

1. The 3D Head's own scripts build the bare shape with Hunyuan3D 2.1: shape3d/run.py and job.py,
   copies of this computer's 3D Head (heads/hunyuan3d-mac on a Mac, heads/hunyuan3d-win on a PC)
   that Chimera puts there when it installs this Head (a Head can't read another Head's folder).
   Untextured: rig.py paints the character from its picture anyway, so Hunyuan3D's own texturing
   (15 GB more, and a compiled extension) isn't needed.
   Chimera may hand over a model instead ("mesh" beside "image"): one that another computer's 3D tool
   made of the same drawing, with textures of its own all round. Then nothing is built here, and
   rig.py keeps those textures (GIVEN in what the probe says it can).
2. cutout.py, on the 3D Head's Python, cuts the character out and checks its pose.
3. rig.py, in Blender, thins the shape to 40,000 triangles, turns the template's arms to fit the
   character's (arms held down, forearms off the template's), puts the template's skeleton,
   skinning and animations on it, paints it and straightens it into the template's pose.

Templates live in templates/<name>/ (built with template.py from a rigged character pack). Chimera
carries open-male, built from Quaternius's public-domain (CC0) packs; a template built from a paid
pack holds that pack's skeleton and animations, so it stays on the computer it was built on."""
import base64, importlib.util, json, os, random, re, shutil, subprocess, sys, threading, time

HERE = os.path.dirname(os.path.abspath(__file__))
TEMPLATES = os.path.join(HERE, "templates")
QUIET = getattr(subprocess, "CREATE_NO_WINDOW", 0)  # Windows: no console window for each step
GIVEN = "rigs-a-given-model"
INSTALL = "Models → Browse → Picture and 3D tools → Rigged characters → Install, in Chimera"

# The words that ask for each option. Chimera reads the options with a small model, which
# sometimes fills in ones nobody asked for.
SAYS = {"seed": r"\bseed\b", "octree_resolution": r"\b(detail|detailed|resolution|octree)\b", "template": r"\btemplate\b"}


def asked(opts, words):
    """The options the words ask for (all of them when there are no words: a caller's own)."""
    if not words.strip():
        return dict(opts)
    return {k: v for k, v in opts.items() if k not in SAYS or re.search(SAYS[k], words, re.I)
            or k == "template" and str(v).lower() in words.lower()}


def progress(fraction, message):
    sys.stderr.write(json.dumps({"event": "progress", "fraction": max(0.0, min(1.0, fraction)), "message": message}) + "\n")
    sys.stderr.flush()


def shape3d():
    """The 3D Head's run.py: the copy in shape3d/, or a 3D Head beside this one in the Chimera
    sources (the Mac's first on a Mac)."""
    siblings = ("hunyuan3d-mac", "hunyuan3d-win") if sys.platform == "darwin" else ("hunyuan3d-win",)
    for path in [os.path.join(HERE, "shape3d", "run.py")] + [os.path.join(HERE, "..", s, "run.py") for s in siblings]:
        if os.path.isfile(path):
            spec = importlib.util.spec_from_file_location("shape3d_run", path)
            module = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(module)
            return module, os.path.normpath(path)
    return None, ""


def shape_python(module):
    """The 3D Head's own Python, which has rembg, Pillow and numpy: the Mac port's (PY), or a PC
    tool's (venv_python())."""
    py = getattr(module, "PY", "")
    if not py and hasattr(module, "venv_python"):
        py = module.venv_python()
    return py


def templates():
    if not os.path.isdir(TEMPLATES):
        return []
    return sorted(n for n in os.listdir(TEMPLATES)
                  if os.path.isfile(os.path.join(TEMPLATES, n, "template.blend")) and os.path.isfile(os.path.join(TEMPLATES, n, "template.json")))


def blender():
    path = os.environ.get("CHIMERA_BLENDER") or ""
    if path.endswith(".app"):
        path = os.path.join(path, "Contents", "MacOS", "Blender")
    return path if os.path.isfile(path) else ""


def blender_home(path):
    """What the sandbox has to let Blender read: its whole .app on a Mac, else the folder its program
    is in (an unpacked Blender from blender.org keeps everything beside it)."""
    real = os.path.realpath(path)
    if ".app/" in real:
        return real[:real.index(".app/") + 4]
    return os.path.dirname(real)


OLDEST = (5, 0)  # the template holds Blender 5.2's animations, which older Blenders don't read


def blender_version(path):
    """Blender's version from the folder of its own files that comes with it: 5.2 in
    blender-5.2.5-linux-x64/5.2, Blender.app/Contents/Resources/5.2, /usr/share/blender/5.2 for a
    Linux distribution's. None when there's no such folder."""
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


def probe():
    missing, reads = [], []
    module, _ = shape3d()
    if module is None:
        missing.append("the 3D Head's run.py and job.py aren't in shape3d/: " + INSTALL)
    else:
        p = module.probe()
        reads = list(p.get("sandbox", {}).get("read", []))
        if not p.get("have"):  # shapes are all this needs: texturing missing is fine
            missing += [m for m in p.get("missing") or [] if not m.startswith("texturing:")] or ["the 3D Head can't run here"]
    b = blender()
    if not b:
        missing.append("Blender isn't installed on this computer, or Chimera hasn't found it: " + INSTALL)
    else:
        reads.append(blender_home(b))
        v = blender_version(b)
        if v and v < OLDEST:
            missing.append("Chimera found Blender %d.%d, and the rig needs %d.%d or newer: %s" % (v + OLDEST + (INSTALL,)))
    if not templates():
        missing.append("there is no rig template in templates/: build one with template.py (see README.md)")
    return {"have": not missing, "caps": ["character-rigging", "image-to-rigged-3d", GIVEN], "missing": missing, "sandbox": {"read": sorted(set(reads))}}


def clock(s):
    s = int(s)
    return "%dm%02ds" % (s // 60, s % 60) if s >= 60 else "%ds" % s


def arms_words(arms):
    """What the reply says of rig.py's arm fit (result.json's "arms": each arm's turned (down,
    forward, bend) degrees), and whether the arms were held down: an arm turned 10 degrees or more
    from the template's, which explains a drawing that doesn't stand like the template."""
    turned = [a.get("turned") or [0, 0, 0] for a in (arms or {}).values()]
    dropped = [t[0] for t in turned if abs(t[0]) >= 10]
    if dropped:
        mean = sum(dropped) / len(dropped)
        return (" It held its arms %d degrees %s than the template's, so the rig turned the template's arms to fit them,"
                " then straightened it into the template's pose, which the animations start from."
                % (round(abs(mean)), "lower" if mean > 0 else "higher")), True
    if any(any(t) for t in turned):
        return " The rig turned the template's %s to meet its hands." % ("arms" if any(t[0] for t in turned) else "forearms"), False
    return "", False


def run_shape(path, req, out_dir, span):
    """Runs the 3D Head's run.py and passes its progress on, squeezed into span."""
    proc = subprocess.Popen([sys.executable, path, out_dir], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                            env=os.environ, creationflags=QUIET)
    lines = []

    def watch():
        for raw in proc.stderr:
            try:
                ev = json.loads(raw)
                a, b = span
                progress(a + (b - a) * float(ev.get("fraction", 0)), ev.get("message", ""))
            except ValueError:
                pass

    t = threading.Thread(target=watch, daemon=True)
    t.start()
    proc.stdin.write(json.dumps(req).encode())
    proc.stdin.close()
    out = proc.stdout.read()
    proc.wait()
    t.join(timeout=5)
    lines = [l for l in out.decode("utf-8", "replace").splitlines() if l.strip().startswith("{")]
    return json.loads(lines[-1]) if lines else {"ok": False, "error": "the 3D step stopped without a result"}


def run_blender(job_path, cache, span):
    env = dict(os.environ, BLENDER_USER_RESOURCES=os.path.join(cache, "blender"))
    cmd = [blender(), "-b", "--factory-startup", "--disable-autoexec", "--python-exit-code", "1",
           "--python", os.path.join(HERE, "rig.py"), "--", job_path]
    proc = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env, creationflags=QUIET)
    log = []
    for raw in proc.stdout:
        line = raw.decode("utf-8", "replace").rstrip()
        if line.startswith("PROGRESS "):
            _, fraction, message = line.split(" ", 2)
            a, b = span
            progress(a + (b - a) * float(fraction), message)
        else:
            log.append(line)
    proc.wait()
    try:
        with open(os.path.join(cache, "last-rig.log"), "w", encoding="utf-8") as f:  # a PC's own code page lacks letters
            f.write("\n".join(log))
    except OSError:
        pass
    if proc.returncode != 0:
        errors = [l for l in log if "Error" in l or l.startswith("  File") or "Traceback" in l][-8:]
        raise RuntimeError("Blender stopped (exit %d): %s" % (proc.returncode, "\n".join(errors or log[-8:])))


def run(req, out_dir):
    img = req.get("image")
    if not img or not img.get("data_base64"):
        return {"ok": False, "error": "Attach a front picture of a standing character to rig.", "retryable": False}, 2
    p = probe()
    if not p["have"]:
        return {"ok": False, "error": "The rig Head can't run on this computer: " + "; ".join(p["missing"]), "retryable": True}, 3
    given = req.get("options") or {}
    opts = asked(given, req.get("request") or "")
    left_out = sorted(k for k in given if k not in opts)
    names = templates()
    name = str(opts.get("template") or ("open-male" if "open-male" in names else names[0]))  # the CC0 one first
    if name not in names:
        return {"ok": False, "error": "There's no template called %r; there is %s." % (name, ", ".join(names)), "retryable": False}, 2
    template = os.path.join(TEMPLATES, name)
    work = os.path.join(out_dir, ".work")
    cache = os.environ.get("CHIMERA_CACHE") or os.path.join(work, "cache")
    os.makedirs(work, exist_ok=True)
    os.makedirs(cache, exist_ok=True)
    ext = os.path.splitext(img.get("name") or "")[1].lower() or ".png"
    picture = os.path.join(work, "input" + ext)
    with open(picture, "wb") as f:
        f.write(base64.b64decode(img["data_base64"]))
    base = re.sub(r"[^A-Za-z0-9_-]+", "_", os.path.splitext(os.path.basename(img.get("name") or "character"))[0]).strip("_") or "character"
    t0 = time.time()

    module, path = shape3d()
    progress(0.01, "Cutting the character out and checking its pose")
    env = module.job_env(cache)
    os.makedirs(env["NUMBA_CACHE_DIR"], exist_ok=True)
    cut = os.path.join(work, "cutout.png")
    done = subprocess.run([shape_python(module), os.path.join(HERE, "cutout.py"), picture, cut, os.path.join(template, "template-alpha.png")],
                          capture_output=True, text=True, errors="replace", env=env, timeout=600, creationflags=QUIET)
    lines = [l for l in done.stdout.splitlines() if l.startswith("{")]
    if done.returncode != 0 or not lines:
        return {"ok": False, "error": "Couldn't cut the character out: " + (done.stderr.strip().splitlines() or ["?"])[-1], "retryable": False}, 1
    check = json.loads(lines[-1])
    if check.get("error"):
        return {"ok": False, "error": "Couldn't use that picture: " + check["error"] + ".", "retryable": False}, 2

    sub = os.path.join(work, "shape")
    os.makedirs(sub, exist_ok=True)
    given, seed, begins = (req.get("mesh") or {}).get("data_base64"), None, 0.05
    if given:
        mesh = os.path.join(sub, "given.glb")
        with open(mesh, "wb") as f:
            f.write(base64.b64decode(given))
    else:
        progress(0.03, "Building the 3D shape with Hunyuan3D")
        seed, begins = int(opts.get("seed", random.randint(0, 2**31 - 1))), 0.62
        # The bare shape: rig.py paints the character from its picture, so a texture would be thrown away.
        shape_req = {"image": {"name": base + ".png", "data_base64": base64.b64encode(open(cut, "rb").read()).decode()},
                     "options": dict({k: opts[k] for k in ("octree_resolution",) if k in opts}, seed=seed, remove_background=False, texture=False)}
        shaped = run_shape(path, shape_req, sub, (0.03, 0.62))
        glbs = [f["path"] for f in shaped.get("files", []) if f["path"].endswith(".glb")]
        if not shaped.get("ok") or not glbs:
            return {"ok": False, "error": shaped.get("error") or "the 3D step made no mesh", "retryable": shaped.get("retryable", False)}, 1
        mesh = os.path.join(sub, glbs[0])

    job = {"template": template, "mesh": mesh, "own": bool(given), "picture": cut,
           "glb": os.path.join(out_dir, base + "_rigged.glb"), "poses": os.path.join(out_dir, base + "_poses.png")}
    job_path = os.path.join(work, "job.json")
    with open(job_path, "w") as f:
        json.dump(job, f)
    run_blender(job_path, cache, (begins, 0.97))
    with open(os.path.join(work, "result.json")) as f:
        result = json.load(f)

    import viewer

    viewer.write(job["glb"], os.path.join(out_dir, base + "_viewer.html"), base.replace("_", " ") + ", rigged")
    shutil.rmtree(work, ignore_errors=True)
    size = os.path.getsize(job["glb"])
    how = "seed %d" % seed if not given else "the model it was given" + (", with its own textures" if result.get("own") else "")
    summary = ("Rigged %s on the %s template in %s (%s): %s triangles, %d bones with weights, animations %s. "
               "Save %s_viewer.html and double-click it to watch them; %s_rigged.glb (%.1f MB) is the three.js file."
               % (base.replace("_", " "), name, clock(time.time() - t0), how, "{:,}".format(result["faces"]), result["bones"],
                  ", ".join(result["clips"]), base, base, size / 1e6))
    words, dropped = arms_words(result.get("arms"))
    summary += words
    if check.get("coverage", 1) < 0.85 and not dropped:  # held-down arms, the usual reason, are fitted now
        summary += (" Warning: it doesn't stand like the template (%d%% of the template's outline is covered), so limbs may bend"
                    " wrongly; draw characters from the template's own picture." % round(100 * check["coverage"]))
    elif not result.get("framed"):
        summary += " (Its picture wasn't drawn over the template's, so it was scaled by height.)"
    if left_out:
        summary += " (Not used, since your words didn't ask: %s.)" % ", ".join(k.replace("_", " ") for k in left_out)
    progress(1.0, "Done")
    files = [{"path": base + "_poses.png"}, {"path": base + "_viewer.html"}, {"path": base + "_rigged.glb"}]
    return {"ok": True, "summary": summary, "files": files}, 0


def main():
    if sys.argv[1:2] == ["--probe"]:
        print(json.dumps(probe()))
        return 0
    out_dir = sys.argv[1] if len(sys.argv) > 1 else os.environ.get("CHIMERA_OUT", ".")
    sys.path.insert(0, HERE)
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
