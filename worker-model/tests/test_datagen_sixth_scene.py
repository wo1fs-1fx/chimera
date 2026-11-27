"""After the sixth smoke (Nov 10), the scene half of the quality round, without Blender: what a piece's own comments
claim a light or camera points at (datagen/claims.aim_claims) and the step's words other than "down"
(blender_gate.asked_targets), held to the measured direction (claim_states, target_states: aim_claim, aim_mismatch);
a texture node with no image feeding the world or a material (texture_faults: empty_texture); placeholder letters
(placeholder_fault: placeholder_text); the step's own sizes on the joined run after a values step's guess
(values_size); and a relation read for sure, behind or beside (nested, gated now) and above or under
(geometry.stacked_wrong: relation_mismatch). Each catches its audit example's shape (U12, U29, U06, U31, U22, U01), the
readers leave what they can't be sure of alone, the reasons are soft where they should be, and the wordings are ours,
registered with the echo check and never Chimera's. The real-Blender half is tests/test_datagen_blender.py's
SixthSmokeTests.

Every piece here is Claude-written test text and carries the fixture mark, never training data. Under a second.
"""
# test fixture, never training data
import re
import unittest

from tests import _paths  # noqa: F401
from contract import texts
from datagen import blender_gate as BG
from datagen import claims as CL
from datagen import geometry as GEO
from datagen import hints as H
from datagen import report as RP
from datagen import task as T
from runner import mock_ollama

MARK = mock_ollama.MARK


def step(instructions, title="Step", depends_on=(), sid=None):
    return {"id": sid or "x", "title": title, "kind": "blender", "instructions": instructions,
            "depends_on": list(depends_on)}


def plan_of(*steps):
    out = []
    for k, (title, words, deps) in enumerate(steps):
        out.append({"id": "s%d" % (k + 1), "title": title, "kind": "blender", "instructions": words,
                    "depends_on": list(deps)})
    return {"title": "t", "kind": "blender", "summary": "", "steps": out}


def light(n, loc, d, kind="SPOT", **kw):
    return dict({"n": n, "t": "LIGHT", "loc": list(loc), "dir": list(d), "light": kind}, **kw)


def probe(objects, geom=(), keys=()):
    return {"measure": {"objects": list(objects)}, "geom": {"objects": list(geom)}, "stand_in_keys": list(keys)}


# U12's shape (smoke6 n-blender-0000-01 r2 s4 c3): two spots at the walls, "towards room centre" over a rotation that
# faces them outward
SIDE_SPOTS = MARK + '''
import bpy
import math

SETTINGS_s4 = {"room_width": 6.0}


def build_s4(ctx):
    w = SETTINGS_s4["room_width"]
    left_data = bpy.data.lights.new(name="chimera_spot_left", type='SPOT')
    left_obj = bpy.data.objects.new(name="chimera_spot_left", object_data=left_data)
    left_obj.location = (-w / 2.0, 0.0, 2.0)
    # Point towards room centre (rotate around Y axis 90 degrees)
    left_obj.rotation_euler = (math.radians(90), 0, math.radians(90))
    ctx["collection"].objects.link(left_obj)
    right_data = bpy.data.lights.new(name="chimera_spot_right", type='SPOT')
    right_obj = bpy.data.objects.new(name="chimera_spot_right", object_data=right_data)
    right_obj.location = (w / 2.0, 0.0, 2.0)
    right_obj.rotation_euler = (math.radians(90), 0, math.radians(-90))  # point toward the room centre
    ctx["collection"].objects.link(right_obj)
'''
# U29's shape (smoke6 blender-0002-02 s3 c2): a SETTINGS rotation whose comment says down
SOFTBOX = MARK + '''
import bpy
import math

SETTINGS_s3 = {
    "softbox_name": "Softbox",
    "softbox_rotation": (math.radians(90), 0.0, 0.0),  # point down -Z
}


def _s3_light(name, rotation):
    data = bpy.data.lights.new(name=name, type='AREA')
    obj = bpy.data.objects.new(name=name, object_data=data)
    obj.rotation_euler = rotation
    return obj


def build_s3(ctx):
    obj = _s3_light(SETTINGS_s3["softbox_name"], SETTINGS_s3["softbox_rotation"])
    ctx["collection"].objects.link(obj)
'''


