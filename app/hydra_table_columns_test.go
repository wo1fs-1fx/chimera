package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A list of presidents has their vice presidents, one of banks the towns they're in, and one of airports their codes: none of these is a row's name.
func TestTheNamesStayInTheirColumn(t *testing.T) {
	names := []string{"Elk", "Fern", "Moor", "Reed", "Tide", "Vale"}
	for _, x := range []struct{ one, heads, row, want string }{
		{"president", "No.|Name (birth–death)|Term|Vice President", "%[1]d|Alex %[2]s (1900–1980)|1950|Sam %[2]s", "Alex"},
		{"vice president", "No.|Name (birth–death)|Term|President", "%[1]d|Alex %[2]s (1900–1980)|1950|Sam %[2]s", "Alex"},
		{"airport", "Name|City|Airport code|Runways", "%[2]s Field|%[2]sport|%[2]sX|%[1]d", "Field"},
		{"drug", "Generic name|Brand name|Drug class", "%[2]sin|%[2]sex|%[2]s blocker", "in"},
		{"company", "Name|Parent company|Founded", "%[2]s Works|%[2]s Holding|19%[1]d", "Works"},
		{"EU country", "State|Joined|People|Capital", "%[2]sland|1995|%[1]d million|%[2]sport", "land"},
		{"economy", "Country|Capital|GDP", "%[2]sland|%[2]sport|$%[1]d billion", "land"},
		{"Bundesland", "Land|Hauptstadt|Einwohner", "%[2]sland|%[2]sport|%[1]d", "land"},
		{"team", "Country|Head coach|Titles", "%[2]sland|Alex %[2]son|%[1]d", "land"},
		{"bank", "Company|Headquarters|Assets", "%[2]s Trust|%[2]sport|$%[1]d billion", "Trust"},
		{"embassy", "Country|Address|Phone", "%[2]sland|%[1]d %[2]s Street|555-01%[1]d", "land"},
		{"building", "City|Name|Height", "%[2]sport|%[2]s Tower|%[1]d m", "Tower"},
		{"capital", "Country|Capital|People", "%[2]sland|%[2]sport|%[1]d", "port"},
	} {
		cells := func(tag, row string) string {
			return "<tr><" + tag + ">" + strings.ReplaceAll(row, "|", "</"+tag+"><"+tag+">") + "</" + tag + "></tr>"
		}
		body := `<html><head><title>All</title></head><body><p>` + strings.Repeat("There are many of them. ", 14) + `</p><table>` + cells("th", x.heads)
		for i, n := range names {
			body += cells("td", fmt.Sprintf(x.row, i+11, n))
		}
		pg, err := readTablePage(tableAnswer{url: "https://atlas.example/all", kind: "text/html", body: []byte(body + "</table></body></html>")})
		if err != nil || len(pg.lists) != 1 {
			t.Fatalf("%v: %+v", err, pg)
		}
		p := &tablePlan{message: "all of them", Row: "Each row is one of them.", One: x.one, Columns: []*tableColumn{{Name: "Size", Kind: tableNumber}}}
		p.tidy()
		rows := pg.lists[0].rowsOf(p)
		for i, n := range names {
			if len(rows) != len(names) || !strings.Contains(rows[i].name, n) || !strings.Contains(rows[i].name, x.want) {
				t.Errorf("a %s of %s: %q", x.one, x.heads, rows[0].name)
				break
			}
		}
	}
}

// "(in thousands)" in the corner over years, quarters, ages or ranks is said of the whole table.
func TestAUnitInTheCornerOverYears(t *testing.T) {
	c := aColumn(tableNumber, "Visitors", "visitors", "visitors")
	for _, first := range [][]string{{"2025", "2024", "2023", "2022"}, {"FY25", "FY24", "FY23", "FY22"}, {"Q1", "Q2", "Q3", "Q4"}, {"Q3 2025", "Q2 2025", "Q1 2025", "Q4 2024"}, {"2024/25", "2023/24", "2022/23", "2021/22"}, {"31.12.2025", "31.12.2024", "31.12.2023", "31.12.2022"}, {"0–4", "5–9", "10–14", "85+"}, {"1", "2", "3", "4"}} {
		rows := `<tr><th>(in thousands)</th><th>Visitors</th><th>Guides</th></tr>`
		for i, f := range first {
			rows += fmt.Sprintf(`<tr><td>%s</td><td>%d,100</td><td>%d</td></tr>`, f, 5-i, 40-i)
		}
		pg, err := readTablePage(tableAnswer{url: "https://park.example/", kind: "text/html", body: []byte(`<html lang="en"><body><p>` + strings.Repeat("Elk Park has many visitors. ", 14) + `</p><table>` + rows + `</table></body></html>`)})
		if err != nil {
			t.Fatal(err)
		}
		park := &tableThing{names: []string{"Elk Park"}, name: "Elk Park"}
		line := pg.lines[len(pg.lines)-len(first)]
		if cell, why, _ := c.hold(tableSaid{value: "5,100", at: []int{1}}, []tableLine{{line, pg.url}}, park, []*tableThing{park}, map[string]tableForm{pg.url: pg.form}); cell.Value != "5,100,000" {
			t.Errorf("%q, %s, of %q", cell.Value, why, line)
		}
	}
}

