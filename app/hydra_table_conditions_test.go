package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// A verdict counts with its reason behind it too: "1. Elk River - BREAKS (a river in Harland)" is how a model wrote all six of a part on
// Dec 30 2026, and none of its votes counted. And the reason that's shown keeps its letters; one that's only the name again is none.
func TestAVerdictWithItsReasonBehindIt(t *testing.T) {
	for _, x := range []struct{ name, says, why string }{
		{"Elk River", "1. Elk River - BREAKS (a river in Harland)", "a river in Harland"},
		{"Elk River", "1: a river in Harland - BREAKS, it isn't in Norland", "a river in Harland"},
		{"Elk River", "1: BREAKS - a river in Harland", "a river in Harland"},
		{"Elk River", "1. **Elk River** | It's new, so no reason for BREAKS. → UNKNOWN", ""},
		{"Elk River", "1: Elk River - BREAKS", "it breaks a condition of the message"},
		{"C", "1: compiled language from 1972 - BREAKS", "compiled language from 1972"},
		{"Go", "1: Go, Google's language - BREAKS", "Google's language"},
		{"Elk River", "1: un río de Perú - BREAKS", "un río de Perú"},
		{"Elk River", "1: Île de Harland - BREAKS", "Île de Harland"},
		{"Elk River", "1: a song by Alex Moor (1987) - BREAKS", "a song by Alex Moor (1987)"},
	} {
		newTableWorld(t)
		l, m := tableLead(t)
		p := &tablePlan{message: "things of Norland with their length", Row: "Each row is one thing of Norland.", One: "thing", Belongs: []string{"is in Norland"}, Columns: []*tableColumn{{Name: "Length", Kind: tableNumber, Unit: "km"}}}
		p.tidy()
		r := l.newTable(p)
		r.web.searched = tableSearchesMost
		var things []*tableThing
		for _, n := range []string{x.name, "Fern", "Moor"} {
			one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Name: " + n + " | Length: 900 km", "https://a.example/"}}}
			p.settle(one)
			things = append(things, one)
		}
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			switch {
			case strings.HasPrefix(q.Title, "Whether they're"):
				return x.says, nil, true
			case strings.HasSuffix(q.Title, "compared"):
				return "POINT 1: B", nil, true
			}
			return "BELONGS: yes\n1: 900 km [1]", nil, true
		}
		r.readAll(things)
		why := ""
		if _, out := r.rows(); len(out) > 0 {
			why = strings.TrimPrefix(out[0].why, "it isn't what was asked for: ")
		}
		if why != x.why {
			t.Errorf("all three wrote %q of %s: it's left out for %q", x.says, x.name, why)
		}
	}
}

// What a plan has under "belongs" isn't always something each thing has to meet. "Larger than any other by the area the message measures"
// stood there for the ten largest lakes, and "the height is given as a whole number" for the highest mountains (Dec 30 2026), and readers
// went by the letter: every lake but the largest breaks it. Nor is a limit that a program holds against the pages' own figures a question of
// what somebody remembers, also when it's in words.
func TestWhatOnlyTheFiguresDecideIsntAsked(t *testing.T) {
	area := func() *tableColumn {
		return &tableColumn{Name: "Area", Asked: "area", Kind: tableNumber, Unit: "km²", Look: []string{"area", "surface"}}
	}
	height := func() *tableColumn {
		return &tableColumn{Name: "Height", Asked: "height", Kind: tableNumber, Unit: "m", Look: []string{"height", "elevation"}}
	}
	for _, x := range []struct {
		message string
		p       *tablePlan
		want    string
	}{
		{"The ten largest lakes in Norland with their area", &tablePlan{One: "lake", Many: "10", First: tableFirstBy{"Area", "most"}, Columns: []*tableColumn{area()},
			Belongs: []string{"a lake in Norland", "larger than any other by the area the message measures", "among the first ten by area"}}, "a lake in Norland"},
		{"The ten highest mountains of Norland with their height", &tablePlan{One: "mountain", Many: "10", First: tableFirstBy{"Height", "most"}, Columns: []*tableColumn{height()},
			Belongs: []string{"a mountain in Norland", "the height is given as a whole number of metres over sea level"}}, "a mountain in Norland"},
		{"Companies in Norland with more than a thousand employees", &tablePlan{One: "company", Limits: []*tableLimit{{Column: "Employees", Least: 1000., Asked: "more than a thousand employees"}},
			Columns: []*tableColumn{{Name: "Employees", Asked: "employees", Kind: tableNumber, Unit: "employees"}}, Belongs: []string{"is a company in Norland", "has more than a thousand employees"}}, "is a company in Norland"},
		{"The eight longest rivers in Norland with their length", &tablePlan{One: "river", Many: "8", First: tableFirstBy{"Length", "most"}, Columns: []*tableColumn{{Name: "Length", Asked: "length", Kind: tableNumber, Unit: "km"}},
			Belongs: []string{"a river in Norland", "rivers that lie only partly in Norland count, by their whole length"}}, "a river in Norland; rivers that lie only partly in Norland count, by their whole length"},
	} {
		l, m := tableLead(t)
		x.p.message, x.p.Row = x.message, "Each row is one "+x.p.One+" in Norland."
		x.p.tidy()
		r := l.newTable(x.p)
		var mu sync.Mutex
		asked := ""
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			mu.Lock()
			defer mu.Unlock()
			asked = regexp.MustCompile(`(?m)^A thing belongs when: (.*)$`).FindStringSubmatch(q.Words)[1]
			return "", nil, true
		}
		tableShare(l, hydraPool{Tries: 1}, r.fitJobs([]*tableThing{aRow("Elk", aFigure(900))}))
		if asked != x.want {
			t.Errorf("%s: what's asked is %q", x.message, asked)
		}
	}
}

