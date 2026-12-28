package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// sceneSkill puts a skill into a's folder whose header says assets: how.
func sceneSkill(t *testing.T, a *App, name, how string) {
	t.Helper()
	dir := writeTestSkill(t, a.skills.dir, name, "A picture that moves.", "moody, mood", testSkillPage, "")
	p := filepath.Join(dir, "SKILL.md")
	md, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(md), "metadata:\n", "metadata:\n  assets: "+how+"\n", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	trustSkill(t, a.skills, name)
}

// sceneStandIns has a make things in no time: a table for every shape asked for.
func sceneStandIns(t *testing.T, a *App, meshes bool) {
	t.Helper()
	head := func(id, kind, in, out string) {
		standInHead(t, a.dataDir, id, `{"chimera_plugin":1,"id":"`+id+`","name":"`+id+`","version":"1","summary":"x","task_kinds":["`+kind+`"],"accepts":["image/png"],"optional_input":`+in+`,"produces":["`+out+`"],"entry":"run.py","input_schema":{"type":"object","properties":{"prompt":{"type":"string"}}}}`, "x", []byte("x"))
	}
	head("draws", "image-generation", "true", "image/png")
	if meshes {
		head("meshes", "mesh-generation", "false", "model/gltf-binary")
	}
	a.tools.scan()
	if a.tools.Path("blender") == "" {
		a.tools.ext["blender"] = ToolInfo{ID: "blender", Have: true, Path: "/usr/bin/true", Version: "stand-in"}
	}
	table, pic := anyBox(t, [3]float32{1.6, .75, .8}, 0, 0, false, nil), propPicture(t)
	a.assetSteps = func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
		if head == "meshes" {
			return []StepFile{{Name: "m.glb", Data: table}}, "", nil
		}
		return []StepFile{{Name: "p.png", Data: pic}}, "", nil
	}
	a.assetFinisher = func(ctx context.Context, blender string, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
		return mesh, finishFacts{Size: [3]float64{1.6, 0.75, 0.8}, Triangles: 900, Outline: 1}, nil
	}
}

const sceneAsk = `[{"name":"desk","kind":"object","look":"a heavy oak desk","size":1.6},{"name":"lantern","kind":"object","look":"an old iron lantern, lit","size":0.4},` +
	`{"name":"shelf","kind":"object","look":"a bookshelf","size":2.6},{"name":"chair","kind":"object","look":"a chair"},{"name":"skull","kind":"object","look":"a skull"},` +
	`{"name":"chest","kind":"character","look":"a chest, a cat curled up asleep on it"},{"name":"broom","kind":"object","look":"a broom"},` +
	`{"name":"slabs","kind":"ground","look":"stone slabs","size":3},{"name":"blocks","kind":"wall","look":"rough blocks","size":2}]`

