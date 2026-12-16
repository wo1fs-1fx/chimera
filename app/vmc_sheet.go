package main

// The visual memory's pictures: the brief's (brief-1 "then", brief-2 "now", brief-3 a part's card), the
// filmstrip for a person, and chimera vmc show's sheets (vmc_brief.go decides which the brief makes and
// writes its words).
//
// What the pictures are follows tonight's perception study (tests/vmc/perception/REPORT.md), which
// overrides the plan's section 4 where they differ: the words carry the brief, and a picture goes only
// where it helps. So each picture stands alone (two separate pictures, never one side-by-side composite:
// a model's picture path caps a picture at 1,024 px across, which would quarter each panel, and a second
// panel can fall off the model's 32 px token grid), each at most 1,024 px on its longest side with both
// sides multiples of 32. On "now", what changed is boxed in red from the clay pass's difference (the one
// layout finding that held) with the part's name beside each box (models can't tell grey shapes apart by
// name), and a settled part that broke is traced in magenta from the ids pass. The filmstrip is for the
// person: models read it badly, so they get the history as words.

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	vmcGrid      = 32   // a picture's sides are multiples of this (the Qwens' token grid)
	vmcPicMax    = 1024 // a brief picture's longest side, at most (Chimera's picture path's cap)
	vmcPicFloor  = 512  // the brief's pictures are made smaller to fit its budget down to this wide
	vmcBoxLine   = 2    // the red boxes' lines
	vmcTraceLine = 3    // the magenta trace's line
	vmcNameMax   = 24   // characters of a part's name on a plate
	vmcBoxNames  = 2    // names on a box's plate, at most
	vmcPlatesMax = 10   // boxes named on one picture, at most (the rest are boxed only)
	vmcRenameMin = 400  // a box's pixels for its part's name to be said again on it
	vmcCardMin   = 96   // a part's card crops at least this much round it
	vmcCardTile  = 192  // a card's panel, at least (when its picture allows)
	vmcFilmTile  = 256  // a filmstrip tile's width (at least 192: smaller didn't read even for people)
	vmcFilmMax   = 16   // tiles in a filmstrip
	vmcFilmCols  = 4
	vmcShowTile  = 400 // a tile of chimera vmc show's sheets, at most
)

var (
	vmcMidGrey   = color.RGBA{128, 128, 128, 255} // what a render with no background is laid on
	vmcBoxRed    = color.RGBA{255, 36, 24, 255}   // vmcCmpChangeRed: a markup drawn over a brief never takes it for a stroke
	vmcMagenta   = color.RGBA{255, 0, 255, 255}
	vmcPlateMag  = color.RGBA{168, 0, 168, 255} // a magenta plate, dark enough for white text
	vmcPlateDark = color.RGBA{20, 20, 22, 255}
	vmcInk       = color.RGBA{245, 245, 245, 255}
	vmcSheetBack = color.RGBA{34, 34, 37, 255} // between a card's panels, round a filmstrip's tiles
	vmcGreen     = color.RGBA{46, 200, 92, 255}
	vmcGold      = color.RGBA{242, 196, 40, 255}
	vmcUndone    = color.RGBA{214, 44, 44, 255}
)

// ---------- the grid and sizes ----------

func vmcCeil32(n int) int  { return max(vmcGrid, (n+vmcGrid-1)/vmcGrid*vmcGrid) }
func vmcFloor32(n int) int { return max(vmcGrid, n/vmcGrid*vmcGrid) }

// vmcPictureTokens is what a picture w × h takes of a model's window by a budget's formula: the Qwens
// take a token for each 32 × 32 pixels, each side rounded to whole tokens, and 2 around it (the
// perception study's prompt counts fit that exactly); Claude about w × h / 750.
func vmcPictureTokens(formula string, w, h int) int {
	if formula == "claude" {
		return int(math.Ceil(float64(w) * float64(h) / 750))
	}
	return int(math.Round(float64(w)/vmcGrid))*int(math.Round(float64(h)/vmcGrid)) + 2
}

// ---------- pictures as the sheets use them ----------

// vmcOverGrey is a picture laid on mid grey: a render's see-through background becomes grey, as the
// perception study showed its renders.
func vmcOverGrey(img *image.NRGBA) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		si, di := img.PixOffset(b.Min.X, b.Min.Y+y), out.PixOffset(0, y)
		for x := 0; x < b.Dx(); x, si, di = x+1, si+4, di+4 {
			a := uint32(img.Pix[si+3])
			for c := 0; c < 3; c++ {
				out.Pix[di+c] = uint8((uint32(img.Pix[si+c])*a + uint32(vmcMidGrey.R)*(255-a) + 127) / 255)
			}
			out.Pix[di+3] = 255
		}
	}
	return out
}

// vmcReadOver reads a picture (a view's PNG, or a target in any format this computer reads) laid on mid
// grey.
func vmcReadOver(p string) (*image.RGBA, error) {
	var img *image.NRGBA
	var err error
	if strings.EqualFold(filepath.Ext(p), ".png") {
		img, err = vmcReadPNG(p)
	} else {
		img, err = vmcDecodeAny(p)
	}
	if err != nil {
		return nil, err
	}
	return vmcOverGrey(img), nil
}

// vmcCrop is r of src, as a picture of its own.
func vmcCrop(src *image.RGBA, r image.Rectangle) *image.RGBA {
	r = r.Intersect(src.Bounds())
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), src, r.Min, draw.Src)
	return out
}

type vmcTap struct {
	i int
	w float32
}

// vmcAxisTaps are, for each of dst samples along one side, the src samples it's made of and their
// weights: the average of what it covers when the picture is made smaller, the two nearest blended when
// it's made larger.
func vmcAxisTaps(src, dst int) [][]vmcTap {
	out := make([][]vmcTap, dst)
	if src <= 0 || dst <= 0 {
		return out
	}
	scale := float64(src) / float64(dst)
	if dst >= src {
		for j := range out {
			c := (float64(j)+0.5)*scale - 0.5
			i0 := int(math.Floor(c))
			f := float32(c - float64(i0))
			a, b := min(max(i0, 0), src-1), min(max(i0+1, 0), src-1)
			if a == b || f == 0 {
				out[j] = []vmcTap{{a, 1}}
			} else {
				out[j] = []vmcTap{{a, 1 - f}, {b, f}}
			}
		}
		return out
	}
	for j := range out {
		lo, hi := float64(j)*scale, float64(j+1)*scale
		var taps []vmcTap
		var sum float32
		for i := int(math.Floor(lo)); i < src && float64(i) < hi; i++ {
			w := float32(math.Min(hi, float64(i+1)) - math.Max(lo, float64(i)))
			if w > 0 {
				taps = append(taps, vmcTap{i, w})
				sum += w
			}
		}
		for k := range taps {
			taps[k].w /= sum
		}
		out[j] = taps
	}
	return out
}

