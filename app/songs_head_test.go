package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// What the songs Head reads in a request (length, tempo, key, style, voice, language, the person's own words, the names
// it never uses), what it reads in words after a song, and what it asks of Ollama and takes from it.
func TestTheSongsHeadReadsARequest(t *testing.T) {
	py := findPython()
	if py == "" {
		t.Skip("no Python here")
	}
	runPythonChecks(t, exec.Command(py, filepath.Join("testdata", "songs_words.py"), filepath.Join("..", "heads", "songs")))
}

func runPythonChecks(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	cmd.Env = append(append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1", "http_proxy=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1"), cmd.Env...) // a proxy isn't asked for this computer
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// runStrictComfy starts the stand-in ComfyUI as Chimera starts ComfyUI for these Heads, refusing every workflow ComfyUI
// 0.47.2 would refuse. gives is the file it gives back as a picture, when it's there.
func runStrictComfy(t *testing.T) (url, gives string) {
	t.Helper()
	showUntried(t)
	py := findPython()
	if py == "" || runtime.GOOS == "windows" {
		t.Skip("needs Python for the stand-in ComfyUI")
	}
	dir := t.TempDir()
	gives = filepath.Join(dir, "gives.png")
	code, work, models := filepath.Join(dir, "code"), filepath.Join(dir, "run"), filepath.Join(dir, "models")
	for _, d := range []string{code, filepath.Join(work, "input"), filepath.Join(work, "output"), filepath.Join(work, "temp"), filepath.Join(work, "user")} {
		os.MkdirAll(d, 0o755)
	}
	for _, f := range []string{"fake_comfyui_main.py", "comfyui-nodes-0.47.2.json"} {
		b, err := os.ReadFile(filepath.Join("testdata", f))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(code, f), b, 0o644)
	}
	b, _ := json.Marshal(map[string]any{"strict": true, "gives": gives})
	os.WriteFile(filepath.Join(code, "standin.json"), b, 0o644)
	for _, row := range []string{"edit", "songs"} {
		for _, m := range comfyModels[row] {
			os.MkdirAll(filepath.Dir(m.at(models)), 0o755)
			os.WriteFile(m.at(models), []byte("made up"), 0o644)
		}
	}
	port := strconv.Itoa(freePort(t))
	args := []string{filepath.Join(code, "fake_comfyui_main.py"), "--listen", "127.0.0.1", "--port", port, "--front-end-root", dir, "--models-directory", models}
	for _, d := range []string{"input", "output", "temp", "user"} {
		args = append(args, "--"+d+"-directory", filepath.Join(work, d))
	}
	more, err := comfyPathsFor(work)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(py, append(args, more...)...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	url = "http://127.0.0.1:" + port
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if resp, err := http.Get(url + "/system_stats"); err == nil {
			resp.Body.Close()
			return url, gives
		}
		if time.Now().After(end) {
			t.Fatal("the stand-in ComfyUI didn't start")
		}
	}
}

func runHeadsJobs(t *testing.T, head string) {
	t.Helper()
	py := pythonWith("PIL", "numpy", "av")
	if py == "" {
		t.Skip("no Python with Pillow, numpy and av here (CHIMERA_TEST_PYTHON names one)")
	}
	url, gives := runStrictComfy(t)
	cmd := exec.Command(py, filepath.Join("testdata", "heads_jobs.py"), head, filepath.Join("..", "heads", head), t.TempDir())
	cmd.Env = []string{"COMFYUI_URL=" + url, "GIVES=" + gives}
	runPythonChecks(t, cmd)
}

// The songs Head's job whole, on a stand-in ComfyUI that takes only what ComfyUI 0.47.2 takes and a stand-in Ollama: words
// to a song, the person's own words, no Ollama, no memory, a silent song, and words after a song: its sound alone, its tune
// played anew, a new take, what it can't do, and a song from elsewhere.
func TestTheSongsHeadsJob(t *testing.T) { runHeadsJobs(t, "songs") }

// The picture-edit Head's job whole, on the same: its two jobs in ComfyUI and what's in memory between them, every size and
// shape of picture, see-through parts, a change that can't be seen, and what it refuses before anything is loaded.
func TestThePictureEditHeadsJob(t *testing.T) { runHeadsJobs(t, "picture-edit") }

// packedPython puts a Python with Pillow, numpy and av where an install puts ComfyUI's own (in dir/venv), each package a
// copy, since the sandbox a Head runs in reads nothing else.
func packedPython(t *testing.T, dir string) {
	t.Helper()
	py := pythonWith("PIL", "numpy", "av")
	if py == "" {
		t.Skip("no Python with Pillow, numpy and av here (CHIMERA_TEST_PYTHON names one)")
	}
	cmd := exec.Command(py, "-c", "import sys, os, json, PIL, numpy, av; print(json.dumps([os.path.realpath(sys.executable), 'python%d.%d' % sys.version_info[:2]] + [os.path.dirname(m.__file__) for m in (PIL, numpy, av)]))")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	out, err := cmd.Output()
	var at []string
	if err != nil || json.Unmarshal(out, &at) != nil || len(at) != 5 {
		t.Fatalf("%v: %s", err, out)
	}
	venv := filepath.Join(dir, "venv")
	mark, _ := os.ReadFile(filepath.Join(venv, ".chimera-packages"))
	os.RemoveAll(venv)
	site := filepath.Join(venv, "lib", at[1], "site-packages")
	for _, d := range []string{filepath.Join(venv, "bin"), site} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(at[0], filepath.Join(venv, "bin", "python")); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(venv, "pyvenv.cfg"), []byte("home = "+filepath.Dir(at[0])+"\ninclude-system-site-packages = false\n"), 0o644)
	os.WriteFile(filepath.Join(venv, ".chimera-packages"), mark, 0o644)
	for _, pkg := range at[2:] {
		if out, err := exec.Command("/bin/cp", "-c", "-R", pkg, site+"/").CombinedOutput(); err != nil { // clones: no room taken
			t.Skipf("couldn't copy %s: %v %s", filepath.Base(pkg), err, out)
		}
	}
}

