package main

// Whether a rigged model's skin follows the right bones. A character is drawn, modeled, and then given the bones and the
// movements of a template, each corner of its skin following the bones nearest to it. Where its arms touched its body in the
// drawing, or a sleeve hangs beside the hip, part of the skin gets the wrong ones, and that shows only once it moves: a
// second pair of arms, a cape torn into strips. Two models that see, shown four poses of such a character, noticed about half
// (Dec 26 2026). It can be measured in the file itself: moved as its own animations move it, a sound skin hardly stretches
// above the hips, whatever it wears, and a wrong one is pulled apart there.
//
// Measured on 63 characters from the user's chats, their shelf and the scenes, judged by eye first: 13 of the 14
// broken ones are told (the last has shards at its hands, which is its shape and not its rig), and one of the 44 sound ones,
// a knight whose shoulder plate smears into its arm; five could be called either way. The arms, chest and head of the other
// sound ones have at most 0.037% of their edges pulled long, those of the broken ones 0.17% and more. Every one of 120 faults
// put in on purpose (a hand on the thigh's bone, a shin on the hips', shards on the hand's) shows by where the bone lies that
// a corner follows, and none of the sound ones has one.

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"slices"
	"strings"
)

const (
	rigFar     = 0.12 // a corner that follows a bone this much of the body's height further away than the nearest one…
	rigFarMost = 0.05 // …is wrong, and so is a skin with more than this percentage of them
	rigLong    = 0.03 // an edge that grows by more than this much of the body's height is pulled long
	rigTorn    = 0.08 // the percentage of edges pulled long, one end above the hips, from which a skin is wrong
	rigBase    = 0.12 // the same for what joins the two feet: a statue's plinth, bent with every step
	rigMost    = 1e6  // triangles: a character has 40,000 or so, which takes a twentieth of a second
)

// rigMoments are the moments a skin is looked at: calm ones, since a lunge pulls any coat apart between the legs.
var rigMoments = []struct {
	clip string
	at   float64 // how far in
}{{"Walk", 0.5}, {"Interact", 0.45}, {"PistolAim", 0.9}}

// rigTrouble says what's off with how a rigged model moves, in words for whoever uses it: "" when nothing is, or when it
// can't be told (no skin, another skeleton than the rig tool's, a file that isn't stored plainly).
func rigTrouble(glb []byte) (off string) {
	defer unharmed("a rig couldn't be measured")
	r, ok := readRig(glb)
	if !ok {
		return ""
	}
	part := make([]string, len(r.joints)) // each joint's part of the body
	have := map[string]bool{}
	for i, j := range r.joints {
		part[i] = bodyPart(r.doc.Nodes[j].Name)
		have[part[i]] = true
	}
	for _, p := range []string{"hips", "chest", "head", "left upper arm", "right upper arm", "left hand", "right hand", "left thigh", "right thigh", "left foot", "right foot"} {
		if !have[p] {
			return ""
		}
	}
	lead := make([]uint16, len(r.points)) // the joint each corner follows most
	for i := range lead {
		k := 0
		for q := 1; q < 4; q++ {
			if r.weights[i][q] > r.weights[i][k] {
				k = q
			}
		}
		lead[i] = r.follows[i][k]
	}
	joints := r.pose(-1, 0)
	still := r.moved(joints)
	low, high := math.Inf(1), math.Inf(-1)
	for _, p := range still {
		low, high = min(low, p[1]), max(high, p[1])
	}
	h := high - low
	if !(h > 0) || math.IsInf(h, 0) {
		return ""
	}
	if s := r.astray(still, joints, lead, part, h); s != "" {
		return "Its rig is off: " + s + ", which pulls it out of shape as it moves." + rigAgain
	}
	above, base, moments := 0.0, 0.0, 0
	torn := map[string]int{}
	foot := func(p string) bool { return strings.HasSuffix(p, " foot") }
	leg := func(p string) bool {
		return p == "hips" || foot(p) || strings.HasSuffix(p, " thigh") || strings.HasSuffix(p, " shin")
	}
	for _, m := range rigMoments {
		clip := slices.IndexFunc(r.doc.Animations, func(a rigClip) bool { return a.Name == m.clip })
		if clip < 0 {
			continue
		}
		moments++
		now := r.moved(r.pose(clip, m.at*r.clipTime(clip)))
		for _, e := range r.edges {
			if howFar(now[e[0]], now[e[1]])-howFar(still[e[0]], still[e[1]]) <= rigLong*h {
				continue
			}
			a, b := part[lead[e[0]]], part[lead[e[1]]]
			switch {
			case a == "" || b == "": // it follows the root, or a bone that's no part of the body: nothing to go by
			case !leg(a) || !leg(b):
				above++
				torn[a]++
				if b != a {
					torn[b]++
				}
			case foot(a) && foot(b):
				base++
			}
		}
	}
	if moments == 0 || len(r.edges) == 0 {
		return ""
	}
	share := 100 / float64(moments*len(r.edges))
	switch {
	case above*share > rigTorn:
		return "Its rig is off: as it moves, the skin is pulled apart at " + worstParts(torn) + "." + rigAgain
	case base*share > rigBase:
		return "What it stands on is part of its skin, so it bends with every step. Ask for it without a base."
	}
	return ""
}

