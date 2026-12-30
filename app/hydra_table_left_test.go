package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Only so many searches go out for one table. What nobody searched for any more isn't said to have no page or not to belong, and
// each thing's own page is searched for before anything that others still lack.
func TestThingsNobodySearchedFor(t *testing.T) {
	w := newTableWorld(t)
	cameras := func(n, left int) (*tableRun, *tableModels, []*tableThing) {
		l, m := tableLead(t)
		r := l.newTable(&tablePlan{message: "cameras with weight and price", Row: "Each row is one camera.", One: "camera", many: n, order: -1, rank: -1, Columns: []*tableColumn{aColumn(tableNumber, "Weight", "grams"), aColumn(tableNumber, "Price", "US dollars")}})
		r.web.searched = tableSearchesMost - left
		var things []*tableThing
		for i := range n {
			x := &tableThing{names: []string{fmt.Sprintf("Harbor K%d", 101+i)}, by: map[string]bool{"model 0": true}}
			r.p.settle(x)
			things = append(things, x)
		}
		return r, m, things
	}
	r, _, things := cameras(3, 0)
	things[0].facts = []tableLine{{"Name: Harbor K101 | Weight: 440 g", "https://cameras.example/list"}}
	r.l.send = func(_ context.Context, _ hydraLane, _ hydraPrompt) (hydraSaid, error) {
		return hydraSaid{Text: "BELONGS: yes\n1: 440 g [1]\n2: NOT THERE", Chat: "x"}, nil
	}
	r.readAll(things)
	in, out := r.rows()
	said := r.reply(in, out, nil, true)
	if len(in) != 1 || len(out) != 2 || strings.Contains(out[0].why, "no page about it was found") || strings.Contains(said, "could be shown to belong") || !strings.Contains(said, "Harbor K102 and Harbor K103") {
		t.Errorf("%d rows, left out %+v\n%s", len(in), out, said)
	}

	// Of 500 that were asked for 400 were found, and there's time for 200: the reply says that there are more.
	r, _, things = cameras(400, 9)
	r.p.many = 500
	if got := r.most(things); len(got) != tableThingsMax || len(r.left) != 200 || r.left[0].name != "Harbor K301" {
		t.Errorf("%d are looked up, %d left out", len(got), len(r.left))
	}

	// Twelve searches for twelve cameras, whose price stands nowhere.
	r, _, things = cameras(12, 12)
	r.l.send = func(_ context.Context, _ hydraLane, q hydraPrompt) (hydraSaid, error) {
		return hydraSaid{Text: "BELONGS: yes\n1: 440 g [" + askedLineWith(q.Words, "440 g") + "]\n2: NOT THERE", Chat: "x"}, nil
	}
	site := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, q *http.Request) {
		fmt.Fprintf(rw, "<html><title>%[1]s, a camera</title><body><p>%[2]s</p><p>The %[1]s weighs 440 g.</p></body></html>", q.URL.Query().Get("c"), strings.Repeat("Many people like to carry it around. ", 8))
	}))
	defer site.Close()
	ddg := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, q *http.Request) {
		name := regexp.MustCompile(`Harbor K\d+`).FindString(q.URL.Query().Get("q"))
		w.mu.Lock()
		w.searches = append(w.searches, name)
		w.mu.Unlock()
		fmt.Fprintf(rw, `<html><body><div class="result results_links"><a class="result__a" href="//duckduckgo.com/l/?uddg=%s">%s, a camera</a><a class="result__snippet" href="x">%s</a></div></body></html>`, url.QueryEscape(site.URL+"/?c="+url.QueryEscape(name)), name, name)
	}))
	defer ddg.Close()
	webSearchURLFor, tableSearchGap = func() string { return ddg.URL + "/html/" }, 5*time.Millisecond
	r.readAll(things)
	if in, _ = r.rows(); len(in) != 12 {
		t.Errorf("of 12 cameras %d are in the table; searched for: %v", len(in), w.searches)
	}
}

