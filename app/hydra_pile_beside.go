package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What stands in a request beside the list that was taken, and looks like it (hydra_pile.go): the main dishes after the
// starters, five more products under the next heading, three names after an empty line. Until Dec 29 2026 one list was all a
// pile could take, the others stayed in the request, and the run said "All 12 dishes are done" of 23. A program can't tell the
// main dishes from the nine rules before them, which are numbered alike. So it finds what there is, a model says whether the job
// is wanted for that as well (alikeOthers), and what is, is taken along, each under its heading. Where nobody can be asked, the
// person is told what was taken (tookWords).

const (
	besideMost = 8 // others that a model is asked about
	lastMost   = 8 // paragraphs of the last thing, and of what follows it, that it's shown
)

// listsBeside is the other lists of a request that look like this one, down to a single thing, and stand in none of its things.
func listsBeside(goal string, l textList) (out []textList) {
	lines := linesOfText(goal)
	held := make([]bool, len(lines))
	k := 0
	for i, line := range lines {
		for k < len(l.Items) && l.Items[k].To <= line.from {
			k++
		}
		held[i] = k < len(l.Items) && l.Items[k].From <= line.from
	}
	var all []textList
	switch l.Kind {
	case "numbers":
		if all = numberLists(lines, 1); l.point() != "" { // "- Apple 1" and "- Brie" are points of one kind
			all = append(all, pointLists(lines, held, 1)...)
		}
	case "points":
		all = append(pointLists(lines, held, 1), numberLists(lines, 1)...)
	case "rows":
		all = rowLists(goal, lines, 1)
	case "objects":
		all = objectLists(goal, 1)
	case "headings":
		all = headingLists(lines, held, 1)
	case "lines":
		all = linesBeside(lines, l)
	}
	for _, o := range all {
		if !o.unsure && (o.alike(l) || o.nearly(l)) && !o.touches(l) && !slices.ContainsFunc(out, o.touches) {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b textList) int { return a.from() - b.from() })
	return out
}

// lineEach is whether nearly all things of a list with numbers or points are a single line.
func (l textList) lineEach(goal string) bool {
	n := 0
	for _, it := range l.Items[:len(l.Items)-1] {
		if !strings.Contains(goal[it.From:it.To], "\n") {
			n++
		}
	}
	return (l.Kind == "numbers" || l.Kind == "points") && n > 0 && 4*n >= 3*(len(l.Items)-1)
}

// looseLine is where the first line below a thing's own begins that may be no piece of it, 0 for none: it isn't indented, nor does it go
// on in the middle of a sentence. "Suite 211" below the last of the rooms, a point that has lost its dash.
func looseLine(text string) int {
	lines := linesOfText(text)
	for _, l := range lines[1:] {
		r, _ := utf8.DecodeRuneInString(strings.TrimLeft(l.s, "(\"'“„«*_"))
		if !l.blank() && !strings.HasPrefix(l.s, " ") && !strings.HasPrefix(l.s, "\t") && !unicode.IsLower(r) && (!isDate(l.s) || isDate(lines[0].s)) {
			return l.from
		}
	}
	return 0
}

// lines is the lines from here to there as things of a list, though they stand within one of its own or between two.
func (l textList) lines(goal string, from, to int) textList {
	out := textList{Kind: l.Kind, looks: l.looks, within: true}
	for _, x := range linesOfText(goal[from:to]) {
		if !x.blank() {
			out.Items = append(out.Items, textItem{From: from + x.from, To: from + x.to, N: len(out.Items) + 1, Name: strings.TrimSpace(x.s)})
		}
	}
	return out
}

// sortOut sees to what stands below a thing and may be none of its own. A line like "Tuesday:" may be a heading for those after it (Next),
// unless many of them end like that. Where they're a line each it's no piece of the one above it, and any other line there may be a thing
// that has lost its number or its dash: so a model is asked about it as about the lists beside this one.
func (p *pile) sortOut(goal string, l textList, items []textItem, aLine bool) {
	at := func(it textItem) int { // where the last line begins when it's a heading, 0 when it isn't
		text := goal[it.From:it.To]
		if i := strings.LastIndexByte(text, '\n') + 1; i > 0 && headsOthers(text[i:]) {
			return i
		}
		return 0
	}
	last, heads := len(items)-1, 0
	for _, it := range items[:last] {
		if at(it) > 0 {
			heads++
		}
	}
	for k := range items[:last] {
		it := &items[k]
		switch i := at(*it); {
		case i == 0 || it.Next > 0 || 3*heads > len(items):
		case aLine:
			it.To = it.From + len(strings.TrimRight(goal[it.From:it.From+i], " \t\r\n"))
		default:
			it.Next = it.From + i
		}
		if i := looseLine(goal[it.From:it.To]); aLine && i > 0 {
			p.within = append(p.within, l.lines(goal, it.From+i, it.To))
		}
	}
}

