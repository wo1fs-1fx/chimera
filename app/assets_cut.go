package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"math"
	"sort"
)

// assets_cut.go: what Chimera does to a picture itself. cutOut takes an object off the
// plain backdrop it was asked for, by colour: a 3D Head's own background remover made a
// tree's leaves see-through (Nov 29), and the backdrop is known here. cardGLB puts a
// plant's cut-out on two crossed cards, which looks far better than meshing leaves.

const (
	cutTight  = 18 // this close to the backdrop's colour is backdrop
	cutSmooth = 5  // or this close to a backdrop pixel beside it (a soft shadow's gradient)…
	cutShadow = 70 // …while still within this of the backdrop
	cutMinFg  = 0.002
)

// cutOut returns the picture with its backdrop see-through, cropped to what's left, with
// a box of what's left in the original (fractions from the top left). holes also clears
// backdrop seen through the object (a tree's gaps), which a solid object keeps.
func cutOut(data []byte, holes bool) (*image.NRGBA, image.Rectangle, error) {
	c, err := cutAway(data, holes)
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	out := image.NewNRGBA(image.Rect(0, 0, c.box.Dx(), c.box.Dy()))
	draw.Draw(out, out.Bounds(), c.img, c.box.Min, draw.Src)
	return out, c.box, nil
}

// aCut is a picture with its backdrop see-through, at its own size: what's left is in box,
// edge is the share of the picture's edge that was backdrop and left the share of the
// picture that's left.
type aCut struct {
	img        *image.NRGBA
	box        image.Rectangle
	edge, left float64
}

// cutAway is cutOut before the crop.
func cutAway(data []byte, holes bool) (aCut, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return aCut{}, fmt.Errorf("the picture can't be read: %w", err)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 8 || h < 8 || w*h > 64<<20 {
		return aCut{}, errors.New("the picture is an odd size")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), src, b.Min, draw.Src)
	px := img.Pix
	at := func(i int) (int, int, int) { return int(px[4*i]), int(px[4*i+1]), int(px[4*i+2]) }
	far := func(i int, r, g, bl int) int {
		x, y, z := at(i)
		return max(abs(x-r), abs(y-g), abs(z-bl))
	}
	// The backdrop is the middle colour of the picture's edge.
	var edge []int
	for x := 0; x < w; x++ {
		edge = append(edge, x, (h-1)*w+x)
	}
	for y := 1; y < h-1; y++ {
		edge = append(edge, y*w, y*w+w-1)
	}
	var ch [3][]int
	for _, i := range edge {
		r, g, bl := at(i)
		ch[0], ch[1], ch[2] = append(ch[0], r), append(ch[1], g), append(ch[2], bl)
	}
	var bg [3]int
	for c := range ch {
		sort.Ints(ch[c])
		bg[c] = ch[c][len(ch[c])/2]
	}
	back := make([]bool, w*h)
	var queue []int
	for _, i := range edge {
		if far(i, bg[0], bg[1], bg[2]) <= cutShadow && !back[i] {
			back[i] = true
			queue = append(queue, i)
		}
	}
	for len(queue) > 0 {
		q := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		qr, qg, qb := at(q)
		x, y := q%w, q/w
		for _, n := range [4]int{q - 1, q + 1, q - w, q + w} {
			if (n == q-1 && x == 0) || (n == q+1 && x == w-1) || (n == q-w && y == 0) || (n == q+w && y == h-1) || back[n] {
				continue
			}
			d := far(n, bg[0], bg[1], bg[2])
			if d <= cutTight || d <= cutShadow && far(n, qr, qg, qb) <= cutSmooth {
				back[n] = true
				queue = append(queue, n)
			}
		}
	}
	if holes {
		for i := range back {
			if far(i, bg[0], bg[1], bg[2]) <= cutTight {
				back[i] = true
			}
		}
	}
	keepBig(back, w, h)
	box := image.Rectangle{Min: image.Point{w, h}}
	n := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !back[y*w+x] {
				n++
				box.Min.X, box.Min.Y = min(box.Min.X, x), min(box.Min.Y, y)
				box.Max.X, box.Max.Y = max(box.Max.X, x+1), max(box.Max.Y, y+1)
			}
		}
	}
	if float64(n) < cutMinFg*float64(w*h) {
		return aCut{}, errors.New("nothing was left after cutting out the backdrop")
	}
	onEdge := 0
	for _, i := range edge {
		if back[i] {
			onEdge++
		}
	}
	// See-through backdrop, with a soft edge one pixel wide. The colour under a see-through
	// pixel is its nearest solid neighbour's, so smaller mipmaps don't get a pale rim.
	for i := range back {
		if back[i] {
			px[4*i+3] = 0
		} else {
			px[4*i+3] = 255
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			solid, total := 0, 0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if xx, yy := x+dx, y+dy; xx >= 0 && yy >= 0 && xx < w && yy < h {
						total++
						if !back[yy*w+xx] {
							solid++
						}
					}
				}
			}
			if solid > 0 && solid < total && !back[i] {
				px[4*i+3] = uint8(255 * (solid + 1) / (total + 1))
			}
		}
	}
	bleed(img, back, 6)
	return aCut{img: img, box: box, edge: float64(onEdge) / float64(len(edge)), left: float64(n) / float64(w*h)}, nil
}

