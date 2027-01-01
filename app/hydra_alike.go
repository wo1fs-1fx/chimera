package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Hydra's way with the same job for many things that are there, like 96 mails to answer by the same rules (hydra_way.go).
// How such a pile is known, cut, handed out, checked, sent back and put in a row is the work of hydra_pile.go and the files
// beside it, as for the long tasks it was made for. What a message with Hydra on needs besides is here: when somebody is
// asked whether it's a pile (alike), the file its things may stand in (withFile), and how it shows (alikeRun): as a run with
// a step for each go at a part, with a chat of its own.
//
// The parts aren't shared out by hydraShare. They go where the network's host sends them, as a long task's do: it knows who
// is free, who came and who left, and how many answers each computer gives at once.

const (
	alikeEach  = 3              // parts for each computer: twelve for four, so that the last one of a slow computer holds nobody up
	alikeAlone = pileWindow / 2 // tokens the answers come to at least where only one can be written at a time: fewer fit into one reply
	alikeFile  = 300 << 10      // bytes of a file that's read for its list
	alikeWhole = 4000           // characters of a list that the question shows whole: the rules may be one
)

// alike is the way for a message that's a pile. nil for any other: that goes on to the next question, or, when there's a
// why, to one computer.
func (l *hydraLead) alike(ctx context.Context, gen *generation, m hydraMessage) (*hydraWay, string) {
	goal, no := rowsOnLines(firstOf(l.filed, l.goal)), ""
	if l.filed != "" {
		no = "it goes with a file"
	}
	lists := longestLists(listsIn(goal))
	if len(lists) == 0 {
		return nil, no // nobody is even asked
	}
	req := taskReq{SessionID: l.run, Goal: goal, Private: l.req.Private, Loop: l.req.Better}
	s, err := l.app.sessions.Get(l.run)
	if err != nil {
		return nil, no
	}
	n := len(s.Messages) - 2 // the message, and the reply to it
	if n < 0 {
		return nil, no
	}
	if n > 0 {
		req.history = buildHistory(s.Messages[:n])
		req.earlier = earlierWhole(req.history)
	}
	p, why := l.pileIn(ctx, gen, m, req, lists, !l.req.NoWeb && !s.NoWeb && l.app.webOn())
	if p == nil {
		if why == alikeByTools || why == alikeOffWeb || why == alikeTooLong {
			return nil, why // nor has any other way what it takes
		}
		if why != "" && ctx.Err() == nil {
			log.Printf("hydra: that's no pile: %s", why)
		}
		return nil, no
	}
	if len(req.history) > 0 && req.earlier == "" { // one computer has all of it
		return nil, alikeTooMuch
	}
	notes := l.app.notesNow(s)
	p.each, p.notes, p.today = alikeEach, notesBlock(notes), s.Messages[n].TimeLine
	p.chatTongues(s.Messages[:n], notes)
	h := &alikeRun{l: l, r: l.app.tasks.newPileRun(l.run, req, p, l.alone), at: map[*pileGo]*alikeGo{}, sent: map[int]bool{}}
	h.r.seen, h.r.like, h.r.twice = h, l.liked(), true
	places := h.r.places()
	if n := len(p.things); n*p.perThing() < pileMadeLeast || places < 2 && n*p.perAnswer() < alikeAlone {
		return nil, "it's little enough for one computer"
	}
	return &hydraWay{id: "alike", name: p.title, phases: h.phases, work: h.work}, p.summary(len(h.r.parts), places)
}

