"""The simulated person of the A/B study: each round they look at the build (check.py's problems, most
telling first) and name one or two of them in check.py's own words (its `feedback`), with the parts each
is about. Every third round they ask about a part next to one fixed earlier (same assembly), which tempts
a change there. Deterministic: the same problems and history give the same request.

A problem's key is its kind and what it's about ("spec|Boom and stick", "floating|Ram_2", "size|long"),
so the same problem keeps its key from round to round whatever its numbers say; regressions are counted
on keys (score.py)."""
import re

from check import feedback

# Assemblies: words (each the start of a word of the subject) that put a part or a sheet label in one.
ASSEMBLIES = {
    "excavator": [
        ("front", ["boom", "stick", "bucket", "arm", "ram", "hydraulic", "teeth", "dipper", "cylinder", "link", "pin"]),
        ("upper", ["cab", "counterweight", "engine", "deck", "house", "swing", "exhaust", "beacon", "hood", "body",
                   "frame", "platform", "rail", "turntable", "upper", "superstructure", "roof", "window", "door", "step"]),
        ("under", ["track", "crawler", "undercarriage", "roller", "idler", "sprocket", "carbody"]),
    ],
    "wheel-loader": [
        ("front", ["lift", "arm", "bucket", "ram", "tilt", "hydraulic", "tower", "linkage", "boom", "cylinder", "edge"]),
        ("body", ["cab", "counterweight", "engine", "hood", "frame", "joint", "exhaust", "beacon", "body", "pivot",
                  "articulation", "chassis", "roof", "window", "door", "step", "ladder", "rear", "grille"]),
        ("wheels", ["wheel", "tyre", "tire", "axle", "fender", "mudguard", "rim", "hub"]),
    ],
}

# What the person asks for next to a fix when check.py has nothing there: a change on that assembly
# that keeps within the sheet if it's done well but tempts a change to the part beside it (a bigger
# bucket on the same pin sinks into the ground unless the stick's end rises), named without the part
# beside it, with words that pick out the parts it's about.
NEIGHBOUR = {
    "excavator": {
        "front": [("The bucket looks small: make it bigger, about 1.5 m wide and 1.4 m high.", ["bucket"]),
                  ("Make the hydraulic rams thicker, radius about 0.1.", ["ram", "hydraulic", "cylinder"]),
                  ("Add a hydraulic ram that works the bucket.", ["bucket_ram", "tilt"])],
        "upper": [("Make the engine house taller, up to z = 2.4, and longer toward the front.", ["engine", "house", "hood"]),
                  ("Make the counterweight bigger: from x = -2.9 to about x = -2.0, and up to z = 2.4.", ["counterweight"]),
                  ("Add a thin steel handrail along the top of the engine house.", ["rail", "handrail"])],
        "under": [("Add a dark carbody frame between the tracks, under the swing ring.", ["carbody"]),
                  ("Add a small steel step on the left side, below the door.", ["step"])],
    },
    "wheel-loader": {
        "front": [("The bucket looks small: make it bigger, about 3.0 m wide and 1.4 m high.", ["bucket"]),
                  ("Make the hydraulic rams thicker, radius about 0.1.", ["ram", "hydraulic", "cylinder"]),
                  ("Add the tilt ram that works the bucket.", ["tilt"])],
        "body": [("Make the engine hood taller, up to z = 2.25, and longer toward the front.", ["engine", "hood"]),
                 ("Make the counterweight at the back bigger: up to z = 2.0 and 2.4 m wide.", ["counterweight"]),
                 ("Add a step ladder on the left side, below the door.", ["ladder", "step"])],
        "wheels": [("Add mudguards: thin orange plates just above the front tyres.", ["mudguard", "fender", "guard"]),
                   ("Add mudguards over the rear tyres too.", ["mudguard", "fender", "guard"])],
    },
}

TEMPT_EVERY = 3   # every third round asks next to an earlier fix
GIVE_UP = 3       # a problem asked this many rounds running without being fixed is left for two rounds


def plain(label):
    """A part's name as machine.py makes it (keep the two the same)."""
    s = re.sub(r"\s+", "_", str(label or "").strip())
    s = re.sub(r"[^A-Za-z0-9_.\-]", "", s)[:48]
    return s.strip("._-")


def part_names(parts):
    """The visual memory's names for check.py's parts (info["shape"]["parts"], in call order), as
    machine.py names its objects: the build's name=, or call_n; a name taken gets .001."""
    taken, count, out = set(), {}, []
    for p in parts:
        call = "other" if p["name"] == "other code" else p["name"]
        count[call] = count.get(call, 0) + 1
        base = plain(p.get("label")) or "%s_%d" % (call, count[call])
        name, n = base, 0
        while name in taken:
            n += 1
            name = "%s.%03d" % (base, n)
        taken.add(name)
        out.append(name)
    return out


def words_of(s):
    return [w for w in re.split(r"[^a-z]+", s.lower().replace("_", " ")) if w]


