package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

// A page that waits for a list gives it fifteen minutes and takes eleven itself. So as long as there's time another computer reads every figure of
// the list once more (figuresTwice in hydra_table_rows.go), and where two differ a third decides. Near the end each is read once, as in any table, and so
// it is where nobody else is there who could, and where the page is there already and waits for its rows.
func TestAPagesFiguresAreReadTwice(t *testing.T) {
	newTableWorld(t)
	three := []hydraLane{{device: "a", name: "Desk"}, {device: "b", name: "Travel"}, {device: "c", name: "Attic"}}
	for _, x := range []struct {
		left  time.Duration // of the list's time; 0: no page waits for it
		lanes []hydraLane
		stood bool // the page is there already
		twice bool
	}{{12 * time.Minute, three, false, true}, {5 * time.Minute, three, false, false}, {0, three, false, false}, {12 * time.Minute, three[:1], false, false}, {12 * time.Minute, three, true, false}} {
		l, m := tableLead(t, x.lanes...)
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if q.Title == "Cedar Ridge National Park" { // the first one takes the year of the visitors for it
				return "BELONGS: yes\n1: 593.26 km2 [" + askedLineWith(q.Words, "Area: ") + "]\n2: 2025 [" + askedLineWith(q.Words, "(in 2025)") + "]\n3: 4,984,525 [" + askedLineWith(q.Words, "(in 2025)") + "]", nil, true
			}
			return "", nil, false
		}
		if x.left > 0 {
			f := &hydraFacts{g: l.app.gens, gen: &generation{}, until: time.Now().Add(x.left), stood: x.stood, has: map[string]*factsList{}, out: map[string]int{}, folder: func() (string, error) { return t.TempDir(), nil }}
			l.waits = &factsList{f: f, l: l, key: "parks", ready: make(chan struct{}), done: make(chan struct{}), who: map[string]int{}, where: map[string]*factPlace{}}
			f.lists = []*factsList{l.waits}
		}
		end := l.aTable()
		if want := map[bool]string{true: "| Cedar Ridge National Park | 593.26 | 1932 |", false: "| Cedar Ridge National Park | 593.26 | 2025 |"}[x.twice]; !strings.Contains(end.Text, want) {
			t.Errorf("with %v left and %d computers there's no %q: %s\n%s", x.left, len(x.lanes), want, end.Why, end.Text)
		}
		m.mu.Lock()
		n, looked, asked := 0, 0, ""
		for title, who := range m.by {
			if name, ok := strings.CutSuffix(title, ", its figures once more"); ok {
				n++
				looked += len(m.by[name+", a second look"])
				if had := append(slices.Clone(m.by[name]), m.by[name+", a second look"]...); slices.ContainsFunc(who, func(on string) bool { return slices.Contains(had, on) }) { // whoever has read it says the same again
					t.Errorf("%s was read by %v, and once more by %v", name, had, who)
				}
			}
		}
		for _, qs := range m.said {
			if qs[0].Title == "Gull Point National Park, its figures once more" {
				asked = qs[0].Words
			}
		}
		m.mu.Unlock()
		if n > 0 != x.twice || n > 5 || x.twice && looked == 0 {
			t.Errorf("with %v left and %d computers %d rows were read once more, %d of them for the third time", x.left, len(x.lanes), n, looked)
		}
		if x.twice && !strings.Contains(asked, "THE COLUMNS\n1. Size (") {
			t.Errorf("once more it was asked for: %s", asked)
		}
	}
}

// What the second one found is read by the third, as long as it's there.
func TestWhoReadsAFigureOnceMore(t *testing.T) {
	newTableWorld(t)
	for _, x := range []struct{ there, want string }{{"abc", "c"}, {"bac", "c"}, {"ab", "b"}, {"ba", "b"}, {"a", "a"}} {
		var lanes []hydraLane
		for _, on := range x.there {
			lanes = append(lanes, hydraLane{device: string(on), name: string(on)})
		}
		l, m := tableLead(t, lanes...)
		who := ""
		m.hook = func(_ context.Context, on hydraLane, q hydraPrompt) (string, error, bool) {
			who += on.device
			return "BELONGS: yes\n1: NOT THERE", nil, true
		}
		f := &hydraFacts{g: l.app.gens, gen: &generation{}, until: time.Now().Add(12 * time.Minute)}
		l.waits = &factsList{f: f, l: l}
		r := quakes(t, 0)
		r.l, r.web, r.began, r.time = l, newTableWeb(l), time.Now(), time.Minute
		one := quake("2026 Mindanao earthquake", "2026-06-08 | Mindanao, Philippines | 7.8 | – | – | – | –")
		one.facts = []tableLine{{"Date: June 8, 2026 | Location: Mindanao, Philippines | Magnitude: 7.8", "https://lists.example/all"}}
		one.first, one.second, one.asks = "a", &tableTold{by: "b", belongs: true}, []int{2}
		r.things = []*tableThing{one}
		r.again(context.Background(), time.Now().Add(time.Minute), "its figures once more")
		if who != x.want {
			t.Errorf("a had read it and b had found the figure: of %s it's %q that reads it once more", x.there, who)
		}
	}
}

// Those that come next, since some turned out not to belong, are read twice as well, and nobody reads the ones before them a third time.
func TestOnlyNewRowsAreReadTwice(t *testing.T) {
	newTableWorld(t)
	l, _ := tableLead(t)
	f := &hydraFacts{g: l.app.gens, gen: &generation{}, until: time.Now().Add(12 * time.Minute)}
	l.waits = &factsList{f: f, l: l}
	r := quakes(t, 0)
	r.l = l
	old, more := quake("2026 Mindanao earthquake", "2026-06-08 | Mindanao, Philippines | 7.8 | 57 | – | – | –"), quake("2026 Flores earthquake", "2026-08-15 | Flores, Indonesia | 7.8 | 10 | – | – | 142 dead")
	for _, x := range []*tableThing{old, more} {
		x.first = "a"
		for k := range x.cells {
			if !x.cells[k].empty() {
				x.cells[k].How = tableOnce
			}
		}
	}
	more.cells[2].How = tableTwice // two have read that already
	r.things = []*tableThing{old, more}
	if !r.figuresTwice([]*tableThing{more}) || len(old.asks) > 0 || !slices.Equal(more.asks, []int{0, 3}) {
		t.Errorf("once more: %v of the old one and %v of the new one", old.asks, more.asks)
	}
}
