package main

// Which chats and messages go to a model in this computer's Ollama with its tools (ollama_tools.go), and what they
// send. It's the person's choice for each chat (Session.ToolsOn, "Let it use this computer" under Session →
// Connectors): off for every chat there was, and for new ones until it's first switched on. A chat with it off
// sends what it always sent, byte for byte, and so does one it was switched off in again (dropTools). One that works in
// an open program (Session.WorkIn, programs_chat.go) goes this way too, with that program's tools alone when this is off.
//
// With it on, a message goes the usual way (GenManager.run: its pictures, skills, documents, the search of the web
// before the reply, the pictures and the page in it), and only the asking differs: RunWith in place of one request.
// A change to a page the chat has goes as without tools, answered with edits to it, and so does a skill that has
// Chimera make models, which it asks for in its reply. A model on another computer has none: its rounds would send
// what the tools read here over there.

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

// toolJob is a reply by a model in Ollama with its tools, worked out as its message is taken (Start) and run in its
// turn (run).
type toolJob struct {
	engine string // the model as an engine (ollamaEngine)
	model  string // its name in Ollama
	run    engineRun
	noPics bool // the message's pictures are neither shown nor described: switched off for it
}

// toolEngine is the model a reply goes to as an engine, when it goes with tools ("" when it doesn't).
func (gen *generation) toolEngine() string {
	if gen.tools == nil {
		return ""
	}
	return gen.tools.engine
}

// toolsModel is the model here that a chat with tools on uses for a request: the one it names, when it runs here and
// can have tools, or with Best available the best one that can. While Chimera's own Ollama is still coming up, that
// goes by the models it had when it was last seen, and the reply waits for it (RunWith).
func (a *App) toolsModel(req chatReq) (ModelInfo, bool) {
	if a.ollama == nil || len(a.ollama.Offered()) == 0 {
		return ModelInfo{}, false
	}
	// Right after launch the hardware check may not be done, and until it is every model looks too big.
	for i := 0; i < 40 && a.sysInfo().OS == ""; i++ {
		time.Sleep(250 * time.Millisecond)
	}
	if req.Model != "" {
		if _, engine := engineID(req.Model); engine || !req.Here && !req.Offline && (req.Target != "" || a.config().Joined()) {
			return ModelInfo{}, false // an engine's, another computer's, or whichever computer has it
		}
		m, ok := a.ollamaModel(req.Model)
		return m, ok && noTools(m) == ""
	}
	if req.Target != "" {
		return ModelInfo{}, false
	}
	sees := slices.ContainsFunc(req.Attachments, func(at chatAttachment) bool { return pictureFile(at.Path) })
	return bestForTools(a.annotate(a.ollama.Offered()), sees)
}

// bestForTools is the best of Ollama's models here that can have tools, one that sees pictures if sees and there is one.
func bestForTools(models []ModelInfo, sees bool) (ModelInfo, bool) {
	var can []ModelInfo
	for _, m := range models {
		if noTools(m) == "" {
			can = append(can, m)
		}
	}
	if sees {
		if m, ok := pickLocalModel(can, "", []string{"vision"}, "", ""); ok {
			return m, true
		}
	}
	return pickLocalModel(can, "", nil, "", "")
}

// toolsFor is the model a message goes to with tools, if it goes with them. text is its words, kept the message it
// answers again or changes, and called the skills it calls by name.
func (a *App) toolsFor(sess *Session, req chatReq, text string, kept SessionMessage, called []Skill) (ModelInfo, bool) {
	switch {
	case !sess.ToolsOn && len(sess.WorkIn) == 0 || len(req.Images) > 0:
		return ModelInfo{}, false
	case req.Edits, asksForFix(text), (req.Regenerate || req.EditAt != nil) && changeLine(kept.EditLine):
		return ModelInfo{}, false // a change to the page the chat has (page_edit.go)
	case kept.By == byChimera, slices.ContainsFunc(called, func(sk Skill) bool { return sk.Assets || sk.Characters || sk.Layers || ofScene(sk, req.Detail) }):
		return ModelInfo{}, false // models Chimera makes for a page, asked for in the reply (assets_reply.go)
	}
	if !sess.ToolsOn { // it works in an open program alone, whose tools paint nothing
		if its, _ := a.inPainting(sess, text); its {
			return ModelInfo{}, false
		}
	}
	return a.toolsModel(req)
}

