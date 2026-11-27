"""datagen/code_strings.py (after the sixth smoke, Nov 10): code a Blender piece keeps in strings that nothing runs, a
build_facts reason (code_in_strings) with a tell. The pieces are shaped like smoke6's U27 (a combine step rewriting
the other steps' code as string literals) and drop D13 (an export step rebuilding a script with inspect.getsource),
and the strings no check may count (docstrings, labels, a driver's expression, a one-line snippet, code the piece runs
with exec). Every piece here is Claude-written test text and carries the fixture mark."""
import os
import shutil
import tempfile
import unittest

from tests import _paths  # noqa: F401
from tests import datagen_fakes as F
from datagen import blender_gate as BG
from datagen import chimera as C
from datagen import code_strings as CS
from datagen import hints as H
from datagen import task as T
from runner import mock_ollama
from tools import blender_check

MARK = mock_ollama.MARK


def piece(sid, body, top=""):
    return (f"{MARK}\nimport bpy\n{top}\nSETTINGS_{sid} = {{}}\n\n\ndef build_{sid}(ctx):\n{body}\n\n"
            f"if __name__ == \"__main__\":\n    build_{sid}({{\"scene\": bpy.context.scene, "
            f"\"collection\": bpy.context.scene.collection, \"objects\": {{}}, \"values\": {{}}}})\n")


# U27's shape: s2's and s3's code written out again as strings, stored in ctx, never run
REWRITTEN = piece("s4", '''    """Combine the steps' scripts into one."""
    s2_code = """
import bpy
mesh = bpy.data.meshes.new("chimera_island")
obj = bpy.data.objects.new("chimera_island", mesh)
bpy.context.scene.collection.objects.link(obj)
obj.scale = (1.2, 0.45, 0.46)
mat = bpy.data.materials.new("chimera_oak")
obj.data.materials.append(mat)
"""
    s3_code = """
import bpy
light = bpy.data.lights.new("chimera_key", type="AREA")
key = bpy.data.objects.new("chimera_key", light)
bpy.context.scene.collection.objects.link(key)
key.location = (0, 0, 5)
"""
    ctx["values"]["s2_script"] = s2_code
    ctx["objects"]["s3_script"] = s3_code''')
# Another step's names in a string: a runner that calls the other steps' builds (D13's)
RUNNER = piece("s4", '''    runner = """
if __name__ == "__main__":
    build_s1(ctx)
    build_s2(ctx)
"""
    print(runner)''')
# D13's shape: a script rebuilt from the other steps' functions
GETSOURCE = piece("s4", '''    parts = []
    for name in ["build_s1", "build_s2", "build_s3"]:
        func = globals().get(name)
        if func is not None:
            parts.append(inspect.getsource(func))
    print("\\n".join(parts))''', top="import inspect\n")
# What must not count
FINE = [
    piece("s2", '''    """Build the island.

    It is 2.4 m long and sits at the origin; bpy.data.meshes holds its mesh.
    """
    mesh = bpy.data.meshes.new("chimera_island")'''),  # a docstring, however it reads
    piece("s2", '''    obj = bpy.data.objects.new("chimera_island", None)
    obj["note"] = f"made by build_s2 for {ctx['scene'].name}"
    fc = obj.driver_add("location", 2)
    fc.driver.expression = "frame / 24"'''),  # a label, a driver's one-line expression
    piece("s2", '''    snippet = "bpy.ops.mesh.primitive_cube_add(size=1)"
    print("chimera: building", snippet)'''),  # one line: no script
    piece("s2", '''    code = """
import bpy
bpy.data.objects.new("chimera_a", None)
bpy.data.objects.new("chimera_b", None)
bpy.data.objects.new("chimera_c", None)
bpy.data.objects.new("chimera_d", None)
"""
    exec(compile(code, "<s2>", "exec"))'''),  # the piece runs it
    piece("s2", '''    text = """
Usage notes for the island:
- 2.4 m long
- oak top
"""
    print(text)'''),  # prose in a string
    piece("s4", '''    names = ["build_s1", "build_s2"]
    print("joined after", ", ".join(names))'''),  # other steps' names, but no code
]


