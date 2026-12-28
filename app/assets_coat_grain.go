package main

// Which way wood's grain runs on a thing. Whatever is carved comes out of one block, and its grain runs along the whole of
// it. What's put together of boards has it along each: up a table's legs and across its rail, though all of that is one skin
// to a 3D tool, and lies in one plane. So a flat side is drawn small, and at each of its places it's seen which way one gets
// further without leaving it.

import "math"

const (
	grainFlat  = 0.96 // how squarely a side's faces look its way on the whole, for it to be boards
	grainCells = 160  // across the whole thing, as a side is drawn
	grainBy    = 1.25 // one way counts as longer than the other from here on
	grainBoard = 0.7  // a side that fills this much of its box is a single board: a table's top, a round one too, or a door
)

// grainAlong says of each face whether the grain runs from left to right on its side; usual is what each side has where a
// place doesn't tell.
func (m *coatMesh) grainAlong(sides []uint8, usual [6]bool) []bool {
	along := make([]bool, m.tris)
	for t := range along {
		along[t] = usual[sides[t]]
	}
	cell := max(m.hi[0]-m.lo[0], m.hi[1]-m.lo[1], m.hi[2]-m.lo[2]) / grainCells
	seen := make([]bool, m.tris)
	var stack, patch []int32
	for t := range m.tris {
		if seen[t] {
			continue
		}
		side := sides[t]
		stack, patch = append(stack[:0], int32(t)), patch[:0]
		seen[t] = true
		area, square := 0.0, 0.0
		for len(stack) > 0 {
			q := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			patch = append(patch, q)
			area, square = area+m.area[q], square+m.area[q]*looksTo(m.normal[q], side)
			for _, o := range m.beside[q] {
				if o >= 0 && !seen[o] && sides[o] == side {
					seen[o] = true
					stack = append(stack, o)
				}
			}
		}
		if area <= 40*cell*cell || square < grainFlat*area {
			continue
		}
		m.alongBoards(patch, side, cell, along)
	}
	return along
}

// alongBoards finds the grain of one flat side.
func (m *coatMesh) alongBoards(patch []int32, side uint8, cell float64, along []bool) {
	a, b := 0, 1 // from left to right on that side, and up and down
	switch sideAxis[side].axis {
	case 0:
		a = 2
	case 1:
		b = 2
	}
	lo, hi := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	corner := func(t int32, k int) [2]float64 { p := m.at[m.order[3*int(t)+k]]; return [2]float64{p[a], p[b]} }
	for _, t := range patch {
		for k := range 3 {
			p := corner(t, k)
			for i := range 2 {
				lo[i], hi[i] = min(lo[i], p[i]), max(hi[i], p[i])
			}
		}
	}
	w, h := int((hi[0]-lo[0])/cell)+3, int((hi[1]-lo[1])/cell)+3
	c := newCover(w, h)
	place := func(p [2]float64) (x, y float64) { return (p[0]-lo[0])/cell + 1, (p[1]-lo[1])/cell + 1 }
	middle := make([]int, len(patch))
	for i, t := range patch {
		var three [3][3]float64
		var mx, my float64
		for k := range 3 {
			x, y := place(corner(t, k))
			three[k] = [3]float64{x, y, 0}
			mx, my = mx+x/3, my+y/3
		}
		c.triangle(1, three)
		middle[i] = min(int(my), h-1)*w + min(int(mx), w-1)
		c.which[middle[i]] = 1 // however small it is
	}
	full := 0
	for _, x := range c.which {
		if x >= 0 {
			full++
		}
	}
	if wide, high := hi[0]-lo[0], hi[1]-lo[1]; float64(full)*cell*cell >= grainBoard*wide*high {
		for _, t := range patch {
			if wide > grainBy*high {
				along[t] = true
			} else if high > grainBy*wide {
				along[t] = false
			}
		}
		return
	}
	// how far one gets from each place, to the left and right and up and down
	far := func(step, lines, line, next int) []int {
		out := make([]int, w*h)
		for l := range lines {
			for from := 0; from < line; {
				if c.which[l*next+from*step] < 0 {
					from++
					continue
				}
				to := from
				for to < line && c.which[l*next+to*step] >= 0 {
					to++
				}
				for i := from; i < to; i++ {
					out[l*next+i*step] = to - from
				}
				from = to
			}
		}
		return out
	}
	across, up := far(1, h, w, w), far(w, w, h, 1)
	vote := make(map[int32]float64, len(patch)) // more than 0: along
	for i, t := range patch {
		x, y := float64(across[middle[i]]), float64(up[middle[i]])
		switch {
		case x > grainBy*y:
			vote[t] = 1
		case y > grainBy*x:
			vote[t] = -1
		}
	}
	for range 3 { // a place goes with those round it
		next := make(map[int32]float64, len(patch))
		for _, t := range patch {
			v := vote[t] * m.area[t]
			for _, o := range m.beside[t] {
				if o >= 0 {
					v += vote[o] * m.area[o]
				}
			}
			switch {
			case v > 0:
				next[t] = 1
			case v < 0:
				next[t] = -1
			}
		}
		vote = next
	}
	for _, t := range patch {
		if vote[t] != 0 {
			along[t] = vote[t] > 0
		}
	}
}
