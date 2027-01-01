package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Hydra's way with several texts that need nothing from each other (hydra_way.go), like ten product texts or a quiz with
// fifty questions. The chat's own model cuts the message into pieces and says what all of them keep to; whoever is free
// takes the next (hydra_share.go); a program puts them under one another. Nobody writes all of it out again: that was what
// made a long task slow. What a program is sure of in a piece goes back once (hydraSlips), and where pieces answer mails or the
// like they're gone over as a pile's answers are (answered).

func hydraPiecesWay() *hydraWay {
	return &hydraWay{id: "pieces", name: "In pieces",
		when: `several separate texts, each of a paragraph or more, that need nothing from each other and only stand one after another in the end: ten product descriptions, twelve poems, a quiz with fifty questions, thirty flashcards, lesson plans for eight weeks. Not for one text with sections, which has to hang together`,
		phases: func(*hydraLead) []RunPhase {
			return []RunPhase{{ID: "cut", Name: "Cut into pieces", Of: 1}, {ID: "pieces", Name: "The pieces"}, {ID: "join", Name: "Put together"}}
		},
		work: (*hydraLead).inPieces}
}

const hydraPiecesMost = 24 // a message is cut into

type hydraPiece struct {
	Title  string   `json:"title"`
	Things []string `json:"things"` // what's in it, one by one, as they're titled
	Ask    string   `json:"ask"`

	n    int // its place in the result
	text string
	part string // what came of it from somebody who was cut off, for when nobody writes all of it
	sent string // what was whole when a program sent it back, for when that's stopped
}

type hydraCut struct {
	Title  string        `json:"title"`
	Keep   string        `json:"keep"`    // what every piece keeps to
	Form   string        `json:"pattern"` // and how one of its things looks, "" where there's nothing to say
	Pieces []*hydraPiece `json:"pieces"`

	asked *pile // the mails or the like that the pieces answer, for a pile's checks; nil where they answer none (answered)
}

