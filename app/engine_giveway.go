package main

// An engine that only other computers' work has used gives way (Dec 21 2026, after a second look at
// the overnight orchestration test). On a computer whose GPU is a card of its own one engine fills
// the card, so while one was up nothing else there was lent: none of Ollama's models, no other
// engine, no Head that needs the GPU, until it had sat idle for idle_minutes (20). FX4 sat like that
// through both rounds of model-making that night, its Flash Next still up from a job long over and
// its picture and 3D Heads off the network.
//
// So one that's up only for other computers' steps has the card while it works, and gives it up,
// once idle, to whatever needs it next: another engine, a step on Ollama, a Head. One that this
// computer uses itself (a chat here, now or in the last engineKeep; its Start button; someone
// typing to it) keeps the card as before. So does a server started outside Chimera, which isn't
// Chimera's to stop, and a cable pair, which takes most of a minute to start on two computers.
//
// A Mac's GPU shares the computer's memory, so an engine there stays up beside other work that has
// room, and gives way, once idle, to work that hasn't (Dec 22 2026: on FX1, 24 GB, the Qwen4 a job
// had just used held most of its memory; its picture Head wouldn't load beside it, and its 3D Head
// was killed after a minute and a half). There only one that another computer's step used last
// stops: a chat's own would have to read the chat again.
//
// The engine someone here picks next wins over all that (inItsWay, Dec 22 2026): one a chat had used
// kept its memory for its idle minutes, so the next one picked failed on InferSSD's device lock, or,
// being llama.cpp's, loaded beside it until the Mac swapped. A model in Ollama that's picked next does so
// too (roomForOllama, Dec 23 2026): Ollama loads it whatever else is up.
//
// One that's still starting counts as at work, and what it has yet to take of the memory isn't free; nor is
// what InferSSD's cache takes as it writes, up to half of the memory. One that began in the same moment is
// looked at once more before the next begins (startWith). Another computer's step for one of Chimera's own
// big models goes back when there's no room for it beside what's used here (makeWay).

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// engineKeep is how long after this computer last used an engine itself it keeps the GPU. A
// variable, for tests.
var engineKeep = 5 * time.Minute

// headRoom is the memory a Head that makes pictures or 3D models wants free where the GPU shares the
// computer's: what Z-Image takes uncompressed, and more than Hunyuan3D does.
const headRoom int64 = 36 << 30

// use counts a request to e as it begins, leave as it ends: lent, a step for another computer.
func (e *engine) use(lent bool) {
	e.busy++
	if lent {
		e.lent++
	}
	e.usedNow(lent)
}

func (e *engine) leave(lent bool) {
	e.busy--
	if lent {
		e.lent--
	}
	e.usedNow(lent)
}

func (e *engine) usedNow(lent bool) {
	e.lastUsed = time.Now()
	if lent {
		e.lentAt = e.lastUsed
	} else {
		e.hereAt = e.lastUsed
	}
}

// keepsGPU says whether e keeps this computer's GPU for its own use (with m.mu held).
func (e *engine) keepsGPU() bool {
	return e.external || e.typed || e.spec.Pair != nil || e.busy > e.lent || !e.hereAt.IsZero() && time.Since(e.hereAt) < engineKeep
}

// idle says whether e's server is up with nothing using it (with m.mu held).
func (e *engine) idle() bool { return e.status == "ready" && e.starting == nil && e.busy == 0 }

// GivesWay says whether engine id gives up this computer's GPU to other work for the network: now,
// idle, or, when working says to count that, once the step it's on is done.
func (m *EngineManager) GivesWay(id string, working bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.getLocked(id)
	return ok && !e.keepsGPU() && (working || e.idle())
}

// idleLeft are the engines other than id that are idle and may stop for other work: any that
// doesn't keep the GPU (any), or only those that other computers used last.
func (m *EngineManager) idleLeft(id string, any bool) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for oid, o := range m.engines {
		if oid != id && o.idle() && !o.keepsGPU() && (any || o.lentAt.After(o.hereAt)) {
			out = append(out, oid)
		}
	}
	sort.Strings(out)
	return out
}

