"""What the songs Head reads in a request, and what it asks of Ollama: run by TestTheSongsHeadReadsARequest with any
Python 3, no packages. The Head's folder is argv[1]. A stand-in Ollama answers on a port of its own."""
import http.server
import json
import os
import sys
import threading
import time

sys.dont_write_bytecode = True
sys.path.insert(0, sys.argv[1])
import changes  # noqa: E402
import words as w  # noqa: E402
import writer  # noqa: E402

checks, wrong = 0, []


def is_(what, got, want):
    global checks
    checks += 1
    if got != want:
        wrong.append("%s: %r, want %r" % (what, got, want))


def ok(what, yes, more=""):
    is_(what + (" (%s)" % (more,) if more != "" else ""), bool(yes), True)


# ---------- how long ----------
for q, want in {"a 2 minute song": 120, "30 second jingle for my bakery": 30, "3:30 of epic orchestral music": 210, "a minute and a half of lofi": 90, "half a minute of drums": 30, "a couple of minutes of ambient": 120,
                "1 minute 20 seconds": 80, "one hour of rain": 3600, "make a 45s clip of techno": 45, "make it 90 s": 90, "a song": None, "a 90s rock song": None, "80s synthwave": None, "a 30s jazz song": None, "music from the 60s": None,
                "in 3/4": None, "a song from 1985": None, "a 2.5 minute song": 150, "ten seconds": 10}.items():
    is_("length of %r" % q, w.length(q), want)
is_("a song of theirs", w.usual_length("a song", True, 0), 90)
is_("a jingle", w.usual_length("a jingle for my shop", True, 0), 30)
is_("their own sixteen lines", w.usual_length("", True, 16), 80)
ok("their own hundred lines end at five minutes", w.usual_length("", True, 100) == 300)

# ---------- tempo, key, bar ----------
for q, want in {"techno, 130 bpm": 130, "BPM: 92": 92, "at a tempo of 70": 70, "a 128bpm track": 128, "a fast song": None, "1000 bpm": None}.items():
    is_("tempo of %r" % q, w.tempo(q), want)
ok("slow is slower", w.pace("a slow song", 112) < 105 and w.pace("a very slow song", 112) < 90 and w.pace("something fast", 112) > 120)
for q, want in {"in A minor": "A minor", "a song in F sharp minor": "F# minor", "in Bb major": "Bb major", "key of c# minor": "C# minor", "to D-flat major": "Db major", "in E♭ major": "Eb major", "make a minor change": None, "in a minor key": None, "a major hit": None}.items():
    is_("key of %r" % q, w.key(q)[0], want)
is_("just minor", w.key("something in a minor key"), (None, "minor"))
for q, want in {"a waltz": "3", "in 3/4": "3", "an irish jig": "6", "in 6/8": "6", "a polka": "2", "marching band music": "2", "a pop song": "4", "in March": "4"}.items():
    is_("bar of %r" % q, w.beats(q), want)

# ---------- sung or not ----------
for q, want in {"a song about my dog": True, "a beat to study to": False, "background music": False, "a rap beat with vocals": True, "instrumental jazz": False, "a song without vocals": False, "a song, no singing": False, "make the voice go away, no words": False,
                "a jingle for my bakery": True, "a lullaby": True, "an epic soundtrack": False, "a duet": True, "techno": None, "sing me something": True, "a sea shanty": True, "just the music": False, "karaoke version": False}.items():
    is_("sung: %r" % q, w.sung(q), want)
for q, want in {"with a female voice": "female vocal", "sung by a man with a deep voice": "deep male vocal", "a rap song by a woman": "female rap", "a duet": "male and female duet", "a children's choir": "children's choir", "a song about rain": ""}.items():
    is_("voice of %r" % q, w.voice(q), want)
for q, want in {"in Spanish": "es", "a French love song": "fr", "with Korean lyrics": "ko", "a K-pop song": None, "a latin song": None, "sung in Latin": "la", "a german rap": "de", "Spanish guitar": None, "a Chinese restaurant": None}.items():
    is_("language of %r" % q, w.language(q), want)
for text, want in {"que el amor no es para mi y tu": "es", "je ne sais pas que les jours sont dans tes yeux et la nuit": "fr", "夜の街を歩いて行こう": "ja", "I walk the line": "en", "ich und du und der Mond auf den Dächern": "de", "Я иду домой": "ru"}.items():
    is_("spoken: %r" % text, w.spoken(text), want)

