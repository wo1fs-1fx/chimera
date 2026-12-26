package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// rigBody is what rigTheTemplatesOwnBody gives back: its folder (out.glb, result.json) and the
// arms rig.py turned to fit the mesh, (down, forward, bend) in degrees, by "left" and "right".
type rigBody struct {
	dir    string
	result struct {
		FingerKeep float64 `json:"finger_keep"`
		Bones      int     `json:"bones"`
		Own        bool    `json:"own"`
		Arms       map[string]struct {
			Turned []float64 `json:"turned"`
		} `json:"arms"`
	}
}

// runBlender runs a Python script in Blender with the arguments after "--".
func runBlender(t *testing.T, blender, dir, script string, args ...string) string {
	t.Helper()
	file := filepath.Join(dir, "script.py")
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(blender, append([]string{"-b", "--factory-startup", "--disable-autoexec", "--python-exit-code", "1",
		"--python", file, "--"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("blender: %v\n%s", err, tail(string(out), 3000))
	}
	return string(out)
}

// rigTheTemplatesOwnBody rigs the template's own body with the rig.py Chimera carries, as a 3D
// Head's bare shape would come to it, with its own picture cut out by its own outline, as
// cutout.py would cut a drawing over it. down turns the body's arms down by that many degrees
// first, as a character drawn with its arms hanging (an A-pose), and forward its forearms
// towards the front; 0 and 0 leave it in its T-pose. given: it comes as a model another 3D tool made,
// "painted" (all metal, with a picture of its colours), "mapped" (and one of where it's metal) or "bare"; "" is the bare
// shape rig.py paints.
func rigTheTemplatesOwnBody(t *testing.T, blender string, down, forward float64, given string) rigBody {
	t.Helper()
	head, err := filepath.Abs(filepath.Join("builtin-heads", "rig-transfer"))
	if err != nil {
		t.Fatal(err)
	}
	tmpl := filepath.Join(head, "templates", "open-male")
	dir := t.TempDir()

	mesh := filepath.Join(dir, "mesh.glb")
	runBlender(t, blender, dir, `import bpy, math, sys
from mathutils import Matrix
tmpl, out, down, forward, given = sys.argv[sys.argv.index("--") + 1:][:5]
down, forward = float(down), float(forward)
bpy.ops.wm.read_factory_settings(use_empty=True)
with bpy.data.libraries.load(tmpl + "/template.blend", link=False) as (src, dst):
    dst.objects = src.objects
for o in dst.objects:
    bpy.context.scene.collection.objects.link(o)
rig = next(o for o in bpy.context.scene.objects if o.type == "ARMATURE")
body = max((o for o in rig.children if o.type == "MESH"), key=lambda o: len(o.data.vertices))
if down or forward:
    for side, sign in (("l", 1), ("r", -1)):
        # each upper arm turned down about the front axis at its shoulder, and before that each
        # forearm forward about the up axis at its elbow (its parent standing at rest then)
        for bone, axis, degrees in (("upperarm_", "Y", sign * down), ("lowerarm_", "Z", -sign * forward)):
            pb = rig.pose.bones[bone + side]
            at, rest = pb.bone.head_local, pb.bone.matrix_local
            turn = Matrix.Translation(at) @ Matrix.Rotation(math.radians(degrees), 4, axis) @ Matrix.Translation(-at)
            pb.matrix_basis = rest.inverted() @ turn @ rest
    bpy.context.view_layer.update()
    body.data = bpy.data.meshes.new_from_object(body.evaluated_get(bpy.context.evaluated_depsgraph_get()))
for m in list(body.modifiers):
    body.modifiers.remove(m)
mw = body.matrix_world.copy()
body.parent = None
body.matrix_world = mw
body.vertex_groups.clear()
for o in list(bpy.context.scene.objects):
    if o is not body:
        bpy.data.objects.remove(o)
bpy.ops.object.select_all(action="DESELECT")
body.select_set(True)
bpy.context.view_layer.objects.active = body
if given:
    body.data.materials.clear()
if given in ("painted", "mapped"):
    if not body.data.uv_layers:
        bpy.ops.object.mode_set(mode="EDIT")
        bpy.ops.mesh.select_all(action="SELECT")
        bpy.ops.uv.smart_project()
        bpy.ops.object.mode_set(mode="OBJECT")
    im = bpy.data.images.new("green", 64, 64)
    im.pixels = [0.1, 0.5, 0.2, 1.0] * (64 * 64)
    im.pack()
    m = bpy.data.materials.new("itsown")
    m.use_nodes = True
    p = m.node_tree.nodes["Principled BSDF"]
    p.inputs["Metallic"].default_value = 1.0
    n = m.node_tree.nodes.new("ShaderNodeTexImage")
    n.image = im
    m.node_tree.links.new(n.outputs["Color"], p.inputs["Base Color"])
    if given == "mapped":  # as glTF has it: roughness in green, metal in blue
        im = bpy.data.images.new("metal", 64, 64, is_data=True)
        im.pixels = [0.0, 0.6, 1.0, 1.0] * (64 * 64)
        im.pack()
        n = m.node_tree.nodes.new("ShaderNodeTexImage")
        n.image = im
        split = m.node_tree.nodes.new("ShaderNodeSeparateColor")
        m.node_tree.links.new(n.outputs["Color"], split.inputs[0])
        m.node_tree.links.new(split.outputs[1], p.inputs["Roughness"])
        m.node_tree.links.new(split.outputs[2], p.inputs["Metallic"])
    body.data.materials.append(m)
    for f in body.data.polygons:
        f.material_index = 0
bpy.ops.export_scene.gltf(filepath=out, use_selection=True, export_format="GLB", export_animations=False, export_skins=False)
`, tmpl, mesh, strconv.FormatFloat(down, 'f', -1, 64), strconv.FormatFloat(forward, 'f', -1, 64), given)

	cut := filepath.Join(dir, "cut.png")
	rgb, alpha := readPNG(t, filepath.Join(tmpl, "template.png")), readPNG(t, filepath.Join(tmpl, "template-alpha.png"))
	b := rgb.Bounds()
	img := image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := rgb.At(x, y).RGBA()
			_, _, _, a := alpha.At(x, y).RGBA()
			img.SetNRGBA(x, y, color.NRGBA{uint8(r >> 8), uint8(g >> 8), uint8(bl >> 8), uint8(a >> 8)})
		}
	}
	f, err := os.Create(cut)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()

	job, _ := json.Marshal(map[string]any{"template": tmpl, "mesh": mesh, "own": given != "", "picture": cut,
		"glb": filepath.Join(dir, "out.glb"), "poses": filepath.Join(dir, "poses.png")})
	jobPath := filepath.Join(dir, "job.json")
	if err := os.WriteFile(jobPath, job, 0o600); err != nil {
		t.Fatal(err)
	}
	rigPy, err := os.ReadFile(filepath.Join(head, "rig.py"))
	if err != nil {
		t.Fatal(err)
	}
	runBlender(t, blender, dir, string(rigPy), jobPath)
	rb := rigBody{dir: dir}
	if b, err := os.ReadFile(filepath.Join(dir, "result.json")); err != nil || json.Unmarshal(b, &rb.result) != nil {
		t.Fatalf("result.json: %v", err)
	}
	return rb
}

