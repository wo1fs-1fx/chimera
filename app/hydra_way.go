package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// How a message is done best when Hydra is on (hydra_lead.go). What the tests of Dec 27 to 29 2026 said: many separate
// pieces are cut up, and what comes is richer and there sooner; one coherent thing (a website, a report, a story) is made
// by one computer, and cut into parts it took four times as long and came out poorer. So most messages stay with one.
//
// A program says what it can by itself (fromOneHand, mayBeMore). For the rest the chat's own model gets one short
// question, with thinking off, and anything but a clear answer means one computer.

// hydraWay is a way your computers can do a message together.
type hydraWay struct {
	id, name string // its name is the run's title until there's a better one
	when     string // what it's right for, for the question
	sure     string // a second question, for what takes all computers a good while ("": none), and
	saysSure string // the word its answer has to begin with
	byHeart  bool   // nobody looks anything up for it, so what needs the web isn't for it
	phases   func(l *hydraLead) []RunPhase
	work     func(l *hydraLead) hydraEnd
}

// hydraWays are those a model may pick. A pile of things that are there already is known by its lists (alike).
func (l *hydraLead) hydraWays(s *Session) []*hydraWay {
	if worksOnFiles(s) { // only its own model can read them: but a game that Hydra made there may grow
		return slices.DeleteFunc([]*hydraWay{hydraMoreGameWay(l.app, s)}, func(w *hydraWay) bool { return w == nil })
	}
	ways := []*hydraWay{hydraPiecesWay(), hydraTableWay(), hydraGameWay()}
	if l.req.NoWeb || s.NoWeb || !l.app.webOn() {
		ways = slices.DeleteFunc(ways, func(w *hydraWay) bool { return w.id == "table" })
	}
	if len(l.lanes()) < 2 { // one after the other it's no quicker, and nobody sees the whole
		ways = slices.DeleteFunc(ways, func(w *hydraWay) bool { return w.id == "pieces" })
	}
	if w := hydraMoreGameWay(l.app, s); w != nil {
		ways = append(ways, w)
	}
	return ways
}

// pick says how the message is done: nil for one computer, with why in words for the person ("": nothing to say).
func (l *hydraLead) pick(ctx context.Context, gen *generation, s *Session, m hydraMessage) (*hydraWay, string) {
	if why := l.fromOneHand(gen, s); why != "" {
		return nil, why
	}
	gen.emit(genEvent{Type: "status", Reason: "Hydra looks at how your computers do this best…"})
	if way, why := l.alike(ctx, gen, m); way != nil || why != "" || ctx.Err() != nil { // a why alone: one computer does it
		return way, why
	}
	if !mayBeMore(l.goal) && hydraMoreGameWay(l.app, s) == nil { // "make it bigger" says little, but not where there's a game
		return nil, "it's one thing, so one computer does it"
	}
	return l.askWay(ctx, gen, l.hydraWays(s), m)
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
	case l.filed == "" && l.hasTools(s) && (aboutFiles.MatchString(l.goal) || fileIn(l.goal)):
		return "it's about files, which this chat's own model can work with"
	case len(l.lanes()) == 0:
		return "no other computer is there for it"
	}
	return ""
}

// aboutFiles are what a message has that wants something done with files. (A spreadsheet isn't among them: a table that's
// looked up comes with one.)
var aboutFiles = regexp.MustCompile(`(?i)\b(files?|folders?|word document|docx?|pdfs?|power ?point|pptx|zip|desktop|downloads)\b`)

// fileIn is whether one of a message's words is a file or a folder with its path, or the name of a document: "for each thing in
// ~/Documents/prices.csv". Not what only looks like a file's name, as Node.js does, nor the address of a page.
func fileIn(text string) bool {
	return slices.ContainsFunc(strings.Fields(text), func(w string) bool {
		w = strings.Trim(w, "\"'`“”‘’()[]<>,;:.!?*")
		return !strings.Contains(w, "://") && (onDiskRe.MatchString(w) || documentRe.MatchString(w))
	})
}

var documentRe = regexp.MustCompile(`(?i)^[^/@]*[^/@.]\.(txt|md|csv|tsv|jsonl?|xml|log|rtf|pdf|docx?|xlsx?|pptx?|od[tsp]|epub|zip|html?|py)$`)

// hasTools is whether the chat's own model may work on this computer.
func (l *hydraLead) hasTools(s *Session) bool {
	_, engine := engineID(l.req.Model)
	return engine || s.ToolsOn
}

