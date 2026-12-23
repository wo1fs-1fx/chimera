"""chimeraDAW for Chimera: writes a song, or exports one, with a copy of the app that has no window and makes no
sound. It never touches the copy the person has open: this one keeps its songs and sounds in a folder of its own.
One JSON object comes in on the standard input and one goes out (apps/README.md):

    {"action": "make", "style": "neuro", "tempo": 174, "length": "short", "feel": "darker"}
    {"action": "export", "song": "/a/Cold Cathedral.chimeradaw", "as": "stems"}

The app takes its commands over a WebSocket on this computer, as its own page does. Runs on Python 3.9 and later,
with nothing installed.
"""
import base64
import json
import os
import random
import re
import secrets
import shutil
import socket
import struct
import subprocess
import sys
import threading
import time

ASK = json.load(sys.stdin)
APP, OUT, KEEP, TMP = ASK["app"], ASK["out"], ASK["keep"], os.environ["TMPDIR"]
HOME = os.path.join(KEEP, "studio")
PATH_FOR_IT = os.path.join(TMP, "path.txt")  # where the app reads which file to open or save, so it never asks
JSC = "/System/Library/Frameworks/JavaScriptCore.framework/Versions/Current/Helpers/jsc"
STYLES = {"roll": 174, "neuro": 172, "jump": 174, "break": 170, "half": 170, "four": 128}
LENGTHS = {"short": 0.1, "medium": 0.45, "long": 0.8}


def answer(ok, say="", **more):
    print(json.dumps({"ok": ok, "say" if ok else "error": say, **more}), flush=True)
    sys.exit(0 if ok else 1)


SAID = []


def progress(fraction, message):
    fraction = round(fraction, 2)
    if SAID[-1:] == [(fraction, message)]:
        return
    SAID.append((fraction, message))
    print(json.dumps({"event": "progress", "fraction": fraction, "message": message}), file=sys.stderr, flush=True)


