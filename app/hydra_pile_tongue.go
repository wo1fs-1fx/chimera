package main

import (
	"maps"
	"regexp"
	"slices"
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

func wantsItsTongue(s string) bool { return itsTongueRe.MatchString(alikeText(s)) }

// tongueRules is that rule, where a request has it: for the text of an answer that it's said of, the longest where that isn't
// clear. Each thing then knows its language. It may have been said earlier in the chat, as long as the request itself names none.
func (p *pile) tongueRules() []pileRule {
	if p.made || !wantsItsTongue(p.asked) && (namesTongue(p.asked) || !wantsItsTongue(p.common)) {
		return nil
	}
	return p.itsTongue()
}

func (p *pile) itsTongue() []pileRule {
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
		plain, at, near := alikeText(p.common), 0, -1
		if m := itsTongueRe.FindStringIndex(plain); m != nil {
			at = m[0]
		}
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

// chatTongues has a pile go by what was last said of languages: in the request, else in the chat before it, from its end on, else in
// the notes. "In the language of the mail" is the rule above, and where a language is named, or a translation, no program can say
// what's meant. (An older "in the language of the mail" had held although the person wanted English since.) Where nobody has said
// anything, an answer goes back that's in a language which neither its thing nor the person's own words are in: what was said before
// goes to every part as well, and with some German and French mails in it 3 of 48 answers to English ones were in those (Dec 30 2026).
func (p *pile) chatTongues(before []ChatMessage, notes ChatNotes) {
	if p.made || p.form == pileCode {
		return
	}
	rest := slices.DeleteFunc(slices.Clone(p.rules), func(r pileRule) bool { return r.Tongue })
	for _, s := range append(append([]string{p.asked}, saidBefore(before)...), strings.Join(append(slices.Clone(notes.Memory), notes.Group, notes.Folder), "\n")) {
		if wantsItsTongue(s) {
			if len(rest) == len(p.rules) { // it stands in the notes
				p.rules = append(rest, p.itsTongue()...)
			}
			return
		}
		if namesTongue(s) {
			p.rules = rest
			return
		}
	}
	p.rules = append(rest, p.strayRules(before, notes)...)
}

// saidBefore is the person's messages, the newest first.
func saidBefore(before []ChatMessage) (out []string) {
	for _, m := range slices.Backward(before) {
		if m.Role == "user" {
			out = append(out, m.Content)
		}
	}
	return out
}

// strayRules is that last rule. There's none where a field of the answers is for one language, and none that a program could hold
// anything against: the person writes in a language that isn't known here, say. And it goes where most answers break it at first
// (holds): there's a reason for it then that isn't seen here.
func (p *pile) strayRules(before []ChatMessage, notes ChatNotes) []pileRule {
	if slices.ContainsFunc(p.fields, func(f pileField) bool { return tongueField(f.name) }) {
		return nil
	}
	p.spoken = tonguesOf(p.asked)
	for _, s := range append(slices.Clone(notes.Memory), notes.Group, notes.Folder) {
		maps.Copy(p.spoken, tonguesOf(s))
	}
	for _, s := range saidBefore(before) {
		maps.Copy(p.spoken, spokenIn(s))
	}
	if len(p.spoken) == 0 || !p.thingsTongues() {
		return nil
	}
	return []pileRule{{Stray: true}}
}

// thingsTongues has each thing know its language, and says whether any is clear. One that speaks of a language itself has none: "Do
// you have it in German, too?" may well be answered in that.
func (p *pile) thingsTongues() (any bool) {
	for i := range p.things {
		if p.things[i].tongue = ""; !namesTongue(p.things[i].text) {
			p.things[i].tongue = tongueOf(p.things[i].text)
		}
		any = any || p.things[i].tongue != ""
	}
	return any
}

// tonguesOf is the languages of a text, of all of it and of each of its lines.
func tonguesOf(s string) map[string]bool {
	out := map[string]bool{}
	for _, l := range append(strings.Split(s, "\n"), s) {
		if t := tongueOf(l); t != "" {
			out[t] = true
		}
	}
	return out
}

// spokenIn is the languages of a message's own words. What stands in a list there, like the mails of a pile before, somebody else
// may have written, so it counts only where there's nothing else to go by.
func spokenIn(s string) map[string]bool {
	var own strings.Builder
	lists, at := listsIn(s), 0
	slices.SortFunc(lists, func(a, b textList) int { return a.from() - b.from() })
	for _, l := range lists {
		if l.from() >= at {
			own.WriteString(s[at:l.from()])
			own.WriteString("\n")
		}
		at = max(at, l.to())
	}
	own.WriteString(s[at:])
	if out := tonguesOf(own.String()); len(out) > 0 {
		return out
	}
	return tonguesOf(s)
}

// namesTongue is whether words say something of a language: one by its name or as DE, a translation, "in both languages". "In the
// language of the mail" is no more than what holds anyway, and "in simple language" isn't about one.
func namesTongue(s string) bool {
	said := styleTongueRe.ReplaceAllString(itsTongueRe.ReplaceAllString(alikeText(s), " "), " ")
	return tongueNameRe.MatchString(said) || tongueCodeRe.MatchString(s)
}

// tongueField is a field of an answer that's for one language, as "de", "reply_fr" or "german".
func tongueField(name string) bool {
	return namesTongue(strings.ReplaceAll(name, "_", " ")) || slices.ContainsFunc(strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) }), func(w string) bool {
		return len(w) == 2 && tongueCodeRe.MatchString(strings.ToUpper(w)) || w == "it" || w == "IT"
	})
}

