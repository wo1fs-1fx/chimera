package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Set 16 is set 15 with a word for a thing's material in make_assets, and change_surface. Chats begin with these very bytes
// from the version on that has it.
func TestToolSetSixteen(t *testing.T) {
	if toolSetVersion < toolSetSurface || newChatSet < toolSetSurface {
		t.Fatal("new chats don't get set 16")
	}
	lines := func(b json.RawMessage) []string { return strings.Split(string(b), "\n") }
	for which, k := range map[string]toolKit{"full": {}, "seeing": {sees: true}, "short": {short: true}} {
		was, is := k, k
		was.set, is.set = toolSetHands, toolSetSurface
		a, b := lines(was.defs()), lines(is.defs())
		if len(b) != len(a)+1 || !slices.Equal(is.list(), append(slices.Clone(was.list()), "change_surface")) {
			t.Fatalf("%s: %d tools, and set 15 has %d", which, len(b), len(a))
		}
		for i := range a {
			x, y := strings.TrimRight(a[i], ",]"), strings.TrimRight(b[i], ",]")
			if name := toolOfDef(a[i]); name != "" && (x != y) != (name == "make_assets" && which != "short") {
				t.Errorf("%s: %s changed: %v", which, name, x != y)
			}
		}
		var defs []deskDef
		if err := json.Unmarshal(is.defs(), &defs); err != nil {
			t.Errorf("%s: %v", which, err)
		}
	}
	region := paperRegion
	defer func() { paperRegion = region }()
	paperRegion = func() string { return "US" }
	s := EngineSpec{Name: "Fake Flash"}
	note := func(set int, sees, short bool) string {
		return s.noteFor(toolKit{set: set, sees: sees, short: short}, true, "FACTS", []string{"- platformer: a game"}, "NOTES")
	}
	for name, c := range map[string][2]string{
		"full definitions":                 {sha(string(engineToolDefsSurface)), "2833f254664c6ee8e54541a036bd2d7553df9cf51fce97d07d81d3a78496c304"},
		"seeing definitions":               {sha(string(engineToolDefsSeesSurface)), "7cbbfe8e12d60ab5c97ec107daf259cec4582151584915bbebf6c67bb47ad7e1"},
		"short definitions":                {sha(string(deskShortDefsSurface)), "2e26acbc64a305112466d7277bec1335cf6e2472f40ca69ccbf27f7b6aa5eaf8"},
		"full note, 15's and a sentence":   {strings.Replace(strings.Replace(note(toolSetSurface, false, false), surfaceNote, "", 1), toolsSentenceSurface, toolsSentenceHands, 1), note(toolSetHands, false, false)},
		"seeing note, 15's and a sentence": {strings.Replace(strings.Replace(note(toolSetSurface, true, false), surfaceNote, "", 1), toolsSentenceSurface, toolsSentenceHands, 1), note(toolSetHands, true, false)},
		"short note, 15's":                 {note(toolSetSurface, false, true), note(toolSetHands, false, true)},
		// a chat whose computers could make nothing when it began: no word of it
		"a kit without it": {strings.Replace(s.noteFor(toolKit{set: toolSetSurface, names: []string{"list_files"}}, true, "", nil, ""), toolsSentenceSurface, toolsSentenceHands, 1), s.noteFor(toolKit{set: toolSetHands, names: []string{"list_files"}}, true, "", nil, "")},
	} {
		if c[0] != c[1] {
			t.Errorf("set 16's %s changed: %s", name, c[0])
		}
	}
	for _, sees := range []bool{false, true} {
		n := note(toolSetSurface, sees, false)
		if toolSetOfNote(n) != toolSetSurface || noteSees(n) != sees || toolSetOfNote(note(toolSetHands, sees, false)) != toolSetHands {
			t.Errorf("seeing %v: its note reads as set %d", sees, toolSetOfNote(n))
		}
		// Chimera 1.2.0 has saved the chat since, and dropped what it doesn't know.
		var st ChatStart
		b, _ := json.Marshal(map[string]any{"note": n, "tools": toolSetSite})
		if err := json.Unmarshal(b, &st); err != nil || st.Tools != toolSetSurface || st.Short {
			t.Errorf("saved by 1.2.0: set %d, short %v, %v", st.Tools, st.Short, err)
		}
	}
}

