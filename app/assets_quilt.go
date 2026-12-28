package main

// Whether a 3D tool's paint fits the thing it's on. A tool paints a model flat, as pieces of its skin laid out on one
// picture. Where two pieces meet on the thing, the paint has to go on from one to the other, whatever is painted there. In
// a patchwork it doesn't: on Dec 27 2026 a stone gate came back in green crates, window panes and leopard skin. So the
// colours on the two sides of every seam are held against each other, and that's held against any two places of the same
// paint: in a patchwork two sides of a seam are as unlike as any two places are. That takes a few hundredths of a second
// and no model.
//
// That gate turned out to have its texture upside down, and so had a bench in blotches: these seams now tell that, too
// (assets_upright.go), and it's put right first. What's still a patchwork then can only be covered (assets_covered.go).

import (
	"math"
	"math/rand"
)

// paintSeams is how unlike the two sides of a model's seams are, and how unlike any two places of its paint, 0 to 255; and
// how many seams that's from. ok is false where there's nothing to tell by: no picture on it, or one that can't be read.
func (m *drawnModel) paintSeams() (seam, any float64, seams int, ok bool) {
	painted := false
	for _, s := range m.stuff {
		painted = painted || s.img != nil
	}
	if !painted {
		return 0, 0, 0, false
	}
	type side struct {
		tri    int32
		corner int8
	}
	id := make([]uint32, len(m.points)) // corners at the same place are one
	at := make(map[[3]float32]uint32, len(m.points)/2)
	for i, p := range m.points {
		k := [3]float32{float32(p[0]), float32(p[1]), float32(p[2])}
		n, known := at[k]
		if !known {
			n = uint32(len(at))
			at[k] = n
		}
		id[i] = n
	}
	where := func(t int32) (u, v float64) {
		for k := range 3 {
			p := m.places[m.order[3*int(t)+k]]
			u, v = u+float64(p[0])/3, v+float64(p[1])/3
		}
		return u, v
	}
	colour := func(s side) [3]float64 { // just inside of the seam
		b := [3]float64{0.1, 0.1, 0.1}
		b[s.corner], b[(s.corner+1)%3] = 0.45, 0.45
		return m.colourAt(int(s.tri), b[1], b[2])
	}
	apart := func(a, b [3]float64) float64 {
		return (math.Abs(a[0]-b[0]) + math.Abs(a[1]-b[1]) + math.Abs(a[2]-b[2])) / 3
	}
	open := make(map[uint64]side, len(m.order)/2)
	var seen [][3]float64
	var weight []float64
	var sum, all float64
	for i := 0; i+2 < len(m.order); i += 3 {
		for k := range 3 {
			p, q := id[m.order[i+k]], id[m.order[i+(k+1)%3]]
			long := sub3(m.points[m.order[i+k]], m.points[m.order[i+(k+1)%3]])
			if p > q {
				p, q = q, p
			}
			me := side{int32(i / 3), int8(k)}
			key := uint64(p)<<32 | uint64(q)
			other, has := open[key]
			if !has {
				open[key] = me
				continue
			}
			delete(open, key)
			if m.stuff[m.paint[me.tri]].img == nil || m.stuff[m.paint[other.tri]].img == nil {
				continue
			}
			u, v := where(me.tri)
			x, y := where(other.tri)
			if m.paint[me.tri] == m.paint[other.tri] && math.Abs(u-x) < 0.02 && math.Abs(v-y) < 0.02 {
				continue // they lie side by side on the picture too
			}
			a, b := colour(me), colour(other)
			w := math.Sqrt(dot3(long, long))
			sum, all = sum+w*apart(a, b), all+w
			seen, weight = append(seen, a, b), append(weight, w, w)
			seams++
		}
	}
	if seams < quiltSeams || all <= 0 {
		return 0, 0, seams, false
	}
	rng := rand.New(rand.NewSource(1))
	total := 0.0
	for range 4 {
		for i := range seen {
			j := rng.Intn(len(seen))
			any += weight[i] * weight[j] * apart(seen[i], seen[j])
			total += weight[i] * weight[j]
		}
	}
	return sum / all, any / total, seams, true
}

const (
	quiltSeams = 200 // seams it takes to tell
	// Two sides of a seam are at least this much as unlike as any two places, and that's a difference one sees. Of the 567
	// painted models on the user's Studio on Dec 27 2026 three things were: the gate and a mossy bench, whose textures lay
	// upside down, and an oak that had come as two blue boards, at 0.97 to 1.00 of any two places. The most uneven one that's
	// sound, a ship, had 0.76.
	quiltBy    = 0.87
	quiltLeast = 25
)

// quiltSaid is what stands under a model that came with such a paint, in the chat it was asked for in.
const quiltSaid = "Its paint came out as a patchwork. Say what it's made of, like “make it sandstone”, and it gets a real surface."

// realSaid is what stands under a model that a 3D tool made from words which name what all of it is: the tool has painted
// that, and the material itself is a sentence away. It's "" when the words don't say so for certain.
func realSaid(asked string) string {
	s, sure, ok := coverFor(assetAsk{Kind: kindObject, Look: asked})
	if !ok || !sure || s.words == "" {
		return ""
	}
	return "Its surface is the 3D tool's paint. Say “make it " + s.words + "” and it gets the real material."
}

// quilted says whether a model's paint is a patchwork.
func quilted(glb []byte) bool {
	defer unharmed("a model's paint couldn't be looked over")
	m, ok := readDrawn(glb)
	if !ok {
		return false
	}
	seam, any, _, ok := m.paintSeams()
	return ok && seam >= quiltBy*any && seam >= quiltLeast
}
