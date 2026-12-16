package main

// A small bitmap font of Chimera's own, for the labels the visual memory draws on its pictures (the
// brief's, the filmstrip's, chimera vmc show's): stdlib Go has no font, and a label must read the same
// on every computer. Each glyph is drawn here by hand on a 5 × 9 grid (7 rows above the line, 2 for
// descenders), in a cell 6 pixels wide and 10 tall (a column and a row of space), and drawn at whole
// scales, so it stays crisp: at scale 2 a letter is 12 × 20 pixels.
//
// It has printable ASCII and ° and ×. Anything else is drawn as a near ASCII stand-in (curly quotes as
// straight ones, a dash as -), or ? when there's none: the brief's words keep the exact names, a label
// only has to point at them.

import (
	"image"
	"image/color"
	"strings"
)

const (
	vmcGlyphW = 5  // ink columns
	vmcGlyphH = 9  // ink rows: 7 above the line, 2 below it
	vmcCellW  = 6  // a glyph's advance, with a column of space
	vmcCellH  = 10 // a line's height, with a row of space
)

// vmcGlyphRows are the glyphs as rows of '#' (ink) and '.', top first; rows not given are empty.
var vmcGlyphRows = map[rune]string{
	' ':  ".....",
	'!':  "..#..|..#..|..#..|..#..|..#..|.....|..#..",
	'"':  ".#.#.|.#.#.|.#.#.",
	'#':  ".#.#.|.#.#.|#####|.#.#.|#####|.#.#.|.#.#.",
	'$':  "..#..|.####|#.#..|.###.|..#.#|####.|..#..",
	'%':  "##...|##..#|...#.|..#..|.#...|#..##|...##",
	'&':  ".##..|#..#.|#.#..|.#...|#.#.#|#..#.|.##.#",
	'\'': "..#..|..#..|..#..",
	'(':  "...#.|..#..|.#...|.#...|.#...|..#..|...#.",
	')':  ".#...|..#..|...#.|...#.|...#.|..#..|.#...",
	'*':  ".....|..#..|#.#.#|.###.|#.#.#|..#..",
	'+':  ".....|..#..|..#..|#####|..#..|..#..",
	',':  ".....|.....|.....|.....|.....|.##..|.##..|..#..|.#...",
	'-':  ".....|.....|.....|#####",
	'.':  ".....|.....|.....|.....|.....|.##..|.##..",
	'/':  ".....|....#|...#.|..#..|.#...|#....",
	'0':  ".###.|#...#|#..##|#.#.#|##..#|#...#|.###.",
	'1':  "..#..|.##..|..#..|..#..|..#..|..#..|.###.",
	'2':  ".###.|#...#|....#|...#.|..#..|.#...|#####",
	'3':  "#####|...#.|..#..|...#.|....#|#...#|.###.",
	'4':  "...#.|..##.|.#.#.|#..#.|#####|...#.|...#.",
	'5':  "#####|#....|####.|....#|....#|#...#|.###.",
	'6':  "..##.|.#...|#....|####.|#...#|#...#|.###.",
	'7':  "#####|....#|...#.|..#..|.#...|.#...|.#...",
	'8':  ".###.|#...#|#...#|.###.|#...#|#...#|.###.",
	'9':  ".###.|#...#|#...#|.####|....#|...#.|.##..",
	':':  ".....|.##..|.##..|.....|.##..|.##..",
	';':  ".....|.##..|.##..|.....|.##..|.##..|..#..|.#...",
	'<':  "...#.|..#..|.#...|#....|.#...|..#..|...#.",
	'=':  ".....|.....|#####|.....|#####",
	'>':  ".#...|..#..|...#.|....#|...#.|..#..|.#...",
	'?':  ".###.|#...#|....#|...#.|..#..|.....|..#..",
	'@':  ".###.|#...#|#.###|#.#.#|#.###|#....|.###.",
	'A':  ".###.|#...#|#...#|#####|#...#|#...#|#...#",
	'B':  "####.|#...#|#...#|####.|#...#|#...#|####.",
	'C':  ".###.|#...#|#....|#....|#....|#...#|.###.",
	'D':  "###..|#..#.|#...#|#...#|#...#|#..#.|###..",
	'E':  "#####|#....|#....|####.|#....|#....|#####",
	'F':  "#####|#....|#....|####.|#....|#....|#....",
	'G':  ".###.|#...#|#....|#.###|#...#|#...#|.####",
	'H':  "#...#|#...#|#...#|#####|#...#|#...#|#...#",
	'I':  ".###.|..#..|..#..|..#..|..#..|..#..|.###.",
	'J':  "..###|...#.|...#.|...#.|...#.|#..#.|.##..",
	'K':  "#...#|#..#.|#.#..|##...|#.#..|#..#.|#...#",
	'L':  "#....|#....|#....|#....|#....|#....|#####",
	'M':  "#...#|##.##|#.#.#|#.#.#|#...#|#...#|#...#",
	'N':  "#...#|#...#|##..#|#.#.#|#..##|#...#|#...#",
	'O':  ".###.|#...#|#...#|#...#|#...#|#...#|.###.",
	'P':  "####.|#...#|#...#|####.|#....|#....|#....",
	'Q':  ".###.|#...#|#...#|#...#|#.#.#|#..#.|.##.#",
	'R':  "####.|#...#|#...#|####.|#.#..|#..#.|#...#",
	'S':  ".####|#....|#....|.###.|....#|....#|####.",
	'T':  "#####|..#..|..#..|..#..|..#..|..#..|..#..",
	'U':  "#...#|#...#|#...#|#...#|#...#|#...#|.###.",
	'V':  "#...#|#...#|#...#|#...#|#...#|.#.#.|..#..",
	'W':  "#...#|#...#|#...#|#.#.#|#.#.#|#.#.#|.#.#.",
	'X':  "#...#|#...#|.#.#.|..#..|.#.#.|#...#|#...#",
	'Y':  "#...#|#...#|.#.#.|..#..|..#..|..#..|..#..",
	'Z':  "#####|....#|...#.|..#..|.#...|#....|#####",
	'[':  ".###.|.#...|.#...|.#...|.#...|.#...|.###.",
	'\\': ".....|#....|.#...|..#..|...#.|....#",
	']':  ".###.|...#.|...#.|...#.|...#.|...#.|.###.",
	'^':  "..#..|.#.#.|#...#",
	'_':  ".....|.....|.....|.....|.....|.....|.....|#####",
	'`':  ".#...|..#..|...#.",
	'a':  ".....|.....|.###.|....#|.####|#...#|.####",
	'b':  "#....|#....|#.##.|##..#|#...#|#...#|####.",
	'c':  ".....|.....|.###.|#....|#....|#...#|.###.",
	'd':  "....#|....#|.##.#|#..##|#...#|#...#|.####",
	'e':  ".....|.....|.###.|#...#|#####|#....|.###.",
	'f':  "..##.|.#..#|.#...|###..|.#...|.#...|.#...",
	'g':  ".....|.....|.####|#...#|#...#|#...#|.####|....#|.###.",
	'h':  "#....|#....|#.##.|##..#|#...#|#...#|#...#",
	'i':  "..#..|.....|.##..|..#..|..#..|..#..|.###.",
	'j':  "...#.|.....|..##.|...#.|...#.|...#.|...#.|#..#.|.##..",
	'k':  "#....|#....|#..#.|#.#..|##...|#.#..|#..#.",
	'l':  ".##..|..#..|..#..|..#..|..#..|..#..|.###.",
	'm':  ".....|.....|##.#.|#.#.#|#.#.#|#.#.#|#.#.#",
	'n':  ".....|.....|#.##.|##..#|#...#|#...#|#...#",
	'o':  ".....|.....|.###.|#...#|#...#|#...#|.###.",
	'p':  ".....|.....|####.|#...#|#...#|#...#|####.|#....|#....",
	'q':  ".....|.....|.####|#...#|#...#|#...#|.####|....#|....#",
	'r':  ".....|.....|#.##.|##..#|#....|#....|#....",
	's':  ".....|.....|.####|#....|.###.|....#|####.",
	't':  ".#...|.#...|###..|.#...|.#...|.#..#|..##.",
	'u':  ".....|.....|#...#|#...#|#...#|#..##|.##.#",
	'v':  ".....|.....|#...#|#...#|#...#|.#.#.|..#..",
	'w':  ".....|.....|#...#|#...#|#.#.#|#.#.#|.#.#.",
	'x':  ".....|.....|#...#|.#.#.|..#..|.#.#.|#...#",
	'y':  ".....|.....|#...#|#...#|#...#|#...#|.####|....#|.###.",
	'z':  ".....|.....|#####|...#.|..#..|.#...|#####",
	'{':  "...##|..#..|..#..|.#...|..#..|..#..|...##",
	'|':  "..#..|..#..|..#..|..#..|..#..|..#..|..#..|..#..|..#..",
	'}':  "##...|..#..|..#..|...#.|..#..|..#..|##...",
	'~':  ".....|.....|.#...|#.#.#|...#.",
	'°':  ".##..|#..#.|#..#.|.##..",
	'×':  ".....|.....|.....|.#.#.|..#..|.#.#.",
}

