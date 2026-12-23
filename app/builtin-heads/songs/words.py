"""What a request for a song asks for, read from its words without a model: how long, sung or not, its style, tempo, key,
language, the person's own lyrics, and the names of artists and songs in it, which are never used. Standard library only.
"""
import re

LEAST, MOST, USUAL = 10, 300, 90  # seconds of a song

# ---------- styles ----------

# Kinds of music: their usual tempo, whether they're mostly in a minor key, and what they're made of, which ACE-Step reads
# better than the bare name. A longer name is looked for before a shorter one in it.
KINDS = {
    "lofi hip hop": (78, 1, "mellow electric piano, dusty drums, vinyl crackle, warm bass"), "lofi": (78, 1, "mellow electric piano, dusty drums, vinyl crackle, warm bass"),
    "boom bap": (90, 1, "sampled drums, deep bass, jazzy samples"), "trap": (140, 1, "808 bass, rattling hi-hats, dark synths"), "drill": (142, 1, "sliding 808 bass, sharp hi-hats"),
    "hip hop": (92, 1, "punchy drums, deep bass"), "rap": (92, 1, "punchy drums, deep bass"), "neo soul": (84, 1, "electric piano, live drums, round bass"),
    "r&b": (84, 1, "smooth electric piano, deep bass, soft drums"), "soul": (88, 0, "hammond organ, live drums, brass, warm bass"), "motown": (112, 0, "tambourine, brass, live drums, walking bass"),
    "funk": (106, 1, "slap bass, wah guitar, tight drums, brass stabs"), "disco": (118, 1, "four on the floor drums, string stabs, octave bass, rhythm guitar"),
    "deep house": (122, 1, "warm chords, round bass, four on the floor drums"), "tech house": (126, 1, "rolling bass, crisp percussion"), "house": (124, 1, "four on the floor drums, piano chords, round bass"),
    "techno": (132, 1, "driving kick drum, hypnotic synths"), "trance": (138, 1, "soaring synth lead, arpeggios, big build-up"), "dubstep": (140, 1, "wobble bass, half-time drums, heavy drop"),
    "drum and bass": (174, 1, "fast breakbeats, deep sub bass"), "jungle": (166, 1, "chopped breakbeats, deep sub bass"), "breakbeat": (132, 1, "broken drums, synth bass"),
    "hardstyle": (150, 1, "distorted kick drum, euphoric lead"), "edm": (128, 1, "big synth lead, build-up and drop"), "electro": (126, 1, "synth bass, drum machine"), "electronic": (120, 1, "synths, drum machine"),
    "synthwave": (100, 1, "analog synths, gated drums, arpeggiated bass"), "vaporwave": (78, 1, "slowed samples, hazy synths"), "chillwave": (92, 1, "hazy synths, soft drums"),
    "dark ambient": (60, 1, "low drones, distant textures"), "ambient": (66, 0, "slow evolving pads, soft textures"), "downtempo": (88, 1, "soft beats, warm pads"), "trip hop": (82, 1, "slow breakbeat, smoky samples, deep bass"),
    "industrial": (118, 1, "distorted machines, pounding drums"), "chiptune": (140, 0, "8-bit square waves, arpeggios, noise drums"), "8 bit": (140, 0, "8-bit square waves, arpeggios, noise drums"),
    "dance pop": (122, 0, "bright synths, punchy drums"), "indie pop": (114, 0, "jangly guitars, light drums, synths"), "synth pop": (116, 0, "analog synths, drum machine"), "k-pop": (120, 0, "polished synths, punchy drums, layered vocals"),
    "j-pop": (130, 0, "bright synths, electric guitar, driving drums"), "city pop": (106, 0, "electric piano, slap bass, smooth guitar, brass"), "dream pop": (96, 0, "shimmering guitars, hazy reverb"), "pop": (112, 0, "bright synths, punchy drums, catchy hook"),
    "indie rock": (122, 0, "jangly electric guitars, live drums, bass"), "hard rock": (126, 1, "distorted guitars, big drums"), "classic rock": (118, 0, "crunchy electric guitars, live drums, organ"), "pop punk": (164, 0, "fast power chords, driving drums"),
    "punk": (172, 0, "fast power chords, raw drums"), "grunge": (112, 1, "fuzzy guitars, loud quiet dynamics"), "shoegaze": (98, 0, "walls of guitar, washed-out reverb"), "post rock": (96, 1, "clean guitars, slow build, big crescendo"),
    "rock and roll": (160, 0, "twangy guitar, walking bass, piano"), "rockabilly": (168, 0, "slapback guitar, upright bass"), "surf rock": (150, 1, "reverb guitar, fast drums"), "rock": (122, 0, "electric guitars, live drums, bass"),
    "death metal": (180, 1, "blast beats, growling guitars"), "black metal": (176, 1, "tremolo guitars, blast beats"), "doom metal": (66, 1, "slow crushing guitars"), "metal": (142, 1, "heavy distorted guitars, double kick drums"),
    "bluegrass": (132, 0, "banjo, fiddle, mandolin, upright bass"), "country": (104, 0, "acoustic guitar, pedal steel, fiddle, light drums"), "americana": (94, 0, "acoustic guitar, slide guitar, brushed drums"),
    "folk": (98, 0, "fingerpicked acoustic guitar, soft percussion"), "celtic": (112, 0, "fiddle, tin whistle, bodhran, harp"), "irish": (112, 0, "fiddle, tin whistle, bodhran"), "jig": (116, 0, "fiddle, tin whistle, bodhran"),
    "sea shanty": (96, 0, "accordion, foot stomps, group vocals"), "singer songwriter": (92, 0, "acoustic guitar, soft piano"), "acoustic": (94, 0, "acoustic guitar, natural room sound"), "western": (100, 1, "twangy baritone guitar, whistling, strings"),
    "smooth jazz": (92, 0, "saxophone, electric piano, soft drums"), "bebop": (200, 0, "fast saxophone, walking bass, ride cymbal"), "big band": (140, 0, "brass section, swinging drums, walking bass"), "swing": (144, 0, "brass section, swinging drums, walking bass"),
    "jazz": (112, 0, "saxophone, piano, upright bass, brushed drums"), "blues": (78, 1, "bluesy electric guitar, organ, shuffle drums"), "gospel": (90, 0, "choir, hammond organ, hand claps"), "bossa nova": (126, 0, "nylon guitar, soft percussion, light piano"),
    "samba": (102, 0, "surdo, tamborim, cuica, nylon guitar"), "salsa": (96, 1, "congas, timbales, piano montuno, brass"), "reggaeton": (94, 1, "dembow rhythm, deep bass"), "bachata": (126, 1, "requinto guitar, bongos, guira"),
    "cumbia": (94, 1, "accordion, guiro, congas"), "tango": (120, 1, "bandoneon, violin, piano, double bass"), "mariachi": (116, 0, "trumpets, violins, guitarron"), "flamenco": (118, 1, "spanish guitar, palmas, cajon"), "latin": (100, 1, "congas, nylon guitar, brass"),
    "reggae": (76, 0, "offbeat guitar, deep bass, organ bubble"), "dub": (72, 1, "deep bass, echoing drums"), "dancehall": (98, 1, "digital riddim, deep bass"), "ska": (152, 0, "offbeat guitar, brass section, walking bass"),
    "afrobeats": (104, 1, "log drums, syncopated percussion, smooth synths"), "afrobeat": (110, 1, "polyrhythmic drums, brass, rhythm guitar"), "amapiano": (112, 1, "log drum bass, shakers, soft piano"), "bollywood": (108, 1, "tabla, strings, sitar"), "bhangra": (100, 1, "dhol, tumbi"),
    "synth orchestral": (96, 1, "orchestra, synths"), "orchestral": (92, 1, "full orchestra, strings, brass, timpani"), "classical": (92, 0, "string quartet, piano"), "symphonic": (92, 1, "full orchestra"), "baroque": (96, 0, "harpsichord, strings"),
    "cinematic": (88, 1, "sweeping strings, deep percussion, slow build"), "trailer": (92, 1, "epic percussion, brass hits, rising strings"), "video game": (128, 0, "catchy synth melody, driving drums"), "horror": (62, 1, "dissonant strings, low drones, music box"),
    "medieval": (100, 1, "lute, recorder, hand drum"), "fantasy": (92, 1, "harp, flute, strings, choir"), "piano ballad": (68, 0, "expressive piano, soft strings"), "power ballad": (74, 0, "piano, soaring electric guitar, big drums"), "ballad": (70, 0, "piano, soft strings, slow drums"),
    "lullaby": (66, 0, "music box, soft harp, gentle"), "waltz": (118, 0, "strings, accordion, three-four sway"), "march": (112, 0, "snare drum, brass band"), "polka": (120, 0, "accordion, tuba, clarinet"), "christmas": (112, 0, "sleigh bells, warm strings, choir"),
    "anthem": (116, 0, "big drums, soaring chorus"), "a cappella": (92, 0, "voices only, layered harmonies"), "elevator music": (100, 0, "light bossa nova, flute, soft piano"), "meditation": (60, 0, "singing bowls, soft pads"),
}
# The same, written otherwise.
SAME = {"lo-fi": "lofi", "lo fi": "lofi", "hiphop": "hip hop", "hip-hop": "hip hop", "neo-soul": "neo soul", "rnb": "r&b", "rhythm and blues": "r&b", "dnb": "drum and bass", "d&b": "drum and bass", "drum & bass": "drum and bass",
        "drum n bass": "drum and bass", "synth-pop": "synth pop", "synthpop": "synth pop", "electropop": "synth pop", "retrowave": "synthwave", "outrun": "synthwave", "kpop": "k-pop", "jpop": "j-pop", "8-bit": "8 bit", "8bit": "8 bit", "chip tune": "chiptune",
        "trip-hop": "trip hop", "triphop": "trip hop", "post-rock": "post rock", "pop-punk": "pop punk", "rock'n'roll": "rock and roll", "rock n roll": "rock and roll", "rock 'n' roll": "rock and roll", "rock & roll": "rock and roll", "sea shanties": "sea shanty", "shanty": "sea shanty",
        "singer-songwriter": "singer songwriter", "acapella": "a cappella", "a capella": "a cappella", "chillout": "downtempo", "chill out": "downtempo", "orchestra": "orchestral", "symphony": "symphonic", "film score": "cinematic", "movie score": "cinematic",
        "soundtrack": "cinematic", "film music": "cinematic", "game music": "video game", "videogame": "video game", "xmas": "christmas", "electronica": "electronic", "indie": "indie rock", "spaghetti western": "western", "heavy metal": "metal", "metalcore": "metal", "thrash": "metal",
        "dance music": "edm", "club": "house", "bossa": "bossa nova", "afro beats": "afrobeats", "spooky": "horror", "scary": "horror", "halloween": "horror", "battle": "trailer"}
