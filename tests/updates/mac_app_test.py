#!/usr/bin/env python3
"""Has a Mac app of Chimera's take updates of itself, for real:

    python3 tests/updates/mac_app_test.py <a scratch folder> [--port 21250]

It builds the app with a key and build times made up for this run, under a name and bundle id of its own, and
opens it as Finder would (/usr/bin/open), so macOS sees an app that changes itself. It updates with its window
put away and with it open, and to builds that crash and hang; then both parts of the finisher are ended in the
middle, as if the power had gone; and it runs from a folder it can't write to. Its windows open behind what's on
the screen, and it has a data folder, home folder and ports of its own. The first app is signed ad hoc, as they
all were before they had a signature of their own (packaging/signature.sh); the ones after it carry one, made for
this run. Needs Go and swiftc. About a minute and a half."""
import argparse, http.client, json, os, plistlib, re, shutil, signal, subprocess, sys, time, urllib.error, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
APP = os.path.join(HERE, "..", "..", "app")
SIGNATURE = os.path.join(APP, "packaging", "signature.sh")
ID = "local.chimera.updates-test"
SECONDS = "8"
stamp = lambda day: f"2026-12-{day:02d}T10:00:00Z"
FIRST, NEW, CRASH, HANG, LAST = (stamp(d) for d in range(1, 6))
LSREGISTER = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"

checks = failed = 0


def check(what, ok, more=""):
    global checks, failed
    checks += 1
    failed += not ok
    print(("  ok   " if ok else "  FAIL ") + what + ("" if ok else f"\n         {more}"), flush=True)
    return ok


def wait(what, ok, secs=45):
    end = time.time() + secs
    while time.time() < end:
        try:
            v = ok()
            if v:
                return v
        except (OSError, ValueError, KeyError, http.client.HTTPException):
            pass
        time.sleep(.05)
    check(what, False, f"waited {secs} s")
    return None


def alive(pid):
    try:
        os.kill(pid, 0)
        return True
    except (ProcessLookupError, TypeError):
        return False


def run(*args, **more):
    p = subprocess.run(args, capture_output=True, text=True, **more)
    return p.returncode, (p.stdout + p.stderr).strip()


def ours():
    """What runs from the scratch folder: (pid, its parent, command)."""
    out = subprocess.run(["ps", "-axww", "-o", "pid=,ppid=,command="], capture_output=True, text=True).stdout
    rows = [l.split(None, 2) for l in out.splitlines() if WORK in l and "mac_app_test.py" not in l]
    return [(int(a), int(b), c) for a, b, c in rows if not c.startswith("ps ")]


def windows(pid):
    """How many windows of a process are on the screen."""
    return int(run(os.path.join(BUILDS, "windows"), str(pid))[1] or 0)


# ---------- the builds ----------

BROKEN = """package main

import (
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func init() {
	for _, a := range os.Args[1:] {
		if strings.HasPrefix(a, "--version") || strings.HasPrefix(a, "--finish-update") {
			return
		}
	}
	%s
	_, _, _ = time.Now, signal.Ignore, syscall.SIGTERM
}
"""

# Its own windows, wherever a test's are kept: behind everything else, or behind the desktop picture.
WINDOWS = """import CoreGraphics
let pid = Int(CommandLine.arguments[1]) ?? 0, desktop = Int(CGWindowLevelForKey(.desktopWindow))
let all = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]] ?? []
print(all.filter { w in
    let layer = w[kCGWindowLayer as String] as? Int ?? 1
    return (w[kCGWindowOwnerPID as String] as? Int) == pid && (layer == 0 || layer < desktop)
}.count)
"""

# What somebody has typed in the first build's window, for a page that leaves such things to the next one.
WORDS = "Half a message about the picker, and then"
TYPED = """
{
  const box = document.querySelector("#prompt"), at = setInterval(() => {
    if (!S || !live.ok) return;
    clearInterval(at);
    box.value = %s;
    box.dispatchEvent(new Event("input", { bubbles: true }));
  }, 200);
}
"""


