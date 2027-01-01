package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Whose mail it is (hydra_pile_read.go): the name that an answer greets by, and the number of the order that its mail gave. Of thirty replies
// to a shop's mails one went to another customer, "Bonjour Sophie," to Amélie, and nine left out the number that the request wanted in each
// (Dec 31 2026), and no model had named a rule for either. Both stand in the request, so a program reads them there.
//
// It speaks up only when it's sure. The name greeted is another one's who wrote, and it stands neither in the answer's own mail nor in the
// request: a nickname stays, and so does one person whom all of the answers are for. Where nobody is answered there are no names at all
// (theirNames). And the number counts where the request says outright that each answer is to have it, and nothing above that forbids it
// (numberWanted): a check that's wrong sends right answers back, and the person gets what they didn't want.

// ---------- who a thing is from ----------

var (
	// fromLabelRe is who a thing is from, as a mail program or a form has it: "From: Mia Berg <mia@…>", "Name: Mia Berg".
	fromLabelRe = regexp.MustCompile(`^[\s*_]*(?i:from|von|de|da|van|name|customer|kunde|kundin|client|cliente|sender|absender)[*_]{0,2}:[*_]{0,2}\s*(` + personName + `)`)
	// fromLastRe is that where it's signed: "…, can I get a new one? Mia".
	fromLastRe = regexp.MustCompile(`(?:[.!?…,;)]|\n)[\s–—-]*(` + personName + `)\s*$`)
	onlyNameRe = regexp.MustCompile(`^(` + personName + `)$`)
	// besideNames are words that go with a name, and noNames stand in the place of one: "Dear Valued Customer", "Hallo Team", "Dear Parents".
	besideNames = strings.Fields(`mr mrs ms miss mx dr prof professor herr herrn frau monsieur madame mademoiselle mme mlle señor señora señorita sr sra srta don doña signor signora signore sig senhor senhora meneer mevrouw
		hi hey hello dear hallo bonjour hola ciao good family familie famille familia famiglia von van der den de da di to an`)
	noNames = strings.Fields(`customer customers client clients cliente clienta clientes clienti kunde kunden kundin kundinnen klant klanten guest guests gast gäste gasten ospite ospiti friend friends freund freunde freundin ami amis amie
		amigo amigos amiga amico amici vriend sir madam everyone everybody all there team shop store support service folks
		parent parents mother father mom dad resident residents tenant tenants neighbor neighbors neighbour neighbours reader readers member members subscriber subscribers patient patients student students pupil pupils teacher teachers
		user users visitor visitors driver drivers colleague colleagues donor donors applicant applicants manager managers staff eltern nachbar nachbarn nachbarin leser leserin leserinnen mitglied mitglieder mieter mieterin patientin patienten
		voisin voisine voisins lecteur lectrice lecteurs membre membres locataire vecino vecina vecinos lector lectora lectores miembro miembros padres inquilino inquilina genitori vicino vicina vicini lettore lettrice lettori membro membri
		from subject betreff objet sujet asunto oggetto onderwerp date datum name email mail phone order question frage note text message re fwd`)
	// answersRe is a request to answer somebody, and not to write about something.
	answersRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:answer(?:s|ed|ing)?|repl(?:y|ies|ied|ying)|respond\p{L}*|responses?|(?:write|get) back|antwort\p{L}*|beantwort\p{L}*|répon[ds]\p{L}*|respuestas?|contest(?:a\p{L}*|e|en)|rispond\p{L}*|rispost[ae]|respostas?|antwoord\p{L}*|beantwoord\p{L}*)(?:[^\p{L}]|$)`)
	// notToThemRe is a request whose answers go to others than who wrote the things: the same letter once more, or one of them passed on.
	notToThemRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:forward|correct|proofread|translate|rewrite|rephrase|polish|edit) (?:each|every|all|these|those|them)|(?:leite|korrigiere?|übersetze?|überarbeite) (?:jede[nrs]?|diese|alle|die|sie)|(?:corrige|traduis|réécris|transfère) (?:chaque|ces|tous|toutes|les)|` +
		`(?:corrige|traduce|reescribe|reenvía) (?:cada|estos|estas|todos|todas|los|las)|(?:correggi|traduci|riscrivi|inoltra) (?:ogni|questi|queste|tutti|tutte|i|le)|(?:corrigeer|vertaal|herschrijf) (?:elke?|deze|alle|de)|(?:corrija|traduza|reescreva|encaminhe) (?:cada|estes|estas|todos|todas|os|as))(?:[^\p{L}]|$)`)
)

