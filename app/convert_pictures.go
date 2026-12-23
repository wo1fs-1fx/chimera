package main

// Pictures for convert_file: another format or width, an icon, a PDF of several with a page each, a GIF. A Mac's sips
// does what it can as it is, which keeps when and where a photo was taken with it; what it can't (turning a photo
// upright for a format that can't say it's turned, putting a see-through picture on white) is done in Go. WebP is
// written, and an SVG drawn, by the hidden Chrome.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	jpegGood    = 90
	gifWide     = 480  // a GIF from a video, unless a width is given
	gifFrames   = 150  // and the most pictures in it
	pdfPicWide  = 3000 // a picture in a PDF of several
	sRGBProfile = "/System/Library/ColorSync/Profiles/sRGB Profile.icc"
)

var sipsFormat = map[string]string{".jpg": "jpeg", ".png": "png", ".heic": "heic", ".tiff": "tiff", ".bmp": "bmp", ".avif": "avif", ".gif": "gif"}

// picture makes one picture from another.
func (c *converting) picture() (string, error) {
	s := &c.src[0]
	if c.from > 0 || c.till > 0 {
		c.note("keep_from and keep_to are for sound, video and a PDF's pages, so they did nothing")
	}
	out := c.made(c.ext)
	if s.x.Frames > 1 && c.ext == ".gif" && s.x.Format == "GIF" {
		return out, c.smallerGIF(out)
	}
	if s.x.Frames > 1 {
		c.note("It moves, and the new one is its first picture: .gif keeps it moving")
	}
	turned := c.turnedBy(0)
	w, h := s.x.Width, s.x.Height
	if turned >= 5 && s.x.Format != "JPEG" { // it lies on its side in the file; a JPEG's are as it's seen
		w, h = h, w
	}
	if w > 0 && s.x.Format != "SVG" { // that one is drawn as big as Chrome goes
		most := float64(pictureMost)
		if c.width > 0 && c.ext == ".webp" && !canUse("ffmpeg") {
			most = describePixMax // the most Chrome draws
		}
		if _, err := highAt(w, h, firstOver(c.width, w), most, c.ext); err != nil {
			return "", err
		}
	}
	// As it is, by the Mac's own tool: nothing to draw, turn or fill in.
	if f := sipsFormat[c.ext]; f != "" && canUse("sips") && s.x.Format != "SVG" && (turned < 2 || c.ext == ".jpg" || c.ext == ".heic" || c.ext == ".tiff") && !(c.ext == ".jpg" && c.seeThrough(0)) {
		args := []string{"-s", "format", f}
		if c.ext == ".jpg" {
			args = append(args, "-s", "formatOptions", fmt.Sprint(jpegGood))
		}
		if c.width > 0 {
			side := "--resampleWidth"
			if turned >= 5 { // it lies on its side in the file
				side = "--resampleHeight"
			}
			args = append(args, side, fmt.Sprint(c.width))
			c.sizeNote(w)
		} else if c.ext == s.ext {
			return "", errors.New("nothing about it would change: give a width for a smaller one, or another ending")
		}
		in, err := c.in(0)
		if err != nil {
			return "", err
		}
		if _, err := c.program(convertTime, nil, "sips", append(args, in, "--out", out)...); err != nil {
			return "", err
		}
		return out, nil
	}
	if c.width == 0 && c.ext == s.ext {
		return "", errors.New("nothing about it would change: give a width for a smaller one, or another ending")
	}
	if c.ext == ".webp" && !canUse("ffmpeg") || s.x.Format == "SVG" && chromePath() != "" { // the hidden Chrome draws or writes it
		return c.byChrome(out)
	}
	img, err := c.drawn(0, c.width)
	if err != nil {
		return "", err
	}
	if c.width > 0 && c.width != img.Bounds().Dx() {
		c.sizeNote(img.Bounds().Dx())
		img = widened(img, c.width)
	}
	return out, c.writePicture(out, img)
}

