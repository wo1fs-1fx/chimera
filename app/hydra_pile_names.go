package main

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What each of a pile's things is called (hydra_pile.go). Whoever writes an answer puts that in front of it, a program finds by
// it whose answer it is, and the person reads it in the result: so it's one and the same, and it's what the person calls the
// thing wherever they do. Until Dec 29 2026 a thing whose list had a number missing went by its place: in a table with the
// customers 1, 2, 4 and 5 the letter to number 5 came back as "Customer 4", and a model that went by the table's own number had
// its answer filed under the next customer.
//
// So: the person's own number, whatever is missing and in whatever order; that number with a letter where it's there twice,
// "20a" and "20b"; a code of their own, "A-17" or "007"; under headings where the numbers begin again, "Mains 3"; and only for
// things that have nothing of the kind their place in the list.

// label is how a thing is told from the others.
func (p *pile) label(i int) string {
	return firstOf(p.things[i].id, strconv.Itoa(p.things[i].n))
}

// call is how a thing is spoken of: "Mail 17", "Customer A-17", "Mains 3".
func (p *pile) call(i int) string {
	if th := p.things[i]; th.under != "" && strings.HasPrefix(th.id, th.under) {
		return th.id
	}
	return upperFirst(p.one) + " " + p.label(i)
}

// here and callHere are the same under its heading, where that needn't be said again: "3", "Dish 3".
func (p *pile) here(i int) string {
	if th := p.things[i]; th.under != "" && th.own != "" {
		return th.own
	}
	return p.label(i)
}

func (p *pile) callHere(i int) string { return upperFirst(p.one) + " " + p.here(i) }

// heads is how a thing's answer is headed: "Customer 4711: Mia Berg", in a list "4711, Mia Berg", or its name alone where that
// says all. What stands in brackets behind its number goes into a heading only: in a table "Claim 3" says more than "Dec 14, 2026".
func (p *pile) heads(i int, listed bool) string {
	th := p.things[i]
	switch {
	case th.name == "" && th.by != "" && !listed:
		return p.callHere(i) + ": " + th.by
	case th.name == "":
		return p.callHere(i)
	case th.own == "" || p.byPlace || containsWord(alikeText(th.name), alikeText(th.own)):
		return th.name
	case listed:
		return p.here(i) + ", " + th.name
	}
	return p.callHere(i) + ": " + th.name
}

// names is how several things are spoken of: "17 to 24", "3, 5 and 9", "Mains 1 to 4".
func (p *pile) names(things []int) string {
	var said []string
	for at := 0; at < len(things); {
		end := at + 1
		for end < len(things) && p.follows(things[end-1], things[end]) {
			end++
		}
		switch run := things[at:end]; {
		case len(run) > 2 && p.things[run[0]].under != "":
			said = append(said, p.label(run[0])+" to "+strconv.Itoa(p.things[run[len(run)-1]].n))
		case len(run) > 2 && (at > 0 || end < len(things)) && len(things) <= 12: // "3, 4, 5 and 9" is as short
			for _, i := range run {
				said = append(said, p.label(i))
			}
		case len(run) > 2:
			said = append(said, p.label(run[0])+" to "+p.label(run[len(run)-1]))
		default:
			for _, i := range run {
				said = append(said, p.label(i))
			}
		}
		at = end
	}
	return andList(said)
}

// follows is whether a thing's number is the next one after another's, under the same heading.
func (p *pile) follows(i, next int) bool {
	a, b := p.things[i], p.things[next]
	return a.n+1 == b.n && a.under == b.under && (a.id == "") == (b.id == "") && (a.id == "" || a.under != "" && a.own != "")
}

// fewNames is names, cut short where they're many.
func (p *pile) fewNames(things []int) string {
	if s := p.names(things); strings.Count(s, ",") < 12 {
		return s
	}
	return fmt.Sprintf("%s and %d more", strings.ReplaceAll(p.names(things[:11]), " and ", ", "), len(things)-11)
}

