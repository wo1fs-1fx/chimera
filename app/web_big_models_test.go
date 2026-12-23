package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// What the page draws of the big models, checked with Node on what it really gets (testdata/web_big_models_test.js).
func TestThePageShowsTheBigModels(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	view := func(sys SysInfo, why, engines string) BigModelsView {
		dir := t.TempDir()
		if engines != "" {
			if err := os.WriteFile(filepath.Join(dir, "engines.json"), []byte(engines), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		ssd := newFakeSSD(t, t.TempDir())
		ssd.why = why
		a := bigApp(t, dir, ssd)
		a.sys = sys
		return a.bigs.View()
	}
	mac := func(chip string, ram float64) SysInfo {
		return SysInfo{OS: "macOS", OSVersion: "26.2", Chip: chip, Arch: "arm64", RAMGB: ram}
	}
	b, err := json.Marshal(map[string]BigModelsView{
		"mac8":  view(mac("Apple M2", 8), "", ""),
		"mac24": view(mac("Apple M4 Pro", 24), "", ""),
		"mac96": view(mac("Apple M3 Ultra", 96), "", ""),
		"cant":  view(mac("Apple M1", 16), "Needs macOS 15 or newer", ""),
		"theirs": view(mac("Apple M4 Pro", 24), "",
			`[{"id":"flash","name":"My <b>quick</b> one","command":["/nowhere/run"],"port":8081,"model_paths":["/nowhere/Qwen3.8-Flash-Next-IQ4_XS/a.gguf"]}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "views.json")
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "testdata/web_big_models_test.js", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Logf("%s", out)
}
