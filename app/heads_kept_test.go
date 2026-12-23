//go:build !windows

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What a program prints is kept up to a limit, however it comes in: one that never ends had filled the computer's memory.
func TestWhatAProgramPrintsIsKeptUpToItsLimit(t *testing.T) {
	b := limitedBuffer{max: 1 << 20}
	cmd := exec.Command("/bin/sh", "-c", "echo first; head -c 60000000 /dev/zero")
	cmd.Stdout = &b
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if b.Len() > b.max || !b.over || !strings.HasPrefix(b.String(), "first\n") {
		t.Errorf("%d bytes kept with a limit of %d (over it: %v)", b.Len(), b.max, b.over)
	}
}

// A step that was lost with the network's host is asked for once more, on the only computer that can do it too. A second
// time, or for a reason of its own, it isn't.
func TestAStepLostWithTheHostIsAskedForAgain(t *testing.T) {
	pic, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	lost := errors.New(stepLost)
	for _, c := range []struct {
		says  []error
		calls int
		done  bool
	}{{[]error{lost, nil}, 2, true}, {[]error{lost, lost, nil}, 2, false}, {[]error{errors.New("no room"), nil}, 1, false}} {
		calls := 0
		run := &assetRun{makers: []assetMaker{{Device: "fx4", Name: "FX4", Image: "draws"}},
			run: func(context.Context, assetMaker, string, []byte, func(string, float64)) ([]StepFile, string, error) {
				if calls++; c.says[calls-1] != nil {
					return nil, "", c.says[calls-1]
				}
				return []StepFile{{Name: "p.png", MIME: "image/png", Data: pic}}, "", nil
			}, progress: func(string, float64) {}}
		j := run.Make(context.Background(), []assetAsk{{Name: "ground", Kind: kindGround, Look: "grass", Size: 20}})[0]
		if calls != c.calls || (j.err == nil) != c.done {
			t.Errorf("%v: asked %d times, %v", c.says, calls, j.err)
		}
	}
}

// PyTorch's limit on a Mac's memory reaches the Python that builds a shape: the port takes it away where none is set.
func TestTheMemoryLimitReachesHunyuan3D(t *testing.T) {
	r := newInstallRig(t)
	isolateBlender(t)
	if v := r.installed(t, "hunyuan3d"); v.State != "ready" {
		t.Fatalf("%+v", v)
	}
	said := filepath.Join(t.TempDir(), "limit.txt")
	backend := fmt.Sprintf(`import os
os.environ.setdefault("PYTORCH_MPS_HIGH_WATERMARK_RATIO", "0.0")
open(%q, "w").write(" ".join("%%s=%%s" %% kv for kv in sorted(os.environ.items()) if kv[0].startswith("PYTORCH")))
`, said)
	if err := os.WriteFile(filepath.Join(r.app.assetToolPaths().port, "backend.py"), []byte(backend), 0o644); err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]any{"request": "make a mesh", "options": map[string]any{"texture": false},
		"image": map[string]string{"name": "chair.png", "data_base64": base64.StdEncoding.EncodeToString(circlePNG(t, 64, 64))}})
	res := r.app.runPlugin(context.Background(), "s", "hunyuan3d-mac", in, nil) // it ends at the next import: there's no Hunyuan3D here
	b, err := os.ReadFile(said)
	if err != nil {
		t.Fatalf("the job never came that far: %v (%+v)", err, res)
	}
	for _, l := range torchLimits {
		if !strings.Contains(string(b), l) {
			t.Errorf("no %s in %q", l, b)
		}
	}
}

// With both one-click 3D tools there, a plain request goes to the one that paints a model, and Hunyuan3D's, which can't,
// makes a plain shape when nobody said anything of colours.
func TestAPlainRequestWithBothOneClick3DTools(t *testing.T) {
	r := newComfyInstall(t)
	isolateBlender(t)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/uploads", r.app.handleUpload)
	asked := func(words string) SessionMessage {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/uploads?name=chair.png", bytes.NewReader(circlePNG(t, 320, 240))))
		var up struct{ ID string }
		if err := json.Unmarshal(w.Body.Bytes(), &up); err != nil {
			t.Fatal(err)
		}
		gen, err := r.app.gens.Start(chatReq{Message: words, Offline: true, Attachments: []chatAttachment{{Upload: up.ID, Path: "chair.png"}}})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, r.app, gen)
		s, _ := r.app.sessions.Get(gen.sessionID)
		return s.Messages[1]
	}
	for _, id := range []string{"trellis", "hunyuan3d"} {
		if v := r.installed(t, id); v.State != "ready" {
			t.Fatalf("%s: %+v", id, v)
		}
	}
	if m := asked("turn this into a 3d model"); m.Plugin != "trellis-3d" || m.Status == "error" {
		t.Errorf("a plain request went to %q: %s %s", m.Plugin, m.Status, m.Error)
	}
	// By itself it doesn't ask for what it can't do.
	in, _ := json.Marshal(map[string]any{"request": "make a mesh", "options": map[string]any{},
		"image": map[string]string{"name": "chair.png", "data_base64": base64.StdEncoding.EncodeToString(circlePNG(t, 64, 64))}})
	if res := r.app.runPlugin(context.Background(), "s", "hunyuan3d-mac", in, nil); strings.Contains(res.Error, "Texturing") {
		t.Errorf("no word of texturing, and it says %q", res.Error)
	}
}

// A Head that asks Ollama is told where only when that's not where everybody looks: some read it as host:port, as
// Ollama's own programs do.
func TestAHeadIsToldOfAnOllamaElsewhere(t *testing.T) {
	m := PluginManifest{Env: []string{"OLLAMA_HOST"}}
	for base, want := range map[string][]string{"http://127.0.0.1:11434": nil, "http://127.0.0.1:11999": {"OLLAMA_HOST=http://127.0.0.1:11999"}} {
		if got := NewApp(t.TempDir(), 0, 0, base).ollamaFor(m); !slices.Equal(got, want) {
			t.Errorf("Ollama at %s: %q", base, got)
		}
	}
	if got := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:11999").ollamaFor(PluginManifest{}); got != nil {
		t.Errorf("one that doesn't ask: %q", got)
	}
}
