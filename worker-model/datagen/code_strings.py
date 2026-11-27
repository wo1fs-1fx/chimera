"""Code a Blender piece keeps in strings that nothing runs (after the sixth smoke, Nov 10; DESIGN.md, "After the
sixth smoke"): a build_facts reason with a tell (blender_gate.build_facts, FACT_REASONS).

    found = check(code, sid)   # {"strings": [{"line", "lines", "other", "bpy", "stmts"}], "getsource": [line], ...}
    lines = tell(found, sid)   # teacher-only lines, at most hints.FAILURE_CHARS each

Chimera's Blender rule has every step write its own build_sN, and Chimera joins the steps' pieces into one script
itself. A plan that asks a step for its code "as a string variable", or a combine step that is to "concatenate the
three strings produced by steps s1, s2, and s3", draws pieces that do the work in strings instead: smoke6's
n-blender-0000-00 s4 c4 (U27, bad, a built example) rewrites s2's and s3's code from memory as string literals of 57,
32 and 8 lines stored in ctx["values"] and ctx["objects"], which nothing runs, so the joined script loses what those
steps do; its n-blender-0000-01 r1 s4 c0 (an export step, drop D13) rebuilds a script from the other steps' functions
with inspect.getsource and prints it. Every check passes such a piece: the strings run nowhere, so no run shows them,
and the scene the judge sees is the other steps'.

A string counts when it isn't a docstring, holds two lines or more, and parses as Python (textwrap.dedent first; an
f-string's fields read as names) with either another step's names in it (build_sM, SETTINGS_sM or a _sM_ helper, M
not the piece's own step) and two statements or more, or at least CODE_STMTS statements of which BPY_STMTS name bpy
(a script of its own in a string). A piece that calls inspect.getsource counts too when it names another step's
build_ or SETTINGS_ anywhere. A string doesn't count when the piece passes it to Python's own exec, eval or compile
(then it runs; re.compile and the like run nothing): the string itself, a name it is given to, a join, a sum or an
f-string of them, a key it is stored under, or a helper's parameter it is passed as (since the second checks, Nov 11:
before, any such call excused every string, whatever it ran).
Measured on every stored Blender try of smoke-smoke6 (DESIGN.md, "After the sixth smoke": U27 and D13 among them; no
docstring, f-string label or one-line expression counts). It is soft on a step a later one depends on
(task.SOFT_IF_USED: such a piece may still hand its own work on) and fails the piece otherwise; told whatever else
fails it, since it is read from the code. TELL_FORMS is the line's fixed wording (ours), for hints.echoed_note through
blender_gate.TELL_FORMS.
"""
from __future__ import annotations

import ast
import re
import textwrap

from datagen.hints import FAILURE_CHARS, NOTE_N

CODE_STMTS = 5  # statements a string of bpy code needs to count as a script of its own
BPY_STMTS = 3  # of them naming bpy
LINES_KEEP = 3  # lines a tell quotes
_STEP_NAME = re.compile(r"^(?:build_|SETTINGS_|_)s([1-9]\d?)(?:_|$)")
_FIELD = "_wm_field_"  # what an f-string's field reads as
TELL = ("the piece keeps {what} in strings at {where}, which nothing runs: Chimera puts every step's piece in one "
        "script by itself, so build_{sid} should do only what this step asks, as plain code")
TELL_FORMS = tuple(p.strip(" :,") for p in re.split(r"build_\{sid\}|\{\w+\}", TELL) if len(re.findall(r"\w+", p)) >= 5)
# What {what} says (tell): the other steps' names, else one of two fixed fillers, ours too. TELL_FILLED is the line
# cut only where the piece's own words go, with each filler in its place, for hints.echoed_note through
# blender_gate.TELL_FILLED, parts of NOTE_N words or more (the round's checks, Nov 10: TELL_FORMS, cut at every slot,
# left the fillers' runs with the words around them known to no check, "the piece keeps a script of bpy calls in
# strings at")
WHAT_OTHER = "other steps' code ({names})"
WHAT_BPY = "a script of bpy calls"
WHAT_SOURCE = "a script rebuilt from other steps' functions"
WHERE = ("line {n}", "lines {n} and {n}", "lines {n}, {n} and {n}", "lines {n}, {n}, {n} and more")  # tell()'s forms
TELL_FILLED = tuple(dict.fromkeys(
    p.strip(" :,()") for what in (WHAT_OTHER, WHAT_BPY, WHAT_SOURCE) for where in WHERE
    for p in re.split(r"build_\{sid\}|\{\w+\}", TELL.replace("{what}", what).replace("{where}", where))
    if len(re.findall(r"\w+", p)) >= NOTE_N and p.strip(" :,") not in TELL_FORMS))


