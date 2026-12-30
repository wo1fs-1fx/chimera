package main

// What one computer built is tried out. Most messages stay with one computer even with Hydra on (hydra_way.go), and it makes
// the better page. But it looks at its page and never presses a button: on the night to Dec 29 2026 one model alone built a
// better stock exchange than five computers in parts, and one couldn't buy in it.
//
// So when a reply has made a web page that runs code, a program goes through it the way somebody would who has just got it
// (hydra_tried_round.go), and what really breaks (hydra_tried_sure.go) goes back to the model that made it: what was done, what
// happened, and the line. It puts that right in a few edits, or, for a page in the chat's folder, with its tools. Then the
// whole page is held against how it was (hydra_tried_same.go). The change stays when something is mended, nothing new breaks
// and nothing that was there is gone; otherwise the page goes back to how it was. No model is asked what it thinks is wrong.
//
// It goes back once, or up to three times with "Keep improving" (chatReq.Better), and once more when the last change stayed
// and something still breaks: often that lay behind what's mended now, and nobody could have told of it before. All of it
// happens before the person gets the reply, and under it stands how it went (PageCheck.Tried). Stop ends it at any moment, and
// leaves a page that's whole.

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	triedGoesBetter = 3     // times it goes back with "Keep improving"
	triedFaultsMost = 6     // faults it's told of at a time
	triedRoomLeast  = 4_096 // tokens a reply with tools needs for a mend
)

// triesPage tries a page out (a variable, for tests).
var triesPage = tryPage

// PageTried is how a page was tried out, for the line under its reply.
type PageTried struct {
	Used   int      `json:"used"`             // buttons, fields and the like that were used
	File   string   `json:"file,omitempty"`   // the page, when it's in the chat's folder
	Mended []string `json:"mended,omitempty"` // what broke and is mended, in a few plain words each
	Broke  []string `json:"broke,omitempty"`  // and what still breaks
	Back   string   `json:"back,omitempty"`   // a change was taken back: what it had cost
	Not    string   `json:"not,omitempty"`    // or why there was none
	Secs   float64  `json:"secs"`
}

// ---------- a page and its mends ----------

// triedWork is a page on its way through this.
type triedWork struct {
	page   triedPage
	more   int  // times it may still go back,
	once   bool // and that it has gone once more after a change that stayed
	files  bool // it's in the chat's folder
	began  time.Time
	best   triedVersion  // what the page goes back to: the newest that's better than the one before in every way
	now    triedVersion  // what's worked on: best, or one that only got further
	passed []*triedRound // the rounds of all that best came from: what they found and it hasn't is mended,
	since  []*triedRound // and of those between best and now
	used   map[string]bool
	back   string      // what the last change had cost, in the person's words,
	lost   []triedLoss // and in full,
	came   []*triedFault
	not    string
	agains func(was, is *triedRound) func(bool, *triedWalk) *triedWalk
}

// triedVersion is a page as it was at one time, with its round.
type triedVersion struct {
	round *triedRound
	text  string       // the reply that holds it,
	files *triedFolder // or the folder's files
}

// begins tries the page out for the first time. ok is false when that couldn't be done: then nothing is said of it.
func (w *triedWork) begins(ctx context.Context, p triedPage, v triedVersion) (ok bool) {
	w.page, w.began, w.used = p, time.Now(), map[string]bool{}
	v.round = triesPage(ctx, p, nil)
	if v.round.Why != "" || ctx.Err() != nil {
		if v.round.Why != "" && ctx.Err() == nil {
			log.Printf("hydra: the page couldn't be tried out: %s", v.round.Why)
		}
		return false
	}
	w.best, w.now = v, v
	w.counts(v.round)
	return true
}

func (w *triedWork) counts(r *triedRound) {
	for sig := range r.Used {
		w.used[sig] = true
	}
}

// goesBack says whether there's something to be mended, and it may go back for that.
func (w *triedWork) goesBack() bool { return w.more > 0 && len(w.now.round.Faults) > 0 }