class Studio:
    """The app without a window, and the socket its page would use."""

    def __init__(self):
        os.makedirs(HOME, exist_ok=True)
        token = secrets.token_hex(16)
        env = dict(os.environ, CHIMERA_DAW_HOME=HOME, CHIMERA_DAW_ANSWER=PATH_FOR_IT, CHIMERA_DAW_FORGE="1")
        self.p = subprocess.Popen([os.path.join(APP, "Contents", "MacOS", "Chimera DAW"), "--headless", "--null-audio", "--no-plugins", "--fresh",
                                   "--port", "0", "--token", token, "--for", "280"], env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        line = self.p.stdout.readline().decode("utf-8", "replace")
        at = re.search(r"127\.0\.0\.1:(\d+)", line)
        if not at:
            answer(False, "chimeraDAW didn't start: " + (line + self.p.stderr.read(400).decode("utf-8", "replace")).strip())
        port = int(at.group(1))
        self.s = socket.create_connection(("127.0.0.1", port), 10)
        self.s.sendall(("GET /ws?k=%s HTTP/1.1\r\nHost: 127.0.0.1:%d\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\n"
                        "Sec-WebSocket-Version: 13\r\nOrigin: http://127.0.0.1:%d\r\n\r\n" % (token, port, base64.b64encode(os.urandom(16)).decode(), port)).encode())
        head = b""
        while b"\r\n\r\n" not in head:
            c = self.s.recv(1)
            if not c:
                break
            head += c
        if b" 101 " not in head.split(b"\r\n")[0]:
            answer(False, "chimeraDAW didn't take the connection.")
        self.s.settimeout(None)
        self.said = []
        threading.Thread(target=self.listen, daemon=True).start()

    def read(self, n):
        b = b""
        while len(b) < n:
            c = self.s.recv(n - len(b))
            if not c:
                raise EOFError
            b += c
        return b

    def listen(self):
        try:
            while True:
                kind, n = self.read(2)
                n &= 127
                if n == 126:
                    n = struct.unpack(">H", self.read(2))[0]
                elif n == 127:
                    n = struct.unpack(">Q", self.read(8))[0]
                body = self.read(n)
                if kind & 15 == 1:  # the pictures it draws 60 times a second are the others
                    self.said.append(json.loads(body))
        except (EOFError, OSError, ValueError):
            pass

    def send(self, message):
        d, mask = json.dumps(message).encode(), os.urandom(4)
        n = len(d)
        head = bytes([0x81, 0x80 | n]) if n < 126 else bytes([0x81, 0x80 | 126]) + struct.pack(">H", n) if n < 65536 else bytes([0x81, 0x80 | 127]) + struct.pack(">Q", n)
        self.s.sendall(head + mask + bytes(c ^ mask[i & 3] for i, c in enumerate(d)))

    def wait(self, kind, since, seconds, tell=None):
        """The next message of a kind, from those after the first `since`."""
        end = time.time() + seconds
        while time.time() < end and self.p.poll() is None:
            new = self.said[since:]
            for m in new:
                if m.get("t") == kind:
                    return m
            if tell:
                tell(new)
            time.sleep(0.02)
        return None

    def ask(self, message, kind, seconds, tell=None):
        since = len(self.said)
        self.send(message)
        return self.wait(kind, since, seconds, tell)

    def stop(self):
        self.p.terminate()
        try:
            self.p.wait(10)
        except subprocess.TimeoutExpired:
            self.p.kill()


def opened():
    """The app, with its own sounds. The first time it makes them, which it only does while it runs, and finds them
    the next time it starts."""
    made = os.path.join(HOME, "Samples", "Chimera", ".made")
    if not os.path.exists(made):
        progress(0.05, "making its sounds, once")
        s, end = Studio(), time.time() + 90
        while not os.path.exists(made) and time.time() < end and s.p.poll() is None:
            time.sleep(0.2)
        time.sleep(3)
        s.stop()
        if not os.path.exists(made):
            answer(False, "chimeraDAW couldn't make its own sounds.")
    return Studio()


def bounce(studio, message, name):
    def tell(new):
        p = [m.get("p") for m in new if m.get("t") == "bounce"]
        if p and p[-1]:
            progress(0.3 + 0.7 * p[-1], "writing " + name)

    done = studio.ask(message, "bounced", 240, tell)
    if not done or not done.get("ok"):
        words = [m.get("text") or m.get("s") for m in studio.said if m.get("t") == "toast"]
        answer(False, "chimeraDAW couldn't write it. " + (str(words[-1]) if words and words[-1] else ""))
    return done["path"]


def path_is(p):
    with open(PATH_FOR_IT, "w", encoding="utf-8") as f:
        f.write(p)


def plain(name):
    return re.sub(r"[^\w .,()+'-]", "", name).strip(" .") or "song"


def parts(model):
    at, out = 0, []
    for x in model.get("sec") or []:
        s = at * 240 / model["bpm"]
        out.append("%d:%02d %s" % (s // 60, s % 60, x.get("name") or "part"))
        at += x.get("bars") or 0
    s = at * 240 / model["bpm"]
    return "%d:%02d long, %g BPM. %s." % (s // 60, s % 60, model["bpm"], ", ".join(out))


def make():
    style = ASK.get("style") or random.choice(["roll", "neuro", "jump", "break", "half"])
    tempo = min(200, max(60, float(ASK.get("tempo") or STYLES[style])))
    studio = opened()
    try:
        model = studio.wait("model", 0, 20)
        lib = studio.wait("lib", 0, 20)
        if not model or not lib:
            answer(False, "chimeraDAW started, but said nothing of its sounds.")
        knows = os.path.join(TMP, "knows.json")
        with open(knows, "w", encoding="utf-8") as f:
            json.dump({"types": model["types"], "devices": model["devices"], "lib": lib["list"]}, f)
        progress(0.2, "writing the song")
        asked = {"seed": random.randrange(1, 1 << 30), "tempo": tempo, "style": style, "length": LENGTHS[ASK.get("length") or "medium"]}
        p = subprocess.run([JSC, "-m", os.path.join(os.path.dirname(os.path.abspath(__file__)), "compose.mjs"), "--", os.path.join(APP, "Contents", "Resources", "web"), knows, json.dumps(asked)],
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        try:
            song = json.loads(p.stdout.decode("utf-8").strip().splitlines()[-1])
        except (ValueError, IndexError):
            answer(False, "Its composer stopped: " + (p.stderr or p.stdout).decode("utf-8", "replace").strip()[-300:])
        model = studio.ask(song, "model", 20)
        if not model:
            answer(False, "chimeraDAW didn't take the song.")
        notes = []
        if ASK.get("feel"):
            since = len(studio.said)
            studio.send({"c": "say", "text": ASK["feel"][:250] + ", whole song"})
            time.sleep(0.6)
            new = studio.said[since:]
            if any(m.get("t") == "toast" for m in new):
                notes.append("It didn't know the words in feel. It knows: darker, brighter, harder, softer, busier, sparser, calmer, stranger, wider, closer, a tempo and a key.")
            model = ([m for m in new if m.get("t") == "model"] or [model])[-1]
        name = plain(os.path.splitext(ASK.get("save_as") or model["title"])[0])
        wav = bounce(studio, {"c": "bounce", "what": "song", "end": "ring", "bits": 16}, name)
        shutil.move(wav, os.path.join(OUT, name + ".wav"))
        path_is(os.path.join(OUT, name + ".chimeradaw"))
        studio.ask({"c": "save", "as": 1}, "saved", 10)
        answer(True, "\"%s\", %s: %s" % (model["title"], style, parts(model)), notes=notes,
               next="To change it, make another. export gives its stems or its motion.")
    finally:
        studio.stop()


def export():
    studio = opened()
    try:
        studio.wait("model", 0, 20)
        copy = os.path.join(TMP, os.path.basename(ASK["song"]))  # opened from a copy: the app saves over what's open
        shutil.copyfile(ASK["song"], copy)
        path_is(copy)
        model = studio.ask({"c": "open"}, "model", 20)
        if not model:
            answer(False, "chimeraDAW couldn't open that song.")
        name, kind = plain(os.path.splitext(os.path.basename(ASK["song"]))[0]), ASK["as"]
        if kind in ("wav", "m4a"):
            wav = bounce(studio, {"c": "bounce", "what": "song", "end": "ring", "bits": 16}, name)
            if kind == "wav":
                shutil.move(wav, os.path.join(OUT, name + ".wav"))
            else:
                p = subprocess.run(["/usr/bin/afconvert", "-f", "m4af", "-d", "aac", "-b", "192000", wav, os.path.join(OUT, name + ".m4a")], stderr=subprocess.PIPE)
                os.remove(wav)
                if p.returncode:
                    answer(False, "macOS couldn't make an M4A of it: " + p.stderr.decode("utf-8", "replace").strip()[-200:])
            answer(True, "\"%s\": %s" % (model["title"], parts(model)))
        folder = bounce(studio, {"c": "forBlender"}, name)
        if kind == "motion":
            shutil.move(os.path.join(folder, "song.json"), os.path.join(OUT, name + " motion.json"))
            say = "Its bpm, sections, and channels (kick, snare, bass and more, 0 to 1) and bands at 60 a second: channels.kick[n] is n/60 seconds in."
        else:
            to = os.path.join(OUT, name + " stems")
            shutil.move(os.path.join(folder, "stems"), to)
            say = "Its stems: " + ", ".join(sorted(os.path.splitext(f)[0] for f in os.listdir(to))) + "."
        shutil.rmtree(folder, ignore_errors=True)
        answer(True, say)
    finally:
        studio.stop()


make() if ASK["action"] == "make" else export()
