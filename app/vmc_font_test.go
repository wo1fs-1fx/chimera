package main

import (
	"image"
	"image/color"
	"testing"
)

func TestTheVMCFontHasEveryGlyphEachWithInkAndNoTwoAlike(t *testing.T) {
	want := []rune{'°', '×'}
	for r := rune(32); r < 127; r++ {
		want = append(want, r)
	}
	seen := map[[vmcGlyphH]uint8]rune{}
	for _, r := range want {
		g, ok := vmcGlyphs[r]
		if !ok {
			t.Errorf("no glyph for %q", r)
			continue
		}
		ink := 0
		for _, row := range g {
			if row>>vmcGlyphW != 0 {
				t.Errorf("%q is drawn wider than %d columns", r, vmcGlyphW)
			}
			for b := 0; b < vmcGlyphW; b++ {
				if row&(1<<b) != 0 {
					ink++
				}
			}
		}
		if r != ' ' && ink == 0 {
			t.Errorf("%q has no ink", r)
		}
		if o, ok := seen[g]; ok {
			t.Errorf("%q and %q are drawn the same", o, r)
		}
		seen[g] = r
	}
	if len(vmcGlyphs) != len(want) {
		t.Errorf("the font has %d glyphs, not %d", len(vmcGlyphs), len(want))
	}
	// Rows past the line are only the descenders'.
	for _, r := range "AZaz09°×" {
		if g := vmcGlyphs[r]; g[7] != 0 || g[8] != 0 {
			t.Errorf("%q reaches below the line", r)
		}
	}
	for _, r := range "gjpqy" {
		if g := vmcGlyphs[r]; g[7] == 0 && g[8] == 0 {
			t.Errorf("%q has no descender", r)
		}
	}
}

// vmcInkBounds are where dst's pixels differ from bg.
func vmcInkBounds(dst *image.RGBA, bg color.RGBA) image.Rectangle {
	var out image.Rectangle
	b := dst.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if dst.RGBAAt(x, y) != bg {
				out = out.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return out
}

func TestVMCTextDrawsAsWideAsItSays(t *testing.T) {
	bg := color.RGBA{10, 10, 10, 255}
	for _, tc := range []struct {
		s     string
		scale int
	}{{"ROUND 12", 3}, {"Boom_Body", 2}, {"R6 SETTLED", 2}, {"0.62 × 0.50 m, 180°", 1}, {"Two\nlines", 2}} {
		img := image.NewRGBA(image.Rect(0, 0, 400, 120))
		vmcFill(img, img.Bounds(), bg)
		w := vmcText(img, 5, 7, tc.s, tc.scale, color.White)
		if w != vmcTextWidth(tc.s, tc.scale) {
			t.Errorf("%q drew %d wide, vmcTextWidth says %d", tc.s, w, vmcTextWidth(tc.s, tc.scale))
		}
		ink := vmcInkBounds(img, bg)
		box := image.Rect(5, 7, 5+w, 7+vmcTextHeight(tc.s, tc.scale))
		if !ink.In(box) {
			t.Errorf("%q's ink %v is outside where it said it drew, %v", tc.s, ink, box)
		}
		// It starts where it was asked to and ends within its last glyph's cell.
		if ink.Min.X != 5 || ink.Max.X > 5+w || ink.Max.X < 5+w-(vmcCellW-1)*tc.scale {
			t.Errorf("%q's ink runs %d to %d, its width %d to %d", tc.s, ink.Min.X, ink.Max.X, 5, 5+w)
		}
		// Whole-number scales: ink comes in blocks of scale.
		if (ink.Dx()%tc.scale) != 0 || (ink.Dy()%tc.scale) != 0 {
			t.Errorf("%q at scale %d has ink %v", tc.s, tc.scale, ink)
		}
	}
	// What the font doesn't have is drawn as something near it, else '?'.
	if string(vmcFontText("“Cab” – é…")) != `"Cab" - ?...` {
		t.Errorf("stand-ins: %q", string(vmcFontText("“Cab” – é…")))
	}
}

func TestAVMCLabelIsTextOnAPlate(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 60))
	vmcFill(img, img.Bounds(), color.RGBA{250, 250, 250, 255}) // a light render: the plate makes it read
	r := vmcLabel(img, 10, 10, "Bucket", 2, vmcInk, vmcPlateDark, vmcBoxRed)
	if r.Size() != vmcLabelSize("Bucket", 2) {
		t.Errorf("the plate is %v, its size %v", r.Size(), vmcLabelSize("Bucket", 2))
	}
	mx, my := vmcLabelMargin(2)
	if got := img.RGBAAt(r.Min.X, r.Min.Y); got != vmcBoxRed {
		t.Errorf("the plate's rim is %v", got)
	}
	if got := img.RGBAAt(r.Min.X+mx-1, r.Min.Y+my+1); got != vmcPlateDark {
		t.Errorf("the margin is %v", got)
	}
	inks := 0
	for y := r.Min.Y + my; y < r.Max.Y-my; y++ {
		for x := r.Min.X + mx; x < r.Max.X-mx; x++ {
			if img.RGBAAt(x, y) == vmcInk {
				inks++
			}
		}
	}
	if inks == 0 {
		t.Error("the label has no text")
	}
	if got := img.RGBAAt(r.Max.X+2, r.Min.Y); got != (color.RGBA{250, 250, 250, 255}) {
		t.Errorf("the label drew past its plate: %v", got)
	}
}
