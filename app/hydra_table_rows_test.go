package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// What a program does with the rows of a table from the web once they're read (hydra_table_rows.go, hydra_table_out.go,
// hydra_table_says.go).

func aRow(name string, cells ...tableCell) *tableThing {
	t := &tableThing{name: name, names: []string{name}, by: map[string]bool{}}
	t.cells, t.read, t.got, t.belongs, t.doubts = cells, true, true, true, map[int]string{}
	(&tablePlan{}).settle(t)
	return t
}

func aFigure(n float64) tableCell {
	return tableCell{Value: plainFigure(n), Num: n, URL: "https://boats.example/a", How: tableOnce}
}

// A limit counts in the column's unit, whatever unit the message has it in, and only when the message has one.
func TestTheLimitsOfATable(t *testing.T) {
	for _, x := range []struct {
		message, unit string
		most          any
		out           string // the rows that are past it
		none          bool   // the message doesn't say it
	}{
		{"boats under 500 g", "grams", 500., "B C", false},
		{"boats under 1 kg", "grams", 1000., "C", false},
		{"boats under 1 kg", "grams", "1 kg", "C", false},
		{"boats under 2 pounds", "grams", 907., "C", false},
		{"light boats", "grams", 500., "", true},
	} {
		p := &tablePlan{message: x.message, One: "boat", Columns: []*tableColumn{{Name: "Weight", Kind: tableNumber, Unit: x.unit}}, Limits: []*tableLimit{{Column: "weight", Most: x.most}}}
		bad := slices.ContainsFunc(p.faults(), func(s string) bool { return strings.Contains(s, "isn't in the message") })
		p.tidy()
		if bad != x.none || len(p.Limits) > 0 == x.none {
			t.Errorf("%q with %v: %v, %d limits", x.message, x.most, bad, len(p.Limits))
			continue
		}
		r := &tableRun{p: p}
		var out []string
		for i, g := range []float64{440, 650, 1200} {
			if w := aRow(string(rune('A'+i)), aFigure(g)); r.beyond(w) != "" {
				out = append(out, w.name)
			}
		}
		if got := strings.Join(out, " "); got != x.out {
			t.Errorf("%q with %v leaves out %q instead of %q", x.message, x.most, got, x.out)
		}
	}
	if c := aColumn(tableNumber, "Weight", "grams"); c.withUnit("1,200") != "1,200 grams" || c.withUnit("1 kg") != "1 kg" {
		t.Error("a value with its unit")
	}
	p := &tablePlan{message: "models since October 2026", Columns: []*tableColumn{{Name: "Released", Kind: tableDate}}, Limits: []*tableLimit{{Column: "Released", Least: "2026-10-01"}}}
	p.tidy()
	r := &tableRun{p: p}
	if w := aRow("A", tableCell{}); !strings.Contains(r.beyond(w), "no page that was read says it") {
		t.Errorf("without its day: %q", r.beyond(w))
	}
	for day, in := range map[string]bool{"2026-10-01": true, "2026-10": true, "2026": true, "2026-09-30": false, "2025": false, "2026-11-02": true} {
		if w := aRow("A", tableCell{Value: day}); r.beyond(w) == "" != in {
			t.Errorf("%s: %q", day, r.beyond(w))
		}
	}
}

// A figure hundreds of times away from all the others goes to a second reader: more often than not it's in another unit.
func TestFiguresFarFromAllOthers(t *testing.T) {
	r := &tableRun{p: &tablePlan{Columns: []*tableColumn{aColumn(tableNumber, "Length", "meters"), aColumn(tableYear, "Year", "")}}}
	for i, n := range []float64{12, 15, 9, 22000, 18, .01, 11} {
		r.things = append(r.things, aRow(fmt.Sprint("Boat ", i), aFigure(n), tableCell{Value: "1990"}))
	}
	r.odd()
	for i, w := range r.things {
		if far := i == 3 || i == 5; far != slices.Contains(w.asks, 0) || far != (w.doubts[0] != "") || slices.Contains(w.asks, 1) {
			t.Errorf("%s with %s: %v %v", w.name, w.cells[0].Value, w.asks, w.doubts)
		}
	}
	r.things = r.things[1:5] // of so few nobody can say what's usual
	for _, w := range r.things {
		w.asks = nil
	}
	if r.odd(); slices.ContainsFunc(r.things, func(w *tableThing) bool { return len(w.asks) > 0 }) {
		t.Error("four figures were enough")
	}
}

