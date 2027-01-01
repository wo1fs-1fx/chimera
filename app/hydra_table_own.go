package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// What a message itself lists: "the number of pages and the year of each of these books:", with sixty of them under it
// (hydra_table_plan.go). Nobody has to think of those, and none is turned away because no model knows it: each has its row,
// in the message's order, and where nothing was found the row says why. The plan names the first of them and the last, and
// a program takes whatever stands between the two.

const (
	tableMessage   = 8000 // characters of a message that whoever plans or finds gets to see
	tableAsked     = 1500 // and whoever reads about one thing
	tableOwnName   = 90
	tableOwnSample = 2 * tableLookEach // of a list that somebody looks over
	tableNoteVotes = 3                 // readings of what stands beside the names
)

var (
	exampleBeforeRe = regexp.MustCompile(`(?i)(?:\blike|\bsuch as|\be\.\s?g\.|\bfor example|\bfor instance|\bincluding|\bwie|\bz\.\s?B\.|\bzum Beispiel|\bcomme|\bcomo)(?:\s+(?:the|an?|die|der|das))?[\s,:;–-]*$`)
	moreAfterRe     = regexp.MustCompile(`(?i)^\W{0,3}(?:etc\b|and (?:so on|others?|more|similar|the like)\b|or similar\b|\.{3}|…|usw\b|und (?:so weiter|andere|weitere)\b)`)
	betweenOwnRe    = regexp.MustCompile(`\s*[,、，]\s*(?:(?:and|or|und|oder|et|y|e|&)\s+)?|\s+(?:and|or|und|oder|et|y|&)\s+`)
	justAMarkRe     = regexp.MustCompile(`^\W*\d*\W*$`)
	ownNumberRe     = regexp.MustCompile(`^\W*\d+\W+`)
	ownCommaRe      = regexp.MustCompile(`\s*[,、，]\s*(?:(?:` + ownAnds + `|` + ownPlus + `)\s+)?`)
	ownAndRe        = regexp.MustCompile(`\s+` + ownAnds + `\s+`)
	ownPlusRe       = regexp.MustCompile(`(?:\s+|\s*[–—]\s*)(?:` + ownAnds + `\s+)?` + ownPlus + `\s+`)
	ownMayPartRe    = regexp.MustCompile(`\s+` + ownAnds + `\s+|\s*—\s*`)                                                                        // what stands between two names, and in one as well
	ownTwoNamesRe   = regexp.MustCompile(`\s+/\s+|/|\s+(?:a\.?k\.?a\.?|also (?:known as|called)|alias)\s+`)                                      // one thing by two names
	ownArticleRe    = regexp.MustCompile(`^(?:the|an?|der|die|das|den|dem|le|la|les|el|los|las|il|lo|gli|i|o|os|as|de|het)\s+|^(?:l|dell)['’]`)  // before a name
	ownSizeRe       = regexp.MustCompile(`(?i)^[(\[]|^\d+(?:[.,]\d+)?[ -]?(?:[gtmk]b|g|mm|cm|in(?:ch)?|zoll|["″]|m?hz|mp|wh?|kg|ml|x)(?:\PL|$)`) // behind the plus of a Harbor S8 plus
	ownGoesOnRe     = regexp.MustCompile(`(?:,|\s` + ownAnds + `|[^\d\s]\s+` + ownPlus + `)\s*$`)                                                // a line that goes on in the next
	ownAndFirstRe   = regexp.MustCompile(`^\s*` + ownAnds + `\s+$`)                                                                              // or the next one with it
	ownGroupRe      = regexp.MustCompile(`^\W*\pL[^:,\n]*:\s*`)                                                                                  // "Utah: Arches, Zion", a line for each state
	ownHeadingRe    = regexp.MustCompile(`^#+\s|:$`)
	ownFirmRe       = regexp.MustCompile(`(?i)^(?:inc|incorporated|corp|co|ltd|llc|llp|lp|plc|gmbh|ag|s\.?a|n\.?v|jr|sr|d\.c)\.?\s*(?:$|[,;|(]|[–—-]\s|` + ownAnds + `\s)`) // of "Moors, Inc."
	ownThousandRe   = regexp.MustCompile(`^\d{3}(?:\D|$)`)
	ownPriceRe      = regexp.MustCompile(`(?i)(?:\s(?:for|at|für|à|por))?[\s,:;–—-]+(?:[$€£¥]\s?\d[\d.,]*|\d[\d.,]*\s?(?:[$€£¥]|(?:usd|eur|gbp|chf|dollars?|euros?)\b))\.?$`)
	ownNameEndsRe   = regexp.MustCompile(`^["”»*_']* *(?:$|[\r\n\t,;:|(]|[–—-]\s|[$€£¥])`)
	ownRemarkRe     = regexp.MustCompile(`^\p{Ll}`)
	ownNoteWordRe   = regexp.MustCompile(`^(?:` + ownNoteWords + `)[.,;:!?]?$`)
	ownMaybeWordRe  = regexp.MustCompile(`^(?:` + ownMaybeWords + `)$`)
	ownNoteRe       = regexp.MustCompile(`(?:^|[^\p{L}])(?:(?:` + ownNoteWords + `)(?:[^\p{L}]|$)|(?:` + ownMaybeWords + `)\s+\p{Ll}|(?:(?:to|for|from|with) (?:me|us)|of mine)(?:[^\p{L}]|$))|[$€£¥]\s?\d|\d\s?[$€£¥]|\S@\S`)
	ownSmallRe      = regexp.MustCompile(`^(?:an?|the|and|or|of|to|in|on|at|by|for|from|with|without|into|over|under|upon|as|vs?\.?|n|de|la|le|les|du|des|del|della|di|da|do|dos|das|der|die|den|dem|und|von|vom|van|zu|zum|zur|am|im|el|los|las|y|e|et|og|och|en|i|och)$`) // what a name may have in it
	ownKnownRe      = regexp.MustCompile(`(?i)\b(?:customers?|clients?|suppliers?|vendors?|contractors?|partners?|kund\p{L}*|lieferant\p{L}*|fournisseurs?|clientes?|proveedor(?:es)?|clienti|fornitor[ei]|klant(?:en)?|leveranciers?|klien\p{L}*|dostawc\p{L}*)\b`)        // whom somebody deals with
	ownTitleRe      = regexp.MustCompile(`^(?:the|an?|and|or|of|de|la|le|el|der|die|das|und|et|y|e)\b`)                                                                                                                                                                     // "The Moor, the Tide and the Harbor"
)

