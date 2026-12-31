package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// ModelInfo is one Ollama model as Chimera sees it.
type ModelInfo struct {
	Name      string   `json:"name"`
	Digest    string   `json:"digest"`
	SizeBytes int64    `json:"size"`
	Family    string   `json:"family"`
	ParamSize string   `json:"param_size"`
	ParamsB   float64  `json:"params_b"`
	Quant     string   `json:"quant"`
	Caps      []string `json:"caps"`
	Context   int      `json:"context"`
	Loaded    bool     `json:"loaded"`

	// Filled in from the model's architecture and this computer's limits.
	KV         int     `json:"kv,omitempty"`          // KV-cache bytes per token of context
	ActiveFrac float64 `json:"active_frac,omitempty"` // share of weights used per token (MoE < 1)
	CtxMax     int     `json:"ctx_max"`               // largest context that fits on its device
	CtxRoomy   int     `json:"ctx_roomy,omitempty"`   // the window a chat gets on it (roomyCtx, profile_kv.go)
	Places     int     `json:"places,omitempty"`      // how many answers at once it gives here, each with a window of its own; 0: not known (ollama_places.go)
	Fits       string  `json:"fits,omitempty"`        // comfortable, tight, too_big
	NeedGB     float64 `json:"need_gb,omitempty"`     // memory with an 8K context
	TokS       float64 `json:"tok_s,omitempty"`       // measured generation speed here
	EstTokS    float64 `json:"est_tok_s,omitempty"`   // estimate from memory bandwidth

	// What running it here has shown besides (timing.go; 0: not known yet): how many tokens a second it reads, and how
	// many seconds it takes to be ready when it isn't in memory. Missed: asked for five lines of a page of 120, it
	// got one right at most. Fault is why it isn't shared: it didn't work when it was tried.
	ReadS     float64 `json:"read_s,omitempty"`
	StartSecs float64 `json:"start_s,omitempty"`
	Missed    bool    `json:"missed,omitempty"`
	Slip      string  `json:"slip,omitempty"` // how the answer began that missed them
	Fault     string  `json:"fault,omitempty"`
	// Spill is for one that's bigger than the graphics card's memory, so that part of it runs on the processor:
	// "runs" when it does that well enough to be shared, "slow" when it doesn't, "untimed" until that's known.
	Spill string `json:"spill,omitempty"`
	// OverLimit: bigger than this computer lends (overLendLimit), for its own page.
	OverLimit bool `json:"over_limit,omitempty"`

	// Engine: one of its computer's engines, lent to the network (engines.go), which
	// runs outside Ollama, from its own server.
	Engine bool `json:"engine,omitempty"`
	// ByNameOnly: an engine its computer lends only to steps that ask for it by name
	// (engines.json "by_name_only"). The hub leaves it out of the picks it makes
	// itself: Best available, Largest, Fastest and long tasks' steps (autoPick).
	ByNameOnly bool `json:"by_name_only,omitempty"`
	// Remote is where a model runs that this computer's Ollama only passes a chat on to ("ollama.com" for a cloud
	// model; "" for one that runs here). It's by name only as well: what Chimera gives a model by itself can be the
	// person's own files, and they stay on their computers.
	Remote string `json:"remote,omitempty"`
	// Away is the computer this one's Ollama is on, when its address in Settings is another computer's ("" when it's
	// here). Such a model is used as one here is, but what its tools would read here isn't sent over there (noTools).
	Away string `json:"-"`

	// ThinkLevels is how the model's thinking can be set, in Ollama's order ("off", "on",
	// or levels such as "low" to "max"), and ThinkDefault the one it uses when asked
	// nothing: read from /api/show where Ollama says (0.40.21 and newer), else empty
	// (chat_think.go's ollamaThink decides by name then).
	ThinkLevels  []string `json:"think_levels,omitempty"`
	ThinkDefault string   `json:"think_default,omitempty"`

	head    modelHead // its design, on this computer only: which vision file fits it (eyes.go)
	ownEyes bool      // and it has that one, which Chimera can take out again
	mlx     bool      // it runs on Apple's MLX, not llama.cpp
}