SOUNDS = ("electric piano|grand piano|piano|rhodes|hammond organ|church organ|organ|harpsichord|acoustic guitar|electric guitar|slide guitar|nylon guitar|spanish guitar|classical guitar|guitar solo|guitars?|slap bass|upright bass|double bass|synth bass|808s?|sub bass|bass(?:line)?|"
          "drum machine|drum solo|breakbeats?|drums?|percussion|congas|bongos|tabla|djembe|timpani|taiko|cajon|tambourine|shakers?|hand ?claps|claps|finger snaps|strings|violins?|fiddle|viola|cello|harp|flute|tin whistle|pan flute|recorder|clarinet|oboe|bassoon|"
          "saxophone|sax|trumpets?|trombone|french horn|horns?|brass|tuba|synth lead|synth pads?|synths?|synthesizers?|pads|arpeggios?|vocoder|choir|ukulele|banjo|mandolin|lute|accordion|harmonica|sitar|koto|shamisen|erhu|bagpipes|sleigh bells|church bells|bells|glockenspiel|"
          "marimba|vibraphone|xylophone|kalimba|steel drums|theremin|music box|whistling|vinyl crackle|rain sounds|distortion|reverb|echo")
MOODS = ("happy|sad|upbeat|cheerful|joyful|melancholic|melancholy|dark|moody|bright|dreamy|nostalgic|romantic|aggressive|angry|calm|calming|relaxing|relaxed|chill|peaceful|energetic|high-energy|epic|uplifting|hopeful|inspiring|motivational|mysterious|eerie|creepy|tense|suspenseful|playful|"
         "funny|silly|quirky|groovy|funky|haunting|triumphant|heroic|gentle|soft|warm|cold|intense|driving|anthemic|catchy|powerful|emotional|bittersweet|ethereal|hypnotic|heavy|heavier|gritty|raw|lush|minimal|minimalist|atmospheric|sentimental|festive|jazzy|bluesy|soulful|majestic|"
         "smooth|laid-back|sleepy|sadder|happier|darker|brighter|calmer|softer|harder|angrier|moodier|warmer|colder|funkier|groovier|jazzier|gentler|dreamier|creepier|scarier|catchier|smoother|simpler|cleaner|dirtier|grittier|bouncier|punchier|livelier|lively|weirder|sweeter|spacey|psychedelic|trippy|tropical|summery|sunny|wintry|cozy|cosy|sweet|sombre|somber|lonely|dramatic|danceable|bouncy|punchy|simple|slow|fast|uptempo|mid-tempo|vintage|retro|modern|futuristic|old school|old-school|polished|distorted|acoustic")
