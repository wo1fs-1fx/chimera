package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Titles that stand alone at the foot of a page are found in a PDF's own words: with a label or a year on their line, over
// two lines, a part's number too. A mention of one, a list of contents and a short section aren't.
func TestTitlesAtTheFootOfAPage(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("It was made by a small studio and sold well for years.\n", 6))
	var doc strings.Builder
	doc.WriteString("# Harbour Games\n\n## Contents\n")
	names := []string{"Harbour", "Harbour 2", "Harbour: The Long Night", "Harbour 2: Low Tide Remastered", "Credits", "Saltmarsh", "The Pier", "The Office"}
	for _, n := range names {
		fmt.Fprintf(&doc, "%s 2004\n", n)
	}
	for _, n := range names {
		body := long
		if n == "Credits" {
			body = "Made at home."
		}
		fmt.Fprintf(&doc, "### %s\nReleased 2004\n%s\n", n, body)
	}
	for name, c := range map[string]struct {
		pages []string
		want  string
	}{
		"alone, with a label and a year":   {[]string{long + "\nM A I N  G A M E Harbour 2 2005", "Released 2005\n" + long}, "1 Harbour 2"},
		"with letters set as one":          {[]string{long + "\nThe Oﬃce", long}, "1 The Office"},
		"over two lines":                   {[]string{long + "\nSPIN-OFF Harbour 2: Low Tide\nRemastered 2019\nReleased 2019", long}, "1 Harbour 2: Low Tide Remastered"},
		"a part's number":                  {[]string{long + "\nP A R T  I V", "PHONES AND TABLETS\n" + long, long + "\nChapter 12", long}, "1 Part IV, 3 Chapter 12"},
		"with its first lines":             {[]string{long + "\nHarbour 2\nReleased 2005 in all of Europe and in the rest of the world", long}, ""},
		"a mention":                        {[]string{long + "\nand the next year brought the second one, Harbour 2", long + "\nHarbour 2, which came later, sold more", long}, ""},
		"a list of contents":               {[]string{long + "\n1. Harbour 2004\n2. Harbour 2 2004\n3. Harbour: The Long Night 2004\n4. Saltmarsh 2004\n5. The Pier 2004", long}, ""},
		"such a list in two columns":       {[]string{long + "\n1. Harbour 2004 4. Saltmarsh 2004\n2. Harbour 2 2004 5. The Pier 2004\n3. Harbour: The Long Night 2004 6. Credits 2004\n7. The Office 2004", long}, ""},
		"after one that names others":      {[]string{long + "\nIt went on where Harbour 2 had ended and before Harbour: The Long Night,\nand the people of Saltmarsh and Harbour liked it.\nThe Pier", long}, "1 The Pier"},
		"a cover":                          {[]string{"Every game there was, with its pictures\nThe Pier", long}, ""},
		"a part's page":                    {[]string{"Part Two", long}, ""},
		"a section that's only so short":   {[]string{long + "\nCredits\nMade at home.", long}, ""},
		"the last page":                    {[]string{long, long + "\nHarbour 2"}, ""},
		"under one that begins as it does": {[]string{"Harbour 2003\nHarbour: The Long Night 2004\n" + long + "\nHarbour 2 2005", long, "Harbour 2 2005\n" + long + "\nHarbour", long}, "1 Harbour 2, 3 Harbour"},
		"said twice on its page":           {[]string{"Harbour 2 2005\n" + long + "\nHarbour 2", long}, ""},
	} {
		var got []string
		for _, f := range titlesAtTheFoot(doc.String(), footLines(c.pages)) {
			got = append(got, fmt.Sprint(f.page, " ", f.title))
		}
		if s := strings.Join(got, ", "); s != c.want {
			t.Errorf("%s: %q, want %q", name, s, c.want)
		}
	}
	// A line at the foot of many pages is passed over, with the page's number in it, also when a part's name is that line.
	feet := []string{long + "\nHarbour 2", long, long, long}
	for i := range feet {
		feet[i] += fmt.Sprintf("\nEvery game that was made in the harbour since 1987, with its pictures %d\nPart II", i+3)
	}
	if got := titlesAtTheFoot(doc.String(), footLines(feet)); len(got) != 1 || got[0] != (footTitle{1, "Harbour 2"}) {
		t.Errorf("above a page's running foot: %v", got)
	}
	for short, want := range map[string]int{long: 1, "None.": 0} { // two of one name: which of them it is can't be told
		if got := titlesAtTheFoot("### Notes\n"+long+"\n### Notes\n"+short, footLines([]string{long + "\nNotes", long})); len(got) != want {
			t.Errorf("one of two of that name, the other with %q: %v", shortLine(short, 20), got)
		}
	}
}

