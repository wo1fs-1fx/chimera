package main

// A Word file's words, as Markdown says them: its headings with #, its lists, its tables a row a line, its links,
// then its footnotes, its comments and what stands at the top and the foot of its pages. Deleted words that Word
// still keeps (tracked changes) are left out, inserted ones are in.

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const wordRunsMax = 100_000 // stretches of a paragraph that look alike

// wordStyle is what a paragraph's style says of it.
type wordStyle struct {
	head  int    // a heading's level, from 1 (0: none)
	list  string // the list it's in, by number
	level int
	based string
	code  bool
}

// wordPara is a paragraph being read.
type wordPara struct {
	text  bytes.Buffer
	style string
	head  int
	list  string
	level int
	set   bool            // it says itself which list it's in, or that it's in none
	gone  bool            // it's deleted, and Word still keeps it
	runs  []mdRun         // its words with their looks, for a document that's converted
	last  strings.Builder // the words of the last of them
}

// run adds words to a paragraph's stretches that look alike, and says whether they begin one. One with more of them than
// anybody makes keeps its words and not their looks: each stretch takes far more memory than a few letters.
func (p *wordPara) run(look mdRun, words string) (begun bool) {
	n := len(p.runs)
	if n == 0 || p.runs[n-1].brk || p.runs[n-1].pic != "" || p.runs[n-1] != look && n < wordRunsMax {
		p.ended()
		p.runs, begun = append(p.runs, look), true
	}
	p.last.WriteString(words)
	return begun
}

// ended gives the last stretch its words.
func (p *wordPara) ended() {
	if p.last.Len() > 0 {
		p.runs[len(p.runs)-1].text = p.last.String()
		p.last.Reset()
	}
}

// take adds words to a paragraph, with their looks when those are wanted.
func (r *wordReader) take(p *wordPara, words string, link []string) {
	if !r.out.takes(len(words)) {
		return
	}
	p.text.WriteString(words)
	if r.out.as != nil {
		look := r.look
		if k := len(link) - 1; k >= 0 {
			look.link = link[k]
		}
		if p.run(look, words) { // each stretch of a link's words has the address again
			r.out.takes(len(look.link))
		}
	}
}

// drawn puts a picture of the document beside the one that's made, and names it. One that can't be is counted, and
// stands there as what it shows.
func (r *wordReader) drawn(p *wordPara, id string) {
	as, l := r.out.as, r.rels[id]
	if as == nil || as.dir == "" {
		return
	}
	name, there := r.pics[l.To] // a logo on every page is one picture
	if !there && l.To != "" && !l.Out {
		switch ext := strings.ToLower(path.Ext(l.To)); {
		case ext == ".emf" || ext == ".wmf":
			as.drawings++
		case as.pics >= docPicsMax:
			as.morePics++
		default:
			b, err := r.z.part(l.To)
			name = fmt.Sprintf("picture%d%s", as.pics+1, map[bool]string{true: ext}[len(ext) < 6 && convertKinds[ext] == filePicture])
			if err != nil || len(b) == 0 || os.WriteFile(filepath.Join(as.dir, name), b, 0o600) != nil {
				as.badPics++
				name = ""
				break
			}
			as.pics++
		}
		r.pics[l.To] = name
	}
	if name == "" {
		p.run(mdRun{}, pictureSays(r.alt))
	} else {
		p.ended()
		p.runs = append(p.runs, mdRun{pic: name, text: r.alt})
	}
	r.alt = ""
}

// pictureSays is what stands for a picture among words: what it says it shows.
func pictureSays(alt string) string {
	if alt == "" {
		return ""
	}
	return "[picture: " + shortLine(alt, 200) + "]"
}

type wordReader struct {
	ctx    context.Context
	z      *docZip
	styles map[string]wordStyle
	lists  map[string]*docList
	rels   map[string]docRel
	pics   map[string]string // the pictures put beside it, by their part
	out    *docLines
	look   mdRun  // how the words being read look, when that's wanted
	up     int    // whether they stand above the line (1) or below it (-1)
	was    int    // and the ones before them
	alt    string // what the picture being read shows
	points bool   // the last thing written was a list's point
	open   []int  // the points the next one may stand under, by their depths
}

