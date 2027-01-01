package main

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// What a program checks of a cell in a table from the web (hydra_table_rows.go), without knowing any right answer. A reader
// gives the value and the number of the line it stands in. The line has to be there, the value has to stand in it in the
// form its column wants, and it has to be about this thing and no other. The words that go with the cell are the page's
// own: nobody copies them. A figure too is taken from there, and put into the column's unit (hydra_table_units.go).
//
// It can't tell whether the page is right, nor whether a figure is the one the column asks for: that's what a second
// reader is for.

// The kinds of column.
const (
	tableWords  = "words"  // a few
	tableNumber = "number" // in the column's unit
	tableYear   = "year"
	tableDate   = "date"
	tableYesNo  = "yes/no"
	tableOne    = "one of"
	tableQuote  = "quote" // a sentence of the page's own
)

var tableKinds = []string{tableWords, tableNumber, tableYear, tableDate, tableYesNo, tableOne, tableQuote}

// tableColumn is what a column holds.
type tableColumn struct {
	Name   string   `json:"name"`
	Kind   string   `json:"kind"`
	Unit   string   `json:"unit"`
	Counts string   `json:"counts"` // what counts as the answer
	Asked  string   `json:"asked"`  // the message's words for it
	Look   []string `json:"look"`   // the words pages use for it
	Of     []string `json:"of"`     // the answers there are

	unit  tableUnit
	scale float64
	per   string          // what it's for each of, where that's no unit: "year", "night"
	words map[string]bool // that a line about it has

	scored bool     // it has what a test gave (hydra_table_compare.go),
	tests  []string // and by which names a page calls that test
}

// tableCell is a cell as it stands in the table.
type tableCell struct {
	Value string  // "593.26", "1919", "Yes"; "" for an empty one
	Num   float64 // of a number
	Words string  // the words of the page it was taken from
	URL   string  // that page
	Was   string  // how it stands there, where a program put it into the column's unit
	More  string  // what the page says right with a figure, which others may not have: "in 2024", "including battery"
	How   string  // tableOnce, tableTwice, tableThird
	Why   string  // why it's empty

	head string // the heading it stands under there
}

const (
	tableOnce  = "once"  // one computer read it
	tableTwice = "twice" // a second one read the same
	tableThird = "third" // two differed, and a third decided
)

func (c tableCell) empty() bool { return c.Value == "" }

// tableLine is a line a reader gets, and the page it stands on.
type tableLine struct{ text, url string }

// tableSaid is a reader's answer for a cell.
type tableSaid struct {
	value string
	at    []int // the lines it names, from 1
}

var tableNothing = regexp.MustCompile(`(?i)^\W*(?:not (?:there|found|given|stated|specified|mentioned|available|known|applicable)|no line says(?: it| so)?|nothing|none(?: given| stated)?|unknown|unclear|unspecified|n/?a|null|-|–|—)?\W*$|^\W*NOT THERE\b`)

// nothingInRe is such an answer in the middle of another one: "Ahyi, NOT THERE, United States" for a place made of three parts.
var nothingInRe = regexp.MustCompile(`\s*[,;/|–—]?\s*(?:\(\s*NOT THERE\s*\)|\bNOT THERE\b)`)

// hold holds an answer against the lines. why is what's wrong with it, "" when it may stand. doubt is what looks odd about
// one that may: a second reader looks at that.
// forms is how the lines' pages write their figures, by their addresses.
func (c *tableColumn) hold(said tableSaid, lines []tableLine, t *tableThing, all []*tableThing, forms ...map[string]tableForm) (cell tableCell, why, doubt string) {
	value := strings.Trim(strings.TrimSpace(strings.ReplaceAll(said.value, "**", "")), "\"“”`' ")
	for _, mark := range []string{":", " — ", " – ", " - "} { // its own heading in front
		if label, rest, ok := strings.Cut(value, mark); ok && squashed(label) == squashed(c.Name) {
			value = strings.Trim(rest, "\"“”`' ")
		}
	}
	if c.Kind == tableWords {
		value = c.ownPart(nothingInRe.ReplaceAllString(value, ""), t)
	}
	switch {
	case squashed(value) == "" || squashed(value) == squashed(c.Name):
		return cell, "that's no answer", ""
	case c.echoes(value, lines):
		return cell, "that only says again what the column is for", ""
	case c.ofAnother() && t.isCalled(value):
		return cell, "that's " + t.name + " itself, and this column is for another one", ""
	}
	form := func(url string) []tableForm {
		for _, m := range forms {
			if f, ok := m[url]; ok {
				return []tableForm{f}
			}
		}
		return nil
	}
	try := func(words, url string) bool {
		got, bad := c.check(value, words, form(url)...)
		if bad == "" {
			if other := t.strays(words, got.at, all); other != "" {
				bad = "that line speaks of " + other + ", not of " + t.name
			}
		}
		if bad != "" {
			why = firstOf(why, bad)
			return false
		}
		if y, rest, row := strings.Cut(words, " | "); row && (c.Kind == tableYear || c.Kind == tableDate) && yearCellRe.MatchString(y) && !c.about(y) && !t.named(words) {
			if _, missing := c.check(value, rest, form(url)...); missing != "" {
				why = firstOf(why, "that's the year of the row's figures")
				return false
			}
		}
		if cells := t.ownCells(words); len(cells) > 0 && !slices.ContainsFunc(cells, func(at [2]int) bool {
			if got.at >= 0 {
				return got.at >= at[0] && got.at < at[1]
			}
			_, missing := c.check(value, words[at[0]:at[1]], form(url)...)
			return missing == ""
		}) {
			why = firstOf(why, "in that row "+t.name+" has \""+cutAtWord(words[cells[0][0]:cells[0][1]], 80)+"\"")
			return false
		}
		if own := c.headedElsewhere(words, got.at, form(url)...); own != "" {
			why = firstOf(why, "in that row it's \""+own+"\"")
			return false
		}
		if len(c.tests) > 0 && !c.ofTest(words, url) {
			why = firstOf(why, "nothing there says that it's of "+c.tests[0])
			return false
		}
		if got.doubt == "" {
			got.doubt = t.rowAbout(words)
		}
		if got.doubt == "" && thenRe.MatchString(c.Name+" "+c.Counts) && nowRe.MatchString(words) {
			got.doubt = "its words speak of now, and the column of back then"
		}
		got.cell.Words, got.cell.URL, got.cell.How = rowPart(words, got.at), url, tableOnce
		if got.at >= 0 {
			got.cell.head = labelOf(words, got.at)
		}
		cell, why, doubt = got.cell, "", got.doubt
		return true
	}
	at := slices.DeleteFunc(slices.Clone(said.at), func(n int) bool { return n < 1 || n > len(lines) })
	for _, n := range at {
		if try(lines[n-1].text, lines[n-1].url) {
			return cell, why, doubt
		}
	}
	if c.Kind == tableWords && len(at) > 0 { // a few words put together from several lines
		if words := c.gathered(value, at, lines, t, all); words != "" && try(words, lines[at[0]-1].url) {
			return cell, "", doubt
		}
	}
	for _, n := range at { // what it's about stands in one line and the answer in the next
		for _, k := range []int{n + 1, n - 1} {
			a, b := min(n, k), max(n, k)
			if a < 1 || b > len(lines) || lines[a-1].url != lines[b-1].url || strings.Contains(lines[a-1].text+lines[b-1].text, " | ") || t.strays(lines[a-1].text, -1, all) != "" || t.strays(lines[b-1].text, -1, all) != "" {
				continue
			}
			if try(lines[a-1].text+" "+lines[b-1].text, lines[a-1].url) {
				return cell, "", doubt
			}
		}
	}
	was := why
	for _, l := range lines { // another line that's about it has the answer: the number was wrong, or missing
		if c.about(l.text) && try(l.text, l.url) {
			return cell, "", doubt
		}
	}
	switch {
	case len(said.at) == 0:
		return cell, "it names no line", ""
	case len(at) == 0:
		return cell, fmt.Sprintf("there is no line %d", said.at[0]), ""
	}
	return cell, firstOf(was, why) + fmt.Sprintf(". Line %d says: %s", at[0], cutAtWord(lines[at[0]-1].text, 260)), ""
}

// echoes is whether an answer only says again what the reader was told of the column: "Rival: the name of the boat it is compared to" stood in a
// table, since the column's own words needn't stand on the page. What does stand there may be the answer, whatever the column says.
func (c *tableColumn) echoes(value string, lines []tableLine) bool {
	is := squashed(value)
	return c.Kind == tableWords && len(strings.Fields(value)) > 2 && strings.Contains(squashed(c.Counts), is) && !slices.ContainsFunc(lines, func(l tableLine) bool { return strings.Contains(squashed(l.text), is) })
}

