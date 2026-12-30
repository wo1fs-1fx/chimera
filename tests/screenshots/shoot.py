"""Takes the README screenshots from the made-up pool that stack.py is running (screenshots.py does both).
Usage: python3 shoot.py <outdir>
All names, hardware and text on screen are made up. Two things the real app would show are replaced before each
capture: this computer's LAN and Tailscale addresses and the invite code (with the examples the app's own join form
uses, and a made-up Tailscale address), and the real computer name that the first-run card prefills."""
import http.client, json, os, re, shutil, sys, tempfile, threading, time
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import stack
from cdp import Chrome

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = None  # set by run()
A, C, D = "http://127.0.0.1:18470/", "http://127.0.0.1:18472/", "http://127.0.0.1:18473/"
W, SCALE = 1100, 1.5  # css pixels wide, and the pixel density of the saved PNGs
READY = "document.readyState === 'complete' && document.querySelector('#state-word') && document.querySelector('#state-word').textContent.length > 0"
GOAL = "Build a one-page website for a neighbourhood bakery: a header with its name, a menu with six items and prices, and the opening hours."
FUNCTION = "Write a JavaScript function that reports the average of a list of numbers."
IDEA = "Make me a plan for opening a small neighbourhood bakery."
WISHES = ["Could you keep two sourdough loaves for Saturday?", "Is the pumpkin loaf still there this month?", "Do you have anything without nuts?", "Can I order twelve cinnamon rolls for Friday?", "The rye was so good. When do you bake it again?"]
NAMES = ["Alex", "Nora", "Sam", "Ines", "Tom", "Mina", "Leo", "Ruth"]
PILE = ("Answer these 40 mails to our bakery, each in one to three friendly sentences, by these rules: we open at 7, we keep an order for a day, and we never promise a discount.\n\n"
        + "\n".join("## Mail %d\n\n%s %s\n" % (n, WISHES[n % 5], NAMES[n * 3 % 8]) for n in range(1, 41)))
PRICES = "Write the price list texts for our bakery: sourdough loaf, seeded rye, butter croissant, cinnamon roll, almond tart, apple cake, pumpkin loaf, soda bread, coffee and hot chocolate. Two sentences and the price for each."
QUESTION = "What's the difference between a CPU and a GPU? Two sentences, please."

SCRUB = r"""(() => {
  const box = document.querySelector('#invite'); if (!box) return false;
  const fix = () => { const w = document.createTreeWalker(box, NodeFilter.SHOW_TEXT); const nodes = []; while (w.nextNode()) nodes.push(w.currentNode);
    const ex = (m, ip) => { const p = ip.split('.').map(Number); return p[0] === 100 && p[1] >= 64 && p[1] < 128 ? '100.101.102.103:7480' : '192.168.1.20:7480'; };  // Tailscale's 100.64.0.0/10, else the LAN's
    for (const n of nodes) { const t = n.nodeValue; const u = t.replace(/(\d{1,3}(?:\.\d{1,3}){3}):\d+/g, ex).replace(/\b[A-Z0-9]{4}[-\u2010-\u2015][A-Z0-9]{4}\b/g, 'K7QM-4TXP'); if (u !== t) n.nodeValue = u; } };
  const watch = new MutationObserver(() => { watch.disconnect(); fix(); watch.observe(box, {childList: true, subtree: true, characterData: true}); });
  fix(); watch.observe(box, {childList: true, subtree: true, characterData: true}); return true; })()"""


def seed_chat(message):
    c = http.client.HTTPConnection("127.0.0.1", 18470, timeout=120)
    c.request("POST", "/api/chat", json.dumps({"message": message, "model": "", "session_id": ""}).encode(), {"X-Chimera": "1", "Content-Type": "application/json"})
    r = c.getresponse()
    while True:
        line = r.fp.readline()
        if not line or (line.startswith(b"data: ") and json.loads(line[6:]).get("type") in ("done", "error", "cancelled")):
            break


