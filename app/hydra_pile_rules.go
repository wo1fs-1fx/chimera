package main

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// How the rules of a request are read and held against an answer (hydra_pile_read.go), where one can read them in two ways. A
// program sends an answer back when it's sure that it's wrong, and only then: a right one that comes back goes wrong as often as
// not, since a model gives in. Ten right lists of allergens lost all but the first, and texts of 110 words for "at least 100"
// were cut short (Dec 29 2026).

// ---------- how many words ----------

// Words before a number of words that say whether it's the most there may be, and what may follow it.
var (
	// notMoreRe is a "more than" that's forbidden: "no more than", "don't write more than", "it can't be longer than".
	notMoreRe = regexp.MustCompile(`(?:n't|\bnot?|\bnever|\bcannot|\bwithout|\bnicht|\bkeine?|\bnie)\b[^.;:]{0,25}(?:\bmore than|\blonger than|\bover|\babove|\bexceed(?:ing)?|\bpast|\bmehr als|\blänger als| über) ?$`)
	// notLessRe is a "less than" that is: then the number is the fewest.
	notLessRe = regexp.MustCompile(`(?:n't|\bnot?|\bnever|\bcannot|\bnicht|\bkeine?|\bnie)\b[^.;:]{0,25}(?:\bless than|\bfewer than|\bshorter than|\bunder|\bbelow|\bweniger als|\bkürzer als|\bunter) ?$`)
	leastRe   = regexp.MustCompile(`(?:\bat (?:the )?(?:very )?least|\bmin(?:\.|imum)?(?: length)?(?: of)?:?|≥|>=?|\bfrom|\bab|\bmore than|\blonger than|\bover|\babove|\babout|\baround|\broughly|\bapprox(?:imately|\.)?|\bsome|\bca\.?|\bcirca|~|≈|\b(?:average|mean|target) of|\baim (?:for|at)|\bmindestens|\bwenigstens|\bminimal|\betwa|\bungefähr|\brund|\bmehr als|(?:^| )über|\bzirka|\bau moins|\bplus de|\benviron|\bal menos|\bmás de|\bunas|\balmeno|\bpiù di) ?(?:the |de |of )?$`)
	mostRe    = regexp.MustCompile(`(?:\bat (?:the )?(?:very )?most|\bmax(?:\.|imum|imal)?(?: of)?:?|\bup to|\bless than|\bfewer than|\bshorter than|\bunder|\bbelow|\bwithin|\blimit(?:ed)?(?: of| to|:)?|\bhöchstens|\bmaximal|\bbis zu|\bweniger als|\bunter|\bau (?:plus|maximum)|\bmoins de|\bcomo máximo|\bmáximo|\bhasta|\bmenos de|\bal massimo|\bmeno di|<=?|≤|(?:^|[^\p{L}\p{N}])[0-9]+ ?(?:-|to|and|or|bis|und|oder|à|a|y|e)) ?(?:about |around |roughly |ca\.? ?|etwa |the |de )?$`)
	orMoreRe  = regexp.MustCompile(`^[- ]?\p{L}+(?: long)?,? (?:(?:or|and) (?:more|longer|so|above|up|over)\b|at (?:the )?least\b|(?:as (?:a|the) |at )?min(?:\.|imum)?\b|(?:oder|und) (?:mehr|länger)\b|mindestens\b)`)
	orLessRe  = regexp.MustCompile(`^[- ]?\p{L}+(?: long)?,? (?:at (?:the )?(?:very )?most\b|(?:as (?:a|the) |at )?max(?:\.|imum|imal)?\b|or (?:less|fewer|under|shorter)\b|tops\b|(?:and|but) no(?:t)? more\b|höchstens\b|oder weniger\b)`)
)

// nextsRe is what comes after "minimum" or "at most" when that's said of the next number: "minimum 100 words, maximum 180".
var nextsRe = regexp.MustCompile(`^(?: of|:)? ?\d`)

