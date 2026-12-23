package main

import (
	"strings"
	"testing"
)

// Numbers written 1.200,50 are numbers where a file writes them so, and a cell of words that a formula passes over
// is told.
func TestNumbersWithADecimalComma(t *testing.T) {
	said := func(content string) string { return strings.Join(madeOf(t, ".xlsx", content, "").notes, " | ") }
	table := "| What | Cost |\n|---|---|\n| Fuel | 45,20 |\n| Parts | 1.200,50 € |\n| Tax | € 7,5 |\n| **Total** | =SUM(B2:B4) |\n"
	if got := said(table); got != "Its formula worked out: B5 =SUM(B2:B4) gives 1,253.20 €" {
		t.Errorf("a decimal comma: %s", got)
	}
	if got := said("What,Cost\nFuel,\"45,20\"\nParts,\"3,10\"\nTotal,=SUM(B2:B3)\n"); got != "Its formula worked out: B4 =SUM(B2:B3) gives 48.30" {
		t.Errorf("in CSV: %s", got)
	}
	if got := said("Tag,Betrag\n22.12.2026,\"45,20\"\n23.12.2026,\"3,10\"\nAlles,=SUM(B2:B3)\n"); got != "Its formula worked out: B4 =SUM(B2:B3) gives 48.30" { // a date's points say nothing
		t.Errorf("beside dates: %s", got)
	}
	// Beside numbers with a point it could be anything: it stays as it's written, and is told.
	mixed := "# In\n\n| Who | Amount |\n|---|---|\n| Sam | $1,200.50 |\n| All | =SUM(B2:B2) |\n\n# Out\n\n| What | Amount |\n|---|---|\n| Fuel | 45,20 |\n| All | =SUM(B2:B2) |\n"
	if got := said(mixed); !strings.HasPrefix(got, "Out B2 holds words, “45,20”, which formulas pass over: write only the number there, and its unit in the column's name | ") {
		t.Errorf("mixed: %s", got)
	}
	units := "Bag,Weight\nA,12 kg\nB,9 kg\nC,4\nAll,=SUM(B2:B4)\nMean,=AVERAGE(B1:B4)\n"
	if got := said(units); !strings.HasPrefix(got, "B2 and B3 hold words, like “12 kg”, which formulas pass over: write only the numbers there, and the unit in the column's name | ") {
		t.Errorf("units: %s", got)
	}
	if got := said("Item,Cost\nRent,\"USD 1,200.00\"\nFood,US$350.50\nTotal,=SUM(B2:B3)\n"); !strings.HasPrefix(got, "B2 and B3 hold words, like “USD 1,200.00”, ") {
		t.Errorf("a currency before it: %s", got)
	}
	// Not of words that are only words, of dates, or where no formula goes.
	for _, content := range []string{"Bag,Weight\nA,12 kg\n", "Day,Hours\nMonday,3\nQ1 2026,none\nAll,=SUM(B2:B3)\n", "Day,Pay\n2026-01-02,3.50\nAll,=SUM(B2:B2)\n"} {
		if got := said(content); strings.Contains(got, "hold") {
			t.Errorf("%q: %s", content, got)
		}
	}
	// A list of two numbers in a file with points stays what it is.
	wordsAre(t, "l.xlsx", madeOf(t, ".xlsx", "Size,Ports\n1.5,\"80,43\"\n", "").data, "an Excel file of 1 sheet, each row a line of CSV", "--- sheet 1 of 1: Sheet1, 2 rows, columns A to B ---", "Size,Ports", `1.5,"80,43"`)
}

// Points between thousands: 1.084.831 can be nothing else, nor can 1.200 €, and the rest of its column goes by it.
func TestWholeNumbersWithPoints(t *testing.T) {
	for _, c := range [][2]string{
		{"Land,Menschen\nWien,1.084.831\nGraz,302.749\nLinz,212.538\nAlle,=SUM(B2:B4)\n", "1600118"},
		{"Land;Menschen\nWien;1.084.831\nGraz;302.749\nLinz;212.538\nAlle;=SUM(B2:B4)\n", "1600118"},
		{"| Land | Menschen |\n|---|---|\n| Wien | 1.084.831 |\n| Graz | 302.749 |\n| Alle | =SUM(B2:B3) |\n", "1387580"},
		{"Posten,Betrag\nMiete,1.200 €\nEssen,350 €\nAlles,=SUM(B2:B3)\n", "1,550 €"},
		{"What,Km\nA,302.749\nB,2.5\nAll,=SUM(B2:B3)\n", "305.249"}, // nothing says so: points before a part
	} {
		if d := madeOf(t, ".xlsx", c[0], ""); !strings.HasSuffix(strings.Join(d.notes, " | "), " gives "+c[1]) {
			t.Errorf("%q: %q, not %s", c[0], d.notes, c[1])
		}
	}
}