// A scene skill with Detail at medium: the model hears that it can have many things made and how it asks, they're made,
// and it hears of each how big it is and where something can stand on it, and how a scene is filled with them.
func TestASceneIsFilledWithThings(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	var mu sync.Mutex
	var asked []string
	guard := "" // somebody on the shelf, once there is
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"0.40.1"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion"],"model_info":{"qwen3.context_length":40960,"general.parameter_count":14800000000}}`)
		case "/api/chat":
			var req struct {
				Messages []ChatMessage `json:"messages"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			last := req.Messages[len(req.Messages)-1].Content
			mu.Lock()
			asked = append(asked, last)
			ask := sceneAsk
			if strings.Contains(last, "his cellar") {
				ask = `[{"name":"guard","shelf":"` + guard + `"},{"name":"stool","kind":"object","look":"a stool"}]`
			}
			mu.Unlock()
			reply := "It gets these.\n\n```chimera-assets\n" + ask + "\n```"
			if strings.Contains(last, "the things for this scene are ready") {
				reply = "```js\nconsole.log('scene')\n```"
			}
			b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": reply}, "done": true, "eval_count": 3})
			w.Write(append(b, '\n'))
		default:
			io.WriteString(w, `{"models":[]}`)
		}
	}))
	defer ollama.Close()
	t.Setenv("HOME", t.TempDir())
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, ollama.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	sceneStandIns(t, a, true)
	sceneSkill(t, a, "mood", "scene")
	run := func(req chatReq) *Session {
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		_, ch := gen.Subscribe()
		if ch != nil {
			for range ch {
			}
		}
		waitSaved(t, a, gen)
		sess, err := a.sessions.Get(gen.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		return sess
	}
	sess := run(chatReq{Message: "/mood a wizard's workshop", Model: "qwen3:14b", Here: true, Detail: "medium"})
	if len(sess.Messages) != 4 {
		t.Fatalf("%d messages: %+v", len(sess.Messages), sess.Messages)
	}
	for _, want := range []string{"this chat's Detail is medium, so this scene can be full of real 3D models", "and then stop, with no page yet", "```chimera-assets\n[{\"name\": \"desk\"",
		"Up to 1 character, 6 things and 3 grounds and walls can be made", "an animal, or whoever sits, lies or sleeps, is an `object`", "No computer can make characters now", "Chimera makes them on this computer."} {
		if !strings.Contains(sess.Messages[0].SkillLine, want) {
			t.Errorf("before it asks it isn't told %q:\n%s", want, sess.Messages[0].SkillLine)
		}
	}
	if strings.Contains(sess.Messages[0].SkillLine, "shelf of things") || strings.Contains(sess.Messages[0].SkillLine, "make_assets") {
		t.Errorf("told of a shelf, or a tool, it hasn't got:\n%s", sess.Messages[0].SkillLine)
	}
	first, by, last := sess.Messages[1], sess.Messages[2], sess.Messages[3]
	if !strings.Contains(first.Note, "Left out broom: more than a message may have made here") || !strings.Contains(first.Note, "Chimera made desk, lantern, shelf, chair, skull, chest, slabs and blocks here") {
		t.Errorf("note: %q", first.Note)
	}
	for _, want := range []string{"`assets/desk.glb`: a heavy oak desk. 0.75 m high, 1.60 m wide, 0.80 m deep. Things can stand on it, 0.75 m up, from -0.8 to 0.8 across and -0.4 to 0.4 in depth.",
		"`assets/skull.glb`: a skull. 0.75 m high, 1.60 m wide, 0.80 m deep.\n", "And these materials, for `surface()`:\n- `assets/slabs`: stone slabs. One picture of it covers ", "\n- `assets/blocks`: rough blocks. One picture of it covers ",
		`- "broom" wasn't made: more than a message may have made here (1 character, 6 3D props and 3 of plants, ground, walls and sky).`, "Load only the files listed above",
		"With `shine: 2` the flames, lamp glass and lit windows of `lantern` glow.", sceneHow, "Now write the whole page, as one complete HTML file"} {
		if !strings.Contains(by.Content, want) {
			t.Errorf("Chimera's message lacks %q:\n%s", want, by.Content)
		}
	}
	if strings.Contains(by.Content, "GLTFLoader") || strings.Contains(by.Content, "function surface(") {
		t.Error("it hears of loading them by itself, though its kit does that")
	}
	if by.By != byChimera || !strings.Contains(last.Content, "console.log") {
		t.Errorf("then: %q / %+v", by.By, last)
	}
	for _, f := range []string{"desk.glb", "chest.glb", "slabs.jpg", "slabs-normal.png", "blocks-rough.jpg"} {
		if _, err := os.Stat(filepath.Join(sess.Folder, "assets", f)); err != nil {
			t.Error(err)
		}
	}
	// With one computer that can make things, as here, the page is built in code, and a list nobody asked for is only text.
	for _, detail := range []string{"", "low", "off"} {
		plain := run(chatReq{Message: "/mood a wizard's workshop", Model: "qwen3:14b", Here: true, Detail: detail})
		if len(plain.Messages) != 2 || strings.Contains(plain.Messages[0].SkillLine, "chimera-assets") {
			t.Errorf("Detail %q: %d messages, %s", detail, len(plain.Messages), plain.Messages[0].SkillLine)
		}
	}
	// Later on in that chat, a new page may have more made: what's there is said, and the shelf's things can be had too.
	knight, err := a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "knight", Kind: kindCharacter, Look: "a knight in rusty armour", Size: 1.8}, Data: boxGLB(t, 8, false), MIME: "model/gltf-binary"})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	guard = knight.ID
	mu.Unlock()
	more := run(chatReq{SessionID: sess.ID, Message: "/mood now his cellar", Model: "qwen3:14b", Here: true, Detail: "high"})
	if by := more.Messages[6]; !strings.Contains(by.Content, "`assets/guard.glb`: a knight in rusty armour.") || strings.Contains(by.Content, "characters/") {
		t.Errorf("somebody from the shelf lies elsewhere than the rest:\n%s", by.Content)
	}
	line := more.Messages[4].SkillLine
	if !strings.Contains(line, "/assets/") && !strings.Contains(line, "already has assets/") || !strings.Contains(line, "ask only for what's still lacking") || !strings.Contains(line, "Up to 2 characters, 12 things and 4 grounds and walls") {
		t.Errorf("a second scene in the chat:\n%s", line)
	}
	// With more of them it's filled as a matter of course (what detailNow finds, given here), and in words that name no setting.
	full := run(chatReq{Message: "/mood a wizard's workshop", Model: "qwen3:14b", Here: true, Detail: "auto 3 2"})
	if line := full.Messages[0].SkillLine; len(full.Messages) != 4 || !strings.Contains(line, "[Chimera: with the computers that are here now this scene can be full of real 3D models") || !strings.Contains(line, "Up to 2 characters, 14 things and 5 grounds and walls") || strings.Contains(line, "Detail") {
		t.Errorf("with three computers: %d messages, %s", len(full.Messages), line)
	}
	// The same where skills are picked by a message's words.
	a.updateConfig(func(c *Config) { c.SkillsAuto = true })
	if picked := run(chatReq{Message: "make a moody picture of a crypt", Model: "qwen3:14b", Here: true, Detail: "medium"}); len(picked.Messages) != 4 || !strings.Contains(picked.Messages[0].SkillLine, "this scene can be full of real 3D models") {
		t.Errorf("picked by its words: %d messages, %s", len(picked.Messages), picked.Messages[0].SkillLine)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) < 2 || !strings.Contains(asked[1], "the things for this scene are ready") {
		t.Errorf("what the model was sent: %d messages", len(asked))
	}
}

