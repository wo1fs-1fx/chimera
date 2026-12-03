package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// FX4's Flash-Next, lent by name only.
func byNameFlash() ModelInfo {
	m := flashM
	m.ByNameOnly = true
	return m
}

// An engine lent by name only ("by_name_only" in engines.json) runs for the pool
// only when a step names it. The hub's own picks (Best available, Largest,
// Fastest) go to other models, and with nothing else lent a step that names no
// model is refused, as when nothing is lent at all.
func TestAnEngineLentByNameOnlyIsPickedOnlyByName(t *testing.T) {
	route := func(body string, edit func(fx4, fx2 *hubDevice)) (*hubStep, string) {
		t.Helper()
		h := helperTestHub(t)
		fx4 := lender("fx4", "FX4", "Ana", byNameFlash(), qwen359M)
		fx2 := lender("fx2", "FX2", "Ana", gptossM)
		if edit != nil {
			edit(fx4, fx2)
		}
		asker := &hubDevice{ID: "a", Name: "Asker", Owner: "Ana", online: true, lastSeen: time.Now()}
		h.st.Devices["fx4"], h.st.Devices["fx2"], h.st.Devices["a"] = fx4, fx2, asker
		for _, id := range []string{"fx4", "fx2"} {
			h.waiters[id] = &waiter{deviceID: id, ch: make(chan *hubStep, 1)}
		}
		st, rr := submitStep(t, h, asker, body)
		if rr.Code != 200 {
			return nil, rr.Body.String()
		}
		return st, ""
	}
	const hi = `{"role":"user","content":"hi"}`
	onlyFlash := func(fx4, fx2 *hubDevice) { fx4.models, fx2.models = []ModelInfo{byNameFlash()}, nil }
	for _, c := range []struct {
		what, body    string
		edit          func(fx4, fx2 *hubDevice)
		device, model string
		refused       string
		notWant       string
	}{
		{what: "best available", body: `{"messages":[` + hi + `]}`, device: "fx2", model: gptossM.Name},
		{what: "asked for by name", body: `{"model":"qwen3.8-flash-next","messages":[` + hi + `]}`, device: "fx4", model: flashM.Name},
		{what: "the largest", body: `{"prefer":"largest","messages":[` + hi + `]}`, device: "fx2", model: gptossM.Name},
		{what: "the fastest", body: `{"prefer":"fastest","messages":[` + hi + `]}`, notWant: flashM.Name},
		{what: "on FX4, no model named", body: `{"target":"fx4","messages":[` + hi + `]}`, device: "fx4", model: qwen359M.Name},
		{what: "on FX4, by name", body: `{"target":"fx4","model":"qwen3.8-flash-next","messages":[` + hi + `]}`, device: "fx4", model: flashM.Name},
		{what: "nothing else lent", body: `{"messages":[` + hi + `]}`, edit: onlyFlash, refused: "No device is lending a model"},
		{what: "nothing else lent, by name", body: `{"model":"qwen3.8-flash-next","messages":[` + hi + `]}`, edit: onlyFlash, device: "fx4", model: flashM.Name},
	} {
		st, refused := route(c.body, c.edit)
		switch {
		case c.refused != "":
			if !strings.Contains(refused, c.refused) {
				t.Errorf("%s: want it refused with %q, got %q (%+v)", c.what, c.refused, refused, st)
			}
		case st == nil:
			t.Errorf("%s: refused: %s", c.what, refused)
		case c.notWant != "":
			if st.RunModel == c.notWant {
				t.Errorf("%s: went to %s %s", c.what, st.Assigned, st.RunModel)
			}
		case st.Assigned != c.device || st.RunModel != c.model:
			t.Errorf("%s: went to %s %s, want %s %s", c.what, st.Assigned, st.RunModel, c.device, c.model)
		}
	}

	// Without the setting, the same engine is Best available again (0005).
	h := helperTestHub(t)
	fx4 := lender("fx4", "FX4", "Ana", flashM, qwen359M)
	h.st.Devices["fx4"] = fx4
	if m, _, ok := h.fits(fx4, &hubStep{Exclude: map[string]bool{}}); !ok || m != flashM.Name {
		t.Fatalf("an engine lent the usual way: %q %v", m, ok)
	}
}

// The network's biggest model, which library work waits a while for, and the
// better computer a long task's step waits a moment for, are never an engine
// lent by name only: neither would ever get the step.
func TestNothingWaitsForAnEngineLentByNameOnly(t *testing.T) {
	h := helperTestHub(t)
	fx2 := lender("fx2", "FX2", "Ana", gptossM)
	fx4 := lender("fx4", "FX4", "Ana", byNameFlash(), qwen359M)
	h.st.Devices["fx2"], h.st.Devices["fx4"] = fx2, fx4
	if top := h.largestLocked(&hubStep{Exclude: map[string]bool{}}); top != gptossM.ParamsB {
		t.Fatalf("the biggest model the network has for a step: %v B, want gpt-oss's %v", top, gptossM.ParamsB)
	}

	// FX4 is free but not asking for work this moment, and has been doing a task's
	// steps far faster than FX2 could, but only with the engine. FX2 takes the step.
	fx4.models = []ModelInfo{byNameFlash()}
	h.st.WorkerSecs = map[string]float64{workerKey("fx4", flashM.Name): 5, workerKey("fx2", gptossM.Name): 300}
	h.waiters["fx2"] = &waiter{deviceID: "fx2", ch: make(chan *hubStep, 1)}
	st := &hubStep{Prefer: "worker", Created: time.Now(), Exclude: map[string]bool{}}
	if m, _, ok := h.fits(fx2, st); !ok || m != gptossM.Name {
		t.Fatalf("a long task's step on FX2: %q %v, want it to run there rather than wait for FX4's engine", m, ok)
	}
	if m, _, ok := h.fits(fx4, st); ok {
		t.Fatalf("a long task's step went to FX4's engine lent by name only: %q", m)
	}
}

// engines.json's "by_name_only" goes to the network with the engine, and only when set.
func TestByNameOnlyGoesToTheNetworkWithTheEngine(t *testing.T) {
	a, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend, s.ByNameOnly = true, true })
	lent := a.node.lentModels()
	i := slices.IndexFunc(lent, func(m ModelInfo) bool { return m.Name == "fake" })
	if i < 0 || !lent[i].ByNameOnly {
		t.Fatalf("offered %+v", lent)
	}
	if b, _ := json.Marshal(lent[i]); !strings.Contains(string(b), `"by_name_only":true`) {
		t.Fatalf("the network hears %s", b)
	}
	for _, m := range lent {
		if m.Name != "fake" && m.ByNameOnly {
			t.Fatalf("an Ollama model marked by name only: %+v", m)
		}
	}

	b, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend = true })
	for _, m := range b.node.lentModels() {
		if js, _ := json.Marshal(m); m.ByNameOnly || strings.Contains(string(js), "by_name_only") {
			t.Fatalf("lent the usual way: %s", js)
		}
	}
}