// alikeMore follows a yes, in the same conversation. The question itself stays as the long tasks have it: with these words in it
// a contract's twelve paragraphs were a pile, too. What a program can test brings the most: of 96 mails 80 were right, and 90
// once it had sent back those that didn't name their order (Dec 29 2026). A model that isn't told so names half of it.
const alikeMore = `It's a pile, then. Before the parts are handed out, go through the request once more and reply with this JSON only:
{"checks": [every rule that the request makes for an answer, also where its rules are a list of their own, that fits one of the four forms: one_of, most_words, has, names. When a text has to name a number or an amount that stands in another field, that's "names", one for each such field. 8 at most, [] when there are none],
 "needs": what it takes to do the job for one of them, beside this request and its file, one of these words:
   "nothing" when all it takes is there, also when one has to find it there, and for a reply, a translation, a summary, a kind, a made-up text or a program,
   "computer" when it isn't done with writing an answer: files or folders on the person's computer are to be read, renamed, moved, made or changed, a program is to be run, or something is to be sent%s%s}`

// alikeWeb is the third word, where the web may be used. What such answers need is found there, a row at a time
// (hydra_table.go), and not remembered.
const alikeWeb = `,
   "web" when the answers are facts about real things in the world that stand nowhere in the request, so that somebody would have to search the web for each: prices of today, sizes, years, addresses`

// alikeOthers and alikeEnds are asked with it where the request holds something that a program can't place: more that looks like
// the things, and paragraphs at the end that may be the last one's own or said about all (hydra_pile_beside.go). It says first who
// speaks there: without that a small model had 8 of 14 such ends right, and with it 11. So a program goes over it (endSaid).
const (
	alikeOthers = `,
 "others": besides the %s %s from “%s” to “%s”, these stand in the request and look like them:%s
   What is each of them? One of these words: "%s" when they're more %s that the same is wanted for, "rules" when they say how the answers are to be or what's to be known for them, "example" when they show one, "other" for anything else. As an object: %s`
	alikeEnds = `,
 "ends": the last %s and what stands after it, paragraph by paragraph:
%s   The last of them may still be a piece of this %s, or the person's words again, who gives you this job and says something about all %s. As an object: {"says": "in a few words, who says paragraph %d and what it's about", "last": the number of the last paragraph that's a piece of this %s}`
)

// asksMore is the second question for a pile.
func (p *pile) asksMore(goal string, web bool) string {
	needs, more := "", ""
	if web {
		needs = alikeWeb
	}
	if len(p.beside) > 0 {
		var like []string
		some := p.beside[:min(len(p.beside), besideMost)]
		for k := range some {
			like = append(like, fmt.Sprintf(`"P%d": …`, k+1))
		}
		more += fmt.Sprintf(alikeOthers, fmtNum(len(p.things)), p.many, p.which([]int{0}), p.which([]int{len(p.things) - 1}), saidBeside(goal, some), p.many, p.many, "{"+strings.Join(like, ", ")+"}")
	}
	if len(p.ends) > 0 {
		var b strings.Builder
		for k, it := range p.ends {
			fmt.Fprintf(&b, "   %d) “%s”\n", k+1, middleOut(strings.TrimSpace(goal[it.From:it.To]), 400, 150))
		}
		more += fmt.Sprintf(alikeEnds, p.one, b.String(), p.one, p.many, len(p.ends), p.one)
	}
	return fmt.Sprintf(alikeMore, needs, more)
}

