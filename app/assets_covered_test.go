package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// aRound is a run of orders with stand-ins for the tools, which note what they're asked.
type aRound struct {
	t    *testing.T
	mu   sync.Mutex
	asks map[string][]string // by tool: its words, and its options
	got  map[string][]byte   // by thing: the picture its 3D tool got
	jobs map[string][]finishJob
	said []string
	fail map[string]bool // tools that fail
	mesh []byte
	pic  []byte
	slow map[string]time.Duration
}

func newRound(t *testing.T) *aRound {
	return &aRound{t: t, asks: map[string][]string{}, got: map[string][]byte{}, jobs: map[string][]finishJob{}, fail: map[string]bool{}, slow: map[string]time.Duration{},
		mesh: testMesh(t, []testPart{{tris: ball(vec3{0, 1, 0}, 1, 12)}}, false), pic: propPicture(t)}
}

// start is the run, with a picture tool and one for materials here, and a 3D tool that paints well on another computer.
func (r *aRound) start() *assetRun {
	return &assetRun{
		makers: []assetMaker{{Name: "Studio", Image: "pictures", Surface: "materials"}, {Device: "fx4", Name: "FX4", Mesh: "shapes", Paints: true}},
		run: func(ctx context.Context, m assetMaker, head string, input []byte, _ func(string, float64)) ([]StepFile, string, error) {
			var in struct {
				Request string
				Options json.RawMessage
				Image   struct {
					Name string
					Data string `json:"data_base64"`
				}
			}
			json.Unmarshal(input, &in)
			r.mu.Lock()
			said := in.Request
			if head == "shapes" {
				said = strings.TrimSuffix(in.Image.Name, ".png") + " " + string(in.Options)
				r.got[strings.TrimSuffix(in.Image.Name, ".png")], _ = base64.StdEncoding.DecodeString(in.Image.Data)
			}
			r.asks[head] = append(r.asks[head], said)
			fail, wait := r.fail[head], r.slow[head]
			r.mu.Unlock()
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return nil, "", ctx.Err()
			}
			if fail {
				return nil, "", errors.New("it broke")
			}
			switch head {
			case "shapes":
				return []StepFile{{Name: "m.glb", Data: r.mesh}}, "", nil
			case "materials":
				c := testCoat(r.t, color.NRGBA{220, 218, 214, 255}, false)
				img, _, _ := image.Decode(strings.NewReader(string(c.Colour)))
				colour, _ := encodePNG(img)
				return []StepFile{{Name: "x-basecolor.png", Data: colour}, {Name: "x-normal.png", Data: c.Relief}}, "", nil
			}
			return []StepFile{{Name: "p.png", Data: r.pic}}, "", nil
		},
		finish: func(_ context.Context, mesh, _ []byte, job finishJob, _ func(string)) ([]byte, finishFacts, error) {
			r.mu.Lock()
			r.jobs[job.Kind+" "+fmtMetres(job.Size)] = append(r.jobs[job.Kind+" "+fmtMetres(job.Size)], job)
			r.mu.Unlock()
			return mesh, finishFacts{Size: [3]float64{1, 1, 1}, Triangles: 10, Outline: .9}, nil
		},
		progress: func(s string, _ float64) { r.mu.Lock(); r.said = append(r.said, s); r.mu.Unlock() },
	}
}

func (r *aRound) make(run *assetRun, asks ...assetAsk) map[string]*assetJob {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out := map[string]*assetJob{}
	for _, j := range run.Make(ctx, asks) {
		out[j.made.Name] = j
	}
	if ctx.Err() != nil {
		r.t.Fatal("it never ended")
	}
	if len(out) != len(asks) {
		r.t.Fatalf("%d things asked for, %d came", len(asks), len(out))
	}
	return out
}

