package main

// Markdown as documents are made from it: what a model writes for a Word file, a PowerPoint or a PDF. Headings,
// lists in lists, task lists, tables, quotes, code, pictures, links, bold and italic, as CommonMark and GitHub
// have them, but for one thing: a line's end inside a paragraph stays one, as a person means it in an address or a
// signature, unless the lines were plainly wrapped to a width.

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type mdKind byte

const (
	mdPara mdKind = iota
	mdHeading
	mdItem
	mdCode
	mdTable
	mdRule
	mdPageBreak
)

// mdPiece is a stretch of a document: a paragraph, a heading, a list's point, a table.
type mdPiece struct {
	kind  mdKind
	level int     // a heading's, from 1; how deep a point is, from 0
	order int     // a point's number, 0 for a bullet
	fresh bool    // the first point of its list
	more  bool    // what goes on under a point: a second paragraph, its code, its table
	task  byte    // a task's box: ' ' open, 'x' done, 0 none
	quote int     // how deep in quotes
	runs  []mdRun // its words
	code  []string
	rows  [][][]mdRun // a table's, its headings first
	align []byte      // each column's: 'l', 'c', 'r' or 0
}

// mdRun is a stretch of words that look alike.
type mdRun struct {
	text                 string
	bold, italic, struck bool
	code                 bool
	link                 string
	pic                  string // a picture's path: text is what it shows
	file                 int    // which of the files that were joined names the picture, from 0
	brk                  bool   // a line's end
}

// mdJoint stands between the words of files that are joined. Each is read on its own: a link's address, a fence left
// open or a picture's name in one has no say in the next.
const mdJoint = "\n\x00\n"

