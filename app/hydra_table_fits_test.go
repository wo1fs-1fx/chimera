package main

import (
	"context"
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
	if got := thingNames(r.choose(things)[:5]); got != "Aspen; Birch; Cedar; Dogwood; Moor Clock" {
		t.Errorf("looked up are %s", got)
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
		{"Elk 118", "Elk Moorbank Tower", "/wiki/Elk_Moorbank_Tower", "", 2},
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
