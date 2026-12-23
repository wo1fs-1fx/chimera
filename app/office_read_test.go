package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// docOf writes a file and reads its words.
func docOf(t *testing.T, name string, data []byte) (*docText, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return readDocument(context.Background(), p, data[:min(len(data), 8<<10)], true)
}

// wordsAre checks a document's kind and lines, all of them.
func wordsAre(t *testing.T, name string, data []byte, what string, lines ...string) *docText {
	t.Helper()
	d, err := docOf(t, name, data)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if d.what != what || !slices.Equal(d.lines, lines) {
		t.Fatalf("%s: %q\n%s\nwanted %q\n%s", name, d.what, strings.Join(d.lines, "\n"), what, strings.Join(lines, "\n"))
	}
	return d
}

const wNS = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"`

func wordFile(t *testing.T) []byte {
	p := func(style, words string) string {
		if style != "" {
			style = `<w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>`
		}
		return `<w:p>` + style + `<w:r><w:t xml:space="preserve">` + words + `</w:t></w:r></w:p>`
	}
	item := func(list, level, words string) string {
		return `<w:p><w:pPr><w:numPr><w:ilvl w:val="` + level + `"/><w:numId w:val="` + list + `"/></w:numPr></w:pPr><w:r><w:t>` + words + `</w:t></w:r></w:p>`
	}
	body := p("Titel", "Rental offer") + p("berschrift1", "Terms") +
		p("", "The rent is 900 &amp; due on the 1st.") +
		`<w:p><w:r><w:t>It ends </w:t></w:r><w:del w:id="1"><w:r><w:delText>never</w:delText></w:r></w:del><w:ins w:id="2"><w:r><w:t>in May</w:t></w:r></w:ins><w:r><w:footnoteReference w:id="2"/><w:t>.</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>See </w:t></w:r><w:hyperlink r:id="rId9"><w:r><w:t>the rules</w:t></w:r></w:hyperlink><w:r><w:t>.</w:t></w:r></w:p>` +
		item("1", "0", "First") + item("1", "1", "inside") + item("1", "0", "Second") + item("2", "0", "One") + item("2", "0", "Two") +
		`<w:tbl><w:tblPr><w:tblW w:w="0"/></w:tblPr><w:tr><w:tc><w:p><w:r><w:t>Machine</w:t></w:r></w:p></w:tc><w:tc>` + p("", "Price") + `</w:tc></w:tr><w:tr><w:tc>` + p("", "Lift") + p("", "45 ft") + `</w:tc><w:tc>` + p("", "a|b") + `</w:tc></w:tr></w:tbl>` +
		`<w:p><w:r><mc:AlternateContent><mc:Choice Requires="wps"><w:drawing><wp:docPr id="1" name="Box" descr="The lift in a yard"/><w:txbxContent>` + p("", "In a box") + `</w:txbxContent></w:drawing></mc:Choice><mc:Fallback><w:pict><w:txbxContent>` + p("", "In a box") + `</w:txbxContent></w:pict></mc:Fallback></mc:AlternateContent></w:r></w:p>` +
		`<w:p><w:r><w:t>Alex Smith</w:t><w:br/><w:t>12 Main Street</w:t></w:r></w:p>` +
		`<w:p><w:r><w:fldChar w:fldCharType="begin"/><w:instrText>PAGE</w:instrText><w:t>7</w:t></w:r></w:p>`
	return zipOf(t, map[string]string{
		"[Content_Types].xml": `<Types/>`,
		"_rels/.rels":         `<Relationships><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document ` + wNS + `><w:body>` + body + `<w:sectPr/></w:body></w:document>`,
		"word/_rels/document.xml.rels": `<Relationships><Relationship Id="rId1" Type="http://x/styles" Target="styles.xml"/><Relationship Id="rId2" Type="http://x/numbering" Target="/word/numbering.xml"/>` +
			`<Relationship Id="rId3" Type="http://x/footnotes" Target="footnotes.xml"/><Relationship Id="rId4" Type="http://x/comments" Target="comments.xml"/><Relationship Id="rId5" Type="http://x/header" Target="header1.xml"/>` +
			`<Relationship Id="rId9" Type="http://x/hyperlink" Target="https://example.com/rules" TargetMode="External"/></Relationships>`,
		"word/styles.xml": `<w:styles ` + wNS + `><w:style w:type="paragraph" w:styleId="berschrift1"><w:name w:val="heading 1"/></w:style><w:style w:type="paragraph" w:styleId="Titel"><w:name w:val="Title"/></w:style></w:styles>`,
		"word/numbering.xml": `<w:numbering ` + wNS + `><w:abstractNum w:abstractNumId="7"><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="bullet"/></w:lvl><w:lvl w:ilvl="1"><w:numFmt w:val="bullet"/></w:lvl></w:abstractNum>` +
			`<w:abstractNum w:abstractNumId="8"><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/></w:lvl></w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="7"/></w:num><w:num w:numId="2"><w:abstractNumId w:val="8"/></w:num></w:numbering>`,
		"word/footnotes.xml": `<w:footnotes ` + wNS + `><w:footnote w:type="separator" w:id="0">` + p("", "----") + `</w:footnote><w:footnote w:id="2">` + p("", "Unless renewed.") + `</w:footnote></w:footnotes>`,
		"word/comments.xml":  `<w:comments ` + wNS + `><w:comment w:id="0" w:author="Sam">` + p("", "Too cheap?") + `</w:comment></w:comments>`,
		"word/header1.xml":   `<w:hdr ` + wNS + `>` + p("", "Acme Rentals") + `</w:hdr>`,
	})
}

func TestAWordFilesWords(t *testing.T) {
	d := wordsAre(t, "offer.docx", wordFile(t), "a Word file's words",
		"# Rental offer", "# Terms", "The rent is 900 & due on the 1st.", "It ends in May[note 2].", "See [the rules](https://example.com/rules).",
		"- First", "  - inside", "- Second", "1. One", "2. Two",
		"| Machine | Price |", `| Lift 45 ft | a\|b |`,
		"In a box", "[picture: The lift in a yard]", "Alex Smith", "12 Main Street", "7",
		"--- footnotes ---", "2: Unless renewed.", "--- comments ---", "Sam: Too cheap?", "--- at the top and the foot of its pages ---", "Acme Rentals")
	if d.at(3) != "" || d.at(18) != "footnotes" || d.at(20) != "comments" {
		t.Fatalf("its parts: %q %q %q", d.at(3), d.at(18), d.at(20))
	}
}