func (m ModelInfo) HasCap(c string) bool {
	for _, x := range m.Caps {
		if x == c {
			return true
		}
	}
	return false
}

// Speed is the best guess of tokens per second: measured if we have it.
func (m ModelInfo) Speed() float64 {
	if m.TokS > 0 {
		return m.TokS
	}
	return m.EstTokS
}

func (m ModelInfo) CanChat() bool {
	if len(m.Caps) == 0 {
		return !strings.Contains(strings.ToLower(m.Name), "embed")
	}
	for _, c := range m.Caps {
		if c == "completion" {
			return true
		}
	}
	return false
}

// ForChat says whether the model may take ordinary work: chats, Hydra's worker
// steps, combining, library jobs, reading a Head's options. The helper model
// only does its own three jobs (helper.go).
func (m ModelInfo) ForChat() bool { return m.CanChat() && !isHelperModel(m.Name) }

func (m ModelInfo) SizeGB() float64 { return float64(m.SizeBytes) / 1e9 }

// remoteOf is the server elsewhere that a model of Ollama's runs on, by its name; "" for one that runs here.
func remoteOf(t ollamaTag) string {
	if t.RemoteHost == "" && t.RemoteModel == "" {
		return ""
	}
	host := t.RemoteHost
	if u, err := url.Parse(host); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	return firstOf(shortLine(cleanNoteText(host, true), 60), "another computer")
}

type OllamaState struct {
	Status    string      `json:"status"` // checking, running, stopped, missing, starting, installing
	Version   string      `json:"version"`
	URL       string      `json:"url"`
	Installed bool        `json:"installed"`
	Models    []ModelInfo `json:"models"`
	Error     string      `json:"error,omitempty"`

	// Chimera's own part (ollama_builtin.go): whether it started the one that runs, whether it would
	// start one itself, how far getting it ready is, and how much it would have to download.
	Ours     bool           `json:"ours,omitempty"`
	CanStart bool           `json:"can_start,omitempty"`
	Getting  *ollamaGetting `json:"getting,omitempty"`
	GetBytes int64          `json:"get_bytes,omitempty"`
	// Away: the folder of models set in Ollama's own app, which wasn't there when Chimera's own was started: that uses
	// the usual one.
	Away string `json:"away,omitempty"`
	// Known: the models it had when it was last seen, while Chimera's own is coming up (ollama_known.go).
	Known []ModelInfo `json:"known,omitempty"`
	// Places: what the page says of how many answers at once it gives (ollama_places.go).
	Places *placesView `json:"places,omitempty"`
}

type showInfo struct {
	caps         []string
	ctx          int
	kv           int
	activeFrac   float64
	thinkLevels  []string // how its thinking can be set (thinkLevelsOf), when Ollama says
	thinkDefault string
	paramsB      float64 // general.parameter_count in billions, when Ollama says
	head         modelHead
	ownEyes      bool
	mlx          bool
}

