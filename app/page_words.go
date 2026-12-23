package main

// A web page's words, for reading: read_file gives them of a page saved from a browser, and a book's parts are pages
// too (office_read.go). Asked what a saved page says, a model got its code, 400 lines at a time, and a small one lost
// the words among the scripts and the styles. So a page that isn't one this chat is making, and is mostly code, comes
// as what it says; its code comes for the same path with view-source: before it, as browsers have it.

import (
	"bytes"
	"strconv"
	"strings"
)

const (
	pageWordsFrom = 20 << 10 // a smaller page is given as it is
	pageWordsMin  = 500      // so is one that says little: it writes its words itself, with a script
	viewSource    = "view-source:"
)

// sourceOf is a path without view-source: before it, and whether it had that.
func sourceOf(p string) (string, bool) {
	p = strings.TrimSpace(p)
	if len(p) >= len(viewSource) && strings.EqualFold(p[:len(viewSource)], viewSource) {
		return strings.TrimSpace(p[len(viewSource):]), true
	}
	return p, false
}

// pageWords is what a page says when that's what reading it gives, nil when it's given as it is.
func (ts *toolSet) pageWords(pl place, size int64) *docText {
	if ext := extOf(pl.full); ts.set < toolSetDesk || ext != ".html" && ext != ".htm" && ext != ".xhtml" || size < pageWordsFrom || size > htmlPageMax {
		return nil
	}
	if !pl.outside && !bytes.Contains(readHead(pl.full, 4<<10), []byte("<!-- saved from url=")) { // as browsers write it
		return nil
	}
	page, err := fileText(pl.full)
	if err != nil {
		return nil
	}
	lines, all := wordsOfPage(page)
	if !all {
		return nil
	}
	t, n := &docText{what: "a web page's words", lines: lines}, 0
	for _, l := range t.lines {
		n += len(l)
	}
	if n < pageWordsMin || int64(n)*3 > size {
		return nil
	}
	return t
}

// wordsOfPage is what a page says, a line each: headings with their #, points with their marks, a table's rows. all:
// it wasn't too much to read whole.
func wordsOfPage(page string) (out []string, all bool) {
	words := func(runs []mdRun, end string) string {
		var b strings.Builder
		for _, r := range runs {
			switch {
			case r.brk:
				b.WriteString(end)
			case r.pic != "":
				if r.text != "" {
					b.WriteString("[picture: " + r.text + "]")
				}
			default:
				b.WriteString(r.text)
			}
		}
		return strings.TrimSpace(b.String())
	}
	add := func(before, s string) {
		if s != "" {
			out = append(out, strings.Split(before+s, "\n")...)
		}
	}
	md, all := pageMarkdown(docWord(page))
	for _, p := range parseMarkdown(md) {
		switch p.kind {
		case mdHeading:
			add(strings.Repeat("#", max(p.level, 1))+" ", words(p.runs, " "))
		case mdItem:
			mark := "- "
			if p.order > 0 {
				mark = strconv.Itoa(p.order) + ". "
			}
			add(strings.Repeat("  ", p.level)+mark, words(p.runs, "\n"))
		case mdCode:
			out = append(out, p.code...)
		case mdTable:
			for _, r := range p.rows {
				row, any := "|", false
				for _, cell := range r {
					w := strings.Join(strings.Fields(words(cell, " ")), " ")
					row, any = row+" "+w+" |", any || w != ""
				}
				if any {
					out = append(out, row)
				}
			}
		case mdRule, mdPageBreak:
		default:
			add(strings.Repeat("> ", p.quote), words(p.runs, "\n"))
		}
	}
	return out, all
}