// A plan that has one thing twice: the column goes, and with it nothing that only that one had.
func TestAColumnThatSaysTheSameAsAnother(t *testing.T) {
	make := func(second []float64) *tableRun {
		p := &tablePlan{message: "the four deepest lakes with their greatest depth, area and length", One: "lake", Many: "4", Columns: []*tableColumn{
			{Name: "Deepest lake", Kind: tableNumber, Unit: "feet"}, {Name: "Area", Kind: tableNumber, Unit: "acres"}, {Name: "Depth", Kind: tableNumber, Unit: "feet"}, {Name: "Length", Kind: tableNumber, Unit: "feet"}}}
		p.First.Column = "Deepest lake"
		p.tidy()
		r := &tableRun{l: &hydraLead{}, p: p}
		for i, x := range []float64{900, 800, 700, 600, 500} {
			r.things = append(r.things, aRow(fmt.Sprint("Lake ", i), aFigure(x), aFigure(40), aFigure(second[i]), aFigure(9000)))
		}
		r.things[4].cells[2] = tableCell{}
		return r
	}
	r := make([]float64{900, 800, 700, 600, 0})
	r.oneColumn()
	names := []string{}
	for _, c := range r.p.Columns {
		names = append(names, c.Name)
	}
	if strings.Join(names, ", ") != "Area, Depth, Length" || r.p.rank != 1 || r.p.order != 1 || len(r.things[4].cells) != 3 || r.things[4].cells[1].Value != "500" || r.things[0].cells[2].Value != "9,000" {
		t.Errorf("%v, by column %d, %+v", names, r.p.rank, r.things[4].cells)
	}
	in, out := r.rows()
	if in = r.chosen(in, &out); len(in) != 4 || in[0].name != "Lake 0" || len(out) != 1 || out[0].why != "Depth: 500 feet, and 4 others come before it" {
		t.Errorf("%d rows, left out %+v", len(in), out)
	}
	r = make([]float64{900, 800, 700, 600, 0})
	r.things[4].cells[2] = aFigure(501) // two pages may differ a little on one and the same thing
	if r.oneColumn(); len(r.p.Columns) != 3 || r.things[4].cells[1].Value != "501" {
		t.Errorf("%d columns", len(r.p.Columns))
	}
	r = make([]float64{900, 800, 710, 599, 0}) // but half of them don't
	if r.oneColumn(); len(r.p.Columns) != 4 {
		t.Error("a column is gone that says something else")
	}
}

// "The three deepest lakes": one that hardly anybody named is among them when a list says how deep it is.
func TestThoseThatComeFirstByAListsFigures(t *testing.T) {
	p := &tablePlan{message: "the three deepest lakes with their depth", One: "lake", Many: "3", First: tableFirstBy{"Depth", "most"}, Columns: []*tableColumn{{Name: "Depth", Kind: tableNumber, Unit: "feet", Asked: "depth", Look: []string{"deep"}}}}
	p.tidy()
	l := &hydraLead{}
	l.ctx, l.stop = context.WithCancel(context.Background())
	defer l.stop()
	r := &tableRun{l: l, p: p}
	var things []*tableThing
	put := func(name, fact string, named int) {
		x := &tableThing{name: name, by: map[string]bool{}}
		for i := range named {
			x.by[fmt.Sprint("model ", i)] = true
		}
		if fact != "" {
			x.facts = []tableLine{{fact, "https://lakes.example/list"}}
		}
		things = append(things, x)
	}
	put("Cedar", "Name: Cedar | Area: 9 acres | Depth: 100 ft", 3)
	put("Elk", "Name: Elk | Depth (ft): 90 | Area: 900 acres", 3)
	put("Gull", "", 3)
	put("Heron", "", 2)
	put("Pine", "Name: Pine | Maximum depth: 248 m (814 ft)", 1)
	put("Fern", "Name: Fern | Area: 5,000 acres", 1)
	var got []string
	for _, x := range r.nearest(slices.Clone(things), 4) {
		got = append(got, x.name)
	}
	if strings.Join(got, " ") != "Pine Cedar Elk Gull" {
		t.Errorf("%v", got)
	}
	if n, ok := r.ahead(things[4]); !ok || n != 814 {
		t.Errorf("%v %v", n, ok)
	}
	p.up = true // the shallowest
	if got := r.firstOnes(things); len(got) != 3 || got[0].name != "Elk" {
		t.Errorf("%d, %s first", len(got), got[0].name)
	}
	p.rank = -1
	if got := r.nearest(things, 2); got[0].name != "Cedar" || len(got) != 2 || len(r.firstOnes(things)) != 0 {
		t.Error("without a rank it's those that were named most")
	}
}

