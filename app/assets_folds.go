package main

// How dark a thing is in its folds. A picture that a 3D tool paints has the shadows of the drawing in it; a material laid
// over the same shape (assets_coat.go) has none, and a face or a cloak in it looks like soap. So from each corner a few dozen
// rays go out into the open: how many of them get away is how light it is there. That's what Blender calls ambient
// occlusion; here it takes a few tenths of a second on the processor, for a model of 40,000 triangles.

import (
	"math"
	"runtime"
	"slices"
	"sync"
)

const (
	foldRays = 64   // from each corner
	foldNear = 0.18 // and as many more for the fine folds, a carved line or an eyelid: they go only this far as those do
	foldLeaf = 4    // triangles that are looked at one by one
)

// foldTree is a model's triangles in boxes within boxes, so that a ray meets only those that lie on its way.
type foldTree struct {
	nodes []foldNode
	tris  []foldTri
}

type foldNode struct {
	lo, hi [3]float32
	at     int32 // its first triangle, or the first of its two boxes
	n      int32 // how many triangles (0: it's two boxes)
}

type foldTri struct{ p, e1, e2 [3]float32 }

func newFoldTree(m *coatMesh) *foldTree {
	type item struct {
		mid    [3]float32
		lo, hi [3]float32
		tri    int32
	}
	items := make([]item, 0, m.tris)
	for t := range m.tris {
		if m.area[t] == 0 {
			continue
		}
		it := item{tri: int32(t)}
		for a := range 3 {
			x, y, z := m.at[m.order[3*t]][a]-m.lo[a], m.at[m.order[3*t+1]][a]-m.lo[a], m.at[m.order[3*t+2]][a]-m.lo[a]
			it.lo[a], it.hi[a] = float32(min(x, y, z)), float32(max(x, y, z))
			it.mid[a] = (it.lo[a] + it.hi[a]) / 2
		}
		items = append(items, it)
	}
	tree := &foldTree{nodes: make([]foldNode, 1, max(2*len(items)/foldLeaf, 1)), tris: make([]foldTri, len(items))}
	var build func(node, from, to int)
	build = func(node, from, to int) {
		lo, hi := items[from].lo, items[from].hi
		mlo, mhi := items[from].mid, items[from].mid
		for _, it := range items[from:to] {
			for a := range 3 {
				lo[a], hi[a] = min(lo[a], it.lo[a]), max(hi[a], it.hi[a])
				mlo[a], mhi[a] = min(mlo[a], it.mid[a]), max(mhi[a], it.mid[a])
			}
		}
		axis := 0
		for a := 1; a < 3; a++ {
			if mhi[a]-mlo[a] > mhi[axis]-mlo[axis] {
				axis = a
			}
		}
		tree.nodes[node].lo, tree.nodes[node].hi = lo, hi
		if to-from <= foldLeaf || mhi[axis] == mlo[axis] {
			tree.nodes[node].at, tree.nodes[node].n = int32(from), int32(to-from)
			return
		}
		half := (mlo[axis] + mhi[axis]) / 2
		i, j := from, to-1
		for i <= j {
			if items[i].mid[axis] < half {
				i++
			} else {
				items[i], items[j] = items[j], items[i]
				j--
			}
		}
		if i == from || i == to || min(i-from, to-i) < (to-from)/16 { // all in one corner: by number, not by place
			slices.SortFunc(items[from:to], func(a, b item) int {
				switch {
				case a.mid[axis] < b.mid[axis]:
					return -1
				case a.mid[axis] > b.mid[axis]:
					return 1
				}
				return int(a.tri - b.tri)
			})
			i = (from + to) / 2
		}
		at := len(tree.nodes)
		tree.nodes = append(tree.nodes, foldNode{}, foldNode{})
		tree.nodes[node].at = int32(at)
		build(at, from, i)
		build(at+1, i, to)
	}
	if len(items) == 0 {
		return tree
	}
	build(0, 0, len(items))
	for i, it := range items {
		var p [3][3]float32
		for k := range 3 {
			for a := range 3 {
				p[k][a] = float32(m.at[m.order[3*int(it.tri)+k]][a] - m.lo[a])
			}
		}
		t := foldTri{p: p[0]}
		for a := range 3 {
			t.e1[a], t.e2[a] = p[1][a]-p[0][a], p[2][a]-p[0][a]
		}
		tree.tris[i] = t
	}
	return tree
}

// meets says whether a ray meets anything before far.
func (t *foldTree) meets(o, d [3]float32, far float32) bool {
	if len(t.tris) == 0 {
		return false
	}
	var inv [3]float32
	for a := range 3 {
		inv[a] = 1 / d[a] // of 0 it's endless, which is right
	}
	var stack [96]int32
	n := 1
	for n > 0 {
		n--
		node := &t.nodes[stack[n]]
		near, end := float32(0), far
		for a := range 3 {
			p, q := (node.lo[a]-o[a])*inv[a], (node.hi[a]-o[a])*inv[a]
			if p > q {
				p, q = q, p
			}
			if p > near {
				near = p
			}
			if q < end {
				end = q
			}
		}
		if near > end {
			continue
		}
		if node.n == 0 {
			if n+2 > len(stack) {
				continue
			}
			stack[n], stack[n+1] = node.at, node.at+1
			n += 2
			continue
		}
		for i := node.at; i < node.at+node.n; i++ {
			s := &t.tris[i]
			px, py, pz := d[1]*s.e2[2]-d[2]*s.e2[1], d[2]*s.e2[0]-d[0]*s.e2[2], d[0]*s.e2[1]-d[1]*s.e2[0]
			det := s.e1[0]*px + s.e1[1]*py + s.e1[2]*pz
			if det > -1e-20 && det < 1e-20 {
				continue
			}
			k := 1 / det
			x, y, z := o[0]-s.p[0], o[1]-s.p[1], o[2]-s.p[2]
			u := (x*px + y*py + z*pz) * k
			if u < 0 || u > 1 {
				continue
			}
			qx, qy, qz := y*s.e1[2]-z*s.e1[1], z*s.e1[0]-x*s.e1[2], x*s.e1[1]-y*s.e1[0]
			v := (d[0]*qx + d[1]*qy + d[2]*qz) * k
			if v < 0 || u+v > 1 {
				continue
			}
			if at := (s.e2[0]*qx + s.e2[1]*qy + s.e2[2]*qz) * k; at > 0 && at < far {
				return true
			}
		}
	}
	return false
}

