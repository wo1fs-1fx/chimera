package main

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A web page as a table's readers get it (hydra_table_web.go): a line for each heading, sentence or two, point of a list
// and row of a table. A row names its columns ("Area: 146,597 acres | Founded: 1919"), so that one line says all it takes
// to stand for a cell. Readers name a line by its number and the program takes the words from there: in the night to
// Dec 29 2026 they were to copy them, and 407 of the 471 cells that went back had failed at that alone.
//
// And a page's tables and lists as what they name, each with the link it leads to: that's where most of a table's rows
// come from.

// tableList is a table or a list on a page.
type tableList struct {
	name string // its caption, or the heading it stands under
	rows []tableItem
	head string          // over the names,
	also []tableListPart // and the other columns that may be names
}

// tableListPart is another column of a list that has a name in nearly every row.
type tableListPart struct {
	head string
	rows []tableItem
}

var (
	placeHeadRe = regexp.MustCompile(`(?i)^(?:continent|country|countries|nation|city|town|state|province|region|county|location|place|land|stadt|kontinent|staat|pays|ville|pa[ií]s|ciudad|paese|città)\b`)
	makerHeadRe = regexp.MustCompile(`(?i)^(?:artist|painter|author|writer|director|creator|composer|designer|architect|developer|publisher|manufacturer|maker|brand|company|owner|seller|buyer|künstler|autor|artiste|auteur)\b`)
)

var (
	headCutRe   = regexp.MustCompile(`[/(,]| or `)
	thingHeadRe = regexp.MustCompile(`(?i)^(?:names?|titles?|structure|event|work|model|project|site|object|team|bauwerk|titel|nom|titre|nombre|título|nome|titolo)(?: *[(/,].*)?$`)
)

// rowsOf is a list's rows by the column that has what a row of the table is. "Continent: Asia | Structure: Elk Tower | Height: 829 m" had made
// Asia the tallest building: without a plan the first column with names counts, and most lists begin with theirs. Another one takes its place
// only when its heading says what a row is and nothing else, or, behind a place or a maker, when it's called Name, Title, Structure or the
// like: a list of presidents has their vice presidents too, and one of banks the towns they're in.
func (l tableList) rowsOf(p *tablePlan) []tableItem {
	if len(l.also) == 0 || l.head == "" || slices.ContainsFunc(nameTokens(l.head), func(w string) bool { return p.kind[w] }) {
		return l.rows
	}
	least := 1 // words of what a row is; of a list whose first column is "Name" all of them: "President" has no vice presidents
	if thingHeadRe.MatchString(l.head) {
		least = len(slices.DeleteFunc(nameTokens(p.One), func(w string) bool { return docStop[w] }))
	}
	for _, o := range l.also { // "Building", "Name of the building", "Country/Territory", but not "Building type", "Airport code" or "Vice President"
		for _, part := range headCutRe.Split(o.head, -1) {
			ws := slices.DeleteFunc(nameTokens(part), func(w string) bool { return docStop[w] || w == "name" || w == "names" })
			if len(ws) >= max(least, 1) && !slices.ContainsFunc(ws, func(w string) bool { return !p.kind[w] && !(p.events && anEvent(w, eventWords)) }) { // a list of crashes calls them incidents
				return o.rows
			}
		}
	}
	is := func(re *regexp.Regexp) bool { return slices.ContainsFunc(strings.Fields(p.One), re.MatchString) }
	if placeHeadRe.MatchString(l.head) && !is(placeHeadRe) || makerHeadRe.MatchString(l.head) && !is(makerHeadRe) && !p.firms {
		for _, o := range l.also { // what else a list has of countries or companies, a capital or who leads it, is no name of the row's
			if thingHeadRe.MatchString(o.head) {
				return o.rows
			}
		}
	}
	return l.rows
}

// tableItem is a thing such a list names, and all it says of it.
type tableItem struct{ name, link, line string }