const ownAnds = `(?:and|or|und|oder|sowie|et|y|e|&|as well as|en|og|och|i|и|ve)`

// ownPlus is what joins two names as well and, in small letters, stands in hardly any: "Vinson Massif—plus K2" had been one mountain. The plus of a Harbor S8 plus
// is its own (plusJoins).
const ownPlus = `(?:plus|as well as|along with|together with|in addition to|sowie auch|zusammen mit|nebst|ainsi que|así como|junto con|además de|assim como|bem como|junto com|além de|così come|nonché|insieme a|oltre a|evenals|alsook|samen met)`

// ownNoteWords are words of somebody who notes something for themselves: of people they know, of money, of what's to be done. Not with
// a capital, as in "Toyota, US" and "Mi Band 8".
const ownNoteWords = `[Ii]['’]m|[Ii]['’]ve|my|he|she|him|her|his|they|them|their|you|your|owes?|paid|pays|unpaid|never|call|ask|ich|mein(?:e[mnrs]?)?|mir|mich|wir|uns(?:er(?:e[mnrs]?)?)?|nie|ruf(?:en?|t)?|zahl\p{L}*|j['’]\p{L}+|nous|notre|jamais|leurs?|votre|vos|nosotros|nuestr[oa]s?|sus?|nunca|loro|nostr[oa]|mijn|onze|nooit|nigdy`

// ownMaybeWords are such words only with an ordinary one behind them, "I love it": "Part I", "Springfield, ma", "12 yo", "5 mi" and
// "chiang mai" have them too.
const ownMaybeWords = `[Ii]|me|we|us|our|je|mon|ma|mes|yo|mis?|io|mi[ao]|mai`

// ownMarks are what parts the cells of a line, and a name from what's said of it. Those of a pasted table come first.
var ownMarks = []*regexp.Regexp{regexp.MustCompile(`\t`), regexp.MustCompile(`\s*\|\s*`), ownDashRe, regexp.MustCompile(`\s*;\s*`), regexp.MustCompile(`:(?:\s+|$)`), ownPauseRe}

var ownDashRe, ownPauseRe = regexp.MustCompile(`\s+[–—-]\s+`), regexp.MustCompile(`\s*[,、，]\s*`)

// wordPlaces is where some words stand in a text by themselves: of "Compare C with Go" the C behind the first word.
func wordPlaces(text, words string) (at []int) {
	if words == "" {
		return nil
	}
	for from := 0; ; {
		i := strings.Index(text[from:], words)
		if i < 0 {
			return at
		}
		i += from
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(words):])
		if letter := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }; !letter(before) && !letter(after) {
			at = append(at, i)
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		from = i + size
	}
}

