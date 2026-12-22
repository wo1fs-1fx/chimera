package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// logoOn is a w × h picture: see-through, with a solid block of c in the middle.
func logoOn(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := h / 4; y < 3*h/4; y++ {
		for x := w / 4; x < 3*w/4; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func flat(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	return img
}

func jpegBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func copyFor(t *testing.T, dir, name string, data []byte) (image.Image, string, string, error) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	x := readFacts(p, name, int64(len(data)), func(string) bool { return false })
	out, filled, tone, err := visionCopy(context.Background(), p, x)
	if err != nil {
		return nil, filled, tone, err
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("%s: the copy isn't a JPEG: %v", name, err)
	}
	return img, filled, tone, nil
}

func TestTheVisionModelSeesASmallCopyOnAGreyThatStandsOut(t *testing.T) {
	dir := t.TempDir()
	// A white logo on a clear background: on dark grey, and it's light.
	img, filled, tone, err := copyFor(t, dir, "white.png", pngOf(t, logoOn(2000, 1000, color.NRGBA{255, 255, 255, 255})))
	if err != nil || filled != "dark" || tone != "light" || img.Bounds().Dx() != 1024 || img.Bounds().Dy() != 512 {
		t.Fatalf("white logo: %v %q %q %v", err, filled, tone, img.Bounds())
	}
	if r, _, _, _ := img.At(5, 5).RGBA(); r>>8 > 70 {
		t.Errorf("white logo: its corner is %d, not dark grey", r>>8)
	}
	if r, _, _, _ := img.At(512, 256).RGBA(); r>>8 < 230 {
		t.Errorf("white logo: its middle is %d, not white", r>>8)
	}
	// A black one: on light grey, and it's dark.
	img, filled, tone, err = copyFor(t, dir, "black.png", pngOf(t, logoOn(400, 200, color.NRGBA{0, 0, 0, 255})))
	if err != nil || filled != "light" || tone != "dark" || img.Bounds().Dx() != 400 {
		t.Fatalf("black logo: %v %q %q %v", err, filled, tone, img.Bounds())
	}
	if r, _, _, _ := img.At(3, 3).RGBA(); r>>8 < 190 {
		t.Errorf("black logo: its corner is %d, not light grey", r>>8)
	}
	// A photo with nothing see-through is only shrunk (never enlarged), and measured.
	img, filled, tone, err = copyFor(t, dir, "photo.jpg", jpegBytes(t, flat(300, 200, color.NRGBA{120, 130, 125, 255})))
	if err != nil || filled != "" || tone != "mid-toned" || img.Bounds().Dx() != 300 || img.Bounds().Dy() != 200 {
		t.Fatalf("photo: %v %q %q %v", err, filled, tone, img.Bounds())
	}
	pal := image.NewPaletted(image.Rect(0, 0, 50, 50), []color.Color{color.Black, color.White})
	var g bytes.Buffer
	gif.Encode(&g, pal, nil)
	if _, _, tone, err = copyFor(t, dir, "dark.gif", g.Bytes()); err != nil || tone != "dark" {
		t.Fatalf("gif: %v %q", err, tone)
	}
	if _, _, _, err = copyFor(t, dir, "logo.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`)); err == nil {
		t.Fatal("an SVG can't be looked at")
	}
}

func TestAPhonePhotoIsSeenTheWayUp(t *testing.T) {
	// A 3 × 2 picture with every pixel its own: where each corner lands, per orientation.
	src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 3; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(10*x + y), A: 255})
		}
	}
	px := func(img *image.NRGBA, x, y int) int { return int(img.NRGBAAt(x, y).R) }
	tl, tr, bl := 0, 20, 1                  // the source's top-left, top-right and bottom-left
	for o, want := range map[int][3][2]int{ // where they go: {x, y} of each
		1: {{0, 0}, {2, 0}, {0, 1}},
		2: {{2, 0}, {0, 0}, {2, 1}},
		3: {{2, 1}, {0, 1}, {2, 0}},
		4: {{0, 1}, {2, 1}, {0, 0}},
		5: {{0, 0}, {0, 2}, {1, 0}},
		6: {{1, 0}, {1, 2}, {0, 0}},
		7: {{1, 2}, {1, 0}, {0, 2}},
		8: {{0, 2}, {0, 0}, {1, 2}},
	} {
		got := orient(src, o)
		for k, v := range []int{tl, tr, bl} {
			if p := px(got, want[k][0], want[k][1]); p != v {
				t.Errorf("orientation %d: corner %d is %d at %v", o, k, p, want[k])
			}
		}
	}
	// A JPEG that says to turn it a quarter reaches the model upright: taller than wide.
	dir := t.TempDir()
	img, _, _, err := copyFor(t, dir, "phone.jpg", jpegTurned(t, 400, 300))
	if err != nil || img.Bounds().Dx() != 300 || img.Bounds().Dy() != 400 {
		t.Fatalf("turned photo: %v %v", err, img)
	}
	// A header claiming more pixels than can be decoded is refused before decoding.
	big := pngOf(t, flat(4, 4, color.NRGBA{A: 255}))
	binary.BigEndian.PutUint32(big[16:], 100000)
	binary.BigEndian.PutUint32(big[20:], 100000)
	binary.BigEndian.PutUint32(big[29:], crc32.ChecksumIEEE(big[12:29])) // a header that reads, so only its size refuses it
	if c, err := png.DecodeConfig(bytes.NewReader(big)); err != nil || c.Width != 100000 {
		t.Fatalf("the made header doesn't read: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "huge.png"), big, 0o644)
	if _, err := decodeFile(filepath.Join(dir, "huge.png")); err == nil || !strings.Contains(err.Error(), "here") {
		t.Fatalf("a 10-gigapixel header should be refused before decoding: %v", err)
	}
}

// On a Mac, sips reads what Go can't: here a TIFF, and an HEIC if this Mac can write one.
func TestSipsReadsWhatGoCant(t *testing.T) {
	if runtime.GOOS != "darwin" || !fileExists("/usr/bin/sips") {
		t.Skip("needs macOS's sips")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src.png")
	os.WriteFile(src, pngOf(t, logoOn(1600, 800, color.NRGBA{250, 250, 250, 255})), 0o644)
	for _, f := range []string{"tiff", "heic"} {
		out := filepath.Join(dir, "pic."+f)
		if err := exec.Command("/usr/bin/sips", "-s", "format", f, src, "--out", out).Run(); err != nil {
			if f == "heic" {
				continue
			}
			t.Fatal(err)
		}
		x := readFacts(out, "pic."+f, 0, func(string) bool { return false })
		data, _, tone, err := visionCopy(context.Background(), out, x)
		if err != nil || tone != "light" {
			t.Fatalf("%s: %v %q", f, err, tone)
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds().Dx() != 1024 {
			t.Fatalf("%s: %v %v", f, err, img)
		}
	}
}

func TestWhatThePictureShowsReadsAsOneLine(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"message":{"role":"assistant","content":"{\"shows\":\"The ACME Rentals logo, white letters with an orange R.\",\"kind\":\"logo\",\"words\":\"ACME Rentals\",\"tone\":\"dark\",\"text_space\":\"Nowhere\"}"}}`))
	}))
	defer srv.Close()
	ans, err := askDescribe(context.Background(), NewOllamaClient(srv.URL), "qwen3.8:27b", []byte("\xff\xd8\xff"), "dark")
	if err != nil {
		t.Fatal(err)
	}
	msgs := got["messages"].([]any)
	user := msgs[1].(map[string]any)
	if got["model"] != "qwen3.8:27b" || got["think"] != false || got["format"] == nil || !strings.Contains(user["content"].(string), "filled with plain dark grey here") {
		t.Fatalf("request: %v", got)
	}
	if b, _ := base64.StdEncoding.DecodeString(user["images"].([]any)[0].(string)); !bytes.Equal(b, []byte("\xff\xd8\xff")) {
		t.Fatal("the picture didn't go as it was made")
	}
	// The measured tone wins over the model's.
	if line := showsLine(ans, "light"); line != `logo, light: The ACME Rentals logo, white letters with an orange R; the words "ACME Rentals"; no room for a heading on it` {
		t.Fatalf("line: %s", line)
	}
	if line := showsLine(describeAnswer{Shows: strings.Repeat("a long sentence ", 30), Kind: "nonsense", Tone: "mixed", Words: "", TextSpace: "The open sky at the top left."}, ""); !strings.HasPrefix(line, "picture, light and dark: a long sentence") ||
		!strings.Contains(line, "…; room for a heading: the open sky at the top left") || len(line) > 320 {
		t.Fatalf("long line: %s", line)
	}
}

func TestFreeMemoryIsReadFromVMStat(t *testing.T) {
	out := `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                              100000.
Pages active:                            759421.
Pages inactive:                          200000.
Pages speculative:                        50000.
Pages throttled:                              0.
Pages wired down:                        900000.
Pages purgeable:                          10000.
`
	if n, ok := vmStatFree(out); !ok || n != 360000*16384 {
		t.Fatalf("%d %v", n, ok)
	}
	if _, ok := vmStatFree("nothing"); ok {
		t.Fatal("no page size, no answer")
	}
	if ok, _ := roomBeside(18e9, 30<<30, true); !ok {
		t.Error("18 GB fits in 30 free")
	}
	if ok, why := roomBeside(18e9, 12<<30, true); ok || !strings.Contains(why, "12 GB is free") {
		t.Errorf("18 GB in 12: %v %s", ok, why)
	}
	if ok, _ := roomBeside(1e9, 0, false); ok {
		t.Error("unknown memory is no room")
	}
	if runtime.GOOS == "darwin" {
		if n, ok := freeMemory(); !ok || n <= 0 {
			t.Errorf("this Mac's free memory: %d %v", n, ok)
		}
	}
}

// The words that ask for something made like what a picture shows, and those that don't (Dec 11:
// the first is the message whose photo of a track loader went to qwen4-uncensored:q8, which can't
// see, as a 20-word line).
func TestTheseWordsAskForALikeness(t *testing.T) {
	for _, s := range []string{
		"hey this preview is awesome! i am wondering though are you able to make the skid steer model designed more like this attached photo?",
		"can u design a skidsteer in threejs that looks real",
		"Recreate this in three.js",
		"make a 3D model of this machine",
		"model this excavator in Blender",
		"build one like the photo",
		"Make it look EXACTLY like this – the cab’s mesh too",
		"this is what it should look like",
		"Can you make it more like the original?",
		"Match the colours of this logo",
		"copy this design",
		"can you replicate this UI?",
		"draw something similar",
		"make the truck the same as in the photo",
		"use this photo as a reference for the loader",
		"turn this photo into a 3D model",
		"make the page look like this screenshot",
		"build the car in this picture",
		"I want a model of this house",
		"sculpt this character",
		"make a low poly version",
		"create a website from this screenshot",
		"make this logo in SVG",
		"make me one of these",
		"view this screenshot; then describe it in detail",
		"describe this image in detail as a prompt for an HTML pixel art game",
	} {
		if !asksForLikeness(s) {
			t.Errorf("%q asks for a likeness", s)
		}
	}
	for _, s := range []string{
		"",
		"Build a page for the picker",
		"build a website with this as its hero picture",
		"what's in this photo?",
		"make a landing page with this photo as the hero",
		"Make a gallery page of these photos",
		"build a portfolio site from these pictures",
		"I'd like this page to be dark",
		"I really like this one, use it on the home page",
		"do you like this?",
		"it should feel like a premium brand",
		"make the header look better",
		"put these pictures in a gallery",
		"can you resize this image?",
		"add this logo to the top left of the page",
		"write a blog post about this event",
		"a website for my 3D printing business",
		"which of these photos should be the hero?",
		"copy these files into the site folder",
		"write a detailed caption for this",
		"Build a one-page website for a drone survey service, with this picture as the full-width hero image at the top",
		"hey using the player boy and the death spells can u create a basic turn based card game that uses these different assets",
	} {
		if asksForLikeness(s) {
			t.Errorf("%q doesn't ask for a likeness", s)
		}
	}
}

// A page's picture gets its line asked for exactly as before the descriptions in detail came:
// the same bytes, with and without a grey filled in (testdata/describe_line_requests.txt is what
// askDescribe sent in chimera-0.7.0 at 1c04a8f, the code before them).
func TestTheLineIsAskedForAsBefore(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("testdata", "describe_line_requests.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, string(b))
		w.Write([]byte(`{"message":{"role":"assistant","content":"{\"shows\":\"x\",\"kind\":\"logo\",\"words\":\"\",\"tone\":\"dark\",\"text_space\":\"nowhere\"}"}}`))
	}))
	defer srv.Close()
	for _, filled := range []string{"", "dark"} {
		if _, err := askDescribe(context.Background(), NewOllamaClient(srv.URL), "qwen3.8:27b", []byte("\xff\xd8\xff\xe0"), filled); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(got, "\n")+"\n" != string(want) {
		t.Fatalf("the line's request changed:\n%s\nwas:\n%s", strings.Join(got, "\n"), want)
	}
}

// For a likeness the vision model is asked for a description in detail, which reads as one part
// to a line, each part and colour once, kept to describeDetailChars; one cut off isn't taken.
func TestALikenessIsAskedForInDetail(t *testing.T) {
	var got map[string]any
	reply := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		b, _ := json.Marshal(map[string]any{"message": map[string]any{"role": "assistant", "content": reply}})
		w.Write(b)
	}))
	defer srv.Close()
	client := NewOllamaClient(srv.URL)
	b, _ := json.Marshal(eyesDetail)
	reply = string(b)
	ans, err := askDescribeDetail(context.Background(), client, "qwen3.8:27b", []byte("\xff\xd8\xff"), "light")
	if err != nil {
		t.Fatal(err)
	}
	msgs := got["messages"].([]any)
	system, user := msgs[0].(map[string]any), msgs[1].(map[string]any)
	format, _ := json.Marshal(got["format"])
	opts := got["options"].(map[string]any)
	if got["model"] != "qwen3.8:27b" || got["think"] != false || got["stream"] != false || opts["temperature"] != float64(0) || opts["num_predict"] != float64(describeDetailTokens) ||
		system["content"] != describeDetailSystem || user["content"] != describeDetailPrompt+"\nIts see-through parts are filled with plain light grey here: that grey isn't part of the picture, so leave it out." {
		t.Fatalf("request: %v", got)
	}
	var f1, f2 any
	json.Unmarshal(format, &f1)
	json.Unmarshal(describeDetailFormat, &f2)
	if !reflect.DeepEqual(f1, f2) {
		t.Fatalf("format: %s", format)
	}
	if b, _ := base64.StdEncoding.DecodeString(user["images"].([]any)[0].(string)); !bytes.Equal(b, []byte("\xff\xd8\xff")) {
		t.Fatal("the picture didn't go as it was made")
	}
	// The cab said twice is listed once, and no writing means no line for it.
	want := `View: Three-quarter view of its front and left side, from about the cab's floor; it faces right and a little towards the camera.
Parts:
- bucket: wide, black steel, at the front on the right, on the ground
- cab: a boxy black frame with mesh windows, on top in the middle
- tracks: black rubber, under the body
Proportions: The tracks are about as long as the machine is tall; the bucket is a little wider than the tracks.
Colours (the hex codes are estimates):
- white #F2F2F0: the body and the arms
- black #1C1C1C: the cab, the tracks and the bucket
Materials and finish: Glossy painted steel, matte rubber tracks, a little wear on the bucket's edge.
Not seen from here: The right side and the back, most likely like the left.
Background and light: A plain white background, soft light from the top left, a faint shadow under the tracks.`
	if text := detailText(ans); text != want {
		t.Fatalf("in detail:\n%s", text)
	}
	// Its line sums it up, with the measured tone and no room for a heading.
	if line := detailLine(ans, "light"); line != "cut-out, light: A white compact track loader with a black cab and a wide black bucket" {
		t.Fatalf("its line: %s", line)
	}
	withWords := ans
	withWords.Words = `"T590" on the side of the arm`
	if text := detailText(withWords); !strings.Contains(text, "\nWriting on it: \"T590\" on the side of the arm\nNot seen from here:") {
		t.Fatalf("writing: %s", text)
	}
	if text := detailText(describeDetailAnswer{Subject: "x", View: strings.Repeat("from the left ", 80), Words: `""`}); !strings.HasPrefix(text, "View: From the left") || !strings.HasSuffix(text, "left…") || strings.Contains(text, "Writing") {
		t.Fatalf("a long view, no writing: %s", text)
	}
	// A long answer is kept to describeDetailChars, ending at a line, with at most 30 parts.
	long := ans
	long.Parts = nil
	for i := range 60 {
		long.Parts = append(long.Parts, fmt.Sprintf("part %d: %s", i, strings.Repeat("a plate bolted on ", 8)))
	}
	if text := detailText(long); len(text) > describeDetailChars+len("\n…") || !strings.HasSuffix(text, "\n…") || strings.Contains(text, "part 30:") || !strings.Contains(text, "\n- part 0: a plate") {
		t.Fatalf("long: %d characters:\n%s", len(text), text)
	}
	// An answer cut off at its token limit isn't read as one, nor one that says nothing.
	for _, r := range []string{`{"subject":"A loader","parts":["bucket`, `{"subject":"","parts":[]}`} {
		reply = r
		if _, err := askDescribeDetail(context.Background(), client, "qwen3.8:27b", []byte("\xff\xd8\xff"), ""); err == nil {
			t.Fatalf("%s was taken", r)
		}
	}
}

// A message that asks for something made like its picture gets the picture described in detail:
// its words reach the describer, the description goes in the note the engine gets (after the
// list, before the text files' words), and the note's last sentence still names the describer
// and says it can be wrong. A page's picture in the same chat gets its line, asked for as before.
func TestAMessageAskingForALikenessGetsItsPictureInDetail(t *testing.T) {
	a, logPath, e, up := prepApp(t)
	// The engine is running for the second message: room beside it, whatever this computer has.
	defer func(f func() (int64, bool)) { freeBesideEngineNow = f }(freeBesideEngineNow)
	freeBesideEngineNow = func() (int64, bool) { return 64 << 30, true }
	gen, err := a.gens.Start(chatReq{Message: "are you able to make the skid steer model designed more like this attached photo?", Model: "engine:fake", Thinking: "off",
		Attachments: []chatAttachment{up("skid.png", pngOf(t, flat(120, 120, color.NRGBA{240, 240, 238, 255}))), up("notes.txt", []byte("Make the bucket a bit wider.\n"))}})
	if err != nil {
		t.Fatal(err)
	}
	past, ch := gen.Subscribe()
	var statuses []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, ev := range past {
			statuses = append(statuses, ev.Reason)
		}
		for ev := range ch {
			if ev.Type == "status" {
				statuses = append(statuses, ev.Reason)
			}
		}
	}()
	waitSaved(t, a, gen)
	<-done
	sess, _ := a.sessions.Get(gen.sessionID)
	m := sess.Messages[0]
	var f AttachedFile
	for _, x := range m.Attached {
		if x.Path == "skid.png" {
			f = x
		}
	}
	if f.ShowsDetail != detailText(eyesDetail) || f.Shows != detailLine(eyesDetail, "light") {
		t.Fatalf("the picture: %+v", f)
	}
	if reqs := e.requests(); len(reqs) != 1 || !strings.Contains(reqs[0], `"subject"`) || !strings.Contains(reqs[0], `"num_predict":1600`) {
		t.Fatalf("asked %d times: %v", len(reqs), reqs)
	}
	if !strings.Contains(strings.Join(statuses, "\n"), "Describing your pictures in detail with qwen3.8:27b: 1 of 1…") {
		t.Fatalf("statuses:\n%s", strings.Join(statuses, "\n"))
	}
	for _, want := range []string{
		"- `skid.png`: picture, PNG, 120 × 120, ",
		". What it shows: cut-out, light: A white compact track loader with a black cab and a wide black bucket\n",
		"\nIn detail, for making what it shows:\n\n`skid.png`:\n" + detailText(eyesDetail) + "\n\nThe text files' words:\n\n`notes.txt`:\n",
		"\nThe \"what it shows\" parts and the descriptions in detail were written by qwen3.8:27b, a vision model on this computer, from a copy at most 1,024 px across: it can be wrong about details, so treat words it read with care, and its sizes, proportions and colour codes as estimates.",
	} {
		if !strings.Contains(m.FilesNote, want) {
			t.Errorf("missing %q in:\n%s", want, m.FilesNote)
		}
	}
	msgs := lastRequest(t, logPath)["messages"].([]any)
	if got := asTyped(msgs[len(msgs)-1].(map[string]any)["content"].(string)); got != "are you able to make the skid steer model designed more like this attached photo?\n\n"+m.FilesNote {
		t.Fatalf("the engine got %q", got)
	}

	// A picture for a page, in the same chat: its line, with the request today's code sent.
	golden, err := os.ReadFile(filepath.Join("testdata", "describe_line_requests.txt"))
	if err != nil {
		t.Fatal(err)
	}
	g2, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "build a website with this as its hero picture", Model: "engine:fake", Thinking: "off",
		Attachments: []chatAttachment{up("hero.png", pngOf(t, flat(90, 60, color.NRGBA{30, 30, 32, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g2)
	sess, _ = a.sessions.Get(sess.ID)
	m2 := sess.Messages[2]
	reqs := e.requests()
	if len(reqs) != 2 {
		t.Fatalf("asked %d times", len(reqs))
	}
	asSent := regexp.MustCompile(`"images":\["[^"]*"\]`).ReplaceAllString(reqs[1], `"images":["/9j/4A=="]`)
	if line := strings.SplitN(string(golden), "\n", 2)[0]; asSent != line {
		t.Fatalf("the line's request:\n%s\nwas:\n%s", asSent, line)
	}
	if f := m2.Attached[0]; f.ShowsDetail != "" || f.Shows != "render, dark: an orange stock picker; room for a heading: the empty right side" {
		t.Fatalf("the hero: %+v", f)
	}
	if strings.Contains(m2.FilesNote, "In detail") || !strings.HasSuffix(m2.FilesNote, "\nThe \"what it shows\" parts were written by qwen3.8:27b, a vision model on this computer, from a copy at most 1,024 px across: it can be wrong about details, so treat words it read with care.") {
		t.Fatalf("the hero's note:\n%s", m2.FilesNote)
	}
}

// What a picture shows is kept by its bytes, the model and how it was described: its line and
// its description in detail are kept apart, so a picture a page used is described again in detail
// when a message asks for one like it, and each way only once. Version 1's lines, asked for as a
// line still is, are kept as lines; anything else older is dropped.
func TestTheCacheKeepsLinesAndDetailApart(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "describe-cache.json"), []byte(`{"1 qwen3.8:27b old":{"line":"photo, dark: a branch","at":"2026-12-01T00:00:00Z"},"0 qwen3.8:27b older":{"line":"x","at":"2026-11-01T00:00:00Z"}}`), 0o600)
	c := seenCacheFor(dir)
	if it, ok := c.get("qwen3.8:27b", "old", false); !ok || it.Line != "photo, dark: a branch" || len(c.items) != 1 {
		t.Fatalf("version 1's line: %+v %v %v", it, ok, c.items)
	}
	if _, ok := c.get("qwen3.8:27b", "old", true); ok {
		t.Fatal("version 1's line was taken for a description in detail")
	}
	c.put("qwen3.8:27b", "abc", false, seenItem{Line: "photo, light: a loader; room for a heading: the sky"})
	if _, ok := c.get("qwen3.8:27b", "abc", true); ok {
		t.Fatal("a line was taken for a description in detail")
	}
	c.put("qwen3.8:27b", "abc", true, seenItem{Line: "photo, light: a loader", Detail: "View: Its left side."})
	c.save()
	seenCaches.Lock()
	delete(seenCaches.m, dir) // read again from the file
	seenCaches.Unlock()
	c = seenCacheFor(dir)
	line, ok1 := c.get("qwen3.8:27b", "abc", false)
	det, ok2 := c.get("qwen3.8:27b", "abc", true)
	if !ok1 || !ok2 || line.Line != "photo, light: a loader; room for a heading: the sky" || line.Detail != "" || det.Line != "photo, light: a loader" || det.Detail != "View: Its left side." {
		t.Fatalf("kept: %+v %v, %+v %v", line, ok1, det, ok2)
	}
	if _, ok := c.items["2 detail qwen3.8:27b abc"]; !ok {
		t.Fatalf("keys: %v", c.items)
	}

	// Through the describer, one picture: for a page, then for a likeness, then each again.
	a, _, e, _ := prepApp(t)
	folder := t.TempDir()
	data := pngOf(t, flat(64, 48, color.NRGBA{200, 90, 20, 255}))
	os.WriteFile(filepath.Join(folder, "loader.png"), data, 0o644)
	describe := func(words string) AttachedFile {
		files := []AttachedFile{{Path: "loader.png", Bytes: int64(len(data)), Kind: "picture"}}
		var ex noteExtras
		if notes := a.describePictures(context.Background(), "fake", folder, words, files, &ex, nil, func(string, float64) {}); len(notes) > 0 || ex.DescribedBy != "qwen3.8:27b" {
			t.Fatalf("%q: %v %+v", words, notes, ex)
		}
		return files[0]
	}
	asked := func(want int) {
		t.Helper()
		if n, _ := e.counts(); n != want {
			t.Fatalf("asked %d times, not %d", n, want)
		}
	}
	page := describe("put this on the home page")
	asked(1)
	like := describe("make one like this")
	asked(2)
	if page.ShowsDetail != "" || !strings.Contains(page.Shows, "room for a heading") || like.ShowsDetail != detailText(eyesDetail) || like.Shows != detailLine(eyesDetail, "mid-toned") {
		t.Fatalf("page %+v, like %+v", page, like)
	}
	if again := describe("put it on the about page too"); again != page {
		t.Fatalf("the page's again: %+v", again)
	}
	if again := describe("recreate this in three.js"); again != like {
		t.Fatalf("the likeness again: %+v", again)
	}
	asked(2)
}

// Descriptions in detail come out of the engine's text budget, as the text files' words do: an
// engine with a small window has fewer pictures described in detail, the note leaves out one that
// doesn't fit and says so, and the pictures with only their line say why.
func TestDetailTakesItsShareOfTheWindow(t *testing.T) {
	for budget, want := range map[int]int{100000: 4, 24576: 4, 12288: 4, 6144: 2, 3072: 1, 0: 1} {
		if n := detailCount(budget); n != want {
			t.Errorf("a budget of %d: %d in detail, not %d", budget, n, want)
		}
	}
	folder := t.TempDir()
	var files []AttachedFile
	for _, n := range []string{"a.png", "b.png"} {
		data := pngOf(t, flat(40, 40, color.NRGBA{250, 250, 250, 255}))
		os.WriteFile(filepath.Join(folder, n), data, 0o644)
		files = append(files, AttachedFile{Path: n, Bytes: int64(len(data)), Shows: "photo, light: " + n, ShowsDetail: "View: " + strings.Repeat(n+" ", 700)})
	}
	_, note := describeAttachmentsWith(folder, files, 4000, noteExtras{DescribedBy: "qwen3.8:27b"})
	if !strings.Contains(note, "\nIn detail, for making what it shows:\n\n`a.png`:\nView: a.png ") ||
		!strings.Contains(note, "\n`b.png`: its description in detail isn't included, since this message has a lot of text already (its line above says what it shows).\n") ||
		strings.Contains(note, "View: b.png") || !strings.Contains(note, "parts and the descriptions in detail were written by qwen3.8:27b") {
		t.Fatalf("the note:\n%s", note)
	}

	// A 4K window has room for one: the list's first picture (back.png, as the list goes by name)
	// is described in detail, the others get their line, and the status line says which is which.
	a, _, _, _ := prepAppWith(t, func(s *EngineSpec) { s.Context = 4096 })
	files = nil
	for i, n := range []string{"front.png", "side.png", "back.png"} {
		data := pngOf(t, flat(50+i, 40, color.NRGBA{20, 20, 20, 255}))
		os.WriteFile(filepath.Join(folder, n), data, 0o644)
		files = append(files, AttachedFile{Path: n, Bytes: int64(len(data))})
	}
	var ex noteExtras
	var statuses []string
	a.describePictures(context.Background(), "fake", folder, "make the loader look like these photos", files, &ex, nil, func(s string, f float64) {
		statuses = append(statuses, fmt.Sprintf("%s %.1f", s, f))
	})
	byPath := map[string]AttachedFile{}
	for _, f := range files {
		byPath[f.Path] = f
	}
	if byPath["back.png"].ShowsDetail == "" || byPath["front.png"].ShowsDetail != "" || byPath["side.png"].ShowsDetail != "" || byPath["front.png"].Shows == "" || byPath["side.png"].Shows == "" ||
		ex.NotInDetail != "Fake Flash's window has room for 1 described in detail" {
		t.Fatalf("%+v %q", files, ex.NotInDetail)
	}
	if strings.Join(statuses, "\n") != "Describing your pictures in detail with qwen3.8:27b: 1 of 3… 0.0\nLooking at your pictures with qwen3.8:27b: 2 of 3… 0.6\nLooking at your pictures with qwen3.8:27b: 3 of 3… 0.8" {
		t.Fatalf("statuses:\n%s", strings.Join(statuses, "\n"))
	}
	_, note = describeAttachmentsWith(folder, files, a.engines.TextBudget("fake"), ex)
	if !strings.Contains(note, "\n`back.png`:\nView: ") || !strings.HasSuffix(note, "colour codes as estimates. The pictures not described in detail come with only their line (Fake Flash's window has room for 1 described in detail).") {
		t.Fatalf("the note:\n%s", note)
	}
}

// A description in detail that can't be read (cut off at its token limit, say) gives way to the
// picture's line: the reply says so, the note says why, and only the line is kept.
func TestADetailThatFailsLeavesItsLine(t *testing.T) {
	a, _, e, _ := prepApp(t)
	e.detail = `{"subject":"A loader","parts":["bucket`
	folder := t.TempDir()
	data := pngOf(t, flat(64, 64, color.NRGBA{255, 255, 255, 255}))
	os.WriteFile(filepath.Join(folder, "x.png"), data, 0o644)
	files := []AttachedFile{{Path: "x.png", Bytes: int64(len(data))}}
	var ex noteExtras
	notes := a.describePictures(context.Background(), "fake", folder, "recreate this", files, &ex, nil, func(string, float64) {})
	if n, _ := e.counts(); n != 2 || files[0].ShowsDetail != "" || !strings.HasSuffix(files[0].Shows, "an orange stock picker; room for a heading: the empty right side") {
		t.Fatalf("asked %d times: %+v", n, files[0])
	}
	if len(notes) != 1 || notes[0] != "qwen3.8:27b couldn't describe 1 picture in detail, so the model got only a line on what it shows." || ex.NotInDetail != "1 qwen3.8:27b couldn't describe in detail" {
		t.Fatalf("notes %q, why %q", notes, ex.NotInDetail)
	}
	sum := fileSum(filepath.Join(folder, "x.png"))
	if _, ok := seenCacheFor(a.dataDir).get("qwen3.8:27b", sum, true); ok {
		t.Fatal("a description in detail was kept")
	}
	if _, ok := seenCacheFor(a.dataDir).get("qwen3.8:27b", sum, false); !ok {
		t.Fatal("its line wasn't kept")
	}
	_, note := describeAttachmentsWith(folder, files, 24000, ex)
	if strings.Contains(note, "In detail") || !strings.HasSuffix(note, "treat words it read with care. The pictures not described in detail come with only their line (1 qwen3.8:27b couldn't describe in detail).") {
		t.Fatalf("the note:\n%s", note)
	}
	// An Ollama chat's reply says what the model got in their place.
	if got := picturesAsWords("the model doesn't see", []AttachedFile{{Shows: "a", ShowsDetail: "View: …"}}); got != "The pictures went as words: the model doesn't see, so it was told what each shows in detail, as a vision model on this computer saw it, since your message asks for something made like them." {
		t.Fatal(got)
	}
	if got := picturesAsWords("the model doesn't see", []AttachedFile{{Shows: "a", ShowsDetail: "View: …"}, {Shows: "b"}}); got != "The pictures went as words: the model doesn't see, so it was told what each shows, as a vision model on this computer saw it (1 of them in detail, since your message asks for something made like them)." {
		t.Fatal(got)
	}
	// look_at with no room beside the engine gives the description in detail Chimera has, if any.
	seenCacheFor(a.dataDir).put("qwen3.8:27b", sum, true, seenItem{Line: "cut-out, light: a loader", Detail: "View: Its left side."})
	res := (&toolSet{app: a, engine: "Fake Flash", folder: folder}).noRoomToLook(lookTarget{full: filepath.Join(folder, "x.png"), name: "`x.png`"}, "qwen3.8:27b", "it needs about 27 GB and 3 GB is free")
	if !strings.Contains(res, " Chimera had qwen3.8:27b describe it in detail before, when it was attached here or in another chat to a message asking for something made like it: \"What it shows: cut-out, light: a loader.\" In detail:\nView: Its left side.\nThat description is all there is of it now") {
		t.Fatalf("no room: %s", res)
	}
}

// The Ollama route (the user's own on Dec 11: a photo to qwen4-uncensored:q8, which can't see): a
// message to a model that doesn't see, asking for something made like its picture, gets the
// picture described in detail, in the words the model is sent, and the reply's note says so.
func TestAnOllamaModelThatDoesntSeeGetsTheDetailToo(t *testing.T) {
	o := newPicOllama(t)
	a, up := pictureApp(t, o.srv.URL)
	gen, err := a.gens.Start(chatReq{Message: "can you make the skid steer look more like this photo?", Model: "qwen3:14b", Here: true,
		Attachments: []chatAttachment{up("skid.png", circlePNG(t, 320, 320))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	reply := s.Messages[1]
	req, _, looks := o.last()
	contents, images := sentImages(t, req)
	if looks != 1 || len(images[len(images)-1]) != 0 || !strings.Contains(contents[len(contents)-1], "\nIn detail, for making what it shows:\n\n`skid.png`:\n"+detailText(eyesDetail)+"\n") ||
		reply.Note != "The pictures went as words: qwen3:14b doesn't see pictures, so it was told what each shows in detail, as a vision model on this computer saw it, since your message asks for something made like them." {
		t.Fatalf("%d looks; the message went as %q; the note: %q", looks, contents[len(contents)-1], reply.Note)
	}
	if look := o.looks[0]; fmt.Sprint(look["options"]) != "map[num_predict:1600 temperature:0]" {
		t.Fatalf("the look: %v", look["options"])
	}
}

// Which of this computer's models looks at pictures for Chimera, and which of another's may count a drawing's arms.
func TestWhichModelLooksAtPictures(t *testing.T) {
	t.Setenv("CHIMERA_DESCRIBE_MODEL", "")
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, "http://127.0.0.1:1")
	a.sys = detectSysInfo()
	sees, blind := []string{"completion", "vision"}, []string{"completion"}
	for _, c := range []struct {
		have []ModelInfo
		want string
	}{
		{[]ModelInfo{{Name: "qwen4-uncensored:q8", Caps: sees}, {Name: "qwen3.8:27b", Caps: sees}}, "qwen3.8:27b"},
		{[]ModelInfo{{Name: "hydra:1.0", Caps: blind}, {Name: "gemma4:12b", Caps: sees}, {Name: "qwen4-uncensored:q8", Caps: sees}}, "qwen4-uncensored:q8"},
		{[]ModelInfo{{Name: "qwen3.8:27b", Caps: blind}, {Name: "qwen4:35b-a3b", Caps: sees}}, "qwen4:35b-a3b"},
		{[]ModelInfo{{Name: "qwen4:35b-a3b", Caps: blind}, {Name: "gemma4:12b", Caps: sees}}, ""},
	} {
		for i := range c.have {
			c.have[i].SizeBytes, c.have[i].ParamsB, c.have[i].CtxMax = 1<<30, 8, 32768
		}
		a.ollama.state.Models = c.have
		if m, ok := a.describeModel(); m.Name != c.want || ok != (c.want != "") {
			t.Errorf("of %v: %q", c.have, m.Name)
		}
	}
	for name, want := range map[string]bool{"qwen3.8:27b": true, "qwen4-uncensored:q8": true, "hf.co/x/Qwen4-35B-GGUF:Q4": true, "hf.co/x/Qwen4:Q8": true, "x/my-qwen4-tune:q4": true, "qwen3.5:9b": false, "gemini-3-flash-preview:latest": false} {
		if checkModelName(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
	t.Setenv("CHIMERA_DESCRIBE_MODEL", "gemma4:")
	if m, _ := a.describeModel(); m.Name != "gemma4:12b" || checkModelName("qwen4:35b-a3b") || !checkModelName("gemma4:12b") {
		t.Error("CHIMERA_DESCRIBE_MODEL isn't the one that counts")
	}
}