// seeThrough says whether a picture has see-through parts, which a JPEG can't have.
func (c *converting) seeThrough(i int) bool {
	s := &c.src[i]
	if s.x.Format == "JPEG" || s.x.Format == "BMP" || !canUse("sips") {
		return false
	}
	in, err := c.in(i)
	if err != nil {
		return false
	}
	b, err := c.program(time.Minute, nil, "sips", "-g", "hasAlpha", in)
	return err == nil && bytes.Contains(b, []byte("hasAlpha: yes"))
}

func (c *converting) sizeNote(was int) {
	if was > 0 && c.width > was {
		c.note("It was %d pixels wide, so the new one is bigger but no sharper", was)
	}
}

func widened(img *image.NRGBA, w int) *image.NRGBA {
	b := img.Bounds()
	return resample(img, w, max(1, int(math.Round(float64(b.Dy())*float64(w)/float64(b.Dx())))))
}

// turnedBy is how a picture is turned when it's shown (EXIF's 1 to 8), which the camera wrote in it.
func (c *converting) turnedBy(i int) int {
	s := &c.src[i]
	switch s.x.Format {
	case "JPEG":
		return exifOrientation(readHead(s.full, 64<<10))
	case "PNG", "GIF", "SVG", "WebP", "BMP":
		return 0
	}
	if !canUse("sips") {
		return 0
	}
	in, err := c.in(i) // sips carries it over, into a small JPEG that's quick to read
	if err != nil {
		return 0
	}
	small := c.made(".jpg")
	if _, err := c.program(time.Minute, nil, "sips", "-s", "format", "jpeg", "-Z", "64", in, "--out", small); err != nil {
		return 0
	}
	return exifOrientation(readHead(small, 64<<10))
}

// drawn is a picture upright and in the colours every screen shows. wide: at least that wide where it can be drawn
// at any size (0: as it is).
func (c *converting) drawn(i, wide int) (*image.NRGBA, error) {
	s := &c.src[i]
	from, turned := s.full, 0
	switch {
	case (s.x.Format == "PNG" || s.x.Format == "JPEG" || s.x.Format == "GIF") && s.x.Width*s.x.Height <= describePixMax:
		turned = c.turnedBy(i)
	case s.x.Format == "SVG" && chromePath() != "":
		from = c.made(".png")
		if err := c.chromeDraws(i, from, "image/png", wide); err != nil {
			return nil, err
		}
	case canUse("sips"):
		in, err := c.in(i)
		if err != nil {
			return nil, err
		}
		turned = c.turnedBy(i)
		args := []string{"-s", "format", "png"}
		if fileExists(sRGBProfile) {
			args = append(args, "--matchTo", sRGBProfile)
		}
		if w, h := s.x.Width, s.x.Height; w*h > describePixMax || w*h == 0 && s.size > 80<<20 {
			args = append(args, "-Z", "7000")
		}
		from = c.made(".png")
		if _, err := c.program(convertTime, nil, "sips", append(args, in, "--out", from)...); err != nil {
			return nil, err
		}
	case s.x.Format == "HEIC" && !canUse("ffmpeg"):
		return nil, errors.New("this computer has nothing that reads HEIC pictures: ffmpeg would")
	case chromePath() != "" && s.x.Format != "HEIC" && s.x.Format != "TIFF":
		from = c.made(".png")
		if err := c.chromeDraws(i, from, "image/png", wide); err != nil {
			return nil, err
		}
	case canUse("ffmpeg"):
		in, err := c.in(i)
		if err != nil {
			return nil, err
		}
		from = c.made(".png")
		if _, err := c.program(convertTime, nil, "ffmpeg", "-hide_banner", "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-max_pixels", fmt.Sprint(pictureMost), "-i", in, "-frames:v", "1", from); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("this computer has nothing that reads that kind of picture")
	}
	img, err := decodeFile(from)
	if err != nil {
		return nil, fmt.Errorf("`%s` can't be read as a picture: it may be damaged", s.name)
	}
	b := img.Bounds()
	flat := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Bounds(), img, b.Min, draw.Src)
	return orient(flat, turned), nil
}