class ReadingTests(unittest.TestCase):
    def test_the_audit_shapes_count(self):
        r = CS.check(REWRITTEN, "s4")
        self.assertEqual(r["reasons"], ["code_in_strings"])
        self.assertEqual([(s["line"], s["other"]) for s in r["strings"]], [(9, []), (18, [])])
        self.assertTrue(all(s["stmts"] >= CS.CODE_STMTS and s["bpy"] >= CS.BPY_STMTS for s in r["strings"]))
        r = CS.check(RUNNER, "s4")
        self.assertEqual((r["reasons"], r["strings"][0]["other"]), (["code_in_strings"], ["build_s1", "build_s2"]))
        r = CS.check(GETSOURCE, "s4")
        self.assertEqual((r["reasons"], r["strings"], r["getsource"]), (["code_in_strings"], [], [13]))

    def test_only_pythons_own_exec_runs_what_it_holds(self):
        """The round's checks (Nov 10): re.compile, or a node's eval(), runs no code the piece keeps in strings; only
        Python's own exec, eval or compile does."""
        for call in ('    _pat = re.compile(r"chimera_.*")', "    x = node.eval()", "    y = mod.compile(s2_code)"):
            code = REWRITTEN.replace('    """Combine the steps\' scripts into one."""\n',
                                     '    """Combine the steps\' scripts into one."""\n' + call + "\n")
            r = CS.check(code, "s4")
            self.assertEqual((r["reasons"], r["runs"]), (["code_in_strings"], False), call)
        for call in ("    exec(s2_code)", '    eval(compile(s3_code, "<s3>", "exec"))'):
            code = REWRITTEN.replace('    """Combine the steps\' scripts into one."""\n',
                                     '    """Combine the steps\' scripts into one."""\n' + call + "\n")
            r = CS.check(code, "s4")
            self.assertEqual((r["reasons"], r["runs"]), ([], True), call)

    def test_exec_excuses_only_what_it_is_given(self):
        """The second checks (Nov 11): exec, eval or compile of something else (a settings expression, a one-line
        string) runs none of the piece's code strings, so they still count; given the strings themselves, a join of
        them, a key they are stored under, a loop over them or a helper's parameter, it runs them."""
        head = '    """Combine the steps\' scripts into one."""\n'
        for call in ('    angle = eval(str(SETTINGS_s4.get("angle_expr", "45")))', '    exec("x = 1")',
                     '    _f = compile("2 * 3", "<expr>", "eval")'):
            r = CS.check(REWRITTEN.replace(head, head + call + "\n"), "s4")
            self.assertEqual((r["reasons"], r["runs"]), (["code_in_strings"], False), call)
        for call in ('    exec("\\n".join([s2_code, s3_code]))', '    exec(ctx["values"]["s2_script"])',
                     "    for code in (s2_code, s3_code):\n        exec(code)",
                     "    _s4_run(s3_code)"):
            body = REWRITTEN + "\n" + call + "\n"
            if "_s4_run" in call:
                body = body.replace("def build_s4", "def _s4_run(src):\n    exec(src)\n\n\ndef build_s4")
            r = CS.check(body, "s4")
            self.assertEqual((r["reasons"], r["runs"]), ([], True), call)

    def test_what_isnt_a_script_in_a_string(self):
        for code in FINE:
            self.assertEqual(CS.check(code, code.split("def build_")[1][:2])["reasons"], [], code)
        # its own step's names in a short snippet aren't another step's, and code that doesn't parse is no code
        own = piece("s4", '    s = """\nbuild_s4(ctx)\nSETTINGS_s4["a"] = 1\n"""\n    print(s)')
        self.assertEqual(CS.check(own, "s4")["reasons"], [])
        self.assertEqual(CS.check(piece("s4", '    s = """\nbuild_s1(ctx\n"""'), "s4")["reasons"], [])
        self.assertEqual(CS.check("def broken(:\n", "s4")["reasons"], [])
        # getsource of the piece's own helper only: no other step's names anywhere
        mine = piece("s2", "    print(inspect.getsource(_s2_make))", top="import inspect\n\n\ndef _s2_make():\n"
                                                                             "    return None\n")
        self.assertEqual(CS.check(mine, "s2")["reasons"], [])

    def test_the_tell(self):
        (line,) = CS.tell(CS.check(REWRITTEN, "s4"), "s4")
        self.assertEqual(line, "the piece keeps a script of bpy calls in strings at lines 9 and 18, which nothing "
                               "runs: Chimera puts every step's piece in one script by itself, so build_s4 should do "
                               "only what this step asks, as plain code")
        (line,) = CS.tell(CS.check(GETSOURCE, "s4"), "s4")
        self.assertIn("a script rebuilt from other steps' functions in strings at line 13", line)
        (line,) = CS.tell(CS.check(RUNNER, "s4"), "s4")
        self.assertIn("other steps' code (build_s1, build_s2) in strings at line", line)
        many = {"reasons": ["code_in_strings"], "getsource": [],
                "strings": [{"line": k, "other": ["SETTINGS_s%d" % k]} for k in range(1, 6)]}
        (line,) = CS.tell(many, "s6")
        self.assertIn("at lines 1, 2, 3 and more", line)
        self.assertLessEqual(len(line), H.FAILURE_CHARS)
        self.assertEqual(CS.tell({"reasons": []}, "s4"), [])

    def test_its_wording_is_ours_registered_and_not_chimeras(self):
        from contract import texts
        chimeras = [v for v in vars(texts).values() if isinstance(v, str) and len(v) > 40]
        chimeras += [texts.fill(texts.MODE_BLENDER, sid="s%d" % k) for k in range(1, 9)]
        self.assertTrue(CS.TELL_FORMS)
        for form in CS.TELL_FORMS:
            self.assertIn(form, BG.TELL_FORMS)
            self.assertEqual(H.echoed_note("x = 1\n# " + form.upper() + "\n" + MARK), "failure_line", form)
            n, sh = H._shingles(form)
            for text in chimeras:
                self.assertFalse(H.runs(text, n) & sh, (form, text[:60]))
            self.assertEqual(H.versions_named(form), set())
        # a combine step that does only its own work, as the line asks, repeats none of it
        own = piece("s4", '    scene = ctx["scene"]\n    scene.render.engine = "CYCLES"  # the one setting this step '
                          'adds\n    print("s4: the other steps\' pieces are joined by Chimera")')
        self.assertIsNone(H.echoed_note(own + MARK))

    def test_a_gate_reason_soft_only_where_a_later_step_depends(self):
        self.assertIn("code_in_strings", BG.FACT_REASONS)
        self.assertIn("code_in_strings", BG.SOFT_GATE)
        self.assertEqual(BG._hard(["code_in_strings"]), [])  # it goes on to the joined run
        self.assertTrue(T.soft(["code_in_strings"], used=True))
        self.assertFalse(T.soft(["code_in_strings"]))
        self.assertEqual(T._blender_stage(["code_in_strings"]), "alone")
        self.assertIn("code_in_strings", T.fault_keys({"reasons": [], "gate": {"facts": {"reasons":
                                                                                        ["code_in_strings"]}}}))


