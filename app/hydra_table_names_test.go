package main

import (
	"context"
	"fmt"
	"net/url"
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