// saysWords says whether a text names that number of words as the most there may be, and whether it does so outright: "at most 80
// words" does, "80 words" by itself says it nearly. "At least 80 words" and "about 80 words" name no limit, nor do "80 mails".
func saysWords(plain string, n int) (limit, outright bool) {
	for _, at := range wordLimitRe.FindAllStringSubmatchIndex(plain, -1) {
		if said := plain[at[2]:at[3]]; said != strconv.Itoa(n) && (said == "" || said != numberSaid(n)) {
			continue
		}
		before, after := plain[max(0, at[2]-60):at[2]], plain[at[3]:]
		follows := func(re *regexp.Regexp) bool {
			to := re.FindStringIndex(after)
			return to != nil && !nextsRe.MatchString(after[to[1]:])
		}
		switch {
		case notLessRe.MatchString(before) || follows(orMoreRe):
		case notMoreRe.MatchString(before) || mostRe.MatchString(before) || follows(orLessRe):
			return true, true
		case leastRe.MatchString(before):
		default:
			limit = true
		}
	}
	return limit, false
}

// tooMany is whether a text of n words breaks a rule on their number. Nobody counts a longer one to the word, but nine of "at most
// eight" are seen at once; where the request says no more than "80 words", a quarter more is still what it asked for.
func (r pileRule) tooMany(n int) bool {
	if r.nearly {
		return n > r.Most+max(1, r.Most/4)
	}
	return n > r.Most+r.Most/20
}

// ---------- one of several values ----------

var severalOfRe = regexp.MustCompile(`(?i)\s*(?:[,;/+&|\n]|<br\s*/?>)\s*(?:(?:and|or|und|oder|et|y) )?|\s+(?:and|und|et|y)\s+`)

var (
	// manyRe is what a field is called that holds several values, or none: "allergens", "tags", "Themen". A status or a class is one.
	manyRe = regexp.MustCompile(`(?i)(?:[^siu]s|ie[ns]|en|ene)$`)
	noneRe = regexp.MustCompile(`^(?:no|none(?: of (?:them|these|those|the above))?|nothing|n/?a|-+|keine?r?|nichts|aucune?|ningun[oa]?|nessun[oa]?|geen)$`)
)

// orNone is whether none of the values may be right as well: plain rice has no allergens. A decision has to be one of them.
func (r pileRule) orNone() bool { return manyRe.MatchString(r.Field) }

// oneOf is whether a value is one of those the request allows, or several of them: "gluten, milk", ["gluten", "milk"].
func (r pileRule) oneOf(v json.RawMessage, said string) bool {
	one := func(s string) bool {
		return slices.ContainsFunc(r.OneOf, func(v string) bool { return alikeText(v) == alikeText(s) })
	}
	if one(said) || r.orNone() && noneRe.MatchString(strings.TrimSuffix(strings.TrimSuffix(alikeText(said), "."), " "+alikeText(r.Field))) {
		return true
	}
	several := severalOfRe.Split(strings.TrimSpace(said), -1)
	var list []json.RawMessage
	if json.Unmarshal(v, &list) == nil { // none of them is an answer as well
		several = nil
		for _, e := range list {
			several = append(several, valueWords(e))
		}
	} else if len(several) < 2 {
		return false
	}
	return !slices.ContainsFunc(several, func(s string) bool { return !one(s) })
}

// ---------- numbers and amounts ----------

var (
	// commaCentsRe is a number with a comma before its cents, as most of Europe writes it: 12,50 or 1.240,50. In 1,240 it parts the
	// thousands.
	commaCentsRe = regexp.MustCompile(`^[-+]?(?:\d+(?:\.\d{3})*,\d{1,2}|0,\d+)$`)
	// manyDotsNumRe is one whose thousands can only be parted by dots: 1.240.000.
	manyDotsNumRe = regexp.MustCompile(`^[-+]?\d{1,3}(?:\.\d{3}){2,}$`)
	oneDotRe      = regexp.MustCompile(`^[-+]?[1-9]\d{0,2}\.\d{3}$`)
	threeCommaRe  = regexp.MustCompile(`^[-+]?\d+(?:\.\d{3})*,\d{3,}$`)
	gapInNumberRe = regexp.MustCompile(`(\d)[ '’\x{00a0}\x{202f}](\d{3})`)
	moneyWordRe   = regexp.MustCompile(`(?i)^(?:eur|usd|gbp|chf|euros?|dollars?|pounds?|cad|aud|jpy|sek|nok|dkk|pln|kr\.?)\s*|\s*(?:eur|usd|gbp|chf|euros?|dollars?|pounds?|cad|aud|jpy|sek|nok|dkk|pln|kr\.?|%)$`)
	centsCommaRe  = regexp.MustCompile(`\d,\d{2}(?:[^\d]|$)`)
	centsPointRe  = regexp.MustCompile(`\d\.\d{2}(?:[^\d.]|$)`)
	// nullAskedRe finds that a request wants to tell a number that nobody knows from a 0.
	nullAskedRe = regexp.MustCompile(`(?i)\bnull\b`)
	zeroRe      = regexp.MustCompile(`(?:^|[^\d.,])0(?:$|[^\d.,]|[.,]\s)`)
)

