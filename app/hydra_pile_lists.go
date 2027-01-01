package main

// The lists in a request (Dec 27 2026): runs of equal things, like 96 mails under headings with numbers, a table's rows
// or 40 lines of text. A program finds them, which costs nothing and comes out the same every time, and cuts the things
// out word for word. What it can't know is which of them the work is about: the request this was made for holds 96
// mails, 105 orders, 10 rules and 5 notes on the form. That's one short question for a model (hydra_pile.go), and a
// request without such a list isn't asked about at all.
//
// It rather finds one list too many than too few: what a list is, the model says. But what it cuts has to be right, since
// nobody looks at that again. So a thing's text goes with it whole, whatever stands between two of them stays with the
// rest of the request, a number that's missing or there twice doesn't end the list, and where the numbers can be read in
// two ways there's no list at all.

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	pileLeast  = 8    // fewer equal things than this are steps of an ordinary plan
	pileMost   = 3000 // things in one list
	pileGap    = 10   // numbers in a row that may be missing in one, also where nothing but them speaks for it
	pileFar    = 500  // lines looked at for whether a list goes on where it was, past a number that's far from it
	pileShare  = 0.5  // of a list's text that one thing may hold: with more they aren't equal things
	pileLooks  = 200  // brackets looked at for a list in JSON
	pileLineIs = 400  // characters of a line that can be a thing by itself
)

// textList is a run of equal things in a text.
type textList struct {
	Kind  string     // what shows that they are: numbers, headings, rows, objects, points, labels, lines or paragraphs
	Head  string     // what it takes to read one of them: a table's first lines
	Label string     // of labels: the word each begins with
	looks string     // what its things look like: the marks of their numbers or points, a table's columns
	Items []textItem // in order, none within another

	Numbered bool // the things have their numbers in the text, and N is that
	unsure   bool // lists within a list, numbered alike, from here to there: which number is whose can't be told
	within   bool // lines below one of a list's things, where the others are a line each (looseLine), or a line between two of them
	weak     bool // only a note behind the numbers shows that it's one (numberLine)
	hides    bool // and one of its things may stand within another (numberRun)
}

// textItem is one of them, where it stands.
type textItem struct {
	From, To int
	Name     string // what its text calls it, "Mail 17"; "" without a name
	ID       string // its own number or code as it stands there, 17 or A-17; "" without one
	Title    string // and what names it beside that: "Mia Berg"
	N        int    // its number there, else its place in the list
	Next     int    // where a heading in it begins that may be meant for those after it; 0 for none
	More     int    // of the last one: as far as this, what follows may still be a piece of it; 0 for nothing
	Under    string // the heading its list stands under, where several are taken together (hydra_pile_beside.go)
	In       int    // and which of them it's from
}

func (l textList) from() int { return l.Items[0].From }
func (l textList) to() int   { return l.Items[len(l.Items)-1].To }

// holds says whether other stands within one of l's things.
func (l textList) holds(other textList) bool {
	return slices.ContainsFunc(l.Items, func(it textItem) bool { return it.From <= other.from() && other.to() <= it.To })
}

// textLine is a line of a text, where it stands.
type textLine struct {
	from, to int    // without its line break
	s        string // without the spaces at its end
	fence    int    // the block of data it's in, counted from 1; 0 is none, -1 a block of code or a fence itself
}

func (l textLine) blank() bool { return l.s == "" }

var (
	fenceMarkRe = regexp.MustCompile("^ {0,3}(```+|~~~+)[ \t]*([\\w+-]*)")
	// dataFences are the languages of a block that holds texts or data and no program.
	dataFences    = map[string]bool{"": true, "text": true, "txt": true, "plain": true, "csv": true, "tsv": true, "json": true, "jsonl": true, "md": true, "markdown": true, "yaml": true}
	pileHeadingRe = regexp.MustCompile(`^ {0,3}(#{1,6})[ \t]+(\S.*)$`)
	// pileNumberRe is a line that begins with a number, as "17.", "Mail 17:", "E-Mail 17:", "## Mail 17", "[17]", "**Text 17**" or "17" alone
	// do: the spaces before it, a heading's marks, other marks, words, the number, marks, and what comes after.
	pileNumberRe = regexp.MustCompile(`^( {0,3})(#{1,6}[ \t]+)?([^\p{L}\p{N}\s|]{0,6})[ \t]?((?:\p{L}[\p{L}'’-]*[ .] ?){0,3}?)#?(\d{1,4})([^\p{L}\p{N}\s|]{0,6})(?:[ \t]+|$)(.*)$`)
	pileLabelRe  = regexp.MustCompile(`^ {0,3}(?:\*\*|__)?(\p{L}[\p{L}'’ -]{0,24}?)(?:\*\*|__)?:(?:\*\*|__)?(?:[ \t]+(.*))?$`)
	pointRe      = regexp.MustCompile(`^( {0,3})([-*•·▪◦‣–—+])[ \t]+(\S.*)$`)
	tableCutRe   = regexp.MustCompile(`^\s*\|?\s*:?-{3,}:?\s*(?:\|\s*:?-{3,}:?\s*)*\|?\s*$`)
)

// linesOfText cuts a text into its lines.
func linesOfText(s string) []textLine {
	var out []textLine
	open, in, fences := "", 0, 0
	for at := 0; at <= len(s); {
		end := strings.IndexByte(s[at:], '\n')
		if end < 0 {
			end = len(s) - at
		}
		l := textLine{from: at, to: at + end, s: strings.TrimRight(s[at:at+end], " \t\r")}
		l.to = l.from + len(strings.TrimRight(s[at:at+end], "\r"))
		switch m := fenceMarkRe.FindStringSubmatch(l.s); {
		case open != "" && m != nil && m[1][0] == open[0] && len(m[1]) >= len(open) && m[2] == "":
			open, l.fence = "", -1
		case open != "":
			l.fence = in
		case m != nil:
			open, l.fence = m[1], -1
			if in = -1; dataFences[strings.ToLower(m[2])] {
				fences++
				in = fences
			}
		}
		out = append(out, l)
		at += end + 1
	}
	return out
}

// listsIn is the lists of a text that hold pileLeast equal things or more, as they stand in it. One within a thing of
// another isn't given.
func listsIn(s string) []textList { return listsOf(s, pileLeast) }

// listsOf is those with so many things or more, as far as something shows them: lines and paragraphs that nothing marks count from pileLeast on.
func listsOf(s string, least int) []textList {
	lines := linesOfText(s)
	held := make([]bool, len(lines)) // the lines that a list has already
	var found, unsure []textList
	add := func(lists []textList) {
		for _, l := range lists {
			if !l.unsure {
				if len(l.Items) < least || len(l.Items) > pileMost || l.hides || !equalThings(s, l) || l.torn(s) || slices.ContainsFunc(found, func(f textList) bool { return f.crosses(l) }) {
					continue
				}
				if from, late, parted := l.late(lines); late && (parted || l.weak) {
					continue
				} else if late {
					l = textList{Items: []textItem{{From: lines[from].from, To: l.to()}}, unsure: true}
				}
			}
			if l.unsure {
				unsure = append(unsure, l)
				for i, line := range lines {
					held[i] = held[i] || l.from() <= line.from && line.from < l.to() && !pileHeadingRe.MatchString(line.s)
				}
				continue
			}
			found = append(found, l)
			for i, line := range lines {
				held[i] = held[i] || slices.ContainsFunc(l.Items, func(it textItem) bool { return it.From <= line.from && line.from < it.To })
			}
		}
	}
	add(rowLists(s, lines, least))
	add(objectLists(s, least))
	add(slices.DeleteFunc(numberLists(lines, least), func(l textList) bool { return l.ofPoints(lines) }))
	add(headingLists(lines, held, least))
	points := pointLists(lines, held, least)
	if l, ok := labelList(lines); ok && (l.unsure || equalThings(s, l)) && !slices.ContainsFunc(found, func(f textList) bool { return f.crosses(l) && f.from() < l.from() }) &&
		!slices.ContainsFunc(points, func(p textList) bool { return p.hasIn(l) }) {
		found = slices.DeleteFunc(found, func(f textList) bool { return f.crosses(l) }) // one within it has taken the line that begins the next of them
		add([]textList{l})
	}
	add(pointLists(lines, held, least))
	add(plainLists(lines, held))
	found = slices.DeleteFunc(slices.Clone(found), func(f textList) bool {
		return slices.ContainsFunc(found, func(l textList) bool { return f.isFrameOf(l) })
	})
	var out []textList
	for i, l := range found {
		if !slices.ContainsFunc(found, func(f textList) bool { return f.holds(l) && !sameList(f, found[i]) }) &&
			!slices.ContainsFunc(unsure, func(u textList) bool { return u.from() <= l.from() && l.to() <= u.to() }) {
			out = append(out, l)
		}
	}
	slices.SortFunc(out, func(a, b textList) int { return a.from() - b.from() })
	return out
}

// isFrameOf says whether l is only how the request is built, around another list in one of its things that has more of
// them and most of the text: nine sections of which one is "The texts" with all forty, or nine orders with numbers of
// which the last one says it.
func (l textList) isFrameOf(other textList) bool {
	return len(other.Items) > len(l.Items) && 2*(other.to()-other.from()) > l.to()-l.from() && l.holds(other) &&
		(l.Kind == "headings" || l.Items[len(l.Items)-1].From <= other.from())
}

// hasIn says whether another list only stands within its things, from the first on: the "Price:" below each point.
func (l textList) hasIn(other textList) bool {
	if other.from() < l.from() {
		return false
	}
	n := 0
	for _, it := range other.Items {
		if slices.ContainsFunc(l.Items, func(a textItem) bool { return a.From < it.From && it.From < a.To }) {
			n++
		}
	}
	return 4*n >= 3*len(other.Items)
}

func sameList(a, b textList) bool {
	return a.from() == b.from() && a.to() == b.to() && a.Kind == b.Kind
}

