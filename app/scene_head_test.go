package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

// The 3D scene Head's job (heads/room-3d/pipeline.py) with stand-ins for all it works with: ComfyUI
// (testdata/fake_comfyui_main.py), a model of Ollama's that sees, and Blender.
type sceneRig struct {
	py, blender, ollama string
	looked              atomic.Int32 // how often the model was asked what's in a photo
}

// newSceneRig's model finds a desk and a mug in any photo. The mug is too small to be cut from it, so it's drawn from its words.
func newSceneRig(t *testing.T) *sceneRig {
	t.Helper()
	r := &sceneRig{py: pythonWith("PIL")}
	if r.py == "" || runtime.GOOS == "windows" {
		t.Skip("no Python with Pillow here (CHIMERA_TEST_PYTHON names one)")
	}
	plan := `{"setting": {"indoors": true, "ground": "wood", "walls": "white", "sky": "", "background": "", "light": "a window", "time_of_day": "day", "size_m": [4, 4, 2.5]}, "objects": [
		{"name": "desk", "kind": "furniture", "look": "a plain desk", "box": [200, 400, 800, 900], "size_m": [1.6, 0.8, 0.75], "on": "floor", "whole": true},
		{"name": "mug", "kind": "object", "look": "a mug with a blue handle", "box": [500, 380, 530, 420], "size_m": [0.08, 0.08, 0.1], "on": "desk", "whole": true}]}`
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/tags":
			io.WriteString(w, `{"models": [{"name": "sees:9b"}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities": ["completion", "vision"]}`)
		case "/api/chat":
			r.looked.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": plan}})
		}
	}))
	t.Cleanup(ollama.Close)
	r.ollama = ollama.URL
	r.blender = filepath.Join(t.TempDir(), "blender")
	os.WriteFile(r.blender, []byte(`#!/bin/sh
# What assemble_scene.py leaves in the job's folder, and words that aren't in every code page.
while [ "$1" != "--" ]; do shift; done
cp "$2/photo.png" "$2/render_photo_view.png"
cp "$2/photo.png" "$2/render_orbit.png"
printf glTF > "$2/scene.glb"
echo '{"mode": "room"}' > "$2/assemble.json"
echo 'room3d: placed “Bücher” on 机'
`), 0o755)
	return r
}

// job is the Head's job on a photo, for this ComfyUI and with this cache. The code page is a narrow one, as a Windows PC's.
func (r *sceneRig) job(t *testing.T, comfy, cache string) (cmd *exec.Cmd, out, said *bytes.Buffer) {
	t.Helper()
	cmd = exec.Command(r.py, filepath.Join("builtin-heads", "room-3d", "pipeline.py"), t.TempDir())
	cmd.Env = append(os.Environ(), "COMFYUI_URL="+comfy, "OLLAMA_HOST="+r.ollama, "ROOM3D_BLENDER_FOUND="+r.blender, "CHIMERA_CACHE="+cache,
		"LC_ALL=C", "PYTHONUTF8=0", "PYTHONCOERCECLOCALE=0", "PYTHONDONTWRITEBYTECODE=1")
	cmd.Stdin = strings.NewReader(`{"request": "turn this room into a 3d scene", "image": {"name": "room.png", "data_base64": "` + base64.StdEncoding.EncodeToString(propPicture(t)) + `"}}`)
	out, said = &bytes.Buffer{}, &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = out, said
	return cmd, out, said
}

// both runs the job to its end, checks that the scene has both things in it, and says how many jobs ComfyUI had to do.
func (r *sceneRig) both(t *testing.T, cache string) (jobs int) {
	t.Helper()
	comfy, _ := runStandInComfy(t)
	cmd, out, said := r.job(t, comfy, cache)
	_ = cmd.Run()
	var res struct {
		OK             bool
		Summary, Error string
	}
	if err := json.Unmarshal(lastJSONLine(out.Bytes()), &res); err != nil || !res.OK || !strings.Contains(res.Summary, "of 2 objects: desk, mug.") || strings.Contains(res.Summary, "Couldn't make") {
		t.Errorf("the scene isn't whole: %s\n%s", out, said)
	}
	for _, a := range seenAt(t, comfy) {
		if string(a[0]) == `"/prompt"` {
			jobs++
		}
	}
	return jobs
}

// allWhole checks that no file a job kept is empty or cut off.
func allWhole(t *testing.T, cache string) {
	t.Helper()
	n := 0
	filepath.WalkDir(cache, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(p, ".part") {
			return err
		}
		b, _ := os.ReadFile(p)
		n++
		whole := len(b) > 0
		switch filepath.Ext(p) {
		case ".png":
			_, err := png.Decode(bytes.NewReader(b))
			whole = err == nil
		case ".json":
			whole = json.Valid(b)
		}
		if !whole {
			t.Errorf("%s isn't whole: %d bytes", p, len(b))
		}
		return nil
	})
	if n == 0 {
		t.Error("nothing was kept")
	}
}