// ofAnotherRe is a column for another thing of the row's kind: the one it's compared with, the one before it. A capital may be called like its
// country, and a boat's full name like the boat.
var ofAnotherRe = regexp.MustCompile(`(?i)\b(?:counterparts?|rivals?|competitors?|opponents?|equivalents?|alternatives?|predecessors?|successors?|compared (?:to|with|against)|held against|replaced(?: by)?|Vorgänger\w*|Nachfolger\w*|Gegenstück|prédécesseur|successeur|predecesor|sucesor|predecessore|successore)\b`)

func (c *tableColumn) ofAnother() bool {
	return c.Kind == tableWords && ofAnotherRe.MatchString(c.Name+" "+c.Counts)
}

// isCalled is whether some words are the thing's name, in one of its forms, and nothing else.
func (t *tableThing) isCalled(words string) bool {
	is := strings.Join(nameTokens(namesAsideRe.ReplaceAllString(words, " ")), " ")
	return is != "" && slices.ContainsFunc(append([]string{t.name}, t.names...), func(n string) bool {
		return strings.Join(nameTokens(namesAsideRe.ReplaceAllString(n, " ")), " ") == is
	})
}

// aTitleRe is a column whose words begin with the thing's own name: "Sapling: A Brief History of the Woods".
var aTitleRe = regexp.MustCompile(`(?i)\b(?:title|name|titel|titre|título|titolo|nom|nombre|nome|naam)\b`)

// ownPart is what of a few words answers the column, where whoever copied them took more along: a whole row, "Year: 2023 | Laureate: Anne
// Moor | Citation: for ...", or the thing's own name in front, "2023 Anne Moor: for ...".
func (c *tableColumn) ownPart(value string, t *tableThing) string {
	if parts := strings.Split(value, " | "); len(parts) > 1 {
		best := ""
		for _, part := range parts {
			label, says, ok := strings.Cut(part, ": ")
			switch {
			case ok && c.headsIt(label):
				return strings.Trim(says, "\"“”`' ")
			case !ok:
				says = part
			}
			if !t.named(part) && len(says) > len(best) {
				best = says
			}
		}
		value = firstOf(best, value)
	}
	if label, says, ok := strings.Cut(value, ": "); ok && (c.ownHeading(label) || !aTitleRe.MatchString(c.Name) && len(strings.Fields(label)) < 8 && len(strings.Fields(says)) > 3 && t.named(label)) {
		value = says
	}
	return strings.Trim(value, "\"“”`' ")
}

// nothingPartRe is a part of an answer that only says that there's nothing for it, nothingEndRe the mark behind one, and partNothingRe an answer that has
// either. A film may be called Unknown, and NA is North America in a list of regions.
var (
	nothingPartRe = regexp.MustCompile(`^\W*(?:NOT THERE|not (?:there|found|given|stated|specified|mentioned|available|known)|unknown|unclear|unspecified|[nN]/[aA])\W*$`)
	nothingEndRe  = regexp.MustCompile(`[\s,;(–—-]+NOT THERE\W*$`)
	partNothingRe = regexp.MustCompile(`\bNOT THERE\b|[,;]\s*(?:not (?:found|given|stated|specified|mentioned|available|known)|unknown|unclear|unspecified|[nN]/[aA])\s*(?:[,;]|$)`)
	betweenPartRe = regexp.MustCompile(`\s*[,;]\s+|\s+[/|]\s+`)
)

// theRest is an answer without what only says that a part of it isn't there: for a column that wants the volcano, the place and the country a reader
// wrote "Ahyi, NOT THERE, United States", and that stood in the table. Of its own heading with nothing behind it nothing is left, nor of a
// mark with a remark.
func (c *tableColumn) theRest(value string) string {
	value = strings.TrimSpace(strings.ReplaceAll(value, "**", ""))
	if !partNothingRe.MatchString(value) {
		return value
	}
	for _, mark := range []string{":", " — ", " – ", " - "} {
		if label, rest, ok := strings.Cut(value, mark); ok && squashed(namesAsideRe.ReplaceAllString(label, " ")) == squashed(c.Name) && nothingPartRe.MatchString(rest) {
			return "NOT THERE"
		}
	}
	if c.Kind != tableWords {
		return value
	}
	left, between, from, remark := "", "", 0, false
	for _, at := range append(betweenPartRe.FindAllStringIndex(value, -1), []int{len(value), len(value)}) {
		if part := value[from:at[0]]; !nothingPartRe.MatchString(part) {
			if part = strings.TrimSpace(nothingEndRe.ReplaceAllString(part, "")); left != "" {
				left += between
			}
			left, remark = left+part, remark || !namedLike(part)
		}
		from, between = at[1], value[at[0]:at[1]]
	}
	if first := betweenPartRe.Split(value, 2)[0]; left == "" || remark && nothingPartRe.MatchString(first) { // "NOT THERE, the line only praises it"
		return "NOT THERE"
	}
	return left
}

var (
	thenRe = regexp.MustCompile(`(?i)\b(?:launch(?:ed)?|introduct\w*|introductory|original(?:ly)?|debut|first (?:sold|sale|price|day)|at release|back then)\b`)
	nowRe  = regexp.MustCompile(`(?i)\b(?:currently|nowadays|today|right now|these days|used|second[- ]hand|refurbished|pre-owned)\b`)
)

// ownCells is where a row that sets several things beside each other has this one's: "Announced | X5: 2013 | X5 II: 2015".
func (t *tableThing) ownCells(words string) (cells [][2]int) {
	from := 0
	for _, part := range strings.Split(words, " | ") {
		if label, _, ok := strings.Cut(part, ": "); ok && t.named(label) {
			cells = append(cells, [2]int{from, from + len(part)})
		}
		from += len(part) + len(" | ")
	}
	return cells
}

// headedElsewhere is the cell of a row that stands under the column's own heading, where a value was taken from another one:
// "Founded: 2006 | Note: its predecessor 1990". "" when it's the right one, or no heading speaks of the column.
func (c *tableColumn) headedElsewhere(words string, at int, form ...tableForm) (own string) {
	if at < 0 || !strings.Contains(words, " | ") || c.Kind != tableNumber && c.Kind != tableYear {
		return ""
	}
	f := wordsForm(words)
	if len(form) > 0 {
		f = form[0]
	}
	from := 0
	for _, part := range strings.Split(words, " | ") {
		to := from + len(part)
		if label, says, ok := strings.Cut(part, ": "); ok && c.headsIt(label) {
			has := c.Kind == tableYear && len(yearsIn(says)) > 0
			if c.Kind == tableNumber {
				has = slices.ContainsFunc(figuresOf(words, c.unit, f), func(a tableAmount) bool {
					return a.at >= from && a.end <= to && a.unit.of == c.unit.of && !a.yearLike()
				})
			}
			if has && at >= from && at < to {
				return ""
			}
			if has && own == "" {
				own = cutAtWord(part, 80)
			}
		}
		from = to + len(" | ")
	}
	return own
}

// rowPart is what of a long row goes with a cell: how it begins, which says what it's about, and the part with the value.
func rowPart(words string, at int) string {
	if at < 0 || utf8.RuneCountInString(words) < 300 || !strings.Contains(words, " | ") {
		return words
	}
	first, rest, _ := strings.Cut(words, " | ")
	if caption := captionOf(words); caption != "" {
		one, _, _ := strings.Cut(rest, " | ")
		first = caption + " | " + one
	}
	to, more := len(words), ""
	if i := strings.Index(words[at:], " | "); i >= 0 {
		to, more = at+i, " | …"
	}
	switch from := strings.LastIndex(words[:at], " | ") + 3; {
	case from < len(first):
		return words[:to] + more
	case from == len(first)+3:
		return first + " | " + words[from:to] + more
	default:
		return first + " | … | " + words[from:to] + more
	}
}

// tableHeld is what check found.
type tableHeld struct {
	cell  tableCell
	at    int // where in the words the value stands, -1 when that isn't known
	doubt string
}