// Two things of white marble get their bare shapes from the 3D tool and one real marble between them, made once; a crate
// with iron bands keeps the paint of the 3D tool. The next time the marble is there.
func TestAStatueOfMarbleGetsRealMarble(t *testing.T) {
	r := newRound(t)
	run := r.start()
	var kept []assetMade
	var stuff itsStuff
	run.keepCoat = func(s itsStuff, m assetMade) { r.mu.Lock(); kept, stuff = append(kept, m), s; r.mu.Unlock() }
	made := r.make(run, assetAsk{Name: "statue", Kind: kindObject, Look: "a statue of white marble", Size: 2}, assetAsk{Name: "column", Kind: kindObject, Look: "a tall white marble column", Size: 4},
		assetAsk{Name: "crate", Kind: kindObject, Look: "a wooden crate with iron bands", Size: 1})
	for name, of := range map[string]string{"statue": "white marble", "column": "white marble", "crate": ""} {
		if j := made[name]; j.err != nil || j.made.Of != of || coveredWith(j.made.Data) != of || j.made.Warning != "" {
			t.Errorf("the %s: %v, of %q, its file says %q, %q", name, j.err, j.made.Of, coveredWith(j.made.Data), j.made.Warning)
		}
	}
	slices.Sort(r.asks["shapes"])
	if got := strings.Join(r.asks["shapes"], "\n"); got != "column {\"faces\":48000,\"texture\":false}\ncrate {\"faces\":20000,\"texture\":true}\nstatue {\"faces\":48000,\"texture\":false}" {
		t.Errorf("the 3D tool was asked for\n%s", got)
	}
	if got := r.asks["materials"]; len(got) != 1 || got[0] != surfaceWords(assetAsk{Look: stuffNamed("white marble").surfaceAsked()}) {
		t.Errorf("the tool for materials was asked for %q", got)
	}
	for _, w := range r.asks["pictures"] {
		if marble := strings.Contains(w, "marble"); marble != strings.Contains(w, ", every part of it made of the same white marble") {
			t.Errorf("drawn from %q", w)
		}
	}
	if j := r.jobs["object 2"]; len(j) != 1 || !j[0].Bare || j[0].Own != 0 || j[0].Triangles != 24000 || !j[0].Front {
		t.Errorf("the statue was finished with %+v", j)
	}
	if j := r.jobs["object 1"]; len(j) != 1 || j[0].Bare || j[0].Own != 20000 {
		t.Errorf("the crate was finished with %+v", j)
	}
	for _, s := range r.said {
		if strings.HasPrefix(s, "Making") && !strings.HasPrefix(s, "Making 3 assets") {
			t.Errorf("the marble is counted as a thing: %q", s)
		}
	}
	time.Sleep(50 * time.Millisecond)
	r.mu.Lock()
	if len(kept) != 1 || stuff.words != "white marble" || len(kept[0].Also) != 2 || kept[0].Kind != kindWall {
		t.Errorf("kept %d materials, %q", len(kept), stuff.words)
	}
	r.mu.Unlock()
	if s := assetLine(made["statue"].made); !strings.Contains(s, "Its surface is real white marble, with relief and gloss.") {
		t.Errorf("a game is told: %s", s)
	}

	again := newRound(t)
	run = again.start()
	c := testCoat(t, color.NRGBA{220, 218, 214, 255}, false)
	run.coatKept = func(s itsStuff) (coat, bool) { return c, s.key() == stuffNamed("white marble").key() }
	made = again.make(run, assetAsk{Name: "bust", Kind: kindObject, Look: "a bust of white marble", Size: 1})
	if j := made["bust"]; j.err != nil || j.made.Of != "white marble" || len(again.asks["materials"]) != 0 {
		t.Errorf("with the marble there: %v, of %q, %d made", j.err, j.made.Of, len(again.asks["materials"]))
	}
}

// Where no material can be made, a thing gets the paint of its 3D tool after all when that's known in time, and else it's
// painted from its picture, as it was before there were any; and that's said.
func TestWithoutAMaterialAThingIsPainted(t *testing.T) {
	for _, late := range []bool{false, true} {
		r := newRound(t)
		run := r.start()
		r.fail["materials"] = true
		if late {
			r.slow["materials"], r.slow["shapes"] = 200*time.Millisecond, 50*time.Millisecond
		} else {
			r.slow["shapes"], r.slow["pictures"] = 50*time.Millisecond, 100*time.Millisecond
		}
		was := run.run
		run.run = func(ctx context.Context, m assetMaker, head string, input []byte, p func(string, float64)) ([]StepFile, string, error) {
			if head == "pictures" && strings.Contains(string(input), "the surface fills the whole picture") {
				return nil, "", errors.New("nor can this one")
			}
			return was(ctx, m, head, input, p)
		}
		run.makers = append(run.makers, assetMaker{Device: "fx1", Name: "FX1", Image: "pictures"}) // so that the picture needn't wait for the material
		j := r.make(run, assetAsk{Name: "gate", Kind: kindObject, Look: "an iron gate", Size: 3})["gate"]
		asked, f := strings.Join(r.asks["shapes"], " "), r.jobs["object 3"]
		if j.err != nil || j.made.Of != "" || len(f) != 1 || f[0].Bare || !f[0].Front || strings.Contains(asked, `"texture":false`) != late || (f[0].Own == 0) != late ||
			strings.Contains(j.made.Warning, "no iron could be made for it, so it's painted from its picture") != late {
			t.Errorf("late %v: %v, of %q: %q; its 3D tool was asked for %s, finished with %+v", late, j.err, j.made.Of, j.made.Warning, asked, f)
		}
	}

	// A shape that a material can't be laid on is painted as well.
	r := newRound(t)
	r.mesh = append([]byte("glTF"), make([]byte, 40)...)
	made := r.make(r.start(), assetAsk{Name: "gate", Kind: kindObject, Look: "an iron gate", Size: 3})
	if f := r.jobs["object 3"]; made["gate"].err != nil || len(f) != 2 || !f[0].Bare || f[1].Bare {
		t.Errorf("one that can't be covered: %v, finished with %+v", made["gate"].err, f)
	}
}

