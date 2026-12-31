package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// A long run is a piece of work in many steps over several computers that shows as one chat (the user's ask, Dec 27
// 2026: "is it possible to route all the swarm agent notes into just 1 chat … and maybe like a turn phase for its
// planning so users can kinda estimate where its at?"). Until then each step was a chat in the list, 458 of them in
// one evening.
//
// Each step still is a chat, with all it was asked, thought and wrote, but the list leaves it out (Session.StepOf) and
// the run's chat has a row for it in its phase, which opens (web/long-run.js). Whoever leads the run, a script over the API for
// now, says which phases there are and which one a step belongs to; when a step begins and ends, Chimera sees itself:
//
//	POST  /api/runs            {title, goal, kind, group, phases: [{id, name, of}]} → {id}
//	PATCH /api/runs/{id}       {phase, name, of, over, says, text, state, step: {chat, says}, made: {folder, show}}
//	GET   /api/runs/{id}/now   what its steps are at this moment
//	POST  /api/runs/{id}/stop  ends it, and what its steps are at; …/stop-waiting: a message sent after that isn't sent after all
//	POST  /api/runs/fold       {title, kind, group, phases, steps: [{chat, phase, title}]}: chats that are there already
//	POST  /api/chat            with step: {run, phase, title, doing}

// LongRun is what the run's chat keeps of it, on its one reply.
type LongRun struct {
	Hydra  bool       `json:"hydra,omitempty"` // Chimera leads it itself, for a message sent with Hydra on (hydra_lead.go)
	Title  string     `json:"title,omitempty"` // and its own title: its chat has others in it
	Kind   string     `json:"kind,omitempty"`  // what sort of run it is: its phases take about as long as the last ones of its kind
	State  string     `json:"state"`           // working, done, stopped
	Phases []RunPhase `json:"phases,omitempty"`
	Steps  []RunStep  `json:"steps,omitempty"`
	Began  time.Time  `json:"began"`
	Ended  *time.Time `json:"ended,omitempty"`
	Says   string     `json:"says,omitempty"`   // how it stands, in the words of whoever leads it
	Folded bool       `json:"folded,omitempty"` // put together afterwards, from chats that were there (foldRun)
	Made   int        `json:"made,omitempty"`   // how many times it brought what it made (long_run_made.go): the page knows a newer version by it
	Folder string     `json:"folder,omitempty"` // where in the chat's folder that is
	Web    bool       `json:"web,omitempty"`    // its words, or some of them, come from the web: the chat has read it then (readTheWeb)
	Naught bool       `json:"naught,omitempty"` // it ended by itself and nothing came of it: nobody stopped it
}

// RunPhase is a stretch of the run: planning, building, checking.
type RunPhase struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Of    int        `json:"of,omitempty"` // how many steps it takes, as far as that's known
	Began *time.Time `json:"began,omitempty"`
	Ended *time.Time `json:"ended,omitempty"`
	Usual float64    `json:"usual_s,omitempty"` // how many seconds it took in earlier runs of this kind
}

// RunStep is one step: a chat of its own.
type RunStep struct {
	Chat   string     `json:"chat"`
	From   int        `json:"from,omitempty"` // how many messages its chat had before it: whoever built something mends it later in the same one
	Phase  string     `json:"phase"`
	Title  string     `json:"title"`
	Doing  string     `json:"doing,omitempty"` // what its screen shows: writing, reading, thinking, drawing, modeling
	Status string     `json:"status"`          // running, done, failed, stopped
	Device string     `json:"device,omitempty"`
	Model  string     `json:"model,omitempty"`
	Local  bool       `json:"local,omitempty"`
	Turns  int        `json:"turns,omitempty"` // how many replies it took, when it's more than one
	Tokens int        `json:"tokens,omitempty"`
	Began  time.Time  `json:"began"`
	Ended  *time.Time `json:"ended,omitempty"`
	Error  string     `json:"error,omitempty"`
	Says   string     `json:"says,omitempty"`
}

// runStepReq is a message's place in a run (chatReq.Step).
type runStepReq struct {
	Run   string `json:"run"`
	Phase string `json:"phase"`
	Title string `json:"title"`
	Doing string `json:"doing"`
	// Tokens is how long its answer may be, for whoever wants a few words: a model that has said them may go on for minutes.
	Tokens int `json:"tokens,omitempty"`
}

