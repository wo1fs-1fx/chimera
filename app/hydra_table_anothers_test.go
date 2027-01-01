package main

import (
	"strings"
	"testing"
)

// One figure for one column (hydra_table_anothers.go). The lines are those of Wikipedia's article on Kangchenjunga as a reader had them on Jan 1 2027.

// peaks is the table that a page on ten mountains asked for, as a model planned it.
func peaks(t *testing.T) *tablePlan {
	p, bad := readTablePlan(`{"title": "Iconic peaks", "row": "Each row is one peak.", "one": "Peak", "belongs": ["one of the ten peaks named in the message"], "out": [], "many": 0, "listed": [], "subject": "other",
 "columns": [{"name": "Elevation", "asked": "exact elevation in meters", "kind": "number", "unit": "meters", "counts": "the summit elevation above sea level in meters", "look": ["elevation", "metres", "height", "altitude", "summit elevation"]},
 {"name": "First Ascent Year", "asked": "first ascent year", "kind": "year", "counts": "the year of the first confirmed ascent", "look": ["first ascent", "first climbed"]},
 {"name": "First Ascent Climbers", "asked": "climbers", "kind": "words", "counts": "the names of those who reached the summit first", "look": ["first ascent", "climbers"]},
 {"name": "Base-Camp Altitude", "asked": "base-camp altitude in meters", "kind": "number", "unit": "meters", "counts": "the elevation above sea level in meters of the main base camp", "look": ["base camp", "basecamp", "altitude", "elevation"]}],
 "limits": [], "first": {"column": "", "by": "most"}, "order": "", "corners": [], "lists": ["List of highest mountains on Earth"], "searches": []}`,
		"A table of the 10 iconic peaks: exact elevation in meters, first ascent year and climbers, base-camp altitude in meters.")
	if p == nil || len(p.Columns) != 4 {
		t.Fatalf("no plan: %q", bad)
	}
	return p
}

var peakLines = []string{
	"3rd-highest mountain on Earth",
	"Elevation: 8,586 m (28,169 ft) Ranked 3rd",
	"Location: Taplejung District in Nepal Mangan district in Sikkim, India",
	"First ascent: 25 May 1955 by Joe Brown and George Band on the 1955 British Kangchenjunga expedition",
	"Kangchenjunga is the third-highest mountain in the world. Its summit lies at 8,586 m (28,169 ft) in a section of the Himalayas.",
	"The first ascent expedition made six camps above their base camp, two below the Shelf, two on it, and two above it.",
}

// Whoever rightly says that no line has the height of the base camp isn't sent to that of the summit, which the column beside it has.
func TestNobodyIsSentToAnotherColumnsFigure(t *testing.T) {
	newTableWorld(t)
	const right = "BELONGS: yes\n1: 8,586 m [2]\n2: 1955 [4]\n3: Joe Brown and George Band [4]\n4: NOT THERE"
	cells, back := reading(t, peaks(t), "Kangchenjunga", peakLines, right, strings.Replace(right, "4: NOT THERE", "4: 8,586 m [2]", 1))
	if len(back) > 0 || !cells[3].empty() || cells[0].Value != "8,586" || cells[1].Value != "1955" {
		t.Errorf("it was told %q, and the row is %+v", back, cells)
	}
	// Nor where the plan doesn't say which words of the message asked for the base camp.
	p := peaks(t)
	p.Columns[3].Asked = ""
	if _, back = reading(t, p, "Kangchenjunga", peakLines, right, strings.Replace(right, "4: NOT THERE", "4: 8,586 m [2]", 1)); len(back) > 0 {
		t.Errorf("for a column nobody asked for in so many words it was told %q", back)
	}
	// Also where that one has its own from another line, and where it has none itself.
	for _, first := range []string{"8,586 m [5]", "NOT THERE"} {
		cells, back = reading(t, peaks(t), "Kangchenjunga", peakLines, strings.Replace(right, "8,586 m [2]", first, 1))
		if len(back) > 0 && strings.Contains(back[0], "4 (NOT THERE)") || !cells[3].empty() {
			t.Errorf("with %q for the elevation it was told %q", first, back)
		}
	}
	// Whoever passes a column's own heading over is still sent to it: here the summit's height, and a base camp's.
	cells, back = reading(t, peaks(t), "Kangchenjunga", append([]string{"Base camp: 5,143 m"}, peakLines...), "BELONGS: yes\n1: NOT THERE\n2: 1955 [5]\n3: Joe Brown and George Band [5]\n4: NOT THERE", "1: 8,586 m [3]\n4: 5,143 m [1]")
	if len(back) != 1 || !strings.Contains(back[0], "1 (NOT THERE): line 3 has the heading of this column and says: Elevation: 8,586 m") || !strings.Contains(back[0], "4 (NOT THERE): line 1 has the heading of this column") || cells[3].Value != "5,143" {
		t.Errorf("it was told %q, and the base camp is at %q", back, cells[3].Value)
	}
}

