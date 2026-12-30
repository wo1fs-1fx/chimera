package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The longest rivers in Europe began with the Ob, which is in Siberia (Dec 30 2026): whoever looks over a long list leaves out only what's
// of another kind, and whoever reads a page takes nearly everything. So three hold them against the conditions of the message.
func TestTheObIsNotInEurope(t *testing.T) {
	names := []string{"Elk River", "Fern River", "Moor River", "Reed River", "Tide River"}
	for _, x := range []struct {
		name string
		says [3]string // of the Elk River, by each reader; "" for none
		more string    // who else is said to break it, by all
		own  bool
		out  string
		why  string
	}{
		{"all three", [3]string{"BREAKS", "BREAKS", "BREAKS"}, "", false, "Elk River", "it isn't what was asked for: a river in Siberia"},
		{"two of three", [3]string{"BREAKS", "MEETS", "BREAKS"}, "", false, "Elk River", "it isn't what was asked for: a river in Siberia"},
		{"two, and the third doesn't know it", [3]string{"BREAKS", "UNKNOWN", "BREAKS"}, "", false, "Elk River", "it isn't what was asked for: a river in Siberia"},
		{"one alone", [3]string{"BREAKS", "MEETS", "MEETS"}, "", false, "", ""},
		{"one, and the others say nothing of it", [3]string{"BREAKS", "", ""}, "", false, "", ""},
		{"nobody knows it", [3]string{"UNKNOWN", "UNKNOWN", "UNKNOWN"}, "", false, "", ""},
		{"more than half: they took the condition wrong", [3]string{"BREAKS", "BREAKS", "BREAKS"}, "Fern River|Moor River", false, "", ""},
		{"the message lists them itself", [3]string{"BREAKS", "BREAKS", "BREAKS"}, "", true, "", ""},
	} {
		l, m := tableLead(t)
		p := &tablePlan{message: "the longest rivers in Europe with their length", Row: "Each row is one river.", One: "river", Belongs: []string{"is a river", "is in Europe"}, Out: []string{"a canal"},
			Columns: []*tableColumn{{Name: "Length", Kind: tableNumber, Unit: "km"}}}
		p.tidy()
		r := l.newTable(p)
		r.own = x.own
		for _, n := range names {
			one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"River: " + n + " | Length: 2,000 km", "https://a.example/"}}}
			p.settle(one)
			one.read, one.belongs, one.cells = true, true, []tableCell{{Value: "2,000", Num: 2000, How: tableOnce}}
			r.things = append(r.things, one)
		}
		var mu sync.Mutex
		asked := 0
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if !strings.HasPrefix(q.Title, "Whether they're what was asked for") {
				return "", nil, false
			}
			if !strings.Contains(q.Words, "A thing belongs when: is a river; is in Europe\n") || strings.Contains(q.Words, "canal") {
				t.Errorf("%s: asked with\n%s", x.name, q.Words)
			}
			mu.Lock()
			said := x.says[asked%3]
			asked++
			mu.Unlock()
			var out []string
			for _, l := range regexp.MustCompile(`(?m)^(\d+)\. ([^|\n]+?) \|`).FindAllStringSubmatch(q.Words, -1) {
				switch {
				case l[2] == "Elk River" && said == "":
				case l[2] == "Elk River":
					out = append(out, l[1]+": **Elk River** — a river in Siberia - "+said)
				case x.more != "" && slices.Contains(strings.Split(x.more, "|"), l[2]):
					out = append(out, l[1]+": a river elsewhere - BREAKS")
				default:
					out = append(out, l[1]+": a river that is there - MEETS")
				}
			}
			return strings.Join(out, "\n"), nil, true
		}
		tableShare(l, hydraPool{Tries: 1}, r.fitJobs(r.things))
		r.fitting()
		if want := map[bool]int{true: 0, false: 3}[x.own]; asked != want {
			t.Errorf("%s: %d were asked", x.name, asked)
		}
		var out, why []string
		for _, one := range r.things {
			if !one.belongs {
				out, why = append(out, one.name), append(why, one.whyNot)
			}
		}
		if strings.Join(out, "|") != x.out || strings.Join(why, "|") != x.why {
			t.Errorf("%s: %q go, for %q", x.name, out, why)
		}
	}

	// What a program holds against the pages' own figures is no question of what somebody remembers.
	l, _ := tableLead(t)
	p := &tablePlan{message: "laptops under 1 kg", Row: "Each row is one laptop.", One: "laptop", Belongs: []string{"weighs under 1 kg"}, Limits: []*tableLimit{{Column: "Weight", Most: 1.0, Asked: "under 1 kg"}},
		Columns: []*tableColumn{{Name: "Weight", Kind: tableNumber, Unit: "kg"}}}
	p.tidy()
	if jobs := l.newTable(p).fitJobs([]*tableThing{{name: "Elk", names: []string{"Elk"}}}); len(p.Limits) != 1 || jobs != nil {
		t.Errorf("%d limits, asked %d times", len(p.Limits), len(jobs))
	}
}

