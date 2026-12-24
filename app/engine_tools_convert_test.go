package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const chatHome = "Documents/Chimera/My chat"

// convert calls convert_file.
func (b *deskBench) convert(args string) (res, shown string, bad bool, asked []Ask) {
	b.t.Helper()
	return b.call("convert_file", args)
}

// made converts a file in the chat's folder and gives what was made.
func (b *deskBench) made(args, name string) []byte {
	b.t.Helper()
	res, _, bad, asked := b.convert(args)
	d, err := os.ReadFile(filepath.Join(b.folder, name))
	if bad || err != nil || len(asked) > 0 {
		b.t.Fatalf("%s: %s (%v, asked %d times)", args, res, err, len(asked))
	}
	return d
}

// onlyGo takes every program away: no sips, no ffmpeg, no Chrome.
func onlyGo(t *testing.T) {
	was := convertProgram
	convertProgram = func(string) string { return "" }
	t.Cleanup(func() { convertProgram = was })
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
}

// block is a picture of one colour with a block of another in its top left corner.
func block(w, h int, back, corner color.Color) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(back), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, w/4, h/4), image.NewUniform(corner), image.Point{}, draw.Src)
	return img
}

var (
	orange = color.NRGBA{230, 120, 40, 255}
	blue   = color.NRGBA{20, 60, 200, 255}
	clear0 = color.NRGBA{}
)

// about says whether a picture's pixel is about a colour.
func about(img image.Image, x, y int, want color.NRGBA) bool {
	r, g, b, _ := img.At(img.Bounds().Min.X+x, img.Bounds().Min.Y+y).RGBA()
	off := func(a uint32, b uint8) float64 { return math.Abs(float64(a>>8) - float64(b)) }
	return off(r, want.R) < 14 && off(g, want.G) < 14 && off(b, want.B) < 14
}

func drawnFrom(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// turnedJPEG is a picture its camera held on its side (EXIF 6): 80 × 40 in the file, 40 × 80 as it's seen, with the
// blue corner at the top right.
func turnedJPEG(t *testing.T) string {
	var j bytes.Buffer
	if err := jpeg.Encode(&j, block(80, 40, orange, blue), &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return string(append(append(append([]byte(nil), j.Bytes()[:2]...), vmcExifTurn(6)...), j.Bytes()[2:]...))
}

func TestPicturesAreConvertedWithNothingButGo(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	b.put(chatHome+"/logo.png", string(pngOf(t, block(80, 40, clear0, blue))))
	b.put(chatHome+"/side.jpg", turnedJPEG(t))
	b.put(chatHome+"/plain.png", string(pngOf(t, block(80, 40, orange, blue))))

	// A see-through picture gets white behind it in a JPEG, and the model hears that.
	res, line, bad, asked := b.convert(`{"path": "logo.png", "save_as": "logo.jpg"}`)
	if bad || len(asked) > 0 || !strings.HasPrefix(res, "Made `logo.jpg` in this chat's folder: a JPEG picture, 80 × 40, ") || !strings.Contains(res, "A JPEG can't be see-through, so what was is white now.") || !strings.HasPrefix(line, "Made `logo.jpg` (JPEG picture, 80 × 40, ") {
		t.Fatalf("%s | %s", res, line)
	}
	if img := drawnFrom(t, []byte(b.read(chatHome+"/logo.jpg"))); !about(img, 60, 30, color.NRGBA{255, 255, 255, 255}) || !about(img, 5, 3, blue) {
		t.Fatal("not on white")
	}
	// The way a camera was held: upright in a format that can't say it, at the width as it's seen.
	img := drawnFrom(t, b.made(`{"path": "side.jpg", "save_as": "side.png"}`, "side.png"))
	if img.Bounds().Dx() != 40 || img.Bounds().Dy() != 80 || !about(img, 37, 4, blue) || !about(img, 4, 4, orange) {
		t.Fatalf("not turned upright: %v", img.Bounds())
	}
	if img := drawnFrom(t, b.made(`{"path": "side.jpg", "save_as": "small.jpg", "width": 20}`, "small.jpg")); img.Bounds().Dx() != 20 || img.Bounds().Dy() != 40 {
		t.Fatalf("20 wide came out %v", img.Bounds())
	}
	// A GIF keeps its colours and what's see-through.
	g, err := gif.DecodeAll(bytes.NewReader(b.made(`{"path": "logo.png", "save_as": "logo.gif"}`, "logo.gif")))
	if err != nil || len(g.Image) != 1 || !about(g.Image[0], 5, 3, blue) {
		t.Fatalf("the GIF: %v", err)
	}
	if _, _, _, a := g.Image[0].At(60, 30).RGBA(); a != 0 {
		t.Fatal("the GIF isn't see-through")
	}
	// An icon has its sizes, square, with the picture whole in the middle.
	ico := b.made(`{"path": "plain.png", "save_as": "plain.ico"}`, "plain.ico")
	if n := binary.LittleEndian.Uint16(ico[4:]); n != 6 {
		t.Fatalf("%d sizes", n)
	}
	for i, side := range []int{16, 32, 48, 64, 128, 256} {
		e := ico[6+16*i:]
		size, at := binary.LittleEndian.Uint32(e[8:]), binary.LittleEndian.Uint32(e[12:])
		img := drawnFrom(t, ico[at:at+size])
		if img.Bounds().Dx() != side || img.Bounds().Dy() != side || int(e[0]) != side%256 {
			t.Fatalf("size %d is %v", side, img.Bounds())
		}
		if _, _, _, a := img.At(side/2, 0).RGBA(); a != 0 || !about(img, side/2, side/2, orange) {
			t.Fatalf("size %d isn't the picture in the middle", side)
		}
	}
	icns := b.made(`{"path": "plain.png", "save_as": "plain.icns"}`, "plain.icns")
	if string(icns[:4]) != "icns" || int(binary.BigEndian.Uint32(icns[4:])) != len(icns) {
		t.Fatal("the .icns's length is wrong")
	}
	for at, n := 8, 0; at < len(icns); n++ {
		size := int(binary.BigEndian.Uint32(icns[at+4:]))
		if img, err := png.Decode(bytes.NewReader(icns[at+8 : at+size])); err != nil || img.Bounds().Dx() < 32 {
			t.Fatalf("part %d: %v", n, err)
		}
		at += size
	}
	// What can't be made here, with what can; the same again; a name that's taken; only a format.
	for args, want := range map[string]string{
		`{"path": "plain.png", "save_as": "x.heic"}`:                                       "No .heic from a picture on this computer. What works here: .jpg, .png, .gif, .ico, .icns, .pdf.",
		`{"path": "plain.png", "save_as": "x.mp3"}`:                                        "No .mp3 from a picture on this computer. What works here: .jpg,",
		`{"path": "plain.png", "save_as": "x.png"}`:                                        "`x.png` wasn't made: nothing about it would change: give a width for a smaller one, or another ending.",
		`{"path": "plain.png", "save_as": "x.xyz"}`:                                        "No .xyz from a picture on this computer.",
		`{"path": "plain.png", "save_as": "x"}`:                                            "save_as needs the new file's whole name with its ending, which says the format: `x/plain.pdf`, say.",
		`{"path": "gone.png", "save_as": "x.jpg"}`:                                         "There's no `gone.png` in this chat's folder.",
		`{"path": ".", "save_as": "x.jpg"}`:                                                "path has to be a file",
		`{"path": "plain.png"}`:                                                            `Say the file to start from and the new one's name, like {"path": "photo.heic", "save_as": "photo.jpg"}.`,
		`{"path": "plain.png", "save_as": ".x.jpg"}`:                                       "hidden",
		`{"path": "plain.png", "save_as": "x.jpg", "width": 99999}`:                        "a width is from 1 to 16,384 pixels",
		`{"path": "plain.png", "join": ["logo.png"], "save_as": "x.jpg"}`:                  "several pictures go into one .pdf, a page each, or one .gif, which shows them in turn; `*.jpg` as save_as makes one of each.",
		`{"path": "plain.png", "save_as": "x.jpg", "keep_from": 5, "keep_to": 2}`:          "keep_to (2) has to come after keep_from (5)",
		`{"path": "notes.md", "save_as": "notes.pdf"}`:                                     "No .pdf from a document on this computer (there's no Chrome (or Chromium, or Edge) on this computer, which Chimera prints PDFs with). What works here: ",
		`{"path": "plain.png", "join": ["notes.md"], "save_as": "x.gif"}`:                  "these can't be joined into one .gif file.",
		`{"path": "a photo of my dog.pages", "save_as": "dog.pdf"}`:                        "There's no `a photo of my dog.pages`",
		`{"path": "plain.png", "save_as": "CLAUDE.md.pdf/../CLAUDE.md", "width": 10}`:      "",
		`{"path": "plain.png", "save_as": "` + strings.Repeat("very long ", 40) + `.jpg"}`: "",
	} {
		if res, _, bad, _ := b.convert(args); !bad || !strings.Contains(res, want) {
			t.Errorf("%s: %q lacks %q", args, res, want)
		}
	}
	b.put(chatHome+"/logo.jpg", b.read(chatHome+"/logo.jpg")+" ") // changed since it was made: somebody else's now
	res, _, bad, _ = b.convert(`{"path": "plain.png", "save_as": "logo.jpg"}`)
	if bad || !strings.HasPrefix(res, "Made `logo 2.jpg` in this chat's folder") || !strings.Contains(res, "That name was taken, so it has a number.") {
		t.Fatalf("%s", res)
	}
	if res, _, _, _ = b.convert(`{"path": "plain.png", "save_as": "jpg"}`); !strings.HasPrefix(res, "Made `plain.jpg` in this chat's folder") {
		t.Fatalf("only a format: %s", res)
	}
	// A file that isn't what its name says.
	b.put(chatHome+"/fake.png", "just some words\n")
	if res, _, bad, _ := b.convert(`{"path": "fake.png", "save_as": "fake.jpg"}`); !bad || !strings.Contains(res, "`fake.png` isn't a picture, whatever its name says") {
		t.Fatalf("%s", res)
	}
	b.put(chatHome+"/broken.png", b.read(chatHome + "/plain.png")[:60])
	if res, _, bad, _ := b.convert(`{"path": "broken.png", "save_as": "broken.jpg"}`); !bad || !strings.Contains(res, "`broken.png` can't be read as a picture: it may be damaged") {
		t.Fatalf("%s", res)
	}
}

// A picture's header can claim a size no memory holds, and a small GIF can hold hundreds of big pictures.
func TestSmallFilesWithHugePicturesAreRefused(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	chunk := func(kind string, d []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, uint32(len(d)))
		out = append(append(out, kind...), d...)
		return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[4:]))
	}
	head := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, 60_000), 60_000)
	b.put(chatHome+"/huge.png", "\x89PNG\r\n\x1a\n"+string(chunk("IHDR", append(head, 8, 6, 0, 0, 0)))+string(chunk("IDAT", []byte("x")))+string(chunk("IEND", nil)))
	var frames []*image.Paletted
	for range 3 {
		frames = append(frames, gifPicture(block(50, 40, orange, blue)))
	}
	var g bytes.Buffer
	if err := writeGIF(&g, frames, 5); err != nil {
		t.Fatal(err)
	}
	if n, pixels := gifWeight(bufio.NewReader(bytes.NewReader(g.Bytes()))); n != 3 || pixels != 3*50*40 {
		t.Fatalf("%d pictures of %d pixels", n, pixels)
	}
	for i := range g.Len() { // cut anywhere, it's only counted as far as it goes
		if n, _ := gifWeight(bufio.NewReader(bytes.NewReader(g.Bytes()[:i]))); n > 3 {
			t.Fatalf("cut at %d it has %d", i, n)
		}
	}
	wide := bytes.ReplaceAll(g.Bytes(), []byte{50, 0, 40, 0}, []byte{0, 200, 0, 200}) // each says it's 51,200 across
	b.put(chatHome+"/huge.gif", string(wide))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for _, n := range []string{"huge.png", "huge.gif"} {
		if res, _, bad, _ := b.convert(`{"path": "` + n + `", "save_as": "x.jpg"}`); !bad || !strings.Contains(res, "too big a picture to work on here") {
			t.Errorf("%s: %s", n, res)
		}
	}
	if x := readFacts(filepath.Join(b.folder, "huge.gif"), "huge.gif", int64(len(wide)), func(string) bool { return false }); x.Frames != 3 || x.Width != 51_200 {
		t.Errorf("%+v", x)
	}
	runtime.ReadMemStats(&after)
	if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 200 {
		t.Errorf("it took %d MB", mb)
	}
}

