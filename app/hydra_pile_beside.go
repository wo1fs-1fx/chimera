package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// What stands in a request beside the list that was taken, and looks like it (hydra_pile.go): the main dishes after the
// starters, five more products under the next heading, three names after an empty line. Until Dec 29 2026 one list was all a
// pile could take, the others stayed in the request, and the run said "All 12 dishes are done" of 23. A program can't tell the
// main dishes from the nine rules before them, which are numbered alike. So it finds what there is, a model says whether the job
// is wanted for that as well (alikeMore), and what is, is taken along, each under its heading. Where nobody can be asked, the
// person is told what was taken (left).

const besideMost = 8 // others that a model is asked about

// listsBeside is the other lists of a request that look like this one, down to a single thing, and stand in none of its things.
func listsBeside(goal string, l textList) (out []textList) {
	lines := linesOfText(goal)
	held := make([]bool, len(lines))
	for i, line := range lines {
		held[i] = slices.ContainsFunc(l.Items, func(it textItem) bool { return it.From <= line.from && line.from < it.To })
	}
	var all []textList
	switch l.Kind {
	case "numbers":
		if all = numberLists(lines, 1); l.point() != "" { // "- Apple 1" and "- Brie" are points of one kind
			all = append(all, pointLists(lines, held, 1)...)
		}
	case "points":
		all = append(pointLists(lines, held, 1), numberLists(lines, 1)...)
	case "rows":
		all = rowLists(goal, lines, 1)
	case "objects":
		all = objectLists(goal, 1)
	case "headings":
		all = headingLists(lines, held, 1)
	case "lines":
		all = linesBeside(lines, l)
	}
	for _, o := range all {
		if !o.unsure && o.alike(l) && !o.touches(l) && !slices.ContainsFunc(out, o.touches) {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b textList) int { return a.from() - b.from() })
	return out[:min(len(out), besideMost)]
}

// alike is whether two lists are of the same make.
func (l textList) alike(other textList) bool {
	return l.Kind == other.Kind && l.looks == other.looks || l.point() != "" && l.point() == other.point()
}

// point is the mark and the indent of a list of points, also where each has a number: "- Apple 1". "" for any other.
func (l textList) point() string {
	switch l.Kind {
	case "points":
		return l.looks
	case "numbers":
		if at := strings.Split(l.looks, "\x00"); len(at) > 2 && at[1] == "0" && len([]rune(at[2])) == 1 && strings.Contains("-*•·▪◦‣–—+", at[2]) {
			return strconv.Itoa(len(at[0])) + at[2]
		}
	}
	return ""
}

// ofPoints is whether a numbered list is only some of the points of a longer one: "- Room 1" to "- Room 9", "- Kitchen", "- Cellar".
// Taken by itself, its last thing would swallow what comes after it. Points that most of the things have are pieces of them, and
// so is one below a number that only counts, "- 9. Room 9".
func (l textList) ofPoints(lines []textLine) bool {
	made := strings.Split(l.looks, "\x00") // its indent, its level, its mark, its word
	if l.point() == "" || made[3] == "" {
		return false
	}
	with, k := map[int]bool{}, 0
	for _, x := range lines {
		for k < len(l.Items) && x.from >= l.Items[k].To {
			k++
		}
		if k == len(l.Items) || x.from <= l.Items[k].From {
			continue
		}
		if m := pointRe.FindStringSubmatch(x.s); m != nil && strconv.Itoa(len(m[1]))+m[2] == l.point() {
			with[k] = true
		}
	}
	return len(with) > 0 && 3*len(with) < 2*len(l.Items)
}

// touches is whether a thing of one list stands where one of the other does.
func (l textList) touches(other textList) bool {
	if l.to() <= other.from() || other.to() <= l.from() {
		return false
	}
	return slices.ContainsFunc(l.Items, func(a textItem) bool {
		return slices.ContainsFunc(other.Items, func(b textItem) bool { return a.From < b.To && b.From < a.To })
	})
}

// linesBeside is the lines around a list of plain lines that are as short: only what an empty line or a few words for a heading
// part from it. Whether "Ida" is one more name and "Keep it short" is none, a model says.
func linesBeside(lines []textLine, l textList) (out []textList) {
	longest, ends := 0, 0
	for _, it := range l.Items {
		longest = max(longest, it.To-it.From)
	}
	at := func(pos int) int {
		return slices.IndexFunc(lines, func(x textLine) bool { return x.from <= pos && pos <= x.to })
	}
	first, last := at(l.from()), at(l.Items[len(l.Items)-1].From)
	ends = len(lines)
	for i := last + 1; i < ends && len(out) < besideMost; {
		for i < ends && lines[i].blank() {
			i++
		}
		j := i
		for j < ends && !lines[j].blank() && lines[j].fence == lines[first].fence {
			j++
		}
		if j == i {
			break
		}
		block := lines[i:j]
		if pileHeadingRe.MatchString(block[0].s) {
			block = block[1:]
		}
		block = afterColon(block)
		if len(block) == 0 { // a heading by itself: what it's for comes after it
			i = j
			continue
		}
		more := textList{Kind: "lines", looks: l.looks}
		for _, x := range block {
			if x.to-x.from > max(2*longest, longest+20) {
				return out
			}
			more.Items = append(more.Items, textItem{From: x.from, To: x.to, N: len(more.Items) + 1, Name: strings.TrimSpace(x.s)})
		}
		out = append(out, more)
		i = j
	}
	return out
}

