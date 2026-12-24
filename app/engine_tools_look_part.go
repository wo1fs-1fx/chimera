package main

// A closer look (Dec 24 2026). look_at shows a picture, or a page of a PDF, as a copy at most 1,024 pixels across. A
// model that had to read a number on a photo in a page wrote 22 scripts, most of which took the PDF apart byte by byte,
// to enlarge four pictures: half of its steps in a reply of 48 minutes. So from tool set 14 on look_at takes a part of
// it, and shows that as large as it would show all of it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Tool set 14 is set 13 with a look_at that takes a part, and with a read_url that says it reads PDFs (webPDF,
// websearch.go), so that no model asks for a download only to read one. Its short wording says it in fewer words.
var (
	engineToolDefsPart     = swapDefs(engineToolDefsDesk, map[string]string{"look_at": lookAtPartDef, "read_url": readURLPartDef, "download_file": downloadFilePartDef})
	engineToolDefsSeesPart = swapDefs(engineToolDefsSeesDesk, map[string]string{"look_at": lookAtPartSeeingDef, "read_url": readURLPartDef, "download_file": downloadFilePartDef})
	deskShortDefsPart      = swapDefs(deskShortDefs, map[string]string{"look_at": lookAtPartShortDef, "read_url": readURLPartShortDef, "download_file": downloadFilePartDef})
)

const (
	readURLPartDef      = `{"type":"function","function":{"name":"read_url","description":"Read a web page, or a PDF on the web, from this computer: its title, its text and its links (it doesn't run a page's scripts). Only links from web_search's results, from a page read_url gave, or from the person's messages. A long one comes in parts: start gives the character to go on from.","parameters":{"type":"object","properties":{"url":{"type":"string","description":"The page's or the PDF's link, like https://example.com/docs."},"start":{"type":"integer","description":"The character of its text to start from, for the next part of a long one. Default 0."}},"required":["url"]}}}`
	readURLPartShortDef = `{"type":"function","function":{"name":"read_url","description":"Read a page, or a PDF, from a link in the person's messages, a search or a page you read.","parameters":{"type":"object","properties":{"url":{"type":"string","description":"The link."},"start":{"type":"integer","description":"Go on from this character of a long one."}},"required":["url"]}}}`
	downloadFilePartDef = `{"type":"function","function":{"name":"download_file","description":"Save what's at a link into this chat's folder. The person is asked first: to only read a page or a PDF, use read_url. Only links from their messages, a search or a page you read. A program is saved, never run.","parameters":{"type":"object","properties":{"url":{"type":"string","description":"The link."},"save_as":{"type":"string","description":"The file's name. Leave it out to keep its own."}},"required":["url"]}}}`
)

const (
	lookAtPartDef       = `{"type":"function","function":{"name":"look_at","description":"Have a vision model on this computer look at a picture (PNG, JPEG, WebP, GIF, HEIC, TIFF and the like), or at a page of a PDF, and answer a question about it. You can't see pictures yourself: ask for what you need to know, such as what it shows, its colours, where things are in it or the words in it. For small details and small writing, ask about the part they're in.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"The picture's or the PDF's path in the chat's folder, or its full path."},"page":{"type":"integer","description":"For a PDF: which page to look at (1 is its first). Default 1."},"part":{"type":"array","items":{"type":"integer"},"description":"Only this part of it, seen closer: [left, top, right, bottom], each from 0 to 1000 across or down the whole picture or page. [500, 0, 1000, 500] is its upper right quarter."},"question":{"type":"string","description":"What to find out about the picture."}},"required":["path","question"]}}}`
	lookAtPartSeeingDef = `{"type":"function","function":{"name":"look_at","description":"Look at a picture (PNG, JPEG, WebP, GIF, HEIC, TIFF and the like), or at a page of a PDF: it's shown to you with what this gives back, as a copy at most 1,024 pixels across. Small details and small writing may be lost in that: look at the part they're in, and it's shown to you that large (read_file gives a PDF's words). An SVG is code: read it with read_file.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"The picture's or the PDF's path in the chat's folder, or its full path."},"page":{"type":"integer","description":"For a PDF: which page to look at (1 is its first). Default 1."},"part":{"type":"array","items":{"type":"integer"},"description":"Only this part of it, shown larger: [left, top, right, bottom], each from 0 to 1000 across or down the whole picture or page. [500, 0, 1000, 500] is its upper right quarter."}},"required":["path"]}}}`
	lookAtPartShortDef  = `{"type":"function","function":{"name":"look_at","description":"Look at a picture, or a page of a PDF, and find out what you ask about it.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"The picture or PDF: its name in this chat's folder, or a full path that starts with ~/ or /."},"page":{"type":"integer","description":"Which page of a PDF."},"part":{"type":"array","items":{"type":"integer"},"description":"Only a part of it, larger, for small writing: [left, top, right, bottom], each from 0 to 1000 across or down."},"question":{"type":"string","description":"What to find out about it."}},"required":["path"]}}}`
)

