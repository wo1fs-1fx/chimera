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
		row := func(cell func(f pileField) string) {
			for _, f := range p.fields {
				b.WriteString("| " + strings.ReplaceAll(strings.Join(strings.Fields(cell(f)), " "), "|", `\|`) + " ")
			}
			b.WriteString("|\n")
		}
		row(func(f pileField) string { return f.name })
		b.WriteString(strings.Repeat("|---", len(p.fields)) + "|\n")
		for _, i := range there {
			row(func(f pileField) string { return valueWords(got[i].fields[f.name]) })
		}
	case pileCSV:
		b.WriteString("```csv\n")
		row := func(cell func(f pileField) string) {
			for k, f := range p.fields {
				if k > 0 {
					b.WriteString(",")
				}
				s := cell(f)
				if strings.ContainsAny(s, ",\"\n\r") {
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
		p.joinTexts(&b, there, got)
	}
	return strings.TrimSpace(b.String())
}

// joinTexts puts texts one after the other, each after what its thing is called unless it says so itself: short ones as
// a list, longer ones under a heading each. In a list with numbers a gap has a line of its own, which says what's
// missing; the page counts on from there, where it would have closed the gap.
func (p *pile) joinTexts(b *strings.Builder, there []int, got map[int]pileAnswer) {
	short := true
	for _, i := range there {
		text := got[i].text
		short = short && !strings.Contains(text, "\n") && utf8.RuneCountInString(text) <= pileOwnLine
	}
	for k, i := range there {
		th, text := p.things[i], got[i].text
		n := strconv.Itoa(th.n)
		if short && k > 0 && th.n != p.things[there[k-1]].n+1 {
			said := "…"
			if gap := i - there[k-1] - 1; gap > 0 {
				var gone []int
				for j := there[k-1] + 1; j < i; j++ {
					gone = append(gone, j)
				}
				said = "*" + p.names(gone) + map[bool]string{true: " has", false: " have"}[gap == 1] + " no answer.*"
			}
			b.WriteString("\n" + said + "\n\n")
		}
		counts := th.name == "" || !p.tagged // the list has numbers, not only names
		switch number, itself := p.saysNumber(i, text), titled(text, p.call(i)) || th.name != "" && titled(text, th.name); {
		case short && counts && number:
			b.WriteString(text + "\n")
			continue
		case short && counts && !titled(text, p.call(i)): // a list with the numbers it had
			b.WriteString(n + ". " + text + "\n")
			continue
		case short && !counts && itself:
			b.WriteString("- " + text + "\n")
			continue
		case short && !counts:
			colon := ":"
			if strings.HasSuffix(th.name, "?") {
				colon = "" // the question it answers
			}
			b.WriteString("- **" + th.name + colon + "** " + text + "\n")
			continue
		case !number && !itself:
			title := p.call(i)
			if th.name != "" {
				if title = th.name; counts && !p.made {
					title = n + ". " + title
				}
			}
			b.WriteString("### " + title + "\n\n")
		}
		b.WriteString(text + "\n\n")
	}
}

// saysNumber says whether an answer begins with its thing's number, as in a list: "17." or "[17]".
func (p *pile) saysNumber(i int, text string) bool {
	line, n := strings.TrimLeft(text, "#>*_-\"' "), strconv.Itoa(p.things[i].n)
	return slices.ContainsFunc([]string{n + ".", n + ")", n + ":", "[" + n + "]", "(" + n + ")"}, func(s string) bool { return strings.HasPrefix(line, s) })
}

// titled says whether a text begins with a name as its title: "## Mail 17", "**The Clock Mender** at the gate", "Bergen: …".
// One whose first sentence happens to begin with it, "Bergen swallows you in colours", isn't.
func titled(text, name string) bool {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	rest, is := strings.CutPrefix(strings.TrimLeft(alikeText(line), `#>_-"' `), alikeText(name))
	if !is {
		return false
	}
	bare := strings.TrimLeft(rest, " _\"'")
	if bare == "" || strings.ContainsRune(":.)|-", rune(bare[0])) {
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
			if num, is := asNumber(v); is && words != "" {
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