// placed is the pile with what a model says of those: the others that it takes along, and where the last thing ends. The pile
// itself when it said nothing that can be used; what was taken is told then (tookWords). nil when some of its things stand within others:
// where those end nobody can say.
func (p *pile) placed(goal string, raw map[string]json.RawMessage) *pile {
	var others, rules []textList
	says, is := map[string]flexText{}, map[int]string{}
	last, begins, end := 0, 0, thingEnd{}
	for _, l := range p.lists {
		last, begins = max(last, l.to()), max(begins, l.Items[len(l.Items)-1].From)
	}
	if _ = json.Unmarshal(raw["others"], &says); len(says) > 0 {
		for k, l := range p.beside {
			said := strings.TrimPrefix(alikeText(string(says[fmt.Sprintf("P%d", k+1)])), "more ")
			switch is[l.from()] = said; {
			case said == alikeText(p.many) || said == alikeText(p.one):
				if l.within {
					return nil
				}
				others = append(others, l)
			case l.within && said == "rules" && l.from() > begins: // right below the last one, and said about all
				end.at, rules = l.from()-1, append(rules, l)
			}
		}
	}
	var ends struct {
		Last json.RawMessage `json:"last"`
	}
	if json.Unmarshal(raw["ends"], &ends) != nil {
		ends.Last = raw["ends"] // only the number
	}
	if len(p.ends) > 0 && !slices.ContainsFunc(others, func(l textList) bool { return l.to() > last }) { // else another one is the last now
		k, err := strconv.Atoi(saidMark(ends.Last))
		if err != nil || k < 1 || k > len(p.ends) { // as the finder has cut it
			k = max(1, len(slices.DeleteFunc(slices.Clone(p.ends), func(it textItem) bool { return it.To > last })))
		}
		if err == nil || p.rest == "" { // else nobody has said whose they are, and that's what all are told
			end = endSaid(goal, p.ends, k)
		}
	}
	if len(others) > 0 || end.at > 0 {
		if with, _ := p.with(others, end); with != nil {
			p = with
			p.beside = append(p.beside, rules...)
		}
	}
	p.heldFor(goal, is)
	return p
}

// pileIn asks the chat's model whether a message is a pile of one of its lists, and gives it when it's one that's done here.
func (l *hydraLead) pileIn(ctx context.Context, gen *generation, m hydraMessage, req taskReq, lists []textList, web bool) (*pile, string) {
	ask, over := l.asking(ctx, gen, m, 0)
	if ask == nil {
		return nil, "no computer is there to ask"
	}
	defer over()
	return alikeOf(req, lists, web, func(q submitReq) (string, error) {
		if said, ok := ask(q); ok {
			return said, nil
		}
		return "", errors.New("the question didn't come through")
	})
}

// Why a pile isn't one for Hydra. What's on the web another way may find; with any of the others one computer does it.
const (
	alikeOnWeb   = "it wants facts from the web"
	alikeOffWeb  = "it's about pages on the web, which is off here"
	alikeByTools = "it's work on this computer, not only writing" // no part of a pile has tools
	alikeTooLong = "it's about a text that's too long to go with every part"
	alikeTooMuch = "more was said in this chat than can go with every part"
)

// alikeRoom is the characters of a request without its things, with what was said before it, that go with every part: with them
// and its answers a part fills the window that every computer has.
const alikeRoom = taskTextMost + pileEarlier

// earlierWhole is what was said in the chat before a pile, for whoever does a part of it: all that you wrote and the last reply,
// whole, since the rules may stand in any of it, and the replies before that in short. "" when it's more than can go with every
// part: the middle of your rules left out, nobody would know of it (lastWhole does the same for those who write one thing).
func earlierWhole(history []ChatMessage) string {
	said, replied := make([]string, len(history)), false
	for i, m := range slices.Backward(history) {
		text := m.Content
		if m.Role == "assistant" && replied {
			text = middleOut(text, pileReplyMost*2/3, pileReplyMost/3)
		}
		replied = replied || m.Role == "assistant"
		said[i] = fmt.Sprintf("\n[%s]\n%s\n", m.Role, text)
	}
	all := "Earlier in this chat (for context only):\n" + strings.Join(said, "") + "\n---\nThe task:\n"
	if utf8.RuneCountInString(all) > hydraLately {
		return ""
	}
	return all
}

var (
	listMarkRe = regexp.MustCompile(`^\s*(?:[-*•·▪◦‣–—+]\s+|[\[(]?\d{1,4}[.)\]:]*\s+)`)
	onDiskRe   = regexp.MustCompile(`^(?:~|\.{1,2}|[A-Za-z]:|[\\/][^\\/\s]+)[\\/]\S`) // a file or a folder with its path, and not "/help"
	codeEndRe  = regexp.MustCompile(`\.(?:` + codeExts + `)$`)
	pageAtRe   = regexp.MustCompile(`(?i)^https?://\S+$`)
)

func onlyAFile(s string) bool {
	return len(s) <= 150 && (onDiskRe.MatchString(s) || plainEnds.MatchString(s) || codeEndRe.MatchString(s))
}

