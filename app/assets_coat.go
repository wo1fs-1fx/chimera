package main

// A real material on a 3D model, in place of the picture painted on it. The user's, on Dec 26 2026, of the tool that makes
// materials with their relief and gloss: "maybe we use that solely when generating any texture that will go onto a 3d
// model?" What a 3D tool paints is one picture stretched over the whole thing, soft from near by, and now and then it's no
// picture of the thing at all: a stone gate came back as a quilt of green crates and window panes (Dec 27 2026). Nine such
// figures got marble and sandstone laid over them by hand that day, in Blender, and looked like stone.
//
// This does the same without Blender, so it works wherever Chimera runs. The material is laid on from the six sides, each
// face taking it from the side it looks to, at its real size and going on round the corners; and the light that doesn't
// reach into a thing's folds is kept in its corners' colours (assets_folds.go), or a statue all of one stone would look flat.
// The shape stays as it is, to the last bit: each point is where it was, and bones, movements and names are kept.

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
	"slices"
	"strings"
)

// coat is a material as it's laid on a model.
type coat struct {
	Name   string  // "white marble"
	Colour []byte  // the three files of a surface (assets_surface.go): its colours, its relief, and its shade and roughness
	Relief []byte  //
	Rough  []byte  //
	Every  float64 // how many metres one picture of it covers, at most
	Metal  float64 // how much it shines like a metal, 0 to 1
	Matt   float64 // how much of the roughness its picture has it keeps, 0 to 1 (0: all of it)
	Rusts  bool    // a grey metal: where it has a colour, that's rust, which doesn't shine
	Dark   float64 // how much light is left deep in a fold
	Grain  bool    // it has a grain, which runs along a thing (wood)
}

type coatFacts struct {
	Triangles int
	Every     float64 // how many metres one picture covers on this one
	Size      [3]float64
	Kept      int // parts that kept what they had: glass, and cut-out pictures such as leaves
}

const (
	coatMost   = 2e6  // triangles of a model
	coatCrease = 0.8  // radians: faces that meet at more than that keep an edge between them
	coatLeast  = 0.35 // how squarely a face has to look to a side to take its picture from there when its neighbours do
	coatShare  = 0.8  // one picture of a material covers this much of a small thing's longest side
	coatRelief = 0.8  // how deep the relief goes
)

// What can't be covered, in words for the person.
var (
	errCoatPacked = errors.New("its file is packed in a way Chimera can't open")
	errCoatCards  = errors.New("it's made of cut-out pictures, as Chimera's plants are, so it has no surface to cover")
	errCoatBig    = errors.New("it has too many triangles")
)

// coatDoc is what of a glTF document it takes to cover a model.
type coatDoc struct {
	Scene  *int `json:"scene"`
	Scenes []struct {
		Nodes []int `json:"nodes"`
	} `json:"scenes"`
	Nodes []struct {
		Mesh        *int      `json:"mesh"`
		Skin        *int      `json:"skin"`
		Children    []int     `json:"children"`
		Matrix      []float64 `json:"matrix"`
		Translation []float64 `json:"translation"`
		Rotation    []float64 `json:"rotation"`
		Scale       []float64 `json:"scale"`
	} `json:"nodes"`
	Meshes []struct {
		Primitives []coatPrimitive `json:"primitives"`
	} `json:"meshes"`
	Skins []struct {
		InverseBindMatrices *int  `json:"inverseBindMatrices"`
		Joints              []int `json:"joints"`
	} `json:"skins"`
	Buffers []struct {
		URI string `json:"uri"`
	} `json:"buffers"`
	ExtensionsUsed     []string `json:"extensionsUsed"`
	ExtensionsRequired []string `json:"extensionsRequired"`
}

type coatPrimitive struct {
	Attributes map[string]int             `json:"attributes"`
	Indices    *int                       `json:"indices"`
	Mode       *int                       `json:"mode"`
	Material   *int                       `json:"material"`
	Targets    []map[string]int           `json:"targets"`
	Extensions map[string]json.RawMessage `json:"extensions"`
}

// coatPart is one of a model's parts as it's covered.
type coatPart struct {
	mesh, prim int
	skin       *skinDoc
	points     [][3]float32 // its corners as the file has them
	at         []vec3       // and where they stand in the scene
	order      []uint32
	normals    [][3]float32 // nil: the file has none
	mirrored   bool         // it stands in the scene the other way round, so its faces look the other way too
	first      int          // where its triangles begin among all
	from       uint32       // and its corners
}

// glbParts are a GLB's two parts: what's in it, and its numbers and pictures.
func glbParts(glb []byte) (js, bin []byte, ok bool) {
	if len(glb) < 28 || string(glb[:4]) != "glTF" || string(glb[16:20]) != "JSON" || int64(binary.LittleEndian.Uint32(glb[8:])) != int64(len(glb)) {
		return nil, nil, false
	}
	n := int64(binary.LittleEndian.Uint32(glb[12:]))
	if n <= 0 || 20+n+8 > int64(len(glb)) || string(glb[20+n+4:20+n+7]) != "BIN" {
		return nil, nil, false
	}
	return glb[20 : 20+n], glb[20+n+8:], true
}