class ClaimReaderTests(unittest.TestCase):
    def test_what_a_comment_claims(self):
        cases = {
            "Point towards room centre (rotate around Y axis 90 degrees)": ("toward", "centre"),
            "point down -Z": ("down", None), "points downwards": ("down", None), "-Z = down": ("down", None),
            "look toward +Y": ("axis", None), "Point toward origin": ("toward", "origin"),
            "point toward scene centre (0,0,0)": ("toward", "point"),
            "Rotation so that local -Z points at the sofa (origin)": ("toward", "thing"),
            "Rotate so it points downwards (-Z)": ("down", None),
        }
        for text, (claim, to) in cases.items():
            got = CL.claim_of(text)
            self.assertEqual((got or {}).get("claim"), claim, text)
            if to:
                self.assertEqual(got["to"], to, text)

    def test_what_a_comment_says_nothing_certain_about(self):
        for text in ("Point lights emit in all directions, no rotation needed.", "not pointing down",
                     "Point it slightly downwards (optional)", "tilt down, point right",
                     "Spot lights point along their local -Z; we align -Z with direction",
                     "Camera looks down its local -Z axis, so track that", "AREA lights emit from +Z, so flip",
                     "Area lights point down the local -Z by default - no rotation needed",
                     "Position the camera looking down the negative Y-axis, centred on the corridor",
                     "position camera at start of corridor, looking down +X", "Point camera at target",
                     "aim it away from the wall", "Aim down-and-inwards: rotate about X"):
            self.assertIsNone(CL.claim_of(text), text)
        # a default is no claim, but a later clause can be one
        self.assertEqual(CL.claim_of("Default camera points -Z; we need it to look toward +Z")["axis"], [0, 0, 1])
        # "point light" is a noun, not a verb aiming it
        self.assertIsNone(CL.claim_of("Creates a fill point light at (3, 0, 0) with 500 W power"))

    def test_a_claim_is_tied_to_the_object_whose_rotation_it_is_about(self):
        got = CL.aim_claims(SIDE_SPOTS)
        self.assertEqual([(a["name"], a["claim"], a["to"], a["via"]) for a in got],
                         [("chimera_spot_left", "toward", "centre", "made"),
                          ("chimera_spot_right", "toward", "centre", "made")])
        got = CL.aim_claims(SOFTBOX)
        self.assertEqual([(a.get("name_words"), a["claim"], a["via"]) for a in got], [(["softbox"], "down", "key")])

    def test_what_isnt_tied(self):
        # a blank line between the comment and the rotation, a constraint that may aim it after, a helper's
        # parameter (no name the code gives) and a comment on a line that sets no rotation
        blank = SIDE_SPOTS.replace("    # Point towards room centre (rotate around Y axis 90 degrees)\n",
                                   "    # Point towards room centre\n\n")
        self.assertEqual([a["name"] for a in CL.aim_claims(blank)], ["chimera_spot_right"])
        tracked = SIDE_SPOTS.replace("    ctx[\"collection\"].objects.link(right_obj)\n",
                                     "    ctx[\"collection\"].objects.link(right_obj)\n"
                                     "    right_obj.constraints.new(type='TRACK_TO')\n")
        self.assertEqual([a["name"] for a in CL.aim_claims(tracked)], ["chimera_spot_left"])
        helper = MARK + '''
import bpy

def build_s3(ctx):
    def _s3_add(obj, rot):
        obj.rotation_euler = rot  # point down
    return _s3_add
'''
        self.assertEqual([(a.get("name"), a.get("name_words")) for a in CL.aim_claims(helper)], [])
        self.assertEqual(CL.aim_claims("import bpy\nx = 1  # point down\n"), [])
        self.assertEqual(CL.aim_claims("def broken(:\n"), [])

    def test_a_call_with_a_rotation_keyword_names_its_object(self):
        code = MARK + '''
import bpy, math

def build_s3(ctx):
    _s3_area(name="chimera_ceiling", size=4,
             rotation=(math.radians(180), 0, 0))  # point downwards
'''
        self.assertEqual([(a["name"], a["claim"], a["via"]) for a in CL.aim_claims(code)],
                         [("chimera_ceiling", "down", "call")])


class AimStatesTests(unittest.TestCase):
    def test_u12_the_spots_face_the_walls(self):
        asked = BG.piece_claims(SIDE_SPOTS)
        self.assertEqual([a["absolute"] for a in asked], [False, False])  # judged on the joined run
        room = [{"n": "chimera_floor", "t": "MESH", "lo": [-3, -3, 0], "hi": [3, 3, 0], "faces": 1}]
        p = probe([light("chimera_spot_left", (-3, 0, 2), (-1, 0, 0)), light("chimera_spot_right", (3, 0, 2), (1, 0, 0))],
                  room)
        got = BG.claim_states(asked, p)
        self.assertEqual([s for s, _ in got], ["fault", "fault"])
        self.assertEqual(got[0][1], "the piece's own comment on its line 13 says chimera_spot_left points at the "
                                    "middle of the scene's objects (0, 0, 0), but it emits along (-1, 0, 0), 146 "
                                    "degrees off that: turn it so it does, or let the comment say where it points")
        # with no objects of its own the middle is the origin, the piece's own frame
        self.assertEqual([s for s, _ in BG.claim_states(asked, probe([light("chimera_spot_left", (-3, 0, 2),
                                                                             (-1, 0, 0))]))], ["fault", "unmatched"])
        # turned toward the room, they fit; 44 degrees off still does (within AIM_TOWARD_MAX)
        p = probe([light("chimera_spot_left", (-3, 0, 2), (1, 0, 0)), light("chimera_spot_right", (3, 0, 2),
                                                                           (-0.98, 0, 0.17))], room)
        self.assertEqual([s for s, _ in BG.claim_states(asked, p)], ["fits", "fits"])

    def test_u29_the_softbox_shines_along_y(self):
        asked = BG.piece_claims(SOFTBOX)
        self.assertEqual([a["absolute"] for a in asked], [True])
        got = BG.claim_states(asked, probe([light("Softbox", (0, -1.5, 2), (0, 1, 0), "AREA")]))
        self.assertEqual(got, [("fault", "the piece's own comment on its line 7 says Softbox points down, but it emits "
                                         "along (0, 1, 0), not down (z should be at most -0.5): turn it so it does, "
                                         "or let the comment say where it points")])
        ok = BG.claim_states(asked, probe([light("Softbox", (0, -1.5, 2), (0, 0.6, -0.8), "AREA")]))
        self.assertEqual(ok, [("fits", None)])

    def test_what_isnt_judged(self):
        asked = BG.piece_claims(SOFTBOX)
        # an animated or moving light, a point light, none of its name, two of its words
        for objects, geom in (([light("Softbox", (0, 0, 2), (0, 1, 0), "AREA", anim=1)], {}),
                              ([light("Softbox", (0, 0, 2), (0, 1, 0), "POINT")], {}),
                              ([light("Key", (0, 0, 2), (0, 1, 0), "AREA")], {}),
                              ([light("Softbox_A", (0, 0, 2), (0, 1, 0), "AREA"),
                                light("Softbox_B", (0, 0, 2), (0, 1, 0), "AREA")], {})):
            self.assertEqual([s for s, _ in BG.claim_states(asked, probe(objects))], ["unmatched"])
        moving = probe([light("Softbox", (0, 0, 2), (0, 1, 0), "AREA")])
        moving["geom"]["moving"] = ["Softbox"]
        self.assertEqual([s for s, _ in BG.claim_states(asked, moving)], ["unmatched"])

    def test_a_thing_target_is_never_a_stand_in(self):
        code = SOFTBOX.replace("# point down -Z", "# point at the logo")
        asked = BG.piece_claims(code)
        logo = [{"n": "Acme_Logo", "t": "MESH", "lo": [-0.5, -0.5, -0.1], "hi": [0.5, 0.5, 0.1], "faces": 6}]
        # U29's own direction is 53 degrees off the logo, within AIM_TOWARD_MAX: its comment claims down, not this
        self.assertEqual([s for s, _ in BG.claim_states(asked, probe([light("Softbox", (0, -1.5, 2), (0, 1, 0),
                                                                            "AREA")], logo))], ["fits"])
        p = probe([light("Softbox", (0, -1.5, 2), (1, 0, 0), "AREA")], logo)
        self.assertEqual([s for s, _ in BG.claim_states(asked, p)], ["fault"])
        p["stand_in_keys"] = ["Acme_Logo"]
        self.assertEqual(BG.claim_states(asked, p, keys=["Acme_Logo"]), [("unmatched", "stand_in")])

    def test_the_steps_words_other_than_down(self):
        plan = plan_of(("Logo", "Make the logo.", ()),
                       ("Lights", "Add two Spotlights:\n- `Spot_A`: location (2, -2, 3), rotation pointing at the "
                                  "logo, energy 1500.\nCreate a Camera named `Cam_Main` positioned at (0, -4, 2) "
                                  "looking at the origin.\nAdd a Point Light named \"Rim\" pointing toward the logo.\n"
                                  "Add a spot light (e.g., at (1, 1, 1) pointing at the logo).\nThe camera orbits the "
                                  "logo, always looking at it.", ("s1",)))
        got = BG.asked_targets(plan, 1)
        self.assertEqual([(a["what"], a["name"], a["to"]) for a in got],
                         [("light", "Spot_A", "thing"), ("camera", "Cam_Main", "origin")])
        logo = [{"n": "chimera_logo", "t": "MESH", "lo": [-1, -1, 0], "hi": [1, 1, 0.2], "faces": 6}]
        cam = {"n": "Cam_Main", "t": "CAMERA", "loc": [0, -4, 2], "dir": [0, 0.89, -0.45]}
        p = probe([light("Spot_A", (2, -2, 3), (-0.49, 0.49, -0.72)), cam], logo)
        self.assertEqual([s for s, _ in BG.target_states(got, p)], ["fits", "fits"])
        p = probe([light("Spot_A", (2, -2, 3), (0, 1, 0)), dict(cam, dir=[0, -1, 0])], logo)
        states = BG.target_states(got, p)
        self.assertEqual([s for s, _ in states], ["fault", "fault"])
        self.assertEqual(states[1][1], "the step says Cam_Main points at the origin, but Cam_Main looks along (0, -1, "
                                       "0), 153 degrees off it")


    def test_on_the_joined_run_only_the_pieces_own_lights_count(self):
        plan = plan_of(("Sofa", "Make the sofa.", ()),
                       ("Spots", "Add a spot light pointing toward the sofa.", ("s1",)))
        asked = BG.asked_targets(plan, 1)
        self.assertEqual([(a["what"], a["type"], a["to"], a["words"]) for a in asked],
                         [("light", "SPOT", "thing", ["sofa"])])
        sofa = [{"n": "Sofa", "t": "MESH", "lo": [-1, -0.5, 0], "hi": [1, 0.5, 0.8], "faces": 6}]
        p = probe([light("chimera_spot", (0, -3, 2), (0, -1, 0)), light("s1_spot", (0, -3, 2), (0, 0.8, -0.6))], sofa)
        self.assertEqual([s for s, _ in BG.target_states(asked, p)], ["fits"])  # an earlier step's spot fits
        self.assertEqual([s for s, _ in BG.target_states(asked, p, only={"chimera_spot"})], ["fault"])
        self.assertEqual([s for s, _ in BG.target_states(asked, p, only=set())], ["unmatched"])


