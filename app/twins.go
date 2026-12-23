package main

// Romulus & Remus (Dec 23 2026, the user's ask, for people with one computer or two: "that somehow sort of
// takes steps and turns with agents but on a single device if theres a way to do it efficiently … then with 2
// connected devices u could offload"). Two agents work on a message in turns. Romulus writes the reply, as the
// chat's model always does, and Chimera runs what he made: it plays a page, and runs a script in its sandbox.
// What breaks goes back to him. Once it runs, Remus reads it through with fresh eyes: he gets what the person
// asked for and the work, not how it came about, and says what's wrong with it, each time with the words or the
// line it's about (a find that quotes what isn't there is left out). Romulus puts right what he's right about, in
// a few edits, and it's run again. A change that breaks what worked is taken back.
//
// On one computer both are the model that's loaded, one after the other and in the window it has, so nothing is
// loaded or let go between turns. When another computer lends a model that's up to it, Remus is that one, and
// each computer holds one model.
//
// Remus only tests. In the overnight tests of Dec 21 and 22 a second model that judged the design made sites
// worse (4.5 against 7.5 from the same model alone), while one that read a finished game's code as its tester was
// right in 9 finds of 9, and one that read four sites' words in 16 of 16.
//
// A plain reply's turns are here (twinTurns). A model that works with tools has them before its reply ends, as
// one more round to go on from (twins_tools.go).

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	twinReads  = 2       // times Remus reads a reply's work
	twinMends  = 4       // times Romulus goes back to it, what Chimera's own run found included
	twinFinds  = 8       // finds he gets at a time
	twinWords  = 900     // characters: an answer in words alone that's shorter has nobody read it through
	twinCode   = 15      // lines: nor has less code than that
	twinScript = 1_000   // characters of script that make a page one to test, and not only to read
	twinMost   = 100_000 // characters of work that go to Remus
	twinWhole  = 4_000   // characters of words Romulus writes out again, rather than in edits
	twinThinks = 8_192   // tokens Remus may think,
	twinSays   = 2_048   // and what he found may take
	twinRoom   = 6_144   // tokens for one of Romulus's answers: a few edits
	twinShort  = 8_000   // tokens of chat that go with the work back to Romulus; of a longer one, only what was asked
)

// After twinTime no new turn begins; twinThinkTime is how long Remus may only think before he answers from
// that. Variables, for tests.
var (
	twinTime      = 15 * time.Minute
	twinThinkTime = 5 * time.Minute
)

// TwinWork is what the two did with a reply (SessionMessage.Twins).
type TwinWork struct {
	Romulus twinWho    `json:"romulus"`
	Remus   twinWho    `json:"remus"`
	Turns   []twinTurn `json:"turns,omitempty"`
	Doing   string     `json:"doing,omitempty"` // while they're at it: runs, reads or fixes
	Over    string     `json:"over,omitempty"`  // how it ended: clean, turns, kept, broken, stopped or unread
	Why     string     `json:"why,omitempty"`   // and why Remus couldn't read it
	Back    bool       `json:"back,omitempty"`  // the last change broke what worked, and was taken back
	Secs    float64    `json:"secs,omitempty"`
	Tokens  int        `json:"tokens,omitempty"`
	// First is the reply as Romulus wrote it first, when it has changed since, and Check how that one's page ran.
	// Old: the person went back to it, and First and Check are the changed one's (code_edit.go).
	First string     `json:"first,omitempty"`
	Check *PageCheck `json:"check,omitempty"`
	Old   bool       `json:"old,omitempty"`
}

// twinWho is one of the two: a model, and its computer's name ("": this one).
type twinWho struct {
	Model  string `json:"model,omitempty"`
	Device string `json:"device,omitempty"`
}

// twinTurn is one time the work was gone over, and what became of it.
type twinTurn struct {
	By    string     `json:"by"` // "run": Chimera ran it; "remus": he read it
	Finds []twinFind `json:"finds,omitempty"`
	Out   int        `json:"out,omitempty"`   // finds left out, since what they quote isn't there
	Fixed string     `json:"fixed,omitempty"` // what Romulus says he changed
	Not   string     `json:"not,omitempty"`   // or why he changed nothing
	Secs  float64    `json:"secs,omitempty"`
}

type twinFind struct {
	Quote string `json:"quote,omitempty"`
	Where string `json:"where,omitempty"` // "line 214"
	Wrong string `json:"wrong"`
	Fix   string `json:"fix,omitempty"`
}

// ---------- the work ----------

// twinPiece is a reply's work as Remus reads it: code to test, or words.
type twinPiece struct {
	files []codeFile
	page  bool   // the code is a web page's
	text  string // no code: the words, or a page that's hardly more than words
	site  bool   // the words are a page's, with its tags
}

func (p twinPiece) empty() bool { return len(p.files) == 0 && p.text == "" }