// vmcResize is src at w × h: each pixel the average of what it covers (or, made larger, a blend of the
// nearest), across and then down.
func vmcResize(src *image.RGBA, w, h int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	out := image.NewRGBA(image.Rect(0, 0, max(1, w), max(1, h)))
	if sw == w && sh == h {
		draw.Draw(out, out.Bounds(), src, sb.Min, draw.Src)
		return out
	}
	if sw <= 0 || sh <= 0 {
		return out
	}
	xt, yt := vmcAxisTaps(sw, w), vmcAxisTaps(sh, h)
	mid := make([]float32, sh*w*4)
	for y := 0; y < sh; y++ {
		row := src.Pix[src.PixOffset(sb.Min.X, sb.Min.Y+y):]
		for x, taps := range xt {
			var r, g, b, a float32
			for _, t := range taps {
				p := row[t.i*4 : t.i*4+4 : t.i*4+4]
				r += t.w * float32(p[0])
				g += t.w * float32(p[1])
				b += t.w * float32(p[2])
				a += t.w * float32(p[3])
			}
			k := (y*w + x) * 4
			mid[k], mid[k+1], mid[k+2], mid[k+3] = r, g, b, a
		}
	}
	for y, taps := range yt {
		for x := 0; x < w; x++ {
			var r, g, b, a float32
			for _, t := range taps {
				k := (t.i*w + x) * 4
				r += t.w * mid[k]
				g += t.w * mid[k+1]
				b += t.w * mid[k+2]
				a += t.w * mid[k+3]
			}
			i := out.PixOffset(x, y)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = vmcByte(r), vmcByte(g), vmcByte(b), vmcByte(a)
		}
	}
	return out
}

func vmcByte(v float32) uint8 {
	switch {
	case v <= 0:
		return 0
	case v >= 255:
		return 255
	}
	return uint8(v + 0.5)
}

// ---------- a view on a canvas of the grid ----------

// vmcShot is a view's picture laid on a canvas whose sides are multiples of 32: where the view's (0, 0)
// went and how much it was scaled, so its regions and parts can be drawn where they are.
type vmcShot struct {
	img    *image.RGBA
	ox, oy int     // the view's (0, 0) on the canvas
	sx, sy float64 // canvas pixels a view pixel
	vw, vh int     // the view's size
}

// rect is a rectangle of the view's pixels on the canvas.
func (s vmcShot) rect(r image.Rectangle) image.Rectangle {
	return image.Rect(
		s.ox+int(math.Floor(float64(r.Min.X)*s.sx)), s.oy+int(math.Floor(float64(r.Min.Y)*s.sy)),
		s.ox+int(math.Ceil(float64(r.Max.X)*s.sx)), s.oy+int(math.Ceil(float64(r.Max.Y)*s.sy)))
}

// area is where the view's picture is on the canvas.
func (s vmcShot) area() image.Rectangle { return s.rect(image.Rect(0, 0, s.vw, s.vh)) }

// vmcShotSize is the canvas a view vw × vh gets when it may be at most maxW wide: the picture made
// smaller (never larger) so its longest side is at most 1,024 px and its width at most maxW, and the
// canvas round it on the grid.
func vmcShotSize(vw, vh, maxW int) (sw, sh, cw, ch int) {
	s := math.Min(1, float64(vmcPicMax)/float64(max(vw, vh, 1)))
	s = math.Min(s, float64(maxW)/float64(max(vw, 1)))
	sw, sh = max(1, int(math.Round(float64(vw)*s))), max(1, int(math.Round(float64(vh)*s)))
	return sw, sh, vmcCeil32(sw), vmcCeil32(sh)
}

// vmcShotArea is where a view vw × vh is on a canvas cw × ch that vmcShotSize made for it (at whatever width
// it was let have): a markup drawn over a brief's picture of the view is cut to it to lie over the view.
func vmcShotArea(cw, ch, vw, vh int) (image.Rectangle, bool) {
	for _, maxW := range []int{cw, 1 << 20} {
		sw, sh, w, h := vmcShotSize(vw, vh, maxW)
		if w == cw && h == ch {
			ox, oy := (cw-sw)/2, (ch-sh)/2
			return image.Rect(ox, oy, ox+sw, oy+sh), true
		}
	}
	return image.Rectangle{}, false
}

// vmcShotOf lays a view's picture (over grey already) on its canvas at most maxW wide, centred.
func vmcShotOf(pic *image.RGBA, maxW int) vmcShot {
	vw, vh := pic.Bounds().Dx(), pic.Bounds().Dy()
	sw, sh, cw, ch := vmcShotSize(vw, vh, maxW)
	canvas := image.NewRGBA(image.Rect(0, 0, cw, ch))
	vmcFill(canvas, canvas.Bounds(), vmcMidGrey)
	ox, oy := (cw-sw)/2, (ch-sh)/2
	draw.Draw(canvas, image.Rect(ox, oy, ox+sw, oy+sh), vmcResize(pic, sw, sh), image.Point{}, draw.Src)
	return vmcShot{img: canvas, ox: ox, oy: oy, sx: float64(sw) / float64(vw), sy: float64(sh) / float64(vh), vw: vw, vh: vh}
}

// vmcFitInto lays pic in box on dst, as big as it fits, centred, and gives where it went.
func vmcFitInto(dst *image.RGBA, pic *image.RGBA, box image.Rectangle) image.Rectangle {
	pw, ph := pic.Bounds().Dx(), pic.Bounds().Dy()
	if pw <= 0 || ph <= 0 || box.Empty() {
		return image.Rectangle{}
	}
	s := math.Min(float64(box.Dx())/float64(pw), float64(box.Dy())/float64(ph))
	w, h := max(1, int(math.Round(float64(pw)*s))), max(1, int(math.Round(float64(ph)*s)))
	// Not image.Rect: it would swap the corners of a rectangle given as (x, y, 0, 0).
	corner := image.Pt(box.Min.X+(box.Dx()-w)/2, box.Min.Y+(box.Dy()-h)/2)
	at := image.Rectangle{Min: corner, Max: corner.Add(image.Pt(w, h))}
	draw.Draw(dst, at, vmcResize(pic, w, h), image.Point{}, draw.Src)
	return at
}

// ---------- marks on a picture ----------

// vmcFrame draws a frame t pixels wide just outside r, so what's inside it stays seen.
func vmcFrame(dst *image.RGBA, r image.Rectangle, t int, c color.Color) {
	o := r.Inset(-t)
	vmcFill(dst, image.Rect(o.Min.X, o.Min.Y, o.Max.X, r.Min.Y), c)
	vmcFill(dst, image.Rect(o.Min.X, r.Max.Y, o.Max.X, o.Max.Y), c)
	vmcFill(dst, image.Rect(o.Min.X, r.Min.Y, r.Min.X, r.Max.Y), c)
	vmcFill(dst, image.Rect(r.Max.X, r.Min.Y, o.Max.X, r.Max.Y), c)
}

// vmcLine draws a line t pixels thick from (x0, y0) to (x1, y1).
func vmcLine(dst *image.RGBA, x0, y0, x1, y1, t int, c color.Color) {
	steps := max(abs(x1-x0), abs(y1-y0), 1)
	for i := 0; i <= steps; i++ {
		x := x0 + (x1-x0)*i/steps
		y := y0 + (y1-y0)*i/steps
		vmcFill(dst, image.Rect(x-t/2, y-t/2, x-t/2+t, y-t/2+t), c)
	}
}

