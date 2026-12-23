package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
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
// played anew, a new take, what it can't do, and a song another tool made.
func TestTheSongsHeadsJob(t *testing.T) { runHeadsJobs(t, "songs") }

// The picture-edit Head's job whole, on the same: its two jobs in ComfyUI and what's in memory between them, every size and
// shape of picture, see-through parts, a change that can't be seen, and what it refuses before anything is loaded.
func TestThePictureEditHeadsJob(t *testing.T) { runHeadsJobs(t, "picture-edit") }
