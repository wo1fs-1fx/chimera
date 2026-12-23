"""What words after a song ask to have changed in it, read without a model. Some of it is done to the sound as it is
(shorter, faster or slower, another key, louder, a fade); the rest needs the song made again: with its tune in another
style or with other words, or as a new take where the tune can't be kept. Standard library only.
"""
import re

import words as w

_N = r"(?P<n>\d+(?:[.,]\d+)?|%s)" % "|".join(sorted(w._NUM, key=len, reverse=True))
_PARTS = r"(?:intro|verses?|chorus(?:es)?|hook|bridge|outro|refrain|drop|solo|ending|beginning|start|end|middle|break(?:down)?|build-?up|part|section|bars?|lines?|half)"
PART = re.compile(r"\b(?:redo|re-?do|re-?record|re-?write|replace|fix|swap|delete|remove|cut out|take out|get rid of|skip|regenerate|change|repeat|double|loop|extend|lengthen|shorten|edit)\b(?:(?!\b(?:add|with|into|to)\b)[^.;!?]){0,40}?"
                  r"\b(?:the |its |that |this )?(?:(?:first|second|third|last|final|whole|1st|2nd|3rd)\s+)?" + _PARTS + r"\b(?! (?:to|of) (?:a |an )?fade)|\b(?:from|between)\s+\d{1,2}:\d{2}\b", re.I)
FADE = re.compile(r"\bfad(?:e|es|ed|ing)\b(?:[- ](?:it|the end|the song))?[- ]?(?P<way>in|out)?", re.I)
TRIM = re.compile(r"\b(?:trim|cut|crop|remove|drop|skip|chop|take)\b(?: off| out)?[^.;!?]{0,12}?\b(?P<which>first|last|final)\s+" + _N + r"\s*(?P<unit>seconds?|secs?|s|minutes?|mins?)\b", re.I)
MORE = re.compile(r"\b" + _N + r"[ -]*(?P<unit>seconds?|secs?|s|minutes?|mins?) (?P<way>longer|shorter|more|less)\b|\badd (?:another )?(?P<n2>\d+)\s*(?P<unit2>seconds?|secs?|s|minutes?|mins?)\b", re.I)
LONGER = re.compile(r"\b(?:longer|extend(?:ed)?|lengthen)\b", re.I)
SHORTER = re.compile(r"\b(?:shorter|shorten|cut it down|trim(?: it)?|cut it short)\b", re.I)
SPEED = re.compile(r"\b(?P<pc>\d{1,3}) ?(?:%|percent) (?P<way>faster|slower)\b|\b(?P<way2>speed|slow)(?: it| the song| this)? (?:up|down) (?:by )?(?P<pc2>\d{1,3}) ?(?:%|percent)|\b(?P<twice>twice as fast|double[- ]time)\b|\b(?P<times>\d(?:[.,]\d+)?|two|three|four) times (?:as fast|faster|the speed)\b|\b(?P<half>half (?:the )?speed|half as fast|half[- ]time)\b|\b(?P<up>faster|quicker|speed(?:ed)?(?: it| the song| this)? up|sped up|pick up the (?:pace|tempo)|more up-?tempo)\b|\b(?P<down>slower|slow(?:ed)?(?: it| the song| this)? down|slowed)\b", re.I)
PITCH = re.compile(r"\b(?:(?P<way>up|down)\s+(?:by )?" + _N + r"?\s*(?P<unit>semi-?tones?|half[- ]steps?|whole[- ]steps?|(?:whole )?tones?|octaves?)|" + _N.replace("?P<n>", "?P<n3>") + r"\s*(?P<unit3>semi-?tones?|half[- ]steps?|whole[- ]steps?|tones?|octaves?) (?P<way3>higher|lower|up|down)|"
                   r"(?:pitch|transpose)(?: it| the song| this)? (?P<way4>up|down)|(?P<way5>higher|lower) (?:pitch|key))\b", re.I)
