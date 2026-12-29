package main

import (
	"context"
	"encoding/json"
	"errors"
	"image/color"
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

// afterReplies waits until a chat has so many messages and none is still being written: Chimera's own message and the reply to
// it come after a reply that asked for things.
func afterReplies(t *testing.T, a *App, id string, n int) *Session {
	t.Helper()
	for range 800 {
		if s, err := a.sessions.Get(id); err == nil && len(s.Messages) >= n && s.Messages[len(s.Messages)-1].Status != "pending" {
			return s
		}
		time.Sleep(25 * time.Millisecond)
	}
	s, _ := a.sessions.Get(id)
	t.Fatalf("%d messages, not %d", len(s.Messages), n)
	return nil
}

// inAssets are the files in a chat's folder of assets.
func inAssets(folder string) (names []string) {
	files, _ := os.ReadDir(filepath.Join(folder, "assets"))
	for _, f := range files {
		names = append(names, f.Name())
	}
	return names
}

const paintedPage = "```html\n<!DOCTYPE html><html><body>a page</body></html>\n```"

// In a chat that had /parallax, a model without tools has real 3D things made for the scene that's called for next. The boat
// is still the painting's when that is asked for again.
func TestASceneAfterAPainting(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	a.skills.installBuiltins()
	sceneStandIns(t, a, true)
	const w, h = 480, 270
	var mu sync.Mutex
	var heads []string
	usual := a.assetSteps
	a.assetSteps = func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
		mu.Lock()
		heads = append(heads, head)
		mu.Unlock()
		if strings.Contains(string(input), "flat, solid") {
			return []StepFile{{Name: "p.png", Data: layerFor(t, string(input), w, h, litOn(w, h, 230, 20, 225), color.NRGBA{90, 40, 40, 255})}}, "", nil
		}
		return usual(ctx, m, head, input, progress)
	}
	folder := chatFolderWith(t, nil)
	req := func(words string) chatReq {
		return chatReq{Message: words, Model: "eyes:12b", Here: true, Detail: "medium"}
	}
	first := req("/parallax a harbor at night")
	first.Folder = folder
	o.next(toolsSay("These four.\n\n```chimera-assets\n"+layersAsk+"\n```"), toolsSay(paintedPage))
	sess, _ := send(first)
	sess = afterReplies(t, a, sess.ID, 4)
	var kept []string
	for _, f := range sess.Messages[1].Files {
		b, _ := json.Marshal(f.Layer)
		kept = append(kept, f.Name+string(b))
	}
	if got := strings.Join(kept, " "); got != `sky.jpg{"is":"back","depth":0,"size":1,"style":"oil painting"} hills.png{"is":"band","depth":0.2,"size":0.5,"style":"oil painting","lamps":true} `+
		`boat.png{"is":"thing","depth":0.6,"size":0.25,"style":"oil painting","lamps":true} quay.png{"is":"band","depth":1,"size":0.3,"style":"oil painting","lamps":true}` {
		t.Errorf("its layers are kept as %s", got)
	}

	heads = nil
	o.next(toolsSay("It gets these.\n\n```chimera-assets\n"+`[{"name":"desk","kind":"object","look":"a heavy oak desk","size":1.6},{"name":"slabs","kind":"ground","look":"stone slabs","size":3}]`+"\n```"), toolsSay(paintedPage))
	again := req("/atmosphere a wizard's workshop")
	again.SessionID = sess.ID
	send(again)
	sess = afterReplies(t, a, sess.ID, 8)
	if by := sess.Messages[6]; !slices.Contains(heads, "meshes") || !slices.Contains(inAssets(folder), "desk.glb") || slices.Contains(inAssets(folder), "desk.png") ||
		!strings.Contains(sess.Messages[4].SkillLine, "real 3D models") || strings.Contains(sess.Messages[4].SkillLine, "the layers are painted for you") || !strings.HasPrefix(by.Content, "[Chimera: the things for this scene are ready.") {
		t.Errorf("a scene after a painting: made with %v, in the folder %v, and told %s", heads, inAssets(folder), by.Content)
	}

	o.next(toolsSay("Larger.\n\n```chimera-assets\n"+`[{"name":"boat","kind":"picture","look":"a fishing boat, larger","size":0.4}]`+"\n```"), toolsSay(paintedPage))
	again = req("now the boat of the painting again, larger")
	again.SessionID = sess.ID
	send(again)
	sess = afterReplies(t, a, sess.ID, 12)
	if by := sess.Messages[10].Content; !strings.Contains(by, "depth: 0.6, thing: true, height: 0.4") || !strings.Contains(by, "`boat` takes the place of the one it was made for") {
		t.Errorf("the painting's boat after that scene: %s", by)
	}
}