func (l *hydraLead) inPieces() hydraEnd {
	cut, err := l.cutUp()
	if err != nil {
		return hydraEnd{Why: "It couldn't be cut into pieces: " + err.Error()}
	}
	if cut.asked = answered(l.goal); cut.asked != nil {
		cut.asked.notes = l.lately // whom all of them may be for
		if s, err := l.app.sessions.Get(l.run); err == nil {
			cut.asked.notes += notesBlock(l.app.notesNow(s))
		}
	}
	says := "One computer does all of it."
	if n := len(cut.Pieces); n > 1 {
		says = fmt.Sprintf("Cut into %d pieces. Whoever is free takes the next one.", n)
	}
	l.phase("pieces", len(cut.Pieces), says)
	var jobs []hydraJob[string]
	var cutOff sync.Mutex
	web := !l.onEngine() // what needs the web there the engine does (askWay)
	for _, p := range cut.Pieces {
		asked := []SessionMessage{{Role: "user", Content: firstOf(p.Ask, l.goal)}}
		words := l.pieceWords(cut, p, l.lately)
		if !l.anyHolds(estimateTokens(words) + pieceRoom) { // where windows are small, whoever writes gets the chat so far in short
			words = l.pieceWords(cut, p, l.before)
		}
		takes := estimateTokens(words) + pieceRoom
		if !l.anyHolds(takes) {
			takes = 0 // nobody has room for sure: they try
		}
		jobs = append(jobs, hydraJob[string]{Key: p.key(), Fit: func(on hydraLane) bool { return on.holds(takes) }, Do: func(ctx context.Context, on hydraLane) (string, error) {
			q := hydraPrompt{Phase: "pieces", Title: p.Title, Doing: "writing", Notes: true, Web: web, LookUp: asked, Words: words}
			said, err := l.send(ctx, on, q)
			if why := pieceFault(said.Msg); err == nil && why != "" {
				if err = errors.New(why); breaksOff(said.Msg) {
					cutOff.Lock()
					if len(said.Text) > len(p.part) {
						p.part = linkCites(said.Text, said.Hits)
					}
					cutOff.Unlock()
				}
			}
			if slips := cut.slips(p, said.Text); err == nil && len(slips) > 0 { // back it goes, once, with just that
				cutOff.Lock()
				p.sent = linkCites(said.Text, said.Hits)
				cutOff.Unlock()
				q.Chat, q.LookUp, q.Words = said.Chat, nil, "A program went over your piece. "+strings.Join(slips, " ")+"\n\nSend the whole piece again with that put right and everything else as it is, and nothing besides."
				again, err := l.send(ctx, on, q)
				if err == nil && pieceFault(again.Msg) == "" && cut.mends(p, said.Text, again.Text) {
					l.says(said.Chat, "mended")
					return linkCites(again.Text, said.Hits), nil
				}
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				l.says(said.Chat, strings.TrimSuffix(onlyWhy(slips[0]), "."))
			}
			return linkCites(said.Text, said.Hits), err
		}, Done: func(text string) {
			p.text = text
			l.soFar(cut.Pieces)
		}})
	}
	hydraShare(l, hydraPool{}, jobs)
	var broken []string
	cutOff.Lock()
	for _, p := range cut.Pieces {
		if p.text == "" {
			p.text = firstOf(p.sent, p.part)
		}
		if p.text != "" && (p.text == p.part || openEnd(p.text) != "") {
			broken = append(broken, p.Title)
		}
	}
	cutOff.Unlock()
	text, lost := joinPieces(cut.Pieces)
	if text == "" {
		return hydraEnd{Why: "None of the pieces came back."}
	}
	for _, p := range cut.Pieces { // and what's still missing in one that is there
		lost = append(lost, slices.DeleteFunc(cut.look(p, p.text).gone, func(t string) bool { return containsWord(alikeText(p.text), alikeText(t)) })...)
	}
	end := hydraEnd{Text: text}
	if l.stopped() {
		return end
	}
	if len(lost) > 0 {
		end.Note = "Not in it: " + andList(lost) + ". No computer got that done."
	}
	if len(broken) > 0 {
		end.Note = strings.TrimSpace(end.Note + " Breaks off in the middle: " + andList(broken) + ".")
	}
	if cut.asked != nil {
		end.Note = strings.TrimSpace(end.Note + " " + cut.asked.stillWrong(cut.asked.answersIn(text), &ruleWatch{}))
	}
	end.Says = end.Note
	l.phase("join", 0, "") // also with one missing: what's there is put together
	return end
}

const pieceRoom = 4096 // tokens for what's written

func (l *hydraLead) anyHolds(tokens int) bool {
	return slices.ContainsFunc(l.lanes(), func(on hydraLane) bool { return on.holds(tokens) })
}

var (
	pieceCite = regexp.MustCompile(docCiteRe.String() + `(\()?`)
	// picMark is how a chat's reply asks Chimera for a picture (chatPicturesNote). Whoever goes on from an earlier reply with
	// pictures may write it too, and what's found for it would stay with that step's chat.
	picMark = regexp.MustCompile(`!\[[^\]\n]{1,200}\]\(\s*picture\s*\)[ \t]*`)
)

// oneMoreRe is a word that several of are called so with an s behind it.
var oneMoreRe = regexp.MustCompile(`(?:mail|message|ticket|review|comment|letter|question|request|customer|order|note|post|text|case)$`)

