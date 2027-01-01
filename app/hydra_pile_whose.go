package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Whose mail it is (hydra_pile_read.go): the name that an answer greets by, and the number of the order that its mail gave. Of thirty replies
// to a shop's mails one went to another customer, "Bonjour Claire," to Amélie, and nine left out the number that the request wanted in each
// (Dec 31 2026), and no model had named a rule for either. Both stand in the request, so a program reads them there.
//
// It speaks up only when it's sure. The name greeted is another one's who wrote, and it stands neither in the answer's own mail nor in the
// request: a nickname stays, and so does one person whom all of the answers are for. And the number counts where the request says outright
// that each answer is to have it (numberWanted).

// ---------- who a thing is from ----------

var (
	// fromLabelRe is who a thing is from, as a mail program or a form has it: "From: Mia Berg <mia@…>", "Name: Mia Berg".
	fromLabelRe = regexp.MustCompile(`^[\s*_]*(?i:from|von|de|da|van|name|customer|kunde|kundin|client|cliente|sender|absender)[*_]{0,2}:[*_]{0,2}\s*(` + personName + `)`)
	// fromLastRe is that where it's signed: "…, can I get a new one? Mia".
	fromLastRe = regexp.MustCompile(`(?:[.!?…,;)]|\n)[\s–—-]*(` + personName + `)\s*$`)
	onlyNameRe = regexp.MustCompile(`^` + personName + `$`)
	// besideNames are words that go with a name, and noNames stand in the place of one: "Dear Valued Customer", "Hallo Team".
	besideNames = strings.Fields(`mr mrs ms miss mx dr prof professor herr herrn frau monsieur madame mademoiselle mme mlle señor señora señorita sr sra srta don doña signor signora signore sig senhor senhora meneer mevrouw
		hi hey hello dear hallo bonjour hola ciao good family familie famille familia famiglia von van der den de da di to an`)
	noNames = strings.Fields(`customer customers client clients cliente clienta clientes clienti kunde kunden kundin kundinnen klant klanten guest guests gast gäste gasten ospite ospiti friend friends freund freunde freundin ami amis amie
		amigo amigos amiga amico amici vriend sir madam everyone everybody all there team shop store support service folks
		from subject betreff objet sujet asunto oggetto onderwerp date datum name email mail phone order question frage note text message re fwd`)
)

// authorOf is who a text is from, "" where nobody can say.
func authorOf(text string) string {
	text = strings.TrimSpace(text)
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

// theirNames is the names of all those the things are from, and has each thing know who that is. What a thing is called counts only where all of that is a name: a point's whole
// line has other words with a capital in it, "Ich bin seit Jahren Kundin", and "Liebe Kundin," would have been somebody else. And one word is a
// name only where people have written the things: a poem about winter may begin with "Hello Autumn," though autumn has one as well.
func (p *pile) theirNames() map[string]bool {
	out, written := map[string]bool{}, p.written()
	for i, th := range p.things {
		who := authorOf(th.text)
		p.things[i].author = who
		if who == "" && onlyNameRe.MatchString(th.name) {
			who = th.name
		}
		if words := personWords(who); written || len(words) > 1 {
			for _, w := range words {
				out[w] = true
			}
		}
	}
	return out
}

// ---------- the name in the greeting ----------

// greetsRe is the line in which an answer greets somebody, with the name: "Bonjour Claire,", "Buenas tardes, Lucía, …", "Dear Mr. Weber:".
var greetsRe = regexp.MustCompile(`^[\s*_>"“¡]*(?i:hi|hey|hello|dear|good (?:morning|afternoon|evening|day)|hallo|guten (?:tag|morgen|abend)|moin|servus|liebe[rs]?|sehr geehrte[rs]?|` +
	`bonjour|bonsoir|salut|chère?|hola|buen(?:os|as)? (?:días?|tardes|noches)|estimad[oa]|querid[oa]|ciao|buongiorno|buonasera|salve|gentile|car[oa]|` +
	`olá|oi|bom dia|boa (?:tarde|noite)|prezad[oa]|beste|hoi|goede(?:morgen|middag|navond|ndag)|geachte),? (` + personName + `) ?(?:[,!:;–—-]|$)`)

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
				if who := authorOf(a.of); strings.Contains(who, " ") { // one word may be a note: "Email 4 (Urgent):"
					own = "; the name in this one is " + who
				}
				return fmt.Sprintf("it greets “%s”, a name from another %s%s", m[1], firstOf(p.one, "thing"), own)
			}
			break
		}
	}
	return ""
}

