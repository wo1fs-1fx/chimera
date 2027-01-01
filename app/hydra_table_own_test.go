package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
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
		{"Size of the parks in the north (Arches, Zion, Bryce Canyon), Saguaro and Gull Point", "Arches", "Gull Point", "Arches; Zion; Bryce Canyon; Saguaro; Gull Point"},
		{"Size of the parks in the north (Arches, Zion, Moor (the old one)), Saguaro and Gull Point", "Arches", "Gull Point", "Arches; Zion; Moor (the old one); Saguaro; Gull Point"},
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

// listedIn is the rows a program finds in a message that lists them itself, when the plan names the first and the last.
func listedIn(message, first, last string) string {
	p := &tablePlan{message: message, Row: "Each row is one of these things.", One: "thing", Listed: []string{first, last}, Columns: []*tableColumn{{Name: "Size"}}}
	p.tidy()
	return strings.Join(p.ownThings(), "; ")
}

// Many names have an "and", an "&" or a comma in them, and a list has one "and" before its last name.
func TestNamesWithAnAndInThem(t *testing.T) {
	for _, x := range []struct{ message, first, last, want string }{
		{"Area of Elkland, Cedar and Moor, Westland, Harbor and Tide, Pineland", "Elkland", "Pineland", "Elkland; Cedar and Moor; Westland; Harbor and Tide; Pineland"},
		{"Area of Elkland, Cedar and Moor and Harbor and Tide", "Elkland", "Harbor and Tide", "Elkland; Cedar and Moor; Harbor and Tide"},
		{"Area of Elkland, Harbor and Tide,\nPineland and\nCedar", "Elkland", "Cedar", "Elkland; Harbor and Tide; Pineland; Cedar"},
		{"Revenue of Acme & Acme, Borel, Cedar & Dune, Elk Mills and Company, Fern", "Acme & Acme", "Fern", "Acme & Acme; Borel; Cedar & Dune; Elk Mills and Company; Fern"},
		{"Revenue of Acme & Acme and Cedar & Dune", "Acme & Acme", "Cedar & Dune", "Acme & Acme; Cedar & Dune"},
		{"Length of Boat Story, Moors, Inc., Finding Nobody, Up", "Boat Story", "Up", "Boat Story; Moors, Inc.; Finding Nobody; Up"},
		{"Length of “The Moor, the Tide and the Harbor”, “Heat” and “Up”", "The Moor, the Tide and the Harbor", "Up", "The Moor, the Tide and the Harbor; Heat; Up"},
		{"Weight of the Harbor X1 (24 MP, 2014), the Harbor X2 for $1,299 and the Cedar Q", "Harbor X1", "Cedar Q", "Harbor X1 (24 MP, 2014); Harbor X2; Cedar Q"},
		{"Compare Harbor S8, Harbor S8 plus and Harbor S9", "Harbor S8", "Harbor S9", "Harbor S8; Harbor S8 plus; Harbor S9"},
		{"The reign of Ada I, Leo I and Max VI", "Ada I", "Max VI", "Ada I; Leo I; Max VI"},
		{"Superficie de Elquera, Cedro y León, Marea y Pinar", "Elquera", "Pinar", "Elquera; Cedro y León; Marea; Pinar"},
		{"Fläche von Elchstadt, Hafen und Moor, Zedern sowie Kiefern", "Elchstadt", "Kiefern", "Elchstadt; Hafen und Moor; Zedern; Kiefern"},
		{"I've been to Zion and loved it. The size of Zion, Arches and Acadia, please", "Zion", "Acadia", "Zion; Arches; Acadia"},
	} {
		if got := listedIn(x.message, x.first, x.last); got != x.want {
			t.Errorf("%q lists %q", x.message, got)
		}
	}
}