// worksOnFiles is whether a chat is about files: you picked its folder, sent some along, or its model has worked in the
// folder with its tools. Another computer would get the words and see none of it.
func worksOnFiles(s *Session) bool {
	own := s.Folder == ""
	for i := range s.Messages {
		m := &s.Messages[i]
		if len(m.Attached) > 0 || m.Role == "user" && len(m.Files) > 0 || len(m.Rounds) > 0 {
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

// asking is for questions to the chat's model before the reply, asked just as the reply will be asked for: on the same
// computer and in the same window, so that nothing is loaded twice. Where the chat's model is an engine, which reads for
// long and may not even be up, another computer is asked. need is the window a question takes, and over ends it. nil when
// nobody is there.
func (l *hydraLead) asking(ctx context.Context, gen *generation, m hydraMessage, need int) (ask func(q submitReq) (string, bool), over func()) {
	who := l.planners()
	if len(who) == 0 {
		return nil, nil
	}
	model, target, here, most, window := who[0].model, who[0].device, who[0].here, hydraWayTime, 0
	_, engine := engineID(l.req.Model)
	if !engine {
		reply := historyTokens(m.history) + 2048
		need = max(need, reply+l.app.thinkingRoom(l.req, reply))
		model, target, here, most = l.req.Model, l.req.Target, l.req.Here && l.req.Model != "", hydraWayLoads
		if gen.tools != nil { // with its tools it may be another model's, and its window is always the same
			if t, ok := l.app.ollamaModel(gen.tools.model); ok {
				model, target, here, window = t.Name, "", true, toolsWindow(t)
			}
		}
		if m.ready != nil {
			m.ready(ctx)
		}
	}
	ctx, stop := context.WithCancel(ctx)
	late := time.AfterFunc(hydraWayTime, stop)
	if here {
		late.Reset(most)
	}
	ask = func(q submitReq) (string, bool) {
		req := submitReq{Model: model, Target: target, Private: l.req.Private, Think: "off", NoShift: true, NeedCtx: max(need, q.NeedCtx),
			Messages: q.Messages, Options: q.Options, Purpose: "Hydra: how to do it"}
		if window > 0 && q.NeedCtx <= window {
			req.NeedCtx, req.Options = window, maps.Clone(q.Options)
			req.Options["num_ctx"] = window
		}
		var said strings.Builder
		ev := l.app.gens.promptOn(ctx, gen, req, here, func(ev genEvent) {
			switch ev.Type {
			case "assigned":
				late.Reset(most)
			case "queued", "requeued", "replay":
				said.Reset()
				said.WriteString(ev.Content)
			case "delta":
				said.WriteString(ev.Content)
				late.Reset(hydraWayTime) // it's at work on it, and what's said of a pile takes longer than a word or two
			}
		})
		return said.String(), ev.Type == "done"
	}
	return ask, func() { late.Stop(); stop() }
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
			if said, ok := ask(truncate(l.goal, 4000)+"\n\n---\n"+w.sure, 20); !ok || !beginsWith(said, w.saysSure) {
				return nil, unsure
			}
		}
		if w.byHeart && l.needsWeb(ctx, gen, one) {
			return nil, "it needs the web, and one computer looks that up for all of it"
		}
		return w, firstOf(why, "It's many separate things, so all your computers take part.")
	}
	return nil, firstOf(why, unsure)
}

// needsWeb is whether a message wants something from the web, as every message is looked at before its reply (web_chat.go).
// Whoever cuts it into pieces knows nothing of today, and the pages a piece was written from would stand under none of them.
// one asks whoever has just said which way is best: a small model of Ollama's here would be loaded beside a chat's engine.
func (l *hydraLead) needsWeb(ctx context.Context, gen *generation, one func(q submitReq) (string, bool)) bool {
	s, err := l.app.sessions.Get(l.run)
	if err != nil || l.req.NoWeb || s.NoWeb || !l.app.webOn() {
		return false
	}
	if webAskRe.MatchString(l.goal) {
		return true
	}
	gen.emit(genEvent{Type: "status", Reason: "Seeing whether this needs the web…"})
	earlier := s.Messages[:max(0, len(s.Messages)-2)]
	var searches []string
	if _, engine := engineID(l.req.Model); engine {
		said, _ := one(submitReq{Messages: webQuestion(earlier, l.goal), Options: map[string]any{"num_predict": 120, "temperature": 0}})
		searches, _ = readSearches(said)
	} else {
		searches, _ = l.app.webQueries(ctx, earlier, l.goal)
	}
	return len(searches) > 0
}

func beginsWith(answer, word string) bool {
	return strings.HasPrefix(strings.ToLower(strings.Trim(answer, " \n*\"'.")), word)
}

func (l *hydraLead) wayQuestion(ways []*hydraWay) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\"one\": %s.\n", hydraOneWhen)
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