// A chat with a painting works in the Blender that's open as well, with nothing else on. "Paint the boat again" goes the painting's way,
// also once something was built there, and what may be about either is no order for Blender: a model that answers in words isn't sent to
// run a script in the person's scene.
func TestAPaintingInAChatThatWorksInBlender(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	a.skills.installBuiltins()
	sceneStandIns(t, a, true)
	noted, _ := openBlender(t, a, "window")
	person(t, a, yesFor("chat"))
	a.assetSteps = func(_ context.Context, _ assetMaker, _ string, input []byte, _ func(string, float64)) ([]StepFile, string, error) {
		return []StepFile{{Name: "p.png", Data: layerFor(t, string(input), 480, 270, litOn(480, 270, 230, 20, 225), color.NRGBA{90, 40, 40, 255})}}, "", nil
	}
	o.next(toolsSay("These four.\n\n```chimera-assets\n"+layersAsk+"\n```"), toolsSay(paintedPage))
	sess, _ := send(chatReq{Message: "/parallax a harbor at night", Model: "eyes:12b", Here: true, Detail: "medium", Folder: chatFolderWith(t, nil)})
	afterReplies(t, a, sess.ID, 4)
	r := httptest.NewRequest("PATCH", "/api/sessions/"+sess.ID, strings.NewReader(`{"work_in": ["blender"]}`))
	r.Header.Set("X-Chimera", "1")
	w := httptest.NewRecorder()
	if a.buildRoutes().ServeHTTP(w, r); w.Code != 200 {
		t.Fatalf("Work in Blender: %d %s", w.Code, w.Body)
	}
	says := func(words string, n int, replies ...toolsReply) (*Session, []map[string]any) {
		t.Helper()
		o.got() // what came before
		o.next(replies...)
		send(chatReq{SessionID: sess.ID, Message: words, Model: "eyes:12b", Here: true, Detail: "medium"})
		now := afterReplies(t, a, sess.ID, n)
		reqs, _, _ := o.got()
		return now, reqs
	}
	ran := func() int { return strings.Count(noted(), "execute_blender_code") }

	if _, reqs := says("Add a lighthouse", 6, toolsSay("I've added a lighthouse.")); len(reqs) != 1 || len(toolNamesIn(reqs[0])) == 0 || ran() != 0 {
		t.Errorf("what may be for the painting: %d requests, %d scripts\n%s", len(reqs), ran(), mustJSON(msgsOf(reqs[len(reqs)-1])))
	}
	if _, reqs := says("Add a cube to the scene.", 8, toolsSay("I've added a cube."), callsTool("execute_blender_code", bpyCall("import bpy\nadd('Cube')")), toolsSay("It's there.")); len(reqs) != 3 || ran() != 1 {
		t.Errorf("what's for Blender: %d requests, %d scripts", len(reqs), ran())
	}
	now, reqs := says("Paint the boat again, larger", 12, toolsSay("Larger.\n\n```chimera-assets\n"+`[{"name":"boat","kind":"picture","look":"a fishing boat, larger","size":0.4}]`+"\n```"), toolsSay(paintedPage))
	if len(reqs) != 2 || len(toolNamesIn(reqs[0])) != 0 || !strings.Contains(now.Messages[10].Content, "`boat` takes the place of the one it was made for") || ran() != 1 {
		t.Errorf("the boat again: %d requests, tools %v, %d scripts, and then %s", len(reqs), toolNamesIn(reqs[0]), ran(), now.Messages[10].Content)
	}
}

// Whether a message in such a chat is about its painting, may be, or isn't.
func TestWhatsForThePaintingInABlenderChat(t *testing.T) {
	a, _ := toolsApp(t, newToolsOllama(t))
	a.skills.installBuiltins()
	painted := []SessionMessage{{Role: "user", Skills: []string{"parallax"}}, {Role: "assistant", Files: []SessionFile{{Name: "sky.jpg", Layer: &keptLayer{Is: layerBack}}, {Name: "fishing-boat.png", Layer: &keptLayer{Is: layerThing}}}}}
	ran := func(name string, wrong bool) SessionMessage {
		return SessionMessage{Role: "assistant", Rounds: []ToolRound{{Calls: []ToolCall{{Name: name, Error: wrong}}}}}
	}
	built := append(slices.Clone(painted), SessionMessage{Role: "user"}, ran("execute_blender_code", false))
	looked := append(slices.Clone(painted), SessionMessage{Role: "user"}, ran("blender_list_objects", false), ran("execute_blender_code", true))
	model := append(slices.Clone(painted), SessionMessage{Role: "assistant", Files: []SessionFile{{Name: "scene.glb", Path: "scene.glb"}}})
	for _, c := range []struct {
		before   []SessionMessage
		text     string
		its, may bool
	}{
		{painted, "Paint the boat again, larger", true, true},
		{painted, "Can you paint the fishing boat red?", true, true},
		{painted, "Add a lighthouse", false, true},
		{painted, "Make the boat larger", false, true},
		{painted, "Paint a boat", false, true},
		{painted, "Paint the boat in Blender", false, false},
		{painted, "Add a lighthouse to the scene", false, false},
		{painted, "Make a 3D model of the boat", false, false},
		{looked, "Add a lighthouse", false, true},
		{built, "Paint the boat again, larger", true, true},
		{built, "Repaint the sky of the painting", true, true},
		{built, "Paint the boat red", false, true},
		{built, "Add a lighthouse", false, false},
		{built, "Build a chair", false, false},
		{append(slices.Clone(built), painted...), "Add a lighthouse", false, true},
		{model, "Paint the boat again, larger", false, false},
		{nil, "Paint the boat again, larger", false, false},
	} {
		sess := &Session{WorkIn: []string{"blender"}, Messages: c.before}
		if its, may := a.inPainting(sess, c.text); its != c.its || may != c.may {
			t.Errorf("%d messages, %q: it's about the painting %v, may be %v", len(c.before), c.text, its, may)
		}
		if _, tools := a.toolsFor(sess, chatReq{Model: "tiny:4b", Here: true}, c.text, SessionMessage{}, nil); tools == c.its {
			t.Errorf("%d messages, %q: with Blender's tools %v", len(c.before), c.text, tools)
		}
		if sess.WorkIn = nil; true {
			if its, may := a.inPainting(sess, c.text); its || may {
				t.Errorf("%q in a chat that works in no program", c.text)
			}
		}
	}
}

