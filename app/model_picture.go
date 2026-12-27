package main

// A small picture of a 3D model, drawn here on the processor: what a vision model is shown of a finished model, and what a
// model is held against its drawing with. No Blender and no browser is needed for it, so it works wherever Chimera runs,
// and it's there in a few hundredths of a second.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"log"
	"math"
	"slices"
)

// drawnModel is a model's triangles as its scene has them, with what they're painted with.
type drawnModel struct {
	points []vec3
	places [][2]float32 // where on its texture each corner lies
	order  []uint32
	paint  []uint8 // each triangle's material
	stuff  []drawnStuff

	things  int  // how many of its nodes have a mesh
	skinned bool // it has a skeleton
}

// drawnStuff is a material as a small picture needs it.
type drawnStuff struct {
	colour [3]float64
	img    *image.NRGBA // nil: the colour alone
}

// unharmed, deferred, is for whatever looks over a 3D model. Every file of a chat comes that way, from other computers and
// their tools too, and none of them may end Chimera: what went wrong is logged, and the model stays as it is.
func unharmed(what string) {
	if e := recover(); e != nil {
		log.Printf("assets: %s: %v", what, e)
	}
}

const (
	drawnTexture = 1024 // a texture is made at most this large before it's drawn from
	drawnMost    = 3e6  // triangles
)

