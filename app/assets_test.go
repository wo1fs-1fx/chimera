package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAssetsAreAskedForByTheirBlock(t *testing.T) {
	asks, note, asked, legacy := assetsAsked("I need these:\n```chimera-assets\n" + `[
 {"name": "Marine!", "kind": "character", "look": "a  marine in a ghillie suit"},
 {"name": "rifle", "type": "gun", "look": "an assault rifle", "size": "90 cm"},
 {"name": "car", "kind": "Cars", "description": "a wreck", "size": 4.4},
 {"name": "oak", "kind": "tree", "look": "an oak"},
 {"name": "oak", "kind": "plant", "look": "another oak", "size": 900},
 {"kind": "ground", "look": "cracked asphalt"},
 {"name": "", "kind": "sky", "look": "a grey sky"},
 {"name": "pistol", "kind": "weapon", "shelf": "pistol-1a2b"},
 {"name": "nothing"}
]` + "\n```\nThen I'll write it.")
	if !asked || legacy || note != "" {
		t.Fatalf("asked %v legacy %v note %q", asked, legacy, note)
	}
	want := []assetAsk{
		{Name: "marine", Kind: "character", Look: "a marine in a ghillie suit", Size: 1.8},
		{Name: "rifle", Kind: "weapon", Look: "an assault rifle", Size: 0.9},
		{Name: "car", Kind: "vehicle", Look: "a wreck", Size: 4.4},
		{Name: "oak", Kind: "plant", Look: "an oak", Size: 4},
		{Name: "oak-2", Kind: "plant", Look: "another oak", Size: 60},
		{Name: "ground", Kind: "ground", Look: "cracked asphalt", Size: 4},
		{Name: "sky", Kind: "sky", Look: "a grey sky"},
		{Name: "pistol", Kind: "weapon", Size: 0.9, Shelf: "pistol-1a2b"},
	}
	if !slices.Equal(asks, want) {
		t.Fatalf("got %+v", asks)
	}
	asks, _, asked, _ = assetsAsked("```chimera-assets\n{\"characters\":[{\"name\":\"a\",\"look\":\"x\"}],\"props\":[{\"name\":\"b\",\"kind\":\"vehicle\",\"look\":\"y\"}],\"sky\":{\"look\":\"z\"}}\n```")
	if !asked || len(asks) != 3 || asks[0].Kind != "character" || asks[1].Kind != "vehicle" || asks[2].Kind != "sky" {
		t.Fatalf("an object form gave %+v", asks)
	}
	asks, _, asked, legacy = assetsAsked("```chimera-characters\n[{\"name\":\"knight\",\"look\":\"a knight\"}]\n```")
	if !asked || !legacy || len(asks) != 1 || asks[0].Kind != "character" {
		t.Fatalf("a characters block gave %+v %v", asks, legacy)
	}
	if _, note, asked, _ = assetsAsked("```chimera-assets\nrifle and car\n```"); !asked || !strings.Contains(note, "couldn't be read") {
		t.Fatalf("unreadable gave %q %v", note, asked)
	}
	if _, _, asked, _ = assetsAsked("````markdown\n```chimera-assets\n[]\n```\n````"); asked {
		t.Fatal("a quoted block counted")
	}
	// Asked in more than one block (Dec 14 2026: the list, then "Plus the shelf skeleton:"): each
	// adds to the ones before, one named again takes the earlier one's place, and two of one
	// name in one block stay two.
	asks, note, asked, _ = assetsAsked("```chimera-assets\n" +
		`[{"name": "ranger", "kind": "character", "look": "a ranger"}, {"name": "rifle", "kind": "weapon", "look": "a rifle"},
		  {"name": "oak", "kind": "plant", "look": "an oak"}, {"name": "oak", "kind": "plant", "look": "another oak"}]` +
		"\n```\nPlus the shelf skeleton:\n```chimera-assets\n" +
		`[{"name": "skeleton", "kind": "character", "shelf": "skeleton-f2efe5"}]` +
		"\n```\nAnd a better rifle:\n```chimera-assets\n" +
		`[{"name": "Rifle", "kind": "weapon", "look": "a coach gun"}]` + "\n```")
	want = []assetAsk{
		{Name: "ranger", Kind: "character", Look: "a ranger", Size: 1.8},
		{Name: "rifle", Kind: "weapon", Look: "a coach gun", Size: 0.9},
		{Name: "oak", Kind: "plant", Look: "an oak", Size: 4},
		{Name: "oak-2", Kind: "plant", Look: "another oak", Size: 4},
		{Name: "skeleton", Kind: "character", Size: 1.8, Shelf: "skeleton-f2efe5"},
	}
	if !asked || note != "" || !slices.Equal(asks, want) {
		t.Fatalf("three blocks gave %+v (note %q)", asks, note)
	}
	// A list that can't be read beside one that can: the one that can is made, and a note says so.
	asks, note, asked, _ = assetsAsked("```chimera-assets\nrifle and car\n```\n```chimera-assets\n" +
		`[{"name": "car", "kind": "vehicle", "look": "a wreck", "size": 4.4}]` + "\n```")
	if !asked || len(asks) != 1 || asks[0].Name != "car" || !strings.Contains(note, "1 of its 2 lists") {
		t.Fatalf("one unreadable list of two gave %+v (note %q)", asks, note)
	}
}