// ownThings is the things the message itself lists, from the first the plan names to the last. None when they're only
// examples, or when more are asked for than stand there. Where these two stand in their lines says how to read the others:
// behind a number or a pupil's name, with a remark behind them, or many in one line. What stands beside a name makes no row,
// and doesn't go out in a search with it.
func (p *tablePlan) ownThings() (names []string) {
	if len(p.Listed) < 2 {
		return nil
	}
	m, first, last := p.message, strings.TrimSpace(p.Listed[0]), strings.TrimSpace(p.Listed[len(p.Listed)-1])
	inList := func(name string, from int) []int { // not where the message only speaks of it: "I've been to Zion", "Acadia is the one I know best"
		at := slices.DeleteFunc(wordPlaces(m, name), func(i int) bool { return i < from })
		if in := slices.DeleteFunc(slices.Clone(at), func(i int) bool { return !ownNameEndsRe.MatchString(m[i+len(name):]) }); len(in) > 0 {
			return in
		}
		return at
	}
	starts := inList(first, 0)
	if len(starts) == 0 || strings.Contains(first+last, "\n") {
		return nil
	}
	at := starts[0]
	ends := inList(last, at+len(first))
	if len(ends) == 0 {
		return nil
	}
	to := ends[len(ends)-1] + len(last)
	if exampleBeforeRe.MatchString(m[:at]) || moreAfterRe.MatchString(m[to:]) {
		return nil
	}
	from := len(strings.TrimRight(m[:at], "\"“„«'*_"))
	if before, _ := utf8.DecodeLastRuneInString(m[:from]); from < at && m[from] == '\'' && unicode.IsLetter(before) { // "l'Everest"
		from = at
	}
	text, begin := m[from:to], from
	if strings.Contains(text, "\n") {
		begin = strings.LastIndexByte(m[:from], '\n') + 1
		rest, _, _ := strings.Cut(m[to:], "\n") // to the line's end: the plan may have copied only how the last one begins
		text = m[begin:to] + rest
	} else if !strings.Contains(first+last, ";") { // "Portland, Oregon; Salem, Oregon"
		text = strings.ReplaceAll(text, ";", "\n")
	}
	lines := strings.Split(text, "\n")
	end := lines[len(lines)-1]
	i := strings.LastIndex(end, last)
	head, tail := nameMarkRe.ReplaceAllString(lines[0][:at-begin], ""), lines[0][at-begin+len(first):]
	lastHead, lastTail := nameMarkRe.ReplaceAllString(end[:i], ""), end[i+len(last):]
	goOn := !slices.ContainsFunc(lines[:len(lines)-1], func(l string) bool { return !ownGoesOnRe.MatchString(l) })
	comma, cell := beginsBy(ownPauseRe, tail), strings.HasSuffix(strings.TrimSpace(head), ",") // "1,Zion,Utah"
	many := comma && strings.Contains(lastHead, ",") && !cell                                  // names in one line: the last stands behind others
	var parts []string
	switch {
	case many && len(lines) > 1 && !slices.ContainsFunc(lines[1:], func(l string) bool { return squashed(l) != "" && !ownGroupRe.MatchString(l) }):
		for _, l := range lines {
			parts = append(parts, p.partsOf(ownGroupRe.ReplaceAllString(lineAlone(l), ""))...)
		}
	case len(lines) == 1, many, comma && goOn, ownAndFirstRe.MatchString(lastHead):
		by := ", "
		if goOn || len(lines[0]) > 66 { // a full line may end in the middle of a name
			by = " "
		}
		parts = p.partsOf(strings.TrimSuffix(strings.Join(lines, by)[from-begin:], lastTail))
	default:
		parts = partOfLines(lines, [2]string{head, lastHead}, [2]string{tail, lastTail})
	}
	whole := slices.ContainsFunc(p.Listed, dashName) || dashesTell(parts)
	if two := slices.DeleteFunc(slices.Clone(parts), func(s string) bool { return !dashName(s) }); !whole && len(two) > 0 && len(parts)+len(two) == p.many { // "Denali – K2" are two where just so many were asked for
		parts = strings.Split(ownDashRe.ReplaceAllString(strings.Join(parts, "\n"), "\n"), "\n")
	}
	for _, s := range parts {
		s, _, _ = strings.Cut(strings.Trim(s, "| \t\r"), "\t") // of a table that was pasted only what's named
		if at := privateIn(s); at != nil {                     // a plan may have copied all of a line about somebody
			s, _, _ = strings.Cut(s[:at[0]], "(")
			for _, mark := range ownMarks {
				s = upToMark(s, mark)
			}
		}
		if s = ownPriceRe.ReplaceAllString(s, ""); !whole || !dashName(s) {
			s = nameOfLine(s)
		}
		if strings.Count(s, ")") > strings.Count(s, "(") { // the last one of some that stood in brackets
			s = strings.TrimSuffix(strings.TrimRight(s, " ."), ")")
		}
		if s = cutAtWord(strings.TrimPrefix(strings.Trim(lineAlone(s), "\"“”„«»`*_ ,;|"), "the "), tableOwnName); squashed(s) != "" {
			names = append(names, s)
		}
	}
	joined := 0 // of them two may stand in one piece (cutApart)
	for _, s := range names {
		joined += len(mayBeTwo(s))
	}
	if len(names) < 2 || p.many > len(names)+len(names)/4+joined {
		return nil
	}
	return names
}