// plainRuns is what runs say, without how they look.
func plainRuns(runs []mdRun) string {
	var b strings.Builder
	for _, r := range runs {
		if r.brk {
			b.WriteByte(' ')
		}
		if r.pic == "" {
			b.WriteString(r.text)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

var (
	mdFenceRe  = regexp.MustCompile("^(\\s*)(```+|~~~+)\\s*([^`]*)$")
	mdHeadRe2  = regexp.MustCompile(`^ {0,3}(#{1,6})(?:\s+(.*?))?(?:\s+#+)?\s*$`)
	mdRuleRe   = regexp.MustCompile(`^ {0,3}(?:(?:\*\s*){3,}|(?:-\s*){3,}|(?:_\s*){3,})$`)
	mdItemRe   = regexp.MustCompile(`^(\s*)([-*+•]|\d{1,9}[.)])(?:\s+(.*))?$`)
	mdTaskRe   = regexp.MustCompile(`^\[([ xX])\]\s+(.*)$`)
	mdQuoteRe  = regexp.MustCompile(`^ {0,3}>\s?(.*)$`)
	mdDashesRe = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)*\|?\s*$`)
	mdRefRe    = regexp.MustCompile(`^ {0,3}\[([^\]]+)\]:\s*<?(\S+?)>?(?:\s+["'(].*["')])?\s*$`)
	mdBreakRe  = regexp.MustCompile(`(?i)^\s*(?:<!--\s*page\s*-?break\s*-->|\\(?:pagebreak|newpage)|<div[^>]*page-break[^>]*>\s*(?:</div>)?|<pagebreak\s*/?>|\[pagebreak\])\s*$`)
	mdFrontRe  = regexp.MustCompile(`^[\w-]+:(\s|$)`)
)

const (
	mdDeep  = 8    // how deep quotes and lists go
	mdNear  = 4000 // how far a tag's or a link's end is looked for: past that it's only a sign
	mdPad   = 100  // a row shorter than the table's headings is filled up, in a table of up to this many columns
	mdLooks = 1000 // how many marks back the one is looked for that a look began with
)

// parseMarkdown reads Markdown into its blocks.
func parseMarkdown(src string) []mdPiece {
	if !strings.Contains(src, mdJoint) {
		return markdownOf(src)
	}
	var out []mdPiece
	for i, part := range strings.Split(src, mdJoint) {
		from := len(out)
		out = append(out, markdownOf(part)...)
		for _, r := range picturesOf(out[from:]) {
			r.file = i
		}
	}
	return out
}

// picturesOf are the runs of a text that are pictures.
func picturesOf(pieces []mdPiece) (out []*mdRun) {
	in := func(runs []mdRun) {
		for i := range runs {
			if runs[i].pic != "" {
				out = append(out, &runs[i])
			}
		}
	}
	for _, p := range pieces {
		in(p.runs)
		for _, r := range p.rows {
			for _, cell := range r {
				in(cell)
			}
		}
	}
	return out
}

func markdownOf(src string) []mdPiece {
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		lines[i] = strings.ReplaceAll(l, "\t", "    ")
	}
	if len(lines) > 2 && strings.TrimSpace(lines[0]) == "---" { // a page's settings, before its words
		for i := 1; i < len(lines) && i < 40; i++ {
			l := strings.TrimSpace(lines[i])
			if l == "---" && i > 1 {
				lines = lines[i+1:]
				break
			}
			if l != "" && !mdFrontRe.MatchString(l) && !strings.HasPrefix(lines[i], " ") && !strings.HasPrefix(l, "- ") {
				break
			}
		}
	}
	if mdBlockTagRe.MatchString(src) {
		lines = tagsAsMarkdown(lines)
	}
	p := &mdParser{refs: map[string]string{}}
	kept := lines[:0:0]
	fence := ""
	for _, l := range lines { // links written once, below, and used by name
		if m := mdFenceRe.FindStringSubmatch(l); m != nil {
			if fence == "" {
				fence = m[2]
			} else if strings.HasPrefix(m[2], fence) {
				fence = ""
			}
		}
		if m := mdRefRe.FindStringSubmatch(l); m != nil && fence == "" && !strings.HasPrefix(m[1], "^") {
			p.refs[strings.ToLower(m[1])] = m[2]
			continue
		}
		kept = append(kept, l)
	}
	p.blocks(kept, 0)
	return p.out
}

var mdBlockTagRe = regexp.MustCompile(`(?im)^ {0,3}<(h[1-6]|table)\b[^<>]*>`)

// tagsAsMarkdown is Markdown whose headings and tables are written as a web page has them, <h1 align="center"> and
// <table>, as many a README's are, with those as Markdown too.
func tagsAsMarkdown(lines []string) []string {
	out := lines[:0:0]
	fence, open := "", false // a table that isn't closed: then none after it is either
	for i := 0; i < len(lines); i++ {
		if m := mdFenceRe.FindStringSubmatch(lines[i]); m != nil {
			if fence == "" {
				fence = m[2]
			} else if strings.HasPrefix(m[2], fence) {
				fence = ""
			}
		}
		m := mdBlockTagRe.FindStringSubmatch(lines[i])
		if m == nil || fence != "" {
			out = append(out, lines[i])
			continue
		}
		tag, end, deep := strings.ToLower(m[1]), -1, 0
		most := min(len(lines), i+10) // a heading's few lines
		if tag == "table" {
			if most = len(lines); open {
				most = 0
			}
		}
		for k := i; k < most && end < 0; k++ {
			l := strings.ToLower(lines[k])
			if deep += strings.Count(l, "<"+tag) - strings.Count(l, "</"+tag); deep <= 0 {
				end = k
			}
		}
		if end < 0 {
			open = open || tag == "table"
			out = append(out, lines[i])
			continue
		}
		out = append(out, "")
		out = append(out, strings.Split(strings.TrimSpace(htmlMarkdown(strings.Join(lines[i:end+1], "\n"))), "\n")...)
		out = append(out, "")
		i = end
	}
	return out
}

type mdParser struct {
	refs map[string]string
	out  []mdPiece
	deep int // in how many links and pictures the words being read are
}

type mdListAt struct {
	mark int  // where its points' marks stand
	text int  // and their words
	nums bool // it counts
}

func mdIndent(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }

func (p *mdParser) blocks(lines []string, quote int) {
	var lists []mdListAt // the lists the line is in, the outermost first
	gap := false         // a blank line came before
	put := func(b mdPiece) {
		b.quote = quote
		p.out = append(p.out, b)
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if strings.TrimSpace(l) == "" {
			gap = true
			continue
		}
		ind := mdIndent(l)
		// What's further left than a list's words ends the list, unless it's one of its points.
		if m := mdItemRe.FindStringSubmatch(l); m == nil || mdRuleRe.MatchString(l) {
			for len(lists) > 0 && ind < lists[len(lists)-1].text && (gap || startsBlock(lines, i)) && ind <= lists[len(lists)-1].mark {
				lists = lists[:len(lists)-1]
			}
		}
		under := len(lists) > 0
		level := max(len(lists)-1, 0)
		switch {
		case mdBreakRe.MatchString(l):
			put(mdPiece{kind: mdPageBreak})
		case mdFenceRe.MatchString(l):
			m := mdFenceRe.FindStringSubmatch(l)
			b := mdPiece{kind: mdCode, level: level, more: under}
			for i++; i < len(lines); i++ {
				if e := mdFenceRe.FindStringSubmatch(lines[i]); e != nil && strings.HasPrefix(e[2], m[2]) && strings.TrimSpace(e[3]) == "" {
					break
				}
				c := lines[i]
				c = c[min(mdIndent(c), len(m[1])):]
				b.code = append(b.code, strings.TrimRight(c, " "))
			}
			put(b)
		case mdHeadRe2.MatchString(l):
			m := mdHeadRe2.FindStringSubmatch(l)
			lists = nil
			if runs := p.inline(m[2]); len(runs) > 0 {
				put(mdPiece{kind: mdHeading, level: len(m[1]), runs: runs})
			}
		case mdRuleRe.MatchString(l):
			lists = nil
			put(mdPiece{kind: mdRule})
		case mdQuoteRe.MatchString(l) && quote < mdDeep:
			var in []string
			for ; i < len(lines); i++ {
				m := mdQuoteRe.FindStringSubmatch(lines[i])
				if m == nil {
					if strings.TrimSpace(lines[i]) == "" || startsBlock(lines, i) {
						break
					}
					in = append(in, lines[i]) // a quote's line that forgot its mark
					continue
				}
				in = append(in, m[1])
			}
			i--
			p.blocks(in, quote+1)
		case isTable(lines, i):
			b := mdPiece{kind: mdTable, level: level, more: under}
			head := tableCells(l)
			for _, c := range tableCells(lines[i+1]) {
				a := byte(0)
				switch left, right := strings.HasPrefix(c, ":"), strings.HasSuffix(c, ":"); {
				case left && right:
					a = 'c'
				case right:
					a = 'r'
				case left:
					a = 'l'
				}
				b.align = append(b.align, a)
			}
			wide := len(head)
			b.rows = append(b.rows, p.cells(head, wide))
			for i += 2; i < len(lines) && strings.TrimSpace(lines[i]) != "" && strings.Contains(lines[i], "|"); i++ {
				b.rows = append(b.rows, p.cells(tableCells(lines[i]), wide))
			}
			i--
			put(b)
		case mdItemRe.MatchString(l):
			m := mdItemRe.FindStringSubmatch(l)
			mark, nums := len(m[1]), m[2][0] >= '0' && m[2][0] <= '9'
			at := mark + len(m[2]) + 1
			for len(lists) > 1 && mark <= lists[len(lists)-2].mark || len(lists) > 0 && mark < lists[len(lists)-1].mark && (len(lists) == 1 || mark < lists[len(lists)-2].text) {
				lists = lists[:len(lists)-1]
			}
			fresh := false
			switch k := len(lists) - 1; {
			case k < 0, mark >= lists[k].text && len(lists) < mdDeep, mark > lists[k].mark+1 && len(lists) < mdDeep:
				lists, fresh = append(lists, mdListAt{mark, at, nums}), true
			default:
				fresh = lists[k].nums != nums
				lists[k] = mdListAt{mark, at, nums}
			}
			b := mdPiece{kind: mdItem, level: len(lists) - 1, fresh: fresh}
			if nums {
				b.order, _ = strconv.Atoi(strings.TrimRight(m[2], ".)"))
				b.order = min(b.order, 32_000)
				if b.order == 0 && fresh {
					b.order = 1
				}
			}
			words := []string{m[3]}
			if t := mdTaskRe.FindStringSubmatch(m[3]); t != nil {
				b.task, words[0] = strings.ToLower(t[1])[0], t[2]
			}
			for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" && !startsBlock(lines, i+1) {
				i++
				words = append(words, strings.TrimLeft(lines[i], " "))
			}
			b.runs = p.paragraph(words)
			put(b)
		case ind >= 4 && !under && gap: // code, set in by four spaces
			b := mdPiece{kind: mdCode}
			for ; i < len(lines) && (strings.TrimSpace(lines[i]) == "" || mdIndent(lines[i]) >= 4); i++ {
				b.code = append(b.code, strings.TrimRight(lines[i][min(4, len(lines[i])):], " "))
			}
			i--
			for len(b.code) > 0 && b.code[len(b.code)-1] == "" {
				b.code = b.code[:len(b.code)-1]
			}
			put(b)
		default:
			words := []string{strings.TrimLeft(l, " ")}
			head := 0
			for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
				if t := strings.TrimSpace(lines[i+1]); !under && mdIndent(lines[i+1]) < 4 && (strings.Trim(t, "=") == "" || strings.Trim(t, "-") == "" && len(t) > 1) {
					head = map[byte]int{'=': 1, '-': 2}[t[0]] // underlined: a heading
					i++
					break
				}
				if startsBlock(lines, i+1) {
					break
				}
				i++
				words = append(words, strings.TrimLeft(lines[i], " "))
			}
			if runs := p.paragraph(words); len(runs) > 0 {
				b := mdPiece{kind: mdPara, level: level, more: under, runs: runs}
				if head > 0 {
					b = mdPiece{kind: mdHeading, level: head, runs: runs}
				}
				put(b)
			}
		}
		gap = false
	}
}

