package main

import (
	"math"
	"slices"
	"strings"
)

// One figure for one column (hydra_table_rows.go). On Jan 1 2027 three of the highest mountains had their summit's height for that of their base
// camp as well: the reader had rightly said that no line has one, and the program, which goes by the words pages use for a column, had sent it to
// "Elevation: 8,586 m", where the column beside it had its figure from. So nobody is sent to what another column of the row has, and a figure that
// stands under another column's name, or that two were given from the same words, stays with the one it's said of. Words that speak of both, or
// of neither ("32B parameters", for all of them and for the active ones), are left alone.

// columnPlainWords are what a column's name may have in it that doesn't tell it from the next one, and columnMeasures what it measures, which tells
// it from that only where it has nothing else: "Base-camp altitude" is told from "Elevation" by the camp.
var (
	columnPlainWords = eventSet(`year years date dates day number amount value figure count name jahr jahre datum tag zahl anzahl wert annee jour nombre valeur ano anos fecha dia numero cantidad valor anno data giorno valore aantal jaar dag waarde quantidade`)
	columnMeasures   = eventSet(`height elevation altitude length width depth size area weight hohe lange breite tiefe grosse flache gewicht hauteur altitude longueur largeur profondeur taille superficie poids altura elevacion longitud anchura profundidad tamano peso altezza lunghezza larghezza profondita dimensione
	hoogte lengte breedte diepte grootte oppervlakte gewicht comprimento largura profundidade tamanho area`)
)

// measures is what a column of figures holds, the same for two that could take each other's: metres, dollars, a day. "" for one that none could.
func (c *tableColumn) measures() string {
	switch {
	case c.scored || c.axis() != 0:
		return ""
	case c.Kind == tableNumber:
		return "a figure of " + c.unit.of + " " + c.per
	case c.Kind == tableYear || c.Kind == tableDate:
		return "a time"
	}
	return ""
}

// ownWords is what of a column's name tells it from another one's: "basecamp" of "Base-Camp Altitude" beside "Elevation", "active" of "Active
// parameters" beside "Total parameters". Nothing for the height in feet beside the height in meters, nor for the "Deepest lake" that a plan now and then
// has beside the "Depth": that's one thing twice, and both have it from the same words (oneColumn).
func (p *tablePlan) ownWords(c, o *tableColumn) (own []string) {
	other := nameTokens(o.Name)
	var measure []string
	for _, w := range nameTokens(c.Name) {
		unit := tableUnitWords[w].known() || tableSigns[w].known() || slices.Contains(nameTokens(c.Unit), w)
		if len(w) < 2 || docStop[w] || columnPlainWords[w] || unit || p.kind[w] || firstsRe.MatchString(w) || slices.ContainsFunc(other, func(x string) bool { return sameStem(x, w) }) {
			continue
		}
		if columnMeasures[w] {
			measure = append(measure, w)
		} else {
			own = append(own, w)
		}
	}
	if len(own) == 0 {
		return measure
	}
	return own
}

// saysAll is whether some words have all of these in them, in some form.
func saysAll(words string, all []string) bool {
	in, run := nameTokens(words), squashed(words)
	return len(all) > 0 && !slices.ContainsFunc(all, func(w string) bool {
		return !slices.ContainsFunc(in, func(x string) bool { return sameStem(x, w) }) && !(len(w) > 4 && strings.Contains(run, w))
	})
}

// sameFigureAs is whether two cells of two columns that measure the same have one figure.
func (c *tableColumn) sameFigureAs(a tableCell, o *tableColumn, b tableCell) bool {
	if c.Kind != tableNumber {
		n := min(len(a.Value), len(b.Value))
		return n > 3 && a.Value[:n] == b.Value[:n]
	}
	base := func(c *tableColumn, n float64) float64 {
		if c.scale > 0 {
			n *= c.scale
		}
		if c.unit.known() && c.unit.times > 0 {
			n *= c.unit.times
		}
		return n
	}
	x, y := base(c, a.Num), base(o, b.Num)
	return math.Abs(x-y) <= .001*math.Abs(x)
}

