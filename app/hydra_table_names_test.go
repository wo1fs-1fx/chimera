package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Two things that only a word, a point or what stands in brackets tells apart are two rows. One that's missing would be said
// nowhere.
func TestNamesThatAreNearlyAlike(t *testing.T) {
	p := &tablePlan{message: "x", Row: "Each row is one thing.", One: "thing", Columns: []*tableColumn{{Name: "Size"}}}
	p.tidy()
	wiki := wikiBaseFor() + "/wiki/"
	names := func(found ...tableFound) string {
		p := *p
		var out []string
		for _, x := range p.gather(found) {
			p.settle(x)
			out = append(out, x.name)
		}
		return strings.Join(out, ", ")
	}
	by := func(who string, names ...string) (found []tableFound) {
		for _, n := range names {
			found = append(found, tableFound{name: n, by: who})
		}
		return found
	}
	for _, x := range []struct{ got, want string }{
		{names(by("model 0", "Harbor OS 1.0", "Harbor OS 10", "Harbor OS 1.1", "Harbor OS 11")...), "Harbor OS 1.0, Harbor OS 10, Harbor OS 1.1, Harbor OS 11"},
		{names(by("model 0", "Tablet (9th generation)", "Tablet (10th generation)", "Tablet Air (4th generation)")...), "Tablet (9th generation), Tablet (10th generation), Tablet Air"},
		{names(append(by("model 0", "Moor Beast (1954)", "Moor Beast (1998)"), by("model 1", "Moor Beast (1998 film)", "Moor Beast (1954)")...)...), "Moor Beast (1954), Moor Beast (1998 film)"},
		{names(tableFound{name: "Springfield", by: "list x", link: wiki + "Springfield,_Norland"}, tableFound{name: "Springfield", by: "list x", link: wiki + "Springfield,_Eastland"}, tableFound{name: "Cedar", by: "list x", link: wiki + "Cedar"}), "Springfield, Norland, Springfield, Eastland, Cedar"},
		{names(tableFound{name: "Moor Beast", by: "list x", link: wiki + "Moor_Beast_(1954_film)"}, tableFound{name: "Moor Beast", by: "list x", link: wiki + "Moor_Beast_(1998_film)"}), "Moor Beast (1954 film), Moor Beast (1998 film)"},
		{names(append(by("model 0", "Cedar (Norland)", "Elk"), by("model 1", "Cedar", "Elk (closed)")...)...), "Cedar, Elk"}, // one of each: what's in brackets only says something of it
	} {
		if x.got != x.want {
			t.Errorf("%s\nand not %s", x.got, x.want)
		}
	}
	// Wikipedia has one article for a phone and its larger sister.
	all := p.gather(by("model 0", "Harbor 8", "Harbor 8 Plus", "Harbor 15 Pro", "Harbor 15 Pro Max", "Harbor X5", "Harbor X5 II", "Old Harbor 15 Pro", "Harbor X5 Mark II"))
	for i, a := range []string{"8", "8", "15", "15", "5", "5", "15", "5"} {
		all[i].article = wiki + a
	}
	if all = p.oneArticle(all); len(all) != 6 {
		t.Errorf("6 phones are %d", len(all))
	}
	if a, b := (&tableThing{name: "Harbor 17 Pro"}), (&tableThing{name: "Harbor 17 Pro Max"}); p.mayBeOne(a, b) {
		t.Error("two phones may be one")
	}
}