func onlyAPage(s string) bool { return pageAtRe.MatchString(s) || siteLike.MatchString(s) }

// mostAre is whether the things, or nearly all of them, are nothing but the names of files, or the addresses of pages. Whoever
// does a part sees nothing of what's in them, and a model that's asked writes something all the same.
func (p *pile) mostAre(only func(string) bool) bool {
	n := 0
	for _, th := range p.things {
		if only(strings.TrimSpace(listMarkRe.ReplaceAllString(th.text, ""))) {
			n++
		}
	}
	return 5*n >= 4*len(p.things)
}

// alikeOf puts the question of the long tasks (pileOf), and gives the pile that comes of the answer when it's one for Hydra:
// of things that are there, and whose answers only have to be written. Else why it isn't.
func alikeOf(req taskReq, lists []textList, web bool, ask func(q submitReq) (string, error)) (*pile, string) {
	n, asked := countAsked(req.Goal)
	if slices.ContainsFunc(lists, func(l textList) bool { return len(l.Items) == n }) { // "draft replies to these 30 mails": they're there, and nobody has to make them up
		asked = ""
	}
	q, said := pileQuestionOf(req, lists, asked, pileOutlineOf(req.Goal, lists, alikeWhole)), ""
	p, why, err := pileOf(req, lists, n, asked, q, func(q submitReq) (string, error) {
		text, err := ask(q)
		said = text
		return text, err
	})
	switch {
	case err != nil:
		return nil, err.Error()
	case p == nil:
		return nil, why
	case p.made:
		return nil, "its things are to be made up" // in pieces (hydra_pieces.go)
	case p.short > 0 || utf8.RuneCountInString(p.common) > alikeRoom: // whoever does a part would answer from half of it
		return nil, alikeTooLong
	case p.mostAre(onlyAPage) && web:
		return nil, alikeOnWeb
	case p.mostAre(onlyAPage):
		return nil, alikeOffWeb
	case p.mostAre(onlyAFile):
		return nil, alikeByTools
	}
	q.Messages = append(slices.Clone(q.Messages), ChatMessage{Role: "assistant", Content: said}, ChatMessage{Role: "user", Content: onlyItsWords(p.asksMore(req.Goal, web))})
	q.NeedCtx = max(q.NeedCtx, chatTokens(q.Messages)+pileAskRoom)
	more, err := ask(q)
	if err != nil {
		return p, "" // it's one all the same
	}
	raw := fieldsRead(more)
	var needs flexText
	_ = json.Unmarshal(raw["needs"], &needs)
	switch strings.ToLower(strings.TrimSpace(string(needs))) {
	case "web":
		if web {
			return nil, alikeOnWeb
		}
	case "computer":
		return nil, alikeByTools
	}
	if p = p.placed(req.Goal, raw); p == nil {
		return nil, "some of its things stand within others"
	}
	if says, ok := readPileSays(fmt.Sprintf(`{"pile": true, "checks": %s}`, raw["checks"])); ok {
		if rules := append(pileRules(says.Rules, p.common, p.fields, p.number), p.sureRules()...); len(rules) > len(p.rules) {
			p.rules = rules
		}
	}
	return p, ""
}

// partTakers is the computers of the network that take something new now, only the person's own for what's private.
func (a *App) partTakers(private bool) []DeviceView {
	_, _, _, snap := a.node.view(true)
	if snap == nil || !a.askHub(false) {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(snap.Devices), func(d DeviceView) bool {
		return !d.Lending || d.Draining || !d.runsModels() || private && !sameOwner(d.Owner, a.config().Owner)
	})
}

// liked is the model that the network is asked for first: the picked one, where somebody lends it. It gives a part to whoever has
// that one before anybody else, so one that's too small for a big job (hydraLanesOf) isn't: it would have done most of the pile.
func (l *hydraLead) liked() string {
	model, top := l.lent(l.req.Model), biggestOf(l.lanes())
	for _, d := range l.app.partTakers(l.req.Private) {
		if slices.ContainsFunc(d.Models, func(m ModelInfo) bool {
			return normModel(m.Name) == normModel(model) && tooSmallBeside(m.ParamsB, top)
		}) {
			return ""
		}
	}
	return model
}

