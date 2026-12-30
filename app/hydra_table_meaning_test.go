package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// "Now the same with how many students they have": what the message takes from the chat before it was said there, and is no addition.
func TestWhatTheChatSaidIsSaid(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	l.goal = "Now the same with how many students they have"
	l.before = "Earlier in this chat (for context only):\n\n[user]\nAll universities in Norland with the year they were founded\n\n[assistant]\n| University | Founded |\n\n---\n"
	p := &tablePlan{message: l.goal, One: "university", Row: "Each row is one university in Norland.", Belongs: []string{"is a university", "is in Norland"}, Columns: []*tableColumn{{Name: "Students", Asked: "students", Kind: tableNumber, Unit: "students"}}}
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) { // it goes by what it's shown
		shown, lines, _ := strings.Cut(q.Words, "A row of it is one")
		var out []string
		for _, x := range regexp.MustCompile(`(?m)^(\d+)\. .*?(universit|Norland)\w*( in Norland)?`).FindAllStringSubmatch(lines, -1) {
			says := "the message leaves it open - ADDED"
			if strings.Contains(shown, x[2]) && strings.Contains(shown, strings.TrimSpace(x[3])) {
				says = "it's said - SAID"
			}
			out = append(out, x[1]+": "+says)
		}
		return strings.Join(out, "\n"), nil, true
	}
	if l.asMeant(p); strings.Join(p.Belongs, "; ") != "is a university; is in Norland" || p.Row != "Each row is one university in Norland." {
		t.Errorf("it belongs when %q. %s", p.Belongs, p.Row)
	}
}

// "Elk City borough" is said of the borough, and not of Elk City.
func TestWhoseItIsIsntWhoItIs(t *testing.T) {
	for _, order := range []string{"Moor Heights|Elk City|Fern City|Reed City|Tide City", "Elk City|Moor Heights|Fern City|Reed City|Tide City"} {
		for _, says := range []string{"Elk City borough, not a city of its own", "Elk City's northern borough", "a borough of Elk City"} {
			newTableWorld(t)
			l, m := tableLead(t)
			p := &tablePlan{message: "all cities of Norland with their people", Row: "Each row is one city.", One: "city", Belongs: []string{"is a city of its own"}, Columns: []*tableColumn{{Name: "People", Kind: tableNumber, Unit: "people"}}}
			p.tidy()
			r := l.newTable(p)
			r.web.searched = tableSearchesMost
			var things []*tableThing
			for _, n := range strings.Split(order, "|") {
				one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Name: " + n + " | People: 900,000", "https://a.example/"}}}
				p.settle(one)
				things = append(things, one)
			}
			m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
				switch {
				case strings.HasPrefix(q.Title, "Whether they're"):
					var out []string
					for _, x := range regexp.MustCompile(`(?m)^(\d+)\. ([^|\n]+?) \|`).FindAllStringSubmatch(q.Words, -1) {
						out = append(out, x[1]+": "+map[bool]string{true: says + " - BREAKS", false: "a city - MEETS"}[x[2] == "Moor Heights"])
					}
					return strings.Join(out, "\n"), nil, true
				case strings.HasSuffix(q.Title, "compared"):
					return "POINT 1: B", nil, true
				}
				return "BELONGS: yes\n1: 900,000 [1]", nil, true
			}
			r.readAll(things)
			if in, out := r.rows(); thingNames(in) != "Elk City; Fern City; Reed City; Tide City" {
				t.Errorf("%s, %q: in the table are %s, left out %+v", order, says, thingNames(in), out)
			}
		}
	}
	// A short form of its own name isn't the other one.
	part := []*tableThing{{name: "Elk Tower North"}, {name: "Elk Tower"}, {name: "Fern Mast"}}
	for says, want := range map[string]int{"Elk Tower is a tower": 2, "Fern Mast — a mast": 3, "Fern Mast's twin": 0, "Elk Tower North: finished": 1, "Elk Tower (north), never finished": 2} {
		if got := nameInFront(says, part); got != want {
			t.Errorf("%q speaks of number %d", says, got)
		}
	}
}