// crosses says whether two lists stand in the same place without one being in a thing of the other.
func (l textList) crosses(other textList) bool {
	return l.from() < other.to() && other.from() < l.to() && !l.holds(other) && !other.holds(l)
}

// equalThings says whether it's a list of equal things and not of the same one: no single thing holds most of it (ten
// chapters of a text, of which the last holds the table it's about), and more than half of them differ.
func equalThings(s string, l textList) bool {
	most, all := 0, 0
	texts := map[string]bool{}
	for _, it := range l.Items {
		most, all = max(most, it.To-it.From), all+it.To-it.From
		texts[s[it.From:it.To]] = true
	}
	return 2*len(texts) > len(l.Items) && (all < 2000 || float64(most) <= pileShare*float64(all))
}

// late says whether a list's things begin too late: what stands above the first of them is no order but the beginning of that thing,
// so that each has the next one's beginning at its end. "Tent" above "Price: 10", "Jazz night" above "March 3, 7 pm", a quote above
// "- who said it", a mail above its "Order 4711". An order is told from that by how it ends, since the lines above the others are all
// of a kind. Where it may be either it's late as well: whatever a model says of a list, nobody goes over where it's cut. from is the
// line that the first of them begins on, and parted that each is a paragraph, so that plainLists finds them.
func (l textList) late(lines []textLine) (from int, late, parted bool) {
	made, n := strings.Split(l.looks, "\x00"), len(l.Items)
	if l.Kind != "numbers" && l.Kind != "labels" && l.Kind != "points" || l.Kind == "numbers" && made[1] != "0" {
		return 0, false, false
	}
	at, dates := make([]int, 0, n), 0
	for i := 0; i < len(lines) && len(at) < n; i++ {
		if lines[i].to < l.Items[len(at)].From {
			continue
		}
		if at = append(at, i); isDate(lines[i].s) {
			dates++
		}
	}
	first, err := strconv.Atoi(l.Items[0].ID)
	counted := l.Kind == "numbers" && err == nil && first <= 1 && 2*dates < n // "Mail 1", "Mail 2": those are the things
	always := counted && made[3] == ""                                        // and "1." begins one wherever it stands
	if always && !l.weak {
		return 0, false, false
	}
	// What stands above each, the last line with something on it, and how many lines and paragraphs each has.
	up, long, parts := make([]int, n), make([]int, n), make([]int, n)
	for k := range n {
		up[k] = at[k] - 1
		for up[k] >= 0 && (lines[up[k]].blank() || partingLine(lines[up[k]].s) || mailMarkRe.MatchString(lines[up[k]].s)) {
			up[k]--
		}
		for i := at[k]; i < len(lines) && lines[i].from < l.Items[k].To; i++ {
			if lines[i].blank() || partingLine(lines[i].s) {
				continue
			}
			if long[k]++; i == at[k] || lines[i-1].blank() || partingLine(lines[i-1].s) {
				parts[k]++
			}
		}
	}
	others := func(is func(k int) bool) (m int) { // how many of the others are so, each with what stands above the next one
		for k := range n - 1 {
			if is(k) {
				m++
			}
		}
		return m
	}
	last, headed := n-1, func(k int) bool { return up[k] >= 0 && pileHeadingRe.MatchString(lines[up[k]].s) }
	if up[0] < 0 || lines[up[0]].fence != lines[at[0]].fence || headed(0) {
		each := l.weak && headed(0) && 4*others(func(k int) bool { return headed(k + 1) }) >= 3*last // "### Mia Berg" above each "Place 1 (of 20)"
		return max(0, up[0]), each, each
	}
	title := func(i int) bool { // a line that can be a name
		s := strings.TrimLeft(lines[i].s, "*_\"'“„«( ")
		r, _ := utf8.DecodeRuneInString(s)
		return endsLike(s) == 0 && len(strings.Fields(s)) < 9 && !unicode.IsLower(r) && !pointRe.MatchString(lines[i].s) && !pileLabelRe.MatchString(lines[i].s)
	}
	below, right := up[0] == at[0]-1, others(func(k int) bool { return up[k+1] == at[k+1]-1 })           // right below a line
	inside := below && 4*right >= 3*last && 4*others(func(k int) bool { return parts[k] > 1 }) >= 3*last // and with empty lines between them
	if always && !inside {
		return 0, false, false
	}
	counted = counted && !(l.weak && inside) // "Place 1 (of 20)" in the middle of a paragraph begins nothing
	alike := 4*others(func(k int) bool { return endsLike(lines[up[k+1]].s) == endsLike(lines[up[0]].s) }) >= last
	more := others(func(k int) bool { return parts[k] > parts[last] }) == last // each has a paragraph that the last one hasn't
	with, named := others(func(k int) bool { return long[k] > 1 }), others(func(k int) bool { return long[k] > 1 && title(up[k+1]) })
	names := title(up[0]) && lines[up[0]].from > 0 && !counted // what may be a name stands above the first as well, and it isn't all that does
	either := !counted && !isOrder(lines[up[0]].s)             // nothing says that the line above the first is what's to be done
	for from = up[0]; from > 0 && !lines[from-1].blank() && !partingLine(lines[from-1].s) && lines[from-1].fence == lines[from].fence; from-- {
	}
	switch {
	case inside:
		sure := more || names && 4*named >= 3*last
		return from, alike && (more || either), sure && others(func(k int) bool { return parts[k] == 2 && long[k] < pileLeast }) == last
	case below && 4*right >= 3*last: // no empty line anywhere, or towns with some points below each
		longer := others(func(k int) bool { return long[k] > long[last] }) == last
		if s := lines[up[0]].s; l.weak && with == last && !orderRe.MatchString(s) && !asksRe.MatchString(s) && (made[3] == "" || !strings.Contains(oneWord(strings.ToLower(s)), oneWord(made[3]))) {
			longer = longer || others(func(k int) bool { return endsLike(lines[up[k+1]].s) == endsLike(s) }) == last // counted or not: it ends as those above the others do, and speaks of none of them
		}
		return from, alike && (longer || either && with == last) || names && with > 1 && with == named, false
	case !below && 4*right <= last: // a name is a paragraph by itself
		two := others(func(k int) bool { return parts[k] == 2 }) == last
		return from, title(up[0]) && (more || two && !counted) && others(func(k int) bool { return parts[k] > 1 && title(up[k+1]) && lines[up[k+1]-1].blank() }) == last, false
	}
	return 0, false, false
}

// endsLike is how a line ends: like a sentence, with a colon, or like a name (0).
func endsLike(line string) rune {
	switch s := strings.TrimRight(line, "*_\"'”“’») "); {
	case strings.HasSuffix(s, ":"):
		return ':'
	case strings.HasSuffix(s, ".") || strings.HasSuffix(s, "!") || strings.HasSuffix(s, "?") || strings.HasSuffix(s, "…"):
		return '.'
	}
	return 0
}

// isDate is whether the number that a line begins with is a day's: "March 3, 7 pm", "4. März", "Posted on May 1", "3 de mayo".
func isDate(line string) bool {
	m := pileNumberRe.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	before, after := strings.Fields(m[4]), strings.Fields(m[7])
	if len(after) > 1 && (after[0] == "de" || after[0] == "of") {
		after = after[1:]
	}
	month := func(w string) bool {
		w = strings.ToLower(strings.Trim(w, ".,;:"))
		return monthOf(w) > 0 || w == "mär" || w == "okt" || w == "dez"
	}
	return len(before) > 0 && month(before[len(before)-1]) || len(after) > 0 && month(after[0])
}

// ---------- things with numbers, and headings ----------

// numberRun is a run of numbers that goes up, as far as it has got.
type numberRun struct {
	lines, ns []int
	next      int
	key       string
	apart     int      // how many of its lines stand after an empty one, the first left out
	word      string   // of numbers with nothing around them: the word after the first, "March"
	dates     bool     // its first is a day of a month
	mixed     bool     // and it isn't the same after all of them
	lost      bool     // some of its lines can't be told from pieces of a text
	weak      bool     // some of its lines are (numberLine)
	around    bool     // it went on after others like it, which stand within one of its things
	both      []twoWay // numbers it has that would have been another one's next as well
}

// twoWay is a number that two runs could have had: a "4." after the third step of the third recipe.
type twoWay struct {
	other *numberRun
	n     int
}

// unsure says whether one of its numbers may well be another run's, and in which line that one begins: it still waits
// for the number at the end, and there are lists within lists, or it has only got to its first. Else it had just ended
// before this one began.
func (r *numberRun) unsure() (from int, is bool) {
	from = r.lines[0]
	for _, b := range r.both {
		if b.other.next == b.n && (b.other.around || r.around || len(b.other.ns) == 1) {
			from, is = min(from, b.other.lines[0]), true
		}
	}
	return from, is
}