// lent is the model the person picked, when somebody lends it: whoever has it does the parts with that one. One that's only
// here nobody else could be asked for, and this computer takes parts with it by itself (takeHere).
func (l *hydraLead) lent(model string) string {
	if _, engine := engineID(model); engine {
		return ""
	}
	has := func(d DeviceView) bool {
		return slices.ContainsFunc(d.Models, func(m ModelInfo) bool { return normModel(m.Name) == normModel(model) })
	}
	if all := l.app.partTakers(l.req.Private); len(all) > 0 && !slices.ContainsFunc(all, has) {
		return ""
	}
	return model
}

// alone is how many parts this computer does at once when there's nobody to hand them to: as many answers as its model
// gives. 0 while somebody lends.
func (l *hydraLead) alone() (n int) {
	if len(l.app.partTakers(l.req.Private)) > 0 {
		return 0
	}
	for _, on := range l.lanes() {
		if on.here {
			n++
		}
	}
	return n
}

// ---------- the list in a file ----------

// alikeFiles are the files whose words may be a list, with what the fence around them says.
var alikeFiles = map[string]string{".txt": "text", ".text": "text", ".md": "markdown", ".markdown": "markdown", ".csv": "csv", ".tsv": "tsv", ".json": "json", ".jsonl": "jsonl"}

// withFile is the message with the words of its file under it, as if the person had pasted them: people give such a pile as
// a file more often than in the message. "" when it goes with several files, a folder, one of another kind or a long one,
// or no list stands in it.
func (l *hydraLead) withFile(asked SessionMessage) string {
	if len(asked.Attached) != 1 || len(asked.Files) > 0 {
		return ""
	}
	f := asked.Attached[0]
	ext := strings.ToLower(path.Ext(f.Path))
	if !listFile(f.Path) || f.Bytes > alikeFile {
		return ""
	}
	lang := alikeFiles[ext]
	words, err := fileText(filepath.Join(asked.AttachedIn, f.Path))
	if err != nil {
		return ""
	}
	if ext == ".csv" || ext == ".tsv" {
		if table := longCells(words); table != "" {
			words, lang = table, "markdown"
		}
	}
	if words = strings.TrimRight(words, "\n"); len(listsIn(words)) == 0 {
		return ""
	}
	if l.goal == "" { // what's to be done stands in the file as well
		return words
	}
	fence := codeFence(words)
	return fmt.Sprintf("%s\n\nThe attached file %s:\n%s%s\n%s\n%s", l.goal, firstOf(f.Name, f.Path), fence, lang, words, fence)
}

// ---------- what's wrong in the end ----------

// stillWrong says for the person which of the answers still break a rule that a program can test, and which don't name the number that their
// thing gives: those also where nobody was sent back for it any more (ruleWatch), since that's a fact that can be seen. Programs that stop
// when they're run and answers that lack a field are told of by themselves (stillStops).
func (p *pile) stillWrong(got map[int]pileAnswer, w *ruleWatch) string {
	var bad, without []int
	var said, note []string
	first := ""
	number := slices.IndexFunc(p.rules, func(r pileRule) bool { return r.Number != "" })
	for i := range p.things {
		a, ok := got[i]
		if !ok || a.fails != "" || len(a.lacks) > 0 {
			continue
		}
		_, all := p.faults([]int{i}, map[int]pileAnswer{i: a}, w)
		if number >= 0 {
			if lacks := p.rules[number].breaks(p, a); lacks != "" {
				without, first = append(without, i), firstOf(first, lacks)
				all = slices.DeleteFunc(all, func(s string) bool { return strings.Contains(s, lacks) })
			}
		}
		if len(all) > 0 {
			bad, said = append(bad, i), append(said, onlyWhy(all[0]))
		}
	}
	switch len(bad) {
	case 0:
	case 1:
		note = append(note, strings.Replace(said[0], ":", " still breaks a rule:", 1))
	default:
		note = append(note, fmt.Sprintf("%s %s still break a rule: %s. The first: %s", fmtNum(len(bad)), p.many, p.which(bad), strings.TrimPrefix(said[0], p.call(bad[0])+": ")))
	}
	switch len(without) {
	case 0:
	case 1:
		note = append(note, p.call(without[0])+strings.TrimPrefix(first, "it")+", though the customer gave it.")
	default:
		note = append(note, fmt.Sprintf("%s %s don't name the %s, though the customer gave it: %s.", fmtNum(len(without)), p.many, p.rules[number].Number, p.which(without)))
	}
	return strings.Join(note, " ")
}