// The rig Head gives most of each finger bone's weight to its hand (rig.py's FINGER_KEEP): a
// generated hand's fingers are seldom where the template's are, and with all of it a fist
// crumpled a mitten hand into a lump and wrapped a zombie's long claw round on itself (Dec 8).
// Real Blender rigs the template's own body with the rig.py Chimera carries: no vertex follows
// its finger bones by more than that share, and the fingers still move. A body standing in the
// template's own T-pose has no arm turned to fit it (Dec 15).
func TestTheRigKeepsGeneratedFingersFromCurlingTooFar(t *testing.T) {
	blender := testBlender(t)
	rb := rigTheTemplatesOwnBody(t, blender, 0, 0, "")
	if rb.result.FingerKeep != 0.35 || rb.result.Bones < 20 {
		t.Fatalf("result.json: %+v", rb.result)
	}
	for _, side := range []string{"left", "right"} {
		arm, ok := rb.result.Arms[side]
		if !ok || len(arm.Turned) != 3 || arm.Turned[0] != 0 || arm.Turned[1] != 0 || arm.Turned[2] != 0 {
			t.Errorf("the T-pose body's %s arm: %+v, want it left as it is", side, arm)
		}
	}

	out := runBlender(t, blender, rb.dir, `import bpy, sys, json
glb = sys.argv[sys.argv.index("--") + 1]
bpy.ops.wm.read_factory_settings(use_empty=True)
bpy.ops.import_scene.gltf(filepath=glb)
mesh = next(o for o in bpy.context.scene.objects if o.type == "MESH" and o.find_armature())
names = [g.name for g in mesh.vertex_groups]
F = ("thumb", "index", "middle", "ring", "pinky")
most, moving, hands = 0.0, 0, 0
for v in mesh.data.vertices:
    tot = sum(g.weight for g in v.groups)
    if not tot:
        continue
    f = sum(g.weight for g in v.groups if names[g.group].lower().startswith(F)) / tot
    most, moving = max(most, f), moving + (f > 0.05)
    hands += any(names[g.group].lower().startswith("hand") and g.weight > 0 for g in v.groups)
print("HANDS " + json.dumps({"most": most, "moving": moving, "hands": hands}))
`, filepath.Join(rb.dir, "out.glb"))
	var got struct {
		Most          float64
		Moving, Hands int
	}
	i := strings.Index(out, "HANDS ")
	if i < 0 || json.Unmarshal([]byte(strings.SplitN(out[i+6:], "\n", 2)[0]), &got) != nil {
		t.Fatalf("no answer:\n%s", tail(out, 2000))
	}
	if got.Most > 0.37 || got.Moving < 50 || got.Hands < got.Moving {
		t.Fatalf("finger weights: at most %.2f of a vertex (want 0.35), %d vertices move with their fingers, %d with a hand", got.Most, got.Moving, got.Hands)
	}
}