// Rows come first: with one slow computer and a long table whoever holds the things against the conditions took the time of forty rows, and
// the twentieth stood after fifteen minutes instead of four.
func TestRowsComeBeforeTheConditions(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
	p := &tablePlan{message: "all rivers in Norland with their length", Row: "Each row is one river in Norland.", One: "river", Belongs: []string{"is a river", "is in Norland"}, Columns: []*tableColumn{{Name: "Length", Kind: tableNumber, Unit: "km"}}}
	p.tidy()
	r := l.newTable(p)
	r.web.searched, r.time = tableSearchesMost, 2*time.Second
	var things []*tableThing
	for i := range 100 {
		one := &tableThing{names: []string{fmt.Sprintf("Elk%c%c River", 'a'+i/26, 'a'+i%26)}, by: map[string]bool{"model 0": true}}
		one.facts = []tableLine{{fmt.Sprintf("River: %s | Length: %d km", one.names[0], 101+i), "https://rivers.example/"}}
		p.settle(one)
		things = append(things, one)
	}
	var mu sync.Mutex
	asked := 0
	m.hook = func(ctx context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		mu.Lock()
		asked++
		n := asked
		mu.Unlock()
		if n > 100 { // the time is over
			return "", takes(ctx, time.Minute), true
		}
		if strings.HasPrefix(q.Title, "Whether they're") {
			return "1: a river in Norland - MEETS", nil, true
		}
		return "BELONGS: yes\n1: " + regexp.MustCompile(`Length: (\d+ km)`).FindStringSubmatch(q.Words)[1] + " [1]", nil, true
	}
	r.readAll(things)
	if in, _ := r.rows(); len(in) < 97 {
		t.Errorf("a hundred answers made %d rows", len(in))
	}
}