// Web search is switched off in Settings while a table is being looked up: from then on nothing is read any more.
func TestTheWebSwitchedOffInTheMiddle(t *testing.T) {
	w := newTableWorld(t)
	l, _ := tableLead(t)
	web := newTableWeb(l)
	if _, err := web.read(context.Background(), w.wiki.URL+"/wiki/Elk_Canyon_National_Park"); err != nil {
		t.Fatal(err)
	}
	l.app.updateConfig(func(c *Config) { c.WebOff = true })
	if _, err := web.read(context.Background(), w.wiki.URL+"/wiki/Gull_Point_National_Park"); !errors.Is(err, errWebOff) {
		t.Errorf("a page is read: %v", err)
	}
	if got := web.wiki(context.Background(), "national parks", 5); len(got) > 0 {
		t.Errorf("Wikipedia is asked: %+v", got)
	}
	if w.mu.Lock(); len(w.reads) != 1 {
		t.Errorf("read: %v", w.reads)
	}
	w.mu.Unlock()
}

// Whoever plans a table has the person's notes. What it wants looked up goes out without their name, their address and their
// numbers, the lists as well as the searches.
func TestWhatAPlansListsSendOut(t *testing.T) {
	newTableWorld(t)
	var mu sync.Mutex
	var sent []string
	wiki := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent = append(sent, r.URL.Query().Get("titles")+r.URL.Query().Get("srsearch"))
		mu.Unlock()
		json.NewEncoder(rw).Encode(map[string]any{"query": map[string]any{"pages": []any{}, "search": []any{}}})
	}))
	defer wiki.Close()
	wikiBaseFor = func() string { return wiki.URL }
	l, _ := tableLead(t)
	l.app.updateConfig(func(c *Config) { c.Owner = "Alex Rivera" })
	l.goal = "A table of all hotels near our office with price and stars"
	r := l.newTable(&tablePlan{message: l.goal, Row: "Each row is one hotel.", Lists: []string{"List of hotels near Alex Rivera, alex@example.com, +1 (555) 010-9999"}})
	r.findPages(context.Background(), func(*tablePage) bool { return true })
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 2 {
		t.Errorf("it was asked %d times", len(sent))
	}
	for _, s := range sent {
		if !strings.Contains(s, "List of hotels near") || strings.Contains(s, "Rivera") || strings.Contains(s, "example.com") || strings.Contains(s, "555") {
			t.Errorf("Wikipedia gets %q", s)
		}
	}
}

// Without a connection it says so, and doesn't have models look over names nobody can look up.
func TestATableWithoutAConnection(t *testing.T) {
	w := newTableWorld(t)
	for _, s := range []*httptest.Server{w.wiki, w.site, w.ddg} {
		s.Close()
	}
	l, m := tableLead(t)
	if end := l.aTable(); end.Text != "" || !strings.Contains(end.Why, "could be reached from this computer") {
		t.Errorf("%+v", end)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for title := range m.by {
		if strings.HasPrefix(title, "Which belong") || strings.HasPrefix(title, "What's missing") {
			t.Errorf("somebody was still asked: %s", title)
		}
	}
}

// What comes first by a list's figure is looked up, though another list has an old one for it, no model picks it, and whoever
// looked the names over turned it away: its own pages say whether it belongs.
func TestTheLargestIsntForgotten(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	p := &tablePlan{message: "the 2 largest makers with their revenue", Row: "Each row is one maker.", One: "maker", Many: "2", First: tableFirstBy{"Revenue", "most"},
		Columns: []*tableColumn{{Name: "Revenue", Asked: "revenue", Kind: tableNumber, Unit: "billion US dollars"}}}
	p.tidy()
	r := l.newTable(p)
	var things []*tableThing
	for _, x := range [][]string{{"Dorn", "Name: Dorn | Revenue USD (in billions): 447"}, {"Cedar", "Name: Cedar | Revenue USD (in billions): 555"}, {"Acme", "Rank: 1 | Company: Acme | Revenue ($B) USD: $177.9", "Ranks: 1 | Name: Acme | Revenue USD (in billions): 717"}, {"Borel", "Name: Borel | Revenue USD (in billions): 713"}, {"Elk", "Name: Elk | Revenue USD (in billions): 12"}} {
		one := &tableThing{names: []string{x[0]}, by: map[string]bool{"model 0": true}}
		for i, line := range x[1:] {
			one.facts = append(one.facts, tableLine{line, fmt.Sprint("https://makers.example/", len(x)-i)})
		}
		p.settle(one)
		things = append(things, one)
	}
	title := &tableThing{names: []string{"Makers of the World"}, by: map[string]bool{"list https://makers.example/9": true}, facts: []tableLine{{"Makers of the World | Revenue USD (in billions): 717", "https://makers.example/9"}}}
	p.settle(title) // nothing else speaks for it: whoever looks may turn it away
	if s := r.brief(things[2], 200); !strings.Contains(s, "717") {
		t.Errorf("whoever picks sees %q", s)
	}
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		if strings.HasPrefix(q.Title, "Which belong") {
			return "1: OUT\n2: OUT\n3: IN\n4: IN\n5: OUT\n6: OUT", nil, true // Acme and Borel, as they stand by their names, Elk, and that title
		}
		return "", errors.New("nobody picks any"), true
	}
	in := r.lookAll(append(things, title))
	if len(in) != 4 || len(r.left) != 2 || r.left[0].name != "Elk" || r.left[1].name != "Makers of the World" {
		t.Errorf("%d stay, left out %+v", len(in), r.left)
	}
	if got := r.choose(in); got[0].name != "Acme" || got[1].name != "Borel" {
		t.Errorf("%s and %s come first", got[0].name, got[1].name)
	}
}