// Of more than were asked for those that were named most are in it, but none that says next to nothing while others say more.
func TestAsManyRowsAsWereAskedFor(t *testing.T) {
	r := &tableRun{p: &tablePlan{many: 3, rank: -1}}
	full := func(name string) *tableThing { return aRow(name, aFigure(1), aFigure(2), aFigure(3)) }
	in := []*tableThing{full("A"), aRow("B", aFigure(1), tableCell{}, tableCell{}), full("C"), aRow("D", aFigure(1), aFigure(2), tableCell{}), full("E")}
	var out []tableLeft
	var got []string
	for _, w := range r.chosen(in, &out) {
		got = append(got, w.name)
	}
	if strings.Join(got, "") != "ACD" || len(out) != 2 || out[0].name != "E" || out[1].name != "B" || !strings.Contains(out[0].why, "but 3 were asked for") {
		t.Errorf("%v, left out %+v", got, out)
	}
}

// One thing under two names, down to the page: one row. Two that only have a little alike stay two.
func TestOneThingUnderTwoNames(t *testing.T) {
	r := &tableRun{l: &hydraLead{}, p: &tablePlan{Columns: []*tableColumn{aColumn(tableNumber, "Weight", "grams"), aColumn(tableNumber, "Price", "US dollars")}}}
	other := aRow("Harbor X4", aFigure(1366.2), aFigure(1699))
	other.cells[1].URL = "https://boats.example/b"
	r.things = []*tableThing{aRow("Harbor X", aFigure(1366.2), aFigure(1699)), aRow("The Harbor X kit", aFigure(1366.2), aFigure(1699)), other, aRow("Lantern", aFigure(1366.2), aFigure(1699))}
	in, out := r.rows()
	if len(in) != 3 || len(out) != 1 || out[0].name != "The Harbor X kit" || out[0].why != "it's the same as Harbor X" {
		t.Errorf("%d rows, left out %+v", len(in), out)
	}
	// Three values from one page, and all alike: that page speaks of one thing, whatever both are called.
	r.p.Columns = append(r.p.Columns, aColumn(tableNumber, "People", ""))
	r.things = []*tableThing{aRow("Harbor Oil", aFigure(415.52), aFigure(4.75), aFigure(488019)), aRow("Norland Petroleum", aFigure(415.52), aFigure(4.75), aFigure(488019)), aRow("Elk Oil 2", aFigure(415.52), aFigure(4.75), aFigure(488019))}
	if in, out = r.rows(); len(in) != 2 || len(out) != 1 || out[0].name != "Norland Petroleum" {
		t.Errorf("%d rows, left out %+v", len(in), out)
	}
}