func firstOver(n, other int) int {
	if n > 0 {
		return n
	}
	return other
}

// longestSide is how many pixels a picture's side can have in the kinds of file that count them in few bits. macOS's
// sips makes a longer GIF all the same, with most of the picture missing.
var longestSide = map[string]int{".jpg": 65_535, ".gif": 65_535, ".webp": 16_383}

func tooLong(w, h int, ext string) error {
	if side := longestSide[ext]; side > 0 && max(w, h) > side {
		return fmt.Errorf("it's %s × %s pixels that way, and a %s file's sides end at %s: .png takes it", fmtNum(w), fmtNum(h), ext, fmtNum(side))
	}
	return nil
}

// withinSides is a picture no longer than its kind of file takes.
func withinSides(img *image.NRGBA, ext string) *image.NRGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	side := longestSide[ext]
	if side == 0 || max(w, h) <= side {
		return img
	}
	return resample(img, max(1, w*side/max(w, h)), max(1, h*side/max(w, h)))
}

// writePicture writes a picture in the wanted format.
func (c *converting) writePicture(out string, img *image.NRGBA) error {
	var b bytes.Buffer
	var err error
	switch c.ext {
	case ".jpg":
		if !solid(img) {
			fillBehind(img, color.NRGBA{255, 255, 255, 255})
			c.note("A JPEG can't be see-through, so what was is white now")
		}
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: jpegGood})
	case ".png":
		err = png.Encode(&b, img)
	case ".gif":
		err = writeGIF(&b, []*image.Paletted{gifPicture(img)}, 0)
	case ".ico", ".icns":
		c.is = map[string]string{".ico": "an icon for Windows and web pages, 16 to 256 pixels", ".icns": "an icon for a Mac's app, 32 to 1,024 pixels"}[c.ext]
		if w := max(img.Bounds().Dx(), img.Bounds().Dy()); w < 256 {
			c.note("The picture is only %d pixels, so the bigger sizes aren't sharp", w)
		}
		b.Write(iconFile(c.ext, img))
	default:
		return c.fromPNG(out, img)
	}
	if err != nil {
		return errors.New("it couldn't be written")
	}
	return os.WriteFile(out, b.Bytes(), 0o600)
}

// fromPNG has a program write the formats Go doesn't.
func (c *converting) fromPNG(out string, img image.Image) error {
	p := c.made(".png")
	data, err := encodePNG(img)
	if err != nil {
		return err
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return err
	}
	if f := sipsFormat[c.ext]; f != "" && canUse("sips") {
		_, err = c.program(convertTime, nil, "sips", "-s", "format", f, p, "--out", out)
		return err
	}
	if c.ext == ".webp" && !canUse("ffmpeg") {
		was := c.src[0]
		defer func() { c.src[0] = was }()
		c.src[0].copy, c.src[0].x = p, fileFacts{Format: "PNG"}
		return c.chromeDraws(0, out, "image/webp", 0)
	}
	args := []string{"-hide_banner", "-nostdin", "-v", "error", "-i", p}
	if c.ext == ".webp" {
		args = append(args, "-c:v", "libwebp", "-quality", "88")
	}
	_, err = c.program(convertTime, nil, "ffmpeg", append(args, "-frames:v", "1", out)...)
	return err
}

// ---------- the hidden Chrome ----------

