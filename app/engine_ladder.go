package main

// Window ladders: the user's "auto context adapter that swaps over the chats context once a
// window gets close to its limit so that chats can remain fast but also have the largest
// possible context windows" (Dec 16 2026). FX1 runs Qwen 4 35B-A3B as two engines from one
// model file: "8K-96K, fast" (MTP on, about 84 tokens a second for code) and "128K" (MTP off,
// about 50), and only one fits in its memory at a time. Picking between them was the person's
// job, and a reply that outgrew its window stopped or had its rounds cut down.
//
// Now the versions of one model are one ladder, smallest window first: each engine's window as
// it's set (engines.json's "context", or the Context slider), then its "max_context", the most
// it may hold on this computer. Before each request of a reply, its first and every one after a
// tool round or a pick-up, Chimera checks that the window has room for the request: what the
// chat takes plus room to think and answer (growRoom). When it hasn't, it goes up the ladder:
// the engine starts again with its max_context, or the chat moves to the next version, with all
// it holds (Chimera's note, its tools, its pictures and this reply's rounds so far), and the reply
// goes on there. The new server reads the whole chat once (about 600 tokens a second on FX1), so
// within an engine the ladder goes from its window straight to its max_context: each restart
// costs a read. Rounds are made smaller (engine_compact.go) only at the ladder's top.
//
// A chat starts each reply on the fastest version that holds it, so a short chat goes back to
// the fast one. A version that's running with a window that holds the request is used as it is.
// The versions take turns: one of them is up at a time, and it's stopped for another, or started
// again, only when no other reply is on it (engine_places.go). Engines are versions of one model
// when engines.json gives them the same "family", or, with none given, when they load the same
// model file. Nothing here is particular to one computer: each reads its own engines.json, and an
// engine lent to the network offers it the window at the top of its lent ladder, so another
// computer's long chat is sent to it and moves up there (Lent, node.go).

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// rung is a window a chat can have: an engine, and the window its server runs with.
type rung struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Window int    `json:"window"`
}

// topWindow is the most the engine may hold here: its max_context, or its window when that's bigger.
func (s EngineSpec) topWindow() int { return max(s.context(), s.MaxContext) }

// familyKey says which model an engine runs, for its ladder: engines.json's "family", else its
// model file ("" for an engine whose command names its model itself: it's a ladder of its own).
// A cable pair (cable_pair.go) is a ladder of its own too, even when an engine here loads the same
// file: it takes a second computer's memory, so a chat goes on it only when the person picks it.
func familyKey(s EngineSpec) string {
	if s.Pair != nil {
		return ""
	}
	if f := strings.TrimSpace(s.Family); f != "" {
		return "family:" + strings.ToLower(f)
	}
	if len(s.ModelPaths) > 0 && s.ModelPaths[0] != "" {
		return "file:" + filepath.Clean(s.ModelPaths[0])
	}
	return ""
}

// ladderLocked is the windows a chat on engine id can have, smallest first (with m.mu held): for
// each version of its model, its window as set, then its max_context; versions with a smaller
// largest window first (they're the faster ones), each rung bigger than the one before. For a
// step from another computer (lent), only the versions engines.json lends. One rung: id's own
// window, which it keeps.
func (m *EngineManager) ladderLocked(id string, lent bool) []rung {
	vers := m.versionsLocked(id, lent)
	limit := 0 // the slider: how far a chat on the model may grow (EngineSpec.Limit)
	for _, s := range vers {
		if s.Limit > 0 && (limit == 0 || s.Limit < limit) {
			limit = s.Limit
		}
	}
	return limitLadder(fullLadder(vers), vers, limit)
}

// fullLadder is the rungs of a model's versions (versionsLocked's order), as far as they go.
func fullLadder(vers []EngineSpec) []rung {
	var out []rung
	for _, s := range vers {
		for _, w := range []int{s.context(), s.topWindow()} {
			if len(out) == 0 || w > out[len(out)-1].Window {
				out = append(out, rung{ID: s.ID, Name: s.Name, Window: w})
			}
		}
	}
	return out
}

