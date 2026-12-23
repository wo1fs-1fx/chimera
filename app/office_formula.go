package main

// The formulas of a sheet made here, worked out: sums, averages, prices times pieces, the odd IF and lookup. Excel
// and the rest work them out again as they open the file, so this is for what only reads it: a preview in Finder,
// read_file, and the model, which is told what its sums come to and which of its formulas come to nothing. What
// isn't known here is left to Excel, and said to be.

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// cellResult is what a formula comes to.
type cellResult struct {
	kind   byte // 'n', 't', 'b', 'e' an error, 0 not worked out
	num    float64
	text   string
	format string
}

// xml is the result as a cell holds it: its type, and its value.
func (r cellResult) xml() (t, v string) {
	switch r.kind {
	case 'n':
		return "", "<v>" + strconv.FormatFloat(r.num, 'g', -1, 64) + "</v>"
	case 't':
		return ` t="str"`, "<v>" + xmlText(r.text) + "</v>"
	case 'b':
		return ` t="b"`, fmt.Sprintf("<v>%d</v>", int(r.num))
	case 'e':
		return ` t="e"`, "<v>" + xmlText(r.text) + "</v>"
	}
	return "", ""
}

// says is the result as it's read, with its money's mark or its percent.
func (r cellResult) says() string {
	switch r.kind {
	case 'n':
		k, n, sign := cellPlain, r.num, ""
		switch {
		case r.format == "date":
			k = cellDate
		case r.format == "date and time":
			k = cellBoth
		case r.format == "time" && n >= 0: // of a day
			k, n = cellTime, n-math.Floor(n)
		case hoursLook(r.format):
			if k = cellElapsed; n < 0 {
				n, sign = -n, "-"
			}
		case strings.HasSuffix(r.format, "%"):
			k = cellPercent
		case r.format != "":
			return shownNumber(r.num, r.look())
		}
		return sign + numberText(plainNumber(n), cellFormat{k}, false)
	case 'b':
		return map[bool]string{true: "TRUE", false: "FALSE"}[r.num != 0]
	}
	return r.text
}

// numberLook is a number's format taken apart: `"$"#,##0.00` is a $ before it, thousands parted, two places.
type numberLook struct {
	before, after string
	thousands     bool
	places        int
}

func lookOf(format string) (l numberLook) {
	rest := ""
	if l.before, rest, l.thousands = strings.Cut(format, "#,##0"); !l.thousands {
		l.before, rest = "", strings.TrimPrefix(format, "0")
	}
	for l.places+1 < len(rest) && rest[0] == '.' && rest[l.places+1] == '0' {
		l.places++
	}
	if l.after = rest; l.places > 0 {
		l.after = rest[l.places+1:]
	}
	return l
}

func (l numberLook) format() string {
	f := l.before + map[bool]string{true: "#,##0", false: "0"}[l.thousands]
	if l.places > 0 {
		f += "." + strings.Repeat("0", l.places)
	}
	return f + l.after
}

// look is how a result is shown: like the numbers it comes from, with places enough for its own. $25 for 200 hooks is
// $0.125 each, which the look of $25 would show as $0.
func (r cellResult) look() string {
	n := math.Abs(r.num)
	if r.kind != 'n' || r.format == "" || hoursLook(r.format) || strings.HasPrefix(r.format, "date") || n >= 1e12 {
		return r.format
	}
	l, least := lookOf(r.format), 2
	if strings.HasSuffix(r.format, "%") {
		n, least = n*100, 1
	}
	off := func() float64 { return math.Abs(n - math.Round(n*math.Pow10(l.places))/math.Pow10(l.places)) }
	if off() <= 1e-9*max(n, 1) {
		return r.format
	}
	for l.places = max(l.places, least); l.places < 4 && off() > n/200; {
		l.places++
	}
	return l.format()
}

// shownNumber is a number the way one of the formats made here shows it.
func shownNumber(n float64, format string) string {
	l := lookOf(format)
	whole, point, _ := strings.Cut(strconv.FormatFloat(math.Abs(n), 'f', l.places, 64), ".")
	if l.thousands {
		for i := len(whole) - 3; i > 0; i -= 3 {
			whole = whole[:i] + "," + whole[i:]
		}
	}
	if point != "" {
		whole += "." + point
	}
	sign := ""
	if n < 0 && strings.Trim(whole, "0.,") != "" {
		sign = "-"
	}
	return sign + strings.Trim(l.before, `"`) + whole + strings.Trim(l.after, `"`)
}

// hoursLook says whether a number is shown as hours and minutes: a time of the day, or so many hours.
func hoursLook(f string) bool { return f == "time" || f == "[h]:mm" }

// totalLook is the look of a total: five days of 8:00 are 40:00, which as a time of the day would be 16:00.
func totalLook(f string) string {
	if f == "time" {
		return "[h]:mm"
	}
	return f
}

// sumLook is the look of two numbers added: money and a plain number are money, a date and some days a date.
func sumLook(a, b string) string {
	date := func(f string) bool { return strings.HasPrefix(f, "date") }
	switch {
	case a == b || b == "":
		return a
	case a == "":
		return b
	case hoursLook(a) && hoursLook(b):
		return "[h]:mm"
	case date(a) && hoursLook(b) || hoursLook(a) && date(b):
		return "date and time"
	case date(a) || hoursLook(a):
		return a
	case date(b) || hoursLook(b):
		return b
	case strings.HasSuffix(a, "%"):
		return b
	case strings.HasSuffix(b, "%"):
		return a
	}
	l, m := lookOf(a), lookOf(b)
	if l.before+l.after == "" {
		l.before, l.after = m.before, m.after
	}
	l.thousands, l.places = l.thousands || m.thousands, max(l.places, m.places)
	return l.format()
}

// formulaVal is a value on the way: one of a cell's, or a stretch of cells.
type formulaVal struct {
	cellResult
	rng *formulaRange
}

type formulaRange struct{ sheet, r1, c1, r2, c2 int } // from 0, its ends in it

var errNotKnown = errors.New("not worked out here")

// notKnown is the error a formula that isn't worked out here hands to those that lean on it: they aren't either.
const notKnown = "\x00"

type formulaErr string // #DIV/0! and its like

