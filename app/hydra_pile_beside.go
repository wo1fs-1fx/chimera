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
		if !o.unsure && o.alike(l) && !o.touches(l) && !slices.ContainsFunc(out, o.touches) {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b textList) int { return a.from() - b.from() })
	return out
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

// point is the mark and the indent of a list of points, also where each has a number: "- Apple 1". "" for any other.
func (l textList) point() string {
	switch l.Kind {
	case "points":
		return l.looks
	case "numbers":
		if at := strings.Split(l.looks, "\x00"); len(at) > 2 && at[1] == "0" && len([]rune(at[2])) == 1 && strings.Contains("-*•·▪◦‣–—+", at[2]) {
			return strconv.Itoa(len(at[0])) + at[2]
		}
	}
	return ""
}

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
		if m := pointRe.FindStringSubmatch(x.s); m != nil && strconv.Itoa(len(m[1]))+m[2] == l.point() {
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
		return said
	}
	return ""
}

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
		if head := headingOf(goal, l); head != "" {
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

// without is a list without its first lines when they belong to the instructions: first is where its things begin, as a model
// says. When the list is all there is, what's to be done with it stands at its beginning.
func (l textList) without(earlier, goal string, first int) textList {
	if first < 2 && earlier == "" && strings.TrimSpace(goal[:l.from()]+goal[l.to():]) == "" {
		first = 2
	}
	if (first == 2 || first == 3) && !l.Numbered { // one that has a number is a thing
		l.Items = l.Items[first-1:]
	}
	return l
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

var (
	// ownVoiceRe is somebody who speaks for themselves, as whoever wrote a mail does.
	ownVoiceRe = regexp.MustCompile(`\bI(?:'m|'ve|'d|'ll|’m|’ve|’d|’ll)?\b|(?i)\b(?:my|me|mine|myself|ich|mir|mich|mein(?:e|er|en|em|es)?|j'ai|je (?:suis|veux|voudrais|ne)|mon|mes|moi|yo|mis?|conmigo|mio|mia|miei|ik|mijn|mij|eu|meu|minha)\b`)
	nameLineRe = regexp.MustCompile(`^\p{Lu}[\p{L}.'’-]+(?: \p{Lu}[\p{L}.'’-]*){0,2}$`)
	// wishRe is something that somebody wants done or has in mind for all: "In French, please", "Don't promise a date".
	wishRe = regexp.MustCompile(`(?i)\b(?:please|bitte|s'il (?:vous|te) plaît|por favor|per favore|graag)\b|\b(?:all|each|every(?:one|body)?|answers?|repl(?:y|ies)|alle[mnrs]?|jede[mnrs]?|antwort(?:en)?|tous|toutes|chaque|todos|todas|cada)\b|^\W*(?:(?:and|also|but|und|aber|et|y) )?(?:don't|do not|be|use|sign|write|keep|make|give|say|send|translate|put|leave|add|start|begin|end|no|not|never|always|only|in|at most|max|with|without|avoid|stay|sei|seid|benutz\w*|schreib\w*|mach\w*|keine?|nicht|auf|höchstens)\b`)
)

// ownVoice is whether a paragraph is in the voice of whoever wrote the thing, or closes it.
func ownVoice(text string) bool {
	text = strings.TrimSpace(text)
	first := strings.Fields(alikeText(text))
	return ownVoiceRe.MatchString(text) || nameLineRe.MatchString(text) || len(first) > 0 && len(first) < 9 && closings[strings.Trim(first[0], ",.!:;-")]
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

// closingLine is where a text's last closing line ends, "Best, Mia", with the name when that stands on the next line, and the word
// it begins with; 0 when it has none.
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
		if len(w) < 4 && i+1 < len(lines) && !lines[i+1].blank() && len(strings.Fields(lines[i+1].s)) < 4 {
			end = lines[i+1].to
		}
		return end, word
	}
	return 0, ""
}

// signedOff is where the last thing ends when most of the others end with a closing line, "Best, Mia" and "Best, Tom", and one
// stands in it, or in what follows it: all up to there is its own, though it's the longest, and what comes after isn't. sure is
// false when nothing shows that, or when somebody goes on in their own voice below it: "P.S. My number is …"
func signedOff(goal string, items []textItem) (end int, sure bool) {
	closed := 0
	for _, it := range items[:len(items)-1] {
		text := strings.TrimSpace(goal[it.From:it.To])
		if at, _ := closingLine(text); at == len(text) {
			closed++
		}
	}
	it := items[len(items)-1]
	text := goal[it.From:it.To] + restOf(goal, it)
	at, _ := closingLine(text)
	if at == 0 || 3*closed < 2*(len(items)-1) || ownVoice(text[at:]) {
		return 0, false
	}
	return it.From + at, true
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