// What a sentence says has to stand in the lines it names, and what is the most of all in the counted ones.
func TestASentenceAgainstTheRows(t *testing.T) {
	r := &tableRun{p: &tablePlan{message: "boats with weight and year", Columns: []*tableColumn{aColumn(tableNumber, "Weight", "grams"), aColumn(tableYear, "Year", ""), aColumn(tableWords, "Hull", "")}}}
	row := func(name string, g float64, year, hull string) *tableThing {
		n, _ := strconv.Atoi(year)
		return aRow(name, aFigure(g), tableCell{Value: year, Num: float64(n)}, tableCell{Value: hull})
	}
	in := []*tableThing{row("Cedar Star", 440, "1990", "oak"), row("Elk Moon", 1200, "1990", "steel"), row("Gull Sun", 650, "2004", "oak")}
	facts := r.tableFacts(in)
	if want := []string{"The table has 3 rows.", "Weight: the smallest is 440 grams (Cedar Star), the largest is 1,200 grams (Elk Moon). 3 of 3 rows say it.", "Year: the earliest is 1990 (Cedar Star and Elk Moon), the latest is 2004 (Gull Sun). 3 of 3 rows say it.", "Hull: oak in 2 rows, steel in 1 row. 3 of 3 rows say it."}; !slices.Equal(facts, want) {
		t.Errorf("%q", facts)
	}
	lines := slices.Clone(facts)
	for _, x := range in {
		lines = append(lines, r.factRow(x))
	}
	for s, want := range map[string]string{
		"The heaviest is Elk Moon with 1,200 grams [2].":                "",
		"The three boats weigh between 440 and 1,200 grams [2].":        "", // how many there are everybody may say
		"Gull Sun weighs 650 grams [7].":                                "",
		"Gull Sun weighs 660 grams [7].":                                "660 grams isn't in line 7",
		"The heaviest is Elk Moon [6].":                                 `"heaviest" needs one of the counted lines, 1 to 4`,
		"Two boats are from 1990 [2].":                                  "1990 isn't in line 2",
		"Four boats have a hull of oak [4].":                            `"four" isn't in line 4`,
		"Harbor Queen weighs 650 grams [7].":                            `"Queen" isn't in line 7`,
		"Elk Moon weighs 1,200 grams.":                                  "it names no line",
		"Elk Moon weighs 1,200 grams [12].":                             "there is no line 12",
		"Both Cedar Star and Elk Moon came out in 1990 [3, 5].":         "",
		"Of the three, two have a hull of oak and one of steel [4, 5].": "",
	} {
		if got := holdsSentence(s, lines, len(facts), r.p.message); got != want {
			t.Errorf("%s\n%q instead of %q", s, got, want)
		}
	}
	// In German every noun has a capital, and a thousand its point.
	size := []string{"The table has 16 rows.", "Größe: the smallest is 30.1 km² (Jasmund), the largest is 4,410 km² (Elchwatt). 16 of 16 rows say it."}
	for s, want := range map[string]string{
		"Der größte Park ist das Elchwatt mit 4.410 Quadratkilometern [2].": "",
		"Der kleinste Park ist Jasmund mit 30,1 Quadratkilometern [2].":     "",
		"Der größte Park ist das Elchwatt mit 4.420 Quadratkilometern [2].": "4.420 Quadratkilometern isn't in line 2",
		"Der größte Park ist mit 4.410 km² Bergheim [2].":                   `"Bergheim" isn't in line 2`,
	} {
		if got := holdsSentence(s, size, 2, "Eine Tabelle der Nationalparks mit ihrer Größe"); got != want {
			t.Errorf("%s\n%q instead of %q", s, got, want)
		}
	}
	// What stands in a thing's own row may be said of it, whatever lines somebody names.
	if s := "Elk Moon of 1990 is the heaviest at 1,200 grams [2]."; holdsSentence(s, lines, len(facts), r.p.message) != "1990 isn't in line 2" || holdsSentence(s, lines, len(facts), r.p.message, r.factRow(in[1])) != "" {
		t.Error("its own row doesn't count")
	}
	// Sentences in one paragraph are held one by one.
	if got := saidSentences("Let me see.\n- Gull Sun [6]\n- Elk Moon [7] = [8]\nCedar Star [5]. Elk Moon [7]."); len(got) > 0 {
		t.Errorf("names are no sentences: %q", got)
	}
	got := saidSentences("The boats weigh 440 grams or more [2]. Two are of oak [4, 5], and one is of steel [6]. Half of them [2] weigh 650 grams or less [2].\n- **Gull Sun** is the newest [3].\nThat's it.")
	if want := []string{"The boats weigh 440 grams or more [2].", "Two are of oak [4, 5], and one is of steel [6].", "Half of them [2] weigh 650 grams or less [2].", "Gull Sun is the newest [3]."}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	// What a model only thinks about them is none, and neither is a list of the lines. Where they have their place, only that counts.
	for text, want := range map[string]string{
		"I need to look at the rows carefully.\n- [1]: 3 rows\n- [2]: Weight stats (smallest 440, Cedar Star, largest 1,200, Elk Moon)\n- [5]-[7]: The three rows of boats": "",
		"Let me work through it.\nSo what is the largest needs to come from [2].\nThe heaviest is Elk Moon with 1,200 grams [2].":                                           "",
		"Let me think. The heaviest needs to come from [2].\n\n**SENTENCES:**\nThe heaviest is Elk Moon with 1,200 grams [2].\nEND\nEach of them rests on one line [2].":    "The heaviest is Elk Moon with 1,200 grams [2].",
		"The heaviest is Elk Moon with 1,200 grams, and all three are of oak or steel [2, 4]–[7].":                                                                          "The heaviest is Elk Moon with 1,200 grams, and all three are of oak or steel [2, 4, 7].",
		"SENTENCES\nThe heaviest is Elk Moon with 1,200 grams, and all three are of oak or steel. [2, 4–7]\n\nEND":                                                          "The heaviest is Elk Moon with 1,200 grams, and all three are of oak or steel. [2, 4, 7]",
	} {
		if got := strings.Join(saidSentences(text), "|"); got != want {
			t.Errorf("%q\ngives %q", text, got)
		}
	}
	if why := holdsSentence("[2]: Weight stats, the smallest and the largest", lines, len(facts), r.p.message); why == "" {
		t.Error("a line's name in front makes a sentence")
	}
	if s := []string{"They weigh from 440 grams to 1,200 (Elk Moon)."}; !saidAgain("Their weight runs from 440 to 1,200 grams", s) || saidAgain("Half of them weigh from 440 to 650 grams", s) || saidAgain("Elk Moon weighs 1,200 grams", s) {
		t.Error("what was said once is said again")
	}
	if got := r.ownFigures("Gull Sun and Cedar Star both weigh 440 grams", in); got != "Gull Sun" {
		t.Errorf("%q", got)
	}
	if got := r.ownFigures("Gull Sun weighs 650 grams, Cedar Star 440", in); got != "" {
		t.Errorf("%q", got)
	}
}

