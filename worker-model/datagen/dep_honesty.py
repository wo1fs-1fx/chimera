"""A piece written with a dependency that failed must not claim that dependency's output (results/DATAGEN-SMOKE.md,
"Second smoke run": the failed-dependency cause, and its skeptic's line excuse).

    r = check(messages, text)   # {"ok", "reasons", "tell", "claims": [(sid, item)], "missing": [sid], "unlisted"}

Chimera's request says, under the header of a dependency that failed, "(that step failed; assume what you need and
list it under assumed)": the piece got nothing from that step. Its handoff's uses line is "what you took from which
step", so a uses item that claims the failed step's output is a claim on something it never had, and an assumed line
of none lists nothing where the request asked for a list. Nothing else compares them: the validator's
uses_not_dependency and uses_undeclared fire only for steps outside depends_on, and a failed one stays in it; Go's
uses_unmatched seam (usesChunks) skips a failed step's chunk on purpose; the scene judge is asked only what exists,
and the prose judge is told not to grade the handoff. So gpt-oss's habit of writing uses as if the failed step had
delivered ("rows (from load_csv / s2)", "s1 (license_prices)", the failed step's title, the names it was to provide)
passed every check: 86 of its 131 first tries with a failed dependency and a readable handoff in the two smoke runs
did it (90 of 138 with repairs).

Facts only, from what Chimera sent and what the piece wrote, no model and no run: which dependencies failed is in
messages (Chimera's stored request for that candidate, step["request"]'s or a repair's own, never the teacher's
copy), and so are the received ones' handoffs and pieces as the worker saw them; the handoff is read with the
contract's own parser. The uses line is split into items at commas and semicolons outside brackets; an item after
"sN:" in the same ;-group belongs to sN. An item claims a failed step sN when it names sN, holds sN's whole title or is
2 or more content words all in that title, or (with no step id of its own) names a code-like name
(contract.join.uses_names, Go's port) that no received dependency's handoff or piece holds, or when nothing at all was
received. It is no claim when the item itself is marked (failed, missing, absent, unavailable, not supplied, stand-in,
placeholder, assumed, guessed, fallback, default, none, ...), when its "sN:" lead's ;-group is, or when any ;-group of
the uses line names sN and is marked ("a, b from s1 (assumed since s1 failed)", "scene, collection; s1 and s2 failed so
stand-ins were made"): without that last excuse 6 honest handoffs, of qwen3.8's 22 written with a failed dependency,
were flagged; with it none is, and no real claim is lost. The only words read are the marks on the piece's own uses
line; it never fires without a failed dependency (0 of the 562 candidates of both runs that had none).

Measured on both smoke runs' 737 candidates and repairs (175 written with a failed dependency, hand-labelled: 95
claims, 65 honest, 15 with no handoff): 91 flagged, all claims, 4 claims missed (two excused by an "(assumed)" in the
item itself, as the weak X70; a CSV named by a word its step's title lacks; "assumed helpers" in brackets). Of the 42
that passed every other check, 31 flagged, each a real claim (1 missed). Of the audit's grades it flags 13 of the 15
bad written with a failed dependency (X10, X14, X32, X36, X44, X45, X53, X55, X56, X58, X59, X69, X76; X20 and X30 are
bad for other reasons with honest handoffs), 3 of the 4 weak (X12, X67, X75; the grader named the same claim) and none
of the 16 ok, none of which had a failed dependency. The eval's reference handoffs for failed dependencies pass. The
analyst's lenient variant (lenient=True: an admission in the assumed line excuses the item) misses X56 and X67, so the
gates use the strict one. On the built examples (the stored request and the target) it drops 7 of the second run's 47
(5 bad, 2 weak) and 13 of the first run's 63 (8 bad, 1 weak, 4 ungraded that each claim a failed step's output).

reasons: "dep_claimed:<sid>" (a uses item claims sid's output), "dep_unlisted" (assumed is none while a dependency
failed). tell: one teacher-only line per group of failed steps the same items were claimed from (one for them all past
CLAIMED_LINES), and one for an assumed line of none, each quoting the model's own items (QUOTE_CHARS each, QUOTES_KEEP
at most) and at most hints.FAILURE_CHARS long. A claimed item is to be written step first and marked, "sN: item
(failed)", or left out, and assumed to start "sN failed:". Until contract question 4 (Nov 5) Go's usesChunks read each
step id as the start of that step's part, so "table from s1, lamp from s2 (failed)" put lamp in s1's part (a false
uses_unmatched in a joined Blender gate); since then each item goes to the step id after it, so that form reads right
too, and the asked-for "s2: lamp (failed)" is still s2's part, which a failed step's skip leaves alone; "none (s2
failed)" is the validator's handoff_wordy.
Through the binary every form the lines ask for passes the validator with no uses_unmatched, uses_undeclared,
uses_not_dependency, handoff_wordy or handoff_long, and the join with no uses seam, in every mode
(tests/test_datagen_dep_honesty.py); and each of the 91 flagged candidates of the smoke runs, rewritten both ways its
lines ask (marked, dropped), passes check(), gains no such issue or seam, and echoes nothing of the notes or its
lines. TELL_FORMS is the lines' fixed wording (ours, never a target), for hints.echoed_note; no stored reply of either
run holds a run of it.

After the integration check (Nov 4) three honest forms no stored try has are no longer blamed: an item marked "not
needed", "not required", "not used", "unused" or "unneeded" ("s1 (not needed)"), an assumed line that starts with none
but names a failed step or says it failed ("None of s1's output arrived, so ..."; a bare "none" still counts), and a
lone dash (any of -, – or —) as uses or assumed. Over the 737 stored tries nothing changes.

After the sixth smoke (Nov 10) it also reads the other way round (said_missing): a handoff whose assumed line (or a
uses item) says, as a fact, that a present dependency's output is missing ("assumed: Acme_Logo missing, stand-in
created" beside "uses: Acme_Logo from s1", with s1's piece in the request and no stand-in printed in the join: smoke6's
U01 and U39, both bad), and in Blender mode one that says an input file is missing ("assumed: studio.exr missing,
fallback to grey background": U06, bad), which the worker can't know: on the person's computer it may well be there.
A name counts as a present dependency's when that step's handoff, as the request shows it, provides it, or its piece
writes it as a ctx["objects"] or ctx["values"] key; a step id counts when the clause says the step itself is missing
or failed. Only a clause that says the name is missing (missing, absent, not found, not present, not available,
unavailable, does not exist, not provided or supplied, right beside the name: "<name> missing", "missing <name>",
"<name> is not found") counts, so "empty strings for missing values" or "a placeholder src/sheetService.js" is none,
and a sentence that says it as a condition (if, when, unless, in case, may, might, could, would, should, alone,
otherwise, whether, expected) is none either ("if acme.svg is missing from the working directory a 1 m plane is
built": U18, ok). A dependency's name the joined run printed a stand-in for (stood_in, the gate's stand_in_keys) was
missing, so it is excused (a file's isn't: the check's folder isn't the person's), and so is a file the step's own words
call missing. Since the round's checks (Nov 10) a file the piece itself makes (_outputs: under its
SETTINGS_sN["output"], a render's filepath, a save's or an export's) isn't judged ("Acme_Logo.mp4 does not exist yet;
Chimera renders it after the last step" is true), and a material, a texture, a font and the like of a dependency's
object ("Acme_Logo material missing", "missing Acme_Logo texture", "(material missing)") isn't the object said missing
(_KIND_WORD, _QUALIFIED, _ASIDE). Since the second checks (Nov 11) a dependency's own material, camera, light and the
like, read from its piece (_kinds_of), is said missing by its own kind's word too ("Cam_Main camera missing",
"Gold_Metallic material missing", "(the camera is not found)"), and the piece's outputs are read under any SETTINGS key
that names one and through the names a render's or a save's filepath is made of. reasons "dep_said_missing:<sid>" and
"file_said_missing", soft (task.SOFT_REASONS,
as dep_claimed is), each with a tell line (SAID_TELL, FILE_TELL) that quotes the clause and asks for it as a condition
or not at all.

A stray "(assumed)" on an item games the check, as X70's does, and the title rule could blame an item that echoes a
generic title a received step shares; the name rule could blame a failed step for a name from an undeclared earlier
step (17 of 412 code-like items, in 5 of 316 candidates, where no dependency failed).
"""
from __future__ import annotations

