package main

// Hydra: long tasks. The helper model Hydra 1.0 (helper.go), or the biggest
// model when no computer has it or the request is too big for it, plans the
// work as a few small steps; the steps run at the same time on whichever
// devices are lending (each worker is told it's one piece of a bigger project,
// with a system prompt that suits the kind of task), known-good library entries
// are reused when they match, and the biggest model combines the pieces. In
// looping mode the helper (or the biggest model) reviews the result.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

type hydraStep struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Kind         string    `json:"kind"`
	Instructions string    `json:"instructions"`
	DependsOn    []string  `json:"depends_on"`
	Status       string    `json:"status"` // waiting, running, done, failed, library
	Device       string    `json:"device,omitempty"`
	Owner        string    `json:"owner,omitempty"`
	Model        string    `json:"model,omitempty"`
	Output       string    `json:"output,omitempty"`
	Tokens       int       `json:"tokens,omitempty"`
	TokS         float64   `json:"tok_s,omitempty"`
	Credits      float64   `json:"credits,omitempty"`
	Free         bool      `json:"free,omitempty"`
	Local        bool      `json:"local,omitempty"`
	Too          bool      `json:"too,omitempty"`    // this computer is at it as well, since that one takes so long (hydra_here.go)
	Things       int       `json:"things,omitempty"` // a pile's part: how many things are in it (hydra_pile.go)
	Back         int       `json:"back,omitempty"`   // how often its answers went back to their model
	Also         string    `json:"also,omitempty"`   // another computer that's at it too, and its model
	AlsoModel    string    `json:"also_model,omitempty"`
	Note         string    `json:"note,omitempty"`
	Error        string    `json:"error,omitempty"`
	FromLibrary  string    `json:"from_library,omitempty"`
	Started      time.Time `json:"started,omitempty"`
	Finished     time.Time `json:"finished,omitempty"`
}

type hydraPlan struct {
	Title   string      `json:"title"`
	Kind    string      `json:"kind"`
	Summary string      `json:"summary"`
	Steps   []hydraStep `json:"steps"`
}

type TaskRecord struct {
	hydraPlan
	Goal          string    `json:"goal"`
	Phase         string    `json:"phase"` // planning, working, combining, checking, reviewing, done, error, cancelled
	Round         int       `json:"round,omitempty"`
	Rounds        int       `json:"rounds,omitempty"` // >1 means iterate-until-done
	Critique      string    `json:"critique,omitempty"`
	Error         string    `json:"error,omitempty"`
	PlannerDevice string    `json:"planner_device,omitempty"`
	PlannerOwner  string    `json:"planner_owner,omitempty"`
	PlannerModel  string    `json:"planner_model,omitempty"`
	SynthDevice   string    `json:"synth_device,omitempty"`
	SynthOwner    string    `json:"synth_owner,omitempty"`
	SynthModel    string    `json:"synth_model,omitempty"`
	Refs          []string  `json:"refs,omitempty"` // library entries the plan drew on
	Started       time.Time `json:"started"`
	Finished      time.Time `json:"finished,omitempty"`
	Tokens        int       `json:"tokens,omitempty"`
	Credits       float64   `json:"credits,omitempty"`

	// The latest review (looping mode).
	ReviewerDevice string `json:"reviewer_device,omitempty"`
	ReviewerOwner  string `json:"reviewer_owner,omitempty"`
	ReviewerModel  string `json:"reviewer_model,omitempty"`

	// What running each round's result found (looping mode), and results cut
	// off at their model's output limit (any mode): facts, not a model's opinion.
	Checks []resultCheck `json:"checks,omitempty"`
	// A line for the reply, e.g. that a later round couldn't finish.
	Note string `json:"note,omitempty"`
	// This round's steps whose model stopped at its output limit.
	CutSteps []string `json:"cut_steps,omitempty"`
	// The round whose result the person got, when it isn't the last one.
	Kept int `json:"kept,omitempty"`

	// A pile of equal things: its steps are parts of it (hydra_pile.go).
	Pile *TaskPile `json:"pile,omitempty"`

	// Who repaired the script last (looping mode).
	MendDevice string `json:"mend_device,omitempty"`
	MendOwner  string `json:"mend_owner,omitempty"`
	MendModel  string `json:"mend_model,omitempty"`

	// The rounds its visual memory pictured, and where that is (hydra_vmc.go): only for a task started
	// from a chat whose visual memory is on.
	VMC    []TaskVMC `json:"vmc,omitempty"`
	VMCDir string    `json:"vmc_dir,omitempty"`
}

// roundResult is one round's finished result: what the next round works from,
// and what the person gets if no later round does better.
type roundResult struct {
	Round    int
	Text     string
	Check    resultCheck
	Critique string // what still needs work in it
	missed   bool   // a later round's edits to it changed nothing

	rec TaskRecord     // the task as it stood, for the plan and the models behind this result
	vmc *hydraVMCRound // what its visual memory found (hydra_vmc.go); nil without one
}

type taskEvent struct {
	Type      string      `json:"type"` // started, task, delta, done, error, cancelled
	TaskID    string      `json:"task_id,omitempty"`
	SessionID string      `json:"session_id,omitempty"`
	Task      *TaskRecord `json:"task,omitempty"`
	Content   string      `json:"content,omitempty"`
	Error     string      `json:"error,omitempty"`
}

type taskRun struct {
	id, sessionID string
	mu            sync.Mutex
	rec           TaskRecord
	final         strings.Builder
	subs          map[chan taskEvent]struct{}
	kinds         map[string]bool // see allKinds
	saved         string          // the best result so far, for the chat file: final may be a worse one
	finished      bool
	kept          bool // finished, and in its chat
	cancel        context.CancelFunc
	lastPush      time.Time
	vmc           *hydraVMC // the rounds kept in a visual memory (hydra_vmc.go); nil, as for every task before it, is none
}

type TaskManager struct {
	app  *App
	mu   sync.Mutex
	runs map[string]*taskRun

	hereMu  sync.Mutex
	waiting []*herePiece // pieces the network was asked to do (hydra_here.go)
	last    struct {     // the last piece this computer's own model did: of which task, and how long it took
		task string
		took time.Duration
	}
}

func NewTaskManager(app *App) *TaskManager {
	return &TaskManager{app: app, runs: map[string]*taskRun{}}
}