PLAN = {"title": "Kitchen", "kind": "blender", "summary": "A kitchen. " + MARK, "steps": [
    {"id": "s1", "title": "Island", "kind": "blender", "depends_on": [],
     "instructions": "Make the island chimera_island; register it as ctx['objects']['island']. " + MARK},
    {"id": "s2", "title": "Combine", "kind": "blender", "depends_on": ["s1"],
     "instructions": "Concatenate the strings produced by s1 into one script. " + MARK}]}


class BuildFactsTests(unittest.TestCase):
    """Through blender_gate.build_facts with Chimera's own verdict: told and a reason, whatever else the piece does."""

    @classmethod
    def setUpClass(cls):
        if not F.HAVE_CHIMERA:
            raise unittest.SkipTest("needs Go to build Chimera, or CHIMERA_BIN")
        cls.tmp = tempfile.mkdtemp(prefix="test-datagen-code-strings-", dir=blender_check.scratch_root())
        cls.ch = C.Chimera(F.build_chimera(cls.tmp))

    @classmethod
    def tearDownClass(cls):
        shutil.rmtree(cls.tmp, ignore_errors=True)

    def facts(self, code):
        text = (f"```python\n{code}```\n\n```handoff\nprovides: none\nuses: island from s1\nassumed: none\n```\n")
        v = self.ch.validate([{"text": text, "mode": "blender", "sid": "s2", "deps": ["s1"], "lone": False,
                               "step": PLAN["steps"][1]}])[0]
        self.assertTrue(v.get("form_ok"), v.get("issues"))
        return BG.build_facts(PLAN, 1, v["code"], v, {})

    def test_build_facts_reads_it(self):
        f = self.facts(REWRITTEN.replace("s4", "s2"))
        # (its provides line names none of the two ctx keys it writes: Chimera's provides_missing warning too)
        self.assertEqual(f["reasons"], ["validator_warning:provides_missing", "code_in_strings"])
        self.assertEqual(f["tell"][-1:], CS.tell(CS.check(REWRITTEN.replace("s4", "s2"), "s2"), "s2"))
        self.assertEqual([s["line"] for s in f["code_strings"]["strings"]], [9, 18])
        f = self.facts(FINE[1])
        self.assertEqual((f["reasons"], f["code_strings"]), ([], {"strings": [], "getsource": []}))


if __name__ == "__main__":
    unittest.main()