// check holds a value against the words it's said to stand in, on a page of that form.
func (c *tableColumn) check(value, words string, form ...tableForm) (h tableHeld, why string) {
	h.at = -1
	switch c.Kind {
	case tableNumber:
		f := wordsForm(words)
		if len(form) > 0 {
			f = form[0]
		}
		return c.checkNumber(value, words, f)
	case tableYear:
		said := yearsIn(value)
		if len(said) == 0 {
			return h, fmt.Sprintf("%q is not a year", shortLine(value, 40))
		}
		y, there := said[0], yearsIn(words)
		i := slices.IndexFunc(there, func(x yearAt) bool { return x.n == y.n })
		if i < 0 && y.n > 0 { // "1970" for the page's "1970 BC"
			i = slices.IndexFunc(there, func(x yearAt) bool { return x.n == -y.n })
		}
		if i < 0 {
			return h, "the year " + y.String() + " doesn't stand there"
		}
		if y = there[i]; y.n > time.Now().Year()+15 {
			return h, "the year " + y.String() + " is far from now"
		}
		h.cell.Value, h.cell.Num, h.at = y.String(), float64(y.n), y.at
	case tableDate:
		d := datesIn(value)
		if len(d) == 0 {
			return h, fmt.Sprintf("%q is not a date", shortLine(value, 40))
		}
		best := ""
		for _, x := range datesIn(words) { // the one of the words that says as much or less of the same day
			if (strings.HasPrefix(d[0], x) || strings.HasPrefix(x, d[0])) && len(x) > len(best) {
				best = x
			}
		}
		if len(best) > len(d[0]) { // they say more of it than the reader, and that counts only where they have no other day: "founded in 1919, and its road opened on July 4, 1919"
			own := words
			if y, rest, row := strings.Cut(words, " | "); row && yearCellRe.MatchString(y) {
				own = rest
			}
			if slices.ContainsFunc(datesIn(own), func(x string) bool { return strings.HasPrefix(x, d[0]) && x != best }) {
				best = d[0]
			}
		}
		if best == "" {
			return h, "the date " + d[0] + " doesn't stand there"
		}
		if best > time.Now().AddDate(3, 0, 0).Format("2006-01-02") {
			return h, "the date " + best + " is far from now"
		}
		h.cell.Value = best
	case tableYesNo:
		m := yesOrNoRe.FindStringSubmatch(value)
		if m == nil {
			return h, fmt.Sprintf("%q is neither yes nor no", shortLine(value, 40))
		}
		yes := !strings.Contains(" no false nein non ", " "+strings.ToLower(m[1])+" ")
		h.cell.Value = map[bool]string{true: "Yes", false: "No"}[yes]
		if !c.about(words) {
			h.doubt = "its words don't speak of it"
		} else if yes == notRe.MatchString(words) {
			h.doubt = "its words may say the opposite"
		}
	case tableOne:
		got := ""
		for _, o := range c.Of { // as whole words: "inactive" isn't "active"
			if squashed(value) == squashed(o) {
				got = o
				break
			}
			if got == "" && (wordsStand(value, o) || len(value) > 2 && wordsStand(o, value)) {
				got = o
			}
		}
		if got == "" || notRe.MatchString(value) && !notRe.MatchString(got) { // nor is "not active"
			return h, fmt.Sprintf("%q is none of: %s", shortLine(value, 40), strings.Join(c.Of, ", "))
		}
		if h.cell.Value = got; !wordsStand(words, got) {
			h.doubt = "its words don't say it outright"
		} else if !notRe.MatchString(got) && regexp.MustCompile(`(?i)\b(?:not|no longer|never|neither|nor|non)[\s-]+(?:\w+\s+)?`+regexp.QuoteMeta(got)).MatchString(words) {
			h.doubt = "its words may say the opposite"
		}
	case tableQuote:
		return c.checkQuote(value, words)
	default:
		return c.checkWords(value, words)
	}
	return h, ""
}

var (
	yearRe    = regexp.MustCompile(`\b(?:1\d{3}|20\d\d|21\d\d)\b`)
	yesOrNoRe = regexp.MustCompile(`(?i)^\W*(yes|no|true|false|ja|nein|oui|non)\b`)
	notRe     = regexp.MustCompile(`(?i)\b(?:no|not|without|lacks?|lacking|none|never|neither|nor|cannot|excludes?|except)\b|n['’]t\b`)
)

// yearAt is a year as it stands in some words, before Christ below 0.
type yearAt struct{ n, at int }

func (y yearAt) String() string {
	if y.n < 0 {
		return fmt.Sprintf("%d BC", -y.n)
	}
	return strconv.Itoa(y.n)
}

const beforeChrist = `(?:B\.?C\.?E?\.?|v\.~?Chr\.?|v\.~?u\.~?Z\.?|av(?:ant|\.)~?J\.?-?C\.?|a\.~?C\.?|aC|avant~notre~ère|f\.~?Kr\.?|p\.~?n\.~?e\.?|до~н\.~?э\.?)(?:[^\p{L}]|$)`

