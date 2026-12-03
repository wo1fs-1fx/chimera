package main

// A QR code encoder, for the link a phone opens to pair with Chimera (phone.go): byte
// mode, error correction M or better if it fits the same size, the smallest version that
// holds the text, and the mask with the lowest penalty. It follows ISO/IEC 18004 the way
// Project Nayuki's reference encoder lays it out; qr_test.go reads the codes back with
// macOS's own QR reader.

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"strings"
)

// Error correction levels, by how much of the code can be lost: L 7%, M 15%, Q 25%, H 30%.
const (
	qrL = iota
	qrM
	qrQ
	qrH
)

// qrBoost raises the level when the text fits the same size anyway (tests turn it off to
// try each level's tables).
var qrBoost = true

// qrFormatBits are the levels' two bits in the format information.
var qrFormatBits = [4]int{1, 0, 3, 2}

// Error correction codewords per block, and blocks, by level and version (index 0 unused).
var qrECCPerBlock = [4][41]int{
	{-1, 7, 10, 15, 20, 26, 18, 20, 24, 30, 18, 20, 24, 26, 30, 22, 24, 28, 30, 28, 28, 28, 28, 30, 30, 26, 28, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30},
	{-1, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26, 26, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28},
	{-1, 13, 22, 18, 26, 18, 24, 18, 22, 20, 24, 28, 26, 24, 20, 30, 24, 28, 28, 26, 30, 28, 30, 30, 30, 30, 28, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30},
	{-1, 17, 28, 22, 16, 22, 28, 26, 26, 24, 28, 24, 28, 22, 24, 24, 30, 28, 28, 26, 28, 30, 24, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30},
}
var qrBlocks = [4][41]int{
	{-1, 1, 1, 1, 1, 1, 2, 2, 2, 2, 4, 4, 4, 4, 4, 6, 6, 6, 6, 7, 8, 8, 9, 9, 10, 12, 12, 12, 13, 14, 15, 16, 17, 18, 19, 19, 20, 21, 22, 24, 25},
	{-1, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16, 17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33, 35, 37, 38, 40, 43, 45, 47, 49},
	{-1, 1, 1, 2, 2, 4, 4, 6, 6, 8, 8, 8, 10, 12, 16, 12, 17, 16, 18, 21, 20, 23, 23, 25, 27, 29, 34, 34, 35, 38, 40, 43, 45, 48, 51, 53, 56, 59, 62, 65, 68},
	{-1, 1, 1, 2, 4, 4, 4, 5, 6, 8, 8, 11, 11, 16, 16, 18, 16, 19, 21, 25, 25, 25, 34, 30, 32, 35, 37, 40, 42, 45, 48, 51, 54, 57, 60, 63, 66, 70, 74, 77, 81},
}

// qrCode is a finished code: Modules[y][x] true where it's dark.
type qrCode struct {
	Version int
	Level   int
	Mask    int
	Size    int
	Modules [][]bool
	isFunc  [][]bool
}

// qrRawModules is how many modules of a version carry data and error correction.
func qrRawModules(ver int) int {
	n := (16*ver+128)*ver + 64
	if ver >= 2 {
		align := ver/7 + 2
		n -= (25*align-10)*align - 55
		if ver >= 7 {
			n -= 36
		}
	}
	return n
}

// qrDataCodewords is how many 8-bit codewords of data a version and level hold.
func qrDataCodewords(ver, level int) int {
	return qrRawModules(ver)/8 - qrECCPerBlock[level][ver]*qrBlocks[level][ver]
}

// qrEncode makes the code for text with at least the given level.
func qrEncode(text string, minLevel int) (*qrCode, error) {
	data := []byte(text)
	bitsFor := func(ver int) int {
		count := 8
		if ver >= 10 {
			count = 16
		}
		return 4 + count + 8*len(data)
	}
	ver := 0
	for v := 1; v <= 40; v++ {
		if bitsFor(v) <= qrDataCodewords(v, minLevel)*8 {
			ver = v
			break
		}
	}
	if ver == 0 {
		return nil, errors.New("too long for a QR code")
	}
	level := minLevel
	for _, l := range []int{qrM, qrQ, qrH} { // better error correction when it fits the same size
		if qrBoost && l > level && bitsFor(ver) <= qrDataCodewords(ver, l)*8 {
			level = l
		}
	}

	// The bits: byte mode, the count, the bytes, a terminator, then padding.
	var bits []bool
	put := func(v, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, (v>>uint(i))&1 == 1)
		}
	}
	put(4, 4)
	if ver >= 10 {
		put(len(data), 16)
	} else {
		put(len(data), 8)
	}
	for _, b := range data {
		put(int(b), 8)
	}
	capBits := qrDataCodewords(ver, level) * 8
	for i := 0; i < 4 && len(bits) < capBits; i++ {
		bits = append(bits, false)
	}
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	for pad := 0xEC; len(bits) < capBits; pad ^= 0xEC ^ 0x11 {
		put(pad, 8)
	}
	codewords := make([]byte, len(bits)/8)
	for i, b := range bits {
		if b {
			codewords[i>>3] |= 1 << uint(7-i&7)
		}
	}

	q := &qrCode{Version: ver, Level: level, Size: ver*4 + 17}
	q.Modules = make([][]bool, q.Size)
	q.isFunc = make([][]bool, q.Size)
	for y := range q.Modules {
		q.Modules[y] = make([]bool, q.Size)
		q.isFunc[y] = make([]bool, q.Size)
	}
	q.drawFunctionPatterns()
	q.drawCodewords(q.withECC(codewords))

	best, bestScore := 0, -1
	for m := 0; m < 8; m++ {
		q.applyMask(m)
		q.drawFormatBits(m)
		if s := q.penalty(); bestScore < 0 || s < bestScore {
			best, bestScore = m, s
		}
		q.applyMask(m) // XOR again undoes it
	}
	q.Mask = best
	q.applyMask(best)
	q.drawFormatBits(best)
	q.isFunc = nil
	return q, nil
}