// startsBlock says whether a line starts something of its own, and doesn't go on with the paragraph before it.
func startsBlock(lines []string, i int) bool {
	l := lines[i]
	if m := mdItemRe.FindStringSubmatch(l); m != nil && (m[3] != "" || m[2][0] >= '0') {
		return true
	}
	return mdFenceRe.MatchString(l) || mdHeadRe2.MatchString(l) || mdRuleRe.MatchString(l) || mdQuoteRe.MatchString(l) || mdBreakRe.MatchString(l) || isTable(lines, i)
}

// isTable says whether a table starts at a line: its headings, then a line of dashes for as many columns.
func isTable(lines []string, i int) bool {
	if i+1 >= len(lines) || !strings.Contains(lines[i], "|") || !strings.Contains(lines[i+1], "-") || !mdDashesRe.MatchString(lines[i+1]) {
		return false
	}
	return len(tableCells(lines[i])) == len(tableCells(lines[i+1]))
}

// tableCells is a table's line, cut at its bars: not at one that's written \| or stands in code. The ` of a name, as in
// O`Brien, or after a number begins no code.
func tableCells(l string) []string {
	l = strings.TrimSpace(l)
	l = strings.TrimPrefix(l, "|")
	var out []string
	var b strings.Builder
	code := false
	for i := 0; i < len(l); i++ {
		switch c := l[i]; {
		case c == '\\' && i+1 < len(l) && l[i+1] == '|':
			b.WriteByte('|')
			i++
			continue
		case c == '\\' && i+1 < len(l) && l[i+1] == '`' && !code:
			b.WriteByte(c)
			i++
		case c == '`':
			r, _ := utf8.DecodeLastRuneInString(l[:i])
			code = !code && !unicode.IsLetter(r) && !unicode.IsDigit(r) && strings.Contains(l[i+1:], "`")
		case c == '|' && !code:
			out = append(out, strings.TrimSpace(b.String()))
			b.Reset()
			continue
		}
		b.WriteByte(l[i])
	}
	if s := strings.TrimSpace(b.String()); s != "" || len(out) == 0 {
		out = append(out, s)
	}
	return out
}

