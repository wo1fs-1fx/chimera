package main

// What models did past their chats' folders (tool set 13): <data>/actions.jsonl, a line for each thing, with
// how the person had allowed it, and for each no. For the person, and for whoever has to find out what
// happened. At 5 MB the older half goes.

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var actionsMax = 5 << 20 // bytes kept (tests set their own)

// action is one line of it.
type action struct {
	When   time.Time `json:"when"`
	Chat   string    `json:"chat,omitempty"`
	Model  string    `json:"model,omitempty"`
	Tool   string    `json:"tool"`
	What   string    `json:"what"`             // the file, folder, command or link
	Answer string    `json:"answer,omitempty"` // "yes, once", "yes, in this chat", "yes, always", "allowed before", "no", "no answer"
	Failed bool      `json:"failed,omitempty"` // it was allowed, and didn't work
}

var actionsMu sync.Mutex

// logAction adds a line. One that can't be written is only said in chimera.log: the work went on.
func (a *App) logAction(x action) {
	if a == nil || a.dataDir == "" {
		return
	}
	if x.When.IsZero() {
		x.When = time.Now()
	}
	b, err := json.Marshal(x)
	if err != nil {
		return
	}
	actionsMu.Lock()
	defer actionsMu.Unlock()
	p := filepath.Join(a.dataDir, "actions.jsonl")
	if st, err := os.Stat(p); err == nil && int(st.Size())+len(b) >= actionsMax {
		if old, err := os.ReadFile(p); err == nil {
			keep := old[len(old)-min(len(old), actionsMax/2):]
			if i := bytes.IndexByte(keep, '\n'); i >= 0 && len(keep) < len(old) { // from a whole line on
				keep = keep[i+1:]
			}
			_ = writeFileAtomic(p, keep)
		}
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.Write(append(b, '\n'))
		if e := f.Close(); err == nil {
			err = e
		}
	}
	if err != nil {
		log.Printf("actions.jsonl: %v", err)
	}
}

// did keeps one thing the call that runs now did past the chat's folder, or was refused.
func (ts *toolSet) did(what, answer string, failed bool) {
	x := action{Model: ts.engine, Tool: ts.now, What: what, Answer: answer, Failed: failed}
	if ts.permits != nil {
		x.Chat = ts.permits.chat
	}
	ts.app.logAction(x)
}
