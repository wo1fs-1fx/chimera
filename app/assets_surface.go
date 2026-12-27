package main

// What repeats: a game's ground, its floors and walls, and whatever else its own shapes are covered with. The user's, on
// Dec 26 2026: "if theres a way to have the models send off requests when its for a material for a 3d object that needs to
// repeat should we have that PBR image one always get called?" So a Head that makes materials (surfaceHead) is asked first:
// what it draws repeats by itself, and has its relief and its gloss. Where there's none, or no room for it now, a picture
// tool draws the surface as before, and what it lacks is done here: its edges are made to meet, and a relief is worked out
// from its light and dark. Either way a game gets the same three files, and one function that makes a material of them.
//
// Making the edges meet: bricks, tiles, planks and wallpaper repeat by themselves, only not at the picture's edges. So the
// picture's left strip is laid over its right part wherever the two look most alike, which finds the pattern's own step, and
// both are joined along the line where they differ least; then the same from top to bottom. Of ten surfaces FX4 had drawn
// ("a seamless repeating texture", every one of them) none met itself, and nine did after this, in a quarter of a second.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"path"
	"slices"
	"strings"
	"time"
)

const (
	kindWall = "wall"

	surfaceSide = 1024 // pixels, the longest side it's worked on at
	surfaceMost = 2048 // of one that had to be laid out more than once to be square
	reliefEnd   = "-normal.png"
	roughEnd    = "-rough.jpg"

	// surfaceRoom is what the tool for materials takes of the memory at most (Z-Image, then Comfy Tatami; Dec 26 2026).
	surfaceRoom int64 = 30 << 30
	// surfacersAhead is how many surfaces may wait for each computer with such a tool before the picture tools help.
	surfacersAhead = 3
)

// isSurface says whether a kind is a surface that repeats.
func isSurface(kind string) bool { return kind == kindGround || kind == kindWall }

// surfaceHead says whether a Head makes a repeating surface with its material maps from words.
func surfaceHead(p PluginInfo) bool {
	return p.Have && (slices.Contains(p.TaskKinds, "texture-generation") || slices.Contains(p.Caps, "texture-generation")) &&
		slices.Contains(p.Produces, "image/png") && (p.OptionalInput || len(p.Accepts) == 0)
}

// assetFile is a file that goes with an asset's own one: its name is that one's without the ending, and End.
type assetFile struct {
	End  string
	Data []byte
}

// fileBeside is where a file of rel's lies, given its end.
func fileBeside(rel, end string) string { return strings.TrimSuffix(rel, path.Ext(rel)) + end }

// ---------- what the tools give ----------

// surfaceMade is a surface from the files of a tool for materials: its colours, its relief, and its shade and roughness.
func surfaceMade(files []StepFile) (colour []byte, also []assetFile, err error) {
	find := func(words ...string) image.Image {
		for _, f := range files {
			if n := strings.ToLower(f.Name); isPNG(f) && slices.ContainsFunc(words, func(w string) bool { return strings.Contains(n, w) }) {
				if img, _, err := image.Decode(bytes.NewReader(f.Data)); err == nil {
					return img
				}
			}
		}
		return nil
	}
	base, relief := find("basecolor", "base_color", "base-color", "albedo", "diffuse"), find("normal")
	if base == nil || relief == nil {
		return nil, nil, errors.New("the texture tool gave no material")
	}
	if _, part := withoutMargin(base); part < 1 {
		return nil, nil, nil // one sheet of it with nothing round it: the drawing itself is taken, and that cut off (surfaceDrawn)
	}
	rough, shade := find("rough"), find("-ao.", "_ao.", "occlusion")
	b := base.Bounds()
	side := min(max(b.Dx(), b.Dy()), surfaceSide)
	return surfaceFiles(shrink(base, side), shrink(relief, side), func(x, y int) (float64, float64) {
		at := func(img image.Image, none float64) float64 {
			if img == nil {
				return none
			}
			r := img.Bounds()
			return float64(color.GrayModel.Convert(img.At(r.Min.X+x*r.Dx()/side, r.Min.Y+y*r.Dy()/side)).(color.Gray).Y) / 255
		}
		return at(shade, 1), at(rough, 0.9)
	})
}

