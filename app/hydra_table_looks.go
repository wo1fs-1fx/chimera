package main

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The last look at a table's figures (hydra_table.go). Each stands on its page, and a program took it from there, but one that
// was misread looks as right as the others. On Dec 29 2026 a reviewer had a heading with two units make Russia 44 million km²
// large, and every other country 2.59 times too large as well: no program sees that, since all are off alike, and whoever knows
// the world does. A model that's shown the figures lets them pass, that one too. Asked for what it knows by heart, without
// seeing them, it had nearly all of them right, in two seconds. So that's what it's asked, and a program holds the two against
// each other. When the very digits a cell was taken from are what the model has in mind, only read in another unit or without
// their million, they're read again that way. Nothing else is changed for it, since the page may be right and the model wrong:
// the reply and the page say which figures to check first.

const (
	tableLooksTitle = "The figures, from memory"
	tableLooksEach  = 40 // rows in one part
	tableLooksShown = 5  // figures that are named; of more the others are counted

	tableAlikeOff = 1.3  // times that several figures are off by, all by the same,
	tableAlikeBy  = 1.12 // and how far apart these may be
	tableAlikeFew = 3    // and how many they are
	tableFarOff   = 3    // times that one figure is off by
	tableYearsOff = 60

	tableDegreesOff = 5
)

// tableMisread is what a figure is off by when its unit was misread: square miles and acres for square kilometers and hectares,
// miles, feet, pounds, a thousand.
var tableMisread = []float64{2.58999, 2.47105, 1.60934, 3.28084, 2.20462, 1000, 1e6, 1e9}

// misreads is those of one column: feet are meters or yards that were misread, never miles that should be kilometers. Four depths in feet
// that were all right had been called misread, since a model had each of them about 1.7 times smaller in mind.
func (c *tableColumn) misreads() []float64 {
	out := []float64{100, 1000, 1e4, 1e5, 1e6, 1e7, 1e9} // also a hundred, 万, a lakh and a crore
	if !c.unit.known() || c.unit.times <= 0 {
		return out
	}
	n := len(out)
	for _, units := range []map[string]tableUnit{tableSigns, tableUnitWords} {
		for _, u := range units {
			if q := farness(u.times / c.unit.times); u.of == c.unit.of && q >= tableAlikeOff && !math.IsInf(q, 0) && !slices.Contains(out, q) {
				out = append(out, q)
			}
		}
	}
	if len(out) == n && strings.Contains(c.unit.of, " per ") { // miles an hour
		return tableMisread
	}
	return out
}

const tableLooksWords = `%s

Before the table goes out, its figures are held against what you know by heart. You don't see them here, so that nothing leads you astray. These are the columns, each with its letter, and the rows:
%s

Give the figures as you know them, roughly, each in its column's unit. Where you don't really know one, write ? and don't guess: hardly anybody knows a small lake's depth.
Answer with a line for each row and nothing else: its number, then each letter with your figure, like "3 | A: 17000000 | B: ?".`

var (
	tableHeartRe = regexp.MustCompile(`(?m)^[\s*•>-]*(\d{1,3})\b[^|\n]*\|(.*)$`)
	tableByColRe = regexp.MustCompile(`(?:^|\|)[\s*]*([A-Z])[\s*]*[:=]\s*([^|]*)`)
)

// tableFar is a figure that a model has otherwise in mind.
type tableFar struct {
	t     *tableThing
	col   int
	knows string  // what it has in mind
	times float64 // how many times as large the table's is; of a year the years between them
	gap   bool    // the table has none
}

