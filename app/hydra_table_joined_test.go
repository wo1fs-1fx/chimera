package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// The names of a list that stand in one piece (hydra_table_own.go). On Jan 1 2027 "the Seven Summits plus K2, Annapurna, and Kangchenjunga" had a row
// "Vinson Massif—plus K2" and none for K2, and "Puncak Jaya / Carstensz Pyramid" had one in which nothing was found.

const sevenSummits = "A table of the 10 iconic peaks (the Seven Summits—Mount Everest, Aconcagua, Denali, Kilimanjaro, Mount Elbrus, Puncak Jaya / Carstensz Pyramid, and Vinson Massif—plus K2, Annapurna I, and Kangchenjunga): exact elevation in meters and continent."

func TestNamesJoinedByMoreThanAComma(t *testing.T) {
	for _, x := range []struct{ message, first, last, want string }{
		{sevenSummits, "Mount Everest", "Kangchenjunga", "Mount Everest; Aconcagua; Denali; Kilimanjaro; Mount Elbrus; Puncak Jaya / Carstensz Pyramid; Vinson Massif; K2; Annapurna I; Kangchenjunga"},
		{"Height of Everest, Denali, plus K2 and Lhotse", "Everest", "Lhotse", "Everest; Denali; K2; Lhotse"},
		{"Height of Everest plus K2", "Everest", "K2", "Everest; K2"},
		{"Height of Everest and Lhotse plus Denali", "Everest", "Denali", "Everest; Lhotse; Denali"},
		{"Height of Everest, Denali along with K2, Lhotse", "Everest", "Lhotse", "Everest; Denali; K2; Lhotse"},
		{"Height of Everest, Denali as well as the Eiger, Lhotse", "Everest", "Lhotse", "Everest; Denali; Eiger; Lhotse"},
		{"Höhe von Eiger, Mönch zusammen mit der Jungfrau, Lhotse", "Eiger", "Lhotse", "Eiger; Mönch; der Jungfrau; Lhotse"},
		{"Höhe von Eiger, Mönch, sowie Jungfrau", "Eiger", "Jungfrau", "Eiger; Mönch; Jungfrau"},
		{"La hauteur de l'Everest, du Cervin ainsi que K2, Lhotse", "Everest", "Lhotse", "Everest; du Cervin; K2; Lhotse"},
		{"Altura del Everest, Aconcagua así como Teide, Lhotse", "Everest", "Lhotse", "Everest; Aconcagua; Teide; Lhotse"},
		{"L'altezza di Everest, Cervino nonché Etna, Lhotse", "Everest", "Lhotse", "Everest; Cervino; Etna; Lhotse"},
		{"Altura de Everest, Aconcagua bem como Pico, Lhotse", "Everest", "Lhotse", "Everest; Aconcagua; Pico; Lhotse"},
		{"Hoogte van Everest, Denali evenals Lhotse, Eiger", "Everest", "Eiger", "Everest; Denali; Lhotse; Eiger"},
		{"The size of the Seven Parks (Zion, Arches) plus Acadia", "Zion", "Acadia", "Zion; Arches; Acadia"},
		{"The size of the Seven Parks (Zion, Moor (the old one)) plus Acadia", "Zion", "Acadia", "Zion; Moor (the old one); Acadia"},
		{"zion, arches plus acadia", "zion", "acadia", "zion; arches; acadia"},

		{"Size of Maryland, Virginia, plus D.C. and Delaware", "Maryland", "Delaware", "Maryland; Virginia; D.C.; Delaware"},
		{"height of everest, denali, lhotse plus annapurna", "everest", "annapurna", "everest; denali; lhotse; annapurna"},

		// Never inside a name.
		{"Price of Harbor S7, Harbor S8 plus 256GB, Harbor S8 plus (5G), Harbor S9", "Harbor S7", "Harbor S9", "Harbor S7; Harbor S8 plus 256GB; Harbor S8 plus (5G); Harbor S9"},
		{"price of harbor s7, harbor s8 plus 5g, cedar plus sport, harbor s9", "harbor s7", "harbor s9", "harbor s7; harbor s8 plus 5g; cedar plus sport; harbor s9"},
		{"compare harbor s8 plus vs harbor s9 pro", "harbor s8 plus", "harbor s9 pro", ""}, // no list that a program can read, and so it's planned as any table
		{"durée de : un si grand soleil, plus belle la vie, demain", "un si grand soleil", "demain", "un si grand soleil; plus belle la vie; demain"},
		{"Séries : Un si grand soleil, plus belle la vie, Demain", "Un si grand soleil", "Demain", "Un si grand soleil; plus belle la vie; Demain"},
		{"Weight of:\nHarbor S8 plus,\nHarbor S9,\nHarbor S9 plus\nHarbor Q", "Harbor S8 plus", "Harbor Q", "Harbor S8 plus; Harbor S9; Harbor S9 plus; Harbor Q"},
		{"Compare Harbor S8, Harbor S8 plus and Harbor S9", "Harbor S8", "Harbor S9", "Harbor S8; Harbor S8 plus; Harbor S9"},
		{"Compare Canal Plus, Disney Plus, Harbor Plus Two and Harbor TV", "Canal Plus", "Harbor TV", "Canal Plus; Disney Plus; Harbor Plus Two; Harbor TV"},
		{"Area of Jamaica, Trinidad and Tobago, Saint Kitts and Nevis, Bosnia and Herzegovina, Cuba", "Jamaica", "Cuba", "Jamaica; Trinidad and Tobago; Saint Kitts and Nevis; Bosnia and Herzegovina; Cuba"},
		{"Songs of Simon & Garfunkel, Hall & Oates, Queen", "Simon & Garfunkel", "Queen", "Simon & Garfunkel; Hall & Oates; Queen"},
		{"Length of the Fern Way, the Bath and Bristol Path, the Elk Trail", "Fern Way", "Elk Trail", "Fern Way; Bath and Bristol Path; Elk Trail"},
		{"Pages of The Moor, Lanterns plus a few thoughts, The Tide", "The Moor", "The Tide", "The Moor; Lanterns plus a few thoughts; The Tide"},
		{"Length of the Ob–Irtysh, the Volga, the Mississippi–Missouri, the Nile", "Ob–Irtysh", "Nile", "Ob–Irtysh; Volga; Mississippi–Missouri; Nile"},
	} {
		if got := listedIn(x.message, x.first, x.last); got != x.want {
			t.Errorf("%q lists %q", x.message, got)
		}
	}
	// Two names with a dash between them are two where just so many were asked for, and else that's how a band and its song are written.
	for many, want := range map[string]string{"4": "Everest; Denali; K2; Lhotse", "3": "Everest; Denali; Lhotse", "0": "Everest; Denali; Lhotse"} {
		p := &tablePlan{message: "The 4 or 3 peaks Everest, Denali – K2, Lhotse with their height", One: "peak", Row: "Each row is one of these peaks.", Listed: []string{"Everest", "Lhotse"}, Columns: []*tableColumn{{Name: "Height"}}}
		p.Many = json.Number(many)
		p.tidy()
		if got := strings.Join(p.ownThings(), "; "); got != want {
			t.Errorf("of %s peaks: %q", many, got)
		}
	}
}