// covered is a model with a coat on it. smooth has its curves shaded round again where the file has flat faces; one whose
// file says nothing of it is always.
func covered(glb []byte, c coat, smooth bool) (out []byte, facts coatFacts, err error) {
	defer func() {
		if e := recover(); e != nil {
			unharmedErr(&err, e)
		}
	}()
	js, bin, ok := glbParts(glb)
	var doc coatDoc
	var d skinDoc
	var raw map[string]any
	if !ok || json.Unmarshal(js, &doc) != nil || json.Unmarshal(js, &d) != nil || len(doc.Scenes) == 0 || len(doc.Buffers) != 1 || doc.Buffers[0].URI != "" {
		return nil, facts, errCoatPacked
	}
	dec := json.NewDecoder(bytes.NewReader(js))
	dec.UseNumber()
	if dec.Decode(&raw) != nil || slices.ContainsFunc(doc.ExtensionsRequired, func(x string) bool { return !coatKnows(x) }) {
		return nil, facts, errCoatPacked
	}
	parts, kept, err := doc.toCover(&d, bin)
	if err != nil {
		return nil, facts, err
	}
	m := newCoatMesh(parts)
	if m.tris == 0 {
		return nil, facts, errCoatPacked
	} else if m.tris > coatMost {
		return nil, facts, errCoatBig
	}
	long := max(m.hi[0]-m.lo[0], m.hi[1]-m.lo[1], m.hi[2]-m.lo[2])
	if !(long > 0) {
		return nil, facts, errCoatPacked
	}
	facts = coatFacts{Triangles: m.tris, Kept: kept, Size: [3]float64{m.hi[0] - m.lo[0], m.hi[1] - m.lo[1], m.hi[2] - m.lo[2]}}
	facts.Every = long * coatShare
	if c.Every > 0 {
		facts.Every = min(facts.Every, c.Every)
	}
	m.squareUp()
	sides := m.sidesOf()
	places, turned := m.placesOf(sides, facts.Every, c.Grain, grainOf(c))
	for t := range turned { // a corner where the picture is turned is two
		if turned[t] {
			sides[t] += 8
		}
	}
	var apart *tones
	if m.showsTones(facts.Every) {
		if p, ok := c.parted(); ok {
			apart, c.Colour = &p, p.fine
		}
	}
	shade := m.colours(m.folds(0.16*long, c.Dark), apart, facts.Every)

	w := newCoatFile(&d, raw, bin)
	stuff, err := w.material(c)
	if err != nil {
		return nil, facts, err
	}
	for i := range parts {
		if err := w.part(&parts[i], m, sides, places, shade, smooth, stuff); err != nil {
			return nil, facts, err
		}
	}
	if out, err = w.finish(); err == nil && len(out) > assetGLBMax {
		err = errCoatBig
	}
	return out, facts, err
}

func unharmedErr(err *error, e any) { *err = fmt.Errorf("its file can't be read here (%v)", e) }

// coatKnows says whether a file that can't be read without an extension can be covered all the same: those that are about
// materials alone go with the old ones.
func coatKnows(extension string) bool {
	return strings.HasPrefix(extension, "KHR_materials_") || slices.Contains([]string{"KHR_texture_transform", "EXT_texture_webp", "KHR_texture_basisu", "EXT_texture_avif", "KHR_lights_punctual"}, extension)
}

// toCover are the parts of a model that get the coat, and how many keep what they have.
func (doc *coatDoc) toCover(d *skinDoc, bin []byte) (parts []coatPart, kept int, err error) {
	first := 0
	if doc.Scene != nil {
		first = *doc.Scene
	}
	if first < 0 || first >= len(doc.Scenes) {
		return nil, 0, errCoatPacked
	}
	world := make([][16]float64, len(doc.Nodes))
	seen := make([]bool, len(doc.Nodes))
	var order []int
	var walk func(i int, parent [16]float64, depth int) bool
	walk = func(i int, parent [16]float64, depth int) bool {
		if i < 0 || i >= len(doc.Nodes) || depth > 200 || seen[i] {
			return false
		}
		n := doc.Nodes[i]
		seen[i], world[i] = true, mat4Mul(parent, nodeMatrix(n.Matrix, n.Translation, n.Rotation, n.Scale))
		order = append(order, i)
		for _, c := range n.Children {
			if !walk(c, world[i], depth+1) {
				return false
			}
		}
		return true
	}
	for _, i := range doc.Scenes[first].Nodes {
		if !walk(i, mat4Identity(), 0) {
			return nil, 0, errCoatPacked
		}
	}
	done := map[int]bool{} // a mesh that stands in several places is covered once, by the size of the first
	tris := 0
	for _, i := range order {
		n := doc.Nodes[i]
		if n.Mesh == nil || done[*n.Mesh] {
			continue
		}
		if *n.Mesh < 0 || *n.Mesh >= len(doc.Meshes) {
			return nil, 0, errCoatPacked
		}
		done[*n.Mesh] = true
		for k, p := range doc.Meshes[*n.Mesh].Primitives {
			if p.Mode != nil && *p.Mode != 4 { // lines and points
				kept++
				continue
			}
			if p.Material != nil && *p.Material >= 0 && *p.Material < len(d.Materials) {
				if a := d.Materials[*p.Material].AlphaMode; a != "" && a != "OPAQUE" { // glass, or a picture that's cut out
					kept++
					continue
				}
			}
			for x := range p.Extensions {
				if !strings.HasPrefix(x, "KHR_materials_") {
					return nil, 0, errCoatPacked
				}
			}
			pos, has := p.Attributes["POSITION"]
			if !has {
				continue
			}
			part := coatPart{mesh: *n.Mesh, prim: k}
			var ok bool
			if part.points, ok = d.points(pos, bin); !ok {
				return nil, 0, errCoatPacked
			}
			if p.Indices == nil {
				part.order = make([]uint32, len(part.points)/3*3)
				for q := range part.order {
					part.order[q] = uint32(q)
				}
			} else if part.order, ok = d.indices(*p.Indices, bin); !ok {
				return nil, 0, errCoatPacked
			}
			part.order = part.order[:len(part.order)/3*3]
			if slices.ContainsFunc(part.order, func(q uint32) bool { return int(q) >= len(part.points) }) {
				return nil, 0, errCoatPacked
			}
			if normal, has := p.Attributes["NORMAL"]; has {
				if part.normals, ok = d.points(normal, bin); !ok || len(part.normals) != len(part.points) {
					part.normals = nil
				}
			}
			if part.at = doc.standing(d, p, part.points, n.Skin, world, i, bin); part.at == nil {
				return nil, 0, errCoatPacked
			}
			if n.Skin == nil {
				w := world[i]
				part.mirrored = dot3(cross3(vec3{w[0], w[1], w[2]}, vec3{w[4], w[5], w[6]}), vec3{w[8], w[9], w[10]}) < 0
			}
			if tris += len(part.order) / 3; tris > coatMost {
				return nil, 0, errCoatBig
			}
			if len(part.order) > 0 {
				parts = append(parts, part)
			}
		}
	}
	if len(parts) == 0 {
		if kept > 0 {
			return nil, kept, errCoatCards
		}
		return nil, 0, errCoatPacked
	}
	return parts, kept, nil
}

