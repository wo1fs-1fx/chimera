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
		"English":    `the and you your is are was were have has had this that these with for not but can could will would what when how my we our it they them there from please thanks thank of to be been do does did i me if just still an or so which who why about because should don a any also some there as at by on in out up s no come`,
		"German":     `der die das und ist nicht ich sie wir ein eine einen einem einer mit für auf den dem des von zu zum zur es haben habe hat sind wird werden wurde kann können noch aber auch bei im am uns unser ihre ihr ihnen ihren bitte danke vielen dank schon nach seit wenn oder wie mein meine meinen gerne gern hallo guten mich mir dass sich als nur kein keine was diese dieser da du in um an er so also war will man wo`,
		"French":     `de en à son sa ses leur le la les des une un est et je vous nous ne pas que qui dans pour avec sur mon ma mes votre vos notre nos ce cette ces il elle ils sont mais du au aux été merci bonjour plus très j c d l qu n s ai avez avons peut puis être fait bien si ou où comme par a y se mis ci non me te cet leurs tout tous toute toutes chaque autre autres déjà sans sous entre après avant aussi dont lors afin ici peu soit sera serait doit tu toi ton on`,
		"Spanish":    `el la los las un una es y que de en no mi mis por para con se lo le su sus pero está están estoy hola gracias muy más al del puedo puede pueden ha he hay como cuando nos me qué si sí usted ustedes son fue tiene tengo este esta nuestro nuestra buenos días a o te e bien u has estos estas ese esa eso donde porque también solo sólo entre desde hasta sin sobre todo todos toda todas cada otro otra ya sea ser quiere quieres tu tus aquí ahora así nada algo tan hace hacer tener dos ni`,
		"Italian":    `il lo la gli le un una è e che di in non mi per con si del della dei delle sono ma ho ha hanno grazie ciao più anche come questo questa nostro nostra vostro vostra vi ci al alla nel nella buongiorno può posso stato essere se da ed io l su s a i o quando c ai ne te d dal dalla dai dalle nei nelle negli allo agli alle dello degli questi queste quello quella solo tutto tutti tutte ogni altro altra già dove perché senza dopo prima fare avere viene vengono tu`,
		"Portuguese": `o a os as um uma é e que de em não para com se do da dos das no na nos nas mas mais obrigado obrigada olá por seu sua está você vocês meu minha foi são ao pelo pela como quando muito tem ter já bom dia nosso nossa isso ou este esta à lo la los las s ele ela eles elas seus suas deste desta neste nesta também só até entre sobre sem cada outro outra ser há onde porque todos todas tudo aqui agora assim nada fazer sido esse essa pelos pelas tu`,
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
		case len(kinds) > 1 && 30*its >= len(words) && !(most && mine >= 4*its), its > 0 && most && len(words) < 12: // "Coq au vin de la maison, with rice"
			return ""
		}
	}
	return best
}

// wantsItsTongue is whether words want that. "All in the same language" is a wish for one, and "not in the language of the mail" for
// another.
func wantsItsTongue(s string) bool {
	return itsTongueRe.MatchString(noItsTongueRe.ReplaceAllString(alikeText(s), " "))
}

var noItsTongueRe = regexp.MustCompile(`(?:^|[^\p{L}])(?:(?:all|all of them|everything|everybody|alles?|alle in|tou[ts]|todos?|tutt[oi]) (?:in|dans|en|nella) (?:the |one |a |der |la |el |una? )?(?:same|single|one|gleichen|(?:der)?selben|même|mism[oa]|stessa) (?:language|sprache|langue|idioma|lengua|lingua)` +
	`|(?:not|never|nicht|nie|pas|instead of|statt|anstatt|non|não|niet) (?:just |only |always |more |nur |immer |mehr )?(?:in|dans|en|nella|no|na) (?:\p{L}+ ){0,3}(?:language|sprache|langue|idioma|lengua|lingua|língua|taal))`)