// authorOf is who a text is from, "" where nobody can say. sure: it says so where it begins. What stands at its end, or alone above it, may be a
// town or what it's about as well.
func authorOf(text string) (who string, sure bool) {
	text = strings.TrimSpace(text)
	lines := strings.Split(text, "\n")
	if m := pileNumberRe.FindStringSubmatch(lines[0]); m != nil {
		lines[0] = strings.TrimLeft(m[7], "-–—: ")
	}
	is := func(re *regexp.Regexp, in string) bool {
		m := re.FindStringSubmatch(in)
		if m == nil || len(personWords(strings.Join(m[1:], ""))) == 0 {
			return false
		}
		who = strings.Join(m[1:], "")
		return true
	}
	for _, l := range lines[:min(len(lines), 6)] { // "Mail 3", and below it "From: Mia Berg"
		if is(fromLabelRe, l) {
			return who, true
		}
	}
	if is(fromFirstRe, lines[0]) {
		return who, true
	}
	for k := len(lines) - 1; k > 0; k-- { // "Best regards,", and the name right below it, whatever else stands there
		if w := strings.Fields(plainWords(lines[k-1])); len(w) > 0 && len(w) < 5 && closings[w[0]] && is(onlyNameRe, strings.TrimSpace(lines[k])) {
			return who, false
		}
	}
	if is(fromLastRe, text) || len(lines) > 1 && is(onlyNameRe, strings.TrimSpace(lines[0])) {
		return who, false
	}
	return "", false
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

// theirNames has each thing know who it's from, and says whether anybody's names are known. What a thing is called counts only where all of that
// is a name: a point's whole line has other words with a capital in it, "Ich bin seit Jahren Kundin", and "Liebe Kundin," would have been
// somebody else. And one word is a name only where people have written the things: a poem about winter may begin with "Hello Autumn," though
// autumn has one as well.
//
// And all of it only where somebody is answered (answersRe) or has at least written something, and not where the letters go to others (notToThemRe).
// The topics of eight letters home are nobody's names: with "Parents Evening" among them "Dear Parents," was somebody else in the other seven, and
// so was "Dear Hiring Manager," where one of ten jobs was that of a marketing manager.
func (p *pile) theirNames() (any bool) {
	speak, written := 0, p.written()
	for _, th := range p.things {
		if speaksRe.MatchString(th.text) {
			speak++
		}
	}
	replies := (2*speak >= len(p.things) || answersRe.MatchString(p.asked)) && !notToThemRe.MatchString(p.asked)
	for i := range p.things {
		th := &p.things[i]
		who, _ := authorOf(th.text)
		if th.author = who; who == "" && onlyNameRe.MatchString(th.name) {
			who = th.name
		}
		if words := personWords(who); replies && (written || len(words) > 1) {
			th.names, any = words, any || len(words) > 0
		}
	}
	return any
}

// ---------- the name in the greeting ----------

const greetingWords = `^[\s*_>"“¡]*(?i:hi|hey|hello|dear|good (?:morning|afternoon|evening|day)|hallo|guten (?:tag|morgen|abend)|moin|servus|liebe[rs]?|sehr geehrte[rs]?|` +
	`bonjour|bonsoir|salut|chère?|hola|buen(?:os|as)? (?:días?|tardes|noches)|estimad[oa]|querid[oa]|ciao|buongiorno|buonasera|salve|gentile|car[oa]|` +
	`olá|oi|bom dia|boa (?:tarde|noite)|prezad[oa]|beste|hoi|goede(?:morgen|middag|navond|ndag)|geachte)`

var (
	// greetsRe is the line in which an answer greets somebody, with the name: "Bonjour Sophie,", "Buenas tardes, Lucía, …", "Dear Mr. Weber:".
	greetsRe = regexp.MustCompile(greetingWords + `,? (` + personName + `) ?(?:[,!:;–—-]|$)`)
	// hailsRe is any, also "Hi there," and "Bonjour,".
	hailsRe = regexp.MustCompile(greetingWords + `(?:[^\p{L}]|$)`)
)

// wrongName says that an answer greets somebody else whom a thing is from: by a name, or several that are all that one's, and which stand neither
// in its own thing nor in the request, where all of them may be written to one person. "" when that isn't sure.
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
			names := slices.DeleteFunc(personWords(m[1]), func(w string) bool {
				return containsWord(plainerWords(a.of), w) || containsWord(plainerWords(p.common+" "+p.notes), w)
			})
			if len(names) == 0 || !slices.ContainsFunc(p.things, func(o pileThing) bool { // "Hiring Manager" is none of them, though one is a marketing manager
				return !slices.ContainsFunc(names, func(w string) bool { return !slices.Contains(o.names, w) })
			}) {
				break
			}
			who, sure := authorOf(a.of)
			if strings.ContainsFunc(strings.Join(personWords(who), ""), func(r rune) bool { return r > unicode.MaxASCII }) {
				break // Анна may well be greeted as Anna
			}
			own := ""
			if sure && strings.Contains(who, " ") { // one word may be a note: "Email 4 (Urgent):"
				own = "; the name in this one is " + who
			}
			return fmt.Sprintf("it greets “%s”, a name from another %s%s", m[1], firstOf(p.one, "thing"), own)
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

const ticketKind = 2 // the third of them: that's what a help desk counts itself, and needn't say so

var (
	// numberAskedRe is a wish for such a number: a verb, nothing but small words, and what it's called. The verbs in the second group are said of
	// other places as well, "add the order number to the table".
	numberAskedRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}'’])((?:includes?|including|mentions?|repeats?|quotes?|cites?|states?|names?|references?|refers? to|contains?|(add|give|use|put|write|have|has)|nenne|nennt|nennen|erwähne|erwähnt|erwähnen|wiederhole|` +
		`mentionne[rz]?|indique[rz]?|incluez|inclus|inclure|cite[rz]|rappelle[rz]?|inclu(?:ye|ya|yan|ir)|mencion(?:a|e|ar)|indicar?|cita|repite|inclu(?:di|dete|dere)|menziona(?:re)?|indicare|citare|riporta(?:re)?|vermeld|noem|herhaal|inclua)` +
		`(?: (?:dabei|auch|immer|stets|toujours|siempre|sempre|altijd|always|also|the|their|his|her|its|any|all|each|every|customer['’]s|(?:first )?names? and|die|der|das|ihre|seine|jeweilige|le|la|les|leur|sa|son|el|los|su|sus|il|loro|lo|het|hun|de|o|a|os|seu|sua)){0,5} (?:[ld]['’])?)` +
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
	// labelRe is a heading over wishes for all of them: "Our rules: …", "For each reply:", "Here's what matters:". "Returns: …" is one for some.
	labelRe = regexp.MustCompile(`(?i)^\W*(?:(?:the|our|my|your|some|for|all|each|every|also|please|do|rules?|polic(?:y|ies)|guidelines?|instructions?|notes?|important|style|tone|format|here|s|are|is|what|i|need|want|like|matters|task|always|` +
		repliesWords + `|für|jede|unsere|regeln|wichtig|pour|chaque|règles|para|cada|reglas|per|ogni|regole|voor|elke|regels|regras)\W+)*$`)
	// pointMarkRe is what stands before a point of a list.
	pointMarkRe = regexp.MustCompile(`^\s*(?:[-*•·▪◦‣–—+]|\(?(?:\d{1,2}|[a-h])[.)])\s+`)
	// deniesRe is a word that forbids something or narrows it down, which may hold for what comes after a comma as well.
	deniesRe = regexp.MustCompile(`(?i)n['’]t(?:[^\p{L}]|$)|(?:^|[^\p{L}])(?:not?|never|nor|none|without|avoid|cannot|only|nicht|nie|niemals|kein\p{L}*|ohne|nur|ne|pas|jamais|sans|nunca|sin|solo|sólo|non|mai|senza|niet|nooit|geen|zonder|alleen|não|sem|só)(?:[^\p{L}]|$)`)
	// forbidsRe is that in a heading, "Don't:", "Things to avoid", or what else forbids all below it.
	forbidsRe = regexp.MustCompile(deniesRe.String() + `|(?i)(?:^|[^\p{L}])(?:don['’]?ts|stop|skip|no-?gos?|leave (?:\p{L}+ )?out|bad habits|forbidden|unwanted|verboten|vermeid\p{L}*|unerwünscht|interdit\p{L}*|évite\p{L}*|prohibido|evita\p{L}*|vietato|evitare|verboden|vermijd\p{L}*|proibido|evite\p{L}*)(?:[^\p{L}]|$)`)
	deniedRe  = regexp.MustCompile(`(?i)(?:n['’]t|not|never|no|avoid|stop|skip|nicht|nie|pas|no|non|niet|não)\W*$`)                                                                                                                                               // and nothing stands behind it: "Please don't"
	belowIsRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:any|none|all|do|doing|want|like|see)(?: of)? (?:this|these|those)|following|things?|folgende\p{L}*|das hier|suivant\p{L}*|ça|ceci|siguiente\p{L}*|esto|seguent\p{L}*|questo|volgende)(?:[^\p{L}]|$)`) // it speaks of what comes
	crossRe   = regexp.MustCompile(`[❌✗✘✖🚫⛔👎]|~~|^\[ ?\]`)                                                                                                                                                                                                        // a line that's crossed out
	quotedRe  = regexp.MustCompile(`"[^"\n]{15,}"|“[^”\n]{15,}”|„[^“”\n]{15,}[“”]|«[^»\n]{15,}»|‘[^’\n]{15,}’`)                                                                                                                                                   // somebody else's words, or what an answer ends with
	// theyDoRe is what customers are to do, or what somebody does already.
	theyDoRe = regexp.MustCompile(`(?i)\b(?:ask|tell|have|remind|want|need|let) (?:them|him|her|customers?|the customers?|people)\b|\byour (?:order|booking|ticket|invoice)|\b(?:that|as|since|because) (?:they|he|she|customers?|people|you|we|our)\b|\bhow to\b|(?:^|[,;:] ?|\band )(?:our )?(?:they|customers?|people|he|she|we)\b`)
	// plainlyRe is what only sounds like one of those: "don't forget to", "in no more than three sentences", "so that they know".
	plainlyRe = regexp.MustCompile(`(?i)\b(?:(?:don['’]t|do not|never) forget to|(?:no|not) (?:more|longer) than|(so) that)\b`)
	wordsRe   = regexp.MustCompile(`[\p{L}\p{N}]+`)
	// oneTextRe is one text for somebody else, "write a message to the warehouse", unless eachRe follows: "an email to each of them".
	oneTextRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:one|an?|another|me|eine?[nmrs]?|dem|une?|una?|uno|een|uma?)(?: \p{L}+){0,3} (?:messages?|(?:e-?)?mails?|letters?|notes?|summar(?:y|ies)|lists?|overview|tables?|files?|reports?|nachricht|liste|tabelle|übersicht|lettre|courriel|liste|résumé|tableau|correo|mensaje|carta|lista|tabla|resumen|messaggio|tabella|riassunto|bericht|lijst|tabel|mensagem|tabela)(?:[^\p{L}]|$)`)
	eachRe    = regexp.MustCompile(`(?i)^(?:[^\p{L}]*\p{L}+){0,2}[^\p{L}]*(?:each|every|all|jede\p{L}*|alle\p{L}*|chaque|cada|todos|todas|tous|toutes|ogni|tutti|elke?|alle)(?:[^\p{L}]|$)`)
	// endsWithRe is a text that the answers are to hold, "end each reply with: …", "Add this line to each: …".
	endsWithRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:with|end|close|closing|finish|bottom|below|under|lines?|sentences?|phrases?|footer|signature|add|append|unter|darunter|ende|satz|sätze|zeile|mit|fin|ligne|ajoute\p{L}*|avec|frase|línea|final|añade|pon|con|fine|riga|aggiungi|zin|regel|einde|voeg|met|fim|linha)(?:[^\p{L}]|$)`)
	// notInThemRe is that it goes somewhere else: into what they write to us, "in your email", or into a file's name. "In your reply" may be said to
	// whoever writes those.
	notInThemRe = regexp.MustCompile(`(?i)^ (?:(?:in|im|dans|en|nella|em) (?:(?:your|ihrer|eurer|votre|vos|tus?|sus?|tua|vostra|sua) )?(?:(?:e-?)?mails?|messages?|letters?|nachricht|courriels?|correos?|mensajes?|messaggio|mensagem)|(?:in|as|im) (?:the|its|their|each|every|den) (?:[\p{L}'’]+ )?namen?)(?:[^\p{L}]|$)`)
	// narrowsRe narrows a wish down behind its "and", or turns it round: "and the label for returns", "and the date, not in the replies".
	narrowsRe = regexp.MustCompile(deniesRe.String() + `|(?i)(?:^|[^\p{L}])(?:except|unless|if|for (?:returns?|refunds?|complaints?|exchanges?|those|the|some|any|anything|broken|damaged|late)|about|when (?:an?|the|some\p{L}*|they)|nowhere|otherwise|there|wenn|falls|bei|si|pour les|cuando|para l[oa]s|se|quando|per i|als|bij)(?:[^\p{L}]|$)`)
)

