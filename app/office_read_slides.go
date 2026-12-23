package main

// A PowerPoint's words slide by slide: its title as write_file takes one ("# Title"), its points, its tables, what
// its pictures say they show, and what the speaker noted.

import (
	"context"
	"encoding/xml"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// slideShape is what one box on a slide says.
type slideShape struct {
	kind  string // its place on the slide: title, body, a date or a number
	lines []string
}

func (z *docZip) slideWords(ctx context.Context, main string) (*docText, error) {
	d, err := z.xml(main)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errDocBroken
	}
	rels := z.rels(main)
	var slides []string
	for len(slides) < 10_000 {
		t, err := d.RawToken()
		if err != nil {
			break
		}
		if e, ok := t.(xml.StartElement); ok && e.Name.Local == "sldId" {
			if l := rels[relAttr(e, "id")]; !l.Out && l.To != "" {
				slides = append(slides, l.To)
			}
		}
	}
	out := &docLines{}
	var broke error
	words := 0
	for i, part := range slides {
		d, err := z.xml(part)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		shapes, hidden, broken := z.slideShapes(ctx, d, z.rels(part))
		head := fmt.Sprintf("slide %d of %d", i+1, len(slides))
		if hidden {
			head += " (hidden)"
		}
		out.section(fmt.Sprintf("slide %d", i+1), head)
		title := false
		for _, s := range shapes {
			if s.kind == "title" && len(s.lines) > 0 {
				for k, l := range s.lines {
					s.lines[k] = strings.TrimSpace(strings.TrimPrefix(l, "- "))
				}
				out.add(map[bool]string{false: "# ", true: ""}[title] + strings.Join(s.lines, " "))
				title = true
				words++
			}
		}
		for _, s := range shapes {
			if s.kind == "title" {
				continue
			}
			for _, l := range s.lines {
				out.add(l)
				words++
			}
		}
		if broken != nil {
			broke = broken
			out.broken(ctx)
		}
		if note := relOf(z.rels(part), "notesSlide"); note != "" {
			if d, _ := z.xml(note); d != nil {
				shapes, _, _ := z.slideShapes(ctx, d, nil)
				for _, s := range shapes {
					if s.kind == "body" && len(s.lines) > 0 {
						for k, l := range s.lines {
							s.lines[k] = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "- "))
						}
						out.add("Notes: " + strings.Join(s.lines, " "))
						words++
					}
				}
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if out.full {
			break
		}
	}
	if len(slides) == 0 || broke != nil && words == 0 {
		return nil, errDocBroken
	}
	return out.text("a PowerPoint " + ofParts(len(slides), "slide", "slides")), nil
}

// drawingSays is what's written in a drawing kept in a part of its own: SmartArt's points, or a chart's title.
func (z *docZip) drawingSays(part string, chart bool) string {
	d, _ := z.xml(part)
	var says []string
	point, title, n := false, false, 0
	for d != nil && n < 8000 {
		t, err := d.RawToken()
		if err != nil {
			break
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "pt": // what it's drawn with are points too, of other kinds
				kind := attr(e, "type")
				point = !chart && (kind == "" || kind == "node" || kind == "asst")
				if says = append(says, ""); !point {
					says = says[:len(says)-1]
				}
			case "title":
				if title = chart && says == nil; title {
					says = []string{""}
				}
			}
		case xml.CharData:
			if (point || title) && len(says) > 0 {
				says[len(says)-1] += string(e)
				n += len(e)
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "p":
				if (point || title) && len(says) > 0 {
					says[len(says)-1] += " "
				}
			case "pt":
				point = false
			case "title":
				title = false
			}
		}
	}
	for i, s := range says {
		says[i] = strings.Join(strings.Fields(docWord(s)), " ")
	}
	words := strings.Join(nonEmpty(says), "; ")
	switch {
	case chart && words == "":
		return "[a chart]"
	case chart:
		return "[chart: " + words + "]"
	case words == "":
		return ""
	}
	return "[drawing: " + words + "]"
}