// vmcGlyphs are vmcGlyphRows as bits: a row's columns are bits 4 (left) to 0 (right).
var vmcGlyphs = func() map[rune][vmcGlyphH]uint8 {
	out := make(map[rune][vmcGlyphH]uint8, len(vmcGlyphRows))
	for r, rows := range vmcGlyphRows {
		var g [vmcGlyphH]uint8
		for i, row := range strings.Split(rows, "|") {
			for j, c := range row {
				if c == '#' {
					g[i] |= 1 << (vmcGlyphW - 1 - j)
				}
			}
		}
		out[r] = g
	}
	return out
}()

// vmcFontRune is the glyph r is drawn with: itself, an ASCII stand-in, or '?'.
func vmcFontRune(r rune) rune {
	if _, ok := vmcGlyphs[r]; ok {
		return r
	}
	switch r {
	case '‘', '’', '‚', '′':
		return '\''
	case '“', '”', '„', '″':
		return '"'
	case '–', '—', '−', '‐':
		return '-'
	case '·', '•':
		return '.'
	case '\t', ' ':
		return ' '
	}
	return '?'
}

// vmcFontText is s as the font draws it, rune by rune ("…" as three dots).
func vmcFontText(s string) []rune {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == '…' {
			out = append(out, '.', '.', '.')
			continue
		}
		out = append(out, vmcFontRune(r))
	}
	return out
}