// But a list of countries by their area begins with the whole Earth. All said that it can't belong, and it stood in the table as the largest
// country, since what's among the first stays. So these are held against the message by themselves. A new one that nobody has heard of stays.
func TestTheWholeEarthIsNoCountry(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	p := &tablePlan{message: "the 3 largest countries with their area", Row: "Each row is one country.", One: "country", Many: "3", First: tableFirstBy{"Area", "most"}, Belongs: []string{"is a country"},
		Columns: []*tableColumn{{Name: "Area", Asked: "area", Kind: tableNumber, Unit: "km²", Look: []string{"total", "area"}}}}
	p.tidy()
	r := l.newTable(p)
	var things []*tableThing
	for _, x := range [][2]string{{"Earth", "Country: Earth | Total in km²: 510,072,000"}, {"Harland", "Country: Harland | Total in km²: 17,098,246"}, {"Newland", "Country: Newland | Total in km²: 12,000,000"}, {"Norland", "Country: Norland | Total in km²: 9,984,670"}, {"Sudland", "Country: Sudland | Total in km²: 9,833,520"}} {
		one := &tableThing{names: []string{x[0]}, by: map[string]bool{"model 0": true}, facts: []tableLine{{x[1], "https://lands.example/"}}}
		p.settle(one)
		things = append(things, one)
	}
	var mu sync.Mutex
	asked := 0
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		lines := regexp.MustCompile(`(?m)^(\d+)\. (\w+)`).FindAllStringSubmatch(q.Words, -1)
		var out []string
		switch {
		case strings.HasPrefix(q.Title, "Which belong"):
			for _, x := range lines {
				out = append(out, x[1]+": "+map[bool]string{true: "OUT", false: "IN"}[x[2] == "Earth" || x[2] == "Newland"])
			}
		case strings.HasPrefix(q.Title, "Whether they're what was asked for"):
			mu.Lock()
			asked++
			mu.Unlock()
			for _, x := range lines {
				out = append(out, x[1]+": "+map[string]string{"Earth": "a planet - BREAKS", "Newland": "nobody knows it - UNKNOWN"}[x[2]]+strings.Repeat("a country - MEETS", map[bool]int{true: 0, false: 1}[x[2] == "Earth" || x[2] == "Newland"]))
			}
		}
		return strings.Join(out, "\n"), nil, true
	}
	var names []string
	for _, x := range r.suited(r.lookAll(things)) {
		names = append(names, x.name)
	}
	slices.Sort(names)
	if got := strings.Join(names, " "); got != "Harland Newland Norland Sudland" || asked != 3 || len(r.left) != 1 || r.left[0] != (tableLeft{"Earth", "it isn't what was asked for: a planet", "https://lands.example/"}) {
		t.Errorf("%q stay, asked %d times, left out %+v", got, asked, r.left)
	}
}