// anothers is the column that a figure is said of, where it was taken for column k: it stands under that one's own name, or that one has it from the very
// same words. nil when it's k's own as far as a program can tell: the words name k, or the page is about it. A column that says which rows come
// first may well have another one's figure, and so may one that nobody asked for.
func (p *tablePlan) anothers(k int, cell tableCell, row func(int) tableCell, title string) *tableColumn {
	c := p.Columns[k]
	what := c.measures()
	if what == "" || k == p.rank || strings.TrimSpace(c.Asked) == "" {
		return nil
	}
	for j, o := range p.Columns {
		own := p.ownWords(c, o)
		if j == k || o.measures() != what || len(own) == 0 || saysAll(cell.Words+" "+title, own) {
			continue
		}
		has := row(j)
		same, its := !has.empty() && c.sameFigureAs(cell, o, has), p.ownWords(o, c)
		if cell.head != "" && saysAll(cell.head, append(slices.Clone(its), p.alike(c, o)...)) && (same || has.empty()) { // "Elevation: 8,586 m"
			return o
		}
		if same && len(its) > 0 && has.URL == cell.URL && has.Words == cell.Words && strings.TrimSpace(o.Asked) != "" && !c.standsTwice(cell) && p.fitsBetter(o, c, cell.Words, j < k) {
			return o
		}
	}
	return nil
}

// standsTwice is whether a cell's figure stands in its words more than once: of "Norland 2–2 Westland" one is the home side's and one the other's.
func (c *tableColumn) standsTwice(cell tableCell) bool {
	n := 0
	if c.Kind != tableNumber {
		for _, y := range yearsIn(cell.Words) {
			if strings.HasPrefix(cell.Value, y.String()) {
				n++
			}
		}
		return n > 1
	}
	for _, a := range figuresOf(cell.Words, c.unit, wordsForm(cell.Words)) {
		if x := c.amount(a); x == cell.Num || a.n == cell.Num {
			n++
		}
	}
	return n > 1
}

// alike is the words that both names have, and that say more than that it's a number.
func (p *tablePlan) alike(c, o *tableColumn) (both []string) {
	other := nameTokens(o.Name)
	for _, w := range nameTokens(c.Name) {
		if len(w) > 1 && !docStop[w] && !columnPlainWords[w] && slices.ContainsFunc(other, func(x string) bool { return sameStem(x, w) }) {
			both = append(both, w)
		}
	}
	return both
}

// fitsBetter is whether some words speak rather of column o than of c, which both have a figure from them. Of "32B parameters" neither the total nor
// the active ones are meant more than the other.
func (p *tablePlan) fitsBetter(o, c *tableColumn, words string, first bool) bool {
	x, y := saysAll(words, p.ownWords(o, c)), saysAll(words, p.ownWords(c, o))
	if x != y {
		return x
	}
	if in := nameTokens(words); slices.ContainsFunc(p.alike(c, o), func(w string) bool {
		return slices.ContainsFunc(in, func(x string) bool { return sameStem(x, w) })
	}) {
		return false
	}
	n := func(c *tableColumn) (n int) {
		for _, w := range nameTokens(words) {
			if c.words[w] {
				n++
			}
		}
		return n
	}
	if a, b := n(o), n(c); a != b {
		return a > b
	}
	return first
}

// hasAlready is whether another column of the row has what a line would give this one (k), so that nobody is sent there.
func (p *tablePlan) hasAlready(k int, cell tableCell, row func(int) tableCell, title string) bool {
	c := p.Columns[k]
	if k == p.rank || strings.TrimSpace(c.Asked) == "" {
		return false
	}
	if p.anothers(k, cell, row, title) != nil {
		return true
	}
	for j, o := range p.Columns {
		has := row(j)
		if j == k || has.empty() {
			continue
		}
		if own := p.ownWords(c, o); len(own) == 0 || saysAll(cell.Words+" "+title, own) {
			continue
		}
		switch what := c.measures(); {
		case what != "" && o.measures() == what:
			if c.sameFigureAs(cell, o, has) {
				return true
			}
		case c.Kind == tableWords && o.Kind == tableWords: // but "Location: Paris, France" has the country, too, where the city is Paris
			if x, y := squashed(has.Value), squashed(cell.Value); has.URL == cell.URL && strings.Contains(y, x) && 10*len(x) >= 8*len(y) {
				return true
			}
		}
	}
	return false
}
