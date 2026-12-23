package main

// How a Word file counts its lists: what stands before each point, as Word writes it: "7.1", "(a)", "Article IV". A
// contract is cited by these, so they have to be the ones the person sees. Several lists may count on together, each
// depth begins again under the next point above it, and a number may name those above it.

import (
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
)

const wordListsMax = 50_000 // kinds of lists, and lists, in a document

// listLevel is how a list counts at one depth.
type listLevel struct {
	there  bool   // the file says something of it
	kind   string // how its numbers are written: "decimal", "lowerLetter"; "bullet" for a mark
	text   string // what stands before a point, "%1.%2": each number by its depth, from 1
	from   int
	wide   int    // digits a number has at least, zeros before it
	goesOn bool   // it doesn't begin again under the next point above it
	digits bool   // the numbers it names are all written in digits
	box    string // a box to tick, as Markdown has it
	style  string // the style of the paragraphs that stand at this depth
}

// listKind is a kind of list. All lists of one kind count on together.
type listKind struct {
	levels [9]listLevel
	like   string  // the style whose levels it has
	at     [9]int  // how far each depth has counted
	on     [9]bool // and whether it has begun
}

// docList is a list, by its number.
type docList struct {
	kind   *listKind
	levels [9]listLevel
	anew   [9]bool // where it begins again, whatever its kind has counted
	begun  bool
}

func (r *wordReader) readLists(d *docXML) {
	r.lists = map[string]*docList{}
	kinds, named := map[string]*listKind{}, map[string]*listKind{}
	var (
		levels *[9]listLevel // the ones being read, of a kind of list or of a list
		kind   *listKind
		list   *docList
		l      = &listLevel{} // the depth being read
		at     int
	)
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
		n, bad := strconv.Atoi(v)
		switch e.Name.Local {
		case "abstractNum":
			kind, list, l = &listKind{}, nil, &listLevel{}
			levels = &kind.levels
			if len(kinds) < wordListsMax {
				kinds[attr(e, "abstractNumId")] = kind
			}
		case "styleLink":
			if kind != nil && len(named) < wordListsMax {
				named[v] = kind
			}
		case "numStyleLink":
			if kind != nil {
				kind.like = v
			}
		case "num":
			kind, list, l, levels = nil, &docList{}, &listLevel{}, nil
			if len(r.lists) < wordListsMax {
				r.lists[attr(e, "numId")] = list
			}
		case "abstractNumId":
			if k := kinds[v]; k != nil && list != nil {
				if o := named[k.like]; k.like != "" && o != nil {
					k = o
				}
				list.kind, list.levels, levels = k, k.levels, &list.levels
			}
		case "lvl", "lvlOverride":
			if at, bad = strconv.Atoi(attr(e, "ilvl")); bad != nil || at < 0 || at > 8 || levels == nil {
				at, l = 0, &listLevel{} // one there can't be
				continue
			}
			if l = &levels[at]; e.Name.Local == "lvl" {
				*l = listLevel{there: true, kind: "decimal", from: 1, text: "%" + strconv.Itoa(at+1) + "."}
			}
		case "startOverride":
			if bad == nil && list != nil && levels != nil {
				l.from, list.anew[at] = n, true
			}
		case "start":
			if bad == nil {
				l.from = n
			}
		case "numFmt":
			if l.kind = v; v == "custom" { // "001, 002, 003, ..."
				first, _, _ := strings.Cut(attr(e, "format"), ",")
				l.wide = min(len(first), 9)
			}
		case "lvlText":
			l.text = v[:min(len(v), 60)]
			l.box = map[string]string{"☐": "[ ] ", "☒": "[x] ", "☑": "[x] "}[v]
		case "lvlRestart":
			l.goesOn = v == "0"
		case "isLgl":
			l.digits = xmlOn(e)
		case "pStyle":
			l.style = v
		}
	}
}

