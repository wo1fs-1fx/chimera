package main

import (
	"context"
	"math"
	"strconv"
	"strings"
	"testing"
)

// A model that knows the world says what it knows by heart, and what's far from it is named, in the reply and on the page. Nothing
// in the table is changed for it.
func TestFiguresThatLookWrongAreTold(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	p := &tablePlan{message: "countries with their area and when they were founded", Row: "Each row is one country.", One: "country", Columns: []*tableColumn{
		{Name: "Area", Kind: tableNumber, Unit: "km²", Asked: "area"}, {Name: "Founded", Kind: tableYear, Asked: "founded"}, {Name: "Capital", Kind: tableWords, Asked: "capital"}}}
	p.tidy()
	r := l.newTable(p)
	year := func(n int) tableCell {
		return tableCell{Value: strconv.Itoa(n), Num: float64(n), URL: "https://a.example/"}
	}
	word := tableCell{Value: "Port", URL: "https://a.example/"}
	r.things = []*tableThing{aRow("Norland", aFigure(44284254), year(1905), word), aRow("Sudland", aFigure(24000000), year(1867), word), aRow("Eastland", aFigure(25000000), year(1776), word),
		aRow("Westland", aFigure(500), year(1990), word), aRow("Midland", tableCell{}, year(2019), word)}
	says, asked := "", ""
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		asked = q.Words
		return says, nil, q.Title == tableLooksTitle
	}
	look := func(words string) ([]*tableThing, string) {
		says, r.heart = words, nil
		r.looksOver()
		in, _ := r.rows()
		r.first = r.checkFirst(in)
		return in, strings.Join(r.first, " ")
	}
	for _, c := range []struct{ says, want string }{
		{"I don't know any of them.", ""},
		{"1 | A: ? | B: ?\n2 | A: ?\n", ""},
		// what it has a little otherwise in mind is nothing, nor what's in other words the same
		{"1 | A: 40 million | B: 1910\n2. Sudland | A: 24,000,000 km² | B: 1870 (or 1871)\n**3** | A: 21000000 | B: 1776\n4 | A: 600", ""},
		// one figure and one year that are far off
		{"1 | A: 44284254 | B: 1905\n2 | A: 24000000 | B: 1867\n3 | A: 25000000 | B: 1776\n4 | A: about 12,000 | B: 1990\n5 | A: 9 | B: 1849\n9 | A: 7",
			"Check these first, since they're far from what a model knows by heart: Westland, Area: 500 km² (it knows about 12,000); Midland, Founded: 2019 (it knows 1849)."},
		// all of a column by the same: square miles taken for square kilometers
		{"1 | A: 17098246 | B: 1905\n2 | A: 9266409\n3 | A: 9.65 million\n4 | A: ?",
			"Check “Area” before you use it: its figures are about 2.6 times what a model knows by heart, so a unit may have been misread. For Norland it knows 17098246, and here stands 44,284,254 km²."},
		// three of its four, and the fourth is right
		{"1 | A: 17098246\n2 | A: 9266409\n3 | A: 9.65 million\n4 | A: 510",
			"Check “Area” before you use it: the figures for Norland, Sudland and Eastland are about 2.6 times what a model knows by heart, so a unit may have been misread. For Norland it knows 17098246, and here stands 44,284,254 km²."},
		// a single one, off by just what square miles are
		{"1 | A: 17098246\n2 | A: 24000000\n3 | A: 25000000\n4 | A: 510", "Check these first, since they're far from what a model knows by heart: Norland, Area: 44,284,254 km² (it knows 17098246)."},
		// half of them off, each by something else: it doesn't know these countries
		{"1 | A: 300\n2 | A: 24000000\n3 | A: 90\n4 | A: 77000", ""},
	} {
		if _, got := look(c.says); got != c.want {
			t.Errorf("%q\ngave %q\nnot  %q", c.says, got, c.want)
		}
	}
	// It isn't shown the figures, since it lets those pass that it's shown.
	if !strings.Contains(asked, "A = Area (km²)\nB = Founded\n1. Norland\n2. Sudland\n") || strings.Contains(asked, "44,284,254") || strings.Contains(asked, "Port") {
		t.Errorf("it was asked: %s", asked)
	}
	for times, want := range map[float64]string{2.59: "2.6 times", 3: "3 times", 1000: "1,000 times", 1012: "1,000 times", 0.001: "one 1,000th of", 0.3861: "39 percent of", 0.5: "50 percent of"} {
		if got := asTimes(times); got != want {
			t.Errorf("%v: %q, not %q", times, got, want)
		}
	}
	in, _ := look("1 | A: 17098246\n2 | A: 9266409\n3 | A: 9.65 million")
	if s := r.reply(in, nil, nil, true); !strings.Contains(s, "\n\n**Check “Area” before you use it:** its figures are about 2.6 times") || !strings.Contains(s, "| 44,284,254 |") {
		t.Errorf("the reply: %s", s)
	}
	if s := r.reply(in, nil, nil, false); strings.Contains(s, "before you use it") {
		t.Error("said before all rows are there")
	}
	page, err := r.page(in, nil, nil, true)
	if err != nil || !strings.Contains(page, "<h2>Check these first</h2>\n<p>Check “Area” before you use it") {
		t.Errorf("the page doesn't say it (%v)", err)
	}
	// Where the digits that a cell was taken from are what it has in mind, only in another unit or without their million, they're read
	// again. Another figure of the line isn't taken for it, whatever it knows.
	area := func(n float64, words string) tableCell {
		return tableCell{Value: plainFigure(n), Num: n, Words: words, URL: "https://a.example/", Was: "17,098,246 mi²"}
	}
	r.things[0].cells[0] = area(44284254, "Norland | Total (mi2): 17,098,246")
	r.things[1].cells[0] = area(24, "Sudland has an area of 24 (in millions of km²)")
	r.things[2].cells[0] = area(25000000, "Eastland covers 25,000,000 km², of which 9,650,000 km² are land")
	in, got := look("1 | A: 17098246\n2 | A: 24 million\n3 | A: 9.65 million")
	if a, b, c := in[0].cells[0], in[1].cells[0], in[2].cells[0]; a.Value != "17,098,246" || a.Num != 17098246 || a.Was != "" || b.Value != "24,000,000" || c.Num != 25000000 || r.n["cells read again"] != 2 {
		t.Errorf("%+v\n%+v\n%+v", a, b, c)
	}
	if got != "Check these first, since they're far from what a model knows by heart: Eastland, Area: 25,000,000 km² (it knows 9.65 million)." {
		t.Errorf("then it's said: %q", got)
	}
	if s := strings.Join(r.made(in), " "); !strings.Contains(s, "2 figures were read again in another unit, since a model had them in mind that way.") {
		t.Errorf("how it was made: %s", s)
	}
	// One of the largest that no page gives a figure for isn't in the table, and the reply says so. One that's too small anyway isn't named.
	r.p.many, r.p.rank, r.p.order, r.p.up = 3, 0, 0, false
	r.things = append(r.things, aRow("Outland", tableCell{}, year(1950), word))
	look("5 | A: 30000000\n6 | A: 100 | B: 1950")
	in, out := r.rows()
	in = r.chosen(in, &out)
	if s := strings.Join(r.unranked(in, out), "|"); s != "Missing: Midland (a model puts it at 30000000 km², so it would be number 1). No page that was read says its area, and that decides which come first." {
		t.Errorf("of what's missing it says %q", s)
	}
	r.heart = nil
	if s := strings.Join(r.unranked(in, out), "|"); s != "Missing: Midland and Outland. No page that was read says their area, and that decides which come first." {
		t.Errorf("and when nobody knows them %q", s)
	}
	r.p.many, r.p.rank = 0, -1
	// nobody is asked about a table without figures
	asked = ""
	r.p.Columns = r.p.Columns[2:]
	for _, t := range r.things {
		t.cells = t.cells[2:]
	}
	if r.looksOver(); asked != "" {
		t.Error("asked about words")
	}
}