const (
	pdfPartPx  = 4096 // a page drawn for a look at a part of it, across its longer side, at most
	partLeast  = 0.02 // a part is at least this much of the picture, each way
	partLarger = 4    // how many times larger than it is a small part is shown, at most
)

// lookPart is a part of a picture: from l to r across it and from t to b down it, each from 0 to 1.
type lookPart struct{ l, t, r, b float64 }

func (p lookPart) all() bool { return p.r-p.l > 0.97 && p.b-p.t > 0.97 }

// words is where p is, as look_at takes it.
func (p lookPart) words() string {
	n := func(f float64) int { return int(math.Round(f * 1000)) }
	return fmt.Sprintf("%d to %d across and %d to %d down", n(p.l), n(p.r), n(p.t), n(p.b))
}

var partNumRe = regexp.MustCompile(`-?\d+(?:\.\d+)?`)

// lookPartOf reads look_at's part: [left, top, right, bottom] from 0 to 1000, as its definition says. Models also give it as
// a string, as an object with names for the four, from 0 to 1 or in percent, or in words ("top right"). given is false
// when there's none, or it's all of the picture.
func lookPartOf(raw json.RawMessage) (p lookPart, given bool, err error) {
	s := strings.TrimSpace(string(raw))
	var in string
	if json.Unmarshal(raw, &in) == nil {
		s = strings.TrimSpace(in)
	}
	if s == "" || s == "null" || s == "[]" || s == "{}" {
		return p, false, nil
	}
	var v []float64
	var named map[string]any
	if json.Unmarshal([]byte(s), &named) == nil {
		for _, names := range [][]string{{"left", "x1", "x_min", "xmin", "x"}, {"top", "y1", "y_min", "ymin", "y"}, {"right", "x2", "x_max", "xmax"}, {"bottom", "y2", "y_max", "ymax"}} {
			for _, k := range names {
				if n, e := strconv.ParseFloat(strings.TrimSuffix(fmt.Sprint(named[k]), "%"), 64); e == nil {
					v = append(v, n)
					break
				}
			}
		}
	} else {
		for _, n := range partNumRe.FindAllString(s, -1) {
			f, _ := strconv.ParseFloat(n, 64)
			v = append(v, f)
		}
	}
	bad := errors.New("part is [left, top, right, bottom], each from 0 to 1000 across or down the whole picture: [500, 0, 1000, 500] is its upper right quarter")
	switch {
	case len(v) == 0:
		p = partInWords(strings.ToLower(s))
		if p == (lookPart{}) {
			return p, false, bad
		}
	case len(v) != 4:
		return p, false, bad
	default:
		of, most := 1000.0, max(v[0], v[1], v[2], v[3])
		switch {
		case strings.Contains(s, "%"):
			of = 100
		case most <= 1:
			of = 1
		}
		if most > of || min(v[0], v[1], v[2], v[3]) < 0 {
			return p, false, bad
		}
		p = lookPart{l: min(v[0], v[2]) / of, t: min(v[1], v[3]) / of, r: max(v[0], v[2]) / of, b: max(v[1], v[3]) / of}
	}
	p.l, p.r = atLeast(p.l, p.r)
	p.t, p.b = atLeast(p.t, p.b)
	return p, !p.all(), nil
}

// atLeast is a stretch from a to b made as long as a part has to be, inside 0 to 1.
func atLeast(a, b float64) (float64, float64) {
	if short := partLeast - (b - a); short > 0 {
		a, b = a-short/2, b+short/2
	}
	if a < 0 {
		a, b = 0, b-a
	}
	if b > 1 {
		a, b = max(0, a-(b-1)), 1
	}
	return a, b
}

// partInWords is a part a model named: a half, a quarter or the middle.
func partInWords(s string) (p lookPart) {
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(s, w) {
				return true
			}
		}
		return false
	}
	side := func(first, last bool) (float64, float64) {
		switch {
		case first && !last:
			return 0, 0.5
		case last && !first:
			return 0.5, 1
		}
		return 0, 1
	}
	left, right, top, bottom := has("left"), has("right"), has("top", "upper"), has("bottom", "lower")
	p.l, p.r = side(left, right)
	p.t, p.b = side(top, bottom)
	if !left && !right && !top && !bottom {
		if !has("middle", "cent") {
			return lookPart{}
		}
		return lookPart{0.25, 0.25, 0.75, 0.75}
	}
	return p
}