// pdfFacts reads a PDF Chimera wrote: its pages' sizes.
func pdfFacts(t *testing.T, data []byte) (sizes []string) {
	t.Helper()
	at := bytes.LastIndex(data, []byte("startxref\n"))
	var table int
	if _, err := fmt.Sscanf(string(data[at:]), "startxref\n%d", &table); err != nil || !bytes.HasPrefix(data[table:], []byte("xref\n")) {
		t.Fatal("the PDF's list of parts isn't where it says")
	}
	for i, l := range strings.Split(string(data[table:]), "\n")[3:] { // each part is where the list says
		var o int
		if n, _ := fmt.Sscanf(l, "%010d 00000 n", &o); n != 1 {
			break
		}
		if !bytes.HasPrefix(data[o:], []byte(fmt.Sprintf("%d 0 obj\n", i+1))) {
			t.Fatalf("part %d isn't at %d", i+1, o)
		}
	}
	for _, m := range regexp.MustCompile(`/MediaBox \[0 0 ([\d.]+) ([\d.]+)\]`).FindAllSubmatch(data, -1) {
		if string(m[1]) < string(m[2]) == (len(m[1]) == len(m[2])) {
			sizes = append(sizes, "upright")
		} else {
			sizes = append(sizes, "on its side")
		}
	}
	return sizes
}

func TestSeveralPicturesInOneFile(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	b.put(chatHome+"/page 1.png", string(pngOf(t, block(90, 60, orange, blue))))
	b.put(chatHome+"/page 2.jpg", turnedJPEG(t))
	b.put(chatHome+"/page 10.png", string(pngOf(t, block(60, 60, clear0, blue))))
	// In the order people count, each on a page turned the way it lies.
	res, _, bad, _ := b.convert(`{"path": "page *", "save_as": "Album.pdf"}`)
	pdf := []byte(b.read(chatHome + "/Album.pdf"))
	if bad || !strings.HasPrefix(res, "Made `Album.pdf` in this chat's folder: a PDF of 3 pages, ") {
		t.Fatalf("%s", res)
	}
	if got := pdfFacts(t, pdf); !slices.Equal(got, []string{"on its side", "upright", "upright"}) {
		t.Fatalf("the pages are %q", got)
	}
	if runtime.GOOS == "darwin" { // and macOS reads it as that
		c := &converting{ctx: context.Background(), dir: b.home, src: []srcFile{{name: "x"}}}
		was := convertProgram
		convertProgram = func(name string) string { return "/usr/bin/" + name }
		n, err := c.pdf("count", filepath.Join(b.folder, "Album.pdf"))
		convertProgram = was
		if n != 3 || err != nil {
			t.Fatalf("macOS counts %d pages: %v", n, err)
		}
	}
	// A GIF that shows them in turn, each in its own colours: a corner of blue on a lot of orange is still blue.
	g, err := gif.DecodeAll(bytes.NewReader(b.made(`{"path": "page 1.png", "join": ["page 2.jpg", "page 10.png"], "save_as": "show.gif"}`, "show.gif")))
	if err != nil || len(g.Image) != 3 || g.Delay[0] != 50 || !about(g.Image[0], 5, 3, blue) || !about(g.Image[0], 80, 50, orange) {
		t.Fatalf("the GIF: %v", err)
	}
	// A moving GIF made smaller still moves, with each picture as it was.
	var frames []*image.Paletted
	for i := range 4 {
		frames = append(frames, gifPicture(block(60, 40, color.NRGBA{uint8(60 * i), 90, 200, 255}, orange)))
	}
	var moving bytes.Buffer
	if err := writeGIF(&moving, frames, 7); err != nil {
		t.Fatal(err)
	}
	b.put(chatHome+"/moving.gif", moving.String())
	small, err := gif.DecodeAll(bytes.NewReader(b.made(`{"path": "moving.gif", "save_as": "less.gif", "width": 30}`, "less.gif")))
	if err != nil || len(small.Image) != 4 || small.Delay[2] != 7 || small.Image[0].Bounds().Dx() != 30 {
		t.Fatalf("the smaller GIF: %v", err)
	}
	for i := range 4 {
		if !about(small.Image[i], 20, 15, color.NRGBA{uint8(60 * i), 90, 200, 255}) {
			t.Fatalf("picture %d lost its colour", i)
		}
	}
	if res, _, _, _ := b.convert(`{"path": "moving.gif", "save_as": "still.png"}`); !strings.Contains(res, "It moves, and the new one is its first picture: .gif keeps it moving.") {
		t.Fatalf("%s", res)
	}
	// One of each, asked for with a star.
	res, line, bad, _ := b.convert(`{"path": "*.png", "save_as": "as jpg/*.jpg"}`)
	if bad || !strings.HasPrefix(res, "Made 3 new files, ") || line != "Made 3 new files from `*.png`" {
		t.Fatalf("%s | %s", res, line)
	}
	b.have(chatHome+"/as jpg", "page 1.jpg", "page 10.jpg", "still.jpg")
}