// How many things a chat may ask for is a scene's only where nothing else in it is a game: that has its own counts.
func TestWhatASceneMayAskFor(t *testing.T) {
	a, _ := engineApp(t, nil)
	sceneSkill(t, a, "mood", "scene")
	sceneSkill(t, a, "yard", `"true"`)
	sceneSkill(t, a, "plain", "")
	for _, c := range []struct {
		skills []string
		detail string
		want   bool
	}{{[]string{"mood"}, "medium", true}, {[]string{"mood"}, "High", true}, {[]string{"mood"}, "max", true}, {[]string{"mood"}, "low", false}, {[]string{"mood"}, "", false}, {[]string{"mood"}, "auto 1 4", false}, {[]string{"mood"}, "auto 2 0", true}, {[]string{"mood"}, "off", false},
		{[]string{"yard"}, "max", false}, {[]string{"mood", "yard"}, "max", false}, {[]string{"yard", "mood"}, "max", false}, {[]string{"nothing"}, "max", false}, {[]string{"plain"}, "max", false}, {[]string{"plain", "mood"}, "max", true}, {nil, "max", false}, {[]string{"nothing", "mood"}, "medium", true}} {
		if got := a.sceneChat(c.skills, c.detail); got != c.want {
			t.Errorf("%v with Detail %q: %v", c.skills, c.detail, got)
		}
	}
	if (&App{}).sceneChat([]string{"mood"}, "max") {
		t.Error("with no skills at all")
	}
	if budgetFor(true, "medium") != (assetBudget{1, 6, 3, 0}) || budgetFor(false, "medium") != detailBudgets["medium"] || budgetFor(true, "low") != (assetBudget{}) {
		t.Error("the counts")
	}
	last := 0
	for _, d := range []string{"medium", "high", "max"} { // more with each, and always far more things than a game's
		b := budgetFor(true, d)
		if b.Props <= last || b.Props < 2*detailBudgets[d].Props || b.Characters > b.Props/4 {
			t.Errorf("%s: %+v", d, b)
		}
		last = b.Props
	}
	mood, _ := a.skills.Get("mood")
	yard, _ := a.skills.Get("yard")
	if !mood.Scene || mood.Assets || yard.Scene || !yard.Assets {
		t.Errorf("read from their headers: %+v %+v", mood, yard)
	}
	air, ok := builtinSkill(t, "atmosphere")
	if !ok || !air.Scene || air.Assets {
		t.Errorf("/atmosphere asks for a scene's things: %+v", air)
	}
}