// Of what a model writes over a table only sentences about the table are shown, each as it wrote it: not where they begin, not a mark that
// stood between two lines' numbers, and not what it thought of them.
func TestWhatIsSaidOverATable(t *testing.T) {
	for _, x := range []struct{ first, again, want string }{
		{"SENTENCES: The largest is Red Canyon with 1,366.2 km² [2].\nEND", "", "The largest is Red Canyon with 1,366.2 km²."},
		{"**SENTENCES:**\nThe largest is Red Canyon with 1,366.2 km² [2], [1].\nElk Canyon was founded in 1929 [4] and [2].\nEND", "", "The largest is Red Canyon with 1,366.2 km².|Elk Canyon was founded in 1929."},
		{"SENTENCES\nWait, I have to check the largest against [2].\nIt holds, so I can keep it as it stands [2].\nThe largest is Red Canyon with 1,366.2 km² [2].\nThe smallest is Elk Canyon with 145.02 km² [2].\nEND", "", "The largest is Red Canyon with 1,366.2 km².|The smallest is Elk Canyon with 145.02 km²."},
		{"SENTENCES\nLe plus grand est Red Canyon avec 1 366,2 km² [2].\nElk Canyon fait 145,02 km² [2].\nEND", "", "Le plus grand est Red Canyon avec 1 366,2 km².|Elk Canyon fait 145,02 km²."},
		{"I only need the counted lines for this, [2] and [3].", "SENTENCES\nThe largest is Red Canyon with 1,366.2 km² [2].\nEND", "The largest is Red Canyon with 1,366.2 km²."},
		{"Let me think about it for a while.", "I'm still thinking about [2].", ""},
	} {
		l, m := tableLead(t)
		asked := 0
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if asked++; asked == 1 {
				return x.first, nil, true
			}
			return x.again, nil, true
		}
		p := &tablePlan{message: "national parks with size and year", One: "park", Columns: []*tableColumn{aColumn(tableNumber, "Size", "km²"), aColumn(tableYear, "Founded", "")}}
		p.tidy()
		r := l.newTable(p)
		year := func(y float64) tableCell { return tableCell{Value: fmt.Sprint(y), Num: y} }
		in := []*tableThing{aRow("Red Canyon", tableCell{Value: "1,366.2", Num: 1366.2}, year(1964)), aRow("Elk Canyon", tableCell{Value: "145.02", Num: 145.02}, year(1929)), aRow("Cedar Ridge", tableCell{Value: "593.26", Num: 593.26}, year(1932))}
		if got := strings.Join(r.says(in), "|"); got != x.want {
			t.Errorf("%q\nand then %q\nis shown as %q\nand not as %q", x.first, x.again, got, x.want)
		}
	}
}

