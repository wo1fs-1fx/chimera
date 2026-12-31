package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Whoever plans a table (hydra_table_plan.go) writes down what belongs in it, and makes something up now and then, though it's told not to:
// "the ten most expensive paintings ever sold" were to have been "sold at a public sale", and eight of the ten were missing (Dec 30 2026).
// These lines are needed: held against the message alone, a television mast is a building. So three others say of each whether the message
// says it, or whoever asks means it, or somebody added it. In 28 real plans that found what was made up, and no real condition went.

const tableMeantWords = `Somebody asked for a table:
<<<
%s
>>>
%sA row of it is one %s. Somebody else wrote down what belongs in it. Some of these lines may say more than the message does, and then things would be missing that the person wants to see.
%s

Hold each line against the message, word by word, and say of each what it is.
SAID: the message says it, in these or other words
MEANT: whoever asks this means it, though it isn't said
ADDED: the message leaves it open: somebody who asked this may well want the others too
A line for each and nothing else: its number, then in a few words why, and behind that one of these three words, like
1: the message says "lakes" - SAID`

var meantRe = regexp.MustCompile(`(?m)^\W*(\d{1,2})\W+(?:(?:.*?\W)?(SAID|MEANT|ADDED)\b\W*|(?:.*?\W)?(SAID|MEANT|ADDED)\b\s*[:;,(–—-].*)$`) // or with the reason behind it

// asMeant takes out of a plan what somebody added to the message.
func (l *hydraLead) asMeant(p *tablePlan) {
	if len(p.Listed) > 1 || len(p.Belongs)+len(p.Out) == 0 || p.One == "" || l.stopped() {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "1. %s\n", p.Row)
	for i, s := range append(slices.Clone(p.Belongs), p.Out...) {
		if i >= len(p.Belongs) {
			s = "not: " + s
		}
		fmt.Fprintf(&b, "%d. %s\n", i+2, s)
	}
	n := 1 + len(p.Belongs) + len(p.Out)
	before := "" // "now the same with their students": whoever planned it had the chat, and what's said there is said
	if chat := firstOf(l.lately, l.before); chat != "" {
		before = "What the message takes from the chat before it, like \"the same for these\", is said as well.\n" + chat + "\n\n"
	}
	words := fmt.Sprintf(tableMeantWords, shortMessage(p.message, tableAsked), before, p.One, strings.TrimSpace(b.String()))
	var jobs []hydraJob[map[int]string]
	for v, again := range []string{"", ", a second reading", ", a third reading"}[:clampInt(len(l.lanes())+1, 2, 3)] { // one computer alone does them one by one
		jobs = append(jobs, hydraJob[map[int]string]{Key: fmt.Sprint(v), Do: func(ctx context.Context, on hydraLane) (map[int]string, error) {
			most := 100 + 50*n
			said, err := l.send(ctx, on, hydraPrompt{Phase: "columns", Title: "What the message says of them" + again, Doing: "reading", Most: answerTime(on, most), Tokens: most, Words: words})
			if err != nil {
				return nil, err
			}
			is := map[int]string{}
			for _, m := range meantRe.FindAllStringSubmatch(strings.ReplaceAll(said.Text, "**", ""), -1) {
				k, _ := strconv.Atoi(m[1])
				is[k] = firstOf(m[2], m[3])
			}
			added := 0
			for _, s := range is {
				if s == "ADDED" {
					added++
				}
			}
			l.says(said.Chat, fmt.Sprintf("%d of %d were added", added, n))
			return is, nil
		}})
	}
	var said []map[int]string
	for _, is := range tableShare(l, hydraPool{Until: time.Now().Add(40 * time.Second), Tries: 1}, jobs) {
		said = append(said, is)
	}
	p.asSaid(said)
}

// asSaid keeps what the readers of the message found in it. A condition goes when most of them say that it was added and none finds it said,
// and what keeps things out when most do. One that has a name of the message in it stays, unless another has that too: "in Europe: a new
// version of an old one counts by its own day" is made up only in part. The first line is what a row is, which the person reads above the
// table: it's said plainly when most call it added, and stays when a rule in it does, so that they see how they were taken.
func (p *tablePlan) asSaid(said []map[int]string) {
	votes := func(k int) (added, found, all int) {
		for _, is := range said {
			switch is[k] {
			case "":
				continue
			case "ADDED":
				added++
			case "SAID":
				found++
			}
			all++
		}
		return added, found, all
	}
	var stay, gone, out []string
	for i, s := range p.Belongs {
		if added, found, all := votes(i + 2); added > 1 && 2*added > all && found == 0 && !letsMoreRe.MatchString(s) && !(p.compares() && letsBoth(s)) {
			gone = append(gone, s)
		} else {
			stay = append(stay, s)
		}
	}
	for i, s := range p.Out {
		if added, _, all := votes(len(p.Belongs) + i + 2); added < 2 || 2*added <= all {
			out = append(out, s)
		}
	}
	has := func(s, name string) bool { return slices.Contains(nameTokens(s), name) }
	for _, s := range gone {
		if slices.ContainsFunc(p.namesIn(s), func(name string) bool {
			return !slices.ContainsFunc(stay, func(o string) bool { return has(o, name) })
		}) {
			stay = append(stay, s)
		}
	}
	p.Belongs, p.Out = stay, out
	if added, found, all := votes(1); added > 1 && 2*added > all && found == 0 {
		p.Row = "Each row is one " + p.One + "."
	}
}

// letsMoreRe is a condition that lets more in: nothing would be missing for it.
var letsMoreRe = regexp.MustCompile(`(?i)^(?:also|even|auch|aussi|también|anche)\b|\b(?:partly|teilweise)\b`)

// namesIn is the names a condition has that the message has too, however that writes them: "the oldest universities in europe".
func (p *tablePlan) namesIn(s string) []string {
	said, as := nameTokens(p.message), append(namesSaid(p.message), namesSaid(s)...)
	if len(as) > 0 && 2*len(namesSaid(p.message)) > len(said) { // written like a title, or all in capitals
		as = namesSaid(s)
	}
	return slices.DeleteFunc(nameTokens(s), func(w string) bool { return !slices.Contains(said, w) || !slices.Contains(as, w) })
}

// namesSaid is the words of a message that are written like names, not those that begin a sentence.
func namesSaid(message string) (names []string) {
	begins := true
	for _, w := range strings.Fields(message) {
		bare := strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if !begins && startsUpper(bare) && (len(bare) > 2 || len(bare) == 2 && strings.ToUpper(bare) == bare) { // the US
			names = append(names, nameTokens(bare)...)
		}
		begins = strings.HasSuffix(w, ".") || strings.HasSuffix(w, "!") || strings.HasSuffix(w, "?") || strings.HasSuffix(w, ":")
	}
	return names
}