def open_view(c, view, size, at=A):
    c.resize(*size)
    c.goto(at, ready=READY)
    c.eval("document.fonts.ready.then(() => true)", wait=True)
    c.eval("document.querySelector('button.mode[data-view=%s]').click()" % view)
    time.sleep(1.5)


def long_task(c, goal):
    """No button starts a long task any more (Hydra, the switch, took its place): a script does, and its card is as it was."""
    c.eval("fetch('/api/task', {method: 'POST', headers: {'X-Chimera': '1', 'Content-Type': 'application/json'}, body: JSON.stringify({goal: %s})}); 0" % json.dumps(goal))
    c.until("(() => { loadSessions(); return chat.sessions.length > 0 && !!chat.sessions[0].pending; })()", 20, "the long task's chat")
    c.eval("openSession(chat.sessions[0].id).then(() => 1)", wait=True)


def type_and_send(c, text, device=None):
    c.eval("document.querySelector('#btn-new-chat').click()")
    time.sleep(0.8)
    # The model picker lists each computer's models under its name: the first model of the chosen
    # computer, or Best available
    c.eval("""(() => { const s = document.querySelector('#sel-model'); const want = %s;
      const g = want ? [...s.querySelectorAll('optgroup')].find(g => g.label.includes(want)) : null;
      s.value = g && g.querySelector('option') ? g.querySelector('option').value : ''; s.dispatchEvent(new Event('change', {bubbles: true})); })()""" % json.dumps(device or ""))
    c.eval("""(() => { const ta = document.querySelector('#prompt'); ta.focus(); ta.value = %s; ta.dispatchEvent(new Event('input', {bubbles: true})); })()""" % json.dumps(text))
    time.sleep(0.4)
    c.eval("document.querySelector('#btn-send').click()")


def inside(c, end):
    """Asks things of a page in a frame of its own, found by how its address ends. This Chrome keeps such a frame with the page round it."""
    frame = next(f["frame"]["id"] for f in c.call("Page.getFrameTree")["frameTree"].get("childFrames", []) if f["frame"]["url"].endswith(end))
    c.call("Runtime.disable")
    c.id += 1
    c.ws.send(json.dumps({"id": c.id, "method": "Runtime.enable"}))
    at = None
    while True:  # Chrome names each page's world again before it answers
        m = json.loads(c.ws.recv())
        world = m.get("params", {}).get("context", {})
        if world.get("auxData", {}).get("frameId") == frame and world["auxData"].get("isDefault"):
            at = world["id"]
        if m.get("id") == c.id:
            return lambda js: c.call("Runtime.evaluate", {"expression": js, "contextId": at, "returnByValue": True})["result"].get("value")


def drag(c, a, b):
    """The mouse takes what's at a to b, both in the window, as a hand would."""
    c.call("Input.dispatchMouseEvent", {"type": "mouseMoved", "x": a[0], "y": a[1]})
    c.call("Input.dispatchMouseEvent", {"type": "mousePressed", "x": a[0], "y": a[1], "button": "left", "clickCount": 1})
    for i in range(1, 13):
        c.call("Input.dispatchMouseEvent", {"type": "mouseMoved", "x": a[0] + (b[0] - a[0]) * i / 12, "y": a[1] + (b[1] - a[1]) * i / 12, "button": "left", "buttons": 1})
        time.sleep(0.03)
    c.call("Input.dispatchMouseEvent", {"type": "mouseReleased", "x": b[0], "y": b[1], "button": "left", "clickCount": 1})


def press(c, js):
    """A click with the mouse. One made by a script counts as the keyboard's, and what has the focus after it is drawn with a frame."""
    x, y = c.eval("(() => { const e = %s; e.scrollIntoView({block: 'nearest'}); const r = e.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; })()" % js)
    for kind in ("mouseMoved", "mousePressed", "mouseReleased"):
        c.call("Input.dispatchMouseEvent", {"type": kind, "x": x, "y": y, **({} if kind == "mouseMoved" else {"button": "left", "clickCount": 1})})