// With its tools on, a model in Ollama has the boat of its painting painted again as the thing it is there, and one more thing
// as a layer. A portrait for a card is a picture like any other.
func TestPicturesAfterAPaintingWithTools(t *testing.T) {
	o := newToolsOllama(t)
	const w, h = 672, 384
	var mu sync.Mutex
	var asked []string
	a, send := reachApp(t, o, func(_ context.Context, look string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, look)
		return layerFor(t, look, w, h, litOn(w, h, 187, 118, 195), color.NRGBA{90, 40, 40, 255}), nil
	})
	a.skills.installBuiltins()
	folder := chatFolderWith(t, nil)
	o.next(toolsSay("These four.\n\n```chimera-assets\n"+layersAsk+"\n```"), toolsSay(paintedPage))
	sess, _ := send(chatReq{Message: "/parallax a harbor at night", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	sess = afterReplies(t, a, sess.ID, 4)
	ask := func(words, call string) (painter, told string) {
		t.Helper()
		mu.Lock()
		asked = nil
		mu.Unlock()
		o.next(callsTool("make_assets", call), toolsSay("There."))
		send(chatReq{SessionID: sess.ID, Message: words, Model: "tiny:4b", Here: true, ToolsOn: true})
		reqs, _, _ := o.got()
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(asked, "\n"), lastOf(reqs[len(reqs)-1])
	}
	painter, told := ask("paint the boat again, larger", `{"assets":[{"name":"boat","kind":"picture","look":"A red fishing boat, larger."}]}`)
	if !strings.Contains(painter, "with a wide margin on every side: a red fishing boat, larger. Style: oil brushwork.") ||
		!strings.Contains(told, "{ src: 'assets/boat-2.png', depth: 0.6, thing: true, height: 0.25") || !strings.Contains(told, "`boat` takes the place of the one it was made for, and keeps that one's depth, `moves` and place. The others stay. Put that into the page now.") || strings.Contains(told, "This is their list for the page") {
		t.Errorf("the boat again: the painter is asked for %q, the model is told\n%s", painter, told)
	}
	painter, told = ask("add a lighthouse on the left", `{"assets":[{"name":"lighthouse","kind":"object","look":"A white lighthouse with a lit lamp.","size":0.5}]}`)
	if !strings.Contains(painter, "with a wide margin on every side: a white lighthouse with a lit lamp. Style: oil brushwork.") || !strings.Contains(told, "{ src: 'assets/lighthouse.png', depth: 0.6, thing: true, height: 0.5") || !strings.Contains(told, "`lighthouse` is new and joins that list") {
		t.Errorf("one more: the painter is asked for %q, the model is told\n%s", painter, told)
	}
	painter, told = ask("now paint me a watercolour portrait of the lighthouse keeper, for a birthday card",
		`{"assets":[{"name":"keeper","kind":"picture","look":"An old lighthouse keeper with a white beard.","shape":"portrait"}],"style":"Watercolour; soft blues"}`)
	if painter != "Watercolour: An old lighthouse keeper with a white beard. Soft blues. A vertical picture." || strings.Contains(told, "Parallax(") || !slices.Contains(inAssets(folder), "keeper.jpg") {
		t.Errorf("a portrait: the painter is asked for %q, the folder has %v, and the model is told\n%s", painter, inAssets(folder), told)
	}
}

// A model outside Ollama is told of a scene's or a game's things when that's called for after a painting, and gets them. What
// it asks for later in a chat about its painting is for that, also when its message is written again.
func TestAnEngineAfterAPainting(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	t.Setenv("HOME", t.TempDir())
	a, _ := engineApp(t, nil)
	a.skills.installBuiltins()
	sceneStandIns(t, a, true)
	const w, h = 480, 270
	usual := a.assetSteps
	a.assetSteps = func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
		if strings.Contains(string(input), "flat, solid") {
			return []StepFile{{Name: "p.png", Data: layerFor(t, string(input), w, h, litOn(w, h, 230, 20, 225), color.NRGBA{90, 40, 40, 255})}}, "", nil
		}
		return usual(ctx, m, head, input, progress)
	}
	folder := t.TempDir()
	id := ""
	send := func(req chatReq) (*Session, map[string]string) {
		t.Helper()
		req.Model, req.Thinking, req.Detail = "engine:fake", "off", "medium"
		if req.SessionID = id; id == "" {
			req.Folder = folder
		}
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, err := a.sessions.Get(gen.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		id = s.ID
		said := map[string]string{}
		for _, r := range s.Messages[len(s.Messages)-1].Rounds {
			for _, c := range r.Calls {
				said[c.Name] = c.Result
			}
		}
		return s, said
	}
	send(chatReq{Message: "/parallax a harbor at night"})
	_, said := send(chatReq{Message: "use make_game " + layersAsk}) // it had asked something first
	if !strings.Contains(said["make_assets"], "assets/boat.png") || !strings.Contains(said["make_assets"], "Call asset_status with wait_seconds now: it gives you the layers") || strings.Contains(said["make_assets"], "Go on with the page meanwhile") ||
		!strings.Contains(said["asset_status"], "This is their list for the page") || !strings.Contains(said["asset_status"], "{ src: 'assets/boat.png', depth: 0.6, thing: true, height: 0.25") {
		t.Errorf("its painting: %v", said)
	}
	_, said = send(chatReq{Message: `use make_game [{"name":"boat","kind":"object","look":"a larger boat","size":0.4}]`})
	if !strings.Contains(said["asset_status"], "{ src: 'assets/boat-2.png', depth: 0.6, thing: true, height: 0.4") || !strings.Contains(said["asset_status"], "These are for the page that has the painting") {
		t.Errorf("the boat again: %s", said["asset_status"])
	}
	_, said = send(chatReq{Message: `use make_game [{"name":"boat","kind":"object","look":"a boat for a page in 3D"}]`})
	if !strings.Contains(said["make_assets"], "assets/boat.glb") {
		t.Errorf("a 3D model of the boat: %s", said["make_assets"])
	}
	s, _ := send(chatReq{Message: "/atmosphere the same harbor in 3D"})
	if line := s.Messages[len(s.Messages)-2].SkillLine; !strings.Contains(line, "real 3D models") || strings.Contains(line, "the layers are painted for you") {
		t.Errorf("for a scene it's told\n%s", line)
	}
	_, said = send(chatReq{Message: `use make_game [{"name":"crate","kind":"object","look":"a wooden crate","size":1},{"name":"rifle","kind":"weapon","look":"a rifle"},{"name":"sky","kind":"sky","look":"a storm"}]`})
	if got := said["make_assets"]; !strings.Contains(got, "assets/crate.glb") || !strings.Contains(got, "assets/rifle.glb") || !strings.Contains(got, "360°") {
		t.Errorf("things for the scene: %s", got)
	}
	_, said = send(chatReq{Message: `use make_game [{"name":"boat","kind":"picture","look":"the boat of that painting, with a sail"}]`}) // a scene has no pictures of its own
	if got := said["asset_status"]; !strings.Contains(got, "depth: 0.6, thing: true, height: 0.4") || !strings.Contains(got, "`boat` takes the place of the one it was made for") {
		t.Errorf("the painting's boat after a scene: %s %s", said["make_assets"], got)
	}

	// Written again, a message goes by the skill it went with. Of three it calls the last is left out, and counts for nothing.
	id, folder = "", t.TempDir()
	const boat = `use make_game [{"name":"boat","kind":"object","look":"a boat"}]`
	if s, said = send(chatReq{Message: boat}); !strings.Contains(said["make_assets"], "assets/boat.glb") {
		t.Errorf("a boat in a chat with no painting: %s", said["make_assets"])
	}
	a.sessions.Update(s.ID, func(s *Session) { s.Messages[0].Skills, s.Messages[0].SkillLine = []string{"parallax"}, "its notes" })
	if _, said = send(chatReq{Regenerate: true}); !strings.Contains(said["make_assets"], "assets/boat.png") {
		t.Errorf("a boat, written again in a message that went with /parallax: %s", said["make_assets"])
	}
	id, folder = "", t.TempDir()
	if _, said = send(chatReq{Message: strings.Replace(boat, "a boat", "a /signal /pixel-art /parallax boat", 1)}); !strings.Contains(said["make_assets"], "assets/boat.png") {
		t.Errorf("/parallax as one of two skills and a style: %s", said["make_assets"])
	}
	id, folder = "", t.TempDir()
	if _, said = send(chatReq{Message: strings.Replace(boat, "a boat", "a /canvas-game /pixel-art /parallax boat", 1)}); !strings.Contains(said["make_assets"], "assets/boat.glb") {
		t.Errorf("/parallax as one skill too many: %s", said["make_assets"])
	}

	// A model that reads the skill itself has layers painted, until it reads another for other things.
	gen := &generation{id: "g", sessionID: s.ID, subs: map[chan genEvent]struct{}{}}
	for then, told := range map[string]string{"canvas-game": "", "atmosphere": "real 3D models", "third-person-shooter": "this skill was written for models that ask with a"} {
		ts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetVersion, assets: a.gens.newEngineAssets(gen, s.ID, chatReq{Detail: "medium"})}
		layer := func() bool {
			_, n, _ := ts.assets.layered([]assetAsk{{Name: "boat", Kind: kindObject, Look: "a boat", Size: 1}})
			return n > 0
		}
		if said, _, _ := ts.readSkill(toolArgs{Name: "parallax"}); !layer() || !strings.Contains(said, "the layers are painted for you") {
			t.Errorf("having read the skill, a model has no layers painted: %s", said)
		}
		if said, _, _ := ts.readSkill(toolArgs{Name: then}); layer() != (told == "") || !strings.Contains(said, told) || strings.Contains(said, "the layers are painted for you") {
			t.Errorf("after reading %s, a boat is a layer: %v, and it's told\n%s", then, layer(), said)
		}
		ts.assets.painting.called, ts.skills = true, nil
		if ts.readSkill(toolArgs{Name: then}); !layer() {
			t.Errorf("a look into %s ends the painting its message called for", then)
		}
	}
}

