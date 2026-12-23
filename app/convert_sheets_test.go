package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// sheetSays is what an Excel file's cells say, a row after another.
func sheetSays(t *testing.T, data []byte) string {
	t.Helper()
	x, err := docOf(t, "a.xlsx", data)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(slices.DeleteFunc(slices.Clone(x.lines[1:]), func(l string) bool { return strings.Contains(l, "formula") }), "|")
}

// inRegion has this computer be somewhere else.
func inRegion(t *testing.T, region string) {
	t.Helper()
	was := paperRegion
	paperRegion = func() string { return region }
	t.Cleanup(func() { paperRegion = was })
}

// A column of dates is read one way throughout: 13/04/2026 says that 03/04/2026 beside it is in April, whatever this
// computer's own way is.
func TestAColumnsDatesAreReadAlike(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	for i, c := range []struct{ region, csv, says, note string }{
		{"US", "When\n03/04/2026\n13/04/2026\n05/04/2026\n28/04/2026\n", "When|2026-04-03|2026-04-13|2026-04-05|2026-04-28", ""},
		{"DE", "When\n03/04/2026\n04/13/2026\n05/04/2026\n", "When|2026-03-04|2026-04-13|2026-05-04", ""},
		{"US", "When\n03/04/2026\n05/04/2026\n", "When|2026-03-04|2026-05-04", ""}, // nothing says: as people here write them
		{"DE", "When\n03/04/2026\n05/04/2026\n", "When|2026-04-03|2026-04-05", ""},
		{"US", "Booked,Valued,Note\n03/04/2026,04/05/2026,x\n13/04/2026,05/04/2026,4/5\n", "Booked,Valued,Note|2026-04-03,2026-05-04,x|2026-04-13,2026-04-05,4/5", ""}, // the other column goes by it
		{"DE", "Theirs,Also\n04/20/2026,03/04/2026\n", "Theirs,Also|2026-04-20,2026-03-04", ""},
		{"US", "Ours,Theirs\n03/04/2026,03/04/2026\n03/20/2026,20/04/2026\n", "Ours,Theirs|2026-03-04,2026-04-03|2026-03-20,2026-04-20", ""},
		{"US", "When\n13/04/2026\n03/04/2026\n04/28/2026\n", "When|2026-04-13|2026-03-04|2026-04-28", "Some dates of column A begin with the day and some with the month, so one that could be either may be the wrong way round: 03/04/2026 in A3 was taken for 2026-03-04"},
		{"US", "When,Due\n13/04/2026,04/28/2026\n03/04/2026,03/05/2026\n05/04/2026,03/06/2026\n01/30/2026,30/01/2026\n",
			"When,Due|2026-04-13,2026-04-28|2026-03-04,2026-03-05|2026-05-04,2026-03-06|2026-01-30,2026-01-30",
			"Some dates of column A begin with the day and some with the month, so one that could be either may be the wrong way round: 03/04/2026 in A3 was taken for 2026-03-04 " +
				"Some dates of column B begin with the day and some with the month, so one that could be either may be the wrong way round: 03/05/2026 in B3 was taken for 2026-03-05"}, // told once a column
		{"US", "When,Due\n13/04/2026,**02/04/2026**\n03.04.2026,=A2+1\n", "When,Due|2026-04-13,2026-04-02|2026-04-03,2026-04-14", ""},
	} {
		inRegion(t, c.region)
		d := madeOf(t, ".xlsx", c.csv, "")
		if got := sheetSays(t, d.data); got != c.says {
			t.Errorf("%s, %q: %s", c.region, c.csv, got)
		}
		b.put(chatHome+"/dates.csv", c.csv)
		name := fmt.Sprintf("dates-%d.xlsx", i)
		x := b.made(`{"path": "dates.csv", "save_as": "`+name+`"}`, name)
		if got := sheetSays(t, x); !strings.Contains(c.csv, "=") && !strings.Contains(c.csv, "**") && got != c.says {
			t.Errorf("%s, %q converted: %s", c.region, c.csv, got)
		}
		if got := strings.Join(d.notes, " "); c.note != "" && got != c.note || c.note == "" && strings.Contains(got, "Some dates") {
			t.Errorf("%s, %q: %s", c.region, c.csv, got)
		}
	}
	// And in the sheets beside it, when only one of them says.
	inRegion(t, "US")
	if got := sheetSays(t, madeOf(t, ".xlsx", "# One\nWhen\n03/04/2026\n\n# Two\nWhen\n13/04/2026\n", "").data); !strings.Contains(got, "2026-04-03") {
		t.Errorf("%s", got)
	}
}