func (p *mdParser) cells(cells []string, wide int) [][]mdRun {
	if wide > mdPad {
		wide = min(wide, len(cells))
	}
	out := make([][]mdRun, wide)
	for i := range out {
		if i < len(cells) {
			out[i] = p.inline(cells[i])
		}
	}
	return out
}

// paragraph is a paragraph's words from its lines: each line's end kept, but for lines wrapped to a width, which
// go on. Two spaces or a backslash at a line's end always end it.
func (p *mdParser) paragraph(lines []string) []mdRun {
	wrapped := wrappedLines(lines)
	var out []mdRun
	var text strings.Builder
	flush := func(brk bool) {
		out = append(out, p.inline(text.String())...)
		text.Reset()
		if brk && len(out) > 0 {
			out = append(out, mdRun{brk: true})
		}
	}
	for i, l := range lines {
		hard := strings.HasSuffix(l, "  ") || strings.HasSuffix(l, "\\") && !strings.HasSuffix(l, "\\\\")
		l = strings.TrimSpace(strings.TrimSuffix(strings.TrimRight(l, " "), map[bool]string{true: "\\", false: "\x00"}[hard]))
		if text.Len() > 0 {
			text.WriteByte(' ')
		}
		text.WriteString(l)
		if i < len(lines)-1 && (hard || !wrapped) && (text.Len() > mdNear || !openMark(text.String())) {
			flush(true)
		}
	}
	flush(false)
	return out
}