var (
	dayBeforeRe = regexp.MustCompile(`(?:^|[^\d.,])\d{1,2}\.\s?\d{1,2}\.$`) // of 01.08.1978
	yearNoRe    = regexp.MustCompile(`\d+`)
	eraRe       = withGaps(`^s?~?(?:(` + beforeChrist + `)|(?:[–—/-]|~(?:to|until|bis|à|or|oder|ou|o|and|und|et|y|e)~)~?(?:c(?:a|irca)?\.?~?)?\d{1,4}s?~?(` + beforeChrist + `)|(?:A\.?D\.?|C\.?E\.?|n\.~?Chr\.?|apr?\.~?J\.?-?C\.?|d\.~?C\.?)(?:[^\p{L}]|$))`)
	andYearRe   = withGaps(`^s?~(?:and|und|et|y|e)~`)
	adRe        = withGaps(`(?:^|[^\p{L}])(?:A\.?D\.?|year|year~of|anno|Jahr|an)~$`)
	headBCRe    = withGaps(`(?i:[(\[]|\b(?:dates?|years?|reign(?:ed|s)?|built)~)` + beforeChrist + `$`) // over a whole column of years: "Reign (BC)"
	headADRe    = regexp.MustCompile(`\b(?:AD|CE|n\. ?Chr)\b`)
	agedRe      = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:aged?|alter|âge|âgée?|edad|età)\P{L}{0,3}$`)
)

// yearsIn is every year in some words, with its era: 1919, 1970 BC, 79 where the words say AD.
func yearsIn(s string) (all []yearAt) {
	for _, m := range yearNoRe.FindAllStringIndex(s, -1) {
		n, _ := strconv.Atoi(s[m[0]:m[1]])
		before, after := s[:m[0]], s[m[1]:]
		if m[1]-m[0] > 4 || n == 0 || strings.HasSuffix(before, ".") && len(before) > 1 && figureDigit(before[len(before)-2]) && !dayBeforeRe.MatchString(before) || strings.HasSuffix(before, ",") && len(before) > 1 && figureDigit(before[len(before)-2]) ||
			len(after) > 1 && (after[0] == ',' || after[0] == '.') && figureDigit(after[1]) {
			continue // a part of 1,919 or 19.1919
		}
		if r, _ := utf8.DecodeLastRuneInString(before); unicode.IsLetter(r) && r < 0x2e80 {
			continue
		}
		era := eraRe.FindStringSubmatch(after)
		if era != nil && era[2] != "" && andYearRe.MatchString(after) && !betweenRe.MatchString(before) { // "between 1550 and 1292 BC", but not "rebuilt in 1922 and 300 BC ..."
			era = nil
		}
		label := ""
		if era == nil && strings.Contains(s, " | ") {
			label = labelOf(s, m[0])
		}
		switch {
		case era != nil && era[1]+era[2] != "", headBCRe.MatchString(label) && !headADRe.MatchString(label) && !hasDigit(label):
			all = append(all, yearAt{-n, m[0]})
		case n >= 1000 && n < 2200 && m[1]-m[0] == 4, era != nil, n >= 100 && adRe.MatchString(before):
			all = append(all, yearAt{n, m[0]})
		}
	}
	return all
}

// checkNumber finds which of the figures in the words the value is, and gives it in the column's unit.
func (c *tableColumn) checkNumber(value, words string, f tableForm) (h tableHeld, why string) {
	if c.axis() != 0 { // 8.31 in the south is below 0
		if h, ok := c.checkDegree(value, words); ok {
			return h, ""
		}
		return tableHeld{at: -1}, fmt.Sprintf("%q is no %s that stands there", shortLine(value, 40), lowerFirstWord(c.Name))
	}
	h.at = -1
	ws := c.withoutShares(figuresOf(words, c.unit, f))
	for _, lang := range []string{f.lang, "en"} { // a billion is said in the page's language or in English
		if h, why = c.oneOf(value, words, ws, f, tableForm{lang: lang, region: f.region}); why == "" || lang == "en" {
			break
		}
	}
	return h, why
}

// oneOf finds which of a page's figures an answer in that form is.
func (c *tableColumn) oneOf(value, words string, ws []tableAmount, f, answered tableForm) (h tableHeld, why string) {
	h.at, ws, value = -1, slices.Clone(ws), leadingMinusRe.ReplaceAllString(value, "-")
	vs := c.withoutShares(figuresOf(value, c.unit, answered))
	if len(vs) > 1 && vs[0].yearLike() && vs[1].at > vs[0].end { // "2025: 1,967,367", but neither "2000 (2019)" nor "2000 employees in 3 places"
		if between := value[vs[0].end:vs[1].at]; strings.Contains(between, ":") || !vs[1].yearLike() && !c.about(between) {
			vs = vs[1:]
		}
	}
	if len(vs) == 0 {
		return h, fmt.Sprintf("%q is not a number", shortLine(value, 40))
	}
	if m := strokesRe.FindStringSubmatchIndex(value); m != nil && vs[0].at > m[0] && !yearRe.MatchString(value[m[2]:m[3]]) { // the first ones aren't read as figures, and the last isn't all of it
		return h, "it has several figures, and only one can stand in a cell"
	}
	if i := slices.IndexFunc(vs, func(a tableAmount) bool { return a.unit.of == c.unit.of }); i > 0 && c.unit.known() && vs[0].unit.known() { // "¥48.04 trillion (US$303.42 billion)"
		vs = vs[i:]
	}
	v, at, least, torn := vs[0], -1, 0., ""
	for i := range ws {
		w := &ws[i]
		if w.yearLike() && strings.HasPrefix(strings.TrimLeft(words[w.end:], ")] "), ":") { // "Visitors (2025): 1,967,367"
			continue
		}
		off, ok, two := c.near(v, w)
		if two {
			torn = w.text
		}
		if !ok {
			continue
		}
		nearer := off < least || off == least && at >= 0 && w.times == c.scale && ws[at].times != c.scale // "35 layers and 35B parameters"
		if fits := w.unit.of == c.unit.of; at < 0 || fits && ws[at].unit.of != c.unit.of || nearer && fits == (ws[at].unit.of == c.unit.of) {
			at, least = i, off
		}
	}
	switch {
	case at < 0 && torn != "":
		return h, fmt.Sprintf("it can't be told whether %s means %s there: write it without any mark for thousands", torn, eitherOf(torn))
	case at < 0:
		return h, strings.TrimSpace(v.text) + " doesn't stand there"
	}
	w := ws[at]
	if h.at = w.at; w.maybe && c.scale == 1 && (v.maybe || v.times == 1 && math.Abs(v.n-w.full()) > w.off()) { // whoever wrote 663,000 has said it
		return h, fmt.Sprintf("it isn't clear whether %s means millions there: write it out", w.text)
	}
	if label := labelOf(words, w.at); w.over != "" && !c.about(w.over) && (!c.unit.known() || c.about(label) || !yearRe.MatchString(label)) && v.times == 1 && math.Abs(v.n-w.full()) > w.off() { // a price under "Sales of cameras (in thousands)"
		return h, fmt.Sprintf("it isn't clear whether that's meant for %s too: %q. Write it out", w.text, shortLine(w.over, 80))
	}
	if c.scale >= 1e6 && w.times == 1 && w.n != 0 && math.Abs(w.n) < c.scale/1e5 { // the 5 of a "5-layer drafter", where billions are wanted
		return h, fmt.Sprintf("%s is far too little for %s", w.text, c.Unit)
	}
	if w.odd != "" && squashed(w.odd) != squashed(c.Unit) && !c.words[strings.ToLower(w.odd)] {
		return h, fmt.Sprintf("it isn't clear what %s%s is", w.text, w.odd)
	}
	money, per, _ := strings.Cut(c.unit.of, " per ")
	mine, for1, _ := strings.Cut(w.unit.of, " per ")
	switch {
	case !c.unit.known() && w.unit.known():
		return h, fmt.Sprintf("%s is %s there, and the column holds %s", w.text, w.unit.of, firstOf(c.Unit, "no measure"))
	case c.unit == tableUnitWords["year"] && !w.unit.known() && agedRe.MatchString(words[:w.at]):
		w.unit = c.unit
	case c.unit.known() && !w.unit.known():
		return h, fmt.Sprintf("it doesn't say what %s is measured in", w.text)
	case tableMoney[money] && mine == money && (per == "") != (for1 == "") && (per == "" || w.per == ""): // one of them doesn't say what it's for each of
		if per != "" {
			h.doubt = "its words don't say that it's " + c.Unit
		}
	case w.unit.of != c.unit.of:
		return h, fmt.Sprintf("%s is %s there, and the column holds %s", w.text, w.unit.of, c.unit.of)
	case w.per != "" && c.per != "" && w.per != c.per:
		return h, fmt.Sprintf("%s is for each %s there, and the column is for each %s", w.text, w.per, c.per)
	}
	h.cell.More = c.sayMore(words, w.at, w.end, f)
	beside := func(most float64, fits func(o tableAmount) bool) { // the same said in another way, as far as both are rounded: "1.6T parameters (49B activated)" are two figures
		was, size, least := w, math.Abs(w.base()), math.Inf(1)
		for _, o := range ws {
			if off := math.Abs(o.base() - was.base()); o.other == nil && o.odd == "" && o.unit.of == was.unit.of && fits(o) && off < least && off <= min(o.inBase(o.loose())+.001*size, most*size) {
				w, least = o, off
			}
		}
	}
	if c.scale > 1 && w.times != c.scale { // "29,776,626,688 (29.8 billion)": in billions the page says it itself
		beside(.005, func(o tableAmount) bool { return o.times == c.scale })
	}
	if c.unit.known() && w.unit != c.unit { // in the column's unit it comes before what's worked out
		beside(.03, func(o tableAmount) bool { return o.unit == c.unit })
	}
	if w.unit != c.unit && w.unit.of == c.unit.of && (w.unit.vague || c.unit.vague) {
		return h, fmt.Sprintf("there's more than one kind of what %s is measured in, and the column holds %s", w.text, c.Unit)
	}
	h.cell.Num = c.amount(w)
	if h.cell.Value = plainFigure(h.cell.Num); w.unit.of == c.unit.of && w.unit != c.unit {
		h.cell.Was = w.text
	}
	more := []string{w.bound}
	if w.to != nil {
		more = append(more, "to "+plainFigure(c.amount(*w.to)))
	}
	if h.cell.More == "" && w.said != "" && (c.per == "" || tableMoney[money]) && per == "" && !c.words[w.per] { // "$35 per vehicle", "$3.00 per 1M tokens"
		h.cell.More = w.said
	}
	h.cell.More = strings.Join(slices.DeleteFunc(append(more, h.cell.More), func(s string) bool { return s == "" }), ", ")
	return h, ""
}

// amount is a figure of a page as the column has it.
func (c *tableColumn) amount(w tableAmount) (x float64) {
	digits := 9
	if c.scale > 1 && w.times < c.scale { // counted to the last one there, and the column is in billions
		digits = 4
	}
	switch {
	case w.unit.of != c.unit.of || w.unit == c.unit || !c.unit.known():
		if w.times == c.scale { // as it stands there
			x, _ = strconv.ParseFloat(strconv.FormatFloat(w.n, 'f', w.digits, 64), 64)
			return x
		}
		return rounded(w.full()/c.scale, digits)
	}
	return rounded((w.base()-c.unit.plus)/c.unit.times/c.scale, figuresIn(w))
}

// yearLike is whether a figure may be only the year of another one.
func (a tableAmount) yearLike() bool {
	return a.n >= 1900 && a.n <= 2100 && a.digits == 0 && a.times == 1 && !a.unit.known() && a.mark == 0 && a.to == nil
}

// reads is a figure in each way it may be read.
func (a tableAmount) reads() []tableAmount {
	if a.other == nil {
		return []tableAmount{a}
	}
	b := a
	b.n, b.digits, b.other, a.other = a.other.n, a.other.digits, nil, nil
	return []tableAmount{a, b}
}

func eitherOf(text string) string {
	for _, r := range runsIn(text) {
		if got := r.read(tableForm{}); len(got) == 2 {
			return plainFigure(got[0].n) + " or " + strconv.FormatFloat(got[1].n, 'f', got[1].digits, 64)
		}
	}
	return "one thing or another"
}

// near is whether an answer's figure is one of the page's, and how far it's from it. Of a figure that may be read in two
// ways the answer picks one, unless the page's language speaks against that. two: nobody can tell which it is.
func (c *tableColumn) near(v tableAmount, w *tableAmount) (off float64, ok, two bool) {
	var fits []tableAmount
	for _, x := range w.reads() {
		for _, y := range v.reads() {
			if d, same := c.sameFigure(y, x); same {
				if len(fits) == 0 {
					off = d
				}
				fits = append(fits, x)
				break
			}
		}
	}
	switch {
	case len(fits) == 0:
		return 0, false, false
	case w.other == nil || w.likely && fits[0].n == w.n || !w.likely && len(fits) == 1:
		*w = fits[0]
		return off, true, false
	}
	return 0, false, true
}

func (c *tableColumn) sameFigure(v, w tableAmount) (off float64, ok bool) {
	if v.unit.known() && v.unit.of == w.unit.of {
		if off = math.Abs(v.base() - w.base()); off <= max(v.off()*v.unit.times, w.off()*w.unit.times) {
			return off, true
		}
	} else if off = math.Abs(v.full() - w.full()); off <= v.off() || off <= w.off() && v.times*w.times > 1 { // 88.7 isn't the 89 beside it, however that one is rounded
		return off, true
	}
	if w.head && v.times == 1 && (!w.maybe || c.scale > 1) { // copied without its heading's million
		off = math.Abs(v.n - w.n)
		return off, off <= .505*math.Pow(10, float64(-w.digits))
	}
	if c.scale > 1 && v.times == 1 { // the answer came in millions already
		if off = math.Abs(v.n*c.scale - w.full()); off <= max(v.off()*c.scale, w.off()) {
			return off, true
		}
	}
	if c.unit.known() && !v.unit.known() && w.unit.of == c.unit.of { // or in the column's unit
		off = math.Abs(v.full()*c.unit.times*c.scale - w.base())
		if off <= max(v.off()*c.unit.times*c.scale, w.off()*w.unit.times) {
			return off, true
		}
		off = math.Abs(v.full()*c.unit.times - w.base())
		return off, off <= max(v.off()*c.unit.times, w.off()*w.unit.times)
	}
	return 0, false
}

var (
	withFigureRe   = regexp.MustCompile(`(?i)^(?:as of|in (?:[a-z]+ )?(?:19|20)\d\d\b|incl\b|included?\b|includes\b|including\b|excl\b|excluding\b|with\b|without\b|body\b|kit\b|only\b|for (?:the )?(?:body|kit)\b|at launch\b|before tax|plus tax|inkl\b|mit\b|ohne\b|avec\b|sans\b|con\b|sin\b)`)
	withFigureEnd  = regexp.MustCompile(` \| | … |[;()\[\]]|[,.](?:\s|$)|[$€£¥₹₩]`)
	onlyYearRe     = regexp.MustCompile(`(?i)^(?:(?:in|as of|for|from)\s+)?((?:19|20)\d\d)$`)
	strokesRe      = regexp.MustCompile(`(\d[\d.,\x{202f}]{2,})/\d{3}`)                  // "8400/1200 terr./7200 mar."
	leadingMinusRe = withGaps(`^[-−–]~`)                                                 // "– 5 °C", as French has it
	placedRe       = regexp.MustCompile(`^\W*\d{1,3}\.?(?:º|ª|°|st|nd|rd|th|er|e)?\W*$`) // "(5th)" in some list
	danglingRe     = regexp.MustCompile(`(?i)(?:[\s,;:–-]+(?:and|or|with|for|the|a|an|to|of|in|at|but|while|und|oder|mit))+[\s,;:–-]*$`)
	onlyAboutRe    = regexp.MustCompile(`(?i)\b(?:approx(?:imately)?|about|around|roughly|circa|ca|or|and|estimated)\b`)
)

// sayMore is what a page says of a figure right behind it, or in brackets in its label: the year it's from, whether the
// battery is in it. Rows that look alike may differ there. What only gives the figure in another unit isn't that.
func (c *tableColumn) sayMore(words string, at, end int, f tableForm) string {
	fits := func(s string) string {
		s = strings.TrimRight(danglingRe.ReplaceAllString(cutAtWord(strings.TrimSpace(s), 60), ""), " ,;:")
		if u, _ := columnUnit(s); u.known() && len(strings.Fields(s)) == 1 { // "(USD)"
			return ""
		}
		if s == "" || !yearRe.MatchString(s) && squashed(s) == "" || placedRe.MatchString(s) || len(datesIn(s)) == 0 && c.sameAgain(s) {
			return ""
		}
		if own := nameTokens(s); !slices.ContainsFunc(own, func(w string) bool { return !c.words[w] }) { // it only says what the column does
			return ""
		}
		if m := onlyYearRe.FindStringSubmatch(s); m != nil { // "2025" in one place and "in 2025" in the next
			return "in " + m[1]
		}
		return cutAtWord(s, 48)
	}
	rest := strings.TrimLeft(words[end:], "+") // "76,000+ (2026)"
	for range 6 {
		if rest = strings.TrimLeft(rest, " )"); strings.HasPrefix(rest, "(") {
			to := strings.IndexByte(rest, ')')
			if to < 0 {
				break
			}
			if s := fits(rest[1:to]); s != "" {
				return s
			}
			rest = rest[to+1:]
			continue
		}
		if withFigureRe.MatchString(rest) {
			first := strings.IndexByte(rest, ' ') + 1 // "incl." ends nothing
			if m := withFigureEnd.FindStringIndex(rest[first:]); m != nil {
				rest = rest[:first+m[0]]
			}
			if slices.ContainsFunc(figuresOf(rest, c.unit, f), func(a tableAmount) bool { return a.unit.of == c.unit.of && c.unit.known() }) { // "body 385 g with lens 638 g": that's said of the next one
				break
			}
			if s := fits(rest); s != "" {
				return s
			}
		}
		break
	}
	for _, in := range headPartsRe.FindAllStringSubmatch(labelOf(words, at), -1) { // "Visitors (2025): 1,967,367"
		if _, ok := pieceSays(in[1], c.unit, f); ok && !yearRe.MatchString(in[1]) { // only its unit, or its million
			continue
		}
		if s := fits(in[1]); s != "" {
			return s
		}
	}
	if y := figureYear(words, tableAmount{at: at, end: end}); y > 0 && c.wantsNewest() {
		return fmt.Sprint("in ", y)
	}
	return ""
}

// sameAgain is whether some words are only figures with their units: "20 oz, 1.228 lb".
func (c *tableColumn) sameAgain(s string) bool {
	if y := yearRe.FindString(s); y != "" && strings.TrimSpace(s) == y {
		return false
	}
	left, from := "", 0
	for _, a := range amountsOf(s, c.unit) {
		if a.at >= from {
			left, from = left+s[from:a.at], a.end
		}
	}
	return from > 0 && squashed(onlyAboutRe.ReplaceAllString(left+s[from:], " ")) == ""
}

// lacks is what of a few words doesn't stand in some others: a figure, or a word in no form of it.
func (c *tableColumn) lacks(value, words string) (miss []string) {
	have, tokens, src := runsIn(words), nameTokens(words), squashed(words)
	rest := value
	for _, r := range slices.Backward(runsIn(value)) { // as it's written there, or in another form: 42.4 for the page's 42,4
		n := value[r.at:r.end]
		rest = rest[:r.at] + " " + rest[r.end:]
		if !slices.ContainsFunc(have, func(h figureRun) bool {
			return words[h.at:h.end] == n || slices.ContainsFunc(h.read(tableForm{}), func(x figureRead) bool { return slices.Contains(r.read(tableForm{}), x) })
		}) && !strings.Contains(src, squashed(n)+"x") {
			miss = append(miss, n)
		}
	}
	slices.Reverse(miss)
	for _, w := range docTokens(rest) {
		k := squashed(w)
		if k == "" || c.words[k] || strings.Contains(src, k) || slices.ContainsFunc(tokens, func(a string) bool { return sameStem(a, k) }) {
			continue
		}
		miss = append(miss, w)
	}
	return miss
}

// gathered is the lines a few words were put together from, all of one page: "APS-C" stands in one, "26 MP" in another. Only
// those it needs, in the page's order, and of a long one only the sentence. "" when they don't have it all.
func (c *tableColumn) gathered(value string, at []int, lines []tableLine, t *tableThing, all []*tableThing) string {
	url := lines[at[0]-1].url
	var take []int
	words := func(ns []int) string {
		var s []string
		for _, n := range ns {
			s = append(s, lines[n-1].text)
		}
		return strings.Join(s, " … ")
	}
	add := func(n int) {
		if l := lines[n-1]; l.url == url && !slices.Contains(take, n) && t.strays(l.text, -1, all) == "" {
			take = append(take, n)
		}
	}
	for _, n := range at[:min(len(at), 4)] {
		add(n)
	}
	for range 3 {
		miss := c.lacks(value, words(take))
		if len(miss) == 0 {
			break
		}
		best, most := 0, 0
		for i, l := range lines {
			if l.url != url || slices.Contains(take, i+1) {
				continue
			}
			n := 2 * (len(miss) - len(c.lacks(strings.Join(miss, " "), l.text)))
			if n > 0 && c.about(l.text) {
				n++
			}
			if n > most {
				best, most = i+1, n
			}
		}
		if best == 0 {
			return ""
		}
		add(best)
	}
	if len(take) == 0 || len(c.lacks(value, words(take))) > 0 {
		return ""
	}
	for i := len(take) - 1; i >= 0 && len(take) > 1; i-- {
		if rest := slices.Delete(slices.Clone(take), i, i+1); len(c.lacks(value, words(rest))) == 0 {
			take = rest
		}
	}
	slices.Sort(take)
	if len(take) > 3 {
		return ""
	}
	out := make([]string, len(take))
	for i, n := range take {
		out[i] = lines[n-1].text
	}
	for i, whole := range out {
		for _, s := range sentencesOf(whole) {
			if out[i] = s; len(c.lacks(value, strings.Join(out, " … "))) == 0 {
				break
			}
			out[i] = whole
		}
	}
	return strings.Join(out, " … ")
}

// sentencesOf is some words cut into their sentences.
func sentencesOf(words string) (parts []string) {
	from := 0
	for _, m := range webSentenceEnd.FindAllStringIndex(words, -1) {
		if !shortened(words[:m[0]]) {
			parts, from = append(parts, strings.TrimSpace(words[from:m[1]])), m[1]
		}
	}
	if rest := strings.TrimSpace(words[from:]); rest != "" {
		parts = append(parts, rest)
	}
	return parts
}

// checkWords is for a few words: all of them stand there, in some form.
func (c *tableColumn) checkWords(value, words string) (h tableHeld, why string) {
	h.at = -1
	if n := utf8.RuneCountInString(value); n > 100 {
		return h, fmt.Sprintf("it has %d characters, and a few words are wanted", n)
	}
	if len(docTokens(value)) == 0 {
		return h, "that's no answer"
	}
	if miss := c.lacks(value, words); len(miss) > 0 {
		return h, fmt.Sprintf("%q doesn't stand there: name every line it's taken from, or take only what stands in one", miss[0])
	}
	h.cell.Value, h.at = value, strings.Index(words, value)
	return h, ""
}

// checkQuote takes the page's own sentences for a quote: those that hold what the reader copied.
func (c *tableColumn) checkQuote(value, words string) (h tableHeld, why string) {
	h.at = -1
	said := docTokens(value)
	if len(said) < 3 {
		return h, "a sentence of the page is wanted"
	}
	parts := sentencesOf(words)
	var take []string
	got := map[string]bool{}
	for _, p := range parts {
		in, n := docTokens(p), 0
		for _, x := range in {
			if slices.Contains(said, x) {
				n++
			}
		}
		if len(in) > 0 && 2*n >= len(in) {
			take = append(take, p)
			for _, x := range in {
				got[x] = true
			}
		}
	}
	n := 0
	for _, x := range said {
		if got[x] {
			n++
		}
	}
	if q := strings.Join(take, " "); 10*n >= 8*len(said) && utf8.RuneCountInString(q) <= 420 {
		h.cell.Value, h.at = q, strings.Index(words, q)
		return h, ""
	}
	return h, "that sentence doesn't stand there"
}

// about is whether a line speaks of what the column holds.
func (c *tableColumn) about(line string) bool {
	return len(c.tests) > 0 && c.ofTest(line, "") || slices.ContainsFunc(nameTokens(line), func(w string) bool {
		if c.words[w] {
			return true
		}
		for k := range c.words {
			if sameStem(w, k) {
				return true
			}
		}
		return false
	})
}

var (
	newestRe = regexp.MustCompile(`(?i)\b(?:newest|latest|most recent(?:ly)?|current(?:ly)?|up[- ]to[- ]date|last (?:full |complete )?(?:calendar )?year|neuest\w*|aktuell\w*|jüngst\w*)\b`)
	yearlyRe = regexp.MustCompile(`(?i)\b(?:(?:a|per|each|every) year|yearly|annual(?:ly)?|pro Jahr|im Jahr|jährlich\w*)\b`)
)

// wantsNewest is whether of several years' figures the newest is meant: the plan says so, or it's one of each year, and no
// year is named.
func (c *tableColumn) wantsNewest() bool {
	says := strings.Join([]string{c.Name, c.Asked, c.Unit, c.Counts}, " ")
	return c.Kind == tableNumber && !yearRe.MatchString(says) && (newestRe.MatchString(c.Counts) || yearlyRe.MatchString(says))
}

// yearFigure is a column's figure and the year it's of.
type yearFigure struct {
	year   int
	figure tableAmount
}

// yearCellRe is a cell of a row that says which year the row is of: "Year: 2025", or 2025 alone.
var yearCellRe = regexp.MustCompile(`(?i)^(?:#+ )?(?:(?:(?:fiscal|financial|reporting|business)? ?year(?: ended)?|fy|jahr|geschäftsjahr|année|exercice|año|anno|ano|jaar|år): )?\D{0,3}((?:19|20)\d\d)\D{0,3}$`)

func rowYear(row string) int {
	for _, part := range strings.Split(row, " | ") {
		if m := yearCellRe.FindStringSubmatch(part); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n
		}
	}
	return 0
}