// limitLadder is a ladder that goes no further than limit (the Context slider set down): its rungs
// below it, then limit itself on the fastest version that holds it, where a chat is compacted.
// 0, or one at the top or past it: the whole ladder. A chat starts on the first rung, so a limit
// under it is the first rung: below, Chimera's note and tools alone could leave no room.
func limitLadder(lad []rung, vers []EngineSpec, limit int) []rung {
	if limit <= 0 || len(lad) == 0 || limit >= lad[len(lad)-1].Window {
		return lad
	}
	limit = max(limit, lad[0].Window)
	var out []rung
	for _, r := range lad {
		if r.Window < limit {
			out = append(out, r)
		}
	}
	for _, s := range vers {
		if s.topWindow() >= limit {
			return append(out, rung{ID: s.ID, Name: s.Name, Window: limit})
		}
	}
	return out
}

// ladderTopLocked is the most engine id's model holds here (with m.mu held): the top of its
// ladder before the slider limits it, which is as far as the slider goes.
func (m *EngineManager) ladderTopLocked(id string) int {
	if lad := fullLadder(m.versionsLocked(id, false)); len(lad) > 0 {
		return lad[len(lad)-1].Window
	}
	return 0
}

// versionsLocked is engine id and the other versions of its model (with m.mu held), the one with
// the smaller largest window first; for a step from another computer (lent), only those lent, and
// one lent only when someone picks it by name (the Shared switch) only beside one that is too: a
// step that named nobody mustn't move up onto it.
func (m *EngineManager) versionsLocked(id string, lent bool) []EngineSpec {
	var self *EngineSpec
	for i := range m.specs {
		if m.specs[i].ID == id {
			self = &m.specs[i]
		}
	}
	if self == nil {
		return nil
	}
	key := familyKey(*self)
	var vers []EngineSpec
	for _, s := range m.specs {
		if s.ID == id || key != "" && familyKey(s) == key && (!lent || s.Lend && (!s.ByNameOnly || self.ByNameOnly)) {
			vers = append(vers, m.keptLocked(s))
		}
	}
	sort.SliceStable(vers, func(i, j int) bool { return vers[i].topWindow() < vers[j].topWindow() })
	return vers
}

// ladderName is what the versions of one model are called together, as the model picker's one
// entry for them: engines.json's "family" as written, else what their names begin with ("Qwen 4
// 35B-A3B" for "Qwen 4 35B-A3B (8K–96K, fast)" and "Qwen 4 35B-A3B (128K)"), else the first's name.
// writerName is what a status calls engine id's model (Auto compact: "… is summarizing the context"):
// its versions' shared name as the model picker shows it, or its own name.
func (m *EngineManager) writerName(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if vers := m.versionsLocked(id, false); len(vers) > 1 {
		if n := ladderName(vers); n != "" {
			return n
		}
	}
	if e, ok := m.getLocked(id); ok {
		return e.spec.Name
	}
	return id
}

func ladderName(vers []EngineSpec) string {
	if len(vers) == 0 {
		return ""
	}
	if f := strings.TrimSpace(vers[0].Family); f != "" {
		return f
	}
	common := []rune(vers[0].Name)
	for _, s := range vers[1:] {
		r := []rune(s.Name)
		n := 0
		for n < len(common) && n < len(r) && common[n] == r[n] {
			n++
		}
		common = common[:n]
	}
	name := strings.TrimRight(string(common), " ([{-–—,:;/")
	if len([]rune(name)) < 3 {
		return vers[0].Name
	}
	return name
}

// topWindow is the biggest window a reply of a model here may have, in tokens (0: it isn't known).
func (m *EngineManager) topWindow(id string) int {
	spec, ok := m.Spec(id)
	if !ok {
		return 0
	}
	top := spec.context()
	if lad := m.ladder(id, false); len(lad) > 0 {
		top = max(top, lad[len(lad)-1].Window)
	}
	return top
}

// ladder is ladderLocked, taking the lock.
func (m *EngineManager) ladder(id string, lent bool) []rung {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	return m.ladderLocked(id, lent)
}