// lookAtPart is lookAt for the part of the target the model asked for, or all of it.
func (ts *toolSet) lookAtPart(ctx context.Context, t lookTarget, a toolArgs) (string, string, bool) {
	p, given, err := lookPartOf(a.Part)
	if err != nil {
		return "Not looked at: " + err.Error() + ".", "Couldn't look at " + t.name, true
	}
	if !given {
		return ts.lookAt(ctx, t, a)
	}
	dir, err := os.MkdirTemp("", "chimera-look-part-*")
	if err != nil {
		return fmt.Sprintf("%s couldn't be looked at: %v.", upperFirst(t.name), err), "Couldn't look at " + t.name, true
	}
	defer os.RemoveAll(dir)
	file, size, all, err := partPicture(ctx, t.full, t.x, p, dir)
	if err != nil {
		if ctx.Err() != nil {
			return "Stopped.", "Stopped looking at " + t.name, true
		}
		return fmt.Sprintf("%s (%s) couldn't be looked at: %v.", upperFirst(t.name), t.what, strings.TrimSuffix(err.Error(), ".")), "Couldn't look at " + t.name, true
	}
	t.part, t.all, t.was = &p, all, t.name
	t.full, t.size, t.name = file, size, "a part of "+t.name
	t.x = readFacts(file, "part.png", size, func(string) bool { return false })
	return ts.lookAt(ctx, t, a)
}

// larger says how much larger than in a look at all of the picture its part is shown, w pixels across.
func (t lookTarget) larger(w int) string {
	whole := float64(t.all.X) * min(1, float64(describePx)/float64(max(t.all.X, t.all.Y)))
	k := float64(w) / (t.part.r - t.part.l) / whole
	if k < 1.2 {
		return "about as large as in a look at all of it"
	}
	return fmt.Sprintf("about %s times as large as in a look at all of it", strconv.FormatFloat(math.Round(k*2)/2, 'g', -1, 64))
}

// partPicture is a part of a picture as a file of its own in dir, for the same looks as a whole one: cut out of the
// picture as it shows, and made larger when it's small. all is the whole picture's size.
func partPicture(ctx context.Context, full string, x fileFacts, p lookPart, dir string) (file string, size int64, all image.Point, err error) {
	img, err := wholePicture(ctx, full, x)
	if err != nil {
		return "", 0, all, err
	}
	b := img.Bounds()
	at := func(f float64, n int) int { return int(math.Round(f * float64(n))) }
	r := image.Rect(at(p.l, b.Dx()), at(p.t, b.Dy()), at(p.r, b.Dx()), at(p.b, b.Dy())).Add(b.Min).Intersect(b)
	cut, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok || r.Dx() < 2 || r.Dy() < 2 {
		return "", 0, all, errors.New("it's too small to look at a part of it")
	}
	k := min(partLarger, float64(describePx)/float64(max(r.Dx(), r.Dy())))
	w, h := max(1, at(k, r.Dx())), max(1, at(k, r.Dy()))
	var part *image.NRGBA
	if k > 1 {
		part = enlarge(resample(cut.SubImage(r), r.Dx(), r.Dy()), w, h)
	} else {
		part = resample(cut.SubImage(r), w, h)
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, part); err != nil {
		return "", 0, all, err
	}
	file = filepath.Join(dir, "part.png")
	return file, int64(out.Len()), b.Size(), os.WriteFile(file, out.Bytes(), 0o600)
}

// wholePicture is a picture at its full size, or as large as a page is drawn for this (pdfPartPx), turned the way it shows.
func wholePicture(ctx context.Context, full string, x fileFacts) (image.Image, error) {
	if x.Format != "PNG" && x.Format != "JPEG" && x.Format != "GIF" {
		return sipsCopyAt(ctx, full, x, pdfPartPx)
	}
	if x.Width*x.Height > describePixMax {
		return nil, errors.New("it's too big to look at a part of it here")
	}
	img, err := decodeFile(full)
	if err != nil || x.Format != "JPEG" {
		return img, err
	}
	if o := exifOrientation(readHead(full, 64<<10)); o > 1 {
		return orient(resample(img, img.Bounds().Dx(), img.Bounds().Dy()), o), nil
	}
	return img, nil
}

// enlarge is img at w × h pixels, larger than it is, each pixel between the four it falls among: small writing stays
// writing, not steps.
func enlarge(img *image.NRGBA, w, h int) *image.NRGBA {
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		fy := max(0, (float64(y)+0.5)*float64(b.Dy())/float64(h)-0.5)
		y0 := int(fy)
		y1, dy := min(y0+1, b.Dy()-1), fy-float64(y0)
		for x := range w {
			fx := max(0, (float64(x)+0.5)*float64(b.Dx())/float64(w)-0.5)
			x0 := int(fx)
			x1, dx := min(x0+1, b.Dx()-1), fx-float64(x0)
			var r, g, bl, a float64
			for _, c := range [4]struct {
				x, y int
				k    float64
			}{{x0, y0, (1 - dx) * (1 - dy)}, {x1, y0, dx * (1 - dy)}, {x0, y1, (1 - dx) * dy}, {x1, y1, dx * dy}} {
				px := img.NRGBAAt(b.Min.X+c.x, b.Min.Y+c.y)
				k := c.k * float64(px.A)
				r, g, bl, a = r+k*float64(px.R), g+k*float64(px.G), bl+k*float64(px.B), a+k
			}
			if a > 0 {
				out.SetNRGBA(x, y, color.NRGBA{R: uint8(r/a + 0.5), G: uint8(g/a + 0.5), B: uint8(bl/a + 0.5), A: uint8(a + 0.5)})
			}
		}
	}
	return out
}