const (
	runStepsMax  = 5000 // a run's own chat stays one that can be read and saved at once
	runPhasesMax = 24
	runsKept     = 5 // how many of the last runs of a kind say how long a phase takes
)

var runDoings = []string{"writing", "reading", "thinking", "drawing", "modeling"}

var errRunOver = errors.New("that run has ended")

// longRunOf is a chat's run, nil when it has none: the newest, where Hydra answered several messages.
func longRunOf(s *Session) *LongRun {
	if all := longRunsOf(s); len(all) > 0 {
		return all[len(all)-1]
	}
	return nil
}

func longRunsOf(s *Session) (all []*LongRun) {
	for i := range s.Messages {
		if r := s.Messages[i].LongRun; r != nil {
			all = append(all, r)
		}
	}
	return all
}

func (r *LongRun) phase(id string) *RunPhase {
	for i := range r.Phases {
		if r.Phases[i].ID == id {
			return &r.Phases[i]
		}
	}
	return nil
}

// step is the step a chat is at: the last one, when it went on for something else.
func (r *LongRun) step(chat string) *RunStep {
	for i := len(r.Steps) - 1; i >= 0; i-- {
		if r.Steps[i].Chat == chat {
			return &r.Steps[i]
		}
	}
	return nil
}

// another is whether a message that goes on in a step's chat is for something else than that step was: in another phase,
// or by another name. Until Dec 28 2026 it took the step along: "Flowers mended" had been at it for 69 minutes, since the
// flowers were first built, and their first try was gone from the parts.
func (q *runStepReq) another(st *RunStep) bool {
	if q == nil || st.Status == "running" {
		return false
	}
	title := shortLine(strings.TrimSpace(q.Title), 160)
	return strings.TrimSpace(q.Phase) != "" && phaseID(q.Phase) != st.Phase || title != "" && title != st.Title
}

// begin has a phase begun, one nobody has named yet put after the others.
func (r *LongRun) begin(id, name string, now time.Time) *RunPhase {
	p := r.phase(id)
	if p == nil {
		if len(r.Phases) >= runPhasesMax {
			return &r.Phases[len(r.Phases)-1]
		}
		r.Phases = append(r.Phases, RunPhase{ID: id, Name: firstOf(name, id)})
		p = &r.Phases[len(r.Phases)-1]
	}
	if p.Began == nil {
		p.Began = &now
	}
	return p
}

// over ends a phase whose steps are all done, once it's known how many there are.
func (r *LongRun) over(id string, now time.Time) {
	p, n := r.phase(id), 0
	if p == nil || p.Of == 0 || p.Ended != nil {
		return
	}
	for _, st := range r.Steps {
		if st.Phase != id {
			continue
		}
		if st.Status == "running" {
			return
		}
		n++
	}
	if n >= p.Of {
		p.Ended = &now
	}
}

// phaseID is a phase's name as it's kept: short, and never empty.
func phaseID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "steps"
	}
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

// ---------- how long a phase usually takes (runs.json) ----------

type runTimes struct {
	mu   sync.Mutex
	path string
}

func (t *runTimes) read() map[string]map[string][]float64 {
	all := map[string]map[string][]float64{}
	if b, err := os.ReadFile(t.path); err == nil {
		_ = json.Unmarshal(b, &all)
	}
	return all
}

// usual is the middle one of what a phase took in the last runs of its kind, 0 for one that's new.
func (t *runTimes) usual(kind string, phases []RunPhase) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if kind == "" || t.path == "" {
		return
	}
	took := t.read()[kind]
	for i := range phases {
		if s := slices.Clone(took[phases[i].ID]); len(s) > 0 {
			sort.Float64s(s)
			phases[i].Usual = s[len(s)/2]
		}
	}
}

// keep notes what a run's phases took, once it's done.
func (t *runTimes) keep(r *LongRun) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if r.Kind == "" || t.path == "" {
		return
	}
	all := t.read()
	if all[r.Kind] == nil {
		all[r.Kind] = map[string][]float64{}
	}
	for _, p := range r.Phases {
		if p.Began == nil || p.Ended == nil {
			continue
		}
		s := append(all[r.Kind][p.ID], p.Ended.Sub(*p.Began).Seconds())
		all[r.Kind][p.ID] = s[max(0, len(s)-runsKept):]
	}
	if b, err := json.MarshalIndent(all, "", "  "); err == nil {
		_ = writeFileAtomic(t.path, b)
	}
}

