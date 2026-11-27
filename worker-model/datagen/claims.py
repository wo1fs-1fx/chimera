"""What a Blender piece's own words claim about what it builds, read from its code (never run), for the checks that
hold the claim to what the run measured (after the sixth smoke, Nov 10; DESIGN.md, "After the sixth smoke"):

    aim_claims(code)          # the lights and cameras its comments say point down, along an axis or at something
    placeholder_words(text)   # the lines where it says its shape only stands in for the real thing

The sixth smoke's audit graded two lighting pieces bad whose comments claim the right direction while the rotation
under them gives another: n-blender-0000-01 r2 s4's two side spots, "# Point towards room centre" above
rotation_euler = (radians(90), 0, ±radians(90)), which face the walls (U12), and blender-0002-02 s3's softbox,
'"softbox_rotation": (math.radians(90), 0.0, 0.0),  # point down -Z', which shines along +Y (U29). The step asked
neither direction, so blender_gate.asked_aims (the step's words) had nothing to hold them to. And blender-0002-02 s1's
"curve forming the letters" was one closed 8-point loop its own docstring calls a "very simple placeholder that roughly
resembles the word" (U31).

The readers claim little on purpose:
- aim_claims: a comment on the line of a rotation, or a block of comment lines right above one (the next three
  statements, no blank line between), whose words say the thing points, aims, faces, looks or shines down (or -Z, or
  at the floor or the ground), along a signed world axis ("+X", "-Y"), at the origin, at a point "(0, 0, 0)", at the
  centre of the room or the scene, or at a thing it names ("the centre of the table" is the table's). Not one whose
  verb a negation comes before ("no need to aim", "not pointing down"), a hedged "down" ("slightly down", "a bit"),
  an axis the comment calls local or its own ("lights emit along their local -Z": a fact of Blender's, not a
  direction in the world), nor "away from". Since the round's checks (Nov 10), also not a "down" that runs on to a
  thing other than the floor or the ground ("look down at the logo"; but "straight down" and "directly down" stay
  claims whatever follows, since the second checks, Nov 11), and one with an angle right before or after its "down"
  ("aimed 18 degrees down", "pointing down at 25 degrees") is held to that tilt (its "angle", blender_gate.aim_z's
  bound, as the step's own angles are): a camera or a key light aims so 15 to 30 degrees below level; an angle
  elsewhere in the phrase is a rotation ("rotate 90 degrees to point down" claims down); nor an axis turned toward
  something, the look-at idiom ("point -Z at the sofa", "orient -Z toward the subject", "so that -Z points toward
  target"): -Z is the thing's own there, and what it is turned toward is read instead ("to face the origin" is the
  origin). The rotation is an assignment to X.rotation_euler (or
  rotation_quaternion, or a part of either), a "rotation" or "rot" key of a dict entry on the comment's line, or a
  rotation keyword of a call there. Its object is named by the code: the object X holds at that statement (made by
  bpy.data.objects.new, a literal or a SETTINGS_sN name, bpy.data.objects.get or [] of one, the latest binding of X
  before it, whatever it was given: a variable reused for a second light holds the second from then on, after
  light_add and the active object too; under the last name assigned to X.name since then); for a
  dict entry the words of its key ("softbox_rotation": softbox), for a call its name keyword or first string.
  Otherwise the words of X's own name, matched to the run's lights and cameras by blender_gate's words (unique best
  only). An object the piece gives a constraint (it may aim it after the rotation) is left out.
- placeholder_words: lines that say the shape stands in (placeholder, "roughly resembles", "rough outline", a
  simplified or approximated word, letters, shape or outline, "a real implementation would", "you would replace").

Nothing here judges: blender_gate holds what these read to what the run measured (aim_claim_faults,
placeholder_fault).
"""
from __future__ import annotations

import ast
import io
import math
import re
import tokenize

