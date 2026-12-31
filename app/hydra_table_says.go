package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The few sentences over a table from the web (hydra_table.go): what it shows. A program counts what can be counted (the
// largest, the earliest, how many of each), a model writes from that and from the rows alone, and names the lines each
// sentence rests on. The program holds every figure and every name against those lines; what doesn't hold goes back once,
// and is left out if it still doesn't.

const tableSaysWords = `Somebody asked for a table:
<<<
%s
>>>
It's done. A program counted this in it:
%s

And these are its rows:
%s

Write two to four short sentences for the person who asked: what the table shows. Each on a line of its own, and at its end in brackets the numbers of the lines it rests on, like [%d] or [1, %d]. Every figure and every name in a sentence has to stand in those lines, and what is the largest, the most, all or only has to come from the counted ones. No heading, no advice, nothing about what's missing in it or how it was made. In the language of the request, and each only once.

` + tableSaysForm

// tableSaysForm: some models think aloud before they write, whatever they're told, so the sentences have a place of their own.
const tableSaysForm = `If you have to think about it first, do so in a few words. Then write a line with only SENTENCES: in it, your sentences under it, and under them a line with only END.`

const tableSaysBack = `A program held your sentences against the lines. These don't hold:
%s
Write these again so that they hold, one a line, each with the lines it rests on in brackets at its end. Leave out what the lines don't bear out, and write each only once.

` + tableSaysForm

// tableFacts is what a program can say of any table.
func (r *tableRun) tableFacts(in []*tableThing) (facts []string) {
	facts = append(facts, "The table has "+countOf(len(in), "row", "rows")+".")
	for k, c := range r.p.Columns {
		var have []*tableThing
		for _, t := range in {
			if !t.cells[k].empty() {
				have = append(have, t)
			}
		}
		if len(have) < 2 {
			continue
		}
		unit := ""
		if c.Unit != "" {
			unit = " " + c.Unit
		}
		switch c.Kind {
		case tableNumber, tableYear, tableDate:
			slices.SortStableFunc(have, func(a, b *tableThing) int {
				if c.Kind != tableDate {
					return cmp.Compare(a.cells[k].Num, b.cells[k].Num)
				}
				return strings.Compare(a.cells[k].Value, b.cells[k].Value)
			})
			least, most := "smallest", "largest"
			if c.Kind != tableNumber {
				least, most = "earliest", "latest"
			}
			alike := func(i int) string { // everybody who shares it
				var who []string
				for _, t := range have {
					if t.cells[k].Value == have[i].cells[k].Value {
						who = append(who, t.name)
					}
				}
				if len(who) > 4 {
					who = append(who[:4], fmt.Sprintf("%d others", len(who)-4))
				}
				return have[i].cells[k].Value + unit + " (" + andList(who) + ")"
			}
			if r.ofDifferent(k, in) {
				facts = append(facts, fmt.Sprintf("%s: %d of %d rows have one. They're results of different tests, so none of them is the largest or the smallest, and they have no average.", c.Name, len(have), len(in)))
				continue
			}
			s := fmt.Sprintf("%s: the %s is %s, the %s is %s", c.Name, least, alike(0), most, alike(len(have)-1))
			if c.Kind == tableNumber && len(have) > 4 {
				s += fmt.Sprintf("; half of them have %s%s or less", have[(len(have)-1)/2].cells[k].Value, unit)
			}
			facts = append(facts, s+fmt.Sprintf(". %d of %d rows say it.", len(have), len(in)))
		case tableYesNo, tableOne, tableWords:
			n, order := map[string]int{}, []string{}
			for _, t := range have {
				v := t.cells[k].Value
				if n[v]++; n[v] == 1 {
					order = append(order, v)
				}
			}
			slices.SortStableFunc(order, func(a, b string) int { return n[b] - n[a] })
			if n[order[0]] < 2 || len(order) > 2*len(have)/3+1 {
				continue
			}
			var s []string
			for _, v := range order[:min(len(order), 5)] {
				s = append(s, fmt.Sprintf("%s in %s", v, countOf(n[v], "row", "rows")))
			}
			facts = append(facts, fmt.Sprintf("%s: %s. %d of %d rows say it.", c.Name, strings.Join(s, ", "), len(have), len(in)))
		}
	}
	return facts
}

func (r *tableRun) factRow(t *tableThing) string {
	s := []string{t.name}
	for k, c := range t.cells {
		if !c.empty() && r.p.Columns[k].Kind != tableQuote {
			x := r.p.Columns[k].Name + ": " + c.Value
			if u := r.p.Columns[k].Unit; u != "" {
				x += " " + u
			}
			if c.More != "" {
				x += " (" + c.More + ")"
			}
			s = append(s, x)
		}
	}
	return strings.Join(s, " | ")
}

var (
	saysHereRe = regexp.MustCompile(`(?im)^\W*SENTENCES(?:\W*$|[*_ ]*:[*_ ]*)`)
	saysEndRe  = regexp.MustCompile(`(?m)^\W*END\W*$`)
	saysToRe   = regexp.MustCompile(`\]\s*(?:[–—,;&、，-]|and|or|und|sowie|oder|et|ou|y|o|e|en|of|i|oraz|och|og|と|和|及)\s*\[`) // [1, 3]–[14], and "[3] and [8]"
	saysFromRe = regexp.MustCompile(`\[[\d\s,;&]*\d\s*[–—-]\s*\d[\d\s,;&–—-]*\]`)                                           // [1, 3–14]
	refsRe     = regexp.MustCompile(`\s*\[\s*(\d{1,3}(?:\s*[,;&]\s*\d{1,3})*)\s*\]`)
	countedRe  = regexp.MustCompile(`(?i)\b(?:most|least|largest|biggest|smallest|highest|lowest|longest|shortest|heaviest|lightest|newest|oldest|latest|earliest|cheapest|fewest|majority|average|all|none|only|every|half)\b`)
)

// saidSentences is what somebody wrote sentence by sentence, each with the lines it names at its end, also where they stand in
// one paragraph: a wrong one mustn't take the others with it. Without their own place they count only when somebody began with
// one: else it's what a model thought about them, "So superlatives need to come from [2]".
func saidSentences(text string) (all []string) {
	text = saysFromRe.ReplaceAllStringFunc(saysToRe.ReplaceAllString(strings.ReplaceAll(text, "**", ""), ", "), func(refs string) string {
		return strings.NewReplacer("–", ", ", "—", ", ", "-", ", ").Replace(refs)
	})
	here := saysHereRe.FindAllStringIndex(text, -1)
	if len(here) > 0 {
		text = text[here[len(here)-1][1]:]
	}
	if at := saysEndRe.FindStringIndex(text); at != nil {
		text = text[:at[0]]
	}
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(strings.ReplaceAll(nameMarkRe.ReplaceAllString(l, ""), "**", ""))
		from := 0
		put := func(to int) {
			if s := strings.TrimSpace(l[from:to]); len(strings.Fields(refsRe.ReplaceAllString(s, ""))) >= 4 || len(easternRunRe.FindAllString(s, -1)) >= 6 { // else it's only a name
				all = append(all, s)
			}
			from = to
		}
		for _, m := range refsRe.FindAllStringIndex(l, -1) {
			end := m[1] + len(l[m[1]:]) - len(strings.TrimLeft(l[m[1]:], ".!?。！？"))
			if next, _ := utf8.DecodeRuneInString(strings.TrimLeft(l[end:], " ")); end == len(l) || !unicode.IsLower(next) && !unicode.IsPunct(next) {
				put(end)
			}
		}
		put(len(l))
	}
	if len(here) == 0 && len(all) > 0 && !refsLast(all[0]) {
		return nil
	}
	return all[:min(len(all), 6)]
}