// vmcTextWidth is how wide s is drawn at scale (its widest line, without the space after its last
// glyph).
func vmcTextWidth(s string, scale int) int {
	scale = max(1, scale)
	w := 0
	for _, line := range strings.Split(s, "\n") {
		if n := len(vmcFontText(line)); n > 0 {
			w = max(w, (n*vmcCellW-1)*scale)
		}
	}
	return w
}

// vmcTextHeight is how tall s is drawn at scale: its lines, the last without its space below.
func vmcTextHeight(s string, scale int) int {
	scale = max(1, scale)
	return (strings.Count(s, "\n")+1)*vmcCellH*scale - scale
}

// vmcText draws s on dst with its top left at (x, y), each glyph pixel a scale × scale block of c, and
// gives the width drawn (vmcTextWidth). A "\n" starts a line below.
func vmcText(dst *image.RGBA, x, y int, s string, scale int, c color.Color) int {
	scale = max(1, scale)
	cr, cg, cb, ca := c.RGBA()
	b := dst.Bounds()
	for li, line := range strings.Split(s, "\n") {
		ly := y + li*vmcCellH*scale
		for i, r := range vmcFontText(line) {
			g := vmcGlyphs[r]
			gx := x + i*vmcCellW*scale
			for row := 0; row < vmcGlyphH; row++ {
				bits := g[row]
				if bits == 0 {
					continue
				}
				for col := 0; col < vmcGlyphW; col++ {
					if bits&(1<<(vmcGlyphW-1-col)) == 0 {
						continue
					}
					block := image.Rect(gx+col*scale, ly+row*scale, gx+(col+1)*scale, ly+(row+1)*scale).Intersect(b)
					vmcBlend(dst, block, cr, cg, cb, ca)
				}
			}
		}
	}
	return vmcTextWidth(s, scale)
}