// stopLeft stops such an engine, if it's still idle and nobody here has turned to it since.
func (m *EngineManager) stopLeft(id string) {
	m.mu.Lock()
	e, ok := m.getLocked(id)
	stop := ok && e.idle() && !e.keepsGPU()
	m.mu.Unlock()
	if !stop {
		return
	}
	log.Printf("engines: %s was idle after another computer's step; it stops for other work", id)
	m.stopExcept(id, keepAll) // nothing uses it: there's no reply to end
}

// inItsWay are the engines up here that engine id, picked for a chat of this computer's own, can't start
// beside: those that are idle, to be stopped, and those at work or starting, to be waited for. A graphics card of its
// own holds one engine; InferSSD's share a device lock; else it's a matter of memory. None while id is up
// already, nor for what was started outside Chimera, which isn't Chimera's to stop.
func (m *EngineManager) inItsWay(id string) (idle, busy []string) {
	m.mu.Lock()
	e, ok := m.getLocked(id)
	if !ok || e.status == "ready" || e.starting != nil {
		m.mu.Unlock()
		return nil, nil
	}
	spec, atWork, coming, groups, others := e.spec, map[string]bool{}, map[string]bool{}, map[string]int{}, []EngineSpec{}
	for oid, o := range m.engines {
		switch {
		case oid == id || o.external:
			continue
		case o.status == "ready" && o.starting == nil:
			atWork[oid] = o.busy > 0
		case o.starting != nil && !o.callingOff:
			atWork[oid], coming[oid] = true, true
		default:
			continue
		}
		if others = append(others, o.spec); o.cmd != nil && o.cmd.Process != nil {
			groups[oid] = o.cmd.Process.Pid
		}
	}
	m.mu.Unlock()
	if len(others) == 0 {
		return nil, nil
	}
	room := !m.app.separateGPU()
	if need := m.app.engineWants(spec); room && need > 0 {
		free, known := freeBesideEngineNow()
		for _, o := range others { // what one that's starting has yet to take isn't free, nor what InferSSD's cache takes as it writes
			if coming[o.ID] || isInferSSD(o) {
				free -= max(0, m.app.engineWants(o)-engineHolds(o, groups[o.ID]))
			}
		}
		room, _ = roomBeside(need, free, known)
	}
	for _, o := range others {
		switch {
		case room && !shareLock(spec, o):
		case atWork[o.ID]:
			busy = append(busy, o.ID)
		default:
			idle = append(idle, o.ID)
		}
	}
	sort.Strings(idle)
	sort.Strings(busy)
	return idle, busy
}

// shareLock says whether two engines can't be up at once however much memory there is: InferSSD runs one
// model at a time from one folder of its own. Each big model of Chimera's own has a folder to itself.
func shareLock(a, b EngineSpec) bool {
	return isInferSSD(a) && isInferSSD(b) && a.SSD == nil && b.SSD == nil
}

// isInferSSD says whether an engine is run by InferSSD, by its command's name (its launchers here are
// inferssd-metal, inferssd-vision and the like).
func isInferSSD(s EngineSpec) bool {
	return len(s.Command) > 0 && strings.HasPrefix(filepath.Base(s.Command[0]), "inferssd")
}

// engineWants is about how much memory an engine wants here: its model's files, or, for one that InferSSD
// reads from its drive as it goes, half of this computer's memory at most (0: not known).
func (a *App) engineWants(s EngineSpec) int64 {
	p, _ := s.modelPath()
	if p == "" {
		return 0
	}
	_, size, err := modelFiles(p)
	if err != nil {
		return 0
	}
	a.sysMu.Lock()
	half := int64(a.sys.RAMGB * (1 << 30) / 2)
	a.sysMu.Unlock()
	if isInferSSD(s) && half > 0 {
		size = min(size, half)
	}
	return size
}

// engineHolds is how much of the memory an engine has taken by now, as far as that can be told (on a Mac): what the
// programs in its server's process group hold, or, for one of Chimera's own big models, all of its run's. A variable,
// for tests.
var engineHolds = func(s EngineSpec, group int) (n int64) {
	if group > 0 {
		n = groupHolds(group)
	}
	if s.SSD != nil {
		n = max(n, s.SSD.p.holds(s.SSD.id))
	}
	return n
}

