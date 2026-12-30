package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// What three reviewers found in one night's mends of a table's own list and of the sentences over it (Dec 30 2026).

// namesLeft is what a list in a message ends up as before anything is looked up, from the plan's first and last name on, with a model
// that says of each piece what says gives, "-" for one that fails; pieces is what it was asked.
func namesLeft(t *testing.T, message, one, first, last string, says func(before, text string) string) (names, pieces []string) {
	t.Helper()
	l, m := tableLead(t)
	var mu sync.Mutex
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		if !strings.HasPrefix(q.Title, "The names in the list") {
			return "", nil, false
		}
		var out []string
		for _, x := range regexp.MustCompile(`(?m)^(\d+)\. behind “(.*?)”: (.*)$`).FindAllStringSubmatch(q.Words, -1) {
			a := says(x[2], x[3])
			if a == "-" {
				return "", errors.New("out of memory"), true
			}
			mu.Lock()
			pieces = append(pieces, x[2]+" | "+x[3]+" = "+a)
			mu.Unlock()
			if a != "" {
				out = append(out, x[1]+": "+a)
			}
		}
		return strings.Join(out, "\n"), nil, true
	}
	p := &tablePlan{message: message, Row: "Each row is one of these things.", One: one, Listed: []string{first, last}, Columns: []*tableColumn{aColumn(tableNumber, "Size", "km²"), aColumn(tableYear, "Year", "")}}
	p.tidy()
	own := p.ownThings()
	if own == nil {
		return nil, nil
	}
	return l.newTable(p).namesAlone(own), pieces
}

// saidOver is what's shown over a table when a model writes said.
func saidOver(t *testing.T, message, one string, cols []*tableColumn, in []*tableThing, said string) string {
	t.Helper()
	l, m := tableLead(t)
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) { return said, nil, true }
	p := &tablePlan{message: message, One: one, Columns: cols}
	p.tidy()
	return strings.Join(l.newTable(p).says(in), "|")
}

// fourParks is a table of four parks.
func fourParks() ([]*tableColumn, []*tableThing) {
	year := func(y float64) tableCell { return tableCell{Value: fmt.Sprint(y), Num: y} }
	return []*tableColumn{aColumn(tableNumber, "Size", "km²"), aColumn(tableYear, "Founded", ""), aColumn(tableWords, "Country", "")},
		[]*tableThing{
			aRow("Red Canyon", tableCell{Value: "1,366.2", Num: 1366.2}, year(1964), tableCell{Value: "Norland"}),
			aRow("Elk Canyon", tableCell{Value: "145.02", Num: 145.02}, year(1929), tableCell{Value: "Norland"}),
			aRow("Cedar Ridge", tableCell{Value: "593.26", Num: 593.26}, year(1932), tableCell{Value: "Norland"}),
			aRow("Gull Point", tableCell{Value: "310.3", Num: 310.3}, year(1971), tableCell{Value: "Westland"}),
		}
}

// What a model rightly calls a kind or a place stays with its name.
func TestAKindOrAPlaceStaysWithItsName(t *testing.T) {
	for _, x := range []struct{ one, items, says, want string }{
		{"food", "Butter, unsalted|Butter, salted|Almond milk, unsweetened|Oats", "KIND", "Butter, unsalted|Butter, salted|Almond milk, unsweetened|Oats"},
		{"play", "Henry IV, Part I|Henry IV, Part II|Hamlet", "KIND", "Henry IV, Part I|Henry IV, Part II|Hamlet"},
		{"illness", "Diabetes, type I|Diabetes, type II|Asthma", "KIND", "Diabetes, type I|Diabetes, type II|Asthma"},
		{"mine", "Kiruna mine|Grasberg mine|Escondida", "KIND", "Kiruna mine|Grasberg mine|Escondida"},
		{"whisky", "Macallan, 12 yo|Macallan, 18 yo|Oban", "KIND", "Macallan, 12 yo|Macallan, 18 yo|Oban"},
		{"run", "Harbor Run, 5 mi|Harbor Run, 10 mi|Moor Marathon", "KIND", "Harbor Run, 5 mi|Harbor Run, 10 mi|Moor Marathon"},
		{"city", "portland, me|springfield, ma|detroit, mi|birmingham, us|birmingham, uk|rome", "PLACE", "portland, me|springfield, ma|detroit, mi|birmingham, us|birmingham, uk|rome"},
		{"city", "bangkok|chiang mai|hanoi", "PLACE", "bangkok|chiang mai|hanoi"},
		{"person", "elon musk|jack ma|bill gates", "WHO", "elon musk|jack ma|bill gates"},
		{"phone", "nokia 3310|xiaomi mi 11|iphone 13", "KIND", "nokia 3310|xiaomi mi 11|iphone 13"},
		{"war", "world war i|world war ii|korean war", "KIND", "world war i|world war ii|korean war"},
		{"library", "Django|.NET (we use it)|Rails", "NOTE", "Django|.NET|Rails"},
	} {
		items := strings.Split(x.items, "|")
		got, pieces := namesLeft(t, "Size and year:\n- "+strings.Join(items, "\n- "), x.one, items[0], items[len(items)-1], func(string, string) string { return x.says })
		if strings.Join(got, "|") != x.want {
			t.Errorf("%q\n   are looked up as %q\n   (%q)", x.items, strings.Join(got, "|"), pieces)
		}
	}
}

