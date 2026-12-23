package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
)

// partIn is one of the parts of an Office file.
func partIn(t *testing.T, data []byte, name string) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	r, err := z.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// workedOut is what formulas come to in a sheet, the last row's, and what the model hears of them.
func workedOut(t *testing.T, sheet string) (says []string, looks []string, notes string) {
	t.Helper()
	sheets, _ := sheetsIn(sheet)
	nameSheets(sheets)
	notes = strings.Join(workOut(sheets), "\n")
	for _, x := range sheets[0].rows[len(sheets[0].rows)-1] {
		if x.kind == 'f' {
			says, looks = append(says, x.result.says()), append(looks, x.result.look())
		}
	}
	return says, looks, notes
}

// A result looks like the numbers it comes from: a part of a thousand is a number and no percentage, and one with cents
// shows them, whatever the look of what it's made of.
func TestAResultsLook(t *testing.T) {
	for _, c := range []struct{ row, says, look string }{
		{"80,8.25%,=A2*B2,=A2+C2", "6.6 86.6", " "},
		{"$80,8.25%,=A2*B2,=B2*A2,=A2-C2", "$6.60 $6.60 $73.40", `"$"#,##0.00 "$"#,##0.00 "$"#,##0.00`},
		{"1000,25%,=A2*B2,=A2*(1-B2),=A2*25%,=A2/B2,=B2*B2", "250 750 250 4000 6.25%", "    0.00%"},
		{"$25,200,=A2/B2,=C2*B2", "$0.125 $25", `"$"#,##0.000 "$"#,##0`},
		{"$9,4,=A2/B2", "$2.25", `"$"#,##0.00`},
		{"$3,20%,=A2*B2,=A2+C2", "$0.60 $3.60", `"$"#,##0.00 "$"#,##0.00`},
		{"975 €,=A2*1.19", "1,160.25 €", `#,##0.00" €"`},
		{"31.5,450,=A2/B2", "0.07", "0.00"},
		{"$100,3,=A2/B2,=A2/4", "$33.33 $25", `"$"#,##0.00 "$"#,##0`},
		{"12%,15%,16%,=AVERAGE(A2:C2),=SUM(A2:C2)", "14.3333% 43%", "0.0% 0%"},
		{`"1,205",35%,=A2*B2,=A2*2`, "421.75 2,410", "#,##0.00 #,##0"},
		{"$20000,6%,48,=PMT(B2/12,C2,-A2)", "$469.70", `"$"#,##0.00`},
		{"$0.01,=A2/7", "$0.0014", `"$"#,##0.0000`},
	} {
		says, looks, _ := workedOut(t, "a,b,c\n"+c.row+"\n")
		if strings.Join(says, " ") != c.says || strings.Join(looks, " ") != c.look {
			t.Errorf("%s: %q (%q), not %q (%q)", c.row, says, looks, c.says, c.look)
		}
	}
	d := madeOf(t, ".xlsx", "Cost,Pieces,Each\n$25,200,=A2/B2\n", "")
	if s := partIn(t, d.data, "xl/styles.xml"); !strings.Contains(s, `formatCode="&quot;$&quot;#,##0.000"`) {
		t.Errorf("not as the file has it: %s", s)
	}
}