_MORE = {"sadder": "sad", "happier": "happy", "darker": "dark", "brighter": "bright", "calmer": "calm", "softer": "soft", "harder": "hard-hitting", "heavier": "heavy", "angrier": "angry", "moodier": "moody", "warmer": "warm", "colder": "cold",
         "funkier": "funky", "groovier": "groovy", "jazzier": "jazzy", "gentler": "gentle", "dreamier": "dreamy", "creepier": "creepy", "scarier": "eerie", "catchier": "catchy", "smoother": "smooth", "simpler": "simple", "cleaner": "clean production",
         "dirtier": "gritty", "grittier": "gritty", "bouncier": "bouncy", "punchier": "punchy", "livelier": "lively", "weirder": "strange", "sweeter": "sweet", "cosy": "cozy", "somber": "sombre"}
ERAS = r"(?:19)?[2-9]0s|2000s|twenties|thirties|forties|fifties|sixties|seventies|eighties|nineties"

_kinds = sorted(list(KINDS) + list(SAME), key=len, reverse=True)
_STYLE = re.compile(r"(?<![\w-])(?:(?P<kind>%s)|(?P<era>%s)|(?P<sound>%s)|(?P<mood>%s))(?![\w])"
                    % ("|".join(re.escape(k).replace(r"\ ", r"[ -]") for k in _kinds), ERAS, SOUNDS, MOODS), re.I)