func (q *qrCode) set(x, y int, dark bool) {
	q.Modules[y][x] = dark
	q.isFunc[y][x] = true
}

func (q *qrCode) drawFunctionPatterns() {
	for i := 0; i < q.Size; i++ { // timing patterns
		q.set(6, i, i%2 == 0)
		q.set(i, 6, i%2 == 0)
	}
	q.drawFinder(3, 3)
	q.drawFinder(q.Size-4, 3)
	q.drawFinder(3, q.Size-4)
	pos := qrAlignPositions(q.Version)
	n := len(pos)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if (i == 0 && j == 0) || (i == 0 && j == n-1) || (i == n-1 && j == 0) {
				continue // where the finders are
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					q.set(pos[i]+dx, pos[j]+dy, max(absInt(dx), absInt(dy)) != 1)
				}
			}
		}
	}
	q.drawFormatBits(0) // reserves its modules; the real bits come after the mask
	if q.Version >= 7 {
		rem := q.Version
		for i := 0; i < 12; i++ {
			rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
		}
		bits := q.Version<<12 | rem
		for i := 0; i < 18; i++ {
			dark := (bits>>uint(i))&1 == 1
			a, b := q.Size-11+i%3, i/3
			q.set(a, b, dark)
			q.set(b, a, dark)
		}
	}
}

func (q *qrCode) drawFinder(x, y int) {
	for dy := -4; dy <= 4; dy++ {
		for dx := -4; dx <= 4; dx++ {
			xx, yy := x+dx, y+dy
			if xx < 0 || yy < 0 || xx >= q.Size || yy >= q.Size {
				continue
			}
			d := max(absInt(dx), absInt(dy))
			q.set(xx, yy, d != 2 && d != 4)
		}
	}
}

func (q *qrCode) drawFormatBits(mask int) {
	data := qrFormatBits[q.Level]<<3 | mask
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return (bits>>uint(i))&1 == 1 }
	for i := 0; i <= 5; i++ {
		q.set(8, i, bit(i))
	}
	q.set(8, 7, bit(6))
	q.set(8, 8, bit(7))
	q.set(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		q.set(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		q.set(q.Size-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		q.set(8, q.Size-15+i, bit(i))
	}
	q.set(8, q.Size-8, true) // always dark
}

// qrAlignPositions are the centres of a version's alignment patterns, on both axes.
func qrAlignPositions(ver int) []int {
	if ver == 1 {
		return nil
	}
	n := ver/7 + 2
	step := (ver*8 + n*3 + 5) / (n*4 - 4) * 2
	out := make([]int, n)
	out[0] = 6
	for i, pos := n-1, ver*4+17-7; i >= 1; i, pos = i-1, pos-step {
		out[i] = pos
	}
	return out
}

// withECC splits the data into blocks, adds each block's Reed-Solomon codewords and
// interleaves them.
func (q *qrCode) withECC(data []byte) []byte {
	nBlocks := qrBlocks[q.Level][q.Version]
	eccLen := qrECCPerBlock[q.Level][q.Version]
	raw := qrRawModules(q.Version) / 8
	nShort := nBlocks - raw%nBlocks
	shortLen := raw / nBlocks
	div := rsDivisor(eccLen)
	blocks := make([][]byte, 0, nBlocks)
	k := 0
	for i := 0; i < nBlocks; i++ {
		n := shortLen - eccLen
		if i >= nShort {
			n++
		}
		dat := data[k : k+n]
		k += n
		b := make([]byte, shortLen+1) // a short block's byte at index n is padding, skipped below
		copy(b, dat)
		copy(b[len(b)-eccLen:], rsRemainder(dat, div))
		blocks = append(blocks, b)
	}
	out := make([]byte, 0, raw)
	for i := 0; i < shortLen+1; i++ {
		for j, b := range blocks {
			if i != shortLen-eccLen || j >= nShort {
				out = append(out, b[i])
			}
		}
	}
	return out
}

func rsDivisor(degree int) []byte {
	out := make([]byte, degree)
	out[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := range out {
			out[j] = rsMul(out[j], root)
			if j+1 < len(out) {
				out[j] ^= out[j+1]
			}
		}
		root = rsMul(root, 2)
	}
	return out
}

func rsRemainder(data, div []byte) []byte {
	out := make([]byte, len(div))
	for _, b := range data {
		f := b ^ out[0]
		copy(out, out[1:])
		out[len(out)-1] = 0
		for i := range out {
			out[i] ^= rsMul(div[i], f)
		}
	}
	return out
}

// rsMul multiplies in GF(2^8) modulo x^8 + x^4 + x^3 + x^2 + 1.
func rsMul(x, y byte) byte {
	z := 0
	for i := 7; i >= 0; i-- {
		z = (z << 1) ^ ((z >> 7) * 0x11D)
		z ^= int((y>>uint(i))&1) * int(x)
	}
	return byte(z)
}

// drawCodewords lays the bits in the zigzag from the bottom right, two columns at a time.
func (q *qrCode) drawCodewords(data []byte) {
	i := 0
	for right := q.Size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5 // the vertical timing pattern
		}
		for vert := 0; vert < q.Size; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				y := vert
				if (right+1)&2 == 0 {
					y = q.Size - 1 - vert // going up
				}
				if !q.isFunc[y][x] && i < len(data)*8 {
					q.Modules[y][x] = (data[i>>3]>>uint(7-i&7))&1 == 1
					i++
				}
			}
		}
	}
}