// keepBig drops specks: foreground pieces under 2% of the largest one.
func keepBig(back []bool, w, h int) {
	label := make([]int32, len(back))
	var sizes []int
	for start := range back {
		if back[start] || label[start] != 0 {
			continue
		}
		id := int32(len(sizes) + 1)
		sizes = append(sizes, 0)
		label[start] = id
		stack := []int{start}
		for len(stack) > 0 {
			q := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			sizes[id-1]++
			x, y := q%w, q/w
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					xx, yy := x+dx, y+dy
					if xx < 0 || yy < 0 || xx >= w || yy >= h {
						continue
					}
					if n := yy*w + xx; !back[n] && label[n] == 0 {
						label[n] = id
						stack = append(stack, n)
					}
				}
			}
		}
	}
	biggest := 0
	for _, s := range sizes {
		biggest = max(biggest, s)
	}
	for i := range back {
		if !back[i] && sizes[label[i]-1] < biggest/50 {
			back[i] = true
		}
	}
}

// bleed spreads the solid pixels' colours a few pixels out into the see-through ones.
func bleed(img *image.NRGBA, back []bool, steps int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	known := make([]bool, len(back))
	for i := range back {
		known[i] = !back[i]
	}
	var front []int
	for i := range known {
		if !known[i] {
			front = append(front, i)
		}
	}
	for s := 0; s < steps && len(front) > 0; s++ {
		var next []int
		type set struct {
			i       int
			r, g, b uint8
		}
		var sets []set
		for _, i := range front {
			x, y := i%w, i/w
			var r, g, b, n int
			for _, d := range [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
				xx, yy := x+d[0], y+d[1]
				if xx >= 0 && yy >= 0 && xx < w && yy < h && known[yy*w+xx] {
					j := 4 * (yy*w + xx)
					r, g, b, n = r+int(img.Pix[j]), g+int(img.Pix[j+1]), b+int(img.Pix[j+2]), n+1
				}
			}
			if n == 0 {
				next = append(next, i)
				continue
			}
			sets = append(sets, set{i, uint8(r / n), uint8(g / n), uint8(b / n)})
		}
		for _, s := range sets {
			img.Pix[4*s.i], img.Pix[4*s.i+1], img.Pix[4*s.i+2] = s.r, s.g, s.b
			known[s.i] = true
		}
		front = next
	}
}

func encodePNG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// ---------- plant cards ----------