// numberLists finds the lines that begin with a number which goes up from one to the next. What's like them within a
// thing (a mail that holds a numbered list itself) begins at 1 again, and ends when the outer number goes on.
//
// Numbers may jump: rooms 101 to 116, 201 to 216. Such a line begins a thing unless the list goes on after it where it was, as
// it does after a mail with "2024. A good year" in it. And where each has its word, "Ticket 1230", they may stand in any order.
// Until Dec 29 2026 what came after a jump was swallowed by the thing before it, 32 of 48 rooms.
func numberLists(lines []textLine, least int) []textList {
	var all []numberLine
	alike := map[string][]int{} // where the lines of a make stand in it
	for i, l := range lines {
		if l.fence < 0 {
			continue
		}
		m := pileNumberRe.FindStringSubmatch(l.s)
		if m == nil {
			continue
		}
		if m[2] == "" && m[4] != "" && (m[6] == "" && m[7] != "" && !startsWithMark(m[7]) || m[3] == "" && m[6] == "." && m[7] == "") {
			continue // "I bought 5 apples", "There were 5."
		}
		if m[6] == "" && m[4] == "" && muchRe.MatchString(m[7]) {
			continue // "- 250 g butter"
		}
		weak := onlyNoted(m) || strings.Contains(m[4], "-")
		if weak && m[1] != "" {
			continue // it's a piece of what stands above it
		}
		x := numberLine{line: i, level: len(strings.TrimSpace(m[2])), worded: m[4] != "" || m[2] != "", date: isDate(l.s), weak: weak}
		x.n, _ = strconv.Atoi(m[5])
		x.bare = m[2] == "" && m[3] == "" && m[4] == "" && m[6] == "" && m[7] != "" && !startsWithMark(m[7]) && !strings.Contains(l.s, m[5]+"\t") // "5 apples": only one after the other
		x.apart = i == 0 || lines[i-1].blank()
		x.key = strings.Join([]string{m[1], strconv.Itoa(x.level), m[3], strings.ToLower(strings.TrimSpace(m[4])), m[6], strconv.Itoa(l.fence)}, "\x00")
		if x.bare { // "9 March: …" and "20 March: …" are alike, "5 apples" and "20 eggs" aren't
			x.next, _, _ = strings.Cut(strings.ToLower(m[7]), " ")
		}
		x.nth = len(alike[x.key])
		alike[x.key] = append(alike[x.key], len(all))
		all = append(all, x)
	}
	open := map[string][]*numberRun{} // the runs under way with lines of that make, one within the other
	var runs []*numberRun
	var left []leftLine
	kind := map[string]int{} // a heading's level, 0 for none
	for k, x := range all {
		i, n, bare, level, key := x.line, x.n, x.bare, x.level, x.key
		st := open[key]
		at := len(st) - 1
		for ; at >= 0 && st[at].next != n; at-- {
		}
		if top := len(st) - 1; at < 0 && !bare && n > 1 && top >= 0 && (n > st[top].next && n <= st[top].next+pileGap && !x.strange(st[top]) || n == st[top].next-1 && len(st[top].ns) > 2) {
			at = top // a number is missing, or there twice
		} else if at < 0 && n > 1 && top == 0 && n > st[0].next && x.jumps(all, alike[key], st[0]) {
			at = 0
		}
		switch {
		case at >= 0:
			r := st[at]
			for _, o := range st[max(0, at-20):at] {
				if o.next == n {
					r.both = append(r.both, twoWay{o, n})
				}
			}
			r.lines, r.ns, r.next, r.around = append(r.lines, i), append(r.ns, n), n+1, r.around || at < len(st)-1
			if x.apart {
				r.apart++
			}
			r.mixed, r.weak = r.mixed || x.next != r.word, r.weak || x.weak
			open[key] = st[:at+1]
		case n <= 1 || len(st) == 0 && !bare:
			r := &numberRun{lines: []int{i}, ns: []int{n}, next: n + 1, key: key, word: x.next, dates: x.date, weak: x.weak}
			runs, open[key] = append(runs, r), append(st, r)
		default:
			l := leftLine{k: k, in: topRun(st)}
			if l.in != nil {
				l.far, l.unlike = n > l.in.next, x.apart != l.in.mostApart() || x.strange(l.in)
			}
			left = append(left, l)
		}
		kind[key] = level
	}
	runs = inAnyOrder(lines, runs, all, alike, left)
	var others []otherLine
	for i, l := range lines {
		m, loose := otherNumberRe.FindStringSubmatch(l.s), false
		if m == nil && !toldOfRe.MatchString(l.s) {
			m, loose = looseNumberRe.FindStringSubmatch(l.s), true
		}
		if m != nil && l.fence >= 0 {
			before, behind, _ := strings.Cut(l.s, m[3])
			o := otherLine{line: i, level: len(m[1]), word: oneWord(strings.ToLower(strings.TrimSpace(m[2]))), made: strings.TrimSpace(before) + firstRune(behind), loose: loose}
			o.n, _ = strconv.Atoi(m[3])
			others = append(others, o)
		}
	}
	headed := make([]int8, len(lines)) // whether a line may be a heading is asked once: a manual has thousands of short lists
	heads := func(i int) bool {
		if headed[i] == 0 {
			if headed[i] = -1; headsOthers(lines[i].s) {
				headed[i] = 1
			}
		}
		return headed[i] > 0
	}
	var out []textList
	for _, r := range runs {
		if len(r.lines) < least {
			if strings.Split(r.key, "\x00")[3] == "" { // where they have nothing but numbers, those at either end that are made otherwise aren't found
				continue
			}
			r.weak = true // it's one only with what fill takes in
		}
		if r.fill(lines, others, least); len(r.lines) < least {
			continue
		}
		end, last := len(lines), r.lines[len(r.lines)-1] // or where a list goes on in which this one stands: "2. The texts: 1. …" and then "3."
		for _, o := range runs {
			if k, _ := slices.BinarySearch(o.lines, last+1); o.lines[0] < r.lines[0] && k < len(o.lines) {
				end = min(end, o.lines[k])
			}
		}
		for _, o := range runs { // or at the heading of the next one right below it: "Mains:" and 1 again
			if i := o.lines[0] - 1; o.key == r.key && i > last && heads(i) {
				end = min(end, i)
			}
		}
		l := textList{Kind: "numbers", looks: r.key, Items: thingsAt(lines[:end], r.lines, kind[r.key]), weak: r.weak, hides: r.weak && r.hides(lines)}
		if from, is := r.unsure(); is || r.lost { // all that counts of it is where it stands
			out = append(out, textList{Items: []textItem{{From: lines[from].from, To: l.to()}}, unsure: true})
			continue
		}
		up := slices.IsSortedFunc(r.ns, func(a, b int) int { return a - b }) && len(slices.Compact(slices.Clone(r.ns))) == len(r.ns)
		for k := range l.Items {
			if m := pileNumberRe.FindStringSubmatch(lines[r.lines[k]].s); m != nil {
				l.Items[k].Name, l.Items[k].ID = strings.TrimSpace(strings.TrimSpace(m[4])+" "+m[5]), m[5]
			} else { // "7.Why"
				l.Items[k].ID = strconv.Itoa(r.ns[k])
				l.Items[k].Name = l.Items[k].ID
			}
			if up {
				l.Items[k].N, l.Numbered = r.ns[k], true
			}
		}
		out = append(out, l)
	}
	return out
}

// numberLine is a line that begins with a number.
type numberLine struct {
	line, n, level int
	nth            int    // which it is of the lines of its make
	key            string // what it's made like: its marks, its word, its indent
	next           string // of one with nothing but the number: the word after it
	bare           bool
	worded         bool // "Room 201", or a heading: it's no line of a text
	apart          bool // it stands after an empty line
	date           bool // it's a day of a month
	// weak: nothing but a note behind its number shows that it begins something, "Mail 1 (Mia Berg):", or its word has a hyphen. Such a line stands
	// within things as often, "Place 1 (of 20)", so a list of them counts only where nothing speaks against it.
	weak bool
}

// strange is whether a number above the one that's due, 15 after 6, is none that jumps but a piece of the sixth thing: "15. March
// is too late for me", on a line of its own.
func (x numberLine) strange(r *numberRun) bool {
	return !x.worded && (x.date && !r.dates || len(r.ns) > 2 && x.apart != r.mostApart())
}

// jumps says whether a list goes on with this line though its number is far from the one that's due: when the number that's due
// doesn't come any more (alike is the lines of its make), and the line looks like those before it.
func (x numberLine) jumps(all []numberLine, alike []int, r *numberRun) bool {
	if len(r.ns) < 3 && !x.worded || x.bare && (r.mixed || x.next != r.word) || x.strange(r) {
		return false
	}
	for _, at := range alike[x.nth+1 : min(len(alike), x.nth+1+pileFar)] {
		if o := all[at]; o.n >= r.next && o.n <= r.next+pileGap { // it goes on where it was, so this one stands in a thing
			return false
		}
	}
	return x.worded || x.apart == r.mostApart()
}

// mostApart is whether most things of a list stand after an empty line, the first left out: the request stands before that.
func (r *numberRun) mostApart() bool { return 2*r.apart > len(r.lines)-1 }

var (
	// otherNumberRe is a number at the beginning of a line with any word before it and any mark behind it: "SMS 6:", "7)", "7.Why", or a note
	// in brackets: "Mail 6 (urgent):".
	otherNumberRe = regexp.MustCompile(`^ {0,3}(#{0,6})[ \t]*[^\p{L}\p{N}\s|#]{0,6}((?:\p{L}[\p{L}'’-]*[ .] ?){0,3}?)#?(\d{1,4})(?:[.:)\]*](?:[^\d]|$)|[ \t]+` + bracketName + `)`)
	// looseNumberRe is one behind a word, whatever follows it: "Mail 6, Mia Berg:", "Mail 6 from Mia:", "Mail 6(Mia):".
	looseNumberRe = regexp.MustCompile(`^ {0,3}(#{0,6})[ \t]*[^\p{L}\p{N}\s|#]{0,6}((?:\p{L}[\p{L}'’-]*[ .] ?){1,3}?)#?(\d{1,4})(?:[^\d]|$)`)
	// toldOfRe is a sentence about one of them: "Mail 12 is done already."
	toldOfRe = regexp.MustCompile(`^[^\d]*\d+ +\p{Ll}[^:]*[.!?]$`)
)

// otherLine is a line that begins with a number, made in any way (otherNumberRe, looseNumberRe).
type otherLine struct {
	line, level, n int
	word, made     string // and that word with the marks around the number
	loose          bool   // no mark parts its number from what follows: only the list's own word shows that it's one of its things
}

