package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

type aBlock struct {
	from, to vec3
	colour   [3]float64
}

// blocks is a model of one piece made of boxes, each in its own colour, or (apart) a thing for each box.
func blocks(t *testing.T, apart bool, all ...aBlock) []byte {
	t.Helper()
	var bin bytes.Buffer
	var views, accessors, stuff, parts, meshes, nodes []any
	add := func(v any, count, comp int, typ string) int {
		start := bin.Len()
		binary.Write(&bin, binary.LittleEndian, v)
		views = append(views, map[string]any{"buffer": 0, "byteOffset": start, "byteLength": bin.Len() - start})
		accessors = append(accessors, map[string]any{"bufferView": len(views) - 1, "componentType": comp, "count": count, "type": typ})
		return len(accessors) - 1
	}
	for i, b := range all {
		var pos []float32
		for c := range 8 {
			for a := range 3 {
				pos = append(pos, float32(map[bool]float64{true: b.to[a], false: b.from[a]}[c>>a&1 == 1]))
			}
		}
		order := []uint32{0, 2, 1, 1, 2, 3, 4, 5, 6, 5, 7, 6, 0, 1, 4, 1, 5, 4, 2, 6, 3, 3, 6, 7, 0, 4, 2, 2, 4, 6, 1, 3, 5, 3, 7, 5}
		parts = append(parts, map[string]any{"attributes": map[string]int{"POSITION": add(pos, 8, 5126, "VEC3")}, "indices": add(order, len(order), 5125, "SCALAR"), "material": i})
		stuff = append(stuff, map[string]any{"pbrMetallicRoughness": map[string]any{"baseColorFactor": []float64{b.colour[0], b.colour[1], b.colour[2], 1}}})
		if apart {
			meshes, nodes = append(meshes, map[string]any{"primitives": parts[i:]}), append(nodes, map[string]any{"mesh": i})
		}
	}
	if !apart {
		meshes, nodes = []any{map[string]any{"primitives": parts}}, []any{map[string]any{"name": "thing", "mesh": 0}}
	}
	var top []int
	for i := range nodes {
		top = append(top, i)
	}
	return glbWith(t, map[string]any{"asset": map[string]any{"version": "2.0", "generator": "a test"}, "scene": 0, "scenes": []any{map[string]any{"name": "Scene", "nodes": top}},
		"nodes": nodes, "meshes": meshes, "materials": stuff, "bufferViews": views, "accessors": accessors, "buffers": []any{map[string]any{"byteLength": bin.Len()}}}, bin.Bytes())
}

var wood, cloth = [3]float64{.3, .15, .05}, [3]float64{.7, .05, .05}

func chairOf() []aBlock {
	all := []aBlock{{vec3{-.25, .42, -.25}, vec3{.25, .5, .25}, cloth}, {vec3{-.25, .5, -.25}, vec3{.25, 1.05, -.19}, wood}}
	for _, x := range []float64{-.25, .19} {
		for _, z := range []float64{-.25, .19} {
			all = append(all, aBlock{vec3{x, 0, z}, vec3{x + .06, .42, z + .06}, wood})
		}
	}
	return all
}

func chair(t *testing.T) []byte { return blocks(t, false, chairOf()...) }