// One park under two names has one row. A program finds the rows that say the same, and a model says whether they're one.
func TestOneThingInTwoLanguages(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	p := &tablePlan{message: "Nationalparks mit Größe und Gründungsjahr", Row: "Each row is one Nationalpark.", One: "Nationalpark", Columns: []*tableColumn{{Name: "Größe", Kind: tableNumber, Unit: "km²", Asked: "Größe"}, {Name: "Gründungsjahr", Kind: tableYear, Asked: "Gründungsjahr"}}}
	p.tidy()
	r := l.newTable(p)
	year := func(n int) tableCell {
		return tableCell{Value: fmt.Sprint(n), Num: float64(n), URL: "https://a.example/", How: tableOnce}
	}
	r.things = []*tableThing{aRow("Western Elk Lagoon", aFigure(786), year(1990)), aRow("Nationalpark Westliche Elchlagune", aFigure(786), tableCell{}), aRow("Nationalpark Westliches Elchhaff", aFigure(785.9), year(1990)), aRow("Harbor Moor", aFigure(100), year(1990)), aRow("Hafenmoor", aFigure(103.23), year(1990)),
		aRow("Cedar 5", aFigure(311.5), year(1990)), aRow("Zeder 6", aFigure(311.5), year(1990)), aRow("Pine", aFigure(20), year(1990)), aRow("Fir", aFigure(20), year(1990))}
	asked := ""
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		asked = q.Words
		return "1: SAME\n2: TWO", nil, true
	}
	r.twins()
	in, out := r.rows()
	if len(in) != 8 || len(out) != 1 || out[0].name != "Western Elk Lagoon" || out[0].why != "it's the same as Nationalpark Westliches Elchhaff" {
		t.Errorf("%d rows, left out %+v", len(in), out)
	}
	if !strings.Contains(asked, "1. Western Elk Lagoon | Größe: 786 km² | Gründungsjahr: 1990\n   Nationalpark Westliches Elchhaff") || !strings.Contains(asked, "2. Harbor Moor") || strings.Contains(asked, "3. ") {
		t.Errorf("asked about: %s", asked)
	}
	// A name with something in brackets behind it may be the same one without: they stood in a table of twelve mountains as two,
	// and the twelfth was missing (Dec 29 2026). Two with different brackets are two.
	castle, alone := aRow("Castle Peak (Norland)", aFigure(4350.2), year(1873)), aRow("Castle Peak", aFigure(4352.2), year(1873))
	r.things = []*tableThing{castle, alone, aRow("Bear Lake (Norland)", aFigure(870), year(1901)), aRow("Bear Lake (Sudland)", aFigure(871), year(1901))}
	castle.aside, r.things[2].aside, r.things[3].aside = "norland", "norland", "sudland"
	castle.name = "Castle Peak (Norland)" // the two lakes have one name here, and nobody takes them for one by that
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		asked = q.Words
		return "1: SAME", nil, true
	}
	r.twins()
	if in, out := r.rows(); len(in) != 3 || len(out) != 1 || !strings.Contains(asked, "1. Castle Peak (Norland) | ") || strings.Contains(asked, "Bear Lake") {
		t.Errorf("%d rows, left out %+v, asked about: %s", len(in), out, asked)
	}
	// And a German name with its hyphen is one from the beginning.
	if got := p.gather([]tableFound{{name: "Elch-Nationalpark"}, {name: "Nationalpark Elch"}, {name: "Elch"}}); len(got) != 1 {
		t.Errorf("%d of one", len(got))
	}
}