# A word that's a style on its own, and something else beside these.
_NOT = re.compile(r"\b(?:rock (?:climb\w*|band|star|garden|bottom)|heavy (?:rain|snow|traffic|metal\b(?! music))|country (?:road|roads|house|side)|soul ?mates?|slow down|fast food|cold (?:beer|coffee|war)|warm (?:coat|bread)|house (?:party|warming|plant\w*)|club sandwich|pop ?corn|swing set|horn of|sweet tooth|bright side)\b", re.I)


def styles(words):
    """The style words in a request, as ACE-Step knows them, in the order they're said: (kinds, others)."""
    kinds, others = [], []
    for said, name in _named(words):  # the punk of Daft Punk is no style
        if len(name.split()) < 2 or name.lower() == said.lower():
            words = words.replace(said, " ")
    hidden = [m.span() for m in _NOT.finditer(words)]
    for m in _STYLE.finditer(words):
        if any(a <= m.start() < b for a, b in hidden):
            continue
        w = re.sub(r"\s+", " ", m.group(0).lower())
        if m.group("kind"):
            w = w if w in KINDS or w in SAME else w.replace("-", " ")
            w = SAME.get(w, w)
            if w in KINDS and w not in kinds:
                kinds.append(w)
        elif w not in ("slow", "fast"):
            w = _MORE.get(w, w)
            if w not in others:
                others.append(w)
    return kinds, others


def tags(kinds, others, sung, voice=""):
    """A song's style in words for ACE-Step, from the style words of a request alone."""
    out = list(kinds[:2])
    for k in kinds[:2]:
        out += [w for w in KINDS[k][2].split(", ") if w not in out]
    out += [w for w in others if w not in out]
    if not kinds:
        out = (["pop", "bright synths", "punchy drums"] if sung else ["cinematic", "warm piano", "soft strings", "light percussion"]) + out
    return ", ".join(out[:14] + ([voice or "clear lead vocal"] if sung else ["instrumental"]))


# ---------- numbers ----------

