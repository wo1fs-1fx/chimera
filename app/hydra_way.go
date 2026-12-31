package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// How a message is done best when Hydra is on (hydra_lead.go). What the tests of Dec 27 to 29 2026 said: many separate
// pieces are cut up, and what comes is richer and there sooner; one coherent thing (a website, a report, a story) is made
// by one computer, and cut into parts it took four times as long and came out poorer. So most messages stay with one.
//
// A program says what it can by itself (fromOneHand, mayBeMore, and which games in hydra_game_meant.go). For the rest the
// chat's own model gets one short question, with thinking off, and anything but a clear answer means one computer.

// hydraWay is a way your computers can do a message together.
type hydraWay struct {
	id, name string // its name is the run's title until there's a better one
	when     string // what it's right for, for the question
	sure     string // a second question, for what takes all computers a good while ("": none), and
	saysSure string // the word its answer has to begin with,
	notSure  string // and why one computer does it when it doesn't ("": as when nobody is sure)
	web      bool   // what comes of it stands on the web
	phases   func(l *hydraLead) []RunPhase
	work     func(l *hydraLead) hydraEnd
}

// hydraWays are those a model may pick. A pile of things that are there already is known by its lists (alike).
func (l *hydraLead) hydraWays(s *Session) []*hydraWay {
	if worksOnFiles(s) { // only its own model can read them: but a game that Hydra made there may grow
		return slices.DeleteFunc([]*hydraWay{hydraMoreGameWay(l.app, s), hydraChangeGameWay(s)}, func(w *hydraWay) bool { return w == nil })
	}
	ways := []*hydraWay{hydraPiecesWay(), hydraTableWay()}
	if sideGameAsked(l.goal) { // there's one kind of game it can make, and a model that sees a way for games picks it for any (Dec 30 2026)
		ways = append(ways, hydraGameWay())
	}
	if l.req.NoWeb || s.NoWeb || !l.app.webOn() {
		ways = slices.DeleteFunc(ways, func(w *hydraWay) bool { return w.id == "table" })
	}
	if len(l.lanes()) < 2 { // one after the other it's no quicker, and nobody sees the whole
		ways = slices.DeleteFunc(ways, func(w *hydraWay) bool { return w.id == "pieces" })
	}
	if w := hydraMoreGameWay(l.app, s); w != nil {
		ways = append(ways, w, hydraChangeGameWay(s))
	}
	return ways
}

// pick says how the message is done: nil for one computer, with why in words for the person ("": nothing to say).
func (l *hydraLead) pick(ctx context.Context, gen *generation, s *Session, m hydraMessage) (*hydraWay, string) {
	if why := l.fromOneHand(gen, s); why != "" {
		return nil, why
	}
	if way, why := l.gameMeant(s); way != nil { // clearly a pixel game, or a change to the one here: nobody has to be asked
		return way, why
	}
	if way, why := l.sameAgain(s); way != nil {
		return way, why
	}
	gen.emit(genEvent{Type: "status", Reason: "Hydra looks at how your computers do this best…"})
	if way, why := l.alike(ctx, gen, m); way != nil || why != "" || ctx.Err() != nil { // a why alone: one computer does it
		return way, why
	}
	alone := gameAlone(l.goal)
	if alone != "" && len(gamesOfChat(s)) == 0 { // a game of another kind is one thing, whatever a model would say. Beside a game that's here it may be about that one
		return nil, alone
	}
	if !mayBeMore(l.goal) && longRunOf(s) == nil { // "now with Nevada as well" says little, but not where there's a table
		return nil, "it's one thing, so one computer does it"
	}
	way, why := l.askWay(ctx, gen, l.hydraWays(s), m)
	if way == nil && alone != "" {
		why = alone
	}
	return way, why
}

