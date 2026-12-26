package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Where a 3D tool in the network gives its models good textures all round, it makes a character's model too, from the
// drawing in the rig's pose, and this computer only rigs it. When that fails, or the rig Head can't take a model, or no
// tool paints well, the rig Head builds the shape itself as before.
func TestACharactersModelComesFromTheToolThatPaintsWell(t *testing.T) {
	pic := propPicture(t)
	glb, _, err := cardGLB("x", mustCut(t), 2)
	if err != nil {
		t.Fatal(err)
	}
	fx4 := assetMaker{Device: "fx4", Name: "FX4", Image: "edit", Draw: "edit", Edits: true, Mesh: "textured", Paints: true}
	studio := assetMaker{Name: "Studio", Rig: "rig", Mesh: "bare", RigGiven: true}
	old := studio
	old.RigGiven = false
	plain := fx4
	plain.Paints = false
	drawsOver := fx4
	drawsOver.Edits = false
	for _, c := range []struct {
		what   string
		makers []assetMaker
		mesh   func() ([]StepFile, error)
		steps  string // what ran, in order
		given  bool   // the rig got the model
	}{
		{"made there, rigged here", []assetMaker{studio, fx4}, func() ([]StepFile, error) { return []StepFile{{Name: "m.glb", Data: glb}}, nil }, "fx4 edit, fx4 textured,  rig", true},
		{"it fails there", []assetMaker{studio, fx4}, func() ([]StepFile, error) { return nil, errors.New("out of memory") }, "fx4 edit, fx4 textured,  rig", false},
		{"it gives no model", []assetMaker{studio, fx4}, func() ([]StepFile, error) { return []StepFile{{Name: "p.png", Data: pic}}, nil }, "fx4 edit, fx4 textured,  rig", false},
		{"a rig Head that takes only a drawing", []assetMaker{old, fx4}, nil, "fx4 edit,  rig", false},
		{"no tool paints well", []assetMaker{studio, plain}, nil, "fx4 edit,  rig", false},
		{"its picture tool draws over a picture", []assetMaker{studio, drawsOver}, func() ([]StepFile, error) { return []StepFile{{Name: "m.glb", Data: glb}}, nil }, "fx4 edit, fx4 textured,  rig", true},
	} {
		var mu sync.Mutex
		var ran []string
		var last float64
		run := &assetRun{makers: c.makers, pose: pic, progress: func(_ string, f float64) {
			mu.Lock()
			if f < last-1e-9 {
				t.Errorf("%s: it went back from %.2f to %.2f", c.what, last, f)
			}
			last = f
			mu.Unlock()
		}, run: func(_ context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
			var in struct {
				Request     string
				Image, Mesh *struct {
					Name string
					Data []byte `json:"data_base64"`
				}
				Options map[string]any
			}
			if err := json.Unmarshal(input, &in); err != nil {
				t.Error(err)
			}
			mu.Lock()
			ran = append(ran, m.Device+" "+head)
			mu.Unlock()
			progress("", 0.5)
			switch head {
			case "textured":
				if o := in.Options; o["texture"] != true || o["faces"] != 40000. || o["upright"] != false || in.Image == nil || string(in.Image.Data) != string(pic) {
					t.Errorf("%s: the 3D tool was asked for %v", c.what, in.Options)
				}
				files, err := c.mesh()
				return files, "", err
			case "rig":
				if in.Image == nil || string(in.Image.Data) != string(pic) || (in.Mesh != nil) != c.given || c.given && string(in.Mesh.Data) != string(glb) {
					t.Errorf("%s: the rig got %v and %v", c.what, in.Image != nil, in.Mesh != nil)
				}
				return []StepFile{{Name: "x_rigged.glb", Data: glb}, {Name: "x_poses.png", Data: pic}}, "Rigged.", nil
			}
			start := map[bool]string{true: "Dress up and repaint the grey mannequin in this picture as a marine in a ghillie suit. Its two arms stay exactly where they are, ", false: "a marine in a ghillie suit. Full body, front view, "}[m.Edits]
			if !strings.HasPrefix(in.Request, start) {
				t.Errorf("%s: the drawing was asked for with %q", c.what, in.Request)
			}
			return []StepFile{{Name: "p.png", Data: pic}}, "", nil
		}}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		made := run.Make(ctx, []assetAsk{{Name: "marine", Kind: kindCharacter, Look: "a marine in a ghillie suit"}})
		cancel()
		if len(made) != 1 || made[0].err != nil || made[0].made.Facts.Character == nil {
			t.Fatalf("%s: %+v", c.what, made[0].err)
		}
		if got := strings.Join(ran, ", "); got != c.steps {
			t.Errorf("%s: %s", c.what, got)
		}
	}

	// One that's to have more than two arms isn't told of its two.
	if w := characterPicture("a four-armed stone idol", true); !strings.HasPrefix(w, "Replace the grey mannequin in this picture with a four-armed stone idol. ") || strings.Contains(w, "two arms") {
		t.Errorf("a four-armed idol: %q", w)
	}

	// Nor is one whose face isn't to be seen told of a face: a tool opened an astronaut's visor for it.
	for look, face := range map[string]bool{
		"an astronaut in a white suit, gold visor": false, "a knight in black armour, closed helmet": false, "a skeleton in rags": false, "a masked thief": false, "a hooded monk": false,
		"a marine in a ghillie suit": true, "a knight without a helmet, red beard": true, "a knight, no helm, silver hair": true, "an unmasked thief": true, "a fishmonger's boy": true,
	} {
		w := characterPicture(look, true)
		if strings.Contains(w, "Its head, face and hands become the new figure's own, in natural colours: nothing grey") != face || !face && !strings.Contains(w, "background. Its hands become the new figure's own: nothing grey of the mannequin is left. Keep the same pose") {
			t.Errorf("%s: %q", look, w)
		}
	}

	// The model hears it, and FX4 isn't left waiting while the pictures for its shapes are still to be drawn.
	one := []assetAsk{{Name: "marine", Kind: kindCharacter}}
	if got := makersWords(one, []assetMaker{studio, fx4}, false); got != "(the pictures and 3D shapes on FX4; the characters rigged and the rest on this computer)" {
		t.Error(got)
	}
	if got := makersWords(one, []assetMaker{old, fx4}, false); got != "(the pictures on FX4; the characters rigged and the rest on this computer)" {
		t.Error(got)
	}
	step := func(i int, kind, assetKind string) *assetStep {
		return &assetStep{job: &assetJob{idx: i, made: assetMade{assetAsk: assetAsk{Name: string(rune('a' + i)), Kind: assetKind}}}, kind: kind, avoid: map[string]bool{}}
	}
	draws := studio
	draws.Draw, draws.Image = "pic", "pic"
	shapes := assetMaker{Device: "fx4", Name: "FX4", Mesh: "textured", Paints: true}
	for _, c := range []struct {
		here assetMaker
		want string
	}{{draws, "draw b"}, {assetMaker{Name: "Studio", Rig: "rig", Mesh: "bare", Draw: "pic", Image: "pic"}, "rig a"}} {
		r := &assetRun{makers: []assetMaker{c.here, shapes}}
		r.setup()
		r.ready = []*assetStep{step(0, "rig", kindCharacter), step(1, "draw", kindCharacter)}
		if s := r.nextLocked(c.here); s == nil || s.kind+" "+s.job.made.Name != c.want {
			t.Errorf("a rig Head that takes a model: %v: this computer takes %+v, want %s", c.here.RigGiven, s, c.want)
		}
	}
}

