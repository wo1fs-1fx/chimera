package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

// What a program checks of a table's cells (hydra_table_cells.go, hydra_table_units.go) and of its plan
// (hydra_table_plan.go), and how it puts forms of a name together (hydra_table_find.go).

func aColumn(kind, name, unit string, look ...string) *tableColumn {
	p := &tablePlan{message: "x", Row: "Each row is one thing of the kind.", Columns: []*tableColumn{{Name: name, Kind: kind, Unit: unit, Look: look, Of: []string{"full frame", "APS-C", "Micro Four Thirds"}}}}
	p.tidy()
	return p.Columns[0]
}

func TestFiguresInAPagesWords(t *testing.T) {
	area := aColumn(tableNumber, "Size", "km²", "area")
	grams := aColumn(tableNumber, "Weight", "grams", "weighs")
	dollars := aColumn(tableNumber, "Price", "US dollars", "costs")
	people := aColumn(tableNumber, "Visitors", "visitors a year")
	billion := aColumn(tableNumber, "Parameters", "billion")
	thousands := aColumn(tableNumber, "Longest text", "thousands of tokens", "context")
	gb := aColumn(tableNumber, "File size", "gigabytes")
	heat := aColumn(tableNumber, "Boiling point", "°C")
	deep := aColumn(tableNumber, "Depth", "m")
	for _, x := range []struct {
		c     *tableColumn
		value string
		words string
		want  string // "" when it doesn't hold
		was   string // how it stands there, when a program worked it out
	}{
		{area, "593.26 km2", "Area: 146,597 acres (229.058 sq mi; 59,326 ha; 593.26 km2)", "593.26", ""},
		{area, "146,597 acres", "Area: 146,597 acres (229.058 sq mi; 59,326 ha; 593.26 km2)", "593.26", ""}, // the page has it in the column's unit
		{area, "146,597 acres", "Area: 146,597 acres", "593.26", "146,597 acres"},                           // or a program works it out
		{area, "2 million acres", "It covers nearly 2 million acres of desert.", "8,094", "2 million acres"},
		{area, "593", "Area (km2): 593", "593", ""}, // its unit stands in the heading
		{area, "593", "Area: 593", "", ""},          // it doesn't say of what
		{area, "593 km2", "Length: 593 km", "", ""}, // that's a length
		{area, "594 km2", "Area: 593.26 km2", "", ""},
		{grams, "440 g", "Weight: 440 g (0.97 lb) with battery", "440", ""},
		{grams, "0.97 lb", "Weight: 0.97 lb", "440", "0.97 lb"},
		{grams, "1.2 kg", "It weighs 1.2 kg.", "1,200", "1.2 kg"},
		{grams, "440", "Weight: 440 g body only, 520 g with battery", "440", ""},
		{grams, "44 g", "Weight: 440 g", "", ""},
		{dollars, "$1,299", "Intro price: USD 1,299 (body), USD 1,899 (kit)", "1,299", ""},
		{dollars, "1299 US dollars", "It cost $1,299.95 at launch.", "", ""},
		{dollars, "$1,299.95", "It cost $1,299.95 at launch.", "1,299.95", ""},
		{dollars, "€1,199", "Intro price: €1,199", "", ""}, // one kind of money isn't made into another
		{dollars, "1.2 billion dollars", "It cost $1.2 billion.", "1,200,000,000", ""},
		{people, "4,984,525", "Visitors: 4,984,525 (in 2025)", "4,984,525", ""},
		{people, "4.98 million", "Visitors: 4,984,525 (in 2025)", "4,984,525", ""}, // the page's own figure counts
		{people, "5.2 million", "Visitors: 4,984,525 (in 2025)", "", ""},
		{people, "2025", "Visitors: 4,984,525 (in 2025)", "2,025", ""}, // a program can't tell that it's the year
		{billion, "35", "Number of parameters: 35B with 3B activated", "35", ""},
		{billion, "35B", "Number of parameters: 35B with 3B activated", "35", ""},
		{billion, "56.8", "Parameters counted in its files: 56,823,261,843 (56.8 billion)", "56.8", ""},
		{billion, "56,823,261,843", "Parameters counted in its files: 56,823,261,843 (56.8 billion)", "56.8", ""},
		{billion, "31,577,937,344", "Total parameters: 31,577,937,344 (checkpoint metadata)", "31.58", ""},
		{billion, "1.02T", "Name: Harbor | # of params: 1.02T | License: MIT", "1,020", ""},
		{billion, "2,800", "It has 2.8 trillion parameters.", "2,800", ""},
		{thousands, "1M tokens", "Context window: 1M tokens", "1,000", ""},
		{thousands, "1,000", "Context window: 1M tokens", "1,000", ""},
		{thousands, "128K", "It reads its full 128K context length", "128", ""},
		{thousands, "128", "Context: 128K", "128", ""},
		{thousands, "131,072", "Longest text (context length): 131,072 tokens", "131.1", ""},
		{grams, "5 t", "Weight: 5 t", "5,000,000", "5 t"}, // a tonne is no trillion
		{billion, "270", "A 270M model for phones.", "", ""},
		{billion, "0.27", "A 270M model for phones.", "0.27", ""},
		{gb, "21.3 GB", "Files of it in the form Q4_K_M (4 bits): 21.3 GB", "21.3", ""},
		{gb, "850 MB", "It takes 850 MB.", "0.85", "850 MB"},
		{heat, "212 °F", "Boils at 212 °F", "100", "212 °F"},
		{deep, "-12 m", "Lowest point: −12 m", "-12", ""},
		{deep, "300 m", "It lies at 200-300 m.", "300", ""},
		{deep, "7", "The Harbor X7 is 9 m long.", "", ""}, // the 7 is a name's
	} {
		h, why := x.c.check(x.value, x.words)
		if h.cell.Value != x.want && !(x.want == "" && why != "") || h.cell.Was != x.was || (x.want == "") != (why != "") {
			t.Errorf("%s, %q in %q: %q (%q), %q", x.c.Name, x.value, x.words, h.cell.Value, h.cell.Was, why)
		}
	}
	if h, _ := billion.check("35", "Parameters: 35B"); math.Abs(h.cell.Num-35) > 1e-9 {
		t.Errorf("in billions: %v", h.cell.Num)
	}
}

