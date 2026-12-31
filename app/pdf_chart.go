package main

// Pages of a PDF whose figures stand apart from what they mean (Dec 30 2026). As words, a chart is a heap: its labels, then
// its numbers, or both in the order they were drawn. A model that was asked to sum up a report of 32 such pages told five of
// its figures the wrong way round: the speed of one answer for that of four, the smaller stars for the bigger ones. It had
// read_file's words alone, and nothing said that they don't tell which figure belongs to what.
//
// A program can see such a page by its lines: many that hold a figure and nothing else, among short ones, and little that
// runs on as sentences do. (The other sign, drawn shapes, isn't needed for that, and the reader wouldn't have to be built
// anew for it.) read_file says so where the page begins and once more at its end, and sends the model to look at the page
// before it gives one of its figures. Nothing is left out, and a page in doubt is said to be one: a look too many costs
// seconds.

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	chartFigures  = 4 // figures that stand alone, on a page that's mostly short lines
	chartManyFigs = 8 // and on one with any amount of writing beside them
	chartBits     = 8 // lines that are only one or two letters: words in pieces, which some PDFs come in
)

var (
	figureWord = regexp.MustCompile(`^[~<>≈±+\-–−($€£¥]*\d[\d.,:/%×x–−\-)]*([^\W\d_]*)$`)
	chartCount = regexp.MustCompile(`^\(?\d{1,3}[.)]$`) // of a list: "3."
	betweenTwo = strings.Fields("to of and or / · | – - x ×")
	chartUnits = strings.Fields("% b kb mb gb tb k m bn mn million billion thousand s ms sec secs seconds min mins minutes h hr hrs hours days years g kg t lb lbs oz mm cm m km in ft mi px w kw kwh v a hz khz mhz ghz c f °c °f x pt pts points usd eur tokens tok")
)

// loneFigure says whether a line is a figure, or several, with at most the unit they're in: "67", "25 GB", "+80%",
// "3.3 3.3", "21 to 47 min", "$1,240". "3 eggs" says itself what it counts.
func loneFigure(l string) bool {
	unit := func(w string) bool {
		w, _, _ = strings.Cut(strings.ToLower(strings.TrimSuffix(w, ".")), "/") // "tok/s"
		return slices.Contains(chartUnits, w)
	}
	words, figures := strings.Fields(l), 0
	for i, w := range words {
		m := figureWord.FindStringSubmatch(w)
		switch {
		case m != nil && (m[1] == "" || unit(m[1])):
			figures++
		case figures > 0 && (i == len(words)-1 && unit(w) || i < len(words)-1 && (unit(w) || slices.Contains(betweenTwo, strings.ToLower(w)))):
		default:
			return false
		}
	}
	return figures > 0
}

// chartLike says whether a page's words are those of a chart, or laid out as one's: its figures stand apart from what they
// mean.
func chartLike(text string) bool {
	lines, short, figures, bits, with, words, running, before := 0, 0, 0, 0, 0, 0, 0, -1
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		n := len(strings.Fields(l))
		lines++
		words += n
		if n <= 3 {
			short++
		}
		if n >= 8 {
			running += n
		}
		if strings.ContainsFunc(l, unicode.IsDigit) {
			with++
		}
		if utf8.RuneCountInString(l) <= 2 && !strings.ContainsFunc(l, func(r rune) bool { return !unicode.IsLetter(r) }) {
			bits++
		}
		if n > 24 || chartCount.MatchString(l) || !loneFigure(l) {
			continue
		}
		if at, err := strconv.Atoi(l); err == nil { // lines or pages that are counted: 1, 2, 3
			counted := at == before+1
			if before = at; counted {
				continue
			}
		}
		figures++
	}
	if lines == 0 {
		return false
	}
	apart := short*100 >= lines*55 && running*100 < words*40
	return figures >= chartManyFigs || apart && (figures >= chartFigures || bits >= chartBits && bits*10 >= lines && with >= 3)
}

const chartHead = ", laid out like a chart: its figures stand apart from what they mean"

// chartWords is what read_file says at its end of the pages like that among those it gave.
func (ts *toolSet) chartWords(pages []int) string {
	if len(pages) == 0 {
		return ""
	}
	is, their, them, that := "is", "its", "it", "it"
	if len(pages) > 1 {
		is, their, them, that = "are", "their", "one of them", "that page"
	}
	s := fmt.Sprintf("\n[Chimera: %s %s laid out like a chart: here %s figures stand apart from what they mean, so these words don't tell which figure belongs to what. ", upperFirst(pagesWords(pages)), is, their)
	if ts.set >= toolSetPDF && ts.has("look_at") && ts.cantLook() == "" {
		return s + fmt.Sprintf("Before you give a figure from %s, look at %s: call look_at with this path and its page.]", them, that)
	}
	return s + fmt.Sprintf("Give a figure from %s only where these words say plainly what it is, and say that you couldn't look at the page.]", them)
}