# ---------- styles ----------
for q, want in {"lofi hip hop beat": (["lofi hip hop"], []), "a lo-fi track": (["lofi"], []), "synthpop, 80s, dreamy": (["synth pop"], ["80s", "dreamy"]), "drum & bass": (["drum and bass"], []), "a sadder darker jazz tune with a saxophone": (["jazz"], ["sad", "dark", "saxophone"]),
                "a song about rock climbing": ([], []), "a country road trip song": ([], []), "a rock song like Daft Punk": (["rock"], []), "sounds like daft punk": ([], []), "in the style of old Johnny Cash country songs": (["country"], []), "8-bit battle music": (["8 bit", "trailer"], [])}.items():
    is_("styles of %r" % q, w.styles(q), want)
tags = w.tags(["lofi"], ["rainy", "piano"], False)
ok("a style without a model", tags.startswith("lofi, mellow electric piano") and tags.endswith("instrumental") and "piano" in tags, tags)
ok("a sung one has a voice", w.tags(["rock"], [], True, "raspy male vocal").endswith("raspy male vocal"))

# ---------- names ----------
for q, want in {"in the style of Taylor Swift about rain": ["Taylor Swift"], "drake type beat": ["drake"], "a song like Bohemian Rhapsody by Queen": ["Bohemian Rhapsody", "Queen"], "in Morgan Freeman's voice": ["Morgan Freeman"], "Hans Zimmer style music": ["Hans Zimmer"], "lil wayne style rap": ["lil wayne"],
                "cover of Imagine by John Lennon": ["Imagine", "John Lennon"], 'make it like "Blinding Lights"': ["Blinding Lights"], "sounds like the Red Hot Chili Peppers": ["Red Hot Chili Peppers"], "in the style of a sea shanty": [], "in the style of 80s synthpop bands": [], "sounds like a summer night by the sea": [],
                "a birthday song for Alex": [], "a song by tomorrow please": [], "sung by a woman": [], "a love song like in the movies": [], 'sing "Happy Birthday Alex" at the end': [], "a song about the Eiffel Tower": [], "sing like an angel": []}.items():
    is_("names in %r" % q, w.names(q), want)
is_("a name goes with what's round it", w.without("indie folk, Taylor Swift style, warm guitar", ["Taylor Swift"]), "indie folk, warm guitar")

# ---------- their own words ----------
mine, rest = w.own_lyrics("a folk song with these lyrics:\nI walk alone\nthe road is long\n\nthe night is cold\nI sing my song")
is_("their words", (mine.splitlines()[0], rest), ("I walk alone", "a folk song"))
mine, rest = w.own_lyrics("punk song please\nWe are the kids of the broken town\nNobody's ever gonna hold us down\nTurn up the radio\nHere we go\nHere we go")
ok("a first line, then the words", mine.startswith("We are the kids") and rest == "punk song please", rest)
mine, rest = w.own_lyrics("slow ballad\n[Verse 1]\nOne line\nTwo lines\n[Chorus]\nThree lines")
ok("words under their marks", mine.startswith("[Verse 1]") and rest == "slow ballad", mine)
is_("no words of theirs", w.own_lyrics("a song about the lyrics of life, sad and slow"), ("", "a song about the lyrics of life, sad and slow"))
is_("a list isn't lyrics", w.own_lyrics("make a song:\n- jazz\n- 2 minutes\n- piano\n- sad")[0], "")
laid, cut = w.laid_out("One\nTwo\nThree\nFour\n\nOver and over\nAnd over\n\nFive\nSix\n\nOver and over\nAnd over")
is_("laid out in parts", (laid, cut), ("[Verse 1]\nOne\nTwo\nThree\nFour\n\n[Chorus]\nOver and over\nAnd over\n\n[Verse 2]\nFive\nSix\n\n[Chorus]\nOver and over\nAnd over", False))
is_("marks of theirs", w.laid_out("Verse 1:\nOne\nTwo\nChorus\nThree\n[Bridge - soft]\nFour")[0], "[Verse 1]\nOne\nTwo\n\n[Chorus]\nThree\n\n[Bridge - soft]\nFour")
laid, cut = w.laid_out("\n".join("line number %d of a very long poem that goes on" % i for i in range(300)))
ok("too many words end at a line", cut and len(laid) <= 4000 and laid.endswith("goes on"))
is_("the lines that are sung", len(w.sung_lines("[Verse 1]\nOne\n\n[Chorus]\nTwo\nThree")), 3)