// asNumber is a value as a number, where a model wrote one in words: "$1,240.50", "12,50 €", "1 240 EUR". Nothing at all is 0.
func asNumber(v json.RawMessage) (json.RawMessage, bool) {
	s := strings.TrimSpace(string(v))
	if s == "null" || s == `""` {
		return json.RawMessage("0"), true
	}
	if json.Unmarshal(v, new(float64)) == nil {
		return v, true
	}
	var words string
	if json.Unmarshal(v, &words) != nil {
		return nil, false
	}
	words = strings.ReplaceAll(bareAmount(words), "−", "-")
	for next := gapInNumberRe.ReplaceAllString(words, "$1$2"); next != words; next = gapInNumberRe.ReplaceAllString(words, "$1$2") {
		words = next // 1 240 000
	}
	switch {
	case commaCentsRe.MatchString(words):
		words = strings.Replace(strings.ReplaceAll(words, ".", ""), ",", ".", 1)
	case manyDotsNumRe.MatchString(words):
		words = strings.ReplaceAll(words, ".", "")
	default:
		words = strings.ReplaceAll(words, ",", "")
	}
	if n, err := strconv.ParseFloat(words, 64); err == nil && !math.IsInf(n, 0) && !math.IsNaN(n) {
		return json.RawMessage(strconv.FormatFloat(n, 'f', -1, 64)), true
	}
	return nil, false
}

// bareAmount is an amount without its currency, "€", "EUR" or "Euro".
func bareAmount(s string) string {
	bare := func(s string) string {
		return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Sc, r) })
	}
	return bare(moneyWordRe.ReplaceAllString(bare(s), ""))
}

// asNumber is the same for a pile: where its amounts have commas before the cents, "1.240 €" is twelve hundred and forty, and a liter
// for "1,759 €" costs less than two.
func (p *pile) asNumber(v json.RawMessage) (json.RawMessage, bool) {
	var words string
	if p.commas && json.Unmarshal(v, &words) == nil {
		switch s := bareAmount(words); {
		case oneDotRe.MatchString(s):
			v, _ = json.Marshal(strings.Replace(s, ".", "", 1))
		case threeCommaRe.MatchString(s):
			v, _ = json.Marshal(strings.Replace(strings.ReplaceAll(s, ".", ""), ",", ".", 1))
		}
	}
	return asNumber(v)
}

// numberField is what a field for a number holds in the end. One that the request itself allows instead stays as it is: null, or
// "unknown" where it says so.
func (p *pile) numberField(f pileField, v json.RawMessage) (json.RawMessage, bool) {
	if s := strings.TrimSpace(string(v)); s == "null" || s == `""` {
		switch {
		case f.null:
			return json.RawMessage("null"), true
		case f.empty:
			return v, true
		}
	}
	if n, ok := p.asNumber(v); ok {
		return n, true
	}
	var words string
	if _ = json.Unmarshal(v, &words); words == "" || len(strings.Fields(words)) > 3 {
		return nil, false
	}
	if f.zero && noneRe.MatchString(alikeText(words)) { // "0 when none"
		return json.RawMessage("0"), true
	}
	return v, slices.ContainsFunc(p.said, func(s saying) bool {
		return containsWord(alikeText(s.words), alikeText(words)) && (containsWord(s.about, alikeText(f.name)) || !s.named)
	})
}

// withCommas is whether the amounts of a request have a comma before their cents, and not a point.
func withCommas(text string) bool {
	return len(centsCommaRe.FindAllStringIndex(text, 200)) > len(centsPointRe.FindAllStringIndex(text, 200))
}