// Rows of the first round that were put to a third reader in the second stay when it's stopped there: nobody has decided against them.
func TestAStopLeavesTheFirstRowsIn(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	p := &tablePlan{message: "8 lakes of Norland with their size", Row: "Each row is one lake.", One: "lake", Many: "8", Belongs: []string{"is a lake", "is in Norland"}, Columns: []*tableColumn{{Name: "Size", Asked: "size", Kind: tableNumber, Unit: "km²"}}}
	p.tidy()
	r := l.newTable(p)
	r.web.searched = tableSearchesMost
	lakes := func(names ...string) (out []*tableThing) {
		for _, n := range names {
			one := &tableThing{names: []string{n + " Lake"}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Lake: " + n + " Lake | Size: 640 km²", "https://a.example/"}}}
			p.settle(one)
			out = append(out, one)
		}
		return out
	}
	m.hook = func(ctx context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		switch {
		case strings.HasPrefix(q.Title, "Whether they're"): // three of the first four are elsewhere, which is too many to be believed; of nine it isn't
			var out []string
			for _, x := range regexp.MustCompile(`(?m)^(\d+)\. (\w+) Lake`).FindAllStringSubmatch(q.Words, -1) {
				out = append(out, x[1]+map[bool]string{true: ": a lake in Harland - BREAKS", false: ": a lake in Norland - MEETS"}[strings.Contains("Elk Fern Moor", x[2])])
			}
			return strings.Join(out, "\n"), nil, true
		case strings.HasSuffix(q.Title, "compared"): // the person stops it while a third decides
			l.stop()
			return "", takes(ctx, time.Minute), true
		}
		return "BELONGS: yes\n1: 640 km² [1]", nil, true
	}
	r.readAll(lakes("Elk", "Fern", "Moor", "Ash"))
	was, _ := r.rows()
	r.next(lakes("Reed", "Tide", "Wren", "Yew", "Oak"))
	if in, out := r.rows(); len(was) != 4 || !strings.Contains(thingNames(in), "Ash Lake; Elk Lake; Fern Lake; Moor Lake") {
		t.Errorf("%s were in the table, and after the stop %s, left out %+v", thingNames(was), thingNames(in), out)
	}
}

// A place counts as one the message names in small letters too, and "Sold" in a title is no name.
func TestANameHoweverTheMessageWritesIt(t *testing.T) {
	added := []map[int]string{{2: "SAID", 3: "ADDED"}, {2: "SAID", 3: "ADDED"}, {2: "SAID", 3: "ADDED"}}
	for _, x := range []struct{ message, one, two, stay string }{
		{"The ten oldest universities in Norland", "a university", "in Norland: a new version counts by its own day", "a university; in Norland: a new version counts by its own day"},
		{"the ten oldest universities in norland", "a university", "in Norland: a new version counts by its own day", "a university; in Norland: a new version counts by its own day"},
		{"The ten largest lakes in the US", "a lake", "in the US, by the whole area", "a lake; in the US, by the whole area"},
		{"The Ten Most Expensive Paintings Ever Sold", "it is a painting", "it was sold at a public sale", "it is a painting"},
		{"THE TEN OLDEST UNIVERSITIES IN NORLAND", "a university", "in Norland: a new version counts by its own day", "a university; in Norland: a new version counts by its own day"},
	} {
		p := &tablePlan{message: x.message, One: "thing", Row: "Each row is one thing.", Belongs: []string{x.one, x.two}}
		if p.asSaid(added); strings.Join(p.Belongs, "; ") != x.stay {
			t.Errorf("%s: it belongs when %q", x.message, p.Belongs)
		}
	}
}

// "Also closed ones" is a condition for which nothing would be missing.
func TestWhatLetsMoreInStays(t *testing.T) {
	added := []map[int]string{{2: "SAID", 3: "ADDED"}, {2: "SAID", 3: "ADDED"}, {2: "MEANT", 3: "ADDED"}}
	for _, x := range [][3]string{
		{"The eight longest rivers in Norland", "a river in Norland", "also rivers that lie only partly in Norland"},
		{"All mines of Norland", "a mine in Norland", "also closed ones"},
	} {
		p := &tablePlan{message: x[0], One: "thing", Row: "Each row is one thing.", Belongs: []string{x[1], x[2]}}
		if p.asSaid(added); strings.Join(p.Belongs, "; ") != x[1]+"; "+x[2] {
			t.Errorf("%s: it belongs when %q", x[0], p.Belongs)
		}
	}
}

// The word counts with the reason behind it as well.
func TestAnAddedOneWithItsReasonBehindIt(t *testing.T) {
	for _, says := range []string{"2: SAID - the message says paintings\n3: ADDED - nothing is said of a public sale", "2. SAID (paintings)\n3. ADDED (nothing is said of a public sale)", "2: not only MEANT, it's there - SAID\n3: not SAID, it's open - ADDED"} {
		newTableWorld(t)
		l, m := tableLead(t)
		l.goal = "The ten most expensive paintings ever sold"
		p := &tablePlan{message: l.goal, One: "painting", Row: "Each row is one painting.", Belongs: []string{"it is a painting", "it was sold at a public sale"}}
		m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) { return says, nil, true }
		if l.asMeant(p); strings.Join(p.Belongs, "; ") != "it is a painting" {
			t.Errorf("all three wrote %q: it belongs when %q", says, p.Belongs)
		}
	}
}