// standing is where a part's corners are in the scene; those of a skin go where its bones have them at rest.
func (doc *coatDoc) standing(d *skinDoc, p coatPrimitive, points [][3]float32, skin *int, world [][16]float64, node int, bin []byte) []vec3 {
	at := make([]vec3, len(points))
	joints, hasJ := p.Attributes["JOINTS_0"]
	weights, hasW := p.Attributes["WEIGHTS_0"]
	if skin == nil || !hasJ || !hasW {
		for i, q := range points {
			at[i] = mat4Point(world[node], vec3{float64(q[0]), float64(q[1]), float64(q[2])})
		}
		return at
	}
	if *skin < 0 || *skin >= len(doc.Skins) {
		return nil
	}
	s := doc.Skins[*skin]
	bones := make([][16]float64, len(s.Joints))
	for i, j := range s.Joints {
		if j < 0 || j >= len(world) {
			return nil
		}
		bones[i] = world[j]
	}
	if s.InverseBindMatrices != nil {
		b, stride, count, ok := d.stored(*s.InverseBindMatrices, "MAT4", 5126, 64, bin)
		if !ok || count < len(bones) {
			return nil
		}
		for i := range bones {
			var m [16]float64
			for k := range m {
				m[k] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i*stride+4*k:])))
			}
			bones[i] = mat4Mul(bones[i], m)
		}
	}
	js, ok1 := d.numbers(joints, 4, bin)
	ws, ok2 := d.numbers(weights, 4, bin)
	if !ok1 || !ok2 || len(js) != 4*len(points) || len(ws) != 4*len(points) {
		return nil
	}
	for i, q := range points {
		var sum vec3
		all := 0.0
		for k := range 4 {
			j, w := int(js[4*i+k]), ws[4*i+k]
			if w <= 0 || j < 0 || j >= len(bones) {
				continue
			}
			v := mat4Point(bones[j], vec3{float64(q[0]), float64(q[1]), float64(q[2])})
			for a := range 3 {
				sum[a] += w * v[a]
			}
			all += w
		}
		if all <= 0 {
			sum, all = mat4Point(world[node], vec3{float64(q[0]), float64(q[1]), float64(q[2])}), 1
		}
		for a := range 3 {
			at[i][a] = sum[a] / all
		}
	}
	return at
}

// numbers reads an accessor of n numbers each, whatever they're stored as.
func (d *skinDoc) numbers(accessor, n int, bin []byte) ([]float64, bool) {
	if accessor < 0 || accessor >= len(d.Accessors) {
		return nil, false
	}
	kind := d.Accessors[accessor].ComponentType
	size := componentBytes(kind)
	b, stride, count, ok := d.stored(accessor, "VEC"+fmt.Sprint(n), kind, size*n, bin)
	if !ok || size == 0 {
		return nil, false
	}
	out := make([]float64, 0, count*n)
	for i := range count {
		for k := range n {
			v := b[i*stride+k*size:]
			switch kind {
			case 5121:
				out = append(out, float64(v[0]))
			case 5123:
				out = append(out, float64(binary.LittleEndian.Uint16(v)))
			case 5125:
				out = append(out, float64(binary.LittleEndian.Uint32(v)))
			case 5126:
				out = append(out, float64(math.Float32frombits(binary.LittleEndian.Uint32(v))))
			default:
				return nil, false
			}
		}
	}
	return out, true
}

func componentBytes(kind int) int {
	return map[int]int{5120: 1, 5121: 1, 5122: 2, 5123: 2, 5125: 4, 5126: 4}[kind]
}

// ---------- the model as one skin ----------

// coatMesh is all of a model's covered parts in one: its corners in the scene, those at the same place being one.
type coatMesh struct {
	at     []vec3   // every part's corners
	one    []uint32 // which place each is at
	places []vec3   // the places
	order  []uint32 // by corner
	tris   int
	normal []vec3    // each face's
	area   []float64 // and its size
	beside [][3]int32
	lo, hi vec3
}

func newCoatMesh(parts []coatPart) *coatMesh {
	m := &coatMesh{lo: vec3{math.Inf(1), math.Inf(1), math.Inf(1)}, hi: vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}}
	for i := range parts {
		p := &parts[i]
		p.first, p.from = len(m.order)/3, uint32(len(m.at))
		m.at = append(m.at, p.at...)
		for _, q := range p.order {
			m.order = append(m.order, p.from+q)
			for a := range 3 {
				v := p.at[q][a]
				m.lo[a], m.hi[a] = min(m.lo[a], v), max(m.hi[a], v)
			}
		}
	}
	m.tris = len(m.order) / 3
	if m.tris == 0 {
		return m
	}
	mirrored := make([]bool, m.tris)
	for i := range parts {
		for t := range len(parts[i].order) / 3 {
			mirrored[parts[i].first+t] = parts[i].mirrored
		}
	}
	fine := max(m.hi[0]-m.lo[0], m.hi[1]-m.lo[1], m.hi[2]-m.lo[2]) * 2e-6
	if !(fine > 0) || math.IsInf(fine, 0) {
		m.tris = 0
		return m
	}
	ids := make(map[[3]int64]uint32, len(m.at)/2)
	m.one = make([]uint32, len(m.at))
	for i, p := range m.at {
		k := [3]int64{int64(math.Round((p[0] - m.lo[0]) / fine)), int64(math.Round((p[1] - m.lo[1]) / fine)), int64(math.Round((p[2] - m.lo[2]) / fine))}
		id, known := ids[k]
		if !known {
			id = uint32(len(m.places))
			ids[k] = id
			m.places = append(m.places, p)
		}
		m.one[i] = id
	}
	m.normal, m.area, m.beside = make([]vec3, m.tris), make([]float64, m.tris), make([][3]int32, m.tris)
	edges := make(map[uint64]int32, m.tris*3/2)
	for t := range m.tris {
		a, b, c := m.at[m.order[3*t]], m.at[m.order[3*t+1]], m.at[m.order[3*t+2]]
		n := cross3(sub3(b, a), sub3(c, a))
		l := math.Sqrt(dot3(n, n))
		if m.area[t] = l / 2; l > 0 {
			if mirrored[t] {
				l = -l
			}
			m.normal[t] = vec3{n[0] / l, n[1] / l, n[2] / l}
		}
		for k := range 3 {
			m.beside[t][k] = -1
			p, q := m.one[m.order[3*t+k]], m.one[m.order[3*t+(k+1)%3]]
			if p > q {
				p, q = q, p
			}
			key := uint64(p)<<32 | uint64(q)
			if other, has := edges[key]; has && other >= 0 {
				o, e := other/3, other%3
				m.beside[t][k], m.beside[o][e] = o, int32(t)
				edges[key] = -1
			} else if !has {
				edges[key] = int32(3*t + k)
			}
		}
	}
	return m
}