// Who isn't up and about on two legs is a thing, and everything of a scene lies in assets/, where a page's writer looks for it.
func TestWhatSleepsInASceneIsAThing(t *testing.T) {
	for look, want := range map[string]string{
		"a plump grey tabby cat curled asleep in a ball on a small cushion": kindObject,
		"an old wizard with a long grey beard and a dark blue robe":         kindCharacter,
		"an old fisherman sitting on a crate, mending a net":                kindObject,
		"a gravedigger with a barn owl on his shoulder":                     kindCharacter, // what he carries isn't what he is
		"a barn owl":              kindObject,
		"three crows on a branch": kindObject,
		"a knight in black armour, a lion on his shield": kindCharacter,
		"a lioness of a woman, a fencer":                 kindCharacter,
		"a guard asleep at his post":                     kindObject,
		"a robot":                                        kindCharacter,
	} {
		asks := []assetAsk{{Name: "it", Kind: kindCharacter, Look: look}, {Name: "desk", Kind: kindObject, Look: "a desk with a cat on it"}}
		got := (&App{}).forAScene(asks)
		if got[0].Kind != want || got[1].Kind != kindObject || asks[0].Kind != kindCharacter {
			t.Errorf("%s: a %s", look, got[0].Kind)
		}
	}
	for want, a := range map[string]assetAsk{"assets/wizard.glb": {Name: "wizard", Kind: kindCharacter}, "assets/desk.glb": {Name: "desk", Kind: kindObject}, "assets/slabs.jpg": {Name: "slabs", Kind: kindGround}} {
		if got := scenePath(a); got != want || (&engineAssets{scene: true}).place(a) != want || a.Kind == kindCharacter && (&engineAssets{}).place(a) != "characters/wizard.glb" {
			t.Errorf("%s goes to %s", a.Name, got)
		}
	}
}

// builtinSkill is one of Chimera's own, as it's carried.
func builtinSkill(t *testing.T, name string) (Skill, bool) {
	t.Helper()
	sk, err := readSkillDir(filepath.Join("skills", name))
	if err != nil {
		t.Fatal(err)
	}
	return *sk, true
}

