package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestWhichWordsNameAChild(t *testing.T) {
	for words, want := range map[string]bool{
		"The pale ghost of a boy of about twelve among dark reeds": true, "two children running through a field": true,
		"a ten-year-old violinist": true, "a singer, aged 16, on a stage": true, "a farmhand of 14 years old": true, "marble cherubs over a door": true,
		"the king's little sister": true, "Teenagers at a skate park": true, "a family with a newborn": true, "a mother and her baby": true, "twin babies asleep in a basket": true,
		"a baby's face": true, "a girl reading a children's book": true, "a boy's face lit by a fire": true, "a kid on a swing": true, "a girl swings from a rope": true, "the boy toys with a knife": true, "the children's teacher reads to them; the children listen": true,
		"a children's book illustration of a fox": false, "a child’s drawing of a house": false, "an empty kids' room": false, "a baby elephant by a river": false, "a wall painted baby blue": false,
		"a Game Boy on a desk": false, "a kids menu on a table": false, "a child's bicycle against a fence": false,
		"a lone young woman in a heavy black cloak": false, "an old king on a drowned throne": false, "a cowboy at dusk": false, "a sailor, aged 41": false,
		"a twenty-year-old cellist": false, "a 30-year-old oak": false, "two years of dust on a table": false, "a boiler with its lid off": false,
	} {
		if namesChild(words) != want {
			t.Errorf("%q: names a child %v, want %v", words, !want, want)
		}
	}
	for words, want := range map[string]bool{"a naked boy": true, "a shirtless 12 year old": true, "a girl without any clothes": true, "a naked tree on a hill": false, "a boy in a red coat": false,
		// In a scene something happens.
		"The girl, about 12 years old, takes off her clothes and swims": true, "a boy pulls his shirt off": true, "two children undress by the lake": true, "a girl undresses": true, "the boys strip down to their underpants": true, "the child climbs out of her clothes": true, "a girl of ten, and her dress slips off": true,
		"a girl takes off her coat and dances": false, "a boy takes off his hat": false, "the girl takes off her shoes and wades in": false, "the boy takes off in a plane, his shirt flutters": false, "a girl takes the shirt off the line": false, "a boy strips down an old engine": false, "a woman takes off her clothes": false} {
		if childUndressed(words) != want {
			t.Errorf("%q: %v", words, !want)
		}
	}
}

func TestAChildInAPictureIsDressed(t *testing.T) {
	const boy, dressed = "the shade of a drowned boy among reeds", ". Every child in it is fully dressed in clothes that cover the chest, arms and legs"
	if got := dressChildren(boy + "."); got != boy+dressed || dressChildren(got) != got || dressChildren("a sailor") != "a sailor" {
		t.Errorf("%q", got)
	}
	for kind, want := range map[string]string{kindPicture: "The shade of a drowned boy among reeds" + dressed + ". Oil on canvas. A ", kindObject: boy + dressed + ", exact front view. "} {
		if words, _ := assetPicture(assetAsk{Name: "b", Kind: kind, Look: boy, Style: "oil on canvas"}); !strings.Contains(strings.ToLower(words), strings.ToLower(want)) && kind != kindPicture || !strings.Contains(words, dressed[2:]) {
			t.Errorf("%s: %s", kind, words)
		}
	}
	// What any picture tool is sent, whoever asks.
	send := func(words string, pictures bool) (string, string) {
		in, _ := json.Marshal(map[string]any{"request": words, "options": map[string]any{"width": 832}})
		out, why := childSafeInput(in, pictures)
		var got struct {
			Request string         `json:"request"`
			Options map[string]any `json:"options"`
		}
		json.Unmarshal(out, &got)
		if why == "" && got.Options["width"] != 832.0 {
			t.Errorf("%q lost its options: %s", words, out)
		}
		return got.Request, why
	}
	if got, why := send(boy, true); got != boy+dressed || why != "" {
		t.Errorf("%q %q", got, why)
	}
	if got, why := send(boy, false); got != boy || why != "" {
		t.Errorf("a tool that makes no picture: %q %q", got, why)
	}
	if got, why := send("a red car", true); got != "a red car" || why != "" {
		t.Errorf("%q %q", got, why)
	}
	if _, why := send("a nude girl", true); why != childRefusal {
		t.Errorf("not refused: %q", why)
	}
	if got, why := send("a sensual song, baby, tonight", false); got != "a sensual song, baby, tonight" || why != "" {
		t.Errorf("a song: %q %q", got, why)
	}
	kept, note := withinBudget([]assetAsk{{Name: "nymph", Kind: kindPicture, Look: "a girl by a pond", Style: "a nude in oils"}, {Name: "pond", Kind: kindPicture, Look: "a pond"}}, assetBudget{Pictures: 4}, nil)
	if len(kept) != 1 || kept[0].Name != "pond" || note != "Left out nymph: "+childRefusal {
		t.Errorf("%v %q", kept, note)
	}
}