// ---------- what a text has to name ----------

// inFiguresRe is a date in figures. A text names it in words, "on March 14", and nobody could say that it doesn't.
var inFiguresRe = regexp.MustCompile(`^\d{4}-\d{1,2}-\d{1,2}|^\d{1,2}[./]\d{1,2}[./](?:\d{2,4})?`)

// waysToName is the ways to name what a field holds, none when it holds nothing or something that a text would say in its own
// words: a date, or a whole phrase. An amount can go without its cents when it has none, and with a comma or a point in its
// thousands.
func waysToName(v json.RawMessage) []string {
	var x any
	if json.Unmarshal(v, &x) != nil {
		return nil
	}
	amounts := func(v string, x float64) []string {
		cents := strconv.FormatFloat(x, 'f', 2, 64)
		out := []string{v, cents, strconv.FormatFloat(x, 'f', -1, 64), withThousands(cents)}
		if whole, ok := strings.CutSuffix(cents, ".00"); ok {
			out = append(out, withThousands(whole))
		}
		for _, s := range slices.Clone(out) { // 1.240,50 and 1 240,50
			other := commasForPoints.Replace(s)
			out = append(out, other, strings.ReplaceAll(other, ".", " "), strings.ReplaceAll(s, ",", " "))
		}
		return out
	}
	switch x := x.(type) {
	case string:
		s := alikeText(x)
		if s == "" || slices.Contains([]string{"none", "n/a", "na", "null", "-", "no", "unknown"}, s) || inFiguresRe.MatchString(s) || len(strings.Fields(s)) > 4 {
			return nil
		}
		if n, ok := asNumber(v); ok && strings.ContainsAny(s, "0123456789") {
			var f float64
			if _ = json.Unmarshal(n, &f); f <= 0 {
				return nil
			}
			return amounts(strings.TrimSpace(x), f)
		}
		return []string{strings.TrimSpace(x)}
	case float64:
		if x <= 0 {
			return nil
		}
		return amounts(strings.TrimSpace(string(v)), x)
	}
	return nil
}

var commasForPoints = strings.NewReplacer(",", ".", ".", ",")

// ---------- fields that may be missing ----------

// mayMissRe finds that a request lets an answer go without a field.
var mayMissRe = regexp.MustCompile(`(?i)\bleave (?:it|them|that|this|those|the (?:field|key|line)|(?:a |any )?fields?)(?: \w+)? ?out\b|\bleave out (?:the |a |any )?(?:fields?|keys?|what)|\bomit\b|\boptional(?:ly)?\b|\bskip (?:it|the (?:field|key)|(?:a |any )?fields?)\b|\bonly (?:if|when) (?:there|it|known|given|they)|\b(?:weglassen|weggelassen|lass(?:e|t|en)? (?:es|sie|das feld|die felder) weg)\b`)

var (
	// notSaidRe is what stands before words that forbid it: "never omit", "must not be empty".
	notSaidRe = regexp.MustCompile(`(?i)(?:n't|\bnot|\bnever|\bno|\bnicht|\bkeine?|\bnie)\b[^,;:]{0,20}$`)
	// lineAfterRe is what's empty or blank in a text and no field: "a blank line between them".
	lineAfterRe = regexp.MustCompile(`(?i)^ ?(?:lines?|rows?|spaces?|pages?|paragraphs?)\b`)
	// itRe speaks of the field that was named before: "Leave it out", "It's empty when".
	itRe = regexp.MustCompile(`(?i)^\W*(?:it|they|es|sie)\b|\b(?:leav(?:e|ing)|left|omit|skip|lass\w*)\b[^.\n]{0,8}\b(?:it|them|that|this|those|es|sie)\b`)
	// anyFieldRe is said of all fields: "Leave out what isn't known", "Use null where nobody says it", "Empty cells are fine".
	anyFieldRe = regexp.MustCompile(`(?i)""|\bnull\b|\b(?:fields?|keys?|values?|cells?|columns?|entries|feld(?:er)?|werte?|zellen?|spalten?)\b|\b(?:leav(?:e|ing)|left|omit|skip|lass\w*|bleib\w*)\b[^.\n]{0,20}\b(?:it|them|that|this|those|what|whatever|anything|unknown|missing|empty|blank|es|sie|leer)\b`)
)