// Two of three turned Elk Tools away for what they remember of it: nothing in front of them says where it is, and its own page says that it has
// moved. Whoever had read that page took it, and nobody asked again. Moor Tools goes, since its page says so too.
func TestAThingsOwnPageDecides(t *testing.T) {
	pages := map[string]string{"Elk Tools": "Its seat is in Fernwick in Norland since May 2026. It was founded in 1950", "Fern Tools": "Its seat is in Elk City in Norland. It was founded in 1960",
		"Moor Tools": "Its seat is in Tide in Harland. It was founded in 1970", "Reed Tools": "Its seat is in Elk City in Norland. It was founded in 1980"}
	wikiKnows(t, pages, nil)
	l, m := tableLead(t)
	p := &tablePlan{message: "companies with their seat in Norland and the year they were founded", Row: "Each row is one company with its seat in Norland.", One: "company", Belongs: []string{"is a company", "has its seat in Norland"},
		Columns: []*tableColumn{{Name: "Founded", Asked: "the year they were founded", Kind: tableYear}}}
	p.tidy()
	r := l.newTable(p)
	r.web.searched = tableSearchesMost
	var things []*tableThing
	for _, n := range []string{"Elk Tools", "Fern Tools", "Moor Tools", "Reed Tools"} {
		one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, article: wikiPageURL(n)}
		p.settle(one)
		things = append(things, one)
	}
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		switch {
		case strings.HasPrefix(q.Title, "Whether they're"): // from memory
			var out []string
			for _, x := range regexp.MustCompile(`(?m)^(\d+)\. (\w+)`).FindAllStringSubmatch(q.Words, -1) {
				out = append(out, x[1]+": "+map[bool]string{true: "a company in Harland - BREAKS", false: "a company in Norland - MEETS"}[x[2] == "Elk" || x[2] == "Moor"])
			}
			return strings.Join(out, "\n"), nil, true
		case strings.HasSuffix(q.Title, "compared"): // by the lines
			return "POINT 1: " + map[bool]string{true: "A", false: "B"}[strings.Contains(q.Words, "in Fernwick in Norland")], nil, true
		}
		at := regexp.MustCompile(`(?m)^\[(\d+)\].* founded in (\d+)`).FindStringSubmatch(q.Words)
		return "BELONGS: yes\n1: " + at[2] + " [" + at[1] + "]", nil, true
	}
	r.readAll(things)
	in, out := r.rows()
	if got := thingNames(in); got != "Elk Tools; Fern Tools; Reed Tools" || len(out) != 1 || out[0].why != "it isn't what was asked for: a company in Harland" {
		t.Errorf("in the table are %s, left out %+v", got, out)
	}
}

// "Les dix plus grandes îles de la Méditerranée" began with New Guinea and Madagascar (Dec 30 2026): ten of fifteen came from a list of the
// whole world, all three said of each that it's elsewhere, and since ten are more than half none was turned away for it.
func TestMoreThanHalfAreElsewhere(t *testing.T) {
	for _, elsewhere := range []int{7, 10} {
		newTableWorld(t)
		l, m := tableLead(t)
		p := &tablePlan{message: "the islands in the Norland Sea with their area", Row: "Each row is one island in the Norland Sea.", One: "island", Belongs: []string{"is an island", "is in the Norland Sea"}, Columns: []*tableColumn{{Name: "Area", Kind: tableNumber, Unit: "km²"}}}
		p.tidy()
		r := l.newTable(p)
		r.web.searched = tableSearchesMost
		var things []*tableThing
		for i := range 15 {
			one := &tableThing{names: []string{fmt.Sprintf("%s%c Island", map[bool]string{true: "Far", false: "Elk"}[i < elsewhere], 'a'+i)}, by: map[string]bool{"list a": true}}
			one.facts = []tableLine{{fmt.Sprintf("Island: %s | Area: %d km²", one.names[0], 9000-100*i), "https://islands.example/"}}
			p.settle(one)
			things = append(things, one)
		}
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			switch {
			case strings.HasPrefix(q.Title, "Whether they're"):
				var out []string
				for _, x := range regexp.MustCompile(`(?m)^(\d+)\. (Far|Elk)`).FindAllStringSubmatch(q.Words, -1) {
					out = append(out, x[1]+map[string]string{"Far": ": an island in the Harland Sea - BREAKS", "Elk": ": an island in the Norland Sea - MEETS"}[x[2]])
				}
				return strings.Join(out, "\n"), nil, true
			case strings.HasSuffix(q.Title, "compared"):
				return "POINT 1: " + map[bool]string{true: "B", false: "A"}[strings.HasPrefix(q.Title, "Far")], nil, true
			}
			return "BELONGS: yes\n1: " + regexp.MustCompile(`Area: (\d+ km²)`).FindStringSubmatch(q.Words)[1] + " [1]", nil, true // whoever reads a page takes nearly everything
		}
		r.readAll(things)
		if in, _ := r.rows(); len(in) != 15-elsewhere || strings.Contains(thingNames(in), "Far") {
			t.Errorf("%d of 15 are elsewhere, and in the table are %s", elsewhere, thingNames(in))
		}
	}
}

