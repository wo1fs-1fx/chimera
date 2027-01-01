package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Hydra, the switch (web/hydra.js): on, Chimera looks at each message first and says how your computers do it best
// (hydra_way.go). Most of them one computer does best, and then the reply is written as it is without Hydra. The others
// are cut up, and here is what leads them. (The user's wish, Dec 28 2026: "maybe we retired the hydra planner model and
// make 'hydra' more the swarm toggle"; and their yes the day after.) Until then scripts did all of this over /api/runs.
//
// What the ways share is here: the computers that take part (hydraLanes), a prompt to one of them (ask), which is a step of
// the run with a chat of its own (long_run.go), and the run's beginning and end. How a pile of jobs is shared out is in
// hydra_share.go. The ways themselves:
//
//	hydra_pieces.go  texts that need nothing from each other: a model cuts, a program puts them together
//	hydra_alike.go   the same job for many things that are there (the piles of hydra_pile.go)
//	hydra_table.go   a table with a row for each of many things, looked up on the web
//	hydra_game.go    a pixel game with worlds, monsters and weapons, and more of them later
//	hydra_tried.go   what one computer built is tried out by a program, which sends back what breaks
//	hydra_facts.go   while one computer builds a page, the others look up the facts it stands on, as tables of hydra_table.go
//
// A run shows on the reply to the message, in the chat it was sent in. Long tasks (hydra.go) stay for the chats and
// scripts that have them.

// hydraLane is a computer that takes work, and the model it does it with. One that gives several answers at once is there
// once for each (seat).
type hydraLane struct {
	device, name, model string
	seat                int
	owner               string
	params, speed       float64 // the model's size, and about how many tokens a second it writes there
	loaded              bool
	room                int  // the longest text it takes, in tokens; 0: nobody knows
	sees                bool // it can be shown pictures
	here                bool // it isn't lent: it runs here, outside the network
	busy                bool // all of its places had something to do as last heard
	starts              bool // its model is an engine that isn't up: that takes minutes
}

func (l hydraLane) key() string           { return fmt.Sprintf("%s %v %d", l.device, l.here, l.seat) }
func (l hydraLane) holds(tokens int) bool { return l.room <= 0 || l.room >= tokens }
func (l hydraLane) computer() string      { return fmt.Sprintf("%s %v", l.device, l.here) }

// hydraLead leads a message's run.
type hydraLead struct {
	app    *App
	run    string   // the chat
	req    chatReq  // the message as it was sent; Better: keep improving
	goal   string   // its words
	before string   // the chat so far, in short, for the question how it's done ("" at its start)
	lately string   // and with its last reply whole, for whoever plans and writes: "make them funnier" is about all of it
	asked  string   // the person's message before this one, as they wrote it
	title  string   // what the run is called, once somebody has said
	filed  string   // its words with those of its file, where that holds a list (hydra_alike.go)
	called []string // the skills the message calls by /name
	noWeb  bool     // the chat's own: nothing of it goes to the web,
	noNote bool     // nor do your notes go with it
	began  time.Time
	quits  atomic.Bool  // Chimera is quitting,
	gone   atomic.Bool  // or its chat is being deleted: either way nobody waits for its end (hurries)
	next   atomic.Int32 // what's with the message that was sent after Stop and waits for its end (afterRun)
	ctx    context.Context
	stop   context.CancelFunc

	lanes func() []hydraLane                                                        // who is there now (hydraLanes)
	send  func(ctx context.Context, on hydraLane, q hydraPrompt) (hydraSaid, error) // ask, but in a test
	// prompt sends the short questions before the run (throughTheNetwork, but in a test).
	prompt func(ctx context.Context, gen *generation, r hydraRoute, req submitReq, hear func(genEvent)) genEvent

	waits *factsList // a page that's being built meanwhile waits for its table (hydra_facts.go); nil for a table of the person's own
	web   *tableWeb  // what that one reads the web with, beside another table for the same page; nil: each has its own
}

// hydraPrompt is one message to one computer: a step of the run.
type hydraPrompt struct {
	Phase, Title, Doing string // its row (runStepReq)
	Chat                string // the chat it goes on in; "" begins a new one
	Words               string
	Pics                []string         // pictures that go with it, files on this computer: only to a lane that sees
	Think               bool             // a little; nobody thinks otherwise
	Web                 bool             // it may look something up first, as a chat's own messages do, where the chat may:
	LookUp              []SessionMessage // for what's asked in the last of these, without Hydra's words around it; its Words when there are none
	Notes               bool             // your notes go with it, as with a chat's own messages: for what you'll read
	Most                time.Duration    // an answer that takes longer is called off; hydraMost when 0
	Tokens              int              // and one that's longer is cut off there; 0: as long as its window has room
}

