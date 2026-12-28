package main

// assets_picture.go: pictures for a page (make_assets' kind "picture", Dec 22 2026). In the overnight tests an engine
// spent the first ten minutes of every website alone, designing it and writing its style sheet, while the other
// computers, whose picture tools draw one in half a minute, had nothing to do; and the judges said the sites "keep
// recycling the same three pictures". So a page's pictures are made the way a game's ground and sky are: from words,
// on the other computers, while the engine writes. They're saved as JPEGs beside the page, and an engine that sees is
// shown all of them at once, on one sheet.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"log"
	"math"
	"regexp"
	"slices"
	"strings"
)

const kindPicture = "picture"

// pictureShapes is a picture's size by its shape, and shapeSays how the shape is said to the picture tool: Chimera's
// own take a shape only from words that ask for it, and "a portrait picture" gets a face, "a landscape picture" hills.
var (
	pictureShapes = map[string][2]int{"wide": {1536, 640}, "landscape": {1344, 768}, "square": {1024, 1024}, "portrait": {832, 1216}, "tall": {768, 1344}}
	shapeSays     = map[string]string{"wide": "wide", "landscape": "horizontal", "square": "square", "portrait": "vertical", "tall": "tall"}
)

// shapeAsked is the shape a model asked for, in its own words or by the word it gave as the kind ("banner"); a
// horizontal picture if it said nothing.
func shapeAsked(words ...string) string {
	for _, w := range words {
		w = strings.ToLower(strings.TrimSpace(w))
		switch {
		case w == "":
		case pictureShapes[w] != [2]int{}:
			return w
		case strings.Contains(w, "banner"), strings.Contains(w, "panoram"), strings.Contains(w, "ultra"), w == "21:9", w == "hero", w == "header":
			return "wide"
		case strings.Contains(w, "vertical"), strings.Contains(w, "poster"), w == "2:3", w == "3:4", w == "4:5":
			return "portrait"
		case strings.Contains(w, "phone"), w == "9:16":
			return "tall"
		case strings.Contains(w, "square"), w == "1:1", w == "icon", w == "avatar", w == "tile":
			return "square"
		case strings.Contains(w, "horizontal"), strings.Contains(w, "wide"), w == "16:9", w == "3:2", w == "4:3":
			return "landscape"
		}
	}
	return "landscape"
}

// How long a page's picture may be told: what's in it, and how it's painted. An engine wrote 650 to 950 characters
// for each on Dec 22, and cut at a game character's 400 its style never reached the picture tool.
const (
	pictureLookMax  = 1500
	pictureStyleMax = 700
)

var (
	keyArtRe = regexp.MustCompile(`(?i)\bkey[- ]?(art|visual)\b`)
	// styleRe is where a look goes over to how it's painted, when the model wrote it there.
	styleRe = regexp.MustCompile(`(?i)(?:^|[.;,]\s+)(?:art |painting |visual )?style\s*:\s*`)
	// notsRe is what a picture isn't to have in it: naming it to a picture model puts it there.
	notsRe = regexp.MustCompile(`(?i)(?:^|[;.,])\s*(?:(?:and|with|absolutely|strictly|but) )*(?:no|without)(?: any)? ` + notWords + `(?:(?:,? (?:and|or|nor) |, )(?:no )?` + notWords + `)*[^;.,]*`)
)

const notWords = `(?:text|letters?|lettering|words?|writing|signatures?|signs?|logos?|frames?|borders?|watermarks?|captions?)\b`

// pictureStyle is a style as the words that come before a picture's scene, its medium, and those after it.
func pictureStyle(style string) (medium, rest string) {
	style = strings.Trim(notsRe.ReplaceAllString(styleRe.ReplaceAllString(style, ""), ""), " .;,")
	at := strings.IndexAny(style, ";:.")
	if at < 0 || at > 110 {
		at = -1
		if i := strings.Index(style, ","); i >= 0 && i <= 110 {
			at = i
		}
	}
	if at < 0 {
		if len(style) <= 110 {
			return style, ""
		}
		return "", style
	}
	return strings.TrimSpace(style[:at]), strings.Trim(style[at:], " .;:,")
}

