package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Tables whose rows are events (hydra_table_events.go). The plans and figures are those of the night to Jan 1 2027, when a page on earthquakes and
// eruptions had the dead of 1883 under a date of 2026, and one quake twice.

// aPlanOf is a plan as a model writes it: its columns by name, kind and unit.
func aPlanOf(t *testing.T, message, one, row string, belongs []string, columns ...string) *tablePlan {
	t.Helper()
	var cols []map[string]any
	for _, s := range columns {
		f := append(strings.Split(s, "|"), "", "", "")
		cols = append(cols, map[string]any{"name": f[0], "asked": f[0], "kind": f[1], "unit": f[2], "counts": firstOf(f[3], "as it stands there")})
	}
	b, err := json.Marshal(map[string]any{"title": "A table", "row": row, "one": one, "belongs": belongs, "out": []string{}, "many": 0, "listed": []string{}, "subject": "other", "columns": cols,
		"limits": []any{}, "order": "", "corners": []string{}, "lists": []string{}, "searches": []string{}})
	if err != nil {
		t.Fatal(err)
	}
	p, bad := readTablePlan(string(b), message)
	if p == nil || len(p.Columns) != len(columns) {
		t.Fatalf("no plan for %q: %q", message, bad)
	}
	return p
}

// reading has a model read about a thing with those answers, one after the other, and gives the row and whatever it was told after the first.
func reading(t *testing.T, p *tablePlan, name string, lines []string, answers ...string) (cells map[int]tableCell, back []string) {
	t.Helper()
	l, m := tableLead(t)
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		if q.Chat != "" {
			back = append(back, q.Words)
		}
		if len(back) >= len(answers) {
			return "BELONGS: yes", nil, true
		}
		return answers[len(back)], nil, true
	}
	r := l.newTable(p)
	x := aRow(name, make([]tableCell, len(p.Columns))...)
	x.pages = []*tablePage{{url: "https://en.wikipedia.org/wiki/" + strings.ReplaceAll(name, " ", "_"), title: name, lines: lines}}
	r.things = []*tableThing{x}
	told, err := r.readRow(context.Background(), hydraLane{device: "a", name: "Desk"}, x, r.every(), name)
	if err != nil {
		t.Fatal(err)
	}
	return told.cells, back
}

