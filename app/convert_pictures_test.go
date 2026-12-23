package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/gif"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// hugeTIFF is a black and white TIFF of w × h pixels in a few KB: all of its strips are the same one.
func hugeTIFF(t *testing.T, w, h int) string {
	t.Helper()
	const rows = 500
	if h%rows != 0 {
		t.Fatalf("%d isn't a number of %ds", h, rows)
	}
	var strip bytes.Buffer
	z := zlib.NewWriter(&strip)
	_, _ = z.Write(bytes.Repeat([]byte{0xF0}, (w+7)/8*rows))
	z.Close()
	le, n := binary.LittleEndian, h/rows
	b := append([]byte("II*\x00\x00\x00\x00\x00"), strip.Bytes()...)
	if len(b)%2 == 1 {
		b = append(b, 0)
	}
	at := len(b)
	for range n {
		b = le.AppendUint32(b, 8)
	}
	sizes := len(b)
	for range n {
		b = le.AppendUint32(b, uint32(strip.Len()))
	}
	le.PutUint32(b[4:], uint32(len(b)))
	tags := [][4]int{{256, 4, 1, w}, {257, 4, 1, h}, {258, 3, 1, 1}, {259, 3, 1, 8}, {262, 3, 1, 1}, {273, 4, n, at}, {277, 3, 1, 1}, {278, 4, 1, rows}, {279, 4, n, sizes}}
	b = le.AppendUint16(b, uint16(len(tags)))
	for _, g := range tags {
		b = le.AppendUint32(le.AppendUint32(le.AppendUint16(le.AppendUint16(b, uint16(g[0])), uint16(g[1])), uint32(g[2])), uint32(g[3]))
	}
	return string(le.AppendUint32(b, 0))
}

// emptyPNG says it's w × h pixels, and has none.
func emptyPNG(w, h uint32) string {
	chunk := func(kind string, d []byte) string {
		out := append(append(binary.BigEndian.AppendUint32(nil, uint32(len(d))), kind...), d...)
		return string(binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[4:])))
	}
	head := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, w), h)
	return "\x89PNG\r\n\x1a\n" + chunk("IHDR", append(head, 8, 6, 0, 0, 0)) + chunk("IDAT", []byte("x")) + chunk("IEND", nil)
}

// How big a picture is is known before anything unpacks it, whatever its file's beginning says, and also when it
// only stands in a document.
func TestAPicturesSizeIsKnownFirst(t *testing.T) {
	t.Run("sides past what numbers can multiply", func(t *testing.T) {
		onlyGo(t)
		b := newDeskBench(t)
		b.put(chatHome+"/odd.png", emptyPNG(1<<32-1, 1<<32-1))
		b.put(chatHome+"/odd.md", "# Plan\n\n![Plan](odd.png)\n")
		if res, _, bad, _ := b.convert(`{"path": "odd.png", "save_as": "x.jpg"}`); !bad || !strings.Contains(res, "`odd.png` is 4,294,967,295 × 4,294,967,295 pixels, too big a picture to work on here") {
			t.Errorf("%s", res)
		}
		if res, _, bad, _ := b.convert(`{"path": "odd.md", "save_as": "x.docx"}`); bad || !strings.Contains(res, "The picture `odd.png` isn't in it: it's too big a picture to work on here") {
			t.Errorf("%s", res)
		}
	})
	t.Run("told by sips, fenced in and from a copy", func(t *testing.T) {
		if runtime.GOOS == "linux" {
			t.Skip("bubblewrap empties the folder the stand-in tells of its calls in")
		}
		asked := fakePrograms(t, map[string]string{"sips": `printf '%s\n' "$last" "  pixelWidth: 60000" "  pixelHeight: 60000"`})
		b := newDeskBench(t)
		b.put(chatHome+"/scan.tif", "II*\x00"+strings.Repeat("\x00", 100))
		res, _, bad, _ := b.convert(`{"path": "scan.tif", "save_as": "scan.png"}`)
		if !bad || !strings.Contains(res, "`scan.tif` is 60,000 × 60,000 pixels, too big a picture to work on here") {
			t.Fatalf("%s", res)
		}
		if calls := asked("sips"); len(calls) != 1 || !strings.HasPrefix(calls[0], "-g pixelWidth -g pixelHeight ") || !strings.HasSuffix(calls[0], "/in0.tif") || strings.Contains(calls[0], "scan") {
			t.Errorf("%q", calls)
		}
	})
	t.Run("where ffmpeg reads it", func(t *testing.T) {
		if runtime.GOOS == "linux" {
			t.Skip("bubblewrap empties the folder the stand-in tells of its calls in")
		}
		asked := fakePrograms(t, map[string]string{"ffmpeg": "exit 1"})
		b := newDeskBench(t)
		b.put(chatHome+"/scan.tif", "II*\x00"+strings.Repeat("\x00", 100))
		b.convert(`{"path": "scan.tif", "save_as": "scan.png"}`)
		if calls := asked("ffmpeg"); len(calls) != 1 || !strings.Contains(calls[0], "-max_pixels 300000000 -i ") {
			t.Errorf("%q", calls)
		}
	})
	t.Run("by a Mac's own sips", func(t *testing.T) {
		if runtime.GOOS != "darwin" {
			t.Skip("needs a Mac")
		}
		noFFmpeg(t)
		b := newDeskBench(t)
		b.put(chatHome+"/huge.tif", hugeTIFF(t, 20_000, 20_000))
		b.put(chatHome+"/plan.tif", hugeTIFF(t, 10_000, 8_000))
		b.put(chatHome+"/plan.md", "# Plan\n\n![Plan](huge.tif)\n\n![Plan](plan.tif)\n")
		if res, _, bad, _ := b.convert(`{"path": "huge.tif", "save_as": "huge.png"}`); !bad || !strings.Contains(res, "`huge.tif` is 20,000 × 20,000 pixels, too big a picture to work on here") {
			t.Errorf("%s", res)
		}
		if res, _, bad, _ := b.convert(`{"path": "plan.md", "save_as": "plan.docx"}`); bad || !strings.Contains(res, "with a heading and a picture") || !strings.Contains(res, "The picture `huge.tif` isn't in it: it's too big a picture to work on here") {
			t.Errorf("%s", res)
		}
		// An honest scan of a big plan, more than Go takes whole, still goes into a PDF.
		if res, _, bad, _ := b.convert(`{"path": "plan.tif", "save_as": "plan.pdf"}`); bad || !strings.Contains(res, "a PDF of 1 page") || !strings.Contains(res, "a TIFF picture, 10000 × 8000") {
			t.Errorf("%s", res)
		}
	})
}