// A thing whose paint came as a patchwork gets the material its words name, or what a model that sees says it's of; one
// that's of several stuffs keeps it, with a word.
func TestAPatchworkGetsAMaterial(t *testing.T) {
	quilt := paintedBall(t, func(_ vec3, n int) color.NRGBA {
		return color.NRGBA{uint8(n * 97), uint8(n * 57), uint8(n * 31), 255}
	})
	if !quilted(quilt) {
		t.Fatal("that's no patchwork")
	}
	r := newRound(t)
	r.mesh = quilt
	run := r.start()
	looks := 0
	run.stuffSeen = func(_ context.Context, cut []byte) (itsStuff, bool) {
		looks++
		return stuffNamed("grey granite"), len(cut) > 0
	}
	made := r.make(run, assetAsk{Name: "gate", Kind: kindObject, Look: "a stone gate covered in signs", Size: 5}, assetAsk{Name: "arch", Kind: kindObject, Look: "an old arch", Size: 4})
	if a, b := made["gate"].made, made["arch"].made; a.Of != "stone" || b.Of != "grey granite" || a.Warning+b.Warning != "" || looks != 1 {
		t.Errorf("the gate is of %q (%s), the arch of %q (%s), after %d looks", a.Of, a.Warning, b.Of, b.Warning, looks)
	}
	if f := r.jobs["object 5"]; len(f) != 1 || !f[0].Bare {
		t.Errorf("the gate was finished with %+v", f)
	}
	slices.Sort(r.asks["shapes"])
	if got := r.asks["shapes"]; len(got) != 2 || !strings.Contains(got[1], `"texture":true`) { // its words didn't promise that it's all stone
		t.Errorf("asked for %q", got)
	}

	r = newRound(t)
	r.mesh = quilt
	run = r.start()
	run.stuffSeen = func(context.Context, []byte) (itsStuff, bool) { return itsStuff{}, false }
	if m := r.make(run, assetAsk{Name: "stall", Kind: kindObject, Look: "a market stall", Size: 2})["stall"].made; m.Of != "" || !strings.Contains(m.Warning, "a patchwork") || len(r.asks["materials"]) != 0 {
		t.Errorf("a stall: of %q, %q", m.Of, m.Warning)
	}
}

// A material isn't waited for once nothing wants it: a statue whose shape can't be made is over at once.
func TestNobodyWaitsForAMaterialNobodyWants(t *testing.T) {
	r := newRound(t)
	r.fail["shapes"], r.slow["materials"] = true, 15*time.Second
	t0 := time.Now()
	made := r.make(r.start(), assetAsk{Name: "statue", Kind: kindObject, Look: "a statue of white marble", Size: 2})
	if made["statue"].err == nil || time.Since(t0) > 5*time.Second {
		t.Errorf("%v after %s", made["statue"].err, time.Since(t0))
	}
}