// ---------- the number of their order ----------

// numberKinds is what a number is called that a customer gives, a kind a line, in the languages people are likely to write in.
var numberKinds = []string{
	`orders?|bestell(?:ung(?:en)?|-?nummer|-?nr\.?)|auftrag(?:s-?nummer|s-?nr\.?)?|commandes?|pedidos?|orden|ordine|encomendas?|bestel(?:ling|nummer)?|ordernummer`,
	`bookings?|reservations?|(?:buchung|reservierung)(?:s-?nummer|s-?nr\.?)?|réservations?|reservas?|prenotazione|reservering(?:snummer)?|boeking(?:snummer)?`,
	`tickets?|ticket-?(?:nummer|nr)|cases?|vorgang(?:s-?nummer|s-?nr\.?)?|dossiers?`,
	`invoices?|rechnung(?:s-?nummer|s-?nr\.?)?|factures?|facturas?|fattura|faturas?|factuur(?:nummer)?`,
}

var (
	// numberAskedRe is a wish for such a number: a verb, nothing but small words, and what it's called. The verbs in the second group are said of
	// other places as well, "add the order number to the table".
	numberAskedRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}'’])((?:includes?|including|mentions?|repeats?|quotes?|cites?|states?|names?|references?|refers? to|contains?|(add|give|use|put|write|have|has)|nenne|nennt|nennen|erwähne|erwähnt|erwähnen|wiederhole|` +
		`mentionne[rz]?|indique[rz]?|incluez|inclus|inclure|cite[rz]|rappelle[rz]?|inclu(?:ye|ya|yan|ir)|mencion(?:a|e|ar)|indicar?|cita|repite|inclu(?:di|dete|dere)|menziona(?:re)?|indicare|citare|riporta(?:re)?|vermeld|noem|herhaal|inclua)` +
		`(?: (?:dabei|auch|immer|stets|toujours|siempre|sempre|altijd|always|also|the|their|his|her|its|any|all|each|every|customer['’]s|die|der|das|ihre|seine|jeweilige|le|la|les|leur|sa|son|el|los|su|sus|il|loro|lo|het|hun|de|o|a|os|seu|sua)){0,4} (?:[ld]['’])?)` +
		`((?:order|booking|reservation|ticket|case|invoice|reference|confirmation) (?:numbers?|no\.|ids?|codes?)|(?:bestell|auftrags|buchungs|reservierungs|ticket|vorgangs|rechnungs)-?(?:nummern?|nr\.?)|` +
		`num[ée]ros? de (?:leur |la |sa )?(?:commande|réservation|facture|ticket|dossier)|n[úu]meros? (?:de|do|da) (?:su |la |seu |sua )?(?:pedido|orden|reserva|factura|ticket|encomenda|fatura)|` +
		`numer[oi] (?:d['’]|dell['’]|di |del |della )(?:loro )?(?:ordine|prenotazione|fattura|ticket)|(?:bestel|order|ticket|factuur|reserverings|boekings)nummers?)(?:[^\p{L}]|$)`)
	// clauseAtRe is where a clause begins, and beforeVerbRe all that may stand in it before the verb: "please make sure to", "in every answer",
	// "each reply should" or "make sure every reply". In "customers who include" and "the emails mention" it's no wish.
	clauseAtRe   = regexp.MustCompile(`[.,;:()–—!?]|\s(?:and|und|et|y|e|en)\s`)
	beforeVerbRe = regexp.MustCompile(`(?i)^\W*(?:(?:in|dans|en|em) (?:each|every|all|the|your|our|jeder|allen|deiner|den|chaque|cada|ogni|elk) (?:` + repliesWords + `)\W*)?(?:(?:also|then|please|always|do|make sure to|be sure to|remember to|bitte|immer|auch|dann|stets|toujours|aussi|puis|siempre|también|por favor|sempre|anche|altijd|ook|dan|também)\W*)*$` +
		`|^\W*(?:each|every|all|the|your|our|any)(?: of)?(?: the| your)? (?:` + repliesWords + `) (?:should|shall|must|ha(?:s|ve) to|needs? to)(?: also| always)?\W*$` +
		`|^\W*(?:please )?(?:(?:make sure|ensure|see to it)(?: that)? (?:each|every|all|the|your)(?: of)?(?: the| your)? (?:` + repliesWords + `)|(?:each|every)(?: of)?(?: the| your)? (?:repl(?:y|ies)|answers?|responses?))(?: also| always)?\W*$`)
	// behindNumber is the words that may follow in the clause, "in every answer whenever they gave one". Any other may narrow the wish down or turn
	// it round: "on the parcel", "only for returns", "if it's broken", "nicht".
	behindNumber = strings.Fields(`in into to at of from for each every all the your their its his her an a one any there whenever when if where they it he she is are was has have had customer customers s give gives gave given mention mentions mentioned
		name named provide provided available known present too also again clearly once top beginning start end email e mail im am jeder jede jedem jeden allen den die der das dem wenn falls sofern eine einer sie er es ist sind wurde angegeben genannt vorhanden
		bekannt steht nennt nennen hat haben gibt auch immer dabei kunde kunden an dans chaque la le les vos ta votre si quand il elle ils l ont donné indiqué mentionné fourni est client clients aussi toujours en cada las los el tu su cuando lo dan da dio dieron
		dado indicado mencionan hay tienen tiene cliente clientes también siempre nella ogni se quando hanno ha dato presente anche sempre elk elke het de je als ze hij staat gegeven genoemd klant ook altijd na nas sua derem deram houver tiver`)
	repliesRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` + repliesWords + `)(?:[^\p{L}]|$)`)
	// ofRepliesRe is a sentence about the answers, also by "if they gave one". toldRe how somebody says what's to be done, beside asksRe and wishBeginsRe.
	ofRepliesRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` + repliesWords + `|always|whenever|(?:if|when|where) (?:(?:they|one|it|he|she|there|the customer) (?:\p{L}+ )?)?(?:gave|gives?|given|mention\w*|named?|provided|available|is|has|have)|(?:wenn|falls|sofern) [^.,;!?]{0,30}(?:angegeben|genannt|vorhanden)|respond\w*|immer|antworte\w*|beantwort\w*|toujours|répond\w*|siempre|contesta\w*|sempre|rispond\w*|altijd|beantwoord\w*)(?:[^\p{L}]|$)`)
	toldRe      = regexp.MustCompile(`(?i)^\W*(?:offer|ask|apologi[sz]e|thank|greet|address|suggest|mention|include|limit|halte|bleib|unterschreib|rispond|contesta|beantwoord|antwoord)`)
	// labelRe is a heading over wishes for all of them: "Our rules: …", "For each reply:". "Returns: …" is one for some.
	labelRe = regexp.MustCompile(`(?i)^\W*(?:(?:the|our|my|your|some|for|all|each|every|also|please|do|rules?|polic(?:y|ies)|guidelines?|instructions?|notes?|important|style|tone|format|` +
		repliesWords + `|für|jede|unsere|regeln|wichtig|pour|chaque|règles|para|cada|reglas|per|ogni|regole|voor|elke|regels|regras)\W+)*$`)
	// pointMarkRe is what stands before a point of a list.
	pointMarkRe = regexp.MustCompile(`^\s*(?:[-*•·▪◦‣–—+]|\(?\d{1,2}[.)])\s+`)
	// deniesRe is a word that forbids something or narrows it down, which may hold for what comes after a comma as well.
	deniesRe = regexp.MustCompile(`(?i)n['’]t(?:[^\p{L}]|$)|(?:^|[^\p{L}])(?:not?|never|nor|none|without|avoid|cannot|only|nicht|nie|niemals|kein\p{L}*|ohne|nur|ne|pas|jamais|sans|nunca|sin|solo|sólo|non|mai|senza|niet|nooit|geen|zonder|alleen|não|sem|só)(?:[^\p{L}]|$)`)
	// theyDoRe is what customers are to do, or what somebody does already.
	theyDoRe = regexp.MustCompile(`(?i)\b(?:ask|tell|have|remind|want|need|let) (?:them|him|her|customers?|the customers?|people)\b|\byour (?:order|booking|ticket|invoice)|\b(?:that|as|since|because) (?:they|he|she|customers?|people|you|we|our)\b|\bhow to\b|(?:^|[,;:] ?|\band )(?:our )?(?:they|customers?|people|he|she|we)\b`)
	// plainlyRe is what only sounds like one of those: "don't forget to", "in no more than three sentences", "so that they know".
	plainlyRe = regexp.MustCompile(`(?i)\b(?:(?:don['’]t|do not|never) forget to|(?:no|not) (?:more|longer) than|(so) that)\b`)
	wordsRe   = regexp.MustCompile(`[\p{L}\p{N}]+`)
)