// Dates far ahead, 9999-12-31 for no end above all, are the days they are: in cells and in what formulas give.
func TestDatesFarAhead(t *testing.T) {
	inRegion(t, "US")
	d := madeOf(t, ".xlsx", "Ends,Worked out\n9999-12-31,\"=DATE(2199,12,31)\"\n2300-01-01,\"=YEAR(DATE(2300,1,1))\"\n12/31/9999,=A3-A5\n2192-04-10,\"=EDATE(A5,12)\"\n1901-01-01,\"=DATE(9999,12,31)-A2\"\nx,\"=DATE(10000,1,1)\"\nx,\"=DATE(26,1,5)\"\n", "")
	if got := sheetSays(t, d.data); got != "Ends,Worked out|9999-12-31,2199-12-31|2300-01-01,2300|9999-12-31,39346|2192-04-10,2193-04-10|1901-01-01,0|x,#NUM!|x,1926-01-05" {
		t.Errorf("%s", got)
	}
}

// What parts a file's columns is known without headings too, when each line has both commas and semicolons.
func TestWhatPartsTheColumns(t *testing.T) {
	inRegion(t, "DE")
	for csv, says := range map[string]string{
		"2026-01-03;12,50;Rent\n2026-01-04;8,00;Food\n":                         "2026-01-03,12.5,Rent|2026-01-04,8,Food",
		"Name, Vorname;Betrag\nMeyer, Anna;12,50\nKraus, Ben;8,00\n":            `"Name, Vorname",Betrag|"Meyer, Anna",12.5|"Kraus, Ben",8`,
		"Meyer, Anna;12\nKraus, Ben;8\n":                                        `"Meyer, Anna",12|"Kraus, Ben",8`,
		"Name,Vorname;Betrag\nMeyer, Anna;12\n":                                 `"Name,Vorname",Betrag|"Meyer, Anna",12`,
		"Konto, März 2026\n\nDatum;Betrag\n03.04.2026;12,50\n04.04.2026;8,00\n": `"Konto, März 2026"|[row 2 is empty]|Datum,Betrag|2026-04-03,12.5|2026-04-04,8`,
		"1,5;2,5\n":                        "1.5,2.5",
		"Meyer,Anna;12\nKraus,Ben,Dr.;8\n": `"Meyer,Anna",12|"Kraus,Ben,Dr.",8`,
		// and these are commas, whatever else stands in their cells
		"Lift, a;b;c\nDrill, c;d\n":                    "Lift,a;b;c|Drill,c;d",
		"\"Lift; big\", 5\n\"Saw; old\", 7\n":          "Lift; big,5|Saw; old,7",
		"Lift,a;b\nDrill,c;d\n":                        "Lift,a;b|Drill,c;d",
		"Lift,a;b;c\nDrill,c;d\n":                      "Lift,a;b;c|Drill,c;d",
		"Lift,a;b\n":                                   "Lift,a;b",
		"Item,Tags\nLift, a;b\nDrill, c;d\n":           "Item,Tags|Lift,a;b|Drill,c;d",
		"Item,Note\n\"Lift; big\",x\n\"Saw; old\",y\n": "Item,Note|Lift; big,x|Saw; old,y",
		"a,b\tc\nd,e\tf\n":                             `"a,b",c|"d,e",f`,
		"a;b\tc\nd;e\tf\n":                             "a;b,c|d;e,f",
		"one\ntwo\n":                                   "one|two",
	} {
		if got := sheetSays(t, madeOf(t, ".xlsx", csv, "").data); got != says {
			t.Errorf("%q: %s", csv, got)
		}
	}
}