// mayBeTwo is how a name may be cut in two, each way with both halves.
func mayBeTwo(s string) (ways [][2]string) {
	for _, at := range ownMayPartRe.FindAllStringIndex(s, -1) {
		if a, b := s[:at[0]], ownArticleRe.ReplaceAllString(s[at[1]:], ""); partsNames(s, at) && namesMeet(a, b) && utf8.RuneCountInString(a) > 1 && utf8.RuneCountInString(b) > 1 {
			ways = append(ways, [2]string{a, b})
		}
	}
	return ways
}

func beginsBy(mark *regexp.Regexp, s string) bool {
	at := mark.FindStringIndex(s)
	return at != nil && at[0] == 0
}

// partsNames is whether a mark stands between two names, or a name and what's said of it: not in brackets or quotes, in a
// figure, or before the "Inc." of a company.
func partsNames(s string, at []int) bool {
	a, b := s[:at[0]], s[at[1]:]
	if a == "" || strings.Count(a, "(") > strings.Count(a, ")") {
		return false
	}
	if i := strings.LastIndexAny(a, "\"“”„"); i >= 0 { // the last one opens some, unless a word or a figure stands right before it: “Heat”, 55"
		if before, _ := utf8.DecodeLastRuneInString(a[:i]); i == 0 || unicode.IsSpace(before) || strings.ContainsRune("([", before) {
			return false
		}
	}
	mark := s[at[0]:at[1]]
	return !strings.Contains(mark, ",") || strings.ContainsFunc(mark, unicode.IsLetter) || !ownFirmRe.MatchString(b) && !(at[1]-at[0] == 1 && figureDigit(a[len(a)-1]) && ownThousandRe.MatchString(b)) // but ", and D.C." is the next one
}

// upToMark is some words up to the first mark that parts them.
func upToMark(s string, mark *regexp.Regexp) string {
	for _, at := range mark.FindAllStringIndex(s, -1) {
		if partsNames(s, at) {
			return s[:at[0]]
		}
	}
	return s
}

// partsOf cuts a line into the names in it. Where it has commas, an "and" parts two of them only before the last name:
// Trinidad and Tobago is one country. What the plan names is never cut.
func (p *tablePlan) partsOf(text string) (parts []string) {
	var named [][2]int
	for _, n := range p.Listed {
		n = strings.TrimSpace(n)
		for _, i := range wordPlaces(text, n) {
			named = append(named, [2]int{i, i + len(n)})
		}
	}
	marks := func(re *regexp.Regexp) [][]int {
		return slices.DeleteFunc(re.FindAllStringIndex(text, -1), func(at []int) bool {
			return !partsNames(text, at) || slices.ContainsFunc(named, func(n [2]int) bool { return at[0] >= n[0] && at[1] <= n[1] })
		})
	}
	cuts, ands := marks(ownCommaRe), marks(ownAndRe)
	for i, at := range cuts { // "plus belle la vie" is the name of a series
		if k := strings.LastIndex(text[at[0]:at[1]], "plus"); k >= 0 && !plusJoins(text[:at[0]], text[at[1]:]) {
			cuts[i] = []int{at[0], at[0] + k}
		}
	}
	if n := len(cuts); n > 0 {
		ands = slices.DeleteFunc(ands, func(at []int) bool { return at[0] < cuts[n-1][1] })
		ands = ands[max(len(ands)-1, 0):]
	}
	cuts = append(cuts, ands...)
	plus := slices.DeleteFunc(marks(ownPlusRe), func(at []int) bool {
		a, b := text[:at[0]], text[at[1]:]
		return slices.ContainsFunc(cuts, func(x []int) bool { return at[0] < x[1] && x[0] < at[1] }) || !namesMeet(a, b) || strings.Contains(text[at[0]:at[1]], "plus") && !plusJoins(a, b)
	})
	cuts = append(cuts, plus...)
	slices.SortFunc(cuts, func(a, b []int) int { return a[0] - b[0] })
	from := 0
	for _, at := range cuts {
		parts, from = append(parts, text[from:at[0]]), at[1]
	}
	return append(parts, text[from:])
}

// namesMeet is whether a name ends and another one begins where a list is to be cut: of a list in small letters nobody can tell, so there it counts.
func namesMeet(a, b string) bool {
	if i := strings.LastIndexAny(a, ",;、，"); i >= 0 {
		a = a[i+1:]
	}
	up := func(w string) bool {
		r, _ := utf8.DecodeRuneInString(strings.TrimLeft(w, "\"“”„«»'’([*_"))
		return unicode.IsUpper(r) || unicode.IsDigit(r) || unicode.IsLetter(r) && !unicode.IsLower(r)
	}
	first, _, _ := strings.Cut(ownArticleRe.ReplaceAllString(strings.TrimSpace(b), ""), " ")
	if squashed(first) == "" || squashed(a) == "" {
		return false
	}
	return up(first) && slices.ContainsFunc(strings.Fields(a), up) || strings.ToLower(a+b) == a+b && !ownAndRe.MatchString(" "+first+" ")
}