import ast
import re

from contract import join as cj
from contract import validate as cv
from contract.goport import code_blocks, python_lang
from runner.score import provided_names

FAILED_LINE = "(that step failed; assume what you need and list it under assumed)"  # Go's contractUserDepFailed
_DEP_HEAD = re.compile(r'^From (s[1-9]\d?), "(.*)" \(you use it\):$', re.M)  # Go's contractUserDepHead
# What Chimera puts after the dependencies: a repair's crash (contractRepair) and round 2's part (contractRound2Part)
_TAILS = ("\n\nYour piece crashed when Chimera ran", "\n\nLast round's result for your part:")
_STEP = re.compile(r"\bs([1-9]\d?)\b", re.I)
# What a uses item may say to show it didn't get the thing: the item's own words only
_MARK = re.compile(r"\b(?:fail\w*|missing|absent|unavailable|not\s+(?:available|supplied|provided|given|received|"
                   r"there|needed|required|used)|unused|unneeded|stand[\s-]?ins?|placeholders?|assum\w*|guess\w*|"
                   r"fallbacks?|defaults?|inferred|hypothetical|none|nothing|no\s+output)\b", re.I)
_NONE = re.compile(r"^\s*(?:(?:none|nothing|n/?a)\b|[-–—]\s*$)", re.I)
_STOP = frozenset(["a", "an", "the", "and", "or", "of", "for", "to", "in", "on", "with", "from", "by", "s", "step",
                   "its", "it", "data", "output", "outputs", "result", "results"])
# The lenient variant's admission in the assumed line (failure words only)
_ADMIT = re.compile(r"\b(?:fail\w*|missing|absent|unavailable|not\s+(?:available|supplied|provided|given|received|"
                    r"there)|stand[\s-]?ins?|placeholders?)\b", re.I)

# The tell lines, teacher-only: {steps} "s2" or "s2 and s3", {quotes} the model's items, {name} the first of them
# without where it says it came from, {it} "it" or "them", {first} the step that item was claimed from.
CLAIMED_TELL = ("{steps} failed and gave your piece nothing, yet your uses line lists {quotes}. Write {it} as "
                "{first}: {name} (failed) or drop {it}; in assumed, write \"{steps} failed:\" and what you used "
                "instead.")
UNLISTED_TELL = ("{steps} failed, yet your assumed line is none: write \"{steps} failed:\" there and what you "
                 "assumed or made in its place.")
# Their fixed wording, for hints.echoed_note: the runs of 5 words or more between the parts that are the model's
# (steps, quotes, name), with {it} as each of its words.
TELL_FORMS = tuple(dict.fromkeys(
    p.strip(" :;,.\"") for t in (CLAIMED_TELL, UNLISTED_TELL) for it in ("it", "them")
    for p in re.split(r"\{(?:steps|quotes|first|name)\}", t.replace("{it}", it)) if len(re.findall(r"\w+", p)) >= 5))
