package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Titles left alone at the foot of a page. Told to let the games of a book follow one another, its maker let each go over
// a page's end wherever that came: eight titles stood at the foot of a page with what they're about on the next one, "Part
// II" by itself among them. It had looked at all 28 pages, two helpers that see had been asked for exactly that, and
// nobody had noticed (Dec 24 2026). The PDF's own words tell. They also tell of a line that's cut in two by a page's end,
// which its next try brought: it had moved things by negative margins, where a block around them does it.

const (
	footMost  = 45  // letters and figures that may come after a title for it to stand alone: a line at most
	footGoes  = 40  // and that many more have to follow on the next page, else its section is only that short
	footAbove = 120 // and that many stand above it: a cover, or a part's title on a page of its own, is meant to be so
	footLabel = 16  // letters before it on its line: a label's, or its number's
	footShown = 10
)

// footAfterRe is what may stand after a title on its line, squashed: a year, or from one to another, or a short word. So the
// title "Harbour 2" isn't found in "Harbour 2003".
var footAfterRe = regexp.MustCompile(`^(?:(?:[12]\d{3}){0,2}|\pL{1,6})$`)

// footPartRe is a part's number on a line of its own, squashed: "PART II", "Chapter 3".
var footPartRe = regexp.MustCompile(`^(?:part|chapter|section|book|volume|act|appendix)(?:[ivxlc]{1,7}|\d{1,3}|one|two|three|four|five|six|seven|eight|nine|ten)$`)