// vmcHexRGB reads "#rrggbb".
func vmcHexRGB(s string) (r, g, b uint8, ok bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return uint8(v >> 16), uint8(v >> 8), uint8(v), true
}

// vmcMask is where a part is in a view: its pixels (w × h) and their bounds.
type vmcMask struct {
	px     []bool
	w, h   int
	bounds image.Rectangle
	n      int
}

// vmcIDMask is where a part is in an ids pass: its pixels within 3 of its colour in every channel (as
// the renderer decodes them, so an off-by-one never misnames). Empty when its colour isn't one.
func vmcIDMask(ids *image.NRGBA, hex string) vmcMask {
	r, g, b, ok := vmcHexRGB(hex)
	w, h := ids.Rect.Dx(), ids.Rect.Dy()
	m := vmcMask{w: w, h: h}
	if !ok {
		return m
	}
	m.px = make([]bool, w*h)
	near := func(a, b uint8) bool { return a >= b && a-b <= 3 || b > a && b-a <= 3 }
	x0, y0, x1, y1 := w, h, -1, -1
	for y := 0; y < h; y++ {
		i := ids.PixOffset(0, y)
		for x := 0; x < w; x, i = x+1, i+4 {
			p := ids.Pix[i : i+4 : i+4]
			if p[3] > 0 && near(p[0], r) && near(p[1], g) && near(p[2], b) {
				m.px[y*w+x] = true
				m.n++
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	if m.n > 0 {
		m.bounds = image.Rect(x0, y0, x1+1, y1+1)
	}
	return m
}

// vmcScaleMask is a mask at sw × sh: made smaller, a pixel is in it when anything it covers is (so a
// thin part keeps its line); made larger, when the nearest is.
func vmcScaleMask(m vmcMask, sw, sh int) []bool {
	out := make([]bool, sw*sh)
	if m.w <= 0 || m.h <= 0 || len(m.px) != m.w*m.h {
		return out
	}
	if sw <= m.w && sh <= m.h {
		for y := 0; y < m.h; y++ {
			row := y * sh / m.h * sw
			for x := 0; x < m.w; x++ {
				if m.px[y*m.w+x] {
					out[row+x*sw/m.w] = true
				}
			}
		}
		return out
	}
	for y := 0; y < sh; y++ {
		my := min(m.h-1, (2*y+1)*m.h/(2*sh))
		for x := 0; x < sw; x++ {
			out[y*sw+x] = m.px[my*m.w+min(m.w-1, (2*x+1)*m.w/(2*sw))]
		}
	}
	return out
}

// vmcTrace draws the edge of a mask (w × h, its (0, 0) at (ox, oy) on dst) in c, t pixels thick: the
// mask's pixels with a neighbour outside it, grown.
func vmcTrace(dst *image.RGBA, px []bool, w, h, ox, oy, t int, c color.Color) {
	in := func(x, y int) bool { return x >= 0 && y >= 0 && x < w && y < h && px[y*w+x] }
	lo := -(t / 2)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if px[y*w+x] && (!in(x-1, y) || !in(x+1, y) || !in(x, y-1) || !in(x, y+1)) {
				vmcFill(dst, image.Rect(ox+x+lo, oy+y+lo, ox+x+lo+t, oy+y+lo+t), c)
			}
		}
	}
}

// ---------- labels where they don't cover what they name ----------

// vmcPlate is a label drawn on a picture: what it says, where, and what it names.
type vmcPlate struct {
	Text   string
	Rect   image.Rectangle
	Kind   string // "round", "region", "broken", "panel", "part"
	Anchor image.Rectangle
}

// vmcPlacer finds labels a place beside what they name: never over another label, rather not over a
// box or a trace.
type vmcPlacer struct {
	bounds image.Rectangle
	plates []image.Rectangle
	marks  []image.Rectangle
}

func (p *vmcPlacer) spot(anchor image.Rectangle, size image.Point) image.Rectangle {
	const gap = 3
	cands := []image.Point{
		{anchor.Min.X, anchor.Min.Y - gap - size.Y},          // above, its left edge
		{anchor.Max.X - size.X, anchor.Min.Y - gap - size.Y}, // above, its right edge
		{anchor.Min.X, anchor.Max.Y + gap},                   // below
		{anchor.Max.X - size.X, anchor.Max.Y + gap},
		{anchor.Max.X + gap, anchor.Min.Y}, // to its right
		{anchor.Min.X - gap - size.X, anchor.Min.Y},
		{anchor.Min.X + gap, anchor.Min.Y + gap}, // inside it, top left
	}
	fit := func(pt image.Point) image.Rectangle {
		r := image.Rectangle{Min: pt, Max: pt.Add(size)}
		if d := r.Max.X - p.bounds.Max.X; d > 0 {
			r = r.Sub(image.Pt(d, 0))
		}
		if d := p.bounds.Min.X - r.Min.X; d > 0 {
			r = r.Add(image.Pt(d, 0))
		}
		if d := r.Max.Y - p.bounds.Max.Y; d > 0 {
			r = r.Sub(image.Pt(0, d))
		}
		if d := p.bounds.Min.Y - r.Min.Y; d > 0 {
			r = r.Add(image.Pt(0, d))
		}
		return r
	}
	clear := func(r image.Rectangle, marksToo bool) bool {
		for _, q := range p.plates {
			if r.Overlaps(q) {
				return false
			}
		}
		if marksToo {
			for _, q := range p.marks {
				if r.Overlaps(q) {
					return false
				}
			}
		}
		return true
	}
	for _, marksToo := range []bool{true, false} {
		for _, c := range cands {
			if r := fit(c); clear(r, marksToo) {
				p.plates = append(p.plates, r)
				return r
			}
		}
	}
	r := fit(cands[0])
	p.plates = append(p.plates, r)
	return r
}

// corner finds a corner for the picture's own label (the round, the target) that covers no box.
func (p *vmcPlacer) corner(size image.Point) image.Rectangle {
	const m = 8
	b := p.bounds
	for _, pt := range []image.Point{{b.Min.X + m, b.Min.Y + m}, {b.Max.X - m - size.X, b.Min.Y + m},
		{b.Min.X + m, b.Max.Y - m - size.Y}, {b.Max.X - m - size.X, b.Max.Y - m - size.Y}} {
		r := image.Rectangle{Min: pt, Max: pt.Add(size)}
		ok := true
		for _, q := range append(slices.Clone(p.plates), p.marks...) {
			if r.Overlaps(q) {
				ok = false
				break
			}
		}
		if ok {
			p.plates = append(p.plates, r)
			return r
		}
	}
	r := image.Rectangle{Min: image.Pt(b.Min.X+m, b.Min.Y+m), Max: image.Pt(b.Min.X+m, b.Min.Y+m).Add(size)}
	p.plates = append(p.plates, r)
	return r
}

// vmcShortName is a part's name short enough for a plate: a page's selector keeps its end (its most
// telling part), cut between its steps ("... > h1", never "...n:nth-of-type(1) > h1"), anything else its
// start.
func vmcShortName(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if steps := strings.Split(s, " > "); len(steps) > 1 {
		for i := 1; i < len(steps); i++ {
			if tail := "... > " + strings.Join(steps[i:], " > "); len([]rune(tail)) <= n {
				return tail
			}
		}
		if last := steps[len(steps)-1]; len([]rune(last)) <= n {
			return last
		}
	}
	if strings.Contains(s, ">") || strings.Contains(s, " ") {
		return "..." + string(r[len(r)-(n-3):])
	}
	return string(r[:n-3]) + "..."
}

// vmcLabelScale is the scale of a picture's own label: bigger on a big picture.
func vmcLabelScale(w int) int {
	if w >= 768 {
		return 3
	}
	return 2
}

// ---------- brief-2, now ----------

// vmcChangedNames is regions named as their plates name them: by the parts under each that changed,
// measured, when any did (a part a change only uncovered, the boom behind a cab that moved, is under the box
// too, but didn't change): the parts asked about first, then the other parts' own changes, then the parts that
// only went along with another, each biggest first; else by all the parts under it. The round's own regions
// are left as they are.
func vmcChangedNames(regions []VMCRegion, changes []VMCChange) []VMCRegion {
	rank := map[string]int{} // 0 asked, 1 its own change, 2 only went along with another
	for _, c := range changes {
		k := 2
		switch {
		case c.Followed == "" && c.Asked:
			k = 0
		case c.Followed == "":
			k = 1
		}
		if old, ok := rank[c.Part]; !ok || k < old {
			rank[c.Part] = k
		}
	}
	out := make([]VMCRegion, len(regions))
	for i, rg := range regions {
		var names []string
		for _, p := range rg.Parts {
			if _, ok := rank[p]; ok {
				names = append(names, p)
			}
		}
		sort.SliceStable(names, func(a, b int) bool { return rank[names[a]] < rank[names[b]] })
		if len(names) == 0 {
			names = slices.Clone(rg.Parts)
		}
		rg.Parts = names
		out[i] = rg
	}
	return out
}

// vmcBoxJoinGap: regions closer than this (view pixels) are boxed as one. The perception study's boxes, the
// ones it found helped models name the part, grew the difference 9 pixels before joining it; a page's
// words otherwise come a box each.
const vmcBoxJoinGap = 12

// vmcJoinNearBoxes joins regions whose boxes are within gap pixels of each other into one, their pixels added
// and their parts together, biggest region's first.
func vmcJoinNearBoxes(regions []VMCRegion, gap int) []VMCRegion {
	out := slices.Clone(regions)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Pixels > out[j].Pixels })
	rect := func(rg VMCRegion) image.Rectangle {
		return image.Rect(rg.Box[0], rg.Box[1], rg.Box[0]+rg.Box[2], rg.Box[1]+rg.Box[3])
	}
	for joined := true; joined; {
		joined = false
		for i := 0; i < len(out) && !joined; i++ {
			for j := i + 1; j < len(out); j++ {
				if !rect(out[i]).Inset(-gap).Overlaps(rect(out[j])) {
					continue
				}
				u := rect(out[i]).Union(rect(out[j]))
				parts := slices.Clone(out[i].Parts)
				for _, p := range out[j].Parts {
					parts = vmcAddName(parts, p)
				}
				out[i] = VMCRegion{Box: [4]int{u.Min.X, u.Min.Y, u.Dx(), u.Dy()}, Parts: parts, Pixels: out[i].Pixels + out[j].Pixels}
				out = slices.Delete(out, j, j+1)
				joined = true
				break
			}
		}
	}
	return out
}