// pageWords is what the picture tool is asked for a page's picture, and its options (each tool takes the ones it
// has: a shape, or a width and a height). The medium comes first, then what's in it, then the rest of the style, in
// the same words for each. (Six pictures on FX4 on Dec 22: once nothing is cut off, the order hardly matters.)
func pageWords(a assetAsk) (string, map[string]any) {
	shape := shapeAsked(a.Shape)
	wh := pictureShapes[shape]
	look, style := a.Look, a.Style
	if m := styleRe.FindStringIndex(look); m != nil && m[0] > 0 { // it wrote the style into the look
		style = firstOf(style, look[m[1]:])
		look = look[:m[0]]
	}
	medium, rest := pictureStyle(style)
	words := strings.Trim(notsRe.ReplaceAllString(look, ""), " .;,")
	if medium != "" {
		words = upperFirst(medium) + ": " + words
	}
	if rest != "" {
		words += ". " + upperFirst(rest)
	}
	// Asked for "a painted key-art still", Z-Image put a key in five pictures of six.
	words = keyArtRe.ReplaceAllString(words, "concept art")
	return strings.TrimRight(dressChildren(words), ".") + ". A " + shapeSays[shape] + " picture.", map[string]any{"shape": shape, "width": wh[0], "height": wh[1]}
}

// pageJPEG is a picture made for a page as the page gets it: a JPEG (a PNG of a photo is several times as large).
func pageJPEG(pic []byte) (data []byte, w, h int, err error) {
	src, _, err := image.Decode(bytes.NewReader(pic))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("the picture can't be read: %w", err)
	}
	b := src.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Rect, image.White, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Rect, src, b.Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, flat, &jpeg.Options{Quality: 87}); err != nil {
		return nil, 0, 0, err
	}
	return out.Bytes(), b.Dx(), b.Dy(), nil
}

// pictureLine is what one made picture is, for the engine. Not its look, which the engine wrote itself a moment ago:
// told again with the plan and once they're made, six pictures' took over a thousand tokens.
func pictureLine(m assetMade) string {
	s := fmt.Sprintf("%s (picture %q)", m.Path, m.Name)
	if px := m.Facts.Pixels; px != [2]int{} {
		s += fmt.Sprintf(": %d × %d pixels, %s", px[0], px[1], humanBytes(int64(len(m.Data))))
	}
	return s + "."
}

func isPicture(a assetAsk) bool { return a.Kind == kindPicture }

// allPictures says whether all of what was asked for are pictures for a page.
func allPictures(asks []assetAsk) bool {
	return len(asks) > 0 && !slices.ContainsFunc(asks, func(a assetAsk) bool { return !isPicture(a) })
}

// contactSheet is pictures side by side on one, each whole in its place and with its number in the corner: a model that
// sees looks at all of them for what one costs. Its sides are multiples of 32 (engineCopy says why). One picture is shown
// as it is: Qwen 4 took the number on it for a fault in the picture, and looked again to be sure (Dec 28 2026).
func contactSheet(pics [][]byte) (data []byte, w, h int, err error) {
	n := len(pics)
	if n == 1 {
		return onePicture(pics[0])
	}
	cols := int(math.Ceil(math.Sqrt(float64(n))))
	rows := (n + cols - 1) / cols
	const side, gap = 1024, 8
	cw := (side - gap*(cols+1)) / cols
	ch := cw * 3 / 4
	w, h = side, (gap+rows*(ch+gap)+31)/32*32
	sheet := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(sheet, sheet.Rect, image.NewUniform(color.Gray{40}), image.Point{}, draw.Src)
	for i, pic := range pics {
		src, _, err := image.Decode(bytes.NewReader(pic))
		if err != nil {
			return nil, 0, 0, err
		}
		x, y := gap+i%cols*(cw+gap), gap+i/cols*(ch+gap)
		b := src.Bounds()
		f := min(float64(cw)/float64(b.Dx()), float64(ch)/float64(b.Dy()), 1)
		small := resample(src, max(1, int(float64(b.Dx())*f)), max(1, int(float64(b.Dy())*f)))
		at := image.Pt(x+(cw-small.Rect.Dx())/2, y+(ch-small.Rect.Dy())/2)
		draw.Draw(sheet, small.Rect.Add(at), small, image.Point{}, draw.Over)
		vmcLabel(sheet, x, y, fmt.Sprint(i+1), 2, color.White, color.Black, color.Black)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, sheet, &jpeg.Options{Quality: 88}); err != nil {
		return nil, 0, 0, err
	}
	return out.Bytes(), w, h, nil
}

