package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"
	"slices"
)

// assets_cut_key.go: a plant is drawn on a strong colour that it has nothing of, and taken off it by that colour. On
// white, as things are drawn otherwise, a twig thinner than a pixel is a light grey, and so is the paper that's seen
// between two of them: every tree in every game had a white frost on it, a bare one more frost than branches (seen in a
// game at night, Dec 25 2026).

const (
	keyLeast = 30   // how much of the key's colour the edge has, or it wasn't drawn on it
	keySolid = 0.33 // from here on a pixel is the plant's: a card shows it whole or not at all, and at half a tree loses its twigs
	keySure  = 0.6  // and from here on its colour is sure enough: one with less takes it from such a one right beside it
	keySpeck = 24   // pieces smaller than this many pixels that touch nothing are noise
	keyFaint = 0.15 // this much of it still holds a twig together
	keyFrame = 100  // a picture is taken this part of its size in from every side: along a strong colour there may be a frame of a few noisy pixels
)

// colourKey is a colour to draw on: blue, magenta, which has as much red as blue, or green.
type colourKey struct{ magenta, green bool }

// in is how much of the key's colour a colour has: more blue than red or green, more red and blue than green, or more green
// than either.
func (k *colourKey) in(r, g, b float64) float64 {
	if k.magenta {
		return min(r, b) - g
	}
	if k.green {
		return g - max(r, b)
	}
	return b - max(r, g)
}

// cutPlant takes a plant off its backdrop and crops it to what's left: by colour where it was drawn on one, else as any
// other thing.
func cutPlant(data []byte) (*image.NRGBA, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("the picture can't be read: %w", err)
	}
	b := src.Bounds()
	if b.Dx() >= 64 && b.Dy() >= 64 && b.Dx()*b.Dy() <= 64<<20 {
		in := max(b.Dx(), b.Dy()) / keyFrame
		img := image.NewNRGBA(image.Rect(0, 0, b.Dx()-2*in, b.Dy()-2*in))
		draw.Draw(img, img.Bounds(), src, b.Min.Add(image.Pt(in, in)), draw.Src)
		if key := keyDrawnOn(img); key != nil {
			return keyOut(img, key)
		}
	}
	img, _, err := cutOut(data, true)
	return img, err
}

// keyDrawnOn is the key whose colour a picture's edge has, or nil.
func keyDrawnOn(img *image.NRGBA) *colourKey {
	for _, k := range []*colourKey{{magenta: true}, {}} {
		if edgeKey(img, k) >= keyLeast {
			return k
		}
	}
	return nil
}

// edgeKey is how much of a key's colour the edge of a picture has, in the middle.
func edgeKey(img *image.NRGBA, k *colourKey) float64 {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	var has []float64
	for i := range w * h {
		if x, y := i%w, i/w; x == 0 || y == 0 || x == w-1 || y == h-1 {
			has = append(has, k.in(float64(img.Pix[4*i]), float64(img.Pix[4*i+1]), float64(img.Pix[4*i+2])))
		}
	}
	slices.Sort(has)
	return has[len(has)/2]
}