func (a *App) runTimes() *runTimes {
	a.runTimesOnce.Do(func() { a.runTimesAll = &runTimes{path: filepath.Join(a.dataDir, "runs.json")} })
	return a.runTimesAll
}

// ---------- a run, from its first step to its last ----------

type runReq struct {
	Title  string     `json:"title"`
	Goal   string     `json:"goal"`
	Kind   string     `json:"kind"`
	Group  string     `json:"group"`
	Phases []RunPhase `json:"phases"`
}

// newRun makes a run's chat: what it's for as your message, and the run as the reply to it.
func (a *App) newRun(req runReq) (*Session, error) {
	title := strings.Join(strings.Fields(req.Title), " ")
	if title == "" {
		return nil, errors.New("give the run a title")
	}
	if len(req.Phases) > runPhasesMax {
		return nil, fmt.Errorf("a run has up to %d phases", runPhasesMax)
	}
	now := time.Now()
	run := &LongRun{Kind: phaseIDOr(req.Kind), State: "working", Began: now}
	for _, p := range req.Phases {
		id := phaseID(firstOf(p.ID, p.Name))
		if run.phase(id) == nil {
			run.Phases = append(run.Phases, RunPhase{ID: id, Name: firstOf(strings.TrimSpace(p.Name), id), Of: max(0, p.Of)})
		}
	}
	a.runTimes().usual(run.Kind, run.Phases)
	s := a.sessions.New()
	s.Title, s.Named = shortLine(title, 120), true
	if req.Group != "" && a.sessions.HasGroup(req.Group) {
		s.Group = req.Group
	}
	s.Messages = []SessionMessage{{Role: "user", Content: firstOf(strings.TrimSpace(req.Goal), title), At: now}, {Role: "assistant", At: now, LongRun: run}}
	a.startOlder(s, now) // whoever writes on in it has a model with its tools, not one from before them
	return s, a.sessions.Save(s)
}

func phaseIDOr(kind string) string {
	if strings.TrimSpace(kind) == "" {
		return ""
	}
	return phaseID(kind)
}

// changeRun changes a run in its chat. fn says whether anything did.
func (a *App) changeRun(id string, fn func(r *LongRun, m *SessionMessage) error) error {
	return changeRunBy(a.sessions.Update, id, "", fn)
}

// tellRun is changeRun for whoever leads it: what's said of one that's over leaves its chat where it is in the list.
func (a *App) tellRun(id string, fn func(r *LongRun, m *SessionMessage) error) error {
	if s, err := a.sessions.Get(id); err == nil {
		if r := longRunOf(s); r != nil && r.State != "working" {
			return changeRunBy(a.sessions.Edit, id, "", fn)
		}
	}
	return a.changeRun(id, fn)
}

// runMessage is the message with a chat's newest run, as longRunOf has it, or with the newest one that has a step: one of an
// earlier run in whose chat somebody writes on stays that run's.
func runMessage(s *Session, step string) (newest *SessionMessage) {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		m := &s.Messages[i]
		if m.LongRun == nil {
			continue
		}
		if step == "" || m.LongRun.step(step) != nil {
			return m
		}
		if newest == nil {
			newest = m
		}
	}
	return newest
}

// changeRunBy changes the run that step has runMessage find: "" for the newest.
func changeRunBy(save func(string, func(*Session)) (*Session, error), id, step string, fn func(r *LongRun, m *SessionMessage) error) error {
	var why error
	found := false
	_, err := save(id, func(s *Session) {
		if m := runMessage(s, step); m != nil {
			found, why = true, fn(m.LongRun, m)
		}
	})
	switch {
	case err != nil:
		return err
	case !found:
		return os.ErrNotExist
	}
	return why
}

// stepOK is whether a message may go into a run: the run is there, and still going.
func (a *App) stepOK(req *runStepReq) error {
	s, err := a.sessions.Get(req.Run)
	if err != nil {
		return errors.New("there's no such run")
	}
	r := longRunOf(s)
	switch {
	case r == nil:
		return errors.New("that chat isn't a run's")
	case r.State != "working":
		return errRunOver
	case len(r.Steps) >= runStepsMax:
		return fmt.Errorf("a run has up to %s steps", fmtNum(runStepsMax))
	}
	return nil
}