// In a table of the longest whoever holds the things against the conditions saw the list's figure alone, "Elk River | Length: 5,410 km", and not
// what the same row says of where it is. Nobody knows the Elk River by heart, so it stayed.
func TestWhereItIsStandsInTheRow(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	p := &tablePlan{message: "the 2 longest rivers in Norland with their length", Row: "Each row is one river in Norland.", One: "river", Many: "2", First: tableFirstBy{"Length", "most"}, Belongs: []string{"is a river", "is in Norland"},
		Columns: []*tableColumn{{Name: "Length", Asked: "length", Kind: tableNumber, Unit: "km"}}}
	p.tidy()
	r := l.newTable(p)
	r.web.searched = tableSearchesMost
	var things []*tableThing
	for i, x := range [][2]string{{"Elk River", "Harland"}, {"Fern River", "Norland"}, {"Moor River", "Norland"}} {
		one := &tableThing{names: []string{x[0]}, by: map[string]bool{"list a": true}, facts: []tableLine{{fmt.Sprintf("River: %s | Length: %d km | Land: %s", x[0], 5410-1000*i, x[1]), "https://rivers.example/"}}}
		p.settle(one)
		things = append(things, one)
	}
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		switch {
		case strings.HasPrefix(q.Title, "Whether they're"): // it goes by what stands there
			var out []string
			for _, x := range regexp.MustCompile(`(?m)^(\d+)\. (\w+ River)(.*)$`).FindAllStringSubmatch(q.Words, -1) {
				says := ": a river, and where it is isn't known - UNKNOWN"
				if strings.Contains(x[3], "Harland") {
					says = ": a river in Harland - BREAKS"
				} else if strings.Contains(x[3], "Norland") {
					says = ": a river in Norland - MEETS"
				}
				out = append(out, x[1]+says)
			}
			return strings.Join(out, "\n"), nil, true
		case strings.HasSuffix(q.Title, "compared"):
			return "POINT 1: B", nil, true
		}
		return "BELONGS: yes\n1: " + regexp.MustCompile(`Length: (\d+ km)`).FindStringSubmatch(q.Words)[1] + " [1]", nil, true
	}
	r.readAll(things)
	if in, out := r.rows(); thingNames(in) != "Fern River; Moor River" {
		t.Errorf("in the table are %s, left out %+v", thingNames(in), out)
	}
}

// Two of three readings of twenty mountains were cut off at the thirteenth and at the fourth (Dec 30 2026), so nobody's word on those behind
// them made two: one of 3,564 m stayed among the highest of the Alps, where one of 4,194 m went. Whoever is cut off is asked for the rest.
func TestWhoeverIsCutOffIsAskedForTheRest(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	p := &tablePlan{message: "mountains in Norland with their height", Row: "Each row is one mountain in Norland.", One: "mountain", Belongs: []string{"is a mountain", "is in Norland"}, Columns: []*tableColumn{{Name: "Height", Kind: tableNumber, Unit: "m"}}}
	p.tidy()
	r := l.newTable(p)
	r.web.searched = tableSearchesMost
	var things []*tableThing
	for _, n := range []string{"Elk Peak", "Fern Peak", "Moor Peak", "Reed Peak"} { // the last one is elsewhere
		one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Name: " + n + " | Height: 900 m", "https://a.example/"}}}
		p.settle(one)
		things = append(things, one)
	}
	all := []string{"1: a mountain in Norland - MEETS", "2: a mountain in Norland - MEETS", "3: a mountain in Norland - MEETS", "4: a mountain in Harland - BREAKS"}
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		switch {
		case strings.HasPrefix(q.Title, "Whether they're") && q.Chat != "":
			return "3: MEETS\n4: BREAKS", nil, true
		case strings.HasPrefix(q.Title, "Whether they're") && strings.Contains(q.Title, " reading"): // the second and the third argue about each
			return strings.Join(all[:2], "\n") + "\n3: a mountain in Norland, as far as", nil, true
		case strings.HasPrefix(q.Title, "Whether they're"):
			return strings.Join(all, "\n"), nil, true
		case strings.HasSuffix(q.Title, "compared"):
			return "POINT 1: B", nil, true
		}
		return "BELONGS: yes\n1: 900 m [1]", nil, true
	}
	send := l.send
	l.send = func(ctx context.Context, on hydraLane, q hydraPrompt) (hydraSaid, error) {
		said, err := send(ctx, on, q)
		said.Msg.Cut = strings.HasSuffix(said.Text, "as far as")
		return said, err
	}
	r.readAll(things)
	in, out := r.rows()
	if got := thingNames(in); got != "Elk Peak; Fern Peak; Moor Peak" || len(out) != 1 || out[0].why != "it isn't what was asked for: a mountain in Harland" {
		t.Errorf("in the table are %s, left out %+v", got, out)
	}
}

