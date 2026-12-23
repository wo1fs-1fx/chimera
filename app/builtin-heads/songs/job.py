#!/usr/bin/env python3
"""Words to a song, and words after a song to a new version of it. run.py runs it on ComfyUI's own Python (PyAV and numpy).

In:  JSON on stdin, as Chimera sends a Head: {"request": words, "image": {"name", "data_base64"}}, the song to change in
     "image" when there is one
Out: an MP3 in the output folder (argv[1]) and one JSON line on stdout: {"ok", "summary", "files"}.
Progress goes to stderr as {"event": "progress", "fraction", "message"} lines.

words.py reads what's asked for, and changes.py what's asked of a song that's there. A model in Ollama writes the style in
ACE-Step's words, and the lyrics (writer.py); the person's own words are sung as they are. Then ComfyUI plays it: ACE-Step
1.5's own language model composes, and its other half plays (workflows/song_api.json), or plays the tune of a song that's
there anew (workflows/cover_api.json). sound.py measures it, brings it to a usual loudness and writes the MP3, which keeps
what it was made from in its notes, so that a change to it can start there.
"""
import base64, copy, math, os, random, re, sys, time

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import changes, comfy, kit, sound, words, writer  # noqa: E402

LEAST, WANTS = 12, 16      # GB of a Mac's memory free: under the first it isn't started. ACE-Step's one file is 10 GB
FRAMES = 25                # of what ACE-Step works on, in a second of sound
PIECE, ROUND = 30, 1       # seconds of a song it's shown at once, and how much of what's beside a piece goes with it
STEADY = {"major": ["C major", "G major", "D major", "F major", "A major"], "minor": ["A minor", "E minor", "D minor", "G minor", "B minor"]}  # the keys ACE-Step plays best
SAD = {"sad", "dark", "melancholic", "melancholy", "moody", "haunting", "eerie", "creepy", "tense", "mysterious", "lonely", "sombre", "suspenseful", "aggressive", "angry", "dramatic", "bittersweet"}

NOBODY = "It's in that style, said in general words: no artist's voice, no real song's tune and none of its words are copied."
ONE_PART = ("This can't change one part of a song and leave the rest as it is: ACE-Step in ComfyUI plays the whole song again. Ask for a new version of all of it "
            "(“as jazz”, “sing about the sea instead”, “another take”), or have it cut shorter, played faster or slower, or in another key.")
LOOP = ("This can't make a song that goes round without a gap: it has a beginning and an end. A game or a page can play it again and again, "
        "and it can be cut shorter here, or fade out at its end.")
NO_VOICE = ("This doesn't sing to a song from elsewhere: the voice in it may be somebody's, and it copies nobody's. "
            "Ask for its tune in another style, played without a voice, or for a new song with those words.")
WHAT = "Say what the song should be like: a style, a mood, what it's about, how long: “a sad piano ballad about the sea, two minutes”."
WHAT_ELSE = "Say what should be different in it: another style (“as jazz”), other words, faster or slower, shorter or longer, another key, or another take."