func (p twinPiece) size() (n int) {
	for _, f := range p.files {
		n += len(f.Text)
	}
	return n + len(p.text)
}

// inlineScript is how many characters of script a page holds itself.
func inlineScript(html string) (n int) {
	for _, m := range scriptTagRe.FindAllStringSubmatch(html, -1) {
		if t := scriptTypeRe.FindStringSubmatch(m[1]); t == nil || strings.Contains(strings.ToLower(t[1]), "javascript") || strings.EqualFold(t[1], "module") {
			n += len(m[2])
		}
	}
	return n
}

// pagePiece is a page's code, or, when hardly any of it is script, the page to read.
func pagePiece(files []codeFile, script int) twinPiece {
	if script >= twinScript {
		return twinPiece{files: files, page: true}
	}
	return twinPiece{text: files[0].Text, site: true}
}

// twinPieceOf is what a reply holds that's worth a second look (empty: nothing).
func twinPieceOf(content string) twinPiece {
	var p twinPiece
	if page, ok := pageInReply(content); ok {
		p = pagePiece([]codeFile{{"page.html", dataURIRe.ReplaceAllString(page, "data:…")}}, inlineScript(page))
	} else {
		lines := 0
		for _, b := range codeBlocks(content) {
			if n := codeLines(b.Body); b.Closed && n >= checkMinLines {
				lines += n
				p.files = append(p.files, codeFile{"code " + fmt.Sprint(len(p.files)+1), dedent(b.Body)})
			}
		}
		if lines < twinCode {
			p.files = nil
			// Without the names of the pictures Chimera shows there, which would read as something left out.
			if words := strings.TrimSpace(picAskRe.ReplaceAllString(content, "")); len(words) >= twinWords {
				p.text = words
			}
		}
		if len(p.files) == 1 {
			p.files[0].Name = "the code"
		}
	}
	if p.size() > twinMost {
		return twinPiece{}
	}
	return p
}

// ---------- Remus ----------

const twinCodeTask = `Someone asked for the code below in these words:

"""
%s
"""

You didn't write it, and you can't run it, so read it, every line, as its tester. Find what they would surely run into when they use it:

1. Something asked for that it doesn't do, or does otherwise.
2. A case it gets wrong: nothing, one or very many of something, the first and the last, odd or missing input, a second run.
3. Code that throws, never ends, gives a wrong result, or never does anything.

Only what the code itself shows; not taste, not style, and not what could be added. The surest and worst first, six at most, and leave out what you aren't sure of: code with nothing wrong is common, and then the list is empty. Give each as: the line of code that does it, copied word for word (up to 25 words), what happens, and the smallest change that puts it right. Answer with a JSON list and nothing else: [{"code": "", "happens": "", "fix": ""}]`

const twinWordsTask = `Someone asked for this:

"""
%s
"""

and got the answer below. You didn't write it. Go through it once, line by line, as a careful reader who has to rely on it would. Say only what is surely wrong:

1. Something asked for that isn't there, or isn't as asked: how many, how long, which language or form, a condition.
2. Something that can't be right: a sum or a count that doesn't come out (work it out yourself), numbers, dates or names that don't agree with each other or with what was given, a step that doesn't follow from the ones before.
3. A fact you know to be wrong.
4. Words that aren't meant for the reader: a placeholder, a note to the writer.

Not taste, not style, not what could be added, and nothing you aren't sure of: an answer with nothing wrong is common, and then the list is empty. The surest first, six at most. Give each as: the words it's about, copied word for word (up to 25 words; for something that's missing, the words that asked for it), what's wrong, and what it should be. Answer with a JSON list and nothing else: [{"quote": "", "wrong": "", "fix": ""}]`

// twinPrompt is what Remus is asked about a piece: what the person asked for (asked), what the answer was given
// to go by besides (near), and what he found before.
func twinPrompt(p twinPiece, asked, near string, before []twinFind) string {
	if len(asked) > codeAskedMost { // how it began says what it is, how it ends what's wanted now
		asked = strings.ToValidUTF8(asked[:codeAskedMost*3/4], "") + "\n…\n" + strings.ToValidUTF8(asked[len(asked)-codeAskedMost/4:], "")
	}
	var b strings.Builder
	switch {
	case p.page:
		fmt.Fprintf(&b, codeReadTask, asked)
	case len(p.files) > 0:
		fmt.Fprintf(&b, twinCodeTask, asked)
	default:
		fmt.Fprintf(&b, twinWordsTask, asked)
		if p.site {
			b.WriteString("\n\nIt's a web page, so what you read is its code: go by what a visitor would see, and by links that lead nowhere.")
		}
	}
	if near != "" {
		b.WriteString("\n\n" + near)
	}
	if len(before) > 0 {
		b.WriteString("\n\nThese were found before, and have been put right or left on purpose. Don't give them again:")
		for _, f := range before {
			b.WriteString("\n- " + clipped(firstOf(f.Quote, f.Wrong)) + ": " + shortLine(f.Wrong, 160))
		}
	}
	for _, f := range p.files {
		fence := tickFence(f.Text)
		fmt.Fprintf(&b, "\n\nThe file `%s`:\n%s\n%s\n%s", f.Name, fence, strings.TrimRight(f.Text, "\n"), fence)
	}
	if p.text != "" {
		fence := tickFence(p.text)
		fmt.Fprintf(&b, "\n\nThe answer:\n%s\n%s\n%s", fence, strings.TrimSpace(p.text), fence)
	}
	return b.String()
}

