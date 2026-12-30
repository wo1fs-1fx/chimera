package main

// Putting a pile's answers in a row (hydra_pile.go). A program does it, in the order of the things: no model writes them
// out again, which took six minutes for 96 mails and could lose or change one on the way. What a request wants about all
// of them together, a total or a summary, a model writes afterwards; what can be counted, the program counts for it.

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	pileOwnLine   = 400 // characters of an answer that goes on the line of its thing
	pileKindsMost = 12  // kinds a field's values can have to be counted by kind
)

// join is the result: the answers that are there, one after the other.
func (p *pile) join(got map[int]pileAnswer) string {
	got = p.asWritten(got)
	var there []int
	for i := range p.things {
		if a, ok := got[i]; ok && a.whole() {
			there = append(there, i)
		}
	}
	if len(there) == 0 {
		return ""
	}
	var b strings.Builder
	switch p.form {
	case pileObjects:
		if b.WriteString("```json\n"); p.wrap != "" {
			b.WriteString("{" + plainJSON(p.wrap) + ": ")
		}
		b.WriteString("[\n")
		for k, i := range there {
			if k > 0 {
				b.WriteString(",\n")
			}
			b.WriteString(got[i].text)
		}
		if b.WriteString("\n]"); p.wrap != "" {
			b.WriteString("}")
		}
		b.WriteString("\n```")
	case pileTable:
		whose := p.whose(there, got) // a column of its own, where the answers' don't say whose a row is
		row := func(name string, cell func(f pileField) string) {
			put := func(s string) {
				b.WriteString("| " + strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "|", `\|`) + " ")
			}
			if whose != "" {
				put(name)
			}
			for _, f := range p.fields {
				put(cell(f))
			}
			b.WriteString("|\n")
		}
		row(whose, func(f pileField) string { return f.name })
		b.WriteString(strings.Repeat("|---", len(p.fields)+map[bool]int{true: 1}[whose != ""]) + "|\n")
		for _, i := range there {
			name := p.here(i)
			if p.things[i].name != "" {
				name = p.heads(i, true)
			}
			row(name, func(f pileField) string { return valueWords(got[i].fields[f.name]) })
		}
	case pileCSV:
		mark := p.csvMark()
		b.WriteString("```csv\n")
		row := func(cell func(f pileField) string) {
			for k, f := range p.fields {
				if k > 0 {
					b.WriteString(mark)
				}
				s := cell(f)
				if strings.ContainsAny(s, mark+"\"\n\r") {
					s = `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
				}
				b.WriteString(s)
			}
			b.WriteString("\n")
		}
		row(func(f pileField) string { return f.name })
		for _, i := range there {
			row(func(f pileField) string { return valueWords(got[i].fields[f.name]) })
		}
		b.WriteString("```")
	case pileCode:
		lang := ""
		var all []string
		for _, i := range there {
			lang = firstOf(lang, got[i].lang)
			all = append(all, got[i].text)
		}
		b.WriteString("```" + lang + "\n" + strings.Join(all, "\n\n") + "\n```")
	default:
		for len(there) > 0 { // what stands under a heading in the request does so in the result
			under, end := p.things[there[0]].under, 1
			for end < len(there) && p.things[there[end]].under == under {
				end++
			}
			if under != "" {
				b.WriteString("\n## " + under + "\n\n")
			}
			p.joinTexts(&b, there[:end], got)
			there = there[end:]
		}
	}
	return strings.TrimSpace(b.String())
}

// joinTexts puts texts one after the other, each after what its thing is called unless it says so itself: short ones as
// a list, longer ones under a heading each.
func (p *pile) joinTexts(b *strings.Builder, there []int, got map[int]pileAnswer) {
	for _, i := range there {
		if text := got[i].text; strings.Contains(text, "\n") || utf8.RuneCountInString(text) > pileOwnLine {
			p.joinSections(b, there, got)
			return
		}
	}
	// In a list with numbers a gap has a line of its own, which says what's missing; the page counts on from there, where
	// it would have closed the gap. Where the person's numbers jump all the time, or are no numbers, each stands before its text.
	jumps := 0
	for k, i := range there[1:] {
		if there[k] == i-1 && !p.follows(there[k], i) {
			jumps++
		}
	}
	marked := jumps > 2 && 4*jumps > len(there) || slices.ContainsFunc(there, func(i int) bool { _, is := ownInt(p.here(i)); return !is })
	numbered := func(i int) bool { return !marked && (p.things[i].name == "" || !p.tagged) } // it's written as "17."
	for k, i := range there {
		th, text := p.things[i], got[i].text
		if k > 0 && (there[k-1] != i-1 || numbered(i) && !p.follows(there[k-1], i)) {
			said := "…"
			if gap := i - there[k-1] - 1; gap > 0 {
				var gone []int
				for j := there[k-1] + 1; j < i; j++ {
					gone = append(gone, j)
				}
				said = "*" + p.which(gone) + map[bool]string{true: " has", false: " have"}[gap == 1] + " no answer.*"
			}
			b.WriteString("\n" + said + "\n\n")
		}
		colon := ":"
		if strings.HasSuffix(th.name, "?") {
			colon = "" // the question it answers
		}
		switch counts := th.name == "" || !p.tagged; { // the list has numbers, not only names
		case counts && (titled(text, p.call(i)) || titled(text, p.callHere(i))):
			b.WriteString(text + "\n\n")
		case counts && p.saysNumber(i, text):
			b.WriteString(text + "\n")
		case counts && marked:
			b.WriteString("- **" + p.callHere(i) + ":** " + text + "\n")
		case counts:
			b.WriteString(p.here(i) + ". " + text + "\n")
		case titled(text, th.name) && p.heads(i, true) == th.name:
			b.WriteString("- " + text + "\n")
		default:
			b.WriteString("- **" + p.heads(i, true) + colon + "** " + text + "\n")
		}
	}
}

// joinSections puts longer texts under headings. Parts written by several models don't look alike: one gives each text its
// name in bold on a line of its own, one the bare name, one none. All of them get the same heading then; only when every
// text has a line like that, marked the same way, it stays, since that's perhaps how the request wants it.
func (p *pile) joinSections(b *strings.Builder, there []int, got map[int]pileAnswer) {
	looks, numbers := map[string]bool{}, true // a recipe of numbered steps begins with "1.", too, and that's no title
	for _, i := range there {
		_, marks, _ := p.ownTitle(i, got[i].text)
		looks[marks], numbers = true, numbers && p.saysNumber(i, got[i].text)
	}
	for _, i := range there {
		th, text := p.things[i], got[i].text
		title, marks, rest := p.ownTitle(i, text)
		switch {
		case marks != "" && len(looks) == 1:
			title = ""
		case title != "":
			text = rest
		case !numbers && !titled(text, p.call(i)) && !titled(text, p.callHere(i)) && (th.name == "" || !titled(text, th.name)):
			title = p.heads(i, false)
		}
		if title != "" {
			switch {
			case th.name == "" || p.tagged || p.made:
			case p.called: // "Story 3: A guest wants to cancel"
				title = p.callHere(i) + ": " + title
			default:
				title = p.here(i) + ". " + title
			}
			b.WriteString("### " + title + "\n\n")
		}
		b.WriteString(text + "\n\n")
	}
}

// ownTitle is what an answer calls its thing on a first line that says nothing more, the marks before it there, like ###
// or **, and what stands below it.
func (p *pile) ownTitle(i int, text string) (title, marks, rest string) {
	line, rest, _ := strings.Cut(text, "\n")
	line, rest = strings.TrimSpace(line), strings.TrimSpace(rest)
	bare := func(s string) string { return strings.Trim(alikeText(s), `#_:.[]()"' `) }
	name, call, n := p.things[i].name, p.callHere(i), strings.ToLower(p.here(i))
	switch is := bare(line); {
	case rest == "" || is == "":
		return "", "", text
	case is == bare(name):
		title = strings.Trim(line, "#*_: ")
	case is == n && strings.Trim(line, "*_ ") != n || is == bare(call) || is == bare(p.call(i)) || name != "" && slices.Contains([]string{n + ". " + bare(name), n + ") " + bare(name), bare(call) + ": " + bare(name), bare(call) + " - " + bare(name)}, is):
		title = firstOf(name, call)
	case name != "" && asksAgain(name, line): // "Can I get it in green, too?", which stands above it with who asks
		return name, "", rest // however it's marked: without that heading nobody would know whose it is
	default:
		return "", "", text
	}
	return title, line[:len(line)-len(strings.TrimLeft(line, "#*_ "))], rest
}

// asksAgain is whether a line is what a thing begins with, all but a word or three at its end: the question again, or the wish, without
// the name of whose it is. It has to end as a sentence does: "Acme steel bottle with lid", of "Acme steel bottle with lid 750 ml", is the
// name that an answer gives it.
func asksAgain(name, line string) bool {
	const ends = ".?!"
	line = alikeText(strings.Trim(line, `#>*_"' `))
	asks, said := strings.HasSuffix(line, "?"), strings.TrimRight(line, ends)
	rest, is := strings.CutPrefix(alikeText(name), said)
	if rest = strings.TrimLeft(rest, ends); !is || said == line || !strings.HasPrefix(rest, " ") || len(strings.Fields(rest)) > 3 {
		return false
	}
	n := len(strings.Fields(said))
	return n >= 5 || asks && n >= 3
}

// saysNumber says whether an answer begins with its thing's number, as in a list: "17." or "[17]". "17.50 €", "9:00", "4.5 kg" and
// "3. Oktober" are answers themselves, and so is "4." with nothing behind it.
func (p *pile) saysNumber(i int, text string) bool {
	line, n := strings.TrimLeft(text, "#>*_-\"' "), p.here(i)
	first, _, _ := strings.Cut(line, "\n")
	return (!isDate(first) || dayBehindRe.MatchString(first)) && slices.ContainsFunc([]string{n + ".", n + ")", n + ":", "[" + n + "]", "(" + n + ")"}, func(s string) bool {
		rest, is := strings.CutPrefix(line, s)
		rest = strings.TrimLeft(rest, "*_")
		return is && rest != "" && strings.TrimSpace(rest[:1]) == ""
	})
}

// dayBehindRe is a number with a whole day behind it: the 3 of "3. July 4, 1776" is none of that day's. In "3. Oktober 14:30 Uhr" and "15. März
// 44 v. Chr." it is.
var dayBehindRe = regexp.MustCompile(`^\d{1,4}[.):\]]\s+\p{L}+\.?\s+\d{1,2}(?:(?:st|nd|rd|th)\b|\s*(?:,|\.?$)|\s+\d{3,4}\b)`)

// titled says whether a text begins with a name as its title: "## Mail 17", "**The Clock Mender** at the gate", "Bergen: …".
// One whose first sentence happens to begin with it, "Bergen swallows you in colours", isn't.
func titled(text, name string) bool {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	rest, is := strings.CutPrefix(strings.TrimLeft(alikeText(line), `#>_-"' `), alikeText(name))
	if !is {
		return false
	}
	bare := strings.TrimLeft(rest, " _\"'")
	if bare == "" || strings.ContainsRune(":.)|-", rune(bare[0])) && (len(bare) == 1 || bare[1] == ' ') { // not "Tent-like" nor "Node.js"
		return true
	}
	return rest != bare && slices.ContainsFunc([]string{"#", "**", "__"}, func(mark string) bool { return strings.HasPrefix(line, mark) })
}

// counted is what a program can say about all the answers: a sum for each field with numbers, how many there are of each
// kind for one with a few. A model that adds up 96 amounts gets it wrong.
func (p *pile) counted(got map[int]pileAnswer) string {
	var b strings.Builder
	n := 0
	for i := range p.things {
		if a, ok := got[i]; ok && a.whole() {
			n++
		}
	}
	fmt.Fprintf(&b, "- %s of the %d %s have an answer.\n", fmtNum(n), len(p.things), p.many)
	for _, f := range p.fields {
		if f.name == p.number {
			continue
		}
		sum, above, numbers, most, mostOf := 0.0, 0, 0, 0.0, ""
		kinds := map[string]int{}
		for i := range p.things {
			v, ok := got[i].fields[f.name]
			if !ok {
				continue
			}
			words := strings.TrimSpace(valueWords(v))
			kinds[words]++
			if num, is := p.asNumber(v); is && words != "" {
				var x float64
				_ = json.Unmarshal(num, &x)
				numbers++
				if sum += x; x > 0 {
					above++
				}
				if mostOf == "" || x > most {
					most, mostOf = x, p.call(i)
				}
			}
		}
		switch {
		case numbers > 0 && 10*numbers >= 9*n:
			fmt.Fprintf(&b, "- %s: %d of them above 0, %s all together, the most %s (%s).\n", f.name, above, amount(sum), amount(most), mostOf)
		case len(kinds) > 1 && len(kinds) <= pileKindsMost && 2*len(kinds) <= n:
			var each []string
			for _, k := range slices.SortedFunc(maps.Keys(kinds), func(a, b string) int { return cmp.Or(kinds[b]-kinds[a], cmp.Compare(a, b)) }) {
				each = append(each, fmt.Sprintf("%s %d", firstOf(k, "empty"), kinds[k]))
			}
			fmt.Fprintf(&b, "- %s: %s.\n", f.name, strings.Join(each, ", "))
		}
	}
	return strings.TrimSpace(b.String())
}

// amount is a sum as it's written: with cents when it has some.
func amount(x float64) string {
	if x == float64(int64(x)) {
		return withThousands(strconv.FormatFloat(x, 'f', 0, 64))
	}
	return withThousands(strconv.FormatFloat(x, 'f', 2, 64))
}

// ---------- the text about all of them ----------

// pileQuotes is how many of the longest answers in a row may be quoted: the three best.
const pileQuotes = 3

// onlyNew is what's new in a text about all the answers. A model that has just read them may write them again before it
// comes to the point, for all it's told: ten replies and a line about them came back with the replies twice more
// (Dec 27 2026). So where more of them stand in a row, word for word, than anybody quotes, that goes, and what stays is
// what follows it, or what comes before it where the text goes on top. "" when there's nothing else.
func (p *pile) onlyNew(more, answers string, got map[int]pileAnswer) string {
	all, longest := " "+plainWords(answers)+" ", 0
	for _, a := range got {
		longest = max(longest, len(strings.Fields(plainWords(a.text)))+4) // with its number or its heading
	}
	need := min(pileQuotes*longest, 2*len(strings.Fields(all))/3) + 1
	at := plainWordRe.FindAllStringIndex(more, -1)
	words := make([]string, len(at))
	for i, w := range at {
		words[i] = strings.ToLower(more[w[0]:w[1]])
	}
	from, to := -1, -1 // the words from the first such stretch to the end of the last
	for i := 0; i+need <= len(words); i++ {
		if strings.Contains(all, " "+strings.Join(words[i:i+need], " ")+" ") {
			if to = i + need - 1; from < 0 {
				from = i
			}
		}
	}
	if from < 0 {
		return more
	}
	above := strings.TrimSpace(more[:strings.LastIndexByte(more[:at[from][0]], '\n')+1])
	for above != "" { // what led to them goes too: "The answers:", or the fence they stood in
		line := above[strings.LastIndexByte(above, '\n')+1:]
		if fence := strings.HasPrefix(line, "```"); fence && fenceLines(above)%2 == 0 || !fence && plainWords(line) != "" && !strings.HasSuffix(strings.TrimRight(line, "*_ "), ":") {
			break
		}
		above = strings.TrimSpace(strings.TrimSuffix(above, line))
	}
	_, below, _ := strings.Cut(more[at[to][1]:], "\n")
	for below = strings.TrimSpace(below); below != ""; { // and so does what closed them, and the wish as a heading: "*At the end tell me …*"
		line, rest, _ := strings.Cut(below, "\n")
		words := plainWords(line)
		wish := strings.Count(words, " ") > 2 && strings.ContainsRune("*_#>", rune(line[0])) && strings.Contains(" "+plainWords(p.common)+" ", " "+words+" ")
		if fence := strings.HasPrefix(line, "```"); fence && fenceLines(below)%2 == 0 || !fence && words != "" && !wish {
			break
		}
		below = strings.TrimSpace(rest)
	}
	if p.first {
		return firstOf(above, below)
	}
	return firstOf(below, above)
}

// plainWordRe is one of the words of plainWords, where it stands.
var plainWordRe = regexp.MustCompile(`[\p{L}\p{Nd}]+`)