// How a year stands right behind a figure, "US$447.6 billion (2025)", or before its other form: "CN¥2.78 trillion (2025)
// (US$415.52 billion)".
var (
	yearBehindRe = regexp.MustCompile(`(?i)^\+?\s?\(?(?:in |as of |for |fy ?|fiscal (?:year )?|by )?((?:19|20)\d\d)\b`)
	yearBeforeRe = regexp.MustCompile(`\(((?:19|20)\d\d)\)\s?\([^()\d]{0,6}$`)
)

// figureYear is the year a figure is of: in its heading, right beside it, or the row's; 0 where nothing says it. Whoever is
// told of a newer one has to be able to go by that, so of a sentence with several years none is taken.
func figureYear(words string, a tableAmount) int {
	of := func(s string) int { n, _ := strconv.Atoi(s); return n }
	if in := yearRe.FindAllString(labelOf(words, a.at), -1); len(in) > 0 {
		if len(in) == 1 {
			return of(in[0])
		}
		return 0
	}
	if m := yearBehindRe.FindStringSubmatch(words[a.end:]); m != nil {
		return of(m[1])
	}
	if m := yearBeforeRe.FindStringSubmatch(words[:a.at]); m != nil {
		return of(m[1])
	}
	if strings.Contains(words, " | ") {
		return rowYear(words)
	}
	return 0
}