// answered is the mails, tickets or the like in a message that its pieces answer, as a pile for its checks alone. Whoever said that it's no pile
// has the answers written in pieces, and nobody else looks at their language, at whom they greet and at the number that each has to name: of
// thirty such replies four were in the wrong language, and one went to somebody else (Dec 31 2026). A few things will do where each has its
// word, "Email 1". nil where there are none, or nothing that a program can check. Of several lists it's one that people have written and whose
// names are known, before one that only begins with "We": that may be the request's own rules. Only the longest are looked at: a manual has
// hundreds of short ones, each took as long as the whole text, and nobody wrote for three minutes.
func answered(goal string) *pile {
	few := slices.DeleteFunc(listsOf(goal, 2), func(l textList) bool {
		return l.Kind != "numbers" || !strings.ContainsFunc(l.Items[0].Name, unicode.IsLetter)
	})
	lists := append(listsIn(goal), few...)
	slices.SortStableFunc(lists, func(a, b textList) int { return len(b.Items) - len(a.Items) })
	var other *pile
	for _, l := range lists[:min(len(lists), answeredMost)] {
		says := pileSays{Pile: true, List: "A", One: "entry", Many: "entries", Form: pileText}
		if one := strings.ToLower(strings.TrimRight(l.Items[0].Name, "0123456789 ")); l.callsThem(one) && l.Kind == "numbers" {
			if says.One, says.Many = one, "of them"; oneMoreRe.MatchString(one) {
				says.Many = one + "s"
			}
		}
		p, _ := newPile("", goal, []textList{l}, 0, says)
		switch written := p != nil && p.written(); {
		case written && p.named:
			return p
		case p != nil && (written && len(p.rules) > 0 || p.named) && (other == nil || written && !other.written()):
			other = p
		}
	}
	return other
}

const answeredMost = 6 // lists that are looked at

// linkCites has the numbers a piece cites lead to their pages. Each writer's own search numbers from 1, and the list of them
// stays in that step's chat: put together, [1] would mean another page in each text, and none of them would be named.
func linkCites(text string, hits []DocHit) string {
	text = eachLine(text, func(line string) string { return picMark.ReplaceAllString(line, "") })
	at := map[int]string{}
	for i, h := range hits {
		if strings.HasPrefix(h.Path, "http") && !strings.ContainsAny(h.Path, " <>\n") {
			at[max(h.N, i+1)] = strings.NewReplacer("(", "%28", ")", "%29").Replace(h.Path) // a bracket would end the link
		}
	}
	if len(at) == 0 {
		return text
	}
	return eachLine(text, func(line string) string {
		return pieceCite.ReplaceAllStringFunc(line, func(cite string) string {
			if strings.HasSuffix(cite, "(") || strings.Count(line[:strings.Index(line, cite)], "`")%2 == 1 { // a link already, or code
				return cite
			}
			nums, unknown := docCites(cite, len(hits))
			var out []string
			for _, n := range nums {
				if at[n] == "" {
					return cite
				}
				out = append(out, fmt.Sprintf("[%d](%s)", n, at[n]))
			}
			if len(out) == 0 || len(unknown) > 0 {
				return cite
			}
			return strings.Join(out, " ")
		})
	})
}

// soFar has the reply show the first pieces while the others are still written: as many as stand there without a gap, so
// that nothing moves under the eyes of whoever reads.
func (l *hydraLead) soFar(pieces []*hydraPiece) {
	n := slices.IndexFunc(pieces, func(p *hydraPiece) bool { return p.text == "" })
	if n < 1 {
		return // the first isn't there, or all are: then it's put together
	}
	text, _ := joinPieces(pieces[:n])
	_ = l.app.changeRun(l.run, func(r *LongRun, m *SessionMessage) error {
		if r.State == "working" {
			m.Content = text
		}
		return nil
	})
}

func (p *hydraPiece) key() string { return fmt.Sprint(p.n) }