// surfaceDrawn is the same from an ordinary picture of a surface. every is how much of the picture one repeat of it is, as
// a share of its width.
func surfaceDrawn(pic []byte) (colour []byte, also []assetFile, every float64, err error) {
	img, _, err := image.Decode(bytes.NewReader(pic))
	if err != nil {
		return nil, nil, 0, fmt.Errorf("the surface can't be read: %w", err)
	}
	if b := img.Bounds(); b.Dx() < 64 || b.Dy() < 64 {
		return nil, nil, 0, errors.New("the surface's picture is too small")
	}
	img, part := withoutMargin(img)
	out, every := meetItself(shrink(img, surfaceSide))
	relief, rough := reliefOf(out)
	colour, also, err = surfaceFiles(out, relief, rough)
	return colour, also, every * part, err
}

// What an even margin round a surface is: marginShare of what's within marginWide of the picture's edge lies within
// marginTone of one tone, and hardly anything further in does. A thinner one, from marginThin on, counts when it's paper
// white or black: else it's the joint round a slab.
const (
	marginWide  = 0.04
	marginThin  = 0.01
	marginShare = 0.97
	marginTone  = 24
	marginWhite = 236 // each of its three colours, or 255 less that at most
)

// withoutMargin cuts an even margin off a surface's picture: asked for an unbroken surface of bronze, a picture tool drew
// one square sheet of it on white (Dec 27 2026), and gold with a thin white rim, and what's covered with that has white
// stripes. None of the 900 surfaces made before had one. part is how much of the picture is left, by its side: 1 when
// there's nothing to cut.
func withoutMargin(img image.Image) (cut image.Image, part float64) {
	s := shrink(img, 200)
	if in, tone, ok := marginIn(s, marginWide); ok {
		return cutTo(img, s.Rect, in)
	} else if in, tone, ok = marginIn(s, marginThin); ok && (min(tone[0], tone[1], tone[2]) >= marginWhite || max(tone[0], tone[1], tone[2]) <= 255-marginWhite) {
		return cutTo(img, s.Rect, in)
	}
	return img, 1
}

// cutTo is the part of a picture that in is of a small one of it.
func cutTo(img image.Image, small, in image.Rectangle) (image.Image, float64) {
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return img, 1
	}
	b, w, h := img.Bounds(), small.Dx(), small.Dy()
	r := image.Rect(b.Min.X+in.Min.X*b.Dx()/w, b.Min.Y+in.Min.Y*b.Dy()/h, b.Min.X+in.Max.X*b.Dx()/w, b.Min.Y+in.Max.Y*b.Dy()/h)
	return sub.SubImage(r), math.Sqrt(float64(r.Dx()*r.Dy()) / float64(b.Dx()*b.Dy()))
}

// marginIn looks for a margin at least wide of a small picture's side all round it. in is what it's round, a little less of
// that than there is.
func marginIn(s *image.NRGBA, wide float64) (in image.Rectangle, tone [3]int, ok bool) {
	w, h := s.Rect.Dx(), s.Rect.Dy()
	ring := max(1, int(wide*float64(max(w, h))))
	var ch [3][]int
	for y := range h {
		for x := range w {
			if min(x, y, w-1-x, h-1-y) < ring {
				c := s.NRGBAAt(x, y)
				for i, v := range [3]uint8{c.R, c.G, c.B} {
					ch[i] = append(ch[i], int(v))
				}
			}
		}
	}
	for i := range ch {
		slices.Sort(ch[i])
		tone[i] = ch[i][len(ch[i])/2]
	}
	// how much of a part of the picture is of that tone
	share := func(r image.Rectangle, ringOnly bool) float64 {
		n, of := 0, 0
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if ringOnly && min(x, y, w-1-x, h-1-y) >= ring {
					continue
				}
				c := s.NRGBAAt(x, y)
				if of++; max(abs(int(c.R)-tone[0]), abs(int(c.G)-tone[1]), abs(int(c.B)-tone[2])) <= marginTone {
					n++
				}
			}
		}
		return float64(n) / float64(max(of, 1))
	}
	if share(s.Rect, true) < marginShare {
		return in, tone, false
	}
	in = s.Rect
	for in.Min.Y < in.Max.Y && share(image.Rect(0, in.Min.Y, w, in.Min.Y+1), false) > 0.5 {
		in.Min.Y++
	}
	for in.Min.Y < in.Max.Y && share(image.Rect(0, in.Max.Y-1, w, in.Max.Y), false) > 0.5 {
		in.Max.Y--
	}
	for in.Min.X < in.Max.X && share(image.Rect(in.Min.X, 0, in.Min.X+1, h), false) > 0.5 {
		in.Min.X++
	}
	for in.Min.X < in.Max.X && share(image.Rect(in.Max.X-1, 0, in.Max.X, h), false) > 0.5 {
		in.Max.X--
	}
	in = in.Inset(max(w, h) / 40) // the sheet's own edge goes with it
	// less is a thing on a ground, and more of that tone in it a pattern whose ground is of it
	return in, tone, in.Dx() >= w*2/5 && in.Dy() >= h*2/5 && share(in, false) <= 0.05
}