// slideShapes reads a slide's boxes, in the file's order. rels: what it points at.
func (z *docZip) slideShapes(ctx context.Context, d *docXML, rels map[string]docRel) (shapes []slideShape, hidden bool, err error) {
	var (
		at     []slideShape // the box being read, and the groups it's in
		para   strings.Builder
		level  int
		text   bool
		bare   bool // the paragraph has no mark before it
		counts int  // or a number: what its list starts from, plus one
		nums   [9]struct{ from, n int }
		skip   bool     // a field that only counts: the slide's number
		row    [][]byte // a table's
		inCell bool
		up     int // whether the words being read stand above the line (1) or below it (-1)
		was    int // and the ones before them
	)
	top := func() *slideShape {
		if len(at) == 0 {
			return nil
		}
		return &at[len(at)-1]
	}
	for n := 0; ; n++ {
		if n%4096 == 0 && ctx.Err() != nil {
			return shapes, hidden, ctx.Err()
		}
		t, err := d.RawToken()
		if err != nil {
			return shapes, hidden, xmlEnd(err)
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "sld":
				hidden = attr(e, "show") == "0" || attr(e, "show") == "false"
			case "Fallback", "extLst", "timing", "transition":
				if err := skipElement(d); err != nil {
					return shapes, hidden, xmlEnd(err)
				}
			case "sp", "graphicFrame", "pic", "cxnSp":
				clear(nums[:])
				if len(at) < 40 {
					at = append(at, slideShape{})
				} else if err := skipElement(d); err != nil {
					return shapes, hidden, xmlEnd(err)
				}
			case "cNvPr":
				if s := top(); s != nil && attr(e, "descr") != "" {
					s.lines = append(s.lines, "[picture: "+shortLine(docWord(attr(e, "descr")), 200)+"]")
				}
			case "chart", "relIds": // the second is SmartArt's
				if l := rels[firstNonEmpty(relAttr(e, "dm"), relAttr(e, "id"))]; top() != nil && !l.Out && l.To != "" {
					if s := z.drawingSays(l.To, e.Name.Local == "chart"); s != "" {
						top().lines = append(top().lines, s)
					}
				}
			case "ph":
				if s := top(); s != nil {
					s.kind = "body"
					switch k := attr(e, "type"); k {
					case "title", "ctrTitle":
						s.kind = "title"
					case "dt", "ftr", "sldNum", "hdr":
						s.kind = "edge"
					case "subTitle":
						s.kind = "words"
					}
				}
			case "p":
				para.Reset()
				level, bare, counts, up, was = 0, false, 0, 0, 0
			case "r":
				up, was = 0, up
			case "rPr":
				if n, _ := strconv.Atoi(attr(e, "baseline")); n != 0 {
					up = max(min(n, 1), -1)
				}
			case "oMath":
				s, err := equation(d, "oMath", 0)
				para.WriteString(s)
				if err != nil {
					return shapes, hidden, xmlEnd(err)
				}
			case "pPr":
				level, _ = strconv.Atoi(attr(e, "lvl"))
				level = min(max(level, 0), 8)
			case "buNone":
				bare = true
			case "buAutoNum":
				n, _ := strconv.Atoi(attr(e, "startAt"))
				counts = max(n, 1) + 1
			case "fld":
				skip = strings.HasPrefix(attr(e, "type"), "slidenum") || strings.HasPrefix(attr(e, "type"), "datetime")
			case "t":
				text = true
			case "br":
				para.WriteByte(' ')
			case "tab":
				para.WriteByte(' ')
			case "tr":
				row = nil
			case "tc":
				if inCell = true; len(row) < rowCellsMax {
					row = append(row, nil)
				}
			}
		case xml.CharData:
			if text && !skip && para.Len() < 1<<20 {
				para.WriteString(shifted(string(e), up, was, lastByte(para.String())))
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "t":
				text = false
			case "fld":
				skip = false
			case "p":
				s := strings.Join(strings.Fields(docWord(para.String())), " ")
				para.Reset()
				if s == "" {
					continue
				}
				if inCell && len(row) > 0 {
					row[len(row)-1] = moreWords(row[len(row)-1], s)
				} else if b := top(); b != nil {
					switch {
					case counts > 0:
						if nums[level].from != counts {
							nums[level].from, nums[level].n = counts, 0
						}
						s = fmt.Sprintf("%s%d. %s", strings.Repeat("  ", level), counts-1+nums[level].n, s)
						nums[level].n++
					case b.kind == "" || b.kind == "words" || bare:
						nums[level].from = 0
					default:
						nums[level].from = 0
						s = strings.Repeat("  ", level) + "- " + s
					}
					for l := level + 1; l < len(nums); l++ { // what's under it counts from the start again
						nums[l].from = 0
					}
					b.lines = append(b.lines, s)
				}
			case "tc":
				inCell = false
			case "tr":
				if b := top(); b != nil && len(row) > 0 {
					b.lines = append(b.lines, tableRow(rowWords(row)))
				}
				row = nil
			case "sp", "graphicFrame", "pic", "cxnSp":
				if s := top(); s != nil {
					if s.kind != "edge" && len(s.lines) > 0 {
						shapes = append(shapes, slideShape{s.kind, slices.Clone(s.lines)})
					}
					at = at[:len(at)-1]
				}
			}
		}
	}
}
