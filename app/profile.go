package main

// What this computer can run: usable memory, the largest model that fits
// with room to spare (big models that barely fit spill out of GPU memory and
// time out), how much context each installed model can have here, measured
// speed, and what the computer is best used for.

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	comfortShare = 0.70 // recommended: model + 8K context within 70% of usable memory
	maxShare     = 0.97 // ceiling before Ollama spills layers onto the CPU (slow, and steps time out)
	minCtx       = 2048
)

type DeviceProfile struct {
	UsableGB     float64      `json:"usable_gb"`
	ComfortGB    float64      `json:"comfort_gb"`
	MaxGB        float64      `json:"max_gb"`
	BandwidthGBs float64      `json:"bandwidth_gbs,omitempty"`
	Accel        string       `json:"accel"`
	BestFor      []string     `json:"best_for"`
	Tools        []ToolInfo   `json:"tools"`
	CanTest      bool         `json:"can_test"`          // can safely sandbox library test runs
	CanCheck     bool         `json:"can_check"`         // can sandbox a long task's script to check it (hydra_check.go)
	Plugins      []PluginInfo `json:"plugins,omitempty"` // plugins installed here
}

// gibToGB turns the memory sizes computers report (RAMGB and VRAMGB count
// 2^30 bytes, so a 16 GB card says 16) into the decimal GB that model sizes
// are measured in, as Ollama shows them. Mixing the two made every computer
// look about 7% smaller than it is: 1.2 GB on a 16 GB card.
const gibToGB = float64(1<<30) / 1e9

// separateGPU says whether this computer's GPU is a card with memory of its own
// (an NVIDIA or AMD one): an engine that runs fills it, so the network gets none
// of Ollama's models meanwhile (node.go's gpuHolders) and an engine's start waits
// for the network's steps on Ollama (engines.go's launch). A Mac's GPU shares the
// computer's memory, and a computer without a GPU runs everything on its
// processor: there Ollama's models are lent beside a running engine, as before
// engines could be lent, competing with it for memory.
func (a *App) separateGPU() bool {
	_, accel := usableMemory(a.sysInfo())
	return accel != "Apple GPU" && accel != "CPU only"
}

// usableMemory is how much memory a model can use on this computer, in the
// decimal GB of ModelInfo.SizeGB.
func usableMemory(s SysInfo) (float64, string) {
	if s.OS == "macOS" {
		share := 0.67 // macOS lets the GPU use about two thirds of RAM on smaller Macs...
		if s.RAMGB >= 48 {
			share = 0.75 // ...and about three quarters on bigger ones
		}
		return round1(s.RAMGB * gibToGB * share), "Apple GPU"
	}
	best, accel := 0.0, ""
	for _, g := range s.GPUs {
		n := strings.ToLower(g.Name)
		if g.VRAMGB > best {
			best = g.VRAMGB
			switch {
			case strings.Contains(n, "nvidia") || strings.Contains(n, "geforce") || strings.Contains(n, "rtx") || strings.Contains(n, "quadro"):
				accel = "NVIDIA GPU"
			case strings.Contains(n, "amd") || strings.Contains(n, "radeon"):
				accel = "AMD GPU"
			case strings.Contains(n, "intel") || strings.Contains(n, "arc"):
				accel = "Intel GPU"
			default:
				accel = "GPU"
			}
		}
	}
	if best >= 2 { // integrated GPUs report a sliver of memory; Ollama runs those on the CPU
		return round1(math.Max(0, best*gibToGB-0.5)), accel
	}
	return round1(s.RAMGB * gibToGB * 0.5), "CPU only"
}