// surfaceFiles writes the three files; rough gives a place's shade (1: none) and its roughness.
func surfaceFiles(colours, relief image.Image, rough func(x, y int) (shade, rough float64)) ([]byte, []assetFile, error) {
	var c, r, s bytes.Buffer
	if err := jpeg.Encode(&c, colours, &jpeg.Options{Quality: 90}); err != nil {
		return nil, nil, err
	}
	if err := png.Encode(&r, relief); err != nil {
		return nil, nil, err
	}
	b := colours.Bounds()
	both := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := range b.Dy() {
		for x := range b.Dx() {
			o, g := rough(x, y)
			both.SetRGBA(x, y, color.RGBA{unit8(o), unit8(g), 0, 255})
		}
	}
	if err := jpeg.Encode(&s, both, &jpeg.Options{Quality: 88}); err != nil {
		return nil, nil, err
	}
	return c.Bytes(), []assetFile{{reliefEnd, r.Bytes()}, {roughEnd, s.Bytes()}}, nil
}

func unit8(v float64) uint8 { return uint8(min(max(v, 0), 1)*255 + 0.5) }

// ---------- making a picture's edges meet ----------

// layer is a picture's channels, or what they were turned into, n numbers for each of its points.
type layer struct {
	w, h, n int
	v       []float32
}

func newLayer(w, h, n int) *layer { return &layer{w, h, n, make([]float32, w*h*n)} }

func (l *layer) at(x, y int) []float32 { i := (y*l.w + x) * l.n; return l.v[i : i+l.n : i+l.n] }

// turned has rows and columns change places.
func (l *layer) turned() *layer {
	t := newLayer(l.h, l.w, l.n)
	for y := range l.h {
		for x := range l.w {
			copy(t.at(y, x), l.at(x, y))
		}
	}
	return t
}

// boxed is l made smaller: each point the middle of those it covers.
func (l *layer) boxed(w, h int) *layer {
	b := newLayer(w, h, l.n)
	for y := range h {
		y0, y1 := y*l.h/h, max(y*l.h/h+1, (y+1)*l.h/h)
		for x := range w {
			x0, x1 := x*l.w/w, max(x*l.w/w+1, (x+1)*l.w/w)
			to := b.at(x, y)
			for j := y0; j < y1; j++ {
				for i := x0; i < x1; i++ {
					for c, v := range l.at(i, j) {
						to[c] += v
					}
				}
			}
			for c := range to {
				to[c] /= float32((y1 - y0) * (x1 - x0))
			}
		}
	}
	return b
}