// A number alone is no name: 12 is a phone, a number of megapixels, a day and an hour.
func TestANumberIsNoName(t *testing.T) {
	things := func(one string, names ...string) []*tableThing {
		p := &tablePlan{message: "x", One: one, Columns: []*tableColumn{{Name: "Size"}}}
		p.tidy()
		var found []tableFound
		for _, n := range names {
			found = append(found, tableFound{name: n})
		}
		all := p.gather(found)
		for _, x := range all {
			p.settle(x)
		}
		return all
	}
	holds := func(c *tableColumn, x *tableThing, all []*tableThing, value, line string) string {
		cell, why, _ := c.hold(tableSaid{value, []int{1}}, []tableLine{{line, "a"}}, x, all)
		return firstOf(cell.Value, why)
	}
	launch, camera, deep := aColumn(tableDate, "Launch date", "", "launch"), aColumn(tableNumber, "Camera", "megapixels"), aColumn(tableNumber, "Depth", "feet", "deep")
	for _, one := range []string{"mission", "Harbor mission"} { // also where a plan calls each of them by the name's first word
		moons := things(one, "Harbor 10", "Harbor 11", "Harbor 12", "Harbor 13", "Harbor 14", "Harbor 16")
		for i, x := range []struct{ line, day string }{{"Launch date: May 18, 1969, 16:49:00 UTC", "1969-05-18"}, {"Launch date: July 16, 1969, 13:32:00 UTC", "1969-07-16"}, {"Launch date: November 14, 1969, 16:22:00 UTC", "1969-11-14"}} {
			if got := holds(launch, moons[i], moons, x.day, x.line); got != x.day {
				t.Errorf("%s: %s", moons[i].name, got)
			}
		}
		if got := holds(launch, moons[0], moons, "1969-07-16", "Harbor 11 was launched on July 16, 1969."); !strings.Contains(got, "speaks of Harbor 11") {
			t.Errorf("another one's day: %s", got)
		}
	}
	phones := things("phone", "Harbor 12", "Harbor 13")
	if got := holds(camera, phones[1], phones, "12 MP", "Front camera: 12 MP, f/2.2"); got != "12" {
		t.Errorf("%s: %s", phones[1].name, got)
	}
	if (&tablePage{title: "Harbor 13, all it can do", lines: []string{"Weight: 174 grams", "Two cameras of 12 MP"}}).speaksOf(phones[0]) {
		t.Errorf("a page about the other one speaks of the %s", phones[0].name)
	}
	lakes := things("lake", "Long Lake", "Cedar Lake")
	if got := holds(deep, lakes[1], lakes, "243 feet", "The lake is 12 miles long and 243 feet deep."); got != "243" {
		t.Errorf("%s: %s", lakes[1].name, got)
	}
	if got := holds(deep, lakes[1], lakes, "90 feet", "Long is 90 feet deep."); !strings.Contains(got, "speaks of Long Lake") {
		t.Errorf("another lake's depth: %s", got)
	}
	films := things("film", "1917", "Cedar")
	if !films[0].named("1917 came out in 2019.") { // it has no other name
		t.Error("a film called 1917 isn't known by its name")
	}
	if got := holds(aColumn(tableYear, "Year", ""), films[1], films, "1917", "Year: 1917"); got != "1917" {
		t.Errorf("the year of another film: %s", got)
	}
}

// Films and games have colons and whole sentences in their titles.
func TestTitlesAreNames(t *testing.T) {
	films := []string{"Star Harbor: The Last Tide", "Star Harbor: The Tide Awakens", "Lantern", "Lantern: The Way of Water", "The Harbor Is Not Enough", "Where the Wild Boats Are"}
	if got := nameLines("NAMES:\n1. "+strings.Join(films, "\n2. ")+"\nEND", 40); !slices.Equal(got, films) {
		t.Errorf("%d films are %q", len(films), got)
	}
	if got := nameLines("Elk Canyon: the oldest of them all\nRed Canyon is in Norland, not here\nAll nine are there", 40); !slices.Equal(got, []string{"Elk Canyon"}) { // what's said of a name is none
		t.Errorf("%q", got)
	}
	newTableWorld(t)
	l, m := tableLead(t)
	m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) {
		return "LISTS: L1\nNONE", nil, true
	}
	pg := &tablePage{url: "https://films.example/", title: "Films", lines: []string{"Films"}, lists: []tableList{{name: "Films"}}}
	for _, s := range append(films, "Boats, Lies, and Lanterns") {
		pg.lists[0].rows = append(pg.lists[0].rows, tableItem{name: s, link: "https://films.example/" + url.PathEscape(s), line: "Title: " + s + " | Year: 1999"})
	}
	pg.lists[0].rows = append(pg.lists[0].rows, tableItem{name: "All of these were made in the harbor", line: "All of these were made in the harbor"})
	found, err := l.newTable(&tablePlan{message: "films", Row: "Each row is one film.", rank: -1}).namesOn(context.Background(), l.lanes()[0], pg)
	if err != nil || len(found) != 7 {
		t.Errorf("of 7 films in a list %d are taken: %+v %v", len(found), found, err)
	}
}