// Whoever thinks aloud over each column hasn't answered: "City: Line [4] says ..." had put the town of Line into the table.
func TestAThoughtIsNoAnswer(t *testing.T) {
	aloud := "Does Elk Tower belong?\n- It's a building. Line [2] says so.\n\nNow the columns:\n1. **Height:** The height is given as \"600 m\" in line [3], and the column asks for a number.\n2. **City:** Line [2] says \"Building in Fernwick, near the Elk Line station\", so the city is"
	if _, _, said, argues := answersIn(aloud, 2); !argues || strings.Contains(said[2].value, "Line") {
		t.Errorf("argues: %v, %+v", argues, said)
	}
	for _, s := range []string{"BELONGS: yes\n1: 600 m [3]\n2: Fernwick [2]", "BELONGS: yes\n1: 600 m [3] (its spire)\n2: Elk Line [2]", "1: 600 m [3], [4]\n2: NOT THERE (line [18] praises it)"} {
		if _, _, said, argues := answersIn(s, 2); argues || said[1].value != "600 m " || strings.Contains(s, "Elk Line") && strings.TrimSpace(said[2].value) != "Elk Line" {
			t.Errorf("%q argues: %v, %+v", s, argues, said)
		}
	}
	l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
	p := &tablePlan{message: "towers", Row: "Each row is one tower.", One: "tower", Columns: []*tableColumn{{Name: "Height", Kind: tableNumber, Unit: "m"}, {Name: "City", Kind: tableWords}}}
	p.tidy()
	r := l.newTable(p)
	one := &tableThing{names: []string{"Elk Tower"}, by: map[string]bool{"model 0": true}, tableRead: tableRead{pages: []*tablePage{{url: "https://a.example/elk", title: "Elk Tower",
		lines: []string{"Elk Tower", "Building in Fernwick, near the Elk Line station", "Height: 600 m"}}}}}
	p.settle(one)
	r.things = []*tableThing{one}
	forms := 0
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		at := map[string]string{}
		for _, l := range regexp.MustCompile(`(?m)^\[(\d+)\] (\w+)`).FindAllStringSubmatch(q.Words, -1) {
			at[l[2]] = l[1]
		}
		if q.Words == tableRowForm {
			forms++
			return "BELONGS: yes\n1: 600 m [3]\n2: Fernwick [2]", nil, true
		}
		return strings.NewReplacer("line [3]", "line ["+at["Height"]+"]", "Line [2]", "Line ["+at["Building"]+"]").Replace(aloud), nil, true
	}
	told, err := r.readRow(context.Background(), l.lanes()[0], one, []int{0, 1}, "Elk Tower")
	if err != nil || forms != 1 || told.cells[0].Value != "600" || told.cells[1].Value != "Fernwick" {
		t.Errorf("%v, asked for its form %d times: %+v", err, forms, told.cells)
	}
}