// sameRe is a message that wants the last table once more, for something else: "Now the same for Finland", "Und dasselbe für Schweden, aber
// die zehn größten".
var sameRe = regexp.MustCompile(`(?i)^\W*(?:(?:(?:ok|okay|now|and|then|next|please|also|great|thanks|perfect|good)\W+)*(?:(?:do|make|make me|give me|show me|can you do|could you do|i want|i'd like|i need|try|get|get me)\s+)?(?:exactly\s+|just\s+)?(?:the\s+|that\s+)?same(?:\s+(?:thing|table|list|one))?(?:\s+again)?(?:\s+please)?,?\s+(?:for|with|but|in|of|about|on)\b` +
	`|(?:(?:jetzt|nun|und|dann|bitte|mach|mache|mach mir|gib mir|auch|noch)\W+)*(?:das\s?gleiche|das\s?selbe|die\s?(?:gleiche|selbe) (?:tabelle|liste))(?:\s+(?:nochmal|noch einmal|bitte))?,?\s+(?:für|mit|aber|in|von|zu)(?:\s|$)` +
	`|(?:(?:et|maintenant|puis|fais|fais-moi|donne-moi)\W+)*(?:la même chose|le même tableau|la même liste|pareil),?\s+(?:pour|avec|mais|en|de|dans|sur)\b` +
	`|(?:(?:y|ahora|haz|hazme|dame)\W+)*(?:lo mismo|la misma tabla|la misma lista),?\s+(?:para|con|pero|en|de|sobre)\b)`)

// sameAgain has such a message go the way its table went. Asked how that's done, a model now and then calls it a small thing, and one computer
// wrote it from memory: Finland's third largest lake was missing. (nil: it's no such message.)
func (l *hydraLead) sameAgain(s *Session) (*hydraWay, string) {
	n := len(s.Messages) - 3 // the reply before it
	if n < 0 || utf8.RuneCountInString(l.goal) > 300 || !sameRe.MatchString(l.goal) {
		return nil, ""
	}
	if r := s.Messages[n].LongRun; r == nil || !r.Hydra || r.Kind != "hydra-table" || r.State != "done" {
		return nil, ""
	}
	for _, w := range l.hydraWays(s) {
		if w.id == "table" {
			return w, "It's the same table once more, for something else."
		}
	}
	return nil, ""
}

// fromOneHand is why a message goes to one computer without asking anybody, "" when that isn't clear.
func (l *hydraLead) fromOneHand(gen *generation, s *Session) string {
	asked := SessionMessage{}
	if n := len(s.Messages) - 2; n >= 0 {
		asked = s.Messages[n]
	}
	called := slices.DeleteFunc(slices.Clone(l.called), func(name string) bool { return name == "pixel-art" })
	r := longRunOf(s)
	l.filed = l.withFile(asked) // a list in a file counts as if it stood in the message (hydra_alike.go)
	switch {
	case s.StepOf != "":
		return "it's a step of a run"
	case r != nil && !r.Hydra && r.State == "working":
		return "a script's run is still at work in this chat"
	case asked.By != "":
		return "it's a message of Chimera's own"
	case gen.edit != nil || l.req.Edits:
		return "it's a change to the page that's here"
	case l.filed == "" && (len(l.req.Attachments) > 0 || len(l.req.Images) > 0 || len(asked.Attached) > 0):
		return "it goes with files"
	case len(s.WorkIn) > 0:
		return "it works in an open program"
	case len(s.Docs) > 0:
		return "it's answered from your documents"
	case s.VMC != nil && s.VMC.On:
		return "this chat has its visual memory on"
	case len(called) > 0:
		return "/" + called[0] + " is made in one go"
	case l.filed == "" && worksOnFiles(s) && hydraMoreGameWay(l.app, s) == nil:
		return "this chat has files, which only its own model can read"
	case l.filed == "" && l.hasTools(s) && (aboutFiles.MatchString(l.goal) || namesAFile(l.goal)):
		return "it's about files, which this chat's own model can work with"
	case len(l.lanes()) == 0:
		return "no other computer is there for it"
	}
	return ""
}

// aboutFiles are what a message has that wants something done with files. (A spreadsheet isn't among them: a table that's
// looked up comes with one.)
var aboutFiles = regexp.MustCompile(`(?i)\b(files?|folders?|word document|docx?|pdfs?|power ?point|pptx|zip|desktop|downloads)\b`)