// What a plan says of its rows tells whether they're events. A day of its own alone doesn't: a film and an AI model have one, too.
func TestTheRowsThatAreEvents(t *testing.T) {
	for _, x := range []struct {
		one, row string
		columns  []string
		events   bool
	}{
		{"earthquake", "Each row is one of the 8 most notable earthquakes that occurred in 2025 or 2026.", []string{"Date|date", "Magnitude|number|moment magnitude"}, true},
		{"Eruption", "Each row is one of eight of the most notable volcanic eruptions of 2025 and 2026.", []string{"Date|date", "VEI|number|VEI"}, true},
		{"launch", "Each row is one Falcon launch of November 2026.", []string{"Date|date", "Payload|words"}, true},
		{"Flugzeugunglück", "Each row is one plane crash since 2000.", []string{"Datum|date", "Tote|number|Tote"}, true},
		{"finale", "Chaque ligne est une finale de la Coupe du monde.", []string{"Date|date", "Score|words"}, true},
		{"accident d'avion", "Chaque ligne est un accident d'avion.", []string{"Année|year", "Morts|number|morts"}, true},
		{"erupción volcánica", "Cada fila es una erupción volcánica.", []string{"Fecha|date", "Muertos|number|muertos"}, true},
		{"Bundestagswahl", "Jede Zeile ist eine Bundestagswahl.", []string{"Datum|date", "Sieger|words"}, true},
		{"overstroming", "Each row is one flood in Nederland.", []string{"Datum|date", "Doden|number|doden"}, true},
		{"terremoto", "Ogni riga è un terremoto in Italia.", []string{"Anno|year", "Vittime|number|morti"}, true},
		{"floresta", "Each row is one of the largest forest fires in Portugal, with the day it started.", []string{"Data|date", "Área|number|km²"}, true}, // by the sentence: the word is wrong
		{"Apollo mission", "Each row is one crewed Apollo mission that flew.", []string{"Launch date|date", "Crew|words"}, true},
		{"game", "Each row is one game of the 2026 season.", []string{"Date|date", "Score|words"}, true},
		{"moment", "Each row is one memorable moment of the Games.", []string{"Date|date", "Athlete|words"}, true},
		{"highlight", "Each row is one highlight of the Games.", []string{"Date|date||the day it happened", "Athlete|words"}, true},
		{"event", "Each row is one event.", []string{"Year|year", "Place|words"}, true},
		{"Ereignis", "Jede Zeile ist ein Ereignis.", []string{"Datum|date", "Ort|words"}, true},
		{"concerto", "Ogni riga è un concerto.", []string{"Data|date", "Città|words"}, true},
		{"vliegramp", "Each row is one plane crash.", []string{"Datum|date", "Doden|number|doden"}, true},
		{"Naturkatastrophen", "Jede Zeile ist eine davon.", []string{"Jahr|year", "Tote|number|Tote"}, true},
		{"bridge collapse", "Each row is one collapse of a bridge.", []string{"Date|date", "Deaths|number|deaths"}, true},
		{"heat wave", "Each row is one heat wave in Europe since 2000.", []string{"Year|year", "Deaths|number|deaths"}, true},
		{"ola de calor", "Each row is one period of very hot weather.", []string{"Año|year", "Muertos|number|deaths"}, true},
		{"Geiselkrise", "Each row is one hostage crisis.", []string{"Beginn|date", "Ort|words"}, true},
		{"cyberattack", "Each row is one cyberattack.", []string{"Date|date", "Damage|number|billion US dollars"}, true},
		{"shipwreck", "Each row is one shipwreck.", []string{"Date|date", "Deaths|number|deaths"}, true},
		{"race", "Each row is one race of the 2026 season.", []string{"Date|date", "Winner|words"}, true},
		{"Super Bowl", "Each row is one Super Bowl.", []string{"Date|date||the day the game was played", "Winner|words"}, true},
		{"nuclear accident", "Each row is one nuclear accident.", []string{"Year|year", "INES|number|INES"}, true},
		{"encounter", "Each row is one battle of the Second World War.", []string{"Year|year", "Deaths|number|deaths"}, true}, // by the sentence
		{"Klavierkonzert", "Jede Zeile ist ein Abend mit Klavier.", []string{"Datum|date", "Ort|words"}, true},

		{"annual event", "Each row is one annual event in Norland.", []string{"Founded|year", "Visitors|number|visitors a year"}, false},
		{"concerto", "Each row is one violin concerto.", []string{"Composed|year", "Length|number|minutes"}, false},
		{"video game", "Each row is one video game.", []string{"Year|year", "Copies|number|millions"}, false},
		{"boat ramp", "Each row is one boat ramp.", []string{"Opened|year", "Length|number|m"}, false},

		{"national park", "Each row is one national park in Norland.", []string{"Founded|year", "Visitors|number|visitors a year"}, false},
		{"model", "Each row is one open AI model released since September 2026.", []string{"Released|date", "Parameters|number|billion"}, false},
		{"model", "Each row is one open AI model released since September 2026.", []string{"Date|date", "Parameters|number|billion"}, false},
		{"film", "Each row is one film released in 2026.", []string{"Release date|date", "Budget|number|US dollars"}, false},
		{"war film", "Each row is one war film.", []string{"Release date|date", "Length|number|minutes"}, false},
		{"concert hall", "Each row is one concert hall in Norland.", []string{"Opened|year", "Seats|number|seats"}, false},
		{"salle de concert", "Chaque ligne est une salle de concert.", []string{"Ouverture|year", "Places|number|places"}, false},
		{"battleship", "Each row is one battleship.", []string{"Launched|date", "Displacement|number|tonnes"}, false},
		{"space telescope", "Each row is one space telescope, showing its launch date and cost.", []string{"Launch date|date", "Cost|number|billion US dollars"}, false},
		{"festival", "Each row is one music festival in Europe.", []string{"Began|year", "Visitors|number|visitors a year"}, false},
		{"painting", "Each row is one painting sold at auction since 2010.", []string{"Price|number|US dollars", "Date of sale|date"}, false},
		{"president", "Each row is one person who held the office.", []string{"Date of birth|date", "First day in office|date"}, false},
		{"volcano", "Each row is one volcano in Indonesia, with its last eruption.", []string{"Last eruption|date", "Height|number|m"}, false},
		{"city", "Each row is one city that was hit by an earthquake.", []string{"People|number|people", "Founded|year"}, false},
		{"Bundesland", "Each row is one Bundesland.", []string{"Nächste Landtagswahl|date", "Einwohner|number|Einwohner"}, false},
		{"Auswahl", "Jede Zeile ist eine Auswahl.", []string{"Datum|date", "Größe|number|cm"}, false},
		{"mountain", "Each row is one mountain.", []string{"Height|number|m", "First climbed|year"}, false},
		{"video game", "Each row is one video game.", []string{"Released|date", "Copies|number|millions"}, false},

		// What a thing is about isn't what it is. These are plans of a real model, most of which were taken for events.
		{"film", "Each row is one film about the Vietnam War.", []string{"Director|words", "Year|year", "Budget|number|millions of US dollars"}, false},
		{"movie", "Each row is one movie about plane crashes and survival.", []string{"Year|year", "Director|words"}, false},
		{"movie", "Each row is one movie showing plane crashes.", []string{"Year|year", "Director|words"}, false},
		{"museum", "Each row is one museum about the Second World War.", []string{"City|words", "Opened|year", "Visitors|number|visitors a year"}, false},
		{"monument", "Each row is one monument marking a battle.", []string{"Unveiled|year", "Height|number|m"}, false},
		{"war memorial", "Each row is one war memorial in Washington, D.C.", []string{"Unveiled|year", "Height|number|feet"}, false},
		{"launch area", "Each row is one launch area.", []string{"Opened|year", "Size|number|km²"}, false},
		{"shipwreck", "Each row is one famous shipwreck that can be reached by diving.", []string{"Depth|number|metres", "Year sank|year"}, false},
		{"Klavierkonzert", "Each row is one piano concerto.", []string{"Komponist|words", "Uraufführung|year", "Dauer|number|minutes"}, false},
		{"Konzert", "Jede Zeile ist ein Konzert von Mozart.", []string{"Jahr|year", "Dauer|number|Minuten"}, false},
		{"Ware", "Jede Zeile ist eine Ware.", []string{"Preis|number|Euro"}, false},
		{"fruta seca", "Each row is one dried fruit.", []string{"Calorias|number|kcal"}, false},
		{"video game", "Each row is one video game released since September 2026.", []string{"Date|date", "Price|number|US dollars"}, false},
		// And what's held every year has last year's visitors.
		{"festival", "Each row is one music festival in Europe that runs in summer 2027.", []string{"Dates|date", "Visitors|number|visitors", "Founded|year"}, false},
		{"marathon", "Each row is one World Marathon Majors marathon.", []string{"Date|date", "Runners|number|runners", "Founded|year"}, false},
		{"conference", "Each row is one AI conference held in 2027.", []string{"Dates|date", "Participants|number|participants"}, false},
		{"race", "Each row is one horse race.", []string{"Date|date", "Prize money|number|US dollars", "First run|year"}, false},
		{"fair", "Each row is one fair in Norland.", []string{"Date|date||the day it took place", "Visitors|number|visitors a year"}, false},
		{"fair", "Each row is one fair in Norland.", []string{"Date|date||the day it takes place in 2027", "Visitors|number|visitors"}, false},
		{"online course", "Each row is one online course.", []string{"Start date|date", "Price|number|US dollars"}, false},
	} {
		p := aPlanOf(t, "A table of them with "+strings.Join(x.columns, ", "), x.one, x.row, []string{"it is one"}, x.columns...)
		if p.events != x.events {
			t.Errorf("%q, %q: events %v", x.one, x.row, p.events)
		}
	}
}