func TestDaysYearsAndWordsAgainstAPage(t *testing.T) {
	day, year := aColumn(tableDate, "Released", ""), aColumn(tableYear, "Founded", "", "established")
	yes, one := aColumn(tableYesNo, "Stabilizer", "", "stabilized", "stabilization"), aColumn(tableOne, "Sensor", "", "sensor")
	words, quote := aColumn(tableWords, "Mount", ""), aColumn(tableQuote, "Best at", "")
	state := aColumn(tableOne, "State", "", "volcano")
	state.Of = []string{"active", "dormant", "extinct"}
	for _, x := range []struct {
		c                  *tableColumn
		value, words, want string
		doubt              bool
	}{
		{day, "November 19, 1919", "Established: November 19, 1919; 107 years ago (1919-11-19)", "1919-11-19", false},
		{day, "2014-01-27", "Released: 27 January 2014", "2014-01-27", false},
		{day, "2014-01-27", "Released: January 2014", "2014-01", false}, // as much of it as the page says
		{day, "2014-02-27", "Released: 27 January 2014", "", false},
		{day, "soon", "Released: 27 January 2014", "", false},
		{day, "2014-01-27", "Released 01/27/2014", "2014-01-27", false},
		{day, "2199-01-01", "Coming 2199-01-01", "", false},
		{day, "2004-12-14", "Inauguration : 14 décembre 2004", "2004-12-14", false},
		{day, "1954-01-22", "Fecha de creación | 22 de enero de 1954", "1954-01-22", false},
		{day, "1970-10-07", "Name: Nationalpark Elchgrund | Gründung: 07.10.1970", "1970-10-07", false},
		{day, "1970-10-07", "Opened: 07/10/1970", "1970", false}, // it may be July
		{day, "1350 BC", "Built: 1350 BC", "", false},
		{year, "1970 BC", "Built: c. 1970 BCE", "1970 BC", false},
		{year, "1350", "Built: 1350 BC", "1350 BC", false}, // whoever left it out
		{year, "2000 BC", "It was built in the Middle Kingdom (c. 2000–1700 BC).", "2000 BC", false},
		{year, "1971 v. Chr.", "Erbaut: 1971–1926 v. Chr.", "1971 BC", false},
		{year, "312 av. J.-C.", "Construit en 312 av. J.-C.", "312 BC", false},
		{year, "79", "It was buried in AD 79, 79 people say.", "", false}, // which 79 is the year nobody can tell
		{year, "532 AD", "Built: 532 AD", "532", false},
		{year, "1350 BC", "Built: 1350", "", false},
		{one, "not full frame", "It's not full frame.", "", false},
		{state, "active", "The volcano is active.", "active", false},
		{state, "inactive", "The volcano is inactive.", "", false},
		{state, "not active", "The volcano is not active.", "", false},
		{state, "active", "The volcano is not active.", "active", true},
		{state, "active", "The volcano is no longer active.", "active", true},
		{state, "active volcano", "An active volcano in the west", "active", false},
		{year, "1919", "Established: November 19, 1919", "1919", false},
		{year, "1919", "It has 1,919 visitors, 19191 stones and 11919 steps.", "", false},
		{year, "1909", "Established: November 19, 1919", "", false},
		{yes, "Yes, it has one", "In-body stabilization: 5 axes", "Yes", false},
		{yes, "yes", "The body has no stabilization.", "Yes", true},
		{yes, "no", "The body has no stabilization.", "No", false},
		{yes, "Nein", "The body has no stabilization.", "No", false}, // whoever was asked in German
		{yes, "ja", "In-body stabilization: 5 axes", "Yes", false},
		{yes, "maybe", "The body has no stabilization.", "", false},
		{one, "aps-c", "Sensor size: 23.6 mm × 15.6 mm (APS-C)", "APS-C", false},
		{one, "full frame", "Sensor size: 36 mm × 24 mm", "full frame", true},
		{one, "medium format", "Sensor size: 44 mm × 33 mm", "", false},
		{words, "Harbor X", "Lens mount: Harbor X", "Harbor X", false},
		{words, "Harbor X2", "Lens mount: Harbor X", "", false},
		{words, "APS-C 26.1 MP", "Model: Harbor X | Depth: 121 mm | Pixel count: 26 MP", "", false}, // neither the one nor the other
		{words, "APS-C, 26.1 MP", "Its 26.1 MP sensor of the APS-C kind", "APS-C, 26.1 MP", false},
		{words, "24 x 36 mm", "Size: 24x36 mm", "24 x 36 mm", false},
		{words, "Acme Prime", "Lens mount: Harbor X", "", false},
		{quote, "A small camera that keeps out of the way", "Made by hand. A small camera that keeps out of the way. It folds.", "A small camera that keeps out of the way.", false},
		{quote, "The best camera anybody has ever made", "Made by hand. A small camera that keeps out of the way.", "", false},
	} {
		h, why := x.c.check(x.value, x.words)
		if h.cell.Value != x.want && !(x.want == "" && why != "") || (x.want == "") != (why != "") || (h.doubt != "") != x.doubt {
			t.Errorf("%s, %q in %q: %q, %q, doubt %q", x.c.Name, x.value, x.words, h.cell.Value, why, h.doubt)
		}
	}
}