// What a chat's painting has is painted again in its place: what it is there, how deep and how high, and in the painting's
// style. Three of them don't make one the sky. A sky with two or more new ones is another painting.
func TestLayersThatArePaintedAgain(t *testing.T) {
	had := map[string]keptLayer{"sky": {Is: layerBack, Size: 1, Style: "oil"}, "hills": {Is: layerBand, Depth: .2, Size: .5, Style: "oil"},
		"boat": {Is: layerThing, Depth: .6, Size: .25, Style: "oil", Lamps: true}, "quay": {Is: layerBand, Depth: 1, Size: .3, Style: "oil"}}
	for list, want := range map[string]string{
		`[{"name":"boat","kind":"object","look":"a larger boat","size":0.4}]`:                                                                                                                    "boat* thing 0.6 0.4 oil",
		`[{"name":"boat","kind":"picture","look":"a boat with a sail"}]`:                                                                                                                         "boat* thing 0.6 0.25 oil",
		`[{"name":"larger-boat","kind":"object","look":"a larger boat"},{"name":"quay-2","kind":"object","look":"a quay","style":"ink"}]`:                                                        "boat* thing 0.6 0.25 ink, quay* band 1 0.3 ink",
		`[{"name":"hills","kind":"picture","look":"hills in snow","size":0.6},{"name":"boat","kind":"object","look":"a boat in snow"},{"name":"quay","kind":"picture","look":"a quay in snow"}]`: "hills* band 0.2 0.6 oil, boat* thing 0.6 0.25 oil, quay* band 1 0.3 oil",
		`[{"name":"sky","kind":"sky","look":"dawn"}]`:                                                                                                                                            "sky* back 0 1 oil",
		`[{"name":"dawn","kind":"sky","look":"dawn"},{"name":"hills","kind":"picture","look":"hills"}]`:                                                                                          "dawn* back 0 1 oil, hills* band 0.2 0.5 oil",
		`[{"name":"sky","kind":"sky","look":"dawn"},{"name":"lighthouse","kind":"object","look":"a lighthouse"}]`:                                                                                "sky* back 0 1 oil, lighthouse thing 0.6 0.35 oil",
		`[{"name":"lighthouse","kind":"object","look":"a lighthouse"},{"name":"reeds","kind":"picture","look":"reeds","size":0.28}]`:                                                             "lighthouse thing 0.6 0.35 oil, reeds band 1 0.28 oil",
	} {
		if got, whole := layersOf(t, list, had); got != want || whole {
			t.Errorf("%s\n gives %s (whole %v)\n  want %s", list, got, whole, want)
		}
	}
	for list, want := range map[string]string{
		`[{"name":"sky","kind":"sky","look":"snow clouds","style":"ink"},{"name":"mountains","kind":"picture","look":"mountains"},{"name":"village","kind":"picture","look":"a village"},{"name":"fence","kind":"picture","look":"a fence"}]`: "sky back 0 1 ink, mountains band 0.2 0.55 ink, village band 0.6 0.42 ink, fence band 1 0.28 ink",
		`[{"name":"sky","kind":"sky","look":"a sky","style":"ink"},{"name":"hills","kind":"object","look":"one hill"},{"name":"church","kind":"object","look":"a church"},{"name":"fence","kind":"picture","look":"a fence","size":0.2}]`:     "sky back 0 1 ink, hills thing 0.2 0.35 ink, church thing 0.6 0.35 ink, fence band 1 0.2 ink",
	} {
		if got, whole := layersOf(t, list, had); got != want || !whole {
			t.Errorf("another painting: %s\n gives %s (whole %v)\n  want %s", list, got, whole, want)
		}
	}
	if got, whole := layersOf(t, `[{"name":"dusk","kind":"picture","look":"dusk, redder"}]`, map[string]keptLayer{"dusk": {Is: layerBack, Size: 1}, "town": {Is: layerBand, Size: .4}}); got != "dusk* back 0 1 " || whole {
		t.Errorf("a sky that isn't called one: %s", got)
	}
	if again, _, _ := (painting{called: true, had: had}).take([]assetAsk{{Name: "boat", Kind: kindObject, Look: "a boat"}}, ""); !again[0].Lamps {
		t.Error("the lantern of the boat goes out when it's painted again")
	}
}

