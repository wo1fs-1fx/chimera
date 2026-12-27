package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// testCoat is a small material: a colour all over, or stripes from top to bottom.
func testCoat(t *testing.T, c color.NRGBA, striped bool) coat {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			p := c
			if striped && x/4%2 == 0 {
				p = color.NRGBA{c.R / 3, c.G / 3, c.B / 3, 255}
			}
			img.SetNRGBA(x, y, p)
		}
	}
	relief, rough := reliefOf(img)
	colour, also, err := surfaceFiles(img, relief, rough)
	if err != nil {
		t.Fatal(err)
	}
	k, ok := stuffNamed("white marble").coat(colour, also, 1)
	if !ok {
		t.Fatal("no coat")
	}
	return k
}

// testMesh is a GLB of triangles given by their corners' places, each part with a material of its own; parts whose glass is
// true are see-through. With skin the first part hangs on two bones, the second of them two metres up and moving.
type testPart struct {
	tris  [][3]vec3
	glass bool
}

func testMesh(t *testing.T, parts []testPart, skin bool) []byte {
	t.Helper()
	var bin bytes.Buffer
	var views, accessors, prims, stuffs []any
	add := func(v any, count, component int, kind string) int {
		start := bin.Len()
		binary.Write(&bin, binary.LittleEndian, v)
		views = append(views, map[string]any{"buffer": 0, "byteOffset": start, "byteLength": bin.Len() - start})
		for bin.Len()%4 != 0 {
			bin.WriteByte(0)
		}
		accessors = append(accessors, map[string]any{"bufferView": len(views) - 1, "componentType": component, "count": count, "type": kind})
		return len(accessors) - 1
	}
	var pic bytes.Buffer
	jpeg.Encode(&pic, image.NewGray(image.Rect(0, 0, 8, 8)), nil)
	start := bin.Len()
	bin.Write(pic.Bytes())
	views = append(views, map[string]any{"buffer": 0, "byteOffset": start, "byteLength": pic.Len()})
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}
	for i, p := range parts {
		var pos, uv, weights []float32
		var joints []uint8
		var order []uint32
		for _, f := range p.tris {
			for _, v := range f {
				pos = append(pos, float32(v[0]), float32(v[1]), float32(v[2]))
				uv = append(uv, float32(v[0]), float32(v[1]))
				up := float32(min(max(v[1]/2, 0), 1))
				joints, weights = append(joints, 0, 1, 0, 0), append(weights, 1-up, up, 0, 0)
				order = append(order, uint32(len(order)))
			}
		}
		n := len(order)
		lo, hi := []float32{pos[0], pos[1], pos[2]}, []float32{pos[0], pos[1], pos[2]}
		for i, v := range pos {
			lo[i%3], hi[i%3] = min(lo[i%3], v), max(hi[i%3], v)
		}
		at := add(pos, n, 5126, "VEC3")
		accessors[at].(map[string]any)["min"], accessors[at].(map[string]any)["max"] = lo, hi
		attributes := map[string]any{"POSITION": at, "TEXCOORD_0": add(uv, n, 5126, "VEC2")}
		if skin && i == 0 {
			attributes["JOINTS_0"], attributes["WEIGHTS_0"] = add(joints, n, 5121, "VEC4"), add(weights, n, 5126, "VEC4")
		}
		stuff := map[string]any{"name": fmt.Sprintf("paint%d", i), "pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]any{"index": 0}}}
		if p.glass {
			stuff["alphaMode"] = "BLEND"
		}
		stuffs = append(stuffs, stuff)
		prims = append(prims, map[string]any{"attributes": attributes, "indices": add(order, n, 5125, "SCALAR"), "material": i})
	}
	doc := map[string]any{"asset": map[string]any{"version": "2.0", "generator": "a test"}, "scene": 0, "scenes": []any{map[string]any{"nodes": []int{0}}},
		"nodes": []any{map[string]any{"name": "thing", "mesh": 0}}, "meshes": []any{map[string]any{"name": "thing", "primitives": prims}}, "materials": stuffs,
		"textures": []any{map[string]any{"source": 0}}, "images": []any{map[string]any{"bufferView": 0, "mimeType": "image/jpeg"}}}
	if skin {
		one := []float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
		up := slices.Clone(one)
		up[13] = -2
		doc["skins"] = []any{map[string]any{"joints": []int{1, 2}, "inverseBindMatrices": add(append(one, up...), 2, 5126, "MAT4")}}
		doc["nodes"] = []any{map[string]any{"name": "thing", "mesh": 0, "skin": 0}, map[string]any{"name": "hip", "children": []int{2}}, map[string]any{"name": "neck", "translation": []float64{0, 2, 0}}}
		doc["scenes"] = []any{map[string]any{"nodes": []int{0, 1}}}
		doc["animations"] = []any{map[string]any{"name": "Nod", "channels": []any{map[string]any{"sampler": 0, "target": map[string]any{"node": 2, "path": "rotation"}}},
			"samplers": []any{map[string]any{"input": add([]float32{0, 1}, 2, 5126, "SCALAR"), "output": add([]float32{0, 0, 0, 1, 0, .1, 0, .99}, 2, 5126, "VEC4")}}}}
	}
	doc["accessors"], doc["bufferViews"], doc["buffers"] = accessors, views, []any{map[string]any{"byteLength": bin.Len()}}
	glb, err := writeGLB(doc, bin.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return glb
}

// ball is a round thing of n bands, and slab a box, both as faces.
func ball(mid vec3, r float64, n int) (out [][3]vec3) {
	at := func(i, j int) vec3 {
		a, b := math.Pi*float64(i)/float64(n), 2*math.Pi*float64(j%(2*n))/float64(2*n)
		return vec3{mid[0] + r*math.Sin(a)*math.Sin(b), mid[1] + r*math.Cos(a), mid[2] + r*math.Sin(a)*math.Cos(b)}
	}
	for i := range n {
		for j := range 2 * n {
			if i > 0 {
				out = append(out, [3]vec3{at(i, j), at(i+1, j), at(i, j+1)})
			}
			if i < n-1 {
				out = append(out, [3]vec3{at(i, j+1), at(i+1, j), at(i+1, j+1)})
			}
		}
	}
	return out
}

func slab(lo, hi vec3) (out [][3]vec3) {
	c := func(i int) vec3 {
		p := lo
		for a := range 3 {
			if i>>a&1 == 1 {
				p[a] = hi[a]
			}
		}
		return p
	}
	for _, f := range [][4]int{{4, 5, 7, 6}, {1, 0, 2, 3}, {5, 1, 3, 7}, {0, 4, 6, 2}, {6, 7, 3, 2}, {0, 1, 5, 4}} {
		out = append(out, [3]vec3{c(f[0]), c(f[1]), c(f[2])}, [3]vec3{c(f[0]), c(f[2]), c(f[3])})
	}
	return out
}

// finer cuts each face into four, n times.
func finer(tris [][3]vec3, n int) [][3]vec3 {
	mid := func(a, b vec3) vec3 { return vec3{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2} }
	for range n {
		var out [][3]vec3
		for _, f := range tris {
			a, b, c := mid(f[0], f[1]), mid(f[1], f[2]), mid(f[2], f[0])
			out = append(out, [3]vec3{f[0], a, c}, [3]vec3{a, f[1], b}, [3]vec3{c, b, f[2]}, [3]vec3{a, b, c})
		}
		tris = out
	}
	return tris
}

// withoutBounds is a GLB that doesn't say how far its corners reach, as some tools leave it.
func withoutBounds(t *testing.T, glb []byte) []byte {
	t.Helper()
	js, bin, _ := glbParts(glb)
	var doc map[string]any
	json.Unmarshal(js, &doc)
	for _, a := range doc["accessors"].([]any) {
		delete(a.(map[string]any), "min")
		delete(a.(map[string]any), "max")
	}
	b, err := writeGLB(doc, bin)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// aCorner is a corner of a face as a covered model has it.
type aCorner struct {
	at     [3]float32
	normal [3]float32
	uv     [2]float32
	light  uint8
	rest   string // its bones and weights
}

// cornersOf reads a covered model's faces, for each of its parts.
func cornersOf(t *testing.T, glb []byte) (parts [][]aCorner, doc map[string]any) {
	t.Helper()
	js, bin, ok := glbParts(glb)
	var d skinDoc
	if !ok || json.Unmarshal(js, &d) != nil || json.Unmarshal(js, &doc) != nil {
		t.Fatal("it can't be read")
	}
	for _, m := range d.Meshes {
		for _, p := range m.Primitives {
			points, ok := d.points(p.Attributes["POSITION"], bin)
			order, ok2 := d.indices(*p.Indices, bin)
			if !ok || !ok2 {
				t.Fatal("a part can't be read")
			}
			normals, _ := d.points(p.Attributes["NORMAL"], bin)
			places, _ := d.places(p.Attributes["TEXCOORD_0"], bin)
			var light []byte
			if c, has := p.Attributes["COLOR_0"]; has {
				light, _, _, _ = d.stored(c, "VEC4", 5121, 4, bin)
			}
			js, _ := d.numbers(p.Attributes["JOINTS_0"], 4, bin)
			ws, _ := d.numbers(p.Attributes["WEIGHTS_0"], 4, bin)
			var out []aCorner
			for _, i := range order {
				c := aCorner{at: points[i]}
				if len(normals) > int(i) {
					c.normal = normals[i]
				}
				if len(places) > int(i) {
					c.uv = places[i]
				}
				if light != nil {
					c.light = light[4*i]
				}
				if _, has := p.Attributes["JOINTS_0"]; has {
					c.rest = fmt.Sprint(js[4*i:4*i+4], ws[4*i:4*i+4])
				}
				out = append(out, c)
			}
			parts = append(parts, out)
		}
	}
	return parts, doc
}

// The shape stays to the last bit: every face where it was, in its order, with its bones and their weights; the skeleton and
// what moves it are as they were, and nothing of the old paint is left in the file.
func TestACoatLeavesTheShapeAsItIs(t *testing.T) {
	shape := append(ball(vec3{0, 1, 0}, 1, 16), finer(slab(vec3{-.5, 2, -.5}, vec3{.5, 2.2, .5}), 2)...)
	for _, skin := range []bool{false, true} {
		was := testMesh(t, []testPart{{tris: shape}}, skin)
		c := testCoat(t, color.NRGBA{230, 228, 224, 255}, false)
		now, facts, err := covered(was, c, false)
		if err != nil {
			t.Fatal(err)
		}
		a, old := cornersOf(t, was)
		b, doc := cornersOf(t, now)
		if len(a[0]) != len(b[0]) || facts.Triangles != len(shape) {
			t.Fatalf("skin %v: %d corners became %d (%d triangles)", skin, len(a[0]), len(b[0]), facts.Triangles)
		}
		for i := range a[0] {
			if a[0][i].at != b[0][i].at || a[0][i].rest != b[0][i].rest {
				t.Fatalf("skin %v: corner %d was %v %s and is %v %s", skin, i, a[0][i].at, a[0][i].rest, b[0][i].at, b[0][i].rest)
			}
		}
		size, tris, ok := glbMeasure(now)
		if was, n, _ := glbMeasure(was); !ok || size != was || tris != n || size[1] < 2 {
			t.Errorf("skin %v: it measures %v with %d triangles, and measured %v with %d", skin, size, tris, was, n)
		}
		if plain, _, err := covered(withoutBounds(t, was), c, false); err != nil {
			t.Error(err)
		} else if n, _, ok := glbMeasure(plain); !ok || n != size {
			t.Errorf("a file that doesn't say how far it reaches: it measures %v", n)
		}
		for _, key := range []string{"nodes", "scenes", "scene", "asset"} {
			if mustJSON(old[key]) != mustJSON(doc[key]) {
				t.Errorf("skin %v: %s changed: %s", skin, key, mustJSON(doc[key]))
			}
		}
		if bones, moves := glbRig(now); skin && (bones != 2 || moves != 1) {
			t.Errorf("it has %d bones and %d movements left", bones, moves)
		}
		if skin {
			var d, e skinDoc
			var was2, now2 struct {
				Animations []struct{ Samplers []struct{ Input, Output int } }
				Skins      []struct{ InverseBindMatrices int }
			}
			j1, b1, _ := glbParts(was)
			j2, b2, _ := glbParts(now)
			json.Unmarshal(j1, &d)
			json.Unmarshal(j2, &e)
			json.Unmarshal(j1, &was2)
			json.Unmarshal(j2, &now2)
			x, _ := d.numbers(was2.Animations[0].Samplers[0].Output, 4, b1)
			y, _ := e.numbers(now2.Animations[0].Samplers[0].Output, 4, b2)
			p, _, _, _ := d.stored(was2.Skins[0].InverseBindMatrices, "MAT4", 5126, 64, b1)
			q, _, _, _ := e.stored(now2.Skins[0].InverseBindMatrices, "MAT4", 5126, 64, b2)
			if len(x) != 8 || !slices.Equal(x, y) || len(q) < 128 || !bytes.Equal(p[:128], q[:128]) {
				t.Errorf("its movement or its bones changed: %v, %v", x, y)
			}
		}
		if of := coveredWith(now); of != "white marble" || coveredWith(was) != "" {
			t.Errorf("it says it's of %q", of)
		}
		if n := len(doc["materials"].([]any)); n != 1 || len(doc["images"].([]any)) != 3 || strings.Contains(mustJSON(doc), "paint0") {
			t.Errorf("%d materials, %d pictures", n, len(doc["images"].([]any)))
		}
		if m, ok := readDrawn(now); !ok || m.stuff[1].img == nil {
			t.Error("Chimera's own look at a model can't read it")
		}
		// and again: another material on a covered one
		c.Name = "rusty iron"
		if again, _, err := covered(now, c, false); err != nil || coveredWith(again) != "rusty iron" || len(again) > len(now)+64 {
			t.Errorf("covered again: %v, %q, %d bytes after %d", err, coveredWith(again), len(again), len(now))
		}
	}
}

// The picture lies on a thing at its real size, goes on round its corners and over its top, and ends where it began.
func TestTheMaterialGoesOnRoundACorner(t *testing.T) {
	now, facts, err := covered(testMesh(t, []testPart{{tris: finer(slab(vec3{-1, 0, -.6}, vec3{1, 3, .6}), 2)}}, false), testCoat(t, color.NRGBA{200, 200, 200, 255}, false), false)
	if err != nil || facts.Every != 1 {
		t.Fatal(err, facts)
	}
	parts, _ := cornersOf(t, now)
	at := map[[3]float32][][2]float32{}
	for i := 0; i < len(parts[0]); i += 3 {
		a, b := parts[0][i], parts[0][i+1]
		far := math.Sqrt(math.Pow(float64(a.at[0]-b.at[0]), 2) + math.Pow(float64(a.at[1]-b.at[1]), 2) + math.Pow(float64(a.at[2]-b.at[2]), 2))
		if on := math.Hypot(float64(a.uv[0]-b.uv[0]), float64(a.uv[1]-b.uv[1])); math.Abs(on/far-1) > 0.17 {
			t.Fatalf("a side %.2f m long takes %.2f of a picture that's 1 m wide", far, on)
		}
		for _, c := range parts[0][i : i+3] {
			at[c.at] = append(at[c.at], c.uv)
		}
	}
	apart := func(p [3]float32) (most float64) { // how far apart the picture is at a place, but for whole pictures
		for _, a := range at[p] {
			for _, b := range at[p] {
				for k := range 2 {
					d := math.Abs(float64(a[k] - b[k]))
					most = max(most, math.Abs(d-math.Round(d)))
				}
			}
		}
		return most
	}
	for _, p := range [][3]float32{{1, 1.5, .6}, {1, .75, -.6}, {-1, 1.5, -.6}, {-1, 1.5, .6}, {0, 3, .6}} { // the four upright edges, and the front's upper one
		if len(at[p]) < 4 || apart(p) > 1e-3 {
			t.Errorf("at %v the picture breaks off by %.3f: %v", p, apart(p), at[p])
		}
	}
}

// The light doesn't reach into a fold: a place between two walls is dark, and one that nothing stands before is as light as
// the material is.
func TestFoldsAreDarkerThanWhatStandsOut(t *testing.T) {
	shape := finer(slab(vec3{-1, 0, 0}, vec3{1, .1, 1}), 4) // a floor with two walls close together on it
	shape = append(shape, finer(slab(vec3{-.2, .1, 0}, vec3{-.1, .9, 1}), 4)...)
	shape = append(shape, finer(slab(vec3{.1, .1, 0}, vec3{.2, .9, 1}), 4)...)
	c := testCoat(t, color.NRGBA{200, 200, 200, 255}, false)
	now, _, err := covered(testMesh(t, []testPart{{tris: shape}}, false), c, false)
	if err != nil {
		t.Fatal(err)
	}
	parts, _ := cornersOf(t, now)
	mean := func(in func(p [3]float32) bool) float64 {
		sum, n := 0.0, 0.0
		for _, c := range parts[0] {
			if in(c.at) {
				sum, n = sum+float64(c.light), n+1
			}
		}
		if n == 0 {
			t.Fatal("nothing there")
		}
		return sum / n
	}
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < .02 }
	deep := mean(func(p [3]float32) bool {
		return near(p[1], .1) && math.Abs(float64(p[0])) < .08 && p[2] > .3 && p[2] < .7
	})
	top := mean(func(p [3]float32) bool { return near(p[1], .9) && p[2] > .3 && p[2] < .7 })
	side := mean(func(p [3]float32) bool { return near(p[0], -1) && p[2] > .3 && p[2] < .7 })
	if top < 250 || side < 250 || deep > 0.6*top || deep < 255*c.Dark-1 {
		t.Errorf("between the walls %.0f, on their tops %.0f, at the floor's side %.0f; of 255", deep, top, side)
	}
}

// A file that says nothing of how its faces are shaded gets a round thing round and a box with its edges; one that does say
// keeps that, unless a shape comes from Blender with every face by itself (smooth).
func TestRoundThingsAreRoundAndEdgesStay(t *testing.T) {
	c := testCoat(t, color.NRGBA{200, 200, 200, 255}, false)
	round := func(glb []byte, mid vec3) (off float64) { // how far the corners look from straight out, at most, in degrees
		parts, _ := cornersOf(t, glb)
		for _, k := range parts[0] {
			d := vec3{float64(k.at[0]) - mid[0], float64(k.at[1]) - mid[1], float64(k.at[2]) - mid[2]}
			n := vec3{float64(k.normal[0]), float64(k.normal[1]), float64(k.normal[2])}
			off = max(off, math.Acos(min(dot3(d, n)/math.Sqrt(dot3(d, d)*dot3(n, n)), 1))*180/math.Pi)
		}
		return off
	}
	now, _, err := covered(testMesh(t, []testPart{{tris: ball(vec3{0, 1, 0}, 1, 24)}}, false), c, false)
	if off := round(now, vec3{0, 1, 0}); err != nil || off > 3 {
		t.Errorf("a ball's corners look up to %.1f degrees aside: %v", off, err)
	}
	now, _, err = covered(testMesh(t, []testPart{{tris: slab(vec3{-1, 0, -1}, vec3{1, 1, 1})}}, false), c, false)
	parts, _ := cornersOf(t, now)
	for _, k := range parts[0] {
		if m := max(math.Abs(float64(k.normal[0])), math.Abs(float64(k.normal[1])), math.Abs(float64(k.normal[2]))); err != nil || m < 0.999 {
			t.Fatalf("a box's edge went round: %v %v", k.normal, err)
		}
	}
	flat := withFlatNormals(t, testMesh(t, []testPart{{tris: ball(vec3{0, 1, 0}, 1, 24)}}, false))
	kept, _, _ := covered(flat, c, false)
	soft, _, _ := covered(flat, c, true)
	if a, b := round(kept, vec3{0, 1, 0}), round(soft, vec3{0, 1, 0}); a < 3 || b > 3 {
		t.Errorf("a ball in flat faces: as it was %.1f degrees, asked for round %.1f", a, b)
	}
}

// withFlatNormals gives each face its own normals.
func withFlatNormals(t *testing.T, glb []byte) []byte {
	t.Helper()
	js, bin, _ := glbParts(glb)
	var d skinDoc
	var doc map[string]any
	json.Unmarshal(js, &d)
	json.Unmarshal(js, &doc)
	prim := doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)
	points, _ := d.points(d.Meshes[0].Primitives[0].Attributes["POSITION"], bin)
	out := slices.Clone(bin)
	start := len(out)
	for i := 0; i+2 < len(points); i += 3 {
		var v [3]vec3
		for k := range 3 {
			v[k] = vec3{float64(points[i+k][0]), float64(points[i+k][1]), float64(points[i+k][2])}
		}
		n := cross3(sub3(v[1], v[0]), sub3(v[2], v[0]))
		l := math.Sqrt(dot3(n, n))
		for range 3 {
			for a := range 3 {
				out = binary.LittleEndian.AppendUint32(out, math.Float32bits(float32(n[a]/l)))
			}
		}
	}
	doc["bufferViews"] = append(doc["bufferViews"].([]any), map[string]any{"buffer": 0, "byteOffset": start, "byteLength": len(out) - start})
	doc["accessors"] = append(doc["accessors"].([]any), map[string]any{"bufferView": len(doc["bufferViews"].([]any)) - 1, "componentType": 5126, "count": len(points), "type": "VEC3"})
	prim["attributes"].(map[string]any)["NORMAL"] = len(doc["accessors"].([]any)) - 1
	doc["buffers"] = []any{map[string]any{"byteLength": len(out)}}
	b, err := writeGLB(doc, out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Glass stays glass, with its own picture. A plant, two cut-out pictures crossed, has nothing to cover, and one that's packed
// is told of, not broken.
func TestWhatCantBeCoveredIsLeft(t *testing.T) {
	c := testCoat(t, color.NRGBA{90, 60, 40, 255}, false)
	now, facts, err := covered(testMesh(t, []testPart{{tris: slab(vec3{0, 0, 0}, vec3{1, 1, 1})}, {tris: slab(vec3{.2, .2, 1}, vec3{.8, .8, 1.1}), glass: true}}, false), c, false)
	if err != nil || facts.Kept != 1 {
		t.Fatal(err, facts)
	}
	_, doc := cornersOf(t, now)
	stuffs := doc["materials"].([]any)
	prims := doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)
	glass := stuffs[int(prims[1].(map[string]any)["material"].(float64))].(map[string]any)
	if len(stuffs) != 2 || glass["name"] != "paint1" || glass["alphaMode"] != "BLEND" || prims[0].(map[string]any)["material"].(float64) != 0 || len(doc["images"].([]any)) != 4 {
		t.Errorf("a lantern's glass: %s", mustJSON(stuffs))
	}
	img := image.NewNRGBA(image.Rect(0, 0, 32, 64))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	plant, _, err := cardGLB("oak", img, 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := covered(plant, c, false); !errors.Is(err, errCoatCards) {
		t.Errorf("a plant: %v", err)
	}
	js, bin, _ := glbParts(testMesh(t, []testPart{{tris: slab(vec3{0, 0, 0}, vec3{1, 1, 1})}}, false))
	var packed map[string]any
	json.Unmarshal(js, &packed)
	packed["extensionsRequired"], packed["extensionsUsed"] = []string{"KHR_draco_mesh_compression"}, []string{"KHR_draco_mesh_compression"}
	b, _ := writeGLB(packed, bin)
	if _, _, err := covered(b, c, false); !errors.Is(err, errCoatPacked) {
		t.Errorf("a packed one: %v", err)
	}
	packed["extensionsRequired"], packed["extensionsUsed"] = []string{"KHR_materials_unlit"}, []string{"KHR_materials_unlit", "KHR_lights_punctual"}
	b, _ = writeGLB(packed, bin)
	if now, _, err := covered(b, c, false); err != nil || !strings.Contains(string(now[:2000]), "KHR_lights_punctual") || strings.Contains(string(now[:2000]), "unlit") {
		t.Errorf("one that only its old material needed something for: %v", err)
	}
	for name, b := range map[string][]byte{"nothing": nil, "words": []byte("glTF but not really, only words of it"), "cut off": plant[:len(plant)/2]} {
		if _, _, err := covered(b, c, false); err == nil {
			t.Errorf("%s was covered", name)
		}
	}
}

// Whatever is wrong with a file, it ends in words and never takes Chimera with it.
func TestABrokenModelNeverEndsChimera(t *testing.T) {
	c := testCoat(t, color.NRGBA{90, 60, 40, 255}, false)
	good := testMesh(t, []testPart{{tris: ball(vec3{0, 1, 0}, 1, 6)}, {tris: slab(vec3{0, 0, 0}, vec3{1, 1, 1}), glass: true}}, true)
	js, _, _ := glbParts(good)
	rng := rand.New(rand.NewSource(3))
	for range 600 {
		b := slices.Clone(good)
		for range 1 + rng.Intn(4) {
			at := 20 + rng.Intn(len(js))
			if rng.Intn(4) == 0 {
				at = 20 + rng.Intn(len(b)-20)
			}
			if b[at] >= '0' && b[at] <= '9' {
				b[at] = byte('0' + rng.Intn(10)) // another number: a place outside of the file, a part that isn't there
			} else if rng.Intn(3) == 0 {
				b[at] = byte(rng.Intn(256))
			}
		}
		if now, _, err := covered(b, c, rng.Intn(2) == 0); err == nil && (len(now) < 20 || string(now[:4]) != "glTF") {
			t.Fatal("it gave something that's no model")
		}
	}
}

// Wood's grain runs along a thing, whichever way it runs on its picture.
func TestWoodRunsAlongAThing(t *testing.T) {
	stripes := testCoat(t, color.NRGBA{150, 100, 60, 255}, true) // from top to bottom
	turned, _, _ := image.Decode(bytes.NewReader(stripes.Colour))
	side := image.NewNRGBA(turned.Bounds())
	for y := range 64 {
		for x := range 64 {
			side.Set(x, y, turned.At(y, x))
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, side, &jpeg.Options{Quality: 90})
	across := stripes
	across.Colour = b.Bytes()
	for name, c := range map[string]coat{"up and down": stripes, "across": across} {
		c.Grain = true
		if grainOf(c) != (name == "across") {
			t.Fatalf("the grain of the picture %s", name)
		}
		for _, long := range []int{0, 1, 2} {
			hi := vec3{.4, .4, .4}
			hi[long] = 3
			now, _, err := covered(testMesh(t, []testPart{{tris: slab(vec3{}, hi)}}, false), c, false)
			if err != nil {
				t.Fatal(err)
			}
			parts, _ := cornersOf(t, now)
			for i := 0; i < len(parts[0]); i += 3 {
				for k := range 3 { // along the thing's length only the picture's grain is gone along
					p, q := parts[0][i+k], parts[0][i+(k+1)%3]
					if math.Abs(float64(p.at[long]-q.at[long])) < 2.9 || p.at[(long+1)%3] != q.at[(long+1)%3] || p.at[(long+2)%3] != q.at[(long+2)%3] {
						continue
					}
					if u, v := math.Abs(float64(p.uv[0]-q.uv[0])), math.Abs(float64(p.uv[1]-q.uv[1])); (u > v) != (name == "across") {
						t.Fatalf("a beam along axis %d, a grain %s: %.2f across and %.2f down its picture", long, name, u, v)
					}
				}
			}
		}
	}
}

// Iron shines like a metal, and its rust doesn't; stone never does.
func TestMetalShinesAndRustDoesnt(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			c := color.NRGBA{90, 92, 95, 255}
			if x >= 32 {
				c = color.NRGBA{150, 75, 35, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	relief, rough := reliefOf(img)
	colour, also, _ := surfaceFiles(img, relief, rough)
	blue := func(of string) (left, right float64, factor any) {
		c, _ := stuffNamed(of).coat(colour, also, 1)
		now, _, err := covered(testMesh(t, []testPart{{tris: slab(vec3{}, vec3{1, 1, 1})}}, false), c, false)
		if err != nil {
			t.Fatal(err)
		}
		_, doc := cornersOf(t, now)
		js, bin, _ := glbParts(now)
		var d skinDoc
		json.Unmarshal(js, &d)
		pbr := doc["materials"].([]any)[0].(map[string]any)["pbrMetallicRoughness"].(map[string]any)
		at := int(pbr["metallicRoughnessTexture"].(map[string]any)["index"].(float64))
		pic := doc["images"].([]any)[int(doc["textures"].([]any)[at].(map[string]any)["source"].(float64))].(map[string]any)
		v := d.BufferViews[int(pic["bufferView"].(float64))]
		both, _, err := image.Decode(bytes.NewReader(bin[v.ByteOffset : v.ByteOffset+v.ByteLength]))
		if err != nil {
			t.Fatal(err)
		}
		for y := range 64 {
			for x := range 24 {
				_, _, a, _ := both.At(x, y).RGBA()
				_, _, b, _ := both.At(63-x, y).RGBA()
				left, right = left+float64(a>>8)/64/24, right+float64(b>>8)/64/24
			}
		}
		return left, right, pbr["metallicFactor"]
	}
	if bare, rust, k := blue("rusty iron"); bare < 110 || rust > 40 || k != 1.0 {
		t.Errorf("iron: bare %.0f, rusty %.0f of 255, times %v", bare, rust, k)
	}
	if a, b, k := blue("bronze"); a < 110 || b < 110 || k != 1.0 {
		t.Errorf("bronze is brown all over: %.0f and %.0f, times %v", a, b, k)
	}
	if _, _, k := blue("sandstone"); k != 0.0 {
		t.Errorf("sandstone: times %v", k)
	}
}

// A stain as large as a hand goes over a rounded thing without a break, though its picture is laid on from several sides;
// and a crate of twelve faces, whose corners are too few to hold it, keeps the picture whole.
func TestAStainGoesOverARoundThingWithoutABreak(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := range 256 {
		for x := range 256 {
			v := 150 + 90*math.Sin(2*math.Pi*float64(x)/256)*math.Cos(2*math.Pi*float64(y)/256) // light and dark, once each way
			img.SetNRGBA(x, y, color.NRGBA{uint8(v), uint8(v * .8), uint8(v * .6), 255})
		}
	}
	relief, rough := reliefOf(img)
	colour, also, _ := surfaceFiles(img, relief, rough)
	c, _ := stuffNamed("bronze").coat(colour, also, 1)
	breaks := func(glb []byte) (most float64, places int) { // how far apart two sides of a place are, 0 to 255
		parts, _ := cornersOf(t, glb)
		m, ok := readDrawn(glb)
		if !ok {
			t.Fatal("it can't be read")
		}
		pic := m.stuff[1].img
		seen := map[[3]float32]map[[2]float32]float64{}
		for i, k := range parts[0] {
			u, v := float64(k.uv[0])-math.Floor(float64(k.uv[0])), float64(k.uv[1])-math.Floor(float64(k.uv[1]))
			q := pic.NRGBAAt(min(int(u*float64(pic.Rect.Dx())), pic.Rect.Dx()-1), min(int(v*float64(pic.Rect.Dy())), pic.Rect.Dy()-1))
			if seen[k.at] == nil {
				seen[k.at] = map[[2]float32]float64{}
			}
			seen[k.at][parts[0][i].uv] = 255 * litBy[q.R] * float64(k.light) / 255
		}
		for _, at := range seen {
			if len(at) < 2 {
				continue
			}
			places++
			lo, hi := math.Inf(1), math.Inf(-1)
			for _, v := range at {
				lo, hi = min(lo, v), max(hi, v)
			}
			most = max(most, hi-lo)
		}
		return most, places
	}
	thing := testMesh(t, []testPart{{tris: ball(vec3{0, 1, 0}, 1, 48)}}, false)
	now, _, err := covered(thing, c, false)
	if err != nil {
		t.Fatal(err)
	}
	if most, places := breaks(now); most > 25 || places < 40 {
		t.Errorf("at %d places the material breaks off, by %.0f of 255", places, most)
	}
	// a check of the check: with the picture as it is, it breaks off a good deal
	js, bin, _ := glbParts(now)
	var d skinDoc
	var doc map[string]any
	json.Unmarshal(js, &d)
	json.Unmarshal(js, &doc)
	v := d.BufferViews[int(doc["images"].([]any)[1].(map[string]any)["bufferView"].(float64))]
	at := bytes.Index(bin, []byte{0xff, 0xd8})
	if at < 0 || v.ByteLength == 0 {
		t.Fatal("no picture in it")
	}
	doc["bufferViews"] = append(doc["bufferViews"].([]any), map[string]any{"buffer": 0, "byteOffset": len(bin), "byteLength": len(colour)})
	doc["images"].([]any)[1].(map[string]any)["bufferView"] = len(doc["bufferViews"].([]any)) - 1
	doc["buffers"] = []any{map[string]any{"byteLength": len(bin) + len(colour)}}
	whole, _ := writeGLB(doc, append(slices.Clone(bin), colour...))
	if most, _ := breaks(whole); most < 60 {
		t.Errorf("the picture as it is breaks off by %.0f only: this test tells nothing", most)
	}

	crate, _, err := covered(testMesh(t, []testPart{{tris: slab(vec3{}, vec3{1, 1, 1})}}, false), c, false)
	if err != nil || !bytes.Contains(crate, colour) {
		t.Errorf("a crate's picture isn't as it was made: %v", err)
	}
	if bytes.Contains(now, colour) {
		t.Error("the ball has the picture with its stains")
	}
}

// A table's grain runs up its legs, across its rail and along its top, though legs and rail are one flat skin, and though
// the table stands askew in its file; and a thing that stands askew gets the material from its own sides, so that it goes on
// round its corners all the same.
func TestATablesGrainRunsAlongItsBoards(t *testing.T) {
	c := testCoat(t, color.NRGBA{150, 100, 60, 255}, true) // from top to bottom of its picture
	c.Grain = true
	// its front: two legs and a rail between them, all in one plane, as faces of one skin, and a top
	var flat [][3]vec3
	for _, r := range [][4]float64{{0, 0, .2, 1}, {1.8, 0, 2, 1}, {.2, .5, 1.8, .7}} { // left, foot, right, head
		for x := r[0]; x < r[2]-1e-9; x += .1 {
			for y := r[1]; y < r[3]-1e-9; y += .1 {
				a, b, d, e := vec3{x, y, 0}, vec3{x + .1, y, 0}, vec3{x + .1, y + .1, 0}, vec3{x, y + .1, 0}
				flat = append(flat, [3]vec3{a, b, d}, [3]vec3{a, d, e})
			}
		}
	}
	shape := append(flat, finer(slab(vec3{0, 1, -.8}, vec3{2, 1.05, 0}), 2)...)
	for _, by := range []float64{0, 25} {
		sin, cos := math.Sincos(by * math.Pi / 180)
		turned := make([][3]vec3, len(shape))
		for i, f := range shape {
			for k, p := range f {
				turned[i][k] = vec3{p[0]*cos + p[2]*sin, p[1], p[2]*cos - p[0]*sin}
			}
		}
		now, _, err := covered(testMesh(t, []testPart{{tris: turned}}, false), c, false)
		if err != nil {
			t.Fatal(err)
		}
		parts, _ := cornersOf(t, now)
		runs := func(face int) string { // which way the grain of its picture, from top to bottom, runs on a face
			a, b, d := parts[0][3*face], parts[0][3*face+1], parts[0][3*face+2]
			at := func(k aCorner) vec3 { // turned back
				x, y, z := float64(k.at[0]), float64(k.at[1]), float64(k.at[2])
				return vec3{x*cos - z*sin, y, z*cos + x*sin}
			}
			p, q := sub3(at(b), at(a)), sub3(at(d), at(a))
			u1, v1, u2, v2 := float64(b.uv[0]-a.uv[0]), float64(b.uv[1]-a.uv[1]), float64(d.uv[0]-a.uv[0]), float64(d.uv[1]-a.uv[1])
			det := u1*v2 - u2*v1
			if math.Abs(det) < 1e-9 {
				return "nowhere"
			}
			down := vec3{} // where one gets going down the picture
			for k := range 3 {
				down[k] = (u1*q[k] - u2*p[k]) / det
			}
			switch x, y, z := math.Abs(down[0]), math.Abs(down[1]), math.Abs(down[2]); {
			case x > 3*y && x > 3*z:
				return "across"
			case y > 3*x && y > 3*z:
				return "up"
			case z > 3*x && z > 3*y:
				return "in depth"
			}
			return "askew"
		}
		wrong := map[string]int{}
		for i, f := range shape {
			mid := vec3{(f[0][0] + f[1][0] + f[2][0]) / 3, (f[0][1] + f[1][1] + f[2][1]) / 3, 0}
			want, what := "", ""
			switch {
			case i < len(flat) && (mid[0] < .2 || mid[0] > 1.8) && (mid[1] < .4 || mid[1] > .8): // not where the rail meets it
				want, what = "up", "a leg"
			case i < len(flat) && mid[0] > .3 && mid[0] < 1.7:
				want, what = "across", "the rail"
			case i >= len(flat) && f[0][1] == 1.05 && f[1][1] == 1.05 && f[2][1] == 1.05:
				want, what = "across", "the top"
			}
			if got := runs(i); want != "" && got != want {
				wrong[what+" "+got]++
			}
		}
		if len(wrong) > 0 {
			t.Errorf("turned by %.0f degrees: the grain runs wrong on %v", by, wrong)
		}
	}
	// a box that stands askew: the picture goes on round its corners, at its real size
	box := finer(slab(vec3{-1, 0, -.6}, vec3{1, 3, .6}), 2)
	sin, cos := math.Sincos(-32 * math.Pi / 180)
	for i := range box {
		for k, p := range box[i] {
			box[i][k] = vec3{p[0]*cos + p[2]*sin, p[1], p[2]*cos - p[0]*sin}
		}
	}
	now, _, err := covered(testMesh(t, []testPart{{tris: box}}, false), testCoat(t, color.NRGBA{200, 200, 200, 255}, false), false)
	if err != nil {
		t.Fatal(err)
	}
	parts, _ := cornersOf(t, now)
	for i := 0; i < len(parts[0]); i += 3 {
		for k := range 3 {
			a, b := parts[0][i+k], parts[0][i+(k+1)%3]
			far := math.Sqrt(math.Pow(float64(a.at[0]-b.at[0]), 2) + math.Pow(float64(a.at[1]-b.at[1]), 2) + math.Pow(float64(a.at[2]-b.at[2]), 2))
			if on := math.Hypot(float64(a.uv[0]-b.uv[0]), float64(a.uv[1]-b.uv[1])); math.Abs(on/far-1) > 0.17 {
				t.Fatalf("askew: a side %.2f m long takes %.2f of a picture that's 1 m wide", far, on)
			}
		}
	}
}

// A part that stands mirrored in the scene is as light as it is by itself.
func TestAMirroredPartIsNotDark(t *testing.T) {
	part := coatPart{at: nil}
	for _, tri := range ball(vec3{}, 1, 12) {
		for _, p := range tri {
			part.order = append(part.order, uint32(len(part.at)))
			part.at = append(part.at, vec3{-p[0], p[1], p[2]})
			part.points = append(part.points, [3]float32{float32(p[0]), float32(p[1]), float32(p[2])})
		}
	}
	part.mirrored = true
	light := newCoatMesh([]coatPart{part}).folds(0.3, 0.1)
	for i, v := range light {
		if v < 200 {
			t.Fatalf("a mirrored ball is dark: %d at %d", v, i)
		}
	}
	js := func(scale string) []byte {
		glb := testMesh(t, []testPart{{tris: ball(vec3{}, 1, 6)}}, false)
		j, bin, _ := glbParts(glb)
		var doc map[string]any
		json.Unmarshal(j, &doc)
		var s any
		json.Unmarshal([]byte(scale), &s)
		doc["nodes"].([]any)[0].(map[string]any)["scale"] = s
		out, _ := writeGLB(doc, bin)
		return out
	}
	for scale, want := range map[string]bool{`[-1,1,1]`: true, `[1,1,1]`: false, `[-1,-1,1]`: false} {
		j, bin, _ := glbParts(js(scale))
		var doc coatDoc
		var d skinDoc
		json.Unmarshal(j, &doc)
		json.Unmarshal(j, &d)
		parts, _, err := doc.toCover(&d, bin)
		if err != nil || parts[0].mirrored != want {
			t.Errorf("%s: mirrored %v, %v", scale, parts[0].mirrored, err)
		}
	}
}