// movingGIF is a GIF of many pictures of w × h pixels.
func movingGIF(t *testing.T, many, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := writeGIF(&b, slices.Repeat([]*image.Paletted{gifPicture(block(w, h, orange, blue))}, many), 5); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// A picture made wider gets higher with it: one of a tall narrow strip would be billions of pixels, and a moving one
// is all of its pictures.
func TestAWidthHasItsLimits(t *testing.T) {
	strip := func(w, h, turn int) string {
		var j bytes.Buffer
		if err := jpeg.Encode(&j, block(w, h, orange, blue), nil); err != nil {
			t.Fatal(err)
		}
		return string(append(append(append([]byte(nil), j.Bytes()[:2]...), vmcExifTurn(turn)...), j.Bytes()[2:]...))
	}
	check := func(t *testing.T) {
		b := newDeskBench(t)
		b.put(chatHome+"/strip.png", string(pngOf(t, block(1, 1080, orange, blue))))
		b.put(chatHome+"/line.png", string(pngOf(t, block(1080, 1, orange, blue))))
		b.put(chatHome+"/tower.png", string(pngOf(t, block(2, 65_600, orange, blue))))
		b.put(chatHome+"/lying.jpg", strip(1080, 8, 6)) // 8 × 1080 as it's seen
		b.put(chatHome+"/standing.jpg", strip(8, 1080, 6))
		b.put(chatHome+"/tall.gif", movingGIF(t, 3, 10, 1000))
		b.put(chatHome+"/many.gif", movingGIF(t, 60, 100, 100))
		b.put(chatHome+"/one.png", string(pngOf(t, block(100, 100, orange, blue))))
		for i := range 40 {
			b.put(chatHome+"/shots/"+strings.Repeat("s", i+1)+".png", string(pngOf(t, block(10, 10, orange, blue))))
		}
		for args, says := range map[string]string{ // each only just too much, so that a build without the limit doesn't fill the memory
			`{"path": "tower.png", "save_as": "m.gif"}`:                                       "it's 2 × 65,600 pixels that way, and a .gif file's sides end at 65,535: .png takes it",
			`{"path": "tower.png", "save_as": "n.jpg"}`:                                       "it's 2 × 65,600 pixels that way, and a .jpg file's sides end at 65,535: .png takes it",
			`{"path": "tower.png", "save_as": "o.jpg", "width": 1}`:                           "",
			`{"path": "tower.png", "save_as": "p.png", "width": 1}`:                           "",
			`{"path": "strip.png", "save_as": "q.gif", "width": 61}`:                          "it's 61 × 65,880 pixels that way, and a .gif file's sides end at 65,535: .png takes it",
			`{"path": "tall.gif", "save_as": "r.gif", "width": 660}`:                          "it's 660 × 66,000 pixels that way, and a .gif file's sides end at 65,535: .png takes it",
			`{"path": "tower.png", "save_as": "s.pdf"}`:                                       "",
			`{"path": "strip.png", "save_as": "a.jpg", "width": 600}`:                         "600 pixels wide it would be 648,000 high, too big a picture to make here",
			`{"path": "strip.png", "save_as": "b.png", "width": 600}`:                         "600 pixels wide it would be 648,000 high, too big a picture to make here",
			`{"path": "line.png", "save_as": "c.jpg", "width": 1920}`:                         "",
			`{"path": "lying.jpg", "save_as": "d.jpg", "width": 1600}`:                        "1,600 pixels wide it would be 216,000 high, too big a picture to make here",
			`{"path": "lying.jpg", "save_as": "e.png", "width": 1600}`:                        "1,600 pixels wide it would be 216,000 high, too big a picture to make here",
			`{"path": "standing.jpg", "save_as": "f.jpg", "width": 1600}`:                     "",
			`{"path": "tall.gif", "save_as": "g.gif", "width": 1000}`:                         "1,000 pixels wide it would be 100,000 high, too big a picture to make here",
			`{"path": "tall.gif", "save_as": "h.gif", "width": 20}`:                           "",
			`{"path": "many.gif", "save_as": "i.gif", "width": 2500}`:                         "2,500 pixels wide it would be 2,500 high, too big a picture to make here", // 60 of them
			`{"path": "shots/*.png", "join": ["one.png"], "save_as": "j.gif", "width": 3000}`: "3,000 pixels wide it would be 3,000 high, too big a picture to make here",
			`{"path": "strip.png", "join": ["one.png"], "save_as": "k.gif", "width": 300}`:    "300 pixels wide it would be 324,000 high, too big a picture to make here",
			`{"path": "shots/*.png", "join": ["one.png"], "save_as": "l.gif", "width": 30}`:   "",
		} {
			if res, _, bad, _ := b.convert(args); bad != (says != "") || !strings.Contains(res, says) {
				t.Errorf("%s: %s", args, res)
			}
		}
		if s := b.read(chatHome + "/s.pdf"); !strings.Contains(s, "/Width 1 /Height 65535 ") {
			t.Error("the tower's PDF doesn't hold it as high as a JPEG goes")
		}
		if g, err := gif.DecodeAll(strings.NewReader(b.read(chatHome + "/l.gif"))); err != nil || len(g.Image) != 41 || g.Config.Width != 30 {
			t.Errorf("the GIF of all of them: %v", err)
		}
	}
	t.Run("in Go", func(t *testing.T) { onlyGo(t); check(t) })
	t.Run("by a Mac's own tools", func(t *testing.T) {
		if runtime.GOOS != "darwin" {
			t.Skip("needs a Mac")
		}
		noFFmpeg(t)
		check(t)
	})
}

// videoFile is an MP4 or MOV that says how big and how long it is, and has nothing to see.
func videoFile(w, h int, secs float64) string {
	mvhd, tkhd := make([]byte, 100), make([]byte, 84)
	binary.BigEndian.PutUint32(mvhd[12:], 1000)
	binary.BigEndian.PutUint32(mvhd[16:], uint32(secs*1000))
	binary.BigEndian.PutUint32(tkhd[40:], 0x00010000)
	binary.BigEndian.PutUint32(tkhd[56:], 0x00010000)
	binary.BigEndian.PutUint32(tkhd[72:], 0x40000000)
	binary.BigEndian.PutUint32(tkhd[76:], uint32(w)<<16)
	binary.BigEndian.PutUint32(tkhd[80:], uint32(h)<<16)
	return string(bytes.Join([][]byte{mp4Box("ftyp", []byte("qt  \x00\x00\x02\x00qt  ")), mp4Box("mdat", make([]byte, 64)), mp4Box("moov", mp4Box("mvhd", mvhd), mp4Box("trak", mp4Box("tkhd", tkhd)))}, nil))
}

// A still of a 4K video is as sharp as the video, where the Mac makes it one the hidden Chrome plays, and a GIF of
// more than fits is refused before anything is made of it.
func TestHowBigAVideosPicturesAre(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("bubblewrap empties the folder the stand-in tells of its calls in")
	}
	asked := fakePrograms(t, map[string]string{"avconvert": "exit 1", "sips": "exit 1"})
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
	b := newDeskBench(t)
	t.Setenv("CHIMERA_CHROME", b.put("chrome", "#!/bin/bash\nexit 1\n")) // one that draws nothing
	b.put(chatHome+"/clip.mov", videoFile(3840, 2160, 12))
	b.put(chatHome+"/upright.mov", videoFile(2160, 3840, 12))
	b.put(chatHome+"/small.mov", videoFile(1920, 1080, 12))
	for args, preset := range map[string]string{
		`{"path": "clip.mov", "save_as": "a.png"}`:                   "Preset3840x2160",
		`{"path": "clip.mov", "save_as": "a.png", "width": 2500}`:    "Preset3840x2160",
		`{"path": "clip.mov", "save_as": "a.png", "width": 640}`:     "Preset1920x1080",
		`{"path": "clip.mov", "save_as": "a.gif"}`:                   "Preset1920x1080",
		`{"path": "upright.mov", "save_as": "a.png", "width": 1200}`: "Preset3840x2160",
		`{"path": "upright.mov", "save_as": "a.png", "width": 1000}`: "Preset1920x1080",
		`{"path": "small.mov", "save_as": "a.png"}`:                  "Preset1920x1080",
	} {
		b.convert(args)
		if calls := asked("avconvert"); len(calls) != 1 || !strings.Contains(calls[0], "--preset "+preset+" ") {
			t.Errorf("%s: %q", args, calls)
		}
	}
	// Only the part that's looked at is made anew.
	for args, part := range map[string]string{
		`{"path": "clip.mov", "save_as": "a.png"}`:                               "--start 0.000 --duration 2.000 ",
		`{"path": "clip.mov", "save_as": "a.png", "keep_from": 5}`:               "--start 4.000 --duration 3.000 ",
		`{"path": "clip.mov", "save_as": "a.gif", "keep_from": 4, "keep_to": 5}`: "--start 3.000 --duration 3.9",
	} {
		b.convert(args)
		if calls := asked("avconvert"); len(calls) != 1 || !strings.Contains(calls[0], part) {
			t.Errorf("%s: %q", args, calls)
		}
	}
	for args, says := range map[string]string{
		`{"path": "clip.mov", "save_as": "a.gif", "keep_to": 12, "width": 3840}`: "150 pictures of it, 3,840 pixels wide, are more than a GIF made here holds: a smaller width would do",
		`{"path": "upright.mov", "save_as": "a.png", "width": 9000}`:             "9,000 pixels wide it would be 16,000 high, too big a picture to make here",
	} {
		if res, _, bad, _ := b.convert(args); !bad || !strings.Contains(res, says) || len(asked("avconvert")) != 0 {
			t.Errorf("%s: %s", args, res)
		}
	}
}