// A line that a page's end cuts in two is on both pages, or what can still be seen of it.
func TestLinesCutByAPagesEnd(t *testing.T) {
	page := func(n int) string { // each with words of its own
		return strings.Repeat(fmt.Sprintf("In the %s year it was sold in %d shops along the coast.\n", []string{"first", "second", "third", "fourth"}[n], 11*n+7), 4) + fmt.Sprintf("Its makers moved %d times, and that is all.", n+2)
	}
	for name, c := range map[string]struct {
		pages []string
		want  string
	}{
		"in two places":          {[]string{page(0) + "\nP U B L I S H E R  Harbour Works", "S H R Harbour Works\n" + page(1) + "\nPLATFORMS PC98", "PC98\n" + page(2)}, "[1 2]"},
		"mostly gone below":      {[]string{page(0) + "\nPLATFORMS Mi ft Wi d Pl St ti 4 Xb O ( l th", "PLATFORMS Microsoft Windows, PlayStation 4, Xbox One (plus the\n" + page(1)}, "[1]"},
		"one short one alone":    {[]string{page(0) + "\nPLATFORMS PC98", "PC98\n" + page(1), page(2)}, "[]"},
		"a page as it should be": {[]string{page(0), "Notes\n" + page(1), "The Pier\n" + page(2)}, "[]"},
		"under a running head":   {[]string{"Harbour Games 1\n" + page(0) + "\nPUBLISHER Harbour Works", "Harbour Games 2\nHarbour Works\n" + page(1), "Harbour Games 3\n" + page(2)}, "[1]"},
		"a form's lines":         {[]string{page(0) + "\nName and telephone\nName and telephone", "Name and telephone\nName and telephone\n" + page(1)}, "[]"},
		"one of them further up": {[]string{"Name and telephone\n" + page(0) + "\nName and telephone", "Name and telephone\n" + page(1)}, "[]"},
		"titles of their own":    {[]string{"Harbour Works", "Harbour Works\n" + page(1)}, "[]"},
		"a page without words":   {[]string{page(0), "", page(1)}, "[]"},
	} {
		if got := fmt.Sprint(linesCut(footLines(c.pages))); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// A model that made a PDF of a page of its own hears of them, in full once.
func TestAModelHearsOfTitlesLeftAtTheFoot(t *testing.T) {
	was := pdfRows
	defer func() { pdfRows = was }()
	long := strings.TrimSpace(strings.Repeat("It was made by a small studio and sold well for years.\n", 6))
	own := func(n int) string {
		return fmt.Sprintf("It has %d harbours of its own.\n", n) + long + fmt.Sprintf("\nIt was the %d. of them.", n)
	}
	pages := []string{own(1) + "\nSaltmarsh 2004", own(2), own(3) + "\nThe Pier", own(4)}
	var fails error
	pdfRows = func(ctx context.Context, dataDir, file string, from, to int, each func(pdfPage) bool) error {
		for i, p := range pages {
			if !each(pdfPage{Page: i + 1, Pages: len(pages), Text: p}) {
				break
			}
		}
		return fails
	}
	ts, _ := handsBench(t, nil)
	page := "<h1>Harbour Games</h1><h2>Saltmarsh</h2><p>" + long + "</p><h2>The Pier</h2><p>" + long + "</p>"
	for _, f := range []string{"book.html", "theirs.html", "book.pdf"} {
		if err := os.WriteFile(filepath.Join(ts.folder, f), []byte(page), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ts.wrote, ts.lastFile = map[string]string{"book.html": "x"}, "book.pdf"
	say := func(name string, a toolArgs) string { return ts.footWords(context.Background(), name, a) }
	book := toolArgs{Path: "book.html", SaveAs: "book.pdf"}
	first := say("convert_file", book)
	if !strings.HasPrefix(first, "\n[Chimera: 2 titles stand alone at the foot of a page, with what they're about on the next one: pages 1 “Saltmarsh” and 3 “The Pier”. In the page itself, put a title and the beginning") || !strings.HasSuffix(first, "over the page's end.]") {
		t.Errorf("it hears %q", first)
	}
	pages[2] = own(3)
	if got := say("convert_file", book); got != "\n[Chimera: a title stands alone at the foot of a page, with what it's about on the next one: page 1 “Saltmarsh”.]" {
		t.Errorf("the second time: %q", got)
	}
	if got := say("write_file", toolArgs{Path: "book.pdf", Content: "# Harbour Games\n\n## Saltmarsh\n" + long + "\n## The Pier\n" + long}); !strings.Contains(got, "page 1 “Saltmarsh”") {
		t.Errorf("of one written as Markdown: %q", got)
	}
	for what, got := range map[string]string{"the person's page": say("convert_file", toolArgs{Path: "theirs.html", SaveAs: "theirs.pdf"}), "no PDF": say("convert_file", toolArgs{Path: "book.html", SaveAs: "book.docx"}), "another tool": say("read_file", book)} {
		if got != "" {
			t.Errorf("%s: %q", what, got)
		}
	}
	pages[1], pages[2] = own(2)+"\nPUBLISHER Harbour Works", "Harbour Works\n"+own(3)
	if got := say("convert_file", book); !strings.HasPrefix(got, "\n[Chimera: the page's end cuts a line of text in two, its upper half on one page and its lower half on the next: at the foot of page 2. That comes from") || !strings.HasSuffix(got, "]\n[Chimera: a title stands alone at the foot of a page, with what it's about on the next one: page 1 “Saltmarsh”.]") {
		t.Errorf("a line cut in two: %q", got)
	}
	pages[0] = own(1)
	if got := say("convert_file", book); !strings.HasPrefix(got, "\n[Chimera: the page's end cuts") || strings.Count(got, "[Chimera") != 1 {
		t.Errorf("and that alone: %q", got)
	}
	pages[0], pages[1], pages[2] = own(1)+"\nSaltmarsh 2004", own(2), own(3)
	fails = errors.New("it can't be read")
	if got := say("convert_file", book); got != "" {
		t.Errorf("of a PDF that can't be read: %q", got)
	}
	fails, pages[0] = nil, own(1)
	if got := say("convert_file", book); got != "" {
		t.Errorf("with none there: %q", got)
	}
}

// A page's rows come as they stand on it, from its top down, where a PDF's own order has a title in a column of its own after
// all of the text beside it. What stands on one row comes from the left.
func TestAPagesRowsAreAsTheyStand(t *testing.T) {
	ts, _ := handsTools(t)
	pdfHelperIn(t, ts.app.dataDir)
	var lines []string
	for n := 1; n <= 20; n++ {
		lines = append(lines, fmt.Sprintf("Line %d of it.", n))
	}
	at := func(x, y int, s string) string { return fmt.Sprintf(") ' ET BT /F1 20 Tf 0 TL %d %d Td (%s", x, y, s) }
	lines = append(lines, at(420, 740-26*6, "Saltmarsh"), at(540, 740-26*6, "2004")) // beside its sixth line
	full := filepath.Join(ts.folder, "book.pdf")
	os.WriteFile(full, linesPDF([]string{"One"}, lines, []string{"Three"}, []string{"Four"}), 0o644)
	var got []string
	if err := pdfRows(context.Background(), ts.app.dataDir, full, 2, 3, func(p pdfPage) bool {
		got = append(got, fmt.Sprintf("%d:%s", p.Page, p.Text))
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1] != "3:Three" {
		t.Fatalf("pages 2 and 3: %q", got)
	}
	rows := strings.Split(got[0], "\n")
	if len(rows) != 20 || rows[0] != "2:Line 1 of it." || rows[5] != "Line 6 of it. Saltmarsh 2004" || rows[19] != "Line 20 of it." {
		t.Errorf("its rows: %q", rows)
	}
}

// With a real Chrome and macOS's PDF reader: a plain title goes to the next page with its text by itself, one in a box of its
// own stays behind and is told of.
func TestATitleStaysWithItsText(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here to make a PDF with")
	}
	ts, _ := handsBench(t, nil)
	if _, err := pdfReaderFor(context.Background(), ts.app.dataDir); err != nil {
		t.Skip("no PDF reader here: ", err)
	}
	make := func(name, title string) string {
		// Letter is 11 in high: with this much above it the title is the last thing that still fits on the first page.
		page := `<!doctype html><title>Harbour</title><style>@page { size: 8.5in 11in; margin: 1in; } * { margin: 0; } body { font: 12pt/18pt Helvetica, Arial, sans-serif; } .above { height: 8.55in; } h2 { font: 12pt/18pt Helvetica, Arial, sans-serif; } .box { overflow: hidden; position: relative; }</style>
<div class="above"><p>` + strings.Repeat("What came before it was a harbour with its people. ", 5) + `</p></div>` + title + "<div><p>" + strings.Repeat("The marsh was made by a small studio and sold well for years. ", 40) + "</p></div>"
		res, _, bad := toolCall(t, ts, "write_file", fmt.Sprintf(`{"path": %q, "content": %q}`, name+".html", page))
		if bad {
			t.Fatal(res)
		}
		if res, _, bad = toolCall(t, ts, "convert_file", fmt.Sprintf(`{"path": %q, "save_as": %q}`, name+".html", name+".pdf")); bad {
			t.Fatal(res)
		}
		return res
	}
	const plain, boxed = `<h2>Saltmarsh</h2>`, `<div class="box"><h2 style="float: left">Saltmarsh</h2><span style="float: right">2004</span></div>`
	if res := make("plain", plain); strings.Contains(res, "stands alone") || !strings.Contains(res, "2 pages") {
		t.Errorf("a plain title: %s", res)
	}
	if res := make("boxed", boxed); !strings.Contains(res, "[Chimera: a title stands alone at the foot of a page, with what it's about on the next one: page 1 “Saltmarsh”.") {
		t.Errorf("one in a box: %s", res)
	}
	if res := make("its own style", `<style>h2 { break-after: auto; }</style>`+plain); !strings.Contains(res, "page 1 “Saltmarsh”") {
		t.Errorf("the page's own style has the last word: %s", res)
	}
}