// Hours are counted as hours: a week of them doesn't start again at midnight, and times 24 they're a number.
func TestHoursInFormulas(t *testing.T) {
	for _, c := range []struct{ sheet, says, look string }{
		{"Day,In,Out,x\nMon,9:00,17:30,=(C2-B2)*24,=C2-B2,=(C2-B2)*24*25,=(C2-B2)*1440,=24*(C2-B2),=(C2-B2)/(1/24)\n", "8.5 08:30 212.5 510 8.5 8.5", " time    "},
		{"Day,Hours\nMon,8:00\nTue,8:00\nWed,8:00\nThu,8:00\nFri,8:00\nTotal,=SUM(B2:B6),=B2+B3+B4+B5+B6,=SUM(B2:B6)*24*25,=AVERAGE(B2:B6),=SUM(B2:B6)/5,=SUM(B2:B6)-\"38:30\"\n", "40:00 40:00 1000 08:00 8:00 1:30", "[h]:mm [h]:mm  time [h]:mm [h]:mm"},
		{"Day,Who,Hours\nMon,a,8:00\nTue,a,9:30\nWed,a,8:00\nx,=SUMIF(B2:B4,\"a\",C2:C4),=SUMIFS(C2:C4,B2:B4,\"a\"),=AVERAGEIF(B2:B4,\"a\",C2:C4)\n", "25:30 25:30 08:30", "[h]:mm [h]:mm time"},
		{"Week,Hours\n1,38:30\n2,41:15\n3,162:45\nTotal,=SUM(B2:B4),=B2*2,=B3-B2\n", "242:30 77:00 2:45", "[h]:mm [h]:mm [h]:mm"},
		{"Song,Long,Times\na,1:30,3\nb,0:05,48\nx,=B2*C2,=B3*C3\n", "4:30 4:00", "[h]:mm [h]:mm"},
		{"Day,Hours\nMon,8:00\nTue,23:00\nx,=B2+SUM(B2:B3),=SUM(B2:B3)+B2,=SUM(B2:B3)/B2,=B3+1\n", "39:00 39:00 3.875 23:00", "[h]:mm [h]:mm  time"},
		{"a,b\n$5,8:00,=A2+B2,=B2+A2\n", "08:00 08:00", "time time"},
		{"Start,For\n22:00,8:00,=A2+B2\n", "06:00", "time"},                                            // the time it ends
		{"In,Out\n22:00,6:00,=B2-A2,=MOD(B2-A2,1),=B2-A2+1\n", "-16:00 08:00 08:00", "time time time"}, // below zero, which Excel shows as ####
		{"Day,At\n2026-05-01,9:30,=A2+B2,=B2+A2\n", "2026-05-01 09:30 2026-05-01 09:30", "date and time date and time"},
		{"From,To\n2026-05-01 22:00,2026-05-03,=B2-A2,=A2-\"2:00\",=B2-B2\n", "1.08333333333576 2026-05-01 20:00 0", " date and time "},
	} {
		says, looks, _ := workedOut(t, c.sheet)
		if strings.Join(says, " ") != c.says || strings.Join(looks, " ") != c.look {
			t.Errorf("%s: %q (%q), not %q (%q)", c.sheet, says, looks, c.says, c.look)
		}
	}
}

// Numbers are cut off and compared with the fifteen digits a sheet counts with.
func TestFormulasCountWithFifteenDigits(t *testing.T) {
	for f, want := range map[string]string{
		"ROUNDDOWN(0.29,2)": "0.29", "TRUNC(0.29,2)": "0.29", "ROUNDDOWN(1.15,2)": "1.15", "FLOOR(1.15,0.05)": "1.15", "CEILING(A2+A3,0.1)": "0.3", "ROUNDDOWN(0.299,2)": "0.29", "TRUNC(-0.29,2)": "-0.29", "ROUNDDOWN(0.2899999,2)": "0.28",
		`IF(SUM(A2:A3)=0.3,"ok","CHECK")`: "ok", `IF(A2+A3>0.3,"more","ok")`: "ok", `IF(0.1<0.100001,"less","no")`: "less", `COUNTIF(A2:A4,0.3)`: "1", `IF(1000000000000=1000000000001,"same","no")`: "no",
	} {
		if says, _, _ := workedOut(t, "a\n0.1\n0.2\n=A2+A3\n\"="+strings.ReplaceAll(f, `"`, `""`)+"\"\n"); len(says) != 1 || says[0] != want {
			t.Errorf("=%s: %q, not %q", f, says, want)
		}
	}
}