// byChrome has the hidden Chrome draw the picture and write it: an SVG at any size, sharp, and a WebP.
func (c *converting) byChrome(out string) (string, error) {
	s := &c.src[0]
	kind := map[string]string{".webp": "image/webp", ".jpg": "image/jpeg", ".png": "image/png"}[c.ext]
	if s.x.Format != "SVG" { // upright first, by what reads its kind best
		img, err := c.drawn(0, c.width)
		if err != nil {
			return "", err
		}
		if c.width > 0 {
			c.sizeNote(img.Bounds().Dx())
			img = widened(img, c.width)
		}
		data, err := encodePNG(img)
		if err != nil {
			return "", err
		}
		s.copy = c.made(".png")
		if err := os.WriteFile(s.copy, data, 0o600); err != nil {
			return "", err
		}
	}
	if kind != "" {
		return out, c.chromeDraws(0, out, kind, c.width)
	}
	p := c.made(".png")
	if err := c.chromeDraws(0, p, "image/png", firstOver(c.width, map[string]int{".ico": 256, ".icns": 1024}[c.ext])); err != nil {
		return "", err
	}
	img, err := decodeFile(p)
	if err != nil {
		return "", err
	}
	return out, c.writePicture(out, toNRGBA(img))
}

// chromeDraws has the hidden Chrome draw a file it can show, w pixels wide (0: as wide as it is), and write it as
// another kind.
func (c *converting) chromeDraws(i int, out, kind string, w int) error {
	in, err := c.in(i)
	if err != nil {
		return err
	}
	src := baseName(in)
	if c.src[i].x.Format == "SVG" && c.src[i].size <= 20<<20 { // one with a page's words in it can only be drawn from here
		b, err := readFile(in)
		if err != nil {
			return err
		}
		src = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(b)
	}
	got, err := c.inChrome(convertTime, `<img id="p" crossorigin="anonymous" src="`+src+`">`, fmt.Sprintf(`(async () => {
  const p = document.getElementById("p"), back = %t;
  await new Promise((ok, no) => { if (p.complete && p.naturalWidth) return ok(); p.onload = ok; p.onerror = () => no(new Error("unread")); if (p.complete) no(new Error("unread")); });
  let w = p.naturalWidth || 512, h = p.naturalHeight || 512; const want = %d;
  if (want) { h = Math.max(1, Math.round(h * want / w)); w = want; }
  const most = Math.sqrt(60e6 / (w * h)); if (most < 1) { w = Math.floor(w * most); h = Math.floor(h * most); }
  const c = document.createElement("canvas"); c.width = w; c.height = h;
  const g = c.getContext("2d"); g.imageSmoothingQuality = "high";
  if (back) { g.fillStyle = "#fff"; g.fillRect(0, 0, w, h); }
  g.drawImage(p, 0, 0, w, h);
  return c.toDataURL(%q, 0.9);
})()`, kind == "image/jpeg", w, kind))
	if err != nil {
		return err
	}
	data, err := dataURL(got, kind)
	if err != nil {
		return err
	}
	return os.WriteFile(out, data, 0o600)
}

func dataURL(s, kind string) ([]byte, error) {
	b64, ok := strings.CutPrefix(s, "data:"+kind+";base64,")
	data, err := base64.StdEncoding.DecodeString(b64)
	if !ok || err != nil || len(data) == 0 {
		return nil, errors.New("the hidden Chrome couldn't write it")
	}
	return data, nil
}

// inChrome opens a page with body in the hidden Chrome, kept off the internet, with the files being worked on beside
// it, runs script there and gives the words it comes to.
func (c *converting) inChrome(most time.Duration, body, script string) (string, error) {
	ctx, cancel := context.WithTimeout(c.ctx, most)
	defer cancel()
	stopped := func(err error) error {
		switch {
		case c.ctx.Err() != nil:
			return c.ctx.Err()
		case ctx.Err() != nil:
			return errTooLong{most}
		}
		return err
	}
	r, why := startPageRig(ctx, true)
	if why != "" {
		return "", stopped(errors.New(why))
	}
	defer r.stop()
	defer r.cur.Store(nil)
	if _, err := r.show(ctx, "<!DOCTYPE html><meta charset=\"utf-8\"><body>"+body, "", c.dir); err != nil {
		return "", stopped(err)
	}
	res, err := r.cc.call(ctx, "Runtime.evaluate", map[string]any{"awaitPromise": true, "expression": `window.__made = ""; (async () => { window.__made = String(await ` + strings.TrimSpace(script) + `); return window.__made.length; })()`, "returnByValue": true})
	n, err := evalNumber(res, err)
	if err != nil {
		return "", stopped(err)
	}
	var b strings.Builder
	for b.Len() < n { // in stretches: one answer holds only so much
		res, err := r.cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": fmt.Sprintf("window.__made.slice(%d, %d)", b.Len(), b.Len()+4<<20), "returnByValue": true})
		part, err := evalText(res, err)
		if err != nil || part == "" {
			return "", stopped(errors.New("the hidden Chrome couldn't write it"))
		}
		b.WriteString(part)
	}
	return b.String(), nil
}

