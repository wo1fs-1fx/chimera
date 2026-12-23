package main

// OpenDocument files (LibreOffice's own): a text's words as a Word file's are given, a sheet's rows as Excel's, a
// presentation's slides as PowerPoint's. All of it is in one part, content.xml.

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

type odfReader struct {
	ctx   context.Context
	d     *docXML
	out   *docLines
	text  *strings.Builder // the paragraph being read
	above map[string]int   // the looks that stand above the line (1) or below it (-1), by name
	spans []int            // of the stretches open, where each stands
	was   int              // where the words written last stand
	lists *odfLists        // how its lists and headings count
	n     int
}

// odfPara is a paragraph with another one in it: a note's stands in its paragraph's.
type odfPara struct {
	text  *strings.Builder
	spans []int
	head  int
}

// odfRow is a table's row being read.
type odfRow struct {
	cells [][]byte
	again int // how many times the cell being read stands there
}

func (r *odfReader) next() (xml.Token, error) {
	if r.n++; r.n%4096 == 0 && r.ctx.Err() != nil {
		return nil, r.ctx.Err()
	}
	return r.d.RawToken()
}

func (z *docZip) odfWords(ctx context.Context, kind string) (*docText, error) {
	d, err := z.xml("content.xml")
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errDocBroken
	}
	r := &odfReader{ctx: ctx, d: d, out: &docLines{as: readAsFrom(ctx)}, text: &strings.Builder{}, above: map[string]int{}, lists: newOdfLists()}
	switch kind {
	case "ods":
		return r.sheets(z)
	case "odp":
		return r.slides(z)
	}
	if d, _ := z.xml("styles.xml"); d != nil {
		for {
			t, err := d.RawToken()
			if err != nil {
				break
			}
			if e, ok := t.(xml.StartElement); ok {
				r.lists.style(e)
			}
		}
	}
	if err := r.words(); err != nil {
		if len(r.out.lines) == 0 {
			return nil, err
		}
		r.out.broken(ctx)
	}
	return r.out.text("an OpenDocument text's words"), nil
}

// write adds to the words being read. More of them than a document may have ends the reading.
func (r *odfReader) write(s string) {
	if r.out.takes(len(s)) {
		r.text.WriteString(s)
	}
}

// says adds what stands between two tags.
func (r *odfReader) says(s string) {
	up := 0
	if k := len(r.spans) - 1; k >= 0 {
		up = r.spans[k]
	}
	r.write(shifted(s, up, r.was, lastByte(r.text.String())))
	r.was = up
}

// looks reads which of the looks stand above the line, or below it.
func (r *odfReader) looks() error {
	name := ""
	for deep := 1; deep > 0; {
		t, err := r.next()
		if err != nil {
			return err
		}
		switch e := t.(type) {
		case xml.StartElement:
			deep++
			r.lists.style(e)
			switch e.Name.Local {
			case "style":
				name = attr(e, "name")
			case "text-properties": // "super 58%", or "-33% 58%"
				switch at := attr(e, "text-position"); {
				case at == "" || strings.HasPrefix(at, "0%") || len(r.above) >= 10_000:
				case strings.HasPrefix(at, "sub"), strings.HasPrefix(at, "-"):
					r.above[name] = -1
				default:
					r.above[name] = 1
				}
			}
		case xml.EndElement:
			deep--
		}
	}
	return nil
}

// inline takes what stands between a paragraph's words: spaces, tabs, line ends, and what isn't its words. It says
// whether the element was one of those.
func (r *odfReader) inline(e xml.StartElement) (bool, error) {
	switch e.Name.Local {
	case "s":
		n, err := strconv.Atoi(attr(e, "c"))
		if err != nil {
			n = 1
		}
		r.write(strings.Repeat(" ", min(max(n, 1), 200)))
	case "tab":
		r.write("\t")
	case "line-break":
		r.write("\n")
	case "span":
		if up := r.above[attr(e, "style-name")]; len(r.spans) < 10_000 {
			r.spans = append(r.spans, up)
		}
	case "note-citation", "tracked-changes", "annotation-end", "sequence-decls", "variable-decls", "forms", "event-listeners":
		return true, skipElement(r.d)
	default:
		return false, nil
	}
	return true, nil
}

