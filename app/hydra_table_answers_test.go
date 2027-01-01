package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// A heading may have the column's word in it and say something else. Whoever reads the page says NOT THERE, and is right, and the program
// mustn't send them there, since they answer with what it says: "Year started: 2025" stood as the year a tower was finished.
func TestAHeadingOfSomethingElse(t *testing.T) {
	river := tableColumn{Name: "Longest river", Kind: tableWords, Look: []string{"longest river", "river"}}
	for _, x := range []struct {
		column     tableColumn
		thing      string
		line, want string // want: what it's sent to, "" for nothing
	}{
		{tableColumn{Name: "Year", Kind: tableYear, Counts: "the year it was finished, not the year it was begun", Look: []string{"completed", "finished"}}, "Elk Spire", "Rank: 2 | Name: Elk Spire | City: Fernwick | Year started: 2025 | Year ends (est.): 2028", ""},
		{river, "Norland", "Fern River Bridge: A bridge across the Fern River, connecting Moor in Norland to Reed in Westland.", ""},
		{river, "Norland", `("river"): thus, "sea which originates from the river".`, ""},
		{tableColumn{Name: "Visitors", Kind: tableNumber, Unit: "visitors a year"}, "Elk Park", "Visitor center: A house beside the south gate, opened in 1988", ""},
		{tableColumn{Name: "Countries", Kind: tableWords}, "Elk River", "Countries: Norland, Westland", "Countries: Norland, Westland"},
		{tableColumn{Name: "Length", Kind: tableNumber, Unit: "km"}, "Elk River", "Rank: 2 | River: Elk River | Basin length: 700 km | Length (km): 900", "Length (km): 900"},
	} {
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
		p := &tablePlan{message: "a table", Row: "Each row is one thing.", One: "thing", Columns: []*tableColumn{&x.column}}
		p.tidy()
		r := l.newTable(p)
		one := &tableThing{names: []string{x.thing}, by: map[string]bool{"model 0": true}, tableRead: tableRead{pages: []*tablePage{{url: "https://a.example/one", title: x.thing, lines: []string{x.thing, x.line}}}}}
		p.settle(one)
		r.things = []*tableThing{one}
		says := ""
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if at := regexp.MustCompile(`line (\d+) has the heading of this column and says: (.*)\. When that's about`).FindStringSubmatch(q.Words); at != nil { // it does as it's told
				says = at[2]
				_, v, _ := strings.Cut(says, ": ")
				return fmt.Sprintf("BELONGS: yes\n1: %s [%s]", v, at[1]), nil, true
			}
			return "BELONGS: yes\n1: NOT THERE", nil, true
		}
		told, err := r.readRow(context.Background(), l.lanes()[0], one, []int{0}, x.thing)
		if err != nil || says != x.want {
			t.Errorf("%s of %s: %v, sent to %q instead of %q, and the table has %q", x.column.Name, x.thing, err, says, x.want, told.cells[0].Value)
		}
	}
}

// Nor to the line of another column. The plan of a list of mountains had pages say "elevation" for the base camp as well, and three readers who had said NOT THERE for it answered with the
// summit's height then. A heading that two columns share, and that's the name of neither, is still theirs.
func TestAHeadingOfAnotherColumn(t *testing.T) {
	l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
	p, bad := readTablePlan(`{"title": "Peaks", "row": "Each row is one peak.", "one": "peak", "belongs": ["it is a peak"], "columns": [{"name": "Elevation", "asked": "exact elevation in meters", "kind": "number", "unit": "meters", "look": ["height", "altitude"]},
		{"name": "Base-Camp Altitude", "asked": "base-camp altitude in meters", "kind": "number", "unit": "meters", "look": ["base camp", "altitude", "elevation"]}, {"name": "First Ascent Year", "asked": "first ascent year", "kind": "year", "look": ["first ascent"]},
		{"name": "First Climbers", "asked": "climbers", "kind": "words", "look": ["first ascent"]}]}`, "A table of the peaks: exact elevation in meters, base-camp altitude in meters, first ascent year and climbers.")
	if p == nil || len(p.Columns) != 4 {
		t.Fatal(bad)
	}
	r := l.newTable(p)
	one := &tableThing{names: []string{"Moor Peak"}, by: map[string]bool{"model 0": true}, tableRead: tableRead{pages: []*tablePage{{url: "https://a.example/one", title: "Moor Peak", lines: []string{"Moor Peak", "Elevation: 5,895 m (19,341 ft)", "First ascent: 1889 by Anna Keller"}}}}}
	p.settle(one)
	r.things = []*tableThing{one}
	back := ""
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		if strings.HasPrefix(q.Words, "A program held your answers") {
			back = q.Words
			return "BELONGS: yes\n2: 5,895 m [2]\n4: Anna Keller [3]", nil, true
		}
		return "BELONGS: yes\n1: 5,895 m [2]\n2: NOT THERE\n3: 1889 [3]\n4: NOT THERE", nil, true
	}
	told, err := r.readRow(context.Background(), l.lanes()[0], one, []int{0, 1, 2, 3}, "Moor Peak")
	if err != nil || strings.Contains(back, "2 (NOT THERE)") || !strings.Contains(back, "4 (NOT THERE): line 3 has the heading of this column and says: First ascent: 1889 by Anna Keller.") {
		t.Errorf("%v, it was sent back with %s", err, back)
	}
	if c := told.cells; c[0].Num != 5895 || !c[1].empty() || c[2].Value != "1889" || c[3].Value != "Anna Keller" {
		t.Errorf("its row: %+v", c)
	}
}

