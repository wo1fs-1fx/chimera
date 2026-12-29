package main

// Cutting a thing out of a busy picture, before a 3D tool gets it. The tools take away what's round a thing themselves, and
// that goes well on a plain backdrop. In a scene it doesn't: a column in a hall came back as a column-shaped patchwork of
// the hall (Dec 27 2026). macOS can lift the subject out of any picture, as Photos does when one holds a finger on it, and
// its own scripting reaches that, so there's nothing to install: a third of a second, on the Mac itself.
//
// Chimera's own drawings want it as well. Their backdrop is asked for plain, but on Dec 27 2026 five of the 45 on the user's
// shelf stood before a grey that goes from light to dark, and what was cut out there by its colour (cutOut) lacked half of a
// marble torso and had holes in two shrines. macOS cut all five without a fault.
//
// It isn't always right, and it knows: of twelve pieces of the user's pictures it was sure of eleven (0.71 to 0.98) and cut
// those well; the twelfth, 0.56, had lost its top and kept some of the wall. Of 29 whole landscapes it was sure of none. So
// a cut counts only from liftSure on; else, and where there's no macOS, the tool gets the picture as before.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	liftSure  = 0.65
	liftTime  = time.Minute
	liftMost  = 2048 // the longest side a picture is worked on at
	liftLeast = 64   // of what's cut out, in points: a smaller thing gives no shape
	liftRoom  = 0.08 // left round it, as a share of its longer side
	liftPart  = 0.08 // a piece this much smaller than the largest is something else
)

// liftScript asks macOS for what stands out in a picture. It writes the picture as it's meant to be seen, and a mask for
// each thing in it, and says how sure it is.
const liftScript = `ObjC.import("Vision"); ObjC.import("AppKit"); ObjC.import("CoreImage"); ObjC.import("Foundation");
function run(argv) {
  const none = $.NSDictionary.dictionary, err = Ref(), most = Number(argv[2]);
  const save = (ci, file) => $.NSBitmapImageRep.alloc.initWithCIImage(ci).representationUsingTypeProperties(4, none).writeToFileAtomically(file, false);
  let ci = $.CIImage.imageWithContentsOfURLOptions($.NSURL.fileURLWithPath(argv[0]), $.NSDictionary.dictionaryWithObjectForKey(true, $.kCIImageApplyOrientationProperty));
  if (ci.isNil()) return "unread";
  const long = Math.max(Number(ci.extent.size.width), Number(ci.extent.size.height));
  if (!(long > 0)) return "unread";
  if (long > most) ci = ci.imageByApplyingTransformHighQualityDownsample($.CGAffineTransformMakeScale(most / long, most / long), true);
  if (!save(ci, argv[1] + "/picture.png")) return "unwritten";
  const from = $.VNImageRequestHandler.alloc.initWithURLOptions($.NSURL.fileURLWithPath(argv[1] + "/picture.png"), none);
  const ask = $.VNGenerateForegroundInstanceMaskRequest.alloc.init;
  if (!from.performRequestsError($.NSArray.arrayWithObject(ask), err)) return "failed " + ObjC.unwrap(err[0].localizedDescription);
  const seen = ask.results.firstObject;
  if (!seen || seen.isNil()) return "nothing";
  const all = seen.allInstances, n = Math.min(Number(all.count), 12);
  for (let k = 0, i = Number(all.firstIndex); k < n; k++, i = Number(all.indexGreaterThanIndex(i))) {
    const mask = seen.generateScaledMaskForImageForInstancesFromRequestHandlerError($.NSIndexSet.indexSetWithIndex(i), from, err);
    if (!save($.CIImage.imageWithCVPixelBuffer(mask), argv[1] + "/mask" + k + ".png")) return "unwritten";
  }
  return "ok " + n + " " + seen.confidence;
}
`