// spread is l at any place of a picture of w by h points, gently from each of its points to the next.
func (l *layer) spread(x, y float64, w, h, c int) float64 {
	fx := min(max((x+0.5)*float64(l.w)/float64(w)-0.5, 0), float64(l.w-1))
	fy := min(max((y+0.5)*float64(l.h)/float64(h)-0.5, 0), float64(l.h-1))
	x0, y0 := int(fx), int(fy)
	x1, y1 := min(x0+1, l.w-1), min(y0+1, l.h-1)
	kx, ky := smooth(0, 1, fx-float64(x0)), smooth(0, 1, fy-float64(y0))
	up := float64(l.at(x0, y0)[c])*(1-kx) + float64(l.at(x1, y0)[c])*kx
	low := float64(l.at(x0, y1)[c])*(1-kx) + float64(l.at(x1, y1)[c])*kx
	return up*(1-ky) + low*ky
}

// feel is what two strips are compared by: the light, without its slow changes, and its edges, so that a joint between
// two stones counts for more than a stain.
func (l *layer) feel() *layer {
	g := newLayer(l.w, l.h, 1)
	for i := range g.v {
		g.v[i] = l.v[3*i]*0.3 + l.v[3*i+1]*0.59 + l.v[3*i+2]*0.11
	}
	slow := g.boxed(min(8, l.w), min(8, l.h))
	var sum float64
	for y := range l.h {
		for x := range l.w {
			p := g.at(x, y)
			p[0] -= float32(slow.spread(float64(x), float64(y), l.w, l.h, 0))
			sum += float64(p[0]) * float64(p[0])
		}
	}
	k := float32(1 / (math.Sqrt(sum/float64(len(g.v))) + 1e-6))
	f := newLayer(l.w, l.h, 3)
	for y := range l.h {
		for x := range l.w {
			to := f.at(x, y)
			to[0] = g.at(x, y)[0] * k
			to[1] = (g.at(min(x+1, l.w-1), y)[0] - g.at(max(x-1, 0), y)[0]) * 1.1 * k
			to[2] = (g.at(x, min(y+1, l.h-1))[0] - g.at(x, max(y-1, 0))[0]) * 1.1 * k
		}
	}
	return f
}

// step finds where the picture's left strip lies best over its right part: how far to the right, how much lower, and how
// wide the strip is. round says that top and bottom meet already; like, a length its step should be near (0: any).
func (l *layer) step(round bool, like int) (far, low, wide int) {
	const n = 4
	s := l.boxed(max(l.w/n, 16), max(l.h/n, 16)).feel()
	wide = max(6, s.w/10)
	slip := max(1, s.h*6/100)
	best := math.Inf(1)
	for p := s.w * 55 / 100; p <= s.w-wide; p++ {
		for dy := -slip; dy <= slip; dy++ {
			from, to := slip, s.h-slip
			if round {
				from, to = 0, s.h
			}
			var d float64
			for y := from; y < to; y++ {
				var row float32
				other := s.v[((y+dy+s.h)%s.h*s.w+p)*3:]
				for i, v := range s.v[y*s.w*3 : (y*s.w+wide)*3] {
					e := v - other[i]
					row += e * e
				}
				d += float64(row)
			}
			d /= float64((to - from) * wide * 3)
			more := 1 + 0.1*(1-float64(p)/float64(s.w-wide)) + 0.6*math.Abs(float64(dy))/float64(s.h)
			if like > 0 {
				more += 0.8 * math.Abs(math.Log(float64(p*l.w)/float64(s.w*like)))
			}
			if d *= more; d < best {
				best, far, low = d, p, dy
			}
		}
	}
	return far * l.w / s.w, low * l.h / s.h, wide * l.w / s.w
}