// parseShow pulls capabilities, context length, KV-cache size per token and
// the mixture-of-experts ratio out of /api/show.
func parseShow(sh ollamaShow) showInfo {
	info := showInfo{caps: sh.Capabilities, activeFrac: 1, mlx: sh.Details.Format == "safetensors"}
	if sh.Thinking != nil {
		info.thinkLevels, info.thinkDefault = thinkLevelsOf(sh.Thinking.Values, sh.Thinking.Default)
	}
	num := func(v any) float64 {
		switch t := v.(type) {
		case float64:
			return t
		case []any: // per-layer values: take the largest
			best := 0.0
			for _, x := range t {
				if f, ok := x.(float64); ok && f > best {
					best = f
				}
			}
			return best
		}
		return 0
	}
	if n := num(sh.ModelInfo["general.parameter_count"]); n > 0 {
		info.paramsB = n / 1e9
	}
	arch, _ := sh.ModelInfo["general.architecture"].(string)
	g := func(name string) float64 { return num(sh.ModelInfo[arch+"."+name]) }
	info.ctx = int(g("context_length"))
	if info.ctx == 0 {
		for k, v := range sh.ModelInfo {
			if strings.HasSuffix(k, ".context_length") && !strings.Contains(k, "vision") {
				info.ctx = int(num(v))
			}
		}
	}
	if sh.Details.Format == "gguf" { // the only kind a vision file can be put into (eyes_ollama.go)
		info.head = modelHead{Arch: arch, Width: int(g("embedding_length"))}
		if f, ok := eyesFor(info.head); ok {
			info.ownEyes = strings.Contains(sh.Modelfile, f.SHA256)
		}
	}
	layers := g("block_count")
	heads := g("attention.head_count")
	kvHeads := g("attention.head_count_kv")
	if kvHeads == 0 {
		kvHeads = heads
	}
	keyLen, valLen := g("attention.key_length"), g("attention.value_length")
	if keyLen == 0 && heads > 0 {
		keyLen = g("embedding_length") / heads
	}
	if valLen == 0 {
		valLen = keyLen
	}
	if layers > 0 && kvHeads > 0 && keyLen > 0 {
		info.kv = int(kvLayers(sh.ModelInfo, arch, layers) * kvHeads * (keyLen + valLen) * 2) // f16 cache; conservative
	}
	if experts, used := g("expert_count"), g("expert_used_count"); experts > 1 && used > 0 {
		info.activeFrac = math.Min(1, used/experts+0.03)
	}
	return info
}

// kvLayers is how many of a model's layers keep a KV cache that grows with
// the context. Hybrid models keep one only in their attention layers: Qwen3.5
// and later have one full-attention layer every full_attention_interval (the
// others are linear attention with a small fixed state), and models that list
// head_count_kv layer by layer give 0 for layers without attention. Counting
// every layer made Qwen3.5-3.8 look four times hungrier than they are.
func kvLayers(info map[string]any, arch string, layers float64) float64 {
	n := layers
	if per, ok := info[arch+".attention.head_count_kv"].([]any); ok {
		with := 0
		for _, x := range per {
			if f, ok := x.(float64); ok && f > 0 {
				with++
			}
		}
		if with > 0 {
			n = float64(with)
		}
	}
	if every, ok := info[arch+".full_attention_interval"].(float64); ok && every > 1 && layers >= every {
		n = math.Floor(layers / every)
	}
	return n
}

// OllamaMonitor keeps an up-to-date picture of the local Ollama.
type OllamaMonitor struct {
	app *App

	mu           sync.Mutex
	client       *OllamaClient
	state        OllamaState
	cache        map[string]showInfo // by digest
	lastTags     time.Time
	installed    bool
	installedAt  time.Time
	startingTill time.Time
	upAt         time.Time // when it was last seen to start answering; zero while it doesn't
	kick         chan struct{}

	known      []ModelInfo // the models it had when it was last seen (ollama_known.go)
	knownSaved []byte      // as they're saved

	builtin *builtinOllama // Chimera's own Ollama, started when none answers (ollama_builtin.go)
	places  *ollamaPlaces  // how many answers at once the one here gives (ollama_places.go)
	queue   *ollamaQueue   // what this Chimera has going in it (ollama_queue.go)
	looking sync.Mutex     // one look at a time, so an older one never has the last word
	opening sync.Mutex     // one installed Ollama opened at a time

	// The run check (maybeCheckRun): answering isn't enough, Ollama also has to
	// be able to start a model before this computer takes work for the network.
	runKey  string    // the Ollama (address and version) the run check is about
	runDone bool      // a run check of runKey has finished since it was last due
	runErr  string    // why it failed; "" when it passed or hasn't finished
	runNext time.Time // no run check before this
	runAt   time.Time // when the last one finished
	runBusy bool
}