// sheetFile is a workbook of sheets, each its sheetData.
func sheetFile(t *testing.T, book string, parts map[string]string) []byte {
	files := map[string]string{
		"_rels/.rels":     `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml": `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` + book + `</workbook>`,
	}
	for k, v := range parts {
		files[k] = v
	}
	return zipOf(t, files)
}

func TestAnExcelFilesRows(t *testing.T) {
	book := `<sheets><sheet name="Sales" sheetId="1" r:id="rId3"/><sheet name="Old, notes" sheetId="2" state="hidden" r:id="rId4"/><sheet name="Nothing" sheetId="3" r:id="rId5"/></sheets>`
	parts := map[string]string{
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId3" Type="http://x/worksheet" Target="worksheets/sheet7.xml"/><Relationship Id="rId4" Type="http://x/worksheet" Target="/xl/worksheets/sheet1.xml"/>` +
			`<Relationship Id="rId5" Type="http://x/worksheet" Target="worksheets/sheet2.xml"/><Relationship Id="rId8" Type="http://x/sharedStrings" Target="sharedStrings.xml"/><Relationship Id="rId9" Type="http://x/styles" Target="styles.xml"/></Relationships>`,
		"xl/sharedStrings.xml": `<sst><si><t>Month</t></si><si><r><t>Sol</t></r><r><t>d</t></r><rPh><t>no</t></rPh></si><si><t>a, "b"</t></si><si><t xml:space="preserve">two
lines_x000D_</t></si></sst>`,
		"xl/styles.xml": `<styleSheet><numFmts><numFmt numFmtId="164" formatCode="[$-409]d\-mmm\-yy;@"/><numFmt numFmtId="165" formatCode="#,##0.00&quot; days&quot;"/><numFmt numFmtId="166" formatCode="[h]:mm"/></numFmts>` +
			`<cellStyleXfs><xf numFmtId="14"/></cellStyleXfs><cellXfs><xf numFmtId="0"/><xf numFmtId="14"/><xf numFmtId="10"/><xf numFmtId="164"/><xf numFmtId="165"/><xf numFmtId="166"/><xf numFmtId="22"/><xf numFmtId="20"/></cellXfs></styleSheet>`,
		"xl/worksheets/sheet7.xml": `<worksheet><sheetData>` +
			`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="D1" t="inlineStr"><is><t>Note</t></is></c></row>` +
			`<row r="2"><c r="A2" s="1"><v>46378</v></c><c r="B2"><v>0.30000000000000004</v></c><c r="C2" s="2"><v>0.125</v></c><c r="D2" t="s"><v>2</v></c></row>` +
			`<row r="3"><c r="A3" s="3"><v>59</v></c><c r="B3" t="b"><v>1</v></c><c r="C3" t="e"><v>#DIV/0!</v></c><c r="D3" t="s"><v>3</v></c></row>` +
			`<row r="6"><c r="A6" s="6"><v>46378.604166666664</v></c><c r="B6" s="4"><v>1234.5</v></c><c r="C6" s="5"><v>1.5104166666666667</v></c><c r="D6" s="7"><v>0.5</v></c></row>` +
			`<row r="7"><c r="B7"><f>SUM(B2:B6)</f><v>1234.8</v></c><c r="C7"><f t="shared" si="0"/><v>2</v></c><c r="D7"><f>B7*2</f></c><c r="XFD7"><v>5</v></c></row>` +
			`</sheetData><hyperlinks><hyperlink ref="A1"/></hyperlinks></worksheet>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row><c><v>1</v></c><c><v>1e21</v></c></row></sheetData></worksheet>`,
		"xl/worksheets/sheet2.xml": `<worksheet><sheetData/></worksheet>`,
	}
	want := []string{
		"--- sheet 1 of 3: Sales, 7 rows, columns A to XFD ---",
		"Month,Sold,,Note", `2026-12-22,0.3,12.5%,"a, ""b"""`, "1900-02-28,TRUE,#DIV/0!,two lines", "[rows 4 to 5 are empty]",
		"2026-12-22 14:30,1234.5,36:15,12:00", ",1234.8,2,=B7*2 XFD7=5",
		"[3 formulas: B7 =SUM(B2:B6), D7 =B7*2 and 1 more. 1 of them have no result in the file, so they stand above as they are]",
		"--- sheet 2 of 3: Old, notes (hidden), 1 row, columns A to B ---", "1,1e+21",
		"--- sheet 3 of 3: Nothing, empty ---"}
	d := wordsAre(t, "sales.xlsx", sheetFile(t, book, parts), "an Excel file of 3 sheets, each row a line of CSV", want...)
	if d.at(2) != "sheet Sales" || d.at(9) != "sheet Old, notes" {
		t.Fatalf("which sheet a line is on: %q %q", d.at(2), d.at(9))
	}
	// A workbook that counts its days from 1904, as old Macs' did.
	d, err := docOf(t, "mac.xlsx", sheetFile(t, `<workbookPr date1904="1"/>`+book, parts))
	if err != nil || !strings.HasPrefix(d.lines[2], "2030-12-23,") {
		t.Fatalf("days from 1904: %v %q", err, d.lines[2])
	}
}

func TestHowANumberShows(t *testing.T) {
	for code, want := range map[string]cellKind{
		"General": cellPlain, "0.00": cellPlain, "#,##0.00": cellPlain, `"$"#,##0`: cellPlain, "0.00E+00": cellPlain, `0" days"`: cellPlain, `0\d`: cellPlain, "@": cellPlain,
		"yyyy-mm-dd": cellDate, "m/d/yy": cellDate, "mmmm": cellDate, "[$-F800]dddd, mmmm dd, yyyy": cellDate, "[Red]d.m.yy;@": cellDate,
		"h:mm": cellTime, "h:mm AM/PM": cellTime, "mm:ss": cellTime, "yyyy-mm-dd hh:mm": cellBoth, "[h]:mm:ss": cellElapsed, "[mm]:ss": cellElapsed, "0%": cellPercent, `0.0 %`: cellPercent,
	} {
		if got := formatOf(code).kind; got != want {
			t.Errorf("%q reads as %d, not %d", code, got, want)
		}
	}
	for _, c := range []struct {
		v    string
		kind cellKind
		want string
	}{{"61", cellDate, "1900-03-01"}, {"1", cellDate, "1900-01-01"}, {"2958465", cellDate, "9999-12-31"}, {"-5", cellDate, "-5"}, {"3000000", cellDate, "3000000"},
		{"0.999999999", cellTime, "00:00"}, {"45000.75", cellTime, "2023-03-15 18:00"}, {"1234567890123", cellPlain, "1234567890123"}, {"0.1", cellPercent, "10%"}, {"1.005", cellPercent, "100.5%"},
		{"text", cellPlain, "text"}, {"NaN", cellPlain, "NaN"}, {"100000000000000000000", cellPlain, "1e+20"}} {
		if got := numberText(c.v, cellFormat{c.kind}, false); got != c.want {
			t.Errorf("%s as %d is %q, not %q", c.v, c.kind, got, c.want)
		}
	}
	for ref, want := range map[string][2]int{"A1": {1, 0}, "Z9": {9, 25}, "AA10": {10, 26}, "XFD1048576": {1048576, 16383}, "7": {0, -1}, "A": {0, -1}, "A0": {0, -1}, "ABCDE1": {0, -1}} {
		if r, c := cellPlace(ref); r != want[0] || c != want[1] {
			t.Errorf("%s is %d, %d, not %v", ref, r, c, want)
		}
	}
	for c, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 701: "ZZ", 702: "AAA", 16383: "XFD"} {
		if got := colName(c); got != want {
			t.Errorf("column %d is %s, not %s", c, got, want)
		}
	}
}