// squareUp turns the corners, as the material is laid on them, until the thing's own sides are the sides it's laid on from:
// one that was drawn a little from the side stands askew in its file. The file's corners stay as they are.
func (m *coatMesh) squareUp() {
	some := make([][2]float64, 0, 4096)
	for i := 0; i < len(m.places); i += max(1, len(m.places)/4096) {
		some = append(some, [2]float64{m.places[i][0], m.places[i][2]})
	}
	ground := func(by float64) float64 { // how much ground the box round it takes
		sin, cos := math.Sincos(by * math.Pi / 180)
		x0, x1, z0, z1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
		for _, p := range some {
			x, z := p[0]*cos+p[1]*sin, p[1]*cos-p[0]*sin
			x0, x1, z0, z1 = min(x0, x), max(x1, x), min(z0, z), max(z1, z)
		}
		return (x1 - x0) * (z1 - z0)
	}
	best, least := 0.0, ground(0)
	first := least
	for by := -44.0; by <= 45; by++ {
		if g := ground(by); g < least {
			best, least = by, g
		}
	}
	for near, by := best, best-0.75; by <= near+0.8; by += 0.25 {
		if g := ground(by); g < least {
			best, least = by, g
		}
	}
	if least >= 0.95*first { // a round thing has no sides of its own
		return
	}
	sin, cos := math.Sincos(best * math.Pi / 180)
	turn := func(p vec3) vec3 { return vec3{p[0]*cos + p[2]*sin, p[1], p[2]*cos - p[0]*sin} }
	for i, p := range m.at {
		m.at[i] = turn(p)
	}
	for i, p := range m.places {
		m.places[i] = turn(p)
	}
	for i, n := range m.normal {
		m.normal[i] = turn(n)
	}
	m.lo, m.hi = vec3{math.Inf(1), m.lo[1], math.Inf(1)}, vec3{math.Inf(-1), m.hi[1], math.Inf(-1)}
	for _, q := range m.order {
		for _, a := range [2]int{0, 2} {
			m.lo[a], m.hi[a] = min(m.lo[a], m.at[q][a]), max(m.hi[a], m.at[q][a])
		}
	}
}

// ---------- which side each face takes its picture from ----------

// The sides, going round a thing as somebody walking round it sees them, then its top and its foot.
const (
	sideFront = iota // +Z
	sideRight        // +X
	sideBack         // -Z
	sideLeft         // -X
	sideTop          // +Y
	sideFoot         // -Y
)

var sideAxis = [6]struct {
	axis int
	way  float64
}{{2, 1}, {0, 1}, {2, -1}, {0, -1}, {1, 1}, {1, -1}}

// looksTo is how squarely a direction looks to a side.
func looksTo(n vec3, side uint8) float64 { return n[sideAxis[side].axis] * sideAxis[side].way }

func sideOf(n vec3) uint8 {
	best := uint8(0)
	for s := uint8(1); s < 6; s++ {
		if looksTo(n, s) > looksTo(n, best)+1e-9 {
			best = s
		}
	}
	return best
}

// sidesOf is the side each face takes its picture from: the one it looks to, but as those round it do where they'd go to
// and fro between two, so that a rounded shoulder isn't a mosaic.
func (m *coatMesh) sidesOf() []uint8 {
	calm := slices.Clone(m.normal)
	next := make([]vec3, m.tris)
	for range 6 {
		for t := range calm {
			sum := vec3{calm[t][0] * m.area[t], calm[t][1] * m.area[t], calm[t][2] * m.area[t]}
			for _, o := range m.beside[t] {
				if o >= 0 && dot3(m.normal[t], m.normal[o]) > 0.5 { // not round an edge
					for a := range 3 {
						sum[a] += calm[o][a] * m.area[o]
					}
				}
			}
			if l := math.Sqrt(dot3(sum, sum)); l > 0 {
				next[t] = vec3{sum[0] / l, sum[1] / l, sum[2] / l}
			} else {
				next[t] = calm[t]
			}
		}
		calm, next = next, calm
	}
	sides := make([]uint8, m.tris)
	for t := range sides {
		if sides[t] = sideOf(calm[t]); looksTo(m.normal[t], sides[t]) < coatLeast {
			sides[t] = sideOf(m.normal[t])
		}
	}
	m.withoutSpots(sides)
	return sides
}

// withoutSpots gives small patches amid others the side of those, where their faces look that way at all.
func (m *coatMesh) withoutSpots(sides []uint8) {
	all := 0.0
	for _, a := range m.area {
		all += a
	}
	for range 2 {
		seen := make([]bool, m.tris)
		var stack, patch []int32
		for t := range m.tris {
			if seen[t] {
				continue
			}
			stack, patch = append(stack[:0], int32(t)), patch[:0]
			seen[t] = true
			size, round := 0.0, [6]float64{}
			for len(stack) > 0 {
				q := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				patch = append(patch, q)
				size += m.area[q]
				for k, o := range m.beside[q] {
					if o < 0 {
						continue
					} else if sides[o] != sides[t] {
						a, b := m.places[m.one[m.order[3*int(q)+k]]], m.places[m.one[m.order[3*int(q)+(k+1)%3]]]
						round[sides[o]] += math.Sqrt(dot3(sub3(a, b), sub3(a, b)))
					} else if !seen[o] {
						seen[o] = true
						stack = append(stack, o)
					}
				}
			}
			if size > all*0.002 {
				continue
			}
			to := uint8(0)
			for s := range round {
				if round[s] > round[to] {
					to = uint8(s)
				}
			}
			if round[to] == 0 {
				continue
			}
			for _, q := range patch {
				if looksTo(m.normal[q], to) >= coatLeast/2 {
					sides[q] = to
				}
			}
		}
	}
}