// foldWays are where the rays of a corner go that looks up: more of them the straighter up. And how far each goes, as a
// share of the longest: what's near keeps more light away than what's far.
var foldWays = sync.OnceValue(func() (out [foldRays]struct {
	way [3]float64
	far float32
}) {
	for i := range out {
		a := (float64(i) + 0.5) / foldRays
		b, k := 0.0, 0.5 // i's bits the other way round: as evenly spread as it goes
		for n := i; n > 0; n >>= 1 {
			b += float64(n&1) * k
			k /= 2
		}
		r, w := math.Sqrt(a), 2*math.Pi*b
		out[i].way = [3]float64{r * math.Cos(w), r * math.Sin(w), math.Sqrt(1 - a)}
		out[i].far = float32(math.Sqrt((float64((i*29)%foldRays) + 0.5) / foldRays))
	}
	return out
})

// folds is how light each place of a model is, 0 to 255: 255 where nothing stands before it as far as reach, and as little
// as dark (0 to 1) deep in a fold.
func (m *coatMesh) folds(reach, dark float64) []uint8 {
	open := make([]float64, len(m.places))
	looks := make([]vec3, len(m.places)) // where each place looks to
	long := make([]float64, len(m.places))
	for t := range m.tris {
		for k := range 3 {
			p, q := m.one[m.order[3*t+k]], m.one[m.order[3*t+(k+1)%3]]
			for a := range 3 {
				looks[p][a] += m.normal[t][a] * m.area[t]
			}
			l := math.Sqrt(dot3(sub3(m.places[p], m.places[q]), sub3(m.places[p], m.places[q])))
			long[p], long[q] = max(long[p], l), max(long[q], l)
		}
	}
	tree := newFoldTree(m)
	ways := foldWays()
	lift := reach * 0.01
	var wait sync.WaitGroup
	next, each := make(chan int), 512
	for range max(1, runtime.GOMAXPROCS(0)) {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for from := range next {
				for i := from; i < min(from+each, len(open)); i++ {
					n := looks[i]
					l := math.Sqrt(dot3(n, n))
					if l == 0 {
						open[i] = 1
						continue
					}
					for a := range n {
						n[a] /= l
					}
					// two ways square to it, turned another way at each corner, so that what the rays miss isn't the same all over
					side := vec3{1, 0, 0}
					if math.Abs(n[0]) > 0.7 {
						side = vec3{0, 1, 0}
					}
					u := cross3(side, n)
					l = math.Sqrt(dot3(u, u))
					u = vec3{u[0] / l, u[1] / l, u[2] / l}
					v := cross3(n, u)
					sin, cos := math.Sincos(float64(uint32(i)*2654435761>>8) / (1 << 24) * 2 * math.Pi)
					var o [3]float32
					for a := range 3 {
						o[a] = float32(m.places[i][a] - m.lo[a] + n[a]*lift)
					}
					free, near := 0, 0
					for _, w := range ways {
						x, y := w.way[0]*cos-w.way[1]*sin, w.way[0]*sin+w.way[1]*cos
						var d [3]float32
						for a := range 3 {
							d[a] = float32(u[a]*x + v[a]*y + n[a]*w.way[2])
						}
						if !tree.meets(o, d, w.far*foldNear*float32(reach)) {
							if near++; !tree.meets(o, d, w.far*float32(reach)) {
								free++
							}
						}
					}
					far, fine := float64(free)/foldRays, float64(near)/foldRays
					if long[i] > reach { // its faces are too large to show where a shadow ends
						far = 1 - (1-far)*reach/long[i]
					}
					if long[i] > foldNear*reach {
						fine = 1 - (1-fine)*foldNear*reach/long[i]
					}
					open[i] = far * (0.45 + 0.55*fine*fine)
				}
			}
		}()
	}
	for i := 0; i < len(open); i += each {
		next <- i
	}
	close(next)
	wait.Wait()
	sum, many := make([]float64, len(open)), make([]float64, len(open)) // each a little as those round it
	for t := range m.tris {
		for k := range 3 {
			p, q := m.one[m.order[3*t+k]], m.one[m.order[3*t+(k+1)%3]]
			sum[p] += open[q]
			sum[q] += open[p]
			many[p]++
			many[q]++
		}
	}
	out := make([]uint8, len(open))
	for i, v := range open {
		if many[i] > 0 {
			v = (v + sum[i]/many[i]) / 2
		}
		out[i] = unit8(dark + (1-dark)*math.Pow(min(max((v-0.12)/0.8, 0), 1), 1.1))
	}
	return out
}
