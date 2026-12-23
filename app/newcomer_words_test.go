//go:build !windows

package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The page's words for somebody who has just got Chimera (testdata/web_newcomer_test.js, with Node).
func TestThePageSpeaksToSomebodyNew(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_newcomer_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// What isn't here and can be installed with a button is said with where the button is, not with a page on the
// internet or a command to type.
func TestWhatIsntHereIsNamedWithItsButton(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	for _, ti := range a.tools.List() {
		switch ti.ID {
		case "blender", "mesh_gen":
			if ti.Have || !strings.Contains(ti.Note, "in Models → Browse") || ti.GetURL != "" {
				t.Errorf("%s: %+v", ti.ID, ti)
			}
		case "video_gen", "audio_gen": // no button for these: ComfyUI, as before
			if !strings.HasPrefix(ti.Note, "Needs ComfyUI with ") || ti.GetURL != "https://www.comfy.org/download" {
				t.Errorf("%s: %+v", ti.ID, ti)
			}
		}
	}
	if _, why := a.turntableBlender(); why != "Blender isn't installed on this computer (Models → Browse has it)" {
		t.Errorf("no turntables: %q", why)
	}
	// The rows are there under the names the sentences use, on a Mac and on a PC.
	for where, specs := range map[string][]assetToolSpec{"a Mac": assetToolSpecs, "a PC": assetToolSpecsPC} {
		var names []string
		for _, s := range specs {
			names = append(names, s.Name)
		}
		for _, n := range []string{"Z-Image Turbo", "Hunyuan3D", "Blender"} {
			if !strings.Contains(strings.Join(names, "\n"), n) {
				t.Errorf("on %s there's no row called %s: %q", where, n, names)
			}
		}
	}
}

// Chimera's own Heads for Macs say the same when what they run isn't there.
func TestTheMacHeadsNameTheirInstall(t *testing.T) {
	python := realPython(t)
	for _, id := range []string{"zimage-mac", "hunyuan3d-mac"} {
		home := t.TempDir()
		probe := func() (missing []string) {
			t.Helper()
			cmd := exec.Command(python, filepath.Join("builtin-heads", id, "run.py"), "--probe")
			cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "PYTHONDONTWRITEBYTECODE=1"}
			out, err := cmd.Output()
			var p struct {
				Have    bool     `json:"have"`
				Missing []string `json:"missing"`
			}
			if err != nil || json.Unmarshal(out, &p) != nil || p.Have {
				t.Fatalf("%s: %v %s", id, err, out)
			}
			return p.Missing
		}
		for _, step := range []string{"", "chimera-tools/hunyuan3d-2.1-mac/paint.py", "chimera-tools/hunyuan3d-2.1-mac/venv/bin/python"} { // nothing, then part of it
			if step != "" {
				p := filepath.Join(home, filepath.FromSlash(step))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, nil, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for _, m := range probe() {
				if !strings.HasSuffix(m, ": Models → Browse → Picture and 3D tools → Install, in Chimera") || strings.Contains(m, "install.sh") || strings.Contains(m, "uv tool") {
					t.Errorf("%s, with %q there: %s", id, step, m)
				}
			}
		}
	}
}

// No sentence in the program names the computers, scripts or sessions Chimera was made with: they mean nothing to
// anybody else.
func TestNoWordsNameWhatChimeraWasMadeWith(t *testing.T) {
	re := regexp.MustCompile(`\bFX\d\b|Studio over|Studio's Wi-Fi|studio-install\.sh|Claude Code session`)
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 100 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	fs, n := token.NewFileSet(), 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(x ast.Node) bool {
			l, ok := x.(*ast.BasicLit)
			if !ok || l.Kind != token.STRING {
				return true
			}
			n++
			s, _ := strconv.Unquote(l.Value)
			for _, line := range strings.Split(s, "\n") {
				// The engines' tools as they first went out, which have to stay byte for byte, have one in an example.
				if m := re.FindString(line); m != "" && !strings.Contains(line, `Which computer, by its name, like \"FX2\".`) {
					t.Errorf("%s says %s: %.200s", fs.Position(l.Pos()), m, line)
				}
			}
			return true
		})
	}
	if n < 10000 {
		t.Errorf("only %d strings read", n)
	}
}
