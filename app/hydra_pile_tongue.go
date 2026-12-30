package main

import (
	"fmt"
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
	`|\bdans (?:la|leur|sa) (?:même )?langue(?: d[eu]|[.,;:)]| que|$)|\ben (?:el|su) (?:mismo )?idioma(?: del?| en que| que|[.,;:)]|$)|\bnella (?:stessa |loro |sua )?lingua(?: de| di| in cui|[.,;:)]|$)` +
	`|\bin (?:the|its|each|every|that|this) (?:\p{L}+ )?(?:mail|e-?mail|message|ticket|review|comment|letter|text|question|request|post|customer|sender|writer|author)['’]s (?:own )?language\b|\b(?:match(?:es|ing)?|us(?:e|es|ing)|keep(?:s|ing)?|follow(?:s|ing)?) the (?:same )?language (?:of (?:the|each|every|its) |(?:it|they|the \p{L}+|each \p{L}+) )` +
	`|\bin (?:de|dezelfde|hun eigen|zijn eigen|haar eigen) taal(?: van| als| waarin|[.,;:)]|$)|\bn[oa] (?:mesm[oa] )?(?:idioma|língua)(?: d[oae]s?\b| em que|[.,;:)]|$)|\ben la (?:misma )?lengua(?: del?\b| en que|[.,;:)]|$)`)

