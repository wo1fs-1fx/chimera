package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Tables in a PDF's own text (pdf_read.swift, ownWords): PDFKit runs their cells together or gives them in
// blocks, and Chimera puts that right by where the page draws its letters. The PDFs here are made by hand, and
// what's in them is made up.

// pdfCell is words at a place on the page: x is their left edge, or, for an amount that's right-aligned, their right one.
type pdfCell struct {
	x, y  float64
	text  string
	right bool
}

// drawnCells draws them in 12-point Helvetica. even: each digit says for itself what it is (ActualText), as
// Chrome prints digits set evenly spaced ("font-variant-numeric: tabular-nums") in some typefaces.
func drawnCells(even bool, cells ...pdfCell) string { return turnedCells(even, 0, cells...) }

// turnedCells draws them for a page that's shown turned by 0 or 90 degrees.
func turnedCells(even bool, turned int, cells ...pdfCell) string {
	var b strings.Builder
	for _, c := range cells {
		x := c.x
		if c.right {
			for _, r := range c.text { // digits, commas, dots and $
				if r == ',' || r == '.' {
					x -= 0.278 * 12
				} else {
					x -= 0.556 * 12
				}
			}
		}
		at := fmt.Sprintf("1 0 0 1 %.2f %.2f", x, c.y)
		if turned == 90 {
			at = fmt.Sprintf("0 1 -1 0 %.2f %.2f", 612-c.y, x)
		}
		fmt.Fprintf(&b, "BT /F1 12 Tf %s Tm ", at)
		for _, r := range c.text {
			if even && r >= '0' && r <= '9' {
				fmt.Fprintf(&b, "/Span << /ActualText (%c) >> BDC (%c) Tj EMC ", r, r)
			} else {
				fmt.Fprintf(&b, "(%c) Tj ", r)
			}
		}
		b.WriteString("ET\n")
	}
	return b.String()
}

// linesAt is lines of writing, one under the other from a place on.
func linesAt(x, y, lead float64, lines ...string) (cells []pdfCell) {
	for i, l := range lines {
		cells = append(cells, pdfCell{x: x, y: y - lead*float64(i), text: l})
	}
	return cells
}

// pdfText is the first page's text as the reader gives it: to read_file and Docs, and to a search, which are the same.
func pdfText(t *testing.T, data string, pdf []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "page.pdf")
	if err := os.WriteFile(file, pdf, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var read, searched string
	if err := pdfPages(ctx, data, file, func(p pdfPage) bool { searched = p.Text; return false }, "text"); err != nil {
		t.Fatal(err)
	}
	if err := readPDFPages(ctx, data, file, 1, 1, func(p pdfPage) bool { read = p.Text; return true }); err != nil {
		t.Fatal(err)
	}
	if read != searched {
		t.Errorf("read_file gets %q, a search %q", read, searched)
	}
	return read
}

