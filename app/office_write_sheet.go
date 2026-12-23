package main

// An Excel file from CSV, or from tables in Markdown, a sheet for each. A number is a number and a date a date, as
// they'd be typed: "1,250.50", "$90", "12%", "2026-12-22"; a part number like 00123 stays as it's written. A cell
// that starts with = is a formula, and its result is worked out here too (office_formula.go), so a preview shows it
// and the model hears what its sums come to.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	sheetsMax    = 100
	sheetTextMax = 32_767 // letters in a cell, Excel's own limit
	sheetWideMax = 60     // a column's width in letters: longer words wrap
)

// madeSheet is one sheet to make: its name and what's in its cells, as written.
type madeSheet struct {
	name string
	rows [][]madeCell
	head bool // its first row names the columns
	mark byte // what parted its cells: a CSV's comma, | in Markdown, 0 in JSON

	joined []string // each row's first number that joinThousands put together: "$1,200.00 in row 2"
}

// madeCell is a cell: what's written, and what it is.
type madeCell struct {
	text   string
	num    float64
	format string
	kind   byte // 't' words, 'n' a number, 'b' true or false, 'f' a formula, 0 empty
	bold   bool
	*madeFormula
}

// madeFormula is what workOut finds out about a formula: apart, since a sheet may have millions of cells that are none.
type madeFormula struct {
	file   string     // as the file has it
	result cellResult // and what it comes to
}

var (
	sheetHeadRe  = regexp.MustCompile(`^#{1,6}\s+(.+?)\s*#*$`)
	sheetReadRe  = regexp.MustCompile(`^--- sheet \d+ of \d+: (.*?)(?: \(hidden\))?(?:, (?:[\d,]+ rows?(?:, columns A to [A-Z]+)?|empty))? ---$`)
	sheetNamedRe = regexp.MustCompile(`(?i)^\[?sheet(?: \d+)?:\s*(.+?)\]?$`)
	sheetNoteRe  = regexp.MustCompile(`^\[(?:rows? \d+.*(?:is|are) empty|\d+ formulas?:.*)\]$`)
	numberRe     = regexp.MustCompile(`^([-+−]?)\s*([$€£¥₹]?)\s*([-+−]?)(\d{1,3}(?:,\d{3})+|\d+)?(\.\d+)?([eE][-+]?\d{1,3})?\s*(%|[€£¥₹]|kr|zł)?$`)
	commaNumRe   = regexp.MustCompile(`^([-+−]?\s*[$€£¥₹]?)\s*(\d{1,3}(?:\.\d{3})+|\d+),(\d+)\s*([€%]|kr|zł)?$`)
	pointedRe    = regexp.MustCompile(`^[-+−]?\s*[$€£¥₹]?\s*[1-9]\d{0,2}(?:\.\d{3})+\s*(?:€|kr|zł)?$`)
	manyDotsRe   = regexp.MustCompile(`^[-+−]?\s*[$€£¥₹]?\s*[1-9]\d{0,2}(?:\.\d{3}){2,}\s*(?:€|kr|zł)?$`)
	isoDateRe    = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})(?:[T ](\d{1,2}):(\d{2})(?::(\d{2})(?:\.\d+)?)?Z?)?$`)
	slashDateRe  = regexp.MustCompile(`^(\d{1,2})([/.])(\d{1,2})[/.](\d{4})$`)
	clockRe      = regexp.MustCompile(`^(\d{1,4}):(\d{2})(?::(\d{2}))?\s*([AaPp][Mm])?$`)
)

// cellOf reads what's written in a cell. semis: the file parts its columns with semicolons, so 3,50 is a number.
func cellOf(s string, semis bool) madeCell {
	s = strings.TrimSpace(docWord(s))
	c := madeCell{text: s}
	if s == "" {
		return c
	}
	if len(s) > 4 && strings.HasPrefix(s, "**") && strings.HasSuffix(s, "**") && !strings.Contains(s[2:len(s)-2], "**") {
		c = cellOf(s[2:len(s)-2], semis)
		c.bold = true
		return c
	}
	c.kind = 't'
	switch {
	case s[0] == '\'' && len(s) > 1: // written as words on purpose
		c.text = s[1:]
		return c
	case s[0] == '=' && len(s) > 1 && looksFormula(s[1:]):
		c.kind, c.text = 'f', strings.TrimSpace(s[1:])
		return c
	case s == "TRUE" || s == "FALSE":
		c.kind = 'b'
		return c
	case len(s) > 40:
		return c
	}
	if semis {
		if m := commaNumRe.FindStringSubmatch(s); m != nil {
			s = m[1] + strings.ReplaceAll(m[2], ".", "") + "." + m[3] + m[4]
		}
	}
	if m := numberRe.FindStringSubmatch(s); m != nil && (m[4] != "" || m[5] != "") {
		whole := strings.ReplaceAll(m[4], ",", "")
		digits := strings.TrimLeft(whole+strings.TrimPrefix(m[5], "."), "0")
		if len(whole) > 1 && whole[0] == '0' || len(digits) > 15 || m[1] != "" && m[3] != "" || m[1] == "+" && m[2] == "" && len(whole) > 6 || m[6] != "" && m[5] == "" && !strings.ContainsAny(m[6], "+-") {
			return c // a part number, a card's, a phone's, a code like 12E5
		}
		n, err := strconv.ParseFloat(firstNonEmpty(whole, "0")+m[5]+m[6], 64)
		if err != nil || math.IsInf(n, 0) {
			return c
		}
		if strings.ContainsAny(m[1]+m[3], "-−") {
			n = -n
		}
		places := max(len(m[5])-1, 0)
		grouped := strings.Contains(m[4], ",")
		point := ""
		if places > 0 {
			point = "." + strings.Repeat("0", min(places, 8))
		}
		c.kind, c.num = 'n', n
		switch sign := m[2] + m[7]; {
		case sign == "%":
			c.num, c.format = n/100, "0"+point+"%"
		case m[2] != "":
			c.format = `"` + m[2] + `"#,##0` + point
		case sign != "":
			c.format = `#,##0` + point + `" ` + m[7] + `"`
		case grouped:
			c.format = "#,##0" + point
		case places > 0 && m[6] == "":
			c.format = "0" + point
		}
		return c
	}
	if days, format, ok := dateOf(s); ok {
		c.kind, c.num, c.format = 'n', days, format
	}
	return c
}