// manyAlike is the longest of some lists with those of the same make.
func manyAlike(lists []textList) []textList {
	if len(lists) == 0 {
		return nil
	}
	most := slices.MaxFunc(lists, func(a, b textList) int { return len(a.Items) - len(b.Items) })
	return slices.DeleteFunc(slices.Clone(lists), func(l textList) bool { return !l.alike(most) })
}

// alike is whether two lists are of the same make.
func (l textList) alike(other textList) bool {
	return l.Kind == other.Kind && l.looks == other.looks || l.point() != "" && l.point() == other.point()
}

// nearly is whether two lists with numbers differ only in the word before those, the days of March and of April, rooms and suites, or only in
// the marks around them, "Mail 1 (Mia Berg):" and "Mail 1:".
func (l textList) nearly(other textList) bool {
	a, b := strings.Split(l.looks, "\x00"), strings.Split(other.looks, "\x00") // indent, level, mark, word, mark, block
	if l.Kind != "numbers" || other.Kind != "numbers" || len(a) != len(b) || a[3] == "" || b[3] == "" {
		return false
	}
	if a[1] == b[1] && oneWord(a[3]) == oneWord(b[3]) && a[5] == b[5] {
		return true
	}
	a[3], b[3] = "", ""
	return slices.Equal(a, b)
}

// point is the mark and the indent of a list of points, also where each has a number: "- Apple 1". "" for any other.
func (l textList) point() string {
	switch l.Kind {
	case "points":
		return dashes.Replace(l.looks)
	case "numbers":
		if at := strings.Split(l.looks, "\x00"); len(at) > 2 && at[1] == "0" && len([]rune(at[2])) == 1 && strings.Contains("-*•·▪◦‣–—+", at[2]) {
			return strconv.Itoa(len(at[0])) + dashes.Replace(at[2])
		}
	}
	return ""
}

// dashes makes one of them all: a program that writes letters turns some of them into longer ones.
var dashes = strings.NewReplacer("–", "-", "—", "-")

// ofPoints is whether a numbered list is only some of the points of a longer one: "- Room 1" to "- Room 9", "- Kitchen", "- Cellar".
// Taken by itself, its last thing would swallow what comes after it. Points that most of the things have are pieces of them, and
// so is one below a number that only counts, "- 9. Room 9".
func (l textList) ofPoints(lines []textLine) bool {
	made := strings.Split(l.looks, "\x00") // its indent, its level, its mark, its word
	if l.point() == "" || made[3] == "" {
		return false
	}
	with, k := map[int]bool{}, 0
	for _, x := range lines {
		for k < len(l.Items) && x.from >= l.Items[k].To {
			k++
		}
		if k == len(l.Items) || x.from <= l.Items[k].From {
			continue
		}
		if m := pointRe.FindStringSubmatch(x.s); m != nil && strconv.Itoa(len(m[1]))+dashes.Replace(m[2]) == l.point() {
			with[k] = true
		}
	}
	return len(with) > 0 && 3*len(with) < 2*len(l.Items)
}

// touches is whether a thing of one list stands where one of the other does.
func (l textList) touches(other textList) bool {
	if l.to() <= other.from() || other.to() <= l.from() {
		return false
	}
	return slices.ContainsFunc(l.Items, func(a textItem) bool {
		return slices.ContainsFunc(other.Items, func(b textItem) bool { return a.From < b.To && b.From < a.To })
	})
}

// linesBeside is the lines around a list of plain lines that are as short: only what an empty line or a few words for a heading
// part from it. Whether "Ida" is one more name and "Keep it short" is none, a model says.
func linesBeside(lines []textLine, l textList) (out []textList) {
	longest, ends := 0, 0
	for _, it := range l.Items {
		longest = max(longest, it.To-it.From)
	}
	at := func(pos int) int {
		return slices.IndexFunc(lines, func(x textLine) bool { return x.from <= pos && pos <= x.to })
	}
	first, last := at(l.from()), at(l.Items[len(l.Items)-1].From)
	ends = len(lines)
	for i := last + 1; i < ends; {
		for i < ends && lines[i].blank() {
			i++
		}
		j := i
		for j < ends && !lines[j].blank() && lines[j].fence == lines[first].fence {
			j++
		}
		if j == i {
			break
		}
		block := lines[i:j]
		if pileHeadingRe.MatchString(block[0].s) {
			block = block[1:]
		}
		block = afterColon(block)
		if len(block) == 0 { // a heading by itself: what it's for comes after it
			i = j
			continue
		}
		more := textList{Kind: "lines", looks: l.looks}
		for _, x := range block {
			if x.to-x.from > max(2*longest, longest+20) {
				return out
			}
			more.Items = append(more.Items, textItem{From: x.from, To: x.to, N: len(more.Items) + 1, Name: strings.TrimSpace(x.s)})
		}
		out = append(out, more)
		i = j
	}
	return out
}