// hangsRe is a sentence that hangs in the air once its lines are taken out of it: "The largest has to come from [2]."
var hangsRe = regexp.MustCompile(`(?:\b(?:from|on|in|against|see|and|with|of|by|to|at|as|or|the|von|und|de|et|con|y)|\b(?:[Ss]ee|[Ii]n|[Oo]n|[Ff]rom|by|with|against|counted|[Cc]heck)(?: the)? lines?|\b(?:[Ii]n|[Aa]us|[Ss]iehe|[Ll]aut|den|der) Zeilen?|\b(?:à la|aux|[Vv]oir|[Vv]oir la|[Ss]elon la) lignes?|\b(?:en las?|[Vv]er) líneas?|\b(?:alla|alle|nella|nelle|[Vv]edi) righ[ae]|[,(])[\s.!?)]*$`)

// aloudRe is somebody who thinks about what to write: "The user wants the size", "I need to say".
var aloudRe = regexp.MustCompile(`\bI(?:['’](?:ll|m|ve|d)| (?:need|have|can|will|should|must|could|want|think|only|also|am|see|use|mention))\b|\b[Ll]et me\b|\b[Tt]he user\b|\b(?:first|second|third|next|last|my|these|this) sentences?\b|\bcounted lines?\b`)

// spacesHeld is a sentence with the plain spaces in its figures made ones that don't break, as French has them: "1 366,2 km²" is no 1.
func spacesHeld(s string) string {
	for {
		now := spacedRe.ReplaceAllString(s, "$1\u202f$2")
		if now == s {
			return s
		}
		s = now
	}
}

