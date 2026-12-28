package main

// Which way up a model's texture lies. Hunyuan3D's own paint on a Mac came out as patches of the right colours in the
// wrong places, and since October that was taken for poor paint: Chimera learned to paint a prop from its one picture
// instead. On Dec 26 2026 a skull with roses from FX2 showed what it was: the port turns the texture over once more than it
// has to, so every piece of the skin takes its colours from some other piece's place. Turned back, those models are as good
// as the best here. A texture is told from one that's upside down by the model itself: two faces that share an edge have
// much the same colour when it lies right, and any two colours when it doesn't.
//
// Since Dec 27 2026 only the seams are asked, where two pieces of the skin meet that lie apart on the picture (paintSeams):
// within a piece two faces side by side are as alike one way up as the other. Over all faces a stone gate covered in signs
// came out at 21.5 either way, was left on its head, and looked like a quilt of green crates and window panes. At its seams
// it's 60 against 27. On the 567 painted models on the user's Studio both ways say the same but for two, the gate and a mossy
// bench, and those two the old way had wrong.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"log"
	"math"
	"slices"
	"strings"
)

// Turned over, a texture has to fit this much better before it is: on the models at hand the wrong way up is 1.3 to 1.5
// times as patchy as the right one for a Mac's Hunyuan3D, and 1.25 to 4.5 times for the tools whose textures lie right. Of
// the 500 models in the user's chats and on their shelf, this turned over all that one had made, and no other. A thin black
// street lamp of its was just under it (1.17 times): so from a file that this tool wrote, any difference is enough.
const uprightBy = 0.85

// uprightMac is the same for a file that the Mac's Hunyuan3D wrote, going by its seams: of 134 such the 54 that lay upside
// down had 0.15 to 0.84 as much of a jump there once they were turned, and one, an oak that had come as two boards, 0.97.
const uprightMac = 0.93

// macPainted says whether a file is one the Mac's Hunyuan3D wrote with its paint on.
func macPainted(generator string, materials []string) bool {
	return strings.Contains(generator, "trimesh") && slices.Equal(materials, []string{"PBR_Material"})
}

// uprightFaces is how many faces are looked at, and uprightPairs how many pairs of them it takes to tell: a plant is two
// pictures crossed, eight triangles, and one of those may well fit better on its head.
const (
	uprightFaces = 60000
	uprightPairs = 500
)

// paintUpright is a GLB whose texture lies the right way up: as it came, or turned over when that's what it lacked. One
// that can't be read here comes back as it is.
func paintUpright(glb []byte) []byte {
	if len(glb) < 28 || string(glb[:4]) != "glTF" || string(glb[16:20]) != "JSON" || int(binary.LittleEndian.Uint32(glb[8:])) != len(glb) {
		return glb
	}
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	if n <= 0 || 20+n+8 > len(glb) || string(glb[20+n+4:20+n+7]) != "BIN" {
		return glb
	}
	var d skinDoc
	var t struct {
		Asset struct {
			Generator string `json:"generator"`
		} `json:"asset"`
		Materials []struct {
			Name string `json:"name"`
			PBR  struct {
				Base *struct {
					Index    int `json:"index"`
					TexCoord int `json:"texCoord"`
				} `json:"baseColorTexture"`
			} `json:"pbrMetallicRoughness"`
		} `json:"materials"`
		Textures []struct {
			Source *int `json:"source"`
		} `json:"textures"`
		Images []struct {
			BufferView *int `json:"bufferView"`
		} `json:"images"`
	}
	if json.Unmarshal(glb[20:20+n], &d) != nil || json.Unmarshal(glb[20:20+n], &t) != nil {
		return glb
	}
	bin := glb[20+n+8:]
	picture := func(material int) image.Image { // what a material is painted with, when it lies in the file as PNG or JPEG
		if material < 0 || material >= len(t.Materials) || t.Materials[material].PBR.Base == nil || t.Materials[material].PBR.Base.TexCoord != 0 {
			return nil
		}
		i := t.Materials[material].PBR.Base.Index
		if i < 0 || i >= len(t.Textures) || t.Textures[i].Source == nil || *t.Textures[i].Source < 0 || *t.Textures[i].Source >= len(t.Images) {
			return nil
		}
		v := t.Images[*t.Textures[i].Source].BufferView
		if v == nil || *v < 0 || *v >= len(d.BufferViews) {
			return nil
		}
		at := d.BufferViews[*v]
		if at.Buffer != 0 || at.ByteOffset < 0 || at.ByteLength <= 0 || at.ByteOffset+at.ByteLength > len(bin) {
			return nil
		}
		b := bin[at.ByteOffset : at.ByteOffset+at.ByteLength]
		if c, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || c.Width*c.Height > 8192*8192 {
			return nil
		}
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			return nil
		}
		return img
	}
	var as, over float64
	pairs := 0
	var turn []int // the accessors whose places have to be turned over
	for _, m := range d.Meshes {
		for _, p := range m.Primitives {
			uv, has := p.Attributes["TEXCOORD_0"]
			if !has || p.Material == nil || p.Indices == nil || p.Mode != nil && *p.Mode != 4 || len(p.Extensions) > 0 {
				continue
			}
			img := picture(*p.Material)
			if img == nil {
				continue
			}
			points, ok := d.points(p.Attributes["POSITION"], bin)
			order, ok2 := d.indices(*p.Indices, bin)
			places, ok3 := d.places(uv, bin)
			if !ok || !ok2 || !ok3 || len(places) != len(points) || slices.ContainsFunc(order, func(i uint32) bool { return int(i) >= len(points) }) {
				continue
			}
			a, o, n := patchy(points, order, places, img)
			pairs += n
			if as, over = as+a, over+o; !slices.Contains(turn, uv) {
				turn = append(turn, uv)
			}
		}
	}
	names := make([]string, len(t.Materials))
	for i, m := range t.Materials {
		names[i] = m.Name
	}
	by, mac := uprightBy, macPainted(t.Asset.Generator, names)
	if s, o, ok := seamsBothWays(glb); ok { // where it has seams enough, they alone tell
		if as, over = s, o; mac {
			by = uprightMac
		}
	} else if mac {
		by = 1
	}
	if pairs < uprightPairs || over >= as*by {
		return glb
	}
	out := slices.Clone(glb)
	for _, uv := range turn {
		b, stride, count, ok := d.stored(uv, "VEC2", 5126, 8, out[20+n+8:])
		if !ok {
			return glb
		}
		for i := range count {
			at := b[i*stride+4:]
			binary.LittleEndian.PutUint32(at, math.Float32bits(1-math.Float32frombits(binary.LittleEndian.Uint32(at))))
		}
	}
	if fixed := withoutRange(out, turn); fixed != nil { // what the file said of these places' range would be wrong now
		out = fixed
	}
	log.Printf("assets: a model's texture lay upside down (%.1f as patchy as turned over), so it's turned", as/max(over, 1e-9))
	return out
}