// headingOf is the heading a list stands under: the line above it, when that's one or a few words. A line that says what's to be
// done is none.
func headingOf(goal string, l textList) string {
	lines := linesOfText(goal[:l.from()])
	for i := len(lines) - 1; i >= 0; i-- {
		s := strings.TrimSpace(lines[i].s)
		if s == "" || strings.HasPrefix(s, "|") || l.Head != "" && strings.Contains(l.Head, s) || lines[i].fence < 0 {
			continue
		}
		said := strings.TrimSpace(strings.Trim(s, "#*_: "))
		words := strings.Fields(alikeText(said))
		marked := pileHeadingRe.MatchString(s) || strings.HasSuffix(strings.TrimRight(s, "*_ "), ":") || strings.HasPrefix(s, "**") && strings.HasSuffix(s, "**")
		if len(words) > 5 || utf8.RuneCountInString(said) > 40 || strings.HasSuffix(said, ".") || !marked && (l.Kind == "lines" || len(words) > 3) ||
			slices.ContainsFunc(words, func(w string) bool {
				return slices.Contains([]string{"each", "every", "these", "following", "all", "this", "them"}, w)
			}) {
			return ""
		}
		return brackets.Replace(said)
	}
	return ""
}

// brackets has a heading's in another make, since the marks before the answers stand in those: [[Bugs (urgent) 3]].
var brackets = strings.NewReplacer("[", "(", "]", ")")

// together is several lists as one, in the order they stand in, each with its heading.
func together(goal string, lists []textList) textList {
	lists = slices.Clone(lists)
	slices.SortFunc(lists, func(a, b textList) int { return a.from() - b.from() })
	all := lists[0]
	if len(lists) == 1 {
		return all
	}
	heads, seen := make([]string, len(lists)), map[string]bool{}
	named := true
	for k, l := range lists {
		heads[k] = headingOf(goal, l)
		named = named && heads[k] != "" && !seen[alikeText(heads[k])]
		seen[alikeText(heads[k])] = true
	}
	all.Items, all.Numbered = nil, all.Kind == "numbers"
	last := -1
	for k, l := range lists {
		for _, it := range l.Items {
			if it.Under = heads[k]; !named { // then they're told apart by a letter
				it.Under = ""
			}
			it.In = k
			all.Numbered, last = all.Numbered && l.Numbered && it.N > last, it.N
			all.Items = append(all.Items, it)
		}
	}
	if !all.Numbered {
		for k := range all.Items {
			all.Items[k].N = k + 1
		}
	}
	return all
}

// saidBeside is what a model is told of the lists beside the one that was taken, each with a letter and a number of its own.
func saidBeside(goal string, lists []textList) string {
	var b strings.Builder
	for k, l := range lists {
		first, last := l.Items[0], l.Items[len(l.Items)-1]
		short := func(it textItem) string {
			line, _, _ := strings.Cut(strings.TrimSpace(goal[it.From:it.To]), "\n")
			return "“" + shortLine(line, 80) + "”"
		}
		fmt.Fprintf(&b, "\n   P%d: ", k+1)
		if head := headingOf(goal, l); head != "" && !l.within {
			fmt.Fprintf(&b, "under “%s” ", head)
		}
		if len(l.Items) == 1 {
			fmt.Fprintf(&b, "%s", short(first))
		} else {
			fmt.Fprintf(&b, "%d from %s to %s", len(l.Items), short(first), short(last))
		}
	}
	return b.String()
}

// heldFor says what else in the request looks like the things, once a model has said what it is (alikeOthers), by where each list
// begins. Rules and an example are told of in the block only: the person knows that they're none. Anything else stays in the note.
func (p *pile) heldFor(goal string, is map[int]string) {
	var left []textList
	var said []string
	for _, l := range p.beside {
		what := map[string]string{"rules": "rules", "example": "an example"}[is[l.from()]]
		if l.within && what == "" && is[l.from()] != "" { // a piece of the thing it stands in
			continue
		}
		if what == "" {
			left = append(left, l)
			continue
		}
		said = append(said, fmt.Sprintf("%s from “%s” on %s taken for %s.", upperFirst(map[bool]string{true: "the one", false: "the " + fmtNum(len(l.Items))}[len(l.Items) == 1]), l.beginsWith(goal), map[bool]string{true: "was", false: "were"}[len(l.Items) == 1], what))
	}
	p.took, p.held = p.tookWords(goal, left), strings.Join(said, " ")
}