type hydraSaid struct {
	Text string
	Chat string
	Msg  SessionMessage
	Hits []DocHit // what was looked up for it, by the numbers it cites
}

// hydraEnd is what came of a run.
type hydraEnd struct {
	Text string // the reply's words; "" when nothing came of it
	Note string // what stands under the reply, like what's missing in it
	Says string // the line under the block's title
	Why  string // why nothing came of it
}

const (
	hydraMost   = 8 * time.Minute  // for one answer
	hydraLetsGo = 10 * time.Second // and for its end, once it's called off
)

var (
	errHydraLong = errors.New("it took too long")
	errHydraTold = errors.New("somebody stopped it") // in the step's own chat: it isn't begun again

	// errHydraAtWork is why nothing else begins in a chat whose run is still going, and errHydraEnds one whose run was stopped
	// and still isn't over (afterRun). errHydraUnsent is a message that waited for that, and that its person stopped as well.
	errHydraAtWork = errors.New("your computers are still at work on this chat's last message: stop that first, or send this one in a new chat")
	errHydraEnds   = errors.New("what your computers had finished as you stopped them is still being put together: send this again in a moment")
	errHydraUnsent = errors.New("stopped before it was sent: it waited for what was finished to go into the game")
)

// What's with a message that waits for a stopped run to be over (hydraLead.next).
const (
	nextNone int32 = iota
	nextWaits
	nextUnsent // whoever sent it has pressed Stop
)

// hydraEnds is how long a message waits at most for a run that was stopped to be over (a variable, for tests): longer than what
// was finished of a game takes to go into it (gameStops).
var hydraEnds = 40 * time.Second

// ---------- from a message to a run ----------

// hydraMessage is what a message sent with Hydra on comes with.
type hydraMessage struct {
	text    string
	called  []string                  // the skills it calls by /name
	history []ChatMessage             // what the reply's model will be sent
	ready   func(ctx context.Context) // has this computer readied for a model of Ollama's, as before a reply
	facts   func(f *hydraFacts)       // takes what the others look up while one computer writes the reply (hydra_facts.go); nil: nothing is looked up
}

// hydraTakes looks at a message sent with Hydra on, and has all computers do it when that's better. Then its reply has
// become the run that shows them at work, and nothing more is written here. Otherwise it's written as without Hydra.
func (g *GenManager) hydraTakes(gen *generation, req chatReq, m hydraMessage) bool {
	a := g.app
	s, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gen.mu.Lock()
	gone := gen.cancelled
	if !gone {
		gen.cancelFn = cancel
	}
	gen.mu.Unlock()
	if gone {
		return false
	}
	defer func() { // from here on Stop stops what comes after the look
		gen.mu.Lock()
		if !gen.cancelled {
			gen.cancelFn = nil
		}
		gen.mu.Unlock()
	}()
	l := a.newHydraLead(gen.sessionID, req, m.text)
	l.called, l.noWeb, l.noNote = m.called, s.NoWeb, s.NoNotes
	if n := len(s.Messages) - 2; n > 0 {
		if h := buildHistory(s.Messages[:n]); len(h) > 0 {
			l.before, l.lately, l.asked = strings.TrimSuffix(contextBlock(h), "The task:\n"), lastWhole(h), personBefore(h)
		}
	}
	way, why := l.pick(ctx, gen, s, m)
	var facts *hydraFacts
	if way == nil && m.facts != nil && ctx.Err() == nil {
		facts = g.looksUp(ctx, gen, l, s, m)
	}
	gen.mu.Lock()
	gone = gen.cancelled
	if way == nil && !gone { // stopped, nobody has decided anything
		if gen.hydra = why; facts != nil {
			gen.hydra = facts.why(why)
		}
	}
	gen.mu.Unlock()
	if gone {
		facts.undone()
	} else if facts != nil {
		m.facts(facts)
	}
	return !gone && way != nil && g.becomesRun(gen, l, way, why)
}

const (
	hydraLately = 60_000 // characters of the chat so far that go to everybody who writes,
	hydraShort  = 2500   // of a message there's no room for any more,
	hydraNewest = 8      // when it's one of so many last ones: an older one stays out then
)