// What only one of several places writes in brackets says something of a thing. A year or a generation says which it is, and
// then the name alone is one of those.
func TestWhatTellsNamesApart(t *testing.T) {
	p := &tablePlan{message: "x", Row: "Each row is one thing.", One: "film", Columns: []*tableColumn{{Name: "Size"}}}
	p.tidy()
	for _, x := range []struct {
		names []string // each by another one
		want  string
	}{
		{[]string{"Moor Beast (1954)", "Moor Beast (1998 film)", "Moor Beast"}, "Moor Beast (1954), Moor Beast (1998 film)"},
		{[]string{"Moor Beast (1954)", "Moor Beast (1955)", "Moor Beast"}, "Moor Beast"}, // a year or two apart it's one that somebody misremembers
		{[]string{"Tablet (9th generation)", "Tablet (10th generation)"}, "Tablet (9th generation), Tablet (10th generation)"},
		{[]string{"Elk (2,019 m)", "Elk (2,021 m)"}, "Elk"},
		{[]string{"Lantern: The Way of Water", "Lantern", "Cedar Ridge: a film from Norland", "Cedar Ridge"}, "Lantern: The Way of Water, Lantern, Cedar Ridge"},
		{[]string{"Go", "C", "C++"}, "Go, C, C++"},
		{[]string{"Harbor α7R", "Harbor Alpha A7R", "Harbor Alpha 7R", "Alpha Harbor", "Harbor Alpha"}, "Harbor α7R, Alpha Harbor, Harbor Alpha"},
		{[]string{"🇳🇴 Acme Holdings", "Acme", "ACME Inc.", "Borel Group", "Borel Bank"}, "Acme Holdings, Borel Group, Borel Bank"},                                            // where the rows are companies
		{[]string{"The World's 30 Largest Companies by Revenue in 2026", "Acme", "Top 100 Companies of Norland", "Company of Heroes 3 Ltd"}, "Acme, Company of Heroes 3 Ltd"}, // titles of lists
		{[]string{"Bad Company", "Bad"}, "Bad Company, Bad"},                                                                                                                  // and here they're films
	} {
		p.One = "film"
		if strings.Contains(x.names[1], "Acme") {
			p.One = "company"
		}
		p.tidy()
		q := *p
		var found []tableFound
		for i, n := range x.names {
			found = append(found, tableFound{name: n, by: fmt.Sprint("model ", i)})
		}
		var got []string
		for _, one := range q.gather(found) {
			q.settle(one)
			got = append(got, one.name)
		}
		if strings.Join(got, ", ") != x.want {
			t.Errorf("%q are %q", x.names, got)
		}
	}
}

// A line about the larger one isn't about the smaller, and a short name counts only as a name is written.
func TestALongerNameIsAnotherThing(t *testing.T) {
	p := &tablePlan{message: "x", One: "phone", Columns: []*tableColumn{aColumn(tableNumber, "Weight", "g", "weight")}}
	p.tidy()
	all := p.gather([]tableFound{{name: "Harbor 8"}, {name: "Harbor 8 Plus"}, {name: "Go"}, {name: "Cedar"}})
	for _, x := range all {
		p.settle(x)
	}
	for _, x := range []struct {
		of           int
		value, words string
		want         string
	}{
		{0, "202 g", "Name: Harbor 8 Plus | Weight: 202 g", ""},
		{1, "202 g", "Name: Harbor 8 Plus | Weight: 202 g", "202"},
		{0, "148 g", "Name: Harbor 8 | Weight: 148 g", "148"},
		{0, "148 g", "The Harbor 8 has a weight of 148 g, and the Harbor 8 Plus of 202 g.", "148"},
		{0, "148 g", "Name: Harbor 8 | Max weight: 148 g", "148"}, // the next heading is no part of the name
	} {
		if cell, why, _ := p.Columns[0].hold(tableSaid{x.value, []int{1}}, []tableLine{{x.words, "a"}}, all[x.of], all); cell.Value != x.want {
			t.Errorf("%s from %q: %q, %s", all[x.of].name, x.words, cell.Value, why)
		}
	}
	// A table with a column for each: what stands under another's name is that one's, also when it isn't a row here.
	beside := []tableLine{{"Model: Weight (g) | Harbor 7: 138 | Harbor 8: 148 | Harbor 8S III: 151", "a"}, {"Model: Announced | Harbor 7: 7 Sep 2016 | Harbor 8: 12 Sep 2017 | Harbor 8S III: 12 Sep 2019", "a"}}
	day := aColumn(tableDate, "Announced", "", "announced")
	for _, x := range []struct {
		c     *tableColumn
		value string
		at    int
		want  string
	}{{p.Columns[0], "151", 1, ""}, {p.Columns[0], "148", 1, "148"}, {day, "2019-09-12", 2, ""}, {day, "2017-09-12", 2, "2017-09-12"}, {aColumn(tableYear, "Year", "", "announced"), "2019", 2, ""}, {aColumn(tableYear, "Year", "", "announced"), "2017", 2, "2017"}} {
		if cell, why, _ := x.c.hold(tableSaid{x.value, []int{x.at}}, beside, all[0], all); cell.Value != x.want {
			t.Errorf("%s of the Harbor 8 from line %d: %q, %s", x.value, x.at, cell.Value, why)
		}
	}
	if pg := (&tablePage{title: "Harbor 8 Plus - all it can do", lines: []string{"The Harbor 8 is smaller."}}); pg.speaksOf(all[0], all...) || !pg.speaksOf(all[1], all...) {
		t.Error("a page about the larger one is taken for one about the smaller")
	}
	if pg := (&tablePage{title: "Cedar, a maker of phones", lines: []string{"It holds most of Harbor 8.", "Employees: 985,155"}}); pg.speaksOf(all[0], all...) || !pg.speaksOf(all[0]) || !pg.speaksOf(all[3], all...) {
		t.Error("a page about its parent is taken for one about it")
	}
	if g := all[2]; !g.named("Go is a language.") || g.named("They go home.") || !all[3].named("the cedar") {
		t.Errorf("short names: %q", g.marks)
	}
}