// wrappedLines says whether lines were cut to a width rather than ended on purpose: all but the last are long, and
// about as long as each other.
func wrappedLines(lines []string) bool {
	most, least, ends := 0, 1<<30, 0
	for i, l := range lines {
		n := utf8.RuneCountInString(strings.TrimSpace(l))
		if i == len(lines)-1 {
			break
		}
		most, least = max(most, n), min(least, n)
		if t := strings.TrimRight(l, " *_\"'”’)"); strings.HasSuffix(t, ".") || strings.HasSuffix(t, "!") || strings.HasSuffix(t, "?") || strings.HasSuffix(t, ":") {
			ends++
		}
	}
	return len(lines) > 1 && most >= 55 && most <= 130 && least*10 >= most*6 && ends*2 <= len(lines)-1
}

// openMark says whether bold or a link begun in some words hasn't ended in them: it goes on in the next line.
func openMark(s string) bool {
	return strings.Count(s, "**")%2 == 1 || strings.Count(s, "`")%2 == 1 || strings.LastIndex(s, "[") > strings.LastIndex(s, "]")
}

var (
	mdTagRe  = regexp.MustCompile(`(?i)^<(/?)(br|b|strong|i|em|u|s|del|strike|sub|sup|span|font|small|big|mark|center|p|div|a|img|code|kbd|ins|details|summary)\b([^>]*)>`)
	mdSrcRe  = regexp.MustCompile(`(?i)\bsrc\s*=\s*["']([^"']+)["']`)
	mdAltRe  = regexp.MustCompile(`(?i)\balt\s*=\s*["']([^"']*)["']`)
	mdHrefRe = regexp.MustCompile(`(?i)\bhref\s*=\s*["']([^"']+)["']`)
	mdURLRe  = regexp.MustCompile(`^https?://[^\s<>"]+`)
)