// headingOf is the heading a list stands under: the line above it, when that's one or a few words. A line that says what's to be
// done is none.
func headingOf(goal string, l textList) string {
	lines := linesOfText(goal[:l.from()])
	for i := len(lines) - 1; i >= 0; i-- {
		s := strings.TrimSpace(lines[i].s)
		if s == "" || strings.HasPrefix(s, "|") || l.Head != "" && strings.Contains(l.Head, s) || lines[i].fence < 0 {
			continue
		}
		said := strings.TrimSpace(strings.Trim(s, "#*_: "))
		words := strings.Fields(alikeText(said))
		marked := pileHeadingRe.MatchString(s) || strings.HasSuffix(strings.TrimRight(s, "*_ "), ":") || strings.HasPrefix(s, "**") && strings.HasSuffix(s, "**")
		if len(words) > 5 || utf8.RuneCountInString(said) > 40 || strings.HasSuffix(said, ".") || !marked && (l.Kind == "lines" || len(words) > 3) ||
			slices.ContainsFunc(words, func(w string) bool {
				return slices.Contains([]string{"each", "every", "these", "following", "all", "this", "them"}, w)
			}) {
			return ""
		}
		return said
	}
	return ""
}

// together is several lists as one, in the order they stand in, each with its heading.
func together(goal string, lists []textList) textList {
	lists = slices.Clone(lists)
	slices.SortFunc(lists, func(a, b textList) int { return a.from() - b.from() })
	all := lists[0]
	if len(lists) == 1 {
		return all
	}
	heads, seen := make([]string, len(lists)), map[string]bool{}
	named := true
	for k, l := range lists {
		heads[k] = headingOf(goal, l)
		named = named && heads[k] != "" && !seen[alikeText(heads[k])]
		seen[alikeText(heads[k])] = true
	}
	all.Items, all.Numbered = nil, all.Kind == "numbers"
	last := -1
	for k, l := range lists {
		for _, it := range l.Items {
			if it.Under = heads[k]; !named { // then they're told apart by a letter
				it.Under = ""
			}
			it.In = k
			all.Numbered, last = all.Numbered && l.Numbered && it.N > last, it.N
			all.Items = append(all.Items, it)
		}
	}
	if !all.Numbered {
		for k := range all.Items {
			all.Items[k].N = k + 1
		}
	}
	return all
}

// saidBeside is what a model is told of the lists beside the one that was taken, each with a number.
func saidBeside(goal string, lists []textList) string {
	var b strings.Builder
	for k, l := range lists {
		first, last := l.Items[0], l.Items[len(l.Items)-1]
		short := func(it textItem) string {
			line, _, _ := strings.Cut(strings.TrimSpace(goal[it.From:it.To]), "\n")
			return "“" + shortLine(line, 80) + "”"
		}
		fmt.Fprintf(&b, "\n%d) %s", k+1, countOf(len(l.Items), "thing", "things"))
		if head := headingOf(goal, l); head != "" {
			fmt.Fprintf(&b, " under “%s”", head)
		}
		if len(l.Items) == 1 {
			fmt.Fprintf(&b, ": %s", short(first))
		} else {
			fmt.Fprintf(&b, ", from %s to %s", short(first), short(last))
		}
	}
	return b.String()
}

// tookWords says for the person what was taken, where the request can be counted in another way: something in it looks like the
// things and isn't among them, or its own words name another number. "" when all counts agree.
func (p *pile) tookWords(goal string) string {
	n, from := 0, ""
	for _, l := range p.beside {
		if n += len(l.Items); from == "" {
			from, _, _ = strings.Cut(strings.TrimSpace(goal[l.from():l.Items[0].To]), "\n")
		}
	}
	said, k := "", p.saidNumber()
	switch taken := fmt.Sprintf("Taken were the %s %s from %s to %s.", fmtNum(len(p.things)), p.many, p.which([]int{0}), p.which([]int{len(p.things) - 1})); {
	case n > 0:
		said = fmt.Sprintf("%s Not taken: %s that look%s like them, from “%s” on.", taken, countOf(n, "more", "more"), map[bool]string{true: "s"}[n == 1], shortLine(from, 60))
	case k > 0 && k != len(p.things):
		said = fmt.Sprintf("%s Your message speaks of %s.", taken, fmtNum(k))
	}
	if p.short > 0 {
		said += fmt.Sprintf(" The rest of your message is too long to go with every part: %s characters from its middle were left out.", fmtNum(p.short))
	}
	return strings.TrimSpace(said)
}