// easternRunRe is a sign of a language that has no spaces between its words.
var easternRunRe = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}]`)

var spacedRe = regexp.MustCompile(`(\d) (\d{3})\b`)

// speaksOf is whether a sentence has anything of the table in it: a figure, a row, a column, or a word for what its things are.
func (r *tableRun) speaksOf(s string, in []*tableThing) bool {
	words := nameTokens(s)
	return hasDigit(s) || slices.ContainsFunc(words, func(w string) bool { return countNames[w] > 1 || r.p.kind[w] }) || slices.ContainsFunc(in, func(t *tableThing) bool {
		return t.named(s) || slices.ContainsFunc(t.cells, func(c tableCell) bool { return len(c.Value) > 3 && wordsStand(s, c.Value) }) // "Most of them are in Norland"
	}) ||
		slices.ContainsFunc(r.p.Columns, func(c *tableColumn) bool { return c.about(s) })
}

// refsLast is whether a sentence names its lines where it was asked to, at its end: "[2]: Population stats" is none.
func refsLast(s string) bool {
	at := refsRe.FindAllStringIndex(s, -1)
	return len(at) > 0 && at[0][0] > 0 && strings.Trim(s[at[len(at)-1][1]:], " .!?…\"”“»)。！？」）") == ""
}

// holdsSentence is what's wrong with a sentence, "" when each of its figures and names stands in the lines it names, or in
// the rows of the things it speaks of (own).
func holdsSentence(s string, lines []string, facts int, message string, own ...string) string {
	var on []int
	for _, m := range refsRe.FindAllStringSubmatch(s, -1) {
		for _, k := range figureRe.FindAllString(m[1], -1) {
			n, _ := strconv.Atoi(k)
			if n < 1 || n > len(lines) {
				return fmt.Sprintf("there is no line %d", n)
			}
			on = append(on, n)
		}
	}
	if len(on) == 0 {
		return "it names no line"
	}
	if !refsLast(s) {
		return "the lines it rests on don't stand at its end"
	}
	if t := refsRe.ReplaceAllString(s, ""); hangsRe.MatchString(t) || aloudRe.MatchString(t) {
		return "it speaks of the lines, not of the table"
	}
	s = refsRe.ReplaceAllString(s, "")
	from := append([]string{lines[0]}, own...) // how many rows there are everybody may say
	for _, n := range on {
		from = append(from, lines[n-1])
	}
	src := strings.Join(from, "\n")
	have := figuresOf(src, tableUnit{}, pointForm)
	for _, a := range amountsOf(s, tableUnit{}) {
		if !a.among(have) {
			return a.text + " isn't in " + lineNames(on)
		}
	}
	for _, w := range strings.Fields(plainWords(s)) { // "Three parks": counted by nobody
		if n := countNames[w]; n > 1 && n < 100 && !slices.ContainsFunc(have, func(b tableAmount) bool { return b.full() == float64(n) }) {
			return fmt.Sprintf("%q isn't in %s", w, lineNames(on))
		}
	}
	for _, w := range strangeNames(easternRunRe.ReplaceAllString(s, " "), src+"\n"+message) {
		return fmt.Sprintf("%q isn't in %s", w, lineNames(on))
	}
	if w := countedRe.FindString(s); w != "" && slices.Min(on) > facts {
		return fmt.Sprintf("%q needs one of the counted lines, 1 to %d", w, facts)
	}
	return ""
}

// saidAgain is whether a sentence only says once more what one before it did: two figures or more, and none of its own.
func saidAgain(s string, before []string) bool {
	mine := amountsOf(s, tableUnit{})
	return slices.ContainsFunc(before, func(b string) bool {
		theirs := amountsOf(b, tableUnit{})
		return b == sentence(s) || len(mine) > 1 && !slices.ContainsFunc(mine, func(a tableAmount) bool { return !a.among(theirs) })
	})
}

// ofDifferent is whether a column's figures may each be of another test: the column beside it says of which, or nothing does.
func (r *tableRun) ofDifferent(k int, in []*tableThing) bool {
	c := r.p.Columns[k]
	if c.Kind != tableNumber || len(c.tests) > 0 || !barelyScoreRe.MatchString(c.Name) && !(scoreUnitRe.MatchString(c.Unit) && r.p.tested(c)) {
		return false
	}
	for i, o := range r.p.Columns {
		if o.Kind == tableNumber || !whichTestRe.MatchString(o.Name) {
			continue
		}
		of, first := map[string]bool{}, true
		for _, t := range in {
			if !t.cells[k].empty() {
				of[squashed(t.cells[i].Value)] = true // one that isn't named may be any
				first = false
			}
		}
		return !first && (len(of) > 1 || of[""])
	}
	return barelyScoreRe.MatchString(c.Name) && !namesOne(c.Counts)
}

// setsApart is a word for one that comes first, last or between among figures.
var setsApart = regexp.MustCompile(`(?i)\b(?:between|from|range[sd]?|zwischen|von|reich\w*|entre|de|höchste\w*|niedrigste\w*|größte\w*|kleinste\w*|beste\w*|im Schnitt|durchschnittlich\w*|plus (?:haut|bas|grand|petit)|moyenne|más (?:alto|bajo)|promedio|mean|median|best|worst|top|leads?|ahead|beats?|outperforms?|higher|lower|better|worse)\b`)

// mixesUp is the column whose figures a sentence sets in order though each of them is of another test, "" for none.
func (r *tableRun) mixesUp(s string, in []*tableThing) string {
	if s = refsRe.ReplaceAllString(s, ""); !countedRe.MatchString(s) && !setsApart.MatchString(s) {
		return ""
	}
	var there []tableAmount
	for _, a := range amountsOf(s, tableUnit{}) {
		if a.full() != float64(len(in)) {
			there = append(there, a)
		}
	}
	for k, c := range r.p.Columns {
		if !r.ofDifferent(k, in) {
			continue
		}
		if slices.ContainsFunc(in, func(t *tableThing) bool {
			return !t.cells[k].empty() && slices.ContainsFunc(there, func(a tableAmount) bool { return a.among([]tableAmount{{n: t.cells[k].Num, times: 1, digits: 9}}) })
		}) {
			return c.Name
		}
	}
	return ""
}

// among is whether a sentence's figure is one of those, in whatever form it's written: 4.410 in a German one is 4,410.
func (a tableAmount) among(have []tableAmount) bool {
	return slices.ContainsFunc(a.reads(), func(a tableAmount) bool {
		return slices.ContainsFunc(have, func(b tableAmount) bool { return math.Abs(a.full()-b.full()) <= max(a.off(), b.off()) })
	})
}

func lineNames(on []int) string {
	var s []string
	for _, n := range on {
		s = append(s, strconv.Itoa(n))
	}
	if len(s) == 1 {
		return "line " + s[0]
	}
	return "lines " + andList(s)
}

// ownFigures is the thing a sentence names without any of its own values, though it has figures: "Zion and Elk Canyon share
// the year 1919", when only one of them does.
func (r *tableRun) ownFigures(s string, in []*tableThing) string {
	s = refsRe.ReplaceAllString(s, "")
	var there []tableAmount
	for _, a := range amountsOf(s, tableUnit{}) {
		if a.full() != float64(len(in)) {
			there = append(there, a)
		}
	}
	if len(there) == 0 {
		return ""
	}
	for _, t := range in {
		if !t.named(s) {
			continue
		}
		own := slices.ContainsFunc(t.cells, func(c tableCell) bool {
			if c.empty() {
				return false
			}
			for _, a := range figuresOf(c.Value, tableUnit{}, pointForm) {
				if slices.ContainsFunc(there, func(b tableAmount) bool { return b.among([]tableAmount{a}) }) {
					return true
				}
			}
			return len(c.Value) > 3 && !hasDigit(c.Value) && strings.Contains(squashed(s), squashed(c.Value))
		})
		if !own {
			return t.name
		}
	}
	return ""
}

// says has a model write the sentences. None: nobody wrote any that hold.
func (r *tableRun) says(in []*tableThing) []string {
	facts := r.tableFacts(in)
	lines := slices.Clone(facts)
	for _, t := range r.sorted(in)[:min(len(in), 60)] {
		lines = append(lines, r.factRow(t))
	}
	var counted, rows strings.Builder
	for i, l := range lines {
		if i < len(facts) {
			fmt.Fprintf(&counted, "[%d] %s\n", i+1, l)
		} else {
			fmt.Fprintf(&rows, "[%d] %s\n", i+1, l)
		}
	}
	best := r.l.planners()
	if len(best) == 0 {
		return nil
	}
	job := hydraJob[[]string]{Key: "says", Fit: func(on hydraLane) bool { return 10*on.params >= 7*best[0].params }}
	job.Do = func(ctx context.Context, on hydraLane) ([]string, error) {
		q := hydraPrompt{Phase: "page", Title: "What the table shows", Doing: "writing", Notes: true, Tokens: 900, Words: fmt.Sprintf(tableSaysWords, truncate(r.p.message, 1500), strings.TrimSpace(counted.String()), strings.TrimSpace(rows.String()), len(facts), min(len(facts)+1, len(lines)))}
		said, err := r.ask(ctx, on, q)
		if err != nil {
			return nil, err
		}
		all := saidSentences(said.Text)
		if len(all) == 0 { // it only thought about them
			q.Chat, q.Words = said.Chat, "None of your sentences could be found. Write them now, and nothing else. "+tableSaysForm
			if said, err = r.ask(ctx, on, q); err != nil {
				return nil, err
			}
			if all = saidSentences(said.Text); len(all) == 0 {
				return nil, errors.New("it wrote nothing")
			}
		}
		holds := func(s string) string {
			var own []string
			for _, t := range in {
				if t.named(refsRe.ReplaceAllString(s, "")) {
					own = append(own, r.factRow(t))
				}
			}
			if why := holdsSentence(s, lines, len(facts), r.p.message, own...); why != "" {
				return why
			}
			if t := r.ownFigures(s, in); t != "" {
				return "it names " + t + ", and none of the figures in it is its own"
			}
			if c := r.mixesUp(s, in); c != "" {
				return "the figures under " + c + " are results of different tests, so none of them comes first or last, and they have no average"
			}
			if !r.speaksOf(refsRe.ReplaceAllString(s, ""), in) {
				return "it says nothing of the table"
			}
			return ""
		}
		wrong := func(s string) string {
			why := holds(s)
			if t := spacesHeld(s); why != "" && t != s && holds(t) == "" {
				return ""
			}
			return why
		}
		var bad []string
		good := slices.DeleteFunc(slices.Clone(all), func(s string) bool {
			why := wrong(s)
			if why != "" {
				bad = append(bad, fmt.Sprintf("%d. %q: %s.", len(bad)+1, shortLine(s, 200), why))
			}
			return why != ""
		})
		if len(good) < 2 && len(bad) > 0 { // else those that hold are enough
			r.count("sentences sent back", len(bad))
			q.Chat, q.Words = said.Chat, fmt.Sprintf(tableSaysBack, strings.Join(bad, "\n"))
			again, err := r.ask(ctx, on, q)
			if err != nil && ctx.Err() != nil {
				return nil, err
			}
			for _, l := range saidSentences(again.Text) {
				if wrong(l) == "" {
					good = append(good, l)
				}
			}
		}
		all = good
		var out []string
		for _, s := range all {
			if s = strings.TrimSpace(refsRe.ReplaceAllString(s, "")); s != "" && !saidAgain(s, out) {
				if s = strings.ReplaceAll(s, " .", "."); strings.HasSuffix(s, "。") {
					out = append(out, s)
					continue
				}
				out = append(out, sentence(s))
			}
		}
		return out[:min(len(out), 4)], nil
	}
	return tableShare(r.l, hydraPool{Until: time.Now().Add(tableSaysTime), Tries: 2}, []hydraJob[[]string]{job})["says"]
}

// tableSaysTime is how long the last few sentences may take.
const tableSaysTime = 100 * time.Second
