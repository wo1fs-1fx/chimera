package main

// Which way up a finished model stands. A 3D tool that gave one on its head or on its side would have it put into a game
// that way: nothing looked at a model once it was made. Asked whether a model stands right, two models that see missed one
// in five that didn't, and one of them called every sixth good one tipped over (Dec 26 2026). Two other ways are better:
//
// Held against its drawing (heldUp). The tool made it from that picture, which shows it the right way up. Turned each of six
// ways and seen from all round, a model is most like its drawing the way it should stand: of 100 models with their
// drawings, 96, and none looked clearly more like it another way up. That takes a third of a second and no model.
//
// Shown its six positions side by side (waysSheet). A model that sees picks the one that's right: qwen3.8:27b in 79 of 82
// looks, Qwen 4 8-bit in 76, at a second or two each. It's asked again with them in another order, and only the same answer
// each time counts.
//
// Of the 162 models the 3D tools had made in the user's chats by then, every one stood right, so what matters most is that
// none of those is ever turned. That takes both, the drawing and a look. Where there's no drawing, or it doesn't tell, as with
// a crate, a look alone only leaves a word: three times in a row one had a roof's shachihoko the wrong way up, a fish that
// belongs on its head with its tail in the air.

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"log"
	"math"
	"math/rand"
	"os"
	"slices"
	"sync"
	"time"
)

// ups are the six ways a model can lie in its file, each as the turn that brings that side up: as it came, on its head, on
// one side and the other, forward and backward. Rows are the new axes.
var ups = [6][9]float64{
	{1, 0, 0, 0, 1, 0, 0, 0, 1},
	{-1, 0, 0, 0, -1, 0, 0, 0, 1},
	{0, 1, 0, -1, 0, 0, 0, 0, 1},
	{0, -1, 0, 1, 0, 0, 0, 0, 1},
	{1, 0, 0, 0, 0, 1, 0, -1, 0},
	{1, 0, 0, 0, 0, -1, 0, 1, 0},
}

// cameLying says how a model came that had to be turned that way.
func cameLying(way int) string {
	if way == 1 {
		return "upside down"
	}
	return "on its side"
}

// ---------- held against its drawing ----------

const (
	heldGrid   = 48    // a drawing and a model are held against each other in so many places across
	heldPoints = 14000 // the places of a model's skin that are looked at
	heldSafe   = 0.04  // as it came it's more like its drawing than any other way, by this much: it stands right
	heldBy     = 0.1   // another way it's more like it than any other by this much, and shares this much of its shape: it
	heldShape  = 0.6   // doesn't. None of 100 good models came near that, but a look has to agree all the same…
	heldAlone  = 0.75  // …or, with nothing that can look, more of its shape
)

// speck is a place on a model's skin, with its colour (0 to 1).
type speck struct {
	at     vec3
	colour [3]float32
}

// specks spreads places over a model's skin, more on bigger triangles.
func (m *drawnModel) specks(n int) []speck {
	sums := make([]float64, len(m.order)/3)
	all := 0.0
	for t := range sums {
		p, q, r := m.points[m.order[3*t]], m.points[m.order[3*t+1]], m.points[m.order[3*t+2]]
		c := cross3(sub3(q, p), sub3(r, p))
		if a := math.Sqrt(dot3(c, c)); a > 0 {
			all += a
		}
		sums[t] = all
	}
	if !(all > 0) || math.IsInf(all, 0) {
		return nil
	}
	rng := rand.New(rand.NewSource(1))
	out := make([]speck, n)
	for i := range out {
		t, _ := slices.BinarySearch(sums, rng.Float64()*all)
		t = min(t, len(sums)-1)
		u, v := rng.Float64(), rng.Float64()
		if u+v > 1 {
			u, v = 1-u, 1-v
		}
		p, q, r := m.points[m.order[3*t]], m.points[m.order[3*t+1]], m.points[m.order[3*t+2]]
		c := m.colourAt(t, u, v)
		for a := range 3 {
			out[i].at[a] = p[a] + u*(q[a]-p[a]) + v*(r[a]-p[a])
			out[i].colour[a] = float32(c[a] / 255)
		}
	}
	return out
}

// heldPicture is a drawing, or a model from one side, as they're held against each other: fitted into a square by the
// longer side, what's covered and in which colour.
type heldPicture struct {
	full   [heldGrid * heldGrid]bool
	colour [heldGrid * heldGrid][3]float32
	n      int
}