# A claim's verb, and what may stand between it and its direction (at most four words, none of them "from", "of",
# "about", "around" or "by": "emit from +Z" says where the light faces from, not where it shines). A tilt or an angle
# says only part of a direction ("tilt down, point right"), so it claims no "down". Nor "down", "along" or "up": a
# signed axis after them is read by nothing (_ALONG).
_VERB = r"\b(?:point(?!\s*(?:lights?|lamps?|clouds?)\b)|aim|fac|direct|shin|look|orient|emit|turn|rotat)\w*"
_GAP = r"(?:\s+(?!(?:from|of|about|around|by|down|along|up)\b)[\w'’-]+){0,4}?"
# A world axis with its sign ("+X", "-y", "−Z", "negative Z"), not after local, its, their or own
_SIGN = r"(?:[+\-‐-―−]\s?|(?:positive|negative)\s+)"
_AXIS = r"(?<![\w.])(?P<sign>" + _SIGN + r")(?P<axis>[xyzXYZ])\b(?![\w.(])(?:[\s-]*axis)?"
_LOCAL = re.compile(r"\b(?:local|its|their|own|object'?s|light'?s|lamp'?s|camera'?s|spot'?s)\s*(?:\w+\s+)?$", re.I)
# "down" that runs on to a place, a local axis or another direction ("down the corridor", "down its local -Z", "down
# +X", "down-and-inwards") is no claim that it points down, nor one that runs on to a thing other than the floor or
# the ground ("look down at the logo", "shine down onto the sofa": a camera or a key light 15 to 30 degrees below
# level aims so; the direction comes from the thing, as blender_gate's step reader reads it, so nothing is claimed),
# but "straight down" or "directly down" is one whatever follows it ("point straight down at the table": second
# checks, Nov 11)
_DOWN_BASE = (r"down(?:wards?)?\b(?!\s+(?:the|a|an)\s+(?:corridor|hall|road|path|street|track|aisle|line|axis|local|"
              r"own|negative|positive|[+\-‐-―−]))(?!\s+(?:its|their|local|own|negative|positive)\b)"
              r"(?!\s*[+\-‐-―−]\s?[xyXY]\b)"
              r"(?![\s‐-―-]+and[\s‐-―-]+(?:in|out|for|back|across|to)\w*)")
_DOWN_END = _DOWN_BASE + (r"(?!\s+(?:at|on|onto|to|toward|towards)\s+(?:the|a|an|this|that|its|their|it|them)\b"
                          r"(?!\s+(?:floor|ground)\b))")
# An angle right before the "down" ("aimed 18 degrees down") or right after it ("pointing down at 25 degrees") says
# how far below level it points, which a camera or a key light is (15 to 30 degrees): the claim is then held to that
# angle (blender_gate.aim_z's bound, as for the step's own angles), not to straight down. An angle elsewhere in the
# phrase is a rotation, and the "down" after it a claim as it stands ("rotate 90 degrees to point down": second
# checks, Nov 11; until then any angle in the phrase claimed nothing, which let a light turned up pass)
_ANGLE = r"\d+(?:\.\d+)?\s*[-‐‑]?\s*(?:°|º|deg(?:ree)?s?\b|rad(?:ian)?s?\b)"
_ANGLE_BEFORE = re.compile(r"(" + _ANGLE + r")\s*$", re.I)
_ANGLE_AFTER = re.compile(r"\s*(?:by\s+|at\s+)?(?:an?\s+angle\s+of\s+|about\s+|around\s+|roughly\s+|approximately\s+|"
                          r"some\s+)?(" + _ANGLE + ")", re.I)
# where a "down" phrase's direction starts: the "down" (with "straight" or "directly" before it), or "at the floor"
_DOWN_WORD = re.compile(r"\b(?:(?:straight|directly)\s+)?down(?:wards?)?\b|\b(?:at|to|toward|towards|onto)\s+the\s+"
                        r"(?:floor|ground)\b", re.I)