// fill takes in the things whose numbers are missing in the list since they're made a little otherwise: the "SMS 6" between the mails 5
// and 7, "7)" or "7.Why" between "6." and "8.", "Mail 6, Mia Berg:". They stand where they should, as the others do. The sixth point in a mail is
// none. At either end only the list's own word shows it, or its own marks: "Mail 9:" below "Mail 8 (Mia Berg):" would be a piece of that one, and
// nobody would answer it.
func (r *numberRun) fill(lines []textLine, others []otherLine, least int) {
	apart, made := r.mostApart(), strings.Split(r.key, "\x00")
	word, marks, sorted := oneWord(made[3]), strings.TrimSpace(made[2])+firstRune(made[4]), slices.IsSorted(r.ns)
	between := func(from, to int) (in []otherLine) { // what may be one of them there
		at, _ := slices.BinarySearchFunc(others, from+1, func(o otherLine, line int) int { return o.line - line })
		for _, o := range others[at:min(len(others), at+pileFar)] {
			if o.line >= to {
				break
			}
			if lines[o.line].fence == lines[r.lines[0]].fence && strconv.Itoa(o.level) == made[1] && (o.word == "") == (word == "") {
				in = append(in, o)
			}
		}
		return in
	}
	// finds is the line between those two with the number n, or the first with the list's own word and another number that may stand there,
	// up to most; -1 for none.
	finds := func(n, most, from, to int) (line, number int) {
		in, inside := between(from, to), from >= 0 && to < len(lines)
		its := func(o otherLine) bool { // with nothing but numbers a list goes on at either end with what has its marks: "10." below " 9."
			return o.word == word && (inside || word != "" || r.weak || o.made == marks)
		}
		if k := slices.IndexFunc(in, its); word != "" && to == len(lines) && k >= 0 && in[k].n == n-1 && !in[k].loose && lines[in[k].line-1].blank() == apart {
			return in[k].line, n - 1 // the last one's number is there twice
		}
		own, another, pieces := []int{}, -1, false
		for k, o := range in {
			if o.n != n || from >= 0 && lines[o.line-1].blank() != apart {
				continue
			}
			before, after := 0, 0 // the numbers of its like around it: where the list has those already, it's a piece of another one
			for _, x := range in[:k] {
				if x.made == o.made {
					before = x.n
				}
			}
			for _, x := range slices.Backward(in[k+1:]) {
				if x.word == o.word {
					after = x.n
				}
			}
			switch piece := before == n-1 && slices.Contains(r.ns, before) || after == n+1 && slices.Contains(r.ns, after); {
			case its(o) && piece:
				pieces = true
			case its(o):
				own = append(own, o.line)
			case !piece && another < 0 && !o.loose:
				another = o.line
			}
		}
		switch {
		case inside && (len(own) > 1 || len(own) == 0 && pieces):
			r.lost = true // it's one of those, or none
			return -1, 0
		case len(own) > 0 && from < 0: // the nearest
			return own[len(own)-1], n
		case len(own) > 0:
			return own[0], n
		case inside && another >= 0:
			return another, n
		}
		if from < 0 { // above the first it's the nearest, with a number below its own
			slices.Reverse(in)
			n, most = max(0, n-pileGap), n-1
		}
		for _, o := range in {
			if word == "" || !its(o) {
				continue
			}
			if o.n > n && o.n <= most && !slices.Contains(r.ns, o.n) && (from < 0 || lines[o.line-1].blank() == apart) {
				return o.line, o.n
			}
			break
		}
		return -1, 0
	}
	for k := 0; k+1 < len(r.ns); k++ {
		n, most := r.ns[k]+1, r.ns[k+1]-1
		if !sorted { // the tickets 1230, 1105 and 1199: it may be any other
			n, most = -1, 9999
		}
		if n > most {
			continue
		}
		if i, its := finds(n, most, r.lines[k], r.lines[k+1]); i >= 0 {
			r.lines, r.ns = slices.Insert(r.lines, k+1, i), slices.Insert(r.ns, k+1, its)
		}
	}
	if 2*len(r.ns) < least { // the steps of a recipe, of which a text may have thousands
		return
	}
	for k := 0; k+1 < len(r.ns) && r.weak && word != ""; k++ { // "Mail 5: …" right behind "Mail 5 (Mia Berg): …": it's there twice
		in := slices.DeleteFunc(between(r.lines[k], r.lines[k+1]), func(o otherLine) bool { return o.word != word })
		if len(in) == 1 && in[0].n > 1 && (in[0].n == r.ns[k] || in[0].n == r.ns[k+1]) && lines[in[0].line-1].blank() == apart {
			r.lines, r.ns = slices.Insert(r.lines, k+1, in[0].line), slices.Insert(r.ns, k+1, in[0].n)
		}
	}
	for {
		last := len(r.ns) - 1
		i, its := finds(r.ns[last]+1, r.ns[last]+pileGap, r.lines[last], len(lines))
		if i < 0 {
			break
		}
		r.lines, r.ns = append(r.lines, i), append(r.ns, its)
	}
	for r.ns[0] > 1 && r.lines[0] > 0 && lines[r.lines[0]-1].blank() == apart { // above the first of all stands the request
		i, its := finds(r.ns[0]-1, 0, -1, r.lines[0])
		if i < 0 {
			break
		}
		r.lines, r.ns = slices.Insert(r.lines, 0, i), slices.Insert(r.ns, 0, its)
	}
	if !r.weak || least < 2 || word == "" {
		return
	}
	last := len(r.lines) - 1
	for _, o := range others { // one that's left: "Mail 5, as I said: …" in the seventh, or "Mail 10 (Mia Berg):" below "E-Mail 9 (Ben Lund):"
		if _, its := slices.BinarySearch(r.lines, o.line); its || o.line < r.lines[0] || o.word != word {
			continue
		}
		stands := lines[o.line-1].blank() == apart
		if o.line > r.lines[last] { // the next of its like: what's after that is another list's
			r.lost = r.lost || stands && (o.n == r.ns[last] || o.n == r.ns[last]+1)
			break
		}
		r.lost = r.lost || stands
	}
}

// hides is whether one of its things may stand within another, or above the first, with no number that anybody could find: nobody would answer
// that one. One with more paragraphs than any other, right before a number that's missing, may be two of them. And where each is a line, the
// days of April go on right below those of March.
func (r *numberRun) hides(lines []textLine) bool {
	if first, last := r.lines[0], r.lines[len(r.lines)-1]; last-first == len(r.lines)-1 && last+1 < len(lines) && pileNumberRe.MatchString(lines[last+1].s) {
		return true
	}
	most, before := 0, 0 // paragraphs of those with the next number right behind them, and of those before a missing one
	for k := range len(r.lines) - 1 {
		n := 0
		for i := r.lines[k]; i < r.lines[k+1]; i++ {
			if !lines[i].blank() && (i == 0 || lines[i-1].blank()) {
				n++
			}
		}
		if r.ns[k+1] > r.ns[k]+1 {
			before = max(before, n)
		} else {
			most = max(most, n)
		}
	}
	return r.ns[0] == 2 || r.mostApart() && most > 0 && before > most
}

func firstRune(s string) string {
	_, n := utf8.DecodeRuneInString(s)
	return s[:n]
}

// oneWord is the word before a number, where people write it in several ways: "E-Mail", "Email" and "Mail" are one.
func oneWord(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "-", ""), "email", "mail")
}

// headsOthers is whether a line may be the heading of those after it: a few words with a colon behind them, or in bold.
func headsOthers(line string) bool {
	line = strings.TrimSpace(line)
	first, _ := utf8.DecodeRuneInString(line)
	bold := len(line) > 4 && strings.HasPrefix(line, "**") && strings.HasSuffix(line, "**")
	return len(strings.Fields(line)) < 7 && !unicode.IsLower(first) && (bold || strings.HasSuffix(strings.TrimRight(line, "*_ "), ":"))
}

// topRun is the innermost of the lists under way.
func topRun(st []*numberRun) *numberRun {
	if len(st) == 0 {
		return nil
	}
	return st[len(st)-1]
}

// numbers is those of a list, none when there is none.
func (r *numberRun) numbers() []int {
	if r == nil {
		return nil
	}
	return r.ns
}

// leftLine is a line of a list's make that it had no place for: its number is another than the one that's due.
type leftLine struct {
	k      int        // in all lines with numbers
	in     *numberRun // the list under way
	far    bool       // the number is far above it, like the year in a mail
	unlike bool       // and it doesn't stand as the others do, after an empty line or right below another
}

// inAnyOrder sees to the lines that were left out. One whose number is far above the one that's due is a piece of a thing when
// the list goes on after it, or when it stands otherwise than the things do. For any other, all lines of that make are one list
// in no order: when they have a word before their numbers, "Ticket 1230", "Ticket 1199", or when nothing else stands between
// them. Else nobody can say whose they are, and there's no list there (unsure).
func inAnyOrder(lines []textLine, runs []*numberRun, all []numberLine, alike map[string][]int, left []leftLine) (out []*numberRun) {
	var orders []int // the lines that say what's to be done
	for i, l := range lines {
		if len(left) > 0 && isOrder(l.s) {
			orders = append(orders, i)
		}
	}
	odd := map[string]bool{}
	for _, l := range left {
		x := all[l.k]
		if _, has := slices.BinarySearch(l.in.numbers(), x.n); has {
			if k, _ := slices.BinarySearch(orders, l.in.lines[len(l.in.lines)-1]); k < len(orders) && orders[k] < x.line {
				continue // "Mail 3: he's a friend of mine", below what's to be done: it's said of the third
			}
		}
		odd[x.key] = odd[x.key] || !x.bare && !(l.far && !x.worded && (l.unlike || l.in.lines[len(l.in.lines)-1] > x.line))
	}
	done := map[string]bool{}
	for _, r := range runs {
		if !odd[r.key] {
			out = append(out, r)
			continue
		}
		if done[r.key] {
			continue
		}
		done[r.key] = true
		one, seen, only := &numberRun{key: r.key}, map[int]bool{}, true
		for i, k := range alike[r.key] {
			one.lines, one.ns, one.weak = append(one.lines, all[k].line), append(one.ns, all[k].n), one.weak || all[k].weak
			if seen[all[k].n] = true; i > 0 && all[k].apart {
				one.apart++
			}
			for j := one.lines[max(0, i-1)] + 1; j < one.lines[i]; j++ {
				only = only && lines[j].blank()
			}
		}
		one.next = one.ns[len(one.ns)-1] + 1
		if one.lost = 10*len(seen) < 8*len(one.ns) || !only && !all[alike[r.key][0]].worded; one.lost && one.weak {
			continue // "Room 12 (sea view)" in each of them, and something else shows the things
		}
		out = append(out, one)
	}
	return out
}