var (
	errNoLift   = errors.New("nothing here can lift a thing out of a picture")
	errNoThing  = errors.New("nothing stands out in the picture")
	errUnsure   = errors.New("it's not clear what belongs to the thing and what to its surroundings")
	errTooSmall = errors.New("the thing is too small in the picture")
)

// canLift says whether this computer can lift a thing out of a picture.
func canLift() bool { return runtime.GOOS == "darwin" && canUse("osascript") }

// aLift is a thing lifted out of its picture.
type aLift struct {
	plain []byte       // on a plain backdrop, square, with a little room round it: what a 3D tool gets
	clear *image.NRGBA // and with nothing round it, cropped, as cutOut gives it
	sure  float64      // how sure macOS is of it
}

// liftThing cuts the thing that a picture is about out of it. How sure macOS is of it is said also when that's too little
// (errUnsure).
func liftThing(ctx context.Context, data []byte) (l aLift, err error) {
	picture, masks, sure, err := liftMasks(ctx, data)
	if l.sure = sure; err == nil {
		l.plain, l.clear, err = lifted(picture, masks)
	}
	return l, err
}

// whatStandsOut is, for each thing that stands out in a picture, how much of each point is that thing's, whether macOS is sure of it or
// not: of a small thing in a wide scene it never is, and yet cuts it out well (48 paintings, Dec 29 2026; assets_layers_own.go has
// measures of its own).
func whatStandsOut(ctx context.Context, img *image.NRGBA) (things [][]float64, err error) {
	data, err := encodePNG(img)
	if err != nil {
		return nil, err
	}
	_, masks, _, err := liftMasks(ctx, data)
	if errors.Is(err, errNoThing) {
		return nil, nil
	} else if err != nil && !errors.Is(err, errUnsure) {
		return nil, err
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	for _, m := range masks {
		r, much := m.Bounds(), make([]float64, w*h)
		for i := range much {
			much[i] = float64(color.GrayModel.Convert(m.At(r.Min.X+i%w*r.Dx()/w, r.Min.Y+i/w*r.Dy()/h)).(color.Gray).Y) / 255
		}
		things = append(things, much)
	}
	return things, nil
}

// liftMasks has macOS look for what stands out in a picture. masks shows each such thing, on the picture as macOS worked on it. Where
// it isn't sure of them they're there as well, with errUnsure.
func liftMasks(ctx context.Context, data []byte) (picture image.Image, masks []image.Image, sure float64, err error) {
	if !canLift() {
		return nil, nil, 0, errNoLift
	}
	dir, err := os.MkdirTemp("", "chimera-lift-*")
	if err != nil {
		return nil, nil, 0, err
	}
	defer os.RemoveAll(dir)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	in, script := filepath.Join(dir, "in"), filepath.Join(dir, "lift.js")
	for file, b := range map[string][]byte{in: data, script: []byte(liftScript)} {
		if err := os.WriteFile(file, b, 0o600); err != nil {
			return nil, nil, 0, err
		}
	}
	c := &converting{ctx: ctx, dir: dir}
	out, err := c.program(liftTime, nil, "osascript", "-l", "JavaScript", script, in, dir, strconv.Itoa(liftMost))
	if err != nil {
		return nil, nil, 0, err
	}
	return masksIn(dir, string(out))
}

// masksIn reads what the script left in its folder, by what it says of it.
func masksIn(dir, out string) (picture image.Image, masks []image.Image, sure float64, err error) {
	n, sure, said := liftSaid(out)
	if said != nil && !errors.Is(said, errUnsure) {
		return nil, nil, sure, said
	}
	if picture, err = pngFile(filepath.Join(dir, "picture.png")); err != nil {
		return nil, nil, sure, err
	}
	for k := range n {
		m, err := pngFile(filepath.Join(dir, fmt.Sprintf("mask%d.png", k)))
		if err != nil {
			return nil, nil, sure, err
		}
		masks = append(masks, m)
	}
	return picture, masks, sure, said
}

// liftSaid reads what the script says of a picture: how many things stand out in it, and how sure macOS is of them.
func liftSaid(out string) (n int, sure float64, err error) {
	said, rest, _ := strings.Cut(strings.TrimSpace(out), " ")
	switch said {
	case "ok":
	case "nothing":
		return 0, 0, errNoThing
	default:
		return 0, 0, fmt.Errorf("macOS couldn't: %s", shortLine(out, 200))
	}
	many, how, _ := strings.Cut(rest, " ")
	n, _ = strconv.Atoi(many)
	if sure, err = strconv.ParseFloat(how, 64); err != nil || n < 1 {
		return 0, 0, errNoThing
	}
	if sure < liftSure {
		return n, sure, errUnsure
	}
	return n, sure, nil
}

func pngFile(path string) (image.Image, error) {
	b, err := readPlainFile(path, 256<<20)
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(b))
}

