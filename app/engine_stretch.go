package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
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

// What a server makes of its window. A chat doesn't always get all of it. InferSSD's and llama.cpp's servers, as they come,
// stretch a model as they're asked to and hold each chat to the trained length all the same (measured on Dec 24 2026). And
// llama.cpp's with more than one place (--parallel) splits its window between them, unless it's asked to have them share it:
// a chat there got a third of the window Chimera counted with, and ended early. So Chimera asks for that (shareEnv), and
// after every start asks the server what one chat gets, and for how many it has places, and counts with its word.

// serverFacts is what an engine's server says of itself (GET /props), 0 where it doesn't.
type serverFacts struct {
	answered bool // else why it couldn't be asked
	why      string
	sees     bool // it sees pictures
	window   int  // the tokens one chat gets
	places   int  // how many it works on at once
}

// askServer asks a server that's up what it is. It answers off the work it's at.
func (m *EngineManager) askServer(ctx context.Context, port int) (says serverFacts) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/props", port), nil)
	res, err := m.client.Do(req)
	if err != nil {
		says.why = "GET /props: " + err.Error()
		return says
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		says.why = fmt.Sprintf("GET /props said %d", res.StatusCode)
		return says
	}
	var p struct {
		Modalities struct {
			Vision bool `json:"vision"`
		} `json:"modalities"`
		Defaults struct {
			Window int `json:"n_ctx"`
		} `json:"default_generation_settings"`
		Places int `json:"total_slots"`
	}
	// The answer holds the whole chat template too.
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&p); err != nil {
		says.why = "GET /props: " + err.Error()
		return says
	}
	return serverFacts{answered: true, sees: p.Modalities.Vision, window: max(p.Defaults.Window, 0), places: max(p.Places, 0)}
}

// sight is whether it sees pictures, and why not. answered is false when it couldn't be asked: that isn't proof that it's blind,
// so it isn't remembered as such.
func (s serverFacts) sight() (sees, answered bool, why string) {
	switch {
	case !s.answered:
		return false, false, "Chimera couldn't ask its server whether it sees pictures (" + s.why + ")"
	case !s.sees:
		return false, true, "its server says it can't see pictures: its vision projector didn't load"
	}
	return true, true, ""
}

// The options with which llama.cpp's server is told how many places it has, how big its window is, and whether they share it.
var (
	placesArg = regexp.MustCompile(`(?:^|\s)(?:-np|--parallel)[\s=]+(\d+)`)
	windowArg = regexp.MustCompile(`(?:^|\s)(?:-c|--ctx-size)[\s=]+(\d+)`)
	sharesArg = regexp.MustCompile(`(?:^|\s)(?:-kvu|--kv-unified|-no-kvu|--no-kv-unified)(?:\s|$)`)
)

func optionIn(command string, arg *regexp.Regexp) int {
	n := 0
	if f := arg.FindStringSubmatch(command); f != nil {
		n, _ = strconv.Atoi(f[1])
	}
	return n
}

// shareEnv asks a server whose command gives it several places to have them share its window. Left to itself with their number
// it splits the window; without one it takes four and shares by itself. A command that says how it's to be is left alone, and
// a server that doesn't know the variable pays it no mind: what it does then, it says.
func shareEnv(argv []string) []string {
	if command := strings.Join(argv, " "); optionIn(command, placesArg) > 1 && !sharesArg.MatchString(command) {
		return []string{"LLAMA_ARG_KV_UNIFIED=1"}
	}
	return nil
}

// onePlace says whether an engine writes one reply at a time whatever its server says: InferSSD reads a model from its drive
// for one, and a cable pair's two computers are set up for one.
func (s EngineSpec) onePlace() bool { return s.Pair != nil || s.SSD != nil || isInferSSD(s) }

// sharedWindow is the tokens that the chats on a server have between them: it gives each window tokens, has so many places,
// was started with asked (0: not known) and its model was trained on trained (0: not known).
func sharedWindow(window, places, asked, trained int) int {
	off := window*places - asked
	switch {
	case asked <= window:
	case window == trained: // held to that, each of them, whatever they share
		return asked
	case max(off, -off) <= places*windowPad: // split: nobody takes another's part
		return window * places
	}
	return window
}