class TextureTests(unittest.TestCase):
    TEX = {"in": "world", "n": "World", "node": "Environment Texture", "t": "TEX_ENVIRONMENT",
           "to": ["Background.Color"]}

    def test_u06_an_empty_environment_texture_in_every_version(self):
        lines = BG.texture_faults([{"tex": [self.TEX]}, {"tex": [self.TEX]}])
        self.assertEqual(lines, ["Environment Texture in the world World feeds Background.Color but has no image, so a "
                                 "render shows the missing-image colour (magenta) there instead of what the piece "
                                 "set: link a texture node only once its image has loaded"])
        self.assertEqual(BG.texture_faults([{"tex": [self.TEX]}, {}]), [])  # one version without it
        self.assertEqual(BG.texture_faults([{}, {}]), [])  # a run before RUN_FORMAT 6 records none

    def test_the_measuring_records_it(self):
        self.assertIn('out["tex"] = tex[:8]', BG.MEASURE_EPILOGUE)
        self.assertIn('n.type in ("TEX_IMAGE", "TEX_ENVIRONMENT") and n.image is None', BG.MEASURE_EPILOGUE)


PULSE = plan_of(("Generate Bezier Curve Logo", 'Create a new object named "Pulse_Curve" of type CURVE. Use a Bezier '
                 'path that forms the letters "P u l s e" in a clean, readable font. Extrude the curve by 0.08 m.', ()))
PLACEHOLDER = MARK + '''
def _s1_shape(curve_data):
    """Very simple placeholder that roughly resembles the word Pulse."""
'''


class PlaceholderTests(unittest.TestCase):
    CURVE = {"n": "Pulse_Curve", "t": "CURVE", "lo": [0, 0, 0], "hi": [1, 1, 0.08], "faces": 96,
             "curve": {"extrude": 0.04, "dim": "3D", "fill": "FULL", "splines": 1}}

    def test_u31_one_loop_for_five_letters(self):
        self.assertEqual(BG.asked_letters(PULSE, 0), ('the letters "P u l s e"', 5))
        m, g = {"objects": [{"n": "Pulse_Curve", "t": "CURVE", "size": [1, 1, 0.08]}]}, {"objects": [self.CURVE]}
        line = BG.placeholder_fault(PULSE, 0, PLACEHOLDER, [m, m], [g, g])
        self.assertEqual(line, 'the step asks for the letters "P u l s e", but the piece makes no text object and calls '
                               'its own shape a placeholder: make the letters with a text object (a FONT curve whose '
                               'body is the word), which can be extruded like a curve')

    def test_what_isnt_a_placeholder_fault(self):
        m, g = {"objects": [{"n": "Pulse_Curve", "t": "CURVE"}]}, {"objects": [self.CURVE]}
        # a text object made, five splines, words that say nothing of a placeholder, a step asking no letters
        font = {"objects": [{"n": "Pulse_Text", "t": "FONT"}]}
        self.assertIsNone(BG.placeholder_fault(PULSE, 0, PLACEHOLDER, [font, font], [g, g]))
        five = {"objects": [dict(self.CURVE, curve=dict(self.CURVE["curve"], splines=7))]}
        self.assertIsNone(BG.placeholder_fault(PULSE, 0, PLACEHOLDER, [m, m], [five, five]))
        plain = PLACEHOLDER.replace("placeholder that roughly resembles", "outline of")
        self.assertIsNone(BG.placeholder_fault(PULSE, 0, plain, [m, m], [g, g]))
        other = plan_of(("Curve", 'Create a Bezier curve "Wave" and extrude it.', ()))
        self.assertIsNone(BG.placeholder_fault(other, 0, PLACEHOLDER, [m, m], [g, g]))
        # what asks for no letters: a node group's name, a cover letter, letters with no word given, a text object's
        # setting in quotes
        for words in ("Finds the Geometry Node tree with the group name 'TreeGenerator'.",
                      "Draft a cover letter for the role.", "Create block lettering and extrude it.",
                      "Registers the node tree under the name \"SciFiRivetScatter\".",
                      "Set the text object's 'align_x' to CENTER."):
            self.assertIsNone(BG.asked_letters(plan_of(("Step", words, ())), 0), words)
        self.assertEqual(BG.asked_letters(plan_of(("Lettering", 'Add a text "Pulse" and extrude it.', ())), 0),
                         ('the letters "Pulse"', 5))
        # a placeholder for something else (an output path) says nothing of the letters
        self.assertEqual(CL.placeholder_words('"temp_blend": "pulse_logo.blend",  # placeholder - saved later'), [])


