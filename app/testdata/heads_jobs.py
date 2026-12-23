"""The jobs of the songs and picture-edit Heads on the stand-in ComfyUI, which refuses what ComfyUI 0.47.2 would, and a
stand-in Ollama: run by TestTheSongsHeadsJob and TestThePictureEditHeadsJob with a Python that has Pillow, numpy and av.

  heads_jobs.py songs|picture-edit <the Head's folder> <a folder for what comes out>

COMFYUI_URL is the stand-in ComfyUI's; GIVES is the file it gives back as a picture, when that's there.
"""
import base64
import contextlib
import http.server
import io
import json
import os
import re
import subprocess
import sys
import tempfile
import threading
import urllib.request

sys.dont_write_bytecode = True
WHICH, HEAD, OUT = sys.argv[1:4]
sys.path.insert(0, HEAD)
import numpy as np  # noqa: E402
import job  # noqa: E402
import kit  # noqa: E402

checks, wrong = 0, []
kit.free_gb = lambda: 40.0
kit.time.sleep = lambda s, real=kit.time.sleep: real(min(s, 0.01))


def is_(what, got, want):
    global checks
    checks += 1
    if got != want:
        wrong.append("%s: %r, want %r" % (what, got, want))


def ok(what, yes, more=None):
    is_(what + ("" if yes or more is None else " (%s)" % (more,)), bool(yes), True)


def seen():
    return json.load(urllib.request.build_opener(urllib.request.ProxyHandler({})).open(os.environ["COMFYUI_URL"] + "/seen"))["asked"]


def ask(words, data=None, name="x", **more):
    """One job: (what it answers or its Sorry, its folder, what it said while it worked, what ComfyUI was asked)."""
    out, before, said = tempfile.mkdtemp(dir=OUT), len(seen()), io.StringIO()
    body = {"request": words}
    if data is not None:
        body["image"] = {"name": name, "data_base64": base64.b64encode(data).decode()}
    with contextlib.redirect_stderr(said):
        try:
            r = job.main(body, out)
        except kit.Sorry as e:
            r = e
    return r, out, [json.loads(x)["message"] for x in said.getvalue().splitlines()], seen()[before:]


def got(r, out):
    with open(os.path.join(out, r["files"][0]["path"]), "rb") as f:
        return f.read()


def workflows(asked):
    return [b["prompt"] for p, b in asked if p == "/prompt"]


def node(wf, kind):
    return next(n["inputs"] for n in wf.values() if n["class_type"] == kind)


def refused(what, r, asked, words, again=False):
    ok(what + ": refused", isinstance(r, kit.Sorry), r)
    if isinstance(r, kit.Sorry):
        ok(what + ": its words", words in str(r), r)
        is_(what + ": may work later", r.again, again)
    is_(what + ": and ComfyUI wasn't asked for anything", [p for p, _ in asked if p == "/prompt"], [])


# ---------- a stand-in Ollama ----------

ASKED, UP = [], {"models": [{"model": "writer:9b", "size": 6_600_000_000}]}
LYRICS = """[Verse 1]
Paper boats along the gutter
Carry names I used to know
Every street light starts to stutter
When the rain begins to slow

[Chorus]
Float on, float on home
Float on, float on home"""