// stepBegins has a step begun: a new one, or the one its chat has already, when that goes on. from is how many messages
// the chat had before.
func (a *App) stepBegins(run, chat string, req *runStepReq, title string, from int) {
	in := chat
	if req != nil { // whoever leads a run means the one that's going
		in = ""
	}
	err := changeRunBy(a.sessions.Update, run, in, func(r *LongRun, _ *SessionMessage) error {
		now := time.Now()
		st := r.step(chat)
		if st == nil || req.another(st) {
			r.Steps = append(r.Steps, RunStep{Chat: chat, From: from, Began: now, Title: title, Turns: 0})
			st = &r.Steps[len(r.Steps)-1]
		}
		if req != nil {
			if st.Phase == "" || strings.TrimSpace(req.Phase) != "" {
				st.Phase = r.begin(phaseID(req.Phase), "", now).ID
			}
			if t := strings.TrimSpace(req.Title); t != "" {
				st.Title = shortLine(t, 160)
			}
			if slices.Contains(runDoings, req.Doing) {
				st.Doing = req.Doing
			}
		} else if st.Phase == "" {
			st.Phase = r.begin("steps", "Steps", now).ID
		}
		if p := r.phase(st.Phase); p != nil {
			p.Ended = nil // it goes on after all
		}
		st.Status, st.Ended, st.Error = "running", nil, ""
		st.Turns++
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		a.logRun(run, err)
	}
}

// lastAsked is how many messages stand before the last one of the person's (or of whoever leads a run).
func lastAsked(msgs []SessionMessage) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			return i
		}
	}
	return 0
}

// stepOn says which computer has a step, as soon as one does.
func (a *App) stepOn(run, chat string, ev genEvent) {
	_ = changeRunBy(a.sessions.Update, run, chat, func(r *LongRun, _ *SessionMessage) error {
		if st := r.step(chat); st != nil && st.Status == "running" {
			st.Device, st.Local, st.Model = firstOf(ev.DeviceName, st.Device), ev.Local, firstOf(ev.Model, st.Model)
		}
		return nil
	})
}

// stepEnds puts a step's light where its reply left it.
func (a *App) stepEnds(run, chat string, m SessionMessage) {
	_ = changeRunBy(a.sessions.Update, run, chat, func(r *LongRun, _ *SessionMessage) error {
		if st := r.step(chat); st != nil {
			endStep(st, m)
			r.over(st.Phase, *st.Ended)
		}
		return nil
	})
}

func endStep(st *RunStep, m SessionMessage) {
	now := m.At
	if now.IsZero() {
		now = time.Now()
	}
	st.Ended = &now
	st.Tokens += m.Tokens
	st.Device, st.Local, st.Model = firstOf(m.Device, st.Device), m.Local, firstOf(m.Model, st.Model)
	switch m.Status {
	case "":
		st.Status, st.Error = "done", ""
	case "cancelled":
		st.Status = "stopped"
	default:
		st.Status, st.Error = "failed", shortLine(m.Error, 300)
	}
}

// settleRun is a run as a window gets it: a step whose reply nobody writes any more (Chimera was closed meanwhile) isn't
// at work, whatever its row said last.
func (a *App) settleRun(chat string, r *LongRun) {
	if r.Hydra && r.State == "working" && !a.hydraLeadsRun(chat, r) {
		r.State, r.Says = "stopped", "Interrupted: Chimera was closed while your computers were at work on this."
		if r.Ended == nil {
			end := r.Began
			for _, st := range r.Steps {
				if st.Ended != nil && st.Ended.After(end) {
					end = *st.Ended
				}
			}
			r.Ended = &end
		}
	}
	for i := range r.Steps {
		st := &r.Steps[i]
		if st.Status == "running" && a.gens.ofStep(st.Chat) == nil && time.Since(st.Began) > 5*time.Second {
			if s, err := a.sessions.Get(st.Chat); err == nil && len(s.Messages) > 0 {
				if last := s.Messages[len(s.Messages)-1]; last.Role == "assistant" && last.Status != "pending" {
					endStep(st, last)
					continue
				}
			}
			st.Status, st.Error = "failed", "Interrupted (Chimera was closed while this was being written)."
		}
	}
}