// looksFormula says whether what follows a cell's = is a formula, not a line of them or a word.
func looksFormula(f string) bool {
	f = strings.TrimSpace(f)
	if f == "" {
		return false
	}
	c := f[0]
	return c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z' || strings.IndexByte("(+-\"'$_{", c) >= 0
}

// dateOf reads a date or a time as a sheet counts them: days since the end of 1899.
func dateOf(s string) (days float64, format string, ok bool) {
	day := func(y, m, d int) (float64, bool) {
		t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		if y < 1901 || y > 9999 || int(t.Month()) != m || t.Day() != d {
			return 0, false
		}
		return float64(t.Unix()-time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).Unix()) / 86400, true
	}
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	if m := isoDateRe.FindStringSubmatch(s); m != nil {
		n, good := day(num(m[1]), num(m[2]), num(m[3]))
		if !good || num(m[4]) > 23 || num(m[5]) > 59 || num(m[6]) > 59 {
			return 0, "", false
		}
		if m[4] == "" {
			return n, "date", true
		}
		return n + float64(num(m[4])*3600+num(m[5])*60+num(m[6]))/86400, "date and time", true
	}
	if m := slashDateRe.FindStringSubmatch(s); m != nil { // 12/22/2026 or 22.12.2026
		a, b := num(m[1]), num(m[3])
		if m[2] == "/" && (monthFirst() || b > 12) && a <= 12 {
			a, b = b, a
		}
		n, good := day(num(m[4]), b, a)
		return n, "date", good
	}
	if m := clockRe.FindStringSubmatch(s); m != nil {
		h := num(m[1])
		if m[4] != "" {
			if h < 1 || h > 12 {
				return 0, "", false
			}
			h = h%12 + map[bool]int{true: 12}[strings.EqualFold(m[4], "pm")]
		}
		if num(m[2]) > 59 || num(m[3]) > 59 {
			return 0, "", false
		}
		format = "time"
		if h > 23 { // the hours of a week, not a time of the day
			format = "[h]:mm"
		}
		return float64(h*3600+num(m[2])*60+num(m[3])) / 86400, format, true
	}
	for _, f := range []string{"Jan 2, 2006", "January 2, 2006", "2 Jan 2006", "2 January 2006", "2-Jan-2006"} {
		if t, err := time.Parse(f, s); err == nil {
			n, good := day(t.Year(), int(t.Month()), t.Day())
			return n, "date", good
		}
	}
	return 0, "", false
}

// oneDateOrder reads dates like 03/04/2026 the way the others of their column are written: one with a 13 in front says
// they begin with the day, one with it in the middle that they begin with the month. A column that has neither goes by
// the file's others, and else by what's usual where this computer is (dateOf).
func (m *docMaker) oneDateOrder(sheets []madeSheet) {
	const day, month = 1, 2
	read := func(x *madeCell) (a, b, y int) {
		if len(x.text) < 8 || len(x.text) > 10 || strings.Count(x.text, "/") != 2 {
			return 0, 0, 0
		}
		if f := slashDateRe.FindStringSubmatch(x.text); f != nil {
			a, _ = strconv.Atoi(f[1])
			b, _ = strconv.Atoi(f[3])
			y, _ = strconv.Atoi(f[4])
		}
		return a, b, y
	}
	file, columns := 0, make([]map[int]int, len(sheets)) // what each says, day, month or both
	for i, s := range sheets {
		columns[i] = map[int]int{}
		for _, r := range s.rows {
			for c := range r {
				if a, b, _ := read(&r[c]); a > 12 && b <= 12 {
					columns[i][c] |= day
				} else if b > 12 && a <= 12 {
					columns[i][c] |= month
				}
			}
		}
		for _, says := range columns[i] {
			file |= says
		}
	}
	if file == 0 {
		return
	}
	told := map[[2]int]bool{}
	for i, s := range sheets {
		for n, r := range s.rows {
			for c := range r {
				x := &r[c]
				a, b, y := read(x)
				if a == 0 || a > 12 || b == 0 || b > 12 || a == b {
					continue
				}
				switch cmp.Or(columns[i][c], file) {
				case month:
					a, b = b, a
				case day | month:
					if at := [2]int{i, c}; !told[at] {
						told[at] = true
						where, one := "column "+colName(c), "one"
						if columns[i][c] != day|month {
							where, one = "the file", "one of column "+colName(c)
						}
						m.note(fmt.Sprintf("Some dates of %s begin with the day and some with the month, so %s that could be either may be the wrong way round: %s in %s was taken for %s", where, one, x.text, cellName(n+1, c), cellResult{kind: 'n', num: x.num, format: "date"}.says()))
					}
					continue
				}
				if v, format, ok := dateOf(fmt.Sprintf("%04d-%02d-%02d", y, b, a)); ok {
					x.kind, x.num, x.format = 'n', v, format
				}
			}
		}
	}
}

// ---------- the sheets in what was written ----------