// repliesWords are what an answer is called.
const repliesWords = `repl(?:y|ies)|answers?|responses?|(?:e-?)?mails?|messages?|letters?|antwort(?:en)?|nachricht(?:en)?|réponses?|respuestas?|correos?|rispost[ae]|respostas?|antwoord(?:en)?|bericht(?:en)?`

// numberWanted is what a request calls the number that it wants in each answer: "order number", "" when it doesn't say so outright. Each
// sentence is read with what it stands under: a point below "Returns:" is no wish for all. And what stands below "Don't:" is read by nobody,
// with a mark before it or without one, a list in a list as well: seven right letters got the number that the person had forbidden (Jan 1 2027).
func numberWanted(request string) string {
	var heads []wishHead
	section, blank := "", false
	lines := strings.Split(saidWords(request), "\n")
	plus := slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "+ ") }) // then "- " is what they don't want
	for k, line := range lines {
		words := strings.TrimSpace(pointMarkRe.ReplaceAllString(line, ""))
		if words == "" {
			blank = true
			continue
		}
		if strings.HasPrefix(words, "#") {
			if section, heads = "", nil; k > 0 { // else it's what the whole message is called
				section = strings.Trim(words, "#*_: ") + ": "
			}
			continue
		}
		at := wishHead{words: strings.Trim(words, "*_:. ") + ": ", indent: wishIndent(line), marked: words != strings.TrimSpace(line), forbids: forbidsRe.MatchString(words)}
		is, below := at.heads(words), ""
		for i := k + 1; i < len(lines) && below == ""; i++ {
			below = strings.TrimRight(lines[i], " \t")
		}
		for len(heads) > 0 && !heads[len(heads)-1].holds(at, is, blank) {
			heads = heads[:len(heads)-1]
		}
		blank = false
		under, no := section, forbidsRe.MatchString(section) || crossRe.MatchString(words) || plus && strings.HasPrefix(strings.TrimSpace(line), "- ") // "❌ Mention the order number"
		for i := range heads {
			under, no = under+heads[i].words, no || heads[i].forbids
			heads[i].had, heads[i].pointed = true, heads[i].pointed || at.marked
		}
		if !no {
			if n := numberInLine(words, under); n != "" {
				return n
			}
		}
		if at.loose = !is && endsLike(words) == 0 && pointMarkRe.MatchString(below) && (!at.marked || wishIndent(below) > at.indent); is || at.loose { // "Returns", and points below it
			heads = append(heads, at)
		}
	}
	return ""
}