func (e formulaErr) Error() string { return string(e) }

type formulaBook struct {
	sheets []madeSheet
	names  *sheetNames
	state  map[[3]int]byte // 1 being worked out, 2 done
	steps  int
	depth  int
	words  int // bytes of words the formulas may still come to: a file keeps what each gives
}

// workOut works out every formula, and says what the ones worth hearing about come to.
func workOut(sheets []madeSheet) []string {
	b := &formulaBook{sheets: sheets, names: namesOf(sheets), state: map[[3]int]byte{}, steps: 3_000_000, words: 16 << 20}
	var good, bad, words, odd, later []string
	n, wrong, asWords, left, list := 0, 0, 0, 0, ""
	for s := range sheets { // first each is read by Excel's rules: one it can't read stays the words it is
		for r := range sheets[s].rows {
			for c := range sheets[s].rows[r] {
				x := &sheets[s].rows[r][c]
				if x.kind != 'f' {
					continue
				}
				file, k, why := checkFormula(x.text, b.names)
				if why != "" {
					if asWords++; len(words) < 5 {
						words = append(words, b.name(s, r, c)+" =`"+shortLine(x.text, 60)+"`: "+why)
					}
					x.kind, x.text = 't', "="+x.text
					continue
				}
				x.madeFormula = &madeFormula{file: file}
				if k.comma == ';' { // as German Excel shows it: it's worked out as the file has it
					x.text = strings.NewReplacer("_xlfn._xlws.", "", "_xlfn.", "").Replace(file)
				}
				for _, f := range k.odd {
					if !slices.Contains(odd, f) && len(odd) < 6 {
						odd = append(odd, f)
					}
				}
				if k.list && list == "" {
					list = b.name(s, r, c)
				}
			}
		}
	}
	for s := range sheets {
		for r := range sheets[s].rows {
			for c := range sheets[s].rows[r] {
				x := &sheets[s].rows[r][c]
				if x.kind != 'f' {
					continue
				}
				b.work(s, r, c)
				l := b.name(s, r, c) + " =" + shortLine(x.text, 60)
				gives := l + " gives " + shortLine(x.result.says(), 60)
				switch x.result.kind {
				case 0:
					if left++; len(later) < 3 {
						later = append(later, l)
					}
				case 'e':
					if wrong++; len(bad) < 5 {
						bad = append(bad, gives)
					}
				default:
					n++
					if good = append(good, gives); len(good) > 400 {
						good = good[200:]
					}
				}
			}
		}
	}
	var out []string
	if asWords > 0 {
		s := "What isn't a formula Excel can read is there as words: " + strings.Join(words, "; ")
		if asWords > len(words) {
			s += fmt.Sprintf(" and %d more", asWords-len(words))
		}
		out = append(out, s)
	}
	if len(odd) > 0 {
		out = append(out, "Excel may not know "+andList(odd)+", and shows #NAME? for what it doesn't")
	}
	if list != "" {
		out = append(out, "The formula in "+list+" gives a list, and a file made here shows only its first value: write the rows themselves")
	}
	if wrong > 0 {
		s := "What comes to an error: " + strings.Join(bad, "; ")
		if wrong > len(bad) {
			s += fmt.Sprintf(" and %d more", wrong-len(bad))
		}
		out = append(out, s+". Check them, and write the file again")
	}
	if w := b.wordsSummed(); w != "" {
		out = append(out, w)
	}
	if len(good) > 0 { // the last ones are the totals
		s := "Its " + countOf(n, "formula", "formulas") + " worked out: "
		if all := n + wrong + left; all > n {
			s = fmtNum(n) + " of its " + fmtNum(all) + " formulas worked out: "
		} else if n == 1 {
			s = "Its formula worked out: "
		}
		show := good[max(len(good)-6, 0):]
		if len(good) > len(show) {
			s += "the last of them, "
		}
		out = append(out, s+strings.Join(show, "; "))
	}
	if left > 0 {
		s := "Not worked out here: " + strings.Join(later, "; ")
		if left > len(later) {
			s += fmt.Sprintf(" and %d more", left-len(later))
		}
		out = append(out, s+". Excel does that as it opens the file; a preview shows "+map[bool]string{true: "that cell", false: "those cells"}[left == 1]+" empty")
	}
	return out
}

// name is where a cell is, with its sheet when there are several.
func (b *formulaBook) name(s, r, c int) string {
	if len(b.sheets) > 1 {
		return b.sheets[s].name + " " + cellName(r+1, c)
	}
	return cellName(r+1, c)
}

// work finds what a cell comes to.
func (b *formulaBook) work(s, r, c int) formulaVal {
	if s < 0 || s >= len(b.sheets) || r < 0 || r >= len(b.sheets[s].rows) || c < 0 || c >= len(b.sheets[s].rows[r]) {
		return formulaVal{}
	}
	x := &b.sheets[s].rows[r][c]
	switch x.kind {
	case 'n':
		return formulaVal{cellResult: cellResult{kind: 'n', num: x.num, format: x.format}}
	case 'b':
		return formulaVal{cellResult: cellResult{kind: 'b', num: map[bool]float64{true: 1}[x.text == "TRUE"]}}
	case 't':
		return formulaVal{cellResult: cellResult{kind: 't', text: x.text}}
	case 'f':
	default:
		return formulaVal{}
	}
	k := [3]int{s, r, c}
	switch b.state[k] {
	case 1: // it leans on itself
		return formulaVal{cellResult: cellResult{kind: 'e', text: "#REF!"}}
	case 2:
		return known(x.result)
	}
	b.state[k] = 1
	if b.depth++; b.depth > 2000 {
		b.depth--
		b.state[k] = 2
		return known(x.result)
	}
	p := &formulaParser{b: b, s: s, src: x.text}
	v, err := p.whole()
	b.depth--
	var fe formulaErr
	switch {
	case errors.As(err, &fe):
		x.result = cellResult{kind: 'e', text: string(fe)}
	case err != nil:
		x.result = cellResult{}
	default:
		if v = p.one(v); v.kind == 0 && v.rng == nil {
			v.cellResult = cellResult{kind: 'n', format: v.format}
		}
		x.result = v.cellResult
		if x.result.kind == 'n' && (math.IsNaN(x.result.num) || math.IsInf(x.result.num, 0)) {
			x.result = cellResult{kind: 'e', text: "#NUM!"}
		}
	}
	if b.words -= len(x.result.text); x.result.text == notKnown || b.words < 0 {
		x.result = cellResult{}
	}
	b.state[k] = 2
	return known(x.result)
}

