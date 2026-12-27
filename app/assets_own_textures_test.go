package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func pluginOf(id string, kinds []string, caps ...string) PluginInfo {
	return PluginInfo{ID: id, Have: true, TaskKinds: kinds, Caps: caps, Accepts: []string{"image/png"}, Produces: []string{"model/gltf-binary"}}
}

// Of a computer's 3D Heads the one whose models come with good textures makes the props, whichever is listed first.
func TestTheHeadThatPaintsWellMakesTheShapes(t *testing.T) {
	comfy := pluginOf("comfyui-3d", []string{"mesh-generation"}, "image-to-3d", "textured-3d", "text-to-3d", "upright")
	plain := pluginOf("hunyuan3d-win", []string{"mesh-generation"}, "mesh-gen", "image-to-3d")
	mac := pluginOf("hunyuan3d-mac", []string{"mesh-generation"}, "mesh-gen", "image-to-3d", "pbr-texture")
	bare := pluginOf("hunyuan3d-mac", []string{"mesh-generation"}, "mesh-gen", "image-to-3d")
	old := pluginOf("hunyuan3d-glb-mac", []string{"3d", "mesh"})
	own := pluginOf("my-3d", []string{"3d"}, "textured-3d")
	for _, c := range []struct {
		what   string
		has    []PluginInfo
		mesh   string
		paints bool
	}{
		{"FX4", []PluginInfo{comfy, plain}, "comfyui-3d", true},
		{"FX4, the other way round", []PluginInfo{plain, comfy}, "comfyui-3d", true},
		{"a Mac, whose paint only lies upside down", []PluginInfo{old, mac}, "hunyuan3d-mac", true},
		{"the same, listed the other way", []PluginInfo{mac, old}, "hunyuan3d-mac", true},
		{"a Mac without the part that paints", []PluginInfo{old, bare}, "hunyuan3d-mac", false},
		{"one that paints well, but names its job its own way", []PluginInfo{plain, own}, "my-3d", true},
		{"the same, listed the other way", []PluginInfo{own, plain}, "my-3d", true},
		{"two that paint well", []PluginInfo{own, comfy}, "comfyui-3d", true},
	} {
		var m assetMaker
		if m.add(c.has); m.Mesh != c.mesh || m.Paints != c.paints {
			t.Errorf("%s: %q makes the shapes, paints: %v; want %q, %v", c.what, m.Mesh, m.Paints, c.mesh, c.paints)
		}
	}
}