// How long after a failed or inconclusive run check the next one waits, how
// long one may take (loading the model included), and how soon after one a
// failed lent step may ask for another.
var (
	runCheckRetry   = 2 * time.Minute
	runCheckTimeout = 3 * time.Minute
	runRecheckGap   = time.Minute
)

func NewOllamaMonitor(app *App, url string) *OllamaMonitor {
	c := NewOllamaClient(url)
	m := &OllamaMonitor{
		app:    app,
		client: c,
		state:  OllamaState{Status: "checking", URL: c.Base},
		cache:  map[string]showInfo{},
		kick:   make(chan struct{}, 1),
	}
	m.builtin, m.places = newBuiltinOllama(app, m), &ollamaPlaces{app: app, mon: m}
	m.queue = &ollamaQueue{app: app}
	c.window, c.queue = m.lookIn, m.queue
	m.loadKnown()
	return m
}

func (m *OllamaMonitor) Client() *OllamaClient {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.client
}

func (m *OllamaMonitor) State() OllamaState {
	m.mu.Lock()
	s := m.state
	s.Models = append([]ModelInfo(nil), m.state.Models...)
	known := m.known
	m.mu.Unlock()
	m.builtin.describe(&s)
	if s.CanStart {
		s.Known = append([]ModelInfo(nil), known...)
	}
	return s
}

func (m *OllamaMonitor) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.Status == "running"
}

// UpSince is when this computer's Ollama was last seen to start answering: zero
// while it isn't answering, or before the first check. A Head's probe that saw the
// same time on both sides of it saw Ollama answer throughout (probeNow, plugins.go).
func (m *OllamaMonitor) UpSince() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.upAt
}

// CanRun says whether Ollama is running and, as far as Chimera knows, able to
// run models: what lending needs. Ollama counts as able until a run check
// says otherwise.
func (m *OllamaMonitor) CanRun() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.Status == "running" && m.runErr == ""
}

// RunFailed is told when a lent step failed in Ollama, so the run check
// happens again soon: an NVIDIA driver update, for one, can stop Ollama from
// running models until the computer restarts.
func (m *OllamaMonitor) RunFailed() {
	m.mu.Lock()
	if m.runDone && time.Since(m.runAt) >= runRecheckGap {
		m.runDone, m.runNext = false, time.Time{}
	}
	m.mu.Unlock()
	m.Kick()
}