// placesOf is where on the picture each corner of each face lies, in pictures. Going round a thing the picture goes on from
// side to side, and from the front over its top; where it goes round twice or more, it also ends where it began. turned are
// the faces that have the picture turned, to have its grain run along the thing.
func (m *coatMesh) placesOf(sides []uint8, every float64, grain, across bool) (out [][2]float32, turned []bool) {
	w, h, deep := m.hi[0]-m.lo[0], m.hi[1]-m.lo[1], m.hi[2]-m.lo[2]
	round := every
	if n := math.Round(2 * (w + deep) / every); n >= 2 {
		round = 2 * (w + deep) / n
	}
	turned = make([]bool, m.tris)
	if grain {
		usual := [6]bool{} // the thing's length runs from left to right on these sides
		long := 1
		if w > h && w >= deep {
			long = 0
		} else if deep > h {
			long = 2
		}
		for s := range usual {
			switch s {
			case sideFront, sideBack:
				usual[s] = long == 0
			case sideRight, sideLeft:
				usual[s] = long == 2
			default:
				usual[s] = long != 2
			}
		}
		for t, along := range m.grainAlong(sides, usual) {
			turned[t] = along != across
		}
	}
	out = make([][2]float32, len(m.order))
	for i, q := range m.order {
		p := m.at[q]
		x, y, z := p[0]-m.lo[0], m.hi[1]-p[1], m.hi[2]-p[2] // from its left, its top and its front
		var u, v float64
		s := sides[i/3]
		switch s {
		case sideFront:
			u, v = x/round, y/every
		case sideRight:
			u, v = (w+z)/round, y/every
		case sideBack:
			u, v = (w+deep+w-x)/round, y/every
		case sideLeft:
			u, v = (2*w+deep+deep-z)/round, y/every
		case sideTop:
			u, v = x/round, -z/every
		default:
			u, v = x/round, (h+z)/every
		}
		if turned[i/3] {
			u, v = v, -u
		}
		out[i] = [2]float32{float32(u), float32(v)}
	}
	return out, turned
}

// grainOf says whether the grain of a material that has one runs from left to right on its picture: light and dark change
// most across it.
func grainOf(c coat) (across bool) {
	if !c.Grain {
		return false
	}
	img, _, err := image.Decode(bytes.NewReader(c.Colour))
	if err != nil {
		return false
	}
	l := shrink(img, 256)
	b := l.Bounds()
	light := func(x, y int) float64 {
		p := l.NRGBAAt(b.Min.X+x%b.Dx(), b.Min.Y+y%b.Dy())
		return 0.3*float64(p.R) + 0.59*float64(p.G) + 0.11*float64(p.B)
	}
	var dx, dy float64
	for y := range b.Dy() {
		for x := range b.Dx() {
			dx += math.Abs(light(x+1, y) - light(x, y))
			dy += math.Abs(light(x, y+1) - light(x, y))
		}
	}
	return dy > dx
}

// ---------- the file ----------

// coatFile puts a GLB together anew: what stays of the old one, and the coat.
type coatFile struct {
	d         *skinDoc
	raw       map[string]any
	old       []byte
	bin       bytes.Buffer
	views     []any
	accessors []any
	moved     map[int]int // where the old accessors went
	pictures  []any
	textures  []any
	stuffs    []any
	was       map[int]int // and the materials some parts keep
}

func newCoatFile(d *skinDoc, raw map[string]any, bin []byte) *coatFile {
	return &coatFile{d: d, raw: raw, old: bin, moved: map[int]int{}, was: map[int]int{}}
}

func (w *coatFile) view(b []byte, target int) int {
	for w.bin.Len()%4 != 0 {
		w.bin.WriteByte(0)
	}
	v := map[string]any{"buffer": 0, "byteOffset": w.bin.Len(), "byteLength": len(b)}
	if target != 0 {
		v["target"] = target
	}
	w.bin.Write(b)
	w.views = append(w.views, v)
	return len(w.views) - 1
}

// rows are an accessor's values one after another, how many bytes each has, and what the file says of them.
func (w *coatFile) rows(accessor int) (b []byte, size int, about map[string]any, err error) {
	list, _ := w.raw["accessors"].([]any)
	if accessor < 0 || accessor >= len(w.d.Accessors) || accessor >= len(list) {
		return nil, 0, nil, errCoatPacked
	}
	a := w.d.Accessors[accessor]
	many := map[string]int{"SCALAR": 1, "VEC2": 2, "VEC3": 3, "VEC4": 4, "MAT4": 16}[a.Type]
	if size = many * componentBytes(a.ComponentType); size == 0 {
		return nil, 0, nil, errCoatPacked
	}
	from, stride, count, ok := w.d.stored(accessor, a.Type, a.ComponentType, size, w.old)
	if !ok {
		return nil, 0, nil, errCoatPacked
	}
	b = make([]byte, 0, count*size)
	for i := range count {
		b = append(b, from[i*stride:i*stride+size]...)
	}
	about, _ = list[accessor].(map[string]any)
	return b, size, about, nil
}

// accessor writes values as an accessor of their own, said to be what about says.
func (w *coatFile) accessor(b []byte, size int, about map[string]any, target int) int {
	out := map[string]any{}
	for k, v := range about {
		if k != "bufferView" && k != "byteOffset" && k != "sparse" && k != "count" {
			out[k] = v
		}
	}
	out["count"] = len(b) / size
	if pad := (4 - size%4) % 4; pad > 0 && target == 34962 { // each corner's values begin at a multiple of four
		wide := make([]byte, 0, len(b)/size*(size+pad))
		for i := 0; i < len(b); i += size {
			wide = append(append(wide, b[i:i+size]...), make([]byte, pad)...)
		}
		v := w.view(wide, target)
		w.views[v].(map[string]any)["byteStride"] = size + pad
		out["bufferView"] = v
	} else {
		out["bufferView"] = w.view(b, target)
	}
	w.accessors = append(w.accessors, out)
	return len(w.accessors) - 1
}