// Two columns that the message asks for both stay, however much alike they are: the few rows in which they differ are why
// somebody asks.
func TestTwoColumnsTheMessageWants(t *testing.T) {
	p := &tablePlan{message: "open AI models with their total and their active parameters", One: "model", Columns: []*tableColumn{{Name: "Total parameters", Asked: "total parameters", Kind: tableNumber, Unit: "billion"}, {Name: "Active parameters", Asked: "active parameters", Kind: tableNumber, Unit: "billion"}}}
	p.tidy()
	r := &tableRun{l: &hydraLead{}, p: p}
	for i, x := range [][2]float64{{7, 7}, {14, 14}, {32, 32}, {70, 70}, {671, 37}} {
		r.things = append(r.things, aRow(fmt.Sprint("Harbor ", i), aFigure(x[0]), aFigure(x[1])))
	}
	if r.oneColumn(); len(r.p.Columns) != 2 || len(r.things[4].cells) != 2 {
		t.Errorf("%q is left, with %s in the last row", r.p.Columns[0].Name, r.things[4].cells[0].Value)
	}
}

// A page about many says the same of several, each in a row of its own: a cat from Norland with long hair isn't the other one from
// there. Only what a page says of itself is said of one thing.
func TestWhatAPageSaysOfMany(t *testing.T) {
	r := &tableRun{l: &hydraLead{}, p: &tablePlan{Columns: []*tableColumn{aColumn(tableWords, "Origin", ""), aColumn(tableWords, "Body", ""), aColumn(tableWords, "Coat", "")}}}
	cat := func(name string) *tableThing {
		line := "Breed: " + name + " | Origin: Norland | Body: sturdy | Coat: long"
		c := func(v string) tableCell {
			return tableCell{Value: v, Words: line, URL: "https://cats.example/all", How: tableOnce}
		}
		return aRow(name, c("Norland"), c("sturdy"), c("long"))
	}
	r.things = []*tableThing{cat("Fern Longhair"), cat("Moor Longhair"), cat("Ragtail"), cat("Mossback")}
	if in, out := r.rows(); len(in) != 4 || len(out) > 0 {
		t.Errorf("of four cats there are %d, left out %+v", len(in), out)
	}
	for _, x := range r.things { // the same from a page about one
		for k := range x.cells {
			x.cells[k].Words = []string{"It comes from Norland.", "Body: sturdy", "Coat: long"}[k]
		}
	}
	if in, _ := r.rows(); len(in) != 1 {
		t.Errorf("one cat under four names has %d rows", len(in))
	}
}

// A plan may take a limit from the message as it stands there, or write it out. It counts in the column's measure all the same.
func TestALimitInTheMessagesMeasure(t *testing.T) {
	for _, x := range []struct {
		message, unit, limit string
		in, out              float64
	}{
		{"All makers with a revenue of more than 50 billion dollars", "billion US dollars", `"least": 50000000000, "most": null, "asked": "more than 50 billion dollars"`, 394, 12},
		{"All makers with a revenue of more than 50 billion dollars", "billion US dollars", `"least": 50, "most": null, "asked": "more than 50 billion dollars"`, 394, 12},
		{"All makers with a revenue of more than 50 billion dollars", "US dollars", `"least": 50, "most": null, "asked": ""`, 394e9, 12e9},
		{"All films that made over $500 million", "million US dollars", `"least": "500000000", "most": null, "asked": "over $500 million"`, 1200, 80},
		{"All hills higher than 14,000 feet", "m", `"least": 14000, "most": null, "asked": "higher than 14,000 feet"`, 4401, 3000},
		{"All hills higher than 14,000 feet", "m", `"least": 4267, "most": null, "asked": "higher than 14,000 feet"`, 4401, 3000},
		{"All laptops with 3 ports under 3 lbs", "kg", `"least": null, "most": 3, "asked": "under 3 lbs"`, 1.2, 2.5},
		{"All laptops with 3 ports under 3 lbs", "ports", `"least": 3, "most": null, "asked": "with 3 ports"`, 3, 2},
		{"All boats under 1 kg", "grams", `"least": null, "most": 1000, "asked": "under 1 kg"`, 900, 1200},
	} {
		p, bad := readTablePlan(fmt.Sprintf(`{"title": "T", "row": "Each row is one of these things.", "one": "thing", "belongs": ["it is one"], "out": [], "many": 0, "listed": [], "subject": "other", "columns": [{"name": "Amount", "asked": "", "kind": "number", "unit": %q, "counts": "the newest", "look": ["amount"]}], "limits": [{"column": "Amount", %s}], "order": "", "corners": [], "lists": [], "searches": []}`, x.unit, x.limit), x.message)
		if p == nil || len(p.Limits) != 1 {
			t.Fatalf("%q with %s: %q", x.message, x.limit, bad)
		}
		r := &tableRun{p: p}
		if why := r.beyond(aRow("In", aFigure(x.in))); why != "" {
			t.Errorf("%q with %s: %s", x.message, x.limit, why)
		}
		if r.beyond(aRow("Out", aFigure(x.out))) == "" {
			t.Errorf("%q with %s: %v %s is in it", x.message, x.limit, x.out, x.unit)
		}
	}
}