// joined is the picture with its left and right edges meeting, narrower than it was.
func (l *layer) joined(round bool, like int) *layer {
	far, low, wide := l.step(round, like)
	a := l
	if low != 0 { // the pattern climbs a little across the picture: it's brought level
		a = newLayer(l.w, l.h, l.n)
		for y := range l.h {
			for x := range l.w {
				at := float64(y) + float64(low)*float64(x)/float64(far)
				if round {
					at = math.Mod(at+2*float64(l.h), float64(l.h))
				} else if at = math.Abs(at); at > float64(l.h-1) {
					at = 2*float64(l.h-1) - at
				}
				y0 := min(int(at), l.h-1)
				y1, k := y0+1, float32(at-float64(y0))
				if y1 >= l.h {
					if y1 = l.h - 1; round {
						y1 = 0
					}
				}
				p, q, to := l.at(x, y0), l.at(x, y1), a.at(x, y)
				for c := range to {
					to[c] = p[c]*(1-k) + q[c]*k
				}
			}
		}
	}
	f := a.feel()
	best := math.Inf(1)
	for p := max(wide, far-6); p <= min(a.w-wide, far+6); p++ { // to the point
		var d float64
		for y := range a.h {
			var row float32
			other := f.v[(y*a.w+p)*3:]
			for i, v := range f.v[y*a.w*3 : (y*a.w+wide)*3] {
				e := v - other[i]
				row += e * e
			}
			d += float64(row)
		}
		if d < best {
			best, far = d, p
		}
	}
	// where to go over from one strip to the other: down through the places where they differ least
	apart := newLayer(wide, a.h, 1)
	for y := range a.h {
		for x := range wide {
			p, q, u, v := f.at(x, y), f.at(far+x, y), a.at(x, y), a.at(far+x, y)
			var e float32
			for c := range 3 {
				e += (p[c]-q[c])*(p[c]-q[c]) + (u[c]-v[c])*(u[c]-v[c])/900
			}
			apart.at(x, y)[0] = e
		}
	}
	line := apart.cheapest(round)
	out := newLayer(far, a.h, a.n)
	for y := range a.h {
		copy(out.v[y*far*a.n:(y+1)*far*a.n], a.v[y*a.w*a.n:(y*a.w+far)*a.n])
		for x := range min(wide, far) {
			k := float32(1 / (1 + math.Exp(-float64(x-line[y])/1.5))) // right of the line, the left strip itself
			p, q, to := a.at(x, y), a.at(far+x, y), out.at(x, y)
			for c := range to {
				to[c] = q[c]*(1-k) + p[c]*k
			}
		}
	}
	return out
}

// cheapest is the way from the top to the bottom, a column for each row, that costs least; where top and bottom meet it
// ends about where it began.
func (l *layer) cheapest(round bool) []int {
	rows := l.h
	if round {
		rows *= 3
	}
	sum := make([]float32, rows*l.w)
	least := func(y, x int) int { // the best of the three places above
		b := x
		for _, i := range [2]int{x - 1, x + 1} {
			if i >= 0 && i < l.w && sum[(y-1)*l.w+i] < sum[(y-1)*l.w+b] {
				b = i
			}
		}
		return b
	}
	for y := range rows {
		for x := range l.w {
			sum[y*l.w+x] = l.at(x, y%l.h)[0]
			if y > 0 {
				sum[y*l.w+x] += sum[(y-1)*l.w+least(y, x)]
			}
		}
	}
	x := 0
	for i := range l.w {
		if sum[(rows-1)*l.w+i] < sum[(rows-1)*l.w+x] {
			x = i
		}
	}
	way := make([]int, rows)
	for y := rows - 1; y >= 0; y-- {
		if way[y] = x; y > 0 {
			x = least(y, x)
		}
	}
	if round {
		return way[l.h : 2*l.h]
	}
	return way
}

// laidOut is how often a piece of w by h points is laid side by side, across and down, for a picture of about side points
// each way that's square: one that's much longer one way than the other would come out stretched.
func laidOut(w, h, side int) (nx, ny int) {
	least := math.Inf(1)
	for i := 1; i <= 3; i++ {
		for j := 1; j <= 3; j++ {
			a, b := float64(i*w), float64(j*h)
			if cost := 3*math.Abs(math.Log(a/b)) + 0.5*math.Abs(math.Log(math.Sqrt(a*b)/float64(side))) + 0.05*float64(i*j-1); cost < least-1e-9 {
				nx, ny, least = i, j, cost
			}
		}
	}
	return nx, ny
}