// mdMark is a run of stars, underscores or tildes that may begin or end a look.
type mdMark struct {
	at     int // the run it stands before
	c      byte
	n      int
	opens  bool
	closes bool
}

// inline reads a line's words: their looks, links, code and pictures.
func (p *mdParser) inline(s string) []mdRun {
	p.deep++
	defer func() { p.deep-- }()
	var ends map[int]int // where each [ is closed, once there's one
	last := 0            // the last )
	link := func(i int) (words, to string, n int) {
		if p.deep > 4 {
			return "", "", 0
		}
		if ends == nil {
			ends, last = bracketEnds(s), strings.LastIndexByte(s, ')')
		}
		end := ends[i]
		if end > last && strings.HasPrefix(s[end+1:], "(") {
			return "", "", 0
		}
		return p.bracket(s[i:], end-i)
	}
	comments := true // there may be a comment's end further on
	var runs []mdRun
	var marks []mdMark
	var text strings.Builder
	var tag mdRun // looks given by tags
	flush := func() {
		if text.Len() > 0 {
			r := tag
			r.text = html.UnescapeString(text.String())
			runs = append(runs, r)
			text.Reset()
		}
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && strings.IndexByte("\\`*_{}[]()#+-.!|~>\"'$%&,/:;<=?@^", s[i+1]) >= 0:
			if s[i+1] == '&' { // an ampersand as it is, not the start of a name for a letter
				text.WriteString("&amp;")
			} else {
				text.WriteByte(s[i+1])
			}
			i += 2
			continue
		case c == '`':
			n := 1
			for i+n < len(s) && s[i+n] == '`' {
				n++
			}
			if j := strings.Index(s[i+n:], s[i:i+n]); j >= 0 {
				flush()
				code := s[i+n : i+n+j]
				if t := strings.TrimSpace(code); t != "" {
					code = strings.TrimSuffix(strings.TrimPrefix(code, " "), " ")
				}
				r := tag
				r.text, r.code = code, true
				runs = append(runs, r)
				i += 2*n + j
				for i < len(s) && s[i] == '`' {
					i++
				}
				continue
			}
			text.WriteString(s[i : i+n])
			i += n
			continue
		case c == '!' && i+1 < len(s) && s[i+1] == '[':
			if alt, to, n := link(i + 1); n > 0 && to != "" {
				flush()
				runs = append(runs, mdRun{text: plainRuns(p.inline(alt)), pic: to})
				i += 1 + n
				continue
			}
		case c == '[':
			if words, to, n := link(i); n > 0 && to != "" {
				flush()
				for _, r := range p.inline(words) {
					r.link = to
					r.bold, r.italic, r.struck = r.bold || tag.bold, r.italic || tag.italic, r.struck || tag.struck
					runs = append(runs, r)
				}
				i += n
				continue
			}
		case c == '<':
			j := strings.IndexByte(s[i:min(i+mdNear, len(s))], '>')
			if j < 0 && len(s) > i+4 && strings.EqualFold(s[i:i+4], "<img") { // its picture may be in it, and long
				j = strings.IndexByte(s[i:], '>')
			}
			if j > 1 {
				if u := s[i+1 : i+j]; mdURLRe.FindString(u) == u || strings.Contains(u, "@") && !strings.ContainsAny(u, " /<") {
					flush()
					to := u
					if !strings.HasPrefix(u, "http") {
						to = "mailto:" + u
					}
					r := tag
					r.text, r.link = u, to
					runs = append(runs, r)
					i += j + 1
					continue
				}
			}
			if m := mdTagRe.FindStringSubmatch(s[i : i+j+1]); m != nil {
				flush()
				on := m[1] == ""
				switch strings.ToLower(m[2]) {
				case "br":
					runs = append(runs, mdRun{brk: true})
				case "b", "strong":
					tag.bold = on
				case "i", "em":
					tag.italic = on
				case "s", "del", "strike":
					tag.struck = on
				case "code", "kbd":
					tag.code = on
				case "a":
					tag.link = ""
					if h := mdHrefRe.FindStringSubmatch(m[3]); h != nil && on {
						tag.link = html.UnescapeString(h[1])
					}
				case "img":
					if src := mdSrcRe.FindStringSubmatch(m[3]); src != nil {
						r := mdRun{pic: html.UnescapeString(src[1])}
						if a := mdAltRe.FindStringSubmatch(m[3]); a != nil {
							r.text = html.UnescapeString(a[1])
						}
						runs = append(runs, r)
					}
				}
				i += len(m[0])
				continue
			}
			if comments && strings.HasPrefix(s[i:], "<!--") {
				if j := strings.Index(s[i:], "-->"); j > 0 {
					i += j + 3
					continue
				}
				comments = false
			}
		case c == 'h' && (i == 0 || !letterBefore(s, i)):
			if u := mdURLRe.FindString(s[i:]); u != "" {
				u = strings.TrimRight(u, ".,;:!?*_'\"”’")
				if strings.HasSuffix(u, ")") && strings.Count(u, "(") < strings.Count(u, ")") {
					u = strings.TrimSuffix(u, ")")
				}
				flush()
				r := tag
				r.text, r.link = u, u
				runs = append(runs, r)
				i += len(u)
				continue
			}
		case c == '*' || c == '_' || c == '~':
			n := 1
			for i+n < len(s) && s[i+n] == c {
				n++
			}
			if c == '~' && n != 2 {
				text.WriteString(s[i : i+n])
				i += n
				continue
			}
			before, _ := utf8.DecodeLastRuneInString(s[:i])
			after, _ := utf8.DecodeRuneInString(s[i+n:])
			spaceB, spaceA := i == 0 || unicode.IsSpace(before), i+n == len(s) || unicode.IsSpace(after)
			punctB, punctA := !spaceB && (unicode.IsPunct(before) || unicode.IsSymbol(before)), !spaceA && (unicode.IsPunct(after) || unicode.IsSymbol(after))
			left := !spaceA && (!punctA || spaceB || punctB)
			right := !spaceB && (!punctB || spaceA || punctA)
			m := mdMark{c: c, n: n, opens: left, closes: right}
			if c == '_' { // not inside a word: snake_case_name
				m.opens, m.closes = left && (!right || punctB), right && (!left || punctA)
			}
			flush()
			m.at = len(runs)
			runs = append(runs, mdRun{text: s[i : i+n]})
			marks = append(marks, m)
			i += n
			continue
		}
		_, w := utf8.DecodeRuneInString(s[i:])
		text.WriteString(s[i : i+w])
		i += w
	}
	flush()
	for k := 0; k < len(marks); k++ { // each mark that ends a look finds the one that began it
		end := &marks[k]
		if !end.closes {
			continue
		}
		for j := k - 1; j >= max(k-mdLooks, 0) && end.n > 0; j-- {
			open := &marks[j]
			if open.c != end.c || !open.opens || open.n == 0 || (open.closes || end.opens) && (open.n+end.n)%3 == 0 && !(open.n%3 == 0 && end.n%3 == 0) {
				continue
			}
			n := 1
			if open.n >= 2 && end.n >= 2 {
				n = 2
			}
			for x := open.at + 1; x < end.at; x++ {
				switch {
				case end.c == '~':
					runs[x].struck = true
				case n == 2:
					runs[x].bold = true
				default:
					runs[x].italic = true
				}
			}
			for x := j + 1; x < k; x++ { // marks between them that found no partner are only marks
				marks[x].opens, marks[x].closes = false, false
			}
			open.n -= n
			end.n -= n
			runs[open.at].text = runs[open.at].text[n:]
			runs[end.at].text = runs[end.at].text[n:]
			j++ // the same mark may begin another look
			if open.n == 0 {
				j--
			}
		}
	}
	return joinRuns(runs)
}