// namesAFile is whether one of a message's words is a file or a folder with its path, or the name of a document: "for each thing in
// ~/Documents/prices.csv". Not what only looks like a file's name, as Node.js does, nor the address of a page.
func namesAFile(text string) bool {
	return slices.ContainsFunc(strings.Fields(text), func(w string) bool {
		w = strings.Trim(w, "\"'`“”‘’()[]<>,;:.!?*")
		return !strings.Contains(w, "://") && (onDiskRe.MatchString(w) || documentRe.MatchString(w))
	})
}

var documentRe = regexp.MustCompile(`(?i)^[^/@]*[^/@.]\.(txt|md|csv|tsv|jsonl?|xml|log|rtf|pdf|docx?|xlsx?|pptx?|od[tsp]|epub|zip|html?|py)$`)

// hasTools is whether the chat's own model may work on this computer.
func (l *hydraLead) hasTools(s *Session) bool {
	return l.onEngine() || s.ToolsOn
}

// worksOnFiles is whether a chat is about files: you picked its folder, sent some along, or its model has worked in the
// folder with its tools. Another computer would get the words and see none of it.
func worksOnFiles(s *Session) bool {
	own := s.Folder == ""
	for i := range s.Messages {
		m := &s.Messages[i]
		if len(m.Attached) > 0 || m.Role == "user" && len(m.Files) > 0 || usedTools(m.Rounds) { // (a thought that was ended is a round too, and used none)
			return true
		}
		if m.LongRun != nil && m.LongRun.Folder != "" { // made by Chimera, for what a run brought
			own = true
		}
	}
	return !own
}

// severalWords are what a short message has that may be more than one thing. The question takes a second or two, so any
// longer one is asked about, in whatever language it is.
var severalWords = regexp.MustCompile(`(?i)\d|\b(each|every|all|several|many|some|both|different|various|list|table|catalog(ue)?|collection|series|set|pack|game|worlds?|levels?|monsters?|weapons?|boss(es)?|dozen|two|three|four|five|six|seven|eight|nine|ten|twelve|fifteen|twenty|thirty|forty|fifty|hundred)\b`)

const oneLiner = 70 // characters

// mayBeMore is whether a message may be more than one thing to make.
func mayBeMore(goal string) bool {
	return len(goal) > oneLiner || severalWords.MatchString(goal)
}

// ---------- the question ----------

const hydraWayWords = `Several computers stand ready, each with a model like you. Look at the request below and say how it is done best.

%s
If you aren't sure, it's "one".

Answer with this JSON and nothing else:
{"way": "one", "why": "one short plain sentence that says why, for the person who asked"}
%s
The request:
%s`

const hydraOneWhen = `one computer does all of it. That's right for nearly everything: a question, a talk, an explanation, advice, a letter, a story, an essay, a report, a comparison, a plan for a trip or a party, a program, a script, a web page, an app, a dashboard, a small game, a picture, a scene, slides, a change to something that's there, and whatever has to be saved as a file or needs files, a folder or a program on the person's computer. Also for a short list, like ten ideas, twenty words or the largest cities: what's written down in a minute isn't worth sharing out. Whatever has to fit together as one thing comes out better from one hand`

// How long nobody may hear anything of the answer: whoever says nothing by then is busy with something else. Once a computer
// has it, it may still have to load the model, which the reply needs as well.
var (
	hydraWayTime  = 45 * time.Second
	hydraWayLoads = 3 * time.Minute
)

// hydraWaySoon is when a free computer is asked as well, and hydraWayLoad when the one that has the question only loads the model
// for it, as far as that's known (shorter in a test).
var (
	hydraWaySoon = 15 * time.Second
	hydraWayLoad = time.Minute
)