LOUD = re.compile(r"^\W*(?:(?:can|could) you )?(?:please )?(?:make|turn) (?:it|the song|this|the volume) (?:a (?:bit|little) |much |way )?(?P<way>louder|quieter|softer|up|down)\b\W*(?:please)?\W*$", re.I)
LOOP = re.compile(r"\b(?:make|turn|have|let|can|could) (?:it|this|the song|that) (?:into )?(?:a )?(?:seamless(?:ly)? |perfect(?:ly)? |endless(?:ly)? )?loop(?:s|able|ing)?\b|\b(?:seamless|perfect|endless)(?:ly)? loop(?:s|ed|ing)?\b|^\W*loop (?:it|this|the song)\b", re.I)
AGAIN = re.compile(r"\b(?:again|another (?:one|version|take|try|go|attempt|song like (?:it|that))|(?:a |one )?different (?:one|version|take|melody|tune)|new (?:version|take|melody|tune)|try again|one more|re-?roll|regenerate(?: it)?|redo it|remake it)\b", re.I)
WORDS = re.compile(r"\b(?:(?:new|other|different|better|change the|rewrite the|replace the|swap the) (?:lyrics|words|text)|(?:lyrics|words) (?:to be |should be |that are )?about|sing(?:s|ing)? about|(?:make|have) (?:it|the (?:song|lyrics|words)) (?:be )?about|instead of (?:singing|the (?:words|lyrics)))\b", re.I)
_FILL = set("""a an the it its this that these those song songs music track tune version one and or but also then now just please pls can could would you u i me my we us make made making turn turned do does have has get give let want need like to be is of in on at for with as so too very more less much bit little
    lot way kind sort some any really maybe actually instead keep keeping same all whole thing yeah ok okay hey great nice cool love thanks thank could add put into from by up down again another take try sound sounds sounding should again. faster slower longer shorter louder quieter seconds second minutes minute semitones semitone
    tempo bpm key pitch speed percent""".split())


def _secs(n, unit):
    return w._num(n) * (60 if unit.lower().startswith("m") else 1)


def _some(text, much, usual, bit):
    """How far "a bit", "much" or neither goes."""
    if re.search(r"\b(?:a (?:little|bit|touch|tad)|slightly|somewhat)\b", text, re.I):
        return bit
    if re.search(r"\b(?:much|a lot|way|far|lots)\b", text, re.I):
        return much
    return usual


ROOTS = {"C": 0, "C#": 1, "Db": 1, "D": 2, "D#": 3, "Eb": 3, "E": 4, "F": 5, "F#": 6, "Gb": 6, "G": 7, "G#": 8, "Ab": 8, "A": 9, "A#": 10, "Bb": 10, "B": 11}
NAMED = ["C", "C#", "D", "Eb", "E", "F", "F#", "G", "Ab", "A", "Bb", "B"]


FAR = 4  # semitones a finished song is moved at most to reach a key: past that it sounds of something else


def moved(key, semitones):
    """A key so many semitones up."""
    if not key:
        return key
    root, quality = key.split()
    return NAMED[(ROOTS[root] + semitones) % 12] + " " + quality


def steps_to(was, to):
    """The shortest way from one key to another of the same kind, in semitones (None: major and minor)."""
    if not was or was.split()[1] != to.split()[1]:
        return None
    d = (ROOTS[to.split()[0]] - ROOTS[was.split()[0]]) % 12
    return d - 12 if d > 6 else d