// lastWhole is the chat so far for whoever writes on in it, whole as long as it fits together, as for a reply without Hydra:
// first of all the last reply, which "make them funnier" is about, then what you said, then the other replies, each time the
// newest first.
func lastWhole(h []ChatMessage) string {
	n, last := len(h), len(h)-1
	for last > 0 && h[last].Role != "assistant" {
		last--
	}
	said, left := make([]string, n), hydraLately
	takes := func(which func(i int) bool) {
		for i := n - 1; i >= 0; i-- {
			if which(i) && (len(h[i].Content) <= left || left > hydraShort || i >= n-hydraNewest) {
				said[i] = truncate(h[i].Content, max(left, hydraShort))
				left -= len(said[i])
			}
		}
	}
	takes(func(i int) bool { return i == last })
	takes(func(i int) bool { return i != last && h[i].Role == "user" })
	takes(func(i int) bool { return i != last && h[i].Role != "user" })
	var b strings.Builder
	b.WriteString("Earlier in this chat:\n")
	for i, m := range h {
		if said[i] != "" {
			fmt.Fprintf(&b, "\n[%s]\n%s\n", m.Role, said[i])
		}
	}
	b.WriteString("\n---\n")
	return b.String()
}

// personBefore is what the person wrote last in a chat so far.
func personBefore(h []ChatMessage) string {
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].Role == "user" {
			return shortMessage(h[i].Content, tableMessage)
		}
	}
	return ""
}

func (a *App) newHydraLead(chat string, req chatReq, text string) *hydraLead {
	l := &hydraLead{app: a, run: chat, req: req, goal: strings.TrimSpace(text), began: time.Now()}
	l.ctx, l.stop = context.WithCancel(context.Background())
	who := req.hydraAsker()
	l.lanes = func() []hydraLane { return a.hydraLanes(who) }
	l.send, l.prompt = l.ask, l.throughTheNetwork
	if a.hydraLeadAs != nil {
		a.hydraLeadAs(l)
	}
	return l
}

// becomesRun puts a run in the place of the reply that was going to be written, and has the work begun.
func (g *GenManager) becomesRun(gen *generation, l *hydraLead, way *hydraWay, why string) bool {
	a, now := g.app, time.Now()
	l.began = now
	run := &LongRun{Hydra: true, Kind: "hydra-" + way.id, Title: firstOf(l.title, way.name), Says: shortLine(why, 300), State: "working", Began: now, Phases: way.phases(l), Web: way.web}
	a.runTimes().usual(run.Kind, run.Phases)
	a.hydraGoing.Store(l.run, l) // before anybody reads the chat: a run that nobody leads reads as one Chimera was closed on
	there := false
	_, err := a.sessions.Update(l.run, func(s *Session) {
		for i := range s.Messages {
			if m := &s.Messages[i]; m.GenID == gen.id {
				*m = SessionMessage{Role: "assistant", At: now, LongRun: run, Undos: m.Undos}
				if there = true; i > 0 {
					s.Messages[i-1].GameLine = "" // no model was told it, and the run may change the game (hydra_game_told.go)
				}
			}
		}
	})
	if err != nil || !there {
		a.hydraGoing.Delete(l.run)
		return false
	}
	gen.mu.Lock()
	gen.kept = true // there's nothing of it to save
	gen.mu.Unlock()
	gen.emit(genEvent{Type: "done", Hydra: true}) // from now on Stop goes to the run (Cancel)
	g.forgetLater(gen)
	gen.mu.Lock()
	stopped := gen.cancelled // Stop came just before
	gen.mu.Unlock()
	if stopped {
		_ = a.stopRun(l.run)
	}
	go l.lead(way)
	return true
}

func (l *hydraLead) lead(way *hydraWay) {
	defer l.app.hydraGoing.Delete(l.run)
	defer l.app.underWay("your computers are at work on “" + titleFrom(l.goal) + "”")()
	defer l.stop()
	if l.app.askHub(false) {
		l.app.node.heartbeat() // who is free: as last heard, whoever said how it's done is still at that
	}
	end := hydraEnd{Why: hydraBroke}
	_ = hydraGuarded("a run", func() { end = way.work(l) })
	l.over(end)
}

// hydraLeads is whether a chat's run is being led now.
func (a *App) hydraLeads(chat string) bool { _, ok := a.hydraGoing.Load(chat); return ok }

// hydraLeadsRun is whether it's that run of the chat, which may have others from before.
func (a *App) hydraLeadsRun(chat string, r *LongRun) bool {
	l := a.hydraLeadOf(chat)
	return l != nil && l.began.Equal(r.Began) || l == nil && a.hydraLeads(chat)
}

// ranForNothing is whether nothing came of a run of Hydra's that's over, or it was stopped before anything had. Its message can be
// sent again then, or changed, as with any reply (GenManager.Start, and lrNothing in web/long-run.js). Of a game that stays as it
// was the reply says why, and that's nothing too.
func (m *SessionMessage) ranForNothing() bool {
	r := m.LongRun
	return r != nil && r.Hydra && r.Made == 0 && (m.Content == "" || r.Kind == "hydra-change" || r.Kind == "hydra-more")
}