// wishHead is a line that says what those below it are for: "Don't:", "**Returns**", "What matters".
type wishHead struct {
	words           string
	indent          int
	marked, forbids bool
	loose           bool // it's one for the points right below it alone
	had, pointed    bool // something stands below it already, and that has marks
}

// heads is whether a line is one. What forbids something may be a wish by itself, "No emojis", or hold for what follows: "Please don't", "Things to
// avoid", "I don't want any of these."
func (h wishHead) heads(words string) bool {
	switch {
	case endsLike(words) == ':' || headsOthers(words):
		return true
	case !h.forbids || len(strings.Fields(words)) > 13:
		return false
	case endsLike(words) == '.':
		return belowIsRe.MatchString(words)
	}
	return deniedRe.MatchString(words) || !asksRe.MatchString(words) && !wishBeginsRe.MatchString(words) && !toldRe.MatchString(words)
}

// holds is whether a line stands under it. is: the line is a heading itself. blank: it stands after an empty line.
func (h wishHead) holds(line wishHead, is, blank bool) bool {
	switch {
	case line.indent != h.indent:
		return line.indent > h.indent && (line.marked || !h.loose)
	case line.marked && !h.marked: // its points
		return true
	case h.loose || is || h.marked && !line.marked && blank:
		return false
	case !blank:
		return !h.pointed || line.marked || h.forbids
	}
	return !h.had || h.forbids && !h.pointed && !isOrder(strings.TrimSuffix(line.words, ": ")) // "Don't:", and a paragraph for each
}