// What a computer's Heads say of themselves decides both: a picture tool that edits, and a rig Head that takes a model.
func TestWhatMakesCharactersIsReadFromTheHeads(t *testing.T) {
	var m assetMaker
	m.add([]PluginInfo{{ID: "klein", Have: true, OptionalInput: true, Accepts: []string{"image/png"}, Produces: []string{"image/png"}, Caps: []string{"image-generation", "image-edit"}},
		{ID: "zimage", Have: true, OptionalInput: true, Accepts: []string{"image/png"}, Produces: []string{"image/png"}, TaskKinds: []string{"image-generation"}}})
	if m.Draw != "klein" || !m.Edits {
		t.Errorf("%+v", m)
	}
	m = assetMaker{}
	m.add([]PluginInfo{{ID: "zimage", Have: true, OptionalInput: true, Accepts: []string{"image/png"}, Produces: []string{"image/png"}, TaskKinds: []string{"image-generation"}}})
	if m.Draw != "zimage" || m.Edits {
		t.Errorf("%+v", m)
	}
	b, err := os.ReadFile(filepath.Join("builtin-heads", "rig-transfer", "run.py"))
	if err != nil || !strings.Contains(string(b), "GIVEN = \""+rigsGiven+"\"") {
		t.Errorf("the rig Head Chimera carries doesn't say %q", rigsGiven)
	}
	if in := string(rigInput("x", []byte("drawing"), make([]byte, pluginInputMax))); strings.Contains(in, `"mesh"`) || !strings.Contains(in, `"image"`) {
		t.Error("a model that's too big for a step went along")
	}
}