// Quotes at a field's beginning are often a word's own: "Big" lift, 5" pipe. They're looked for on their line, not
// through the whole file each time.
func TestQuotesInACSV(t *testing.T) {
	for csv, says := range map[string]string{
		"\"Big\" lift,5\n\"Old\" saw,\"a \"\"b\"\"\"x\n": `"""Big"" lift",5|"""Old"" saw","""a """"b""""""x"`,
		"\"The \"big\" lift\",5\n":                       `"The ""big"" lift",5`,
		"\"two\nlines\",5\n\"one\",6\n":                  "two lines,5|one,6",
		"\"never closed,5\nnext,6\n":                     `"""never closed",5|next,6`,
		"n,sum\n1,\"=IF(A2=\"x\",1,SUM(A2,A2))\"\n2,3\n": "n,sum|1,2|2,3",
	} {
		if got := sheetSays(t, madeOf(t, ".xlsx", csv, "").data); got != says {
			t.Errorf("%q: %s", csv, got)
		}
	}
	// One in quotes that has a bracket missing stays words, and why is told as for one without quotes.
	for _, f := range []string{`"=SUM(A2:A3"`, `=SUM(A2:A3`} {
		if d := madeOf(t, ".xlsx", "n\n1\n2\n"+f+"\n", ""); len(d.notes) != 1 || !strings.Contains(d.notes[0], "A4 =`SUM(A2:A3`: a bracket in it isn't closed") {
			t.Errorf("%s: %q", f, d.notes)
		}
	}
	began := time.Now()
	if n := len(csvRows(strings.Repeat("\"Big\" lift,5\n", 60_000))); n != 60_001 || time.Since(began) > 5*time.Second {
		t.Errorf("%d rows in %v", n, time.Since(began))
	}
}

// A file with semicolons has decimal commas, unless its numbers can only be meant the English way.
func TestCommasInAFileWithSemicolons(t *testing.T) {
	for in, want := range map[string]string{
		"What;Cost\nRent;$2,450\nFood;$600":                     "2450 600",
		"What;Cost\nRent;2,450.00\nFood;1,200\nBus;35":          "2450 1200 35",
		"What;Cost\nHouse;1,234,567\nCar;**35,500**":            "1234567 35500",
		"What;Cost\nRent;-£2,450\nFood;600":                     "-2450 600",
		"Pos;Kilo\n1.1;2,450\n1.2;1,200":                        "1.1 2.45 1.2 1.2",
		"What;Cost\nRent;2,450\nFood;12,50":                     "2.45 12.5",
		"What;Cost\nRent;$2,450\nFood;12,50":                    "2.45 12.5", // some with a decimal comma: so are the others
		"What;Cost\nRent;$2,450\nFood;1.250,500":                "2.45 1250.5",
		"What;Cost\nRent;2.450,00\nFood;1.200\nHouse;1.200.000": "2450 1200 1200000",
		"What;Kilo;Cost\nCoal;2,5;1.200 €\nOil;3,5;-900 €":      "2.5 1200 3.5 -900",
		"Pos;Kilo\n1.100;2,5\n1.110;3,5":                        "1.1 2.5 1.11 3.5", // a part's number, perhaps
		"What;Cost\nRent;1.200":                                 "1.2",
		"What;When;Cost\nRent;01.05.2026;$2,450\nx;y;z\n":       "46143 2450",
	} {
		var got []string
		for _, r := range csvRows(in) {
			for _, x := range r {
				if x.kind == 'n' {
					got = append(got, plainNumber(x.num))
				}
			}
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q: %s, not %s", in, s, want)
		}
	}
	if r := csvRows("What;Cost\nCar;**$35,500**"); !r[1][1].bold || r[1][1].num != 35500 {
		t.Errorf("a bold one: %+v", r[1][1])
	}
	if r := csvRows("What;Cost\nRent;2.450,00 €\nFood;1.200 €"); r[2][1].text != "1.200 €" {
		t.Errorf("not as it's written: %+v", r[2][1])
	}
}