// ---------- the run ----------

// alikeRun shows a pile as a run of Hydra's (pileSeen).
type alikeRun struct {
	l *hydraLead
	r *pileRun

	mu    sync.Mutex // after pileRun.mu, where both are held
	at    map[*pileGo]*alikeGo
	backs []alikeBack    // the answers that went back, each time
	sent  map[int]bool   // the things whose answers did, and whether the ones taken are mended
	why   string         // why the first go came to nothing that did
	over  bool           // nothing more is shown
	open  sync.WaitGroup // the steps under way
}

func (h *alikeRun) phases(*hydraLead) []RunPhase {
	p := h.r.p
	all := []RunPhase{{ID: "parts", Name: fmt.Sprintf("The %s %s", fmtNum(len(p.things)), p.many), Of: len(h.r.parts)}}
	if p.also != "" {
		all = append(all, RunPhase{ID: "about", Name: "About all of them", Of: 1})
	}
	return append(all, RunPhase{ID: "join", Name: "Put together"})
}

func (h *alikeRun) work(l *hydraLead) hydraEnd {
	l.phase("parts", 0, "")
	end := h.r.does(l.ctx)
	var strays []int
	if !end.stopped && end.text != "" {
		l.phase("join", 0, "")
		strays = h.strays() // hydra_pile_looks.go
	}
	h.mu.Lock()
	h.over = true
	h.mu.Unlock()
	h.open.Wait() // a row that's just over says so, and what came of it
	read := h.r.toRead()
	switch {
	case end.stopped:
		return hydraEnd{Text: end.text, Note: read, Says: strings.TrimSpace(h.amiss(end) + " " + read)}
	case end.text == "":
		return hydraEnd{Why: strings.TrimSpace(end.note + " " + h.why)}
	}
	read = strings.TrimSpace(h.r.p.straysWords(strays) + " " + read)
	amiss, says := h.amiss(end), fmt.Sprintf("All %s %s are done", fmtNum(len(h.r.p.things)), h.r.p.many)
	h.mu.Lock()
	n := mendedOf(h.sent)
	h.mu.Unlock()
	if n > 0 {
		says += fmt.Sprintf(", %s of them after a program had sent them back", fmtNum(n))
	}
	says += ". " + h.r.p.held
	return hydraEnd{Text: end.text, Note: strings.TrimSpace(amiss + " " + read), Says: strings.TrimSpace(strings.TrimSpace(firstOf(amiss, says)) + " " + read)} // under the reply, and under the block's title
}

// amiss is what's missing in the end or still wrong, "" when nothing is.
func (h *alikeRun) amiss(end pileEnd) string {
	p, note := h.r.p, end.note
	h.r.mu.Lock()
	wrong, unasked := p.stillWrong(h.r.got, &h.r.watch), h.r.unaskedLocked()
	h.r.mu.Unlock()
	return strings.TrimSpace(strings.TrimSpace(note+" "+wrong) + " " + unasked)
}