// going is the replies being written that which says yes to. The list's lock is let go before a reply's own is taken:
// elsewhere they're taken the other way round (anyLocalBut).
func (g *GenManager) going(which func(gen *generation) bool) []*generation {
	g.mu.Lock()
	var some []*generation
	for _, gen := range g.gens {
		if which(gen) {
			some = append(some, gen)
		}
	}
	g.mu.Unlock()
	return slices.DeleteFunc(some, func(gen *generation) bool {
		gen.mu.Lock()
		defer gen.mu.Unlock()
		return gen.status != "running" && gen.kept
	})
}

// ofStep is the reply being written in a step's chat, nil when there's none.
func (g *GenManager) ofStep(chat string) *generation {
	if all := g.going(func(gen *generation) bool { return gen.sessionID == chat }); len(all) > 0 {
		return all[0]
	}
	return nil
}

// ofRun is the replies being written for a run's steps.
func (g *GenManager) ofRun(run string) []*generation {
	return g.going(func(gen *generation) bool { return gen.run == run })
}

// runsGoing is the runs a step of which is being written now.
func (g *GenManager) runsGoing() map[string]bool {
	out := map[string]bool{}
	for _, gen := range g.going(func(gen *generation) bool { return gen.run != "" }) {
		out[gen.run] = true
	}
	return out
}

// endRun closes a run: done, or stopped. last is what's still said of it with that, also when it has been stopped already.
func (a *App) endRun(id, state string, last ...func(r *LongRun, m *SessionMessage)) error {
	var ended *LongRun
	err := a.changeRun(id, func(r *LongRun, m *SessionMessage) error {
		for _, say := range last {
			say(r, m)
		}
		if r.State != "working" {
			return errRunOver
		}
		now := time.Now()
		r.State, r.Ended = state, &now
		for i := range r.Phases {
			if p := &r.Phases[i]; p.Began != nil && p.Ended == nil {
				p.Ended = &now
			}
		}
		c := *r
		c.Phases = slices.Clone(r.Phases)
		ended = &c
		return nil
	})
	if err == nil && state == "done" {
		a.runTimes().keep(ended)
	}
	return err
}

// stopRun ends a run and every reply its steps are at: whoever leads it hears of it with the next step it begins.
func (a *App) stopRun(id string) error {
	err := a.endRun(id, "stopped")
	a.hydraStops(id)
	for _, gen := range a.gens.ofRun(id) {
		if gen.led { // not what you write on yourself in one of its steps
			_ = a.gens.Cancel(gen.id)
		}
	}
	return err
}

// stepNow is what a step is doing at this moment.
type stepNow struct {
	Doing  string `json:"doing,omitempty"`
	Tokens int    `json:"tokens,omitempty"` // about how many it has written
	Says   string `json:"says,omitempty"`   // the last of what it wrote
	What   string `json:"what,omitempty"`   // what a Head says it's at
}

// runNow is that for each step at work, by its chat.
func (a *App) runNow(id string) map[string]stepNow {
	out := map[string]stepNow{}
	for _, gen := range a.gens.ofRun(id) {
		content, thinking, _ := gen.Snapshot()
		gen.mu.Lock()
		plugin, msg, over := gen.plugin, gen.statusMsg, gen.final != nil
		gen.mu.Unlock()
		if over {
			continue
		}
		n := stepNow{Tokens: (len(content) + len(thinking)) / 4}
		switch {
		case plugin != "":
			n.What = msg // its picture stays the one the step began with: drawing, modeling
		case content != "":
			n.Doing, n.Says = "writing", lastWordsOf(content)
		case thinking != "":
			n.Doing, n.Says = "thinking", lastWordsOf(thinking)
		default:
			n.Doing = "reading"
		}
		out[gen.sessionID] = n
	}
	return out
}

func lastWordsOf(s string) string {
	if r := []rune(s); len(r) > 160 {
		s = string(r[len(r)-160:])
	}
	return strings.Join(strings.Fields(s), " ")
}

// ---------- chats that are there already ----------

type foldStep struct {
	Chat  string `json:"chat"`
	Phase string `json:"phase"`
	Title string `json:"title"`
	Doing string `json:"doing"`
}