func TestDetailDecidesHowMuchIsMade(t *testing.T) {
	if detailOf("") != "auto" || detailOf("MAX") != "max" || detailOf("silly") != "auto" || detailOf("auto 4 3") != "auto 4 3" {
		t.Fatal("detailOf")
	}
	asks := []assetAsk{
		{Name: "a", Kind: kindCharacter}, {Name: "b", Kind: kindCharacter}, {Name: "c", Kind: kindCharacter},
		{Name: "gun", Kind: kindWeapon}, {Name: "car", Kind: kindVehicle}, {Name: "crate", Kind: kindObject},
		{Name: "oak", Kind: kindPlant},
	}
	kept, note := withinBudget(asks, detailBudgets["low"], func(a assetAsk) bool { return a.Name == "car" })
	var names []string
	for _, a := range kept {
		names = append(names, a.Name)
	}
	if !slices.Equal(names, []string{"a", "b", "gun", "car"}) || !strings.Contains(note, "c, crate and oak") {
		t.Fatalf("kept %v, %q", names, note)
	}
	if kept, note = withinBudget(asks, detailBudgets["max"], nil); len(kept) != 7 || note != "" {
		t.Fatalf("max kept %d %q", len(kept), note)
	}
	// The ground and sky come before extra plants: Medium has room for three.
	scene := []assetAsk{{Name: "oak", Kind: kindPlant}, {Name: "bush", Kind: kindPlant}, {Name: "ground", Kind: kindGround}, {Name: "sky", Kind: kindSky}}
	kept, note = withinBudget(scene, detailBudgets["medium"], nil)
	names = nil
	for _, a := range kept {
		names = append(names, a.Name)
	}
	if !slices.Equal(names, []string{"oak", "ground", "sky"}) || !strings.HasPrefix(note, "Left out bush:") {
		t.Fatalf("medium kept %v, %q", names, note)
	}
	if kept, note = withinBudget(scene, detailBudgets["low"], nil); len(kept) != 0 || !strings.Contains(note, "no plants, ground, walls or sky") {
		t.Fatalf("low kept %d, %q", len(kept), note)
	}
	words, opts := assetPicture(assetAsk{Kind: kindVehicle, Look: "A white van."})
	if !strings.HasPrefix(words, "Side profile view of a white van,") || !strings.Contains(words, "grey background") || len(opts) != 0 {
		t.Fatalf("a white van: %q", words)
	}
	for look, on := range map[string]string{"a pine tree": "bright blue background", "a birch with white bark": "bright blue background", "a bush of blue hydrangeas": "pure magenta background",
		"a field of lavender": "pure white background", "white wisteria": "grey background", "a gnarled oak, its nicest side": "bright blue background"} {
		if words, _ = assetPicture(assetAsk{Kind: kindPlant, Look: look}); !strings.HasPrefix(words, look+", the whole plant") || !strings.Contains(words, on) {
			t.Errorf("%s: %q", look, words)
		}
	}
	if words, opts = assetPicture(assetAsk{Kind: kindSky, Look: "storm clouds"}); !strings.Contains(words, "panorama") || opts["shape"] != "wide" || opts["width"] != 1536 || opts["height"] != 640 {
		t.Fatalf("a sky: %q %v", words, opts)
	}
}