func (r *odfReader) take() string {
	s := strings.Clone(strings.TrimSpace(docWord(r.text.String()))) // without all that stood around it
	r.text.Reset()
	return s
}

// words reads a text document.
func (r *odfReader) words() error {
	var (
		lists   int // how deep in lists it is
		first   []bool
		number  string // what stands before the heading being read
		rows    []*odfRow
		head    int
		depth   int       // paragraphs open
		held    []odfPara // the ones around the one being read
		noted   []string
		content int
	)
	put := func(s string) {
		mark := "  "
		if k := len(first) - 1; lists > 0 && k >= 0 && first[k] { // a point counts though nothing's written in it
			first[k] = false
			if n := r.lists.counted(); n != "" {
				mark = n + " "
			} else if mark = "- "; head > 0 {
				mark = ""
			}
		} else if head > 0 {
			mark = number + " "
		}
		if s == "" {
			return
		}
		if k := len(rows) - 1; k >= 0 && len(rows[k].cells) > 0 {
			c := &rows[k].cells[len(rows[k].cells)-1]
			*c = moreWords(*c, s)
			return
		}
		switch {
		case head > 0:
			s = strings.Repeat("#", min(head, 6)) + " " + strings.Join(strings.Fields(mark+s), " ")
		case lists > 0:
			s = strings.Repeat("  ", min(lists, 9)-1) + mark + strings.ReplaceAll(s, "\n", " ")
		}
		for _, l := range strings.Split(s, "\n") {
			if l = strings.TrimRight(l, " \t"); l != "" {
				r.out.add(l)
			}
		}
	}
	for !r.out.full {
		t, err := r.next()
		if err != nil {
			put(r.take())
			return xmlEnd(err)
		}
		switch e := t.(type) {
		case xml.StartElement:
			if depth > 0 {
				if did, err := r.inline(e); err != nil {
					return xmlEnd(err)
				} else if did {
					continue
				}
			}
			switch e.Name.Local {
			case "automatic-styles":
				if err := r.looks(); err != nil {
					return xmlEnd(err)
				}
			case "font-face-decls", "scripts", "tracked-changes", "forms", "sequence-decls", "variable-decls":
				if err := skipElement(r.d); err != nil {
					return xmlEnd(err)
				}
			case "creator", "date", "date-string", "creator-initials":
				if e.Name.Space == "text" { // a field among the words, not whose comment it is
					continue
				}
				if err := skipElement(r.d); err != nil {
					return xmlEnd(err)
				}
			case "p", "h":
				if depth >= 40 {
					if err := skipElement(r.d); err != nil {
						return xmlEnd(err)
					}
					continue
				}
				if depth > 0 { // a note or a text box in a paragraph
					held = append(held, odfPara{r.text, r.spans, head})
					r.text = &strings.Builder{}
				}
				depth++
				r.spans, r.was = nil, 0
				if head = 0; e.Name.Local == "h" {
					head, _ = strconv.Atoi(attr(e, "outline-level"))
					head = max(head, 1)
					number = ""
					if k := len(first) - 1; lists == 0 || k < 0 || !first[k] {
						number = r.lists.heading(e, head)
					}
				}
			case "list":
				lists++
				r.lists.begin(e)
			case "list-item", "list-header":
				first = append(first, true)
				r.lists.point(e)
			case "note-body", "annotation":
				content++
			case "table-row":
				if len(rows) < 40 {
					rows = append(rows, &odfRow{})
				} else if err := skipElement(r.d); err != nil {
					return xmlEnd(err)
				}
			case "table-cell", "covered-table-cell":
				if k := len(rows) - 1; k >= 0 && len(rows[k].cells) < rowCellsMax {
					rows[k].cells, rows[k].again = append(rows[k].cells, nil), repeats(e, "number-columns-repeated", 63)
				}
			}
		case xml.CharData:
			if depth > 0 {
				r.says(string(e))
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "span":
				r.spanEnds()
			case "p", "h":
				if depth == 0 {
					continue
				}
				depth--
				s := r.take()
				if k := len(held) - 1; k >= 0 && s != "" && content > 0 {
					noted = append(noted, s)
					s = ""
				}
				put(s)
				if head = 0; len(held) > 0 {
					k := len(held) - 1
					r.text, r.spans, head = held[k].text, held[k].spans, held[k].head
					held = held[:k]
				}
			case "list":
				lists = max(lists-1, 0)
				r.lists.end()
			case "list-item", "list-header":
				if len(first) > 0 {
					first = first[:len(first)-1]
				}
				r.lists.pointEnds()
			case "note-body", "annotation":
				content = max(content-1, 0)
				if len(noted) > 0 {
					s := "[note: " + strings.Join(noted, " ") + "]"
					if last := lastByte(r.text.String()); last == 0 || last == ' ' { // a comment stands before what it's on
						s += " "
					} else {
						s = " " + s
					}
					r.write(s)
					noted = nil
				}
			case "table-cell", "covered-table-cell":
				if k := len(rows) - 1; k >= 0 && len(rows[k].cells) > 0 {
					c := rows[k].cells[len(rows[k].cells)-1]
					for ; rows[k].again > 1 && len(rows[k].cells) < rowCellsMax && r.out.takes(len(c)); rows[k].again-- {
						rows[k].cells = append(rows[k].cells, bytes.Clone(c))
					}
				}
			case "table-row":
				if k := len(rows) - 1; k >= 0 {
					row := rows[k]
					rows = rows[:k]
					if line := tableRow(rowWords(row.cells)); strings.Trim(line, "| ") != "" && r.out.takes(len(line)) {
						put(line)
					}
				}
			}
		}
	}
	return nil
}