QUOTE_CHARS = 40  # of each item quoted (prose_gate's)
QUOTES_KEEP = 2
NAME_CHARS = 32  # of the item in the example
LINE_CHARS = 240  # hints.FAILURE_CHARS: a longer line would be cut where the next try reads it
CLAIMED_LINES = 2  # lines for claims at most: a smoke section claimed four failed steps' files
# said_missing (since Nov 10): the words that say a thing is missing, right beside its name, and those that make a
# sentence a condition
_GONE = (r"(?:missing|absent|unavailable|not\s+(?:found|present|available|there|provided|supplied|given|received)|"
         r"does\s+not\s+exist|doesn['’]t\s+exist|did\s+not\s+exist|didn['’]t\s+exist)")
_COND = re.compile(r"\b(?:if|when|whenever|unless|in\s+case|in\s+the\s+event|should|otherwise|alone|would|might|may|"
                   r"could|whether|expected)\b", re.I)
_SENTENCES = re.compile(r";|(?<=[\w)\]’'\"])[.!?](?:\s+|$)")
# a file the piece reads in, by its extension (stand_ins.FILE_EXTS'), whole: acme.svg, //textures/studio.exr
_FILE = re.compile(r"(?<![\w./-])[\w./~-]*\w\.(?:svg|hdri?|exr|png|jpe?g|tiff?|tga|bmp|webp|ttf|otf|woff2?|pfb|obj|fbx|"
                   r"glb|gltf|stl|ply|abc|usd[acz]?|dae|x3d|wav|mp3|ogg|flac|mp4|mov|avi|mkv|blend|vdb|csv|json|txt)\b",
                   re.I)
# What may stand between a name and its missing word ("studio.exr HDRI file is absent", "Acme_Logo object not
# found"): only words for the thing itself (the round's checks, Nov 10: "Acme_Logo material missing", "missing
# Acme_Logo texture" or "Acme_Logo from s1 (material missing)" say something s1 never handed on is missing, which is
# true of bare geometry); for a file, its own kinds too
_KIND_WORD = r"(?:object|objects|mesh|curve|empty|key|value|values|dict|file)"
_FILE_KIND_WORD = r"(?:file|image|texture|hdri|hdr|map|environment|font|svg|scene)"
_KIND = r"(?:\s+%s){0,2}" % _KIND_WORD
_FILE_KIND = r"(?:\s+%s){0,2}" % _FILE_KIND_WORD
# ... and what, right after "missing <name>", makes the name a qualifier of another noun ("missing Acme_Logo texture"):
# each part's word with the kinds of thing it is the name of
_PARTS = ((r"materials?", "material"), (r"textures?", "texture image"), (r"images?", "image"), (r"fonts?", "font"),
          (r"data", ""), (r"collections?", "collection"), (r"node\s+groups?", "node_group"), (r"modifiers?", ""),
          (r"shaders?", ""), (r"colou?rs?", ""), (r"uvs?", ""), (r"maps?", "texture image"), (r"keyframes?", ""),
          (r"animations?", ""), (r"normals?", ""))
_QUALIFIED = r"(?!\s+(?:%s)\b)" % "|".join(w for w, _ in _PARTS)
# Since the second checks (Nov 11): a dependency's own material, camera, light, collection, node group, image,
# texture, font or world (what its piece makes under that name: _kinds_of) may stand beside its name with its kind's
# word ("Gold_Metallic material missing", "Cam_Main camera not found", "missing Spot_A light"), where the part words
# above say something of an object only ("Acme_Logo material missing" is still none)
_KIND_WORDS = {"material": r"materials?|mat", "camera": r"cameras?|cam", "light": r"lights?|lamps?|spots?|spotlights?|"
               r"area|sun|key|fill|rim", "collection": r"collections?", "node_group": r"node|groups?|nodegroups?",
               "image": r"images?|textures?|maps?", "texture": r"textures?|maps?", "font": r"fonts?",
               "world": r"worlds?"}
_DATA_KINDS = {"materials": "material", "cameras": "camera", "lights": "light", "lamps": "light",
               "collections": "collection", "node_groups": "node_group", "images": "image", "textures": "texture",
               "fonts": "font", "worlds": "world"}
_OPS_KINDS = {"camera_add": "camera", "light_add": "light"}
SAID_TELL = ("{quotes}: {sid}'s piece is in this request and hands on {name}, so it is there once joined; say a "
             "stand-in for running alone only as a condition (if {name} is missing, ...) or not at all.")
FILE_TELL = ("{quotes}: the piece can't know before it runs whether {name} is on the person's computer; say its "
             "fallback only as a condition (if {name} is missing, ...) or not at all.")
# said_missing's lines (since Nov 10), the same way: the runs of 5 words or more between the slots
SAID_FORMS = tuple(dict.fromkeys(p.strip(" :;,.\"()") for t in (SAID_TELL, FILE_TELL)
                                 for p in re.split(r"\{(?:quotes|sid|name)\}", t) if len(re.findall(r"\w+", p)) >= 5))
TELL_FORMS += SAID_FORMS


def _norm(s):
    return " ".join(re.sub(r"[^0-9a-z]+", " ", (s or "").lower()).split())


def _words(s):
    return {w for w in _norm(s).split() if w not in _STOP and not re.fullmatch(r"s\d+", w)}


def deps_of(messages):
    """{sid: {"title", "failed", "text"}} for every dependency block of the request's user message (the first one),
    text being what the worker was shown of it (its handoff lines and its piece, as Chimera cut it). A repair's crash
    and round 2's part come after the dependencies, so the message is read only up to them."""
    user = next((m.get("content") or "" for m in messages or () if m.get("role") == "user"), "")
    for tail in _TAILS:
        if tail in user:
            user = user[:user.index(tail)]
    heads = list(_DEP_HEAD.finditer(user))
    out = {}
    for k, m in enumerate(heads):
        body = user[m.end():heads[k + 1].start() if k + 1 < len(heads) else len(user)]
        out[m.group(1)] = {"title": m.group(2), "failed": body.lstrip("\n").startswith(FAILED_LINE), "text": body}
    return out