// tongueWords is the everyday words of some languages. One that several have counts for each of them.
var tongueWords = func() map[string][]string {
	out := map[string][]string{}
	for tongue, words := range map[string]string{
		"English":    `the and you your is are was were have has had this that these with for not but can could will would what when how my we our it they them there from please thanks thank of to be been do does did i me if just still an or so which who why about because should don a any also some there as at by on in out up s no`,
		"German":     `der die das und ist nicht ich sie wir ein eine einen einem einer mit für auf den dem des von zu zum zur es haben habe hat sind wird werden wurde kann können noch aber auch bei im am uns unser ihre ihr ihnen ihren bitte danke vielen dank schon nach seit wenn oder wie mein meine meinen gerne gern hallo guten mich mir dass sich als nur kein keine was diese dieser da du in um an er so also war will man wo`,
		"French":     `de en à son sa ses leur le la les des une un est et je vous nous ne pas que qui dans pour avec sur mon ma mes votre vos notre nos ce cette ces il elle ils sont mais du au aux été merci bonjour plus très j c d l qu n s ai avez avons peut puis être fait bien si ou où comme par a y se mis ci non me te cet leurs tout tous toute toutes chaque autre autres déjà sans sous entre après avant aussi dont lors afin ici peu soit sera serait doit`,
		"Spanish":    `el la los las un una es y que de en no mi mis por para con se lo le su sus pero está están estoy hola gracias muy más al del puedo puede pueden ha he hay como cuando nos me qué si sí usted ustedes son fue tiene tengo este esta nuestro nuestra buenos días a o te e bien u has estos estas ese esa eso donde porque también solo sólo entre desde hasta sin sobre todo todos toda todas cada otro otra ya sea ser quiere quieres tu tus aquí ahora así nada algo tan hace hacer tener`,
		"Italian":    `il lo la gli le un una è e che di in non mi per con si del della dei delle sono ma ho ha hanno grazie ciao più anche come questo questa nostro nostra vostro vostra vi ci al alla nel nella buongiorno può posso stato essere se da ed io l su s a i o quando c ai ne te d dal dalla dai dalle nei nelle negli allo agli alle dello degli questi queste quello quella solo tutto tutti tutte ogni altro altra già dove perché senza dopo prima fare avere viene vengono`,
		"Portuguese": `o a os as um uma é e que de em não para com se do da dos das no na nos nas mas mais obrigado obrigada olá por seu sua está você vocês meu minha foi são ao pelo pela como quando muito tem ter já bom dia nosso nossa isso ou este esta à lo la los las s ele ela eles elas seus suas deste desta neste nesta também só até entre sobre sem cada outro outra ser há onde porque todos todas tudo aqui agora assim nada fazer sido esse essa pelos pelas`,
		"Dutch":      `de het een en is niet ik je u wij we van voor met op zijn heeft heb hebben maar ook bij naar dat dit er kan kunnen bedankt hallo graag nog wordt worden mijn uw ons onze als te aan om uit goed geen wel hoe wat dank in of die al was wie los s`,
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

// tongueOf is the language a text is written in, "" when that isn't clear: too few words, or two languages in one, like a German mail
// above an English footer.
func tongueOf(text string) string { return tongueIn(text, false) }

// tongueIn is it. most: a text that's four times as much in one language as in another is in that one: a German answer with a few
// English words in it.
func tongueIn(text string, most bool) string {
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
	words := tongueSplit(webAddressRe.ReplaceAllString(text, " "))
	hits, best := map[string]int{}, ""
	for _, w := range words {
		for _, tongue := range tongueWords[w] {
			if hits[tongue]++; hits[tongue] > hits[best] {
				best = tongue
			}
		}
	}
	if hits[best] < 3 || 9*hits[best] < len(words) {
		return ""
	}
	for tongue := range hits { // held against each other one by the words that only one of the two has
		if tongue == best {
			continue
		}
		mine, alone, its, kinds := 0, false, 0, map[string]bool{}
		for _, w := range words {
			switch of := tongueWords[w]; {
			case slices.Contains(of, best) == slices.Contains(of, tongue):
			case slices.Contains(of, best):
				mine, alone = mine+1, alone || len(of) == 1 // "the", which no other of them has
			default:
				its++
				kinds[w] = true
			}
		}
		switch {
		case mine < its+2 && !(its == 0 && alone && 4*hits[best] >= len(words)), 2*mine < 3*its:
			return ""
		case len(kinds) > 1 && 30*its >= len(words) && !(most && mine >= 4*its):
			return ""
		}
	}
	return best
}

// wantsItsTongue is whether words want that. "All in the same language" is a wish for one.
func wantsItsTongue(s string) bool {
	said := alikeText(s)
	return itsTongueRe.MatchString(oneTongueRe.ReplaceAllString(said, " "))
}

var oneTongueRe = regexp.MustCompile(`(?:^|[^\p{L}])(?:all|all of them|everything|everybody|alles?|alle in|tou[ts]|todos?|tutt[oi]) (?:in|dans|en|nella) (?:the |one |a |der |la |el |una? )?(?:same|single|one|gleichen|(?:der)?selben|même|mism[oa]|stessa) (?:language|sprache|langue|idioma|lengua|lingua)`)

// tongueRules is that rule, where the request itself has it: for the text of an answer that it's said of, the longest where that isn't
// clear. Each thing then knows its language. One that the request names besides will do as well: "but the French ones in English".
func (p *pile) tongueRules() []pileRule {
	if p.made || !wantsItsTongue(p.asked) || !p.thingsTongues() {
		return nil
	}
	p.spoken = namedTongues(p.asked)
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

// thingsTongues has each thing know its language, and says whether any is clear.
func (p *pile) thingsTongues() (any bool) {
	for i := range p.things {
		text := p.things[i].text
		if p.inJSON { // "created_at", "from" and "is_open" are nobody's words
			text = quotedKeyRe.ReplaceAllString(text, " ")
		}
		p.things[i].tongue = tongueOf(text)
		any = any || p.things[i].tongue != ""
	}
	return any
}

// chatTongues is what holds in a chat where the request itself says nothing of a language. What was said before goes to every part as
// well, and with some German and French mails in it 17 of 120 answers to English ones were in those (Dec 30 2026). So an answer goes back
// that strays into a language which stands near it, in another of the things or earlier in the chat, and which neither its own thing
// nor the person has used. One that stands nowhere near was meant ("a card in each guest's mother tongue"), whatever words asked for
// it. And there's no such rule where the person has asked for a language or a translation, unless it was "in the language of the mail"
// since. Whoever spoke of it last is right: the request, their messages before it, their notes.
func (p *pile) chatTongues(before []SessionMessage, notes ChatNotes) {
	if p.made || p.form == pileCode || slices.ContainsFunc(p.rules, func(r pileRule) bool { return r.Tongue }) {
		return
	}
	said, near := []string{p.asked}, map[string]bool{} // the person's own words, the newest first
	for _, m := range slices.Backward(before) {
		if m.Role == "user" {
			said = append(said, withoutPile(m.Content))
		}
		maps.Copy(near, tonguesOf(m.Content))
	}
	said = append(said, strings.Join(append(slices.Clone(notes.Memory), notes.Group, notes.Folder), "\n"))
	since := len(said) // what was said of languages before that is over
	for k, s := range said {
		if wantsItsTongue(s) {
			since = k
			break
		}
		if asksTongue(s) {
			return
		}
	}
	if !p.thingsTongues() || slices.ContainsFunc(p.fields, func(f pileField) bool { return tongueField(f.name) }) {
		return
	}
	for i := range p.things {
		th := &p.things[i]
		if near[th.tongue] = true; asksTongue(th.text) || len(namedTongues(th.text)) > 0 { // "Do you have it in German, too?" may well be answered in that
			th.tongue = ""
		}
	}
	for k, s := range said {
		for t := range tonguesOf(s) {
			delete(near, t)
		}
		if k <= since {
			for t := range namedTongues(s) {
				delete(near, t)
			}
		}
	}
	if len(tonguesOf(p.asked)) == 0 { // "Answer these.": any that has one of its words
		for _, w := range tongueSplit(p.asked) {
			for _, t := range tongueWords[w] {
				delete(near, t)
			}
		}
	}
	if delete(near, ""); len(near) > 0 {
		p.stray, p.rules = near, append(slices.Clone(p.rules), pileRule{Stray: true})
	}
}

// withoutPile is a message without the longest list in it: the mails of a pile before, which others have written. "Do you have the
// manual in German?" is no wish of the person's.
func withoutPile(s string) string {
	from, to := 0, 0
	for _, l := range listsIn(s) {
		if l.to()-l.from() > to-from {
			from, to = l.from(), l.to()
		}
	}
	return s[:from] + "\n" + s[to:]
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

// webAddressRe is addresses, whose "com" and "de" are nobody's words.
var webAddressRe = regexp.MustCompile(`(?:https?://|www\.)\S+|\S+@\S+`)

func tongueSplit(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
}

// asksTongue is whether words ask for a language: "in German", "German only", "into DE and FR", a translation, "in both languages".
// "In the language of the mail" is no more than what holds anyway, and "in simple language" isn't about one.
func asksTongue(s string) bool {
	said := styleTongueRe.ReplaceAllString(itsTongueRe.ReplaceAllString(alikeText(s), " "), " ")
	return tongueAskedRe.MatchString(said) || tongueCodeRe.MatchString(s)
}

// namedTongues is the languages that words name, whatever for: "I speak German and English". An answer in one of them may be wanted.
func namedTongues(s string) map[string]bool {
	out, plain := map[string]bool{}, alikeText(s)
	for tongue, names := range tongueNames {
		if names.MatchString(plain) {
			out[tongue] = true
		}
	}
	for tongue, code := range map[string]string{"English": "EN", "German": "DE", "French": "FR", "Spanish": "ES", "Italian": "IT", "Portuguese": "PT", "Dutch": "NL"} {
		if containsWord(s, code) {
			out[tongue] = true
		}
	}
	return out
}

// tongueField is a field of an answer that's for one language, as "de", "reply_fr" or "german".
func tongueField(name string) bool {
	return len(namedTongues(strings.ReplaceAll(name, "_", " "))) > 0 || slices.ContainsFunc(strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) }), func(w string) bool {
		return slices.Contains(tongueCodes, strings.ToUpper(w))
	})
}

// tongueCodes is languages by two letters. In capitals some are other words as well (IT, UK), so they count only where they're asked for.
var tongueCodes = strings.Fields("EN DE FR ES IT PT NL JA JP ZH CN KO KR RU UK PL TR SV DA FI CS HU RO BG EL AR HE HI TH VI")

// tongueNames is the names of the languages that tongueOf knows, in seven of them.
var tongueNames = func() map[string]*regexp.Regexp {
	out := map[string]*regexp.Regexp{}
	for tongue, names := range tongueNamed {
		out[tongue] = regexp.MustCompile(`(?:^|[^\p{L}])(?:` + names + `)(?:$|[^\p{L}])`)
	}
	return out
}()

var tongueNamed = map[string]string{
	"English":    `english|englisch\p{L}*|anglais(?:es?)?|ingl[éeê]s(?:a|es|as)?|ingles[ei]|engelse?`,
	"German":     `german|deutsch(?:e[nmrs]?|sprachig\p{L}*)?|allemande?s?|alem[áa]n(?:a|es|as)?|tedesc(?:[oa]|h[ie])|alem(?:ão|ã|ães|ao)|duitse?`,
	"French":     `french|französisch\p{L}*|fran[çc]ais(?:es?)?|franc[éeê]s(?:a|es|as)?|frances[ei]|franse?`,
	"Spanish":    `spanish|spanisch\p{L}*|espagnole?s?|espa[ñn]ol(?:a|es|as)?|castellano|spagnol[oaie]|espanh(?:ola?|óis)|spaanse?`,
	"Italian":    `italian|italienisch\p{L}*|italien(?:ne)?s?|italian[oaie]s?|italiaanse?`,
	"Portuguese": `portuguese|portugiesisch\p{L}*|portugais(?:es?)?|portugu[éeê]s(?:a|es|as)?|portoghes[ei]|portuge(?:es|se)`,
	"Dutch":      `dutch|flemish|niederländisch\p{L}*|holländisch\p{L}*|(?:néer|h?ol)landais(?:es?)?|neerland[éeê]s(?:a|es|as)?|holand[éeê]s(?:a|es|as)?|olandes[ei]|nederlandse?`,
	"Greek":      `greek|griechisch\p{L}*|grec(?:que)?s?|grieg[oa]s?|grec(?:[oai]|he)|greg[oa]s?|griekse?`,
	"Hebrew":     `hebrew|yiddish|hebräisch\p{L}*|hébreu|hebreo|ebraico|hebraico|hebreeuwse?`,
	"Thai":       `thai`,
	"Chinese":    `chinese|mandarin|cantonese|chinesisch\p{L}*|chinois(?:es?)?|chino|cines[ei]|chin[êe]s|chinees`,
	"Japanese":   `japanese|japanisch\p{L}*|japonais(?:es?)?|japon[éeê]s(?:a|es|as)?|giappones[ei]|japanse?`,
	"Korean":     `korean|koreanisch\p{L}*|coréen(?:ne)?s?|corean[oaie]s?|koreaanse?`,

	"a language with Cyrillic letters":   `russian|ukrainian|bulgarian|serbian|macedonian|belarusian|kazakh|kyrgyz|mongolian|tajik|(?:russ|ukrain|bulgar|serb)isch\p{L}*|russes?|ukrainien(?:ne)?s?|rus[oa]s?|russ[oaie]`,
	"a language with Arabic letters":     `arabic|persian|farsi|urdu|pashto|dari|kurdish|sindhi|uyghur|(?:arab|pers|kurd)isch\p{L}*|[aá]rabes?|arab[oaie]`,
	"a language with Devanagari letters": `hindi|nepali|marathi|sanskrit`,
}

var (
	styleTongueRe = regexp.MustCompile(`(?:simple|plain|easy|clear|everyday|formal|informal|casual|friendly|polite|professional|neutral|kind|warm|strong|bad|foul|body|sign|programming|business|natural|modern|inclusive) language|(?:einfache|klare|leichte|verständliche|kindgerechte|freundliche|höfliche|formelle|lockere)[rn]? sprache`)
	// tongueCodeRe is "in DE", "EN and FR", "DE: …", pt-BR and en_US.
	tongueCodeRe = func() *regexp.Regexp {
		codes, sure := `(?:`+strings.Join(tongueCodes, "|")+`)`, `(?:EN|DE|FR|ES|PT|NL)`
		return regexp.MustCompile(`(?:^|[^\p{L}\p{N}])(?:(?:[Ii]n|[Ii]nto|[Aa]uf|[Ee]n|[Ee]m) ` + codes + `|` + codes + `(?: ?[,/&+] ?| (?:and|or|und|oder|et|ou|y|e|en|of) )` + sure + `|` + sure + `(?: ?[,/&+] ?| (?:and|or|und|oder|et|ou|y|e|en|of) )` + codes + `|` + sure + ` ?:|[a-z]{2,3}[-_][A-Z]{2})(?:$|[^\p{L}\p{N}])`)
	}()
	tongueAskedRe = func() *regexp.Regexp {
		names := `(?:polish|czech|slovak|sloven(?:e|ian)|hungarian|romanian|croatian|bosnian|albanian|turkish|vietnamese|indonesian|malay|tagalog|filipino|swahili|swedish|norwegian|danish|finnish|icelandic|estonian|latvian|lithuanian|catalan|basque|galician|breton|welsh|irish|gaelic|scots|maltese|luxembourgish|latin|esperanto|klingon|afrikaans|zulu|yoruba|igbo|hausa|somali|amharic|bengali|punjabi|gujarati|tamil|telugu|kannada|malayalam|sinhala|armenian|georgian|azerbaijani|uzbek|tibetan|khmer|lao|burmese|javanese|maori|creole|pidgin|spanglish|` +
			`(?:poln|tschech|slowak|slowen|ungar|rumän|kroat|bosn|alban|türk|vietnames|indones|schwed|norweg|dän|finn|isländ|estn|lett|litau|katalan|bask|walis|ir|gäl|armen|georg|usbek|tibet|kreol|bengal|bair|schwäb|jidd|nepales)isch\p{L}*|latein\p{L}*|\p{L}+d(?:eu|ü|i)tsch|\p{L}{3,}(?:ais|ois)|polac[oa]s?|turc[oa]s?|turc|suédois|sueco|svedese|catal[áa]n|poolse?|turkse?|zweedse?|deense?|noorse?|` + strings.Join(slices.Collect(maps.Values(tongueNamed)), "|") + `)`
		return regexp.MustCompile(`(?:^|[^\p{L}])(?:` + strings.Join([]string{
			`(?:in|into|auf|ins|en|em|al|para o|in het|naar het) (?:(?:good|proper|perfect|correct|fluent|plain|simple|easy|formal|informal|polite|natural|friendly|clear|both|either|full|british|american|swiss|austrian|brazilian|european|canadian|mexican|latin american|standard|gutem|einfachem|bon|buen|buon|bom|goed) )?` + names,
			`(?:only|just|nur|sólo|solo|solamente|uniquement|seulement|alleen|switch to|back to) ` + names,
			names + `,? (?:only|please|bitte|version|text|translation|answers?|repl(?:y|ies)|s['’]il|por favor|per favore|graag|for all|für alle)`,
			`translat\p{L}*|ueberset\p{L}*|überset\p{L}*|tradui\p{L}*|traduct\p{L}*|traducc\p{L}*|traduc[ei]\p{L}*|traduz\p{L}*|tradur\p{L}*|tradu[çc]\p{L}*|vertaa?l\p{L}*|locali[sz]\p{L}*`,
			`languages?|(?:bi|tri|multi)lingual|(?:mother|native|own) tongues?|dialects?|sprachen?|muttersprach\p{L}*|(?:zwei|drei|mehr)sprachig\p{L}*|dialekte?n?|mundart|langues?|(?:bi|tri|pluri|multi)lingues?|idiomas?|lenguas?|lingu[ae]|línguas?|taal|talen|(?:twee|drie|meer)talige?`,
		}, "|") + `)(?:$|[^\p{L}])`)
	}()
)

// otherTongue says of an answer that it's in another language than its thing, "" when nobody can be sure of that, or that will do.
func (r pileRule) otherTongue(p *pile, a pileAnswer) string {
	if a.tongue == "" {
		return ""
	}
	_, what := r.saidIn(p, a)
	is, one := r.tongueOf(p, a), firstOf(p.one, "thing")
	if is == "" || is == a.tongue || r.Tongue && p.spoken[is] || r.Stray && !p.stray[is] {
		return ""
	}
	why := "the request wants it in the " + one + "'s own language"
	if r.Stray {
		why = "nobody asked for " + is
	}
	return what + " is in " + is + ", and the " + one + " is in " + a.tongue + ": " + why
}

// saidIn is the text of an answer that such a rule is about, and what a model is told it's called.
func (r pileRule) saidIn(p *pile, a pileAnswer) (said, what string) {
	if len(p.fields) == 0 {
		return a.text, "it"
	}
	for _, f := range p.fields {
		if s := valueWords(a.fields[f.name]); r.Field == f.name || r.Field == "" && len(s) > len(said) {
			if said, what = s, `"`+f.name+`"`; r.Field != "" {
				break
			}
		}
	}
	return said, what
}

// unaskedLocked says of answers in a language that nobody asked for that they are, where nothing went back for it (ruleWatch.slip).
func (r *pileRun) unaskedLocked() string {
	var at []int
	in := map[string]bool{}
	for i := range r.p.things {
		a, ok := r.got[i]
		if !ok || slices.Contains(at, i) {
			continue
		}
		for _, u := range r.p.rules {
			if u.Stray && u.breaks(r.p, a) != "" && !r.watch.slip(u, a) {
				at = append(at, i)
				in[u.tongueOf(r.p, a)] = true
			}
		}
	}
	langs := strings.Join(slices.Sorted(maps.Keys(in)), " or ")
	switch len(at) {
	case 0:
		return ""
	case 1:
		return "The answer to " + r.p.one + " " + r.p.here(at[0]) + " is in " + langs + ", and nobody asked for that."
	}
	return fmt.Sprintf("The answers to %s %s are in %s, and nobody asked for that: %s.", fmtNum(len(at)), r.p.many, langs, r.p.which(at))
}

// tongueOf is the language of an answer that's held against its thing's, "" when one of the two isn't clear.
func (r pileRule) tongueOf(p *pile, a pileAnswer) string {
	if a.tongue == "" {
		return ""
	}
	said, _ := r.saidIn(p, a)
	return tongueIn(withoutQuotes(said, a.of), true)
}

// withoutQuotes is an answer without the lines that stand in its thing. A German one with the mail's own question above it would be in
// two languages, so in none.
func withoutQuotes(said, of string) string {
	of = alikeText(of)
	return strings.Join(slices.DeleteFunc(strings.Split(said, "\n"), func(l string) bool {
		l = strings.Trim(alikeText(l), `>#*_"' `)
		return len(strings.Fields(l)) > 2 && strings.Contains(of, l)
	}), "\n")
}

// writeIn parts what the model is to do from what's wrong. Told only that, it wrote the answer in the same language again, 6 times of
// 8, and with this in the right one, 66 times of 67 (Dec 30 2026). The person is told only what's wrong (onlyWhy).
const writeIn = ". Write it in "

// inTongue is a language as a model is told of it: "a language with Greek letters" is the mail's.
func (p *pile) inTongue(in string) string {
	if strings.Contains(in, " ") {
		return "the " + firstOf(p.one, "thing") + "'s language"
	}
	return in
}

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
