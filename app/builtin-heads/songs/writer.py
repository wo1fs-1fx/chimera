"""Has a model in Ollama write what a song needs: its style in ACE-Step's words, its lyrics, its title. Without one the
song is made from the request's own words, and nobody sings. Standard library only.

It asks the Ollama Chimera uses, on this computer (OLLAMA_HOST), never a cloud model, and leaves nothing of it in memory:
the song needs that.
"""
import json, os, re, time, urllib.error, urllib.parse, urllib.request

import words as w

_open = urllib.request.build_opener(urllib.request.ProxyHandler({})).open  # it's on this computer: never through a proxy
BIGGEST = 24.0     # GB: a bigger model takes longer to load than its better rhymes are worth
SMALLEST = 1.0
ROOM = 3.0         # GB a model wants free beside its own size

HEADS = ("Intro", "Verse", "Pre-Chorus", "Chorus", "Bridge", "Hook", "Rap", "Outro", "Instrumental", "Interlude", "Solo", "Break", "Build", "Drop", "Final Chorus", "Refrain")

ABOUT = """You prepare songs for ACE-Step, a music model that plays a style given as a list of words and sings lyrics. You get what a person asked for. Reply with JSON only.

Everything you write is new. Never use words, lines or a melody of a song that exists, and never write anybody's name as a style. When the person names an artist, a band, a singer, a song, an album or a film as what it should sound like, put that name into "named" and say in "tags", in general words, what such music is like: the genre, the instruments, the kind of voice, the era. A person the song is for or about is not one of those: their name may be sung."""

TAGS = """- "tags": the style, in English: 8 to 16 short phrases separated by commas. The genre first, then the mood, the instruments, %s, the era, how it's recorded. Nothing that contradicts something else. No tempo, no key, no names of people or songs."""
VOICE = "the voice (such as: warm female vocal, breathy)"
LYRICS = """- "lyrics": the words to sing, in %s: about %d lines altogether, for %s of music. Put each part under its name in square brackets on a line of its own: [Verse 1], [Chorus], [Verse 2], [Bridge], [Outro]. %s Lines of 6 to 10 syllables, about equally long within a part, with rhymes that don't sound forced and pictures of one's own rather than worn-out phrases. The chorus is short and comes back in the same words. Only words that are sung: no notes on the music, no chords."""
META = """- "title": the song's name, 1 to 5 words, in the language it's sung in.
- "bpm": beats per minute that suit it, 60 to 180%s.
- "key": the key that suits it, such as "C major" or "A minor"%s.
- "named": the artists, bands, singers, songs, albums or films the person named as what it should sound like. An empty list when there are none."""


class NoWriter(Exception):
    """Why there's nobody to write: for the reply."""


def url():
    h = (os.environ.get("OLLAMA_HOST") or "127.0.0.1:11434").strip()
    u = urllib.parse.urlsplit(h if "://" in h else "http://" + h)
    host = u.hostname or ""
    host = "127.0.0.1" if host in ("", "0.0.0.0", "::") else "[%s]" % host if ":" in host else host
    return "%s://%s:%d" % (u.scheme, host, u.port or 11434)


def _ask(path, body=None, timeout=15):
    req = urllib.request.Request(url() + path, None if body is None else json.dumps(body).encode(), {"Content-Type": "application/json"})
    with _open(req, timeout=timeout) as r:
        return json.loads(r.read().decode() or "{}")


def loaded():
    return {m.get("model") or m.get("name") for m in _ask("/api/ps").get("models") or []}


def pick(free):
    """The model that writes: one that's in memory already, else the biggest that fits in what's free (GB; None: not
    known). (name, whether it can think, whether it was loaded)."""
    try:
        have, up = _ask("/api/tags").get("models") or [], loaded()
    except (urllib.error.URLError, OSError, ValueError):
        raise NoWriter("Ollama isn't answering")
    fits, small = [], False
    for m in have:
        name, gb = m.get("model") or m.get("name") or "", (m.get("size") or 0) / 1e9
        if not name or m.get("remote_host") or m.get("remote_model") or re.search(r"[:-]cloud$", name):
            continue  # in somebody's cloud: what a person writes stays here
        if re.search(r"embed|rerank|bge-|minilm|ocr|guard|^hydra|whisper|z-image|flux|coder", name, re.I):
            continue
        if name not in up and (gb > BIGGEST or free is not None and gb + ROOM > free):
            small = True
            continue
        if gb >= SMALLEST or name in up:
            fits.append((name in up, gb, name))
    for up_now, _, name in sorted(fits, reverse=True):
        try:
            can = _ask("/api/show", {"model": name}).get("capabilities")
        except (urllib.error.URLError, OSError, ValueError):
            continue
        if can is None or "completion" in can:
            return name, "thinking" in (can or []), up_now
    raise NoWriter("no model in Ollama fits in the memory that's free" if small else "there's no model in Ollama to write them")