const (
	tableLineMost  = 320    // characters of a line of sentences
	tableRowMost   = 900    // and of a table's row
	tableCellMost  = 260    // and of one cell in it
	tableLinesMost = 2500   // lines of a page
	tableListLeast = 4      // rows that make a list
	tableCellsMost = 60_000 // cells of a page's tables, and points of its lists: more is no page for people
	lineBreak      = '\x01'
)

type linesReader struct {
	base    string
	lines   []string
	lists   []tableList
	now     strings.Builder
	apart   bool   // words that stand side by side on the page, not in one
	under   string // the last heading
	heading int
	term    bool // a term whose words are still to come: "Weight: "
	terms   int  // how many lines there were before it
	tables  []*linesTable
	points  []*linesPoints
	href    string // of the link it's in
	linked  strings.Builder
	bold    int
	cells   int // of all its tables, and points, so far
}

type linesTable struct {
	caption string
	rows    [][]*linesCell
	open    *linesCell
	down    map[int]linesDown // by column, what a cell above still covers
	caps    bool              // it's in the caption
}

type linesCell struct {
	b            strings.Builder
	text         string
	th, row      bool // a heading; and one of its row
	link, linked string
	across       int
	copied       bool // it stands here because it's merged with one before or above
	plain        bool // not all of it is bold
}

type linesDown struct {
	cell *linesCell
	till int
}

// linesPoints is a list's points.
type linesPoints struct {
	under string
	items []tableItem
	open  bool // in one of them
	first tableItem
	words []string // the open one's
}

// linesAndLists reads a page: its lines, and its tables and lists.
func linesAndLists(page, base string) ([]string, []tableList) {
	r := &linesReader{base: base}
	skip, depth := "", 0
	for _, t := range htmlTokens(page) {
		if skip != "" {
			if t.name == skip {
				if t.end {
					depth--
				} else {
					depth++
				}
				if depth == 0 {
					skip = ""
				}
			}
			if skip == "head" && t.name == "body" {
				skip = ""
			}
			continue
		}
		switch {
		case t.name == "":
			r.words(t.text)
		case (htmlSkips[t.name] || t.name == "button") && !t.end:
			if !strings.HasSuffix(t.attrs, "/") {
				skip, depth = t.name, 1
			}
		default:
			r.tag(t)
		}
	}
	for len(r.tables) > 0 {
		r.tag(htmlTok{name: "table", end: true})
	}
	for len(r.points) > 0 {
		r.tag(htmlTok{name: "ul", end: true})
	}
	r.flush()
	return r.lines, r.lists
}

func (r *linesReader) table() *linesTable {
	if n := len(r.tables); n > 0 {
		return r.tables[n-1]
	}
	return nil
}

// into is where words go: the open cell, or the line.
func (r *linesReader) into() *strings.Builder {
	if t := r.table(); t != nil && t.open != nil {
		return &t.open.b
	}
	return &r.now
}

func (r *linesReader) words(s string) {
	if t := r.table(); t != nil && t.open == nil {
		if t.caps {
			t.caption += s
		}
		return // words between a table's cells
	}
	to := r.into()
	if t := r.table(); t != nil && r.bold == 0 && strings.TrimSpace(s) != "" {
		t.open.plain = true
	}
	if r.apart {
		was, _ := utf8.DecodeLastRuneInString(to.String())
		if now, _ := utf8.DecodeRuneInString(s); to.Len() > 0 && !unicode.IsSpace(was) && !unicode.IsSpace(now) && !strings.ContainsRune("([{“/-–$€£", was) && !strings.ContainsRune(",.;:!?)]}'’”%°/-–²³", now) {
			to.WriteByte(' ')
		}
		r.apart = false
	}
	to.WriteString(s)
	if r.href != "" {
		r.linked.WriteString(s)
	}
}

// ends ends a line, or a line within a cell.
func (r *linesReader) ends() {
	if t := r.table(); t != nil {
		if t.open != nil {
			t.open.b.WriteRune(lineBreak)
		}
		return
	}
	r.flush()
}