// A model with tools changes a model in the chat's folder in its place: the page that loads it needs no change, the version
// before is kept, and "as before" has it back. A material can be a surface or a picture in the folder, too.
func TestChangeSurface(t *testing.T) {
	a, _ := engineApp(t, nil)
	folder := t.TempDir()
	os.MkdirAll(filepath.Join(folder, "assets"), 0o755)
	statue := testMesh(t, []testPart{{tris: ball(vec3{0, 1, 0}, 1, 10)}}, true)
	put := func(rel string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, rel), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lies := func() []byte { b, _ := os.ReadFile(filepath.Join(folder, "assets/statue.glb")); return b }
	put("assets/statue.glb", statue)
	put("garden.html", []byte(`load("assets/statue.glb")`))
	c := testCoat(t, color.NRGBA{220, 218, 214, 255}, false)
	s := stuffNamed("rusty iron")
	a.keepCoat(s, assetMade{assetAsk: assetAsk{Name: "iron", Kind: kindWall, Look: s.surfaceAsked(), Size: 1.6}, Data: c.Colour, MIME: "image/jpeg", Also: []assetFile{{reliefEnd, c.Relief}, {roughEnd, c.Rough}}})
	ts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetVersion}

	res, shown, bad := toolCall(t, ts, "change_surface", `{"path": "assets/statue.glb", "material": "Rusty iron"}`)
	if bad || !strings.Contains(res, "`assets/statue.glb` is rusty iron now. Its shape, size and place are as they were, and so are its bones and movements.") || !strings.Contains(res, "`garden.html` loads it by that path: nothing to change there.") ||
		!strings.Contains(res, "Its old version is kept for the person, at `") || shown != "Made `assets/statue.glb` of rusty iron" {
		t.Fatalf("%q, %q", res, shown)
	}
	iron := lies()
	if bones, _ := glbRig(iron); coveredWith(iron) != "rusty iron" || bones != 2 || ts.lastFile != "assets/statue.glb" || ts.lastSum != bytesSum(iron) || len(ts.made) != 1 {
		t.Errorf("of %q, %d bones; %q, shown %v", coveredWith(iron), bones, ts.lastFile, ts.made)
	}
	if res, _, bad = toolCall(t, ts, "change_surface", `{"path": "assets/statue.glb", "material": "rusty iron"}`); bad || res != "`assets/statue.glb` is rusty iron already, so it stays as it is." || !bytes.Equal(lies(), iron) {
		t.Errorf("already: %q", res)
	}
	// by its name, in a model's own words for the arguments
	put("assets/slabs.jpg", c.Colour)
	put("assets/slabs"+reliefEnd, c.Relief)
	put("assets/slabs"+roughEnd, c.Rough)
	if res, _, bad = toolCall(t, ts, "change_surface", `{"model": "statue", "texture": "assets/slabs.jpg"}`); bad || coveredWith(lies()) != "slabs" {
		t.Errorf("a surface of the folder's: %q, of %q", res, coveredWith(lies()))
	}
	var pic bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for i := range img.Pix {
		img.Pix[i] = uint8(120 + i*7%60)
	}
	png.Encode(&pic, img)
	put("wall-photo.png", pic.Bytes())
	if res, _, bad = toolCall(t, ts, "change_surface", `{"path": "assets/statue.glb", "material": "wall-photo.png"}`); bad || coveredWith(lies()) != "wall photo" {
		t.Errorf("a picture: %q, of %q", res, coveredWith(lies()))
	}
	if res, _, bad = toolCall(t, ts, "change_surface", `{"path": "assets/statue.glb", "material": "as before"}`); bad || coveredWith(lies()) != "slabs" || !strings.Contains(res, "is as it was before, with slabs") {
		t.Errorf("as before: %q, of %q", res, coveredWith(lies()))
	}
	before := lies()
	for args, want := range map[string]string{
		`{"path": "assets/statue.glb", "material": "glass"}`:      "light goes through glass",
		`{"path": "assets/statue.glb", "material": "green lava"}`: "there's no green lava kept here yet, and no tool that could make it is online",
		`{"path": "assets/statue.glb"}`:                           "what it's to be made of",
		`{"path": "assets/dragon.glb", "material": "rusty iron"}`: "Its models are `assets/statue.glb`.",
		`{"path": "../elsewhere.glb", "material": "rusty iron"}`:  "There's no `../elsewhere.glb` in this chat's folder", `{"path": "/Users/alex/statue.glb", "material": "rusty iron"}`: "bring it in with organize_files first",
		`{"path": "garden.html", "material": "rusty iron"}`:        "isn't a 3D model in one file",
		`{"path": "assets/statue.glb", "material": "nothing.jpg"}`: "there's no `nothing.jpg` in this chat's folder",
	} {
		if res, _, bad := toolCall(t, ts, "change_surface", args); !bad || !strings.Contains(res, want) {
			t.Errorf("%s: %q, and should say %q", args, res, want)
		}
	}
	if !bytes.Equal(lies(), before) {
		t.Error("a call that did nothing changed the statue")
	}
	if got := toolStatus("change_surface", json.RawMessage(`{"path": "assets/statue.glb"}`), ""); got != "Changing what assets/statue.glb is made of…" {
		t.Errorf("its status: %q", got)
	}
	// A chat of set 15 has no such tool, and is told that newer ones do.
	old := &toolSet{app: a, folder: folder, set: toolSetHands}
	if res, _, bad := toolCall(t, old, "change_surface", `{"path": "assets/statue.glb", "material": "rusty iron"}`); !bad || !strings.Contains(res, "There's no change_surface in this chat") {
		t.Errorf("set 15: %q", res)
	}
}