// pdfStands is the first page's text as it stands on it, a line for each of its rows, with one space between two words.
func pdfStands(t *testing.T, data string, pdf []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "page.pdf")
	if err := os.WriteFile(file, pdf, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var rows []string
	if err := pdfRows(ctx, data, file, 1, 1, func(p pdfPage) bool {
		for _, l := range strings.Split(p.Text, "\n") {
			rows = append(rows, strings.Join(strings.Fields(l), " "))
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	return strings.Join(rows, "\n")
}

// The cells of a table's row stay apart where PDFKit leaves the spaces between them out: "BL-450345 ft boom
// lift3108902,180". Also on a page that's shown turned, and in what a model is told each page begins and ends with.
func TestAPDFTablesCellsStayApart(t *testing.T) {
	data := t.TempDir()
	pdfHelperIn(t, data)
	rows := [][]string{
		{"BL-4503", "45 ft boom lift", "310", "890", "2,180", "Nov 23"},
		{"LT-0306", "Light tower, four lamps", "95", "260", "640", "Dec 4"},
		{"SK-7712", "Skid steer 4", "7", "8", "1,009", "Jan 1"},
	}
	var cells []pdfCell
	var want []string
	for i, r := range rows {
		y := 500 - 24*float64(i)
		cells = append(cells, pdfCell{x: 60, y: y, text: r[0]}, pdfCell{x: 130, y: y, text: r[1]}, pdfCell{x: 340, y: y, text: r[2], right: true},
			pdfCell{x: 400, y: y, text: r[3], right: true}, pdfCell{x: 470, y: y, text: r[4], right: true}, pdfCell{x: 490, y: y, text: r[5]})
		want = append(want, strings.Join(r, " "))
	}
	for _, even := range []bool{true, false} {
		for _, turned := range []int{0, 90} {
			page := pdfPageOf(turnedCells(even, turned, cells...), turned, "")
			if got := pdfText(t, data, page); got != strings.Join(want, "\n") {
				t.Errorf("digits that say what they are %v, turned by %d: %q", even, turned, got)
			}
			if got := pdfStands(t, data, page); turned == 0 && got != strings.Join(want, "\n") {
				t.Errorf("as they stand, digits that say what they are %v: %q", even, got)
			}
		}
	}
}

// A table comes row by row where PDFKit gives all of its names and then all of its amounts: names that take two
// lines, with the amounts level with the first, the second or between; a last row with no price; a table that was
// drawn column by column, and one with writing beside it, which stays as it is.
func TestAPDFTableComesRowByRow(t *testing.T) {
	data := t.TempDir()
	pdfHelperIn(t, data)
	names := [][]string{{"Boom lift, diesel, rough terrain", "tires, two people"}, {"Light tower, four lamps, towed", "behind a pickup"}, {"Excavator with a thumb", "and two buckets"}, {"Telehandler"}}
	amounts := [][]string{{"310", "890", "2,180"}, {"95", "260", "640"}, {"275", "815", "1,990"}, {"330", "940", "2,310"}}
	table := func(level float64, priced int) (cells []pdfCell, want string) {
		y := 700.0
		for i, n := range names {
			cells = append(cells, linesAt(60, y, 14, n...)...)
			row := strings.Join(n, " ")
			for k, a := range amounts[i] {
				if i < priced {
					cells = append(cells, pdfCell{x: 420 + 60*float64(k), y: y - level*float64(len(n)-1), text: a, right: true})
					row += " " + a
				}
			}
			want += row + "\n"
			y -= 10 + 14*float64(len(n))
		}
		return cells, strings.TrimSpace(want)
	}
	for name, level := range map[string]float64{"the first line": 0, "the middle": 7, "the last line": 14} {
		for _, priced := range []int{4, 3} {
			cells, want := table(level, priced)
			if got := pdfText(t, data, pdfOf(drawnCells(false, cells...))); got != want {
				t.Errorf("amounts level with %s, %d rows of 4 with a price:\n%s", name, priced, got)
			}
		}
		// with digits that say what they are, PDFKit gives some of these in the rows' order, but run together
		cells, want := table(level, 4)
		if got := pdfText(t, data, pdfOf(drawnCells(true, cells...))); strings.Join(strings.Fields(got), " ") != strings.Join(strings.Fields(want), " ") {
			t.Errorf("amounts level with %s, digits that say what they are:\n%s", name, got)
		}
	}

	writing := []string{"The prices are for a day and a", "week. They hold until the end of", "the month, and fuel is no part of", "them. A driver costs $95 an hour,", "and 4 hours are the least."}
	rows := [][]string{{"Boom lift", "310", "890"}, {"Light tower", "95", "260"}, {"Excavator", "275", "815"}, {"Telehandler", "330", "940"}, {"Skid steer", "185", "540"}}
	want := "Boom lift 310 890\nLight tower 95 260\nExcavator 275 815\nTelehandler 330 940\nSkid steer 185 540"
	columns := func(left float64) (cells []pdfCell) {
		for k, x := range []float64{0, 160, 210} {
			for i, r := range rows {
				cells = append(cells, pdfCell{x: left + x, y: 700 - 18*float64(i), text: r[k], right: k > 0})
			}
		}
		return cells
	}
	if got := pdfText(t, data, pdfOf(drawnCells(false, columns(60)...))); got != want {
		t.Errorf("drawn column by column:\n%s", got)
	}
	if got := pdfText(t, data, pdfOf(drawnCells(false, append(columns(60), linesAt(330, 700, 18, writing...)...)...))); got != want+"\n"+strings.Join(writing, "\n") {
		t.Errorf("with writing on its right:\n%s", got)
	}
	if got := pdfText(t, data, pdfOf(drawnCells(false, append(linesAt(60, 700, 18, writing...), columns(330)...)...))); got != strings.Join(writing, "\n")+"\n"+want {
		t.Errorf("with writing on its left:\n%s", got)
	}
}

// A list's numbers stand with their items where PDFKit gives the numbers first ("1. 2. 3."), as it does for what
// Safari prints; and a list and what's beside it, writing or another list, don't get into each other's lines.
func TestAPDFListsNumbersStandWithTheirItems(t *testing.T) {
	data := t.TempDir()
	pdfHelperIn(t, data)
	list := func(x float64, items ...[]string) (cells []pdfCell, want string) {
		y := 700.0
		for i, it := range items {
			cells = append(cells, pdfCell{x: x, y: y, text: fmt.Sprintf("%d.", i+1)})
			want += fmt.Sprintf("%d. %s\n", i+1, strings.Join(it, " "))
			y -= 16*float64(len(it)) + 8
		}
		y = 700
		for _, it := range items {
			cells = append(cells, linesAt(x+24, y, 16, it...)...)
			y -= 16*float64(len(it)) + 8
		}
		return cells, strings.TrimSpace(want)
	}
	left, wantLeft := list(60, []string{"Check the oil and the coolant", "before the engine is started."}, []string{"Walk around the machine once."},
		[]string{"Lower the boom, set the brake", "and take the key out."}, []string{"Call the yard when it is loaded."})
	right, wantRight := list(330, []string{"Prices hold until the end", "of the month."}, []string{"Fuel is not part of them."}, []string{"A deposit is due", "with the first order."})
	writing := []string{"The yard is open from six to four.", "Outside these hours a driver can be", "called, and the call is charged by", "the hour. Two people are needed to", "load a tower, one to load a pump."}
	for name, c := range map[string]struct {
		cells []pdfCell
		want  string
	}{
		"alone":                {left, wantLeft},
		"beside writing":       {append(left[:len(left):len(left)], linesAt(330, 700, 16, writing...)...), wantLeft + "\n" + strings.Join(writing, "\n")},
		"beside another":       {append(left[:len(left):len(left)], right...), wantLeft + "\n" + wantRight},
		"drawn after its text": {append(left[4:len(left):len(left)], left[:4]...), wantLeft},
	} {
		if got := pdfText(t, data, pdfOf(drawnCells(false, c.cells...))); got != c.want {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}

// What PDFKit gives right stays as it gives it: writing in two columns, an invoice, two price lists side by side, a
// raised number, letters set apart. And a drawing that draws itself is no trouble.
func TestAPDFsOtherWordsStayAsTheyAre(t *testing.T) {
	data := t.TempDir()
	pdfHelperIn(t, data)
	left := []string{"The yard rents machines by the day,", "the week and the month. A day has", "eight hours, and 310 hours a month", "are counted as 40 days. Anything", "over that is charged by the hour."}
	right := []string{"Machines come with a full tank and", "go back with one. A driver costs", "$95 an hour, and at least 4 hours", "are charged. Bring the machine back", "clean: washing it costs $120."}
	invoice := []pdfCell{{x: 60, y: 716, text: "12 Harbor Road"}, {x: 60, y: 702, text: "Mill Creek"}, {x: 400, y: 716, text: "Invoice 4471"}, {x: 400, y: 702, text: "Nov 23, 2026"},
		{x: 60, y: 650, text: "Item"}, {x: 394, y: 650, text: "Days"}, {x: 496, y: 650, text: "Amount"}}
	for i, r := range [][]string{{"45 ft boom lift", "3", "$930.00"}, {"Light tower", "5", "$475.00"}, {"Trench roller", "2", "$240.00"}} {
		y := 630 - 20*float64(i)
		invoice = append(invoice, pdfCell{x: 60, y: y, text: r[0]}, pdfCell{x: 420, y: y, text: r[1], right: true}, pdfCell{x: 540, y: y, text: r[2], right: true})
	}
	for i, r := range [][]string{{"Subtotal", "$1,645.00"}, {"Tax", "$131.60"}, {"Total", "$1,776.60"}} {
		invoice = append(invoice, pdfCell{x: 380, y: 570 - 20*float64(i), text: r[0]}, pdfCell{x: 540, y: 570 - 20*float64(i), text: r[1], right: true})
	}
	prices := func(x float64, rows ...[]string) (cells []pdfCell) {
		for i, r := range rows {
			cells = append(cells, pdfCell{x: x, y: 700 - 20*float64(i), text: r[0]}, pdfCell{x: x + 200, y: 700 - 20*float64(i), text: r[1], right: true})
		}
		return cells
	}
	for name, c := range map[string]struct{ draw, want string }{
		"two columns": {drawnCells(false, append(linesAt(60, 700, 15, left...), linesAt(320, 700, 15, right...)...)...), strings.Join(append(left[:5:5], right...), "\n")},
		"an invoice": {drawnCells(false, invoice...), "12 Harbor Road\nMill Creek\nInvoice 4471\nNov 23, 2026\nItem Days Amount\n45 ft boom lift 3 $930.00\nLight tower 5 $475.00\nTrench roller 2 $240.00\n" +
			"Subtotal $1,645.00\nTax $131.60\nTotal $1,776.60"},
		"two price lists": {drawnCells(false, append(prices(60, []string{"Boom lift", "310"}, []string{"Light tower", "95"}, []string{"Excavator", "275"}), prices(330, []string{"Skid steer", "185"}, []string{"Water truck", "240"}, []string{"Pump", "65"})...)...),
			"Boom lift 310\nLight tower 95\nExcavator 275\nSkid steer 185\nWater truck 240\nPump 65"},
		"a raised number":   {"BT /F1 12 Tf 60 700 Td (The plate covers 12 m) Tj /F1 7 Tf 5 Ts (2) Tj 0 Ts /F1 12 Tf ( and weighs 310 kg.) Tj ET\n", "The plate covers 12 m2 and weighs 310 kg."},
		"letters set apart": {"BT /F1 16 Tf 9 Tc 60 700 Td (INVOICE) Tj ET BT /F1 12 Tf 0 Tc 60 670 Td (Number 4471 of Nov 23) Tj ET\n", "I N V O I C E\nNumber 4471 of Nov 23"},
	} {
		if got := pdfText(t, data, pdfOf(c.draw)); got != c.want {
			t.Errorf("%s:\n%s", name, got)
		}
	}
	itself := drawnCells(true, pdfCell{x: 60, y: 700, text: "Boom lift"}, pdfCell{x: 400, y: 700, text: "310", right: true}, pdfCell{x: 460, y: 700, text: "890", right: true}) + "/X0 Do\n"
	if got := pdfText(t, data, pdfPageOf(itself, 0, "/X0 Do")); got != "Boom lift 310 890" {
		t.Errorf("a drawing that draws itself: %q", got)
	}
}

// What an earlier Chimera read of a PDF, its amounts run together, isn't used again: read_file reads the PDF anew,
// and so does Index again in Docs, though it's the same file.
func TestPDFsAnEarlierChimeraReadAreReadAgain(t *testing.T) {
	o := newDocsOllama(t)
	a := docsApp(t, o)
	pdfHelperIn(t, a.dataDir)
	dir := filepath.Join(t.TempDir(), "Rates")
	page := pdfOf(drawnCells(true, pdfCell{x: 60, y: 700, text: "Boom lift"}, pdfCell{x: 340, y: 700, text: "310", right: true}, pdfCell{x: 400, y: 700, text: "890", right: true}))
	writeFiles(t, dir, map[string]string{"rates.pdf": string(page), "notes.txt": "Grease the digger's pins every ten hours of work.\n"})
	earlier := func() { // the words as they were kept then
		w := &pdfWords{V: "0123456789ab", Sum: fileSum(filepath.Join(dir, "rates.pdf")), Pages: 1, Read: []pdfPage{{Page: 1, Pages: 1, Text: "Boom lift310890"}}}
		w.save(a.dataDir)
	}
	earlier()
	ts := &toolSet{app: a, engine: "Fake Flash", folder: dir, set: toolSetPDF}
	if res, _, bad := toolCall(t, ts, "read_file", `{"path": "rates.pdf"}`); bad || !strings.HasSuffix(res, "\nBoom lift 310 890") {
		t.Errorf("read_file: %q", res)
	}

	c, err := a.docs.Add("", []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	waitIndexed(t, a)
	earlier()
	// the index as it was then: the words run together, and no word of how the PDF was read
	index := filepath.Join(a.dataDir, "docs", c.ID)
	for name, change := range map[string][2]string{"passages.jsonl": {"Boom lift 310 890", "Boom lift310890"}, "files.json": {`,"read":1`, ""}} {
		b, err := os.ReadFile(filepath.Join(index, name))
		if err != nil || strings.Count(string(b), change[0]) != 1 {
			t.Fatalf("%s: %v %s", name, err, b)
		}
		if err := os.WriteFile(filepath.Join(index, name), []byte(strings.Replace(string(b), change[0], change[1], 1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	n := o.embeds()
	if err := a.docs.Index(c.ID); err != nil {
		t.Fatal(err)
	}
	waitIndexed(t, a)
	b, _ := os.ReadFile(filepath.Join(index, "files.json"))
	var files map[string]docFileRec
	if err := json.Unmarshal(b, &files); err != nil || files[filepath.Join(dir, "rates.pdf")].Read != 1 || files[filepath.Join(dir, "notes.txt")].Read != 0 {
		t.Errorf("how they were read: %v %s", err, b)
	}
	if o.embeds() != n+1 || !strings.Contains(o.embedded[n], "Boom lift 310 890") {
		t.Errorf("%d read anew: %q", o.embeds()-n, o.embedded[n:])
	}
}