// What somebody notes beside a name doesn't go out: the model would call each of these a note, when it's asked.
func TestANoteBehindAnyNameStaysHere(t *testing.T) {
	for _, x := range []struct{ one, items, private string }{
		{"phone", "iPhone 13 belongs to Mia|iPad Air broken by Noah|Galaxy S21|Pixel 8", `Mia|Noah|belongs|broken`},
		{"television", `Harbor C3 55" (call Alex)|Harbor C3 65" (sold by Kim)|Cedar Q 43"`, `Alex|Kim|call|sold`},
		{"book", `"The Lantern", Geschenk von Mia|"The Tide"|"The Moor"`, `Mia|Geschenk`},
		{"Buch", `„Der Schwarm“, Geschenk von Mia|„Das Moor“ (bei Noah)|„Die Flut“`, `Mia|Noah|Geschenk`},
	} {
		items := strings.Split(x.items, "|")
		name := func(s string) string { // as a plan copies it
			return strings.Trim(regexp.MustCompile(`^(?:[^\s"„“]+(?: [A-Z0-9][^\s"„“]*)*"?|["„][^"“]+["“])`).FindString(s), `"„“`)
		}
		got, pieces := namesLeft(t, "Size and year:\n- "+strings.Join(items, "\n- "), x.one, name(items[0]), name(items[len(items)-1]), func(string, string) string { return "NOTE" })
		if len(got) != len(items) || regexp.MustCompile(x.private).MatchString(strings.Join(got, "|")) {
			t.Errorf("%q\n   are looked up as %q\n   (%q)", x.items, strings.Join(got, "|"), pieces)
		}
	}
}

// A company's contact doesn't go out where a model takes them for who runs it, also when the last line has none.
func TestACompanysContactStaysHere(t *testing.T) {
	for k, items := range [][]string{{"Acme Tools, Alex Rivera", "Borel Bakery, Kim Sato", "Dune Optics"}, {"acme tools,alex rivera", "borel bakery,kim sato", "dune optics,jo park"}} {
		sent := sentOut(t)
		l, m := tableLead(t)
		first, _, _ := strings.Cut(items[0], ",")
		last, _, _ := strings.Cut(items[len(items)-1], ",")
		l.goal = "My customers. The size and the year of each:\n" + strings.Join(items, "\n")
		ownModels(m, ownPlan([]string{"customer", "company"}[k], first, last), "", func(string) bool { return true })
		says := m.hook
		m.hook = func(ctx context.Context, on hydraLane, q hydraPrompt) (string, error, bool) {
			if strings.HasPrefix(q.Title, "The names in the list") {
				return regexp.MustCompile(`(?m)^(\d+)\. behind .*$`).ReplaceAllString(q.Words[strings.LastIndex(q.Words, "\n1. ")+1:], "$1: WHO"), nil, true
			}
			return says(ctx, on, q)
		}
		p, err := l.tablePlanned("")
		if err != nil {
			t.Fatal(err)
		}
		r := l.newTable(p)
		things, _ := r.find()
		for _, one := range things {
			r.pagesFor(context.Background(), one)
		}
		for _, s := range sent() {
			if regexp.MustCompile(`(?i)rivera|sato|park`).MatchString(s) {
				t.Errorf("goes out: %q", s)
				break
			}
		}
	}
}