// tableReadBefore is what a reader of a thing has been told since 1.6.1, word for word. It was tried on thousands of rows: who changes it tries them again.
const tableReadBefore = `First say whether it belongs. Then answer each column from these lines alone: nothing you know from elsewhere, nothing worked out, nothing guessed. Write an answer as it stands there, a number with what it's measured in, and behind it in brackets the number of the line it stands in. If the lines only have it a little differently than a column wants it (a weight with the battery where one without is asked for, the figure of an older year), take that: the table shows what the page says with it. Where no line says it, write NOT THERE.

THE COLUMNS
1. Visitors (a number, visitors a year): as it stands there

Answer in exactly this form, beginning with the word BELONGS, without remarks or reasons, and only once:
BELONGS: yes
1: the answer [line]
If it doesn't belong, write only one line: "BELONGS: no, " and why, in ten words at most.`

const tableThirdBefore = `For each point: whose answer do the lines bear out, for exactly what is asked? Answer with a line for each and nothing else, no remarks and no reasons:
POINT 1: A
(A, B or NEITHER)`

// Whoever reads about a town takes the figure of an older year where there's no newer one. Whoever reads about an eruption doesn't: that's another
// eruption's. The second reader and the third hear it as well, and a table of things keeps every byte of its words.
func TestAReaderOfAnEventTakesOnlyItsOwn(t *testing.T) {
	newTableWorld(t)
	words := func(p *tablePlan, day, fact string) (first, second, third string) { // day: what the row has by the second reading, fact: what a list says of it
		l, m := tableLead(t)
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if strings.HasSuffix(q.Title, "compared") {
				return "POINT 1: A", nil, true
			}
			return "BELONGS: yes\n1: NOT THERE", nil, true
		}
		r := l.newTable(p)
		x := aRow("Moor Hill", make([]tableCell, len(p.Columns))...)
		x.pages = []*tablePage{{url: "https://hills.example/moor", title: "Moor Hill", lines: []string{"Moor Hill is a hill in Norland."}}}
		if fact != "" {
			x.facts = []tableLine{{fact, "https://lists.example/all"}}
		}
		r.things = []*tableThing{x}
		on := hydraLane{device: "a", name: "Desk"}
		for _, title := range []string{"Moor Hill", "Moor Hill, a second look"} {
			if _, err := r.readRow(context.Background(), on, x, []int{0}, title); err != nil {
				t.Fatal(err)
			}
			if day != "" {
				x.cells[1] = tableCell{Value: day}
			}
		}
		x.second = &tableTold{cells: map[int]tableCell{0: aFigure(7)}}
		if _, err := r.decide(context.Background(), on, x, []int{0}); err != nil {
			t.Fatal(err)
		}
		for _, qs := range m.said {
			switch w := qs[0].Words; {
			case strings.HasSuffix(qs[0].Title, "compared"):
				third = w
			case strings.HasSuffix(qs[0].Title, "look"):
				second = w
			default:
				first = w
			}
		}
		return first, second, third
	}
	first, second, third := words(aPlanOf(t, "Parks with Visitors", "park", "Each row is one park.", []string{"it is one"}, "Visitors|number|visitors a year"), "", "")
	if !strings.HasSuffix(first, "\n>>>\n\n"+tableReadBefore) || first != second || !strings.HasSuffix(third, "\n\n"+tableThirdBefore) {
		t.Errorf("a reader of a thing is told something else than before:\n%s\n----\n%s", first, third)
	}
	first, second, third = words(aPlanOf(t, "Eruptions with Deaths", "eruption", "Each row is one eruption of 2025 or 2026.", []string{"it is one"}, "Deaths|number|deaths"), "", "")
	for _, s := range []string{first, second} {
		if strings.Contains(s, "the figure of an older year") || !strings.Contains(s, "First say whether it belongs."+tableOneLine+" Then answer each column") || !strings.Contains(s, " "+fmt.Sprintf(tableOffEvent, "")+" Where no line says it, write NOT THERE.\n\nTHE COLUMNS\n1. Deaths") {
			t.Errorf("a reader of an event is told: %s", s)
		}
	}
	if !strings.Contains(third, "for exactly what is asked?"+fmt.Sprintf(tableThirdEvent, "")+" Answer with a line for each") {
		t.Errorf("whoever decides is told: %s", third)
	}
	// Once the row has its day, whoever comes after hears it, and before that the year that a list has: the name alone is as often the place's.
	first, second, third = words(aPlanOf(t, "Eruptions with Deaths and Date", "eruption", "Each row is one eruption of 2025 or 2026.", []string{"it is one"}, "Deaths|number|deaths", "Date|date"), "2026-07-16", "Volcano: Moor Hill | Year: 2026 | Plume (km): 15")
	if !strings.Contains(first, "But each row is one event, this one of 2026, and a page") || !strings.Contains(second, "But each row is one event, this one of July 16, 2026, and a page") || !strings.Contains(third, "Each row is one event, this one of July 16, 2026: what") {
		t.Errorf("when it was isn't said:\n%s\n----\n%s\n----\n%s", first, second, third)
	}
}