type foldReq struct {
	runReq
	Steps []foldStep `json:"steps"`
}

// foldRun puts chats that are there already into one, as the steps of a run that's over: nothing in them changes but
// where they're found. A chat that's a run's already, or a run itself, stays where it is.
func (a *App) foldRun(req foldReq) (*Session, int, error) {
	if len(req.Steps) == 0 {
		return nil, 0, errors.New("pick the chats to put into one")
	}
	if len(req.Steps) > runStepsMax {
		return nil, 0, fmt.Errorf("a run has up to %s steps", fmtNum(runStepsMax))
	}
	run := &LongRun{Kind: phaseIDOr(req.Kind), State: "done", Folded: true}
	for _, p := range req.Phases {
		if id := phaseID(firstOf(p.ID, p.Name)); run.phase(id) == nil && len(run.Phases) < runPhasesMax {
			run.Phases = append(run.Phases, RunPhase{ID: id, Name: firstOf(strings.TrimSpace(p.Name), id)})
		}
	}
	var last time.Time
	for _, q := range req.Steps {
		s, err := a.sessions.Get(q.Chat)
		if err != nil || s.StepOf != "" || longRunOf(s) != nil || run.step(q.Chat) != nil || a.gens.ofStep(q.Chat) != nil {
			continue
		}
		st := RunStep{Chat: s.ID, Began: s.Created, Title: shortLine(firstOf(strings.TrimSpace(q.Title), s.Title), 160), Status: "done"}
		if slices.Contains(runDoings, q.Doing) {
			st.Doing = q.Doing
		}
		for _, m := range s.Messages {
			if m.Role == "assistant" {
				st.Turns++
				endStep(&st, m)
			}
		}
		if st.Ended == nil {
			st.Ended = &s.Updated
		}
		p := run.begin(phaseID(q.Phase), "", st.Began)
		if st.Began.Before(*p.Began) {
			began := st.Began
			p.Began = &began
		}
		if p.Ended == nil || st.Ended.After(*p.Ended) {
			p.Ended = st.Ended
		}
		st.Phase = p.ID
		if run.Began.IsZero() || st.Began.Before(run.Began) {
			run.Began = st.Began
		}
		if st.Ended.After(last) {
			last = *st.Ended
		}
		run.Steps = append(run.Steps, st)
	}
	if len(run.Steps) == 0 {
		return nil, 0, errors.New("none of those chats can be put into one")
	}
	sort.SliceStable(run.Steps, func(i, j int) bool { return run.Steps[i].Began.Before(run.Steps[j].Began) })
	run.Ended = &last
	kept := run.Phases[:0]
	for _, p := range run.Phases {
		if n := countSteps(run, p.ID); n > 0 {
			p.Of = n
			kept = append(kept, p)
		}
	}
	run.Phases = kept
	s := a.sessions.New()
	title := strings.Join(strings.Fields(req.Title), " ")
	s.Title, s.Named, s.Created = shortLine(firstOf(title, "A run of "+countOf(len(run.Steps), "step", "steps")), 120), true, run.Began
	if req.Group != "" && a.sessions.HasGroup(req.Group) {
		s.Group = req.Group
	}
	s.Messages = []SessionMessage{{Role: "user", Content: firstOf(strings.TrimSpace(req.Goal), s.Title), At: run.Began}, {Role: "assistant", At: last, LongRun: run}}
	a.startOlder(s, time.Now())
	if err := a.sessions.SaveAt(s, last); err != nil {
		return nil, 0, err
	}
	n := 0
	for _, st := range run.Steps {
		if _, err := a.sessions.Edit(st.Chat, func(c *Session) { c.StepOf, c.Group = s.ID, "" }); err == nil {
			n++
		}
	}
	return s, n, nil
}

func countSteps(r *LongRun, phase string) (n int) {
	for _, st := range r.Steps {
		if st.Phase == phase {
			n++
		}
	}
	return n
}