// A figure under one column's name is that one's, whoever gave it to two. It goes back once, and if it comes again the cell stays empty.
func TestOneFigureForTwoColumns(t *testing.T) {
	newTableWorld(t)
	const twice = "BELONGS: yes\n1: 8,586 m [2]\n2: 1955 [4]\n3: Joe Brown and George Band [4]\n4: 8,586 m [2]"
	cells, back := reading(t, peaks(t), "Kangchenjunga", peakLines, twice, "4: 8,586 m [2]")
	if len(back) != 1 || !strings.Contains(back[0], `4 ("8,586"): that line says it of "Elevation", which is another column.`) || strings.Contains(back[0], "\n1 (") || cells[0].Value != "8,586" || !cells[3].empty() {
		t.Errorf("it was told %q, and the row is %+v", back, cells)
	}
	// A line that says both gives both, and so does a page about the camp.
	cells, back = reading(t, peaks(t), "Kangchenjunga", []string{"Kangchenjunga: its summit has an elevation of 8,586 m and its base camp one of 5,143 m."}, "BELONGS: yes\n1: 8,586 m [1]\n2: NOT THERE\n3: NOT THERE\n4: 5,143 m [1]")
	if len(back) > 0 || cells[0].Value != "8,586" || cells[3].Value != "5,143" {
		t.Errorf("a line with both: it was told %q, and the row is %+v", back, cells)
	}
	p := peaks(t)
	row := func(k int) tableCell { return tableCell{} }
	cell := tableCell{Value: "5,143", Num: 5143, Words: "Elevation: 5,143 m", head: "Elevation", URL: "https://a.example/camp"}
	if p.anothers(3, cell, row, "Kangchenjunga Base Camp (a.example)") != nil || p.anothers(3, cell, row, "Kangchenjunga (a.example)") == nil {
		t.Error("whose figure it is doesn't go by what the page is about")
	}
}

// What a sentence says may be for two: all on board died, a war began and ended in one year, and a flight was over the day it began.
func TestASentenceForTwoColumns(t *testing.T) {
	newTableWorld(t)
	for _, x := range []struct {
		one, line, a, b, says, want string
	}{
		{"plane crash", "The crash killed all 176 occupants.", "Occupants|number|people", "Fatalities|number|people", "176", "176"},
		{"war", "The Moor War was fought from April to September 1897.", "Start year|year", "End year|year", "1897", "1897"},
		{"battle", "The battle was fought on 18 June 1815.", "Start date|date", "End date|date", "18 June 1815", "1815-06-18"},
		{"mission", "It flew on 5 May 1961 and came down in the sea after 15 minutes.", "Launch date|date", "Landing date|date", "5 May 1961", "1961-05-05"},
		{"tower", "It was built in 1931 in only ten months.", "Construction started|year", "Completed|year", "1931", "1931"},
	} {
		p := aPlanOf(t, "They with "+x.a+" and "+x.b, x.one, "Each row is one "+x.one+".", []string{"it is one"}, x.a, x.b)
		cells, back := reading(t, p, "Moor", []string{x.line}, "BELONGS: yes\n1: "+x.says+" [1]\n2: "+x.says+" [1]", "2: NOT THERE")
		if len(back) > 0 || cells[0].Value != x.want || cells[1].Value != x.want {
			t.Errorf("%q: it was told %q, and the row is %+v", x.line, back, cells)
		}
	}
}