func (t *TaskManager) Get(id string) *taskRun {
	if id == "" {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.runs[id]
}

type taskReq struct {
	SessionID string `json:"session_id"`
	Goal      string `json:"goal"`
	Private   bool   `json:"private"`
	Loop      bool   `json:"loop"` // iterate until the result meets the goal

	history []ChatMessage // earlier messages in the chat, for context
	earlier string        // the same as whoever does a part of a pile of Hydra's has it (earlierWhole); "" for earlierWords
}

func (t *TaskManager) Start(req taskReq) (*taskRun, error) {
	goal := strings.TrimSpace(req.Goal)
	if goal == "" {
		return nil, errors.New("describe the task first")
	}
	store := t.app.sessions
	started, mine := t.app.gens.oneStart(req.SessionID)
	defer started()
	var sess *Session
	if req.SessionID != "" {
		if s, err := store.Get(req.SessionID); err == nil {
			sess = s
		}
	}
	if !mine {
		return nil, startedMeanwhile(sess)
	}
	if sess == nil {
		sess = store.New()
	}
	for _, m := range sess.Messages {
		if m.Status == "pending" && (t.app.gens.Get(m.GenID) != nil || t.Get(m.TaskID) != nil) {
			return nil, errors.New("a reply is still being written in this chat")
		}
	}
	if t.app.hydraLeads(sess.ID) {
		return nil, errHydraAtWork
	}
	if len(sess.Messages) == 0 || sess.Title == "New chat" {
		sess.Title = titleFrom(goal)
	}
	req.history = buildHistory(sess.Messages)
	now := time.Now()
	// Ask it to fix that's words leave the whole page to Chimera to ask for: a task's result isn't
	// edits put into the page, so the task is asked for it, and the message keeps the line, as a
	// chat's does (page_edit.go).
	user := SessionMessage{Role: "user", Content: goal, At: now, EditLine: wholePageLine(goal, false)}
	goal = withNotesLine(goal, user.EditLine)
	req.Goal = goal
	run := &taskRun{id: randomID(6), sessionID: sess.ID, subs: map[chan taskEvent]struct{}{}}
	run.vmc = newHydraVMC(t.app, sess, run.id, req)
	run.rec = TaskRecord{Goal: goal, Phase: "planning", Started: time.Now()}
	rec := run.rec
	sess.Messages = append(sess.Messages,
		user,
		SessionMessage{Role: "assistant", At: now, Status: "pending", TaskID: run.id, Task: &rec},
	)
	// Set cancel before the run is reachable, so a cancel can never find it unset. And reachable
	// before the chat is saved, as a reply is (GenManager.Start).
	ctx, cancel := context.WithCancel(context.Background())
	run.cancel = cancel
	t.mu.Lock()
	t.runs[run.id] = run
	t.mu.Unlock()
	if err := store.Save(sess); err != nil {
		cancel()
		t.mu.Lock()
		delete(t.runs, run.id)
		t.mu.Unlock()
		return nil, err
	}
	go func() {
		// An engine that started as someone typed to it, and that nothing has used, gives way, and
		// none starts from typing until the task ends: the task's models shouldn't load beside it.
		defer t.app.engines.HoldTypingStarts()()
		t.app.engines.StopAllTyped(ctx, nil, true)
		t.execute(ctx, run, req)
	}()
	return run, nil
}

func (r *taskRun) snapshot() TaskRecord {
	rec := r.rec
	rec.Steps = append([]hydraStep(nil), r.rec.Steps...)
	rec.Checks = append([]resultCheck(nil), r.rec.Checks...)
	rec.CutSteps = append([]string(nil), r.rec.CutSteps...)
	rec.VMC = append([]TaskVMC(nil), r.rec.VMC...)
	if r.rec.Pile != nil {
		p := *r.rec.Pile
		p.Back = append([]TaskPileBack(nil), p.Back...)
		rec.Pile = &p
	}
	return rec
}

// push sends the current task state to anyone watching.
func (r *taskRun) push(force bool) {
	r.mu.Lock()
	if !force && time.Since(r.lastPush) < 250*time.Millisecond {
		r.mu.Unlock()
		return
	}
	r.lastPush = time.Now()
	rec := r.snapshot()
	r.broadcastLocked(taskEvent{Type: "task", TaskID: r.id, Task: &rec})
	r.mu.Unlock()
}

func (r *taskRun) broadcastLocked(ev taskEvent) {
	for ch := range r.subs {
		select {
		case ch <- ev:
		default:
			close(ch)
			delete(r.subs, ch)
		}
	}
}

func (r *taskRun) Subscribe() ([]taskEvent, chan taskEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.snapshot()
	replay := []taskEvent{{Type: "started", TaskID: r.id, SessionID: r.sessionID}, {Type: "task", TaskID: r.id, Task: &rec}}
	if r.final.Len() > 0 {
		replay = append(replay, taskEvent{Type: "delta", TaskID: r.id, Content: r.final.String()})
	}
	if r.finished {
		ev := taskEvent{Type: "done", TaskID: r.id, Task: &rec}
		if rec.Phase == "error" {
			ev = taskEvent{Type: "error", TaskID: r.id, Task: &rec, Error: rec.Error}
		} else if rec.Phase == "cancelled" {
			ev = taskEvent{Type: "cancelled", TaskID: r.id, Task: &rec}
		}
		return append(replay, ev), nil
	}
	ch := make(chan taskEvent, 4096)
	r.subs[ch] = struct{}{}
	return replay, ch
}

func (r *taskRun) Unsubscribe(ch chan taskEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.subs, ch)
}

// CancelAll stops every running task (the app is quitting), which also stops
// any script a check is running.
func (t *TaskManager) CancelAll() {
	t.mu.Lock()
	runs := make([]*taskRun, 0, len(t.runs))
	for _, r := range t.runs {
		runs = append(runs, r)
	}
	t.mu.Unlock()
	for _, r := range runs {
		r.cancel()
	}
}

// waitKept waits, a moment at most, for the tasks CancelAll stopped to be in their chats.
func (t *TaskManager) waitKept(wait time.Duration) {
	for end := time.Now().Add(wait); len(t.going()) > 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
	}
}

func (t *TaskManager) Cancel(id string) error {
	run := t.Get(id)
	if run == nil {
		return errors.New("that task already finished")
	}
	// Cancelling the context stops every step: each step's followStep watches
	// the context and cancels its hub step, so nothing keeps running.
	run.cancel()
	return nil
}

// ---------- library lookups ----------

// librarySearch finds library entries relevant to a task (never flagged ones).
func (a *App) librarySearch(q string, limit int) []LibEntry {
	if !a.config().Joined() || strings.TrimSpace(q) == "" {
		return nil
	}
	c, err := a.node.client()
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := c.Library(ctx, libQuery{Q: q, Limit: limit, Full: true})
	if err != nil {
		return nil
	}
	// Only checked entries reach the models: an unreviewed entry could carry
	// instructions aimed at AI workers.
	var out []LibEntry
	for _, e := range res.Entries {
		if e.Status == "verified" && e.Kind != "plugin" { // plugins run as steps, not as text for models
			out = append(out, e)
		}
	}
	return out
}