// vmcBlend lays a colour (alpha-premultiplied, 16 bits a channel, as color.Color gives it) over r.
func vmcBlend(dst *image.RGBA, r image.Rectangle, cr, cg, cb, ca uint32) {
	r = r.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		i := dst.PixOffset(r.Min.X, y)
		for x := r.Min.X; x < r.Max.X; x, i = x+1, i+4 {
			p := dst.Pix[i : i+4 : i+4]
			if ca == 0xffff {
				p[0], p[1], p[2], p[3] = uint8(cr>>8), uint8(cg>>8), uint8(cb>>8), 255
				continue
			}
			keep := 0xffff - ca
			p[0] = uint8((uint32(p[0])*0x101*keep/0xffff + cr) >> 8)
			p[1] = uint8((uint32(p[1])*0x101*keep/0xffff + cg) >> 8)
			p[2] = uint8((uint32(p[2])*0x101*keep/0xffff + cb) >> 8)
			p[3] = uint8((uint32(p[3])*0x101*keep/0xffff + ca) >> 8)
		}
	}
}

// vmcFill fills r with c.
func vmcFill(dst *image.RGBA, r image.Rectangle, c color.Color) {
	cr, cg, cb, ca := c.RGBA()
	vmcBlend(dst, r, cr, cg, cb, ca)
}

// vmcLabelMargin is the room round a label's text on its plate, at scale.
func vmcLabelMargin(scale int) (mx, my int) {
	return 3 * max(1, scale), 2 * max(1, scale)
}

// vmcLabelSize is the size of the plate vmcLabel draws for s at scale.
func vmcLabelSize(s string, scale int) image.Point {
	mx, my := vmcLabelMargin(scale)
	return image.Pt(vmcTextWidth(s, scale)+2*mx, vmcTextHeight(s, scale)+2*my)
}

// vmcLabel draws s as a label with the plate's top left at (x, y): the text in fg on a plate of bg with
// a margin round it, so it reads on any picture under it; edge, when it isn't nil, rims the plate
// (scale pixels wide). It gives the plate's rectangle.
func vmcLabel(dst *image.RGBA, x, y int, s string, scale int, fg, bg, edge color.Color) image.Rectangle {
	size := vmcLabelSize(s, scale)
	r := image.Rect(x, y, x+size.X, y+size.Y)
	vmcFill(dst, r, bg)
	if edge != nil {
		t := max(1, scale)
		vmcFill(dst, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+t), edge)
		vmcFill(dst, image.Rect(r.Min.X, r.Max.Y-t, r.Max.X, r.Max.Y), edge)
		vmcFill(dst, image.Rect(r.Min.X, r.Min.Y, r.Min.X+t, r.Max.Y), edge)
		vmcFill(dst, image.Rect(r.Max.X-t, r.Min.Y, r.Max.X, r.Max.Y), edge)
	}
	mx, my := vmcLabelMargin(scale)
	vmcText(dst, x+mx, y+my, s, scale, fg)
	return r
}
