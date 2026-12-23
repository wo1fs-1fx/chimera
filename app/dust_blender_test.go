//go:build darwin

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Dust's Head with the real Blender and the real Sand3D, on programs written by hand as Dust writes them
// (testdata/dust): built through the app in the Head's sandbox, on the processor. Only the model is a stand-in.
// CHIMERA_TEST_SAND3D names a folder that Sand3D 1.7.0's archive was unpacked into (its src/ holds sand3d/);
// CHIMERA_TEST_BLENDER picks a Blender.

// realDust is dustApp with those two in the place of the stand-ins.
func realDust(t *testing.T) (*App, *dustBench) {
	t.Helper()
	sand3d := os.Getenv("CHIMERA_TEST_SAND3D")
	if sand3d == "" {
		t.Skip("needs the real Sand3D: CHIMERA_TEST_SAND3D=<its unpacked archive>")
	}
	blender := testBlender(t)
	a, b := dustApp(t)
	place := filepath.Join(b.home, "chimera-tools", "dust-3d", "sand3d")
	if err := os.RemoveAll(place); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(place, os.DirFS(sand3d)); err != nil {
		t.Fatal(err)
	}
	dustTools(t, a, blender, b.py)
	return a, b
}

// program has the stand-in server answer with one of testdata/dust's programs, else with this text.
func (b *dustBench) program(names ...string) {
	b.t.Helper()
	var then []string
	for _, n := range names {
		if fileExists(filepath.Join("testdata", "dust", n+".py")) {
			n = readTestdata(b.t, "dust/"+n+".py")
		}
		text, _ := json.Marshal(n)
		then = append(then, `{"text": `+string(text)+`}`)
	}
	conf := fmt.Sprintf(`{"log": %q, "load": 0.1, "keep": %q, "answers": [{"then": [%s]}]}`, filepath.Join(b.root, "server.jsonl"), b.root, strings.Join(then, ", "))
	if err := os.WriteFile(filepath.Join(b.home, "chimera-tools", "dust-3d", "llama.cpp", "standin.json"), []byte(conf), 0o644); err != nil {
		b.t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(b.root, "server.jsonl"))
}

// glbFacts is what a GLB's own JSON says: its named nodes, and its size with every node in its place.
func glbFacts(t *testing.T, b []byte) (names []string, size [3]float64, triangles int) {
	t.Helper()
	type node struct {
		Name        string
		Mesh        *int
		Children    []int
		Translation []float64
		Rotation    []float64
		Scale       []float64
	}
	var doc struct {
		Scene  int
		Scenes []struct{ Nodes []int }
		Nodes  []node
		Meshes []struct {
			Primitives []struct {
				Indices, Material int
				Attributes        map[string]int
			}
		}
		Accessors []struct {
			Count    int
			Min, Max []float64
		}
	}
	if len(b) < 20 || string(b[:4]) != "glTF" {
		t.Fatalf("not a GLB: %d bytes", len(b))
	}
	n := int(b[12]) | int(b[13])<<8 | int(b[14])<<16 | int(b[15])<<24
	if err := json.Unmarshal(b[20:20+n], &doc); err != nil {
		t.Fatal(err)
	}
	lo, hi := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}, [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	var walk func(i int, at func([3]float64) [3]float64)
	walk = func(i int, at func([3]float64) [3]float64) {
		nd := doc.Nodes[i]
		tr, q, sc := []float64{0, 0, 0}, []float64{0, 0, 0, 1}, []float64{1, 1, 1}
		if nd.Translation != nil {
			tr = nd.Translation
		}
		if nd.Rotation != nil {
			q = nd.Rotation
		}
		if nd.Scale != nil {
			sc = nd.Scale
		}
		here := func(p [3]float64) [3]float64 {
			x, y, z := p[0]*sc[0], p[1]*sc[1], p[2]*sc[2]
			qx, qy, qz, qw := q[0], q[1], q[2], q[3]
			tx, ty, tz := 2*(qy*z-qz*y), 2*(qz*x-qx*z), 2*(qx*y-qy*x)
			return at([3]float64{x + qw*tx + qy*tz - qz*ty + tr[0], y + qw*ty + qz*tx - qx*tz + tr[1], z + qw*tz + qx*ty - qy*tx + tr[2]})
		}
		names = append(names, nd.Name)
		if nd.Mesh != nil {
			for _, p := range doc.Meshes[*nd.Mesh].Primitives {
				pos := doc.Accessors[p.Attributes["POSITION"]]
				triangles += doc.Accessors[p.Indices].Count / 3
				for c := range 8 {
					var v [3]float64
					for k := range 3 {
						if v[k] = pos.Min[k]; c>>k&1 == 1 {
							v[k] = pos.Max[k]
						}
					}
					v = here(v)
					for k := range 3 {
						lo[k], hi[k] = min(lo[k], v[k]), max(hi[k], v[k])
					}
				}
			}
		}
		for _, c := range nd.Children {
			walk(c, here)
		}
	}
	for _, i := range doc.Scenes[doc.Scene].Nodes {
		walk(i, func(p [3]float64) [3]float64 { return p })
	}
	for k := range 3 {
		size[k] = hi[k] - lo[k]
	}
	return names, size, triangles
}