func known(r cellResult) formulaVal {
	if r.kind == 0 {
		return formulaVal{cellResult: cellResult{kind: 'e', text: notKnown}}
	}
	return formulaVal{cellResult: r}
}

// each goes through a stretch's cells that have something in them, row by row.
func (b *formulaBook) each(g formulaRange, f func(formulaVal, int, int) error) error {
	if g.sheet < 0 || g.sheet >= len(b.sheets) {
		return formulaErr("#REF!")
	}
	rows := b.sheets[g.sheet].rows
	for r := max(g.r1, 0); r <= g.r2 && r < len(rows); r++ {
		for c := max(g.c1, 0); c <= g.c2 && c < len(rows[r]); c++ {
			if b.steps--; b.steps < 0 {
				return errNotKnown
			}
			v := b.work(g.sheet, r, c)
			if v.text == notKnown {
				return errNotKnown
			}
			if v.kind != 0 {
				if err := f(v, r, c); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// ---------- reading a formula ----------

type formulaParser struct {
	b   *formulaBook
	s   int // the sheet it's on
	src string
	i   int
	in  int
}

var (
	formulaRefRe  = regexp.MustCompile(`^(?:'((?:[^']|'')+)'!|([A-Za-z_][\w.]*)!)?(?:\$?([A-Za-z]{1,3})\$?(\d{1,7})(?::\$?([A-Za-z]{1,3})\$?(\d{1,7}))?|\$?([A-Za-z]{1,3}):\$?([A-Za-z]{1,3})|\$?(\d{1,7}):\$?(\d{1,7}))`)
	formulaNumRe  = regexp.MustCompile(`^(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?`)
	formulaNameRe = regexp.MustCompile(`^[A-Za-z_][\w.]*`)
)

func (p *formulaParser) space() {
	for p.i < len(p.src) && (p.src[p.i] == ' ' || p.src[p.i] == '\t') {
		p.i++
	}
}

func (p *formulaParser) take(s string) bool {
	p.space()
	if strings.HasPrefix(p.src[p.i:], s) {
		p.i += len(s)
		return true
	}
	return false
}

func (p *formulaParser) whole() (formulaVal, error) {
	v, err := p.compare()
	if err != nil {
		return v, err
	}
	if p.space(); p.i < len(p.src) {
		return v, errNotKnown
	}
	return v, nil
}

func (p *formulaParser) compare() (formulaVal, error) {
	a, err := p.join()
	for err == nil {
		op := ""
		for _, o := range []string{"<=", ">=", "<>", "=", "<", ">"} {
			if p.take(o) {
				op = o
				break
			}
		}
		if op == "" {
			return a, nil
		}
		var c formulaVal
		if c, err = p.join(); err != nil {
			break
		}
		a, c = p.one(a), p.one(c)
		if a.kind == 'e' {
			return a, formulaErr(a.text)
		}
		if c.kind == 'e' {
			return a, formulaErr(c.text)
		}
		n := compareVals(a, c)
		yes := map[string]bool{"<=": n <= 0, ">=": n >= 0, "<>": n != 0, "=": n == 0, "<": n < 0, ">": n > 0}[op]
		a = formulaVal{cellResult: cellResult{kind: 'b', num: map[bool]float64{true: 1}[yes]}}
	}
	return a, err
}

// compareVals orders two values as a sheet does: numbers, then words, then yes and no.
func compareVals(a, b formulaVal) int {
	rank := func(v formulaVal) int { return map[byte]int{0: 1, 'n': 1, 't': 2, 'b': 3}[v.kind] }
	if a.kind == 0 && b.kind == 't' {
		a = formulaVal{cellResult: cellResult{kind: 't'}}
	}
	if b.kind == 0 && a.kind == 't' {
		b = formulaVal{cellResult: cellResult{kind: 't'}}
	}
	switch {
	case rank(a) != rank(b):
		return rank(a) - rank(b)
	case a.kind == 't':
		return strings.Compare(strings.ToLower(a.text), strings.ToLower(b.text))
	case math.Abs(a.num-b.num) <= 1e-14*math.Abs(a.num) && fifteen(a.num) == fifteen(b.num):
		return 0
	case a.num < b.num:
		return -1
	case a.num > b.num:
		return 1
	}
	return 0
}

// fifteen is a number to the fifteen digits a sheet counts with: 0.1 and 0.2 are 0.3, and 0.29 times 100 is 29.
func fifteen(n float64) float64 {
	if r, err := strconv.ParseFloat(strconv.FormatFloat(n, 'g', 15, 64), 64); err == nil {
		return r
	}
	return n
}

func (p *formulaParser) join() (formulaVal, error) {
	a, err := p.sum()
	for err == nil && p.take("&") {
		var c formulaVal
		if c, err = p.sum(); err != nil {
			break
		}
		a, c = p.one(a), p.one(c)
		if a.kind == 'e' || c.kind == 'e' {
			return a, formulaErr(firstNonEmpty(map[bool]string{true: a.text}[a.kind == 'e'], c.text))
		}
		a, err = textVal(asWords(a) + asWords(c))
	}
	return a, err
}

// textVal is words a formula makes. Past what a cell holds they're an error, as in Excel: joined to themselves row by
// row, a few letters would fill the memory.
func textVal(s string) (formulaVal, error) {
	if len(s) > sheetTextMax && utf8.RuneCountInString(s) > sheetTextMax {
		return formulaVal{}, formulaErr("#VALUE!")
	}
	return formulaVal{cellResult: cellResult{kind: 't', text: s}}, nil
}

func asWords(v formulaVal) string {
	if v.kind == 'n' {
		return plainNumber(v.num)
	}
	return v.says()
}

func (p *formulaParser) sum() (formulaVal, error) {
	a, err := p.product()
	for err == nil {
		op := byte(0)
		if p.take("+") {
			op = '+'
		} else if p.take("-") {
			op = '-'
		} else {
			return a, nil
		}
		var c formulaVal
		if c, err = p.product(); err != nil {
			break
		}
		a, err = p.reckon(op, a, c)
	}
	return a, err
}

func (p *formulaParser) product() (formulaVal, error) {
	a, err := p.power()
	for err == nil {
		op := byte(0)
		if p.take("*") {
			op = '*'
		} else if p.take("/") {
			op = '/'
		} else {
			return a, nil
		}
		var c formulaVal
		if c, err = p.power(); err != nil {
			break
		}
		a, err = p.reckon(op, a, c)
	}
	return a, err
}

func (p *formulaParser) power() (formulaVal, error) {
	a, err := p.signed()
	for err == nil && p.take("^") {
		var c formulaVal
		if c, err = p.signed(); err != nil {
			break
		}
		a, err = p.reckon('^', a, c)
	}
	return a, err
}

// reckon works with two numbers, and gives the result the look the person would expect of it: a price times a
// count is a price, a date less a date a number of days.
func (p *formulaParser) reckon(op byte, a, c formulaVal) (formulaVal, error) {
	x, err := p.number(a)
	if err != nil {
		return a, err
	}
	y, err := p.number(c)
	if err != nil {
		return a, err
	}
	fa, fc := p.one(a).format, p.one(c).format
	out := cellResult{kind: 'n'}
	percent := func(f string) bool { return strings.HasSuffix(f, "%") }
	switch op {
	case '+', '-':
		out.num = x + y
		if op == '-' {
			out.num = x - y
		}
		out.format = sumLook(fa, fc)
		switch {
		case op == '-' && strings.HasPrefix(fa, "date") && strings.HasPrefix(fc, "date"): // so many days
			out.format = ""
		case fa == "time" && fc == fa && out.num >= 1 && !(a.rng != nil && c.rng != nil && a.rng.r1 == c.rng.r1):
			out.format = totalLook("time") // hours added up; 22:00 and the 8:00 beside it are the time it ends
		}
	case '*':
		out.num = x * y
		switch {
		case percent(fa): // 25% of 1000 is a number like the 1000
			out.format = fc
		case percent(fc):
			out.format = fa
		case fa == "" || fc == "":
			out.format = totalLook(fa + fc)
		}
		if hoursLook(out.format) && (dayParts(a, x) || dayParts(c, y)) { // (C2-B2)*24
			out.format = ""
		}
	case '/':
		if y == 0 {
			return a, formulaErr("#DIV/0!")
		}
		out.num = x / y
		la, lc := lookOf(fa), lookOf(fc)
		share := la.before+la.after != "" && la.before == lc.before && la.after == lc.after // $20 of $15.50
		if fa != fc && !share && !percent(fa) && !(hoursLook(fa) && (hoursLook(fc) || dayParts(c, 1/y))) {
			out.format = fa
		}
	case '^':
		out.num = math.Pow(x, y)
	}
	if strings.HasPrefix(out.format, "date") && op != '+' && op != '-' {
		out.format = ""
	}
	return formulaVal{cellResult: out}, nil
}

// dayParts says whether a time multiplied by n is a plain number of hours, minutes or seconds: *24, *1440, *24*25. In a
// cell it's how many there are of something.
func dayParts(v formulaVal, n float64) bool {
	return v.rng == nil && n >= 24 && math.Abs(n/24-math.Round(n/24)) < 1e-9
}

func (p *formulaParser) signed() (formulaVal, error) {
	if p.take("-") {
		v, err := p.signed()
		if err != nil {
			return v, err
		}
		n, err := p.number(v)
		return formulaVal{cellResult: cellResult{kind: 'n', num: -n, format: p.one(v).format}}, err
	}
	if p.take("+") {
		return p.signed()
	}
	v, err := p.atom()
	for err == nil && p.take("%") {
		var n float64
		n, err = p.number(v)
		v = formulaVal{cellResult: cellResult{kind: 'n', num: n / 100}}
	}
	return v, err
}

func (p *formulaParser) atom() (formulaVal, error) {
	if p.in++; p.in > 4000 {
		return formulaVal{}, errNotKnown
	}
	p.space()
	if p.i >= len(p.src) {
		return formulaVal{}, errNotKnown
	}
	rest := p.src[p.i:]
	switch c := rest[0]; {
	case c == '(':
		p.i++
		v, err := p.compare()
		if err == nil && !p.take(")") {
			err = errNotKnown
		}
		return v, err
	case c == '"':
		var b strings.Builder
		for i := 1; i < len(rest); i++ {
			if rest[i] == '"' {
				if i+1 < len(rest) && rest[i+1] == '"' {
					b.WriteByte('"')
					i++
					continue
				}
				p.i += i + 1
				return formulaVal{cellResult: cellResult{kind: 't', text: b.String()}}, nil
			}
			b.WriteByte(rest[i])
		}
		return formulaVal{}, errNotKnown
	}
	if m := formulaNameRe.FindString(rest); m != "" && strings.HasPrefix(strings.TrimLeft(rest[len(m):], " "), "(") {
		p.i += len(m)
		p.take("(")
		return p.call(strings.ToUpper(m))
	}
	if m := formulaRefRe.FindStringSubmatch(rest); m != nil {
		end := len(m[0])
		if end == len(rest) || !(rest[end] == '_' || rest[end] == '.' || rest[end] >= '0' && rest[end] <= '9' || rest[end]|0x20 >= 'a' && rest[end]|0x20 <= 'z') {
			p.i += end
			g := formulaRange{sheet: p.s}
			if name := strings.ReplaceAll(m[1], "''", "'") + m[2]; name != "" {
				at, ok := p.b.names.find(name)
				if !ok {
					return formulaVal{}, formulaErr("#REF!")
				}
				g.sheet = at
			}
			switch {
			case m[3] != "":
				r, c := cellPlace(m[3] + m[4])
				g.r1, g.c1, g.r2, g.c2 = r-1, c, r-1, c
				if m[5] != "" {
					r2, c2 := cellPlace(m[5] + m[6])
					g.r1, g.r2 = min(r-1, r2-1), max(r-1, r2-1)
					g.c1, g.c2 = min(c, c2), max(c, c2)
				}
			case m[7] != "":
				_, a := cellPlace(m[7] + "1")
				_, z := cellPlace(m[8] + "1")
				g.c1, g.c2, g.r2 = min(a, z), max(a, z), sheetRowsMax
			default:
				a, _ := strconv.Atoi(m[9])
				z, _ := strconv.Atoi(m[10])
				g.r1, g.r2, g.c2 = min(a, z)-1, max(a, z)-1, sheetColsMax
			}
			return formulaVal{rng: &g}, nil
		}
	}
	if m := formulaNumRe.FindString(rest); m != "" {
		n, err := strconv.ParseFloat(m, 64)
		p.i += len(m)
		if err != nil {
			return formulaVal{}, errNotKnown
		}
		return formulaVal{cellResult: cellResult{kind: 'n', num: n}}, nil
	}
	if m := formulaNameRe.FindString(rest); m != "" {
		p.i += len(m)
		switch strings.ToUpper(m) {
		case "TRUE", "FALSE":
			return formulaVal{cellResult: cellResult{kind: 'b', num: map[bool]float64{true: 1}[strings.EqualFold(m, "true")]}}, nil
		}
		return formulaVal{}, formulaErr("#NAME?") // a name no cell has
	}
	return formulaVal{}, errNotKnown
}

// one is a value on its own: a stretch of one cell is what's in the cell.
func (p *formulaParser) one(v formulaVal) formulaVal {
	if v.rng == nil {
		return v
	}
	if v.rng.r1 != v.rng.r2 || v.rng.c1 != v.rng.c2 { // a list of results, which only new Excels give
		return formulaVal{cellResult: cellResult{kind: 'e', text: notKnown}}
	}
	return p.b.work(v.rng.sheet, v.rng.r1, v.rng.c1)
}

func (p *formulaParser) number(v formulaVal) (float64, error) {
	switch v = p.one(v); v.kind {
	case 'n', 'b', 0:
		return v.num, nil
	case 'e':
		return 0, formulaErr(v.text)
	}
	if c := cellOf(v.text, false); c.kind == 'n' {
		return c.num, nil
	}
	return 0, formulaErr("#VALUE!")
}

// ---------- its functions ----------

func (p *formulaParser) call(name string) (formulaVal, error) {
	var args []formulaVal
	var errs []error // an argument that comes to an error counts only when it's used
	if !p.take(")") {
		for {
			p.space()
			if p.i < len(p.src) && (p.src[p.i] == ',' || p.src[p.i] == ')') { // left out
				args, errs = append(args, formulaVal{}), append(errs, nil)
			} else {
				v, err := p.compare()
				if err != nil {
					var fe formulaErr
					if !errors.As(err, &fe) {
						return v, err
					}
					v = formulaVal{cellResult: cellResult{kind: 'e', text: string(fe)}}
					p.after()
				}
				args, errs = append(args, v), append(errs, err)
			}
			if p.take(",") {
				continue
			}
			if p.take(")") {
				break
			}
			return formulaVal{}, errNotKnown
		}
	}
	num := func(i int, or float64) (float64, error) {
		if i >= len(args) || args[i].kind == 0 && args[i].rng == nil {
			return or, nil
		}
		return p.number(args[i])
	}
	is := func(n float64) (formulaVal, error) { return formulaVal{cellResult: cellResult{kind: 'n', num: n}}, nil }
	yes := func(b bool) (formulaVal, error) {
		return formulaVal{cellResult: cellResult{kind: 'b', num: map[bool]float64{true: 1}[b]}}, nil
	}
	fail := func(s string) (formulaVal, error) { return formulaVal{}, formulaErr(s) }
	// numbers are all the numbers in the arguments, and the look of the first that has one.
	numbers := func() (list []float64, format string, err error) {
		for _, a := range args {
			if a.rng == nil {
				if a.kind == 0 {
					continue
				}
				n, err := p.number(a)
				if err != nil {
					return nil, "", err
				}
				list, format = append(list, n), sumLook(format, a.format)
				continue
			}
			err := p.b.each(*a.rng, func(v formulaVal, _, _ int) error {
				switch v.kind {
				case 'n':
					list, format = append(list, v.num), sumLook(format, v.format)
				case 'e':
					return formulaErr(v.text)
				}
				return nil
			})
			if err != nil {
				return nil, "", err
			}
		}
		return list, format, nil
	}
	// cells are a stretch's cells in order, the empty ones too.
	cells := func(i int) ([]formulaVal, *formulaRange, error) {
		if i >= len(args) || args[i].rng == nil {
			return nil, nil, errNotKnown
		}
		g := *args[i].rng
		if g.sheet >= len(p.b.sheets) {
			return nil, nil, formulaErr("#REF!")
		}
		rows := p.b.sheets[g.sheet].rows
		g.r2 = min(g.r2, max(len(rows)-1, g.r1))
		wide := 0
		for _, r := range rows {
			wide = max(wide, len(r))
		}
		g.c2 = min(g.c2, max(wide-1, g.c1))
		var out []formulaVal
		for r := g.r1; r <= g.r2; r++ {
			for c := g.c1; c <= g.c2; c++ {
				if p.b.steps--; p.b.steps < 0 {
					return nil, nil, errNotKnown
				}
				v := p.b.work(g.sheet, r, c)
				if v.text == notKnown {
					return nil, nil, errNotKnown
				}
				out = append(out, v)
			}
		}
		return out, &g, nil
	}
	switch name {
	case "SUM", "AVERAGE", "MIN", "MAX", "PRODUCT", "MEDIAN", "COUNT", "STDEV", "STDEV.S", "STDEVP", "STDEV.P", "VAR", "VAR.S":
		if name == "COUNT" {
			n := 0
			for _, a := range args {
				if a.rng == nil {
					n += map[bool]int{true: 1}[a.kind == 'n']
				} else if err := p.b.each(*a.rng, func(v formulaVal, _, _ int) error { n += map[bool]int{true: 1}[v.kind == 'n']; return nil }); err != nil {
					return formulaVal{}, err
				}
			}
			return is(float64(n))
		}
		list, format, err := numbers()
		if err != nil {
			return formulaVal{}, err
		}
		out := cellResult{kind: 'n', format: format}
		total := 0.0
		for _, n := range list {
			total += n
		}
		mean := total / float64(max(len(list), 1))
		spread := 0.0
		for _, n := range list {
			spread += (n - mean) * (n - mean)
		}
		switch {
		case name == "SUM":
			out.num, out.format = total, totalLook(format)
		case name == "PRODUCT":
			out.num, out.format = 1, ""
			for _, n := range list {
				out.num *= n
			}
		case len(list) == 0 && (name == "MIN" || name == "MAX"):
		case len(list) == 0:
			return fail(map[bool]string{true: "#NUM!", false: "#DIV/0!"}[name == "MEDIAN"])
		case name == "AVERAGE":
			out.num = mean
		case name == "MIN":
			out.num = slices.Min(list)
		case name == "MAX":
			out.num = slices.Max(list)
		case name == "MEDIAN":
			slices.Sort(list)
			if k := len(list) / 2; len(list)%2 == 1 {
				out.num = list[k]
			} else {
				out.num = (list[k-1] + list[k]) / 2
			}
		default:
			n := len(list) - 1
			if strings.HasSuffix(name, "P") {
				n++
			}
			if n < 1 {
				return fail("#DIV/0!")
			}
			out.format = ""
			if out.num = spread / float64(n); strings.HasPrefix(name, "STDEV") {
				out.num = math.Sqrt(out.num)
			}
		}
		return formulaVal{cellResult: out}, nil
	case "COUNTA", "COUNTBLANK":
		n, all := 0, 0
		for _, a := range args {
			if a.rng == nil {
				n++
				continue
			}
			all += (a.rng.r2 - a.rng.r1 + 1) * (a.rng.c2 - a.rng.c1 + 1)
			if err := p.b.each(*a.rng, func(formulaVal, int, int) error { n++; return nil }); err != nil {
				return formulaVal{}, err
			}
		}
		if name == "COUNTBLANK" {
			n = all - n
		}
		return is(float64(n))
	case "IF":
		if len(args) < 2 {
			return fail("#VALUE!")
		}
		c, err := p.number(args[0])
		if err != nil {
			return formulaVal{}, err
		}
		if c != 0 {
			return p.whole1(args[1], errs[1])
		}
		if len(args) > 2 {
			return p.whole1(args[2], errs[2])
		}
		return yes(false)
	case "IFERROR", "IFNA":
		if len(args) < 2 {
			return fail("#VALUE!")
		}
		v := p.one(args[0])
		if v.text == notKnown {
			return formulaVal{}, errNotKnown
		}
		if errs[0] == nil && v.kind != 'e' {
			return v, nil
		}
		return p.whole1(args[1], errs[1])
	case "AND", "OR":
		all, any := true, false
		for i := range args {
			if args[i].rng != nil && args[i].rng.r1 != args[i].rng.r2 {
				return formulaVal{}, errNotKnown
			}
			n, err := p.number(args[i])
			if err != nil {
				return formulaVal{}, err
			}
			all, any = all && n != 0, any || n != 0
		}
		return yes(name == "AND" && all || name == "OR" && any)
	case "NOT":
		n, err := num(0, 0)
		if err != nil {
			return formulaVal{}, err
		}
		return yes(n == 0)
	case "ROUND", "ROUNDUP", "ROUNDDOWN", "INT", "ABS", "SQRT", "MOD", "POWER", "CEILING", "FLOOR", "TRUNC", "SIGN":
		x, err := num(0, 0)
		if err != nil {
			return formulaVal{}, err
		}
		y, err := num(1, map[string]float64{"CEILING": 1, "FLOOR": 1}[name])
		if err != nil {
			return formulaVal{}, err
		}
		format := ""
		if len(args) > 0 {
			format = p.one(args[0]).format
		}
		ten := math.Pow(10, math.Trunc(y))
		switch name {
		case "ROUND":
			x = math.Copysign(math.Floor(math.Abs(x)*ten+0.5+1e-9), x) / ten
		case "ROUNDUP":
			x = math.Copysign(math.Ceil(math.Abs(x)*ten-1e-9), x) / ten
		case "ROUNDDOWN", "TRUNC":
			x = math.Trunc(fifteen(x*ten)) / ten
		case "INT":
			x = math.Floor(x)
		case "ABS":
			x = math.Abs(x)
		case "SIGN":
			x, format = float64(compareVals(formulaVal{cellResult: cellResult{kind: 'n', num: x}}, formulaVal{cellResult: cellResult{kind: 'n'}})), ""
		case "SQRT":
			if x < 0 {
				return fail("#NUM!")
			}
			x, format = math.Sqrt(x), ""
		case "POWER":
			x, format = math.Pow(x, y), ""
		default:
			if y == 0 {
				return fail("#DIV/0!")
			}
			switch name {
			case "MOD":
				x = x - y*math.Floor(x/y)
			case "CEILING":
				x = math.Ceil(fifteen(x/y)) * y
			case "FLOOR":
				x = math.Floor(fifteen(x/y)) * y
			}
		}
		return formulaVal{cellResult: cellResult{kind: 'n', num: x, format: format}}, nil
	case "SUMIF", "COUNTIF", "AVERAGEIF", "SUMIFS", "COUNTIFS", "AVERAGEIFS":
		of, tests := 0, 0 // where the cells to add are, and where the pairs of cells and tests start
		switch {
		case strings.HasSuffix(name, "IFS"):
			if tests = 1; name == "COUNTIFS" {
				tests = 0
			}
		case len(args) > 2:
			of = 2
		}
		last := len(args)
		if !strings.HasSuffix(name, "IFS") {
			last = min(last, 2)
		}
		if last < 2 || (last-tests)%2 != 0 {
			return fail("#VALUE!")
		}
		values, _, err := cells(of)
		if err != nil {
			return formulaVal{}, err
		}
		in := make([]bool, len(values))
		for i := range in {
			in[i] = true
		}
		for t := tests; t+1 < last; t += 2 {
			has, _, err := cells(t)
			if err != nil {
				return formulaVal{}, err
			}
			fits := formulaTest(p.one(args[t+1]))
			for i := range in {
				in[i] = in[i] && i < len(has) && fits(has[i])
			}
		}
		total, n, format := 0.0, 0, ""
		for i, v := range values {
			if !in[i] {
				continue
			}
			if name[0] == 'C' {
				n++
			} else if v.kind == 'n' {
				total, n, format = total+v.num, n+1, sumLook(format, v.format)
			}
		}
		switch name[0] {
		case 'S':
			format = totalLook(format)
		case 'C':
			return is(float64(n))
		case 'A':
			if n == 0 {
				return fail("#DIV/0!")
			}
			total /= float64(n)
		}
		return formulaVal{cellResult: cellResult{kind: 'n', num: total, format: format}}, nil
	case "SUMPRODUCT":
		var all []float64
		for i := range args {
			list, _, err := cells(i)
			if err != nil {
				return formulaVal{}, err
			}
			if i == 0 {
				all = make([]float64, len(list))
				for k := range all {
					all[k] = 1
				}
			}
			if len(list) != len(all) {
				return fail("#VALUE!")
			}
			for k, v := range list {
				all[k] *= v.num
			}
		}
		total := 0.0
		for _, n := range all {
			total += n
		}
		return is(total)
	case "VLOOKUP", "XLOOKUP", "MATCH", "INDEX":
		return p.lookup(name, args, cells, num)
	case "LARGE", "SMALL", "RANK", "RANK.EQ":
		at := 0
		if strings.HasPrefix(name, "RANK") {
			at = 1
		}
		list, _, err := cells(at)
		if err != nil {
			return formulaVal{}, err
		}
		var ns []float64
		format := ""
		for _, v := range list {
			if v.kind == 'n' {
				ns, format = append(ns, v.num), firstNonEmpty(format, v.format)
			}
		}
		k, err := num(1-at, 1)
		if err != nil {
			return formulaVal{}, err
		}
		up, _ := num(2, 0)
		slices.Sort(ns)
		if at == 0 {
			i := int(k) - 1
			if name == "LARGE" {
				i = len(ns) - int(k)
			}
			if i < 0 || i >= len(ns) {
				return fail("#NUM!")
			}
			return formulaVal{cellResult: cellResult{kind: 'n', num: ns[i], format: format}}, nil
		}
		n, there := 1, false
		for _, x := range ns {
			there = there || x == k
			if up == 0 && x > k || up != 0 && x < k {
				n++
			}
		}
		if !there {
			return fail("#N/A")
		}
		return is(float64(n))
	case "CONCATENATE", "CONCAT", "LEN", "UPPER", "LOWER", "PROPER", "TRIM", "LEFT", "RIGHT", "MID":
		var parts []string
		size := 0
		for i := range args {
			if args[i].rng != nil && name == "CONCAT" {
				if err := p.b.each(*args[i].rng, func(v formulaVal, _, _ int) error {
					parts = append(parts, asWords(v))
					if size += len(parts[len(parts)-1]); size > 4*sheetTextMax {
						return formulaErr("#VALUE!")
					}
					return nil
				}); err != nil {
					return formulaVal{}, err
				}
				continue
			}
			v := p.one(args[i])
			if v.kind == 'e' {
				return fail(v.text)
			}
			parts = append(parts, asWords(v))
		}
		s := strings.Join(parts, "")
		if len(parts) > 0 && name != "CONCAT" && name != "CONCATENATE" {
			s = parts[0]
		}
		r := []rune(s)
		switch name {
		case "LEN":
			return is(float64(utf8.RuneCountInString(s)))
		case "UPPER":
			s = strings.ToUpper(s)
		case "LOWER":
			s = strings.ToLower(s)
		case "PROPER":
			return formulaVal{}, errNotKnown
		case "TRIM":
			s = strings.Join(strings.Fields(s), " ")
		case "LEFT", "RIGHT", "MID":
			n, err := num(1, 1)
			if err != nil || n < 0 {
				return fail("#VALUE!")
			}
			n = min(n, sheetTextMax)
			k := min(int(n), len(r))
			switch name {
			case "LEFT":
				s = string(r[:k])
			case "RIGHT":
				s = string(r[len(r)-k:])
			default:
				l, err := num(2, 0)
				if err != nil || n < 1 || l < 0 {
					return fail("#VALUE!")
				}
				k = min(int(n)-1, len(r))
				s = string(r[k:min(k+int(min(l, sheetTextMax)), len(r))])
			}
		}
		return textVal(s)
	case "DATE", "YEAR", "MONTH", "DAY", "EDATE", "EOMONTH", "DAYS", "WEEKDAY":
		x, err := num(0, 0)
		if err != nil {
			return formulaVal{}, err
		}
		y, err := num(1, 0)
		if err != nil {
			return formulaVal{}, err
		}
		start := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
		if math.Abs(x) > 3e6 || math.Abs(y) > 3e6 {
			return fail("#NUM!")
		}
		day := start.AddDate(0, 0, int(x))
		date := func(t time.Time) (formulaVal, error) {
			n := (t.Unix() - start.Unix()) / 86400
			if n < 0 || t.Year() > 9999 {
				return fail("#NUM!")
			}
			return formulaVal{cellResult: cellResult{kind: 'n', num: float64(n), format: "date"}}, nil
		}
		switch name {
		case "DATE":
			d, err := num(2, 0)
			if err != nil {
				return formulaVal{}, err
			}
			if x >= 0 && x < 1900 { // as Excel counts them: 26 is 1926
				x += 1900
			}
			return date(time.Date(int(x), time.Month(int(y)), int(d), 0, 0, 0, 0, time.UTC))
		case "YEAR":
			return is(float64(day.Year()))
		case "MONTH":
			return is(float64(day.Month()))
		case "DAY":
			return is(float64(day.Day()))
		case "DAYS":
			return is(math.Floor(x) - math.Floor(y))
		case "WEEKDAY":
			if len(args) > 1 {
				return formulaVal{}, errNotKnown
			}
			return is(float64(day.Weekday()) + 1)
		case "EOMONTH":
			return date(time.Date(day.Year(), day.Month()+time.Month(int(y))+1, 0, 0, 0, 0, 0, time.UTC))
		}
		first := time.Date(day.Year(), day.Month()+time.Month(int(y)), 1, 0, 0, 0, 0, time.UTC)
		end := first.AddDate(0, 1, -1).Day()
		return date(time.Date(first.Year(), first.Month(), min(day.Day(), end), 0, 0, 0, 0, time.UTC))
	case "PI":
		return is(math.Pi)
	case "PMT":
		rate, e1 := num(0, 0)
		n, e2 := num(1, 0)
		pv, e3 := num(2, 0)
		if err := errors.Join(e1, e2, e3); err != nil || len(args) > 3 || n == 0 {
			return formulaVal{}, errNotKnown
		}
		if rate == 0 {
			return formulaVal{cellResult: cellResult{kind: 'n', num: -pv / n, format: p.one(args[2]).format}}, nil
		}
		f := math.Pow(1+rate, n)
		return formulaVal{cellResult: cellResult{kind: 'n', num: -pv * rate * f / (f - 1), format: p.one(args[2]).format}}, nil
	}
	return formulaVal{}, errNotKnown
}

// whole1 is an argument as a function's result: its error, or what it is.
func (p *formulaParser) whole1(v formulaVal, err error) (formulaVal, error) {
	if err != nil {
		return formulaVal{}, err
	}
	return v, nil
}

// after passes over what's left of an argument that came to an error, to the comma or the bracket that ends it.
func (p *formulaParser) after() {
	depth, quoted := 0, false
	for ; p.i < len(p.src); p.i++ {
		switch c := p.src[p.i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case (c == ')' || c == ',') && depth == 0:
			return
		}
	}
}

// formulaTest reads a test as SUMIF takes one: ">=5", "<>done", "Lift*", 12.
func formulaTest(v formulaVal) func(formulaVal) bool {
	op, want := "=", v
	if v.kind == 't' {
		s := v.text
		for _, o := range []string{"<=", ">=", "<>", "=", "<", ">"} {
			if rest, ok := strings.CutPrefix(s, o); ok {
				op, s = o, rest
				break
			}
		}
		want = formulaVal{cellResult: cellResult{kind: 't', text: s}}
		if c := cellOf(s, false); c.kind == 'n' {
			want = formulaVal{cellResult: cellResult{kind: 'n', num: c.num}}
		}
	}
	var like *regexp.Regexp
	if want.kind == 't' && strings.ContainsAny(want.text, "*?") {
		like, _ = regexp.Compile("(?is)^" + strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(regexp.QuoteMeta(want.text)) + "$")
	}
	return func(x formulaVal) bool {
		if like != nil {
			return (x.kind == 't' && like.MatchString(x.text)) == (op != "<>")
		}
		if want.kind == 't' && want.text == "" && op == "=" {
			return x.kind == 0
		}
		same := x.kind == want.kind || x.kind == 0 && want.kind == 't' && op == "<>"
		if !same {
			return op == "<>"
		}
		n := compareVals(x, want)
		return map[string]bool{"<=": n <= 0, ">=": n >= 0, "<>": n != 0, "=": n == 0, "<": n < 0, ">": n > 0}[op]
	}
}

func (p *formulaParser) lookup(name string, args []formulaVal, cells func(int) ([]formulaVal, *formulaRange, error), num func(int, float64) (float64, error)) (formulaVal, error) {
	find := func(list []formulaVal, want formulaVal, how float64) int {
		best := -1
		for i, v := range list {
			if v.kind == 0 || v.kind != want.kind {
				continue
			}
			n := compareVals(v, want)
			if n == 0 {
				return i
			}
			if how > 0 && n < 0 { // the last that isn't past it, in a list that goes up
				best = i
			}
		}
		return best
	}
	none := func() (formulaVal, error) { return formulaVal{}, formulaErr("#N/A") }
	switch name {
	case "INDEX":
		list, g, err := cells(0)
		if err != nil {
			return formulaVal{}, err
		}
		r, e1 := num(1, 0)
		c, e2 := num(2, 0)
		if e1 != nil || e2 != nil {
			return formulaVal{}, errors.Join(e1, e2)
		}
		wide := g.c2 - g.c1 + 1
		if len(args) < 3 && wide > 1 && g.r1 == g.r2 {
			r, c = 1, r
		}
		i, j := max(int(r)-1, 0), max(int(c)-1, 0)
		if j >= wide || i*wide+j >= len(list) || r == 0 && g.r1 != g.r2 {
			return formulaVal{}, formulaErr("#REF!")
		}
		return list[i*wide+j], nil
	case "MATCH":
		if len(args) < 2 {
			return none()
		}
		list, _, err := cells(1)
		if err != nil {
			return formulaVal{}, err
		}
		how, err := num(2, 1)
		if err != nil || how < 0 {
			return formulaVal{}, errNotKnown
		}
		i := find(list, p.one(args[0]), how)
		if i < 0 {
			return none()
		}
		return formulaVal{cellResult: cellResult{kind: 'n', num: float64(i + 1)}}, nil
	case "XLOOKUP":
		if len(args) < 3 || len(args) > 4 {
			return formulaVal{}, errNotKnown
		}
		list, _, err := cells(1)
		if err != nil {
			return formulaVal{}, err
		}
		back, _, err := cells(2)
		if err != nil {
			return formulaVal{}, err
		}
		if i := find(list, p.one(args[0]), 0); i >= 0 && i < len(back) && len(back) == len(list) {
			return back[i], nil
		} else if i >= 0 {
			return formulaVal{}, errNotKnown
		}
		if len(args) == 4 {
			return p.one(args[3]), nil
		}
		return none()
	}
	if len(args) < 3 { // VLOOKUP
		return none()
	}
	list, g, err := cells(1)
	if err != nil {
		return formulaVal{}, err
	}
	col, e1 := num(2, 1)
	how, e2 := num(3, 1)
	if e1 != nil || e2 != nil {
		return formulaVal{}, errors.Join(e1, e2)
	}
	wide := g.c2 - g.c1 + 1
	if int(col) < 1 || int(col) > wide {
		return formulaVal{}, formulaErr("#REF!")
	}
	var first []formulaVal
	for i := 0; i < len(list); i += wide {
		first = append(first, list[i])
	}
	i := find(first, p.one(args[0]), how)
	if i < 0 {
		return none()
	}
	return list[i*wide+int(col)-1], nil
}