// sheetsIn reads the sheets a model wrote. left: words beside the tables, which no sheet has.
func sheetsIn(content string) (sheets []madeSheet, left bool) {
	content = strings.ReplaceAll(strings.TrimPrefix(content, "\ufeff"), "\r\n", "\n")
	if t := strings.TrimSpace(content); strings.HasPrefix(t, "[") || strings.HasPrefix(t, "{") {
		if s := sheetsFromJSON(t); s != nil {
			return s, false
		}
	}
	type part struct {
		name  string
		lines []string
	}
	parts := []part{{}}
	lines := strings.Split(content, "\n")
	open := false // in a cell that goes on over a line's end
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if !open {
			if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
				continue
			}
			if sheetNoteRe.MatchString(t) { // read_file's words for empty rows, which stay, and for formulas
				var a, b int
				if n, _ := fmt.Sscanf(t, "[rows %d to %d are empty]", &a, &b); n < 2 {
					a, b = 1, 1
				}
				if strings.HasPrefix(t, "[row") {
					k := len(parts) - 1
					parts[k].lines = append(parts[k].lines, make([]string, min(max(b-a+1, 1), 20_000))...)
				}
				continue
			}
			name := ""
			if m := sheetReadRe.FindStringSubmatch(t); m != nil {
				name = m[1]
			} else if m := sheetNamedRe.FindStringSubmatch(t); m != nil && !strings.ContainsAny(m[1], ",;\t|") {
				name = m[1]
			} else if m := sheetHeadRe.FindStringSubmatch(t); m != nil && (!strings.ContainsAny(m[1], ",;\t|") || nameWithComma(m[1], lines[i+1:])) && !oneColumn(lines, i) {
				name = plainRuns((&mdParser{}).inline(m[1]))
			}
			if name != "" {
				parts = append(parts, part{name: name})
				continue
			}
		}
		if strings.Count(l, `"`)%2 == 1 && !strings.Contains(l, "|") {
			open = !open
		}
		k := len(parts) - 1
		parts[k].lines = append(parts[k].lines, l)
	}
	for _, p := range parts {
		text := strings.Trim(strings.Join(p.lines, "\n"), "\n ")
		if text == "" {
			if p.name != "" && len(parts) > 2 { // an empty sheet, or a heading over other headings
				continue
			}
			continue
		}
		tables, words := tablesIn(p.lines)
		if tables == nil {
			s := madeSheet{name: p.name, rows: csvRows(text), mark: csvComma(text)}
			if s.mark == ',' {
				s.joined = joinThousands(s.rows)
			}
			if p.name == "" && len(parts) > 1 && !wide(s.rows) { // words over the sheets
				left = true
				continue
			}
			s.head = headed(s.rows)
			sheets = append(sheets, s)
			continue
		}
		left = left || words
		for n, rows := range tables {
			s := madeSheet{name: p.name, rows: rows, head: true, mark: '|'}
			if n > 0 && p.name != "" {
				s.name = fmt.Sprintf("%s %d", p.name, n+1)
			}
			sheets = append(sheets, s)
		}
	}
	return sheets, left
}

// tablesIn finds the Markdown tables among some lines. words: there's more than tables.
func tablesIn(lines []string) (tables [][][]madeCell, words bool) {
	md := &mdParser{}
	row := func(l string) (out []madeCell) {
		for _, raw := range tableCells(l) {
			f := strings.Trim(raw, "`*")
			if strings.HasPrefix(f, "=") { // a formula's * isn't Markdown's
				c := cellOf(f, false)
				c.bold = strings.HasPrefix(raw, "**")
				out = append(out, c)
				continue
			}
			runs := md.inline(raw)
			c := cellOf(plainRuns(runs), false)
			c.bold = c.kind != 0 && !slices.ContainsFunc(runs, func(r mdRun) bool { return !r.bold && strings.TrimSpace(r.text) != "" })
			out = append(out, c)
		}
		return out
	}
	for i := 0; i < len(lines); i++ {
		if !isTable(lines, i) {
			words = words || strings.TrimSpace(lines[i]) != ""
			continue
		}
		rows := [][]madeCell{row(lines[i])}
		for i += 2; i < len(lines) && strings.Contains(lines[i], "|"); i++ {
			rows = append(rows, row(lines[i]))
		}
		i--
		tables = append(tables, rows)
	}
	return tables, words
}

// wide says whether rows are of several columns, as a sheet's are and a sentence's aren't.
func wide(rows [][]madeCell) bool {
	n := 0
	for _, r := range rows {
		if len(r) == 0 {
			continue
		}
		if len(r) < 2 {
			return false
		}
		n++
	}
	return n > 1
}

// nameWithComma says whether "# Food, drinks" is a sheet's name and not a row, as "# of boxes,Cost" is: there's a space
// after its commas, and the row under it is written another way and begins with words.
func nameWithComma(name string, under []string) bool {
	if strings.ContainsAny(name, ";\t|") || strings.Count(name, ",") != strings.Count(name, ", ") {
		return false
	}
	for _, l := range under {
		if l = strings.TrimSpace(l); l != "" {
			first, _, more := strings.Cut(l, ",")
			return strings.ContainsAny(l, ";\t|") || more && !strings.Contains(l, ", ") && cellOf(first, false).kind == 't' && !strings.HasPrefix(l, "#")
		}
	}
	return false
}

// oneColumn says whether a line that starts with "# " is the heading of a file with one column, "# of machines":
// the first line, with nothing but single cells below.
func oneColumn(lines []string, at int) bool {
	for _, l := range lines[:at] {
		if strings.TrimSpace(l) != "" {
			return false
		}
	}
	n := 0
	for _, l := range strings.Split(strings.TrimSpace(strings.Join(lines[at+1:], "\n")), "\n") {
		if t := strings.TrimSpace(l); t == "" || strings.ContainsAny(t, ",;\t|") || strings.HasPrefix(t, "#") {
			return false
		}
		n++
	}
	return n > 0
}