// A place is wanted made of three parts, and a reader has two of them: what they write for the third goes, and the rest stands. (From a list of eruptions, Jan 1 2027: "Ahyi, NOT THERE, United
// States" stood on a page.) A title may have such words in it.
func TestAnAnswerThatLacksAPart(t *testing.T) {
	for said, want := range map[string]string{"Ahyi, NOT THERE, United States": "Ahyi, United States", "Ahyi (NOT THERE), United States": "Ahyi, United States", "United States, NOT THERE": "United States", "Anna's Not There": "Anna's Not There", "NOT THERE, NOT THERE": ""} {
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
		p := &tablePlan{message: "a table", Row: "Each row is one volcano.", One: "volcano", Columns: []*tableColumn{{Name: "Location", Asked: "location", Kind: tableWords}}}
		p.tidy()
		r := l.newTable(p)
		one := &tableThing{names: []string{"Ahyi"}, by: map[string]bool{"model 0": true}, tableRead: tableRead{pages: []*tablePage{{url: "https://a.example/one", title: "Ahyi", lines: []string{"Ahyi", "Volcano: Ahyi | Country: United States | Song: Anna's Not There"}}}}}
		p.settle(one)
		r.things = []*tableThing{one}
		m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) {
			return "BELONGS: yes\n1: " + said + " [2]", nil, true
		}
		if told, err := r.readRow(context.Background(), l.lanes()[0], one, []int{0}, "Ahyi"); err != nil || told.cells[0].Value != want {
			t.Errorf("of %q the table has %q: %v", said, told.cells[0].Value, err)
		}
	}
}

// Nor to a line about something else that only names the thing: the football club of a town, a river that ends in this one, or the county whose
// page says that the town is its seat.
func TestALineOfAnotherThing(t *testing.T) {
	founded, people := tableColumn{Name: "Founded", Kind: tableYear}, tableColumn{Name: "Population", Kind: tableNumber, Unit: "people"}
	for _, x := range []struct {
		column      tableColumn
		thing, page string // the page by its title
		lines       []string
		want        string // what it's sent to, "" for nothing
	}{
		{founded, "Fernwick", "Fernwick", []string{"Club: Union Fernwick | Sport: Football | Founded: 1966 | League: First"}, ""},
		{tableColumn{Name: "Length", Kind: tableNumber, Unit: "km"}, "Elk River", "Elk River", []string{"Name: Fern River | Mouth: Elk River | Length: 300 km"}, ""},
		{people, "Fernwick", "Moor County", []string{"Its seat is Fernwick.", "Population: 52,000"}, ""},
		{people, "Fernwick", "Fernwick, Norland", []string{"Population: 12,300"}, "Population: 12,300"},
		{founded, "Fernwick", "Towns of Norland", []string{"Rank: 7 | Town: Fernwick | Founded: 1610"}, "Founded: 1610"},
	} {
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
		p := &tablePlan{message: "a table", Row: "Each row is one thing.", One: "thing", Columns: []*tableColumn{&x.column}}
		p.tidy()
		r := l.newTable(p)
		one := &tableThing{names: []string{x.thing}, by: map[string]bool{"model 0": true}, tableRead: tableRead{pages: []*tablePage{{url: "https://a.example/one", title: x.page, lines: append([]string{x.page}, x.lines...)}}}}
		p.settle(one)
		r.things = []*tableThing{one}
		says := ""
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if at := regexp.MustCompile(`line (\d+) has the heading of this column and says: (.*)\. When that's about`).FindStringSubmatch(q.Words); at != nil { // it does as it's told
				says = at[2]
				_, v, _ := strings.Cut(says, ": ")
				return fmt.Sprintf("BELONGS: yes\n1: %s [%s]", v, at[1]), nil, true
			}
			return "BELONGS: yes\n1: NOT THERE", nil, true
		}
		told, err := r.readRow(context.Background(), l.lanes()[0], one, []int{0}, x.thing)
		if err != nil || says != x.want {
			t.Errorf("%s of %s on %q: %v, sent to %q instead of %q, and the table has %q", x.column.Name, x.thing, x.page, err, says, x.want, told.cells[0].Value)
		}
	}
}