// keep takes an accessor over as it is.
func (w *coatFile) keep(accessor any, target int) (int, error) {
	i, ok := wholeNumber(accessor)
	if !ok {
		return 0, errCoatPacked
	}
	if to, done := w.moved[i]; done {
		return to, nil
	}
	b, size, about, err := w.rows(i)
	if err != nil {
		return 0, err
	}
	w.moved[i] = w.accessor(b, size, about, target)
	return w.moved[i], nil
}

func wholeNumber(v any) (int, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return int(i), err == nil
}

// picture puts a picture into the file, and gives its texture.
func (w *coatFile) picture(b []byte, mime string) int {
	w.pictures = append(w.pictures, map[string]any{"bufferView": w.view(b, 0), "mimeType": mime})
	w.textures = append(w.textures, map[string]any{"source": len(w.pictures) - 1, "sampler": 0})
	return len(w.textures) - 1
}

// material makes the coat's material.
func (w *coatFile) material(c coat) (int, error) {
	for _, b := range [][]byte{c.Colour, c.Relief, c.Rough} {
		if len(b) == 0 {
			return 0, errors.New("the material lacks one of its files")
		}
	}
	relief, _, err := image.Decode(bytes.NewReader(c.Relief))
	if err != nil {
		return 0, fmt.Errorf("the material's relief can't be read: %w", err)
	}
	var fine bytes.Buffer // a fifth of a PNG's size, and no eye tells them apart on a thing
	if err := jpeg.Encode(&fine, relief, &jpeg.Options{Quality: 93}); err != nil {
		return 0, err
	}
	rough, metal, matt := c.Rough, 0, 1.0
	if c.Metal > 0 {
		if rough, err = shining(c); err != nil {
			return 0, err
		}
		metal = 1
	} else if c.Matt > 0 {
		matt = c.Matt
	}
	both := w.picture(rough, "image/jpeg")
	w.stuffs = append(w.stuffs, map[string]any{"name": c.Name, "extras": map[string]any{"chimera_covered": true},
		"pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]any{"index": w.picture(c.Colour, "image/jpeg")},
			"metallicRoughnessTexture": map[string]any{"index": both}, "metallicFactor": metal, "roughnessFactor": matt},
		"normalTexture": map[string]any{"index": w.picture(fine.Bytes(), "image/jpeg"), "scale": coatRelief}, "occlusionTexture": map[string]any{"index": both}})
	return len(w.stuffs) - 1, nil
}

// shining is a surface's shade and roughness with how much of it is metal beside them: all of it, less where a grey metal
// has rusted. Bare metal is smoother than the tools take it for, who see a dull brown and think of leather.
func shining(c coat) ([]byte, error) {
	rough, _, err := image.Decode(bytes.NewReader(c.Rough))
	if err != nil {
		return nil, fmt.Errorf("the material's roughness can't be read: %w", err)
	}
	colour, _, err := image.Decode(bytes.NewReader(c.Colour))
	if err != nil {
		return nil, fmt.Errorf("the material's colours can't be read: %w", err)
	}
	r, k := rough.Bounds(), colour.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := range r.Dy() {
		for x := range r.Dx() {
			o, g, _, _ := rough.At(r.Min.X+x, r.Min.Y+y).RGBA()
			metal := c.Metal
			if c.Rusts {
				cr, cg, cb, _ := colour.At(k.Min.X+x*k.Dx()/r.Dx(), k.Min.Y+y*k.Dy()/r.Dy()).RGBA()
				strong := float64(max(cr, cg, cb)-min(cr, cg, cb)) / float64(max(cr, cg, cb, 1))
				metal *= 1 - smooth(0.18, 0.45, strong)
			}
			dull := float64(g) / 0xffff
			if c.Matt > 0 {
				dull *= 1 - (1-c.Matt)*metal/c.Metal
			}
			out.SetRGBA(x, y, color.RGBA{uint8(o >> 8), unit8(dull), unit8(metal), 255})
		}
	}
	var b bytes.Buffer
	err = jpeg.Encode(&b, out, &jpeg.Options{Quality: 90})
	return b.Bytes(), err
}