// A PDF of photos holds one of them at a time: each is in the file before the next is asked for.
func TestAPhotoPDFHoldsOnePhotoAtATime(t *testing.T) {
	var out bytes.Buffer
	photo := func(i int) []byte { return bytes.Repeat([]byte{byte('a' + i)}, 100_000) }
	err := picturesAsPDF(&out, 4, func(i int) (picPage, error) {
		if i > 0 && out.Len() < i*len(photo(0)) {
			t.Errorf("photo %d is asked for with %d bytes written", i+1, out.Len())
		}
		return picPage{photo(i), 400, 300 + 200*(i%2), i == 2}, nil
	})
	if err != nil || strings.Count(out.String(), "/Filter /DCTDecode /Length 100000 >>") != 4 || strings.Count(out.String(), "/DeviceGray") != 1 || !bytes.Contains(out.Bytes(), photo(3)) {
		t.Fatalf("%v, %d bytes", err, out.Len())
	}
	if got := pdfFacts(t, out.Bytes()); !slices.Equal(got, []string{"on its side", "upright", "on its side", "upright"}) {
		t.Errorf("the pages are %q", got)
	}
	gone := errors.New("gone")
	if err := picturesAsPDF(&out, 2, func(i int) (picPage, error) { return picPage{}, gone }); !errors.Is(err, gone) {
		t.Errorf("%v", err)
	}
}