class ValuesSizeTests(unittest.TestCase):
    def test_only_a_values_step_in_the_join(self):
        plan = plan_of(("Define variables and render settings", "Define dimensions for the stove.", ()),
                       ("Build kitchen objects", "Add a stove unit (0.6 m x 0.6 m x 0.9 m).", ("s1",)),
                       ("Floor", "Add a floor.", ()))
        self.assertEqual(BG.values_deps(plan, 1, {"s1", "s2"}), ["s1"])
        self.assertEqual(BG.values_deps(plan, 1, {"s2"}), [])
        self.assertEqual(BG.values_deps(plan_of(("Floor", "Add a floor.", ()), plan["steps"][1] and
                                                ("Build", "Add a stove unit (0.6 m x 0.6 m x 0.9 m).", ("s1",))),
                                        1, {"s1", "s2"}), [])

    def test_its_line(self):
        line = BG.VALUES_SIZE_TELL % ("s1", "no object measures 0.6 × 0.6 × 0.9 m for the stove unit (its size from "
                                            "the step); the nearest is chimera_stove at 0.75 × 0.75 × 0.9 m")
        self.assertTrue(line.startswith("joined with the values s1 hands on, no object measures 0.6"))
        self.assertTrue(line.endswith(": the step's own words give this size"))


class RelationTests(unittest.TestCase):
    def test_a_relation_read_for_sure(self):
        def sure(words):
            return [(r["rel"], r["a"], r["sure"]) for r in GEO.asked_relations(plan_of(("Step", words, ())), 0)]
        self.assertEqual(sure("Add a plane behind the logo, size 2 m, name it `Backplate`."),
                         [("behind", ["Backplate"], True)])
        self.assertEqual(sure("Place the coffee table in front of the sofa."),
                         [("in front of", ["coffee", "table"], True)])
        self.assertEqual(sure("Two pallets under the crates."), [("under", ["pallets"], True)])
        for words in ("Position it above the island.", "Add a large plane behind the text.",
                      "Position bones roughly under the mesh.", "Registers the node tree under the name \"Rivets\".",
                      'Groups the duplicates under a new collection called "Outlines".',
                      "Add four Spot lamps (Spot Size: 25 degrees) behind the columns."):
            self.assertFalse(any(r["sure"] for r in GEO.asked_relations(plan_of(("Step", words, ())), 0)), words)

    def test_u01_a_backplate_buried_in_the_logo_is_nested_now(self):
        self.assertIn("nested", GEO.GATED)
        self.assertIn("relation_mismatch", GEO.GATED)
        asked = GEO.asked_relations(plan_of(("Plate", "Add a plane behind the logo, size 2 m, name it `Backplate`.",
                                             ())), 0)
        p = {"geom": {"objects": [{"n": "Backplate", "t": "MESH", "lo": [-1, -1, -0.01], "hi": [1, 1, -0.01],
                                   "faces": 1},
                                  {"n": "Acme_Logo", "t": "MESH", "lo": [-0.5, -0.5, -0.075],
                                   "hi": [0.5, 0.5, 0.075], "faces": 6}]}, "measure": {"objects": []}}
        self.assertEqual([s for s, _ in GEO.relation_states(asked, p)], ["fault"])
        unsure = [dict(a, sure=False) for a in asked]
        self.assertEqual([s for s, _ in GEO.relation_states(unsure, p)], ["unsure"])

    def test_above_and_under_on_the_other_side(self):
        asked = GEO.asked_relations(plan_of(("Lamp", "Position the cylinder above the sofa.", ())), 0)
        sofa = {"n": "Sofa", "t": "MESH", "lo": [-1, -0.45, 0], "hi": [1, 0.45, 0.8], "faces": 6}

        def at(lo, hi):
            return {"geom": {"objects": [sofa, {"n": "Cylinder", "t": "MESH", "lo": lo, "hi": hi, "faces": 32}]},
                    "measure": {"objects": []}}
        self.assertEqual([s for s, _ in GEO.relation_states(asked, at([-0.1, -0.1, 1.5], [0.1, 0.1, 2.0]))],
                         ["recorded"])
        under = GEO.relation_states(asked, at([-0.1, -0.1, -0.6], [0.1, 0.1, -0.1]))
        self.assertEqual(under[0][0], "fault")
        self.assertIn("lies under Sofa", under[0][1])
        # beside the footprint says nothing (a flat layout's "below" may mean lower in the picture)
        self.assertEqual([s for s, _ in GEO.relation_states(asked, at([3, 3, -0.6], [3.2, 3.2, -0.1]))], ["recorded"])
        rug = GEO.asked_relations(plan_of(("Rug", "Place the rug under the table.", ())), 0)
        table = {"n": "Table", "t": "MESH", "lo": [-1, -0.5, 0], "hi": [1, 0.5, 0.75], "faces": 6}
        p = {"geom": {"objects": [table, {"n": "Rug", "t": "MESH", "lo": [-1.5, -1, 0], "hi": [1.5, 1, 0.01],
                                          "faces": 1}]}, "measure": {"objects": []}}
        self.assertEqual([s for s, _ in GEO.relation_states(rug, p)], ["recorded"])
        p["geom"]["objects"][1] = {"n": "Rug", "t": "MESH", "lo": [-1.5, -1, 0.8], "hi": [1.5, 1, 0.81], "faces": 1}
        self.assertEqual([s for s, _ in GEO.relation_states(rug, p)], ["fault"])