func (z *docZip) wordWords(ctx context.Context, main string) (*docText, error) {
	r := &wordReader{ctx: ctx, z: z, out: &docLines{as: readAsFrom(ctx)}, pics: map[string]string{}, rels: z.rels(main)}
	if d, _ := z.xml(firstNonEmpty(relOf(r.rels, "styles"), "word/styles.xml")); d != nil {
		r.readStyles(d)
	}
	if d, _ := z.xml(firstNonEmpty(relOf(r.rels, "numbering"), "word/numbering.xml")); d != nil {
		r.readLists(d)
	}
	d, err := z.xml(main)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errDocBroken
	}
	if err := r.body(d, ""); err != nil {
		if len(r.out.lines) == 0 {
			return nil, err
		}
		r.out.broken(r.ctx)
	}
	words := len(r.out.lines)
	r.out.as = nil // what stands beside the words comes as words
	for _, x := range [][3]string{{"footnotes", "footnote", "footnotes"}, {"endnotes", "endnote", "endnotes"}, {"comments", "comment", "comments"}} {
		r.notes(relOf(r.rels, x[0]), x[1], x[2])
	}
	r.edges()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	t := r.out.text("a Word file's words")
	if words == 0 && len(r.out.lines) == 0 {
		t.empty = "a Word file with no words in it"
	}
	return t, nil
}

func (r *wordReader) readStyles(d *docXML) {
	r.styles = map[string]wordStyle{}
	id, in := "", false
	var s wordStyle
	for {
		t, err := d.RawToken()
		if err != nil {
			break
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "style":
				in = attr(e, "type") == "paragraph"
				id, s = attr(e, "styleId"), wordStyle{level: -1}
			case "name":
				n := strings.ToLower(attr(e, "val"))
				if n == "title" {
					s.head = 1
				} else if rest, ok := strings.CutPrefix(n, "heading "); ok && s.head == 0 {
					s.head, _ = strconv.Atoi(rest)
				}
				s.code = n == "code" || strings.HasSuffix(n, " code") || strings.HasPrefix(n, "code ") || n == "html preformatted" || n == "macro text"
			case "basedOn":
				s.based = attr(e, "val")
			case "outlineLvl":
				if n, err := strconv.Atoi(attr(e, "val")); err == nil && n >= 0 && n < 9 && s.head == 0 {
					s.head = n + 1
				}
			case "numId":
				s.list = attr(e, "val")
			case "ilvl":
				s.level, _ = strconv.Atoi(attr(e, "val"))
			}
		case xml.EndElement:
			if e.Name.Local == "style" && in && id != "" && len(r.styles) < wordListsMax {
				r.styles[id], in = s, false
			}
		}
	}
	// A style has what the one it's based on has, a few steps back.
	for id, s := range r.styles {
		for b, n := s.based, 0; b != "" && n < 12; n++ {
			o, ok := r.styles[b]
			if !ok {
				break
			}
			if s.head == 0 {
				s.head = o.head
			}
			if s.list == "" {
				s.list = o.list
			}
			if s.level < 0 {
				s.level = o.level
			}
			b = o.based
		}
		r.styles[id] = s
	}
}

// wordRow is a table's row being read.
type wordRow struct {
	cells [][]byte
	wide  int // how many columns the cell being read takes the place of
}

// columns adds empty cells, for what isn't there or lies under a merged one.
func (w *wordRow) columns(n int) {
	w.cells = append(w.cells, make([][]byte, max(min(n, 63, rowCellsMax-len(w.cells)), 0))...)
}