_DOWN = re.compile(_VERB + _GAP + r"\s+(?:(?:straight|directly)\s+" + _DOWN_BASE + "|" + _DOWN_END + ")|"
                   + _VERB + _GAP + r"\s+(?:at|to|toward|towards|onto)\s+the\s+(?:floor|ground)\b|"
                   r"\b(?:straight|directly)\s+" + _DOWN_BASE + r"|\bdown(?:wards?)?[\s-]+(?:point|aim|fac|shin|direct)\w*|"
                   r"(?:^|[\s(])[-‐-―−]\s?z\s*(?:=|is|means)\s*down\b", re.I)
_TOWARD = re.compile(_VERB + _GAP + r"\s+(?:at|to|toward|towards|onto)\s+", re.I)
_FACE = re.compile(r"\bfac(?:e|es|ing)\s+(?=(?:the\s+)?(?:cent(?:er|re)|origin|middle)\b)", re.I)
# A signed axis only after toward, towards, to or at ("look toward +Y"), or right after the verb ("points -Z"): "down
# the negative Y axis", "looking down +X" or "along the X axis" may say where it looks from as well as where it looks
_ALONG = re.compile(_VERB + _GAP + r"\s+(?:(?:toward|towards|to|at)\s+(?:the\s+)?)?(?=" + _SIGN + r"[xyzXYZ]\b)", re.I)
# ... unless the axis is the thing's own, turned toward something: the look-at idiom ("point -Z at the sofa", "orient
# -Z toward the subject", "points the -Z axis of the camera toward the target", "Orient -Z along that direction"),
# where -Z is the camera's or the light's own axis, not the world's down; what follows it (_TOWARD) says where it
# points. Also with its own verb between ("so that -Z points toward target", "so -Z faces the sofa": second checks,
# Nov 11)
_AIMED_AXIS = re.compile(r"\s*(?:of\s+(?:the\s+|its\s+|this\s+|that\s+)?(?:[\w'’-]+\s+){0,2}?)?"
                         r"(?:(?:(?:is|are)\s+)?(?:point|look|aim|shin|orient|turn|direct)\w*\s+"
                         r"(?:to|toward|towards|at|onto|along|in\s+the\s+direction)\b|(?:(?:is|are)\s+)?fac\w*\b|"
                         r"(?:to|toward|towards|at|onto|along|with|in\s+the\s+direction)\b)", re.I)
# A verb that leads what an infinitive aims at ("to face the origin", "to look at the sofa", "to shine on the logo"):
# what it is turned toward follows it (second checks, Nov 11: the verb was read as the thing)
_LEAD_VERB = re.compile(r"^(?:fac(?:e|es|ing)|look(?:s|ing)?|aim(?:s|ing)?|shin(?:e|es|ing)|point(?:s|ing)?|"
                        r"turn(?:s|ing)?|orient(?:s|ing)?|direct(?:s|ing)?)\s+(?:(?:at|on|onto|to|toward|towards)\s+|"
                        r"(?=(?:the|a|an|this|that)\s))", re.I)
# What the default does is no claim about this object ("Default camera points -Z; ...", "points down -Z by default")
_DEFAULT_BEFORE = re.compile(r"\bdefault\b[^;.]{0,25}$", re.I)
_DEFAULT_AFTER = re.compile(r"^[^;.]{0,25}\bby\s+default\b", re.I)
_CLAUSES = re.compile(r";|\.(?:\s|$)|\s[–—]\s|\s-\s|\|")
_POINT = re.compile(r"^\(\s*([-+−]?\d+(?:\.\d+)?)\s*,\s*([-+−]?\d+(?:\.\d+)?)\s*,\s*"
                    r"([-+−]?\d+(?:\.\d+)?)\s*\)")
_ORIGIN = re.compile(r"^(?:the\s+)?(?:world\s+|scene\s+)?origin\b", re.I)
_CENTRE = re.compile(r"^(?:the\s+)?(?:(?:room|scene|world|stage)(?:'s)?\s+)?(?:cent(?:er|re)|middle)\b"
                     r"(?P<of>\s+of\s+(?:the\s+)?(?:rooms?|scenes?|scenery|stages?|spaces?|sets?|setups?)\b)?",
                     re.I)  # whole words: "the centre of the spaceship" is the spaceship's (second checks, Nov 11)