func (q *qrCode) applyMask(m int) {
	for y := 0; y < q.Size; y++ {
		for x := 0; x < q.Size; x++ {
			var flip bool
			switch m {
			case 0:
				flip = (x+y)%2 == 0
			case 1:
				flip = y%2 == 0
			case 2:
				flip = x%3 == 0
			case 3:
				flip = (x+y)%3 == 0
			case 4:
				flip = (x/3+y/2)%2 == 0
			case 5:
				flip = x*y%2+x*y%3 == 0
			case 6:
				flip = (x*y%2+x*y%3)%2 == 0
			case 7:
				flip = ((x+y)%2+x*y%3)%2 == 0
			}
			if flip && !q.isFunc[y][x] {
				q.Modules[y][x] = !q.Modules[y][x]
			}
		}
	}
}

// penalty scores how hard the code is to read: long runs, 2×2 blocks, things that look
// like finders, and too much dark or light.
func (q *qrCode) penalty() int {
	n := q.Size
	score := 0
	line := func(get func(i int) bool) {
		run, color := 0, false
		var hist [7]int
		add := func(length int) {
			if hist[0] == 0 {
				length += n // the light border before the first run
			}
			copy(hist[1:], hist[:6])
			hist[0] = length
		}
		count := func() int {
			r := hist[1]
			core := r > 0 && hist[2] == r && hist[3] == r*3 && hist[4] == r && hist[5] == r
			c := 0
			if core && hist[0] >= r*4 && hist[6] >= r {
				c++
			}
			if core && hist[6] >= r*4 && hist[0] >= r {
				c++
			}
			return c
		}
		for i := 0; i < n; i++ {
			if get(i) == color {
				run++
				if run == 5 {
					score += 3
				} else if run > 5 {
					score++
				}
				continue
			}
			add(run)
			if !color {
				score += count() * 40
			}
			color, run = get(i), 1
		}
		if color {
			add(run)
			run = 0
		}
		add(run + n) // the light border after the last run
		score += count() * 40
	}
	for y := 0; y < n; y++ {
		line(func(i int) bool { return q.Modules[y][i] })
	}
	for x := 0; x < n; x++ {
		line(func(i int) bool { return q.Modules[i][x] })
	}
	dark := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			c := q.Modules[y][x]
			if c {
				dark++
			}
			if x < n-1 && y < n-1 && c == q.Modules[y][x+1] && c == q.Modules[y+1][x] && c == q.Modules[y+1][x+1] {
				score += 3
			}
		}
	}
	total := n * n
	k := (absInt(dark*20-total*10)+total-1)/total - 1
	return score + k*10
}

// qrSVG draws text as a QR code with its quiet zone, dark on white, as an SVG that
// scales to whatever box it's put in.
func qrSVG(text string) (string, error) {
	q, err := qrEncode(text, qrM)
	if err != nil {
		return "", err
	}
	const quiet = 4
	w := q.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="QR code">`, w, w)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, w, w)
	for y := 0; y < q.Size; y++ {
		for x := 0; x < q.Size; {
			if !q.Modules[y][x] {
				x++
				continue
			}
			start := x
			for x < q.Size && q.Modules[y][x] {
				x++
			}
			fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", start+quiet, y+quiet, x-start, x-start)
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}

// image draws the code at scale pixels a module, with its quiet zone (for tests).
func (q *qrCode) image(scale int) *image.Gray {
	const quiet = 4
	w := (q.Size + 2*quiet) * scale
	img := image.NewGray(image.Rect(0, 0, w, w))
	for y := 0; y < w; y++ {
		for x := 0; x < w; x++ {
			mx, my := x/scale-quiet, y/scale-quiet
			c := color.Gray{Y: 255}
			if mx >= 0 && my >= 0 && mx < q.Size && my < q.Size && q.Modules[my][mx] {
				c = color.Gray{Y: 0}
			}
			img.SetGray(x, y, c)
		}
	}
	return img
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