// The longest river, which nobody knew by heart, went for its rank, though both who read its page had taken that back.
func TestItsRankIsNoReasonWhereNobodyKnowsIt(t *testing.T) {
	for why, belongs := range map[string]bool{"rank 97, not among the three longest": true, "not one of the longest": true, "never finished, under construction since 2016": false} {
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
		p := &tablePlan{message: "the 3 longest bridges of Norland", Row: "Each row is one bridge.", One: "bridge", Many: "3", Belongs: []string{"is a finished bridge"}, Columns: []*tableColumn{{Name: "Length", Kind: tableNumber, Unit: "m"}}}
		p.tidy()
		r := l.newTable(p)
		one := &tableThing{names: []string{"Elk Bridge"}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Bridge: Elk Bridge | Length: 660 m", "https://a.example/"}}}
		p.settle(one)
		r.things, r.fits = []*tableThing{one}, map[*tableThing]*tableSuits{one: {all: 3}} // three don't know it
		asked := 0
		m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) {
			if asked++; asked == 1 {
				return "BELONGS: no, " + why, nil, true
			}
			return "BELONGS: yes\n1: 660 m [1]", nil, true
		}
		if told, err := r.readRow(context.Background(), l.lanes()[0], one, []int{0}, "Elk Bridge"); err != nil || told.belongs != belongs {
			t.Errorf("%q: %v, belongs %v", why, err, told.belongs)
		}
	}
}

// What the second round reads isn't among those there was no time for any more.
func TestReadAfterAllIsntLeftOut(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	p := &tablePlan{message: "the 210 lakes with their size", Row: "Each row is one lake.", One: "lake", Many: "210", Columns: []*tableColumn{{Name: "Size", Asked: "size", Kind: tableNumber, Unit: "km²"}}}
	p.tidy()
	r := l.newTable(p)
	r.web.searched = tableSearchesMost
	var things []*tableThing
	for i := range 230 {
		one := &tableThing{names: []string{fmt.Sprintf("Elk%c%c Lake", 'a'+i/26, 'a'+i%26)}, by: map[string]bool{"model 0": true}}
		one.facts = []tableLine{{fmt.Sprintf("Lake: %s | Size: %d km²", one.names[0], 1000+i), "https://a.example/"}}
		p.settle(one)
		things = append(things, one)
	}
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		if strings.HasPrefix(q.Title, "Whether they're") {
			return "1: a lake - MEETS", nil, true
		}
		return "BELONGS: yes\n1: " + regexp.MustCompile(`Size: (\d+ km²)`).FindStringSubmatch(q.Words)[1] + " [1]", nil, true
	}
	read := r.most(things)
	r.readAll(read)
	r.next(things[len(read):])
	in, out := r.rows()
	for _, x := range out {
		if strings.Contains("; "+thingNames(in)+";", "; "+x.name+";") {
			t.Errorf("%s has a row, and is left out as well: %s", x.name, x.why)
		}
	}
	if len(in) != 212 {
		t.Errorf("%d rows", len(in))
	}
}