class HeldOutTests(unittest.TestCase):
    def test_the_sure_readings_are_what_the_held_out_check_read(self):
        """The relations read for sure on the helper's stored plans outside the smoke runs' seeds (1 of 15) and on
        the eval's plans (3 of 14): geometry.HELD_OUT_SURE's counts, so a change to the reader means reading them
        again. Skipped where those files aren't (helper-model/data and the smoke runs aren't published)."""
        import glob
        import json
        import os
        from tests import _paths
        from tests.test_datagen_geometry import _plan
        raw = sorted(glob.glob(os.path.join(_paths.REPO, "helper-model", "data", "raw", "*plans*.jsonl")))
        gen = [os.path.join(_paths.HERE, "data", "gen", r, "tasks.jsonl") for r in ("smoke", "smoke2", "smoke3")]
        if not raw or not all(os.path.exists(p) for p in gen):
            self.skipTest("the helper's stored plans or the smoke runs aren't here")
        smoke = set()
        for p in gen:
            with open(p, encoding="utf-8") as f:
                smoke.update(json.loads(line)["key"] for line in f if line.strip())
        steps, seen = [], set()
        for path in raw:
            with open(path, encoding="utf-8") as f:
                for line in f:
                    r = json.loads(line)
                    p = _plan(r.get("target")) or _plan(r.get("reply"))
                    if not p or r["seed_id"] in smoke:
                        continue
                    for i, s in enumerate(p["steps"]):
                        if s.get("kind") == "blender" and (s.get("title"), s.get("instructions")) not in seen:
                            seen.add((s.get("title"), s.get("instructions")))
                            steps.append((p, i))
        rel = [r for p, i in steps for r in GEO.asked_relations(p, i)]
        self.assertEqual((len(rel), [(r["rel"], r["a"]) for r in rel if r["sure"]]), (15, [("behind", ["RimLight"])]))
        plans = []

        def find(o):
            if isinstance(o, dict):
                if isinstance(o.get("steps"), list) and all(isinstance(s, dict) and "instructions" in s
                                                            for s in o["steps"]):
                    plans.append(o)
                    return
                for v in o.values():
                    find(v)
            elif isinstance(o, list):
                for v in o:
                    find(v)
        ev = os.path.join(_paths.HERE, "eval")
        for name in ("frozen/plans.json", "w1_tasks.json", "w2_api_traps.json", "w3_repairs.json",
                     "w4_failed_deps.json", "w4_long_inputs.json", "quick.json"):
            with open(os.path.join(ev, name), encoding="utf-8") as f:
                find(json.load(f))
        sure = {}
        for p in plans:
            for i in range(len(p["steps"])):
                for r in GEO.asked_relations(p, i):
                    if r["sure"]:
                        sure[(r["phrase"], tuple(r["a"]))] = r["rel"]
        got = {"nested": 1 + sum(r in GEO.SEPARATE for r in sure.values()),
               "relation_mismatch": sum(r not in GEO.SEPARATE for r in sure.values())}
        self.assertEqual(got, {r: c["read"] for r, c in GEO.HELD_OUT_SURE.items()})


class ReasonTests(unittest.TestCase):
    def test_where_each_reason_stands(self):
        for r in ("aim_claim", "empty_texture", "placeholder_text"):
            self.assertIn(r, BG.SOFT_GATE)  # the joined step still runs after it
            self.assertEqual(BG._hard([r]), [])
            self.assertEqual(T._blender_stage([r]), "alone")
        for r in ("aim_claim", "empty_texture", "placeholder_text", "values_size"):
            self.assertTrue(T.soft([r], used=True), r)
            self.assertFalse(T.soft([r], used=False), r)
        self.assertEqual(T._blender_stage(["values_size"]), "joined")
        self.assertEqual(T._blender_stage(["relation_mismatch"]), "joined")
        self.assertTrue(T.soft(["relation_mismatch"], used=False))
        self.assertTrue(T.soft(["nested"], used=False))
        self.assertEqual(BG._hard(["aim_mismatch"]), ["aim_mismatch"])  # the step's own words: hard, as before
        for r in ("aim_claim", "empty_texture", "placeholder_text", "values_size", "relation_mismatch"):
            self.assertIn(r, RP.NEW_GATES)


def _chimeras_words():
    out = []
    for name in dir(texts):
        v = getattr(texts, name)
        for x in ([v] if isinstance(v, str) else list(v.values()) if isinstance(v, dict) else []):
            if isinstance(x, str):
                out += [x.replace("{sid}", "s%d" % k) for k in range(1, 9)]
    return out


class WordingTests(unittest.TestCase):
    def test_the_new_wordings_are_ours_to_the_echo_check(self):
        n, k = len(GEO.TELL_FORMS), len(BG.GLOBAL_CTX_FORMS)
        self.assertEqual(BG.TELL_FORMS[-n - k - len(BG.SIXTH_FORMS):-n - k], BG.SIXTH_FORMS)  # before global_ctx's
        self.assertEqual(len(BG.SIXTH_FORMS), 9)
        for form in BG.SIXTH_FORMS:
            self.assertGreaterEqual(len(H._WORD.findall(form)), H.NOTE_MIN)
            self.assertIsNotNone(H.echoed_note("# " + form + "\nimport bpy\n"), form)
            self.assertIsNone(re.search(r"\d", form), form)  # no version, no number

    def test_they_share_no_run_with_chimeras_texts(self):
        chimera = _chimeras_words()
        for form in BG.SIXTH_FORMS:
            n = min(H.NOTE_N, len(H._WORD.findall(form)))
            self.assertFalse(any(H.runs(form, n) & H.runs(c, n) for c in chimera), form)

    def test_a_piece_that_does_what_they_say_repeats_none(self):
        right = MARK + '''
import bpy, os

SETTINGS_s3 = {"hdri": "studio.exr"}


def build_s3(ctx):
    world = ctx["scene"].world
    nodes, links = world.node_tree.nodes, world.node_tree.links
    bg = nodes.get("Background")
    path = os.path.join(os.getcwd(), SETTINGS_s3["hdri"])
    if os.path.exists(path):
        env = nodes.new("ShaderNodeTexEnvironment")
        env.image = bpy.data.images.load(path)
        links.new(env.outputs["Color"], bg.inputs["Color"])  # only once the image has loaded
    else:
        print("studio.exr not found: the world keeps a plain grey background")
        bg.inputs["Color"].default_value = (0.5, 0.5, 0.5, 1)
    text = bpy.data.curves.new("chimera_pulse", type="FONT")
    text.body = "Pulse"
    text.extrude = 0.04
    lamp = bpy.data.objects.new("chimera_key", bpy.data.lights.new("chimera_key", "AREA"))
    lamp.rotation_euler = (0, 0, 0)  # points straight down at the logo
'''
        self.assertIsNone(H.echoed_note(right))