// What a page says of a name in a sentence goes with it, so that whoever looks it over doesn't go by what a model remembers,
// and Wikipedia is asked for it without the place behind it.
func TestANameTakesItsLineAlong(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	p, _ := readTablePlan(parkPlan, parkMessage)
	r := l.newTable(p)
	m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) {
		return "LISTS: none\nElk Canyon National Park, Norland\nNobody's Park", nil, true
	}
	pg := &tablePage{url: "https://news.example/", title: "News", lines: []string{"News of the parks", "The newest is Elk Canyon National Park, Norland, a park since October 20."}}
	found, err := r.namesOn(context.Background(), l.lanes()[0], pg)
	if err != nil || len(found) != 1 || found[0].line != pg.lines[1] || found[0].at != pg.url {
		t.Fatalf("%+v %v", found, err)
	}
	things := r.known(p.gather(found))
	if len(things) != 1 || !strings.HasSuffix(things[0].article, "/wiki/Elk_Canyon_National_Park") || !strings.Contains(r.brief(things[0], 240), "The newest is Elk Canyon National Park") {
		t.Errorf("%q, %s, %s", things[0].name, things[0].article, r.brief(things[0], 240))
	}
}

// The Neman had the Amazon's length, whose name goes on with Ene–Mantaro (Dec 30 2026). A name is looked for by its words.
func TestANameIsFoundByItsWords(t *testing.T) {
	pg := &tablePage{lines: []string{"River: Tide–Tambo–Ene–Mantaro | Length: 6,400 km", "London and Donau", "The Don | Length: 1,870 km", "Neman | Length: 937 km", "On the Volga's banks", "ElkCanyon National Park", "Fern", "Moor is a town", "中国最长的河流是长江。", "Café Éclair"}}
	find := pg.finds()
	for name, want := range map[string]int{"Neman": 3, "Don": 2, "Volga": 4, "Elk Canyon National Park": 5, "Fern Moor": -1, "长江": 8, "Cafe Eclair": 9, "Ene": 0, "Tam": -1, "": -1, "Dona": -1} {
		if got, there := find(name); got != want || there != (want >= 0 || name == "Fern Moor") {
			t.Errorf("%q is in line %d, on the page: %v", name, got, there)
		}
	}
}

// wikiKnows has Wikipedia know some articles, by their title and its few words on them, and where other titles lead.
func wikiKnows(t *testing.T, about, led map[string]string) *tableWorld {
	w := newTableWorld(t)
	wiki := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/w/api.php" {
			name := strings.ReplaceAll(strings.TrimPrefix(r.URL.Path, "/wiki/"), "_", " ")
			rw.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(rw, "<html><head><title>%[1]s - Wikipedia</title></head><body><p>%[1]s: %[2]s. %[3]s</p></body></html>", name, about[name], strings.Repeat("Much is known of it. ", 14))
			return
		}
		var pages, redirects []map[string]any
		for _, name := range strings.Split(q.Get("titles"), "|") {
			if to := led[name]; to != "" {
				redirects, name = append(redirects, map[string]any{"from": name, "to": to}), to
			}
			if says, ok := about[name]; ok {
				pages = append(pages, map[string]any{"title": name, "description": says})
			} else {
				pages = append(pages, map[string]any{"title": name, "missing": true})
			}
		}
		json.NewEncoder(rw).Encode(map[string]any{"query": map[string]any{"pages": pages, "redirects": redirects, "search": []any{}}})
	}))
	t.Cleanup(wiki.Close)
	wikiBaseFor = func() string { return wiki.URL }
	return w
}