// A prop keeps the textures it came with where its Head paints well, and is painted from its picture where it doesn't.
func TestAPropKeepsTheTexturesOfAHeadThatPaintsWell(t *testing.T) {
	for _, c := range []struct {
		device string
		paints bool
		asked  string
		own    int
	}{{"fx4", true, `{"faces":20000,"texture":true}`, 20000}, {"fx2", false, `{"texture":false}`, 0}} {
		pic := propPicture(t)
		glb, _, err := cardGLB("x", mustCut(t), 2)
		if err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		var asked string
		var job finishJob
		run := &assetRun{
			makers: []assetMaker{{Name: "Studio", Image: "pic"}, {Device: c.device, Name: strings.ToUpper(c.device), Mesh: "mesh", Paints: c.paints}},
			run: func(_ context.Context, m assetMaker, head string, input []byte, _ func(string, float64)) ([]StepFile, string, error) {
				if head != "mesh" {
					return []StepFile{{Name: "p.png", Data: pic}}, "", nil
				}
				var in struct{ Options json.RawMessage }
				json.Unmarshal(input, &in)
				mu.Lock()
				asked = string(in.Options)
				mu.Unlock()
				return []StepFile{{Name: "m.glb", Data: glb}}, "", nil
			},
			finish: func(_ context.Context, mesh, _ []byte, j finishJob, _ func(string)) ([]byte, finishFacts, error) {
				mu.Lock()
				job = j
				mu.Unlock()
				return mesh, finishFacts{Size: [3]float64{1, 1, 1}, Triangles: 10, Outline: .9}, nil
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		made := run.Make(ctx, []assetAsk{{Name: "crate", Kind: kindObject, Look: "an old crate", Size: 1}})
		cancel()
		if len(made) != 1 || made[0].err != nil {
			t.Fatalf("%s: %+v", c.device, made)
		}
		if asked != c.asked || job.Own != c.own || job.Triangles != 8000 {
			t.Errorf("%s: its Head was asked with %s, want %s; finished with own %d (want %d), triangles %d", c.device, asked, c.asked, job.Own, c.own, job.Triangles)
		}
	}
}

// boxGLB is a box 1 x 2 x 0.5, all metal, painted red with a picture of side pixels a side, or bare (side 0). With
// bumps that picture is only its normal map.
func boxGLB(t *testing.T, side int, bumps bool) []byte {
	return anyBox(t, [3]float32{1, 2, .5}, 0, side, bumps, nil)
}

// anyBox is a box of any size, turned by yaw about its upright axis. With a paint each side has a colour of its own at
// every place: a cell of the picture, three to a row (front, back, right / left, top, bottom).
func anyBox(t *testing.T, size [3]float32, yaw float64, side int, bumps bool, paint func(face int, u, v float64) color.NRGBA) []byte {
	t.Helper()
	w, h, d := size[0]/2, size[1], size[2]/2
	var bin bytes.Buffer
	var views, accessors []any
	add := func(v any, count, comp int, typ string, more map[string]any) {
		start := bin.Len()
		binary.Write(&bin, binary.LittleEndian, v)
		views = append(views, map[string]any{"buffer": 0, "byteOffset": start, "byteLength": bin.Len() - start})
		for bin.Len()%4 != 0 {
			bin.WriteByte(0)
		}
		if count > 0 {
			a := map[string]any{"bufferView": len(views) - 1, "componentType": comp, "count": count, "type": typ}
			for k, x := range more {
				a[k] = x
			}
			accessors = append(accessors, a)
		}
	}
	var pos, nrm, uv []float32
	var idx []uint16
	sin, cos := float32(math.Sin(yaw*math.Pi/180)), float32(math.Cos(yaw*math.Pi/180))
	lo, hi := [3]float32{9, 9, 9}, [3]float32{-9, -9, -9}
	for face, f := range [][3][3]float32{ // each face: its middle, and its two half sides (their product points out)
		{{0, h / 2, d}, {w, 0, 0}, {0, h / 2, 0}}, {{0, h / 2, -d}, {-w, 0, 0}, {0, h / 2, 0}}, {{w, h / 2, 0}, {0, 0, -d}, {0, h / 2, 0}},
		{{-w, h / 2, 0}, {0, 0, d}, {0, h / 2, 0}}, {{0, h, 0}, {w, 0, 0}, {0, 0, -d}}, {{0, 0, 0}, {w, 0, 0}, {0, 0, d}},
	} {
		for i, p := range f { // turned
			f[i] = [3]float32{p[0]*cos + p[2]*sin, p[1], p[2]*cos - p[0]*sin}
		}
		n := [3]float32{f[1][1]*f[2][2] - f[1][2]*f[2][1], f[1][2]*f[2][0] - f[1][0]*f[2][2], f[1][0]*f[2][1] - f[1][1]*f[2][0]}
		l := float32(math.Sqrt(float64(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])))
		at := uint16(len(pos) / 3)
		for _, c := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
			for k := range 3 {
				p := f[0][k] + c[0]*f[1][k] + c[1]*f[2][k]
				pos, lo[k], hi[k] = append(pos, p), min(lo[k], p), max(hi[k], p)
				nrm = append(nrm, n[k]/l)
			}
			at := [2]float32{(c[0] + 1) / 2, (1 - c[1]) / 2}
			if paint != nil {
				at = [2]float32{(float32(face%3) + at[0]) / 3, (float32(face/3) + at[1]) / 2}
			}
			uv = append(uv, at[0], at[1])
		}
		idx = append(idx, at, at+1, at+2, at, at+2, at+3)
	}
	add(pos, 24, 5126, "VEC3", map[string]any{"min": lo[:], "max": hi[:]})
	add(nrm, 24, 5126, "VEC3", nil)
	add(uv, 24, 5126, "VEC2", nil)
	add(idx, len(idx), 5123, "SCALAR", nil)
	prim := map[string]any{"attributes": map[string]int{"POSITION": 0, "NORMAL": 1, "TEXCOORD_0": 2}, "indices": 3}
	doc := map[string]any{"asset": map[string]any{"version": "2.0"}, "scene": 0, "scenes": []any{map[string]any{"nodes": []int{0}}}, "nodes": []any{map[string]any{"mesh": 0, "name": "box"}},
		"meshes": []any{map[string]any{"primitives": []any{prim}}}}
	if side > 0 {
		im := image.NewRGBA(image.Rect(0, 0, side, side))
		for i := range side * side {
			im.Set(i%side, i/side, color.RGBA{200, uint8(i % 40), 20, 255})
			if paint != nil {
				u, v := 3*(float64(i%side)+.5)/float64(side), 2*(float64(i/side)+.5)/float64(side)
				im.Set(i%side, i/side, paint(int(u)+3*int(v), u-math.Floor(u), v-math.Floor(v)))
			}
		}
		var p bytes.Buffer
		png.Encode(&p, im)
		add(p.Bytes(), 0, 0, "", nil)
		prim["material"] = 0
		m := map[string]any{"name": "itsown", "pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]int{"index": 0}, "metallicFactor": 1, "roughnessFactor": .4}}
		if bumps {
			m = map[string]any{"name": "itsown", "normalTexture": map[string]int{"index": 0}}
		}
		doc["materials"] = []any{m}
		doc["textures"], doc["images"] = []any{map[string]int{"source": 0}}, []any{map[string]any{"bufferView": len(views) - 1, "mimeType": "image/png"}}
	}
	doc["bufferViews"], doc["accessors"], doc["buffers"] = views, accessors, []any{map[string]int{"byteLength": bin.Len()}}
	b, err := writeGLB(doc, bin.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Real Blender: a model that came painted keeps its own picture, made small, its metal toned down, and is sized and set
// on the ground as any other; one that came bare is painted from its picture after all.
func TestRealBlenderKeepsAModelsOwnTextures(t *testing.T) {
	blender := testBlender(t)
	photo := image.NewNRGBA(image.Rect(0, 0, 100, 200)) // its front: twice as high as wide, and green
	for i := range 100 * 200 {
		photo.Set(i%100, i/100, color.NRGBA{30, 160, 40, 255})
	}
	var p bytes.Buffer
	png.Encode(&p, photo)
	type part struct {
		Name string
		Pbr  struct {
			MetallicFactor   *float64
			BaseColorTexture *struct{ Index int }
		} `json:"pbrMetallicRoughness"`
	}
	for _, c := range []struct {
		what   string
		side   int
		bumps  bool
		own    int
		kept   bool
		metal  float64
		called string
	}{
		{"painted, and it paints well", 1500, false, 20000, true, 0.5, "itsown"},
		{"painted, but patchy", 1500, false, 0, false, 0, "asset"},
		{"it came bare all the same", 0, false, 20000, false, 0, "asset"},
		{"it has bumps, but no colours", 64, true, 20000, false, 0, "asset"},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		glb, facts, err := finishProp(ctx, blender, boxGLB(t, c.side, c.bumps), p.Bytes(), finishJob{Kind: kindObject, Size: 3, Facing: "right", Triangles: 8000, Own: c.own, Texture: 256}, nil)
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		var doc struct {
			Materials []part
			Images    []struct {
				BufferView int
				MimeType   string
			}
			BufferViews []struct{ ByteOffset, ByteLength int }
			Meshes      []struct {
				Primitives []struct{ Attributes map[string]int }
			}
			Accessors []struct{ BufferView, Count int }
		}
		n := int(binary.LittleEndian.Uint32(glb[12:]))
		if err := json.Unmarshal(glb[20:20+n], &doc); err != nil {
			t.Fatal(err)
		}
		if facts.Own != c.kept || len(doc.Materials) != 1 || doc.Materials[0].Name != c.called || doc.Materials[0].Pbr.BaseColorTexture == nil || len(doc.Images) != 1 {
			t.Errorf("%s: own %v, materials %+v, %d pictures", c.what, facts.Own, doc.Materials, len(doc.Images))
			continue
		}
		metal := 1.0 // glTF's own default
		if m := doc.Materials[0].Pbr.MetallicFactor; m != nil {
			metal = *m
		}
		if metal != c.metal {
			t.Errorf("%s: metal %v, want %v", c.what, metal, c.metal)
		}
		if facts.Size != [3]float64{1.5, 3, 0.75} || facts.Triangles != 12 {
			t.Errorf("%s: %v, %d triangles", c.what, facts.Size, facts.Triangles)
		}
		// On its own textures every point keeps its place: here each side of the box shows the whole picture.
		uv, corners := doc.Accessors[doc.Meshes[0].Primitives[0].Attributes["TEXCOORD_0"]], 0
		for i := range uv.Count * 2 {
			if f := math.Float32frombits(binary.LittleEndian.Uint32(glb[28+n+doc.BufferViews[uv.BufferView].ByteOffset+4*i:])); f < .001 || f > .999 {
				corners++
			}
		}
		if (corners == uv.Count*2) != c.kept {
			t.Errorf("%s: %d of %d places in the picture are its corners", c.what, corners, uv.Count*2)
		}
		v := doc.BufferViews[doc.Images[0].BufferView]
		pic := glb[28+n+v.ByteOffset:][:v.ByteLength]
		if w, h := imageSize(pic); w != 256 || h != 256 {
			t.Errorf("%s: its picture is %d x %d, %s", c.what, w, h, doc.Images[0].MimeType)
		}
	}
}

// sidePaint is a box's paint: its front is half blue and half yellow, side by side, its back green above red, its other
// sides plain.
func sidePaint(face int, u, v float64) color.NRGBA {
	switch {
	case face == 0 && u < .5:
		return color.NRGBA{30, 60, 200, 255}
	case face == 0:
		return color.NRGBA{230, 200, 40, 255}
	case face == 1 && v < .5:
		return color.NRGBA{30, 150, 50, 255}
	case face == 1:
		return color.NRGBA{200, 40, 30, 255}
	}
	return [6]color.NRGBA{2: {90, 90, 90, 255}, 3: {160, 120, 90, 255}, 4: {230, 230, 230, 255}, 5: {20, 20, 20, 255}}[face]
}

// boxPhoto is a photo of anyBox (not turned) with sidePaint, cut out: from theta degrees round to its left side (0 in
// front of it) and phi above. A lamp makes every colour lighter than the box's own.
func boxPhoto(t *testing.T, size [3]float32, theta, phi float64) []byte {
	t.Helper()
	return boxPhotoOf(t, size, theta, phi, func(face int, u, v float64) color.NRGBA {
		c := sidePaint(face, u, v)
		return color.NRGBA{c.R/2 + 110, c.G/2 + 110, c.B/2 + 110, 255}
	})
}

// boxPhotoOf is a photo of anyBox with any paint, as it is.
func boxPhotoOf(t *testing.T, size [3]float32, theta, phi float64, paint func(face int, u, v float64) color.NRGBA) []byte {
	t.Helper()
	th, ph := theta*math.Pi/180, phi*math.Pi/180
	toward := [3]float64{math.Sin(th) * math.Cos(ph), math.Sin(ph), math.Cos(th) * math.Cos(ph)}
	right := [3]float64{math.Cos(th), 0, -math.Sin(th)}
	up := [3]float64{-math.Sin(th) * math.Sin(ph), math.Cos(ph), -math.Cos(th) * math.Sin(ph)}
	half := [3]float64{float64(size[0]) / 2, float64(size[1]) / 2, float64(size[2]) / 2}
	dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	var wide, high float64 // half of the picture
	for k := range 3 {
		wide, high = wide+half[k]*math.Abs(right[k]), high+half[k]*math.Abs(up[k])
	}
	const px = 300
	im := image.NewNRGBA(image.Rect(0, 0, px, int(px*high/wide)))
	for i := range im.Rect.Dx() * im.Rect.Dy() {
		a, b := (2*(float64(i%px)+.5)/px-1)*wide, (1-2*(float64(i/px)+.5)/float64(im.Rect.Dy()))*high
		from := [3]float64{a*right[0] + b*up[0] + 50*toward[0], a*right[1] + b*up[1] + 50*toward[1], a*right[2] + b*up[2] + 50*toward[2]}
		best, face, u, v := math.Inf(1), -1, 0., 0.
		for f, side := range [][3][3]float64{ // its way out, and the picture's right and up on it
			{{0, 0, 1}, {1, 0, 0}, {0, 1, 0}}, {{0, 0, -1}, {-1, 0, 0}, {0, 1, 0}}, {{1, 0, 0}, {0, 0, -1}, {0, 1, 0}},
			{{-1, 0, 0}, {0, 0, 1}, {0, 1, 0}}, {{0, 1, 0}, {1, 0, 0}, {0, 0, -1}}, {{0, -1, 0}, {1, 0, 0}, {0, 0, 1}},
		} {
			away := dot(side[0], toward)
			if away <= 1e-9 {
				continue
			}
			reach := func(n [3]float64) float64 { return math.Abs(n[0]*half[0] + n[1]*half[1] + n[2]*half[2]) }
			far := (dot(side[0], from) - reach(side[0])) / away
			at := [3]float64{from[0] - far*toward[0], from[1] - far*toward[1], from[2] - far*toward[2]}
			x, y := dot(at, side[1])/reach(side[1]), dot(at, side[2])/reach(side[2])
			if far < best && math.Abs(x) <= 1 && math.Abs(y) <= 1 {
				best, face, u, v = far, f, (x+1)/2, (1-y)/2
			}
		}
		if face >= 0 {
			im.SetNRGBA(i%px, i/px, paint(face, u, v))
		}
	}
	b, err := encodePNG(im)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// facesFront is the side of anyBox that a finished one turns to +Z: a cell of its picture.
func facesFront(t *testing.T, glb []byte) int {
	t.Helper()
	var doc struct {
		Meshes []struct {
			Primitives []struct {
				Attributes map[string]int
				Indices    int
			}
		}
		Accessors   []struct{ BufferView, ByteOffset, ComponentType, Count int }
		BufferViews []struct{ ByteOffset int }
	}
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	if err := json.Unmarshal(glb[20:20+n], &doc); err != nil {
		t.Fatal(err)
	}
	p := doc.Meshes[0].Primitives[0]
	at := func(accessor int) []byte {
		a := doc.Accessors[accessor]
		return glb[28+n+doc.BufferViews[a.BufferView].ByteOffset+a.ByteOffset:]
	}
	num := func(b []byte, i int) float64 {
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:])))
	}
	pos, uv, idx := at(p.Attributes["POSITION"]), at(p.Attributes["TEXCOORD_0"]), at(p.Indices)
	front, cell := math.Inf(-1), -1
	for i := range doc.Accessors[p.Attributes["POSITION"]].Count {
		front = max(front, num(pos, 3*i+2))
	}
	for i := 0; i+2 < doc.Accessors[p.Indices].Count; i += 3 {
		var u, v, z float64
		for k := range 3 {
			j := int(binary.LittleEndian.Uint16(idx[2*(i+k):]))
			if doc.Accessors[p.Indices].ComponentType == 5125 {
				j = int(binary.LittleEndian.Uint32(idx[4*(i+k):]))
			}
			u, v, z = u+num(uv, 2*j)/3, v+num(uv, 2*j+1)/3, z+num(pos, 3*j+2)/3
		}
		if z > front-1e-3 {
			cell = int(u*3) + 3*int(v*2)
		}
	}
	return cell
}

