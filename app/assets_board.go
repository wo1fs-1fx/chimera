package main

// A board through a model. A 3D tool that can't hold on to thin twigs makes a flat sheet of them: Hunyuan3D gave a bare tree
// back as a stump with one huge board standing through it, twice (Dec 27 2026), and an oak as nothing but two boards
// crossed. In a scene such trees are the first thing one sees. So a shape is looked over when it comes in, and another
// computer's tool gets the picture instead.
//
// It's told by what no real thing has. The board stands in the very middle of the space the tool works in, thinner than a
// finger, flat to the last digit, and edge on to whoever looks at the picture, so that nothing in the picture can have asked
// for it; and it sticks out far beyond the rest. Of the models that 3D tools had made on the user's Studio, 745 of them,
// that's so for the two trees and the oak, and for no other. A large flat front alone says nothing: crates, gravestones,
// shrines and a bookshelf have one.

import (
	"errors"
	"math"
)

const (
	boardLeast = 0.25  // of the model's face as seen from the side
	boardThin  = 12    // from its front to its back, in thousandths of the model's longest side
	boardOff   = 15    // and from the middle
	boardRest  = 0.6   // how large the rest of the model is on that side, at most
	boardFlat  = 0.999 // how squarely its faces look to the side
	boardFine  = 2000  // triangles of a 3D tool's shape, at least: Chimera's own plants are two crossed cards of eight
)

// errBoard is why a shape with one isn't taken.
var errBoard = errors.New("the 3D tool put a flat board through it, as it does with thin twigs (one with thicker branches comes out well, and so does a plant)")

// boardSaid is what stands under such a model in the chat it was asked for in.
const boardSaid = "There's a flat board through it that isn't in the picture: this 3D tool does that with thin twigs. A picture with thicker branches comes out well."

// boarded says whether a flat board stands through a model as a 3D tool gave it.
func boarded(glb []byte) bool {
	defer unharmed("a model couldn't be looked over for a board")
	m, ok := readDrawn(glb)
	if !ok || len(m.order) < 3*boardFine {
		return false
	}
	lo, hi := vec3{math.Inf(1), math.Inf(1), math.Inf(1)}, vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, q := range m.order {
		for a, v := range m.points[q] {
			lo[a], hi[a] = min(lo[a], v), max(hi[a], v)
		}
	}
	long := max(hi[0]-lo[0], hi[1]-lo[1], hi[2]-lo[2])
	if !(long > 0) || math.IsInf(long, 0) {
		return false
	}
	across := func(x float64) int { return int(math.Round(x / long * 1000)) }
	// The faces that look straight to the right and to the left, by how far across they are.
	var right, left = map[int]float64{}, map[int]float64{}
	each := func(do func(p, q, r vec3)) {
		for i := 0; i+2 < len(m.order); i += 3 {
			do(m.points[m.order[i]], m.points[m.order[i+1]], m.points[m.order[i+2]])
		}
	}
	each(func(p, q, r vec3) {
		c := cross3(sub3(q, p), sub3(r, p))
		if l := math.Sqrt(dot3(c, c)); l > 0 && c[0] >= boardFlat*l {
			right[across((p[0]+q[0]+r[0])/3)] += l / 2
		} else if l > 0 && c[0] <= -boardFlat*l {
			left[across((p[0]+q[0]+r[0])/3)] += l / 2
		}
	})
	round := func(of map[int]float64, at int) float64 { return of[at-1] + of[at] + of[at+1] }
	face, middle := (hi[1]-lo[1])*(hi[2]-lo[2]), across((lo[0]+hi[0])/2)
	most, from, to := 0.0, 0, 0
	for d := range right {
		if min(abs(d), abs(d-middle)) > boardOff {
			continue
		}
		for back := d - boardThin; back <= d+boardThin; back++ {
			if s := min(round(right, d), round(left, back)); s > most {
				most, from, to = s, min(d, back)-2, max(d, back)+2
			}
		}
	}
	if most < boardLeast*face {
		return false
	}
	// How large the model is without it.
	y0, y1, z0, z1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	each(func(p, q, r vec3) {
		if a, b := across(min(p[0], q[0], r[0])), across(max(p[0], q[0], r[0])); a >= from && b <= to {
			return
		}
		y0, y1, z0, z1 = min(y0, p[1], q[1], r[1]), max(y1, p[1], q[1], r[1]), min(z0, p[2], q[2], r[2]), max(z1, p[2], q[2], r[2])
	})
	return y1 > y0 && (y1-y0)*(z1-z0) <= boardRest*face
}