// windowPad is what llama.cpp rounds a window up to.
const windowPad = 256

// keepsTo is what a server made of the window it was started with: it holds each chat to most tokens (0: it doesn't), and
// splits it into parts (under two: it doesn't). key: the model's file, the program and its command, since another may not.
type keepsTo struct {
	most, parts int
	key         string
}

// gives is what a chat gets of a window.
func (k keepsTo) gives(window int) int {
	if k.parts > 1 {
		window = (window/k.parts + windowPad - 1) / windowPad * windowPad
	}
	if k.most > 0 {
		window = min(window, k.most)
	}
	return window
}

// heard takes a server's word, now that it's ready: the tokens a chat gets on it, how many it works on at once, and the tokens
// those share. A chat that gets less than the window it was started with is remembered: the ladder counts with that.
func (m *EngineManager) heard(ctx context.Context, spec EngineSpec, argv []string, model string, says serverFacts) (window, places, pool int) {
	window, places = spec.context(), 1
	if says.window <= 0 { // it doesn't say
		return window, places, window
	}
	if !spec.onePlace() {
		places = max(says.places, 1)
	}
	asked, trained := optionIn(strings.Join(argv, " "), windowArg), 0
	if asked == 0 && strings.Contains(strings.Join(spec.Command, " "), "{context}") {
		asked = window
	}
	if says.window < window {
		trained = m.trainedOn(ctx, model)
	}
	pool = sharedWindow(says.window, places, asked, trained)
	if says.window >= window {
		return window, places, pool
	}
	k := keepsTo{most: says.window, key: keptKey(spec, model)}
	if pool > says.window && says.window != trained {
		k.most, k.parts = 0, places
	}
	log.Printf("engines: %s was started with a window of %d tokens and gives a chat %d: that's what's counted with from here on", spec.ID, window, says.window)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keeps == nil {
		m.keeps = map[string]keepsTo{}
	}
	m.keeps[spec.ID] = k
	return says.window, places, pool
}

func keptKey(spec EngineSpec, model string) string {
	return visionKey(spec, model) + "|" + strings.Join(spec.Command, " ")
}

// gives is the window a chat gets on e's server as it runs now (with m.mu held), 0 when that isn't known. One that was started
// outside Chimera keeps its own, whatever the engine is set to since; a chat takes no more of it than that.
func (e *engine) gives() int {
	if e.external && e.ctx > 0 {
		return min(e.ctx, e.spec.context())
	}
	return e.ctx
}

// keptLocked is an engine with the windows a chat gets on its server (with m.mu held).
func (m *EngineManager) keptLocked(s EngineSpec) EngineSpec {
	if e := m.engines[s.ID]; e != nil && e.external && e.ctx > 0 { // one started outside Chimera, as long as that's up
		s.Context, s.MaxContext = min(s.context(), e.ctx), min(s.MaxContext, e.ctx)
	} else if k, ok := m.keeps[s.ID]; ok && k.gives(s.topWindow()) < s.topWindow() {
		s.Context, s.MaxContext = k.gives(s.context()), k.gives(s.MaxContext)
	}
	return s
}

// startsWithLocked is the window an engine's server is started with for a chat to get window tokens (with m.mu held).
func (m *EngineManager) startsWithLocked(s EngineSpec, window int) int {
	k := m.keeps[s.ID]
	if k.parts < 2 {
		return window
	}
	for _, w := range []int{s.context(), s.topWindow()} {
		if k.gives(w) == window {
			return w
		}
	}
	return min(window*k.parts, s.topWindow())
}

// forgetKept lets go of what a server gave when its program, its command or its model's file has changed since.
func (m *EngineManager) forgetKept(spec EngineSpec, model string) {
	m.mu.Lock()
	k, known := m.keeps[spec.ID]
	m.mu.Unlock()
	if known && k.key != keptKey(spec, model) {
		m.mu.Lock()
		delete(m.keeps, spec.ID)
		m.mu.Unlock()
	}
}

// modelKey is a model file's in what's remembered of them.
func modelKey(path string, size int64) string { return fmt.Sprintf("%s|%d", path, size) }