// cutDrawing is a drawing without its backdrop: as it is when it was cut out before, else cut here. ok is false when its
// backdrop isn't plain enough to tell what's the thing.
func cutDrawing(drawing []byte) (*image.NRGBA, bool) {
	src, _, err := image.Decode(bytes.NewReader(drawing))
	if err != nil {
		return nil, false
	}
	img, clear := toNRGBA(src), 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] < 128 {
			clear++
		}
	}
	if clear > len(img.Pix)/4/100 {
		return img, true
	}
	cut, err := cutAway(drawing, true)
	return cut.img, err == nil && cut.edge >= meshCutEdge
}

// drawnAs is a cut-out drawing as it's held against a model; ok is false when there's hardly anything on it.
func drawnAs(img *image.NRGBA) (h *heldPicture, ok bool) {
	b := img.Bounds()
	x0, y0, x1, y1 := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.NRGBAAt(x, y).A > 127 {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x+1), max(y1, y+1)
			}
		}
	}
	if max(x1-x0, y1-y0) < 16 {
		return nil, false
	}
	h = &heldPicture{}
	long := float64(max(x1-x0, y1-y0))
	each := long / heldGrid
	left, top := float64(x0+x1)/2-long/2, float64(y0+y1)/2-long/2
	for gy := range heldGrid {
		for gx := range heldGrid {
			var sum [3]float64
			hit := 0
			for j := range 4 {
				for i := range 4 {
					x, y := int(left+(float64(gx)+(float64(i)+0.5)/4)*each), int(top+(float64(gy)+(float64(j)+0.5)/4)*each)
					if !(image.Point{X: x, Y: y}).In(b) {
						continue
					}
					if c := img.NRGBAAt(x, y); c.A > 127 {
						hit++
						sum[0], sum[1], sum[2] = sum[0]+float64(c.R), sum[1]+float64(c.G), sum[2]+float64(c.B)
					}
				}
			}
			if hit > 8 {
				i := gy*heldGrid + gx
				h.full[i] = true
				h.n++
				for k := range 3 {
					h.colour[i][k] = float32(sum[k] / float64(hit) / 255)
				}
			}
		}
	}
	return h, h.n > 20
}

// seenFrom is a model's skin from one side, fitted the same way.
func (h *heldPicture) seenFrom(s []speck, v drawnView, deep *[heldGrid * heldGrid]float32) {
	right, up, toward := v.axes()
	a0, a1, b0, b1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for i := range s {
		a, b := dot3(s[i].at, right), dot3(s[i].at, up)
		a0, a1, b0, b1 = min(a0, a), max(a1, a), min(b0, b), max(b1, b)
	}
	each := max(a1-a0, b1-b0, 1e-9) / heldGrid
	left, top := (a0+a1)/2-each*heldGrid/2, (b0+b1)/2+each*heldGrid/2
	*h = heldPicture{}
	for i := range deep {
		deep[i] = float32(math.Inf(-1))
	}
	for i := range s {
		x := min(max(int((dot3(s[i].at, right)-left)/each), 0), heldGrid-1)
		y := min(max(int((top-dot3(s[i].at, up))/each), 0), heldGrid-1)
		k := y*heldGrid + x
		if z := float32(dot3(s[i].at, toward)); z > deep[k] {
			if !h.full[k] {
				h.full[k] = true
				h.n++
			}
			deep[k], h.colour[k] = z, s[i].colour
		}
	}
}

// likeness is how alike two of them are: the share of what either covers that both do, and more where the same places are
// light and dark on both, and of the same hues. A tool gets a thing's colours a little wrong all over, so how far apart they
// are says less than where they lie.
func likeness(a, b *heldPicture) (like, shape float64) {
	n := 0.0
	var sa, sb, saa, sbb, sab [3]float64
	tones := func(c [3]float32) [3]float64 { // how light, how red or green, how yellow or blue
		r, g, b := float64(c[0]), float64(c[1]), float64(c[2])
		return [3]float64{0.3*r + 0.59*g + 0.11*b, r - g, 0.5*(r+g) - b}
	}
	for i := range a.full {
		if !a.full[i] || !b.full[i] {
			continue
		}
		n++
		p, q := tones(a.colour[i]), tones(b.colour[i])
		for k := range 3 {
			sa[k] += p[k]
			sb[k] += q[k]
			saa[k] += p[k] * p[k]
			sbb[k] += q[k] * q[k]
			sab[k] += p[k] * q[k]
		}
	}
	if n < 20 {
		return 0, 0
	}
	together := func(k int) float64 { // how far one goes up and down with the other, -1 to 1; next to nothing for what's all of one tone
		v := (saa[k] - sa[k]*sa[k]/n) * (sbb[k] - sb[k]*sb[k]/n)
		return (sab[k] - sa[k]*sb[k]/n) / math.Sqrt(max(v, 0)+1e-6*n*n)
	}
	shape = n / (float64(a.n+b.n) - n)
	return shape + 0.2*together(0) + 0.15*(together(1)+together(2)), shape
}