// beginsWith is a list's first line.
func (l textList) beginsWith(goal string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(goal[l.from():l.Items[0].To]), "\n")
	return shortLine(line, 60)
}

// tookWords says for the person what was taken, where the request can be counted in another way: something in it looks like the
// things and isn't among them (left), or its own words name another number. "" when all counts agree.
func (p *pile) tookWords(goal string, left []textList) string {
	n, from := 0, ""
	for _, l := range left {
		if n += len(l.Items); from == "" {
			from = l.beginsWith(goal)
		}
	}
	said, k := "", p.saidNumber()
	switch taken := fmt.Sprintf("Taken were the %s %s from %s to %s.", fmtNum(len(p.things)), p.many, p.which([]int{0}), p.which([]int{len(p.things) - 1})); {
	case n > 0:
		said = fmt.Sprintf("%s Not taken: %s that look%s like them, from “%s” on.", taken, countOf(n, "more", "more"), map[bool]string{true: "s"}[n == 1], from)
	case k > 0 && k != len(p.things):
		said = fmt.Sprintf("%s Your message speaks of %s.", taken, fmtNum(k))
	}
	if p.postscript != "" {
		said += fmt.Sprintf(" “%s” at the end was read as a part of the last %s. If you meant it for all of them, write it above the first.", p.postscript, p.one)
	}
	if p.short > 0 {
		said += fmt.Sprintf(" The rest of your message is too long to go with every part: %s characters from its middle were left out.", fmtNum(p.short))
	}
	return strings.TrimSpace(said)
}

// itsAre are the words that say of a number that the things are meant which are there: "these 96 mails", "all twelve questions".
var itsAre = strings.Fields("these those the all following below are attached my our diese die alle folgenden folgende meine unsere ces les tous toutes estos estas los las todos todas")

