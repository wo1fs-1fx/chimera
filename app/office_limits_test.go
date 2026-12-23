package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Pages, documents and sheets come from anywhere: one made to keep Chimera busy for hours, or to fill the memory,
// takes no longer than an honest one of its size.
func TestNothingRunsAway(t *testing.T) {
	few := func(s string, size int) string { return strings.Repeat(s, size/len(s)) }
	const mb = 1 << 20
	md := func(s string) { parseMarkdown(s) }
	page := func(s string) { wordsOfPage(s) }
	for _, c := range []struct {
		what string
		do   func(string)
		in   string
	}{
		{"tags never ended", md, few("<b", 4*mb)},
		{"comments never ended", md, few("<!--a", 4*mb)},
		{"links never ended", md, few("[a](", mb) + ")"},
		{"pictures never ended", md, few("![a](data:", 8*mb)},
		{"stars with no partner", md, few("a* ", mb)},
		{"signs with nothing to them", md, few(" ~~ a", 4*mb)},
		{"signs that aren't tags", page, few("<a", 8*mb)},
		{"brackets, and a link", page, few("[", 3*mb) + " a](b"},
		{"a total under very many columns", func(s string) { tablesOff(s) }, few("a|", 200_000) + "\n" + few("-|", 200_000) + "\n" + few("1|\n", 900_000) + "Total|" + few("1|", 200_000)},
		{"code of nothing but its marks", page, "<code>" + few("`", 2*mb) + "</code>"},
	} {
		done := make(chan bool)
		go func() { c.do(c.in); close(done) }()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: still at it after 20 seconds", c.what)
		}
	}
}

