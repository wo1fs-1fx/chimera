package main

import (
	"fmt"
	"strings"
	"testing"
)

// openFileOf is an OpenDocument file of a kind: its automatic styles and its body.
func openFileOf(t *testing.T, kind, styles, body string) []byte {
	return zipOf(t, map[string]string{"mimetype": "application/vnd.oasis.opendocument." + kind,
		"content.xml": `<office:document-content ` + odNS + ` xmlns:dc="dc" xmlns:meta="meta" xmlns:draw="draw"><office:automatic-styles>` + styles + `</office:automatic-styles><office:body>` + body + `</office:body></office:document-content>`})
}

func openLook(name, at string) string {
	return `<style:style style:name="` + name + `" style:family="text"><style:text-properties style:text-position="` + at + `"/></style:style>`
}

// A list's points and the headings have the numbers they show: a contract is cited by them.
func TestOpenDocumentTextsCount(t *testing.T) {
	onlyGo(t)
	level := func(what, at, format, more string) string {
		return `<text:` + what + ` text:level="` + at + `" style:num-format="` + format + `" ` + more + `/>`
	}
	const number = "list-level-style-number"
	styles := `<text:list-style style:name="L1">` + level(number, "1", "1", `style:num-suffix="."`) + level(number, "2", "a", `style:num-prefix="(" style:num-suffix=")"`) + level(number, "3", "I", `text:display-levels="3" text:start-value="4"`) + `</text:list-style>` +
		`<text:list-style style:name="L2"><text:list-level-style-bullet text:level="1" text:bullet-char="•"/></text:list-style>`
	list := func(how string, points ...string) string {
		return `<text:list ` + how + `>` + strings.Join(points, "") + `</text:list>`
	}
	point := func(words, more string) string {
		return `<text:list-item><text:p>` + words + `</text:p>` + more + `</text:list-item>`
	}
	head := func(level, how, words string) string {
		return `<text:h text:outline-level="` + level + `" ` + how + `>` + words + `</text:h>`
	}
	body := `<office:text>` + head("1", "", "Scope") + head("2", "", "Terms") + head("2", "", "Words") + head("3", "", "Plain") + head("1", `text:is-list-header="true"`, "Aside") + head("1", "", "Rent") + head("2", "", "Due") + head("2", `text:restart-numbering="true" text:start-value="7"`, "Late") +
		list(`xml:id="one" text:style-name="L1"`, point("Check the oil", list("", point("Pull it", ""), point("Wipe it", list("", point("with a rag", ""))))), point("", ""), point("Turn the key", list("", point("once", "")))) +
		`<text:p>If it does not start, wait.</text:p>` + list(`text:continue-numbering="true" text:style-name="L1"`, point("Try again", "")) + list(`text:style-name="L2"`, point("Rope", "")) +
		list(`text:style-name="L1"`, `<text:list-header><text:p>Anew:</text:p></text:list-header>`, point("First", ""), `<text:list-item text:start-value="9"><text:p>Ninth</text:p><text:p>and more of it</text:p></text:list-item>`) +
		list(`text:continue-list="one" text:style-name="L1"`, point("Goes on", list("", point("x", ""))+list("", point("y", "")))) + list("", point("No style", "")) + `</office:text>`
	file := zipOf(t, map[string]string{"mimetype": "application/vnd.oasis.opendocument.text",
		"styles.xml":  `<office:document-styles ` + odNS + `><office:styles><text:outline-style style:name="Outline">` + level("outline-level-style", "1", "1", `style:num-suffix="."`) + level("outline-level-style", "2", "1", `text:display-levels="2"`) + level("outline-level-style", "3", "", "") + `</text:outline-style></office:styles></office:document-styles>`,
		"content.xml": `<office:document-content ` + odNS + `><office:automatic-styles>` + styles + `</office:automatic-styles><office:body>` + body + `</office:body></office:document-content>`})
	linesAre(t, "numbers", "lease.odt", file, "# 1. Scope", "## 1.1 Terms", "## 1.2 Words", "### Plain", "# Aside", "# 2. Rent", "## 2.1 Due", "## 2.7 Late",
		"1. Check the oil", "  (a) Pull it", "  (b) Wipe it", "    1.b.IV with a rag", "3. Turn the key", "  (a) once", "If it does not start, wait.", "4. Try again", "- Rope", "- Anew:", "1. First", "9. Ninth", "  and more of it", "5. Goes on", "  (a) x", "  (a) y", "- No style")
}

