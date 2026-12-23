package main

// A web page's words as Markdown: its headings, lists, tables, links and pictures, what's bold or slanted, and its
// code. It's what convert_file makes other documents of a page from (office_markdown.go reads it back into the
// parts of a document). A table that only lays a page out isn't one here: what's in it comes in its order.

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	htmlPageMax  = 24 << 20  // the biggest page read
	htmlCellsMax = 2_000_000 // cells of a table, the empty ones that make its rows as wide as its widest too
	htmlSpansMax = 500_000   // cells left empty beside a page's merged ones
)

// htmlToksMax is how many tags, and stretches of words between them, are read of a page: each takes far more memory
// than its letters. Tests set less.
var htmlToksMax = 2_000_000

// htmlMarkdown is a page as Markdown, as much of it as is read.
func htmlMarkdown(page string) string {
	md, _ := pageMarkdown(page)
	return md
}

// pageMarkdown is a page as Markdown. all: it wasn't too much to read whole.
func pageMarkdown(page string) (md string, all bool) {
	all = len(page) <= htmlPageMax
	if !all {
		page = page[:htmlPageMax]
	}
	h := &htmlReader{toks: htmlTokens(dropHidden(page))}
	all = all && len(h.toks) < htmlToksMax
	h.layouts()
	h.read()
	return strings.TrimSpace(h.out.String()) + "\n", all && !h.cut
}

// htmlTok is a stretch of a page: words, or a tag.
type htmlTok struct {
	text   string // words, as they read
	name   string // a tag's name, lower case ("" for words)
	attrs  string
	end    bool // a closing tag
	layout bool // a table that lays out the page
}

// htmlSkips are elements whose insides aren't a page's words.
var htmlSkips = map[string]bool{"script": true, "style": true, "noscript": true, "template": true, "svg": true, "math": true, "iframe": true, "object": true, "head": true, "select": true, "textarea": true, "audio": true, "video": true, "canvas": true}

// htmlRaw are elements whose insides aren't read as tags.
var htmlRaw = map[string]bool{"script": true, "style": true, "textarea": true, "title": true, "iframe": true, "noscript": true}

func htmlTokens(s string) (out []htmlTok) {
	words := func(w string) {
		if w != "" {
			out = append(out, htmlTok{text: html.UnescapeString(w)})
		}
	}
	out = make([]htmlTok, 0, min(2*strings.Count(s, "<")+1, htmlToksMax))
	from := 0 // the words not given yet start here
	gt := -1  // the next >: where there's none for long, no < is a tag's
	for i := 0; i < len(s); {
		if len(out) >= htmlToksMax {
			return out[:htmlToksMax]
		}
		lt := strings.IndexByte(s[i:], '<')
		if lt < 0 {
			break
		}
		i += lt
		if strings.HasPrefix(s[i:], "<!--") {
			words(s[from:i])
			j := strings.Index(s[i:], "-->")
			if j < 0 {
				return out
			}
			i += j + 3
			from = i
			continue
		}
		if gt < i {
			if gt = strings.IndexByte(s[i:], '>'); gt < 0 {
				gt = len(s)
			}
			gt += i
		}
		e := -1
		if gt-i <= webTagMax {
			e = tagEnd(s, i)
		}
		if e < 0 { // only a sign
			i++
			continue
		}
		words(s[from:i])
		tag := s[i:e]
		i, from = e, e
		if strings.HasPrefix(tag, "</") {
			name, _, _ := strings.Cut(strings.ToLower(strings.TrimSuffix(tag[2:], ">")), " ")
			out = append(out, htmlTok{name: strings.TrimSpace(name), end: true})
			continue
		}
		name, attrs := openTag(tag)
		if name == "" {
			continue
		}
		out = append(out, htmlTok{name: name, attrs: attrs})
		if htmlRaw[name] && !strings.HasSuffix(attrs, "/") {
			j := indexFold(s[i:], "</"+name)
			if j < 0 {
				return out
			}
			i += j
			from = i
		}
	}
	words(s[from:])
	return out
}