// seamsBothWays is how unlike the two sides of a model's seams are, with its texture as it lies and turned over; ok is
// false for one with too few to tell.
func seamsBothWays(glb []byte) (as, over float64, ok bool) {
	m, ok := readDrawn(glb)
	if !ok {
		return 0, 0, false
	}
	if as, _, _, ok = m.paintSeams(); !ok {
		return 0, 0, false
	}
	for i := range m.places {
		m.places[i][1] = 1 - m.places[i][1]
	}
	over, _, _, ok = m.paintSeams()
	return as, over, ok
}

// places reads where on its texture each corner lies.
func (d *skinDoc) places(accessor int, bin []byte) ([][2]float32, bool) {
	b, stride, count, ok := d.stored(accessor, "VEC2", 5126, 8, bin)
	if !ok {
		return nil, false
	}
	out := make([][2]float32, count)
	for i := range out {
		for a := range 2 {
			out[i][a] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*stride+4*a:]))
		}
	}
	return out, true
}

// patchy is how much the colours of faces side by side differ, in all: with the texture as it lies, and turned over; and
// how many pairs of faces that is of.
func patchy(points [][3]float32, order []uint32, places [][2]float32, img image.Image) (as, over float64, pairs int) {
	b := img.Bounds()
	colour := func(u, v float64) [3]float64 {
		u, v = u-math.Floor(u), v-math.Floor(v)
		r, g, bl, _ := img.At(b.Min.X+min(int(u*float64(b.Dx())), b.Dx()-1), b.Min.Y+min(int(v*float64(b.Dy())), b.Dy()-1)).RGBA()
		return [3]float64{float64(r) / 257, float64(g) / 257, float64(bl) / 257}
	}
	at := map[[3]float32]uint32{} // corners in the same place are one: along a seam of the texture there are two
	side := map[uint64][2][3]float64{}
	for f := 0; f+2 < min(len(order), 3*uprightFaces); f += 3 {
		var one [3]uint32
		var u, v float64
		for k := range 3 {
			i := order[f+k]
			id, known := at[points[i]]
			if !known {
				id = uint32(len(at))
				at[points[i]] = id
			}
			one[k] = id
			u, v = u+float64(places[i][0])/3, v+float64(places[i][1])/3
		}
		mine := [2][3]float64{colour(u, v), colour(u, 1-v)}
		for k := range 3 {
			p, q := one[k], one[(k+1)%3]
			if p > q {
				p, q = q, p
			}
			key := uint64(p)<<32 | uint64(q)
			other, seen := side[key]
			if !seen {
				side[key] = mine
				continue
			}
			for c := range 3 {
				as += math.Abs(mine[0][c] - other[0][c])
				over += math.Abs(mine[1][c] - other[1][c])
			}
			delete(side, key)
			pairs++
		}
	}
	return as, over, pairs
}

// withoutRange is a GLB whose accessors no longer say what range their numbers are in, for those named; nil when it can't
// be written anew.
func withoutRange(glb []byte, accessors []int) []byte {
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	var doc map[string]json.RawMessage
	var all []map[string]json.RawMessage
	if json.Unmarshal(glb[20:20+n], &doc) != nil || json.Unmarshal(doc["accessors"], &all) != nil {
		return nil
	}
	changed := false
	for _, i := range accessors {
		for _, k := range []string{"min", "max"} {
			if _, has := all[i][k]; has {
				delete(all[i], k)
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	var err error
	if doc["accessors"], err = json.Marshal(all); err != nil {
		return nil
	}
	js, err := json.Marshal(doc)
	if err != nil {
		return nil
	}
	return withDoc(glb, js)
}

// withDoc is a GLB with another JSON part.
func withDoc(glb, js []byte) []byte {
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	var out bytes.Buffer
	out.Write(glb[:8])
	binary.Write(&out, binary.LittleEndian, []uint32{uint32(20 + len(js) + len(glb) - 20 - n), uint32(len(js))})
	out.Write(glb[16:20])
	out.Write(js)
	out.Write(glb[20+n:])
	return out.Bytes()
}