// A reader names a line. A wrong number is put right where another line has the answer, and a line about another thing of
// the table doesn't count.
func TestACellAgainstTheLinesOfItsPages(t *testing.T) {
	p := &tablePlan{message: "mirrorless cameras with weight and price", Row: "Each row is one mirrorless camera.", One: "camera"}
	p.Columns = []*tableColumn{{Name: "Weight", Kind: tableNumber, Unit: "grams", Look: []string{"weighs"}}, {Name: "Price", Kind: tableNumber, Unit: "US dollars", Look: []string{"cost", "price"}}}
	p.tidy()
	x1, x10 := &tableThing{names: []string{"Harbor X-T1"}}, &tableThing{names: []string{"Harbor X-T10"}}
	all := []*tableThing{x1, x10}
	for _, x := range all {
		p.settle(x)
	}
	lines := []tableLine{{"A camera with a long name.", "a"}, {"Weight", "a"}, {"440 g with its battery", "a"}, {"Intro price: $1,299", "a"}, {"The X-T10 weighs 381 g and costs $799.", "b"},
		{"Weight | X-T1: 440 g | X-T10: 381 g", "b"}, {"Harbor is a maker of cameras.", "b"}}
	for _, x := range []struct {
		col   int
		value string
		at    []int
		want  string
		words string
		why   string
	}{
		{0, "440 g", []int{3}, "440", "440 g with its battery", ""},
		{1, "$1,299", []int{4}, "1,299", "Intro price: $1,299", ""},
		{1, "$1,299", []int{2}, "1,299", "Intro price: $1,299", ""}, // the wrong line
		{1, "$1,299", nil, "1,299", "Intro price: $1,299", ""},      // or none
		{0, "381 g", []int{5}, "", "", "that line speaks of Harbor X-T10, not of Harbor X-T1"},
		{0, "381 g", []int{6}, "", "", "speaks of Harbor X-T10"},
		{0, "440 g", []int{6}, "440", "Weight | X-T1: 440 g | X-T10: 381 g", ""},
		{0, "500 g", []int{3}, "", "", "500 g doesn't stand there. Line 3 says: 440 g with its battery"},
		{0, "500 g", []int{99}, "", "", "there is no line 99"},
		{0, "Weight: 440 g", []int{3}, "440", "440 g with its battery", ""},
		{0, "Weight: \"440 g\"", []int{3}, "440", "440 g with its battery", ""},
		{0, "Weight:", []int{3}, "", "", "that's no answer"},
	} {
		cell, why, _ := p.Columns[x.col].hold(tableSaid{x.value, x.at}, lines, x1, all)
		if cell.Value != x.want || cell.Words != x.words || (why == "") != (x.why == "") || !strings.Contains(why, x.why) {
			t.Errorf("%q in %v: %+v, %q", x.value, x.at, cell, why)
		}
	}
	// A few words put together from several lines: they're all looked for, on the same page.
	mount := aColumn(tableWords, "Sensor", "", "sensor", "resolution")
	parts := []tableLine{{"A camera of 2014.", "a"}, {"Sensor type: CMOS", "a"}, {"Sensor size: 23.6 mm × 15.6 mm (APS-C)", "a"}, {"Maximum resolution: 26 MP", "a"}, {"Sensor: APS-C, 40 MP", "b"}}
	for _, x := range []struct {
		value string
		at    []int
		want  string
	}{{"APS-C CMOS, 26 MP", []int{3}, "Sensor type: CMOS … Sensor size: 23.6 mm × 15.6 mm (APS-C) … Maximum resolution: 26 MP"}, {"APS-C 26 MP", []int{4, 3}, "Sensor size: 23.6 mm × 15.6 mm (APS-C) … Maximum resolution: 26 MP"}, {"APS-C 40 MP", []int{3}, ""}, {"CMOS", []int{2}, "Sensor type: CMOS"}} {
		cell, why, _ := mount.hold(tableSaid{x.value, x.at}, parts, x1, all)
		if x.value == "APS-C 40 MP" {
			x.want = "Sensor: APS-C, 40 MP" // it stands on the other page, whole
		}
		if cell.Words != x.want {
			t.Errorf("%s: %+v, %s", x.value, cell, why)
		}
	}
	// Only the lines it needs, and of a long one only the sentence.
	parts = []tableLine{{"Weight: 574 g", "a"}, {"The Harbor X1 came late. It has an APS-C sensor. Many bought one.", "a"}, {"Maximum resolution: 26 MP", "a"}}
	if cell, why, _ := mount.hold(tableSaid{"APS-C 26 MP", []int{3, 1, 2}}, parts, x1, all); cell.Words != "It has an APS-C sensor. … Maximum resolution: 26 MP" {
		t.Errorf("%+v, %s", cell, why)
	}
	parts = []tableLine{{"It has a CMOS sensor. It is of the APS-C kind.", "a"}, {"The CMOS came first. It takes pictures of 26 MP.", "a"}}
	if cell, why, _ := mount.hold(tableSaid{"APS-C CMOS 26 MP", []int{1, 2}}, parts, x1, all); cell.Words != "It is of the APS-C kind. … The CMOS came first. It takes pictures of 26 MP." {
		t.Errorf("%+v, %s", cell, why)
	}
	// What a thing costs now isn't what it cost at its launch: a second reader looks at that.
	launch := aColumn(tableNumber, "Price at launch", "US dollars")
	for words, doubt := range map[string]bool{"The Harbor X1 can currently be found for just under US$1,700.": true, "The Harbor X1 was launched at US$1,700.": false} {
		if cell, _, got := launch.hold(tableSaid{"$1,700", []int{1}}, []tableLine{{words, "a"}}, x1, all); cell.Value != "1,700" || (got != "") != doubt {
			t.Errorf("%s: %+v, %q", words, cell, got)
		}
	}
	belongs, why, said := readAnswers("**BELONGS:** no, it's a lens (a zoom).\n\n1: 440 g [3]\n2. NOT THERE\n3: 5 [1]", 2)
	if belongs == nil || *belongs || why != "it's a lens (a zoom" || said[1].value != "440 g " || !slices.Equal(said[1].at, []int{3}) || !tableNothing.MatchString(said[2].value) || len(said) != 2 {
		t.Errorf("%v %q %+v", *belongs, why, said)
	}
	// Whoever thinks aloud first is held to what comes last.
	_, _, said = readAnswers("1. **Weight**: [26] says 743 g with its battery.\n2. **Price**: [9]\n\nBELONGS: yes\n1: 440 g [3]\n2: NOT THERE (line [18] praises it)", 2)
	if said[1].value != "440 g " || !tableNothing.MatchString(said[2].value) {
		t.Errorf("%+v", said)
	}
	long := "Model: Harbor X1 | " + strings.Repeat("Depth: 59 mm | ", 30) + "Weight: 440 g | " + strings.Repeat("Width: 9 mm | ", 9) + "Year: 2014"
	if got := rowPart(long, strings.Index(long, "440 g")); got != "Model: Harbor X1 | … | Weight: 440 g | …" {
		t.Error(got)
	}
	if got := rowPart(long, strings.Index(long, "2014")); got != "Model: Harbor X1 | … | Year: 2014" {
		t.Error(got)
	}
	for in, want := range map[string]string{"1: 4,984,525 (2025) [9, 12]": "[9 12]", "1: 146,597 acres (229 sq mi) (line 7)": "[7]", "1: yes [lines 3-4]": "[3 4]", "1: 1919": "[]"} {
		if _, _, said = readAnswers(in, 1); fmt.Sprint(said[1].at) != want {
			t.Errorf("%s: %+v", in, said)
		}
	}
}

// A later version of a thing is another thing, also when it isn't in the table: neither its lines nor its page speak of the
// first.
func TestAnotherVersionIsAnotherThing(t *testing.T) {
	p := &tablePlan{}
	first, second := &tableThing{names: []string{"Harbor X5"}}, &tableThing{names: []string{"Harbor X5 II"}}
	p.settle(first)
	p.settle(second)
	for words, want := range map[string][2]bool{ // whether each of them is named
		"The Harbor X5 weighs 440 g.":                      {true, false},
		"Harbor X5 Mark III: 500 g":                        {false, false},
		"X5 II: 500 g":                                     {false, false}, // it's the second one, though not in its full name
		"The Harbor X5 II weighs 500 g.":                   {false, true},
		"The Harbor X5 II replaced the Harbor X5 in 2015.": {true, true},
		"Harbor X5 MkII and X5 III":                        {false, false},
		"The X5 is lighter than an X5 III.":                {true, false},
	} {
		if got := [2]bool{first.named(words), second.named(words)}; got != want {
			t.Errorf("%s: %v", words, got)
		}
	}
	price := aColumn(tableNumber, "Price", "US dollars")
	all := []*tableThing{first, second}
	if cell, why, _ := price.hold(tableSaid{"$1,199", []int{1}}, []tableLine{{"Harbor X5 Mark III, intro price: $1,199", "a"}}, first, all); !cell.empty() || !strings.Contains(why, "another version of it") {
		t.Errorf("%+v %s", cell, why)
	}
	lines := []string{"Intro price: $1,199", "It takes the place of the Harbor X5."}
	if (&tablePage{title: "Harbor X5 Mark III - Wikipedia", lines: lines}).speaksOf(first) || !(&tablePage{title: "Harbor X5 or X5 Mark III?", lines: lines}).speaksOf(first) || !(&tablePage{title: "Cameras of 2012", lines: lines}).speaksOf(first) {
		t.Error("which page speaks of the first one")
	}
}