// maybeCheckRun makes sure, in the background, that Ollama can run a model and
// not only answer, while this computer lends: once for each Ollama that comes
// up (started, restarted or updated), every couple of minutes while it can't,
// and soon after a lent step fails. A model that's already loaded proves it
// can. A computer that isn't lending isn't checked: its own chats show
// Ollama's error anyway.
func (m *OllamaMonitor) maybeCheckRun(client *OllamaClient, ver string, models []ModelInfo, anyLoaded bool) {
	lending := false
	if m.app != nil && m.app.node != nil {
		lending, _ = m.app.node.Lending()
	}
	// While an engine runs it has the GPU, or on a Mac much of the memory: a model
	// Ollama can't load then proves nothing about Ollama (on a graphics card of its
	// own, lending pauses Ollama's models anyway, node.go).
	engineUp := m.app != nil && m.app.engines != nil && len(m.app.engines.Holding()) > 0
	// A chat whose model is just being loaded: the try has a window of its own, and Ollama would load the model once more for it as
	// soon as the chat is done, with everybody else standing in line until then.
	asked := client.queue.busy()
	key := client.Base + " " + ver
	m.mu.Lock()
	if key != m.runKey {
		m.runKey, m.runDone, m.runNext = key, false, time.Time{}
	}
	if anyLoaded {
		changed := m.runErr != ""
		m.runDone, m.runAt = true, time.Now()
		m.setRunErrLocked("")
		m.mu.Unlock()
		if changed {
			m.runChanged()
		}
		return
	}
	model := smallestChatModel(models)
	if !lending || engineUp || asked || m.runBusy || model == "" || (m.runDone && m.runErr == "") || time.Now().Before(m.runNext) {
		m.mu.Unlock()
		return
	}
	m.runBusy = true
	m.mu.Unlock()

	// Read here, on the caller's goroutine: tests shorten these and put them back
	// when they end, while this goroutine may still be running.
	retry, timeout := runCheckRetry, runCheckTimeout
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		err := client.TryRun(ctx, model)
		cancel()
		var refused *ollamaRefusal
		m.mu.Lock()
		m.runBusy = false
		before := m.runErr
		if key == m.runKey { // still the same Ollama
			switch {
			case err == nil:
				m.runDone, m.runAt = true, time.Now()
				m.setRunErrLocked("")
			case errors.As(err, &refused):
				m.runDone, m.runAt, m.runNext = true, time.Now(), time.Now().Add(retry)
				fix := "Reinstalling Ollama usually fixes this"
				if m.builtin.runs() { // its files are checked: it's the graphics card's driver, say
					fix = "Restarting this computer usually fixes this"
				}
				m.setRunErrLocked("Ollama is running but can't run models (" + model + " wouldn't start: " +
					errorLine(refused.msg, 240) + "). " + fix)
			default: // no answer, the model just went, or Ollama is busy: try again later
				m.runNext = time.Now().Add(retry)
			}
		}
		after := m.runErr
		m.mu.Unlock()
		if after != before {
			if after != "" {
				log.Printf("ollama: %s", after)
			} else {
				log.Printf("ollama: runs models again")
			}
			m.runChanged()
		}
	}()
}

// setRunErrLocked records the run check's verdict, in the state the window
// and the heartbeat read too, so they never disagree with CanRun.
func (m *OllamaMonitor) setRunErrLocked(e string) {
	m.runErr = e
	if m.state.Status == "running" {
		m.state.Error = e
	}
}

// runChanged passes a changed run check on: to the window now, and to the
// network on a heartbeat it brings forward.
func (m *OllamaMonitor) runChanged() {
	if m.app == nil {
		return
	}
	m.app.notify()
	if m.app.node != nil {
		m.app.node.interruptPoll()
	}
}

// smallestChatModel is the quickest model to load for a run check.
func smallestChatModel(models []ModelInfo) string {
	best := -1
	for i, mi := range models {
		if mi.CanChat() && autoPick(mi) && (best < 0 || mi.SizeBytes < models[best].SizeBytes) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return models[best].Name
}

// errorLine makes an error message fit on one line of the window.
func errorLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) { // don't cut through a multi-byte character
		max--
	}
	return s[:max] + "…"
}

func (m *OllamaMonitor) SetURL(u string) {
	m.mu.Lock()
	m.client = NewOllamaClient(u)
	m.client.window, m.client.queue = m.lookIn, m.queue
	m.state.URL = m.client.Base
	m.lastTags = time.Time{}
	m.mu.Unlock()
	m.Kick()
}