// keyOut makes img's backdrop see-through by how much of the key's colour each pixel has, against how much the
// backdrop would have there: half of it, half see-through. What the backdrop is behind the plant is worked out from what's
// seen of it, since a picture tool paints it lighter in the middle than at its corners.
func keyOut(img *image.NRGBA, key *colourKey) (*image.NRGBA, error) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	n, px := w*h, img.Pix
	at := func(i int) (r, g, b float64) { return float64(px[4*i]), float64(px[4*i+1]), float64(px[4*i+2]) }
	most := edgeKey(img, key)
	fit := fitBackdrop(w, h, at, func(i int) bool { return key.in(at(i)) > 0.75*most }) // by what has nearly as much of it as the edge
	solid := make([]float64, n)
	for i := range n {
		br, bg, bb := fit.at(i)
		solid[i] = min(1, max(0, 1-key.in(at(i))/max(8, key.in(br, bg, bb))))
	}
	dropSpecks(solid, w, h)
	box, unsure, left := image.Rectangle{Min: image.Point{w, h}}, make([]bool, n), 0
	for i, s := range solid {
		unsure[i] = s < keySure
		if s < keySolid {
			px[4*i+3] = 0
			continue
		}
		left++
		x, y := i%w, i/w
		box = image.Rect(min(box.Min.X, x), min(box.Min.Y, y), max(box.Max.X, x+1), max(box.Max.Y, y+1))
		// The plant's own colour is what's left without the backdrop's share. That takes out what it mirrors of it too.
		r, g, b := at(i)
		br, bg, bb := fit.at(i)
		px[4*i], px[4*i+1], px[4*i+2], px[4*i+3] = to8((r-(1-s)*br)/s), to8((g-(1-s)*bg)/s), to8((b-(1-s)*bb)/s), 255
	}
	if float64(left) < cutMinFg*float64(n) {
		return nil, errors.New("nothing was left after cutting out the backdrop")
	}
	bleed(img, unsure, 2)
	out := image.NewNRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
	draw.Draw(out, out.Bounds(), img, box.Min, draw.Src)
	return out, nil
}

func to8(v float64) uint8 { return uint8(math.Round(min(255, max(0, v)))) }

// backdrop is a picture's backdrop as worked out: each channel by its place, up to squares.
type backdrop struct {
	w, h int
	c    [3][6]float64
}

func (f *backdrop) terms(i int) [6]float64 {
	x, y := float64(i%f.w)/float64(f.w)-0.5, float64(i/f.w)/float64(f.h)-0.5
	return [6]float64{1, x, y, x * x, x * y, y * y}
}

func (f *backdrop) at(i int) (r, g, b float64) {
	var v [3]float64
	for j, t := range f.terms(i) {
		for c := range v {
			v[c] += t * f.c[c][j]
		}
	}
	return v[0], v[1], v[2]
}

// fitBackdrop works a backdrop out from the pixels that are some of it (least squares).
func fitBackdrop(w, h int, at func(int) (r, g, b float64), is func(int) bool) *backdrop {
	f := &backdrop{w: w, h: h}
	var m [6][9]float64 // the six terms against each other, then against the three channels
	for i := 0; i < w*h; i += max(1, w*h/250_000) {
		if !is(i) {
			continue
		}
		t := f.terms(i)
		r, g, b := at(i)
		for j := range t {
			for k := range t {
				m[j][k] += t[j] * t[k]
			}
			m[j][6], m[j][7], m[j][8] = m[j][6]+t[j]*r, m[j][7]+t[j]*g, m[j][8]+t[j]*b
		}
	}
	for j := range m {
		m[j][j] += 1e-3 // where there's little to go by it stays flat
	}
	for j := range m {
		for k := range m {
			if k == j {
				continue
			}
			by := m[k][j] / m[j][j]
			for c := j; c < 9; c++ {
				m[k][c] -= by * m[j][c]
			}
		}
	}
	for j := range m {
		for c := range f.c {
			f.c[c][j] = m[j][6+c] / m[j][j]
		}
	}
	return f
}

// dropSpecks takes out what hangs on nothing and is next to nothing itself. A twig's tip hangs on its twig by parts too
// thin to show.
func dropSpecks(solid []float64, w, h int) {
	seen := make([]bool, len(solid))
	for start := range solid {
		if seen[start] || solid[start] < keySolid {
			continue
		}
		seen[start] = true
		piece, whole := []int{start}, 0
		for q := 0; q < len(piece); q++ {
			i := piece[q]
			if solid[i] >= keySolid {
				whole++
			}
			for y := max(0, i/w-1); y <= min(h-1, i/w+1); y++ {
				for x := max(0, i%w-1); x <= min(w-1, i%w+1); x++ {
					if j := y*w + x; !seen[j] && solid[j] >= keyFaint {
						seen[j] = true
						piece = append(piece, j)
					}
				}
			}
		}
		if whole < keySpeck {
			for _, i := range piece {
				solid[i] = 0
			}
		}
	}
}