// twinFound reads Remus's answer: his finds that stand, each with the line its code is on, and how many quote
// what isn't there. ok is false when it can't be read.
func twinFound(answer string, p twinPiece, asked string, before []twinFind) (finds []twinFind, out int, ok bool) {
	var said []struct {
		Code    string `json:"code"`
		Happens string `json:"happens"`
		Quote   string `json:"quote"`
		Wrong   string `json:"wrong"`
		Fix     string `json:"fix"`
	}
	if !jsonList(answer, &said) {
		return nil, 0, false
	}
	var code []*codeText
	for _, f := range p.files {
		code = append(code, linesOf(f.Name, f.Text))
	}
	words := " " + plainWords(p.text) + " " + plainWords(asked) + " "
	for _, s := range said {
		f := twinFind{Quote: strings.Join(strings.Fields(firstOf(s.Code, s.Quote)), " "), Wrong: strings.TrimSpace(firstOf(s.Happens, s.Wrong)), Fix: strings.TrimSpace(s.Fix)}
		if f.Wrong == "" {
			continue
		}
		there := len(code) == 0 && plainWords(f.Quote) != "" && quotedFrom(f.Quote, words)
		for _, c := range code {
			if n := c.find(f.Quote); n > 0 {
				there, f.Where = true, fmt.Sprintf("line %d", n)
				if len(code) > 1 || c.name != "the code" && c.name != "page.html" {
					f.Where += " of " + c.name
				}
				break
			}
		}
		again := slices.ContainsFunc(before, func(b twinFind) bool { return b.Quote == f.Quote })
		switch {
		case !there:
			out++
		case !again && len(finds) < twinFinds:
			finds = append(finds, f)
		}
	}
	return finds, out, true
}

// twinOnce asks a model one thing in a request of its own, with a little thinking or none. room is what it may
// write. It gives the tokens it wrote, how it ended ("length": out of room), and why there's no answer.
type twinOnce func(ctx context.Context, prompt string, think bool, room int, emit func(genEvent)) (tokens int, ended, why string)

// remusAnswers puts a question to Remus. When he has only thought until his room or his time was up, he answers
// from that thinking, as a job does (job_think.go).
func remusAnswers(ctx context.Context, prompt string, once twinOnce) (answer string, tokens int, why string) {
	var text, thought strings.Builder
	ask := func(prompt string, think bool, room int) (string, string) {
		text.Reset()
		c, stop := context.WithCancel(ctx)
		defer stop()
		began, late := time.Now(), false
		n, ended, why := once(c, prompt, think, room, func(ev genEvent) {
			switch ev.Type {
			case "requeued":
				text.Reset()
				thought.Reset()
			case "replay":
				text.Reset()
				thought.Reset()
				fallthrough
			case "delta":
				text.WriteString(ev.Content)
				if think {
					thought.WriteString(ev.Thinking)
				}
				if think && !late && time.Since(began) > twinThinkTime && strings.TrimSpace(text.String()) == "" {
					late = true
					stop()
				}
			}
		})
		tokens += n
		if late && ctx.Err() == nil {
			return thoughtTime, ""
		}
		if why == "" && ended == "length" {
			return thoughtRoom, ""
		}
		return "", why
	}
	ended, why := ask(prompt, true, twinThinks+twinSays)
	if answer = strings.TrimSpace(text.String()); answer != "" || why != "" || ctx.Err() != nil {
		return answer, tokens, why
	}
	if estimateTokens(thought.String()) < jobCarryLeast {
		return "", tokens, "he gave no answer"
	}
	_, why = ask(prompt+"\n\n"+jobCarryLine(thought.String(), firstOf(ended, thoughtEnd), twinThinkTime, twinThinks), false, twinSays)
	if answer = strings.TrimSpace(text.String()); answer == "" && why == "" {
		why = "he gave no answer"
	}
	return answer, tokens, why
}

// ---------- a reply's two ----------

// twins is a reply's Romulus and Remus at work.
type twins struct {
	asked string // what the person asked for, in their words
	near  string // and what else the answer was given to go by
	show  func(TwinWork)
	say   func(string) // the status line

	work  TwinWork
	began time.Time
	turn  time.Time // when this turn began
	reads int
	mends int
	given []twinFind // what Remus gave before
}