// part writes one part anew. Its corners are the old ones, each as often as the picture needs it to be; those that differed
// only in where the old picture lay are one again.
func (w *coatFile) part(p *coatPart, m *coatMesh, sides []uint8, places [][2]float32, shade [][3]uint8, smooth bool, stuff int) error {
	prim, err := w.primitive(p.mesh, p.prim)
	if err != nil {
		return err
	}
	type column struct {
		name  string
		where map[string]any // the attributes, or one of the shapes it can take
		b     []byte
		size  int
		about map[string]any
		out   []byte
	}
	var cols []*column
	take := func(of map[string]any, drop func(string) bool) error {
		for _, name := range sortedKeys(of) {
			if drop(name) {
				delete(of, name)
				continue
			}
			i, ok := wholeNumber(of[name])
			if !ok {
				return errCoatPacked
			}
			b, size, about, err := w.rows(i)
			if err != nil {
				return err
			}
			if len(b)/size != len(p.points) {
				return errCoatPacked
			}
			cols = append(cols, &column{name: name, where: of, b: b, size: size, about: about})
		}
		return nil
	}
	attributes, _ := prim["attributes"].(map[string]any)
	if attributes == nil {
		return errCoatPacked
	}
	round := p.normals == nil || smooth && flatFaces(p)
	var normals [][3]float32
	if round {
		normals = roundNormals(p, m)
	}
	painted := func(name string) bool {
		return strings.HasPrefix(name, "TEXCOORD_") || strings.HasPrefix(name, "COLOR_") || name == "TANGENT" || name == "NORMAL" && round
	}
	if err := take(attributes, painted); err != nil {
		return err
	}
	if shapes, ok := prim["targets"].([]any); ok {
		for _, s := range shapes {
			of, ok := s.(map[string]any)
			if !ok {
				return errCoatPacked
			}
			if err := take(of, func(name string) bool { return painted(name) && name != "NORMAL" }); err != nil {
				return err
			}
		}
	}
	known := make(map[string]uint32, len(p.points))
	order := make([]uint32, len(p.order))
	var uv, colour, normal []byte
	var row []byte
	n := uint32(0)
	for i, q := range p.order {
		g := 3*p.first + i
		row = row[:0]
		for _, c := range cols {
			row = append(row, c.b[int(q)*c.size:(int(q)+1)*c.size]...)
		}
		if round {
			for _, v := range normals[i] {
				row = binary.LittleEndian.AppendUint32(row, math.Float32bits(v))
			}
		}
		row = append(row, sides[g/3])
		id, has := known[string(row)]
		if !has {
			id = n
			n++
			known[string(row)] = id
			for _, c := range cols {
				c.out = append(c.out, c.b[int(q)*c.size:(int(q)+1)*c.size]...)
			}
			for _, v := range places[g] {
				uv = binary.LittleEndian.AppendUint32(uv, math.Float32bits(v))
			}
			s := shade[m.one[p.from+q]]
			colour = append(colour, s[0], s[1], s[2], 255)
			if round {
				for _, v := range normals[i] {
					normal = binary.LittleEndian.AppendUint32(normal, math.Float32bits(v))
				}
			}
		}
		order[i] = id
	}
	for i, c := range cols {
		if c.name == "POSITION" && c.size == 12 { // how far it reaches, which a file has to say
			about := map[string]any{}
			for k, v := range c.about {
				about[k] = v
			}
			about["min"], about["max"] = reachOf(c.out)
			cols[i].about = about
		}
		c.where[c.name] = w.accessor(c.out, c.size, c.about, 34962)
	}
	vec := func(kind string, component int) map[string]any {
		return map[string]any{"type": kind, "componentType": component}
	}
	if round {
		attributes["NORMAL"] = w.accessor(normal, 12, vec("VEC3", 5126), 34962)
	}
	attributes["TEXCOORD_0"] = w.accessor(uv, 8, vec("VEC2", 5126), 34962)
	about := vec("VEC4", 5121)
	about["normalized"] = true
	attributes["COLOR_0"] = w.accessor(colour, 4, about, 34962)
	if n < 65535 {
		b := make([]byte, 0, 2*len(order))
		for _, i := range order {
			b = binary.LittleEndian.AppendUint16(b, uint16(i))
		}
		prim["indices"] = w.accessor(b, 2, vec("SCALAR", 5123), 34963)
	} else {
		b := make([]byte, 0, 4*len(order))
		for _, i := range order {
			b = binary.LittleEndian.AppendUint32(b, i)
		}
		prim["indices"] = w.accessor(b, 4, vec("SCALAR", 5125), 34963)
	}
	prim["material"] = stuff
	delete(prim, "extensions")
	prim["covered"] = true // until the file is finished
	return nil
}

// reachOf is how far places reach, each three numbers.
func reachOf(b []byte) (lo, hi []float32) {
	for i := 0; i+12 <= len(b); i += 12 {
		for a := range 3 {
			v := math.Float32frombits(binary.LittleEndian.Uint32(b[i+4*a:]))
			if i == 0 {
				lo, hi = append(lo, v), append(hi, v)
			}
			lo[a], hi[a] = min(lo[a], v), max(hi[a], v)
		}
	}
	return lo, hi
}

func (w *coatFile) primitive(mesh, prim int) (map[string]any, error) {
	meshes, _ := w.raw["meshes"].([]any)
	if mesh < len(meshes) {
		if m, ok := meshes[mesh].(map[string]any); ok {
			if list, ok := m["primitives"].([]any); ok && prim < len(list) {
				if p, ok := list[prim].(map[string]any); ok {
					return p, nil
				}
			}
		}
	}
	return nil, errCoatPacked
}

// flatFaces says whether a part's faces are all shaded flat: its file has a corner for each face.
func flatFaces(p *coatPart) bool {
	flat := 0
	for i := 0; i+2 < len(p.order); i += 3 {
		a, b, c := p.normals[p.order[i]], p.normals[p.order[i+1]], p.normals[p.order[i+2]]
		if a == b && b == c {
			flat++
		}
	}
	return flat > len(p.order)/3*9/10
}

// roundNormals is where each corner of each face looks to, going softly from face to face but not over an edge.
func roundNormals(p *coatPart, m *coatMesh) [][3]float32 {
	type corner struct {
		normal vec3
		weight float64
	}
	face := make([]vec3, len(p.order)/3) // by the part's own corners, which the file's normals are for
	round := make(map[uint32][]corner, len(p.points))
	for t := range face {
		var v [3]vec3
		for k := range 3 {
			q := p.points[p.order[3*t+k]]
			v[k] = vec3{float64(q[0]), float64(q[1]), float64(q[2])}
		}
		n := cross3(sub3(v[1], v[0]), sub3(v[2], v[0]))
		if l := math.Sqrt(dot3(n, n)); l > 0 {
			face[t] = vec3{n[0] / l, n[1] / l, n[2] / l}
		}
		for k := range 3 {
			a, b := sub3(v[(k+1)%3], v[k]), sub3(v[(k+2)%3], v[k])
			wide := 0.0
			if la, lb := math.Sqrt(dot3(a, a)), math.Sqrt(dot3(b, b)); la > 0 && lb > 0 {
				wide = math.Acos(min(max(dot3(a, b)/la/lb, -1), 1))
			}
			at := m.one[p.from+p.order[3*t+k]]
			round[at] = append(round[at], corner{face[t], wide})
		}
	}
	near := math.Cos(coatCrease)
	out := make([][3]float32, len(p.order))
	for i, q := range p.order {
		mine := face[i/3]
		var sum vec3
		for _, c := range round[m.one[p.from+q]] {
			if dot3(c.normal, mine) >= near {
				for a := range 3 {
					sum[a] += c.normal[a] * c.weight
				}
			}
		}
		if dot3(sum, sum) < 1e-12 {
			sum = mine
		}
		if l := math.Sqrt(dot3(sum, sum)); l > 0 {
			for a := range 3 {
				out[i][a] = float32(math.Round(sum[a]/l*4096) / 4096) // two that hardly differ are one corner
			}
		} else {
			out[i] = [3]float32{0, 1, 0}
		}
	}
	return out
}