// What stands behind a dash is a part of some names, the "Part 1" of a film and the song behind its band, and says something of
// others.
func TestNamesWithADash(t *testing.T) {
	films := "Harbor Tales and the Chamber; Harbor Tales and the Last Tide – Part 1; Harbor Tales and the Last Tide – Part 2; Up"
	songs := "Moor - Harbor Rhapsody; Moor - Don't Stop the Tide; Cedar - Westland"
	lines := func(s string) string { return "- " + strings.ReplaceAll(s, "; ", "\n- ") }
	for _, x := range []struct{ message, first, last, want string }{
		{"Length of:\n" + lines(films), "Harbor Tales and the Chamber", "Up", films},
		{"Length of:\n" + lines(songs), "Moor - Harbor Rhapsody", "Cedar - Westland", songs},
		{"Length of these songs:\n" + lines(songs), "Harbor Rhapsody", "Westland", "Harbor Rhapsody; Don't Stop the Tide; Westland"}, // without their bands
		{"Length of:\n- Up – my favorite\n- Heat – seen it twice\n- Dune - long", "Up", "Dune", "Up; Heat; Dune"},
	} {
		if got := listedIn(x.message, x.first, x.last); got != x.want {
			t.Errorf("%q lists %q", x.message, got)
		}
	}
	for said, want := range map[string]string{films: films, songs: songs, "Elk Canyon – The Oldest; Red Canyon – red all over": "Elk Canyon; Red Canyon"} {
		if got := strings.Join(nameLines("NAMES:\n"+strings.ReplaceAll(said, "; ", "\n")+"\nEND", 40), "; "); got != want {
			t.Errorf("a model names %q", got)
		}
	}
	// A page has the two the other way round.
	p := &tablePlan{message: "x", One: "song", Columns: []*tableColumn{{Name: "Length"}}}
	p.tidy()
	song := p.gather([]tableFound{{name: "Moor - Westland", place: 1}})[0]
	if p.settle(song); song.name != "Moor - Westland" || !song.named("Westland (Moor song)") || !song.named("Westland by Moor") || song.named("Westland is a country") {
		t.Errorf("%s is known by %q", song.name, song.marks)
	}
	wikiKnows(t, map[string]string{"Westland": "1981 song by Moor"}, nil)
	l, _ := tableLead(t)
	if got := l.newTable(p).known([]*tableThing{song}); !strings.HasSuffix(got[0].article, "/wiki/Westland") {
		t.Errorf("its article is %q", got[0].article)
	}
}