const aNS = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`

func slideFile(t *testing.T) []byte {
	box := func(kind, paras string) string {
		return `<p:sp><p:nvSpPr><p:cNvPr id="2" name="x"/><p:nvPr>` + kind + `</p:nvPr></p:nvSpPr><p:txBody><a:bodyPr/>` + paras + `</p:txBody></p:sp>`
	}
	para := func(level, words string) string {
		return `<a:p><a:pPr lvl="` + level + `"/><a:r><a:t>` + words + `</a:t></a:r></a:p>`
	}
	return zipOf(t, map[string]string{
		"_rels/.rels":                      `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
		"ppt/presentation.xml":             `<p:presentation ` + aNS + `><p:sldIdLst><p:sldId id="256" r:id="rId5"/><p:sldId id="300" r:id="rId2"/></p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels":  `<Relationships><Relationship Id="rId2" Type="http://x/slide" Target="slides/slide1.xml"/><Relationship Id="rId5" Type="http://x/slide" Target="slides/slide9.xml"/></Relationships>`,
		"ppt/slides/_rels/slide9.xml.rels": `<Relationships><Relationship Id="rId1" Type="http://x/notesSlide" Target="../notesSlides/notesSlide1.xml"/></Relationships>`,
		"ppt/slides/slide9.xml": `<p:sld ` + aNS + `><p:cSld><p:spTree>` + box(`<p:ph idx="1"/>`, para("0", "Lifts")+para("1", "45 &amp; 60 ft")) + box(`<p:ph type="title"/>`, para("0", "What we")+para("0", "rent")) +
			box(`<p:ph type="sldNum"/>`, `<a:p><a:fld type="slidenum"><a:t>1</a:t></a:fld></a:p>`) + `<p:pic><p:nvPicPr><p:cNvPr id="4" name="Picture" descr="A lift"/></p:nvPicPr></p:pic></p:spTree></p:cSld></p:sld>`,
		"ppt/slides/slide1.xml": `<p:sld show="0" ` + aNS + `><p:cSld><p:spTree>` + box("", para("0", "Just a box")) +
			`<p:graphicFrame><a:graphic><a:graphicData><a:tbl><a:tr><a:tc><a:txBody>` + para("0", "Month") + `</a:txBody></a:tc><a:tc><a:txBody>` + para("0", "Sold") + `</a:txBody></a:tc></a:tr></a:tbl></a:graphicData></a:graphic></p:graphicFrame></p:spTree></p:cSld></p:sld>`,
		"ppt/notesSlides/notesSlide1.xml": `<p:notes ` + aNS + `><p:cSld><p:spTree>` + box(`<p:ph type="body"/>`, para("0", "Say hello.")) + box(`<p:ph type="sldNum"/>`, para("0", "1")) + `</p:spTree></p:cSld></p:notes>`,
	})
}

func TestAPowerPointsWords(t *testing.T) {
	d := wordsAre(t, "deck.pptx", slideFile(t), "a PowerPoint of 2 slides",
		"--- slide 1 of 2 ---", "# What we rent", "- Lifts", "  - 45 & 60 ft", "[picture: A lift]", "Notes: Say hello.",
		"--- slide 2 of 2 (hidden) ---", "Just a box", "| Month | Sold |")
	if d.at(2) != "slide 1" || d.at(7) != "slide 2" {
		t.Fatalf("which slide a line is on: %q %q", d.at(2), d.at(7))
	}
}

// What's written in SmartArt, and a chart's title, are in a part of their own.
func TestDrawingsSayWhatsWrittenInThem(t *testing.T) {
	onlyGo(t)
	point := func(kind, words string) string {
		return `<dgm:pt modelId="1"` + kind + `><dgm:t><a:p><a:r><a:t>` + words + `</a:t></a:r></a:p></dgm:t></dgm:pt>`
	}
	art := `<dgm:dataModel><dgm:ptLst>` + point(` type="doc"`, "no") + point("", "Survey the site") + point(` type="sibTrans"`, "no") + point(` type="node"`, "Dig </a:t></a:r><a:r><a:t>it") + point("", "") + `</dgm:ptLst></dgm:dataModel>`
	chart := `<c:chartSpace><c:chart><c:title><c:tx><c:rich><a:p><a:r><a:t>Sales by month</a:t></a:r></a:p></c:rich></c:tx></c:title><c:plotArea><c:valAx><c:title><a:p><a:t>$</a:t></a:p></c:title></c:valAx></c:plotArea></c:chart></c:chartSpace>`
	frame := func(what string) string {
		return `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="4" name="x"/></p:nvGraphicFramePr><a:graphic><a:graphicData>` + what + `</a:graphicData></a:graphic></p:graphicFrame>`
	}
	linesAre(t, "slides", "deck.pptx", zipOf(t, map[string]string{
		"_rels/.rels":                      `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
		"ppt/presentation.xml":             `<p:presentation ` + aNS + `><p:sldIdLst><p:sldId id="256" r:id="rId5"/></p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels":  `<Relationships><Relationship Id="rId5" Type="http://x/slide" Target="slides/slide1.xml"/></Relationships>`,
		"ppt/slides/_rels/slide1.xml.rels": `<Relationships><Relationship Id="rId2" Type="http://x/diagramData" Target="../diagrams/data1.xml"/><Relationship Id="rId3" Type="http://x/chart" Target="../charts/chart1.xml"/><Relationship Id="rId4" Type="http://x/chart" Target="../charts/chart2.xml"/></Relationships>`,
		"ppt/slides/slide1.xml":            `<p:sld ` + aNS + `><p:cSld><p:spTree>` + frame(`<dgm:relIds r:dm="rId2" r:lo="rId9"/>`) + frame(`<c:chart r:id="rId3"/>`) + frame(`<c:chart r:id="rId4"/>`) + frame(`<c:chart r:id="gone"/>`) + `</p:spTree></p:cSld></p:sld>`,
		"ppt/diagrams/data1.xml":           art, "ppt/charts/chart1.xml": chart, "ppt/charts/chart2.xml": `<c:chartSpace/>`}),
		"--- slide 1 of 1 ---", "[drawing: Survey the site; Dig it]", "[chart: Sales by month]", "[a chart]")
	inline := func(alt, what string) string {
		return `<w:p><w:r><w:t>See </w:t><w:drawing><wp:inline><wp:docPr descr="` + alt + `"/>` + what + `</wp:inline></w:drawing></w:r></w:p>`
	}
	word := wordWith(t, inline("", `<dgm:relIds r:dm="s1"/>`)+inline("", `<c:chart r:id="c1"/>`)+inline("Up all year", `<c:chart r:id="c1"/>`), "", "",
		`<Relationship Id="s1" Type="http://x/diagramData" Target="diagrams/data1.xml"/><Relationship Id="c1" Type="http://x/chart" Target="charts/chart1.xml"/>`,
		map[string]string{"word/diagrams/data1.xml": art, "word/charts/chart1.xml": chart})
	linesAre(t, "a Word file", "a.docx", word, "See [drawing: Survey the site; Dig it]", "See [chart: Sales by month]", "See [picture: Up all year]")
	b := newDeskBench(t)
	b.put(chatHome+"/a.docx", string(word))
	if got := string(b.made(`{"path": "a.docx", "save_as": "a.txt"}`, "a.txt")); got != "See [drawing: Survey the site; Dig it]\n\nSee [chart: Sales by month]\n\nSee [picture: Up all year]\n" {
		t.Errorf("made of it: %q", got)
	}
}

const odNS = `xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0" xmlns:presentation="urn:oasis:names:tc:opendocument:xmlns:presentation:1.0"`