// Four depths of lakes in feet were right, and a model had each of them some 1.7 times smaller in mind: no unit is off by that from feet.
func TestAFactorNoUnitHas(t *testing.T) {
	for _, x := range []struct {
		unit string
		by   float64
		said bool
	}{{"feet", 1.7, false}, {"feet", 1.609, false}, {"feet", 3.28, true}, {"feet", 1 / 3.28, true}, {"miles", 1.609, true}, {"square miles", 2.59, true}, {"square miles", 1.7, false}, {"USD", 1000, true}, {"USD", 2.59, false}, {"people", 1.6, false}, {"km/h", 1.609, true}} {
		p := &tablePlan{message: "lakes", Row: "Each row is one lake.", One: "lake", Columns: []*tableColumn{{Name: "Depth", Kind: tableNumber, Unit: x.unit}}}
		p.tidy()
		r := &tableRun{p: p}
		var in []*tableThing
		for i, n := range []float64{750, 210, 802, 988} {
			one := aRow([]string{"Huron", "Erie", "Ontario", "Iliamna"}[i], aFigure(n))
			now := *one
			now.orig = one
			in = append(in, &now)
			by := x.by * []float64{.98, 1, 1.02, 1.01}[i]
			r.heart = append(r.heart, tableFar{t: one, knows: plainFigure(math.Round(n / by)), times: by})
		}
		if got := strings.Join(r.checkFirst(in), " "); strings.Contains(got, "a unit may have been misread") != x.said || !x.said && got != "" {
			t.Errorf("%s, %v times: %q", x.unit, x.by, got)
		}
	}
}