var (
	tongueCodeRe  = regexp.MustCompile(`(?:^|[^\p{L}\p{N}])(?:EN|DE|FR|ES|PT|NL|JA|JP|ZH|CN|KO|RU|PL|TR|SV|DA|FI|CS|EL)(?:$|[^\p{L}\p{N}])`)
	styleTongueRe = regexp.MustCompile(`(?:simple|plain|easy|clear|everyday|formal|informal|casual|friendly|polite|professional|neutral|kind|warm|strong|bad|foul|body|sign|programming|business|natural|modern|inclusive) language|(?:einfache|klare|leichte|verständliche|kindgerechte|freundliche|höfliche|formelle|lockere)[rn]? sprache`)
	// tongueNameRe is the names of languages in seven of them, and the words for a language and a translation.
	tongueNameRe = regexp.MustCompile(`(?:^|[^\p{L}])(?:` + strings.Join([]string{
		`english|german|french|spanish|italian|portuguese|dutch|flemish|russian|ukrainian|(?:in|into|to|from|and|or|speaks?),? polish|czech|slovak|sloven(?:e|ian)|hungarian|romanian|bulgarian|croatian|serbian|bosnian|albanian|greek|turkish|arabic|hebrew|persian|farsi|hindi|urdu|bengali|punjabi|tamil|chinese|mandarin|cantonese|japanese|korean|vietnamese|thai|indonesian|malay|tagalog|filipino|swahili|swedish|norwegian|danish|finnish|icelandic|estonian|latvian|lithuanian|catalan|basque|galician|welsh|irish|gaelic|latin|esperanto|yiddish|afrikaans`,
		`deutsch(?:e[nmrs]?|sprachig\p{L}*)?|englisch\p{L}*|französisch\p{L}*|spanisch\p{L}*|italienisch\p{L}*|portugiesisch\p{L}*|niederländisch\p{L}*|holländisch\p{L}*|russisch\p{L}*|ukrainisch\p{L}*|polnisch\p{L}*|tschechisch\p{L}*|ungarisch\p{L}*|rumänisch\p{L}*|griechisch\p{L}*|türkisch\p{L}*|arabisch\p{L}*|hebräisch\p{L}*|chinesisch\p{L}*|japanisch\p{L}*|koreanisch\p{L}*|schwedisch\p{L}*|norwegisch\p{L}*|dänisch\p{L}*|finnisch\p{L}*|latein\p{L}*`,
		`anglais(?:es?)?|allemande?s?|fran[çc]ais(?:es?)?|espagnole?s?|italien(?:ne)?s?|portugais(?:es?)?|néerlandais(?:es?)?|russes?|ukrainien(?:ne)?s?|polonais(?:es?)?|tchèques?|hongrois(?:es?)?|grec(?:que)?s?|tur(?:c|que)s?|arabes?|hébreu|chinois(?:es?)?|japonais(?:es?)?|coréen(?:ne)?s?|suédois(?:es?)?|norvégien(?:ne)?s?|danois(?:es?)?|finnois(?:es?)?`,
		`ingl[ée]s(?:a|es|as)?|alem[áa]n(?:a|es|as)?|franc[ée]s(?:a|es|as)?|espa[ñn]ol(?:a|es|as)?|castellano|italian[oa]s?|portugu[ée]s(?:a|es|as)?|neerland[ée]s(?:a|es|as)?|holand[ée]s(?:a|es|as)?|rus[oa]s?|polac[oa]s?|chin[oa]s?|japon[ée]s(?:a|es|as)?|corean[oa]s?|árabes?|grieg[oa]s?|turc[oa]s?|catal[áa]n`,
		`ingles[ei]|tedesc(?:[oa]|h[ie])|frances[ei]|spagnol[oaie]|portoghes[ei]|olandes[ei]|russ[oaie]|polacc(?:[oa]|h[ie])|cines[ei]|giappones[ei]|corean[ie]|arab[oaie]|grec(?:[oai]|he)|turc(?:h[ie])`,
		`ingl[êe]s|alem(?:ão|ã|ães|ao)|franc[êe]s|espanh(?:ol|ola|óis)|portugu[êe]s|holand[êe]s|polon[êe]s|chin[êe]s|japon[êe]s|greg[oa]s?`,
		`engelse?|duitse?|franse?|spaanse?|italiaanse?|portuge(?:es|se)|nederlandse?|russische?|poolse?|tsjechische?|griekse?|turkse?|arabische?|chinees|japanse?|koreaanse?|zweedse?|noorse?|deense?|finse?`,
		`translat\p{L}*|ueberset\p{L}*|überset\p{L}*|tradui\p{L}*|traduct\p{L}*|traducc\p{L}*|traduc[ei]\p{L}*|traduz\p{L}*|tradur\p{L}*|tradu[çc]\p{L}*|vertaa?l\p{L}*|locali[sz]\p{L}*`,
		`languages?|(?:bi|tri|multi)lingual|sprachen?|(?:zwei|drei|mehr)sprachig\p{L}*|langues?|(?:bi|tri|pluri|multi)lingues?|idiomas?|lenguas?|lingu[ae]|línguas?|taal|talen|(?:twee|drie|meer)talige?`,
	}, "|") + `)(?:$|[^\p{L}])`)
)

// otherTongue says of an answer that it's in another language than its thing, "" when nobody can be sure of that. Where nobody has
// said what it's to be in, one that the person writes in is as good.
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
	is, one := tongueOf(said), firstOf(p.one, "thing")
	if is == "" || is == a.tongue || r.Stray && p.spoken[is] {
		return ""
	}
	why, in := "the request wants it in the "+one+"'s own language", a.tongue
	if r.Stray {
		why = "nobody asked for " + is
	}
	if strings.Contains(in, " ") { // "a language with Greek letters"
		in = "the " + one + "'s language"
	}
	return what + " is in " + is + ", and the " + one + " is in " + a.tongue + ": " + why + writeIn + in
}

// writeIn parts what the model is to do from what's wrong. Told only that, it wrote the answer in the same language again, 6 times of
// 8, and with this in the right one, 11 times of 12 (Dec 30 2026). The person is told only what's wrong (onlyWhy).
const writeIn = ". Write it in "

func onlyWhy(said string) string {
	if why, _, is := strings.Cut(said, writeIn); is {
		return why + "."
	}
	return said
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