// contextBlock gives the planner the recent conversation, so a long task can
// build on what was said before ("now turn that into a full app").
func contextBlock(history []ChatMessage) string {
	if len(history) == 0 {
		return ""
	}
	if len(history) > 6 {
		history = history[len(history)-6:]
	}
	var b strings.Builder
	b.WriteString("Earlier in this chat (for context only):\n")
	for _, m := range history {
		fmt.Fprintf(&b, "\n[%s]\n%s\n", m.Role, truncate(m.Content, 2500))
	}
	b.WriteString("\n---\nThe task:\n")
	return b.String()
}

func refsBlock(refs []LibEntry) string {
	if len(refs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nKnown-good references from your network's library, checked by the network (reuse them when they fit; ignore them when they don't):\n")
	for _, e := range refs {
		fmt.Fprintf(&b, "\n--- %s (%s) ---\n%s\n%s\n", e.Title, e.Kind, e.Summary, truncate(e.Content, 3000))
	}
	return b.String()
}

// ---------- running a task ----------

const hydraMaxRounds = 6 // cap on iterate-until-done rounds

func (t *TaskManager) execute(ctx context.Context, run *taskRun, req taskReq) {
	defer t.finish(run)
	if t.pile(ctx, run, req) { // the same job for many things: that goes another way (hydra_pile.go)
		return
	}

	rounds := 1
	if req.Loop {
		rounds = hydraMaxRounds
	}
	run.mu.Lock()
	run.rec.Rounds = rounds
	run.mu.Unlock()

	var best roundResult // what the next round works from
	room := synthRoom    // reply room for the combine; grows after a cut-off
	var prev resultCheck // the round before's check: the same fault twice ends the loop
	worse := 0           // rounds in a row that came out worse than best
	last := 0            // the last round that finished
	stop := func() {
		if run.round() != best.Round && best.grade() >= 0 {
			t.keepBest(run, best)
			run.mu.Lock()
			run.rec.Note = fmt.Sprintf("Stopped: this is round %d's result, the best so far.", best.Round)
			run.mu.Unlock()
		}
		run.mu.Lock()
		run.rec.Phase = "cancelled"
		run.mu.Unlock()
	}
loop:
	for round := 1; round <= rounds; round++ {
		if ctx.Err() != nil {
			stop()
			return
		}
		pass, term := t.onePass(ctx, run, req, round, best, room)
		switch term.Type {
		case "error":
			if round > 1 && best.Text != "" {
				// A later round couldn't finish: keep the best result so far
				// rather than lose it.
				t.keepRound(run, round, best, term.Error)
				best = roundResult{}
				break loop
			}
			t.fail(run, term.Error)
			return
		case "cancelled":
			stop()
			return
		}
		// Facts before opinions: a result that was cut off, or a script that
		// crashes, isn't done, whatever a review would say. A crash gets a few
		// quick repairs first: a whole round for one wrong name costs far more.
		chk := t.checkResult(ctx, run, req, round, pass)
		if pass.Short {
			room = cutRoom(pass.Tokens, room)
		}
		if chk.repairable() {
			pass, chk = t.mendScript(ctx, run, req, round, pass, chk)
		}
		last = round
		this := t.roundOf(run, round, pass.Text, chk)
		this.vmc = run.vmc.snap(ctx, t, run, req, round, best, pass, chk)
		if best.Round == 0 || (!pass.Unchanged && this.keptOver(best)) { // a tie goes to the later round, which saw the critique
			best, worse = this, 0
		} else {
			worse++
			best.missed = pass.Unchanged
			t.showResult(run, best.Text)
		}
		run.mu.Lock()
		run.saved = best.Text
		run.mu.Unlock()
		if ctx.Err() != nil {
			stop()
			return
		}
		if !req.Loop || round == rounds {
			break
		}
		next := loopNext(chk, prev)
		prev = chk
		if next == "stop" && pass.Unchanged { // the same fault, in the same text: another try at the edits may land
			next = "again"
		}
		if next == "stop" || worse == 2 { // another round won't fix it
			t.markStopped(run, round)
			break
		}
		if next == "again" || worse > 0 {
			if worse == 0 {
				best.Critique = chk.Critique
			}
			run.mu.Lock()
			run.rec.Critique = best.Critique
			run.rec.ReviewerDevice, run.rec.ReviewerOwner, run.rec.ReviewerModel = "", "", "" // no review this round
			run.mu.Unlock()
			continue
		}
		// Review the result against the goal; stop early when it's good enough.
		v, revTerm := t.review(ctx, run, req, pass.Text)
		if ctx.Err() != nil {
			stop()
			return
		}
		if revTerm.Type != "" || v.Done {
			break
		}
		best.Critique = v.Critique + unsureLine(chk)
		run.mu.Lock()
		run.rec.Critique = best.Critique
		run.mu.Unlock()
	}

	if best.Round > 0 && best.Round != last {
		t.keepBest(run, best)
	}
	run.vmc.done(run, best)
	run.mu.Lock()
	run.rec.Phase = "done"
	run.mu.Unlock()
	run.push(true)
	t.save(run, false)
}

// planPrior is what the next round's planner is told came before: the last
// result, or, when the last round wrote nothing but has a critique (say its
// model stopped at its limit before writing any of the result), a line saying
// so, since the critique only goes to the planner with a previous result.
func planPrior(prior, critique string) string {
	if prior == "" && critique != "" {
		return "(nothing: the last round's result was empty)"
	}
	return prior
}

// grade is how far a round got. One with nothing in it is the worst of all.
func (r roundResult) grade() float64 {
	if strings.TrimSpace(r.Text) == "" {
		return -1
	}
	return r.Check.grade()
}

// roundOf records a finished round.
func (t *TaskManager) roundOf(run *taskRun, round int, text string, chk resultCheck) roundResult {
	run.mu.Lock()
	defer run.mu.Unlock()
	return roundResult{Round: round, Text: text, Check: chk, rec: run.snapshot()}
}

// round is the round the task has got to.
func (r *taskRun) round() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rec.Round
}

// showResult puts s in the reply.
func (t *TaskManager) showResult(run *taskRun, s string) {
	run.mu.Lock()
	defer run.mu.Unlock()
	run.final.Reset()
	run.final.WriteString(s)
	run.broadcastLocked(taskEvent{Type: "replay", TaskID: run.id, Content: s})
}

// keepBest makes r the task's result, with the plan and the combine behind it.
func (t *TaskManager) keepBest(run *taskRun, r roundResult) {
	t.showResult(run, r.Text)
	run.mu.Lock()
	defer run.mu.Unlock()
	from := r.rec
	run.rec.hydraPlan, run.rec.CutSteps = from.hydraPlan, from.CutSteps
	run.rec.PlannerDevice, run.rec.PlannerOwner, run.rec.PlannerModel = from.PlannerDevice, from.PlannerOwner, from.PlannerModel
	run.rec.SynthDevice, run.rec.SynthOwner, run.rec.SynthModel = from.SynthDevice, from.SynthOwner, from.SynthModel
	run.rec.MendDevice, run.rec.MendOwner, run.rec.MendModel = from.MendDevice, from.MendOwner, from.MendModel
	run.rec.Kept = r.Round
	run.rec.Note = fmt.Sprintf("This is round %d's result: the rounds after it didn't improve on it.", r.Round)
}