// body reads paragraphs and tables until the part, or the element until, ends.
func (r *wordReader) body(d *docXML, until string) error {
	var (
		paras []*wordPara // the one being read, and those it stands in (a text box in a paragraph)
		rows  []*wordRow  // the row of the table being read, and of those it's in
		text  bool        // in a run's words
		props bool        // in what a paragraph says of itself
		link  []string    // the address of the link being read
		at    []int       // and where its words start
		table []string    // a table's rows in whole Markdown, written when it ends
		first int         // how many cells its first one has
		wide  int         // and its widest
		tick  bool        // a form's box is ticked
	)
	tabled := func() { // what stands past the first row's cells Markdown leaves out
		for i, l := range table {
			if i == 0 {
				r.out.add("")
				l += strings.Repeat("  |", wide-first)
			}
			if r.out.add(l); i == 0 {
				r.out.add("|" + strings.Repeat(" --- |", wide))
			}
		}
		if len(table) > 0 {
			table, wide, r.points, r.open = nil, 0, false, nil
		}
	}
	for n := 0; ; n++ {
		if n%4096 == 0 && r.ctx.Err() != nil {
			return r.ctx.Err()
		}
		t, err := d.RawToken()
		if err != nil {
			tabled()
			for _, p := range paras { // it broke off in the middle: what there was of it
				r.para(p, nil)
			}
			return xmlEnd(err)
		}
		var p *wordPara
		if len(paras) > 0 {
			p = paras[len(paras)-1]
		}
		var row *wordRow
		if len(rows) > 0 {
			row = rows[len(rows)-1]
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "del", "moveFrom", "Fallback", "sectPr", "tblPr", "tblPrEx", "tblGrid", "pPrChange", "rPrChange", "trPrChange", "tcPrChange":
				if props && p != nil && (e.Name.Local == "del" || e.Name.Local == "moveFrom") {
					p.gone = true
				}
				if err := skipElement(d); err != nil {
					return xmlEnd(err)
				}
			case "p":
				if len(paras) < 40 {
					paras = append(paras, &wordPara{level: -1})
					r.up, r.was = 0, 0
				} else if err := skipElement(d); err != nil {
					return xmlEnd(err)
				}
			case "pPr":
				props = true
			case "r":
				r.look, r.was, r.up = mdRun{}, r.up, 0
			case "b", "i", "strike":
				if v := attr(e, "val"); r.out.as != nil && v != "0" && v != "false" {
					switch e.Name.Local {
					case "b":
						r.look.bold = true
					case "i":
						r.look.italic = true
					default:
						r.look.struck = true
					}
				}
			case "vertAlign":
				r.up = vertAligns[attr(e, "val")]
			case "rStyle":
				switch strings.ToLower(attr(e, "val")) {
				case "strong":
					r.look.bold = true
				case "emphasis":
					r.look.italic = true
				}
			case "blip":
				if p != nil {
					r.drawn(p, relAttr(e, "embed"))
				}
			case "imagedata": // as Word drew them before
				if p != nil {
					r.drawn(p, relAttr(e, "id"))
				}
			case "chart", "relIds": // the second is SmartArt's
				if id := firstNonEmpty(relAttr(e, "dm"), relAttr(e, "id")); p != nil && id != "" {
					says := pictureSays(r.alt)
					if l := r.rels[id]; says == "" && !l.Out && l.To != "" {
						says = r.z.drawingSays(l.To, e.Name.Local == "chart")
					}
					if r.out.as != nil {
						r.out.as.drawings++
						p.run(mdRun{}, says)
						r.alt = ""
					} else if r.alt == "" { // (what it shows is told already)
						p.text.WriteString(says)
					}
				}
			case "oMath":
				s, err := equation(d, "oMath", 0)
				if p != nil {
					if b := lastByte(p.text.Bytes()); b >= '0' && b <= '9' && s != "" && s[0] >= '0' && s[0] <= '9' { // 5 1/2
						s = " " + s
					}
					r.look = mdRun{}
					r.take(p, s, link)
				}
				if err != nil {
					return xmlEnd(err)
				}
			case "sym":
				if p != nil {
					r.take(p, symbolOf(attr(e, "font"), attr(e, "char")), link)
				}
			case "checkBox": // a form's
				tick = false
			case "default", "checked":
				tick = xmlOn(e)
			case "gridSpan":
				if row != nil {
					row.wide, _ = strconv.Atoi(attr(e, "val"))
				}
			case "gridBefore": // the row begins further to the right
				if n, _ := strconv.Atoi(attr(e, "val")); row != nil && len(row.cells) == 0 {
					row.columns(n)
				}
			case "tr":
				if len(rows) < 40 {
					rows = append(rows, &wordRow{})
				} else if err := skipElement(d); err != nil {
					return xmlEnd(err)
				}
			case "tc":
				if row != nil {
					row.columns(1)
				}
			case "t":
				text = true
			case "tab", "ptab":
				if p != nil && attr(e, "val") == "" { // a tab stop in a style has one
					r.take(p, "\t", link)
				}
			case "br", "cr":
				if p != nil && attr(e, "type") != "page" && attr(e, "type") != "column" {
					p.text.WriteByte('\n')
					if n := len(p.runs); r.out.as != nil && n > 0 && !p.runs[n-1].brk && n < wordRunsMax {
						p.ended()
						p.runs = append(p.runs, mdRun{brk: true})
					}
				}
			case "noBreakHyphen":
				if p != nil {
					r.take(p, "-", link)
				}
			case "footnoteReference", "endnoteReference":
				if p != nil {
					r.take(p, fmt.Sprintf("[%s %s]", map[bool]string{true: "note", false: "endnote"}[e.Name.Local[0] == 'f'], attr(e, "id")), link)
				}
			case "docPr":
				r.alt = docWord(strings.TrimSpace(attr(e, "descr")))
				if p != nil {
					p.text.WriteString(pictureSays(r.alt))
				}
			case "pStyle":
				if p != nil {
					p.style = attr(e, "val")
				}
			case "outlineLvl":
				if n, err := strconv.Atoi(attr(e, "val")); p != nil && err == nil && n >= 0 && n < 9 {
					p.head = n + 1
				}
			case "numId":
				if p != nil {
					p.list, p.set = attr(e, "val"), true
				}
			case "ilvl":
				if p != nil {
					p.level, _ = strconv.Atoi(attr(e, "val"))
				}
			case "hyperlink":
				if p != nil {
					link, at = append(link, linkTo(r.rels[relAttr(e, "id")])), append(at, p.text.Len())
				}
			}
		case xml.CharData:
			if !text || p == nil {
				continue
			}
			r.take(p, shifted(string(e), r.up, r.was, lastByte(p.text.Bytes())), link)
			r.was = r.up
		case xml.EndElement:
			switch e.Name.Local {
			case "t":
				text = false
			case "pPr":
				props = false
			case "checkBox":
				if p != nil {
					r.take(p, map[bool]string{true: "☒", false: "☐"}[tick], link)
				}
			case "hyperlink":
				if k := len(link) - 1; k >= 0 {
					if p != nil && link[k] != "" && at[k] <= p.text.Len() {
						if s := string(p.text.Bytes()[at[k]:]); strings.TrimSpace(s) != "" && !strings.Contains(s, link[k]) && r.out.takes(len(link[k])) {
							p.text.Truncate(at[k])
							p.text.WriteString("[" + s + "](" + link[k] + ")")
						}
					}
					link, at = link[:k], at[:k]
				}
			case "p":
				if p == nil {
					continue
				}
				paras = paras[:len(paras)-1]
				var cell *[]byte
				if row != nil && len(row.cells) > 0 {
					cell = &row.cells[len(row.cells)-1]
				}
				r.para(p, cell)
			case "tc": // a merged cell takes the place of several
				if row != nil {
					row.columns(row.wide - 1)
					row.wide = 0
				}
			case "tr":
				if row == nil {
					continue
				}
				rows = rows[:len(rows)-1]
				if len(row.cells) == 0 {
					continue
				}
				line := tableRow(rowWords(row.cells))
				if k := len(rows) - 1; k >= 0 && len(rows[k].cells) > 0 { // a table in a cell: its row's words are the cell's
					if c := &rows[k].cells[len(rows[k].cells)-1]; r.out.takes(len(line)) {
						*c = moreWords(*c, strings.Trim(line, "| "))
					}
					break
				}
				switch {
				case strings.Trim(line, "| ") == "":
				case r.out.as == nil:
					r.out.add(line)
				default:
					if len(table) == 0 {
						first = len(row.cells)
					}
					table, wide = append(table, line), max(wide, len(row.cells))
				}
			case "tbl":
				if len(rows) == 0 {
					tabled()
				}
			case until:
				return nil
			}
		}
		if r.out.full {
			return nil
		}
	}
}