const (
	cardTextureMax = 1024
	cardCutoff     = 0.35 // how solid a spot is that shows; at a half a tree thirty metres off has lost its twigs
)

// shrinkNRGBA is img scaled down (box filter) so its longest side is at most side.
func shrinkNRGBA(img *image.NRGBA, side int) *image.NRGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if max(w, h) <= side {
		return img
	}
	k := float64(side) / float64(max(w, h))
	nw, nh := max(1, int(float64(w)*k)), max(1, int(float64(h)*k))
	out := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := y*h/nh, max(y*h/nh+1, (y+1)*h/nh)
		for x := 0; x < nw; x++ {
			x0, x1 := x*w/nw, max(x*w/nw+1, (x+1)*w/nw)
			var r, g, b, a, n int
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					c := img.NRGBAAt(img.Rect.Min.X+xx, img.Rect.Min.Y+yy)
					r, g, b, a, n = r+int(c.R), g+int(c.G), b+int(c.B), a+int(c.A), n+1
				}
			}
			out.SetNRGBA(x, y, color.NRGBA{uint8(r / n), uint8(g / n), uint8(b / n), uint8(a / n)})
		}
	}
	return out
}

// fillClear gives every see-through pixel the colour of the solid ones around it, however far away they are. A card
// that's far off, or seen from its side, is drawn from its picture made smaller, where what's see-through has its share
// of the colour: the paper it was drawn on had far trees white, and a blue one would have them blue.
func fillClear(img *image.NRGBA) {
	type level struct {
		w, h int
		c    [][4]float32 // red, green and blue, each times how much of it is solid, and how much that is
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	at := level{w, h, make([][4]float32, w*h)}
	for i := range at.c {
		if p := img.Pix[4*i : 4*i+4]; p[3] > 0 {
			at.c[i] = [4]float32{float32(p[0]), float32(p[1]), float32(p[2]), 1}
		}
	}
	levels := []level{at}
	for at.w > 1 || at.h > 1 {
		half := level{(at.w + 1) / 2, (at.h + 1) / 2, make([][4]float32, ((at.w+1)/2)*((at.h+1)/2))}
		for i, c := range at.c {
			to := &half.c[i/at.w/2*half.w+i%at.w/2]
			for k := range to {
				to[k] += c[k]
			}
		}
		at = half
		levels = append(levels, at)
	}
	for l := len(levels) - 2; l >= 0; l-- {
		at, from := levels[l], levels[l+1]
		for i := range at.c {
			if at.c[i][3] > 0 {
				continue
			}
			c := from.c[i/at.w/2*from.w+i%at.w/2]
			if c[3] == 0 {
				return // nothing in it is solid
			}
			at.c[i] = [4]float32{c[0] / c[3], c[1] / c[3], c[2] / c[3], 1}
			if l == 0 {
				img.Pix[4*i], img.Pix[4*i+1], img.Pix[4*i+2] = uint8(at.c[i][0]), uint8(at.c[i][1]), uint8(at.c[i][2])
			}
		}
	}
}

// cardGLB is a plant as two crossed cards, height metres tall and standing on y = 0, with
// the picture's see-through parts cut away (alphaMode MASK). Each card has two faces so
// both sides show, and every normal points up, so neither side goes dark.
func cardGLB(name string, img *image.NRGBA, height float64) (data []byte, width float64, err error) {
	fillClear(img)
	img = shrinkNRGBA(img, cardTextureMax)
	tex, err := encodePNG(img)
	if err != nil {
		return nil, 0, err
	}
	width = height * float64(img.Rect.Dx()) / float64(img.Rect.Dy())
	hw, h := float32(width/2), float32(height)
	var pos, nrm, uv []float32
	var idx []uint16
	quad := func(a, b [2]float32, flip bool) { // a to b along the ground (x, z)
		base := uint16(len(pos) / 3)
		for _, v := range [4][3]float32{{a[0], 0, a[1]}, {b[0], 0, b[1]}, {b[0], h, b[1]}, {a[0], h, a[1]}} {
			pos = append(pos, v[:]...)
			nrm = append(nrm, 0, 1, 0)
		}
		uv = append(uv, 0, 1, 1, 1, 1, 0, 0, 0)
		if flip {
			idx = append(idx, base, base+2, base+1, base, base+3, base+2)
		} else {
			idx = append(idx, base, base+1, base+2, base, base+2, base+3)
		}
	}
	for _, card := range [][2][2]float32{{{-hw, 0}, {hw, 0}}, {{0, hw}, {0, -hw}}} {
		quad(card[0], card[1], false)
		quad(card[0], card[1], true)
	}
	var bin bytes.Buffer
	var views []map[string]any
	add := func(v any, target int) {
		start := bin.Len()
		binary.Write(&bin, binary.LittleEndian, v)
		view := map[string]any{"buffer": 0, "byteOffset": start, "byteLength": bin.Len() - start}
		if target != 0 {
			view["target"] = target
		}
		views = append(views, view)
		for bin.Len()%4 != 0 {
			bin.WriteByte(0)
		}
	}
	add(pos, 34962)
	add(nrm, 34962)
	add(uv, 34962)
	add(idx, 34963)
	add(tex, 0)
	verts := len(pos) / 3
	doc := map[string]any{
		"asset": map[string]any{"version": "2.0", "generator": "Chimera"},
		"scene": 0, "scenes": []any{map[string]any{"nodes": []int{0}}},
		"nodes":  []any{map[string]any{"mesh": 0, "name": name}},
		"meshes": []any{map[string]any{"name": name, "primitives": []any{map[string]any{"attributes": map[string]int{"POSITION": 0, "NORMAL": 1, "TEXCOORD_0": 2}, "indices": 3, "material": 0}}}},
		"materials": []any{map[string]any{"name": name, "alphaMode": "MASK", "alphaCutoff": cardCutoff,
			"pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]int{"index": 0}, "metallicFactor": 0, "roughnessFactor": 1}}},
		"textures": []any{map[string]int{"source": 0, "sampler": 0}},
		"samplers": []any{map[string]int{"magFilter": 9729, "minFilter": 9987, "wrapS": 33071, "wrapT": 33071}},
		"images":   []any{map[string]any{"bufferView": 4, "mimeType": "image/png"}},
		"accessors": []any{
			map[string]any{"bufferView": 0, "componentType": 5126, "count": verts, "type": "VEC3", "min": []float64{float64(-hw), 0, float64(-hw)}, "max": []float64{float64(hw), float64(h), float64(hw)}},
			map[string]any{"bufferView": 1, "componentType": 5126, "count": verts, "type": "VEC3"},
			map[string]any{"bufferView": 2, "componentType": 5126, "count": verts, "type": "VEC2"},
			map[string]any{"bufferView": 3, "componentType": 5123, "count": len(idx), "type": "SCALAR"},
		},
		"bufferViews": views,
		"buffers":     []any{map[string]int{"byteLength": bin.Len()}},
	}
	glb, err := writeGLB(doc, bin.Bytes())
	return glb, math.Round(width*100) / 100, err
}

// writeGLB packs a glTF document and its one buffer as a binary GLB.
func writeGLB(doc any, bin []byte) ([]byte, error) {
	js, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	for len(bin)%4 != 0 {
		bin = append(bin, 0)
	}
	var out bytes.Buffer
	le := binary.LittleEndian
	head := []uint32{0x46546C67, 2, uint32(12 + 8 + len(js) + 8 + len(bin))}
	binary.Write(&out, le, head)
	binary.Write(&out, le, []uint32{uint32(len(js)), 0x4E4F534A})
	out.Write(js)
	binary.Write(&out, le, []uint32{uint32(len(bin)), 0x004E4942})
	out.Write(bin)
	return out.Bytes(), nil
}
