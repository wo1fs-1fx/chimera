package main

// An orchestrator's run as a chat's reply (Dec 26 2026; "orchestra" with a message, for as long as "orchestrator" is on
// in the settings, which it isn't to begin with). The model that answers the chat leads. Before its reply it plans, the
// pieces are made and it writes the prompt for the build (orchestra_run.go); what came back and that prompt go after the
// person's message, in a line of Chimera's own that's kept with it, and the reply is written as any other is. When it's
// done, Chimera checks what was built, and it goes on from what's wrong, as it does from what Remus finds.
//
// Any model with Chimera's tools can lead: one of this computer's engines, or one in its Ollama with tools on. One that
// was trained for it (orchestra_model.go) is asked as it was trained.
//
// When no plan comes of it, the model does the whole thing by itself, and the reply says so.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

// OrchWork is what an orchestrator did for a reply, as the chat keeps it (SessionMessage.Orchestra). Or what other computers looked up for its page, a
// piece for each list (hydra_facts_reply.go).
type OrchWork struct {
	Run    string     `json:"run,omitempty"` // its record (orchestra_record.go)
	Title  string     `json:"title,omitempty"`
	Alone  string     `json:"alone,omitempty"` // why there are no pieces
	Pieces []OrchPart `json:"pieces,omitempty"`
	Rounds int        `json:"rounds,omitempty"` // how often what was built was checked
	Wrong  []string   `json:"wrong,omitempty"`  // what the last of those checks found

	// What its pieces' calls leave for the chat's later replies, as the calls of a reply's own rounds do: that something
	// came from the web, or from past the chat's folder (web_guard.go), the links that came with it, which read_url may
	// read, and the runs of scripts in the folder's runs/.
	Web   bool     `json:"web,omitempty"`
	Past  bool     `json:"past,omitempty"`
	Links []string `json:"links,omitempty"`
	Runs  []int    `json:"runs,omitempty"`
}

// piecesLinks are the links that came with what the pieces of a chat's earlier replies read.
func piecesLinks(msgs []SessionMessage) map[string]bool {
	out := map[string]bool{}
	for _, m := range msgs {
		if m.Orchestra != nil {
			for _, l := range m.Orchestra.Links {
				out[l] = true
			}
		}
	}
	return out
}

// OrchPart is one of its pieces.
type OrchPart struct {
	ID    string            `json:"id"`
	Title string            `json:"title,omitempty"`
	Who   string            `json:"who,omitempty"`
	State string            `json:"state"`
	Why   string            `json:"why,omitempty"`
	Files map[string]string `json:"files,omitempty"` // by path, with their sums: a later reply knows them for the chat's own
	Secs  float64           `json:"secs,omitempty"`

	// Of a list that's looked up: its own chat, with all of it, the computers that work for it, how it stands in a few words, and since when it's
	// been going (in milliseconds since 1970; 0 once it's over).
	Chat  string   `json:"chat,omitempty"`
	By    []string `json:"by,omitempty"`
	Says  string   `json:"says,omitempty"`
	Began int64    `json:"began,omitempty"`
}

// weight changes whenever something of it does that the chat should keep.
func (w *OrchWork) weight() (n int) {
	if w == nil {
		return 0
	}
	for _, p := range w.Pieces {
		n += 1 + len(p.State) + len(p.Who) + len(p.Files) + len(p.By) + len(p.Says)
	}
	if w.Web {
		n++
	}
	if w.Past {
		n++
	}
	return n + w.Rounds + len(w.Links) + len(w.Runs)
}

// orchFreeLeast is how many tokens the chat and its tools have to leave of the biggest window the model that leads can have.
const orchFreeLeast = 4_000

// orchReply is the run behind a reply (generation.orch).
type orchReply struct {
	req   chatReq
	again map[string]string // the files of replies this one is written in place of, with their sums: it may make them anew
	run   *orchRun          // nil until it begins
	began time.Time
	built time.Time // its pieces were over, and it began to build

	ownJobs, ownAssets bool // made for the run alone, and ended with it: the reply has none (a model in Ollama has neither)
}

// orchestratorTried stays false until the points of the orchestrator's first review are mended and it has run with real
// models (Dec 26 2026). Until then nobody can switch it on, whatever the settings say. The open programs it would work in
// (programs.go) don't wait for it: a chat can work in one.
var orchestratorTried = false

