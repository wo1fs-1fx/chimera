package main

// Totals that don't add up (Dec 23 2026). Small models can't add: asked for a total under a budget, Qwen3 4B wrote
// one of its own, $365 for $355, and said it was done. So a table with one row called Total whose number isn't what
// the ones above it come to is said before the document is written (documentFrom). A model does as it's told, so
// nothing is said where the total may be right: in a table with a subtotal, a discount or an average, where the
// numbers give it in another way than by adding up all of them, or where a column beside them may have a part in it.

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

const totalWords = `(?:(?:grand|overall) )?(?:totals?|sum)(?: (?:cost|costs|price|amount|sales|hours|expenses|spent|due|to pay))?`

var (
	totalRe     = regexp.MustCompile(`(?i)^` + totalWords + ` ?[:=]?$`)
	totalInRe   = regexp.MustCompile(`(?i)^` + totalWords + ` ?[:=]? (\S.*)$`) // "Total: $365" in one cell
	hasTotalsRe = regexp.MustCompile(`(?i)\b(?:totals?|sum)\b`)
	plainSumRe  = regexp.MustCompile(`(?i)^\s*SUM\([^()]*\)\s*$`)

	// The name of a row over the total that says its number isn't added to the others, or not all of them are.
	notAddedRe = regexp.MustCompile(`(?i)\b(?:sub-?totals?|totals?|sum|discounts?|rebates?|less|minus|off|paid|deposits?|credits?|refund(?:s|ed)?|returned|coupons?|vouchers?|balance|` +
		`budget|limit|target|goal|remaining|left ?over|income|revenue|earnings|gross|net|profit|loss|average|mean|median|before|after|optional|incl|included|including|of which|thereof|rate|per|each)\b`)
	// A column's that says its numbers aren't added up,
	notSummedRe = regexp.MustCompile(`(?i)\b(?:rate|average|avg|mean|median|unique|distinct|cumulative|running|balance|unit|each|per|percent(?:age)?|shares?)\b|%`)
	// that they're how many there are of something, or that they number the rows,
	piecesRe = regexp.MustCompile(`(?i)\b(?:qty|quantity|pieces|pcs|units?|counts?|times|days?|hours?|hrs|nights?|weeks?|months?|people|persons|guests|rooms?)\b|^\W*x?\W*$`)
	rowNoRe  = regexp.MustCompile(`(?i)^\W*(?:no|nr|number|id|row|line|item|step)?\W*$`)
	// that they're each row's own total, or that they're rounded to thousands and more.
	amountRe = regexp.MustCompile(`(?i)\b(?:(?:sub-?)?totals?|amount|sum)\b`)
	thousRe  = regexp.MustCompile(`(?i)\b(?:thousands?|millions?|billions?|000s?)\b|\([^)\pL]*(?:k|m|mn|bn|b)\)`)
)

// addedUp is a stretch of a column's numbers, and what they come to.
type addedUp struct {
	col, from, to int       // its rows from 0
	nums          []float64 // the lowest first
	sum, near     float64   // near: by how much it may be off, the numbers being rounded
	format        string
	whole         bool // they're all whole ones
	gaps          bool // some rows between them have no number
	mixed         bool // they aren't all of one kind: 3 days, at $100
	under         bool // the row over them, the table's first, has one too, which may be a heading
	years         bool // that row is in it, and may be one of years: 2025, 2026
}

// offTotal is a total that isn't what the numbers above it add up to: how it's written, and those numbers.
type offTotal struct {
	addedUp
	said string
	row  []madeCell // the total's row with the sum in it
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
	return n, format, !strings.HasPrefix(format, "date") && !hoursLook(format)
}

// amountIn is a row's number in a column.
func amountIn(row []madeCell, c int) (n float64, format string, ok bool) {
	if c >= len(row) {
		return 0, "", false
	}
	return row[c].amount()
}

