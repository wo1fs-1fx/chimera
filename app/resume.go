package main

// Going on as before. Whether this computer lends isn't a setting: it's switched on and off by
// hand, and only "connect on launch" is kept. So a copy that quits to let another take its place
// (a newer build, an update) leaves a note in the data folder, resume.json, of whether it was
// lending and whether its window was open. The next copy reads the note once and goes on that way,
// rather than starting to lend a computer that wasn't, or the other way round. An old note counts
// for nothing.

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"
)

const resumeLife = 15 * time.Minute

type resumeState struct {
	At      time.Time `json:"at"`
	Why     string    `json:"why"`            // newer, update, crash
	From    string    `json:"from,omitempty"` // the build before it, by name
	Lending bool      `json:"lending"`
	Hidden  bool      `json:"hidden,omitempty"` // its window was put away
	Behind  bool      `json:"behind,omitempty"` // it was open, but the person was busy with something else
	Full    bool      `json:"full,omitempty"`   // it filled the screen
}

func resumePath(dir string) string { return filepath.Join(dir, "resume.json") }

func saveResume(dir string, r resumeState) {
	r.At = time.Now()
	b, err := json.MarshalIndent(r, "", "  ")
	if err == nil {
		err = writeFileAtomic(resumePath(dir), b)
	}
	if err != nil {
		log.Printf("resume.json: %v", err)
	}
}

// takeResume is the note the copy before left, once: nil when there's none, or it's old.
func takeResume(dir string) *resumeState {
	b, err := os.ReadFile(resumePath(dir))
	if err != nil {
		return nil
	}
	_ = os.Remove(resumePath(dir))
	var r resumeState
	if json.Unmarshal(b, &r) != nil || time.Since(r.At) > resumeLife || time.Until(r.At) > time.Minute {
		return nil
	}
	return &r
}

// resumeAfterCrash is what the copy that stopped by itself was doing, as it last wrote in
// running.json: nil when it ended properly.
func resumeAfterCrash(dir string) *resumeState {
	r, ok := readRunFile(dir)
	if !ok || r.Ended != "" {
		return nil
	}
	return &resumeState{At: time.Now(), Why: "crash", From: r.Version, Lending: r.Lending}
}

// lendAtStart starts lending a little after the start, as "connect on launch" asks, or because the
// copy before was lending (again). That one is tried more than once: Ollama may still be starting
// after an update. Anyone switching lending by hand meanwhile has the last word.
func (a *App) lendAtStart(again bool) {
	defer a.lendSoon.Store(false)
	waits := lendTries
	if !again {
		waits = waits[:1]
	}
	hand := a.node.handLent()
	for i := 0; i < len(waits); {
		select {
		case <-time.After(waits[i]):
		case <-a.quit:
			return
		}
		if a.node.handLent() != hand {
			return
		}
		if a.updates.holding() {
			continue // it's about to restart for another update: the next Chimera lends, or this one if it stays
		}
		err := a.node.Connect()
		if err == nil {
			return
		}
		log.Printf("connect on launch: %v", err)
		if i++; i == len(waits) && again {
			log.Printf("this computer was lending before; it isn't now")
		}
	}
}

// lendTries is how long lendAtStart waits before each try.
var lendTries = []time.Duration{3 * time.Second, 5 * time.Second, 15 * time.Second, 30 * time.Second, 60 * time.Second}