// vmcBoxesWorthDrawing are the regions brief-2 boxes. A Blender subject's region whose parts all have names
// and none of them changed is left out: the clay's soft light shaded by a neighbour's change, which the words
// don't count as a change either. A page's region whose changed parts only went along with another (a
// section pushed down as the one above it grew) is left out: the words say that in one line, and boxing
// every pushed landmark hid the change itself.
func vmcBoxesWorthDrawing(regions []VMCRegion, changes []VMCChange, units string) []VMCRegion {
	own, changed := map[string]bool{}, map[string]bool{}
	for _, c := range changes {
		changed[c.Part] = true
		if c.Followed == "" {
			own[c.Part] = true
		}
	}
	var out []VMCRegion
	for _, rg := range regions {
		if len(rg.Parts) > 0 {
			switch {
			case units == "m" && !slices.ContainsFunc(rg.Parts, func(p string) bool { return changed[p] }):
				continue
			case units == "px" && slices.ContainsFunc(rg.Parts, func(p string) bool { return changed[p] }) &&
				!slices.ContainsFunc(rg.Parts, func(p string) bool { return own[p] }):
				continue
			}
		}
		out = append(out, rg)
	}
	return out
}

// vmcMark is a settled part that broke, to trace on a picture: its pixels in the view (from the ids
// pass), or, with none (a page's landmark), its box.
type vmcMark struct {
	Name string
	Mask vmcMask
	Box  image.Rectangle // the view's pixels
	Gone bool            // it isn't there now: traced where it was
}

// vmcDrawNow draws brief-2: the round's view (laid on grey already) at most maxW wide, each region that
// changed boxed in red with the names of its biggest parts beside the box, each settled part that broke
// traced in magenta with its name on a magenta plate, and label (the round) in a corner that covers no
// box. It gives the labels as placed.
func vmcDrawNow(pic *image.RGBA, regions []VMCRegion, marks []vmcMark, label string, maxW int) (*image.RGBA, []vmcPlate) {
	shot := vmcShotOf(pic, maxW)
	img := shot.img
	area := shot.area()
	place := &vmcPlacer{bounds: img.Bounds()}
	var plates []vmcPlate

	regions = slices.Clone(regions)
	sort.SliceStable(regions, func(i, j int) bool { return regions[i].Pixels > regions[j].Pixels })
	var boxes []image.Rectangle
	for _, rg := range regions {
		r := shot.rect(image.Rect(rg.Box[0], rg.Box[1], rg.Box[0]+rg.Box[2], rg.Box[1]+rg.Box[3])).Intersect(area)
		if r.Empty() {
			boxes = append(boxes, image.Rectangle{})
			continue
		}
		vmcFrame(img, r, vmcBoxLine, vmcBoxRed)
		boxes = append(boxes, r.Inset(-vmcBoxLine))
		place.marks = append(place.marks, r.Inset(-vmcBoxLine))
	}

	broken := map[string]bool{}
	var traced []image.Rectangle
	for _, m := range marks {
		broken[m.Name] = true
		var anchor image.Rectangle
		if m.Mask.n > 0 {
			sw, sh := shot.area().Dx(), shot.area().Dy()
			vmcTrace(img, vmcScaleMask(m.Mask, sw, sh), sw, sh, shot.ox, shot.oy, vmcTraceLine, vmcMagenta)
			anchor = shot.rect(m.Mask.bounds).Inset(-vmcTraceLine)
		} else if !m.Box.Empty() {
			anchor = shot.rect(m.Box).Intersect(area)
			vmcFrame(img, anchor, vmcTraceLine, vmcMagenta)
			anchor = anchor.Inset(-vmcTraceLine)
		} else {
			traced = append(traced, image.Rectangle{})
			continue
		}
		traced = append(traced, anchor)
		place.marks = append(place.marks, anchor)
	}

	if label != "" {
		scale := vmcLabelScale(img.Bounds().Dx())
		r := place.corner(vmcLabelSize(label, scale))
		vmcLabel(img, r.Min.X, r.Min.Y, label, scale, vmcInk, vmcPlateDark, nil)
		plates = append(plates, vmcPlate{Text: label, Rect: r, Kind: "round"})
	}
	for i, m := range marks {
		if traced[i].Empty() {
			continue
		}
		text := vmcShortName(m.Name, vmcNameMax)
		if m.Gone {
			text += " (gone)"
		}
		r := place.spot(traced[i], vmcLabelSize(text, 2))
		vmcLabel(img, r.Min.X, r.Min.Y, text, 2, vmcInk, vmcPlateMag, nil)
		plates = append(plates, vmcPlate{Text: text, Rect: r, Kind: "broken", Anchor: traced[i]})
	}
	named := map[string]bool{}
	for i, rg := range regions {
		if boxes[i].Empty() || len(plates) >= vmcPlatesMax+len(marks)+1 {
			continue
		}
		// The box's own part is named again on another box (a move's two edges are both its) unless the box
		// is a speck; another part only once.
		var names []string
		left := 0
		for k, p := range rg.Parts {
			switch {
			case broken[p] || p == "" || named[p] && (k > 0 || rg.Pixels < vmcRenameMin):
			case len(names) < vmcBoxNames:
				names = append(names, vmcShortName(p, vmcNameMax))
				named[p] = true
			default:
				left++
			}
		}
		// A box whose biggest part is a broken settled part is that part's: its magenta plate names it, and
		// the part behind it alone on a red plate would read as the one that changed.
		if len(names) == 0 || len(rg.Parts) > 0 && broken[rg.Parts[0]] {
			continue
		}
		text := strings.Join(names, ", ")
		if left > 0 {
			text += fmt.Sprintf(" +%d", left)
		}
		r := place.spot(boxes[i], vmcLabelSize(text, 2))
		vmcLabel(img, r.Min.X, r.Min.Y, text, 2, vmcInk, vmcPlateDark, vmcBoxRed)
		plates = append(plates, vmcPlate{Text: text, Rect: r, Kind: "region", Anchor: boxes[i]})
	}
	return img, plates
}