func TestOpenDocumentFilesWords(t *testing.T) {
	odf := func(kind, body string) []byte {
		return zipOf(t, map[string]string{"mimetype": "application/vnd.oasis.opendocument." + kind,
			"content.xml": `<?xml version="1.0" encoding="UTF-8"?><office:document-content ` + odNS + `><office:automatic-styles><x>no</x></office:automatic-styles><office:body>` + body + `</office:body></office:document-content>`})
	}
	wordsAre(t, "a.odt", odf("text", `<office:text><text:tracked-changes><text:changed-region><text:p>gone</text:p></text:changed-region></text:tracked-changes>`+
		`<text:h text:outline-level="2">Terms</text:h><text:p>The<text:s text:c="2"/>rent<text:tab/>is<text:line-break/>900<text:note><text:note-citation>1</text:note-citation><text:note-body><text:p>a month</text:p></text:note-body></text:note>.</text:p>`+
		`<text:list><text:list-item><text:p>One</text:p><text:list><text:list-item><text:p>inside</text:p></text:list-item></text:list></text:list-item></text:list>`+
		`<table:table><table:table-row><table:table-cell><text:p>a</text:p><text:p>b</text:p></table:table-cell><table:table-cell/><table:table-cell><text:p>c</text:p></table:table-cell></table:table-row></table:table></office:text>`),
		"an OpenDocument text's words", "## Terms", "The  rent\tis", "900 [note: a month].", "- One", "  - inside", "| a b |  | c |")
	wordsAre(t, "a.ods", odf("spreadsheet", `<office:spreadsheet><table:table table:name="Sales"><table:table-row><table:table-cell office:value-type="string"><text:p>Month</text:p></table:table-cell><table:table-cell table:number-columns-repeated="2" office:value-type="float" office:value="3.50"><text:p>3,50 €</text:p></table:table-cell><table:table-cell table:number-columns-repeated="16000"/></table:table-row>`+
		`<table:table-row table:number-rows-repeated="2"><table:table-cell/></table:table-row><table:table-row><table:table-cell office:value-type="date" office:date-value="2026-12-22T00:00:00"><text:p>22.12.26</text:p></table:table-cell><table:table-cell table:formula="of:=SUM([.B1:.C1])" office:value-type="percentage" office:value="0.07"><text:p>7 %</text:p></table:table-cell><table:table-cell office:value-type="time" office:time-value="PT14H30M00S"/></table:table-row>`+
		`<table:table-row table:number-rows-repeated="1048000"><table:table-cell table:number-columns-repeated="16384"/></table:table-row></table:table></office:spreadsheet>`),
		"an OpenDocument sheet file of 1 sheet, each row a line of CSV", "--- sheet 1 of 1: Sales, 4 rows, columns A to C ---", "Month,3.5,3.5", "[rows 2 to 3 are empty]", "2026-12-22,7%,14:30", "[1 formula: B4 =SUM(B1:C1)]")
	wordsAre(t, "a.odp", odf("presentation", `<office:presentation><draw:page draw:name="page1"><draw:frame presentation:class="title"><draw:text-box><text:p>Lifts</text:p></draw:text-box></draw:frame>`+
		`<draw:frame><draw:text-box><text:list><text:list-item><text:p>45 ft</text:p></text:list-item></text:list></draw:text-box></draw:frame><presentation:notes><draw:frame><draw:text-box><text:p>Say hello.</text:p></draw:text-box></draw:frame></presentation:notes></draw:page></office:presentation>`),
		"an OpenDocument presentation of 1 slide", "--- slide 1 of 1 ---", "# Lifts", "- 45 ft", "Notes: Say hello.")
}

func TestABooksAndAnRTFsWords(t *testing.T) {
	wordsAre(t, "b.epub", zipOf(t, map[string]string{"mimetype": "application/epub+zip", "META-INF/container.xml": `<container><rootfiles><rootfile full-path="OEBPS/c.opf"/></rootfiles></container>`,
		"OEBPS/c.opf":          `<package><manifest><item id="b" href="two.xhtml" media-type="application/xhtml+xml"/><item id="a" href="part%20one.xhtml" media-type="application/xhtml+xml"/><item id="s" href="s.css" media-type="text/css"/></manifest><spine><itemref idref="a"/><itemref idref="b"/></spine></package>`,
		"OEBPS/part one.xhtml": `<html><head><style>p{}</style></head><body><h1>One</h1><p>It was &#8220;dark&#8221;.</p></body></html>`, "OEBPS/two.xhtml": `<html><head><title/></head><body><a id="x"/><p>Then <a href="one.xhtml">light</a>.</p><ul><li>1 onion</li><li>stock</li></ul><table><tr><th>What</th><th/></tr><tr><td>Salt</td><td>2 g</td></tr></table></body></html>`}),
		"a book (EPUB) of 2 parts", "--- part 1 of 2 ---", "# One", "It was “dark”.", "--- part 2 of 2 ---", "Then light.", "- 1 onion", "- stock", "| What |  |", "| Salt | 2 g |")
	wordsAre(t, "a.rtf", []byte(`{\rtf1\ansi\ansicpg1252\uc1{\fonttbl{\f0 Times;}}{\colortbl;\red0;}{\*\generator Word;}{\info{\title no}}{\header no}\pard\outlinelevel0 Terms\par`+"\n"+
		`\pard The \b rent\b0  is \'80900 \u8212 ?due\~soon \{1\}\line next\par{\pict\bin4 }}}}}\par{\listtext\'95\tab}\ls1 One\par{\field{\*\fldinst HYPERLINK "x"}{\fldrslt a link}}\par`+
		`\trowd\pard\intbl a\cell b\par c\cell\row\pard \u-10179 ?\u-8704 ?\par}`),
		"an RTF file's words", "# Terms", "The rent is €900 —due soon {1}", "next", "- One", "a link", "| a | b c |", "😀")
	wordsAre(t, "c.rtf", []byte(`{\rtf1\ansi\ansicpg1251 \'cf\'f0\'e8\'e2\'e5\'f2\par}`), "an RTF file's words", "Привет")
}