// lifted is what the masks show of a picture, on a plain backdrop that it stands out from and with nothing round it.
func lifted(picture image.Image, masks []image.Image) (plain []byte, clear *image.NRGBA, err error) {
	b := picture.Bounds()
	w, h := b.Dx(), b.Dy()
	full := make([]uint8, w*h)
	sizes := make([]int, len(masks))
	each := make([][]uint8, len(masks))
	for k, m := range masks {
		r := m.Bounds()
		each[k] = make([]uint8, w*h)
		for y := range h {
			for x := range w {
				v := color.GrayModel.Convert(m.At(r.Min.X+x*r.Dx()/w, r.Min.Y+y*r.Dy()/h)).(color.Gray).Y
				if each[k][y*w+x] = v; v > 127 {
					sizes[k]++
				}
			}
		}
	}
	most := slices.Max(sizes)
	for k := range masks {
		if float64(sizes[k]) < liftPart*float64(most) {
			continue
		}
		for i, v := range each[k] {
			full[i] = max(full[i], v)
		}
	}
	box := image.Rectangle{Min: image.Point{X: w, Y: h}}
	var light float64
	rim := 0
	for y := range h {
		for x := range w {
			i := y*w + x
			if full[i] < 128 {
				continue
			}
			box.Min.X, box.Min.Y = min(box.Min.X, x), min(box.Min.Y, y)
			box.Max.X, box.Max.Y = max(box.Max.X, x+1), max(box.Max.Y, y+1)
			if x == 0 || y == 0 || x == w-1 || y == h-1 || full[i-1] < 128 || full[i+1] < 128 || full[i-w] < 128 || full[i+w] < 128 {
				light += float64(color.GrayModel.Convert(picture.At(b.Min.X+x, b.Min.Y+y)).(color.Gray).Y)
				rim++
			}
		}
	}
	if rim == 0 || max(box.Dx(), box.Dy()) < liftLeast {
		return nil, nil, errTooSmall
	}
	back := color.NRGBA{214, 217, 219, 255}
	if l := light / float64(rim); l > 190 { // a white thing: its edge would be lost
		back = color.NRGBA{118, 120, 122, 255}
	}
	side := int(float64(max(box.Dx(), box.Dy()))*(1+2*liftRoom) + 0.5)
	ox, oy := (side-box.Dx())/2-box.Min.X, (side-box.Dy())/2-box.Min.Y
	out := image.NewNRGBA(image.Rect(0, 0, side, side))
	for i := 0; i < len(out.Pix); i += 4 {
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = back.R, back.G, back.B, 255
	}
	clear = image.NewNRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
	outside := make([]bool, box.Dx()*box.Dy())
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			a := float64(full[y*w+x]) / 255
			outside[(y-box.Min.Y)*box.Dx()+x-box.Min.X] = a < 0.5
			if a == 0 {
				continue
			}
			c := color.NRGBAModel.Convert(picture.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			out.SetNRGBA(x+ox, y+oy, color.NRGBA{mixed8(c.R, back.R, a), mixed8(c.G, back.G, a), mixed8(c.B, back.B, a), 255})
			c.A = full[y*w+x]
			clear.SetNRGBA(x-box.Min.X, y-box.Min.Y, c)
		}
	}
	bleed(clear, outside, 6) // the colour of its rim is its own, not that of what was behind it
	plain, err = encodePNG(out)
	return plain, clear, err
}