// rigAgain: four of five characters come without such a fault.
const rigAgain = " Made again, it usually comes right."

// rigSays adds what's off with a model's rig to what the rig tool says of it, whose warnings stand at the end.
func rigSays(summary string, glb []byte) string {
	off := rigTrouble(glb)
	if off == "" {
		return summary
	}
	if !strings.Contains(summary, "Warning: ") {
		off = "Warning: " + off
	}
	return strings.TrimSpace(strings.TrimSpace(summary) + " " + off)
}

// worstParts names the one or two parts above the hips that most of the torn edges are at.
func worstParts(torn map[string]int) string {
	type place struct {
		name string
		many int
	}
	var all []place
	add := func(name string, many int) {
		if many > 0 {
			all = append(all, place{name, many})
		}
	}
	for _, limb := range []string{"upper arm", "forearm", "hand"} { // before the body: where an arm tears off it, the arm says more
		if l, r := torn["left "+limb], torn["right "+limb]; 3*min(l, r) > max(l, r) {
			add("both its "+limb+"s", l+r)
		} else {
			add("its left "+limb, l)
			add("its right "+limb, r)
		}
	}
	add("its chest", torn["chest"])
	add("its head", torn["head"])
	if len(all) == 0 {
		return "some of its parts"
	}
	slices.SortStableFunc(all, func(a, b place) int { return b.many - a.many })
	names := []string{all[0].name}
	if len(all) > 1 && 3*all[1].many >= all[0].many {
		names = append(names, all[1].name)
	}
	return andList(names)
}

// bodyPart is the part of the body a bone of the rig tool's skeletons belongs to ("" for one that's none's: the root).
func bodyPart(bone string) string {
	side := ""
	switch {
	case strings.HasSuffix(bone, "_l"):
		side = "left "
	case strings.HasSuffix(bone, "_r"):
		side = "right "
	}
	first, _, _ := strings.Cut(bone, "_")
	switch strings.ToLower(first) {
	case "pelvis":
		return "hips"
	case "spine", "clavicle":
		return "chest"
	case "neck", "head":
		return "head"
	case "upperarm":
		return side + "upper arm"
	case "lowerarm":
		return side + "forearm"
	case "hand", "thumb", "index", "middle", "ring", "pinky":
		return side + "hand"
	case "thigh":
		return side + "thigh"
	case "calf":
		return side + "shin"
	case "foot", "ball":
		return side + "foot"
	}
	return ""
}

func howFar(a, b vec3) float64 {
	return math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]))
}

// astray says which part's skin follows bones that lie far from it, "" when hardly any does. still is each corner's place
// as the model stands, joints where it's carried from there.
func (r *rigged) astray(still []vec3, joints [][16]float64, lead []uint16, part []string, h float64) string {
	at := make([]vec3, len(r.joints)) // where each joint stands
	of := map[int]int{}
	for i, n := range r.joints {
		of[n] = i
		at[i] = mat4Point(joints[i], origin(r.inverse[i]))
	}
	reach := make([][]vec3, len(r.joints)) // where a bone ends: at the joints that hang from it, or where it begins
	for i, n := range r.joints {
		for _, c := range r.doc.Nodes[n].Children {
			if j, ok := of[c]; ok {
				reach[i] = append(reach[i], at[j])
			}
		}
		if len(reach[i]) == 0 {
			reach[i] = []vec3{at[i]}
		}
	}
	away := func(p vec3, j int) float64 {
		d := math.Inf(1)
		for _, end := range reach[j] {
			d = min(d, toBone(p, at[j], end))
		}
		return d
	}
	type pair struct{ skin, bone string }
	wrong, n := map[pair]int{}, 0
	for i, p := range still {
		own := away(p, int(lead[i]))
		near, nearest := own, int(lead[i])
		for j := range reach {
			if d := away(p, j); d < near {
				near, nearest = d, j
			}
		}
		if own-near > rigFar*h {
			n++
			wrong[pair{part[nearest], part[lead[i]]}]++
		}
	}
	if 100*float64(n) <= rigFarMost*float64(len(still)) {
		return ""
	}
	var worst pair
	for w, k := range wrong {
		if w.skin == "" || w.bone == "" || w.skin == w.bone {
			continue
		}
		if best := wrong[worst]; k > best || k == best && (w.skin < worst.skin || w.skin == worst.skin && w.bone < worst.bone) {
			worst = w
		}
	}
	if worst.skin == "" {
		return "some of its skin follows the wrong bones"
	}
	return "skin at its " + worst.skin + " follows its " + worst.bone
}