// ofPeople is whether that wish is about what people speak, and the things are notes on them: "a card for each guest in their own
// language". Where the things are mails it's what those are written in, "in the customer's language" as well.
func (p *pile) ofPeople() bool {
	return ofPeopleRe.MatchString(alikeText(p.asked)) && !p.written()
}

// written is whether the things are what people have written themselves.
func (p *pile) written() bool {
	own := 0
	for _, th := range p.things {
		if speaksRe.MatchString(th.text) {
			own++
		}
	}
	return writtenRe.MatchString(p.one) || 2*own >= len(p.things)
}

// speaksRe is whoever writes themselves: they say "I", or ask. A customer's complaint does, and "Luis, my cousin from Madrid" doesn't.
var speaksRe = regexp.MustCompile(`(?i)\?|(?:^|[^\p{L}])(?:i|we|ich|wir|je|j['’]\p{L}+|nous|quiero|quisiera|tengo|vorrei|quero|ik)(?:$|[^\p{L}])`)

var ofPeopleRe = regexp.MustCompile(`\bin (?:their|his|her|your) (?:own )?language\b|\bin (?:the |each |every )?\p{L}+['’]s (?:own )?language\b|\bin (?:ihrer|seiner|deren) (?:eigenen )?sprache\b|\bdans (?:leur|sa) langue\b|\ben su (?:propio )?idioma\b|\bnella (?:loro|sua) lingua\b|\bin (?:hun|zijn|haar) eigen taal\b`)

// writtenRe is what things are called that the people themselves have written.
var writtenRe = regexp.MustCompile(`(?i)mail|message|ticket|review|comment|letter|question|[ei]nquir|complaint|feedback|\b(?:post|text)s?\b|nachricht|bewertung|rezension|kommentar|\bbriefe?\b|frage|beschwerde|reklamation|avis|plainte|lettre|courriel|correo|mensaje|reseña|carta|pregunta|consulta|recension|messagg|domand|mensagem|avaliaç|pergunta|recensie|vraag`)

// tongueRules is that rule, where the request itself has it: for the text of an answer that it's said of, else for any of them. Each
// thing then knows its language. One that the request names besides will do as well: "but the French ones in English". Notes on people
// say nothing of what those people speak: there's none where they're all in one language, and else only for those that aren't in the
// person's own, which may be somebody's words.
func (p *pile) tongueRules() []pileRule {
	if p.made || !wantsItsTongue(p.asked) || !p.thingsTongues() {
		return nil
	}
	if p.ofPeople() {
		in, own := map[string]bool{}, askedTongues(p.asked)
		for _, th := range p.things {
			in[th.tongue] = true
		}
		if delete(in, ""); len(in) == 1 {
			return nil
		}
		for i := range p.things {
			if own[p.things[i].tongue] {
				p.things[i].tongue = ""
			}
		}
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
		if r.Field == "" { // "Answer each in the language of the mail", and the field is called reply
			for _, f := range p.fields {
				if replyFieldRe.MatchString(f.name) {
					r.Field = f.name
					break
				}
			}
		}
	}
	return []pileRule{r}
}

var replyFieldRe = regexp.MustCompile(`(?i)^(?:the_?)?(?:repl(?:y|ies)|answers?|responses?|antwort(?:en)?|réponses?|respuestas?|rispost[ae]|respostas?|antwoord(?:en)?)$`)

// thingsTongues has each thing know its language, and says whether any is clear.
func (p *pile) thingsTongues() (any bool) {
	for i := range p.things {
		p.things[i].tongue = thingTongue(p.things[i].text)
		any = any || p.things[i].tongue != ""
	}
	return any
}