var errOrchestratorUntried = errors.New("the orchestrator is still in the making, so it can't be switched on yet")

// orchestraAsked is what a message that asks for an orchestrator needs to have.
func (g *GenManager) orchestraAsked(req chatReq) error {
	switch {
	case !req.Orchestra:
		return nil
	case !orchestratorTried:
		return errOrchestratorUntried
	case !g.app.config().Orchestrator:
		return errors.New("the orchestrator is switched off on this computer")
	case req.Twins:
		return errors.New("a reply has either the orchestrator or Romulus & Remus, not both")
	case len(req.Images) > 0:
		return errors.New("send the picture as one of the files")
	}
	return nil
}

// orchestrate has the pieces of a request made before its reply is written, when the message asked for that. It gives
// the chat as the reply is to be sent it, and run has what the pieces left behind.
func (g *GenManager) orchestrate(ctx context.Context, gen *generation, engine string, history []ChatMessage, run *engineRun) []ChatMessage {
	o := gen.orch
	if o == nil || ctx.Err() != nil || len(history) == 0 {
		return history
	}
	sess, err := g.app.sessions.Get(gen.sessionID)
	if err != nil {
		return history
	}
	name, req, thinks := g.app.engines.Name(engine), o.req, run.Thinking
	if words, ok := orchTrained(engine); ok {
		if thinks = "off"; words != orchPromptVersion {
			gen.addNote(fmt.Sprintf("%s was trained on version %d of what an orchestrator is told, and this Chimera has version %d, so its plans may be worse than they were.", name, words, orchPromptVersion))
		}
	}
	assets, jobs := run.Assets, run.Jobs
	if assets == nil {
		assets, o.ownAssets = g.newEngineAssets(gen, gen.sessionID, req), true
		assets.ctx = ctx
	}
	if jobs == nil {
		jobs, o.ownJobs = g.newEngineJobs(gen, name), true
	}
	say := func(s string) { gen.emit(genEvent{Type: "status", Reason: s}) }
	ts := &toolSet{app: g.app, engine: name, folder: run.Folder, set: toolSetVersion, status: func(string) {}, emit: gen.emit, offline: run.Offline, makeFolder: run.MakeFolder,
		wrote: maps.Clone(run.Wrote), before: run.Wrote, runs: maps.Clone(run.Runs), changes: slices.Clone(run.Changes), assets: assets, jobs: jobs,
		webLinks: webLinksIn(history), webBefore: run.ReadWeb, pastBefore: run.ReadPast, asked: run.Asked, permits: run.Permits, room: orchAnswerMax,
		noWeb: sess.NoWeb, inOllama: strings.HasPrefix(engine, ollamaEngine), newest: run.Newest, talk: history[:len(history)-1]}
	maps.Copy(ts.webLinks, run.WebLinks)
	if ts.wrote == nil {
		ts.wrote = map[string]string{}
	}
	for p, sum := range o.again {
		if ts.wrote[p] == "" {
			ts.wrote[p] = sum
		}
	}
	defer ts.finish()
	asked := orchRequestOf(sess, gen.id, run.Folder)
	r := &orchRun{app: g.app, ts: ts, permits: run.Permits, scope: req.pluginScope(), req: asked, again: slices.Collect(maps.Keys(o.again)), offWeb: sess.NoWeb, say: say, rec: newOrchRecord(name, gen.sessionID, asked),
		mind: g.app.orchMindOf(engine, thinks, historyTokens(history), gen.emit)}
	if model, in := strings.CutPrefix(engine, ollamaEngine); in {
		if m, sees := g.app.visionModel(model); sees && m.Name == model {
			r.eyes = model
		}
	}
	if top := g.app.engines.topWindow(engine); top > 0 {
		// What came back stays with the person's message, beside the chat, the tools and the prompt it writes. It has a third of
		// what those leave, and the build two: with 16K of window three long answers once left no room to build at all.
		kit := toolKit{set: cmp.Or(run.ToolSet, toolSetVersion), short: run.Short, names: run.ToolNames, cards: run.Cards}
		free := top - historyTokens(history) - estimateTokens(string(kit.defs())) - orchBriefRoom
		if run.Note != nil {
			free -= estimateTokens(*run.Note)
		}
		if free < orchFreeLeast {
			gen.addNote(name + " did this one by itself: its window has no room for what the pieces of a plan give back.")
			return history
		}
		r.room = min(orchBackMax, free) // characters: about three make a token
	}
	r.changed = func() { gen.emit(genEvent{Type: "orchestra", Orchestra: r.shows()}) }
	r.had.links, r.had.runs = maps.Clone(ts.webLinks), maps.Clone(ts.runs)
	o.run, o.began = r, time.Now()

	line, err := r.before(ctx)
	o.built = time.Now()
	r.takeOver()
	if line != "" {
		ts.keepRead(line) // what the pieces gave was read for this reply, not remembered (job_memory.go)
	}
	made := ts.changes[min(len(run.Changes), len(ts.changes)):]
	run.Folder, run.Wrote, run.Runs, run.Changes, run.After = ts.folder, ts.wrote, ts.runs, ts.changes, ts
	run.ReadWeb, run.ReadPast = ts.webRead(), ts.pastBefore || ts.pastSeen
	g.keepUndos(gen, made)
	r.moved()
	if ctx.Err() != nil {
		return history
	}
	switch {
	case err != nil:
		r.rec.Why = err.Error()
		gen.addNote(name + " did this one by itself: " + strings.TrimSuffix(err.Error(), ".") + ".")
		return history
	case line == "":
		return history // it chose to
	}
	now := r.shows()
	keep := func(s *Session) {
		for i := range s.Messages {
			if s.Messages[i].GenID == gen.id && i > 0 && s.Messages[i-1].Role == "user" {
				// Both at once: were Chimera ended before the reply is next saved, what the pieces read on the web would go
				// along with the chat, and nobody would know that it had read any.
				s.Messages[i-1].OrchLine, s.Messages[i].Orchestra = line, now
			}
		}
	}
	if _, err := g.app.sessions.Update(gen.sessionID, keep); err == nil {
		gen.emit(genEvent{Type: "attached"})
	}
	history = slices.Clone(history)
	history[len(history)-1].Content = withNotesLine(history[len(history)-1].Content, line)
	run.Twin, run.TwinSays = func(ctx context.Context, folder string, rounds []ToolRound, answer string, _ int, _ twinOnce) string {
		r.builtBy(rounds)
		return r.checkBuild(ctx, folder, answer)
	}, "Putting right what the check found…"
	return history
}