func wishIndent(line string) int {
	return len(strings.ReplaceAll(line[:len(line)-len(strings.TrimLeft(line, " \t"))], "\t", "    "))
}

// numberInLine is what a line calls the number that it wants, with what it stands under.
func numberInLine(words, under string) string {
	words = quotedRe.ReplaceAllString(words, "“…”")
	at, label := 0, ""
	for _, end := range append(webSentenceEnd.FindAllStringIndex(words, -1), []int{len(words), len(words)}) {
		s, asks := words[at:end[0]], strings.HasPrefix(words[end[0]:], "?") || strings.HasSuffix(words[:end[0]], "?")
		if at = end[1]; asks { // "Include the order number? No."
			continue
		}
		if n := numberAsked(under + label + s); n != "" {
			return n
		}
		if l, _, is := strings.Cut(s, ": "); is && len(strings.Fields(l)) < 6 { // "Returns: free within 30 days. Include …"
			label = l + ": "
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
		if said := before[strings.LastIndexAny(before, ".,;:")+1:]; s[at[0]] == ':' && endsWithRe.MatchString(said) { // "end each reply with: please include …"
			return ""
		}
	}
	if !beforeVerbRe.MatchString(lead) || notInThemRe.MatchString(s[m[7]:]) {
		return ""
	}
	before = strings.TrimSpace(before)
	if at := oneTextRe.FindStringIndex(before); at != nil && !eachRe.MatchString(before[at[1]:]) {
		return ""
	}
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
		if slices.Contains([]string{"and", "und", "et", "y", "e", "en", "so", "damit"}, word) || strings.ContainsAny(gap, ",;:()–—") && wish(rest) && !deniesRe.MatchString(rest) {
			if _, next, _ := strings.Cut(rest, " "); strings.HasPrefix(rest, word) && word != "so" && word != "damit" && !wish(next) && narrowsRe.MatchString(s[m[7]+w[1]:]) { // "… and the label for returns"
				return ""
			}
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
	hashRe = regexp.MustCompile(`#\s?((?:\p{L}{1,5}[-/]?)?\d{3,}(?:[-/]\d+)*)\b`)
	// ordersRe is somebody who orders so many: "We'd like to order 1500 of them".
	ordersRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:to|i|we|you|they|please|je|ik)\s*$`)
	// calledNumberRe is that it's called a number: "order no. 4711", "Bestellnummer 4711", "order #4711".
	calledNumberRe = regexp.MustCompile(`(?i)#|[°º]|n[uúù]m|(?:^|[^\p{L}])n[ro]?(?:[^\p{L}]|$)|nr|(?:^|[^\p{L}])id(?:[^\p{L}]|$)`)
)

// numbersGiven is the numbers in a text that are surely of a kind, in their order: behind a # or a word for it. "RB-200" by itself may be a
// product's, and digits alone may be how many somebody wants, a year or a shop's: "New order: 1200 flyers", "order 2019", "store #2041".
func numbersGiven(text string, kind int) []string {
	all, _ := numbersNamed(text, kind)
	return all
}

// numbersNamed is those, and which of them have the word for it, "order 4102": a # alone is before a help desk's own number as well.
func numbersNamed(text string, kind int) (out, named []string) {
	known := func(w string) bool { return w == "" || len(tongueWords[w]) > 0 || arrivedRe.MatchString(w) }
	at := map[int]string{}
	for k, re := range []*regexp.Regexp{givenRes[kind], hashRe} {
		not := []*regexp.Regexp{ordersRe, elsewhereRes[kind]}[k] // what may not stand before it
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			code, before, behind := text[m[2]:m[3]], text[max(0, m[0]-40):m[0]], text[m[3]:]
			apart, _ := utf8.DecodeRuneInString(text[m[0]:]) // "from you (order 4102)" is nobody who orders so many
			if not.MatchString(before) && (k == 1 || unicode.IsSpace(apart)) || inFiguresRe.MatchString(code) || muchRe.MatchString(strings.TrimLeft(behind, " ")) {
				continue
			}
			if strings.Trim(code, "0123456789") == "" {
				switch next, last := nextWordRe.FindStringSubmatch(behind), lastWordRe.FindStringSubmatch(before); {
				case k == 1 && last != nil && !known(strings.ToLower(last[1])):
					continue
				case k == 0 && !calledNumberRe.MatchString(text[m[0]:m[2]]) && (onlyYearRe.MatchString(code) || next != nil && (!known(strings.ToLower(next[1])) || ofThemRe.MatchString(behind))):
					continue
				}
			}
			if at[m[2]] = code; k == 0 {
				named = append(named, code)
			}
		}
	}
	for _, i := range slices.Sorted(maps.Keys(at)) {
		out = append(out, at[i])
	}
	return out, named
}