// What a page says right with a figure goes with it: rows that look alike may differ there.
func TestWhatAPageSaysWithAFigure(t *testing.T) {
	for _, x := range []struct {
		c                  *tableColumn
		value, words, want string
	}{
		{aColumn(tableNumber, "Weight", "grams"), "557 g", "Weight: 557 g (20 oz) (1.228 lb) including battery and memory cards", "including battery and memory cards"},
		{aColumn(tableNumber, "Weight", "grams"), "650 g", "Weight: 650 g (23 oz) (body only), 738 g (26.0 oz) (incl. battery and memory card)", "body only"},
		{aColumn(tableNumber, "Weight", "grams"), "738 g", "Weight: 650 g (23 oz) (body only), 738 g (26.0 oz) (incl. battery and memory card)", "incl. battery and memory card"},
		{aColumn(tableNumber, "Weight", "grams"), "716 g", "Weight: 716 g (1.58 lb / 25.3 oz)", ""},
		{aColumn(tableNumber, "Weight", "grams"), "440", "Name: Harbor | Weight (body only): 440 g | Year: 2014", "body only"},
		{aColumn(tableNumber, "Weight", "grams"), "440", "Name: Harbor | Weight (grams): 440 | Year: 2014", ""},
		{aColumn(tableNumber, "Weight", "grams"), "440 g", "It weighs 440 g without its battery, which is a lot.", "without its battery"},
		{aColumn(tableNumber, "Weight", "grams"), "440 g", "It weighs 440 g and has two dials.", ""},
		{aColumn(tableNumber, "Size", "acres"), "146,597", "Area: 146,597 acres (229.058 sq mi; 59,326 ha; 593.26 km2)", ""},
		{aColumn(tableNumber, "Visitors", "visitors a year"), "4,984,525", "Visitors: 4,984,525 (in 2025)", "in 2025"},
		{aColumn(tableNumber, "Visitors", "visitors a year"), "1,967,367", "Name: Cedar | Recreation visitors (2025): 1,967,367 | Text: nice", "in 2025"},
		{aColumn(tableNumber, "Price", "US dollars"), "$750", "Price: US$750 body only, US$850 with 16-50mm kit lens", "body only"},
		{aColumn(tableNumber, "Price", "US dollars"), "850", "Price: US$750 body only, US$850 with 16-50mm kit lens", "with 16-50mm kit lens"},
		{aColumn(tableNumber, "Price", "US dollars"), "1,699", "Intro price: USD 1,699 JPY 253,000", ""},
		{aColumn(tableNumber, "Price", "US dollars"), "3,499", "Intro price: MSRP $3,499 (USD) £2,239.00 (GBP) 2019", ""},
		{aColumn(tableNumber, "Context length", "tokens"), "1,048,576", "Longest text by its settings (context length): 1,048,576 tokens", ""},
		{aColumn(tableNumber, "Price", "US dollars"), "$899", "Its MSRP is $899 for the body and $999 with a lens.", "for the body"},
	} {
		h, why := x.c.check(x.value, x.words)
		if why != "" || h.cell.More != x.want {
			t.Errorf("%s in %q: %q instead of %q %s", x.value, x.words, h.cell.More, x.want, why)
		}
	}
}

// One page says how many came in 2024, a list beside it how many in 2025: a column that wants the newest is told of it.
func TestANewerFigureOnAnotherLine(t *testing.T) {
	c := aColumn(tableNumber, "Visitors", "visitors")
	for _, x := range []struct {
		asked, counts string
		want          bool
	}{{"", "the most recently available full calendar year", true}, {"how many people come a year", "all who came", true}, {"", "everybody who ever came", false}, {"how many people came a year", "those of 2019", false}} {
		if c.Asked, c.Counts = x.asked, x.counts; c.wantsNewest() != x.want {
			t.Errorf("%+v", x)
		}
	}
	c.Asked, c.Counts = "", ""
	lines := []tableLine{{"Name: Cedar | Founded: 1919 | Recreation visitors (2025): 1,967,367 | Area (2026): 35,835 acres", "a"}, {"Visitors: 2,498,075 (in 2024)", "b"}, {"It was made larger in 2026 by 300 acres.", "b"}}
	cell := tableCell{Value: "2,498,075", Num: 2498075, Words: lines[1].text}
	if n, _ := c.newer(cell, lines); n != 0 {
		t.Error("nobody asked for the newest")
	}
	c.Counts = "the most recent yearly count"
	if n, says := c.newer(cell, lines); n != 1 || says != "line 1 has a newer one, of 2025: 1,967,367" {
		t.Errorf("%d: %s", n, says)
	}
	cell.Words, cell.Num = lines[0].text, 1967367
	if n, says := c.newer(cell, lines); n != 0 {
		t.Errorf("%d: %s", n, says)
	}
	// The year may stand in the row's own cell for it, or be the heading of each figure.
	c = aColumn(tableNumber, "Revenue", "US dollars", "revenue")
	c.Counts = "of its most recent full year"
	pages := []tableLine{{"Year: 2024 | Period end: 31 Dec 2024 | Revenue: $402.56 B | Change: -5.49%", "a"}, {"Year: 2025 | Period end: 31 Dec 2025 | Revenue: $398.10 B | Change: -1.11%", "a"}, {"Revenue (US$ billion) | 2025: 398.1 | 2024: 402.56 | 2023: 425.9", "b"}, {"2023 | Revenue (USD million): 425,900", "c"}}
	// A figure that no year stands with yields to one of this year or the last.
	now := time.Now().Year()
	undated := tableCell{Value: "281.7", Num: 281.7e9, Words: "Rank: 3 | Company: Acme | Revenue ($B) USD: $281.7", URL: "b"}
	for _, x := range []struct {
		line string
		want string
	}{{fmt.Sprintf("Revenue: US$331.8 billion (%d)", now), fmt.Sprintf("its line doesn't say which year it's of, and line 2 has one of %d: US$331.8 billion", now)}, {fmt.Sprintf("Revenue: US$331.8 billion (%d)", now-4), ""}, {"Revenue: US$331.8 billion", ""}} {
		if _, says := c.newer(undated, []tableLine{{undated.Words, "b"}, {x.line, "a"}}); says != x.want {
			t.Errorf("%q: %q", x.line, says)
		}
	}
	// What sets the column against something else isn't the column's, nor what's of another size altogether.
	dated := tableCell{Value: "713.2", Num: 713.2e9, Words: "Revenue: US$713.20 billion (2025)", URL: "a"}
	for _, line := range []string{"Rank: 16 | Name: Acme | Profit per $100 in Revenue (2026): $3.10 | Profit: $22B", "Year: 2026 | Revenue growth: $31 billion", "Revenue per employee (2026): $339,000", "Name: Acme | Revenue (2026): $3.10"} {
		if n, says := c.newer(dated, []tableLine{{dated.Words, "a"}, {line, "b"}}); n != 0 {
			t.Errorf("%q is said to be a newer one: %s", line, says)
		}
	}
	// A sentence with several years says of none of its figures which year it's of, and net income is no revenue.
	loose := []tableLine{{"Year: 2024 | Revenue: $205.03 B", "a"}, {"Its current revenue (TTM) is $408.95 billion. In 2025 it made a revenue of $232.00 billion, in 2024 one of $205.03 billion.", "a"}, {"Net income: CN¥31.8 billion (2025) (US$4.75 billion)", "b"}}
	c.Look = append(c.Look, "net revenue")
	h, _ := c.check("$205.03 B", loose[0].text)
	h.cell.Words, h.cell.URL = loose[0].text, "a"
	if n, says := c.newer(h.cell, loose); n != 0 {
		t.Errorf("line %d is said to have a newer one: %s", n, says)
	}
	if n, says := c.newer(h.cell, append(loose, tableLine{"Revenue: CN¥2.78 trillion (2025) (US$415.52 billion)", "b"})); n != 4 || !strings.HasSuffix(says, "of 2025: US$415.52 billion") {
		t.Errorf("line %d: %s", n, says)
	}
	for _, x := range []struct {
		value     string
		at, newer int
		more      string
	}{{"$402.56 B", 1, 2, "in 2024"}, {"$398.10 B", 2, 0, "in 2025"}, {"402.56", 3, 2, "in 2024"}, {"398.1", 3, 0, "in 2025"}, {"425,900", 4, 2, "in 2023"}} {
		h, why := c.check(x.value, pages[x.at-1].text)
		h.cell.Words, h.cell.URL = pages[x.at-1].text, pages[x.at-1].url
		if n, says := c.newer(h.cell, pages); n != x.newer || h.cell.More != x.more {
			t.Errorf("%s in line %d: %q (%q) %s, newer in line %d, not %d: %s", x.value, x.at, h.cell.Value, h.cell.More, why, n, x.newer, says)
		}
	}
}