// unfoldRun takes a run that was put together from chats apart again: each is back in the list, in the run's group.
func (a *App) unfoldRun(id string) (int, error) {
	s, err := a.sessions.Get(id)
	if err != nil {
		return 0, err
	}
	r := longRunOf(s)
	if r == nil {
		return 0, errors.New("that chat isn't a run's")
	}
	if r.Hydra { // the chat is yours, with what you wrote in it: it would go
		return 0, errors.New("that chat's messages would go with it")
	}
	if r.State == "working" {
		return 0, errors.New("the run is still going")
	}
	n := 0
	for _, c := range a.stepsOf(id, r) {
		if _, err := a.sessions.Edit(c, func(c *Session) { c.StepOf, c.Group = "", s.Group }); err == nil {
			n++
		}
	}
	return n, a.sessions.Delete(id)
}

// stepsOf is the chats that are this run's own. One that went on for it and was another run's before stays that one's.
func (a *App) stepsOf(id string, r *LongRun) (chats []string) {
	for _, st := range r.Steps {
		if s, err := a.sessions.Get(st.Chat); err == nil && s.StepOf == id && !slices.Contains(chats, st.Chat) {
			chats = append(chats, st.Chat)
		}
	}
	return chats
}

func (a *App) logRun(id string, err error) {
	log.Printf("a run's chat %s couldn't be changed: %v", id, err)
}

// ---------- the doors ----------

func (a *App) longRunRoutes(mux *http.ServeMux) {
	fail := func(w http.ResponseWriter, err error) {
		switch {
		case errors.Is(err, os.ErrNotExist):
			writeErr(w, 404, "no such run")
		case notWritten(err):
			writeErr(w, 500, refusedWords(err))
		default:
			writeErr(w, 409, err.Error())
		}
	}
	mux.HandleFunc("POST /api/runs", func(w http.ResponseWriter, r *http.Request) {
		var req runReq
		if err := readJSON(r, &req, 1<<20); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		s, err := a.newRun(req)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"id": s.ID})
	})
	mux.HandleFunc("PATCH /api/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Phase string  `json:"phase"` // which phase the next four are about
			Name  string  `json:"name"`
			Of    *int    `json:"of"`
			Over  bool    `json:"over"`
			Says  *string `json:"says"`
			Text  *string `json:"text"` // what it came to, under the card
			State string  `json:"state"`
			Step  *struct {
				Chat string `json:"chat"`
				Says string `json:"says"`
			} `json:"step"`
			Made *runBrought `json:"made"` // what it made, shown under the block (long_run_made.go)
		}
		if err := readJSON(r, &req, 4<<20); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		id := r.PathValue("id")
		if req.Made != nil { // first: when it can't be had, nothing else of this is done
			if err := a.runBrings(r.Context(), id, *req.Made); err != nil {
				fail(w, err)
				return
			}
		}
		err := a.tellRun(id, func(run *LongRun, m *SessionMessage) error {
			now := time.Now()
			if req.Phase != "" {
				p := run.begin(phaseID(req.Phase), strings.TrimSpace(req.Name), now)
				if n := strings.TrimSpace(req.Name); n != "" {
					p.Name = shortLine(n, 40)
				}
				if req.Of != nil {
					p.Of = max(0, *req.Of)
				}
				if req.Over && p.Ended == nil {
					p.Ended = &now
				}
			}
			if req.Says != nil {
				run.Says = shortLine(strings.TrimSpace(*req.Says), 300)
			}
			if req.Text != nil {
				m.Content = *req.Text
			}
			if req.Step != nil {
				st := run.step(req.Step.Chat)
				if st == nil {
					return errors.New("that run has no such step")
				}
				st.Says = shortLine(strings.TrimSpace(req.Step.Says), 300)
			}
			return nil
		})
		if err == nil && (req.State == "done" || req.State == "stopped") {
			err = a.endRun(id, req.State)
		}
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/runs/{id}/now", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"steps": a.runNow(r.PathValue("id"))})
	})
	mux.HandleFunc("POST /api/runs/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		if err := a.stopRun(r.PathValue("id")); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/runs/{id}/stop-waiting", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]bool{"stopped": a.hydraUnsends(r.PathValue("id"))})
	})
	mux.HandleFunc("POST /api/runs/fold", func(w http.ResponseWriter, r *http.Request) {
		var req foldReq
		if err := readJSON(r, &req, 8<<20); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		s, n, err := a.foldRun(req)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"id": s.ID, "steps": n})
	})
	mux.HandleFunc("POST /api/runs/{id}/unfold", func(w http.ResponseWriter, r *http.Request) {
		n, err := a.unfoldRun(r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]int{"chats": n})
	})
}