// A list over several lines: pasted from a table, with notes, with prices, in groups, or names that go on in the next line.
func TestAListInManyForms(t *testing.T) {
	const parks = "Zion; Arches; Bryce Canyon; Acadia"
	for how, x := range map[string]struct{ message, first, last, want string }{
		"numbers before them":             {"Size:\n1\tZion\tUtah\n2\tArches\tUtah\n3\tBryce Canyon\tUtah\n4\tAcadia\tMaine", "Zion", "Acadia", parks},
		"the same in Markdown":            {"Size:\n| # | Park | State |\n|---|---|---|\n| 1 | Zion | Utah |\n| 2 | Arches | Utah |\n| 3 | Bryce Canyon | Utah |\n| 4 | Acadia | Maine |", "Zion", "Acadia", parks},
		"numbers without a mark":          {"Size:\n1 Zion\n2 Arches\n3 Bryce Canyon\n4 Acadia", "Zion", "Acadia", parks},
		"parted by commas":                {"Size:\n1,Zion,Utah\n2,Arches,Utah\n3,Bryce Canyon,Utah\n4,Acadia,Maine", "Zion", "Acadia", parks},
		"the author first":                {"Pages:\nMara Ellery\tThe Moor\nAlex Rivera\tEmma\nAlex Rivera\tThe Tide", "The Moor", "The Tide", "The Moor; Emma; The Tide"},
		"notes behind them":               {"Size:\n- Zion: Utah, 1919, hiking\n- Arches: Utah, 1971, red rocks\n- Bryce Canyon: Utah, cold\n- Acadia: Maine, 1919", "Zion", "Acadia", parks},
		"prices":                          {"Weight:\n- Harbor X1 $2,499\n- Harbor X2: 1.299 €\n- Cedar Q for $5,995", "Harbor X1", "Cedar Q", "Harbor X1; Harbor X2; Cedar Q"},
		"on in the next line":             {"Size of:\nZion, Arches,\nBryce Canyon,\nAcadia", "Zion", "Acadia", parks},
		"several in each line":            {"Size of\nZion, Arches\nBryce Canyon, Acadia", "Zion", "Acadia", parks},
		"groups with a heading":           {"Size of these\n\n## Utah\n- Zion\n- Arches\n- Bryce Canyon\n\n## Maine\n- Acadia", "Zion", "Acadia", parks},
		"groups with a word over them":    {"Size of these\n\nUtah\n- Zion\n- Arches\n- Bryce Canyon\n\nMaine\n- Acadia", "Zion", "Acadia", parks},
		"groups in one line":              {"Size of these, Utah: Zion, Arches, Bryce Canyon; Maine: Acadia, Elk", "Zion", "Elk", parks + "; Elk"},
		"a sentence that breaks a name":   {"Size of these parks, which I'd like to see one day: Zion, Arches, Bryce\nCanyon, Acadia", "Zion", "Acadia", parks},
		"spoken of again":                 {"Size:\n- Zion\n- Arches\n- Bryce Canyon\n- Acadia\n\nAcadia is the one I know best.", "Zion", "Acadia", parks},
		"figures that belong to the name": {"Weight:\n- Harbor Pro, 14 inch\n- Harbor Pro, 16 inch\n- Harbor Air, 13 inch", "Harbor Pro, 14 inch", "Harbor Air, 13 inch", "Harbor Pro, 14 inch; Harbor Pro, 16 inch; Harbor Air, 13 inch"},
	} {
		if got := listedIn(x.message, x.first, x.last); got != x.want {
			t.Errorf("%s: %q", how, got)
		}
	}
	// Whatever somebody writes, and whatever a plan takes for its first and last name.
	bits := strings.Split("Zion|Bryce Canyon|Cedar and Moor|Moors, Inc.|, |,| and |&|\n|\n- |\n1. |\t| \\ |;|: | - | – |(|)|“|”|\"|$2,499|alex@acme.example|+1 555 010 4477|東京|#|**|1917|\r\n|\xff|e.g. ", "|")
	bits = append(bits, "|", " | ")
	any := rand.New(rand.NewSource(20))
	for range 4000 {
		var b strings.Builder
		for range any.Intn(40) + 2 {
			b.WriteString(bits[any.Intn(len(bits))])
		}
		m, name := b.String(), func() string { return bits[any.Intn(4)] }
		if any.Intn(3) == 0 {
			name = func() string { i := any.Intn(len(m)); return m[i:min(i+1+any.Intn(20), len(m))] }
		}
		if got := listedIn(m, name(), name()); strings.Contains(got, "@") {
			t.Fatalf("%q in %q", got, m)
		}
	}
}

// ownPlan is a plan for a table whose rows the message lists itself, or, without a first and a last, doesn't.
func ownPlan(one, first, last string) string {
	listed := "[]"
	if first != "" {
		listed = fmt.Sprintf("[%q, %q]", first, last)
	}
	return fmt.Sprintf(`{"title": "A table", "row": "Each row is one of these things.", "one": %q, "belongs": ["it is one"], "out": [], "many": 0, "listed": %s, "subject": "other",
 "columns": [{"name": "Size", "asked": "the size", "kind": "number", "unit": "km²", "counts": "the whole area", "look": ["area"]}, {"name": "Year", "asked": "the year", "kind": "year", "counts": "the first one", "look": ["established"]}], "limits": [], "order": "", "corners": [], "lists": [], "searches": []}`, one, listed)
}