def build_all():
    """Every build as an app of its own, and an update of each."""
    global TOOL, KEY
    TOOL, KEY = os.path.join(BUILDS, "tool"), os.path.join(BUILDS, "key.txt")
    subprocess.run(["go", "build", "-o", TOOL, "."], cwd=APP, check=True)
    run(TOOL, "--update-key", "make", KEY)
    public = run(TOOL, "--update-key", "public", KEY)[1]
    with open(os.path.join(BUILDS, "windows.swift"), "w") as f:
        f.write(WINDOWS)
    subprocess.run(["swiftc", "-o", os.path.join(BUILDS, "windows"), os.path.join(BUILDS, "windows.swift")], check=True)
    signature = os.path.join(BUILDS, "signature.pem")
    run(SIGNATURE, "make", signature)
    name = run(SIGNATURE, "name", signature)[1]
    env = {**os.environ, "SWIFT_FLAGS": "-D CHIMERA_TESTS", "ONLY": "mac", "OUT": os.path.join(BUILDS, "out"), "STAMP": FIRST, "UPDATE_KEY": KEY, "SIGN_KEY": signature}
    subprocess.run(["bash", os.path.join(APP, "build.sh")], env=env, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    check("build.sh makes the app and its update", os.path.exists(os.path.join(BUILDS, "out", "Chimera-update.zip")) and os.path.exists(os.path.join(BUILDS, "out", "update", "manifest.sig")))
    known = lambda app: (re.findall(r"designated => (.*)", run("codesign", "-d", "-r-", app)[1]) or [""])[0]
    out = os.path.join(BUILDS, "out", "Chimera.app")
    check("signed with its own signature, the app and the programs in it", len(name) == 40 and all(f'certificate leaf = H"{name.lower()}"' in known(p) for p in
          [out, os.path.join(out, "Contents", "MacOS", "chimera"), *(os.path.join(out, "Contents", "Helpers", h) for h in os.listdir(os.path.join(out, "Contents", "Helpers")))]), known(out))
    apps, updates = {}, {}
    for built, breaks in ((FIRST, ""), (NEW, ""), (LAST, ""), (CRASH, "os.Exit(3)"), (HANG, "signal.Ignore(syscall.SIGTERM)\n\ttime.Sleep(time.Hour)")):
        app = os.path.join(BUILDS, built[:10], "Try.app")
        shutil.copytree(os.path.join(BUILDS, "out", "Chimera.app"), app)
        flags = ["-trimpath", "-ldflags", f"-s -w -X main.buildStamp={built} -X main.updateKeyExtra={public}"]
        instead = {}
        if breaks:
            instead["zz_broken.go"] = BROKEN % breaks
        elif built == FIRST and KEEPS:
            with open(os.path.join(APP, "web", "live.js")) as f:
                instead["web/live.js"] = f.read() + TYPED % json.dumps(WORDS)
        if instead:
            files = {}
            for name, text in instead.items():
                files[os.path.join(os.path.realpath(APP), name)] = extra = os.path.join(BUILDS, built[:10], os.path.basename(name))
                with open(extra, "w") as f:
                    f.write(text)
            overlay = os.path.join(BUILDS, built[:10], "overlay.json")
            with open(overlay, "w") as f:
                json.dump({"Replace": files}, f)
            flags += ["-overlay", overlay]
        program = os.path.join(app, "Contents", "MacOS", "chimera")
        os.remove(program)
        subprocess.run(["go", "build", *flags, "-o", program, "."], cwd=APP, check=True, env={**os.environ, "CGO_ENABLED": "0"})
        p = os.path.join(app, "Contents", "Info.plist")
        with open(p, "rb") as f:
            info = plistlib.load(f)
        info.update(CFBundleIdentifier=ID, CFBundleName="ChimeraUpdatesTest", CFBundleDisplayName="ChimeraUpdatesTest", ChimeraBuilt=built)
        with open(p, "wb") as f:
            plistlib.dump(info, f)
        sign = ["codesign", "--force", "-s", "-"] if built == FIRST else [SIGNATURE, "with", signature]
        run(*sign, "-i", ID + ".program", program)
        code, said = run(*sign, app)
        if code:
            raise SystemExit(said)
        apps[built] = app
        if built != FIRST:
            updates[built] = os.path.join(BUILDS, built[:10], "update")
            code, said = run(TOOL, "--make-update", KEY, built, updates[built], updates[built] + ".zip", f"darwin/arm64={app}")
            if code:
                raise SystemExit(said)
    # What macOS keeps with a permission is what it knows the app by, which the next build has to fit.
    asked = known(apps[NEW])
    fits = {b: run("codesign", "--verify", "-R=" + asked, apps[b])[0] == 0 for b in (FIRST, NEW, LAST)}
    check("macOS takes the signed builds for one app, and the first for another", fits == {FIRST: False, NEW: True, LAST: True}, (asked, fits))
    return apps, updates

# Two windows that are open beside Chimera's from the first build on, a picture and a page from a chat.
TOKEN = "c4" * 16
BESIDE = [{"at": "/icon-192.png", "x": 100, "y": 100, "w": 400, "h": 300}, {"at": f"/preview/{TOKEN}/", "x": 150, "y": 150, "w": 400, "h": 300}]


# ---------- the app ----------

class Mac:
    def __init__(self, app, port):
        self.port, self.home = port, os.path.join(WORK, "home")
        self.data = os.path.join(WORK, "data")
        self.place = os.path.join(WORK, "Apps", "ChimeraUpdatesTest.app")
        os.makedirs(self.home); os.makedirs(self.data); os.makedirs(os.path.dirname(self.place))
        shutil.copytree(app, self.place, symlinks=True)
        self.args = ["--data-dir", self.data, "--ui-port", str(port), "--hub-port", str(port + 8), "--ollama", "http://127.0.0.1:1"]
        # (No hidden Chrome for the skills' tests: under an app that macOS doesn't know, Chrome's updater brings
        # up "… was prevented from modifying apps".)
        self.env = {"HOME": self.home, "CFFIXED_USER_HOME": self.home, "CHIMERA_NO_AUTOPOOL": "1", "CHIMERA_TEST_QUIET": "1", "CHIMERA_TEST_UPDATE_SECONDS": SECONDS,
                    "CHIMERA_CHROME": "/nowhere"}

    def program(self):
        """Its program alone, for the first settings: it hosts a closed network, so it never looks for one."""
        p = subprocess.Popen([os.path.join(self.place, "Contents", "MacOS", "chimera"), "--no-open", *self.args], env={**os.environ, **self.env},
                             stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
        wait("its program starts", lambda: self.ping())
        self.post("/api/settings", {"auto_join": False})
        self.post("/api/network/host", {"enabled": True, "owner": "Alex", "device_name": "Mac", "name": "Updates"})
        self.post("/api/quit")
        p.wait(20)

    def open(self):
        env = [x for k, v in self.env.items() for x in ("--env", f"{k}={v}")]
        code, said = run("/usr/bin/open", "-g", "-n", *env, self.place, "--args", *self.args)
        check("macOS opens it", code == 0, said)

    def call(self, method, path, body=None):
        r = urllib.request.Request(f"http://127.0.0.1:{self.port}{path}", None if body is None else json.dumps(body).encode(),
                                   {"X-Chimera": "1", "Content-Type": "application/json"}, method=method)
        try:
            return json.load(urllib.request.urlopen(r, timeout=5))
        except urllib.error.HTTPError as e:
            return json.load(e)

    def get(self, path): return self.call("GET", path)
    def post(self, path, body=None): return self.call("POST", path, body or {})

    def ping(self):
        try:
            return self.get("/api/ping")
        except (OSError, ValueError, http.client.HTTPException):
            return {}

    def built(self): return self.ping().get("built", "")
    def mine(self): return self.get("/api/updates").get("mine") or {}

    def run(self):
        try:
            with open(os.path.join(self.data, "running.json")) as f:
                return json.load(f)
        except (OSError, ValueError):
            return {}

    def window(self):
        """The process of its window: the one that started its program."""
        pid = self.ping().get("pid")
        return next((b for a, b, _ in ours() if a == pid), 0)

    def plan(self):
        try:
            with open(os.path.join(self.data, "updates", "plan.json")) as f:
                return json.load(f)
        except (OSError, ValueError):
            return {}

    def info(self):
        with open(os.path.join(self.place, "Contents", "Info.plist"), "rb") as f:
            return plistlib.load(f)

    def add(self, update, by):
        code, said = run(os.path.join(by, "Contents", "MacOS", "chimera"), "--add-update", update, "--data-dir", self.data)
        check("an update is put on it", code == 0 and "offers it now" in said, said)

    def install(self):
        """Presses Update, and says how long nobody answered."""
        got = self.post("/api/updates/install")
        check("Update", got.get("ok"), got)
        gone, end, left = 0, time.time() + 90, ""
        while time.time() < end:
            p = self.ping()
            if not p and not gone:
                gone = time.time()
            if not p:
                left = left or self.left()
            if p and gone:
                if KEEPS:
                    check("what's typed in the window was left for the next one", left == WORDS, left)
                    wait("which has it", lambda: not self.left())
                return time.time() - gone
            time.sleep(.02)
        return check("it comes back", False, self.plan())

    def left(self):
        """What the last window's page left in its message box (live_left.go)."""
        try:
            with open(os.path.join(self.data, "window-left.json")) as f:
                return json.load(f).get("text", "")
        except (OSError, ValueError):
            return ""

    def looks_right(self, built, shown, beside=True):
        """The app that runs is the one made then, whole, with its window, as it was opened, and the two beside it. (Those are
        kept for the build that comes next, not for a computer that's started again.)"""
        ok = wait(f"the one built {built[:10]} runs", lambda: self.built() == built and self.run().get("shell") == "mac")
        code, said = run("codesign", "--verify", "--strict", self.place)
        check("it's whole, and its signature holds", ok and code == 0 and self.info()["ChimeraBuilt"] == built, (said, self.info()["ChimeraBuilt"]))
        w = self.window()
        cmd = next((c for a, _, c in ours() if a == w), "")
        check("with its window's program, opened by macOS with the same arguments", cmd.startswith(self.place + "/Contents/MacOS/ChimeraApp") and all(a in cmd for a in self.args)
              and next((b for a, b, _ in ours() if a == w), 0) == 1, cmd)
        time.sleep(1)
        n = windows(w)
        check("its window is there" if shown else "its window stays put away", n == (1 if shown else 0) + (2 if beside else 0), f"{n} windows")
        if beside: check("and so are those beside it, with what they show", self.call("GET", BESIDE[1]["at"]) == {"pears": 12}, n)
        check("nothing else of it runs", len([c for _, _, c in ours() if "/Contents/MacOS/" in c]) == 2, ours())


def main():
    t0 = time.time()
    lap = lambda what: print(f"\n{what}  ({time.time() - t0:.0f} s)", flush=True)
    lap("The builds")
    apps, updates = build_all()
    global mac
    mac = Mac(apps[FIRST], PORT)
    mac.program()

    lap("With its window put away")
    with open(os.path.join(mac.data, "resume.json"), "w") as f:
        json.dump({"at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "why": "update", "hidden": True}, f)
    with open(os.path.join(mac.data, "windows-beside.json"), "w") as f:
        json.dump({"windows": BESIDE, "previews": {TOKEN: {"html": json.dumps({"pears": 12}), "at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())}}}, f)
    mac.open()
    mac.looks_right(FIRST, False)
    time.sleep(3 if KEEPS else 0)  # somebody types
    was = mac.window()
    mac.add(updates[NEW], apps[FIRST])
    check("it's offered", mac.mine().get("words") == "An older build" and mac.mine().get("press") == "update", mac.mine())
    away = mac.install()
    print(f"         nobody answered for {away:.1f} s")
    mac.looks_right(NEW, False)
    check("the old window's program has gone", not alive(was))
    check("nothing is offered any more", not mac.get("/api/updates").get("ready"), mac.get("/api/updates"))

    lap("With its window open: a build that crashes, one that hangs")
    mac.post("/api/show")
    wait("its window opens", lambda: windows(mac.window()) == 3)
    for built, says in ((CRASH, "the new build stopped as soon as it was started"), (HANG, "the new build didn't answer within")):
        mac.add(updates[built], apps[NEW])
        away = mac.install()
        print(f"         nobody answered for {away:.1f} s")
        mac.looks_right(NEW, True)
        row = wait("it says why", lambda: (lambda r: r if r.get("state") == "failed" else None)(mac.mine())) or {}
        check(f"{row.get('words')}", says in row.get("words", "") and row.get("press") == "again", row)

    lap("The power goes in the middle")
    for step, there in (("stop", NEW), ("start", LAST)):
        mac.add(updates[LAST], apps[NEW])
        chimera = mac.ping().get("pid")
        mac.post("/api/updates/install")
        ended = wait(f"both parts of the finisher end at {step}", lambda: cut(step, chimera), 60)
        for pid, _, cmd in ours():  # what it had started already goes with the power too
            if "/Contents/MacOS/" in cmd:
                try: os.kill(pid, signal.SIGKILL)
                except ProcessLookupError: pass  # it has ended by itself since it was listed
        time.sleep(.5)
        code, said = run("codesign", "--verify", "--strict", mac.place)
        whole = mac.info()["ChimeraBuilt"]
        check(f"a whole app is in its place, the one built {whole[:10]}", ended and code == 0 and whole == there, said)
        mac.open()
        mac.looks_right(there, True, beside=False)
        if there == NEW:
            row = wait("it says that it was cut off", lambda: (lambda r: r if r.get("state") == "failed" else None)(mac.mine())) or {}
            check(f"{row.get('words')}", "cut off" in row.get("words", "") and row.get("press") == "again", row)
    wait("nothing lies beside it any more", lambda: os.listdir(os.path.dirname(mac.place)) == [os.path.basename(mac.place)], 60)

    lap("In a folder it can't write to")
    mac.post("/api/quit")
    wait("it ends", lambda: not ours())
    os.chmod(os.path.dirname(mac.place), 0o555)
    mac.open()
    mac.looks_right(LAST, True, beside=False)
    no = mac.get("/api/updates").get("no", "")
    check(f"it says that it can't: {no}", no.endswith("Apps can't be written to"), no)
    check("and doesn't try", "can't be written to" in str(mac.post("/api/updates/install").get("error")))


def cut(step, chimera):
    """Ends both parts of the finisher at once when it's at a step. A step may take a few hundredths of a second, so
    Chimera is held still while they're looked up, and then the plan is read without a pause. It writes the plan before
    it starts them: until both are there, it goes on a hundredth of a second at a time."""
    if mac.plan().get("step") != "ready":
        return False
    both, end = [], time.time() + 40
    while len(both) < 2 and time.time() < end:
        time.sleep(.01)
        os.kill(chimera, signal.SIGSTOP)
        try:
            both = [pid for pid, _, cmd in ours() if "--finish-update" in cmd]
        finally:
            os.kill(chimera, signal.SIGCONT)
    while time.time() < end:
        if mac.plan().get("step") == step:
            for pid in both:
                try: os.kill(pid, signal.SIGKILL)
                except ProcessLookupError: pass
            return len(both) == 2 and mac.plan().get("step") == step
    return False


if __name__ == "__main__":
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("folder")
    ap.add_argument("--port", type=int, default=21250, help="it uses the 9 ports from this one on")
    ARGS = ap.parse_args()
    if sys.platform != "darwin":
        raise SystemExit("this one needs a Mac")
    PORT, mac = ARGS.port, None
    KEEPS = os.path.exists(os.path.join(APP, "web", "live.js"))  # its page leaves what's typed for the next window
    WORK = os.path.join(os.path.realpath(os.path.abspath(ARGS.folder)), "updates-mac")
    if os.path.isdir(WORK):
        run("chmod", "-R", "u+w", WORK)
        shutil.rmtree(WORK)
    BUILDS = os.path.join(WORK, "builds")
    os.makedirs(BUILDS)
    t0 = time.time()
    try:
        main()
    finally:
        if mac:
            try: mac.post("/api/quit")
            except Exception: pass
        end = time.time() + 20
        while time.time() < end and ours():
            time.sleep(.1)
        for pid, _, cmd in ours():
            print("  still runs, ending it:", pid, cmd[:140])
            try: os.kill(pid, signal.SIGKILL)
            except ProcessLookupError: pass
        run("chmod", "-R", "u+w", WORK)
        for root, dirs, _ in os.walk(WORK):  # macOS forgets the apps it was shown
            for d in [d for d in dirs if d.endswith(".app")]:
                run(LSREGISTER, "-u", os.path.join(root, d))
                dirs.remove(d)
        for of in ("CACHE", "TEMP"):  # and keeps folders of its name, for what its page is drawn with
            place = run("/usr/bin/getconf", f"DARWIN_USER_{of}_DIR")[1]
            if place: shutil.rmtree(os.path.join(place, ID), ignore_errors=True)
    print(f"\n{checks - failed} of {checks} checks passed in {time.time() - t0:.0f} s")
    sys.exit(1 if failed else 0)