func (r *linesReader) tag(t htmlTok) {
	tab := r.table()
	switch t.name {
	case "a":
		r.aLink(t)
	case "sup", "sub": // 10 to the 6th isn't 106
		r.apart = false
		if s := r.into().String(); t.name == "sup" && !t.end && s != "" && s[len(s)-1] >= '0' && s[len(s)-1] <= '9' {
			r.into().WriteByte('^')
		}
	case "b", "strong":
		if t.end {
			r.bold = max(r.bold-1, 0)
		} else {
			r.bold++
		}
	case "i", "em", "cite", "u", "s", "small", "font", "abbr", "bdi", "mark", "code", "time", "data", "q", "wbr", "ins", "img", "dfn", "var":
	case "h1", "h2", "h3", "h4", "h5", "h6":
		r.ends()
		if r.heading = 0; !t.end && tab == nil {
			r.heading = int(t.name[1] - '0')
		}
	case "li":
		r.ends()
		if n := len(r.points); n > 0 && tab == nil {
			r.points[n-1].ends()
			r.points[n-1].open = !t.end
		}
	case "ul", "ol", "menu":
		r.ends()
		if tab != nil {
			return
		}
		if !t.end {
			r.points = append(r.points, &linesPoints{under: r.under})
		} else if n := len(r.points); n > 0 {
			p := r.points[n-1]
			p.ends()
			r.points = r.points[:n-1]
			if len(p.items) >= tableListLeast {
				r.lists = append(r.lists, tableList{name: p.under, rows: p.items})
			}
		}
	case "dt": // what it's about stands with what's said of it
		if r.ends(); tab != nil {
			return
		}
		if !t.end {
			r.terms, r.term = len(r.lines), false
		} else if n := len(r.lines); n == r.terms+1 && len(r.lines[n-1]) <= 80 {
			r.now.WriteString(strings.TrimSuffix(r.lines[n-1], ":") + ": ")
			r.lines, r.term = r.lines[:n-1], true
		}
	case "dd":
		if r.term && !t.end {
			r.term = false
			return
		}
		r.ends()
	case "table":
		if !t.end {
			r.flushOut()
			r.tables = append(r.tables, &linesTable{down: map[int]linesDown{}})
		} else if tab != nil {
			tab.rowEnds()
			r.tables = r.tables[:len(r.tables)-1]
			r.tableDone(tab)
		}
	case "caption":
		if tab != nil {
			tab.caps = !t.end
		}
	case "tr":
		if tab != nil {
			if tab.rowEnds(); !t.end {
				tab.rows = append(tab.rows, nil)
			}
		}
	case "td", "th":
		if tab == nil {
			r.flush()
			return
		}
		if tab.cellEnds(); !t.end {
			c := &linesCell{th: t.name == "th", row: strings.EqualFold(htmlAttr(t.attrs, "scope"), "row"), across: cellSpan(t.attrs, "colspan")}
			if r.cells += c.across; r.cells > tableCellsMost {
				tab.open = c // its words go nowhere
				return
			}
			tab.put(c, cellSpan(t.attrs, "rowspan"))
		}
	case "thead", "tbody", "tfoot", "colgroup", "col":
	case "span", "label":
		if s := r.into().String(); !t.end && t.name == "span" && strings.Contains(t.attrs, "margin-left") && s != "" && figureDigit(s[len(s)-1]) { // 60268 with a little gap in it
			r.into().WriteRune('\u202f')
			return
		}
		r.apart = true
	default: // everything else stands by itself
		r.ends()
	}
}