// fileCell reads a cell of somebody's own file: '90s and **x** are what it says there, not marks as a model writes them.
func fileCell(s string, semis bool) madeCell {
	if t := strings.TrimSpace(docWord(s)); strings.HasPrefix(t, "'") || strings.HasPrefix(t, "**") {
		return madeCell{text: t, kind: 't'}
	}
	return cellOf(s, semis)
}

// filledCell is a number of somebody's own sheet that's shown filled up with zeros: 05 is 5 in the format 00, and
// 078-05-1120 is 78051120 in 000-00-0000.
func filledCell(shown string) madeCell {
	var digits, format strings.Builder
	for _, r := range shown {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
			format.WriteByte('0')
		} else {
			format.WriteString(`\` + string(r))
		}
	}
	n, err := strconv.ParseFloat(digits.String(), 64)
	if err != nil || digits.Len() > 15 { // more than a sheet's number holds
		return madeCell{text: shown, kind: 't'}
	}
	return madeCell{text: shown, kind: 'n', num: n, format: format.String()}
}

// csvRows reads CSV, with commas, tabs or semicolons, and forgives what a model leaves out: the quotes around a
// formula with commas in it, or those inside one.
func csvRows(text string) [][]madeCell { return csvCells(text, cellOf) }

var (
	thousandsRe = regexp.MustCompile(`^[-+−]?\s*[$€£¥₹]?\s*[-+−]?[1-9]\d{0,2}$`)
	threeRe     = regexp.MustCompile(`^\d{3}(\.\d+)?$`)
	cellNameRe  = regexp.MustCompile(`\$?\b([A-Z]{1,3})\$?(\d{1,7})\b`)
)

// joinThousands puts a number together again that its own commas parted: $1,200.00 without quotes around it is two
// cells, and its row has one more than there are headings. Only where it can be meant in one way; the model is told,
// since it may have left out a heading and not the quotes.
func joinThousands(rows [][]madeCell) (joined []string) {
	at := slices.IndexFunc(rows, func(r []madeCell) bool { return len(r) > 0 })
	if at < 0 || len(rows[at]) < 2 {
		return nil
	}
	for n := at + 1; n < len(rows); n++ {
		r := rows[n]
		over := len(r) - len(rows[at])
		if over <= 0 {
			continue
		}
		var all, money []int // the cells the next one may go on from
		goes, signed := false, false
		for i := 0; i+1 < len(r); i++ {
			if starts := thousandsRe.MatchString(r[i].text); starts {
				goes, signed = true, strings.ContainsAny(r[i].text, "$€£¥₹")
			} else if m := threeRe.FindStringSubmatch(r[i].text); m == nil || m[1] != "" {
				goes = false
			}
			if goes = goes && threeRe.MatchString(r[i+1].text); goes {
				if all = append(all, i); signed {
					money = append(money, i)
				}
			}
		}
		if len(all) != over {
			if all = money; len(all) != over {
				continue
			}
		}
		r = slices.Clone(r)
		for _, i := range slices.Backward(all) {
			bold := r[i].bold
			r[i] = cellOf(r[i].text+","+r[i+1].text, false)
			r[i].bold = bold
			r = slices.Delete(r, i+1, i+2)
		}
		if !countsOnItself(r, n) {
			rows[n] = r
			joined = append(joined, fmt.Sprintf("%s in row %d", r[all[0]].text, n+1))
		}
	}
	return joined
}

// countsOnItself says whether a formula of the row goes over its own cell or one to the right: its cells moved, so
// they were $25 and 200 pieces, and not $25,200.
func countsOnItself(r []madeCell, n int) bool {
	for c, x := range r {
		if x.kind != 'f' {
			continue
		}
		for _, m := range cellNameRe.FindAllStringSubmatch(x.text, 50) {
			if m[2] == strconv.Itoa(n+1) && columnOf(m[1]) >= c {
				return true
			}
		}
	}
	return false
}

// tooManyCells is what a model hears of a row with more cells than the headings, which a comma without quotes makes.
func tooManyCells(sheets []madeSheet) string {
	for _, s := range sheets {
		switch n := len(s.joined); {
		case n == 1:
			return "A row had more cells than there are headings, so " + s.joined[0] + " is one number: put quotes around a number with a comma in it"
		case n > 1:
			return fmt.Sprintf("%d rows had more cells than there are headings, so what's like %s is one number: put quotes around a number with a comma in it", n, s.joined[0])
		}
		if s.mark != ',' || !s.head {
			continue
		}
		for n, r := range s.rows {
			if head := len(s.rows[0]); head > 1 && len(r) > head {
				return fmt.Sprintf("Row %d has %d cells and there are %d headings: a cell with a comma in it needs quotes around it, as \"Omaha, NE\" has", n+1, len(r), head)
			}
		}
	}
	return ""
}

func csvCells(text string, cell func(string, bool) madeCell) [][]madeCell {
	comma := csvComma(text)
	var out [][]madeCell
	var row []madeCell // the one on the way: each is kept at its own size
	i := 0
	for {
		f, end := fieldAt(text[i:], comma)
		row = append(row, cell(f, comma == ';'))
		i += end
		if i < len(text) && text[i] == comma {
			i++
			continue
		}
		if len(row) == 1 && row[0].kind == 0 {
			out = append(out, nil) // a blank line is an empty row
		} else {
			out = append(out, slices.Clone(row))
		}
		if i >= len(text) {
			if comma == ';' {
				numbersAlike(out)
			}
			return out
		}
		row = row[:0]
		i++ // past the line's end
	}
}

// numbersAlike reads the numbers of a file with semicolons all one way. As a rule they have decimal commas (cellOf).
// Then 1.200 is twelve hundred where money is meant, or in a column that has such commas. But when none has one and some
// can only be meant the English way, as $2,450 is, 2,450 is two thousand and not 2.45.
func numbersAlike(rows [][]madeCell) {
	var either []*madeCell // those that could be both
	commas, english := map[int]bool{}, false
	for _, r := range rows {
		for c := range r {
			x := &r[c]
			if x.kind != 'n' || !strings.Contains(x.text, ",") {
				continue
			}
			switch m := commaNumRe.FindStringSubmatch(x.text); {
			case m != nil && (len(m[3]) != 3 || strings.Contains(m[2], ".")):
				commas[c] = true
			case m != nil:
				either, english = append(either, x), english || strings.ContainsAny(m[1], "$£¥₹")
			case numberRe.MatchString(x.text): // 1,234,567 or 2,450.00
				english = true
			}
		}
	}
	again := func(x *madeCell, s string) {
		if n := cellOf(s, false); n.kind == 'n' {
			n.bold, n.text = x.bold, x.text
			*x = n
		}
	}
	if len(commas) == 0 {
		for _, x := range either {
			if english {
				again(x, x.text)
			}
		}
		return
	}
	for _, r := range rows {
		for c := range r {
			if t := r[c].text; strings.Contains(t, ".") && (commas[c] || strings.ContainsAny(t, "$€£¥₹kz")) && pointedRe.MatchString(t) {
				again(&r[c], strings.ReplaceAll(t, ".", ""))
			}
		}
	}
}

// saysPoints says whether a cell can only be a whole number with points between its thousands: 1.084.831, or 1.200 €.
func saysPoints(x *madeCell) bool {
	return manyDotsRe.MatchString(x.text) || strings.ContainsAny(x.text, "€kz") && pointedRe.MatchString(x.text)
}

// fieldAt reads one field, and says where it ends: at a comma, a line's end or the end.
func fieldAt(s string, comma byte) (field string, end int) {
	start := 0
	for start < len(s) && s[start] == ' ' {
		start++
	}
	ends := func(i int) (int, bool) { // whether a field can end here, spaces aside
		for i < len(s) && s[i] == ' ' {
			i++
		}
		return i, i >= len(s) || s[i] == comma || s[i] == '\n'
	}
	rest := s[start:]
	formula := func(from int) (string, int, bool) { // to where its brackets are closed and its words ended
		depth, quoted := 0, false
		for i := from; i <= len(s); i++ {
			if i == len(s) || s[i] == '\n' {
				return s[from:i], i, depth == 0 && !quoted
			}
			switch c := s[i]; {
			case c == '"' && from > start && depth == 0 && !quoted: // the quote that ends it
				if e, ok := ends(i + 1); ok {
					return s[from:i], e, true
				}
				quoted = true
			case c == '"':
				quoted = !quoted
			case quoted:
			case c == '(':
				depth++
			case c == ')':
				depth--
			case c == comma && depth <= 0 && from == start:
				return s[from:i], i, depth == 0
			}
		}
		return "", 0, false
	}
	if strings.HasPrefix(rest, `"`) {
		var b strings.Builder
		odd, closed, at := false, "", 0
		for i := start + 1; i < len(s) && !(odd && s[i] == '\n'); i++ {
			if s[i] != '"' {
				b.WriteByte(s[i])
				continue
			}
			if i+1 < len(s) && s[i+1] == '"' {
				b.WriteByte('"')
				i++
				continue
			}
			if e, ok := ends(i + 1); ok {
				if strings.HasPrefix(b.String(), "=") && openParens(b.String()) != 0 {
					closed, at = b.String(), e
					break // quotes inside a formula, written once instead of twice
				}
				return b.String(), e
			}
			b.WriteByte('"')
			odd = true // "Big" lift: then it ends on this line, or was never in quotes
		}
		if strings.HasPrefix(b.String(), "=") {
			if f, e, ok := formula(start + 1); ok {
				return f, e
			}
			if closed != "" { // one with a bracket missing: what's wrong with it is said (checkFormula)
				return closed, at
			}
		}
		// Quotes that are never closed: the line as it is.
	} else if strings.HasPrefix(rest, "=") {
		if f, e, ok := formula(start); ok {
			return strings.TrimSpace(f), e
		}
	}
	for i := start; i < len(s); i++ {
		if s[i] == comma || s[i] == '\n' {
			return strings.TrimSpace(s[start:i]), i
		}
	}
	return strings.TrimSpace(s[start:]), len(s)
}

// csvComma is what parts the columns: the mark most lines have. Where as many have commas as semicolons, it's the one
// that stands as often in each of them; and commas that are all in numbers or before a space, "Meyer, Anna;12,50", part
// nothing.
func csvComma(text string) byte {
	marks := []byte(",\t;")
	var lines, often [3]int // how many lines have each, and how often each of those
	alike := [3]bool{true, true, true}
	parts := [2]bool{} // whether a comma of the first line, or of a later one, can only part columns
	seen := 0
	first := strings.SplitN(text, "\n", 30)
	for _, l := range first[:min(len(first), 29)] { // past those is the rest, in one
		if strings.TrimSpace(l) == "" {
			continue
		}
		if seen++; seen > 25 {
			break
		}
		var n [3]int
		quoted := false
		for i := range len(l) {
			if l[i] == '"' {
				quoted = !quoted
			}
			k := bytes.IndexByte(marks, l[i])
			if k < 0 || quoted {
				continue
			}
			n[k]++
			if k == 0 && i+1 < len(l) && l[i+1] != ' ' && !(i > 0 && isDigit(l[i-1]) && isDigit(l[i+1])) {
				parts[min(seen-1, 1)] = true
			}
		}
		for k := range n {
			if n[k] > 0 {
				alike[k] = alike[k] && (lines[k] == 0 || n[k] == often[k])
				lines[k], often[k] = lines[k]+1, n[k]
			}
		}
	}
	best := 0
	switch {
	case lines[1] > 0 && lines[1] >= max(lines[0], lines[2]):
		best = 1
	case lines[2] > lines[0]:
		best = 2
	case lines[2] == lines[0] && lines[2] > 0: // a heading may have any commas
		if alike[2] && (!alike[0] || !parts[min(seen-1, 1)]) {
			best = 2
		}
	}
	return marks[best]
}

// openParens is how many brackets are left open.
func openParens(s string) int {
	n, quoted := 0, false
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case quoted:
		case r == '(':
			n++
		case r == ')':
			n--
		}
	}
	return n
}