// Before the last comma an "and" may stand between two names or in one. Wikipedia knows: it has Trinidad and Tobago, and it has K2 and Lhotse only each
// by itself. Nobody asks where as many names are there as were wanted.
func TestWikipediaKnowsWhatIsTwo(t *testing.T) {
	about := map[string]string{"Everest": "Highest mountain on Earth", "K2": "Second-highest mountain on Earth", "Lhotse": "Fourth-highest mountain on Earth", "Denali": "Highest mountain in North America", "Eiger": "Mountain in the Alps",
		"Mönch and Jungfrau": "Mountain massif in the Alps", "Mönch": "Mountain in the Alps", "Jungfrau": "Mountain in the Alps", "Bath": "City in Somerset", "Fischer": "Surname", "Fern": "Type of plant", "Elk Path": "Mountain path"}
	for _, x := range []struct {
		list, many string
		want       []string
	}{
		{"Everest, K2 and Lhotse, Denali", "0", []string{"Everest", "K2", "Lhotse", "Denali"}},
		{"Everest, K2 and Lhotse, Denali", "4", []string{"Everest", "K2", "Lhotse", "Denali"}},
		{"Everest, K2 and Lhotse, Denali", "3", []string{"Everest", "K2 and Lhotse", "Denali"}}, // three were asked for, and there are three
		{"Everest, K2—Lhotse, Denali", "0", []string{"Everest", "K2", "Lhotse", "Denali"}},
		{"Everest, Mönch and Jungfrau, Denali", "0", []string{"Everest", "Mönch and Jungfrau", "Denali"}}, // it has the two as one
		{"Everest, Bath and Bristol Path, Denali", "0", []string{"Everest", "Bath and Bristol Path", "Denali"}},
		{"Everest, Fern and Elk Path, Denali", "0", []string{"Everest", "Fern and Elk Path", "Denali"}}, // a fern is no mountain
		{"Everest, Fischer & Eiger, Denali", "0", []string{"Everest", "Fischer & Eiger", "Denali"}},
	} {
		wikiKnows(t, about, nil)
		l, m := tableLead(t)
		l.goal = "The size and the year of these " + map[bool]string{true: "", false: x.many + " "}[x.many == "0"] + "mountains: " + x.list
		ownModels(m, strings.Replace(ownPlan("mountain", "Everest", "Denali"), `"many": 0`, `"many": `+x.many, 1), "", func(string) bool { return true })
		p, err := l.tablePlanned("")
		if err != nil {
			t.Fatal(err)
		}
		var rows []string
		for _, one := range l.newTable(p).ownList() {
			rows = append(rows, one.name)
		}
		if !slices.Equal(rows, x.want) {
			t.Errorf("%q of %s has the rows %q", x.list, x.many, rows)
		}
	}
}