// Memory bandwidth decides generation speed. Most specific names first.
var bandwidthTable = []struct {
	match string
	gbs   float64
}{
	{"m4 max|40-core", 546}, {"m4 max", 410}, {"m4 pro", 273}, {"m4", 120},
	{"m3 ultra", 819}, {"m3 max|40-core", 400}, {"m3 max", 300}, {"m3 pro", 150}, {"m3", 100},
	{"m2 ultra", 800}, {"m2 max", 400}, {"m2 pro", 200}, {"m2", 100},
	{"m1 ultra", 800}, {"m1 max", 400}, {"m1 pro", 200}, {"m1", 68},
	{"m5 max", 610}, {"m5 pro", 300}, {"m5", 153},
	{"5090 laptop", 896}, {"5080 laptop", 896}, {"5070 ti laptop", 672}, {"5070 laptop", 384},
	{"4090 laptop", 576}, {"4080 laptop", 432}, {"4070 laptop", 256}, {"4060 laptop", 256}, {"4050 laptop", 192},
	{"3080 ti laptop", 512}, {"3080 laptop", 448}, {"3070 ti laptop", 448}, {"3070 laptop", 448}, {"3060 laptop", 336},
	{"5090", 1792}, {"5080", 960}, {"5070 ti", 896}, {"5070", 672}, {"5060 ti", 448}, {"5060", 448},
	{"4090", 1008}, {"4080 super", 736}, {"4080", 717}, {"4070 ti super", 672}, {"4070 ti", 504}, {"4070 super", 504}, {"4070", 504}, {"4060 ti", 288}, {"4060", 272},
	{"3090 ti", 1008}, {"3090", 936}, {"3080 ti", 912}, {"3080", 760}, {"3070 ti", 608}, {"3070", 448}, {"3060 ti", 448}, {"3060", 360},
	{"7900 xtx", 960}, {"7900 xt", 800}, {"7900 gre", 576}, {"7800 xt", 624}, {"7700 xt", 432}, {"7600", 288},
	{"9070 xt", 640}, {"9070", 640}, {"9060 xt", 320},
	{"6950 xt", 576}, {"6900 xt", 512}, {"6800 xt", 512}, {"6800", 512}, {"6700 xt", 384},
}

func memoryBandwidth(s SysInfo) float64 {
	names := []string{strings.ToLower(s.Chip)}
	for _, g := range s.GPUs {
		names = append(names, strings.ToLower(g.Name))
	}
	joined := strings.Join(names, " | ")
	for _, row := range bandwidthTable {
		parts := strings.Split(row.match, "|")
		ok := true
		for _, p := range parts {
			if !strings.Contains(joined, p) {
				ok = false
				break
			}
		}
		if ok {
			return row.gbs
		}
	}
	return 0
}

// ---------- measured speed ----------

type perfEntry struct {
	TokS       float64   `json:"tok_s"`
	PromptTokS float64   `json:"prompt_tok_s"`
	LoadS      float64   `json:"load_s"`
	Runs       int       `json:"runs"`
	Updated    time.Time `json:"updated"`
	// Test is what came of timing it with Chimera's own page (timing.go), nil until then.
	Test *modelTest `json:"test,omitempty"`
	// Begun is what it's being timed as (modelTest.Of), while that lasts. A computer that froze or crashed in the
	// middle of it leaves this behind.
	Begun string `json:"begun,omitempty"`
}

// begunAs says whether timing it as of was begun and never came to an end.
func (e perfEntry) begunAs(of string) bool { return of != "" && e.Begun == of }

// speed is how many tokens a second it writes here, by what it has done, or by its test alone when that was too short
// for the average.
func (e perfEntry) speed() float64 {
	if e.TokS <= 0 && e.Test != nil {
		return e.Test.TokS
	}
	return e.TokS
}

type PerfStore struct {
	path string
	mu   sync.Mutex
	m    map[string]perfEntry
}

func NewPerfStore(dataDir string) *PerfStore {
	p := &PerfStore{path: filepath.Join(dataDir, "perf.json"), m: map[string]perfEntry{}}
	if b, err := os.ReadFile(p.path); err == nil {
		_ = json.Unmarshal(b, &p.m)
	}
	return p
}