// which is how things are spoken of to the person. Where the numbers are only places in a list that has none, it's by what they
// are, "Turku" and not "5", or by how they begin.
func (p *pile) which(things []int) string {
	if !p.byPlace {
		return p.fewNames(things)
	}
	var said []string
	for _, i := range things[:min(len(things), 8)] {
		th := p.things[i]
		name := strings.TrimSpace(strings.TrimLeft(th.name, "-*•# "))
		if name == "" || utf8.RuneCountInString(name) > 40 {
			line, _, _ := strings.Cut(strings.TrimSpace(strings.Trim(th.text, "|")), "\n")
			name = "“" + shortLine(strings.TrimSpace(line), 40) + "”"
		}
		said = append(said, name)
	}
	if more := len(things) - len(said); more > 0 {
		return fmt.Sprintf("%s and %d more", strings.Join(said, ", "), more)
	}
	return andList(said)
}

// ---------- the person's own numbers and codes ----------

var (
	// ownIDRe is a number or a code as people give their things: 4711, #1230, A-17, 007, INV/2026/14. It has a digit in it.
	ownIDRe = regexp.MustCompile(`^#?[\p{L}\p{N}][\p{L}\p{N}._/-]{0,23}$`)
	// idHeadRe is what a column or a field with such numbers is called.
	idHeadRe    = regexp.MustCompile(`(?i)^(?:#|(?:[\p{L}]+[ ._-]?)?(?:id|no|nr|num|number|nummer|numero|número|numéro|key|sku|code|ref|reference|isbn|ean|uuid)\.?)$`)
	titleHeadRe = regexp.MustCompile(`(?i)\b(?:name|title|subject|titel|betreff|nom|titre|sujet|nombre|título|asunto)\b`)
	// amountHeadRe is what a column is called whose numbers are no names: how many, how much, how old, or how to reach somebody.
	amountHeadRe = regexp.MustCompile(`(?i)(?:phone|\btel|mobile|\bfax|\bzip|postal|postcode|\bplz|telefon|handy)|\b(?:qty|quantity|amount|pieces?|pcs|count|price|total|sum|cost|stock|age|size|weight|score|points|rating|stars|rank|menge|anzahl|preis|betrag|summe|stück|alter|größe|gewicht|percent|%)`)
)

// ownID is a cell or a value as a thing's own number or code, "" when it's neither.
func ownID(s string) string {
	s = strings.TrimRight(strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "*_`")), ".:)")
	if !ownIDRe.MatchString(s) || !strings.ContainsFunc(s, unicode.IsDigit) {
		return ""
	}
	return strings.TrimPrefix(s, "#")
}

// ownInt is a number as people write one, with nothing before it and no zeros: 17, and not 017.
func ownInt(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0 && len(s) <= 9 && strconv.Itoa(n) == s
}

// idColumn is which column of some rows says which is which: one that's called so, else the first. Nearly all have to have
// something of their own in it. -1: none does.
func idColumn(head []string, rows [][]string) int {
	fits := func(c int) bool {
		seen, there := map[string]bool{}, 0
		for _, r := range rows {
			if c < len(r) && ownID(r[c]) != "" {
				seen[ownID(r[c])] = true
				there++
			}
		}
		return len(rows) > 0 && 10*there >= 9*len(rows) && 10*len(seen) >= 8*there
	}
	for c, h := range head {
		if idHeadRe.MatchString(strings.Trim(h, "*_` ")) && !amountHeadRe.MatchString(h) && fits(c) {
			return c
		}
	}
	if fits(0) && (len(head) == 0 || !amountHeadRe.MatchString(head[0])) {
		return 0
	}
	return -1
}

// leadID is the code or the longer number that a line begins with, "A-17: It broke." or "4711 Mia Berg", "" for none. "3 eggs"
// and "250 g butter" begin with how many.
func leadID(line string) string {
	word, rest, _ := strings.Cut(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "-*•·▪◦‣–—+>#|[(")), " ")
	word = strings.TrimRight(word, ":.,;)]|*")
	id := ownID(word)
	if n, err := strconv.Atoi(id); id == "" || err == nil && (n < 100 && !strings.HasPrefix(id, "0") || muchRe.MatchString(rest)) {
		return ""
	}
	return id
}