// Whoever says that no line has the quake's place isn't sent to where its peninsula lies. Of five that readers of events were sent to none was theirs.
func TestAnEventsReaderStaysWithItsAnswer(t *testing.T) {
	newTableWorld(t)
	lines := []string{"On 30 July 2025 a magnitude 8.8 earthquake struck off Kamchatka.", `Latitude: 57° 00' 0.00" N`, `Longitude: 160° 00' 0.00" E`}
	const says = "BELONGS: yes\n1: 30 July 2025 [1]\n2: NOT THERE\n3: 8.8 [1]\n4: NOT THERE\n5: NOT THERE\n6: NOT THERE\n7: NOT THERE"
	cells, back := reading(t, quakes(t, 0).p, "Kamchatka Peninsula", lines, says, "5: 57° N [2]\n6: 160° E [3]")
	if len(back) > 0 || cells[2].Value != "8.8" || cells[0].Value != "2025-07-30" || !cells[4].empty() {
		t.Errorf("it was told %q, and the row is %+v", back, cells)
	}
	p := aPlanOf(t, "Towns with Latitude", "town", "Each row is one town.", []string{"it is one"}, "Latitude|number|degrees") // of a town it's just what's wanted
	if cells, back = reading(t, p, "Kamchatka Peninsula", lines, "BELONGS: yes\n1: NOT THERE", "1: 57° N [2]"); len(back) != 1 || cells[0].Value != "57" {
		t.Errorf("of a town: it was told %q, and the row is %+v", back, cells)
	}
}

