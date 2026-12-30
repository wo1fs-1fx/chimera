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
	// pileNumberRe is a line that begins with a number, as "17.", "Mail 17:", "## Mail 17", "[17]", "**Text 17**" or "17" alone
	// do: the spaces before it, a heading's marks, other marks, words, the number, marks, and what comes after.
	pileNumberRe = regexp.MustCompile(`^( {0,3})(#{1,6}[ \t]+)?([^\p{L}\p{N}\s|]{0,6})[ \t]?((?:\p{L}[\p{L}'’]*[ .] ?){0,3}?)#?(\d{1,4})([^\p{L}\p{N}\s|]{0,6})(?:[ \t]+|$)(.*)$`)
	pileLabelRe  = regexp.MustCompile(`^ {0,3}(?:\*\*|__)?(\p{L}[\p{L}'’ -]{0,24}?)(?:\*\*|__)?:(?:\*\*|__)?(?:[ \t]+(.*))?$`)
	pointRe      = regexp.MustCompile(`^( {0,3})([-*•·▪◦‣–—+]) +(\S.*)$`)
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
func listsIn(s string) []textList {
	lines := linesOfText(s)
	held := make([]bool, len(lines)) // the lines that a list has already
	var found, unsure []textList
	add := func(lists []textList) {
		for _, l := range lists {
			if l.unsure {
				unsure = append(unsure, l)
				for i, line := range lines {
					held[i] = held[i] || l.from() <= line.from && line.from < l.to() && !pileHeadingRe.MatchString(line.s)
				}
				continue
			}
			if len(l.Items) < pileLeast || len(l.Items) > pileMost || !equalThings(s, l) || l.torn(s) || slices.ContainsFunc(found, func(f textList) bool { return f.crosses(l) }) {
				continue
			}
			found = append(found, l)
			for i, line := range lines {
				held[i] = held[i] || slices.ContainsFunc(l.Items, func(it textItem) bool { return it.From <= line.from && line.from < it.To })
			}
		}
	}
	add(rowLists(s, lines, pileLeast))
	add(objectLists(s, pileLeast))
	add(slices.DeleteFunc(numberLists(lines, pileLeast), func(l textList) bool { return l.ofPoints(lines) }))
	add(headingLists(lines, held, pileLeast))
	if l, ok := labelList(lines); ok && equalThings(s, l) && !slices.ContainsFunc(found, func(f textList) bool { return f.crosses(l) && f.from() < l.from() }) {
		found = slices.DeleteFunc(found, func(f textList) bool { return f.crosses(l) }) // one within it has taken the line that begins the next of them
		add([]textList{l})
	}
	add(pointLists(lines, held, pileLeast))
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

// ---------- things with numbers, and headings ----------

// numberRun is a run of numbers that goes up, as far as it has got.
type numberRun struct {
	lines, ns []int
	next      int
	key       string
	apart     int      // how many of its lines stand after an empty one, the first left out
	word      string   // of numbers with nothing around them: the word after the first, "March"
	mixed     bool     // and it isn't the same after all of them
	lost      bool     // some of its lines can't be told from pieces of a text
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
		x := numberLine{line: i, level: len(strings.TrimSpace(m[2])), worded: m[4] != "" || m[2] != ""}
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
		if top := len(st) - 1; at < 0 && !bare && n > 1 && top >= 0 && (n > st[top].next && n <= st[top].next+pileGap || n == st[top].next-1 && len(st[top].ns) > 2) {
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
			r.mixed = r.mixed || x.next != r.word
			open[key] = st[:at+1]
		case n <= 1 || len(st) == 0 && !bare:
			r := &numberRun{lines: []int{i}, ns: []int{n}, next: n + 1, key: key, word: x.next}
			runs, open[key] = append(runs, r), append(st, r)
		default:
			l := leftLine{k: k, in: topRun(st)}
			if l.in != nil {
				l.far, l.unlike = n > l.in.next, x.apart != l.in.mostApart()
			}
			left = append(left, l)
		}
		kind[key] = level
	}
	runs = inAnyOrder(lines, runs, all, alike, left)
	var out []textList
	for _, r := range runs {
		if len(r.lines) < least {
			continue
		}
		end, last := len(lines), r.lines[len(r.lines)-1] // or where a list goes on in which this one stands: "2. The texts: 1. …" and then "3."
		for _, o := range runs {
			if k, _ := slices.BinarySearch(o.lines, last+1); o.lines[0] < r.lines[0] && k < len(o.lines) {
				end = min(end, o.lines[k])
			}
		}
		l := textList{Kind: "numbers", looks: r.key, Items: thingsAt(lines[:end], r.lines, kind[r.key])}
		if from, is := r.unsure(); is || r.lost { // all that counts of it is where it stands
			out = append(out, textList{Items: []textItem{{From: lines[from].from, To: l.to()}}, unsure: true})
			continue
		}
		up := slices.IsSortedFunc(r.ns, func(a, b int) int { return a - b }) && len(slices.Compact(slices.Clone(r.ns))) == len(r.ns)
		for k := range l.Items {
			m := pileNumberRe.FindStringSubmatch(lines[r.lines[k]].s)
			l.Items[k].Name, l.Items[k].ID = strings.TrimSpace(strings.TrimSpace(m[4])+" "+m[5]), m[5]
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
}

// jumps says whether a list goes on with this line though its number is far from the one that's due: when the number that's due
// doesn't come any more (alike is the lines of its make), and the line looks like those before it.
func (x numberLine) jumps(all []numberLine, alike []int, r *numberRun) bool {
	if len(r.ns) < 3 && !x.worded || x.bare && (r.mixed || x.next != r.word) {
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

// topRun is the innermost of the lists under way.
func topRun(st []*numberRun) *numberRun {
	if len(st) == 0 {
		return nil
	}
	return st[len(st)-1]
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
	odd := map[string]bool{}
	for _, l := range left {
		x := all[l.k]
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
			one.lines, one.ns = append(one.lines, all[k].line), append(one.ns, all[k].n)
			seen[all[k].n] = true
			for j := one.lines[max(0, i-1)] + 1; j < one.lines[i]; j++ {
				only = only && lines[j].blank()
			}
		}
		one.next = one.ns[len(one.ns)-1] + 1
		one.lost = 10*len(seen) < 8*len(one.ns) || !only && !all[alike[r.key][0]].worded
		out = append(out, one)
	}
	return out
}

// startsWithMark says whether what comes after a number is parted from it by a mark: "Text 3 – On the hill".
func startsWithMark(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return strings.ContainsRune("-–—:|=*~>", r)
}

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
		if n := len(cells) - 1; n > 0 && addsUp(cells[n]) { // "Total" is no customer
			l.Items, cells = l.Items[:n], cells[:n]
		}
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
	at, order := map[string][]int{}, map[string][]string{} // by label: its lines, and the labels between one and the next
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
		at[label], order[label] = append(at[label], i), append(order[label], "")
		for _, o := range labels {
			if k := len(order[o]) - 1; o != label {
				order[o][k] += label + "\n"
			}
		}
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
		apart := 0
		for _, i := range a {
			if i == 0 || lines[i-1].blank() || partingLine(lines[i-1].s) {
				apart++
			}
		}
		if apart < len(a)-1 && len(slices.Compact(slices.Clone(order[label][:len(a)-1]))) > 1 {
			return l, false
		}
		l = textList{Kind: "labels", Items: thingsAt(lines, a, 0)}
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
	rules, start := 0, 0
	for i := 0; i <= len(lines); i++ {
		if i < len(lines) && !lines[i].blank() && !partingLine(lines[i].s) {
			continue
		}
		if i > start {
			blocks = append(blocks, lines[start:i])
		}
		if i < len(lines) && partingLine(lines[i].s) {
			rules++
		}
		start = i + 1
	}
	if rules >= pileLeast-1 { // lines of dashes part them, whatever each holds
		blocks, start = nil, 0
		for i := 0; i <= len(lines); i++ {
			if i < len(lines) && !partingLine(lines[i].s) {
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
			if n := len(first) - most; n > 0 {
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
		if b = afterColon(b); len(b) < pileLeast || wrappedProse(b) || slices.ContainsFunc(b, func(l textLine) bool { return utf8.RuneCountInString(l.s) > pileLineIs }) {
			continue
		}
		l := textList{Kind: "lines"}
		var head []string
		cells, first := cellsOfLines(b)
		if first >= 0 { // what stands above the columns' names is a title
			l.Head, head = b[first].s, cells[first]
			b, cells = b[first+1:], cells[first+1:]
		}
		if n := len(cells) - 1; n > 0 && addsUp(cells[n]) {
			b, cells = b[:n], cells[:n]
		}
		for _, x := range b {
			l.Items = append(l.Items, textItem{From: x.from, To: x.to, N: len(l.Items) + 1, Name: strings.TrimSpace(x.s)})
		}
		if cells != nil {
			l.giveIDs(head, cells)
		}
		out = append(out, l.namedOnce())
	}
	if len(out) == 0 && len(blocks) >= pileLeast {
		if last := blocks[0][len(blocks[0])-1].s; strings.HasSuffix(last, ":") {
			blocks = blocks[1:]
		}
		if !piecesOfTexts(blocks) {
			out = append(out, listOfBlocks("paragraphs", blocks))
		}
	}
	return out
}

// piecesOfTexts says whether paragraphs are pieces of longer texts and not a thing each: beside those with a sentence or
// more are many of a word or three that no sentence ends with, like the "Hello," and the "Best, Mia" of mails that were
// pasted one after the other. Where one ends and the next begins no program can tell.
func piecesOfTexts(blocks [][]textLine) bool {
	var words []int
	few := 0
	for _, b := range blocks {
		n := 0
		for _, l := range b {
			n += len(strings.Fields(l.s))
		}
		if words = append(words, n); n <= 3 && !strings.ContainsAny(b[len(b)-1].s[len(b[len(b)-1].s)-1:], ".!?)") {
			few++
		}
	}
	slices.Sort(words)
	return 8*few >= len(blocks) && words[len(words)*3/4] >= 8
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

// afterColon leaves out the lines that say what the others are for.
func afterColon(b []textLine) []textLine {
	for i := min(2, len(b)-1); i >= 0; i-- {
		if strings.HasSuffix(b[i].s, ":") {
			return b[i+1:]
		}
	}
	return b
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