// sentOut has the web answer that it knows nothing, and gives all it's asked for.
func sentOut(t *testing.T) func() []string {
	newTableWorld(t)
	var mu sync.Mutex
	var sent []string
	web := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mu.Lock()
		sent = append(sent, strings.Split(q.Get("titles")+q.Get("srsearch")+q.Get("q")+q.Get("search"), "|")...)
		mu.Unlock()
		if q.Get("q") == "" {
			json.NewEncoder(rw).Encode(map[string]any{"query": map[string]any{"pages": []any{}, "search": []any{}}})
		}
	}))
	t.Cleanup(web.Close)
	webSearchURLFor, wikiBaseFor = func() string { return web.URL + "/html/" }, func() string { return web.URL }
	return func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(sent) }
}

// ownModels answers for the computers: the plan, what they know, and whether a line of those that are looked over stays.
func ownModels(m *tableModels, plan, knows string, stays func(line string) bool) {
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		switch {
		case q.Phase == "columns":
			return plan, nil, true
		case strings.HasPrefix(q.Title, "What it knows"):
			return "NAMES:\n" + firstOf(knows, "NONE") + "\nEND", nil, true
		case strings.HasPrefix(q.Title, "Which belong"):
			var out []string
			for _, x := range regexp.MustCompile(`(?m)^(\d+)\. (.*)$`).FindAllStringSubmatch(q.Words, -1) {
				out = append(out, x[1]+": "+map[bool]string{true: "IN", false: "OUT"}[stays(x[2])])
			}
			return strings.Join(out, "\n"), nil, true
		case strings.HasPrefix(q.Title, "The names in the list"): // it knows a note from a name
			var out []string
			for _, x := range regexp.MustCompile(`(?m)^(\d+)\. behind “.*?”: (.*)$`).FindAllStringSubmatch(q.Words, -1) {
				out = append(out, x[1]+": "+map[bool]string{true: "NOTE", false: map[bool]string{true: "TITLE", false: "PLACE"}[strings.HasPrefix(x[2], "my name")]}[regexp.MustCompile(`^(?:they|seen|owes|paid|pays|in court|call|been|never|me encantó|ne paie|appeler|返事|支払|Alex$)`).MatchString(x[2])])
			}
			return strings.Join(out, "\n"), nil, true
		}
		return "", nil, false
	}
}