// After a painting, what a chat asks for next is a layer when it's for the painting, and made as anywhere else when it isn't.
func TestWhichRequestsAreLayers(t *testing.T) {
	had := map[string]keptLayer{"sky": {Is: layerBack}, "boat": {Is: layerThing}, "quay": {Is: layerBand}}
	for _, c := range []struct {
		what string
		p    painting
		list string
		want string
	}{
		{"the skill is called", painting{called: true, had: had}, `[{"name":"cat","kind":"object","look":"a cat","size":3},{"name":"a","kind":"picture","look":"b"}]`, "++"},
		{"its model read it", painting{read: true, had: had}, `[{"name":"cat","kind":"object","look":"a cat"}]`, "+"},
		{"asked for a word later, with nothing painted yet", painting{goesOn: true}, `[{"name":"a","kind":"picture","look":"b"},{"name":"boat","kind":"vehicle","look":"a boat","size":9}]`, "++"},
		{"the boat again", painting{goesOn: true, had: had}, `[{"name":"boat","kind":"picture","look":"a boat"}]`, "+"},
		{"the boat again, as a thing", painting{goesOn: true, had: had}, `[{"name":"boat-2","kind":"vehicle","look":"a boat"}]`, "+"},
		{"one more", painting{goesOn: true, had: had}, `[{"name":"lighthouse","kind":"object","look":"a lighthouse","size":0.5},{"name":"reeds","kind":"picture","look":"reeds","size":0.3}]`, "++"},
		{"a portrait for a card", painting{goesOn: true, had: had}, `[{"name":"keeper","kind":"picture","look":"the keeper","shape":"portrait"}]`, "-"},
		{"three pictures for a site, and one that says 1", painting{goesOn: true, had: had}, `[{"name":"a","kind":"picture","look":"a"},{"name":"b","kind":"picture","look":"b"},{"name":"c","kind":"picture","look":"c","size":1}]`, "---"},
		{"another painting", painting{goesOn: true, had: had}, `[{"name":"dawn","kind":"sky","look":"a"},{"name":"woods","kind":"picture","look":"b"},{"name":"fox","kind":"character","look":"c"}]`, "+++"},
		{"a 3D model of the boat", painting{goesOn: true, solid: true, had: had}, `[{"name":"boat","kind":"object","look":"a boat"}]`, "-"},
		{"one measured in metres", painting{goesOn: true, had: had}, `[{"name":"boat","kind":"object","look":"a boat","size":8},{"name":"crate","kind":"object","look":"a crate","size":0.8}]`, "--"},
		{"a game's things, after /third-person-shooter", painting{had: had}, `[{"name":"crate","kind":"object","look":"a crate"},{"name":"rifle","kind":"weapon","look":"a rifle"},{"name":"sky","kind":"sky","look":"a storm"}]`, "---"},
		{"the painting's boat, after a game", painting{had: had}, `[{"name":"boat","kind":"picture","look":"a boat"},{"name":"boat","kind":"object","look":"a boat"}]`, "+-"},
	} {
		entries, _ := assetEntries([]byte(c.list))
		asks := assetsFrom(entries)
		if c.what == "the painting's boat, after a game" {
			asks[1].Name = "boat"
		}
		got := ""
		for _, is := range c.p.layersIn(asks) {
			got += map[bool]string{true: "+", false: "-"}[is]
		}
		if got != c.want {
			t.Errorf("%s: %s, not %s", c.what, got, c.want)
		}
	}
	// A model without tools asks in a block, which in a chat about its painting is for that. After a scene only a list of nothing
	// but the painting's own pictures is.
	pic, thing, desk := assetAsk{Name: "boat", Kind: kindPicture}, assetAsk{Name: "boat", Kind: kindObject}, assetAsk{Name: "desk", Kind: kindPicture}
	for _, c := range []struct {
		goesOn bool
		asks   []assetAsk
		want   bool
	}{{true, []assetAsk{desk}, true}, {false, []assetAsk{pic}, true}, {false, []assetAsk{thing}, false}, {false, []assetAsk{pic, desk}, false}, {false, nil, false}} {
		if got := (painting{goesOn: c.goesOn, had: had}).block(c.asks); got != c.want {
			t.Errorf("a block of %v is the painting's: %v", c.asks, got)
		}
	}
	for words, solid := range map[string]bool{"make a 3D model of the boat": true, "now a shooter game in that harbour": true, "a three.js page of it": true, "a crate and a barrel for my Unity project": true, "add a lighthouse on the left": false, "paint the boat again, larger": false} {
		if got := solidAsked.MatchString(words); got != solid {
			t.Errorf("%q asks for something in 3D: %v", words, got)
		}
	}
}

