package main

import (
	"regexp"
	"strings"
	"unicode"
)

// "An answer in the language of the ticket" (hydra_pile_read.go). A part's answers follow each other, so an English ticket behind
// a German one was answered in German, two of eighteen on Dec 29 2026, and a customer would have got that. A program knows a
// language by its everyday words. It's sure of one or says nothing, and an answer goes back only when it's sure of both.

// itsTongueRe finds that a request wants each answer in its thing's own language.
var itsTongueRe = regexp.MustCompile(`\bin (?:the |their |its |his |her |each |every |whatever |whichever |that )?(?:same |own |original )?(?:\p{L}+['’]s? (?:own )?)?languages? (?:of (?:the|its|each|every|that) |(?:as|that|which|in which) (?:the |it |they |he |she |each )|(?:it|they|he|she|the \p{L}+|each \p{L}+)(?: is| are| was|['’]s)? (?:wrote|writes?|written|used|came)\b)` +
	`|\bin (?:the same|its own|their own|his own|her own|the sender['’]s|the customer['’]s|the writer['’]s|each (?:one|\p{L}+)['’]s) (?:own )?language\b|\bin (?:their|its) language\b` +
	`|\bin (?:der|derselben|der gleichen|der jeweiligen|ihrer|seiner|deren) (?:gleichen |jeweiligen |eigenen )?sprache(?: de[rs]| in der| wie|[.,;:)]|$)` +
	`|\bdans (?:la|leur|sa) (?:même )?langue(?: d[eu]|[.,;:)]| que|$)|\ben (?:el|su) (?:mismo )?idioma(?: del?| en que| que|[.,;:)]|$)|\bnella (?:stessa |loro |sua )?lingua(?: de| di| in cui|[.,;:)]|$)`)

// tongueWords is the everyday words of some languages. One that several have counts for each of them.
var tongueWords = func() map[string][]string {
	out := map[string][]string{}
	for tongue, words := range map[string]string{
		"English":    `the and you your is are was were have has had this that these with for not but can could will would what when how my we our it they them there from please thanks thank of to be been do does did i me if just still an or so which who why about because should don a any also some there as at by on in out up`,
		"German":     `der die das und ist nicht ich sie wir ein eine einen einem einer mit für auf den dem des von zu zum zur es haben habe hat sind wird werden wurde kann können noch aber auch bei im am uns unser ihre ihr ihnen ihren bitte danke vielen dank schon nach seit wenn oder wie mein meine meinen gerne gern hallo guten mich mir dass sich als nur kein keine was diese dieser`,
		"French":     `le la les des une un est et je vous nous ne pas que qui dans pour avec sur mon ma mes votre vos notre nos ce cette ces il elle ils sont mais du au aux été merci bonjour plus très j c d l qu n s ai avez avons peut puis être fait bien si ou où comme par`,
		"Spanish":    `el la los las un una es y que de en no mi mis por para con se lo le su sus pero está están estoy hola gracias muy más al del puedo puede pueden ha he hay como cuando nos me qué si sí usted ustedes son fue tiene tengo este esta nuestro nuestra buenos días`,
		"Italian":    `il lo la gli le un una è e che di in non mi per con si del della dei delle sono ma ho ha hanno grazie ciao più anche come questo questa nostro nostra vostro vostra vi ci al alla nel nella buongiorno può posso stato essere se da ed io`,
		"Portuguese": `o a os as um uma é e que de em não para com se do da dos das no na nos nas mas mais obrigado obrigada olá por seu sua está você vocês meu minha foi são ao pelo pela como quando muito tem ter já bom dia nosso nossa isso`,
		"Dutch":      `de het een en is niet ik je u wij we van voor met op zijn heeft heb hebben maar ook bij naar dat dit er kan kunnen bedankt hallo graag nog wordt worden mijn uw ons onze als te aan om uit goed geen wel hoe wat dank`,
	} {
		for _, w := range strings.Fields(words) {
			out[w] = append(out[w], tongue)
		}
	}
	return out
}()

// tongueLetters is the languages that are known by their letters.
var tongueLetters = []struct {
	name string
	in   []*unicode.RangeTable
}{
	{"Japanese", []*unicode.RangeTable{unicode.Hiragana, unicode.Katakana}}, {"Korean", []*unicode.RangeTable{unicode.Hangul}}, {"Chinese", []*unicode.RangeTable{unicode.Han}},
	{"a language with Cyrillic letters", []*unicode.RangeTable{unicode.Cyrillic}}, {"Greek", []*unicode.RangeTable{unicode.Greek}},
	{"a language with Arabic letters", []*unicode.RangeTable{unicode.Arabic}}, {"Hebrew", []*unicode.RangeTable{unicode.Hebrew}},
	{"Thai", []*unicode.RangeTable{unicode.Thai}}, {"a language with Devanagari letters", []*unicode.RangeTable{unicode.Devanagari}},
}

