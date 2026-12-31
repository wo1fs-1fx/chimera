package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Set 4 goes out as it did before set 5 came (hashed from the tree before Nov 30's
// change), and set 5 is set 4's ten, the same bytes, with make_assets and asset_status.
func TestToolSetFive(t *testing.T) {
	s := EngineSpec{Name: "Fake Flash"}
	notes := "Notes the person keeps for their chats follow.\n\nAbout the person (their memory, written by them):\n- I model machines in Blender 5.2"
	skills := []string{"- platformer: a side view platform game"}
	for name, c := range map[string]struct{ got, want string }{
		"set 4's definitions":    {sha(string(toolDefsFor(toolSetEdit))), "9ce5cacbe8e66002888d93bfb1fead429946f94845e7596a44a29017c9256f12"},
		"set 4's note":           {sha(s.modelNoteWith(toolSetEdit, skills, notes)), "4c41b6b1c312ac73f02c5d3d0f5e83711e165fe1d8804d516367f8a1ab586b4c"},
		"set 4's note, no notes": {sha(s.modelNoteWith(toolSetEdit, nil, "")), "7ab152d4847901d411ae937bae676999bd38ab6edf13f78a5d433169d92db5a0"},
	} {
		if c.got != c.want {
			t.Errorf("%s changed: %s", name, c.got)
		}
	}
	if toolList(toolSetAssets) != "list_files, read_file, search_files, look_at, write_file, run_script, check_page, ask_computer, read_skill, edit_file, make_assets and asset_status" {
		t.Fatalf("set 5: %s", toolList(toolSetAssets))
	}
	five, four := string(toolDefsFor(toolSetAssets)), string(toolDefsFor(toolSetEdit))
	if !strings.HasPrefix(five, strings.TrimSuffix(four, "\n]")+",\n") {
		t.Fatal("set 5 doesn't start with set 4's bytes")
	}
	var defs []struct {
		Function struct {
			Name       string          `json:"name"`
			Parameters json.RawMessage `json:"parameters"`
		} `json:"function"`
	}
	if err := json.Unmarshal(toolDefsFor(toolSetAssets), &defs); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range defs {
		names = append(names, d.Function.Name)
	}
	if !slices.Equal(names, toolSetNames[toolSetAssets]) {
		t.Fatalf("set 5's definitions: %v", names)
	}
	note := s.modelNoteWith(toolSetAssets, skills, "")
	for _, want := range []string{toolsSentenceAssets + ": list_files", "edit_file changes part of a file there", "read_skill reads one of Chimera's skills, listed below. make_assets has Chimera make the models",
		"asset_status says how they're going or waits for them.", "The skills:\n- platformer"} {
		if !strings.Contains(note, want) {
			t.Errorf("set 5's note lacks %q", want)
		}
	}
	if toolSetOfNote(note) != toolSetAssets || toolSetOfNote(s.modelNoteWith(toolSetEdit, skills, "")) != toolSetEdit {
		t.Error("the notes don't say their sets")
	}
	for args, want := range map[string]string{`{}`: "Seeing how the assets are going…", `{"wait_seconds": 30}`: "Waiting for the assets…"} {
		if got := toolStatus("asset_status", []byte(args), ""); got != want {
			t.Errorf("asset_status %s: %q", args, got)
		}
	}
	// A chat with set 4 can't call them, and is told newer chats can.
	ts := &toolSet{app: &App{}, folder: t.TempDir(), set: toolSetEdit}
	if res, _, bad := toolCall(t, ts, "make_assets", `{"assets": []}`); !bad || !strings.Contains(res, `There's no tool called "make_assets" in this chat`) || !strings.Contains(res, "Newer chats have more") {
		t.Fatalf("set 4: %q", res)
	}
}

// Which step a computer takes: a look first, then one only it can do (this one draws the
// next character before a 3D shape another computer could make, Nov 30), then what
// finishes an asset; and while an engine writes here, it leaves pictures and 3D shapes
// to the other computer.
func TestWhoTakesWhichAssetStep(t *testing.T) {
	studio := assetMaker{Name: "Studio", Image: "pic", Draw: "pic", Mesh: "mesh", Rig: "rig"}
	fx4 := assetMaker{Device: "fx4", Name: "FX4", Image: "comfy", Mesh: "hy3d"}
	job := func(i int, name, kind string) *assetJob {
		return &assetJob{idx: i, made: assetMade{assetAsk: assetAsk{Name: name, Kind: kind}}}
	}
	c1, c2, crate, rifle := job(0, "c1", kindCharacter), job(1, "c2", kindCharacter), job(2, "crate", kindObject), job(3, "rifle", kindWeapon)
	step := func(j *assetJob, kind string) *assetStep {
		return &assetStep{job: j, kind: kind, avoid: map[string]bool{}}
	}
	pick := func(r *assetRun, m assetMaker, ready ...*assetStep) string {
		r.setup()
		r.ready = ready
		s := r.nextLocked(m)
		if s == nil {
			return "nothing"
		}
		return s.kind + " " + s.job.made.Name
	}
	two := &assetRun{makers: []assetMaker{studio, fx4}}
	if got := pick(two, studio, step(crate, "mesh"), step(c2, "draw")); got != "draw c2" {
		t.Errorf("the Studio took %s, not the next character's drawing", got)
	}
	if got := pick(two, studio, step(crate, "mesh"), step(c2, "draw"), step(c1, "rig")); got != "rig c1" {
		t.Errorf("a character's rig before its next one's drawing: %s", got)
	}
	if got := pick(two, fx4, step(crate, "mesh"), step(c2, "draw")); got != "mesh crate" {
		t.Errorf("FX4 took %s", got)
	}
	if got := pick(two, studio, step(crate, "mesh"), step(rifle, "look"), step(c2, "draw")); got != "look rifle" {
		t.Errorf("a look first: %s", got)
	}
	failed := step(crate, "mesh")
	failed.avoid["fx4"] = true // it failed on FX4: the Studio's alone now, so it finishes the crate first
	if got := pick(two, studio, step(c2, "draw"), failed); got != "mesh crate" {
		t.Errorf("after FX4 failed it: %s", got)
	}
	// FX2 can only make 3D shapes and has nothing to do: the Studio draws a prop's picture
	// for it before its own characters (on Nov 30 FX2 waited 11 minutes); a plant's
	// picture doesn't feed it, and once FX2 has a shape waiting the Studio goes back to its own.
	shapesOnly := assetMaker{Device: "fx2", Name: "FX2", Mesh: "hy3d-glb"}
	feed := &assetRun{makers: []assetMaker{studio, shapesOnly}}
	oak := job(4, "oak", kindPlant)
	if got := pick(feed, studio, step(c1, "draw"), step(oak, "picture"), step(crate, "picture")); got != "picture crate" {
		t.Errorf("with FX2 waiting: %s", got)
	}
	if got := pick(feed, studio, step(c1, "draw"), step(oak, "picture")); got != "draw c1" {
		t.Errorf("a plant doesn't feed FX2: %s", got)
	}
	if got := pick(feed, studio, step(c1, "draw"), step(crate, "picture"), step(rifle, "mesh")); got != "draw c1" {
		t.Errorf("with a shape waiting for FX2: %s", got)
	}
	alone := &assetRun{makers: []assetMaker{studio}} // by itself it goes as before
	if got := pick(alone, studio, step(c2, "draw"), step(crate, "mesh")); got != "mesh crate" {
		t.Errorf("alone: %s", got)
	}

	// An engine writing here: the Studio leaves the crate to FX4 and rigs.
	var writing atomic.Bool
	writing.Store(true)
	spared := &assetRun{makers: []assetMaker{studio, fx4}, spare: writing.Load}
	if got := pick(spared, studio, step(crate, "picture"), step(rifle, "mesh")); got != "nothing" {
		t.Errorf("the Studio took %s while its engine wrote", got)
	}
	if got := pick(spared, studio, step(crate, "picture"), step(c1, "rig")); got != "rig c1" {
		t.Errorf("it still rigs: %s", got)
	}
	gone := step(crate, "picture")
	gone.avoid["fx4"] = true
	if got := pick(spared, studio, gone); got != "picture crate" {
		t.Errorf("what FX4 couldn't do: %s", got)
	}
	if got := pick(&assetRun{makers: []assetMaker{studio}, spare: writing.Load}, studio, step(crate, "picture")); got != "picture crate" {
		t.Errorf("with no other computer: %s", got)
	}
	writing.Store(false) // it waits for them, or has answered: the Studio helps
	if got := pick(spared, studio, step(crate, "picture")); got != "picture crate" {
		t.Errorf("once its engine waits: %s", got)
	}
}

// make_assets says which computer does what, not more than it does.
func TestMakersWordsSayWhoDoesWhat(t *testing.T) {
	here := assetMaker{Name: "FX3", Image: "z", Draw: "z", Mesh: "h", Rig: "r"}
	shapes := assetMaker{Device: "fx2", Name: "FX2", Mesh: "hy"}
	both := assetMaker{Device: "fx2", Name: "FX2", Image: "z", Draw: "z", Mesh: "hy"}
	game := []assetAsk{{Name: "marine", Kind: kindCharacter}, {Name: "rifle", Kind: kindWeapon}, {Name: "sky", Kind: kindSky}}
	for _, c := range []struct {
		makers []assetMaker
		asks   []assetAsk
		spare  bool
		want   string
	}{
		{[]assetMaker{here, shapes}, game, true, "(the 3D shapes on FX2 while you write here; the characters rigged and the rest on this computer)"},
		{[]assetMaker{here, both}, game[1:], false, "(the pictures and 3D shapes on FX2; the rest on this computer)"},
		{[]assetMaker{here, shapes}, game[2:], true, "on this computer"},
		{[]assetMaker{here, {Name: "this computer", Looker: true}}, game, true, "on this computer"},
	} {
		if got := makersWords(c.asks, c.makers, c.spare); got != c.want {
			t.Errorf("%v: %q", c.makers, got)
		}
	}
}

// A look runs in a lane of its own while this computer's GPU lane rigs, when the vision
// model has room; with none, it waits for the GPU lane.
func TestALookDoesntWaitBehindARig(t *testing.T) {
	glb, _, err := cardGLB("x", mustCut(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	pic := propPicture(t)
	for _, room := range []bool{true, false} {
		looked := make(chan struct{})
		var mu sync.Mutex
		var during bool // the look came while the rig was running
		rigging := false
		run := &assetRun{
			makers: []assetMaker{{Name: "Studio", Image: "pic", Draw: "pic", Rig: "rig"}, {Device: "fx4", Name: "FX4", Image: "pic", Mesh: "mesh"}},
			pose:   pic,
			run: func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
				switch head {
				case "rig":
					mu.Lock()
					rigging = true
					mu.Unlock()
					select { // the rig takes a while: until the look, or 1.5 s
					case <-looked:
					case <-time.After(1500 * time.Millisecond):
					}
					mu.Lock()
					rigging = false
					mu.Unlock()
					return []StepFile{{Name: "x_rigged.glb", Data: glb}}, "", nil
				case "mesh":
					return []StepFile{{Name: "m.glb", Data: glb}}, "", nil
				}
				if m.Device == "fx4" {
					time.Sleep(200 * time.Millisecond) // FX4 draws the rifle while the Studio rigs
				}
				return []StepFile{{Name: "p.png", Data: pic}}, "", nil
			},
			look: func(ctx context.Context, kind string, cut []byte) (assetSeen, bool) {
				mu.Lock()
				during = rigging
				mu.Unlock()
				close(looked)
				return assetSeen{Facing: "right", Grip: &[2]float64{0.3, 0.6}, SideOn: true}, true
			},
			lookRoom: func() bool { return room },
			finish: func(ctx context.Context, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
				return mesh, finishFacts{Size: [3]float64{0.1, 0.2, 0.9}, Triangles: 10, Grip: true, Outline: 1}, nil
			},
		}
		jobs := run.Make(context.Background(), []assetAsk{{Name: "hero", Kind: kindCharacter, Look: "a hero"}, {Name: "rifle", Kind: kindWeapon, Look: "a rifle", Size: 0.9}})
		for _, j := range jobs {
			if j.err != nil {
				t.Fatalf("room %v: %s: %v", room, j.made.Name, j.err)
			}
		}
		if during != room {
			t.Errorf("room %v: the look came during the rig: %v", room, during)
		}
	}
}

// A look that takes its time (a computer that's busy) doesn't keep the one that makes the shapes waiting: the shape is
// made meanwhile, and the finishing waits for both. Only a vehicle that may have to be drawn once more waits first.
func TestAShapeDoesntWaitForALook(t *testing.T) {
	glb, _, err := cardGLB("x", mustCut(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what   string
		ask    assetAsk
		paints bool
		first  string // which of the two is over first when both could go on
	}{
		{"a rifle", assetAsk{Name: "rifle", Kind: kindWeapon, Look: "a rifle", Size: 0.9}, false, "shape"},
		{"a car from its corner", assetAsk{Name: "car", Kind: kindVehicle, Look: "a car", Size: 4}, true, "shape"},
		{"a car from its side", assetAsk{Name: "car", Kind: kindVehicle, Look: "a car", Size: 4}, false, "look"},
	} {
		var mu sync.Mutex
		var order []string
		did := func(s string) { mu.Lock(); defer mu.Unlock(); order = append(order, s) }
		shaped := make(chan struct{})
		run := &assetRun{
			makers: []assetMaker{{Name: "Studio"}, {Device: "fx4", Name: "FX4", Image: "pic", Mesh: "mesh", Paints: c.paints}},
			run: func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
				if head == "mesh" {
					did("shape")
					close(shaped)
					return []StepFile{{Name: "m.glb", Data: glb}}, "", nil
				}
				return []StepFile{{Name: "p.png", Data: propPicture(t)}}, "", nil
			},
			look: func(ctx context.Context, kind string, cut []byte) (assetSeen, bool) {
				select { // as long as the shape takes, or 0.7 s when that waits for the look
				case <-shaped:
				case <-time.After(700 * time.Millisecond):
				}
				did("look")
				return assetSeen{Facing: "left", SideOn: true}, true
			},
			lookRoom: func() bool { return true },
			finish: func(ctx context.Context, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
				did("finish " + job.Facing)
				return mesh, finishFacts{Size: [3]float64{0.1, 0.2, 0.9}, Triangles: 10, Outline: 1}, nil
			},
		}
		if j := run.Make(context.Background(), []assetAsk{c.ask})[0]; j.err != nil {
			t.Fatalf("%s: %v", c.what, j.err)
		}
		want := []string{"shape", "look", "finish left"}
		if c.first == "look" {
			want = []string{"look", "shape", "finish left"}
		}
		if !slices.Equal(order, want) {
			t.Errorf("%s: %v, want %v", c.what, order, want)
		}
	}
}

// A 3D Head made by hand that names its job "3d" or "mesh" counts too, and one that says
// mesh-generation is preferred on the same computer; a picture-to-picture Head doesn't.
func TestA3DHeadInItsOwnWordsCounts(t *testing.T) {
	own := PluginInfo{ID: "hunyuan3d-glb-mac", Have: true, TaskKinds: []string{"3d", "mesh"}, Accepts: []string{"image/png", "image/jpeg"}, Produces: []string{"model/gltf-binary", "image/png"}}
	kit := PluginInfo{ID: "hunyuan3d-mac", Have: true, TaskKinds: []string{"mesh-generation"}, Accepts: []string{"image/png"}, Produces: []string{"model/gltf-binary"}}
	shadow := PluginInfo{ID: "perspective-shadow", Have: true, TaskKinds: []string{"image", "blender"}, Accepts: []string{"image/png"}, Produces: []string{"image/png"}}
	var m assetMaker
	m.add([]PluginInfo{own, shadow})
	if m.Mesh != "hunyuan3d-glb-mac" || m.Image != "" {
		t.Fatalf("its own 3D Head: %+v", m)
	}
	m = assetMaker{}
	m.add([]PluginInfo{own, kit, shadow})
	if m.Mesh != "hunyuan3d-mac" {
		t.Fatalf("with the kit's too: %+v", m)
	}
	notReady := kit
	notReady.Have = false
	m = assetMaker{}
	m.add([]PluginInfo{own, notReady})
	if m.Mesh != "hunyuan3d-glb-mac" {
		t.Fatalf("while the kit's isn't ready: %+v", m)
	}
}

// A character that fails as it's queued (no rig) doesn't end the run before the rest
// are queued: the look lane waits for room on that signal, so it would spin.
func TestAnAssetFailingAsItsQueuedDoesntEndTheRun(t *testing.T) {
	r := &assetRun{}
	r.setup()
	r.jobs, r.open = []*assetJob{{done: true}}, 0
	r.overLocked()
	select {
	case <-r.allDone:
		t.Fatal("over before everything was queued")
	default:
	}
	pic := propPicture(t)
	glb, _, err := cardGLB("x", mustCut(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	run := &assetRun{
		makers: []assetMaker{{Name: "Studio", Image: "pic", Mesh: "mesh"}},
		run: func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
			if head == "mesh" {
				return []StepFile{{Name: "m.glb", Data: glb}}, "", nil
			}
			return []StepFile{{Name: "p.png", Data: pic}}, "", nil
		},
		look: func(ctx context.Context, kind string, cut []byte) (assetSeen, bool) {
			return assetSeen{Facing: "right"}, true
		},
		lookRoom: func() bool { return false },
		finish: func(ctx context.Context, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
			return mesh, finishFacts{Size: [3]float64{0.1, 0.2, 0.9}, Triangles: 10, Outline: 1}, nil
		},
	}
	jobs := run.Make(context.Background(), []assetAsk{{Name: "hero", Kind: kindCharacter, Look: "a hero"}, {Name: "rifle", Kind: kindWeapon, Look: "a rifle", Size: 0.9}})
	if jobs[0].err == nil || !strings.Contains(jobs[0].err.Error(), "rigging tool") || jobs[1].err != nil || len(jobs[1].made.Data) == 0 {
		t.Fatalf("hero %v, rifle %v", jobs[0].err, jobs[1].err)
	}
	select {
	case <-run.allDone:
	default:
		t.Fatal("the run never said it was over")
	}
}

// What a rig Head's characters will be is read from its template, in its order.
func TestARigTemplateSaysWhatItsCharactersWillBe(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "templates", "open"), 0o755)
	os.WriteFile(filepath.Join(dir, "templates", "open", "template.json"), []byte(`{"name":"open","lo":[-0.9,-0.1,-0.01],"hi":[0.9,0.2,1.81],"fps":24,"clips":{"Idle":61,"Walk":33,"PistolShoot":17}}`), 0o644)
	p := &installedPlugin{Dir: dir, Manifest: PluginManifest{PosePicture: "templates/open/template.png"}}
	f, ok := rigTemplateFacts(p)
	if !ok || f.Height < 1.81 || f.Height > 1.83 || !slices.Equal(f.Clips, []string{"Idle 2.50 s", "Walk 1.33 s", "PistolShoot 0.67 s"}) {
		t.Fatalf("%v %+v", ok, f)
	}
	line := plannedLine(assetAsk{Name: "marine", Kind: kindCharacter, Look: "a marine"}, "characters/marine.glb", f)
	if !strings.Contains(line, "about 1.8 m tall") || !strings.Contains(line, "Animations by name: Idle 2.50 s, Walk 1.33 s, PistolShoot 0.67 s.") || !strings.Contains(line, "hand_r") {
		t.Errorf("%s", line)
	}
	for _, a := range []assetAsk{{Name: "rifle", Kind: kindWeapon, Look: "x", Size: 0.9}, {Name: "car", Kind: kindVehicle, Look: "x", Size: 4.4},
		{Name: "oak", Kind: kindPlant, Look: "x", Size: 6}, {Name: "ground", Kind: kindGround, Look: "x", Size: 4}, {Name: "sky", Kind: kindSky, Look: "x"}} {
		if l := plannedLine(a, assetPath(a), characterFacts{}); !strings.HasPrefix(l, assetPath(a)+" ("+a.Kind+" ") {
			t.Errorf("%s: %s", a.Name, l)
		}
	}
	if _, ok := rigTemplateFacts(&installedPlugin{Dir: dir, Manifest: PluginManifest{PosePicture: "nowhere/x.png"}}); ok {
		t.Error("a template that isn't there")
	}
}

// What make_assets says it can't do, before anything is made.
func TestMakeAssetsSaysWhatItCantDo(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	folder := t.TempDir()
	ea := a.gens.newEngineAssets(nil, "", chatReq{Detail: "off"})
	ts := &toolSet{app: a, folder: folder, set: toolSetAssets, assets: ea}
	if res, _, bad := toolCall(t, ts, "make_assets", `{"assets": [{"name": "crate", "kind": "object", "look": "a crate"}]}`); !bad || !strings.Contains(res, "to be all in code") {
		t.Fatalf("Detail off: %q", res)
	}
	for _, args := range []string{`{}`, `{"assets": "nothing"}`, `{"assets": []}`} {
		if res, _, bad := toolCall(t, ts, "make_assets", args); !bad || !strings.Contains(res, "make_assets needs a list like") {
			t.Errorf("%s: %q", args, res)
		}
	}
	for set, kinds := range map[int]string{toolSetAssets: "a kind (character, weapon", toolSetSite: "a kind (picture, character, weapon"} {
		if res, _, _ := toolCall(t, &toolSet{app: a, folder: folder, set: set, assets: ea}, "make_assets", `{}`); !strings.Contains(res, kinds) {
			t.Errorf("the kinds in set %d: %q", set, res)
		}
	}
	ea.detail = "medium" // nothing here can make anything
	res, _, bad := toolCall(t, ts, "make_assets", `{"assets": "[{\"name\": \"crate\", \"kind\": \"object\", \"look\": \"a crate\"}, {\"name\": \"sky\", \"kind\": \"sky\", \"look\": \"a grey sky\"}]"}`)
	if !bad || !strings.Contains(res, "Nothing was made") || !strings.Contains(res, `"sky": no picture tool is online`) {
		t.Fatalf("nothing to make them with: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "asset_status", `{}`); !bad || !strings.Contains(res, "call make_assets first") {
		t.Errorf("asset_status first: %q", res)
	}
	// read_skill gives an asset skill with what make_assets can do; an older chat is told it can't.
	writeTestSkill(t, a.skills.dir, "shooter", "Shooter starter.", "shooter", testSkillPage, "")
	md, _ := os.ReadFile(filepath.Join(a.skills.dir, "shooter", "SKILL.md"))
	os.WriteFile(filepath.Join(a.skills.dir, "shooter", "SKILL.md"), []byte(strings.Replace(string(md), "metadata:\n", "metadata:\n  assets: \"true\"\n", 1)), 0o644)
	trustSkill(t, a.skills, "shooter")
	if !slices.ContainsFunc(a.skills.IndexLinesFor(toolSetAssets), func(l string) bool { return strings.HasPrefix(l, "- shooter") }) ||
		slices.ContainsFunc(a.skills.IndexLinesFor(toolSetEdit), func(l string) bool { return strings.HasPrefix(l, "- shooter") }) {
		t.Error("the shooter is listed for set 5 only")
	}
	res, _, _ = toolCall(t, ts, "read_skill", `{"name": "shooter"}`)
	for _, want := range []string{"You don't: call make_assets with that list", "This chat's Detail is medium, so it may make up to 2 characters, 3 3D props and 3 of plants, ground, walls and sky",
		"No 3D tool is online", "This chat has no models yet, so ask for every one the game will use, in one call.", "call asset_status with wait_seconds before you check the page",
		"Only make_assets makes models, pictures and textures: ask_computer gets words back from another computer's chat model, which can't make them."} {
		if !strings.Contains(res, want) {
			t.Errorf("read_skill lacks %q:\n%s", want, res)
		}
	}
	old := &toolSet{app: a, folder: folder, set: toolSetEdit}
	if res, _, _ := toolCall(t, old, "read_skill", `{"name": "shooter"}`); !strings.Contains(res, "this chat's tools can't ask Chimera for models") {
		t.Errorf("set 4: %s", res[max(0, len(res)-300):])
	}
}

// A whole engine chat: the model asks for assets, writes its page while they're made
// (the 3D step waits until the page is there), waits for them with asset_status and
// answers; they're saved at the paths it was told, on the shelf and on the reply, with
// what the chat's Detail allows (one prop over it is left out).
func TestAnEngineAsksForAssetsAndGoesOnWriting(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	t.Setenv("HOME", t.TempDir())
	a, logPath := engineApp(t, nil)
	glb, _, err := cardGLB("x", mustCut(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	pic := propPicture(t)
	standInHead(t, a.dataDir, "draws", `{"chimera_plugin":1,"id":"draws","name":"Draws","version":"1","summary":"x","task_kinds":["image-generation"],"accepts":["image/png"],"optional_input":true,"produces":["image/png"],"entry":"run.py","interpreter":"python3"}`, "p.png", pic)
	standInHead(t, a.dataDir, "meshes", `{"chimera_plugin":1,"id":"meshes","name":"Meshes","version":"1","summary":"x","task_kinds":["mesh-generation"],"accepts":["image/png"],"produces":["model/gltf-binary"],"entry":"run.py","interpreter":"python3"}`, "m.glb", glb)
	a.tools.scan()
	if a.tools.Path("blender") == "" {
		a.tools.ext["blender"] = ToolInfo{ID: "blender", Have: true, Path: "/usr/bin/true", Version: "stand-in"}
	}
	folder := t.TempDir()
	var wroteFirst atomic.Bool
	var steps atomic.Int32
	a.assetSteps = func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
		steps.Add(1)
		if head == "meshes" { // the 3D shape takes until the engine has written its page
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
				if _, err := os.Stat(filepath.Join(folder, "game.html")); err == nil {
					wroteFirst.Store(true)
					break
				}
				if ctx.Err() != nil {
					return nil, "", ctx.Err()
				}
			}
			return []StepFile{{Name: "m.glb", Data: glb}}, "", nil
		}
		return []StepFile{{Name: "p.png", Data: pic}}, "", nil
	}
	a.assetFinisher = func(ctx context.Context, blender string, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
		return mesh, finishFacts{Size: [3]float64{1, 0.8, job.Size}, Triangles: 900, Outline: 1}, nil
	}
	ask := `[{"name":"crate","kind":"object","look":"a wooden crate","size":1.1},{"name":"barrel","kind":"object","look":"a rusty barrel","size":1},` +
		`{"name":"pump","kind":"object","look":"a fuel pump","size":2},{"name":"cart","kind":"object","look":"a cart","size":2},{"name":"ground","kind":"ground","look":"mud"}]`
	gen, err := a.gens.Start(chatReq{Message: "use make_game " + ask, Model: "engine:fake", Thinking: "off", Folder: folder, Detail: "medium"})
	if err != nil {
		t.Fatal(err)
	}
	var sawAssets bool
	events, ch := gen.Subscribe()
	for _, ev := range events {
		sawAssets = sawAssets || ev.Type == "assets" && ev.Reason != ""
	}
	if ch != nil {
		for ev := range ch {
			sawAssets = sawAssets || ev.Type == "assets" && ev.Reason != ""
		}
	}
	waitSaved(t, a, gen)
	sess, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	reply := sess.Messages[len(sess.Messages)-1]
	if reply.Status != "" || len(reply.Rounds) != 3 {
		t.Fatalf("the reply: %q, %d rounds: %+v", reply.Status, len(reply.Rounds), reply.Rounds)
	}
	if !wroteFirst.Load() {
		t.Error("the page wasn't written while the 3D shapes were made")
	}
	plan, wait := reply.Rounds[0].Calls[0], reply.Rounds[2].Calls[0]
	for _, want := range []string{"Chimera is making 4 assets on this computer.", "`assets/crate.glb` (object \"crate\": a wooden crate): 1.10 m on its longest side",
		"`assets/ground.jpg` (ground \"ground\": mud)", "Left out cart: more than a message may have made here", "They aren't in the folder yet", "function surface(file, across, up, every)"} {
		if !strings.Contains(plan.Result, want) {
			t.Errorf("make_assets' answer lacks %q:\n%s", want, plan.Result)
		}
	}
	if plan.Name != "make_assets" || plan.Error || wait.Name != "asset_status" || wait.Error {
		t.Fatalf("the calls: %+v / %+v", plan, wait)
	}
	for _, want := range []string{"4 of 4 assets ready:", "`assets/crate.glb` (object \"crate\": a wooden crate): 1.00 × 0.80 × 1.10 (x, y, z)", " Ready, made on this computer.", "They're all in this chat's folder now: check the page"} {
		if !strings.Contains(wait.Result, want) {
			t.Errorf("asset_status lacks %q:\n%s", want, wait.Result)
		}
	}
	for _, f := range []string{"assets/crate.glb", "assets/barrel.glb", "assets/pump.glb", "assets/ground.jpg", "assets/ground-normal.png", "assets/ground-rough.jpg", "game.html"} {
		if _, err := os.Stat(filepath.Join(folder, f)); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(filepath.Join(folder, "assets", "cart.glb")); err == nil {
		t.Error("the prop over the Detail was made")
	}
	var files []string
	for _, f := range reply.Files {
		files = append(files, f.Name)
	}
	for _, want := range []string{"crate.glb", "crate-drawing.png", "ground.jpg"} {
		if !slices.Contains(files, want) {
			t.Errorf("the reply lacks %s: %v", want, files)
		}
	}
	if !strings.Contains(reply.Note, "Chimera made") || !strings.Contains(reply.Note, "saved in this chat's folder under assets/.") {
		t.Errorf("the note: %q", reply.Note)
	}
	if !sawAssets {
		t.Error("no line said how the making went")
	}
	if len(a.shelf.List()) != 4 {
		t.Errorf("on the shelf: %d", len(a.shelf.List()))
	}
	// The engine was asked with the newest set, which has make_assets, and told what it does.
	b, _ := os.ReadFile(logPath)
	if !strings.Contains(string(b), `"name":"make_assets"`) || !strings.Contains(string(b), toolsSentenceFacts) || !strings.Contains(string(b), "make_assets has Chimera make pictures for a page") {
		t.Error("the engine wasn't given make_assets")
	}
}

// Stop while the engine waits for its assets stops the making too, and the reply ends.
func TestStoppingAnEngineStopsItsAssets(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	t.Setenv("HOME", t.TempDir())
	a, _ := engineApp(t, nil)
	pic := propPicture(t)
	standInHead(t, a.dataDir, "draws", `{"chimera_plugin":1,"id":"draws","name":"Draws","version":"1","summary":"x","task_kinds":["image-generation"],"accepts":["image/png"],"optional_input":true,"produces":["image/png"],"entry":"run.py","interpreter":"python3"}`, "p.png", pic)
	a.tools.scan()
	started := make(chan struct{}, 1)
	var stopped atomic.Bool
	a.assetSteps = func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done() // a picture that never comes
		stopped.Store(true)
		return nil, "", ctx.Err()
	}
	folder := t.TempDir()
	gen, err := a.gens.Start(chatReq{Message: `use make_game [{"name":"sky","kind":"sky","look":"a storm"}]`, Model: "engine:fake", Thinking: "off", Folder: folder, Detail: "low"})
	if err != nil {
		t.Fatal(err)
	}
	// Low allows no sky: nothing is made, and the engine goes on.
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	if r := sess.Messages[len(sess.Messages)-1]; len(r.Rounds) == 0 || !strings.Contains(r.Rounds[0].Calls[0].Result, "Left out sky") {
		t.Fatalf("low and a sky: %+v", r.Rounds)
	}
	gen, err = a.gens.Start(chatReq{SessionID: sess.ID, Message: `use make_game [{"name":"sky","kind":"sky","look":"a storm"}]`, Model: "engine:fake", Thinking: "off", Detail: "medium"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(20 * time.Second):
		t.Fatal("the sky was never started")
	}
	t0 := time.Now()
	if err := a.gens.Cancel(gen.id); err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if time.Since(t0) > 5*time.Second || !stopped.Load() {
		t.Fatalf("Stop took %s; the making stopped: %v", time.Since(t0), stopped.Load())
	}
	sess, _ = a.sessions.Get(gen.sessionID)
	if r := sess.Messages[len(sess.Messages)-1]; r.Status != "cancelled" {
		t.Fatalf("the reply: %q", r.Status)
	}
	if _, err := os.Stat(filepath.Join(folder, "assets", "sky.jpg")); err == nil {
		t.Error("a stopped sky was saved")
	}
}