func mixed8(a, b uint8, k float64) uint8 { return uint8(float64(a)*k + float64(b)*(1-k) + 0.5) }

// ---------- for a 3D tool ----------

const (
	// How much of a picture's edge is near to one tone, of 256, where its backdrop is even. Of the user's twelve pieces of
	// scenes the most even had 0.81; of 84 drawings on their shelf 79 had 0.94 or more, and the other five are those above.
	evenTone  = 24
	evenShare = 0.94

	liftedNote = "What's round it was cut away first, by macOS."
	unsureNote = "What's round it couldn't be cut away cleanly, so the tool got the picture as it is: one that shows the thing by itself, or a closer crop of it, gives a better model."
)

// shapesOneThing says whether a Head makes a model of the one thing a picture shows, and so wants that alone in it. One that
// rebuilds a whole room, turns a picture into points or holds a drawing against its template wants all of it.
func shapesOneThing(p PluginCandidate) bool {
	return producesKind(p, "model/") && slices.ContainsFunc(p.Caps, func(c string) bool {
		return c == "image-to-3d" || c == "mesh-gen" || c == "textured-3d" || c == "picture-to-3d"
	}) || cutsItsOwn(p)
}

// thingAlone readies a picture for a Head that makes a model of what it shows. Off an even backdrop the Head takes it
// itself, as before. note is what's said of it on the reply.
func thingAlone(ctx context.Context, data []byte) (cut []byte, note string) {
	if !canLift() || seeThrough(data) || evenBackdrop(data) {
		return nil, ""
	}
	l, err := liftThing(ctx, data)
	switch {
	case err == nil:
		return l.plain, liftedNote
	case errors.Is(err, errUnsure), errors.Is(err, errNoThing), errors.Is(err, errTooSmall):
		return nil, unsureNote
	}
	log.Printf("assets: a thing couldn't be lifted out of its picture (%.2f): %v", l.sure, err)
	return nil, ""
}

// evenBackdrop says whether a picture's edge is of one tone nearly all round, as of a thing that was drawn or photographed
// by itself. cutAway's own measure follows a sky from light to dark, and calls that plain as well.
func evenBackdrop(data []byte) bool {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	b := img.Bounds()
	if b.Dx() < 8 || b.Dy() < 8 {
		return false
	}
	var ch [3][]int
	at := func(x, y int) {
		c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
		for i, v := range [3]uint8{c.R, c.G, c.B} {
			ch[i] = append(ch[i], int(v))
		}
	}
	for x := range b.Dx() {
		at(x, 0)
		at(x, b.Dy()-1)
	}
	for y := range b.Dy() {
		at(0, y)
		at(b.Dx()-1, y)
	}
	var mid [3]int
	for i := range ch {
		s := slices.Clone(ch[i])
		slices.Sort(s)
		mid[i] = s[len(s)/2]
	}
	even := 0
	for k := range ch[0] {
		if max(abs(ch[0][k]-mid[0]), abs(ch[1][k]-mid[1]), abs(ch[2][k]-mid[2])) <= evenTone {
			even++
		}
	}
	return float64(even) >= evenShare*float64(len(ch[0]))
}

// seeThrough says whether a picture was cut out before: a good part of it is see-through.
func seeThrough(data []byte) bool {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	if o, ok := img.(interface{ Opaque() bool }); ok && o.Opaque() {
		return false
	}
	b, clear := img.Bounds(), 0
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			if _, _, _, a := img.At(x, y).RGBA(); a < 0x8000 {
				clear++
			}
		}
	}
	return clear*16 > b.Dx()*b.Dy()/20
}