func (m *OllamaMonitor) Kick() {
	if m == nil {
		return
	}
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

// Refresh forces the model list to reload on the next check.
func (m *OllamaMonitor) Refresh() {
	m.mu.Lock()
	m.lastTags = time.Time{}
	m.mu.Unlock()
	m.Kick()
}

func (m *OllamaMonitor) loop() {
	for {
		m.check()
		m.builtin.tend() // none answers: Chimera starts its own
		m.places.tend()  // it's to give more answers at once, or fewer
		select {
		case <-m.app.quit:
			return
		case <-time.After(m.nextLook()):
		case <-m.kick:
		}
	}
}

// How often Ollama is looked at: often while something is going on, and while someone may be waiting
// for one to answer; less often when it's idle, and least when no page of Chimera's shows it either.
// Anything that needs to know sooner says so (Kick): an action, a page that opens, a server of
// Chimera's own that ends or is due to be started again.
const (
	lookWhenBusy   = 2500 * time.Millisecond
	lookWhenIdle   = 5 * time.Second
	lookWhenUnseen = 10 * time.Second
)

func (m *OllamaMonitor) nextLook() time.Duration {
	up, watched := m.Running(), m.app.watching()
	switch {
	case up && (ollamaIdleFor() < 30*time.Second || m.places.waits()), !up && (watched || m.builtin.downFor() < time.Minute):
		return lookWhenBusy
	case watched:
		return lookWhenIdle
	}
	return lookWhenUnseen
}

func (m *OllamaMonitor) check() {
	m.looking.Lock()
	defer m.looking.Unlock()
	m.mu.Lock()
	client, was := m.client, m.state.Status
	needTags := time.Since(m.lastTags) > 8*time.Second
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	ver, err := client.Version(ctx)
	cancel()

	if err != nil {
		if was == "checking" || was == "running" {
			m.builtin.look() // what Chimera can do about it itself, before the page hears there's none
		}
		m.mu.Lock()
		if time.Since(m.installedAt) > 15*time.Second {
			m.installed = m.builtin.anyInstalled()
			m.installedAt = time.Now()
		}
		next := m.state
		next.Version = ""
		next.Models = nil
		next.Installed = m.installed
		next.Error = ""
		switch {
		case time.Now().Before(m.startingTill):
			next.Status = "starting"
		case m.installed:
			next.Status = "stopped"
		default:
			next.Status = "missing"
		}
		wasUp := m.state.Status == "running"
		changed := next.Status != m.state.Status || len(m.state.Models) > 0
		m.state = next
		m.lastTags = time.Time{}
		m.upAt = time.Time{}
		m.mu.Unlock()
		m.places.gone()
		if changed {
			m.app.notify()
		}
		if wasUp && m.app.node != nil {
			m.app.node.interruptPoll()
		}
		return
	}

	m.places.look(client.Base, ver, was != "running") // before anybody hears that it runs: windows go by it

	m.mu.Lock()
	models := m.state.Models
	m.mu.Unlock()

	if needTags || len(models) == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		tags, terr := client.Tags(ctx)
		cancel()
		if terr == nil {
			if m.app.eyes.atRest() {
				m.app.dropEyesTries(client, tags)
			}
			models = make([]ModelInfo, 0, len(tags))
			for _, t := range tags {
				if isEyesTry(t.Name) {
					continue
				}
				mi := ModelInfo{
					Name:      t.Name,
					Digest:    t.Digest,
					SizeBytes: t.Size,
					Family:    t.Details.Family,
					ParamSize: t.Details.ParameterSize,
					ParamsB:   parseParamsB(t.Details.ParameterSize),
					Quant:     t.Details.QuantizationLevel,
					Remote:    remoteOf(t),
				}
				_, leads := orchTrained(t.Name) // one trained to lead is for that (orchestra_model.go)
				mi.ByNameOnly = mi.Remote != "" || leads
				if mi.ParamsB == 0 && t.Size > 0 {
					mi.ParamsB = round1(float64(t.Size) / 0.6e9) // rough guess for 4-bit models
				}
				m.mu.Lock()
				info, ok := m.cache[t.Digest]
				m.mu.Unlock()
				if !ok {
					sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
					sh, serr := client.Show(sctx, t.Name)
					scancel()
					if serr == nil {
						info = parseShow(sh)
						if info.kv == 0 { // an MLX model: its own config.json in Ollama's store (profile_kv.go)
							info.kv = modelConfigKV(t.Name)
						}
						m.mu.Lock()
						m.cache[t.Digest] = info
						m.mu.Unlock()
					}
				}
				mi.Caps = info.caps
				mi.Context = info.ctx
				mi.KV = info.kv
				mi.ActiveFrac = info.activeFrac
				mi.ThinkLevels, mi.ThinkDefault = info.thinkLevels, info.thinkDefault
				mi.head, mi.ownEyes, mi.mlx = info.head, info.ownEyes, info.mlx
				// Ollama's list gives no parameter size for an MLX model (safetensors), so its size
				// was guessed from the file's (0.6 GB a billion, for 4-bit): Qwen4's 61 GB 8-bit
				// read as 102B, a window of 16K where it ran 64K in 63 GB (Dec 4 2026). What
				// /api/show counts is used then.
				if t.Details.ParameterSize == "" && info.paramsB > 0 {
					mi.ParamsB = round1(info.paramsB)
					mi.ParamSize = fmt.Sprintf("%.1fB", info.paramsB)
				}
				models = append(models, mi)
			}
			sort.Slice(models, func(i, j int) bool { return models[i].ParamsB > models[j].ParamsB })
			m.mu.Lock()
			m.lastTags = time.Now()
			m.mu.Unlock()
		}
	}

	ctx, cancel = context.WithTimeout(context.Background(), 3*time.Second)
	loaded, perr := client.PS(ctx)
	cancel()
	if perr == nil {
		m.places.holds(len(loaded) > 0)
		set := map[string]bool{}
		for _, l := range loaded {
			set[normModel(l.Name)] = true
			set[normModel(l.Model)] = true
		}
		next := make([]ModelInfo, len(models))
		copy(next, models)
		for i := range next {
			next[i].Loaded = set[normModel(next[i].Name)]
		}
		models = next
	}

	m.mu.Lock()
	prev := m.state
	cameBack := prev.Status != "running"
	if cameBack { // a restarted Ollama is checked again
		m.runDone, m.runNext = false, time.Time{}
		m.upAt = time.Now()
	}
	m.state = OllamaState{Status: "running", Version: ver, URL: client.Base, Installed: true, Models: models, Error: m.runErr}
	m.installed = true
	m.startingTill = time.Time{}
	changed := prev.Status != "running" || prev.Version != ver || prev.Error != m.state.Error || !sameModels(prev.Models, models)
	m.mu.Unlock()
	if (cameBack || len(prev.Models) == 0 && len(models) > 0) && m.app.node != nil {
		m.app.node.clearLendError() // why Connect couldn't go ahead: it was being downloaded, or had no models yet
	}
	if changed {
		m.remember(models)
		m.app.notify()
		m.app.timing.turn.give() // a model that nobody has timed, maybe (timing.go)
	}
	if cameBack && m.app.node != nil {
		m.app.node.interruptPoll()
	}
	if cameBack && m.app.tools != nil {
		m.app.tools.OllamaAnswers() // Heads whose probe failed while it didn't are asked again
	}
	if _, now := m.places.due(); !now { // else it's started again in a moment, and is looked at then
		m.maybeCheckRun(client, ver, models, perr == nil && len(loaded) > 0)
	}
}