// totalOff finds the total of a table that doesn't add up, nil when there's none or it can't be known.
func totalOff(all [][]madeCell) *offTotal {
	rows := make([][]madeCell, len(all)) // their first hundred columns: each is gone through from the total up
	for i, r := range all {
		rows[i] = r[:min(len(r), 100)]
	}
	at, one, alone := -1, madeCell{}, false // its row, and its number when that's in the cell with its name
	for r, row := range rows {
		full, name := 0, "" // how many of its cells hold something, and the first words among them
		for c, x := range row {
			if x.kind != 0 {
				full++
			}
			if name == "" && x.kind == 't' && c < 4 {
				name = strings.TrimSpace(strings.Trim(x.text, "*_"))
			}
		}
		if r == 0 || name == "" {
			continue
		}
		if at < 0 && r > 2000 { // longer than what a model writes
			return nil
		}
		in := madeCell{}
		if m := totalInRe.FindStringSubmatch(name); m != nil && full == 1 {
			in = cellOf(m[1], false)
		}
		switch {
		case in.kind == 'n' || totalRe.MatchString(name):
			if at >= 0 {
				return nil
			}
			at, one, alone = r, in, in.kind == 'n'
		case at < 0 && notAddedRe.MatchString(name):
			return nil
		}
	}
	if at < 0 {
		return nil
	}
	if !alone {
		var first *offTotal
		put := slices.Clone(rows[at]) // with every sum that's wrong put right
		for c, x := range rows[at] {
			if _, _, ok := x.amount(); !ok || x.kind == 'f' && !plainSumRe.MatchString(x.text) {
				continue
			}
			if o := offBy(rows, at, c, x); o != nil {
				put[c].kind, put[c].text = 'f', o.formula()
				if first == nil {
					first = o
				}
			}
		}
		if first != nil {
			first.row = put
		}
		return first
	}
	// Its number stands with its name: it's of the one column of numbers there is, or of the one that looks like it.
	wide := 0
	for _, row := range rows[:at] {
		wide = max(wide, len(row))
	}
	var of, like []int
	for c := range wide {
		if ways := numbersOver(rows[:at], c); ways != nil {
			if of = append(of, c); kindOf(ways[0].format) == kindOf(one.format) {
				like = append(like, c)
			}
		}
	}
	if len(of) > 1 {
		of = like
	}
	if len(of) != 1 {
		return nil
	}
	o := offBy(rows, at, of[0], one)
	if o != nil {
		o.row = make([]madeCell, o.col+1)
		o.row[0] = madeCell{kind: 't', text: "Total"}
		o.row[o.col] = madeCell{kind: 'f', text: o.formula()}
	}
	return o
}

// offBy is what the numbers over a total (x, in row at) add up to when that isn't what it says. nil when it is, or may
// be.
func offBy(rows [][]madeCell, at, c int, x madeCell) *offTotal {
	above := rows[:at]
	v, format, _ := x.amount()
	if strings.HasSuffix(format, "%") { // a margin, a growth, or 100% of which only the biggest shares are there
		return nil
	}
	named := false // words with a number under the column's name, "about 50": what's to be added isn't known
	for _, row := range above {
		if c < len(row) && row[c].kind == 't' {
			if k := strings.IndexAny(row[c].text, "0123456789"); k == 0 || k > 0 && named {
				return nil
			}
			named = true
		}
	}
	var found addedUp
	best, next := math.Inf(1), math.Inf(1) // by how much the closest sum is off, and the next
	for _, a := range numbersOver(above, c) {
		if x.kind == 'n' { // it may be rounded itself
			a.near += halfPlace(format)
		}
		if a.years {
			if math.Abs(v-a.sum) <= a.near { // no headings after all
				return nil
			}
			continue
		}
		if a.whole && (v == 100 || thousRe.MatchString(nameOver(above, a.from, c))) { // shares, 33, 33 and 33; and millions
			a.near += 0.51 * float64(len(a.nums))
		}
		if a.mixed || a.mayBe(v, x.kind == 'n') || a.beside(above, rows[at], v) {
			return nil
		}
		for _, row := range rows[at+1:] { // a voucher or a tax under it
			if n, _, ok := amountIn(row, c); ok && math.Abs(math.Abs(v-a.sum)-math.Abs(n)) <= a.near {
				return nil
			}
		}
		if off := math.Abs(v - a.sum); off < best {
			found, best, next = a, off, best
		} else {
			next = min(next, off)
		}
	}
	if found.nums == nil || next < 6*best || found.under && !found.yearly(above) {
		return nil // nothing to add up, or it isn't sure which of them are meant
	}
	o := &offTotal{addedUp: found, said: x.text}
	if x.kind == 'f' {
		o.said = x.result.says()
	}
	return o
}