// saidNumber is how many of its things the request itself speaks of, the most when it names several numbers; 0 when it names
// none, or one that's right.
func (p *pile) saidNumber() (most int) {
	words := strings.FieldsFunc(strings.ToLower(p.asked), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' })
	many := strings.ToLower(p.many)
	for i, w := range words {
		n, err := strconv.Atoi(w)
		if err != nil {
			n = countWords[w]
		}
		if n < pileLeast || n > 9999 || !slices.ContainsFunc(words[max(0, i-2):i], func(w string) bool { return slices.Contains(itsAre, w) }) {
			continue
		}
		if !slices.ContainsFunc(words[i+1:min(len(words), i+4)], func(w string) bool { return w == many || len(many) > 3 && strings.HasSuffix(w, many) }) { // "e-mails"
			continue
		}
		if n == len(p.things) {
			return 0
		}
		most = max(most, n)
	}
	return most
}

// ---------- what stands around the things ----------

// without is a list without its first lines when they belong to the instructions: first is where its things begin, as a model says.
func (l textList) without(first int) textList {
	if (first == 2 || first == 3) && l.Kind != "numbers" { // one that has a number is a thing
		l.Items = l.Items[first-1:]
	}
	return l
}

// asksRe is how somebody begins who wants something done.
var asksRe = regexp.MustCompile(`(?i)^\W*(?:(?:please|bitte|now|then|and|und|jetzt) )*(?:do|reply|answer|respond|write|translate|summari[sz]e|sum|shorten|sort|tell|say|give|make|create|describe|explain|classify|rate|find|turn|put|check|correct|rewrite|rephrase|draft|(?:can|could|would|will) you|(?:i|we) (?:want|need)|i'd like|schreib\w*|antwort\w*|beantwort\w*|übersetz\w*|fass\w*|kürz\w*|erklär\w*|beschreib\w*|mach\w*|erstell\w*|sortier\w*|gib|sag\w*|formulier\w*|tradui\w*|répond\w*|écri\w*|résum\w*|traduc\w*|respond\w*|escrib\w*|resum\w*)(?:[^\p{L}]|$)`)

// isOrder is whether somebody says there what's to be done with each of the things, "Reply to each of these".
func isOrder(text string) bool { return orderRe.MatchString(text) && asksRe.MatchString(text) }

// withOrder is where the things of a list begin that is all there is, and how what's meant for all begins at its end (after): what's to be
// done with them stands in it as well. That's at its beginning, unless only the end says so. why says that nobody can tell it from the things.
func (l textList) withOrder(goal, after string) (first int, end, why string) {
	last := l.Items[len(l.Items)-1]
	top, bottom := goal[l.from():l.Items[0].To], strings.TrimSpace(goal[endBefore(goal, last, after):last.To])
	if opensWith(goal[last.From:last.To], after) {
		bottom = goal[last.From:last.To]
	} else if text := strings.TrimSpace(goal); after == "" && isOrder(text[strings.LastIndexByte(text, '\n')+1:]) {
		after = text[strings.LastIndexByte(text, '\n')+1:]
		bottom = after
	}
	switch {
	case isOrder(top):
		return 2, after, ""
	case l.Kind == "labels" || isOrder(bottom):
		return 1, after, ""
	case bottom != "" || l.Kind == "paragraphs" && strings.Contains(top, "\n"):
		return 1, after, "it isn't clear where it says what's to be done"
	}
	return 2, after, ""
}

// opensWith is whether a text begins with some words, as a model gives them: three at least, or all of it.
func opensWith(text, words string) bool {
	said, want := plainWords(text), plainWords(words)
	return want != "" && (said == want || strings.Count(want, " ") > 1 && strings.HasPrefix(said, want+" "))
}

// withoutEnd is a list without its last line or paragraph when that's what is meant for all of them, right below the names or after the last
// review. after is how such words begin, as a model says; left is that one, unless it says what's to be done, so that somebody is asked
// about it once more.
func (l textList) withoutEnd(goal, after string) (_ textList, left []textList) {
	n := len(l.Items) - 1
	last := goal[l.Items[n].From:l.Items[n].To]
	if n == 0 || !opensWith(last, after) {
		return l, nil
	}
	if !isOrder(last) {
		left = []textList{{Kind: l.Kind, looks: l.looks, Items: []textItem{l.Items[n]}}}
	}
	l.Items = l.Items[:n:n]
	return l, left
}

// restOf is what follows a request's last thing, as far as nothing shows that it's over: a heading does, and the end of the
// block it stands in.
func restOf(goal string, it textItem) string {
	lines := linesOfText(goal)
	at := slices.IndexFunc(lines, func(l textLine) bool { return l.to >= it.To })
	if at < 0 {
		return ""
	}
	end := lines[at].to
	for _, l := range lines[at+1:] {
		if l.fence != lines[at].fence || pileHeadingRe.MatchString(l.s) {
			break
		}
		if !l.blank() {
			end = l.to
		}
	}
	return goal[min(it.To, end):end]
}

// lastParagraphs is the last thing and what follows it, cut at the empty lines: "## Mail 12", say, with the paragraph below it,
// and then each of the others, eight at most. nil when there's only one.
func lastParagraphs(goal string, it textItem) (out []textItem) {
	open := false
	for _, l := range linesOfText(goal[it.From:it.To] + restOf(goal, it)) {
		if open && it.From+l.from > it.To && out[len(out)-1].To <= it.To { // what stands right below its end is a paragraph of its own
			open = false
		}
		switch {
		case l.blank():
			open = false
		case open:
			out[len(out)-1].To = it.From + l.to
		default:
			out, open = append(out, textItem{From: it.From + l.from, To: it.From + l.to}), true
		}
	}
	if len(out) > 1 && !strings.Contains(goal[out[0].From:out[0].To], "\n") && len(strings.Fields(goal[out[0].From:out[0].To])) < 4 { // its heading is no paragraph
		out[1].From = out[0].From
		out = out[1:]
	}
	if len(out) < 2 {
		return nil
	}
	return out[:min(len(out), lastMost)]
}

// thingEnd is where the last thing ends, 0 when nobody has said so. unsure: what follows may still be a piece of it, and everybody
// is told so.
type thingEnd struct {
	at     int
	unsure bool
}

// wishBegins is how a line begins in which somebody wants something.
const wishBegins = `^\W*(?:(?:and|also|but|und|aber|et|y) )?(?:don't|do not|be|use|sign|write|keep|make|give|say|send|translate|put|leave|add|start|begin|end|no|not|never|always|only|in|at most|max|with|without|avoid|stay|sei|seid|benutz\w*|schreib\w*|mach\w*|keine?|nicht|auf|höchstens)\b`

var (
	// ownVoiceRe is somebody who speaks for themselves, as whoever wrote a mail does.
	ownVoiceRe = regexp.MustCompile(`\bI(?:'m|'ve|'d|'ll|’m|’ve|’d|’ll)?\b|(?i)\b(?:my|me|mine|myself|ich|mir|mich|mein(?:e|er|en|em|es)?|j'ai|je (?:suis|veux|voudrais|ne)|mon|mes|moi|yo|mis?|conmigo|mio|mia|miei|ik|mijn|mij|eu|meu|minha)\b`)
	nameLineRe = regexp.MustCompile(`^\p{Lu}[\p{L}.'’-]+(?: \p{Lu}[\p{L}.'’-]*){0,2}$`)
	// wishRe is something that somebody wants done or has in mind for all: "In French, please", "Don't promise a date".
	wishRe = regexp.MustCompile(`(?i)\b(?:please|bitte|s'il (?:vous|te) plaît|por favor|per favore|graag)\b|\b(?:all|each|every(?:one|body)?|answers?|repl(?:y|ies)|alle[mnrs]?|jede[mnrs]?|antwort(?:en)?|tous|toutes|chaque|todos|todas|cada)\b|` + wishBegins)
	// wishBeginsRe is one by how it begins, or by its "please": "nobody answers the phone" isn't.
	wishBeginsRe = regexp.MustCompile(`(?i)\b(?:please|bitte)\b|` + wishBegins)
)

// belowRe is what may stand in a mail below its closing: a P.S., the mail that it answers, a line of the phone's.
var belowRe = regexp.MustCompile(`(?i)^\W*(?:p\. ?p?\.? ?s\b|pp?s\b|sent from\b|gesendet (?:von|mit)\b|get outlook\b|(?:this|diese|ce|cet|este) (?:e-?mail|message|nachricht|courriel|mensaje|correo)\b|please consider the environment\b|(?:on|am|le|el|il) [^\n]{5,120}(?:\n[^\n]{0,60})?(?:wrote|schrieb[^\n]{0,60}|a écrit|escribió|ha scritto) ?:)|^\s*(?:>|-{2,} ?\p{L})`)

// ownVoice is whether a paragraph is in the voice of whoever wrote the thing, or closes it, or stands below that.
func ownVoice(text string) bool {
	text = strings.TrimSpace(text)
	first := strings.Fields(alikeText(text))
	return ownVoiceRe.MatchString(text) || belowRe.MatchString(text) || nameLineRe.MatchString(text) || len(first) > 0 && len(first) < 9 && closings[strings.Trim(first[0], ",.!:;-")]
}

// endSaid is where the last thing ends when a model says that the k-th paragraph is the last of its own. Its word is taken unless the
// paragraph speaks against it: a wish that isn't in the voice of whoever wrote the thing may be meant for all, and one that is
// may not. Such stay unsure: "In French, please" was a piece of the last mail for a small model, and "I want my money back" was
// said about all of them (Dec 29 2026).
func endSaid(goal string, ends []textItem, k int) thingEnd {
	text := func(it textItem) string { return strings.TrimSpace(goal[it.From:it.To]) }
	sure := k - 1
	for sure > 0 && !ownVoice(text(ends[sure])) && wishRe.MatchString(text(ends[sure])) {
		sure--
	}
	more := k == lastMost && strings.TrimSpace(restOf(goal, ends[k-1])) != "" // it hasn't seen all of what follows
	return thingEnd{at: ends[sure].To, unsure: sure < k-1 || more || slices.ContainsFunc(ends[k:], func(it textItem) bool { return ownVoice(text(it)) })}
}

// closings are the words that a letter ends with, before its name.
var closings = func() map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(`best regards kind warm thanks thank many cheers sincerely yours greetings love respectfully cordially
		gruß grüße grüsse viele liebe beste mit freundliche freundlichen herzliche herzlichen danke vielen lg vg mfg hochachtungsvoll
		cordialement merci amicalement bien sincères saludos gracias atentamente cordialmente abrazos un saluti grazie cordiali obrigado atenciosamente groeten groetjes bedankt`) {
		out[w] = true
	}
	return out
}()