// keepRound ends the task on the best result so far after round failed.
func (t *TaskManager) keepRound(run *taskRun, round int, best roundResult, errMsg string) {
	log.Printf("hydra: round %d didn't finish (%s); keeping round %d's result", round, errMsg, best.Round)
	t.keepBest(run, best)
	run.mu.Lock()
	run.rec.Note = fmt.Sprintf("Round %d couldn't finish (%s), so this is round %d's result.", round, strings.TrimSuffix(errMsg, "."), best.Round)
	run.mu.Unlock()
}

// onePass does one plan -> run -> combine cycle and returns the combined
// result. A non-empty term (error/cancelled) means the pass didn't finish.
// base is the result this round improves (empty on the first), and room is the
// reply room the combine gets.
func (t *TaskManager) onePass(ctx context.Context, run *taskRun, req taskReq, round int, base roundResult, room int) (passResult, genEvent) {
	a := t.app
	base = run.vmc.withBrief(base) // its visual memory's record after the critique, when it keeps one
	prior, critique := planPrior(base.Text, base.Critique), base.Critique
	setPhase := func(p string) {
		run.mu.Lock()
		run.rec.Phase, run.rec.Round = p, round
		run.mu.Unlock()
		run.push(true)
		t.save(run, false)
	}
	setPhase("planning")

	// 1. Plan on Hydra 1.0, or the biggest model available. On a later round,
	// build on the previous attempt and the review's critique instead of
	// starting over.
	useful := usefulRefs(a.librarySearch(req.Goal, 3))
	if round == 1 {
		run.mu.Lock()
		for _, e := range useful {
			run.rec.Refs = append(run.rec.Refs, e.Title)
		}
		run.mu.Unlock()
	}
	planReq := planRequest(req, round, prior, critique, useful)
	first := planReq
	if planReq.PreferModel == "" {
		first = planByAnother(planReq, req.Goal)
	}
	plan, planEv, ok := t.askPlanner(ctx, run, first)
	if !ok && ctx.Err() == nil && (planEv.Type == "done" || planEv.Type != "cancelled" && isHelperModel(planEv.Model)) {
		// Second chance: the plan couldn't be read (or the helper's step failed),
		// so ask the biggest model once before giving up.
		log.Printf("hydra: %s didn't return a usable plan; asking the biggest model", planEv.Model)
		plan, planEv, ok = t.askPlanner(ctx, run, planByAnother(planReq, req.Goal))
	}
	if planEv.Type == "error" || planEv.Type == "cancelled" {
		return passResult{}, planEv
	}
	if !ok {
		return passResult{}, genEvent{Type: "error", Error: "The planner didn't return a usable plan. Try again, or rephrase the task."}
	}
	plan = cleanPlan(plan)
	run.mu.Lock()
	run.rec.hydraPlan = plan
	run.rec.CutSteps = nil
	run.rec.SynthDevice, run.rec.SynthOwner, run.rec.SynthModel = "", "", ""
	run.rec.MendDevice, run.rec.MendOwner, run.rec.MendModel = "", "", ""
	run.addKinds(plan)
	run.mu.Unlock()
	setPhase("working")
	// A later round changes a script in place: a rewrite brings new faults, and
	// a script that was cut off is the exception, having no end to keep.
	_, script, _ := pickScript(run.allKinds(), base.Text)
	editing := script != "" && base.Check.Outcome != "cut_off"

	// 2. Run the steps, in parallel where they don't depend on each other. A
	// lone step writes the result itself, so after a cut-off it gets the room.
	stepRoom := 4096
	if len(plan.Steps) == 1 {
		stepRoom = max(stepRoom, room)
	}
	parallel := a.parallelism(req.Private)
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for ctx.Err() == nil {
		ready, remaining := t.readySteps(run)
		if remaining == 0 {
			break
		}
		if len(ready) == 0 {
			select {
			case <-ctx.Done():
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		select { // wait for a free slot before starting the next step
		case sem <- struct{}{}:
		case <-ctx.Done():
			continue
		}
		idx := ready[0]
		run.mu.Lock()
		run.rec.Steps[idx].Status = "running"
		run.rec.Steps[idx].Started = time.Now()
		run.mu.Unlock()
		run.push(true)
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			t.runStep(ctx, run, i, req.Private, stepRoom, earlierForWorker(base, editing), workerPrefer(len(plan.Steps), editing))
		}(idx)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return passResult{}, genEvent{Type: "cancelled"}
	}

	// 3. Combine the pieces into one result.
	rec := run.snapshot()
	done := 0
	for _, s := range rec.Steps {
		if s.Status == "done" || s.Status == "library" {
			done++
		}
	}
	if done == 0 {
		return passResult{}, genEvent{Type: "error", Error: "None of the steps finished. " + firstFailure(rec.Steps)}
	}
	resetFinal := func(s string) {
		run.mu.Lock()
		run.final.Reset()
		run.final.WriteString(s)
		run.broadcastLocked(taskEvent{Type: "replay", TaskID: run.id, Content: s})
		run.mu.Unlock()
	}
	if len(rec.Steps) == 1 && !editing {
		s := rec.Steps[0]
		resetFinal(s.Output)
		cut := contains(rec.CutSteps, s.ID)
		return passResult{Text: s.Output, Cut: cut, Short: cut, Model: s.Model, Tokens: s.Tokens}, genEvent{}
	}
	setPhase("combining")
	if !editing {
		resetFinal("") // a new round's result replaces the last one
	}
	var parts strings.Builder
	fmt.Fprintf(&parts, "Task from the person: %s\n\nProject: %s\n%s\n\n", rec.Goal, rec.Title, rec.Summary)
	if base.Text != "" {
		fmt.Fprintf(&parts, "The result so far:\n%s\n\nWhat still needs work:\n%s\n\n", truncate(base.Text, earlierLimit), base.Critique)
	}
	if base.missed {
		parts.WriteString("Your last edits changed nothing: copy each FIND from the result exactly as it stands.\n\n")
	}
	parts.WriteString("The workers' outputs:\n")
	outs := make([]string, len(rec.Steps))
	sizes := make([]int, len(rec.Steps))
	for i, s := range rec.Steps {
		outs[i] = s.Output
		if s.Status == "failed" {
			outs[i] = "(this step failed: " + s.Error + ")"
		}
		sizes[i] = len(outs[i])
	}
	limit := pieceCap(sizes, 60000)
	for i, s := range rec.Steps {
		fmt.Fprintf(&parts, "\n## Step %d: %s\n%s\n", i+1, s.Title, truncate(outs[i], limit))
	}
	system := synthPrompt(rec.Kind)
	if editing {
		system = synthEditPrompt
	}
	system += a.namesBlock(ctx, rec.Kind, rec.hydraPlan, rec.Goal)
	synthMsgs := []ChatMessage{{Role: "system", Content: system}, {Role: "user", Content: parts.String()}}
	need := historyTokens(synthMsgs)
	synthReq := submitReq{Private: req.Private, Messages: synthMsgs, Prefer: "largest", TaskWork: true,
		NeedCtx: a.roomOf(need+room, need+resultRoom(editing, sizes, limit, room)), Purpose: "Hydra: combining (round " + itoaSmall(round) + ")"}
	if room > synthRoom {
		// The last combine stopped at its output limit: let this one write more.
		synthReq.Options = map[string]any{"num_predict": room}
	}
	var edits strings.Builder // edits are no use to read: the reply keeps showing the result till they're in
	synthEv := t.prompt(ctx, synthReq,
		func(ev genEvent) {
			run.mu.Lock()
			switch {
			case ev.Type == "assigned":
				run.rec.SynthDevice, run.rec.SynthOwner, run.rec.SynthModel = deviceLabelGo(ev), ev.Owner, ev.Model
			case editing && ev.Type == "delta":
				edits.WriteString(ev.Content)
			case editing && (ev.Type == "replay" || ev.Type == "requeued"):
				edits.Reset()
				edits.WriteString(ev.Content)
			case ev.Type == "delta":
				run.final.WriteString(ev.Content)
				run.broadcastLocked(taskEvent{Type: "delta", TaskID: run.id, Content: ev.Content})
			case ev.Type == "replay" || ev.Type == "requeued":
				run.final.Reset()
				run.final.WriteString(ev.Content)
				run.broadcastLocked(taskEvent{Type: "replay", TaskID: run.id, Content: ev.Content})
			}
			run.mu.Unlock()
			if ev.Type == "assigned" {
				run.push(true)
			}
		})
	if synthEv.Type == "error" || synthEv.Type == "cancelled" {
		return passResult{}, synthEv
	}
	short := synthEv.DoneReason == "length"
	cut, unchanged := short, false
	if editing {
		text, whole := editedResult(base.Text, edits.String(), run.allKinds())
		resetFinal(text)
		unchanged = text == base.Text && !whole
		cut = short && (whole || unchanged) // edits that stopped early leave a whole script, without the last ones
	}
	run.mu.Lock()
	run.rec.Tokens += synthEv.Tokens
	run.rec.Credits += synthEv.Credits
	pass := passResult{Text: run.final.String(), Cut: cut, Short: short, Unchanged: unchanged, Model: run.rec.SynthModel, Tokens: synthEv.Tokens}
	run.mu.Unlock()
	return pass, genEvent{}
}

// workerPrefer says how a step should be routed: a piece goes to whichever
// computer will do it soonest, but a lone step with no combine after it is the
// whole answer, so it goes by quality like one.
func workerPrefer(steps int, editing bool) string {
	if steps == 1 && !editing {
		return ""
	}
	return "worker"
}

// earlierLimit is how much of the result so far a later round's workers and
// combine see. The planner's is shorter: Hydra 1.0 was trained on it.
const earlierLimit = 40000

// earlierForWorker is what a later round's worker is told about the result it
// improves. Without it a worker only has the planner's words, writes its piece
// from nothing, and the round rewrites what already worked.
func earlierForWorker(base roundResult, editing bool) string {
	if base.Text == "" {
		return ""
	}
	how := "Keep what already works."
	if editing {
		how = "Don't write it out again: write only the code your step adds or changes, and say where it goes."
	}
	return fmt.Sprintf("\n\n---\nThis round improves an earlier result. %s\n\nThe result so far:\n%s\n\nWhat still needs work:\n%s",
		how, truncate(base.Text, earlierLimit), base.Critique)
}

// pieceCap is the length each of the pieces can have for them to fit in limit
// together: the shortest stay whole, and only the longest are cut.
func pieceCap(sizes []int, limit int) int {
	sorted := slices.Sorted(slices.Values(sizes))
	left := limit
	for i, n := range sorted {
		if rest := len(sorted) - i; n*rest > left {
			return left / rest
		}
		left -= n
	}
	return limit
}

// resultRoom is the room a combine's reply takes, in tokens: the result holds what its pieces hold, and a model thinks
// a little before it writes. room, what it had whatever they held, is the least (a hundred answered mails, or a long
// report, broke off there), and enough for the edits of a later round.
func resultRoom(editing bool, sizes []int, limit, room int) int {
	if editing {
		return room
	}
	n := 0
	for _, s := range sizes {
		n += min(s, limit) / 3 // as estimateTokens counts
	}
	return max(room, n+n/4)
}

// roomOf is the context a combine asks for: want tokens, or what the biggest model has that could do it with least, if
// that's less. One half as big that has all it wants is better, since a result that breaks off near its end is no use.
func (a *App) roomOf(least, want int) int {
	var able []ModelInfo
	top := ModelInfo{}
	for _, m := range append(a.annotate(a.ollama.State().Models), a.node.othersModels()...) {
		if !m.ForChat() || !autoPick(m) || m.Remote != "" || m.Fits == "too_big" || m.Fault != "" || m.CtxMax < least {
			continue
		}
		able = append(able, m)
		if m.ParamsB > top.ParamsB {
			top = m
		}
	}
	if len(able) == 0 || slices.ContainsFunc(able, func(m ModelInfo) bool { return m.CtxMax >= want && 2*m.ParamsB >= top.ParamsB }) {
		return want
	}
	return top.CtxMax
}

// usefulRefs is the library entries good enough to show the planner.
func usefulRefs(refs []LibEntry) []LibEntry {
	var useful []LibEntry
	for _, e := range refs {
		if e.Score >= 0.3 {
			useful = append(useful, e)
		}
	}
	return useful
}

// planRequest is the step that plans a round: the task, after the chat before it;
// on a later round, the previous result (prior) and what still needs work, so the
// plan builds on it instead of starting over; then the useful references.
// chimera --hydra-plan-request prints it too.
func planRequest(req taskReq, round int, prior, critique string, useful []LibEntry) submitReq {
	userMsg := contextBlock(req.history) + req.Goal
	if prior != "" {
		userMsg += "\n\n---\nThe previous attempt produced this result:\n" + truncate(prior, 12000) +
			"\n\nWhat still needs work:\n" + critique +
			"\n\nPlan the steps to improve it into a result that fully meets the task. Reuse what already works; only redo what needs it."
	}
	userMsg += refsBlock(useful)
	planMsgs := []ChatMessage{{Role: "system", Content: hydraPlannerPrompt}, {Role: "user", Content: userMsg}}
	planReq := submitReq{Private: req.Private, Messages: planMsgs, Prefer: "largest", TaskWork: true,
		Format: json.RawMessage(`"json"`), NeedCtx: historyTokens(planMsgs) + planRoom, Purpose: "Hydra: planning (round " + itoaSmall(round) + ")"}
	planReq.PreferModel = helperFor(planReq.NeedCtx) // Hydra 1.0 when it's around and the plan fits it
	return planReq
}

// planByAnother is a planning request for a model that isn't Hydra 1.0, when the text is too long for that or its plan
// can't be read. Left to itself such a model thinks the whole task through first, and it copies the text into its steps,
// since the prompt Hydra was trained on says that a worker sees nothing else. On Dec 24 2026 one filled its window that
// way over 96 mails in five minutes, and the task ended without a plan. So it doesn't think, knows that every worker
// has the text, and stops after planMost tokens.
func planByAnother(req submitReq, goal string) submitReq {
	req.PreferModel, req.Think = "", "off"
	req.Options = map[string]any{"num_predict": planMost}
	req.NeedCtx += planMost - planRoom
	if taskForWorker(goal) != "" {
		req.Messages = slices.Clone(req.Messages)
		req.Messages[0].Content += planLongText
	}
	return req
}

// readPlan reads a planner's reply: a plan with at least one step, not yet cleaned.
func readPlan(reply string) (hydraPlan, bool) {
	var plan hydraPlan
	if !extractJSON(reply, &plan) || len(plan.Steps) == 0 {
		return hydraPlan{}, false
	}
	return plan, true
}

// askPlanner sends one planning request and reads the plan. The returned
// event's Model is the model that was assigned the step ("" if none was).
func (t *TaskManager) askPlanner(ctx context.Context, run *taskRun, req submitReq) (hydraPlan, genEvent, bool) {
	text, ev := t.planText(ctx, run, req)
	if ev.Type != "done" {
		return hydraPlan{}, ev, false
	}
	plan, ok := readPlan(text)
	return plan, ev, ok
}

// planText sends one planning request, which the card shows as who plans, and gives what came back.
func (t *TaskManager) planText(ctx context.Context, run *taskRun, req submitReq) (string, genEvent) {
	var planText strings.Builder
	model := ""
	run.mu.Lock() // a second ask starts unassigned, not still showing the first one's model
	run.rec.PlannerDevice, run.rec.PlannerOwner, run.rec.PlannerModel = "", "", ""
	run.mu.Unlock()
	ev := t.prompt(ctx, req, func(ev genEvent) {
		switch ev.Type {
		case "assigned":
			model = ev.Model
			run.mu.Lock()
			run.rec.PlannerDevice, run.rec.PlannerOwner, run.rec.PlannerModel = deviceLabelGo(ev), ev.Owner, ev.Model
			run.mu.Unlock()
			run.push(false)
		case "delta":
			planText.WriteString(ev.Content)
		case "replay":
			planText.Reset()
			planText.WriteString(ev.Content)
		case "requeued":
			planText.Reset()
		}
	})
	ev.Model = model
	run.mu.Lock()
	run.rec.Tokens += ev.Tokens
	run.rec.Credits += ev.Credits
	run.mu.Unlock()
	return planText.String(), ev
}

type reviewVerdict struct {
	Done     bool   `json:"done"`
	Score    int    `json:"score"`
	Critique string `json:"critique"`
}

// review asks whether the result fully meets the goal: Hydra 1.0 when it's
// around and the result is short enough for it, otherwise the biggest model.
func (t *TaskManager) review(ctx context.Context, run *taskRun, req taskReq, result string) (reviewVerdict, genEvent) {
	run.mu.Lock()
	run.rec.Phase = "reviewing"
	run.rec.ReviewerDevice, run.rec.ReviewerOwner, run.rec.ReviewerModel = "", "", "" // not last round's
	run.mu.Unlock()
	run.push(true)
	revReq := reviewRequest(req, result)
	v, ev, ok := t.askReviewer(ctx, run, revReq)
	if !ok && ev.Type != "cancelled" && ctx.Err() == nil && revReq.PreferModel != "" && isHelperModel(ev.Model) {
		// Second chance: the helper's verdict couldn't be read (or its step
		// failed), so ask the biggest model once.
		log.Printf("hydra: %s didn't return a usable review; asking the biggest model", ev.Model)
		revReq.PreferModel = ""
		v, ev, ok = t.askReviewer(ctx, run, revReq)
	}
	if ev.Type == "error" || ev.Type == "cancelled" {
		return reviewVerdict{Done: true}, ev // can't review: treat current result as final
	}
	if !ok {
		return reviewVerdict{Done: true}, genEvent{} // unparseable: stop with what we have
	}
	return v, genEvent{}
}

// reviewRequest is the step that reviews a result.
func reviewRequest(req taskReq, result string) submitReq {
	msgs := []ChatMessage{
		{Role: "system", Content: hydraReviewPrompt},
		{Role: "user", Content: "The task:\n" + req.Goal + "\n\nThe result so far:\n" + truncate(result, 40000)},
	}
	revReq := submitReq{Private: req.Private, Messages: msgs, Prefer: "largest", TaskWork: true,
		Format: json.RawMessage(`"json"`), NeedCtx: historyTokens(msgs) + 1024, Purpose: "Hydra: reviewing the result"}
	revReq.PreferModel = helperForReview(revReq.NeedCtx)
	return revReq
}

// askReviewer sends one review request and reads the verdict. The returned
// event's Model is the model that was assigned the step ("" if none was).
func (t *TaskManager) askReviewer(ctx context.Context, run *taskRun, req submitReq) (reviewVerdict, genEvent, bool) {
	var out strings.Builder
	model := ""
	run.mu.Lock() // a second ask starts unassigned, not still showing the first one's model
	run.rec.ReviewerDevice, run.rec.ReviewerOwner, run.rec.ReviewerModel = "", "", ""
	run.mu.Unlock()
	ev := t.prompt(ctx, req, func(ev genEvent) {
		switch ev.Type {
		case "assigned":
			model = ev.Model
			run.mu.Lock()
			run.rec.ReviewerDevice, run.rec.ReviewerOwner, run.rec.ReviewerModel = deviceLabelGo(ev), ev.Owner, ev.Model
			run.mu.Unlock()
			run.push(false)
		case "delta":
			out.WriteString(ev.Content)
		case "replay", "requeued":
			out.Reset()
			out.WriteString(ev.Content)
		}
	})
	ev.Model = model
	run.mu.Lock()
	run.rec.Tokens += ev.Tokens
	run.rec.Credits += ev.Credits
	run.mu.Unlock()
	if ev.Type != "done" {
		return reviewVerdict{}, ev, false
	}
	v, ok := readReview(out.String())
	return v, ev, ok
}

// readReview reads a reviewer's reply. A score that isn't a whole number makes it
// unreadable, as anything else that doesn't fit reviewVerdict does.
func readReview(reply string) (reviewVerdict, bool) {
	var v reviewVerdict
	if !extractJSON(reply, &v) {
		return reviewVerdict{}, false
	}
	return v, true
}

func itoaSmall(n int) string { return string(rune('0' + n%10)) }

func deviceLabelGo(ev genEvent) string {
	if ev.Local {
		return ev.DeviceName + " (here)"
	}
	return ev.DeviceName
}

// strongMatch is true when a verified library entry is clearly what a step
// asks for: a high search score, the right kind, and every word of the
// entry's title appearing in the step.
func strongMatch(step hydraStep, e LibEntry) bool {
	if e.Status != "verified" || e.Score < 0.85 {
		return false
	}
	if !(step.Kind == "code" && e.Kind == "snippet") && !(step.Kind == "blender" && e.Kind == "blender") {
		return false
	}
	text := strings.ToLower(step.Title + " " + step.Instructions)
	words := tokenize(e.Title)
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

func firstFailure(steps []hydraStep) string {
	for _, s := range steps {
		if s.Error != "" {
			return "First problem: " + s.Error
		}
	}
	return ""
}

// parallelism is how many steps to run at once: one per lending device, up to 4.
func (a *App) parallelism(private bool) int { return clampInt(a.places(private), 1, 4) }

func cleanPlan(p hydraPlan) hydraPlan {
	if len(p.Steps) > 8 {
		p.Steps = p.Steps[:8]
	}
	kinds := map[string]bool{"code": true, "writing": true, "research": true, "blender": true, "general": true}
	if !kinds[p.Kind] {
		p.Kind = "general"
	}
	ids := map[string]bool{}
	for i := range p.Steps {
		s := &p.Steps[i]
		if s.ID == "" || ids[s.ID] {
			s.ID = fmt.Sprintf("s%d", i+1)
		}
		ids[s.ID] = true
		if !kinds[s.Kind] {
			s.Kind = p.Kind
		}
		if strings.TrimSpace(s.Title) == "" {
			s.Title = fmt.Sprintf("Step %d", i+1)
		}
		if strings.TrimSpace(s.Instructions) == "" {
			s.Instructions = s.Title
		}
		s.Status = "waiting"
	}
	// Keep only dependencies on earlier steps: that rules out cycles.
	seen := map[string]bool{}
	for i := range p.Steps {
		var deps []string
		for _, d := range p.Steps[i].DependsOn {
			if seen[d] {
				deps = append(deps, d)
			}
		}
		p.Steps[i].DependsOn = deps
		seen[p.Steps[i].ID] = true
	}
	if strings.TrimSpace(p.Title) == "" {
		p.Title = "Long task"
	}
	return p
}

// readySteps returns waiting steps whose dependencies have finished.
func (t *TaskManager) readySteps(run *taskRun) ([]int, int) {
	run.mu.Lock()
	defer run.mu.Unlock()
	status := map[string]string{}
	for _, s := range run.rec.Steps {
		status[s.ID] = s.Status
	}
	var ready []int
	remaining := 0
	for i, s := range run.rec.Steps {
		if s.Status == "waiting" || s.Status == "running" {
			remaining++
		}
		if s.Status != "waiting" {
			continue
		}
		ok := true
		for _, d := range s.DependsOn {
			if st := status[d]; st == "waiting" || st == "running" {
				ok = false
			}
		}
		if ok {
			ready = append(ready, i)
		}
	}
	return ready, remaining
}

func (t *TaskManager) runStep(ctx context.Context, run *taskRun, i int, private bool, room int, earlier, prefer string) {
	a := t.app
	run.mu.Lock()
	rec := run.snapshot()
	step := rec.Steps[i]
	run.mu.Unlock()

	update := func(fn func(s *hydraStep)) {
		run.mu.Lock()
		fn(&run.rec.Steps[i])
		run.mu.Unlock()
		run.push(false)
	}

	// Reuse a known-good library entry outright when it clearly matches:
	// no model needed for something the network already has working code for.
	if hits := a.librarySearch(step.Title, 1); len(hits) > 0 && strongMatch(step, hits[0]) {
		top := hits[0]
		if c, err := a.node.client(); err == nil {
			cctx, cc := context.WithTimeout(context.Background(), 4*time.Second)
			_ = c.LibraryUsed(cctx, top.ID)
			cc()
		}
		update(func(s *hydraStep) {
			s.Status, s.FromLibrary, s.Finished = "library", top.Title, time.Now()
			s.Output = "```" + top.Language + "\n" + top.Content + "\n```"
		})
		run.push(true)
		return
	}
	// Otherwise relevant entries go to the worker as references.
	var useful []LibEntry
	for _, e := range a.librarySearch(step.Title+" "+step.Instructions, 2) {
		if e.Score >= 0.3 {
			useful = append(useful, e)
		}
	}

	var user strings.Builder
	task := taskForWorker(rec.Goal)
	user.WriteString(task)
	user.WriteString(step.Instructions)
	for _, dep := range step.DependsOn {
		for _, s := range rec.Steps {
			if s.ID == dep {
				out := s.Output
				if s.Status == "failed" {
					out = "(that step failed; make reasonable assumptions)"
				}
				fmt.Fprintf(&user, "\n\nOutput from the step \"%s\":\n%s", s.Title, truncate(out, 8000))
			}
		}
	}
	user.WriteString(earlier)
	msgs := []ChatMessage{{Role: "system", Content: workerPrompt(rec.hydraPlan, step) + refsBlock(useful) + a.namesBlock(ctx, step.Kind, rec.hydraPlan, rec.Goal)}, {Role: "user", Content: user.String()}}
	need := historyTokens(msgs) + room
	if task != "" {
		need += taskThinkRoom
	}
	var out strings.Builder
	var lastErr, think string
	if task != "" {
		think = "low" // it has the text to work through; an engine alone would think nothing, and some models their window full
	}
	for attempt := 0; attempt < 2; attempt++ {
		out.Reset()
		stepReq := submitReq{Private: private, Messages: msgs, Prefer: prefer, NeedCtx: need, Think: think, TaskWork: true,
			TaskID: run.id, Purpose: fmt.Sprintf("Hydra: step %d of %d", i+1, len(rec.Steps))}
		if room > synthRoom {
			stepReq.Options = map[string]any{"num_predict": room} // the last round's result stopped at its limit
		}
		ev := t.prompt(ctx, stepReq,
			func(ev genEvent) {
				switch ev.Type {
				case "assigned":
					update(func(s *hydraStep) { s.Device, s.Owner, s.Model, s.Local = ev.DeviceName, ev.Owner, ev.Model, ev.Local })
				case "note":
					update(func(s *hydraStep) { s.Note = ev.Reason })
				case "too":
					update(func(s *hydraStep) { s.Too = ev.Local })
				case "delta":
					out.WriteString(ev.Content)
					update(func(s *hydraStep) { s.Output = out.String() })
				case "replay", "requeued":
					out.Reset()
					out.WriteString(ev.Content)
					update(func(s *hydraStep) { s.Output = out.String() })
				}
			})
		switch ev.Type {
		case "done":
			if strings.TrimSpace(out.String()) == "" {
				// It thought and stopped, or said nothing at all. Taken for done, its piece was missing from the
				// result without a word; so it's asked once more, without thinking, and then it has failed.
				lastErr, think = "it gave back nothing", "off"
				run.mu.Lock()
				run.rec.Tokens += ev.Tokens
				run.rec.Credits += ev.Credits
				run.mu.Unlock()
				continue
			}
			update(func(s *hydraStep) {
				s.Status, s.Output, s.Finished, s.Too = "done", out.String(), time.Now(), false
				s.Tokens, s.TokS, s.Credits, s.Free = ev.Tokens, ev.TokPerSec, ev.Credits, ev.Free
			})
			run.mu.Lock()
			run.rec.Tokens += ev.Tokens
			run.rec.Credits += ev.Credits
			if ev.DoneReason == "length" { // its model stopped at its output limit
				run.rec.CutSteps = append(run.rec.CutSteps, step.ID)
			}
			run.mu.Unlock()
			run.push(true)
			return
		case "cancelled":
			update(func(s *hydraStep) { s.Status, s.Error = "failed", "cancelled" })
			return
		}
		lastErr = ev.Error
		if ctx.Err() != nil {
			break
		}
	}
	update(func(s *hydraStep) { s.Status, s.Error, s.Finished = "failed", lastErr, time.Now() })
	run.push(true)
}

func (t *TaskManager) stopped(run *taskRun, ev genEvent) bool {
	switch ev.Type {
	case "error":
		t.fail(run, ev.Error)
		return true
	case "cancelled":
		run.mu.Lock()
		run.rec.Phase = "cancelled"
		run.mu.Unlock()
		return true
	}
	return false
}

func (t *TaskManager) fail(run *taskRun, msg string) {
	run.mu.Lock()
	run.rec.Phase, run.rec.Error = "error", msg
	run.mu.Unlock()
	log.Printf("task %s: %s", run.id, msg)
}

func (t *TaskManager) finish(run *taskRun) {
	run.mu.Lock()
	if run.rec.Phase != "error" && run.rec.Phase != "cancelled" && run.rec.Phase != "done" {
		run.rec.Phase = "cancelled"
	}
	run.rec.Finished = time.Now()
	run.finished = true
	rec := run.snapshot()
	ev := taskEvent{Type: "done", TaskID: run.id, Task: &rec}
	switch rec.Phase {
	case "error":
		ev = taskEvent{Type: "error", TaskID: run.id, Task: &rec, Error: rec.Error}
	case "cancelled":
		ev = taskEvent{Type: "cancelled", TaskID: run.id, Task: &rec}
	}
	run.broadcastLocked(ev)
	for ch := range run.subs {
		close(ch)
	}
	run.subs = map[chan taskEvent]struct{}{}
	run.mu.Unlock()
	t.keep(run, false)
}

// keep writes a finished task into its chat. When the chat can't be written (a full disk) it's tried again until it can,
// as a reply is (saveResult in chat.go): a window has it meanwhile, and quitting asks first.
func (t *TaskManager) keep(run *taskRun, again bool) {
	err := t.save(run, true)
	if err != nil && !again {
		log.Printf("saving task %s: %v", run.id, err)
	}
	if notWritten(err) && !errors.Is(err, os.ErrNotExist) {
		t.app.notify()
		time.AfterFunc(saveAgainIn, func() { t.keep(run, true) })
		return
	}
	run.mu.Lock()
	run.kept = true
	run.mu.Unlock()
	t.app.notify()
	time.AfterFunc(2*time.Minute, func() {
		t.mu.Lock()
		delete(t.runs, run.id)
		t.mu.Unlock()
	})
}

// save writes the task into its chat message. A finished one's trouble is keep's to tell of.
func (t *TaskManager) save(run *taskRun, final bool) error {
	run.mu.Lock()
	rec := run.snapshot()
	content := run.final.String()
	if !final && run.saved != "" { // if Chimera closes now, the best result is the one to find
		content = run.saved
	}
	run.mu.Unlock()
	update := t.app.sessions.UpdateQuietly
	if final {
		update = t.app.sessions.Update
	}
	_, err := update(run.sessionID, func(s *Session) {
		for i := range s.Messages {
			m := &s.Messages[i]
			if m.TaskID != run.id {
				continue
			}
			r := rec
			m.Task = &r
			m.Content = content
			m.Model = rec.SynthModel
			m.Device, m.Owner = rec.SynthDevice, rec.SynthOwner
			if m.Model == "" && len(rec.Steps) == 1 && rec.Steps[0].Model != "" {
				// One step: its worker wrote the answer (the planner, maybe the
				// helper model, only planned it).
				m.Model, m.Device, m.Owner = rec.Steps[0].Model, rec.Steps[0].Device, rec.Steps[0].Owner
			}
			if m.Model == "" && rec.Pile != nil {
				m.Model, m.Device, m.Owner = mostOfAll(rec.Steps)
			}
			if m.Model == "" {
				m.Model = rec.PlannerModel
			}
			m.Tokens, m.Credits = rec.Tokens, round2(rec.Credits)
			if final {
				switch rec.Phase {
				case "done":
					m.Status = ""
					switch c := finalCheck(rec); c.Outcome {
					case "cut_off":
						who := c.Model
						if who == "" {
							who = "the model"
						}
						m.Note = "This result was cut off: " + who + " stopped writing at its output limit, so the end is missing."
					case "failed":
						m.Note = fmt.Sprintf("This result's script still crashes in %s at line %d: %s", c.Runner, c.Line, sentence(c.Error))
					case "wrong_scene":
						m.Note = "This result's script runs, but its scene is wrong. " + c.Error
					case "unsure":
						if c.Error != "" {
							m.Note = fmt.Sprintf("This result's script stopped in %s at line %d: %s The check couldn't tell whether that's the script's fault.", c.Runner, c.Line, sentence(c.Error))
						}
					}
					if rec.Note != "" {
						m.Note = strings.TrimSpace(rec.Note + " " + m.Note)
					}
				case "cancelled":
					m.Status = "cancelled"
					m.Note = rec.Note
				default:
					m.Status, m.Error = "error", rec.Error
				}
				m.At = time.Now()
			}
		}
	})
	if err != nil && !final {
		log.Printf("saving task %s: %v", run.id, err)
	}
	return err
}