// thingTongue is the language of a thing's own words. In a row or an object that's the longest text, whose other fields are somebody
// else's ("created_at", "in Bearbeitung"), and where another one is clearly in another language nobody can say: the customer's German
// question beside a colleague's note. A footer or an older mail below a mail may be longer than that and in another one, so the first
// line that says anything has to fit.
func thingTongue(text string) string {
	fields := textFields(text)
	if len(fields) > 0 {
		text = longestOf(fields)
	}
	is := tongueOf(text)
	if is == "" {
		return ""
	}
	for _, f := range fields {
		if in := tongueOf(f); in != "" && in != is {
			return ""
		}
	}
	for _, l := range strings.Split(text, "\n") {
		words, hits, most := tongueSplit(l), map[string]int{}, 0
		if len(words) < 3 { // "Hallo Lena,"
			continue
		}
		for _, w := range words {
			for _, t := range tongueWords[w] {
				hits[t]++
				most = max(most, hits[t])
			}
		}
		if most > hits[is] {
			return ""
		} else if most > 0 {
			break
		}
	}
	return is
}

// textFields is the texts of an object or a table's row, none for anything else.
func textFields(text string) (fields []string) {
	switch text = strings.TrimSpace(text); {
	case strings.HasPrefix(text, "{"):
		for _, m := range fieldTextRe.FindAllStringSubmatch(text, -1) {
			fields = append(fields, strings.NewReplacer(`\n`, "\n", `\"`, `"`).Replace(m[1]))
		}
	case !strings.Contains(text, "\n"):
		for _, mark := range []string{"|", "\t", ";"} {
			if strings.Count(text, mark) > 1 {
				return strings.Split(text, mark)
			}
		}
	}
	return fields
}

func longestOf(fields []string) (longest string) {
	for _, f := range fields {
		if len(f) > len(longest) {
			longest = f
		}
	}
	return longest
}

var fieldTextRe = regexp.MustCompile(`:\s*"((?:[^"\\]|\\.)*)"`)