// A page of a PDF is drawn as wide as asked, and a long narrow one (a till's receipt) only as wide as its height
// lets it be: at the usual width it could take all of the memory.
func TestALongNarrowPageIsDrawnAsWideAsFits(t *testing.T) {
	page := func(box string) string { // as long as the one it takes the place of, so the PDF's list of parts holds
		return strings.Replace(string(pdfOf("0.9 0.4 0.1 rg 0 0 90 300 re f")), "[0 0 612 792]", box, 1)
	}
	t.Run("by a Mac's PDF kit", func(t *testing.T) {
		if runtime.GOOS != "darwin" {
			t.Skip("needs a Mac")
		}
		noFFmpeg(t)
		b := newDeskBench(t)
		b.put(chatHome+"/receipt.pdf", page("[0 0 90 5000]"))
		b.put(chatHome+"/letter.pdf", page("[0 0 612 792]"))
		b.put(chatHome+"/roll.pdf", page("[0 0 2 14000]"))
		for args, says := range map[string]string{
			`{"path": "receipt.pdf", "save_as": "a.png"}`:                "a PNG picture, 1039 × 5772",
			`{"path": "receipt.pdf", "save_as": "b.png", "width": 2000}`: "The page is long and narrow, so a picture of it made here is 1,039 pixels wide at most.",
			`{"path": "receipt.pdf", "save_as": "c.png", "width": 300}`:  "a PNG picture, 300 × 1666",
			`{"path": "letter.pdf", "save_as": "e.png", "width": 2000}`:  "a PNG picture, 2000 × 2588",
			`{"path": "roll.pdf", "save_as": "f.jpg", "width": 10}`:      "The page is long and narrow, so a picture of it made here is 9 pixels wide at most.",
		} {
			if res, _, bad, _ := b.convert(args); bad || !strings.Contains(res, says) || strings.Contains(res, "long and narrow") != strings.Contains(says, "long and narrow") {
				t.Errorf("%s: %s", args, res)
			}
		}
	})
	t.Run("by poppler", func(t *testing.T) {
		if runtime.GOOS == "linux" {
			t.Skip("bubblewrap empties the folder the stand-ins tell of their calls in")
		}
		asked := fakePrograms(t, map[string]string{"pdftoppm": "exit 1",
			"pdfinfo": `case "$*" in *" 2 "*) printf 'Pages:          3\nPage    2 size:      5000 x 90.0 pts\nPage    2 rot:       270\n';; *) printf 'Pages:          3\nPage size:      612 x 792 pts (letter)\nPage rot:       0\n';; esac`})
		b := newDeskBench(t)
		b.put(chatHome+"/receipt.pdf", page("[0 0 90 5000]"))
		for args, wide := range map[string]string{`{"path": "receipt.pdf", "save_as": "a.png", "keep_from": 2, "keep_to": 2}`: " -scale-to-x 1039 ", `{"path": "receipt.pdf", "save_as": "a.png", "keep_from": 1, "keep_to": 1}`: " -scale-to-x 1600 "} {
			b.convert(args)
			if calls := asked("pdftoppm"); len(calls) != 1 || !strings.Contains(calls[0], wide) {
				t.Errorf("%s: %q", args, calls)
			}
		}
	})
}