func (r *linesReader) aLink(t htmlTok) {
	if !t.end {
		r.linked.Reset()
		if r.href = htmlAttr(t.attrs, "href"); strings.HasPrefix(r.href, "#") {
			r.href = ""
		}
		return
	}
	if r.href == "" {
		return
	}
	link, words := r.href, tidyLine(r.linked.String())
	r.href = ""
	to, err := webURL(resolveLink(r.base, link))
	if err != nil || words == "" || strings.Contains(to, "redlink=1") || wikiAside(to) {
		return
	}
	if tab := r.table(); tab != nil {
		if c := tab.open; c != nil && c.link == "" {
			c.link, c.linked = to, words
		}
	} else if n := len(r.points); n > 0 && r.points[n-1].open && r.points[n-1].first.link == "" {
		r.points[n-1].first = tableItem{name: words, link: to}
	}
}

// wikiAside is a page of Wikipedia that's no article: a file, a help page, a category.
func wikiAside(link string) bool {
	_, title, ok := strings.Cut(link, "/wiki/")
	return ok && wikiAsideRe.MatchString(title)
}

var wikiAsideRe = regexp.MustCompile(`(?i)^(?:file|image|help|category|template|portal|special|wikipedia|talk|user|module|draft)(?:_talk)?:`)

// ---------- lines ----------

var (
	groupedRe  = regexp.MustCompile(`(\d)[\x{a0}\x{2009}\x{202f}](\d{3})\b`)
	keptGap    = "\x02" // while the other spaces are tidied
	noWidthRe  = regexp.MustCompile(`[\x{ad}\x{200b}-\x{200f}\x{2060}\x{feff}]`)
	footMarkRe = regexp.MustCompile(`\s?\[(?:\d{1,3}|[a-z]|note \d+|citation needed)\]`)
	// whereAgain is a place's coordinates in their second and third form, as Wikipedia's pages hold them unseen.
	whereAgain = regexp.MustCompile(`\s?/\s-?[\d.]+°[NS] -?[\d.]+°[EW] / -?[\d.]+; -?[\d.]+(?: \([^()]*\))?`)
)

// tidyLine is words as they read: one space between them, and no marks of footnotes. A space that holds the thousands of a
// number together stays the narrow one it is: as a comma it would say something else on a page that writes 146 597,5.
func tidyLine(s string) string {
	s = strings.ReplaceAll(s, keptGap, "")
	s = groupedRe.ReplaceAllString(groupedRe.ReplaceAllString(s, "${1}"+keptGap+"$2"), "${1}"+keptGap+"$2")
	s = footMarkRe.ReplaceAllString(noWidthRe.ReplaceAllString(s, ""), "")
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == lineBreak }), " ")
	if strings.Contains(s, "°") {
		s = whereAgain.ReplaceAllString(s, "")
	}
	return strings.ReplaceAll(s, keptGap, "\u202f")
}

// flushOut ends the line around a table, whatever it's in.
func (r *linesReader) flushOut() {
	if t := r.table(); t != nil && t.open != nil {
		t.open.b.WriteRune(lineBreak)
		return
	}
	r.flush()
}

func (r *linesReader) flush() {
	s := tidyLine(r.now.String())
	r.now.Reset()
	r.apart = false
	if s == "" || s == ":" {
		return
	}
	if r.heading > 0 {
		r.under = s
		r.lines = append(r.lines, strings.Repeat("#", r.heading)+" "+s)
		return
	}
	if n := len(r.points); n > 0 && r.points[n-1].open {
		r.points[n-1].words = append(r.points[n-1].words, s)
	}
	if len(r.lines) < 2*tableLinesMost {
		r.lines = append(r.lines, shortLines(s, tableLineMost)...)
	}
}