// changed tries the page out as it is after a change, holds it against how it was, and says whether the change stays.
func (w *triedWork) changed(ctx context.Context, p triedPage, v triedVersion) (stays bool) {
	w.back, w.lost, w.came, w.not = "", nil, nil, ""
	v.round = triesPage(ctx, p, w.now.round)
	if v.round.Why != "" || ctx.Err() != nil {
		if w.not = "it couldn't be tried out again"; ctx.Err() != nil {
			w.not = "it was stopped"
		}
		return false
	}
	var again func(bool, *triedWalk) *triedWalk
	if w.agains != nil {
		again = w.agains(w.now.round, v.round)
	}
	is := compareTried(w.now.round, v.round, again)
	if ctx.Err() != nil {
		w.not = "it was stopped"
		return false
	}
	w.counts(v.round)
	switch {
	case is.kept():
		w.passed, w.since = append(append(w.passed, w.since...), w.now.round), nil
		w.best, w.now = v, v
		w.onceMore()
		return true
	case is.further() && (w.more > 0 || !w.once): // the next thing lies behind what it got past
		w.since = append(w.since, w.now.round)
		w.now = v
		w.onceMore()
		return true
	case len(is.Lost) > 0:
		w.lost, w.back = is.Lost, is.Lost[0].short()
	case len(is.Came) > 0:
		w.came, w.back = is.Came, "something else broke: "+is.Came[0].Short
	default:
		w.not = triedNoMend
	}
	return false
}

// onceMore lets the page go back once more than it would, after a change that stays.
func (w *triedWork) onceMore() {
	if w.more == 0 && !w.once {
		w.more, w.once = 1, true
	}
}

// tried is how it went, all goes together, for the person, and the faults that are left, for whoever is to mend them later.
func (w *triedWork) tried() (t *PageTried, left []string) {
	n := 0
	for sig := range w.used {
		if !strings.HasPrefix(sig, triedDrawing) {
			n++
		}
	}
	t = &PageTried{Used: n, File: w.page.rel, Secs: time.Since(w.began).Seconds()}
	told := map[string]bool{}
	for _, r := range w.passed {
		for _, f := range r.Faults {
			if told[f.Key] || slices.ContainsFunc(w.best.round.Faults, func(o *triedFault) bool { return o.Key == f.Key || o.Kind == f.Kind && afterTheSame(o, f) }) {
				continue
			}
			told[f.Key] = true
			t.Mended = append(t.Mended, f.Short)
		}
	}
	for _, f := range w.best.round.Faults {
		t.Broke = append(t.Broke, f.Short)
		left = append(left, f.told(w.page))
	}
	if len(t.Broke) > 0 {
		t.Back, t.Not = w.back, w.not
	}
	return t, left
}

// ---------- what the model is told ----------

// told is a fault as the model hears of it: what was done, what happened, and the line.
func (f *triedFault) told(p triedPage) string {
	in := ""
	if f.Narrow && f.Kind != "wide" {
		in = fmt.Sprintf(" in a window %d pixels wide", triedNarrow)
	}
	if len(f.Steps) == 0 {
		if f.Kind == "wide" {
			return asSentence(f.What)
		}
		return "As the page opens" + in + ": " + f.What
	}
	var did []string
	for i, s := range f.Steps {
		if i == 0 || i >= len(f.Steps)-7 {
			did = append(did, s.said())
		} else if i == 1 {
			did = append(did, "…")
		}
	}
	return "The page was opened" + in + ", then " + strings.Join(did, ", then ") + ". What happened: " + f.What
}

// They go on from "your page was", and from "your change was".
const (
	triedLead = `tried out in a hidden browser, the way somebody would who has just got it: in a window %d pixels wide and in one of %d, its buttons and fields were used with the mouse and the keys. %s`
	triedRest = `tried out again the same way, with your change in it, which stays. %s`
	triedBack = `tried out as well, and it's taken back: %s as before it. It did this besides:`
	triedVain = `tried out as well. It didn't mend this, so it's taken back: %s as before it.`
)

const triedNoMend = "its change didn't mend it" // triedWork.not

const triedPutRight = `Find what causes %s and put that right, wherever else in the page it does the same too, with as few changes as that takes. Change nothing else. What's there now has to be there afterwards, and go on doing what it does: all of it is tried out again and held against how it was, and a change that takes something away is taken back.`