// A river has a source and a museum a website. Where the message asks for it, that's a column like any other, and the table's own
// links stand under another word. "With sources" means these.
func TestTheSourceOfARiver(t *testing.T) {
	plan := func(name, asked, counts, look string) string {
		return fmt.Sprintf(`{"title": "T", "row": "Each row is one of these things.", "one": "thing", "belongs": ["it is one"], "out": [], "many": 0, "listed": [], "subject": "other", "columns": [{"name": "Length", "asked": "length", "kind": "number", "unit": "km", "counts": "all of it"}, {"name": %q, "asked": %q, "kind": "words", "counts": %q, "look": [%q]}], "limits": [], "order": "", "corners": [], "lists": [], "searches": []}`, name, asked, counts, look)
	}
	for _, x := range []struct {
		message, name, asked, counts, look string
		stays                              bool
	}{
		{"All rivers with their length, source and mouth", "Source", "source", "where it rises, as the page says", "source", true},
		{"All rivers with their length, source and mouth", "Source", "source", "the lake or region", "source", true},
		{"All museums with their length and website", "Website", "website", "the address of its own website", "website", true},
		{"All rivers with their length, with sources", "Sources", "with sources", "the web pages the figures were taken from", "source", false},
		{"All rivers with their length", "Source", "", "the page", "source", false},
		{"All rivers with their length and a link", "Link", "a link", "the link to its page", "link", false},
	} {
		if p, bad := readTablePlan(plan(x.name, x.asked, x.counts, x.look), x.message); p == nil || len(p.Columns) == 2 != x.stays {
			t.Errorf("%q, a column %s (%s): it stays: %v, and whoever planned is told %q", x.message, x.name, x.counts, !x.stays, bad)
		}
	}
	p, _ := readTablePlan(plan("Source", "source", "where it rises", "source"), "All rivers with their length and source")
	if len(p.Columns) != 2 {
		return
	}
	r := &tableRun{l: &hydraLead{}, p: p}
	r.l.ctx, r.l.stop = context.WithCancel(context.Background())
	defer r.l.stop()
	in := []*tableThing{aRow("Elk", aFigure(2850), tableCell{Value: "Moor Hills", URL: "https://rivers.example/elk"})}
	if s := r.reply(in, nil, nil, true); !strings.Contains(s, "| Length (km) | Source | Page |") || !strings.Contains(s, "| Elk | 2,850 | Moor Hills | [") {
		t.Error(s)
	}
	if s := string(r.csv(in)); !strings.Contains(s, "Length (km),Source,Page\n") {
		t.Error(s)
	}
}