// The rig Head's own script: given a model, it asks its 3D tool for nothing, and has rig.py keep that model's textures.
func TestTheRigHeadTakesAModelItIsGiven(t *testing.T) {
	py := findPython()
	if py == "" || runtime.GOOS == "windows" {
		t.Skip("runs with this computer's Python")
	}
	dir := t.TempDir()
	cutter := filepath.Join(dir, "python")
	os.WriteFile(cutter, []byte("#!/bin/sh\necho '{\"coverage\": 0.95, \"size\": [10, 10]}'\n"), 0o755)
	for _, given := range []string{"R0xC", ""} { // "GLB"
		cmd := exec.Command(py, "-B", "-c", `
import json, os, sys, types
sys.path.insert(0, sys.argv[1])
import run
run.shape3d = lambda: (types.SimpleNamespace(job_env=lambda cache: dict(os.environ, NUMBA_CACHE_DIR=cache)), "")
run.shape_python = lambda module: sys.argv[2]
run.probe = lambda: {"have": True}
seen = {}
def shape(path, req, out, span):
    seen["shape"] = req["options"]
    open(os.path.join(out, "made.glb"), "wb").write(b"MADE")
    return {"ok": True, "files": [{"path": "made.glb"}]}
def blend(job_path, cache, span):
    job = json.load(open(job_path))
    seen.update(own=job["own"], mesh=open(job["mesh"], "rb").read().decode(), begins=span[0])
    open(job["glb"], "wb").write(b"rigged")
    json.dump({"faces": 40000, "bones": 59, "clips": ["Idle"], "framed": True, "own": job["own"], "arms": {}}, open(os.path.join(os.path.dirname(job_path), "result.json"), "w"))
run.run_shape, run.run_blender = shape, blend
sys.modules["viewer"] = types.SimpleNamespace(write=lambda *a: None)
open(os.path.join(sys.argv[3], "cutout.png"), "w").close()
real = open
def cut(path, *a, **k):  # what cutout.py would have left
    if str(path).endswith("cutout.png") and not os.path.exists(path):
        real(path, "w").close()
    return real(path, *a, **k)
run.open = cut
req = {"image": {"name": "marine.png", "data_base64": "eA=="}, "options": {}}
if sys.argv[4]:
    req["mesh"] = {"name": "marine.glb", "data_base64": sys.argv[4]}
answer, _ = run.run(req, sys.argv[3])
print("ANSWER " + json.dumps([answer.get("ok"), answer.get("summary") or answer.get("error"), seen]))
`, filepath.Join("builtin-heads", "rig-transfer"), cutter, dir, given)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir}
		out, err := cmd.CombinedOutput()
		_, line, _ := strings.Cut(string(out), "ANSWER ")
		var got []any
		if err != nil || json.Unmarshal([]byte(line), &got) != nil || got[0] != true {
			t.Fatalf("%v\n%s", err, out)
		}
		says, seen := got[1].(string), got[2].(map[string]any)
		if given != "" {
			if seen["shape"] != nil || seen["own"] != true || seen["mesh"] != "GLB" || !strings.Contains(says, "(the model it was given, with its own textures)") {
				t.Errorf("given a model: %v, %s", seen, says)
			}
		} else if seen["shape"] == nil || seen["own"] != false || seen["mesh"] != "MADE" || !strings.Contains(says, "(seed ") || seen["begins"].(float64) < .5 {
			t.Errorf("given none: %v, %s", seen, says)
		}
	}
}

