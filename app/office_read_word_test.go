package main

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// wordWith is a Word file of a body, with its lists, styles and what it points at.
func wordWith(t *testing.T, body, lists, styles, rels string, more map[string]string) []byte {
	files := map[string]string{
		"_rels/.rels": `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/_rels/document.xml.rels": `<Relationships><Relationship Id="rId2" Type="http://x/numbering" Target="numbering.xml"/><Relationship Id="rId3" Type="http://x/styles" Target="styles.xml"/>` +
			`<Relationship Id="rId4" Type="http://x/footnotes" Target="footnotes.xml"/>` + rels + `</Relationships>`,
		"word/styles.xml":    `<w:styles ` + wNS + `><w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/></w:style><w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/></w:style>` + styles + `</w:styles>`,
		"word/numbering.xml": `<w:numbering ` + wNS + `>` + lists + `</w:numbering>`,
		"word/document.xml":  `<w:document ` + wNS + ` xmlns:m="m" xmlns:v="v" xmlns:c="c"><w:body>` + body + `</w:body></w:document>`}
	for k, v := range more {
		files[k] = v
	}
	return zipOf(t, files)
}

// wordPoint is a paragraph in a list, "" for none, and in a style of its own, "" for none.
func wordPoint(list, level, style, words string) string {
	how := ""
	if style != "" {
		how = `<w:pStyle w:val="` + style + `"/>`
	}
	if list != "" {
		how += `<w:numPr><w:ilvl w:val="` + level + `"/><w:numId w:val="` + list + `"/></w:numPr>`
	}
	return `<w:p><w:pPr>` + how + `</w:pPr>` + wordRun(words, "") + `</w:p>`
}

func wordRun(words, look string) string {
	return `<w:r><w:rPr>` + look + `</w:rPr><w:t xml:space="preserve">` + words + `</w:t></w:r>`
}

// listLevels is a kind of list: for each level how it counts, what its number looks like, and what else is said of it.
func listLevels(id string, levels ...[3]string) string {
	s := `<w:abstractNum w:abstractNumId="` + id + `">`
	for i, l := range levels {
		s += fmt.Sprintf(`<w:lvl w:ilvl="%d"><w:start w:val="1"/><w:numFmt w:val="%s"/>%s<w:lvlText w:val="%s"/></w:lvl>`, i, l[0], l[2], l[1])
	}
	return s + `</w:abstractNum>`
}

func listOfKind(id, kind, more string) string {
	return `<w:num w:numId="` + id + `"><w:abstractNumId w:val="` + kind + `"/>` + more + `</w:num>`
}

// Clause 7.1 is clause 7.1 to whoever asks about it.
func TestClausesKeepTheNumbersWordShows(t *testing.T) {
	onlyGo(t)
	lease := listLevels("8", [3]string{"decimal", "%1"}, [3]string{"decimal", "%1.%2"}, [3]string{"lowerLetter", "(%3)"}) + listOfKind("1", "8", "")
	body := wordPoint("1", "0", "Heading1", "Term") + wordPoint("1", "1", "", "It runs a year.") + wordPoint("1", "0", "Heading1", "Ending the lease") +
		wordPoint("1", "1", "", "First rule") + wordPoint("1", "1", "", "Second rule:") + wordPoint("1", "2", "", "either this") + wordPoint("1", "2", "", "or that") +
		wordPoint("1", "1", "", "Third rule") + wordPoint("1", "2", "", "again") + wordPoint("", "", "", "A plain end.")
	file := wordWith(t, body, lease, "", "", nil)
	linesAre(t, "a lease", "lease.docx", file,
		"# 1 Term", "1.1 It runs a year.", "# 2 Ending the lease", "2.1 First rule", "2.2 Second rule:", "  (a) either this", "  (b) or that", "2.3 Third rule", "  (a) again", "A plain end.")
	b := newDeskBench(t)
	b.put(chatHome+"/lease.docx", string(file))
	want := "# 1 Term\n\n1.1 It runs a year.\n\n# 2 Ending the lease\n\n2.1 First rule\n\n2.2 Second rule:\n\n(a) either this\n\n(b) or that\n\n2.3 Third rule\n\n(a) again\n\nA plain end.\n"
	if md := string(b.made(`{"path": "lease.docx", "save_as": "lease.md"}`, "lease.md")); md != want {
		t.Errorf("as Markdown:\n%s", md)
	}
	if txt := string(b.made(`{"path": "lease.docx", "save_as": "lease.txt"}`, "lease.txt")); !strings.Contains(txt, "2 Ending the lease\n") || !strings.Contains(txt, "\n2.2 Second rule:\n") || !strings.Contains(txt, "(b) or that\n") {
		t.Errorf("as text:\n%s", txt)
	}
	// What a contract's articles look like, by their styles, with one taken out and an empty one that counts.
	legal := `<w:abstractNum w:abstractNumId="1"><w:styleLink w:val="Articles"/>` +
		strings.TrimPrefix(listLevels("1", [3]string{"upperRoman", "Article %1.", `<w:pStyle w:val="Heading1"/>`}, [3]string{"decimalZero", "Section %1.%2", `<w:pStyle w:val="Heading2"/><w:isLgl/>`}, [3]string{"lowerLetter", "(%3)"}), `<w:abstractNum w:abstractNumId="1">`) +
		`<w:abstractNum w:abstractNumId="2"><w:numStyleLink w:val="Articles"/></w:abstractNum>` + listOfKind("5", "2", "") + listOfKind("6", "1", "")
	styles := `<w:style w:type="paragraph" w:styleId="Clause"><w:name w:val="Clause"/><w:pPr><w:numPr><w:ilvl w:val="2"/><w:numId w:val="5"/></w:numPr></w:pPr></w:style>`
	gone := `<w:p><w:pPr><w:pStyle w:val="Clause"/><w:rPr><w:del w:id="1"/></w:rPr></w:pPr><w:del w:id="2"><w:r><w:delText>the cat</w:delText></w:r></w:del></w:p>`
	linesAre(t, "articles", "legal.docx", wordWith(t, wordPoint("5", "0", "Heading1", "Parties")+wordPoint("5", "1", "Heading2", "Who")+wordPoint("", "", "Clause", "the owner")+gone+wordPoint("", "", "Clause", "the renter")+
		wordPoint("6", "1", "Heading2", "Where")+wordPoint("", "", "Clause", "here")+wordPoint("5", "0", "Heading1", "")+wordPoint("5", "0", "Heading1", "Money"), legal, styles, "", nil),
		"# Article I. Parties", "## Section 1.01 Who", "(a) the owner", "(b) the renter", "## Section 1.02 Where", "(a) here", "# Article III. Money")
	// A style that names its list and not how deep, which the list says of the style.
	linesAre(t, "a style's depth", "a.docx", wordWith(t, wordPoint("", "", "Part", "Parties")+wordPoint("", "", "Sub", "Who"), listLevels("1", [3]string{"decimal", "%1", `<w:pStyle w:val="Part"/>`}, [3]string{"decimal", "%1.%2", `<w:pStyle w:val="Sub"/>`})+listOfKind("5", "1", ""),
		`<w:style w:type="paragraph" w:styleId="Part"><w:pPr><w:numPr><w:numId w:val="5"/></w:numPr></w:pPr></w:style><w:style w:type="paragraph" w:styleId="Sub"><w:pPr><w:numPr><w:numId w:val="5"/></w:numPr></w:pPr></w:style>`, "", nil),
		"1 Parties", "  1.1 Who")
}

// A plain list stays a list, whose numbers go on and start again as Word's do.
func TestPlainListsStayLists(t *testing.T) {
	kinds := listLevels("8", [3]string{"decimal", "%1."}, [3]string{"decimal", "%2)"}, [3]string{"lowerRoman", "%3."}) + listLevels("9", [3]string{"bullet", "•"}, [3]string{"bullet", "o"}) +
		listOfKind("1", "8", "") + listOfKind("2", "9", "") + listOfKind("3", "8", `<w:lvlOverride w:ilvl="0"><w:startOverride w:val="1"/></w:lvlOverride>`) + listOfKind("4", "8", "")
	body := wordPoint("1", "0", "", "One") + wordPoint("1", "1", "", "one 1") + wordPoint("2", "1", "", "a bullet in it") + wordPoint("1", "1", "", "one 2") + wordPoint("1", "0", "", "Two") + wordPoint("4", "0", "", "Three goes on") +
		wordPoint("", "", "", "Words between.") + wordPoint("3", "0", "", "One again") + wordPoint("3", "0", "", "Two again") + wordPoint("2", "0", "", "bullet") + wordPoint("2", "1", "", "in it")
	linesAre(t, "Word's own list", "list.docx", wordWith(t, body, kinds, "", "", nil),
		"1. One", "  1) one 1", "  - a bullet in it", "  2) one 2", "2. Two", "3. Three goes on", "Words between.", "1. One again", "2. Two again", "- bullet", "  - in it")
	for _, c := range []struct {
		n          int
		kind, want string
	}{{1, "lowerLetter", "a"}, {26, "upperLetter", "Z"}, {28, "lowerLetter", "bb"}, {4, "lowerRoman", "iv"}, {1994, "upperRoman", "MCMXCIV"}, {7, "decimalZero", "07"}, {12, "decimalZero", "12"}, {3, "ordinal", "3rd"}, {11, "ordinal", "11th"}, {5, "none", ""}, {5, "chicago", "5"}} {
		if got := listNumber(c.n, c.kind, 0); got != c.want {
			t.Errorf("%d as %s is %q, not %q", c.n, c.kind, got, c.want)
		}
	}
}

// 10⁶ isn't 106, and half isn't 12.
func TestRaisedNumbersAndSignsInWord(t *testing.T) {
	onlyGo(t)
	up, down := `<w:vertAlign w:val="superscript"/>`, `<w:vertAlign w:val="subscript"/>`
	mt := func(s string) string { return `<m:r><m:rPr><m:sty m:val="p"/></m:rPr><m:t>` + s + `</m:t></m:r>` }
	frac := func(a, b string) string {
		return `<m:f><m:fPr><m:ctrlPr/></m:fPr><m:num>` + a + `</m:num><m:den>` + b + `</m:den></m:f>`
	}
	power := func(a, b string) string {
		return `<m:sSup><m:e>` + a + `</m:e><m:sup>` + b + `</m:sup></m:sSup>`
	}
	math := func(s string) string { return `<m:oMath>` + s + `</m:oMath>` }
	sign := func(font, char string) string {
		return `<w:r><w:sym w:font="` + font + `" w:char="` + char + `"/></w:r>`
	}
	box := func(how string) string {
		return `<w:r><w:fldChar w:fldCharType="begin"><w:ffData><w:checkBox>` + how + `</w:checkBox></w:ffData></w:fldChar></w:r><w:r><w:instrText> FORMCHECKBOX </w:instrText></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r>`
	}
	file := wordWith(t, `<w:p>`+wordRun("5 × 10", "")+wordRun("6", up)+wordRun(" cells per 2 m", "")+wordRun("2", up)+wordRun(", H", "")+wordRun("2", down)+wordRun("O, 1010", "")+wordRun("1", down)+wordRun("0", down)+wordRun(", 10", "")+wordRun("-", up)+wordRun("3", up)+wordRun(", the 1", "")+wordRun("st", up)+wordRun(", 10", "")+wordRun("2.5", up)+wordRun(", 6", "")+wordRun("in", up)+`</w:p>`+
		`<w:p>`+wordRun("Half: ", "")+math(frac(mt("1"), mt("2")))+wordRun(", 5", "")+math(frac(mt("1"), mt("2")))+wordRun(" in, ", "")+math(mt("x=")+frac(mt("−b±")+`<m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e>`+power(mt("b"), mt("2"))+mt("−4ac")+`</m:e></m:rad>`, mt("2a")))+`</w:p>`+
		`<w:p><m:oMathPara>`+math(power(mt("10"), mt("6"))+mt("+")+power(mt("x"), mt("k+1")))+`</m:oMathPara></w:p>`+
		`<w:p>`+wordRun("Tick ", "")+sign("Wingdings", "F0FE")+wordRun(" yes ", "")+sign("Wingdings", "F0A8")+wordRun(" no. 10 ", "")+sign("Symbol", "F0B1")+wordRun(" 2 mm, ", "")+sign("Times New Roman", "2265")+wordRun(" 5. ", "")+box(`<w:default w:val="0"/><w:checked/>`)+wordRun(" agreed ", "")+box(`<w:default w:val="0"/>`)+wordRun(" not", "")+`</w:p>`, "", "", "", nil)
	want := []string{"5 × 10⁶ cells per 2 m², H2O, 1010_10, 10⁻³, the 1st, 10^2.5, 6in", "Half: 1/2, 5 1/2 in, x=(−b±√(b²−4ac))/(2a)", "10⁶+x^(k+1)", "Tick ☑ yes ☐ no. 10 ± 2 mm, ≥ 5. ☒ agreed ☐ not"}
	linesAre(t, "signs", "signs.docx", file, want...)
	b := newDeskBench(t)
	b.put(chatHome+"/signs.docx", string(file))
	for _, ext := range []string{"txt", "html", "md"} {
		made := string(b.made(`{"path": "signs.docx", "save_as": "made.`+ext+`"}`, "made."+ext))
		for _, w := range []string{"5 × 10⁶ cells per 2 m²", "1010_10", "Half: 1/2, 5 1/2 in", "☑ yes ☐ no"} {
			if !strings.Contains(made, w) {
				t.Errorf("no %q in the .%s", w, ext)
			}
		}
	}
}

// Numbers stay under their headings beside and under a merged cell.
func TestMergedCellsKeepTheirColumns(t *testing.T) {
	onlyGo(t)
	cell := func(how, words string) string {
		return `<w:tc><w:tcPr><w:tcW w:w="100"/>` + how + `<w:tcPrChange w:id="9"><w:tcPr><w:gridSpan w:val="7"/></w:tcPr></w:tcPrChange></w:tcPr><w:p>` + wordRun(words, "") + `</w:p></w:tc>`
	}
	row := func(cells ...string) string { return `<w:tr>` + strings.Join(cells, "") + `</w:tr>` }
	table := func(rows ...string) string { return `<w:tbl>` + strings.Join(rows, "") + `</w:tbl>` }
	two := `<w:gridSpan w:val="2"/>`
	b := newDeskBench(t)
	b.put(chatHome+"/bill.docx", string(wordWith(t, table(row(cell("", "Item"), cell("", "Qty"), cell("", "Price")), row(cell("", "Tape"), cell("", "2"), cell("", "6.00")), row(cell(two, "Total"), cell("", "13.50"))), "", "", "", nil)))
	if csv := string(b.made(`{"path": "bill.docx", "save_as": "bill.csv"}`, "bill.csv")); csv != "Item,Qty,Price\nTape,2,6.00\nTotal,,13.50\n" {
		t.Errorf("a total under its column:\n%s", csv)
	}
	if res, _, _, _ := b.call("read_file", `{"path": "bill.docx"}`); !strings.Contains(res, "| Total |  | 13.50 |") {
		t.Errorf("read:\n%s", res)
	}
	// A title over the table, and a row that begins further in.
	b.put(chatHome+"/plan.docx", string(wordWith(t, table(row(cell(`<w:gridSpan w:val="3"/>`, "Budget 2026")), row(cell("", "Month"), cell("", "Rent"), cell("", "Fuel")),
		`<w:tr><w:trPr><w:gridBefore w:val="1"/></w:trPr>`+cell("", "900")+cell("", "120")+`</w:tr>`,
		`<w:tr><w:trPr><w:trPrChange w:id="1"><w:trPr><w:gridBefore w:val="1"/></w:trPr></w:trPrChange></w:trPr>`+cell("", "May")+cell("", "7")+`</w:tr>`), "", "", "", nil)))
	if csv := string(b.made(`{"path": "plan.docx", "save_as": "plan.csv"}`, "plan.csv")); csv != "Budget 2026,,\nMonth,Rent,Fuel\n,900,120\nMay,7\n" {
		t.Errorf("a title over all:\n%s", csv)
	}
	if md := string(b.made(`{"path": "plan.docx", "save_as": "plan.txt"}`, "plan.txt")); !strings.Contains(md, "Rent") || !strings.Contains(md, "120") {
		t.Errorf("as text:\n%s", md)
	}
	// One whose first row is just shorter.
	b.put(chatHome+"/crew.docx", string(wordWith(t, table(row(cell("", "Crew")), row(cell("", "Alex"), cell("", "9"), cell("", "5"))), "", "", "", nil)))
	if csv := string(b.made(`{"path": "crew.docx", "save_as": "crew.csv"}`, "crew.csv")); csv != "Crew,,\nAlex,9,5\n" {
		t.Errorf("a short first row:\n%s", csv)
	}
	// The same on a web page, where a cell reaches down as well.
	b.put(chatHome+"/site.html", `<table><tr><th>Site</th><th>Month</th><th>Hours</th></tr><tr><td rowspan="2">North</td><td>May</td><td>100</td></tr><tr><td>June</td><td>120</td></tr>`+
		`<tr><td rowspan=2 colspan=3>Closed</td></tr><tr></tr><tr><td>South</td><td>May</td><td>7</td></tr><tfoot><tr><td colspan="2">Total</td><td>227</td></tr></tfoot></table>`)
	if csv := string(b.made(`{"path": "site.html", "save_as": "site.csv"}`, "site.csv")); csv != "Site,Month,Hours\nNorth,May,100\n,June,120\nClosed,,\nSouth,May,7\nTotal,,227\n" {
		t.Errorf("a web page's:\n%s", csv)
	}
}

// What of a document isn't in what's made of it is told.
func TestWhatIsLeftOutOfAWordFileIsTold(t *testing.T) {
	onlyGo(t)
	pic := func(id string) string {
		return `<w:p><w:r><w:drawing><wp:inline><wp:docPr id="1" name="P" descr="Lift ` + id + `"/><a:blip xmlns:a="a" r:embed="` + id + `"/></wp:inline></w:drawing></w:r></w:p>`
	}
	png := string(pngOf(t, block(3, 2, color.White, color.Black)))
	body, rels, files := pic("bad"), "", map[string]string{}
	for i := range docPicsMax + 5 {
		id := fmt.Sprint("p", i)
		body += pic(id)
		rels += `<Relationship Id="` + id + `" Type="http://x/image" Target="media/` + id + `.png"/>`
		files["word/media/"+id+".png"] = png + id // each one its own
	}
	body += pic("w1") + pic("w1") + `<w:p><w:r><w:drawing><wp:inline><c:chart r:id="c1"/></wp:inline></w:drawing></w:r></w:p>`
	rels += `<Relationship Id="w1" Type="http://x/image" Target="media/plan.emf"/><Relationship Id="bad" Type="http://x/image" Target="media/bad.png"/>`
	files["word/media/plan.emf"] = "\x01\x00\x00\x00" // and bad.png isn't there
	b := newDeskBench(t)
	b.put(chatHome+"/photos.docx", string(wordWith(t, body, "", "", rels, files)))
	res, _, _, _ := b.call("convert_file", `{"path": "photos.docx", "save_as": "photos.html"}`)
	for _, w := range []string{"Its first 200 pictures are in it, and 5 more aren't: that's the most a document made here holds", "1 picture in it isn't in what's made: too big, or damaged",
		"2 drawings in it aren't in what's made, at most the words in them: charts, SmartArt and drawings in Windows' own format (.emf, .wmf) aren't drawn here"} {
		if !strings.Contains(res, w) {
			t.Errorf("not told %q:\n%s", w, res)
		}
	}
	if page := b.read(chatHome + "/photos.html"); strings.Count(page, "<img ") != docPicsMax || strings.Count(page, "[picture: Lift w1]") != 2 || !strings.Contains(page, "[picture: Lift bad]") {
		t.Errorf("%d pictures", strings.Count(page, "<img "))
	}
	// One that comes again and again counts once, and isn't written out each time.
	b.put(chatHome+"/logo.docx", string(wordWith(t, strings.Repeat(pic("p0"), 300), "", "", rels, map[string]string{"word/media/p0.png": png})))
	if res, _, _, _ := b.call("convert_file", `{"path": "logo.docx", "save_as": "logo.html"}`); strings.Contains(res, "more aren't") || strings.Count(b.read(chatHome+"/logo.html"), "<img ") != 300 {
		t.Errorf("a logo 300 times: %s", res)
	}
}

// A Word file attached to a message, or in a collection of Docs, reads as read_file gives it.
func TestAttachedAndIndexedWordFilesReadTheSame(t *testing.T) {
	cell := func(words string) string { return `<w:tc><w:p>` + wordRun(words, "") + `</w:p></w:tc>` }
	body := wordPoint("1", "0", "Heading1", "Ending the lease") + wordPoint("1", "1", "", "Two months before.") +
		`<w:p>` + wordRun("5 × 10", "") + wordRun("6", `<w:vertAlign w:val="superscript"/>`) + wordRun(" cells", "") + `</w:p>` +
		`<w:tbl><w:tr>` + cell("Rent") + cell("900") + `</w:tr></w:tbl>`
	dir := t.TempDir()
	full := filepath.Join(dir, "lease.docx")
	if err := os.WriteFile(full, wordWith(t, body, listLevels("8", [3]string{"decimal", "%1"}, [3]string{"decimal", "%1.%2"})+listOfKind("1", "8", ""), "", "", nil), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "# 1 Ending the lease\n1.1 Two months before.\n5 × 10⁶ cells\n| Rent | 900 |\n"
	if x := readFacts(full, "lease.docx", 1000, func(string) bool { return false }); x.Words != want {
		t.Errorf("attached:\n%s", x.Words)
	}
	pages, err := readDocFile(context.Background(), full, dir)
	if err != nil || len(pages) != 1 || pages[0].Text != want {
		t.Errorf("in Docs: %v\n%v", err, pages)
	}
	if err := os.WriteFile(full, zipOf(t, map[string]string{"word/document.xml": "<w:docu"}), 0o600); err != nil {
		t.Fatal(err)
	}
	if x := readFacts(full, "lease.docx", 1000, func(string) bool { return false }); x.Words != "" || !strings.Contains(x.Warn, "couldn't be read") {
		t.Errorf("a broken one: %q, %q", x.Words, x.Warn)
	}
}