// Where a model outside Ollama has nothing to ask for pictures with, /parallax is refused by its own name before anything is
// begun. A new chat helps only where this one is too old for that.
func TestAnEngineThatCantHaveLayersPainted(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	painter := func(a *App) {
		a.skills.installBuiltins()
		standInHead(t, a.dataDir, "draws", `{"chimera_plugin":1,"id":"draws","name":"draws","version":"1","summary":"x","task_kinds":["image-generation"],"accepts":["image/png"],"optional_input":true,"produces":["image/png"],"entry":"run.py","input_schema":{"type":"object","properties":{"prompt":{"type":"string"}}}}`, "x", []byte("x"))
		a.tools.scan()
		if !a.canPaint(chatReq{}) {
			t.Skip("runs stand-in Heads in macOS's sandbox")
		}
	}
	a, _ := engineApp(t, func(s *EngineSpec) { off := false; s.Tools = &off })
	painter(a)
	for _, m := range []string{"/parallax a harbor", "/signal /parallax a harbor"} {
		if _, err := a.gens.Start(chatReq{Message: m, Model: "engine:fake", Thinking: "off"}); err == nil || err.Error() != "/parallax has pictures painted, which this model can't ask for: pick a model in Ollama for it" {
			t.Errorf("%s: %v", m, err)
		}
	}
	if n := len(a.sessions.List()); n != 0 {
		t.Errorf("%d chats were begun", n)
	}
	a, _ = engineApp(t, nil)
	painter(a)
	gen, err := a.gens.Start(chatReq{Message: "hello", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	a.sessions.Update(gen.sessionID, func(s *Session) { s.Start.Tools = toolSetAssets - 1 })
	if _, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "/parallax a harbor", Model: "engine:fake", Thinking: "off"}); err == nil || !strings.HasSuffix(err.Error(), "which this chat can't ask for: start a new chat for it, or pick a model in Ollama") {
		t.Errorf("in a chat from before make_assets: %v", err)
	}
	for set, there := range map[int]bool{toolSetAssets - 1: false, toolSetAssets: true} {
		if got := slices.ContainsFunc(a.skills.IndexLinesFor(set), func(l string) bool { return strings.HasPrefix(l, "- parallax: ") }); got != there {
			t.Errorf("a chat with tool set %d is told of the skill: %v", set, got)
		}
	}
}

// /parallax is offered, and picked by a message's words, only where a picture tool is there and something may be made.
func TestWhenAPaintingIsOffered(t *testing.T) {
	const words = "make a parallax scene of a harbour at night in the rain"
	offered := func(a *App, detail string) (chip, withStyle bool) {
		req := chatReq{Model: "eyes:12b", Here: true, Detail: detail}
		called := calledIn("/signal "+words, a.skills.List())
		return slices.Contains(a.suggestSkills("", words, req), "parallax"), hasSkill(a.calledJob(&Session{}, "/signal "+words, req, called).cands, "parallax")
	}
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	a.skills.installBuiltins()
	if chip, withStyle := offered(a, ""); chip || withStyle {
		t.Errorf("without a picture tool: offered %v, with a style %v", chip, withStyle)
	}
	a, send := reachApp(t, o, func(context.Context, string) ([]byte, error) { return aPicture(64, 64), nil })
	a.skills.installBuiltins()
	if chip, withStyle := offered(a, ""); !chip || !withStyle {
		t.Errorf("with one in the network: offered %v, with a style %v", chip, withStyle)
	}
	if chip, withStyle := offered(a, "off"); chip || withStyle {
		t.Errorf("where nothing is to be made: offered %v, with a style %v", chip, withStyle)
	}
	a.updateConfig(func(c *Config) { c.SkillsAuto = true })
	o.summary = `{"skills": ["parallax"]}` // what a model that's asked which one fits says
	o.next(toolsSay("Shall it have a lighthouse?"))
	sess, _ := send(chatReq{Message: words, Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil)})
	if m := sess.Messages[0]; !slices.Equal(m.Skills, []string{"parallax"}) || !strings.Contains(m.SkillLine, "the layers are painted for you") || !strings.Contains(m.SkillLine, "Chimera has them painted on Attic.") {
		t.Errorf("picked by its words it goes with %v and is told\n%s", m.Skills, m.SkillLine)
	}
}

// Seven layers are painted at most, asked for in a block or with make_assets. The writer hears what was left out, and the last
// that's there stands right before the camera.
func TestMoreLayersThanAPaintingHas(t *testing.T) {
	o := newToolsOllama(t)
	const w, h = 480, 270
	pic := layerDrawn(t, w, h, litOn(w, h, 187, 118, 195), color.NRGBA{90, 40, 40, 255})
	a, send := reachApp(t, o, func(context.Context, string) ([]byte, error) { return pic, nil })
	a.skills.installBuiltins()
	list := `[{"name":"sky","kind":"sky","look":"a sky"}`
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		list += `,{"name":"` + n + `","kind":"picture","look":"land ` + n + `"}`
	}
	list += "]"
	o.next(toolsSay("Nine.\n\n```chimera-assets\n"+list+"\n```"), toolsSay(paintedPage))
	sess, _ := send(chatReq{Message: "/parallax hills", Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil)})
	sess = afterReplies(t, a, sess.ID, 4)
	if by := sess.Messages[2].Content; len(sess.Messages[1].Files) != 7 || !strings.Contains(sess.Messages[1].Note, "Left out g and h: more than a message may have made here (7 pictures).") ||
		!strings.Contains(by, "{ src: 'assets/f.png', depth: 1,") || !strings.Contains(by, `"h" wasn't made: more than a message may have made here`) {
		t.Errorf("in a block: %d files, %q, and it's told\n%s", len(sess.Messages[1].Files), sess.Messages[1].Note, by)
	}
	ts := &toolSet{app: a, engine: "Fake Flash", folder: chatFolderWith(t, nil), set: toolSetVersion, assets: a.gens.newEngineAssets(nil, "", chatReq{})}
	ts.assets.painting.called = true
	plan, _, _ := ts.makeAssets(toolArgs{Assets: json.RawMessage(list)})
	how, _, _ := ts.assetStatus(context.Background(), toolArgs{WaitSeconds: 60})
	if !strings.Contains(plan, "Left out g and h: more than a message may have made here (7 pictures).") || !strings.Contains(how, "7 of 7 assets ready") || !strings.Contains(how, "{ src: 'assets/f.png', depth: 1,") {
		t.Errorf("with make_assets: %s\n%s", plan, how)
	}
}

