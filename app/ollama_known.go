package main

// ollama_known.go: Chimera's own Ollama starts with Chimera, and needs a moment before it answers (a
// quarter of a minute the first time). In that moment Chimera goes by the models Ollama had when it
// was last seen, kept in the data folder: the page's model picker offers them, a chat keeps its model
// and its Thinking choice, and a message sent already waits for Ollama rather than going elsewhere.

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"
)

// ollamaSoonWait is how long something waits for an Ollama of Chimera's that's coming up when it can
// also go on without one (a reply that needs one waits as long as it takes: runLocalPrompt).
const ollamaSoonWait = 30 * time.Second

func (m *OllamaMonitor) knownFile() string {
	if m.app == nil || m.app.dataDir == "" {
		return ""
	}
	return filepath.Join(m.app.dataDir, "ollama-models.json")
}

// loadKnown reads the models of the last time, as Chimera starts.
func (m *OllamaMonitor) loadKnown() {
	path := m.knownFile()
	if st, err := os.Stat(path); path == "" || err != nil || st.Size() > 4<<20 {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var models []ModelInfo
	if json.Unmarshal(data, &models) == nil {
		m.known, m.knownSaved = models, data
	}
}

// remember keeps the models of the Ollama that answers, when it's the one at the usual address:
// another computer's say nothing about what Chimera's own will have.
func (m *OllamaMonitor) remember(models []ModelInfo) {
	path := m.knownFile()
	if path == "" || m.app.ollamaOverride != "" || !usualOllama(m.Client().Base) {
		return
	}
	known := make([]ModelInfo, len(models))
	for i, k := range models {
		k.Loaded = false
		known[i] = k
	}
	data, err := json.Marshal(known)
	m.mu.Lock()
	m.known = known
	same := err != nil || bytes.Equal(data, m.knownSaved)
	m.mu.Unlock()
	if same {
		return
	}
	if err := writeFileAtomic(path, data); err != nil {
		log.Printf("ollama: couldn't keep the list of its models: %v", err)
		return
	}
	m.mu.Lock()
	m.knownSaved = data
	m.mu.Unlock()
}

// Offered are the models someone may pick now: those of the Ollama that answers, or while Chimera's
// own is coming up, those it had when it was last seen.
func (m *OllamaMonitor) Offered() []ModelInfo {
	if s := m.State(); s.Status != "running" {
		return s.Known
	} else {
		return s.Models
	}
}

// soon waits for Chimera's own Ollama when that's coming up, for something that goes by the models
// there are but can go on without: say has the page told. Nothing is waited for when an Ollama answers,
// when Chimera isn't to start one, when that has to be downloaded first, or when its last start failed.
func (m *OllamaMonitor) soon(ctx context.Context, say func(string)) {
	b := m.builtin
	ollamaWanted()
	if m.Running() || !b.allowed() || b.look() != ollamaRun || b.failed() {
		return
	}
	say("Starting Ollama…")
	ctx, cancel := context.WithTimeout(ctx, ollamaSoonWait)
	defer cancel()
	_ = b.want(ctx, false)
}

// failed says whether Chimera's own Ollama didn't start the last time, or stopped by itself again and
// again: whoever needs one then hears why, and nobody else waits for it.
func (b *builtinOllama) failed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.why != "" && time.Until(b.next) > ownWaits[0]
}