// readDrawn reads a GLB whose parts are stored plainly. A texture that can't be read here (WebP) leaves its colour.
func readDrawn(glb []byte) (m *drawnModel, ok bool) {
	if len(glb) < 28 || string(glb[:4]) != "glTF" || string(glb[16:20]) != "JSON" || int(binary.LittleEndian.Uint32(glb[8:])) != len(glb) {
		return nil, false
	}
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	if n <= 0 || 20+n+8 > len(glb) || string(glb[20+n+4:20+n+7]) != "BIN" {
		return nil, false
	}
	var d skinDoc
	var g gltfDoc
	var t struct {
		Materials []struct {
			PBR struct {
				Colour []float64 `json:"baseColorFactor"`
				Base   *struct {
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
		Nodes []struct {
			Skin *int `json:"skin"`
		} `json:"nodes"`
	}
	js := glb[20 : 20+n]
	if json.Unmarshal(js, &d) != nil || json.Unmarshal(js, &g) != nil || json.Unmarshal(js, &t) != nil || len(g.Scenes) == 0 {
		return nil, false
	}
	first := 0
	if g.Scene != nil {
		first = *g.Scene
	}
	if first < 0 || first >= len(g.Scenes) {
		return nil, false
	}
	bin := glb[20+n+8:]
	m = &drawnModel{stuff: []drawnStuff{{colour: [3]float64{0.7, 0.7, 0.7}}}} // what has no material is grey
	for _, x := range t.Materials {
		s := drawnStuff{colour: [3]float64{1, 1, 1}}
		if len(x.PBR.Colour) >= 3 {
			for k := range 3 {
				s.colour[k] = math.Pow(max(0, x.PBR.Colour[k]), 1/2.2)
			}
		}
		if b := x.PBR.Base; b != nil {
			if b.TexCoord == 0 && b.Index >= 0 && b.Index < len(t.Textures) && t.Textures[b.Index].Source != nil {
				if i := *t.Textures[b.Index].Source; i >= 0 && i < len(t.Images) && t.Images[i].BufferView != nil {
					s.img = d.painting(*t.Images[i].BufferView, bin)
				}
			}
			if s.img == nil {
				s.colour = [3]float64{0.7, 0.7, 0.7}
			}
		}
		m.stuff = append(m.stuff, s)
	}
	ok = true
	var walk func(i int, parent [16]float64, depth int)
	walk = func(i int, parent [16]float64, depth int) {
		if !ok || i < 0 || i >= len(g.Nodes) || depth > 40 || len(m.order) > 3*drawnMost {
			ok = false
			return
		}
		node := g.Nodes[i]
		at := mat4Mul(parent, nodeMatrix(node.Matrix, node.Translation, node.Rotation, node.Scale))
		if node.Mesh != nil {
			if *node.Mesh < 0 || *node.Mesh >= len(d.Meshes) {
				ok = false
				return
			}
			m.things++
			m.skinned = m.skinned || t.Nodes[i].Skin != nil
			for _, p := range d.Meshes[*node.Mesh].Primitives {
				if !m.addPart(&d, p.Attributes, p.Indices, p.Mode, p.Material, len(p.Extensions) > 0, at, bin) {
					ok = false
					return
				}
			}
		}
		for _, c := range node.Children {
			walk(c, at, depth+1)
		}
	}
	for _, i := range g.Scenes[first].Nodes {
		walk(i, mat4Identity(), 0)
	}
	return m, ok && len(m.order) > 2
}

func (m *drawnModel) addPart(d *skinDoc, attributes map[string]int, indices, mode, material *int, packed bool, at [16]float64, bin []byte) bool {
	pos, has := attributes["POSITION"]
	if !has || mode != nil && *mode != 4 || packed {
		return false
	}
	points, ok := d.points(pos, bin)
	if !ok {
		return false
	}
	order := make([]uint32, len(points))
	for i := range order {
		order[i] = uint32(i)
	}
	if indices != nil {
		if order, ok = d.indices(*indices, bin); !ok {
			return false
		}
	}
	places := make([][2]float32, len(points))
	if uv, has := attributes["TEXCOORD_0"]; has {
		if got, ok := d.places(uv, bin); ok && len(got) == len(points) {
			places = got
		}
	}
	if slices.ContainsFunc(order, func(i uint32) bool { return int(i) >= len(points) }) {
		return false
	}
	stuff := uint8(0)
	if material != nil && *material >= 0 && *material+1 < min(len(m.stuff), 256) {
		stuff = uint8(*material + 1)
	}
	from := uint32(len(m.points))
	for _, p := range points {
		m.points = append(m.points, mat4Point(at, vec3{float64(p[0]), float64(p[1]), float64(p[2])}))
	}
	m.places = append(m.places, places...)
	for i := 0; i+2 < len(order); i += 3 {
		m.order = append(m.order, from+order[i], from+order[i+1], from+order[i+2])
		m.paint = append(m.paint, stuff)
	}
	return true
}

// painting is a texture that lies in the file as PNG or JPEG, made smaller; nil for any other.
func (d *skinDoc) painting(view int, bin []byte) *image.NRGBA {
	if view < 0 || view >= len(d.BufferViews) {
		return nil
	}
	v := d.BufferViews[view]
	if v.Buffer != 0 || v.ByteOffset < 0 || v.ByteLength <= 0 || v.ByteOffset+v.ByteLength > len(bin) {
		return nil
	}
	b := bin[v.ByteOffset : v.ByteOffset+v.ByteLength]
	if c, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || c.Width*c.Height > 8192*8192 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	return shrinkNRGBA(toNRGBA(img), drawnTexture)
}

// turned is the model turned about its middle: each new axis is the old one named, with its sign.
func (m *drawnModel) turned(t [9]float64) *drawnModel {
	out := *m
	out.points = make([]vec3, len(m.points))
	for i, p := range m.points {
		out.points[i] = turn3(t, p)
	}
	return &out
}

func turn3(t [9]float64, p vec3) (out vec3) {
	for a := range 3 {
		out[a] = t[3*a]*p[0] + t[3*a+1]*p[1] + t[3*a+2]*p[2]
	}
	return out
}

// box is how far the model reaches.
func (m *drawnModel) box() (lo, hi vec3) {
	lo, hi = m.points[m.order[0]], m.points[m.order[0]]
	for _, i := range m.order {
		for a := range 3 {
			lo[a], hi[a] = min(lo[a], m.points[i][a]), max(hi[a], m.points[i][a])
		}
	}
	return lo, hi
}

// drawnView is where a model is seen from: degrees round it (0: from its front, +Z; 90: from its own left, +X) and above.
type drawnView struct{ around, above float64 }

// axes are a view's right, up and toward the eye.
func (v drawnView) axes() (right, up, toward vec3) {
	a, e := v.around*math.Pi/180, v.above*math.Pi/180
	toward = vec3{math.Sin(a) * math.Cos(e), math.Sin(e), math.Cos(a) * math.Cos(e)}
	right = vec3{math.Cos(a), 0, -math.Sin(a)}
	up = vec3{-math.Sin(a) * math.Sin(e), math.Cos(e), -math.Cos(a) * math.Sin(e)}
	return
}

func dot3(a, b vec3) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

// cover draws triangles into a grid of depths, seen from far away: which triangle each place shows, and where in it.
type cover struct {
	w, h  int
	deep  []float32
	which []int32
	u, v  []float32
}

func newCover(w, h int) *cover {
	c := &cover{w: w, h: h, deep: make([]float32, w*h), which: make([]int32, w*h), u: make([]float32, w*h), v: make([]float32, w*h)}
	for i := range c.deep {
		c.deep[i], c.which[i] = float32(math.Inf(-1)), -1
	}
	return c
}

// triangle draws one: its corners in the grid's places, and how near each is.
func (c *cover) triangle(id int32, p [3][3]float64) {
	area := (p[1][0]-p[0][0])*(p[2][1]-p[0][1]) - (p[2][0]-p[0][0])*(p[1][1]-p[0][1])
	if area == 0 || math.IsNaN(area) {
		return
	}
	x0 := max(0, int(math.Floor(min(p[0][0], p[1][0], p[2][0]))))
	x1 := min(c.w-1, int(math.Ceil(max(p[0][0], p[1][0], p[2][0]))))
	y0 := max(0, int(math.Floor(min(p[0][1], p[1][1], p[2][1]))))
	y1 := min(c.h-1, int(math.Ceil(max(p[0][1], p[1][1], p[2][1]))))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			u := ((fx-p[0][0])*(p[2][1]-p[0][1]) - (p[2][0]-p[0][0])*(fy-p[0][1])) / area
			v := ((p[1][0]-p[0][0])*(fy-p[0][1]) - (fx-p[0][0])*(p[1][1]-p[0][1])) / area
			if u < 0 || v < 0 || u+v > 1 {
				continue
			}
			z := float32(p[0][2] + u*(p[1][2]-p[0][2]) + v*(p[2][2]-p[0][2]))
			if i := y*c.w + x; z > c.deep[i] {
				c.deep[i], c.which[i], c.u[i], c.v[i] = z, id, float32(u), float32(v)
			}
		}
	}
}

// draw draws the model in the middle of a picture. fill is how much of the picture it fills, fine how many times finer it's
// drawn than shown; with floor it stands on a grey floor that takes its shadow.
func (m *drawnModel) draw(v drawnView, w, h int, fill float64, fine int, floor bool) *image.NRGBA {
	right, up, toward := v.axes()
	a0, a1, b0, b1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, i := range m.order {
		a, b := dot3(m.points[i], right), dot3(m.points[i], up)
		a0, a1, b0, b1 = min(a0, a), max(a1, a), min(b0, b), max(b1, b)
	}
	W, H := w*fine, h*fine
	scale := fill * min(float64(W)/max(a1-a0, 1e-9), float64(H)/max(b1-b0, 1e-9))
	ox, oy := float64(W)/2-scale*(a0+a1)/2, float64(H)/2+scale*(b0+b1)/2
	c := newCover(W, H)
	flat := make([][3]float64, len(m.points))
	for i, p := range m.points {
		flat[i] = [3]float64{ox + scale*dot3(p, right), oy - scale*dot3(p, up), scale * dot3(p, toward)}
	}
	for t := 0; t+2 < len(m.order); t += 3 {
		c.triangle(int32(t/3), [3][3]float64{flat[m.order[t]], flat[m.order[t+1]], flat[m.order[t+2]]})
	}
	// Light comes from above and in front, a little from one side, whichever way up the model stands.
	sun := vec3{0.45*right[0] + 0.55*toward[0], 0.9, 0.45*right[2] + 0.55*toward[2]}
	l := math.Sqrt(dot3(sun, sun))
	for k := range sun {
		sun[k] /= l
	}
	var shade *cover
	var sx, sy vec3
	var low, sscale, s0, s1 float64
	if floor {
		lo, hi := m.box()
		low = lo[1]
		sx = vec3{sun[2], 0, -sun[0]}
		n := math.Hypot(sx[0], sx[2])
		sx[0], sx[2] = sx[0]/n, sx[2]/n
		sy = vec3{sun[1]*sx[2] - sun[2]*sx[1], sun[2]*sx[0] - sun[0]*sx[2], sun[0]*sx[1] - sun[1]*sx[0]}
		size := math.Sqrt((hi[0]-lo[0])*(hi[0]-lo[0]) + (hi[1]-lo[1])*(hi[1]-lo[1]) + (hi[2]-lo[2])*(hi[2]-lo[2]))
		mid := vec3{(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2, (lo[2] + hi[2]) / 2}
		const n2 = 384
		sscale = n2 / (1.05 * size)
		s0, s1 = n2/2-sscale*dot3(mid, sx), n2/2-sscale*dot3(mid, sy)
		shade = newCover(n2, n2)
		place := make([][3]float64, len(m.points))
		for i, p := range m.points {
			place[i] = [3]float64{s0 + sscale*dot3(p, sx), s1 + sscale*dot3(p, sy), 0}
		}
		for t := 0; t+2 < len(m.order); t += 3 {
			shade.triangle(0, [3][3]float64{place[m.order[t]], place[m.order[t+1]], place[m.order[t+2]]})
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			var sum [3]float64
			hit := 0.0
			for j := range fine {
				for i := range fine {
					at := (y*fine+j)*W + x*fine + i
					if t := c.which[at]; t >= 0 {
						hit++
						rgb := m.colourAt(int(t), float64(c.u[at]), float64(c.v[at]))
						light := 1.0
						if floor {
							p, q, r := m.points[m.order[3*t]], m.points[m.order[3*t+1]], m.points[m.order[3*t+2]]
							n := cross3(sub3(q, p), sub3(r, p))
							if ln := math.Sqrt(dot3(n, n)); ln > 0 {
								for k := range n {
									n[k] /= ln
								}
							}
							if dot3(n, toward) < 0 { // the skin's inside, or one wound the other way round
								n = vec3{-n[0], -n[1], -n[2]}
							}
							light = 0.55 + 0.12*n[1] + 0.5*max(0, dot3(n, sun))
						}
						for k := range 3 {
							sum[k] += min(255, rgb[k]*light)
						}
						continue
					}
					if !floor {
						continue
					}
					ground := [3]float64{198, 200, 204} // the wall
					if toward[1] > 0.02 {
						// where this place's line of sight meets the floor
						a, b := (float64(x*fine+i)+0.5-ox)/scale, (oy-float64(y*fine+j)-0.5)/scale
						p := vec3{a*right[0] + b*up[0], a*right[1] + b*up[1], a*right[2] + b*up[2]}
						back := (low - p[1]) / toward[1]
						p = vec3{p[0] + back*toward[0], low, p[2] + back*toward[2]}
						ground = [3]float64{168, 169, 172}
						qx, qy := int(s0+sscale*dot3(p, sx)), int(s1+sscale*dot3(p, sy))
						if qx >= 0 && qy >= 0 && qx < shade.w && qy < shade.h && shade.which[qy*shade.w+qx] >= 0 {
							ground = [3]float64{118, 119, 123}
						}
					}
					for k := range 3 {
						sum[k] += ground[k]
					}
				}
			}
			many := float64(fine * fine)
			px := color.NRGBA{A: 255}
			if floor {
				px.R, px.G, px.B = uint8(sum[0]/many), uint8(sum[1]/many), uint8(sum[2]/many)
			} else if hit > 0 {
				px = color.NRGBA{uint8(sum[0] / hit), uint8(sum[1] / hit), uint8(sum[2] / hit), uint8(255 * hit / many)}
			} else {
				px = color.NRGBA{}
			}
			out.SetNRGBA(x, y, px)
		}
	}
	return out
}

func sub3(a, b vec3) vec3 { return vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func cross3(a, b vec3) vec3 {
	return vec3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

// colourAt is what a triangle is painted with at a place in it, 0 to 255.
func (m *drawnModel) colourAt(t int, u, v float64) [3]float64 {
	s := m.stuff[m.paint[t]]
	c := [3]float64{255 * s.colour[0], 255 * s.colour[1], 255 * s.colour[2]}
	if s.img == nil {
		return c
	}
	p, q, r := m.places[m.order[3*t]], m.places[m.order[3*t+1]], m.places[m.order[3*t+2]]
	x := (1-u-v)*float64(p[0]) + u*float64(q[0]) + v*float64(r[0])
	y := (1-u-v)*float64(p[1]) + u*float64(q[1]) + v*float64(r[1])
	b := s.img.Rect
	x, y = x-math.Floor(x), y-math.Floor(y)
	px := s.img.NRGBAAt(b.Min.X+min(int(x*float64(b.Dx())), b.Dx()-1), b.Min.Y+min(int(y*float64(b.Dy())), b.Dy()-1))
	return [3]float64{s.colour[0] * float64(px.R), s.colour[1] * float64(px.G), s.colour[2] * float64(px.B)}
}
