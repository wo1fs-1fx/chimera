package main

import (
	"context"
	"fmt"
	"image"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

// Pages left half empty. A history of 48 games that a model made into a PDF of 40 pages had one entry at the top of many
// of them and nothing under it: no entry was allowed to go over a page's end, so each longer one stood alone (Dec 24
// 2026). A page in a browser has no such ends, so its maker can't know. Now a document it made itself is looked through
// once it's a PDF, each page drawn small, and it hears which ones are left unfilled and what that usually comes from.

const (
	blankPx     = 160  // how large a page is drawn for it
	blankFrom   = 0.62 // a page whose content ends before this much of it looks unfinished
	blankMost   = 150  // pages of a document that are looked through
	blankAtOnce = 6
	blankTime   = 8 * time.Second
)

// contentEnds is how far down a drawn page its content goes, of 1, not counting a page number at its foot. A page's own
// colour, also one that changes from top to bottom, is no content, nor a line drawn down its side.
func contentEnds(img image.Image) float64 {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()*93/100
	if w < 8 || h < 8 {
		return 1
	}
	light := func(x, y int) int {
		r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
		return int((299*r + 587*g + 114*bl) / 1000 >> 8)
	}
	for y := h - 1; y >= 0; y-- {
		side, other := light(0, y), 0
		for x := 1; x < w; x++ {
			if d := light(x, y) - side; d > 20 || d < -20 {
				if other++; other > 2 {
					return float64(y+1) / float64(h)
				}
			}
		}
	}
	return 0
}

// blankPages are the pages of a PDF that are blank for more than a third, below the last thing on them, its first and
// its last left out: a cover is as it is, and a document has to end somewhere.
func blankPages(ctx context.Context, dataDir, full string) (blank []int, pages int) {
	ctx, cancel := context.WithTimeout(ctx, blankTime)
	defer cancel()
	_, pages, err := pdfDrawn(ctx, dataDir, full, 1, blankPx)
	if err != nil || pages > blankMost {
		return nil, pages
	}
	open := make([]bool, pages+1)
	var wg sync.WaitGroup
	slots := make(chan struct{}, blankAtOnce)
	for n := 2; n < pages; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			if img, _, err := pdfDrawn(ctx, dataDir, full, n, blankPx); err == nil {
				open[n] = contentEnds(img) < blankFrom
			}
		}()
	}
	wg.Wait()
	for n, is := range open {
		if is {
			blank = append(blank, n)
		}
	}
	return blank, pages
}

// ownPDF is the PDF a call has just made of something of the model's own ("": it made none), and the words that went into it,
// its titles marked as Markdown's are.
func (ts *toolSet) ownPDF(name string, a toolArgs) (full, text string) {
	to := strings.ToLower(tidyPath(firstOf(a.SaveAs, a.Path)))
	if name != "write_file" && (name != "convert_file" || !ts.itsOwn(a.Path)) || path.Ext(to) != ".pdf" || ts.lastFile == "" || ts.app == nil {
		return "", ""
	}
	full, _, err := ts.where(ts.lastFile)
	if err != nil {
		return "", ""
	}
	if name == "write_file" {
		return full, a.Content
	}
	return full, ts.sourceWords(a.Path)
}

// blankWords is what a model hears after it made a PDF of something of its own that's left half empty.
func (ts *toolSet) blankWords(ctx context.Context, name string, a toolArgs) string {
	full, _ := ts.ownPDF(name, a)
	if full == "" {
		return ""
	}
	blank, pages := blankPages(ctx, ts.app.dataDir, full)
	if len(blank) < 2 || len(blank)*6 < pages {
		return ""
	}
	which := fmt.Sprintf("%d of its %d pages are blank for more than a third, from their last line down (%s)", len(blank), pages, pagesInWords(blank))
	if ts.toldBlank {
		return "\n[Chimera: " + which + ".]"
	}
	ts.toldBlank = true
	return "\n[Chimera: " + which + ", which looks unfinished. It usually comes from things that aren't allowed to go over a page's end (break-inside: avoid) or that each begin a new page. " +
		"Make them a little smaller so that two fit, let long ones go on over the page (each one's title, picture and first lines kept together), or fill the page of one that stands alone, with a much bigger picture say. A page that's meant to be so, like a chapter's opening, can stay.]"
}

// pagesInWords is some pages in words: "3, 4, 10 to 17 and 20".
func pagesInWords(pages []int) string {
	var out []string
	for i := 0; i < len(pages); {
		k := i
		for k+1 < len(pages) && pages[k+1] == pages[k]+1 {
			k++
		}
		if k-i >= 2 {
			out = append(out, fmt.Sprintf("%d to %d", pages[i], pages[k]))
		} else {
			for _, p := range pages[i : k+1] {
				out = append(out, fmt.Sprint(p))
			}
		}
		i = k + 1
	}
	return andList(slices.Clip(out))
}
