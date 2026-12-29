package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Engines that see pictures (Dec 1, engine_pictures.go): Qwen3.8 Flash Next with its vision
// projector. These run the stand-in engine (TestFakeEngineServer), which answers GET /props
// with whether LLAMA_ARG_MMPROJ was in its environment, refuses pictures without it as
// llama.cpp's server does, and says how many it got.

// fakeProjector writes a small GGUF with a vision projector's header (general.type "mmproj"
// and clip keys), or, with mmproj false, one like the MTP head that sits beside the real one.
func fakeProjector(t *testing.T, name string, mmproj bool) string {
	t.Helper()
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { w(uint64(len(s))); b.WriteString(s) }
	b.WriteString("GGUF")
	w(uint32(3))
	w(uint64(0)) // tensors
	if mmproj {
		w(uint64(3))
		str("general.architecture")
		w(uint32(8))
		str("clip")
		str("general.type")
		w(uint32(8))
		str("mmproj")
		str("clip.vision.patch_size")
		w(uint32(4))
		w(uint32(16))
	} else {
		w(uint64(2))
		str("general.architecture")
		w(uint32(8))
		str("qwen3")
		str("qwen3.context_length")
		w(uint32(4))
		w(uint32(262144))
	}
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// seeingApp is an engine app (engines_test.go) whose engine has a vision projector, with a
// stand-in Ollama that describes pictures (to show nothing asks it) and uploads.
func seeingApp(t *testing.T, edit func(*EngineSpec)) (*App, string, string, *eyes, func(string, []byte) chatAttachment) {
	t.Helper()
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	t.Setenv("HOME", home)
	proj := fakeProjector(t, "mmproj-fake.gguf", true)
	a, logPath := engineApp(t, func(s *EngineSpec) {
		s.Vision = proj
		if edit != nil {
			edit(s)
		}
	})
	e := newEyes(t)
	a.ollama = NewOllamaMonitor(a, e.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	return a, logPath, proj, e, uploader(t, a)
}

func uploader(t *testing.T, a *App) func(string, []byte) chatAttachment {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/uploads", a.handleUpload)
	return func(name string, data []byte) chatAttachment {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/uploads?name="+url.QueryEscape(name), bytes.NewReader(data)))
		var r struct{ ID string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil {
			t.Fatalf("upload %s: %d %s", name, w.Code, w.Body)
		}
		return chatAttachment{Upload: r.ID, Path: name}
	}
}

// touch makes a file look changed, so engines.json is read again.
func touch(t *testing.T, p string) {
	t.Helper()
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
}

// Set 5 goes out as it did before engines could see (hashed from the tree before Dec 1's
// change): chats from Nov 30 on keep it, whatever their engine does now.
func TestToolSetFiveStaysAsItWent(t *testing.T) {
	s := EngineSpec{Name: "Fake Flash"}
	notes := "Notes the person keeps for their chats follow.\n\nAbout the person (their memory, written by them):\n- I model machines in Blender 5.2"
	skills := []string{"- platformer: a side view platform game"}
	const defs, note, bare = "196a3200a4ad2200e7b692445038039dac03e0fa71cb086047f8fa362760a7ca",
		"73b4bb9686ec2a41747ef1690dee425b226903e24b9d38985591c950639a09ff",
		"e8f4b07be32b9e89055c5fac8db5ad635cfa9cf6d3fc210eef1786d0b8035dda"
	for name, c := range map[string]struct{ got, want string }{
		"set 5's definitions":                    {sha(string(toolDefsFor(toolSetAssets))), defs},
		"set 5's note":                           {sha(s.modelNoteWith(toolSetAssets, skills, notes)), note},
		"set 5's note, no notes":                 {sha(s.modelNoteWith(toolSetAssets, nil, "")), bare},
		"set 5's definitions, by its sight":      {sha(string(toolDefsOf(toolSetAssets, false))), defs},
		"set 5's note, by its sight":             {sha(s.modelNoteSees(toolSetAssets, false, skills, notes)), note},
		"set 5's note, no notes, by its sight":   {sha(s.modelNoteSees(toolSetAssets, false, nil, "")), bare},
		"set 5's note, the words before sight":   {sha(s.modelNoteSkillsFor(toolSetAssets, skills, notes)), note},
		"set 17's note, a chat's start of today": {sha((EngineSpec{Name: "Fake Flash"}).modelNote()), sha(s.modelNoteWith(toolSetReach, nil, ""))},
	} {
		if c.got != c.want {
			t.Errorf("%s changed: %s", name, c.got)
		}
	}
	if toolDefTokensOf(toolSetReach, false) != toolDefTokens {
		t.Errorf("set 17's definitions count %d, not %d", toolDefTokensOf(toolSetReach, false), toolDefTokens)
	}
	// Sight is sets 5 and on's alone: the older sets have no seeing twin.
	for _, set := range []int{0, toolSetRead, toolSetMake, toolSetSkills, toolSetEdit} {
		if string(toolDefsOf(set, true)) != string(toolDefsFor(set)) || s.modelNoteSees(set, true, skills, notes) != s.modelNoteWith(set, skills, notes) {
			t.Errorf("set %d has a seeing twin", set)
		}
	}
}

// The seeing twin of set 5 (its definitions and note) is fixed from its first release, like the
// sets: it's set 5 with look_at and check_page for a model that sees, and no counts or token
// figures, which go in each message's note and each result instead.
func TestTheSeeingWordsStayAsTheyFirstWent(t *testing.T) {
	s := EngineSpec{Name: "Fake Flash"}
	notes := "Notes the person keeps for their chats follow.\n\nAbout the person (their memory, written by them):\n- I model machines in Blender 5.2"
	skills := []string{"- platformer: a side view platform game"}
	seeing := s.modelNoteSees(toolSetAssets, true, skills, notes)
	for name, c := range map[string]struct{ got, want string }{
		"the seeing definitions":         {sha(string(toolDefsOf(toolSetAssets, true))), "8dd2c5c372277d5edf3486e7838471135d2d68f9205bdbdfa477fc07e9d48f7b"},
		"the seeing note":                {sha(seeing), "d754604f46484dcea0a1187fcb16f60bba2f3c89b1b35067307a7532f5eb9b04"},
		"the seeing note, no notes":      {sha(s.modelNoteSees(toolSetAssets, true, nil, "")), "2095cba0dddfc4f0214d2dd0c41587ff9de3a6b14d28e95e8863f237cda29dd4"},
		"the seeing definitions, by var": {sha(string(engineToolDefsSees)), sha(string(toolDefsOf(toolSetAssets, true)))},
	} {
		if c.got != c.want {
			t.Errorf("%s changed: %s", name, c.got)
		}
	}
	// The same twelve, in order; only look_at's and check_page's differ, and neither takes a question.
	type def struct {
		Function struct {
			Name       string          `json:"name"`
			Parameters json.RawMessage `json:"parameters"`
		} `json:"function"`
	}
	var five, twin []json.RawMessage
	if json.Unmarshal(toolDefsFor(toolSetAssets), &five) != nil || json.Unmarshal(toolDefsOf(toolSetAssets, true), &twin) != nil || len(five) != len(twin) {
		t.Fatalf("the twin has %d definitions, set 5 %d", len(twin), len(five))
	}
	var names []string
	for i := range twin {
		var d def
		json.Unmarshal(twin[i], &d)
		names = append(names, d.Function.Name)
		same := bytes.Equal(five[i], twin[i])
		switch d.Function.Name {
		case "look_at", "check_page":
			if same || bytes.Contains(d.Function.Parameters, []byte(`"question"`)) {
				t.Errorf("%s isn't put for a model that sees: %s", d.Function.Name, twin[i])
			}
		default:
			if !same {
				t.Errorf("%s differs in the twin", d.Function.Name)
			}
		}
	}
	if !slices.Equal(names, toolSetNames[toolSetAssets]) {
		t.Fatalf("the twin's tools: %v", names)
	}
	for _, want := range []string{toolsSentenceAssets + ": list_files", "look_at shows you a picture there: it comes back to you as the picture itself, a copy at most 1,024 pixels across.",
		"tells you its errors and what didn't load, and shows you a screenshot of it.", seesSentence + ", before its words", "look_at shows you any other.",
		"make_assets has Chimera make the models", "The skills:\n- platformer", "- I model machines in Blender 5.2"} {
		if !strings.Contains(seeing, want) {
			t.Errorf("the seeing note lacks %q", want)
		}
	}
	for _, not := range []string{"vision model", "since you can't see pictures yourself", "what it looks like"} {
		if strings.Contains(seeing, not) {
			t.Errorf("the seeing note says %q", not)
		}
	}
	if bare := strings.ReplaceAll(s.modelNoteSees(toolSetAssets, true, nil, ""), "1,024", ""); strings.ContainsAny(bare, "0123456789") {
		t.Errorf("a count in the seeing note:\n%s", bare)
	}
	if toolSetOfNote(seeing) != toolSetAssets || !noteSees(seeing) || !noteSees(s.modelNoteSees(toolSetAssets, true, nil, "")) {
		t.Fatal("the seeing note doesn't read as set 5 that sees")
	}
	// No older note reads as seeing.
	for name, n := range map[string]string{"legacy": s.legacyNote(), "none": s.modelNoteFor(0, notes), "set 1": s.modelNoteV2(true, notes),
		"set 2": s.modelNoteFor(toolSetMake, notes), "set 3": s.modelNoteWith(toolSetSkills, skills, notes), "set 4": s.modelNoteWith(toolSetEdit, skills, notes),
		"set 5": s.modelNoteWith(toolSetAssets, skills, notes), "set 5, no notes": s.modelNote()} {
		if noteSees(n) {
			t.Errorf("the %s note reads as seeing", name)
		}
	}
	if toolDefTokensOf(toolSetAssets, true) == toolDefTokens {
		t.Error("the seeing definitions count as set 5's")
	}
	// The lines that take pictures' places go again on every turn, so they're fixed too
	// (tests/plugin-network/fake_engine.py's GONE has the first one).
	if picturesGoneLine != "[Chimera: the pictures shown with this message can't reach you now.]" ||
		pictureGoneLine != "[Chimera: the picture this showed can't reach you now.]" {
		t.Error("the lines in place of pictures changed")
	}
	// The page counts them as Chimera does.
	js, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("const PICS_LINE_TOKENS = %d, PIC_LINE_TOKENS = %d;", picturesTokens([]SentPicture{{}}, false), callPictureTokens(ToolCall{Picture: &SentPicture{}}, false)); !strings.Contains(string(js), want) {
		t.Errorf("web/app.js doesn't count the lines as Chimera does: want %q", want)
	}
}

// What an engine that sees is shown: a JPEG copy at most 1,024 px across, each side a multiple
// of 32 (its server pads any other size with black bars), see-through parts on grey; never a
// WebP passed through, which its server can't read.
func TestAnEnginesCopyIsWhatItsServerReads(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) (string, fileFacts) {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p, readFacts(p, name, int64(len(data)), func(string) bool { return false })
	}
	for _, c := range []struct {
		name   string
		data   []byte
		w, h   int
		filled string
		tokens int
	}{
		{"photo.jpg", jpegBytes(t, flat(1600, 900, color.NRGBA{30, 90, 160, 255})), 1024, 576, "", 578},
		{"wide.png", pngOf(t, flat(1024, 683, color.NRGBA{200, 60, 20, 255})), 1024, 672, "", 674},
		{"small.png", pngOf(t, flat(300, 200, color.NRGBA{10, 10, 10, 255})), 288, 192, "", 56},
		{"tiny.png", pngOf(t, flat(20, 10, color.NRGBA{10, 10, 10, 255})), 32, 32, "", 10},
		{"strip.png", pngOf(t, flat(4000, 100, color.NRGBA{10, 200, 10, 255})), 1024, 32, "", 34},
		{"logo.png", pngOf(t, logoOn(60, 30, color.NRGBA{255, 255, 255, 255})), 64, 32, "dark", 10},
		{"black-logo.png", pngOf(t, logoOn(60, 30, color.NRGBA{0, 0, 0, 255})), 64, 32, "light", 10},
		{"turned.jpg", jpegTurned(t, 400, 300), 288, 416, "", 119}, // shown upright: 300 × 400
	} {
		p, x := write(c.name, c.data)
		data, w, h, filled, err := engineCopy(context.Background(), p, x)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width != w || cfg.Height != h {
			t.Fatalf("%s: the copy is %d × %d (%v), said %d × %d", c.name, cfg.Width, cfg.Height, err, w, h)
		}
		if w != c.w || h != c.h || filled != c.filled || w%32 != 0 || h%32 != 0 || w > describePx || h > describePx {
			t.Errorf("%s: %d × %d on %q, want %d × %d on %q", c.name, w, h, filled, c.w, c.h, c.filled)
		}
		if got := pictureTokens(w, h, 1024); got != c.tokens {
			t.Errorf("%s: %d tokens, want %d", c.name, got, c.tokens)
		}
	}
	for _, c := range [][4]int{{1024, 1024, 1024, 1026}, {1024, 1024, 512, 514}, {2048, 2048, 0, 4098}, {32, 32, 0, 10}} {
		if got := pictureTokens(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("pictureTokens(%d, %d, %d) = %d, want %d", c[0], c[1], c[2], got, c[3])
		}
	}
	// An SVG's code goes as text; a WebP only sips can read isn't passed through as it is.
	if p, x := write("drawing.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`)); true {
		if _, _, _, _, err := engineCopy(context.Background(), p, x); err == nil || !strings.Contains(err.Error(), "SVG") {
			t.Errorf("an SVG: %v", err)
		}
	}
	webp := append([]byte("RIFF\x24\x00\x00\x00WEBPVP8L\x18\x00\x00\x00\x2f"), 0x3f, 0xc0, 0x0f, 0x00) // 64 × 64, header only
	webp = append(webp, make([]byte, 16)...)
	defer func(p string) { sipsPath = p }(sipsPath)
	sipsPath = filepath.Join(dir, "no-sips-here")
	p, x := write("frame.webp", webp)
	if x.Format != "WebP" {
		t.Fatalf("the WebP reads as %+v", x)
	}
	if _, _, _, _, err := engineCopy(context.Background(), p, x); err == nil {
		t.Error("a WebP without sips was given to the engine")
	}
	if data, _, _, err := visionCopy(context.Background(), p, x); err != nil || !bytes.Equal(data, webp) {
		t.Errorf("the vision model's copy of a WebP without sips isn't the WebP as it is any more: %v", err)
	}
}

// A picture whose size Chimera's facts don't know (a TIFF's) is copied for an engine that sees at its
// own size, as the same picture as a PNG is: sips would enlarge it to 1,024 px across, so it's
// asked the size first, and only a bigger picture is made smaller.
func TestASmallPictureOnlySipsReadsIsntEnlarged(t *testing.T) {
	if runtime.GOOS != "darwin" || !fileExists("/usr/bin/sips") {
		t.Skip("needs macOS's sips")
	}
	dir := t.TempDir()
	for _, c := range []struct{ w, h, cw, ch, tokens int }{{64, 64, 64, 64, 10}, {300, 200, 288, 192, 56}, {1600, 800, 1024, 512, 514}} {
		png := filepath.Join(dir, fmt.Sprintf("pic-%dx%d.png", c.w, c.h))
		if err := os.WriteFile(png, pngOf(t, flat(c.w, c.h, color.NRGBA{30, 90, 160, 255})), 0o644); err != nil {
			t.Fatal(err)
		}
		tiff := strings.TrimSuffix(png, ".png") + ".tiff"
		if err := exec.Command("/usr/bin/sips", "-s", "format", "tiff", png, "--out", tiff).Run(); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{png, tiff} {
			x := readFacts(p, filepath.Base(p), 0, func(string) bool { return false })
			data, w, h, _, err := engineCopy(context.Background(), p, x)
			if err != nil {
				t.Fatalf("%s: %v", filepath.Base(p), err)
			}
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
			if err != nil || cfg.Width != w || cfg.Height != h || w != c.cw || h != c.ch || pictureTokens(w, h, 1024) != c.tokens {
				t.Errorf("%s (facts %d × %d): a copy %d × %d of %d tokens, want %d × %d of %d", filepath.Base(p), x.Width, x.Height, w, h, pictureTokens(w, h, 1024), c.cw, c.ch, c.tokens)
			}
		}
	}
}

// The copies are kept with their chat by their sums: the same bytes once, a changed one refused,
// none for a chat that's gone, and the page gets them from the chat's files.
func TestThePicturesAreKeptWithTheChat(t *testing.T) {
	a, _ := engineApp(t, nil)
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	jpg := jpegBytes(t, flat(64, 32, color.NRGBA{200, 0, 0, 255}))
	h := sha256.Sum256(jpg)
	sum, err := a.sessions.KeepCopy(sess.ID, jpg)
	if err != nil || sum != hex.EncodeToString(h[:]) {
		t.Fatalf("kept as %q: %v", sum, err)
	}
	if again, err := a.sessions.KeepCopy(sess.ID, jpg); err != nil || again != sum {
		t.Fatalf("kept again as %q: %v", again, err)
	}
	if got, err := a.sessions.Copy(sess.ID, sum); err != nil || !bytes.Equal(got, jpg) {
		t.Fatalf("read back: %v", err)
	}
	mux := http.NewServeMux()
	a.fileRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/files/"+sess.ID+"/"+sum, nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || !bytes.Equal(w.Body.Bytes(), jpg) {
		t.Fatalf("served %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	l := newPicLoader(a.picturesOf(sess.ID))
	if u, ok := l.url(SentPicture{Sum: sum}); !ok || u != "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(jpg) {
		t.Fatalf("the loader gave %.60q", u)
	}
	p := filepath.Join(a.dataDir, "sessions", "files", sess.ID, sum)
	os.WriteFile(p, append(jpg, 0), 0o600)
	if _, err := a.sessions.Copy(sess.ID, sum); err == nil {
		t.Fatal("a copy that changed was read")
	}
	if u, ok := newPicLoader(a.picturesOf(sess.ID)).url(SentPicture{Sum: sum}); ok || u != "" {
		t.Fatal("the loader gave a copy that changed")
	}
	if got := userContent("words", []SentPicture{{Sum: sum}}, newPicLoader(a.picturesOf(sess.ID))); got != picturesGoneLine+"\n\nwords" {
		t.Fatalf("a message whose copy changed went as %v", got)
	}
	a.sessions.Delete(sess.ID)
	if _, err := a.sessions.KeepCopy(sess.ID, jpg); err == nil || fileExists(filepath.Join(a.dataDir, "sessions", "files", sess.ID)) {
		t.Fatal("a copy was kept for a chat that's gone")
	}
	if _, err := (*pictureStore)(nil).keep(jpg, 64, 32, "", 1024); err == nil {
		t.Fatal("kept with no chat")
	}
	// A file or a call with no picture is saved as before: no "seen", no "picture".
	if b, _ := json.Marshal(AttachedFile{Path: "a.png", Bytes: 3, Kind: "picture"}); string(b) != `{"path":"a.png","bytes":3,"kind":"picture"}` {
		t.Fatalf("a file with no picture saved as %s", b)
	}
	if b, _ := json.Marshal(ToolCall{ID: "c1", Name: "read_file", Result: "x", Shown: "Read"}); strings.Contains(string(b), "picture") {
		t.Fatalf("a call with no picture saved as %s", b)
	}
	if b, _ := json.Marshal(AttachedFile{Path: "a.png", Seen: SentPicture{N: 1, Sum: "ab", W: 32, H: 32, Tokens: 10}}); !strings.Contains(string(b), `"seen":{"n":1,"sum":"ab","w":32,"h":32,"tokens":10}`) {
		t.Fatalf("a file shown saved as %s", b)
	}
}

// Its server gets the projector in its environment only when engines.json names one that's
// there and is one; it says whether it sees (GET /props), and a projector it didn't load is
// remembered until engines.json changes. Engines without one start exactly as before.
func TestAnEngineSeesOnlyWithItsProjector(t *testing.T) {
	for _, kv := range engineEnv() {
		if strings.HasPrefix(kv, "LLAMA_") {
			t.Fatalf("a plain engine's environment has %s", kv)
		}
	}
	if !slices.Equal(engineEnv(EngineSpec{}.visionEnv("")...), engineEnv()) {
		t.Fatal("no projector changes the environment")
	}
	hi := []ChatMessage{{Role: "user", Content: "hi"}}
	run := func(a *App) genEvent {
		t.Helper()
		f := a.engines.Run(context.Background(), "fake", hi, "off", func(genEvent) {})
		if f.Type != "done" {
			t.Fatalf("%+v", f)
		}
		return f
	}
	sight := func(a *App) (bool, string) { return a.engines.Sees("fake") }

	// None named: as before, and nobody asks after its sight.
	a, logA := engineApp(t, nil)
	run(a)
	if req, asked := lastRequest(t, logA), readText(logA+".props"); req["_mmproj"] != nil || asked != " \n" { // it's asked for its window and places alone
		t.Fatalf("an engine with no projector: %v", req["_mmproj"])
	}
	if v := engineView(t, a, "fake"); v.Sees || v.NoSight != "" || v.SeeMax != 0 || v.PictureTokens != 0 {
		t.Fatalf("an engine with no projector: %+v", v)
	}

	// One named and there: before it starts, a new chat would see; its server gets it and says so.
	proj := fakeProjector(t, "mmproj-fake.gguf", true)
	b, logB := engineApp(t, func(s *EngineSpec) { s.Vision = proj })
	if sees, why := sight(b); !sees {
		t.Fatalf("stopped, with its projector there: %s", why)
	}
	if v := engineView(t, b, "fake"); !v.Sees || v.NoSight != "" || v.SeeMax != showMax || v.PictureTokens != 1026 {
		t.Fatalf("the view: %+v", v)
	}
	run(b)
	if req := lastRequest(t, logB); req["_mmproj"] != proj || req["_image_max"] != "1024" {
		t.Fatalf("its server's environment: %v %v", req["_mmproj"], req["_image_max"])
	}
	if got, _ := os.ReadFile(logB + ".props"); string(got) != proj+" 1024\n" { // once a start
		t.Fatalf("its server was asked %q", got)
	}
	if sees, _ := sight(b); !sees {
		t.Fatal("its server said it sees")
	}

	// Its own cap a picture.
	capped := EngineSpec{Vision: proj, VisionMaxTokens: 512}
	if env := capped.visionEnv(proj); !slices.Equal(env, []string{"LLAMA_ARG_MMPROJ=" + proj, "LLAMA_ARG_IMAGE_MAX_TOKENS=512"}) {
		t.Fatalf("its cap: %v", env)
	}
	if c, _ := engineApp(t, func(s *EngineSpec) { s.Vision, s.VisionMaxTokens = proj, 512 }); engineView(t, c, "fake").PictureTokens != 514 {
		t.Fatal("its cap in the view")
	}

	// Its drive gone: it says why (it starts without it then, for the chats that don't see:
	// TestASeeingChatWhoseServerCantSeeNow).
	d, _ := engineApp(t, func(s *EngineSpec) { s.Vision = "/Volumes/NoSuchDrive/mmproj.gguf" })
	if sees, why := sight(d); sees || why != "its vision projector isn't at /Volumes/NoSuchDrive/mmproj.gguf (is the drive plugged in?)" {
		t.Fatalf("a projector whose drive is gone: %v %q", sees, why)
	}
	if v := engineView(t, d, "fake"); v.Sees || !strings.Contains(v.NoSight, "NoSuchDrive") || v.Status != "stopped" {
		t.Fatalf("a projector whose drive is gone: %+v", v)
	}

	// Not a full path to a GGUF.
	if sees, why := sight(func() *App { x, _ := engineApp(t, func(s *EngineSpec) { s.Vision = "mmproj.gguf" }); return x }()); sees || !strings.Contains(why, "full path") {
		t.Fatalf("a relative projector: %v %q", sees, why)
	}

	// The MTP head named by mistake: its header says it isn't one, so it's left out as the server
	// starts, and remembered.
	mtp := fakeProjector(t, "mtp-head.gguf", false)
	if why := projectorWhy(mtp); !strings.Contains(why, "isn't one") || projectorWhy(proj) != "" {
		t.Fatalf("the header check: %q, %q", why, projectorWhy(proj))
	}
	m, logM := engineApp(t, func(s *EngineSpec) { s.Vision = mtp })
	if sees, _ := sight(m); !sees {
		t.Fatal("only a start reads a projector's header")
	}
	run(m)
	if req := lastRequest(t, logM); req["_mmproj"] != nil {
		t.Fatal("a file that isn't a projector was passed")
	}
	if sees, why := sight(m); sees || !strings.Contains(why, "mtp-head.gguf") {
		t.Fatalf("after its start: %v %q", sees, why)
	}

	// A projector its server doesn't load: it says so, and that's kept after it stops, until
	// engines.json changes.
	noload := fakeProjector(t, "mmproj-noload.gguf", true)
	n, logN := engineApp(t, func(s *EngineSpec) { s.Vision = noload })
	run(n)
	if req := lastRequest(t, logN); req["_mmproj"] != noload {
		t.Fatal("the projector wasn't passed")
	}
	if sees, why := sight(n); sees || why != "its server says it can't see pictures: its vision projector didn't load" {
		t.Fatalf("its server said no: %v %q", sees, why)
	}
	n.engines.Stop("fake")
	if sees, _ := sight(n); sees {
		t.Fatal("a projector its server didn't load was promised again")
	}
	touch(t, filepath.Join(n.dataDir, "engines.json"))
	if sees, why := sight(n); !sees {
		t.Fatalf("after engines.json changed: %s", why)
	}

	// No tools: only a chat with today's tools sees.
	o, _ := engineApp(t, func(s *EngineSpec) { off := false; s.Tools, s.Vision = &off, proj })
	if sees, why := sight(o); sees || why != noToolsSight {
		t.Fatalf("without tools: %v %q", sees, why)
	}
}

// A chat begun with an engine that sees shows it its pictures: copies kept with the chat, sent
// before the message's words, the same bytes on every later turn, Write again and Edit; the
// note says which, and nothing describes them.
func TestASeeingChatSendsItsPicturesAsPictures(t *testing.T) {
	a, logPath, proj, e, up := seeingApp(t, nil)
	if sees, why := a.engines.Sees("fake"); !sees {
		t.Fatalf("the engine should be about to see: %s", why)
	}
	atts := []chatAttachment{
		up("photo.jpg", jpegBytes(t, flat(1600, 900, color.NRGBA{30, 90, 160, 255}))),
		up("wide.png", pngOf(t, flat(1024, 683, color.NRGBA{200, 60, 20, 255}))),
		up("logo.png", pngOf(t, logoOn(60, 30, color.NRGBA{255, 255, 255, 255}))),
		up("drawing.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10"/></svg>`)),
		up("notes.txt", []byte("hello\n")),
	}
	for i := 0; i < 6; i++ {
		atts = append(atts, up(fmt.Sprintf("spin/f%02d.png", i), pngOf(t, flat(40, 40, color.NRGBA{200, 90, 20, 255}))))
	}
	gen, err := a.gens.Start(chatReq{Message: "What do these show?", Model: "engine:fake", Thinking: "off", Attachments: atts})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	st := sess.Start
	spec, _ := a.engines.Spec("fake")
	if st == nil || !st.Sees || st.Tools != toolSetVersion || st.Note != spec.noteFor(kitOf(st), true, a.deskFacts(), st.Skills, withDiagrams(diagramsFor(kitOf(st)), notesBlock(st.Notes))) || !noteSees(st.Note) {
		t.Fatalf("its start: %+v", st)
	}
	m, reply := sess.Messages[0], sess.Messages[1]
	if reply.Content != "Hello there. I see 4 pictures." || reply.Status != "" || reply.Note != "" {
		t.Fatalf("the reply: %+v", reply)
	}
	// One per line of the list, in its order: the logo, the photo, the run's first frame, the wide one.
	want := map[string][4]int{"logo.png": {1, 64, 32, 10}, "photo.jpg": {2, 1024, 576, 578}, "spin/f00.png": {3, 32, 32, 10}, "wide.png": {4, 1024, 672, 674}}
	sums := make([]string, 5)
	for _, f := range m.Attached {
		w, ok := want[f.Path]
		if !ok {
			if f.Seen != (SentPicture{}) {
				t.Errorf("%s was shown: %+v", f.Path, f.Seen)
			}
			continue
		}
		if p := f.Seen; p.N != w[0] || p.W != w[1] || p.H != w[2] || p.Tokens != w[3] || len(p.Sum) != 64 {
			t.Errorf("%s: %+v, want %v", f.Path, p, w)
		}
		data, err := a.sessions.Copy(sess.ID, f.Seen.Sum)
		if cfg, cerr := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil || cerr != nil || cfg.Width != w[1] || cfg.Height != w[2] {
			t.Errorf("%s's copy: %v %v", f.Path, err, cerr)
		}
		sums[w[0]] = f.Seen.Sum
	}
	if logo := m.Attached[slices.IndexFunc(m.Attached, func(f AttachedFile) bool { return f.Path == "logo.png" })]; logo.Seen.Filled != "dark" {
		t.Errorf("the logo's see-through parts: %q", logo.Seen.Filled)
	}
	for _, w := range []string{
		". Shown with this message, as picture 1 of 4 (a copy 64 × 32, its see-through parts on plain dark grey, which isn't part of it)",
		"- `photo.jpg`: picture, JPEG, 1600 × 900, ",
		". Shown with this message, as picture 2 of 4 (a copy 1024 × 576)",
		"numbered 00 to 05. `f00.png` was shown with this message, as picture 3 of 4 (a copy 32 × 32)",
		". Shown with this message, as picture 4 of 4 (a copy 1024 × 672)",
		"\nPictures 1 to 4 were shown to Fake Flash with this message, before its words, in that order: copies at most 1,024 px across.",
	} {
		if !strings.Contains(m.FilesNote, w) {
			t.Errorf("the note lacks %q:\n%s", w, m.FilesNote)
		}
	}
	if strings.Contains(m.FilesNote, "Only these facts") || strings.Contains(m.FilesNote, "other pictures") || strings.Contains(m.FilesNote, "what it shows") {
		t.Errorf("the note:\n%s", m.FilesNote)
	}
	if asked, _ := e.counts(); asked != 0 {
		t.Fatalf("the vision model was asked %d times", asked)
	}
	// The request: its server had the projector, the twin's definitions and note, and the
	// pictures in their order before one part with the words, the note and the room line.
	req := lastRequest(t, logPath)
	var twin any
	kit := kitOf(st)
	json.Unmarshal(kit.defs(), &twin) // a chat's start of today
	if req["_mmproj"] != proj || !reflect.DeepEqual(req["tools"], twin) {
		t.Fatalf("the request's projector %v, and tools %v", req["_mmproj"], req["tools"] != nil)
	}
	msgs := req["messages"].([]any)
	if _, note := msgText(msgs[0]); note != st.Note {
		t.Fatal("the note sent isn't the chat's")
	}
	parts := msgs[1].(map[string]any)["content"].([]any)
	if len(parts) != 5 {
		t.Fatalf("%d parts", len(parts))
	}
	for i, p := range parts[:4] {
		u := p.(map[string]any)["image_url"].(map[string]any)["url"].(string)
		data, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(u, "data:image/jpeg;base64,"))
		if h := sha256.Sum256(data); hex.EncodeToString(h[:]) != sums[i+1] {
			t.Errorf("part %d isn't picture %d", i, i+1)
		}
	}
	m = sess.Messages[0]
	text := parts[4].(map[string]any)
	if text["type"] != "text" || m.RoomLine == "" || m.TimeLine == "" || text["text"] != "What do these show?\n\n"+m.FilesNote+"\n\n"+m.TimeLine+"\n\n"+m.RoomLine {
		t.Fatalf("the text part: %q", text["text"])
	}
	// The room line counts the pictures (1,272 tokens) with the note and the definitions.
	took, _ := strconv.Atoi(strings.ReplaceAll(regexp.MustCompile(`takes about ([\d,]+) of`).FindStringSubmatch(m.RoomLine)[1], ",", ""))
	if least := estimateTokens(st.Note) + kit.tokens() + 1272; took < least {
		t.Fatalf("the line says %d, the note, definitions and pictures alone %d", took, least)
	}
	if v := a.sessionView(sess); !v.Sees || v.ToolTokens != kit.tokens() || v.NoteTokens != estimateTokens(st.Note)+roomLineTokens+kit.tokens() {
		t.Fatalf("the chat's view: sees %v, %d and %d tokens", v.Sees, v.NoteTokens, v.ToolTokens)
	}
	if v := engineView(t, a, "fake"); !v.Sees || v.NoteTokens != estimateTokens(spec.noteFor(kit, !a.config().SkillsAuto, a.deskFacts(), a.skillIndexFor(toolSetVersion), withDiagrams(diagramsFor(kit), "")))+roomLineTokens+kit.tokens() ||
		v.ToolTokens != kit.tokens() {
		t.Fatalf("the engine's view: %+v", v)
	}
	images := func(content any) string { // a message's pictures as sent
		var out []string
		for _, p := range content.([]any) {
			if pm := p.(map[string]any); pm["type"] == "image_url" {
				out = append(out, pm["image_url"].(map[string]any)["url"].(string))
			}
		}
		return strings.Join(out, "|")
	}
	first := images(parts)

	// Write again: the same pictures, as the same bytes; the words with the new room line.
	g2, err := a.gens.Start(chatReq{SessionID: sess.ID, Regenerate: true, Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g2)
	msgs = lastRequest(t, logPath)["messages"].([]any)
	again := msgs[1].(map[string]any)["content"]
	sess, _ = a.sessions.Get(sess.ID)
	if images(again) != first || len(again.([]any)) != 5 || again.([]any)[4].(map[string]any)["text"] != "What do these show?\n\n"+m.FilesNote+"\n\n"+m.TimeLine+"\n\n"+sess.Messages[0].RoomLine || sess.Messages[0].TimeLine != m.TimeLine {
		t.Fatal("written again, the message didn't go as it did")
	}
	if sess.Messages[1].Content != "Hello there. I see 4 pictures." {
		t.Fatalf("written again: %q", sess.Messages[1].Content)
	}
	sent, _ := json.Marshal(msgs[1])

	// The next turn: that message as it went, byte for byte; the newest has no pictures.
	g3, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "and the wide one?", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g3)
	req = lastRequest(t, logPath)
	msgs = req["messages"].([]any)
	if got, _ := json.Marshal(msgs[1]); !bytes.Equal(got, sent) || !reflect.DeepEqual(req["tools"], twin) {
		t.Fatal("the next turn sent the message with its pictures otherwise")
	}
	if _, c := msgText(msgs[3]); asTyped(c) != "and the wide one?" {
		t.Fatalf("the newest went as %q", c)
	}
	if sess, _ = a.sessions.Get(sess.ID); sess.Messages[3].Content != "Hello there." {
		t.Fatalf("the next reply: %q", sess.Messages[3].Content)
	}

	// Changed: the message keeps its pictures, the same bytes.
	zero := 0
	g4, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "What's in them?", Model: "engine:fake", Thinking: "off", EditAt: &zero})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g4)
	msgs = lastRequest(t, logPath)["messages"].([]any)
	changed := msgs[1].(map[string]any)["content"].([]any)
	if images(changed) != first || !strings.HasPrefix(changed[4].(map[string]any)["text"].(string), "What's in them?\n\n"+m.FilesNote+"\n\n[Chimera: ") {
		t.Fatal("changed, the message didn't keep its pictures")
	}

	// More than a message shows: the first six, and the note and the reply say why.
	var eight []chatAttachment
	for i, n := range []string{"apple", "boat", "cat", "door", "egg", "fox", "goat", "hat"} {
		eight = append(eight, up(n+".png", pngOf(t, flat(64+i, 64, color.NRGBA{uint8(30 * i), 90, 160, 255}))))
	}
	g5, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "and these?", Model: "engine:fake", Thinking: "off", Attachments: eight})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g5)
	sess, _ = a.sessions.Get(sess.ID)
	m5, r5 := sess.Messages[2], sess.Messages[3]
	if shownCount(m5.Attached) != showMax || !strings.Contains(m5.FilesNote, "Pictures 1 to 6 were shown to Fake Flash with this message, before its words, in that order: copies at most 1,024 px across. The other pictures come with only their facts (a message shows up to 6).") {
		t.Fatalf("eight pictures: %d shown, the note:\n%s", shownCount(m5.Attached), m5.FilesNote)
	}
	if r5.Content != "Hello there. I see 6 pictures." || r5.Note != "Only 6 of the 8 pictures were shown to Fake Flash (a message shows up to 6); the rest went with their facts." {
		t.Fatalf("eight pictures, the reply: %q, %q", r5.Content, r5.Note)
	}
	if asked, _ := e.counts(); asked != 0 {
		t.Fatal("the pictures over the cap were described")
	}
}

// A chat that sees, whose server can't see now (its projector's drive is gone), keeps its note
// and definitions and sends a fixed line in place of each message's pictures, saying why in the
// reply's note; once the drive is back, the next reply starts the server again with it and the
// pictures go again, the same bytes. A copy that's gone goes as the line too.
func TestASeeingChatWhoseServerCantSeeNow(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logPath, proj, e, up := seeingApp(t, nil)
	gen, err := a.gens.Start(chatReq{Message: "look", Model: "engine:fake", Thinking: "off", Folder: folder,
		Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	firstReq := lastRequest(t, logPath)
	first, _ := json.Marshal(firstReq["messages"].([]any)[1])
	sess, _ := a.sessions.Get(gen.sessionID)
	st := *sess.Start
	text := sess.Messages[0].Content + "\n\n" + sess.Messages[0].FilesNote + "\n\n" + sess.Messages[0].TimeLine + "\n\n" + sess.Messages[0].RoomLine

	a.engines.Stop("fake")
	if err := os.Rename(proj, proj+".away"); err != nil {
		t.Fatal(err)
	}
	if sees, why := a.engines.Sees("fake"); sees || !strings.Contains(why, "isn't at") {
		t.Fatalf("with its drive gone: %v %q", sees, why)
	}
	g2, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "use look_at logo.png", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g2)
	reqs := requests(t, logPath)
	req := reqs[len(reqs)-2] // the round's first request
	msgs := req["messages"].([]any)
	var twin any
	json.Unmarshal(kitOf(&st).defs(), &twin) // what the chat started with
	if req["_mmproj"] != nil || !reflect.DeepEqual(req["tools"], twin) {
		t.Fatal("blind, it should keep its definitions, and its server can't have had the projector")
	}
	if _, note := msgText(msgs[0]); note != st.Note {
		t.Fatal("blind, its note changed")
	}
	if _, c := msgText(msgs[1]); c != picturesGoneLine+"\n\n"+text {
		t.Fatalf("the message with a picture went as %q", c)
	}
	sess, _ = a.sessions.Get(sess.ID)
	r2 := sess.Messages[3]
	if !strings.HasPrefix(r2.Note, "Fake Flash couldn't see this chat's pictures in this reply: its vision projector isn't at "+proj+" (is the drive plugged in?). A line saying so went in their place.") {
		t.Fatalf("the reply's note: %q", r2.Note)
	}
	// Its look says why it can't show it, with no vision model in between.
	if c := r2.Rounds[0].Calls[0]; !c.Error || c.Picture != nil || !strings.HasPrefix(c.Result, "`logo.png` can't be shown to you in this reply: its vision projector isn't at ") {
		t.Fatalf("the look: %+v", c)
	}
	if asked, _ := e.counts(); asked != 0 {
		t.Fatal("blind, the vision model was asked")
	}

	// The drive is back: the server is started again with its projector, and the picture goes again.
	if err := os.Rename(proj+".away", proj); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var statuses []string
	g3, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "and now?", Model: "engine:fake", Thinking: "off"})
	_, ch := g3.Subscribe()
	go func() {
		for ev := range ch {
			if ev.Type == "status" {
				mu.Lock()
				statuses = append(statuses, ev.Reason)
				mu.Unlock()
			}
		}
	}()
	waitSaved(t, a, g3)
	req = lastRequest(t, logPath)
	got, _ := json.Marshal(req["messages"].([]any)[1])
	mu.Lock()
	said := strings.Join(statuses, " | ")
	mu.Unlock()
	if req["_mmproj"] != proj || !bytes.Equal(got, first) || !strings.Contains(said, "Restarting Fake Flash with its vision projector…") {
		t.Fatalf("with the drive back: projector %v, statuses %s, the message the same %v", req["_mmproj"], said, bytes.Equal(got, first))
	}
	if sess, _ = a.sessions.Get(sess.ID); sess.Messages[5].Note != "" {
		t.Fatalf("seeing again, the reply's note: %q", sess.Messages[5].Note)
	}

	// Its copy gone: the line in its place, and the reply says so.
	os.Remove(filepath.Join(a.dataDir, "sessions", "files", sess.ID, sess.Messages[0].Attached[0].Seen.Sum))
	g4, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "gone?", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g4)
	msgs = lastRequest(t, logPath)["messages"].([]any)
	if _, c := msgText(msgs[1]); c != picturesGoneLine+"\n\n"+text {
		t.Fatalf("with its copy gone the message went as %q", c)
	}
	if sess, _ = a.sessions.Get(sess.ID); !strings.Contains(sess.Messages[7].Note, "couldn't be shown some of this chat's pictures again") {
		t.Fatalf("with its copy gone, the reply's note: %q", sess.Messages[7].Note)
	}
}

// A chat whose pictures went to an engine that sees, sent to another engine that doesn't: that
// one starts the chat afresh, blind, and gets the line in place of each message's pictures (its
// server would refuse them), and the reply says so.
func TestPicturesShownToOneEngineDontGoToAnother(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	t.Setenv("HOME", home)
	proj := fakeProjector(t, "mmproj-fake.gguf", true)
	a, logPath := standInEngines(t, func(s *EngineSpec) {
		if s.ID == "fake" {
			s.Vision = proj
		}
	}, "fake", "Fake Flash", "other", "Other Engine")
	up := uploader(t, a)
	g1, err := a.gens.Start(chatReq{Message: "look", Model: "engine:fake", Thinking: "off",
		Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g1)
	sess, _ := a.sessions.Get(g1.sessionID)
	m := sess.Messages[0]
	if !sess.Start.Sees || shownCount(m.Attached) != 1 || sess.Messages[1].Content != "Hello there. I see 1 picture." {
		t.Fatalf("with the engine that sees: %+v", sess.Messages[1])
	}
	a.engines.Stop("fake") // they share InferSSD's device lock
	g2, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "and you?", Model: "engine:other", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g2)
	req := lastRequest(t, logPath)
	sess, _ = a.sessions.Get(sess.ID)
	if sess.Start.Sees || sess.Start.Engine != "other" || req["_mmproj"] != nil {
		t.Fatalf("the other engine's start: %+v", sess.Start)
	}
	if _, c := msgText(req["messages"].([]any)[1]); c != picturesGoneLine+"\n\nlook\n\n"+m.FilesNote+"\n\n"+m.TimeLine+"\n\n"+m.RoomLine {
		t.Fatalf("the message with a picture went to the other engine as %q", c)
	}
	if r := sess.Messages[3]; r.Content != "Hello there." || r.Note != "This chat's pictures can't go to Other Engine, so a line saying so went in their place." {
		t.Fatalf("the other engine's reply: %q, %q", r.Content, r.Note)
	}
}

// look_at shows an engine that sees the picture itself, and check_page its screenshot: a copy
// kept with the chat goes before what the call says, on that request and every later one, and
// no vision model is asked, room or not.
func TestLookAtAndCheckPageShowAnEngineThatSeesThePicture(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logPath, _, e, _ := seeingApp(t, nil)
	defer func(f func() (int64, bool)) { freeBesideEngineNow = f }(freeBesideEngineNow)
	freeBesideEngineNow = func() (int64, bool) { return 1 << 30, true } // no room for a vision model: it isn't asked anyway
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	ts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetVersion, sees: true, pictures: a.picturesOf(sess.ID), limit: 1024}
	res, shown, bad := toolCall(t, ts, "look_at", `{"path": "logo.png"}`)
	if bad || shown != "Looked at `logo.png`" || !strings.HasPrefix(res, "Above is `logo.png` (picture, PNG, 40 × 20, transparent background, ") ||
		!strings.HasSuffix(res, "), shown to you at 32 × 32 pixels. Its see-through parts are filled with plain dark grey, which isn't part of the picture.") {
		t.Fatalf("a look: %q (%s)", res, shown)
	}
	p := ts.lastPic
	if p == nil || p.W != 32 || p.H != 32 || p.Tokens != 10 || p.Filled != "dark" {
		t.Fatalf("its picture: %+v", p)
	}
	if _, err := a.sessions.Copy(sess.ID, p.Sum); err != nil {
		t.Fatalf("its copy: %v", err)
	}
	// Again in this reply: pointed back to, not sent again.
	ts.lastPic = nil
	if res, _, bad := toolCall(t, ts, "look_at", `{"path": "logo.png", "question": "and again?"}`); bad || ts.lastPic != nil || res != "`logo.png` was shown to you earlier in this reply, above: look at it there." {
		t.Fatalf("a second look: %q", res)
	}
	for args, want := range map[string]string{`{"path": "drawing.svg"}`: "is an SVG, which is code", `{"path": "notes.txt"}`: "isn't a picture"} {
		if res, _, bad := toolCall(t, ts, "look_at", args); !bad || !strings.Contains(res, want) {
			t.Errorf("look_at %s: %q", args, res)
		}
	}
	// A WebP only sips could read, with no sips: not passed through to its server.
	webp := append([]byte("RIFF\x24\x00\x00\x00WEBPVP8L\x18\x00\x00\x00\x2f"), 0x3f, 0xc0, 0x0f, 0x00)
	os.WriteFile(filepath.Join(folder, "frame.webp"), append(webp, make([]byte, 16)...), 0o644)
	defer func(s string) { sipsPath = s }(sipsPath)
	sipsPath = filepath.Join(folder, "no-sips")
	if res, _, bad := toolCall(t, ts, "look_at", `{"path": "frame.webp"}`); !bad || !strings.Contains(res, "can't be shown to you: it can't be read here") {
		t.Fatalf("a WebP without sips: %q", res)
	}
	sipsPath = "/usr/bin/sips"
	// Blind in this reply: says why, and asks no vision model.
	bts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetVersion, blind: "its server is running without its vision projector", pictures: a.picturesOf(sess.ID)}
	if res, shown, bad := toolCall(t, bts, "look_at", `{"path": "logo.png"}`); !bad || bts.lastPic != nil || shown != "Couldn't show `logo.png`: Fake Flash can't see pictures in this reply" ||
		res != "`logo.png` can't be shown to you in this reply: its server is running without its vision projector. Go on without what it shows, and say in your answer that you couldn't see it." {
		t.Fatalf("blind: %q (%s)", res, shown)
	}
	if asked, _ := e.counts(); asked != 0 {
		t.Fatal("a look asked the vision model")
	}

	// Through a reply: the picture before what look_at says, kept on the call, and the next turn
	// sends it the same.
	gen, err := a.gens.Start(chatReq{Message: "use look_at logo.png", Model: "engine:fake", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	reqs := requests(t, logPath)
	second := reqs[len(reqs)-1]["messages"].([]any)
	tool := second[3].(map[string]any)
	parts, ok := tool["content"].([]any)
	if !ok || len(parts) != 2 || parts[0].(map[string]any)["type"] != "image_url" || parts[1].(map[string]any)["type"] != "text" {
		t.Fatalf("the look went back as %v", tool["content"])
	}
	s2, _ := a.sessions.Get(gen.sessionID)
	reply := s2.Messages[1]
	c := reply.Rounds[0].Calls[0]
	if c.Picture == nil || c.Picture.W != 32 || parts[1].(map[string]any)["text"] != c.Result || !strings.HasPrefix(reply.Content, "Tool said: [Above is `logo.png` (picture, PNG, 40 × 20, ") ||
		!strings.HasSuffix(reply.Content, "[+1 picture]") {
		t.Fatalf("the call %+v, the answer %q", c, reply.Content)
	}
	u := parts[0].(map[string]any)["image_url"].(map[string]any)["url"].(string)
	data, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(u, "data:image/jpeg;base64,"))
	if h := sha256.Sum256(data); hex.EncodeToString(h[:]) != c.Picture.Sum {
		t.Fatal("the picture sent isn't the one kept")
	}
	g2, _ := a.gens.Start(chatReq{SessionID: s2.ID, Message: "thanks", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g2)
	third := lastRequest(t, logPath)["messages"].([]any)
	for i := 1; i < 4; i++ {
		x, _ := json.Marshal(second[i])
		y, _ := json.Marshal(third[i])
		if !bytes.Equal(x, y) {
			t.Fatalf("message %d went otherwise on the next turn", i)
		}
	}
	if asked, _ := e.counts(); asked != 0 {
		t.Fatal("a reply's look asked the vision model")
	}

	// check_page shows it a screenshot of the page.
	if chromePath() == "" {
		t.Log("no Chrome here: check_page's screenshot not checked")
		return
	}
	os.WriteFile(filepath.Join(folder, "page.html"), []byte(`<!doctype html><title>Hi</title><body style="background:#246;color:#fff"><h1>Hello</h1></body>`), 0o644)
	cts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetVersion, sees: true, pictures: a.picturesOf(sess.ID), limit: 1024}
	res, shown, bad = toolCall(t, cts, "check_page", `{"path": "page.html", "wait_seconds": 1}`)
	if bad || !strings.Contains(res, "Above is a screenshot of it, shown to you at 1024 × 640 pixels (the page ran at 1280 × 800).") || strings.Contains(res, "Nothing looked at") ||
		!strings.Contains(res, "The screenshot is kept outside the chat's folder") || !strings.HasPrefix(shown, "Checked `page.html`") {
		t.Fatalf("check_page: %q (%s)", res, shown)
	}
	if p := cts.lastPic; p == nil || p.W != 1024 || p.H != 640 || p.Tokens != 642 {
		t.Fatalf("its screenshot: %+v", p)
	}
	if asked, _ := e.counts(); asked != 0 {
		t.Fatal("check_page asked the vision model")
	}
}

// Copies for an engine that sees load nothing, so a start from typing stays up for them: the
// engine isn't stopped for its pictures, as it is for pictures to describe.
func TestPicturesShownToAnEngineDontStopItsTypedStart(t *testing.T) {
	a, _, _, e, up := seeingApp(t, nil)
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "fake", "ready")
	pid := enginePID(a, "fake")
	gen, err := a.gens.Start(chatReq{Message: "what is this logo?", Model: "engine:fake", Thinking: "off", Turntables: new(bool), WebGLB: new(bool),
		Attachments: []chatAttachment{up("logo.png", pngOf(t, flat(40, 40, color.NRGBA{255, 106, 0, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if p := enginePID(a, "fake"); p != pid {
		t.Fatalf("stopped for a picture it's shown: pid %d, then %d", pid, p)
	}
	sess, _ := a.sessions.Get(gen.sessionID)
	if r := sess.Messages[1]; r.Content != "Hello there. I see 1 picture." || shownCount(sess.Messages[0].Attached) != 1 {
		t.Fatalf("the reply: %q", r.Content)
	}
	if asked, _ := e.counts(); asked != 0 {
		t.Fatal("the picture was described")
	}
}

// A chat begun before its engine could see goes on as it began, byte for byte, once engines.json
// names a projector: its note, its definitions and its messages; a picture attached is described,
// as before. Updated ("Update this chat"), it starts afresh, seeing, and its server is started
// again with the projector.
func TestAChatBegunBlindStaysSoUntilItsUpdated(t *testing.T) {
	a, logPath, proj, e, up := seeingApp(t, nil)
	defer func(f func() (int64, bool)) { freeBesideEngineNow = f }(freeBesideEngineNow)
	freeBesideEngineNow = func() (int64, bool) { return 64 << 30, true } // room to describe beside it
	jsonPath := filepath.Join(a.dataDir, "engines.json")
	var specs []EngineSpec
	b, _ := os.ReadFile(jsonPath)
	json.Unmarshal(b, &specs)
	specs[0].Vision = ""
	b, _ = json.Marshal(specs)
	os.WriteFile(jsonPath, b, 0o644)
	touch(t, jsonPath)
	g1, err := a.gens.Start(chatReq{Message: "first", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g1)
	before := lastRequest(t, logPath)
	sess, _ := a.sessions.Get(g1.sessionID)
	if sess.Start.Sees {
		t.Fatal("a chat begun before its engine could see sees")
	}

	specs[0].Vision = proj
	b, _ = json.Marshal(specs)
	os.WriteFile(jsonPath, b, 0o644)
	touch(t, jsonPath)
	if sees, _ := a.engines.Sees("fake"); !sees {
		t.Fatal("the engine should be about to see now")
	}
	g2, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "second", Model: "engine:fake", Thinking: "off",
		Attachments: []chatAttachment{up("logo.png", pngOf(t, flat(40, 40, color.NRGBA{255, 106, 0, 255})))}})
	waitSaved(t, a, g2)
	after := lastRequest(t, logPath)
	x, _ := json.Marshal(before["messages"].([]any)[:2])
	y, _ := json.Marshal(after["messages"].([]any)[:2])
	bt, _ := json.Marshal(before["tools"])
	at, _ := json.Marshal(after["tools"])
	if !bytes.Equal(x, y) || !bytes.Equal(bt, at) || after["_mmproj"] != nil {
		t.Fatalf("it went otherwise once its engine could see (the server restarted with the projector: %v)", after["_mmproj"])
	}
	sess, _ = a.sessions.Get(sess.ID)
	if sess.Start.Sees || shownCount(sess.Messages[2].Attached) != 0 || !strings.Contains(sess.Messages[2].FilesNote, "What it shows:") {
		t.Fatalf("a chat begun blind: sees %v, the note:\n%s", sess.Start.Sees, sess.Messages[2].FilesNote)
	}
	if asked, _ := e.counts(); asked != 1 {
		t.Fatalf("its picture was looked at %d times", asked)
	}
	if v := a.sessionView(sess); v.Sees || v.ToolTokens != kitOf(sess.Start).tokens() {
		t.Fatalf("its view: %+v", v)
	}

	// Updated: it sees from its next message, on a server started again with the projector.
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	if code, body := notesCall(t, srv, "POST", "/api/sessions/"+sess.ID+"/update-start", nil); code != 200 {
		t.Fatalf("update: %d %s", code, body)
	}
	g3, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "third", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g3)
	req := lastRequest(t, logPath)
	sess, _ = a.sessions.Get(sess.ID)
	var twin any
	json.Unmarshal(kitOf(sess.Start).defs(), &twin) // a chat's start of today
	if !sess.Start.Sees || req["_mmproj"] != proj || !reflect.DeepEqual(req["tools"], twin) || !noteSees(sess.Start.Note) {
		t.Fatalf("updated: sees %v, projector %v", sess.Start.Sees, req["_mmproj"])
	}
	// Its earlier picture was described, not shown: it goes as it went, its words and their note.
	if _, c := msgText(req["messages"].([]any)[3]); !strings.HasPrefix(c, "second\n\n"+sess.Messages[2].FilesNote) {
		t.Fatalf("the described picture's message went as %q", c)
	}
}