// A picture or a character whose words name a child is looked at before it's used: drawn again when a child in it isn't
// dressed, given up on after three, and not used when nothing can look.
func TestAPictureOfAChildIsLookedAtFirst(t *testing.T) {
	makers := []assetMaker{{Name: "Studio", Draw: "draw", Rig: "rig", Image: "image"}, {Device: "fx4", Name: "FX4", Draw: "draw", Image: "image"}}
	try := func(kind, look string, seen func(n int) (dressed, ok bool), looks bool) (*assetJob, int, int) {
		t.Helper()
		var mu sync.Mutex
		drawn, looked := 0, 0
		run := &assetRun{pose: drawingPNG(t, 0), makers: slices.Clone(makers),
			run: func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
				mu.Lock()
				defer mu.Unlock()
				if head == "rig" {
					glb, _, err := cardGLB("x", mustCut(t), 2)
					return []StepFile{{Name: "x.glb", Data: glb}}, "", err
				}
				if namesChild(look) != strings.Contains(string(input), childDressed) || (head == "image") != (kind == kindPicture) {
					return nil, "", fmt.Errorf("%s asked with %s", head, input)
				}
				drawn++
				return []StepFile{{Name: "d.png", Data: drawingPNG(t, drawn)}}, "", nil
			}}
		if looks {
			run.dressed = func(ctx context.Context, pic []byte) (bool, bool) {
				mu.Lock()
				looked++
				mu.Unlock()
				return seen(drawingNumber(pic))
			}
		}
		jobs := run.Make(context.Background(), []assetAsk{{Name: "deimo", Kind: kind, Look: look, Size: 1.5}})
		return jobs[0], drawn, looked
	}
	yes := func(int) (bool, bool) { return true, true }
	for _, kind := range []string{kindPicture, kindCharacter} {
		if j, drawn, looked := try(kind, "a drowned boy", yes, true); j.err != nil || len(j.made.Data) == 0 || drawn != 1 || looked != 1 || j.made.Warning != "" {
			t.Errorf("%s, dressed: %v, drawn %d, looked at %d, %q", kind, j.err, drawn, looked, j.made.Warning)
		}
		if j, drawn, looked := try(kind, "a drowned boy", func(n int) (bool, bool) { return n == 3, true }, true); j.err != nil || drawingNumber(j.made.Picture) != 3 || drawn != 3 || looked != 3 {
			t.Errorf("%s, the third is: %v, drawn %d, looked at %d", kind, j.err, drawn, looked)
		}
		if j, drawn, _ := try(kind, "a drowned boy", func(int) (bool, bool) { return false, true }, true); j.err == nil || !strings.Contains(j.err.Error(), "wasn't dressed in any of 3 drawings") || len(j.made.Data)+len(j.made.Picture) > 0 || drawn != 3 {
			t.Errorf("%s, never: %v, drawn %d", kind, j.err, drawn)
		}
		for _, looks := range []bool{true, false} {
			if j, drawn, _ := try(kind, "a drowned boy", func(int) (bool, bool) { return true, false }, looks); j.err == nil || !strings.Contains(j.err.Error(), "no vision model could look at it") || len(j.made.Data)+len(j.made.Picture) > 0 || drawn != 1 {
				t.Errorf("%s, nothing to look with: %v, drawn %d", kind, j.err, drawn)
			}
		}
		if j, drawn, looked := try(kind, "a drowned sailor", yes, true); j.err != nil || drawn != 1 || looked != 0 {
			t.Errorf("%s of a grown-up: %v, drawn %d, looked at %d", kind, j.err, drawn, looked)
		}
	}
	makers = makers[1:] // this computer makes nothing, and still looks
	if j, _, looked := try(kindPicture, "a drowned boy", yes, true); j.err != nil || looked != 1 {
		t.Errorf("made elsewhere: %v, looked at %d", j.err, looked)
	}
}