// Real Blender: a tool that brings its own textures gives a model as its picture shows it, facing the camera. So a
// vehicle that was drawn from its front corner stands askew in its file: it ends up with its front to +Z and its length
// along it, though its outline is the same from the corner across.
func TestRealBlenderFindsTheFrontOfOneDrawnFromItsCorner(t *testing.T) {
	blender := testBlender(t)
	chest, wagon := [3]float32{1.2, .8, 1}, [3]float32{1, .9, 2.4}
	for _, c := range []struct {
		what       string
		kind       string
		size       [3]float32
		yaw        float64
		theta, phi float64
		facing     string
		front      int
	}{
		{"a chest from the front", kindObject, chest, 0, 0, 0, "right", 0},
		{"a chest a little from the side", kindObject, chest, 20, -20, 8, "right", 0},
		{"a chest seen well from its side, by a tool that squares it up itself", kindObject, chest, 0, -60, 8, "right", 0},
		{"a chest that looks more like it does from behind", kindObject, chest, 0, 155, 8, "right", 0},
		{"a chest drawn from its side", kindObject, chest, 0, -90, 0, "right", 0},
		{"a wagon from its front corner", kindVehicle, wagon, 45, -45, 22, "right", 0},
		{"the same from its other front corner", kindVehicle, wagon, -40, 40, 22, "left", 0},
		{"a wagon from behind", kindVehicle, wagon, -130, 130, 22, "left", 0},
		{"exactly from the side", kindVehicle, wagon, 90, -90, 0, "right", 0},
		{"from its corner, by a tool that squares it up itself", kindVehicle, wagon, 0, -45, 22, "right", 0},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		glb, facts, err := finishProp(ctx, blender, anyBox(t, c.size, c.yaw, 600, false, sidePaint), boxPhoto(t, c.size, c.theta, c.phi), finishJob{Kind: c.kind, Size: 3, Facing: c.facing, Triangles: 8000, Own: 20000, Texture: 512}, nil)
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if c.kind == kindObject && max(facts.Turned, -facts.Turned) > 84 {
			t.Errorf("%s: its colours are held to what the drawing shows of another side (%d)", c.what, facts.Turned)
		}
		if got := facesFront(t, glb); got != c.front {
			t.Errorf("%s: side %d is in front, want %d (turned %d, outline %v)", c.what, got, c.front, facts.Turned, facts.Outline)
		}
		if w := facts.Size; c.kind == kindVehicle && (w[2] != 3 || math.Abs(w[0]-1.25) > .02) {
			t.Errorf("%s: %v, want 1.25 wide and 3 long", c.what, w)
		}
	}
}