func TestPicturesByAMacsOwnTools(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("sips is a Mac's")
	}
	b := newDeskBench(t)
	b.put(chatHome+"/side.jpg", turnedJPEG(t))
	b.put(chatHome+"/logo.png", string(pngOf(t, block(80, 40, clear0, blue))))
	// A phone's kind and back: the turn comes along, and is made real where the format can't say it.
	b.made(`{"path": "side.jpg", "save_as": "side.heic"}`, "side.heic")
	img := drawnFrom(t, b.made(`{"path": "side.heic", "save_as": "back.png"}`, "back.png"))
	if img.Bounds().Dx() != 40 || img.Bounds().Dy() != 80 || !about(img, 36, 5, blue) {
		t.Fatalf("a turned HEIC as a PNG: %v", img.Bounds())
	}
	small := b.made(`{"path": "side.heic", "save_as": "small.jpg", "width": 20}`, "small.jpg")
	if x := drawnFrom(t, small); exifOrientation(small) != 6 || x.Bounds().Dx() != 40 || x.Bounds().Dy() != 20 {
		t.Fatalf("20 wide as it's seen: %v, turned %d", x.Bounds(), exifOrientation(small))
	}
	b.made(`{"path": "logo.png", "save_as": "logo.heic"}`, "logo.heic")
	if img := drawnFrom(t, b.made(`{"path": "logo.heic", "save_as": "logo.jpg"}`, "logo.jpg")); !about(img, 60, 30, color.NRGBA{255, 255, 255, 255}) {
		t.Fatal("a see-through HEIC isn't on white")
	}
	for _, ext := range []string{".tiff", ".bmp", ".avif"} {
		b.made(`{"path": "logo.png", "save_as": "x`+ext+`"}`, "x"+ext)
		if img := drawnFrom(t, b.made(`{"path": "x`+ext+`", "save_as": "from`+ext+`.png"}`, "from"+ext+".png")); img.Bounds().Dx() != 80 || !about(img, 5, 3, blue) {
			t.Fatalf("%s and back: %v", ext, img.Bounds())
		}
	}
}

func TestSoundsAreCutAndJoined(t *testing.T) {
	dir := t.TempDir()
	put := func(name string, d []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, d, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// A second of rising numbers, so where a cut falls shows.
	one, two := put("one.wav", testWave(1000, 2, 1000, 0)), put("two.wav", testWave(1000, 2, 500, 5000))
	out := filepath.Join(dir, "out.wav")
	if err := joinWaves([]string{one, two}, 0.25, 0.75, out); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(out)
	defer f.Close()
	w, err := readWave(f)
	if err != nil || w.size != (500+500)*4 || w.rate != 1000 {
		t.Fatalf("%+v %v", w, err)
	}
	d, _ := os.ReadFile(out)
	at := func(moment int) int16 { return int16(binary.LittleEndian.Uint16(d[int(w.at)+4*moment:])) }
	if at(0) != 250 || at(499) != 749 || at(500) != 5000 || at(999) != 5499 || int(binary.LittleEndian.Uint32(d[4:])) != len(d)-8 {
		t.Fatalf("the parts are %d, %d, %d, %d", at(0), at(499), at(500), at(999))
	}
	if err := joinWaves([]string{one, put("other.wav", testWave(8000, 1, 10, 0))}, 0, 0, out); err == nil {
		t.Fatal("sounds of two kinds went together")
	}
	for _, bad := range []string{"", "RIFF", "RIFF\xff\xff\xff\xffWAVE", "RIFF\xff\xff\xff\xffWAVEfmt \xff\xff\xff\xff", "RIFF\xff\xff\xff\xffWAVEdata\x04\x00\x00\x00abcd"} {
		if err := joinWaves([]string{put("bad.wav", []byte(bad))}, 0, 0, out); err == nil {
			t.Fatalf("%q was read as a sound", bad)
		}
	}
}

// testWave is a WAV file of rising numbers from from, n moments of them.
func testWave(rate, channels, n, from int) []byte {
	h := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00")
	h = binary.LittleEndian.AppendUint16(h, uint16(channels))
	h = binary.LittleEndian.AppendUint32(h, uint32(rate))
	h = binary.LittleEndian.AppendUint32(h, uint32(rate*channels*2))
	h = binary.LittleEndian.AppendUint16(h, uint16(channels*2))
	h = append(binary.LittleEndian.AppendUint16(h, 16), "LIST\x03\x00\x00\x00abc\x00data"...) // a part nobody needs, of odd size
	h = binary.LittleEndian.AppendUint32(h, uint32(n*channels*2))
	for i := range n {
		for range channels {
			h = binary.LittleEndian.AppendUint16(h, uint16(from+i))
		}
	}
	binary.LittleEndian.PutUint32(h[4:], uint32(len(h)-8))
	return h
}

func TestSoundAndVideoOnAMac(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("afconvert and avconvert are a Mac's")
	}
	b := newDeskBench(t)
	noFFmpeg(t)
	b.put(chatHome+"/tone.wav", string(testWave(22050, 1, 22050*6, 0)))
	b.put(chatHome+"/beep.wav", string(testWave(44100, 2, 44100*2, 0)))
	secs := func(name string) float64 {
		out, _ := exec.Command("/usr/bin/afinfo", filepath.Join(b.folder, name)).Output()
		m := afLongRe.FindSubmatch(out)
		if m == nil {
			t.Fatalf("afinfo can't read %s", name)
		}
		var n float64
		fmt.Sscanf(string(m[1]), "%f", &n)
		return n
	}
	b.made(`{"path": "tone.wav", "save_as": "tone.m4a"}`, "tone.m4a")
	res, _, bad, _ := b.convert(`{"path": "tone.wav", "save_as": "part.m4a", "keep_from": "0:01", "keep_to": 3.5}`)
	if n := secs("part.m4a"); bad || math.Abs(n-2.5) > 0.1 || !strings.Contains(res, "Kept: 0:01 to 0:03.5.") {
		t.Fatalf("a part: %v %s", n, res)
	}
	b.made(`{"path": "tone.m4a", "join": ["beep.wav", "tone.wav"], "save_as": "all.wav"}`, "all.wav")
	if n := secs("all.wav"); math.Abs(n-14) > 0.2 {
		t.Fatalf("three joined are %v seconds", n)
	}
	for args, want := range map[string]string{
		`{"path": "tone.wav", "save_as": "x.mp3"}`:                                 "No .mp3 from a sound on this computer (that needs ffmpeg, which isn't installed). What works here: .m4a, .wav, .flac, .aiff, .aac, .caf, .m4r.",
		`{"path": "tone.wav", "save_as": "x.m4a", "keep_from": 60}`:                "`tone.wav` is only 0:06 long, so there's nothing after 1:00",
		`{"path": "tone.wav", "save_as": "x.wav"}`:                                 "nothing about it would change",
		`{"path": "clip.mov", "save_as": "x.m4a"}`:                                 "`clip.mov` has no sound in it",
		`{"path": "clip.mov", "join": ["clip.mov"], "save_as": "x.mp4"}`:           "joining videos needs ffmpeg, which isn't installed on this computer",
		`{"path": "clip.mov", "save_as": "x.webm"}`:                                "No .webm from a video on this computer (that needs ffmpeg",
		`{"path": "tone.wav", "join": ["notes.md"], "save_as": "x.m4a"}`:           "`notes.md` has no sound to put with it",
		`{"path": "broken.mov", "save_as": "x.mp4"}`:                               "`broken.mov`",
		`{"path": "clip.mov", "save_as": "x.mp4", "keep_from": 1, "keep_to": 0.5}`: "keep_to (0.5) has to come after keep_from (1)",
	} {
		if strings.Contains(args, "clip.mov") && !fileExists(filepath.Join(b.folder, "clip.mov")) {
			clip, err := os.ReadFile(filepath.Join("web", "chimera-3d", "hevc", clipName(t)))
			if err != nil {
				t.Fatal(err)
			}
			b.put(chatHome+"/clip.mov", string(clip))
			b.put(chatHome+"/broken.mov", string(clip[:len(clip)/3]))
		}
		if res, _, bad, _ := b.convert(args); !bad || !strings.Contains(res, want) {
			t.Errorf("%s: %q lacks %q", args, res, want)
		}
	}
	b.made(`{"path": "clip.mov", "save_as": "clip.mp4", "width": 600, "keep_to": 1}`, "clip.mp4")
	if w, _, n := mp4Facts(filepath.Join(b.folder, "clip.mp4")); w != 640 || n < 0.9 || n > 1.1 {
		t.Fatalf("a second of it at 640: %d wide, %v seconds", w, n)
	}
}

func clipName(t *testing.T) string {
	es, err := os.ReadDir(filepath.Join("web", "chimera-3d", "hevc"))
	if err != nil || len(es) == 0 {
		t.Fatal("the logo's clips are gone")
	}
	for _, e := range es {
		if strings.HasSuffix(e.Name(), ".mov") {
			return e.Name()
		}
	}
	t.Fatal("no clip")
	return ""
}