// looksOver has a model say what it knows of the rows, and reads again what was misread. The rest is kept, for what's said of it
// in the end (heart).
func (r *tableRun) looksOver() {
	in, _ := r.rows()
	var cols []int
	for k, c := range r.p.Columns {
		if (c.Kind == tableNumber || c.Kind == tableYear) && (r.l.waits == nil || !factPlaceRe.MatchString(c.Name)) { // (a page doesn't get those: factCols)
			cols = append(cols, k)
		}
	}
	best := r.l.planners()
	if len(cols) == 0 || len(cols) > 26 || len(best) == 0 || r.l.stopped() {
		return
	}
	var jobs []hydraJob[[]tableFar]
	for part := range slices.Chunk(in, tableLooksEach) {
		var rows strings.Builder
		for i, k := range cols {
			fmt.Fprintf(&rows, "%c = %s\n", 'A'+i, r.p.Columns[k].head())
		}
		for i, t := range part {
			fmt.Fprintf(&rows, "%d. %s\n", i+1, t.name)
		}
		q := hydraPrompt{Phase: "rows", Title: tableLooksTitle, Doing: "thinking", Tokens: 60 + len(part)*(8+14*len(cols)), Words: fmt.Sprintf(tableLooksWords, r.p.frameFor(tableAsked), strings.TrimSpace(rows.String()))}
		jobs = append(jobs, hydraJob[[]tableFar]{Key: strconv.Itoa(len(jobs)), Fit: func(on hydraLane) bool { return 10*on.params >= 7*best[0].params },
			Do: func(ctx context.Context, on hydraLane) (known []tableFar, err error) {
				said, err := r.ask(ctx, on, q)
				if err != nil {
					return nil, err
				}
				for _, l := range tableHeartRe.FindAllStringSubmatch(said.Text, -1) {
					i, _ := strconv.Atoi(l[1])
					if i < 1 || i > len(part) {
						continue
					}
					for _, m := range tableByColRe.FindAllStringSubmatch(l[2], -1) {
						if j := int(m[1][0] - 'A'); j < len(cols) {
							x := tableFar{t: part[i-1], col: cols[j], knows: byHeart(m[2])}
							if times, ok := r.p.Columns[x.col].timesOf(x.t.cells[x.col], x.knows); ok {
								x.times = times
								known = append(known, x)
							} else if x.gap = x.col == r.p.rank && x.knows != "" && x.t.cells[x.col].empty(); x.gap {
								known = append(known, x)
							}
						}
					}
				}
				r.l.says(said.Chat, countOf(len(known), "figure", "figures"))
				return known, nil
			}})
	}
	got := tableShare(r.l, hydraPool{Until: time.Now().Add(tableSaysTime / 2), Tries: 2}, jobs)
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range jobs {
		for _, x := range got[strconv.Itoa(i)] {
			if x.t = x.t.orig; x.t == nil {
				continue
			}
			c, cell := r.p.Columns[x.col], &x.t.cells[x.col]
			if n, ok := c.readAgain(*cell, x.knows); ok && !x.gap {
				cell.Was, cell.Value, cell.Num = "", plainFigure(n), n
				r.n["cells read again"]++
				x.times, _ = c.timesOf(*cell, x.knows)
			}
			r.heart = append(r.heart, x)
		}
	}
}

// readAgain is a cell's figure in another way of reading the digits it was taken from, when that's what a model has in mind and
// the one it has is far from it: of "Total in km2 (mi2): 17,098,246 (6,601,667)" the first had been taken for square miles.
func (c *tableColumn) readAgain(cell tableCell, knows string) (n float64, ok bool) {
	times, known := c.timesOf(cell, knows)
	if c.Kind != tableNumber || !known || farness(times) < tableAlikeOff {
		return 0, false
	}
	for _, a := range figuresOf(cell.Words, c.unit, wordsForm(cell.Words)) {
		if !slices.ContainsFunc([]float64{c.amount(a), a.n, a.n / c.scale, a.full() / c.scale}, func(x float64) bool { return farness(x/cell.Num) <= 1.001 }) {
			continue // it wasn't taken from this one
		}
		for _, by := range []float64{a.times, 1, 1e3, 1e6, 1e9} {
			x := cell
			if x.Num = a.n * by / c.scale; x.Num == 0 {
				continue
			}
			if q, _ := c.timesOf(x, knows); farness(q) <= 1.05 {
				return rounded(x.Num, 9), true
			}
		}
	}
	return 0, false
}