// indexFold is where low (lower case) starts in s, whatever s's capitals.
func indexFold(s, low string) int {
	for i := 0; ; {
		j := strings.IndexByte(s[i:], low[0])
		if j < 0 || len(s)-i-j < len(low) {
			return -1
		}
		if i += j; strings.EqualFold(s[i:i+len(low)], low) {
			return i
		}
		i++
	}
}

func htmlAttr(attrs, name string) string {
	for _, m := range webAttrRe.FindAllStringSubmatch(attrs, 64) {
		if strings.EqualFold(m[1], name) {
			return strings.TrimSpace(html.UnescapeString(m[2] + m[3] + m[4]))
		}
	}
	return ""
}

// layouts marks the tables that hold headings, lists or other tables: those lay the page out.
func (h *htmlReader) layouts() {
	var open []int
	mark := func() {
		if n := len(open); n > 0 {
			h.toks[open[n-1]].layout = true
		}
	}
	for i := range h.toks {
		switch t := &h.toks[i]; t.name {
		case "table":
			if !t.end {
				mark()
				open = append(open, i)
			} else if n := len(open); n > 0 {
				t.layout = h.toks[open[n-1]].layout
				open = open[:n-1]
			}
		case "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "pre", "form":
			mark()
		}
	}
}

type htmlReader struct {
	toks                       []htmlTok
	out                        strings.Builder
	runs                       []mdRun
	bold, italic, struck, code int
	above, below               int // in words that stand above the line, or below it
	was                        int // where the words before stand
	links                      []string
	lists                      []htmlList
	over                       int // lists open past mdDeep: their points stand with the last ones'
	quote, quoted, head        int // how deep in quotes it is, and was; the heading it's in
	pre                        *strings.Builder
	tables                     []*htmlTable // open: nil for one that lays out the page
	last                       byte         // what was written last: 'i' a list's point, 'b' another block
	spans                      int          // cells left empty beside merged ones, on the whole page
	linked                     int          // letters of its links' addresses, each time one is written
	lines                      int          // in all its code
	cut                        bool         // there's more than is read
}

type htmlList struct {
	n      int // the next point's number, 0 for bullets
	marked bool
	wide   int // how far in what goes on under a point stands
	begun  bool
}

type htmlTable struct {
	rows [][]string
	// how far the open cell reaches to the right and down, and for each column the row that cells above reach down to
	across, down int
	covered      map[int]int
	cell         bool
	head         bool // its first row is marked as headings
}

func (h *htmlReader) read() {
	skip, depth := "", 0
	for _, t := range h.toks {
		if skip != "" { // until it's closed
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
			if skip == "head" && t.name == "body" { // a head nobody closed
				skip = ""
			}
			continue
		}
		if t.name == "" {
			h.words(t.text)
			continue
		}
		if htmlSkips[t.name] && !t.end {
			if !strings.HasSuffix(t.attrs, "/") {
				skip, depth = t.name, 1
			}
			continue
		}
		h.tag(t)
	}
	for len(h.tables) > 0 { // one nobody closed
		h.tag(htmlTok{name: "table", end: true})
	}
	h.flush()
}

func (h *htmlReader) words(s string) {
	if h.pre != nil {
		if h.lines += strings.Count(s, "\n"); h.lines > htmlToksMax { // a line takes as much as a tag does
			for ; h.lines > htmlToksMax; h.lines-- {
				s = s[:strings.LastIndexByte(s, '\n')]
			}
			h.cut = true
		}
		h.pre.WriteString(s)
		return
	}
	if s = strings.ReplaceAll(s, "\u00ad", ""); strings.TrimSpace(s) == "" && len(h.runs) == 0 {
		return
	}
	up, last := min(h.above, 1)-min(h.below, 1), byte(0)
	if n := len(h.runs); n > 0 {
		last = lastByte(h.runs[n-1].text)
	}
	s, h.was = shifted(s, up, h.was, last), up
	r := mdRun{text: s, bold: h.bold > 0, italic: h.italic > 0, struck: h.struck > 0, code: h.code > 0}
	if n := len(h.links); n > 0 {
		if r.link = h.links[n-1]; h.linked+len(r.link) > htmlPageMax { // one round very many stretches of words
			r.link, h.cut = "", true
		}
		h.linked += len(r.link)
	}
	h.runs = append(h.runs, r)
}