// finish takes over what stays of the old file (its other parts, its bones and its movements), and writes the new one.
func (w *coatFile) finish() ([]byte, error) {
	meshes, _ := w.raw["meshes"].([]any)
	for _, m := range meshes {
		mesh, _ := m.(map[string]any)
		list, _ := mesh["primitives"].([]any)
		for _, x := range list {
			p, ok := x.(map[string]any)
			if !ok {
				return nil, errCoatPacked
			}
			if p["covered"] != nil {
				delete(p, "covered")
				continue
			}
			sets := []any{p["attributes"]}
			if t, ok := p["targets"].([]any); ok {
				sets = append(sets, t...)
			}
			for _, s := range sets {
				of, _ := s.(map[string]any)
				for k, v := range of {
					to, err := w.keep(v, 34962)
					if err != nil {
						return nil, err
					}
					of[k] = to
				}
			}
			if v, has := p["indices"]; has {
				to, err := w.keep(v, 34963)
				if err != nil {
					return nil, err
				}
				p["indices"] = to
			}
			if v, has := p["material"]; has {
				to, err := w.keepMaterial(v)
				if err != nil {
					return nil, err
				}
				p["material"] = to
			}
			delete(p, "extensions")
		}
	}
	each := func(list any, do func(map[string]any) error) error {
		all, _ := list.([]any)
		for _, x := range all {
			if one, ok := x.(map[string]any); ok {
				if err := do(one); err != nil {
					return err
				}
			}
		}
		return nil
	}
	swap := func(of map[string]any, key string) error {
		if v, has := of[key]; has {
			to, err := w.keep(v, 0)
			if err != nil {
				return err
			}
			of[key] = to
		}
		return nil
	}
	if err := each(w.raw["skins"], func(s map[string]any) error { return swap(s, "inverseBindMatrices") }); err != nil {
		return nil, err
	}
	if err := each(w.raw["animations"], func(a map[string]any) error {
		return each(a["samplers"], func(s map[string]any) error {
			if err := swap(s, "input"); err != nil {
				return err
			}
			return swap(s, "output")
		})
	}); err != nil {
		return nil, err
	}
	w.raw["accessors"], w.raw["bufferViews"] = w.accessors, w.views
	w.raw["materials"], w.raw["textures"], w.raw["images"] = w.stuffs, w.textures, w.pictures
	samplers := []any{map[string]any{"magFilter": 9729, "minFilter": 9987, "wrapS": 10497, "wrapT": 10497}}
	if old, ok := w.raw["samplers"].([]any); ok && len(w.was) > 0 {
		samplers = append(samplers, old...)
	}
	w.raw["samplers"] = samplers
	w.raw["buffers"] = []any{map[string]any{"byteLength": w.bin.Len()}}
	for _, key := range []string{"extensionsUsed", "extensionsRequired"} {
		list, ok := w.raw[key].([]any)
		if !ok {
			continue
		}
		list = slices.DeleteFunc(list, func(x any) bool {
			s, _ := x.(string)
			return coatKnows(s) && s != "KHR_lights_punctual" && len(w.was) == 0
		})
		if w.raw[key] = list; len(list) == 0 {
			delete(w.raw, key)
		}
	}
	for w.bin.Len()%4 != 0 {
		w.bin.WriteByte(0)
	}
	return writeGLB(w.raw, w.bin.Bytes())
}

// keepMaterial takes over the material of a part that keeps its own, with its pictures.
func (w *coatFile) keepMaterial(v any) (int, error) {
	i, ok := wholeNumber(v)
	list, _ := w.raw["materials"].([]any)
	if !ok || i < 0 || i >= len(list) {
		return 0, errCoatPacked
	}
	if to, done := w.was[i]; done {
		return to, nil
	}
	textures, _ := w.raw["textures"].([]any)
	pictures, _ := w.raw["images"].([]any)
	var bad error
	var look func(x any)
	look = func(x any) {
		of, ok := x.(map[string]any)
		if !ok {
			return
		}
		for k, v := range of {
			t, isMap := v.(map[string]any)
			at, isAt := -1, false
			if isMap {
				at, isAt = wholeNumber(t["index"])
			}
			if !strings.HasSuffix(k, "Texture") || !isAt {
				look(v)
				continue
			}
			if at < 0 || at >= len(textures) {
				bad = errCoatPacked
				return
			}
			old, _ := textures[at].(map[string]any)
			from, has := wholeNumber(old["source"])
			if !has || from < 0 || from >= len(pictures) {
				bad = errCoatPacked // one that only an extension names
				return
			}
			pic, _ := pictures[from].(map[string]any)
			view, has := wholeNumber(pic["bufferView"])
			if !has || view < 0 || view >= len(w.d.BufferViews) {
				bad = errCoatPacked
				return
			}
			b := w.d.BufferViews[view]
			if b.Buffer != 0 || b.ByteOffset < 0 || b.ByteLength <= 0 || b.ByteOffset+b.ByteLength > len(w.old) {
				bad = errCoatPacked
				return
			}
			mime, _ := pic["mimeType"].(string)
			to := w.picture(w.old[b.ByteOffset:b.ByteOffset+b.ByteLength], mime)
			if s, has := wholeNumber(old["sampler"]); has {
				w.textures[to].(map[string]any)["sampler"] = s + 1 // after the coat's own
			} else {
				delete(w.textures[to].(map[string]any), "sampler")
			}
			t["index"] = to
			look(t)
		}
	}
	look(list[i])
	if bad != nil {
		return 0, bad
	}
	w.stuffs = append(w.stuffs, list[i])
	w.was[i] = len(w.stuffs) - 1
	return w.was[i], nil
}