// saying is a sentence of a request, and what of it says which field it's about: how its line begins, "- "order": …", or all of it but
// for where something goes, "name the amount in the reply only if there is one". named: it speaks of a field at all.
type saying struct {
	words, about string
	named        bool
}

var insideRe = regexp.MustCompile(`\b(?:in|into|inside|within|under|below|above|after|before|im) (?:the |your |its |their |each |every |any |an? |der |dem |die |das )?[\p{L}\p{N}_]+`)

func (p *pile) sayings(request string) (out []saying) {
	for _, line := range strings.Split(quotedKeyRe.ReplaceAllString(withoutObjects(request), "\n$0"), "\n") {
		lead := ""
		if m := fieldLineRe.FindStringSubmatch(strings.TrimSpace(line)); m != nil && p.namesField(alikeText(m[1])) {
			lead = alikeText(m[1])
		}
		for _, s := range webSentenceEnd.Split(line, -1) {
			if plain := alikeText(s); plain != "" {
				out = append(out, saying{s, firstOf(lead, insideRe.ReplaceAllString(plain, " ")), lead != "" || p.namesField(plain)})
			}
		}
	}
	return out
}

// takeSaid notes what the request, and for a field that may be empty what was said before it as well, says of the answers' fields.
func (p *pile) takeSaid() {
	p.said = p.sayings(p.asked)
	all := p.sayings(p.common)
	for k := range p.fields {
		f := &p.fields[k]
		f.missing, f.empty = p.saidOf(p.said, f.name, mayMissRe), p.saidOf(all, f.name, emptyAllowedRe)
		f.null, f.zero = p.saidOf(p.said, f.name, nullAskedRe), p.saidOf(p.said, f.name, zeroRe)
	}
}

// field is one of the answers' fields by its name.
func (p *pile) field(name string) (f pileField) {
	if k := slices.IndexFunc(p.fields, func(f pileField) bool { return f.name == name }); k >= 0 {
		f = p.fields[k]
	}
	return f
}

// namesField is whether some words, as alikeText has them, name one of the answers' fields.
func (p *pile) namesField(plain string) bool {
	return slices.ContainsFunc(p.fields, func(f pileField) bool { return containsWord(plain, alikeText(f.name)) })
}

// saidOf is whether a request says that of a field: in a sentence that names it, or in one that names none and speaks of the one
// before, or of all. "Money goes back only if they ask for it" speaks of none, nor does the "" that one field may hold allow it to the
// others: replies that were missing or empty stood in the result without a word (Dec 29 2026).
func (p *pile) saidOf(request []saying, field string, re *regexp.Regexp) bool {
	field, before := alikeText(field), ""
	for _, s := range request {
		for _, at := range re.FindAllStringIndex(s.words, 20) {
			if notSaidRe.MatchString(s.words[:at[0]]) || lineAfterRe.MatchString(s.words[at[1]:]) {
				continue
			}
			it := itRe.MatchString(s.words)
			if containsWord(s.about, field) || !s.named && (it && containsWord(before, field) || (!it || before == "") && anyFieldRe.MatchString(s.words)) {
				return true
			}
		}
		if before = ""; s.named {
			before = s.about
		}
	}
	return false
}

// withoutObjects is a request without its examples in JSON, which say nothing of what may be left out.
func withoutObjects(s string) string {
	for at := 0; ; {
		i := strings.IndexByte(s[at:], '{')
		if i < 0 {
			return s
		}
		at += i
		if end := braceEnd(s[at:]); end > 0 && quotedKeyRe.MatchString(s[at:at+end]) {
			s = s[:at] + s[at+end:]
		} else {
			at++
		}
	}
}

// ---------- what's wanted about all of them ----------