// message is what the model is told of what broke. again: it's about its last change, which is taken back.
func (w *triedWork) message() (words string, again bool) {
	faults := w.now.round.Faults[:min(len(w.now.round.Faults), triedFaultsMost)]
	var b strings.Builder
	are := map[bool]string{true: "the files are", false: "the page is"}[w.files]
	if again = w.lost != nil || w.came != nil; again {
		fmt.Fprintf(&b, triedBack, are)
		for _, l := range w.lost[:min(len(w.lost), 4)] {
			b.WriteString("\n- " + asSentence(l.said(w.now.round)))
		}
		for _, f := range w.came[:min(len(w.came), 3)] {
			b.WriteString("\n- " + sentence(f.told(w.page)))
		}
		b.WriteString("\n\nSo this is still to be put right, without that:")
	} else if again = w.files && w.not == triedNoMend; again { // it still knows what it did; a page in a reply is asked about anew
		fmt.Fprintf(&b, triedVain, are)
	} else if w.files && len(w.passed)+len(w.since) > 0 {
		fmt.Fprintf(&b, triedRest, map[bool]string{true: "This still breaks:", false: "These things still break:"}[len(faults) == 1])
	} else {
		fmt.Fprintf(&b, triedLead, triedWide, triedNarrow, map[bool]string{true: "This broke:", false: "These things broke:"}[len(faults) == 1])
	}
	for i, f := range faults {
		fmt.Fprintf(&b, "\n\n%d. %s", i+1, sentence(f.told(w.page)))
	}
	b.WriteString("\n\n" + fmt.Sprintf(triedPutRight, map[bool]string{true: "this", false: "each of these"}[len(faults) == 1]))
	return b.String(), again
}

// said is a loss with what was done just before it was seen.
func (l triedLoss) said(was *triedRound) string {
	if l.Step == 0 || l.Walk >= len(was.Walks) || l.Kind == "dead" {
		return l.Said
	}
	if steps := was.Walks[l.Walk].Steps; l.Step <= len(steps) {
		return "once " + steps[l.Step-1].said() + ", " + l.Said
	}
	return l.Said
}

// ---------- a page in a reply ----------

// triedMender has the model that wrote a reply put right what it's told of. It gives the reply with its changes in it, or why
// there are none.
type triedMender func(ctx context.Context, content, told, again string) (next, why string)

// tryReply tries out the page that a finished reply holds. Until a change is known to be better the reply stays as it is.
func (g *GenManager) tryReply(ctx context.Context, gen *generation, better bool, mend triedMender) {
	content, thinking, _ := gen.Snapshot()
	page, ok := pageInReply(content)
	if !ok || !runsCode(page) || fenceInPage(content, page) || chromePath() == "" || gen.tried != nil && gen.tried.work != nil { // (the one in its folder was)
		return
	}
	gen.mu.Lock()
	played := gen.pageCheck
	gen.mu.Unlock()
	if played != nil && played.Why != "" { // it couldn't be opened just now
		return
	}
	say := func(s string) { gen.emit(genEvent{Type: "status", Reason: s}) }
	folder, held := g.triedGround(gen)
	at := func(html string) triedPage { return triedPage{html: html, folder: folder, held: held} }
	w := &triedWork{more: triedGoes(better), agains: func(was, is *triedRound) func(bool, *triedWalk) *triedWalk { return lookAgain(ctx, was, is, nil) }}
	say("Trying out its buttons and fields…")
	if !w.begins(ctx, at(page), triedVersion{text: content}) {
		return
	}
	first := content
	for w.goesBack() && ctx.Err() == nil {
		w.more--
		say(map[bool]string{true: "Having it mended: ", false: "Having the rest mended: "}[w.now.round == w.best.round && len(w.passed) == 0] + w.now.round.Faults[0].Short + "…")
		words, again := w.message()
		told := map[bool]string{true: "Your change was ", false: "Your page was "}[again] + words + "\n\n"
		next, why := mend(ctx, w.now.text, told, "")
		if next == "" && ctx.Err() == nil && (why == twinNoFit || why == twinNoRoom) { // nothing has changed: once more
			next, why = mend(ctx, w.now.text, told, twinUnfitAgain)
		}
		html, there := pageInReply(next)
		if next == "" || !there {
			if w.not = triedWhy(why); ctx.Err() != nil {
				w.not = "it was stopped"
			}
			break
		}
		say("Trying it out again, and holding it against how it was…")
		if w.changed(ctx, at(html), triedVersion{text: next}) && w.best.text != content {
			content = w.best.text
			gen.emit(genEvent{Type: "replay", Content: content, Thinking: thinking})
		}
	}
	if content != first {
		gen.mu.Lock()
		if gen.edit != nil { // what later turns send of it is the page as it is now (page_edit.go)
			gen.edit.edits = ""
		}
		gen.mu.Unlock()
		if played != nil && ctx.Err() == nil && (!played.OK || len(played.Hints) > 0) { // that was about the page before
			played = g.playReply(ctx, gen)
		}
	}
	g.saysTried(gen, w, played)
}