// Of figures that are results of different tests none is the largest, and they have no average. A column of its own for a test has both.
func TestFiguresOfDifferentTests(t *testing.T) {
	words := func(s string) tableCell { return tableCell{Value: s, URL: "https://a.example/"} }
	cols := func() []*tableColumn {
		return []*tableColumn{{Name: "Benchmark", Kind: tableWords, Asked: "benchmarks", Counts: "its name"}, {Name: "Sailing Score", Kind: tableNumber, Unit: "points", Asked: "benchmarks", Counts: "the score it has"},
			{Name: "HTX Sprint", Kind: tableNumber, Unit: "points", Asked: "benchmarks", Counts: "its result"}, {Name: "Weight", Kind: tableNumber, Unit: "kg", Asked: "weight", Counts: "its weight"}}
	}
	rows := func(tests ...string) (in []*tableThing) {
		for i, x := range [][3]float64{{.72, 61, 300}, {2950, 72, 410}, {38.5, 83, 520}} {
			in = append(in, aRow([]string{"Elk 5", "Fern 2", "Moor 9"}[i], words(tests[i]), aFigure(x[0]), aFigure(x[1]), aFigure(x[2])))
		}
		return in
	}
	for _, x := range []struct {
		tests []string
		mixed bool
	}{{[]string{"HTX", "Regatta", "Reed Cup"}, true}, {[]string{"HTX", "", "HTX"}, true}, {[]string{"HTX", "HTX", "HTX"}, false}} {
		p := &tablePlan{message: "compare boats by benchmarks and weight", One: "boat", Columns: cols()}
		p.tidy()
		r := &tableRun{l: &hydraLead{}, p: p}
		in := rows(x.tests...)
		facts := strings.Join(r.tableFacts(in), "\n")
		if strings.Contains(facts, "Sailing Score: the smallest") == x.mixed || strings.Contains(facts, "Sailing Score: 3 of 3 rows have one. They're results of different tests") != x.mixed ||
			!strings.Contains(facts, "HTX Sprint: the smallest is 61 points (Elk 5), the largest is 83 points (Moor 9)") || !strings.Contains(facts, "Weight: the smallest is 300 kg (Elk 5), the largest is 520 kg (Moor 9)") {
			t.Errorf("with %q it's counted: %s", x.tests, facts)
		}
	}
	// And no sentence says it all the same.
	for said, want := range map[string]string{
		"The highest sailing score is that of Fern 2 with 2,950 [2].":                 "",
		"The sailing scores of Elk 5 and Fern 2 run from 0.72 to 2,950 [2].":          "",
		"The heaviest boat is Moor 9 at 520 kg [4].":                                  "The heaviest boat is Moor 9 at 520 kg.",
		"In the HTX Sprint the best result is that of Moor 9 with 83 points [3].":     "In the HTX Sprint the best result is that of Moor 9 with 83 points.",
		"Fern 2 has a sailing score of 2,950 in the Regatta [6].":                     "Fern 2 has a sailing score of 2,950 in the Regatta.",
		"All 3 boats have a sailing score, each of them in another benchmark [1, 2].": "All 3 boats have a sailing score, each of them in another benchmark.",
	} {
		if got := saidOver(t, "compare boats by benchmarks and weight", "boat", cols(), rows("HTX", "Regatta", "Reed Cup"), "SENTENCES:\n"+said+"\nEND"); got != want {
			t.Errorf("%q is shown as %q", said, got)
		}
	}
}

// A table of which less than half is there says so before anything else. What every row has, its day and its side, counts for nothing there.
func TestATableThatIsHalfEmpty(t *testing.T) {
	p, _ := readTablePlan(boatPlan("Each row is one boat.", `"a sailing boat", "or a motor boat"`, "", boatsAlike), boatMessage)
	r := &tableRun{l: &hydraLead{}, p: p}
	r.l.ctx, r.l.stop = context.WithCancel(context.Background())
	defer r.l.stop()
	none, day, kind := tableCell{}, tableCell{Value: "2026-05-04"}, tableCell{Value: "sailing"}
	in := []*tableThing{aRow("Elk 5", kind, aFigure(61.5), none, day), aRow("Fern 2", kind, none, none, day), aRow("Moor 9", kind, aFigure(70), none, day)}
	const thin = "Less than half of what you asked for could be found: 2 of 6 cells. For the rest, no page that was read says it."
	if s := r.reply(in, nil, []string{"The best is Moor 9."}, true); !strings.HasPrefix(s, thin+" The best is Moor 9.\n\n| Boat |") || strings.Contains(s, "cells are empty") {
		t.Error(s)
	}
	if s := r.reply(in, nil, nil, true); !strings.HasPrefix(s, thin+"\n\n| Boat |") {
		t.Error(s)
	}
	if s := r.reply(in, nil, nil, false); !strings.HasPrefix(s, "| Boat |") { // it's still growing
		t.Error(s)
	}
	in[1].cells[1] = aFigure(65)
	if s := r.reply(in, nil, []string{"The best is Moor 9."}, true); !strings.HasPrefix(s, "The best is Moor 9.\n\n") || !strings.Contains(s, "3 cells are empty: no page that was read says it.") {
		t.Error(s)
	}
}