// startsWithMark says whether what comes after a number is parted from it by a mark, "Text 3 – On the hill", or is a name in brackets
// (namedRe).
func startsWithMark(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return strings.ContainsRune("-–—:|=*~>", r) || namedRe.MatchString(s)
}

// bracketName is a name or a note in brackets that are closed, with a colon, a dash or the end of the line right behind them. It may be
// as long as it likes: a thing that isn't seen is swallowed by the one before it.
const bracketName = `(?:\(((?:[^()]|\([^()]*\))+)\)|\[((?:[^\[\]]|\[[^\[\]]*\])+)\])[*_]{0,3}(?:\s*[:–—-]|\s*$)`

// namedRe is that behind a thing's number: "Email 1 (Mia Berg): Hi, …". In "In 2024 (the first good year) we …" the sentence goes on.
var namedRe = regexp.MustCompile(`^` + bracketName)

// onlyNoted is whether nothing but such a note parts a number from its words, "Mail 1 (Mia Berg): Hi": not the full stop in "1. (Mia Berg)". m is
// what pileNumberRe finds.
func onlyNoted(m []string) bool {
	return m[2]+m[6] == "" && (m[4] != "" || m[3] == "") && namedRe.MatchString(m[7])
}

// personName is what somebody is called, each word with a capital: "Mia Berg", also "Anna van der Berg" and "Dr. Lena Roth".
const personName = `\p{Lu}[\p{L}'’.-]*(?: (?:(?:van|von|de|der|den|del|della|di|da|do|dos|das|du|la|le|el|al|bin|ten|ter|zu|y|e|af|av) ){0,2}\p{Lu}[\p{L}'’.-]*){0,3}`

// fromFirstRe is who a thing is from, where it begins with that: "(Mia Berg): Hi, …" behind its number, "Mia Berg: Hi", "from Mia Berg: Hi",
// "Mia Berg <mia@…>", "Mia Berg wrote: Hi".
var fromFirstRe = regexp.MustCompile(`^[\s*_"“>-]*(?:(?i:from|von|de|da|van) )?(?:[(\[](` + personName + `)(?:\s*[)\],;<]|\s+[–—-]\s)|(` + personName + `)(?: (?:wrote|writes|says|said|asks|schrieb|schreibt|sagt|fragt|a écrit|écrit|escribió|escribe|ha scritto|scrive|schreef|schrijft))?[*_]{0,3}(?:\s*[:<(]|\s+[–—-]\s))`)

// headingLists finds headings of one level with nothing above them in between: sections that have names and no numbers.
// When most of that level stand in twos and threes, what's above them is a piece of theirs, and they are none. Neither
// are those above others that were there before them and are more: titles in the texts under those.
func headingLists(lines []textLine, held []bool, least int) []textList {
	var out []textList
	for level := 1; level <= 6; level++ {
		var at []int
		var runs [][]int
		short, before, under := 0, 0, 0 // of a lower level, before the first of these and under them
		end := func() {
			if len(at) >= least && (before == 0 || under <= len(at)) {
				runs = append(runs, at)
			} else {
				short += len(at)
			}
			at, before, under = nil, 0, 0
		}
		for i, l := range lines {
			m := pileHeadingRe.FindStringSubmatch(l.s)
			switch {
			case l.fence < 0 || m == nil:
			case len(m[1]) < level:
				end()
			case len(m[1]) == level && !held[i]:
				at = append(at, i)
			case len(m[1]) > level && len(at) == 0:
				before++
			case len(m[1]) > level:
				under++
			}
		}
		end()
		for _, at := range runs {
			if len(at) <= short {
				continue
			}
			l := textList{Kind: "headings", looks: strconv.Itoa(level), Items: thingsAt(lines, at, level)}
			for k, i := range at {
				l.Items[k].Name = strings.TrimSpace(strings.TrimRight(pileHeadingRe.FindStringSubmatch(lines[i].s)[2], "# "))
			}
			out = append(out, l)
		}
	}
	return out
}

// thingsAt cuts out the things that begin at those lines, of which each goes to the next one or the end of the block it's
// in. A heading in one (of its own level or above, for headings) is a piece of it when many of them have such: articles
// with their titles. A rare one may begin what's meant for those after it, "# The ones from abroad", so it's noted (Next).
// The last one has nothing after it that shows where it ends, so such a heading does it, and it gets no more paragraphs
// than the longest of the others: a line like "Answer all of them in German" at the end of a request is meant for every
// one of them. When the others aren't all as long, it may be the longest itself, so what follows is noted (More).
func thingsAt(lines []textLine, at []int, level int) []textItem {
	out := make([]textItem, len(at))
	few, most, with, last := 0, 1, 0, len(at)-1
	for k, i := range at {
		next := len(lines)
		if k < last {
			next = at[k+1]
		}
		it := textItem{From: lines[i].from, To: lines[i].to, N: k + 1}
		own := 3*with > last // headings are pieces of these things
		paragraphs := 1
		for j := i + 1; j < next; j++ {
			l := lines[j]
			if lines[i].fence > 0 && l.fence != lines[i].fence {
				break // the block of data it stands in is over
			}
			if m := pileHeadingRe.FindStringSubmatch(l.s); m != nil && it.Next == 0 && l.fence == lines[i].fence && (level == 0 || len(m[1]) <= level) {
				if it.Next = l.from; k == last && !own {
					break
				}
			}
			if l.blank() {
				continue
			}
			if lines[j-1].blank() && l.fence == lines[i].fence {
				paragraphs++
			}
			if k < last || paragraphs <= most {
				it.To = l.to
			} else if few < most {
				it.More = l.to
			}
		}
		if k < last {
			if most = max(most, paragraphs); few == 0 || paragraphs < few {
				few = paragraphs
			}
			if it.Next > 0 {
				with++
			}
		}
		out[k] = it
	}
	for k := range out {
		if 3*with > last || k == last {
			out[k].Next = 0
		}
	}
	return out
}

// ---------- tables ----------

// rowLists finds the rows of tables, in Markdown.
func rowLists(s string, lines []textLine, least int) []textList {
	var out []textList
	for i := 0; i < len(lines); i++ {
		j := i
		for j < len(lines) && lines[j].fence >= 0 && lines[j].fence == lines[i].fence && strings.HasPrefix(strings.TrimSpace(lines[j].s), "|") && strings.Count(lines[j].s, "|") > 1 {
			j++
		}
		if j-i < least {
			i = max(i, j-1)
			continue
		}
		l, first := textList{Kind: "rows"}, i
		if i+1 < j && tableCutRe.MatchString(lines[i+1].s) {
			first = i + 2
			l.Head = s[lines[i].from:lines[i+1].to]
		}
		for k := first; k < j; k++ {
			if !tableCutRe.MatchString(lines[k].s) {
				l.Items = append(l.Items, textItem{From: lines[k].from, To: lines[k].to, N: len(l.Items) + 1, Name: rowCells(lines[k].s)[0]})
			}
		}
		if len(l.Items) == 0 {
			i = j - 1
			continue
		}
		head, cells := []string(nil), make([][]string, len(l.Items))
		l.looks = strconv.Itoa(len(rowCells(lines[first].s))) + " " // with no head
		if l.Head != "" {
			head = rowCells(lines[i].s)
			l.looks += alikeText(strings.Join(head, "|"))
		}
		for k, it := range l.Items {
			cells[k] = rowCells(s[it.From:it.To])
		}
		l.Items, cells = onlyThings(l.Items, cells) // "Total" is no customer
		l.giveIDs(head, cells)
		out = append(out, l.namedOnce())
		i = j - 1
	}
	return out
}

// giveIDs notes the number or code each row has of its own, and the name beside it.
func (l *textList) giveIDs(head []string, cells [][]string) {
	c := idColumn(head, cells)
	name := titleColumn(head, cells, c)
	for k := range l.Items {
		if c >= 0 && c < len(cells[k]) {
			l.Items[k].ID = ownID(cells[k][c])
		}
		if name >= 0 && name < len(cells[k]) {
			l.Items[k].Title = cells[k][name]
		}
	}
}

// rowCells is what stands in a row's cells.
func rowCells(row string) []string {
	const bar = "\uE000"
	row = strings.ReplaceAll(strings.TrimSpace(row), `\|`, bar)
	cells := strings.Split(strings.TrimSuffix(strings.TrimPrefix(row, "|"), "|"), "|")
	for i, c := range cells {
		cells[i] = strings.TrimSpace(strings.ReplaceAll(c, bar, "|"))
	}
	return cells
}

// namedOnce leaves out names that don't tell the things apart, or are too long for a name. Names that count 1, 2, 3 are
// numbers.
func (l textList) namedOnce() textList {
	seen, numbers := map[string]bool{}, true
	for i, it := range l.Items {
		n, err := strconv.Atoi(it.Name)
		numbers = numbers && err == nil && n >= 0 && (i == 0 || n == l.Items[i-1].N+1)
		if numbers {
			l.Items[i].N = n
		}
		if it.Name == "" || seen[it.Name] || utf8.RuneCountInString(it.Name) > 60 {
			for k := range l.Items {
				l.Items[k].Name, l.Items[k].N = "", k+1
			}
			return l
		}
		seen[it.Name] = true
	}
	if l.Numbered = numbers; !numbers {
		for k := range l.Items {
			l.Items[k].N = k + 1
		}
	}
	return l
}

// ---------- JSON ----------