// shortLines cuts a long line into ones of whole sentences, so that a number names one or two of them.
func shortLines(s string, most int) (out []string) {
	if utf8.RuneCountInString(s) <= most {
		return []string{s}
	}
	from, size := 0, 0
	for _, m := range webSentenceEnd.FindAllStringIndex(s, -1) {
		if next, _ := utf8.DecodeRuneInString(s[m[1]:]); shortened(s[:m[0]]) || unicode.IsLower(next) {
			continue
		}
		if n := utf8.RuneCountInString(s[from:m[1]]); size > 0 && n > most {
			out = append(out, strings.TrimSpace(s[from:from+size]))
			from += size
		}
		size = m[1] - from
	}
	if size > 0 && utf8.RuneCountInString(s[from:]) > most {
		out = append(out, strings.TrimSpace(s[from:from+size]))
		from += size
	}
	for rest := strings.TrimSpace(s[from:]); rest != ""; { // a sentence without an end
		cut := cutAtWord(rest, 2*most)
		out = append(out, cut)
		rest = strings.TrimSpace(rest[len(cut):])
	}
	return out
}

// cutAtWord is the first n characters of s at most, up to the end of a word.
func cutAtWord(s string, n int) string {
	k := 0
	for i := range s {
		if k == n { // there's more of it
			cut := s[:i]
			if j := strings.LastIndexByte(cut, ' '); j > len(cut)/2 {
				cut = cut[:j]
			}
			return cut
		}
		k++
	}
	return s
}

// ---------- lists ----------

// listAside is how a point goes on after the name of what it's about.
var listAside = regexp.MustCompile(`\s[–—-]\s|\s?[:(,;]\s?|\s\|\s`)

func (p *linesPoints) ends() {
	line := strings.Join(p.words, " ")
	it := p.first
	p.words, p.first = nil, tableItem{}
	if !p.open || line == "" {
		return
	}
	if it.name == "" || !strings.HasPrefix(line, it.name) && strings.Index(line, it.name) > 24 {
		it = tableItem{name: line}
		if at := listAside.FindStringIndex(line); at != nil && at[0] > 1 {
			it.name = line[:at[0]]
		}
	}
	it.line = cutAtWord(line, tableRowMost)
	if n := utf8.RuneCountInString(it.name); n > 1 && n <= 90 && len(p.items) < tableCellsMost/10 {
		p.items = append(p.items, it)
	}
}

// ---------- tables ----------

func (t *linesTable) cellEnds() {
	if t.open != nil {
		t.open.text = t.open.b.String()
		t.open = nil
	}
}

// covered puts what cells above reach down to into the row, as far as there's something at its next place.
func (t *linesTable) covered() {
	k := len(t.rows) - 1
	for len(t.rows[k]) < rowCellsMax {
		d, ok := t.down[len(t.rows[k])]
		if !ok || d.till <= k {
			return
		}
		t.rows[k] = append(t.rows[k], d.cell)
	}
}

func (t *linesTable) put(c *linesCell, down int) {
	if len(t.rows) == 0 {
		t.rows = append(t.rows, nil)
	}
	t.covered()
	k := len(t.rows) - 1
	at := len(t.rows[k])
	if at >= rowCellsMax {
		return
	}
	t.rows[k] = append(t.rows[k], c)
	for range min(c.across-1, rowCellsMax-at-1) {
		t.rows[k] = append(t.rows[k], &linesCell{th: c.th, copied: true})
	}
	if down > 1 {
		for i := at; i < len(t.rows[k]); i++ {
			t.down[i] = linesDown{cell: t.rows[k][i], till: k + down}
		}
	}
	t.open = c
}

func (t *linesTable) rowEnds() {
	t.cellEnds()
	if n := len(t.rows); n > 0 && len(t.rows[n-1]) > 0 {
		t.covered()
	}
}

func (c *linesCell) says() string { return cutAtWord(tidyLine(c.text), tableCellMost) }

// fullCells is how many cells of a row hold words of their own.
func fullCells(row []*linesCell) (n int) {
	for _, c := range row {
		if !c.copied && c.says() != "" {
			n++
		}
	}
	return n
}