func (t *twins) doing(what, status string) {
	t.work.Doing = what
	t.tell()
	if status != "" {
		t.say(status)
	}
}

// tell shows the window how it stands.
func (t *twins) tell() {
	w := t.work
	w.Turns = slices.Clone(w.Turns)
	w.Secs = round1(time.Since(t.began).Seconds())
	t.show(w)
}

// add notes a turn, what it found and how long it took.
func (t *twins) add(by string, finds []twinFind, out int) *twinTurn {
	t.work.Turns = append(t.work.Turns, twinTurn{By: by, Finds: finds, Out: out, Secs: round1(time.Since(t.turn).Seconds())})
	return &t.work.Turns[len(t.work.Turns)-1]
}

func (t *twins) last() *twinTurn {
	if len(t.work.Turns) == 0 {
		return &twinTurn{}
	}
	return &t.work.Turns[len(t.work.Turns)-1]
}

func (t *twins) over(how, why string) {
	t.work.Doing, t.work.Over, t.work.Why = "", how, why
	t.tell()
}

// mayRead says whether Remus has a turn left.
func (t *twins) mayRead() bool { return t.reads < twinReads && time.Since(t.began) < twinTime }

// remusReads has Remus read a piece through, and gives what he found; over is how it ended when that's nothing.
func (t *twins) remusReads(ctx context.Context, p twinPiece, once twinOnce) (finds []twinFind, over, why string) {
	t.reads++
	t.turn = time.Now()
	t.doing("reads", "Remus is reading it through with fresh eyes…")
	answer, tokens, why := remusAnswers(ctx, twinPrompt(p, t.asked, t.near, t.given), once)
	t.work.Tokens += tokens
	switch {
	case ctx.Err() != nil:
		return nil, "stopped", ""
	case why != "":
		return nil, "unread", strings.TrimSuffix(why, ".")
	}
	finds, out, ok := twinFound(answer, p, t.asked, t.given)
	if !ok {
		log.Printf("twins: an answer of Remus's couldn't be read: %s", shortLine(answer, 300))
		return nil, "unread", "his answer couldn't be read"
	}
	t.add("remus", finds, out)
	t.given = append(t.given, finds...)
	if len(finds) == 0 {
		return nil, "clean", ""
	}
	return finds, "", ""
}

// twinAsked is what the person asked for in a chat, up to the reply gen writes, and what else its answer had to go
// by. Work is made over a whole chat, so all they said counts. An answer in words is to their newest message: what
// they said before is told apart, as are passages from their documents and the web and, for a short message, the reply
// before it.
func twinAsked(s *Session, genID string, words bool) (asked, near string) {
	at := slices.IndexFunc(s.Messages, func(m SessionMessage) bool { return m.GenID == genID && m.Role == "assistant" })
	if at < 0 {
		at = len(s.Messages)
	}
	msgs := s.Messages[:at]
	asked = strings.TrimSpace(personsWords(msgs, SessionMessage{}))
	short := func(s string, most int) string {
		if len(s) > most {
			return strings.ToValidUTF8(s[:most], "") + "…"
		}
		return s
	}
	var b strings.Builder
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role != "user" {
			continue
		}
		if m.TimeLine != "" {
			b.WriteString(m.TimeLine)
		}
		theirs := slices.DeleteFunc(slices.Clone(m.Attached), func(f AttachedFile) bool { return f.Made != "" })
		if n := len(theirs); n > 0 {
			b.WriteString("\n\nTheir message came with " + plural(n, "file") + " you aren't shown, " + short(theirs[0].Path, 80) + map[bool]string{true: " among them", false: ""}[n > 1] +
				": something isn't wrong only because you can't see where it's from.")
		}
		if words {
			if m.By == "" && strings.TrimSpace(m.Content) != "" {
				asked = strings.TrimSpace(m.Content)
			}
			if before := strings.TrimSpace(personsWords(msgs[:i], SessionMessage{})); before != "" {
				b.WriteString("\n\nEarlier in the same chat they had said (only the request above is what this answer is to):\n" + short(before, 2000))
			}
		}
		if words && m.DocsLine != "" {
			b.WriteString("\n\nThe answer was given this to go by:\n" + short(m.DocsLine, twinMost/8))
		}
		if words && len(m.Content) < 400 && i > 0 && msgs[i-1].Role == "assistant" && msgs[i-1].Content != "" {
			was := short(msgs[i-1].Content, twinMost/12)
			fence := tickFence(was)
			b.WriteString("\n\nThe answer before this one, which the last request is about:\n" + fence + "\n" + was + "\n" + fence)
		}
		break
	}
	return asked, strings.TrimSpace(b.String())
}