// When an event was is what its row says, or a list that has it. Not where a list has the years of several, nor what the message doesn't want.
func TestWhenAnEventWas(t *testing.T) {
	p, _ := readTablePlan(`{"title": "Eruptions", "row": "Each row is one eruption of 2025 or 2026.", "one": "eruption", "belongs": ["of 2025 or 2026"], "out": [], "many": 0, "listed": [], "subject": "other",
 "columns": [{"name": "Date", "asked": "date", "kind": "date", "counts": "the day it began"}, {"name": "VEI", "asked": "VEI", "kind": "number", "unit": "VEI", "counts": "as it stands there"}],
 "limits": [{"column": "Date", "least": "2025-01-01", "most": "2026-12-31", "asked": "of 2025 and 2026"}], "order": "", "corners": [], "lists": [], "searches": []}`, "Eruptions of 2025 and 2026 with date and VEI")
	r := &tableRun{l: &hydraLead{}, p: p}
	for _, x := range []struct{ row, list, want string }{
		{"2025-07-16", "", "July 16, 2025"},
		{"2025-07", "", "July 2025"},
		{"2026", "VEI: ? | Volcano: Krakatoa | Year: 2025", "2026"},
		{"", "VEI: ? | Volcano: Krakatoa | Country: Indonesia | Year: 2026 | Max plume height (km): 15", "2026"},
		{"", "Volcano Name: Hayli Gubbi | Country: Ethiopia | Eruption Start Date: 2025 Nov 23 | Eruption Stop Date: 2025 Nov 30", "November 23, 2025"},
		{"", "VEI: 1 | Volcano: Sundhnúkur | Country: Iceland | Year: 2023–2025 | Notes: 2023–2025 Sundhnúkur eruptions", ""},
		{"", "VEI: 4 | Volcano: Mount Ruang | Country: Indonesia | Year: 2024", ""},
		{"", "Volcano: Raung | Type: Stratovolcano | Eruptions: 76", ""},
		{"", "", ""},
	} {
		day := tableCell{Value: x.row}
		e := aRow("Krakatoa", day, tableCell{})
		if x.list != "" {
			e.facts = []tableLine{{x.list, "https://lists.example/all"}}
		}
		if got := r.when(e); got != x.want {
			t.Errorf("with %q in its row and %q in a list it was %q", x.row, x.list, got)
		}
	}
	// A list's "2025 Nov 23" is a whole day, and not only a year.
	for s, want := range map[string]string{"2025 Nov 23": "2025-11-23", "2025 December 7 (continuing)": "2025-12-07", "the 2012 games": "2012", "in 2024 and 2025": "2024 2025", "2025 may 30 people": "2025-05-30", "2025 Marches 12": "2025",
		"since 2024 Jan 3": "2024-01-03", "2025 Nov 23 to 2025 Nov 30": "2025-11-23 2025-11-30", "Season 2020 December 15, 2020": "2020 2020-12-15", "2016 Mar 12, 2017": "2016 2017-03-12"} {
		if got := strings.Join(datesIn(s), " "); got != want {
			t.Errorf("%q has the dates %q", s, got)
		}
	}
}

// quakes is a table of quakes, and quake a row of it: its day, where, magnitude, depth, latitude and longitude, what happened.
func quakes(t *testing.T, many int) *tableRun {
	p := aPlanOf(t, "Earthquakes with Date, Location, Magnitude, Depth, Latitude, Longitude and Impact", "earthquake", "Each row is one of the most notable earthquakes of 2025 and 2026.", []string{"an earthquake in 2025 or 2026"},
		"Date|date", "Location|words", "Magnitude|number|moment magnitude", "Depth|number|km", "Latitude|number|degrees", "Longitude|number|degrees", "Impact|words")
	p.many = many
	return &tableRun{l: &hydraLead{}, p: p, n: map[string]int{}, who: map[string]int{}}
}

func quake(name, cells string) *tableThing {
	f := strings.Split(cells, " | ")
	var row []tableCell
	for i, s := range f {
		c := tableCell{Value: s, URL: "https://quakes.example/" + squashed(name), How: tableOnce}
		if s == "–" {
			c = tableCell{Why: "no line says it"}
		} else if i > 1 && i < 6 {
			fmt.Sscan(s, &c.Num)
		}
		row = append(row, c)
	}
	return aRow(name, row...)
}