func TestFormsOfOneNameArePutTogether(t *testing.T) {
	p := &tablePlan{message: "x", Row: "Each row is one national park.", One: "national park", Columns: []*tableColumn{{Name: "Size"}}}
	p.tidy()
	names := func(in ...string) string {
		var found []tableFound
		for i, n := range in {
			found = append(found, tableFound{name: n, by: fmt.Sprint(i)})
		}
		var out []string
		for _, t := range p.gather(found) {
			p.settle(t)
			out = append(out, fmt.Sprintf("%s %d", t.name, len(t.by)))
		}
		return strings.Join(out, ", ")
	}
	for _, x := range []struct{ got, want string }{
		{names("Cedar Ridge", "Cedar Ridge National Park", "cedar ridge", "The Cedar Ridge"), "Cedar Ridge National Park 4"},
		{names("Fjord d'Été", "Fjord d’Ete", "Fjord d'Ete National Park"), "Fjord d'Ete National Park 3"},
		{names("Elk Canyon", "Red Canyon", "Canyon"), "Elk Canyon 1, Red Canyon 1, Canyon 1"},
		{names("Harbor X-T1", "X-T1", "Harbor XT1", "Harbor X-T10", "X-T1 II"), "Harbor X-T1 3, Harbor X-T10 1, X-T1 II 1"},
		{names("Acme α7", "Acme A7", "Acme A7R", "a7"), "Acme α7 3, Acme A7R 1"},
		{names("Galaxy S8", "Galaxy S8+", "Galaxy S8 Plus"), "Galaxy S8 1, Galaxy S8 Plus 2"},
		{names("C", "C++", "C#"), "C 1, C++ 1, C# 1"},
		{names("National Park"), "National Park 1"},
		{names("Cedar Lake", "Cedar Lake - 1,943 Feet", "Cedar Lake: 594 m", "Cedar Lake – about 984 to 988 feet", "Cedar Lake, 1971"), "Cedar Lake 5"},
		{names("Harbor X1", "Harbor X1: $899", "2001: A Harbor Story", "Moose, Elk and 3 Others", "Catch-22"), "Harbor X1 2, 2001: A Harbor Story 1, Moose, Elk and 3 Others 1, Catch-22 1"},
		{names("In Elk Canyon", "In the Red Cave", "Elk Canyon", "Elk Canyon National Park"), "In Elk Canyon 1, In the Red Cave 1, Elk Canyon National Park 2"}, // no maker's name

	} {
		if x.got != x.want {
			t.Errorf("%s, not %s", x.got, x.want)
		}
	}
	// What Wikipedia has one article for is one thing, unless their figures say it's two.
	all := p.gather([]tableFound{{name: "Harbor X100"}, {name: "Harbor X100S"}, {name: "Old Harbor X100 (2011)"}, {name: "Cedar"}, {name: "Cedar Woods"}})
	for i, a := range []string{"x", "x", "x", "c", "c"} {
		all[i].article = "https://en.wikipedia.org/wiki/" + a
	}
	if got := p.oneArticle(all); len(got) != 3 || len(got[0].names) != 2 || len(got[2].names) != 2 {
		t.Errorf("%d things: %+v", len(got), got)
	}
	// An article about it is known by the English names of the lists, whatever language the message is in.
	german := &tablePlan{Row: "Jede Zeile ist ein Leuchtturm.", One: "Leuchtturm"}
	if a := (&wikiArticle{Title: "Cedar Point", Description: "lighthouse in Norland"}); german.kin(a) {
		t.Error("nothing says that it's one")
	} else if german.Lists = []string{"List of lighthouses in Norland"}; !german.kin(a) {
		t.Error("the list says that it's one")
	}
	if !p.mayBeOne(&tableThing{name: "Harbor Alpha 7"}, &tableThing{name: "Harbor α7"}) || p.mayBeOne(&tableThing{name: "Harbor X1"}, &tableThing{name: "Harbor X2"}) || p.mayBeOne(&tableThing{name: "Elk"}, &tableThing{name: "Moose"}) {
		t.Error("what a model may call the same")
	}
}

const parkPlan = `{"title": "Parks of the north", "row": "Each row is one national park in Norland or Westland.", "one": "national park", "belongs": ["it is a national park", "it lies in Norland or Westland"], "out": ["national monuments"], "many": 0, "subject": "other",
 "columns": [{"name": "Name", "asked": "", "kind": "words", "counts": "its name"}, {"name": "Size", "asked": "their size", "kind": "number", "unit": "km²", "counts": "all of its area", "look": ["area", "acres"]}, {"name": "Founded", "asked": "the year they were founded", "kind": "year", "counts": "the year it became a national park", "look": ["established"]},
 {"name": "Visitors", "asked": "how many people come a year", "kind": "number", "unit": "visitors a year", "counts": "the newest yearly count", "look": ["visitors"]}],
 "limits": [], "order": "Size", "corners": ["those in Norland", "those in Westland"], "lists": ["Wikipedia: List of national parks of Norland"], "searches": ["national parks in Norland and Westland"]}`

const parkMessage = "A table of all national parks in Norland and Westland with their size, the year they were founded and how many people come a year."