type evalResult struct {
	Result struct {
		Value json.RawMessage `json:"value"`
	} `json:"result"`
	Exception *struct {
		Exception struct {
			Description string `json:"description"`
		} `json:"exception"`
	} `json:"exceptionDetails"`
}

func evalOf(res json.RawMessage, err error, into any) error {
	var v evalResult
	if err != nil || json.Unmarshal(res, &v) != nil {
		return errors.New("the hidden Chrome couldn't draw it")
	}
	if v.Exception != nil {
		if strings.Contains(v.Exception.Exception.Description, "unread") {
			return errors.New("it can't be read: it may be damaged, or of a kind the hidden Chrome doesn't know")
		}
		if strings.Contains(v.Exception.Exception.Description, "too big") {
			return errors.New("it's more than can be drawn here: a smaller width would do")
		}
		return errors.New("the hidden Chrome couldn't draw it")
	}
	if json.Unmarshal(v.Result.Value, into) != nil {
		return errors.New("the hidden Chrome couldn't draw it")
	}
	return nil
}

func evalNumber(res json.RawMessage, err error) (n int, _ error) { return n, evalOf(res, err, &n) }

func evalText(res json.RawMessage, err error) (string, error) {
	s := ""
	err = evalOf(res, err, &s)
	return s, err
}

// ---------- icons ----------

// iconFile is a picture as an icon: a Windows and web page's .ico, or a Mac's .icns, with a PNG for each size.
func iconFile(ext string, img *image.NRGBA) []byte {
	square := func(side int) []byte {
		b := img.Bounds()
		f := float64(side) / float64(max(b.Dx(), b.Dy()))
		w, h := max(1, int(math.Round(float64(b.Dx())*f))), max(1, int(math.Round(float64(b.Dy())*f)))
		out := image.NewNRGBA(image.Rect(0, 0, side, side))
		at := image.Pt((side-w)/2, (side-h)/2)
		draw.Draw(out, image.Rect(at.X, at.Y, at.X+w, at.Y+h), resample(img, w, h), image.Point{}, draw.Src)
		var p bytes.Buffer
		_ = png.Encode(&p, out)
		return p.Bytes()
	}
	var b bytes.Buffer
	if ext == ".icns" {
		for _, x := range []struct {
			kind string
			side int
		}{{"ic11", 32}, {"ic12", 64}, {"ic07", 128}, {"ic13", 256}, {"ic08", 256}, {"ic14", 512}, {"ic09", 512}, {"ic10", 1024}} {
			p := square(x.side)
			b.WriteString(x.kind)
			_ = binary.Write(&b, binary.BigEndian, uint32(len(p)+8))
			b.Write(p)
		}
		head := append([]byte("icns"), 0, 0, 0, 0)
		binary.BigEndian.PutUint32(head[4:], uint32(b.Len()+8))
		return append(head, b.Bytes()...)
	}
	sides := []int{16, 32, 48, 64, 128, 256}
	_ = binary.Write(&b, binary.LittleEndian, []uint16{0, 1, uint16(len(sides))})
	var data []byte
	for _, side := range sides {
		p := square(side)
		_ = binary.Write(&b, binary.LittleEndian, struct {
			W, H, Colors, Zero uint8
			Planes, Bits       uint16
			Size, At           uint32
		}{uint8(side), uint8(side), 0, 0, 1, 32, uint32(len(p)), uint32(6 + 16*len(sides) + len(data))})
		data = append(data, p...)
	}
	return append(b.Bytes(), data...)
}