// thingsOfAList is what a page's lists of links and figures give, once Wikipedia was asked.
func thingsOfAList(t *testing.T, r *tableRun, m *tableModels, lists ...[][3]string) []*tableThing {
	t.Helper()
	page := `<html><head><title>All of them</title></head><body><p>` + strings.Repeat("There are many of them. ", 14) + `</p>`
	for _, rows := range lists {
		page += `<table><tr><th>Name</th><th>People</th></tr>`
		for _, x := range rows {
			page += fmt.Sprintf(`<tr><td><a href="%s/wiki/%s">%s</a></td><td>%s</td></tr>`, wikiBaseFor(), x[1], x[0], x[2])
		}
		page += "</table>"
	}
	pg, err := readTablePage(tableAnswer{url: "https://atlas.example/all", kind: "text/html", body: []byte(page + "</body></html>")})
	if err != nil || len(pg.lists) != len(lists) {
		t.Fatalf("%v: %+v", err, pg)
	}
	m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) {
		return "LISTS: L1, L2\nNONE", nil, true
	}
	found, err := r.namesOn(context.Background(), hydraLane{}, pg)
	if err != nil {
		t.Fatal(err)
	}
	return r.known(r.p.gather(found))
}

func thingNames(things []*tableThing) string {
	var names []string
	for _, x := range things {
		names = append(names, x.name)
	}
	slices.Sort(names)
	return strings.Join(names, "; ")
}

// Many a town's name ends with another town's. The program puts a camera's short name to the one with its maker, and once made
// South Cedar Bay of Cedar Bay, with the wrong one's people.
func TestATownWhoseNameEndsWithAnothers(t *testing.T) {
	rows := [][3]string{{"Cedar Bay", "Cedar_Bay", "873,965"}, {"South Cedar Bay", "South_Cedar_Bay", "66,105"}, {"South Moor", "South_Moor", "92,726"}, {"Elk Falls", "Elk_Falls", "3,898,747"}, {"East Elk Falls", "East_Elk_Falls", "118,786"}, {"East Pine", "East_Pine", "30,034"}, {"Super Moor Kart", "Super_Moor_Kart", "10"}, {"New Super Moor Kart", "New_Super_Moor_Kart", "20"}, {"New Tide", "New_Tide", "30"}}
	about := map[string]string{}
	for _, x := range rows {
		about[x[0]] = "Town in Norland"
	}
	wikiKnows(t, about, nil)
	l, m := tableLead(t)
	p := &tablePlan{message: "all towns in Norland with their people", Row: "Each row is one town.", One: "town", Columns: []*tableColumn{{Name: "People", Kind: tableNumber, Unit: "people", Look: []string{"population"}}}}
	p.tidy()
	things := thingsOfAList(t, l.newTable(p), m, rows)
	if want := "Cedar Bay; East Elk Falls; East Pine; Elk Falls; New Super Moor Kart; New Tide; South Cedar Bay; South Moor; Super Moor Kart"; thingNames(things) != want {
		for _, one := range things {
			t.Logf("%s: %+v", one.name, one.facts)
		}
		t.Fatalf("of nine there are: %s", thingNames(things))
	}
	// Two pages' sentences may still name one camera in two ways.
	short := func(a, b string) int {
		q := *p
		return len(q.gather([]tableFound{{name: "Harbor X-T1", by: a}, {name: "X-T1", by: b}, {name: "Harbor X-E2", by: a}}))
	}
	if short("model 0", "model 1") != 2 || short("https://a.example", "https://a.example") != 2 || short("model 0", "model 0") != 3 {
		t.Error("the short name of a camera")
	}
	if q := *p; len(q.gather([]tableFound{{name: "Cedar Bay", by: "model 0"}, {name: "South Cedar Bay", by: "model 1"}, {name: "South Moor", by: "model 1"}})) != 3 { // no maker is called South
		t.Error("two towns, each named by another one")
	}
	// Nor is a line about the one a line about the other.
	of := func(name string) *tableThing {
		return things[slices.IndexFunc(things, func(x *tableThing) bool { return x.name == name })]
	}
	for _, x := range []struct{ name, value, line, want string }{
		{"Cedar Bay", "66,105", "South Cedar Bay has 66,105 people.", ""},
		{"Cedar Bay", "66,105", "Name: South Cedar Bay | People: 66,105", ""},
		{"Cedar Bay", "873,965", "Cedar Bay has 873,965 people, and South Cedar Bay 66,105.", "873,965"},
		{"South Cedar Bay", "66,105", "South Cedar Bay has 66,105 people.", "66,105"},
	} {
		if cell, why, _ := p.Columns[0].hold(tableSaid{x.value, []int{1}}, []tableLine{{x.line, "a"}}, of(x.name), things); cell.Value != x.want {
			t.Errorf("%s from %q: %q, %s", x.name, x.line, cell.Value, why)
		}
	}
	if (&tablePage{title: "South Cedar Bay", lines: []string{"66,105 people"}}).speaksOf(of("Cedar Bay"), things...) {
		t.Error("a page about South Cedar Bay is taken for one about Cedar Bay")
	}
}