// A list of customers, or of who gives a talk on what, has more in it than anybody needs to know. Only the names of the rows are
// looked up.
func TestWhatStandsBesideANameStaysHere(t *testing.T) {
	for _, x := range []struct{ message, one, first, last, private, rows string }{
		{"My customers. The size and the year of each:\nAcme Tools,Alex Rivera,alex@acme.example,+1 555 010 4477\nBorel Bakery,Kim Sato,kim@borel.example,+1 555 010 1188\nDune Optics,Jo Park,jo@dune.example,+1 555 010 3355", "company", "Acme Tools", "Dune Optics", `Rivera|Alex|Sato|Kim|Park|Jo|@|555`, "Acme Tools, Borel Bakery, Dune Optics"},
		{"My customers. The size and the year of each:\nAcme Tools,Alex Rivera,alex@acme.example,+1 555 010 4477\nBorel Bakery,Kim Sato,kim@borel.example,+1 555 010 1188\nDune Optics,Jo Park,jo@dune.example,+1 555 010 3355", "company", "Acme Tools,Alex Rivera,alex@acme.example,+1 555 010 4477", "Dune Optics,Jo Park,jo@dune.example,+1 555 010 3355", `Rivera|Alex|Sato|Kim|Park|Jo|@|555`, "Acme Tools, Borel Bakery, Dune Optics"},
		{"My customers. The size and the year of each:\n- Acme Tools, owes me $4,200\n- Borel Bakery, paid\n- Cedar Freight, in court with them\n- Dune Optics, their boss is Jo Park", "company", "Acme Tools", "Dune Optics", `owes|paid|court|boss|Park|4,200`, "Acme Tools, Borel Bakery, Cedar Freight, Dune Optics"},
		{"My customers. The size and the year of each:\n- Acme Tools\n- Borel Bakery, paid late\n- Cedar Freight, in court with them\n- Dune Optics", "company", "Acme Tools", "Dune Optics", `paid|court`, "Acme Tools, Borel Bakery, Cedar Freight, Dune Optics"},
		{"My customers. The size and the year of each:\n- Acme Tools (owes me $4,200)\n- Bank of Harland (paid late)\n- Dune Optics (call Alex)", "company", "Acme Tools", "Dune Optics", `owes|paid|call|Alex|4,200`, "Acme Tools, Bank of Harland, Dune Optics"},
		{"My customers. The size and the year of each:\n- Acme Tools owes me $4,200\n- Bank of Harland pays late\n- Dune Optics", "company", "Acme Tools", "Dune Optics", `owes|pays|late|4,200`, "Acme Tools, Bank of Harland, Dune Optics"},
		{"My customers. The size and the year of each:\n- Acme Tools\n- Cedar  Mills they never answer\n- Harbor Bank (Alex)\n- Elk Hill, Norland\n- Dune Optics", "company", "Acme Tools", "Dune Optics", `never|answer|Alex`, "Acme Tools, Cedar Mills, Harbor Bank, Elk Hill, Norland, Dune Optics"},
		{"Films I like, with the size and the year of each:\n- Lantern\n- Hello, my name is Ida\n- The Moor, 1984\n- The Moor, 2021\n- Harbor, seen twice, 1995\n- Heat", "film", "Lantern", "Heat", `twice`, "Lantern, Hello, my name is Ida, The Moor, 1984, The Moor, 2021, Harbor, 1995, Heat"},
		{"The size and the year of these cities:\n- Berlin, been there\n- Paris, Texas\n- Portland, US\n- Rome", "city", "Berlin", "Rome", `been`, "Berlin, Paris, Texas, Portland, US, Rome"},
		{"The size and the year of these cities:\n- Portland, Oregon, been there\n- Paris, Texas\n- Springfield, Illinois\n- Rome", "city", "Portland, Oregon", "Rome", `been`, "Portland, Oregon, Paris, Texas, Springfield, Illinois, Rome"},
		{"Los libros, con páginas y año:\n- Rayuela me encantó\n- Cien años de soledad\n- La casa de los espíritus\n- La ciudad y los perros\n- Ficciones", "libro", "Rayuela", "Ficciones", `encantó`, "Rayuela, Cien años de soledad, La casa de los espíritus, La ciudad y los perros, Ficciones"},
		{"The size and the year of these:\n- norwick never pays\n- borel bakery\n- cedar freight they owe me money\n- dune optics", "company", "norwick", "dune optics", `pays|owe`, "norwick, borel bakery, cedar freight, dune optics"},
		{"Mes clients, avec leur taille et l'année :\n- Lorival, ne paie jamais : appeler Julie\n- Merlanne\n- Noëlis", "client", "Lorival", "Noëlis", `paie|Julie`, "Lorival, Merlanne, Noëlis"},
		{"My customers. The size and the year of each:\n- Acme Tools, owes me $4,200\n- Borel Bakery\n- Acme Tools, their boss is Jo Park\n- Dune Optics", "company", "Acme Tools", "Dune Optics", `owes|boss|Park`, "Acme Tools, Borel Bakery, Dune Optics"},
		{"My customers. The size and the year of each:\n- アクメ、返事が来ない\n- ボレル（支払いが遅い）\n- デューン", "company", "アクメ", "デューン", `返事|支払`, "アクメ, ボレル, デューン"},
		{"Who talks about which poet. The size and the year of each poet:\nMia Berg – Ida Moor\nNoah Lund – Finn Vale\nLeo Cruz – Sappho", "poet", "Ida Moor", "Sappho", `Berg|Lund|Cruz`, "Ida Moor, Finn Vale, Sappho"},
	} {
		sent := sentOut(t)
		l, m := tableLead(t)
		l.goal = x.message
		ownModels(m, ownPlan(x.one, x.first, x.last), "", func(string) bool { return true })
		p, err := l.tablePlanned("")
		if err != nil {
			t.Fatal(err)
		}
		r := l.newTable(p)
		things, _ := r.find()
		var rows []string
		for _, one := range things {
			rows = append(rows, one.name)
			r.pagesFor(context.Background(), one)
		}
		if strings.Join(rows, ", ") != x.rows {
			t.Errorf("%q has the rows %q", x.message, rows)
		}
		all := sent()
		for _, s := range all {
			if regexp.MustCompile(x.private).MatchString(s) {
				t.Errorf("goes out: %q", s)
			}
		}
		if len(all) < 2*len(rows) {
			t.Errorf("only %q was looked up", all)
		}
	}
}