func (a *App) hydraLeadOf(chat string) *hydraLead {
	v, _ := a.hydraGoing.Load(chat)
	l, _ := v.(*hydraLead)
	return l
}

// hydraStops has whoever leads a chat's run stop, hydraDrops as well when the chat is about to be deleted, and hydraGone waits
// until nobody leads it any more.
func (a *App) hydraStops(chat string) {
	if l := a.hydraLeadOf(chat); l != nil {
		l.stop()
	}
}

func (a *App) hydraDrops(chat string) {
	if l := a.hydraLeadOf(chat); l != nil {
		l.gone.Store(true)
		l.stop()
	}
}

func (a *App) hydraGone(chat string, wait time.Duration) {
	for end := time.Now().Add(wait); a.hydraLeads(chat) && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
	}
}

// afterRun has a message wait whose chat's last run was stopped and isn't over yet: what was finished of a pixel game still goes
// into it, for up to 20 seconds (putsIn), and until Dec 31 2026 the message came back meanwhile, with the advice to stop what had
// been stopped. It's asked before the chat is read, which then has that run's end in it. A run that's at work refuses the message.
// Stop, pressed while it waits, has it not sent at all (hydraUnsends). That its window was left is no such sign: then it goes on.
func (a *App) afterRun(chat string) error {
	if !a.hydraLeads(chat) {
		return nil
	}
	l := a.hydraLeadOf(chat)
	if l == nil || !l.stopped() {
		if s, err := a.sessions.Get(chat); err != nil || longRunOf(s) == nil || longRunOf(s).State == "working" {
			return errHydraAtWork
		}
	}
	if l == nil {
		a.hydraGone(chat, hydraEnds)
	} else {
		l.next.Store(nextWaits)
		for end := time.Now().Add(hydraEnds); a.hydraLeads(chat) && l.next.Load() == nextWaits && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		}
		if l.next.Swap(nextNone) == nextUnsent {
			return errHydraUnsent
		}
	}
	if a.hydraLeads(chat) || l != nil && l.hurries() { // (Chimera is quitting, or the chat was deleted: nothing begins any more)
		return errHydraEnds
	}
	return nil
}

// hydraUnsends has the message that waits for a chat's stopped run not be sent (POST /api/runs/{id}/stop-waiting). false: none waits,
// and one that did is being answered by now.
func (a *App) hydraUnsends(chat string) bool {
	l := a.hydraLeadOf(chat)
	return l != nil && (l.next.CompareAndSwap(nextWaits, nextUnsent) || l.next.Load() == nextUnsent)
}

// hydraQuits ends all runs as Chimera quits: what's done is in their replies then.
func (a *App) hydraQuits(wait time.Duration) {
	var chats []string
	a.hydraGoing.Range(func(chat, _ any) bool {
		if l := a.hydraLeadOf(chat.(string)); l != nil {
			l.quits.Store(true)
			l.stop()
			chats = append(chats, chat.(string))
		}
		return true
	})
	for end, i := time.Now().Add(wait), 0; i < len(chats); i++ {
		a.hydraGone(chats[i], time.Until(end))
	}
}

func (l *hydraLead) stopped() bool { return l.ctx.Err() != nil }

// hurries is whether its end has to be written in a moment.
func (l *hydraLead) hurries() bool { return l.quits.Load() || l.gone.Load() }

// ---------- who takes part ----------

// hydraAsker is what a message goes with that says who may work on it.
type hydraAsker struct {
	want    string // the picked model, "" for Best available
	target  string // the computer it was picked on, "" for wherever it is
	private bool   // only this owner's computers
	engine  bool   // the picked model is an engine of this computer's
}

func (req chatReq) hydraAsker() hydraAsker {
	_, engine := engineID(req.Model)
	return hydraAsker{want: req.Model, target: req.Target, private: req.Private, engine: engine}
}

// hydraHere is this computer, beyond what its network knows of it.
type hydraHere struct {
	up     bool                      // an engine is starting, running or stopping: it has the graphics chip to itself
	holds  bool                      // its memory is full of a cable pair's layers, which its host may not have heard of, or be gone
	runs   func(name string) bool    // whether it's this one, and still running
	models []ModelInfo               // all of its Ollama's models, shared or not
	places func(m ModelInfo) (n int) // how many answers at once one gives
}