// stopIdle stops engine id if it's still idle, for the one someone here picked.
func (m *EngineManager) stopIdle(id, next string) {
	m.mu.Lock()
	e, ok := m.getLocked(id)
	stop := ok && e.idle()
	m.mu.Unlock()
	if !stop {
		return
	}
	log.Printf("engines: %s is idle and has no room beside it for %s, picked here; it stops", id, next)
	m.stopExcept(id, keepAll)
}

// roomForOllama stops the engines that are up and idle when a model in Ollama that someone here picked, and that isn't
// loaded yet, has no room beside them. say is told. On a graphics card of its own they keep the card (keepsGPU) or have
// given it up by now (StopAllTyped).
func (m *EngineManager) roomForOllama(ctx context.Context, model string, say func(string)) {
	if m == nil || m.app.separateGPU() {
		return
	}
	x, ok := m.app.ollamaModel(model)
	if !ok || x.Loaded {
		return
	}
	var ids []string
	m.mu.Lock()
	for id, e := range m.engines {
		if e.idle() && !e.external {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	if len(ids) == 0 {
		return
	}
	if free, known := freeMemoryNow(); !known || free >= roomFor(x.SizeBytes) {
		return
	}
	sort.Strings(ids)
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if m.inUse(id) { // by another program (engine_busy.go)
			continue
		}
		if say != nil {
			say(fmt.Sprintf("Stopping %s, which is idle, so %s has room…", m.Name(id), x.Name))
		}
		m.stopIdle(id, x.Name)
	}
}

// GiveWay stops the engines that are up, idle and not kept for this computer's own use, for other
// work that needs its GPU: a step on Ollama, or a Head. say is told. It comes back once they've
// stopped (ctx ends the wait; a stop under way goes on by itself). A card of its own (separateGPU)
// is given up to any such work; memory the GPU shares only to work that wants more of it (need,
// in bytes; 0: none) than is free.
func (m *EngineManager) GiveWay(ctx context.Context, need int64, say func(string)) {
	if m == nil {
		return
	}
	m.app.comfy.GiveWay(ctx, need, say) // Chimera's own ComfyUI, up and idle, goes first: it's back in seconds (comfy.go)
	card, what := m.app.separateGPU(), "the GPU"
	if !card && need <= 0 {
		return
	}
	ids := m.idleLeft("", card)
	if !card {
		what = "its memory"
		if len(ids) > 0 {
			if free, known := freeMemoryNow(); known && free >= need {
				ids = nil // there's room beside it
			}
		}
	}
	if len(ids) == 0 && m.windingDown("") == "" {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, id := range ids {
			if say != nil {
				say(fmt.Sprintf("Stopping %s, which is idle, to free %s…", m.Name(id), what))
			}
			m.stopLeft(id)
		}
	}()
	select {
	case <-done:
	case <-ctx.Done():
		return
	}
	m.waitStopped(ctx, say)
}

// waitStopped waits for any engine that's still stopping, for stopAllWait at most.
func (m *EngineManager) waitStopped(ctx context.Context, say func(string)) {
	told := ""
	for end := time.Now().Add(stopAllWait); time.Now().Before(end); {
		name := m.windingDown("")
		if name == "" {
			return
		}
		if say != nil && name != told {
			say("Waiting for " + name + " to stop…")
			told = name
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// gpuKeepers is the engines that have this computer's GPU and don't give it up for the network's
// other work. working says to count one at work on another computer's step too: no Head is offered
// behind it, nor, where more than one step runs at a time, a model beside it.
func (n *Node) gpuKeepers(working bool) []EngineSpec {
	var out []EngineSpec
	for _, s := range n.gpuHolders() {
		if !n.app.engines.GivesWay(s.ID, !working) {
			out = append(out, s)
		}
	}
	return out
}

// modelKeepers is gpuKeepers for the models this computer lends.
func (n *Node) modelKeepers() []EngineSpec { return n.gpuKeepers(n.app.config().MaxSlots > 1) }

// keptFrom is the engine that keeps this computer's GPU from engine id ("" when none does): not
// another version of its own model, which it takes turns with (engine_ladder.go).
func (n *Node) keptFrom(id string) string {
	spec, ok := n.app.engines.Spec(id)
	if !ok {
		return ""
	}
	for _, s := range n.modelKeepers() {
		if s.ID != id && familyKey(s) != familyKey(spec) {
			return s.Name
		}
	}
	return ""
}