// A list of countries by their people leads to "Demographics of Norland", which says nothing of its capital. The country's own
// article is read instead, but never another place of that name.
func TestAPageAboutOneSideOfACountry(t *testing.T) {
	wikiKnows(t, map[string]string{"Demographics of Norland": "Overview of the people", "Norland": "Country in the north", "Economy of the Elk Isles": "National economy", "Elk Isles": "Island country in the west",
		"Cedar, Westland": "Town in Westland", "Cedar": "Country house in Eastland", "Reading": "Taking in the meaning of letters", "Lantern": "1897 novel by Mara Ellery", "Tide (country)": "Country in the south", "Demographics of Tide (country)": "Overview"}, nil)
	l, _ := tableLead(t)
	p := &tablePlan{message: "all countries with their capital", Row: "Each row is one country.", One: "country", Columns: []*tableColumn{{Name: "Capital"}}}
	p.tidy()
	r := l.newTable(p)
	wiki := wikiBaseFor() + "/wiki/"
	things := r.known(p.gather([]tableFound{
		{name: "Norland", by: "list a", link: wiki + "Norland"}, {name: "Norland", by: "list b", link: wiki + "Demographics_of_Norland"}, // whichever list comes last
		{name: "Elk Isles", by: "list b", link: wiki + "Economy_of_the_Elk_Isles"}, {name: "Tide", by: "list b", link: wiki + "Demographics_of_Tide_(country)"},
		{name: "Cedar", by: "list c", link: wiki + "Cedar,_Westland"},                // not the house in Eastland
		{name: "Reading", by: "list d", link: "https://atlas.example/towns/reading"}, // that's where another site leads: the article may be about something else
		{name: "Lantern", by: "model 0"},
	}))
	for name, want := range map[string]string{"Norland": "Norland", "Elk Isles": "Elk_Isles", "Tide": "Tide_(country)", "Cedar": "Cedar,_Westland", "Reading": "", "Lantern": ""} {
		for _, x := range things {
			if x.name == name && strings.TrimPrefix(x.article, wiki) != strings.NewReplacer("(", "%28", ")", "%29", ",", "%2C").Replace(want) && strings.TrimPrefix(x.article, wiki) != want {
				t.Errorf("%s: %q", name, x.article)
			}
		}
	}
	// Two lists of one page that lead to both of Norland's pages don't mean two countries.
	l2, m := tableLead(t)
	q := *p
	if got := thingsOfAList(t, l2.newTable(&q), m, [][3]string{{"Norland", "Norland", "1"}, {"Elk Isles", "Elk_Isles", "2"}, {"Fern", "Fern", "3"}, {"Pine", "Pine", "4"}}, [][3]string{{"Norland", "Demographics_of_Norland", "5"}, {"Elk Isles", "Economy_of_the_Elk_Isles", "6"}, {"Fern", "Fern", "7"}, {"Pine", "Pine", "8"}}); thingNames(got) != "Elk Isles; Fern; Norland; Pine" {
		t.Errorf("four countries are: %s", thingNames(got))
	}
	// Where a search finds nothing, the article of just that name is read after all: whoever reads it says whether it's one.
	for _, x := range things {
		if x.name != "Lantern" {
			continue
		}
		if pages, went := r.pagesFor(context.Background(), x); len(pages) != 1 || !went || !strings.HasSuffix(pages[0].url, "/wiki/Lantern") {
			t.Errorf("read for a novel: %+v", pages)
		}
	}
}

// Two years are no telephone number, and a telephone number is no title.
func TestSeasonsInASearch(t *testing.T) {
	newTableWorld(t)
	l, _ := tableLead(t)
	w := newTableWeb(l)
	for q, want := range map[string]string{"Harbor League 2010-2011 season": "Harbor League 2010-2011 season", "Harbor League 2010/2011": "Harbor League 2010/2011", "Acme +1 555 010 4477 company": "Acme company", "Acme 555-010-4477": "Acme", "2010-2011 alex@acme.example": "2010-2011"} {
		if got := w.searchFor(q); got != want {
			t.Errorf("%q is searched for as %q", q, got)
		}
	}
	sent := sentOut(t)
	if _, err := w.articles(context.Background(), []string{"Acme +1 555 010 4477", "alex@acme.example", "Harbor League 2010-2011"}); err != nil || strings.Join(sent(), "|") != "Harbor League 2010-2011" {
		t.Errorf("Wikipedia gets %q, %v", sent(), err)
	}
}