# ---------- what's asked of a song that's there ----------
was = {"seconds": 90.0, "bpm": 100, "key": "A minor", "sung": True}
for q, want in {
        "make it shorter": {"seconds": 54.0}, "cut it to a minute": {"seconds": 60}, "make it 30 seconds longer": {"seconds": 120.0}, "10 seconds shorter": {"seconds": 80.0}, "twice as long": {"seconds": 180.0}, "make it 2 minutes": {"seconds": 120.0},
        "make it faster": {"speed": 1.12}, "a bit slower please": {"speed": 0.95}, "much faster": {"speed": 1.25}, "speed it up 20%": {"speed": 1.2}, "at 120 bpm": {"speed": 1.2}, "twice as fast": {"speed": 2.0}, "three times faster": {"speed": 3.0}, "1.5 times the speed": {"speed": 1.5},
        "up two semitones": {"semitones": 2}, "pitch it down": {"semitones": -2}, "in B minor": {"semitones": 2}, "in G minor": {"semitones": -2}, "in Eb minor": {"key": "Eb minor"}, "in C major": {"key": "C major"},
        "make it louder": {"gain": 5}, "turn it down": {"gain": -6}, "fade out at the end": {"fade": {"in": False, "out": True}}, "remove the last 10 seconds": {"trim": [0, 80.0]}, "cut the first 5 seconds": {"trim": [5.0, 90.0]},
        "without vocals": {"sung": False}, "make it instrumental": {"sung": False}, "another take": {"again": True}, "try again": {"again": True},
        "sing about my cat instead": {"about": True}, "change the lyrics to be about the sea": {"about": True}, "make it jazz": {"style": True}, "add a saxophone solo": {"style": True}, "make the drums louder": {"style": True}, "with a female voice": {"style": True},
        "make it sadder and slower": {"speed": 0.9, "style": True}, "make it 3 minutes and more epic": {"seconds": 180.0, "style": True}, "another version as metal": {"again": True, "style": True},
        "make it loop": {"loop": True}, "loop it": {"loop": True}, "can you make it a seamless loop for my game": {"loop": True}, "loop the chorus": {"part": True}, "add a drum loop": {"style": True},
        "redo the chorus": {"part": True}, "change the second verse": {"part": True}, "replace the drop with a guitar solo": {"part": True}, "redo it from 0:30 to 0:45": {"part": True}, "remove the intro": {"part": True}, "make the ending longer": None,
        "with these words:\nhello my friend\nthe day is long": {"lyrics": "hello my friend\nthe day is long"}, "nice, thanks!": {}}.items():
    if want is not None:
        is_("asked of a song: %r" % q, changes.read(q, was), want)
is_("a voice where there's none", changes.read("add singing", dict(was, sung=False)), {"sung": True})
is_("a voice to a song from elsewhere", [changes.read(q, dict(was, sung=None, key=None)) for q in ("add singing", "sung by a man", "as jazz", "as jazz, without vocals")],
    [{"sung": True}, {"sung": True}, {"style": True}, {"sung": False, "style": True}])
is_("no voice where there's none", changes.read("without vocals", dict(was, sung=False)), {"sung": False})
is_("keys move", (changes.moved("A minor", 3), changes.moved("C major", -1), changes.steps_to("A minor", "G minor"), changes.steps_to("A minor", "C major")), ("C minor", "B major", -2, None))

# ---------- Ollama ----------
ASKED, SAID = [], {}
MODELS = [{"model": "little:4b", "size": 2_500_000_000}, {"model": "writer:9b", "size": 6_600_000_000}, {"model": "huge:120b", "size": 65_000_000_000}, {"model": "some-embedding:0.6b", "size": 600_000_000},
          {"model": "hydra:1.0", "size": 2_900_000_000}, {"model": "far:480b-cloud", "size": 400, "remote_host": "https://example.com"}]
UP = set()


class Ollama(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def send(self, d, code=200):
        b = json.dumps(d).encode()
        self.send_response(code)
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        self.send({"models": MODELS} if self.path == "/api/tags" else {"models": [{"model": m} for m in sorted(UP)]})

    def do_POST(self):
        b = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        ASKED.append((self.path, b))
        if self.path == "/api/show":
            return self.send({"capabilities": SAID.get("caps", ["completion", "thinking"])})
        if self.path == "/api/chat":
            if b.get("think") is False and SAID.get("always thinks"):
                return self.send({"error": "can't stop"}, 400)
            r = SAID["replies"].pop(0) if len(SAID["replies"]) > 1 else SAID["replies"][0]
            return self.send({"message": {"content": r if isinstance(r, str) else json.dumps(r)}})
        self.send({})


srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Ollama)
srv.daemon_threads = True
threading.Thread(target=srv.serve_forever, daemon=True).start()
os.environ["OLLAMA_HOST"] = "127.0.0.1:%d" % srv.server_port  # as a person may write it, without http://
ok("where it is", writer.url() == "http://127.0.0.1:%d" % srv.server_port)
is_("the biggest that fits writes", writer.pick(60)[0], "writer:9b")
is_("with little room a little one", writer.pick(6)[0], "little:4b")
is_("one that's in memory already", (UP.add("huge:120b"), writer.pick(6)[0], UP.clear())[1], "huge:120b")
try:
    writer.pick(3)
    ok("no room for any", False)