var muchRe = regexp.MustCompile(`(?i)^(?:[mck]?g|[mcd]?l|[mck]?m|mm|km|m²|sqm|oz|lbs?|pounds?|cups?|x|×|€|\$|£|%|euros?|dollars?|pieces?|pcs|words?|pages?|hours?|minutes?|days?|years?|people|persons?)\b|^[€$£%×²]`)

// leadIDs is what each thing begins with, when all do and no two the same.
func (p *pile) leadIDs() []string {
	ids, seen := make([]string, len(p.things)), map[string]bool{}
	for k, th := range p.things {
		line, _, _ := strings.Cut(th.text, "\n")
		if ids[k] = leadID(line); ids[k] == "" || seen[ids[k]] {
			return nil
		}
		seen[ids[k]] = true
	}
	return ids
}

// titleColumn is which column has a name for each row beside its number, -1 when none has: a word or a few in every one, in the
// first column that's called a name or a title, else in the first that can be one.
func titleColumn(head []string, rows [][]string, id int) int {
	fits := func(c int) bool {
		return !slices.ContainsFunc(rows, func(r []string) bool {
			return c >= len(r) || !strings.ContainsFunc(r[c], unicode.IsLetter) || utf8.RuneCountInString(r[c]) > 40 || len(strings.Fields(r[c])) > 4 || strings.ContainsAny(strings.TrimRight(r[c], "."), "!?<") // a sentence is no name
		})
	}
	for c, h := range head {
		if c != id && titleHeadRe.MatchString(h) && fits(c) {
			return c
		}
	}
	for c := range max(len(head), 3) {
		if c != id && fits(c) {
			return c
		}
	}
	return -1
}

// ownNumbers gives the things of a list what they're told apart by, where that isn't their place. ids is what each has of its
// own, "" for none.
func (p *pile) ownNumbers(ids []string) bool {
	seen, there, numbers := map[string]int{}, 0, true
	for _, id := range ids {
		if id == "" {
			continue
		}
		there++
		seen[id]++
		_, is := ownInt(id)
		numbers = numbers && is
	}
	if there == 0 || 10*there < 9*len(ids) || 10*len(seen) < 7*there {
		return false
	}
	for k, id := range ids {
		th := &p.things[k]
		th.own, th.name = id, ""
		switch {
		case id == "": // the one row without a number
			th.id = "in row " + strconv.Itoa(k+1)
			continue
		case numbers:
			th.n, _ = ownInt(id)
		default:
			th.id = id
		}
	}
	p.tellApart()
	return true
}

// tellApart sees to it that no two things go by the same: of two with number 20 they're "20a" and "20b".
func (p *pile) tellApart() {
	often, used := map[string]int{}, map[string]bool{}
	for i := range p.things {
		often[bareMark(p.label(i))]++
	}
	for i := range p.things {
		th, label := &p.things[i], p.label(i)
		if often[bareMark(label)] < 2 {
			continue
		}
		for k := 0; ; k++ {
			more := "-" + strconv.Itoa(k+1)
			if k < 26 {
				more = string(rune('a' + k))
			}
			if is := bareMark(label + more); !used[is] && often[is] == 0 {
				th.id, used[is] = label+more, true
				break
			}
		}
	}
}

// numbersUnder has things go by their number and the heading they stand under, where the numbers begin again there: "Mains 3". A
// list without a heading of its own has a letter for it, unless its word tells them apart: "March 31" and "April 1".
func (p *pile) numbersUnder(items []textItem) {
	named := map[string]bool{}
	for _, it := range items {
		if strings.ContainsFunc(it.Name, unicode.IsLetter) {
			named[bareMark(it.Name)] = true
		}
	}
	for k, it := range items {
		th := &p.things[k]
		th.own, th.name = it.ID, ""
		if n, ok := ownInt(it.ID); ok {
			th.n = n
		}
		if th.id = it.Under + " " + it.ID; it.Under == "" && len(named) == len(items) {
			th.id = it.Name
		} else if it.Under == "" {
			th.id = string(rune('A'+it.In%26)) + it.ID
		}
	}
	p.tellApart()
}

