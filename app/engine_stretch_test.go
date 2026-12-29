package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// A server may stretch its model as it's asked to and hold a chat to the trained length all the same. Its own word counts:
// the reply goes on in the window it gives, and no chat has the engine started again for more.
func TestAServerThatGivesAChatLess(t *testing.T) {
	folder, _ := toolFolder(t)
	for name, c := range map[string]struct {
		starts       int    // how often its server starts, and is asked what a chat gets
		window, most int    // what the engine starts with, and its max_context
		say          string // to it
		grows        bool   // the window it begins with is said to grow
		note         string // what the reply says of its window
	}{
		"more than before": {2, 16384, 49152, "use bigthen src/big.js", true, "started Fake Fast again with a 32K-token window when the chat took about"},
		"no more than it":  {1, 32768, 49152, "use bigthen src/big.js " + strings.Repeat("All work and no play makes a long chat. ", 1300), false, ""},
		"started past it":  {1, 49152, 0, "use bigthen src/big.js", false, ""},
		// Seven times the file is more than it gives: what's sent is made smaller there, as at the top of any ladder.
		"outgrown as well": {2, 16384, 49152, "use bigmany src/big.js", true, "To make room in Fake Fast's window, Chimera took"},
	} {
		var model string
		a, logs := ladderApp(t, func(fast, long *EngineSpec) {
			model = fast.ModelPaths[0]
			testGGUF(t, model, "qwen4exp", "Tiny-Test", "125B", 32768, 0, 0, []testTensor{{"token_embd.weight", 64}, {"output.weight", 64}})
			fast.Context, fast.MaxContext, fast.Family, fast.Lend = c.window, c.most, "one", true
		})
		if err := os.WriteFile(logs["fast"]+".caps", nil, 0o644); err != nil {
			t.Fatal(err)
		}
		starts := func() int { // every one is asked what it gives
			b, _ := os.ReadFile(logs["fast"] + ".props")
			return strings.Count(string(b), "\n")
		}
		gen, err := a.gens.Start(chatReq{Message: c.say, Model: "engine:fast", Thinking: "off", Folder: folder})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		sess, _ := a.sessions.Get(gen.sessionID)
		r := sess.Messages[1]
		if r.Status != "" || r.Cut || c.note == "" && strings.Contains(r.Note, "again with a") || !strings.Contains(r.Note, c.note) || starts() != c.starts {
			t.Fatalf("%s: %q (cut: %v) after %d starts, note %q, error %q", name, r.Status, r.Cut, starts(), r.Note, r.Error)
		}
		first := fmt.Sprint(requestsIn(t, logs["fast"])[0]["messages"])
		if got := strings.Contains(first, "window, which grows as the chat needs, up to 49,152 tokens"); got != c.grows || !got && !strings.Contains(first, "of your 32,768-token window.") {
			t.Errorf("%s: its model is told of a window that grows: %v", name, got)
		}
		for _, v := range a.engines.Views() {
			if v.ID == "fast" && (v.RunningContext != 32768 || !v.Grows && v.Context != 32768 || v.Grows && (v.LadderMax != 32768 || v.Ladder[len(v.Ladder)-1].Window != 32768) || v.OwnContext != 0) {
				t.Errorf("%s: it runs with %d of %d, and grows to %d (%+v)", name, v.RunningContext, v.Context, v.LadderMax, v.Ladder)
			}
		}
		for _, mi := range a.engines.Lent() { // and the network hears no more
			if mi.Name == "fast" && mi.CtxMax != 32768 {
				t.Errorf("%s: it's lent with %d tokens", name, mi.CtxMax)
			}
		}
		if got := a.engines.TextBudget("fast"); got != min(c.window, 32768)*3/4 {
			t.Errorf("%s: files' text may take %d characters", name, got)
		}
		n := len(requestsIn(t, logs["fast"]))
		for range 2 {
			gen, _ = a.gens.Start(chatReq{Message: "hello", Model: "engine:fast", Thinking: "off"})
			waitSaved(t, a, gen)
		}
		reqs := requestsIn(t, logs["fast"])
		if len(reqs) != n+2 || reqs[len(reqs)-1]["_context"] != "49152" || starts() != c.starts {
			t.Errorf("%s: two short chats after it: %d requests, the last with %v, %d starts", name, len(reqs)-n, reqs[len(reqs)-1]["_context"], starts())
		}
		// Another program, or another file, may give more: it's asked again.
		spec := EngineSpec{ID: "fast", Command: []string{"/bin/sh"}}
		if a.engines.keeps["fast"].most != 32768 {
			t.Errorf("%s: %+v is remembered", name, a.engines.keeps)
		}
		a.engines.forgetKept(spec, model)
		if len(a.engines.keeps) != 0 {
			t.Errorf("%s: another program's is still %+v", name, a.engines.keeps)
		}
	}
}