// A still of a video the Mac first makes anew in part is the picture at the moment asked for.
func TestAStillIsOfItsMoment(t *testing.T) {
	if runtime.GOOS != "darwin" || chromePath() == "" {
		t.Skip("needs a Mac and a Chrome")
	}
	noFFmpeg(t)
	b := newDeskBench(t)
	clip, err := os.ReadFile(filepath.Join("web", "chimera-3d", "hevc", "logo_spin_loop.mov"))
	if err != nil {
		t.Fatal(err)
	}
	b.put(chatHome+"/spin.mov", string(clip))
	b.made(`{"path": "spin.mov", "save_as": "whole.mp4"}`, "whole.mp4") // the hidden Chrome shows this one as it is
	still := func(of, at string) image.Image {
		return drawnFrom(t, b.made(`{"path": "`+of+`", "save_as": "`+at+` `+of+`.png", "keep_from": `+at+`, "width": 200}`, at+" "+of+".png"))
	}
	apart := func(x, y image.Image) float64 {
		sum := 0.0
		for i := range 200 * 200 {
			r, g, _, _ := x.At(i%200, i/200).RGBA()
			r2, g2, _, _ := y.At(i%200, i/200).RGBA()
			sum += math.Abs(float64(r)-float64(r2)) + math.Abs(float64(g)-float64(g2))
		}
		return sum / (2 * 200 * 200 * 257)
	}
	want := still("whole.mp4", "1.42")
	if d, other := apart(still("spin.mov", "1.42"), want), apart(still("whole.mp4", "1"), want); d > 1 || other < 3 {
		t.Errorf("it's %.2f apart from the picture at that moment, and one at another moment %.2f", d, other)
	}
}