// propPicture is a white picture with a dark block, a soft grey shadow under it, and a
// white hole seen through the block.
func propPicture(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 200, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 200; x++ {
			c := color.NRGBA{250, 250, 250, 255}
			if y >= 120 && y < 140 && x >= 40 && x < 160 { // the shadow fades in and out
				d := min(y-120, 139-y)
				v := uint8(250 - min(d*4, 30))
				c = color.NRGBA{v, v, v, 255}
			}
			if x >= 50 && x < 150 && y >= 40 && y < 120 {
				c = color.NRGBA{60, 40, 30, 255}
			}
			if x >= 90 && x < 110 && y >= 70 && y < 90 {
				c = color.NRGBA{250, 250, 250, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	img.SetNRGBA(5, 5, color.NRGBA{0, 0, 0, 255}) // a speck
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func TestTheBackdropIsCutAway(t *testing.T) {
	for _, holes := range []bool{false, true} {
		cut, box, err := cutOut(propPicture(t), holes)
		if err != nil {
			t.Fatal(err)
		}
		if box != image.Rect(50, 40, 150, 120) || cut.Rect.Dx() != 100 || cut.Rect.Dy() != 80 {
			t.Fatalf("holes %v: box %v (the shadow or speck stayed)", holes, box)
		}
		if a := cut.NRGBAAt(10, 10).A; a != 255 {
			t.Fatalf("the block is see-through: %d", a)
		}
		hole := cut.NRGBAAt(50, 40).A
		if holes && hole != 0 || !holes && hole != 255 {
			t.Fatalf("holes %v: the hole's alpha is %d", holes, hole)
		}
	}
	blank := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := range blank.Pix {
		blank.Pix[i] = 255
	}
	var b bytes.Buffer
	png.Encode(&b, blank)
	if _, _, err := cutOut(b.Bytes(), false); err == nil {
		t.Fatal("an empty picture cut out")
	}
}

func TestAPlantBecomesCrossedCards(t *testing.T) {
	cut, _, err := cutOut(propPicture(t), true)
	if err != nil {
		t.Fatal(err)
	}
	glb, width, err := cardGLB("oak", cut, 4)
	if err != nil {
		t.Fatal(err)
	}
	if width != 5 || string(glb[:4]) != "glTF" || int(binary.LittleEndian.Uint32(glb[8:])) != len(glb) {
		t.Fatalf("width %v, %d bytes", width, len(glb))
	}
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	var doc struct {
		Accessors []struct {
			Count int       `json:"count"`
			Max   []float64 `json:"max"`
		} `json:"accessors"`
		Materials []struct {
			AlphaMode   string  `json:"alphaMode"`
			AlphaCutoff float64 `json:"alphaCutoff"`
		} `json:"materials"`
		BufferViews []struct {
			ByteOffset, ByteLength int
		} `json:"bufferViews"`
		Images []struct {
			MimeType string `json:"mimeType"`
		} `json:"images"`
	}
	if err := json.Unmarshal(glb[20:20+n], &doc); err != nil {
		t.Fatal(err)
	}
	bin := glb[20+n+8:]
	img := doc.BufferViews[4]
	pic, err := png.Decode(bytes.NewReader(bin[img.ByteOffset : img.ByteOffset+img.ByteLength]))
	if err != nil || pic.Bounds().Dx() != 100 {
		t.Fatalf("its picture: %v", err)
	}
	// Seen from afar it's drawn from its picture made smaller, so what's see-through has the block's colour, not the paper's.
	clear, white := 0, 0
	for y := range pic.Bounds().Dy() {
		for x := range pic.Bounds().Dx() {
			if c := pic.(*image.NRGBA).NRGBAAt(x, y); c.A == 0 {
				if clear++; max(c.R, c.G, c.B) > 80 {
					white++
				}
			}
		}
	}
	if clear < 100 || white > 0 {
		t.Fatalf("%d of its picture's %d see-through pixels are as light as the paper it was drawn on", white, clear)
	}
	if doc.Materials[0].AlphaMode != "MASK" || doc.Materials[0].AlphaCutoff > 0.4 || doc.Accessors[0].Count != 16 || doc.Accessors[3].Count != 24 || doc.Accessors[0].Max[1] != 4 {
		t.Fatalf("%+v", doc)
	}
	if f, err := readCharacterGLB(glb); err != nil || f.Height != 4 {
		t.Fatalf("read back: %+v %v", f, err)
	}
}

func TestTheShelfKeepsWhatWasMade(t *testing.T) {
	dir := t.TempDir()
	s := newShelf(dir)
	it, err := s.Add(assetMade{assetAsk: assetAsk{Name: "rifle", Kind: kindWeapon, Look: "A black rifle.", Size: 0.9}, Data: []byte("glb1"), MIME: "model/gltf-binary", Picture: []byte("png1")})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Find(assetAsk{Kind: kindWeapon, Look: "a black rifle"}); ok {
		t.Fatal("found without its id")
	}
	if got, ok := s.Find(assetAsk{Kind: kindWeapon, Shelf: it.ID}); !ok || got.Name != "rifle" {
		t.Fatalf("by id: %+v %v", got, ok)
	}
	if _, ok := s.Find(assetAsk{Kind: kindPlant, Shelf: it.ID}); ok {
		t.Fatal("a weapon used as a plant")
	}
	again := newShelf(dir)
	data, thumb, err := again.Use(it)
	if err != nil || string(data) != "glb1" || string(thumb) != "png1" {
		t.Fatalf("read back %q %q %v", data, thumb, err)
	}
	it2, _ := again.Add(assetMade{assetAsk: assetAsk{Name: "rifle", Kind: kindWeapon, Look: "a black  rifle", Size: 0.9}, Data: []byte("glb2"), MIME: "model/gltf-binary"})
	if l := again.List(); len(l) != 1 || l[0].ID != it2.ID {
		t.Fatalf("the newer one didn't replace it: %+v", l)
	}
	if !strings.Contains(shelfLines(again.List()), it2.ID+" (weapon, 0.9 m): a black  rifle") {
		t.Fatal(shelfLines(again.List()))
	}
	if err := again.Remove(it2.ID); err != nil || len(newShelf(dir).List()) != 0 {
		t.Fatalf("remove: %v", err)
	}
}

// fakeComputers stands in for Head steps on several computers.
type fakeComputers struct {
	mu   sync.Mutex
	ran  []string // "device step name"
	fail func(device, kind string) error
	png  []byte
	glb  []byte
}

func (f *fakeComputers) run(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
	var in struct {
		Request string `json:"request"`
		Image   struct {
			Name string `json:"name"`
		} `json:"image"`
		Options map[string]any `json:"options"`
	}
	json.Unmarshal(input, &in)
	kind := "picture"
	switch {
	case head == "mesh":
		kind = "mesh"
	case head == "rig":
		kind = "rig"
	case strings.Contains(in.Request, poseWords):
		kind = "draw"
	}
	f.mu.Lock()
	f.ran = append(f.ran, m.Device+" "+kind+" "+in.Image.Name)
	f.mu.Unlock()
	if in.Options == nil {
		return nil, "", errors.New("no options sent")
	}
	if f.fail != nil {
		if err := f.fail(m.Device, kind); err != nil {
			return nil, "", err
		}
	}
	progress("working", 0.5)
	switch kind {
	case "mesh":
		return []StepFile{{Name: "m.glb", Data: f.glb}}, "", nil
	case "rig":
		return []StepFile{{Name: "x_rigged.glb", Data: f.glb}, {Name: "x_poses.png", Data: f.png}}, "Rigged. Warning: a bit odd.", nil
	}
	return []StepFile{{Name: "p.png", Data: f.png}}, "", nil
}

func TestAssetWorkIsSharedAmongComputers(t *testing.T) {
	glb, _, err := cardGLB("x", mustCut(t), 2)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeComputers{png: propPicture(t), glb: glb}
	both := make(chan struct{}) // closed once both computers have a step: with stand-ins this quick, the first one could be through with everything before the other begins
	var one sync.Mutex
	first := "?"
	f.fail = func(device, kind string) error {
		one.Lock()
		switch first {
		case "?":
			first = device
		case device, "both":
		default:
			first = "both"
			close(both)
		}
		one.Unlock()
		select {
		case <-both:
		case <-time.After(3 * time.Second):
		}
		if device == "fx2" && kind == "mesh" {
			return errors.New("out of memory")
		}
		return nil
	}
	angled := true
	var looked []string
	var looks sync.Mutex // two of this computer's lanes may look at once
	run := &assetRun{
		run: f.run,
		makers: []assetMaker{
			{Name: "Studio", Image: "pic", Draw: "pic", Mesh: "mesh", Rig: "rig"},
			{Device: "fx2", Name: "FX2", Image: "pic", Mesh: "mesh"},
		},
		pose: f.png,
		look: func(ctx context.Context, kind string, cut []byte) (assetSeen, bool) {
			looks.Lock()
			defer looks.Unlock()
			looked = append(looked, kind)
			if kind == kindVehicle && angled {
				angled = false
				return assetSeen{Facing: "left", SideOn: false}, true
			}
			return assetSeen{Facing: "left", Grip: &[2]float64{0.3, 0.6}, SideOn: true}, true
		},
		finish: func(ctx context.Context, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
			if job.Kind == kindWeapon && (job.Facing != "left" || job.Grip == nil) {
				return nil, finishFacts{}, errors.New("the look didn't reach the finisher")
			}
			return mesh, finishFacts{Size: [3]float64{1, 1, job.Size}, Triangles: 100, Outline: 0.9}, nil
		},
	}
	jobs := run.Make(context.Background(), []assetAsk{
		{Name: "hero", Kind: kindCharacter, Look: "a hero", Size: 1.8},
		{Name: "rifle", Kind: kindWeapon, Look: "a rifle", Size: 0.9},
		{Name: "car", Kind: kindVehicle, Look: "a car", Size: 4},
		{Name: "crate", Kind: kindObject, Look: "a crate", Size: 1},
		{Name: "oak", Kind: kindPlant, Look: "an oak", Size: 6},
		{Name: "ground", Kind: kindGround, Look: "dirt", Size: 4},
	})
	devices := map[string]bool{}
	for _, j := range jobs {
		if j.err != nil || !j.done || len(j.made.Data) == 0 {
			t.Fatalf("%s: %v (done %v)", j.made.Name, j.err, j.done)
		}
		for _, w := range j.where {
			devices[w] = true
		}
	}
	if !devices["this computer"] || !devices["FX2"] {
		t.Fatalf("not shared: %v\n%v", devices, f.ran)
	}
	if h := jobs[0].made; h.Facts.Character == nil || h.Poses == nil || h.Warning != "a bit odd." {
		t.Fatalf("the hero: %+v", h)
	}
	if o := jobs[4].made; o.Facts.Triangles != 8 || o.MIME != "model/gltf-binary" || o.Facts.Size[1] != 6 {
		t.Fatalf("the oak: %+v", o.Facts)
	}
	if g := jobs[5].made; g.MIME != "image/jpeg" || len(g.Also) != 2 {
		t.Fatalf("the ground: %s and %d files with it", g.MIME, len(g.Also))
	}
	mu := strings.Join(f.ran, "\n")
	if strings.Count(mu, "picture ") < 6 { // the angled car was drawn twice
		t.Fatalf("the car wasn't drawn again:\n%s", mu)
	}
	for _, r := range f.ran {
		if strings.HasPrefix(r, "fx2 rig") || strings.HasPrefix(r, "fx2 draw") {
			t.Fatalf("FX2 has no rig or redraw Head: %s", r)
		}
	}
	if !slices.Contains(looked, kindWeapon) || slices.Contains(looked, kindObject) {
		t.Fatalf("looked at %v", looked)
	}
}

func TestAssetWorkThatNothingCanDoSaysSo(t *testing.T) {
	f := &fakeComputers{png: propPicture(t)}
	run := &assetRun{run: f.run, makers: []assetMaker{{Name: "Studio", Image: "pic"}}}
	jobs := run.Make(context.Background(), []assetAsk{{Name: "car", Kind: kindVehicle, Look: "a car", Size: 4}, {Name: "x", Kind: kindCharacter, Look: "y"}})
	if jobs[0].err == nil || !strings.Contains(jobs[0].err.Error(), "no 3D tool online") {
		t.Fatalf("%v", jobs[0].err)
	}
	if jobs[1].err == nil || !strings.Contains(jobs[1].err.Error(), "rigging tool") {
		t.Fatalf("%v", jobs[1].err)
	}
}

func TestStoppingStopsTheAssets(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	run := &assetRun{
		run: func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
			cancel()
			<-ctx.Done()
			return nil, "", ctx.Err()
		},
		makers: []assetMaker{{Name: "Studio", Image: "pic", Mesh: "mesh"}},
	}
	jobs := run.Make(ctx, []assetAsk{{Name: "a", Kind: kindPlant, Look: "x"}, {Name: "b", Kind: kindPlant, Look: "y"}})
	for _, j := range jobs {
		if !errors.Is(j.err, context.Canceled) {
			t.Fatalf("%v", j.err)
		}
	}
}

func mustCut(t *testing.T) *image.NRGBA {
	t.Helper()
	img, _, err := cutOut(propPicture(t), true)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// standInHead writes a Head into dataDir that hands back data as name.
func standInHead(t *testing.T, dataDir, id, manifest, name string, data []byte) {
	t.Helper()
	dir := filepath.Join(dataDir, "plugins", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run := `import json, os, shutil, sys
if "--probe" in sys.argv:
    print(json.dumps({"have": True, "caps": [], "missing": []})); sys.exit(0)
here, out = os.path.dirname(os.path.abspath(__file__)), sys.argv[1]
req = json.load(sys.stdin)
assert "options" in req, req
shutil.copy(os.path.join(here, "data"), os.path.join(out, ` + strconv.Quote(name) + `))
print(json.dumps({"ok": True, "summary": "made", "files": [{"path": ` + strconv.Quote(name) + `}]}))
`
	for f, b := range map[string][]byte{"plugin.json": []byte(manifest), "run.py": []byte(run), "data": data} {
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A 3D Head on another computer in the network takes the mesh, while this one draws.
func TestAssetsAreMadeOnAnotherComputerToo(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	h := helperTestHub(t)
	hubSrv := httptest.NewServer(h.routes())
	defer hubSrv.Close()
	o := newAnswerOllama(t, "x")
	start := func(name, token string, lend bool) *App {
		a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
		a.sysMu.Lock()
		a.sys = detectSysInfo()
		a.sysMu.Unlock()
		a.ollama.check()
		a.updateConfig(func(c *Config) {
			c.HubAddress, c.Token, c.DeviceName, c.Owner, c.DeviceID, c.LendPlugins = hubSrv.URL, token, name, "Sam", token, lend
		})
		h.mu.Lock()
		h.st.Devices[token] = &hubDevice{ID: token, Name: name, Owner: "Sam", Token: token, lastSeen: time.Now()}
		h.tokens[token] = token
		h.mu.Unlock()
		return a
	}
	asker, worker := start("Studio", "tok-a", false), start("FX2", "tok-w", true)
	glb, _, err := cardGLB("x", mustCut(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	standInHead(t, asker.dataDir, "draws", `{"chimera_plugin":1,"id":"draws","name":"Draws","version":"1","summary":"x","task_kinds":["image-generation"],"accepts":["image/png"],"optional_input":true,"produces":["image/png"],"entry":"run.py","interpreter":"python3"}`, "p.png", propPicture(t))
	standInHead(t, worker.dataDir, "meshes", `{"chimera_plugin":1,"id":"meshes","name":"Meshes","version":"1","summary":"x","task_kinds":["mesh-generation"],"accepts":["image/png"],"produces":["model/gltf-binary"],"entry":"run.py","interpreter":"python3"}`, "m.glb", glb)
	asker.tools.scan()
	worker.tools.scan()
	for _, a := range []*App{asker, worker} {
		go a.node.membershipLoop()
		t.Cleanup(func() { a.quitOnce.Do(func() { close(a.quit) }) })
	}
	if err := worker.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer worker.node.Disconnect("now")
	var makers []assetMaker
	for end := time.Now().Add(20 * time.Second); len(makers) < 2; time.Sleep(100 * time.Millisecond) {
		makers = asker.assetMakers(pluginScope{})
		if time.Now().After(end) {
			t.Fatalf("FX2's 3D Head never showed: %+v %+v", makers, asker.node.devices())
		}
	}
	if makers[0].Device != "" || makers[0].Image != "draws" || makers[0].Mesh != "" || makers[1].Name != "FX2" || makers[1].Mesh != "meshes" {
		t.Fatalf("makers: %+v", makers)
	}
	// How much a message may have made goes by them: one paints here, the other makes 3D models (detailNow).
	for _, c := range []struct {
		req  chatReq
		text string
		want string
	}{{chatReq{}, "a shooter", "auto 1 1"}, {chatReq{Offline: true}, "a shooter", "auto 0 1"}, {chatReq{Detail: "High"}, "a shooter", "high"}, {chatReq{}, "a shooter, all in code", "off"}, {chatReq{Detail: "max"}, "all in code", "max"}} {
		if got := asker.detailNow(c.req, c.text); got != c.want {
			t.Errorf("%+v %q: %q, want %q", c.req.Detail, c.text, got, c.want)
		}
	}
	if m := asker.assetMakers(pluginScope{Offline: true}); len(m) != 1 || m[0].Device != "" {
		t.Fatalf("an offline chat counted others: %+v", m)
	}
	var finished []byte
	run := &assetRun{run: asker.assetStep, makers: makers,
		finish: func(ctx context.Context, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
			finished = mesh
			return mesh, finishFacts{Size: [3]float64{1, 1, 1}, Triangles: 8, Outline: 1}, nil
		}}
	jobs := run.Make(context.Background(), []assetAsk{{Name: "crate", Kind: kindObject, Look: "a crate", Size: 1}})
	if jobs[0].err != nil || !slices.Equal(jobs[0].where, []string{"this computer", "FX2"}) {
		t.Fatalf("%v, made on %v", jobs[0].err, jobs[0].where)
	}
	if !bytes.Equal(finished, glb) {
		t.Fatal("FX2's mesh didn't come back")
	}
}

// A whole chat: the skill's line says what the Detail allows, the reply's request is
// made (a car over budget left out), the files go into the chat's folder and on the
// shelf, Chimera's message says what they are, and a later request takes one back off the
// shelf without making it again.
func TestAModelAsksForAssetsAndBuildsWithThem(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	var mu sync.Mutex
	var chats [][]ChatMessage
	asking := "```chimera-assets\n" + `[{"name":"rifle","kind":"weapon","look":"a rifle"},{"name":"oak","kind":"plant","look":"an oak","size":7},` +
		`{"name":"ground","kind":"ground","look":"mud"},{"name":"sky","kind":"sky","look":"storm"},{"name":"moon","kind":"sky","look":"a moon"}]` + "\n```"
	var again string
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"0.40.1"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion"],"model_info":{"qwen3.context_length":40960,"general.parameter_count":14800000000}}`)
		case "/api/ps":
			io.WriteString(w, `{"models":[]}`)
		case "/api/chat":
			var req struct {
				Messages []ChatMessage `json:"messages"`
				Stream   bool          `json:"stream"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			if !req.Stream {
				io.WriteString(w, `{"message":{"role":"assistant","content":"{\"skills\":[\"shooter\"]}"},"done":true}`)
				return
			}
			mu.Lock()
			chats = append(chats, req.Messages)
			reply := asking
			if again != "" {
				reply = again
			}
			mu.Unlock()
			if strings.Contains(req.Messages[len(req.Messages)-1].Content, "your assets are ready") {
				reply = "```js\nconsole.log('game')\n```"
			}
			b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": reply}, "done": true, "eval_count": 3})
			w.Write(append(b, '\n'))
		default:
			io.WriteString(w, `{}`)
		}
	}))
	defer ollama.Close()
	t.Setenv("HOME", t.TempDir())
	a, _ := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.SkillsAuto = true }) // skills picked by their words, as before Dec 2
	a.ollama = NewOllamaMonitor(a, ollama.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	glb, _, err := cardGLB("x", mustCut(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	standInHead(t, a.dataDir, "draws", `{"chimera_plugin":1,"id":"draws","name":"Draws","version":"1","summary":"x","task_kinds":["image-generation"],"accepts":["image/png"],"optional_input":true,"produces":["image/png"],"entry":"run.py","interpreter":"python3"}`, "p.png", propPicture(t))
	standInHead(t, a.dataDir, "meshes", `{"chimera_plugin":1,"id":"meshes","name":"Meshes","version":"1","summary":"x","task_kinds":["mesh-generation"],"accepts":["image/png"],"produces":["model/gltf-binary"],"entry":"run.py","interpreter":"python3"}`, "m.glb", glb)
	a.tools.scan()
	if a.tools.Path("blender") == "" {
		a.tools.ext["blender"] = ToolInfo{ID: "blender", Have: true, Path: "/usr/bin/true", Version: "stand-in"}
	}
	a.assetFinisher = func(ctx context.Context, blender string, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
		return mesh, finishFacts{Size: [3]float64{0.1, 0.3, job.Size}, Triangles: 900, Grip: true, Outline: 1}, nil
	}
	dir := writeTestSkill(t, a.skills.dir, "shooter", "Shooter starter.", "shooter, shoot", testSkillPage, "")
	md, _ := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(strings.Replace(string(md), "metadata:\n", "metadata:\n  assets: \"true\"\n", 1)), 0o644)
	trustSkill(t, a.skills, "shooter")

	run := func(req chatReq) *generation {
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		events, ch := gen.Subscribe()
		for range events {
		}
		if ch != nil {
			for range ch {
			}
		}
		waitSaved(t, a, gen)
		return gen
	}
	gen := run(chatReq{Message: "make a shooter game", Model: "qwen3:14b", Here: true, Detail: "medium"})
	sess, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.Messages) != 4 {
		t.Fatalf("%d messages: %+v", len(sess.Messages), sess.Messages)
	}
	line := sess.Messages[0].SkillLine
	if !strings.Contains(line, "Detail is medium") || !strings.Contains(line, "3 3D props") || strings.Contains(line, "don't ask for weapons") {
		t.Fatalf("the skill line: %s", line[max(0, len(line)-600):])
	}
	first, by, last := sess.Messages[1], sess.Messages[2], sess.Messages[3]
	var names []string
	for _, f := range first.Files {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, []string{"rifle.glb", "rifle-drawing.png", "oak.glb", "oak-drawing.png", "ground.jpg", "sky.jpg", "sky-drawing.png"}) {
		t.Fatalf("files on the reply: %v", names)
	}
	if !strings.Contains(first.Note, "Left out moon: more than a message may have made here (2 characters, 3 3D props and 3 of plants, ground, walls and sky).") ||
		!strings.Contains(first.Note, "Chimera made rifle, oak, ground and sky here") {
		t.Fatalf("note: %q", first.Note)
	}
	for _, want := range []string{"your assets are ready", "assets/rifle.glb (weapon", "its grip at the origin", "assets/oak.glb (plant", "assets/ground.jpg (ground", "assets/sky.jpg (sky", "function surface(file, across, up, every)", "scene.background = sky", "Now write the whole game",
		// what Detail left out is said to the model too, or it loads a file that isn't there
		`- "moon" wasn't made: more than a message may have made here (2 characters, 3 3D props and 3 of plants, ground, walls and sky).`,
		"Load only the files listed above: what wasn't made has no file, so leave it out of the game."} {
		if !strings.Contains(by.Content, want) {
			t.Errorf("Chimera's message lacks %q:\n%s", want, by.Content)
		}
	}
	if by.By != byChimera || last.Status != "" || !strings.Contains(last.Content, "console.log") {
		t.Fatalf("then: %+v / %+v", by.By, last)
	}
	for _, f := range []string{"assets/rifle.glb", "assets/oak.glb", "assets/ground.jpg", "assets/ground-normal.png", "assets/ground-rough.jpg", "assets/sky.jpg"} {
		if _, err := os.Stat(filepath.Join(sess.Folder, f)); err != nil {
			t.Error(err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(sess.Folder, "assets/sky.jpg")); err != nil {
		t.Error(err)
	} else if c, kind, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || kind != "jpeg" || c.Width != skyW || c.Height != skyH {
		t.Errorf("the sky isn't one of all directions: %v %s %v", c, kind, err) // assets_sky.go
	}
	shelf := a.shelf.List()
	if len(shelf) != 4 {
		t.Fatalf("on the shelf: %+v", shelf)
	}
	// What the next chat's model is told: a new chat has no models, and the shelf's are
	// from other chats, to be asked for by id (a real run took them for files it had).
	if !strings.Contains(line, "This chat has no models yet, so ask for every one the game will use, then stop.") || strings.Contains(line, "shelf holds") {
		t.Errorf("the first chat's line: %s", line[max(0, len(line)-400):])
	}
	fresh := a.assetsWords("medium", pluginScope{}, "")
	if !strings.Contains(fresh, "This chat has no models yet") || !strings.Contains(fresh, "Chimera's shelf holds models made in other chats. They aren't in this chat's folder: to use one, ask for it in your block with \"shelf\": \"<id>\" in its entry") {
		t.Errorf("a new chat with a shelf: %s", fresh)
	}
	for _, it := range shelf {
		if !strings.Contains(fresh, "- "+it.ID+" (") {
			t.Errorf("%s isn't listed: %s", it.ID, fresh)
		}
	}
	os.WriteFile(filepath.Join(sess.Folder, "assets", ".hidden.png"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(sess.Folder, "assets", "notes.txt"), []byte("x"), 0o644)
	if have := a.assetsWords("medium", pluginScope{}, sess.Folder); !strings.Contains(have, "This chat's folder already has assets/ground.jpg, assets/oak.glb, assets/rifle.glb and assets/sky.jpg: use those by their paths, and ask only for new ones.") || strings.Contains(have, "no models yet") {
		t.Errorf("a chat with models: %s", have)
	}
	var rifle string
	for _, it := range shelf {
		if it.Name == "rifle" {
			rifle = it.ID
		}
	}

	mu.Lock()
	again = "```chimera-assets\n[{\"name\":\"gun\",\"kind\":\"weapon\",\"shelf\":\"" + rifle + "\"}]\n```"
	mu.Unlock()
	a.assetSteps = func(context.Context, assetMaker, string, []byte, func(string, float64)) ([]StepFile, string, error) {
		t.Error("a Head ran for something on the shelf")
		return nil, "", errors.New("no")
	}
	run(chatReq{SessionID: sess.ID, Message: "add the rifle again", Model: "qwen3:14b", Here: true, Detail: "low"})
	s2, _ := a.sessions.Get(sess.ID)
	if len(s2.Messages) != 8 || !strings.Contains(s2.Messages[5].Note, "took gun from the shelf") || !strings.Contains(s2.Messages[6].Content, "From the shelf") {
		t.Fatalf("reuse: %d %q", len(s2.Messages), s2.Messages[len(s2.Messages)-3].Note)
	}
	if _, err := os.Stat(filepath.Join(s2.Folder, "assets/gun.glb")); err != nil {
		t.Error(err)
	}

	// One that can't be made is said with the tool's own words, which end as a sentence does.
	mu.Lock()
	again = "```chimera-assets\n[{\"name\":\"crate\",\"kind\":\"object\",\"look\":\"a crate\"}]\n```"
	mu.Unlock()
	a.assetSteps = func(context.Context, assetMaker, string, []byte, func(string, float64)) ([]StepFile, string, error) {
		return nil, "", errors.New("The shape came out empty.")
	}
	run(chatReq{SessionID: sess.ID, Message: "add a crate", Model: "qwen3:14b", Here: true, Detail: "low"})
	if s4, _ := a.sessions.Get(sess.ID); len(s4.Messages) != 10 || !strings.HasSuffix(s4.Messages[9].Note, `"crate" couldn't be made: The shape came out empty.`) {
		t.Fatalf("a tool that failed: %d %q", len(s4.Messages), s4.Messages[len(s4.Messages)-1].Note)
	}

	// A message that wants it all in code: the skill isn't given, and a request does nothing.
	a.assetSteps = nil
	mu.Lock()
	again = ""
	mu.Unlock()
	g3 := run(chatReq{Message: "make a shooter game", Model: "qwen3:14b", Here: true, Detail: "off"})
	if s3, _ := a.sessions.Get(g3.sessionID); len(s3.Messages) != 2 || s3.Messages[0].SkillLine != "" || len(s3.Messages[1].Files) != 0 {
		t.Fatalf("Off: %+v", s3.Messages)
	}
	g4 := run(chatReq{Message: "make a shooter game, without any 3D models", Model: "qwen3:14b", Here: true})
	if s4, _ := a.sessions.Get(g4.sessionID); len(s4.Messages) != 2 || s4.Messages[0].SkillLine != "" || len(s4.Messages[1].Files) != 0 {
		t.Fatalf("in its own words: %+v", s4.Messages)
	}
	// With nothing said, it goes by the computers that can make things: here this one alone.
	g5 := run(chatReq{Message: "make a shooter game", Model: "qwen3:14b", Here: true})
	if s5, _ := a.sessions.Get(g5.sessionID); !strings.Contains(s5.Messages[0].SkillLine, "[Chimera: with the computers that are here now a ```chimera-assets block may ask for up to 2 characters, 3 3D props and 3 of plants, ground, walls and sky.") || strings.Contains(s5.Messages[0].SkillLine, "Detail") {
		t.Fatalf("with nothing said: %s", s5.Messages[0].SkillLine)
	}
}

// How much a message may have made goes by the computers that can make it (detailNow): one has as much as Medium, two as
// High, four as Max. Nobody has to set anything.
func TestHowMuchIsMadeGoesByTheComputers(t *testing.T) {
	for _, c := range []struct {
		detail      string
		game, scene assetBudget
	}{
		{"auto", assetBudget{2, 3, 3, 12}, assetBudget{1, 6, 3, 0}},
		{"auto 0 0", assetBudget{2, 3, 3, 12}, assetBudget{1, 6, 3, 0}},
		{"auto 1 1", detailBudgets["medium"], sceneBudgets["medium"]},
		{"auto 2 2", detailBudgets["high"], assetBudget{2, 10, 4, 0}},
		{"auto 3 1", assetBudget{4, 9, 7, 12}, assetBudget{2, 14, 5, 0}},
		{"auto 4 4", detailBudgets["max"], assetBudget{3, 18, 6, 0}},
		{"auto 40 40", detailBudgets["max"], sceneBudgets["max"]},
		{"high", detailBudgets["high"], sceneBudgets["high"]},
		{"off", assetBudget{}, assetBudget{}},
	} {
		if game, scene := budgetFor(false, c.detail), budgetFor(true, c.detail); game != c.game || scene != c.scene {
			t.Errorf("%q: a game %v, a scene %v", c.detail, game, scene)
		}
	}
	for _, s := range []string{"make a game all in code", "A castle, built entirely in code please", "code only: a clock", "just code, no libraries", "A forest without 3D models.", "a shooter, no 3D models!", "a shooter with no assets",
		"Don’t make any 3D models", "do not use generated assets for this", "no need for extra 3d models"} {
		if !wantsNoneMade(s) {
			t.Errorf("%q wants nothing made", s)
		}
	}
	for _, s := range []string{"make a shooter game", "a castle full of 3D models", "There are no 3D models in it yet: make some", "write clean code", "fix the bug in the code", "use only the assets I attached", "no more than three models are too big",
		"a site about fashion models", "The page shows no assets I made", ""} {
		if wantsNoneMade(s) {
			t.Errorf("%q was taken to want nothing made", s)
		}
	}
}