// ---------- GIF ----------

// writeGIF writes pictures shown in turn, each for some hundredths of a second (one picture stands still).
func writeGIF(w *bytes.Buffer, frames []*image.Paletted, hundredths int) error {
	g := gif.GIF{Image: frames}
	for range frames {
		g.Delay, g.Disposal = append(g.Delay, hundredths), append(g.Disposal, gif.DisposalBackground)
	}
	return gif.EncodeAll(w, &g)
}

// gifPicture is a picture in the 255 colours that suit it best, and one for what's see-through.
func gifPicture(f *image.NRGBA) *image.Paletted {
	p := image.NewPaletted(image.Rect(0, 0, f.Rect.Dx(), f.Rect.Dy()), gifColors(f))
	draw.FloydSteinberg.Draw(p, p.Rect, f, f.Rect.Min)
	for y := range p.Rect.Dy() {
		row := f.Pix[y*f.Stride:]
		for x := range p.Rect.Dx() {
			if row[4*x+3] < 128 {
				p.Pix[y*p.Stride+x] = 0
			}
		}
	}
	return p
}

// gifColors are those colours, found by cutting the picture's own into groups again and again, each time the one
// that's most of a mixture (median cut).
func gifColors(f *image.NRGBA) color.Palette {
	type group struct {
		px       [][3]uint8
		ch, wide int // the colour it varies most in, and by how much
	}
	measured := func(px [][3]uint8) group {
		g := group{px: px}
		for ch := range 3 {
			lo, hi := uint8(255), uint8(0)
			for _, p := range px {
				lo, hi = min(lo, p[ch]), max(hi, p[ch])
			}
			if d := int(hi) - int(lo); d > g.wide {
				g.ch, g.wide = ch, d
			}
		}
		return g
	}
	var px [][3]uint8
	step := max(len(f.Pix)/4/60_000, 1)
	for i := 0; i+3 < len(f.Pix); i += 4 * step {
		if f.Pix[i+3] >= 128 {
			px = append(px, [3]uint8{f.Pix[i], f.Pix[i+1], f.Pix[i+2]})
		}
	}
	pal := color.Palette{color.NRGBA{}}
	if len(px) == 0 {
		return append(pal, color.NRGBA{A: 255})
	}
	groups := []group{measured(px)}
	for len(groups) < 255 {
		best, most := -1, 0
		for i, g := range groups {
			if n := g.wide * len(g.px); n > most {
				best, most = i, n
			}
		}
		if best < 0 {
			break
		}
		g := groups[best]
		slices.SortFunc(g.px, func(x, y [3]uint8) int { return int(x[g.ch]) - int(y[g.ch]) })
		up := len(g.px) / 2 // the middle, or the nearest place where the colour changes
		down := up
		for up < len(g.px) && g.px[up][g.ch] == g.px[up-1][g.ch] {
			up++
		}
		for down > 1 && g.px[down][g.ch] == g.px[down-1][g.ch] {
			down--
		}
		cut := up
		if mid := len(g.px) / 2; up == len(g.px) || mid-down < up-mid && g.px[down][g.ch] != g.px[down-1][g.ch] {
			cut = down
		}
		groups[best] = measured(g.px[:cut])
		groups = append(groups, measured(g.px[cut:]))
	}
	for _, g := range groups {
		var r, gr, b int
		for _, p := range g.px {
			r, gr, b = r+int(p[0]), gr+int(p[1]), b+int(p[2])
		}
		n := len(g.px)
		pal = append(pal, color.NRGBA{uint8(r / n), uint8(gr / n), uint8(b / n), 255})
	}
	return pal
}

