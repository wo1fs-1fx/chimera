package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// One slow computer alone had to hold all things against the message before it read a single page, and a long table got a quarter of its rows.
func TestOneComputerReadsItsRowsFirst(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t, hydraLane{device: "a", name: "Desk", speed: 12})
	p := &tablePlan{message: "all cameras made in Norland with their weight", Row: "Each row is one camera.", One: "camera", rank: -1, Belongs: []string{"is a camera", "is made in Norland"}, Columns: []*tableColumn{aColumn(tableNumber, "Weight", "g", "weight")}}
	p.tidy()
	r := l.newTable(p)
	r.web.searched = tableSearchesMost // what a list says of each is what's read
	var things []*tableThing
	for i := range 60 {
		one := &tableThing{names: []string{fmt.Sprintf("Harbor K%d", 101+i)}, by: map[string]bool{"model 0": true}, facts: []tableLine{{fmt.Sprintf("Name: Harbor K%d | Weight: %d g", 101+i, 300+i), "https://a.example/"}}}
		p.settle(one)
		things = append(things, one)
	}
	var asked []string
	m.hook = func(ctx context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		m.mu.Lock()
		asked = append(asked, q.Title)
		m.mu.Unlock()
		if err := takes(ctx, 3*time.Millisecond); err != nil {
			return "", err, true
		}
		return "BELONGS: yes\n1: " + regexp.MustCompile(`\d+ g`).FindString(q.Words) + " [1]", nil, !strings.HasPrefix(q.Title, "Whether")
	}
	r.readAll(things)
	checks, rows := 0, 0
	for _, title := range asked {
		if strings.HasPrefix(title, "Whether") {
			checks++
		} else if rows++; rows == 30 {
			break
		}
	}
	if in, _ := r.rows(); len(in) != 60 || checks > 3 {
		t.Errorf("%d rows, and %d checks came before the 30th", len(in), checks)
	}
}

// What all turn away doesn't come back in the row of something that points at it.
func TestWhatIsTurnedAwayGoesAlone(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t, hydraLane{device: "a", name: "Desk"}, hydraLane{device: "b", name: "Travel"})
	p := &tablePlan{message: "x", Row: "Each row is one model.", One: "model", rank: -1, Columns: []*tableColumn{{Name: "Size", Kind: tableNumber, Unit: "GB"}}}
	p.tidy()
	r := l.newTable(p)
	family, one, other := &tableThing{names: []string{"Harbor 4"}, article: "https://wiki.example/wiki/Harbor_4"}, &tableThing{names: []string{"Harbor 4 Fern"}}, &tableThing{names: []string{"Moor 2"}}
	for _, x := range []*tableThing{family, one, other} {
		x.by = map[string]bool{"model 0": true}
		p.settle(x)
	}
	m.hook = func(context.Context, hydraLane, hydraPrompt) (string, error, bool) {
		return "1: OUT\n2: SAME 1\n3: IN", nil, true
	}
	in := r.lookAll([]*tableThing{family, one, other})
	if thingNames(in) != "Harbor 4 Fern; Moor 2" || one.article != "" || len(r.left) != 1 || r.left[0].name != "Harbor 4" {
		t.Errorf("%s stay, the first with the page %q; left out %+v", thingNames(in), one.article, r.left)
	}
}

// The second and the third form of a name both point at the first, and it's one thing.
func TestThreeFormsOfOneThing(t *testing.T) {
	newTableWorld(t)
	for _, names := range [][]string{{"Elk Finance Center", "Elk Finance Tower", "Elk International Finance Center"}, {"Elchtal", "Elk Valley", "Vallée des élans"}} { // the second list needs twoNames, so only from df8cf1b2 on
		for lanes := 1; lanes < 3; lanes++ {
			l, m := tableLead(t, []hydraLane{{device: "a", name: "Desk"}, {device: "b", name: "Travel"}}[:lanes]...)
			p := &tablePlan{message: "x", Row: "Each row is one place.", One: "place", rank: -1, Columns: []*tableColumn{{Name: "Height", Kind: tableNumber, Unit: "m"}}}
			p.tidy()
			r := l.newTable(p)
			var things []*tableThing
			for i, n := range names {
				one := &tableThing{names: []string{n}, by: map[string]bool{fmt.Sprint("model ", i): true}}
				p.settle(one)
				things = append(things, one)
			}
			m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
				if strings.HasPrefix(q.Title, "What has two names") {
					return "1: two names of it - SAME\n2: two names of it - SAME\n3: two names of it - SAME", nil, true
				}
				return "1: IN\n2: SAME 1\n3: SAME 1", nil, true
			}
			if in := r.lookAll(things); len(in) != 1 {
				t.Errorf("%d computers: one place is %s", lanes, thingNames(in))
			}
		}
	}
}

// One calls the second form the same, and the other writes OUT for it: the thing stays, once.
func TestADoubleTheOtherTurnsAway(t *testing.T) {
	newTableWorld(t)
	for _, by := range [][2]string{{"model 0", "model 1"}, {"https://a.example/", "https://a.example/"}} {
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"}, hydraLane{device: "b", name: "Travel"})
		p := &tablePlan{message: "x", Row: "Each row is one building.", One: "building", rank: -1, Columns: []*tableColumn{{Name: "Height", Kind: tableNumber, Unit: "m"}}}
		p.tidy()
		r := l.newTable(p)
		var things []*tableThing
		for i, n := range []string{"Elk Finance Center", "Elk Finance Centre", "Fern Hall", "Moor Spire"} {
			one := &tableThing{names: []string{n}, by: map[string]bool{append(by[:], "model 0", "model 1")[i]: true}}
			p.settle(one)
			things = append(things, one)
		}
		asked := 0
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if strings.HasPrefix(q.Title, "What has two names") {
				return "1: two ways to write it - SAME", nil, true
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			asked++
			return []string{"1: IN\n2: SAME 1\n3: IN\n4: IN", "1: IN\n2: OUT\n3: IN\n4: IN"}[asked%2], nil, true
		}
		if in := r.lookAll(things); len(in) != 3 || len(r.left) != 0 {
			t.Errorf("named by %q: three buildings are %s; left out %+v", by, thingNames(in), r.left)
		}
	}
}