// setAgainstRe is a heading that sets one thing against another, or says how it changes.
var setAgainstRe = regexp.MustCompile(`(?i)\bper\b|/|%|\b(?:margins?|growth|change[ds]?|ratio|share|rank(?:ing)?|forecast|target|expected|(?:in|de)crease)\b`)

// headsIt is whether a heading speaks of the column itself: it has all of its name's words, or of one that the plan says
// pages use. "Net income" isn't "Net revenue".
func (c *tableColumn) headsIt(heading string) bool {
	if setAgainstRe.MatchString(heading) && !setAgainstRe.MatchString(c.Name+" "+c.Unit) { // "Profit per $100 in revenue"
		return false
	}
	in := nameTokens(heading)
	return slices.ContainsFunc(append([]string{c.Name}, c.Look...), func(s string) bool {
		n, all := 0, true
		for _, w := range nameTokens(s) {
			if docStop[w] {
				continue
			}
			n++
			all = all && slices.ContainsFunc(in, func(k string) bool { return sameStem(k, w) })
		}
		return n > 0 && all
	})
}

// byYear is the column's figures in some words, each with the year it's of. A row may be about it as a whole: "Net profit |
// 2025: $24.58 B | 2024: $25.17 B".
func (c *tableColumn) byYear(words string, f tableForm) (all []yearFigure) {
	first, _, row := strings.Cut(words, " | ")
	var plain []tableAmount // of a sentence
	for _, a := range figuresOf(words, c.unit, f) {
		if a.unit.of != c.unit.of || a.yearLike() || a.other != nil && !a.likely {
			continue
		}
		label := labelOf(words, a.at)
		if label == "" && !row {
			plain = append(plain, a)
			continue
		}
		if onlyYearRe.MatchString(strings.Trim(label, "# ")) {
			label = first
		}
		if y := figureYear(words, a); y >= 1990 && y <= time.Now().Year() && c.headsIt(label) {
			all = append(all, yearFigure{y, a})
		}
	}
	if in := yearRe.FindAllString(words, -1); len(plain) == 1 && len(in) == 1 && c.headsIt(words) {
		y, _ := strconv.Atoi(in[0])
		return append(all, yearFigure{y, plain[0]})
	}
	return all
}