// headed says whether a file's first row names its columns: all words, with something under it.
func headed(rows [][]madeCell) bool {
	if len(rows) < 2 {
		return false
	}
	n := 0
	for _, c := range rows[0] {
		if c.kind != 't' && c.kind != 0 {
			return false
		}
		if c.kind == 't' {
			n++
		}
	}
	return n > 0
}

// sheetsFromJSON reads a list of rows, or of things with the same names, as a sheet; and names with such lists, as
// one each.
func sheetsFromJSON(text string) []madeSheet {
	asRows := func(raw json.RawMessage) [][]madeCell {
		cell := func(v json.RawMessage) madeCell {
			var s string
			if json.Unmarshal(v, &s) == nil {
				return cellOf(s, false)
			}
			if t := strings.TrimSpace(string(v)); t != "null" {
				return cellOf(map[string]string{"true": "TRUE", "false": "FALSE"}[t]+map[bool]string{false: t}[t == "true" || t == "false"], false)
			}
			return madeCell{}
		}
		var lists [][]json.RawMessage
		if json.Unmarshal(raw, &lists) == nil && len(lists) > 0 {
			out := make([][]madeCell, len(lists))
			for i, l := range lists {
				for _, v := range l {
					out[i] = append(out[i], cell(v))
				}
			}
			return out
		}
		var things []json.RawMessage
		if json.Unmarshal(raw, &things) != nil || len(things) == 0 {
			return nil
		}
		var names []string
		at := map[string]int{}
		var out [][]madeCell
		for _, t := range things {
			keys, vals := orderedObject(t)
			if keys == nil {
				return nil
			}
			row := make([]madeCell, len(names))
			for i, k := range keys {
				j, ok := at[k]
				if !ok {
					j = len(names)
					at[k], names = j, append(names, k)
				}
				for len(row) <= j {
					row = append(row, madeCell{})
				}
				row[j] = cell(vals[i])
			}
			out = append(out, row)
		}
		head := make([]madeCell, len(names))
		for i, n := range names {
			head[i] = madeCell{text: n, kind: 't'}
		}
		return append([][]madeCell{head}, out...)
	}
	raw := json.RawMessage(text)
	if !json.Valid(raw) {
		return nil
	}
	if rows := asRows(raw); rows != nil {
		return []madeSheet{{rows: rows, head: headed(rows)}}
	}
	var out []madeSheet
	keys, vals := orderedObject(raw)
	for i, k := range keys {
		rows := asRows(vals[i])
		if rows == nil {
			return nil
		}
		out = append(out, madeSheet{name: k, rows: rows, head: headed(rows)})
	}
	return out
}