// What's on the shelf costs a scene no time: its writer hears of all that can stand in one. With nothing to make things
// with and nothing on the shelf it hears nothing, and builds in code.
func TestASceneTakesFromTheShelf(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	a, _ := engineApp(t, nil)
	if w := a.sceneWords("medium", pluginScope{}, "", false); w != "" {
		t.Errorf("nothing can be made, and yet: %s", w)
	}
	box := boxGLB(t, 8, false)
	add := func(name, kind, look string) shelfItem {
		it, err := a.shelf.Add(assetMade{assetAsk: assetAsk{Name: name, Kind: kind, Look: look, Size: 1}, Data: append(slices.Clone(box), fmt.Sprintf("%-8s", name)...), MIME: "model/gltf-binary", Facts: assetFacts{Size: [3]float64{1, 1, 1}}})
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	barrel, knight := add("barrel", kindObject, "an oak barrel with iron hoops"), add("knight", kindCharacter, "a knight in rusty armour")
	oak, ghoul := add("oak", kindPlant, "an oak card"), add("ghoul", kindCharacter, "a ghoul whose skin tears")
	a.shelf.mu.Lock()
	off, fine := "Its rig is off: as it moves, the skin is pulled apart at its left hand.", ""
	for i := range a.shelf.items {
		switch a.shelf.items[i].ID {
		case ghoul.ID:
			a.shelf.items[i].Rig = &off
		case knight.ID:
			a.shelf.items[i].Rig = &fine
		}
	}
	a.shelf.mu.Unlock()
	w := a.sceneWords("high", pluginScope{}, "", false)
	for _, want := range []string{"No 3D tool is online now, so take what fits from the shelf and build the rest in code.", "No computer can make characters now", "a ground or a wall that isn't on the shelf",
		"- " + barrel.ID + " (object): an oak barrel with iron hoops", "- " + knight.ID + " (character): a knight in rusty armour", `give its id as "shelf" in its entry, with a name of your own.`, "take every one that fits"} {
		if !strings.Contains(w, want) {
			t.Errorf("it isn't told %q:\n%s", want, w)
		}
	}
	if strings.Contains(w, ghoul.ID) {
		t.Errorf("it's offered somebody whose skin tears:\n%s", w)
	}
	if strings.Contains(w, oak.ID) || strings.Contains(w, "Chimera makes them on") || !strings.HasSuffix(w, "]") {
		t.Errorf("a card among the things of a scene, or who makes what nobody can:\n%s", w)
	}
	if tools := a.sceneWords("high", pluginScope{}, "", true); !strings.Contains(tools, "Ask for all of them in one call of make_assets") || strings.Contains(tools, "then stop") ||
		!strings.Contains(tools, "call asset_status with wait_seconds before you check it") {
		t.Errorf("a model with tools:\n%s", tools)
	}
	// A picture tool alone makes its floors and walls.
	sceneStandIns(t, a, false)
	if w := a.sceneWords("high", pluginScope{}, "", false); !strings.Contains(w, "No 3D tool is online now") || !strings.Contains(w, "Chimera makes them on this computer.") || strings.Contains(w, "No picture tool") {
		t.Errorf("with a picture tool alone:\n%s", w)
	}
	for i := range sceneShelfListed + 5 {
		add(fmt.Sprintf("thing%d", i), kindObject, fmt.Sprintf("a thing of kind %d", i))
	}
	if w = a.sceneWords("high", pluginScope{}, "", false); strings.Count(w, "\n- ") != sceneShelfListed+1 || !strings.Contains(w, "\n- and 7 more") {
		t.Errorf("a long shelf: %d lines", strings.Count(w, "\n- "))
	}
}

// Where something can stand on a model: how high its level place is and how far that goes, whatever its file does to it.
func TestWhereThingsCanStand(t *testing.T) {
	table := anyBox(t, [3]float32{1.6, .75, .8}, 0, 0, false, nil)
	near := func(got flatTop, want flatTop) bool {
		return math.Abs(got.y-want.y) < .011 && math.Abs(got.x0-want.x0) < .09 && math.Abs(got.x1-want.x1) < .09 && math.Abs(got.z0-want.z0) < .05 && math.Abs(got.z1-want.z1) < .05
	}
	node := func(more ...map[string]any) []byte {
		return changedGLB(t, table, func(d map[string]any) {
			nodes, tops := []any{}, []int{}
			for i, n := range more {
				if _, has := n["mesh"]; !has {
					n["mesh"] = 0
				}
				nodes, tops = append(nodes, n), append(tops, i)
			}
			d["nodes"], d["scenes"] = nodes, []any{map[string]any{"nodes": tops}}
		}, nil)
	}
	for name, c := range map[string]struct {
		glb  []byte
		want flatTop
	}{
		"a table":                      {table, flatTop{.75, -.8, .8, -.4, .4}},
		"with a lamp on its right end": {node(map[string]any{}, map[string]any{"translation": []float64{.6, .75, 0}, "scale": []float64{.1, .6, .2}}), flatTop{.75, -.8, .8, -.4, .4}},
		"a desk whose back goes up":    {node(map[string]any{}, map[string]any{"translation": []float64{0, .75, -.3}, "scale": []float64{1, .6, .25}}), flatTop{.75, -.8, .8, -.2, .4}},
		"twice as large by its file":   {node(map[string]any{"scale": []float64{2, 2, 2}}), flatTop{1.5, -1.6, 1.6, -.8, .8}},
		"drawn lying, and stood up":    {node(map[string]any{"rotation": []float64{math.Sqrt(.5), 0, 0, math.Sqrt(.5)}}), flatTop{.8, -.8, .8, -.375, .375}},
		"standing somewhere else":      {node(map[string]any{"translation": []float64{4, 3, -2}}), flatTop{.75, -.8, .8, -.4, .4}},
		"with a rod out of its side":   {node(map[string]any{}, map[string]any{"translation": []float64{1.6, .735, 0}, "scale": []float64{1, .02, .01}}), flatTop{.75, -1.6, 0, -.4, .4}},
		"and out of the other":         {node(map[string]any{}, map[string]any{"translation": []float64{-1.6, .735, 0}, "scale": []float64{1, .02, .01}}), flatTop{.75, 0, 1.6, -.4, .4}},
	} {
		if top, ok := topOf(c.glb); !ok || !near(top, c.want) {
			t.Errorf("%s: %+v %v, want %+v", name, top, ok, c.want)
		}
	}
	for name, glb := range map[string][]byte{
		"a ball": roundGLB(t, 0),
		"a smaller ball": changedGLB(t, roundGLB(t, 0), func(d map[string]any) {
			d["scenes"], d["nodes"] = []any{map[string]any{"nodes": []int{0}}}, []any{map[string]any{"mesh": 0, "scale": []float64{.9, .9, .9}}}
		}, nil),
		"a wardrobe":                         anyBox(t, [3]float32{1.2, 2.2, .6}, 0, 0, false, nil), // its top is out of reach
		"a post":                             anyBox(t, [3]float32{.12, 1, .12}, 0, 0, false, nil),  // no room on it
		"somebody's arms":                    anyBox(t, [3]float32{1.8, 1.5, .2}, 0, 0, false, nil),
		"the back of a chair, from the side": anyBox(t, [3]float32{.2, 1.5, 1.8}, 0, 0, false, nil),
		"a pole on a wide foot":              node(map[string]any{"scale": []float64{.02, 2, .04}}, map[string]any{"scale": []float64{1, .1, 1}}),
		"no model":                           []byte("glTF"),
		"cut off":                            table[:len(table)-40],
		"a node that isn't there":            changedGLB(t, table, func(d map[string]any) { d["scenes"] = []any{map[string]any{"nodes": []int{7}}} }, nil),
		"a scene that isn't there":           changedGLB(t, table, func(d map[string]any) { d["scene"] = 3 }, nil),
		"a mesh that isn't there":            changedGLB(t, table, func(d map[string]any) { d["nodes"] = []any{map[string]any{"mesh": 5}} }, nil),
		"a corner that isn't there":          changedGLB(t, table, nil, func(b []byte) { b[len(b)-4], b[len(b)-3] = 0xff, 0xff }),
		"flat":                               node(map[string]any{"scale": []float64{1, 0, 1}}),
		"nodes in a ring": changedGLB(t, table, func(d map[string]any) {
			d["nodes"] = []any{map[string]any{"children": []int{0}}}
		}, nil),
		"no scene": changedGLB(t, table, func(d map[string]any) { delete(d, "scenes") }, nil),
	} {
		if top, ok := topOf(glb); ok {
			t.Errorf("%s: %+v", name, top)
		}
	}
}

// What a scene's writer hears of one thing goes by what it is.
func TestWhatASceneIsToldOfAThing(t *testing.T) {
	table := anyBox(t, [3]float32{1.6, .75, .8}, 0, 0, false, func(int, float64, float64) color.NRGBA { return color.NRGBA{9, 9, 9, 255} })
	thing := func(kind, look string) assetMade {
		return assetMade{assetAsk: assetAsk{Name: "x", Kind: kind, Look: look, Size: 2}, Path: "assets/x.glb", Data: table, Facts: assetFacts{Size: [3]float64{1.6, .75, .8}}}
	}
	const stands = "Things can stand on it, 0.75 m up"
	for look, table := range map[string]bool{"an oak desk": true, "an oak desk with a lamp on it": true, "a stone fireplace, a wood fire burning in it": true, "a chest full of candles": true,
		"a black iron cauldron on three legs": false, "a kettle": false, "a wooden rowing boat": false, "three glass bottles": false, "a hay cart": false, "a black cat": false} {
		if got := strings.Contains(sceneLine(thing(kindObject, look)), stands); got != table {
			t.Errorf("%s: something can stand on it: %v", look, got)
		}
	}
	rack := thing(kindObject, "a small wooden rack with nine bottles")
	if rack.Name = "potion_bottles"; strings.Contains(sceneLine(rack), stands) {
		t.Error("its name says what it is")
	}
	if s := sceneLine(thing(kindWeapon, "a sword")); !strings.Contains(s, "It lies level, its tip toward the front.") || strings.Contains(s, stands) {
		t.Errorf("a sword: %s", s)
	}
	someone := thing(kindCharacter, "a wizard.")
	someone.Path, someone.Facts.Character = "characters/wizard.glb", &characterFacts{Height: 1.85, Clips: []string{"Idle 3.33 s", "Sword Attack 1.20 s", "Idle 3.33 s"}}
	if s := sceneLine(someone); s != "`characters/wizard.glb`: a wizard. 1.85 m high, about 0.8 m wide with its arms down. It moves: `play` takes Idle and Sword Attack (Idle is what it does by itself)." {
		t.Errorf("a character: %s", s)
	}
	sky := assetMade{assetAsk: assetAsk{Name: "dusk", Kind: kindSky, Look: "a red dusk"}, Path: "assets/dusk.jpg"}
	if s := sceneLine(sky); !strings.HasPrefix(s, "`assets/dusk.jpg`: a red dusk: ") || !strings.Contains(s, skyWords) {
		t.Errorf("a sky: %s", s)
	}
	if s := sceneLine(assetMade{assetAsk: assetAsk{Name: "p", Kind: kindPicture, Look: "a painting"}, Path: "assets/p.jpg"}); s != "`assets/p.jpg`: a painting." {
		t.Errorf("one with no size: %s", s)
	}
	for look, shines := range map[string]bool{"an iron lantern": true, "a lit window": true, "glowing mushrooms": true, "a campfire": true, "a white lighthouse": true, "a stone fireplace": true, "a fire engine": true, "a fireman": false, "a lampoon": false, "a slit": false, "an oak desk": false} {
		if got := shinesSaid([]assetMade{thing(kindObject, look)}) != ""; got != shines {
			t.Errorf("%s gives light: %v", look, got)
		}
	}
	odd := thing(kindObject, "a statue")
	odd.Warning = "its outline didn't fit its picture"
	if s := sceneSheet([]assetMade{odd}, nil); !strings.Contains(s, "deep. Note: its outline didn't fit its picture") && !strings.Contains(s, "in depth. Note: its outline didn't fit its picture") {
		t.Errorf("a warning: %s", s)
	}
	for _, with := range []bool{true, false} { // and that it's nothing to mend in the page, but only when there's one
		if !with {
			odd.Warning = ""
		}
		if s := sceneSheet([]assetMade{odd}, nil); strings.Contains(s, "\n"+sceneNoted+"\n") != with {
			t.Errorf("with a note %v: %s", with, s)
		}
	}
	if s := shinesSaid([]assetMade{thing(kindCharacter, "a man with a lantern"), thing(kindWall, "lit windows")}); s != "" {
		t.Errorf("a character's or a wall's: %s", s)
	}
}

// A model with tools asks with make_assets, within a scene's counts, and hears how a scene is filled at once, and of each
// thing how big it is once it's there. So it does whether it's called by name or read with read_skill.
func TestAnEngineFillsAScene(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	t.Setenv("HOME", t.TempDir())
	a, logPath := engineApp(t, nil)
	sceneStandIns(t, a, true)
	sceneSkill(t, a, "mood", "scene")
	sceneSkill(t, a, "yard", `"true"`)
	send := func(req chatReq) *Session {
		t.Helper()
		req.Model, req.Thinking = "engine:fake", "off"
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		if _, ch := gen.Subscribe(); ch != nil {
			for range ch {
			}
		}
		waitSaved(t, a, gen)
		s, err := a.sessions.Get(gen.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	sess := send(chatReq{Message: "/mood a wizard's workshop", Detail: "medium", Folder: t.TempDir()})
	_, last := msgText(lastRequest(t, logPath)["messages"].([]any)[len(lastRequest(t, logPath)["messages"].([]any))-1])
	for _, want := range []string{"Ask for all of them in one call of make_assets", "Up to 1 character, 6 things and 3 grounds and walls can be made"} {
		if !strings.Contains(last, want) || !strings.Contains(sess.Messages[0].SkillLine, want) {
			t.Errorf("it isn't told %q:\n%s", want, last)
		}
	}
	sess = send(chatReq{SessionID: sess.ID, Message: "use make_game " + sceneAsk, Detail: "medium"}) // later in that chat
	call := sess.Messages[3].Rounds[0].Calls[0]
	for _, want := range []string{"Left out broom", "Chimera is making 8 assets", "(things with the kit's `glb()`, grounds and walls with its `surface()`), each at its real size", sceneHow, "They aren't in the folder yet: a thing takes"} {
		if call.Name != "make_assets" || !strings.Contains(call.Result, want) {
			t.Errorf("make_assets' answer lacks %q:\n%s", want, call.Result)
		}
	}
	if strings.Contains(call.Result, "GLTFLoader") || strings.Contains(call.Result, "function surface(") {
		t.Errorf("it hears of loading them by itself, though its kit does that:\n%s", call.Result)
	}
	// What asset_status says of them, and what the shelf gives at once.
	gen := &generation{id: "g", sessionID: sess.ID, subs: map[chan genEvent]struct{}{}}
	ea := a.gens.newEngineAssets(gen, sess.ID, chatReq{Detail: "medium"})
	ts := &toolSet{app: a, engine: "Fake Flash", folder: sess.Folder, set: toolSetVersion, assets: ea}
	if said, _, bad := ts.readSkill(toolArgs{Name: "yard"}); bad || ea.scene || !strings.Contains(said, "call make_assets with that list") {
		t.Errorf("a game's skill: %v\n%s", ea.scene, said)
	}
	said, _, bad := ts.readSkill(toolArgs{Name: "mood"})
	if bad || !ea.scene || !strings.Contains(said, "Ask for all of them in one call of make_assets") && !strings.Contains(said, "ask only for what's still lacking") || !strings.Contains(said, "shelf of things made before") {
		t.Errorf("read with read_skill: %v\n%s", ea.scene, said)
	}
	id := ""
	for _, it := range a.shelf.List() {
		if it.Name == "desk" {
			id = it.ID
		}
	}
	knight, err := a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "knight", Kind: kindCharacter, Look: "a knight in rusty armour", Size: 1.8}, Data: boxGLB(t, 8, false), MIME: "model/gltf-binary"})
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal([]map[string]any{{"name": "table", "shelf": id}, {"name": "guard", "shelf": knight.ID}, {"name": "stool", "kind": "object", "look": "a stool"}})
	plan, _, bad := ts.makeAssets(toolArgs{Assets: args})
	if !strings.Contains(plan, "`assets/guard.glb`: a knight in rusty armour.") {
		t.Errorf("somebody from the shelf lies elsewhere than the rest: %s", plan)
	}
	if bad || !strings.Contains(plan, "`assets/table.glb`: a heavy oak desk. 0.75 m high, 1.60 m wide, 0.80 m deep. Things can stand on it, 0.75 m up") || !strings.Contains(plan, " Ready now, from the shelf.") {
		t.Errorf("from the shelf: %s", plan)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	how, _, bad := ts.assetStatus(ctx, toolArgs{WaitSeconds: 30})
	if bad || !strings.Contains(how, "`assets/stool.glb`: a stool. 0.75 m high, 1.60 m wide, 0.80 m deep. Things can stand on it, 0.75 m up") {
		t.Errorf("asset_status: %s", how)
	}
	// Not with Detail at low, nor in a chat whose tools can't ask.
	low := a.gens.newEngineAssets(gen, sess.ID, chatReq{Detail: "low"})
	ts = &toolSet{app: a, engine: "Fake Flash", folder: sess.Folder, set: toolSetVersion, assets: low}
	if said, _, _ := ts.readSkill(toolArgs{Name: "mood"}); low.scene || strings.Contains(said, "make_assets") {
		t.Errorf("with Detail at low: %s", said)
	}
	short := &toolSet{app: a, engine: "x", folder: sess.Folder, set: toolSetVersion, short: true, assets: a.gens.newEngineAssets(gen, sess.ID, chatReq{Detail: "max"})}
	if said, _, _ := short.readSkill(toolArgs{Name: "mood"}); strings.Contains(said, "make_assets") || strings.Contains(said, noModelsLine) {
		t.Errorf("with the short wording: %s", said)
	}
	none := &toolSet{app: a, engine: "x", folder: sess.Folder, set: toolSetVersion}
	if said, _, bad := none.readSkill(toolArgs{Name: "mood"}); bad || strings.Contains(said, "make_assets") {
		t.Errorf("with nothing to ask with: %s", said)
	}
}

// The example a scene's writer gets runs as it stands: small models take it over word for word.
func TestTheExampleForASceneRuns(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	_, code, ok := strings.Cut(sceneHow, "```js\n")
	code, _, ok2 := strings.Cut(code, "```\n")
	if !ok || !ok2 {
		t.Fatal("no example in it")
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	put := func(from, to string) {
		b, err := os.ReadFile(filepath.Join("skills", "atmosphere", "assets", from))
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, to), b, 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	put("air-kit.js", "air-kit.js")
	for _, f := range []string{"desk", "chair", "lantern", "barrel", "skull"} {
		put("assets/crate.glb", "assets/"+f+".glb")
	}
	page := `<!doctype html><html><body><script type="importmap">{"imports": {"three": "https://cdn.jsdelivr.net/npm/three@0.170.0/build/three.module.js", "three/addons/": "https://cdn.jsdelivr.net/npm/three@0.170.0/examples/jsm/"}}</script>
<script src="air-kit.js"></script><script type="module">
import * as THREE from "three";
const { glb, lamp, sky, tick } = await Air;
const renderer = new THREE.WebGLRenderer(), scene = new THREE.Scene(), camera = new THREE.PerspectiveCamera(50, 1.6, 0.1, 100);
renderer.setSize(640, 400); document.body.append(renderer.domElement); camera.position.set(0, 2, 5);
scene.add(sky({ top: "#334", horizon: "#667" }));
` + code + `
await Promise.all([...Object.values(set).flat()]);
for (const c of [...set.desk[0].children]) if (c.userData.here) await c;
if (set.barrel.length !== 2 || !set.barrel[1].parent || set.desk[0].children.length !== 2 || !set.desk[0].children.some((c) => c.position.y > 0.1)) throw new Error("the things aren't where they should be: " + set.desk[0].children.map((c) => c.position.y));
renderer.setAnimationLoop((t) => { tick(t / 1000); camera.lookAt(Math.sin(t / 900), 0.5, -2); renderer.render(scene, camera); });
</script></body></html>`
	if pc := playPage(t.Context(), page, dir, false); !pc.OK || len(pc.Problems) != 0 {
		t.Errorf("the example: %s", strings.Join(pc.Problems, "\n"))
	}
}