// The ten tallest buildings came without two of them (Dec 30 2026). One reading put the Harbor Finance Center together with the Cedar Finance
// Centre, and nobody was told. The other was only known by its name, which several models had named, and whoever looked the names over
// turned it away.
func TestTheTallestAreAllThere(t *testing.T) {
	for _, x := range []struct {
		name          string
		first, second string // what two computers say of Harbor, Cedar and Elk
		kind          string // and of Elk, when they're asked what it is
		want          string
	}{
		{"one puts two together", "1: SAME 2\n2: IN\n3: IN", "1: IN\n2: IN\n3: IN", "MEETS", "Harbor Finance Center|Cedar Finance Centre|Elk Zun"},
		{"both do", "1: SAME 2\n2: IN\n3: IN", "1: IN\n2: SAME 1\n3: IN", "MEETS", "Cedar Finance Centre|Elk Zun"},
		{"both turn away what two models have named", "1: IN\n2: IN\n3: OUT", "1: IN\n2: IN\n3: OUT", "MEETS", "Harbor Finance Center|Cedar Finance Centre|Elk Zun"},
		{"and it's no building", "1: IN\n2: IN\n3: OUT", "1: IN\n2: IN\n3: OUT", "BREAKS", "Harbor Finance Center|Cedar Finance Centre"},
	} {
		newTableWorld(t)
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"}, hydraLane{device: "b", name: "Travel"})
		p := &tablePlan{message: "the 2 tallest buildings with their height", Row: "Each row is one building.", One: "building", Many: "2", First: tableFirstBy{"Height", "most"}, Belongs: []string{"is a building"},
			Columns: []*tableColumn{{Name: "Height", Asked: "height", Kind: tableNumber, Unit: "m", Look: []string{"height"}}}}
		p.tidy()
		r := l.newTable(p)
		var things []*tableThing
		for _, one := range []*tableThing{
			{names: []string{"Harbor Finance Center"}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Building: Harbor Finance Center | Height: 599 m", "https://a.example/"}}},
			{names: []string{"Cedar Finance Centre"}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Building: Cedar Finance Centre | Height: 530 m", "https://b.example/"}}},
			{names: []string{"Elk Zun"}, by: map[string]bool{"model 0": true, "model 1": true}}} {
			p.settle(one)
			things = append(things, one)
		}
		var mu sync.Mutex
		looked := 0
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			mu.Lock()
			defer mu.Unlock()
			if strings.HasPrefix(q.Title, "Whether they're what was asked for") {
				return regexp.MustCompile(`(?m)^(\d+)\. (?:Elk (Zun)|\w+).*$`).ReplaceAllStringFunc(q.Words[strings.Index(q.Words, "\n1. ")+1:strings.Index(q.Words, "\n\nA thing belongs")], func(l string) string {
					n, _, _ := strings.Cut(l, ".")
					return n + ": what it is - " + map[bool]string{true: x.kind, false: "MEETS"}[strings.Contains(l, "Elk Zun")]
				}), nil, true
			}
			if strings.HasPrefix(q.Title, "What has two names") {
				return "1: two of them - " + map[bool]string{true: "SAME", false: "TWO"}[x.name == "both do"], nil, true
			}
			said := []string{x.first, x.second}[looked%2]
			looked++
			var out []string // they come by their names: Cedar, Elk, Harbor
			at := map[string]string{}
			for _, l := range regexp.MustCompile(`(?m)^(\d+)\. (\w+)`).FindAllStringSubmatch(q.Words, -1) {
				at[l[2]] = l[1]
			}
			for _, l := range regexp.MustCompile(`(\d): (\w+) ?(\d?)`).FindAllStringSubmatch(said, -1) {
				names := []string{"", "Harbor", "Cedar", "Elk"}
				n, _ := strconv.Atoi(l[1])
				to, _ := strconv.Atoi(l[3])
				out = append(out, strings.TrimSpace(at[names[n]]+": "+l[2]+" "+at[names[to]]))
			}
			return strings.Join(out, "\n"), nil, true
		}
		left := map[string]bool{}
		for _, o := range r.suited(r.lookAll(things)) {
			left[o.name] = true
		}
		for _, name := range []string{"Harbor Finance Center", "Cedar Finance Centre", "Elk Zun"} {
			if name == "Harbor Finance Center" && x.name == "both do" {
				if left["Harbor Finance Center"] && left["Cedar Finance Centre"] {
					t.Errorf("%s: %v stay", x.name, left)
				}
				continue
			}
			if left[name] != strings.Contains(x.want, name) && x.name != "both do" {
				t.Errorf("%s: %v stay", x.name, left)
			}
		}
	}
}

// The old name and the new one of a building, of which only one has a number in it, are held against each other. Two versions aren't.
func TestAnOldNameAndANewOne(t *testing.T) {
	p := &tablePlan{One: "building"}
	for _, x := range []struct {
		a, b string
		want bool
	}{{"Merdeka 118", "Merdeka Maybank Tower", false}, {"Harbor 8", "Harbor 9", true}, {"Harbor 8", "Harbor 8 Plus", true}, {"Castle Peak", "Castle Peak (Norland)", false}} {
		if got := p.otherFigures(x.a, x.b); got != x.want {
			t.Errorf("%s and %s: %v", x.a, x.b, got)
		}
	}
}