// Three chess players that a list leads to taught the program that "player" is what the rows are called. Alex Reed, whom two models named, isn't
// the footballer that Wikipedia has under his name: a search finds his own page, as it did before.
func TestANamesakeIsSomebodyElse(t *testing.T) {
	newTableWorld(t)
	about := map[string]string{"Mara Elk": "Norland chess player (born 1980)", "Ivo Fern": "Norland chess player", "Lena Moor": "Westland chess player (1901–1970)", "Alex Reed": "Harland football player (born 1990)"}
	web := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html")
		name := strings.ReplaceAll(strings.TrimPrefix(r.URL.Path, "/wiki/"), "_", " ")
		switch {
		case r.URL.Path == "/w/api.php": // Wikipedia: its few words on each
			var pages []map[string]any
			for _, n := range strings.Split(r.URL.Query().Get("titles"), "|") {
				if says, ok := about[n]; ok {
					pages = append(pages, map[string]any{"title": n, "description": says})
				} else {
					pages = append(pages, map[string]any{"title": n, "missing": true})
				}
			}
			json.NewEncoder(rw).Encode(map[string]any{"query": map[string]any{"pages": pages, "search": []any{}}})
		case r.URL.Path == "/html/": // the search
			if strings.Contains(r.URL.Query().Get("q"), "Alex Reed") {
				fmt.Fprintf(rw, `<html><body><div class="result results_links"><a class="result__a" href="//duckduckgo.com/l/?uddg=%s">Alex Reed, chess grandmaster</a><a class="result__snippet" href="x">Alex Reed</a></div></body></html>`, url.QueryEscape("http://"+r.Host+"/club"))
			}
		case r.URL.Path == "/club":
			fmt.Fprintf(rw, "<html><title>Alex Reed, chess grandmaster</title><body><p>%s</p><p>Alex Reed has been a chess grandmaster since 2011.</p></body></html>", strings.Repeat("The club has its games on Fridays. ", 8))
		default: // an article
			since := map[bool]string{true: "<p>" + name + " has been a chess grandmaster since 2001.</p>"}[strings.Contains(about[name], "chess")]
			fmt.Fprintf(rw, "<html><head><title>%[1]s - Wikipedia</title></head><body><p>%[1]s: %[2]s. %[3]s</p>%[4]s</body></html>", name, about[name], strings.Repeat("Much is known of this life. ", 14), since)
		}
	}))
	defer web.Close()
	wikiBaseFor, webSearchURLFor = func() string { return web.URL }, func() string { return web.URL + "/html/" }
	l, m := tableLead(t)
	p := &tablePlan{message: "all grandmasters of Norland and Westland with the year they became one", Row: "Each row is one grandmaster.", One: "grandmaster", Belongs: []string{"is a grandmaster of chess"},
		Lists: []string{"List of chess grandmasters"}, Columns: []*tableColumn{{Name: "Since", Asked: "the year they became one", Kind: tableYear, Look: []string{"since", "grandmaster"}}}}
	p.tidy()
	r := l.newTable(p)
	found := []tableFound{{name: "Alex Reed", by: "model 0"}, {name: "Alex Reed", by: "model 1"}}
	for _, n := range []string{"Mara Elk", "Ivo Fern", "Lena Moor"} {
		found = append(found, tableFound{name: n, by: "list a", link: wikiPageURL(n), line: "Name: " + n, at: "https://list.example/"})
	}
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		if strings.HasPrefix(q.Title, "Whether they're") {
			return "", nil, false
		}
		at := regexp.MustCompile(`(?m)^\[(\d+)\] .*grandmaster since (\d+)`).FindStringSubmatch(q.Words)
		if at == nil {
			return "BELONGS: no, a football player", nil, true
		}
		return "BELONGS: yes\n1: " + at[2] + " [" + at[1] + "]", nil, true
	}
	r.readAll(r.known(p.gather(found)))
	if in, out := r.rows(); thingNames(in) != "Alex Reed; Ivo Fern; Lena Moor; Mara Elk" {
		t.Errorf("in the table are %s, left out %+v", thingNames(in), out)
	}
}

