package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// toyShot is a picture like Z-Image's toy robot: an orange figure standing on a grey backdrop
// that darkens toward the bottom, with a soft shadow under it.
func toyShot(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	cx, foot := float64(w)/2, float64(h)*0.75
	for y := 0; y < h; y++ {
		base := 208 - 40*float64(y)/float64(h)
		for x := 0; x < w; x++ {
			dx, dy := (float64(x)-cx)/(float64(w)*0.16), (float64(y)-foot)/(float64(h)*0.03)
			v := base - 22*math.Exp(-(dx*dx+dy*dy)) // the shadow, fading out smoothly
			img.SetNRGBA(x, y, color.NRGBA{uint8(v), uint8(v + 1), uint8(v + 3), 255})
		}
	}
	body := image.Rect(int(cx)-w/10, h/4, int(cx)+w/10, int(foot))
	for y := body.Min.Y; y < body.Max.Y; y++ {
		for x := body.Min.X; x < body.Max.X; x++ {
			c := color.NRGBA{236, 112, 28, 255}
			if y < h/4+h/10 && x > body.Min.X+w/40 && x < body.Max.X-w/40 && y > h/4+h/40 {
				c = color.NRGBA{20, 22, 26, 255} // its face
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// sunsetShot is a scene like the pickup truck at sunset: a sky going from blue to orange, brown
// ground with stones and bushes, and the truck, so its edge isn't one colour.
func sunsetShot(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var c color.NRGBA
			if y < h*55/100 {
				k := float64(y) / float64(h*55/100)
				c = color.NRGBA{uint8(70 + 180*k), uint8(110 + 60*k), uint8(200 - 120*k), 255}
			} else {
				n := uint8((x*7919 + y*104729) % 50) // stones and grass
				c = color.NRGBA{120 + n, 80 + n/2, 40, 255}
				if (x/23+y/17)%5 == 0 {
					c = color.NRGBA{40, 90 + n, 30, 255}
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	for y := h * 45 / 100; y < h*75/100; y++ {
		for x := w * 30 / 100; x < w*70/100; x++ {
			img.SetNRGBA(x, y, color.NRGBA{180, 20, 24, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A 3D Head gets the picture above cut out of its plain backdrop, cropped round what's left with
// the backdrop's colours kept under its see-through parts; a scene, which has no plain backdrop,
// isn't cut.
func TestThePictureAboveIsCutOutForA3DHead(t *testing.T) {
	shot := toyShot(t, 400, 400)
	cut, ok := meshCut(shot)
	if !ok {
		t.Fatal("a toy on a plain backdrop wasn't cut out")
	}
	got, err := png.Decode(bytes.NewReader(cut))
	if err != nil {
		t.Fatal(err)
	}
	n, ok := got.(*image.NRGBA)
	if !ok {
		t.Fatalf("the cut isn't a picture with see-through parts: %T", got)
	}
	w, h := n.Rect.Dx(), n.Rect.Dy()
	// the toy is 80 × 200 of the 400 × 400 picture, its shadow a little wider: with 12% of the
	// longer side around it the cut is far smaller than the picture, and not the toy alone
	if w >= 300 || h >= 300 || w <= 80 || h <= 200 {
		t.Errorf("not cropped round the toy with a margin: %d × %d", w, h)
	}
	for _, p := range []image.Point{{0, 0}, {w - 1, 0}, {0, h - 1}, {w - 1, h - 1}} {
		c := n.NRGBAAt(p.X, p.Y)
		if c.A != 0 {
			t.Errorf("the backdrop at %v isn't see-through: %v", p, c)
		}
		if c.R < 150 || c.R > 215 || c.B < c.R { // the backdrop's own grey, kept for a remover that reads colours
			t.Errorf("the backdrop's colour at %v wasn't kept: %v", p, c)
		}
	}
	if c := n.NRGBAAt(w/2, h/2); c.A != 255 || c.R != 236 {
		t.Errorf("the toy isn't left whole: %v", c)
	}
	if _, ok := meshCut(sunsetShot(t, 400, 300)); ok {
		t.Error("a scene with no plain backdrop was cut")
	}
	// a plain sky over busy ground: little would be left, but the picture's edge isn't one colour
	field := image.NewNRGBA(image.Rect(0, 0, 400, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 400; x++ {
			c := color.NRGBA{150, 190, 230, 255}
			if y >= 300 {
				n := uint8((x*7919 + y*104729) % 200)
				c = color.NRGBA{n, 255 - n, n / 2, 255}
			} else if x >= 180 && x < 220 && y >= 200 {
				c = color.NRGBA{236, 112, 28, 255}
			}
			field.SetNRGBA(x, y, c)
		}
	}
	var fb bytes.Buffer
	png.Encode(&fb, field)
	if c, err := cutAway(fb.Bytes(), false); err != nil || c.left > 0.6 || c.edge >= meshCutEdge {
		t.Fatalf("the busy ground isn't what it's meant to be: %+v %v", c.edge, err)
	} else if _, ok := meshCut(fb.Bytes()); ok {
		t.Error("a picture whose edge isn't one colour was cut")
	}
	if _, ok := meshCut([]byte("not a picture")); ok {
		t.Error("something that isn't a picture was cut")
	}
}

// Which Heads get the picture above readied, and the words a picture was drawn from.
func TestWhatAHeadGetsOfThePictureAbove(t *testing.T) {
	withBG := PluginCandidate{Options: json.RawMessage(`{"type":"object","properties":{"texture":{"type":"boolean"},"remove_background":{"type":"boolean"}}}`)}
	rig := PluginCandidate{Options: json.RawMessage(`{"type":"object","properties":{"template":{"type":"string"},"seed":{"type":"integer"}}}`)}
	if !cutsItsOwn(withBG) || cutsItsOwn(rig) || cutsItsOwn(PluginCandidate{}) || cutsItsOwn(PluginCandidate{Options: json.RawMessage(`[`)}) {
		t.Error("a Head that cuts out its object is the one with a remove_background option, and only that one")
	}
	for caps, want := range map[string]bool{"image-generation image-to-image": true, "image-generation image-edit": false, "image-edit": false, "": false, "mesh-gen": false} {
		if got := drawsAnew(PluginCandidate{Caps: strings.Fields(caps)}); got != want {
			t.Errorf("caps %q: draws anew %v, want %v", caps, got, want)
		}
	}
	draws := PluginCandidate{Name: "Pictures", Summary: "A picture from words.", WhenToUse: "Someone asks for a picture.", Caps: []string{"image-generation"}}
	if got := gateWords(draws, "edit", true).WhenToUse; got != "Someone asks for a picture. Or asks to change a picture it made"+redrawHow {
		t.Errorf("a Head that can only draw, asked about a change: the gate reads %q", got)
	}
	bare := draws
	bare.WhenToUse = ""
	if got := gateWords(bare, "edit", true).WhenToUse; got != "Someone asks to change a picture it made"+redrawHow {
		t.Errorf("one with no words on when to use it: the gate reads %q", got)
	}
	editor := draws
	editor.Caps = []string{"image-generation", "image-edit"}
	for _, c := range []struct {
		p       PluginCandidate
		use     string
		redraws bool
	}{{draws, "3d", true}, {draws, "video", true}, {draws, "edit", false}, {editor, "edit", true}} {
		if got := gateWords(c.p, c.use, c.redraws).WhenToUse; got != c.p.WhenToUse {
			t.Errorf("caps %v, %q, redraws %v: the gate reads %q", c.p.Caps, c.use, c.redraws, got)
		}
	}
	head := func(drawn string) SessionMessage {
		return SessionMessage{Role: "assistant", Plugin: "pic", Drawn: drawn}
	}
	for _, c := range []struct {
		msgs []SessionMessage
		want string
	}{
		{[]SessionMessage{{Role: "user", Content: "generate a picture of a red pickup truck on a dirt road at sunset"}, head("")}, "a red pickup truck on a dirt road at sunset"},
		{[]SessionMessage{{Role: "user", Content: "Could you please make me an image showing a fox in snow."}, head("")}, "a fox in snow."},
		{[]SessionMessage{{Role: "user", Content: "make a watercolour painting of a fox"}, head("")}, "make a watercolour painting of a fox"},
		{[]SessionMessage{{Role: "user", Content: "a cat"}, head("A watercolour painting of a cat")}, "A watercolour painting of a cat"},
		{[]SessionMessage{{Role: "user", Content: "draw a ship"}, head(""), {Role: "user", Content: "nice"}, {Role: "assistant", Plugin: "pic"}}, "nice"},
		{[]SessionMessage{{Role: "user", By: byChimera, Content: "Here are your characters"}, head("")}, ""},
		{[]SessionMessage{head("")}, ""},
	} {
		if got := headPictureWords(c.msgs); got != c.want {
			t.Errorf("%q: the picture's words are %q, want %q", c.msgs[0].Content, got, c.want)
		}
	}
	for size, want := range map[[2]int]string{{1264, 832}: " (landscape format)", {832, 1216}: " (portrait format)", {1024, 1024}: "", {1100, 1000}: ""} {
		img := image.NewNRGBA(image.Rect(0, 0, size[0], size[1]))
		var b bytes.Buffer
		png.Encode(&b, img)
		if got := pictureShape(b.Bytes()); got != want {
			t.Errorf("%v: %q, want %q", size, got, want)
		}
	}
}

// pictureAboveOllama is a stand-in Ollama for the picture above: its gate says yes to a 3D model
// for words with "3d", to a change for "watercolour", and for "goblin" when the Head's words say it
// draws a change anew (as hydra:1.0 did, redrawHow); it reads no options; and its
// small model (when small) writes a new picture's words as NEW(the picture's words | the change).
type pictureAboveOllama struct {
	mu      sync.Mutex
	redraws []string
	srv     *httptest.Server
}

func newPictureAboveOllama(t *testing.T, small bool) *pictureAboveOllama {
	o := &pictureAboveOllama{}
	tags := `{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}`
	if small {
		tags += `,{"name":"qwen3:4b-instruct-2507-q4_K_M","model":"qwen3:4b-instruct-2507-q4_K_M","size":2500000000,"digest":"s","details":{"parameter_size":"4.0B"}}`
	}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[` + tags + `]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion"],"model_info":{"general.architecture":"x","x.context_length":40960}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			var req struct {
				Messages []struct{ Content string } `json:"messages"`
				Format   json.RawMessage            `json:"format"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			answer := "ok"
			if len(req.Format) > 0 && len(req.Messages) > 1 {
				system, last := req.Messages[0].Content, req.Messages[len(req.Messages)-1].Content
				switch {
				case system == redrawPrompt:
					words, change, _ := strings.Cut(strings.TrimPrefix(last, "The picture's words: "), "\nThe change: ")
					o.mu.Lock()
					o.redraws = append(o.redraws, last)
					o.mu.Unlock()
					b, _ := json.Marshal(map[string]string{"words": "NEW(" + words + " | " + change + ")"})
					answer = string(b)
				case strings.Contains(last, "Now the person says: \""):
					_, after, _ := strings.Cut(last, "Now the person says: \"")
					words, _, _ := strings.Cut(after, "\"")
					use := false
					switch {
					case strings.Contains(last, "into a 3D model, mesh or object"):
						use = strings.Contains(words, "3d")
					case strings.Contains(last, "make a video, clip or animation"):
					default:
						use = strings.Contains(words, "watercolour") ||
							strings.Contains(words, "goblin") && strings.Contains(last, "it draws a new picture with the change")
					}
					answer = fmt.Sprintf(`{"use": %v}`, use)
				default: // the options from a request, the gate for words alone
					answer = `{}`
				}
			}
			b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": answer}, "done": true, "eval_count": 3})
			w.Write(append(b, '\n'))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

// seeingHead writes a Head into dataDir that hands back the picture it was given as seen.png (or
// drawn as drawn.png when it got none, with mesh.glb when mesh) and says in its summary the words
// and the picture's name it got.
func seeingHead(t *testing.T, dataDir, id string, caps []string, options string, mesh bool, drawn []byte) {
	t.Helper()
	dir := filepath.Join(dataDir, "plugins", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	capsJSON, _ := json.Marshal(caps)
	produces := `["image/png"]`
	kind := "image-generation"
	if mesh {
		produces, kind = `["model/gltf-binary","image/png"]`, "mesh-generation"
	}
	manifest := fmt.Sprintf(`{"chimera_plugin":1,"id":%q,"name":%q,"version":"1","summary":"makes things from pictures","task_kinds":[%q],`+
		`"accepts":["image/png","image/jpeg"],"optional_input":%v,"produces":%s,"entry":"run.py","interpreter":"python3"%s}`,
		id, "Head "+id, kind, !mesh, produces, options)
	run := `import base64, json, os, shutil, sys
if "--probe" in sys.argv:
    print(json.dumps({"have": True, "caps": ` + string(capsJSON) + `, "missing": []})); sys.exit(0)
here, out = os.path.dirname(os.path.abspath(__file__)), sys.argv[1]
req = json.load(sys.stdin)
img = req.get("image") or {}
files = []
if img.get("data_base64"):
    with open(os.path.join(out, "seen.png"), "wb") as f:
        f.write(base64.b64decode(img["data_base64"]))
    files.append({"path": "seen.png"})
else:
    shutil.copy(os.path.join(here, "data"), os.path.join(out, "drawn.png"))
    files.append({"path": "drawn.png"})
if ` + map[bool]string{true: "True", false: "False"}[mesh] + `:
    with open(os.path.join(out, "mesh.glb"), "wb") as f:
        f.write(b"glTF" + bytes(40))
    files.append({"path": "mesh.glb"})
print(json.dumps({"ok": True, "summary": json.dumps({"request": req.get("request", ""), "image": img.get("name", "")}), "files": files}))
`
	for f, b := range map[string][]byte{"plugin.json": []byte(manifest), "run.py": []byte(run), "data": drawn} {
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Words alone after a Head's picture reach the Head readied (Dec 3, "Picture above test 1" and
// "2"): a 3D Head that cuts out its object itself gets the picture cut out of its plain backdrop
// here, cropped, under its own name as a PNG (one without that option, or a scene, gets the
// picture as it was); a Head that can only draw gets no picture and the words a small model
// wrote from the picture's own and the change, with its shape, and a change after that starts
// from those words; an editor gets the picture and the words as they were; with no small model
// the change and the picture's words go side by side.
func TestThePictureAboveReachesItsHeadReadied(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	toy, truck := toyShot(t, 400, 400), sunsetShot(t, 480, 300)
	square := toyShot(t, 64, 64)
	optsBG := `,"options":{"type":"object","properties":{"remove_background":{"type":"boolean","description":"cut the object out first"}}}`
	type headSpec struct {
		id, options string
		caps        []string
		mesh        bool
	}
	setup := func(small bool, heads ...headSpec) (*App, *pictureAboveOllama) {
		t.Helper()
		o := newPictureAboveOllama(t, small)
		a, _ := pictureApp(t, o.srv.URL)
		for _, h := range heads {
			seeingHead(t, a.dataDir, h.id, h.caps, h.options, h.mesh, square)
		}
		a.tools.scan()
		return a, o
	}
	chat := func(a *App, words, name string, pic []byte) string {
		t.Helper()
		s := a.sessions.New()
		sf, err := a.sessions.SaveFile(s.ID, name, "image/png", pic)
		if err != nil {
			t.Fatal(err)
		}
		s.Messages = []SessionMessage{{Role: "user", Content: words}, {Role: "assistant", Plugin: "draws", Files: []SessionFile{sf}}}
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	type got struct {
		reply          SessionMessage
		request, image string
		seen           []byte
	}
	send := func(a *App, id, text string) got {
		t.Helper()
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: text})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(id)
		g := got{reply: s.Messages[len(s.Messages)-1]}
		var sum struct{ Request, Image string }
		if err := json.Unmarshal([]byte(g.reply.Content), &sum); err != nil {
			t.Fatalf("%q: the Head's reply %q (%s, note %q)", text, g.reply.Content, g.reply.Error, g.reply.Note)
		}
		g.request, g.image = sum.Request, sum.Image
		for _, f := range g.reply.Files {
			if f.Name == "seen.png" {
				g.seen, _ = os.ReadFile(a.sessions.FilePath(id, f.ID))
			}
		}
		return g
	}
	robotWords := "generate a picture of a small orange toy robot standing on a plain grey floor"

	t.Run("a 3D Head that cuts out its object", func(t *testing.T) {
		a, _ := setup(true, headSpec{id: "meshes", options: optsBG, caps: []string{"mesh-gen"}, mesh: true})
		g := send(a, chat(a, robotWords, "toy_robot_514848371.png", toy), "turn it into a 3d model")
		if g.reply.Plugin != "meshes" || !strings.Contains(g.reply.Note, "Making a 3D model from the picture above. "+meshCutNote) {
			t.Fatalf("plugin %q, note %q", g.reply.Plugin, g.reply.Note)
		}
		if g.request != "turn it into a 3d model" || g.image != "toy_robot_514848371.png" || g.reply.Drawn != "" {
			t.Errorf("it got %q with %q, drawn %q", g.request, g.image, g.reply.Drawn)
		}
		img, err := png.Decode(bytes.NewReader(g.seen))
		if err != nil {
			t.Fatal(err)
		}
		if n, ok := img.(*image.NRGBA); !ok || n.NRGBAAt(0, 0).A != 0 || n.Rect.Dx() >= 400 {
			t.Errorf("the picture it got isn't the toy cut out: %T %v", img, img.Bounds())
		}
		g = send(a, chat(a, "generate a picture of a red pickup truck on a dirt road at sunset", "truck.png", truck), "turn it into a 3d model")
		if !bytes.Equal(g.seen, truck) || strings.Contains(g.reply.Note, meshCutNote) {
			t.Errorf("a scene was cut (note %q)", g.reply.Note)
		}
	})
	t.Run("a 3D Head that doesn't", func(t *testing.T) {
		a, _ := setup(true, headSpec{id: "meshes", caps: []string{"mesh-gen"}, mesh: true})
		g := send(a, chat(a, robotWords, "toy.png", toy), "turn it into a 3d model")
		if g.reply.Plugin != "meshes" || !bytes.Equal(g.seen, toy) || strings.Contains(g.reply.Note, meshCutNote) {
			t.Errorf("plugin %q, note %q, the picture as it was %v", g.reply.Plugin, g.reply.Note, bytes.Equal(g.seen, toy))
		}
	})
	t.Run("a Head that can only draw", func(t *testing.T) {
		a, o := setup(true, headSpec{id: "draws", caps: []string{"image-generation", "image-to-image"}})
		id := chat(a, "generate a picture of a red pickup truck on a dirt road at sunset", "truck.png", truck)
		g := send(a, id, "make it look like a watercolour painting")
		want := "NEW(a red pickup truck on a dirt road at sunset | make it look like a watercolour painting)"
		if g.reply.Plugin != "draws" || g.reply.Drawn != want || g.request != want+" (landscape format)" || g.image != "" || g.seen != nil {
			t.Fatalf("plugin %q, drawn %q, it got %q with %q", g.reply.Plugin, g.reply.Drawn, g.request, g.image)
		}
		if !strings.Contains(g.reply.Note, "Changing the picture above. Head draws can't change a picture, only draw one, so it drew a new one from the picture's words with your change: “"+want+"”.") {
			t.Errorf("note %q", g.reply.Note)
		}
		g = send(a, id, "add a goblin driving it")
		want2 := "NEW(" + want + " | add a goblin driving it)"
		if g.reply.Drawn != want2 || g.request != want2 { // its own picture is square
			t.Errorf("a change after it: drawn %q, it got %q", g.reply.Drawn, g.request)
		}
		if o.mu.Lock(); len(o.redraws) != 2 {
			t.Errorf("the small model was asked %d times: %q", len(o.redraws), o.redraws)
		}
		o.mu.Unlock()
	})
	t.Run("a Head that can only draw, the picture's words unknown", func(t *testing.T) {
		a, o := setup(true, headSpec{id: "draws", caps: []string{"image-generation", "image-to-image"}})
		s := a.sessions.New()
		sf, err := a.sessions.SaveFile(s.ID, "truck.png", "image/png", truck)
		if err != nil {
			t.Fatal(err)
		}
		s.Messages = []SessionMessage{{Role: "user", By: byChimera, Content: "Here's the truck"}, {Role: "assistant", Plugin: "draws", Files: []SessionFile{sf}}}
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
		gen, err := a.gens.Start(chatReq{SessionID: s.ID, Message: "add a goblin driving it"})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ = a.sessions.Get(s.ID)
		o.mu.Lock()
		defer o.mu.Unlock()
		if r := s.Messages[len(s.Messages)-1]; r.Plugin != "" || r.Drawn != "" || len(o.redraws) != 0 {
			t.Errorf("a change it couldn't draw anew went to %q (drawn %q, %d words written)", r.Plugin, r.Drawn, len(o.redraws))
		}
	})
	t.Run("an editor", func(t *testing.T) {
		a, o := setup(true, headSpec{id: "draws", caps: []string{"image-generation", "image-edit"}})
		g := send(a, chat(a, "generate a picture of a red pickup truck on a dirt road at sunset", "truck.png", truck), "make it look like a watercolour painting")
		if g.request != "make it look like a watercolour painting" || !bytes.Equal(g.seen, truck) || g.reply.Drawn != "" || len(o.redraws) != 0 {
			t.Errorf("it got %q, the picture %v, drawn %q, %d words written", g.request, bytes.Equal(g.seen, truck), g.reply.Drawn, len(o.redraws))
		}
	})
	t.Run("no small model here", func(t *testing.T) {
		a, _ := setup(false, headSpec{id: "draws", caps: []string{"image-generation"}})
		g := send(a, chat(a, "generate a picture of a red pickup truck on a dirt road at sunset", "truck.png", truck), "make it look like a watercolour painting!")
		want := "make it look like a watercolour painting: a red pickup truck on a dirt road at sunset"
		if g.reply.Drawn != want || g.request != want+" (landscape format)" || g.image != "" {
			t.Errorf("drawn %q, it got %q with %q", g.reply.Drawn, g.request, g.image)
		}
	})
}