// What's in a person's own cells is what it says: a model writes ' before words and ** round bold ones, a file doesn't.
func TestAPersonsCellsStayAsTheyAre(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	const theirs = "Song,Year,Hours\n'Til dawn,'90s,38:30\n**x**,'0123,5:15\n\"'=1+1\",=1+1,**12**\n"
	b.put(chatHome+"/theirs.csv", theirs)
	x := b.made(`{"path": "theirs.csv", "save_as": "theirs.xlsx"}`, "theirs.xlsx")
	if got := sheetSays(t, x); got != "Song,Year,Hours|'Til dawn,'90s,38:30|**x**,'0123,05:15|'=1+1,=1+1,**12**" {
		t.Errorf("%s", got)
	}
	if s := zipPart(t, x, "xl/worksheets/sheet1.xml"); strings.Contains(s, "<f>") || !strings.Contains(s, "<v>1.6041666666666667</v>") {
		t.Errorf("a formula, or its hours aren't a number: %s", s)
	}
	// From an Excel file too, and back to a CSV.
	b.made(`{"path": "theirs.xlsx", "save_as": "again.csv"}`, "again.csv")
	if got := b.read(chatHome + "/again.csv"); got != "Song,Year,Hours\n'Til dawn,'90s,38:30\n**x**,'0123,05:15\n'=1+1,=1+1,**12**\n" {
		t.Errorf("%q", got)
	}
	// What a model writes is read as it's meant.
	if got := sheetSays(t, madeOf(t, ".xlsx", theirs, "").data); got != "Song,Year,Hours|Til dawn,90s,38:30|x,0123,05:15|=1+1,2,12" {
		t.Errorf("a model's: %s", got)
	}
}

// A line "# Food, drinks" over rows names their sheet, and "# of boxes, cost" is a row of headings.
func TestASheetsNameWithAComma(t *testing.T) {
	for in, want := range map[string]string{
		"# Travel\nWhat,Cost\nBus,5\n\n# Food, drinks\nWhat,Cost\nCola,2\n":     "Travel 2, Food, drinks 2",
		"# Food, drinks\nCola,2\nTea,1\n":                                       "Food, drinks 2",
		"# Food, drinks and more\n\n| What | Cost |\n|---|---|\n| Cola | 2 |\n": "Food, drinks and more 2",
		"# Food, drinks\nWhat;Cost\nCola;2\n":                                   "Food, drinks 2",
		"# of boxes,Cost\n3,5\n4,6\n":                                           "Sheet1 3",
		"# Boxes,Cost\nCola,2\nTea,1\n":                                         "Sheet1 3",
		"# of boxes, cost\n3,5\n4,6\n":                                          "Sheet1 3",
		"# of boxes, cost\n3, 5\n4, 6\n":                                        "Sheet1 3",
		"# Name, first name\nMeyer, Anna\nBrown, Alex\n":                        "Sheet1 3",
		"Name,Note\nBus,x\n# Later, perhaps\n":                                  "Sheet1 3",
		"What,Cost\nBus,5\n# Food, drinks\n# Travel\nWhat,Cost\nBus,5\n":        "Sheet1 3, Travel 2",
	} {
		sheets, _ := sheetsIn(in)
		nameSheets(sheets)
		var got []string
		for _, s := range sheets {
			got = append(got, fmt.Sprint(s.name, " ", len(s.rows)))
		}
		if g := strings.Join(got, ", "); g != want {
			t.Errorf("%q: %s, not %s", in, g, want)
		}
	}
}