// takesFiles says whether a message's files of any kind can go with it: to a model that can read them with its tools.
func (g *GenManager) takesFiles(req chatReq) bool {
	sess := &Session{ToolsOn: req.ToolsOn}
	if req.SessionID != "" {
		if s, err := g.app.sessions.Get(req.SessionID); err == nil {
			sess = s
		}
	}
	_, ok := g.app.toolsFor(sess, req, req.Message, SessionMessage{}, nil)
	return ok && sess.ToolsOn // an open program's tools read no files
}

// ---------- what a chat with tools starts with ----------

// inOllama says whether a chat's start was made for a model in Ollama with tools.
func (st *ChatStart) inOllama() bool {
	return st != nil && strings.HasPrefix(st.Engine, ollamaEngine)
}

// dropTools has a chat whose tools were switched off send what it sent before they were on.
func (st *ChatStart) dropTools() {
	if st.inOllama() {
		st.Engine, st.Note, st.Tools, st.Skills, st.Sees, st.Short, st.ToolNames, st.Cards, st.OnlyPrograms = "", "", 0, nil, false, false, nil, nil, false
	}
}

// startOlder starts a chat that has no start and is now to go with tools, as Update this chat does: one from before
// notes, or a long run's (long_run.go).
func (a *App) startOlder(sess *Session, now time.Time) {
	if sess.Start != nil || len(sess.Messages) == 0 {
		return
	}
	sess.Start = &ChatStart{Version: noteVersion, At: now, Notes: a.notesNow(sess), ToolsSince: now}
	for i := range sess.Messages {
		sess.Messages[i].NotesLine, sess.Messages[i].NotesAfter = "", nil
	}
}

// ollamaKit is the tools a chat with a model in Ollama gets: those of the short wording that can work here now. Since
// set 17 two of them have other computers at work (engine_tools_reach.go): they get the words of a call, and no files. A
// chat kept off the web has none for it.
func (a *App) ollamaKit(can map[string]bool, sees, web bool) toolKit {
	if !web {
		off := map[string]bool{}
		for n, ok := range can {
			off[n] = ok && !webTool(n)
		}
		can = off
	}
	return a.kitWith(can, true, sees)
}

// webTool says whether a tool goes to the web.
func webTool(name string) bool {
	switch name {
	case "web_search", "read_url", "download_file", "look_up", "find_pictures":
		return true
	}
	return false
}

// offTheWeb is what a tool for the web says in a chat that was kept off it after it began (Session → Web).
func (ts *toolSet) offTheWeb(name string) (string, string, bool) {
	return "Not run. The person keeps this chat off the web, so nothing there can be searched, read or saved. " +
		"Answer with what you have, and say what you would need the web for.", "Didn't use " + name + ": this chat is kept off the web", true
}

// roomToLook says whether the vision model may be loaded for look_at now, and why not. It takes none of an engine's
// memory. A model in Ollama, whose reply waits for the look anyway, gives way by itself when both don't fit, as it
// does when Chimera has pictures described before a reply.
func (ts *toolSet) roomToLook(size int64) (bool, string) {
	if ts.inOllama && !ts.app.engines.AnyRunning() {
		return true, ""
	}
	return ts.app.roomBesideEngines(size)
}

// deskPicturesLine tells a model with tools how its reply shows a picture of something (web_pictures.go): the short
// wording of chatPicturesNote.
const deskPicturesLine = "To show the person a picture of a film, a book, an animal, a place or a thing, start a line with ![its name](picture): Chimera finds the picture itself, so give no link."

