package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand"
	"testing"
)

// paintedBall is a ball whose faces lie by themselves on its picture, each in the colour paint gives it by where it is.
func paintedBall(t *testing.T, paint func(mid vec3, n int) color.NRGBA) []byte {
	t.Helper()
	tris := ball(vec3{0, 1, 0}, 1, 20)
	across := int(math.Ceil(math.Sqrt(float64(len(tris)))))
	const cell = 16
	pic := image.NewNRGBA(image.Rect(0, 0, across*cell, across*cell))
	glb := testMesh(t, []testPart{{tris: tris}}, false)
	js, bin, _ := glbParts(glb)
	bin = bytes.Clone(bin)
	var d skinDoc
	var doc map[string]any
	json.Unmarshal(js, &d)
	json.Unmarshal(js, &doc)
	at, _, _, _ := d.stored(d.Meshes[0].Primitives[0].Attributes["TEXCOORD_0"], "VEC2", 5126, 8, bin)
	for i, f := range tris {
		cx, cy := i%across, i/across
		var mid vec3
		for _, v := range f {
			for a := range 3 {
				mid[a] += v[a] / 3
			}
		}
		c := paint(mid, i)
		for y := range cell {
			for x := range cell {
				pic.SetNRGBA(cx*cell+x, cy*cell+y, c)
			}
		}
		for k, uv := range [3][2]float64{{.25, .25}, {.75, .25}, {.25, .75}} {
			for a, v := range [2]float64{(float64(cx) + uv[0]) / float64(across), (float64(cy) + uv[1]) / float64(across)} {
				binary.LittleEndian.PutUint32(at[8*(3*i+k)+4*a:], math.Float32bits(float32(v)))
			}
		}
	}
	var j bytes.Buffer
	jpeg.Encode(&j, pic, &jpeg.Options{Quality: 95})
	doc["bufferViews"] = append(doc["bufferViews"].([]any), map[string]any{"buffer": 0, "byteOffset": len(bin), "byteLength": j.Len()})
	doc["images"] = []any{map[string]any{"bufferView": len(doc["bufferViews"].([]any)) - 1, "mimeType": "image/jpeg"}}
	doc["buffers"] = []any{map[string]any{"byteLength": len(bin) + j.Len()}}
	out, err := writeGLB(doc, append(bin, j.Bytes()...))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A tool's paint that has nothing to do with the thing is told from one that has, however lively that is; and one that's all
// of nearly one tone isn't a patchwork that anybody sees.
func TestAPatchworkIsToldFromPaint(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	any := func(vec3, int) color.NRGBA {
		return color.NRGBA{uint8(rng.Intn(256)), uint8(rng.Intn(256)), uint8(rng.Intn(256)), 255}
	}
	for name, c := range map[string]struct {
		paint func(vec3, int) color.NRGBA
		quilt bool
	}{
		"green crates and window panes": {any, true},
		"light on one side and dark on the other": {func(p vec3, _ int) color.NRGBA {
			v := uint8(127 + 120*p[0])
			return color.NRGBA{v, v, v, 255}
		}, false},
		"red and white in broad stripes": {func(p vec3, _ int) color.NRGBA {
			if math.Sin(6*p[1]) > 0 {
				return color.NRGBA{200, 30, 30, 255}
			}
			return color.NRGBA{240, 240, 240, 255}
		}, false},
		"stone, a little lighter here and there": {func(vec3, int) color.NRGBA {
			v := uint8(140 + rng.Intn(20))
			return color.NRGBA{v, v, v, 255}
		}, false},
	} {
		glb := paintedBall(t, c.paint)
		m, ok := readDrawn(glb)
		if !ok {
			t.Fatal("it can't be read")
		}
		if s, a, n, ok := m.paintSeams(); !ok || quilted(glb) != c.quilt {
			t.Errorf("%s: a patchwork: %v; two sides of its %d seams differ by %.0f, any two places by %.0f", name, quilted(glb), n, s, a)
		}
	}
	for name, glb := range map[string][]byte{"nothing": nil, "no paint": withoutPaint(t), "a box": testMesh(t, []testPart{{tris: slab(vec3{}, vec3{1, 1, 1})}}, false)} {
		if quilted(glb) {
			t.Errorf("%s is called a patchwork", name)
		}
	}
}

func withoutPaint(t *testing.T) []byte {
	t.Helper()
	js, bin, _ := glbParts(testMesh(t, []testPart{{tris: ball(vec3{0, 1, 0}, 1, 20)}}, false))
	var doc map[string]any
	json.Unmarshal(js, &doc)
	delete(doc, "materials")
	delete(doc, "textures")
	delete(doc, "images")
	delete(doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any), "material")
	b, _ := writeGLB(doc, bin)
	return b
}