// ---------- brief-1, then ----------

// vmcDrawThen draws brief-1 on a canvas the size brief-2 gets at maxW (geometry of the view vw × vh): the
// picture (a target, or the round compared with, laid on grey) fitted where the view's picture goes,
// with its label in the top left corner.
func vmcDrawThen(pic *image.RGBA, vw, vh, maxW int, label string) *image.RGBA {
	sw, sh, cw, ch := vmcShotSize(vw, vh, maxW)
	img := image.NewRGBA(image.Rect(0, 0, cw, ch))
	vmcFill(img, img.Bounds(), vmcMidGrey)
	ox, oy := (cw-sw)/2, (ch-sh)/2
	vmcFitInto(img, pic, image.Rect(ox, oy, ox+sw, oy+sh))
	if label != "" {
		scale := vmcLabelScale(cw)
		vmcLabel(img, 8, 8, label, scale, vmcInk, vmcPlateDark, nil)
	}
	return img
}

// ---------- brief-3, a part's card ----------

// vmcCardPanel is one panel of a part's card: a view's picture (laid on grey, the view's size), the part
// in it to trace (nil: not traced), and its label.
type vmcCardPanel struct {
	Pic   *image.RGBA
	Mark  *vmcMark
	Label string
}

// vmcCardCrop is the part's crop for its card: its box (the union of where it is in the panels) grown
// 25%, at least vmcCardMin each way, inside the view.
func vmcCardCrop(box image.Rectangle, vw, vh int) image.Rectangle {
	if box.Empty() {
		return image.Rectangle{}
	}
	w := max(vmcCardMin, int(math.Ceil(float64(box.Dx())*1.25)))
	h := max(vmcCardMin, int(math.Ceil(float64(box.Dy())*1.25)))
	w, h = min(w, vw), min(h, vh)
	cx, cy := (box.Min.X+box.Max.X)/2, (box.Min.Y+box.Max.Y)/2
	r := image.Rect(cx-w/2, cy-h/2, cx-w/2+w, cy-h/2+h)
	if r.Min.X < 0 {
		r = r.Add(image.Pt(-r.Min.X, 0))
	}
	if r.Min.Y < 0 {
		r = r.Add(image.Pt(0, -r.Min.Y))
	}
	if r.Max.X > vw {
		r = r.Sub(image.Pt(r.Max.X-vw, 0))
	}
	if r.Max.Y > vh {
		r = r.Sub(image.Pt(0, r.Max.Y-vh))
	}
	return r.Intersect(image.Rect(0, 0, vw, vh))
}

// vmcCardBar is the height of the bars above a card's panels (their labels) and below them (the part's
// name): in the panels the labels would hide the part, which fills most of a panel.
const vmcCardBar = 32

// vmcCardLayout is a card's size for n panels showing a crop cw × ch, at most maxW wide: each panel pw ×
// ph on the grid (the crop's long side at least vmcCardTile when the card has room), 32 px apart, with a
// bar above and below them.
func vmcCardLayout(n, cw, ch, maxW int) (pw, ph, w, h int) {
	n = max(1, n)
	most := vmcFloor32((maxW - vmcGrid*(n-1)) / n)
	long := min(most, max(vmcCardTile, vmcCeil32(max(cw, ch))))
	if cw >= ch {
		pw, ph = long, min(long, vmcCeil32(int(math.Ceil(float64(long)*float64(ch)/float64(max(cw, 1))))))
	} else {
		ph, pw = long, min(long, vmcCeil32(int(math.Ceil(float64(long)*float64(cw)/float64(max(ch, 1))))))
	}
	return pw, ph, n*pw + (n-1)*vmcGrid, ph + 2*vmcCardBar
}