// fitLocked is the rung for a request that needs need tokens of window (with m.mu held): the
// first that holds it (the fastest version, then its smaller window), else the top. A version
// whose server runs with a window that holds it is used at that window, bigger or not: starting
// it again would only read the chat again. Its window counts only when it's the one it's set to,
// or one a chat grew it to (engine.grown): one left from before the Context slider moved starts
// again with the slider's. A server started outside Chimera keeps the window it has.
func (m *EngineManager) fitLocked(lad []rung, need int) rung {
	if len(lad) == 0 {
		return rung{}
	}
	top := lad[len(lad)-1]
	for _, r := range lad {
		if r.Window < need {
			continue
		}
		// Not past the top: with the slider set down, a window grown before it moved starts again.
		if w := m.runningWindowLocked(r.ID); w >= need && w <= top.Window {
			return rung{ID: r.ID, Name: r.Name, Window: w}
		}
		return r
	}
	return top
}

// fit is fitLocked, taking the lock.
func (m *EngineManager) fit(lad []rung, need int) rung {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fitLocked(lad, need)
}

// fitHere is fit for a reply that's under way on engine id: it stays there while that's up with a window that holds the request.
// Its chat is read there, and an answer that others left no room for has all of that window by itself.
func (m *EngineManager) fitHere(lad []rung, id string, need int) rung {
	m.mu.Lock()
	defer m.mu.Unlock()
	if w := m.runningWindowLocked(id); w >= need && w <= lad[len(lad)-1].Window {
		return rung{ID: id, Name: m.engines[id].spec.Name, Window: w}
	}
	return m.fitLocked(lad, need)
}

// fitOwn is that for something that's asked of engine id itself, though another version of its model would do as well.
func (m *EngineManager) fitOwn(lad []rung, id string, need int) rung {
	own := rung{ID: id}
	if len(lad) == 0 {
		return own
	}
	if r := m.fitHere(lad, id, need); r.ID == id {
		return r
	}
	for _, r := range lad {
		if r.ID == id && own.Window < need {
			own = r
		}
	}
	return own
}

// runningWindowLocked is the window engine id's server is running with, when the ladder may
// use it as it is (fitLocked); 0 when it isn't running, or is to start again.
func (m *EngineManager) runningWindowLocked(id string) int {
	e, ok := m.engines[id]
	if !ok || e.status != "ready" || e.callingOff {
		return 0
	}
	if e.external {
		if w := e.gives(); w > 0 {
			return w
		}
		return e.spec.context()
	}
	if e.cmd == nil || e.ctx == 0 {
		return 0
	}
	if s := m.keptLocked(e.spec); e.ctx == s.context() || e.grown && e.ctx <= s.topWindow() {
		return e.ctx
	}
	return 0
}

// stopOthers stops the other versions of engine id's model that are up: they run one at a time,
// and the reply that asks holds their turn, so none is in use. A server started outside Chimera is
// left as it is: it isn't Chimera's to stop.
func (m *EngineManager) stopOthers(id string, status func(string)) {
	m.mu.Lock()
	var key, name string
	for _, s := range m.specs {
		if s.ID == id {
			key, name = familyKey(s), s.Name
		}
	}
	var up []string
	names := map[string]string{}
	if key != "" {
		for oid, o := range m.engines {
			if oid != id && familyKey(o.spec) == key && !o.external &&
				(o.cmd != nil || o.starting != nil || o.status == "starting" || o.status == "ready" || o.status == "stopping") {
				up = append(up, oid)
				names[oid] = o.spec.Name
			}
		}
	}
	m.mu.Unlock()
	sort.Strings(up)
	for _, oid := range up {
		if status != nil {
			status(fmt.Sprintf("Stopping %s, so %s can start: they're one model, and run one at a time…", names[oid], name))
		}
		m.stopExcept(oid, keepAll)
	}
}

// growRoom is the room a request should have in the window before it goes, for the model's
// thinking and its answer or next tool call: more for deeper thinking (on High and Max thinking
// alone can take tens of thousands of tokens, the composer warns); an engine that doesn't think
// on request, 8K. A step from another computer (maxTokens: its asker's longest reply) needs no
// more than that reply. The page's ladderFit (app.js) works it out the same way.
func growRoom(s EngineSpec, level string, maxTokens int) int {
	room := 8192
	if len(s.Thinking) > 0 {
		if level == "" {
			level = s.DefaultThinking
		}
		switch level {
		case "off":
			room = 4096
		case "minimal", "low":
			room = 8192
		case "xhigh", "max":
			room = 32768
		default: // medium, high
			room = 16384
		}
	}
	if maxTokens > 0 && maxTokens+512 < room {
		room = maxTokens + 512
	}
	return room
}

