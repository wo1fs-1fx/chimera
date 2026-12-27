package main

// What an orchestrator's runs leave behind (Dec 26 2026): one file for each, on this computer only, in a folder for its chat
// under <data>/orchestra/runs. It holds what the model that led was sent, word for word, every plan it wrote with what was
// wrong with it, what came of each piece and its checks, and the build. Two things need that: finding out how well a
// model leads (orchestrator/measure.py), and the examples a model for this may one day be trained on
// (orchestrator/data.py), which are taken only from runs that worked.
//
// A chat that's deleted takes its runs with it.

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// orchTry is one answer of the model that leads, and what was wrong with it.
type orchTry struct {
	Said  orchSaid `json:"said"`
	Wrong []string `json:"wrong,omitempty"`
	Shown string   `json:"shown,omitempty"` // a plan as the model was reminded of it, when it was asked again or to go on
}

// orchBuilt is what the build came to.
type orchBuilt struct {
	Files  []orchFile    `json:"files,omitempty"`
	Answer string        `json:"answer,omitempty"`
	Checks []orchVerdict `json:"checks,omitempty"`
	Rounds int           `json:"rounds,omitempty"` // how often it was checked
	Ended  string        `json:"ended,omitempty"`  // done, error or cancelled
	Secs   float64       `json:"secs,omitempty"`
	Tokens int           `json:"tokens,omitempty"`
}

// orchRecord is one run.
type orchRecord struct {
	ID        string         `json:"id"`
	At        time.Time      `json:"at"`
	Chimera   string         `json:"chimera"`
	Words     int            `json:"words"` // the version of what the model is told (orchPromptVersion)
	Model     string         `json:"model"`
	Chat      string         `json:"chat,omitempty"`
	Request   orchRequest    `json:"request"`
	Catalogue *orchCatalogue `json:"catalogue,omitempty"`
	Ask       []ChatMessage  `json:"ask,omitempty"` // what the plan answers
	Tries     []orchTry      `json:"tries,omitempty"`
	Plan      *orchPlan      `json:"plan,omitempty"`
	Pieces    []*orchDone    `json:"pieces,omitempty"`
	Back      string         `json:"back,omitempty"`
	Briefs    []orchTry      `json:"briefs,omitempty"`
	Prompt    string         `json:"prompt,omitempty"`
	Built     orchBuilt      `json:"built"`
	Secs      float64        `json:"secs,omitempty"`
	Why       string         `json:"why,omitempty"` // it ended before the build
}

func newOrchRecord(model, chat string, r orchRequest) *orchRecord {
	now := time.Now()
	return &orchRecord{ID: now.Format("20060102-150405") + "-" + randomID(4), At: now.UTC().Truncate(time.Second), Chimera: Version, Words: orchPromptVersion,
		Model: model, Chat: chat, Request: r}
}

// worked says whether a run is one to learn from: its plan was carried out, every check could be made, and nothing was
// found wrong. The other half is why not.
func (r *orchRecord) worked() (bool, string) {
	switch {
	case r.Plan == nil:
		return false, firstOf(r.Why, "it has no plan")
	case r.Built.Ended != "done":
		return false, firstOf(r.Why, "its build didn't end well")
	}
	checked := 0
	for _, d := range r.Pieces {
		if d.State != pieceDone {
			return false, fmt.Sprintf("%q was %s", d.ID, d.State)
		}
		for _, v := range d.Checks {
			if v.State != checkRight {
				return false, fmt.Sprintf("%q: %s", d.ID, v.words())
			}
			checked++
		}
	}
	for _, v := range r.Built.Checks {
		if v.State != checkRight {
			return false, "the build: " + v.words()
		}
		checked++
	}
	switch b := r.Plan.Build; {
	case b != nil && len(b.Makes)+len(b.Checks) > 0 && r.Built.Rounds == 0:
		return false, "its build wasn't checked"
	case len(r.Plan.Pieces) > 0 && checked == 0:
		return false, "nothing was checked"
	}
	return true, ""
}

// ---------- where they're kept ----------

var (
	orchRecordID = regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]+$`)
	orchChatID   = regexp.MustCompile(`^[0-9A-Za-z_-]{1,80}$`)
)

func orchRunsDir(dataDir string) string { return filepath.Join(dataDir, "orchestra", "runs") }

// orchRunsOf is the folder of one chat's runs, so they go with it unread.
func orchRunsOf(dataDir, chat string) string {
	if !orchChatID.MatchString(chat) {
		chat = "none"
	}
	return filepath.Join(orchRunsDir(dataDir), chat)
}

// keep writes a run down. One that can't be is only missed later: the reply goes on.
func (r *orchRecord) keep(dataDir string) {
	dir := orchRunsOf(dataDir, r.Chat)
	err := os.MkdirAll(dir, 0o700)
	if err == nil {
		var b []byte
		if b, err = json.MarshalIndent(r, "", " "); err == nil {
			err = writeFileAtomic(filepath.Join(dir, r.ID+".json"), b)
		}
	}
	if err != nil {
		log.Printf("orchestra: the run isn't kept: %v", err)
	}
}

// keepRun keeps a chat's run, for as long as the chat is there: one that's deleted meanwhile takes it with it.
func (a *App) keepRun(r *orchRecord) {
	r.keep(a.dataDir)
	if _, err := a.sessions.Get(r.Chat); err != nil {
		a.forgetOrchestra(r.Chat)
	}
}

// orchRuns are the runs that were kept, oldest first.
func orchRuns(dataDir string) (out []*orchRecord) {
	chats, _ := os.ReadDir(orchRunsDir(dataDir))
	for _, c := range chats {
		files, _ := os.ReadDir(filepath.Join(orchRunsDir(dataDir), c.Name()))
		for _, f := range files {
			id, ok := strings.CutSuffix(f.Name(), ".json")
			if !ok || !orchRecordID.MatchString(id) {
				continue
			}
			r := &orchRecord{}
			if readKept(filepath.Join(orchRunsDir(dataDir), c.Name(), f.Name()), r); r.ID == id {
				out = append(out, r)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b *orchRecord) int { return a.At.Compare(b.At) })
	return out
}

// forgetOrchestra drops the runs of a chat that's gone.
func (a *App) forgetOrchestra(chat string) {
	if !orchChatID.MatchString(chat) {
		return
	}
	if err := os.RemoveAll(orchRunsOf(a.dataDir, chat)); err != nil {
		log.Printf("orchestra: %v", err)
	}
}