// A search for an event says when it was, or it finds the famous one of the same name.
func TestASearchForAnEventHasItsYear(t *testing.T) {
	w := newTableWorld(t)
	l, _ := tableLead(t)
	r := quakes(t, 0)
	r.l, r.web = l, newTableWeb(l)
	look := func(name, day, fact string) string {
		x := quake(name, day+" | – | – | – | – | – | –")
		if fact != "" {
			x.facts = []tableLine{{fact, "https://lists.example/all"}}
		}
		r.things = []*tableThing{x}
		w.mu.Lock()
		w.searches = nil
		w.mu.Unlock()
		r.pagesFor(context.Background(), x)
		r.more(context.Background(), x, []int{3})
		w.mu.Lock()
		defer w.mu.Unlock()
		return strings.Join(w.searches, "|")
	}
	for _, x := range [][4]string{
		{"Krakatoa", "–", "Volcano: Krakatoa | Year: 2026", "Krakatoa earthquake 2026|Krakatoa 2026 Depth"},
		{"Sundhnúkur", "2025-07-16", "", "Sundhnúkur earthquake July 2025|Sundhnúkur July 2025 Depth"},
		{"2025 Kamchatka earthquake", "2025-07-30", "", "2025 Kamchatka earthquake earthquake|2025 Kamchatka earthquake Depth"},
		{"Moor Hill", "–", "", "Moor Hill earthquake|Moor Hill Depth"},
	} {
		if got := look(x[0], x[1], x[2]); got != x[3] {
			t.Errorf("%s was searched for with %q", x[0], got)
		}
	}
	r.p = aPlanOf(t, "Towns with Founded and Depth", "town", "Each row is one town.", []string{"it is one"}, "Founded|date", "B|words", "C|words", "Depth|number|m")
	if got := look("Elk Harbor", "1919-11-19", ""); got != "Elk Harbor town|Elk Harbor Depth" {
		t.Errorf("a town was searched for with %q", got)
	}
}

// The same day, the same magnitude and the same place: one quake, whatever two lists call it. It has one row with all that's known of it, and
// the next in line has the place.
func TestOneEventUnderTwoNames(t *testing.T) {
	r := quakes(t, 3)
	r.things = []*tableThing{
		quake("2025 Kamchatka earthquake", "2025-07-30 | Kamchatka, Russia | 8.8 | 20.7 | 52.53 | 160.165 | –"),
		quake("2026 Flores earthquake", "2026-08-15 | Near Mbay, Indonesia | 7.8 | 10 | -8.31 | 121.35 | 142 dead"),
		quake("Kamchatka Peninsula", "2025-07-30 | Petropavlovsk-Kamchatsky, Russia | 8.8 | – | 57 | 160 | Nobody was killed"),
		quake("2026 Mindanao earthquake", "2026-06-08 | Mindanao, Philippines | 7.8 | 57 | 5.6 | 125.07 | –"),
	}
	r.oneEvent()
	in, out := r.rows()
	in = r.chosen(in, &out)
	var names []string
	for _, x := range in {
		names = append(names, x.name)
	}
	if got := strings.Join(names, ", "); got != "2025 Kamchatka earthquake, 2026 Flores earthquake, 2026 Mindanao earthquake" {
		t.Fatalf("the rows are %s", got)
	}
	if k := in[0].cells; k[3].Value != "20.7" || k[4].Num != 52.53 || k[6].Value != "Nobody was killed" {
		t.Errorf("the quake's row is %+v", k)
	}
	if len(out) != 1 || out[0].why != "it's the same as 2025 Kamchatka earthquake" {
		t.Errorf("left out: %+v", out)
	}
	// The fuller one stays, wherever it stands.
	r.things = []*tableThing{quake("Kamchatka Peninsula", "2025-07-30 | Kamchatka, Russia | 8.8 | – | – | – | –"), quake("2025 Kamchatka earthquake", "2025-07-30 | Kamchatka, Russia | 8.8 | 20.7 | – | – | –")}
	r.oneEvent()
	if in, _ = r.rows(); len(in) != 1 || in[0].name != "2025 Kamchatka earthquake" {
		t.Errorf("%d rows, %s first", len(in), in[0].name)
	}
}

// Where one of so many goes for being there twice, the next in line is read about and has its place.
func TestTheNextOneTakesItsPlace(t *testing.T) {
	newTableWorld(t)
	l, m := tableLead(t)
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		switch {
		case q.Title == "2026 Mindanao earthquake":
			return "BELONGS: yes\n1: June 8, 2026 [1]\n2: Mindanao, Philippines [1]\n3: 7.8 [1]\n4: NOT THERE\n5: NOT THERE\n6: NOT THERE\n7: NOT THERE", nil, true
		case strings.HasPrefix(q.Title, "Whether"):
			return "1: it's one - MEETS", nil, true
		}
		return "BELONGS: yes\n1: NOT THERE", nil, true
	}
	r := quakes(t, 2)
	r.l, r.web, r.began, r.time = l, newTableWeb(l), time.Now(), time.Hour
	r.things = []*tableThing{
		quake("2025 Kamchatka earthquake", "2025-07-30 | Kamchatka, Russia | 8.8 | 20.7 | 52.53 | 160.165 | –"),
		quake("Kamchatka Peninsula", "2025-07-30 | Petropavlovsk-Kamchatsky, Russia | 8.8 | – | 57 | 160 | Nobody was killed"),
	}
	more := &tableThing{name: "2026 Mindanao earthquake", names: []string{"2026 Mindanao earthquake"}, by: map[string]bool{}, facts: []tableLine{{"Date: June 8, 2026 | Location: Mindanao, Philippines | Magnitude: 7.8", "https://lists.example/all"}}}
	r.p.settle(more)
	r.next([]*tableThing{more})
	in, _ := r.rows()
	var names []string
	for _, x := range in {
		names = append(names, x.name)
	}
	if got := strings.Join(names, ", "); got != "2025 Kamchatka earthquake, 2026 Mindanao earthquake" {
		t.Errorf("the rows are %s", got)
	}
}