// The Red Line is one of a railway, and a program may have a command line. Where a reader says a little more behind the number of the line it's
// from, and says it again when it's asked for the form alone, the value stays whole.
func TestAValueThatEndsInLine(t *testing.T) {
	for _, value := range []string{"Red Line", "Fern Cruise Line", "Elizabeth line", "Elk Air Lines", "command line"} {
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
		p := &tablePlan{message: "a table", Row: "Each row is one thing.", One: "thing", Columns: []*tableColumn{{Name: "What", Kind: tableWords}}}
		p.tidy()
		r := l.newTable(p)
		one := &tableThing{names: []string{"Moor Park"}, by: map[string]bool{"model 0": true}, tableRead: tableRead{pages: []*tablePage{{url: "https://a.example/one", title: "Moor Park", lines: []string{"Moor Park", "What: " + value}}}}}
		p.settle(one)
		r.things = []*tableThing{one}
		m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) {
			return "BELONGS: yes\n1: " + value + " [2] (it has had that name since it was opened in 1990)", nil, true
		}
		if told, err := r.readRow(context.Background(), l.lanes()[0], one, []int{0}, "Moor Park"); err != nil || told.cells[0].Value != value {
			t.Errorf("%q: %v, the table has %q", value, err, told.cells[0].Value)
		}
	}
	for _, s := range []string{`1: City: Line [2] says that it stands in Fernwick by the sea`, `1: The city is given as "Fernwick" in line [2], and that's what the column asks for`, `1: It's a town by the sea. Line [2] says that it was founded in 1990`} { // here it's no part of the value
		if _, _, said, argues := answersIn(s, 1); !argues || regexp.MustCompile(`(?i)\bline`).MatchString(said[1].value) {
			t.Errorf("%q argues: %v, %q", s, argues, said[1].value)
		}
	}
}

// Whoever is sent to a line and says NOT THERE once more was right from the start: under "How it was made" nothing didn't hold, and nothing was
// put right.
func TestWhoeverStaysWithNotThere(t *testing.T) {
	for second, want := range map[string][2]int{"NOT THERE": {0, 0}, "Norland [2]": {1, 1}} {
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
		p := &tablePlan{message: "rivers", Row: "Each row is one river.", One: "river", Columns: []*tableColumn{{Name: "Countries", Kind: tableWords}}}
		p.tidy()
		r := l.newTable(p)
		one := &tableThing{names: []string{"Elk River"}, by: map[string]bool{"model 0": true}, tableRead: tableRead{pages: []*tablePage{{url: "https://a.example/elk", title: "Elk River", lines: []string{"Elk River", "Countries: Norland"}}}}}
		p.settle(one)
		r.things = []*tableThing{one}
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if strings.HasPrefix(q.Words, "A program held your answers") {
				return "BELONGS: yes\n1: " + second, nil, true
			}
			return "BELONGS: yes\n1: NOT THERE", nil, true
		}
		if _, err := r.readRow(context.Background(), l.lanes()[0], one, []int{0}, "Elk River"); err != nil || r.n["cells sent back"] != want[0] || r.n["cells put right"] != want[1] {
			t.Errorf("%q: %v, and the person reads: %s", second, err, strings.Join(r.made(nil), " "))
		}
	}
}

// A year that was planned as a number, measured in "Jahr", lost every value, since 1862 has no unit on any page. An age stays a number.
func TestANumberInYears(t *testing.T) {
	for _, x := range []struct {
		c    tableColumn
		want string
	}{
		{tableColumn{Name: "Erstbesteigung", Kind: "number", Unit: "Jahr"}, tableYear}, {tableColumn{Name: "Opened", Kind: "integer", Unit: "year"}, tableYear}, {tableColumn{Name: "Année", Kind: "number", Unit: "année"}, tableYear},
		{tableColumn{Name: "Age", Kind: "number", Unit: "years"}, tableNumber}, {tableColumn{Name: "Age", Kind: "number", Unit: "year"}, tableNumber}, {tableColumn{Name: "Lebenserwartung", Kind: "number", Unit: "Jahr"}, tableNumber},
		{tableColumn{Name: "Duration", Kind: "number", Unit: "year"}, tableNumber}, {tableColumn{Name: "Visitors", Kind: "number", Unit: "visitors a year"}, tableNumber}, {tableColumn{Name: "Year", Kind: "year"}, tableYear}, {tableColumn{Name: "Year", Kind: "words", Unit: "year"}, tableWords},
	} {
		if got := tableKind(&x.c); got != x.want {
			t.Errorf("%s in %s is a %q", x.c.Name, x.c.Unit, got)
		}
	}
	p := &tablePlan{message: "die höchsten Berge mit dem Jahr der Erstbesteigung", Row: "Each row is one Berg.", One: "Berg", Columns: []*tableColumn{{Name: "Erstbesteigung", Asked: "Jahr der Erstbesteigung", Kind: "number", Unit: "Jahr"}}}
	p.tidy()
	if h, why := p.Columns[0].check("1862", "Erstbesteigung: 1862 durch zwei Führer"); why != "" || h.cell.Value != "1862" {
		t.Errorf("%q: %s", h.cell.Value, why)
	}
}