// A revenue is no profit, though both are money.
func TestAnotherSumIsntTheOneAskedFor(t *testing.T) {
	for _, x := range []struct {
		name, unit, row string
		look            []string
		want            float64
	}{
		{"Profit", "billion US dollars", "Rank: 1 | Name: Elk | Revenue: $713 billion", []string{"profit", "net income"}, 0},
		{"Budget", "million US dollars", "Rank: 1 | Title: Elk | Worldwide gross: $2,923 million | Year: 2009", []string{"budget", "cost"}, 0},
		{"Price", "US dollars", "Name: Elk | Price: undisclosed | Fee: $1 million", []string{"price", "sold for"}, 0},
		{"Price", "US dollars", "Adjusted (million USD): ~$591.5 | Original (million USD): $450.3 | Name: Elk", []string{"price", "sold for"}, 450.3e6},
		{"Price", "US dollars", "#: 18 | Painting: Elk | Sold: March 26, 2013 | Adj. USD: $214.2m", []string{"price", "sold for"}, 214.2e6},
	} {
		p := &tablePlan{message: "x", Row: "Each row is one thing of the kind.", One: "thing", Columns: []*tableColumn{{Name: x.name, Asked: "x", Kind: tableNumber, Unit: x.unit, Look: x.look}}}
		p.tidy()
		p.rank = 0
		if got, by, _ := (&tableRun{p: p}).aheadIn(tableLine{x.row, "https://a.example/"}); got != x.want {
			t.Errorf("%s of %s: %v by %q", x.name, x.row, got, by)
		}
	}
}

// $1,940 per ounce is a price in dollars.
func TestAPricePerOunceIsAPrice(t *testing.T) {
	for _, x := range []struct {
		name, unit, row string
		want            float64
	}{
		{"Price", "US dollars", "Metal: Elkium | Price: $1,940 per ounce", 1940},
		{"Price", "US dollars", "Model: Elk 5 | Price ($/1M tokens): 3.00", 3},
		{"Price", "US dollars", "Country: Elkland | Price: $0.25 per kWh", .25},
		{"Rent", "euros", "City: Elkport | Rent: €45/m²", 45},
	} {
		p := &tablePlan{message: "x", Row: "Each row is one thing of the kind.", One: "thing", Columns: []*tableColumn{{Name: x.name, Asked: "x", Kind: tableNumber, Unit: x.unit}}}
		p.tidy()
		p.rank = 0
		if got, _, _ := (&tableRun{p: p}).aheadIn(tableLine{x.row, "https://a.example/"}); got != x.want {
			t.Errorf("%s of %s: %v", x.name, x.row, got)
		}
	}
}

// The 1. Sinfonie and the 2. Sinfonie are two, and only their numbers tell them apart.
func TestNumbersThatAreAllOfAName(t *testing.T) {
	for one, names := range map[string][]string{"Sinfonie": {"1. Sinfonie", "2. Sinfonie", "3. Sinfonie", "4. Sinfonie"}, "Bezirk": {"1. Bezirk", "2. Bezirk", "3. Bezirk"}, "Liga": {"1. Bundesliga", "2. Bundesliga", "3. Liga"}, "university": {"1. University of Moor", "2. Elk University", "3. Fern College"}} {
		p := &tablePlan{message: "x", Row: "Each row is one of them.", One: one, Columns: []*tableColumn{{Name: "Size", Kind: tableNumber}}}
		p.tidy()
		var found []tableFound
		for _, n := range names {
			found = append(found, tableFound{name: n, by: "list https://a.example/", row: "https://a.example/ 1", line: n + " | Year: 1900"})
		}
		if all := p.gather(found); len(all) != len(names) {
			t.Errorf("%d of %q", len(all), names)
		}
	}
}