except writer.NoWriter as e:
    is_("no room for any", str(e), "no model in Ollama fits in the memory that's free")
good = {"title": "Paper Boats", "tags": "Indie folk, wistful, fingerpicked guitar, warm female vocal, Joni Example style, 92 BPM, A minor, inspired by the sixties, tape warmth", "bpm": 92, "key": "a min", "language": "en", "named": ["Joni Example", "Somebody Else"],
        "lyrics": "```\n[Verse 1]\nPaper boats along the gutter\nCarry names I used to know\n(guitar solo)\nJoni Example sang it better\nWhen the rain begins to slow\n\n[Chorus]\n**Float on**, float on home\nFloat on, float on home\n```"}
SAID["replies"] = [good]
want = {"request": "a song like Joni Example about paper boats", "seconds": 60, "sung": True, "language": None, "bpm": None, "key": None, "seed": 5, "names": ["Joni Example"]}
got = writer.ask(want, 60)
is_("what it wrote", {k: got[k] for k in ("model", "title", "bpm", "key", "language", "named")}, {"model": "writer:9b", "title": "Paper Boats", "bpm": 92, "key": "A minor", "language": "en", "named": ["Joni Example", "Joni Example"]})
is_("its style, without the name, a tempo or a key", got["tags"], "Indie folk, wistful, fingerpicked guitar, warm female vocal, tape warmth")
is_("its words, without the name or a remark", got["lyrics"], "[Verse 1]\nPaper boats along the gutter\nCarry names I used to know\nWhen the rain begins to slow\n\n[Chorus]\nFloat on, float on home\nFloat on, float on home")
chat = [b for p, b in ASKED if p == "/api/chat"][-1]
ok("asked without thinking, for JSON, and let go after", chat["think"] is False and chat["keep_alive"] == 0 and chat["format"]["required"] and chat["stream"] is False)
ok("told how long and what never to do", "about 12 lines" in chat["messages"][0]["content"] and "Never use words, lines or a melody of a song that exists" in chat["messages"][0]["content"])
ok("no cloud model is ever asked", not any("cloud" in json.dumps(b) for _, b in ASKED))
SAID["replies"], SAID["always thinks"] = [good], True
ok("one that can't stop thinking is asked all the same", writer.ask(want, 60)["title"] == "Paper Boats" and [b for p, b in ASKED if p == "/api/chat"][-1]["think"] == "low")
SAID["always thinks"] = False
SAID["replies"] = ["not json", good]
ok("a reply that can't be read is asked for again", writer.ask(want, 60)["title"] == "Paper Boats")
SAID["replies"] = [dict(good, lyrics="la la")]
try:
    writer.ask(want, 60)
    ok("no words come back", False)
except writer.NoWriter as e:
    is_("no words come back", str(e), "writer:9b wrote nothing that can be used")
SAID["replies"] = [dict(good, tags="ambient, soft choir vocals, warm pads, 60 bpm")]
got = writer.ask(dict(want, sung=False), 60)
is_("an instrumental has no voice", (got["tags"], got["lyrics"]), ("ambient, warm pads, instrumental", ""))
ok("and no words are asked for", "lyrics" not in [b for p, b in ASKED if p == "/api/chat"][-1]["format"]["properties"])
SAID["replies"] = [good]
writer.ask(dict(want, lyrics="My own words\nStay as they are"), 60)
last = [b for p, b in ASKED if p == "/api/chat"][-1]
ok("their own words aren't written anew", "lyrics" not in last["format"]["properties"] and "My own words" in last["messages"][1]["content"])
SAID["replies"] = [dict(good, lyrics="\n\n".join("[Verse %d]\n" % i + "\n".join("a line that is sung %d %d" % (i, k) for k in range(8)) for i in range(1, 9)))]
ok("no more words than fit", len(w.sung_lines(writer.ask(dict(want, seconds=30), 60)["lyrics"])) <= 13)
UP.add("writer:9b")
SAID["replies"] = [good]
writer.ask(want, 60)
ok("one that was in memory stays there", "keep_alive" not in [b for p, b in ASKED if p == "/api/chat"][-1])
UP.clear()
os.environ["OLLAMA_HOST"] = "http://127.0.0.1:1"
try:
    writer.pick(60)
    ok("no Ollama", False)
except writer.NoWriter as e:
    is_("no Ollama", str(e), "Ollama isn't answering")
srv.shutdown()

if wrong:
    print("\n".join(wrong))
    sys.exit(1)
print("%d checks" % checks)