func (h *htmlReader) tag(t htmlTok) {
	by := 1
	if t.end {
		by = -1
	}
	count := func(n *int) { *n = max(*n+by, 0) }
	in := h.table()
	switch t.name {
	case "b", "strong":
		count(&h.bold)
	case "i", "em", "cite", "var", "dfn":
		count(&h.italic)
	case "s", "del", "strike":
		count(&h.struck)
	case "code", "kbd", "samp", "tt":
		count(&h.code)
	case "sup":
		count(&h.above)
	case "sub":
		count(&h.below)
	case "input": // a box to tick
		if kind := strings.ToLower(htmlAttr(t.attrs, "type")); (kind == "checkbox" || kind == "radio") && h.pre == nil && !htmlUnseenRe.MatchString(t.attrs) {
			h.words(map[bool]string{true: "☑ ", false: "☐ "}[htmlCheckedRe.MatchString(t.attrs)])
		}
	case "a":
		if t.end {
			if n := len(h.links); n > 0 {
				h.links = h.links[:n-1]
			}
			return
		}
		h.links = append(h.links, docLink(htmlAttr(t.attrs, "href")))
	case "br":
		if h.pre != nil {
			h.pre.WriteByte('\n')
		} else if in == nil && len(h.runs) > 0 {
			h.runs = append(h.runs, mdRun{brk: true})
		} else {
			h.words(" ")
		}
	case "img":
		if src := htmlAttr(t.attrs, "src"); src != "" && h.pre == nil {
			h.runs = append(h.runs, mdRun{pic: src, text: htmlAttr(t.attrs, "alt")})
		}
	case "h1", "h2", "h3", "h4", "h5", "h6":
		if in != nil {
			return
		}
		h.flush()
		if h.head = 0; !t.end {
			h.head = int(t.name[1] - '0')
		}
	case "hr":
		if h.flush(); in == nil {
			h.block("---", 'b')
		}
	case "pre":
		if !t.end && h.pre == nil {
			h.flush()
			h.pre = &strings.Builder{}
		} else if t.end && h.pre != nil {
			text := strings.Trim(strings.ReplaceAll(h.pre.String(), "\r\n", "\n"), "\n")
			h.pre = nil
			if in != nil {
				h.words(text)
			} else if strings.TrimSpace(text) != "" {
				f := tickFence(text)
				h.block(f+"\n"+text+"\n"+f, 'b')
			}
		}
	case "ul", "ol", "menu":
		if in != nil {
			return
		}
		h.flush()
		if t.end {
			if n := len(h.lists); h.over > 0 {
				h.over--
			} else if n > 0 {
				h.lists = h.lists[:n-1]
			}
			return
		}
		if len(h.lists) > mdDeep {
			h.over++
			return
		}
		l := htmlList{marked: true}
		if t.name == "ol" {
			l.n = 1
			if n := 0; true {
				if _, err := fmt.Sscanf(htmlAttr(t.attrs, "start"), "%d", &n); err == nil && n > 0 && n < 1e6 {
					l.n = n
				}
			}
		}
		h.lists = append(h.lists, l)
	case "li":
		if in != nil {
			h.words(" ")
			return
		}
		h.flush()
		if n := len(h.lists); n > 0 {
			h.lists[n-1].marked = t.end // its point's mark is still to be written
		} else if !t.end {
			h.lists = append(h.lists, htmlList{})
		}
	case "blockquote":
		if in != nil {
			return
		}
		h.flush()
		h.quote = min(max(h.quote+by, 0), mdDeep)
	case "table":
		if !t.end {
			h.flush()
			if t.layout {
				h.tables = append(h.tables, nil)
			} else {
				h.tables = append(h.tables, &htmlTable{})
			}
			return
		}
		n := len(h.tables)
		if n == 0 {
			return
		}
		h.cellEnds()
		h.flush()
		h.tables = h.tables[:n-1]
		if in != nil {
			h.rowEnds(in)
			h.tableOut(in)
		}
	case "tr":
		if in == nil {
			h.flush()
		} else if h.cellEnds(); !t.end {
			h.rowEnds(in)
			in.rows = append(in.rows, nil)
		}
	case "td", "th":
		if in == nil {
			h.flush()
			return
		}
		if n := len(in.rows); in.cell && len(in.rows[n-1]) >= rowCellsMax-1 { // the last there's room for takes the rest
			h.words(" ")
			return
		}
		h.cellEnds()
		if !t.end {
			if len(in.rows) == 0 {
				in.rows = append(in.rows, nil)
			}
			h.reached(in)
			in.cell = true
			in.across, in.down = cellSpan(t.attrs, "colspan"), cellSpan(t.attrs, "rowspan")
			if t.name == "th" && len(in.rows) == 1 {
				in.head = true
			}
		}
	case "caption":
		if in == nil || len(in.rows) == 0 {
			h.runs = nil
		}
	case "p", "div", "section", "article", "main", "aside", "header", "footer", "nav", "figure", "figcaption", "address", "dl", "dt", "dd", "form", "fieldset", "legend", "details", "summary", "center", "body", "html", "thead", "tbody", "tfoot", "option", "label", "button":
		if in != nil {
			h.words(" ")
			return
		}
		if t.name != "label" && t.name != "button" {
			h.flush()
		}
	}
}