// A list that ran out of time has nobody asked about its doubles any more. What a program is sure of has one row there, too.
func TestAListThatRanOutOfTimeHasNoDouble(t *testing.T) {
	newTableWorld(t)
	l, _ := tableLead(t)
	r := quakes(t, 0)
	r.l, r.web, r.began, r.time = l, newTableWeb(l), time.Now(), time.Minute
	r.things = []*tableThing{
		quake("2025 Kamchatka earthquake", "2025-07-30 | Kamchatka, Russia | 8.8 | 20.7 | 52.53 | 160.165 | –"),
		quake("Kamchatka Peninsula", "2025-07-30 | Petropavlovsk-Kamchatsky, Russia | 8.8 | – | 57 | 160 | Nobody was killed"),
		quake("2026 Mindanao earthquake", "2026-06-08 | Mindanao, Philippines | 7.8 | 57 | – | – | –"),
	}
	l.stop()
	if end := r.finish(); strings.Contains(end.Text, "| Kamchatka Peninsula |") || !strings.Contains(end.Text, "| 2025 Kamchatka earthquake |") || !strings.Contains(end.Text, "| 2026 Mindanao earthquake |") {
		t.Errorf("the table: %s\n%s", end.Why, end.Text)
	}
}

// Where a program can't be sure, since two agencies differ a little or one counts by another clock, a model is asked as it's asked about any other
// two that may be one.
func TestTwoThatMayBeOneEvent(t *testing.T) {
	newTableWorld(t)
	for _, x := range []struct {
		a, b string
		asks bool
	}{
		{"2026-06-08 | Southern coast of Mindanao, Philippines | 7.8 | 57 | – | – | –", "2026-06-07 | Soccsksargen offshore, Philippines | 7.7 | 55 | – | – | –", true},
		{"2026-06-08 | Southern coast of Mindanao, Philippines | 7.8 | 57 | – | – | –", "2026-06-05 | Soccsksargen offshore, Philippines | 7.7 | 55 | – | – | –", false},
		{"2026-06-08 | Southern coast of Mindanao, Philippines | 7.8 | 57 | – | – | –", "2026-06-08 | Davao, Philippines | 6.1 | 55 | – | – | –", false},
		{"2026-06-24 | La Guaira offshore, Venezuela | 7.5 | 10 | – | – | –", "2026-06-24 | San Felipe, Venezuela | 7.2 | 10 | – | – | –", false}, // a foreshock
	} {
		for _, same := range []string{"SAME", "TWO"} {
			l, m := tableLead(t)
			asked := ""
			m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
				asked = q.Words
				return "1: " + same, nil, true
			}
			r := quakes(t, 0)
			r.l = l
			r.things = []*tableThing{quake("2026 Mindanao earthquake", x.a), quake("Sarangani Bay", x.b)}
			r.twins()
			if in, _ := r.rows(); (asked != "") != x.asks || len(in) == 1 != (x.asks && same == "SAME") {
				t.Errorf("%q and %q: asked %v, said %s, and there are %d rows", x.a, x.b, asked != "", same, len(in))
			}
		}
	}
}