// A list that has two in rows of their own means two, also when both rows lead to one page, or have one name but for the brackets,
// or for the word that says what they are.
func TestTwoRowsOfOneListAreTwo(t *testing.T) {
	wikiKnows(t, map[string]string{"Beings of the moor": "Beings in a game", "Tide Bridge": "Bridge in Norland", "Cedar Island": "Island in Norland", "Cedar Island (Westland)": "Island in Westland", "Moor College": "College in Norland", "Moor University": "University in Norland", "The Lantern": "Novel", "The Lantern Book": "Children's book"}, nil)
	for one, x := range map[string]struct {
		rows [][3]string
		want string
	}{
		"being":                 {[][3]string{{"Fernling", "Beings_of_the_moor#Fernling", "1"}, {"Mossback", "Beings_of_the_moor#Mossback", "2"}, {"Brineel", "Beings_of_the_moor#Brineel", "3"}, {"Emberfox", "Beings_of_the_moor#Emberfox", "4"}}, "Brineel; Emberfox; Fernling; Mossback"},
		"bridge":                {[][3]string{{"Second Tide Bridge", "Tide_Bridge", "1"}, {"Third Tide Bridge", "Tide_Bridge", "2"}, {"Tide Bridge V", "Tide_Bridge", "3"}, {"Tide Bridge", "Tide_Bridge", "4"}}, "Second Tide Bridge; Third Tide Bridge; Tide Bridge; Tide Bridge V"},
		"island":                {[][3]string{{"Cedar Island", "Cedar_Island", "1"}, {"Cedar Island (Westland)", "Cedar_Island_(Westland)", "2"}, {"Elk", "Elk", "3"}, {"Fern", "Fern", "4"}}, "Cedar Island; Cedar Island (Westland); Elk; Fern"},
		"college or university": {[][3]string{{"Moor College", "Moor_College", "1"}, {"Moor University", "Moor_University", "2"}, {"Elk", "Elk", "3"}, {"Fern", "Fern", "4"}}, "Elk; Fern; Moor College; Moor University"},
		"book":                  {[][3]string{{"The Lantern", "The_Lantern", "1"}, {"The Lantern Book", "The_Lantern_Book", "2"}, {"Elk", "Elk", "3"}, {"Fern", "Fern", "4"}}, "Elk; Fern; The Lantern; The Lantern Book"},
	} {
		l, m := tableLead(t)
		p := &tablePlan{message: "all of them with their people", Row: "Each row is one of them.", One: one, Columns: []*tableColumn{{Name: "People", Kind: tableNumber}, {Name: "Area", Kind: tableNumber}, {Name: "Land", Kind: tableWords}}}
		p.tidy()
		r := l.newTable(p)
		things := thingsOfAList(t, r, m, x.rows)
		if got := thingNames(things); got != x.want {
			t.Errorf("%s: %s", one, got)
			continue
		}
		// Whoever looks them over, or at the rows, may call them the same as often as they like.
		m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) {
			return "1: SAME 2\n2: SAME\n3: SAME 2\n4: SAME 3", nil, true
		}
		if things = r.lookAll(things); len(things) != 4 {
			t.Errorf("%s: looked over there are %d", one, len(things))
		}
		for _, x := range things { // all alike, as far as a long row's words go
			c := tableCell{Value: "1,234", Num: 1234, Words: "Land: Norland | … | People: 1,234", URL: "https://atlas.example/all", How: tableOnce}
			x.cells, x.read, x.got, x.belongs, x.doubts = []tableCell{c, c, {Value: "Norland", Words: c.Words, URL: c.URL, How: tableOnce}}, true, true, true, map[int]string{}
		}
		r.things = things
		r.twins()
		if in, out := r.rows(); len(in) != 4 {
			t.Errorf("%s: %d rows, left out %+v", one, len(in), out)
		}
	}
	// A small model doubles a word now and then: that's one all the same.
	p := &tablePlan{message: "x", One: "Nationalpark", Columns: []*tableColumn{{Name: "Größe"}}}
	p.tidy()
	if got := p.gather([]tableFound{{name: "Nationalpark Elchwatt", by: "model 0"}, {name: "Nationalpark Nationalpark Elchwatt", by: "model 0"}, {name: "Elchwatt", by: "model 0"}}); len(got) != 1 {
		t.Errorf("one park is %s", thingNames(got))
	}
}