func TestWhatAFileMayRepeat(t *testing.T) {
	made := func(ext, content string) (*madeDoc, error) {
		return (&docMaker{ctx: context.Background()}).makeDocument(ext, content)
	}
	// Lists in lists, thousands deep: each line stands no further in than the deepest there is.
	deep := strings.Repeat("<ul><li>a", 3000)
	if md := htmlMarkdown(deep + strings.Repeat("</ul>", 2995) + "<li>b" + strings.Repeat("</ul>", 5) + "<p>c"); len(md) > 3*len(deep) || !strings.Contains(md, "\n        - b\n") || !strings.HasSuffix(md, "\nc\n") {
		t.Fatalf("%d letters of %d: …%q", len(md), len(deep), md[max(len(md)-80, 0):])
	}
	// A page of nothing but tags is read only so far, and that's said.
	toks := htmlToksMax
	defer func() { htmlToksMax = toks }()
	htmlToksMax = 1000
	if md, all := pageMarkdown(strings.Repeat("a<br>", 490)); !all || len(md) < 900 {
		t.Fatalf("%v, %d letters", all, len(md))
	}
	if md, all := pageMarkdown(strings.Repeat("a<br>", 5000)); all || len(md) > 5000 {
		t.Fatalf("%v, %d letters", all, len(md))
	}
	b := newDeskBench(t)
	b.put(chatHome+"/tags.html", "<p>words</p>"+strings.Repeat("a<br>", 5000))
	if res, _, bad, _ := b.call("convert_file", `{"path": "tags.html", "save_as": "tags.docx"}`); !bad || !strings.Contains(res, "`tags.html` holds more than can be worked on here") {
		t.Fatalf("%s", res)
	}
	b.put("Documents/tags.html", "<p>"+strings.Repeat("words ", 200)+"</p>"+strings.Repeat("a <i class='b1 b2 b3 b4'></i><br>", 5000))
	if res, _, _, _ := b.call("read_file", `{"path": "~/Documents/tags.html"}`); strings.Contains(res, "a web page's words") || !strings.Contains(res, "<i class=") {
		t.Fatalf("%.300s", res)
	}
	htmlToksMax = toks
	// Links in links are only words past the fourth, and bold that never ends stops joining lines.
	if p := parseMarkdown(strings.Repeat("[", 6) + "a" + strings.Repeat("](x)", 6)); len(p) != 1 || plainRuns(p[0].runs) != "[[a](x)](x)" || p[0].runs[0].link != "x" {
		t.Fatalf("%+v", p)
	}
	open := parseMarkdown("**a\n" + strings.Repeat("b\n", 3000))
	brks := 0
	for _, r := range open[0].runs {
		if r.brk {
			brks++
		}
	}
	if len(open) != 1 || brks < 900 || brks > 1100 {
		t.Fatalf("%d line ends in %d runs", brks, len(open[0].runs))
	}
	// One very wide row, and very many short ones: those stay short.
	cols := 2000
	wide := strings.Repeat("a|", cols) + "\n" + strings.Repeat("-|", cols) + "\n" + strings.Repeat("b|c\n", cols)
	p := parseMarkdown(wide)
	if len(p) != 1 || len(p[0].rows) != cols+1 || len(p[0].rows[0]) != cols || len(p[0].rows[1]) != 2 {
		t.Fatalf("%d pieces", len(p))
	}
	if page, _, err := (&docMaker{ctx: context.Background()}).markdownPage(wide); err != nil || len(page) > 200_000 {
		t.Fatalf("a page of %d letters, %v", len(page), err)
	}
	row := "<tr>" + strings.Repeat("<td>a", cols) + "\n"
	if md := htmlMarkdown("<table>" + row + strings.Repeat("<tr><td>b<td>c", cols) + "</table>"); len(md) > 100_000 || !strings.HasSuffix(md, "\n| b | c |\n") {
		t.Fatalf("a page's table: %d letters", len(md))
	}
	if md := sheetsMarkdown([]madeSheet{{rows: append([][]madeCell{make([]madeCell, cols)}, make([][]madeCell, 0)...)}, {rows: csvRows(strings.Repeat("a,", cols) + "\n" + strings.Repeat("b,c\n", cols))}}, false); len(md) > 100_000 || !strings.HasSuffix(strings.TrimSpace(md), "\n| b | c |") {
		t.Fatalf("a sheet's: %d letters", len(md))
	}
	if short := parseMarkdown("a|b|c\n-|-|-\n1\\||2\n"); len(short[0].rows[1]) != 3 { // an ordinary table's rows are filled up
		t.Fatalf("%v", short[0].rows)
	}
	// A page is printed with so many bytes of pictures, however often each stands in it.
	was := pagePicsMax
	defer func() { pagePicsMax = was }()
	pagePicsMax = 250
	m := &docMaker{ctx: context.Background(), pics: map[string]*docPic{"a.png": {data: make([]byte, 100), ext: "png", w: 9, h: 9}}}
	if page, n, err := m.markdownPage(strings.Repeat("![A lift](a.png)\n\n", 3)); err != nil || n["picture"] != 2 || strings.Count(page, "<img ") != 2 || !strings.Contains(page, "<i>[A lift]</i>") || len(m.notes) != 1 {
		t.Fatalf("%d pictures, %q, %v", n["picture"], m.notes, err)
	}
	// And once a document's pictures are more than any made here holds, no more of them are read.
	pagePicsMax = 1
	m = &docMaker{ctx: context.Background(), near: t.TempDir()}
	words := ""
	for i := range 5 {
		if err := os.WriteFile(filepath.Join(m.near, fmt.Sprintf("%d.png", i)), pngOf(t, block(40+i, 30, orange, blue)), 0o600); err != nil {
			t.Fatal(err)
		}
		words += fmt.Sprintf("![A lift](%d.png)\n\n", i)
	}
	if _, err := m.makeDocument(".docx", words); err != nil || len(m.pics) != 1 {
		t.Fatalf("%d pictures were read, %v", len(m.pics), err)
	}
	pagePicsMax = was
	// Word calls a file with a wider table damaged.
	table := func(cols int) string {
		return strings.Repeat("a|", cols) + "\n" + strings.Repeat("-|", cols) + "\n1|2\n"
	}
	for _, c := range []struct {
		ext, in, says string
	}{
		{".docx", table(63), ""}, {".docx", table(64), "a table in it has 64 columns, and Word's go up to 63. An .xlsx takes it"},
		{".docx", "a|b\n-|-\n" + strings.Repeat("1|2\n", 32_767), "a table in it has 32,768 rows, and Word's go up to 32,767. An .xlsx takes it"},
		{".pptx", "# T\n\n" + table(76), "a table in it has 76 columns, and PowerPoint's go up to 75. An .xlsx takes it"},
		{".pptx", "# T\n\na|b\n-|-\n" + strings.Repeat("1|2\n", 10_001), "a table in it has 10,002 rows, and PowerPoint's go up to 10,000. An .xlsx takes it"},
		{".xlsx", table(300), ""},
	} {
		if _, err := made(c.ext, c.in); fmt.Sprint(err) != firstNonEmpty(c.says, "<nil>") {
			t.Errorf("%s: %v, not %q", c.ext, err, c.says)
		}
	}
	// Words joined to themselves row by row: Excel's error, not gigabytes.
	var joined strings.Builder
	joined.WriteString("Words\nabcdefghij\n")
	for i := 2; i < 12; i++ {
		fmt.Fprintf(&joined, "=A%d&A%d&A%d\n", i, i, i)
	}
	sheets, _ := sheetsIn(joined.String())
	workOut(sheets)
	for i, want := range map[int]string{8: "", 9: "#VALUE!", 11: "#VALUE!"} { // 10 letters, 7 times over: 21,870
		if x := sheets[0].rows[i][0].result; want == "" && len(x.text) != 21_870 || want != "" && (x.kind != 'e' || x.text != want) {
			t.Errorf("row %d comes to %c %.20q", i+1, x.kind, x.text)
		}
	}
	sheets, _ = sheetsIn("Words\n" + strings.Repeat("x", 30_000) + "\n=CONCAT(A2,A2)\n=CONCAT(A2:A2)\n=LEFT(A2,1E+300)\n=MID(A2,29999,1E+300)\n")
	workOut(sheets)
	if r := sheets[0].rows; r[2][0].result.text != "#VALUE!" || len(r[3][0].result.text) != 30_000 || len(r[4][0].result.text) != 30_000 || r[5][0].result.text != "xx" {
		t.Errorf("%.20q %d %d %q", r[2][0].result.text, len(r[3][0].result.text), len(r[4][0].result.text), r[5][0].result.text)
	}
	many, _ := sheetsIn("Words\n" + strings.Repeat("x", 30_000) + "\n" + strings.Repeat("=A$2\n", 1000))
	workOut(many)
	if a, z := many[0].rows[2][0].result, many[0].rows[1001][0].result; a.kind != 't' || z.kind != 0 { // the file keeps what each gives, up to 16 MB
		t.Errorf("the first comes to %c, the last to %c", a.kind, z.kind)
	}
}