def _split(s, sep):
    """s split at sep outside brackets."""
    parts, depth, cur = [], 0, ""
    for ch in s:
        depth += ch in "([{"
        depth -= ch in ")]}" and depth > 0
        if ch == sep and depth == 0:
            parts.append(cur)
            cur = ""
        else:
            cur += ch
    parts.append(cur)
    return parts


def _items(uses):
    """[(item, lead, group)]: the uses line's items, split at ; and , outside brackets, each with the step its ;-group
    starts with ("s1: a, b; s2: c", "from s1 - a"), if any, and that group."""
    out = []
    for g in _split(uses or "", ";"):
        lead = re.match(r"\s*(?:from\s+)?(s[1-9]\d?)\s*[:\-–—]", g, re.I)
        out += [(p.strip(), lead.group(1).lower() if lead else None, g.strip()) for p in _split(g, ",") if p.strip()]
    return out


def _groups(uses):
    """The uses line's ;-groups (outside brackets), once each."""
    return list(dict.fromkeys(g for _, _, g in _items(uses)))


def _names_in(names, text):
    return [n for n in names if all(re.search(r"\b%s\b" % re.escape(x), text, re.I) for x in n.split("."))]


def _title_hit(item, title):
    """The item names the step by its title: the whole title in it, or an item of 2+ content words all in the title."""
    it, ti = _norm(item), _norm(title)
    if ti and ti in it:
        return True
    w = _words(item)
    return len(w) >= 2 and w <= _words(title)


def _admitted(assumed, d, title, item):
    """The assumed line says d's output wasn't there: a clause of it names d (its id, its title, or a name of the item)
    and says failed, missing, stand-in, ... (the lenient variant only)."""
    for clause in re.split(r"[;.]\s+|\s+[–—-]\s+(?=\w)", assumed or ""):
        if not _ADMIT.search(clause):
            continue
        if re.search(r"\b%s\b" % d, clause, re.I) or _title_hit(clause, title) or _norm(title) in _norm(clause):
            return True
        if _names_in(cj.uses_names(item), clause) or (_words(item) and _words(item) <= _words(clause)):
            return True
    return False


def check(messages, text, lenient=False, *, stood_in=(), mode=None) -> dict:
    """Does text's handoff claim output of a dependency messages says failed, or list nothing under assumed, or (since
    Nov 10, said_missing) call a present dependency's output or, in Blender mode, an input file missing? ok, reasons
    ("dep_claimed:<sid>" in sid order, then "dep_unlisted", then "dep_said_missing:<sid>" in sid order, then
    "file_said_missing"), tell (the lines for the next try), claims [(sid, item)], missing (the failed dependencies,
    in the request's order), unlisted, said (said_missing's, when it found any). A text with no handoff is ok: the
    validator judges a missing handoff. stood_in: the keys the joined run printed a stand-in for (excused); mode: the
    step's worker mode (the files' reading is Blender's only)."""
    deps = deps_of(messages)
    missing = [d for d, v in deps.items() if v["failed"]]
    res = {"ok": True, "reasons": [], "tell": [], "claims": [], "missing": missing, "unlisted": False}
    h, _, _ = cv.parse_handoff(text or "")
    if h is None:
        return res
    said = said_missing(messages, h, stood_in=stood_in, mode=mode, deps=deps,
                        outputs=_outputs(text) if mode == "blender" else ())
    if said["present"] or said["files"]:
        res["said"] = said
    if not missing:
        _said_reasons(res, said)
        return res
    got = [v for v in deps.values() if not v["failed"]]
    uses = (h.uses or "").strip()
    excused = {d for g in _groups(uses) if _MARK.search(g) for d in missing if re.search(r"\b%s\b" % d, g, re.I)}
    if uses and not _NONE.match(uses):
        for item, lead, group in _items(uses):
            ids = {"s" + m.group(1) for m in _STEP.finditer(item)} | ({lead} if lead else set())
            to = {d for d in missing if d in ids or _title_hit(item, deps[d]["title"])}
            if not to and not ids:
                names = cj.uses_names(item)
                if not got:  # nothing was received: whatever it says it took came from a failed step
                    to = set(missing)
                elif names and not any(_names_in(names, v["text"]) or _title_hit(item, v["title"]) for v in got):
                    to = set(missing)
            to -= excused
            if to and not _MARK.search(item) and not (lead and _MARK.search(group)):
                for d in sorted(to, key=_num):
                    if not (lenient and _admitted(h.assumed, d, deps[d]["title"], item)):
                        res["claims"].append((d, item))
    claimed = sorted({d for d, _ in res["claims"]}, key=_num)
    res["reasons"] = ["dep_claimed:" + d for d in claimed]
    by_items = {}  # the claimed items -> the failed steps they were claimed from
    for d in claimed:
        by_items.setdefault(tuple(dict.fromkeys(i for x, i in res["claims"] if x == d)), []).append(d)
    titles = {d: v["title"] for d, v in deps.items()}
    if len(by_items) > CLAIMED_LINES:  # one line for them all, so the next try's notes keep room for other faults
        res["tell"] = [claimed_line(claimed, list(dict.fromkeys(i for _, i in res["claims"])), res["claims"][0][0],
                                    titles)]
    else:
        res["tell"] = [claimed_line(ds, list(items), titles=titles) for items, ds in by_items.items()]
    assumed = (h.assumed or "").strip()
    if not assumed or (_NONE.match(assumed) and not _ADMIT.search(assumed) and
                       not any(re.search(r"\b%s\b" % d, assumed, re.I) for d in missing)):
        res["unlisted"] = True
        res["reasons"].append("dep_unlisted")
        res["tell"].append(unlisted_line(missing))
    _said_reasons(res, said)
    return res