// oleOf is a file of the old Office's kind with some streams, the small ones where small ones go.
func oleOf(streams map[string][]byte) []byte {
	const free, end, fatSect = 0xFFFFFFFF, 0xFFFFFFFE, 0xFFFFFFFD
	var names []string
	for n := range streams {
		names = append(names, n)
	}
	slices.Sort(names)
	var sectors [][]byte // after the header
	var fat, miniFat []uint32
	put := func(b []byte) uint32 {
		if len(b) == 0 {
			return end
		}
		start := uint32(len(sectors))
		for i := 0; i < len(b); i += 512 {
			s := make([]byte, 512)
			copy(s, b[i:])
			sectors = append(sectors, s)
			fat = append(fat, uint32(len(sectors)))
		}
		fat[len(fat)-1] = end
		return start
	}
	var small []byte
	start := map[string]uint32{}
	for _, n := range names {
		b := streams[n]
		if len(b) >= 4096 {
			start[n] = put(b)
			continue
		}
		start[n] = uint32(len(small) / 64)
		for i := 0; i < len(b); i += 64 {
			s := make([]byte, 64)
			copy(s, b[i:])
			small = append(small, s...)
			miniFat = append(miniFat, uint32(len(small)/64))
		}
		if len(b) > 0 {
			miniFat[len(miniFat)-1] = end
		} else {
			start[n] = end
		}
	}
	entry := func(name string, kind byte, first uint32, size int) []byte {
		e := make([]byte, 128)
		u := utf16.Encode([]rune(name))
		for i, c := range u {
			binary.LittleEndian.PutUint16(e[i*2:], c)
		}
		binary.LittleEndian.PutUint16(e[64:], uint16(len(u)*2+2))
		e[66] = kind
		binary.LittleEndian.PutUint32(e[116:], first)
		binary.LittleEndian.PutUint32(e[120:], uint32(size))
		return e
	}
	dir := entry("Root Entry", 5, put(small), len(small))
	for _, n := range names {
		dir = append(dir, entry(n, 2, start[n], len(streams[n]))...)
	}
	dirAt := put(dir)
	var mf bytes.Buffer
	for len(miniFat)%128 != 0 {
		miniFat = append(miniFat, free)
	}
	binary.Write(&mf, binary.LittleEndian, miniFat)
	mfAt := put(mf.Bytes())
	fatAt := uint32(len(sectors))
	n := (len(sectors) + 1 + 127) / 128
	for (len(sectors)+n+127)/128 > n {
		n++
	}
	for range n {
		fat = append(fat, fatSect)
	}
	for len(fat)%128 != 0 {
		fat = append(fat, free)
	}
	h := make([]byte, 512)
	copy(h, oleMagic)
	binary.LittleEndian.PutUint16(h[26:], 3)
	binary.LittleEndian.PutUint16(h[28:], 0xFFFE)
	binary.LittleEndian.PutUint16(h[30:], 9)
	binary.LittleEndian.PutUint16(h[32:], 6)
	binary.LittleEndian.PutUint32(h[44:], uint32(n))
	binary.LittleEndian.PutUint32(h[48:], dirAt)
	binary.LittleEndian.PutUint32(h[56:], 4096)
	binary.LittleEndian.PutUint32(h[60:], mfAt)
	binary.LittleEndian.PutUint32(h[68:], end)
	for i := range 109 {
		v := uint32(free)
		if i < n {
			v = fatAt + uint32(i)
		}
		binary.LittleEndian.PutUint32(h[76+i*4:], v)
	}
	out := bytes.NewBuffer(h)
	for _, s := range sectors {
		out.Write(s)
	}
	binary.Write(out, binary.LittleEndian, fat)
	return out.Bytes()
}

func TestAnOldWordFilesWords(t *testing.T) {
	// Two pieces: one a byte a letter, one two.
	one, two := []byte("Terms\rThe rent is 900 \x13 HYPERLINK \"x\" \x14link\x15 \x96 now.\rc\x07d\x07e\x07\x07a\x07\x07b\x07\x07"), utf16.Encode([]rune("•\tПривет\rfoot"))
	doc := make([]byte, 0x400)
	binary.LittleEndian.PutUint16(doc[10:], 0x200)
	doc = append(doc, one...)
	for len(doc)%2 != 0 {
		doc = append(doc, 0)
	}
	at2 := len(doc)
	for _, u := range two {
		doc = binary.LittleEndian.AppendUint16(doc, u)
	}
	total := len(one) + len(two)
	binary.LittleEndian.PutUint32(doc[0x4C:], uint32(total-4)) // "foot" is a footnote's
	var plc []byte
	for _, cp := range []int{0, len(one), total} {
		plc = binary.LittleEndian.AppendUint32(plc, uint32(cp))
	}
	for _, fc := range []uint32{0x400*2 | 0x40000000, uint32(at2)} {
		plc = append(plc, 0, 0)
		plc = binary.LittleEndian.AppendUint32(plc, fc)
		plc = append(plc, 0, 0)
	}
	clx := append([]byte{1, 2, 0, 9, 9, 2}, binary.LittleEndian.AppendUint32(nil, uint32(len(plc)))...)
	table := append(make([]byte, 40), append(clx, plc...)...)
	binary.LittleEndian.PutUint32(doc[0x1A2:], 40)
	binary.LittleEndian.PutUint32(doc[0x1A6:], uint32(len(table)-40))
	wordsAre(t, "old.doc", oleOf(map[string][]byte{"WordDocument": doc, "1Table": table}), "an old Word file's words",
		"Terms", "The rent is 900 link – now.", "| c | d | e |", "| a |  | b |", "- Привет")
	doc[11] |= 1
	if _, err := docOf(t, "old.doc", oleOf(map[string][]byte{"WordDocument": doc, "1Table": table})); !errors.Is(err, errDocLocked) {
		t.Fatalf("a locked one: %v", err)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	// And one a real program wrote.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("The rent is 900.\nDue on the 1st — “soon”.\n"+strings.Repeat("A long line of words. ", 400)+"\nПривет\n"), 0o644)
	cmd := exec.Command("/usr/bin/textutil", "-convert", "doc", "-inputencoding", "UTF-8", "-output", "a.doc", "a.txt")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("textutil: %v %s", err, out)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "a.doc"))
	wordsAre(t, "a.doc", b, "an old Word file's words", "The rent is 900.", "Due on the 1st — “soon”.", strings.TrimSpace(strings.Repeat("A long line of words. ", 400)), "Привет")
}