_OF = re.compile(r"^of\s+", re.I)  # "the centre of the table": the table's middle, not the scene's
_THING = re.compile(r"^(?:the\s+)?(?:(?:main|central|middle)\s+)?([A-Za-z][\w-]*(?:\s+[A-Za-z][\w-]*)?)")
_NOT_THING = {"it", "them", "this", "that", "the", "a", "an", "target", "targets", "subject", "direction", "vector",
              "point", "position", "location", "angle", "degrees", "default", "camera", "cameras", "light", "lights",
              "scene", "object", "objects", "each", "every", "all", "both", "one", "its", "their", "x", "y", "z",
              "left", "right", "front", "back", "side", "sides", "up", "down", "inside", "outside", "inward",
              "inwards", "outward", "interior", "horizon", "sky", "viewer", "view", "screen", "frame", "given",
              "desired", "required", "correct", "proper", "right", "same", "zero", "rotation", "local", "world"}
_NEG = re.compile(r"\b(?:not|no|never|don'?t|doesn'?t|isn'?t|aren'?t|won'?t|without|instead\s+of|rather\s+than|"
                  r"no\s+need\s+to|need\s+not|avoid)\b[^.;!?]{0,30}$", re.I)
_AWAY = re.compile(r"\baway\s+from\b", re.I)
_HEDGED = re.compile(r"\bslight(?:ly)?\b|\ba (?:bit|little)\b|\bgentl\w*|\bpartly\b|\boptional", re.I)
_ROT_ATTR = ("rotation_euler", "rotation_quaternion", "rotation_axis_angle")
_ROT_KEY = re.compile(r"(?:^|_)(?:rot|rotation|rotations|euler|orientation)(?:_|$)", re.I)
_MAKE = ("new", "get")
_GENERIC = {"obj", "object", "ob", "light", "lamp", "data", "new", "the", "this", "cam", "camera", "node", "item",
            "spot", "area", "sun", "point"}


def _comments(code):
    """[(line, column, text)] of the code's comments (tokenize's), [] when it doesn't tokenize."""
    out = []
    try:
        for t in tokenize.generate_tokens(io.StringIO(code).readline):
            if t.type == tokenize.COMMENT:
                out.append((t.start[0], t.start[1], t.string.lstrip("#").strip()))
    except (tokenize.TokenError, IndentationError, SyntaxError):
        return []
    return out


def _f(x):
    return float(x.replace("−", "-"))


def _target(rest):
    """What the words after "at", "toward" and the like name: ("origin", None), ("point", [x, y, z]), ("centre",
    None), ("thing", words) or None."""
    rest = rest.strip(" `\"'")
    lead = _LEAD_VERB.match(rest)
    if lead:
        rest = rest[lead.end():].strip(" `\"'")
    m = _POINT.match(rest)
    if m:
        return "point", [_f(m.group(k)) for k in (1, 2, 3)]
    if _ORIGIN.match(rest):
        p = _POINT.match(rest[_ORIGIN.match(rest).end():].strip(" :"))
        return ("point", [_f(p.group(k)) for k in (1, 2, 3)]) if p else ("origin", None)
    m = _CENTRE.match(rest)
    if m:
        after = rest[m.end():].strip(" ,:")
        of = _OF.match(after) if not m.group("of") else None
        if of:  # the middle of a thing the words name ("aim at the center of the table"), else nothing
            got = _target(after[of.end():])
            return got if got and got[0] == "thing" else None
        p = _POINT.match(after)
        return ("point", [_f(p.group(k)) for k in (1, 2, 3)]) if p else ("centre", None)
    m = _THING.match(rest)
    if not m:
        return None
    words = [w.lower() for w in m.group(1).split()]
    if words and words[0] in _NOT_THING:
        return None
    words = [w for w in words if w not in _NOT_THING and len(w) >= 3]
    return ("thing", words) if words else None