// A thing that somebody calls by two names at once is looked up by each, and its row has their words for it.
func TestAThingWithTwoNames(t *testing.T) {
	for s, want := range map[string]string{
		"Puncak Jaya / Carstensz Pyramid":     "Puncak Jaya|Carstensz Pyramid",
		"Puncak Jaya/Carstensz Pyramid":       "Puncak Jaya|Carstensz Pyramid",
		"Denali aka Mount McKinley":           "Denali|Mount McKinley",
		"Everest / Sagarmatha / Chomolungma":  "Everest|Sagarmatha|Chomolungma",
		"K2 / Mount Godwin-Austen":            "K2|Mount Godwin-Austen",
		"AC/DC":                               "",
		"TCP/IP":                              "",
		"9/11":                                "",
		"OS/2":                                "",
		"Mount Everest":                       "",
		"The Moor / a book I liked very much": "",
	} {
		if got := strings.Join(twoNamesOf(s), "|"); got != want {
			t.Errorf("%q has the names %q", s, got)
		}
	}
	// What only says which one it is, or is half a title, is no name of it. The lines of the other rows may well have it in them, and they'd be taken for
	// this one's: every screen of the Steam Deck for the Nintendo's. And two things with a slash between them are two.
	for _, x := range []struct{ name, kind, article, want string }{
		{"Moor Switch (OLED)", "KIND", "Moor_Switch", "moor switch"},
		{"Life/Time", "", "Life%2FTime", "life time"},
		{"Moor Script/Fern Script", "", "", "moor script fern script"},
		{"Cedar Deck / Elk Deck", "", "Cedar_Deck", "cedar deck elk deck|cedar deck|elk deck"}, // one article, or only one of them has any: it's that one
		{"Tide/Moor", "", "", "tide moor|tide*|moor*"},                                         // (with a capital)
	} {
		wikiKnows(t, map[string]string{"Everest": "Device", "Moor Switch": "Device", "OLED": "Device screen", "Life/Time": "Device", "Life": "Device", "Moor Script": "Device", "Fern Script": "Device", "Cedar Deck": "Device", "Lhotse": "Device"}, nil)
		l, m := tableLead(t)
		l.goal = "The size and the year of these devices:\n- Everest\n- " + x.name + "\n- Lhotse"
		ownModels(m, ownPlan("device", "Everest", "Lhotse"), "", func(string) bool { return true })
		says := m.hook
		m.hook = func(ctx context.Context, on hydraLane, q hydraPrompt) (string, error, bool) {
			if strings.HasPrefix(q.Title, "The names in the list") {
				return "1: " + x.kind, nil, true
			}
			return says(ctx, on, q)
		}
		p, err := l.tablePlanned("")
		if err != nil {
			t.Fatal(err)
		}
		own := l.newTable(p).ownList()[1]
		var marks []string
		for _, s := range own.marks {
			marks = append(marks, s+map[bool]string{true: "*"}[own.bare[s]])
		}
		if _, title, _ := strings.Cut(own.article, "/wiki/"); own.name != x.name || title != x.article || strings.Join(marks, "|") != x.want {
			t.Errorf("%s leads to %q and is known by %q", own.name, title, marks)
		}
	}
	w := wikiKnows(t, map[string]string{"Everest": "Highest mountain on Earth", "Puncak Jaya": "Mountain in Indonesia", "Denali": "Highest mountain in North America", "Vinson": "Mountain in Antarctica", "Utah": "State with many a mountain",
		"Harbor Hill": "Mountain in Harland", "Old Harbor Mountain": "Mountain of the old empire", "Cedar Top": "Mountain near a town"}, map[string]string{"Carstensz Pyramid": "Puncak Jaya", "Mount McKinley": "Denali"})
	l, m := tableLead(t)
	l.goal = "The size and the year of these mountains:\n- Everest\n- Puncak Jaya / Carstensz Pyramid\n- Great One (Mount McKinley)\n- Kings Peak (Utah)\n- Fern Top / Moor Top\n- Harbor Hill (Old Harbor Mountain)\n- Cedar Top (Nobody's Top)\n- Vinson"
	ownModels(m, ownPlan("mountain", "Everest", "Vinson"), "", func(string) bool { return true })
	says := m.hook
	m.hook = func(ctx context.Context, on hydraLane, q hydraPrompt) (string, error, bool) {
		if strings.HasPrefix(q.Title, "The names in the list") {
			return "1: KIND\n2: PLACE\n3: KIND\n4: KIND", nil, true
		}
		return says(ctx, on, q)
	}
	p, err := l.tablePlanned("")
	if err != nil {
		t.Fatal(err)
	}
	r := l.newTable(p)
	things := r.ownList()
	var rows []string
	for _, x := range things {
		_, title, _ := strings.Cut(x.article, "/wiki/")
		rows = append(rows, x.name+": "+title)
	}
	if want := []string{"Everest: Everest", "Puncak Jaya / Carstensz Pyramid: Puncak_Jaya", "Great One (Mount McKinley): Denali", "Kings Peak: ", "Fern Top / Moor Top: ",
		"Harbor Hill (Old Harbor Mountain): Harbor_Hill", "Cedar Top (Nobody's Top): Cedar_Top", "Vinson: Vinson"}; !slices.Equal(rows, want) {
		t.Fatalf("the rows are %q", rows)
	}
	if x := things[1]; !x.named("Puncak Jaya is 4,884 m high") || !x.named("The Carstensz Pyramid is climbed from Timika") || x.named("Jaya is a name") {
		t.Errorf("it's known by %q", x.marks)
	}
	// What nobody has under both is searched for under each.
	r.things = things
	r.pagesFor(context.Background(), things[4])
	w.mu.Lock()
	defer w.mu.Unlock()
	if got := strings.Join(w.searches, "|"); got != "Fern Top / Moor Top mountain|Fern Top mountain|Moor Top mountain" {
		t.Errorf("searched for %q", got)
	}
}
