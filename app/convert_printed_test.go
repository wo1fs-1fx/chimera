package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"
)

// A stray cell far off is printed beside the rest, not after thousands of empty rows and columns, and what a PDF
// can't hold is said before Chrome is asked.
func TestWhatOfASheetIsPrinted(t *testing.T) {
	was := paperRegion
	defer func() { paperRegion = was }()
	paperRegion = func() string { return "US" }
	n := func(s string) madeCell { return cellOf(s, false) }
	far := make([]madeCell, sheetColsMax)
	far[0], far[2], far[sheetColsMax-1] = n("a"), n("c"), n("7")
	rows := make([][]madeCell, 900_000)
	rows[0], rows[1], rows[4], rows[899_999] = far, []madeCell{n("2"), {}, {}, {}}, []madeCell{n("5")}, []madeCell{{}, {}, n("last")}
	var got []string
	for _, r := range closeUp(rows) {
		var line []string
		for _, c := range r {
			line = append(line, c.text)
		}
		got = append(got, strings.Join(line, "|"))
	}
	if s := strings.Join(got, "\n"); s != "a||c||||7\n2\n\n\n5\n\n\n\n||last" {
		t.Fatalf("%q", s)
	}
	page, err := sheetPage([]madeSheet{{name: "A", rows: rows}})
	if err != nil || len(page) > 5000 || strings.Count(page, "<td") != 9*7 || !strings.Contains(page, "size: 11in 8.5in") {
		t.Fatalf("%v, a page of %d letters, %d cells", err, len(page), strings.Count(page, "<td"))
	}
	grid := func(rows, cols int, word string) []madeSheet {
		r := make([]madeCell, cols)
		for i := range r {
			r[i] = n(word)
		}
		s := make([][]madeCell, rows)
		for i := range s {
			s[i] = r
		}
		return []madeSheet{{rows: s}}
	}
	for _, c := range []struct {
		sheets []madeSheet
		says   string
	}{
		{grid(6000, 10, "1"), "it has 6,000 rows of 10 columns, which is more than a PDF made here holds: .csv or .xlsx takes them all"},
		{grid(5800, 10, "1"), ""},
		{grid(3000, 10, strings.Repeat("words ", 9)), "it has 3,000 rows of 10 columns, which is more than a PDF made here holds: .csv or .xlsx takes them all"},
		{append(grid(5, 900, "1"), grid(5000, 5, "1")...), ""}, // a wide sheet doesn't make a long one wide
		{grid(20_001, 1, "1"), "it has 20,001 rows, and a PDF made here holds 20,000: .csv takes them all"},
		{grid(2, 1001, "1"), "it has 1,001 columns, and a PDF made here holds 1,000: .csv or .xlsx takes them all"},
	} {
		if _, err := sheetPage(c.sheets); fmt.Sprint(err) != firstNonEmpty(c.says, "<nil>") {
			t.Errorf("%d × %d: %v, not %q", len(c.sheets[0].rows), len(c.sheets[0].rows[0]), err, c.says)
		}
	}
	// A sheet of millions of cells is held in little: a formula's own things only where there's a formula.
	if n := unsafe.Sizeof(madeCell{}); n > 56 {
		t.Errorf("a cell takes %d bytes", n)
	}
	if r := csvRows("a,b,c,d,e\n1,2\n"); cap(r[0]) != 5 || cap(r[1]) != 2 {
		t.Errorf("rows of %d and %d take room for %d and %d", len(r[0]), len(r[1]), cap(r[0]), cap(r[1]))
	}
	c := &converting{ctx: context.Background(), dir: t.TempDir(), ext: ".md"}
	many := filepath.Join(c.dir, "many.csv")
	if err := os.WriteFile(many, []byte(strings.Repeat(strings.Repeat("1,", 999)+"1\n", 2*sheetCellsMax/1000+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	c.src = []srcFile{{full: many, name: "many.csv", ext: ".csv", kind: fileSheet}}
	if _, err := c.sheets(0); err == nil || err.Error() != "`many.csv` holds more than can be worked on here" {
		t.Errorf("%v", err)
	}
}

// inChrome shows a page as it's printed and asks it something.
func inChrome(t *testing.T, page, ask string, into any) {
	t.Helper()
	r, why := startPageRig(context.Background(), true)
	if why != "" {
		t.Fatal(why)
	}
	defer r.stop()
	defer r.cur.Store(nil)
	if _, err := r.show(context.Background(), page, "", ""); err != nil {
		t.Fatal(err)
	}
	res, err := r.cc.call(context.Background(), "Runtime.evaluate", map[string]any{"expression": "JSON.stringify(" + ask + ")", "returnByValue": true})
	var out struct {
		Result struct{ Value string }
	}
	if err != nil || json.Unmarshal(res, &out) != nil || json.Unmarshal([]byte(out.Result.Value), into) != nil {
		t.Fatalf("%v: %s", err, res)
	}
}

// Each page of a long sheet is a table of its own, with the headings over it and columns as wide as in the others:
// one table over all the pages took gigabytes. And the paper is as wide as the widest sheet.
func TestALongSheetIsPrintedPageByPage(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	was := paperRegion
	defer func() { paperRegion = was }()
	paperRegion = func() string { return "US" }
	var long, short strings.Builder
	long.WriteString("Name,Said,Paid\n")
	for i := range 300 {
		fmt.Fprintf(&long, "Row %d,%s,$%d.50\n", i+1, strings.Repeat("some words ", i%23), i)
	}
	short.WriteString("What,Cost\nFuel,9\nTape,5\n")
	sheets := []madeSheet{{name: "Long", rows: csvRows(strings.TrimSpace(long.String()))}, {name: "Short", rows: csvRows(strings.TrimSpace(short.String()))}}
	for i := range sheets {
		sheets[i].head = headed(sheets[i].rows)
	}
	page, err := sheetPage(sheets)
	if err != nil {
		t.Fatal(err)
	}
	var got []struct {
		Rows       []string
		Cols       []float64
		Top, Tall  float64
		Head, Next bool
	}
	inChrome(t, page, `[...document.querySelectorAll("table")].map((t) => ({ rows: [...t.rows].map((r) => r.cells[0].textContent), cols: [...t.rows[0].cells].map((c) => c.getBoundingClientRect().width),
 top: t.getBoundingClientRect().top - t.parentNode.getBoundingClientRect().top, tall: t.getBoundingClientRect().height, head: !!t.tHead, next: t.style.breakBefore === "page" }))`, &got)
	if len(got) < 5 {
		t.Fatalf("%d tables", len(got))
	}
	pages, at := len(got)-1, 0
	for i, g := range got[:pages] {
		if !g.Head || g.Next != (i > 0) || g.Rows[0] != "Name" || g.Tall > 960 || i == 0 && g.Top+g.Tall > 960 || fmt.Sprint(g.Cols) != fmt.Sprint(got[0].Cols) {
			t.Errorf("page %d: %v", i+1, g)
		}
		for _, r := range g.Rows[1:] {
			if at++; r != fmt.Sprintf("Row %d", at) {
				t.Fatalf("page %d has %s, not row %d", i+1, r, at)
			}
		}
	}
	if at != 300 || strings.Join(got[pages].Rows, " ") != "What Fuel Tape" {
		t.Fatalf("%d rows, then %q", at, got[pages].Rows)
	}
	d, err := (&docMaker{ctx: context.Background()}).printPage(page, "", "")
	if err != nil || d.is != fmt.Sprintf("a PDF of %d pages", len(got)) || math.Abs(pageWide(d.data)-8.5) > 0.01 {
		t.Fatalf("%v, %d tables on %s, %.2f inches wide", err, len(got), d.is, pageWide(d.data))
	}
}

func TestAWideTableIsPrintedWhole(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	was := paperRegion
	defer func() { paperRegion = was }()
	months := func(cols int, line, sep, end string) string {
		var b strings.Builder
		for r := range 4 {
			for k := range cols {
				b.WriteString(sep)
				if r == 0 {
					fmt.Fprintf(&b, "Month%dx", k+1)
				} else {
					fmt.Fprintf(&b, "$%d003007.50", r)
				}
			}
			b.WriteString(end)
			if r == 0 {
				b.WriteString(line)
			}
		}
		return b.String()
	}
	csv := func(cols int) string { return strings.ReplaceAll(months(cols, "", ",", "\n"), "\n,", "\n")[1:] }
	md := func(cols int) string {
		return "# Sold\n\nThe year.\n\n" + months(cols, strings.Repeat("|---", cols)+"|\n", "|", "|\n")
	}
	for _, c := range []struct {
		name, region, words string
		cols                int
		wide                float64 // inches, 0 as wide as it takes
		says                string
	}{
		{"six.csv", "US", csv(6), 6, 8.5, ""},
		{"year.csv", "US", csv(12), 12, 11, ""},
		{"two years.csv", "US", csv(24), 24, 11, ""}, // a little too wide: smaller letters
		{"two years.csv", "DE", csv(24), 24, 11.69, ""},
		{"many.csv", "US", csv(60), 60, 0, "inches wide, so that every column is in them"},
		{"year.md", "US", md(12), 12, 8.5, ""},
		{"many.md", "DE", md(40), 40, 8.27, ""},
	} {
		t.Run(fmt.Sprint(c.name, " in ", c.region), func(t *testing.T) {
			paperRegion = func() string { return c.region }
			b := newDeskBench(t)
			pdfHelperIn(t, b.a.dataDir)
			b.put(chatHome+"/"+c.name, c.words)
			res, _, bad, _ := b.convert(`{"path": "` + c.name + `", "save_as": "out.pdf"}`)
			wide := pageWide([]byte(b.read(chatHome + "/out.pdf")))
			if bad || !strings.Contains(res, "a PDF of 1 page") || !strings.Contains(res, c.says) || c.says == "" && strings.Contains(res, "inches") {
				t.Fatalf("%s", res)
			}
			if c.wide > 0 && math.Abs(wide-c.wide) > 0.02 || c.wide == 0 && (wide < 20 || !strings.Contains(res, fmt.Sprintf("Its pages are %.0f inches wide", wide))) {
				t.Errorf("%.2f inches wide: %s", wide, res)
			}
			b.convert(`{"path": "out.pdf", "save_as": "out.txt"}`)
			words := b.read(chatHome + "/out.txt")
			for k := range c.cols {
				if !strings.Contains(words, fmt.Sprintf("Month%dx", k+1)) {
					t.Fatalf("month %d isn't in it: %s", k+1, words)
				}
			}
			if n := strings.Count(words, "3003007.50"); n != c.cols {
				t.Errorf("its last row has %d of %d sums", n, c.cols)
			}
		})
	}
	t.Run("a document as it's written", func(t *testing.T) {
		b := newDeskBench(t)
		pdfHelperIn(t, b.a.dataDir)
		if res, _, bad, _ := b.call("write_file", `{"path": "sold.pdf", "content": `+string(jsonString(md(12)))+`}`); bad {
			t.Fatal(res)
		}
		b.convert(`{"path": "sold.pdf", "save_as": "sold.txt"}`)
		if words := b.read(chatHome + "/sold.txt"); !strings.Contains(words, "Month12x") || strings.Count(words, "3003007.50") != 12 {
			t.Fatalf("%s", words)
		}
	})
}

// A page that asks for ever more memory is ended before it has the computer's.
func TestAPageThatTakesTooMuchMemory(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	was := printMemory
	defer func() { printMemory = was }()
	b := newDeskBench(t)
	b.put(chatHome+"/hungry.html", `<!doctype html><p>Words</p><script>
const kept = [];
for (let i = 0; i < 6; i++) { kept.push(new Uint8Array(5e7).fill(i)); for (const t = Date.now(); Date.now() - t < 300;); }
</script>`)
	for _, ext := range []string{"pdf", "png"} {
		printMemory = 200 << 20 // less than a Chrome takes for nothing
		res, _, bad, _ := b.convert(`{"path": "hungry.html", "save_as": "hungry.` + ext + `"}`)
		if !bad || !strings.Contains(res, "wasn't made: the hidden Chrome took over 200 MB of memory for it, so it was stopped: make it in smaller parts") {
			t.Errorf("%s: %s", ext, res)
		}
		printMemory = was
		if res, _, bad, _ := b.convert(`{"path": "hungry.html", "save_as": "hungry.` + ext + `"}`); bad {
			t.Errorf("%s, with room: %s", ext, res)
		}
	}
}
