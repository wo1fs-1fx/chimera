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
	notMoreRe = regexp.MustCompile(`(?:n't|\bnot?|\bnever|\bcannot|\bwithout|\bnicht|\bkeine?|\bnie)\b[^.;:]{0,25}(?:\bmore than|\blonger than|\bover|\babove|\bexceed(?:ing)?|\bpast|\bmehr als|\blänger als|\büber) ?$`)
	// notLessRe is a "less than" that is: then the number is the fewest.
	notLessRe = regexp.MustCompile(`(?:n't|\bnot?|\bnever|\bcannot|\bnicht|\bkeine?|\bnie)\b[^.;:]{0,25}(?:\bless than|\bfewer than|\bshorter than|\bunder|\bbelow|\bweniger als|\bkürzer als|\bunter) ?$`)
	leastRe   = regexp.MustCompile(`(?:\bat (?:the )?(?:very )?least|\bmin(?:\.|imum)?(?: of)?:?|\bmore than|\blonger than|\bover|\babove|\babout|\baround|\broughly|\bapprox(?:imately|\.)?|\bsome|\bca\.?|\bcirca|~|≈|\b(?:average|mean|target) of|\baim (?:for|at)|\bmindestens|\bwenigstens|\bminimal|\betwa|\bungefähr|\brund|\bmehr als|\büber|\bzirka|\bau moins|\bplus de|\benviron|\bal menos|\bmás de|\bunas|\balmeno|\bpiù di) ?(?:the |de |of )?$`)
	mostRe    = regexp.MustCompile(`(?:\bat (?:the )?(?:very )?most|\bmax(?:\.|imum|imal)?(?: of)?:?|\bup to|\bless than|\bfewer than|\bshorter than|\bunder|\bbelow|\bwithin|\blimit(?:ed)?(?: of| to|:)?|\bhöchstens|\bmaximal|\bbis zu|\bweniger als|\bunter|\bau (?:plus|maximum)|\bmoins de|\bcomo máximo|\bmáximo|\bhasta|\bmenos de|\bal massimo|\bmeno di|<=?|≤|(?:^|[^\p{L}\p{N}])[0-9]+ ?(?:-|to|and|or|bis|und|oder|à|a|y|e)) ?(?:about |around |roughly |ca\.? ?|etwa |the |de )?$`)
	orMoreRe  = regexp.MustCompile(`^[- ]?\p{L}+,? (?:(?:or|and) (?:more|longer|so|above|up|over)\b|at (?:the )?least\b|(?:as (?:a|the) |at )?min(?:\.|imum)?\b|(?:oder|und) (?:mehr|länger)\b|mindestens\b)`)
	orLessRe  = regexp.MustCompile(`^[- ]?\p{L}+,? (?:at (?:the )?(?:very )?most\b|(?:as (?:a|the) |at )?max(?:\.|imum|imal)?\b|or (?:less|fewer|under|shorter)\b|tops\b|(?:and|but) no(?:t)? more\b|höchstens\b|oder weniger\b)`)
)

