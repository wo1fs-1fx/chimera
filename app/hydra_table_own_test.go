package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// "Each of these books:" with sixty under it: all of them are looked up, also those far down in a long message, and whoever
// looks them over sees the whole list.
func TestTheMessagesOwnList(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	var own []string
	for i := range 60 {
		own = append(own, fmt.Sprintf("The Lantern of the Harbor, Volume %d by Mara Ellery", 101+i))
	}
	l.goal = "Make a table with the number of pages and the year of each of these books:\n- " + strings.Join(own, "\n- ")
	shown := func(words string) (list []string) { // what somebody sees of the message
		message, _, _ := strings.Cut(words, "\n>>>")
		for _, x := range own {
			if strings.Contains(message+"\n", "- "+x+"\n") {
				list = append(list, x)
			}
		}
		return list
	}
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		switch {
		case q.Phase == "columns":
			return `{"title": "Books", "row": "Each row is one of these books.", "one": "book", "belongs": ["it is one of the books listed in the message"], "out": ["any other book"], "many": 0, "subject": "other",
 "columns": [{"name": "Pages", "asked": "number of pages", "kind": "number", "unit": "pages", "counts": "of the first edition", "look": ["pages"]}, {"name": "Year", "asked": "year", "kind": "year", "counts": "the year it came out", "look": ["published"]}],
 "limits": [], "order": "", "corners": [], "lists": [], "searches": []}`, nil, true
		case strings.HasPrefix(q.Title, "What it knows"):
			list := shown(q.Words)
			return "NAMES:\n" + strings.Join(list[:min(len(list), 40)], "\n") + "\nEND", nil, true
		case strings.HasPrefix(q.Title, "What's missing"):
			return "NAMES:\nNONE\nEND", nil, true
		case strings.HasPrefix(q.Title, "Which belong"): // by the list it's shown
			var out []string
			for _, x := range regexp.MustCompile(`(?m)^(\d+)\. ([^|\n]*)`).FindAllStringSubmatch(q.Words, -1) {
				out = append(out, x[1]+": "+map[bool]string{true: "IN", false: "OUT"}[slices.Contains(shown(q.Words), strings.TrimSpace(x[2]))])
			}
			return strings.Join(out, "\n"), nil, true
		}
		return "", nil, false
	}
	p, err := l.tablePlanned("")
	if err != nil {
		t.Fatal(err)
	}
	r := l.newTable(p)
	things, err := r.find()
	if err != nil {
		t.Fatal(err)
	}
	there := map[string]bool{}
	for _, x := range things {
		there[x.name] = true
	}
	gone := slices.DeleteFunc(slices.Clone(own), func(x string) bool { return there[x] })
	if len(gone) > 0 {
		t.Errorf("of %d books in a message of %d characters %d aren't looked up, %q the first, and %d are said to be left out", len(own), len(l.goal), len(gone), gone[0], len(r.left))
	}
}

// parkList is a message that lists its rows itself, one of which nobody knows.
const parkList = "Make a table with the size and the year of each of these parks:\n- Zanzibar Peaks\n- Red Canyon National Park\n- Elk Canyon National Park\n- Gull Point National Park\nThank you!"

// With the first and the last of its list the plan says that the message lists its rows itself: each gets one, in that order,
// also where nothing was found, nobody has to think of any, and none is turned away for what a model knows of it.
func TestEachThingOfYourListHasARow(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	l.goal = parkList
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		switch {
		case q.Phase == "columns":
			return `{"title": "My parks", "row": "Each row is one of these parks.", "one": "national park", "belongs": ["it is one of the parks listed in the message"], "out": [], "many": 0, "listed": ["Zanzibar Peaks", "Gull Point National Park"], "subject": "other",
 "columns": [{"name": "Size", "asked": "the size", "kind": "number", "unit": "km²", "counts": "the whole area", "look": ["area"]}, {"name": "Founded", "asked": "the year", "kind": "year", "counts": "the year it was established", "look": ["established"]}],
 "limits": [], "order": "Size", "corners": [], "lists": [], "searches": ["parks"]}`, nil, true
		case strings.HasPrefix(q.Title, "What it knows"), strings.HasPrefix(q.Title, "Names on a page"), strings.HasPrefix(q.Title, "What's missing"):
			t.Errorf("somebody is asked for names: %s", q.Title)
		case strings.HasPrefix(q.Title, "Which belong"):
			return "1: IN\n2: IN\n3: IN\n4: OUT", nil, true
		}
		return "", nil, false
	}
	end := l.aTable()
	at := 0
	for _, want := range []string{"| Zanzibar Peaks | – | – |", "| Red Canyon National Park | 1,366.2 | 1964 |", "| Elk Canyon National Park |", "| Gull Point National Park |", "Nothing could be found about Zanzibar Peaks."} {
		i := strings.Index(end.Text, want)
		if i < at {
			t.Errorf("%q isn't there, or not in its place: %s\n%s", want, end.Why, end.Text)
		}
		at = max(i, 0)
	}
	if strings.Contains(end.Text, "below") || !strings.Contains(end.Text, "The page has all of it") {
		t.Errorf("it says where the page is: %s", end.Text)
	}
}