// repliesWords are what an answer is called.
const repliesWords = `repl(?:y|ies)|answers?|responses?|(?:e-?)?mails?|messages?|letters?|antwort(?:en)?|nachricht(?:en)?|réponses?|respuestas?|correos?|rispost[ae]|respostas?|antwoord(?:en)?|bericht(?:en)?`

// numberWanted is what a request calls the number that it wants in each answer: "order number", "" when it doesn't say so outright. Each
// sentence is read with what it stands under: a point below "Don't:" or "Returns:" is no wish for all.
func numberWanted(request string) string {
	section, head := "", ""
	for k, line := range strings.Split(saidWords(request), "\n") {
		words := strings.TrimSpace(pointMarkRe.ReplaceAllString(line, ""))
		if strings.HasPrefix(words, "#") {
			if head = ""; k > 0 { // else it's what the whole message is called
				section = strings.Trim(words, "#*_: ") + ": "
			}
			continue
		}
		under := section
		if words != strings.TrimSpace(line) {
			under += head
		}
		label, _, is := strings.Cut(words, ": ") // "Returns: free within 30 days. Include …"
		for i, s := range webSentenceEnd.Split(words, -1) {
			if i > 0 && is && len(strings.Fields(label)) < 6 {
				s = label + ": " + s
			}
			if n := numberAsked(under + s); n != "" {
				return n
			}
		}
		if words != "" && words == strings.TrimSpace(line) {
			if head = ""; endsLike(words) != '.' {
				head = strings.Trim(words, "*_: ") + ": "
			}
		}
	}
	return ""
}