func (r *linesReader) tableDone(t *linesTable) {
	rows, wide, loose, pairs := t.rows[:0:0], 0, 0, 0
	big := func(row []*linesCell) bool {
		return slices.ContainsFunc(row, func(c *linesCell) bool {
			return !c.copied && (len(c.text) > 1200 || strings.Count(c.text, string(lineBreak)) > 24)
		})
	}
	paired := func(row []*linesCell) bool { return len(row) == 2 && row[0].th && !row[1].th } // "Surface area", and what it is
	for _, row := range t.rows {
		if fullCells(row) == 0 {
			continue
		}
		rows, wide = append(rows, row), max(wide, len(row))
		if big(row) {
			loose++
		} else if paired(row) {
			pairs++
		}
	}
	seen := map[*linesCell]bool{}
	apart := func(row []*linesCell) {
		for _, c := range row {
			if seen[c] || c.copied {
				continue
			}
			seen[c] = true
			for _, l := range strings.Split(c.text, string(lineBreak)) {
				if l = tidyLine(l); l != "" {
					r.lines = append(r.lines, shortLines(l, tableLineMost)...)
				}
			}
		}
	}
	if loose > 0 && pairs < 3 || len(rows) == 1 || wide < 2 { // it only lays the page out
		for _, row := range rows {
			apart(row)
		}
		return
	}
	if loose > 0 { // a box beside the text, with a map in one of its rows: that comes last, and a long list of a pair is cut like any cell
		defer func(all [][]*linesCell) {
			for _, row := range all {
				if big(row) && !paired(row) {
					apart(row)
				}
			}
		}(rows)
		rows = slices.DeleteFunc(slices.Clone(rows), func(row []*linesCell) bool { return big(row) && !paired(row) })
	}
	caption := tidyLine(t.caption)
	if caption != "" {
		r.lines = append(r.lines, cutAtWord(caption, tableLineMost))
	}
	head, body := columnNames(rows, wide)
	over := caption // the words over all of it that say what its figures are in
	if !titleMillions(caption) {
		if over = overTable(rows); len(head) > 0 && head[0] == over {
			head[0] = ""
		}
		if n := len(r.lines); over == "" && caption == "" && n > 0 && !strings.Contains(r.lines[n-1], " | ") && inMillions(r.lines[n-1]) { // the line right above it
			over = strings.TrimLeft(r.lines[n-1], "# ")
		}
		if over == "" && len(head) > 0 && captionOf(strings.ReplaceAll(caption, ": ", ", ")+" | ") != "" { // or only its unit
			over = caption
		}
	}
	over = strings.ReplaceAll(over, ": ", ", ")
	l := tableList{name: firstOf(caption, r.under)}
	var ats []int
	part := ""
	if len(body) >= tableListLeast && (len(head) > 0 || wide > 2) {
		ats = nameColumns(head, body, wide)
	}
	if len(head) < wide && len(ats) > 1 { // nothing says what the others are
		ats = ats[:1]
	}
	for i, at := range ats {
		if i > 0 {
			l.also = append(l.also, tableListPart{head: head[at]})
		} else if at < len(head) {
			l.head = head[at]
		}
	}
	for _, row := range body {
		if fullCells(row) == 1 && row[0].across >= wide-1 && wide > 1 && (row[0].th || len(head) > 0) { // a heading over the rows after it
			part = row[0].says()
			r.lines = append(r.lines, part)
			continue
		}
		line := rowLine(head, row)
		if line == "" {
			continue
		}
		if part != "" && len(head) > 0 {
			line = part + " | " + line
		} else if s := strings.TrimLeft(line, "•·- "); part != "" && s != line { // "Population (2020)", and under it "• City: 652,503"
			line = part + ", " + s
		}
		if over != "" && !strings.HasPrefix(line, over) {
			line = cutAtWord(over, tableLineMost) + " | " + line
		}
		line = cutAtWord(line, tableRowMost)
		r.lines = append(r.lines, line)
		for i, at := range ats {
			if at >= len(row) {
				continue
			}
			if it := row[at].item(); it.name != "" {
				it.line = line
				if i == 0 {
					l.rows = append(l.rows, it)
				} else {
					l.also[i-1].rows = append(l.also[i-1].rows, it)
				}
			}
		}
	}
	if len(l.rows) >= tableListLeast {
		r.lists = append(r.lists, l)
	}
}

