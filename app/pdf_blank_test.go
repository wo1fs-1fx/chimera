package main

import (
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// drawnPage is a drawn page on a ground that may change from top to bottom, with lines of words down to end (of 1), a rule
// down its side and a number at its foot.
func drawnPage(end float64, top, bottom int) image.Image {
	const w, h = 124, 160
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		g := uint8(top + (bottom-top)*y/h)
		for x := range w {
			g := g - uint8(12*x/w) // a little darker to the right
			img.Set(x, y, color.NRGBA{g, g, g, 255})
		}
		ink := color.NRGBA{255 - g, 255 - g, 255 - g, 255}
		img.Set(6, y, ink)
		if y%4 == 1 && float64(y) < end*h || y == h-4 {
			for x := 50; x < 70; x += 2 {
				img.Set(x, y, ink)
			}
		}
	}
	return img
}

// Where a page's content ends: its number, a rule down its side and its own colour are none.
func TestWhereAPagesContentEnds(t *testing.T) {
	for _, c := range []struct {
		img      image.Image
		from, to float64
	}{
		{drawnPage(0.95, 255, 255), 0.97, 1},
		{drawnPage(0.5, 255, 255), 0.48, 0.56},
		{drawnPage(0.3, 20, 70), 0.28, 0.35}, // a dark one that gets lighter
		{drawnPage(0, 255, 255), 0, 0},
		{image.NewNRGBA(image.Rect(0, 0, 3, 3)), 1, 1},
	} {
		if got := contentEnds(c.img); got < c.from || got > c.to {
			t.Errorf("it ends at %.2f, want %.2f to %.2f", got, c.from, c.to)
		}
	}
	for pages, want := range map[string]string{"3 4 10 11 12 13 20": "3, 4, 10 to 13 and 20", "7": "7", "2 3 4": "2 to 4", "": ""} {
		var ns []int
		for _, f := range strings.Fields(pages) {
			n := 0
			for _, r := range f {
				n = n*10 + int(r-'0')
			}
			ns = append(ns, n)
		}
		if got := pagesInWords(ns); got != want {
			t.Errorf("%s: %q, want %q", pages, got, want)
		}
	}
}

// A model that made a document of its own hears which of its pages are left half empty, in full once.
func TestAModelHearsOfPagesLeftHalfEmpty(t *testing.T) {
	was := pdfDrawn
	defer func() { pdfDrawn = was }()
	ends, broken := []float64{0.3, 0.9, 0.4, 0.5, 0.55, 0.9, 0.95, 0.56, 0.9, 0.2}, 0
	pdfDrawn = func(ctx context.Context, dataDir, file string, page, px int) (image.Image, int, error) {
		if page == broken {
			return nil, len(ends), errors.New("it can't")
		}
		return drawnPage(ends[page-1], 255, 255), len(ends), nil
	}
	ts, _ := handsBench(t, nil)
	for _, f := range []string{"book.html", "theirs.html", "book.pdf", "book.docx"} {
		if err := os.WriteFile(filepath.Join(ts.folder, f), []byte("<p>x</p>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ts.wrote, ts.lastFile = map[string]string{"book.html": "x"}, "book.pdf"
	say := func(from, to string) string {
		return ts.blankWords(context.Background(), "convert_file", toolArgs{Path: from, SaveAs: to})
	}
	first := say("book.html", "book.pdf")
	if !strings.HasPrefix(first, "\n[Chimera: 4 of its 10 pages are blank for more than a third, from their last line down (3 to 5 and 8), which looks unfinished. It usually comes from") || !strings.HasSuffix(first, "can stay.]") {
		t.Errorf("it hears %q", first)
	}
	if got := say("runs/3/out/book.html", "book.pdf"); got != "\n[Chimera: 4 of its 10 pages are blank for more than a third, from their last line down (3 to 5 and 8).]" {
		t.Errorf("the second time, of what its script made: %q", got)
	}
	ts.toldBlank = false
	broken = 4 // one that can't be drawn is passed over
	if got := say("book.html", "book.pdf"); !strings.Contains(got, "3 of its 10 pages") || !strings.Contains(got, "(3, 5 and 8)") {
		t.Errorf("with one that can't be drawn: %q", got)
	}
	broken = 0
	for what, got := range map[string]string{"the person's page": say("theirs.html", "theirs.pdf"), "no PDF": say("book.html", "book.docx"),
		"another tool": ts.blankWords(context.Background(), "read_file", toolArgs{Path: "book.pdf"})} {
		if got != "" {
			t.Errorf("%s: %q", what, got)
		}
	}
	ends[2], ends[3], ends[4] = 0.9, 0.9, 0.9
	if got := say("book.html", "book.pdf"); got != "" {
		t.Errorf("one page is no fault: %q", got)
	}
	ends[9] = 0.9
	ends = append(ends, 0.9, 0.9, 0.9, 0.9, 0.5, 0.9)
	if got := say("book.html", "book.pdf"); got != "" {
		t.Errorf("nor are 2 of 16: %q", got)
	}
	for _, ends = range [][]float64{{0.9, 0.1, 0.1}, {0.9, 0.1, 0.9, 0.9, 0.9}} {
		if got := say("book.html", "book.pdf"); got != "" {
			t.Errorf("one page of %d: %q", len(ends), got)
		}
	}
	if chromePath() == "" {
		t.Skip("no Chrome here to make a PDF with")
	}
	ends, ts.toldBlank = []float64{0.9, 0.1, 0.2, 0.3, 0.9}, false
	if res, _, bad := toolCall(t, ts, "write_file", `{"path": "made.pdf", "content": "# A Book\n\nIt begins."}`); bad || !strings.Contains(res, "[Chimera: 3 of its 5 pages are blank") {
		t.Errorf("one it makes: %v %s", bad, res)
	}
}
