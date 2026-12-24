package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A server is told to stretch its model's sense of place by as much as its window is longer than the model's own, and
// nothing in a window of its own.
func TestAWindowPastTheModelsOwnIsStretched(t *testing.T) {
	yarn := func(by string) []string {
		return []string{"LLAMA_ARG_ROPE_SCALING_TYPE=yarn", "LLAMA_ARG_ROPE_SCALE=" + by, "LLAMA_ARG_YARN_ORIG_CTX=262144"}
	}
	for window, want := range map[int][]string{524288: yarn("2"), 393216: yarn("1.5"), 1048576: yarn("4"), 262144: nil, 8192: nil} {
		if got := stretchEnv(window, 262144); !slices.Equal(got, want) {
			t.Errorf("%d: %q, want %q", window, got, want)
		}
	}
	if got := stretchEnv(524288, 0); got != nil {
		t.Errorf("a model that doesn't say: %q", got)
	}
}

// A chat begins in a window of the model's own, and only the one it moves to when it outgrows that is stretched.
func TestOnlyAChatThatOutgrowsItsModelIsStretched(t *testing.T) {
	folder, _ := toolFolder(t)
	var model string
	a, logs := ladderApp(t, func(fast, long *EngineSpec) {
		model = fast.ModelPaths[0]
		testGGUF(t, model, "qwen4exp", "Tiny-Test", "125B", 32768, 0, 0, []testTensor{{"token_embd.weight", 64}, {"output.weight", 64}})
		fast.MaxContext = 49152
	})
	gen, err := a.gens.Start(chatReq{Message: "use bigthen src/big.js", Model: "engine:fast", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	reqs := requestsIn(t, logs["fast"])
	if len(reqs) != 3 || reqs[0]["_context"] != "16384" || reqs[1]["_context"] != "49152" {
		t.Fatalf("its windows: %d requests", len(reqs))
	}
	if reqs[0]["_stretch"] != nil || reqs[1]["_stretch"] != "yarn 1.5 32768" || reqs[2]["_stretch"] != "yarn 1.5 32768" {
		t.Errorf("stretched: %v, then %v, then %v", reqs[0]["_stretch"], reqs[1]["_stretch"], reqs[2]["_stretch"])
	}
	for _, v := range a.engines.Views() { // which the page says beside the slider
		if want := map[string]int{"fast": 32768, "long": 32768}[v.ID]; v.OwnContext != want {
			t.Errorf("%s: its model's own length is given as %d, want %d (it grows to %d)", v.ID, v.OwnContext, want, v.LadderMax)
		}
	}
	if got := a.engines.trainedOn(context.Background(), model); got != 32768 {
		t.Errorf("once it's known: %d", got)
	}
	// A file that was never read, one that says nothing, and one that's gone.
	m := managerWith(t, EngineSpec{ID: "x"})
	none := filepath.Join(t.TempDir(), "none.gguf")
	if err := os.WriteFile(none, []byte("nothing"), 0o644); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{model: 32768, none: 0, none + "x": 0} {
		if got := m.trainedOn(context.Background(), path); got != want {
			t.Errorf("%s: %d, want %d", filepath.Base(path), got, want)
		}
	}
}
