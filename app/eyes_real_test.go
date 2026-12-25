package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// With the real Ollama, on a store that isn't the person's:
//
//	CHIMERA_TEST_EYES=http://127.0.0.1:11555 OLLAMA_MODELS=<its store> CHIMERA_TEST_EYES_MODEL=<one without a vision file>
//	CHIMERA_TEST_EYES_FILE=<the vision file, so it isn't downloaded> go test -run TestAVisionFileForRealInOllama
func TestAVisionFileForRealInOllama(t *testing.T) {
	url, model, file := os.Getenv("CHIMERA_TEST_EYES"), os.Getenv("CHIMERA_TEST_EYES_MODEL"), os.Getenv("CHIMERA_TEST_EYES_FILE")
	if url == "" || model == "" {
		t.Skip("CHIMERA_TEST_EYES isn't set")
	}
	a := NewApp(t.TempDir(), 0, 0, url)
	a.cfg.AutoStartOllama = false
	t.Cleanup(func() { a.QuitFor("test") })
	oc, ctx := a.ollama.Client(), context.Background()
	was, err := ollamaMadeOf(ctx, oc, model)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("before: %d files, %d vision files, template %d, system %q, parameters %v, renderer %s", len(was.Files), len(was.Eyes), len(was.Template), was.System, was.Params, was.Renderer)
	a.ollama.check()
	row := func() EyesRow { return a.eyes.View(false).Rows[eyesOllama+model] }
	if r := row(); r.State != "missing" || r.Bytes != 902822048 {
		t.Fatalf("its row: %+v", r)
	}
	if file != "" {
		_ = os.MkdirAll(a.eyes.dir(), 0o755)
		if err := copyFile(file, filepath.Join(a.eyes.dir(), "mmproj-Qwen4-35B-A3B-BF16.gguf")); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	if _, err := a.eyes.Add(eyesOllama+model, ""); err != nil {
		t.Fatal(err)
	}
	for !a.eyes.atRest() && time.Since(start) < 10*time.Minute {
		time.Sleep(200 * time.Millisecond)
	}
	a.ollama.Refresh()
	a.ollama.check()
	now, err := ollamaMadeOf(ctx, oc, model)
	if err != nil || !was.sameBut(now) || len(now.Eyes) != 1 {
		t.Fatalf("after: %+v, %v; its row: %+v", now, err, row())
	}
	sh, _ := oc.Show(ctx, model)
	t.Logf("added in %.1f s: %v; its row: %+v", time.Since(start).Seconds(), sh.Capabilities, row())
	if row().State != "added" {
		t.Fatal("its row doesn't say so")
	}
	if left, _ := os.ReadDir(a.eyes.dir()); len(left) > 0 {
		t.Errorf("left beside Ollama's own copy: %v", left)
	}
	if os.Getenv("CHIMERA_TEST_EYES_KEEP") != "" {
		return
	}
	if err := a.eyes.Take(ctx, eyesOllama+model); err != nil {
		t.Fatal(err)
	}
	a.ollama.Refresh()
	a.ollama.check()
	if back, err := ollamaMadeOf(ctx, oc, model); err != nil || !was.sameBut(back) || len(back.Eyes) != 0 || row().State != "missing" {
		t.Fatalf("taken out: %+v, %v, %+v", back, err, row())
	}
	tags, _ := oc.Tags(ctx)
	for _, x := range tags {
		if strings.Contains(x.Name, eyesTry) {
			t.Errorf("%s is left", x.Name)
		}
	}
}