// table is the open table that's one, nil elsewhere.
func (h *htmlReader) table() *htmlTable {
	if n := len(h.tables); n > 0 {
		return h.tables[n-1]
	}
	return nil
}

func (h *htmlReader) cellEnds() {
	t := h.table()
	if t == nil || !t.cell {
		if t != nil {
			h.runs = nil // words between a table's cells
		}
		return
	}
	k := len(t.rows) - 1
	t.rows[k] = append(t.rows[k], strings.ReplaceAll(strings.Join(strings.Fields(runsMarkdown(h.runs)), " "), "|", `\|`))
	at := len(t.rows[k]) - 1
	h.empty(t, t.across-1)
	if t.down > 1 {
		if t.covered == nil {
			t.covered = map[int]int{}
		}
		for c := at; c < len(t.rows[k]); c++ {
			t.covered[c] = k + t.down
		}
	}
	t.cell, h.runs = false, nil
}

// rowEnds goes on to what cells above cover at the end of a row. One they cover whole has nothing of its own.
func (h *htmlReader) rowEnds(t *htmlTable) {
	if n := len(t.rows); n > 0 && len(t.rows[n-1]) > 0 {
		h.reached(t)
	}
}

// empty leaves the next n cells of a table's row empty.
func (h *htmlReader) empty(t *htmlTable, n int) {
	k := len(t.rows) - 1
	if n = min(n, rowCellsMax-len(t.rows[k]), htmlSpansMax-h.spans); n > 0 {
		h.spans += n
		t.rows[k] = append(t.rows[k], make([]string, n)...)
	}
}

// reached leaves the cells empty that one of a row above reaches down into.
func (h *htmlReader) reached(t *htmlTable) {
	k := len(t.rows) - 1
	n, c := 0, len(t.rows[k])
	for t.covered[c+n] > k {
		n++
	}
	h.empty(t, n)
}

var htmlCheckedRe = regexp.MustCompile(`(?i)(?:^|\s)checked(?:[\s=/]|$)`)

// htmlUnseenRe is a box nobody sees: pages open their menus with one.
var htmlUnseenRe = regexp.MustCompile(`(?i)(?:^|\s)(?:hidden(?:[\s=/]|$)|aria-haspopup\s*=|aria-controls\s*=|role\s*=\s*["']?button\b)`)

func cellSpan(attrs, name string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(htmlAttr(attrs, name)))
	return min(max(n, 1), 60)
}