def claim_of(text):
    """What a comment (or a clause of a step's words) says the thing points at, from its first clause that says
    something certain: {"claim": "down" | "axis" | "toward", "axis": [x, y, z] (axis), "angle": the degrees below
    level a "down" gives (only when it gives one), "to": "origin" | "point" | "centre" | "thing", "point", "words",
    "phrase", "at": where its verb starts in text}, or None. A clause says
    nothing certain with a negation before its verb, "away from", a hedged "down", a local axis, or a direction it
    gives the default ("Default camera points -Z", "points down -Z by default"); "point light" is a noun."""
    if not text or _AWAY.search(text):
        return None
    start = 0
    for m in list(_CLAUSES.finditer(text)) + [None]:
        end = m.start() if m else len(text)
        got = _clause_claim(text[start:end])
        if got is not None:
            got["at"] += start
            return got
        start = m.end() if m else end
    return None


def _generic(clause, m):
    return bool(_DEFAULT_BEFORE.search(clause[:m.start()]) or _DEFAULT_AFTER.search(clause[m.end():]))


def _degrees(angle):
    """An _ANGLE's size in degrees."""
    x = float(re.match(r"\d+(?:\.\d+)?", angle).group(0))
    return round(math.degrees(x), 1) if re.search(r"rad", angle, re.I) else x


def _tilt(text, m):
    """The angle below level a "down" phrase m gives (_ANGLE_BEFORE right before its "down", else _ANGLE_AFTER right
    after it), in degrees, or None."""
    d = _DOWN_WORD.search(text, m.start(), m.end())
    a = _ANGLE_BEFORE.search(text[m.start():d.start()]) if d else None
    a = a or _ANGLE_AFTER.match(text, m.end())
    return _degrees(a.group(1)) if a else None


def _clause_claim(text):
    for m in _DOWN.finditer(text):
        if _NEG.search(text[:m.start()]) or _HEDGED.search(text[max(0, m.start() - 20):m.end() + 20]) or \
                _generic(text, m):
            continue
        out = {"claim": "down", "phrase": text[m.start():m.end()][:80], "at": m.start()}
        tilt = _tilt(text, m)
        if tilt is not None:
            if not 0 < tilt <= 90:  # over 90 degrees below level, or none: nothing certain
                continue
            out["angle"] = tilt
        return out
    for m in _ALONG.finditer(text):
        a = re.compile(_AXIS).match(text, m.end())
        if not a or _NEG.search(text[:m.start()]) or _LOCAL.search(text[:a.start()]) or _generic(text, a) or \
                _AIMED_AXIS.match(text, a.end()):
            continue
        sign = -1.0 if re.match(r"[-‐-―−]|negative", a.group("sign").strip(), re.I) else 1.0
        axis = [0.0, 0.0, 0.0]
        axis["xyz".index(a.group("axis").lower())] = sign
        if axis == [0.0, 0.0, -1.0]:
            return {"claim": "down", "phrase": text[m.start():a.end()][:80], "at": m.start()}
        return {"claim": "axis", "axis": axis, "phrase": text[m.start():a.end()][:80], "at": m.start()}
    for rx in (_TOWARD, _FACE):
        for m in rx.finditer(text):
            if _NEG.search(text[:m.start()]) or _generic(text, m):
                continue
            got = _target(text[m.end():m.end() + 80])
            if got is None:
                continue
            out = {"claim": "toward", "to": got[0], "phrase": text[m.start():m.end() + 30][:80], "at": m.start()}
            if got[0] == "point":
                out["point"] = got[1]
            elif got[0] == "thing":
                out["words"] = got[1]
            return out
    return None


def _settings(tree):
    """{SETTINGS_sN name: {key: literal value}} of the piece's module-level SETTINGS dicts."""
    out = {}
    for n in tree.body:
        if isinstance(n, ast.Assign) and len(n.targets) == 1 and isinstance(n.targets[0], ast.Name) and \
                n.targets[0].id.startswith("SETTINGS") and isinstance(n.value, ast.Dict):
            d = {}
            for k, v in zip(n.value.keys, n.value.values):
                if isinstance(k, ast.Constant) and isinstance(k.value, str) and isinstance(v, ast.Constant):
                    d[k.value] = v.value
            out[n.targets[0].id] = d
    return out