// meetItself is a picture of a surface whose edges meet, square, and how much of the picture its side is.
func meetItself(img *image.NRGBA) (*image.NRGBA, float64) {
	b := img.Bounds()
	l := newLayer(b.Dx(), b.Dy(), 3)
	for y := range l.h {
		for x := range l.w {
			c, to := img.NRGBAAt(b.Min.X+x, b.Min.Y+y), l.at(x, y)
			to[0], to[1], to[2] = float32(c.R), float32(c.G), float32(c.B)
		}
	}
	// a side that's lighter than the other would show as squares from afar
	slow, mean := l.boxed(3, 3), l.boxed(1, 1)
	for y := range l.h {
		for x := range l.w {
			to := l.at(x, y)
			for c := range to {
				to[c] -= float32(0.85 * (slow.spread(float64(x), float64(y), l.w, l.h, c) - float64(mean.v[c])))
			}
		}
	}
	a := l.joined(false, 0)
	a = a.turned().joined(true, a.w*l.h/l.w).turned()
	nx, ny := laidOut(a.w, a.h, max(l.w, l.h))
	w, h := float64(nx*a.w), float64(ny*a.h)
	s := min(int(max(w, h)+0.5), surfaceMost)
	out := image.NewNRGBA(image.Rect(0, 0, s, s))
	for y := range s {
		fy := (float64(y)+0.5)*h/float64(s) - 0.5 + float64(a.h)
		y0 := int(fy)
		ky := fy - float64(y0)
		for x := range s {
			fx := (float64(x)+0.5)*w/float64(s) - 0.5 + float64(a.w)
			x0 := int(fx)
			kx := fx - float64(x0)
			p, q := a.at(x0%a.w, y0%a.h), a.at((x0+1)%a.w, y0%a.h)
			u, v := a.at(x0%a.w, (y0+1)%a.h), a.at((x0+1)%a.w, (y0+1)%a.h)
			var c [3]uint8
			for i := range c {
				c[i] = unit8(((float64(p[i])*(1-kx)+float64(q[i])*kx)*(1-ky) + (float64(u[i])*(1-kx)+float64(v[i])*kx)*ky) / 255)
			}
			out.SetNRGBA(x, y, color.NRGBA{c[0], c[1], c[2], 255})
		}
	}
	return out, math.Sqrt(w * h / float64(l.w*l.h))
}

// reliefOf works a relief out of a surface's light and dark, for one that was only drawn: what's lighter stands out, and
// what lies deeper than what's round it has some shade.
func reliefOf(img *image.NRGBA) (*image.NRGBA, func(x, y int) (shade, rough float64)) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	g := newLayer(w, h, 1)
	for y := range h {
		for x := range w {
			c := img.NRGBAAt(x, y)
			g.at(x, y)[0] = (float32(c.R)*0.3 + float32(c.G)*0.59 + float32(c.B)*0.11) / 255
		}
	}
	high := g.blurred(1)          // without the grain of the picture
	round := high.blurred(w / 40) // what's round a place
	var sum float64
	for i, v := range high.v {
		sum += float64((v - round.v[i]) * (v - round.v[i]))
	}
	k := 1 / (math.Sqrt(sum/float64(len(high.v))) + 1e-4)
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	steep := 0.1 * k * float64(w) / 1024
	for y := range h {
		for x := range w {
			dx := float64(high.at((x+1)%w, y)[0]-high.at((x+w-1)%w, y)[0]) * steep
			dy := float64(high.at(x, (y+1)%h)[0]-high.at(x, (y+h-1)%h)[0]) * steep
			n := 1 / math.Sqrt(dx*dx+dy*dy+1)
			out.SetNRGBA(x, y, color.NRGBA{unit8(0.5 - dx*n/2), unit8(0.5 + dy*n/2), unit8(0.5 + n/2), 255}) // green is up, as three.js and Blender have it
		}
	}
	return out, func(x, y int) (float64, float64) {
		over := float64(high.at(x, y)[0]-round.at(x, y)[0]) * k // how far it stands out, 1 being usual
		return 1 - 0.28*min(max(-over, 0), 2.5), 0.88 - 0.07*min(max(over, -1.5), 2.5)
	}
}