// A drawing before a grey that goes from light to dark is cut out by macOS where it can, and the 3D tool gets the thing
// alone; one on an even backdrop goes as it was drawn.
func TestADrawingIsLiftedOffAnUnevenBackdrop(t *testing.T) {
	uneven := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	for y := range 200 {
		for x := range 200 {
			c := color.NRGBA{uint8(40 + y), uint8(40 + y), uint8(42 + y), 255}
			if x > 60 && x < 140 && y > 50 && y < 180 {
				c = color.NRGBA{200, 60, 40, 255}
			}
			uneven.SetNRGBA(x, y, c)
		}
	}
	pic, _ := encodePNG(uneven)
	alone := propPicture(t)
	clear := image.NewNRGBA(image.Rect(0, 0, 80, 130))
	for i := range clear.Pix {
		clear.Pix[i] = 255
	}
	for _, even := range []bool{false, true} {
		r := newRound(t)
		if !even {
			r.pic = pic
		}
		run := r.start()
		lifts := 0
		run.lift = func(_ context.Context, data []byte) (aLift, error) {
			lifts++
			return aLift{plain: alone, clear: clear, sure: .9}, nil
		}
		var cut []byte
		was := run.finish
		run.finish = func(ctx context.Context, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
			cut = photo
			return was(ctx, mesh, photo, job, line)
		}
		j := r.make(run, assetAsk{Name: "crate", Kind: kindObject, Look: "a red crate", Size: 1})["crate"]
		size, _, _ := image.DecodeConfig(strings.NewReader(string(cut)))
		if j.err != nil || (lifts == 1) == even || string(r.got["crate"]) != string(alone) || !even && (size.Width != 80 || size.Height != 130) || string(j.made.Picture) != string(r.pic) {
			t.Errorf("even %v: %v, lifted %d times, painted from %d x %d", even, j.err, lifts, size.Width, size.Height)
		}
	}
	// macOS isn't sure of it: it's cut out by its colour, as before
	r := newRound(t)
	r.pic = pic
	run := r.start()
	run.lift = func(context.Context, []byte) (aLift, error) { return aLift{sure: .4}, errUnsure }
	if j := r.make(run, assetAsk{Name: "crate", Kind: kindObject, Look: "a red crate", Size: 1})["crate"]; j.err != nil || string(r.got["crate"]) != string(pic) {
		t.Errorf("unsure: %v", j.err)
	}
}

// A shape that's there before its material waits for that, and says so.
func TestAShapeWaitsForItsMaterial(t *testing.T) {
	r := newRound(t)
	r.slow["materials"] = 700 * time.Millisecond
	run := r.start()
	waited := make(chan bool)
	over := make(chan struct{})
	go func() {
		seen := false
		for {
			select {
			case <-over:
				waited <- seen
				return
			case <-time.After(5 * time.Millisecond):
				for _, s := range run.States() {
					seen = seen || s.Step == "coat"
				}
			}
		}
	}()
	j := r.make(run, assetAsk{Name: "statue", Kind: kindObject, Look: "a statue of white marble", Size: 2})["statue"]
	close(over)
	if j.err != nil || j.made.Of != "white marble" || coveredWith(j.made.Data) != "white marble" || j.made.Warning != "" {
		t.Errorf("%v, of %q, %q", j.err, j.made.Of, j.made.Warning)
	}
	if done := r.jobs["object 2"]; len(done) != 1 || !done[0].Bare {
		t.Errorf("it was finished with %+v", done)
	}
	if !<-waited {
		t.Error("nobody was told that it waits for its material")
	}
}

// The shelf knows a material again however it's asked for, and gives a thing back with the material it has.
func TestTheShelfKeepsMaterials(t *testing.T) {
	a := &App{shelf: newShelf(t.TempDir())}
	if a.hasCoats() {
		t.Error("an empty shelf has materials")
	}
	c := testCoat(t, color.NRGBA{220, 218, 214, 255}, false)
	s := stuffNamed("white marble")
	a.keepCoat(s, assetMade{assetAsk: assetAsk{Name: "white marble", Kind: kindWall, Look: s.surfaceAsked(), Size: 2.2}, Data: c.Colour, MIME: "image/jpeg", Also: []assetFile{{reliefEnd, c.Relief}, {roughEnd, c.Rough}}, Facts: assetFacts{Every: .5}})
	if _, err := a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "slabs", Kind: kindGround, Look: "white marble slabs"}, Data: c.Colour, MIME: "image/jpeg"}); err != nil {
		t.Fatal(err)
	}
	k, ok := a.shelfCoat(stuffNamed("marble, white"))
	if !ok || string(k.Colour) != string(c.Colour) || string(k.Relief) != string(c.Relief) || k.Every != 1.1 || k.Name != "marble, white" || !a.hasCoats() {
		t.Errorf("there: %v, %q, %v m", ok, k.Name, k.Every)
	}
	if k, ok = a.shelfCoat(stuffNamed("marble")); !ok || k.Name != "marble" { // asked for by its name alone, it's the usual one
		t.Errorf("marble alone: %v, %q", ok, k.Name)
	}
	for _, other := range []string{"black marble", "marble with green veins", "white marble slabs"} {
		if _, ok := a.shelfCoat(stuffNamed(other)); ok {
			t.Errorf("%s was found", other)
		}
	}
	it, _ := a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "statue", Kind: kindObject, Look: "a statue"}, Data: testMesh(t, []testPart{{tris: slab(vec3{}, vec3{1, 1, 1})}}, false), MIME: "model/gltf-binary", Of: "white marble"})
	data, thumb, err := a.shelf.Use(it)
	if err != nil {
		t.Fatal(err)
	}
	if m, err := offShelf(assetAsk{Name: "s", Kind: kindObject}, it, data, thumb); err != nil || m.Of != "white marble" {
		t.Errorf("off the shelf it's of %q: %v", m.Of, err)
	}
}