// newer is a line with a figure of the same from a later year than the cell's, 0 when there's none or the column doesn't
// want the newest. One page says how many came in 2024, a list beside it how many in 2025.
func (c *tableColumn) newer(cell tableCell, lines []tableLine, forms ...map[string]tableForm) (line int, says string) {
	if !c.wantsNewest() {
		return 0, ""
	}
	of := func(text, url string) []yearFigure {
		f := wordsForm(text)
		for _, m := range forms {
			if x, ok := m[url]; ok {
				f = x
			}
		}
		return c.byYear(text, f)
	}
	have := 0
	for _, x := range of(cell.Words, cell.URL) { // the year of the cell's own figure
		if c.amount(x.figure) == cell.Num {
			have = x.year
			break
		}
	}
	bare := have == 0
	if bare { // nothing says of which year it is: one that says it's of this year or the last is better
		have = time.Now().Year() - 2
	}
	for i, l := range lines {
		for _, x := range of(l.text, l.url) {
			if n := math.Abs(c.amount(x.figure)); x.year > have && 20*n >= math.Abs(cell.Num) && n <= 20*math.Abs(cell.Num) { // of another size altogether it's something else
				have, line, says = x.year, i+1, x.figure.text
			}
		}
	}
	switch {
	case line > 0 && bare:
		says = fmt.Sprintf("its line doesn't say which year it's of, and line %d has one of %d: %s", line, have, says)
	case line > 0:
		says = fmt.Sprintf("line %d has a newer one, of %d: %s", line, have, says)
	}
	return line, says
}

// sameStem is whether two words are forms of one: weigh, weighs, weight.
func sameStem(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(a) < 4 || len(b)-len(a) > 4 {
		return a == b
	}
	n := 0
	for n < len(a) && a[n] == b[n] {
		n++
	}
	return n >= len(a)-1 && n >= 4
}

// same is whether two readers mean the same.
func (c *tableColumn) same(a, b tableCell) bool {
	switch c.Kind {
	case tableNumber:
		return math.Abs(a.Num-b.Num) <= .02*max(math.Abs(a.Num), math.Abs(b.Num))
	case tableDate:
		return strings.HasPrefix(a.Value, b.Value) || strings.HasPrefix(b.Value, a.Value)
	case tableQuote:
		return true // one good sentence or another
	case tableWords:
		x, y := squashed(a.Value), squashed(b.Value)
		return strings.Contains(x, y) || strings.Contains(y, x)
	}
	return a.Value == b.Value
}

// ---------- dates ----------

var tableMonths = strings.Fields("january february march april may june july august september october november december")

var dateRe = regexp.MustCompile(`(?i)\b(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})\b|\b(\d{1,2})(?:st|nd|rd|th|er|º)?\.?\s+(?:de\s+|of\s+)?(\p{L}{3,11})\.?,?\s+(?:de\s+|del\s+)?(\d{4})\b|\b(\p{L}{3,11})\.?\s+(\d{1,2})(?:st|nd|rd|th)?,?\s+(\d{4})\b|\b(\p{L}{3,11})\.?,?\s+(?:de\s+)?(\d{4})\b|\b(\d{4})-(\d\d)\b|\b(\d{1,2})([/.])\s?(\d{1,2})[/.]\s?(\d{4})\b|\b(1\d{3}|2[01]\d\d)\b`)

// yearFirstRe is a day with its year in front, "2025 Nov 23", as lists of eruptions have it. In "season 2020 December 15, 2020" the year is another one's (yearNextRe).
var (
	yearFirstRe = regexp.MustCompile(`(?i)\b(1\d{3}|2[01]\d\d)\s+((?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)\p{L}{0,6})\.?\s+(\d{1,2})\b`)
	yearNextRe  = regexp.MustCompile(`^,?\s+(?:1\d{3}|2[01]\d\d)\b`)
)

// monthWords are the months in the languages a page may be in, each by the letters it can be told by.
var monthWords = func() map[string]int {
	all := map[string]int{}
	for _, year := range []string{"januar februar märz april mai juni juli august september oktober november dezember", "janvier février mars avril mai juin juillet août septembre octobre novembre décembre",
		"enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre", "gennaio febbraio marzo aprile maggio giugno luglio agosto settembre ottobre novembre dicembre",
		"janeiro fevereiro março abril maio junho julho agosto setembro outubro novembro dezembro", "januari februari maart april mei juni juli augustus september oktober november december",
		"januari februari mars april maj juni juli augusti september oktober november december", "januar februar marts april maj juni juli august september oktober november december",
		"stycznia lutego marca kwietnia maja czerwca lipca sierpnia września października listopada grudnia"} {
		for i, m := range strings.Fields(year) {
			all[m] = i + 1
		}
	}
	return all
}()

func monthOf(s string) int {
	s = strings.ToLower(s)
	if n := monthWords[s]; n > 0 {
		return n
	}
	return slices.IndexFunc(tableMonths, func(m string) bool { return len(s) >= 3 && strings.HasPrefix(m, s) || s == "sept" && m == "september" }) + 1
}

// spanRes are times from one day to another that say the month or the year only once: "5–21 August 2016", "23 July – 8 August
// 2021", "July 1–3, 1863", "5.8.–21.8.2016".
var spanRes = func() (all []*regexp.Regexp) {
	const to, th = `\s?(?:[–—-]|\b(?:to|until|and|bis|und|au|et|al|y|till|tot)\b)\s?(?:zum\s)?`, `(?:st|nd|rd|th|er|º)?`
	for _, s := range []string{
		`\b(?P<a>\d{1,2})` + th + `\.?(?:\s+(?:de\s+)?(?P<m>\p{L}{3,11})\.?)?` + to + `(?P<b>\d{1,2})` + th + `\.?\s+(?:de\s+)?(?P<n>\p{L}{3,11})\.?,?\s+(?:de\s+|del\s+)?(?P<y>\d{4})\b`,
		`\b(?P<m>\p{L}{3,11})\.?\s+(?P<a>\d{1,2})` + th + to + `(?:(?P<n>\p{L}{3,11})\.?\s+)?(?P<b>\d{1,2})` + th + `,?\s+(?P<y>\d{4})\b`,
		`\b(?P<a>\d{1,2})\.(?:(?P<m>\d{1,2})\.)?` + to + `(?P<b>\d{1,2})\.(?P<n>\d{1,2})\.(?P<y>\d{4})\b`} {
		all = append(all, regexp.MustCompile(`(?i)`+s))
	}
	return all
}()

// spansOut is some words with both days of each such time written out.
func spansOut(s string) string {
	for _, re := range spanRes {
		s = re.ReplaceAllStringFunc(s, func(span string) string {
			at := re.FindStringSubmatch(span)
			of := func(name string) string { return at[re.SubexpIndex(name)] }
			month := func(s string) int {
				if n, err := strconv.Atoi(s); err == nil {
					return n
				}
				return monthOf(s)
			}
			m, n := month(firstOf(of("m"), of("n"))), month(firstOf(of("n"), of("m")))
			if m < 1 || m > 12 || n < 1 || n > 12 {
				return span
			}
			y, _ := strconv.Atoi(of("y"))
			first := y
			if m > n { // over New Year
				first--
			}
			return fmt.Sprintf("%s %s %d – %s %s %d", of("a"), tableMonths[m-1], first, of("b"), tableMonths[n-1], y)
		})
	}
	return s
}

// yearLast is some words with the year of such a day behind it: "23 Nov 2025".
func yearLast(s string) string {
	var b strings.Builder
	from := 0
	for _, at := range yearFirstRe.FindAllStringSubmatchIndex(s, -1) {
		if monthOf(s[at[4]:at[5]]) > 0 && !yearNextRe.MatchString(s[at[1]:]) {
			b.WriteString(s[from:at[0]] + s[at[6]:at[7]] + " " + s[at[4]:at[5]] + " " + s[at[2]:at[3]])
			from = at[1]
		}
	}
	return b.String() + s[from:]
}