// noFFmpeg hides programs this computer may have: ffmpeg, LibreOffice.
func noFFmpeg(t *testing.T) {
	was := convertProgram
	convertProgram = func(name string) string {
		if name == "ffmpeg" || name == "soffice" {
			return ""
		}
		return was(name)
	}
	t.Cleanup(func() { convertProgram = was })
}

func TestAPictureOfAVideo(t *testing.T) {
	if runtime.GOOS != "darwin" || chromePath() == "" {
		t.Skip("needs a Mac and a Chrome")
	}
	noFFmpeg(t)
	b := newDeskBench(t)
	clip, err := os.ReadFile(filepath.Join("web", "chimera-3d", "hevc", clipName(t)))
	if err != nil {
		t.Fatal(err)
	}
	b.put(chatHome+"/clip.mov", string(clip))
	res, _, bad, _ := b.convert(`{"path": "clip.mov", "save_as": "still.jpg", "keep_from": 0.5, "width": 200}`)
	if img := drawnFrom(t, []byte(b.read(chatHome+"/still.jpg"))); bad || img.Bounds().Dx() != 200 || !strings.Contains(res, "It's the picture at 0:00.5.") {
		t.Fatalf("%v %s", img.Bounds(), res)
	}
	g, err := gif.DecodeAll(bytes.NewReader(b.made(`{"path": "clip.mov", "save_as": "clip.gif", "keep_to": 1, "width": 120}`, "clip.gif")))
	if err != nil || len(g.Image) < 8 || g.Image[0].Bounds().Dx() != 120 {
		t.Fatalf("the GIF: %v", err)
	}
	b.put(chatHome+"/logo.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><rect width="40" height="20" fill="#e67828"/><script>document.title="x"</script></svg>`)
	if img := drawnFrom(t, b.made(`{"path": "logo.svg", "save_as": "logo.png", "width": 400}`, "logo.png")); img.Bounds().Dx() != 400 || !about(img, 200, 100, orange) {
		t.Fatalf("an SVG at 400: %v", img.Bounds())
	}
	if d := b.made(`{"path": "logo.png", "save_as": "logo.webp"}`, "logo.webp"); string(d[8:12]) != "WEBP" {
		t.Fatal("not a WebP")
	}
	b.put(chatHome+"/note.md", "# Maple Hill\n\nApples from Friday on.\n")
	b.made(`{"path": "note.md", "save_as": "note.pdf"}`, "note.pdf") // and a PDF's page
	if d := b.made(`{"path": "note.pdf", "save_as": "note.webp"}`, "note.webp"); string(d[8:12]) != "WEBP" || len(d) < 1000 {
		t.Fatalf("a page isn't a WebP: %d bytes", len(d))
	}
}

// ---------- programs that aren't here ----------

// fakePrograms are little scripts in the place of programs: each writes what it was called with to a file, and makes
// what it's asked for.
func fakePrograms(t *testing.T, scripts map[string]string) (asked func(name string) []string) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	dir := t.TempDir()
	// The one place outside its folder a Mac's fence lets a converter write in: a file named as sips names its own.
	notes, err := os.Create(filepath.Join(os.TempDir(), fmt.Sprintf(".%08X-0000-4000-8000-%012X-test", rand.Uint32(), rand.Uint32())))
	if err != nil {
		t.Fatal(err)
	}
	notes.Close()
	t.Cleanup(func() { os.Remove(notes.Name()) })
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/bash\nprintf '%s\\n' \"== "+name+"\" \"$@\" >> '"+notes.Name()+"' 2>/dev/null\nfor last; do :; done\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	was := convertProgram
	convertProgram = func(name string) string {
		if scripts[name] != "" {
			return filepath.Join(dir, name)
		}
		return ""
	}
	t.Cleanup(func() { convertProgram = was })
	return func(name string) []string {
		d, _ := os.ReadFile(notes.Name())
		_ = os.WriteFile(notes.Name(), nil, 0o600)
		var out []string
		for _, call := range strings.Split(string(d), "== ")[1:] {
			if n, args, _ := strings.Cut(call, "\n"); n == name {
				out = append(out, strings.TrimSpace(strings.ReplaceAll(args, "\n", " ")))
			}
		}
		return out
	}
}

func TestWhatFFmpegIsAskedFor(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("bubblewrap empties the folder the stand-in tells of its calls in")
	}
	asked := fakePrograms(t, map[string]string{"ffmpeg": `
case "$*" in *" -i "*"made"*) ;; *) printf '%s\n' "  Duration: 00:01:10.50, start: 0.0" "  Stream #0:0: Video: h264, yuv420p, 1920x1080, 30 fps" "  Stream #0:1: Audio: aac" >&2; exit 1;; esac
printf 'out_time_us=%s\n' 5000000 30000000
printf 'ID3\003\000\000\000\000\000\000made' > "$last"
`})
	b := newDeskBench(t)
	var said []string
	b.ts.status = func(s string) { said = append(said, s) }
	b.put(chatHome+"/-rf song.wav", string(testWave(8000, 1, 8000*60, 0)))
	res, _, bad, _ := b.convert(`{"path": "-rf song.wav", "save_as": "song.mp3", "keep_from": 10, "keep_to": "0:50"}`)
	calls := asked("ffmpeg")
	if bad || len(calls) == 0 || !strings.HasPrefix(res, "Made `song.mp3` in this chat's folder: an MP3 sound") {
		t.Fatalf("%s %q", res, calls)
	}
	// Nothing it reads may send it elsewhere, the file's own name is never one of its options, and it says how far it is.
	if c := calls[0]; !strings.Contains(c, "-protocol_whitelist file -ss 10.000 -t 40.000 -i ") || !strings.Contains(c, "/in0.wav -map 0:a:0 -vn -c:a libmp3lame -q:a 2 ") || strings.Contains(c, "song") {
		t.Fatalf("%q", c)
	}
	if !slices.Contains(said, "Making song.mp3: 12%…") {
		t.Fatalf("the status line said %q", said)
	}
	// Videos joined: brought to the first one's size, each with a sound.
	b.put(chatHome+"/a.mp4", "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")
	b.put(chatHome+"/b.webm", "\x1aE\xdf\xa3aaaawebm")
	_, _, _, _ = b.convert(`{"path": "a.mp4", "join": ["b.webm"], "save_as": "both.mp4", "width": 1280}`)
	calls = asked("ffmpeg")
	if c := calls[len(calls)-1]; !strings.Contains(c, "scale=1280:720:force_original_aspect_ratio=decrease") || !strings.Contains(c, "concat=n=2:v=1:a=1") || strings.Count(c, "-protocol_whitelist file") != 2 {
		t.Fatalf("%q", c)
	}
}

func TestStoppingAConversion(t *testing.T) {
	fakePrograms(t, map[string]string{"ffmpeg": "while :; do :; done\n"})
	t.Setenv("TMPDIR", t.TempDir()) // its own: others' tests may run beside this one
	b := newDeskBench(t)
	b.put(chatHome+"/song.wav", string(testWave(8000, 1, 8000, 0)))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(700*time.Millisecond, cancel)
	at := time.Now()
	res, line, bad := b.ts.run(ctx, "convert_file", json.RawMessage(`{"path": "song.wav", "save_as": "song.mp3"}`))
	if !bad || res != "Stopped: nothing was made." || line != "Stopped before `song.mp3` was made" || time.Since(at) > 5*time.Second {
		t.Fatalf("%s | %s after %v", res, line, time.Since(at))
	}
	b.have(chatHome, "notes.md", "song.wav")
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "chimera-make-*")); len(left) > 0 {
		t.Fatalf("it left %s", left)
	}
}

// ---------- documents ----------

func zipPart(t *testing.T, data []byte, name string) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open(name)
	if err != nil {
		return ""
	}
	defer f.Close()
	var b bytes.Buffer
	_, _ = b.ReadFrom(f)
	return b.String()
}