// vmcDrawCard draws brief-3: a part's panels side by side (the round it was settled in, now, and the
// markup that asked for it), each the same crop of its view with the part traced in magenta, each
// labelled in the bar above it, the part's name in the bar below.
func vmcDrawCard(part string, crop image.Rectangle, panels []vmcCardPanel, maxW int) (*image.RGBA, []vmcPlate) {
	pw, ph, w, h := vmcCardLayout(len(panels), crop.Dx(), crop.Dy(), maxW)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	vmcFill(img, img.Bounds(), vmcSheetBack)
	var plates []vmcPlate
	for i, p := range panels {
		box := image.Rect(i*(pw+vmcGrid), vmcCardBar, i*(pw+vmcGrid)+pw, vmcCardBar+ph)
		vmcFill(img, box, vmcMidGrey)
		at := vmcFitInto(img, vmcCrop(p.Pic, crop), box)
		if p.Mark != nil && p.Mark.Mask.n > 0 && !at.Empty() {
			// The mask cropped as the picture was, then scaled as it was.
			sub := vmcMask{w: crop.Dx(), h: crop.Dy(), px: make([]bool, crop.Dx()*crop.Dy())}
			for y := crop.Min.Y; y < crop.Max.Y; y++ {
				for x := crop.Min.X; x < crop.Max.X; x++ {
					if x >= 0 && y >= 0 && x < p.Mark.Mask.w && y < p.Mark.Mask.h && p.Mark.Mask.px[y*p.Mark.Mask.w+x] {
						sub.px[(y-crop.Min.Y)*sub.w+x-crop.Min.X] = true
						sub.n++
					}
				}
			}
			if sub.n > 0 {
				vmcTrace(img, vmcScaleMask(sub, at.Dx(), at.Dy()), at.Dx(), at.Dy(), at.Min.X, at.Min.Y, vmcTraceLine, vmcMagenta)
			}
		} else if p.Mark != nil && !p.Mark.Box.Empty() && !at.Empty() {
			sx, sy := float64(at.Dx())/float64(crop.Dx()), float64(at.Dy())/float64(crop.Dy())
			b := p.Mark.Box.Sub(crop.Min)
			r := image.Rect(at.Min.X+int(float64(b.Min.X)*sx), at.Min.Y+int(float64(b.Min.Y)*sy),
				at.Min.X+int(math.Ceil(float64(b.Max.X)*sx)), at.Min.Y+int(math.Ceil(float64(b.Max.Y)*sy))).Intersect(at)
			vmcFrame(img, r, vmcTraceLine, vmcMagenta)
		}
		if p.Label != "" {
			label := vmcFit(p.Label, 2, pw-4)
			x, y := box.Min.X+2, (vmcCardBar-vmcTextHeight(label, 2))/2
			vmcText(img, x, y, label, 2, vmcInk)
			plates = append(plates, vmcPlate{Text: label, Rect: image.Rect(x, y, x+vmcTextWidth(label, 2), y+vmcTextHeight(label, 2)), Kind: "panel", Anchor: box})
		}
	}
	name := vmcFit(part, 2, w-16)
	size := vmcLabelSize(name, 2)
	nr := vmcLabel(img, 2, h-vmcCardBar+(vmcCardBar-size.Y)/2, name, 2, vmcInk, vmcPlateMag, nil)
	plates = append(plates, vmcPlate{Text: name, Rect: nr, Kind: "part"})
	return img, plates
}

// vmcFit is s shortened (vmcShortName) until it's at most width pixels wide at scale.
func vmcFit(s string, scale, width int) string {
	out := s
	for n := len([]rune(s)); n > 4 && vmcTextWidth(out, scale) > width; n-- {
		out = vmcShortName(s, n)
	}
	return out
}

// ---------- the filmstrip, for the person ----------

// vmcFilmKeyframes are the rounds a filmstrip shows (their indexes in rounds, oldest first): all of them
// up to max; past that round 0, the last, the best, every round where something settled or broke and
// every round with a markup, then the rest filled evenly across the history.
func vmcFilmKeyframes(rounds []VMCRound, best, most int) []int {
	n := len(rounds)
	if n <= most {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	}
	keep := map[int]bool{}
	add := func(i int) {
		if i >= 0 && i < n && len(keep) < most {
			keep[i] = true
		}
	}
	add(0)
	add(n - 1)
	for i, r := range rounds {
		if r.N == best {
			add(i)
		}
	}
	// The newest of each kind first, so a long history keeps its recent events when it can't keep all.
	for _, want := range []func(VMCRound) bool{
		func(r VMCRound) bool { return len(r.Broken) > 0 },
		func(r VMCRound) bool { return len(r.Settled) > 0 },
		func(r VMCRound) bool { return len(r.Asked.Markup) > 0 },
	} {
		for i := n - 1; i >= 0; i-- {
			if want(rounds[i]) {
				add(i)
			}
		}
	}
	// Then evenly: the round nearest each of the free slots' places along the history.
	for len(keep) < most {
		free := most - len(keep)
		added := false
		for k := 1; k <= free && len(keep) < most; k++ {
			at := int(math.Round(float64(k) * float64(n-1) / float64(free+1)))
			for d := 0; d < n; d++ {
				if i := at + d; i < n && !keep[i] {
					add(i)
					added = true
					break
				}
				if i := at - d; i >= 0 && !keep[i] {
					add(i)
					added = true
					break
				}
			}
		}
		if !added {
			break
		}
	}
	out := make([]int, 0, len(keep))
	for i := range keep {
		out = append(out, i)
	}
	sort.Ints(out)
	return out
}

// vmcScoreOf is a round's score for a tile or a line: the view's own, else the mean of its views'.
func vmcScoreOf(r VMCRound, view string) (float64, bool) {
	if s, ok := r.Score[view]; ok {
		return s, true
	}
	if len(r.Score) == 0 {
		return 0, false
	}
	sum := 0.0
	for _, s := range r.Score {
		sum += s
	}
	return sum / float64(len(r.Score)), true
}

// vmcShortScore is a score as a tile says it: ".91" (1.00 stays as it is).
func vmcShortScore(s float64) string {
	return strings.TrimPrefix(fmt.Sprintf("%.2f", s), "0")
}

// vmcFilmstrip draws the main view at the rounds vmcFilmKeyframes picks, in a grid of tiles: each
// labelled with its round and score, a green bar where something settled, a magenta one where something
// broke, an X on a round the ratchet didn't keep, gold round the best.
func (l *VMCLedger) vmcFilmstrip(rounds []VMCRound, best int) *image.RGBA {
	main := l.Rig.Main
	vw, vh := 16, 10
	for _, v := range l.Rig.Views {
		if v.Name == main && v.Width > 0 && v.Height > 0 {
			vw, vh = v.Width, v.Height
		}
	}
	tw := vmcFilmTile
	th := max(vmcGrid, int(math.Round(float64(tw)*float64(vh)/float64(vw))))
	if th > 2*tw {
		th = 2 * tw
	}
	pick := vmcFilmKeyframes(rounds, best, vmcFilmMax)
	cols := min(vmcFilmCols, max(1, len(pick)))
	rows := (len(pick) + cols - 1) / cols
	const gap, margin = 8, 8
	img := image.NewRGBA(image.Rect(0, 0, 2*margin+cols*tw+(cols-1)*gap, 2*margin+max(1, rows)*th+(max(1, rows)-1)*gap))
	vmcFill(img, img.Bounds(), vmcSheetBack)
	for k, i := range pick {
		r := rounds[i]
		x, y := margin+(k%cols)*(tw+gap), margin+(k/cols)*(th+gap)
		tile := image.Rect(x, y, x+tw, y+th)
		vmcFill(img, tile, vmcMidGrey)
		if pic, err := vmcReadOver(l.ViewPath(r.N, main, "clay")); err == nil {
			vmcFitInto(img, pic, tile)
		} else {
			vmcText(img, x+8, y+th/2-10, "no picture", 2, vmcInk)
		}
		if r.Rejected {
			vmcFill(img, tile, color.RGBA{0, 0, 0, 110})
			vmcLine(img, tile.Min.X+6, tile.Min.Y+6, tile.Max.X-7, tile.Max.Y-7, 5, vmcUndone)
			vmcLine(img, tile.Max.X-7, tile.Min.Y+6, tile.Min.X+6, tile.Max.Y-7, 5, vmcUndone)
		}
		bar := 7
		if len(r.Settled) > 0 {
			vmcFill(img, image.Rect(tile.Min.X, tile.Max.Y-bar, tile.Max.X, tile.Max.Y), vmcGreen)
		}
		if len(r.Broken) > 0 {
			at := tile.Max.Y
			if len(r.Settled) > 0 {
				at -= bar
			}
			vmcFill(img, image.Rect(tile.Min.X, at-bar, tile.Max.X, at), vmcMagenta)
		}
		if r.N == best {
			vmcFrame(img, tile, 3, vmcGold)
		}
		label := fmt.Sprintf("R%d", r.N)
		if s, ok := vmcScoreOf(r, main); ok {
			label += " " + vmcShortScore(s)
		}
		if r.N == best {
			label += " BEST"
		}
		vmcLabel(img, x+4, y+4, label, 2, vmcInk, vmcPlateDark, nil)
	}
	return img
}

