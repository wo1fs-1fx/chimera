package main

// Putting a pile's answers in a row (hydra_pile.go). A program does it, in the order of the things: no model writes them
// out again, which took six minutes for 96 mails and could lose or change one on the way. What a request wants about all
// of them together, a total or a summary, a model writes afterwards; what can be counted, the program counts for it.

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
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
		switch named := p.saysItself(i, text); {
		case short && (th.name == "" || !p.tagged) && !named: // a list with the numbers it had
			b.WriteString(n + ". " + text + "\n")
			continue
		case short && !named && th.name != "":
			colon := ":"
			if strings.HasSuffix(th.name, "?") {
				colon = "" // the question it answers
			}
			b.WriteString("- **" + th.name + colon + "** " + text + "\n")
			continue
		case short && named && k > 0 && strings.HasPrefix(text, n):
			b.WriteString(text + "\n")
			continue
		case !named:
			title := p.call(i)
			if th.name != "" {
				title = th.name
			}
			b.WriteString("### " + title + "\n\n")
		}
		b.WriteString(text + "\n\n")
	}
}

// saysItself says whether an answer begins with what its thing is called: "## Mail 17", "17.", "**The Clock Mender**".
func (p *pile) saysItself(i int, text string) bool {
	line, _, _ := strings.Cut(text, "\n")
	line = strings.TrimLeft(alikeText(line), `#>_-"' `)
	th := p.things[i]
	n := strconv.Itoa(th.n)
	for _, begins := range []string{p.call(i), n + ".", n + ")", n + ":", "[" + n + "]", "(" + n + ")", th.name} {
		if begins = alikeText(begins); begins != "" && strings.HasPrefix(line, begins) && containsWord(line[:min(len(line), len(begins)+1)], strings.TrimRight(begins, ".):")) {
			return true
		}
	}
	return false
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