// Record folds one finished generation into the running averages: what the model does by itself. One that others were written
// beside took its share of the computer only, and two versions of a model were told apart by that (hydraModel).
func (p *PerfStore) Record(model string, st ChatStats) {
	if st.EvalCount < 8 || st.EvalDuration <= 0 || st.Circles || st.beside { // (stopped, its tokens are only guessed)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	key := normModel(model)
	e := p.m[key]
	tok := float64(st.EvalCount) / (float64(st.EvalDuration) / 1e9)
	prompt := 0.0
	if st.PromptEvalDuration > 0 && st.PromptEvalCount > 0 {
		prompt = float64(st.PromptEvalCount) / (float64(st.PromptEvalDuration) / 1e9)
	}
	ema := func(old, v float64) float64 {
		if old == 0 || e.Runs == 0 {
			return v
		}
		return old*0.7 + v*0.3
	}
	e.TokS = round1(ema(e.TokS, tok))
	if prompt > 0 {
		e.PromptTokS = round1(ema(e.PromptTokS, prompt))
	}
	if st.LoadDuration > 500e6 {
		e.LoadS = round1(float64(st.LoadDuration) / 1e9)
	}
	e.Runs++
	e.Updated = time.Now()
	if e.Test != nil && e.Test.Fault != "" { // it works after all: it's timed anew
		e.Test = nil
	}
	e.Begun = ""
	p.m[key] = e
	p.saveLocked()
}

// RecordTest keeps what timing a model gave (timing.go). Its speed counts as one more reply's, or as the first when the
// model, its Ollama or the computer isn't what the others were made with.
func (p *PerfStore) RecordTest(model string, t modelTest, st ChatStats) {
	p.mu.Lock()
	key := normModel(model)
	e := p.m[key]
	if e.Test != nil && e.Test.Of != t.Of {
		e = perfEntry{}
	}
	e.Test, e.Updated = &t, time.Now()
	p.m[key] = e
	p.saveLocked()
	p.mu.Unlock()
	if t.Fault == "" {
		p.Record(model, st)
	}
}

// SameUnder says that a model is what it was, under a new digest: a vision file went into it, or came out
// (remakeOllama). What timing it gave goes on counting. On Dec 25 two models bigger than their computer's graphics
// card dropped out of the network over this for two and a half hours, until that computer had rested and timed them.
func (p *PerfStore) SameUnder(model, was, now string) {
	was, now = shortDigest(ModelInfo{Digest: was}), shortDigest(ModelInfo{Digest: now})
	if was == "" || now == "" || was == now {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	key := normModel(model)
	e := p.m[key]
	if e.Test == nil || !strings.HasPrefix(e.Test.Of, was) {
		return
	}
	t := *e.Test
	t.Of = now + strings.TrimPrefix(t.Of, was)
	e.Test = &t
	p.m[key] = e
	p.saveLocked()
}

// RecordLoad keeps how long a model took to be ready: an engine's server, to start
// (engines.go), which the network weighs it by while it isn't running.
func (p *PerfStore) RecordLoad(model string, secs float64) {
	if secs <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	key := normModel(model)
	e := p.m[key]
	e.LoadS = round1(secs)
	e.Updated = time.Now()
	p.m[key] = e
	p.saveLocked()
}

func (p *PerfStore) saveLocked() {
	if b, err := json.MarshalIndent(p.m, "", "  "); err == nil {
		_ = writeFileAtomic(p.path, b)
	}
}

// Begin keeps that a model is about to be timed, before it's loaded, and as what. With "" it's over, however it went.
func (p *PerfStore) Begin(model, of string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := normModel(model)
	e := p.m[key]
	if e.Begun != of {
		e.Begun = of
		p.m[key] = e
		p.saveLocked()
	}
}

func (p *PerfStore) Get(model string) perfEntry {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.m[normModel(model)]
}

// ---------- putting it together ----------

// overheadGB is Ollama's compute buffers on top of the weights and KV cache.
func overheadGB(sizeGB float64) float64 { return 0.3 + 0.02*sizeGB }

func pow2Floor(n int) int {
	if n < 1 {
		return 0
	}
	p := 1
	for p*2 <= n {
		p *= 2
	}
	return p
}

// fitModel works out the context limit and fit for a model on this computer.
func fitModel(m ModelInfo, usableGB float64) (ctxMax int, fits string) {
	size := m.SizeGB()
	kv := kvBytes(m)
	room := usableGB*maxShare - size - overheadGB(size)
	need8k := needGB(m)
	switch {
	case need8k <= usableGB*comfortShare:
		fits = "comfortable"
	case need8k <= usableGB*maxShare:
		fits = "tight"
	default:
		fits = "too_big"
	}
	if room <= 0 {
		return 0, "too_big"
	}
	tokens := int(room * 1e9 / kv)
	if m.Context > 0 && tokens > m.Context {
		tokens = m.Context
	}
	ctxMax = pow2Floor(tokens)
	if ctxMax < minCtx {
		return 0, "too_big"
	}
	return ctxMax, fits
}

// kvBytes is the KV cache per token of context, estimated when unknown. Ollama makes one for each of the answers it gives
// at once (ModelInfo.Places), as long as the window, as it loads the model; on MLX they only grow with what's in them.
func kvBytes(m ModelInfo) float64 {
	places := float64(max(1, m.Places))
	if m.mlx {
		places = 1
	}
	if m.KV > 0 {
		return float64(m.KV) * places
	}
	return kvGuessBytes(m.ParamsB) * places
}

// needGB is the memory a model takes with an 8K context.
func needGB(m ModelInfo) float64 {
	size := m.SizeGB()
	return size + overheadGB(size) + kvBytes(m)*8192/1e9
}

// estTokS guesses generation speed from memory bandwidth: each token reads
// the active weights once. Mixture-of-experts models also read attention,
// shared layers and routing, so they get less of a boost than their active
// share suggests.
func estTokS(sizeGB, activeFrac, bandwidth float64) float64 {
	if bandwidth <= 0 || sizeGB <= 0 {
		return 0
	}
	if activeFrac <= 0 || activeFrac >= 1 {
		activeFrac = 1
	} else {
		activeFrac = math.Min(1, activeFrac+0.1)
	}
	return round1(bandwidth * 0.6 / (sizeGB * activeFrac))
}

// annotate fills in context limits, fit and speed for this computer's models.
func (a *App) annotate(models []ModelInfo) []ModelInfo {
	var at ollamaStart
	if a.ollama != nil {
		at = a.ollama.places.now()
	}
	return a.annotateWith(models, at.gives)
}

// annotateWith is annotate as it would be if Ollama gave so many answers at once (places, for a model on MLX or not).
func (a *App) annotateWith(models []ModelInfo, places func(mlx bool) int) []ModelInfo {
	sys, cfg := a.sysInfo(), a.config()
	usable, _ := usableMemory(sys)
	bw := memoryBandwidth(sys)
	away := ""
	if a.ollama != nil {
		away = ollamaAway(a.ollama.Client().Base)
	}
	out := make([]ModelInfo, len(models))
	for i, m := range models {
		m.Away = away
		if m.Places = 0; m.CanChat() && m.Remote == "" && away == "" {
			m.Places = places(m.mlx)
		}
		m.CtxMax, m.Fits = fitModel(m, usable)
		m.CtxRoomy = roomyCtx(m, usable, m.CtxMax)
		m.NeedGB = round1(needGB(m))
		p := a.perf.Get(m.Name)
		m.TokS, m.StartSecs = p.speed(), p.LoadS
		t := p.Test.fits(m)
		if t != nil {
			m.ReadS, m.Missed, m.Slip = t.ReadS, t.Missed, t.Said
			if t.Tries > 1 {
				m.Fault = t.Fault
			}
		}
		m.spill(sys, t)
		if m.Spill != "" && p.Begun != "" && strings.HasPrefix(p.Begun, shortDigest(m)) && a.timing.Now() != m.Name {
			m.Fault = timingBroke
		}
		m.OverLimit = overLendLimit(cfg, sys, m)
		if m.Remote == "" { // nothing of one that runs elsewhere is read from this computer's memory
			m.EstTokS = estTokS(m.SizeGB(), m.ActiveFrac, bw)
		}
		out[i] = m
	}
	return out
}

func (a *App) profile() DeviceProfile {
	sys := a.sysInfo()
	usable, accel := usableMemory(sys)
	p := DeviceProfile{
		UsableGB:     usable,
		ComfortGB:    round1(usable * comfortShare),
		MaxGB:        round1(usable * maxShare),
		BandwidthGBs: memoryBandwidth(sys),
		Accel:        accel,
		Tools:        a.tools.List(),
		CanTest:      canSandbox(),
		CanCheck:     checkSandboxOK(),
		Plugins:      a.tools.PluginInfos(),
	}
	if sys.OS == "" {
		p.Accel = "Checking…"
	}
	models := a.annotate(a.ollama.State().Models)
	p.BestFor = bestFor(p, models)
	return p
}

func bestFor(p DeviceProfile, models []ModelInfo) []string {
	var out []string
	switch {
	case p.ComfortGB >= 40:
		out = append(out, "Big models")
	case p.ComfortGB >= 14:
		out = append(out, "Mid-size models")
	case p.ComfortGB > 0:
		out = append(out, "Small models")
	}
	longest, fastest := 0, 0.0
	for _, m := range models {
		if !m.ForChat() || !autoPick(m) || m.Fits == "too_big" {
			continue
		}
		if m.CtxMax > longest {
			longest = m.CtxMax
		}
		if s := m.Speed(); s > fastest {
			fastest = s
		}
	}
	if longest >= 65536 {
		out = append(out, "Long context")
	}
	if fastest >= 60 {
		out = append(out, "Fast replies")
	}
	for _, t := range p.Tools {
		if t.Have && t.Lendable && t.Label != "" {
			out = append(out, t.Label)
		}
	}
	return out
}