// ---------- chimera vmc show ----------

// vmcShowCompare is how show compares two rounds that weren't compared with each other when they were
// made (a seam for tests): the comparison every snap uses, into a folder that's thrown away.
var vmcShowCompare = vmcCompare

// vmcShow writes a picture for a person to out (a PNG): a round's views (round -1: the last), every pass
// of each, labelled, with what changed and the filmstrip under them; or, with compareA and compareB (each
// 0 or more; -1: no comparison), those two rounds side by side, view by view, what changed between them
// boxed and named and said in words under them.
func vmcShow(l *VMCLedger, round, compareA, compareB int, out string) error {
	rs := l.Rounds()
	if len(rs) == 0 {
		return errors.New("the visual memory has no rounds")
	}
	has := func(n int) error {
		if !slices.Contains(rs, n) {
			return fmt.Errorf("there's no round %d (rounds %d to %d)", n, rs[0], rs[len(rs)-1])
		}
		return nil
	}
	var img *image.RGBA
	if compareA >= 0 || compareB >= 0 {
		if compareA < 0 || compareB < 0 {
			return errors.New("comparing takes two rounds")
		}
		if err := has(compareA); err != nil {
			return err
		}
		if err := has(compareB); err != nil {
			return err
		}
		var err error
		if img, err = l.vmcShowPair(compareA, compareB); err != nil {
			return err
		}
	} else {
		if round < 0 {
			n, _, err := l.Last() // the newest that can be read (one broken by hand is left out)
			if err != nil {
				return err
			}
			round = n
		}
		if err := has(round); err != nil {
			return err
		}
		var err error
		if img, err = l.vmcShowRound(round); err != nil {
			return err
		}
	}
	return vmcWritePNG(out, img)
}

// vmcSheet lays out a person's sheet: lines of words, then rows of tiles, then a picture under them.
type vmcSheet struct {
	width int
	rows  []vmcSheetRow
}

type vmcSheetRow struct {
	text  []string // lines (scale 2), or
	head  string   // a heading (scale 3), or
	tiles []vmcSheetTile
	pic   *image.RGBA
}

type vmcSheetTile struct {
	pic     *image.RGBA // nil: "no picture"
	label   string
	regions []VMCRegion // boxed on it, in the picture's own pixels
}

func (s *vmcSheet) draw() *image.RGBA {
	const margin, gap = 16, 12
	w := s.width
	for _, r := range s.rows {
		if r.pic != nil {
			w = max(w, r.pic.Bounds().Dx()+2*margin)
		}
		if n := len(r.tiles); n > 0 {
			w = max(w, 2*margin+n*vmcShowTile+(n-1)*gap)
		}
	}
	height := margin
	tileH := func(t vmcSheetTile) int {
		if t.pic == nil {
			return vmcShowTile / 2
		}
		pw, ph := t.pic.Bounds().Dx(), t.pic.Bounds().Dy()
		s := math.Min(float64(vmcShowTile)/float64(pw), float64(vmcShowTile)/float64(ph))
		return max(1, int(math.Round(float64(ph)*s)))
	}
	rowH := make([]int, len(s.rows))
	for i, r := range s.rows {
		switch {
		case r.head != "":
			rowH[i] = vmcTextHeight(r.head, 3) + 6
		case len(r.text) > 0:
			rowH[i] = len(r.text) * vmcCellH * 2
		case len(r.tiles) > 0:
			for _, t := range r.tiles {
				rowH[i] = max(rowH[i], tileH(t))
			}
		case r.pic != nil:
			rowH[i] = r.pic.Bounds().Dy()
		}
		height += rowH[i] + gap
	}
	img := image.NewRGBA(image.Rect(0, 0, w, height+margin-gap))
	vmcFill(img, img.Bounds(), vmcSheetBack)
	y := margin
	for i, r := range s.rows {
		switch {
		case r.head != "":
			vmcText(img, margin, y, r.head, 3, vmcInk)
		case len(r.text) > 0:
			for k, line := range r.text {
				vmcText(img, margin, y+k*vmcCellH*2, line, 2, vmcInk)
			}
		case len(r.tiles) > 0:
			for k, t := range r.tiles {
				x := margin + k*(vmcShowTile+gap)
				box := image.Rect(x, y, x+vmcShowTile, y+rowH[i])
				var at image.Rectangle
				if t.pic != nil {
					at = vmcFitInto(img, t.pic, image.Rect(x, y, x+vmcShowTile, y+tileH(t)))
				} else {
					vmcFill(img, image.Rect(x, y, x+vmcShowTile, y+tileH(t)), vmcMidGrey)
					vmcText(img, x+8, y+8+vmcCellH*2, "no picture", 2, vmcInk)
				}
				if t.pic != nil && len(t.regions) > 0 {
					sx := float64(at.Dx()) / float64(t.pic.Bounds().Dx())
					sy := float64(at.Dy()) / float64(t.pic.Bounds().Dy())
					place := &vmcPlacer{bounds: box}
					var anchors []image.Rectangle
					for _, rg := range t.regions {
						rr := image.Rect(at.Min.X+int(float64(rg.Box[0])*sx), at.Min.Y+int(float64(rg.Box[1])*sy),
							at.Min.X+int(math.Ceil(float64(rg.Box[0]+rg.Box[2])*sx)), at.Min.Y+int(math.Ceil(float64(rg.Box[1]+rg.Box[3])*sy))).Intersect(at)
						vmcFrame(img, rr, vmcBoxLine, vmcBoxRed)
						anchors = append(anchors, rr.Inset(-vmcBoxLine))
						place.marks = append(place.marks, rr.Inset(-vmcBoxLine))
					}
					place.corner(vmcLabelSize(t.label, 2))
					named := map[string]bool{}
					for k, rg := range t.regions {
						if k >= vmcPlatesMax {
							break
						}
						var names []string
						for _, p := range rg.Parts {
							if !named[p] && len(names) < vmcBoxNames {
								names = append(names, vmcShortName(p, 18))
								named[p] = true
							}
						}
						if len(names) > 0 {
							text := strings.Join(names, ", ")
							pr := place.spot(anchors[k], vmcLabelSize(text, 1))
							vmcLabel(img, pr.Min.X, pr.Min.Y, text, 1, vmcInk, vmcPlateDark, vmcBoxRed)
						}
					}
				}
				if t.label != "" {
					vmcLabel(img, x+4, y+4, vmcShortName(t.label, 30), 2, vmcInk, vmcPlateDark, nil)
				}
			}
		case r.pic != nil:
			draw.Draw(img, image.Rect(margin, y, margin+r.pic.Bounds().Dx(), y+r.pic.Bounds().Dy()), r.pic, image.Point{}, draw.Src)
		}
		y += rowH[i] + gap
	}
	return img
}