// reserveRoom is growRoom held to a quarter of top, the most the model holds here (4,096 at the
// least): on a small window Chimera's note and tools can leave less than that room even in a new
// chat (a 16K engine on Low, Dec 20 2026), where no move or summary would make more. The page's
// reserveRoom (app.js) works it out the same way.
func reserveRoom(s EngineSpec, level string, maxTokens, top int) int {
	return min(growRoom(s, level, maxTokens), max(top/4, 4096))
}

// SameModel says whether engines a and b are versions of one model (one ladder): a chat keeps
// what it started with (its note, tools and sight) and its replies' rounds as it moves between them.
func (m *EngineManager) SameModel(a, b string) bool {
	if a == b {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	var ka, kb string
	for _, s := range m.specs {
		switch s.ID {
		case a:
			ka = familyKey(s)
		case b:
			kb = familyKey(s)
		}
	}
	return ka != "" && ka == kb
}

// FamilyOf is the model engine id runs, as its ladder knows it ("" for none, or no such engine).
func (m *EngineManager) FamilyOf(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	for _, s := range m.specs {
		if s.ID == id {
			return familyKey(s)
		}
	}
	return ""
}

// ModelNames is the names of engine id and the other versions of its model: a chat's replies from
// any of them are its own work (keepsReplyWork).
func (m *EngineManager) ModelNames(id string) []string {
	if name, ok := ollamaEngineModel(id); ok {
		return []string{name}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	var key string
	for _, s := range m.specs {
		if s.ID == id {
			key = familyKey(s)
		}
	}
	var out []string
	for _, s := range m.specs {
		if s.ID == id || key != "" && familyKey(s) == key {
			out = append(out, s.Name)
		}
	}
	if len(out) == 0 {
		out = []string{id}
	}
	return out
}

// busyName is the version of engine id's model that has another reply under way, for "waiting for
// it" ("" when none does): id's own when it's that one, or none is.
func (m *EngineManager) busyName(id, name string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.engines[id]; ok && e.busy > 1 { // this reply counts as one
		return name
	}
	for _, r := range m.ladderLocked(id, false) {
		if e, ok := m.engines[r.ID]; ok && r.ID != id && e.busy > 0 {
			return e.spec.Name
		}
	}
	return name
}

// ladderMove is a step a reply took on its ladder: where it went, the window it had there, about
// what the chat took then, and whether it was the same engine started again (same) or, as the
// reply began, a faster version that holds the chat (down).
type ladderMove struct {
	from, to      string // the engines' names
	window, holds int
	same, down    bool
}

// ladderNote is the reply's note when it moved on its ladder: what Chimera did, and why the reply
// waited (a new server reads the whole chat once).
func ladderNote(moves []ladderMove) string {
	var parts []string
	reads := false
	for _, mv := range moves {
		switch {
		case mv.down:
			parts = append(parts, fmt.Sprintf("wrote this reply with %s, a faster version of the model that holds this chat (about %s tokens)", mv.to, fmtNum(mv.holds)))
		case mv.same:
			parts = append(parts, fmt.Sprintf("started %s again with a %s-token window when the chat took about %s tokens", mv.to, fmtK(mv.window), fmtNum(mv.holds)))
			reads = true
		default:
			parts = append(parts, fmt.Sprintf("moved the chat to %s, with a %s-token window, when it took about %s tokens", mv.to, fmtK(mv.window), fmtNum(mv.holds)))
			reads = true
		}
	}
	out := "Chimera " + strings.Join(parts, ", then ") + "."
	if reads {
		out += " The chat went with everything it held, and the server read it all once each time."
	}
	return out
}

// roomLineGrows is roomLine for a reply whose window grows as the chat needs (its ladder): the
// window it has now, the most it can grow to, and how long the reply may be.
func roomLineGrows(prompt, window, top, maxTok int) string {
	return fmt.Sprintf("[Chimera: this chat now takes about %s of your %s-token window, which grows as the chat needs, up to %s tokens. This reply can use up to %s tokens, thinking included; it's cut off after that.]",
		fmtNum((prompt+50)/100*100), fmtNum(window), fmtNum(top), fmtNum(maxTok))
}