// drawingOf is a picture a model could have been made from: cut out already, or before a plain wall.
func drawingOf(t *testing.T, glb []byte, wall bool) []byte {
	t.Helper()
	m, ok := readDrawn(glb)
	if !ok {
		t.Fatal("the test's own model can't be read")
	}
	img := m.draw(drawnView{35, 16}, 420, 420, .8, 2, false)
	if wall {
		on := image.NewNRGBA(img.Rect)
		draw.Draw(on, on.Rect, image.NewUniform(color.NRGBA{226, 227, 229, 255}), image.Point{}, draw.Src)
		draw.Draw(on, on.Rect, img, image.Point{}, draw.Over)
		img = on
	}
	b, err := encodePNG(img)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func sameShape3D(t *testing.T, a, b []byte) bool {
	t.Helper()
	m, ok := readDrawn(a)
	n, ok2 := readDrawn(b)
	return ok && ok2 && len(m.points) == len(n.points) && !slices.ContainsFunc(m.order, func(i uint32) bool { return howFar(m.points[i], n.points[i]) > 1e-5 })
}

// Its drawing says which way up a model goes. That it stands right the drawing says alone; before it's turned, a look has to
// agree, once; and with nothing that can look, the drawing has to be sure.
func TestAModelThatCameTheWrongWayUpIsTurnedByItsDrawing(t *testing.T) {
	right := chair(t)
	for _, wall := range []bool{false, true} {
		pic := drawingOf(t, right, wall)
		for way := range ups {
			came := turnedGLB(right, way)
			if (way == 0) != sameShape3D(t, came, right) {
				t.Fatalf("turned %d ways it isn't what it should be", way)
			}
			back := []int{0, 1, 3, 2, 5, 4}[way]
			says := []string{"", "It came upside down, so Chimera turned it."}[min(way, 1)]
			if way > 1 {
				says = "It came on its side, so Chimera turned it."
			}
			for _, c := range []struct {
				picks  []int
				turned bool
			}{{nil, true}, {[]int{back}, true}, {[]int{-1}, true}, {[]int{0}, false}} {
				s := &sees{t: t, glb: came, picks: c.picks}
				ask := s.ask
				if c.picks == nil {
					ask = nil
				}
				looks := len(c.picks)
				if way == 0 { // no look at all
					looks, c.turned = 0, false
				}
				out, note := standsRight(t.Context(), came, pic, ask)
				if !c.turned && (note != "" || !bytes.Equal(out, came)) || c.turned && (note != says || !sameShape3D(t, out, right)) || len(s.sheets) != looks {
					t.Errorf("way %d, before a wall %v, picks %v: %q after %d looks, right %v", way, wall, c.picks, note, len(s.sheets), sameShape3D(t, out, right))
				}
			}
		}
	}
}

// A drawing that's only somewhat like it needs a look beside it, however black the thing is.
func TestADrawingThatsLessAlikeNeedsALook(t *testing.T) {
	right := chair(t)
	bench := chairOf() // two fifths wider
	for i := range bench {
		for _, p := range []*vec3{&bench[i].from, &bench[i].to} {
			p[0] += math.Copysign(.1, p[0])
		}
	}
	pic, came := drawingOf(t, blocks(t, false, bench...), false), turnedGLB(right, 1)
	m, _ := readDrawn(came)
	cut, _ := cutDrawing(pic)
	if way, share := m.heldUp(cut); way != 1 || share < heldShape || share >= heldAlone {
		t.Fatalf("the test's drawing: way %d, %.2f of its shape", way, share)
	}
	if out, note := standsRight(t.Context(), came, pic, nil); note != "" || !bytes.Equal(out, came) {
		t.Errorf("turned with no look: %q", note)
	}
	s := &sees{t: t, glb: came, picks: []int{1}}
	if out, note := standsRight(t.Context(), came, pic, s.ask); note == "" || !sameShape3D(t, out, right) {
		t.Errorf("a look agreed: %q", note)
	}

	black := chairOf()
	for i := range black {
		black[i].colour = [3]float64{}
	}
	right = blocks(t, false, black...)
	if out, note := standsRight(t.Context(), turnedGLB(right, 1), drawingOf(t, right, false), nil); note == "" || !sameShape3D(t, out, right) {
		t.Errorf("a black one, cut out already: %q", note)
	}
}

// Before a wall and a floor there's no saying what's the thing.
func TestOnlyADrawingOnAPlainBackdropTells(t *testing.T) {
	plain := drawingOf(t, chair(t), true)
	if _, ok := cutDrawing(plain); !ok {
		t.Error("a plain wall")
	}
	src, err := png.Decode(bytes.NewReader(plain))
	if err != nil {
		t.Fatal(err)
	}
	room := image.NewNRGBA(src.Bounds())
	draw.Draw(room, room.Rect, src, image.Point{}, draw.Src)
	draw.Draw(room, image.Rect(0, 360, 420, 420), image.NewUniform(color.NRGBA{60, 90, 60, 255}), image.Point{}, draw.Src)
	b, err := encodePNG(room)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cutDrawing(b); ok {
		t.Error("a floor of another colour")
	}
}

// How sure the drawing has to be, from how alike a model is to it each way up.
func TestHowSureTheDrawingHasToBe(t *testing.T) {
	for _, c := range []struct {
		best, shape [6]float64
		way         int
	}{
		{[6]float64{.80, .70, .5, .5, .5, .5}, [6]float64{.7, .7}, 0}, {[6]float64{.80, .75, .5, .5, .5, .5}, [6]float64{.3, .7}, 0}, // however little it's like it
		{[6]float64{.80, .77, .5, .5, .5, .5}, [6]float64{.7, .7}, -1}, {[6]float64{.80, .80, .8, .8, .8, .8}, [6]float64{.7, .7}, -1},
		{[6]float64{.60, .75, .5, .5, .5, .5}, [6]float64{.7, .7}, 1}, {[6]float64{.60, .69, .5, .5, .5, .5}, [6]float64{.7, .7}, -1},
		{[6]float64{.60, .75, .5, .5, .5, .5}, [6]float64{.7, .55}, -1}, {[6]float64{.30, .4, .5, .78, .78, .5}, [6]float64{.7, .7, .7, .7, .7, .7}, -1}, // as much another way
		{[6]float64{.30, .4, .5, .6, .5, .75}, [6]float64{.7, .7, .7, .7, .7, .65}, 5},
	} {
		if way, share := mostAlike(c.best, c.shape); way != c.way || way >= 0 && share != c.shape[way] {
			t.Errorf("%v: %d, %.2f", c.best, way, share)
		}
	}
}

// A turned file is the file it was with a node more, which everything hangs from.
func TestATurnedModelKeepsEverythingElse(t *testing.T) {
	var was, now struct {
		Asset  map[string]any
		Scenes []struct {
			Name  string
			Nodes []int
		}
		Nodes     []map[string]any
		Materials []any
	}
	glb := blocks(t, true, chairOf()...)
	out := turnedGLB(glb, 1)
	for b, d := range map[*[]byte]any{&glb: &was, &out: &now} {
		if int(binary.LittleEndian.Uint32((*b)[8:])) != len(*b) {
			t.Error("its length is wrong")
		}
		if err := json.Unmarshal((*b)[20:20+binary.LittleEndian.Uint32((*b)[12:])], d); err != nil {
			t.Fatal(err)
		}
	}
	n := len(was.Nodes)
	if len(now.Nodes) != n+1 || !slices.Equal(now.Scenes[0].Nodes, []int{n}) || now.Scenes[0].Name != "Scene" || now.Asset["generator"] != "a test" || len(now.Materials) != len(was.Materials) ||
		len(now.Nodes[n]["children"].([]any)) != n {
		t.Errorf("%+v", now)
	}
	for name, b := range map[string][]byte{"nothing": nil, "words": []byte("glTF, but no more than these few words"), "half": glb[:len(glb)/3]} {
		if !bytes.Equal(turnedGLB(b, 1), b) {
			t.Errorf("%s was changed", name)
		}
	}
	if !bytes.Equal(turnedGLB(glb, 0), glb) || !bytes.Equal(turnedGLB(glb, 9), glb) {
		t.Error("no such way")
	}
}

// sees stands in for a model that sees: it finds the model's own positions on the sheet, and picks the one it's told to,
// the next of them each time it's asked.
type sees struct {
	t      *testing.T
	glb    []byte
	picks  []int
	sheets [][]byte
}

func (s *sees) ask(_ context.Context, sheet []byte) (int, bool) {
	s.t.Helper()
	s.sheets = append(s.sheets, sheet)
	if len(s.sheets) > len(s.picks) {
		s.t.Errorf("asked %d times", len(s.sheets))
		return 0, false
	}
	pick := s.picks[len(s.sheets)-1]
	if pick < 0 {
		return 0, false
	}
	all, err := jpeg.Decode(bytes.NewReader(sheet))
	if err != nil || all.Bounds().Dx() != 3*wayTile || all.Bounds().Dy() != 2*wayTile {
		s.t.Fatalf("no such sheet: %v", err)
	}
	m, _ := readDrawn(s.glb)
	want := m.turned(ups[pick]).draw(drawnView{30, 14}, wayTile-6, wayTile-6, 0.8, 1, true)
	best, at := math.Inf(1), 0
	for i := range 6 {
		off := 0.0
		for y := 60; y < wayTile-6; y += 5 { // under the letter
			for x := 0; x < wayTile-6; x += 5 {
				r, g, b, _ := all.At(i%3*wayTile+3+x, i/3*wayTile+3+y).RGBA()
				c := want.NRGBAAt(x, y)
				off += math.Abs(float64(r>>8)-float64(c.R)) + math.Abs(float64(g>>8)-float64(c.G)) + math.Abs(float64(b>>8)-float64(c.B))
			}
		}
		if off < best {
			best, at = off, i
		}
	}
	return at, true
}

func TestWhatTheDrawingDoesntTellAModelThatSeesDoes(t *testing.T) {
	right := chair(t)
	noise := image.NewNRGBA(image.Rect(0, 0, 200, 200)) // a drawing with no plain backdrop
	for i := range noise.Pix {
		noise.Pix[i] = uint8(i * i * 31 % 251)
		if i%4 == 3 {
			noise.Pix[i] = 255
		}
	}
	busy, _ := encodePNG(noise)
	ball := drawingOf(t, blocks(t, false, aBlock{vec3{-.3, 0, -.3}, vec3{.3, .6, .3}, cloth}), false) // and one of something else, alike from every side
	for name, pic := range map[string][]byte{"none": nil, "no picture": []byte("words"), "a busy one": busy, "of a cube": ball} {
		for came := range 2 {
			glb := turnedGLB(right, came)
			for _, c := range []struct {
				picks []int
				says  bool
			}{
				{[]int{0}, false},        // it stands right: asked once
				{[]int{1, 1, 1}, true},   // the same other way three times: said, and not turned
				{[]int{1, 1, 0}, false},  // a slip
				{[]int{1, 0}, false},     //
				{[]int{1, 2}, false},     // it can't make up its mind
				{[]int{1, 1, 3}, false},  //
				{[]int{1, 1, -1}, false}, // whoever looked is gone
				{[]int{-1}, false},       // nothing can look
			} {
				s := &sees{t: t, glb: glb, picks: c.picks}
				says := map[bool]string{true: "A look at it says it may be upside down: check before you turn it."}[c.says]
				if out, note := standsRight(t.Context(), glb, pic, s.ask); note != says || len(s.sheets) != len(c.picks) || !bytes.Equal(out, glb) {
					t.Errorf("drawing %s, came %d, picks %v: %q after %d looks", name, came, c.picks, note, len(s.sheets))
				}
				for i := 1; i < len(s.sheets); i++ {
					if bytes.Equal(s.sheets[i], s.sheets[i-1]) {
						t.Error("asked twice with the positions in the same order")
					}
				}
			}
			if testing.Short() {
				break
			}
		}
	}
	if out, note := standsRight(t.Context(), turnedGLB(right, 1), nil, nil); note != "" || !sameShape3D(t, out, turnedGLB(right, 1)) {
		t.Errorf("nothing can look: %q", note)
	}
}

func TestOnlyWhatHasARightWayUpIsAskedAbout(t *testing.T) {
	asked := false
	ask := func(context.Context, []byte) (int, bool) { asked = true; return 0, false }
	slant := func(glb []byte) []byte { // from corner to corner of its box: a sword drawn slantwise is as long and thin
		return changedGLB(t, glb, func(d map[string]any) {
			s, c := math.Sincos(math.Acos(1/math.Sqrt(3)) / 2)
			d["nodes"].([]any)[0].(map[string]any)["rotation"] = []float64{s / math.Sqrt2, 0, -s / math.Sqrt2, c}
		}, nil)
	}
	rod := blocks(t, false, aBlock{vec3{-.02, 0, -.02}, vec3{.02, 1.2, .02}, wood}, aBlock{vec3{-.08, .2, -.02}, vec3{.08, .24, .02}, cloth})
	for name, c := range map[string]struct {
		glb  []byte
		asks bool
	}{
		"a chair": {chair(t), true}, "a rod": {rod, false}, "one that lies slantwise": {slant(rod), false},
		"a leaf":      {blocks(t, false, aBlock{vec3{-.3, 0, -.25}, vec3{.3, .02, .25}, cloth}), false},
		"many things": {blocks(t, true, chairOf()...), false},
		"a character": {walker(t, walkerIs{}), false},
		"a chair with a skeleton": {changedGLB(t, chair(t), func(d map[string]any) {
			d["skins"] = []any{map[string]any{"joints": []int{0}}}
			d["nodes"].([]any)[0].(map[string]any)["skin"] = 0
		}, nil), false},
		"not a model":     {[]byte("glTF, or so it says, and nothing more than that"), false},
		"nothing at all":  {nil, false},
		"a slanted chair": {slant(chair(t)), true},
	} {
		asked = false
		if out, note := standsRight(t.Context(), c.glb, nil, ask); asked != c.asks || note != "" || !bytes.Equal(out, c.glb) {
			t.Errorf("%s: asked %v, %q", name, asked, note)
		}
	}
	// A crate looks the same on its head, so its own drawing doesn't tell.
	crate := blocks(t, false, aBlock{vec3{-.3, 0, -.3}, vec3{.3, .6, .3}, wood})
	if asked = false; true {
		standsRight(t.Context(), crate, drawingOf(t, crate, true), ask)
	}
	if !asked {
		t.Error("a crate by its drawing: not asked")
	}
	// A character stands as its bones do, whatever its drawing says, and what a program put together as it did.
	for name, right := range map[string][]byte{"a character": walker(t, walkerIs{}), "many things": blocks(t, true, chairOf()...)} {
		came := turnedGLB(right, 1)
		if out, note := standsRight(t.Context(), came, drawingOf(t, right, true), nil); note != "" || !bytes.Equal(out, came) {
			t.Errorf("%s, turned: %q", name, note)
		}
	}
}

func TestTheSheetHasSixPositionsWithTheirLetters(t *testing.T) {
	m, _ := readDrawn(chair(t))
	b, err := m.waysSheet([]int{3, 0, 5, 1, 4, 2})
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	dark := func(x, y int) bool { r, _, _, _ := img.At(x, y).RGBA(); return r>>8 < 90 }
	for i, want := range letters {
		for r, bits := range want {
			for c := range 5 {
				x, y := i%3*wayTile+3+8+5*(c+1)+2, i/3*wayTile+3+8+5*(r+1)+2
				if dark(x, y) != (bits>>(4-c)&1 == 1) {
					t.Fatalf("letter %c isn't there", 'A'+i)
				}
			}
		}
	}
}

// Through a game's making: a prop that came on its head is turned before it's finished, and what's off with a character is
// said to the model that uses it, kept with its file and on the shelf.
func TestWhatsMadeForAGameIsLookedOver(t *testing.T) {
	right := chair(t)
	f := &fakeComputers{png: drawingOf(t, right, true), glb: turnedGLB(right, 1)}
	var given []byte
	run := &assetRun{run: f.run, makers: []assetMaker{{Name: "Studio", Image: "pic", Mesh: "mesh"}},
		finish: func(_ context.Context, mesh, _ []byte, _ finishJob, _ func(string)) ([]byte, finishFacts, error) {
			given = mesh
			return mesh, finishFacts{Size: [3]float64{1, 1, 1}, Triangles: 12, Outline: .9}, nil
		}}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	made := run.Make(ctx, []assetAsk{{Name: "chair", Kind: kindObject, Look: "a chair", Size: 1}})
	if made[0].err != nil || !sameShape3D(t, given, right) || made[0].made.Warning != "It came upside down, so Chimera turned it." {
		t.Errorf("a prop: %v, right %v, %q", made[0].err, sameShape3D(t, given, right), made[0].made.Warning)
	}
	if made[0].made.Facts.Triangles != 12 {
		t.Errorf("%+v", made[0].made.Facts)
	}
	// Where its drawing doesn't tell, whoever can look is asked, and what comes of it is said.
	f.png, given = propPicture(t), nil
	s := &sees{t: t, glb: turnedGLB(right, 1), picks: []int{1, 1, 1}}
	run = &assetRun{run: f.run, makers: run.makers, finish: run.finish, wayUp: s.ask}
	if made = run.Make(ctx, []assetAsk{{Name: "chair", Kind: kindObject, Look: "a chair", Size: 1}}); made[0].err != nil || len(s.sheets) != 3 || !sameShape3D(t, given, s.glb) ||
		made[0].made.Warning != "A look at it says it may be upside down: check before you turn it." {
		t.Errorf("asked %d times, as it came %v, %q", len(s.sheets), sameShape3D(t, given, s.glb), made[0].made.Warning)
	}

	f = &fakeComputers{png: propPicture(t), glb: walker(t, handOnThigh)}
	run = &assetRun{run: f.run, pose: f.png, makers: []assetMaker{{Name: "Studio", Image: "pic", Draw: "pic", Mesh: "mesh", Rig: "rig"}}}
	made = run.Make(ctx, []assetAsk{{Name: "knight", Kind: kindCharacter, Look: "a knight", Size: 1.8}})
	if made[0].err != nil || made[0].made.Warning != "a bit odd. "+handOnThighSays {
		t.Fatalf("a character: %v, %q", made[0].err, made[0].made.Warning)
	}
	if sheet := assetSheet([]assetMade{made[0].made}, nil); !strings.Contains(sheet, " Note: a bit odd. "+handOnThighSays) {
		t.Errorf("the model isn't told: %s", sheet)
	}
}

func TestTheShelfKnowsWhatsOffWithItsCharacters(t *testing.T) {
	dir := t.TempDir()
	s := newShelf(dir)
	bad, good := walker(t, handOnThigh), walker(t, walkerIs{})
	add := func(name, kind string, glb []byte, warning string) shelfItem {
		it, err := s.Add(assetMade{assetAsk: assetAsk{Name: name, Kind: kind, Look: name}, Data: glb, MIME: "model/gltf-binary", Warning: warning})
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	knight := add("knight", kindCharacter, bad, "a bit odd. "+handOnThighSays)
	monk := add("monk", kindCharacter, good, "")
	add("crate", kindObject, bad, "")
	rig := func(id string) string {
		it, _ := newShelf(dir).Get(id) // as it's kept
		if it.Rig == nil {
			return "not measured"
		}
		return *it.Rig
	}
	if rig(knight.ID) != handOnThighSays || rig(monk.ID) != "" {
		t.Errorf("kept: %q, %q", rig(knight.ID), rig(monk.ID))
	}
	lines := strings.Split(shelfLines(s.List()), "\n")
	slices.Sort(lines)
	if len(lines) != 3 || !strings.Contains(lines[1], "(character, its rig is off): knight") || !strings.Contains(lines[2], "(character): monk") || strings.Contains(lines[0], "rig") {
		t.Errorf("what a model is told of the shelf:\n%s", strings.Join(lines, "\n"))
	}

	// Mended by hand, it's off no more; and the other way round.
	if err := s.Replace(knight.ID, good, [3]float64{}, 0); err != nil {
		t.Fatal(err)
	}
	if it, _ := s.Get(knight.ID); *it.Rig != "" || it.Warning != "a bit odd." {
		t.Errorf("mended: %q, %q", *it.Rig, it.Warning)
	}
	if err := s.Replace(monk.ID, bad, [3]float64{}, 0); err != nil {
		t.Fatal(err)
	}
	if it, _ := s.Get(monk.ID); *it.Rig != handOnThighSays || it.Warning != handOnThighSays {
		t.Errorf("broken by hand: %q, %q", *it.Rig, it.Warning)
	}

	// Ones from before rigs were measured: told when a game takes one, and measured once for the shelf's own page.
	file := filepath.Join(dir, "shelf", "shelf.json")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	if err := json.Unmarshal(b, &items); err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		delete(it, "rig")
		delete(it, "warning")
	}
	b, _ = json.Marshal(items)
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s = newShelf(dir)
	old, _ := s.Get(monk.ID)
	if m, err := offShelf(assetAsk{Name: "monk", Shelf: old.ID}, old, bad, nil); err != nil || m.Warning != handOnThighSays || old.Rig != nil {
		t.Errorf("taken off the shelf: %v, %q", err, m.Warning)
	}
	s.measureRigs()
	if rig(monk.ID) != handOnThighSays || rig(knight.ID) != "" {
		t.Errorf("measured: %q, %q", rig(monk.ID), rig(knight.ID))
	}
	if it, _ := s.Get(monk.ID); it.Warning != handOnThighSays {
		t.Errorf("its warning: %q", it.Warning)
	}
	// Its page has them measured when it's opened.
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	a := &App{shelf: newShelf(dir)}
	mux := http.NewServeMux()
	a.shelfRoutes(mux)
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/shelf", nil))
	for end := time.Now().Add(10 * time.Second); rig(monk.ID) != handOnThighSays; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("its page never had them measured")
		}
	}
	s = a.shelf
	for s.measuring.Load() {
		time.Sleep(time.Millisecond)
	}
	was, _ := os.Stat(file)
	time.Sleep(20 * time.Millisecond)
	s.measureRigs()
	if now, _ := os.Stat(file); !now.ModTime().Equal(was.ModTime()) {
		t.Error("measured again, though every one was")
	}
}

