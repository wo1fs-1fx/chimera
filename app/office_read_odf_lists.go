package main

// How an OpenDocument text counts its lists and its headings. Its styles say how each depth is numbered, as a Word file's
// do (office_read_lists.go), and what's written says where a list goes on from another one.

import (
	"encoding/xml"
	"strconv"
	"strings"
)

// odfLevel is how a list, or the headings, count at one depth.
type odfLevel struct {
	kind          string // how its numbers are written, as listNumber has it ("": a mark, or nothing)
	before, after string
	from          int
	shows         int // how many numbers stand there: its own, and those of the depths above it
}

// odfCounts is how far each depth has counted, and whether it has begun.
type odfCounts struct {
	at [10]int
	on [10]bool
}

// odfList is a list, with those in it.
type odfList struct {
	levels *[10]odfLevel
	*odfCounts
}

type odfLists struct {
	styles map[string]*[10]odfLevel
	as     *[10]odfLevel // the style being read
	heads  [10]odfLevel  // how the headings count
	head   odfCounts
	open   []odfList             // by depth
	last   map[string]*odfCounts // the last list of each style, which another may go on from
	named  map[string]*odfCounts // and each by its own name
	from   []int                 // what the points that are open begin at, where they say (else -1)
}

func newOdfLists() *odfLists {
	return &odfLists{styles: map[string]*[10]odfLevel{}, last: map[string]*odfCounts{}, named: map[string]*odfCounts{}}
}

var odfNumbers = map[string]string{"": "", "1": "decimal", "a": "lowerLetter", "A": "upperLetter", "i": "lowerRoman", "I": "upperRoman"}

// style takes an element of a file's styles.
func (l *odfLists) style(e xml.StartElement) {
	switch e.Name.Local {
	case "list-style":
		if l.as = (&[10]odfLevel{}); len(l.styles) < wordListsMax {
			l.styles[attr(e, "name")] = l.as
		}
	case "outline-style":
		l.as = &l.heads
	case "list-level-style-number", "outline-level-style":
		n, err := strconv.Atoi(attr(e, "level"))
		if err != nil || n < 1 || n > 10 || l.as == nil {
			return
		}
		kind, known := odfNumbers[attr(e, "num-format")]
		if !known {
			kind = "decimal"
		}
		at := odfLevel{kind: kind, before: docWord(attr(e, "num-prefix")), after: docWord(attr(e, "num-suffix")), from: 1, shows: repeats(e, "display-levels", n)}
		if from, err := strconv.Atoi(attr(e, "start-value")); err == nil {
			at.from = from
		}
		l.as[n-1] = at
	}
}

// begin opens a list.
func (l *odfLists) begin(e xml.StartElement) {
	list := odfList{odfCounts: &odfCounts{}}
	name, deep := attr(e, "style-name"), len(l.open)
	if deep > 0 {
		list = l.open[deep-1]
	}
	if s := l.styles[name]; s != nil {
		list.levels = s
	}
	goesOn := attr(e, "continue-numbering") == "true"
	if deep == 0 {
		var from *odfCounts
		if other := attr(e, "continue-list"); other != "" {
			from = l.named[other]
		}
		if from == nil && goesOn {
			from = l.last[name]
		}
		if from != nil {
			list.odfCounts = from
		}
		if id := attr(e, "id"); id != "" && len(l.named) < wordListsMax {
			l.named[id] = list.odfCounts
		}
		if len(l.last) < wordListsMax {
			l.last[name] = list.odfCounts
		}
	} else if !goesOn && deep < 10 {
		list.on[deep] = false
	}
	l.open = append(l.open, list)
}

func (l *odfLists) end() {
	l.open = l.open[:max(len(l.open)-1, 0)]
}

// point opens a point of the list. from: what it says it begins at.
func (l *odfLists) point(e xml.StartElement) {
	from := -1
	if n, err := strconv.Atoi(attr(e, "start-value")); err == nil && e.Name.Local == "list-item" {
		from = n
	} else if e.Name.Local == "list-header" {
		from = -2 // it has no number
	}
	l.from = append(l.from, from)
}

func (l *odfLists) pointEnds() {
	l.from = l.from[:max(len(l.from)-1, 0)]
}

// counted is what stands before the first paragraph of the point that's open, and counts it: "2.1", or "" for a mark.
func (l *odfLists) counted() string {
	deep := len(l.open) - 1
	if deep < 0 || deep > 9 || l.open[deep].levels == nil {
		return ""
	}
	from := -1
	if k := len(l.from) - 1; k >= 0 {
		from = l.from[k]
	}
	if from == -2 {
		return ""
	}
	return l.open[deep].next(l.open[deep].levels, deep, from)
}

// heading is what stands before a heading, and counts it.
func (l *odfLists) heading(e xml.StartElement, level int) string {
	if level < 1 || level > 10 || attr(e, "is-list-header") == "true" {
		return ""
	}
	from := -1
	if n, err := strconv.Atoi(attr(e, "start-value")); err == nil && attr(e, "restart-numbering") == "true" {
		from = n
	} else if attr(e, "restart-numbering") == "true" {
		from = l.heads[level-1].from
	}
	return l.head.next(&l.heads, level-1, from)
}

// next counts one on at a depth, and says the number.
func (c *odfCounts) next(levels *[10]odfLevel, deep, from int) string {
	switch {
	case from >= 0:
		c.at[deep] = from
	case !c.on[deep]:
		c.at[deep] = levels[deep].from
	default:
		c.at[deep]++
	}
	c.on[deep] = true
	for i := deep + 1; i < len(c.on); i++ {
		c.on[i] = false
	}
	l := levels[deep]
	if l.kind == "" {
		return ""
	}
	var parts []string
	for i := max(deep-l.shows+1, 0); i <= deep; i++ {
		if levels[i].kind == "" {
			continue
		}
		n := c.at[i]
		if !c.on[i] {
			n = levels[i].from
		}
		parts = append(parts, listNumber(n, levels[i].kind, 0))
	}
	return strings.TrimSpace(l.before + strings.Join(parts, ".") + l.after)
}