func (r *odfReader) spanEnds() {
	r.spans = r.spans[:max(len(r.spans)-1, 0)]
}

// repeats is how many times a row or a cell stands there, written once.
func repeats(e xml.StartElement, name string, most int) int {
	n, err := strconv.Atoi(attr(e, name))
	if err != nil || n < 1 {
		return 1
	}
	return min(n, most)
}

func (r *odfReader) sheets(z *docZip) (*docText, error) {
	total := 0 // counted first, for "sheet 2 of 5"
	if d, _ := z.xml("content.xml"); d != nil {
		for {
			t, err := d.RawToken()
			if err != nil {
				break
			}
			if e, ok := t.(xml.StartElement); ok && e.Name.Local == "table" {
				total++
			}
		}
	}
	var (
		s        *sheetOut
		n, row   int // the sheet, and its row
		col      int
		cells    []sheetCell
		again    int // how many times the row stands there
		wide     int // and the cell
		inCell   bool
		value    string
		formula  string
		bad      error
		annotate int
	)
	for !r.out.full {
		t, err := r.next()
		if err != nil {
			bad = xmlEnd(err)
			break
		}
		switch e := t.(type) {
		case xml.StartElement:
			if inCell {
				if did, err := r.inline(e); err != nil {
					bad = xmlEnd(err)
				} else if did {
					continue
				}
			}
			switch e.Name.Local {
			case "automatic-styles":
				bad = xmlEnd(r.looks())
			case "font-face-decls", "scripts", "shapes", "named-expressions", "database-ranges":
				bad = xmlEnd(skipElement(r.d))
			case "table":
				if n >= 10_000 {
					r.out.full = true
					continue
				}
				n++
				s = newSheet(r.out, n, total, attr(e, "name"), false)
				row = 0
			case "table-row":
				again, col, cells = repeats(e, "number-rows-repeated", sheetRowsMax), 0, cells[:0]
				r.out.read = 0
			case "table-cell", "covered-table-cell":
				wide, inCell = repeats(e, "number-columns-repeated", sheetColsMax), true
				value, formula = odfValue(e, r.out.as != nil), odfFormula(attr(e, "formula"))
				r.text.Reset()
				r.spans, r.was = nil, 0
			case "p":
				if inCell && r.text.Len() > 0 {
					r.write(" ")
				}
			case "annotation": // a comment on the cell
				annotate++
			}
		case xml.CharData:
			if inCell && annotate == 0 && r.text.Len() < 1<<20 {
				r.says(string(e))
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "span":
				r.spanEnds()
			case "annotation":
				annotate = max(annotate-1, 0)
			case "table-cell", "covered-table-cell":
				inCell = false
				text := r.take()
				if value != "" && !filledUpAs(text, value) {
					text = value
				} else if value != "" && r.out.as != nil {
					text = filledMark + text
				}
				if formula != "" && s != nil {
					s.formula(row+1, col, formula, false)
				}
				if text != "" && row < sheetRowsMax {
					n := min(wide, sheetColsMax-col)
					told := n
					if r.out.as == nil { // the same thing many times over is told, not written each time
						told = min(n, map[bool]int{true: 1, false: 256}[len(text) > 1000])
					}
					for k := range told {
						cells = append(cells, sheetCell{col + k, text})
					}
					if told < n {
						cells = append(cells, sheetCell{col + told, "[the same up to column " + colName(col+n-1) + "]"})
					}
				}
				col = min(col+wide, sheetColsMax)
			case "table-row":
				if s == nil {
					continue
				}
				if len(cells) > 0 && row < sheetRowsMax {
					same := min(again, sheetRowsMax-row)
					told := same
					if r.out.as == nil {
						told = min(same, 1000)
					}
					for k := 0; k < told && !r.out.full && (k%4096 > 0 || r.ctx.Err() == nil); k++ {
						s.row(row+1+k, append([]sheetCell(nil), cells...))
					}
					if told < same {
						s.alike(same - told)
					}
				}
				row = min(row+again, sheetRowsMax)
			case "table":
				if s != nil {
					s.end()
					s = nil
				}
			}
		}
		if bad != nil || r.ctx.Err() != nil {
			break
		}
	}
	if n == 0 || bad != nil && len(r.out.lines) <= n {
		return nil, errDocBroken
	}
	if bad != nil {
		r.out.broken(r.ctx)
	}
	if s != nil {
		s.end()
	}
	return r.out.text("an OpenDocument sheet file " + ofParts(total, "sheet", "sheets") + ", each row a line of CSV"), nil
}