// What a comment says stands beside the words it's on, and whose it is and when doesn't.
func TestOpenDocumentTextsWords(t *testing.T) {
	onlyGo(t)
	looks := openLook("Up", "super 58%") + openLook("Down", "-33% 58%") + openLook("Flat", "0% 100%")
	note := func(s string) string {
		return `<office:annotation><dc:creator>Alex Smith</dc:creator><dc:date>2026-12-20T10:00:00.123</dc:date><meta:date-string>Sunday</meta:date-string><meta:creator-initials>AS</meta:creator-initials><text:p>` + s + `</text:p></office:annotation>`
	}
	foot := func(s string) string {
		return `<text:note><text:note-citation>1</text:note-citation><text:note-body><text:p>` + s + `</text:p></text:note-body></text:note>`
	}
	up, down := func(s string) string { return `<text:span text:style-name="Up">` + s + `</text:span>` }, func(s string) string { return `<text:span text:style-name="Down">` + s + `</text:span>` }
	cell := func(how, words string) string {
		return `<table:table-cell` + how + `><text:p>` + words + `</text:p></table:table-cell>`
	}
	file := openFileOf(t, "text", looks, `<office:text><text:p>The rent is `+note("Too cheap?")+`900<office:annotation-end/>. Signed on <text:date>December 20</text:date> by <text:creator>Sam</text:creator>.</text:p>`+
		`<text:p>10`+up("6")+` per m`+up("2"+foot("12"))+`, 1010`+down("2")+`, H`+down("2")+`O and <text:span text:style-name="Flat">7</text:span></text:p>`+
		`<text:h text:outline-level="2">Terms`+foot("Unless renewed.")+`</text:h>`+
		`<table:table><table:table-row>`+cell("", "Item")+cell(` table:number-columns-spanned="2"`, "Size")+`<table:covered-table-cell/>`+cell("", "Price</text:p><text:p>net")+`</table:table-row><table:table-row>`+cell(` table:number-columns-repeated="3"`, "x")+cell("", "9")+`</table:table-row></table:table>`+
		`<text:p>After<text:s text:c="3"/>it</text:p></office:text>`)
	want := []string{"The rent is [note: Too cheap?] 900. Signed on December 20 by Sam.", "10⁶ per m² [note: 12], 1010_2, H2O and 7", "## Terms [note: Unless renewed.]",
		"| Item | Size |  | Price net |", "| x | x | x | 9 |", "After   it"}
	linesAre(t, "a text", "a.odt", file, want...)
	b := newDeskBench(t)
	b.put(chatHome+"/a.odt", string(file))
	if md := string(b.made(`{"path": "a.odt", "save_as": "a.md"}`, "a.md")); !strings.HasPrefix(md, want[0]+"\n\n"+want[1]+"\n\n"+want[2]+"\n") {
		t.Errorf("as Markdown:\n%s", md)
	}
	// Raised digits on a slide and in a cell too.
	linesAre(t, "a deck", "a.odp", openFileOf(t, "presentation", looks, `<office:presentation><draw:page draw:name="One"><draw:frame><draw:text-box><text:p>10`+up("6")+` cells</text:p></draw:text-box></draw:frame></draw:page></office:presentation>`),
		"--- slide 1 of 1 ---", "10⁶ cells")
	linesAre(t, "a sheet", "a.ods", openFileOf(t, "spreadsheet", looks, `<office:spreadsheet><table:table table:name="A"><table:table-row>`+cell("", "10"+up("6")+" cells")+`</table:table-row></table:table></office:spreadsheet>`),
		"--- sheet 1 of 1: A, 1 row ---", "10⁶ cells")
}

// A sheet's rows and cells that are alike are written once, with their number, and all of them are there.
func TestOpenDocumentRowsAlike(t *testing.T) {
	onlyGo(t)
	cell := func(kind, value, shown string) string {
		return `<table:table-cell office:value-type="` + kind + `" office:value="` + value + `"><text:p>` + shown + `</text:p></table:table-cell>`
	}
	row := func(again int, cells string) string {
		return fmt.Sprintf(`<table:table-row table:number-rows-repeated="%d">%s</table:table-row>`, again, cells)
	}
	many := func(again int, words string) string {
		return fmt.Sprintf(`<table:table-cell table:number-columns-repeated="%d" office:value-type="string"><text:p>%s</text:p></table:table-cell>`, again, words)
	}
	file := openFileOf(t, "spreadsheet", "", `<office:spreadsheet><table:table table:name="A">`+
		row(1, cell("float", "2139", "02139")+cell("float", "78051120", "078-05-1120")+cell("float", "0.3", "0.30")+cell("currency", "1234.5", "$1,234.50")+cell("percentage", "0.123456789", "12.35%")+cell("float", "-5", "-05"))+
		row(1500, many(400, "x")+`<table:table-cell office:value-type="string"><text:p>end</text:p></table:table-cell>`)+
		row(2, many(3, strings.Repeat("long ", 300)))+row(1, many(1, "last"))+row(1_000_000, `<table:table-cell table:number-columns-repeated="16384"/>`)+
		`</table:table></office:spreadsheet>`)
	b := newDeskBench(t)
	b.put(chatHome+"/a.ods", string(file))
	lines := strings.Split(strings.TrimSuffix(string(b.made(`{"path": "a.ods", "save_as": "a.csv"}`, "a.csv")), "\n"), "\n")
	x := strings.Repeat("x,", 400) + "end"
	if len(lines) != 1504 || lines[0] != "02139,078-05-1120,0.3,1234.5,12.3456789%,-5" || lines[1] != x || lines[1500] != x || strings.Count(lines[1502], "long") != 900 || lines[1503] != "last" {
		t.Fatalf("%d rows, the first %q, row 1,501 %.40q, the last %.40q", len(lines), lines[0], lines[1500], lines[len(lines)-1])
	}
	// Told to a model, not each of them again.
	d, err := docOf(t, "a.ods", file)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.TrimSpace(strings.Repeat("long ", 300))
	if n := len(d.lines); n != 1+1+1000+1+2+1 || d.lines[0] != "--- sheet 1 of 1: A, 1,504 rows, columns A to OK ---" || !strings.HasSuffix(d.lines[2], ",x,[the same up to column OJ] OK2=end") ||
		d.lines[1002] != "[rows 1002 to 1501 are the same as row 1001]" || d.lines[1003] != long+",[the same up to column C]" || d.lines[1005] != "last" {
		t.Fatalf("%d lines: %q … %q", n, d.lines[0], d.lines[min(1002, n-1):])
	}
}