// ollamaNotes is what goes after Chimera's own words in the note: the diagrams' line, the pictures' one when its
// replies may show pictures from the web, then the person's notes.
func ollamaNotes(pictures bool, notes string) string {
	notes = withDiagrams(diagramLine, notes)
	if !pictures {
		return notes
	}
	if notes == "" {
		return deskPicturesLine
	}
	return deskPicturesLine + "\n\n" + notes
}

// ollamaStart is what a chat sends a model in Ollama with tools: Chimera's note and its tools, made the first time a
// message goes to that model with them and kept with the chat, so every request begins with the same bytes and
// Ollama reads only what's new.
func (a *App) ollamaStart(sess *Session, spec EngineSpec, req chatReq, now time.Time) *ChatStart {
	st := sess.Start
	only := !sess.ToolsOn // it works in an open program, and may not use the rest of this computer (programs_chat.go)
	if st.Engine == spec.ID && st.Tools > 0 && st.Note != "" && st.OnlyPrograms == only {
		return st
	}
	if st.Tools == 0 && len(sess.Messages) > 0 {
		st.ToolsSince = now // its earlier replies had none: they go as their words
	}
	if st.OnlyPrograms = only; only {
		st.Engine, st.Tools, st.Sees, st.Short, st.ToolNames, st.Cards, st.Skills = spec.ID, newChatSet, spec.Ollama.Sees && seeingSet(newChatSet), true, nil, nil, nil
		st.Note = onlyProgramsNote(spec.Name, notesBlock(st.Notes))
		return st
	}
	kit := a.ollamaKit(a.deskCan(req.Offline), spec.Ollama.Sees, !sess.NoWeb)
	st.Engine, st.Tools, st.Sees, st.Short, st.ToolNames, st.Cards, st.Skills = spec.ID, kit.set, kit.sees, kit.short, kit.names, kit.cards, nil
	if kit.has("read_skill") {
		st.Skills = a.kitSkills(kit)
	}
	st.Note = spec.noteFor(kit, true, a.deskFacts(), st.Skills, ollamaNotes(a.chatPicturesOn(sess, req), notesBlock(st.Notes)))
	return st
}

// kitSkills are the skills a chat's note names. Those that need many models made aren't among them with the short
// wording: one called by its name asks for them in its reply (toolsFor).
func (a *App) kitSkills(k toolKit) []string {
	if k.short {
		return a.skillIndexFor(toolSetSkills)
	}
	return a.skillIndexFor(k.set)
}

// noModelsLine goes with a skill that needs models made, in a chat on the short wording.
const noModelsLine = "[Chimera: the models this skill asks for can't be made in this chat, so build them in code, in the page itself.]"

// planLine is what a skill is read with about writing it: with the short wording a page goes where the chat's note has
// it, in the reply until set 17 and into a file since.
func (ts *toolSet) planLine() string {
	if ts.short && ts.set >= toolSetFacts {
		return "Plan in a few lines; don't write the code out while you think. Then write the whole page once, into one .html file with write_file."
	}
	if ts.short {
		return "Plan in a few lines; don't write the code out while you think. Then write the whole page once, in your reply, in one ```html block."
	}
	return skillPlanLine
}