// Where two columns want one and the same, or nobody can tell, both keep it: a plan now and then has one thing twice, a dense model has all its
// parameters active, and a height in feet is one in meters.
func TestTwoColumnsThatMayHaveOneFigure(t *testing.T) {
	column := func(name, unit string) *tableColumn {
		return &tableColumn{Name: name, Asked: name, Kind: tableNumber, Unit: unit, Counts: "as it stands there"}
	}
	for _, x := range []struct {
		one, line string
		a, b      *tableColumn
		n         float64
		other     bool
	}{
		{"lake", "Max depth: 1,486 ft", column("Deepest lake", "feet"), column("Depth", "feet"), 1486, false},
		{"lake", "Max depth: 1,486 ft", column("Depth", "feet"), column("Deepest lake", "feet"), 1486, false},
		{"lake", "351 m (1,152 ft)", column("Depth", "feet"), column("Deepest lake", "feet"), 1152, false},
		{"model", "It's a dense model with 32B parameters.", column("Active parameters", "billion"), column("Total parameters", "billion"), 32, false},
		{"model", "Total parameters: 671B", column("Active parameters", "billion"), column("Total parameters", "billion"), 671, true},
		{"mountain", "Elevation: 14,440 ft (4,401 m)", column("Height in meters", "meters"), column("Height in feet", "feet"), 4401.3, false},
		{"bridge", "Length: 1,280 m", column("Main span", "m"), column("Length", "m"), 1280, true},
		{"lake", "Max depth: 1,486 ft", column("Mean depth", "feet"), column("Max depth", "feet"), 1486, true},
		{"company", "Revenue: $4.2 billion", column("Profit", "billion US dollars"), column("Revenue", "billion US dollars"), 4.2, true},
		{"company", "Revenue: $4.2 billion", column("Revenue", "billion US dollars"), column("Profit", "billion US dollars"), 4.2, false},
		{"match", "Norland 2–2 Westland, before 41,000 people", column("Home goals", "goals"), column("Away goals", "goals"), 2, false},
		{"match", "Norland 2–2 Westland, before 41,000 people", column("Away goals", "goals"), column("Home goals", "goals"), 2, false},
		{"park", "It is 10 x 10 km large.", column("Width", "km"), column("Length", "km"), 10, false},
	} {
		p := &tablePlan{message: x.a.Name + " and " + x.b.Name, One: x.one, Columns: []*tableColumn{x.a, x.b}}
		p.tidy()
		cell := func(n float64) tableCell {
			label, _, _ := strings.Cut(x.line, ": ")
			if label == x.line {
				label = ""
			}
			return tableCell{Value: plainFigure(n), Num: n, Words: x.line, URL: "https://a.example/", head: label}
		}
		beside := x.n
		if x.b.Unit == "feet" && x.a.Unit == "meters" {
			beside = 14440
		}
		for k := range 2 { // whichever of the two comes first
			if k == 1 {
				p = &tablePlan{message: p.message, One: x.one, Columns: []*tableColumn{x.b, x.a}}
				p.tidy()
			}
			if o := p.anothers(k, cell(x.n), func(int) tableCell { return cell(beside) }, ""); (o != nil) != x.other {
				t.Errorf("%q for %q beside %q: it's another's %v", x.line, x.a.Name, x.b.Name, o != nil)
			}
		}
	}
	// What decides which come first is never taken away.
	p := peaks(t)
	p.rank = 3
	if p.anothers(3, tableCell{Value: "8,586", Num: 8586, Words: "Elevation: 8,586 m", head: "Elevation"}, func(int) tableCell { return tableCell{} }, "") != nil {
		t.Error("the column that decides which come first lost its figure")
	}
}

