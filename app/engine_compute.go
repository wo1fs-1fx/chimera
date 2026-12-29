package main

// An engine whose graphics chip has no room to compute (Dec 25 2026). FX2's Qwen 4 was making a scene, and between two of its
// replies the network handed FX2 one small question for Hydra 1.0. Its 3 GB were loaded beside the engine, since macOS
// called enough memory free, and stayed for their usual quarter of an hour. A Mac lets its GPU have two thirds to three
// quarters of the memory, whatever else is free, and an engine's own files count as free there: the engine's next reply
// ended with "Compute error". So did every one after it, for the next half hour, long after Hydra had gone: llama.cpp's Metal
// part does nothing more once a computation has failed ("backend is in error state from a previous command buffer failure
// - recreate the backend to recover"), and only a new server helps.
//
// So a model in Ollama that has to be loaded beside an engine for another computer's step goes again with that step
// (stepKeep), and an engine that breaks off like that has what sits idle beside it let go and its server started anew: at
// once, and then it's asked once more, when it hadn't begun to write (ask), else at its next reply (engine.stuck).

import (
	"context"
	"errors"
	"log"
	"regexp"
	"strings"
	"time"
)

// noRoomToComputeRe is what a server says when its graphics chip had no room for the work: llama.cpp's and InferSSD's
// "Compute error.", and Metal's, CUDA's and Vulkan's own words.
var noRoomToComputeRe = regexp.MustCompile(`(?i)\bcompute error\b|\bout ?of ?(device ?|gpu ?|video ?)?memory\b|\binsufficient memory\b|failed to allocate|ErrorOutOfMemory|ErrorOutOfDeviceMemory`)

// stepKeep is how long this computer's Ollama keeps the model of another computer's step: its usual quarter of an hour;
// what the step asks for when the model was loaded for it alone; and, on a computer whose GPU shares its memory, no longer
// than the step while an engine is up.
func (n *Node) stepKeep(a *Assignment) string {
	const usual = "15m"
	beside := a.KeepAlive == "" && !n.app.separateGPU() && n.app.engines.AnyRunning()
	switch {
	case a.KeepAlive == "" && !beside, n.app.ollamaHas(a.Model):
		return usual
	case beside:
		return "0s"
	}
	return a.KeepAlive
}

// windowFullRe is what llama.cpp's server says to all it's writing for when the window they share has no room for another token. It
// tries with half as many of them at a time first, and one that drafts (MTP) stumbles over that: the second words.
var windowFullRe = regexp.MustCompile(`(?i)context size has been exceeded|speculative batch index \S+ is not inside`)

// ask has an engine's server answer. One whose graphics chip had no room to compute, and that hadn't begun to write, is
// started anew after what sat idle beside it has been let go, and asked once more. Every reply it was writing hears that at
// once: the first of them has it started anew, when the others are off it, and those go on beside that one again.
func (m *EngineManager) ask(ctx context.Context, e *engine, s *seat, spec EngineSpec, body map[string]any, tools, adopted bool, status func(string), emit func(genEvent), complete func(engineCall)) (enginePart, *genEvent) {
	m.mu.Lock()
	asked, window := e.cmd, e.ctx
	m.mu.Unlock()
	part, failed := m.askOnce(ctx, e, s, spec, body, tools, adopted, status, emit, complete)
	if failed == nil || !part.noRoom {
		return part, failed
	}
	noted := func() {
		m.mu.Lock()
		e.stuck = true // nobody has it started anew while this one is still on it
		m.mu.Unlock()
	}
	noted()
	if part.thinking == "" && part.content == "" && len(part.calls) == 0 && ctx.Err() == nil {
		status(spec.Name + "'s graphics chip has no room to compute. Freeing what sits idle beside it…")
		anewLocked := func() bool {
			return e.cmd != nil && e.cmd != asked && e.status == "ready" && !e.stuck && e.ctx == window
		}
		// One that had the server to itself, since the middle of its chat is summed up, say, has it so again.
		room, itself := s.room, s.alone
		var beside func() company
		if !itself {
			beside = func() company {
				if !anewLocked() {
					return company{}
				}
				return m.companyLocked(e, room)
			}
		}
		_, err := s.at.solo(ctx, s, beside, func(short bool) { status(waitsFor(spec.Name, short)) })
		m.mu.Lock()
		anew := anewLocked()
		m.mu.Unlock()
		if err == nil && !anew {
			gone := m.app.freeBeside(ctx, status)
			log.Printf("engines: %s had no room to compute (%s); let go of: %s", spec.ID, failed.Error, firstOf(strings.Join(gone, ", "), "nothing"))
			err = m.startAnew(ctx, e, asked != nil, window, status)
		}
		if ctx.Err() != nil {
			return part, &genEvent{Type: "cancelled", Local: true}
		}
		if err == nil {
			if !itself {
				s.at.share(s, room)
			}
			status("Asking " + spec.Name + " once more…")
			if part, failed = m.askOnce(ctx, e, s, spec, body, tools, adopted, status, emit, complete); failed == nil || !part.noRoom {
				return part, failed
			}
			noted()
		}
	}
	m.mu.Lock()
	outside := e.external
	m.mu.Unlock()
	failed.Error = strings.TrimRight(failed.Error, ". ") + ": its graphics chip had no room to compute. Something else there may hold its memory, or its window is too long for it (Session → Context)."
	if outside {
		failed.Error += " Its server was started outside Chimera: it may need a new start before it can go on."
	}
	return part, failed
}

// restartingStuck is what's said as such a server is started anew.
func restartingStuck(name string) string {
	return "Restarting " + name + ", whose graphics chip had no room to compute…"
}

// startAnew stops an engine's server and starts it again with the window it had, for the reply that has it to itself. One that
// was started outside Chimera (ours says it wasn't) isn't Chimera's to stop.
func (m *EngineManager) startAnew(ctx context.Context, e *engine, ours bool, window int, status func(string)) error {
	m.mu.Lock()
	id, name, lent := e.spec.ID, e.spec.Name, e.lent > 0
	m.mu.Unlock()
	if !ours {
		return errors.New("its server was started outside Chimera")
	}
	status(restartingStuck(name))
	m.stopOthers(id, status)  // another reply may have had another version of its model started meanwhile
	m.stopExcept(id, keepAll) // it ends no reply: this one goes on with the new server
	return m.startWith(ctx, id, window, status, lent, false, time.Time{})
}

// freeBeside lets go of what sits idle in this computer's memory beside an engine, Ollama's models and Chimera's own
// ComfyUI, and gives the memory a moment to come back. It says what went.
func (a *App) freeBeside(ctx context.Context, say func(string)) (gone []string) {
	gone = a.unloadIdleOllama(ctx)
	if a.comfy.idleUp() {
		a.comfy.LetGo(say)
		gone = append(gone, "ComfyUI")
	}
	for end := time.Now().Add(freeBesideWait); len(gone) > 0 && time.Now().Before(end); { // Ollama answers before its program has ended
		select {
		case <-ctx.Done():
			return gone
		case <-time.After(freeBesideWait / 10):
		}
		if left, err := a.ollama.Client().PS(ctx); err != nil || len(left) == 0 {
			break
		}
	}
	select {
	case <-ctx.Done():
	case <-time.After(freeBesideWait / 5):
	}
	return gone
}

// freeBesideWait is how long what was let go may take to be gone. A variable, for tests.
var freeBesideWait = 5 * time.Second

// idleUp says whether Chimera's own ComfyUI is up with nothing using it.
func (c *ComfyUI) idleUp() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.run != nil && c.users == 0
}