// hydraLanes is the computers that take work now: those that lend, once for each answer they give at a time, and this one,
// lending or not.
func (a *App) hydraLanes(q hydraAsker) []hydraLane {
	cfg := a.config()
	var devices []DeviceView
	if _, _, _, snap := a.node.view(true); snap != nil && a.askHub(false) { // with the host out of reach nobody gets anything
		devices = snap.Devices
	}
	here := hydraHere{up: a.engines.AnyRunning(), holds: a.cable.Holding() != "", runs: a.engines.GoesOn, models: a.annotate(a.ollama.State().Models), places: a.hydraPlaces}
	for i := range here.models { // one that's being loaded for somebody is there as good as already
		here.models[i].Loaded = here.models[i].Loaded || a.ollama.queue.uses(here.models[i].Name)
	}
	return hydraLanesOf(devices, cfg, here, q)
}

// hydraLanesOf works them out. Each has the chat's model where it's there, else its biggest; another computer's may be an
// engine it lends. A picked model that's far smaller than what the others have isn't for a big job: each has its biggest then.
// Else whoever has the small one was left out with it, whatever else was there (Dec 30 2026: two of five computers, for a
// 9B beside a 56B). Unless that leaves fewer of them. The page has the same rules once more (hydraWho in web/hydra.js).
func hydraLanesOf(devices []DeviceView, cfg Config, here hydraHere, q hydraAsker) []hydraLane {
	lanes := hydraLanesWith(devices, cfg, here, q)
	top, has, small := biggestOf(lanes), 0, 0
	for _, l := range lanes {
		if normModel(l.model) == normModel(q.want) {
			if has++; tooSmallBeside(l.params, top) {
				small++
			}
		}
	}
	lanes = withoutSmall(lanes)
	if has > 0 && small == has {
		q.want, q.target = "", ""
		if all := withoutSmall(hydraLanesWith(devices, cfg, here, q)); computersOf(all) >= computersOf(lanes) {
			return all
		}
	}
	return lanes
}

// computersOf is how many computers lanes are at.
func computersOf(lanes []hydraLane) int {
	at := map[string]bool{}
	for _, l := range lanes {
		at[l.computer()] = true
	}
	return len(at)
}

func hydraLanesWith(devices []DeviceView, cfg Config, here hydraHere, q hydraAsker) (lanes []hydraLane) {
	at, me := 0, (*DeviceView)(nil) // where this computer stands among them
	for i := range devices {
		d := &devices[i]
		if d.ID == cfg.DeviceID {
			at, me = len(lanes), d
			continue
		}
		if !d.takesPart() || q.private && !sameOwner(d.Owner, cfg.Owner) {
			continue
		}
		named := q.target == d.ID // picked on that computer, it may be one that's lent only by its name
		if m, ok := hydraModel(d.Models, q.want, named, func(m ModelInfo) bool { return m.Engine || d.OllamaOK }); ok {
			if by := slices.IndexFunc(d.Models, func(m ModelInfo) bool { return named && normModel(m.Name) == normModel(q.want) }); by >= 0 && normModel(m.Name) != normModel(q.want) {
				continue // the picked one doesn't take part, and another would push it out of that computer's memory
			}
			lanes = append(lanes, d.seats(m)...)
		}
	}
	return slices.Insert(lanes, at, hydraLanesHere(me, cfg, here, q, len(lanes) > 0)...)
}

// hydraLanesHere is this computer's own. An engine that's up is what it works with, if it's lent; none is started for this,
// since a big one takes minutes. Where the chat's model is an engine the computer is left to it. Its person's own programs
// go first, as long as somebody else is there.
func hydraLanesHere(me *DeviceView, cfg Config, here hydraHere, q hydraAsker, others bool) []hydraLane {
	lends := me != nil && me.takesPart()
	switch {
	case q.engine, here.holds, me != nil && me.holdsLayers():
		return nil
	case here.up:
		if m, ok := hydraModel(modelsOf(me), q.want, false, func(m ModelInfo) bool { return m.Engine && here.runs != nil && here.runs(m.Name) }); lends && ok {
			return me.seats(m)
		}
		return nil
	case me != nil && me.GivesWay && others:
		return nil
	}
	m, ok := hydraModel(here.models, q.want, true, func(m ModelInfo) bool { return !m.Engine })
	if !ok {
		return nil
	}
	if by := slices.IndexFunc(modelsOf(me), func(o ModelInfo) bool { return !o.Engine && normModel(o.Name) == normModel(m.Name) }); lends && by >= 0 {
		return me.seats(me.Models[by]) // through the network, whose host then knows that it's busy
	}
	n := m.Places
	if here.places != nil {
		n = here.places(m)
	}
	return hydraSeats(hydraLane{name: cfg.DeviceName, here: true, owner: cfg.Owner}, m, n)
}