// While the second round is read, nobody says of its things that they were given no answer.
func TestWhatIsBeingReadHasNoReasonYet(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
	p := &tablePlan{message: "3 lakes with their size", Row: "Each row is one lake.", One: "lake", Many: "3", Columns: []*tableColumn{{Name: "Size", Asked: "size", Kind: tableNumber, Unit: "km²"}}}
	p.tidy()
	r := l.newTable(p)
	r.web.searched = tableSearchesMost
	lake := func(n string) *tableThing {
		one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Lake: " + n + " | Size: 640 km²", "https://a.example/"}}}
		p.settle(one)
		return one
	}
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		if strings.HasPrefix(q.Title, "Whether they're") {
			return "1: a lake - MEETS\n2: a lake - MEETS\n3: a lake - MEETS", nil, true
		}
		_, out := r.rows() // what a version of the page that's brought now would say
		for _, x := range out {
			if x.why == "nobody gave an answer about it" {
				t.Errorf("while %s is being read it says of %s: %s", q.Title, x.name, x.why)
			}
		}
		return "BELONGS: yes\n1: 640 km² [1]", nil, true
	}
	r.readAll([]*tableThing{lake("Elk Lake"), lake("Fern Lake")})
	r.next([]*tableThing{lake("Moor Lake"), lake("Reed Lake"), lake("Tide Lake")})
}

// Three were asked for and there were three rows, two of them for one university. The next in line is read then.
func TestTwoNamesOfOneArentTwoRows(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	p := &tablePlan{message: "the 3 oldest universities with their year", Row: "Each row is one university.", One: "university", Many: "3", First: tableFirstBy{"Founded", "least"}, Columns: []*tableColumn{{Name: "Founded", Asked: "year", Kind: tableYear, Look: []string{"founded"}}}}
	p.tidy()
	r := l.newTable(p)
	r.web.searched = tableSearchesMost
	made := func(names ...string) (out []*tableThing) {
		for _, n := range names {
			n, year, _ := strings.Cut(n, ", ")
			one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Name: " + n + " | Founded: " + year, "https://a.example/"}}}
			p.settle(one)
			out = append(out, one)
		}
		return out
	}
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		switch {
		case strings.HasPrefix(q.Title, "Whether they're"):
			return "1: a university - MEETS\n2: a university - MEETS\n3: a university - MEETS", nil, true
		case q.Title == "What stands in it twice":
			return "1: SAME", nil, true
		}
		return "BELONGS: yes\n1: " + regexp.MustCompile(`Founded: (\d+)`).FindStringSubmatch(q.Words)[1] + " [1]", nil, true
	}
	r.readAll(made("Elk, 1088", "University of Elk, 1088", "Fern University, 1150"))
	r.next(made("Moor University, 1200"))
	r.twins()
	if in, out := r.rows(); len(in) != 3 {
		t.Errorf("3 were asked for, and in the table are %s; left out %+v", thingNames(in), out)
	}
}

// "Now the same for Asia." had all universities of Asia looked up: the eight stood in the message before it, and so did the columns.
func TestTheSameForAnotherPlace(t *testing.T) {
	first := "The eight oldest universities in Norland as a table: the year they were founded, and how many students they have. Only those with more than 5000 students."
	plan := func(many string) string {
		return `{"title": "Universities", "row": "Each row is one university in Harland.", "one": "university", "belongs": ["a university in Harland"], "out": [], "many": ` + many + `, "listed": [], "subject": "other",
"columns": [{"name": "Founded", "asked": "year they were founded", "kind": "year", "unit": "", "counts": "the year", "look": ["founded"], "of": []}, {"name": "Students", "asked": "how many students they have", "kind": "number", "unit": "students", "counts": "all of them", "look": ["students"], "of": []}],
"limits": [{"column": "Students", "least": "5000", "most": null, "asked": "more than 5000 students"}], "first": {"column": "Founded", "by": "least"}, "order": "Founded", "corners": ["old ones", "new ones"], "lists": ["List of universities"], "searches": ["oldest universities in Harland"]}`
	}
	for _, x := range []struct {
		message, earlier, many string
		want, limits           int
		faults                 bool
	}{
		{"Now the same for Harland.", first, "8", 8, 1, false},
		{"Now the twelve oldest of Harland.", first, "12", 12, 1, false},
		{"Now the twelve oldest of Harland.", first, "8", 0, 1, false}, // the message says another number
		{"Now the same for Harland.", "", "8", 0, 0, true},
	} {
		p, bad := readTablePlan(plan(x.many), x.message, x.earlier)
		if p == nil {
			t.Fatalf("%q: %v", x.message, bad)
		}
		if p.many != x.want || len(p.Limits) != x.limits || (len(bad) > 0) != x.faults {
			t.Errorf("%q after %q: %d of them, %d limits, wrong with it: %q", x.message, x.earlier, p.many, len(p.Limits), bad)
		}
	}
	if got := personBefore([]ChatMessage{{Role: "user", Content: "Hello"}, {Role: "user", Content: first}, {Role: "assistant", Content: "| 9 rows |"}}); got != first {
		t.Errorf("before it was asked %q", got)
	}
	if got := personBefore(nil); got != "" {
		t.Errorf("before the first message: %q", got)
	}
}