func TestThePlanOfATable(t *testing.T) {
	p, bad := readTablePlan("Here it is:\n```json\n"+parkPlan+"\n```", parkMessage)
	if len(bad) > 0 || len(p.Columns) != 3 || p.order != 0 || p.Lists[0] != "List of national parks of Norland" || p.many != 0 || p.Columns[0].unit.of != "an area" || p.Subject != "other" || !p.kind["parks"] {
		t.Fatalf("%v: %+v", bad, p)
	}
	// One who thinks better of it writes it again: the last one counts.
	p, bad = readTablePlan(strings.Replace(parkPlan, "Parks of the north", "Parks", 1)+"\n\nWait, {I} should fix the title:\n```json\n"+parkPlan+"\n```\nThat's it.", parkMessage)
	if len(bad) > 0 || p.Title != "Parks of the north" {
		t.Errorf("%v: %+v", bad, p)
	}
	p, _ = readTablePlan(strings.Replace(parkPlan, "in Norland or Westland.", "in Norland or Westland, with its size, the year it was founded and its visitors.", 1), parkMessage)
	if p.Row != "Each row is one national park in Norland or Westland." {
		t.Errorf("what a row is says what the columns do: %q", p.Row)
	}
	limit := func(s string) string { return strings.Replace(parkPlan, `"limits": []`, `"limits": [`+s+`]`, 1) }
	if p, bad = readTablePlan(limit(`{"column": "", "least": null, "most": null, "asked": ""}`), parkMessage); len(bad) > 0 || len(p.Limits) > 0 {
		t.Errorf("a limit with nothing in it: %v", bad)
	}
	// A day the message sets as a limit gets its column from the program.
	for name, want := range map[string]string{"Opened": "Opened", "": "Date"} {
		p, bad = readTablePlan(limit(`{"column": "`+name+`", "least": "2026-09-01", "most": null, "asked": "since September 2026"}`), parkMessage+" Only those since September 2026.")
		if len(bad) > 0 || len(p.Columns) != 4 || p.Columns[3].Name != want || p.Columns[3].Kind != tableDate || len(p.Limits) != 1 || p.Limits[0].col != 3 {
			t.Errorf("%v: %+v", bad, p)
		}
	}
	// A limit on something nobody asked for has a column of its own, which shows that a row belongs.
	since := strings.Replace(strings.Replace(parkPlan, `"asked": "the year they were founded"`, `"asked": ""`, 1), `"limits": []`, `"limits": [{"column": "Founded", "least": "1950", "most": null, "asked": "since 1950"}]`, 1)
	if p, bad = readTablePlan(since, parkMessage+" Only those since 1950."); len(bad) > 0 || len(p.Columns) != 3 || len(p.Limits) != 1 {
		t.Errorf("%v: %+v", bad, p)
	}
	if p, bad = readTablePlan(since, parkMessage); len(bad) != 2 || len(p.Columns) != 2 { // the message says nothing of 1950
		t.Errorf("%v: %+v", bad, p)
	}
	// Nor does it say what the table does.
	q := &tablePlan{message: "the twenty largest makers with what they earn", Row: "Each row is one maker, and the table says what it earns, what it profits and when it was founded.", Columns: []*tableColumn{{Name: "Revenue"}}}
	if q.tidy(); q.Row != "Each row is one maker." {
		t.Errorf("what a row is: %q", q.Row)
	}
	// What it keeps out by name no other sentence of it lets in.
	q = &tablePlan{message: "parks", Row: "Each row is one national park.", Belongs: []string{"it's called a national park", "a national monument is in unless the page also calls it a park", "a historic site is not one", "also closed ones", "a camera without a mirror, no reflex camera"}, Out: []string{"national monuments, historic sites and trails", "reflex cameras"}, Columns: []*tableColumn{{Name: "Size"}}}
	if q.tidy(); strings.Join(q.Belongs, "; ") != "it's called a national park; a historic site is not one; also closed ones; a camera without a mirror, no reflex camera" {
		t.Errorf("it belongs when: %q", q.Belongs)
	}
	q = &tablePlan{message: "makers with their revenue", Row: "Each row is one maker.", One: "a maker", Columns: []*tableColumn{{Name: "Maker", Kind: tableWords, Asked: "makers"}, {Name: "Revenue", Kind: tableNumber, Unit: "US dollars", Asked: "revenue"}}}
	if q.tidy(); len(q.Columns) != 1 || q.Columns[0].Name != "Revenue" { // what a row is called is there by itself
		t.Errorf("%d columns", len(q.Columns))
	}
	// The message says "AI" and a row is a model, whatever somebody calls the subject.
	for _, x := range []struct{ message, row, want string }{
		{"twelve open AI models for programming", "Each row is one open AI model for programming.", "AI models"},
		{"all chairs by three makers, with their models", "Each row is one chair model.", "other"},
		{"what AI does in cars of twelve makers", "Each row is one car model.", "other"},
	} {
		p = &tablePlan{message: x.message, Row: x.row, One: "model", Subject: "other"}
		if p.tidy(); p.Subject != x.want {
			t.Errorf("%s: %s", x.message, p.Subject)
		}
	}
	// Those that come first by a column: it's there though nobody asked for it, and it has to be one that can be told apart.
	oldest := strings.Replace(strings.Replace(parkPlan, `"asked": "the year they were founded"`, `"asked": ""`, 1), `"limits": []`, `"limits": [], "first": {"column": "Founded", "by": "least"}`, 1)
	if p, bad = readTablePlan(oldest, parkMessage); len(bad) > 0 || p.rank != 1 || p.order != 1 || !p.up || len(p.Columns) != 3 {
		t.Errorf("%v: %+v", bad, p)
	}
	if p, bad = readTablePlan(strings.Replace(oldest, `"column": "Founded"`, `"column": "Name"`, 1), parkMessage); len(bad) != 2 || p.rank != -1 { // and then the year is one nobody asked for
		t.Errorf("%v: %+v", bad, p)
	}
	// That something is among so many nobody can say who reads about one.
	many := strings.NewReplacer(`"many": 0`, `"many": 12`, `"it is a national park", `, `"it is a national park", "it ranks among the twelve oldest", `, `"national monuments"`, `"national monuments", "one that isn't among the 12 oldest"`).Replace(parkPlan)
	if p, _ = readTablePlan(many, strings.Replace(parkMessage, "all", "the twelve oldest", 1)); p.many != 12 || len(p.Belongs) != 2 || len(p.Out) != 1 || !strings.Contains(p.later(), "Only 12 go into the table in the end") {
		t.Errorf("%d: %q %q", p.many, p.Belongs, p.Out)
	}
	for in, want := range map[string]string{"One national park in Norland, its name, and three things the message asks about it.": "Each row is one national park in Norland.", "Each row is one national park in Norland, as the message names it, with its size": "Each row is one national park in Norland.",
		"Jede Zeile ist ein Park in Norland": "Jede Zeile ist ein Park in Norland.", "Each row is one national park in Norland, Westland or Eastland": "Each row is one national park in Norland, Westland or Eastland."} {
		if p, _ = readTablePlan(strings.Replace(parkPlan, "Each row is one national park in Norland or Westland.", in, 1), parkMessage+" Eastland"); p.Row != want {
			t.Errorf("%q became %q", in, p.Row)
		}
	}
	change := func(old, new string) string { return strings.Replace(parkPlan, old, new, 1) }
	for _, x := range []struct{ answer, message, want string }{
		{"I'd say size and year.", parkMessage, "can't be read"},
		{parkPlan[:300], parkMessage, "can't be read"},
		{change(`"kind": "year"`, `"kind": "century"`), parkMessage, `the kind "century"`},
		{change(`"unit": "km²", `, ""), parkMessage, "has no unit"},
		{change(`"their size"`, `"their depth"`), parkMessage, "isn't in the message"},
		{change(`"asked": "their size"`, `"asked": ""`), parkMessage, `doesn't ask for the column "Size"`},
		{change(`"counts": "all of its area"`, `"counts": ""`), parkMessage, `no "counts"`},
		{change(`"limits": []`, `"limits": [{"column": "Size", "least": 500, "most": null, "asked": "big"}]`), parkMessage, "the limit 500"},
		{change(`"limits": []`, `"limits": [{"column": "Depth", "least": 500}]`), parkMessage, "no such column"},
		{change(`"limits": []`, `"limits": [{"column": "", "least": "1950", "asked": "since 1950"}]`), parkMessage + " since 1950", "the limit \"since 1950\" has no column"},
		{change("in Norland or Westland.", "of the Eastmark company."), parkMessage, `speaks of "Eastmark"`},
		// The night the table had one row: a name read into two words that are none.
		{change("one national park in Norland or Westland.", "one NorWest model."), "A table of nor west models with their size, the year they were founded and how many people come a year", `"NorWest", which the message writes as separate words`},
	} {
		if _, bad := readTablePlan(x.answer, x.message); !strings.Contains(strings.Join(bad, "\n"), x.want) {
			t.Errorf("%s: %q", x.want, bad)
		}
	}
	// What a program can put right itself needs nobody.
	loose := change(`"many": 0`, `"many": "20"`)
	loose = strings.Replace(loose, `"look": ["established"]},`, `"look": "established", },`, 1)
	p, bad = readTablePlan(loose, "Twenty parks: "+parkMessage)
	if p == nil || len(bad) > 0 || p.many != 20 || !slices.Equal(p.Columns[1].Look, []string{"established"}) {
		t.Errorf("%v: %+v", bad, p)
	}
	if p, _ = readTablePlan(loose, parkMessage); p.many != 0 {
		t.Error("nobody asked for twenty")
	}
	p, bad = readTablePlan(change(`"limits": []`, `"limits": [{"column": "Founded", "least": "1950", "asked": "since 1950"}]`), parkMessage+" Only those since 1950.")
	if len(bad) > 0 || len(p.Limits) != 1 || p.Limits[0].least != "1950" || p.Limits[0].col != 1 {
		t.Errorf("%v: %+v", bad, p.Limits)
	}
	if got := fmt.Sprint(countsIn("Twenty-five cameras, two dozen lenses, 3 hundred bags and a dozen caps of 2026")); got != "[20 25 2 24 3 300 12 2026]" {
		t.Error(got)
	}
	p.Subject = "software"
	if p.tidy(); p.Subject != "other" {
		t.Error("parks are no software")
	}
}