func modelsOf(d *DeviceView) []ModelInfo {
	if d == nil {
		return nil
	}
	return d.Models
}

func (d DeviceView) takesPart() bool {
	return d.Online && d.Lending && !d.Draining && !d.GivesWay && d.runsModels() && !d.holdsLayers()
}

// holdsLayers is whether its memory is full of a cable pair's model.
func (d DeviceView) holdsLayers() bool {
	return slices.ContainsFunc(d.Pairs, func(p PairView) bool {
		return slices.Contains([]string{"starting", "ready", "stopping", "holding"}, p.State)
	})
}

func (d DeviceView) seats(m ModelInfo) []hydraLane {
	n := max(d.Slots, 1)
	if m.Places > 0 { // more would only wait for each other there
		n = min(n, m.Places)
	}
	return hydraSeats(hydraLane{device: d.ID, name: d.Name, owner: d.Owner, busy: d.Busy >= n}, m, n)
}

// withoutSmall leaves out models that are far smaller than the biggest: they'd be the quickest, and write most of it.
func withoutSmall(lanes []hydraLane) []hydraLane {
	top := biggestOf(lanes)
	return slices.DeleteFunc(lanes, func(l hydraLane) bool { return tooSmallBeside(l.params, top) })
}

func biggestOf(lanes []hydraLane) (top float64) {
	for _, l := range lanes {
		top = max(top, l.params)
	}
	return top
}

// tooSmallBeside: under a quarter of the biggest and under 10 billion parameters, or one of a phone's size beside a real one.
func tooSmallBeside(params, top float64) bool {
	return params < 10 && params < top/4 || params < 6 && top >= 9
}

const hydraSeatsMost = 4 // at one computer

func hydraSeats(l hydraLane, m ModelInfo, n int) (seats []hydraLane) {
	l.model, l.params, l.speed, l.loaded, l.room = m.Name, m.ParamsB, m.Speed(), m.Loaded, m.CtxMax
	l.sees, l.starts = m.HasCap("vision"), m.Engine && !m.Loaded
	for i := range clampInt(n, 1, hydraSeatsMost) {
		l.seat = i
		seats = append(seats, l)
	}
	return seats
}

// hydraModel is the model a computer works with: the one wanted, else the biggest. Of two alike, as two versions of one model are,
// it's the one that's loaded, and only else the quicker one: for the other one the first would have to go, with whoever uses it (on
// Dec 30 2026 a game's pieces waited 16 minutes on a Mac Studio for a second version of the model that two chats were using).
// named: the one wanted may be lent only to those who pick it by its name.
func hydraModel(models []ModelInfo, want string, named bool, takes func(ModelInfo) bool) (best ModelInfo, ok bool) {
	var can []ModelInfo
	top := 0.0
	for _, m := range models {
		asked := want != "" && normModel(m.Name) == normModel(want)
		if !m.ForChat() || !autoPick(m) && !(asked && named) || !takes(m) || m.Remote != "" || m.Fault != "" || m.Fits == "too_big" {
			continue
		}
		if asked {
			return m, true
		}
		can, top = append(can, m), max(top, m.ParamsB)
	}
	for _, m := range can {
		if m.ParamsB >= hydraAlike*top && (!ok || m.Loaded && !best.Loaded || m.Loaded == best.Loaded && m.Speed() > best.Speed()) {
			best, ok = m, true
		}
	}
	return best, ok
}

// hydraAlike is the share of the biggest one's size from which on a model counts as big (HYDRA_ALIKE in web/hydra.js).
const hydraAlike = 0.97

// planners is who plans, the best first: the chat's own model where it was picked, then elsewhere; then this owner's
// computers before others', one whose model is loaded before one that has to load it, and the quicker one. Whoever is at
// something already comes last, since that may take minutes, and small ones don't take part at all (withoutSmall).
func (l *hydraLead) planners() []hydraLane {
	lanes := slices.DeleteFunc(l.lanes(), func(x hydraLane) bool { return x.seat > 0 })
	owner := l.app.config().Owner
	score := func(x hydraLane) (n float64) {
		if l.req.Model != "" && normModel(x.model) == normModel(l.req.Model) {
			n += 4e6
			if x.device == l.req.Target || x.here && l.req.Here {
				n += 4e6
			}
		}
		if sameOwner(x.owner, owner) {
			n += 2e6
		}
		if x.loaded {
			n += 1e6
		}
		if x.busy {
			n -= 1e8
		}
		return n + x.speed
	}
	slices.SortStableFunc(lanes, func(x, y hydraLane) int { return cmp.Compare(score(y), score(x)) })
	return lanes
}