// A painting whose sky couldn't be painted is still a whole one: its page is written from what there is, and not changed, since
// there's none yet.
func TestAPaintingWithoutItsSky(t *testing.T) {
	o := newToolsOllama(t)
	const w, h = 480, 270
	a, send := reachApp(t, o, func(_ context.Context, look string) ([]byte, error) {
		if strings.Contains(look, "a night sky") {
			return nil, errors.New("it broke")
		}
		return layerFor(t, look, w, h, litOn(w, h, 187, 118, 195), color.NRGBA{90, 40, 40, 255}), nil
	})
	a.skills.installBuiltins()
	o.next(toolsSay("These four.\n\n```chimera-assets\n"+layersAsk+"\n```"), toolsSay(paintedPage))
	sess, _ := send(chatReq{Message: "/parallax a harbor at night", Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil)})
	by := afterReplies(t, a, sess.ID, 4).Messages[2].Content
	if !strings.Contains(by, `"sky" couldn't be made`) || !strings.Contains(by, "{ src: 'assets/hills.png', depth: 0.2, top: 0.5") || !strings.Contains(by, "Now write the whole page, as one complete HTML file") || strings.Contains(by, "In the page's own list") {
		t.Errorf("it's told\n%s", by)
	}
}

// A thing that comes with surroundings of its own twice, and can't be cut out of them, is left out. The reply says so in a line, and
// the page is written without it.
func TestAThingThatsLeftOut(t *testing.T) {
	o := newToolsOllama(t)
	const w, h = 480, 270
	var mu sync.Mutex
	var boats []string
	a, send := reachApp(t, o, func(_ context.Context, look string) ([]byte, error) {
		if !strings.Contains(look, "a fishing boat") {
			return layerFor(t, look, w, h, litOn(w, h, 187, 118, 195), color.NRGBA{90, 40, 40, 255}), nil
		}
		mu.Lock()
		defer mu.Unlock()
		boats = append(boats, look)
		return painted(w, h, func(x, y int) color.NRGBA { // a foggy sea, and nothing in it that anybody could find
			v := to8(170 - 110*float64(y)/h)
			return color.NRGBA{v, v, v + 20, 255}
		}), nil
	})
	a.skills.installBuiltins()
	folder := chatFolderWith(t, nil)
	o.next(toolsSay("These four.\n\n```chimera-assets\n"+layersAsk+"\n```"), toolsSay(paintedPage))
	sess, _ := send(chatReq{Message: "/parallax a harbor at night", Model: "eyes:12b", Here: true, Folder: folder})
	sess = afterReplies(t, a, sess.ID, 4)
	const why = `"boat" couldn't be made: it was painted with surroundings of its own, and couldn't be cut out of them`
	if by := sess.Messages[2].Content; !strings.Contains(by, "\n- "+why) || strings.Contains(by, "boat.png") || !strings.Contains(by, "hills.png") || !strings.Contains(by, "Now write the whole page") {
		t.Errorf("it's told\n%s", by)
	}
	if note := sess.Messages[1].Note; !strings.Contains(note, "Chimera made sky, hills and quay") || !strings.Contains(note, why+".") {
		t.Errorf("the person reads %q", note)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(boats) != 2 || !strings.Contains(boats[0], "On it, by itself, whole") || !strings.Contains(boats[1], "one single thing, cut out") || slices.Contains(inAssets(folder), "boat.png") {
		t.Errorf("the boat was asked for as %q, and there's %v", boats, inAssets(folder))
	}
}

// Within one reply a layer that's painted again stands in the list once, as deep as it stood, and a painting that comes after
// another has the list to itself.
func TestLayersPaintedAgainInTheSameReply(t *testing.T) {
	const w, h = 480, 270
	n := 0
	var mu sync.Mutex
	a, _ := reachApp(t, newToolsOllama(t), func(_ context.Context, look string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		n++ // no two of them alike
		return layerFor(t, look, w, h, litOn(w, h, 187, 118, 195), color.NRGBA{90, uint8(20 + n), 40, 255}), nil
	})
	a.skills.installBuiltins()
	ts := &toolSet{app: a, engine: "Fake Flash", folder: chatFolderWith(t, nil), set: toolSetVersion, assets: a.gens.newEngineAssets(nil, "", chatReq{})}
	ts.assets.painting.called = true
	list := func(ask string) string {
		t.Helper()
		if said, _, bad := ts.makeAssets(toolArgs{Assets: json.RawMessage(ask)}); bad {
			t.Fatal(said)
		}
		how, _, _ := ts.assetStatus(context.Background(), toolArgs{WaitSeconds: 60})
		if !strings.Contains(how, "This is their list for the page") {
			t.Errorf("after %s it's told\n%s", ask, how)
		}
		var out []string
		for _, l := range strings.Split(how, "\n") {
			if _, of, ok := strings.Cut(l, "{ src: 'assets/"); ok {
				name, deep, _ := strings.Cut(of, "', depth: ")
				deep, _, _ = strings.Cut(deep, " ")
				out = append(out, name+" "+strings.TrimSuffix(deep, ","))
			}
		}
		return strings.Join(out, " ")
	}
	if got := list(layersAsk); got != "sky.jpg 0 hills.png 0.2 boat.png 0.6 quay.png 1" {
		t.Errorf("its painting: %s", got)
	}
	if got := list(`[{"name":"boat","kind":"picture","look":"a boat with a sail"},{"name":"gulls","kind":"object","look":"three gulls"}]`); got != "sky.jpg 0 hills.png 0.2 boat.png 0.6 gulls.png 0.6 quay.png 1" {
		t.Errorf("the boat again, and gulls: %s", got)
	}
	ts.assets.redone = 99 // what's painted over in its place is counted, and then goes beside it
	if got := list(`[{"name":"quay","kind":"picture","look":"a quay with nets"}]`); got != "sky.jpg 0 hills.png 0.2 boat.png 0.6 gulls.png 0.6 quay-2.png 1" {
		t.Errorf("the quay again, beside the old one: %s", got)
	}
	if got := list(`[{"name":"dawn","kind":"sky","look":"dawn"},{"name":"woods","kind":"picture","look":"woods"},{"name":"fence","kind":"picture","look":"a fence"}]`); got != "dawn.jpg 0 woods.png 0.2 fence.png 1" {
		t.Errorf("another painting: %s", got)
	}
}

// What a model is told of a painting's layers: those its folder has already, what couldn't be made, and that it's a whole
// painting even where its sky is what failed.
func TestWhatAPaintersModelIsTold(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := reachApp(t, o, nil)
	a.skills.installBuiltins()
	folder := chatFolderWith(t, map[string]string{"assets/sky.jpg": "x", "assets/boat.png": "x"})
	for _, tools := range []bool{false, true} {
		if said := a.layersWords("", pluginScope{}, folder, tools, false); !strings.Contains(said, "This chat's folder already has assets/boat.png and assets/sky.jpg. For a change to the page, use those by their paths. To have a layer painted again ask for that one alone, by the name it has.") {
			t.Errorf("tools %v: %s", tools, said)
		}
	}
	if said := a.layersWords("off", pluginScope{}, folder, false, false); !strings.Contains(said, "nothing can be painted now. This chat's folder has assets/boat.png and assets/sky.jpg: use those by their paths") {
		t.Errorf("with nothing to be made: %s", said)
	}
	hills := assetMade{assetAsk: assetAsk{Name: "hills", Kind: kindPicture, Layer: layerBand, Depth: .2, Size: .5}, Path: "assets/hills.png", Warning: "It fades out."}
	if said := layersSheet([]assetMade{hills}, []string{`"sky" couldn't be made: it broke`}, true); !strings.Contains(said, "\n- `assets/hills.png`: It fades out.\n- \"sky\" couldn't be made: it broke") || !strings.Contains(said, "Now write the whole page, as one complete HTML file") || strings.Contains(said, "In the page's own list") {
		t.Errorf("a painting without its sky: %s", said)
	}
	// Called again in a chat that has its painting, it goes on also when no picture tool is there any more.
	a, _ = toolsApp(t, o)
	a.skills.installBuiltins()
	called := calledIn("/parallax slower", a.skills.List())
	if why := a.noLayersWhy(&Session{}, chatReq{}, called); !strings.HasPrefix(why, "/parallax needs a picture tool") {
		t.Errorf("in a new chat: %q", why)
	}
	if why := a.noLayersWhy(&Session{Messages: []SessionMessage{{Role: "user", Skills: []string{"parallax"}}, {Role: "assistant"}}}, chatReq{}, called); why != "" {
		t.Errorf("in a chat that has its painting: %q", why)
	}
}

// A chat is about its painting until a skill for something else is called, or a 3D thing is made. After another page the names of
// its layers are that page's.
func TestWhetherAChatIsAboutItsPainting(t *testing.T) {
	a, _ := toolsApp(t, newToolsOllama(t))
	a.skills.installBuiltins()
	with := func(skills ...string) SessionMessage { return SessionMessage{Role: "user", Skills: skills} }
	made := func(f SessionFile) SessionMessage { return SessionMessage{Role: "assistant", Files: []SessionFile{f}} }
	layer, model := made(SessionFile{Name: "boat.png", Layer: &keptLayer{Is: layerThing}}), made(SessionFile{Name: "crate.glb", Path: "assets/crate.glb"})
	for what, c := range map[string]struct {
		before      []SessionMessage
		own         []string
		about, name bool // whether the chat is about its painting, and whether a boat is its boat
	}{
		"called for, with nothing made yet": {[]SessionMessage{with("parallax"), {Role: "assistant"}}, nil, true, false},
		"called for with a style":           {[]SessionMessage{with("signal", "parallax"), layer}, nil, true, true},
		"by a model that read the skill":    {[]SessionMessage{with(), layer, with(), {Role: "assistant"}}, nil, true, true},
		"and with a look over it now":       {[]SessionMessage{with("parallax"), layer}, []string{"fx"}, true, true},
		"and a scene now":                   {[]SessionMessage{with("parallax"), layer}, []string{"atmosphere"}, false, true},
		"and then a scene":                  {[]SessionMessage{with("parallax"), layer, with("atmosphere"), {Role: "assistant"}}, nil, false, true},
		"and then a model":                  {[]SessionMessage{with("parallax"), layer, with(), model}, nil, false, true},
		"and a page now":                    {[]SessionMessage{with("parallax"), layer}, []string{"landing-page"}, false, false},
		"and then a page":                   {[]SessionMessage{with("parallax"), layer, with("landing-page"), {Role: "assistant"}}, nil, false, false},
		"and then it once more":             {[]SessionMessage{with("landing-page"), model, with("parallax"), layer}, nil, true, true},
		"never":                             {[]SessionMessage{with(), {Role: "assistant"}}, nil, false, false},
	} {
		p := a.paintingIn(c.before, c.own, "")
		if name := p.same("boat") != ""; p.goesOn != c.about || name != c.name || p.called {
			t.Errorf("%s: about its painting %v, a boat is its boat %v", what, p.goesOn, name)
		}
	}
	shelf := assetAsk{Name: "crate", Kind: kindObject, Shelf: "crate-aa47d7", Size: 1}
	if (painting{goesOn: true, had: map[string]keptLayer{"sky": {Is: layerBack}}}).layersIn([]assetAsk{shelf})[0] {
		t.Error("a crate from the shelf is a layer")
	}
	if got, _ := forLayers([]assetAsk{{Name: "sky", Kind: kindSky, Look: "x"}, shelf}, nil, ""); got[1].Look != "crate" || got[1].Shelf != "" {
		t.Errorf("one from the shelf in a painting: %+v", got[1])
	}
}
