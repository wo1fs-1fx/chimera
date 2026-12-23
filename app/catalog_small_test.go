package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// downloaded is a catalog model as Ollama lists it once it's downloaded.
func downloaded(c CatalogItem) ModelInfo {
	caps := slices.Clone(c.Caps)
	if !contains(caps, "embedding") && !contains(caps, "image") {
		caps = append(caps, "completion")
	}
	return ModelInfo{Name: c.Tag, SizeBytes: int64(c.SizeGB * 1e9), ParamsB: c.ParamsB, KV: int(c.KVKB * 1024), Caps: caps, Context: c.CtxK * 1024}
}

// onlyItsVersion is an Ollama that runs and tells nothing else, for tests that say themselves what it has.
func onlyItsVersion(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/version" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"version":"0.40.21"}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// Somebody who downloads exactly what the Models page recommends, on any computer, has a model for each of the
// small questions Chimera asks by itself: nothing else tells them that one is missing.
func TestTheRecommendedModelsAnswerChimerasSmallQuestions(t *testing.T) {
	type computer struct {
		what string
		sys  SysInfo
		goos string
	}
	var all []computer
	for _, gb := range []float64{8, 16, 24, 32, 36, 48, 64, 96, 128} {
		all = append(all, computer{fmt.Sprintf("a %.0f GB Mac", gb), SysInfo{OS: "macOS", RAMGB: gb, Chip: "Apple M4 Pro"}, "darwin"})
	}
	for _, gb := range []float64{8, 12, 16, 24} {
		all = append(all, computer{fmt.Sprintf("a PC with a %.0f GB card", gb), SysInfo{OS: "Windows", RAMGB: 32, GPUs: []GPUInfo{{Name: "NVIDIA GeForce RTX", VRAMGB: gb}}}, "windows"})
	}
	ctx := context.Background()
	for _, c := range all {
		usable, _ := usableMemory(c.sys)
		items := make([]CatalogItem, len(catalog))
		for i, it := range catalog {
			items[i] = rateCatalogItem(it, usable, memoryBandwidth(c.sys), c.goos)
		}
		bestPicks(items)
		a := &App{dataDir: t.TempDir(), sys: c.sys}
		a.perf = NewPerfStore(a.dataDir)
		a.gens = NewGenManager(a)
		a.ollama = NewOllamaMonitor(a, onlyItsVersion(t)) // which model is loaded isn't known there
		a.docs = &DocStore{app: a}
		a.engines = NewEngineManager(a, a.dataDir)
		var names, chats []string
		for _, it := range items {
			if it.Best && !contains(it.Caps, "image") {
				m := downloaded(it)
				names = append(names, m.Name)
				if m.ForChat() {
					chats = append(chats, m.Name)
				}
				a.ollama.state.Models = append(a.ollama.state.Models, m)
			}
		}
		a.ollama.state.Status = "running"
		models := a.annotate(a.ollama.State().Models)
		ask := func(job, got string) {
			t.Helper()
			if got == "" {
				t.Errorf("%s has no model for %s, with all that's recommended for it: %s", c.what, job, strings.Join(names, ", "))
			}
		}
		small, _ := a.docs.rerankModel(ctx)
		for _, job := range []string{"sorting what a search in Docs found", "seeing what a message needs from the web", "the words a picture is drawn anew from"} {
			ask(job, small)
		}
		ask("searching Docs by meaning", a.docs.embedModel())
		gate, _ := pickLocalModel(models, "", nil, "fastest", helperModel) // Hydra 1.0 isn't there
		ask("whether a tool should do what a message asks", gate.Name)
		options, _ := fastestChatModel(models)
		ask("reading a tool's options from a message", options.Name)
		sum, _ := a.compactModel()
		ask("summing up a chat", sum.Name)
		for _, chat := range chats {
			pick, _ := a.skillPicker(ctx, chat, 8192)
			ask("picking a skill in a chat with "+chat, pick)
		}
		// With Best available, a skill is picked by a chat model in memory: whichever the computer used last.
		for i := range a.ollama.state.Models {
			a.ollama.state.Models[i].Loaded = true
		}
		pick, _ := a.skillPicker(ctx, "", 8192)
		ask("picking a skill with Best available", pick)
	}
}