func (h *htmlReader) tableOut(t *htmlTable) {
	wide, rows := 0, t.rows[:0:0]
	for _, r := range t.rows {
		if len(r) > 0 {
			rows, wide = append(rows, r), max(wide, len(r))
		}
	}
	if wide < 2 || len(rows) < 2 {
		for _, r := range rows {
			for _, c := range r {
				if c != "" {
					h.block(strings.ReplaceAll(c, `\|`, "|"), 'b')
				}
			}
		}
		return
	}
	if most := htmlCellsMax / wide; wide <= mdPad && len(rows) > most {
		rows, h.cut = rows[:most], true
	}
	var b strings.Builder
	line := func(r []string) {
		b.WriteString("|")
		full := wide
		if wide > mdPad {
			full = len(r)
		}
		for i := range full {
			c := ""
			if i < len(r) {
				c = r[i]
			}
			b.WriteString(" " + c + " |")
		}
		b.WriteString("\n")
	}
	line(rows[0])
	b.WriteString("|" + strings.Repeat(" --- |", wide) + "\n")
	for _, r := range rows[1:] {
		line(r)
	}
	h.block(strings.TrimRight(b.String(), "\n"), 'b')
}

// flush writes the words gathered as a paragraph, a heading or a list's point.
func (h *htmlReader) flush() {
	runs := h.runs
	if h.table() != nil && h.table().cell {
		return
	}
	h.runs = nil
	if len(runs) == 0 {
		return
	}
	s := runsMarkdown(runs)
	if strings.Trim(s, "☐☑ ") == "" { // a box to tick and nothing said of it: a page's own switch
		return
	}
	if h.head > 0 {
		h.block(strings.Repeat("#", h.head)+" "+strings.ReplaceAll(strings.ReplaceAll(s, "\\\n", " "), "\n", " "), 'b')
		return
	}
	h.block(startEscaped(s), 0)
}

// block writes a block under what it's in: a list's point, a quote.
func (h *htmlReader) block(s string, kind byte) {
	pad, mark := "", ""
	for i := range h.lists {
		l := &h.lists[i]
		if i == len(h.lists)-1 && !l.marked {
			mark = "- "
			if l.n > 0 {
				mark = fmt.Sprintf("%d. ", l.n)
				l.n++
			}
			l.marked, l.wide = true, len(mark)
			break
		}
		pad += strings.Repeat(" ", l.wide)
	}
	item := byte('b')
	if mark != "" {
		item = 'i'
	}
	quote := strings.Repeat("> ", h.quote)
	if h.out.Len() > 0 {
		h.out.WriteString("\n")
		if !(h.last == 'i' && item == 'i') { // a list's points stand together
			h.out.WriteString(strings.TrimRight(strings.Repeat("> ", min(h.quote, h.quoted)), " ") + "\n")
		}
	}
	h.quoted = h.quote
	for i, l := range strings.Split(s, "\n") {
		if i > 0 {
			h.out.WriteString("\n")
		}
		lead := pad + mark
		if i > 0 {
			lead = pad + strings.Repeat(" ", len(mark))
		}
		h.out.WriteString(strings.TrimRight(quote+lead+l, " "))
	}
	h.last = item
}

// runsMarkdown is words and their looks as Markdown, on one line but for the line ends in them.
func runsMarkdown(runs []mdRun) string {
	runs = tidyRuns(runs)
	var b strings.Builder
	for i := 0; i < len(runs); i++ {
		r := runs[i]
		switch {
		case r.brk:
			b.WriteString("\\\n")
			continue
		case r.pic != "":
			b.WriteString("![" + strings.NewReplacer("[", "(", "]", ")", "\n", " ").Replace(shortLine(r.text, 200)) + "](" + picTo(r.pic) + ")")
			continue
		}
		words := strings.TrimSpace(r.text)
		if words == "" {
			b.WriteString(r.text)
			continue
		}
		lead, tail := r.text[:strings.Index(r.text, words)], ""
		tail = r.text[len(lead)+len(words):]
		b.WriteString(lead)
		out := escapedWords(words)
		if r.code {
			run, most := 0, 0 // its marks are one more than the most in it
			for i := 0; i < len(words); i++ {
				if run++; words[i] != '`' {
					run = 0
				}
				most = max(most, run)
			}
			f := strings.Repeat("`", most+1)
			if out = f + words + f; most > 0 {
				out = f + " " + words + " " + f
			}
		}
		if r.struck {
			out = "~~" + out + "~~"
		}
		if r.italic {
			out = "*" + out + "*"
		}
		if r.bold {
			out = "**" + out + "**"
		}
		if r.link != "" {
			out = "[" + out + "](" + strings.NewReplacer("(", "%28", ")", "%29").Replace(r.link) + ")"
		}
		b.WriteString(out)
		b.WriteString(tail)
	}
	return strings.TrimSpace(b.String())
}