func TestDocumentsAreConvertedByTheirWords(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	b.put(chatHome+"/dig.png", string(pngOf(t, block(80, 40, orange, blue))))
	b.put(chatHome+"/report.md", "# Report\n\nBy **Alex** for *Acme*, see [the list](https://example.com/a).\n\n- one\n- two\n  - deeper\n\n1. first\n2. second\n\n![A digger](dig.png)\n\n| Part | Price |\n| --- | --- |\n| Track | $5 |\n\n```\na  = 1\n```\n")
	docx := b.made(`{"path": "report.md", "save_as": "report.docx"}`, "report.docx")
	if x := zipPart(t, docx, "word/document.xml"); !strings.Contains(x, "Heading1") && !strings.Contains(x, `w:val="Title"`) || !strings.Contains(x, "Track") {
		t.Fatal("the Word file lacks its parts")
	}
	// And back: what a Word file says, with its looks, its lists, its table and its code.
	md := string(b.made(`{"path": "report.docx", "save_as": "back.md"}`, "back.md"))
	for _, want := range []string{"# Report\n", "By **Alex** for *Acme*, see [the list](https://example.com/a).", "\n- one\n- two\n    - deeper\n", "\n1. first\n2. second\n", "[picture: A digger]", "| Track | $5 |", "| --- | --- |", "```\na  = 1\n```"} {
		if !strings.Contains(md, want) {
			t.Errorf("the Markdown lacks %q:\n%s", want, md)
		}
	}
	res, _, _, _ := b.convert(`{"path": "report.docx", "save_as": "page.html"}`)
	if page := b.read(chatHome + "/page.html"); !strings.Contains(page, `<img src="data:image/png;base64,`) || !strings.Contains(page, "<b>Alex</b>") || !strings.Contains(page, "<table>") || !strings.Contains(res, "a web page with a heading, a table and a picture") {
		t.Fatalf("%s\n%s", res, page)
	}
	if txt := string(b.made(`{"path": "report.docx", "save_as": "report.txt"}`, "report.txt")); !strings.Contains(txt, "By Alex for Acme, see the list (https://example.com/a).") || !strings.Contains(txt, "Track\t$5") || strings.Contains(txt, "#") || strings.Contains(txt, "**") {
		t.Fatalf("the plain text: %s", txt)
	}
	// Plain words stay as they stand: a star is a star.
	b.put(chatHome+"/letter.txt", "Dear Alex,\nbring 2 * 3 keys and _this_.\n\n1 hook\n")
	if x := zipPart(t, b.made(`{"path": "letter.txt", "save_as": "letter.docx"}`, "letter.docx"), "word/document.xml"); !strings.Contains(x, "bring 2 * 3 keys and _this_.") {
		t.Fatal("the letter's words changed")
	}
	// Sheets: every kind of row, the sheet that's taken said, a cell far to the right in its place.
	b.put(chatHome+"/rows.csv", "Name;Price;Note\nTrack;2,50;\"a; b\"\n=1+1;3;x\n")
	res, _, _, _ = b.convert(`{"path": "rows.csv", "save_as": "rows.xlsx"}`)
	if x := zipPart(t, []byte(b.read(chatHome+"/rows.xlsx")), "xl/worksheets/sheet1.xml"); strings.Contains(x, "<f>") || !strings.Contains(x, "<v>2.5</v>") || !strings.Contains(res, "Cells that start with = stayed words, as they were in the file.") {
		t.Fatalf("%s\n%s", res, x)
	}
	b.put(chatHome+"/two.md", "# Sales\n\n| Month | Sold |\n| --- | --- |\n| May | 3 |\n| June | 4 |\n| All | =SUM(B2:B3) |\n\n# Costs\n\n| What | Cost |\n| --- | --- |\n| Fuel, best | 9 |\n")
	b.call("read_file", `{"path": "two.md"}`)
	if _, _, bad, _ := b.call("write_file", `{"path": "two.xlsx", "content": `+string(jsonString(b.read(chatHome+"/two.md")))+`}`); bad {
		t.Fatal("the sheets weren't written")
	}
	res, _, _, _ = b.convert(`{"path": "two.xlsx", "save_as": "two.csv"}`)
	if got := b.read(chatHome + "/two.csv"); got != "Month,Sold\nMay,3\nJune,4\nAll,7\n" || !strings.Contains(res, "A .csv holds one sheet, and this is “Sales”. The file has 1 more: Costs.") {
		t.Fatalf("%s\n%s", res, got)
	}
	if got := string(b.made(`{"path": "two.xlsx", "save_as": "two again.md"}`, "two again.md")); !strings.Contains(got, "# Costs\n\n| What | Cost |\n| --- | ---: |\n| Fuel, best | 9 |") {
		t.Fatalf("%s", got)
	}
	res, _, _, _ = b.convert(`{"path": "rows.csv", "join": ["two.xlsx"], "save_as": "book.xlsx"}`)
	if x := zipPart(t, []byte(b.read(chatHome+"/book.xlsx")), "xl/workbook.xml"); !strings.Contains(x, `name="rows"`) || !strings.Contains(x, `name="Costs"`) || !strings.Contains(res, "Its formulas came as what they give, not as formulas.") {
		t.Fatalf("%s\n%s", res, x)
	}
	// Several documents in one, slides by their headings.
	if x := zipPart(t, b.made(`{"path": "letter.txt", "join": ["report.docx", "rows.csv"], "save_as": "all.docx"}`, "all.docx"), "word/document.xml"); strings.Index(x, "Dear Alex") > strings.Index(x, "Track") || !strings.Contains(x, "a; b") {
		t.Fatal("not in order")
	}
	if x := zipPart(t, b.made(`{"path": "two.md", "save_as": "two.pptx"}`, "two.pptx"), "ppt/slides/slide2.xml"); !strings.Contains(x, "Costs") {
		t.Fatal("no second slide")
	}
	// A list whose marks were typed by hand is a list, and a book's chapters have only their own titles.
	b.put(chatHome+"/typed.docx", string(zipOf(t, map[string]string{"word/document.xml": `<w:p><w:r><w:t>Terms</w:t></w:r></w:p><w:p><w:r><w:tab/><w:t>•</w:t><w:tab/><w:t>Rent</w:t></w:r></w:p><w:p><w:r><w:tab/><w:t>•</w:t><w:tab/><w:t>Keys</w:t></w:r></w:p><w:p><w:r><w:t>• Lamp</w:t></w:r></w:p>`})))
	if got := string(b.made(`{"path": "typed.docx", "save_as": "typed.md"}`, "typed.md")); got != "Terms\n\n- Rent\n- Keys\n- Lamp\n" {
		t.Fatalf("typed by hand: %q", got)
	}
	page := `<html><body><h1>%s</h1><p>Words.</p></body></html>`
	b.put(chatHome+"/book.epub", string(zipOf(t, map[string]string{"mimetype": "application/epub+zip", "META-INF/container.xml": `<container><rootfiles><rootfile full-path="b.opf"/></rootfiles></container>`,
		"b.opf": `<package><manifest><item id="a" href="a.xhtml" media-type="application/xhtml+xml"/><item id="b" href="b.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="a"/><itemref idref="b"/></spine></package>`, "a.xhtml": fmt.Sprintf(page, "One"), "b.xhtml": fmt.Sprintf(page, "Two")})))
	if got := string(b.made(`{"path": "book.epub", "save_as": "book.md"}`, "book.md")); got != "# One\n\nWords.\n\n# Two\n\nWords.\n" {
		t.Fatalf("a book: %q", got)
	}
	// One whose chapter goes on in the next file, under a smaller heading: it gets no heading the book doesn't have.
	b.put(chatHome+"/novel.epub", string(zipOf(t, map[string]string{"mimetype": "application/epub+zip", "META-INF/container.xml": `<container><rootfiles><rootfile full-path="b.opf"/></rootfiles></container>`,
		"b.opf":   `<package><manifest><item id="a" href="a.xhtml" media-type="application/xhtml+xml"/><item id="b" href="b.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="a"/><itemref idref="b"/></spine></package>`,
		"a.xhtml": `<html><body><h2>Chapter I</h2><p>It was cold.</p></body></html>`, "b.xhtml": `<html><body><p>It stayed cold.</p></body></html>`})))
	if got := string(b.made(`{"path": "novel.epub", "save_as": "novel.md"}`, "novel.md")); got != "## Chapter I\n\nIt was cold.\n\nIt stayed cold.\n" {
		t.Fatalf("a novel: %q", got)
	}
	b.put(chatHome+"/locked.docx", "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"+strings.Repeat("\x00", 600))
	if res, _, bad, _ := b.convert(`{"path": "locked.docx", "save_as": "x.txt"}`); !bad || !strings.Contains(res, "`locked.docx` can't be read: it's damaged") {
		t.Fatalf("%s", res)
	}
	b.put(chatHome+"/plan.pages", "PK\x03\x04")
	if res, _, bad, _ := b.convert(`{"path": "plan.pages", "save_as": "x.pdf"}`); !bad || res != "`plan.pages` is a Pages file, which only Pages reads. The person can save it from there for others: File, Export To, Word or PDF." {
		t.Fatalf("%s", res)
	}
}