def _literal(node, settings):
    """A name the code gives as a string: a literal, or SETTINGS_sN["key"] (or .get("key")) of a literal; else None."""
    if isinstance(node, ast.Constant) and isinstance(node.value, str):
        return node.value
    if isinstance(node, ast.Subscript) and isinstance(node.value, ast.Name) and node.value.id in settings:
        k = node.slice
        if isinstance(k, ast.Constant) and isinstance(k.value, str):
            v = settings[node.value.id].get(k.value)
            return v if isinstance(v, str) else None
    if isinstance(node, ast.Call) and isinstance(node.func, ast.Attribute) and node.func.attr == "get" and \
            isinstance(node.func.value, ast.Name) and node.func.value.id in settings and node.args:
        return _literal(ast.Subscript(value=node.func.value, slice=node.args[0]), settings)
    return None


def _dotted(node):
    parts = []
    while isinstance(node, ast.Attribute):
        parts.append(node.attr)
        node = node.value
    if isinstance(node, ast.Name):
        parts.append(node.id)
        return ".".join(reversed(parts))
    return ""


def _made_name(value, settings):
    """The name an expression makes or fetches an object by: bpy.data.objects.new(name, ...) (or name=),
    bpy.data.objects.get(name), bpy.data.objects[name]."""
    if isinstance(value, ast.Call) and isinstance(value.func, ast.Attribute) and value.func.attr in _MAKE and \
            _dotted(value.func.value).endswith("data.objects"):
        arg = value.args[0] if value.args else next((k.value for k in value.keywords if k.arg == "name"), None)
        return _literal(arg, settings) if arg is not None else None
    if isinstance(value, ast.Subscript) and _dotted(value.value).endswith("data.objects"):
        return _literal(value.slice, settings)
    return None


def _bound_names(node):
    """The variables a statement binds by assignment (=, an annotated one, a for loop's or a with's target, :=),
    each with the value it is given (None when that can't be told: a loop's item, an unpacked part)."""
    out = []

    def targets(t, value):
        if isinstance(t, ast.Name):
            out.append((t.id, value))
        elif isinstance(t, (ast.Tuple, ast.List)):
            for e in t.elts:
                targets(e.value if isinstance(e, ast.Starred) else e, None)
    if isinstance(node, ast.Assign):
        for t in node.targets:
            targets(t, node.value)
    elif isinstance(node, ast.AnnAssign) and node.value is not None:
        targets(node.target, node.value)
    elif isinstance(node, (ast.For, ast.AsyncFor)):
        targets(node.target, None)
    elif isinstance(node, (ast.With, ast.AsyncWith)):
        for item in node.items:
            if item.optional_vars is not None:
                targets(item.optional_vars, None)
    elif isinstance(node, ast.NamedExpr):
        targets(node.target, node.value)
    return out