func TestRealBlenderBuildsWhatDustWrites(t *testing.T) {
	a, b := realDust(t)
	for _, c := range []struct {
		program, words, file string
		parts                []string
		size                 [3]float64 // metres, y up as glTF has it
		least                int        // triangles
	}{
		{"chair", "a low-poly wooden chair", "low-poly-wooden-chair", []string{"seat", "leg", "rail_cross"}, [3]float64{0.44, 0.862, 0.473}, 1000},
		{"tractor", "a red toy tractor", "red-toy-tractor", []string{"tyre", "chimney", "steering_wheel"}, [3]float64{0.193, 0.136, 0.122}, 5000},
		{"lighthouse", "a lighthouse on a rock", "lighthouse-rock", []string{"rock", "lamp", "door"}, [3]float64{8.14, 13.65, 7.15}, 5000},
		{"mug", "a mug", "mug", []string{"body"}, [3]float64{0.121, 0.096, 0.084}, 3000},
	} {
		b.program(c.program)
		res := a.runPlugin(context.Background(), "s", dustHead, dustAsk(c.words), nil)
		if !res.OK || len(res.Files) != 3 {
			t.Errorf("%s: %+v", c.program, res)
			continue
		}
		names, size, triangles := glbFacts(t, res.Files[0].Data)
		if res.Files[0].Name != c.file+".glb" || triangles < c.least || !strings.Contains(res.Summary, "Dust 9B wrote a Sand3D program of") || strings.Contains(res.Summary, "don't touch") {
			t.Errorf("%s: %s, %d triangles: %s", c.program, res.Files[0].Name, triangles, res.Summary)
		}
		for k := range 3 {
			if math.Abs(size[k]-c.size[k]) > 0.03*c.size[k] {
				t.Errorf("%s is %.3f m, want %v", c.program, size, c.size)
				break
			}
		}
		for _, p := range c.parts {
			if !strings.Contains(strings.Join(names, " "), p) {
				t.Errorf("%s has no part called %s: %v", c.program, p, names)
			}
		}
		// The preview shows something: part of it covered, part of it see-through, more than one tone.
		im, err := png.Decode(bytes.NewReader(res.Files[1].Data))
		if err != nil {
			t.Errorf("%s: its preview: %v", c.program, err)
			continue
		}
		solid, tones := 0, map[uint32]bool{}
		for y := im.Bounds().Min.Y; y < im.Bounds().Max.Y; y += 8 {
			for x := im.Bounds().Min.X; x < im.Bounds().Max.X; x += 8 {
				if r, g, bl, al := im.At(x, y).RGBA(); al > 0xf000 {
					solid++
					tones[r>>13<<6|g>>13<<3|bl>>13] = true
				}
			}
		}
		if all := im.Bounds().Dx() * im.Bounds().Dy() / 64; im.Bounds().Dx() != 768 || solid < all/20 || solid > all*9/10 || len(tones) < 3 {
			t.Errorf("%s: its preview is %v with %d of %d places filled, in %d tones", c.program, im.Bounds(), solid, all, len(tones))
		}
		if keep := os.Getenv("CHIMERA_TEST_KEEP"); keep != "" {
			for _, f := range res.Files {
				_ = os.WriteFile(filepath.Join(keep, f.Name), f.Data, 0o644)
			}
		}
	}

	// A program Sand3D refuses is written again, with Sand3D's own reason and the line it's about; a model whose wheels hang
	// in the air is written again too; one that isn't Python is.
	b.program("tractor_wont", "tractor_apart", "tractor")
	res := a.runPlugin(context.Background(), "s", dustHead, dustAsk("a red toy tractor"), nil)
	for _, want := range []string{"Dust wrote it 3 times (try 1 didn't build (ValueError: fillet: 6 on the edges 'top' of 'hood'", ", on its line 33); try 2 came out in 3 pieces that don't touch", "the model here is from try 3."} {
		if !res.OK || !strings.Contains(res.Summary, want) {
			t.Errorf("it doesn't say %q: %+v", want, res.Summary+res.Error)
		}
	}
	b.program("import sand3d as s3d\n\ndef stool(:\n    pass\n", "import sys\nsys.exit(0)\n", "import sand3d as s3d\nx = 1\n")
	res = a.runPlugin(context.Background(), "s", dustHead, dustAsk("a stool"), nil)
	for _, want := range []string{"try 1 didn't build (SyntaxError: ", "try 2 didn't build (SystemExit: 0, on its line 2)", "try 3 didn't build (the program built nothing to see (no mesh with any vertices))"} {
		if res.OK || !strings.Contains(res.Error, want) {
			t.Errorf("it doesn't say %q: %+v", want, res.Error)
		}
	}
	// One that calls its own function, saves its own files and returns nothing: the whole of what it built comes back. Its two
	// boxes are a millimetre apart, which is near enough to count as one piece.
	b.program("import os\nimport sand3d as s3d\n\ndef pair():\n    s3d.box(\"left\", 100, 100, 50)\n    s3d.at(s3d.box(\"right\", 100, 100, 50), x=101)\n\npair()\nopen(os.path.join(os.environ[\"CHIMERA_OUT\"], \"extra.txt\"), \"w\").write(\"x\")\n")
	res = a.runPlugin(context.Background(), "s", dustHead, dustAsk("a double box"), nil)
	if !res.OK || len(res.Files) != 3 || strings.Contains(res.Summary, "pieces") {
		t.Fatalf("%+v", res)
	}
	if names, size, _ := glbFacts(t, res.Files[0].Data); !strings.Contains(strings.Join(names, " "), "left") || !strings.Contains(strings.Join(names, " "), "right") || math.Abs(size[0]-0.201) > 0.0005 {
		t.Errorf("both boxes: %v %v", names, size)
	}
}