// Whoever plans the next table of a chat is told that the rest is as it was, and at the start of a chat isn't.
func TestThePlanAfterAnotherTable(t *testing.T) {
	newTableWorld(t)
	for _, before := range []string{"", "Earlier in this chat:\n\n[user]\nThe six largest lakes of Norland\n\n---\n"} {
		l, m := tableLead(t)
		l.goal, l.before, l.lately = "Now the same for Harland.", before, before
		words := ""
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if q.Title == "What goes into the table" && words == "" {
				words = q.Words
			}
			return "", nil, false
		}
		_, _ = l.tablePlanned("")
		if strings.Contains(words, "all the rest is as the person had asked before") != (before != "") || !strings.Contains(words, "Now the same for Harland.") {
			t.Errorf("after %q it was asked with %s", before, words)
		}
	}
}

// "Now the same for Finland" went to one computer once, which wrote it from memory without the third largest lake. After a table it's a table,
// and nobody has to be asked.
func TestTheSameTableForSomethingElse(t *testing.T) {
	newTableWorld(t)
	table := &LongRun{Hydra: true, Kind: "hydra-table", State: "done"}
	for _, x := range []struct {
		message string
		before  *LongRun
		want    bool
	}{
		{"Now the same for Harland.", table, true}, {"now the same for harland", table, true}, {"Great, do the same thing for Westland, but the ten largest", table, true}, {"Give me the same table with their depth in feet", table, true},
		{"Und jetzt das Gleiche für Harland", table, true}, {"Dasselbe bitte mit der Tiefe in Metern", table, true}, {"Maintenant la même chose pour la Westlande", table, true}, {"Ahora lo mismo para Harland", table, true},
		{"Now the same for Harland.", nil, false}, {"Now the same for Harland.", &LongRun{Kind: "hydra-table", State: "done"}, false}, {"Now the same for Harland.", &LongRun{Hydra: true, Kind: "hydra-table", State: "failed"}, false},
		{"Now the same for autumn.", &LongRun{Hydra: true, Kind: "hydra-pieces", State: "done"}, false},
		{"Are the two largest at the same height?", table, false}, {"Why is the depth the same for two of them?", table, false}, {"Write me a poem about them", table, false}, {"The same goes for Elk Lake, which you forgot", table, false},
		{"Now the same for Harland. " + strings.Repeat("And tell me a long story about it. ", 12), table, false},
	} {
		l, _ := tableLead(t)
		l.goal = x.message
		s := &Session{ID: "c", Messages: []SessionMessage{{Role: "user", Content: "The six largest lakes of Norland as a table"}, {Role: "assistant", LongRun: x.before, Content: "| a table |"}, {Role: "user", Content: x.message}, {Role: "assistant"}}}
		way, why := l.sameAgain(s)
		if (way != nil) != x.want || x.want && (way.id != "table" || why == "") {
			t.Errorf("%q: %+v, %q", x.message, way, why)
		}
		if x.want {
			if way, _ = l.pick(context.Background(), &generation{}, s, hydraMessage{text: x.message}); way == nil || way.id != "table" {
				t.Errorf("%q goes another way: %+v", x.message, way)
			}
		}
	}
}