// saidNumberRe is a number of things that a request says are in it: "these 96 mails", "all twelve", "the following 40 short texts".
var saidNumberRe = regexp.MustCompile(`(?i)\b(?:these|those|the|all|following|below are|here are|are|attached|my|our)\s+(\d{1,4}|[a-z]+(?:-[a-z]+)?)\s+((?:[\p{L}-]+\s+){0,2}?)([\p{L}-]+)`)

// saidNumber is how many of its things the request itself speaks of, the most when it names several numbers; 0 when it names
// none, or one that's right.
func (p *pile) saidNumber() (most int) {
	is := func(w string) bool {
		w = strings.ToLower(w)
		return w == strings.ToLower(p.many) || len(p.many) > 3 && strings.HasSuffix(w, strings.ToLower(p.many)) // "e-mails"
	}
	for _, m := range saidNumberRe.FindAllStringSubmatch(p.asked, 50) {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			n = countWords[strings.ToLower(m[1])]
		}
		if n < pileLeast || !is(m[3]) {
			continue
		}
		if n == len(p.things) {
			return 0
		}
		most = max(most, n)
	}
	return most
}

// ---------- what stands around the things ----------

// without is a list without its first lines when they belong to the instructions: first is where its things begin, as a model
// says. When the list is all there is, what's to be done with it stands at its beginning.
func (l textList) without(earlier, goal string, first int) textList {
	if first < 2 && earlier == "" && strings.TrimSpace(goal[:l.from()]+goal[l.to():]) == "" {
		first = 2
	}
	if (first == 2 || first == 3) && !l.Numbered { // one that has a number is a thing
		l.Items = l.Items[first-1:]
	}
	return l
}

// restOf is what follows a request's last thing, as far as nothing shows that it's over: a heading does, and the end of the
// block it stands in.
func restOf(goal string, it textItem) string {
	lines := linesOfText(goal)
	at := slices.IndexFunc(lines, func(l textLine) bool { return l.to >= it.To })
	if at < 0 {
		return ""
	}
	end := lines[at].to
	for _, l := range lines[at+1:] {
		if l.fence != lines[at].fence || pileHeadingRe.MatchString(l.s) {
			break
		}
		if !l.blank() {
			end = l.to
		}
	}
	return goal[min(it.To, end):end]
}

// signedOff is where the last thing ends when the others end alike, "Best, Mia" and "Best, Tom", and such a line follows it: it's
// the longest then, and all up to there is its own. 0 when nothing shows that.
func signedOff(goal string, items []textItem) int {
	word := func(s string) string {
		w := strings.Fields(alikeText(s))
		if len(w) == 0 || len(w) > 8 {
			return ""
		}
		return strings.Trim(w[0], ",.!:;-–—")
	}
	ends := func(text string) (last, before string) { // how its last two lines begin
		var said []string
		for _, l := range strings.Split(text, "\n") {
			if strings.TrimSpace(l) != "" {
				said = append(said, l)
			}
		}
		if len(said) < 2 {
			return "", ""
		}
		if len(said) > 2 {
			before = word(said[len(said)-2])
		}
		return word(said[len(said)-1]), before
	}
	often := map[string]int{}
	for _, it := range items[:len(items)-1] {
		a, b := ends(goal[it.From:it.To])
		if a != "" {
			often[a]++
		}
		if b != "" && b != a {
			often[b]++
		}
	}
	it := items[len(items)-1]
	rest := restOf(goal, it)
	a, b := ends(goal[it.From:it.To])
	for w, n := range often {
		if 3*n < 2*(len(items)-1) || w == a || w == b { // it has ended like that already
			continue
		}
		for at := 0; at < len(rest); {
			line, _, _ := strings.Cut(rest[at:], "\n")
			end := at + len(line)
			if word(line) == w {
				if next := strings.TrimLeft(rest[end:], "\n"); len(strings.Fields(line)) == 1 && next != "" { // the name stands on the next line
					name, _, _ := strings.Cut(next, "\n")
					if len(strings.Fields(name)) < 4 {
						end = len(rest) - len(next) + len(name)
					}
				}
				return it.To + end
			}
			at = end + 1
		}
	}
	return 0
}

// pileOver is a heading halfway through the things, with what stands under it. It's in the thing before it, whose end nobody
// can know, and may be meant for those after it: "# From abroad", "Answer these in English".
type pileOver struct {
	after int // the thing it stands in
	text  string
}

// overWith is the headings a thing may stand under when another one comes: that takes the place of its like and of those below.
func overWith(over []pileOver, next pileOver) []pileOver {
	level := func(o pileOver) int {
		if m := pileHeadingRe.FindStringSubmatch(o.text); m != nil {
			return len(m[1])
		}
		return 7
	}
	out := slices.DeleteFunc(slices.Clone(over), func(o pileOver) bool { return level(o) >= level(next) })
	return append(out, next)
}