// objectLists finds lists written in JSON, and lines that each are an object of it.
func objectLists(s string, least int) []textList {
	var out []textList
	for at, tries := 0, 0; tries < pileLooks; tries++ {
		i := strings.IndexByte(s[at:], '[')
		if i < 0 {
			break
		}
		at += i
		items, end := jsonItems(s[at:])
		if len(items) < least {
			at++ // one within it may be longer
			continue
		}
		l := textList{Kind: "objects"}
		for k, it := range items {
			l.Items = append(l.Items, textItem{From: at + it[0], To: at + it[1], N: k + 1, Name: objectName(s[at+it[0] : at+it[1]])})
		}
		l.objectIDs(s)
		out = append(out, l.namedOnce())
		at += end
	}
	l := textList{Kind: "objects"}
	for _, line := range append(linesOfText(s), textLine{fence: -2}) {
		t := strings.TrimSpace(line.s)
		if strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}") && json.Valid([]byte(t)) {
			l.Items = append(l.Items, textItem{From: line.from, To: line.to, N: len(l.Items) + 1, Name: objectName(t)})
		} else if len(l.Items) > 0 && (t != "" || line.fence == -2) {
			if len(l.Items) >= least {
				l.objectIDs(s)
				out = append(out, l.namedOnce())
			}
			l = textList{Kind: "objects"}
		}
	}
	return out
}

// jsonItems is where the elements of the list stand that s begins with, and where it ends (0: it isn't one).
func jsonItems(s string) (items [][2]int, end int) {
	dec := json.NewDecoder(strings.NewReader(s))
	if t, err := dec.Token(); err != nil || t != json.Delim('[') {
		return nil, 0
	}
	for dec.More() {
		var raw json.RawMessage
		if dec.Decode(&raw) != nil {
			return nil, 0
		}
		to := int(dec.InputOffset())
		items = append(items, [2]int{to - len(raw), to})
	}
	if _, err := dec.Token(); err != nil {
		return nil, 0
	}
	return items, int(dec.InputOffset())
}

// objectIDs notes the number or code each object has of its own: of the fields that are called so, the first that tells nearly
// all of them apart.
func (l *textList) objectIDs(s string) {
	var head []string
	at := make([]map[string]any, len(l.Items))
	for k, it := range l.Items {
		_ = json.Unmarshal([]byte(s[it.From:it.To]), &at[k])
	}
	if len(at) > 0 {
		l.looks = strings.Join(slices.Sorted(maps.Keys(at[0])), "\x00")
		for _, f := range []string{"id", "key", "sku", "number", "no", "nr", "n", "code"} {
			for k := range at[0] {
				if strings.EqualFold(k, f) {
					head = append(head, k)
				}
			}
		}
	}
	cells := make([][]string, len(at))
	for k, o := range at {
		for _, f := range head {
			switch v := o[f].(type) {
			case string:
				cells[k] = append(cells[k], v)
			case float64:
				cells[k] = append(cells[k], strconv.FormatFloat(v, 'f', -1, 64))
			default:
				cells[k] = append(cells[k], "")
			}
		}
	}
	for c := range head {
		one := make([][]string, len(cells))
		for k := range cells {
			one[k] = cells[k][c : c+1]
		}
		if idColumn(nil, one) == 0 {
			for k := range l.Items {
				l.Items[k].ID = ownID(one[k][0])
			}
			return
		}
	}
}