// Only what's been worked out is said to be, and what's left to Excel is named.
func TestWhatIsSaidOfFormulas(t *testing.T) {
	for sheet, want := range map[string]string{
		"a\n1\n=SUM(A2:A2)":            "Its formula worked out: A3 =SUM(A2:A2) gives 1",
		"a\n1\n=SUM(A2:A2),=TODAY()+1": "1 of its 2 formulas worked out: A3 =SUM(A2:A2) gives 1\nNot worked out here: B3 =TODAY()+1. Excel does that as it opens the file; a preview shows that cell empty",
		"a,b\n2026-05-01,2026-05-08\n" + `"=NETWORKDAYS(A2,B2)","=WORKDAY(A2,3)","=DATEDIF(A2,B2,""d"")",=NOW(),=A3+1`: "Not worked out here: A3 =NETWORKDAYS(A2,B2); B3 =WORKDAY(A2,3); C3 =DATEDIF(A2,B2,\"d\") and 2 more. Excel does that as it opens the file; a preview shows those cells empty",
		"a\n1\n=A2/0,=A2*2": "What comes to an error: A3 =A2/0 gives #DIV/0!. Check them, and write the file again\n1 of its 2 formulas worked out: B3 =A2*2 gives 2",
		// As German Excel shows them: worked out all the same.
		"a;b\n800;175\n=ROUND(SUM(A2:B2);0);=WENN(A2>1;2;3)":   "Excel may not know WENN, and shows #NAME? for what it doesn't\n1 of its 2 formulas worked out: A3 =ROUND(SUM(A2:B2),0) gives 975\nNot worked out here: B3 =WENN(A2>1,2,3). Excel does that as it opens the file; a preview shows that cell empty",
		"a\n1\n\"=IF(A2=1;\"\"yes;no\"\";0)\"\n=concat(A2;A2)": "Its 2 formulas worked out: A3 =IF(A2=1,\"yes;no\",0) gives yes;no; A4 =CONCAT(A2,A2) gives 11",
		"Item,Cost\nTape,1\n\"=SUM(B2:B)\",=SUM(B2:B2)":        "What isn't a formula Excel can read is there as words: A3 =`SUM(B2:B)`: Excel can't read `B2:B` in it: `B2:B500`, say, or `B:B` for all of it\nIts formula worked out: B3 =SUM(B2:B2) gives 1",
	} {
		if _, _, got := workedOut(t, sheet); got != want {
			t.Errorf("%q:\n%s\nnot\n%s", sheet, got, want)
		}
	}
	// The totals are at the end of a long sheet.
	var b strings.Builder
	b.WriteString("a,b\n")
	for i := range 600 {
		fmt.Fprintf(&b, "%d,=A%d*2\n", i, i+2)
	}
	b.WriteString("Total,=SUM(B2:B601)\n")
	if _, _, got := workedOut(t, b.String()); !strings.HasPrefix(got, "Its 601 formulas worked out: the last of them, B597 ") || !strings.HasSuffix(got, "; B601 =A601*2 gives 1198; B602 =SUM(B2:B601) gives 359400") {
		t.Error(got)
	}
}