// chatTongues is what holds in a chat where the request itself says nothing of a language. What was said before goes to every part as
// well, and with some German and French mails in it 17 of 120 answers to English ones were in those (Dec 30 2026). So an answer goes back
// that strays into a language which stands near it, in another of the things or earlier in the chat, and which neither its own thing
// nor the person has used. One that stands nowhere near may be meant, whatever words asked for it: a card for each guest in what they
// speak at home. That one goes back only where it's the odd one (ruleWatch.slip): two English mails signed "Luis" were answered in
// Spanish. And there's no such rule where the person has asked for a language or a translation, unless it was "in the language of the
// mail" since. Whoever spoke of it last is right: the request, their messages before it, their notes.
func (p *pile) chatTongues(before []SessionMessage, notes ChatNotes) {
	if p.made || p.form == pileCode || slices.ContainsFunc(p.rules, func(r pileRule) bool { return r.Tongue }) || wantsItsTongue(p.asked) && p.ofPeople() {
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
	for _, th := range p.things {
		near[th.tongue] = true
	}
	theirs := askedTongues(p.asked) // the languages they use
	for k, s := range said[1:] {
		l := firstSaid(s) // below it may stand mails that others have written, too few for a list
		if at := strings.IndexByte(l, ':'); k == len(said)-2 {
			maps.Copy(theirs, tonguesOf(s))
		} else if at > 0 && at < 80 { // "Answer this mail: Hallo, kann ich …"
			maps.Copy(theirs, askedTongues(l[:at]))
		} else if t := tongueOf(l); t != "" {
			theirs[t] = true
		}
	}
	if len(theirs) == 0 {
		return
	}
	for k, s := range said {
		if k <= since {
			maps.Copy(theirs, namedTongues(s))
		}
	}
	for t := range theirs {
		delete(near, t)
	}
	delete(near, "")
	p.near, p.theirs, p.rules = near, theirs, append(slices.Clone(p.rules), pileRule{Stray: true})
}

// firstSaid is the first line of a message that says anything, after a "Hallo!".
func firstSaid(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if n := len(tongueSplit(l)); n > 2 || n > 0 && strings.Contains(l, ":") {
			return l
		}
	}
	return ""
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

// askedTongues is the languages that a request is written in. A short one has few everyday words, so those count as well that requests
// are made of. It's more than one where that's even ("Responde a cada cliente"), and none where nothing is known: "Svara vänligt."
func askedTongues(s string) map[string]bool {
	if out := tonguesOf(s); len(out) > 0 {
		return out
	}
	hits, most := map[string]int{}, 0
	for _, w := range tongueSplit(s) {
		for tongue, words := range askingWords {
			if slices.Contains(words, w) || slices.Contains(tongueWords[w], tongue) {
				hits[tongue]++
				most = max(most, hits[tongue])
			}
		}
	}
	out := map[string]bool{}
	for tongue, n := range hits {
		if n == most {
			out[tongue] = true
		}
	}
	return out
}

var askingWords = func() map[string][]string {
	out := map[string][]string{}
	for tongue, words := range map[string]string{
		"English":    `each every these those them all here next same answer reply respond write rewrite shorten sort sum up summarize summarise short shorter one two three line lines sentence sentences word words per briefly friendly politely kindly customer customers now again more`,
		"German":     `jede jeden jeder jedes jedem diese dieser diesen alle hier nächsten nächste gleiche gleichen antworte beantworte beantworten schreibe schreib kürze sortiere fasse zusammen zusammenfassen kurz kürzer satz sätze sätzen zeile zeilen wort wörter pro je jeweils freundlich höflich nachricht nachrichten bewertung bewertungen kunde kunden text texte produkt produkte jetzt nochmal`,
		"French":     `chaque chacun chacune tous toutes voici suivants même mêmes réponds répondez répondre écris écrivez rédige rédigez raccourcis trie résume résumez résumer court courte phrase phrases ligne lignes mot mots brièvement poliment gentiment avis message messages texte textes produit produits client clients maintenant encore`,
		"Spanish":    `cada todos todas siguientes mismo misma responde contesta contestar responder escribe escribir acorta ordena resume resumir breve corta frase frases línea líneas palabra palabras brevemente amable amablemente correo correos reseña reseñas mensaje mensajes texto textos producto productos cliente clientes ahora`,
		"Italian":    `ogni ognuno ognuna ciascun ciascuna tutti tutte ecco seguenti stesso stessa rispondi rispondere scrivi scrivere accorcia ordina riassumi riassumere breve frase frasi riga righe parola parole brevemente gentilmente recensione recensioni messaggio messaggi testo testi prodotto prodotti cliente clienti adesso ora`,
		"Portuguese": `cada todos todas seguintes mesmo mesma responda responde responder escreva escrever encurte ordene resuma resumir breve curta frase frases linha linhas palavra palavras brevemente gentilmente avaliação avaliações mensagem mensagens texto textos produto produtos cliente clientes agora`,
		"Dutch":      `elke elk ieder iedere alle volgende zelfde beantwoord antwoord schrijf kort korte korter sorteer vat samen samenvatten zin zinnen regel regels woord woorden per vriendelijk beleefd bericht berichten recensie recensies tekst teksten product producten klant klanten nu`,
	} {
		out[tongue] = strings.Fields(words)
	}
	return out
}()

func tongueSplit(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
}

// asksTongue is whether words ask for a language: "in German", "German only", "into DE and FR", a translation, "in both languages".
// "In the language of the mail" is no more than what holds anyway, and "in simple language" isn't about one.
func asksTongue(s string) bool {
	said := meaningRe.ReplaceAllString(alikeText(s), " ")
	if !noItsTongueRe.MatchString(said) {
		said = itsTongueRe.ReplaceAllString(said, " ")
	}
	return tongueAskedRe.MatchString(styleTongueRe.ReplaceAllString(said, " ")) || tongueCodeRe.MatchString(s)
}

// meaningRe is a question what something means or how it's said, which is no wish for the answers of a pile.
var meaningRe = regexp.MustCompile(`(?:what does|what do|what is|what's|how do (?:you|i|we)|how would|was heißt|was heisst|was bedeutet|wie sagt man|wie heißt|que veut dire|que signifie|comment (?:dit-on|dire)|qué (?:significa|quiere decir)|cómo se dice|cosa significa|che significa|come si dice|o que significa|como se diz|wat betekent|hoe zeg je)[^?\n]{0,200}\??`)

// namedTongues is the languages that words name, whatever for: "I speak German and English". An answer in one of them may be wanted.
func namedTongues(s string) map[string]bool {
	out, plain := map[string]bool{}, alikeText(s)
	for tongue, names := range tongueNames {
		if names.MatchString(plain) {
			out[tongue] = true
		}
	}
	for code, tongue := range codeTongues {
		if containsWord(s, code) {
			out[tongue] = true
		}
	}
	return out
}

var codeTongues = map[string]string{"EN": "English", "DE": "German", "FR": "French", "ES": "Spanish", "IT": "Italian", "PT": "Portuguese", "NL": "Dutch"}

// tongueFieldRe is what an export says of a row's or an object's language: "lang": "de", or a cell with nothing but "de".
var tongueFieldRe = regexp.MustCompile(`(?i)(?:lang(?:uage)?|locale|sprache|langue|idioma|lingua|taal)"?\s*[:=]\s*"?(en|de|fr|es|it|pt|nl)\b|[|;\t]\s*(en|de|fr|es|it|pt|nl)\s*[|;\t]`)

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
	what, is, wrong := r.tongueOf(p, a)
	if !wrong {
		return ""
	}
	one := firstOf(p.one, "thing")
	why := "the request wants it in the " + one + "'s own language"
	if r.Stray {
		why = "nobody asked for " + is
	}
	return what + " is in " + is + ", and the " + one + " is in " + a.tongue + ": " + why
}