# A camera aimed by the look-at idiom (to_track_quat), and two lights made through one variable (the round's checks)
LOOKAT = MARK + """
import bpy
from mathutils import Vector

SETTINGS_s2 = {"name": "Cam_Room", "location": (0.0, -6.0, 1.6)}


def build_s2(ctx):
    cam = bpy.data.objects.new(SETTINGS_s2["name"], bpy.data.cameras.new(SETTINGS_s2["name"]))
    cam.location = SETTINGS_s2["location"]
    direction = Vector((0.0, 0.0, 0.4)) - cam.location
    # %s
    cam.rotation_euler = direction.to_track_quat("-Z", "Y").to_euler()
    ctx["collection"].objects.link(cam)
"""
TWO_LIGHTS = MARK + """
import bpy
import math


def build_s2(ctx):
    obj = bpy.data.objects.new("Key", bpy.data.lights.new("Key", type="SPOT"))
    obj.location = (0.0, -5.0, 2.0)
    obj.rotation_euler = (math.radians(70.0), 0.0, 0.0)  # light the stage from the front
    obj = bpy.data.objects.new("Ceiling", bpy.data.lights.new("Ceiling", type="AREA"))
    obj.location = (0.0, 0.0, 3.0)
    obj.rotation_euler = (0.0, 0.0, 0.0)  # point straight down
    obj.name = "chimera_ceiling"
"""


class TheRoundsChecksTests(unittest.TestCase):
    """The independent checks after the integration (Nov 10): the look-at idiom's local -Z, "down at" a thing or by an
    angle, the middle of a named thing, a variable reused for a second light, and letters made by another step, made
    and turned into a mesh, or stood in for alone. Each was a false fault on a right piece in the real gate."""

    def test_the_look_at_idiom_claims_no_down(self):
        for text in ("point -Z at the sofa (Y up)", "orient -Z toward the subject", "rotate -Z towards the origin",
                     "Orient –Z along that direction", "aim -Z at the sofa",
                     "Build a rotation matrix that points -Z to the direction vector",
                     "Build a quaternion that points the -Z axis of the camera toward the target."):
            self.assertNotIn((CL.claim_of(text) or {}).get("claim"), ("down", "axis"), text)
        self.assertEqual(CL.claim_of("point -Z at the sofa (Y up)")["words"], ["sofa"])
        self.assertEqual(CL.claim_of("rotate -Z towards the origin")["to"], "origin")
        for text in ("point down -Z", "points -Z", "aim at -Z", "Rotate so it points downwards (-Z)"):
            self.assertEqual(CL.claim_of(text)["claim"], "down", text)  # a direction in the world still is one
        # Cam_Room at (0, -6, 1.6) looking at the sofa's middle, measured (0, 0.98, -0.2) in both Blenders
        sofa = [{"n": "chimera_sofa", "t": "MESH", "lo": [-1.1, -0.45, 0], "hi": [1.1, 0.45, 0.8], "faces": 6}]
        cam = {"n": "Cam_Room", "t": "CAMERA", "loc": [0, -6, 1.6], "dir": [0, 0.98, -0.2]}
        for comment in ("point -Z at the sofa (Y up)",
                        "Build a quaternion that points the -Z axis of the camera toward the target."):
            asked = BG.piece_claims(LOOKAT % comment)
            self.assertNotIn("fault", [s for s, _ in BG.claim_states(asked, probe([cam], sofa))], comment)
        asked = BG.piece_claims(LOOKAT % "point -Z at the sofa (Y up)")
        p = probe([dict(cam, dir=[0, -0.98, -0.2])], sofa)  # turned away from it: still a fault
        self.assertEqual([s for s, _ in BG.claim_states(asked, p)], ["fault"])

    def test_down_at_a_thing_claims_no_down_and_an_angle_its_own_tilt(self):
        for text in ("look down at the logo", "shine down at the sofa from the front left", "point down at the stage",
                     "aimed down toward the logo", "rotated 20 degrees down toward the stage",
                     "looks 18 degrees down at the logo", "tilted down 30°"):
            self.assertNotEqual((CL.claim_of(text) or {}).get("claim"), "down", text)
        # an angle with the "down" is the tilt it is held to (the second checks, Nov 11: it claimed nothing before)
        for text, angle in (("aimed 18 degrees down", 18), ("pointing down at 25 degrees", 25)):
            got = CL.claim_of(text)
            self.assertEqual((got["claim"], got["angle"]), ("down", angle), text)
        # the floor and the ground are down, and an angle elsewhere in the clause says nothing of this "down"
        for text in ("look down at the floor", "Point straight down (rotate 180° around X)", "point down -Z"):
            self.assertEqual(CL.claim_of(text)["claim"], "down", text)
        code = SOFTBOX.replace("# point down -Z", "# look down at the logo")
        self.assertEqual(BG.piece_claims(code), [])

    def test_the_middle_of_a_named_thing_is_that_things(self):
        got = CL.claim_of("aim at the center of the table")
        self.assertEqual((got["claim"], got["to"], got["words"]), ("toward", "thing", ["table"]))
        self.assertEqual(CL.claim_of("aimed at the middle of the desk")["words"], ["desk"])
        self.assertEqual(CL.claim_of("Point it towards the centre of the room")["to"], "centre")
        self.assertEqual(CL.claim_of("look toward the scene centre")["to"], "centre")
        self.assertIsNone(CL.claim_of("look at the center of it"))
        plan = plan_of(("Floor and table", "Make them.", ()),
                       ("Table light", 'Add a spot light named "Table_Spot" at (3.5, 2.5, 2.5), aimed at the center '
                                       "of the table, 800 W.", ("s1",)))
        asked = BG.asked_targets(plan, 1)
        self.assertEqual([(a["name"], a["to"], a["words"]) for a in asked], [("Table_Spot", "thing", ["table"])])
        rows = [{"n": "chimera_floor", "t": "MESH", "lo": [-5, -5, 0], "hi": [5, 5, 0], "faces": 1},
                {"n": "chimera_table", "t": "MESH", "lo": [2.9, 2.1, 0], "hi": [4.1, 2.9, 0.75], "faces": 6}]
        p = probe([light("Table_Spot", (3.5, 2.5, 2.5), (0, 0, -1))], rows)
        self.assertEqual([s for s, _ in BG.target_states(asked, p)], ["fits"])  # 64 degrees off the scene's middle

    def test_a_reused_variable_holds_its_latest_object(self):
        got = CL.aim_claims(TWO_LIGHTS)
        self.assertEqual([(a["name"], a["claim"]) for a in got], [("chimera_ceiling", "down")])
        p = probe([light("Key", (0, -5, 2), (0, 0.94, -0.34)), light("chimera_ceiling", (0, 0, 3), (0, 0, -1),
                                                                     "AREA")])
        self.assertEqual(BG.claim_states(BG.piece_claims(TWO_LIGHTS), p), [("fits", None)])
        # a claim before the variable is bound again stays with the first object
        first = TWO_LIGHTS.replace("# light the stage from the front", "# point straight down")
        self.assertEqual([a["name"] for a in CL.aim_claims(first)], ["Key", "chimera_ceiling"])

    def test_letters_another_step_makes_converts_or_stands_in_for(self):
        m, g = {"objects": [{"n": "Pulse_Curve", "t": "CURVE"}]}, {"objects": [PlaceholderTests.CURVE]}
        self.assertIsNotNone(BG.placeholder_fault(PULSE, 0, PLACEHOLDER, [m, m], [g, g]))  # U31's still fails
        gold = plan_of(("Text", 'Create the 3D text "ACME" as a text object named Acme_Text.', ()),
                       ("Gold", 'Give the text "ACME" from s1 a gold material.', ("s1",)))
        stand_in = PLACEHOLDER.replace("Very simple placeholder that roughly resembles the word Pulse.",
                                       "s1's text is missing: a small placeholder block stands in for the logo text.")
        self.assertIsNone(BG.placeholder_fault(gold, 1, stand_in, [m, m], [g, g]))
        self.assertIsNone(BG.placeholder_fault(gold, 1, stand_in, [m, m], [g, g], stood_in=True))
        # a text made and turned into a mesh: the run has a mesh of the piece's own (the second checks, Nov 11)
        mesh = {"objects": [{"n": "Pulse_Curve", "t": "CURVE"}, {"n": "Pulse_Text", "t": "MESH"}]}
        made = PLACEHOLDER + '    curve = bpy.data.curves.new("chimera_text", type="FONT")\n'
        self.assertIsNone(BG.placeholder_fault(PULSE, 0, made, [mesh, mesh], [g, g]))
        self.assertIsNone(BG.placeholder_fault(PULSE, 0, PLACEHOLDER + "    bpy.ops.object.text_add()\n",
                                               [mesh, mesh], [g, g]))