// closingLine is where a text's last closing line ends, "Best, Mia", with the name and the address that stand right below it, and the
// word it begins with; 0 when it has none.
func closingLine(text string) (end int, word string) {
	lines := linesOfText(text)
	for i, l := range slices.Backward(lines) {
		w := strings.Fields(alikeText(l.s))
		if len(w) == 0 || len(w) > 6 || i == 0 || wishRe.MatchString(l.s) { // "Best answer all of them in French"
			continue
		}
		if word = strings.Trim(w[0], ",.!:;-–—"); !closings[word] {
			continue
		}
		end = l.to
		for k, x := range lines[i+1:] {
			if n := len(strings.Fields(x.s)); n == 0 || n > 3 && endsLike(x.s) == '.' || wishRe.MatchString(x.s) && !(k == 0 && strings.HasPrefix(x.s, "Max ")) && !streetRe.MatchString(x.s) {
				break
			}
			end = x.to
		}
		return end, word
	}
	return 0, ""
}

// signedOff is where the last thing ends when most of the others end with a closing line, "Best, Mia" and "Best, Tom", and one
// stands in it, or in what follows it: all up to there is its own, though it's the longest, and what comes after isn't. 0 when nothing
// shows that. sure is false when what comes after may be its own all the same: only a wish that nobody has in their own voice, and no P.S.,
// is the person's for sure. "PS: Everybody who has written today gets the full price back" was, and all the others read it as an order.
// from is where the closing ends, and between that and end stands a P.S., if there's one: that's its own whatever a model says.
func signedOff(goal string, items []textItem) (from, end int, sure bool) {
	closed, named, words := 0, 0, map[string]bool{}
	for _, it := range items[:len(items)-1] {
		text := strings.TrimSpace(goal[it.From:it.To])
		if at, word := closingLine(text); at == len(text) {
			closed++
			words[word] = true
			if signsName(text) {
				named++
			}
		}
	}
	it := items[len(items)-1]
	text := goal[it.From:it.To] + restOf(goal, it)
	at, word := closingLine(text)
	if at == 0 || !closes(text[:at]) || 3*closed < 2*(len(items)-1) {
		return 0, 0, false
	}
	doubt := false
	for cut := strings.LastIndexByte(strings.TrimRight(text[:at], " \t\r\n"), '\n'); cut > 0; cut = strings.LastIndexByte(strings.TrimRight(text[:cut], " \t\r\n"), '\n') {
		before, _ := closingLine(text[:cut])
		if before == 0 {
			break
		}
		between := strings.TrimSpace(text[before:cut])
		if between == "" || !closes(text[:before]) || 2*named > closed && !signsName(text[:before]) { // "Many thanks in advance!" in the middle of it
			cut = before
			continue
		}
		if olderMailRe.MatchString(between) { // the mail that it answers, with a closing of its own
			break
		}
		// "Best, Mia", then "All of it in French." and then "Thanks!": that's how the person closes, and no closing of the mail's. Where the
		// others end with that word too, or what's between is no plain wish, "I'd like them in French.", a model says whose it is.
		at, doubt = before, words[word] || !slices.ContainsFunc(strings.Split(between, "\n\n"), func(s string) bool { return !ownVoice(s) && (wishRe.MatchString(s) || orderRe.MatchString(s)) })
		break
	}
	from = at
	for {
		next := len(text[at:]) - len(strings.TrimLeft(text[at:], " \t\r\n"))
		ps := firstParagraph(text[at+next:])
		m := postscriptRe.FindString(ps)
		if says := ps[len(m):]; m == "" || !strings.ContainsAny(m, ".:") && says != "" && hasDigit(says[:1]) { // "PS 5 owners get 10 euros off"
			break
		}
		wish := false // on the line right below, "Keep all of them short.", which may be the mail's as well
		for _, l := range linesOfText(ps)[1:] {
			first, _ := utf8.DecodeRuneInString(strings.TrimSpace(l.s))
			wish = (wishBeginsRe.MatchString(l.s) || aboutAnswersRe.MatchString(l.s) || isOrder(l.s)) && !ownVoiceRe.MatchString(l.s) && !unicode.IsLower(first) // not "…, who were away,\nwith nobody to open"
			if wish || partingLine(l.s) {
				ps = strings.TrimRight(ps[:l.from], " \t\r\n")
				break
			}
		}
		says := ps[len(m):]
		if strings.TrimSpace(says) == "" { // "P.S." has its line for itself
			after := text[at+next+len(ps):]
			gap := len(after) - len(strings.TrimLeft(after, " \t\r\n"))
			says = firstParagraph(after[gap:])
			ps = text[at+next : at+next+len(ps)+gap+len(says)]
		}
		if (wishBeginsRe.MatchString(says) || aboutAnswersRe.MatchString(says)) && !ownVoiceRe.MatchString(says) { // "P.S. Please sign with our name", "PS: All answers in French"
			break
		}
		at, doubt = at+next+len(ps), doubt || wish
		if wish {
			break
		}
	}
	rest := strings.TrimSpace(text[at:])
	return it.From + from, it.From + at, !doubt && (rest == "" || !ownVoice(rest) && (wishRe.MatchString(rest) || orderRe.MatchString(rest)))
}