class _Scope:
    """A function's (or the module's) names: what each variable is bound to and its .name assignments, by line
    (name_at), and the variables given a constraint."""

    def __init__(self, body, settings):
        self.binds, self.constrained = {}, set()  # var -> [(line, "made" | "other" | "rename", name or None)]
        for n in body:
            for x in ast.walk(n):
                # every binding of a variable counts, the made ones with their name and the rest ("other": the
                # active object, a helper's return, a loop's item) with none, so a variable reused for a second
                # light holds that light from then on however it was got (second checks, Nov 11: only made ones
                # counted, so after light_add and active_object every rename was the scope's last)
                for var, value in _bound_names(x):
                    got = _made_name(value, settings) if value is not None else None
                    self.binds.setdefault(var, []).append((x.lineno, "made" if got else "other", got))
                if isinstance(x, ast.Assign):
                    for t in x.targets:
                        if isinstance(t, ast.Attribute) and t.attr == "name" and isinstance(t.value, ast.Name):
                            got = _literal(x.value, settings)
                            if got:
                                self.binds.setdefault(t.value.id, []).append((x.lineno, "rename", got))
                if isinstance(x, ast.Call) and isinstance(x.func, ast.Attribute) and x.func.attr == "new" and \
                        isinstance(x.func.value, ast.Attribute) and x.func.value.attr == "constraints" and \
                        isinstance(x.func.value.value, ast.Name):
                    self.constrained.add(x.func.value.value.id)

    def name_at(self, var, line):
        """The name of the object var holds at a statement on line: of the latest binding of var before it (a
        variable reused for a second light holds the second one from then on: obj = ...new("Key"), later obj =
        ...new("Ceiling"), or light = bpy.context.active_object twice), the last name given to var.name before var
        is bound again, else the name it was made or fetched by (None for a binding that names none: the active
        object, a helper's return); with no binding before it (a parameter, a global), the last name given to
        var.name before its first binding; None when the scope gives var no name."""
        binds = sorted(self.binds.get(var) or (), key=lambda b: b[0])
        held = [b for b in binds if b[1] != "rename"]
        before = [b for b in held if b[0] <= line]
        start = before[-1][0] if before else 0
        end = next((b[0] for b in held if b[0] > start), None)
        renames = [b for b in binds if b[1] == "rename" and b[0] > start and (end is None or b[0] < end)]
        if renames:
            return renames[-1][2]
        return before[-1][2] if before else None


def _rot_target(node):
    """The variable (a Name) whose rotation a statement sets, or None."""
    targets = node.targets if isinstance(node, ast.Assign) else [node.target] if \
        isinstance(node, (ast.AugAssign, ast.AnnAssign)) else []
    for t in targets:
        while isinstance(t, (ast.Subscript, ast.Attribute)) and not (isinstance(t, ast.Attribute) and
                                                                      t.attr in _ROT_ATTR):
            t = t.value
        if isinstance(t, ast.Attribute) and t.attr in _ROT_ATTR and isinstance(t.value, ast.Name):
            return t.value.id
    return None


def _words(name):
    return [w.lower() for w in re.split(r"[\W_]+|(?<=[a-z])(?=[A-Z])", name or "") if len(w) >= 3]


def aim_claims(code):
    """The lights' and cameras' directions the piece's own comments claim (claim_of), each tied to the object whose
    rotation the comment is about: [{"line", "claim", ..., "name": an exact object name or None, "name_words": words
    of its name to match by when the name isn't known, "via": "made" | "words" | "key" | "call"}] (the claim's own
    "words" are its target's). [] when the code doesn't parse."""
    try:
        tree = ast.parse(code or "")
    except SyntaxError:
        return []
    settings = _settings(tree)
    lines = (code or "").split("\n")
    funcs = [n for n in ast.walk(tree) if isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef))]
    scopes = {id(f): _Scope(f.body, settings) for f in funcs}
    module = _Scope(tree.body, settings)
    stmts = sorted((n for n in ast.walk(tree) if isinstance(n, ast.stmt) and not isinstance(
        n, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef, ast.If, ast.For, ast.While, ast.With, ast.Try))),
        key=lambda n: (n.lineno, n.col_offset))

    def scope_of(line):
        inside = [f for f in funcs if f.lineno <= line <= (f.end_lineno or f.lineno)]
        return scopes[id(max(inside, key=lambda f: f.lineno))] if inside else module

    def at(line):
        return [s for s in stmts if s.lineno <= line <= (s.end_lineno or s.lineno)]

    def after(line):
        """The next three statements after a comment block that ends at line, with no blank line on the way."""
        out = []
        for s in stmts:
            if s.lineno <= line:
                continue
            gap = lines[line:s.lineno - 1]
            if any(not g.strip() for g in gap) or len(out) >= 3:
                break
            if all(g.strip().startswith("#") or not g.strip() for g in gap) or out:
                out.append(s)
                line = s.end_lineno or s.lineno
        return out
    out, seen = [], set()
    comments = _comments(code)
    full = {ln for ln, col, _ in comments if not lines[ln - 1][:col].strip()}
    for ln, col, text in comments:
        claim = claim_of(text)
        if claim is None:
            continue
        own = ln not in full
        if own:
            cands = at(ln)
        else:
            end = ln
            while end + 1 in full:
                end += 1
            cands = after(end)
        hit = None
        for s in cands:
            var = _rot_target(s)
            if var:
                sc = scope_of(s.lineno)
                if var in sc.constrained:
                    hit = "skip"
                    break
                name = sc.name_at(var, s.lineno) or (module.name_at(var, s.lineno) if sc is not module else None)
                hit = {"name": name, "via": "made"} if name else {"name_words": [w for w in _words(var)
                                                                                  if w not in _GENERIC],
                                                                   "via": "words"}
                break
            if own:
                got = _entry(s, ln, lines, settings)
                if got:
                    hit = got
                    break
        if not hit or hit == "skip" or not (hit.get("name") or hit.get("name_words")):
            continue
        key = (hit.get("name"), tuple(hit.get("name_words") or ()), claim["claim"])
        if key in seen:
            continue
        seen.add(key)
        out.append(dict(claim, line=ln, **hit))
    return out