def read(words, was):
    """What the words ask of a song. was: {"seconds", "bpm", "key", "sung" (None: nobody knows)}. What comes back holds
    only what's asked: part (one part of it alone), loop, trim [from, to], seconds, speed, semitones, key, gain (dB), fade {in, out},
    sung, again, lyrics (their own words), about (new words), style (True: something else about how it sounds)."""
    out, own = {}, ""
    own, words = w.own_lyrics(words)
    if own:
        out["lyrics"] = own
    left = words
    length = was["seconds"]

    def took(m):
        nonlocal left
        left = left.replace(m.group(0), " , ", 1)

    m = FADE.search(words)
    if m:
        out["fade"] = {"in": m.group("way") == "in", "out": m.group("way") != "in"}
        took(m)
        left = re.sub(r"\b(?:at|in|to|of) the (?:end|start|beginning)\b|\b(?:change|make) the (?:end|ending) (?:to|into)?\b", " ", left, flags=re.I)
    m = TRIM.search(left)
    if m:
        n = _secs(m.group("n"), m.group("unit"))
        out["trim"] = [n, length] if m.group("which").lower() == "first" else [0, length - n]
        took(m)
    if LOOP.search(left):
        return {"loop": True}
    if PART.search(left):
        return {"part": True}
    m = MORE.search(left)
    if m:
        n = _secs(m.group("n") or m.group("n2"), m.group("unit") or m.group("unit2"))
        out["seconds"] = length - n if (m.group("way") or "").lower() in ("shorter", "less") else length + n
        took(m)
    elif "trim" not in out:
        asked = w.length(left)
        half, twice = re.search(r"\bhalf (?:as long|the length)\b", left, re.I), re.search(r"\b(?:twice as long|double the length|two times (?:as long|longer))\b", left, re.I)
        if asked:
            out["seconds"] = asked
        elif half or twice:
            out["seconds"] = length * (0.5 if half else 2)
            took(half or twice)
        elif LONGER.search(left):
            out["seconds"] = length * _some(left, 2, 1.6, 1.3)
        elif SHORTER.search(left):
            out["seconds"] = length * _some(left, 0.4, 0.6, 0.8)
    for rx in (LONGER, SHORTER):
        left = rx.sub(" ", left)

    bpm = w.tempo(left)
    m = SPEED.search(left)
    if bpm and was.get("bpm"):
        out["speed"] = bpm / was["bpm"]
    elif m:
        if m.group("pc") or m.group("pc2"):
            up = (m.group("way") or m.group("way2")).lower() in ("faster", "speed")
            out["speed"] = 1 + (1 if up else -1) * float(m.group("pc") or m.group("pc2")) / 100
        elif m.group("times"):
            out["speed"] = w._num(m.group("times"))
        elif m.group("twice") or m.group("half"):
            out["speed"] = 2.0 if m.group("twice") else 0.5
        elif m.group("up"):
            out["speed"] = _some(left, 1.25, 1.12, 1.06)
        else:
            out["speed"] = _some(left, 0.8, 0.9, 0.95)
    if "speed" in out:
        left = re.sub(r"\b(?:at|to)?\s*\d{2,3}\s*bpm\b|\bbpm\b", " ", SPEED.sub(" ", left), flags=re.I)

    m = PITCH.search(left)
    to, quality = w.key(left)
    if m:
        way = (m.group("way") or m.group("way3") or m.group("way4") or m.group("way5")).lower()
        unit, n = (m.group("unit") or m.group("unit3") or "tone").lower(), m.group("n") or m.group("n3")
        n = w._num(n) if n else 1
        n *= 1 if unit.startswith("semi") or unit.startswith("half") else 12 if unit.startswith("oct") else 2
        out["semitones"] = int(round(n)) * (1 if way in ("up", "higher") else -1)
        took(m)
    elif to:
        n = steps_to(was.get("key"), to)
        if n is None or abs(n) > FAR:
            out["key"] = to
        else:
            out["semitones"] = n
        left = w._KEY.sub(" ", left)
    m = LOUD.search(left)
    if m:
        out["gain"] = 5 if m.group("way").lower() in ("louder", "up") else -6
        left = ""

    voice = w.sung(re.sub(r"\bsongs?\b|\bballads?\b", " ", left, flags=re.I))
    if voice is False and w._NONE.search(left):  # also when nobody sings in it already: job.py says so
        out["sung"] = False
        left = w._NONE.sub(" ", left)
    elif voice and not was.get("sung"):  # nobody sings in it, or it's from elsewhere and that isn't known
        out["sung"] = True
    if out.get("sung") is not False and not own and was.get("sung") is not False and WORDS.search(left):
        out["about"] = True
    if AGAIN.search(left):
        out["again"] = True
        left = AGAIN.sub(" ", left)

    rest = [x for x in re.findall(r"[\w'’&-]+", left.lower()) if x not in _FILL and not x.isdigit()]
    kinds, others = w.styles(left)
    done = [k for k in out if k not in ("again",)]
    if kinds or others or rest and not done or voice and "sung" not in out and "about" not in out and rest:
        if rest:
            out["style"] = True
    return out
