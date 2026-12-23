package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// pythonWith is a Python of this computer's that has these modules ("" when none does).
func pythonWith(modules ...string) string {
	home, _ := os.UserHomeDir()
	for _, py := range []string{os.Getenv("CHIMERA_TEST_PYTHON"), findPython(), pcVenvPython(filepath.Join(home, "chimera-tools", "comfyui"))} {
		if py == "" || !fileExists(py) {
			continue
		}
		cmd := exec.Command(py, "-c", "import "+strings.Join(modules, ", "))
		cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
		if cmd.Run() == nil {
			return py
		}
	}
	return ""
}

// runStandInComfy starts the stand-in ComfyUI by itself, as one the person runs, with these model files (folder/name).
func runStandInComfy(t *testing.T, models ...string) (url, dir string) {
	t.Helper()
	return runToldComfy(t, nil, models...)
}

// runToldComfy is runStandInComfy with things it's told to do (testdata/fake_comfyui_main.py).
func runToldComfy(t *testing.T, told map[string]any, models ...string) (url, dir string) {
	t.Helper()
	py := findPython()
	if py == "" || runtime.GOOS == "windows" {
		t.Skip("needs Python for the stand-in ComfyUI")
	}
	dir = t.TempDir()
	main, err := os.ReadFile(filepath.Join("testdata", "fake_comfyui_main.py"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(told)
	os.WriteFile(filepath.Join(dir, "main.py"), main, 0o644)
	os.WriteFile(filepath.Join(dir, "standin.json"), b, 0o644)
	for _, m := range models {
		p := filepath.Join(dir, "models", filepath.FromSlash(m))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("made up"), 0o644)
	}
	args := []string{filepath.Join(dir, "main.py"), "--listen", "127.0.0.1", "--port", strconv.Itoa(freePort(t)), "--whitelist-custom-nodes", comfyNode}
	for _, d := range []string{"input", "output", "temp", "user"} {
		os.MkdirAll(filepath.Join(dir, "run", d), 0o755)
		args = append(args, "--"+d+"-directory", filepath.Join(dir, "run", d))
	}
	args = append(args, "--front-end-root", dir, "--models-directory", filepath.Join(dir, "models"))
	cmd := exec.Command(py, args...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	url = "http://127.0.0.1:" + args[4]
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if resp, err := http.Get(url + "/system_stats"); err == nil {
			resp.Body.Close()
			return url, dir
		}
		if time.Now().After(end) {
			t.Fatal("the stand-in ComfyUI didn't start")
		}
	}
}

// seenAt is what the stand-in was asked, in order.
func seenAt(t *testing.T, url string) [][]json.RawMessage {
	t.Helper()
	resp, err := http.Get(url + "/seen")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var s struct {
		Asked [][]json.RawMessage `json:"asked"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s.Asked
}

// readTestGLB reads a GLB's JSON and its binary part.
func readTestGLB(t *testing.T, b []byte) (doc struct {
	Asset  struct{ Generator string }
	Meshes []struct {
		Name       string
		Primitives []struct {
			Attributes map[string]int
			Indices    int
		}
	}
	Images    []struct{ MimeType string }
	Samplers  []struct{ MinFilter int }
	Accessors []struct {
		BufferView, Count int
		Min, Max          []float64
	}
	BufferViews []struct{ ByteOffset, ByteLength int }
}, body []byte) {
	t.Helper()
	if len(b) < 20 || string(b[:4]) != "glTF" || int(binary.LittleEndian.Uint32(b[8:])) != len(b) {
		t.Fatalf("not a GLB: %d bytes", len(b))
	}
	n := int(binary.LittleEndian.Uint32(b[12:]))
	if err := json.Unmarshal(b[20:20+n], &doc); err != nil {
		t.Fatal(err)
	}
	return doc, b[28+n:]
}

// TRELLIS.2's colours drift (a teal comes back green), so the Head brings the model's back to the picture's, on the sides
// nobody sees in it too. A grey stays a grey, colours that were right stay as they are, and where the picture doesn't fit
// the model nothing is touched. The toy, its drift and its pictures are made in testdata/trellis_colours.py.
func TestTheTrellisHeadBringsItsColoursToThePictures(t *testing.T) {
	py := pythonWith("PIL", "numpy")
	if py == "" {
		t.Skip("no Python with Pillow and numpy here (CHIMERA_TEST_PYTHON names one)")
	}
	cmd := exec.Command(py, filepath.Join("testdata", "trellis_colours.py"), filepath.Join("..", "heads", "trellis-3d"))
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	var e bytes.Buffer
	cmd.Stderr = &e
	o, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v\n%s", err, &e)
	}
	type colours map[string][3]float64
	type out struct {
		Changed bool
		Colours colours
	}
	var r struct {
		Should, Were    colours
		Drifted, Behind out
		RightAlready    out  `json:"right already"`
		SomethingElse   out  `json:"something else"`
		NothingInIt     bool `json:"nothing in it"`
		NotAModel       bool `json:"not a model"`
		Shown           [3]float64
	}
	if err := json.Unmarshal(o, &r); err != nil {
		t.Fatalf("%v: %s", err, o)
	}
	hue := func(c [3]float64) float64 {
		return math.Atan2(math.Sqrt(3)*(c[1]-c[2]), 2*c[0]-c[1]-c[2]) * 180 / math.Pi
	}
	off := func(a, b [3]float64) float64 { return math.Abs(math.Remainder(hue(a)-hue(b), 360)) }
	for _, name := range []string{"teal", "orange", "red"} {
		if was := off(r.Were[name], r.Should[name]); was < 25 {
			t.Errorf("the test's own drift: %s is only %.0f degrees off", name, was)
		}
		for side, got := range map[string]out{"from the front": r.Drifted, "from behind": r.Behind} {
			if now := off(got.Colours[name], r.Should[name]); !got.Changed || now > 12 {
				t.Errorf("%s, pictured %s: %v, still %.0f degrees off %v", name, side, got.Colours[name], now, r.Should[name])
			}
		}
	}
	if off(r.Shown, r.Should["teal"]) > 12 {
		t.Errorf("the preview still shows the teal as %v", r.Shown)
	}
	for side, got := range map[string]out{"from the front": r.Drifted, "from behind": r.Behind} {
		for _, grey := range []string{"grey", "iron"} { // from the front the iron can't be seen: the teal it's like must not tint it
			if g := got.Colours[grey]; math.Abs(g[0]-g[1]) > 6 || math.Abs(g[1]-g[2]) > 6 {
				t.Errorf("the %s, pictured %s, got a tint: %v", grey, side, g)
			}
		}
	}
	same := func(what string, got out, want colours) {
		if got.Changed {
			t.Errorf("%s: its colours were changed", what)
		}
		for name, c := range got.Colours {
			for i := range c {
				if math.Abs(c[i]-want[name][i]) > 4 { // JPEG
					t.Errorf("%s: %s is %v, it was %v", what, name, c, want[name])
					break
				}
			}
		}
	}
	same("a model whose colours were right", r.RightAlready, r.Should)
	same("a picture of something else", r.SomethingElse, r.Were)
	if !r.NothingInIt || !r.NotAModel {
		t.Errorf("an empty picture or a broken model isn't let be: %v %v", r.NothingInIt, r.NotAModel)
	}
}

// The TRELLIS.2 Head's job, on the stand-in ComfyUI: the picture is cut out, centred on black and given to TRELLIS.2; the
// model comes back stood on the ground at its middle, named, its textures as JPEGs, with a picture of its four sides.
// Only options the words ask for count, except for the bare shapes Chimera asks for itself.
func TestTheTrellisHeadsJob(t *testing.T) {
	py := pythonWith("PIL", "numpy")
	if py == "" {
		t.Skip("no Python with Pillow and numpy here (CHIMERA_TEST_PYTHON names one)")
	}
	url, dir := runStandInComfy(t)
	job := filepath.Join("..", "heads", "trellis-3d", "job.py")
	if !fileExists(job) {
		t.Skip("no heads/ here")
	}
	// A blue block left of the middle of a grey picture. (The stand-in's mask is a disc in the middle.)
	im := image.NewNRGBA(image.Rect(0, 0, 300, 200))
	for y := range 200 {
		for x := range 300 {
			im.Set(x, y, color.NRGBA{180, 180, 180, 255})
			if x > 100 && x < 200 && y > 60 && y < 140 {
				im.Set(x, y, color.NRGBA{20, 60, 200, 255})
			}
		}
	}
	encode := func(im image.Image) string {
		var b bytes.Buffer
		png.Encode(&b, im)
		return base64.StdEncoding.EncodeToString(b.Bytes())
	}
	type result struct {
		OK        bool
		Summary   string
		Error     string
		Retryable bool
		Files     []struct{ Path string }
	}
	start := func(words, picture, opts string) (*exec.Cmd, string, *bytes.Buffer, *bytes.Buffer) {
		out := t.TempDir()
		cmd := exec.Command(py, job, out)
		cmd.Env = append(os.Environ(), "COMFYUI_URL="+url, "PYTHONDONTWRITEBYTECODE=1", "http_proxy=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1") // a proxy isn't asked for this computer
		cmd.Stdin = strings.NewReader(`{"request": ` + strconv.Quote(words) + `, "image": {"name": "my toy, blue.png", "data_base64": "` + picture + `"}, "options": ` + opts + `}`)
		var o, e bytes.Buffer
		cmd.Stdout, cmd.Stderr = &o, &e
		return cmd, out, &o, &e
	}
	run := func(words, picture, opts string) (result, string, string) {
		t.Helper()
		cmd, out, o, e := start(words, picture, opts)
		_ = cmd.Run()
		var r result
		if err := json.Unmarshal(lastJSONLine(o.Bytes()), &r); err != nil {
			t.Fatalf("it printed %q\n%s", o, e)
		}
		return r, out, e.String()
	}
	// the workflow it last sent, as text, and what it sent it with
	sent := func() string {
		asked := seenAt(t, url)
		for i := len(asked) - 1; i >= 0; i-- {
			if string(asked[i][0]) == `"/prompt"` {
				return string(asked[i][1])
			}
		}
		return ""
	}
	input := func(wf, node, name string) string {
		m := regexp.MustCompile(`"` + node + `": \{"class_type": "\w+", "inputs": \{[^{}]*"` + regexp.QuoteMeta(name) + `": ("?[^",}]+)`).FindStringSubmatch(wf)
		if m == nil {
			return ""
		}
		return m[1]
	}

	r, out, said := run("turn this into a 3d model", encode(im), `{"seed": 7, "detail": "high", "texture": true}`)
	if !r.OK || len(r.Files) != 2 || r.Files[0].Path != "my_toy_blue_3d.glb" || r.Files[1].Path != "my_toy_blue_preview.png" {
		t.Fatalf("%+v\n%s", r, said)
	}
	b, _ := os.ReadFile(filepath.Join(out, r.Files[0].Path))
	doc, body := readTestGLB(t, b)
	pos := doc.Accessors[doc.Meshes[0].Primitives[0].Attributes["POSITION"]]
	near := func(a, b float64) bool { return a-b < 1e-5 && b-a < 1e-5 }
	for i, want := range [][2]float64{{-0.2, 0.2}, {0, 1}, {-0.1, 0.1}} { // the stand-in's box, 0.4 by 1 by 0.2, on the ground at its middle
		if !near(pos.Min[i], want[0]) || !near(pos.Max[i], want[1]) {
			t.Errorf("axis %d goes from %v to %v, want %v", i, pos.Min[i], pos.Max[i], want)
		}
	}
	at := doc.BufferViews[pos.BufferView]
	first := body[at.ByteOffset : at.ByteOffset+12]
	var y float32
	binary.Decode(first[4:8], binary.LittleEndian, &y)
	if y != 0 {
		t.Errorf("its lowest corner is at %v: the numbers say the ground, its points don't", y)
	}
	if doc.Meshes[0].Name != "my_toy_blue" || len(doc.Images) != 1 || doc.Images[0].MimeType != "image/jpeg" || doc.Samplers[0].MinFilter != 9987 || !strings.Contains(doc.Asset.Generator, "TRELLIS.2") {
		t.Errorf("the model: %+v", doc)
	}
	pf, err := os.Open(filepath.Join(out, r.Files[1].Path))
	if err != nil {
		t.Fatal(err)
	}
	pic, err := png.Decode(pf)
	pf.Close()
	if err != nil || pic.Bounds().Dx() != 4*pic.Bounds().Dy() {
		t.Errorf("the preview: %v %v", pic.Bounds(), err)
	}
	for _, want := range []string{"12 triangles", "2048 px textures", "0.40 m wide, 1.00 m tall and 0.20 m deep"} {
		if !strings.Contains(r.Summary, want) {
			t.Errorf("it doesn't say %q: %s", want, r.Summary)
		}
	}
	wf := sent()
	if input(wf, "thin", "target_face_count") != "20000" || input(wf, "colours", "texture_size") != "2048" || input(wf, "solid", "resolution") != "512" {
		t.Errorf("words that ask for no detail: thinned to %s, textures %s, from %s", input(wf, "thin", "target_face_count"), input(wf, "colours", "texture_size"), input(wf, "solid", "resolution"))
	}
	if strings.Contains(r.Summary, "seed 7.") || input(wf, "structure", "seed") == "7" {
		t.Errorf("a seed nobody asked for: %s", r.Summary)
	}
	if strings.Contains(wf, "{{") {
		t.Errorf("something wasn't filled in: %s", wf)
	}
	// What TRELLIS.2 was given: a square on black, the object filling it.
	f, err := os.Open(filepath.Join(dir, "run", "input", strings.Trim(input(wf, "picture", "image"), `"`)))
	if err != nil {
		t.Fatal(err)
	}
	given, err := png.Decode(f)
	f.Close()
	if err != nil || given.Bounds().Dx() != 1024 || given.Bounds().Dy() != 1024 {
		t.Fatalf("it was given %v %v", given.Bounds(), err)
	}
	lum := func(x, y int) uint32 { r, g, b, _ := given.At(x, y).RGBA(); return (r + g + b) >> 8 }
	// The mask's disc is wider than tall in a picture that is: it reaches the sides, with as much black above it as below.
	if lum(12, 512) == 0 || lum(1011, 512) == 0 || lum(512, 512) == 0 || lum(512, 12) != 0 || lum(512, 1011) != 0 || lum(512, 200) == 0 || lum(512, 823) == 0 {
		t.Errorf("what it was given isn't the object filling a black square: sides %d %d, middle %d, top %d, bottom %d, just inside %d %d",
			lum(12, 512), lum(1011, 512), lum(512, 512), lum(512, 12), lum(512, 1011), lum(512, 200), lum(512, 823))
	}
	last := -1.0
	for _, l := range strings.Split(said, "\n") {
		var ev struct {
			Event    string
			Fraction float64
			Message  string
		}
		if json.Unmarshal([]byte(l), &ev) != nil || ev.Event != "progress" {
			continue
		}
		if ev.Fraction < last {
			t.Errorf("its progress went back from %v to %v (%s)", last, ev.Fraction, ev.Message)
		}
		last = ev.Fraction
	}
	if last != 1 {
		t.Errorf("its progress ended at %v:\n%s", last, said)
	}

	// Options the words ask for.
	r, _, _ = run("a high detail 3d model of this, seed 7", encode(im), `{"seed": 7, "detail": "high"}`)
	if wf = sent(); !r.OK || input(wf, "thin", "target_face_count") != "80000" || input(wf, "colours", "texture_size") != "4096" || input(wf, "structure", "seed") != "7" || !strings.Contains(r.Summary, "seed 7.") {
		t.Errorf("asked for: %+v\n%s", r, wf)
	}
	r, _, _ = run("an untextured mesh of this", encode(im), `{"texture": false}`)
	if wf = sent(); !r.OK || r.Files[0].Path != "my_toy_blue_mesh.glb" || !strings.Contains(r.Summary, "untextured") || strings.Contains(wf, "BakeTexture") || strings.Contains(wf, "UnwrapMesh") {
		t.Errorf("untextured: %+v\n%s", r, wf)
	}
	// Chimera's own words for a game prop's bare shape: no paint, and thin enough.
	r, _, _ = run("make a 3D mesh", encode(im), `{"texture": false}`)
	if wf = sent(); !r.OK || strings.Contains(wf, "BakeTexture") || input(wf, "thin", "target_face_count") != "20000" || input(wf, "solid", "resolution") != "512" {
		t.Errorf("a prop's bare shape: %+v\n%s", r, wf)
	}

	// A cut-out with nothing in it, no picture at all, and one that isn't a picture.
	if r, _, _ = run("3d", encode(image.NewNRGBA(image.Rect(0, 0, 64, 64))), `{}`); r.OK || r.Retryable || !strings.Contains(r.Error, "Nothing was left") {
		t.Errorf("an empty picture: %+v", r)
	}
	if r, _, _ = run("3d", "", `{}`); r.OK || !strings.Contains(r.Error, "Attach a picture") {
		t.Errorf("no picture: %+v", r)
	}
	if r, _, _ = run("3d", base64.StdEncoding.EncodeToString([]byte("not a picture")), `{}`); r.OK || r.Retryable || !strings.Contains(r.Error, "isn't a picture") {
		t.Errorf("not a picture: %+v", r)
	}

	// Stopped, it stops its own job in ComfyUI. (A job of somebody else's is in the way, so it waits.)
	resp, err := http.Post(url+"/prompt", "application/json", strings.NewReader(`{"client_id": "somebody else", "prompt": {"a": {"class_type": "TestJob", "inputs": {"seconds": 60}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	cmd, _, _, _ := start("turn this into a 3d model", encode(im), `{}`)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	queued := func() (running, waiting int) {
		resp, err := http.Get(url + "/queue")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var q map[string][]json.RawMessage
		json.NewDecoder(resp.Body).Decode(&q)
		return len(q["queue_running"]), len(q["queue_pending"])
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, w := queued(); w == 1 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("its job never got to ComfyUI")
		}
	}
	cmd.Process.Signal(syscall.SIGTERM)
	cmd.Wait()
	if running, waiting := queued(); running != 1 || waiting != 0 {
		t.Errorf("after it was stopped ComfyUI has %d at work and %d waiting, want somebody else's alone", running, waiting)
	}
}

// onAMadeUpMac has a copy of the TRELLIS.2 Head read what macOS says of its memory from the stand-in ComfyUI's account.
// wait is how many seconds it gives memory to come free.
func onAMadeUpMac(t *testing.T, head string, wait int) {
	t.Helper()
	job, err := os.ReadFile(filepath.Join(head, "job.py"))
	if err != nil || bytes.Count(job, []byte("\nWAIT = 20 ")) != 1 {
		t.Fatalf("the Head's job isn't as it was: %v", err)
	}
	os.WriteFile(filepath.Join(head, "the_job.py"), bytes.Replace(job, []byte("\nWAIT = 20 "), fmt.Appendf(nil, "\nWAIT = %d ", wait), 1), 0o644)
	os.WriteFile(filepath.Join(head, "job.py"), []byte(`
import os, runpy, subprocess, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import comfy
real = subprocess.run
def run(cmd, **how):
    if cmd[0] != "/usr/bin/vm_stat":
        return real(cmd, **how)
    pages = comfy.get_json("/memory")["free"] * 1e9 / 16384
    return subprocess.CompletedProcess(cmd, 0, "Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free: %d.\nPages active: 99999999.\n" % pages, "")
subprocess.run = run
runpy.run_path(os.path.join(sys.path[0], "the_job.py"), run_name="__main__")
`), 0o644)
}

// trellisOnAMac is an app with Chimera's own TRELLIS.2 Head and the stand-in ComfyUI, on a Mac that has gb of memory for
// them: a model takes 16, all but 2 of it comes back within a second of its being asked, and those 2 only once it ends.
func trellisOnAMac(t *testing.T, gb float64) *comfyRig {
	t.Helper()
	py := pythonWith("PIL", "numpy")
	if py == "" || exec.Command(resolved(py), "-E", "-s", "-c", "import PIL, numpy").Run() != nil {
		t.Skip("no Python with Pillow and numpy here (CHIMERA_TEST_PYTHON names one)")
	}
	r := comfyApp(t, map[string]any{"memory": map[string]any{"mac": gb, "model": 16, "keeps": 2, "back": 1}})
	os.Remove(filepath.Join(r.dir, "venv", "bin", "python"))
	os.Symlink(resolved(py), filepath.Join(r.dir, "venv", "bin", "python"))
	for _, m := range comfyModels["trellis"] {
		p := m.at(filepath.Join(r.dir, "models"))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("made up"), 0o644)
	}
	dir, err := r.a.installBuiltinHead("trellis-3d")
	if err != nil {
		t.Fatal(err)
	}
	onAMadeUpMac(t, dir, 20)
	memory := func() (m struct{ Holds, Free float64 }) {
		m.Free = gb
		if port := r.a.comfy.port(); port > 0 {
			if resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/memory", port)); err == nil {
				defer resp.Body.Close()
				json.NewDecoder(resp.Body).Decode(&m)
			}
		}
		return m
	}
	freeMemoryNow = func() (int64, bool) { return int64(memory().Free * 1e9), true } // (comfyApp puts it back)
	was := groupHolds
	groupHolds = func(int) int64 { return int64(memory().Holds * 1e9) }
	t.Cleanup(func() { groupHolds = was })
	r.a.tools.scan()
	if p := r.a.tools.Plugin("trellis-3d"); p == nil || !p.Probe.Have || !p.Probe.ComfyUI {
		t.Fatalf("the Head isn't ready: %+v", p)
	}
	return r
}

// A game's props are made one right after another on a Mac with little memory: none is refused for what the one before it
// still holds, or for what ComfyUI keeps for itself after it. Where there's plenty ComfyUI stays up from one to the next.
func TestAGamesPropsAreAllMadeOnASmallMac(t *testing.T) {
	for _, c := range []struct {
		mac    string
		gb     float64
		starts int
	}{{"16 GB", 11, 3}, {"24 GB", 19, 3}, {"64 GB", 56, 1}} {
		t.Run(c.mac, func(t *testing.T) {
			r := trellisOnAMac(t, c.gb)
			run := &assetRun{
				makers: []assetMaker{{Name: "this Mac", Mesh: "trellis-3d"}, {Device: "d2", Name: "another computer", Image: "pictures"}},
				run: func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
					if head == "pictures" {
						return []StepFile{{Name: "p.png", MIME: "image/png", Data: propPicture(t)}}, "", nil
					}
					return r.a.runHeadStep(ctx, m, head, input, progress)
				},
				finish: func(ctx context.Context, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
					return mesh, finishFacts{Size: [3]float64{1, 1, 1}, Triangles: 12, Outline: 1}, nil
				},
			}
			for _, j := range run.Make(context.Background(), []assetAsk{{Name: "crate", Kind: kindObject, Size: 1}, {Name: "barrel", Kind: kindObject, Size: 1}, {Name: "lamp", Kind: kindObject, Size: 1}}) {
				if j.err != nil || len(j.made.Data) == 0 {
					t.Errorf("the %s wasn't made: %v", j.made.Name, j.err)
				}
			}
			if pids, _ := r.started(t); len(pids) != c.starts {
				t.Errorf("ComfyUI was started %d times, not %d", len(pids), c.starts)
			}
			if left, _ := os.ReadDir(filepath.Join(r.a.comfy.workDir(), "input")); len(left) > 0 {
				t.Errorf("a run's pictures stayed: %v", left)
			}
		})
	}
}

// Too little memory free isn't the last word at once: what a model held comes back over some seconds, so the Head asks
// ComfyUI for it (one the person runs keeps its models until it's asked) and looks again for a while. When it's really
// too little it says so, as before. Behind another job it doesn't wait, and Stop ends the waiting.
func TestTheTrellisHeadWaitsForMemoryToComeBack(t *testing.T) {
	py := pythonWith("PIL", "numpy")
	if py == "" || runtime.GOOS != "darwin" {
		t.Skip("no Python with Pillow and numpy here (CHIMERA_TEST_PYTHON names one), or no Mac")
	}
	picture := base64.StdEncoding.EncodeToString(propPicture(t))
	type ran struct {
		OK, Retryable bool
		Error         string
		Said          string
		Took          time.Duration
	}
	// start is the Head on a Mac with gb of memory for ComfyUI, one of the person's own.
	start := func(url string, wait int) (*exec.Cmd, *bytes.Buffer, *bytes.Buffer) {
		t.Helper()
		head := filepath.Join(t.TempDir(), "head")
		if err := os.CopyFS(head, os.DirFS(filepath.Join("builtin-heads", "trellis-3d"))); err != nil {
			t.Fatal(err)
		}
		onAMadeUpMac(t, head, wait)
		cmd := exec.Command(py, filepath.Join(head, "job.py"), t.TempDir())
		cmd.Env = append(os.Environ(), "COMFYUI_URL="+url, "PYTHONDONTWRITEBYTECODE=1")
		cmd.Stdin = strings.NewReader(`{"request": "turn this into a 3d model", "image": {"name": "crate.png", "data_base64": "` + picture + `"}}`)
		var o, e bytes.Buffer
		cmd.Stdout, cmd.Stderr = &o, &e
		return cmd, &o, &e
	}
	run := func(url string, wait int) (r ran) {
		t.Helper()
		cmd, o, e := start(url, wait)
		begun := time.Now()
		_ = cmd.Run()
		if err := json.Unmarshal(lastJSONLine(o.Bytes()), &r); err != nil {
			t.Fatalf("it printed %q\n%s", o, e)
		}
		r.Said, r.Took = e.String(), time.Since(begun)
		return r
	}
	mac := func(gb float64) string {
		t.Helper()
		url, _ := runToldComfy(t, map[string]any{"memory": map[string]any{"mac": gb, "model": 16, "keeps": 2, "back": 1.5}})
		return url
	}
	const waiting = "Waiting for enough memory to come free"

	url := mac(19)
	if r := run(url, 20); !r.OK || strings.Contains(r.Said, waiting) {
		t.Errorf("the first model: %+v", r)
	}
	if r := run(url, 20); !r.OK || strings.Count(r.Said, waiting) != 1 {
		t.Errorf("the second, right after it: %+v", r)
	}

	url = mac(9)
	r := run(url, 1)
	if r.OK || !r.Retryable || r.Error != "There's only 8 GB of memory free here, too little for TRELLIS.2, which wants about 16. Close other big programs, or wait for big models to stop, and ask again." {
		t.Errorf("really too little: %+v", r)
	}
	if r.Took < time.Second || r.Took > 10*time.Second {
		t.Errorf("it gave up after %s, not after its second", r.Took)
	}
	for _, a := range seenAt(t, url) {
		if string(a[0]) == `"/prompt"` {
			t.Error("a model was begun with too little memory")
		}
	}

	resp, err := http.Post(url+"/prompt", "application/json", strings.NewReader(`{"client_id": "somebody else", "prompt": {"a": {"class_type": "TestJob", "inputs": {"seconds": 4}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if r := run(url, 20); !r.OK || strings.Contains(r.Said, waiting) {
		t.Errorf("behind somebody else's job: %+v", r)
	}

	cmd, o, _ := start(mac(9), 60)
	cmd.Stderr = nil
	said, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(said).ReadString('\n')
	begun := time.Now()
	cmd.Process.Signal(syscall.SIGTERM)
	cmd.Wait()
	if took := time.Since(begun); !strings.Contains(line, waiting) || took > 5*time.Second || o.Len() > 0 {
		t.Errorf("stopped as it waited (%q) it took %s and printed %q", line, took, o)
	}
}

// What a Head that works through ComfyUI says when it's asked whether it can run: on Chimera's own, by what's on the
// disk; else on one the person runs, by what that says it has; else what's missing, and where to get it.
func TestWhatTheHeadsSayTheyNeed(t *testing.T) {
	py := pythonWith("PIL", "numpy")
	if py == "" {
		t.Skip("no Python with Pillow and numpy here (CHIMERA_TEST_PYTHON names one)")
	}
	type said struct {
		Have    bool
		ComfyUI bool
		Missing []string
		Sandbox struct{ Read []string }
	}
	probe := func(head string, env ...string) said {
		t.Helper()
		cmd := exec.Command(findPython(), filepath.Join("..", "heads", head, "run.py"), "--probe")
		cmd.Env = append([]string{"HOME=" + t.TempDir(), "PATH=/usr/bin:/bin", "PYTHONDONTWRITEBYTECODE=1", "COMFYUI_URL=http://127.0.0.1:1"}, env...)
		out, _ := cmd.Output()
		var s said
		if err := json.Unmarshal(lastJSONLine(out), &s); err != nil {
			t.Skipf("no heads/ here, or it printed %q", out)
		}
		return s
	}
	files := func(rows ...string) (out []string) {
		for _, row := range rows {
			for _, m := range comfyModels[row] {
				out = append(out, m.Dir+"/"+m.name())
			}
		}
		return out
	}
	has := func(s said, words string) bool { return strings.Contains(strings.Join(s.Missing, "; "), words) }

	if s := probe("trellis-3d"); s.Have || s.ComfyUI || !has(s, "ComfyUI isn't installed: Models → Browse → Picture and 3D tools → Install") {
		t.Errorf("with no ComfyUI: %+v", s)
	}
	// Chimera's own.
	mine := t.TempDir()
	put := func(rel string) {
		p := filepath.Join(mine, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o755)
	}
	for _, f := range files("trellis") {
		put("models/" + f)
	}
	put("ComfyUI/main.py")
	put("ComfyUI/custom_nodes/" + comfyNode + "/__init__.py")
	put("venv/bin/python")
	if s := probe("trellis-3d", "CHIMERA_COMFYUI="+mine); !s.Have || !s.ComfyUI || len(s.Missing) != 0 || !slices.Contains(s.Sandbox.Read, mine) {
		t.Errorf("on Chimera's own: %+v", s)
	}
	os.Remove(filepath.Join(mine, "models", "vae", "trellis_2_shape_vae_bf16.safetensors"))
	if s := probe("trellis-3d", "CHIMERA_COMFYUI="+mine); s.Have || !has(s, "1 of its 5 model files (trellis_2_shape_vae_bf16.safetensors) isn't downloaded yet") {
		t.Errorf("a model short: %+v", s)
	}
	if s := probe("room-3d", "CHIMERA_COMFYUI="+mine, "OLLAMA_HOST=http://127.0.0.1:1"); s.Have || !has(s, "of its 12 model files") || !has(s, "Ollama isn't answering") {
		t.Errorf("the scenes on it: %+v", s)
	}
	if runtime.GOOS == "darwin" {
		put("models/vae/trellis_2_shape_vae_bf16.safetensors")
		os.RemoveAll(filepath.Join(mine, "ComfyUI", "custom_nodes"))
		if s := probe("trellis-3d", "CHIMERA_COMFYUI="+mine); s.Have || !has(s, "Chimera's fix for 3D convolutions") {
			t.Errorf("without the fixes for Apple's GPU: %+v", s)
		}
	}

	// One the person runs, with what the Head needs.
	url, _ := runStandInComfy(t, files("trellis")...)
	if s := probe("trellis-3d", "COMFYUI_URL="+url, "TRELLIS3D_PYTHON="+py); !s.Have || s.ComfyUI {
		t.Errorf("on the person's own: %+v", s)
	}
	if s := probe("trellis-3d", "COMFYUI_URL="+url); s.Have || !has(s, "no Python with Pillow and numpy") {
		t.Errorf("on the person's own, with no Python for it: %+v", s)
	}
	// The scenes need more; the model that draws what's too small may be missing there.
	sees := ollamaThatSees(t)
	blender := filepath.Join(t.TempDir(), "blender")
	os.WriteFile(blender, []byte("#!/bin/sh\n"), 0o755)
	scene := []string{"COMFYUI_URL=" + url, "ROOM3D_PYTHON=" + py, "ROOM3D_BLENDER=" + blender, "OLLAMA_HOST=" + sees}
	if s := probe("room-3d", scene...); s.Have || !has(s, "moge_2_vitl_normal_fp16.safetensors isn't in ComfyUI's models folder") {
		t.Errorf("the scenes on the person's own: %+v", s)
	}
	var some []string
	for _, f := range files("trellis", "scenes") {
		if !strings.Contains(f, "z_image") && !strings.HasSuffix(f, "/ae.safetensors") {
			some = append(some, f)
		}
	}
	url, _ = runStandInComfy(t, some...)
	scene[0] = "COMFYUI_URL=" + url
	if s := probe("room-3d", scene...); !s.Have || s.ComfyUI {
		t.Errorf("the scenes on the person's own, without the model that draws small things: %+v", s)
	}
}

// On Windows, which can't put one program in another's place, a Head goes on as a second one beside the first. It's told
// by name that the first one's input and output are its own: started without a window, it would have others, and wait
// for its job for good. (Here a child has them either way, so what's asked for is looked at.)
func TestAHeadHandsItsJobOnOnWindows(t *testing.T) {
	py := findPython()
	if py == "" || runtime.GOOS == "windows" {
		t.Skip("does as on Windows with this computer's Python")
	}
	next := filepath.Join(t.TempDir(), "next.py")
	os.WriteFile(next, []byte(`
import json, os, sys
print(json.dumps({"job": json.load(sys.stdin), "to": sys.argv[1:], "env": os.environ["MADE_UP"]}), flush=True)
sys.stderr.write("on its way\n")
sys.exit(3)
`), 0o600)
	for _, head := range []string{"trellis-3d", "room-3d"} {
		cmd := exec.Command(py, "-B", "-c", `
import os, subprocess, sys
sys.path.insert(0, sys.argv[1])
import comfy
call, asked = subprocess.call, {}
def started(cmd, **how):
    asked.update(how)
    return call(cmd, **how)
subprocess.call, os.name = started, "nt"
try:
    comfy.hand_over(sys.executable, sys.argv[2], ["the folder"], dict(os.environ, MADE_UP="yes"))
finally:
    print([asked.get(k) is getattr(sys, k) for k in ("stdin", "stdout", "stderr")])
`, filepath.Join("builtin-heads", head), next)
		cmd.Stdin = strings.NewReader(`{"request": "a toy"}`)
		var o, e bytes.Buffer
		cmd.Stdout, cmd.Stderr = &o, &e
		err := cmd.Run()
		if want := `{"job": {"request": "a toy"}, "to": ["the folder"], "env": "yes"}` + "\n[True, True, True]\n"; o.String() != want || e.String() != "on its way\n" {
			t.Errorf("%s: it printed %q and %q, want %q", head, &o, &e, want)
		}
		if cmd.ProcessState.ExitCode() != 3 {
			t.Errorf("%s: how the second one ended was lost: %v", head, err)
		}
	}
}

// Chimera's fixes for PyTorch on Apple's GPU give what the processor gives. It needs a Python with PyTorch: Chimera's own
// ComfyUI's, or the one CHIMERA_TEST_PYTHON names.
func TestTheFixesForApplesGPU(t *testing.T) {
	py := pythonWith("torch")
	if py == "" || runtime.GOOS != "darwin" {
		t.Skip("no Python with PyTorch here (CHIMERA_TEST_PYTHON names one)")
	}
	fix, err := builtinHeads.ReadFile("builtin-heads/room-3d/comfyui/" + comfyNode + "/__init__.py")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "fixes.py"), fix, 0o644)
	os.WriteFile(filepath.Join(dir, "check.py"), []byte(`
import time, torch
if not torch.backends.mps.is_available():
    print("no GPU"); raise SystemExit
import fixes
torch.manual_seed(1)
x, w, b = torch.randn(1, 8, 9, 9, 9), torch.randn(16, 8, 3, 3, 3), torch.randn(16)
want = torch.nn.functional.conv3d(x, w, b, padding=1)
got = torch.nn.functional.conv3d(x.to("mps"), w.to("mps"), b.to("mps"), padding=1)
assert got.device.type == "mps" and (got.cpu() - want).abs().max() < 1e-4, "conv3d"
layer = torch.nn.Conv3d(8, 4, 3).to("mps", torch.float16)
assert layer(x.to("mps", torch.float16)).dtype == torch.float16, "its type"
n = torch.randint(0, 5, (1000,))
assert torch.equal(torch.bincount(n.to("mps"), minlength=9).cpu(), torch.bincount(n, minlength=9)), "bincount"
assert torch.equal(torch.bincount(n), torch.bincount(n.clone())), "bincount on the processor"
t = time.time()
assert torch.bincount(torch.zeros(3000000, dtype=torch.long, device="mps")).tolist() == [3000000]
assert time.time() - t < 2, "still slow"
print("ok")
`), 0o644)
	cmd := exec.Command(py, filepath.Join(dir, "check.py"))
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "ok") && !strings.Contains(string(out), "no GPU") {
		t.Fatalf("%v\n%s", err, out)
	}
}