// saves has the reply show the first answers while the others are still written, as many as stand there without a gap
// (soFar in hydra_pieces.go). All that's done is in the steps' chats, and in the reply once the run is over or stopped.
func (h *alikeRun) saves() {
	h.r.mu.Lock()
	first := map[int]pileAnswer{}
	for i := range h.r.p.things {
		a, ok := h.r.got[i]
		if !ok {
			break
		}
		first[i] = a
	}
	text := h.r.p.join(first)
	h.r.mu.Unlock()
	_ = h.l.app.changeRun(h.l.run, func(r *LongRun, m *SessionMessage) error {
		if r.State == "working" {
			m.Content = text
		}
		return nil
	})
}

// alikeGo is a go at a part as the run shows it: a step with a chat of its own. What goes back to its model goes on in it.
type alikeGo struct {
	h     *alikeRun
	stop  func()
	phase string
	title string

	mu    sync.Mutex
	words string      // the message that goes out
	chat  string      // its chat, once a computer has had it
	gen   *generation // what's being written in it now
	note  string
	off   bool // it was called off

	sent map[int]bool // the things whose answers went back, and whether they're mended (alikeRun.mu)
}

// alikeBack is some of a go's answers that went back to its model.
type alikeBack struct {
	st  *alikeGo
	bad []int
}

func (h *alikeRun) asks(g *pileGo, msgs []ChatMessage) {
	h.mu.Lock()
	st := h.at[g]
	if st == nil {
		p := h.r.p
		st = &alikeGo{h: h, stop: func() { h.told(g) }, phase: "about", title: upperFirst(shortLine(p.also, 100)), sent: map[int]bool{}}
		if g.part != nil {
			st.phase, st.title = "parts", p.partTitle(g.things)
		}
		if g.look {
			st.phase, st.title = "join", pileLooksTitle
		}
		h.at[g] = st
		context.AfterFunc(g.ctx, st.calledOff)
	}
	h.mu.Unlock()
	words := msgs[len(msgs)-1].Content
	if len(msgs) == 2 { // what it's told before the request is a piece of what was asked
		words = msgs[0].Content + "\n\n" + words
	}
	st.mu.Lock()
	st.words = words
	st.mu.Unlock()
}

// told is Stop in a step's own chat: its part isn't begun again, unless another computer is at it as well.
func (h *alikeRun) told(g *pileGo) {
	h.r.mu.Lock()
	if g.part != nil && len(g.part.goes) < 2 {
		g.part.over = true
	}
	h.r.mu.Unlock()
	g.stop()
}

func (h *alikeRun) hears(g *pileGo, ev genEvent) {
	if st := h.of(g); st != nil {
		st.hears(ev)
	}
}

func (h *alikeRun) of(g *pileGo) *alikeGo {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.at[g]
}

func (h *alikeRun) back(g *pileGo, bad []int, _ []string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.at[g]
	for _, i := range bad {
		st.sent[i] = false
	}
	h.backs = append(h.backs, alikeBack{st, slices.Clone(bad)})
	return len(h.backs) - 1
}

func (h *alikeRun) cameBack(at int, left []int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	b := h.backs[at]
	for _, i := range b.bad {
		b.st.sent[i] = !slices.Contains(left, i)
	}
}

// mendedOf is how many of those that went back came back right.
func mendedOf(sent map[int]bool) (n int) {
	for _, mended := range sent {
		if mended {
			n++
		}
	}
	return n
}