func letterBefore(s string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// bracketEnds is where each [ in s is closed. Read once for all of them: a page of nothing but brackets would be
// looked through again for each.
func bracketEnds(s string) map[int]int {
	ends := map[int]int{}
	var open []int
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '`': // not in code
			n := 1
			for i+n < len(s) && s[i+n] == '`' {
				n++
			}
			if j := strings.Index(s[i+n:], s[i:i+n]); j >= 0 {
				for i += n + j; i+n < len(s) && s[i+n] == '`'; {
					i++
				}
			}
			i += n - 1
		case '[':
			open = append(open, i)
		case ']':
			if k := len(open); k > 0 {
				ends[open[k-1]] = i
				open = open[:k-1]
			}
		}
	}
	return ends
}

// bracket reads "[words](to)", "[words][name]" or "[name]" at the start of s, whose ] is at end: how long it is, 0
// when it's none.
func (p *mdParser) bracket(s string, end int) (words, to string, n int) {
	if end <= 0 {
		return "", "", 0
	}
	words, rest := s[1:end], s[end+1:]
	if strings.HasPrefix(rest, "(") {
		if len(rest) > 6 && strings.EqualFold(rest[1:6], "data:") { // a picture in the words themselves
			if j := strings.IndexByte(rest, ')'); j > 0 {
				return words, html.UnescapeString(strings.TrimSpace(rest[1:j])), end + 1 + j + 1
			}
			return "", "", 0
		}
		depth := 0
		for i := 0; i < len(rest) && i < mdNear; i++ {
			switch rest[i] {
			case '\\':
				i++
				continue
			case '(':
				depth++
			case ')':
				depth--
			}
			if depth > 0 {
				continue
			}
			to := strings.TrimSpace(rest[1:i])
			if strings.HasPrefix(to, "<") && strings.Contains(to, ">") {
				to = to[1:strings.IndexByte(to, '>')]
			} else if j := strings.IndexAny(to, "\"'"); j > 0 && to[j-1] == ' ' { // its title
				to = strings.TrimSpace(to[:j])
			}
			return words, html.UnescapeString(to), end + 1 + i + 1
		}
		return "", "", 0
	}
	if strings.HasPrefix(rest, "[") {
		if j := strings.IndexByte(rest[:min(mdNear, len(rest))], ']'); j > 0 {
			name := rest[1:j]
			if name == "" && len(words) <= mdNear {
				name = words
			}
			if to := p.refs[strings.ToLower(name)]; to != "" {
				return words, to, end + 1 + j + 1
			}
		}
	}
	if len(words) > mdNear {
		return "", "", 0
	}
	if to := p.refs[strings.ToLower(words)]; to != "" {
		return words, to, end + 1
	}
	return "", "", 0
}

// joinRuns puts runs that look alike together, and drops empty ones.
func joinRuns(runs []mdRun) []mdRun {
	var out []mdRun
	var more strings.Builder // the words of out's last run, once others have joined it
	end := func() {
		if more.Len() > 0 {
			out[len(out)-1].text = more.String()
			more.Reset()
		}
	}
	for _, r := range runs {
		if r.text == "" && r.pic == "" && !r.brk {
			continue
		}
		if k := len(out) - 1; k >= 0 && !r.brk && !out[k].brk && r.pic == "" && out[k].pic == "" {
			a, b := out[k], r
			a.text, b.text = "", ""
			if a == b {
				if more.Len() == 0 {
					more.WriteString(out[k].text)
				}
				more.WriteString(r.text)
				continue
			}
		}
		end()
		out = append(out, r)
	}
	end()
	for len(out) > 0 && out[len(out)-1].brk {
		out = out[:len(out)-1]
	}
	return out
}