// closes is whether the closing that a text ends with is one by the whole of its line: "Many thanks in advance!", "Best, Mia", or "Bien à vous,"
// with the name right below. "Thanks for the quick delivery." and "Liebe Frau Keller," begin with such a word as well, and the mail goes on.
func closes(text string) bool {
	lines := linesOfText(text)
	for i, l := range slices.Backward(lines) {
		words := strings.Fields(alikeText(l.s))
		if len(words) == 0 || !closings[strings.Trim(words[0], ",.!:;-–—")] {
			continue
		}
		name := slices.IndexFunc(words, func(w string) bool {
			w = strings.Trim(w, ",.!:;-–—")
			return w != "" && !closings[w] && !slices.Contains(closingWith, w)
		})
		last := words[len(words)-1]
		return name < 0 || len(words)-name < 4 && (!strings.ContainsAny(last[len(last)-1:], ".,:;!?") || utf8.RuneCountInString(last) == 2) ||
			strings.HasSuffix(last, ",") && i+1 < len(lines) && !lines[i+1].blank()
	}
	return false
}

// streetRe is a street that begins like a wish: "In der Au 5, 80331 München" is no "In French, please".
var streetRe = regexp.MustCompile(`^\W*(?:In|Im|Am|Auf|Auf der) (?:(?:der|den|dem|the) )?\p{Lu}[\p{L}-]+(?: \p{Lu}[\p{L}-]+)? \d+[a-z]?\b`)