// heldUp holds a model against its drawing, and says which way up it's most like it, and how much of its shape they share.
// The way is -1 when the drawing doesn't tell: the model isn't much like it, or is as much like it another way up. A drawing
// of something else tends to do that: a chair is as much like a cube on its left side as on its right.
func (m *drawnModel) heldUp(drawing *image.NRGBA) (way int, share float64) {
	return mostAlike(m.heldEach(drawing))
}

func mostAlike(best, shape [6]float64) (way int, share float64) {
	next := math.Inf(-1)
	for u := 1; u < len(ups); u++ {
		if best[u] > best[way] {
			way, next = u, best[way]
		} else {
			next = max(next, best[u])
		}
	}
	if by := best[way] - next; way == 0 && by >= heldSafe || by >= heldBy && shape[way] >= heldShape {
		return way, shape[way]
	}
	return -1, 0
}

// heldEach is how much a model is like its drawing each of the six ways up, from wherever it's most like it, and how much of
// its shape they share there.
func (m *drawnModel) heldEach(drawing *image.NRGBA) (best, shape [6]float64) {
	d, ok := drawnAs(drawing)
	s := m.specks(heldPoints)
	if !ok || len(s) == 0 {
		return
	}
	var wait sync.WaitGroup
	for u := range ups {
		wait.Add(1)
		go func() {
			defer wait.Done()
			defer unharmed("a model couldn't be held against its drawing")
			turned := make([]speck, len(s))
			for i := range s {
				turned[i] = speck{turn3(ups[u], s[i].at), s[i].colour}
			}
			best[u] = math.Inf(-1)
			var h heldPicture
			var deep [heldGrid * heldGrid]float32
			for _, above := range []float64{0, 12, 24, 36, 50} {
				for around := 0.0; around < 360; around += 15 {
					h.seenFrom(turned, drawnView{around, above}, &deep)
					like, same := likeness(d, &h)
					if like -= 0.05 * above / 60; like > best[u] { // most drawings are from a little above
						best[u], shape[u] = like, same
					}
				}
			}
		}()
	}
	wait.Wait()
	return
}

// ---------- its six positions, for a model that sees ----------

// hasUp says whether a thing has a right way up to speak of. A rod, a sword or a leaf hasn't: it can lie, stand or hang.
// Of 57 models a vision model was shown, it called two of the four that are long and thin wrong each time it was asked,
// and none of the others.
func (m *drawnModel) hasUp() bool {
	second, third := spread(m.specks(2000))
	return second >= 0.25 && third >= 0.14
}

// spread is how a model's skin lies about its own middle along its own three directions, whichever way it's turned: how far
// along the second and the third, each as a share of the longest.
func spread(s []speck) (second, third float64) {
	if len(s) == 0 {
		return 0, 0
	}
	var mid vec3
	for i := range s {
		for a := range 3 {
			mid[a] += s[i].at[a] / float64(len(s))
		}
	}
	var c [3][3]float64
	for i := range s {
		d := sub3(s[i].at, mid)
		for a := range 3 {
			for b := range 3 {
				c[a][b] += d[a] * d[b] / float64(len(s))
			}
		}
	}
	// the three eigenvalues of a symmetric matrix
	q := (c[0][0] + c[1][1] + c[2][2]) / 3
	p := 0.0
	for a := range 3 {
		c[a][a] -= q
		for b := range 3 {
			p += c[a][b] * c[a][b]
		}
	}
	if p = math.Sqrt(p / 6); p == 0 {
		return 1, 1
	}
	det := c[0][0]*(c[1][1]*c[2][2]-c[1][2]*c[2][1]) - c[0][1]*(c[1][0]*c[2][2]-c[1][2]*c[2][0]) + c[0][2]*(c[1][0]*c[2][1]-c[1][1]*c[2][0])
	turn := math.Acos(min(1, max(-1, det/(2*p*p*p)))) / 3
	first, last := q+2*p*math.Cos(turn), q+2*p*math.Cos(turn+2*math.Pi/3)
	return math.Sqrt(max(0, 3*q-first-last) / first), math.Sqrt(max(0, last) / first)
}

const wayTile = 340 // each position on the sheet