// saysWords says whether a text names that number of words as the most there may be, and whether it does so outright: "at most 80
// words" does, "80 words" by itself says it nearly. "At least 80 words" and "about 80 words" name no limit, nor do "80 mails".
func saysWords(plain string, n int) (limit, outright bool) {
	for _, at := range wordLimitRe.FindAllStringSubmatchIndex(plain, -1) {
		if said := plain[at[2]:at[3]]; said != strconv.Itoa(n) && (said == "" || said != numberSaid(n)) {
			continue
		}
		before, after := plain[max(0, at[2]-60):at[2]], plain[at[3]:]
		switch {
		case notLessRe.MatchString(before) || orMoreRe.MatchString(after):
		case notMoreRe.MatchString(before) || mostRe.MatchString(before) || orLessRe.MatchString(after):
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

// oneOf is whether a value is one of those the request allows, or several of them: "gluten, milk", ["gluten", "milk"].
func (r pileRule) oneOf(v json.RawMessage, said string) bool {
	one := func(s string) bool {
		return slices.ContainsFunc(r.OneOf, func(v string) bool { return alikeText(v) == alikeText(s) })
	}
	if one(said) {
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
	gapInNumberRe = regexp.MustCompile(`(\d)[ '’\x{00a0}\x{202f}](\d{3})`)
	moneyWordRe   = regexp.MustCompile(`(?i)^(?:eur|usd|gbp|chf|euros?|dollars?|pounds?|cad|aud|jpy|sek|nok|dkk|pln|kr\.?)\s*|\s*(?:eur|usd|gbp|chf|euros?|dollars?|pounds?|cad|aud|jpy|sek|nok|dkk|pln|kr\.?|%)$`)
	centsCommaRe  = regexp.MustCompile(`\d,\d{2}(?:[^\d]|$)`)
	centsPointRe  = regexp.MustCompile(`\d\.\d{2}(?:[^\d.]|$)`)
	// nullAskedRe finds that a request wants to tell a number that nobody knows from a 0.
	nullAskedRe = regexp.MustCompile(`(?i)\bnull\b`)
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
	bare := func(s string) string {
		return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Sc, r) })
	}
	words = strings.ReplaceAll(bare(moneyWordRe.ReplaceAllString(bare(words), "")), "−", "-")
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

// asNumber is the same for a pile: where its amounts have commas before the cents, "1.240 €" is twelve hundred and forty.
func (p *pile) asNumber(v json.RawMessage) (json.RawMessage, bool) {
	var words string
	if p.commas && json.Unmarshal(v, &words) == nil {
		if s := strings.TrimFunc(words, func(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Sc, r) }); oneDotRe.MatchString(s) {
			v, _ = json.Marshal(strings.Replace(s, ".", "", 1))
		}
	}
	return asNumber(v)
}

// numberField is what a field for a number holds in the end. One that the request itself allows instead stays as it is: null, or
// "unknown" where it says so.
func (p *pile) numberField(v json.RawMessage) (json.RawMessage, bool) {
	var words string
	if s := strings.TrimSpace(string(v)); s == "null" || s == `""` {
		switch {
		case nullAskedRe.MatchString(p.asked):
			return json.RawMessage("null"), true
		case emptyAllowedRe.MatchString(p.asked):
			return v, true
		}
	}
	if n, ok := p.asNumber(v); ok {
		return n, true
	}
	if json.Unmarshal(v, &words) == nil && len(strings.Fields(words)) < 4 && containsWord(alikeText(p.asked), alikeText(words)) {
		return v, true
	}
	return nil, false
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

// ---------- what's wanted about all of them ----------

var (
	ofEachRe  = regexp.MustCompile(`(?i)\b(?:each|every|jede[mnrs]?|chaque|cada|ogni|elke?)\b`)
	overAllRe = regexp.MustCompile(`(?i)\b(?:totals?|sums?|counts?|how (?:many|much)|overview|summar\w*|rank\w*|average|mean|median|most|least|best|worst|compar\w*|intro\w*|conclusion|together|altogether|overall|in all|gesamt\w*|summe|insgesamt|überblick|zusammenfass\w*|vergleich\w*|durchschnitt\w*|einleitung|somme|résumé|moyenne|suma|resumen|media)\b`)
)

// aboutAll is what a model says is wanted about all things together, "" when that's a wish for each of them. "Under each reply's
// heading put the customer's number" was one for a small model, and somebody wrote all the headings a second time (Dec 29 2026).
// The parts have the request, so nothing is lost.
func aboutAll(also string) string {
	if ofEachRe.MatchString(also) && !overAllRe.MatchString(also) {
		return ""
	}
	return also
}

// ---------- columns with semicolons ----------

var semicolonsRe = regexp.MustCompile(`(?i)\bsemicolons?\b|\bsemikolons?\b|\bstrichpunkte?n?\b|(?:\bby|\bwith|\bmit|\bdurch|\bseparators?|\bdelimiters?|\btrennzeichen)[ :=]*["'“„«(\[]?;`)

// csvMark is what stands between the columns of a CSV: a semicolon when the request says so, or names its columns with them.
func (p *pile) csvMark() string {
	if semicolonsRe.MatchString(p.common) {
		return ";"
	}
	if len(p.fields) > 1 {
		plain := strings.ReplaceAll(alikeText(p.common), " ", "")
		if strings.Contains(plain, strings.ReplaceAll(alikeText(p.fields[0].name)+";"+alikeText(p.fields[1].name), " ", "")) {
			return ";"
		}
	}
	return ","
}
