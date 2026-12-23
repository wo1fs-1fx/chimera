package main

// A Word file's words, as Markdown says them: its headings with #, its lists, its tables a row a line, its links,
// then its footnotes, its comments and what stands at the top and the foot of its pages. Deleted words that Word
// still keeps (tracked changes) are left out, inserted ones are in.

import (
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

// wordStyle is what a paragraph's style says of it.
type wordStyle struct {
	head  int    // a heading's level, from 1 (0: none)
	list  string // the list it's in, by number
	level int
	based string
	code  bool
}

// wordNumbers is a kind of list: for each level whether it counts, and from where.
type wordNumbers map[int]struct {
	counts bool
	from   int
	box    string // a box to tick, as Markdown has it
}

// wordPara is a paragraph being read.
type wordPara struct {
	text  strings.Builder
	style string
	head  int
	list  string
	level int
	set   bool    // it says itself which list it's in, or that it's in none
	runs  []mdRun // its words with their looks, for a document that's converted
}

// take adds words to a paragraph, with their looks when those are wanted.
func (r *wordReader) take(p *wordPara, words string, link []string) {
	p.text.WriteString(words)
	if r.out.as != nil {
		run := r.look
		run.text = words
		if k := len(link) - 1; k >= 0 {
			run.link = link[k]
		}
		p.runs = append(p.runs, run)
	}
}

// drawn puts a picture of the document beside the one that's made, and names it.
func (r *wordReader) drawn(p *wordPara, id string) {
	as, l := r.out.as, r.rels[id]
	if as == nil || as.dir == "" || l.To == "" || l.Out || as.pics >= docPicsMax {
		return
	}
	b, err := r.z.part(l.To)
	ext := strings.ToLower(path.Ext(l.To))
	if err != nil || len(b) == 0 || ext == ".emf" || ext == ".wmf" {
		return
	}
	as.pics++
	name := fmt.Sprintf("picture%d%s", as.pics, map[bool]string{true: ext}[len(ext) < 6 && convertKinds[ext] == filePicture])
	if os.WriteFile(filepath.Join(as.dir, name), b, 0o600) == nil {
		p.runs = append(p.runs, mdRun{pic: name, text: r.alt})
	}
	r.alt = ""
}

type wordReader struct {
	ctx    context.Context
	z      *docZip
	styles map[string]wordStyle
	lists  map[string]wordNumbers
	count  map[string]int // how far each list has counted, by list and level
	rels   map[string]docRel
	out    *docLines
	look   mdRun  // how the words being read look, when that's wanted
	alt    string // what the picture being read shows
	points bool   // the last thing written was a list's point
}

func (z *docZip) wordWords(ctx context.Context, main string) (*docText, error) {
	r := &wordReader{ctx: ctx, z: z, out: &docLines{as: readAsFrom(ctx)}, count: map[string]int{}, rels: z.rels(main)}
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
	if err := r.body(d, ""); err != nil && len(r.out.lines) == 0 {
		return nil, err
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

func (r *wordReader) readStyles(d *xml.Decoder) {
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
			if e.Name.Local == "style" && in && id != "" {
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

func (r *wordReader) readLists(d *xml.Decoder) {
	kinds := map[string]wordNumbers{}
	r.lists = map[string]wordNumbers{}
	kind, num, level := "", "", 0
	for {
		t, err := d.RawToken()
		if err != nil {
			return
		}
		e, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		v := attr(e, "val")
		switch e.Name.Local {
		case "abstractNum":
			kind, num = attr(e, "abstractNumId"), ""
			kinds[kind] = wordNumbers{}
		case "num":
			kind, num = "", attr(e, "numId")
		case "abstractNumId":
			if num != "" && kinds[v] != nil {
				r.lists[num] = kinds[v]
			}
		case "lvl":
			level, _ = strconv.Atoi(attr(e, "ilvl"))
		case "start", "numFmt", "lvlText":
			if kind == "" || kinds[kind] == nil {
				continue
			}
			l := kinds[kind][level]
			switch e.Name.Local {
			case "start":
				l.from, _ = strconv.Atoi(v)
			case "numFmt":
				l.counts = v != "bullet" && v != "none"
			default:
				l.box = map[string]string{"☐": "[ ] ", "☒": "[x] ", "☑": "[x] "}[v]
			}
			kinds[kind][level] = l
		}
	}
}

// body reads paragraphs and tables until the part, or the element until, ends.
func (r *wordReader) body(d *xml.Decoder, until string) error {
	var (
		paras []*wordPara // the one being read, and those it stands in (a text box in a paragraph)
		cells [][]string  // the row of the table being read, and of those it's in
		text  bool        // in a run's words
		link  []string    // the address of the link being read
		at    []int       // and where its words start
		first bool        // the next row is a table's first, which whole Markdown marks
		spans []int       // how many columns the cell being read is wide, in each of cells
	)
	for n := 0; ; n++ {
		if n%4096 == 0 && r.ctx.Err() != nil {
			return r.ctx.Err()
		}
		t, err := d.RawToken()
		if err != nil {
			for _, p := range paras { // it broke off in the middle: what there was of it
				r.para(p, nil)
			}
			return xmlEnd(err)
		}
		var p *wordPara
		if len(paras) > 0 {
			p = paras[len(paras)-1]
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "del", "moveFrom", "Fallback", "sectPr", "tblPr", "tblGrid", "trPr", "pPrChange", "rPrChange":
				if err := skipElement(d); err != nil {
					return xmlEnd(err)
				}
			case "p":
				if len(paras) < 40 {
					paras = append(paras, &wordPara{level: -1})
				} else if err := skipElement(d); err != nil {
					return xmlEnd(err)
				}
			case "tbl":
				first = r.out.as != nil && len(cells) == 0
			case "r":
				r.look = mdRun{}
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
			case "gridSpan":
				if k := len(spans) - 1; k >= 0 {
					spans[k], _ = strconv.Atoi(attr(e, "val"))
				}
			case "tr":
				if len(cells) < 40 {
					cells, spans = append(cells, []string{}), append(spans, 0)
				} else if err := skipElement(d); err != nil {
					return xmlEnd(err)
				}
			case "tc":
				if k := len(cells) - 1; k >= 0 {
					cells[k] = append(cells[k], "")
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
					p.runs = append(p.runs, mdRun{brk: true})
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
				if d := strings.TrimSpace(attr(e, "descr")); d != "" && p != nil {
					p.text.WriteString("[picture: " + shortLine(docWord(d), 200) + "]")
					r.alt = docWord(d)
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
			if text && p != nil && p.text.Len() < docWordsMax {
				r.take(p, string(e), link)
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "t":
				text = false
			case "hyperlink":
				if k := len(link) - 1; k >= 0 {
					if p != nil && link[k] != "" && at[k] <= p.text.Len() {
						if s := p.text.String(); strings.TrimSpace(s[at[k]:]) != "" && !strings.Contains(s[at[k]:], link[k]) {
							p.text.Reset()
							p.text.WriteString(s[:at[k]] + "[" + s[at[k]:] + "](" + link[k] + ")")
						}
					}
					link, at = link[:k], at[:k]
				}
			case "p":
				if p == nil {
					continue
				}
				paras = paras[:len(paras)-1]
				var cell *string
				if k := len(cells) - 1; k >= 0 && len(cells[k]) > 0 {
					cell = &cells[k][len(cells[k])-1]
				}
				r.para(p, cell)
			case "tc": // a merged cell takes the place of several
				if k := len(cells) - 1; k >= 0 {
					cells[k] = append(cells[k], make([]string, max(min(spans[k], 63)-1, 0))...)
					spans[k] = 0
				}
			case "tr":
				if k := len(cells) - 1; k >= 0 {
					row := cells[k]
					cells, spans = cells[:k], spans[:k]
					if len(row) == 0 {
						continue
					}
					line := tableRow(row)
					if k > 0 && len(cells[k-1]) > 0 { // a table in a cell: its row's words are the cell's
						c := &cells[k-1][len(cells[k-1])-1]
						*c = strings.TrimSpace(*c + " " + strings.Trim(line, "| "))
						continue
					}
					if strings.Trim(line, "| ") != "" {
						if first {
							r.out.add("")
						}
						r.out.add(line)
						if first {
							r.out.add("|" + strings.Repeat(" --- |", len(row)))
							first = false
						}
					}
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
func (r *wordReader) para(p *wordPara, cell *string) {
	s := strings.TrimSpace(docWord(p.text.String()))
	if r.out.as != nil {
		s = docWord(runsMarkdown(p.runs))
	}
	if s == "" {
		return
	}
	if cell != nil {
		*cell = strings.TrimSpace(*cell + " " + s)
		return
	}
	st := r.styles[p.style]
	if r.out.as != nil && st.code { // as it stands, its spaces too
		words := docWord(p.text.String())
		f := tickFence(words)
		r.out.add("")
		for _, l := range append(append([]string{f}, strings.Split(words, "\n")...), f) {
			r.out.add(l)
		}
		r.points = false
		return
	}
	if p.head == 0 {
		p.head = st.head
	}
	if !p.set {
		p.list = st.list
	}
	if p.level < 0 {
		p.level = max(st.level, 0)
	}
	p.level = min(p.level, 8)
	switch {
	case p.head > 0:
		if r.out.as != nil { // it's bold as it is
			for i := range p.runs {
				p.runs[i].bold = false
			}
			s = docWord(runsMarkdown(p.runs))
		}
		s = strings.Repeat("#", min(p.head, 6)) + " " + strings.Join(strings.Fields(s), " ")
	case p.list != "" && p.list != "0":
		l := r.lists[p.list][p.level]
		mark := "- " + l.box
		if l.counts {
			k := p.list + "/" + strconv.Itoa(p.level)
			if r.count[k] == 0 {
				r.count[k] = max(l.from, 1) - 1
			}
			r.count[k]++
			mark = strconv.Itoa(r.count[k]) + ". "
		}
		for deeper := p.level + 1; deeper < 9; deeper++ { // what's under it counts from the start again
			delete(r.count, p.list+"/"+strconv.Itoa(deeper))
		}
		s = strings.Repeat("  ", p.level) + mark + strings.ReplaceAll(s, "\n", " ")
		if r.out.as != nil {
			if !r.points {
				r.out.add("")
			}
			r.points = true
			r.out.add(strings.Repeat("  ", p.level) + s) // four spaces a level: a numbered list needs three
			return
		}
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
	r.points = false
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
		if err != nil || r.ctx.Err() != nil {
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