// A job for a scene can end at any moment: the person stops it, or ComfyUI is gone. Asked again it goes on from what the
// first one made, and nothing the first was in the middle of is in its way.
func TestAStoppedSceneGoesOnFromWhatItMade(t *testing.T) {
	r := newSceneRig(t)
	for _, c := range []struct {
		how string
		end func(cmd *exec.Cmd, comfy string)
	}{
		{"stopped", func(cmd *exec.Cmd, _ string) { cmd.Process.Signal(syscall.SIGTERM) }},
		{"its ComfyUI gone", func(_ *exec.Cmd, comfy string) {
			var s struct{ PID int }
			if resp, err := http.Get(comfy + "/seen"); err != nil || json.NewDecoder(resp.Body).Decode(&s) != nil || s.PID < 2 {
				t.Fatalf("the stand-in doesn't say which program it is: %v", err)
			}
			if p, err := os.FindProcess(s.PID); err != nil || p.Kill() != nil {
				t.Fatalf("the stand-in couldn't be ended: %v", err)
			}
		}},
	} {
		t.Run(c.how, func(t *testing.T) {
			cache := t.TempDir()
			r.looked.Store(0)
			comfy, _ := runToldComfy(t, map[string]any{"takes": map[string]any{"words": "a mug with a blue handle", "seconds": 60}})
			cmd, out, _ := r.job(t, comfy, cache)
			cmd.Stderr = nil
			said, err := cmd.StderrPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			line := bufio.NewScanner(said)
			for line.Scan() && !strings.Contains(line.Text(), "Making the mug") { // that's said while its drawing is at work
			}
			c.end(cmd, comfy)
			io.Copy(io.Discard, said)
			cmd.Wait()
			if c.how != "stopped" && !strings.Contains(out.String(), "ComfyUI stopped in the middle of the job. Ask again: what's made so far is kept") {
				t.Errorf("it said %q", out)
			}
			allWhole(t, cache)
			if jobs := r.both(t, cache); jobs != 2 { // the mug's drawing, and the mug
				t.Errorf("ComfyUI had to do %d jobs, not 2", jobs)
			}
			if n := r.looked.Load(); n != 1 {
				t.Errorf("the photo was looked at %d times, not once", n)
			}
			allWhole(t, cache)
		})
	}
}

// What a job of a Chimera before this one left empty or cut off, whichever file it was writing, doesn't spoil the scene:
// it's made again.
func TestASceneIsntSpoiltByWhatAnOlderJobLeft(t *testing.T) {
	r := newSceneRig(t)
	cache := t.TempDir()
	if jobs := r.both(t, cache); jobs != 5 { // the depth, the desk alone, the mug's drawing, and the two
		t.Errorf("ComfyUI had to do %d jobs, not 5", jobs)
	}
	allWhole(t, cache)
	var files []string
	for _, f := range []string{"runs/*/photo.png", "runs/*/look.json", "runs/*/camera.json", "runs/*/crops/*.png", "runs/*/clean/*.png", "clean/*.png"} {
		found, _ := filepath.Glob(filepath.Join(cache, filepath.FromSlash(f)))
		if len(found) == 0 {
			t.Errorf("no %s", f)
		}
		files = append(files, found...)
	}
	for _, cut := range []int{0, 2} {
		for _, f := range files {
			b, _ := os.ReadFile(f)
			if cut > 0 {
				b = b[:len(b)/cut]
			} else {
				b = nil
			}
			os.WriteFile(f, b, 0o644)
		}
		if jobs := r.both(t, cache); jobs != 3 { // the two things' models weren't touched
			t.Errorf("ComfyUI had to do %d jobs, not 3", jobs)
		}
		allWhole(t, cache)
	}
	if n := r.looked.Load(); n != 3 {
		t.Errorf("the photo was looked at %d times, not 3", n)
	}
}

// A file the Head keeps is there whole or not at all, also when the disk is full in the middle of it: what was there stays.
func TestASceneKeepsNoHalfFile(t *testing.T) {
	r := newSceneRig(t)
	p := filepath.Join(t.TempDir(), "mesh.glb")
	cmd := exec.Command(r.py, "-c", `
import resource, sys
sys.path.insert(0, sys.argv[1])
import pipeline
pipeline.put(sys.argv[2], b"whole")
resource.setrlimit(resource.RLIMIT_FSIZE, (1000, 1000))
try:
    pipeline.put(sys.argv[2], b"x" * 5000)
except OSError:
    sys.exit(0)
sys.exit("there was room for it")
`, filepath.Join("builtin-heads", "room-3d"), p)
	cmd.Env = append(os.Environ(), "ROOM3D_BLENDER_FOUND="+r.blender, "PYTHONDONTWRITEBYTECODE=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if b, _ := os.ReadFile(p); string(b) != "whole" {
		t.Errorf("%d bytes are there instead", len(b))
	}
}