// picTo is a picture's place as Markdown's link takes it.
func picTo(p string) string {
	if strings.HasPrefix(p, "data:") {
		p = strings.Join(strings.Fields(p), "")
	}
	return strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "\n", "").Replace(p)
}

// tidyRuns joins runs that look alike and makes each stretch of space one.
func tidyRuns(runs []mdRun) (out []mdRun) {
	var last strings.Builder // the words of out's last run, while more may come
	end := func() {
		if last.Len() > 0 {
			out[len(out)-1].text = last.String()
			last.Reset()
		}
	}
	space := true // before the first word
	for _, r := range runs {
		if r.brk {
			end()
			if n := len(out); n > 0 && !out[n-1].brk {
				out[n-1].text = strings.TrimRight(out[n-1].text, " ")
				out = append(out, r)
			}
			space = true
			continue
		}
		if r.pic != "" {
			end()
			out, space = append(out, r), false
			continue
		}
		var b strings.Builder
		for _, c := range r.text {
			if unicode.IsSpace(c) {
				if !space {
					b.WriteByte(' ')
				}
				space = true
				continue
			}
			space = false
			b.WriteRune(c)
		}
		if r.text = b.String(); r.text == "" {
			continue
		}
		if n := len(out); n > 0 && !out[n-1].brk && out[n-1].pic == "" {
			same := out[n-1]
			same.text = r.text
			if same == r || strings.TrimSpace(r.text) == "" && same.link == "" && !same.code {
				last.WriteString(r.text)
				continue
			}
		}
		end()
		out = append(out, r)
		last.WriteString(r.text)
	}
	end()
	for n := len(out); n > 0 && out[n-1].brk; n-- {
		out = out[:n-1]
	}
	return out
}

var (
	mdStartRe = regexp.MustCompile(`^(#{1,6}\s|>|[-+*•]\s|\d{1,9}[.)]\s|---+\s*$|===+\s*$|~~~|\|)`)
	mdNumRe   = regexp.MustCompile(`^(\d{1,9})([.)]\s)`)
)

// escapedWords is words in which nothing reads as Markdown's marks.
func escapedWords(s string) string {
	if !strings.ContainsAny(s, "\\`*_[]<~") {
		return s
	}
	var b strings.Builder
	links := strings.Contains(s, "](") || strings.Contains(s, "[^")
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\', '`', '*':
			b.WriteByte('\\')
		case '_': // inside a word it's only a line
			before, _ := utf8.DecodeLastRuneInString(s[:i])
			after, _ := utf8.DecodeRuneInString(s[i+1:])
			if !(unicode.IsLetter(before) || unicode.IsDigit(before)) || !(unicode.IsLetter(after) || unicode.IsDigit(after)) {
				b.WriteByte('\\')
			}
		case '[', ']':
			if links {
				b.WriteByte('\\')
			}
		case '<':
			if i+1 < len(s) && (s[i+1] == '/' || s[i+1] == '!' || s[i+1]|0x20 >= 'a' && s[i+1]|0x20 <= 'z') {
				b.WriteByte('\\')
			}
		case '~':
			if i+1 < len(s) && s[i+1] == '~' {
				b.WriteByte('\\')
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

// startEscaped is a paragraph whose first letters don't read as a heading, a list or a quote, but for a bullet's.
func startEscaped(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if m := mdNumRe.FindStringSubmatchIndex(l); m != nil {
			lines[i] = l[:m[3]] + `\` + l[m[3]:]
		} else if p, ok := strings.CutPrefix(l, "•"); ok && strings.TrimLeft(p, " \t") != p { // a point typed by hand
			lines[i] = "- " + strings.TrimLeft(p, " \t")
		} else if mdStartRe.MatchString(l) {
			lines[i] = `\` + l
		}
	}
	return strings.Join(lines, "\n")
}