// ownWord finds the number each thing gives itself by its kind's own word, "Order 4703", when all do and no two the same. It's
// what the person calls them by, more than their place in the list.
func (p *pile) ownWord() []string {
	if utf8.RuneCountInString(p.one) < 2 || len(p.things) == 0 {
		return nil
	}
	re, err := regexp.Compile(`(?i)(^[^\p{L}]*|[^\p{L}])` + regexp.QuoteMeta(p.one) + `(?:[ -]?(?:no|nr|number|nummer|id))?[ .:#-]{1,3}([\p{L}\p{N}][\p{L}\p{N}/-]{0,23})`)
	if err != nil {
		return nil
	}
	ids, seen := make([]string, len(p.things)), map[string]bool{}
	for k, th := range p.things {
		line, _, _ := strings.Cut(th.text, "\n")
		m := re.FindStringSubmatchIndex(line)
		if m == nil {
			return nil
		}
		if ids[k] = ownID(strings.TrimRight(line[m[4]:m[5]], "/-")); ids[k] == "" || seen[ids[k]] || m[2] > 0 && len(ids[k]) < 3 { // "we'd order 5 mugs"
			return nil
		}
		seen[ids[k]] = true
	}
	return ids
}

// ---------- marks ----------

// markWord is what a writer is told the mark is.
func (p *pile) markWord() string {
	if p.byNumbers() {
		return "number"
	}
	return "mark"
}

var (
	// answerMarkRe is the line before an answer: [[17]], also where a model has made a heading of it.
	answerMarkRe = regexp.MustCompile(`(?m)^[ \t]*[#>*_ \t]*\[\[[ \t]*([^\[\]\n]{1,80}?)[ \t]*\]\][ \t]*[*_:.]*[ \t]*`)
	// markNumberRe is a mark that's a number, with a word before it perhaps: "Mail 17", "#17".
	markNumberRe = regexp.MustCompile(`^(?:\p{L}[\p{L} .]{0,30})?#?(\d{1,18})$`)
)

// markNumber is a mark's number alone, "7" of "Mail 007"; any other mark stays as it is.
func markNumber(s string) string {
	if m := markNumberRe.FindStringSubmatch(s); m != nil {
		return firstOf(strings.TrimLeft(m[1], "0"), "0")
	}
	return s
}

// bareMark is a mark without what models put around it.
func bareMark(s string) string { return strings.Trim(alikeText(s), "#[]()\"'`.:*_ ") }

// replyMark is a mark in a reply.
type replyMark struct {
	from, to int // the answer before it ends there, and its own begins here
	says     string
	asked    bool // it's as it was asked for: a line with nothing but a number or a code, and perhaps the thing's name
	of       int  // whose answer it begins (marksOf), -1 for nobody's
}

// marksIn is what may be a mark in a reply. What stands in two brackets and is nobody's name isn't one: a wiki's
// "[[Category: Towns]]". Nor is a link, "[[1]](https://…)".
func (p *pile) marksIn(reply string) (out []replyMark) {
	for _, m := range answerMarkRe.FindAllStringSubmatchIndex(reply, -1) {
		if _, after, _ := strings.Cut(reply[m[3]:], "]]"); strings.HasPrefix(after, "(") {
			continue
		}
		known := func(s string) bool { return markNumberRe.MatchString(s) || p.ids[s] || p.ids[p.withoutOne(s)] }
		s := bareMark(reply[m[2]:m[3]])
		asked := s != "" && (p.ids[s] || strings.Trim(s, "0123456789") == "")
		if !asked {
			if named := p.withName(s); named != "" {
				s, asked = named, true
			} else if !known(s) {
				if s = bareMark(markRestRe.ReplaceAllString(s, "")); !known(s) {
					continue
				}
			}
		}
		alone := m[1] == len(reply) || reply[m[1]] == '\n' || reply[m[1]] == '\r'
		out = append(out, replyMark{from: m[0], to: m[1], says: s, asked: asked && alone, of: -1})
	}
	return out
}

