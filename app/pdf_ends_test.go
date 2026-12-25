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

func TestLettersThatStandApart(t *testing.T) {
	for l, want := range map[string]string{
		"P A R T  I I I":                       "PARTIII",
		"M A I N S E R I E S Call of Harbours": "MAINSERIES Call of Harbours",
		"a b c":                                "a b c",
		"Part V · Remasters":                   "Part V · Remasters",
		"":                                     "",
	} {
		if got := spacedOut(l); got != want {
			t.Errorf("%q: %q, want %q", l, got, want)
		}
	}
}

// Beside a sheet of a document's pages a model reads how each begins and ends, and how far down it's filled.
func TestWhatStandsOnEachPage(t *testing.T) {
	was := pdfRows
	defer func() { pdfRows = was }()
	text := map[int]string{
		3: "P A R T V · Remasters\n1. Harbour Classic 2009\nIt was made again for the machines of its day, with a new harbour and all of its people, and sold well.",
		4: "Harbour 2",
		5: "",
		6: "Not on a sheet",
		7: "The Pier\nThe end.",
	}
	asked, fails := "", error(nil)
	pdfRows = func(ctx context.Context, dataDir, file string, from, to int, each func(pdfPage) bool) error {
		asked = fmt.Sprintf("%d to %d", from, to)
		for n := from; n <= to; n++ {
			if !each(pdfPage{Page: n, Text: text[n]}) {
				break
			}
		}
		return fails
	}
	sheets := []pageSheet{{pages: []int{3, 4}, down: []float64{0.834, 0.1}}, {pages: []int{5, 7}, down: []float64{1, 0.5}}}
	want := "\nWhat each of these pages begins and ends with, and how far down it is filled:" +
		"\n3: “PARTV · Remasters” to “…new harbour and all of its people, and sold well.”, 83%\n4: “Harbour 2”, 10%\n7: “The Pier” to “The end.”, 50%"
	got := pagesSaid(context.Background(), "", "", sheets)
	if i := strings.Index(got, "to “…"); asked != "3 to 7" || i < 0 || !strings.HasPrefix(got, want[:strings.Index(want, "“…")]) || !strings.HasSuffix(got, want[strings.Index(want, "harbour and all"):]) {
		t.Errorf("asked %s: %s\nwant %s", asked, got, want)
	}
	if got := pagesSaid(context.Background(), "", "", []pageSheet{{pages: []int{3}, down: []float64{1}}}); got != "" {
		t.Errorf("one page, whose words it sees: %q", got)
	}
	if got := pagesSaid(context.Background(), "", "", []pageSheet{{pages: []int{5, 8}, down: []float64{1, 1}}}); got != "" {
		t.Errorf("a scan's: %q", got)
	}
	fails = errors.New("it can't be read")
	if got := pagesSaid(context.Background(), "", "", sheets); got != "" {
		t.Errorf("one that can't be read: %q", got)
	}
	fails = nil
	long := pageSheet{}
	for n := 1; n <= 60; n++ {
		text[n], long.pages, long.down = fmt.Sprintf("Page %d of it", n), append(long.pages, n), append(long.down, 1)
	}
	if got := pagesSaid(context.Background(), "", "", []pageSheet{long}); strings.Count(got, "\n") != endsMost+1 || !strings.HasSuffix(got, "\n45: “Page 45 of it”, 100%") {
		t.Errorf("of sixty: %s", got)
	}
}

// The model that leads reads it with look_at, and so does one a job shows a document to.
func TestPagesAreShownWithWhatStandsOnThem(t *testing.T) {
	ts, _ := handsTools(t)
	pdfHelperIn(t, ts.app.dataDir)
	book := linesPDF([]string{"Harbour Games", "by its people"}, []string{"The first game", "It was sold in 9 shops"}, []string{"The second game", "It was sold in 11 shops"})
	os.WriteFile(filepath.Join(ts.folder, "book.pdf"), book, 0o644)
	const second = "\n2: “The first game” to “It was sold in 9 shops”, "
	if res, _, bad := toolCall(t, ts, "look_at", `{"path": "book.pdf", "pages": "all"}`); bad || !strings.Contains(res, "begins and ends with") || !strings.Contains(res, second) {
		t.Errorf("the lead: %s", res)
	}
	_, words, err := ts.jobShows(context.Background(), []jobSight{{rel: "book.pdf", kind: "pdf"}})
	if err != nil || !strings.Contains(words, "`book.pdf` has 3 pages.\nWhat each") || !strings.Contains(words, second) {
		t.Errorf("a job: %v %s", err, words)
	}
}