// One thing comes with its number and without, or with a Roman one. Wikipedia leads both to one article, and whoever looks them over
// says that they're the same. The X100S and the 8 Plus stay what they are.
func TestOneThingWithAndWithoutItsNumber(t *testing.T) {
	led := map[string]string{"Harbor OS 10.15 Elk": "Harbor OS Elk", "Last Moor 7": "Last Moor VII", "Harbor X100S": "Harbor X100", "Harbor 8 Plus": "Harbor 8", "Harbor Tide": "Harbor Tide 9"}
	wikiKnows(t, map[string]string{"Harbor OS Elk": "Version of an operating system", "Last Moor VII": "Version of a game", "Harbor X100": "Version of a camera", "Harbor 8": "Version of a phone", "Harbor Tide 9": "Version of a boat"}, led)
	l, m := tableLead(t)
	p := &tablePlan{message: "all versions with their year", Row: "Each row is one version.", One: "version", Columns: []*tableColumn{{Name: "Year", Kind: tableYear}}}
	p.tidy()
	r := l.newTable(p)
	var found []tableFound
	for i, n := range []string{"Harbor OS 10.15 Elk", "Harbor OS Elk", "Last Moor 7", "Last Moor VII", "Harbor X100", "Harbor X100S", "Harbor 8", "Harbor 8 Plus", "Harbor Tide", "Harbor Tide 9"} {
		found = append(found, tableFound{name: n, by: fmt.Sprint("model ", i)})
	}
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) { // what's alike but for its number is the same
		var out []string
		first := map[string]string{}
		for _, x := range regexp.MustCompile(`(?m)^(\d+)\. ([^|\n]+)`).FindAllStringSubmatch(q.Words, -1) {
			alone := strings.Join(strings.Fields(regexp.MustCompile(`\bVII\b|[\d.]+`).ReplaceAllString(x[2], "")), " ")
			if n := first[alone]; n != "" {
				out = append(out, x[1]+": SAME "+n)
				continue
			}
			first[alone] = x[1]
			out = append(out, x[1]+": IN")
		}
		return strings.Join(out, "\n"), nil, true
	}
	if got := thingNames(r.lookAll(r.known(p.gather(found)))); got != "Harbor 8; Harbor 8 Plus; Harbor OS Elk; Harbor Tide; Harbor Tide 9; Harbor X100; Harbor X100S; Last Moor VII" {
		t.Errorf("there are: %s", got)
	}
	for _, x := range []struct {
		a, b string
		same bool
	}{{"Harbor X5 Mark II", "Harbor X5 II", true}, {"Harbor X5 MkII", "Harbor X5 II", true}, {"Harbor X5", "Harbor X5 II", false}, {"Last Moor V", "Last Moor 5", true}, {"Last Moor V", "Last Moor", false}, {"Second Moor War", "Moor War II", true}} {
		if (p.figures(x.a) == p.figures(x.b)) != x.same {
			t.Errorf("%s and %s: %q, %q", x.a, x.b, p.figures(x.a), p.figures(x.b))
		}
	}
}