// Before anybody has read its page a thing goes only when all say that it breaks a condition. Where they differ its page is read, and decides.
func TestBeforeItsPageIsReadAllHaveToSay(t *testing.T) {
	l, _ := tableLead(t)
	p := &tablePlan{message: "the 3 largest lakes of Norland", Row: "Each row is one lake.", One: "lake", Many: "3", Belongs: []string{"is a lake", "is in Norland"}, First: tableFirstBy{"Size", "most"},
		Columns: []*tableColumn{{Name: "Size", Asked: "largest", Kind: tableNumber, Unit: "km²"}}}
	p.tidy()
	r := l.newTable(p)
	r.fits = map[*tableThing]*tableSuits{}
	var things []*tableThing
	for i, f := range []tableSuits{{breaks: 3, all: 3}, {breaks: 2, all: 3}, {breaks: 2, all: 2}, {breaks: 1, all: 1}, {all: 3}, {all: 3}, {all: 3}} {
		one := &tableThing{names: []string{fmt.Sprint("Lake ", string(rune('A'+i)))}, by: map[string]bool{"list a": true}}
		p.settle(one)
		things = append(things, one)
		r.fits[one] = &f
	}
	if got := thingNames(r.unsuited(things, false)); got != "Lake A; Lake C" {
		t.Errorf("before their pages are read %s go", got)
	}
	if got := thingNames(r.unsuited(things, true)); got != "Lake A; Lake B; Lake C" {
		t.Errorf("then %s are in doubt", got)
	}
}

// Asia stood among the tallest buildings: both who looked the names over had said OUT, a continent, and two of the next three, but one read
// its row as that of the tower in it. All five count.
func TestWhoLookedItOverCountsToo(t *testing.T) {
	r := &tableRun{fits: map[*tableThing]*tableSuits{}}
	for _, x := range []struct {
		outs, breaks, all int
		goes              bool
	}{{2, 2, 3, true}, {0, 2, 3, false}, {2, 0, 3, false}, {2, 1, 3, false}, {1, 2, 3, true}, {0, 3, 3, true}, {2, 3, 3, true}} {
		one := &tableThing{name: "Asia", outs: x.outs}
		r.fits = map[*tableThing]*tableSuits{one: {breaks: x.breaks, all: x.all, why: "a continent"}}
		more := []*tableThing{one, {name: "a"}, {name: "b"}, {name: "c"}}
		if got := r.unsuited(more, false); (len(got) == 1) != x.goes {
			t.Errorf("%+v: %d go", x, len(got))
		}
	}
}

// The Bengaluru Turf Tower was never built, and stood among the ten tallest: a reader had turned it away, was asked which condition that breaks,
// and took it back. Nobody who had held it against the message knew it. And one of them had counted wrongly, so that what they said of a mast
// was said of it.
func TestNobodyIsTalkedOutOfIt(t *testing.T) {
	for _, x := range []struct {
		f       *tableSuits
		belongs bool
	}{{nil, true}, {&tableSuits{all: 3, meets: 1}, true}, {&tableSuits{all: 2}, false}, {&tableSuits{all: 3, breaks: 1}, false}, {&tableSuits{all: 1}, true}} {
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
		p := &tablePlan{message: "the tallest buildings", Row: "Each row is one building.", One: "building", Belongs: []string{"a completed building"}, Columns: []*tableColumn{{Name: "Height", Kind: tableNumber, Unit: "m"}}}
		p.tidy()
		r := l.newTable(p)
		one := &tableThing{names: []string{"Elk Tower"}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Building: Elk Tower | Height: 660 m", "https://a.example/"}}}
		p.settle(one)
		r.things, r.fits = []*tableThing{one}, map[*tableThing]*tableSuits{}
		if x.f != nil {
			r.fits[one] = x.f
		}
		asked := 0
		m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) {
			if asked++; asked == 1 {
				return "BELONGS: no, under construction since 2016, not confirmed completed", nil, true
			}
			return "BELONGS: yes\n1: 660 m [1]", nil, true
		}
		if told, err := r.readRow(context.Background(), l.lanes()[0], one, []int{0}, "Elk Tower"); err != nil || told.belongs != x.belongs || asked != 2 || !x.belongs && !strings.HasPrefix(told.why, "under construction") {
			t.Errorf("%+v: %v, belongs %v, for %q", x.f, err, told.belongs, told.why)
		}
	}
	var part []*tableThing
	for _, n := range []string{"Elk Tower", "Elk Tower North", "Fern Mast", "Moor", "Moor"} {
		part = append(part, &tableThing{name: n})
	}
	for says, want := range map[string]int{"Fern Mast — a mast in Norland": 3, "Elk Tower North: finished": 2, "Elk Tower, finished": 1, "Elk Towers of Norland": 0, "a mast like the Fern Mast": 0, "Moor | a town": 0, "": 0} {
		if got := nameInFront(says, part); got != want {
			t.Errorf("%q speaks of number %d", says, got)
		}
	}
}