// numberAsked is that in a sentence. Its clause has to be understood whole, and what stands before it to be wishes as well: every right answer
// would go back for one that was misread. "Don't promise refunds, mention order numbers or …" wants the opposite, and "If it's broken,
// include …" holds for some only.
func numberAsked(s string) string {
	s = plainlyRe.ReplaceAllString(s, "$1")
	m := numberAskedRe.FindStringSubmatchIndex(s)
	if m == nil || !ofRepliesRe.MatchString(s) || theyDoRe.MatchString(s) {
		return ""
	}
	wish := func(c string) bool {
		return asksRe.MatchString(c) || wishBeginsRe.MatchString(c) || toldRe.MatchString(c)
	}
	before, joined, lead := "", false, s[:m[2]]
	if all := clauseAtRe.FindAllStringIndex(lead, -1); len(all) > 0 {
		at := all[len(all)-1]
		before, joined, lead = lead[:at[0]], lead[at[0]] == ' ' || lead[at[0]] == ';', lead[at[1]:]
	}
	if !beforeVerbRe.MatchString(lead) {
		return ""
	}
	before = strings.TrimSpace(before)
	if deniesRe.MatchString(before) && !(joined && strings.HasSuffix(before, ",")) { // "No emojis, and include …": what it forbids is over there
		return ""
	}
	for _, c := range strings.FieldsFunc(before, func(r rune) bool { return strings.ContainsRune(".,;:–—", r) }) {
		if !wish(c) && !labelRe.MatchString(c+" ") && !beforeVerbRe.MatchString(c) {
			return ""
		}
	}
	// What follows it goes on with small words, to its end or to where the next wish begins.
	told, at := m[4] < 0 || repliesRe.MatchString(lead), m[7]
	for _, w := range wordsRe.FindAllStringIndex(s[m[7]:], -1) {
		gap, word, rest := s[at:m[7]+w[0]], strings.ToLower(s[m[7]+w[0]:m[7]+w[1]]), s[m[7]+w[0]:]
		if end := strings.IndexAny(rest, ",;:()!?"); end >= 0 {
			rest = rest[:end]
		}
		if slices.Contains([]string{"and", "und", "et", "y", "so", "damit"}, word) || strings.ContainsAny(gap, ",;:()–—") && wish(rest) && !deniesRe.MatchString(rest) {
			break
		}
		if !slices.Contains(behindNumber, word) && !repliesRe.MatchString(word) {
			return ""
		}
		told, at = told || repliesRe.MatchString(word), m[7]+w[1]
	}
	if !told {
		return ""
	}
	return s[m[6]:m[7]]
}

