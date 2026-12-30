package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What a message itself lists: "the number of pages and the year of each of these books:", with sixty of them under it
// (hydra_table_plan.go). Nobody has to think of those, and none is turned away because no model knows it: each has its row,
// in the message's order, and where nothing was found the row says why. The plan names the first of them and the last, and
// a program takes whatever stands between the two.

const (
	tableMessage   = 8000 // characters of a message that whoever plans or finds gets to see
	tableAsked     = 1500 // and whoever reads about one thing
	tableOwnName   = 90
	tableOwnSample = 2 * tableLookEach // of a list that somebody looks over
)

var (
	exampleBeforeRe = regexp.MustCompile(`(?i)(?:\blike|\bsuch as|\be\.\s?g\.|\bfor example|\bfor instance|\bincluding|\bwie|\bz\.\s?B\.|\bzum Beispiel|\bcomme|\bcomo)(?:\s+(?:the|an?|die|der|das))?[\s,:;–-]*$`)
	moreAfterRe     = regexp.MustCompile(`(?i)^\W{0,3}(?:etc\b|and (?:so on|others?|more|similar|the like)\b|or similar\b|\.{3}|…|usw\b|und (?:so weiter|andere|weitere)\b)`)
	betweenOwnRe    = regexp.MustCompile(`\s*,\s*(?:(?:and|or|und|oder|et|y|e|&)\s+)?|\s+(?:and|or|und|oder|et|y|&)\s+`)
	groupedLineRe   = regexp.MustCompile(`(?m)^[^:,\n]+:[^,\n]+,[^,\n]+,`)
	justAMarkRe     = regexp.MustCompile(`^\W*\d*\W*$`)
)

// wordPlaces is where some words stand in a text by themselves: of "Compare C with Go" the C behind the first word.
func wordPlaces(text, words string) (at []int) {
	if words == "" {
		return nil
	}
	for from := 0; ; {
		i := strings.Index(text[from:], words)
		if i < 0 {
			return at
		}
		i += from
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(words):])
		if letter := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }; !letter(before) && !letter(after) {
			at = append(at, i)
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		from = i + size
	}
}

// ownThings is the things the message itself lists, from the first the plan names to the last. None when they're only
// examples, or when more are asked for than stand there.
func (p *tablePlan) ownThings() (names []string) {
	if len(p.Listed) < 2 {
		return nil
	}
	m, first, last := p.message, strings.TrimSpace(p.Listed[0]), strings.TrimSpace(p.Listed[len(p.Listed)-1])
	starts, ends := wordPlaces(m, first), wordPlaces(m, last)
	if len(starts) == 0 || len(ends) == 0 || ends[len(ends)-1] <= starts[0] {
		return nil
	}
	from, to := starts[0], ends[len(ends)-1]+len(last)
	if exampleBeforeRe.MatchString(m[:from]) || moreAfterRe.MatchString(m[to:]) {
		return nil
	}
	if line := strings.LastIndexByte(m[:from], '\n') + 1; justAMarkRe.MatchString(m[line:from]) { // only its bullet stands before it
		from = line
	}
	var parts []string
	begin, end := strings.LastIndexByte(m[:from], '\n')+1, len(m)
	if i := strings.IndexByte(m[to:], '\n'); i >= 0 {
		end = to + i
	}
	grouped := groupedLineRe.MatchString(m[begin:end]) // "Utah: Arches, Zion, Bryce Canyon", a line for each state
	if text := m[from:to]; strings.Contains(text, "\n") && (grouped || strings.Count(text, "\n") > 1 || !strings.ContainsAny(text, ",;")) {
		for _, l := range strings.Split(m[from:end], "\n") { // to the line's end: the plan may have copied only how the last one begins
			if _, rest, ok := strings.Cut(l, ":"); grouped {
				parts = append(parts, betweenOwnRe.Split(map[bool]string{true: rest, false: l}[ok], -1)...)
			} else if !strings.HasSuffix(strings.TrimSpace(l), ":") {
				parts = append(parts, l)
			}
		}
	} else if strings.Contains(text, ";") {
		parts = strings.Split(strings.ReplaceAll(text, "\n", " "), ";")
	} else {
		parts = betweenOwnRe.Split(strings.ReplaceAll(text, "\n", " "), -1)
	}
	for _, s := range parts {
		s, _, _ = strings.Cut(strings.Trim(s, "| \t\r"), "\t") // of a table that was pasted only what's named
		if s = cutAtWord(strings.TrimPrefix(strings.Trim(nameOfLine(s), "\"“”`*_ ,;|"), "the "), tableOwnName); squashed(s) != "" {
			names = append(names, s)
		}
	}
	if len(names) < 2 || p.many > len(names)+len(names)/4 {
		return nil
	}
	return names
}