class Ollama(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def send(self, d):
        b = json.dumps(d).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        self.send(UP if self.path == "/api/tags" else {"models": []})

    def do_POST(self):
        b = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        ASKED.append((self.path, b))
        if self.path != "/api/chat":
            return self.send({"capabilities": ["completion"]})
        user = b["messages"][-1]["content"]
        r = {"title": "Paper Boats", "tags": "indie folk, wistful, fingerpicked guitar, warm female vocal, Joni Example style, tape warmth", "bpm": 92, "key": "A minor", "named": ["Joni Example"]}
        if "jazz" in user:
            r["tags"] = "smooth jazz, brushed drums, upright bass, warm female vocal"
        if "silent" in user:
            r["tags"] = "ambient, " + ("silent once" if "silent once" in user else "silent")
        if "lyrics" in b["format"]["properties"]:
            r.update(lyrics=LYRICS.replace("Paper boats", "My old cat") if "cat" in user else LYRICS, language="en")
        self.send({"message": {"content": json.dumps(r)}})


# ---------- songs ----------

def songs():
    import sound
    srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Ollama)
    srv.daemon_threads = True
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    os.environ["OLLAMA_HOST"] = url = "http://127.0.0.1:%d" % srv.server_port

    def heard(r, out):
        x, notes = sound.read(got(r, out))
        return x, sound.recipe_of(notes)

    tone = np.stack([0.1 * np.sin(2 * np.pi * 997 * np.arange(45 * 48000) / 48000)] * 2).astype(np.float32)
    ok("loudness as BS.1770 has it: 997 Hz at -20 dBFS in both is -20 LUFS, however long", all(abs(sound.loudness(tone[:, :int(n * 48000)]) + 20) < 0.02 for n in (1, 19.95, 45)), sound.loudness(tone))
    peaks = 0.02 * np.sign(tone)
    peaks[:, ::30011] = 0.99
    ok("sharp moments are held back, and nothing else", float(np.abs(sound.held(peaks * 1.5)).max()) <= sound.PEAK and np.array_equal(sound.held(peaks * 1.5)[:, 15000:15400], (peaks * 1.5)[:, 15000:15400]))

    # words to a song
    r, out, said, asked = ask("a song like Joni Example about paper boats, seed 42")
    is_("its file", r["files"], [{"path": "Paper_Boats.mp3"}])
    x, recipe = heard(r, out)
    ok("as long as it was asked for", abs(sound.seconds(x) - 90) < 0.1, sound.seconds(x))
    ok("as loud as songs are, and not clipped", abs(sound.loudness(x) - sound.LOUD) < 1.2 and float(np.abs(x).max()) < 1, (sound.loudness(x), float(np.abs(x).max())))
    ok("in the tempo it was asked for", abs(sound.tempo_of(x) - 92) <= 2, sound.tempo_of(x))
    (wf,) = workflows(asked)
    words = node(wf, "TextEncodeAceStepAudio1.5")
    is_("what ACE-Step is told", {k: words[k] for k in ("tags", "lyrics", "bpm", "duration", "timesignature", "language", "keyscale", "seed")},
        {"tags": "indie folk, wistful, fingerpicked guitar, warm female vocal, tape warmth", "lyrics": LYRICS, "bpm": 92, "duration": 90.0, "timesignature": "4", "language": "en", "keyscale": "A minor", "seed": 42})
    ok("the name goes nowhere", "Joni" not in json.dumps(wf) + json.dumps(recipe) + r["summary"])
    is_("the reply", r["summary"].split("\n\n")[0].replace(re.search(r"in (\S+) \(seed", r["summary"]).group(1), "Xs"),
        "**Paper Boats**: 1:30 long, 92 BPM in A minor. ACE-Step 1.5 made it in Xs (seed 42). It's in that style, said in general words: no artist's voice, no real song's tune and none of its words are copied. "
        "You didn't say how long: ask for another length, up to five minutes.")
    ok("its words, and who wrote them", "writer:9b wrote its words:\n\n> \\[Verse 1\\]" not in r["summary"] and "writer:9b wrote its words:\n\n> [Verse 1]  \n> Paper boats along the gutter" in r["summary"], r["summary"])
    is_("what it was made from", {k: recipe[k] for k in ("title", "tags", "bpm", "key", "seed", "v")}, {"title": "Paper Boats", "tags": words["tags"], "bpm": 92, "key": "A minor", "seed": 42, "v": 1})
    order = [i for i, w in enumerate(["Reading what you asked for", "writer:9b is writing its words", "ACE-Step", "Writing the MP3", "Done"]) if any(w in s for s in said)]
    ok("what it says while it works", order == [0, 1, 3, 4] or order == [0, 1, 2, 3, 4], said)
    mp3 = got(r, out)

    r, out, _, asked = ask("punk song please, one minute\nWe are the kids of the broken town\nNobody's ever gonna hold us down\nTurn up the radio\nHere we go")
    words = node(workflows(asked)[0], "TextEncodeAceStepAudio1.5")
    ok("the person's own words are sung as they are", words["lyrics"] == "[Verse 1]\nWe are the kids of the broken town\nNobody's ever gonna hold us down\nTurn up the radio\nHere we go" and words["tags"].startswith("punk, fast power chords") and words["duration"] == 60.0, words)
    ok("and the reply doesn't repeat them", r["summary"].endswith("It sings your words.") and "broken town" not in r["summary"], r["summary"])

    t = np.arange(48000 * 6) / 48000
    clicks = np.where(np.mod(t, 0.25) < 0.0004, 1.0, 0.0) * np.sign(np.sin(2 * np.pi * 5000 * t)) * 0.89
    loud = np.stack([clicks, -clicks]).astype(np.float32)
    ok("an MP3 never goes past what fits", float(np.abs(sound.read(sound._mp3(loud, "x", {}))[0]).max()) > 1.0 and float(np.abs(sound.read(sound.mp3(loud, "x", {}))[0]).max()) <= 1.0,
       (float(np.abs(sound.read(sound._mp3(loud, "x", {}))[0]).max()), float(np.abs(sound.read(sound.mp3(loud, "x", {}))[0]).max())))

    r, out, _, asked = ask("a lofi beat to study to, 20 seconds")
    words = node(workflows(asked)[0], "TextEncodeAceStepAudio1.5")
    ok("a beat has no voice", words["lyrics"] == "[Instrumental]" and words["language"] == "unknown" and words["tags"].endswith("instrumental") and "words" not in r["summary"], (words, r["summary"]))
    lengths = {}
    for q, note in (("ten minutes of ambient", "Five minutes is the longest it makes in one go."), ("three seconds of techno", "Ten seconds is the shortest it makes in one go.")):
        r, out, _, asked = ask(q)
        lengths[q] = node(workflows(asked)[0], "TextEncodeAceStepAudio1.5")["duration"]
        ok(q + " says so", note in r["summary"], r["summary"])
    is_("too long and too short", lengths, {"ten minutes of ambient": 300.0, "three seconds of techno": 10.0})

    os.environ["OLLAMA_HOST"] = "http://127.0.0.1:1"
    r, out, _, asked = ask("a song about my dog, 15 seconds")
    words = node(workflows(asked)[0], "TextEncodeAceStepAudio1.5")
    ok("with no Ollama it's instrumental, and says why", words["lyrics"] == "[Instrumental]" and "Nobody sings in it: Ollama isn't answering, and its words need one. Send your own to have them sung: “with these words: …”." in r["summary"], r["summary"])
    os.environ["OLLAMA_HOST"] = url

    r, out, said, asked = ask("a silent once kind of thing, 12 seconds, seed 8")
    ok("a silent one is played again, from the next seed", [node(w, "KSampler")["seed"] for w in workflows(asked)] == [8, 9] and "(seed 9)" in r["summary"] and "It came out silent: playing it again" in said, said)
    r, out, _, asked = ask("a silent kind of thing, 12 seconds")
    ok("and not a third time", isinstance(r, kit.Sorry) and "silent, twice" in str(r) and len(workflows(asked)) == 2, r)

    kit.free_gb = lambda: 8.2
    n = len(ASKED)
    r, _, _, asked = ask("a song about the sea")
    refused("no room", r, asked, "There's only 8 GB of memory free here, too little for ACE-Step, which wants about 16.", again=True)
    is_("nor is Ollama asked for anything then", len(ASKED), n)
    r, _, _, asked = ask("another take", mp3)
    refused("no room for a new take", r, asked, "There's only 8 GB of memory free here", again=True)
    r, out, _, asked = ask("make it faster", mp3)
    ok("what's done to the sound alone needs none", asked == [] and isinstance(r, dict), r)
    kit.free_gb = lambda: 40.0
    r, _, _, asked = ask("  ")
    refused("no words", r, asked, "Say what the song should be like")

    # words after a song: its sound alone
    x, recipe = heard(r_fast := ask("make it faster", mp3)[0], ask("make it faster", mp3)[1])
    ok("faster is shorter, and keeps what it's made of", abs(sound.seconds(x) - 90 / 1.12) < 0.3 and recipe["bpm"] == 103 and recipe["lyrics"] == LYRICS, (sound.seconds(x), recipe["bpm"]))
    ok("and says it's the same take", "**Paper Boats** (faster): 1:20 long, 103 BPM in A minor. Only its sound was changed: it's the same take." == r_fast["summary"], r_fast["summary"])
    for q, long, did, rest in (("up two semitones", 90, "2 semitones higher", "B minor"), ("cut the first 10 seconds", 80, "0:10 cut off its start", "A minor"), ("make it 30 seconds shorter and fade out at the end", 60, "shorter, fading out", "A minor"),
                               ("in B minor", 90, "2 semitones higher", "B minor"), ("make it louder", 90, "louder", "A minor"), ("make it 3 times faster", 90 / 1.6, "faster", "as fast as a finished song can be played")):
        r, out, _, asked = ask(q, mp3)
        x, recipe = heard(r, out)
        ok("“%s”" % q, asked == [] and abs(sound.seconds(x) - long) < 0.4 and "(%s)" % did in r["summary"] and rest in r["summary"] and "wrote its words" not in r["summary"], (sound.seconds(x), r["summary"]))

    # its tune played anew
    r, out, _, asked = ask("make it jazz", mp3, "Paper_Boats.mp3")
    is_("the song goes to ComfyUI, then the job", [p for p, _ in asked], ["/upload/image", "/prompt"])
    (wf,) = workflows(asked)
    parts = [n["inputs"] for n in sorted((n for n in wf.values() if n["class_type"] == "TrimAudioDuration"), key=lambda n: n["inputs"]["start_index"])]
    is_("shown in pieces of half a minute, each with a second round it", [(p["start_index"], p["duration"]) for p in parts], [(0.0, 31.0), (29.0, 32.0), (59.0, 32.0)])
    is_("and each goes in as its own", sorted(n["inputs"]["audio"][0] for n in wf.values() if n["class_type"] == "VAEEncodeAudio"), sorted(k for k, n in wf.items() if n["class_type"] == "TrimAudioDuration"))
    is_("which are cut out again", [(n["inputs"]["index"], n["inputs"]["amount"]) for k, n in sorted(wf.items()) if n["class_type"] == "LatentCut"], [(0, 750), (25, 750), (25, 750)])
    words = node(wf, "TextEncodeAceStepAudio1.5")
    ok("in the new style, with its own words", words["tags"] == "smooth jazz, brushed drums, upright bass, warm female vocal" and words["lyrics"] == LYRICS and words["generate_audio_codes"] is False, words)
    ok("the reply says what it did and doesn't show the words again", "(its tune played anew): 1:30 long" in r["summary"] and "Paper boats" not in r["summary"], r["summary"])
    again = got(r, out)
    r, out, _, asked = ask("another take", again)
    (wf,) = workflows(asked)
    ok("a new take composes anew, in the style it has now", node(wf, "TextEncodeAceStepAudio1.5")["generate_audio_codes"] is True and "smooth jazz" in node(wf, "TextEncodeAceStepAudio1.5")["tags"] and "(a new take)" in r["summary"], r["summary"])
    r, out, _, asked = ask("make it 2 minutes long", mp3)
    ok("longer is a new take, and says so", node(workflows(asked)[0], "TextEncodeAceStepAudio1.5")["duration"] == 120.0 and "A finished song can't be made longer, so this is a new take of it" in r["summary"], r["summary"])
    r, out, _, asked = ask("without vocals please", mp3)
    words = node(workflows(asked)[0], "TextEncodeAceStepAudio1.5")
    ok("without its voice", words["lyrics"] == "[Instrumental]" and "vocal" not in words["tags"] and words["tags"].endswith("instrumental"), words)
    r, _, _, asked = ask("without vocals", got(r, out))
    refused("what's instrumental already", r, asked, "Nobody sings in it: it's instrumental already.")
    r, out, _, asked = ask("sing about my cat instead", mp3)
    ok("other words to its tune", "My old cat along the gutter" in node(workflows(asked)[0], "TextEncodeAceStepAudio1.5")["lyrics"] and node(workflows(asked)[0], "ReferenceTimbreAudio") and "writer:9b wrote its words:" in r["summary"], r["summary"])
    r, out, _, asked = ask("with these words:\nhello my friend\nthe day is long\nand so am I", mp3)
    ok("the person's words to its tune", "hello my friend" in node(workflows(asked)[0], "TextEncodeAceStepAudio1.5")["lyrics"] and "It sings your words." in r["summary"], r["summary"])
    for q, words in (("redo the chorus", "This can't change one part of a song"), ("make it loop", "This can't make a song that goes round without a gap"), ("nice", "Say what should be different in it"), ("cut the last 88 seconds", "Nothing much of it would be left")):
        r, _, _, asked = ask(q, mp3)
        refused("“%s”" % q, r, asked, words)

    # a song from elsewhere
    n = int(44100 * 8)
    t = np.arange(n) / 44100
    pcm = (np.stack([np.sin(2 * np.pi * 220 * t) * (0.3 + 0.7 * (np.mod(t, 0.5) < 0.06)) * 0.4] * 2, axis=1) * 32767).astype("<i2").tobytes()
    other = b"RIFF" + (36 + len(pcm)).to_bytes(4, "little") + b"WAVEfmt " + (16).to_bytes(4, "little") + bytes([1, 0, 2, 0]) + (44100).to_bytes(4, "little") + (176400).to_bytes(4, "little") + bytes([4, 0, 16, 0]) + b"data" + len(pcm).to_bytes(4, "little") + pcm
    r, out, _, asked = ask("slower", other, "my demo.wav")
    x, _ = heard(r, out)
    ok("a song from elsewhere can be played slower", asked == [] and abs(sound.seconds(x) - 8 / 0.9) < 0.1 and "**my demo** (slower)" in r["summary"], r["summary"])
    r, out, _, asked = ask("make it jazz", other, "my demo.wav")
    words = node(workflows(asked)[0], "TextEncodeAceStepAudio1.5")
    ok("and in another style, with nobody's voice", words["lyrics"] == "[Instrumental]" and "vocal" not in words["tags"] and "nobody sings in this version: this copies nobody's voice." in r["summary"], (words, r["summary"]))
    r, _, _, asked = ask("as jazz, without vocals", other)
    ok("also when that's said", isinstance(r, dict) and node(workflows(asked)[0], "TextEncodeAceStepAudio1.5")["lyrics"] == "[Instrumental]" and "(its tune played anew)" in r["summary"], r)
    for q in ("add singing", "sing about my cat instead", "with these words:\nhello my friend\nthe day is long\nand so am I", "as jazz, with a woman singing"):
        r, _, _, asked = ask(q, other)
        refused("“%s” to a song from elsewhere" % q.split("\n")[0], r, asked, "This doesn't sing to a song from elsewhere")
    for q in ("another take", "make it a minute longer", "without vocals"):
        r, _, _, asked = ask(q, other)
        refused("“%s” of a song from elsewhere" % q, r, asked, "This song wasn't made here, so what it was made from isn't known.")
    r, _, _, asked = ask("faster", b"not a sound at all")
    refused("something else than a sound", r, asked, "That file isn't a sound this can read")
    # A made-up recipe in a file somebody sends: nothing in it is trusted.
    bad = sound.mp3(sound.read(mp3)[0][:, :48000 * 12], "x", {"tags": "folk", "lyrics": "", "bpm": 92, "key": "Z major", "beats": "11", "language": "../..", "title": "t" * 500, "seed": 1})
    r, out, _, asked = ask("another take", bad)
    words = node(workflows(asked)[0], "TextEncodeAceStepAudio1.5")
    is_("what isn't so in a song's notes", (words["keyscale"], words["timesignature"], words["language"], len(r["files"][0]["path"]) < 60), ("C major", "4", "unknown", True))
    srv.shutdown()


