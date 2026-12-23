package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"
)

// oneSheet is an Excel file of one sheet: its rows, the words its cells share, its styles.
func oneSheet(t *testing.T, rows, shared, styles string) []byte {
	return sheetFile(t, `<sheets><sheet name="A" sheetId="1" r:id="rId3"/></sheets>`, map[string]string{
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId3" Type="http://x/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId1" Type="http://x/styles" Target="styles.xml"/><Relationship Id="rId2" Type="http://x/sharedStrings" Target="sharedStrings.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData>` + rows + `</sheetData></worksheet>`,
		"xl/styles.xml":              `<styleSheet>` + styles + `</styleSheet>`,
		"xl/sharedStrings.xml":       `<sst>` + shared,
	})
}

// formats is a workbook's styles with some number formats, the first of which is cell style 0.
func formats(codes ...string) string {
	s, xf := `<numFmts>`, `</numFmts><cellXfs>`
	for i, c := range codes {
		s += fmt.Sprintf(`<numFmt numFmtId="%d" formatCode="%s"/>`, 164+i, strings.ReplaceAll(c, `"`, "&quot;"))
		xf += fmt.Sprintf(`<xf numFmtId="%d"/>`, 164+i)
	}
	return s + xf + `</cellXfs>`
}

// A ZIP code keeps the zero it begins with.
func TestNumbersFilledUpWithZeros(t *testing.T) {
	onlyGo(t)
	codes := []string{"00000", "000-00-0000", "0000", `"INV-"00000`, "0", "0.00", "#,##0", "00000;[Red]-00000", `(000) 000-0000`, "00.00%"}
	row := `<row r="1">`
	want := []string{}
	for i, c := range []struct{ v, shows string }{{"2139", "02139"}, {"78051120", "078-05-1120"}, {"42", "0042"}, {"7", "INV-00007"}, {"7", "7"}, {"7.5", "7.5"}, {"1234", "1234"}, {"-12", "-00012"}, {"4025550123", "(402) 555-0123"}, {"0.123456789", "12.3457%"}} {
		row += fmt.Sprintf(`<c s="%d"><v>%s</v></c>`, i, c.v)
		want = append(want, c.shows)
	}
	file := oneSheet(t, row+`</row><row r="2"><c s="0"><v>123456</v></c><c s="0"><v>12.5</v></c><c s="0" t="str"><v>n/a</v></c></row>`, `</sst>`, formats(codes...))
	linesAre(t, "as they show", "ids.xlsx", file, "--- sheet 1 of 1: A, 2 rows, columns A to J ---", strings.Join(want, ","), "123456,12.5,n/a")
	b := newDeskBench(t)
	b.put(chatHome+"/ids.xlsx", string(file))
	want[len(want)-1] = "12.3456789%" // every digit, where it goes into another sheet
	if csv := string(b.made(`{"path": "ids.xlsx", "save_as": "ids.csv"}`, "ids.csv")); csv != strings.Join(want, ",")+"\n123456,12.5,n/a\n" {
		t.Errorf("as CSV:\n%s", csv)
	}
	// In a new workbook they're numbers still, in their formats: a column's sum has them all.
	ods := openFileOf(t, "spreadsheet", "", `<office:spreadsheet><table:table table:name="A"><table:table-row><table:table-cell office:value-type="float" office:value="5"><text:p>05</text:p></table:table-cell>`+
		`<table:table-cell office:value-type="float" office:value="12"><text:p>12</text:p></table:table-cell></table:table-row></table:table></office:spreadsheet>`)
	b.put(chatHome+"/ids.xlsm", string(file))
	b.put(chatHome+"/hours.ods", string(ods))
	for from, want := range map[string][]string{
		"ids.xlsm":  {`<v>2139</v>`, `<v>7.805112e+07</v>`, `<v>42</v>`, `t="s"><v>0</v>`, `<v>4.025550123e+09</v>`, `formatCode="00000"`, `formatCode="000\-00\-0000"`, `formatCode="0000"`, `formatCode="\(000\)\ 000\-0000"`},
		"hours.ods": {`<v>5</v>`, `<v>12</v>`, `formatCode="00"`},
	} {
		made := b.made(fmt.Sprintf(`{"path": %q, "save_as": "%s.xlsx"}`, from, from), from+".xlsx")
		x := zipPart(t, made, "xl/worksheets/sheet1.xml") + zipPart(t, made, "xl/styles.xml")
		for _, w := range want {
			if !strings.Contains(x, w) {
				t.Errorf("%s: no %s in\n%s", from, w, x)
			}
		}
	}
}