def _reply(model, system, user, schema, thinks, seed, was_up):
    body = {"model": model, "stream": False, "format": schema, "messages": [{"role": "system", "content": system}, {"role": "user", "content": user}],
            "options": {"temperature": 0.8, "seed": seed % 2**31, "num_ctx": 8192, "num_predict": 2600}}
    if not was_up:
        body["keep_alive"] = 0  # it goes right after
    for think in ([False, "low", None] if thinks else [None]):  # one can't stop thinking, another takes no such word
        b = dict(body, think=think) if think is not None else body
        try:
            said = _ask("/api/chat", b, timeout=420)["message"]["content"]
        except urllib.error.HTTPError as e:
            if e.code != 400 or think is None:
                raise
            continue
        try:
            return json.loads(said)
        except ValueError:
            return {}  # cut off, or no JSON at all: it's asked once more
    return {}


def _clock(s):
    s = int(round(s))
    return "%d:%02d" % (s // 60, s % 60) + (" minutes" if s >= 60 else " (seconds)")


def lines_for(seconds):
    """About how many sung lines fit, with room for a beginning and an end."""
    return max(4, min(44, int(round((seconds - 8) / 4.4))))


def ask(want, free, tell=lambda s: None):
    """What the model writes for a song. want: {"request", "seconds", "sung", "language" (a name or None), "bpm", "key",
    "lyrics" (the person's own: only the style is asked for), "seed", "before" (the song so far, for a change to it),
    "keep" ("words": they stay as they are)}. Returns {"model", "tags", "title", "bpm", "key", "language", "lyrics", "named"}."""
    model, thinks, was_up = pick(free)
    tell(model)
    write = want["sung"] and not want.get("lyrics")
    fields = [TAGS % (VOICE if want["sung"] else "no voice: it's instrumental")]
    props = {"title": {"type": "string"}, "tags": {"type": "string"}, "bpm": {"type": "integer"}, "key": {"type": "string"}, "named": {"type": "array", "items": {"type": "string"}}}
    if write:
        n = lines_for(want["seconds"])
        parts = "A short verse and a chorus." if n <= 9 else "Two verses and a chorus that comes twice." if n <= 20 else "Two or three verses, a chorus that comes back, a bridge and a short outro."
        fields.append(LYRICS % (want.get("language") or "the language the person writes in, unless they ask for another", n, _clock(want["seconds"]), parts))
        fields.append('- "language": the code of the language of the lyrics, one of: ' + " ".join(w.CODES) + ".")
        props.update(lyrics={"type": "string"}, language={"type": "string"})
    fields.append(META % (" (%d: that's asked for)" % want["bpm"] if want.get("bpm") else "", " (%s: that's asked for)" % want["key"] if want.get("key") else ""))
    system = ABOUT + "\n\nThe JSON has:\n" + "\n".join(fields)
    user = "The person asks: " + want["request"][:2500]
    if want.get("lyrics"):
        user += "\n\nThey wrote the words themselves (don't change them, and don't send them back):\n" + want["lyrics"][:2500]
    was = want.get("before")
    if was:
        user = ("There's a song already. Its style: %s.\nIts title: %s.\n%s\nNow the person asks for a change: %s\n\nWrite what the new version needs: keep everything the change doesn't touch."
                % (was["tags"], was.get("title") or "none", ("Its words:\n" + was["lyrics"][:3000] + "\n") if was.get("lyrics") and write else "", want["request"][:2500]))
    schema = {"type": "object", "properties": props, "required": list(props)}
    try:
        for again in range(2):
            r = _reply(model, system, user, schema, thinks, want["seed"] + again, was_up)
            out = checked(r, want, write)
            if out:
                out["model"] = model
                return out
        raise NoWriter(model + " wrote nothing that can be used")
    except NoWriter:
        raise
    except (urllib.error.URLError, OSError, ValueError, KeyError, TypeError) as e:
        raise NoWriter("%s didn't answer (%s)" % (model, type(e).__name__))
    finally:
        if not was_up:
            gone(model)


def gone(model):
    """Waits until Ollama has let go of it: its memory is the song's."""
    try:
        for i in range(40):
            if model not in loaded():
                return
            if i == 4:
                _ask("/api/generate", {"model": model, "keep_alive": 0})
            time.sleep(0.5)
    except (urllib.error.URLError, OSError, ValueError):
        pass


def _one_line(s, most):
    return re.sub(r"\s+", " ", str(s or "")).strip(" \"'“”.,*#`")[:most].strip()


def style_only(tags, taken):
    """A style as words alone: no names (what's asked for "in the style of" somebody included), no tempo or key."""
    tags = w.without(_one_line(tags, 700), taken)
    keep = []
    for t in tags.split(","):
        t = t.strip(" .;")
        if not t or re.search(r"\b\d+ ?bpm\b|\b[A-G][#b♯♭]? (major|minor)\b|esque\b|\b(?:in the )?style of\b|\binspired by\b|\breminiscent of\b|\bsimilar to\b|\btribute\b|\bcover of\b", t, re.I):
            continue
        if t.lower() not in [k.lower() for k in keep]:
            keep.append(t)
    return ", ".join(keep[:20])[:500]


def checked(r, want, write):
    """What came back, put right (None: it can't be used)."""
    if not isinstance(r, dict):
        return None
    said = [_one_line(n, 60) for n in r.get("named") or [] if isinstance(n, str)]
    asked = want["request"].lower()
    named = [n for n in said if len(n) > 1 and n.lower() in asked] + [n for n in want.get("names") or []]
    tags = style_only(r.get("tags"), named)
    if len(tags) < 4:
        return None
    if want["sung"]:
        tags = ", ".join(t for t in tags.split(", ") if not re.fullmatch(r"instrumental( track| music)?|no vocals?", t, re.I))
    else:
        tags = ", ".join([t for t in tags.split(", ") if not re.search(r"\b(vocals?|voices?|singer|singing|sung|rap|rapper|lyrics|choir)\b", t, re.I)] + ["instrumental"])
    out = {"tags": tags, "named": named, "title": _title(r.get("title"), named), "bpm": None, "key": None, "language": None, "lyrics": ""}
    try:
        out["bpm"] = max(50, min(200, int(r.get("bpm"))))
    except (TypeError, ValueError):
        pass
    k = re.match(r"\s*([A-Ga-g])\s*([#♯b♭]?)\s*[- ]?\s*(maj|min|m\b)?", str(r.get("key") or ""))
    if k:
        key = k.group(1).upper() + k.group(2).replace("♯", "#").replace("♭", "b") + (" minor" if (k.group(3) or "").lower() in ("min", "m") else " major")
        out["key"] = key if key in w.KEYS else None
    if write:
        text = _words_alone(str(r.get("lyrics") or ""), named, want["seconds"])
        if len(w.sung_lines(text)) < 3:
            return None
        out["lyrics"] = text
        code = str(r.get("language") or "").strip().lower()
        out["language"] = code if code in w.CODES else w.LANGUAGES.get(code) or w.spoken(text)
    return out


def _title(t, named):
    t = _one_line(t, 60)
    return "" if any(n.lower() in t.lower() for n in named) else t


def _words_alone(text, named, seconds):
    """Lyrics without what isn't sung: remarks, a named artist's or song's name; and no more of them than fit."""
    text = re.sub(r"```\w*", "", text.replace("\\n", "\n"))
    out = []
    for line in text.splitlines():
        line = line.strip()
        if any(re.search(r"\b%s\b" % re.escape(n), line, re.I) for n in named if len(n) > 2):
            continue
        if re.match(r"^\((?:instrumental|guitar|music|spoken|repeat|fade|x\d|beat|solo|drum)[^)]*\)$", line, re.I):
            continue
        out.append(line)
    text, _ = w.laid_out("\n".join(out))
    most = max(5, int(seconds / 2.3))
    parts, n = [], 0
    for part in text.split("\n\n"):
        k = len(w.sung_lines(part))
        if n + k > most:
            break
        parts.append(part)
        n += k
    return "\n\n".join(parts) or text