// toBone is how far a place is from a bone, which runs from a to b.
func toBone(p, a, b vec3) float64 {
	d := sub3(b, a)
	long := dot3(d, d)
	if long < 1e-12 {
		return howFar(p, a)
	}
	t := min(1, max(0, dot3(sub3(p, a), d)/long))
	return howFar(p, vec3{a[0] + t*d[0], a[1] + t*d[1], a[2] + t*d[2]})
}

// origin is the place an evenly scaled matrix carries to nothing: where a joint was when the skin was bound to it.
func origin(m [16]float64) (p vec3) {
	s := m[0]*m[0] + m[1]*m[1] + m[2]*m[2]
	if s == 0 {
		return p
	}
	for k := range 3 {
		p[k] = -(m[4*k]*m[12] + m[4*k+1]*m[13] + m[4*k+2]*m[14]) / s
	}
	return p
}

// rigDoc is what of a glTF document tells how a rigged model moves.
type rigDoc struct {
	skinDoc
	Scene  *int `json:"scene"`
	Scenes []struct {
		Nodes []int `json:"nodes"`
	} `json:"scenes"`
	Nodes []struct {
		Name        string    `json:"name"`
		Mesh        *int      `json:"mesh"`
		Skin        *int      `json:"skin"`
		Children    []int     `json:"children"`
		Matrix      []float64 `json:"matrix"`
		Translation []float64 `json:"translation"`
		Rotation    []float64 `json:"rotation"`
		Scale       []float64 `json:"scale"`
	} `json:"nodes"`
	Skins []struct {
		Joints  []int `json:"joints"`
		Inverse *int  `json:"inverseBindMatrices"`
	} `json:"skins"`
	Animations []rigClip `json:"animations"`
}

// rigClip is one of a model's movements.
type rigClip struct {
	Name     string `json:"name"`
	Samplers []struct {
		Input         int    `json:"input"`
		Output        int    `json:"output"`
		Interpolation string `json:"interpolation"`
	} `json:"samplers"`
	Channels []struct {
		Sampler int `json:"sampler"`
		Target  struct {
			Node *int   `json:"node"`
			Path string `json:"path"`
		} `json:"target"`
	} `json:"channels"`
}

// rigged is a model's skin and skeleton: each corner as it was bound, the bones it follows and how much, and the edges
// between corners.
type rigged struct {
	doc     rigDoc
	bin     []byte
	points  [][3]float32
	follows [][4]uint16 // the joints of the skin
	weights [][4]float32
	edges   [][2]uint32
	joints  []int         // each joint's node
	inverse [][16]float64 // from the bound skin's space into each joint's
	parent  []int         // each node's (-1: none)
	order   []int         // the nodes, parents first
}

// floats reads an accessor of 32-bit numbers, so many to a value.
func (d *skinDoc) floats(accessor int, kind string, each int, bin []byte) ([]float64, bool) {
	b, stride, count, ok := d.stored(accessor, kind, 5126, 4*each, bin)
	if !ok {
		return nil, false
	}
	out := make([]float64, count*each)
	for i := range count {
		for k := range each {
			out[i*each+k] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i*stride+4*k:])))
		}
	}
	return out, true
}