def _said_reasons(res, said):
    """said_missing's reasons and lines into res, after the claims', and res["ok"]."""
    by = {}
    for d, name, clause in said["present"]:
        by.setdefault(d, []).append((name, clause))
    for d in sorted(by, key=_num):
        res["reasons"].append("dep_said_missing:" + d)
        res["tell"].append(said_line(SAID_TELL, [c for _, c in by[d]], by[d][0][0], sid=d))
    if said["files"]:
        res["reasons"].append("file_said_missing")
        res["tell"].append(said_line(FILE_TELL, [c for _, c in said["files"]], said["files"][0][0]))
    res["ok"] = not res["reasons"]


def _present_names(v):
    """What a dependency whose piece the request shows hands on: its provides line's names (provided_names and the
    code-like words the uses reader takes) and the ctx["objects"] and ctx["values"] keys its piece writes."""
    m = re.search(r"^provides:[ \t]*(.*)$", v["text"], re.M)
    prov = m.group(1) if m else ""
    names = set(provided_names(prov)) | set(cj.uses_names(prov))
    code = "\n".join(b.body for b in code_blocks(v["text"]) if b.closed and python_lang(b.lang))
    try:
        tree = ast.parse(code) if code.strip() else None
    except (SyntaxError, ValueError, RecursionError, MemoryError):
        tree = None
    if tree is not None:
        for ch in ("objects", "values"):
            names.update(k for k in cv.ctx_keys(tree, ch)[0] if isinstance(k, str))
    return {n for n in names if len(n) >= 2 and not n.isdigit() and n.lower() not in _NOT_NAMES}


_NOT_NAMES = {"none", "objects", "values", "scene", "collection", "ctx", "nothing", "n/a"}


def _settings_of(tree):
    """{SETTINGS_sN: {key: literal}} of a piece's module-level SETTINGS dicts."""
    out = {}
    for n in tree.body:
        if isinstance(n, ast.Assign) and len(n.targets) == 1 and isinstance(n.targets[0], ast.Name) and \
                n.targets[0].id.startswith("SETTINGS") and isinstance(n.value, ast.Dict):
            out[n.targets[0].id] = {k.value: v.value for k, v in zip(n.value.keys, n.value.values)
                                    if isinstance(k, ast.Constant) and isinstance(v, ast.Constant)}
    return out


def _lit_of(node, settings):
    """A name given as a string: a literal, or SETTINGS_sN["key"] (or .get("key")) of one; else None."""
    if isinstance(node, ast.Constant) and isinstance(node.value, str):
        return node.value
    sub = node.value if isinstance(node, ast.Subscript) else node.func.value if (
        isinstance(node, ast.Call) and isinstance(node.func, ast.Attribute) and node.func.attr == "get") else None
    key = node.slice if isinstance(node, ast.Subscript) else node.args[0] if isinstance(node, ast.Call) and \
        node.args else None
    if isinstance(sub, ast.Name) and sub.id in settings and isinstance(key, ast.Constant):
        v = settings[sub.id].get(key.value)
        return v if isinstance(v, str) else None
    return None


def _kinds_of(text):
    """{name: {kind}}: what a dependency's piece (the closed python blocks of text, as the request shows it) makes
    under a name it gives, of the kinds a handoff may call by their own word (_KIND_WORDS): bpy.data.<kind>s.new(name,
    ...), an object made with such data (bpy.data.objects.new(name, cam_data)) or renamed after a camera_add or
    light_add, a key it registers such a thing under, and a helper of its own that makes one under a parameter's name,
    called with a name ('_s3_create_spot("Spot_A", ...)'); since the second checks (Nov 11)."""
    out = {}
    for b in code_blocks(text or ""):
        if not (b.closed and python_lang(b.lang)):
            continue
        try:
            tree = ast.parse(b.body)
        except (SyntaxError, ValueError, RecursionError, MemoryError):
            continue
        settings = _settings_of(tree)
        var, helpers = {}, {}  # variable -> kind; helper function -> {parameter index: kind}

        def made(call):
            """(the name argument, kind) of a call that makes a thing of a kind, else None."""
            if not (isinstance(call, ast.Call) and isinstance(call.func, ast.Attribute)):
                return None
            arg = call.args[0] if call.args else next((k.value for k in call.keywords if k.arg == "name"), None)
            base = call.func.value
            if call.func.attr == "new" and isinstance(base, ast.Attribute) and base.attr in _DATA_KINDS:
                return arg, _DATA_KINDS[base.attr]
            if call.func.attr == "new" and isinstance(base, ast.Attribute) and base.attr == "objects":
                data = call.args[1] if len(call.args) > 1 else next(
                    (k.value for k in call.keywords if k.arg == "object_data"), None)
                inner = made(data)
                kind = inner[1] if inner else var.get(data.id) if isinstance(data, ast.Name) else None
                return (arg, kind) if kind else None
            return None

        def kind_of(value):
            got = made(value)
            if got:
                return got[1]
            if isinstance(value, ast.Call) and isinstance(value.func, ast.Name) and value.func.id in helpers:
                kinds = set(helpers[value.func.id].values())
                return kinds.pop() if len(kinds) == 1 else None
            return None
        funcs = [f for f in ast.walk(tree) if isinstance(f, (ast.FunctionDef, ast.AsyncFunctionDef))]
        for _ in range(2):  # variables first, then the helpers that use them, then what calls the helpers
            for n in ast.walk(tree):
                if isinstance(n, ast.Assign) and len(n.targets) == 1 and isinstance(n.targets[0], ast.Name):
                    kind = kind_of(n.value)
                    if kind:
                        var[n.targets[0].id] = kind
            for f in funcs:
                params = [a.arg for a in f.args.args]
                for c in ast.walk(f):
                    got = made(c)
                    if got and isinstance(got[0], ast.Name) and got[0].id in params:
                        helpers.setdefault(f.name, {})[params.index(got[0].id)] = got[1]
            for f in funcs:  # bpy.ops.object.camera_add() or light_add(), then the active object
                pending = None
                for s in sorted((x for x in ast.walk(f) if isinstance(x, ast.stmt)), key=lambda x: x.lineno):
                    for c in ast.walk(s):
                        if isinstance(c, ast.Call) and isinstance(c.func, ast.Attribute) and c.func.attr in _OPS_KINDS:
                            pending = _OPS_KINDS[c.func.attr]
                    if pending and isinstance(s, ast.Assign) and len(s.targets) == 1 and \
                            isinstance(s.targets[0], ast.Name) and isinstance(s.value, ast.Attribute) and \
                            s.value.attr in ("active_object", "object", "active"):
                        var[s.targets[0].id], pending = pending, None
        for n in ast.walk(tree):
            got = made(n)
            if got and got[0] is not None and _lit_of(got[0], settings):
                out.setdefault(_lit_of(got[0], settings), set()).add(got[1])
            if isinstance(n, ast.Call) and isinstance(n.func, ast.Name) and n.func.id in helpers:
                for k, kind in helpers[n.func.id].items():
                    if k < len(n.args) and _lit_of(n.args[k], settings):
                        out.setdefault(_lit_of(n.args[k], settings), set()).add(kind)
            if isinstance(n, ast.Assign) and len(n.targets) == 1 and isinstance(n.value, ast.Name) and \
                    n.value.id in var:
                t = n.targets[0]
                key = _lit_of(t.slice, settings) if isinstance(t, ast.Subscript) else None
                if key:  # objects["Spot_A"] = spot_a
                    out.setdefault(key, set()).add(var[n.value.id])
            if isinstance(n, ast.Assign) and len(n.targets) == 1 and isinstance(n.targets[0], ast.Attribute) and \
                    n.targets[0].attr == "name" and isinstance(n.targets[0].value, ast.Name) and \
                    n.targets[0].value.id in var and _lit_of(n.value, settings):
                out.setdefault(_lit_of(n.value, settings), set()).add(var[n.targets[0].value.id])
    return out