# Two lights made by light_add through one variable, each named after the active object (the second checks)
REBIND = MARK + """
import bpy
import math


def build_s2(ctx):
    bpy.ops.object.light_add(type="AREA", location=(0.0, 0.0, 3.0))
    light = bpy.context.active_object
    light.name = "Table_Light"
    # point straight down
    light.rotation_euler = (0.0, 0.0, 0.0)
    bpy.ops.object.light_add(type="SPOT", location=(0.0, -5.0, 2.0))
    light = bpy.context.active_object
    light.name = "Key_Spot"
    light.rotation_euler = (math.radians(70.0), 0.0, 0.0)
"""


class SecondChecksTests(unittest.TestCase):
    """The second checks (Nov 11) of the round's fixes: "straight down" and a rotation's angle before "down" still
    claim down, and an angle with the "down" holds it to that tilt; "the centre of the spaceship" is the
    spaceship's; the look-at idiom with its own verb ("so that -Z points toward target") and an infinitive's target
    ("to face the origin"); a variable bound by light_add and the active object; and placeholder letters judged
    unless another step makes those letters, a stand-in excusing only a step that doesn't make them, and a text object
    a real call with a mesh of the piece's own. Each let a wrong piece through, or read a target wrong, after the
    round's checks."""

    def test_straight_down_and_a_rotation_before_down_claim_down(self):
        for text in ("point straight down at the table", "shine directly down onto the table",
                     "rotate 90 degrees to point down", "rotated 180 degrees to point down",
                     "turn 90 degrees to face down"):
            got = CL.claim_of(text) or {}
            self.assertEqual((got.get("claim"), got.get("angle")), ("down", None), text)
        got = CL.claim_of("aimed 30 degrees down")
        self.assertEqual((got["claim"], got["angle"]), ("down", 30))
        self.assertEqual(BG.aim_z(got), -0.4)
        # Key_Spot turned 30 degrees up under "aimed 30 degrees down" fails; one 30 degrees down fits, and a camera
        # 18 degrees below level under "looks 18 degrees down" does too
        code = SOFTBOX.replace('"softbox_rotation": (math.radians(90), 0.0, 0.0),  # point down -Z',
                               '"softbox_rotation": (math.radians(120), 0.0, 0.0),  # aimed 30 degrees down')
        asked = BG.piece_claims(code)
        self.assertEqual([(a["claim"], a.get("angle")) for a in asked], [("down", 30)])
        up = probe([light("Softbox", (0, -1.5, 2), (0, 0.87, 0.5), "AREA")])
        state = BG.claim_states(asked, up)
        self.assertEqual(state[0][0], "fault")
        self.assertIn("not down (z should be at most -0.4)", state[0][1])
        down = probe([light("Softbox", (0, -1.5, 2), (0, 0.87, -0.5), "AREA")])
        self.assertEqual(BG.claim_states(asked, down), [("fits", None)])
        cam = probe([{"n": "Cam", "t": "CAMERA", "loc": [0, -6, 2], "dir": [0, 0.95, -0.31]}])
        self.assertEqual(BG.claim_states([dict(CL.claim_of("looks 18 degrees down"), name="Cam", line=3)], cam),
                         [("fits", None)])

    def test_the_centre_of_a_longer_word_is_that_things(self):
        for word in ("spaceship", "settee", "stagecoach", "settlement"):
            got = CL.claim_of("aim at the center of the " + word)
            self.assertEqual((got["to"], got.get("words")), ("thing", [word]), word)
        self.assertEqual(CL.claim_of("aim at the centre of the set")["to"], "centre")
        plan = plan_of(("Ship", "Make it.", ()),
                       ("Ship light", 'Add a spot light named "Ship_Spot" at (3.5, 2.5, 2.5), aimed at the center of '
                                      "the spaceship, 800 W.", ("s1",)))
        self.assertEqual([(a["to"], a["words"]) for a in BG.asked_targets(plan, 1)], [("thing", ["spaceship"])])

    def test_the_axis_turned_with_its_own_verb_and_an_infinitives_target(self):
        for text in ("Compute rotation so that -Z points toward target", "Rotate so -Z faces the sofa",
                     "Rotate the spot so -Z points toward the sofa"):
            self.assertNotIn((CL.claim_of(text) or {}).get("claim"), ("down", "axis"), text)
        self.assertEqual(CL.claim_of("Rotate the spot so -Z points toward the sofa")["words"], ["sofa"])
        for text, to, words in (("orient -Z to face the origin", "origin", None),
                                ("rotate -Z to look at the sofa", "thing", ["sofa"]),
                                ("aim -Z to shine on the logo", "thing", ["logo"]),
                                ("Rotate camera to look at the origin", "origin", None)):
            got = CL.claim_of(text)
            self.assertEqual((got["claim"], got["to"], got.get("words")), ("toward", to, words), text)
        # the stored helper's comment over a correctly aimed camera: no "down" to hold it to
        sofa = [{"n": "chimera_sofa", "t": "MESH", "lo": [-1.1, -0.45, 0], "hi": [1.1, 0.45, 0.8], "faces": 6}]
        cam = {"n": "Cam_Room", "t": "CAMERA", "loc": [0, -6, 1.6], "dir": [0, 0.98, -0.2]}
        asked = BG.piece_claims(LOOKAT % "Compute rotation so that -Z points toward target")
        self.assertNotIn("fault", [s for s, _ in BG.claim_states(asked, probe([cam], sofa))])

    def test_a_variable_bound_by_light_add_holds_its_latest_light(self):
        got = CL.aim_claims(REBIND)
        self.assertEqual([(a["name"], a["claim"]) for a in got], [("Table_Light", "down")])
        p = probe([light("Table_Light", (0, 0, 3), (0, 0, -1), "AREA"), light("Key_Spot", (0, -5, 2),
                                                                               (0, 0.94, -0.34))])
        self.assertEqual(BG.claim_states(BG.piece_claims(REBIND), p), [("fits", None)])
        # the first light turned the wrong way is held to its own claim, not the last light's
        up = probe([light("Table_Light", (0, 0, 3), (0, 0, 1), "AREA"), light("Key_Spot", (0, -5, 2),
                                                                             (0, 0, -1))])
        self.assertEqual([s for s, _ in BG.claim_states(BG.piece_claims(REBIND), up)], ["fault"])

    def test_letters_judged_unless_those_letters_are_made_elsewhere(self):
        m, g = {"objects": [{"n": "Pulse_Curve", "t": "CURVE"}]}, {"objects": [PlaceholderTests.CURVE]}
        # text_add or a FONT curve named in a docstring, a comment or the prose makes no text object
        for words in ('    """Very simple placeholder that roughly resembles the word Pulse. A real implementation '
                      'would call bpy.ops.object.text_add()."""\n',
                      "    # (bpy.data.curves.new(name, type='FONT') would give real glyphs.)\n"):
            text = PLACEHOLDER + words
            self.assertIsNotNone(BG.placeholder_fault(PULSE, 0, text, [m, m], [g, g]), words)
        prose = "A text object made with bpy.ops.object.text_add() would give exact glyphs.\n```python\n" + \
            PLACEHOLDER + "```\n"
        self.assertIsNotNone(BG.placeholder_fault(PULSE, 0, prose, [m, m], [g, g]))
        # a real call, but the run has no mesh of the piece's own: the outline is still all there is
        made = PLACEHOLDER + "    if False:\n        bpy.ops.object.text_add()\n"
        self.assertIsNotNone(BG.placeholder_fault(PULSE, 0, made, [m, m], [g, g]))
        # a step that makes the letters itself on a dependency's stand-in is judged
        pedestal = plan_of(("Pedestal", "Create a box named chimera_pedestal.", ()),
                           ("Letters", 'Create a curve object named "Acme_Curve" forming the letters "ACME", '
                                       "standing on top of s1's pedestal.", ("s1",)))
        acme = MARK + '\n# Very simple placeholder that roughly resembles the word ACME: one closed loop.\n'
        ma = {"objects": [{"n": "Acme_Curve", "t": "CURVE"}]}
        self.assertIsNotNone(BG.placeholder_fault(pedestal, 1, acme, [ma, ma], [g, g], stood_in=True))
        # another step that makes some other text doesn't make these letters; one that makes them does
        tagline = plan_of(("Logo curve", 'Create a Bezier curve forming the text "Pulse", extruded 0.08 m.', ()),
                          ("Glass", "Give s1's curve a glass material.", ("s1",)),
                          ("Tagline", 'Add a 3D text "Sound Studio" under the logo, 0.1 m tall.', ("s1",)))
        self.assertIsNotNone(BG.placeholder_fault(tagline, 0, PLACEHOLDER, [m, m], [g, g]))
        maker = plan_of(("Logo curve", 'Create a Bezier curve forming the text "Pulse", extruded 0.08 m.', ()),
                        ("Text", 'Create the 3D text "Pulse" as a text object named Pulse_Text.', ()))
        self.assertIsNone(BG.placeholder_fault(maker, 0, PLACEHOLDER, [m, m], [g, g]))


if __name__ == "__main__":
    unittest.main()
