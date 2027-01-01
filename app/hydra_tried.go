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
	"regexp"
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
	Bare   bool     `json:"bare,omitempty"`   // there was nothing on it to use, no drawing and no keys either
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
		} else {
			log.Printf("hydra: the page couldn't be tried out again: %s", v.round.Why)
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
	t = &PageTried{Used: n, Bare: len(w.used) == 0, File: w.page.rel, Secs: time.Since(w.began).Seconds()}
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

// told is a fault as the model hears of it: what was done, what happened, and the line. What stands on a page may come from
// the web, so it's read like that (web_guard.go).
func (f *triedFault) told(p triedPage) string {
	s, _ := guardWebText(f.tells(p))
	return s
}

func (f *triedFault) tells(p triedPage) string {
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
			said, _ := guardWebText(asSentence(l.said(w.now.round)))
			b.WriteString("\n- " + said)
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
	if !ok || !runsCode(page) || fenceInPage(content, page) || inOtherBlocks(content, page) || chromePath() == "" || gen.tried != nil && gen.tried.work != nil { // (the one in its folder was)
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

// inOtherBlocks says whether a page's own script or style stands in another block of its reply, by its name there: a small site
// of three files, to be saved. The page alone does nothing here, and there's nothing wrong with it.
func inOtherBlocks(content, page string) bool {
	rest := strings.Replace(strings.ReplaceAll(content, "\r\n", "\n"), page, "", 1)
	var asks []string
	for _, m := range scriptTagRe.FindAllStringSubmatch(page, -1) {
		if s := srcAttrRe.FindStringSubmatch(m[1]); s != nil {
			asks = append(asks, s[1])
		}
	}
	for _, l := range linkTagRe.FindAllString(page, -1) {
		if h := hrefAttrRe.FindStringSubmatch(l); h != nil && strings.Contains(strings.ToLower(l), "stylesheet") {
			asks = append(asks, h[1])
		}
	}
	return slices.ContainsFunc(asks, func(u string) bool {
		u, _, _ = strings.Cut(u, "?")
		return !strings.Contains(u, "//") && strings.Contains(rest, path.Base(u))
	}) && slices.ContainsFunc(codeBlocks(rest), func(b codeBlock) bool {
		return b.Closed && slices.Contains([]string{"js", "javascript", "css", "jsx", "ts", "typescript"}, b.Lang)
	})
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
	answer  string          // what the person gets, whatever comes after it
	from    int             // the rounds there were when it was told of what broke
	mending bool            // it's at it: the folder's files may be half changed
	nobody  bool            // generation.nobody, as it was before
	copies  []string        // folders with the files as they were, for a second look
	theirs  map[string]bool // files that somebody else has changed meanwhile, by their paths in small letters
	taken   string          // the line on a change that was taken back, for the chat's later turns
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
	page, err := triedPageAt(t.folder, w.page.rel, w.page.held || t.held()) // it may have read the web by now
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

// putBack puts the files back to how they were before the model went at them. What somebody else has written meanwhile, in the
// same file too, isn't its own: a file it had changed goes back to that.
func (t *triedFiles) putBack(did []ToolRound) {
	was, left, moved := t.work.now.files, map[string]string{}, false // what its calls left in each file, by its sum
	for _, r := range did {
		for _, c := range r.Calls {
			if c.Error {
				continue
			}
			moved = moved || c.Name == "organize_files"
			for rel, sum := range c.Saved { // by its jobs on other computers
				left[strings.ToLower(rel)] = sum
			}
			if c.File == "" || c.Sum == "" {
				continue
			}
			k := strings.ToLower(c.File)
			f, had := was.files[c.File]
			if had && f.data != nil && c.from != "" && c.from != firstOf(left[k], bytesSum(f.data)) && !commandDid(did, c.File) {
				if b, err := readFile(c.kept); err == nil && bytesSum(b) == c.from {
					f.data, f.size = b, int64(len(b))
					was.files[c.File] = f
					if t.theirs == nil {
						t.theirs = map[string]bool{}
					}
					t.theirs[k] = true
				}
			}
			left[k] = c.Sum
		}
	}
	not := was.putBack(t.g.app, t.folder, func(rel string, data []byte, had bool) bool {
		return left[strings.ToLower(rel)] == bytesSum(data) || had && (data == nil && moved || commandDid(did, rel))
	})
	not = slices.DeleteFunc(not, func(n string) bool { // their own notes, say
		rel := strings.Trim(n, "`")
		return left[strings.ToLower(rel)] == "" && !commandDid(did, rel)
	})
	if len(not) > 0 {
		t.work.not, t.work.more = andList(not)+" had been changed by somebody else meanwhile, so it was left as it is", 0
	}
}

// commandDid says whether a command among those calls, run in the chat's folder itself, says that it changed a file.
func commandDid(did []ToolRound, rel string) bool {
	return slices.ContainsFunc(did, func(r ToolRound) bool {
		return slices.ContainsFunc(r.Calls, func(c ToolCall) bool {
			if a, _ := readArgs(c.Name, c.Args); c.Name != "run_command" || strings.Trim(a.Folder, "./ ") != "" {
				return false
			}
			_, files, _ := strings.Cut(c.Result, "\nFiles: ")
			files, _, _ = strings.Cut(files, "\n")
			return strings.Contains(files, "`"+rel+"`")
		})
	})
}

// ends says how it went. What only got further goes back to what's better in every way.
func (t *triedFiles) ends() {
	if t.over {
		return
	}
	t.over = true
	w := t.work
	if was := w.now.files; was != w.best.files {
		w.best.files.putBack(t.g.app, t.folder, func(rel string, data []byte, _ bool) bool {
			return !t.theirs[strings.ToLower(rel)] && string(was.files[rel].data) == string(data)
		})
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

// triedPageIn is the page a reply made or changed in the chat's folder: index.html, when it's about that one or something it's
// made of, else another. "" when there's none that runs code. What it wrote comes before what it only changed something in, and
// a style sheet last: a page more for somebody's site is that page, and not their index.html, which has a link to it now, or
// the same style sheet.
func triedPageIn(folder string, rounds []ToolRound, since time.Time) string {
	if folder == "" {
		return ""
	}
	wrote, only := map[string]bool{}, map[string]bool{} // only: something in it was changed
	for _, rel := range twinWrote(rounds) {
		wrote[strings.ToLower(rel)], only[strings.ToLower(rel)] = true, true
	}
	for _, r := range rounds {
		for _, c := range r.Calls {
			if c.Name != "edit_file" && !c.Error {
				delete(only, strings.ToLower(c.File))
			}
			for rel := range c.Saved { // by its jobs on other computers
				wrote[strings.ToLower(rel)] = true
				delete(only, strings.ToLower(rel))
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
	pages = pages[:min(len(pages), 12)]
	made, its := map[string][]codeFile{}, map[string]bool{} // the scripts and styles of each, and of those it wrote
	for _, rel := range pages {
		if files, _, _ := pageCode(folder, rel); len(files) > 0 {
			made[rel] = files[1:]
		}
		if low := strings.ToLower(rel); wrote[low] && !only[low] {
			for _, f := range made[rel] {
				its[strings.ToLower(f.Name)] = true
			}
		}
	}
	best, at := "", 9
	for _, rel := range pages {
		rank := 9
		by := func(name string) {
			if low := strings.ToLower(name); wrote[low] && (name == rel || !its[low]) {
				rank = min(rank, map[bool]int{true: 4, false: map[bool]int{true: 2}[only[low]]}[path.Ext(low) == ".css"]+map[bool]int{false: 1}[path.Base(rel) == "index.html"])
			}
		}
		by(rel)
		for _, f := range made[rel] {
			by(f.Name)
		}
		if rank >= at {
			continue
		}
		if b, err := readInside(folder, rel); err == nil && len(b) <= previewMax && runsCode(string(b)) && !ofAProgram(folder, rel, string(b), made[rel]) {
			best, at = rel, rank
		}
	}
	return best
}

var (
	// (At its end: the places a script of the model's own puts a page together in, <script src="__THREE__"> and a line /*__APP__*/.)
	filledInRe  = regexp.MustCompile(`\{%-?\s*\w|<%[=\-\s]|<\?(?:php|=|!=)|\{\{[^{}|]*\|\s*[a-z]\w*[^{}|]*\}\}|\b(?:src|href)\s*=\s*["']__[A-Z][A-Z0-9_]*__["']|(?m:^\s*/\*\s*__[A-Z][A-Z0-9_]*__\s*\*/\s*$)`)
	filledTooRe = regexp.MustCompile(`\{\{-?\s*(?:[#>/]|(?:range|if|end|template|define|block|with|url_for)\b)`)
	templatesRe = regexp.MustCompile(`(?i)(?:^|/)(?:templates|views)/`)
	extensionRe = regexp.MustCompile(`"manifest_version"`)
	builtRe     = regexp.MustCompile(`"(?:electron|vite|webpack|parcel|rollup|esbuild|react-scripts|next|nuxt|astro|gatsby|@angular/core|@sveltejs/kit)"\s*:`)
	itsHostRe   = regexp.MustCompile(`\bgoogle\.script\b|\bacquireVsCodeApi\b|\bpywebview\.|\b__TAURI(?:_\w+)?__|\bipcRenderer\b|\brequire\(["']electron["']\)`)
)

// ofAProgram says whether a page only runs where it belongs: in a browser's extension, in the window of a program, or built, or
// filled in by a server, first. Here all of that is missing, and to put that "right" would take it out of the page.
func ofAProgram(folder, rel, page string, files []codeFile) bool {
	if marks := notWordsRe.ReplaceAllString(page, ""); filledInRe.MatchString(page) || filledTooRe.MatchString(marks) || templatesRe.MatchString(rel) && strings.Contains(marks, "{{") {
		return true
	}
	if itsHostRe.MatchString(page) || slices.ContainsFunc(files, func(f codeFile) bool { return itsHostRe.MatchString(f.Text) }) {
		return true
	}
	for dir := path.Dir(rel); ; dir = path.Dir(dir) {
		for name, sign := range map[string]*regexp.Regexp{"manifest.json": extensionRe, "package.json": builtRe} {
			if b, err := readInside(folder, path.Join(dir, name)); err == nil && sign.MatchString(string(b)) {
				return true
			}
		}
		if dir == "." || dir == "/" {
			return false
		}
	}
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

var notTextRe = regexp.MustCompile(`(?i)\.(?:png|jpe?g|gif|webp|avif|heic|ico|bmp|tiff?|psd|mp3|wav|ogg|m4a|flac|aac|mp4|mov|webm|mkv|glb|bin|fbx|stl|ply|blend|ktx2|hdr|exr|zip|gz|tar|7z|dmg|pdf|docx|xlsx|pptx|woff2?|ttf|otf|wasm|sqlite|db)$`)

// folderNow is the folder as it is: the words of what a page is made of, and what else there is by name. Whatever a model may
// have changed is kept, by what it holds: a page's code is in app.jsx too, in a shader, in a list of its own.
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
		default:
			if st.Size() <= writeMax && kept+st.Size() <= triedKeepMost && !notTextRe.MatchString(rel) && looksText(readHead(p, 8<<10)) {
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

// putBack puts back what was changed since, and takes away what was added. Only what's its own, by what it holds now (mine;
// nil: it isn't there any more): a file somebody else has changed meanwhile stays as it is, and is named, and one they have put
// away stays away. What the others held is kept first, with the old versions of files (write-history).
func (f *triedFolder) putBack(a *App, folder string, mine func(rel string, data []byte, had bool) bool) (not []string) {
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil
	}
	ts, now := &toolSet{app: a, folder: folder}, folderNow(folder)
	for _, rel := range slices.Sorted(maps.Keys(f.files)) {
		was := f.files[rel]
		is, there := now.files[rel]
		if was.data == nil || there && string(is.data) == string(was.data) || !there && !mine(rel, nil, true) { // (gone, and not by it)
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