// mayBe says whether a total may come of some numbers, as their sum or in another way.
func (a addedUp) mayBe(v float64, typed bool) bool {
	is := func(n float64) bool { return math.Abs(v-n) <= a.near }
	times := 1.0
	for _, n := range a.nums {
		times *= n
	}
	switch k := len(a.nums); {
	case is(a.sum), is(times), v == float64(k): // 4 nights at $120; how many there are
		return true
	case !a.gaps && slices.Min(a.nums) <= v && v <= slices.Max(a.nums): // an average, the highest, or what's left
		return true
	case is(a.sum / 2), k <= 500 && (is(withoutParts(a.nums, 1)) || is(withoutParts(a.nums, -1))): // parts, and what they come to
		return true
	}
	money := kindOf(a.format) != ""
	for i, n := range a.nums {
		if is(a.sum-2*n) || is(2*n-a.sum) { // it's taken away, or the others are from it
			return true
		}
		// Or it isn't counted: guests, a budget over them, savings under them.
		if is(a.sum-n) && (i == len(a.nums)-1 || typed && (i == 0 || !money)) {
			return true
		}
		for _, m := range a.nums[:min(i, 60)] { // so many at so much, and the rest
			if is(a.sum - n - m + n*m) {
				return true
			}
		}
	}
	return false
}

// withoutParts adds up numbers of which some are what the next ones come to: the materials, then the wood and the
// nails. by: which way the next ones are.
func withoutParts(nums []float64, by int) (sum float64) {
	i, end := 0, len(nums)
	if by < 0 {
		i, end = len(nums)-1, -1
	}
	for ; i != end; i += by {
		sum += nums[i]
		parts := 0.0
		for k := i + by; k != end; k += by {
			if parts += nums[k]; k != i+by && math.Abs(parts-nums[i]) < 1e-6 {
				i = k
				break
			}
		}
	}
	return sum
}

// beside says whether what stands beside the numbers may have a part in the total: they may be the price of so many,
// or the total be of several columns.
func (a addedUp) beside(above [][]madeCell, total []madeCell, v float64) bool {
	name := nameOver(above, a.from, a.col)
	if notSummedRe.MatchString(name) {
		return true
	}
	var rows [][]madeCell // those with a number in it
	wide := 0
	for _, row := range above[a.from : a.to+1] {
		if _, _, ok := amountIn(row, a.col); ok {
			rows, wide = append(rows, row), max(wide, min(len(row), 12))
		}
	}
	at := func(row []madeCell, c int) float64 { // 1 where there's no number
		if n, _, ok := amountIn(row, c); ok {
			return n
		}
		return 1
	}
	part, all := false, a.sum
	var others []int // the other columns with numbers
	for d := range wide {
		n, counts, sum, times := 0, true, 0.0, 0.0
		for i, row := range rows {
			x := at(row, d)
			times += x * at(row, a.col)
			if _, _, ok := amountIn(row, d); ok {
				n, sum, counts = n+1, sum+x, counts && x == float64(i+1)
			}
		}
		head := nameOver(above, a.from, d)
		if d == a.col || n == 0 || d == 0 && counts && rowNoRe.MatchString(head) { // or the rows' own numbers, 1, 2, 3
			continue
		}
		if math.Abs(v-times) <= a.near+0.0051*float64(n) {
			return true
		}
		others, all = append(others, d), all+sum
		part = part || !a.yearly(above) && piecesRe.MatchString(head) || d >= len(total) || total[d].kind == 0
	}
	if math.Abs(v-all) <= a.near {
		return true
	}
	if !part || amountRe.MatchString(name) {
		return false
	}
	for i, d := range others { // each is its row's own total when it's what two others come to
		for _, e := range others[:i] {
			if !slices.ContainsFunc(rows, func(row []madeCell) bool { return math.Abs(at(row, a.col)-at(row, d)*at(row, e)) > 0.0051 }) {
				return false
			}
		}
	}
	return true
}

// yearly says whether the row over the numbers surely holds headings: several years.
func (a addedUp) yearly(above [][]madeCell) bool {
	if !a.under {
		return false
	}
	_, years := headings(above[a.from-1])
	return years > 1
}