// went puts a few words behind a go's row: how many of its things have an answer, and how many were mended.
func (h *alikeRun) went(g *pileGo, got map[int]pileAnswer, why string) func() {
	n := 0
	for _, i := range g.things {
		if a, ok := got[i]; ok && a.whole() {
			n++
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.at[g]
	if st == nil { // it broke off before anything was asked
		return func() {}
	}
	for _, i := range g.things {
		a, ok := got[i]
		if !ok || h.r.got[i].text != a.text { // the reply has it from somebody else, who was at the same part
			continue
		}
		if mended, went := st.sent[i]; went {
			h.sent[i] = mended
		} else if _, before := h.sent[i]; before && !h.r.p.strange(a) { // it went back in vain then, was asked for once more, and is right at once (pileRun.again)
			h.sent[i] = true
		}
	}
	if delete(h.at, g); n == 0 && h.why == "" {
		h.why = why
	}
	said := fmt.Sprintf("%d of %d", n, len(g.things))
	if mended := mendedOf(st.sent); mended > 0 {
		said += fmt.Sprintf(", %d mended", mended)
	}
	h.open.Add(1) // the run doesn't end before its last row has them
	return func() {
		defer h.open.Done()
		st.calledOff() // nothing more comes of it
		if st.chat != "" {
			h.l.says(st.chat, said)
		}
	}
}

// hears passes on what comes from a go's computer. Its step begins once one has it: until then there's nothing to see.
func (st *alikeGo) hears(ev genEvent) {
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case ev.Type == "done" || ev.Type == "error" || ev.Type == "cancelled":
		st.endsLocked(ev)
	case st.off:
	case st.gen != nil:
		st.gen.emit(ev)
	case ev.Type == "assigned":
		st.beginsLocked(ev)
	case ev.Type == "note":
		st.note = ev.Reason
	}
}

// calledOff ends what's being written at once: the computer it was at may take a while to hear so.
func (st *alikeGo) calledOff() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.off = true
	st.endsLocked(genEvent{Type: "cancelled"})
}

func (st *alikeGo) beginsLocked(ev genEvent) {
	h := st.h
	h.mu.Lock()
	if h.over {
		h.mu.Unlock()
		return
	}
	h.open.Add(1)
	h.mu.Unlock()
	gen, err := h.l.app.gens.stepShows(st.chat, runStepReq{Run: h.l.run, Phase: st.phase, Title: st.title, Doing: "writing"}, st.words, st.stop)
	if err != nil {
		if h.open.Done(); !errors.Is(err, errRunOver) {
			h.l.app.logRun(h.l.run, err)
		}
		return
	}
	st.gen, st.chat = gen, gen.sessionID
	if st.note != "" {
		gen.emit(genEvent{Type: "note", Reason: st.note})
	}
	gen.emit(ev)
}

func (st *alikeGo) endsLocked(ev genEvent) {
	gen, g := st.gen, st.h.l.app.gens
	if gen == nil {
		return
	}
	st.gen = nil
	gen.emit(ev)
	g.saveResult(gen)
	g.forgetLater(gen)
	st.h.open.Done()
}

// stepShows begins a reply in a step's chat ("": a new one) that isn't asked for here: whoever does gives what comes back to
// its emit, and stop calls that off.
func (g *GenManager) stepShows(chat string, step runStepReq, words string, stop func()) (*generation, error) {
	a, now := g.app, time.Now()
	if err := a.stepOK(&step); err != nil {
		return nil, err
	}
	s := a.sessions.New()
	id := firstOf(chat, s.ID)
	gen := &generation{id: randomID(6), sessionID: id, run: step.Run, led: true, part: true, status: "running", subs: map[chan genEvent]struct{}{}, cancelFn: stop}
	gen.onStep = func(ev genEvent) { go a.stepOn(step.Run, id, ev) }
	says := []SessionMessage{{Role: "user", Content: words, At: now}, {Role: "assistant", At: now, Status: "pending", GenID: gen.id}}
	g.mu.Lock() // before the chat is saved, as in Start
	g.gens[gen.id] = gen
	g.mu.Unlock()
	var err error
	if chat == "" {
		s.StepOf, s.Title, s.Named, s.NoNotes, s.NoWeb, s.Messages = step.Run, shortLine(step.Title, 160), true, true, true, says
		err = a.sessions.Save(s)
	} else {
		s, err = a.sessions.Update(chat, func(s *Session) { s.Messages = append(s.Messages, says...) })
	}
	if err != nil {
		g.mu.Lock()
		delete(g.gens, gen.id)
		g.mu.Unlock()
		return nil, err
	}
	a.stepBegins(step.Run, id, &step, s.Title, lastAsked(s.Messages))
	return gen, nil
}