// asking gives a way to ask short questions of the chat's model, just as the reply will be asked for: of the same model, on the
// same computer and in the same window, so that nothing is loaded twice. Where the chat's model is an engine, which reads for
// long and may not even be up, another computer is asked. And when the answer isn't there after a moment, since that computer
// is busy, one that's free is asked as well, and the first answer counts: on Dec 29 2026 a pile of mails waited six minutes for
// a busy Mac Studio beside two idle computers, and then one computer did it all. nil when nobody is there. over ends it.
func (l *hydraLead) asking(ctx context.Context, gen *generation, m hydraMessage, need int) (ask func(q submitReq) (string, bool), over func()) {
	who := l.planners()
	if len(who) == 0 {
		return nil, nil
	}
	engine := l.onEngine()
	on := who[max(0, slices.IndexFunc(who, func(x hydraLane) bool { return !x.starts }))]
	first := hydraRoute{model: on.model, target: on.device, here: on.here, at: l.idOf(on), loads: hydraWayTime}
	if !engine {
		reply := chatTokens(m.history) + 2048 // as run counts
		first = hydraRoute{model: l.req.Model, target: l.req.Target, here: l.req.Here && l.req.Model != "", at: l.req.Target, loads: hydraWayLoads, need: reply + l.app.thinkingRoom(l.req, reply)}
		if gen.tools != nil { // with its tools it may be another model's, and its window is always the same
			if t, ok := l.app.ollamaModel(gen.tools.model); ok {
				first.model, first.target, first.here, first.window = t.Name, "", true, toolsWindow(t)
			}
		}
		if m.ready != nil {
			m.ready(ctx)
		}
	}
	first.need = max(first.need, need)
	ctx, stop := context.WithCancel(ctx)
	ask = func(q submitReq) (string, bool) {
		ctx, stop := context.WithCancel(ctx) // whoever is slower is called off
		defer stop()
		type answer struct {
			said string
			ok   bool
		}
		got := make(chan answer, 2) // no more than two are at it at a time
		one := func(r hydraRoute, hears func(genEvent)) {
			said, ok := l.askOn(ctx, gen, r, q, hears)
			got <- answer{said, ok}
		}
		soon := time.NewTimer(hydraWaySoon)
		defer soon.Stop()
		var at atomic.Value // the computer that has the first one, as far as that's known
		var loads atomic.Bool
		at.Store(first.at)
		go one(first, func(ev genEvent) { // (it waits for nobody: also the slower one has to come to its end)
			switch ev.Type {
			case "assigned":
				at.Store(ev.Device)
				if loads.Store(!engine && l.onlyLoads(gen, ev)); loads.Load() {
					soon.Reset(hydraWayLoad)
				}
			case "delta", "requeued":
				if loads.Swap(false) {
					soon.Reset(hydraWaySoon)
				}
			}
		})
		waits, late, asked := 1, false, map[string]bool{}
		another := func() {
			asked[at.Load().(string)] = true
			on, ok := l.freeBeside(asked, max(need, q.NeedCtx))
			if !ok { // somebody may be free soon
				soon.Reset(hydraLook)
				return
			}
			log.Printf("hydra: its question isn't answered yet, so %s on %s is asked as well", on.model, on.name)
			waits, asked[l.idOf(on)] = waits+1, true
			go one(hydraRoute{model: on.model, target: on.device, here: on.here, at: l.idOf(on), loads: hydraWayTime, need: need, beside: true}, func(genEvent) {})
		}
		for waits > 0 {
			select {
			case a := <-got:
				if waits--; a.ok {
					return a.said, true
				}
				if late && ctx.Err() == nil { // that one declined: the next
					another()
				}
			case <-soon.C:
				if late = true; waits < 2 {
					another()
				}
			}
		}
		return "", false
	}
	return ask, stop
}

// hydraRoute is the way a short question goes.
type hydraRoute struct {
	model, target string
	here          bool
	at            string        // the computer it goes to, "" for whichever the network finds
	loads         time.Duration // how long it may take once the computer has it
	need          int
	window        int  // the one it's asked in, where that's always the same: another would have the model loaded again
	beside        bool // it's asked only because another one is busy
}