// Excel asks to repair a file with a formula or a name in it that it doesn't take, so none is written: a function that
// wants cells is given cells, a list holds numbers and words, and a sheet's name is as long as Excel counts it.
func TestWhatExcelWouldRefuse(t *testing.T) {
	names := namesOf([]madeSheet{{name: "Sheet1"}, {name: "My Costs"}})
	const cells = " takes only cells there, B2:B9 say, and nothing worked out of them: SUMPRODUCT can do that"
	const list, long = "a list in curly brackets holds only numbers and words in quotes", "the rows of the list in it aren't as long as each other"
	const half = " takes its tests in pairs, and one of them has no other half"
	for f, why := range map[string]string{
		"SUMIF(MONTH(A2:A3),1,B2:B3)": "SUMIF" + cells, "SUMIF(A2:A3,1,B2:B3*2)": "SUMIF" + cells, "SUMIF(A2:A3,1,\"x\")": "SUMIF" + cells, "COUNTIF(A2:A3&B2:B3,1)": "COUNTIF" + cells, "COUNTIF(A2:A3*2,2)": "COUNTIF" + cells, "COUNTIF((A2:A3)*2,2)": "COUNTIF" + cells, "COUNTIF(-A2:A3,2)": "COUNTIF" + cells, "COUNTIF(A2:A3%,2)": "COUNTIF" + cells,
		"COUNTIF({1,2},2)": "COUNTIF" + cells, "COUNTBLANK(A2&\"\")": "COUNTBLANK" + cells, "COUNTIF(TRUE,1)": "COUNTIF" + cells, "COUNTIF(12,1)": "COUNTIF" + cells, "COUNTIF(\"a\",1)": "COUNTIF" + cells, "AVERAGEIF(ABS(A2:A3),\">1\")": "AVERAGEIF" + cells,
		"COUNTIFS(A2:A3,1,YEAR(B2:B3),2026)": "COUNTIFS" + cells, "SUMIFS(B2:B3*2,A2:A3,1)": "SUMIFS" + cells, "SUMIFS(B2:B3,LEFT(A2:A3,1),\"a\")": "SUMIFS" + cells, "MAXIFS(B2:B3,A2:A3+1,1)": "MAXIFS" + cells, "RANK(1,B2:B3*1)": "RANK" + cells, "SUBTOTAL(9,B2:B3*1)": "SUBTOTAL" + cells, "SUBTOTAL(9,B2:B3,C2+1)": "SUBTOTAL" + cells,
		"{a,b}": list, "SUM({1,A2})": list, "{1,2+3}": list, "{}": list, "{1,2": list, "{10%}": list, "{1,}": list, "{1,2;3}": long, "{1;2,3}": long, "MATCH(1,{1,\"a,b;c\";2},0)": long,
		"COUNTIFS(A2:A3,1,B2:B3)": "COUNTIFS" + half, "SUMIFS(B2:B3,A2:A3,1,C2:C3)": "SUMIFS" + half, "MINIFS(B2:B3,A2:A3)": "MINIFS needs at least 3 arguments", "IFS(A2=1,2,A2=2)": "IFS" + half,
		"SUM(B2:B)": "Excel can't read `B2:B` in it: `B2:B500`, say, or `B:B` for all of it", "SUM('My Costs'!$B$2:$B)": "Excel can't read `'My Costs'!$B$2:$B` in it: `'My Costs'!$B$2:$B500`, say, or `'My Costs'!$B:$B` for all of it",
	} {
		if _, _, got := checkFormula(f, names); got != why {
			t.Errorf("=%s: %q, not %q", f, got, why)
		}
	}
	for _, f := range []string{"SUMIF(A2:A3,1,B2:B3)", "SUMIF('My Costs'!A2:A9,\">=\"&B1,'My Costs'!B2:B9)", "COUNTIF(A:A,A2+1)", "COUNTIF($A$2:$A$9,LEFT(B2,3)&\"*\")", "COUNTIF((A2:A3),1)", "COUNTIF(prices,1)", "COUNTBLANK(2:3)",
		"COUNTIF(A2:INDEX(A:A,9),1)", "COUNTIF(OFFSET(A2,0,0,3,1),1)", "COUNTIF(IF(B1=1,A2:A3,C2:C3),1)", "COUNTIF(#REF!,1)", "SUMIFS(B2:B3,A2:A3,\"a\",C2:C3,\">\"&TODAY()-7)", "COUNTIFS(A2:A3,1,B2:B3,2)", "AVERAGEIFS(B2:B3,A2:A3,1)",
		"RANK(B2*1,B2:B9,1)", "SUBTOTAL(9,B2:B3,C2:C3)", "SUM(A2:A3*2)", "IFS(A2=1,2,TRUE,3)", "SUM(COUNTIF(A2:A9,{\"Rent (flat)\",\"Food\"}))", "{1,2;3,4}", "{-1.5,\"a;b\",TRUE,#N/A,1E+3}", "SUM(B2:B9)", "SUM(B:B)", "SWITCH(A2,1,\"a\",\"b\")"} {
		if got, _, why := checkFormula(f, names); why != "" || got != f && got != "_xlfn."+f && !strings.Contains(f, "My") && !strings.Contains(f, "SUMIFS") {
			t.Errorf("=%s: %q %s", f, got, why)
		}
	}

	sheets := []madeSheet{{name: "📊 Sales by region and month 202"}, {name: "📊 Sales by region and month 2026"}, {name: "history"}, {name: strings.Repeat("a", 40)}, {name: strings.Repeat("a", 31)}, {name: "Sales: May"}}
	nameSheets(sheets)
	for i, want := range []string{"📊 Sales by region and month 20", "📊 Sales by region and mont 2", "history 1", strings.Repeat("a", 31), strings.Repeat("a", 27) + " 2", "Sales May"} {
		if sheets[i].name != want {
			t.Errorf("sheet %d is called %q, not %q", i+1, sheets[i].name, want)
		}
	}
	if k, ok := namesOf(sheets).find("History"); !ok || k != 2 {
		t.Error("a formula doesn't find the sheet it names")
	}
	d := madeOf(t, ".xlsx", "Words\n"+strings.Repeat("a", 32_766)+"📊\n"+strings.Repeat("é", 32_767)+"\n", "")
	if s := partIn(t, d.data, "xl/sharedStrings.xml"); strings.Contains(s, "📊") || !strings.Contains(s, "<t>"+strings.Repeat("a", 32_766)+"</t>") || !strings.Contains(s, "<t>"+strings.Repeat("é", 32_767)+"</t>") || !strings.Contains(strings.Join(d.notes, " "), "A cell holds 32,767 letters at most") {
		t.Errorf("a cell of too many letters: %v", d.notes)
	}
}
