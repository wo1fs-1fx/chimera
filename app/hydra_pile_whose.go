package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Whose mail it is (hydra_pile_read.go). Of thirty replies to a shop's mails one went to another customer, "Bonjour Claire," to Amélie
// (Dec 31 2026), and no model had named a rule for that. Who wrote each mail stands in the request, so a program reads it there and holds
// it against the name that an answer greets by. It speaks up only when it's sure: that name is another one's who wrote, and it stands
// neither in the answer's own mail nor in the request. A nickname stays, and so does one person whom all of the answers are for.

// ---------- who a thing is from ----------

var (
	// fromLabelRe is who a thing is from, as a mail program or a form has it: "From: Mia Berg <mia@…>", "Name: Mia Berg".
	fromLabelRe = regexp.MustCompile(`^[\s*_]*(?i:from|von|de|da|van|name|customer|kunde|kundin|client|cliente|sender|absender)[*_]{0,2}:[*_]{0,2}\s*(` + personName + `)`)
	// fromLastRe is that where it's signed: "…, can I get a new one? Mia".
	fromLastRe = regexp.MustCompile(`(?:[.!?…,;)]|\n)[\s–—-]*(` + personName + `)\s*$`)
	onlyNameRe = regexp.MustCompile(`^` + personName + `$`)
	// besideNames are words that go with a name, and noNames stand in the place of one: "Dear Valued Customer", "Hallo Team".
	besideNames = strings.Fields(`mr mrs ms miss mx dr prof professor herr herrn frau monsieur madame mademoiselle mme mlle señor señora señorita sr sra srta don doña signor signora signore sig senhor senhora meneer mevrouw
		hi hey hello dear hallo bonjour hola ciao good family familie famille familia famiglia`)
	noNames = strings.Fields(`customer customers client clients cliente clienta clientes clienti kunde kunden kundin kundinnen klant klanten guest guests gast gäste gasten ospite ospiti friend friends freund freunde freundin ami amis amie
		amigo amigos amiga amico amici vriend sir madam everyone everybody all there team shop store support service folks`)
)

// from is who a thing is from, "" where nobody can say.
func (th pileThing) from() string {
	text := strings.TrimSpace(th.text)
	line, _, _ := strings.Cut(text, "\n")
	if m := pileNumberRe.FindStringSubmatch(line); m != nil {
		line = strings.TrimLeft(m[7], "-–—: ")
	}
	for _, x := range []struct {
		re *regexp.Regexp
		in string
	}{{fromLabelRe, line}, {fromFirstRe, line}, {fromLastRe, text}} {
		if m := x.re.FindStringSubmatch(x.in); m != nil && len(personWords(strings.Join(m[1:], ""))) > 0 {
			return strings.Join(m[1:], "")
		}
	}
	return ""
}

// plainerWords is plainWords without the signs on their letters: who is called Amélie writes Amelie now and then.
func plainerWords(s string) string { return plainLetters.Replace(plainWords(s)) }

// personWords is the names of a person, without what only goes with them; none for what's no name.
func personWords(person string) (out []string) {
	for _, w := range strings.Fields(plainWords(person)) {
		switch {
		case slices.Contains(noNames, w):
			return nil
		case utf8.RuneCountInString(w) > 1 && !slices.Contains(besideNames, w) && !closings[w]:
			out = append(out, plainLetters.Replace(w))
		}
	}
	return out
}

// theirNames is the names of all those the things are from. What a thing is called counts only where all of that is a name: a point's whole
// line has other words with a capital in it, "Ich bin seit Jahren Kundin", and "Liebe Kundin," would have been somebody else.
func (p *pile) theirNames() map[string]bool {
	out := map[string]bool{}
	for _, th := range p.things {
		who := th.from()
		if who == "" && onlyNameRe.MatchString(th.name) {
			who = th.name
		}
		for _, w := range personWords(who) {
			out[w] = true
		}
	}
	return out
}

// ---------- the name in the greeting ----------

// greetsRe is the line in which an answer greets somebody, with the name: "Bonjour Claire,", "Buenas tardes, Lucía, …", "Dear Mr. Weber:".
var greetsRe = regexp.MustCompile(`^[\s*_>"“¡]*(?i:hi|hey|hello|dear|good (?:morning|afternoon|evening|day)|hallo|guten (?:tag|morgen|abend)|moin|servus|liebe[rs]?|sehr geehrte[rs]?|` +
	`bonjour|bonsoir|salut|chère?|hola|buen(?:os|as)? (?:días?|tardes|noches)|estimad[oa]|querid[oa]|ciao|buongiorno|buonasera|salve|gentile|car[oa]|` +
	`olá|oi|bom dia|boa (?:tarde|noite)|prezad[oa]|beste|hoi|goede(?:morgen|middag|navond|ndag)|geachte),? (\p{Lu}[\p{L}'’.-]*(?: \p{Lu}[\p{L}'’.-]*){0,3}) ?(?:[,!:;–—-]|$)`)

// wrongName says that an answer greets by a name which another thing is from, and which neither its own has nor the request, where all
// of them may be written to one person. "" when that isn't sure.
func (p *pile) wrongName(a pileAnswer) string {
	texts := []string{a.text}
	for _, f := range p.fields {
		texts = append(texts, valueWords(a.fields[f.name]))
	}
	for _, text := range texts {
		for _, line := range strings.SplitN(strings.TrimSpace(text), "\n", 4) { // it may have a title
			m := greetsRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			for _, w := range personWords(m[1]) {
				if !p.who[w] || containsWord(plainerWords(a.of), w) || containsWord(plainerWords(p.common+" "+p.notes), w) {
					continue
				}
				own := ""
				if who := (pileThing{text: a.of}).from(); strings.Contains(who, " ") { // one word may be a note: "Email 4 (Urgent):"
					own = "; the name in this one is " + who
				}
				return fmt.Sprintf("it greets “%s”, a name from another %s%s", m[1], firstOf(p.one, "thing"), own)
			}
			break
		}
	}
	return ""
}