// ---------- Romulus ----------

var twinNothingRe = regexp.MustCompile(`(?i)^\W*nothing\W*$`)

// findsList is finds as a list for Romulus.
func findsList(finds []twinFind) string {
	var b strings.Builder
	for i, f := range finds {
		fmt.Fprintf(&b, "\n%d. ", i+1)
		if f.Where != "" {
			b.WriteString(f.Where + ", ")
		}
		if f.Quote != "" {
			b.WriteString("`" + strings.ReplaceAll(f.Quote, "`", "'") + "`: ")
		}
		b.WriteString(sentence(f.Wrong))
		if f.Fix != "" {
			b.WriteString(" What he would change: " + sentence(f.Fix))
		}
	}
	return b.String()
}

// twinTold is what Romulus is told of Remus's finds.
func twinTold(finds []twinFind, code bool) string {
	s := "Remus, who didn't write it, has gone over your work with fresh eyes, as someone who relies on it would. He found:" + findsList(finds) + "\n\n"
	if code {
		s += "He couldn't run it"
	} else {
		s += "He sees only what you were asked and what you wrote"
	}
	return s + " and may be wrong, so look at each place first. Put right what he's right about, with as few changes as that takes, and leave everything else as it is. If he's wrong about all of it, answer only: NOTHING\n\n"
}

// twinHow says how Romulus is to give his changes: as edits, or, for a short answer in words, whole. what is what
// they're made to.
func twinHow(content string, p twinPiece) (ask string, whole bool) {
	switch {
	case p.page || p.site:
		return pageEditAsk, false
	case len(p.files) > 0:
		return strings.NewReplacer("the page", "the code", "on the page", "in the code").Replace(pageEditAsk), false
	case len(content) > twinWhole || strings.Contains(content, "](picture)"): // its pictures were found by their words
		return strings.NewReplacer("the page", "your answer").Replace(pageEditAsk), false
	}
	return "Otherwise give your whole answer again with that put right, ready for the person: they see only the new one, so not a word about Remus or about what changed.", true
}

// twinMended is a reply with Romulus's changes in it, and what he says he changed. ok is false when he changed
// nothing, or his changes don't fit.
func twinMended(content, answer string, whole bool) (next, said string, ok bool) {
	content, answer = strings.ReplaceAll(content, "\r\n", "\n"), strings.TrimSpace(strings.ReplaceAll(answer, "\r\n", "\n"))
	if answer == "" || twinNothingRe.MatchString(answer) {
		return "", "", false
	}
	if whole {
		if len(answer)*5 < len(content)*2 || answer == strings.TrimSpace(content) { // hardly any of it, or no change
			return "", "", false
		}
		return answer, "", true
	}
	said = answer
	if i := pageMarkAnyRe.FindStringIndex(answer); i != nil {
		said = answer[:i[0]]
	}
	if i := strings.Index(said, "```"); i >= 0 {
		said = said[:i]
	}
	said = shortLine(strings.TrimSpace(said), 300)
	if page, from, to, isPage := pageBlock(content); isPage {
		if now, did := mendedPage(page, answer); did && now != page {
			return content[:from] + strings.Replace(content[from:to], page, now, 1) + content[to:], said, true
		}
		return "", said, false
	}
	if now, did := editsInto(content, answer); did && now != content {
		return now, said, true
	}
	// The code written out whole instead: it takes the place of the reply's, when each has one block.
	was, is := closedBlocks(content), closedBlocks(answer)
	if len(was) == 1 && len(is) == 1 && similarSize(is[0].Body, was[0].Body) && is[0].Body != was[0].Body && !pageMarkAnyRe.MatchString(answer) {
		return withScript(content, was[0], dedent(is[0].Body)), said, true
	}
	return "", said, false
}

func closedBlocks(s string) []codeBlock {
	return slices.DeleteFunc(codeBlocks(s), func(b codeBlock) bool { return !b.Closed || codeLines(b.Body) < checkMinLines })
}

// ---------- a plain reply's turns ----------

// answeredBy is the model that wrote a reply, as its computer describes it.
func (a *App) answeredBy(ev genEvent) (ModelInfo, bool) {
	if ev.Local || ev.Device == a.config().DeviceID {
		for _, m := range a.annotate(a.ollama.Offered()) {
			if normModel(m.Name) == normModel(ev.Model) {
				return m, true
			}
		}
		return ModelInfo{}, false
	}
	if a.node != nil {
		for _, d := range a.node.devices() {
			if d.ID == ev.Device {
				return deviceModel(d, ev.Model)
			}
		}
	}
	return ModelInfo{}, false
}