func triedGoes(better bool) int { return map[bool]int{true: triedGoesBetter, false: 1}[better] }

// triedWhy is why nothing was changed, in the person's words.
func triedWhy(why string) string {
	switch why {
	case twinNoFit:
		return "its changes didn't fit the page"
	case twinNoRoom:
		return "it ran out of room"
	case twinLeftIt, "":
		return "it changed nothing"
	}
	return "it couldn't: " + strings.TrimSuffix(strings.TrimPrefix(why, "Romulus couldn't: "), ".")
}

// triedGround is what a reply's page stands on: the chat's folder, and whether it's kept off the internet (web_guard.go).
func (g *GenManager) triedGround(gen *generation) (folder string, held bool) {
	gen.mu.Lock()
	pieces := gen.orchestra
	gen.mu.Unlock()
	read := []SessionMessage{{Rounds: gen.Rounds(), Orchestra: pieces}}
	if s, err := g.app.sessions.Get(gen.sessionID); err == nil {
		folder, read = s.Folder, append(read, s.Messages...)
	}
	return folder, readTheWeb(read) || readPast(read)
}

// saysTried puts how it went under the reply. played is how the play of its page went, if it was played.
func (g *GenManager) saysTried(gen *generation, w *triedWork, played *PageCheck) {
	pc := PageCheck{OK: true, Chars: len(w.page.html), Skills: gen.skillNames}
	if played != nil {
		pc = *played
	}
	t, left := w.tried()
	pc.Tried, pc.Secs = t, pc.Secs+t.Secs
	if len(left) > 0 {
		pc.OK = false
		pc.Problems = append(slices.DeleteFunc(slices.Clone(pc.Problems), func(p string) bool { // the play had met it too
			e, _, _ := strings.Cut(p, " (the page, line ")
			return strings.HasPrefix(e, "script error: ") && slices.ContainsFunc(left, func(l string) bool { return strings.Contains(l, e) })
		}), left...)
	}
	gen.emit(genEvent{Type: "page_check", PageCheck: &pc})
	log.Printf("chat %s: its page was tried out in %.0f s: %d used, %d mended, %d still broken%s", gen.sessionID, t.Secs, t.Used, len(t.Mended), len(t.Broke),
		map[bool]string{true: " (" + firstOf(t.Back, t.Not) + ")"}[t.Back+t.Not != ""])
}

// mendsReply is a triedMender for a reply from a model in Ollama, here or on another computer: it answers with edits, as it
// does when it's asked to change a page (page_edit.go). It thinks first, whatever the chat has it do: of six mends of a stock
// exchange in which one couldn't buy five were right that way, and one of six at once, half a minute sooner (Dec 29 2026).
func (g *GenManager) mendsReply(gen *generation, req chatReq, sreq submitReq) triedMender {
	return func(ctx context.Context, content, told, again string) (next, why string) {
		_, _, wrote := gen.Snapshot()
		sess, err := g.app.sessions.Get(gen.sessionID)
		if err != nil || wrote.Model == "" {
			return "", "the chat is gone"
		}
		whose := chatReq{Model: wrote.Model, Here: wrote.Local || wrote.Device == g.app.config().DeviceID, Thinking: "on"}
		if !whose.Here {
			whose.Target = wrote.Device
		}
		asked, _ := twinAsked(sess, gen.id, false)
		none, sreq := "", sreq
		sreq.Think = g.app.chatThink(whose)
		he := g.romulusMends(ctx, gen, whose, sreq, asked, content, told, twinPieceOf(content), again, &none, nil)
		return he.next, he.why
	}
}