// overTable is what a table says itself of all its figures: a title over its headings, "Annual income (in millions)", or
// words in their corner or right under them that say nothing else, "($ in millions) | Q3 | Q2".
func overTable(rows [][]*linesCell) string {
	begun := false
	for i, row := range rows[:min(len(rows)-1, 6)] {
		alone, s := fullCells(row) == 1, row[0].says()
		for _, c := range row {
			if alone && s == "" {
				s = c.says()
			}
		}
		if onlyMillions(s) || alone && !begun && titleMillions(s) {
			if !alone && figuresUnder(rows[i+1:]) { // "Adjusted (million USD)" over $591.5 is the heading of its own column
				return ""
			}
			return s
		}
		if begun = begun || !alone; !alone && s != "" { // a name stands in front: these are its rows, or its columns
			break
		}
	}
	return ""
}

// figuresUnder is whether the first cells of most rows are figures and not names.
func figuresUnder(rows [][]*linesCell) bool {
	n, all := 0, 0
	for _, row := range rows {
		s := row[0].says()
		if s == "" || row[0].copied {
			continue
		}
		all++
		if a := amountsOf(s, tableUnit{}); len(a) > 0 && !threeLettersRe.MatchString(s) && (a[0].unit.known() || a[0].mark != 0 || a[0].text == s && a[0].n > 100 && !a[0].yearLike()) { // no year, quarter, age or place in a ranking
			n++
		}
	}
	return 2*n > all
}

var threeLettersRe = regexp.MustCompile(`\pL{3}`)

// columnNames are a table's column headings, joined where there's more than one row of them, and the rows under them.
func columnNames(rows [][]*linesCell, wide int) (head []string, body [][]*linesCell) {
	n, named := 0, false
	for n < min(3, len(rows)-1) {
		row, all := rows[n], true
		for _, c := range row {
			all = all && (c.th && !c.row || n == 0 && !c.plain || c.says() == "")
		}
		if fullCells(row) == 1 && len(rows) > n+2 && row[0].across >= wide-1 && !named { // its title, over all of it
			n++
			continue
		}
		if !all || fullCells(row) < 2 {
			break
		}
		n, named = n+1, true
	}
	if n == 0 && plainHeadings(rows) {
		n = 1
	}
	for _, row := range rows[:n] {
		if fullCells(row) < 2 {
			continue
		}
		if head == nil {
			head = make([]string, wide)
		}
		over := ""
		for i, c := range row {
			s := c.says()
			if c.copied { // it reaches here from the left
				s = over
			}
			over = s
			if s != "" && !strings.Contains(head[i], s) {
				head[i] = strings.TrimSpace(head[i] + " " + s)
			}
		}
	}
	return head, rows[n:]
}

// plainHeadings is whether a table's first row is its headings though nothing marks it: short words in each cell and no
// figures, over rows that have some.
func plainHeadings(rows [][]*linesCell) bool {
	if len(rows) < 4 || len(rows[0]) < 3 {
		return false
	}
	for _, c := range rows[0] {
		if s := c.says(); s == "" || len(s) > 40 || strings.ContainsAny(s, "0123456789") {
			return false
		}
	}
	n := 0
	for _, row := range rows[1:] {
		if slices.ContainsFunc(row, func(c *linesCell) bool { return strings.ContainsAny(c.says(), "0123456789") }) {
			n++
		}
	}
	return 3*n > 2*(len(rows)-1)
}

