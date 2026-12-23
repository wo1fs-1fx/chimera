package main

// Totals that don't add up (Dec 23 2026). Small models can't add: asked for a total under a budget, Qwen3 4B wrote
// one of its own, $365 for $355, and said it was done. So a table with one row called Total whose number isn't what
// the ones above it come to is said before the document is written (documentFrom). It keeps quiet where it can't
// know: a table with a subtotal, a discount or an average in it, or numbers that could be added up in another way.

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

const totalWords = `(?:(?:grand|overall) )?(?:totals?|sum)(?: (?:cost|costs|price|amount|sales|hours|expenses|spent|budget|due|to pay))?`

var (
	totalRe     = regexp.MustCompile(`(?i)^` + totalWords + ` ?[:=]?$`)
	totalInRe   = regexp.MustCompile(`(?i)^` + totalWords + ` ?[:=]? (\S.*)$`) // "Total: $365" in one cell
	notAddedRe  = regexp.MustCompile(`(?i)\b(?:sub-?totals?|totals?|sum|discounts?|less|minus|paid|credits?|refunds?|balance|average|mean|median|before|after)\b`)
	sumCall     = regexp.MustCompile(`(?i)\bSUM(?:IFS?)?\(`)
	hasTotalsRe = regexp.MustCompile(`(?i)\b(?:totals?|sum)\b`)
)

// addedUp is a stretch of a column's numbers, and what they come to.
type addedUp struct {
	col, from, to, n int // its rows from 0, and how many numbers are in them
	sum              float64
	format           string
	formulas         bool
}

// offTotal is a total that isn't what the numbers above it add up to: how it's written, and those numbers.
type offTotal struct {
	addedUp
	said string
}

// amount is a cell's number, a formula's once it's worked out. Dates aren't.
func (x madeCell) amount() (n float64, format string, ok bool) {
	switch {
	case x.kind == 'n':
		n, format = x.num, x.format
	case x.kind == 'f' && x.madeFormula != nil && x.result.kind == 'n':
		n, format = x.result.num, x.result.format
	default:
		return 0, "", false
	}
	return n, format, !strings.HasPrefix(format, "date") && format != "time"
}

// totalOff finds the total of a table that doesn't add up, nil when there's none or it can't be known.
func totalOff(all [][]madeCell) *offTotal {
	rows := make([][]madeCell, len(all)) // their first hundred columns: each is gone through from the total up
	for i, r := range all {
		rows[i] = r[:min(len(r), 100)]
	}
	at, one, alone := -1, madeCell{}, false // its row, and its number when that's in the cell with its name
	for r, row := range rows {
		var full []madeCell
		for _, x := range row {
			if x.kind != 0 {
				full = append(full, x)
			}
		}
		if r == 0 || len(full) == 0 || full[0].kind != 't' {
			continue
		}
		words := strings.TrimSpace(strings.Trim(full[0].text, "*_"))
		in := madeCell{}
		if m := totalInRe.FindStringSubmatch(words); m != nil && len(full) == 1 {
			in = cellOf(m[1], false)
		}
		switch {
		case in.kind == 'n' || totalRe.MatchString(words):
			if at >= 0 {
				return nil
			}
			at, one, alone = r, in, in.kind == 'n'
		case notAddedRe.MatchString(words):
			return nil
		}
	}
	if at < 0 {
		return nil
	}
	if !alone {
		for c, x := range rows[at] {
			if _, _, ok := x.amount(); !ok || x.kind == 'f' && !sumCall.MatchString(x.text) {
				continue
			}
			if o, _ := offBy(rows[:at], c, x); o != nil {
				return o
			}
		}
		return nil
	}
	wide := 0
	for _, row := range rows[:at] {
		wide = max(wide, len(row))
	}
	var last *offTotal
	for c := range wide {
		o, right := offBy(rows[:at], c, one)
		if right {
			return nil
		}
		if o != nil {
			last = o
		}
	}
	return last
}