// speaksRight is whether an answer that was asked for once more is in a language that will do, in the place of one that isn't. "See above."
// and the mail's own question aren't it.
func (p *pile) speaksRight(now, was pileAnswer) bool {
	return p.strange(was) && !p.strange(now) && 2*len(now.text) >= len(was.text) && slices.ContainsFunc(p.rules, func(r pileRule) bool {
		_, is, _ := r.tongueOf(p, now)
		return is != ""
	})
}

// strange is whether an answer is in a language that won't do, by the request's own rule or since nobody uses it, whatever there may be
// for it (ruleWatch.slip).
func (p *pile) strange(a pileAnswer) bool {
	return slices.ContainsFunc(p.rules, func(r pileRule) bool { return (r.Tongue || r.Stray) && r.breaks(p, a) != "" })
}

// tongueOf is the language of an answer that's held against its thing's, "" when one of the two isn't clear, and whether it's a wrong
// one. Of an answer with several texts, like a reply and a note for the person, it's the first that has strayed; and where a request
// doesn't say which is to be in the thing's language, one that is will do. A language that the thing names is never wrong, and none is
// where it asks for one without a name: "Could you please answer in German?"
func (r pileRule) tongueOf(p *pile, a pileAnswer) (what, is string, wrong bool) {
	var names map[string]bool
	asks := false // "Please write to me in my own language"
	for _, t := range r.tonguesIn(p, a) {
		in := t[1]
		if in == a.tongue && r.Tongue {
			return t[0], in, false
		}
		if in != a.tongue && !wrong && (r.Tongue && !p.spoken[in] || r.Stray && !p.theirs[in]) {
			if names == nil {
				names = namedTongues(a.of)
				for _, m := range tongueFieldRe.FindAllStringSubmatch(a.of, -1) {
					names[codeTongues[strings.ToUpper(m[1]+m[2])]] = true
				}
				asks = len(names) == 0 && asksTongue(a.of)
			}
			if !names[in] && !asks {
				what, is, wrong = t[0], in, true
				continue
			}
		}
		if is == "" {
			what, is = t[0], in
		}
	}
	return what, is, wrong
}

