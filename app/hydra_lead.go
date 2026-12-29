package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Hydra, the switch (web/hydra.js): on, all your computers work on a message, off, one model answers (the user's wish, Dec
// 28 2026: "maybe we retired the hydra planner model and make 'hydra' more the swarm toggle"). This is what leads the work,
// in Chimera itself, where a script over /api/runs did it before:
//
//  1. The chat's own model cuts it into pieces that don't need each other, and says what all of them keep to.
//  2. Whoever is free takes the next piece. One that came back empty or broken goes to another computer.
//  3. With "Keep improving" it reads what came, says what's wrong with which piece, and those are written again.
//  4. A program puts the pieces under one another. Nobody writes all of it out again: that was what made a long task slow.
//
// It shows as a long run (long_run.go), on the reply to the message, in the chat it was sent in: each piece is a step with
// a chat of its own. Long tasks (hydra.go) stay for the chats and scripts that have them.
//
//	POST /api/hydra  a chat's message (chatReq), and better: true to keep improving → {id}, its chat
//
// A DRAFT: the words of its three prompts have never been in front of a real model.

type hydraAsk struct {
	chatReq
	Better bool `json:"better"`
}

const (
	hydraPieces = 12    // the most a message is cut into
	hydraTries  = 2     // how often a piece is given out
	hydraRounds = 3     // of improving, at most
	hydraReads  = 60000 // characters of all the pieces together for whoever goes over them
)

// hydraLane is a computer that takes pieces, one at a time, and the model it does them with.
type hydraLane struct {
	device, name, model string
	params              float64
	here                bool // it isn't lent: it runs here, outside the network
}

type hydraPiece struct {
	Title string `json:"title"`
	Ask   string `json:"ask"`

	n     int    // its place in the result
	chat  string // where it was written
	text  string
	why   string // why it isn't there
	tries int
	not   string // the computer it came to nothing on
}

type hydraCut struct {
	Title  string        `json:"title"`
	How    string        `json:"how"`
	Keep   string        `json:"keep"` // what every piece keeps to
	Pieces []*hydraPiece `json:"pieces"`
}

type hydraLead struct {
	app    *App
	run    string // the chat
	req    hydraAsk
	goal   string
	before string // the chat so far, for whoever cuts
	noWeb  bool
	lead   hydraLane
	lanes  []hydraLane
	cut    hydraCut

	send func(on hydraLane, phase, title, doing, chat, words string) (SessionMessage, string, error) // ask, but in a test
}

// startHydra puts the message and its run into the chat, a new one when it has none yet, and has the work begun.
func (a *App) startHydra(req hydraAsk) (*Session, error) {
	goal := strings.TrimSpace(req.Message)
	_, engine := engineID(req.Model)
	switch {
	case goal == "":
		return nil, errors.New("type a message first")
	case req.Offline:
		return nil, errors.New("Hydra has your other computers work too, and Offline leaves them out: switch one of the two off")
	case engine:
		return nil, errors.New("that model is an engine, which answers by itself for now: pick one of Ollama's, or switch Hydra off")
	case len(req.Attachments) > 0 || len(req.Images) > 0:
		return nil, errors.New("pictures and files don't go with Hydra yet: switch it off to send this one")
	}
	started, mine := a.gens.oneStart(req.SessionID)
	defer started()
	var s *Session
	if req.SessionID != "" {
		if have, err := a.sessions.Get(req.SessionID); err == nil {
			s = have
		}
	}
	switch {
	case !mine:
		return nil, startedMeanwhile(s)
	case s == nil && req.SessionID != "":
		return nil, errors.New("can't find that chat")
	}
	if s == nil {
		s = a.sessions.New()
		if req.Group != "" && a.sessions.HasGroup(req.Group) {
			s.Group = req.Group
		}
		if f, err := cleanChatFolder(req.Folder); err == nil {
			s.Folder = f
		}
		s.NoNotes, s.Docs, s.NoWeb = req.NoNotes, a.docs.validIDs(req.Docs), req.NoWeb
		s.CompactEvery, s.ToolsOn = compactEveryOK(req.CompactEvery), req.ToolsOn
	}
	if r := longRunOf(s); r != nil && r.State == "working" && a.hydraLeads(s.ID) {
		return nil, errors.New("your computers are still at work on this chat's last message: stop that first, or send this one in a new chat")
	}
	for _, m := range s.Messages {
		if m.Status == "pending" && (a.gens.Get(m.GenID) != nil || a.tasks.Get(m.TaskID) != nil) {
			return nil, errors.New("a reply is still being written in this chat")
		}
	}
	l := &hydraLead{app: a, run: s.ID, req: req, goal: goal, noWeb: s.NoWeb, lanes: a.hydraLanes(req.Private, req.Model)}
	if len(l.lanes) == 0 {
		return nil, errors.New("there's no model to work with: this computer's Ollama has none, and no other computer is lending")
	}
	l.send, l.lead = l.ask, hydraBest(l.lanes)
	if req.Model != "" {
		l.lead = hydraLane{device: req.Target, model: req.Model, here: req.Here}
	}
	if h := buildHistory(s.Messages); len(h) > 0 {
		l.before = strings.TrimSuffix(contextBlock(h), "The task:\n")
	}
	now := time.Now()
	run := &LongRun{Hydra: true, Title: "Hydra", State: "working", Began: now, Phases: []RunPhase{{ID: "cut", Name: "Cut into pieces", Of: 1}, {ID: "pieces", Name: "The pieces"}}}
	if req.Better {
		for n := 1; n <= hydraRounds; n++ {
			run.Phases = append(run.Phases, RunPhase{ID: improvePhase(n), Name: fmt.Sprintf("Improve it, round %d", n)})
		}
	}
	run.Phases = append(run.Phases, RunPhase{ID: "join", Name: "Put together"})
	if len(s.Messages) == 0 || s.Title == "New chat" {
		s.Title = titleFrom(goal)
	}
	s.Messages = append(s.Messages, SessionMessage{Role: "user", Content: goal, At: now}, SessionMessage{Role: "assistant", At: now, LongRun: run})
	a.startOlder(s, now)
	a.hydraGoing.Store(s.ID, true) // before anybody reads the chat: a run that nobody leads reads as one Chimera was closed on
	if err := a.sessions.Save(s); err != nil {
		a.hydraGoing.Delete(s.ID)
		return nil, err
	}
	go l.work()
	return s, nil
}

func improvePhase(n int) string { return fmt.Sprintf("improve %d", n) }

// hydraLeads is whether a chat's run is being led now.
func (a *App) hydraLeads(chat string) bool { _, ok := a.hydraGoing.Load(chat); return ok }

// hydraLanes is the computers that take pieces, one for each piece they can do at a time: those that lend, or this one
// when nobody does. Each has the chat's model when it's there, else its biggest that fits.
func (a *App) hydraLanes(private bool, want string) (lanes []hydraLane) {
	_, _, _, snap := a.node.view(true)
	if snap != nil && a.config().Joined() {
		for _, d := range snap.Devices {
			if !d.Lending || d.Draining || !d.OllamaOK || d.GivesWay || private && !sameOwner(d.Owner, a.config().Owner) {
				continue
			}
			if m, ok := hydraModel(d.Models, want); ok {
				for range clampInt(d.Slots, 1, 4) {
					lanes = append(lanes, hydraLane{device: d.ID, name: d.Name, model: m.Name, params: m.ParamsB})
				}
			}
		}
	}
	if len(lanes) == 0 {
		if m, ok := hydraModel(a.annotate(a.ollama.State().Models), want); ok {
			lanes = []hydraLane{{name: a.config().DeviceName, model: m.Name, params: m.ParamsB, here: true}}
		}
	}
	return lanes
}

// hydraModel is the model a computer does pieces with.
func hydraModel(models []ModelInfo, want string) (best ModelInfo, ok bool) {
	for _, m := range models {
		if !m.ForChat() || !autoPick(m) || m.Engine || m.Remote != "" || m.Fault != "" || m.Fits == "too_big" {
			continue
		}
		if want != "" && normModel(m.Name) == normModel(want) {
			return m, true
		}
		if !ok || m.ParamsB > best.ParamsB {
			best, ok = m, true
		}
	}
	return best, ok
}

// hydraBest is who cuts when the chat names no model: the computer with the biggest.
func hydraBest(lanes []hydraLane) hydraLane {
	return slices.MaxFunc(lanes, func(x, y hydraLane) int { return int(x.params*10) - int(y.params*10) })
}

// ---------- the work ----------

func (l *hydraLead) work() {
	a := l.app
	defer a.hydraGoing.Delete(l.run)
	defer a.underWay("your computers are at work on “" + titleFrom(l.goal) + "”")()
	if err := l.cutUp(); err != nil {
		l.over("", "It couldn't be cut into pieces: "+sentence(err.Error()))
		return
	}
	pieces := l.cut.Pieces
	l.phase("pieces", len(pieces), l.cut.How)
	l.share("pieces", pieces, l.askPiece)
	if l.req.Better {
		for n := 1; n <= hydraRounds && !l.stopped() && l.better(n); n++ {
		}
	}
	text, lost := joinPieces(pieces)
	if text == "" && !l.stopped() {
		l.over("", "None of the pieces came back. "+sentence(pieces[0].why))
		return
	}
	says := ""
	if len(lost) > 0 {
		says = "Not there: " + andList(lost) + "."
	}
	l.over(text, says)
}

func (l *hydraLead) stopped() bool {
	s, err := l.app.sessions.Get(l.run)
	r := longRunOf(orNone(s, err))
	return r == nil || r.State != "working"
}

func orNone(s *Session, err error) *Session {
	if err != nil {
		return &Session{}
	}
	return s
}

// phase says how many prompts a phase takes, and what the block has under its title meanwhile.
func (l *hydraLead) phase(id string, of int, says string) {
	_ = l.app.changeRun(l.run, func(r *LongRun, _ *SessionMessage) error {
		if r.State != "working" {
			return errRunOver
		}
		r.begin(id, "", time.Now()).Of = of
		if says != "" {
			r.Says = shortLine(says, 300)
		}
		return nil
	})
}

// over ends the run with what came of it: text is empty when nothing did. One that was stopped keeps what's done.
func (l *hydraLead) over(text, says string) {
	stopped := l.stopped()
	if err := l.app.tellRun(l.run, func(r *LongRun, m *SessionMessage) error {
		if m.Content = text; says != "" {
			r.Says = shortLine(says, 300)
		}
		if now := time.Now(); !stopped && text != "" {
			r.begin("join", "", now).Ended = &now
		}
		return nil
	}); err != nil {
		l.app.logRun(l.run, err)
	}
	if stopped {
		return
	}
	state := "done"
	if text == "" {
		state = "stopped"
	}
	if err := l.app.endRun(l.run, state); err != nil && !errors.Is(err, errRunOver) {
		l.app.logRun(l.run, err)
	}
}

// ask has a computer answer one prompt, in a chat of its own or the one that goes on, and waits for it.
func (l *hydraLead) ask(on hydraLane, phase, title, doing, chat, words string) (SessionMessage, string, error) {
	g := l.app.gens
	gen, err := g.Start(chatReq{SessionID: chat, Message: words, Model: on.model, Target: on.device, Here: on.here, Private: l.req.Private, Thinking: "off", NoWeb: l.noWeb,
		NoNotes: true, Step: &runStepReq{Run: l.run, Phase: phase, Title: title, Doing: doing}})
	if err != nil {
		return SessionMessage{}, chat, err
	}
	for g.writes(gen) {
		_, ch := gen.Subscribe()
		if ch == nil { // written, and not in its chat yet
			time.Sleep(20 * time.Millisecond)
			continue
		}
		for range ch { // closed at its end
		}
	}
	s, err := l.app.sessions.Get(gen.sessionID)
	if err != nil || len(s.Messages) == 0 {
		return SessionMessage{}, gen.sessionID, errors.New("its chat is gone")
	}
	return s.Messages[len(s.Messages)-1], gen.sessionID, nil
}

// writes is whether a reply is still being written, or not in its chat yet.
func (g *GenManager) writes(gen *generation) bool {
	return len(g.going(func(x *generation) bool { return x == gen })) > 0
}

// says puts a few words behind a step's row.
func (l *hydraLead) says(chat, words string) {
	_ = l.app.changeRun(l.run, func(r *LongRun, _ *SessionMessage) error {
		if st := r.step(chat); st != nil {
			st.Says = words
		}
		return nil
	})
}

// ---------- cutting it up ----------

const hydraCutWords = `Several computers are going to work on the request below at the same time. Cut it into pieces for them.

- No piece may need another one: each is written by somebody who sees the request, what every piece keeps to, and their own piece, and nothing else.
- Give 2 to %d pieces of about the same size. More than one thing of a kind (texts, mails, sections, questions) go into several pieces.
- A program puts the pieces under one another in your order. Nobody goes over the whole again, so together they have to be the answer.
- Give one single piece when it's a short question, or when the result is one program, one page or one picture: those come out better from one hand.
- "keep" is what makes them fit together: the language, the tone, the form and length of each, the names and numbers they share.

Answer with this JSON and nothing else:
{"title": "the whole of it in two to five words", "how": "one plain sentence on how it's cut", "keep": "what every piece keeps to", "pieces": [{"title": "a few words", "ask": "what this piece is, in full"}]}
%s
The request:
%s`

func (l *hydraLead) cutUp() error {
	l.phase("cut", 1, "")
	before := ""
	if l.before != "" {
		before = "\n" + l.before
	}
	m, chat, err := l.send(l.lead, "cut", "How to cut it", "thinking", "", fmt.Sprintf(hydraCutWords, hydraPieces, before, l.goal))
	if err == nil && m.Status == "" && !readCut(m.Content, &l.cut) {
		m, chat, err = l.send(l.lead, "cut", "How to cut it", "thinking", chat, "That can't be read. Answer with the JSON alone, in the form I gave.")
	}
	switch {
	case err != nil:
		return err
	case m.Status != "":
		return errors.New(firstOf(m.Error, "it was stopped"))
	}
	if len(l.cut.Pieces) == 0 && !readCut(m.Content, &l.cut) {
		log.Printf("hydra: %s gave no pieces that can be read, so one computer does all of it", l.lead.model)
		l.cut = hydraCut{Pieces: []*hydraPiece{{}}}
	}
	if len(l.cut.Pieces) == 1 { // the request itself, in its own words
		l.cut.How = "One computer does all of it: it's best from one hand."
		l.cut.Pieces[0].Title, l.cut.Pieces[0].Ask = titleFrom(l.goal), ""
	}
	for i, p := range l.cut.Pieces {
		p.n = i + 1
	}
	l.says(chat, countOf(len(l.cut.Pieces), "piece", "pieces"))
	if title := shortLine(strings.TrimSpace(l.cut.Title), 60); title != "" { // your message stands right above it: its first words again say nothing
		_ = l.app.changeRun(l.run, func(r *LongRun, _ *SessionMessage) error { r.Title = title; return nil })
	}
	return nil
}

// readCut reads the pieces out of a model's answer.
func readCut(answer string, cut *hydraCut) bool {
	var c hydraCut
	if !extractJSON(answer, &c) {
		return false
	}
	c.Pieces = slices.DeleteFunc(c.Pieces, func(p *hydraPiece) bool { return p == nil || strings.TrimSpace(p.Ask) == "" })
	if len(c.Pieces) == 0 {
		return false
	}
	if len(c.Pieces) > hydraPieces { // what's left over goes with the last, so nothing is lost
		last := c.Pieces[hydraPieces-1]
		for _, p := range c.Pieces[hydraPieces:] {
			last.Ask += "\n\nAnd: " + p.Ask
		}
		c.Pieces = c.Pieces[:hydraPieces]
	}
	for i, p := range c.Pieces {
		p.Title = shortLine(firstOf(strings.TrimSpace(p.Title), fmt.Sprintf("Piece %d", i+1)), 80)
	}
	*cut = c
	return true
}

// ---------- the pieces ----------

// share has the computers do the pieces: whoever is free takes the next. One that came to nothing is given out once more,
// to another computer as long as one is at work.
func (l *hydraLead) share(phase string, todo []*hydraPiece, words func(*hydraPiece) string) {
	var mu sync.Mutex
	freed, busy, queue := sync.NewCond(&mu), 0, slices.Clone(todo)
	next := func(on hydraLane) *hydraPiece {
		mu.Lock()
		defer mu.Unlock()
		for {
			if i := slices.IndexFunc(queue, func(p *hydraPiece) bool { return p.not != on.device || p.not == "" || busy == 0 }); i >= 0 {
				p := queue[i]
				queue = slices.Delete(queue, i, i+1)
				busy++
				return p
			}
			if busy == 0 {
				return nil
			}
			freed.Wait() // one that's at work may still come to nothing
		}
	}
	var wg sync.WaitGroup
	for _, on := range l.lanes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := next(on); p != nil; p = next(on) {
				m, chat, err := l.send(on, phase, p.Title, "writing", p.chat, words(p))
				why := pieceFault(m)
				if err != nil {
					why = err.Error()
				}
				mu.Lock()
				busy--
				p.tries++
				if why == "" {
					p.chat, p.text, p.why = chat, strings.TrimSpace(m.Content), ""
				} else if p.why = why; errors.Is(err, errRunOver) || m.Status == "cancelled" {
					queue = nil // stopped
				} else if p.tries < hydraTries {
					p.not = on.device
					queue = append(queue, p)
				}
				freed.Broadcast()
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
}

// pieceFault is what a program can see is wrong with a piece without reading it, "" when it may stand.
func pieceFault(m SessionMessage) string {
	switch {
	case m.Status == "cancelled":
		return "it was stopped"
	case m.Status != "":
		return firstOf(m.Error, "it didn't come through")
	case strings.TrimSpace(m.Content) == "":
		return "it came back empty"
	}
	open := false
	for _, line := range strings.Split(m.Content, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			open = !open
		}
	}
	if open {
		return "it breaks off in the middle of its code"
	}
	return ""
}

func (l *hydraLead) askPiece(p *hydraPiece) string {
	before := ""
	if l.before != "" {
		before = l.before + "\n"
	}
	if p.Ask == "" { // all of it
		return before + l.goal
	}
	return fmt.Sprintf(`%sSeveral computers work on the request below, each on one piece. A program puts the pieces under one another.

The request:
%s

What every piece keeps to:
%s

Your piece is number %d of %d, "%s":
%s

Write your piece alone, ready to stand between the others: no greeting, no word about pieces, nothing that belongs to another one.`, before, l.goal, l.cut.Keep, p.n, len(l.cut.Pieces), p.Title, p.Ask)
}

// joinPieces is the pieces in their order, and the titles of those that aren't there.
func joinPieces(pieces []*hydraPiece) (text string, lost []string) {
	var out []string
	for _, p := range pieces {
		if p.text == "" {
			lost = append(lost, p.Title)
			continue
		}
		out = append(out, p.text)
	}
	return strings.Join(out, "\n\n"), lost
}

// ---------- keep improving ----------

const hydraLookWords = `Several computers each wrote a piece of the answer to the request below. Read it as the person who asked would, and say what has to be better: something asked for that's missing or wrong, two pieces that say different things or the same thing twice. Leave out what is only a matter of taste.

Answer with this JSON and nothing else, with "fix" empty when it's good as it is:
{"fix": [{"piece": 2, "what": "what's wrong with this piece and what it should be instead"}]}

The request:
%s

What every piece keeps to:
%s

%s`

// better is one round: the chat's model reads all of it, and the pieces it finds something in are written again, each in
// the chat it was written in. false when there's nothing more to do.
func (l *hydraLead) better(n int) bool {
	id := improvePhase(n)
	l.phase(id, 0, "")
	m, chat, err := l.send(l.lead, id, "What could be better", "reading", "", fmt.Sprintf(hydraLookWords, l.goal, l.cut.Keep, l.numbered()))
	var said struct {
		Fix []struct {
			Piece int    `json:"piece"`
			What  string `json:"what"`
		} `json:"fix"`
	}
	if err != nil || m.Status != "" || !extractJSON(m.Content, &said) {
		return false
	}
	what := map[int]string{}
	for _, f := range said.Fix {
		if w := strings.TrimSpace(f.What); w != "" && f.Piece >= 1 && f.Piece <= len(l.cut.Pieces) {
			what[f.Piece] = strings.TrimSpace(what[f.Piece] + "\n" + w)
		}
	}
	var todo []*hydraPiece
	for _, p := range l.cut.Pieces {
		if what[p.n] != "" {
			p.tries, p.not = 0, ""
			todo = append(todo, p)
		}
	}
	if len(todo) == 0 {
		l.says(chat, "nothing more")
		return false
	}
	l.says(chat, countOf(len(todo), "thing", "things")+" to mend")
	l.phase(id, 1+len(todo), "")
	l.share(id, todo, func(p *hydraPiece) string {
		if p.chat == "" { // it never came: from the start
			return l.askPiece(p) + "\n\nSee to this as well:\n" + what[p.n]
		}
		return "Somebody read all the pieces together, and yours has to be better in this:\n" + what[p.n] + "\n\nWrite your whole piece again with that put right, and nothing else."
	})
	return true
}

// numbered is the pieces for whoever reads all of them, the longest cut when they're too much together.
func (l *hydraLead) numbered() string {
	sizes := make([]int, len(l.cut.Pieces))
	for i, p := range l.cut.Pieces {
		sizes[i] = len(p.text)
	}
	most := pieceCap(sizes, hydraReads)
	var b strings.Builder
	for _, p := range l.cut.Pieces {
		fmt.Fprintf(&b, "## Piece %d: %s\n%s\n\n", p.n, p.Title, truncate(firstOf(p.text, "(it isn't there)"), most))
	}
	return b.String()
}

// ---------- the door ----------

func (a *App) handleHydra(w http.ResponseWriter, r *http.Request) {
	var req hydraAsk
	if err := readJSON(r, &req, 4<<20); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	s, err := a.startHydra(req)
	if err != nil {
		writeErr(w, 409, refusedWords(err))
		return
	}
	writeJSON(w, 200, map[string]string{"id": s.ID})
}