// Both towers' names lead to the article on the plaza. That's no reason for a program to make one of them.
func TestTwoTowersOfOnePlaza(t *testing.T) {
	wikiKnows(t, map[string]string{"Elk Spire": "Supertall skyscraper in Fernwick", "Fern Spire": "Skyscraper in Norland", "Moor Spire": "Megatall skyscraper in Westland", "Elk Plaza": "Skyscraper in Fernwick"},
		map[string]string{"Elk Plaza East Tower": "Elk Plaza", "Elk Plaza West Tower": "Elk Plaza"})
	l, _ := tableLead(t)
	p := &tablePlan{message: "the tallest buildings with their height", Row: "Each row is one building.", One: "building", rank: -1, Columns: []*tableColumn{{Name: "Height", Kind: tableNumber, Unit: "m"}}}
	p.tidy()
	found := []tableFound{{name: "Elk Plaza East Tower", by: "model 0"}, {name: "Elk Plaza West Tower", by: "model 0"}}
	for _, n := range []string{"Elk Spire", "Fern Spire", "Moor Spire"} {
		found = append(found, tableFound{name: n, by: "list a", link: wikiPageURL(n)})
	}
	if got := thingNames(l.newTable(p).known(p.gather(found))); got != "Elk Plaza East Tower; Elk Plaza West Tower; Elk Spire; Fern Spire; Moor Spire" {
		t.Errorf("five buildings are: %s", got)
	}
}

// A river that was turned away for being elsewhere still has its own length: a line on it isn't about another one.
func TestTheRiverThatIsElsewhere(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t, hydraLane{device: "a", name: "Desk"}, hydraLane{device: "b", name: "Travel"})
	p := &tablePlan{message: "the 3 longest rivers in Europe with their length", Row: "Each row is one river.", One: "river", Many: "3", First: tableFirstBy{"Length", "most"}, Belongs: []string{"is in Europe"},
		Columns: []*tableColumn{{Name: "Length", Asked: "length", Kind: tableNumber, Unit: "km", Look: []string{"length", "long"}}}}
	p.tidy()
	r := l.newTable(p)
	var things []*tableThing
	for i, n := range []string{"Fern River", "Elk River", "Moor River", "Reed River", "Tide River"} {
		one := &tableThing{names: []string{n}, what: "River in Norland", by: map[string]bool{"model 0": true}, rows: map[string]bool{"https://a.example/ 1": true}, facts: []tableLine{{fmt.Sprintf("Name: %s | Length: %d km", n, 3650-300*i), "https://a.example/"}}}
		p.settle(one)
		things = append(things, one)
	}
	fern, elk := things[0], things[1]
	fern.what = "Major river in Siberia"
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		switch {
		case strings.HasPrefix(q.Title, "Whether"):
			return regexp.MustCompile(`(?m)^(\d+)\. .*$`).ReplaceAllStringFunc(q.Words, func(l string) string {
				n, name, _ := strings.Cut(l, ". ")
				return n + map[bool]string{true: ": a river in Siberia - BREAKS", false: ": a river that is there - MEETS"}[strings.HasPrefix(name, "Fern")]
			}), nil, true
		case strings.Contains(q.Words, "A program held your answers"):
			return "1: NOT THERE", nil, true
		}
		return "BELONGS: yes\n1: 3,650 km [" + askedLineWith(q.Words, "3,650 km long") + "]", nil, true // it takes the wrong line
	}
	r.things = r.suited(things)
	elk.facts, elk.pages = nil, []*tablePage{{url: "https://b.example/elk", title: "Elk River", lines: []string{"Elk River", "The Fern River in the east is 3,650 km long."}}}
	told, err := r.readRow(context.Background(), l.lanes()[0], elk, []int{0}, "Elk River")
	if err != nil || slices.Contains(r.things, fern) || told.cells[0].Value != "" {
		t.Errorf("%v, %s stay, and the Elk River is %s km long: %q", err, thingNames(r.things), told.cells[0].Value, told.cells[0].Words)
	}
}

// The X100 and the X100S share an article, and one reader who calls them the same doesn't make them one.
func TestTwoCamerasOfOneArticle(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t, hydraLane{device: "a", name: "Desk"}, hydraLane{device: "b", name: "Travel"})
	p := &tablePlan{message: "x", Row: "Each row is one camera.", One: "camera", rank: -1, Columns: []*tableColumn{{Name: "Weight", Kind: tableNumber, Unit: "g"}}}
	p.tidy()
	r := l.newTable(p)
	var things []*tableThing
	for _, n := range []string{"Harbor X100", "Harbor X100S"} {
		one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, article: "https://wiki.example/wiki/Harbor_X100"}
		p.settle(one)
		things = append(things, one)
	}
	asked := 0
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		if strings.HasPrefix(q.Title, "What has two names") {
			return "1: a camera of 2011; the one that came after it - TWO", nil, true
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		asked++
		return []string{"1: IN\n2: SAME 1", "1: IN\n2: IN"}[asked%2], nil, true
	}
	if in := r.lookAll(things); len(in) != 2 {
		t.Errorf("two cameras are %s", thingNames(in))
	}
}