// plusJoins is whether a "plus" stands between two names and isn't the end of the first one or the beginning of the second. Behind "Harbor S8 plus" may stand how big it
// is, and who writes all in small letters has it in "harbor s8 plus vs harbor s9" and "disney plus hotstar" as well: there only the one before the last name
// joins, and none behind a figure.
func plusJoins(a, b string) bool {
	if ownSizeRe.MatchString(b) {
		return false
	}
	before, _ := utf8.DecodeLastRuneInString(strings.TrimRight(a, " "))
	return strings.ToLower(a+b) != a+b && namesMeet(a, b) || strings.ToLower(a+b) == a+b && !unicode.IsDigit(before) && !strings.ContainsAny(b, ",;、，")
}

// cutApart parts what stands in one piece in a list and is two names, "K2 and Lhotse" before its last comma, or "Vinson Massif—K2". Trinidad and
// Tobago is one country and Simon & Garfunkel are one duo, so a program doesn't cut there by itself: Wikipedia has to have both halves, each as a thing
// of the table's kind, and nothing under the two together. Where as many names stand there as rows were asked for none is missing.
func (r *tableRun) cutApart(names []string) (out []string) {
	if r.p.many > 0 && len(names) >= r.p.many || r.l.stopped() {
		return names
	}
	var ask []string
	for _, s := range names {
		for _, two := range mayBeTwo(s) {
			ask = append(ask, s, two[0], two[1])
		}
	}
	if len(ask) == 0 {
		return names
	}
	ctx, stop := context.WithDeadline(r.l.ctx, r.until(.2))
	defer stop()
	arts, err := r.web.articles(ctx, ask)
	if err != nil {
		return names
	}
	one := func(name string) bool {
		a := arts[name]
		return a != nil && a.Props.Disambiguation == nil && !a.ToSection && r.p.kin(a)
	}
	for _, s := range names {
		ways := mayBeTwo(s)
		if k := slices.IndexFunc(ways, func(two [2]string) bool { return arts[s] == nil && one(two[0]) && one(two[1]) }); k >= 0 {
			out = append(out, ways[k][0], ways[k][1])
		} else {
			out = append(out, s)
		}
	}
	return out
}