// partTongue is the language near by that whole sentences of a text are in, ten words of it or more and a quarter of all, beside another
// one: 6 of 2,700 answers to English mails were half in German or French (Dec 30 2026). How the request wants them signed isn't it.
func (p *pile) partTongue(text, but string) string {
	text = numberNextRe.ReplaceAllString(text, "$1$2")
	for _, ends := range []*regexp.Regexp{tongueSentenceRe, tongueDashRe} {
		in, all := map[string]int{}, 0
		for _, s := range ends.Split(text, -1) {
			n := len(tongueSplit(s))
			all += n
			if t := tongueIn(s, true); t != but && p.near[t] && !strings.Contains(alikeText(p.asked), alikeText(s)) {
				in[t] += n
			}
		}
		for _, t := range slices.Sorted(maps.Keys(in)) {
			if in[t] >= 10 && 4*in[t] >= all {
				return t
			}
		}
	}
	return ""
}

var (
	numberNextRe     = regexp.MustCompile(`([.:])\s+(\d)`) // "Nr. 7"
	tongueSentenceRe = regexp.MustCompile(`[.!?;:]+\s+|\n+`)
	tongueDashRe     = regexp.MustCompile(`[.!?;:]+\s+|\n+|\s+[—–-]+\s+`)
)

// inPart stands before what a text is called when only a part of it is in a language: "a part of it is in German".
const inPart = "a part of "

// strayWords is how long an answer has to be for its language to be asked about: names for a menu and slogans may well be Italian.
const strayWords = 12

// tonguesIn is the texts of an answer that such a rule is about, each by what a model is told it's called, and with its language, as far
// as that and its thing's are clear.
func (r pileRule) tonguesIn(p *pile, a pileAnswer) (out [][2]string) {
	if a.tongue == "" {
		return nil
	}
	put := func(what, text string) {
		if text = withoutQuotes(text, a.of); r.Stray && len(tongueSplit(text)) < strayWords {
			return
		}
		if in := tongueIn(text, true); in != "" {
			out = append(out, [2]string{what, in})
		} else if in = p.partTongue(text, a.tongue); in != "" && r.Stray {
			out = append(out, [2]string{inPart + what, in})
		}
	}
	if len(p.fields) == 0 {
		put("it", a.text)
	}
	for _, f := range p.fields {
		if r.Field == f.name || r.Field == "" && (f.kind == "" || f.kind == "words") {
			put(`"`+f.name+`"`, valueWords(a.fields[f.name]))
		}
	}
	return out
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
			if what, is, wrong := u.tongueOf(r.p, a); u.Stray && wrong && r.p.near[is] && !strings.HasPrefix(what, inPart) && !r.watch.slip(r.p, i, u, a) && !r.watch.wanted(what, is) {
				at = append(at, i)
				in[is] = true
			}
		}
	}
	langs := strings.Join(slices.Sorted(maps.Keys(in)), " or ")
	switch len(at) {
	case 0:
		return ""
	case 1:
		return "The answer to " + r.p.one + " " + r.p.here(at[0]) + " is in " + langs + ", and the request doesn't mention that."
	}
	return fmt.Sprintf("The answers to %s %s are in %s, and the request doesn't mention that: %s.", fmtNum(len(at)), r.p.many, langs, r.p.which(at))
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

// writeIn is what the model is to do, behind what's wrong. Told only that, it wrote the answer in the same language again, 6 times of 8.
// With the language to write in it still did so 1 time of 10, and with the mail's own words as well never in 140 (Dec 30 2026). The
// person is told only what's wrong (onlyWhy).
func (p *pile) writeIn(i int, in string) string {
	th, said := p.things[i], writeInWords+in
	if strings.Contains(in, " ") { // "a language with Greek letters" is the mail's
		said = writeInWords + "the " + firstOf(p.one, "thing") + "'s language"
	}
	if in != th.tongue || th.ai {
		return said
	}
	text := firstOf(longestOf(textFields(th.text)), th.text)
	for _, own := range []string{th.own, p.label(i)} { // "4. Can I get …", "T-107: Guten Tag"
		text = strings.TrimPrefix(text, own)
	}
	return said + `, as the ` + firstOf(p.one, "thing") + ` is: "` + cutWords(strings.TrimLeft(text, " .:)-*\t"), 90) + `"`
}

const writeInWords = ". Write it in "

func onlyWhy(said string) string {
	if why, _, is := strings.Cut(said, writeInWords); is {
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