// Two wrote NOT THERE beside "Countries: Kazakhstan, Russia". A program knows the column's heading when it sees it, and points at it once.
func TestAHeadingThatWasPassedOver(t *testing.T) {
	for _, x := range []struct {
		line string
		want string // "" when nobody is asked again
	}{
		{"Countries: Norland, Westland", "Norland, Westland"},
		{"Length: 900 km | Countries: Harland", ""}, // a row, and of whom isn't said
		{"Countries: –", ""},
		{"Neighbors: Norland", ""},
	} {
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
		p := &tablePlan{message: "rivers", Row: "Each row is one river.", One: "river", Columns: []*tableColumn{{Name: "Countries", Kind: tableWords}}}
		p.tidy()
		r := l.newTable(p)
		one := &tableThing{names: []string{"Elk River"}, by: map[string]bool{"model 0": true}, tableRead: tableRead{pages: []*tablePage{{url: "https://a.example/elk", title: "Elk River", lines: []string{"Elk River", x.line}}}}}
		p.settle(one)
		r.things = []*tableThing{one}
		again := ""
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if strings.HasPrefix(q.Words, "A program held your answers") {
				again = q.Words
				n := regexp.MustCompile(`line (\d+) has the heading`).FindStringSubmatch(q.Words)
				return fmt.Sprintf("BELONGS: yes\n1: %s [%s]", x.want, n[1]), nil, true
			}
			return "BELONGS: yes\n1: NOT THERE", nil, true
		}
		told, err := r.readRow(context.Background(), l.lanes()[0], one, []int{0}, "Elk River")
		if err != nil || (again != "") != (x.want != "") || told.cells[0].Value != x.want {
			t.Errorf("%q: %v %+v, asked again with %q", x.line, err, told.cells, again)
		}
	}
}

// Merdeka 118 was asked for as a building, and Wikipedia calls it a skyscraper. What the sure ones are called tells of the others.
func TestASkyscraperIsABuilding(t *testing.T) {
	for says, want := range map[string]string{"Supertall skyscraper in Tianjin, China": "skyscraper", "Skyscraper in Dubai": "skyscraper", "2010 film by Alex Moor": "film", "Norlandic politician (born 1970)": "politician",
		"Open-source vector database": "database", "Main building of the rebuilt Elk Center": "building", "Wolkenkratzer in Dubai": "wolkenkratzer", "": "", "Topics referred to by the same term": "", "Major river in Siberia; tributary of the Elk": "river",
		"Fernwick": "fernwick", "Town of Elk Moor Reed": "town", "In Norland": ""} {
		if got := headNoun(says); got != want && !(says == "Topics referred to by the same term" && got != "skyscraper") {
			t.Errorf("%q is a %q", says, got)
		}
	}
	wikiKnows(t, map[string]string{"Elk Spire": "Supertall skyscraper in Fernwick", "Fern Spire": "Skyscraper in Norland", "Moor Spire": "Megatall skyscraper in Westland", "Reed 118": "Megatall skyscraper in Harland",
		"Tide": "Band of Eastland", "Cedar Spire": "Skyscraper in Harland"}, nil)
	known := func(sure int) string {
		l, _ := tableLead(t)
		p := &tablePlan{message: "the tallest buildings with their height", Row: "Each row is one building.", One: "building", Columns: []*tableColumn{{Name: "Height", Kind: tableNumber, Unit: "m"}}}
		p.tidy()
		r := l.newTable(p)
		var found []tableFound
		for i, n := range []string{"Elk Spire", "Fern Spire", "Moor Spire", "Reed 118", "Tide"} {
			one := tableFound{name: n, by: "list a", line: "Building: " + n, at: "https://a.example/"}
			if i < sure {
				one.link = wikiPageURL(n)
			}
			found = append(found, one)
		}
		var got []string
		for _, t := range r.known(p.gather(found)) {
			if t.article != "" {
				got = append(got, t.name)
			}
		}
		slices.Sort(got)
		return strings.Join(got, "; ")
	}
	if got := known(3); got != "Elk Spire; Fern Spire; Moor Spire; Reed 118" {
		t.Errorf("with three that are sure: %s", got)
	}
	if got := known(1); got != "Elk Spire" {
		t.Errorf("with one that's sure: %s", got)
	}
}