def pile(c, done=False):
    """A long task that is a pile: its card while three computers are at it, and with done once it's over, opened."""
    c.resize(W, 900)
    long_task(c, PILE)
    c.until("(() => { const p = document.querySelector('#messages .plan'); return !!p && /put right/.test(p.innerText) && p.querySelectorAll('.pile-who li').length === 3 && p.querySelectorAll('.pile-light .led.pulse').length === 3; })()", 60, "a pile with three computers at it")
    c.eval("(() => { const m = document.querySelector('#messages'); m.scrollTop = m.scrollHeight; })()")
    time.sleep(0.3)
    c.shot(os.path.join(OUT, "pile.png"))
    print("pile:", c.eval("document.querySelector('#messages .plan').innerText").replace("\n", " | ")[:600])
    c.until("!!document.querySelector('#messages .thumb')", 120, "the finished pile")
    if done:
        c.eval("document.querySelector('#messages button.plan-head[aria-expanded=false]').click()")
        c.eval("document.querySelectorAll('#messages .pile-light')[4].click()")
        time.sleep(0.5)
        c.eval("(() => { const m = document.querySelector('#messages'), p = m.querySelector('.plan'); m.scrollTop += p.getBoundingClientRect().top - m.getBoundingClientRect().top - 14; })()")
        time.sleep(0.5)
        c.shot(os.path.join(OUT, "pile-done.png"))
        print("done:", c.eval("document.querySelector('#messages .plan').innerText").replace("\n", " | ")[:900])


def hydra(c):
    """A message sent with Hydra on that all three computers work on, while its first texts can be read already."""
    switch = "(() => { const t = document.querySelector('#chk-hydra'); if (t.checked !== %s) t.click(); })()"
    c.eval(switch % "true")
    c.resize(W, 1010)
    type_and_send(c, PRICES, device="MacBook Pro")
    c.until("(() => { const r = document.querySelector('#messages .long-run'); return !!r && r._m.content.length > 200 && r.querySelectorAll('.helper.st-running').length >= 2; })()", 60, "the first texts")
    c.eval("(() => { const m = document.querySelector('#messages'); m.scrollTop = 0; })()")
    time.sleep(0.5)
    c.shot(os.path.join(OUT, "hydra.png"))
    print("hydra:", c.eval("document.querySelector('#messages .plan').innerText").replace("\n", " | ")[:600])
    c.until("document.querySelector('#messages .long-run')._m.long_run.state === 'done'", 60, "the finished run")
    c.eval(switch % "false")