// tongueOf is the language a text is written in, "" when that isn't clear: too few words, or two languages in one.
func tongueOf(text string) string {
	letters, latin, by := 0, 0, map[string]int{}
	for _, r := range text {
		if !unicode.IsLetter(r) {
			continue
		}
		if letters++; unicode.Is(unicode.Latin, r) {
			latin++
			continue
		}
		for _, l := range tongueLetters {
			if unicode.In(r, l.in...) {
				by[l.name]++
				break
			}
		}
	}
	if letters-latin > 5 && 2*(letters-latin) > letters {
		if by["Japanese"] > 0 && by["Chinese"] > 0 { // it's written with both
			return map[bool]string{true: "Japanese", false: "Chinese"}[10*by["Japanese"] > by["Chinese"]]
		}
		for name, n := range by {
			if 4*n > 3*(letters-latin) {
				return name
			}
		}
		return ""
	}
	hits, words := map[string]int{}, strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
	for _, w := range words {
		for _, tongue := range tongueWords[w] {
			hits[tongue]++
		}
	}
	best, most, next := "", 0, 0
	for tongue, n := range hits {
		if n > most {
			best, most, next = tongue, n, most
		} else if n > next {
			next = n
		}
	}
	if most < 3 || 9*most < len(words) || most < next+2 || 2*most < 3*next {
		return ""
	}
	return best
}

// tongueRules is that rule, where a request has it: for the text of an answer that it's said of, the longest where that isn't
// clear. Each thing then knows its language.
func (p *pile) tongueRules() []pileRule {
	if p.made || !itsTongueRe.MatchString(alikeText(p.common)) {
		return nil
	}
	sure := 0
	for i := range p.things {
		if p.things[i].tongue = tongueOf(p.things[i].text); p.things[i].tongue != "" {
			sure++
		}
	}
	if sure == 0 {
		return nil
	}
	r := pileRule{Tongue: true}
	if len(p.fields) > 0 {
		plain := alikeText(p.common)
		at := itsTongueRe.FindStringIndex(plain)[0]
		near := -1
		for _, f := range p.fields {
			if f.kind != "" && f.kind != "words" {
				continue
			}
			for _, k := range wordPlaces(plain[:at], alikeText(f.name)) {
				if k > near {
					near, r.Field = k, f.name
				}
			}
		}
	}
	return []pileRule{r}
}

// otherTongue says of an answer that it's in another language than its thing, "" when nobody can be sure of that.
func (r pileRule) otherTongue(p *pile, a pileAnswer) string {
	if a.tongue == "" {
		return ""
	}
	said, what := a.text, "it"
	if len(p.fields) > 0 {
		said = ""
		for _, f := range p.fields {
			if s := valueWords(a.fields[f.name]); r.Field == f.name || r.Field == "" && len(s) > len(said) {
				if said, what = s, `"`+f.name+`"`; r.Field != "" {
					break
				}
			}
		}
	}
	is := tongueOf(said)
	if is == "" || is == a.tongue {
		return ""
	}
	return what + " is in " + is + ", and the " + firstOf(p.one, "thing") + " is in " + a.tongue + ": the request wants it in the " + firstOf(p.one, "thing") + "'s own language"
}

// ---------- whose row it is ----------

// whose is the head of a column that says whose each row of a table is, "" when one of the answers' own columns does. Eighteen
// tickets came back with a team and a reply each, as they were asked for, and nobody could see which ticket a row was about.
func (p *pile) whose(there []int, got map[int]pileAnswer) string {
	if p.number != "" || p.made || p.one == "" {
		return ""
	}
	for _, f := range p.fields {
		if strings.EqualFold(f.name, p.one) { // "Town", whatever a model has made of the town's name
			return ""
		}
		n := 0
		for _, i := range there {
			if v := alikeText(valueWords(got[i].fields[f.name])); v != "" && p.goesBy(i, v) {
				n++
			}
		}
		if 5*n >= 4*len(there) {
			return ""
		}
	}
	return upperFirst(p.one)
}

// goesBy is whether words are what a thing goes by: its number or code, its name, all of it where it's short, or its key.
func (p *pile) goesBy(i int, words string) bool {
	th := p.things[i]
	for _, s := range []string{p.label(i), th.own, th.name, p.call(i)} {
		if s = alikeText(s); s != "" && s == words {
			return true
		}
	}
	if own := alikeText(th.text); len(own) <= 120 && own == words || len(words) > 3 && strings.HasPrefix(own, words) {
		return true
	}
	for _, v := range th.key {
		if alikeText(valueWords(v)) == words {
			return true
		}
	}
	return false
}