// A drawing's character often holds its arms down (an A-pose): with the template's T-pose bones
// the hands took the thighs' weights and stayed with the legs when the clips swung the arms (4 of
// the 23 characters on the shelf, Dec 15), and many reach their forearms forward of the
// template's, which leaves the hand joints behind the hands. rig.py turns the template's arms to
// fit before it copies the weights, then straightens the character into the template's T-pose.
// Real Blender rigs the template's own body with its arms turned 45 degrees down and its
// forearms 25 forward: rig.py finds each within a few degrees on both sides, the rigged character
// stands on the template's own T-pose body again, its hands weighted to the hand bones where the
// template's own are, nothing beside the hips on a thigh.
func TestTheRigFitsArmsHeldDown(t *testing.T) {
	blender := testBlender(t)
	rb := rigTheTemplatesOwnBody(t, blender, 45, 25, "")
	for _, side := range []string{"left", "right"} {
		arm, ok := rb.result.Arms[side]
		if !ok || len(arm.Turned) != 3 || arm.Turned[0] < 40 || arm.Turned[0] > 50 || arm.Turned[1] < 19 || arm.Turned[1] > 31 ||
			arm.Turned[2] < -8 || arm.Turned[2] > 8 {
			t.Errorf("the %s arm held 45 degrees down with its forearm 25 forward: turned %+v (down, forward, bend)", side, arm.Turned)
		}
	}
	head, _ := filepath.Abs(filepath.Join("builtin-heads", "rig-transfer", "templates", "open-male"))
	out := runBlender(t, blender, rb.dir, `import bpy, sys, json
import numpy as np
from mathutils import Vector
from mathutils.bvhtree import BVHTree
glb, tmpl = sys.argv[sys.argv.index("--") + 1:][:2]
bpy.ops.wm.read_factory_settings(use_empty=True)
with bpy.data.libraries.load(tmpl + "/template.blend", link=False) as (src, dst):
    dst.objects = src.objects
for o in dst.objects:
    bpy.context.scene.collection.objects.link(o)
trig = next(o for o in bpy.context.scene.objects if o.type == "ARMATURE")
tbody = max((o for o in trig.children if o.type == "MESH"), key=lambda o: len(o.data.vertices))
tbody.data.calc_loop_triangles()
surface = BVHTree.FromPolygons([tbody.matrix_world @ v.co for v in tbody.data.vertices], [t.vertices[:] for t in tbody.data.loop_triangles])
F = ("hand", "thumb", "index", "middle", "ring", "pinky")


def hands_of(ob):
    """Each side's points weighted at least half to its hand and fingers."""
    names, out = [g.name for g in ob.vertex_groups], {}
    for v in ob.data.vertices:
        for side in ("l", "r"):
            if sum(g.weight for g in v.groups if names[g.group].lower().startswith(F) and names[g.group].endswith("_" + side)) >= 0.5:
                out.setdefault(side, []).append(ob.matrix_world @ v.co)
    return out


template_hands = {side: sum(p, Vector()) / len(p) for side, p in hands_of(tbody).items()}
for o in list(bpy.context.scene.objects):
    bpy.data.objects.remove(o)
bpy.ops.import_scene.gltf(filepath=glb)
rig = next(o for o in bpy.context.scene.objects if o.type == "ARMATURE")
mesh = next(o for o in bpy.context.scene.objects if o.type == "MESH" and o.find_armature())
names = [g.name for g in mesh.vertex_groups]
at = [mesh.matrix_world @ v.co for v in mesh.data.vertices]
off = sorted(surface.find_nearest(p)[3] for p in at)
hands, legs = hands_of(mesh), 0
for v, p in zip(mesh.data.vertices, at):
    if not v.groups:
        continue
    strongest = names[max(v.groups, key=lambda g: g.weight).group]
    if strongest.startswith(("thigh", "calf")):
        b = rig.data.bones[strongest]
        a, c = rig.matrix_world @ b.head_local, rig.matrix_world @ b.tail_local
        t = max(0.0, min(1.0, (p - a).dot(c - a) / (c - a).length_squared))
        legs += (p - (a + (c - a) * t)).length > 0.2
out = {"off95": off[int(0.95 * (len(off) - 1))], "legs_far": legs}
for side in ("l", "r"):
    pts = hands.get(side, [])
    centre = sum(pts, Vector()) / len(pts) if pts else Vector((0, 0, 0))
    out["hand_" + side] = [len(pts), (centre - template_hands[side]).length]
print("FIT " + json.dumps(out))
`, filepath.Join(rb.dir, "out.glb"), head)
	var got struct {
		Off95   float64    `json:"off95"`
		LegsFar int        `json:"legs_far"`
		HandL   [2]float64 `json:"hand_l"`
		HandR   [2]float64 `json:"hand_r"`
	}
	i := strings.Index(out, "FIT ")
	if i < 0 || json.Unmarshal([]byte(strings.SplitN(out[i+4:], "\n", 2)[0]), &got) != nil {
		t.Fatalf("no answer:\n%s", tail(out, 2000))
	}
	if got.Off95 > 0.02 {
		t.Errorf("the rigged character stands %.3f m off the template's own body (95%% of its vertices); want it straightened onto it", got.Off95)
	}
	for side, h := range map[string][2]float64{"left": got.HandL, "right": got.HandR} {
		if h[0] < 100 || h[1] > 0.06 {
			t.Errorf("the %s hand: %.0f vertices weighted to it, their middle %.3f m from the template's own hand's", side, h[0], h[1])
		}
	}
	if got.LegsFar > 0 {
		t.Errorf("%d vertices beside the hips follow a thigh or calf", got.LegsFar)
	}
}

func readPNG(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}