// askOn asks one question by one route. Nobody waits long for a word: only while a model is loaded that the reply needs too.
// hears is told of what comes, and mustn't wait.
func (l *hydraLead) askOn(ctx context.Context, gen *generation, r hydraRoute, q submitReq, hears func(genEvent)) (string, bool) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	late := time.AfterFunc(hydraWayTime, stop)
	defer late.Stop()
	if r.here {
		late.Reset(r.loads)
	}
	req := submitReq{Model: r.model, Target: r.target, Private: l.req.Private, Think: "off", NoShift: true, NeedCtx: max(r.need, q.NeedCtx),
		Messages: q.Messages, Options: q.Options, Purpose: "Hydra: how to do it"}
	if r.window > 0 && q.NeedCtx <= r.window {
		req.NeedCtx, req.Options = r.window, maps.Clone(q.Options)
		req.Options["num_ctx"] = r.window
	}
	var said strings.Builder
	ev := l.prompt(ctx, gen, r, req, func(ev genEvent) {
		switch ev.Type {
		case "assigned":
			late.Reset(r.loads)
		case "queued", "requeued", "replay":
			said.Reset()
			said.WriteString(ev.Content)
		case "delta":
			said.WriteString(ev.Content)
			late.Reset(hydraWayTime) // it's at work on it, and what's said of a pile takes longer than a word or two
		}
		hears(ev)
	})
	if ev.Type == "error" {
		log.Printf("hydra: its question came to nothing with %s: %s", firstOf(r.model, "the best available"), ev.Error)
	}
	return said.String(), ev.Type == "done"
}

// throughTheNetwork is how a question goes out (prompt, but in a test). Stop goes to the first computer's step, and with it
// both end.
func (l *hydraLead) throughTheNetwork(ctx context.Context, gen *generation, r hydraRoute, req submitReq, hear func(genEvent)) genEvent {
	if r.beside {
		if r.here {
			return l.app.runLocalPrompt(ctx, req, "", hear)
		}
		req.alone = true // there or not at all: here it would only wait behind the first
		return l.app.runPrompt(ctx, req, hear, nil)
	}
	return l.app.gens.promptOn(ctx, gen, req, r.here, hear)
}

// idOf is the id of a lane's computer.
func (l *hydraLead) idOf(on hydraLane) string {
	if on.here {
		return l.app.config().DeviceID
	}
	return on.device
}

// onlyLoads is whether the computer that has just taken the question has to load its model for it and has nothing else to do,
// as far as that's known. It gets more time then: the reply needs that model, and a load that's called off, since somebody else
// was quicker with the answer, would begin anew for it.
func (l *hydraLead) onlyLoads(gen *generation, ev genEvent) bool {
	models := l.app.ollama.State().Models
	for _, d := range l.app.node.devices() {
		if d.ID == ev.Device && (d.Busy > 1 || d.Elsewhere > 0) {
			return false
		}
		if d.ID == ev.Device && !ev.Local {
			models = d.Models
		}
	}
	i := slices.IndexFunc(models, func(m ModelInfo) bool { return normModel(m.Name) == normModel(ev.Model) })
	return i >= 0 && !models[i].Loaded && !(ev.Local && l.app.gens.anyLocalBut(func(x *generation) bool { return x == gen }))
}

// freeBeside is the best computer with nothing to do and room for the question, other than those that were asked (by their
// ids), and that needn't start an engine for it.
func (l *hydraLead) freeBeside(asked map[string]bool, need int) (hydraLane, bool) {
	busy := map[string]bool{}
	for _, d := range l.app.node.devices() {
		busy[d.ID] = d.Busy > 0
	}
	for _, on := range l.planners() {
		if id := l.idOf(on); !asked[id] && !busy[id] && !on.starts && on.holds(need) {
			return on, true
		}
	}
	return hydraLane{}, false
}