// The clock tower of Mecca was missing among the ten tallest buildings: four models had named it by themselves, but no list gave its
// height, and whoever picks by the heights passed it over.
func TestWhatSeveralNamedIsLookedUp(t *testing.T) {
	l, m := tableLead(t)
	p := &tablePlan{message: "the 4 tallest buildings with their height", Row: "Each row is one building.", One: "building", Many: "4", First: tableFirstBy{"Height", "most"},
		Columns: []*tableColumn{{Name: "Height", Asked: "height", Kind: tableNumber, Unit: "m", Look: []string{"height"}}}}
	p.tidy()
	r := l.newTable(p)
	var things []*tableThing
	add := func(name, line string, by ...string) {
		one := &tableThing{names: []string{name}, by: map[string]bool{}}
		for _, b := range by {
			one.by[b] = true
		}
		if line != "" {
			one.facts = []tableLine{{"Building: " + name + " | " + line, "https://a.example/"}}
		}
		p.settle(one)
		things = append(things, one)
	}
	for i, n := range []string{"Aspen", "Birch", "Cedar", "Dogwood", "Elder", "Fir", "Ginkgo", "Hazel"} {
		add(n, fmt.Sprintf("Height: %d m", 800-50*i), "list a", "list b")
	}
	add("Moor Clock", "", "model 0", "model 1", "model 2")
	add("Reed Hall", "", "model 0")
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) { // it picks by the heights
		var out []string
		for _, l := range regexp.MustCompile(`(?m)^(\d+)\. (\w+) .*Height`).FindAllStringSubmatch(q.Words, -1) {
			if strings.Contains("Aspen Birch Cedar Dogwood Elder", l[2]) {
				out = append(out, l[1])
			}
		}
		return "PICK: " + strings.Join(out, ", "), nil, true
	}
	chosen := r.choose(things)
	if got := thingNames(chosen[:6]); got != "Aspen; Birch; Cedar; Dogwood; Elder; Fir" { // the four, and two more in case some don't belong
		t.Errorf("first come %s", got)
	}
	if chosen[6].name != "Moor Clock" {
		t.Errorf("then %s", chosen[6].name)
	}
}

// Nine came where ten were asked for, and nobody had looked at the next in line.
func TestTheNextInLine(t *testing.T) {
	newTableWorld(t)
	for _, x := range []struct {
		many, in int // asked for, and in the table so far
		own      bool
		read     int // how many more are read about
	}{{3, 2, false, 3}, {3, 1, false, 4}, {3, 3, false, 0}, {0, 2, false, 0}, {3, 2, true, 0}, {3, 0, false, 0}} {
		l, m := tableLead(t)
		p := &tablePlan{message: "the lakes with their size", Row: "Each row is one lake.", One: "lake", Columns: []*tableColumn{{Name: "Size", Kind: tableNumber, Unit: "km²"}}}
		p.tidy()
		p.many = x.many
		r := l.newTable(p)
		r.own = x.own
		lake := func(n string) *tableThing {
			one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Lake: " + n + " | Size: 640 km²", "https://a.example/"}}}
			p.settle(one)
			return one
		}
		for i := range x.in {
			one := lake([]string{"Elk Lake", "Fern Lake", "Moor Lake"}[i])
			one.got, one.read, one.belongs, one.cells = true, true, true, []tableCell{{Value: "700", Num: 700, How: tableOnce}}
			one.pages = []*tablePage{{url: "https://read.example/"}}
			r.things = append(r.things, one)
		}
		var mu sync.Mutex
		read := map[string]bool{}
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if strings.HasPrefix(q.Title, "Whether") {
				return "", nil, false
			}
			mu.Lock()
			read[q.Title] = true
			mu.Unlock()
			return "BELONGS: yes\n1: 640 km² [1]", nil, true
		}
		var more []*tableThing
		for _, n := range []string{"Reed Lake", "Tide Lake", "Wren Lake", "Yew Lake"} {
			more = append(more, lake(n))
		}
		r.next(more)
		if in, _ := r.rows(); len(read) != x.read || len(in) != x.in+x.read {
			t.Errorf("%+v: read about %v, %d rows", x, read, len(in))
		}
		for _, one := range r.things[:x.in] { // nobody fetches again what's there
			if len(one.pages) != 1 || one.pages[0].url != "https://read.example/" {
				t.Errorf("%+v: %s was looked for once more", x, one.name)
			}
		}
	}
}