// linkTo is a link's address, when it's one a reader can use.
func linkTo(l docRel) string {
	if l.Out && (strings.HasPrefix(l.To, "http") || strings.HasPrefix(l.To, "mailto:")) && len(l.To) < 2000 && !strings.ContainsAny(l.To, " \n()") {
		return l.To
	}
	return ""
}

// para puts a finished paragraph on its line, or into its table's cell.
func (r *wordReader) para(p *wordPara, cell *[]byte) {
	p.ended()
	s := strings.TrimSpace(docWord(p.text.String()))
	if r.out.as != nil {
		s = docWord(runsMarkdown(p.runs))
	}
	st := r.styles[p.style]
	if p.head == 0 {
		p.head = st.head
	}
	if !p.set {
		p.list = st.list
	}
	if p.level < 0 {
		p.level = st.level
	}
	if p.level < 0 {
		p.level = r.lists[p.list].levelOf(p.style)
	}
	p.level = min(p.level, 8)
	number, mark := "", ""
	if !p.gone { // one with no words counts too
		number, mark = r.counted(p)
	}
	if r.out.as != nil {
		number = escapedWords(number)
	}
	if cell != nil {
		if r.out.takes(len(number)) {
			*cell = moreWords(*cell, strings.TrimSpace(number+" "+s))
		}
		return
	}
	if s == "" {
		return
	}
	if r.out.as != nil && st.code { // as it stands, its spaces too
		words := docWord(p.text.String())
		f := tickFence(words)
		r.out.add("")
		for _, l := range append(append([]string{f}, strings.Split(words, "\n")...), f) {
			r.out.add(l)
		}
		r.points, r.open = false, nil
		return
	}
	switch {
	case p.head > 0:
		if r.out.as != nil { // it's bold as it is
			for i := range p.runs {
				p.runs[i].bold = false
			}
			s = docWord(runsMarkdown(p.runs))
		}
		s = strings.Repeat("#", min(p.head, 6)) + " " + strings.Join(strings.Fields(number+" "+strings.ReplaceAll(s, "\\\n", " ")), " ")
	case number+mark != "":
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\\\n", " "), "\n", " ")
		in := r.under(p.level)
		if r.out.as == nil {
			r.open = append(r.open, p.level)
			r.out.add(strings.Repeat("  ", in) + firstNonEmpty(mark, number+" ") + s)
			return
		}
		// Four spaces a level: a numbered list needs three.
		pad := strings.Repeat("    ", in)
		if number != "" && !mdCountRe.MatchString(number) { // Markdown has no list that counts like this: the number is words
			r.points = false
			r.out.add("")
			r.out.add(pad + number + " " + s)
			return
		}
		if !r.points {
			r.out.add("")
		}
		r.points, r.open = true, append(r.open, p.level)
		r.out.add(pad + firstNonEmpty(mark, number+" ") + s)
		return
	case r.out.as != nil:
		if s = startEscaped(s); strings.HasPrefix(s, "- ") && !strings.Contains(s, "\n") { // a list whose marks were typed
			if !r.points {
				r.out.add("")
			}
			r.points = true
			r.out.add(s)
			return
		}
	default:
		s = listed(s, 0)
	}
	if r.out.as != nil {
		r.out.add("")
	}
	r.points, r.open = false, nil
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimRight(l, " \t"); l != "" {
			r.out.add(l)
		}
	}
}