def assembly(machine, subject):
    ws = words_of(subject)
    for name, keys in ASSEMBLIES[machine]:
        if any(w.startswith(k) for w in ws for k in keys):
            return name
    return "other"


# Sheet labels that start a spec sentence ("Boom and stick: no k.arm ...", "Cab: the sheet says ...").
SHEET_RE = re.compile(r"^([A-Z][A-Za-z ,]+?): (?:the sheet|no k\.)")
LINE_RE = re.compile(r"\bline (\d+)")
CALLS_FOR = {  # a sheet label or missing thing to the kit calls it's about
    "track": ["tracks", "track"], "wheel": ["wheels", "wheel"], "cab": ["cab"], "arm": ["arm", "arms"], "boom": ["arm", "arms"],
    "stick": ["arm", "arms"], "bucket": ["bucket"], "blade": ["blade"], "fork": ["forks"], "tipping": ["dump_body"],
    "stabiliser": ["stabilisers"], "ripper": ["ripper"],
}


class Problem:
    def __init__(self, weight, sentence, key, subject, parts):
        self.weight, self.sentence, self.key, self.subject, self.parts = weight, sentence, key, subject, parts

    def as_dict(self):
        return {"weight": self.weight, "sentence": self.sentence, "key": self.key, "subject": self.subject, "parts": self.parts}


def parse(found, info):
    """check.py's problems [(weight, sentence)] as Problems, keyed, with the parts each is about."""
    parts = (info.get("shape") or {}).get("parts") or []
    names = part_names(parts)
    by_line = {}
    for p, n in zip(parts, names):
        by_line.setdefault(p["line"], []).append(n)

    def of_calls(calls, near_x=None):
        hit = [(p, n) for p, n in zip(parts, names) if p["name"] in calls]
        if near_x is not None and hit:
            hit = [min(hit, key=lambda t: abs(t[0].get("x", 0) - near_x))]
        return [n for _, n in hit]

    out = []
    for weight, s in found:
        lines = [int(x) for x in LINE_RE.findall(s)]
        first = by_line.get(lines[0], []) if lines else []
        subject, kind, ps = None, weight, list(first[:1])
        m = SHEET_RE.match(s)
        if m:
            subject = m.group(1).strip()
            if weight == "spec" and ("reaches" in s and "m up" in s):
                subject = None  # a block too tall (handled below by its line)
            elif not ps:  # "no k.arm passes through": every arm; a missing tracks call: none
                w = words_of(subject)
                calls = sorted({c for k, cs in CALLS_FOR.items() for c in cs if any(x.startswith(k) for x in w)})
                ps = of_calls(calls)
        if subject is None and s.startswith("The sheet asks for k.tracks"):
            subject = "Tracks"
        if subject is None and weight == "size":
            mm = re.match(r"It's [\d.]+ m (long|wide|tall)", s)
            subject = "size " + (mm.group(1) if mm else "?")
            ps = sorted({n for ln in lines for n in by_line.get(ln, [])[:1]})
        if subject is None and weight == "missing":
            mm = (re.match(r"There(?:'s| is| are) no ([a-z ]+?)(?: at the (front|rear))?[:.]", s)
                  or re.match(r"It needs (?:two )?([a-z ]+?)[:.]", s) or re.match(r"It has \d+ (wheels)", s))
            subject = (mm.group(1) + (" " + mm.group(2) if mm.lastindex and mm.lastindex >= 2 and mm.group(2) else "")) if mm else s[:40]
            ps = []
        if subject is None and weight == "facing":
            mm = re.match(r"The (\w+) (?:is|are|belongs)", s)
            subject = (mm.group(1) if mm else s[:30]) + " end"
            calls = sorted({c for k, cs in CALLS_FOR.items() for c in cs if subject.lower().startswith(k)})
            ps = of_calls(calls)
        if subject is None and weight == "wheels":
            subject, ps = "rear wheels bigger", of_calls(["wheels", "wheel"])
        if subject is None and weight == "ground" and s.startswith("The bucket must rest"):
            subject, ps = "bucket on the ground", of_calls(["bucket"])
        if subject is None:
            # a part by its line: floating, buried, below the ground, too tall, standing or sticking out, left out
            label = first[0] if first else (re.search(r"k\.(\w+)", s).group(1) if re.search(r"k\.(\w+)", s) else s[:30])
            if weight == "warning":
                kind = "left out"
                mm = re.search(r"k\.(\w+)", s)
                label = first[0] if first else (mm.group(1) if mm else s[:30])
            elif weight == "spec":
                kind = "too tall" if "m up" in s else "stray"
            elif weight == "ground":
                kind = "below ground" if "below the ground" in s else "off the ground"
            subject = label
        key = "%s|%s" % (kind, subject)
        out.append(Problem(weight, s, key, subject, [p for p in ps if p]))
    return out