func TestAnOldExcelFilesRows(t *testing.T) {
	var b []byte
	rec := func(kind uint16, parts ...any) {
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
		b = binary.LittleEndian.AppendUint16(b, kind)
		b = binary.LittleEndian.AppendUint16(b, uint16(len(p)))
		b = append(b, p...)
	}
	wide := func(s string) string {
		var out []byte
		for _, u := range utf16.Encode([]rune(s)) {
			out = binary.LittleEndian.AppendUint16(out, u)
		}
		return string(out)
	}
	rec(0x809, 0x600, 5, 0, 0)
	rec(0x41E, 164, 10, byte(0), "yyyy-mm-dd")
	rec(0xE0, 0, 0)
	rec(0xE0, 0, 164)
	rec(0xE0, 0, 9)
	at := len(b)
	rec(0x85, uint32(0), byte(0), byte(0), byte(5), byte(0), "Sales")
	rec(0x85, uint32(0), byte(1), byte(0), byte(3), byte(1), wide("Äрх"))
	// Shared words: a plain one, one with looks after it, and one cut in the middle, wide in its second half.
	rec(0xFC, uint32(3), uint32(3), 5, byte(0), "Month", 4, byte(8), 1, "Sold", uint32(7), 6, byte(0), "lon")
	rec(0x3C, byte(1), wide("ger"))
	rec(0x0A)
	first := len(b)
	rec(0x809, 0x600, 0x10, 0, 0)
	rec(0xFD, 0, 0, 0, uint32(0))
	rec(0xFD, 0, 1, 0, uint32(1))
	rec(0xFD, 0, 2, 0, uint32(2))
	rec(0x203, 1, 0, 1, float64(46378))
	rec(0x27E, 1, 1, 0, uint32(1250<<2|2|1)) // 12.5
	rec(0xBD, 1, 2, 2, uint32(math.Float64bits(0.5)>>32), 0, uint32(7<<2|2), 3)
	rec(0x06, 3, 0, 0, byte(0), byte(0), byte(0), byte(0), byte(0), byte(0), 0xFFFF, 0, uint32(0), 0)
	rec(0x207, 3, byte(0), "yes")
	rec(0x06, 3, 1, 0, float64(3.5), 0, uint32(0), 0)
	rec(0x205, 3, 2, 0, byte(1), byte(0))
	rec(0x0A)
	second := len(b)
	rec(0x809, 0x600, 0x10, 0, 0)
	rec(0x204, 0, 0, 0, 2, byte(0), "ok")
	rec(0x0A)
	binary.LittleEndian.PutUint32(b[at+4:], uint32(first))
	binary.LittleEndian.PutUint32(b[at+4+8+5+4:], uint32(second))
	wordsAre(t, "old.xls", oleOf(map[string][]byte{"Workbook": b}), "an old Excel file of 2 sheets, each row a line of CSV",
		"--- sheet 1 of 2: Sales, 4 rows, columns A to D ---", "Month,Sold,longer", "2026-12-22,12.5,50%,7", "[row 3 is empty]", "yes,3.5,TRUE", "[2 formulas: ]",
		"--- sheet 2 of 2: Äрх (hidden), 1 row ---", "ok")
}

func TestWhatsInAZip(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		dos  bool
	}{{"photos/", false}, {"photos/a.jpg", false}, {"photos/new/b.jpg", false}, {"__MACOSX/photos/._a.jpg", false}, {"photos/.DS_Store", false}, {"photos/._.DS_Store", false}, {"M\x81nchen.txt", true}} {
		h := &zip.FileHeader{Name: f.name, NonUTF8: f.dos, Method: zip.Deflate, Modified: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(f.name, "/") {
			io.WriteString(w, strings.Repeat("x", 3000))
		}
	}
	z.Close()
	wordsAre(t, "p.zip", buf.Bytes(), "a zip of 3 files in 2 folders, 9 KB unpacked", "- photos/a.jpg: 3 KB, Dec 3, 2026", "- photos/new/b.jpg: 3 KB, Dec 3, 2026", "- München.txt: 3 KB, Dec 3, 2026")
}

// A long table is an ordinary file, though its sheet unpacks to far more than any other document's part.
func TestALongTableIsRead(t *testing.T) {
	onlyGo(t)
	rows := strings.Repeat(strings.Repeat(" ", 1<<20)+`<row/>`, docPartMax>>20+4)
	linesAre(t, "a long sheet", "long.xlsx", oneSheet(t, rows+`<row><c><v>7</v></c></row>`, `</sst>`, ""), "--- sheet 1 of 1: A, 69 rows ---", "[rows 1 to 68 are empty]", "7")
}