// odfValue is a cell's own value, where it says more plainly than its words what's in it: a number without its
// marks, a date as 2026-12-22.
// all: a percentage with every digit it has.
func odfValue(e xml.StartElement, all bool) string {
	switch attr(e, "value-type") {
	case "float", "currency":
		return numberText(attr(e, "value"), cellFormat{}, false)
	case "percentage":
		return cellLook{cellFormat: cellFormat{cellPercent}}.says(attr(e, "value"), false, all)
	case "date":
		d, clock, _ := strings.Cut(attr(e, "date-value"), "T")
		if clock = strings.TrimSuffix(clock, ":00"); clock != "" && clock != "00:00" {
			d += " " + clock
		}
		return d
	case "time": // PT14H30M00S
		var h, m, s int
		if _, err := fmt.Sscanf(attr(e, "time-value"), "PT%dH%dM%dS", &h, &m, &s); err == nil {
			t := fmt.Sprintf("%02d:%02d", h, m)
			if s != 0 {
				t += fmt.Sprintf(":%02d", s)
			}
			return t
		}
	case "boolean":
		return strings.ToUpper(attr(e, "boolean-value"))
	}
	return ""
}

// filledUpAs says whether a cell shows its number filled up with zeros, or cut by dashes, as a ZIP code, an account or
// a part is written: 02139 for 2139, 078-05-1120.
func filledUpAs(shown, value string) bool {
	if shown == "" || strings.Trim(shown, "0123456789-") != "" || shown[0] == '-' || shown[0] != '0' && !strings.Contains(shown, "-") {
		return false
	}
	return firstNonEmpty(strings.TrimLeft(strings.ReplaceAll(shown, "-", ""), "0"), "0") == value && shown != value
}