// "At least 50 per cent state-owned" isn't about the hundred that were asked for, and "once a capital" not about eleven.
func TestAConditionWithPerCentStays(t *testing.T) {
	for _, x := range []struct{ message, many, belongs string }{
		{"the 100 largest companies that are at least 50 per cent state-owned, with their revenue", "100", "a state owns at least 50 per cent of it"},
		{"the 11 largest cities that were once a capital, with their population", "11", "it was once a capital"},
		{"the 7 longest bridges opened since Sept 2020, with their length", "7", "it was opened since Sept 2020"},
	} {
		p := &tablePlan{message: x.message, Row: "Each row is one of them.", One: "thing", Many: json.Number(x.many), Belongs: []string{x.belongs, "it's one of the " + x.many + " largest"}, Columns: []*tableColumn{{Name: "Length", Kind: tableNumber, Unit: "km"}}}
		p.tidy()
		if fmt.Sprint(p.many) != x.many || !slices.Equal(p.Belongs, []string{x.belongs}) {
			t.Errorf("%s: %d, %q", x.message, p.many, p.Belongs)
		}
	}
}

// GPT-5 may stand on a page as GPT 5, and the RTX 5090 as RTX5090.
func TestAShortNameWrittenInAnotherWay(t *testing.T) {
	for _, x := range [][2]string{{"GPT-5", "The GPT 5 came out in August."}, {"RTX 5090", "Acme RTX5090: 32 GB"}, {"A380", "Der Airbus A 380 ist groß."}, {"MiG-29", "Name: MiG 29 | Year: 1983"}, {"S8+", "Acme S8 Plus, 2017"}, {"X-T1", "The X T1 has a finder"}} {
		pg := &tablePage{url: "https://a.example/", lines: []string{"# All of them", x[1], "The end."}}
		if i, there := pg.finds()(x[0]); i != 1 || !there {
			t.Errorf("%s in %q: %d, %v", x[0], x[1], i, there)
		}
	}
	for _, x := range [][2]string{{"Neman", "Tambo–Ene–Mantaro"}, {"Oder", "Order: 5"}, {"A7", "The SA 700"}} {
		pg := &tablePage{url: "https://a.example/", lines: []string{"# All of them", x[1], "The end."}}
		if i, there := pg.finds()(x[0]); i >= 0 || there {
			t.Errorf("%s in %q: %d, %v", x[0], x[1], i, there)
		}
	}
}

// "Sapling: A Brief History of the Woods" is the whole title of Sapling.
func TestATitleKeepsItsBeginning(t *testing.T) {
	book := &tableThing{names: []string{"Sapling"}, name: "Sapling"}
	(&tablePlan{kind: map[string]bool{}}).settle(book)
	full := "Sapling: A Brief History of the Woods"
	for _, name := range []string{"Full title", "Original title", "Official name"} {
		c := aColumn(tableWords, name, "", "title")
		if cell, why, _ := c.hold(tableSaid{value: full, at: []int{1}}, []tableLine{{"Alex Moor wrote " + full + " in 2011.", "https://a.example/"}}, book, []*tableThing{book}); cell.Value != full {
			t.Errorf("%s: %q %s", name, cell.Value, why)
		}
	}
}

// A page that counts people in ten thousands has a whole column off by that, and it's said.
func TestAColumnOffByTenThousandIsTold(t *testing.T) {
	newTableWorld(t)
	l, _ := tableLead(t)
	p := &tablePlan{message: "cities with their people", Row: "Each row is one city.", One: "city", Columns: []*tableColumn{{Name: "People", Kind: tableNumber, Unit: "people", Asked: "people"}}}
	p.tidy()
	for by, want := range map[float64]string{1e4: "one 10,000th of", 100: "", 1000: "one 1,000th of"} {
		r := l.newTable(p)
		for i, name := range []string{"Elkport", "Fernham", "Moorton", "Reedford"} {
			n := float64(2154 - 300*i)
			r.things = append(r.things, aRow(name, aFigure(n)))
			r.heart = append(r.heart, tableFar{t: r.things[i], col: 0, times: 1 / by, knows: plainFigure(n * by)})
		}
		in, _ := r.rows()
		if got := strings.Join(r.checkFirst(in), " "); !strings.Contains(got, "a unit may have been misread") || !strings.Contains(got, want) {
			t.Errorf("off by %v: %q", by, got)
		}
	}
}

// Three years of warranty are no year of the calendar.
func TestHowManyYearsIsNoYear(t *testing.T) {
	for _, x := range [][4]string{{"Warranty", "year", "how many years the maker guarantees it", tableNumber}, {"Levensduur", "jaar", "hoeveel jaar het dier leeft", tableNumber}, {"Garantie", "jaar", "hoeveel jaar garantie de maker geeft", tableNumber}, {"Regierungszeit", "Jahr", "wie viele Jahre er regierte", tableNumber},
		{"Erstbesteigung", "Jahr", "das Jahr der ersten Besteigung", tableYear}, {"Opened", "year", "the year it was opened", tableYear}} {
		if k := tableKind(&tableColumn{Name: x[0], Kind: tableNumber, Unit: x[1], Counts: x[2]}); k != x[3] {
			t.Errorf("%s: %s", x[0], k)
		}
	}
}