// onePicture is a picture for a model that sees, at most as large as a sheet.
func onePicture(pic []byte) (data []byte, w, h int, err error) {
	src, _, err := image.Decode(bytes.NewReader(pic))
	if err != nil {
		return nil, 0, 0, err
	}
	b := src.Bounds()
	f := min(1024/float64(b.Dx()), 1024/float64(b.Dy()), 1)
	to32 := func(n int) int { return max(32, int(math.Round(float64(n)*f/32))*32) }
	w, h = to32(b.Dx()), to32(b.Dy())
	var out bytes.Buffer
	if err := jpeg.Encode(&out, resample(src, w, h), &jpeg.Options{Quality: 88}); err != nil {
		return nil, 0, 0, err
	}
	return out.Bytes(), w, h, nil
}

// sheetMost is how many pictures one sheet holds.
const sheetMost = 16

// showNewPictures shows an engine that sees the pictures made since it was last shown any, all on one sheet, and says
// which is which ("" with none, or when it can't see them).
func (ts *toolSet) showNewPictures(jobs []*engineAssetJob) string {
	if !ts.sees || ts.pictures == nil {
		return ""
	}
	var pics [][]byte
	var names []string
	more := 0 // past what a sheet holds
	for _, j := range jobs {
		j.mu.Lock()
		for _, a := range j.asks {
			if m, ok := j.made[a.Name]; ok && m.Kind == kindPicture && len(m.Data) > 0 && !j.seen[a.Name] {
				if len(pics) == sheetMost {
					more++
					continue
				}
				if j.seen == nil {
					j.seen = map[string]bool{}
				}
				j.seen[a.Name] = true
				pics, names = append(pics, m.Data), append(names, fmt.Sprintf("%d `%s`", len(pics)+1, m.Path))
			}
		}
		j.mu.Unlock()
	}
	if len(pics) == 0 {
		return ""
	}
	data, w, h, err := contactSheet(pics)
	var p SentPicture
	if err == nil {
		p, err = ts.pictures.keep(data, w, h, "", ts.limit)
	}
	if err != nil {
		log.Printf("assets: the sheet of a page's pictures: %v", err)
		return "\nlook_at shows you each of the new ones: " + strings.Join(names, ", ") + "."
	}
	ts.lastPic = &p
	one, rest := len(pics) == 1, ""
	if one {
		names[0] = strings.TrimPrefix(names[0], "1 ")
	}
	if more > 0 {
		if rest = fmt.Sprintf(" %d more are new: the next asset_status shows them.", more); !ts.has("asset_status") {
			rest = fmt.Sprintf(" %d more are new: look_at shows you each.", more)
		}
	}
	return "\nAbove " + map[bool]string{true: "is the new picture", false: "are the new pictures on one sheet, numbered"}[one] + ": " + strings.Join(names, ", ") +
		". Look closely before you build on " + map[bool]string{true: "it", false: "them"}[one] + ": one that came out wrong (a face, a hand, writing) or doesn't fit the page's look is asked for again in other words, by the same name (it takes this one's place), or left out. look_at shows you one large." + rest
}