// objectName is what an object calls itself: its number or its name.
func objectName(s string) string {
	var o map[string]any
	if json.Unmarshal([]byte(s), &o) != nil {
		return ""
	}
	for _, k := range []string{"id", "number", "no", "nr", "n", "name", "title", "key"} {
		switch v := o[k].(type) {
		case string:
			return strings.TrimSpace(v)
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
	return ""
}

// ---------- labels ----------

// labelList finds things that each begin with the same word and a colon, as mails do that were pasted from a mail program
// ("From:", "Subject:"), questions with their answers ("Q:", "A:") or products ("Product:", "Price:"). Which word that
// is: the first of those that come about as often as any. Each begins after an empty line, or all have the same words in
// the same order.
func labelList(lines []textLine) (l textList, ok bool) {
	at, on := map[string][]int{}, make([]string, len(lines)) // the lines of each label, and the label of each line
	var labels []string
	for i, l := range lines {
		m := pileLabelRe.FindStringSubmatch(l.s)
		if m == nil || l.fence < 0 {
			continue
		}
		label := strconv.Itoa(l.fence) + " " + strings.ToLower(m[1])
		if at[label] == nil {
			if labels = append(labels, label); len(labels) > 200 {
				return textList{}, false // no labels, then
			}
		}
		at[label], on[i] = append(at[label], i), label
	}
	most := 0
	for _, a := range at {
		most = max(most, len(a))
	}
	for _, label := range labels {
		a := at[label]
		if len(a) < pileLeast || 5*len(a) < 4*most {
			continue
		}
		quoted, sure := quotedMails(lines, a)
		a = slices.DeleteFunc(slices.Clone(a), func(i int) bool { return quoted[i] })
		apart := 0
		for _, i := range a {
			if i == 0 || lines[i-1].blank() || partingLine(lines[i-1].s) {
				apart++
			}
		}
		var order []string // the labels between one and the next
		for k := range len(a) - 1 {
			order = append(order, strings.Join(slices.DeleteFunc(slices.Clone(on[a[k]+1:a[k+1]]), func(w string) bool { return w == "" }), "\n"))
		}
		if apart < len(a)-1 && len(slices.Compact(order)) > 1 {
			return l, false
		}
		l = textList{Kind: "labels", Items: thingsAt(lines, a, 0)}
		if two, whole := twoInOne(lines, on, a); two && whole && sure {
			return textList{}, false // plainLists has each of them as a paragraph
		} else if two || !sure || len(a) < pileLeast {
			return textList{Items: []textItem{{From: l.from(), To: l.to()}}, unsure: true}, true
		}
		for k, i := range a {
			l.Items[k].Name = strings.TrimSpace(pileLabelRe.FindStringSubmatch(lines[i].s)[2])
			l.Items[k].ID = ownID(l.Items[k].Name)
		}
		_, l.Label, _ = strings.Cut(label, " ")
		l = l.namedOnce()
		l.Numbered = false // "Price: 1" is no number of a thing's
		for k := range l.Items {
			l.Items[k].N = k + 1
		}
		return l, true
	}
	return l, false
}

// twoInOne is whether one of the things that begin on those lines holds another whose first field is empty: after an empty line stands a
// label that most of the others have once, and this one has it before that, too. "Name:" of an entry without its "Company:". on is the label
// of each line, and whole that nearly all things are a paragraph.
func twoInOne(lines []textLine, on []string, at []int) (two, whole bool) {
	once, again, parted := map[string]int{}, map[string]bool{}, 0
	for k, i := range at {
		end := len(lines)
		if k+1 < len(at) {
			end = at[k+1]
		}
		times, blank := map[string]int{}, false
		for j := i + 1; j < end; j++ {
			times[on[j]]++
			again[on[j]] = again[on[j]] || times[on[j]] > 1 && lines[j-1].blank()
			blank = blank || lines[j-1].blank() && !lines[j].blank()
		}
		for label, n := range times {
			if n == 1 {
				once[label]++
			}
		}
		if blank {
			parted++
		}
	}
	for label, is := range again {
		two = two || is && label != "" && 5*once[label] >= 3*len(at)
	}
	return two, 4*parted < len(at)
}

var (
	// mailMarkRe is what a mail program writes above a mail that it quotes or sends on: "-----Original Message-----".
	mailMarkRe = regexp.MustCompile(`^\s*-{2,} ?\p{L}[\p{L} ]*-{2,}\s*$`)
	addressRe  = regexp.MustCompile(`[^\s<>"'(),;:]+@[^\s<>"'(),;:]+`)
	// subjectWords is what a mail program calls what a mail is about.
	subjectWords = []string{"subject", "betreff", "objet", "sujet", "asunto", "oggetto", "onderwerp", "assunto"}
)

// quotedMails is which of the mails that begin on those lines stand in the one above them, as what that one answers. They're below a mail
// program's mark, "-----Original Message-----" or a line of underscores, or go the other way than that one: from whom it went to, to whom it
// came from. sure is false where it may be the next mail of the same person. In a conversation each goes the other way, and none is quoted.
func quotedMails(lines []textLine, at []int) (in map[int]bool, sure bool) {
	head := func(i int) map[string]string { // the lines at its top, "To:" and the like, with what they say; none of a trip from here to there
		says, is := map[string]string{}, false
		for ; i < len(lines); i++ {
			m := pileLabelRe.FindStringSubmatch(lines[i].s)
			if m == nil || says[strings.ToLower(m[1])] != "" { // or the next one's begins right below
				break
			}
			says[strings.ToLower(m[1])], is = m[2], is || slices.Contains(subjectWords, strings.ToLower(m[1]))
		}
		if !is {
			return nil
		}
		return says
	}
	marked := func(i int) bool {
		up := i - 1
		for up >= 0 && lines[up].blank() {
			up--
		}
		return up >= 0 && (mailMarkRe.MatchString(lines[up].s) || partingLine(lines[up].s) && strings.HasPrefix(strings.TrimSpace(lines[up].s), "_") && head(i) != nil)
	}
	in = map[int]bool{}
	if !marked(at[0]) {
		for _, i := range at {
			if marked(i) {
				in[i] = true
			}
		}
	}
	if len(in) > 0 {
		return in, true
	}
	who := func(a, b string) bool { // the same person: by the address, or by the name where one has none
		x, y := strings.ToLower(addressRe.FindString(a)), strings.ToLower(addressRe.FindString(b))
		if x != "" && y != "" {
			return x == y
		}
		a, b = plainWords(addressRe.ReplaceAllString(a, "")), plainWords(addressRe.ReplaceAllString(b, ""))
		return a != "" && a == b
	}
	from := strings.ToLower(pileLabelRe.FindStringSubmatch(lines[at[0]].s)[1])
	was, chain := head(at[0]), false
	for k, i := range at[1:] {
		now, turned := head(i), false
		for to, x := range now {
			turned = turned || to != from && was[to] != "" && who(was[to], now[from]) && who(x, was[from])
		}
		if was = now; turned {
			chain = chain || in[at[k]] // ours, and then theirs: what that one answers, or their next one
			in[i] = true
		}
	}
	if len(in) == len(at)-1 {
		return nil, true
	}
	return in, !chain
}

// ---------- points, lines and paragraphs ----------

// pointLists finds lists with a mark before each point.
func pointLists(lines []textLine, held []bool, least int) []textList {
	var out []textList
	var at, ends []int
	mark, indent := "", 0
	end := func() {
		if len(at) >= least {
			l := textList{Kind: "points", looks: strconv.Itoa(indent) + mark}
			for k, i := range at {
				l.Items = append(l.Items, textItem{From: lines[i].from, To: lines[ends[k]].to, N: k + 1, Name: pointRe.FindStringSubmatch(lines[i].s)[3]})
			}
			out = append(out, l.namedOnce())
		}
		at, ends, mark, indent = nil, nil, "", 0
	}
	begin := func(i int, m []string) { at, ends, mark, indent = append(at, i), append(ends, i), m[2], len(m[1]) }
	for i, l := range lines {
		m := pointRe.FindStringSubmatch(l.s)
		switch {
		case l.fence < 0 || held[i]:
			end()
		case m != nil && (mark == "" || mark == m[2] && indent == len(m[1])):
			begin(i, m)
		case m != nil && len(m[1]) <= indent: // another list
			end()
			begin(i, m)
		case len(at) == 0 || l.blank():
		case strings.HasPrefix(l.s, "  ") || strings.HasPrefix(l.s, "\t") || !lines[i-1].blank() && !pileHeadingRe.MatchString(l.s):
			ends[len(ends)-1] = i // it goes on with that point
		default:
			end()
		}
	}
	end()
	return out
}

// plainLists finds things that nothing marks: a line each, or a paragraph each. What stands before them in the same
// place ("Translate these:") is left out when it ends with a colon; else the model says which is the first.
func plainLists(lines []textLine, held []bool) []textList {
	var out []textList
	for i := 0; i < len(lines); i++ {
		j := i
		for j < len(lines) && !held[j] && lines[j].fence >= 0 && lines[j].fence == lines[i].fence && !pileHeadingRe.MatchString(lines[j].s) {
			j++
		}
		if j > i {
			out = append(out, plainIn(lines[i:j])...)
			i = j - 1
		}
	}
	return out
}

func plainIn(lines []textLine) []textList {
	var blocks [][]textLine // what stands between two empty lines
	rules, start, often := "", 0, map[string]int{}
	for i := 0; i <= len(lines); i++ {
		if i < len(lines) && !lines[i].blank() && !partingLine(lines[i].s) {
			continue
		}
		if i > start {
			blocks = append(blocks, lines[start:i])
		}
		if i < len(lines) && partingLine(lines[i].s) {
			rule := strings.TrimSpace(lines[i].s)
			if often[rule]++; often[rule] > often[rules] {
				rules = rule
			}
		}
		start = i + 1
	}
	parting := func(l textLine) bool { return rules != "" && strings.TrimSpace(l.s) == rules }
	if often[rules] >= pileLeast-1 { // lines of dashes part them, whatever each holds, also another such line
		if underlines(lines, parting) {
			return nil
		}
		blocks, start = nil, 0
		for i := 0; i <= len(lines); i++ {
			if i < len(lines) && !parting(lines[i]) {
				continue
			}
			if b := withoutBlank(lines[start:i]); len(b) > 0 && (len(blocks) > 0 || start > 0 || !strings.HasSuffix(b[len(b)-1].s, ":")) {
				blocks = append(blocks, b)
			}
			start = i + 1
		}
		if last := len(blocks) - 1; last >= pileLeast-1 { // what's to be done with them stands in one with the first, or the last
			most, first, end := 1, paragraphsOf(blocks[0]), paragraphsOf(blocks[last])
			for _, b := range blocks[1:last] {
				most = max(most, len(paragraphsOf(b)))
			}
			n := len(first) - most
			if b := blocks[0]; n < 1 && len(first) > 1 && b[0].from == 0 && orderRe.MatchString(b[0].s) { // one of the others is longer
				n = 1
			}
			if n > 0 {
				blocks[0] = blocks[0][first[n]:]
			}
			if len(end) > most {
				blocks[last] = withoutBlank(blocks[last][:end[most]])
			}
		}
		return []textList{listOfBlocks("paragraphs", blocks)}
	}
	var out []textList
	for _, b := range blocks {
		if b = afterOrder(afterColon(b)); len(b) < pileLeast || wrappedProse(b) || slices.ContainsFunc(b, func(l textLine) bool { return utf8.RuneCountInString(l.s) > pileLineIs }) {
			continue
		}
		l := textList{Kind: "lines"}
		var head []string
		cells, first := cellsOfLines(b)
		if isChat(b) || cells == nil && inTurns(b) {
			continue
		}
		if first >= 0 { // what stands above the columns' names is a title
			l.Head, head = b[first].s, cells[first]
			b, cells = b[first+1:], cells[first+1:]
		}
		heads := 0 // "Tuesday:" among the names
		for _, x := range b {
			if headsOthers(x.s) {
				heads++
			}
		}
		for _, x := range b {
			if cells != nil || !headsOthers(x.s) || 3*heads > len(b) {
				l.Items = append(l.Items, textItem{From: x.from, To: x.to, N: len(l.Items) + 1, Name: strings.TrimSpace(x.s)})
			}
		}
		if cells != nil {
			l.Items, cells = onlyThings(l.Items, cells)
			l.giveIDs(head, cells)
		}
		out = append(out, l.namedOnce())
	}
	if len(out) == 0 && len(blocks) >= pileLeast {
		if blocks = belowOrder(blocks); len(blocks) >= pileLeast && !piecesOfTexts(blocks) {
			out = append(out, listOfBlocks("paragraphs", blocks))
		}
	}
	return out
}

// underlines is whether the lines of dashes in a text stand below its titles and not between its things: each right below a line that's a
// paragraph by itself after others, or one that the last thing has no like of. Parted there, each text would have the next one's title.
func underlines(lines []textLine, parting func(textLine) bool) bool {
	below, alone, n := 0, 0, 0
	var long []int // how many lines stand above each line of dashes, up to the one before
	for i, l := range lines {
		if !parting(l) {
			if !l.blank() {
				n++
			}
			continue
		}
		if i > 0 && !lines[i-1].blank() && !parting(lines[i-1]) && endsLike(lines[i-1].s) == 0 && len(strings.Fields(lines[i-1].s)) < 9 {
			if below++; i > 1 && lines[i-2].blank() && (n > 1 || len(long) == 0) {
				alone++
			}
		}
		long, n = append(long, n), 0
	}
	return n > 0 && (4*alone >= 3*len(long) || 4*below >= 3*len(long) && !slices.ContainsFunc(long[1:], func(m int) bool { return m <= n }))
}

// orderRe is how somebody speaks of all things of a list, or of each: "Reply to each of these".
var orderRe = regexp.MustCompile(`(?i)\b(?:each|every|these|those|them|the following|jede[mnrs]?|diese[mnrs]?|alle[mnrs]?|folgende[mnrs]?|chaque|ces|tous|toutes|cada|estos|estas|todos|todas|ogni|quest[ei]|tutt[ei]|elke?|deze)\b`)

// belowOrder leaves out what stands before the first of some paragraphs in the same place, "Translate these:", also right above it with no
// empty line between. Where it can't be told where the order ends and the first thing begins, there are none: whoever does the others
// wouldn't know what to do, and nobody would do the first.
func belowOrder(blocks [][]textLine) [][]textLine {
	colon := func(b []textLine) int { // of its first three lines the last one with a colon behind it
		for i := min(2, len(b)-1); i >= 0; i-- {
			if strings.HasSuffix(b[i].s, ":") {
				return i
			}
		}
		return -1
	}
	with := 0
	for _, b := range blocks {
		if colon(b) >= 0 {
			with++
		}
	}
	for k := min(2, len(blocks)-1); k >= 0 && 4*with < len(blocks)+4; k-- { // else the things have such lines themselves
		i := colon(blocks[k])
		if i < 0 || k > 0 && !orderRe.MatchString(blocks[k][i].s) {
			continue
		}
		if rest := blocks[k][i+1:]; len(rest) == 0 {
			return blocks[k+1:]
		} else if blocks[k][0].from == 0 || orderRe.MatchString(blocks[k][i].s) {
			return append([][]textLine{rest}, blocks[k+1:]...)
		}
	}
	if first := blocks[0]; first[0].from == 0 && orderRe.MatchString(first[0].s) && slices.ContainsFunc(first[1:], func(l textLine) bool { return !orderRe.MatchString(l.s) && !wishBeginsRe.MatchString(l.s) }) {
		return nil
	}
	return blocks
}

// piecesOfTexts says whether paragraphs are pieces of longer texts and not a thing each: beside those with a sentence or
// more are many of a word or three that no sentence ends with, like the "Hello," and the "Best, Mia" of mails that were
// pasted one after the other, or that end with a comma, "Dear Sir or Madam,". Where one ends and the next begins no program can tell.
// Nor can it where they take turns.
func piecesOfTexts(blocks [][]textLine) bool {
	var words, kinds []int
	few := 0
	for _, b := range blocks {
		n, last := 0, b[len(b)-1].s
		for _, l := range b {
			n += len(strings.Fields(l.s))
		}
		if words = append(words, n); n <= 3 && !strings.ContainsAny(last[len(last)-1:], ".!?)") || strings.HasSuffix(last, ",") {
			few++
		}
		kinds = append(kinds, shapeOf(b))
	}
	slices.Sort(words)
	return 8*few >= len(blocks) && words[len(words)*3/4] >= 8 || takeTurns(kinds)
}

// inTurns is whether lines are pieces of things that have several of them, with no empty line between: a dish and its price, a name and
// what they said.
func inTurns(b []textLine) bool {
	var kinds []int
	for _, l := range b {
		kinds = append(kinds, shapeOf([]textLine{l}))
	}
	return takeTurns(kinds)
}

var (
	// sentRe is the first line of a chat's message with the time before it, "[03.03.26, 09:10:00] Mia: Hello", and saidRe the one above it: "Mia
	// Berg  9:41 AM".
	sentRe = regexp.MustCompile(`^\[?\d{1,4}[./-]\d{1,2}[./-]\d{1,4},? \d{1,2}[:.]\d{2}|^\[\d{1,2}[:.]\d{2}`)
	saidRe = regexp.MustCompile(`(?i)^\p{L}.{0,60}\s\[?\d{1,2}:\d{2}(?: ?[ap]m)?\]?$`)
)

// isChat is whether lines are a chat in which some messages have several of them.
func isChat(b []textLine) bool {
	sent, said, alone := 0, 0, false
	for i, l := range b {
		if sentRe.MatchString(l.s) {
			sent++
		} else if saidRe.MatchString(l.s) {
			said++
			alone = alone || i+1 == len(b) || saidRe.MatchString(b[i+1].s) // an appointment has nothing below it
		}
	}
	return 4*sent >= len(b) && len(b)-sent > 2 || 4*said >= len(b) && said > 3 && !alone
}

// shapeOf is what a line or a paragraph looks like: a text (0), a title, a title in bold or with a colon, or a number, like a price.
func shapeOf(b []textLine) int {
	n, last := 0, b[len(b)-1].s
	for _, l := range b {
		n += len(strings.Fields(l.s))
	}
	switch first := strings.TrimLeft(b[0].s, "([€$£* "); {
	case n > 16 || endsLike(last) == '.':
		return 0
	case first != "" && first[0] >= '0' && first[0] <= '9':
		return 3
	case headsOthers(last):
		return 2
	}
	return 1
}

// takeTurns is whether every second, third or fourth is of a kind that hardly any of those between is of. The first may be the order, and
// the last a wish: they count for nothing.
func takeTurns(kinds []int) bool {
	kinds = kinds[1:max(1, len(kinds)-1)]
	for d := 2; d < 5 && 4*d <= len(kinds)+1; d++ {
		for at := range d {
			here, all, n := map[int]int{}, map[int]int{}, 0
			for k, kind := range kinds {
				if all[kind]++; k%d == at {
					here[kind]++
					n++
				}
			}
			for kind, often := range here {
				if 8*often >= 7*n && 8*(all[kind]-often) <= len(kinds)-n {
					return true
				}
			}
		}
	}
	return false
}

// paragraphsOf is where the paragraphs of some lines begin.
func paragraphsOf(b []textLine) (at []int) {
	for i, l := range b {
		if !l.blank() && (i == 0 || b[i-1].blank()) {
			at = append(at, i)
		}
	}
	return at
}

func listOfBlocks(kind string, blocks [][]textLine) textList {
	l := textList{Kind: kind}
	for _, b := range blocks {
		l.Items = append(l.Items, textItem{From: b[0].from, To: b[len(b)-1].to, N: len(l.Items) + 1})
	}
	return l
}

func withoutBlank(b []textLine) []textLine {
	for len(b) > 0 && b[0].blank() {
		b = b[1:]
	}
	for len(b) > 0 && b[len(b)-1].blank() {
		b = b[:len(b)-1]
	}
	return b
}

// afterColon leaves out the lines that say what the others are for: one with a colon behind it, and whole sentences above that. Where many
// of them have a colon, like the labels of a form, all are things.
func afterColon(b []textLine) []textLine {
	with := func(l textLine) bool { return strings.HasSuffix(l.s, ":") }
	for i := min(2, len(b)-1); i >= 0; i-- {
		if with(b[i]) && !slices.ContainsFunc(b[:i], func(l textLine) bool { return endsLike(l.s) == 0 }) {
			if more := slices.DeleteFunc(slices.Clone(b[i+1:]), func(l textLine) bool { return !with(l) }); 4*len(more) > len(b)-i-1 {
				return b
			}
			return b[i+1:]
		}
	}
	return b
}

// afterOrder leaves out the first line of a request that's too long for a thing, where each of those right below it begins with who it's from,
// a number or a code, "Mia Berg: Hi, …" or "Mail 1 from Mia: Hi, …", and it doesn't: that's what is to be done with them. Any other long one
// may be a thing itself, which nobody would answer.
func afterOrder(b []textLine) []textLine {
	its := func(l textLine) bool {
		return fromFirstRe.MatchString(l.s) || pileNumberRe.MatchString(l.s) || leadID(l.s) != ""
	}
	if len(b) < 2 || b[0].from > 0 || utf8.RuneCountInString(b[0].s) <= pileLineIs || its(b[0]) || slices.ContainsFunc(b[1:], func(l textLine) bool { return !its(l) }) {
		return b
	}
	return b[1:]
}

// partingLine is a line of dashes, stars or the like that parts what stands above it from what comes after.
func partingLine(s string) bool {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	return len(s) >= 3 && strings.ContainsRune("-*_=~", rune(s[0])) && strings.Trim(s, s[:1]) == ""
}

// wrappedProse says whether lines are one text with a line break where the page was full.
func wrappedProse(b []textLine) bool {
	longest, full, goesOn := 0, 0, 0
	for _, l := range b {
		longest = max(longest, utf8.RuneCountInString(l.s))
	}
	if longest < 50 || longest > 140 {
		return false
	}
	for i, l := range b[:len(b)-1] {
		if 4*utf8.RuneCountInString(l.s) >= 3*longest {
			full++
		}
		if r, _ := utf8.DecodeRuneInString(strings.TrimSpace(b[i+1].s)); unicode.IsLower(r) {
			goesOn++
		}
	}
	return 10*full >= 6*(len(b)-1) && 10*goesOn >= 3*(len(b)-1)
}

// cellsOfLines is what stands in the cells of some lines when they're rows, nil when they're none, and which of them names the
// columns: -1 when none does.
func cellsOfLines(b []textLine) ([][]string, int) {
	text := make([]string, len(b))
	for i, l := range b {
		text[i] = l.s
	}
	rows, mark := rowsOfCSV(strings.Join(text, "\n"))
	if mark == 0 || len(rows) != len(b) {
		return nil, -1
	}
	titles, head := rowsHead(rows)
	if !head {
		return rows, -1
	}
	return rows, titles
}

// ---------- a number of things asked for ----------

var (
	countWords = map[string]int{"eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15, "sixteen": 16,
		"seventeen": 17, "eighteen": 18, "nineteen": 19, "twenty": 20, "twenty-four": 24, "twenty-five": 25, "thirty": 30, "forty": 40, "fifty": 50, "sixty": 60,
		"seventy": 70, "eighty": 80, "ninety": 90, "a dozen": 12, "two dozen": 24, "a hundred": 100, "one hundred": 100}
	// askedForRe is a wish for a number of things: a word for making them, the number, and what comes after it.
	askedForRe = regexp.MustCompile(`(?i)\b(?:write|make|create|generate|give|come up with|draft|design|invent|think of|list|produce|compose|build|draw|prepare|suggest|need|want|like|code|model)\b[^.?!\n]{0,60}?\b(\d{1,3}|` +
		`eight|nine|ten|eleven|twelve|thirteen|fourteen|fifteen|sixteen|seventeen|eighteen|nineteen|twenty-four|twenty-five|twenty|thirty|forty|fifty|sixty|seventy|eighty|ninety|a dozen|two dozen|a hundred|one hundred)\b((?:[ -][\p{L}'’-]+){1,6})`)
	// countUnits are what a number counts that isn't a thing to make: how long, how many times, how much.
	countUnits = map[string]bool{"words": true, "characters": true, "letters": true, "lines": true, "sentences": true, "paragraphs": true, "pages": true, "syllables": true,
		"seconds": true, "minutes": true, "hours": true, "days": true, "weeks": true, "months": true, "years": true, "percent": true, "pixels": true, "px": true, "degrees": true,
		"dollars": true, "euros": true, "meters": true, "metres": true, "miles": true, "times": true, "points": true, "bytes": true, "tokens": true, "frames": true, "fps": true,
		"columns": true, "rows": true, "people": true, "players": true, "years'": true, "bits": true, "grams": true, "kilos": true, "liters": true, "litres": true}
)

// countAsked is the number of things a request asks to be made, with the words around it: "24 shops". Which of them are
// a pile is for the model to say, so it only has to leave out what can't be one (0: nothing of the kind).
func countAsked(s string) (n int, said string) {
	var plain strings.Builder
	for _, l := range linesOfText(s) {
		if l.fence == 0 {
			plain.WriteString(l.s + "\n")
		}
	}
	for _, m := range askedForRe.FindAllStringSubmatch(plain.String(), 50) {
		k, err := strconv.Atoi(m[1])
		if err != nil {
			k = countWords[strings.ToLower(m[1])]
		}
		if k < pileLeast || k > 500 || k <= n {
			continue
		}
		words := strings.FieldsFunc(m[2], func(r rune) bool { return r == ' ' || r == '-' })
		unit := func(w string) bool { return countUnits[w] && (w != "characters" || k > 40) } // 18 characters are people in a game, 140 are how long a text is
		if unit(strings.ToLower(words[0])) {
			continue
		}
		for i, w := range words {
			if w = strings.ToLower(w); len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") && !unit(w) {
				n, said = k, strings.TrimSpace(m[1]+" "+strings.Join(words[:i+1], " "))
				break
			}
		}
	}
	return n, said
}