var (
	ofEachRe = regexp.MustCompile(`(?i)\b(?:each|every|jede[mnrs]?|chaque|cada|ogni|elke?)\b`)
	// onceRe is a wish for something that stands once in the result, at its end or as a list of its own: "at the end a table with each
	// mail's topic". Not "at the end of each reply", nor "in every reply a list" (inEachRe).
	onceRe    = regexp.MustCompile(`(?i)\bat the (?:very )?(?:end|top|bottom|beginning|start)\b|\b(?:am|zum) (?:ende|schluss|anfang)\b|(?:^| )(?:à la fin|au début|al final|al principio|alla fine)\b`)
	endOfRe   = regexp.MustCompile(`(?i)\b(?:end|top|bottom|beginning|start) of (?:each|every|(?:the |a )?(?:reply|answer|response|letter|text|e?-?mail|message|card|description))\b|\b(?:ende|anfang|schluss) (?:von )?jede[mnrs]\b|(?:fin|début|final|principio) de (?:chaque|cada)\b`)
	listedRe  = regexp.MustCompile(`(?i)\b(?:list|table|index|checklist|liste|tabelle|tableau|lista|tabla|tabella)\b`)
	inEachRe  = regexp.MustCompile(`(?i)(?:^| )(?:under|below|beneath|above|after|before|on|in|into|inside|within|unter|über|nach|vor|an|sous|dans|après|avant|en) (?:each|every|jede[mnrs]?|chaque|cada)\b|^\W*(?:each|every|jede[rs]?|chaque|cada) \p{L}+ (?:should|must|has|have|gets?|needs?|ends?|begins?|starts?|is|with|hat|bekommt|endet|beginnt|mit)\b`)
	overAllRe = regexp.MustCompile(`(?i)\b(?:totals?|sums?|counts?|how (?:many|much)|overview|summar\w*|rank\w*|average|mean|median|most|least|best|worst|compar\w*|intro\w*|conclusion|together|altogether|overall|in all|gesamt\w*|summe|insgesamt|überblick|zusammenfass\w*|vergleich\w*|durchschnitt\w*|einleitung|somme|résumé|moyenne|suma|resumen|media)\b`)
)

// aboutAll is what a model says is wanted about all things together, "" when that's a wish for each of them. "Under each reply's
// heading put the customer's number" was one for a small model, and somebody wrote all the headings a second time (Dec 29 2026).
// The parts have the request, so nothing is lost. "At the end a table with each mail's topic" is one for all of them: with nobody asked
// to write it, it was lost without a word. The person's own sentence counts as well, where a model has put it otherwise.
func (p *pile) aboutAll(also string) string {
	once := func(s string) bool { return onceRe.MatchString(s) && !endOfRe.MatchString(s) }
	switch {
	case !ofEachRe.MatchString(also) || overAllRe.MatchString(also) || once(also):
	case slices.ContainsFunc(p.said, func(s saying) bool { return once(s.words) && mostWordsIn(also, s.words) }):
	case inEachRe.MatchString(also) || !listedRe.MatchString(also):
		return ""
	}
	return also
}

// mostWordsIn is whether most of the longer words of some text stand in another.
func mostWordsIn(words, in string) bool {
	n, there := 0, 0
	for _, w := range strings.Fields(plainWords(words)) {
		if len(w) > 3 {
			n++
			if containsWord(plainWords(in), w) {
				there++
			}
		}
	}
	return 2*there > n
}

// ---------- columns with semicolons ----------

var semicolonsRe = regexp.MustCompile(`(?i)\bsemicolons?\b|\bsemikolons?\b|\bstrichpunkte?n?\b|(?:\bby|\bwith|\bmit|\bdurch|\bseparators?|\bdelimiters?|\btrennzeichen)[ :=]*["'“„«(\[]?;|;["'”“»)\]]? (?:as (?:the|a) |als |between |zwischen )`)

// csvMark is what stands between the columns of a CSV: a semicolon when the request says so, or names its columns with them.
func (p *pile) csvMark() string {
	for _, at := range semicolonsRe.FindAllStringIndex(p.common, 50) { // "no semicolons in the notes" isn't said of the columns
		if !notSaidRe.MatchString(p.common[max(0, at[0]-60):at[0]]) {
			return ";"
		}
	}
	if len(p.fields) > 1 {
		plain := strings.ReplaceAll(alikeText(p.common), " ", "")
		if strings.Contains(plain, strings.ReplaceAll(alikeText(p.fields[0].name)+";"+alikeText(p.fields[1].name), " ", "")) {
			return ";"
		}
	}
	return ","
}