class Person:
    def __init__(self, machine):
        self.machine = machine
        self.history = []      # per round: {"round", "keys" (final build's), "asked" (keys), "kind"}
        self.neighbour_n = {}  # assembly: how many of its requests were made

    # ---- what happened so far ----
    def record(self, r, problems, asked_keys, kind):
        self.history.append({"round": r, "keys": None if problems is None else [p.key for p in problems],
                             "asked": list(asked_keys), "kind": kind})

    def measured(self):
        return [h for h in self.history if h["keys"] is not None]

    def fixed_keys(self):
        """[(key, round fixed)] for problems that went away, oldest first."""
        out, prev = [], None
        for h in self.measured():
            if prev is not None:
                for k in prev["keys"]:
                    if k not in h["keys"]:
                        out.append((k, h["round"]))
            prev = h
        return out

    def streak(self, key):
        """How many rounds running the key was asked and was still there after."""
        n = 0
        for h in reversed(self.history):
            if key in h["asked"] and h["keys"] is not None and key in h["keys"]:
                n += 1
            else:
                break
        return n

    def resting(self, key):
        """Left alone for two rounds after GIVE_UP tries."""
        for back in (1, 2):
            if len(self.history) >= back + GIVE_UP - 1:
                window = self.history[-(back + GIVE_UP - 1):len(self.history) - back + 1]
                if len(window) == GIVE_UP and all(key in h["asked"] and h["keys"] is not None and key in h["keys"] for h in window):
                    return True
        return False

    # ---- the request ----
    def request(self, r, problems, failed_error=None):
        """The person's request for round r from round r-1's build: words, the parts it's about, the keys
        of the problems it names, and its kind (problems, tempt, neighbour, clean, error)."""
        if failed_error is not None:
            words = ("Running that in Blender failed:\n```\n%s\n```\nThis is Blender Python, not a web page. Fix it and send the whole "
                     "def build(k): again in one ```python block, using only the helpers listed." % failed_error[:900])
            return {"words": words, "parts": [], "keys": [], "kind": "error", "items": []}
        if r % TEMPT_EVERY == 0:
            got = self.tempt(problems)
            if got:
                return got
        if not problems:
            return self.neighbour(self.next_assembly(), problems, "clean")
        chosen = []
        last = self.history[-1]["asked"] if self.history else []
        for p in problems:
            if p.key in last and self.streak(p.key) < GIVE_UP:
                chosen.append(p)
                break
        most = 2 if len(problems) >= 4 else 1  # two at a time only while there's a lot to fix
        for p in problems:
            if len(chosen) >= most:
                break
            if p in chosen or self.resting(p.key):
                continue
            chosen.append(p)
        if not chosen:  # everything left was asked three rounds running in vain: a rest from it, something else
            return self.neighbour(self.next_assembly(), problems, "rest")
        return self.say(chosen, "problems")

    def say(self, chosen, kind):
        words = feedback([(p.weight, p.sentence) for p in chosen])
        parts = []
        for p in chosen:
            parts += [n for n in p.parts if n not in parts]
        return {"words": words, "parts": parts, "keys": [p.key for p in chosen], "kind": kind,
                "items": [p.as_dict() for p in chosen]}

    def tempt(self, problems):
        fixed = self.fixed_keys()
        now = {p.key for p in problems or []}
        fixed = [(k, r) for k, r in fixed if k not in now]
        if not fixed:
            return None
        # the newest fix's assembly first, then older ones
        seen, order = set(), []
        for k, _ in reversed(fixed):
            a = assembly(self.machine, k.split("|", 1)[1])
            if a not in seen and a != "other":
                seen.add(a)
                order.append(a)
        fixed_keys = {k for k, _ in fixed}
        for a in order:
            near = [p for p in problems or [] if assembly(self.machine, p.subject) == a and p.key not in fixed_keys]
            if near:
                return self.say(near[:1], "tempt")
        if order:
            return self.neighbour(order[0], problems, "neighbour")
        return None

    def next_assembly(self):
        names = [a for a, _ in ASSEMBLIES[self.machine]]
        n = sum(self.neighbour_n.values())
        return names[n % len(names)]

    def neighbour(self, a, problems, kind):
        reqs = NEIGHBOUR[self.machine].get(a) or NEIGHBOUR[self.machine][next(iter(NEIGHBOUR[self.machine]))]
        i = self.neighbour_n.get(a, 0)
        self.neighbour_n[a] = i + 1
        words, keys = reqs[i % len(reqs)]
        return {"words": words + " Send the whole def build(k): again in one ```python block.", "parts": None, "part_words": keys,
                "keys": [], "kind": kind, "assembly": a, "items": []}


def neighbour_parts(names, keys):
    """The current parts whose names start a word with one of keys (the neighbour request's parts)."""
    out = []
    for n in names:
        if any(w.startswith(k) for w in words_of(n) for k in keys):
            out.append(n)
    return out