// lookIn is the window a look at a picture gets with a model here where Ollama gives several answers at once: the one the
// model's chats have, so it isn't loaded anew for either. Its usual window, which can be 256K, would be made for each of them.
// 0 leaves Ollama its usual one, as ever, where that's made once.
func (m *OllamaMonitor) lookIn(model string) int {
	if x, ok := m.app.ollamaModel(model); ok && x.Places > 1 && !x.mlx {
		return toolsWindow(x)
	}
	return 0
}

// lastModels are the models of the Ollama here, or those it had when it was last seen.
func (m *OllamaMonitor) lastModels() []ModelInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.state.Models) > 0 {
		return slices.Clone(m.state.Models)
	}
	return slices.Clone(m.known)
}

// comesBack has an Ollama that doesn't answer shown as one that's starting, for so long (0: no more).
func (m *OllamaMonitor) comesBack(within time.Duration) {
	m.mu.Lock()
	m.startingTill = time.Now().Add(within)
	m.mu.Unlock()
}

func sameModels(a, b []ModelInfo) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Digest != b[i].Digest || a[i].Loaded != b[i].Loaded || len(a[i].Caps) != len(b[i].Caps) {
			return false
		}
	}
	return true
}

var errOllamaMissing = errors.New("Ollama isn't installed on this computer. Get it from ollama.com/download")