// "Inactive" has "active" in it, and says the opposite.
func TestAnAnswerThatSaysItIsntSo(t *testing.T) {
	p := &tablePlan{message: "x", Columns: []*tableColumn{{Name: "State", Kind: tableOne, Of: []string{"active", "dormant", "extinct"}}}}
	p.tidy()
	for _, x := range []struct {
		value, words, want string
		doubt              bool
	}{
		{"inactive", "The volcano is inactive.", "", false}, // it's none of the three
		{"not active", "The volcano is not active.", "", false},
		{"no longer active", "The volcano is no longer active.", "", false},
		{"active", "The volcano is inactive.", "active", true}, // somebody else looks at that
		{"still active", "The volcano is still active.", "active", false},
		{"dormant", "The volcano is dormant, and not active.", "dormant", false},
	} {
		if h, why := p.Columns[0].check(x.value, x.words); h.cell.Value != x.want || (why == "") != (x.want != "") || (h.doubt != "") != x.doubt {
			t.Errorf("%q in %q stands as %q, doubt %q %s", x.value, x.words, h.cell.Value, h.doubt, why)
		}
	}
}

// A place is wanted made of three parts, and a reader has two of them: what they write for the third goes, and the rest stands. (From a list of eruptions, Jan 1 2027: "Ahyi, NOT THERE, United
// States" stood on a page.) A title may have such words in it.
func TestAnAnswerThatLacksAPart(t *testing.T) {
	lines := []tableLine{{"Volcano: Ahyi | Country: United States | Song: Anna's Not There", "https://a.example/"}}
	ahyi := &tableThing{name: "Ahyi", marks: []string{"ahyi"}}
	for said, want := range map[string]string{"Ahyi, NOT THERE, United States": "Ahyi, United States", "Ahyi (NOT THERE), United States": "Ahyi, United States", "Ahyi; United States; NOT THERE": "Ahyi; United States", "United States / NOT THERE": "United States", "Anna's Not There": "Anna's Not There", "NOT THERE, NOT THERE": ""} {
		if cell, why, _ := aColumn(tableWords, "Location", "").hold(tableSaid{value: said, at: []int{1}}, lines, ahyi, nil); cell.Value != want || (why == "") != (want != "") {
			t.Errorf("of %q the table has %q (%s)", said, cell.Value, why)
		}
	}
}

// The year a row of figures is of says nothing of when a thing was founded, and a row about a sister of it is one to look at
// twice.
func TestWhatARowIsAbout(t *testing.T) {
	p := &tablePlan{message: "x", One: "company", Columns: []*tableColumn{{Name: "Size"}}}
	p.tidy()
	all := p.gather([]tableFound{{name: "Acme"}, {name: "Harbor Group"}, {name: "Lantern"}})
	for _, x := range all {
		p.settle(x)
	}
	founded, year, day := aColumn(tableYear, "Founded", "", "founded", "established"), aColumn(tableYear, "Year", ""), aColumn(tableDate, "Founded", "", "founded")
	sum := aColumn(tableNumber, "Revenue", "billion US dollars", "revenue")
	for _, x := range []struct {
		c           *tableColumn
		of          int
		value, line string
		want, doubt string
	}{
		{founded, 0, "1997", "Year: 1997 | Revenue in million US$: 148 | Employees: 614", "", ""},
		{founded, 0, "1997", "1997 | Revenue (USD million): 148", "", ""},
		{founded, 0, "1994", "Founded: July 5, 1994", "1994", ""},
		{day, 0, "1997", "Year: 1997 | Revenue in million US$: 148 | Employees: 614", "", ""},
		{day, 0, "1997", "Year: 1997 | Founded: May 2, 1997", "1997-05-02", ""},
		{founded, 2, "1962", "Title: Lantern | Year: 1962 | Box office: $59.5 million", "1962", ""},
		{founded, 2, "1962", "Year: 1962 | Title: Lantern | Box office: $59.5 million", "1962", ""},
		{year, 2, "1962", "Year: 1962 | Director: Kim Sato", "1962", ""},
		{founded, 0, "1990", "Name: Acme | Founded: 01.01.2006 | Note: one before it 1990/94", "", ""}, // the row has another for it
		{founded, 0, "2006", "Name: Acme | Founded: 01.01.2006 | Note: one before it 1990/94", "2006", ""},
		{founded, 0, "1978", "Name: Acme | Land: BY BY | Gründung: 01.08.1978 | Größe [ha]: 20.804", "1978", ""},
		{sum, 0, "77.7", "Name: Acme | Revenue USD (in billions): 717 | Profit USD (in billions): 77.7", "", ""},
		{sum, 0, "717", "Name: Acme | Revenue USD (in billions): 717 | Profit USD (in billions): 77.7", "717", ""},
		{sum, 0, "717", "Name: Acme | Sales USD (in billions): 717 | Profit USD (in billions): 77.7", "717", ""}, // no heading says it as the column does
		{founded, 1, "1926", "Group company: Harbor Industries | Established: 1926 | Products: looms", "1926", "that row is about Harbor Industries"},
		{founded, 1, "1937", "Name: Harbor | Established: 1937 | Products: boats", "1937", ""},
		{founded, 1, "1937", "Rank: 3 | Name: Harbor Holdings Inc. | Established: 1937", "1937", ""},
	} {
		cell, why, doubt := x.c.hold(tableSaid{x.value, []int{1}}, []tableLine{{x.line, "a"}}, all[x.of], all)
		if cell.Value != x.want || doubt != x.doubt {
			t.Errorf("%s of %s from %q: %q, doubt %q, %s", x.c.Name, all[x.of].name, x.line, cell.Value, doubt, why)
		}
	}
}