var (
	nextWordRe = regexp.MustCompile(`^ (\p{L}+)`)
	lastWordRe = regexp.MustCompile(`(\p{L}+) ?$`)
	ofThemRe   = regexp.MustCompile(`(?i)^ (?:of|von|de|di|van) `)
	arrivedRe  = regexp.MustCompile(`^(?:came|arrived|arrives|broke|never|says|shows|didn|doesn|hasn|isn|wasn|kam|kommt|fehlt|arrivée?)$`)
)

// madeLike is how a number is made, with how many digits: "sb-4" for SB-4102, "4" for 4711. A flat's #412 is none of an order's then.
func madeLike(code string) string {
	return strings.ToLower(digitsRe.ReplaceAllStringFunc(code, func(d string) string { return fmt.Sprint(len(d)) }))
}

// sureRules are the rules that a program reads out of a request by itself, and the number in each thing: no model has to think of them.
func (p *pile) sureRules() []pileRule { return append(p.tongueRules(), p.numberRules()...) }

// numberRules is that an answer names the number its thing gives, where the request wants that in each. Of the numbers in a mail the order's is
// the one that's made like those most of the mails call so.
//
// At least one of them has to call it so: a help desk puts its own number on each mail, "#48213 Where is my parcel?", "Subject: [#48213] Return".
// Taken for the order's that one sent every right answer back, and the customer was to get the wrong number (Jan 1 2027). And where most mails that
// name their order have both, "#4821" above "my order 4102", a # alone is the help desk's in all of them.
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
	often, named, both := map[string]int{}, map[string]int{}, map[string]int{} // how many give one that's made so, with the word for it, and one of each
	for _, th := range p.things {
		all, its := numbersNamed(th.text, kind)
		for made := range madeSo(its) {
			if named[made]++; slices.ContainsFunc(all, func(code string) bool { return madeLike(code) == made && !slices.Contains(its, code) }) {
				both[made]++
			}
		}
		for made := range madeSo(all) {
			often[made]++
		}
	}
	most := ""
	for _, made := range slices.Sorted(maps.Keys(often)) {
		if named[made] > named[most] || named[made] == named[most] && often[made] > often[most] {
			most = made
		}
	}
	marked := 2*both[most] <= named[most]
	if !marked {
		often = named
	}
	if often[most] < 2 || named[most] == 0 && kind != ticketKind {
		return nil
	}
	p.numbers.kind, p.numbers.made, p.numbers.marked = kind, most, marked
	return []pileRule{{Number: called}}
}

