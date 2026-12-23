package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestRaisedWordsAndBoxesOnAPage(t *testing.T) {
	for in, want := range map[string]string{
		`<p>5 × 10<sup>6</sup> cells per 2 m<sup>2</sup>, H<sub>2</sub>O, 1010<sub>2</sub>, 10<sup>-3</sup> and 10<sup>2.5</sup></p>`:                                           "5 × 10⁶ cells per 2 m², H2O, 1010_2, 10⁻³ and 10^2.5",
		`<p>the 1<sup>st</sup>, 6<sup>in</sup>, as said<sup><a href="#c1">[1]</a></sup>, 5<sup>1</sup>/<sub>2</sub>, x<sup><i>n</i></sup></p>`:                                  "the 1st, 6in, as said[1], 5¹/2, x*ⁿ*",
		`<ul><li><input type="checkbox" checked disabled> Done</li><li><input disabled type=checkbox> Not yet</li><li><input type="radio" data-checked="no"> Or this</li></ul>`: "- ☑ Done\n- ☐ Not yet\n- ☐ Or this",
		`<p>Name <input type="text" value="x"> <input></p>`: "Name",
		`<input type="checkbox" role="button" aria-haspopup="true"><label>Main menu</label><input type="checkbox" hidden><p>Words</p><p><input type="checkbox" id="nav"> <input type="checkbox"></p><p><input type="checkbox" data-hidden="no"> Hidden no more</p>`: "Main menu\n\nWords\n\n☐ Hidden no more",
	} {
		if got := strings.TrimSpace(htmlMarkdown(in)); got != want {
			t.Errorf("%s is\n%s\nnot\n%s", in, got, want)
		}
	}
}

// What a page's table claims of its cells takes no more room than a table has.
func TestWhatAPagesTableClaims(t *testing.T) {
	cells := func(md string) int { return strings.Count(md, "|") }
	// A thousand columns, and a hundred beside them that go on into the last.
	md, all := pageMarkdown("<table><tr>" + strings.Repeat("<td>a", 1100) + "<tr><td>b</table>")
	if rows := strings.Split(strings.TrimSpace(md), "\n"); !all || cells(rows[0]) != rowCellsMax+1 || !strings.HasSuffix(rows[0], "| "+strings.TrimSpace(strings.Repeat("a ", 101))+" |") || rows[2] != "| b |" {
		t.Errorf("%v, %d columns: …%q", all, cells(rows[0]), rows[0][max(len(rows[0])-60, 0):])
	}
	// Cells that say they're wide, and rows of nothing but what's above them.
	md, _ = pageMarkdown("<table>" + strings.Repeat("<tr>"+strings.Repeat("<td colspan=60>a", 30), 2000) + "</table>")
	if n := cells(md); n > htmlSpansMax+100_000 {
		t.Errorf("wide cells: %d of them", n)
	}
	md, _ = pageMarkdown("<table><tr>" + strings.Repeat("<td rowspan=60>a", 900) + strings.Repeat("<tr><td>b", 50) + "</table>")
	if rows := strings.Split(strings.TrimSpace(md), "\n"); len(rows) != 52 || !strings.HasSuffix(rows[2], "| b |") || cells(rows[2]) != 902 {
		t.Errorf("cells that reach down: %d rows, %d in the first", len(rows), cells(rows[2]))
	}
	// A table's empty cells are written so its rows are as wide as its widest, up to so many.
	md, all = pageMarkdown("<table><tr>" + strings.Repeat("<td>a", mdPad) + strings.Repeat("<tr><td>b", 30_000) + "</table>")
	if n := cells(md); all || n > htmlCellsMax+htmlCellsMax/50 || n < htmlCellsMax/2 {
		t.Errorf("a long table: all of it %v, %d cells", all, n)
	}
	// One address round very many stretches of words: past so many of its letters the words come without it.
	md, all = pageMarkdown(`<p><a href="https://example.com/` + strings.Repeat("a", 1900) + `">` + strings.Repeat("<b>x</b>y", 20_000) + "</a></p>")
	if all || len(md) > htmlPageMax+(4<<20) || strings.Count(md, "**x**") != 20_000 || strings.Count(md, "](https://example.com/") < 12_000 {
		t.Errorf("a link: all of it %v, %d MB, %d addresses", all, len(md)>>20, strings.Count(md, "](https://example.com/"))
	}
	// Lines of code count as tags do.
	toks := htmlToksMax
	defer func() { htmlToksMax = toks }()
	htmlToksMax = 1000
	if md, all := pageMarkdown("<p>Before</p><pre>" + strings.Repeat("x\n", 3000) + "</pre>"); all || strings.Count(md, "x\n") != 1001 || !strings.HasPrefix(md, "Before\n") {
		t.Errorf("code: all of it %v, %d lines", all, strings.Count(md, "x\n"))
	}
}

func TestRaisedDigitsOnASlide(t *testing.T) {
	deck := func(paras string) []byte {
		return zipOf(t, map[string]string{
			"_rels/.rels":                     `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
			"ppt/presentation.xml":            `<p:presentation ` + aNS + `><p:sldIdLst><p:sldId id="256" r:id="rId5"/></p:sldIdLst></p:presentation>`,
			"ppt/_rels/presentation.xml.rels": `<Relationships><Relationship Id="rId5" Type="http://x/slide" Target="slides/slide1.xml"/></Relationships>`,
			"ppt/slides/slide1.xml":           `<p:sld ` + aNS + ` xmlns:m="m" xmlns:a14="a14"><p:cSld><p:spTree><p:sp><p:txBody><a:bodyPr/>` + paras + `</p:txBody></p:sp></p:spTree></p:cSld></p:sld>`,
		})
	}
	r := func(words, look string) string {
		return `<a:r><a:rPr lang="en-US"` + look + `/><a:t>` + words + `</a:t></a:r>`
	}
	linesAre(t, "a slide", "a.pptx", deck(`<a:p>`+r("5 × 10", "")+r("6", ` baseline="30000"`)+r(" cells per m", "")+r("2", ` baseline="30000"`)+r(" 4", "")+r(", 1010", "")+r("2", ` baseline="-25000"`)+r(", 7", ` baseline="0"`)+`</a:p>`+
		`<a:p>`+r("Half: ", "")+`<a14:m><m:oMath><m:f><m:num><m:r><m:t>1</m:t></m:r></m:num><m:den><m:r><m:t>2</m:t></m:r></m:den></m:f></m:oMath></a14:m></a:p>`),
		"--- slide 1 of 1 ---", "5 × 10⁶ cells per m² 4, 1010_2, 7", "Half: 1/2")
	// A row of more cells than a table has: the last takes the rest.
	many := strings.Repeat(`<a:tc><a:txBody><a:p>`+r("a", "")+`</a:p></a:txBody></a:tc>`, rowCellsMax+50)
	d, err := docOf(t, "a.pptx", deck(`</p:txBody></p:sp><p:graphicFrame><a:tbl><a:tr>`+many+`</a:tr></a:tbl></p:graphicFrame><p:sp><p:txBody><a:p>`+r("after", "")+`</a:p>`))
	if err != nil || len(d.lines) != 3 || strings.Count(d.lines[1], "|") != rowCellsMax+1 || !strings.HasSuffix(d.lines[1], strings.Repeat(" a", 51)+" |") || d.lines[2] != "after" {
		t.Fatalf("%v: %s", err, fmt.Sprint(len(d.lines), " lines"))
	}
}