// byHeart is the figure in what a model writes behind a column's letter, "" for one it doesn't know.
func byHeart(s string) string {
	s = strings.TrimSpace(strings.Trim(strings.ReplaceAll(s, "**", ""), ` "“”`))
	if i := strings.IndexAny(s, "(;?"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimRight(shortLine(strings.TrimSpace(s), 40), ".,: ")
}

// timesOf is how many times what a model has in mind a cell's figure is. In a column of million km² both "17000000" and "17" are
// seventeen of them: the one that comes nearest counts. Of a year it's how many years are between them.
func (c *tableColumn) timesOf(cell tableCell, knows string) (times float64, ok bool) {
	if cell.empty() || knows == "" {
		return 0, false
	}
	if c.Kind == tableYear {
		for _, y := range yearsIn(knows) {
			if d := cell.Num - float64(y.n); !ok || math.Abs(d) < math.Abs(times) {
				times, ok = d, true
			}
		}
		return times, ok
	}
	if c.axis() != 0 { // 8.5° S is near -8.31, and half a degree isn't half of one
		all := degreesIn(knows)
		if len(all) == 0 {
			all = plainDegrees(knows)
		}
		for _, d := range all {
			if ok = true; math.Abs(d.n-cell.Num) <= tableDegreesOff || !d.signed && math.Abs(d.n+cell.Num) <= tableDegreesOff {
				return 1, true
			}
		}
		return 10 * tableFarOff, ok
	}
	for _, a := range figuresOf(knows, c.unit, pointForm) {
		reads := []float64{c.amount(a)}
		if c.scale > 1 { // "17" is said of 17 million, too
			reads = append(reads, a.n)
		}
		for _, x := range reads {
			if x == cell.Num {
				return 1, true
			}
			if x != 0 {
				if q := cell.Num / x; !ok || farness(q) < farness(times) {
					times, ok = q, true
				}
			}
		}
	}
	return times, ok
}

// farness is how far a proportion is from one, the same for twice and for half. One with the other sign is the farthest.
func farness(times float64) float64 {
	if times <= 0 {
		return math.Inf(1)
	}
	return max(times, 1/times)
}

// checkFirst is what's said of the figures in the finished rows that are far from what a model knows. Several of a column that are
// off by the same get one sentence, since a unit was misread then. When half of a column is off, each by something else, it
// doesn't know these things, or has another figure of theirs in mind, and nothing is said.
func (r *tableRun) checkFirst(in []*tableThing) (says []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	stands := func(x tableFar) string {
		return strings.TrimSpace(x.t.cells[x.col].Value + " " + r.p.Columns[x.col].Unit)
	}
	var some []string
	for k, c := range r.p.Columns {
		var of []tableFar
		for _, x := range r.heart {
			if x.col == k && !x.gap && slices.ContainsFunc(in, func(t *tableThing) bool { return t.orig == x.t }) {
				of = append(of, x)
			}
		}
		var far []tableFar
		if c.Kind == tableYear {
			far = slices.DeleteFunc(slices.Clone(of), func(x tableFar) bool { return math.Abs(x.times) <= tableYearsOff })
		} else {
			alike, misread := []tableFar{}, c.misreads()
			for _, x := range of { // the largest group that's off by the same
				if farness(x.times) < tableAlikeOff || x.times <= 0 {
					continue
				}
				if g := slices.DeleteFunc(slices.Clone(of), func(y tableFar) bool { return y.times <= 0 || farness(y.times/x.times) > tableAlikeBy }); len(g) > len(alike) {
					alike = g
				}
			}
			by := 0.
			for _, x := range alike {
				by += math.Log(x.times) / float64(len(alike))
			}
			if len(alike) >= tableAlikeFew && slices.ContainsFunc(misread, func(m float64) bool { return farness(farness(math.Exp(by))/m) <= 1.08 }) {
				which := "its figures are"
				if len(alike) < len(of) {
					var names []string
					for _, x := range alike[1:] {
						names = append(names, x.t.name)
					}
					which = "the figures for " + andList(append([]string{alike[0].t.name}, names[:min(len(names), tableLooksShown)]...)) + " are"
				}
				says = append(says, fmt.Sprintf("Check “%s” before you use it: %s about %s what a model knows by heart, so a unit may have been misread. For %s it knows %s, and here stands %s.",
					c.Name, which, asTimes(alike[0].times), alike[0].t.name, alike[0].knows, stands(alike[0])))
				of = slices.DeleteFunc(of, func(x tableFar) bool { return slices.Contains(alike, x) })
			}
			far = slices.DeleteFunc(slices.Clone(of), func(x tableFar) bool {
				q := farness(x.times)
				return q < tableFarOff && !slices.ContainsFunc(misread, func(m float64) bool { return farness(q/m) <= 1.02 })
			})
		}
		if len(of) > 2 && 3*len(far) > len(of) {
			continue
		}
		for _, x := range far {
			some = append(some, fmt.Sprintf("%s, %s: %s (it knows %s)", x.t.name, c.Name, stands(x), x.knows))
		}
	}
	if n := len(some); n > 0 {
		more := ""
		if n > tableLooksShown {
			more, some = fmt.Sprintf("; and %d more", n-tableLooksShown), some[:tableLooksShown]
		}
		says = append(says, "Check these first, since they're far from what a model knows by heart: "+strings.Join(some, "; ")+more+".")
	}
	return says
}

// unranked is what's said of things that aren't among the largest or the oldest only because no page gave the figure that decides
// it: the ten largest countries had come without the United States, and it stood only at the foot of the page. One that a model
// knows to be too small for it isn't named.
func (r *tableRun) unranked(in []*tableThing, out []tableLeft) (says []string) {
	k := r.p.rank
	if k < 0 || r.p.many == 0 {
		return nil
	}
	c := r.p.Columns[k]
	r.mu.Lock()
	defer r.mu.Unlock()
	var names []string
	for _, x := range out {
		if x.why != c.unranked() {
			continue
		}
		s := x.name
		if i := slices.IndexFunc(r.heart, func(h tableFar) bool { return h.gap && h.col == k && h.t.name == x.name }); i >= 0 {
			place, known := 1, r.heart[i].knows
			for _, a := range figuresOf(known, c.unit, pointForm)[:1] {
				for _, t := range in {
					if n := t.cells[k].Num; !r.p.up && n > c.amount(a) || r.p.up && n < c.amount(a) {
						place++
					}
				}
			}
			if place > len(in) {
				continue
			}
			s += fmt.Sprintf(" (a model puts it at %s, so it would be number %d)", strings.TrimSpace(known+" "+c.Unit), place)
		}
		names = append(names, s)
	}
	if len(names) == 0 {
		return nil
	}
	return []string{"Missing: " + andList(names) + ". No page that was read says " + map[bool]string{true: "its", false: "their"}[len(names) == 1] + " " + lowerFirstWord(c.Name) + ", and that decides which come first."}
}

// unranked is why something without that figure isn't in the table.
func (c *tableColumn) unranked() string {
	return fmt.Sprintf("no page that was read says its %s, and that decides which come first", lowerFirstWord(c.Name))
}

// asTimes says a proportion: "2.6 times", "one 1,000th of".
func asTimes(times float64) string {
	two := func(x float64) string { // to two figures
		if x < 10 {
			return strconv.FormatFloat(math.Round(10*x)/10, 'f', -1, 64)
		}
		by := math.Pow(10, math.Floor(math.Log10(x))-1)
		return fmtNum(int(math.Round(x/by) * by))
	}
	switch {
	case times >= 1:
		return two(times) + " times"
	case times < .1:
		return "one " + two(1/times) + "th of"
	}
	return strconv.Itoa(int(math.Round(100*times))) + " percent of"
}