// markRestRe is what a model may write after a number in a mark: "4711: Mia Berg".
var markRestRe = regexp.MustCompile(`[:,(].*$| - .*$`)

// withName is the number or the code that a mark begins with, where words of that very thing follow it: "T-2927 Ulla Berg",
// "5. Turku". "" for any other, a wiki's "[[2026 plans]]".
func (p *pile) withName(s string) string {
	for i, th := range p.things {
		label := bareMark(p.label(i))
		if rest, ok := strings.CutPrefix(s, label); ok {
			if name := strings.Trim(rest, ` .:,;()|/"'-`); name != "" && !strings.HasPrefix(rest, name) && containsWord(alikeText(th.text), name) {
				return label
			}
		}
	}
	return ""
}

// marksOf is the marks at which the answers of a part begin, and whose each is; nil when none does. Those that are as they were
// asked for come first, and where every thing has one, nothing else is a mark: an answer may have lines of its own in two brackets, its
// sources, "[[1]] Acme News", or a wiki's links, "[[Lesson 5]]" (Dec 29 2026: such answers were cut off there, and the piece behind a
// source stood as the answer for number 1). A thing without one may have one that's nearly so, "[[Mail 5 (late)]]", when there's just
// one like it.
func (p *pile) marksOf(reply string, things []int) []replyMark {
	var marks, near []replyMark
	for _, m := range p.marksIn(reply) {
		if m.asked {
			marks = append(marks, m)
		} else {
			near = append(near, m)
		}
	}
	asked := marks != nil
	if !asked {
		marks, near = near, nil
	}
	said := make([]string, len(marks))
	for k, m := range marks {
		said[k] = m.says
	}
	place, named := p.places(said, things), len(p.byMark(said, things))
	if len(place) == 0 && !asked {
		return nil
	}
	// Behind the first words of an answer they may be a piece of it, "[[1]] Acme News" under one alone, unless they say whose they are.
	lead := strings.TrimSpace(reply[:marks[0].from])
	if named == 0 && (!asked && lead != "" || !onlyLeads(lead)) || !asked && !onlyLeads(lead) && (named < len(things) || named < len(marks)) {
		return nil
	}
	for k, i := range place {
		marks[k].of = i
	}
	for _, i := range things {
		if slices.ContainsFunc(marks, func(m replyMark) bool { return m.of == i }) {
			continue
		}
		its := slices.DeleteFunc(slices.Clone(near), func(m replyMark) bool { return len(p.byMark([]string{m.says}, []int{i})) == 0 })
		if len(its) == 1 {
			its[0].of = i
			marks = append(marks, its[0])
		}
	}
	slices.SortFunc(marks, func(a, b replyMark) int { return a.from - b.from })
	return marks
}

// onlyLeads is whether what stands before the first answer only leads to it: "Sure! Here they are:".
func onlyLeads(s string) bool {
	return len(s) <= 200 && strings.Count(s, "\n") <= 2 && !strings.Contains(s, "[")
}

// astray is whether the answer of one of those that have no mark may stand in another's: after a line with nothing but something in two
// brackets, "[[T-2972]]" for T-2927 or the customer's name, or after its own mark at the end of a line.
func (p *pile) astray(answer string, lost []int) bool {
	plain := ""
	if strings.Contains(answer, "[[") {
		plain = alikeText(answer)
	}
	return len(lost) > 0 && plain != "" && (strayMarkRe.MatchString(answer) || slices.ContainsFunc(lost, func(i int) bool {
		label := bareMark(p.label(i)) + "]]"
		return strings.Contains(plain, "[["+label) || strings.Contains(plain, "[["+alikeText(p.one)+" "+label)
	}))
}