// A document that's locked, broken, or packed to unpack without end says so, quickly.
func TestDocumentsThatCantBeRead(t *testing.T) {
	bomb := func(part string, mb int) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		w, _ := z.Create(part)
		zeros := make([]byte, 1<<20)
		for range mb {
			w.Write(zeros)
		}
		z.Close()
		return b.Bytes()
	}
	lies := func() []byte { // says it's small, and isn't
		b := bomb("word/document.xml", docPartMax>>20+20)
		i := bytes.LastIndex(b, []byte("PK\x01\x02"))
		binary.LittleEndian.PutUint32(b[i+24:], 100)
		return b
	}
	locked := zipOf(t, map[string]string{"word/document.xml": "x"})
	locked[6] |= 1
	locked[bytes.Index(locked, []byte("PK\x01\x02"))+8] |= 1
	hugeList := zipOf(t, map[string]string{"a.txt": "x"})
	binary.LittleEndian.PutUint32(hugeList[bytes.LastIndex(hugeList, []byte("PK\x05\x06"))+12:], 0x7FFFFFFF)
	for name, c := range map[string]struct {
		data []byte
		tell string
	}{
		"bomb.docx":    {bomb("word/document.xml", docPartMax>>20+20), "can't be read: it's too big to read here"},
		"bomb.xlsx":    {bomb("xl/workbook.xml", docPartMax>>20+20), "too big to read here"},
		"sheet.xlsx":   {sheetFile(t, `<sheets><sheet name="A" sheetId="1" r:id="rId1"/></sheets>`, map[string]string{"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Type="http://x/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`, "xl/worksheets/sheet1.xml": strings.Repeat(" ", docUnpackMax+1)}), "too big to read here"},
		"lies.docx":    {lies(), "can't be read: it's"},
		"list.zip":     {hugeList, "too big to read here"},
		"cut.docx":     {wordFile(t)[:900], "can't be read: it's damaged, or not whole"},
		"locked.docx":  {locked, "is locked with a password, so what's in it can't be read here. The person can save a copy without the password."},
		"new.xlsx":     {oleOf(map[string][]byte{"EncryptedPackage": make([]byte, 5000), "EncryptionInfo": []byte("x")}), "is locked with a password"},
		"old.ppt":      {oleOf(map[string][]byte{"PowerPoint Document": []byte("x")}), "is an old PowerPoint file (.ppt), which Chimera doesn't read, so its words can't be read here. The person can save it as .pptx."},
		"sheet.xlsb":   {zipOf(t, map[string]string{"_rels/.rels": `<Relationships><Relationship Id="a" Type="x/officeDocument" Target="xl/workbook.bin"/></Relationships>`, "xl/workbook.bin": "x"}), "The person can save it as .xlsx."},
		"a.numbers":    {zipOf(t, map[string]string{"Index/Document.iwa": "x"}), "is a Numbers file, which only Numbers reads, so its words can't be read here. The person can save it from there for others: File, Export To, Excel or CSV."},
		"empty.odt":    {zipOf(t, map[string]string{"mimetype": "application/vnd.oasis.opendocument.text"}), "it's damaged"},
		"no-sheet.ods": {zipOf(t, map[string]string{"mimetype": "application/vnd.oasis.opendocument.spreadsheet", "content.xml": "<a/>"}), "it's damaged"},
	} {
		t0 := time.Now()
		_, err := docOf(t, name, c.data)
		if err == nil {
			t.Errorf("%s was read", name)
			continue
		}
		tell, shown := documentCant(name, err)
		if !strings.Contains(tell, c.tell) || strings.Contains(tell, "zip:") || !strings.HasPrefix(shown, "Couldn't read `"+name+"`") {
			t.Errorf("%s: %q, wanted %q (%s)", name, tell, c.tell, shown)
		}
		if d := time.Since(t0); d > 5*time.Second {
			t.Errorf("%s took %v", name, d)
		}
	}
}

// Files that are a little off, in a thousand ways, are read or refused, and never stop Chimera.
func TestBrokenDocumentsNeverStopChimera(t *testing.T) {
	samples := map[string][]byte{"a.docx": wordFile(t), "a.pptx": slideFile(t),
		"a.xls": oleOf(map[string][]byte{"Workbook": append([]byte{9, 8, 8, 0, 0, 6, 5, 0, 0, 0, 0, 0}, bytes.Repeat([]byte{0xFC, 0, 9, 0, 1, 2, 3, 0x85, 0}, 80)...)}),
		"a.doc": oleOf(map[string][]byte{"WordDocument": make([]byte, 3000), "0Table": make([]byte, 100)}),
		"a.rtf": []byte(`{\rtf1{\fonttbl{\f0 x;}}\u-10179?\'4 \bin99999999 {\*\x}}}}\cell\row\par`)}
	rnd := rand.New(rand.NewSource(7))
	until := time.Now().Add(6 * time.Second)
	dir := t.TempDir()
	for i := 0; i < 1500 && time.Now().Before(until); i++ {
		for name, b := range samples {
			b = slices.Clone(b)
			for range 1 + rnd.Intn(12) {
				b[8+rnd.Intn(len(b)-8)] = byte(rnd.Intn(256))
			}
			if rnd.Intn(5) == 0 {
				b = b[:8+rnd.Intn(len(b)-8)]
			}
			p := filepath.Join(dir, name)
			os.WriteFile(p, b, 0o644)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			t0 := time.Now()
			_, err := readDocument(ctx, p, b[:min(len(b), 8<<10)], true)
			cancel()
			if d := time.Since(t0); d > 3*time.Second {
				t.Fatalf("%s took %v (%v)", name, d, err)
			}
		}
	}
	for name, b := range samples { // and random bytes after each kind's first ones
		for range 50 {
			x := make([]byte, 6000)
			rnd.Read(x)
			copy(x, b[:min(len(b), 30+rnd.Intn(500))])
			p := filepath.Join(dir, name)
			os.WriteFile(p, x, 0o644)
			_, _ = readDocument(context.Background(), p, x, true)
		}
	}
}

func TestReadFileReadsDocuments(t *testing.T) {
	b := newDeskBench(t)
	b.put("Documents/Chimera/My chat/offer.docx", string(wordFile(t)))
	b.put("Documents/Chimera/My chat/deck.pptx", string(slideFile(t)))
	b.put("Documents/Chimera/My chat/photos.zip", string(zipOf(t, map[string]string{"a.txt": "x"})))
	b.put("Documents/Chimera/My chat/broken.xlsx", "PK\x03\x04not a zip")
	b.put("Documents/Chimera/My chat/really.xls", "Month,Sold\nJan,3\n") // what some shops call an Excel file
	res, shown, bad, _ := b.call("read_file", `{"path": "offer.docx"}`)
	if bad || !strings.HasPrefix(res, "`offer.docx` (a Word file's words, 23 lines, all of it):\n# Rental offer\n# Terms\n") || shown != "Read `offer.docx` (23 lines)" {
		t.Fatalf("a Word file: %q (%s)", res, shown)
	}
	res, _, _, _ = b.call("read_file", `{"path": "deck.pptx", "start_line": 3, "max_lines": 2}`)
	if res != "`deck.pptx` (a PowerPoint of 2 slides, 9 lines), lines 3 to 4:\n- Lifts\n  - 45 & 60 ft\n[Chimera: 5 lines more after these; read on with start_line 5.]" {
		t.Fatalf("a stretch of a PowerPoint: %q", res)
	}
	if res, shown, bad, _ := b.call("read_file", `{"path": "broken.xlsx"}`); !bad || res != "`broken.xlsx` can't be read: it's damaged, or not whole." || shown != "Couldn't read `broken.xlsx`: it's damaged" {
		t.Fatalf("a broken one: %q (%s)", res, shown)
	}
	if res, _, bad, _ := b.call("read_file", `{"path": "really.xls"}`); bad || !strings.Contains(res, "Jan,3") {
		t.Fatalf("a CSV called .xls: %q", res)
	}
	res, _, _, _ = b.call("list_files", `{}`)
	for _, want := range []string{"- `offer.docx`: document, Word", "read_file gives its words", "- `deck.pptx`: document, PowerPoint", "read_file gives its words, slide by slide", "- `photos.zip`: archive, ZIP", "1 file inside: read_file lists them"} {
		if !strings.Contains(res, want) {
			t.Errorf("the listing lacks %q:\n%s", want, res)
		}
	}
	if strings.Contains(res, "aren't read here") || strings.Contains(res, "attach the folder") {
		t.Errorf("a listing sends the model to the person:\n%s", res)
	}
	// Reading a document whole doesn't let a write over it go by: it's more than its words.
	if res, _, bad, _ := b.call("write_file", `{"path": "offer.docx", "content": "x"}`); !bad {
		t.Fatalf("written over: %q", res)
	}
}

func TestSearchLooksInDocumentsAndNames(t *testing.T) {
	b := newDeskBench(t)
	at := "Documents/Chimera/My chat/"
	b.put(at+"offer.docx", string(wordFile(t)))
	b.put(at+"deck.pptx", string(slideFile(t)))
	b.put(at+"papers/Lift manual.txt", "nothing\n")
	b.put(at+"papers/locked.docx", string(oleOf(map[string][]byte{"EncryptedPackage": []byte("x")})))
	res, shown, bad, _ := b.call("search_files", `{"text": "lift"}`)
	want := "4 matches for \"lift\" in 2 files:\ndeck.pptx:3 (slide 1): - Lifts\ndeck.pptx:5 (slide 1): [picture: A lift]\noffer.docx:12: | Lift 45 ft | a\\|b |\noffer.docx:14: [picture: The lift in a yard]\n" +
		"It's in names too: `papers/Lift manual.txt`.\n[Chimera: 1 document is locked with a password: `papers/locked.docx`.]"
	if bad || res != want || shown != `Searched for "lift": 4 matches in 2 files` {
		t.Fatalf("%q (%s)\nwanted\n%q", res, shown, want)
	}
	res, shown, _, _ = b.call("search_files", `{"text": "manual lift"}`)
	if !strings.HasPrefix(res, "No line in this chat's folder has \"manual lift\" (2 text files and 2 documents searched). But it's in names: `papers/Lift manual.txt`.") || !strings.HasSuffix(shown, "1 name has it") {
		t.Fatalf("only in a name: %q (%s)", res, shown)
	}
	// The same words from a chat of an older set, as it always was.
	old := &toolSet{app: b.a, engine: "Fake Flash", folder: b.folder, set: toolSetSite}
	if res, _, _ := toolCall(t, old, "search_files", `{"text": "lift"}`); !strings.HasPrefix(res, "No line in this chat's folder has \"lift\" (2 text files searched).") || strings.Contains(res, "names") {
		t.Fatalf("an older chat: %q", res)
	}
	// Read once, kept a while, and read again when it changes.
	b.put(at+"offer.docx", string(zipOf(t, map[string]string{"word/document.xml": `<w:p><w:r><w:t>No lift, a forklift</w:t></w:r></w:p>`})))
	if res, _, _, _ := b.call("search_files", `{"text": "forklift"}`); !strings.Contains(res, "offer.docx:1: No lift, a forklift") {
		t.Fatalf("a document that changed: %q", res)
	}
}

func TestSearchLooksInPDFs(t *testing.T) {
	b := newDeskBench(t)
	pdfHelperIn(t, b.a.dataDir)
	at := "Documents/Chimera/My chat/"
	b.put(at+"lease.pdf", string(linesPDF([]string{"Lease of a lift"}, []string{"The rent is 900", "due on the 1st"})))
	b.put(at+"scan.pdf", string(linesPDF([]string{})))
	res, _, bad, _ := b.call("search_files", `{"text": "rent"}`)
	if bad || !strings.Contains(res, "1 match for \"rent\" in 1 file:\nlease.pdf:4 (page 2): The rent is 900") ||
		!strings.Contains(res, "1 PDF is only pictures of pages, so the search can't see the words: read_file reads it: `scan.pdf`.") {
		t.Fatalf("in a PDF: %q", res)
	}
	if res, _, _, _ := b.call("read_file", `{"path": "lease.pdf", "start_line": 4, "max_lines": 1}`); !strings.Contains(res, "lines 4 to 4:\nThe rent is 900\n") {
		t.Fatalf("a match's line isn't read_file's: %q", res)
	}
}

// The words kept for a while: as many as there's room for, the ones unused longest let go of first.
func TestDocumentsAreKeptAWhile(t *testing.T) {
	s := docShelf{most: 10_000, long: time.Hour}
	doc := func(n int) *docText { return &docText{lines: []string{strings.Repeat("x", n)}} }
	s.put("a", doc(3000), nil)
	s.put("b", doc(3000), nil)
	if _, _, ok := s.get("a"); !ok {
		t.Fatal("not kept")
	}
	s.put("c", doc(3000), nil) // over: b goes, unused longest
	_, _, a := s.get("a")
	_, _, bb := s.get("b")
	if !a || bb || s.size > s.most {
		t.Fatalf("a %v, b %v, %d", a, bb, s.size)
	}
	s.put("big", doc(9000), nil)
	if _, _, ok := s.get("big"); ok {
		t.Fatal("one bigger than half of the shelf was kept")
	}
	s.long = 0
	s.clean()
	if len(s.kept) != 0 || s.size != 0 || s.tidy != nil {
		t.Fatalf("%d kept, %d bytes after its time", len(s.kept), s.size)
	}
}

// An engine with tools is told, of a document attached for it, that read_file gives its words; one without hears
// what it always did.
func TestAttachedDocumentsAreSaidToBeReadable(t *testing.T) {
	dir := t.TempDir()
	book := madeOf(t, ".xlsx", "a,b\n1,2\n", "").data
	deck := madeOf(t, ".pptx", "# One\n", "").data
	os.WriteFile(filepath.Join(dir, "sales.xlsx"), book, 0o644)
	os.WriteFile(filepath.Join(dir, "deck.pptx"), deck, 0o644)
	files := []AttachedFile{{Path: "sales.xlsx", Bytes: int64(len(book))}, {Path: "deck.pptx", Bytes: int64(len(deck))}}
	_, note := describeAttachmentsWith(dir, files, 4000, noteExtras{Tools: true})
	if !strings.Contains(note, "read_file gives its rows") || !strings.Contains(note, "read_file gives its words, slide by slide") || strings.Contains(note, "aren't read here") {
		t.Errorf("with tools: %s", note)
	}
	if _, note = describeAttachmentsWith(dir, files, 4000, noteExtras{}); !strings.Contains(note, "aren't read here") || strings.Contains(note, "read_file") {
		t.Errorf("without: %s", note)
	}
}