// askWay asks which of the ways is best.
func (l *hydraLead) askWay(ctx context.Context, gen *generation, ways []*hydraWay, m hydraMessage) (*hydraWay, string) {
	const unsure = "it's best from one hand"
	if len(ways) == 0 {
		return nil, unsure
	}
	question := l.wayQuestion(ways)
	one, over := l.asking(ctx, gen, m, estimateTokens(question)+2048)
	if one == nil {
		return nil, unsure
	}
	defer over()
	ask := func(words string, tokens int) (string, bool) {
		return one(submitReq{Messages: []ChatMessage{{Role: "user", Content: words}}, Options: map[string]any{"num_predict": tokens, "temperature": 0}})
	}
	said, ok := ask(question, 200)
	if !ok {
		return nil, unsure
	}
	id, why := readWay(said)
	for _, w := range ways {
		if w.id != id {
			continue
		}
		if w.sure != "" {
			if said, ok := ask(truncate(l.goal, 4000)+"\n\n---\n"+w.sure, 20); !ok {
				return nil, unsure
			} else if !beginsWith(said, w.saysSure) {
				return nil, firstOf(w.notSure, unsure)
			}
		}
		if !w.web && l.onEngine() && l.needsWeb(one) {
			return nil, "it needs the web, which this chat's own model searches itself"
		}
		return w, firstOf(why, "It's many separate things, so all your computers take part.")
	}
	switch id {
	case "one":
		return nil, firstOf(why, unsure)
	case "game": // it wasn't on offer, and its why speaks for all computers
		return nil, gameAloneKind
	}
	return nil, unsure
}

// needsWeb is whether a message in an engine's chat wants something from the web, asked with the words any message is asked
// about before its reply (web_chat.go). one asks whoever has just said which way is best: a small model of Ollama's here would
// be loaded beside the engine, and so it would for each piece that's looked up.
func (l *hydraLead) needsWeb(one func(q submitReq) (string, bool)) bool {
	s, err := l.app.sessions.Get(l.run)
	if err != nil || l.req.NoWeb || s.NoWeb || !l.app.webOn() {
		return false
	}
	if webAskRe.MatchString(l.goal) {
		return true
	}
	said, _ := one(submitReq{Messages: webQuestion(s.Messages[:max(0, len(s.Messages)-2)], l.goal), Options: map[string]any{"num_predict": 120, "temperature": 0}})
	searches, _ := readSearches(said)
	return len(searches) > 0
}

// onEngine is whether the chat's own model is an engine of this computer's.
func (l *hydraLead) onEngine() bool {
	_, engine := engineID(l.req.Model)
	return engine
}

func beginsWith(answer, word string) bool {
	return strings.HasPrefix(strings.ToLower(strings.Trim(answer, " \n*\"'.")), word)
}

func (l *hydraLead) wayQuestion(ways []*hydraWay) string {
	var b strings.Builder
	one := hydraOneWhen
	if !slices.ContainsFunc(ways, func(w *hydraWay) bool { return slices.Contains([]string{"game", "more", "change"}, w.id) }) {
		one = strings.Replace(one, "a small game", "a game", 1) // no way is there for a big one
	}
	fmt.Fprintf(&b, "\"one\": %s.\n", one)
	for _, w := range ways {
		fmt.Fprintf(&b, "%q: %s.\n", w.id, w.when)
	}
	before := ""
	if l.before != "" {
		before = "\n" + l.before
	}
	return fmt.Sprintf(hydraWayWords, b.String(), before, truncate(l.goal, 12_000))
}

var wayRe = regexp.MustCompile(`(?i)"way"\s*:\s*"([a-z]+)"`)

// readWay reads the answer: also one whose JSON was cut off.
func readWay(answer string) (id, why string) {
	var a struct{ Way, Why string }
	if !extractJSON(answer, &a) || a.Way == "" {
		for i, m := range wayRe.FindAllStringSubmatch(answer, -1) {
			if i > 0 && !strings.EqualFold(m[1], a.Way) { // it named two
				return "", ""
			}
			a.Way = m[1]
		}
	}
	return strings.ToLower(strings.TrimSpace(a.Way)), shortLine(strings.TrimSpace(a.Why), 200)
}

// readJSONOf reads a model's answer that was to be JSON alone, whatever stands around it.
func readJSONOf(answer string, into any) bool {
	return extractJSON(answer, into) || json.Unmarshal([]byte(strings.TrimSpace(answer)), into) == nil
}