// remusElsewhere is another computer's model that can read work of need tokens for this chat: one that thinks, no
// small one beside the model that wrote it (size, in billions), not slow just now and not at work already, the
// quickest of them. The computer that wrote it (wrote) isn't one.
func (a *App) remusElsewhere(private bool, wrote string, size float64, need int) (DeviceView, ModelInfo, bool) {
	if !a.config().Joined() {
		return DeviceView{}, ModelInfo{}, false
	}
	var best DeviceView
	var with ModelInfo
	top, pace := 0.0, a.jobPaceOf()
	for _, d := range jobLenders(a) {
		m, ok := jobModelOn(d, pace)
		if _, slow := pace.slowNow(d, m); !ok || slow || d.ID == wrote || private && d.Owner != a.config().Owner || d.Busy > 0 && d.Busy >= max(d.Slots, 1) || d.Elsewhere > 0 {
			continue
		}
		if !m.HasCap("thinking") && len(m.ThinkLevels) == 0 || m.CtxMax > 0 && m.CtxMax < need || smallModel(m, max(size, jobSmall)) {
			continue
		}
		if s := max(pace.speed(d, m), 0.1); s > top {
			best, with, top = d, m, s
		}
	}
	return best, with, top > 0
}

// twinTurns has Remus go over a finished reply and Romulus put right what's wrong with it, in turns. sreq is the
// request the reply answered. The reply is there to read all the while; it changes as Romulus changes it.
func (g *GenManager) twinTurns(ctx context.Context, gen *generation, req chatReq, sreq submitReq) {
	content, thinking, wrote := gen.Snapshot()
	first, p := content, twinPieceOf(content)
	sess, err := g.app.sessions.Get(gen.sessionID)
	if err != nil || p.empty() || wrote.Model == "" {
		return
	}
	cfg := g.app.config()
	local := wrote.Local || wrote.Device == cfg.DeviceID
	target := ""
	romulus := twinWho{Model: wrote.Model}
	if !local {
		target, romulus.Device = wrote.Device, wrote.DeviceName
	}
	t := &twins{began: time.Now(), work: TwinWork{Romulus: romulus, Remus: romulus},
		show: func(w TwinWork) { gen.emit(genEvent{Type: "twins", Twins: &w}) },
		say:  func(s string) { gen.emit(genEvent{Type: "status", Reason: s}) }}
	t.asked, t.near = twinAsked(sess, gen.id, p.text != "" && !p.site)
	whose := chatReq{Model: wrote.Model, Here: local, Target: target}
	m, _ := g.app.answeredBy(wrote)

	// Remus: another computer's model; or, when another computer wrote it, one of this one's; or the one that wrote it.
	need := p.size()/3 + len(t.asked+t.near)/3 + 1500 + twinThinks + twinSays
	once := g.askSelf(gen, req, whose)
	// In an open network, what this computer wrote is read only by the person's own.
	if d, his, ok := g.app.remusElsewhere(req.Private || local && cfg.AutoJoin, wrote.Device, m.ParamsB, need); ok && !req.Offline {
		t.work.Remus = twinWho{Model: his.Name, Device: d.Name}
		once = g.app.askOn(d, his, "A reply on "+cfg.DeviceName+", read through by Remus")
	} else if his, ok := g.app.remusHere(m.ParamsB, need); ok && !local {
		t.work.Remus = twinWho{Model: his.Name}
		once = g.askSelf(gen, req, chatReq{Model: his.Name, Here: true})
	}

	gen.mu.Lock()
	played := gen.pageCheck // the first version has been played
	gen.mu.Unlock()
	playedFirst := played
	put := func(s string) {
		content, p = s, twinPieceOf(s)
		gen.emit(genEvent{Type: "replay", Content: s, Thinking: thinking})
	}
	good, goodPlay := "", (*PageCheck)(nil) // the newest version that ran, or that has nothing to run
	var broke []twinFind
	// round is one go at it: run, read when it runs, and mended. It says how it all ended ("": it goes on).
	round := func() string {
		t.turn = time.Now()
		if len(t.work.Turns) > 0 {
			t.doing("runs", "")
			played = g.playReply(ctx, gen)
		}
		faults, told, ran := g.twinFaults(ctx, t, content, played) // what breaks is a fact, and goes first
		doing := "It broke when Chimera ran it: Romulus is putting it right…"
		switch {
		case ctx.Err() != nil:
			return "stopped"
		case len(faults) > 0 && slices.Equal(faults, broke):
			return "broken" // the same again: another try won't mend it
		case len(faults) > 0:
			broke = faults
			t.add("run", faults, 0)
		default:
			good, goodPlay = content, played
			if ran && len(t.work.Turns) == 0 {
				t.add("run", nil, 0)
			}
			if !t.mayRead() {
				return "turns"
			}
			finds, over, why := t.remusReads(ctx, p, once)
			if over != "" {
				t.work.Why = why
				return over
			}
			told = twinTold(finds, len(p.files) > 0 || p.site)
			doing = "Remus found " + plural(len(finds), "thing") + ": Romulus is putting right what he's right about…"
		}
		ends := map[bool]string{true: "broken", false: "turns"}[len(faults) > 0]
		if t.mends == twinMends || time.Since(t.began) > twinTime {
			return ends
		}
		t.mends++
		t.doing("fixes", doing)
		next, said, why, tokens := g.romulusMends(ctx, gen, whose, sreq, t.asked, content, told, p)
		t.work.Tokens += tokens
		switch {
		case ctx.Err() != nil:
			return "stopped"
		case next == "":
			t.last().Not = why
			return map[bool]string{true: "broken", false: "kept"}[len(faults) > 0]
		}
		t.last().Fixed = firstOf(said, "He put it right.")
		put(next)
		return ""
	}
	over := ""
	for over == "" {
		over = round()
	}
	if good != "" && content != good { // what worked before stays
		t.work.Back = true
		put(good)
		if goodPlay != nil {
			gen.emit(genEvent{Type: "page_check", PageCheck: goodPlay})
		}
	}
	if content != first {
		t.work.First, t.work.Check = first, playedFirst
		if gen.edit != nil { // what later turns send of it is the page as it is now (page_edit.go)
			gen.mu.Lock()
			gen.edit.edits = ""
			gen.mu.Unlock()
		}
	}
	t.over(over, t.work.Why)
	log.Printf("chat %s: Romulus (%s) and Remus (%s%s): %d read, %d mended, %s, %.0f s", gen.sessionID, romulus.Model, t.work.Remus.Model, inBrackets(t.work.Remus.Device), t.reads, t.mends, over, time.Since(t.began).Seconds())
}