// offBy says whether a number is the sum of those above it in a column (right), or what comes closest to it (o).
// Neither when there's nothing to add up.
func offBy(above [][]madeCell, c int, x madeCell) (o *offTotal, right bool) {
	v, _, _ := x.amount()
	for i, a := range sumsIn(above, c) {
		if a.n < 2 {
			continue
		}
		near := 1e-6 + 1e-9*math.Abs(a.sum)
		if x.kind == 'n' { // it may be rounded
			_, point, _ := strings.Cut(x.text, ".")
			places := 0
			for places < len(point) && isDigit(point[places]) {
				places++
			}
			unit := 0.51 * math.Pow(10, -float64(places))
			if strings.HasSuffix(x.format, "%") {
				unit /= 100
			}
			near += unit
		}
		if a.formulas {
			near += 0.005 * float64(a.n)
		}
		lo, hi := math.Inf(1), math.Inf(-1)
		for r := a.from; r <= a.to; r++ {
			if c < len(above[r]) {
				if n, _, ok := above[r][c].amount(); ok {
					lo, hi = min(lo, n), max(hi, n)
				}
			}
		}
		if i == 0 && lo <= v && v <= hi { // an average weighed some way, a margin, the highest, or what's left: not a sum
			return nil, true
		}
		if strings.HasSuffix(x.format, "%") { // shares are rounded: 33%, 33% and 33% of 100%
			near += 0.0051 * float64(a.n)
		}
		off := math.Abs(v - a.sum)
		if off <= near || math.Abs(v-a.sum/float64(a.n)) <= near || v == float64(a.n) { // their average, how many there are
			return nil, true
		}
		if o == nil || off < math.Abs(v-o.sum) {
			o = &offTotal{addedUp: a, said: x.text}
			if x.kind == 'f' {
				o.said = x.result.says()
			}
		}
	}
	return o, false
}

// sumsIn are the ways the numbers over a total can be added up: up to the first gap over it, up to the next, and all
// of them.
func sumsIn(above [][]madeCell, c int) (out []addedUp) {
	a := addedUp{col: c, to: -1}
	for r := len(above) - 1; r >= 0; r-- {
		if r == 0 && a.n > 0 && len(above[0]) > 0 && above[0][0].kind == 't' { // the heading: a year in it isn't one of the numbers
			break
		}
		if c < len(above[r]) {
			if v, f, ok := above[r][c].amount(); ok {
				if a.n == 0 {
					a.to, a.format = r, f
				}
				a.from, a.n, a.sum, a.format = r, a.n+1, a.sum+v, sumLook(f, a.format)
				a.formulas = a.formulas || above[r][c].kind == 'f'
				continue
			}
		}
		if k := len(out); a.n > 0 && (k == 0 || out[k-1].n < a.n) {
			out = append(out, a)
		}
	}
	if k := len(out); a.n > 0 && (k == 0 || out[k-1].n < a.n) {
		out = append(out, a)
	}
	return out
}

func (a addedUp) shown() string {
	if a.format == "" {
		return plainNumber(math.Round(a.sum*1e6) / 1e6)
	}
	return cellResult{kind: 'n', num: a.sum, format: a.format}.says()
}

// sheetsOff says which of an Excel file's totals doesn't add up, and how to write it. "" when they do.
func sheetsOff(sheets []madeSheet) string {
	for _, sh := range sheets {
		o := totalOff(sh.rows)
		if o == nil {
			continue
		}
		in := ""
		if len(sheets) > 1 {
			in = " in " + sh.name
		}
		from, to := cellName(o.from+1, o.col), cellName(o.to+1, o.col)
		return fmt.Sprintf("the total%s says %s, and the numbers above it, %s to %s, add up to %s. Write that row as Total%s=SUM(%s:%s)", in, o.said, from, to, o.shown(), strings.Repeat(",", o.col), from, to)
	}
	return ""
}

// tablesOff says the same of the tables in Markdown.
func tablesOff(content string) string {
	if !strings.Contains(content, "|") || !hasTotalsRe.MatchString(content) {
		return ""
	}
	for _, b := range parseMarkdown(content) {
		if b.kind != mdTable {
			continue
		}
		rows := make([][]madeCell, len(b.rows))
		for r, row := range b.rows {
			for _, c := range row {
				rows[r] = append(rows[r], cellOf(plainRuns(c), false))
			}
		}
		if o := totalOff(rows); o != nil {
			return fmt.Sprintf("the total in its table says %s, and the numbers above it add up to %s", o.said, o.shown())
		}
	}
	return ""
}