// mendsBeside is one for a reply written with tools, by one of this computer's engines or in its Ollama ("ollama:…"): it's
// asked beside the reply, without them, in the window it has.
func (g *GenManager) mendsBeside(engine, thinking string, history []ChatMessage) triedMender {
	return func(ctx context.Context, content, told, again string) (next, why string) {
		if again != "" {
			told = again + "\n\n" + told
		}
		talk := append(slices.Clone(history), ChatMessage{Role: "assistant", Content: content}, ChatMessage{Role: "user", Content: told + pageEditAsk})
		said, err := g.app.orchMindOf(engine, thinking, historyTokens(history), nil)(ctx, talk, twinRoom)
		if err != nil {
			return "", err.Error()
		}
		if said.Cut {
			return "", twinNoRoom
		}
		next, _, ok := twinMended(content, said.Text, false)
		if !ok {
			return "", map[bool]string{true: twinNoFit, false: twinLeftIt}[pageMarkAnyRe.MatchString(said.Text)]
		}
		return next, ""
	}
}

// ---------- a page in the chat's folder ----------

// triedLineMark begins what a reply with tools goes on from when its page broke, and triedBackMark what it's told when its
// change is taken back. (The page tells them by these: roundHTML.)
const (
	triedLineMark = twinLineMark + "your page was "
	triedBackMark = twinLineMark + "your change was "
)

const triedSays = "Putting right what broke…" // engineRun.TwinSays

const triedFilesEnd = `

Do it with your tools: read the lines first, then change them. It takes no command and no script. When it's done, say in one short line what you changed: the person gets your answer from before, so don't write that again.]`

// triedFiles is a reply whose page is in the chat's folder, while it's tried out (generation.tried).
type triedFiles struct {
	g      *GenManager
	gen    *generation
	better bool
	began  time.Time // of the reply: what it left in the folder is newer
	begun  bool
	over   bool

	work    *triedWork
	folder  string
	answer  string   // what the person gets, whatever comes after it
	from    int      // the rounds there were when it was told of what broke
	mending bool     // it's at it: the folder's files may be half changed
	nobody  bool     // generation.nobody, as it was before
	copies  []string // folders with the files as they were, for a second look
	taken   string   // the line on a change that was taken back, for the chat's later turns
}

// triesFiles is engineRun.Twin with Hydra on: once the reply has given its answer, the page it left in the chat's folder is
// tried out, and what breaks is one more round for it to go on from. before is what goes over the reply first, if anything
// does (twins_tools.go).
func (g *GenManager) triesFiles(gen *generation, better bool, before func(context.Context, string, []ToolRound, string, int, twinOnce) string) func(context.Context, string, []ToolRound, string, int, twinOnce) string {
	t := &triedFiles{g: g, gen: gen, better: better, began: time.Now()}
	gen.tried = t
	return func(ctx context.Context, folder string, rounds []ToolRound, answer string, room int, self twinOnce) string {
		if before != nil && !t.begun {
			if line := before(ctx, folder, rounds, answer, room, self); line != "" || ctx.Err() != nil {
				return line
			}
		}
		if t.over || ctx.Err() != nil {
			return ""
		}
		if !t.begun {
			t.begun = true
			return t.first(ctx, folder, rounds, answer, room)
		}
		return t.next(ctx, rounds, answer, room)
	}
}

func (t *triedFiles) say(s string) { t.gen.emit(genEvent{Type: "status", Reason: s}) }

// first tries out what the reply left in the folder.
func (t *triedFiles) first(ctx context.Context, folder string, rounds []ToolRound, answer string, room int) string {
	t.over = true
	rel := triedPageIn(folder, rounds, t.began)
	if rel == "" || chromePath() == "" {
		return ""
	}
	page, err := triedPageAt(folder, rel, t.held())
	if err != nil {
		return ""
	}
	w := &triedWork{more: triedGoes(t.better), files: true}
	w.agains = func(was, is *triedRound) func(bool, *triedWalk) *triedWalk {
		dir := ""
		var once sync.Once
		return lookAgain(ctx, was, is, func() triedPage {
			once.Do(func() { dir = w.now.files.copied(folder); t.copies = append(t.copies, dir) })
			p := was.page
			p.folder = dir
			return p
		})
	}
	t.work, t.folder, t.answer = w, folder, answer
	t.say("Trying out the buttons and fields of " + rel + "…")
	files := folderNow(folder)
	if !t.work.begins(ctx, page, triedVersion{files: files}) {
		t.work = nil
		return ""
	}
	if t.over = false; files.big {
		t.work.more, t.work.not = 0, "its folder holds too much to be put back, should a change go wrong"
	}
	return t.goesOn(rounds, room)
}