_NUM = {"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10, "fifteen": 15, "twenty": 20, "thirty": 30, "forty": 40, "forty-five": 45, "sixty": 60, "ninety": 90, "half a": 0.5, "half": 0.5, "a couple of": 2, "a few": 3}
_N = r"(?P<n>\d+(?:[.,]\d+)?|%s)" % "|".join(sorted(_NUM, key=len, reverse=True))


def _num(s):
    s = s.lower()
    return _NUM[s] if s in _NUM else float(s.replace(",", "."))


def length(words):
    """How long the song should be, in seconds (None: they don't say). "90s rock" is a decade, "90 s" and "a 30s jingle"
    are seconds."""
    w = words.lower()
    m = re.search(r"\b" + _N + r"[ -]*(?:minutes?|mins?)\b(?P<half> and a half)?(?:[ ,]*(?:and )?(?P<s>\d+|%s)[ -]*(?:seconds?|secs?|s)\b)?" % "|".join(sorted(_NUM, key=len, reverse=True)), w)
    if m:
        return 60 * _num(m.group("n")) + (30 if m.group("half") else 0) + (_num(m.group("s")) if m.group("s") else 0)
    m = re.search(r"\b" + _N + r"[ -]*(?:seconds?|secs?)\b", w) or re.search(r"\b(?P<n>\d{1,3}) s\b", w)
    if m:
        return _num(m.group("n"))
    m = re.search(r"\b" + _N + r"[ -]*hours?\b", w)
    if m:
        return 3600 * _num(m.group("n"))
    m = re.search(r"(?<![\d:/])(?P<m>\d{1,2}):(?P<s>[0-5]\d)(?![\d:])", w)
    if m:
        return 60 * int(m.group("m")) + int(m.group("s"))
    m = re.search(r"(?<!the )(?<!\d)\b(?P<n>\d{2,3})s (?:long|clip|jingle|track|version|loop|intro|cut|spot|ad|piece)\b", w)
    return float(m.group("n")) if m else None


def usual_length(words, sung, lines=0):
    """How long a song is when they don't say: about a minute and a half, less for a jingle, and for words of the
    person's own as long as they take to sing."""
    w = words.lower()
    if lines:
        return min(MOST, max(30, 5 * round((14 + 4.2 * lines) / 5)))
    if re.search(r"\b(jingle|ringtone|intro music|stinger)\b", w):
        return 30
    if re.search(r"\bshort\b", w):
        return 45
    if re.search(r"\b(full[- ]length|full song|long)\b", w):
        return 180
    return USUAL


def tempo(words):
    """The beats per minute they ask for (None: they don't)."""
    m = re.search(r"\b(\d{2,3})\s*-?\s*bpm\b|\bbpm\s*(?:of|to|is|=|:|at)?\s*(\d{2,3})\b|\btempo (?:of|to|at|:)?\s*(\d{2,3})\b", words, re.I)
    return max(30, min(300, int(m.group(1) or m.group(2) or m.group(3)))) if m else None


def pace(words, bpm):
    """A kind's usual tempo, slower or faster when the words say so."""
    w = words.lower()
    if re.search(r"\b(very slow|really slow)\b", w):
        bpm *= 0.75
    elif re.search(r"\bslow(er|ly)?\b", w):
        bpm = min(bpm * 0.88, max(60, bpm - 8))
    elif re.search(r"\b(fast(er)?|up-?tempo|high[- ]energy|energetic|driving)\b", w):
        bpm *= 1.12
    return int(max(50, min(200, round(bpm))))


KEYS = [r + " " + q for q in ("major", "minor") for r in ("C", "C#", "Db", "D", "D#", "Eb", "E", "F", "F#", "Gb", "G", "G#", "Ab", "A", "A#", "Bb", "B")]
_KEY = re.compile(r"(?:\bin|\bkey|\bkey of|\bkey is|\bkey:|\bto|\binto|\bas)\s+(?:the key of\s+)?([A-Ga-g])\s*[- ]?(#|♯|sharp|b|♭|flat)?\s*[- ]?(major|minor|maj|min)\b(?! (?:key|change|detail|tweak|edit|problem))", re.I)


def key(words):
    """The key they ask for, as ComfyUI's list has it (None: they don't), and "major" or "minor" when they only say that."""
    m = _KEY.search(words)
    if not m:
        m = re.search(r"\b(?:in|into|to) an? (major|minor) key\b", words, re.I)
        return None, m.group(1).lower() if m else None
    sign = {"#": "#", "♯": "#", "sharp": "#", "b": "b", "♭": "b", "flat": "b"}.get((m.group(2) or "").lower(), "")
    quality = "minor" if m.group(3).lower().startswith("min") else "major"
    root = m.group(1).upper() + sign
    root = {"E#": "F", "B#": "C", "Cb": "B", "Fb": "E"}.get(root, root)
    return root + " " + quality, quality


def beats(words):
    """The beats in a bar, as ACE-Step names them: 4 unless the words say otherwise."""
    w = words.lower()
    if re.search(r"\b3/4\b|\bwaltz", w):
        return "3"
    if re.search(r"\b6/8\b|\bjigs?\b", w):
        return "6"
    if re.search(r"\b2/4\b|\bpolkas?\b|\bmarch(ing)? (music|band|tune|song)\b", w):
        return "2"
    return "4"


# ---------- its voice ----------

_NONE = re.compile(r"\b(?:instrumentals?|wordless|karaoke|backing track|(?:no|without(?: any)?|zero|minus the|remove the|take out the|drop the|lose the|cut the) (?:vocals?|singing|singers?|voices?|words|lyrics|rap)|(?:not|isn't|un)[ -]?sung|just (?:the )?music|music only|only music)\b", re.I)
_SUNG = re.compile(r"\b(?:sing|sings|sung|singing|singers?|vocals?|vocalist|voices?|lyrics?|lyrical|rap|raps|rapped|rapping|rappers?|verses?|duet|choir|chorus|serenade|with words|happy birthday|birthday song|love song|lullaby|sea shanty|shanty|anthem|jingle|carol|hymn|a cappella|acapella)\b", re.I)
_PLAYED = re.compile(r"\b(?:music|beats?|soundtracks?|score|theme|loops?|background|ambient|track|tune|melody|riff|intro|ringtone|bgm|instrumental)\b", re.I)


def sung(words):
    """Whether it should be sung: True, False, or None when the words don't settle it (a "song" is, "music" isn't)."""
    if _NONE.search(words):
        return False
    if _SUNG.search(words):
        return True
    if re.search(r"\bsongs?\b|\bballads?\b", words, re.I):
        return True
    if _PLAYED.search(words):
        return False
    return None


def voice(words):
    """The kind of voice they ask for, in general words ("" when they don't)."""
    w = words.lower()
    if re.search(r"\bduet\b|\b(male and female|man and (a )?woman|woman and (a )?man)\b", w):
        who = "male and female duet"
    elif re.search(r"\bchildren'?s choir\b", w):
        who = "children's choir"
    elif re.search(r"\bchoir\b", w):
        who = "choir"
    elif re.search(r"\b(female|woman|woman's|women|girl|girl's|lady|soprano|alto|she)\b", w):
        who = "female"
    elif re.search(r"\b(male|man|man's|men|guy|guy's|baritone|tenor|he)\b", w):
        who = "male"
    else:
        who = ""
    how = [h for h in ("deep", "raspy", "breathy", "soft", "powerful", "whispered", "smooth", "gravelly", "high", "auto-tuned", "falsetto", "soulful") if re.search(r"\b" + h + r"\b[\w ]{0,20}\b(voice|vocals?|singer|singing)\b", w)]
    raps = "rap" if re.search(r"\brap(s|ped|ping|pers?)?\b", w) else ""
    if not who and not how and not raps:
        return ""
    if who in ("choir", "children's choir", "male and female duet"):
        return ", ".join([who] + how)
    return " ".join(how + ([who] if who else []) + [raps or "vocal"])


# ---------- languages ----------

LANGUAGES = {"arabic": "ar", "azerbaijani": "az", "bulgarian": "bg", "bengali": "bn", "catalan": "ca", "czech": "cs", "danish": "da", "german": "de", "greek": "el", "english": "en", "spanish": "es", "persian": "fa", "farsi": "fa", "finnish": "fi", "french": "fr", "hebrew": "he",
             "hindi": "hi", "croatian": "hr", "haitian creole": "ht", "hungarian": "hu", "indonesian": "id", "icelandic": "is", "italian": "it", "japanese": "ja", "korean": "ko", "latin": "la", "lithuanian": "lt", "malay": "ms", "nepali": "ne", "dutch": "nl", "norwegian": "no", "punjabi": "pa",
             "polish": "pl", "portuguese": "pt", "brazilian": "pt", "romanian": "ro", "russian": "ru", "sanskrit": "sa", "slovak": "sk", "serbian": "sr", "swedish": "sv", "swahili": "sw", "tamil": "ta", "telugu": "te", "thai": "th", "tagalog": "tl", "filipino": "tl", "turkish": "tr", "ukrainian": "uk", "urdu": "ur",
             "vietnamese": "vi", "cantonese": "yue", "chinese": "zh", "mandarin": "zh"}
CODES = sorted(set(LANGUAGES.values()))
_LANG = re.compile(r"\b(?:in|into|with|sung in|sing in|sings in) (%s)\b|\b(%s)[- ](?:language |speaking )?(?:song|lyrics|words|vocals?|ballad|love song|lullaby|singer|singing|rap|pop song|rock song|version)\b"
                   % (("|".join(LANGUAGES),) * 2), re.I)
_SCRIPTS = [("ja", "\u3040-\u30ff"), ("ko", "\uac00-\ud7af"), ("zh", "\u4e00-\u9fff"), ("ru", "\u0400-\u04ff"), ("ar", "\u0600-\u06ff"), ("he", "\u0590-\u05ff"), ("el", "\u0370-\u03ff"), ("hi", "\u0900-\u097f"), ("bn", "\u0980-\u09ff"),
            ("ta", "\u0b80-\u0bff"), ("te", "\u0c00-\u0c7f"), ("th", "\u0e00-\u0e7f")]
_COMMON = {"es": "que el la los las una por con mi tu en es del y como para pero", "fr": "que le la les des une dans avec je tu est et pour mon ma sur pas", "de": "der die das und ich du ist nicht ein eine mit mein wir auf den", "it": "che il la gli una per con mi ti non sono di nel e mia",
           "pt": "que o os as uma por com meu minha em não do da eu você", "nl": "de het een en ik je niet van dat mijn wij op", "en": "the and you i my of to in we me is it your on a"}


def language(words):
    """The language they ask it to be sung in (None: they don't say)."""
    m = _LANG.search(words)
    if not m:
        return None
    name = (m.group(1) or m.group(2)).lower()
    if name == "latin" and not re.search(r"\b(sung|sing|sings|lyrics|words) in latin\b|\bin latin\b(?! style)", words, re.I):
        return None  # Latin music, not Latin
    return LANGUAGES[name]


def spoken(text):
    """The language of somebody's own lyrics, by their letters and their small words."""
    for code, letters in _SCRIPTS:
        if len(re.findall("[%s]" % letters, text)) >= 4:
            return code
    found = re.findall(r"[^\W\d_]+", text.lower())
    if not found:
        return "en"
    score = {c: sum(w in set(ws.split()) for w in found) for c, ws in _COMMON.items()}
    best = max(score, key=score.get)
    return best if score[best] > score["en"] else "en"


# ---------- the person's own words ----------

_PART = r"(?:intro|verse|pre-?chorus|chorus|hook|bridge|outro|refrain|rap|drop|break(?:down)?|build(?:-?up)?|interlude|instrumental(?: break)?|solo|guitar solo|final chorus|post-?chorus|ending)"
_MARK = re.compile(r"^\s*(?:\[\s*([^\]\n]{1,60})\s*\]|\(?\s*(%s(?:\s*\d+)?)\s*\)?\s*[:.\-–]?)\s*$" % _PART, re.I)
_THEIRS = re.compile(r"(?:\b(?:(?:with|using|use|sing|sings|to|and|has|have) )?(?:these|this|the following|my(?: own)?|the|here are (?:the|my)|here'?s (?:the|my))? ?(?:lyrics|words|text|lines)(?: (?:are|is|here|below|for it))?|\bsing (?:this|the following|these lines)|\blyrics)\s*(?::|\n)\s*", re.I)


def _is_mark(line):
    return bool(_MARK.match(line))


def own_lyrics(words):
    """The person's own words for the song, and the request without them ("" when they gave none)."""
    m = _THEIRS.search(words)
    if m and len(re.findall(r"\w+", words[m.end():])) >= 4:
        return words[m.end():].strip().strip("\"“”"), words[:m.start()].strip(" ,.;:-")
    lines = words.splitlines()
    for i, line in enumerate(lines):
        if re.match(r"^\s*\[[^\]]{2,60}\]\s*$", line) or re.match(r"^\s*(?:verse|chorus)(?:\s*\d+)?\s*:\s*$", line, re.I):
            if len([x for x in lines[i + 1:] if x.strip()]) >= 2:
                return "\n".join(lines[i:]).strip(), "\n".join(lines[:i]).strip(" ,.;:-\n")
    rest = [x for x in lines[1:] if x.strip()]
    if len(rest) >= 4 and sum(len(x) for x in rest) / len(rest) < 90 and not any(re.match(r"\s*[-*•]\s", x) for x in rest):
        return "\n".join(lines[1:]).strip(), lines[0].strip(" ,.;:-")
    m = re.search(r"\b(?:sing|sings|singing|saying|that says|lyrics|words)\b[^\"“\n]{0,20}[\"“]([^\"”]{25,})[\"”]", words, re.I)
    if m:
        return m.group(1).strip(), (words[:m.start(1) - 1] + words[m.end(1) + 1:]).strip()
    return "", words


def laid_out(text, most=4000):
    """Lyrics as ACE-Step reads them: parts under [Verse 1], [Chorus] and the like, a blank line between them. Their words
    stay as they were given. cut says whether the end didn't fit."""
    text = text.replace("\r", "").replace("’", "'").replace("‘", "'")
    parts, part = [], [None, []]
    for line in text.splitlines():
        line = re.sub(r"^\s*(?:[>*•-]\s+)?|[*_`]{1,3}", "", line).strip()
        m = _MARK.match(line)
        if m:
            if part[1] or part[0]:
                parts.append(part)
            part = [(m.group(1) or m.group(2)).strip().title() if not m.group(1) else m.group(1).strip(), []]
        elif line:
            part[1].append(line)
        elif part[1]:
            parts.append(part)
            part = [None, []]
    if part[1] or part[0]:
        parts.append(part)
    marked = any(p[0] for p in parts)
    if not marked:  # one long part is cut into fours; one that comes back is the chorus
        parts = [[None, p[1][i:i + 4]] for p in parts for i in range(0, len(p[1]), 4)]
    seen, n, out = [" ".join(p[1]).lower() for p in parts], 0, []
    for i, (name, lines) in enumerate(parts):
        if name is None and not marked:
            if lines and seen.count(seen[i]) > 1:
                name = "Chorus"
            else:
                n += 1
                name = "Verse %d" % n
        out.append(("[%s]\n" % name if name else "") + "\n".join(lines))
    whole, cut = "\n\n".join(x.strip() for x in out if x.strip()), False
    while len(whole) > most and "\n" in whole:
        whole, cut = whole[:whole.rstrip().rfind("\n")].rstrip(), True
    return whole[:most], cut


def sung_lines(lyrics):
    return [x for x in lyrics.splitlines() if x.strip() and not re.match(r"^\s*\[.*\]\s*$", x)]


# ---------- names ----------

# What's said around a name that shouldn't be copied: "like X", "in the style of X", "an X type beat", "X's voice", "a
# cover of X". What stands there may as well be a kind of music ("in the style of a sea shanty"): only what's left once the
# style words and plain words are taken out is a name.
_W = r"[^\s,.;:!?()\"“”\n]+"
_STOP = r"(?:about|with|but|for|in|at|on|that|which|where|when|featuring|using|over|under|from|made|played|and it|so|please|because|while|except|only|as|to|make|sung|is|was|has)"
_NAME = r"(?P<name>(?:(?!%s\b)%s\s*){1,6})" % (_STOP, _W)
_NAMES = [
    (re.compile(r"\b(?:in|with|using) (?:the |a )?(?:exact )?(?:style|vein|spirit|manner|sound|voice|vocals) of " + _NAME, re.I), 0),
    (re.compile(r"\b(?:sounds?|sounding|sing|sings|singing|sung|rap|raps|rapping|play|plays|voice|vocals?) (?:just |exactly )?like " + _NAME, re.I), 0),
    (re.compile(r"\b(?:inspired by|influenced by|reminiscent of|similar to|à la|a la|channell?ing|voice of|sung by|performed by|rapped by|type of) " + _NAME, re.I), 0),
    (re.compile(r"\b(?:covers?|remix|remake|version|parody|copy|recreation|lyrics|words) (?:of|to|from) " + _NAME, re.I), 0),
    (re.compile(r"\b(?P<name>(?:%s\s+){0,3}%s) (?:type|style|-style) (?:beat|song|track|rap|voice|vocals?|music|instrumental)\b" % (_W, _W), re.I), 0),
    (re.compile(r"\b(?P<name>(?:%s\s+){0,3}%s)['’]s? (?:voice|vocals|style|sound|flow)\b" % (_W, _W), re.I), 0),
    (re.compile(r"\b(?:like|by|as if it were by) " + _NAME, re.I), 1),  # only with capitals: "like a summer night", "by the sea"
]
_PLAIN = set("""a an the this that these those it its one some any my your our his her their something someone somebody anything nothing old new classic modern typical good great best big little real true original famous popular favourite favorite
    band bands song songs music artist artists singer singers rapper rappers group track tracks tune tunes beat beats record records album albums movie movies film films tv show shows game games level levels boss boss-fight fight fights scene scenes intro theme themes
    make made making write writes create generate give me us a kind sort bit really very more less most like style type sound sounds sounding voice voices vocal vocals man woman girl boy guy male female lady deep soft raspy choir child kid kids
    day days night nights morning summer winter spring autumn fall city street sea ocean storm rain snow fire dream dreams love heart world home life time year years angel angels robot robots machine machines bird birds train car road river mountain forest space stars moon sun
    of and or in on at by to for with de la el le les der die das du von il lo old-time school party club radio hit hits anthem number commercial ad advert advertisement jingle cartoon anime opera musical western arcade fast slow bar bars restaurant hotel lounge elevator
    slowed sped up happy birthday christmas halloween pirate pirates cowboy campfire church school wedding national folk traditional lullaby nursery rhyme ballad waltz march british american french spanish italian german irish scottish african asian indian japanese korean chinese mexican cuban brazilian latin russian celtic nordic
    european english portuguese arabic turkish greek hawaiian caribbean jamaican first last same exact another different version take cover remix""".split())


def _named(words):
    """Each name as it's said, with the style words and plain words round it, and the name alone."""
    out = []
    for rx, capitals in _NAMES:
        for m in rx.finditer(words):
            for said in re.split(r"\s+by\s+", m.group("name").strip()):
                left = [w.strip("'’‘.-&") for w in re.findall(r"[\w'’‘&.-]+", _STYLE.sub(" ", said))]
                left = [re.sub(r"['’]s?$", "", w) for w in left if re.search(r"\w", w) and w.lower() not in _PLAIN]
                if capitals:
                    left = [w for w in left if w[0].isupper() and w not in ("I", "I'm")]
                if left and not re.fullmatch(r"[\d.:-]+", "".join(left)):
                    out.append((said, " ".join(left)))
    for m in re.finditer(r"[\"“]([A-Z][^\"”\n]{1,60})[\"”]", words):  # a title: “like "Blinding Lights"”, “sing "…"”
        before, title = words[:m.start()], m.group(1).strip()
        if len(title.split()) <= 8 and (re.search(r"\b(like|cover|remix|version of|sounds?|similar to|melody of|tune of)\b[^.!?\n]{0,30}$", before, re.I)
                                        or re.search(r"\b(sing|play|perform)\s*$", before, re.I) and title.istitle() and len(title.split()) > 1 and "birthday" not in title.lower()):
            out.append((title, title))
    return out


def names(words):
    """The artists, bands, songs or voices the words name as something to sound like."""
    out = []
    for said, name in _named(words):
        if name.lower() not in " ".join(out).lower():
            out.append(name)
    return out[:6]


def without(text, taken):
    """Text without these names: what's between commas goes with a name in it."""
    if not taken:
        return text
    rx = re.compile("|".join(r"\b%s\b" % re.escape(n).replace(r"\ ", r"\s+") for n in taken if len(n) > 1) or r"(?!)", re.I)
    return ", ".join(p.strip() for p in text.split(",") if p.strip() and not rx.search(p))