// Whoever turns a thing away says once more which condition it breaks. The Oka went for its rank, and for being a tributary, which nobody
// had ruled out.
func TestWhichConditionItBreaks(t *testing.T) {
	for _, x := range []struct {
		why, then string
		belongs   bool
		says      string
		many, own bool
	}{
		{"rank 97, not among eight longest", "BELONGS: yes\n1: 1,500 km [1]", true, "", true, false},
		{"a tributary of the Moor", "BELONGS: yes\n1: 1,500 km [1]", true, "", false, false},
		{"a tributary of the Moor", "1: 1,500 km [1]", true, "", false, false},
		{"it's a canal", "BELONGS: no, is a river", false, "it's a canal", true, false},
		{"", "BELONGS: no, it's a canal", false, "it's a canal", false, false},
		{"it's a canal", "I can't say.", false, "it's a canal", false, false},
		{"another Elk River", "", false, "another Elk River", false, true}, // the message lists it itself: that's looked at elsewhere
	} {
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
		p := &tablePlan{message: "the eight longest rivers in Europe with their length", Row: "Each row is one river.", One: "river", Many: "8", Belongs: []string{"is a river", "is in Europe"}, Columns: []*tableColumn{{Name: "Length", Kind: tableNumber, Unit: "km"}}}
		if !x.many {
			p.message, p.Many = "all rivers in Europe with their length", ""
		}
		p.tidy()
		r := l.newTable(p)
		r.own = x.own
		one := &tableThing{names: []string{"Elk River"}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"River: Elk River | Length: 1,500 km", "https://a.example/"}}}
		p.settle(one)
		r.things = []*tableThing{one}
		back := ""
		asked := 0
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if asked++; asked == 1 {
				return "BELONGS: no, " + x.why, nil, true
			}
			back = q.Words
			return x.then, nil, true
		}
		told, err := r.readRow(context.Background(), l.lanes()[0], one, []int{0}, "Elk River")
		if err != nil || told.belongs != x.belongs || told.why != x.says && !x.belongs || x.belongs && told.cells[0].Value != "1,500" {
			t.Errorf("%q: %v, belongs %v, for %q, %+v", x.why, err, told.belongs, told.why, told.cells)
		}
		if (back == "") != x.own || !x.own && (!strings.Contains(back, "It belongs when: is a river; is in Europe") || strings.Contains(back, "only 8 go into the table") != x.many) {
			t.Errorf("%q: asked back with %q", x.why, back)
		}
	}
}

// Somebody copied a whole row into a cell, and somebody the name in front of what was asked for.
func TestWhatOfAFewWordsAnswers(t *testing.T) {
	c := aColumn(tableWords, "What for", "")
	c.Look = []string{"motivation"}
	one := &tableThing{names: []string{"Anne Moor"}, by: map[string]bool{}}
	(&tablePlan{One: "laureate"}).settle(one)
	for said, want := range map[string]string{
		"Year: 2023 | Laureate: Anne Moor | Country: Norland | Citation: \"for methods that make short pulses of light\"":   "for methods that make short pulses of light",
		"2023 | Anne Moor | Motivation: for pulses | Remarks: she was the fifth woman who won it, and the first of Norland": "for pulses",
		"2023 Anne Moor: \"for methods that make short pulses\"":                                                            "for methods that make short pulses",
		"for methods that make short pulses":    "for methods that make short pulses",
		"Anne Moor: light":                      "Anne Moor: light",
		"Elk Prize: for the best of all lights": "Elk Prize: for the best of all lights",
	} {
		if got := c.ownPart(said, one); got != want {
			t.Errorf("%q answers with %q", said, got)
		}
	}
	row := "Year: 2023 | Laureate: Anne Moor | Citation: \"for methods that make short pulses of light\""
	if cell, why, _ := c.hold(tableSaid{row, []int{1}}, []tableLine{{row, "https://a.example/"}}, one, nil); cell.Value != "for methods that make short pulses of light" {
		t.Errorf("the cell says %q, %s", cell.Value, why)
	}
	for s, want := range map[string]string{"Lake Superior - 31,700 mi2": "Lake Superior", "Elk Lake – 640 km2.": "Elk Lake", "Cedar Lake - 1,943 Feet": "Cedar Lake", "Harbor X1": "Harbor X1", "Harbor 8 - B2 Plus": "Harbor 8 - B2 Plus"} {
		if got := nameAlone(s); got != want {
			t.Errorf("%q is called %q", s, got)
		}
	}
}