func (t *triedFiles) held() bool { _, held := t.g.triedGround(t.gen); return held }

// goesOn is what the reply goes on from next, "" when it's done.
func (t *triedFiles) goesOn(rounds []ToolRound, room int) string {
	w := t.work
	if !w.goesBack() || room < triedRoomLeast {
		if len(w.now.round.Faults) > 0 && w.more > 0 {
			w.not = "there was no room left for it"
		}
		t.ends()
		return ""
	}
	line, again := w.message()
	w.more--
	t.from, t.mending = len(rounds)+1, true
	t.alone(true)
	return map[bool]string{true: triedBackMark, false: triedLineMark}[again] + line + triedFilesEnd
}

// alone keeps its questions from the person while it mends (permit.go): they'd be asked about a command that has nothing to do
// with what they wanted, and the page would wait for them half changed. It goes on without.
func (t *triedFiles) alone(on bool) {
	t.gen.mu.Lock()
	defer t.gen.mu.Unlock()
	if on {
		t.nobody = t.gen.nobody
	}
	t.gen.nobody = on || t.nobody
}

// next looks at what the model has changed.
func (t *triedFiles) next(ctx context.Context, rounds []ToolRound, answer string, room int) string {
	t.alone(false)
	t.looks(ctx, rounds[min(t.from, len(rounds)):])
	if ctx.Err() != nil {
		return "" // triedOver ends it
	}
	return t.goesOn(rounds, room)
}

// looks tries out the page as the model has left it, and puts the files back when it's no better.
func (t *triedFiles) looks(ctx context.Context, did []ToolRound) {
	w := t.work
	now := folderNow(t.folder)
	if now.same(w.now.files) {
		t.mending, w.not, w.more = false, "it changed nothing", 0
		return
	}
	t.say("Trying it out again, and holding it against how it was…")
	page, err := triedPageAt(t.folder, w.page.rel, w.page.held)
	defer func() {
		for _, dir := range t.copies {
			_ = os.RemoveAll(dir)
		}
		t.copies = nil
	}()
	if err == nil && w.changed(ctx, page, triedVersion{files: now}) {
		t.mending = false
		return
	}
	if err != nil {
		w.not = "its page was gone"
	}
	if ctx.Err() != nil {
		return // triedOver puts them back
	}
	t.putBack(did)
	t.mending = false
}

// putBack puts the files back to how they were before the model went at them.
func (t *triedFiles) putBack(did []ToolRound) {
	left := map[string]string{} // what its calls left in each file
	for _, r := range did {
		for _, c := range r.Calls {
			if c.File != "" && c.Sum != "" && !c.Error {
				left[strings.ToLower(c.File)] = c.Sum
			}
		}
	}
	some := ranSomething(did)
	not := t.work.now.files.putBack(t.g.app, t.folder, func(rel string, data []byte, had bool) bool {
		return left[strings.ToLower(rel)] == bytesSum(data) || some && had
	})
	if len(not) > 0 {
		t.work.not, t.work.more = andList(not)+" had been changed by somebody else meanwhile, so it was left as it is", 0
	}
}

// ends says how it went. What only got further goes back to what's better in every way.
func (t *triedFiles) ends() {
	if t.over {
		return
	}
	t.over = true
	w := t.work
	if was := w.now.files; was != w.best.files {
		w.best.files.putBack(t.g.app, t.folder, func(rel string, data []byte, _ bool) bool { return string(was.files[rel].data) == string(data) })
		w.not = firstOf(w.not, triedNoMend)
	}
	if w.back != "" || w.not == triedNoMend {
		t.taken = triedBackMark + "tried out as well, and it's taken back: the files are as they were before it."
		if w.back != "" {
			t.taken = triedBackMark + "tried out as well, and it's taken back, since " + strings.TrimSuffix(w.back, ".") + ". The files are as they were before it."
		}
		t.taken += " Read them again before you change them.]"
	}
	if html, err := readInside(t.folder, w.page.rel); err == nil {
		w.page.html = string(html)
	}
	t.g.saysTried(t.gen, w, nil)
}