// Real Blender: of a thing that's to be covered it leaves the shape alone, sized and set on the ground, with its face to the
// front as the tool gave it, though its outline is the same from behind; whatever paint it came with is off. A material goes
// on that, and the curves are round though Blender writes each face by itself.
func TestRealBlenderLeavesAShapeBare(t *testing.T) {
	blender := testBlender(t)
	shape := append(ball(vec3{0, 1, 0}, 1, 40), finer(slab(vec3{-.1, .9, .9}, vec3{.1, 1.1, 1.4}), 2)...) // a head with a nose
	outline := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	for y := range 200 {
		for x := range 200 {
			if dx, dy := x-100, y-100; dx*dx+dy*dy < 100*100 {
				outline.SetNRGBA(x, y, color.NRGBA{180, 180, 180, 255})
			}
		}
	}
	photo, _ := encodePNG(outline)
	for name, mesh := range map[string][]byte{"bare": withoutPaintOf(t, testMesh(t, []testPart{{tris: shape}}, false)), "painted": testMesh(t, []testPart{{tris: shape}}, false)} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		glb, facts, err := finishProp(ctx, blender, mesh, photo, finishJob{Kind: kindObject, Size: 3, Facing: "right", Triangles: 2000, Bare: true, Front: true}, nil)
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		js, _, _ := glbParts(glb)
		if s := string(js); strings.Contains(s, "TEXCOORD") || strings.Contains(s, "baseColorTexture") || facts.Own || facts.Triangles > 2000 || facts.Triangles < 1500 || facts.Size[2] != 3 {
			t.Errorf("%s: %d triangles, %v, own %v: %s", name, facts.Triangles, facts.Size, facts.Own, s[:min(len(s), 600)])
		}
		now, _, err := covered(glb, testCoat(t, color.NRGBA{220, 218, 214, 255}, false), true)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		parts, _ := cornersOf(t, now)
		var lo, hi float32
		foot := float32(9)
		soft := map[[3]float32]map[[3]float32]bool{}
		for _, c := range parts[0] {
			lo, hi, foot = min(lo, c.at[2]), max(hi, c.at[2]), min(foot, c.at[1])
			if soft[c.at] == nil {
				soft[c.at] = map[[3]float32]bool{}
			}
			soft[c.at][c.normal] = true
		}
		one := 0
		for _, n := range soft {
			if len(n) == 1 {
				one++
			}
		}
		if hi < -lo || foot < -0.001 || foot > 0.001 || one < len(soft)*3/4 {
			t.Errorf("%s: from %.2f to %.2f in depth, its foot at %.3f, %d of %d corners round", name, lo, hi, foot, one, len(soft))
		}
	}
}

func withoutPaintOf(t *testing.T, glb []byte) []byte {
	t.Helper()
	js, bin, _ := glbParts(glb)
	var doc map[string]any
	json.Unmarshal(js, &doc)
	for _, k := range []string{"materials", "textures", "images"} {
		delete(doc, k)
	}
	prim := doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)
	delete(prim, "material")
	delete(prim["attributes"].(map[string]any), "TEXCOORD_0")
	b, err := writeGLB(doc, bin)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A word in the material's place that names no stuff, two of them, or a thing's everyday name covers nothing.