def hydra_game(c):
    """A pixel game that Hydra made, being played under its run. GAME is such a game's folder: without one the picture stays as it was."""
    at = os.environ.get("GAME", "")
    if not at:
        print("hydra-game.png stays as it was: no GAME")
        return
    plan = open(os.path.join(at, "plan.js"), encoding="utf-8").read()
    plan = json.loads(plan[plan.index("window.PLAN = ") + 14:].rstrip().rstrip(";"))
    names = lambda kind: ", ".join(x["name"] for x in plan[kind][:-1]) + " and " + plan[kind][-1]["name"]
    phases = [("plan", "The plan", ["What there is in it"]), ("pieces", "The pieces", ["The hero " + plan["hero"]["name"]] + ["The world " + x["name"] for x in plan["worlds"]] + ["The monster " + x["name"] for x in plan["monsters"]][:7]),
              ("play", "Played through", ["From the beginning to the end"]), ("mend", "Mended", ["The monster " + plan["monsters"][0]["name"]])]
    devices = [d["id"] for d in stack.api(18470, "GET", "/api/state")[1]["network"]["devices"]]
    run = stack.api(18470, "POST", "/api/runs", {"title": plan["title"], "goal": "Make a big pixel art game about a small robot in a frozen world, with a boss at the end.", "kind": "game", "phases": [{"id": i, "name": n, "of": len(t)} for i, n, t in phases]})[1]["id"]
    for phase, _, titles in phases:
        for k, title in enumerate(titles):
            conn = http.client.HTTPConnection("127.0.0.1", 18470, timeout=60)
            conn.request("POST", "/api/chat", json.dumps({"message": "%s. Write a short text about it (takes 0 seconds)." % title, "model": "", "no_web": True, "target": devices[k % len(devices)],
                                                          "step": {"run": run, "phase": phase, "title": title, "doing": "writing"}}).encode(), {"X-Chimera": "1", "Content-Type": "application/json"})
            conn.getresponse().read()
    words = "**%s** is a pixel art game. %s\n\n**What's in it:** %d worlds (%s), %d monsters and %d weapons (%s)." % (plan["title"], plan["story"], len(plan["worlds"]), names("worlds"), len(plan["monsters"]), len(plan["weapons"]), names("weapons"))
    stack.api(18470, "PATCH", "/api/runs/" + run, {"made": {"folder": at, "show": ["index.html"]}, "text": words})
    stack.api(18470, "PATCH", "/api/runs/" + run, {"state": "done"})
    c.resize(W, 980)
    c.eval("setHydra(true)")
    c.eval("newChat(); loadSessions().then(() => openSession(%s)).then(() => 1)" % json.dumps(run), wait=True)
    c.until("!!document.querySelector('#messages .pagefile iframe')", 20, "the game")
    time.sleep(3)
    press(c, "document.querySelector('#messages .pagefile iframe')")
    time.sleep(1.2)
    keys = lambda kind, key, code: c.call("Input.dispatchKeyEvent", {"type": kind, "key": key, "code": code, "windowsVirtualKeyCode": 88 if key == "x" else 32})
    keys("keyDown", "x", "KeyX")  # it shoots as long as that's held, and jumps now and then
    for _ in range(int(os.environ.get("GAME_JUMPS", "4"))):
        keys("keyDown", " ", "Space")
        time.sleep(0.25)
        keys("keyUp", " ", "Space")
        time.sleep(0.9)
    # it was put together here in seconds: the line says what such a game took (12 minutes and 79,562 tokens on three computers, Dec 29 2026)
    c.eval("""(() => { const el = document.querySelector('#messages .long-run'), r = el._m.long_run, n = r.steps.length;
      r.began = new Date(Date.parse(r.ended) - 12 * 60000).toISOString(); r.steps.forEach((s, i) => { s.tokens = Math.floor(79562 / n) + (i < 79562 % n ? 1 : 0); }); lrDraw(el, el._m); })()""")
    c.shot(os.path.join(OUT, "hydra-game.png"))
    print("hydra's game:", c.eval("document.querySelector('#messages .plan').innerText").replace("\n", " | ")[:300])
    keys("keyUp", "x", "KeyX")
    c.eval("setHydra(false)")