// datesIn is every date in some words, as much of it as they say: 1919-11-19, 1919-11 or 1919.
func datesIn(s string) (all []string) {
	s = spansOut(yearLast(s))
	put := func(y, m, d string) {
		n, _ := strconv.Atoi(m)
		k, _ := strconv.Atoi(d)
		switch {
		case n < 1 || n > 12:
			all = append(all, y)
		case k < 1 || k > 31:
			all = append(all, fmt.Sprintf("%s-%02d", y, n))
		default:
			all = append(all, fmt.Sprintf("%s-%02d-%02d", y, n, k))
		}
	}
	for _, at := range dateRe.FindAllStringSubmatchIndex(s, -1) {
		if era := eraRe.FindStringSubmatch(s[at[1]:]); era != nil && era[1]+era[2] != "" { // before Christ
			continue
		}
		m := make([]string, len(at)/2)
		for i := range m {
			if at[2*i] >= 0 {
				m[i] = s[at[2*i]:at[2*i+1]]
			}
		}
		switch {
		case m[1] != "":
			put(m[1], m[2], m[3])
		case m[4] != "":
			put(m[6], fmt.Sprint(monthOf(m[5])), m[4])
		case m[7] != "":
			put(m[9], fmt.Sprint(monthOf(m[7])), m[8])
		case m[10] != "":
			put(m[11], fmt.Sprint(monthOf(m[10])), "")
		case m[12] != "":
			put(m[12], m[13], "")
		case m[14] != "": // 07.10.1970 begins with the day, and of 07/10/1970 nobody can tell
			if a, _ := strconv.Atoi(m[14]); a > 12 || m[15] == "." {
				put(m[17], m[16], m[14])
			} else if b, _ := strconv.Atoi(m[16]); b > 12 {
				put(m[17], m[14], m[16])
			} else {
				put(m[17], "", "")
			}
		default:
			put(m[18], "", "")
		}
	}
	return all
}

// ---------- names ----------

// greekAs is a Greek letter as names are typed: the α of α7.
var greekAs = map[rune]string{'α': "a", 'β': "b", 'γ': "g", 'δ': "d", 'ε': "e", 'λ': "l", 'μ': "m", 'µ': "m", 'π': "pi", 'σ': "s", 'ω': "o"}

var namesAsideRe = regexp.MustCompile(`\([^()]*\)|\[[^\[\]]*\]`)

// nameTokens is a name's words as its forms share them: small letters without marks, what's joined by a hyphen or a point as
// one ("X-T1" is xt1), with a point only between two figures, and a plus as a word of its own kind, since an S8+ is no S8.
func nameTokens(s string) (out []string) {
	var b strings.Builder
	end := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	name := []rune(foldName(s))
	for i, r := range name {
		switch {
		case r == '.' && b.Len() > 0 && i > 0 && i+1 < len(name) && unicode.IsDigit(name[i-1]) && unicode.IsDigit(name[i+1]):
			b.WriteRune(r) // Harbor OS 1.0 is no Harbor OS 10
		case unicode.Is(unicode.Mn, r):
		case greekAs[r] != "":
			b.WriteString(greekAs[r])
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case r == '+' && b.Len() > 0:
			b.WriteString("plus")
		case r == '#' && b.Len() > 0:
			b.WriteString("sharp")
		case r == '&':
			end()
			out = append(out, "and")
		case r == '-' || r == '.' || r == '\'' || r == '_':
			if r == '-' && b.Len() == 0 {
				end()
			}
		default:
			end()
		}
	}
	end()
	for i := 0; i+1 < len(out); i++ { // Alpha 7, Alpha A7 and α7 are one
		if a, _ := utf8.DecodeRuneInString(out[i+1]); out[i] == "alpha" && (unicode.IsDigit(a) || a == 'a' && len(out[i+1]) > 1 && unicode.IsDigit(rune(out[i+1][1]))) {
			out[i+1] = "a" + strings.TrimPrefix(out[i+1], "a")
			out = slices.Delete(out, i, i+1)
		}
	}
	return out
}

// strays is the other thing some words are about, "" when they aren't: they name that one and not this. at is where the
// value stands: of a row that sets several beside each other its own part counts.
func (t *tableThing) strays(words string, at int, all []*tableThing) string {
	if at >= 0 && strings.Contains(words, " | ") {
		from, to := strings.LastIndex(words[:at], " | "), strings.Index(words[at:], " | ")
		part := words[from+1:]
		if from >= 0 {
			part = words[from+3:]
		}
		if to >= 0 {
			part = words[max(from+3, 0) : at+to]
			if from < 0 {
				part = words[:at+to]
			}
		}
		if label, _, ok := strings.Cut(part, ": "); ok {
			if o := t.strays(label, -1, all); o != "" {
				return o
			}
			if t.named(label) {
				return ""
			}
		}
	}
	line := " " + strings.Join(nameTokens(words), " ") + " "
	if it, other := t.namedIn(words); it {
		if o := t.longer(line, all); o != nil {
			return o.name
		}
		return ""
	} else if other {
		return "another version of it"
	}
	for _, o := range all {
		if o == t {
			continue
		}
		for _, m := range o.marks {
			if strings.IndexFunc(m, unicode.IsLetter) < 0 { // a film called 2012, and all others of that year
				continue
			}
			if strings.Contains(line, " "+m+" ") && (!o.bare[m] || withCapital(words, m)) && !slices.ContainsFunc(t.marks, func(x string) bool { return strings.Contains(" "+x+" ", " "+m+" ") }) {
				return o.name
			}
		}
	}
	return ""
}

// rowAbout is what speaks against a row of a list: it names something whose name only begins like the thing's, Harbor
// Industries for Harbor.
func (t *tableThing) rowAbout(words string) string {
	if !strings.Contains(words, " | ") {
		return ""
	}
	own := map[string]bool{}
	for _, n := range append([]string{t.name}, t.names...) {
		for _, w := range nameTokens(n) {
			own[w] = true
		}
	}
	for _, part := range strings.Split(words, " | ")[:2] {
		label, name, ok := strings.Cut(part, ": ")
		if !ok || notNamesRe.MatchString(label) || hasDigit(name) && !hasDigit(t.name) {
			continue
		}
		ws := nameTokens(namesAsideRe.ReplaceAllString(name, " "))
		line := " " + strings.Join(ws, " ") + " "
		if !slices.ContainsFunc(t.marks, func(m string) bool { return strings.HasPrefix(line, " "+m+" ") }) {
			continue
		}
		if slices.ContainsFunc(ws, func(w string) bool { return !own[w] && !firmWords[w] && !docStop[w] }) {
			return "that row is about " + name
		}
		return ""
	}
	return ""
}

// longer is the other thing that a line names where it seems to name this one: the Harbor 8 Plus, for the Harbor 8, or South
// Cedar Bay for Cedar Bay.
func (t *tableThing) longer(line string, all []*tableThing) *tableThing {
	for _, o := range all {
		if o == t {
			continue
		}
		for _, m := range o.marks {
			if !strings.Contains(line, " "+m+" ") || !slices.ContainsFunc(t.marks, func(x string) bool { return strings.HasPrefix(m, x+" ") || strings.HasSuffix(m, " "+x) }) {
				continue
			}
			rest := strings.ReplaceAll(line, " "+m+" ", " | ")
			if !slices.ContainsFunc(t.marks, func(x string) bool { return strings.Contains(rest, " "+x+" ") }) {
				return o
			}
		}
	}
	return nil
}

// withCapital is whether a word stands in some others as a name does: Long is a lake, and "12 miles long" says how long one is.
func withCapital(words, mark string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(words, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("()[],;:/\"“”", r) }), func(w string) bool {
		r, _ := utf8.DecodeRuneInString(w)
		return !unicode.IsLower(r) && strings.Join(nameTokens(w), " ") == mark
	})
}

// named is whether some words name the thing, in any of its forms.
func (t *tableThing) named(words string) bool {
	it, _ := t.namedIn(words)
	return it
}

// nameVersionRe is what makes another thing of a name it stands behind: an "E-M5 Mark III" is no "E-M5".
var nameVersionRe = regexp.MustCompile(`^(?:mark|mk)(?:\d+|i{1,3}|iv|vi{0,3}|ix)?$|^(?:ii|iii|iv|vi|vii|viii|ix)$`)

// namedIn is whether some words name the thing, and if not, whether they name another version of it.
func (t *tableThing) namedIn(words string) (it, other bool) {
	line := " " + strings.Join(nameTokens(words), " ") + " "
	for _, m := range t.marks {
		if len(m) < 4 && t.bare[m] && !withCapital(words, m) { // Go is a language, and so many other things go
			continue
		}
		for from := 0; ; from++ {
			i := strings.Index(line[from:], " "+m+" ")
			if i < 0 {
				break
			}
			from += i
			if next, _, _ := strings.Cut(line[from+len(m)+2:], " "); !nameVersionRe.MatchString(next) {
				return true, false
			}
			other = true
		}
	}
	if t.short != "" && strings.Contains(line, " "+t.short+" ") && (t.with == "" || strings.Contains(line, " "+t.with+" ")) {
		return true, false
	}
	return false, other
}