// Wikipedia leads both names to one article, so they're held against each other even where the rows differ a little.
func TestTwoNamesOfOneArticle(t *testing.T) {
	for _, x := range []struct {
		a, b, article string // article: the second one's
		said          string // "" when nobody should be asked
		rows          int
	}{
		{"Elk 118", "Elk Moorbank Tower", "/wiki/Elk_118", "SAME", 1},
		{"Elk 118", "Elk Moorbank Tower", "/wiki/Elk_118", "TWO", 2},
		{"Elk 118", "Elk Moorbank Tower", "/wiki/Elk_Moorbank_Tower", "TWO", 2}, // two articles, and 678.9 m each
		{"Elk 8", "Elk 9", "/wiki/Elk_118", "", 2},
	} {
		l, m := tableLead(t)
		p := &tablePlan{message: "towers", Row: "Each row is one tower.", One: "tower", Columns: []*tableColumn{{Name: "Height", Kind: tableNumber, Unit: "m"}, {Name: "Year", Kind: tableYear}}}
		p.tidy()
		r := l.newTable(p)
		for i, n := range []string{x.a, x.b} {
			one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, article: []string{"/wiki/Elk_118", x.article}[i]}
			p.settle(one)
			one.name = n
			one.read, one.belongs, one.cells = true, true, []tableCell{{Value: "678.9", Num: 678.9, How: tableOnce}, {Value: fmt.Sprint(2023 + i), Num: float64(2023 + i), How: tableOnce}}
			r.things = append(r.things, one)
		}
		asked := false
		m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) {
			asked = true
			return "1: " + x.said, nil, true
		}
		r.twins()
		if in, out := r.rows(); len(in) != x.rows || asked != (x.said != "") {
			t.Errorf("%s and %s, %q: asked %v, %d rows, left out %+v", x.a, x.b, x.said, asked, len(in), out)
		}
	}
}

// "Die zehn höchsten Berge der Alpen" had fifty-seven looked up: the plan's ten was taken for its own idea, since only English words counted.
func TestTheNumberInOtherLanguages(t *testing.T) {
	for message, want := range map[string]int{"Eine Tabelle der zehn höchsten Berge der Alpen": 10, "Les dix plus grandes îles de la Méditerranée": 10, "Las veinte ciudades más grandes": 20, "I cinque laghi più grandi": 5,
		"De twaalf provincies van Norland": 12, "Os oito rios mais longos": 8, "the twenty-five oldest parks": 25, "Les vingt-cinq plus vieux parcs": 25, "two dozen lakes": 24, "Die fünfundzwanzig ältesten Parks": 25} {
		p := &tablePlan{message: message, Row: "Each row is one of them.", One: "thing", Many: json.Number(fmt.Sprint(want)), Columns: []*tableColumn{{Name: "Size", Asked: "size", Kind: tableNumber, Unit: "km"}}}
		if p.tidy(); p.many != want {
			t.Errorf("%q wants %d, not %d: %v", message, want, p.many, countsIn(message))
		}
	}
	p := &tablePlan{message: "Eine Tabelle der höchsten Berge der Alpen", Row: "Each row is one of them.", One: "thing", Many: "10", Columns: []*tableColumn{{Name: "Size", Asked: "size", Kind: tableNumber, Unit: "km"}}}
	if p.tidy(); p.many != 0 {
		t.Errorf("nobody said %d", p.many)
	}
}