// vmcWrap is s in lines at most width pixels wide at scale, broken between words.
func vmcWrap(s string, scale, width int) []string {
	most := max(8, (width/max(1, scale)+1)/vmcCellW)
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			for len([]rune(word)) > most {
				if line != "" {
					out = append(out, line)
					line = ""
				}
				r := []rune(word)
				out = append(out, string(r[:most]))
				word = string(r[most:])
			}
			switch {
			case line == "":
				line = word
			case len([]rune(line))+1+len([]rune(word)) <= most:
				line += " " + word
			default:
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return out
}

// vmcShowRound is a round's contact sheet: what it was asked and what changed, then a row a view (each
// pass, and what changed outlined when the comparison drew it), then the filmstrip.
func (l *VMCLedger) vmcShowRound(n int) (*image.RGBA, error) {
	r, err := l.Round(n)
	if err != nil {
		return nil, err
	}
	sheet := &vmcSheet{width: 1200}
	sheet.rows = append(sheet.rows, vmcSheetRow{head: vmcFontLine(fmt.Sprintf("Round %d of %s", n, l.Rig.Subject))})
	var words []string
	words = append(words, r.At.Local().Format("Jan 2 2006, 15:04")+vmcShowRoundSays(r))
	for _, line := range vmcBriefChangeLines(r, 12) {
		words = append(words, "  "+line)
	}
	for _, b := range r.Broken {
		words = append(words, vmcBrokenLine(b, r, l.Settled.Settled, false))
	}
	var text []string
	for _, w := range words {
		text = append(text, vmcWrap(vmcFontLine(w), 2, sheet.width-32)...)
	}
	sheet.rows = append(sheet.rows, vmcSheetRow{text: text})
	for _, v := range l.Rig.Views {
		var row []vmcSheetTile
		for _, pass := range l.Rig.Passes {
			t := vmcSheetTile{label: v.Name + " " + pass}
			if pass == "ids" {
				if img, err := vmcReadPNG(l.ViewPath(n, v.Name, pass)); err == nil {
					t.pic = vmcOverGrey(img)
				}
			} else if pic, err := vmcReadOver(l.ViewPath(n, v.Name, pass)); err == nil {
				t.pic = pic
			}
			row = append(row, t)
		}
		if p := filepath.Join(l.ChangesDir(n), v.Name+".png"); fileExists(p) {
			if pic, err := vmcReadOver(p); err == nil {
				row = append(row, vmcSheetTile{pic: pic, label: v.Name + " changes"})
			}
		}
		sheet.rows = append(sheet.rows, vmcSheetRow{tiles: row})
	}
	if all, err := l.AllRounds(); err == nil && len(all) > 1 {
		sheet.rows = append(sheet.rows, vmcSheetRow{head: vmcFontLine(fmt.Sprintf("The %s view, round by round", l.Rig.Main))})
		best, scored := vmcBriefBest(all)
		if !scored {
			best = -1
		}
		sheet.rows = append(sheet.rows, vmcSheetRow{pic: l.vmcFilmstrip(all, best)})
	}
	return sheet.draw(), nil
}

// vmcShowRoundSays is a round's request and outcome in a few words, for show's header line.
func vmcShowRoundSays(r VMCRound) string {
	if r.N == 0 {
		return ", the starting point."
	}
	s := ""
	if r.Asked.Words != "" {
		s += fmt.Sprintf(". Asked: %q", vmcShorten(r.Asked.Words, 120))
	} else if len(r.Asked.Parts) > 0 {
		s += ". Asked about " + strings.Join(r.Asked.Parts, ", ")
	}
	if r.Base >= 0 {
		s += fmt.Sprintf(". Compared with round %d", r.Base)
	}
	if r.Rejected {
		s += ". Not kept"
	}
	if len(r.Changes) == 0 && r.N > 0 {
		s += ". Nothing measured changed"
	}
	return s + "."
}

// vmcShowPair is two rounds side by side, view by view, what changed between them boxed on the second
// and said in words under them.
func (l *VMCLedger) vmcShowPair(a, b int) (*image.RGBA, error) {
	ra, err := l.Round(a)
	if err != nil {
		return nil, err
	}
	rb, err := l.Round(b)
	if err != nil {
		return nil, err
	}
	var changes []VMCChange
	regions := map[string][]VMCRegion{}
	var note string
	if rb.Base == a {
		changes, regions = rb.Changes, rb.Regions
	} else {
		fa, _ := l.Facts(a)
		fb, _ := l.Facts(b)
		tmp, err := vmcTempDir("show")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(tmp)
		if changes, regions, err = vmcShowCompare(fa, fb, l.ViewsDir(a), l.ViewsDir(b), l.Rig, tmp); err != nil {
			note = "Couldn't compare them: " + err.Error()
		}
	}
	sheet := &vmcSheet{width: 2*vmcShowTile + 44}
	sheet.rows = append(sheet.rows, vmcSheetRow{head: vmcFontLine(fmt.Sprintf("Rounds %d and %d of %s", a, b, l.Rig.Subject))})
	var words []string
	words = append(words, fmt.Sprintf("Round %d%s", a, vmcShowRoundSays(ra)), fmt.Sprintf("Round %d%s", b, vmcShowRoundSays(rb)))
	for _, v := range l.Rig.Views {
		ta := vmcSheetTile{label: fmt.Sprintf("ROUND %d %s", a, v.Name)}
		tb := vmcSheetTile{label: fmt.Sprintf("ROUND %d %s", b, v.Name), regions: vmcChangedNames(regions[v.Name], changes)}
		if pic, err := vmcReadOver(l.ViewPath(a, v.Name, "clay")); err == nil {
			ta.pic = pic
		}
		if pic, err := vmcReadOver(l.ViewPath(b, v.Name, "clay")); err == nil {
			tb.pic = pic
		}
		sheet.rows = append(sheet.rows, vmcSheetRow{tiles: []vmcSheetTile{ta, tb}})
	}
	words = append(words, fmt.Sprintf("What changed from round %d to round %d, measured:", a, b))
	cmp := VMCRound{N: b, Base: a, Changes: changes, Regions: regions}
	lines := vmcBriefChangeLines(cmp, 20)
	if len(lines) == 0 {
		lines = []string{"nothing"}
	}
	for _, line := range lines {
		words = append(words, "  "+line)
	}
	if note != "" {
		words = append(words, note)
	}
	var text []string
	for _, w := range words {
		text = append(text, vmcWrap(vmcFontLine(w), 2, sheet.width-32)...)
	}
	sheet.rows = append(sheet.rows, vmcSheetRow{text: text})
	return sheet.draw(), nil
}

// vmcFontLine is a line of words as the font draws them (dates and the like are ASCII already).
func vmcFontLine(s string) string {
	return strings.ReplaceAll(s, "\n", " ")
}

// vmcSheetStamp is when a sheet's round was made, for a person (local time).
func vmcSheetStamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("Jan 2 2006, 15:04")
}
