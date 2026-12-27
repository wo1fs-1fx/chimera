"""Makes the two pictures of /fx's looks: docs/screenshots/fx.jpg (a choice of fifteen, for the README) and fx-all.jpg (all of them,
for the guide). The scene is the skill's own, a train on a viaduct at sunset, held still at one moment.
Usage: python3 looks.py <outdir>
Chrome draws them on the processor alone (SwiftShader), so it can run while something else needs the graphics chip: it takes about a
minute. Python's standard library only."""
import base64, html, json, os, re, shutil, sys, tempfile, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from cdp import Chrome

HERE = os.path.dirname(os.path.abspath(__file__))
SKILL = os.path.join(HERE, "..", "..", "app", "skills", "fx")
SOFT = ["--disable-gpu", "--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--allow-file-access-from-files"]
W, H = 840, 490       # one look, drawn twice as large as it's shown
MOMENT = 21600        # milliseconds into the scene: the engine is about to leave on the right
CHOICE = ["Film", "Noir", "Cold night", "VHS", "Old TV", "Game Boy", "PICO-8", "Blueprint", "Print", "1-bit", "Heat", "ASCII", "Terminal", "Zeros and ones", "Comic ink"]
HOLD = "{ const raf = requestAnimationFrame.bind(window); window.requestAnimationFrame = (f) => raf(() => f(%d)); }" % MOMENT


def names(skill):  # in the order of the file, which is the order in the app
    with open(os.path.join(skill, "assets", "looks.js"), encoding="utf-8") as f:
        return re.findall(r'(?m)^  "([^"]+)": \{', f.read().split("window.fxLooks = {", 1)[1])


def look(c, work, page, name):  # the scene with one look, as a PNG
    call = '<script>fx({ look: "Film" });</script>'
    if page.count(call) != 1:
        raise SystemExit("the skill's page puts its look on in another way now")
    path = os.path.join(work, "look.html")
    with open(path, "w", encoding="utf-8") as f:
        f.write(page.replace(call, '<script>fx({ look: "%s", panel: false });</script>' % name if name else "").replace("</head>", "<style>p{display:none!important}</style></head>"))
    c.goto("file://" + path)
    c.eval("new Promise((ok) => setTimeout(ok, 900))", wait=True)
    out = os.path.join(work, (name or "As it is").replace(" ", "-") + ".png")
    c.shot(out)
    return out


def sheet(c, out, tiles, columns=4):
    data = lambda p: "data:image/png;base64," + base64.b64encode(open(p, "rb").read()).decode()
    cells = "".join('<figure><img src="%s"><figcaption>%s</figcaption></figure>' % (data(p), html.escape(n)) for n, p in tiles)
    c.goto("about:blank")
    c.eval("document.documentElement.innerHTML = %s; true" % json.dumps("""<head><style>*{box-sizing:border-box;margin:0}html{background:#1c2023}
body{padding:14px;display:grid;grid-template-columns:repeat(%d,%dpx);gap:0 14px;width:max-content}
img{width:%dpx;height:%dpx;display:block}figcaption{font:19px/48px Helvetica,Arial,sans-serif;height:48px;color:#dfe3e6;padding-left:2px;margin-top:-5px}</style></head><body>%s</body>""" % (columns, W // 2, W // 2, H // 2, cells)))
    c.eval("Promise.all([...document.images].map((i) => i.decode()))", wait=True)
    w, h = c.eval("[document.body.offsetWidth, document.body.offsetHeight]")
    c.resize(w, h, 1)
    time.sleep(0.4)
    shot = c.call("Page.captureScreenshot", {"format": "jpeg", "quality": 84})
    with open(out, "wb") as f:
        f.write(base64.b64decode(shot["data"]))
    print(out, "%d x %d, %d KB" % (w, h, os.path.getsize(out) // 1024))
    c.resize(W, H, 1)


def run(outdir):
    work = tempfile.mkdtemp(prefix="chimera-looks-")
    c = None
    try:
        for f in ("looks.js", "fx.js"):
            shutil.copy(os.path.join(SKILL, "assets", f), work)
        with open(os.path.join(SKILL, "templates", "fx.html"), encoding="utf-8") as f:
            page = f.read()
        all_of_them = names(SKILL)
        if missing := [n for n in CHOICE if n not in all_of_them]:
            raise SystemExit("there's no look called %s any more: change CHOICE" % ", ".join(missing))
        c = Chrome(work, size=(W, H), scale=1, more=SOFT)
        drawn_by = c.eval("(() => { const g = document.createElement('canvas').getContext('webgl'); return g ? g.getParameter(g.getExtension('WEBGL_debug_renderer_info').UNMASKED_RENDERER_WEBGL) : 'nothing'; })()")
        if "SwiftShader" not in str(drawn_by):
            raise SystemExit("Chrome would draw with %s, not on the processor" % drawn_by)
        c.call("Page.addScriptToEvaluateOnNewDocument", {"source": HOLD})
        shots = {n: look(c, work, page, n) for n in ["", *all_of_them]}
        first = ("As it is", shots[""])
        sheet(c, os.path.join(outdir, "fx.jpg"), [first] + [(n, shots[n]) for n in CHOICE])
        sheet(c, os.path.join(outdir, "fx-all.jpg"), [first] + [(n, shots[n]) for n in all_of_them])
    finally:
        if c:
            c.close()
        shutil.rmtree(work, ignore_errors=True)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit(__doc__)
    run(sys.argv[1])