// Words that a big file's cells share are all there, and a cell whose words can't be read says so.
func TestTheWordsCellsShareAreAllThere(t *testing.T) {
	onlyGo(t)
	const rows = 26_000 // of a thousand letters each: more words than a model is given of a document
	var shared, cells strings.Builder
	for i := range rows {
		fmt.Fprintf(&shared, `<si><t>%s%d</t></si>`, strings.Repeat("word ", 200), i)
		fmt.Fprintf(&cells, `<row><c t="s"><v>%d</v></c><c><v>%d</v></c></row>`, i, i)
	}
	b := newDeskBench(t)
	b.put(chatHome+"/big.xlsx", string(oneSheet(t, cells.String(), shared.String()+`</sst>`, "")))
	csv := string(b.made(`{"path": "big.xlsx", "save_as": "big.csv"}`, "big.csv"))
	if lines := strings.Split(strings.TrimSuffix(csv, "\n"), "\n"); len(lines) != rows || lines[rows-1] != strings.Repeat("word ", 200)+fmt.Sprintf("%d,%d", rows-1, rows-1) {
		t.Errorf("%d rows, the last %.40q", len(lines), lines[len(lines)-1])
	}
	// Its list of words breaks off after the first.
	broken := oneSheet(t, `<row><c t="s"><v>0</v></c><c t="s"><v>1</v></c><c><v>5</v></c></row>`, `<si><t>One</t></si><si><t>Tw`, "")
	linesAre(t, "a broken list", "a.xlsx", broken, "--- sheet 1 of 1: A, 1 row, columns A to C ---", "One,[its words can't be read: the file is damaged],5")
	// More of them than are read: what's past those says so, and the file isn't called whole.
	d, err := docOf(t, "a.xlsx", oneSheet(t, `<row><c t="s"><v>0</v></c><c t="s"><v>4300000</v></c></row>`, `<si><t>One</t></si>`+strings.Repeat(`<si/>`, 4_300_000)+`</sst>`, ""))
	if err != nil || !d.cut || d.lines[1] != "One,"+wordsPastMax {
		t.Errorf("past the most: %v, %+v", err, d)
	}
}