// smallerGIF makes a moving GIF smaller, all of its pictures.
func (c *converting) smallerGIF(out string) error {
	if c.width == 0 {
		return errors.New("nothing about it would change: give a width for a smaller one, or another ending")
	}
	f, err := openFile(c.src[0].full)
	if err != nil {
		return err
	}
	defer f.Close()
	x := c.src[0].x
	many, all := gifWeight(bufio.NewReader(f))
	if all > gifPixMax || pixels(x.Width, x.Height) > describePixMax {
		return errors.New("it's too big to work on here")
	}
	if x.Width > 0 {
		if _, err := highAt(x.Width, x.Height, c.width, stillMost(many), c.ext); err != nil {
			return err
		}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	g, err := gif.DecodeAll(f)
	if err != nil {
		return errors.New("it can't be read as a GIF")
	}
	c.sizeNote(g.Config.Width)
	whole := image.NewNRGBA(image.Rect(0, 0, g.Config.Width, g.Config.Height)) // each picture is drawn over the last
	out2 := gif.GIF{LoopCount: g.LoopCount}
	for i, p := range g.Image {
		if c.ctx.Err() != nil {
			return c.ctx.Err()
		}
		before := slices.Clone(whole.Pix)
		draw.Draw(whole, p.Bounds(), p, p.Bounds().Min, draw.Over)
		out2.Image, out2.Delay, out2.Disposal = append(out2.Image, gifPicture(widened(whole, c.width))), append(out2.Delay, g.Delay[i]), append(out2.Disposal, gif.DisposalBackground)
		if i < len(g.Disposal) {
			switch g.Disposal[i] {
			case gif.DisposalBackground:
				draw.Draw(whole, p.Bounds(), image.Transparent, image.Point{}, draw.Src)
			case gif.DisposalPrevious:
				copy(whole.Pix, before)
			}
		}
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &out2); err != nil {
		return errors.New("it couldn't be written")
	}
	return os.WriteFile(out, b.Bytes(), 0o600)
}

// picturesGIF shows several pictures in turn, half a second each.
func (c *converting) picturesGIF() (string, error) {
	var frames []*image.Paletted
	var size image.Point
	for i := range c.src {
		c.say("picture %d of %d…", i+1, len(c.src))
		img, err := c.drawn(i, 0)
		if err != nil {
			return "", err
		}
		if i == 0 {
			size.X = firstOver(c.width, min(img.Bounds().Dx(), 800))
			if size.Y, err = highAt(img.Bounds().Dx(), img.Bounds().Dy(), size.X, stillMost(len(c.src)), c.ext); err != nil {
				return "", err
			}
		}
		f := min(float64(size.X)/float64(img.Bounds().Dx()), float64(size.Y)/float64(img.Bounds().Dy()))
		w, h := max(1, int(float64(img.Bounds().Dx())*f+0.5)), max(1, int(float64(img.Bounds().Dy())*f+0.5))
		frame := image.NewNRGBA(image.Rectangle{Max: size})
		at := image.Pt((size.X-w)/2, (size.Y-h)/2)
		draw.Draw(frame, image.Rect(at.X, at.Y, at.X+w, at.Y+h), resample(img, w, h), image.Point{}, draw.Src)
		frames = append(frames, gifPicture(frame))
	}
	var b bytes.Buffer
	if err := writeGIF(&b, frames, 50); err != nil {
		return "", errors.New("it couldn't be written")
	}
	c.is = fmt.Sprintf("a GIF of %d pictures, half a second each, %d × %d", len(frames), size.X, size.Y)
	out := c.made(".gif")
	return out, os.WriteFile(out, b.Bytes(), 0o600)
}

// ---------- pictures as a PDF ----------

// picturesPDF is a PDF with a page for each picture, as big as the page lets it be.
func (c *converting) picturesPDF() (string, error) {
	c.is = "a PDF of " + countOf(len(c.src), "page", "pages")
	out := c.made(".pdf")
	return out, c.pagesOf(out, 0, len(c.src))
}

// pagesOf writes a PDF of n of the pictures, from the first-th on.
func (c *converting) pagesOf(out string, first, n int) error {
	f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = picturesAsPDF(f, n, func(i int) (picPage, error) {
		if n > 1 {
			c.say("page %d of %d…", i+1, n)
		}
		return c.picPage(first + i)
	})
	return errors.Join(err, f.Close())
}

type picPage struct {
	jpeg []byte
	w, h int
	gray bool
}

func (c *converting) picPage(i int) (p picPage, err error) {
	s := &c.src[i]
	if s.x.Format == "JPEG" && c.turnedBy(i) < 2 && c.width == 0 && s.size <= docMadeMax/4 { // as it is
		if data, err := readFile(s.full); err == nil {
			if cfg, err := jpeg.DecodeConfig(bytes.NewReader(data)); err == nil && (cfg.ColorModel == color.YCbCrModel || cfg.ColorModel == color.GrayModel) {
				return picPage{data, cfg.Width, cfg.Height, cfg.ColorModel == color.GrayModel}, nil
			}
		}
	}
	wide := c.width
	if s.x.Format == "SVG" { // sharp at any size
		wide = firstOver(wide, 2400)
	}
	img, err := c.drawn(i, wide)
	if err != nil {
		return p, err
	}
	if w := firstOver(c.width, pdfPicWide); img.Bounds().Dx() > w {
		img = widened(img, w)
	}
	img = withinSides(img, ".jpg") // it's one in there
	fillBehind(img, color.NRGBA{255, 255, 255, 255})
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: jpegGood}); err != nil {
		return p, errors.New("it couldn't be written")
	}
	return picPage{b.Bytes(), img.Bounds().Dx(), img.Bounds().Dy(), false}, nil
}