// twinEnd is a request's end as twinOnce gives it.
func twinEnd(ev genEvent) (tokens int, ended, why string) {
	if ev.Type == "error" {
		return 0, "", firstOf(ev.Error, "it stopped")
	}
	return ev.Tokens, ev.DoneReason, ""
}

// remusHere is this computer's own model for work another one's wrote: the biggest that thinks, fits with room and is
// no small one beside it (size), unless an engine has the memory or it's at work.
func (a *App) remusHere(size float64, need int) (ModelInfo, bool) {
	if a.ollama.State().Status != "running" || a.engines.AnyRunning() {
		return ModelInfo{}, false
	}
	return pickLocalModel(slices.DeleteFunc(a.annotate(a.ollama.Offered()), func(m ModelInfo) bool {
		return m.Fits != "comfortable" || m.Remote != "" || !m.HasCap("thinking") && len(m.ThinkLevels) == 0 || m.CtxMax > 0 && m.CtxMax < need ||
			smallModel(m, max(size, jobSmall)) || a.ollamaBusy(m.Name)
	}), "", nil, "", "")
}

// askSelf puts Remus's questions to a model as the chat's own messages go to it (whose): here, or on the computer that
// answered. On this one that's the window the chat has, so the model stays as it's loaded.
func (g *GenManager) askSelf(gen *generation, req, whose chatReq) twinOnce {
	return func(ctx context.Context, prompt string, think bool, room int, emit func(genEvent)) (int, string, string) {
		whose.Thinking = map[bool]string{true: "low", false: "off"}[think]
		if w, _ := g.app.chatWindow(whose); w > 0 { // cut off at its window he'd read half of it
			if room = min(room, w-estimateTokens(prompt)-256); room < 1024 {
				return 0, "", "it's too long for " + whose.Model + "'s window"
			}
		}
		return twinEnd(g.promptOn(ctx, gen, submitReq{Model: whose.Model, Target: whose.Target, Private: req.Private, offline: req.Offline, NoShift: true,
			Think: g.app.chatThink(whose), Messages: []ChatMessage{{Role: "user", Content: prompt}}, NeedCtx: estimateTokens(prompt) + room,
			Options: map[string]any{"num_predict": room}}, whose.Here, emit))
	}
}

// askOn puts Remus's questions to a model on another computer.
func (a *App) askOn(d DeviceView, m ModelInfo, purpose string) twinOnce {
	return func(ctx context.Context, prompt string, think bool, room int, emit func(genEvent)) (int, string, string) {
		return twinEnd(askRunPrompt(a, ctx, submitReq{Model: m.Name, Target: d.ID, NotHere: true, NoShift: true, Purpose: purpose,
			Think:    jobThinkFor(m, map[bool]string{true: "low", false: "off"}[think]),
			Messages: []ChatMessage{{Role: "user", Content: prompt}}, NeedCtx: estimateTokens(prompt) + room,
			Options: map[string]any{"num_predict": room}}, emit))
	}
}