// What really happened twice on one day has two rows.
func TestTwoEventsOfOneDay(t *testing.T) {
	for why, x := range map[string][2]*tableThing{
		"a foreshock has another magnitude":    {quake("Venezuela earthquake", "2026-06-24 | La Guaira, Venezuela | 7.5 | 10 | – | – | –"), quake("San Felipe, Venezuela", "2026-06-24 | San Felipe, Venezuela | 7.2 | 10 | – | – | –")},
		"another country":                      {quake("Chile earthquake", "2026-03-02 | Coquimbo, Chile | 6.9 | – | – | – | –"), quake("Fiji earthquake", "2026-03-02 | Suva, Fiji | 6.9 | – | – | – | –")},
		"too far apart":                        {quake("Banda Sea quake", "2026-03-02 | Banda Sea, Indonesia | 6.9 | – | -6.1 | 130.2 | –"), quake("Sumatra, Indonesia", "2026-03-02 | Padang, Indonesia | 6.9 | – | -0.9 | 98.2 | –")},
		"only the year is known":               {quake("2025 Cebu earthquake", "2025 | Cebu, Philippines | 6.9 | – | – | – | –"), quake("Cebu", "2025 | Cebu, Philippines | 6.9 | – | – | – | –")},
		"another day":                          {quake("2025 Cebu earthquake", "2025-09-30 | Cebu, Philippines | 6.9 | – | – | – | –"), quake("Cebu", "2025-10-01 | Cebu, Philippines | 6.9 | – | – | – | –")},
		"no figure in common":                  {quake("2025 Cebu earthquake", "2025-09-30 | Cebu, Philippines | 6.9 | – | – | – | –"), quake("Cebu", "2025-09-30 | Cebu, Philippines | – | 10 | – | – | –")},
		"both are off a coast, and that's all": {quake("Off the coast of Norland", "2026-03-02 | Elk Bay | 6.9 | – | – | – | –"), quake("Near the coast of Westland", "2026-03-02 | Moor Bay | 6.9 | – | – | – | –")},
	} {
		r := quakes(t, 0)
		r.things = x[:]
		r.oneEvent()
		if in, _ := r.rows(); len(in) != 2 {
			t.Errorf("%s, and there's one row", why)
		}
	}
	// A list that has both, each in a row of its own, means two.
	r := quakes(t, 0)
	a, b := quake("Kamchatka earthquake", "2025-07-30 | Kamchatka | 8.8 | – | – | – | –"), quake("Kamchatka", "2025-07-30 | Kamchatka | 8.8 | – | – | – | –")
	a.rows, b.rows = map[string]bool{"list 1": true}, map[string]bool{"list 1": true}
	r.things = []*tableThing{a, b}
	if r.oneEvent(); a.sameAs+b.sameAs != "" {
		t.Error("two rows of one list became one")
	}
	// Two volcanoes of one land that had a 2 on one day, two launches from two places, and two elections of a day with one turnout.
	for _, x := range []struct {
		one, cols string
		rows      [2]string
	}{
		{"eruption", "Date|date;VEI|number|VEI;Where|words", [2]string{"Moor Hill, Norland: 2026-06-17; 2; Norland", "Fern Hill, Norland: 2026-06-17; 2; Norland"}},
		{"launch", "Date|date;Satellites|number|satellites;Site|words", [2]string{"Starchain from Elk Cape: 2026-12-04; 28; Elk Cape", "Starchain from Cedar Base: 2026-12-04; 28; Cedar Base"}},
		{"election", "Date|date;Turnout|number|%;Winner|words", [2]string{"Norland Senate election: 2026-11-03; 61.2; Alex Moor", "Norland governor election: 2026-11-03; 61.2; Kim Fern"}},
	} {
		p := aPlanOf(t, "They with "+x.cols, x.one, "Each row is one "+x.one+".", []string{"it is one"}, strings.Split(x.cols, ";")...)
		r := &tableRun{l: &hydraLead{}, p: p}
		for _, s := range x.rows {
			name, says, _ := strings.Cut(s, ": ")
			f, n := strings.Split(says, "; "), 0.
			fmt.Sscan(f[1], &n)
			r.things = append(r.things, aRow(name, tableCell{Value: f[0], URL: "https://" + squashed(name) + ".example/"}, aFigure(n), tableCell{Value: f[2]}))
		}
		r.oneEvent()
		if in, _ := r.rows(); len(in) != 2 {
			t.Errorf("%q became one", x.rows)
		}
	}
	// Two matches of one day with as many goals, and two launches of one rocket with as many satellites.
	for _, x := range []struct {
		one   string
		names [2]string
	}{{"match", [2]string{"Norland – Westland", "Eastland – Harland"}}, {"launch", [2]string{"Starchain Group 10-5", "Starchain Group 10-6"}}} {
		p := aPlanOf(t, "They with Date, Place and Count", x.one, "Each row is one "+x.one+".", []string{"it is one"}, "Date|date", "Place|words", "Count|number|pieces")
		r := &tableRun{l: &hydraLead{}, p: p}
		for _, n := range x.names {
			r.things = append(r.things, aRow(n, tableCell{Value: "2026-06-20"}, tableCell{Value: "Elk Stadium, Harland"}, aFigure(3)))
		}
		if r.oneEvent(); r.things[0].sameAs+r.things[1].sameAs != "" {
			t.Errorf("%q became one", x.names)
		}
	}
	// And in a table of things nothing is put together for a day and a figure.
	p := aPlanOf(t, "Parks with Opened and Trails", "park", "Each row is one park.", []string{"it is one"}, "Opened|date", "Trails|number|trails")
	r = &tableRun{l: &hydraLead{}, p: p, things: []*tableThing{aRow("Cedar Park", tableCell{Value: "1971-04-09"}, aFigure(12)), aRow("Cedar Forest", tableCell{Value: "1971-04-09"}, aFigure(12))}}
	if r.oneEvent(); slices.ContainsFunc(r.things, func(x *tableThing) bool { return x.sameAs != "" }) {
		t.Error("two parks became one")
	}
}