// madeSo is the ways in which some numbers are made.
func madeSo(codes []string) map[string]bool {
	out := map[string]bool{}
	for _, code := range codes {
		out[madeLike(code)] = true
	}
	return out
}

// withoutNumber says that an answer doesn't name the number that its thing gives, whichever where it gives several. SB4102 and 4102 will do.
func (p *pile) withoutNumber(called string, a pileAnswer) string {
	its, named := numbersNamed(a.of, p.numbers.kind)
	if !p.numbers.marked {
		its = named
	}
	its = slices.DeleteFunc(slices.Clone(its), func(code string) bool { return madeLike(code) != p.numbers.made })
	if len(its) == 0 || slices.ContainsFunc(its, func(code string) bool {
		digits := slices.DeleteFunc(digitsRe.FindAllString(code, -1), func(d string) bool { return len(d) < 3 })
		return strings.Contains(a.text, digits[len(digits)-1])
	}) {
		return ""
	}
	return fmt.Sprintf("it doesn't name the %s, %s", called, its[0])
}

// ---------- answers under titles ----------

// titledFor is which of the things a title is about, -1 when nobody can say. A number counts for more than a name: "Email 8 (Sophie Moreau)" is
// the 8th, whoever wrote that. The word before it has to be the list's own, or the thing's own name has to stand there as well, "3. Mia Berg". A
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

// answersIn is the answers of a text in which each stands under a title that says whose it is. What stands under another title behind it, like a
// list of what's left for the person to do, belongs to none of them. Nor has one an answer whose title heads several: "# Repair and refund".
func (p *pile) answersIn(text string) map[int]pileAnswer {
	got, at, level := map[int]pileAnswer{}, -1, 0
	eachLine(text, func(line string) string {
		if t := titlesIn(line); len(t) == 1 {
			if its := p.titledFor(t[0].words); its >= 0 {
				at, level = its, t[0].level
				return line
			} else if t[0].level <= level && t[0].level < boldTitles { // a bold line may be one of the letter's own
				at = -1
			}
		}
		if at >= 0 {
			th := p.things[at]
			got[at] = pileAnswer{text: got[at].text + line + "\n", of: th.text, tongue: th.tongue}
		}
		return line
	})
	maps.DeleteFunc(got, func(_ int, a pileAnswer) bool { return strings.TrimSpace(a.text) == "" })
	return got
}