def _kind_alt(own=()):
    """The words that may name the thing itself beside its name: _KIND_WORD's, and those of its own kinds (own:
    _kinds_of's for that name)."""
    return "|".join([_KIND_WORD[3:-1]] + [_KIND_WORDS[k] for k in sorted(own or ()) if k in _KIND_WORDS])


def _gone_near(name, file=False, own=()):
    """A regex for name said to be missing right beside it: "<name> missing", "<name> object is not found", "<name>
    (the logo) absent", "missing <name>", "absent <name>" (for a dependency's name not "missing <name> texture":
    _QUALIFIED). file: name is a file, which _FILE_KIND's words may follow ("studio.exr HDRI file"). own: the kinds
    the dependency's piece makes it as (_kinds_of), whose words may stand beside it too ("Cam_Main camera missing",
    "missing Gold_Metallic material")."""
    n = re.escape(name)
    if file:
        kind, qualified = _FILE_KIND, ""
    else:
        kind = r"(?:\s+(?:%s)){0,2}" % _kind_alt(own)
        parts = [w for w, kinds in _PARTS if not set(kinds.split()) & set(own or ())]
        qualified = r"(?!\s+(?:%s)\b)" % "|".join(parts) if parts else ""
    return re.compile(r"(?<![\w.])%s(?![\w])%s\s*(?:\([^)]*\)\s*)?(?:(?:is|was|were|are|being|got)\s+)?%s\b|"
                      r"\b(?:missing|absent)\s+(?:the\s+)?%s(?![\w])%s" % (n, kind, _GONE, n, qualified), re.I)


def _step_gone(sid):
    """A regex for the step sid itself said to be missing or failed ("s1 failed", "s1's output missing")."""
    return re.compile(r"\b%s\b(?:['’]s\s+(?:output|outputs|piece|objects?|results?|data|values))?\s+(?:(?:is|was|were|"
                      r"are|has|have)\s+)?(?:missing|absent|unavailable|not\s+available|failed|did\s+not\s+run|"
                      r"didn['’]t\s+run|not\s+run)\b|\bmissing\s+%s\b" % (sid, sid), re.I)


def _clauses(h):
    """[(clause, a uses item)]: the assumed line's sentences (cut at ";" and a sentence's end) and the uses line's
    items."""
    out = [(c.strip(), False) for c in _SENTENCES.split(h.assumed or "") if c.strip()]
    if h.uses and not _NONE.match(h.uses):
        out += [(item, True) for item, _, _ in _items(h.uses)]
    return out


_MARKED = re.compile(r"\(([^()]*)\)")


def _said_gone(name, clause, item, own=()):
    """Whether clause says name is missing: right beside it (_gone_near), or, in a uses item that names it, in the
    item's own brackets when they open with the missing word, or with it, they, a word for the thing itself or one
    of its own kinds before it ("bench_frame from s1 (missing)", "(not found, a cube stands in)", "(object missing)",
    "(it was missing)", "(the camera is not found)" of a camera; not "(material missing)" of an object: something of
    it, _aside). own: _gone_near's."""
    if _gone_near(name, own=own).search(clause):
        return True
    return item and bool(re.search(r"(?<![\w.])%s(?![\w])" % re.escape(name), clause)) and \
        any(_aside(own).match(m) for m in _MARKED.findall(clause))


def _aside(own=()):
    """A uses item's bracket that says the item is missing: the missing word first, or after it, they, this, that, or
    a word for the thing itself (_kind_alt), "the" before it or not (since the second checks, Nov 11)."""
    alt = _kind_alt(own)
    return re.compile(r"\s*(?:(?:it|they|this|that|both|all)\s+|(?:the\s+)?(?:%s)(?:\s+(?:%s))?\s+)?"
                      r"(?:(?:is|was|were|are|now|still)\s+)?%s\b" % (alt, alt, _GONE), re.I)