// nameOver is what a column is called, over a row.
func nameOver(rows [][]madeCell, r, c int) string {
	for r--; r >= 0; r-- {
		if c < len(rows[r]) && rows[r][c].kind == 't' {
			return rows[r][c].text
		}
	}
	return ""
}

// headings says whether a row's numbers may be headings, being plain and whole, and how many years they are, when
// that's what all of them are.
func headings(row []madeCell) (may bool, years int) {
	other := false
	for c := range row {
		n, f, ok := amountIn(row, c)
		if !ok {
			continue
		}
		if f != "" || n != math.Trunc(n) {
			return false, 0
		}
		years, other = years+1, other || n < 1900 || n > 2100
	}
	if other {
		return true, 0
	}
	return years > 0, years
}

// halfPlace is by how much a number may be off for having been rounded to what it shows.
func halfPlace(format string) float64 { return 0.51 * math.Pow10(-lookOf(format).places) }

// kindOf is what a number is of by its look: money of a kind, a percentage, or nothing ("").
func kindOf(format string) string {
	l := lookOf(format)
	return strings.Trim(l.before+l.after, `" `)
}

// numbersOver are the ways the numbers over a total can be added up, two of them at least: up to the first gap over
// it, up to the next, and all of them; and without the table's first row when it may hold headings.
func numbersOver(above [][]madeCell, c int) (out []addedUp) {
	first := slices.IndexFunc(above, func(row []madeCell) bool { // the first row with a number in it
		return slices.ContainsFunc(row, func(x madeCell) bool { _, _, ok := x.amount(); return ok })
	})
	a := addedUp{col: c, whole: true}
	keep := func(under bool) {
		if k := len(out); len(a.nums) > 1 && (k == 0 || len(out[k-1].nums) < len(a.nums)) {
			out = append(out, a)
			out[k].under = under
		}
	}
	for r := len(above) - 1; r >= 0; r-- {
		n, f, ok := amountIn(above[r], c)
		if !ok {
			keep(false)
			a.gaps = a.gaps || a.nums != nil
			continue
		}
		if r == first && nameOver(above, r, c) == "" {
			if may, years := headings(above[r]); may {
				keep(true)
				a.years = years > 0
			}
		}
		if a.nums == nil {
			a.to, a.format, a.near = r, f, 1e-6
		}
		a.mixed = a.mixed || kindOf(f) != kindOf(a.format) || strings.HasSuffix(f, "%")
		a.from, a.nums, a.sum, a.format = r, append(a.nums, n), a.sum+n, sumLook(f, a.format)
		a.whole = a.whole && n == math.Trunc(n)
		if a.near += 1e-9 * math.Abs(n); above[r][c].kind == 'f' {
			a.near += 0.005
		} else if lookOf(f).places > 0 {
			a.near += halfPlace(f)
		}
	}
	keep(false)
	if len(out) > 8 { // the nearest, and all
		out = append(out[:7], out[len(out)-1])
	}
	return out
}

// formula adds them up in a sheet.
func (a addedUp) formula() string {
	return fmt.Sprintf("SUM(%s:%s)", cellName(a.from+1, a.col), cellName(a.to+1, a.col))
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
		how := "Write that row as " + rowAs(o.row, sh.mark)
		if sh.mark == 0 || len(o.row) > 40 {
			how = "Put =" + o.formula() + " there"
		}
		return fmt.Sprintf("the total%s says %s, and the numbers above it, %s to %s, add up to %s. %s", in, o.said, cellName(o.from+1, o.col), cellName(o.to+1, o.col), o.shown(), how)
	}
	return ""
}

// rowAs is a sheet's row the way its file was written: CSV, or a table in Markdown (|).
func rowAs(row []madeCell, mark byte) string {
	cells := make([]string, len(row))
	for i, x := range row {
		t := x.text
		if x.kind == 'f' {
			t = "=" + t
		}
		if x.bold {
			t = "**" + t + "**"
		}
		if mark == '|' {
			t = strings.ReplaceAll(t, "|", `\|`)
		} else if strings.ContainsAny(t, string(mark)+"\"\n") {
			t = `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
		}
		cells[i] = t
	}
	if mark == '|' {
		return "| " + strings.Join(cells, " | ") + " |"
	}
	return strings.TrimRight(strings.Join(cells, string(mark)), string(mark))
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