// blurred is l without what's smaller than r points; its edges meet.
func (l *layer) blurred(r int) *layer {
	if r < 1 {
		return l
	}
	once := func(a *layer) *layer { // along the rows, with rows and columns changing places
		t := newLayer(a.h, a.w, 1)
		for y := range a.h {
			row := a.v[y*a.w : (y+1)*a.w]
			var sum float64
			for i := -r; i <= r; i++ {
				sum += float64(row[((i%a.w)+a.w)%a.w])
			}
			for x := range a.w {
				t.v[x*t.w+y] = float32(sum / float64(2*r+1))
				sum += float64(row[(x+r+1)%a.w]) - float64(row[((x-r)%a.w+a.w)%a.w])
			}
		}
		return t
	}
	return once(once(once(once(l))))
}

// ---------- who makes them ----------

// leftToSurfacers says whether a surface is left to the computers whose tool makes materials: always, unless many are
// waiting for them, or none of them can now.
func (r *assetRun) leftToSurfacers(s *assetStep) bool {
	if s.plain {
		return false
	}
	able, waiting := 0, 0
	for _, m := range r.makers {
		if m.Surface != "" && !s.avoid[m.Device] && r.roomForSurface(m) {
			able++
		}
	}
	for _, x := range r.ready {
		if x.kind == "surface" && x != s {
			waiting++
		}
	}
	return able > 0 && waiting < able*surfacersAhead
}

// roomForSurface says whether m's tool for materials has the memory it needs: here, beside an engine that's writing.
func (r *assetRun) roomForSurface(m assetMaker) bool {
	if m.Device != "" || r.spare == nil || !r.spare() || r.roomy == nil {
		return true
	}
	if now := time.Now(); now.Sub(r.roomyAt) > 3*time.Second { // it's asked over and over
		r.isRoomy, r.roomyAt = r.roomy(), now
	}
	return r.isRoomy
}

// surfaceWords are what a tool for materials is asked for.
func surfaceWords(a assetAsk) string {
	return strings.TrimRight(dressChildren(a.Look), ". ")
}

// ---------- what a game is told ----------

// every is how many metres one picture of a surface covers.
func (m assetMade) every() float64 {
	if m.Facts.Every > 0 {
		return math.Round(m.Size*m.Facts.Every*10) / 10
	}
	return m.Size
}

// surfaceLine is what a surface's files hold: every, how many metres one picture of it covers.
func surfaceLine(rel string, a assetAsk, every float64) string {
	return fmt.Sprintf("%s (%s %q: %s): a surface that repeats without a seam, one picture of it %s m wide and high, with its relief and roughness beside it. In 3D: surface('%s', across, up, %s).",
		rel, a.Kind, a.Name, a.Look, fmtMetres(every), fileBeside(rel, ""), fmtMetres(every))
}

func fmtMetres(v float64) string { return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") }

// surfaceCode is the function that makes a material of a surface's three files. Asked to set up three maps by themselves,
// models forget to have one of them repeat, or give the relief a colour space.
const surfaceCode = `For a floor, a wall or any other shape of your own that a surface covers, take this function as it is:
` + "```js" + `
function surface(file, across, up, every) { // metres: how wide and high your shape is, and one picture of the surface
  const map = (end) => { const t = new THREE.TextureLoader().load(file + end); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.repeat.set(across / every, up / every); t.anisotropy = 8; return t; };
  const colour = map('.jpg'), rough = map('` + roughEnd + `'); colour.colorSpace = THREE.SRGBColorSpace;
  return new THREE.MeshStandardMaterial({ map: colour, normalMap: map('` + reliefEnd + `'), roughnessMap: rough, aoMap: rough });
}
` + "```" + `
as in ` + "`new THREE.Mesh(new THREE.PlaneGeometry(40, 40), surface('assets/floor', 40, 40, 4))`" + `. On a page or in a 2D game the .jpg alone repeats without a seam.`

// surfacesSaid is that function, once, where any of the kinds is a surface.
func surfacesSaid(kinds map[string]bool) string {
	if kinds[kindGround] || kinds[kindWall] {
		return "\n" + surfaceCode
	}
	return ""
}

// roomForMaterials says whether this computer has the memory for a tool that makes materials beside an engine that writes.
func (a *App) roomForMaterials() bool {
	free, known := freeBesideEngineNow()
	return !known || free >= surfaceRoom
}