def pretty(seconds):
    s = int(round(seconds))
    return "%d:%02d" % (s // 60, s % 60)


def steps(seconds, cover):
    """What each step is called while it runs, in the order ComfyUI takes them, and about how long it takes. (Guesses until
    a real run has measured them: only their shares count.)"""
    if cover:
        n = max(1, math.ceil(seconds / PIECE))
        return ([("model", "Loading ACE-Step", 8), ("was", "Listening to the song", 1)] + [("seen%d" % i, "Listening to the song", 2) for i in range(n)] +
                [("words", "Reading the words", 4), ("song", "Playing it", 4 + 0.05 * seconds), ("sound", "Playing it", 3 + 0.05 * seconds), ("saved", "Playing it", 1)])
    return [("model", "Loading ACE-Step", 8), ("words", "Composing it", 4 + 0.35 * seconds), ("song", "Playing it", 4 + 0.05 * seconds),
            ("sound", "Playing it", 3 + 0.05 * seconds), ("saved", "Playing it", 1)]


def cover_of(seconds, values):
    """The workflow that plays a song's tune anew, for a song that long: it's shown to ACE-Step in pieces, since one of
    five minutes at once would take 20 GB."""
    wf = kit.workflow("cover_api.json", values)
    frames = int(round(seconds * FRAMES))
    n = math.ceil(frames / (PIECE * FRAMES))
    piece, seen, part, joined = (copy.deepcopy(wf[k]) for k in ("piece1", "seen1", "part1", "joined1"))
    for k in ("piece1", "seen1", "part1", "joined1"):
        del wf[k]
    wf["piece0"]["inputs"]["duration"] = float(PIECE + ROUND)
    wf["part0"]["inputs"]["amount"] = min(frames, PIECE * FRAMES)
    last = "part0"
    for i in range(1, n):
        a, b, c, d = (copy.deepcopy(x) for x in (piece, seen, part, joined))
        a["inputs"].update(start_index=float(PIECE * i - ROUND), duration=float(PIECE + 2 * ROUND))
        b["inputs"]["audio"] = ["piece%d" % i, 0]
        c["inputs"].update(samples=["seen%d" % i, 0], index=ROUND * FRAMES, amount=min(frames - PIECE * FRAMES * i, PIECE * FRAMES))
        d["inputs"].update(samples1=[last, 0], samples2=["part%d" % i, 0])
        wf["piece%d" % i], wf["seen%d" % i], wf["part%d" % i], wf["joined%d" % i] = a, b, c, d
        last = "joined%d" % i
    wf["after"]["inputs"]["latent"] = [last, 0]
    return wf


def play(song, t0, was=None):
    """Has ComfyUI play it: a new song, or the tune of was (a sound) in this one's style and words."""
    prefix = "chimera-%d-%x" % (os.getpid(), random.getrandbits(40))
    values = {"tags": song["tags"], "lyrics": song["lyrics"] if song["sung"] else "[Instrumental]", "seed": song["seed"], "bpm": song["bpm"], "seconds": float(song["seconds"]),
              "beats": song["beats"], "language": song["language"] if song["sung"] else "unknown", "key": song["key"], "prefix": prefix}
    if was is None:
        wf = kit.workflow("song_api.json", values)
    else:
        n = int(round(song["seconds"] * FRAMES)) * sound.RATE // FRAMES  # a whole number of what ACE-Step works on
        was = sound.np.pad(was[:, :n], ((0, 0), (0, max(0, n - was.shape[1]))))
        values["sound"] = comfy.upload(sound.wav(was), prefix + "-was.wav")
        wf = cover_of(song["seconds"], values)
    out, _ = comfy.run(wf, "Making the song", 3000, kit.teller(steps(song["seconds"], was is not None), 0.2, 0.96, t0))
    got = comfy.files(out, (".flac",))
    if not got:
        raise RuntimeError("no song came back")
    x, _ = sound.read(comfy.fetch(got[-1]))
    return x


def played(song, t0, was=None):
    """The song, ready to be heard. One that comes out silent is played again once, from another seed."""
    for again in (True, False):
        x = play(song, t0, was)
        if sound.loudness(x) > sound.SILENT:
            return sound.finished(x)
        if again:
            song["seed"] = (song["seed"] + 1) % 2**31
            kit.progress(0.2, "It came out silent: playing it again")
    raise kit.Sorry("The song came out silent, twice: ask for it again, or in other words.", again=False)


# ---------- what it's made from ----------

def in_ollama(want, t0):
    """What a model in Ollama writes for it: (answer, None), or (None, why there's none)."""
    try:
        return writer.ask(want, kit.free_gb(), lambda m: kit.progress(0.04, "%s is writing its %s, %s so far" % (m, "words" if want["sung"] and not want.get("lyrics") else "style", kit.clock(time.time() - t0)))), None
    except writer.NoWriter as e:
        return None, str(e)


def a_key(quality, seed):
    return STEADY[quality][seed % len(STEADY[quality])]


def title_from(text, kinds):
    m = re.search(r"\babout (?:the |a |an |my )?([^,.;:!?\n]{3,60})", text, re.I)
    if m:
        got = m.group(1).split()[:5]
        while got and got[-1].lower() in ("and", "with", "in", "on", "at", "for", "of", "the", "a", "to", "who", "that", "is", "but", "no"):
            got.pop()
        if got:
            return " ".join(x[:1].upper() + x[1:] for x in got)
    return (kinds[0] if kinds else "a new song").capitalize()


def new_song(text, seed, t0):
    """What the words ask for, as ACE-Step is told it, and what the reply says besides."""
    notes, named = [], words.names(text)
    own, rest = words.own_lyrics(text)
    own, cut = words.laid_out(own) if own else ("", False)
    if cut:
        notes.append("Your words are longer than ACE-Step sings in one go: they end before the last lines.")
    sung = True if own else words.sung(rest)
    asked = words.length(rest)
    seconds = asked or words.usual_length(rest, bool(sung), len(words.sung_lines(own)))
    if asked and not words.LEAST <= asked <= words.MOST:
        seconds = min(words.MOST, max(words.LEAST, asked))
        notes.append("%s is the %s it makes in one go." % ("Five minutes" if asked > words.MOST else "Ten seconds", "longest" if asked > words.MOST else "shortest"))
    elif not asked:
        notes.append("You didn't say how long: ask for another length, up to five minutes.")
    seconds = int(round(seconds))
    kinds, others = words.styles(rest)
    bpm, (key, quality) = words.tempo(rest), words.key(rest)
    language = words.language(rest) or (words.spoken(own) if own else None)
    said, why = None, None
    if sung and not own or named or not kinds:
        said, why = in_ollama({"request": rest if own else text, "seconds": seconds, "sung": bool(sung), "language": next((n.title() for n, c in words.LANGUAGES.items() if c == language), None),
                               "bpm": bpm, "key": key, "lyrics": own, "seed": seed, "names": named}, t0)
    if sung and not own and not said:  # there are no words, and nobody to write them
        notes.insert(0, "Nobody sings in it: %s, and its words need one. Send your own to have them sung: “with these words: …”." % why)
        sung = False
    if sung is None:
        sung = False
        notes.append("It's instrumental: ask for it “with singing” to have it sung.")
    usual = words.KINDS[kinds[0]] if kinds else (112 if sung else 92, 0)
    if not quality:
        quality = "minor" if (SAD & set(others) or usual[1] and not {"happy", "cheerful", "joyful", "uplifting"} & set(others)) else "major"
    voice = words.voice(rest)
    song = {"tags": said["tags"] if said else words.tags(kinds, others, sung, voice), "lyrics": (own or said and said["lyrics"] or "") if sung else "", "sung": sung, "seed": seed, "seconds": seconds,
            "bpm": bpm or said and said["bpm"] or words.pace(rest, usual[0]), "key": key or said and said["key"] or a_key(quality, seed), "beats": words.beats(rest),
            "language": language or said and said["language"] or "en", "title": said and said["title"] or title_from(rest, kinds), "by": said["model"] if said and said["lyrics"] else "you" if own else ""}
    if named or said and said["named"]:
        notes.insert(0, NOBODY)
    return song, notes


# ---------- a change to a song that's there ----------

def with_style(song, text, t0):
    """The song's style as the words ask for it now."""
    said, why = in_ollama({"request": text, "seconds": song["seconds"], "sung": song["sung"], "language": None, "bpm": None, "key": None, "lyrics": song["lyrics"] or None, "seed": song["seed"],
                           "names": words.names(text), "before": song if song["tags"] else None}, t0)
    kinds, others = words.styles(text)
    voice = words.voice(text)
    if said:
        song["tags"] = said["tags"]
    elif kinds:
        song["tags"] = words.tags(kinds, others, song["sung"], voice)
    elif others or voice:
        old = [t for t in song["tags"].split(", ") if t and not (voice and re.search(r"\b(vocals?|voice|rap)\b", t))]
        song["tags"] = ", ".join((old or ["pop"]) + others + ([voice] if voice else []))
    else:
        raise kit.Sorry("There's nobody here to work out what that means for a song (%s). %s" % (why, WHAT_ELSE))
    if kinds:
        song["title"] = "%s (%s)" % (re.sub(r" \([^()]*\)$", "", song["title"]), kinds[0])
    return bool(words.names(text) or said and said["named"])


def new_words(song, text, t0):
    """New words for the song, by a model in Ollama."""
    said, why = in_ollama({"request": text, "seconds": song["seconds"], "sung": True, "language": next((n.title() for n, c in words.LANGUAGES.items() if c == words.language(text)), None), "bpm": None, "key": None,
                           "seed": song["seed"], "names": words.names(text), "before": song if song["tags"] else None}, t0)
    if not said:
        raise kit.Sorry("The new words need a model in Ollama to write them, and %s. Send your own: “with these words: …”." % why)
    song.update(lyrics=said["lyrics"], language=said["language"] or "en", sung=True, by=said["model"])
    if not song["tags"] or "instrumental" in song["tags"]:
        song["tags"] = said["tags"]
    if said["title"]:
        song["title"] = said["title"]
    return bool(words.names(text) or said["named"])


def changed_song(text, img, seed, t0):
    """The new version of a song: what's asked of its sound alone is done to it, and the rest is played anew."""
    try:
        x, notes_in = sound.read(base64.b64decode(img["data_base64"]))
    except Exception as e:
        raise kit.Sorry("That file isn't a sound this can read (%s)." % type(e).__name__)
    made = sound.recipe_of(notes_in)
    length = sound.seconds(x)
    if length < 3:
        raise kit.Sorry("That sound is too short to make a song of.")
    song = {"tags": made["tags"], "lyrics": made["lyrics"], "sung": bool(made["lyrics"]), "bpm": made["bpm"], "key": made.get("key") if made.get("key") in words.KEYS else "C major", "beats": made.get("beats") if made.get("beats") in ("2", "3", "4", "6") else "4",
            "language": made.get("language") if made.get("language") in words.CODES else "en", "title": str(made.get("title") or "Song")[:80], "by": ""} if made else {
            "tags": "", "lyrics": "", "sung": False, "bpm": sound.tempo_of(x), "key": sound.key_of(x), "beats": "4", "language": "en", "title": re.sub(r"[_-]+", " ", kit.plain_name(img.get("name"), "Song")).strip(), "by": ""}
    song.update(seconds=length, seed=seed)
    ask = changes.read(text, {"seconds": length, "bpm": song["bpm"], "key": song["key"] if made else None, "sung": song["sung"] if made else None})
    if ask.get("part"):
        raise kit.Sorry(ONE_PART)
    if ask.get("loop"):
        raise kit.Sorry(LOOP)
    if not made:
        if ask.get("lyrics") or ask.get("about") or ask.get("sung"):
            raise kit.Sorry(NO_VOICE)  # ACE-Step takes the sound of what it's shown, a voice too
        if ask.get("style"):
            ask.pop("sung", None)  # “as jazz, without vocals”: nobody sings in it anyway
    if made and not song["sung"] and ask.get("sung") is False:
        del ask["sung"]
        if not ask:
            raise kit.Sorry("Nobody sings in it: it's instrumental already.")
    if not ask:
        raise kit.Sorry(WHAT_ELSE)
    notes, did, named = [], [], False

    # what's done to the sound as it is
    if "trim" in ask:
        a, b = max(0, ask["trim"][0]), min(length, ask["trim"][1])
        if b - a < 3:
            raise kit.Sorry("Nothing much of it would be left: it's %s long." % pretty(length))
        x = sound.cut(x, a, b)
        did.append("%s cut off its %s" % (pretty(length - (b - a)), "start" if a else "end"))
    if "speed" in ask:
        f = min(1.6, max(0.6, ask["speed"]))
        if f != ask["speed"]:
            notes.append("That's as %s as a finished song can be played and still sound like one." % ("fast" if f > 1 else "slow"))
        x = sound.played(x, speed=f)
        song["bpm"] = int(round(song["bpm"] * f))
        did.append("faster" if f > 1 else "slower")
    if ask.get("semitones"):
        n = min(12, max(-12, ask["semitones"]))
        x = sound.played(x, semitones=n)
        song["key"] = changes.moved(song["key"], n)
        did.append("%d semitone%s %s" % (abs(n), "" if abs(n) == 1 else "s", "higher" if n > 0 else "lower"))
    length = sound.seconds(x)
    want = ask.get("seconds")
    if want is not None and not words.LEAST <= want <= words.MOST:
        want = min(words.MOST, max(words.LEAST, want))
        notes.append("It makes songs of ten seconds to five minutes.")
    longer = want is not None and want > length + 2
    if want is not None and not longer and want < length - 0.5:
        x = sound.cut(x, 0, want)
        did.append("shorter")
        length = sound.seconds(x)
    song["seconds"] = length

    # what needs it played anew: with its tune, or as a new take where that can't be kept
    take = longer or "key" in ask or "sung" in ask or ask.get("again") and not ask.get("style")
    anew = take or ask.get("style") or ask.get("about") or ask.get("lyrics")
    if take and not made and (longer or "key" in ask or "again" in ask or ask.get("sung") is False):
        raise kit.Sorry("This song wasn't made here, so what it was made from isn't known. This can play its tune in another style, cut it, and play it faster, slower, higher or lower.")
    if anew:
        kit.room_for(LEAST, WANTS, "ACE-Step")
        if longer:
            song["seconds"] = int(round(want))
        if "key" in ask:
            song["key"] = ask["key"]
        if ask.get("lyrics"):
            text_, cut = words.laid_out(ask["lyrics"])
            song.update(lyrics=text_, language=words.spoken(text_), sung=True, by="you")
            song["tags"] = song["tags"].replace("instrumental", "clear lead vocal")
        elif ask.get("sung") is False:
            song.update(sung=False, lyrics="", tags=", ".join([t for t in song["tags"].split(", ") if not re.search(r"\b(vocals?|voices?|singer|rap|choir|duet)\b", t, re.I)] + ["instrumental"]))
        elif ask.get("about") or ask.get("sung") or longer and song["sung"]:
            named = new_words(song, text if ask.get("about") or ask.get("sung") else "The same song, longer: %s. Keep its words and add to them." % pretty(song["seconds"]), t0)
        if ask.get("style"):
            named = with_style(song, text, t0) or named
        if not song["tags"]:
            song["tags"] = "pop, modern production"
        if not made:
            notes.append("It wasn't made here, so nobody sings in this version: this copies nobody's voice.")
        tune = None if take else x
        if tune is not None and length > words.MOST:
            tune, song["seconds"] = tune[:, :words.MOST * sound.RATE], words.MOST
            notes.append("It plays five minutes at most, so the end is left out.")
        song["seconds"] = round(song["seconds"] * FRAMES) / FRAMES
        x = played(song, t0, tune)
        did = ["a new take" if tune is None else "its tune played anew"] + did
        if tune is None and not ask.get("again"):
            notes.append("A finished song can't be %s, so this is a new take of it: the same style%s, another tune." % (
                "made longer" if longer else "put into that key" if "key" in ask else "given a voice" if song["sung"] else "rid of its voice", "" if ask.get("sung") is not None or ask.get("about") else " and words" if song["sung"] else ""))
    if "gain" in ask:
        x = sound.held(x * sound.np.float32(10 ** (ask["gain"] / 20)))
        did.append("louder" if ask["gain"] > 0 else "quieter")
    if "fade" in ask:
        x = sound.faded(x, 4.0 if ask["fade"]["in"] else 0, 6.0 if ask["fade"]["out"] else 0)
        did.append("fading %s" % " and ".join(k for k in ("in", "out") if ask["fade"][k]))
    if named:
        notes.insert(0, NOBODY)
    if not anew:
        notes.append("Only its sound was changed: it's the same take.")
    return song, notes, x, did, anew


# ---------- the reply ----------

def reply(song, x, notes, did, took, name, showed):
    """What the person reads: what it is, and its words with who wrote them. (A change that keeps a song's words doesn't
    show them again.)"""
    head = "**%s**%s: %s long, %d BPM in %s" % (re.sub(r"[*_`\[\]<>]", "", song["title"]), " (%s)" % ", ".join(did) if did else "", pretty(sound.seconds(x)), song["bpm"], song["key"])
    head += ". ACE-Step 1.5 made it in %s (seed %d)." % (took, song["seed"]) if showed else "."
    out = [" ".join([head] + notes)]
    if showed and song["lyrics"] and song["by"]:
        by = song["by"]
        out.append("It sings your words." if by == "you" else "%s wrote its words:" % by)
        if by != "you":
            out.append("\n".join("> " + (re.sub(r"([\\`*_<>])", r"\\\1", line) + "  " if line.strip() else "") for line in song["lyrics"].splitlines()))
    return "\n\n".join(out)


def main(req, out_dir):
    t0 = time.time()
    seed, text = kit.asked_seed(str(req.get("request") or "").strip()[:12000])
    img = req.get("image") or {}
    if not re.search(r"\w", text):
        raise kit.Sorry(WHAT_ELSE if img.get("data_base64") else WHAT)
    seed = random.randint(0, 2**31 - 1) if seed is None else seed
    kit.progress(0.01, "Reading what you asked for")
    if img.get("data_base64"):
        song, notes, x, did, anew = changed_song(text, img, seed, t0)
    else:
        kit.room_for(LEAST, WANTS, "ACE-Step")
        song, notes = new_song(text, seed, t0)
        x, did, anew = played(song, t0), [], True
    kit.progress(0.97, "Writing the MP3")
    kept = {k: song[k] for k in ("title", "tags", "lyrics", "bpm", "key", "beats", "language", "seed")}
    name = kit.plain_name(song["title"].replace(" ", "_") + ".", "song") + ".mp3"
    with open(os.path.join(out_dir, name), "wb") as f:
        f.write(sound.mp3(x, song["title"], dict(kept, v=1, seconds=round(sound.seconds(x), 2))))
    kit.progress(1.0, "Done")
    return {"files": [{"path": name}], "summary": reply(song, x, notes, did, kit.clock(time.time() - t0), name, anew)}


if __name__ == "__main__":
    kit.run(main)