// there is whether a computer can still bring the answer it's writing: also one that takes nothing new, since it finishes what
// it's at before it goes. This one is in the list one way or the other, as its lending is switched on and off.
func (l *hydraLead) there(on hydraLane) bool {
	own := l.app.config().DeviceID
	same := func(o hydraLane) bool { return o.computer() == on.computer() || on.here && o.device == own }
	finishes := func(d DeviceView) bool { return d.ID == on.device && d.Online && d.Draining }
	return slices.ContainsFunc(l.lanes(), same) || slices.ContainsFunc(l.app.node.devices(), finishes)
}

// ---------- a prompt ----------

// ask has a computer answer one prompt, in a chat of its own or the one that goes on, and waits for it. An answer that's
// no use to anybody any more (ctx) is called off.
func (l *hydraLead) ask(ctx context.Context, on hydraLane, q hydraPrompt) (said hydraSaid, err error) {
	said.Chat = q.Chat
	if err := ctx.Err(); err != nil {
		return said, err
	}
	g := l.app.gens
	req := chatReq{SessionID: q.Chat, Message: q.Words, Model: on.model, Target: on.device, Here: on.here, Private: l.req.Private, Thinking: "off", Detail: "off", plain: true, lookUp: q.LookUp,
		NoWeb: l.req.NoWeb || l.noWeb || !q.Web, NoNotes: l.noNote || !q.Notes, Step: &runStepReq{Run: l.run, Phase: q.Phase, Title: q.Title, Doing: q.Doing, Tokens: q.Tokens}}
	if q.Think {
		req.Thinking = "low"
	}
	for _, p := range q.Pics {
		at, err := l.app.uploadOf(p)
		if err != nil {
			return said, err
		}
		req.Attachments = append(req.Attachments, at)
	}
	gen, err := g.Start(req)
	if err != nil {
		return said, err
	}
	said.Chat = gen.sessionID
	written := make(chan struct{})
	tells, shared := ctx.Value(hydraEar{}).(func(hydraTold)) // whoever shares it out hears how it goes (hydra_share.go)
	var word hydraWord
	var wordMu sync.Mutex
	if !shared {
		tells = func(what hydraTold) { wordMu.Lock(); word.told(what); wordMu.Unlock() }
	}
	tells(hydraAsked)
	defer tells(hydraBack)
	go func() {
		defer close(written)
		for g.writes(gen) {
			past, ch := gen.Subscribe()
			for _, ev := range past {
				ev.tellHydra(tells)
			}
			if ch == nil { // written, and not in its chat yet
				time.Sleep(20 * time.Millisecond)
				continue
			}
			for ev := range ch { // closed at its end
				ev.tellHydra(tells)
			}
		}
	}()
	most := q.Most
	if most == 0 {
		most = hydraMost
	}
	late, look := time.NewTimer(most), time.NewTicker(hydraLook)
	defer late.Stop()
	defer look.Stop()
	var away time.Time
	var enough <-chan time.Time
	over := ctx.Done()
	call := func(off error) { // it's called off, for that reason
		if err == nil {
			err, over, enough = off, nil, time.After(hydraLetsGo)
			_ = g.Cancel(gen.id)
		}
	}
	for going := true; going; {
		select {
		case <-written:
			going = false
		case <-over:
			call(ctx.Err())
		case <-late.C:
			call(errHydraLong)
		case <-enough: // it doesn't end although it was called off: nobody waits for it
			return said, err
		case <-look.C:
			if l.there(on) {
				away = time.Time{}
			} else if away.IsZero() {
				away = time.Now()
			} else if time.Since(away) > hydraGone {
				call(errHydraAway)
			}
			wordMu.Lock()
			silent := !shared && (word.waits || !word.out.IsZero() && time.Since(word.out) > hydraLoads) // (a long prompt is read for a while)
			wordMu.Unlock()
			if silent && slices.ContainsFunc(l.lanes(), func(o hydraLane) bool { return o.computer() != on.computer() && !o.busy }) {
				call(errHydraSilent) // nobody else does it meanwhile, so the next one is asked
			}
		}
	}
	s, gerr := l.app.sessions.Get(gen.sessionID)
	if gerr != nil || len(s.Messages) == 0 {
		return said, errors.New("its chat is gone")
	}
	said.Msg = s.Messages[len(s.Messages)-1]
	if n := len(s.Messages); n > 1 {
		said.Hits = s.Messages[n-2].DocHits
	}
	if readTheWeb(s.Messages) {
		l.fromTheWeb()
	}
	said.Text = strings.TrimSpace(said.Msg.Content)
	switch {
	case err != nil:
	case said.Msg.Status == "cancelled":
		err = errHydraTold
	case said.Msg.Status != "":
		err = errors.New(firstOf(said.Msg.Error, "it didn't come through"))
	}
	return said, err
}