// Pictures as people have them reach Dust as its card fits them: upright, on white, small, in their own colours.
func TestRealBlenderFitsPicturesForDust(t *testing.T) {
	a, b := realDust(t)
	red, blue, green, yellow := color.NRGBA{200, 30, 30, 255}, color.NRGBA{30, 40, 190, 255}, color.NRGBA{30, 150, 40, 255}, color.NRGBA{220, 200, 40, 255}
	quarters := func(w, h int) image.Image { // red and blue above, green and yellow below
		im := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				im.SetNRGBA(x, y, [2][2]color.NRGBA{{red, blue}, {green, yellow}}[y*2/h][x*2/w])
			}
		}
		return im
	}
	jpg := func(im image.Image, turn int) []byte {
		var out bytes.Buffer
		if err := jpeg.Encode(&out, im, &jpeg.Options{Quality: 95}); err != nil {
			t.Fatal(err)
		}
		return append(append(append([]byte{}, out.Bytes()[:2]...), vmcExifTurn(turn)...), out.Bytes()[2:]...)
	}
	see := image.NewNRGBA(image.Rect(0, 0, 96, 64)) // see-through but for its middle
	for y := 16; y < 48; y++ {
		for x := 32; x < 64; x++ {
			see.SetNRGBA(x, y, red)
		}
	}
	var clear bytes.Buffer
	if err := png.Encode(&clear, see); err != nil {
		t.Fatal(err)
	}
	near := func(c color.Color, want color.NRGBA) bool {
		r, g, bl, _ := c.RGBA()
		d := func(a uint32, b uint8) float64 { return math.Abs(float64(a>>8) - float64(b)) }
		return d(r, want.R) < 14 && d(g, want.G) < 14 && d(bl, want.B) < 14
	}
	white := color.NRGBA{255, 255, 255, 255}
	for _, c := range []struct {
		name string
		data []byte
		w, h int
		at   map[[2]int]color.NRGBA
	}{
		{"photo.jpg", jpg(quarters(1200, 800), 1), 608, 416, map[[2]int]color.NRGBA{{40, 40}: red, {560, 40}: blue, {40, 370}: green, {560, 370}: yellow}},
		{"turned.jpg", jpg(quarters(1200, 800), 6), 416, 608, map[[2]int]color.NRGBA{{40, 40}: green, {370, 40}: red, {40, 560}: yellow, {370, 560}: blue}}, // its left is up
		{"cut out.png", clear.Bytes(), 96, 64, map[[2]int]color.NRGBA{{4, 4}: white, {48, 32}: red, {90, 60}: white}},
	} {
		b.program("mug")
		in, _ := json.Marshal(map[string]any{"request": "", "options": map[string]any{}, "image": map[string]string{"name": c.name, "data_base64": base64.StdEncoding.EncodeToString(c.data)}})
		if res := a.runPlugin(context.Background(), "s", dustHead, in, nil); !res.OK {
			t.Errorf("%s: %+v", c.name, res)
			continue
		}
		raw, err := os.ReadFile(filepath.Join(b.root, "shown.png"))
		if err != nil {
			t.Fatal(err)
		}
		im, err := png.Decode(bytes.NewReader(raw))
		if err != nil || im.Bounds().Dx() != c.w || im.Bounds().Dy() != c.h {
			t.Errorf("%s: Dust was shown %v (%v), want %d x %d", c.name, im.Bounds(), err, c.w, c.h)
			continue
		}
		for p, want := range c.at {
			if got := im.At(p[0], p[1]); !near(got, want) {
				t.Errorf("%s: at %v it's %v, want %v", c.name, p, got, want)
			}
		}
	}
}