// Lists of firms begin with a sign for each, and lists of elements too. What it stands for is the name.
func TestACodeIsNoName(t *testing.T) {
	for head, rows := range map[string][][3]string{"Symbol</th><th>Company</th><th>Based in": {{"ACM", "Acme Tools", "Norland"}, {"BO", "Borel", "Westland"}, {"CDR", "Cedar Freight", "Norland"}, {"D", "Dune Optics", "Eastland"}},
		"Sym.</th><th>Element</th><th>Place": {{"Hy", "Hydrogen", "1"}, {"He", "Helium", "2"}, {"B", "Boron", "5"}, {"C", "Carbon", "6"}},
		"IATA</th><th>Airport</th><th>Town":  {{"ELK", "Elk Field", "Elk"}, {"MOO", "Moor Field", "Moor"}, {"PIN", "Pine Field", "Pine"}, {"TID", "Tide Field", "Tide"}}} {
		page := "<html><title>All</title><body><p>" + strings.Repeat("There are many of them. ", 14) + "</p><table><tr><th>" + head + "</th></tr>"
		want := []string{}
		for _, x := range rows {
			page += "<tr><td>" + x[0] + "</td><td>" + x[1] + "</td><td>" + x[2] + "</td></tr>"
			want = append(want, x[1])
		}
		pg, err := readTablePage(tableAnswer{url: "https://a.example/", kind: "text/html", body: []byte(page + "</table></body></html>")})
		if err != nil || len(pg.lists) != 1 {
			t.Fatalf("%v: %+v", err, pg)
		}
		var got []string
		for _, it := range pg.lists[0].rows {
			got = append(got, it.name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("its rows are %q", got)
		}
	}
}

// "3. University of Salamanca, Spain" stood beside the University of Salamanca: the page counted them.
func TestAPageThatCountsItsThings(t *testing.T) {
	wikiKnows(t, map[string]string{"University of Elk": "University in Norland", "University of Fern": "University in Westland", "University of Moor": "University in Norland"}, nil)
	l, _ := tableLead(t)
	p := &tablePlan{message: "the oldest universities", Row: "Each row is one university.", One: "university", Columns: []*tableColumn{{Name: "Founded", Kind: tableYear}}}
	p.tidy()
	var found []tableFound
	for i, n := range []string{"1. University of Elk, Norland", "2. University of Fern, Westland", "3. University of Moor, Norland"} {
		found = append(found, tableFound{name: n, by: "list a", at: "https://a.example/", row: fmt.Sprint("a ", i)})
	}
	for _, n := range []string{"University of Elk", "University of Fern", "University of Moor"} {
		found = append(found, tableFound{name: n, by: "model 0"})
	}
	if got := thingNames(l.newTable(p).known(p.gather(found))); got != "University of Elk, Norland; University of Fern, Westland; University of Moor, Norland" && got != "University of Elk; University of Fern; University of Moor" {
		t.Errorf("they are %s", got)
	}
	for _, x := range []struct{ names, want string }{
		{"1. FC Elk|1. FC Fern|1. FSV Moor|2. Bundesliga", "1. FC Elk|1. FC Fern|1. FSV Moor|2. Bundesliga"}, // two numbers, and none of them counts
		{"#1 Elk|#2 Fern", "#1 Elk|#2 Fern"},
		{"1) Elk|2) Fern|3) Moor", "Elk|Fern|Moor"}, {"1 – Elk|2 – Fern|3 – 3M", "Elk|Fern|3M"}, {"7 Wonders|8 Mile|9 Lives", "7 Wonders|8 Mile|9 Lives"},
	} {
		var in []tableFound
		for _, n := range strings.Split(x.names, "|") {
			in = append(in, tableFound{name: n, by: "list a"})
		}
		var got []string
		for _, f := range uncounted(in) {
			got = append(got, f.name)
		}
		if s := strings.Join(got, "|"); s != x.want {
			t.Errorf("%s gives %s", x.names, s)
		}
	}
}

// "Auf den Main folgen die Weser mit 451 km und die Saale": two of the ten longest rivers of Germany stood there twice, once with their article.
func TestTheWeserAndDieWeser(t *testing.T) {
	p := &tablePlan{message: "die längsten Flüsse", Row: "Each row is one Fluss.", One: "Fluss", Columns: []*tableColumn{{Name: "Länge", Kind: tableNumber, Unit: "km"}}}
	p.tidy()
	gather := func(names ...string) string {
		var found []tableFound
		for i, n := range names {
			found = append(found, tableFound{name: n, by: fmt.Sprint("list ", i), line: "Fluss: " + n, at: fmt.Sprintf("https://%d.example/", i)})
		}
		things := p.gather(found)
		for _, one := range things {
			p.settle(one)
		}
		return thingNames(things)
	}
	if got := gather("Die Weser", "Weser", "Saale", "die Saale", "Das Elchbrett"); got != "Das Elchbrett; Saale; Weser" {
		t.Errorf("they are %s", got) // the one that stands alone keeps its article
	}
	if n := len(p.gather([]tableFound{{name: "Weser", by: "a"}, {name: "Die Weser", by: "b"}})); n != 1 {
		t.Errorf("the Weser is %d", n)
	}
	if n := len(p.gather([]tableFound{{name: "Weser", by: "a", row: "a 1"}, {name: "Die Weser", by: "a", row: "a 1"}})); n != 2 {
		t.Errorf("two rows of one list are %d", n)
	}
}