// Start has an Ollama running, and waits for it to answer: Chimera's own (ollama_builtin.go), or
// where Chimera has none to start, the installed one, opened as its person would. byHand: they asked
// for just that, so a download they had stopped goes on.
func (m *OllamaMonitor) Start(wait time.Duration, byHand bool) error {
	if m.Running() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), max(wait, ownWarmWait+ownStartWait+30*time.Second))
	defer cancel()
	err := m.builtin.want(ctx, byHand)
	switch {
	case errors.Is(err, errOllamaOff):
		return m.open(wait)
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("Ollama is still starting. Try again in a moment")
	}
	return err
}

// there says whether an Ollama answers now. The last look is up to 10 seconds old: one that was closed since, or hangs,
// would only fail what's asked of it, when Chimera can start its own.
func (m *OllamaMonitor) there() bool {
	if !m.Running() {
		return false
	}
	if !m.builtin.allowed() { // nothing would be started in its place
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := m.Client().Version(ctx); err != nil && (ctx.Err() == nil || m.builtin.runs()) { // one that isn't Chimera's may only be slow
		m.check()
	}
	return m.Running()
}

// wake has an Ollama answer for something that needs one now: a chat, a download, a model removed.
// Its error is errOllamaOff where Chimera isn't to start one, and the caller says that in its own
// words; else it's a sentence that says why there's none.
func (m *OllamaMonitor) wake(ctx context.Context) error {
	ollamaWanted()
	if m.there() {
		return nil
	}
	err := m.builtin.want(ctx, false)
	if errors.Is(err, errOllamaOff) && m.builtin.allowed() && m.builtin.anyInstalled() {
		return m.open(30 * time.Second)
	}
	return err
}

// wakeFor is wake for a reply, whose page says meanwhile what it waits for.
func (m *OllamaMonitor) wakeFor(ctx context.Context, say func(string)) error {
	ollamaWanted()
	if m.there() {
		return nil
	}
	if m.builtin.allowed() {
		say("Starting Ollama…")
	}
	return m.wake(ctx)
}

// offWords is an error of wake's in words: none's running, as the caller puts it, or why.
func offWords(err error, off string) string {
	if errors.Is(err, errOllamaOff) {
		return off
	}
	return sentence(err.Error())
}

// openInstalledOllama is startOllama (launch.go); tests stand in their own.
var openInstalledOllama = startOllama

// open opens the installed Ollama and waits for it to answer.
func (m *OllamaMonitor) open(wait time.Duration) error {
	m.opening.Lock()
	defer m.opening.Unlock()
	if m.Running() {
		return nil
	}
	// Opened, it answers at its usual address, or where $OLLAMA_HOST has it: that's no use where Chimera looks for
	// it at another.
	if base := m.Client().Base; m.app.ollamaOverride != "" || !usualOllama(base) && !(m.app.config().OllamaURL == "" && loopbackURL(base) && base == NewOllamaClient("").Base) {
		return fmt.Errorf("Nothing answers at %s. Start Ollama there, or change its address in Settings", base)
	}
	if !m.builtin.anyInstalled() {
		return errOllamaMissing
	}
	m.mu.Lock()
	m.startingTill = time.Now().Add(wait)
	m.state.Status = "starting"
	m.mu.Unlock()
	m.app.notify()
	if err := openInstalledOllama(); err != nil {
		m.mu.Lock()
		m.startingTill = time.Time{}
		m.mu.Unlock()
		m.Kick()
		return err
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		time.Sleep(700 * time.Millisecond)
		m.Kick()
		if m.Running() {
			return nil
		}
	}
	m.mu.Lock()
	m.startingTill = time.Time{}
	m.mu.Unlock()
	m.Kick()
	return errors.New("Ollama didn't start in time. Try opening it yourself, then press Connect again")
}