// When no model says what the pieces are, a program goes by what they look like: somebody or a sum is spoken of, or ordinary words stand
// behind a mark.
func TestNotesWhereNoModelAnswers(t *testing.T) {
	sent := sentOut(t)
	l, m := tableLead(t)
	l.goal = "The size and the year of each:\n- Acme Tools owes me $4,200\n- Cedar Mills, always late\n- Elk Hill, Norland\n- Harbor Bank (ask for Kim)\n- The Moor, the Tide and the Harbor\n- Dune Optics"
	ownModels(m, ownPlan("company", "Acme Tools", "Dune Optics"), "", func(string) bool { return true })
	says := m.hook
	m.hook = func(ctx context.Context, on hydraLane, q hydraPrompt) (string, error, bool) {
		if strings.HasPrefix(q.Title, "The names in the list") {
			return "", errors.New("out of memory"), true
		}
		return says(ctx, on, q)
	}
	p, err := l.tablePlanned("")
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	things, _ := l.newTable(p).find()
	for _, x := range things {
		rows = append(rows, x.name)
	}
	if got := strings.Join(rows, "|"); got != "Acme Tools|Cedar Mills|Elk Hill, Norland|Harbor Bank|The Moor, the Tide and the Harbor|Dune Optics" {
		t.Errorf("the rows are %q", got)
	}
	if all := strings.Join(sent(), "|"); regexp.MustCompile(`owes|late|Kim`).MatchString(all) {
		t.Errorf("goes out: %q", all)
	}
}

// What a message asks for is found in it in languages that write an article onto the next word, too. A plan was sent back twice for
// "l'année de fondation", which stood in the message, until it left the year out (Dec 30 2026).
func TestWhatAFrenchMessageAsksFor(t *testing.T) {
	for _, x := range [][]string{
		{"Fais-moi un tableau de mes clients avec l'année de fondation, le siège et le nombre d'employés.", "l'année de fondation", "année de la fondation", "le siège", "le nombre d'employés", "!le chiffre d'affaires"},
		{"Una tabella dei miei clienti con l’anno di fondazione e l’indirizzo dell’azienda.", "l'anno di fondazione", "anno di fondazione", "l'indirizzo dell'azienda", "indirizzo", "!il numero di dipendenti"},
	} {
		for _, asked := range x[1:] {
			asked, no := strings.CutPrefix(asked, "!")
			p := &tablePlan{message: x[0], One: "client", Row: "Each row is one of these.", Belongs: []string{"it is one"}, Columns: []*tableColumn{{Name: "Column", Asked: asked, Kind: tableWords, Counts: "as it stands there"}}}
			if bad := strings.Join(p.faults(), "|"); strings.Contains(bad, "isn't in the message") != no {
				t.Errorf("%q: %q", asked, bad)
			}
		}
	}
}