// "Location: Paris, France" has the country as well, where the city is Paris from it.
func TestALineWithTwoAnswers(t *testing.T) {
	newTableWorld(t)
	p, _ := readTablePlan(`{"title": "Universities", "row": "Each row is one university.", "one": "university", "belongs": ["it is one"], "out": [], "many": 0, "listed": [], "subject": "other",
 "columns": [{"name": "City", "asked": "city", "kind": "words", "counts": "the city it is in", "look": ["city", "location"]}, {"name": "Country", "asked": "country", "kind": "words", "counts": "the country it is in", "look": ["country", "location"]}],
 "limits": [], "order": "", "corners": [], "lists": [], "searches": []}`, "Universities with their city and country")
	cells, back := reading(t, p, "Moor University", []string{"Moor University is a university.", "Location: 21 Elk Street, 75006 Cedarville, Norland"}, "BELONGS: yes\n1: Cedarville [2]\n2: NOT THERE", "2: Norland [2]")
	if len(back) != 1 || cells[1].Value != "Norland" {
		t.Errorf("it was told %q, and the row is %+v", back, cells)
	}
	cells, back = reading(t, p, "Moor University", []string{"Moor University is a university.", "Location: Cedarville"}, "BELONGS: yes\n1: Cedarville [2]\n2: NOT THERE", "2: Cedarville [2]")
	if len(back) != 0 || !cells[1].empty() {
		t.Errorf("sent to the city for the country: %q, %+v", back, cells)
	}
}

// A reader's mark for what isn't there is no part of an answer. What else is in it counts.
func TestANothingInsideAnAnswer(t *testing.T) {
	where, depth := &tableColumn{Name: "Location", Kind: tableWords}, &tableColumn{Name: "Depth", Kind: tableNumber}
	for _, x := range []struct {
		c          *tableColumn
		said, want string
	}{
		{where, "Ahyi, NOT THERE, United States", "Ahyi, United States"},
		{where, "NOT THERE, Tonga", "Tonga"},
		{where, "Home Reef, not given, Tonga, NOT THERE", "Home Reef, Tonga"},
		{where, "Ahyi (NOT THERE), United States", "Ahyi, United States"},
		{where, "Ahyi; United States; NOT THERE", "Ahyi; United States"},
		{where, "Ahyi, Farallon de Pajaros; NOT THERE; United States", "Ahyi, Farallon de Pajaros; United States"},
		{where, "United States / NOT THERE", "United States"},
		{where, "Anna's Not There", "Anna's Not There"},
		{where, "Ahyi, n/a, United States", "Ahyi, United States"},
		{where, "Ahyi, N/A, United States", "Ahyi, United States"},
		{where, "JP, NA, EU", "JP, NA, EU"}, // North America
		{where, "Taken, Unknown, Non-Stop", "Taken, Unknown, Non-Stop"},
		{where, "Apache 2.0 NOT THERE", "Apache 2.0"},
		{where, "Location: NOT THERE", "NOT THERE"},
		{where, "Location (a few words): NOT THERE", "NOT THERE"},
		{where, "NOT THERE, NOT THERE", "NOT THERE"},
		{where, "NOT THERE, the line only speaks of ash", "NOT THERE"},
		{where, "NOT THERE", "NOT THERE"},
		{where, "Kamchatka, Russia", "Kamchatka, Russia"},
		{where, "Not There Yet, a pub in Norland", "Not There Yet, a pub in Norland"},
		{depth, "Depth: NOT THERE", "NOT THERE"},
		{depth, "**Depth** — NOT THERE", "NOT THERE"},
		{depth, "3,199 (unit NOT THERE)", "3,199 (unit NOT THERE)"},
		{depth, "10 km", "10 km"},
	} {
		if got := x.c.theRest(x.said); got != x.want {
			t.Errorf("of %q there's %q left", x.said, got)
		}
	}
	// As it was: the line of a list of eruptions, and the cell.
	newTableWorld(t)
	p := aPlanOf(t, "Eruptions with Location", "eruption", "Each row is one eruption.", []string{"it is one"}, "Location|words||the volcano, the place and the country")
	cells, back := reading(t, p, "Ahyi", []string{"Volcano Name: Ahyi | Country: United States | Eruption Start Date: 2025 Oct 20"}, "BELONGS: yes\n1: Ahyi, NOT THERE, United States [1]")
	if cells[0].Value != "Ahyi, United States" || len(back) > 0 {
		t.Errorf("the cell has %q, and it was told %q", cells[0].Value, back)
	}
}