// Sicile and Sicily stood in one table, and Chypre and Cyprus: whoever looked them over had called them the same, and the names have no
// word in common. Those pairs are asked about by themselves.
func TestIslandsInTwoLanguages(t *testing.T) {
	for _, x := range []struct {
		first, second string // what two computers say of 1 Chypre, 2 Cyprus, 3 Rhodes
		pairs         string // and of the pair, if they're asked
		asked         int
		want          string
	}{
		{"1: SAME 2\n2: IN\n3: IN", "1: IN\n2: SAME 1\n3: IN", "1: the French name of Cyprus - SAME", 3, "Cyprus; Rhodes"},
		{"1: SAME 2\n2: IN\n3: IN", "1: IN\n2: IN\n3: IN", "1. **Cyprus** in French, the same: SAME", 3, "Cyprus; Rhodes"},
		{"1: SAME 2\n2: IN\n3: IN", "1: IN\n2: IN\n3: IN", "1: a perfume; an island - TWO", 3, "Chypre; Cyprus; Rhodes"},
		{"1: SAME 2\n2: IN\n3: IN", "1: SAME 2\n2: IN\n3: IN", "I can't tell.", 3, "Chypre; Cyprus; Rhodes"},
		{"1: IN\n2: IN\n3: IN", "1: IN\n2: IN\n3: IN", "1: SAME", 0, "Chypre; Cyprus; Rhodes"},
	} {
		newTableWorld(t)
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"}, hydraLane{device: "b", name: "Travel"})
		p := &tablePlan{message: "the islands with their size", Row: "Each row is one island.", One: "island", Columns: []*tableColumn{{Name: "Size", Kind: tableNumber, Unit: "km²"}}}
		p.tidy()
		r := l.newTable(p)
		var things []*tableThing
		for _, n := range []string{"Chypre", "Cyprus", "Rhodes"} {
			one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Island: " + n + " | Size: 9,251 km²", "https://a.example/"}}}
			p.settle(one)
			things = append(things, one)
		}
		var mu sync.Mutex
		looked, asked := 0, 0
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			mu.Lock()
			defer mu.Unlock()
			if strings.HasPrefix(q.Title, "What has two names") {
				if asked++; !strings.Contains(q.Words, "\n1. Chypre / Cyprus\n   Chypre | ") || !strings.Contains(q.Words, "\n   Cyprus | ") || strings.Contains(q.Words, "\n2. ") {
					t.Errorf("asked about %s", q.Words)
				}
				return x.pairs, nil, true
			}
			looked++
			return []string{x.first, x.second}[(looked-1)%2], nil, true
		}
		if got := thingNames(r.lookAll(things)); got != x.want && got != strings.Replace(x.want, "Cyprus; Rhodes", "Chypre; Rhodes", 1) || asked != x.asked {
			t.Errorf("%q and %q: %s, asked %d times", x.first, x.second, got, asked)
		}
	}
}

// The ten largest islands of the Mediterranean began with New Guinea and Madagascar (Dec 30 2026): the lists were of the whole world, so
// more than half of what they had among the first wasn't what was asked for. What models named with the message in mind says whether that's
// the lists' doing, or the condition was taken wrong.
func TestNewGuineaIsNotInTheMediterranean(t *testing.T) {
	for _, x := range []struct {
		says string // what's said of the islands that models named
		want string
	}{
		{"an island there - MEETS", "Chypre; Crete; Rhodes; Sicily"},
		{"it isn't the largest of all - BREAKS", "Baffin; Borneo; Chypre; Crete; Honshu; Madagascar; New Guinea; Rhodes; Sicily; Sumatra"},
	} {
		newTableWorld(t)
		l, m := tableLead(t)
		p := &tablePlan{message: "the 3 largest islands of the Mediterranean with their size", Row: "Each row is one island.", One: "island", Many: "3", First: tableFirstBy{"Size", "most"}, Belongs: []string{"is an island", "is in the Mediterranean"},
			Columns: []*tableColumn{{Name: "Size", Asked: "size", Kind: tableNumber, Unit: "km²", Look: []string{"area"}}}}
		p.tidy()
		r := l.newTable(p)
		var things []*tableThing
		for i, n := range []string{"New Guinea", "Borneo", "Madagascar", "Baffin", "Sumatra", "Honshu", "Sicily", "Chypre", "Crete", "Rhodes"} {
			one := &tableThing{names: []string{n}, by: map[string]bool{"list a": true, "list b": true}, facts: []tableLine{{fmt.Sprintf("Island: %s | Area: %d,000 km²", n, 900-50*i), "https://a.example/"}}}
			if i > 5 {
				one.by = map[string]bool{"model 0": true, "model 1": true}
			}
			p.settle(one)
			things = append(things, one)
		}
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if q.Phase != "find" { // the block says what it's at
				t.Errorf("asked in the phase %q", q.Phase)
			}
			var out []string
			for _, l := range regexp.MustCompile(`(?m)^(\d+)\. ([^|\n]+?) \|`).FindAllStringSubmatch(q.Words, -1) {
				if strings.Contains("Sicily Chypre Crete Rhodes", l[2]) {
					out = append(out, l[1]+": "+x.says)
				} else {
					out = append(out, l[1]+": an island elsewhere - BREAKS")
				}
			}
			return strings.Join(out, "\n"), nil, true
		}
		if got := thingNames(r.suited(things)); got != x.want {
			t.Errorf("%s: %s", x.says, got)
		}
		// Nobody is asked about one twice.
		if jobs := r.fitJobs(r.things); len(jobs) != 0 || len(r.fitJobs([]*tableThing{{name: "Elk", names: []string{"Elk"}}})) == 0 {
			t.Error("who is asked about once more")
		}
	}
}