// ownCandidates is what stands in lists of the message that the plan says nothing of. What of it belongs is decided as with
// any other name.
func (p *tablePlan) ownCandidates() (all []tableFound) {
	for _, l := range listsIn(p.message) {
		if !slices.Contains([]string{"points", "numbers", "lines", "rows"}, l.Kind) {
			continue
		}
		var points []string
		about := 0
		for _, it := range l.Items {
			s, _, _ := strings.Cut(p.message[it.From:it.To], "\n")
			if l.Kind == "rows" {
				if cells := rowCells(s); len(cells) > 0 {
					s = cells[0]
				}
			}
			if slices.ContainsFunc(p.Columns, func(c *tableColumn) bool { return c.about(s) }) {
				about++
			}
			points = append(points, s)
		}
		if 2*about > len(points) { // it says what the columns are
			continue
		}
		for _, n := range nameLines(strings.Join(points, "\n"), len(points)) {
			all = append(all, tableFound{name: n, by: "model message"})
		}
	}
	return all
}

// ownList is the rows where the message lists them itself. Somebody looks over some of them all the same: "cameras by these
// ten makers" lists makers, and then it's none.
func (r *tableRun) ownList() []*tableThing {
	names := r.p.ownThings()
	if names == nil {
		return nil
	}
	r.l.phase("find", 0, r.p.Row)
	r.count("names found", len(names))
	var found []tableFound
	for i, n := range names {
		found = append(found, tableFound{name: n, by: "model message", place: i + 1})
	}
	things := r.known(r.p.gather(found))
	slices.SortStableFunc(things, func(a, b *tableThing) int { return a.place - b.place })
	var some []*tableThing
	for i := 0; i < len(things); i += max(len(things)/tableOwnSample, 1) {
		c := *things[i] // whoever looks may put two of them together, which these aren't
		c.names, c.links, c.facts, c.by = slices.Clone(c.names), slices.Clone(c.links), slices.Clone(c.facts), maps.Clone(c.by)
		some = append(some, &c)
	}
	n, m := len(r.left), len(r.beside)
	in := r.lookOver(some, "")
	r.mu.Lock()
	r.left, r.beside = r.left[:n], r.beside[:m]
	r.mu.Unlock()
	if 2*len(in) < len(some) && !r.l.stopped() {
		return nil
	}
	r.own = true
	return things
}

// ownRow is a row for something the message lists that nothing was found for, with why in each of its cells.
func (t *tableThing) ownRow(cols int, why string) *tableThing {
	now := *t
	now.cells = make([]tableCell, cols)
	for k := range now.cells {
		now.cells[k] = tableCell{Why: why}
	}
	return &now
}

// shortMessage is a message as those get it who only need to know what's asked for: where it's long, without the middle of
// its lists, and if that isn't enough without its own middle. How it ends counts as much as how it begins: what to do with
// a long list may stand behind it.
func shortMessage(s string, most int) string {
	if utf8.RuneCountInString(s) <= most {
		return s
	}
	for _, l := range slices.Backward(listsIn(s)) {
		n := len(l.Items)
		if n < 9 {
			continue
		}
		a, b := strings.LastIndexByte(s[:l.Items[3].From], '\n')+1, strings.LastIndexByte(s[:l.Items[n-2].From], '\n')+1
		if a > l.Items[2].From && b > a {
			s = s[:a] + fmt.Sprintf("(… %d more like these …)\n", n-5) + s[b:]
		}
	}
	if utf8.RuneCountInString(s) <= most {
		return s
	}
	runes := []rune(s)
	head, tail := most*2/3, most/3
	return strings.TrimSpace(string(runes[:head])) + "\n(… a part of it is left out here …)\n" + strings.TrimSpace(string(runes[len(runes)-tail:]))
}