func TestTheThingsAMessageLists(t *testing.T) {
	for _, x := range []struct{ message, first, last, want string }{
		{parkList, "Zanzibar Peaks", "Gull Point National Park", "Zanzibar Peaks; Red Canyon National Park; Elk Canyon National Park; Gull Point National Park"},
		{"Weight and price of the Harbor X1, Harbor X2 (2014), Cedar Q and Elk 7, please", "Harbor X1", "Elk 7", "Harbor X1; Harbor X2 (2014); Cedar Q; Elk 7"},
		{"Population of Portland, Oregon; Salem, Oregon; Cedar, Norland", "Portland, Oregon", "Cedar, Norland", "Portland, Oregon; Salem, Oregon; Cedar, Norland"},
		{"The parks:\n\nIn the north: Arches, Zion, Bryce Canyon\nIn the south: Saguaro, Elk Canyon, Gull Point\n", "Arches", "Gull Point", "Arches; Zion; Bryce Canyon; Saguaro; Elk Canyon; Gull Point"},
		{"Films with year and length:\n1. Lantern: The Way of Water\n2. The Harbor Is Not Enough (my favorite)\n3. Star Harbor – I've seen it twice\n4. A Very Long Title of a Film That Nobody Ever Could Remember Whole", "Lantern: The Way of Water", "A Very Long Title", "Lantern: The Way of Water; The Harbor Is Not Enough (my favorite); Star Harbor; A Very Long Title of a Film That Nobody Ever Could Remember Whole"},
		{"| Book | Author |\n|---|---|\n| The Lantern | Mara Ellery |\n| The Tide | Alex Rivera |\n| The Moor | Kim Sato |", "The Lantern", "The Moor", "The Lantern; The Tide; The Moor"},
		{"Compare C, R, Go and C++ by year and maker", "C", "C++", "C; R; Go; C++"},
		{"Twenty classic cameras like the Harbor X1, the Harbor X2 and the Cedar Q", "Harbor X1", "Cedar Q", ""},
		{"Cameras such as Harbor X1, Harbor X2 and Cedar Q", "Harbor X1", "Cedar Q", ""},
		{"Harbor X1, Harbor X2, Cedar Q and so on, with their weight", "Harbor X1", "Cedar Q", ""},
		{"Thirty cameras: Harbor X1, Harbor X2 and Cedar Q first", "Harbor X1", "Cedar Q", ""}, // thirty were asked for
		{"All parks of Norland", "Zion", "Arches", ""},
	} {
		p := &tablePlan{message: x.message, Row: "Each row is one of these things.", Many: json.Number(map[bool]string{true: "30", false: "0"}[strings.HasPrefix(x.message, "Thirty")]), Listed: []string{x.first, x.last}, Columns: []*tableColumn{{Name: "Size"}}}
		if strings.HasPrefix(x.message, "Thirty") {
			p.message = strings.Replace(x.message, "Thirty", "30", 1)
		}
		p.tidy()
		if got := strings.Join(p.ownThings(), "; "); got != x.want {
			t.Errorf("%q lists %q", x.message, got)
		}
	}
}

// A list of makers is none of cameras: whoever looks it over says so, and the search goes on as with any other table.
func TestAListOfSomethingElse(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		if strings.HasPrefix(q.Title, "Which belong") {
			return "1: OUT\n2: OUT\n3: IN", nil, true
		}
		return "", nil, false
	}
	p, _ := readTablePlan(parkPlan, parkMessage)
	p.message += ", by these:\n- Acme\n- Borel\n- Cedarworks"
	p.Listed = []string{"Acme", "Cedarworks"}
	r := l.newTable(p)
	if got := r.ownList(); got != nil || r.own || len(r.left) > 0 {
		t.Errorf("its rows are the makers: %d, left out %+v", len(got), r.left)
	}
}

// Who reads about one thing needs what's asked and not a list of sixty, wherever the question stands.
func TestALongMessageMadeShort(t *testing.T) {
	var list []string
	for i := range 60 {
		list = append(list, fmt.Sprintf("- The Lantern of the Harbor, Volume %d", i+1))
	}
	s := "These are my books:\n" + strings.Join(list, "\n") + "\n\nMake a table with the pages of each."
	got := shortMessage(s, 600)
	for _, want := range []string{"These are my books:\n- The Lantern of the Harbor, Volume 1\n", "(… 55 more like these …)", "Volume 60\n\nMake a table with the pages of each."} {
		if !strings.Contains(got, want) {
			t.Errorf("%q isn't in %q", want, got)
		}
	}
	if long := shortMessage(strings.Repeat("Words and more words. ", 400)+"Make a table of it.", 500); len([]rune(long)) > 560 || !strings.HasSuffix(long, "Make a table of it.") {
		t.Errorf("%d characters, and it ends with %q", len(long), long[len(long)-40:])
	}
	if s := "Short as it is"; shortMessage(s, 600) != s {
		t.Error("a short one is cut")
	}
}