// In a chat: a file keeps what was found with it, and a tool's model is turned like any other.
func TestAToolsModelInAChatIsLookedOver(t *testing.T) {
	a, _ := engineApp(t, nil)
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	for glb, want := range map[string]string{string(walker(t, handOnThigh)): handOnThighSays, string(walker(t, walkerIs{})): "", string(chair(t)): "", "words": ""} {
		if f, err := a.sessions.SaveFile(sess.ID, "x.glb", "", []byte(glb)); err != nil || f.Note != want {
			t.Errorf("kept: %v, %q, want %q", err, f.Note, want)
		}
	}
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("the rest runs a stand-in Head in macOS's sandbox")
	}
	right := chair(t)
	standInHead(t, a.dataDir, "chairs", `{"chimera_plugin":1,"id":"chairs","name":"Chairs","version":"1","summary":"a 3D model of a chair","task_kinds":["mesh-generation"],`+
		`"produces":["model/gltf-binary"],"accepts":["image/png","model/gltf-binary"],"optional_input":true,"entry":"run.py","interpreter":"python3"}`, "chair.glb", turnedGLB(right, 1))
	a.tools.scan()
	gen := &generation{id: "g1", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	ev := a.runPluginChat(ctx, gen, chatReq{}, "a chair", &SessionFile{Name: "chair.png", MIME: "image/png"}, drawingOf(t, right, true),
		&pluginChoice{PluginCandidate: PluginCandidate{ID: "chairs", Name: "Chairs", Produces: []string{"model/gltf-binary"}}})
	replay, _ := gen.Subscribe()
	var files []*SessionFile
	for _, e := range replay {
		if e.Type == "file" {
			files = append(files, e.File)
		}
	}
	if ev.Type == "error" || len(files) != 1 {
		t.Fatalf("the tool's answer: %+v, %d files", ev, len(files))
	}
	b, err := os.ReadFile(a.sessions.FilePath(sess.ID, files[0].ID))
	if err != nil || !sameShape3D(t, b, right) || files[0].Note != "It came upside down, so Chimera turned it." || files[0].MIME != "model/gltf-binary" {
		t.Errorf("in a chat: %v, right %v, %+v", err, sameShape3D(t, b, right), files[0])
	}

	// With no picture it was made from, this computer's vision model is shown its six positions.
	o := newArmsOllama(t)
	o.loaded, o.says = true, `{"right":"C"}`
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	gen = &generation{id: "g2", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	statuses, events := []string{}, make(chan genEvent, 256)
	gen.subs[events] = struct{}{}
	a.runPluginChat(ctx, gen, chatReq{}, "a chair", nil, nil, &pluginChoice{PluginCandidate: PluginCandidate{ID: "chairs", Name: "Chairs", Produces: []string{"model/gltf-binary"}}})
	for len(events) > 0 {
		if e := <-events; e.Type == "status" {
			statuses = append(statuses, e.Reason)
		}
	}
	if !slices.Contains(statuses, "Looking at which way up it stands…") {
		t.Errorf("what the person sees meanwhile: %q", statuses)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.asked) == 0 {
		t.Fatal("nothing was asked")
	}
	contents, images := sentImages(t, o.asked[0])
	format, _ := json.Marshal(o.asked[0]["format"])
	was := len(o.asked)
	o.mu.Unlock()
	// A model that somebody handed in lies as they want it.
	gen = &generation{id: "g3", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	a.runPluginChat(ctx, gen, chatReq{}, "thin it out", &SessionFile{Name: "chair.glb", MIME: "model/gltf-binary"}, right,
		&pluginChoice{PluginCandidate: PluginCandidate{ID: "chairs", Name: "Chairs", Produces: []string{"model/gltf-binary"}}})
	replay, _ = gen.Subscribe()
	i := slices.IndexFunc(replay, func(e genEvent) bool { return e.Type == "file" })
	if i < 0 || replay[i].File.Note != "" {
		t.Errorf("a model that was handed in: %+v", replay)
	}
	o.mu.Lock()
	if len(o.asked) != was {
		t.Error("a model that was handed in was looked at")
	}
	if contents[1] != wayQuestion.ask || len(images[1]) != 1 || !strings.Contains(string(format), `"right"`) || o.asked[0]["think"] != false {
		t.Errorf("asked %q with %d pictures, by %s", contents, len(images[1]), format)
	}
}

func TestAnAnswerNamesOneOfTheSix(t *testing.T) {
	o := newArmsOllama(t)
	a, _ := pictureApp(t, o.srv.URL)
	o.loaded = true
	a.ollama.check()
	run := &assetRun{}
	a.looksFor(run, pluginScope{Offline: true})
	if run.wayUp == nil || run.look == nil || run.check == nil || run.dressed == nil || run.lookRoom == nil {
		t.Fatal("what's made isn't looked at")
	}
	m, _ := readDrawn(chair(t))
	sheet, _ := m.waysSheet([]int{0, 1, 2, 3, 4, 5})
	for says, want := range map[string]int{`{"right":"A"}`: 0, `{"right":"F"}`: 5, "It's {\"right\": \"C\"}": 2, `{"right":"G"}`: -1, `{"right":"AB"}`: -1, `{"right":""}`: -1, "I can't tell.": -1} {
		o.mu.Lock()
		o.says = says
		o.mu.Unlock()
		if place, ok := run.wayUp(t.Context(), sheet); ok != (want >= 0) || ok && place != want {
			t.Errorf("%s: %d, %v", says, place, ok)
		}
	}
	a, _ = pictureApp(t, "http://127.0.0.1:1")
	if run = (&assetRun{}); func() bool { a.looksFor(run, pluginScope{Offline: true}); return run.wayUp != nil }() {
		t.Error("nothing can look here")
	}
}

func TestCheckModelFromATerminal(t *testing.T) {
	dir, right := t.TempDir(), chair(t)
	put := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pic := put("chair.png", drawingOf(t, right, true))
	for _, c := range []struct {
		file, drawing string
		says          string
		code          int
	}{
		{put("a.glb", walker(t, handOnThigh)), "", handOnThighSays, 1}, {put("b.glb", walker(t, walkerIs{})), "", "Nothing's off with its rig", 0},
		{put("c.glb", turnedGLB(right, 1)), pic, "It lies upside down, by its picture.", 1}, {put("d.glb", right), pic, "It stands the right way up, by its picture.", 0},
		{put("e.glb", right), "", "--drawing", 0}, {put("f.glb", []byte("words")), "", "It can't be read here", 2}, {filepath.Join(dir, "none.glb"), "", "", 2}, {put("g.glb", right), filepath.Join(dir, "none.png"), "", 2},
	} {
		code := -1
		if out := inTheTerminal(t, func() { code = runCheckModelCLI(c.file, c.drawing) }); code != c.code || !strings.Contains(out, c.says) {
			t.Errorf("%s: %d, %q", filepath.Base(c.file), code, out)
		}
	}
}

// inTheTerminal is what a function writes to the terminal.
func inTheTerminal(t *testing.T, do func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was, errs := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	defer func() { os.Stdout, os.Stderr = was, errs }()
	do()
	w.Close()
	b := make([]byte, 64<<10)
	n, _ := r.Read(b)
	return string(b[:n])
}
