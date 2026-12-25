package main

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What stands on each of a document's pages, in words, beside a picture of many of them. A model that looked at the 29
// pages of its book saw that its contents fit on one page and that a part began on page 14 with its first game: neither
// was so, and a model it asked to look them over found games there that don't exist (Dec 24 2026). On a sheet of 15 pages the
// writing is too small to read, so it's told how each begins and ends, and how full it is.

const (
	endsMost   = 45 // pages it's said of
	endsLong   = 64 // characters of a line
	endsTokens = 45 // a page's take of a model's window, at most
)

// pagesSaid says the first line and the last of the pages on some sheets, and how far down each goes; "" when there's nothing
// to say of them (a scan has no words of its own).
func pagesSaid(ctx context.Context, dataDir, full string, sheets []pageSheet) string {
	down, first, last := map[int]float64{}, 1<<30, 0
	for _, s := range sheets {
		for i, n := range s.pages {
			down[n], first, last = s.down[i], min(first, n), max(last, n)
		}
	}
	if len(down) < 2 {
		return ""
	}
	var b strings.Builder
	said := 0
	if err := pdfRows(ctx, dataDir, full, first, last, func(p pdfPage) bool {
		at, shown := down[p.Page]
		var rows []string
		for _, l := range strings.Split(p.Text, "\n") {
			if l = spacedOut(l); l != "" {
				rows = append(rows, l)
			}
		}
		if !shown || len(rows) == 0 {
			return true
		}
		from, to := rows[0], rows[len(rows)-1]
		fmt.Fprintf(&b, "\n%d: “%s”", p.Page, shortLine(from, endsLong))
		if len(rows) > 1 {
			if n := utf8.RuneCountInString(to); n > endsLong {
				to = "…" + strings.TrimSpace(string([]rune(to)[n-endsLong:]))
			}
			fmt.Fprintf(&b, " to “%s”", to)
		}
		fmt.Fprintf(&b, ", %d%%", int(at*100+0.5))
		said++
		return said < endsMost
	}); err != nil || said == 0 {
		return ""
	}
	return "\nWhat each of these pages begins and ends with, and how far down it is filled:" + b.String()
}

// spacedOut is a line whose letters stand apart, as a small heading's often do, with each word of it in one piece again.
func spacedOut(l string) string {
	words := strings.Fields(l)
	letter := func(w string) bool {
		r, n := utf8.DecodeRuneInString(w)
		return n == len(w) && (unicode.IsLetter(r) || unicode.IsDigit(r))
	}
	var out []string
	for i := 0; i < len(words); {
		k := i
		for k < len(words) && letter(words[k]) {
			k++
		}
		if k-i >= 4 {
			out, i = append(out, strings.Join(words[i:k], "")), k
			continue
		}
		out, i = append(out, words[i]), i+1
	}
	return strings.Join(out, " ")
}