// orderedObject is a JSON object's names and values in the order they're written (nil for what isn't one).
func orderedObject(raw json.RawMessage) (keys []string, vals []json.RawMessage) {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, nil
	}
	for d.More() {
		t, err := d.Token()
		k, ok := t.(string)
		var v json.RawMessage
		if err != nil || !ok || d.Decode(&v) != nil {
			return nil, nil
		}
		keys, vals = append(keys, k), append(vals, v)
	}
	return keys, vals
}

// ---------- the workbook ----------

// sheetStyle is how a cell looks: its number's format and its letters.
type sheetStyle struct {
	format     string
	bold, wrap bool
	head       bool
}

type sheetMaker struct {
	*docMaker
	pack   docPack
	words  map[string]int
	order  []string
	styles map[sheetStyle]int
	looks  []sheetStyle
}

func (m *docMaker) sheetDocument(content string) (*madeDoc, error) {
	sheets, left := sheetsIn(content)
	if len(sheets) == 0 {
		return nil, errors.New("there are no rows in it: write its content as CSV, the headings on the first line")
	}
	commaNumbers(sheets)
	if why := tooManyCells(sheets); why != "" {
		m.note(why)
	}
	if left {
		m.note("The words beside its tables aren't in it: a sheet holds only rows. A line \"# Name\" over a table names its sheet")
	}
	return m.workbook(sheets)
}