// readRig reads a rigged GLB whose parts are stored plainly. ok is false for any other.
func readRig(glb []byte) (r *rigged, ok bool) {
	if len(glb) < 28 || string(glb[:4]) != "glTF" || string(glb[16:20]) != "JSON" || int(binary.LittleEndian.Uint32(glb[8:])) != len(glb) {
		return nil, false
	}
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	if n <= 0 || 20+n+8 > len(glb) || string(glb[20+n+4:20+n+7]) != "BIN" {
		return nil, false
	}
	r = &rigged{bin: glb[20+n+8:]}
	d := &r.doc
	if json.Unmarshal(glb[20:20+n], d) != nil || len(d.Skins) == 0 {
		return nil, false
	}
	r.parent = make([]int, len(d.Nodes))
	for i := range r.parent {
		r.parent[i] = -1
	}
	for i, node := range d.Nodes {
		for _, c := range node.Children {
			if c < 0 || c >= len(d.Nodes) || r.parent[c] >= 0 || c == i {
				return nil, false
			}
			r.parent[c] = i
		}
	}
	for i := range d.Nodes {
		if r.parent[i] < 0 {
			r.order = append(r.order, i)
		}
	}
	for i := 0; i < len(r.order); i++ {
		r.order = append(r.order, d.Nodes[r.order[i]].Children...)
	}
	if len(r.order) != len(d.Nodes) { // a ring
		return nil, false
	}
	skin := -1
	for _, node := range d.Nodes {
		if node.Mesh == nil || node.Skin == nil || *node.Mesh < 0 || *node.Mesh >= len(d.Meshes) {
			continue
		}
		if skin >= 0 && *node.Skin != skin { // of two skins the first is looked at
			continue
		}
		skin = *node.Skin
		for _, p := range d.Meshes[*node.Mesh].Primitives {
			if p.Mode != nil && *p.Mode != 4 || len(p.Extensions) > 0 || p.Indices == nil {
				return nil, false
			}
			if !r.addPart(p.Attributes, *p.Indices) {
				return nil, false
			}
		}
	}
	if skin < 0 || skin >= len(d.Skins) || len(r.points) == 0 {
		return nil, false
	}
	s := d.Skins[skin]
	if s.Inverse == nil {
		return nil, false
	}
	inv, ok := d.floats(*s.Inverse, "MAT4", 16, r.bin)
	if !ok || len(inv) < 16*len(s.Joints) {
		return nil, false
	}
	for i, j := range s.Joints {
		if j < 0 || j >= len(d.Nodes) {
			return nil, false
		}
		r.joints = append(r.joints, j)
		r.inverse = append(r.inverse, [16]float64(inv[16*i:16*i+16]))
	}
	for _, f := range r.follows {
		for _, j := range f {
			if int(j) >= len(r.joints) {
				return nil, false
			}
		}
	}
	return r, true
}

// addPart adds one part of a mesh: its corners with what they follow, and the edges of its triangles.
func (r *rigged) addPart(attributes map[string]int, indices int) bool {
	d := &r.doc
	at, has := attributes["POSITION"]
	js, has2 := attributes["JOINTS_0"]
	ws, has3 := attributes["WEIGHTS_0"]
	if !has || !has2 || !has3 {
		return false
	}
	points, ok := d.points(at, r.bin)
	order, ok2 := d.indices(indices, r.bin)
	if !ok || !ok2 || len(order) > 3*rigMost || js < 0 || js >= len(d.Accessors) || ws < 0 || ws >= len(d.Accessors) {
		return false
	}
	follows, weights := make([][4]uint16, len(points)), make([][4]float32, len(points))
	kind := d.Accessors[js].ComponentType
	size := map[int]int{5121: 1, 5123: 2}[kind]
	b, stride, count, ok := d.stored(js, "VEC4", kind, 4*size, r.bin)
	if !ok || size == 0 || count != len(points) {
		return false
	}
	for i := range follows {
		for k := range 4 {
			if size == 1 {
				follows[i][k] = uint16(b[i*stride+k])
			} else {
				follows[i][k] = binary.LittleEndian.Uint16(b[i*stride+2*k:])
			}
		}
	}
	kind = d.Accessors[ws].ComponentType
	size = map[int]int{5121: 1, 5123: 2, 5126: 4}[kind]
	if b, stride, count, ok = d.stored(ws, "VEC4", kind, 4*size, r.bin); !ok || size == 0 || count != len(points) {
		return false
	}
	for i := range weights {
		sum := float32(0)
		for k := range 4 {
			var w float32
			switch size {
			case 1:
				w = float32(b[i*stride+k]) / 255
			case 2:
				w = float32(binary.LittleEndian.Uint16(b[i*stride+2*k:])) / 65535
			default:
				w = math.Float32frombits(binary.LittleEndian.Uint32(b[i*stride+4*k:]))
			}
			weights[i][k] = w
			sum += w
		}
		if sum > 0 {
			for k := range 4 {
				weights[i][k] /= sum
			}
		}
	}
	from := uint32(len(r.points))
	seen := make(map[uint64]bool, len(order))
	for f := 0; f+2 < len(order); f += 3 {
		for k := range 3 {
			a, b := order[f+k], order[f+(k+1)%3]
			if int(a) >= len(points) || int(b) >= len(points) {
				return false
			}
			if a > b {
				a, b = b, a
			}
			if key := uint64(a)<<32 | uint64(b); a != b && !seen[key] {
				seen[key] = true
				r.edges = append(r.edges, [2]uint32{from + a, from + b})
			}
		}
	}
	r.points, r.follows, r.weights = append(r.points, points...), append(r.follows, follows...), append(r.weights, weights...)
	return true
}