// waysSheet is a model in its six positions on one picture, three to a row, each with its letter: order says which way up
// (ups) stands at each place.
func (m *drawnModel) waysSheet(order []int) ([]byte, error) {
	all := image.NewNRGBA(image.Rect(0, 0, 3*wayTile, 2*wayTile))
	draw.Draw(all, all.Rect, image.White, image.Point{}, draw.Src)
	var wait sync.WaitGroup
	for i, u := range order {
		wait.Add(1)
		go func() {
			defer wait.Done()
			defer unharmed("a model couldn't be drawn")
			tile := m.turned(ups[u]).draw(drawnView{30, 14}, wayTile-6, wayTile-6, 0.8, 2, true)
			letter(tile, i, 8, 8, 5)
			at := image.Pt(i%3*wayTile+3, i/3*wayTile+3)
			draw.Draw(all, tile.Rect.Add(at), tile, image.Point{}, draw.Src)
		}()
	}
	wait.Wait()
	var out bytes.Buffer
	err := jpeg.Encode(&out, all, &jpeg.Options{Quality: 90})
	return out.Bytes(), err
}

// letters are A to F in 5 by 7 dots.
var letters = [6][7]uint8{
	{0b01110, 0b10001, 0b10001, 0b11111, 0b10001, 0b10001, 0b10001},
	{0b11110, 0b10001, 0b10001, 0b11110, 0b10001, 0b10001, 0b11110},
	{0b01110, 0b10001, 0b10000, 0b10000, 0b10000, 0b10001, 0b01110},
	{0b11110, 0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b11110},
	{0b11111, 0b10000, 0b10000, 0b11110, 0b10000, 0b10000, 0b11111},
	{0b11111, 0b10000, 0b10000, 0b11110, 0b10000, 0b10000, 0b10000},
}

// letter writes the n-th letter in black on white, dot points to a dot.
func letter(img *image.NRGBA, n, x, y, dot int) {
	draw.Draw(img, image.Rect(x, y, x+7*dot, y+9*dot), image.White, image.Point{}, draw.Src)
	for r, bits := range letters[n] {
		for c := range 5 {
			if bits>>(4-c)&1 == 1 {
				at := image.Pt(x+dot*(c+1), y+dot*(r+1))
				draw.Draw(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(dot, dot))}, image.Black, image.Point{}, draw.Src)
			}
		}
	}
}

// wayQuestion is what a model that sees is asked about that sheet.
var wayQuestion = pictureQuestion{system: "You look at pictures of one 3D model. Reply with JSON only.",
	ask:     "The picture shows the same 3D model in six positions, A to F, on a floor. In one of them it stands or lies the way such a thing normally does, right way up. In the others it was turned over, onto a side, its back or its front. Which one is right?",
	purpose: "Seeing which way up a 3D model stands", keep: "1m", wait: time.Minute,
	schema: json.RawMessage(`{"type":"object","properties":{"right":{"type":"string","enum":["A","B","C","D","E","F"]}},"required":["right"]}`)}

// whichWay has a model that sees pick a model's right position, asked anew with the positions in another order. As soon as
// it picks the one the model came in, that's that; another counts at once when the drawing says so too (drawn), else when
// it's picked three times in a row. ok is false when nothing could look.
func (m *drawnModel) whichWay(ctx context.Context, drawn int, ask func(ctx context.Context, sheet []byte) (place int, ok bool)) (way int, ok bool) {
	rng := rand.New(rand.NewSource(int64(len(m.order))))
	for i := range 3 {
		order := rng.Perm(len(ups))
		sheet, err := m.waysSheet(order)
		if err != nil {
			return 0, i > 0
		}
		place, ok := ask(ctx, sheet)
		if !ok || place < 0 || place >= len(order) {
			return 0, i > 0
		}
		u := order[place]
		if u == 0 || i > 0 && u != way {
			return 0, true
		}
		if way = u; way == drawn {
			return way, true
		}
	}
	return way, true
}

// askWay shows a sheet of positions to a model that sees, here or on another computer.
func (a *App) askWay(ctx context.Context, scope pluginScope, sheet []byte) (place int, ok bool) {
	ok = a.askOfPicture(ctx, scope, sheet, wayQuestion, func(reply, _ string) bool {
		var ans struct {
			Right string `json:"right"`
		}
		if !extractJSON(reply, &ans) || len(ans.Right) != 1 || ans.Right[0] < 'A' || ans.Right[0] > 'F' {
			return false
		}
		place = int(ans.Right[0] - 'A')
		return true
	})
	return place, ok
}

// ---------- turning it ----------