// twinFaults is what went wrong when Chimera ran a reply's work, and what Romulus is told of it. ran is false when
// there's nothing to run, or nobody could.
func (g *GenManager) twinFaults(ctx context.Context, t *twins, content string, played *PageCheck) (faults []twinFind, told string, ran bool) {
	if _, ok := pageInReply(content); ok {
		if played == nil || played.Why != "" {
			return nil, "", false
		}
		if played.OK {
			return nil, "", true
		}
		for _, s := range played.Problems[:min(len(played.Problems), twinFinds)] {
			faults = append(faults, twinFind{Wrong: s})
		}
		return faults, "Chimera opened your page in a hidden browser and used it for a few seconds" + inBrackets(played.Played) + ". This went wrong:" + findsList(faults) +
			"\n\nFind what causes it and put that right, wherever else in the page it does the same too. Leave everything else as it is.\n\n", true
	}
	c, ok := g.app.runReplyScript(ctx, t.asked, content, func(s string) { t.doing("runs", s) })
	if !ok || c.Critique == "" {
		return nil, "", ok
	}
	f := twinFind{Quote: c.Source, Wrong: firstOf(c.Error, c.Summary)}
	if c.Line > 0 {
		f.Where = fmt.Sprintf("line %d", c.Line)
	}
	return []twinFind{f}, c.Critique + "\n\n", true
}

// runReplyScript runs the script a reply holds as a long task's is checked (hydra_check.go): in the sandbox, when
// Settings says so and this computer can. ok is false when there's none to run.
func (a *App) runReplyScript(ctx context.Context, goal, content string, say func(string)) (c resultCheck, ok bool) {
	kind, script, why := pickScript(map[string]bool{"blender": true, "code": true, "general": true}, content)
	if kind == "" || why != "" {
		return c, false
	}
	runner, blocked := a.scriptBlocker(kind, script)
	if blocked != "" {
		return c, false
	}
	say("Running the script he wrote in " + runner + " here, sandboxed…")
	c = otherBlocks(judgeRun(kind, runner, goal, script, a.checkScript(ctx, kind, goal, script)), content, script)
	switch c.Outcome {
	case "failed":
		c.Critique = crashCritique(kind, runner, c)
	case "wrong_scene":
		c.Critique = sceneCritique(runner, c)
	case "skipped":
		return c, false
	}
	return c, true
}

// romulusMends has the model that wrote a reply put right what it's told of, in a few edits. next is the reply
// with them in it; or it's empty, and why says why it stays as it was.
func (g *GenManager) romulusMends(ctx context.Context, gen *generation, whose chatReq, sreq submitReq, asked, content, told string, p twinPiece) (next, said, why string, tokens int) {
	how, whole := twinHow(content, p)
	room, think := twinRoom, sreq.Think
	if whole {
		room = max(estimateTokens(content)*3/2, 1024)
	}
	if g.app.bigEnoughForEdits(whose) { // as for a change to a page (page_edit.go)
		whose.Thinking = "off"
		think = g.app.chatThink(whose)
	} else {
		room += twinThinks
	}
	msgs, need := slices.Clone(sreq.Messages), sreq.NeedCtx+estimateTokens(content+told+how)
	if w, _ := g.app.chatWindow(whose); historyTokens(msgs) > twinShort || w > 0 && need > w { // the work alone, and what was asked
		msgs = []ChatMessage{{Role: "user", Content: asked}}
		need = estimateTokens(asked+content+told+how) + room + 512
	}
	msgs = append(msgs, ChatMessage{Role: "assistant", Content: content}, ChatMessage{Role: "user", Content: told + how})
	var answer strings.Builder
	final := g.promptOn(ctx, gen, submitReq{Model: whose.Model, Target: whose.Target, Private: sreq.Private, offline: sreq.offline, NoShift: true, Think: think,
		Messages: msgs, NeedCtx: need, Options: map[string]any{"num_predict": room}}, whose.Here, func(ev genEvent) {
		switch ev.Type {
		case "requeued":
			answer.Reset()
		case "replay":
			answer.Reset()
			answer.WriteString(ev.Content)
		case "delta":
			answer.WriteString(ev.Content)
		}
	})
	switch {
	case final.Type != "done":
		return "", "", "Romulus couldn't: " + strings.TrimSuffix(firstOf(final.Error, "he was stopped"), ".") + ".", final.Tokens
	case final.DoneReason == "length":
		return "", "", "Romulus ran out of room before he was done, so it stays as it was.", final.Tokens
	}
	next, said, ok := twinMended(content, answer.String(), whole)
	switch {
	case ok:
		return next, said, "", final.Tokens
	case twinNothingRe.MatchString(answer.String()):
		return "", "", "Romulus looked at it and left it as it is.", final.Tokens
	}
	log.Printf("chat %s: Romulus's changes didn't fit: %s", gen.sessionID, shortLine(answer.String(), 300))
	return "", "", "Romulus's changes didn't fit the work, so it stays as it was.", final.Tokens
}