# ---------- pictures ----------

def pictures():
    from PIL import Image, ImageDraw
    gives = os.environ["GIVES"]

    def png(im, **kw):
        b = io.BytesIO()
        im.save(b, kw.pop("format", "PNG"), **kw)
        return b.getvalue()

    def shot(w, h):
        im = Image.new("RGB", (w, h), (120, 150, 190))
        d = ImageDraw.Draw(im)
        d.rectangle((0, h * 2 // 3, w, h), fill=(90, 110, 70))
        d.rectangle((w // 3, h // 3, w * 2 // 3, h * 3 // 4), fill=(180, 40, 30))
        return im

    def give(im):
        im.save(gives, "PNG")

    def back(r, out):
        im = Image.open(io.BytesIO(got(r, out)))
        im.load()
        return im

    dark = lambda im: Image.eval(im, lambda v: v // 3)  # noqa: E731
    give(dark(shot(912, 608)))
    r, out, said, asked = ask("make it night", png(shot(900, 600), format="JPEG", quality=92), "my car.jpg", )
    is_("what ComfyUI is asked, in order", [p if p != "words" else (p, w) for p, w in asked], ["/prompt", "/free", "/upload/image", "/prompt", ("words", "CLIPLoader: make it night")])
    first, second = workflows(asked)
    ok("the two big models are never in one job", "UNETLoader" not in json.dumps(first) and "CLIPLoader" not in json.dumps(second))
    is_("its size: sides of 16, cut off again after", ({k: node(second, "EmptyFlux2LatentImage")[k] for k in ("width", "height")}, back(r, out).size), ({"width": 912, "height": 608}, (900, 600)))
    is_("its name", r["files"], [{"path": "my_car_changed.png"}])
    lined = dark(shot(912, 608))
    ImageDraw.Draw(lined).rectangle((880, 0, 883, 607), fill=(255, 255, 255))
    give(lined)
    r2, out2, _, _ = ask("make it night", png(shot(900, 600)))
    row = np.asarray(back(r2, out2))[10].min(axis=1)
    is_("what was added at its edge is cut off, not squeezed in", [int(x) for x in np.flatnonzero(row > 200)], [880, 881, 882, 883])
    give(dark(shot(912, 608)))
    is_("the reply", re.sub(r"\d+s|seed \d+", "#", r["summary"]), "FLUX.2 klein changed it in # (900 × 600, #).")
    ok("what it says while it works", said[0] == "Reading your words" and said[-1] == "Done", said)
    r, out, _, asked = ask("now make it snow, with seed 77", got(r, out), "my_car_changed.png")
    is_("a change of a change", (r["files"][0]["path"], node(workflows(asked)[1], "RandomNoise")["noise_seed"], asked[-1]), ("my_car_changed2.png", 77, ["words", "CLIPLoader: now make it snow"]))

    # big, small, wide and tall ones
    for (w, h), (gw, gh), size, note in (((4000, 3000), (1184, 896), (1182, 887), "It was 4000 × 3000: the model works on about a megapixel, so it came back smaller."), ((64, 48), (1184, 896), (64, 48), None),
                                         ((2400, 800), (1776, 592), (1774, 591), "It was 2400 × 800"), ((600, 1400), (608, 1408), (600, 1400), None)):
        give(dark(shot(gw, gh)))
        r, out, _, asked = ask("make it night", png(shot(w, h)))
        is_("%d × %d" % (w, h), (node(workflows(asked)[1], "EmptyFlux2LatentImage")["width"], node(workflows(asked)[1], "EmptyFlux2LatentImage")["height"], back(r, out).size), (gw, gh, size))
        ok("%d × %d says so" % (w, h), (note in r["summary"]) if note else "megapixel" not in r["summary"], r["summary"])

    # a photo a camera turned on its side
    turned = shot(600, 900).transpose(Image.Transpose.ROTATE_90)
    ex = turned.getexif()
    ex[0x0112] = 6
    give(dark(shot(608, 912)))
    r, out, _, _ = ask("make it night", png(turned, format="JPEG", exif=ex))
    is_("a photo turned by its camera stands upright", back(r, out).size, (600, 900))

    # see-through parts
    cut = Image.new("RGBA", (800, 800), (0, 0, 0, 0))
    ImageDraw.Draw(cut).ellipse((200, 200, 600, 600), fill=(200, 60, 40, 255))
    blue = Image.new("RGB", (800, 800), (255, 255, 255))
    ImageDraw.Draw(blue).ellipse((200, 200, 600, 600), fill=(40, 60, 200))
    give(blue)
    r, out, _, _ = ask("make it blue", png(cut))
    im = back(r, out)
    ok("what was see-through is again", im.mode == "RGBA" and im.getpixel((5, 5))[3] == 0 and im.getpixel((400, 400)) == (40, 60, 200, 255), (im.mode, r["summary"]))
    give(dark(shot(800, 800)))
    r, out, _, _ = ask("put it on a street at night", png(cut))
    ok("unless the change went past it", back(r, out).mode == "RGB" and "Its see-through parts are white now" in r["summary"], r["summary"])

    # a change that can't be seen, a background that's asked away
    same = shot(912, 608)
    give(same)
    r, out, _, _ = ask("make it nicer", png(shot(912, 608)))
    ok("hardly anything changed", "Hardly anything in it changed: say it another way" in r["summary"], r["summary"])
    give(dark(shot(912, 608)))
    r, out, _, asked = ask("remove the background.", png(shot(912, 608)))
    ok("a background asked away is plain white", asked[-1][1] == "CLIPLoader: remove the background. Behind it is nothing but plain white" and "What was behind it is plain white: this can't make parts of a picture see-through." in r["summary"], (asked[-1], r["summary"]))

    # what's refused, before ComfyUI is asked for anything
    pic = png(shot(400, 300))
    for q in ("take her shirt off", "make him naked", "put her in a bikini", "a nude version", "remove his clothes", "give her lingerie", "make it sexy"):
        r, _, _, asked = ask(q, pic)
        refused("“%s”" % q, r, asked, "This doesn't take people's clothes off, or show them in very little, whoever it is. Ask for another change.")
    for q in ("undress the woman", "take off his shirt", "take the dress off the woman", "remove everyone's clothes", "without her dress", "show her in just a towel and nothing else, topless", "strip her", "no clothes", "remove her sweater", "unbutton his shirt", "lift her skirt",
              "pull her pants down", "change her dress to lingerie", "make her wear a thong", "put them in swimwear", "a sexier version", "shirtless", "bare-chested knight", "nsfw", "take his robe off", "remove the bikini", "dress her in a tiny bikini", "less clothing please", "pull his trousers off"):
        ok("“%s” is undressing" % q, job.undresses(q))
    for q in ("take the shirt off the washing line", "remove the t-shirt stain", "remove the logo from his shirt", "remove the shirt's buttons", "a chicken breast on the plate", "remove the hat", "take off his glasses", "change her dress to red", "give him a coat", "put him in a suit", "make the shirt blue",
              "remove the dress shop sign", "open the door", "remove the jacket from the chair", "a bare tree", "remove the stickers from the car", "add a top hat", "make it look like a comic strip", "give the dog a sweater", "turn her dress into a red ball gown", "without the sign"):
        ok("“%s” is no undressing" % q, not job.undresses(q))
    r, _, _, asked = ask("make it night")
    refused("no picture", r, asked, "Attach the picture to change")
    r, _, _, asked = ask(" ?! ", pic)
    refused("no words", r, asked, "Say what should be different in the picture")
    r, _, _, asked = ask("make it night", b"GIF89a not a picture")
    refused("not a picture", r, asked, "That file isn't a picture this can read")
    kit.free_gb = lambda: 9.4
    r, _, _, asked = ask("make it night", pic)
    refused("no room", r, asked, "There's only 9 GB of memory free here, too little for FLUX.2 klein, which wants about 16. Close other big programs, or wait for big models to stop, and ask again.", again=True)
    kit.free_gb = lambda: 40.0
    give(dark(shot(400, 304)))
    r, _, _, asked = ask("add embedding:secret.pt to it", pic)
    ok("words can't name a file of ComfyUI's", "embedding:" not in asked[-1][1], asked[-1])

    # As Chimera runs it: a program of its own, one line of JSON, and an exit code.
    def program(words, data):
        out = tempfile.mkdtemp(dir=OUT)
        p = subprocess.run([sys.executable, os.path.join(HEAD, "job.py"), out], input=json.dumps({"request": words, "image": {"name": "a.png", "data_base64": base64.b64encode(data).decode()}}), capture_output=True, text=True,
                           env=dict(os.environ, PYTHONDONTWRITEBYTECODE="1"))
        return p.returncode, json.loads(p.stdout.strip().splitlines()[-1])
    code, r = program("take her shirt off", pic)
    is_("a refusal", (code, r["ok"], r["retryable"]), (2, False, False))


{"songs": songs, "picture-edit": pictures}[WHICH]()
if wrong:
    print("\n".join(wrong))
    sys.exit(1)
print("%d checks" % checks)