// uploadOf readies a file on this computer to go with a message, as the page's files are.
func (a *App) uploadOf(path string) (at chatAttachment, err error) {
	from, err := os.Open(path)
	if err != nil {
		return at, err
	}
	defer from.Close()
	if err := os.MkdirAll(a.uploadDir(), 0o700); err != nil {
		return at, err
	}
	at = chatAttachment{Upload: randomID(12), Path: filepath.Base(path)}
	to, err := os.OpenFile(filepath.Join(a.uploadDir(), at.Upload), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return at, err
	}
	_, err = io.Copy(to, from)
	if cerr := to.Close(); err == nil {
		err = cerr
	}
	return at, err
}

// writes is whether a reply is still being written, or not in its chat yet.
func (g *GenManager) writes(gen *generation) bool {
	return len(g.going(func(x *generation) bool { return x == gen })) > 0
}

// ---------- the run's block ----------

// phase says that a phase begins, how many steps it takes (0: not known), and what the block has under its title
// meanwhile ("": as it was).
func (l *hydraLead) phase(id string, of int, says string) {
	_ = l.app.changeRun(l.run, func(r *LongRun, _ *SessionMessage) error {
		if r.State != "working" {
			return errRunOver
		}
		if p := r.begin(id, "", time.Now()); of > 0 {
			p.Of = of
		}
		if says != "" {
			r.Says = shortLine(says, 300)
		}
		return nil
	})
}

// phaseOver ends a phase whose number of steps nobody could say.
func (l *hydraLead) phaseOver(id string) {
	_ = l.app.changeRun(l.run, func(r *LongRun, _ *SessionMessage) error {
		if p, now := r.phase(id), time.Now(); p != nil && p.Began != nil && p.Ended == nil {
			p.Ended = &now
		}
		return nil
	})
}

// named gives the run its title: the message stands right above it, so its first words again would say nothing.
func (l *hydraLead) named(title string) {
	if title = shortLine(strings.TrimSpace(title), 60); title != "" {
		l.title = title
		_ = l.app.changeRun(l.run, func(r *LongRun, _ *SessionMessage) error { r.Title = title; return nil })
	}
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

// fromTheWeb marks the run: some of its words come from the web, so its chat has read it from now on.
func (l *hydraLead) fromTheWeb() {
	_ = l.app.changeRun(l.run, func(r *LongRun, _ *SessionMessage) error { r.Web = true; return nil })
}

// brings puts what was made into the chat's folder and shows it under the block, again with each better version.
func (l *hydraLead) brings(folder string, show ...string) {
	if err := l.app.runBrings(context.Background(), l.run, runBrought{Folder: folder, Show: show}); err != nil {
		l.app.logRun(l.run, err)
	}
}

// over ends the run with what came of it. One that was stopped keeps what's done. With a full disk it's tried again until
// it's written, as a reply is.
func (l *hydraLead) over(end hydraEnd) {
	made := false
	last := func(r *LongRun, m *SessionMessage) {
		if end.Text != "" {
			m.Content = end.Text
		}
		m.Note = end.Note
		made = m.Content != "" || r.Made > 0
		switch {
		case l.quits.Load():
			r.Says = "Chimera was closed while your computers were at work on this. What was done by then is here."
			if !made {
				r.Says = "Chimera was closed while your computers were at work on this."
			}
		case !made && !l.stopped():
			r.Naught = true
			r.Says = shortLine(sentence(firstOf(end.Why, end.Says, "nothing came of it")), 300)
		case end.Says != "":
			r.Says = shortLine(end.Says, 300)
		}
	}
	for {
		state := "stopped"
		if s, err := l.app.sessions.Get(l.run); err == nil && !l.stopped() {
			if r := longRunOf(s); end.Text != "" || r != nil && r.Made > 0 || s.Messages[len(s.Messages)-1].Content != "" {
				state = "done"
			}
		}
		err := l.app.endRun(l.run, state, last)
		if err == nil || errors.Is(err, errRunOver) || errors.Is(err, os.ErrNotExist) || !notWritten(err) || l.hurries() {
			if err != nil && !errors.Is(err, errRunOver) && !errors.Is(err, os.ErrNotExist) {
				l.app.logRun(l.run, err)
			}
			break
		}
		l.app.logRun(l.run, err)
		time.Sleep(saveAgainIn)
	}
	if !made && !l.stopped() {
		log.Printf("hydra: %s", firstOf(end.Why, "nothing came of it"))
	}
}