var (
	// givenRes is a number behind a word for its kind, "order no. SB-4102" or "Bestellung Nr. 4711", a pattern for each of numberKinds and one for
	// all. elsewhereRes is what stands before one that's another: "invoice #8841", "Artikel 5510", "Mail #101".
	givenRes, elsewhereRes = func() (given, elsewhere []*regexp.Regexp) {
		const things = `tracking|items?|articles?|artikel\p{L}*|art[íi]culo|articolo|products?|produkt\p{L}*|producto|prodotto|model\p{L}*|mod[èe]le?|parts?|sku|serial|room|zimmer|pages?|version|coupon|codes?|código|codice|phone|tel|` + repliesWords
		for k := range len(numberKinds) + 1 {
			its, others := strings.Join(numberKinds, "|"), things
			if k < len(numberKinds) {
				its, others = numberKinds[k], strings.Join(slices.Delete(slices.Clone(numberKinds), k, k+1), "|")+"|"+things
			}
			given = append(given, regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:`+its+`)[ :(-]{0,3}(?:(?:no|nr|num|number|nummer|num[ée]ro|n[úu]mero|id)\b\.?|n\.? ?[°º]|n\.)?(?: (?:is|was|ist|war|lautet|est|es|è|é))?[ :#]{0,3}(`+
				`(?:\p{L}{1,5}[-/]?)?\d{4,}(?:[-/]\d+)*|\p{L}{1,5}[-/]\d{3,}(?:[-/]\d+)*)\b`))
			elsewhere = append(elsewhere, regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:`+others+`)[ .:(-]{0,3}(?:(?:no|nr|number|nummer|id)\b\.?)?[ .:(-]{0,3}$`))
		}
		return given, elsewhere
	}()
	hashRe      = regexp.MustCompile(`#\s?((?:\p{L}{1,5}[-/]?)?\d{3,}(?:[-/]\d+)*)\b`)
	codeAloneRe = regexp.MustCompile(`\b([A-Z]{1,5}-\d{3,}(?:-\d+)*)\b`) // may be a product's as well
	// ordersRe is somebody who orders so many: "We'd like to order 1500 of them".
	ordersRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:to|i|we|you|they|please|je|ik)\s*$`)
)

// givenNumber is a number that a text gives. sure: it stands behind a # or a word for its kind.
type givenNumber struct {
	at   int
	code string
	sure bool
}

// made is how it's made: "sb-" for SB-4102, "" for 4711.
func (g givenNumber) made() string { return strings.ToLower(digitsRe.ReplaceAllString(g.code, "")) }

// numbersGiven is the numbers in a text that may be of a kind, in their order.
func numbersGiven(text string, kind int) (out []givenNumber) {
	for _, x := range []struct {
		re, not *regexp.Regexp // not: what may not stand before it
		sure    bool
	}{{givenRes[kind], ordersRe, true}, {hashRe, elsewhereRes[kind], true}, {codeAloneRe, elsewhereRes[kind], false}} {
		for _, m := range x.re.FindAllStringSubmatchIndex(text, -1) {
			code := text[m[2]:m[3]]
			if !x.not.MatchString(text[max(0, m[0]-40):m[0]]) && !inFiguresRe.MatchString(code) && !slices.ContainsFunc(out, func(g givenNumber) bool { return g.at == m[2] }) {
				out = append(out, givenNumber{m[2], code, x.sure})
			}
		}
	}
	slices.SortFunc(out, func(a, b givenNumber) int { return a.at - b.at })
	return out
}

// sureRules are the rules that a program reads out of a request by itself, and the number in each thing: no model has to think of them.
func (p *pile) sureRules() []pileRule { return append(p.tongueRules(), p.numberRules()...) }

// numberRules is that an answer names the number its thing gives, where the request wants that in each. Of the codes in a mail the order's is
// the one that's made like those most of the mails have, as long as one of them is surely one: "RB-200" is a product's.
func (p *pile) numberRules() []pileRule {
	called := numberWanted(p.asked)
	if p.made || called == "" {
		return nil
	}
	kind := len(numberKinds) // a "reference number" may be any
	for k, words := range numberKinds {
		if regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` + words + `)(?:[^\p{L}]|$)`).MatchString(called) {
			kind = k
		}
	}
	often, known := map[string]int{}, map[string]bool{}
	for _, th := range p.things {
		its := map[string]bool{}
		for _, g := range numbersGiven(th.text, kind) {
			its[g.made()], known[g.made()] = true, known[g.made()] || g.sure
		}
		for made := range its {
			often[made]++
		}
	}
	most := ""
	for _, made := range slices.Sorted(maps.Keys(often)) {
		if known[made] && (!known[most] || often[made] > often[most]) {
			most = made
		}
	}
	if !known[most] || often[most] < 2 {
		return nil
	}
	p.numbers.kind, p.numbers.made = kind, most
	return []pileRule{{Number: called}}
}

// withoutNumber says that an answer doesn't name the number that its thing gives, whichever where it gives several. SB4102 and 4102 will do.
func (p *pile) withoutNumber(called string, a pileAnswer) string {
	its := slices.DeleteFunc(numbersGiven(a.of, p.numbers.kind), func(g givenNumber) bool { return g.made() != p.numbers.made })
	if len(its) == 0 || slices.ContainsFunc(its, func(g givenNumber) bool {
		digits := slices.DeleteFunc(digitsRe.FindAllString(g.code, -1), func(d string) bool { return len(d) < 3 })
		return strings.Contains(a.text, digits[len(digits)-1])
	}) {
		return ""
	}
	return fmt.Sprintf("it doesn't name the %s, %s", called, its[0].code)
}

// ---------- answers under titles ----------

// titledFor is which of the things a title is about, -1 when nobody can say. A number counts for more than a name: "Email 28 (Claire Dubois)" is
// the 28th, whoever wrote that. The word before it has to be the list's own, or the thing's own name has to stand there as well, "3. Mia Berg". A
// title without a number goes by a name that only one of them has.
func (p *pile) titledFor(title string) int {
	m, at, one := pileNumberRe.FindStringSubmatch(title), -1, alikeText(p.one)
	for i, th := range p.things {
		named := containsWord(alikeText(title), alikeText(th.author))
		switch {
		case m == nil && named && at >= 0:
			return -1
		case m == nil && named:
			at = i
		case m != nil && m[5] == p.label(i) && th.under == "" && (named || p.called && strings.HasSuffix(" "+alikeText(m[4]), " "+one)):
			return i
		}
	}
	return at
}

// answersIn is the answers of a text in which each stands under a title that says whose it is.
func (p *pile) answersIn(text string) map[int]pileAnswer {
	got, at := map[int]pileAnswer{}, -1
	eachLine(text, func(line string) string {
		if t := titlesIn(line); len(t) == 1 {
			if its := p.titledFor(t[0].words); its >= 0 {
				at = its
				return line
			}
		}
		if at >= 0 {
			th := p.things[at]
			got[at] = pileAnswer{text: got[at].text + line + "\n", of: th.text, tongue: th.tongue}
		}
		return line
	})
	return got
}
