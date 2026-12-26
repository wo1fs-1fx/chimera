package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestArmsAsked(t *testing.T) {
	for look, want := range map[string]int{
		"a knight in black plate armour":                    0,
		"a soldier with his arms crossed":                   0,
		"a heavily armed mercenary":                         0,
		"a goddess with six arms":                           6,
		"a four-armed demon":                                4,
		"a robot with 4 arms and a jetpack":                 4,
		"an alien with four long spindly arms":              4,
		"an insect warrior with an extra pair of arms":      4,
		"a titan with a second pair of arms":                4,
		"a multi-armed sea monster":                         3,
		"a mage with two arms raised":                       2,
		"a one-armed pirate":                                1,
		"two swords on its back, arms at its sides":         0,
		"a diver in a bulky brass helmet and armour plates": 0,
	} {
		if got := armsAsked(look); got != want {
			t.Errorf("%q: %d arms, want %d", look, got, want)
		}
	}
}

func TestKeepAliveOK(t *testing.T) {
	for in, want := range map[string]string{"0s": "0s", "0": "0s", "5m": "5m0s", "90s": "1m30s", "2h": "", "-1s": "", "soon": "", "": ""} {
		if got := keepAliveOK(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// The computers that may count a drawing's arms: a lending one with a qwen3.8 that sees and
// passes pictures on; never a cloud model, never this computer; a qwen3.8 of Ollama's own
// naming first, then one with nothing to do.
func TestWhichComputerChecksADrawing(t *testing.T) {
	vision := func(name string) ModelInfo { return ModelInfo{Name: name, Caps: []string{"completion", "vision"}} }
	dev := func(id, owner string, busy int, ms ...ModelInfo) DeviceView {
		return DeviceView{ID: id, Name: strings.ToUpper(id), Owner: owner, Online: true, Lending: true, OllamaOK: true, Busy: busy,
			Can: []string{"think", "no_shift", "images"}, Models: ms}
	}
	old := dev("fx5", "Sam", 0, vision("qwen3.8:27b"))
	old.Can = []string{"think", "no_shift"} // an older build: it would drop the picture
	devs := []DeviceView{
		dev("me", "Sam", 0, vision("qwen3.8:27b")),
		dev("fx1", "Sam", 0, vision("gemini-3-flash-preview:latest"), vision("qwen3.5:2b")), // a cloud model, and no qwen3.8
		dev("fx2", "Sam", 1, vision("gemma4:e4b"), vision("qwen3.8:27b")),
		dev("fx4", "Sam", 0, vision("hf.co/unsloth/Qwen3.8-27B-GGUF:UD-IQ3_XXS"), ModelInfo{Name: "qwen3.8:27b-text", Caps: []string{"completion"}}),
		dev("fx6", "Ana", 0, vision("qwen3.8:27b")),
		old,
		dev("fx7", "Sam", 0, ModelInfo{Name: "qwen3.8-flash-next", Engine: true, Caps: []string{"vision"}}),
	}
	got := characterCheckersIn(devs, "me", "Sam", false, characterChecker{})
	want := []characterChecker{{Device: "fx6", Name: "FX6", Model: "qwen3.8:27b"}, {Device: "fx2", Name: "FX2", Model: "qwen3.8:27b"}, {Device: "fx4", Name: "FX4", Model: "hf.co/unsloth/Qwen3.8-27B-GGUF:UD-IQ3_XXS"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	if got := characterCheckersIn(devs, "me", "Sam", true, characterChecker{}); len(got) != 2 || got[0].Device != "fx2" {
		t.Fatalf("only my devices: %v", got)
	}

	// The model that asked for what's being made looks too while it's in memory, though it's a big one outside Ollama
	// that's lent by its name only; no other such one does, and nothing is started for a look.
	big := func(name string, loaded bool, caps ...string) ModelInfo {
		return ModelInfo{Name: name, Engine: true, ByNameOnly: true, Loaded: loaded, Caps: append(caps, "vision")}
	}
	plain := func(name string, loaded bool) ModelInfo {
		return ModelInfo{Name: name, Loaded: loaded, Caps: []string{"vision"}}
	}
	home := []DeviceView{
		dev("fx0", "Sam", 1, plain("qwen4-uncensored:q4", true)),
		dev("fx2", "Sam", 0, big("qwen4-35b-a3b-q4", true)),
		dev("fx3", "Sam", 0, plain("qwen4:q4", false), plain("qwen4:q8", true)),
		dev("fx4", "Sam", 0, big("qwen4-35b-a3b-q4", true)),
		dev("fx5", "Sam", 0, plain("qwen4:q4", false)),
	}
	names := func(writer characterChecker) (out []string) {
		for _, c := range characterCheckersIn(home, "me", "Sam", false, writer) {
			out = append(out, fmt.Sprintf("%s %s %v", c.Name, c.Model, c.engine))
		}
		return out
	}
	others := []string{"FX3 qwen4:q8 false", "FX5 qwen4:q4 false", "FX0 qwen4-uncensored:q4 false"}
	if got := names(characterChecker{}); !slices.Equal(got, others) {
		t.Errorf("nobody's writer: %v", got)
	}
	writer := characterChecker{Device: "fx2", Model: "qwen4-35b-a3b-q4"}
	if got := names(writer); !slices.Equal(got, append([]string{"FX2 qwen4-35b-a3b-q4 true"}, others...)) {
		t.Errorf("with FX2's writer: %v", got)
	}
	home[1].Models[0].Loaded = false
	if got := names(writer); !slices.Equal(got, others) {
		t.Errorf("with a writer that has gone from memory: %v", got)
	}
}

// drawingPNG is a stand-in drawing whose top left pixel says which drawing it is.
func drawingPNG(t *testing.T, n int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := range img.Pix {
		img.Pix[i] = 230
	}
	img.SetNRGBA(0, 0, color.NRGBA{uint8(n), 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func drawingNumber(pic []byte) int {
	img, err := png.Decode(bytes.NewReader(pic))
	if err != nil {
		return -1
	}
	r, _, _, _ := img.At(0, 0).RGBA()
	return int(r >> 8)
}

// armsRun is an asset run of characters only, on stand-in Heads: each drawing is numbered,
// and arms says how many arms the check counts on drawing n.
type armsRun struct {
	mu      sync.Mutex
	draws   []string // the computer of each drawing
	rigged  []int    // the drawing each rig was given
	checked []int
}

func (ar *armsRun) run(t *testing.T) assetHeadRunner {
	return func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
		var in struct {
			Request string `json:"request"`
			Image   struct {
				Data string `json:"data_base64"`
			} `json:"image"`
		}
		json.Unmarshal(input, &in)
		ar.mu.Lock()
		defer ar.mu.Unlock()
		switch head {
		case "rig":
			pic, _ := decodeBase64(in.Image.Data)
			ar.rigged = append(ar.rigged, drawingNumber(pic))
			glb, _, err := cardGLB("x", mustCut(t), 2)
			if err != nil {
				return nil, "", err
			}
			return []StepFile{{Name: "x_rigged.glb", Data: glb}}, "Rigged. Warning: its feet were guessed.", nil
		case "draw":
			if !strings.Contains(in.Request, poseWords) {
				return nil, "", fmt.Errorf("not the pose words: %q", in.Request)
			}
			ar.draws = append(ar.draws, m.Device)
			return []StepFile{{Name: "d.png", Data: drawingPNG(t, len(ar.draws))}}, "", nil
		}
		return nil, "", fmt.Errorf("no Head %q", head)
	}
}

func (ar *armsRun) check(arms func(n int) (int, bool)) func(context.Context, []byte) (characterCount, bool) {
	return func(ctx context.Context, drawing []byte) (characterCount, bool) {
		n := drawingNumber(drawing)
		ar.mu.Lock()
		ar.checked = append(ar.checked, n)
		ar.mu.Unlock()
		a, ok := arms(n)
		return characterCount{Arms: a, Hands: a, By: "a stand-in"}, ok
	}
}

func decodeBase64(s string) ([]byte, error) {
	var out []byte
	err := json.Unmarshal([]byte(`"`+s+`"`), &out)
	return out, err
}

// A character drawn with extra arms is drawn again, by another computer when one can draw, and
// the drawing that passes is the one rigged; one still wrong after its redraws is rigged with a
// note the model reads; a look that asks for more arms isn't checked; a drawing nobody could
// check says so.
func TestACharactersDrawingIsCheckedForExtraArms(t *testing.T) {
	makers := func() []assetMaker {
		return []assetMaker{{Name: "Studio", Draw: "draw", Rig: "rig"}, {Device: "fx4", Name: "FX4", Draw: "draw"}}
	}
	make1 := func(ar *armsRun, look string, arms func(int) (int, bool), spare bool) *assetJob {
		t.Helper()
		run := &assetRun{run: ar.run(t), makers: makers(), pose: drawingPNG(t, 0), check: ar.check(arms)}
		if spare {
			run.spare = func() bool { return true }
		}
		jobs := run.Make(context.Background(), []assetAsk{{Name: "diver", Kind: kindCharacter, Look: look, Size: 1.8}})
		if j := jobs[0]; j.err != nil || !j.done || j.made.Facts.Character == nil {
			t.Fatalf("%s: %v (done %v)", look, j.err, j.done)
		}
		return jobs[0]
	}

	ar := &armsRun{}
	j := make1(ar, "a deep-sea diver in a bulky brass helmet", func(n int) (int, bool) { return map[int]int{1: 4}[n] + 2*b2i(n != 1), true }, false)
	if len(ar.draws) != 2 || ar.draws[0] == ar.draws[1] || !slices.Equal(ar.checked, []int{1, 2}) || !slices.Equal(ar.rigged, []int{2}) {
		t.Fatalf("drawn on %q, checked %v, rigged %v", ar.draws, ar.checked, ar.rigged)
	}
	if drawingNumber(j.made.Picture) != 2 || j.made.Warning != "its feet were guessed." {
		t.Fatalf("kept drawing %d, warning %q", drawingNumber(j.made.Picture), j.made.Warning)
	}

	ar = &armsRun{} // while an engine writes here, the Studio leaves drawing to FX4 but still checks
	make1(ar, "an astronaut in a bulky white spacesuit", func(n int) (int, bool) { return 4 - 2*b2i(n == 3), true }, true)
	if !slices.Equal(ar.draws, []string{"fx4", "fx4", "fx4"}) || !slices.Equal(ar.rigged, []int{3}) {
		t.Fatalf("spare: drawn on %q, rigged %v", ar.draws, ar.rigged)
	}

	ar = &armsRun{}
	j = make1(ar, "a firefighter in a heavy turnout coat", func(int) (int, bool) { return 4, true }, false)
	if len(ar.draws) != 1+characterRedraws || !slices.Equal(ar.rigged, []int{1 + characterRedraws}) {
		t.Fatalf("always four arms: drawn %d times, rigged %v", len(ar.draws), ar.rigged)
	}
	if want := "its feet were guessed. It was drawn 3 times and each drawing had extra arms or hands (the last, 4 arms and 4 hands), so the model may have them too."; j.made.Warning != want {
		t.Fatalf("warning %q", j.made.Warning)
	}
	sheet := characterSheet(asCharacters([]assetMade{j.made}), nil)
	if !strings.Contains(sheet, " Note: its feet were guessed. It was drawn 3 times") || strings.Contains(sheet, "rigging tool warned") {
		t.Fatal(sheet)
	}

	ar = &armsRun{}
	make1(ar, "a four-armed demon of the deep", func(int) (int, bool) { return 4, true }, false)
	if len(ar.draws) != 1 || len(ar.checked) != 0 {
		t.Fatalf("four arms asked for: drawn %d times, checked %v", len(ar.draws), ar.checked)
	}

	ar = &armsRun{}
	j = make1(ar, "a beekeeper in a baggy suit", func(int) (int, bool) { return 0, false }, false)
	if len(ar.draws) != 1 || !strings.Contains(j.made.Warning, "wasn't checked for extra arms") {
		t.Fatalf("nobody could look: drawn %d times, warning %q", len(ar.draws), j.made.Warning)
	}

	ar = &armsRun{} // no check at all (no vision model anywhere): as before
	run := &assetRun{run: ar.run(t), makers: makers(), pose: drawingPNG(t, 0)}
	jobs := run.Make(context.Background(), []assetAsk{{Name: "diver", Kind: kindCharacter, Look: "a diver"}})
	if jobs[0].err != nil || len(ar.draws) != 1 || jobs[0].made.Warning != "its feet were guessed." {
		t.Fatalf("unchecked: %v, drawn %d, warning %q", jobs[0].err, len(ar.draws), jobs[0].made.Warning)
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// armsOllama stands in for another computer's Ollama with a qwen3.8 that sees: it counts the
// arms it's told to and keeps each request.
type armsOllama struct {
	srv    *httptest.Server
	mu     sync.Mutex
	loaded bool
	arms   int
	says   string // its answer, when that's not a count
	asked  []map[string]any
}

func newArmsOllama(t *testing.T) *armsOllama {
	o := &armsOllama{arms: 4}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.19"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"qwen3.8:27b","model":"qwen3.8:27b","size":17000000000,"digest":"v","details":{"parameter_size":"27.8B"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion","vision","thinking"],"model_info":{"general.architecture":"x","x.context_length":40960}}`))
		case "/api/ps":
			o.mu.Lock()
			defer o.mu.Unlock()
			if o.loaded {
				w.Write([]byte(`{"models":[{"name":"qwen3.8:27b","model":"qwen3.8:27b"}]}`))
				return
			}
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			o.mu.Lock()
			o.asked = append(o.asked, req)
			says := firstOf(o.says, fmt.Sprintf(`{"arms": %d, "hands": %d}`, o.arms, o.arms))
			o.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": says},
				"done": true, "eval_count": 9, "eval_duration": 1e8, "prompt_eval_count": 400})
			w.Write(append(b, '\n'))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

// Beside a running engine this computer has no room for its vision model, and characters
// are asked for most in engine chats, so a drawing is counted on another computer's qwen3.8
// through the hub: the picture, the question and the answer's form go with it, thinking off,
// and that computer lets the model go straight after, unless it had it loaded already.
func TestACharactersDrawingIsCheckedOnAnotherComputer(t *testing.T) {
	o := newArmsOllama(t)
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	me, _ := pictureApp(t, "http://127.0.0.1:1") // no Ollama of its own: nothing to look with here
	me.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner, c.DeviceID = hubSrv.URL, "tok-a", "Studio", "Sam", "a"
	})
	lend := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	lend.sysMu.Lock()
	lend.sys = detectSysInfo()
	lend.sysMu.Unlock()
	lend.ollama.check()
	lend.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX2", "Sam" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX2", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go lend.node.membershipLoop()
	t.Cleanup(func() { lend.quitOnce.Do(func() { close(lend.quit) }) })
	if err := lend.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer lend.node.Disconnect("now")
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		hub.mu.Lock()
		d := hub.st.Devices["w"]
		ok := d.lending && len(d.models) > 0 && contains(d.can, "images")
		hub.mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the lending app never said it takes pictures")
		}
	}
	me.node.heartbeat()
	if !me.canCheckCharacters(pluginScope{}) || me.canCheckCharacters(pluginScope{Offline: true}) {
		t.Fatal("who can check: the network's qwen3.8, and nobody Offline")
	}

	ctx := context.Background()
	drawing := drawingPNG(t, 7)
	c, ok := me.checkCharacter(ctx, pluginScope{}, drawing)
	if !ok || c.Arms != 4 || c.Hands != 4 || c.By != "qwen3.8:27b on FX2" || !c.extra() {
		t.Fatalf("counted %+v %v", c, ok)
	}
	o.mu.Lock()
	req := o.asked[len(o.asked)-1]
	o.mu.Unlock()
	_, images := sentImages(t, req)
	format, _ := json.Marshal(req["format"])
	if req["model"] != "qwen3.8:27b" || req["think"] != false || req["keep_alive"] != "0s" || len(images) != 2 || len(images[1]) != 1 ||
		!strings.Contains(string(format), `"arms"`) {
		t.Fatalf("FX2's Ollama got model %v think %v keep_alive %v format %s and %d pictures", req["model"], req["think"], req["keep_alive"], format, len(images[1]))
	}
	if contents, _ := sentImages(t, req); contents[1] != characterCheckQuestion {
		t.Fatalf("asked %q", contents[1])
	}

	o.mu.Lock()
	o.loaded, o.arms = true, 2 // loaded already there: it keeps it, as it would have
	o.mu.Unlock()
	if c, ok := me.checkCharacter(ctx, pluginScope{}, drawing); !ok || c.extra() {
		t.Fatalf("second check %+v %v", c, ok)
	}
	o.mu.Lock()
	req = o.asked[len(o.asked)-1]
	o.mu.Unlock()
	if req["keep_alive"] != "15m" {
		t.Fatalf("a model loaded before the step got keep_alive %v", req["keep_alive"])
	}
	if _, ok := me.checkCharacter(ctx, pluginScope{Offline: true}, drawing); ok {
		t.Fatal("Offline, a drawing was checked on another computer")
	}

	// Which way a vehicle points in its picture, and where a weapon is held, is seen there too.
	o.mu.Lock()
	o.loaded, o.says = false, `{"points": "left", "side_on": false}`
	o.mu.Unlock()
	if seen, ok := me.lookAtAsset(ctx, pluginScope{}, kindVehicle, drawing); !ok || seen.Facing != "left" || seen.SideOn || seen.Grip != nil {
		t.Fatalf("a vehicle: %+v %v", seen, ok)
	}
	o.mu.Lock()
	req = o.asked[len(o.asked)-1]
	o.says = `{"points": "up", "grip_x": 0.5, "grip_y": 0.9}`
	o.mu.Unlock()
	if contents, images := sentImages(t, req); !strings.HasPrefix(contents[1], "This is a vehicle, cut out onto grey.") || len(images[1]) != 1 || req["keep_alive"] != "1m0s" {
		t.Fatalf("FX2 was asked %q with keep_alive %v", contents, req["keep_alive"])
	}
	if seen, ok := me.lookAtAsset(ctx, pluginScope{}, kindWeapon, drawing); !ok || seen.Facing != "up" || seen.Grip == nil || *seen.Grip != [2]float64{0.5, 0.9} {
		t.Fatalf("a weapon: %+v %v", seen, ok)
	}
	if _, ok := me.lookAtAsset(ctx, pluginScope{Offline: true}, kindVehicle, drawing); ok {
		t.Fatal("Offline, a vehicle was looked at on another computer")
	}

	// A picture from the web is looked at there too when nothing here can: a cover, and a logo that isn't one.
	f := &picFinder{a: me, ctx: ctx}
	look := func(says string) (bool, bool, int) {
		o.mu.Lock()
		o.loaded, o.says = false, says
		before := len(o.asked)
		o.mu.Unlock()
		yes, ok := f.looks(drawing, "Harbor Patrol (N-Gage game)", "a game of 2004")
		o.mu.Lock()
		defer o.mu.Unlock()
		return yes, ok, len(o.asked) - before
	}
	if yes, ok, n := look(`{"shows": true}`); !yes || !ok || n != 1 {
		t.Fatalf("a cover: %v %v, asked %d times", yes, ok, n)
	}
	o.mu.Lock()
	req = o.asked[len(o.asked)-1]
	o.mu.Unlock()
	contents, images := sentImages(t, req)
	if format, _ := json.Marshal(req["format"]); !strings.Contains(string(format), `"shows"`) || req["keep_alive"] != "1m0s" || req["think"] != false || len(images[1]) != 1 ||
		!strings.Contains(contents[1], "Harbor Patrol (N-Gage game)") || !strings.Contains(contents[1], "a game of 2004") {
		t.Fatalf("FX2 was asked %q with keep_alive %v, format %s", contents, req["keep_alive"], format)
	}
	if yes, ok, n := look(`{"shows": false}`); yes || !ok || n != 1 {
		t.Fatalf("a logo: %v %v, asked %d times", yes, ok, n)
	}
	if _, ok, n := look("I like it."); ok || n != 1 {
		t.Fatalf("no answer: %v, asked %d times", ok, n)
	}
	if _, ok, n := look(`{"shows": true}`); ok || n != 0 { // it isn't asked again for this reply
		t.Fatalf("after that: %v, asked %d times", ok, n)
	}
	if f = (&picFinder{a: me, ctx: ctx, private: true}); !func() bool { _, ok, _ := look(`{"shows": true}`); return ok }() {
		t.Fatal("FX2 is the person's own")
	}
}

// Which computer says whether a picture from the web shows a thing: one with room for a step now, the ones with nothing
// else to do first, by a model of its own that sees, never the biggest when a smaller one will do.
func TestWhichComputerLooksAtAPictureFromTheWeb(t *testing.T) {
	m := func(name string, params float64, caps ...string) ModelInfo {
		return ModelInfo{Name: name, ParamsB: params, Caps: append([]string{"completion"}, caps...)}
	}
	dev := func(id, owner string, edit func(*DeviceView), ms ...ModelInfo) DeviceView {
		d := DeviceView{ID: id, Name: strings.ToUpper(id), Owner: owner, Online: true, Lending: true, OllamaOK: true, Slots: 1, Can: []string{"images"}, Models: ms}
		if edit != nil {
			edit(&d)
		}
		return d
	}
	sees := m("sees:9b", 9.7, "vision")
	lent, engine := sees, sees
	lent.ByNameOnly, engine.Engine = true, true
	devs := []DeviceView{
		dev("me", "Sam", nil, sees),
		dev("used", "Sam", func(d *DeviceView) { d.Elsewhere = 60 }, sees),
		dev("free", "Sam", nil, m("sees:2b", 2.1, "vision"), m("sees:26b", 25.2, "vision"), sees, m("blind:7b", 7)),
		dev("ana", "Ana", nil, m("sees:2b", 2.1, "vision"), m("sees:4b", 4.3, "vision")),
		dev("eyes", "Sam", nil, sees, m("qwen3.8:27b", 27.8, "vision")),
		dev("busy", "Sam", func(d *DeviceView) { d.Busy = 1 }, sees),
		dev("two", "Sam", func(d *DeviceView) { d.Busy, d.Slots = 1, 2 }, sees),
		dev("cloud", "Sam", nil, m("cloud-flash:latest", 0, "vision")),
		dev("named", "Sam", nil, lent),
		dev("ssd", "Sam", nil, engine),
		dev("old", "Sam", func(d *DeviceView) { d.Can = nil }, sees),
		dev("off", "Sam", func(d *DeviceView) { d.Lending = false }, sees),
	}
	names := func(private bool) string {
		var out []string
		for _, c := range pictureCheckersIn(devs, "me", "Sam", private) {
			out = append(out, c.Device+" "+c.Model)
		}
		return strings.Join(out, ", ")
	}
	if got := names(false); got != "free sees:9b, ana sees:4b, eyes qwen3.8:27b, two sees:9b, used sees:9b" {
		t.Errorf("asked in turn: %s", got)
	}
	if got := names(true); strings.Contains(got, "ana") {
		t.Errorf("only the person's own: %s", got)
	}
}