// ollamaSend readies a message for a model in Ollama with tools, as Start does for an engine: it sets gen.tools, and
// gives the chat as the loop sends it, the message itself still to come.
func (g *GenManager) ollamaSend(gen *generation, sess *Session, req chatReq, m ModelInfo, user SessionMessage, run engineRun, now time.Time) []ChatMessage {
	a := g.app
	spec := ollamaSpec(m)
	st := a.ollamaStart(sess, spec, req, now)
	note := st.told()
	run.Note, run.ToolSet, run.Short, run.ToolNames, run.Cards = &note, st.Tools, st.Short, st.ToolNames, st.Cards
	run.Programs, run.OnlyPrograms = st.Programs, st.OnlyPrograms
	run.AddNote = gen.addNote
	run.MakeFolder = g.folderMaker(gen, sess)
	run.Wrote, run.Changes = modelWrote(sess.Messages), append(changesIn(sess.Messages), gen.undos...)
	run.Runs = runsOf(sess.Messages)
	run.ReadWeb, run.ReadPast, run.WebLinks = readTheWeb(sess.Messages), readPast(sess.Messages), piecesLinks(sess.Messages)
	run.Asked = personsWords(sess.Messages, user)
	if user.By == "" {
		run.Newest = user.Content
		_, run.Painting = a.inPainting(sess, user.Content)
	}
	run.Permits = &permits{app: a, gen: gen, chat: sess.ID}
	run.Sees, run.Pictures = st.Sees, a.picturesOf(sess.ID)
	run.NoWeb, run.Private = sess.NoWeb, req.Private
	run.MaxTokens = a.config().ReplyMax
	if kitOf(st).has("make_assets") {
		run.Assets = g.newEngineAssets(gen, sess.ID, req) // engine_tools_reach.go
	}
	names, since := a.engines.ModelNames(spec.ID), st.ToolsSince
	compact := g.autoCompact(sess.ID, gen.id, spec.ID, since)
	run.Compact = func(ctx context.Context, by compactBy, last ChatMessage) ([]ChatMessage, *Compaction, string, error) {
		h, c, note, err := compact(ctx, by, last)
		return withoutOldThinking(h), c, note, err
	}
	run.Compactable = func() error { return a.compactable(sess.ID, gen.id) }
	if run.AutoCompact {
		run.CompactPick = func() (int, error) { return a.autoPick(sess.ID, gen.id) }
	}
	gen.tools = &toolJob{engine: spec.ID, model: m.Name, run: run}
	return withoutOldThinking(engineHistoryOf(compactedMessages(sess), names, since))
}

// withoutOldThinking is a chat without what its earlier replies thought. Most models' templates leave it out of what
// they read once there's a newer message, and it would only take room in a small window. The reply being written
// keeps its own from round to round.
func withoutOldThinking(msgs []ChatMessage) []ChatMessage {
	out := slices.Clone(msgs)
	for i, m := range out {
		if m.Role != "assistant" {
			continue
		}
		out[i].Thinking = ""
		if rounds := m.toolRounds(); len(rounds) > 0 {
			ex := *m.extra
			ex.rounds = slices.Clone(rounds)
			for j := range ex.rounds {
				ex.rounds[j].Thinking, ex.rounds[j].PickUp = "", enoughAlone(ex.rounds[j].PickUp)
			}
			out[i].extra = &ex
		}
	}
	return out
}

// pictureAmong says whether a message's files have a picture among them, one Chimera didn't make.
func pictureAmong(files []AttachedFile) bool {
	return slices.ContainsFunc(files, func(f AttachedFile) bool { return f.Made == "" && pictureFile(f.Path) })
}

// ---------- the reply ----------

// runTools writes a reply with a model in Ollama and its tools. What it has so far is kept in the chat as it goes,
// as an engine's reply is: a round may take minutes, and what it did to files is done.
func (g *GenManager) runTools(ctx context.Context, gen *generation, history []ChatMessage, emit func(genEvent)) genEvent {
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		saved := -1
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				saved = g.savePartial(gen, saved)
			}
		}
	}()
	made := gen.tools.run.Assets
	if made != nil {
		made.ctx = ctx // Stop stops what it asked for, too
	}
	gen.tools.run.Watch, gen.tools.run.Step = gen.thinks, gen.run != ""
	gen.tools.run.GoesOn = func() bool { return g.mayGoOn(gen) }
	history = g.orchestrate(ctx, gen, gen.tools.engine, history, &gen.tools.run) // its pieces first, when it has any (orchestra_chat.go)
	history = g.factsBegin(ctx, gen, history, &gen.tools.run)                    // or what the other computers look up meanwhile (hydra_facts_reply.go)
	final := g.app.engines.RunWith(ctx, gen.tools.engine, history, gen.tools.run, emit)
	g.twinKeep(gen, final)
	final = g.triedOver(ctx, gen, final) // hydra_tried.go
	final = g.factsOver(ctx, gen, final)
	gen.answerStands(final) // ollama_goes_on.go
	final = g.orchestrated(ctx, gen, final)
	if made != nil {
		final = made.settle(ctx, final) // says who made what, once all of it is
	}
	if content, _, _ := gen.Snapshot(); final.Type == "done" && final.DoneReason != "length" && strings.TrimSpace(content) == "" {
		if len(gen.Rounds()) > 0 {
			gen.addNote(gen.tools.model + " stopped without an answer. What it did with its tools is above.")
		} else {
			gen.addNote(gen.tools.model + " gave no answer. Write again, or ask it another way.")
		}
	}
	return final
}