// workbook writes sheets as an Excel file.
func (m *docMaker) workbook(sheets []madeSheet) (*madeDoc, error) {
	if len(sheets) > sheetsMax {
		return nil, fmt.Errorf("that's %d sheets, over the %d one file made here can have", len(sheets), sheetsMax)
	}
	nameSheets(sheets)
	m.oneDateOrder(sheets)
	said := workOut(sheets) // each formula's result (office_formula.go)
	s := &sheetMaker{docMaker: m, words: map[string]int{}, styles: map[sheetStyle]int{}}
	s.style(sheetStyle{}) // the plain one is the first
	var root, rels relsPart
	root.add("officeDocument", "xl/workbook.xml", false)
	s.pack.props(&root, "")
	s.pack.parts = append([]docPart{{"_rels/.rels", []byte(xmlHead + root.xml())}}, s.pack.parts...)
	const kind = "application/vnd.openxmlformats-officedocument.spreadsheetml."
	var list strings.Builder
	rows, cut := 0, false
	for i := range sheets {
		body, short, err := s.sheet(&sheets[i], i == 0)
		if err != nil {
			return nil, err
		}
		cut = cut || short
		rows += len(sheets[i].rows)
		name := fmt.Sprintf("worksheets/sheet%d.xml", i+1)
		s.pack.put("xl/"+name, kind+"worksheet+xml", body)
		fmt.Fprintf(&list, `<sheet name="%s" sheetId="%d" r:id="%s"/>`, xmlText(sheets[i].name), i+1, rels.add("worksheet", name, false))
	}
	if cut {
		m.note(fmt.Sprintf("A cell holds %s letters at most, so a longer one was cut there", fmtNum(sheetTextMax)))
	}
	rels.add("styles", "styles.xml", false)
	rels.add("sharedStrings", "sharedStrings.xml", false)
	s.pack.put("xl/workbook.xml", kind+"sheet.main+xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><bookViews><workbookView activeTab="0"/></bookViews><sheets>`+list.String()+`</sheets><calcPr calcId="191029" fullCalcOnLoad="1"/></workbook>`)
	s.pack.put("xl/_rels/workbook.xml.rels", "", rels.xml())
	s.pack.put("xl/styles.xml", kind+"styles+xml", s.styleSheet())
	var shared strings.Builder
	fmt.Fprintf(&shared, `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" uniqueCount="%d">`, len(s.order))
	for _, w := range s.order {
		shared.WriteString(`<si><t>` + xmlText(w) + `</t></si>`)
	}
	shared.WriteString(`</sst>`)
	s.pack.put("xl/sharedStrings.xml", kind+"sharedStrings+xml", shared.String())
	data, err := s.pack.done()
	if err != nil {
		return nil, err
	}
	d := &madeDoc{data: data, is: "an Excel file with " + countOf(rows, "row", "rows"), notes: said, off: sheetsOff(sheets)}
	if len(sheets) > 1 {
		names := make([]string, len(sheets))
		for i, sh := range sheets {
			names[i] = sh.name
		}
		d.is = fmt.Sprintf("an Excel file of %d sheets (%s) with %s", len(sheets), shortLine(strings.Join(names, ", "), 200), countOf(rows, "row", "rows"))
	}
	return d, nil
}

// sheetName is a name as Excel takes one: without the marks it doesn't, 31 letters at most, and not the one it keeps
// for itself.
func sheetName(n string) string {
	n = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) || r < 0x20 {
			return ' '
		}
		return r
	}, n)), " ")
	n = strings.Trim(cutUnits(strings.Trim(n, " '"), 31), " '")
	if strings.EqualFold(n, "History") {
		n += " 1"
	}
	return n
}

// cutUnits cuts words to so many letters as Office counts them: 📊 is two.
func cutUnits(s string, most int) string {
	for i, r := range s {
		if most -= max(utf16.RuneLen(r), 1); most < 0 {
			return s[:i]
		}
	}
	return s
}

// nameSheets gives every sheet a name Excel takes, each its own.
func nameSheets(sheets []madeSheet) {
	taken := map[string]bool{}
	for i := range sheets {
		n := firstNonEmpty(sheetName(sheets[i].name), fmt.Sprintf("Sheet%d", i+1))
		base := n
		for k := 2; taken[strings.ToLower(n)]; k++ {
			n = strings.TrimSpace(cutUnits(base, 27)) + " " + strconv.Itoa(k)
		}
		taken[strings.ToLower(n)] = true
		sheets[i].name = n
	}
}

// sheetNames finds a workbook's sheets by name, as a formula writes one: in any case, and with the marks its own
// name lost.
type sheetNames struct {
	at    map[string]int
	names []string
}

func namesOf(sheets []madeSheet) *sheetNames {
	n := &sheetNames{at: map[string]int{}}
	for i, s := range sheets {
		n.at[strings.ToLower(s.name)] = i
		n.names = append(n.names, s.name)
	}
	return n
}

func (n *sheetNames) find(name string) (int, bool) {
	i, ok := n.at[strings.ToLower(sheetName(name))]
	return i, ok
}

func (s *sheetMaker) style(l sheetStyle) int {
	i, ok := s.styles[l]
	if !ok {
		i = len(s.looks)
		s.styles[l], s.looks = i, append(s.looks, l)
	}
	return i
}

func (s *sheetMaker) word(w string) int {
	i, ok := s.words[w]
	if !ok {
		i = len(s.order)
		s.words[w], s.order = i, append(s.order, w)
	}
	return i
}