// triedOver ends it with the reply, however that ended. The person gets the answer the model had given before, and files
// that are whole.
func (g *GenManager) triedOver(ctx context.Context, gen *generation, final genEvent) genEvent {
	t := gen.tried
	if t == nil || t.work == nil {
		return final
	}
	rounds := gen.Rounds()
	if t.mending {
		t.alone(false)
	}
	if t.mending && final.Type == "done" && ctx.Err() == nil { // it stopped without a word, once it had changed them
		t.looks(ctx, rounds[min(t.from, len(rounds)):])
	}
	if t.mending {
		t.work.back, t.work.not = "", map[bool]string{true: "it was stopped", false: "it didn't get to the end of it"}[ctx.Err() != nil || final.Type == "cancelled"]
		t.putBack(rounds[min(t.from, len(rounds)):])
		t.mending = false
	}
	t.ends()
	content, thinking, _ := gen.Snapshot()
	if t.from == 0 {
		return final
	}
	if t.taken != "" {
		gen.emit(genEvent{Type: "round", Round: &ToolRound{Text: firstOf(strings.TrimSpace(content), "Done."), PickUp: t.taken}})
	} else if s := strings.TrimSpace(content); s != "" {
		log.Printf("chat %s: of its change it said: %s", gen.sessionID, shortLine(s, 200))
	}
	gen.emit(genEvent{Type: "replay", Content: t.answer, Thinking: thinking})
	final.Type, final.Error, final.DoneReason, final.Circles = "done", "", "", false // that answer was all there
	return final
}

// triedPageIn is the page a reply made or changed in the chat's folder: index.html, when it's about that one or something
// it's made of, else another. "" when there's none that runs code.
func triedPageIn(folder string, rounds []ToolRound, since time.Time) string {
	if folder == "" {
		return ""
	}
	wrote := map[string]bool{}
	for _, rel := range twinWrote(rounds) {
		wrote[strings.ToLower(rel)] = true
	}
	for _, r := range rounds {
		for _, c := range r.Calls {
			for rel := range c.Saved { // by its jobs on other computers
				wrote[strings.ToLower(rel)] = true
			}
		}
	}
	if ranSomething(rounds) { // a script may have made it
		for rel, f := range folderNow(folder).files {
			if f.at.After(since) {
				wrote[strings.ToLower(rel)] = true
			}
		}
	}
	if len(wrote) == 0 {
		return ""
	}
	pages := sitePages(folder)
	slices.SortStableFunc(pages, func(a, b string) int { // the ones it wrote first, but index.html before all others beside it
		rank := func(p string) int {
			return map[bool]int{false: 4}[path.Base(p) == "index.html"] + map[bool]int{false: 2}[wrote[strings.ToLower(p)]] + strings.Count(p, "/")
		}
		return rank(a) - rank(b)
	})
	for _, rel := range pages[:min(len(pages), 12)] {
		files, _, _ := pageCode(folder, rel)
		if !wrote[strings.ToLower(rel)] && !slices.ContainsFunc(files, func(f codeFile) bool { return wrote[strings.ToLower(f.Name)] }) {
			continue
		}
		if b, err := readInside(folder, rel); err == nil && len(b) <= previewMax && runsCode(string(b)) {
			return rel
		}
	}
	return ""
}

// ranSomething says whether calls may have changed files that they don't name.
func ranSomething(rounds []ToolRound) bool {
	return slices.ContainsFunc(rounds, func(r ToolRound) bool {
		return slices.ContainsFunc(r.Calls, func(c ToolCall) bool {
			return strings.HasPrefix(c.Name, "run_") || c.Name == "organize_files" || strings.HasPrefix(c.Name, "start_") || strings.HasPrefix(c.Name, "collect_")
		})
	})
}

// ---------- the folder's files, to put back ----------

type triedFile struct {
	data []byte // nil: too big to keep, or nothing a page is made of
	mode os.FileMode
	at   time.Time
	size int64
}