// keepUndos keeps what the pieces changed in files with the reply: that's where the person's Undo is, and the chat's later
// replies know of it.
func (g *GenManager) keepUndos(gen *generation, made []fileChange) {
	if len(made) == 0 {
		return
	}
	gen.mu.Lock()
	gen.undos = append(slices.Clone(gen.undos), made...)
	all := gen.undos
	gen.mu.Unlock()
	if _, err := g.app.sessions.Update(gen.sessionID, func(s *Session) {
		for i := range s.Messages {
			if m := &s.Messages[i]; m.GenID == gen.id && m.Role == "assistant" {
				m.Undos = slices.Clone(all)
			}
		}
	}); err != nil {
		log.Printf("orchestra: what the pieces changed isn't kept with the reply: %v", err)
	}
}

// orchestrated ends the run behind a reply, and keeps it. The reply's own end may be changed: an answer that Chimera's
// checks were about stands when none came after it.
func (g *GenManager) orchestrated(ctx context.Context, gen *generation, final genEvent) genEvent {
	o := gen.orch
	if o == nil || o.run == nil {
		return final
	}
	r := o.run
	if o.ownJobs {
		final = r.ts.jobs.settle(ctx, final)
	}
	if o.ownAssets {
		final = r.ts.assets.settle(ctx, final)
	}
	content, thinking, _ := gen.Snapshot()
	rounds := gen.Rounds()
	if final.Type != "done" || final.DoneReason == "length" || strings.TrimSpace(content) == "" {
		for _, x := range slices.Backward(rounds) {
			if x.goneOver() {
				content = x.Text
				gen.emit(genEvent{Type: "replay", Content: content, Thinking: thinking})
				break
			}
		}
	}
	b := &r.rec.Built
	b.Answer, b.Ended, b.Tokens = content, final.Type, final.Tokens
	r.rec.Secs = time.Since(o.began).Seconds()
	if !o.built.IsZero() {
		b.Secs = time.Since(o.built).Seconds()
	}
	if final.Type == "done" && final.DoneReason == "length" {
		b.Ended = "length"
	}
	if final.Type == "error" {
		r.rec.Why = firstOf(final.Error, "it failed")
	}
	folder := r.ts.folder
	for _, rel := range twinWrote(rounds) {
		if data, err := readInside(folder, rel); err == nil {
			f := orchFileAt(folder, rel, int64(len(data)), func(string) bool { return true })
			f.Sum = bytesSum(data)
			b.Files = append(b.Files, f)
		}
	}
	r.moved()
	g.app.keepRun(r.rec)
	return final
}