// ---------- what the page is told ----------

// OllamaToolsView is what the page shows of tools for the models in Ollama: a new chat's, for one that doesn't see
// pictures and one that does (look_at then needs no other model). A chat's own are in its session view.
type OllamaToolsView struct {
	Set        int      `json:"set"`
	Names      []string `json:"names"`
	Tokens     int      `json:"tokens"`      // what their definitions take of each request
	NoteTokens int      `json:"note_tokens"` // and those with Chimera's note, without the person's notes
	SeeNames   []string `json:"see_names"`
	SeeTokens  int      `json:"see_tokens"`
	SeeNote    int      `json:"see_note_tokens"`
	// Models is each chat model here by its name: the window it has with tools, or why it can't have them. Best is
	// the one Best available uses then ("" when none can).
	Models map[string]ollamaToolsModel `json:"models"`
	Best   string                      `json:"best,omitempty"`
}

type ollamaToolsModel struct {
	Window int    `json:"window,omitempty"`
	Why    string `json:"why,omitempty"` // words that go after its name (noTools)
	Small  bool   `json:"small,omitempty"`
}

// smallForTools is the size, in billions of parameters, under which a model often gets tools wrong and the switch says
// so. A 4B was tried and a 12B (Dec 22 2026); the line between them is a guess.
const smallForTools = 8

// ollamaToolsView is what a new chat with a model in Ollama would get, nil with no chat model here.
func (a *App) ollamaToolsView(models []ModelInfo) *OllamaToolsView {
	if a.sysInfo().OS == "" { // the hardware check isn't done, and until it is every model looks too big
		return nil
	}
	v := &OllamaToolsView{Models: map[string]ollamaToolsModel{}}
	for _, m := range models {
		if !m.ForChat() {
			continue
		}
		x := ollamaToolsModel{Why: noTools(m), Small: m.ParamsB > 0 && m.ParamsB < smallForTools}
		if x.Why == "" {
			x.Window = toolsWindow(m)
		}
		v.Models[m.Name] = x
	}
	if len(v.Models) == 0 {
		return nil
	}
	if best, ok := bestForTools(models, false); ok {
		v.Best = best.Name
	}
	k, web := &a.toolsNow, a.webOn()
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.at.IsZero() || k.web != web || time.Since(k.at) > deskCanKeep {
		can, facts, skills := a.deskCanView(), a.deskFacts(), a.kitSkills(toolKit{short: true})
		of := func(sees bool) ([]string, int, int) {
			kit := a.ollamaKit(can, sees, web)
			note := EngineSpec{Name: "a model"}.noteFor(kit, true, facts, skills, ollamaNotes(web, ""))
			k.view.Set = kit.set
			return kit.list(), kit.tokens(), kit.tokens() + estimateTokens(note) + roomLineTokens
		}
		k.view.Names, k.view.Tokens, k.view.NoteTokens = of(false)
		k.view.SeeNames, k.view.SeeTokens, k.view.SeeNote = of(true)
		k.at, k.web = time.Now(), web
	}
	v.Set, v.Names, v.Tokens, v.NoteTokens = k.view.Set, k.view.Names, k.view.Tokens, k.view.NoteTokens
	v.SeeNames, v.SeeTokens, v.SeeNote = k.view.SeeNames, k.view.SeeTokens, k.view.SeeNote
	return v
}

// toolsKept is the view's tools and how much of a window they take, kept as what can work here is (deskCanView): the
// view goes with every state, and working these out takes a fifth of a millisecond.
type toolsKept struct {
	mu   sync.Mutex
	at   time.Time
	web  bool
	view OllamaToolsView
}