// wrappedBall is a ball whose skin lies in six large pieces on one picture, painted by where each place is: lively all over,
// so that two faces side by side are no more alike one way up than the other, but going on from piece to piece.
func wrappedBall(t *testing.T, mac bool) []byte {
	t.Helper()
	const cell = 170
	tris := ball(vec3{0, 0, 0}, 1, 48)
	glb := testMesh(t, []testPart{{tris: tris}}, false)
	js, bin, _ := glbParts(glb)
	bin = bytes.Clone(bin)
	var d skinDoc
	var doc map[string]any
	json.Unmarshal(js, &d)
	json.Unmarshal(js, &doc)
	at, _, _, _ := d.stored(d.Meshes[0].Primitives[0].Attributes["TEXCOORD_0"], "VEC2", 5126, 8, bin)
	across := func(s uint8) (u, v, w int) { // the axes of a side: its picture's, and the one it looks along
		w = sideAxis[s].axis
		return (w + 1) % 3, (w + 2) % 3, w
	}
	for i, f := range tris {
		s := sideOf(vec3{(f[0][0] + f[1][0] + f[2][0]) / 3, (f[0][1] + f[1][1] + f[2][1]) / 3, (f[0][2] + f[1][2] + f[2][2]) / 3})
		u, v, _ := across(s)
		for k := range 3 {
			x, y := (0.5+0.48*f[k][u]+float64(s%3))/3, (0.5+0.48*f[k][v]+float64(s/3))/2
			binary.LittleEndian.PutUint32(at[8*(3*i+k):], math.Float32bits(float32(x)))
			binary.LittleEndian.PutUint32(at[8*(3*i+k)+4:], math.Float32bits(float32(y)))
		}
	}
	pic := image.NewNRGBA(image.Rect(0, 0, 3*cell, 2*cell))
	for s := range uint8(6) {
		u, v, w := across(s)
		for y := range cell {
			for x := range cell {
				var p vec3
				p[u], p[v] = ((float64(x)+.5)/cell-.5)/.48, ((float64(y)+.5)/cell-.5)/.48
				p[w] = math.Sqrt(max(0, 1-p[u]*p[u]-p[v]*p[v])) * sideAxis[s].way
				stripe := 90 * math.Sin(40*p[1]) * math.Sin(34*p[0]+3) // signs all over it
				c := color.NRGBA{A: 255}
				c.R, c.G, c.B = unit8((128+60*p[0]+stripe)/255), unit8((120+50*p[1]+stripe)/255), unit8((110+60*p[2]+stripe)/255)
				pic.SetNRGBA(int(s%3)*cell+x, int(s/3)*cell+y, c)
			}
		}
	}
	var j bytes.Buffer
	jpeg.Encode(&j, pic, &jpeg.Options{Quality: 92})
	doc["bufferViews"] = append(doc["bufferViews"].([]any), map[string]any{"buffer": 0, "byteOffset": len(bin), "byteLength": j.Len()})
	doc["images"] = []any{map[string]any{"bufferView": len(doc["bufferViews"].([]any)) - 1, "mimeType": "image/jpeg"}}
	doc["buffers"] = []any{map[string]any{"byteLength": len(bin) + j.Len()}}
	if mac {
		doc["asset"].(map[string]any)["generator"] = "https://github.com/mikedh/trimesh"
		doc["materials"].([]any)[0].(map[string]any)["name"] = "PBR_Material"
	}
	out, err := writeGLB(doc, append(bin, j.Bytes()...))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// onItsHead turns a model's texture over.
func onItsHead(t *testing.T, glb []byte) []byte {
	t.Helper()
	out := bytes.Clone(glb)
	js, bin, _ := glbParts(out)
	var d skinDoc
	json.Unmarshal(js, &d)
	b, stride, count, ok := d.stored(d.Meshes[0].Primitives[0].Attributes["TEXCOORD_0"], "VEC2", 5126, 8, bin)
	if !ok {
		t.Fatal("no places")
	}
	for i := range count {
		at := b[i*stride+4:]
		binary.LittleEndian.PutUint32(at, math.Float32bits(1-math.Float32frombits(binary.LittleEndian.Uint32(at))))
	}
	return out
}

// A texture with signs all over it lay upside down on a stone gate, and nobody noticed: over all its faces it was as patchy
// one way up as the other. Its seams tell.
func TestALivelyTextureOnItsHeadIsToldByItsSeams(t *testing.T) {
	for _, mac := range []bool{true, false} {
		right := wrappedBall(t, mac)
		wrong := onItsHead(t, right)
		var all [2]float64 // the old way: over all faces, as it lies and turned over
		js, bin, _ := glbParts(wrong)
		var d skinDoc
		json.Unmarshal(js, &d)
		p := d.Meshes[0].Primitives[0]
		points, _ := d.points(p.Attributes["POSITION"], bin)
		order, _ := d.indices(*p.Indices, bin)
		places, _ := d.places(p.Attributes["TEXCOORD_0"], bin)
		m, _ := readDrawn(wrong)
		all[0], all[1], _ = patchy(points, order, places, m.stuff[1].img)
		if by := all[1] / all[0]; by < uprightBy {
			t.Errorf("all faces tell as well (%.2f): this test shows nothing", by)
		}
		as, over, ok := seamsBothWays(wrong)
		if !ok || over > 0.7*as {
			t.Errorf("its seams: %.0f as it lies, %.0f turned over", as, over)
		}
		got := paintUpright(wrong)
		js, bin, _ = glbParts(got)
		json.Unmarshal(js, &d)
		now, _ := d.places(p.Attributes["TEXCOORD_0"], bin)
		for i, uv := range now {
			if math.Abs(float64(uv[1]-(1-places[i][1]))) > 1e-5 || uv[0] != places[i][0] {
				t.Fatalf("mac %v: it stays on its head", mac)
			}
		}
		if got := paintUpright(right); !bytes.Equal(got, right) {
			t.Errorf("mac %v: one that lies right was turned", mac)
		}
		if quilted(right) || !quilted(wrong) {
			t.Errorf("mac %v: a patchwork: right %v, on its head %v", mac, quilted(right), quilted(wrong))
		}
	}
}