// clipTime is how long an animation runs, in seconds.
func (r *rigged) clipTime(clip int) float64 {
	long := 0.0
	for _, s := range r.doc.Animations[clip].Samplers {
		if t, ok := r.doc.floats(s.Input, "SCALAR", 1, r.bin); ok {
			long = max(long, t[len(t)-1])
		}
	}
	return long
}

// pose is where each joint carries the bound skin at a moment of an animation (clip -1: as the model stands without one).
func (r *rigged) pose(clip int, at float64) [][16]float64 {
	d := &r.doc
	type trs struct{ t, r, s []float64 }
	own := make([]trs, len(d.Nodes))
	for i, n := range d.Nodes {
		own[i] = trs{n.Translation, n.Rotation, n.Scale}
	}
	moved := make([]bool, len(d.Nodes))
	if clip >= 0 {
		for _, c := range d.Animations[clip].Channels {
			if c.Target.Node == nil || *c.Target.Node < 0 || *c.Target.Node >= len(own) || c.Sampler < 0 || c.Sampler >= len(d.Animations[clip].Samplers) {
				continue
			}
			s, n := d.Animations[clip].Samplers[c.Sampler], *c.Target.Node
			switch c.Target.Path {
			case "translation":
				own[n].t = r.sample(s.Input, s.Output, s.Interpolation, "VEC3", 3, at, own[n].t)
			case "rotation":
				own[n].r = r.sample(s.Input, s.Output, s.Interpolation, "VEC4", 4, at, own[n].r)
			case "scale":
				own[n].s = r.sample(s.Input, s.Output, s.Interpolation, "VEC3", 3, at, own[n].s)
			}
			moved[n] = true
		}
	}
	world := make([][16]float64, len(d.Nodes))
	for _, i := range r.order {
		m := d.Nodes[i].Matrix
		if moved[i] {
			m = nil
		}
		world[i] = nodeMatrix(m, own[i].t, own[i].r, own[i].s)
		if p := r.parent[i]; p >= 0 {
			world[i] = mat4Mul(world[p], world[i])
		}
	}
	out := make([][16]float64, len(r.joints))
	for i, j := range r.joints {
		out[i] = mat4Mul(world[j], r.inverse[i])
	}
	return out
}

// sample is what an animation gives one part of a joint at a moment; what it can't read stays as it was.
func (r *rigged) sample(input, output int, how, kind string, each int, at float64, was []float64) []float64 {
	times, ok := r.doc.floats(input, "SCALAR", 1, r.bin)
	values, ok2 := r.doc.floats(output, kind, each, r.bin)
	if !ok || !ok2 {
		return was
	}
	step, inner := each, 0
	if how == "CUBICSPLINE" { // each value stands between its two tangents: the values alone are near enough here
		step, inner = 3*each, each
	}
	value := func(i int) []float64 { return values[i*step+inner : i*step+inner+each] }
	if len(values) < len(times)*step {
		return was
	}
	i, _ := slices.BinarySearch(times, at)
	switch {
	case i == 0:
		return value(0)
	case i >= len(times):
		return value(len(times) - 1)
	case how == "STEP" && times[i] > at:
		return value(i - 1)
	case how == "STEP":
		return value(i)
	}
	a, b := value(i-1), value(i)
	f := (at - times[i-1]) / max(times[i]-times[i-1], 1e-9)
	out := make([]float64, each)
	sign := 1.0
	if each == 4 && a[0]*b[0]+a[1]*b[1]+a[2]*b[2]+a[3]*b[3] < 0 {
		sign = -1
	}
	long := 0.0
	for k := range out {
		out[k] = a[k]*(1-f) + sign*b[k]*f
		long += out[k] * out[k]
	}
	if long = math.Sqrt(long); each == 4 && long > 0 {
		for k := range out {
			out[k] /= long
		}
	}
	return out
}

// moved is each corner's place with the joints as they are.
func (r *rigged) moved(joints [][16]float64) []vec3 {
	out := make([]vec3, len(r.points))
	for i, p := range r.points {
		var q vec3
		at := vec3{float64(p[0]), float64(p[1]), float64(p[2])}
		for k, w := range r.weights[i] {
			if w > 0 {
				v := mat4Point(joints[r.follows[i][k]], at)
				for a := range 3 {
					q[a] += float64(w) * v[a]
				}
			}
		}
		out[i] = q
	}
	return out
}