// twoNamesOf is the names of a thing that the person calls by two at once: "Puncak Jaya / Carstensz Pyramid". Under the two together no page has it. None
// for AC/DC, TCP/IP and 9/11, but "K2 / Godwin-Austen", where the slash stands by itself.
func twoNamesOf(s string) (names []string) {
	from, marks := 0, ownTwoNamesRe.FindAllStringIndex(s, 3)
	apart := !slices.ContainsFunc(marks, func(at []int) bool { return at[1]-at[0] == 1 })
	for _, at := range append(marks, []int{len(s), len(s)}) {
		n, letters := strings.Trim(s[from:at[0]], "\"“”„«»*_ "), 0
		for _, r := range n {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		if letters < 3 && !(letters > 0 && hasDigit(n) && apart) || !namesMeet(n, n) {
			return nil
		}
		names, from = append(names, n), at[1]
	}
	if len(names) < 2 {
		return nil
	}
	return names
}

// partOfLines is what the lines of a list name, one thing a line. What stands before the first name and the last says where in
// a line each stands, in the second cell of a pasted table or behind an author's name, and what stands behind them where it ends.
func partOfLines(lines []string, heads, tails [2]string) (parts []string) {
	cell, mark := 0, -1
	for i, re := range ownMarks {
		head, end := strings.TrimRight(heads[0], "\"“”'*_"), re.FindAllStringIndex(heads[1], -1)
		if all := re.FindAllStringIndex(head, -1); len(all) > 0 && all[len(all)-1][1] == len(head) && len(end) == len(all) || i < 2 && re.MatchString(heads[0]+tails[0]) {
			cell, mark = len(all), i
			break
		}
	}
	behind := [2]int{-1, -1}
	for k, s := range tails {
		s = strings.TrimLeft(s, "\"“”'*_")
		if at := namesAsideRe.FindStringIndex(s); at != nil && strings.TrimSpace(s[:at[0]]) == "" { // "Zion (Utah): Hiking"
			s = s[at[1]:]
		}
		i := slices.IndexFunc(ownMarks, func(re *regexp.Regexp) bool { return beginsBy(re, s) })
		if i > 1 && ownRemarkRe.MatchString(s[ownMarks[i].FindStringIndex(s)[1]:]) { // ordinary words behind this one: a model says of each line what they are (namesAlone)
			continue
		}
		behind[k] = i
	}
	// The cells of a pasted table end the name in every line. Any other mark does so only where it ends both of these names: "Rome, Geburtsort"
	// may stand in one list with "Paris, Texas".
	var ends []*regexp.Regexp
	for k, i := range behind {
		if i >= 0 && (i < 2 || behind[0] == behind[1]) && (k == 0 || i != behind[0]) {
			ends = append(ends, ownMarks[i])
		}
	}
	points := nameMarkRe.MatchString(lines[0]) && nameMarkRe.MatchString(lines[len(lines)-1])
	for _, l := range lines {
		s := lineAlone(l)
		if squashed(s) == "" || ownHeadingRe.MatchString(s) || points && !nameMarkRe.MatchString(l) { // a heading over some of them
			continue
		}
		if mark >= 0 {
			cells := ownMarks[mark].Split(s, map[bool]int{true: -1, false: cell + 1}[mark < 2]) // behind a dash or a colon the name may have one of its own
			if cell >= len(cells) {
				continue
			}
			s = cells[cell]
		} else if s = strings.TrimPrefix(s, heads[0]); justAMarkRe.MatchString(heads[0]) && hasDigit(heads[0]) { // "1 Zion"
			s = ownNumberRe.ReplaceAllString(s, "")
		}
		for _, re := range ends {
			s = upToMark(s, re)
		}
		parts = append(parts, s)
	}
	return parts
}

// nameBefore is a line up to where it goes on in ordinary words: "Bank of Harland" of "Bank of Harland owes me $4,200". In one without
// capitals that's where somebody is spoken of: "cedar freight" of "cedar freight they never call".
func nameBefore(s string) string {
	ws := strings.Fields(s)
	low := len(ws) > 0 && ownRemarkRe.MatchString(ws[0]) && strings.ToLower(ws[0]) == ws[0] // and not "iPhone 13 belongs to Mia"
	for i, w := range ws {
		note := ownNoteWordRe.MatchString(w) || ownMaybeWordRe.MatchString(w) && i+1 < len(ws) && ownRemarkRe.MatchString(ws[i+1])
		if i > 0 && ownRemarkRe.MatchString(w) && (low && note || !low && !ownSmallRe.MatchString(w)) {
			for i > 1 && ownSmallRe.MatchString(ws[i-1]) {
				i--
			}
			return strings.TrimRight(strings.Join(ws[:i], " "), " ,;:")
		}
	}
	return s
}

const ownPiecesWords = `%s

They list the things themselves, and behind some names there's something else. Say of each piece what it is:
%s

PLACE: where the thing is or comes from
YEAR: a year or a day of it
WHO: who wrote, made or played it
KIND: which form of it, like a version, a color, a size, an edition, or another name for it
TITLE: it's a part of its name or title
NOTE: something they noted for themselves, like what they think of it, whom they know there or who's the boss, what happened with it or what's still to be done
Answer with a line for each piece and nothing else: its number and one of these words.`

var (
	ownPieceRe = regexp.MustCompile(`\s*,\s*|\s*;\s*|\s*:\s+|\s*[(\[]\s*|\s+[–—-]\s*|\s*[–—]\s+|\s*[、，；：（［【]\s*`)
	ownSaidRe  = regexp.MustCompile(`(?m)^\W*(\d{1,2})\W+(PLACE|YEAR|WHO|KIND|TITLE|NOTE)\b`)
)

// ownPiece is something that stands behind a name of the message's list, from its mark on.
type ownPiece struct {
	line, from, to int
	before, text   string
	bare           bool // no mark stands before it
}

const (
	ownOpens, ownCloses = "([（［【", ")]）］】"
	ownEdges            = " \t,.;:、，；：–—-"
)

// ownPieces is what stands behind the name in a line, piece by piece: behind a comma, a dash or in brackets, or where it goes on in
// ordinary words.
func ownPieces(line int, s string) (out []ownPiece) {
	var marks [][]int
	for _, at := range ownPieceRe.FindAllStringIndex(s, -1) {
		if at[0] > 0 && partsNames(s, at) {
			marks = append(marks, at)
		}
	}
	if n := len(nameBefore(s)); n < len(s) && (len(marks) == 0 || n < marks[0][0]) {
		marks = slices.Insert(marks, 0, []int{n, n})
	}
	for k, at := range marks {
		end := len(s)
		if k+1 < len(marks) {
			end = marks[k+1][0]
		}
		if mark := strings.TrimSpace(s[at[0]:at[1]]); mark != "" && strings.Contains(ownOpens, mark) { // what's in brackets ends with them: "Dune (seen twice) Part Two"
			if i := strings.LastIndexAny(s[at[1]:end], ownCloses); i >= 0 {
				_, size := utf8.DecodeRuneInString(s[at[1]+i:])
				end = at[1] + i + size
			}
		}
		if text := strings.Trim(s[at[1]:end], ownEdges+ownOpens+ownCloses); text != "" {
			out = append(out, ownPiece{line, at[0], end, strings.TrimSpace(s[:at[0]]), text, at[0] == at[1]})
		}
	}
	return out
}

// namesAlone is the names of a list in the message without what the person noted beside them, where a program can't tell: "Cedar Mills,
// they never answer" has a note, and a film called "Hello, my name is Ida" has none. A model says what each piece is, before anything is
// looked up. Asked for the name alone it made Paris of "Paris, Texas" now and then, and a choice between kinds it gets right.
func (r *tableRun) namesAlone(names []string) []string {
	const each = 40
	var all []ownPiece
	names = slices.Clone(names)
	for i, s := range names {
		names[i] = strings.Join(strings.Fields(s), " ")
		all = append(all, ownPieces(i, names[i])...)
	}
	if len(all) == 0 || r.l.stopped() {
		return names
	}
	var jobs []hydraJob[map[int]string]
	for n := range tableNoteVotes * ((len(all) + each - 1) / each) { // each part several times: now and then a model takes "their boss is Marc" for who made it
		from, title := n/tableNoteVotes*each, "The names in the list"+[]string{"", ", a second reading", ", a third reading"}[n%tableNoteVotes]
		part := all[from:min(from+each, len(all))]
		var b strings.Builder
		for k, x := range part {
			fmt.Fprintf(&b, "%d. behind “%s”: %s\n", k+1, x.before, x.text)
		}
		jobs = append(jobs, hydraJob[map[int]string]{Key: fmt.Sprint(n), Do: func(ctx context.Context, on hydraLane) (map[int]string, error) {
			most := 60 + 8*len(part)
			said, err := r.ask(ctx, on, hydraPrompt{Phase: "find", Title: title, Doing: "reading", Most: answerTime(on, most), Tokens: most, Words: fmt.Sprintf(ownPiecesWords, r.p.frameFor(tableAsked), strings.TrimSpace(b.String()))})
			if err != nil {
				return nil, err
			}
			is := map[int]string{}
			for _, m := range ownSaidRe.FindAllStringSubmatch(said.Text, -1) {
				if n, _ := strconv.Atoi(m[1]); n > 0 && n <= len(part) {
					is[from+n-1] = m[2]
				}
			}
			if 2*len(is) < len(part) {
				return nil, errors.New("it didn't say what they are")
			}
			return is, nil
		}})
	}
	said := tableShare(r.l, hydraPool{Until: time.Now().Add(45 * time.Second), Tries: 2}, jobs)
	votes, notes, titles, forms := map[int]int{}, map[int]int{}, map[int]int{}, map[int]int{}
	for _, got := range said {
		for k, kind := range got {
			votes[k]++
			switch kind {
			case "WHO": // of a company that's as often somebody they know there
				if r.p.firms || ownKnownRe.MatchString(r.p.One) {
					notes[k]++
				}
			case "NOTE":
				notes[k]++
			case "TITLE":
				titles[k]++
			case "KIND":
				forms[k]++
			}
		}
	}
	out, figure, times := slices.Clone(names), map[int]bool{}, map[string]int{}
	for k, x := range slices.Backward(all) { // from the end, so that the places before it stay right
		// Most of them say so; or one word in it is a sure sign, and most don't call it a title, like "Hello, my name is Ida"; or as many say
		// so as not, or nobody said anything, and it looks like one.
		if 2*notes[k] > votes[k] || 2*titles[k] <= votes[k] && ownNoteRe.MatchString(x.text) || 2*notes[k] == votes[k] && r.p.noted(x) {
			out[x.line] = out[x.line][:x.from] + out[x.line][x.to:]
			figure[x.line] = figure[x.line] || hasDigit(x.text) && !ownNoteRe.MatchString(x.text)
		}
	}
	for i, s := range out {
		if s != names[i] {
			out[i] = strings.TrimRight(s, ownEdges+"\"“”„«»")
		}
		times[squashed(out[i])]++
	}
	for i, s := range out {
		if s != names[i] && (squashed(s) == "" || times[squashed(s)] > 1 && figure[i]) { // a year or a version, which tells two of them apart
			out[i] = names[i]
		}
	}
	for k, x := range all { // "Denali (Mount McKinley)"
		if in := strings.TrimSpace(x.text); 2*forms[k] > votes[k] && namedLike(in) && !hasDigit(in) && strings.Contains(out[x.line], "("+in+")") {
			if r.also == nil {
				r.also = map[string]string{}
			}
			r.also[out[x.line]] = in
		}
	}
	return out
}

// noted is whether a piece looks like a note, where no model said what it is: it goes on in ordinary words behind a mark, and not as a title
// does or with a word for what kind of thing it is.
func (p *tablePlan) noted(x ownPiece) bool {
	return !x.bare && namedLike(x.before) && ownRemarkRe.MatchString(x.text) && !ownTitleRe.MatchString(x.text) && !slices.ContainsFunc(nameTokens(x.text), func(w string) bool { return p.kind[w] })
}

// ownCandidates is what stands in lists of the message that the plan says nothing of. What of it belongs is decided as with
// any other name.
func (p *tablePlan) ownCandidates() (all []tableFound) {
	for _, l := range listsIn(p.message) {
		if !slices.Contains([]string{"points", "numbers", "lines", "rows"}, l.Kind) {
			continue
		}
		var points []string
		about := 0
		for _, it := range l.Items {
			s, _, _ := strings.Cut(p.message[it.From:it.To], "\n")
			if l.Kind == "rows" {
				if cells := rowCells(s); len(cells) > 0 {
					s = cells[0]
				}
			}
			if slices.ContainsFunc(p.Columns, func(c *tableColumn) bool { return c.about(s) }) {
				about++
			}
			points = append(points, s)
		}
		if 2*about > len(points) { // it says what the columns are
			continue
		}
		for _, n := range nameLines(strings.Join(points, "\n"), len(points)) {
			all = append(all, tableFound{name: n, by: "model message"})
		}
	}
	return all
}

// ownLooked is those of them that whoever looks them over lets stay. Until then nothing of them goes out: a class list beside
// "a table of twenty poets" is full of children's names.
func (r *tableRun) ownLooked() (stay []tableFound) {
	all := r.p.ownCandidates()
	var names []string
	for _, f := range all {
		names = append(names, f.name)
	}
	for i, s := range r.namesAlone(names) {
		all[i].name = s
	}
	things := r.p.gather(all)
	for _, t := range things {
		r.p.settle(t)
	}
	if len(things) == 0 || r.l.stopped() {
		return nil
	}
	for _, t := range r.lookAside(things) {
		for _, n := range t.names {
			stay = append(stay, tableFound{name: n, by: "model message"})
		}
	}
	return stay
}

// lookAside has some things looked over without a word on the page about those that are turned away.
func (r *tableRun) lookAside(things []*tableThing) []*tableThing {
	n, m := len(r.left), len(r.beside)
	in := r.lookAll(things)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.left, r.beside = r.left[:n], r.beside[:m]
	return in
}

// ownList is the rows where the message lists them itself. Somebody looks over some of them all the same, before any of them
// is looked up: "cameras by these ten makers" lists makers, and then it's none.
func (r *tableRun) ownList() []*tableThing {
	names := r.p.ownThings()
	if names == nil {
		return nil
	}
	r.l.phase("find", 0, r.p.Row)
	names = r.cutApart(r.namesAlone(names))
	r.count("names found", len(names))
	var found []tableFound
	for i, n := range names {
		found = append(found, tableFound{name: n, by: "model message", row: "message", place: i + 1})
	}
	things := r.p.gather(found)
	for _, t := range things {
		if t.also = twoNamesOf(t.names[0]); len(t.also) == 0 && r.also[t.names[0]] != "" {
			t.also = []string{r.also[t.names[0]]}
		}
		if len(t.also) > 0 { // the row has the person's own words, and it's looked up by each (known)
			t.own = t.names[0]
		}
		r.p.settle(t)
		if ps := ownPieces(0, t.name); len(t.also) == 0 && len(ps) > 0 && len(squashed(ps[0].before)) > 3 { // "Michelin, Clermont-Ferrand": nobody calls it that
			t.alone, t.short, t.with = ps[0].before, strings.Join(nameTokens(ps[0].before), " "), strings.Join(nameTokens(ps[0].text), " ")
		}
	}
	var some []*tableThing
	for i := 0; i < len(things); i += max(len(things)/tableOwnSample, 1) {
		c := *things[i] // whoever looks may put two of them together, which these aren't
		c.names, c.links, c.facts, c.by = slices.Clone(c.names), slices.Clone(c.links), slices.Clone(c.facts), maps.Clone(c.by)
		some = append(some, &c)
	}
	if 2*len(r.lookAside(some)) < len(some) && !r.l.stopped() {
		return nil
	}
	r.own = true
	r.recordsOf(things)
	things = r.known(things)
	slices.SortStableFunc(things, func(a, b *tableThing) int { return a.place - b.place })
	return things
}

// ownRow is a row for something the message lists that nothing was found for, with why in each of its cells.
func (t *tableThing) ownRow(cols int, why string) *tableThing {
	now := *t
	now.cells = make([]tableCell, cols)
	for k := range now.cells {
		now.cells[k] = tableCell{Why: why}
	}
	return &now
}

// shortMessage is a message as those get it who only need to know what's asked for: where it's long, without the middle of
// its lists, and if that isn't enough without its own middle. How it ends counts as much as how it begins: what to do with
// a long list may stand behind it.
func shortMessage(s string, most int) string {
	if utf8.RuneCountInString(s) <= most {
		return s
	}
	for _, l := range slices.Backward(listsIn(s)) {
		n := len(l.Items)
		if n < 9 {
			continue
		}
		a, b := strings.LastIndexByte(s[:l.Items[3].From], '\n')+1, strings.LastIndexByte(s[:l.Items[n-2].From], '\n')+1
		if a > l.Items[2].From && b > a {
			s = s[:a] + fmt.Sprintf("(… %d more like these …)\n", n-5) + s[b:]
		}
	}
	if utf8.RuneCountInString(s) <= most {
		return s
	}
	runes := []rune(s)
	head, tail := most*2/3, most/3
	return strings.TrimSpace(string(runes[:head])) + "\n(… a part of it is left out here …)\n" + strings.TrimSpace(string(runes[len(runes)-tail:]))
}