// notes adds the document's footnotes, endnotes or comments, each by its number or its writer.
func (r *wordReader) notes(part, element, name string) {
	if part == "" {
		return
	}
	d, _ := r.z.xml(part)
	if d == nil {
		return
	}
	outer := r.out
	defer func() { r.out = outer }()
	begun := false
	for {
		t, err := d.RawToken()
		if err != nil {
			if xmlEnd(err) != nil && begun {
				outer.broken(r.ctx)
			}
			return
		}
		e, ok := t.(xml.StartElement)
		if !ok || e.Name.Local != element {
			continue
		}
		who := attr(e, "id")
		if kind := attr(e, "type"); kind != "" && kind != "normal" { // the line above the notes, not one of them
			continue
		}
		if element == "comment" {
			who = strings.TrimSpace(attr(e, "author"))
		}
		r.out = &docLines{}
		err = r.body(d, element)
		if s := strings.Join(r.out.lines, " "); s != "" {
			if !begun {
				outer.section(name, name)
				begun = true
			}
			if who != "" {
				s = who + ": " + s
			}
			outer.add(s)
		}
		if err != nil {
			outer.broken(r.ctx)
			return
		}
		if r.out.full {
			outer.full = true
			return
		}
	}
}

// edges adds what stands at the top and the foot of the pages, each once.
func (r *wordReader) edges() {
	seen := map[string]bool{}
	outer := r.out
	defer func() { r.out = outer }()
	begun := false
	for _, kind := range []string{"header", "footer"} {
		var parts []string
		for _, l := range r.rels {
			if l.Kind == kind && !l.Out {
				parts = append(parts, l.To)
			}
		}
		slices.Sort(parts)
		for _, part := range parts {
			d, _ := r.z.xml(part)
			if d == nil {
				continue
			}
			r.out = &docLines{}
			_ = r.body(d, "")
			for _, l := range r.out.lines {
				if strings.Trim(l, " |-0123456789") == "" || seen[l] { // a page's number alone
					continue
				}
				seen[l] = true
				if !begun {
					outer.section("top and foot of the pages", "at the top and the foot of its pages")
					begun = true
				}
				outer.add(l)
			}
		}
	}
}