func TestOnlyARealMaterialCoversAThing(t *testing.T) {
	for _, c := range []struct {
		look, material string
		sure           bool
	}{
		{"a sedan", "various", false}, {"a fridge", "mixed materials", false}, {"a street lamp", "none", false}, {"a bed", "wood, fabric", false}, {"a chest", "wood and iron", false}, {"a phone box", "painted metal", false},
		{"a rubber duck", "", false}, {"a china cabinet", "", false}, {"a tin soldier", "", false}, {"a leather sofa", "", false},
		{"a statue", "marble", true}, {"a gate", "rusty iron", true}, {"a statue of marble", "none", true}, {"a ball made of rubber", "", true}, {"a porcelain vase", "", true}, {"a clay pot", "", true},
	} {
		if s, sure, _ := coverFor(assetAsk{Name: "x", Kind: kindObject, Look: c.look, Material: c.material}); sure != c.sure {
			t.Errorf("%q of %q: certain %v, with %q", c.look, c.material, sure, s.words)
		}
	}
	for _, c := range []struct {
		asked, of string
		yes       bool
	}{{"marble", "white marble", true}, {"white marble", "marble, white", true}, {"marble", "black marble", false}, {"black marble", "white marble", false}, {"iron", "rusty iron", false}, {"marble", "", false}, {"marble", "white alabaster", false}, {"white marble", "marble", true}, {"grey marble", "marble", false}, {"dark iron", "iron", true}, {"rusty iron", "iron", false}, {"marble", "marble", true}} {
		if got := stuffNamed(c.asked).covers(c.of); got != c.yes {
			t.Errorf("%q asked for, %q there: %v", c.asked, c.of, got)
		}
	}
}

// The same thing in another material is another thing on the shelf, and lists say which is which; one from there is laid in
// the material it's asked for in, or its note says that it wasn't.
func TestTheShelfKnowsAThingsMaterial(t *testing.T) {
	a, _ := engineApp(t, nil)
	mesh := testMesh(t, []testPart{{tris: ball(vec3{0, 1, 0}, 1, 10)}}, false)
	for _, of := range []string{"white marble", "bronze", "bronze"} {
		a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "monk", Kind: kindObject, Look: "a statue of a monk", Size: 2}, Data: mesh, MIME: "model/gltf-binary", Of: of})
	}
	items := a.shelf.List()
	if len(items) != 2 || items[0].told(70) != "a statue of a monk (all of bronze)" {
		t.Fatalf("%+v", items)
	}
	c := testCoat(t, color.NRGBA{120, 70, 40, 255}, false)
	s := stuffNamed("rusty iron")
	m := assetMade{assetAsk: assetAsk{Name: "gate", Kind: kindObject, Look: "a gate"}, Data: mesh}
	if got := a.inMaterial(m, "rusty iron"); got.Of != "" || !strings.Contains(got.Warning, "couldn't be laid in rusty iron") {
		t.Errorf("with none kept: %q %q", got.Of, got.Warning)
	}
	a.keepCoat(s, assetMade{assetAsk: assetAsk{Name: "iron", Kind: kindWall, Look: s.surfaceAsked(), Size: 1.6}, Data: c.Colour, MIME: "image/jpeg", Also: []assetFile{{reliefEnd, c.Relief}, {roughEnd, c.Rough}}})
	if got := a.inMaterial(m, "rusty iron"); got.Of != "rusty iron" || coveredWith(got.Data) != "rusty iron" || got.Warning != "" {
		t.Errorf("with it kept: %q %q", got.Of, got.Warning)
	}
	if got := a.inMaterial(m, ""); got.Of != "" || got.Warning != "" {
		t.Errorf("not asked for: %q %q", got.Of, got.Warning)
	}
}

// A material that was called off is made after all when something else comes to need it.
func TestAMaterialThatWasCalledOffCanBeAskedForAgain(t *testing.T) {
	r := &assetRun{makers: []assetMaker{{Name: "Studio", Image: "pictures", Surface: "materials"}}}
	r.setup()
	r.mu.Lock()
	defer r.mu.Unlock()
	s := stuffNamed("sandstone")
	one, two := &assetJob{}, &assetJob{}
	r.open = 2
	r.coverLocked(one, s)
	r.failLocked(one, context.DeadlineExceeded)
	r.coverLocked(two, s)
	if !two.waitsForCoatLocked() || len(r.ready) != 1 || r.open != 2 {
		t.Errorf("waits %v, %d steps, %d open", two.waitsForCoatLocked(), len(r.ready), r.open)
	}
	// One whose files are there already is finished and kept: four minutes' work was thrown away a second before its end.
	made := two.covered.job
	made.made.Picture = []byte("x")
	r.failLocked(two, context.DeadlineExceeded)
	if made.done || r.open != 1 {
		t.Errorf("a material that was as good as made is called off: %v, %d open", made.done, r.open)
	}
}