// Real Blender: a model that comes painted keeps its pictures, its metal toned down, and gets the skeleton and the
// animations as any other. One that comes bare all the same is painted from its drawing.
func TestTheRigKeepsAGivenModelsTextures(t *testing.T) {
	blender := testBlender(t)
	for _, c := range []struct {
		given, material string
		own             bool
		metal           float64
		mapped          bool
	}{{"painted", "itsown", true, 0.5, false}, {"mapped", "itsown", true, 0.5, true}, {"bare", "character", false, 0, false}} {
		rb := rigTheTemplatesOwnBody(t, blender, 0, 0, c.given)
		b, err := os.ReadFile(filepath.Join(rb.dir, "out.glb"))
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Materials []struct {
				Name string
				Pbr  struct {
					MetallicFactor           *float64
					BaseColorTexture         *struct{ Index int }
					MetallicRoughnessTexture *struct{ Index int }
				} `json:"pbrMetallicRoughness"`
			}
			Skins, Animations []json.RawMessage
			Meshes            []struct {
				Primitives []struct{ Attributes map[string]int }
			}
		}
		if err := json.Unmarshal(b[20:20+int(binary.LittleEndian.Uint32(b[12:]))], &doc); err != nil {
			t.Fatal(err)
		}
		if rb.result.Own != c.own || rb.result.Bones < 20 || len(doc.Skins) != 1 || len(doc.Animations) < 14 || len(doc.Materials) != 1 || doc.Materials[0].Name != c.material || doc.Materials[0].Pbr.BaseColorTexture == nil {
			t.Fatalf("%s: %+v, %d skins, %d animations, materials %+v", c.given, rb.result, len(doc.Skins), len(doc.Animations), doc.Materials)
		}
		if _, ok := doc.Meshes[0].Primitives[0].Attributes["JOINTS_0"]; !ok {
			t.Errorf("%s: no bones hold it", c.given)
		}
		if m := doc.Materials[0].Pbr.MetallicFactor; m == nil || math.Abs(*m-c.metal) > 1e-6 {
			t.Errorf("%s: metal %v, want %v", c.given, m, c.metal)
		}
		if (doc.Materials[0].Pbr.MetallicRoughnessTexture != nil) != c.mapped {
			t.Errorf("%s: its picture of where it's metal: %+v", c.given, doc.Materials[0].Pbr)
		}
	}
}

// A character's bar goes on evenly from one computer to the next: drawn, modelled, rigged.
func TestACharactersBarGoesOnFromStepToStep(t *testing.T) {
	j := &assetJob{made: assetMade{assetAsk: assetAsk{Kind: kindCharacter}}}
	at := func(kind string, f float64) float64 {
		return math.Round(100*stepPart(&assetStep{job: j, kind: kind}, f)) / 100
	}
	if a := []float64{at("draw", 0), at("draw", 1), at("mesh", 0), at("mesh", 1)}; !slices.Equal(a, []float64{0, 0.2, 0.2, 0.85}) {
		t.Errorf("drawn and modelled: %v", a)
	}
	if a, b := at("rig", 0), at("rig", 1); a != 0.2 || b != 1 {
		t.Errorf("rigged from its drawing: %v to %v", a, b)
	}
	j.mesh = []byte("glTF")
	if a, b := at("rig", 0), at("rig", 1); a != 0.85 || b != 1 {
		t.Errorf("rigged with a model of its own: %v to %v", a, b)
	}
}

// The step that holds a model's colours to its drawing is the same in the prop finisher and in the rig Head, which
// can't read each other's files.
func TestTheColourStepIsTheSameInBoth(t *testing.T) {
	part := func(file, from, to string) string {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		_, s, ok := strings.Cut(string(b), from)
		s, _, ok2 := strings.Cut(s, to)
		if !ok || !ok2 || len(s) < 4000 {
			t.Fatalf("%s has no such part", file)
		}
		return strings.TrimSpace(s)
	}
	const from = "# ---------- a 3D tool's own colours, held to the drawing's ----------"
	if part("asset_finish.py", from, "# ---------- size, pivot and facing ----------") != part(filepath.Join("builtin-heads", "rig-transfer", "rig.py"), from, "# ---------- painting it from its picture ----------") {
		t.Error("they differ")
	}
}