// A reader who says only the year gets the page's day where that's the day of the same. Where the words have another day of
// that year, nobody said which it is.
func TestTheDayOfSomethingElse(t *testing.T) {
	founded := aColumn(tableDate, "Founded", "", "founded", "established")
	for _, x := range [][3]string{
		{"1919", "The park was established in 1919, and its road opened on July 4, 1919.", "1919"},
		{"1998", "Founded: 1998, went public on May 3, 1998", "1998"},
		{"May 2014", "It was founded in May 2014 and opened its first shop on May 27, 2014.", "2014-05"},
		{"2011 (highest point reached on March 14, 2011)", "Name: Harbor Tower | Founded: 2011 (highest point reached on March 14, 2011)", "2011"},
		{"1919", "Its road opened on July 4, 1919, and the park itself on November 19, 1919.", "1919"},
		{"November 19, 1919", "Its road opened on July 4, 1919, and the park itself on November 19, 1919.", "1919-11-19"},
		{"1919", "Founded: November 19, 1919", "1919-11-19"}, // what the rule is for
		{"1997", "Year: 1997 | Founded: May 2, 1997", "1997-05-02"},
	} {
		if h, why := founded.check(x[0], x[1], pointForm); why != "" || h.cell.Value != x[2] {
			t.Errorf("%q in %q stands as %q and not as %s. %s", x[0], x[1], h.cell.Value, x[2], why)
		}
	}
}

// "5–21 August 2016" is two days, and the first is when it begins.
func TestFromOneDayToAnother(t *testing.T) {
	began := aColumn(tableDate, "Began", "", "began", "date")
	for _, x := range [][3]string{
		{"5 August 2016", "Games: Harbor City | Date: 5–21 August 2016", "2016-08-05"},
		{"5–21 August 2016", "Games: Harbor City | Date: 5–21 August 2016", "2016-08-05"},
		{"21 August 2016", "Games: Harbor City | Closed: 5–21 August 2016", "2016-08-21"},
		{"2016", "Games: Harbor City | Date: 5–21 August 2016", "2016"},
		{"1 July – 18 November 1916", "Date: 1 July – 18 November 1916 (4 months, 2 weeks and 3 days)", "1916-07-01"},
		{"July 1, 1863", "Date: July 1–3, 1863", "1863-07-01"},
		{"July 31, 2010", "It ran from July 31 to August 2, 2010.", "2010-07-31"},
		{"28 December 2019", "Date: 28 December – 4 January 2020", "2019-12-28"},
		{"5. August 2016", "Sie fanden vom 5. bis 21. August 2016 statt.", "2016-08-05"},
		{"5.8.2016", "Datum: 5.8.–21.8.2016", "2016-08-05"},
		{"5 de agosto de 2016", "Fecha: del 5 al 21 de agosto de 2016", "2016-08-05"},
		{"4 January 2020", "12 rooms – 4 January 2020", "2020-01-04"},
		{"1990", "Date: 1990–1995", "1990"},
	} {
		if h, why := began.check(x[0], x[1], pointForm); why != "" || h.cell.Value != x[2] {
			t.Errorf("%q in %q stands as %q and not as %s. %s", x[0], x[1], h.cell.Value, x[2], why)
		}
	}
}

// The first of two years before Christ is one as well, whatever stands between them, and so are all under such a heading.
func TestTheFirstOfTwoYearsBeforeChrist(t *testing.T) {
	built := aColumn(tableYear, "Built", "", "built", "reign", "founded")
	for _, x := range [][3]string{
		{"between 1550 and 1292 BC", "It was built between 1550 and 1292 BC.", "1550 BC"},
		{"1550", "It was built between 1550 and 1292 BC.", "1550 BC"},
		{"1550 BC", "Der Tempel wurde zwischen 1550 und 1292 v. Chr. erbaut.", "1550 BC"},
		{"1458", "It was left in 1458 or 1457 BC.", "1458 BC"},
		{"1353", "Reign: c. 1353 – c. 1336 BC", "1353 BC"},
		{"1279", "Built: 1279/78 BC", "1279 BC"},
		{"1390s BC", "It dates from the 1390s BC.", "1390 BC"},
		{"336 BC", "Temple: Cedar | Reign (BC): 336–323", "336 BC"},
		{"1279", "Temple: Cedar | Reign (BC): 1279–1213", "1279 BC"},
		// and these aren't
		{"1922", "It was rebuilt in 1922 and 300 BC graves were found.", "1922"},
		{"1922", "Temple: Cedar | Period: 13th century BC | Built: 1922", "1922"},
		{"1886", "City: Vancouver, BC | Founded: 1886", "1886"},
		{"1886", "Vancouver, BC: founded in 1886", "1886"},
		{"1990", "Built: 1990 to 1995", "1990"},
	} {
		if h, why := built.check(x[0], x[1], pointForm); why != "" || h.cell.Value != x[2] {
			t.Errorf("%q in %q stands as %q and not as %s. %s", x[0], x[1], h.cell.Value, x[2], why)
		}
	}
}

// A cell that only says again what the column is for is empty, and so is one that has the row's own name where another one's is wanted. A capital
// may be called like its country.
func TestACellThatSaysNothing(t *testing.T) {
	elk, fern := &tableThing{names: []string{"Elk 5"}}, &tableThing{names: []string{"Fern 2"}}
	land := &tableThing{names: []string{"Moorland"}}
	for _, x := range []*tableThing{elk, fern, land} {
		(&tablePlan{}).settle(x)
	}
	rival := aColumn(tableWords, "Motor Boat", "", "compared to", "motor boat")
	rival.Counts = "the name of the motor boat it is compared to"
	next := aColumn(tableWords, "Successor", "", "followed by")
	capital := aColumn(tableWords, "Capital", "", "capital")
	hull := aColumn(tableWords, "Hull", "", "hull")
	hull.Counts = "what its hull is made of, like oak and steel"
	for _, x := range []struct {
		c          *tableColumn
		t          *tableThing
		said, line string
		want, why  string
	}{
		{rival, elk, "Motor Boat — the name of the motor boat it is compared to", "Elk 5 has a motor and a name, compared to others.", "", "only says again what the column is for"},
		{rival, elk, "the name of the motor boat it is compared to", "Elk 5 has a motor and a name, compared to others.", "", "only says again what the column is for"},
		{rival, elk, "Motor Boat — Fern 2", "Elk 5 is faster than Fern 2.", "Fern 2", ""},
		{rival, elk, "Motor Boat", "Elk 5 is a motor boat.", "", "that's no answer"},
		{rival, elk, "Elk 5", "Test: HTX | Elk 5: 61.5 | Fern 2: 70.1", "", "that's Elk 5 itself, and this column is for another one"},
		{rival, elk, "Fern 2", "Elk 5 is faster than Fern 2.", "Fern 2", ""},
		{next, elk, "Elk 5", "Elk 5 was followed by nothing.", "", "that's Elk 5 itself"},
		{next, elk, "Elk 5 Mark II", "Elk 5 was followed by the Elk 5 Mark II.", "Elk 5 Mark II", ""},
		{capital, land, "Moorland", "Moorland's capital is Moorland as well.", "Moorland", ""},
		{hull, elk, "oak and steel", "Elk 5 has a hull of oak and steel.", "oak and steel", ""},
	} {
		cell, why, _ := x.c.hold(tableSaid{value: x.said, at: []int{1}}, []tableLine{{x.line, "https://a.example/"}}, x.t, []*tableThing{elk, land})
		if cell.Value != x.want || (x.why == "") != (why == "") || !strings.Contains(why, x.why) {
			t.Errorf("%s, %q: %q, for %q", x.c.Name, x.said, cell.Value, why)
		}
	}
}