// olderMailRe is the mail that another one answers, below the closing of that, where no marks stand before its lines.
var olderMailRe = regexp.MustCompile(`(?i)^(?:[-_]{3,}[^\n]*\s+)?(?:from|von|de|da|van|expéditeur|remitente) ?: ?[^\n]*\n\W{0,3}\p{L}[\p{L} ]{0,14}:|^-{3,} ?\p{L}[^\n]*-{3,}|^(?:on|am|le|el|il) [^\n]{5,120}(?:\n[^\n]{0,60})?(?:wrote|schrieb[^\n]{0,60}|a écrit|escribió|ha scritto) ?:\s+[^>\s]`)

// signsName is whether a text ends with somebody's name, "Best, Mia", and not with the closing alone, "Many thanks in advance!".
func signsName(text string) bool {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return slices.ContainsFunc(strings.Fields(alikeText(lines[len(lines)-1])), func(w string) bool {
		w = strings.Trim(w, ",.!:;-–—")
		return w != "" && !closings[w] && !slices.Contains(closingWith, w)
	})
}

// closingWith are words that stand in a closing beside those that make it one.
var closingWith = strings.Fields("in advance again so much very for your the help to you all a have nice day and wishes dank im voraus schon jetzt für ihre die hilfe grüßen grüssen einen schönen tag noch d'avance pour votre aide por su ayuda de antemano")

// aboutAnswersRe is something said about the answers, which whoever wrote one of the mails has no reason to.
var aboutAnswersRe = regexp.MustCompile(`(?i)\b(?:(?:all|each|every) (?:answers?|repl(?:y|ies)|letters?)|(?:the|your) (?:answers|replies|letters)|(?:alle|jede) (?:antwort(?:en)?|briefe?)|die (?:antworten|briefe)|(?:toutes les|chaque|les) réponses?|(?:todas las|cada|las) respuestas?)\b`)

// postscriptRe is how a P.S. begins.
var postscriptRe = regexp.MustCompile(`(?i)^\W{0,3}(?:p\. ?p?\.? ?s\b|pp?s\b)[.:, \t–—-]*`)

// firstParagraph is a text up to its first empty line.
func firstParagraph(text string) string {
	for _, l := range linesOfText(text) {
		if l.blank() && l.from > 0 {
			return strings.TrimRight(text[:l.from], " \t\r\n")
		}
	}
	return strings.TrimRight(text, " \t\r\n")
}

// pileOver is a heading halfway through the things, with what stands under it. It's in the thing before it, whose end nobody
// can know, and may be meant for those after it: "# From abroad", "Answer these in English".
type pileOver struct {
	after int // the thing it stands in
	text  string
}

// overWith is the headings a thing may stand under when another one comes: that takes the place of its like and of those below.
func overWith(over []pileOver, next pileOver) []pileOver {
	level := func(o pileOver) int {
		if m := pileHeadingRe.FindStringSubmatch(o.text); m != nil {
			return len(m[1])
		}
		return 7
	}
	out := slices.DeleteFunc(slices.Clone(over), func(o pileOver) bool { return level(o) >= level(next) })
	return append(out, next)
}