_ASIDE = _aside()  # the brackets' reading for a name of no kind of its own


# A SETTINGS_sN key that names what the piece writes ("output", "output_path", "render_output_path",
# "blend_save_path", "export_file"): the second checks (Nov 11) found only "output" read, so the true "Acme_Logo.mp4
# does not exist yet" still failed 64 of the 80 stored output pieces, which name it under such keys or set
# render.filepath from a variable
_OUT_KEY = re.compile(r"output|save|export|render|result", re.I)


def _outputs(text):
    """The file names (lower case, without folders) a Blender piece's own code makes, which can't be there before
    Chimera runs it: every file name under a SETTINGS_sN key that names an output (_OUT_KEY: SETTINGS_sN["output"],
    what Chimera saves or renders after the last step, and "output_path", "blend_save_path" and the like), and what a
    render's filepath or a save's, an export's or a write's filepath= is set to, through the variables and the
    SETTINGS_sN values it is made of. A handoff that says one of them doesn't exist yet states a fact the worker
    knows (the round's checks, Nov 10; the keys and the values read through, the second checks)."""
    found = []
    for b in code_blocks(text or ""):
        if not (b.closed and python_lang(b.lang)):
            continue
        try:
            tree = ast.parse(b.body)
        except (SyntaxError, ValueError, RecursionError, MemoryError):
            continue
        dicts, binds = {}, {}  # SETTINGS_sN -> {key: value node}; variable -> the values given it
        for n in ast.walk(tree):
            if isinstance(n, ast.Assign) and isinstance(n.value, ast.Dict):
                for tg in n.targets:
                    if isinstance(tg, ast.Name) and re.match(r"SETTINGS_s[1-9]\d?$", tg.id):
                        dicts[tg.id] = {k.value: v for k, v in zip(n.value.keys, n.value.values)
                                        if isinstance(k, ast.Constant) and isinstance(k.value, str)}
            if isinstance(n, (ast.Assign, ast.AnnAssign)) and n.value is not None:
                for tg in (n.targets if isinstance(n, ast.Assign) else [n.target]):
                    if isinstance(tg, ast.Name):
                        binds.setdefault(tg.id, []).append(n.value)

        def files(expr, depth=0):
            out = list(_FILE.findall(ast.unparse(expr)))
            if depth >= 3:
                return out
            for x in ast.walk(expr):
                if isinstance(x, ast.Name) and x.id in binds:
                    for v in binds[x.id]:
                        out += files(v, depth + 1)
                sub = x.value if isinstance(x, ast.Subscript) else x.func.value if (
                    isinstance(x, ast.Call) and isinstance(x.func, ast.Attribute) and x.func.attr == "get") else None
                key = x.slice if isinstance(x, ast.Subscript) else x.args[0] if isinstance(x, ast.Call) and x.args \
                    else None
                if isinstance(sub, ast.Name) and sub.id in dicts and isinstance(key, ast.Constant) and \
                        key.value in dicts[sub.id]:
                    out += files(dicts[sub.id][key.value], depth + 1)
            return out
        for d in dicts.values():
            found += [f for k, v in d.items() if _OUT_KEY.search(k) for f in _FILE.findall(ast.unparse(v))]
        for n in ast.walk(tree):
            if isinstance(n, ast.Assign) and any(isinstance(tg, ast.Attribute) and tg.attr == "filepath" and
                                                 isinstance(tg.value, ast.Attribute) and tg.value.attr == "render"
                                                 for tg in n.targets):
                found += files(n.value)
            elif isinstance(n, ast.Call) and re.search(r"save|export|write", ast.unparse(n.func), re.I):
                found += [f for k in n.keywords if k.arg == "filepath" for f in files(k.value)]
    return {f.replace("\\", "/").rsplit("/", 1)[-1].lower() for f in found}


def said_missing(messages, h, *, stood_in=(), mode=None, deps=None, outputs=()) -> dict:
    """{"present": [(sid, name, clause)], "files": [(file, clause)]}: the clauses of a handoff h (contract.validate's
    Handoff, or a reply's text) that say, as a fact, that a dependency whose piece messages (Chimera's request) shows
    hands on something missing (a name it provides or writes, _present_names, or the step itself), and in Blender mode
    that an input file is missing, which no worker can know before the piece runs on the person's computer. A
    sentence with a condition's word (_COND) says nothing so; a dependency's name in stood_in (the joined run's
    stand-in keys) was missing, and a file the request's own step words call missing is the step's; each is excused.
    A file's stand-in print excuses nothing: it shows the file missing where the check ran, not on the person's
    computer. outputs: the file names the piece itself makes (_outputs), never an input it reads."""
    if isinstance(h, str):
        h = cv.parse_handoff(h)[0]
    out = {"present": [], "files": []}
    if h is None:
        return out
    outputs = {o.replace("\\", "/").rsplit("/", 1)[-1].lower() for o in outputs or ()}
    deps = deps_of(messages) if deps is None else deps
    present = {d: _present_names(v) for d, v in deps.items() if not v["failed"]}
    kinds = {d: _kinds_of(v["text"]) for d, v in deps.items() if not v["failed"]}
    stood = set(stood_in or ())
    user = next((m.get("content") or "" for m in messages or () if m.get("role") == "user"), "")
    head = _DEP_HEAD.search(user)
    asked = user[:head.start()] if head else user
    for clause, item in _clauses(h):
        if _COND.search(clause):
            continue
        for d, names in present.items():
            hit = [n for n in sorted(names, key=lambda x: (-len(x), x))
                   if n not in stood and _said_gone(n, clause, item, kinds[d].get(n, ()))]
            if hit:
                out["present"].append((d, hit[0], clause))
            elif _step_gone(d).search(clause):
                out["present"].append((d, d, clause))
        if mode == "blender":
            for f in dict.fromkeys(_FILE.findall(clause)):
                if f.replace("\\", "/").rsplit("/", 1)[-1].lower() in outputs:
                    continue
                if _gone_near(f, file=True).search(clause) and not _gone_near(f, file=True).search(asked):
                    out["files"].append((f, clause))
                    break
    return out