def long_run(c):
    """A long run while it goes on (app/long_run.go): three computers take its steps, one after another, as a script would hand them out."""
    phases = [("plan", "Plan", 4, "A plan by the %s", "writing"), ("things", "3D models", 6, "The model of a %s", "modeling"), ("parts", "Parts", 9, "The part %s", "writing"),
              ("light", "Light", 5, "Light and camera for the %s", "writing"), ("critics", "Critics", 20, "Critic of the %s", "reading")]
    names = ["harbour", "lighthouse", "boat", "pier", "net shed", "gull", "rocks", "waves", "crates", "lamp"]
    ids = {d["name"]: d["id"] for d in stack.api(18470, "GET", "/api/state")[1]["network"]["devices"]}
    json.dump({"scene": {"plan": [240], "things": [900], "parts": [720], "light": [540], "critics": [1500]}}, open(os.path.join(stack.WORK, "A", "runs.json"), "w"))  # as after a run or two
    run = stack.api(18470, "POST", "/api/runs", {"title": "A harbour at dawn", "goal": "A harbour at dawn: the last boat comes home, and the lighthouse goes out behind it.", "kind": "scene",
                                                 "phases": [{"id": i, "name": n, "of": of} for i, n, of, _, _ in phases]})[1]["id"]
    jobs = [(i, t % names[k % 10], doing, 3 + (k * 5 + len(i)) % 9) for i, _, of, t, doing in phases for k in range(of)]
    lock, over = threading.Lock(), []

    def lane(device):
        while not over:
            with lock:
                phase, title, doing, takes = jobs.pop(0)
            conn = http.client.HTTPConnection("127.0.0.1", 18470, timeout=120)
            conn.request("POST", "/api/chat", json.dumps({"message": "%s. Write a short text about it (takes %d seconds)." % (title, takes), "model": "", "no_web": True, "target": device,
                                                          "step": {"run": run, "phase": phase, "title": title, "doing": doing}}).encode(), {"X-Chimera": "1", "Content-Type": "application/json"})
            r = conn.getresponse()
            if r.status != 200:
                return  # the run has ended
            r.read()

    lanes = [threading.Thread(target=lane, args=(i,), daemon=True) for i in ids.values()]
    for t in lanes:
        t.start()
    c.resize(W, 1210)
    c.eval("openSession(%s)" % json.dumps(run))
    c.until("document.querySelectorAll('.long-run .steps > li.done').length === 2 && document.querySelectorAll('.long-run .helper.st-running').length === 3", 90, "two steps done, and three computers at the third")
    c.eval("document.querySelector('.long-run .steps > li.now [data-lr-step]').click()")
    time.sleep(3.2)  # each of the three at something else
    c.eval("(() => { const m = document.querySelector('#messages'); m.scrollTop = 0; })()")
    time.sleep(0.4)
    c.shot(os.path.join(OUT, "long-run.png"))
    print("long run:", c.eval("document.querySelector('#messages .plan').innerText").replace("\n", " | ")[:600])
    over.append(True)
    stack.api(18470, "POST", "/api/runs/%s/stop" % run)
    for t in lanes:
        t.join(15)