// China Zun, 528 m by a list, hadn't been looked up, and a tower of 476 m was the tenth tallest.
func TestAListHasABetterOne(t *testing.T) {
	newTableWorld(t)
	for _, x := range []struct {
		by   string
		read string
	}{{"most", "Reed Lake; Tide Lake"}, {"least", "Wren Lake; Yew Lake"}} {
		l, m := tableLead(t)
		p := &tablePlan{message: "the 3 lakes with their size", Row: "Each row is one lake.", One: "lake", Many: "3", First: tableFirstBy{"Size", x.by}, Columns: []*tableColumn{{Name: "Size", Asked: "size", Kind: tableNumber, Unit: "km²", Look: []string{"size"}}}}
		p.tidy()
		r := l.newTable(p)
		lake := func(n string, size int) *tableThing {
			one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, facts: []tableLine{{fmt.Sprintf("Lake: %s | Size: %d km²", n, size), "https://a.example/"}}}
			p.settle(one)
			return one
		}
		for i, n := range []string{"Elk Lake", "Fern Lake", "Moor Lake", "Ash Lake"} {
			one := lake(n, 1)
			one.got, one.read, one.belongs, one.cells = true, true, true, []tableCell{{Value: fmt.Sprint(700 - 100*i), Num: float64(700 - 100*i), How: tableOnce}}
			r.things = append(r.things, one)
		}
		var mu sync.Mutex
		read := map[string]bool{}
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if strings.HasPrefix(q.Title, "Whether") {
				return "", nil, false
			}
			mu.Lock()
			read[q.Title] = true
			mu.Unlock()
			n := regexp.MustCompile(`Size: (\d+) km²`).FindStringSubmatch(q.Words)
			return "BELONGS: yes\n1: " + n[1] + " km² [1]", nil, true
		}
		r.next([]*tableThing{lake("Reed Lake", 640), lake("Tide Lake", 2500), lake("Wren Lake", 300), lake("Yew Lake", 500)}) // the third row has 500, and from below 600
		var got []string
		for n := range read {
			got = append(got, n)
		}
		slices.Sort(got)
		if s := strings.Join(got, "; "); s != x.read {
			t.Errorf("%s: read about %s", x.by, s)
		}
	}
}

// Bologna, founded in 1088, and the University of Bologna, founded in 1088, were the two oldest universities. Their students differ, as two
// pages count them.
func TestANameWithAndWithoutItsKind(t *testing.T) {
	for _, x := range []struct {
		a, b  string
		said  string // "" when nobody should be asked
		rows  int
		stays string
	}{{"Bologna", "University of Bologna", "SAME", 1, "University of Bologna"}, {"University of Elk", "Elk University (Norland)", "TWO", 2, ""}, {"Bologna", "University of Parma", "", 2, ""}} {
		l, m := tableLead(t)
		p := &tablePlan{message: "universities", Row: "Each row is one university.", One: "university", Columns: []*tableColumn{{Name: "Founded", Kind: tableYear}, {Name: "Students", Kind: tableNumber, Unit: "students"}}}
		p.tidy()
		r := l.newTable(p)
		for i, n := range []string{x.a, x.b} {
			one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}}
			p.settle(one)
			one.name = n
			one.read, one.belongs, one.cells = true, true, []tableCell{{Value: "1088", Num: 1088, How: tableOnce}, {Value: fmt.Sprint(80000 + 17235*i), Num: float64(80000 + 17235*i), How: tableOnce}}
			r.things = append(r.things, one)
		}
		asked := false
		m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) {
			asked = true
			return "1: " + x.said, nil, true
		}
		r.twins()
		in, out := r.rows()
		if len(in) != x.rows || asked != (x.said != "") || x.stays != "" && in[0].name != x.stays {
			t.Errorf("%s and %s: asked %v, rows %s, left out %+v", x.a, x.b, asked, thingNames(in), out)
		}
	}
}
