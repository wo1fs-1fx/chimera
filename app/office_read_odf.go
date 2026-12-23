package main

// OpenDocument files (LibreOffice's own): a text's words as a Word file's are given, a sheet's rows as Excel's, a
// presentation's slides as PowerPoint's. All of it is in one part, content.xml.

import (
	"context"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

type odfReader struct {
	ctx  context.Context
	d    *xml.Decoder
	out  *docLines
	text strings.Builder // the paragraph being read
	n    int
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
	r := &odfReader{ctx: ctx, d: d, out: &docLines{as: readAsFrom(ctx)}}
	switch kind {
	case "ods":
		return r.sheets(z)
	case "odp":
		return r.slides(z)
	}
	if err := r.words(); err != nil && len(r.out.lines) == 0 {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return r.out.text("an OpenDocument text's words"), nil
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
		r.text.WriteString(strings.Repeat(" ", min(max(n, 1), 200)))
	case "tab":
		r.text.WriteByte('\t')
	case "line-break":
		r.text.WriteByte('\n')
	case "note-citation", "tracked-changes", "annotation-end", "sequence-decls", "variable-decls", "forms", "event-listeners":
		return true, skipElement(r.d)
	default:
		return false, nil
	}
	return true, nil
}

func (r *odfReader) take() string {
	s := strings.TrimSpace(docWord(r.text.String()))
	r.text.Reset()
	return s
}

// words reads a text document.
func (r *odfReader) words() error {
	var (
		lists   int // how deep in lists it is
		first   []bool
		cells   [][]string
		head    int
		depth   int      // paragraphs open: a note's stands in its paragraph's
		held    []string // the words of the paragraphs around it
		noted   []string
		content int
	)
	put := func(s string) {
		if s == "" {
			return
		}
		if k := len(cells) - 1; k >= 0 && len(cells[k]) > 0 {
			c := &cells[k][len(cells[k])-1]
			*c = strings.TrimSpace(*c + " " + s)
			return
		}
		switch {
		case head > 0:
			s = strings.Repeat("#", min(head, 6)) + " " + strings.Join(strings.Fields(s), " ")
		case lists > 0:
			mark := "  "
			if len(first) > 0 && first[len(first)-1] {
				mark, first[len(first)-1] = "- ", false
			}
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
			case "automatic-styles", "font-face-decls", "scripts", "tracked-changes", "forms", "sequence-decls", "variable-decls", "creator", "date", "date-string", "creator-initials":
				if err := skipElement(r.d); err != nil {
					return xmlEnd(err)
				}
			case "p", "h":
				if depth > 0 { // a note or a text box in a paragraph
					held = append(held, r.text.String())
					r.text.Reset()
				}
				depth++
				if head = 0; e.Name.Local == "h" {
					head, _ = strconv.Atoi(attr(e, "outline-level"))
					head = max(head, 1)
				}
			case "list":
				lists++
			case "list-item", "list-header":
				first = append(first, true)
			case "note-body", "annotation":
				content++
			case "table-row":
				cells = append(cells, []string{})
			case "table-cell", "covered-table-cell":
				if k := len(cells) - 1; k >= 0 && len(cells[k]) < 1000 {
					cells[k] = append(cells[k], "")
				}
			}
		case xml.CharData:
			if depth > 0 && r.text.Len() < docWordsMax {
				r.text.Write(e)
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "p", "h":
				if depth == 0 {
					continue
				}
				depth--
				s := r.take()
				if len(held) > 0 {
					r.text.WriteString(held[len(held)-1])
					held = held[:len(held)-1]
					if s != "" && content > 0 {
						noted = append(noted, s)
						s = ""
					}
				}
				put(s)
				if depth == 0 {
					head = 0
				}
			case "list":
				lists = max(lists-1, 0)
			case "list-item", "list-header":
				if len(first) > 0 {
					first = first[:len(first)-1]
				}
			case "note-body", "annotation":
				content = max(content-1, 0)
				if len(noted) > 0 {
					fmt.Fprintf(&r.text, " [note: %s]", strings.Join(noted, " "))
					noted = nil
				}
			case "table-row":
				if k := len(cells) - 1; k >= 0 {
					row := cells[k]
					cells = cells[:k]
					if line := tableRow(row); strings.Trim(line, "| ") != "" {
						put(line)
					}
				}
			}
		}
	}
	return nil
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
			case "automatic-styles", "font-face-decls", "scripts", "shapes", "named-expressions", "database-ranges":
				if err := skipElement(r.d); err != nil {
					bad = xmlEnd(err)
				}
			case "table":
				n++
				s = newSheet(r.out, n, total, attr(e, "name"), false)
				row = 0
			case "table-row":
				again, col, cells = repeats(e, "number-rows-repeated", sheetRowsMax), 0, cells[:0]
			case "table-cell", "covered-table-cell":
				wide, inCell = repeats(e, "number-columns-repeated", sheetColsMax), true
				value, formula = odfValue(e), odfFormula(attr(e, "formula"))
				r.text.Reset()
			case "p":
				if inCell && r.text.Len() > 0 {
					r.text.WriteByte(' ')
				}
			case "annotation": // a comment on the cell
				annotate++
			}
		case xml.CharData:
			if inCell && annotate == 0 && r.text.Len() < 1<<20 {
				r.text.Write(e)
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "annotation":
				annotate = max(annotate-1, 0)
			case "table-cell", "covered-table-cell":
				inCell = false
				text := r.take()
				if value != "" {
					text = value
				}
				if formula != "" && s != nil {
					s.formula(row+1, col, formula, false)
				}
				if text != "" {
					n := min(wide, 256)  // the same thing many times over is seldom meant
					if r.out.as != nil { // its limits hold
						n = min(wide, 16_384)
					}
					if len(text) > 1000 {
						n = min(n, 1)
					}
					for k := range n {
						cells = append(cells, sheetCell{col + k, text})
					}
				}
				col += wide
			case "table-row":
				if s == nil {
					continue
				}
				if len(cells) > 0 {
					same := min(again, 1000)
					if r.out.as != nil {
						same = min(again, sheetRowsMax)
					}
					for k := 0; k < same && !r.out.full; k++ {
						s.row(row+1+k, append([]sheetCell(nil), cells...))
					}
				}
				row += again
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
	if r.ctx.Err() != nil {
		return nil, r.ctx.Err()
	}
	if s != nil {
		s.end()
	}
	if n == 0 || bad != nil && len(r.out.lines) <= n {
		return nil, errDocBroken
	}
	return r.out.text("an OpenDocument sheet file " + ofParts(total, "sheet", "sheets") + ", each row a line of CSV"), nil
}

// odfValue is a cell's own value, where it says more plainly than its words what's in it: a number without its
// marks, a date as 2026-12-22.
func odfValue(e xml.StartElement) string {
	switch attr(e, "value-type") {
	case "float", "currency":
		return numberText(attr(e, "value"), cellFormat{}, false)
	case "percentage":
		return numberText(attr(e, "value"), cellFormat{cellPercent}, false)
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
			case "automatic-styles", "font-face-decls", "scripts":
				if err := skipElement(r.d); err != nil {
					bad = xmlEnd(err)
				}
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
			case "page-number", "date", "time":
				if para > 0 {
					if err := skipElement(r.d); err != nil {
						bad = xmlEnd(err)
					}
				}
			}
		case xml.CharData:
			if para > 0 && r.text.Len() < 1<<20 {
				r.text.Write(e)
			}
		case xml.EndElement:
			switch e.Name.Local {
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
	if r.ctx.Err() != nil {
		return nil, r.ctx.Err()
	}
	if n == 0 {
		return nil, errDocBroken
	}
	return r.out.text("an OpenDocument presentation " + ofParts(total, "slide", "slides")), nil
}