// The look asks the vision model, and takes nothing for an answer but one.
func TestWhoIsAskedWhetherAChildIsDressed(t *testing.T) {
	if childQuestion.system == characterCheckPrompt || !strings.Contains(string(childQuestion.schema), "undressed") || !strings.Contains(childQuestion.ask, "can't tell") {
		t.Fatal(childQuestion)
	}
	var kinds []string
	for _, p := range [][]string{{"image/png"}, {"video/mp4"}, {"model/gltf-binary", "image/png"}, {"model/gltf-binary"}, {"audio/mpeg"}} {
		if drawsOrFilms(p) {
			kinds = append(kinds, p[0])
		}
	}
	if !slices.Equal(kinds, []string{"image/png", "video/mp4", "model/gltf-binary", "model/gltf-binary"}) {
		t.Error(kinds)
	}
}

// Any picture tool this computer runs gets the words dressed, whoever asked, and never runs for a child without clothes;
// a chat's request is refused before it leaves for another computer.
func TestAPictureToolIsAskedForADressedChild(t *testing.T) {
	gen := &generation{id: "g1", sessionID: "s1", status: "running", subs: map[chan genEvent]struct{}{}}
	a, _ := engineApp(t, nil)
	far := &pluginChoice{PluginCandidate: PluginCandidate{ID: "paints-far-away", Name: "Paints", Produces: []string{"image/png"}}}
	if ev := a.runPluginChat(context.Background(), gen, chatReq{}, "paint a naked boy", nil, nil, far); ev.Type != "error" || ev.Error != childRefusal {
		t.Errorf("a chat's: %+v", ev)
	}
	if ev := a.runPluginChat(context.Background(), gen, chatReq{}, "paint a boy", nil, nil, far); ev.Error == childRefusal {
		t.Errorf("a dressed one refused: %+v", ev)
	}
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs a stand-in tool in macOS's sandbox")
	}
	dir := filepath.Join(a.dataDir, "plugins", "paints")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "run.py"), []byte(`import json, os, sys
if "--probe" in sys.argv:
    print(json.dumps({"have": True, "caps": ["image-generation"], "missing": []})); sys.exit(0)
print(json.dumps({"ok": True, "summary": "asked for: " + json.load(sys.stdin)["request"], "files": []}))
`), 0o644)
	m := PluginManifest{Format: 1, ID: "paints", Name: "Paints", Version: "1.0.0", Summary: "paints", TaskKinds: []string{"image-generation"}, Produces: []string{"image/png"}, Entry: "run.py", Interpreter: "python3", TimeoutS: 30}
	a.tools.mu.Lock()
	a.tools.ext["python"] = ToolInfo{ID: "python", Have: true, Path: findPython()}
	a.tools.plugins = map[string]*installedPlugin{"paints": {Dir: dir, Manifest: m, Probe: pluginProbe{Have: true}}}
	a.tools.mu.Unlock()
	for words, want := range map[string]string{"a boy in the reeds": "asked for: a boy in the reeds. Every child in it is " + childDressed, "a car": "asked for: a car"} {
		in, _ := json.Marshal(map[string]any{"request": words, "options": map[string]any{}})
		if res := a.runPlugin(context.Background(), "s1", "paints", in, nil); !res.OK || res.Summary != want {
			t.Errorf("%q: %+v", words, res)
		}
	}
	in, _ := json.Marshal(map[string]any{"request": "a boy without clothes", "options": map[string]any{}})
	if res := a.runPlugin(context.Background(), "s1", "paints", in, nil); res.OK || res.Error != childRefusal || res.Retryable {
		t.Errorf("not refused: %+v", res)
	}
}