const hydraCutWords = `Several computers are going to work on the request below at the same time. Cut it into pieces for them.

- No piece may need another one: each is written by somebody who sees the request, what every piece keeps to, and their own piece, and nothing else.
- Give 2 to %d pieces of about the same size. Things that take only a few sentences go several into one piece, so that it's worth somebody's while. They keep the order they have in the request: the first ones go into the first piece.
- A program puts the pieces under one another in your order. Nobody goes over the whole again, so together they have to be the answer.
- The answer is a message in a chat: text with Markdown titles. No HTML and no file, unless the request asks for one.
- "keep" is what makes them fit together: the language, the tone, the length of each, whether they're numbered, the names and numbers they share.
- "pattern" shows how one of the things looks from its title to its last line, with … for the words. It has everything in it that the request asks of each, and that somebody who uses it needs. For a quiz: "## Question 12\n\n…?\n\nA) …\nB) …\nC) …\nD) …\n\n**Right answer: C.** …"

Answer with this JSON and nothing else:
{"title": "the whole of it in two to five words", "keep": "what every piece keeps to", "pattern": "how one of them looks", "pieces": [{"title": "a few words", "things": ["the name of each thing in it, as its title says it"], "ask": "what this piece is, in full"}]}
%s
The request:
%s`

func (l *hydraLead) cutUp() (*hydraCut, error) {
	l.phase("cut", 1, "")
	before := ""
	if l.lately != "" {
		before = "\n" + l.lately
	}
	most := clampInt(3*len(l.lanes()), 6, hydraPiecesMost)
	q := hydraPrompt{Phase: "cut", Title: "How to cut it", Doing: "thinking", Notes: true, Words: fmt.Sprintf(hydraCutWords, most, before, l.goal)}
	if s, err := l.app.sessions.Get(l.run); err == nil && !l.onEngine() { // "this week's five biggest news stories": nobody can name them who hasn't looked
		q.Web, q.LookUp = true, s.Messages[:max(0, len(s.Messages)-1)]
	}
	var cut *hydraCut
	var said hydraSaid
	for _, on := range firstFew(l.planners(), 3) { // the next one, where one breaks off
		var err error
		one := q
		if said, err = l.send(l.ctx, on, one); err == nil {
			ok := false
			if cut, ok = readCut(said.Text, most); !ok {
				one.Chat, one.LookUp, one.Words = said.Chat, nil, "That can't be read. Answer with the JSON alone, in the form I gave."
				if said, err = l.send(l.ctx, on, one); err == nil {
					cut, _ = readCut(said.Text, most)
				}
			}
		}
		if l.stopped() || errors.Is(err, errHydraTold) {
			return nil, errors.New("it was stopped")
		}
		if cut != nil {
			break
		}
		log.Printf("hydra: %s on %s didn't cut it: %v", on.model, on.name, err)
	}
	if cut == nil { // then whoever is free writes all of it
		cut = &hydraCut{Pieces: []*hydraPiece{{Title: titleFrom(l.goal)}}}
	}
	for i, p := range cut.Pieces {
		p.n = i + 1
	}
	l.says(said.Chat, countOf(len(cut.Pieces), "piece", "pieces"))
	l.named(cut.Title)
	return cut, nil
}

func firstFew(lanes []hydraLane, n int) []hydraLane { return lanes[:min(n, len(lanes))] }

// readCut reads the pieces out of a model's answer, most at most.
func readCut(answer string, most int) (*hydraCut, bool) {
	var c hydraCut
	if !readJSONOf(answer, &c) {
		return nil, false
	}
	c.Pieces = slices.DeleteFunc(c.Pieces, func(p *hydraPiece) bool { return p == nil || strings.TrimSpace(p.Ask) == "" })
	if len(c.Pieces) == 0 {
		return nil, false
	}
	if len(c.Pieces) > most { // what's left over goes with the last, so nothing is lost
		last := c.Pieces[most-1]
		for _, p := range c.Pieces[most:] {
			last.Ask += "\n\nAnd: " + p.Ask
		}
		c.Pieces = c.Pieces[:most]
	}
	for i, p := range c.Pieces {
		p.Title = shortLine(firstOf(strings.TrimSpace(p.Title), fmt.Sprintf("Piece %d", i+1)), 80)
	}
	return &c, true
}

// breaksOff is whether a reply ends in the middle: at its limit, or where its model began to go round in circles.
func breaksOff(m SessionMessage) bool { return m.Cut || strings.Contains(m.Note, circlesNote) }