// "Michelin, Clermont-Ferrand" is Michelin, though nobody calls it so. But a town with another land behind it is another one, and so is a
// film from another year. A line that has both of it somewhere is about it, too.
func TestALongerNameInYourList(t *testing.T) {
	for _, x := range []struct{ one, name, article string }{
		{"company", "Michelin, Clermont-Ferrand", "Michelin"},
		{"city", "London, Harland", ""},
		{"city", "Paris, Texas", "Paris,_Texas"},
		{"film", "The Moor, 1984", "The_Moor"},
		{"film", "The Moor, 2021", ""},
		{"museum", "Harbor Museum, Rome", "Harbor_Museum"},
		{"museum", "Harbor Museum, Bern", ""},
	} {
		wikiKnows(t, map[string]string{"Michelin": "French tyre manufacturing company", "London": "Capital and largest city of England", "Paris": "Capital city of France", "Paris, Texas": "City in Texas",
			"The Moor": "1984 film by Mara Ellery", "Harbor Museum": "Art museum in Rome, Norland"}, nil)
		l, m := tableLead(t)
		l.goal = "The size and the year of these:\n- Cedar Hall\n- " + x.name + "\n- Dune Hall"
		ownModels(m, ownPlan(x.one, "Cedar Hall", "Dune Hall"), "", func(string) bool { return true })
		p, err := l.tablePlanned("")
		if err != nil {
			t.Fatal(err)
		}
		things := l.newTable(p).ownList()
		if len(things) != 3 || things[1].name != x.name {
			t.Fatalf("the rows are %+v", things)
		}
		if _, title, _ := strings.Cut(things[1].article, "/wiki/"); title != x.article {
			t.Errorf("%s has the article %q, not %q", x.name, title, x.article)
		}
	}
	bank := &tableThing{marks: []string{"harbor bank boston"}, short: "harbor bank", with: "boston"}
	if !bank.named("Harbor Bank was founded in Boston in 1919") || !bank.named("Harbor Bank, Boston") || bank.named("Harbor Bank was founded in Rome") {
		t.Error("what a line about it needs")
	}
}

// Now and then a reading goes wrong. Most of three count.
func TestThreeReadingsOfANote(t *testing.T) {
	sent := sentOut(t)
	l, m := tableLead(t)
	l.goal = "The size and the year of each:\n- Acme Tools, all of it late\n- Portland, Oregon\n- Dune Optics"
	ownModels(m, ownPlan("company", "Acme Tools", "Dune Optics"), "", func(string) bool { return true })
	says := m.hook
	m.hook = func(ctx context.Context, on hydraLane, q hydraPrompt) (string, error, bool) {
		switch q.Title {
		case "The names in the list":
			return "1 WHO\n2 NOTE", nil, true
		case "The names in the list, a second reading", "The names in the list, a third reading":
			return "1. NOTE\n2. PLACE", nil, true
		}
		return says(ctx, on, q)
	}
	p, err := l.tablePlanned("")
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	things, _ := l.newTable(p).find()
	for _, x := range things {
		rows = append(rows, x.name)
	}
	if got := strings.Join(rows, "|"); got != "Acme Tools|Portland, Oregon|Dune Optics" || strings.Contains(strings.Join(sent(), "|"), "late") {
		t.Errorf("the rows are %q, and %q goes out", got, sent())
	}
}

// What stands behind a name is taken apart by a program, and only what a model calls a note goes.
func TestThePiecesBehindAName(t *testing.T) {
	for s, want := range map[string]string{
		"Zion":                                    "",
		"Cedar Mills, they never answer":          "Cedar Mills|they never answer",
		"Heat, 1995 (dad's favorite)":             "Heat|1995; Heat, 1995|dad's favorite",
		"Tower Bridge - walked over it":           "Tower Bridge|walked over it",
		"Bank of Harland owes me $4,200":          "Bank of Harland|owes me $4,200",
		"Moors, Inc.":                             "",
		"Eat, pray, love":                         "Eat|pray; Eat, pray|love",
		"The Moor: The Uncut Edition":             "The Moor|The Uncut Edition",
		"Harbor Bank (Alex, his boss)":            "Harbor Bank|Alex, his boss",
		"Dune (seen twice) Part Two":              "Dune|seen twice",
		"Lorival, ne paie jamais : appeler Julie": "Lorival|ne paie jamais; Lorival, ne paie jamais|appeler Julie",
		"„Der Schwarm“, Geschenk von Mia":         "„Der Schwarm“|Geschenk von Mia",
		"Borel Bakery,never answers":              "Borel Bakery|never answers",
		"Cedar Freight -call Alex":                "Cedar Freight|call Alex",
		"Kettle at 2,499":                         "",
		"cedar freight they owe me money":         "cedar freight|they owe me money",
		"bread and butter pudding":                "",
		"アクメ、返事が来ない":                              "アクメ|返事が来ない",
		"ボレル（支払いが遅い）":                             "ボレル|支払いが遅い",
	} {
		var got []string
		for _, x := range ownPieces(0, s) {
			got = append(got, x.before+"|"+x.text)
		}
		if strings.Join(got, "; ") != want {
			t.Errorf("%q: %q, not %q", s, strings.Join(got, "; "), want)
		}
	}
}