// sheet is one sheet's part. short: a cell was cut.
func (s *sheetMaker) sheet(sh *madeSheet, open bool) (body string, short bool, err error) {
	cols := 0
	for _, r := range sh.rows {
		cols = max(cols, len(r))
	}
	if cols > sheetColsMax || len(sh.rows) > sheetRowsMax {
		return "", false, fmt.Errorf("a sheet has %s rows and %s columns at most", fmtNum(sheetRowsMax), fmtNum(sheetColsMax))
	}
	wide := make([]int, cols)
	for i, r := range sh.rows {
		for c, x := range r {
			n := cellWide(x)
			if i == 0 && sh.head || x.bold {
				n += n / 8
			}
			wide[c] = max(wide[c], n)
		}
	}
	var b strings.Builder
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetViews><sheetView workbookViewId="0"`)
	if open {
		b.WriteString(` tabSelected="1"`)
	}
	if sh.head && len(sh.rows) > 1 { // its headings stay in sight
		b.WriteString(`><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/><selection pane="bottomLeft" activeCell="A2" sqref="A2"/></sheetView></sheetViews>`)
	} else {
		b.WriteString(`/></sheetViews>`)
	}
	b.WriteString(`<sheetFormatPr defaultRowHeight="15"/>`)
	if cols > 0 {
		b.WriteString(`<cols>`)
		for c, w := range wide {
			fmt.Fprintf(&b, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, c+1, c+1, min(max(w+2, 9), sheetWideMax))
		}
		b.WriteString(`</cols>`)
	}
	b.WriteString(`<sheetData>`)
	for i, r := range sh.rows {
		if !slices.ContainsFunc(r, func(c madeCell) bool { return c.kind != 0 }) {
			continue
		}
		fmt.Fprintf(&b, `<row r="%d">`, i+1)
		for c, x := range r {
			if x.kind == 0 {
				continue
			}
			head := i == 0 && sh.head
			look := sheetStyle{format: x.format, bold: x.bold || head, head: head}
			if x.kind == 't' && (cellWide(x)+2 > sheetWideMax || strings.Contains(x.text, "\n")) {
				look.wrap = true
			}
			if x.kind == 'f' {
				look.format = x.result.look()
			}
			at := cellName(i+1, c)
			style := ""
			if n := s.style(look); n > 0 {
				style = fmt.Sprintf(` s="%d"`, n)
			}
			switch x.kind {
			case 'n':
				fmt.Fprintf(&b, `<c r="%s"%s><v>%s</v></c>`, at, style, strconv.FormatFloat(x.num, 'g', -1, 64))
			case 'b':
				fmt.Fprintf(&b, `<c r="%s"%s t="b"><v>%d</v></c>`, at, style, map[bool]int{true: 1}[x.text == "TRUE"])
			case 'f':
				t, v := x.result.xml()
				fmt.Fprintf(&b, `<c r="%s"%s%s><f>%s</f>%s</c>`, at, style, t, xmlText(x.file), v)
			default:
				text := x.text
				if len(text) > sheetTextMax {
					text = cutUnits(text, sheetTextMax)
					short = short || text != x.text
				}
				fmt.Fprintf(&b, `<c r="%s"%s t="s"><v>%d</v></c>`, at, style, s.word(text))
			}
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData><pageMargins left="0.7" right="0.7" top="0.75" bottom="0.75" header="0.3" footer="0.3"/></worksheet>`)
	return b.String(), short, nil
}

// cellWide is about how many letters a cell shows on its longest line.
func cellWide(x madeCell) int {
	switch x.kind {
	case 'n':
		if strings.Contains(x.format, "date") {
			return map[bool]int{true: 16, false: 11}[strings.Contains(x.format, "time")]
		}
		n := len(plainNumber(x.num))
		if strings.Contains(x.format, "#,##0") {
			n += n/3 + 3
		}
		return n
	case 'f':
		if x.result.kind == 't' {
			return min(utf8.RuneCountInString(x.result.text), sheetWideMax)
		}
		return max(len(plainNumber(math.Round(x.result.num*100)/100))+3, 8)
	}
	n := 0
	for _, l := range strings.Split(x.text, "\n") {
		n = max(n, utf8.RuneCountInString(l))
	}
	return n
}

// styleSheet is how the cells look, by number.
func (s *sheetMaker) styleSheet() string {
	formats := map[string]int{"": 0, "0": 1, "0.00": 2, "#,##0": 3, "#,##0.00": 4, "0%": 9, "0.00%": 10, "date": 14, "time": 20, "date and time": 22}
	var own, xfs strings.Builder
	n := 0
	for _, l := range s.looks {
		id, ok := formats[l.format]
		if !ok {
			id = 164 + n
			n++
			formats[l.format] = id
			fmt.Fprintf(&own, `<numFmt numFmtId="%d" formatCode="%s"/>`, id, xmlText(l.format))
		}
		fmt.Fprintf(&xfs, `<xf numFmtId="%d" fontId="%d" fillId="%d" borderId="0" xfId="0"`, id, map[bool]int{true: 1}[l.bold], map[bool]int{true: 2}[l.head])
		if id > 0 {
			xfs.WriteString(` applyNumberFormat="1"`)
		}
		if l.bold {
			xfs.WriteString(` applyFont="1"`)
		}
		if l.head {
			xfs.WriteString(` applyFill="1"`)
		}
		if l.wrap || l.head {
			xfs.WriteString(` applyAlignment="1"><alignment vertical="top"` + map[bool]string{true: ` wrapText="1"`}[l.wrap] + `/></xf>`)
		} else {
			xfs.WriteString(`/>`)
		}
	}
	numFmts := ""
	if n > 0 {
		numFmts = fmt.Sprintf(`<numFmts count="%d">%s</numFmts>`, n, own.String())
	}
	font := func(bold string) string {
		return `<font>` + bold + `<sz val="11"/><name val="Arial"/><family val="2"/></font>`
	}
	return `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` + numFmts +
		`<fonts count="2">` + font("") + font("<b/>") + `</fonts>` +
		`<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFEEF1F4"/><bgColor indexed="64"/></patternFill></fill></fills>` +
		`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
		fmt.Sprintf(`<cellXfs count="%d">%s</cellXfs>`, len(s.looks), xfs.String()) +
		`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`
}