def _docstrings(tree):
    """The ids of the module's, functions' and classes' docstring nodes."""
    out = set()
    for n in ast.walk(tree):
        if isinstance(n, (ast.Module, ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)) and n.body:
            first = n.body[0]
            if isinstance(first, ast.Expr) and isinstance(first.value, ast.Constant) and \
                    isinstance(first.value.value, str):
                out.add(id(first.value))
    return out


def _texts(tree):
    """[(line, text)] of every string literal but a docstring: a plain one, and an f-string with its fields as
    _FIELD (the parts of one inside another f-string are read as that one)."""
    skip = _docstrings(tree)
    inner = {id(v) for n in ast.walk(tree) if isinstance(n, ast.JoinedStr) for v in n.values}
    out = []
    for n in ast.walk(tree):
        if id(n) in skip or id(n) in inner:
            continue
        if isinstance(n, ast.Constant) and isinstance(n.value, str):
            out.append((n.lineno, n.value))
        elif isinstance(n, ast.JoinedStr):
            out.append((n.lineno, "".join(v.value if isinstance(v, ast.Constant) and isinstance(v.value, str)
                                          else _FIELD for v in n.values)))
    return out


def _text_of(n):
    """What _texts reads of a string node: a plain one's value, an f-string with its fields as _FIELD."""
    if isinstance(n, ast.Constant) and isinstance(n.value, str):
        return n.value
    if isinstance(n, ast.JoinedStr):
        return "".join(v.value if isinstance(v, ast.Constant) and isinstance(v.value, str) else _FIELD
                       for v in n.values)
    return None


def _names(tree):
    """Every name a tree uses or defines (Name ids, defs, attribute bases left out)."""
    out = set()
    for n in ast.walk(tree):
        if isinstance(n, ast.Name):
            out.add(n.id)
        elif isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            out.add(n.name)
    return out


def _bpy(node):
    """Whether a statement names bpy (bpy.data..., bpy.ops..., bpy.context...)."""
    return any(isinstance(x, ast.Name) and x.id == "bpy" for x in ast.walk(node))


def _others(names, sid):
    """The names of names that belong to another step than sid (build_sM, SETTINGS_sM, _sM_...)."""
    own = (sid or "")[1:]
    return sorted(n for n in names if (_STEP_NAME.match(n) or [None, own])[1] != own)


def _parse(text):
    try:
        return ast.parse(textwrap.dedent(text))
    except (SyntaxError, ValueError, RecursionError, MemoryError):
        return None


def _runs(tree, sources):
    """Whether Python's own exec, eval or compile is given what the nodes sources (code strings, getsource calls)
    hold: one of them, a name or a key it is bound to (through assignments, as often as they go on: a join, a sum, an
    f-string or a call made of them taints the result), or a helper's parameter it is passed as."""
    ids = {id(s) for s in sources}
    names, keys = set(), set()
    params = {f.name: [a.arg for a in f.args.args] for f in ast.walk(tree)
              if isinstance(f, (ast.FunctionDef, ast.AsyncFunctionDef))}

    def holds(expr):
        return expr is not None and any(
            id(x) in ids or (isinstance(x, ast.Name) and x.id in names) or
            (isinstance(x, (ast.Subscript, ast.Attribute)) and ast.unparse(x) in keys) for x in ast.walk(expr))
    for _ in range(12):
        before = (len(names), len(keys))
        for n in ast.walk(tree):
            if isinstance(n, (ast.Assign, ast.AnnAssign, ast.AugAssign, ast.For, ast.AsyncFor)) and \
                    holds(n.iter if isinstance(n, (ast.For, ast.AsyncFor)) else n.value):
                for tg in (n.targets if isinstance(n, ast.Assign) else [n.target]):
                    for x in ast.walk(tg):
                        if isinstance(x, ast.Name):
                            names.add(x.id)
                    if isinstance(tg, (ast.Subscript, ast.Attribute)):
                        keys.add(ast.unparse(tg))
            elif isinstance(n, ast.Call) and isinstance(n.func, ast.Name) and n.func.id in params:
                ps = params[n.func.id]
                for k, a in enumerate(n.args):
                    if k < len(ps) and holds(a):
                        names.add(ps[k])
                for kw in n.keywords:
                    if kw.arg in ps and holds(kw.value):
                        names.add(kw.arg)
            elif isinstance(n, ast.Call) and isinstance(n.func, ast.Attribute) and holds(n.func.value) and \
                    n.func.attr in ("append", "extend", "insert", "update", "setdefault"):
                keys.add(ast.unparse(n.func.value))  # a list or dict the strings go into
        if (len(names), len(keys)) == before:
            break
    return any(isinstance(n, ast.Call) and isinstance(n.func, ast.Name) and n.func.id in ("exec", "eval", "compile")
               and any(holds(a) for a in list(n.args) + [k.value for k in n.keywords]) for n in ast.walk(tree))