// A file goes by what's in it: what banks and shops give out as an .xls is often a web page, or text in columns.
func TestFilesThatArentWhatTheyreCalled(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	table := `<table border="1"><tr><th>Client</th><th>Total</th></tr><tr><td>Müller</td><td>80.00</td></tr></table>`
	for name, words := range map[string]string{
		"orders.xls":  "\ufeff<!-- made by a shop -->\n<html xmlns:x=\"urn:schemas-microsoft-com:office:excel\"><head></head><body>" + table + "</body></html>",
		"bare.xls":    table,
		"bank.xls":    "Client\tTotal\nM\u00fcller\t80.00\n",
		"wide.xls":    "\xff\xfeC\x00l\x00i\x00e\x00n\x00t\x00\t\x00T\x00o\x00t\x00a\x00l\x00\n\x00M\x00\xfc\x00l\x00l\x00e\x00r\x00\t\x008\x000\x00.\x000\x000\x00\n\x00",
		"semi.xlsx":   "Client;Total\r\nM\xfcller;80.00\r\n",
		"report.doc":  "<html><body><h1>Report</h1><p>All is well.</p></body></html>",
		"tool.py":     "def f(x):\n    return x * 2  # <b>\n",
		"2003.xls":    `<?xml version="1.0"?><?mso-application progid="Excel.Sheet"?><Workbook/>`,
		"mail.eml":    "From: Alex <alex@example.com>\nSubject: Hello\n\nDear Sam\n",
		"damaged.xls": "\x01\x02\x00\x03 no sheet",
	} {
		b.put(chatHome+"/"+name, words)
	}
	const csv = "Client,Total\nM\u00fcller,80.00\n"
	for args, want := range map[[2]string]string{
		{"orders.xls", "a.csv"}: csv, {"bare.xls", "b.csv"}: csv, {"bank.xls", "c.csv"}: csv, {"wide.xls", "d.csv"}: csv, {"semi.xlsx", "e.csv"}: csv,
		{"report.doc", "f.txt"}: "Report\n\nAll is well.\n", {"report.doc", "g.md"}: "# Report\n\nAll is well.\n",
		{"tool.py", "h.txt"}: "def f(x):\n    return x * 2  # <b>\n", {"tool.py", "i.md"}: "```\ndef f(x):\n    return x * 2  # <b>\n```\n",
	} {
		if got := string(b.made(fmt.Sprintf(`{"path": %q, "save_as": %q}`, args[0], args[1]), args[1])); got != want {
			t.Errorf("%s as %s:\n%q\nwant\n%q", args[0], args[1], got, want)
		}
	}
	for name, why := range map[string]string{
		"2003.xls": "is written as Excel 2003's XML", "mail.eml": "is a mail or a page as it was sent", "damaged.xls": "can't be read: it's damaged, or not whole", "tool.py": "has no table in it",
	} {
		if res, _, bad, _ := b.call("convert_file", fmt.Sprintf(`{"path": %q, "save_as": "x.csv"}`, name)); !bad || !strings.Contains(res, why) {
			t.Errorf("%s: %s", name, res)
		}
	}
}

func TestAWebPagesWordsAsMarkdown(t *testing.T) {
	for page, want := range map[string]string{
		`<h1>Price  list &amp; more</h1><p>We <b>rent</b> <i>big</i> <code>a_b</code> 2*3*4.<br>Call us`: "# Price list & more\n\nWe **rent** *big* `a_b` 2\\*3\\*4.\\\nCall us\n",
		`<ul><li>one<li>two<ol start=3><li>in</ol></ul><p>after`:                                         "- one\n- two\n  3. in\n\nafter\n",
		`<ol><li><p>first</p><p>more</p></li><li>second</li></ol>`:                                       "1. first\n\n   more\n\n2. second\n",
		`<table><tr><th>A<th>B|C<tr><td>1<td>2<br>3</table>`:                                             "| A | B\\|C |\n| --- | --- |\n| 1 | 2 3 |\n",
		`<table><tr><td><h2>Left</h2><p>words</td><td><ul><li>right</ul></table>`:                        "## Left\n\nwords\n\n- right\n",
		`<table><tr><td>only one cell</table>`:                                                           "only one cell\n",
		`a<blockquote><p>q</p><p>r</p></blockquote>b`:                                                    "a\n\n> q\n>\n> r\n\nb\n",
		`<pre>x &lt; 1
  y</pre>`: "```\nx < 1\n  y\n```\n",
		`<head><title>T</title><style>p{}</style></head><script>if (a<b) "<p>no</p>"</script><p>1. no list</p><p># no head</p><svg><text>no</text></svg>`: "1\\. no list\n\n\\# no head\n",
		`<a href="javascript:alert(1)">x</a> <a href="https://example.com/(a)">y</a> <img src="a b.png" alt="Pic">`:                                       "x [y](https://example.com/%28a%29) ![Pic](a%20b.png)\n",
		`<b></b><b> spaced </b>out<b>two</b><b>gether</b>`:                                                                                                "**spaced** out**twogether**\n",
		`<!-- <p>no</p> --><p>yes</p><textarea><p>no</textarea>`:                                                                                          "yes\n",
		`<p>a &lt;b&gt; c`: "a \\<b> c\n",
	} {
		if got := htmlMarkdown(page); got != want {
			t.Errorf("%s\n gives %q\n   not %q", page, got, want)
		}
	}
	// Read back, it's the same words: nothing in them turned into marks.
	for _, words := range []string{"2 * 3 * 4", "a_b_c", "[x](y)", "# no", "1. no", "- no", "a\\b", "`c`", "<b>", "~~s~~", "> q", "| a | b |"} {
		got := parseMarkdown(htmlMarkdown("<p>" + xmlText(words) + "</p>"))
		if len(got) != 1 || got[0].kind != mdPara || plainRuns(got[0].runs) != words {
			t.Errorf("%q came back as %+v", words, got)
		}
	}
	// A page made to be slow isn't.
	at := time.Now()
	for _, s := range []string{strings.Repeat("<", 1<<20), strings.Repeat("<table><tr><td>", 60_000), strings.Repeat("<ul><li>", 60_000), strings.Repeat("<b>", 300_000) + "x", strings.Repeat("<script>", 100_000), strings.Repeat("<!--", 200_000)} {
		_ = htmlMarkdown(s)
	}
	if d := time.Since(at); d > 10*time.Second {
		t.Fatalf("it took %v", d)
	}
}