// pieceFault is what a program can see is wrong with a piece without reading it, "" when it may stand.
func pieceFault(m SessionMessage) string {
	if strings.TrimSpace(m.Content) == "" {
		return "it came back empty"
	}
	if breaksOff(m) {
		return "it breaks off"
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

func (l *hydraLead) pieceWords(cut *hydraCut, p *hydraPiece, lately string) string {
	before := ""
	if lately != "" {
		before = lately + "\n"
	}
	if p.Ask == "" { // all of it, in its own words
		return before + l.goal
	}
	form := ""
	if f := strings.TrimSpace(cut.Form); f != "" {
		form = "\nEach of them looks like this, with your words for the …:\n" + f + "\n"
	}
	return fmt.Sprintf(`%sSeveral computers work on the request below, each on one piece. A program puts the pieces under one another.

The request:
%s

What every piece keeps to:
%s
%s
Your piece is number %d of %d, "%s":
%s

Write your piece alone, ready to stand between the others: no words to the person who asked, no word about pieces, nothing that belongs to another one. A letter or an email in it has its own greeting.`, before, l.goal, cut.Keep, form, p.n, len(cut.Pieces), p.Title, p.Ask)
}

// has is whether a title is one of the things that belong in a piece.
func (p *hydraPiece) has(title string) bool {
	return slices.ContainsFunc(p.Things, func(t string) bool { return alikeText(t) != "" && alikeText(t) == alikeText(title) })
}

// hydraSlips is what a program can say for sure about a piece: some of its things are there twice, aren't there, or are
// somebody else's, or it stops in the middle of a sentence. (On Dec 29 2026 two of eight texts for vacation apartments came
// twice.)
type hydraSlips struct {
	twice, gone, others []string
	open                string
	wrong               []string // what a pile's checks say of its answers (answered)
}

func (c *hydraCut) slips(p *hydraPiece, text string) []string { return c.look(p, text).say() }

func (s hydraSlips) say() (slips []string) {
	if len(s.twice) > 0 {
		slips = append(slips, fmt.Sprintf("More than once in it: %s.", andList(s.twice)))
	}
	if len(s.gone) > 0 {
		slips = append(slips, fmt.Sprintf("Not in it: %s.", andList(s.gone)))
	}
	if len(s.others) > 0 {
		slips = append(slips, fmt.Sprintf("In somebody else's piece, so it doesn't belong here: %s.", andList(s.others)))
	}
	if s.open != "" {
		slips = append(slips, fmt.Sprintf("It stops in the middle of a sentence: “%s”.", s.open))
	}
	return append(slips, s.wrong...)
}

func (c *hydraCut) look(p *hydraPiece, text string) (s hydraSlips) {
	at, all, titles := p.level(text), titlesIn(text), []string{}
	for _, t := range all {
		if t.level != at {
			continue
		}
		if slices.ContainsFunc(titles, func(o string) bool { return alikeText(o) == alikeText(t.words) }) {
			if !slices.Contains(s.twice, t.words) && p.has(t.words) { // "Ingredients" may stand in each of its recipes
				s.twice = append(s.twice, t.words)
			}
			continue
		}
		titles = append(titles, t.words)
	}
	if n := len(p.Things); len(titles) < n { // by other names is fine, as long as there are enough
		if gone := slices.DeleteFunc(slices.Clone(p.Things), func(t string) bool { return amongTitles(all, t) }); len(gone) < n { // where none is a title they may all be there without one
			s.gone = gone
		}
	}
	for _, o := range c.Pieces {
		for _, t := range o.Things {
			if o != p && !p.has(t) && slices.ContainsFunc(titles, func(x string) bool { return alikeText(t) != "" && alikeText(t) == alikeText(x) }) {
				s.others = append(s.others, t)
			}
		}
	}
	s.open = openEnd(text)
	if c.asked != nil {
		got := c.asked.answersIn(text)
		_, s.wrong = c.asked.faults(slices.Sorted(maps.Keys(got)), got, &ruleWatch{})
	}
	return s
}

// mends is whether what came back for a piece is that piece with less wrong in it: some answer with a word about it, or with
// only what was missing. A good part of it may go when something is to go, and next to nothing when only its end is missing.
func (c *hydraCut) mends(p *hydraPiece, was, now string) bool {
	old, all, long := c.look(p, was), titlesIn(now), saysHowMuch(was)
	least := 9 * long / 10
	switch {
	case len(old.twice)+len(old.others) > 0:
		least = long / 3
	case len(old.gone)+len(old.wrong) > 0:
		least = long / 2
	}
	if c.asked != nil { // and no letter may be missing that was there, unless it's another piece's
		there := c.asked.answersIn(now)
		for i, a := range c.asked.answersIn(was) { // nor may "(unchanged)" stand in its place
			if b, ok := there[i]; (!ok || len(old.twice) == 0 && 2*saysHowMuch(b.text) < saysHowMuch(a.text)) && !slices.ContainsFunc(c.Pieces, func(o *hydraPiece) bool {
				return o != p && slices.ContainsFunc(o.Things, func(t string) bool { return c.asked.titledFor(t) == i })
			}) {
				return false
			}
		}
	}
	return saysHowMuch(now) > least && len(c.slips(p, now)) < len(old.say()) && !slices.ContainsFunc(p.Things, func(t string) bool {
		return amongTitles(titlesIn(was), t) && !amongTitles(all, t)
	})
}

// saysHowMuch is how long a text is in our letters, whatever language it's in: a Chinese sign says as much as three of them, and a Russian letter as
// one, though it takes two bytes. The right letter in English may come for one in Russian.
func saysHowMuch(s string) (n int) {
	for _, r := range s {
		if n++; isWide(r) {
			n += 2
		}
	}
	return n
}

type hydraTitle struct {
	level int
	words string
}

// titlesIn is a text's titles, and its bold lines as if they were a level below (boldTitles).
func titlesIn(text string) (titles []hydraTitle) {
	eachLine(text, func(line string) string {
		if m := titleLine.FindStringSubmatch(line); m != nil {
			titles = append(titles, hydraTitle{len(m[1]), strings.Trim(m[2], "* ")})
		} else if m := boldLine.FindStringSubmatch(line); m != nil {
			titles = append(titles, hydraTitle{boldTitles, strings.TrimSpace(m[1])})
		}
		return line
	})
	return titles
}

// amongTitles is whether one of them names a thing, also in other words around it.
func amongTitles(titles []hydraTitle, thing string) bool {
	th := alikeText(thing)
	return th != "" && slices.ContainsFunc(titles, func(t hydraTitle) bool {
		x := alikeText(t.words)
		return x != "" && (containsWord(x, th) || containsWord(th, x)) // and "Question 1" isn't "Question 12"
	})
}

// level is where a piece's things stand among the titles of its text: most often on the highest level it has, but there may be
// a title over all of them.
func (p *hydraPiece) level(text string) (at int) {
	count := map[int]int{}
	for _, t := range titlesIn(text) {
		if p.has(t.words) {
			count[t.level]++
		}
	}
	for s := 1; s <= boldTitles; s++ {
		if count[s] > count[at] {
			at = s
		}
	}
	if at == 0 {
		return titleStyle(text)
	}
	return at
}

var (
	sentenceOver = regexp.MustCompile(`[.!?…]["'”’)\]*_]*\s+`)
	behindWords  = regexp.MustCompile(`[#@|]|https?:|www\.`)
)

// openEnd is the last words of a text that stops in the middle of a sentence, as far as a program can be sure of that, "" for
// any other: its last line goes on for a while behind a sentence that's over, and just stops. A title, a line of a poem, a
// thing in a list, a price and a #word at the end have no full stop either, and nothing is wrong with them.
func openEnd(text string) string {
	line := strings.TrimSpace(text[strings.LastIndex(text, "\n")+1:])
	over := sentenceOver.FindAllStringIndex(line, -1)
	if len(over) == 0 {
		return ""
	}
	at := over[len(over)-1]
	before, rest := line[:at[0]], strings.TrimLeft(line[at[1]:], "\"'“‘(*_")
	first, _ := utf8.DecodeRuneInString(rest)
	last, _ := utf8.DecodeLastRuneInString(rest)
	if !unicode.IsUpper(first) || !unicode.IsLetter(last) && last != ',' || len(strings.Fields(before)) < 5 || len(strings.Fields(rest)) < 5 || behindWords.MatchString(rest) {
		return "" // also "Sold in bags of approx. 300 grams" and "a word from Dr. Miller"
	}
	return lastWordsOf(rest)
}

// joinPieces is the pieces in their order, and the titles of those that aren't there.
func joinPieces(pieces []*hydraPiece) (text string, lost []string) {
	var there []*hydraPiece
	for _, p := range pieces {
		if p.text == "" {
			lost = append(lost, p.Title)
			continue
		}
		there = append(there, p)
	}
	return strings.Join(alikeTitles(there), "\n\n"), lost
}

var (
	titleLine = regexp.MustCompile(`^(#{1,6})\s+(\S.*)$`)
	boldLine  = regexp.MustCompile(`^\*\*([^*]{1,90}?):?\*\*:?$`)
)

// alikeTitles writes the titles of all pieces as most of them do. What a piece keeps to says how a title is written, and
// still one computer has "# Seeded rye" and the next "**Soda bread**" (seen on Dec 29 2026).
func alikeTitles(pieces []*hydraPiece) []string {
	out := make([]string, len(pieces))
	for i, p := range pieces {
		out[i] = p.text
	}
	if len(pieces) < 2 {
		return out
	}
	count, at := map[int]int{}, make([]int, len(pieces))
	for i, p := range pieces {
		if at[i] = p.level(p.text); at[i] > 0 {
			count[at[i]]++
		}
	}
	want := 0
	for s := 1; s <= boldTitles; s++ { // of two as common, the one with #
		if count[s] > count[want] {
			want = s
		}
	}
	if len(count) < 2 || want == boldTitles { // bold titles have no levels to put others into
		return out
	}
	for i, p := range out {
		switch s := at[i]; {
		case s == boldTitles:
			out[i] = eachLine(p, func(line string) string {
				if m := boldLine.FindStringSubmatch(line); m != nil && pieces[i].has(m[1]) {
					return strings.Repeat("#", want) + " " + strings.TrimSpace(m[1])
				}
				return line // what else is bold in it stays so: "Ingredients" is no recipe
			})
		case s > 0 && s != want:
			out[i] = eachLine(p, func(line string) string {
				if m := titleLine.FindStringSubmatch(line); m != nil {
					return strings.Repeat("#", clampInt(len(m[1])+want-s, 1, 6)) + " " + m[2]
				}
				return line
			})
		}
	}
	return out
}

const boldTitles = 7 // as if they were a level below the six of #

// titleStyle is the highest level of a text's titles, boldTitles when it has only bold lines, 0 without any.
func titleStyle(text string) (top int) {
	bolds := 0
	eachLine(text, func(line string) string {
		if m := titleLine.FindStringSubmatch(line); m != nil && (top == 0 || len(m[1]) < top) {
			top = len(m[1])
		} else if boldLine.MatchString(line) {
			bolds++
		}
		return line
	})
	if top == 0 && bolds > 0 {
		return boldTitles
	}
	return top
}

// eachLine is a text with each of its lines gone over that isn't code.
func eachLine(text string, change func(line string) string) string {
	lines, code := strings.Split(text, "\n"), false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			code = !code
		} else if !code {
			lines[i] = change(line)
		}
	}
	return strings.Join(lines, "\n")
}
