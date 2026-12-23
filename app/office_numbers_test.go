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
	// Not of words that are only words, of dates, or where no formula goes.
	for _, content := range []string{"Bag,Weight\nA,12 kg\n", "Day,Hours\nMonday,3\nQ1 2026,none\nAll,=SUM(B2:B3)\n", "Day,Pay\n2026-01-02,3.50\nAll,=SUM(B2:B2)\n"} {
		if got := said(content); strings.Contains(got, "hold") {
			t.Errorf("%q: %s", content, got)
		}
	}
	// A list of two numbers in a file with points stays what it is.
	wordsAre(t, "l.xlsx", madeOf(t, ".xlsx", "Size,Ports\n1.5,\"80,43\"\n", "").data, "an Excel file of 1 sheet, each row a line of CSV", "--- sheet 1 of 1: Sheet1, 2 rows, columns A to B ---", "Size,Ports", `1.5,"80,43"`)
}