// A model forgets the quotes around $1,200.00: the two halves are one number again where the headings say so, and
// where they don't it's told which row has too many.
func TestANumberItsOwnCommaParted(t *testing.T) {
	for _, c := range [][3]string{
		{"Item,Cost\nRent,$1,200.00\nFood,$350.50\nTotal,=SUM(B2:B3)\n", "Item,Cost|Rent,1200|Food,350.5|Total,1550.5|[1 formula: B4 =SUM(B2:B3)]", "$1,200.00 in row 2"},
		{"City,People\nOmaha,486,051\nLincoln,291,082\nAda,5\n", "City,People|Omaha,486051|Lincoln,291082|Ada,5", "486,051 in row 2"},
		{"Item,In,Out\nRent,$1,200.00,$2,000\nFood,5,6\n", "Item,In,Out|Rent,1200,2000|Food,5,6", "$1,200.00 in row 2"},
		{"Item,Cost\nLand,-$1,250,000\n", "Item,Cost|Land,-1250000", "-$1,250,000 in row 2"},
		{"Item,Cost,Left\nLand,$1,200,300\n", "Item,Cost,Left|Land,1200,300", "$1,200 in row 2"}, // the one with money goes on
		{"Item,Cost,Months,All\nRent,$1,200,12,=B2*C2\n", "Item,Cost,Months,All|Rent,1200,12,14400|[1 formula: D2 =B2*C2]", "$1,200 in row 2"},
	} {
		d := madeOf(t, ".xlsx", c[0], "")
		x, err := docOf(t, "a.xlsx", d.data)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(x.lines[1:], "|"); got != c[1] || !strings.Contains(strings.Join(d.notes, " "), " more cells than there are headings, so ") || !strings.Contains(strings.Join(d.notes, " "), c[2]+" is one number") {
			t.Errorf("%q: %s, not %s (%q)", c[0], got, c[1], d.notes)
		}
	}
	// A person's own file with semicolons goes by its column as well.
	own := newDeskBench(t)
	own.put(chatHome+"/land.csv", "Land;Menschen\nWien;1.084.831\nGraz;302.749\n")
	if got := sheetSays(t, own.made(`{"path": "land.csv", "save_as": "land.xlsx"}`, "land.xlsx")); got != "Land,Menschen|Wien,1084831|Graz,302749" {
		t.Errorf("a person's file with semicolons: %s", got)
	}
	for _, content := range []string{"Item,A,B\nx,100,200,300\n", "Name,City,Age\nSam,Omaha, NE,40\nLee,Ada,30\n"} {
		if d := madeOf(t, ".xlsx", content, ""); len(d.notes) != 1 || d.notes[0] != `Row 2 has 4 cells and there are 3 headings: a cell with a comma in it needs quotes around it, as "Omaha, NE" has` {
			t.Errorf("%q: %q", content, d.notes)
		}
	}
	// $25 and 200 pieces, as the formula beside them says; and nobody knows which of these is which.
	if d := madeOf(t, ".xlsx", "Item,Cost,Pieces\nBolts,$25,200,=B2/C2\n", ""); len(d.notes) != 2 || !strings.HasSuffix(d.notes[0], "D2 =B2/C2 gives $0.125") || !strings.HasPrefix(d.notes[1], "Row 2 has 4 cells and there are 3 headings") {
		t.Errorf("$25 and 200 pieces: %q", d.notes)
	}
	if d := madeOf(t, ".xlsx", "Item,Cost,Left\nLand,$1,250,000,250\n", ""); len(d.notes) != 1 || !strings.HasPrefix(d.notes[0], "Row 2 has 5 cells and there are 3 headings") {
		t.Errorf("which of them is which: %q", d.notes)
	}
	// A person's own file isn't put together anew: its cells stay as they are.
	b := newDeskBench(t)
	b.put(chatHome+"/own.csv", "City,People\nOmaha,486,051\n")
	if got := sheetSays(t, b.made(`{"path": "own.csv", "save_as": "own.xlsx"}`, "own.xlsx")); got != "City,People|Omaha,486,051" {
		t.Errorf("a person's file: %s", got)
	}
}