// shows is what the chat keeps of a run, as it stands.
func (r *orchRun) shows() *OrchWork {
	r.mu.Lock()
	defer r.mu.Unlock()
	w := &OrchWork{Run: r.rec.ID, Rounds: r.rec.Built.Rounds, Web: r.web, Past: r.past, Links: slices.Clone(r.links), Runs: slices.Clone(r.runs)}
	if r.plan != nil {
		w.Title = r.plan.Title
		if len(r.plan.Pieces) == 0 {
			w.Alone = firstOf(r.plan.Why, "it's quicker for one model")
		}
	}
	for _, d := range r.done {
		p := OrchPart{ID: d.ID, Title: d.Title, Who: d.Who, State: d.State, Why: d.Why, Secs: d.Secs}
		for _, f := range d.Files {
			if p.Files == nil {
				p.Files = map[string]string{}
			}
			p.Files[f.Path] = f.Sum
		}
		if wrong := orchWrongOf(d.Checks); d.State == pieceWrong && len(wrong) > 0 {
			p.Why = wrong[0].words()
		}
		w.Pieces = append(w.Pieces, p)
	}
	for _, v := range orchWrongOf(r.rec.Built.Checks) {
		w.Wrong = append(w.Wrong, v.words())
	}
	return w
}

// orchRequestOf is the request a reply answers, with the files and the chat there are for it.
func orchRequestOf(sess *Session, reply, folder string) (r orchRequest) {
	at := slices.IndexFunc(sess.Messages, func(m SessionMessage) bool { return m.GenID == reply }) - 1
	if at < 0 {
		return r
	}
	r.Text = strings.TrimSpace(sess.Messages[at].Content)
	has := func(rel string) bool { _, err := readInside(folder, rel); return err == nil }
	seen := map[string]bool{}
	add := func(list *[]orchFile, rel string) {
		if low := strings.ToLower(rel); folder != "" && !seen[low] {
			if full, err := insideFolder(folder, rel); err == nil {
				if st, err := os.Stat(full); err == nil && st.Mode().IsRegular() {
					seen[low] = true
					*list = append(*list, orchFileAt(folder, rel, st.Size(), has))
				}
			}
		}
	}
	for _, m := range sess.Messages[:at+1] {
		if m.Role == "user" && m.AttachedIn == folder {
			for _, f := range m.Attached {
				if f.Made == "" || f.Made == "glb" { // a turntable's frames are for looking at the model
					add(&r.Files, f.Path)
				}
			}
		}
	}
	for _, m := range sess.Messages[:at] {
		for _, rel := range madeIn(m) {
			add(&r.Made, rel)
		}
	}
	var b strings.Builder
	for _, m := range buildHistory(compactedMessages(&Session{Messages: sess.Messages[:at], Compact: sess.Compact})) {
		fmt.Fprintf(&b, "%s: %s\n\n", map[bool]string{true: "The person", false: "You"}[m.Role == "user"], capRunes(strings.TrimSpace(m.Content), 3000))
	}
	r.Before = strings.TrimSpace(b.String())
	return r
}

// madeIn are the files a reply left in the chat's folder: its pieces', its own and its jobs'.
func madeIn(m SessionMessage) (out []string) {
	add := func(rel string) {
		if rel != "" && !slices.Contains(out, rel) {
			out = append(out, rel)
		}
	}
	if m.Orchestra != nil {
		for _, p := range m.Orchestra.Pieces {
			for _, rel := range slices.Sorted(maps.Keys(p.Files)) {
				add(rel)
			}
		}
	}
	for _, r := range m.Rounds {
		for _, c := range r.Calls {
			if c.File != "" && c.Sum != "" && !c.Error {
				add(c.File)
			}
			for _, rel := range slices.Sorted(maps.Keys(c.Saved)) {
				add(rel)
			}
		}
	}
	return out
}