// A new material is made by whichever computer has a tool for it, and kept; the next thing of it has it at once.
func TestChangeSurfaceHasTheMaterialMade(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs a stand-in Head in macOS's sandbox")
	}
	a, _ := engineApp(t, nil)
	standInHead(t, a.dataDir, "surfaces", `{"chimera_plugin":1,"id":"surfaces","name":"Surfaces","version":"1","summary":"x","task_kinds":["texture-generation"],"accepts":["image/png"],"optional_input":true,"produces":["image/png"],"entry":"run.py","interpreter":"python3"}`, "x.png", nil)
	a.tools.scan()
	var asked []string
	c := testCoat(t, color.NRGBA{120, 70, 40, 255}, false)
	img, _, _ := image.Decode(bytes.NewReader(c.Colour))
	colour, _ := encodePNG(img)
	a.assetSteps = func(_ context.Context, m assetMaker, head string, input []byte, _ func(string, float64)) ([]StepFile, string, error) {
		var in struct{ Request string }
		json.Unmarshal(input, &in)
		asked = append(asked, head+": "+in.Request)
		return []StepFile{{Name: "a-basecolor.png", Data: colour}, {Name: "a-normal.png", Data: c.Relief}, {Name: "a-roughness.png", Data: colour}}, "", nil
	}
	folder := t.TempDir()
	for _, n := range []string{"gate.glb", "key.glb"} {
		os.WriteFile(filepath.Join(folder, n), testMesh(t, []testPart{{tris: slab(vec3{}, vec3{1, 2, .2})}}, false), 0o644)
	}
	ts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetVersion}
	res, _, bad := toolCall(t, ts, "change_surface", `{"path": "gate.glb", "material": "old oak"}`)
	if bad || !strings.Contains(res, "The material is new, made on this computer, and kept for the next thing of it.") || len(asked) != 1 || asked[0] != "surfaces: old oak, one solid piece of oak wood, straight open grain running from top to bottom" {
		t.Fatalf("%q; asked %q", res, asked)
	}
	if res, _, bad = toolCall(t, ts, "change_surface", `{"path": "key.glb", "material": "oak, old"}`); bad || strings.Contains(res, "is new") || len(asked) != 1 {
		t.Errorf("%q; asked %q", res, asked)
	}
	ts.coats = coatsMost
	if res, _, bad = toolCall(t, ts, "change_surface", `{"path": "key.glb", "material": "copper"}`); !bad || !strings.Contains(res, "new materials made, the most one can") {
		t.Errorf("one more: %q", res)
	}
}
