package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
)

// Hydra's way with several texts that need nothing from each other (hydra_way.go), like ten product texts or a quiz with
// fifty questions. The chat's own model cuts the message into pieces and says what all of them keep to; whoever is free
// takes the next (hydra_share.go); a program puts them under one another. Nobody writes all of it out again: that was what
// made a long task slow.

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
	Title string `json:"title"`
	Ask   string `json:"ask"`

	n    int // its place in the result
	text string
}

type hydraCut struct {
	Title  string        `json:"title"`
	How    string        `json:"how"`
	Keep   string        `json:"keep"`    // what every piece keeps to
	Form   string        `json:"pattern"` // and how one of its things looks, "" where there's nothing to say
	Pieces []*hydraPiece `json:"pieces"`
}

func (l *hydraLead) inPieces() hydraEnd {
	cut, err := l.cutUp()
	if err != nil {
		return hydraEnd{Why: "It couldn't be cut into pieces: " + err.Error()}
	}
	l.phase("pieces", len(cut.Pieces), cut.How)
	var jobs []hydraJob[string]
	for _, p := range cut.Pieces {
		jobs = append(jobs, hydraJob[string]{Key: p.key(), Do: func(ctx context.Context, on hydraLane) (string, error) {
			said, err := l.send(ctx, on, hydraPrompt{Phase: "pieces", Title: p.Title, Doing: "writing", Words: l.pieceWords(cut, p)})
			if why := pieceFault(said.Msg); err == nil && why != "" {
				err = errors.New(why)
			}
			return said.Text, err
		}})
	}
	got := hydraShare(l, hydraPool{}, jobs)
	for _, p := range cut.Pieces {
		p.text = got[p.key()]
	}
	text, lost := joinPieces(cut.Pieces)
	switch {
	case text == "":
		return hydraEnd{Why: "None of the pieces came back."}
	case len(lost) > 0:
		return hydraEnd{Text: text, Says: "Not there: " + andList(lost) + "."}
	}
	if !l.stopped() {
		l.phase("join", 0, "")
	}
	return hydraEnd{Text: text}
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
{"title": "the whole of it in two to five words", "how": "one plain sentence on how it's cut", "keep": "what every piece keeps to", "pattern": "how one of them looks", "pieces": [{"title": "a few words", "ask": "what this piece is, in full"}]}
%s
The request:
%s`

func (l *hydraLead) cutUp() (*hydraCut, error) {
	l.phase("cut", 1, "")
	on, ok := l.best()
	if !ok {
		return nil, errors.New("no computer is there for it")
	}
	before := ""
	if l.before != "" {
		before = "\n" + l.before
	}
	most := clampInt(3*len(l.lanes()), 6, hydraPiecesMost)
	q := hydraPrompt{Phase: "cut", Title: "How to cut it", Doing: "thinking", Words: fmt.Sprintf(hydraCutWords, most, before, l.goal)}
	said, err := l.send(l.ctx, on, q)
	cut, ok := readCut(said.Text, most)
	if err == nil && !ok {
		q.Chat, q.Words = said.Chat, "That can't be read. Answer with the JSON alone, in the form I gave."
		said, err = l.send(l.ctx, on, q)
		cut, ok = readCut(said.Text, most)
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		log.Printf("hydra: %s gave no pieces that can be read, so one computer does all of it", on.model)
		cut = &hydraCut{How: "One computer does all of it.", Pieces: []*hydraPiece{{Title: titleFrom(l.goal)}}}
	}
	for i, p := range cut.Pieces {
		p.n = i + 1
	}
	l.says(said.Chat, countOf(len(cut.Pieces), "piece", "pieces"))
	l.named(cut.Title)
	return cut, nil
}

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

// pieceFault is what a program can see is wrong with a piece without reading it, "" when it may stand.
func pieceFault(m SessionMessage) string {
	if strings.TrimSpace(m.Content) == "" {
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

func (l *hydraLead) pieceWords(cut *hydraCut, p *hydraPiece) string {
	before := ""
	if l.before != "" {
		before = l.before + "\n"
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

Write your piece alone, ready to stand between the others: no greeting, no word about pieces, nothing that belongs to another one.`, before, l.goal, cut.Keep, form, p.n, len(cut.Pieces), p.Title, p.Ask)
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
	return strings.Join(alikeTitles(out), "\n\n"), lost
}

var (
	titleLine = regexp.MustCompile(`^(#{1,6})\s+(\S.*)$`)
	boldLine  = regexp.MustCompile(`^\*\*([^*]{1,90}?):?\*\*:?$`)
)

// alikeTitles writes the titles of all pieces as most of them do. What a piece keeps to says how a title is written, and
// still one computer has "# Seeded rye" and the next "**Soda bread**" (seen on Dec 29 2026).
func alikeTitles(pieces []string) []string {
	if len(pieces) < 2 {
		return pieces
	}
	const bold = 7 // as if it were a level below the six of #
	style := func(text string) int {
		top, bolds := 0, 0
		eachLine(text, func(line string) string {
			if m := titleLine.FindStringSubmatch(line); m != nil && (top == 0 || len(m[1]) < top) {
				top = len(m[1])
			} else if boldLine.MatchString(line) {
				bolds++
			}
			return line
		})
		if top == 0 && bolds > 0 {
			return bold
		}
		return top
	}
	count := map[int]int{}
	for _, p := range pieces {
		if s := style(p); s > 0 {
			count[s]++
		}
	}
	want := 0
	for s := 1; s <= bold; s++ { // of two as common, the one with #
		if count[s] > count[want] {
			want = s
		}
	}
	if len(count) < 2 || want == bold { // bold titles have no levels to put others into
		return pieces
	}
	out := slices.Clone(pieces)
	for i, p := range out {
		switch s := style(p); {
		case s == bold:
			out[i] = eachLine(p, func(line string) string {
				if m := boldLine.FindStringSubmatch(line); m != nil {
					return strings.Repeat("#", want) + " " + strings.TrimSpace(m[1])
				}
				return line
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