def run(out):
    """Take the ten screenshots into the folder `out`."""
    global OUT
    OUT = os.path.abspath(out)
    os.makedirs(OUT, exist_ok=True)
    profile = tempfile.mkdtemp(prefix="chimera-shots-chrome-")
    # A page a model wrote sits in a frame of its own, which hidden Chrome otherwise draws at another size than the page round it.
    c = Chrome(profile, size=(W, 960), scale=SCALE, features_off="IsolateSandboxedIframes")
    try:
        # 1. Network
        open_view(c, "network", (1340, 930, 1.2))   # wide: keeps the two-column layout
        c.until("document.querySelectorAll('#rack > *').length >= 3 && document.querySelector('#rack').innerText.split('Lending').length >= 4", 40, "three lending computers")
        c.eval(SCRUB)
        time.sleep(1.2)
        shown = c.eval("document.querySelector('#invite').innerText")
        addresses = re.findall(r"\d{1,3}(?:\.\d{1,3}){3}:\d+", shown)
        # The LAN example, and the Tailscale one when this computer has Tailscale: anything else may be a real address.
        assert addresses in (["192.168.1.20:7480"], ["192.168.1.20:7480", "100.101.102.103:7480"]), "the real address may still be on screen: " + shown
        bottom = c.eval("(() => { const e = [...document.querySelectorAll('#rack > *, #mine > *, #view-network button')].filter(e => e.offsetParent); return Math.max(...e.map(e => e.getBoundingClientRect().bottom)) + scrollY; })()")
        c.shot(os.path.join(OUT, "network.png"), clip=(0, 0, 1340, bottom + 34))  # ends under the last computer, not in an empty page
        print("network ok")

        # 2. Models, on the smallest computer, which has the most left to get (the Tools block is left out: it lists
        # what this real Mac happens to have installed)
        open_view(c, "models", (1340, 900, 1.2), at=C)
        c.eval("document.querySelector('#models-tabs [data-mtab=browse]').click()")  # the picks are under Browse
        time.sleep(0.8)
        c.until("document.querySelectorAll('#picks > *').length >= 5", 30, "the picks")
        c.eval("""(() => { const h = [...document.querySelectorAll('#view-models h2')].find(h => h.textContent.trim() === 'Tools');
          let el = h && h.parentElement; while (el) { const next = el.nextElementSibling; el.style.display = 'none'; el = next; } })()""")
        # The picture and 3D tools too: they say what this real Mac has (its Blender, its free space)
        c.eval("(() => { const w = document.getElementById('asset-tools-wrap'); if (w) w.style.display = 'none'; })()")
        time.sleep(1)
        bottom = c.eval("(() => { const rows = document.querySelectorAll('#picks > *'); const r = rows[Math.min(8, rows.length - 1)].getBoundingClientRect(); return r.bottom + scrollY; })()")
        c.shot(os.path.join(OUT, "models.png"), clip=(0, 0, 1340, bottom + 5))  # ends cleanly under a row of the list
        print("models ok")

        # 3. ordinary chats: two through the API so the chat list looks used, then one in the UI, run on another computer
        for m in ("Explain how a heat pump works in plain words.", "Give me five names for a neighbourhood bakery."):
            seed_chat(m)
            time.sleep(1.1)
        open_view(c, "chat", (W, 700))
        type_and_send(c, QUESTION, device="Gaming PC")
        c.until("!!document.querySelector('#messages .thumb')", 60, "the reply")  # its thumbs show once it's done
        time.sleep(1.5)
        print("reply line:", c.eval("document.querySelector('#messages').innerText").replace("\n", " | ")[-260:])
        c.shot(os.path.join(OUT, "chat.png"))
        print("chat ok")

        # 4. Romulus & Remus: this computer's model writes, the other's reads it, and what they did is opened
        twins = "(() => { const t = document.querySelector('#chk-twins'); if (t.checked !== %s) t.click(); })()"
        c.eval(twins % "true")
        c.resize(W, 1020)
        type_and_send(c, FUNCTION, device="MacBook Pro")
        c.until("!!document.querySelector('#messages .twins') && !!document.querySelector('#messages .thumb')", 90, "the two to be done")
        c.eval("document.querySelector('.twins .tw-more').open = true")
        time.sleep(1)
        c.eval("(() => { const m = document.querySelector('#messages'); m.scrollTop = m.scrollHeight; })()")
        time.sleep(0.6)
        print("the two:", c.eval("document.querySelector('.twins').innerText").replace("\n", " | ")[:300])
        c.shot(os.path.join(OUT, "twins.png"))
        c.eval(twins % "false")
        print("twins ok")

        # 5. a plan, changed as a drawing: its last step is dragged to before the one it belongs before
        c.resize(W, 900)
        type_and_send(c, IDEA, device="MacBook Pro")
        c.until("[...document.querySelectorAll('#messages [data-msg-act=plan]')].some((x) => x.getClientRects().length)", 60, "the way to change the plan")
        press(c, "[...document.querySelectorAll('#messages [data-msg-act=plan]')].find((x) => x.getClientRects().length)")
        c.until("!!document.querySelector('.plan-board iframe')", 10, "the board")
        time.sleep(2.5)
        board = inside(c, "/plan-board")
        assert board("board.plan().rows.length") == 6, "the board doesn't show the plan"

        def where(name):  # the middle of a step's box, in the window
            x, y = board("""(() => { const s = board.plan().rows.flat().find((x) => x.name === %s), p = board.laid().get(s.id), a = board.api.getAppState(), z = a.zoom.value, d = document.querySelector("#draw").getBoundingClientRect();
              return [d.left + (p.x + p.w / 2 + a.scrollX) * z, d.top + (p.y + p.h / 2 + a.scrollY) * z]; })()""" % json.dumps(name))
            fx, fy = c.eval("(() => { const r = document.querySelector('.plan-board iframe').getBoundingClientRect(); return [r.x, r.y]; })()")
            return x + fx, y + fy
        (ax, ay), (bx, by) = where("Bake for the neighbours"), where("Open the door")
        drag(c, where("Tell people"), ((ax + bx) / 2, by - (by - ay) * 0.42))
        c.until("/“Tell people” was moved/.test(document.querySelector('.plan-said').innerText)", 5, "what the model will be told")
        time.sleep(1.2)
        print("the plan:", c.eval("document.querySelector('.plan-said').innerText").replace("\n", " | ")[:300])
        c.shot(os.path.join(OUT, "plan.png"))
        press(c, "document.querySelector('[data-plan=close]')")
        c.until("!document.querySelector('.plan-board')", 5, "the board to go")
        print("plan ok")

        # 6. a long task, as a script starts one, and Hydra's run
        hydra(c)
        hydra_game(c)
        c.resize(W, 820)
        long_task(c, GOAL)
        mid = ("(() => { const t = document.querySelector('#messages').innerText; return t.includes('Working') && (t.match(/\\bOn \\S/g) || []).length >= 3 && t.includes('tokens'); })()")
        try:
            c.until(mid, 40, "a mid-run frame with three computers")
            time.sleep(0.2)
            c.shot(os.path.join(OUT, "long-task.png"))
            print("long task (mid-run) ok")
        except RuntimeError as e:
            print("no mid-run frame:", e)
        c.until("document.querySelector('#messages').innerText.includes('finished page') && !!document.querySelector('#messages .thumb')", 120, "the finished task")
        time.sleep(1.5)
        c.resize(W, 1230)
        time.sleep(0.8)
        # a finished task folds to its title: its steps are opened, and the page it made is shown instead of its code
        c.eval("(() => { const h = document.querySelector('#messages button.plan-head[aria-expanded=false]'); if (h) h.click(); })()")
        c.eval("document.querySelector('#messages [data-code-act=preview]').click()")
        c.until("!!document.querySelector('#messages .preview > iframe') && document.querySelectorAll('#messages .plan .pstep, #messages .plan li, #messages .plan .step').length >= 4", 20, "the steps and the page")
        time.sleep(1.5)
        c.eval("(() => { const m = document.querySelector('#messages'); const card = m.querySelector('.msg.assistant.task') || m.children[1]; m.scrollTop += card.getBoundingClientRect().top - m.getBoundingClientRect().top - 14; })()")
        time.sleep(1.2)
        c.shot(os.path.join(OUT, "long-task-done.png"))
        print("long task (done) ok")
        pile(c)
        long_run(c)

        # 7. the first-run card, on a fresh computer (its prefilled computer name is replaced)
        c.resize(W, 800)
        c.goto(D, ready=READY)
        c.until("!document.querySelector('#setup').hidden", 20, "the setup card")
        c.eval("""(() => { const o = document.querySelector('#su-owner'), d = document.querySelector('#su-device');
          o.value = 'Maya'; o.dispatchEvent(new Event('input', {bubbles: true})); d.value = "MacBook Pro"; d.dispatchEvent(new Event('input', {bubbles: true})); })()""")
        time.sleep(1)
        r = c.eval("(() => { const b = document.querySelector('#setup .setup-card').getBoundingClientRect(); return [b.x, b.y, b.width, b.height]; })()")
        pad = 1
        c.shot(os.path.join(OUT, "setup.png"), clip=(r[0] - pad, r[1] - pad, r[2] + 2 * pad, r[3] + 2 * pad))
        print("setup ok", r)
    finally:
        c.close()
        shutil.rmtree(profile, ignore_errors=True)


if __name__ == "__main__":
    run(sys.argv[1] if len(sys.argv) > 1 else os.path.join(HERE, "out"))