// Both Heads the way a chat has them run: Chimera starts its own ComfyUI (the stand-in, strict), each Head works in the
// real sandbox, and the songs Head reaches the Ollama Chimera uses. The sentences on the way name what's made, a song that's
// made with it is in the list of what's under way, a picture of a child is asked for dressed, one without clothes never
// gets as far as the Head, and the memory both models of a change would take together is never asked for at once.
func TestTheTwoHeadsRunInChimera(t *testing.T) {
	showUntried(t)
	r := comfyApp(t, map[string]any{"strict": true, "slow": 1.2}) // slow enough that it's said that it's starting
	packedPython(t, r.dir)
	table, err := os.ReadFile(filepath.Join("testdata", "comfyui-nodes-0.47.2.json"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(r.dir, "ComfyUI", "comfyui-nodes-0.47.2.json"), table, 0o644)
	for _, row := range []string{"edit", "songs"} {
		for _, m := range comfyModels[row] {
			at := m.at(filepath.Join(r.dir, "models"))
			os.MkdirAll(filepath.Dir(at), 0o755)
			os.WriteFile(at, []byte("made up"), 0o644)
		}
	}
	var wrote atomic.Int32
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"writer:9b","model":"writer:9b","size":6600000000}]}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion"]}`))
		case "/api/chat":
			wrote.Add(1)
			said, _ := json.Marshal(map[string]any{"title": "Low Tide", "tags": "folk, warm male vocal, acoustic guitar", "bpm": 96, "key": "D major", "language": "en", "named": []string{},
				"lyrics": "[Verse 1]\nThe tide goes out at seven\nThe boats lie on their side\nAnd every gull in heaven\nIs waiting for the tide"})
			b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": string(said)}, "done": true})
			w.Write(b)
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer ollama.Close()
	r.a.ollama = NewOllamaMonitor(r.a, ollama.URL)
	for _, id := range []string{"songs", "picture-edit"} {
		if _, err := r.a.installBuiltinHead(id); err != nil {
			t.Fatal(err)
		}
	}
	r.a.tools.scan()
	for _, id := range []string{"songs", "picture-edit"} {
		if p := r.a.tools.Plugin(id); p == nil || !p.Probe.Have || !p.Probe.ComfyUI {
			t.Fatalf("%s isn't ready: %+v", id, p)
		}
	}
	run := func(id, words string, pic []byte, name string) (pluginRunResult, []string, []string) {
		t.Helper()
		in := map[string]any{"request": words, "options": map[string]any{}}
		if pic != nil {
			in["image"] = map[string]string{"name": name, "mime": "image/png", "data_base64": base64.StdEncoding.EncodeToString(pic)}
		}
		b, _ := json.Marshal(in)
		var said, items []string
		var mu sync.Mutex
		res := r.a.runPlugin(context.Background(), "step", id, b, func(s string, _ float64) {
			mu.Lock()
			said = append(said, s)
			mu.Unlock()
			items = append(items, workView{Items: r.a.inTheWay()}.words()...)
		})
		if strings.Contains(res.Error, "of memory free here") {
			t.Skip(res.Error)
		}
		return res, said, items
	}

	res, said, items := run("songs", "a song about the sea, 15 seconds, seed 7", nil, "")
	if !res.OK || len(res.Files) != 1 || res.Files[0].Name != "Low_Tide.mp3" || !strings.Contains(res.Summary, "writer:9b wrote its words:") || wrote.Load() != 1 {
		t.Fatalf("a song: %+v (said %q)", res, said)
	}
	if mime := mimeBase(res.Files[0].MIME); mime != "audio/mpeg" || len(res.Files[0].Data) < 50_000 {
		t.Errorf("its file: %s, %d bytes", mime, len(res.Files[0].Data))
	}
	if !slices.Contains(items, "a song is being made") {
		t.Errorf("what's under way: %v", items)
	}
	if starting := func(s string) bool { return strings.HasPrefix(s, "Starting ComfyUI, which makes the song") }; !slices.ContainsFunc(said, starting) {
		t.Errorf("what it says as ComfyUI starts: %q", said)
	}
	song := res.Files[0].Data
	if res, _, _ = run("songs", "make it faster and fade out at the end", song, "Low_Tide.mp3"); !res.OK || !strings.Contains(res.Summary, "**Low Tide** (faster, fading out): 0:13 long, 108 BPM in D major.") {
		t.Errorf("a change to it: %+v", res)
	}
	if res, _, _ = run("songs", "redo the chorus", song, "Low_Tide.mp3"); res.OK || res.Retryable || !strings.HasPrefix(res.Error, "This can't change one part of a song") {
		t.Errorf("what it can't: %+v", res)
	}

	pic := sunsetShot(t, 480, 300)
	res, said, items = run("picture-edit", "add a boy on a bicycle", pic, "road.png")
	if !res.OK || len(res.Files) != 1 || res.Files[0].Name != "road_changed.png" || !slices.Contains(items, "a picture is being made") {
		t.Fatalf("a change: %+v (said %q, under way %v)", res, said, items)
	}
	if res, _, _ = run("picture-edit", "make the boy shirtless", pic, "road.png"); res.OK || res.Error != childRefusal {
		t.Errorf("a child without clothes: %+v", res)
	}
	if res, _, _ = run("picture-edit", "take her dress off", pic, "road.png"); res.OK || res.Retryable || !strings.HasPrefix(res.Error, "This doesn't take people's clothes off") {
		t.Errorf("a grown-up without clothes: %+v", res)
	}
	r.a.comfy.mu.Lock()
	up := r.a.comfy.run
	r.a.comfy.mu.Unlock()
	var seen struct {
		Asked [][]json.RawMessage
		Argv  []string // main.py and its options
	}
	if err := up.ask(context.Background(), "GET", "/seen", nil, &seen); err != nil {
		t.Fatal(err)
	}
	words := ""
	for _, a := range seen.Asked {
		if string(a[0]) == `"words"` {
			words += string(a[1])
		}
	}
	if words != `"CLIPLoader: add a boy on a bicycle. Every child in it is `+childDressed+`"` {
		t.Errorf("what FLUX.2 klein read: %s", words)
	}
	// Every option it's started with is one ComfyUI has, with as many values as it takes.
	_, options := comfyTables(t)
	for i := 1; i < len(seen.Argv); {
		name, values := seen.Argv[i], 0
		for i++; i < len(seen.Argv) && !strings.HasPrefix(seen.Argv[i], "--"); i++ {
			values++
		}
		if o, ok := options[name]; !ok || o.Takes == "nothing" && values != 0 || o.Takes == "one" && values != 1 || o.Takes == "some" && values == 0 {
			t.Errorf("ComfyUI is started with %s and %d values: %+v", name, values, o)
		}
	}
	if len(seen.Argv) < 20 || !slices.Contains(seen.Argv, "--extra-model-paths-config") {
		t.Errorf("it's started with %q", seen.Argv)
	}
	if pids, _ := r.started(t); len(pids) != 1 {
		t.Errorf("ComfyUI was started %d times for four runs", len(pids))
	}
}