// Good sentences are shown, each without its lines.
func TestGoodSentencesAreShown(t *testing.T) {
	for _, x := range []struct{ message, one, s, want string }{
		{"national parks with size, year and country", "park", "Most of them are in Norland [4].", "Most of them are in Norland."},
		{"parcs nationaux avec taille, année et pays", "parc", "Le tableau a 4 lignes [1].", "Le tableau a 4 lignes."},
		{"parchi nazionali con superficie, anno e paese", "parco", "La tabella ha 4 righe [1].", "La tabella ha 4 righe."},
		{"Nationalparks mit Größe, Jahr und Land", "Park", "Red Canyon macht mit 1.366,2 km² den größten Teil der Fläche aus [2].", "Red Canyon macht mit 1.366,2 km² den größten Teil der Fläche aus."},
		{"metro lines with length and year", "line", "Red Canyon is the longest line [2].", "Red Canyon is the longest line."},
	} {
		cols, in := fourParks()
		if got := saidOver(t, x.message, x.one, cols, in, "SENTENCES:\n"+x.s+"\nEND"); got != x.want {
			t.Errorf("%q is shown as %q", x.s, got)
		}
	}
	cols, in := fourParks()
	in[0].name, in[1].name = "Portland, OR", "Tesla Model Y"
	for i, x := range in[:2] {
		in[i] = aRow(x.name, x.cells...)
	}
	for _, s := range []string{"The largest is Portland, OR [2].", "The oldest is the Tesla Model Y [3]."} {
		if got := saidOver(t, "things with size and year", "thing", cols, in, "SENTENCES:\n"+s+"\nEND"); got != strings.TrimSpace(refsRe.ReplaceAllString(s, "")) {
			t.Errorf("%q is shown as %q", s, got)
		}
	}
}

// The same in Japanese and Chinese, which have no spaces between their words and an end of a sentence of their own.
func TestASentenceWithoutSpaces(t *testing.T) {
	for s, want := range map[string]string{
		"最も大きい公園はRed Canyonで、面積は1,366.2 km²です[2]。": "最も大きい公園はRed Canyonで、面積は1,366.2 km²です。",
		"面积最大的是Red Canyon，为1,366.2 km²。[2]":        "面积最大的是Red Canyon，为1,366.2 km²。",
	} {
		cols, in := fourParks()
		if got := saidOver(t, "国立公園の面積と設立年と国", "公園", cols, in, "SENTENCES:\n"+s+"\nEND"); got != want {
			t.Errorf("%q is shown as %q", s, got)
		}
	}
}

// The word between two lines' numbers goes with them.
func TestAWordBetweenTwoLinesNumbers(t *testing.T) {
	for s, want := range map[string]string{
		"Największy jest Red Canyon, ma 1 366,2 km² [2] i [5].":         "Największy jest Red Canyon, ma 1 366,2 km².",
		"Der größte Park ist Red Canyon mit 1.366,2 km² [2] sowie [5].": "Der größte Park ist Red Canyon mit 1.366,2 km².",
	} {
		cols, in := fourParks()
		if got := saidOver(t, "national parks with size, year and country", "park", cols, in, "SENTENCES:\n"+s+"\nEND"); got != want {
			t.Errorf("%q is shown as %q", s, got)
		}
	}
}

// A model's thinking aloud isn't shown, however right its figures are.
func TestThinkingAloudIsntShown(t *testing.T) {
	for _, s := range []string{"The user wants the size and the year [1].", "I need to say that the table has 4 rows [1].", "Let me check Red Canyon: 1,366.2 km² is the largest [2].", "So the first sentence is about size: Red Canyon is the largest with 1,366.2 km² [2]."} {
		cols, in := fourParks()
		if got := saidOver(t, "national parks with size, year and country", "park", cols, in, s); got != "" {
			t.Errorf("shown: %q", got)
		}
	}
}