// counted is what stands before a paragraph that's a list's point, and counts it: a number as Word writes it, or a
// mark. Both empty: nothing stands there.
func (r *wordReader) counted(p *wordPara) (number, mark string) {
	if p.list == "" || p.list == "0" {
		return "", ""
	}
	list := r.lists[p.list]
	if list == nil || list.kind == nil {
		return "", "- "
	}
	kind, l := list.kind, list.levels[p.level]
	if !list.begun {
		list.begun = true
		for i, anew := range list.anew {
			kind.on[i] = kind.on[i] && !anew
		}
	}
	if kind.on[p.level] {
		kind.at[p.level]++
	} else {
		kind.at[p.level], kind.on[p.level] = l.from, true
	}
	for i := p.level + 1; i < 9; i++ { // what's under it begins again
		kind.on[i] = kind.on[i] && list.levels[i].goesOn
	}
	if !l.there || l.kind == "bullet" {
		return "", "- " + l.box
	}
	var b strings.Builder
	for i := 0; i < len(l.text); i++ {
		if i+1 == len(l.text) || l.text[i] != '%' || l.text[i+1] < '1' || l.text[i+1] > '9' {
			b.WriteByte(l.text[i])
			continue
		}
		i++
		k := int(l.text[i] - '1')
		if k > p.level {
			continue
		}
		o := list.levels[k]
		n := kind.at[k]
		if !kind.on[k] { // none has come yet
			n = o.from
		}
		if l.digits && o.kind != "decimalZero" { // Section 1.01 of Article I
			o.kind = "decimal"
		}
		b.WriteString(listNumber(n, o.kind, o.wide))
	}
	return strings.TrimSpace(docWord(strings.ToValidUTF8(b.String(), ""))), ""
}

// levelOf is how deep a paragraph stands in its list when only its style says so.
func (l *docList) levelOf(style string) int {
	if l != nil && style != "" {
		for i := range l.levels {
			if l.levels[i].style == style {
				return i
			}
		}
	}
	return 0
}

// listNumber writes a number as a list of a kind does.
func listNumber(n int, kind string, wide int) string {
	s, letters := "", []rune(nil)
	switch kind {
	case "none", "bullet":
		return ""
	case "lowerLetter", "upperLetter":
		letters = []rune("abcdefghijklmnopqrstuvwxyz")
	case "russianLower", "russianUpper":
		letters = []rune("абвгдежзиклмнопрстуфхцчшщэюя")
	case "lowerRoman", "upperRoman":
		s = roman(n)
	case "ordinal":
		s = strconv.Itoa(n) + "th"
		if k := n % 10; k > 0 && k < 4 && n/10%10 != 1 {
			s = strconv.Itoa(n) + []string{"st", "nd", "rd"}[k-1]
		}
	case "decimalZero":
		wide = 2
	}
	if k := len(letters); k > 0 && n > 0 && n <= 9*k { // after z come aa and bb
		s = strings.Repeat(string(letters[(n-1)%k]), (n-1)/k+1)
	}
	if strings.HasSuffix(kind, "Upper") || strings.HasPrefix(kind, "upper") {
		s = strings.ToUpper(s)
	}
	if s == "" {
		s = strconv.Itoa(n)
		if n >= 0 && len(s) < wide {
			s = strings.Repeat("0", wide-len(s)) + s
		}
	}
	return s
}

// roman is a number in Roman letters, "" for one that has none.
func roman(n int) string {
	if n < 1 || n > 3999 {
		return ""
	}
	var b strings.Builder
	for _, x := range []struct {
		n int
		s string
	}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
		for ; n >= x.n; n -= x.n {
			b.WriteString(x.s)
		}
	}
	return b.String()
}

// mdCountRe is a number Markdown has a list for.
var mdCountRe = regexp.MustCompile(`^\d{1,9}[.)]$`)

// under is how many of the points still open the next one stands in.
func (r *wordReader) under(level int) int {
	for n := len(r.open); n > 0 && r.open[n-1] >= level; n-- {
		r.open = r.open[:n-1]
	}
	return len(r.open)
}