var strayMarkRe = regexp.MustCompile(`(?m)^[ \t]*[#>*_ \t]*\[\[[^\[\]\n]{1,80}\]\][*_:. \t]*$`)

// withoutOne is a mark without the word for one of the things: "customer a-17".
func (p *pile) withoutOne(s string) string {
	return strings.TrimSpace(strings.TrimPrefix(s, alikeText(p.one)+" "))
}

// knowsMarks notes the names of the things that aren't numbers.
func (p *pile) knowsMarks() {
	p.ids = map[string]bool{}
	for _, th := range p.things {
		if th.id != "" {
			p.ids[bareMark(th.id)], p.ids[bareMark(firstOf(th.own, th.id))] = true, true
		}
	}
}

// places is which thing each of the answers is for, by what they say before them (byMark). When they count from 1 instead, which
// shows by numbers that the part doesn't have, as many as there are things are those things in their order. With one left out nobody
// knows for sure, and only those count that are right both ways: of the mails 3 to 8 the answers to 5, 6 and 7 stood as those to 3, 4
// and 5 (Dec 29 2026).
func (p *pile) places(said []string, things []int) map[int]int {
	out := p.byMark(said, things)
	if len(out) == len(said) {
		return out
	}
	at := make([]int, len(said))
	for k, s := range said {
		n, err := strconv.Atoi(markNumber(bareMark(s)))
		if err != nil || n < 1 || n > len(things) || k > 0 && n <= at[k-1] {
			return out
		}
		at[k] = n
	}
	for k, n := range at {
		if len(said) == len(things) {
			out[k] = things[k]
		} else if out[k] != things[n-1] {
			delete(out, k)
		}
	}
	return out
}

// byMark is that by what the things go by. One that a part doesn't have is nobody's, and of two that say the same the first counts. A
// number alone will do where only one of the part's things has it, "7" for "007" or "Mains 7"; of several with the same all have to be
// there, in their order.
func (p *pile) byMark(said []string, things []int) map[int]int {
	out, taken := map[int]int{}, map[int]bool{}
	by, same := map[string]int{}, map[string][]int{} // by what they go by, and by their numbers and codes as they stand in the text
	for _, i := range things {
		by[bareMark(p.label(i))] = i
		own := markNumber(bareMark(firstOf(p.things[i].own, p.label(i))))
		same[own] = append(same[own], i)
	}
	asked := map[string][]int{}
	for k, s := range said {
		s = bareMark(s)
		i, ok := by[s]
		if !ok {
			i, ok = by[p.withoutOne(s)]
		}
		if !ok {
			n := markNumber(p.withoutOne(s))
			asked[n] = append(asked[n], k)
		} else if !taken[i] {
			out[k], taken[i] = i, true
		}
	}
	for n, ks := range asked {
		left := slices.DeleteFunc(slices.Clone(same[n]), func(i int) bool { return taken[i] })
		if len(left) == 0 || len(left) > 1 && len(ks) != len(left) {
			continue
		}
		for j, i := range left {
			out[ks[j]] = i
		}
	}
	return out
}

// saidMark is what a field for a thing's number holds, "" for nothing of the kind.
func saidMark(v json.RawMessage) string {
	var x any
	if json.Unmarshal(v, &x) != nil {
		return ""
	}
	switch x := x.(type) {
	case float64:
		if x == math.Trunc(x) {
			return strconv.FormatFloat(x, 'f', -1, 64)
		}
	case string:
		return strings.TrimSpace(x)
	}
	return ""
}

// byNumbers is whether all things go by a number and nothing else.
func (p *pile) byNumbers() bool {
	return !slices.ContainsFunc(p.things, func(th pileThing) bool { return th.id != "" })
}

// hasNumber is whether one of the things goes by that number.
func (p *pile) hasNumber(v json.RawMessage) bool {
	return slices.ContainsFunc(p.things, func(th pileThing) bool { return th.id == "" && saidMark(v) == strconv.Itoa(th.n) })
}