def _entry(stmt, line, lines, settings):
    """A rotation given on a comment's own line inside a statement: a dict entry whose key says rotation
    ("softbox_rotation": ...: {"name_words": ["softbox"], "via": "key"}), or a call's rotation keyword (its name keyword
    or first string: {"name", "via": "call"})."""
    for x in ast.walk(stmt):
        if isinstance(x, ast.Dict):
            for k, v in zip(x.keys, x.values):
                if isinstance(k, ast.Constant) and isinstance(k.value, str) and _ROT_KEY.search(k.value) and \
                        k.lineno <= line <= (v.end_lineno or v.lineno):
                    words = [w for w in _words(_ROT_KEY.sub(" ", k.value)) if w not in _GENERIC]
                    return {"name_words": words, "via": "key"} if words else None
        if isinstance(x, ast.Call):
            for kw in x.keywords:
                if kw.arg and _ROT_KEY.search(kw.arg) and kw.value.lineno <= line <= (kw.value.end_lineno or
                                                                                     kw.value.lineno):
                    arg = next((k.value for k in x.keywords if k.arg == "name"), None)
                    if arg is None and x.args:
                        arg = x.args[0]
                    name = _literal(arg, settings) if arg is not None else None
                    return {"name": name, "via": "call"} if name else None
    return None


# ---------------------------------------------------------------- placeholder lettering

_SHAPE = (r"(?:word|words|letters?|lettering|text|shape|shapes|outline|glyphs?|logo|typograph\w*|curve|spline|"
          r"splines|points|path)")
_PLACEHOLDER = re.compile(r"\bplace[\s-]?holders?\b(?=[^\n]*\b" + _SHAPE + r"\b)|"
                          r"\b" + _SHAPE + r"\b[^\n]*\bplace[\s-]?holders?\b|\broughly\s+resembl\w*|\brough\s+(?:outline|shape|sketch)\b|"
                          r"\b(?:simplif(?:y|ied|ies)|approximat(?:e|es|ed|ing))\s+(?:\w+\s+){0,2}?"
                          r"(?:word|words|letters?|lettering|text|shape|outline|glyphs?|logo|typograph\w*)\b|"
                          r"\b(?:approximat(?:es|ing)|resembl(?:es|ing))\s+(?:the\s+)?(?:word\s+)?[\"'“‘`]|"
                          r"\breal\s+implementation\b|\byou\s+would\s+replace\b|\bwould\s+replace\s+this\b", re.I)


def placeholder_words(text):
    """The lines of text (a piece's code, its handoff included) that say its shape only stands in for the real one
    (_PLACEHOLDER), at most 3, cut to 120 characters."""
    out = []
    for line in (text or "").split("\n"):
        if _PLACEHOLDER.search(line):
            out.append(line.strip()[:120])
            if len(out) >= 3:
                break
    return out