// 10⁶ in a cell isn't 106, and a sheet is read once however often the workbook names it.
func TestWhatExcelCellsHold(t *testing.T) {
	up := func(s string) string { return `<r><rPr><vertAlign val="superscript"/></rPr><t>` + s + `</t></r>` }
	linesAre(t, "raised digits", "a.xlsx", oneSheet(t, `<row><c t="s"><v>0</v></c><c t="inlineStr"><is><r><t>m</t></r>`+up("2")+`<r><t> of 10</t></r>`+up("3")+`</is></c></row>`,
		`<si><r><t>5 × 10</t></r>`+up("6")+`<r><t> cells</t></r></si></sst>`, ""), "--- sheet 1 of 1: A, 1 row, columns A to B ---", "5 × 10⁶ cells,m² of 10³")
	// Cells past the last column there is, and ones with nothing in them, aren't kept.
	linesAre(t, "past the last column", "a.xlsx", oneSheet(t, `<row r="1"><c r="A1"><v>1</v></c><c r="B1" s="3"/><c r="XFD1"><v>2</v></c><c r="XFE1"><v>3</v></c><c r="ZZZZ1"><v>4</v></c></row>`, `</sst>`, ""),
		"--- sheet 1 of 1: A, 1 row, columns A to XFD ---", "1 XFD1=2")
	names := ""
	for i := range 300 {
		names += fmt.Sprintf(`<sheet name="S%d" sheetId="%d" r:id="rId3"/>`, i, i+1)
	}
	d, err := docOf(t, "a.xlsx", sheetFile(t, `<sheets>`+names+`</sheets>`, map[string]string{
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId3" Type="http://x/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData>` + strings.Repeat(`<row><c><v>1</v></c></row>`, 100) + `</sheetData></worksheet>`}))
	if err != nil || len(d.lines) != 300+100 {
		t.Errorf("%v, %d lines", err, len(d.lines))
	}
}

// oldRecordOf is one record of an old Excel file: numbers of two bytes, the rest as they are.
func oldRecordOf(kind uint16, parts ...any) []byte {
	var p []byte
	for _, x := range parts {
		switch v := x.(type) {
		case int:
			p = binary.LittleEndian.AppendUint16(p, uint16(v))
		case uint32:
			p = binary.LittleEndian.AppendUint32(p, v)
		case byte:
			p = append(p, v)
		case string:
			p = append(p, v...)
		case float64:
			p = binary.LittleEndian.AppendUint64(p, math.Float64bits(v))
		}
	}
	b := binary.LittleEndian.AppendUint16(nil, kind)
	return append(binary.LittleEndian.AppendUint16(b, uint16(len(p))), p...)
}

// oldWorkbook is an old Excel file of so many sheets, whose rows all lie at the same place.
func oldWorkbook(sheets int, before, rows []byte) []byte {
	b := append(oldRecordOf(0x809, 0x600, 5, 0, 0), before...)
	var at []int
	for range sheets {
		at = append(at, len(b)+4)
		b = append(b, oldRecordOf(0x85, uint32(0), byte(0), byte(0), byte(1), byte(0), "A")...)
	}
	b = append(b, oldRecordOf(0x0A)...)
	for _, a := range at {
		binary.LittleEndian.PutUint32(b[a:], uint32(len(b)))
	}
	b = append(append(append(b, oldRecordOf(0x809, 0x600, 0x10, 0, 0)...), rows...), oldRecordOf(0x0A)...)
	return oleOf(map[string][]byte{"Workbook": b})
}

func TestWhatOldExcelCellsHold(t *testing.T) {
	font := func(up int) []byte {
		return oldRecordOf(0x31, 200, 0, 0, 400, up, byte(0), byte(0), byte(0), byte(0), byte(1), byte(0), "A")
	}
	var before []byte
	for _, up := range []int{0, 0, 0, 0, 1, 2} { // the fifth is number 5: there's no 4
		before = append(before, font(up)...)
	}
	before = append(before, oldRecordOf(0x41E, 164, 5, byte(0), "00000")...)
	before = append(before, oldRecordOf(0xE0, 0, 0)...)
	before = append(before, oldRecordOf(0xE0, 0, 164)...)
	before = append(before, oldRecordOf(0xE0, 0, 10)...)
	// "5 × 106 a" with its 6 in font 5, and "10102" with its last digit in font 6.
	before = append(before, oldRecordOf(0xFC, uint32(2), uint32(2), 9, byte(9), 2, "5\x00 \x00\xd7\x00 \x001\x000\x006\x00 \x00a\x00", 6, 5, 7, 0, 5, byte(8), 1, "10102", 4, 6)...)
	rows := append(oldRecordOf(0xFD, 0, 0, 0, uint32(0)), oldRecordOf(0xFD, 0, 1, 0, uint32(1))...)
	rows = append(rows, oldRecordOf(0x203, 0, 2, 1, float64(2139))...)
	rows = append(rows, oldRecordOf(0x203, 0, 3, 2, float64(0.123456789))...)
	linesAre(t, "raised digits and zeros", "a.xls", oldWorkbook(1, before, rows), "--- sheet 1 of 1: A, 1 row, columns A to D ---", "5 × 10⁶ a,1010_2,02139,12.3457%")
}