// withManifest is an OpenDocument file as the Mac's converter wants one: what it is comes first, its parts' sizes stand before
// them, and there's a list of them.
func withManifest(t *testing.T, file []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range [][2]string{{"mimetype", "application/vnd.oasis.opendocument.text"}, {"content.xml", strings.Replace(zipPart(t, file, "content.xml"), ` xmlns:draw="draw"`, "", 1)},
		{"META-INF/manifest.xml", `<?xml version="1.0"?><manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0"><manifest:file-entry manifest:full-path="/" manifest:media-type="application/vnd.oasis.opendocument.text"/><manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/></manifest:manifest>`}} {
		n := uint64(len(f[1]))
		w, err := z.CreateRaw(&zip.FileHeader{Name: f[0], CRC32: crc32.ChecksumIEEE([]byte(f[1])), CompressedSize64: n, UncompressedSize64: n})
		if err == nil {
			_, err = io.WriteString(w, f[1])
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// The Mac's converter says nothing of merged cells, or of a text's notes.
func TestMergedCellsOfOlderFiles(t *testing.T) {
	row := func(cells ...string) string { return "<tr><td>" + strings.Join(cells, "</td><td>") + "</td></tr>" }
	if even, not := "<table>"+row("a", "b")+row("c", "d")+"</table><table>"+row("e")+"</table>", "<table>"+row("a", "b")+row("c")+"</table>"; unevenRows(even) || !unevenRows(not) {
		t.Errorf("uneven: %v, %v", unevenRows(even), unevenRows(not))
	}
	if !canUse("textutil") {
		t.Skip("a Mac's")
	}
	b := newDeskBench(t)
	odt := func(body string) string { // whole enough for the Mac's converter
		z := openFileOf(t, "text", "", `<office:text>`+body+`</office:text>`)
		return string(withManifest(t, z))
	}
	cell := func(words, how string) string {
		return `<table:table-cell ` + how + `><text:p>` + words + `</text:p></table:table-cell>`
	}
	b.put(chatHome+"/bill.odt", odt(`<table:table><table:table-row>`+cell("Item", "")+cell("Qty", "")+cell("Price", "")+`</table:table-row><table:table-row>`+cell("Total", `table:number-columns-spanned="2"`)+`<table:covered-table-cell/>`+cell("1,44", "")+`</table:table-row></table:table>`))
	if got := string(b.made(`{"path": "bill.odt", "save_as": "bill.csv"}`, "bill.csv")); got != "Item,Qty,Price\nTotal,,\"1,44\"\n" {
		t.Errorf("the .odt: %q", got)
	}
	b.put(chatHome+"/note.odt", odt(`<text:p>The boom<text:note><text:note-citation>1</text:note-citation><text:note-body><text:p>See page 4.</text:p></text:note-body></text:note> lifts.</text:p>`))
	b.put(chatHome+"/bold.odt", odt(`<text:p>All is well.</text:p>`))
	if res, _, bad, _ := b.call("convert_file", `{"path": "bold.odt", "save_as": "bold.md"}`); bad || !strings.Contains(res, "It keeps the words, lists, tables and what's bold") {
		t.Fatalf("the Mac's converter didn't read one: %s", res) // or the two above say nothing
	}
	if got := string(b.made(`{"path": "note.odt", "save_as": "note.md"}`, "note.md")); got != "The boom [note: See page 4.] lifts.\n" {
		t.Errorf("the note: %q", got)
	}
	b.put(chatHome+"/bill.rtf", `{\rtf1\ansi\trowd\cellx1000\cellx2000\cellx3000\intbl Item\cell Qty\cell Price\cell\row\trowd\cellx2000\cellx3000\intbl Total\cell 1.44\cell\row\pard after\par}`)
	res, _, bad, _ := b.call("convert_file", `{"path": "bill.rtf", "save_as": "bill-2.csv"}`)
	if bad || !strings.Contains(res, "what stands after those may be in another column") {
		t.Errorf("the .rtf: %s", res)
	}
}

func TestDocumentsOnAMac(t *testing.T) {
	if runtime.GOOS != "darwin" || chromePath() == "" {
		t.Skip("needs a Mac and a Chrome")
	}
	noFFmpeg(t)
	b := newDeskBench(t)
	pdfHelperIn(t, b.a.dataDir)
	b.put(chatHome+"/report.md", "# Report\n\nThe **left** track is loose.\n\n| Part | Price |\n| --- | --- |\n| Track | $5 |\n\n---\n\n<!-- pagebreak -->\n\n## Second page\n\nMore words here.\n")
	b.made(`{"path": "report.md", "save_as": "report.docx"}`, "report.docx")
	// As it looks: printed from Quick Look's drawing of it.
	res, _, bad, _ := b.convert(`{"path": "report.docx", "save_as": "report.pdf"}`)
	if bad || !strings.Contains(res, "a PDF of 2 pages") || strings.Contains(res, "not how it looked") {
		t.Fatalf("%s", res)
	}
	// Its pages taken apart, put together, drawn, and their words.
	res, _, _, _ = b.convert(`{"path": "report.pdf", "save_as": "second.pdf", "keep_from": 2, "keep_to": 2}`)
	if !strings.Contains(res, "a PDF of 1 page") || !strings.Contains(res, "It's page 2 of 2.") {
		t.Fatalf("%s", res)
	}
	if txt := string(b.made(`{"path": "second.pdf", "save_as": "second.txt"}`, "second.txt")); !strings.Contains(txt, "Second page") || strings.Contains(txt, "Track") {
		t.Fatalf("%s", txt)
	}
	// A page as look_at names one, and the ends as others name them.
	for _, args := range []string{`{"path": "report.pdf", "save_as": "two.pdf", "page": 2}`, `{"path": "report.pdf", "save_as": "two again.pdf", "first_page": 2, "last_page": 2}`} {
		if res, _, _, _ := b.convert(args); !strings.Contains(res, "It's page 2 of 2.") {
			t.Fatalf("%s: %s", args, res)
		}
	}
	res, line, _, _ := b.convert(`{"path": "report.pdf", "save_as": "page.png", "width": 300}`)
	if !strings.HasPrefix(res, "Made 2 pictures in this chat's folder, one for each page: `page-1.png` to `page-2.png`, ") || line != "Made 2 pictures, `page-1.png` to `page-2.png`" {
		t.Fatalf("%s | %s", res, line)
	}
	if img := drawnFrom(t, []byte(b.read(chatHome+"/page-2.png"))); img.Bounds().Dx() != 300 {
		t.Fatalf("%v", img.Bounds())
	}
	b.put(chatHome+"/dig.png", string(pngOf(t, block(80, 40, orange, blue))))
	res, _, _, _ = b.convert(`{"path": "second.pdf", "join": ["dig.png", "report.docx", "report.md"], "save_as": "all.pdf"}`)
	if !strings.Contains(res, "a PDF of 6 pages") {
		t.Fatalf("%s", res)
	}
	for args, want := range map[string]string{
		`{"path": "report.pdf", "save_as": "x.pdf", "keep_from": 9}`: "`report.pdf` has 2 pages, so there's no page 9",
		`{"path": "report.pdf", "save_as": "x.png", "keep_from": 9}`: "`report.pdf` has 2 pages, so there's no page 9",
		`{"path": "report.pdf", "save_as": "x.txt", "keep_from": 9}`: "`report.pdf` has 2 pages, so there's no page 9",
		`{"path": "report.pdf", "save_as": "x.pdf"}`:                 "nothing about it would change: for some of its pages give keep_from and keep_to, counted from 1, so page 2 alone is keep_from 2 with keep_to 2.",
		`{"path": "bad.pdf", "save_as": "x.png"}`:                    "`bad.pdf` can't be read as a PDF: it may be damaged",
	} {
		b.put(chatHome+"/bad.pdf", "%PDF-1.4\nnothing\n%%EOF\n")
		if res, _, bad, _ := b.convert(args); !bad || !strings.Contains(res, want) {
			t.Errorf("%s: %q lacks %q", args, res, want)
		}
	}
	// Asked for one page: told once that it takes them all, and then how that page is named.
	b.says("Page 1 of report.pdf on its own, please")
	res, line, bad, _ = b.convert(`{"path": "report.pdf", "save_as": "x.pdf"}`)
	if !bad || res != "Nothing was made yet: that takes all of its pages, and the person asked for page 1: keep_from 1 with keep_to 1. If it's what they mean, make the same call again." || line != "Couldn't make `x.pdf` yet: it had other pages than you asked for" {
		t.Fatalf("%s | %s", res, line)
	}
	if res, _, _, _ = b.convert(`{"path": "report.pdf", "save_as": "x.pdf"}`); !strings.Contains(res, "page 1 alone is keep_from 1 with keep_to 1") {
		t.Fatalf("%s", res)
	}
	// The older kinds and back, tables and what's bold kept.
	b.made(`{"path": "report.docx", "save_as": "old.rtf"}`, "old.rtf")
	md := string(b.made(`{"path": "old.rtf", "save_as": "old.md"}`, "old.md"))
	if !strings.Contains(md, "# Report") || !strings.Contains(md, "The **left** track is loose.") || !strings.Contains(md, "| Track | $5 |") {
		t.Fatalf("%s", md)
	}
	// A web page, printed and pictured with what's beside it in the chat's folder.
	b.put(chatHome+"/page.html", `<!DOCTYPE html><body style="margin:0"><img src="dig.png" width="400" style="display:block"><p>`+strings.Repeat("words ", 900)+`</p>`)
	if img := drawnFrom(t, b.made(`{"path": "page.html", "save_as": "page.png", "width": 400}`, "page.png")); img.Bounds().Dx() != 400 || img.Bounds().Dy() < 1000 || !about(img, 300, 150, orange) {
		t.Fatalf("the page's picture: %v", img.Bounds())
	}
}

// ---------- past the chat's folder ----------

func TestConvertingPastTheChatsFolderAsksOnce(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	res, _, bad, asked := b.convert(`{"path": "~/Downloads/photo.png", "save_as": "~/Downloads/photo.jpg"}`)
	if bad || len(asked) != 1 || res[:39] != "Made `~/Downloads/photo.jpg`: a JPEG pi" {
		t.Fatalf("%s %+v", res, asked)
	}
	a := asked[0]
	if a.Title != "Make photo.jpg from photo.png?" || a.Yes != "Make it" || !slices.Equal(a.Lines, append([]string{"It reads ~/Downloads/photo.png.", "The new file: ~/Downloads/photo.jpg.", "What it's made from stays as it is, and nothing is written over."}, macLine()...)) {
		t.Fatalf("%+v", a)
	}
	b.have("Downloads", "lease.txt", "old/deed.txt", "photo.jpg", "photo.png")
	if k := b.kept(); len(k) != 2 || k[0].Tool != "convert_file" || k[1].What != "~/Downloads/photo.jpg" {
		t.Fatalf("kept %+v", k)
	}
	// From there into the chat's folder: the question says where it goes.
	_, _, _, asked = b.convert(`{"path": "~/Downloads/lease.txt", "save_as": "lease.docx"}`)
	if len(asked) != 1 || asked[0].Lines[1] != "The new file: lease.docx in this chat's folder." {
		t.Fatalf("%+v", asked)
	}
	// Many at once: one question, with all of them to open.
	for i := range 3 {
		b.put(fmt.Sprintf("Pictures/scan %d.png", i+1), string(pngOf(t, block(20, 20, orange, blue))))
	}
	res, _, bad, asked = b.convert(`{"path": "~/Pictures/scan *.png", "save_as": "~/Pictures/small/*.jpg", "width": 10}`)
	if bad || len(asked) != 1 || asked[0].Title != "Make 3 new files from the ones in Pictures?" || asked[0].Yes != "Make them" || len(asked[0].List) != 3 || asked[0].List[2] != "From “~/Pictures/scan 3.png”: “~/Pictures/small/scan 3.jpg”" {
		t.Fatalf("%s %+v", res, asked)
	}
	b.have("Pictures/small", "scan 1.jpg", "scan 2.jpg", "scan 3.jpg")
	// A no: nothing made, nothing told.
	b.answer = "no"
	b.ts.refused = nil
	res, line, bad, asked := b.convert(`{"path": "~/Documents/plan.txt", "save_as": "plan.docx"}`)
	if !bad || len(asked) != 1 || !strings.HasPrefix(res, "The person said no, so nothing was done.") || line != "Couldn't make `plan.docx`: you said no" {
		t.Fatalf("%s | %s", res, line)
	}
	// Whether a file is there past the folder isn't told before a yes.
	b.ts.refused = nil
	res, _, _, asked = b.convert(`{"path": "~/Documents/holiday.png", "save_as": "h.jpg"}`)
	if len(asked) != 1 || strings.Contains(res, "holiday") || strings.Contains(res, "There's no") {
		t.Fatalf("%s %+v", res, asked)
	}
	b.answer, b.ts.refused = "once", nil
	// Never keys, or what's shut away, whatever is said.
	n := len(b.asks)
	for _, args := range []string{`{"path": "~/.ssh/id_rsa", "save_as": "k.txt"}`, `{"path": "~/Documents/project/.env", "save_as": "k.txt"}`, `{"path": "notes.md", "save_as": "~/.zshrc.txt"}`, `{"path": "notes.md", "save_as": "~/Library/LaunchAgents/x.txt"}`} {
		if res, _, bad, _ := b.convert(args); !bad {
			t.Errorf("%s: %s", args, res)
		}
	}
	for _, a := range b.asks[n:] {
		if strings.Contains(a.Title, "Make") {
			t.Errorf("asked %q", a.Title)
		}
	}
	b.put("Pictures/key.txt", "-----BEGIN RSA PRIVATE KEY-----\nabc\n")
	if res, _, _, _ := b.convert(`{"path": "~/Pictures/*.txt", "save_as": "*.md"}`); !strings.Contains(res, "Nothing matches `~/Pictures/*.txt`. `~/Pictures/` holds `") {
		t.Fatalf("a key by a pattern: %s", res)
	}
}

// macLine is what a Mac's questions add about a folder macOS asks for itself.
func macLine() []string {
	if runtime.GOOS == "darwin" {
		return []string{"macOS may ask you as well, whether Chimera may open that folder."}
	}
	return nil
}

// A page that asks, prints, opens windows and goes elsewhere is printed as it stands.
func TestAPageThatWontStayIsStillPrinted(t *testing.T) {
	if chromePath() == "" {
		t.Skip("needs a Chrome")
	}
	b := newDeskBench(t)
	b.put(chatHome+"/busy.html", `<h1>Prices</h1><p>Track: 5</p><meta http-equiv="refresh" content="0;url=http://127.0.0.1:1/"><script>alert("hello"); print(); window.open("http://127.0.0.1:1/"); setTimeout(() => { location.href = "http://127.0.0.1:1/"; }, 50); document.body.append("still here");</script>`)
	at := time.Now()
	if d := b.made(`{"path": "busy.html", "save_as": "busy.pdf"}`, "busy.pdf"); !bytes.HasPrefix(d, []byte("%PDF-")) || time.Since(at) > 40*time.Second {
		t.Fatalf("after %v", time.Since(at))
	}
	// An SVG with a page's words in it is drawn too.
	b.put(chatHome+"/words.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="100"><foreignObject width="200" height="100"><div xmlns="http://www.w3.org/1999/xhtml" style="height:100px;background:#e67828">x</div></foreignObject></svg>`)
	if img := drawnFrom(t, b.made(`{"path": "words.svg", "save_as": "words.png"}`, "words.png")); !about(img, 150, 80, orange) {
		t.Fatal("its words aren't in it")
	}
}

func TestAPagePastTheFolderDoesntBringItsNeighbours(t *testing.T) {
	if chromePath() == "" {
		t.Skip("needs a Chrome")
	}
	b := newDeskBench(t)
	b.put("Downloads/page.html", `<body style="margin:0"><img src="photo.png" width="300" height="150"><p>hi</p>`)
	res, _, bad, _ := b.convert(`{"path": "~/Downloads/page.html", "save_as": "page.png", "width": 300}`)
	img := drawnFrom(t, []byte(b.read(chatHome+"/page.png")))
	if bad || about(img, 150, 75, colorOf(cutout(40, 20), 20, 10)) || !strings.Contains(res, "What it loads from its folder isn't in it: Chimera may only read the file itself.") {
		t.Fatalf("%s", res)
	}
	// With the folder to look in, they're there.
	b.answer = "chat"
	if _, _, bad, _ := b.call("list_files", `{"path": "~/Downloads"}`); bad {
		t.Fatal("the folder couldn't be listed")
	}
	b.answer = "once"
	img = drawnFrom(t, b.made(`{"path": "~/Downloads/page.html", "save_as": "page2.png", "width": 300}`, "page2.png"))
	if !about(img, 150, 75, colorOf(cutout(40, 20), 20, 10)) {
		t.Fatal("its picture is still missing")
	}
}

func colorOf(img image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

// What a call made shows on the reply: a document, a picture, a few of many, where it was moved to since.
func TestWhatIsMadeShowsOnTheReply(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	for i := range 6 {
		b.put(fmt.Sprintf(chatHome+"/p%d.png", i), string(pngOf(t, block(20, 20, orange, blue))))
	}
	b.call("write_file", `{"path": "report.docx", "content": "# Report\n\nWords."}`)
	b.call("write_file", `{"path": "plain.txt", "content": "Only words."}`)
	b.convert(`{"path": "p*.png", "save_as": "*.jpg"}`)
	b.convert(`{"path": "p0.png", "save_as": "gone.gif"}`)
	b.organize(`[{"do": "move", "path": "report.docx", "to": "Finished/Report for Alex.docx"}, {"do": "zip", "path": "p1.jpg", "to": "send.zip"}, {"do": "trash", "path": "gone.gif"}]`)
	b.ts.finish()
	var names []string
	for _, f := range b.gen.files {
		if names = append(names, f.Name); !f.Tool || f.Bytes == 0 {
			t.Errorf("%+v", f)
		}
		if data, err := os.ReadFile(b.a.sessions.FilePath(b.ts.permits.chat, f.ID)); err != nil || len(data) != f.Bytes {
			t.Errorf("%s isn't kept: %v", f.Name, err)
		}
	}
	if !slices.Equal(names, []string{"Report for Alex.docx", "p0.jpg", "p1.jpg", "p2.jpg", "p3.jpg", "send.zip"}) {
		t.Fatalf("shown: %q", names)
	}
	if b.ts.finish(); len(b.gen.files) != 6 {
		t.Fatal("shown twice")
	}
}

func TestSmallThingsConversionsGoBy(t *testing.T) {
	for s, want := range map[string]float64{"90": 90, "1:30": 90, "0:01:30.5": 90.5, "1:75": -1, "x": -1, "": -1, "1:2:3:4": -1, "-5": -1} {
		if got := secondsOf(s); got != want {
			t.Errorf("%q is %v, not %v", s, got, want)
		}
	}
	names := []string{"page 10.png", "Page 2.png", "page 1.png", "page 02b.png", "a.png"}
	slices.SortFunc(names, compareCounted)
	if !slices.Equal(names, []string{"a.png", "page 1.png", "Page 2.png", "page 02b.png", "page 10.png"}) {
		t.Errorf("counted: %q", names)
	}
	for s, want := range map[float64]string{0: "0:00", 5.5: "0:05.5", 82: "1:22", 3725: "1:02:05", 59.96: "0:59"} {
		if got := clockWords(s); got != want {
			t.Errorf("%v is %q, not %q", s, got, want)
		}
	}
	for s, want := range map[string]string{"MP3": "an MP3", "HEIC picture": "a HEIC picture", "WAV": "a WAV", "SVG": "an SVG", "icon": "an icon", "PDF": "a PDF", "M4A sound": "an M4A sound", "JPEG": "a JPEG"} {
		if got := aOr(s); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
	// A PDF's lines end where its paper does.
	got := onePerParagraph([]string{"Notice to all", "The crane that stands on the north side of the yard will be", "moved on Monday by the people from Acme Rentals, who also", "bring the new hook.", "• first point", "• second", "Total for the whole of the month of May, with the taxes 12", "Yours truly"})
	want := []string{"Notice to all", "The crane that stands on the north side of the yard will be moved on Monday by the people from Acme Rentals, who also bring the new hook.", "• first point", "• second", "Total for the whole of the month of May, with the taxes 12", "Yours truly"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