// turnedGLB is a GLB with its scene turned one of the ways up: a node more, which everything hangs from. One that can't be
// read here comes back as it is.
func turnedGLB(glb []byte, way int) []byte {
	if way <= 0 || way >= len(ups) || len(glb) < 28 || string(glb[:4]) != "glTF" || string(glb[16:20]) != "JSON" {
		return glb
	}
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	if n <= 0 || 20+n > len(glb) {
		return glb
	}
	var doc map[string]json.RawMessage
	var nodes []json.RawMessage
	var scenes []map[string]json.RawMessage
	first := 0
	if json.Unmarshal(glb[20:20+n], &doc) != nil || json.Unmarshal(doc["nodes"], &nodes) != nil || json.Unmarshal(doc["scenes"], &scenes) != nil {
		return glb
	}
	if s, has := doc["scene"]; has && json.Unmarshal(s, &first) != nil || first < 0 || first >= len(scenes) || scenes[first]["nodes"] == nil {
		return glb
	}
	t := ups[way] // its columns, as glTF stores a matrix
	m := [16]float64{t[0], t[3], t[6], 0, t[1], t[4], t[7], 0, t[2], t[5], t[8], 0, 0, 0, 0, 1}
	node, err := json.Marshal(map[string]any{"name": "turned", "matrix": m, "children": scenes[first]["nodes"]})
	if err != nil {
		return glb
	}
	scenes[first]["nodes"] = json.RawMessage(fmt.Sprintf("[%d]", len(nodes)))
	nodes = append(nodes, node)
	if doc["nodes"], err = json.Marshal(nodes); err != nil {
		return glb
	}
	if doc["scenes"], err = json.Marshal(scenes); err != nil {
		return glb
	}
	js, err := json.Marshal(doc)
	if err != nil {
		return glb
	}
	return withDoc(glb, js)
}

// standsRight is a model a 3D tool made, turned when it came the wrong way up. Its drawing alone can say that it stands
// right; that it doesn't takes a look as well (ask; nil: nothing can look), and a look alone turns nothing. note says what was
// done, or seen. Such a model is one thing of one piece; one with a skeleton stands as its bones do, and one of many parts was
// put together by a program that knows which way is up.
func standsRight(ctx context.Context, glb, drawing []byte, ask func(ctx context.Context, sheet []byte) (int, bool)) (out []byte, note string) {
	out = glb
	defer unharmed("which way up a model stands couldn't be seen")
	m, ok := readDrawn(glb)
	if !ok || m.skinned || m.things != 1 {
		return glb, ""
	}
	drawn, share := -1, 0.0
	if cut, ok := cutDrawing(drawing); ok {
		drawn, share = m.heldUp(cut)
	}
	if drawn == 0 {
		return glb, ""
	}
	way, looked := 0, false
	if ask != nil && m.hasUp() {
		way, looked = m.whichWay(ctx, drawn, ask)
	}
	if !looked && share >= heldAlone {
		way = drawn
	}
	switch {
	case way == 0:
		return glb, ""
	case way != drawn:
		log.Printf("assets: a look at a model says it may be %s", cameLying(way))
		return glb, "A look at it says it may be " + cameLying(way) + ": check before you turn it."
	}
	log.Printf("assets: a model came %s, so it's turned (by its drawing %d, looked at: %v)", cameLying(way), drawn, looked)
	return turnedGLB(glb, way), "It came " + cameLying(way) + ", so Chimera turned it."
}

// runCheckModelCLI is `chimera --check-model <file.glb> [--drawing <picture>]`: 0 when nothing's off, 1 when something is,
// 2 when the model can't be read here. It asks no model and changes no file.
func runCheckModelCLI(model, drawing string) int {
	glb, err := os.ReadFile(model)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	var pic []byte
	if drawing != "" {
		if pic, err = os.ReadFile(drawing); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	m, ok := readDrawn(glb)
	if !ok {
		fmt.Println("It can't be read here: no GLB, or one whose shapes are stored packed.")
		return 2
	}
	if m.skinned {
		if _, ok := readRig(glb); !ok {
			fmt.Println("It has a skeleton that can't be read here.")
			return 2
		}
		if off := rigTrouble(glb); off != "" {
			fmt.Println(off)
			return 1
		}
		fmt.Println("Nothing's off with its rig (told only for the skeletons and movements Chimera gives a character).")
		return 0
	}
	cut, ok := cutDrawing(pic)
	if m.things != 1 || !ok {
		fmt.Println("It has no skeleton. Which way up it stands is told by the picture it was made from, on a plain backdrop (--drawing).")
		return 0
	}
	switch way, _ := m.heldUp(cut); {
	case way < 0:
		fmt.Println("Its picture doesn't tell which way up it stands: Chimera would have a model that sees look at it.")
	case way > 0:
		fmt.Printf("It lies %s, by its picture.\n", cameLying(way))
		return 1
	default:
		fmt.Println("It stands the right way up, by its picture.")
	}
	return 0
}
