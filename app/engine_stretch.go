package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"
)

// A window longer than the one a model was trained on (the user's "can we use RoPE to expand flash next's context
// window on this device to whatever the max could be that is still efficient?", Dec 24 2026). Qwen 3.8 Flash Next was
// trained on 262,144 tokens and reads up to a million, its makers say, once its sense of place is stretched (YaRN): each
// place in the text counts for as much less as the window is longer. InferSSD does that when it's asked to, as
// llama.cpp does, and otherwise holds such a window back to the trained one, whatever Chimera takes it to be. Shorter
// texts may read a little worse stretched, so nothing is in a window of the model's own: a chat begins in one, and moves
// to the longer one, the engine's max_context, once it has outgrown it (engine_ladder.go).

// stretchEnv is what a server is told, for a window longer than its model was trained on.
func stretchEnv(window, trained int) []string {
	if trained <= 0 || window <= trained {
		return nil
	}
	return []string{"LLAMA_ARG_ROPE_SCALING_TYPE=yarn",
		"LLAMA_ARG_ROPE_SCALE=" + strconv.FormatFloat(float64(window)/float64(trained), 'f', -1, 64),
		fmt.Sprintf("LLAMA_ARG_YARN_ORIG_CTX=%d", trained)}
}

// stretchFor is stretchEnv for an engine about to start on its model's file.
func (m *EngineManager) stretchFor(ctx context.Context, spec EngineSpec, model string) []string {
	env := stretchEnv(spec.context(), m.trainedOn(ctx, model))
	if len(env) > 0 {
		log.Printf("engines: %s starts with a window past its model's own, stretched: %v", spec.ID, env)
	}
	return env
}

// trainedOn is how many tokens a model file says it was trained on (0: it doesn't). macOS holds a read of a file on
// another drive until the person has answered its question, so it's waited for a while and no longer.
func (m *EngineManager) trainedOn(ctx context.Context, path string) int {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	m.mu.Lock()
	h, known := m.heads[modelKey(path, st.Size())]
	m.mu.Unlock()
	if known {
		return h.Context
	}
	n, got := 0, make(chan int, 1)
	go func() { got <- ggufContextLength(path) }()
	select {
	case n = <-got:
	case <-ctx.Done():
	case <-time.After(projectorReadWait):
	}
	return n
}

// keepsTo is what a server made of a window longer than its model was trained on: it gives a chat no more than so many
// tokens. InferSSD's and llama.cpp's, as they come, stretch the model as they're asked to and hold each chat to the
// trained length all the same (measured on Dec 24 2026). key: the model's file and the program, since a newer one may not.
type keepsTo struct {
	most int
	key  string
}

// keptTo asks a server that's just ready, its window stretched past its model's own, what a chat gets of it, and remembers
// that when it's less (0: it gives all that was asked for, or doesn't say). The ladder then goes no further.
func (m *EngineManager) keptTo(ctx context.Context, spec EngineSpec, model string) int {
	if stretchEnv(spec.context(), m.trainedOn(ctx, model)) == nil {
		return 0
	}
	got := m.windowGiven(ctx, spec.Port)
	if got <= 0 || got >= spec.context() {
		return 0
	}
	log.Printf("engines: %s was started with a window of %d tokens and gives a chat %d: that's its most from here on", spec.ID, spec.context(), got)
	key := visionKey(spec, model)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keeps == nil {
		m.keeps = map[string]keepsTo{}
	}
	m.keeps[spec.ID] = keepsTo{most: got, key: key}
	return got
}

// windowGiven is the window a chat gets of a server, by its own word (0: it doesn't say).
func (m *EngineManager) windowGiven(ctx context.Context, port int) int {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/props", port), nil)
	res, err := m.client.Do(req)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	var p struct {
		Defaults struct {
			Window int `json:"n_ctx"`
		} `json:"default_generation_settings"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&p) != nil {
		return 0
	}
	return p.Defaults.Window
}

// keptLocked is an engine with the windows its server gives (with m.mu held).
func (m *EngineManager) keptLocked(s EngineSpec) EngineSpec {
	if k := m.keeps[s.ID]; k.most > 0 && s.topWindow() > k.most {
		s.Context, s.MaxContext = min(s.context(), k.most), min(s.MaxContext, k.most)
	}
	return s
}

// forgetKept lets go of what a server gave when its program or its model's file has changed since.
func (m *EngineManager) forgetKept(spec EngineSpec, model string) {
	m.mu.Lock()
	k, known := m.keeps[spec.ID]
	m.mu.Unlock()
	if known && k.key != visionKey(spec, model) {
		m.mu.Lock()
		delete(m.keeps, spec.ID)
		m.mu.Unlock()
	}
}

// modelKey is a model file's in what's remembered of them.
func modelKey(path string, size int64) string { return fmt.Sprintf("%s|%d", path, size) }