// rowLine is a row as a line: each cell behind its column's heading, or, in a table of two columns without any, the second
// behind the first.
func rowLine(head []string, row []*linesCell) string {
	var out []string
	for i, c := range row {
		s := c.says()
		if s == "" || c.copied {
			continue
		}
		if i < len(head) && head[i] != "" && !strings.EqualFold(head[i], s) {
			s = strings.TrimSuffix(head[i], ":") + ": " + s
		}
		out = append(out, s)
	}
	if len(head) == 0 && len(out) == 2 && len(row) == 2 && len(out[0]) <= 60 {
		return strings.TrimSuffix(out[0], ":") + ": " + out[1]
	}
	return strings.Join(out, " | ")
}

var (
	notNamesRe  = regexp.MustCompile(`(?i)^(?:rank|sym(?:bol)?s?|tickers?|codes?|abbr\w*|iso|iata|icao|no\.?|#|image|photo|picture|logo|flag|ref|refs|references?|notes?|source|sources|date|year|coordinates|status)\b`)
	mostDatesRe = regexp.MustCompile(`(?i)^(?:(?:early|mid|late|c\.|ca\.)\s*)?(?:\d{1,2}(?:st|nd|rd|th)?\s+)?(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec|q[1-4])?[a-z]*\.?\s*(?:\d{1,2},?\s*)?\d{4}\b|^\d{4}-\d\d`)
)

// nameColumns are the columns that may name what each row is about, the likeliest first and three at most: one marked as the rows'
// heading, or one whose words are short, mostly there and nearly never twice.
func nameColumns(head []string, body [][]*linesCell, wide int) (ats []int) {
	for i := range wide {
		if i < len(head) && notNamesRe.MatchString(head[i]) {
			continue
		}
		seen, words, marked, long := map[string]bool{}, 0, 0, 0
		for _, row := range body {
			if i >= len(row) {
				continue
			}
			s := row[i].says()
			if row[i].row {
				marked++
			}
			if s == "" || strings.IndexFunc(s, unicode.IsLetter) < 0 || mostDatesRe.MatchString(s) {
				continue
			}
			words++
			seen[strings.ToLower(s)] = true
			long += utf8.RuneCountInString(s)
		}
		if words == 0 {
			continue
		}
		if 10*marked >= 8*len(body) || 10*words >= 7*len(body) && 10*len(seen) >= 8*words && long/words <= 70 {
			if ats = append(ats, i); len(ats) == 3 {
				break
			}
		}
	}
	return ats
}

// item is what a cell names: its first link's words when they're most of it, else its first line.
func (c *linesCell) item() (it tableItem) {
	first, _, _ := strings.Cut(strings.TrimLeft(c.text, string(lineBreak)+" \n\t"), string(lineBreak))
	it.name = strings.Trim(tidyLine(first), "*†‡ ")
	if c.link != "" {
		it.link = c.link
		if strings.Contains(it.name, c.linked) && 2*len(c.linked) >= len(it.name) {
			it.name = c.linked
		}
	}
	if utf8.RuneCountInString(it.name) > 90 {
		it.name = ""
	}
	return it
}

// siteTitle is what a page's title says without the site's name behind it.
func siteTitle(title string) string {
	for _, by := range []string{" | ", " – ", " — ", " - "} {
		if a, b, ok := strings.Cut(title, by); ok && len(a) >= 12 && len(b) < 60 {
			return a
		}
	}
	return title
}

// samePlace is whether two links lead to the same page.
func samePlace(a, b string) bool {
	return a != "" && webKeyOf(a) == webKeyOf(b)
}

// siteOf is the site a link leads to, as its requests are counted: en.example.org and example.org are one. A door for
// programs has rules of its own.
func siteOf(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	parts := strings.Split(strings.ToLower(u.Hostname()), ".")
	if n := len(parts); n > 2 && parts[0] != "api" && parts[n-1] != "" && strings.Trim(parts[n-1], "0123456789") != "" {
		keep := 2
		if len(parts[n-1]) == 2 && len(parts[n-2]) <= 3 { // example.co.uk
			keep = 3
		}
		return strings.Join(parts[n-min(keep, n):], ".")
	}
	return u.Host
}