// triedFolder is a folder as it was at one time.
type triedFolder struct {
	files map[string]triedFile
	big   bool // there's more in it than that, so it couldn't be put back whole
}

const triedKeepMost = 64 << 20 // bytes of a folder that are kept

// folderNow is the folder as it is: the words of what a page is made of, and what else there is by name.
func folderNow(folder string) *triedFolder {
	f, kept := &triedFolder{files: map[string]triedFile{}}, int64(0)
	_ = walkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(folder, p)
		if rerr != nil || rel == "." {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || rel == "runs" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		st, err := d.Info()
		if err != nil || !st.Mode().IsRegular() || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		if len(f.files) >= 4000 {
			f.big = true
			return filepath.SkipAll
		}
		rel = filepath.ToSlash(rel)
		is := triedFile{mode: st.Mode().Perm(), at: st.ModTime(), size: st.Size()}
		switch strings.ToLower(path.Ext(rel)) {
		case ".html", ".htm", ".js", ".mjs", ".css", ".json", ".svg", ".txt", ".md", ".csv", ".py", ".ts", ".xml", ".webmanifest":
			if kept+st.Size() > triedKeepMost {
				f.big = true
			} else if st.Size() <= writeMax*4 {
				if b, err := readInside(folder, rel); err == nil {
					is.data, kept = append([]byte{}, b...), kept+int64(len(b))
				}
			}
		}
		f.files[rel] = is
		return nil
	})
	return f
}

// copied is a folder of its own with the files as they were: what has been kept of them, and links to the rest.
func (f *triedFolder) copied(folder string) string {
	dir, err := os.MkdirTemp("", "chimera-tried-*")
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	room := int64(triedKeepMost)
	for rel, is := range f.files {
		to := filepath.Join(dir, filepath.FromSlash(rel))
		if os.MkdirAll(filepath.Dir(to), 0o700) != nil {
			continue
		}
		if is.data != nil {
			_ = os.WriteFile(to, is.data, 0o600)
			continue
		}
		from, err := insideFolder(folder, rel)
		if err != nil || os.Link(from, to) == nil || is.size > room { // (another disk has no links to this one)
			continue
		}
		if b, err := readReal(from); err == nil {
			room -= is.size
			_ = os.WriteFile(to, b, 0o600)
		}
	}
	return dir
}

// same says whether nothing a page is made of has changed.
func (f *triedFolder) same(o *triedFolder) bool {
	if len(f.files) != len(o.files) {
		return false
	}
	for rel, a := range f.files {
		b, there := o.files[rel]
		if !there || a.size != b.size || string(a.data) != string(b.data) {
			return false
		}
	}
	return true
}

// putBack puts back what was changed since, and takes away what was added. Only what's its own, by what it holds now (mine):
// a file somebody else has changed meanwhile stays as it is, and is named. What the others held is kept first, with the old
// versions of files (write-history).
func (f *triedFolder) putBack(a *App, folder string, mine func(rel string, data []byte, had bool) bool) (not []string) {
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil
	}
	ts, now := &toolSet{app: a, folder: folder}, folderNow(folder)
	for _, rel := range slices.Sorted(maps.Keys(f.files)) {
		was := f.files[rel]
		is, there := now.files[rel]
		if was.data == nil || there && string(is.data) == string(was.data) {
			continue
		}
		if there {
			if !mine(rel, is.data, true) {
				not = append(not, "`"+rel+"`")
				continue
			}
			_, _ = ts.keepVersion(root, rel, is.data)
		}
		dst, err := saveTarget(root, rel, true)
		if err == nil {
			err = writeReal(dst, was.data, was.mode)
		}
		if err != nil {
			log.Printf("hydra: %s couldn't be put back: %v", rel, err)
			not = append(not, "`"+rel+"`")
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(now.files)) {
		is := now.files[rel]
		if _, had := f.files[rel]; had || is.data == nil || !mine(rel, is.data, false) {
			continue
		}
		if _, err := ts.keepVersion(root, rel, is.data); err != nil {
			continue
		}
		if dst, err := saveTarget(root, rel, false); err == nil {
			_ = os.Remove(dst)
		}
	}
	return not
}