// Real Blender: a samurai helmet's outline fitted better from behind, so it was finished with its back to the front
// (Dec 26 2026). A tool that brings its own textures gives a thing with its front where the picture has it, and only from
// there are its colours held to the drawing's.
func TestRealBlenderKeepsTheFrontAThingCameWith(t *testing.T) {
	blender := testBlender(t)
	glb := anyBox(t, [3]float32{1, 1, .4}, 0, 64, false, sidePaint)
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	for i := range 24 { // it leans over to one side, which its outline shows
		if at := glb[28+n+12*i:]; math.Float32frombits(binary.LittleEndian.Uint32(at[4:])) > .5 {
			binary.LittleEndian.PutUint32(at, math.Float32bits(math.Float32frombits(binary.LittleEndian.Uint32(at))+.8))
		}
	}
	im := image.NewNRGBA(image.Rect(0, 0, 360, 200)) // and here to the other, as it would from behind
	for y := range 200 {
		for x := range 200 {
			im.SetNRGBA(x+y*160/200, y, color.NRGBA{150, 150, 150, 255})
		}
	}
	photo, err := encodePNG(im)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, facts, err := finishProp(ctx, blender, glb, photo, finishJob{Kind: kindObject, Size: 1, Facing: "right", Triangles: 8000, Own: 20000, Texture: 256}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := facesFront(t, out); got != 0 || max(facts.Turned, -facts.Turned) > 90 {
		t.Errorf("side %d is in front, seen from %d degrees", got, facts.Turned)
	}
}

// The shapes are left to a computer whose 3D Head paints well: the others help once many are waiting, with what it
// failed at, and when none does.
func TestShapesAreLeftToTheHeadThatPaintsWell(t *testing.T) {
	studio := assetMaker{Name: "Studio", Image: "pic", Draw: "pic", Mesh: "hy", Rig: "rig"}
	fx2 := assetMaker{Device: "fx2", Name: "FX2", Image: "pic", Mesh: "hy"}
	fx4 := assetMaker{Device: "fx4", Name: "FX4", Image: "comfy", Mesh: "comfy-3d", Paints: true}
	step := func(i int, kind string, assetKind string) *assetStep {
		return &assetStep{job: &assetJob{idx: i, made: assetMade{assetAsk: assetAsk{Name: string(rune('a' + i)), Kind: assetKind}}}, kind: kind, avoid: map[string]bool{}}
	}
	shapes := func(n int) (out []*assetStep) {
		for i := range n {
			out = append(out, step(i, "mesh", kindObject))
		}
		return
	}
	pick := func(r *assetRun, m assetMaker, ready ...*assetStep) string {
		r.setup()
		r.ready = ready
		if s := r.nextLocked(m); s != nil {
			return s.kind + " " + s.job.made.Name
		}
		return "nothing"
	}
	all := &assetRun{makers: []assetMaker{studio, fx2, fx4}}
	for _, c := range []struct {
		n    int
		m    assetMaker
		want string
	}{{4, fx2, "nothing"}, {4, studio, "nothing"}, {4, fx4, "mesh a"}, {5, fx2, "mesh a"}, {5, studio, "mesh a"}} {
		if got := pick(all, c.m, shapes(c.n)...); got != c.want {
			t.Errorf("%d shapes waiting: %s takes %s, want %s", c.n, c.m.Name, got, c.want)
		}
	}
	failed := shapes(2)
	failed[1].avoid["fx4"] = true
	if got := pick(all, fx2, failed...); got != "mesh b" {
		t.Errorf("what FX4 failed at: FX2 takes %s", got)
	}
	if got := pick(&assetRun{makers: []assetMaker{studio, fx2}}, fx2, shapes(1)...); got != "mesh a" {
		t.Errorf("where none paints well: %s", got)
	}
	// FX2 waits for nothing then, so it isn't fed with pictures before the next character's drawing.
	shapesOnly := &assetRun{makers: []assetMaker{studio, {Device: "fx2", Name: "FX2", Mesh: "hy"}, fx4}}
	if got := pick(shapesOnly, studio, step(0, "draw", kindCharacter), step(1, "picture", kindObject), step(2, "mesh", kindObject)); got != "draw a" {
		t.Errorf("the Studio takes %s", got)
	}
	// This computer paints well, but an engine writes here: FX2 makes them meanwhile.
	writing := true
	mine := &assetRun{makers: []assetMaker{{Name: "Studio", Mesh: "comfy-3d", Paints: true}, fx2}, spare: func() bool { return writing }}
	if got := pick(mine, fx2, shapes(1)...); got != "mesh a" {
		t.Errorf("while an engine writes on the computer that paints well: %s", got)
	}
	writing = false
	if got := pick(mine, fx2, shapes(1)...); got != "nothing" {
		t.Errorf("once it doesn't: %s", got)
	}

	// One that takes long there is made by another computer too, but only after a good while.
	for _, c := range []struct {
		own   bool
		since time.Duration
		want  bool
	}{{true, 5 * time.Minute, false}, {true, 11 * time.Minute, true}, {false, 5 * time.Minute, true}} {
		s := step(0, "mesh", kindObject)
		s.lane, s.began, s.own = "fx4", time.Now().Add(-c.since), c.own
		all.going = []*assetStep{s}
		if got := all.secondLocked(fx2) != nil; got != c.want {
			t.Errorf("at it for %s (with its own textures: %v): made a second time: %v", c.since, c.own, got)
		}
	}

	// The model hears who makes them, and how long that takes.
	props := func(n int) (out []assetAsk) {
		for i := range n {
			out = append(out, assetAsk{Name: string(rune('a' + i)), Kind: kindObject})
		}
		return
	}
	if got := makersWords(props(3), all.makers, false); got != "(the pictures on FX2 and FX4 and the 3D shapes on FX4; the rest on this computer)" {
		t.Error(got)
	}
	if got := makersWords(props(6), all.makers, false); got != "(the pictures and 3D shapes on FX2 and FX4; the rest on this computer)" {
		t.Error(got)
	}
	for _, c := range []struct {
		n      int
		makers []assetMaker
		want   string
	}{{3, all.makers, "about 3, one after the other"}, {6, all.makers, "about 2, "}, {3, []assetMaker{studio, fx2}, "about 2, "}, {0, []assetMaker{studio, fx2}, "about 2, "}} {
		if got := propTime(props(c.n), c.makers); !strings.HasPrefix(got, "a 3D prop "+c.want) {
			t.Errorf("%d props, %d computers: %q", c.n, len(c.makers), got)
		}
	}
}

// For a 3D Head that brings its own textures a vehicle is drawn from its front corner, once; for the others exactly from
// the side, and once more when it wasn't.
func TestAVehicleIsDrawnFromItsCornerForAHeadThatPaintsWell(t *testing.T) {
	pic := propPicture(t)
	glb, _, err := cardGLB("x", mustCut(t), 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ paints, sees bool }{{true, true}, {false, true}, {true, false}} {
		paints := c.paints
		var mu sync.Mutex
		var asked []string
		var faces string
		run := &assetRun{
			makers: []assetMaker{{Name: "Studio", Image: "pic"}, {Device: "fx4", Name: "FX4", Mesh: "mesh", Paints: paints}},
			run: func(_ context.Context, m assetMaker, head string, input []byte, _ func(string, float64)) ([]StepFile, string, error) {
				if head == "mesh" {
					return []StepFile{{Name: "m.glb", Data: glb}}, "", nil
				}
				var in struct{ Request string }
				json.Unmarshal(input, &in)
				mu.Lock()
				asked = append(asked, in.Request)
				mu.Unlock()
				return []StepFile{{Name: "p.png", Data: pic}}, "", nil
			},
			look: func(context.Context, string, []byte) (assetSeen, bool) { return assetSeen{Facing: "left"}, c.sees }, // seen at an angle
			finish: func(_ context.Context, mesh, _ []byte, j finishJob, _ func(string)) ([]byte, finishFacts, error) {
				mu.Lock()
				if j.Kind == kindVehicle {
					faces = j.Facing
				}
				mu.Unlock()
				return mesh, finishFacts{Size: [3]float64{1, 1, 1}, Triangles: 10, Outline: .9}, nil
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		made := run.Make(ctx, []assetAsk{{Name: "tractor", Kind: kindVehicle, Look: "A red tractor.", Size: 3}, {Name: "crate", Kind: kindObject, Look: "an old crate", Size: 1}})
		cancel()
		if len(made) != 2 || made[0].err != nil || made[1].err != nil {
			t.Fatalf("paints well: %v: %+v", paints, made)
		}
		var tractor []string
		for _, w := range asked {
			if strings.Contains(w, "tractor") {
				tractor = append(tractor, w)
			} else if !strings.Contains(w, "exact front view") {
				t.Errorf("the crate: %s", w)
			}
		}
		if want := map[bool]int{true: 1, false: 2}[paints]; len(tractor) != want {
			t.Errorf("paints well: %v: drawn %d times, want %d", paints, len(tractor), want)
		}
		start := map[bool]string{true: "Three-quarter view of a red tractor, any windows of black opaque glass, photographed from its front right corner and from a little above, ", false: "Side profile view of a red tractor, photographed exactly from the side, "}[paints]
		if !strings.HasPrefix(tractor[0], start) || !strings.Contains(tractor[0], "plain pure white background") {
			t.Errorf("paints well: %v: asked for %q", paints, tractor[0])
		}
		if want := map[bool]string{true: "left", false: "right"}[c.sees]; faces != want {
			t.Errorf("paints well: %v, looked at: %v: it faces %s", paints, c.sees, faces)
		}
		if !c.sees && made[0].made.Warning != "the vision model didn't look at it (no room beside a running engine, or no answer), so it's assumed to face right in its picture." {
			t.Errorf("nothing looked at it: %q", made[0].made.Warning)
		}
	}
}

// Real Blender: a thing that doesn't fill its box, a statue say, isn't turned to make it fit one: only its picture says
// which way it faces.
func TestRealBlenderLeavesWhatIsNoBoxAsItCame(t *testing.T) {
	blender := testBlender(t)
	size := [3]float32{1.2, 1, .8}
	glb := anyBox(t, size, 20, 64, false, sidePaint)
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	for i := range 24 { // its places come first in the file: the upper ones all go to one point
		at := glb[28+n+12*i:]
		if y := math.Float32frombits(binary.LittleEndian.Uint32(at[4:])); y > .5 {
			binary.LittleEndian.PutUint32(at, 0)
			binary.LittleEndian.PutUint32(at[8:], 0)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	_, facts, err := finishProp(ctx, blender, glb, boxPhoto(t, size, -20, 0), finishJob{Kind: kindObject, Size: 3, Facing: "right", Triangles: 8000, Own: 20000, Texture: 256}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if w := max(facts.Size[0], facts.Size[2]) / min(facts.Size[0], facts.Size[2]); w > 1.4 {
		t.Errorf("it was squared up: %v", facts.Size)
	}
}

// boxColours is the colour in the middle of each side's cell, as the finished file holds it.
func boxColours(t *testing.T, glb []byte) (out [6]color.NRGBA) {
	t.Helper()
	var doc struct {
		Images      []struct{ BufferView int }
		BufferViews []struct{ ByteOffset, ByteLength int }
	}
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	if err := json.Unmarshal(glb[20:20+n], &doc); err != nil {
		t.Fatal(err)
	}
	v := doc.BufferViews[doc.Images[0].BufferView]
	pic := glb[28+n+v.ByteOffset:][:v.ByteLength]
	im, _, err := image.Decode(bytes.NewReader(pic))
	if err != nil { // a WebP: macOS reads it
		at := filepath.Join(t.TempDir(), "colours.webp")
		if err := os.WriteFile(at, pic, 0o600); err != nil {
			t.Fatal(err)
		}
		if im, err = sipsCopy(context.Background(), at, fileFacts{}); err != nil {
			t.Skipf("nothing here reads its picture: %v", err)
		}
	}
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	for i := range out {
		out[i] = color.NRGBAModel.Convert(im.At(w*(2*(i%3)+1)/6, h*(2*(i/3)+1)/4)).(color.NRGBA)
	}
	return out
}

// Real Blender: a tool that paints a model guesses its colours, and is often off (an orange loader came yellow). Its hues
// are turned to the drawing's, on the sides the drawing doesn't show as well; what's grey stays grey, what's right stays
// as it is, and so does what the drawing says nothing clear about.
func TestRealBlenderHoldsAModelsColoursToItsDrawing(t *testing.T) {
	blender := testBlender(t)
	yellow, orange, grey, blue := color.NRGBA{195, 129, 20, 255}, color.NRGBA{226, 117, 57, 255}, color.NRGBA{90, 90, 90, 255}, color.NRGBA{40, 70, 190, 255}
	sides := func(front, left, top, others color.NRGBA) func(int, float64, float64) color.NRGBA {
		return func(face int, _, _ float64) color.NRGBA {
			return [6]color.NRGBA{front, others, others, left, top, others}[face]
		}
	}
	halves := func(face int, u, _ float64) color.NRGBA { // its yellow is drawn red here and green there
		if u < .5 {
			return color.NRGBA{200, 60, 40, 255}
		}
		return color.NRGBA{90, 160, 40, 255}
	}
	gold, green := color.NRGBA{190, 150, 40, 255}, color.NRGBA{40, 120, 50, 255}
	trimmed := func(at float64) func(int, float64, float64) color.NRGBA { // a green box with a gold line down the middle of each side, or beside it
		return func(face int, u, _ float64) color.NRGBA {
			if face == 3 {
				return grey
			}
			if math.Abs(u-at) < .08 {
				return gold
			}
			return green
		}
	}
	for _, c := range []struct {
		what        string
		came, drawn func(int, float64, float64) color.NRGBA
		want        [3]color.NRGBA // whose hue its front, its back (which the drawing doesn't show) and its top have then
		turned      float64
	}{
		{"an orange loader that came yellow", sides(yellow, grey, blue, yellow), sides(orange, grey, blue, orange), [3]color.NRGBA{orange, orange, blue}, -25},
		{"one that came right", sides(orange, grey, blue, orange), sides(orange, grey, blue, orange), [3]color.NRGBA{orange, orange, blue}, 0},
		{"one whose drawing shows it in two colours", sides(yellow, yellow, yellow, yellow), halves, [3]color.NRGBA{yellow, yellow, yellow}, 0},
		{"gold lines on green, drawn a little beside their place", trimmed(.5), trimmed(.7), [3]color.NRGBA{gold, gold, gold}, 0},
		{"one that's grey in its drawing", sides(yellow, grey, blue, yellow), sides(grey, grey, blue, grey), [3]color.NRGBA{yellow, yellow, blue}, 0},
	} {
		size := [3]float32{1, .9, 2.4}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		glb, facts, err := finishProp(ctx, blender, anyBox(t, size, 45, 600, false, c.came), boxPhotoOf(t, size, -45, 22, c.drawn), finishJob{Kind: kindVehicle, Size: 3, Facing: "right", Triangles: 8000, Own: 20000, Texture: 512}, nil)
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if math.Abs(facts.Hues-c.turned) > 3 {
			t.Errorf("%s: its hues were turned by %v, want %v", c.what, facts.Hues, c.turned)
		}
		got := boxColours(t, glb)
		for i, side := range []int{0, 1, 4} {
			h, strong := labHue(got[side])
			if want, _ := labHue(c.want[i]); strong < .05 || math.Abs(math.Mod(h-want+540, 360)-180) > 5 {
				t.Errorf("%s: side %d is %v, hue %.1f, want %.1f", c.what, side, got[side], h, want)
			}
		}
		if _, strong := labHue(got[3]); (strong < .02) != (c.came(3, 0, 0) == grey) {
			t.Errorf("%s: its left side is %v", c.what, got[3])
		}
	}
}

// What the step that turns a model's hues to its drawing's goes by, each rule on its own: squares in real Blender whose
// picture and drawing are both made up here.
func TestRealBlenderTurnsAHueOnlyWhereTheDrawingIsSure(t *testing.T) {
	blender := testBlender(t)
	b, err := os.ReadFile("asset_finish.py")
	if err != nil {
		t.Fatal(err)
	}
	_, step, ok := strings.Cut(string(b), "# ---------- a 3D tool's own colours, held to the drawing's ----------")
	step, _, ok2 := strings.Cut(step, "# ---------- size, pivot and facing ----------")
	if !ok || !ok2 {
		t.Fatal("asset_finish.py has no such step")
	}
	out := runBlender(t, blender, t.TempDir(), `import bpy
import numpy as np


def linear(c):
    return np.where(c <= 0.04045, c / 12.92, ((c + 0.055) / 1.055) ** 2.4)


def coords(me):
    co = np.empty(len(me.vertices) * 3, dtype=np.float32)
    me.vertices.foreach_get("co", co)
    return co.reshape(-1, 3)
`+step+`

N, PX = 40, 256
YELLOW, ORANGE, OLIVE, GREEN, LIME, GOLD, RED, BLUE, GREY = ([v / 255 for v in c] for c in (
    (195, 129, 20), (226, 117, 57), (150, 150, 30), (90, 160, 40), (140, 160, 30), (190, 150, 40), (200, 60, 40), (40, 70, 190), (90, 90, 90)))
PALE = list(from_looks(looks(np.array([ORANGE])) * [1.1, 0.5, 0.5])[0])  # orange, washed out
TINGED = list(from_looks(looks(np.array([YELLOW])) * [1, 0.2, 0.2])[0])  # a grey with a touch of yellow
SKY, SEA = (list(from_looks(np.array([[0.55, 0.11 * np.cos(np.radians(h)), 0.11 * np.sin(np.radians(h))]]))[0]) for h in (-93, -114))
u, v = (a.ravel() for a in np.meshgrid((np.arange(PX) + 0.5) / PX, (np.arange(PX) + 0.5) / PX))


def picture(*parts):
    """The first colour, and each further one where its condition holds; a fourth value is how much one sees of it."""
    px = np.ones((PX * PX, 4))
    px[:, :3] = parts[0]
    for where, colour in parts[1:]:
        px[where, :len(colour)] = colour
    return px


def square(came, drawn, seen=None, halves=False):
    """as_drawn on a square with this picture (or two of them, left and right, or one for both halves)."""
    at = (np.arange(N + 1)) / N
    co = [(x, y, 0) for y in at for x in at]
    me = bpy.data.meshes.new("square")
    me.from_pydata(co, [], [(y * (N + 1) + x, y * (N + 1) + x + 1, (y + 1) * (N + 1) + x + 1, (y + 1) * (N + 1) + x) for y in range(N) for x in range(N)])
    uv = me.uv_layers.new(name="UVMap")
    for l in me.loops:
        uv.data[l.index].uv = co[l.vertex_index][:2]
    images = []
    for px in came:
        im = bpy.data.images.new("its own", PX, PX)
        im.pixels.foreach_set(px.astype(np.float32).ravel())
        images.append(im)
    for k in range(2 if halves else 1):
        m = bpy.data.materials.new("m")
        m.use_nodes = True
        n = m.node_tree.nodes.new("ShaderNodeTexImage")
        n.image = images[k % len(images)]
        m.node_tree.links.new(n.outputs[0], m.node_tree.nodes["Principled BSDF"].inputs["Base Color"])
        me.materials.append(m)
    if halves:
        for f in me.polygons:
            f.material_index = int(f.center.x > 0.5)
    place = coords(me)[:, :2]
    weight = np.ones(len(place)) if seen is None else np.array([1.0 if seen(x, y) else 0.2 for x, y in place])
    turned = as_drawn(bpy.data.objects.new("square", me), drawn.reshape(PX, PX, 4), (place, weight))
    after = []
    for im in images:
        px = np.empty(PX * PX * 4, dtype=np.float32)
        im.pixels.foreach_get(px)
        after.append(px.reshape(-1, 4)[:, :3])
    return turned, after


wrong = []


def check(what, turned, want, after=()):
    """after: a picture's colours, where to look at them, and the colour they should have there, so many times as strong."""
    if abs(turned - want) > 3:
        wrong.append("%s: turned by %.1f, not %d" % (what, turned, want))
    for px, where, colour, times in after:
        lab, to = looks(px[where]), looks(np.array([colour]))
        if abs(apart(np.median(hue(lab)), hue(to)[0])) > 5 or abs(np.median(strength(lab)) / strength(to)[0] / times - 1) > 0.06:
            wrong.append("%s: its hue is %.0f and its strength %.3f, not %.0f and %.3f" % (what, np.median(hue(lab)), np.median(strength(lab)), hue(to)[0], strength(to)[0] * times))


all_ = np.ones(PX * PX, bool)
left, right, line, beside = u < 0.5, u > 0.5, abs(u - 0.5) < 0.05, abs(u - 0.7) < 0.05
turned, (a,) = square([picture(YELLOW)], picture(ORANGE))
check("yellow, drawn orange", turned, -25)
if abs(apart(np.median(hue(looks(a))), hue(looks(np.array([ORANGE])))[0])) > 5:
    wrong.append("yellow, drawn orange, isn't orange")
turned, (a,) = square([picture(YELLOW)], picture(ORANGE, (right, OLIVE)))
check("drawn half orange and half olive", turned, 0, [(a, all_, YELLOW, 1)])
turned, (a,) = square([picture(YELLOW)], picture(GREEN))
check("drawn in another colour altogether", turned, 0, [(a, all_, YELLOW, 1)])
turned, (a,) = square([picture(LIME, (line, GOLD))], picture(LIME, (beside, GOLD)))
check("a gold line that's drawn beside its place", turned, 0, [(a, line, GOLD, 1), (a, left & ~line, LIME, 1)])
turned, (a,) = square([picture(PALE)], picture(ORANGE))
check("pale, drawn twice as strong", turned, 0, [(a, all_, PALE, 1.3)])
turned, (a,) = square([picture(ORANGE)], picture(PALE))
check("strong, drawn pale", turned, 0, [(a, all_, ORANGE, 1)])
turned, (a,) = square([picture(LIME, (left, GOLD))], picture(LIME))
check("half of it came in another hue", turned, 31, [(a, u < 0.48, LIME, 1)])
few = u > 0.85
turned, (a,) = square([picture(YELLOW, (few, SKY))], picture(ORANGE, (few, SEA)))
check("a little of a second colour, off as well", turned, -25, [(a, few, SEA, 1)])
turned, (a,) = square([picture(TINGED, (u < 0.3, YELLOW))], picture(ORANGE, (u < 0.3, YELLOW)))
check("grey that's drawn orange, beside a yellow that's right", turned, 0, [(a, u < 0.28, YELLOW, 1)])
turned, (a,) = square([picture(YELLOW)], picture(ORANGE), halves=True)
check("one picture for two materials", turned, -25)
if abs(apart(np.median(hue(looks(a))), hue(looks(np.array([ORANGE])))[0])) > 5:
    wrong.append("one picture for two materials was turned more than once")
turned, (a, b) = square([picture(YELLOW), picture(OLIVE)], picture(ORANGE, (right, OLIVE)), halves=True)
check("two pictures, one of them right", turned, -25, [(b, all_, OLIVE, 1)])
outside = u > 0.55
turned, (a,) = square([picture(YELLOW)], picture(ORANGE, (outside, BLUE + [0.0])))
check("a drawing that's smaller than the model, on blue", turned, -25)
turned, (a,) = square([picture(YELLOW)], picture(GREY, (u < 0.15, ORANGE)))
check("mostly drawn grey", turned, 0, [(a, all_, YELLOW, 1)])
dot = (u - 0.5) ** 2 + (v - 0.5) ** 2 < 0.07 ** 2
turned, (a,) = square([picture(BLUE, (dot, YELLOW))], picture(BLUE, (dot, ORANGE)))
check("a dot of yellow, drawn orange", turned, 0, [(a, dot, YELLOW, 1)])
turned, (a,) = square([picture(YELLOW, (right, RED))], picture(ORANGE, (right, BLUE)), seen=lambda x, y: x < 0.49)
check("a red half that isn't in the drawing", turned, -25, [(a, u > 0.52, RED, 1)])
turned, (a, b) = square([picture(YELLOW), picture(YELLOW)], picture(ORANGE), seen=lambda x, y: x < 0.51, halves=True)
check("a second picture that isn't in the drawing", turned, -25, [(b, all_, YELLOW, 1)])
turned, (a,) = square([picture(YELLOW)], picture(ORANGE), seen=lambda x, y: False)
check("nothing seen", turned, 0, [(a, all_, YELLOW, 1)])
print("WRONG " + " | ".join(wrong) if wrong else "ALL RIGHT")
`)
	if !strings.Contains(out, "ALL RIGHT") {
		_, wrong, _ := strings.Cut(out, "WRONG ")
		t.Error(strings.Join(strings.Split(strings.TrimSpace(wrong), " | "), "\n"))
	}
}

// labHue is a colour's hue in degrees and how strong it is, in OKLab.
func labHue(c color.NRGBA) (hue, strong float64) {
	f := func(v uint8) float64 {
		if x := float64(v) / 255; x > 0.04045 {
			return math.Pow((x+0.055)/1.055, 2.4)
		} else {
			return x / 12.92
		}
	}
	r, g, b := f(c.R), f(c.G), f(c.B)
	l, m, s := math.Cbrt(0.4122214708*r+0.5363325363*g+0.0514459929*b), math.Cbrt(0.2119034982*r+0.6806995451*g+0.1073969566*b), math.Cbrt(0.0883024619*r+0.2817188376*g+0.6299787005*b)
	x, y := 1.9779984951*l-2.4285922050*m+0.4505937099*s, 0.0259040371*l+0.7827717662*m-0.8086757660*s
	return math.Atan2(y, x) * 180 / math.Pi, math.Hypot(x, y)
}