def check(code, sid) -> dict:
    """{"strings": [{"line", "lines", "stmts", "bpy", "other"}], "getsource": [line], "runs": bool, "reasons"}:
    the strings of a Blender piece of step sid that hold another step's code or a script of their own (the module's
    rule), the lines of its inspect.getsource calls when it names another step's build_ or SETTINGS_, whether it
    runs code it holds (exec, eval, compile given those strings or what getsource gave: _runs; then they don't
    count), and reasons ["code_in_strings"] or []."""
    out = {"strings": [], "getsource": [], "runs": False, "reasons": []}
    try:
        tree = ast.parse(code or "")
    except (SyntaxError, ValueError, RecursionError, MemoryError):
        return out
    calls = [n for n in ast.walk(tree) if isinstance(n, ast.Call)]
    called = {(n.func.id if isinstance(n.func, ast.Name) else n.func.attr if isinstance(n.func, ast.Attribute)
               else None) for n in calls}
    nodes = {}  # a found string's line and text -> its node, for _runs
    for n in ast.walk(tree):
        if isinstance(n, (ast.Constant, ast.JoinedStr)) and hasattr(n, "lineno"):
            nodes.setdefault(n.lineno, []).append(n)
    found = []
    for line, text in _texts(tree):
        if len([x for x in text.split("\n") if x.strip()]) < 2:
            continue
        t = _parse(text)
        if t is None:
            continue
        stmts = [s for s in ast.walk(t) if isinstance(s, ast.stmt)]
        other = _others(_names(t) - {_FIELD}, sid)
        with_bpy = sum(1 for s in stmts if _bpy(s) and not isinstance(s, (ast.Import, ast.ImportFrom)))
        if (other and len(stmts) >= 2) or (len(stmts) >= CODE_STMTS and with_bpy >= BPY_STMTS):
            found.append(({"line": line, "lines": len(text.split("\n")), "stmts": len(stmts), "bpy": with_bpy,
                           "other": other[:6]}, [n for n in nodes.get(line, []) if _text_of(n) == text]))
    out["strings"] = [row for row, _ in found]
    gets = []
    if "getsource" in called:
        words = _names(tree) | {w for _, s in _texts(tree) for w in re.findall(r"\b[A-Za-z_]\w*\b", s)}
        if [w for w in _others(words, sid) if w.startswith(("build_", "SETTINGS_"))]:
            gets = [n for n in calls if (getattr(n.func, "attr", None) or getattr(n.func, "id", None)) == "getsource"]
            out["getsource"] = sorted(n.lineno for n in gets)
    # Python's own exec, eval and compile only (re.compile or a node's eval() runs no code it holds: the round's
    # checks, Nov 10), and only when it is given what those strings or getsource hold (the second checks, Nov 11)
    out["runs"] = bool(found or gets) and _runs(tree, [n for _, srcs in found for n in srcs] + gets)
    if out["runs"]:
        out["strings"], out["getsource"] = [], []
    if out["strings"] or out["getsource"]:
        out["reasons"] = ["code_in_strings"]
    return out


def tell(found, sid) -> list:
    """The teacher-only line for check()'s finding ([] when there is none), at most FAILURE_CHARS long: where (its
    strings' lines, at most LINES_KEEP), and what they hold (the other steps' names, else a script of bpy calls, or
    a script rebuilt with inspect.getsource)."""
    if not found.get("reasons"):
        return []
    lines = [s["line"] for s in found["strings"]] + list(found.get("getsource") or [])
    lines = sorted(dict.fromkeys(lines))
    shown = lines[:LINES_KEEP]
    where = ("line %d" % lines[0] if len(lines) == 1 else
             "lines " + ", ".join(map(str, shown[:-1])) + " and %d" % shown[-1] if len(lines) <= LINES_KEEP else
             "lines " + ", ".join(map(str, shown)) + " and more")
    other = sorted({n for s in found["strings"] for n in s["other"]})
    if other:
        what = WHAT_OTHER.format(names=", ".join(other[:2]))
    elif found["strings"]:
        what = WHAT_BPY
    else:
        what = WHAT_SOURCE
    line = TELL.format(where=where, what=what, sid=sid)
    return [line if len(line) <= FAILURE_CHARS else line[:FAILURE_CHARS - 1] + "…"]