// odfFormula is a formula as Excel writes it: of:=SUM([.B2:.B5]) is SUM(B2:B5).
func odfFormula(f string) string {
	if f == "" {
		return ""
	}
	if _, after, ok := strings.Cut(f, ":="); ok {
		f = after
	}
	f = strings.TrimPrefix(f, "=")
	return strings.NewReplacer("[.", "", ":.", ":", "[$", "", "].", "", "]", "", ";", ",").Replace(f)
}

func (r *odfReader) slides(z *docZip) (*docText, error) {
	total := 0
	if d, _ := z.xml("content.xml"); d != nil {
		for {
			t, err := d.RawToken()
			if err != nil {
				break
			}
			if e, ok := t.(xml.StartElement); ok && e.Name.Local == "page" && e.Name.Space == "draw" {
				total++
			}
		}
	}
	var (
		n, lists  int
		para      int
		title     bool // in the title's box
		notes     bool
		noted     []string
		bad       error
		sayTitles []string
	)
	for !r.out.full && bad == nil {
		t, err := r.next()
		if err != nil {
			bad = xmlEnd(err)
			break
		}
		switch e := t.(type) {
		case xml.StartElement:
			if para > 0 {
				if did, err := r.inline(e); err != nil {
					bad = xmlEnd(err)
					continue
				} else if did {
					continue
				}
			}
			switch e.Name.Local {
			case "automatic-styles":
				bad = xmlEnd(r.looks())
			case "font-face-decls", "scripts":
				bad = xmlEnd(skipElement(r.d))
			case "page":
				if e.Name.Space != "draw" {
					continue
				}
				n++
				r.out.section(fmt.Sprintf("slide %d", n), fmt.Sprintf("slide %d of %d", n, total))
				noted = nil
			case "frame":
				if c := attr(e, "class"); c == "title" {
					title, sayTitles = true, nil
				}
			case "notes":
				notes = true
			case "list":
				lists++
			case "p", "h":
				para++
				r.text.Reset()
				r.spans, r.was = nil, 0
			case "page-number", "date", "time":
				if para > 0 {
					if err := skipElement(r.d); err != nil {
						bad = xmlEnd(err)
					}
				}
			}
		case xml.CharData:
			if para > 0 && r.text.Len() < 1<<20 {
				r.says(string(e))
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "span":
				r.spanEnds()
			case "p", "h":
				para = max(para-1, 0)
				s := strings.Join(strings.Fields(r.take()), " ")
				switch {
				case s == "" || n == 0:
				case notes:
					noted = append(noted, s)
				case title:
					sayTitles = append(sayTitles, s)
				case lists > 0:
					r.out.add(strings.Repeat("  ", min(lists, 9)-1) + "- " + s)
				default:
					r.out.add(s)
				}
			case "frame":
				if title && len(sayTitles) > 0 {
					r.out.add("# " + strings.Join(sayTitles, " "))
				}
				title = false
			case "list":
				lists = max(lists-1, 0)
			case "notes":
				if notes = false; len(noted) > 0 {
					r.out.add("Notes: " + strings.Join(noted, " "))
				}
			}
		}
	}
	if n == 0 {
		return nil, errDocBroken
	}
	if bad != nil {
		r.out.broken(r.ctx)
	}
	return r.out.text("an OpenDocument presentation " + ofParts(total, "slide", "slides")), nil
}