// A list in a message that isn't the rows may be anybody's names. Somebody here looks it over before anything of it goes out.
func TestAClassListStaysHere(t *testing.T) {
	sent := sentOut(t)
	l, m := tableLead(t)
	l.goal = "My class:\n- Mia Berg\n- Noah Lund\n- Ada Hart\n- Leo Cruz\n- Ida Moor\n- Finn Vale\n- Lea Stone\n- Tom Reed\n- Eva Holm\n- Sappho\n\nA table of poets with the size and the year, so that each can pick one."
	poets := regexp.MustCompile(`^(?:Sappho|Mara Ellery|Alex Rivera)`)
	ownModels(m, ownPlan("poet", "", ""), "Mara Ellery\nAlex Rivera", poets.MatchString)
	p, err := l.tablePlanned("")
	if err != nil {
		t.Fatal(err)
	}
	r := l.newTable(p)
	things, _ := r.find()
	if len(things) != 3 || len(r.left) > 0 {
		t.Errorf("%d poets, left out %+v", len(things), r.left)
	}
	all := strings.Join(sent(), "|")
	if regexp.MustCompile(`Berg|Lund|Hart|Cruz|Moor|Vale|Stone|Reed|Holm`).MatchString(all) || !strings.Contains(all, "Sappho") {
		t.Errorf("goes out: %q", all)
	}
	// Also where a plan takes the children for the rows.
	sent = sentOut(t)
	ownModels(m, ownPlan("poet", "Mia Berg", "Eva Holm"), "", poets.MatchString)
	if p, err = l.tablePlanned(""); err != nil {
		t.Fatal(err)
	}
	if own := l.newTable(p).ownList(); own != nil || len(sent()) > 0 {
		t.Errorf("%d rows, and this goes out: %q", len(own), sent())
	}
}

// Each thing of a person's list has a row of its own, also where Wikipedia has one article for two of them, or their names differ
// only in the word that says what they are, or in a figure behind a comma.
func TestTwoThingsOfYourList(t *testing.T) {
	led := map[string]string{"Harbor Box X": "Harbor Box X and S", "Harbor Box S": "Harbor Box X and S", "Ada Moor": "The Moor sisters", "Ida Moor": "The Moor sisters"}
	for one, list := range map[string][]string{
		"console":               {"Tide Station 5", "Harbor Box X", "Harbor Box S"},
		"pioneer":               {"Ada Moor", "Ida Moor", "Finn Vale"},
		"college or university": {"Cedar College", "Cedar University", "Elk University"},
		"book":                  {"The Moor", "The Moor Book", "Emma"},
		"laptop":                {"Harbor Pro, 14 inch", "Harbor Pro, 16 inch", "Harbor Air, 13 inch"},
		"film":                  {"The Moor, 1984", "The Moor, 2021", "Heat, 1995"},
	} {
		wikiKnows(t, map[string]string{"Harbor Box X and S": "Game consoles", "The Moor sisters": "Pioneers of flight"}, led)
		l, m := tableLead(t)
		l.goal = "The size and the year of these:\n- " + strings.Join(list, "\n- ")
		ownModels(m, ownPlan(one, list[0], list[2]), "", func(string) bool { return true })
		p, err := l.tablePlanned("")
		if err != nil {
			t.Fatal(err)
		}
		var rows []string
		for _, x := range l.newTable(p).ownList() {
			rows = append(rows, x.name)
		}
		if !slices.Equal(rows, list) {
			t.Errorf("of %q there are the rows %q", list, rows)
		}
	}
}