// pdfOut is a PDF being written, and how much of it: each thing in one is found by where it begins.
type pdfOut struct {
	w *bufio.Writer
	n int
}

func (o *pdfOut) Write(b []byte) (int, error) {
	o.n += len(b)
	return o.w.Write(b)
}

// picturesAsPDF writes the PDF itself, a page for each of n pictures: a page with a JPEG on it needs little more than
// its sizes. One picture is held at a time, since a hundred photos are more than a gigabyte.
func picturesAsPDF(to io.Writer, n int, page func(i int) (picPage, error)) error {
	b := &pdfOut{w: bufio.NewWriter(to)}
	var at []int
	obj := func(format string, a ...any) {
		at = append(at, b.n)
		fmt.Fprintf(b, "%d 0 obj\n", len(at))
		fmt.Fprintf(b, format, a...)
		fmt.Fprint(b, "\nendobj\n")
	}
	fmt.Fprint(b, "%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	var kids []string
	for i := range n {
		kids = append(kids, fmt.Sprintf("%d 0 R", 3+3*i))
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n)
	wide, high := 612.0, 792.0
	if !letterPaper() {
		wide, high = 595.28, 841.89
	}
	for i := range n {
		p, err := page(i)
		if err != nil {
			return err
		}
		pw, ph := wide, high
		if p.w > p.h {
			pw, ph = high, wide
		}
		const edge = 28.0
		f := min((pw-2*edge)/float64(p.w), (ph-2*edge)/float64(p.h), 1) // a small picture isn't blown up
		w, h := float64(p.w)*f, float64(p.h)*f
		draws := fmt.Sprintf("q %.2f 0 0 %.2f %.2f %.2f cm /P Do Q", w, h, (pw-w)/2, (ph-h)/2)
		obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /XObject << /P %d 0 R >> >> /Contents %d 0 R >>", pw, ph, 5+3*i, 4+3*i)
		obj("<< /Length %d >>\nstream\n%s\nendstream", len(draws), draws)
		space := "/DeviceRGB"
		if p.gray {
			space = "/DeviceGray"
		}
		at = append(at, b.n)
		fmt.Fprintf(b, "%d 0 obj\n<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace %s /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n", len(at), p.w, p.h, space, len(p.jpeg))
		b.Write(p.jpeg)
		fmt.Fprint(b, "\nendstream\nendobj\n")
	}
	table := b.n
	fmt.Fprintf(b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, o := range at {
		fmt.Fprintf(b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, table)
	return b.w.Flush()
}