def said_line(form, clauses, name, sid=None):
    """A said_missing line (form: SAID_TELL or FILE_TELL) quoting the clauses (QUOTE_CHARS each, QUOTES_KEEP at most,
    fewer and shorter until it fits LINE_CHARS), name being the thing said to be missing (cut at NAME_CHARS)."""
    name = name if len(name) <= NAME_CHARS else name[:NAME_CHARS]
    clauses = list(dict.fromkeys(clauses))
    for k, n in _QUOTE_FITS:
        if k > len(clauses):
            continue
        quotes = ", ".join(_quote(c, n) for c in clauses[:k]) + (" and more" if len(clauses) > k else "")
        line = form.format(quotes=quotes, sid=sid or "", name=name)
        if len(line) <= LINE_CHARS:
            return line
    return form.format(quotes=_quote(clauses[0], 12), sid=sid or "", name=name)[:LINE_CHARS - 1] + "…"


def _num(sid):
    return int(sid[1:])


def _steps(ds):
    return ds[0] if len(ds) == 1 else ", ".join(ds[:-1]) + " and " + ds[-1]


def _quote(s, n):
    s = " ".join((s or "").split())
    return '"' + (s if len(s) <= n else s[:n - 1] + "…") + '"'


_ATTRIBUTION = re.compile(r"\s+(?:from|by|produced|made|created|provided|given|written)\b.*$", re.I | re.S)
_LEAD_STEP = re.compile(r"^(?:steps?\s+)?s[1-9]\d?\b(?:['’]s)?\s*[:\-–—→]?\s*", re.I)


def _example_name(item):
    """What of a claimed item the example writes after "sN: ", whole: the item before a bracketed aside, without what
    says where it came from ("from s1", "produced by step s1") or a step id it starts with ("rows (from load_csv /
    s2)": rows; 'ctx["objects"]["sofa"] from s2' keeps its subscripts); for an item that is only a step id before the
    aside, the aside's words ("s1 (license_prices)": license_prices); else "" (an item that is only "s1")."""
    for s in (re.split(r"(?:^|\s)[(\[{]", item, maxsplit=1)[0], re.sub(r"[()]", " ", item)):
        s = _LEAD_STEP.sub("", " ".join(_ATTRIBUTION.sub("", s).split())).strip(" :;,.-–—/")
        if s:
            return s
    return ""


def _words_cut(s, n=None):
    """s cut at a word's end to at most n characters (any, when None) and NAME_WORDS words, with no "…" (a model
    copies the example as it is); "" when its first word alone is longer: half a word would be copied as a name."""
    out = ""
    for tok in (s or "").split():
        more = (out + " " + tok) if out else tok
        if (n is not None and len(more) > n) or len(_WORD.findall(more)) > NAME_WORDS:
            break
        out = more
    return out.rstrip(" :;,.-–—/")


# (items quoted, characters of each), tried in turn for each example name until the line fits
_QUOTE_FITS = [(2, n) for n in (QUOTE_CHARS, 32, 24)] + [(1, n) for n in (QUOTE_CHARS, 32, 24, 16, 12)]
NAME_CUTS = (None, NAME_CHARS, 24, 16, 12)  # an example name too long for the line is cut to these, at a word's end
# Words of the example's name at most: "sN: <name> (failed)" copied into a reply would be an 8-word run of the tell
# line with 6 (echoed_note's extra refuses a reply that holds one, in every mode but a section's)
NAME_WORDS = 5
_WORD = re.compile(r"\w+", re.U)  # hints._WORD (check_overlap's words)


def claimed_line(ds, items, first=None, titles=None):
    """The line for the failed steps ds whose output the uses items claim, at most LINE_CHARS long: the items quoted
    (fewer and shorter until it fits), and the example, step first and marked, under first (the step it was claimed
    from; ds[0] when every one of ds had all the items claimed). The example's name is the first item's, whole;
    for an item that is only a step id ("uses: s1", 3 of the 108 lines of the smoke runs had "…" there), or one too
    long for the line, the failed step's title (titles: {sid: title}, Chimera's own words from the request's
    header), whole; then either cut at a word's end; never more than NAME_WORDS words, and never a "…": a model that
    copies the example would write "s1: … (failed)" into a target, which check() and the validator pass. On the
    smoke runs' 108 lines this changes those 3 alone ("s1: Draft outline and gather reference (failed)", s1's title
    cut at five words; the item's own name, cut at 32 characters, ended in "…" before)."""
    first = first or ds[0]
    title = (titles or {}).get(first) or ""
    whole = _example_name(items[0])
    whole_ones = [x for x in (whole, " ".join(title.split())) if x and len(_WORD.findall(x)) <= NAME_WORDS]
    names = list(dict.fromkeys(x for x in whole_ones + [_words_cut(x, m) for m in NAME_CUTS for x in (whole, title)]
                               if x))

    def line(k, n, name):
        quotes = ", ".join(_quote(i, n) for i in items[:k]) + (" and more" if len(items) > k else "")
        return CLAIMED_TELL.format(steps=_steps(ds), quotes=quotes, it="it" if len(items) == 1 else "them",
                                   first=first, name=name)

    for name in names:
        for k, n in _QUOTE_FITS:
            if k <= len(items) and len(line(k, n, name)) <= LINE_CHARS:
                return line(k, n, name)
    return line(1, 12, names[-1] if names else first)[:LINE_CHARS - 1] + "…"


def unlisted_line(missing):
    """The line for an assumed line of none while the steps missing failed."""
    return UNLISTED_TELL.format(steps=_steps(missing))