// squashed is a text's letters and figures alone, in small letters: a PDF breaks lines anywhere, spaces out letters, and
// holds some that belong together as one.
func squashed(s string) string {
	var b strings.Builder
	for _, r := range s {
		if two, ok := foldsTo[r]; ok {
			b.WriteString(two)
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// pageText is a page's words, squashed, and where each of its lines begins in them.
type pageText struct {
	all    string
	starts []int
}

func wordsOf(lines []string) (w pageText) {
	for _, l := range lines {
		w.starts = append(w.starts, len(w.all))
		w.all += l
	}
	return w
}

// line is the one a place in them is on.
func (w pageText) line(at int) int {
	n, there := slices.BinarySearch(w.starts, at)
	if !there {
		n--
	}
	return n
}

// words are a line's.
func (w pageText) words(n int) string {
	if n+1 < len(w.starts) {
		return w.all[w.starts[n]:w.starts[n+1]]
	}
	return w.all[w.starts[n]:]
}

// alone says whether what stands from from to to has its line or lines to itself, but for a label before it and a year after
// it: a title does, and a mention of it in what's written doesn't.
func (w pageText) alone(from, to int) bool {
	last := w.line(to - 1)
	return from-w.starts[w.line(from)] <= footLabel && footAfterRe.MatchString(w.words(last)[to-w.starts[last]:])
}

// footTitle is a title that stands alone at the foot of a page.
type footTitle struct {
	page  int
	title string
}

// footLines are the lines of each page, squashed, without those that stand at the head or the foot of many pages, but for a
// page's number in them.
func footLines(pages []string) [][]string {
	out := make([][]string, len(pages))
	for i, p := range pages {
		for _, l := range strings.Split(p, "\n") {
			if l = squashed(l); l != "" {
				out[i] = append(out[i], l)
			}
		}
	}
	for _, foot := range []bool{true, true, false, false} { // such a head or foot may have two lines
		at, times := make([]string, len(out)), map[string]int{}
		for i, p := range out {
			if at[i] = "-"; len(p) > 0 {
				at[i] = strings.TrimFunc(p[map[bool]int{true: len(p) - 1}[foot]], unicode.IsDigit)
				times[at[i]]++
			}
		}
		for i, p := range out {
			if n := times[at[i]]; n < 3 || n*4 < len(out) {
				continue
			}
			if foot {
				out[i] = p[:len(p)-1]
			} else {
				out[i] = p[1:]
			}
		}
	}
	return out
}

// linesCut are the pages at whose end a line is cut in two, its upper part on one page and its lower part on the next: what's
// read of the two is one line then, or the parts of it that can still be seen.
func linesCut(pages [][]string) (out []int) {
	const (
		weak = 4 // letters of the shorter part, when it's the other one's end
		sure = 8
	)
	most := 0
	for i := 0; i+1 < len(pages); i++ {
		a, b := pages[i], pages[i+1]
		if len(b) == 0 || len(strings.Join(a, "")) < footAbove {
			continue
		}
		short, long := a[len(a)-1], b[0]
		if len(short) > len(long) {
			short, long = long, short
		}
		if len(short) < weak || !strings.HasSuffix(long, short) && (len(short)*2 < len(long) || !inOrder(short, long)) {
			continue
		}
		if slices.Contains(a[:len(a)-1], short) || slices.Contains(b[1:], short) {
			continue // a line that's there again and again, in a form say
		}
		out, most = append(out, i+1), max(most, len(short))
	}
	if len(out) == 1 && most < sure {
		return nil
	}
	return out
}

// inOrder says whether a text's letters stand in another in their order, with any between them.
func inOrder(short, long string) bool {
	for _, r := range long {
		if first, n := utf8.DecodeRuneInString(short); n > 0 && r == first {
			short = short[n:]
		}
	}
	return short == ""
}

// titlesAtTheFoot finds them in a document's words, its titles marked as Markdown's are (webText), and its PDF's pages
// (footLines). A title in a list of contents is none, nor one whose whole section stands there with it.
func titlesAtTheFoot(text string, pages [][]string) (out []footTitle) {
	type section struct {
		title, key string
		long       int // letters and figures under it
	}
	var all, list []section
	for _, l := range strings.Split(text, "\n") {
		if n := len(mdHeadingRe.FindString(l)); n > 0 {
			title := strings.TrimSpace(l[n:])
			all = append(all, section{title: title, key: squashed(title)})
		} else if len(all) > 0 {
			all[len(all)-1].long += len(squashed(l))
		}
	}
	for _, s := range all { // of several of one name the shortest counts: which of them stands somewhere can't be told
		if k := slices.IndexFunc(list, func(o section) bool { return o.key == s.key }); k >= 0 {
			list[k].long = min(list[k].long, s.long)
		} else if len(s.key) >= 3 {
			list = append(list, s)
		}
	}
	longest := slices.Clone(list)
	slices.SortStableFunc(longest, func(a, b section) int { return len(b.key) - len(a.key) })
	ofTitles := func(line string) bool { // a line that's titles for the most part, as one of a list of contents is: two of them, when it has two columns
		left := line
		for _, s := range longest {
			left = strings.ReplaceAll(left, s.key, " ")
		}
		return len(squashed(left))*10 <= len(line)*4
	}
	for i := 0; i+1 < len(pages); i++ {
		page := wordsOf(pages[i])
		words := page.all
		if n := len(page.starts) - 1; n >= 0 && page.starts[n] >= footAbove && footPartRe.MatchString(page.words(n)) {
			out = append(out, footTitle{i + 1, partNamed(page.words(n))})
			continue
		}
		var at section
		from, rest := 0, footMost+1
		for _, s := range list {
			if k := strings.LastIndex(words, s.key); k >= 0 && (len(words)-k-len(s.key) < rest || len(words)-k-len(s.key) == rest && k < from) && page.alone(k, k+len(s.key)) {
				at, from, rest = s, k, len(words)-k-len(s.key)
			}
		}
		if at.key == "" || at.long < rest+footGoes || from < footAbove {
			continue
		}
		others, line := 0, page.line(from) // the lines right above it that are titles too
		for n := max(line-4, 0); n < line; n++ {
			if ofTitles(page.words(n)) {
				others++
			}
		}
		// Not one line of a list of them, nor a title that stands further up as well: on a picture, say, beside what it's about.
		if k := strings.Index(words, at.key); others < 2 && (k == from || !page.alone(k, k+len(at.key))) {
			out = append(out, footTitle{i + 1, at.title})
		}
	}
	return out
}

// partNamed is a part's number as it's written: "Part II", "Chapter 3".
func partNamed(key string) string {
	for _, w := range []string{"part", "chapter", "section", "book", "volume", "act", "appendix"} {
		if n, ok := strings.CutPrefix(key, w); ok && n != "" {
			return upperFirst(w) + " " + strings.ToUpper(n[:1]) + map[bool]string{true: strings.ToUpper(n[1:]), false: n[1:]}[strings.Trim(n, "ivxlc") == ""]
		}
	}
	return key
}

// footWords is what a model hears of them after it made a PDF of something of its own.
func (ts *toolSet) footWords(ctx context.Context, name string, a toolArgs) string {
	full, text := ts.ownPDF(name, a)
	if full == "" || text == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, blankTime)
	defer cancel()
	var pages []string
	if err := pdfRows(ctx, ts.app.dataDir, full, 1, 0, func(p pdfPage) bool {
		pages = append(pages, p.Text)
		return len(pages) < blankMost
	}); err != nil {
		return ""
	}
	lines := footLines(pages)
	cut := ""
	if at := linesCut(lines); len(at) > 0 {
		cut = "\n[Chimera: the page's end cuts a line of text in two, its upper half on one page and its lower half on the next: at the foot of " + map[bool]string{true: "page ", false: "pages "}[len(at) == 1] + pagesInWords(at) +
			". That comes from moving things by hand there, with a negative margin or a fixed height: take that out, and put what belongs together into one element with break-inside: avoid.]"
	}
	found := titlesAtTheFoot(text, lines)
	if len(found) == 0 {
		return cut
	}
	var say []string
	for _, f := range found[:min(len(found), footShown)] {
		say = append(say, fmt.Sprintf("%d “%s”", f.page, f.title))
	}
	if n := len(found) - len(say); n > 0 {
		say = append(say, fmt.Sprintf("%d more", n))
	}
	what := fmt.Sprintf("%d titles stand alone at the foot of a page, with what they're about on the next one: pages %s", len(found), andList(say))
	if len(found) == 1 {
		what = "a title stands alone at the foot of a page, with what it's about on the next one: page " + say[0]
	}
	if ts.toldFoot {
		return cut + "\n[Chimera: " + what + ".]"
	}
	ts.toldFoot = true
	return cut + "\n[Chimera: " + what + ". In the page itself, put a title and the beginning of what comes after it (its label, a table, a picture beside it, the first lines) " +
		"into one element, <div style=\"break-inside: avoid\">…</div>, and the rest after that element: it may go over the page's end.]"
}
