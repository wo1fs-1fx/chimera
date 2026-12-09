package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The rig Head gives most of each finger bone's weight to its hand (rig.py's FINGER_KEEP): a
// generated hand's fingers are seldom where the template's are, and with all of it a fist
// crumpled a mitten hand into a lump and wrapped a zombie's long claw round on itself (Dec 8).
// Real Blender rigs the template's own body with the rig.py Chimera carries: no vertex follows
// its finger bones by more than that share, and the fingers still move.
func TestTheRigKeepsGeneratedFingersFromCurlingTooFar(t *testing.T) {
	blender := testBlender(t)
	head, err := filepath.Abs(filepath.Join("builtin-heads", "rig-transfer"))
	if err != nil {
		t.Fatal(err)
	}
	tmpl := filepath.Join(head, "templates", "open-male")
	dir := t.TempDir()
	run := func(script string, args ...string) string {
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

	// The template's body alone stands in for a 3D Head's bare shape.
	mesh := filepath.Join(dir, "mesh.glb")
	run(`import bpy, sys
tmpl, out = sys.argv[sys.argv.index("--") + 1:][:2]
bpy.ops.wm.read_factory_settings(use_empty=True)
with bpy.data.libraries.load(tmpl + "/template.blend", link=False) as (src, dst):
    dst.objects = src.objects
for o in dst.objects:
    bpy.context.scene.collection.objects.link(o)
rig = next(o for o in bpy.context.scene.objects if o.type == "ARMATURE")
body = max((o for o in rig.children if o.type == "MESH"), key=lambda o: len(o.data.vertices))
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
bpy.ops.export_scene.gltf(filepath=out, use_selection=True, export_format="GLB", export_animations=False, export_skins=False)
`, tmpl, mesh)

	// Its own picture, cut out by its own outline, as cutout.py would cut a drawing over it.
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

	glb := filepath.Join(dir, "out.glb")
	job, _ := json.Marshal(map[string]string{"template": tmpl, "mesh": mesh, "picture": cut, "glb": glb, "poses": filepath.Join(dir, "poses.png")})
	jobPath := filepath.Join(dir, "job.json")
	if err := os.WriteFile(jobPath, job, 0o600); err != nil {
		t.Fatal(err)
	}
	rigPy, err := os.ReadFile(filepath.Join(head, "rig.py"))
	if err != nil {
		t.Fatal(err)
	}
	run(string(rigPy), jobPath)
	var result struct {
		FingerKeep float64 `json:"finger_keep"`
		Bones      int     `json:"bones"`
	}
	if b, err := os.ReadFile(filepath.Join(dir, "result.json")); err != nil || json.Unmarshal(b, &result) != nil || result.FingerKeep != 0.35 || result.Bones < 20 {
		t.Fatalf("result.json: %+v %v", result, err)
	}

	out := run(`import bpy, sys, json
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
`, glb)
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