func TestTheSameWordsInEveryCell(t *testing.T) {
	long := strings.Repeat("ab ", 100_000)
	parts := func(rows string) []byte {
		return sheetFile(t, `<sheets><sheet name="A" sheetId="1" r:id="rId3"/></sheets>`, map[string]string{
			"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId3" Type="http://x/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId8" Type="http://x/sharedStrings" Target="sharedStrings.xml"/></Relationships>`,
			"xl/sharedStrings.xml":       `<sst><si><t>` + long + `</t></si></sst>`, "xl/worksheets/sheet1.xml": `<worksheet><sheetData>` + rows + `</sheetData></worksheet>`})
	}
	cell := `<c t="s"><v>0</v></c>`
	d, err := docOf(t, "a.xlsx", parts(`<row>`+strings.Repeat(cell, 40)+`</row>`))
	if err != nil || len(d.lines) != 2 || len(d.lines[1]) > 2<<20 || !strings.HasSuffix(d.lines[1], " [the rest of this row is left out]") {
		t.Fatalf("a row of 40: %v, %d letters", err, len(d.lines[1]))
	}
	convert := func(name string, data []byte) ([]madeSheet, error) {
		full := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
		c := &converting{ctx: context.Background(), dir: t.TempDir(), ext: ".csv", src: []srcFile{{full: full, name: name, ext: extOf(name), kind: fileSheet}}}
		return c.sheets(0)
	}
	if s, err := convert("a.xlsx", parts(`<row>`+strings.Repeat(cell, 40)+`</row>`)); err != nil || len(s[0].rows[0]) != 40 {
		t.Fatalf("12 MB of words: %v", err)
	}
	if _, err := convert("a.xlsx", parts(strings.Repeat(`<row>`+strings.Repeat(cell, 40)+`</row>`, 6))); fmt.Sprint(err) != "`a.xlsx` holds more than can be worked on here" {
		t.Fatalf("72 MB of words: %v", err)
	}
	// Sheets whose one cell stands in the very last row.
	odf := func(body string) []byte {
		return zipOf(t, map[string]string{"mimetype": "application/vnd.oasis.opendocument.spreadsheet", "content.xml": `<office:document-content ` + odNS + `><office:body><office:spreadsheet>` + body + `</office:spreadsheet></office:body></office:document-content>`})
	}
	far := `<table:table table:name="a"><table:table-row table:number-rows-repeated="1048575"/><table:table-row><table:table-cell><text:p>a</text:p></table:table-cell></table:table-row></table:table>`
	if s, err := convert("a.ods", odf(far)); err != nil || len(s[0].rows) != sheetRowsMax {
		t.Fatalf("one: %v", err)
	}
	if _, err := convert("a.ods", odf(strings.Repeat(far, 8))); fmt.Sprint(err) != "`a.ods` holds more than can be worked on here" {
		t.Fatalf("eight: %v", err)
	}
	// A long text said to stand in very many cells stands in one.
	again := func(words string) string {
		return `<table:table><table:table-row><table:table-cell table:number-columns-repeated="300"><text:p>` + words + `</text:p></table:table-cell><table:table-cell><text:p>end</text:p></table:table-cell></table:table-row></table:table>`
	}
	d, err = docOf(t, "a.ods", odf(again(strings.Repeat("a", 2000))))
	if err != nil || strings.Count(d.lines[1], strings.Repeat("a", 2000)) != 1 || !strings.HasSuffix(d.lines[1], " KO1=end") {
		t.Fatalf("%v: %.40q … %q", err, d.lines[1], d.lines[1][max(len(d.lines[1])-20, 0):])
	}
	if d, err = docOf(t, "a.ods", odf(again("b"))); err != nil || strings.Count(d.lines[1], "b") != 256 {
		t.Fatalf("%v: %q", err, d.lines[1])
	}
}
