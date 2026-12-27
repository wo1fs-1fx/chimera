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
