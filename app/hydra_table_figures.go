package main

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// How a page writes its figures, and how they're read (hydra_table_cells.go holds a cell against them). The same marks say
// different things: 1.299 is a little more than one on an English page and thirteen hundred on a German one, 1,29,999 is
// how India writes 129,999, and 1'299.00 how Switzerland does. The million may stand behind a figure, behind the next one
// ("3 to 4 million") or in the heading over it ("Umsatz (Mrd. $)"), and "6 ft 8 in" is one measure, not two.
//
// So each page has a form: its own figures that can only be read one way prove it, and its language suggests one. Where two
// readings remain, both are kept, and the reader's answer has to say which. A figure nobody is sure of stays out: an empty
// cell is no harm, a wrong one is.

// tableForm is how a page writes its figures.
type tableForm struct {
	lang   string // "de"; "" when nobody can tell
	region string // "au", by its address or its language's tag: which dollars a bare $ means there
	mark   rune   // what stands before the decimals: '.' or ',', 0 when that can't be told
	sure   bool   // its own figures prove that, not only its language
}

var pointForm = tableForm{lang: "en", mark: '.', sure: true} // how Chimera itself writes them

// Languages that write 1.299,50 or 1 299,50. The others write 1,299.50.
var commaLangs = map[string]bool{"de": true, "fr": true, "es": true, "it": true, "pt": true, "nl": true, "sv": true, "da": true, "nb": true, "nn": true, "no": true, "fi": true, "pl": true, "cs": true, "sk": true, "hu": true, "ro": true, "bg": true, "ru": true, "uk": true,
	"be": true, "hr": true, "sr": true, "sl": true, "bs": true, "mk": true, "sq": true, "el": true, "tr": true, "lt": true, "lv": true, "et": true, "is": true, "ca": true, "eu": true, "gl": true, "id": true, "vi": true, "kk": true, "az": true, "ka": true, "hy": true, "af": true}

// And those in which a billion is a million millions.
var longBillion = map[string]bool{"de": true, "fr": true, "es": true, "it": true, "nl": true, "sv": true, "da": true, "nb": true, "nn": true, "no": true, "fi": true, "pl": true, "cs": true, "sk": true, "hu": true, "hr": true, "sr": true, "sl": true, "ca": true, "gl": true, "is": true}

// ---------- the form of a page ----------

// langWords tell a page's language when its tag doesn't, or says "en" because its maker never looked.
var langWords = map[string]string{
	"en": "the of and is was with for from that by", "de": "der die und das ist mit von für auf wurde", "fr": "le les des et est une dans pour avec sur", "es": "el los las una por con para del es fue", "it": "il di che della una sono con per nel è",
	"pt": "os da do uma para com não em foi são", "nl": "het een van en is met voor zijn op werd", "sv": "och att en är av på som för den med", "da": "og er af på til den med som har blev", "pl": "w z na jest się do oraz przez od roku"}

func formOfPage(tag, address string, lines []string) (f tableForm) {
	lang, region, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(tag, "_", "-")), "-")
	if f.lang = lang; len(region) == 2 {
		f.region = region
	}
	host := webHost(address)
	if end := host[strings.LastIndexByte(host, '.')+1:]; len(end) == 2 && !strings.Contains(" co io ai tv me to gg fm eu ", " "+end+" ") {
		f.region = end
	}
	n, all, m := map[string]int{}, 0, figureMarks{}
	for i, l := range lines[:min(len(lines), 1200)] {
		for _, w := range strings.Fields(strings.ToLower(map[bool]string{true: l}[i < 300])) {
			all++
			for lang, words := range langWords {
				if strings.Contains(" "+words+" ", " "+w+" ") {
					n[lang]++
				}
			}
		}
		if !strings.Contains(l, "°") && !strings.Contains(l, "http") { // places and addresses have points everywhere
			m.count(l)
		}
	}
	best := ""
	for lang, k := range n {
		if k > n[best] || k == n[best] && lang < best {
			best = lang
		}
	}
	if all > 60 && n[best] > 8 && n[best] > 2*n[f.lang] {
		f.lang = best
	}
	f.mark, f.sure = m.say(f.markOfLang())
	return f
}

// Spanish goes by the country: Mexico and those near it write 1,299.50.
const pointSpanish = " mx gt hn ni pa pe do pr sv us "

func (f tableForm) markOfLang() rune {
	switch {
	case f.lang == "es" && strings.Contains(pointSpanish, " "+f.region+" ") && f.region != "":
		return '.'
	case f.region == "ch" || f.region == "li" || f.region == "za": // several ways side by side
		return 0
	case commaLangs[f.lang]:
		return ','
	case f.lang != "":
		return '.'
	}
	return 0
}

// figureMarks counts a page's figures that can only be read one way. 1,299.00 and 1,330,000 prove a form; 9.5 may be the
// number of a version, on any page.
type figureMarks struct{ points, commas, weakPoints, weakCommas int }

func (m *figureMarks) count(s string) {
	for _, r := range runsIn(s) {
		if len(r.marks) == 0 || r.end < len(s) && s[r.end] == '.' && len(r.marks) == 1 && r.marks[0] == '.' { // "28.12." is a day
			continue
		}
		last, tail := r.marks[len(r.marks)-1], r.groups[len(r.groups)-1]
		if len(r.read(tableForm{})) != 1 || last != '.' && last != ',' {
			continue
		}
		same := !slices.ContainsFunc(r.marks, func(x rune) bool { return x != last })
		switch {
		case len(r.marks) > 1 && same && last == ',', len(r.marks) > 1 && !same && last == '.':
			m.points++
		case len(r.marks) > 1 && same, len(r.marks) > 1:
			m.commas++
		case len(tail) == 3: // 0.125, 1500.250
		case last == '.':
			m.weakPoints++
		default:
			m.weakCommas++
		}
	}
}

// say is the mark before the decimals, and whether that's proven. mark is what the page's language says, 0 for nothing.
func (m figureMarks) say(mark rune) (rune, bool) {
	with, against, weakWith, weakAgainst := m.points, m.commas, m.weakPoints, m.weakCommas
	if mark == ',' || mark == 0 && (m.commas > m.points || m.commas == m.points && m.weakCommas > m.weakPoints) {
		with, against, weakWith, weakAgainst = m.commas, m.points, m.weakCommas, m.weakPoints
	}
	here, other := '.', ','
	if mark == ',' || mark == 0 && (m.commas > m.points || m.commas == m.points && m.weakCommas > m.weakPoints) {
		here, other = other, here
	}
	switch {
	case with > 0 && with >= 4*against:
		return here, true
	case against > 1 && against >= 4*with:
		return other, true
	case with+against > 0:
		return mark, false
	case weakWith >= 3 && weakWith >= 3*weakAgainst:
		return here, true
	}
	return mark, false
}

// wordsForm is the form of a few words nobody knows the page of: as their own figures say it, else none.
func wordsForm(s string) tableForm {
	m := figureMarks{}
	m.count(s)
	f := tableForm{}
	f.mark, f.sure = m.say(0)
	if f.sure || m != (figureMarks{}) {
		return f
	}
	threes := map[rune]int{} // "19,428 | 50,320 | 38,857": nobody has three decimals every time
	for _, r := range runsIn(s) {
		if len(r.marks) == 1 && len(r.groups[1]) == 3 {
			threes[r.marks[0]]++
		}
	}
	if threes[','] >= 3 && threes['.'] == 0 {
		return tableForm{mark: '.', sure: true}
	}
	return f
}

// ---------- a figure's digits ----------

// figureRun is a figure as it's written: its digits in groups, and the marks between them.
type figureRun struct {
	at, end int
	groups  []string
	marks   []rune // '.', ',', '\'', ' ' for a space that only stands in figures, '_' for a plain one
}

type figureRead struct {
	n      float64
	digits int // behind the point
}

func figureDigit(c byte) bool { return c >= '0' && c <= '9' }

func runsIn(s string) (runs []figureRun) {
	digits := func(i int) int {
		for i < len(s) && figureDigit(s[i]) {
			i++
		}
		return i
	}
	for i := 0; i < len(s); i++ {
		if !figureDigit(s[i]) {
			continue
		}
		r := figureRun{at: i}
		j := digits(i)
		if i > 0 && s[i-1] == '.' { // .371 and $.99, but not No.5
			if before, _ := utf8.DecodeLastRuneInString(s[:i-1]); i == 1 || unicode.IsSpace(before) || strings.ContainsRune("([|:/~<>≈−–-+$€£", before) {
				r.at, r.groups, r.marks = i-1, []string{"0"}, []rune{'.'}
			}
		}
		r.groups = append(r.groups, s[i:j])
		for {
			m, size := utf8.DecodeRuneInString(s[j:])
			k := j + size
			if size == 0 || k >= len(s) || !figureDigit(s[k]) {
				break
			}
			e := digits(k)
			three := e-k == 3 && len(r.groups[0]) <= 3 && !slices.Contains(r.marks, '.') && !slices.Contains(r.marks, ',')
			switch m {
			case '.', ',':
			case '\'', '’', 'ʼ', '´':
				m = '\''
			case '\u202f', '\u2009', '\u00a0', '\u2007':
				m = ' '
			case ' ':
				m = '_'
			default:
				m = 0
			}
			if m == 0 || m != '.' && m != ',' && !three {
				break
			}
			r.marks, r.groups = append(r.marks, m), append(r.groups, s[k:e])
			j = e
		}
		r.end = j
		runs = append(runs, r)
		i = j - 1
	}
	return runs
}

// read is what the digits may mean on a page of that form: nothing (a day, a version), one figure, or two when its one
// mark may be either.
func (r figureRun) read(f tableForm) []figureRead {
	whole := func(g []string) figureRead {
		n, _ := strconv.ParseFloat(strings.Join(g, ""), 64)
		return figureRead{n, 0}
	}
	point := func(g []string, tail string) figureRead {
		n, _ := strconv.ParseFloat(strings.Join(g, "")+"."+tail, 64)
		return figureRead{n, len(tail)}
	}
	groups := func(g []string, mark rune) bool { // 4,984,525, or India's 1,29,999
		if len(g[0]) > 3 || g[0][0] == '0' {
			return false
		}
		threes, twos := true, mark == ',' && len(g) > 2 && len(g[0]) <= 2 && len(g[len(g)-1]) == 3
		for i, x := range g[1:] {
			threes = threes && len(x) == 3
			twos = twos && (len(x) == 2 || i == len(g)-2)
		}
		return threes || twos
	}
	if len(r.marks) == 0 {
		return []figureRead{whole(r.groups)}
	}
	last := r.marks[len(r.marks)-1]
	head, tail := r.groups[:len(r.groups)-1], r.groups[len(r.groups)-1]
	first := r.marks[0]
	alike := !slices.ContainsFunc(r.marks, func(m rune) bool { return m != first })
	switch {
	case alike && first != '.' && first != ',':
		return []figureRead{whole(r.groups)} // they're only read where groups of three stand
	case alike && len(r.marks) > 1:
		if groups(r.groups, first) {
			return []figureRead{whole(r.groups)}
		}
		return nil // 27.01.2014, 3.15.3
	case alike && len(tail) == 3 && len(head[0]) <= 3 && head[0][0] != '0':
		big, small := whole(r.groups), point(head, tail)
		switch {
		case !f.sure:
			return []figureRead{big, small}
		case f.mark == last:
			return []figureRead{small}
		}
		return []figureRead{big}
	case alike:
		return []figureRead{point(head, tail)}
	case last != '.' && last != ',':
		return nil
	case slices.ContainsFunc(r.marks[:len(r.marks)-1], func(m rune) bool { return m != first }) || first == last || !groups(head, first):
		return nil
	}
	return []figureRead{point(head, tail)} // 1,299.00 or 1.299,00 or 1'299.00
}

// ---------- a figure ----------

// tableAmount is a figure as it stands in some words.
type tableAmount struct {
	at, end int
	n       float64
	digits  int       // behind the point
	times   float64   // million
	unit    tableUnit // what it's measured in
	per     string    // and what it's for each of, where that's no unit: "night", "year"
	said    string    // in the page's words, where they stand right behind it: "per night"
	text    string    // with its unit

	other  *figureRead  // the other way it may be read, when that isn't proven
	likely bool         // the way it's read is the one of the page's language
	mark   rune         // the mark that hangs on
	head   bool         // its million stands in the heading over it
	maybe  bool         // its million is only a letter, which may be something else
	over   string       // the caption its million stands in, where that speaks of something too
	bare   bool         // it's money by a $ alone, and a heading may say whose
	odd    string       // letters right behind it that nobody here knows
	to     *tableAmount // the other end of the range it begins: "3 to 4 million"
	bound  string       // what's said right before it: "more than"
}

func (a tableAmount) full() float64 { return a.n * a.times }
func (a tableAmount) base() float64 { return a.inBase(a.full()) + a.unit.plus }

// inBase is so much of a figure's unit in the plainest one. A count has none, and is what it is.
func (a tableAmount) inBase(x float64) float64 {
	if !a.unit.known() {
		return x
	}
	return x * a.unit.times
}

// off is how far a figure may be from what it was rounded from, in full.
func (a tableAmount) off() float64 { return .505 * math.Pow(10, float64(-a.digits)) * a.times }

// loose is that for one that may be rounded further, to its zeros: 380 km² (150 sq mi).
func (a tableAmount) loose() float64 {
	off := a.off()
	for x := a.n; a.digits == 0 && x != 0 && math.Mod(x, 10) == 0; x /= 10 {
		off *= 10
	}
	return off
}

// figureRe is a figure as Chimera writes it itself, in the numbers of lines and in its own texts.
var figureRe = regexp.MustCompile(`\d{1,3}(?:,\d{3})+(?:\.\d+)?|\d+(?:\.\d+)?`)

// moneyRe is a sign or a code right before a figure. The letters in front of a sign are part of it: NT$35,900 are no US
// dollars.
var moneyRe = withGaps(`((?:U\.S\.|\b(?:[A-Z]{1,3}|Mex))?[$€£¥￥₹₩₽₺₴₪₫₱฿₦₸₿৳]|(?:^|[^\p{L}])(?:[A-Z]{3}|Rs\.?|Re\.?|[Kk]r\.?|Fr\.?|SFr\.?|zł|Kč|Ft|Rp\.?|RM|Dhs\.?|NTD))~?[-−–]?$`)

var (
	dollarCodeRe = withGaps(`(?:^|[^\p{L}])(U\.S\.|[A-Z]{3}|US|AU|NZ|HK|SG|NT|MX)~$`)          // CA $1,299,000 is as often a house in California
	minusRe      = withGaps(`(?:[(|:=]~*(?:-|[−–]~?)|(?:^|(?:^|[^+])/~*|[^\d\s]~+)[-−–]|~−)$`) // before a figure below zero, but not in 200–300, 658 –670, +/-5 or "Tower – 828 m"
	expRe        = withGaps(`^~?[×x·⋅*]~?10(?:\^~?([−–-]?\d{1,3})|([⁻⁰¹²³⁴⁵⁶⁷⁸⁹]+))`)
	expERe       = regexp.MustCompile(`^[eE]([+-]?\d{1,2})\b`)
	aroundRe     = withGaps(`^~?±~?\d[\d.,\x{202f}\x{2009} ]*`)
	halfRe       = withGaps(`^(?:~|~?\+~?)([1-9]\d?)~?[/⁄]~?([1-9]\d?)(?:\D|$)`) // 5 1/2, and 2 + 1 ⁄ 2 as Wikipedia's come
	timesRe      = withGaps(`^(~de~|~|-)?(\p{L}+)(\.?)`)                         // 120 de mii, as Romanian has it
	ofRe         = withGaps(`^~(?:of|de|di|von|d['’])~?`)
	moneyCodeRe  = withGaps(`^~?\(?((?:USD|EUR|GBP|JPY|CHF|CAD|AUD|NZD|SGD|HKD|TWD|NTD|CNY|RMB|INR|PKR|KRW|SEK|NOK|DKK|BRL|MXN|ZAR|RUB|PLN|CZK|HUF|THB|IDR|MYR|ILS|AED|SAR|ARS|CLP|US|U\.S\.|Canadian|Australian|American))\)?(?:~?[^\p{L}\d\s$€£¥]|~*$|~\p{L})`)
	moneyAfterRe = withGaps(`^~?([Kk]r|Fr|Rs)\.?(?:[^\p{L}]|$)`)
	easternRe    = withGaps(`^~?([円元圓圆원])`)
	perSaidRe    = withGaps(`(?:/|~(?:[Pp]er|[Ee]ach|[Ee]very|pro|par|por|je|an?|im|al)~).*$`)
	ordinalRe    = regexp.MustCompile(`^(?:st|nd|rd|th|er|e|ème|º|ª)(?:\P{L}|$)`)
	lettersRe    = regexp.MustCompile(`^\p{L}+`)
	rangeRe      = withGaps(`(?i)^~?(?:to|–|—|-|−|bis|à|a|al|till|tot|do|or|oder|ou)~?(?:(?:about|around|almost|nearly|over|etwa|rund|fast|circa|environ)~)?$`)
	betweenRe    = withGaps(`(?i)(?:between|zwischen|entre|tra|fra|mellan|mellem|tussen)~(?:(?:an?~)?\p{L}+~)?\S{0,4}$`)
	betweenAnd   = withGaps(`(?i)^~?(?:and|und|et|y|e|och|og|en)~$`)
	partsRe      = withGaps(`(?i)^(?:,?~?(?:and|und|et|y|e)~|,~|~|-)?$`)
	shortPartRe  = regexp.MustCompile(`(?i)[\d\s\x{a0}\x{202f}-](?:h|hrs?|std|mins?|ft|lbs?)$`) // those that may have a point: 6 ft. 8 in.
	notInchesRe  = regexp.MustCompile(`°[^|°]{0,8}$|(?:^|[\s(])["“„][^"”]*$`)                   // the 35 of 51° 50' 35", or the end of "Harbor 5"
	footRe       = regexp.MustCompile(`(?i)\d-f(?:oo)?t-$`)                                     // 6-foot-8
	boundRe      = withGaps(`(?i)(?:^|[^\p{L}])(less than|fewer than|under|below|up to|at most|more than|over|above|at least|weniger als|unter|bis zu|mehr als|über|mindestens|moins de|jusqu'à|plus de|au moins|menos de|hasta|más de|al menos|meno di|fino a|più di|almeno|<|>|≤|≥)~?$`)
	lossRe       = withGaps(`(?:^|:~|\|~)[$€£¥]?\($`)
	dashRe       = regexp.MustCompile(`^[.,][-–—]{1,2}`)           // 1.299,-
	loneRe       = withGaps(`^~([mMbBkKtT])(?:[^\p{L}\d'’./-]|$)`) // "4.2 m visitors": meters, or millions?
	timesOfRe    = withGaps(`^~?[x×]~?$`)
	brokenDigits = map[rune]float64{'½': .5, '¼': .25, '¾': .75, '⅓': 1. / 3, '⅔': 2. / 3, '⅛': .125, '⅜': .375, '⅝': .625, '⅞': .875}
)

// boundWords says what stands right before a figure in plain words; all others mean more than that.
var boundWords = map[string]string{"less than": "less than that", "fewer than": "less than that", "under": "less than that", "below": "less than that", "<": "less than that", "weniger als": "less than that", "unter": "less than that", "moins de": "less than that", "menos de": "less than that", "meno di": "less than that",
	"up to": "that at most", "at most": "that at most", "≤": "that at most", "bis zu": "that at most", "jusqu'à": "that at most", "hasta": "that at most", "fino a": "that at most",
	"at least": "that at least", "≥": "that at least", "mindestens": "that at least", "au moins": "that at least", "al menos": "that at least", "almeno": "that at least"}

// smallFigures is the number in raised figures, or in plain ones: ⁻¹², -12.
func smallFigures(s string) int {
	n, _ := strconv.Atoi(strings.NewReplacer("−", "-", "–", "-", "⁻", "-", "⁰", "0", "¹", "1", "²", "2", "³", "3", "⁴", "4", "⁵", "5", "⁶", "6", "⁷", "7", "⁸", "8", "⁹", "9").Replace(s))
	return n
}

// timesWords are the words and signs that make a figure bigger, in the languages pages are in.
var timesWords = map[string]float64{"hundred": 100, "hundreds": 100, "hundert": 100,
	"thousand": 1e3, "thousands": 1e3, "k": 1e3, "tausend": 1e3, "tsd": 1e3, "mille": 1e3, "mila": 1e3, "duizend": 1e3, "tusen": 1e3, "tys": 1e3, "tis": 1e3, "тыс": 1e3,
	"million": 1e6, "millions": 1e6, "mio": 1e6, "mn": 1e6, "m": 1e6, "mm": 1e6, "mln": 1e6, "millionen": 1e6, "millón": 1e6, "millones": 1e6, "milione": 1e6, "milioni": 1e6, "milhão": 1e6, "milhões": 1e6, "miljoen": 1e6, "miljon": 1e6, "miljoner": 1e6, "millioner": 1e6, "miljoonaa": 1e6, "milion": 1e6, "miliony": 1e6, "milionów": 1e6, "milionů": 1e6, "млн": 1e6, "milyon": 1e6, "juta": 1e6,
	"billion": 1e9, "billions": 1e9, "bn": 1e9, "b": 1e9, "milliard": 1e9, "milliards": 1e9, "milliarde": 1e9, "milliarden": 1e9, "mrd": 1e9, "md": 1e9, "mds": 1e9, "mia": 1e9, "miliardo": 1e9, "miliardi": 1e9, "mld": 1e9, "miljard": 1e9, "miljarder": 1e9, "milliarder": 1e9, "miliard": 1e9, "miliardy": 1e9, "miliardów": 1e9, "bilhão": 1e9, "bilhões": 1e9, "млрд": 1e9, "milyar": 1e9, "miliar": 1e9,
	"trillion": 1e12, "trillions": 1e12, "tn": 1e12, "trn": 1e12, "billionen": 1e12, "billón": 1e12, "billones": 1e12, "biljoen": 1e12, "biljoner": 1e12, "bilioni": 1e12, "trilhão": 1e12, "trilhões": 1e12, "трлн": 1e12, "triliun": 1e12,
	"tysiąc": 1e3, "tysiące": 1e3, "tysięcy": 1e3, "tisíc": 1e3, "tisíce": 1e3, "tisuća": 1e3, "tusind": 1e3, "tuhatta": 1e3, "тысяча": 1e3, "тысячи": 1e3, "тысяч": 1e3, "тис": 1e3, "тисяч": 1e3, "ezer": 1e3, "mii": 1e3, "ribu": 1e3, "nghìn": 1e3, "ngàn": 1e3,
	"mill": 1e6, "milj": 1e6, "miliona": 1e6, "milionu": 1e6, "milión": 1e6, "milióny": 1e6, "milióna": 1e6, "miliónov": 1e6, "milijuna": 1e6, "миллион": 1e6, "миллиона": 1e6, "миллионов": 1e6, "мільйона": 1e6, "мільйонів": 1e6, "millió": 1e6, "milioane": 1e6, "triệu": 1e6,
	"хиляди": 1e3, "tisoč": 1e3, "tūkst": 1e3, "χιλιάδες": 1e3, "милиона": 1e6, "milijona": 1e6, "milijonov": 1e6, "miljonit": 1e6, "εκατ": 1e6, "εκατομμύρια": 1e6, "милиарда": 1e9, "milijarde": 1e9, "milijardi": 1e9, "δισ": 1e9, "δισεκατομμύρια": 1e9,
	"mlrd": 1e9, "miliarda": 1e9, "miljardia": 1e9, "миллиард": 1e9, "миллиарда": 1e9, "миллиардов": 1e9, "мільярда": 1e9, "мільярдів": 1e9, "milliárd": 1e9, "miliarde": 1e9, "tỷ": 1e9, "триллиона": 1e12, "триллионов": 1e12, "trilyon": 1e12,
	"lakh": 1e5, "lakhs": 1e5, "lac": 1e5, "lacs": 1e5, "crore": 1e7, "crores": 1e7, "cr": 1e7}

// timesWord is by how much a word makes a figure bigger on a page of that form, 0 when it doesn't, and below 0 when
// nobody can tell by how much.
func timesWord(word string, f tableForm) float64 {
	word = strings.TrimSuffix(word, ".")
	w := strings.ToLower(word)
	switch {
	case len(w) == 2 && word == strings.ToUpper(word) && !strings.Contains(" BN CR MM ", " "+word+" "), (w == "md" || w == "mds") && f.lang != "" && f.lang != "fr": // MD, MN and TN are states
		return 0
	case w == "mill" && (f.lang == "en" || f.lang == ""): // "3 mill buildings"
		return 0
	case w == "bin": // a thousand in Turkish, and a box in English
		return map[bool]float64{true: 1e3}[f.lang == "tr"]
	case w == "mil": // a thousand in Spanish and Portuguese, a million in Czech and in short
		switch f.lang {
		case "es", "pt", "ca", "gl":
			return 1e3
		case "cs", "sk":
			return 1e6
		}
		return -1
	case (w == "billion" || w == "billions") && longBillion[f.lang]:
		return 1e12
	case (w == "trillion" || w == "trillions") && longBillion[f.lang]:
		return -1
	case word == "MM", w != "mm":
		return timesWords[w]
	}
	return 0
}

// eastern are the signs that make a figure bigger in Chinese, Japanese and Korean, written right behind it, also several
// of them: 3千, 5千万. 多 only says that it's a little more: 1400多万.
var eastern = map[rune]float64{'十': 10, '십': 10, '百': 100, '백': 100, '千': 1e3, '천': 1e3, '万': 1e4, '萬': 1e4, '만': 1e4, '億': 1e8, '亿': 1e8, '억': 1e8, '多': 1, '余': 1, '餘': 1}

// amountsOf is every figure in some words nobody knows the page of, each with what it's measured in.
func amountsOf(s string, want tableUnit) []tableAmount { return figuresOf(s, want, wordsForm(s)) }

// figuresOf is every figure in some words of a page of that form, with its million, wherever that stands, and what it's
// measured in. want is the unit that's looked for: a sign that may mean something else counts only as that.
func figuresOf(s string, want tableUnit, f tableForm) (all []tableAmount) {
	taken := 0 // up to where figures have been part of another one
	for _, r := range runsIn(s) {
		if r.at < taken {
			continue
		}
		parts := []figureRun{r}
		if i := slices.Index(r.marks, '_'); i >= 0 { // "12 500" may be one figure or two, and the answer says which
			parts = append(parts, r.apart()...)
		}
		for _, r := range parts {
			got := r.read(f)
			if len(got) == 0 || !standsAsFigure(s, r.at, r.end) {
				continue
			}
			a := tableAmount{at: r.at, end: r.end, n: got[0].n, digits: got[0].digits, times: 1}
			if len(got) == 2 {
				a.other, a.mark = &got[1], r.marks[0]
			}
			if len(r.marks) == 1 {
				a.mark = r.marks[0]
			}
			end := a.behind(s, want, f)
			if len(parts) == 1 {
				taken = end
			}
			all = append(all, a)
		}
	}
	all = joinedParts(s, all)
	underHeadings(s, all, want, f)
	for i := range all {
		all[i].settle(f)
	}
	rangesIn(s, all)
	return all
}

// settle puts first what a figure with two readings is most likely, as far as that can be told: 1.299 on a German page is
// thirteen hundred. A price with three decimals is rare in any language, so there one that would have them stays open.
func (a *tableAmount) settle(f tableForm) {
	if a.other == nil {
		return
	}
	mark := f.mark
	if mark == 0 && a.mark == ',' { // most of the world's pages, and a comma before just three decimals is rare
		mark = '.'
	}
	if a.likely = mark != 0 && mark != a.mark; a.likely || mark == 0 {
		return
	}
	if tableMoney[a.unit.of] && a.times == 1 {
		return
	}
	big := figureRead{a.n, a.digits}
	a.n, a.digits, a.other, a.likely = a.other.n, a.other.digits, &big, true
}

// apart is the figures a run holds when its plain spaces stand between figures.
func (r figureRun) apart() (out []figureRun) {
	now := figureRun{at: r.at, groups: r.groups[:1]}
	end := r.at + len(r.groups[0])
	for i, m := range r.marks {
		g := r.groups[i+1]
		if m == '_' {
			now.end = end
			out = append(out, now)
			now = figureRun{at: end + 1, groups: []string{g}}
			end += 1 + len(g)
			continue
		}
		now.marks, now.groups = append(slices.Clone(now.marks), m), append(slices.Clone(now.groups), g)
		end += utf8.RuneLen(m) + len(g) // no other mark stands with a plain space but . and ,
	}
	now.end = end
	return append(out, now)
}

// standsAsFigure is whether digits stand there as a figure, and not as part of a name (A7, F-150), a time (9:58), a fraction
// (1/4000) or a season (2023/24).
func standsAsFigure(s string, at, end int) bool {
	before, size := utf8.DecodeLastRuneInString(s[:at])
	two, _ := utf8.DecodeLastRuneInString(s[:at-size])
	switch {
	case (before == 'h' || before == 'H') && two >= '0' && two <= '9': // 1h52
	case unicode.IsLetter(before) && before != 'x' && before < 0x2e80 && !moneyRe.MatchString(s[:at]):
		return false
	case before == '-' && unicode.IsLetter(two) && !moneyRe.MatchString(s[:at]) && !footRe.MatchString(s[:at]):
		return false
	case (before == ':' || before == '/') && two >= '0' && two <= '9':
		return false
	}
	if end+1 >= len(s) || s[end] != ':' && s[end] != '/' || !figureDigit(s[end+1]) {
		return true
	}
	by, _, _ := perAhead(s[end:], false) // $3.00/1M tokens
	return s[end] == '/' && by.known()
}

// behind reads what stands around a figure's digits: its money, its exponent, its million, its unit. It gives where the
// digits end that belong to it.
func (a *tableAmount) behind(s string, want tableUnit, f tableForm) int {
	from, before, below := a.at, s[:a.at], false
	if m := moneyRe.FindStringSubmatchIndex(before); m != nil {
		sign := strings.TrimLeft(before[m[2]:m[3]], " \t(|:/,;-–\u00a0\u202f")
		sign = strings.TrimLeftFunc(sign, func(r rune) bool {
			return !unicode.IsLetter(r) && !strings.ContainsRune("$€£¥￥₹₩₽₺₴₪₫₱฿₦₸₿৳", r)
		})
		u, ok := moneySign(sign, f)
		if i := strings.IndexFunc(sign, func(r rune) bool {
			return strings.ContainsRune("$€£¥￥₹₩₽₺₴₪₫₱฿₦₸₿৳", r)
		}); !ok && i > 0 {
			u, ok = tableUnit{of: "another kind of money", times: 1}, true // letters nobody knows in front of a sign
		}
		if ok && (!unsureSigns[sign] || u.of == want.of) { // PHP 8.4 is no money
			a.unit, a.at, a.bare = u, m[3]-len(sign), sign == "$"
			last, _ := utf8.DecodeLastRuneInString(sign)
			below = strings.ContainsAny(before[m[3]:], "-−–") && !(before[m[3]:] == "-" && unicode.IsLetter(last)) // US$−8.1 billion, but not USD-2025
			if m := dollarCodeRe.FindStringSubmatchIndex(s[:a.at]); m != nil && a.bare {                           // CAD $1,299
				code := s[m[2]:m[3]]
				u, ok := moneySign(code+"$", f)
				if !ok {
					u, ok = moneySign(code, f)
				}
				if ok && anyDollars(u.of) {
					a.unit, a.at, a.bare = u, m[2], false
				}
			}
		}
	}
	if i := strings.LastIndexAny(s[:a.at], "-−–"); i >= 0 && a.at-i <= len("−\u202f") && minusRe.MatchString(s[:a.at]) {
		below, a.at = true, i
	}
	if below {
		if a.n = -a.n; a.other != nil {
			a.other = &figureRead{-a.other.n, a.other.digits}
		}
	}
	if m := boundRe.FindStringSubmatch(s[:a.at]); m != nil {
		a.bound = firstOf(boundWords[strings.ToLower(m[1])], "more than that")
	}
	half := func(by float64, end int) {
		a.n, a.digits, a.end = a.n+by, min(len(strconv.FormatFloat(by, 'f', -1, 64))-2, 4), end
	}
	if r, size := utf8.DecodeRuneInString(s[a.end:]); brokenDigits[r] > 0 {
		half(brokenDigits[r], a.end+size)
	} else if m := halfRe.FindStringSubmatchIndex(s[a.end:]); m != nil && a.digits == 0 {
		x, _ := strconv.Atoi(s[a.end+m[2] : a.end+m[3]])
		y, _ := strconv.Atoi(s[a.end+m[4] : a.end+m[5]])
		if x < y && y <= 64 {
			half(float64(x)/float64(y), a.end+m[5])
		}
	}
	if m := aroundRe.FindStringIndex(s[a.end:]); m != nil {
		a.end += len(strings.TrimRight(s[a.end:a.end+m[1]], " .,\u202f\u2009"))
	}
	if m := expRe.FindStringSubmatch(s[a.end:]); m != nil {
		a.times, a.end = math.Pow(10, float64(smallFigures(m[1]+m[2]))), a.end+len(m[0])
	} else if m := expERe.FindStringSubmatch(s[a.end:]); m != nil {
		by, _ := strconv.Atoi(m[1])
		a.times, a.end = math.Pow(10, float64(by)), a.end+len(m[0])
	}
	if m := easternRe.FindStringSubmatchIndex(s[a.end:]); m != nil {
		a.unit, _ = moneySign(s[a.end+m[2]:a.end+m[3]], f)
		a.end += m[1]
	}
	digits := a.end
	if m := dashRe.FindString(s[a.end:]); m != "" {
		a.end += len(m)
	}
	unit := func(only bool) {
		if a.unit.known() && !tableMoney[a.unit.of] {
			return
		}
		if q, size := utf8.DecodeRuneInString(s[a.end:]); want.of == "a length" && strings.ContainsRune(`'’′"”″`, q) { // 6'8", 15.6"
			next, _ := utf8.DecodeRuneInString(s[a.end+size:])
			if feet := strings.ContainsRune("'’′", q); !notInchesRe.MatchString(s[:a.at]) && !(feet && unicode.IsLetter(next)) {
				a.unit, a.end = tableUnitWords[map[bool]string{true: "foot", false: "inch"}[feet]], a.end+size
			}
			return
		}
		u, per, n := unitAhead(s[a.end:], want)
		if n == 0 || only && (!u.known() || u.of != want.of) {
			return
		}
		from := a.end
		if tableMoney[a.unit.of] { // the money stood in front: only what it's for each of is new
			by, per, n := perAhead(s[a.end:], false)
			if n > 0 {
				if per == "" {
					a.unit, per = inProportion(a.unit, by)
				}
				a.per, a.end, a.said = per, a.end+n, strings.TrimSpace(s[from:from+n])
			}
			return
		}
		a.unit, a.per, a.end = u, per, a.end+n
		if money, _, ok := strings.Cut(u.of, " per "); per != "" || ok && tableMoney[money] {
			a.said = strings.TrimSpace(perSaidRe.FindString(s[from:a.end]))
		}
	}
	if want.known() {
		unit(true)
	}
	if !a.unit.known() || tableMoney[a.unit.of] {
		a.bigger(s, want, f)
	}
	unit(false)
	sign, _ := utf8.DecodeLastRuneInString(strings.TrimRight(s[:from], " -−\u00a0\u202f"))
	coded := a.unit.known() && unicode.IsLetter(sign) // USD 1,699 JPY 253,000
	if m := moneyCodeRe.FindStringSubmatchIndex(s[a.end:]); m != nil && !coded && (!a.unit.known() || tableMoney[a.unit.of]) && a.per == "" {
		code := s[a.end+m[2] : a.end+m[3]]
		of := map[string]string{"US": "US dollars", "U.S.": "US dollars", "American": "US dollars", "Canadian": "Canadian dollars", "Australian": "Australian dollars"}[code]
		if of == "" {
			of = tableSigns[code].of
		} else if !strings.HasSuffix(a.unit.of, "dollars") && !strings.HasSuffix(a.unit.of, "pesos") {
			of = ""
		}
		if of != "" {
			a.unit, a.end, a.bare = tableUnit{of: of, times: 1}, a.end+m[3], false
		}
	}
	if m := moneyAfterRe.FindStringSubmatchIndex(s[a.end:]); m != nil && !a.unit.known() && a.per == "" { // 14 990 kr
		if u, ok := moneySign(s[a.end+m[2]:a.end+m[3]], f); ok {
			a.unit, a.end = u, a.end+m[3]
		}
	}
	if m := loneRe.FindStringSubmatch(s[a.end:]); m != nil && a.times == 1 && a.per == "" && (!want.known() && !a.unit.known() || tableMoney[a.unit.of]) {
		a.odd = " " + m[1]
	}
	if a.end == digits && a.times == 1 { // nothing that's known stands behind it
		if w := lettersRe.FindString(s[a.end:]); w != "" && !ordinalRe.MatchString(s[a.end:]) && s[digits-1] != ' ' {
			if r, _ := utf8.DecodeRuneInString(w); r < 0x2e80 { // in Chinese and Japanese no space stands there
				a.odd = w
			}
		}
	}
	if (tableMoney[want.of] || want.of == "a share") && strings.HasPrefix(strings.TrimLeft(s[a.end:], " |"), ")") && lossRe.MatchString(s[:a.at]) && a.n > 0 { // a loss, as accounts write it: (1,234), also with the bracket in a cell of its own
		if a.n = -a.n; a.other != nil {
			a.other = &figureRead{-a.other.n, a.other.digits}
		}
	}
	if a.unit.of == tokensCounted { // a count like any other, unless something is said per so many of them
		a.times, a.unit = a.times*a.unit.times, tableUnit{}
	}
	a.text = strings.TrimSpace(s[a.at:a.end])
	return digits
}

// bigger reads the words that make a figure bigger: "million", "Mrd.", "lakh crore", "hundred thousand", 万.
func (a *tableAmount) bigger(s string, want tableUnit, f tableForm) {
	for r, size := utf8.DecodeRuneInString(s[a.end:]); eastern[r] > 0 || r == '兆' || r == '조'; r, size = utf8.DecodeRuneInString(s[a.end:]) {
		if next := s[a.end+size:]; eastern[r] == 0 || next != "" && figureDigit(next[0]) { // 3億2千: more of it follows, and 兆 isn't the same everywhere
			a.odd = string(r)
			return
		}
		a.times, a.end = a.times*eastern[r], a.end+size
	}
	for turn := range 2 {
		m := timesRe.FindStringSubmatch(s[a.end:])
		if m == nil {
			return
		}
		gap, word, dot := m[1], m[2], m[3]
		if (gap == "-" && len(word) < 4) || len(gap) > 3 && f.lang != "ro" { // $1.5-million, but not Form 10-K
			return
		}
		by := timesWord(word, f)
		switch {
		case word == "T" && f.lang == "de": // T€ are thousands
			if next := strings.TrimLeft(s[a.end+len(m[0]):], " \u00a0\u202f"); strings.HasPrefix(next, "€") || strings.HasPrefix(next, "EUR") {
				by = 1e3
			}
		case word == "T" && gap == "" && want.of != "a weight": // 1.02T parameters
			by = 1e12
		}
		if by < 0 {
			a.odd = word
			return
		}
		if next := s[a.end+len(m[0]):]; next != "" && figureDigit(next[0]) { // 19T15
			return
		}
		if by == 0 || turn == 1 && len(word) < 3 || utf8.RuneCountInString(word) <= 2 && gap != "" && word == strings.ToLower(word) && word != "bn" && word != "mn" && word != "cr" && word != "md" {
			return
		}
		a.maybe = word == "m" && gap == "" && !a.unit.known() // "919m" may be meters
		a.times, a.end = a.times*by, a.end+len(gap)+len(word)
		if utf8.RuneCountInString(word) <= 4 {
			a.end += len(dot)
		}
		if m := ofRe.FindString(s[a.end:]); m != "" { // "5 millions d'euros"
			if u, _ := oneUnit(s[a.end+len(m):], want); u.known() {
				a.end += len(m)
			}
			return
		}
	}
}

// joinedParts puts the parts of one measure together: 2h 15m, 6 ft 8 in, 2 Std. 32 Min., 6-foot-8, 8 days, 3 hours.
func joinedParts(s string, all []tableAmount) (out []tableAmount) {
	hour, foot := tableUnitWords["hour"], tableUnitWords["foot"]
	for _, b := range all {
		if n := len(out); n > 0 && b.at >= out[n-1].end {
			a := &out[n-1]
			between := s[a.end:b.at]
			if strings.HasPrefix(between, ".") && shortPartRe.MatchString(s[:a.end]) {
				between = between[1:]
			}
			small := b.unit
			if !small.known() && b.times == 1 && b.odd == "" { // the smaller one is often left out: 1h52, 1 h 52, 6-foot-8
				if a.unit == hour && b.n < 60 && (between == "" || a.n < 24 && b.end-b.at == 2 && strings.HasSuffix(s[:a.end], "h")) {
					small = tableUnitWords["minute"]
				} else if last, _ := utf8.DecodeLastRuneInString(s[:a.end]); a.unit == foot && b.n < 12 && (between == "" || between == "-" || between == " " && strings.ContainsRune("'’′", last)) {
					small = tableUnitWords["inch"]
				}
			}
			if partsRe.MatchString(between) && a.unit.known() && !tableMoney[a.unit.of] && a.unit.of == small.of && a.unit.of != "a temperature" && small.times < a.unit.times && a.n > 0 && b.n >= 0 && a.other == nil && b.other == nil && b.n*b.times*small.times < a.unit.times*1.0001 && a.digits == 0 {
				whole := tableAmount{at: a.at, end: b.end, times: 1, digits: b.digits, unit: small, bound: a.bound}
				whole.n = (a.full()*a.unit.times + b.full()*small.times) / small.times
				whole.text = strings.TrimSpace(s[whole.at:whole.end])
				*a = whole
				continue
			}
		}
		out = append(out, b)
	}
	return out
}

// rangesIn gives the first figure of a range what only stands behind the second, and both the range's words.
func rangesIn(s string, all []tableAmount) {
	for i := len(all) - 2; i >= 0; i-- {
		a, b := &all[i], &all[i+1]
		if b.at < a.end {
			continue
		}
		between := s[a.end:b.at]
		if !a.unit.known() && !tableMoney[b.unit.of] && timesOfRe.MatchString(between) { // 24 x 36 mm
			a.unit = b.unit
		}
		if !rangeRe.MatchString(between) && !(betweenAnd.MatchString(between) && betweenRe.MatchString(s[:a.at])) {
			continue
		}
		if a.unit.known() && b.unit.known() && a.unit.of != b.unit.of || a.yearLike() && b.yearLike() || a.unit.of == "a share" && !b.unit.known() { // "rose 12% to 1.2 million"
			continue
		}
		if a.times == 1 && b.times > 1 && a.n < b.n && !a.head { // "3 to 4 million", but not "500 to 2 million"
			a.times = b.times
		}
		if !a.unit.known() {
			a.unit, a.per = b.unit, b.per
		} else if !b.unit.known() {
			b.unit = a.unit
		}
		if a.full() < b.full() || a.base() < b.base() {
			end := *b
			a.to = &end
		}
	}
}

// ---------- headings ----------

var (
	headPartsRe = regexp.MustCompile(`[(\[]([^()\[\]]{1,40})[)\]]`)
	exceptRe    = regexp.MustCompile(`(?i)[,;]? ?\b(?:except|unless|excluding (?:per|shares?|earnings|numbers?))\b[^()\[\]]*`) // "in millions, except per share amounts"
	perShareRe  = regexp.MustCompile(`(?i)\bper[- ](?:[\w-]+ ){0,2}share\b|\bEPS\b|\b(?:je|pro) Aktie\b|\bpar action\b`)
	inWordRe    = withGaps(`(?i)~(?:in|en|em|w|i)~([^()\[\]]{1,40})$`)
	perTailRe   = withGaps(`~((?:per|pro|par|por)~[^()\[\]]{1,40})$`)
	thousandRe  = withGaps(`^(?:x~?|×~?)?['’]?(?:1[,.]?)?000s?\b`)
	tenToRe     = regexp.MustCompile(`^10(?:\^(\d{1,2})|([⁰¹²³⁴⁵⁶⁷⁸⁹]+))`)
	headSkipRe  = withGaps(`(?i)^(?:d['’]|(?:in|en|em|of|de|di|von|the|all|amounts?|figures?|numbers?|values|are|shown|stated|expressed|unaudited|nominal|current|constant|adjusted|actual|estimated|est\.?|total|approx\.?|international|intl\.?|int'l|ppp|inflation|\d{4}|['’]s)(?:~|[,;/]|$))`)
	unitHeadRe  = regexp.MustCompile(`(?i)^(?:units?(?: of measure\w*)?|(?:maß)?einheit|unité|unidad|unità|eenheid|currency|währung)$`)
	headShareRe = regexp.MustCompile(`^%|[\p{L}\s]%$`) // "% water", "FG%"
	headTailRe  = regexp.MustCompile(`[^\s\x{a0}\x{202f}()\[\]]+$`)
)

// headSays is what a heading says of the figures under it.
type headSays struct {
	unit  tableUnit
	per   string
	times float64
	maybe bool // its million is only a letter: "(M)" may be something else
}

func (h headSays) nothing() bool { return !h.unit.known() && h.per == "" && h.times == 1 }

// labelSays is what the heading over a figure says of it: its unit, and the million it has none of its own. "Revenue ($B)",
// "Umsatz in Mio. €", "Größe [ha]", "Density /km2", "Population (millions)". Of two units, "Total in km2 (mi2)" over
// 17,098,246 (6,601,667), the second is that of the figure inside brackets. tail is as in partSays.
func labelSays(label string, want tableUnit, f tableForm, tail, inside bool) headSays {
	h := partSays(label, want, f, tail)
	for _, m := range headPartsRe.FindAllStringIndex(label, -1) {
		first, second := partSays(label[:m[0]], want, f, true).unit, partSays(label[m[0]:m[1]], want, f, true).unit
		if first.known() && first.of == second.of && first != second {
			if h.unit = first; inside {
				h.unit = second
			}
			break
		}
	}
	return h
}

// partSays is that for any words: in brackets, behind an "in", and as the last one of them where tail is set.
func partSays(label string, want tableUnit, f tableForm, tail bool) (h headSays) {
	h.times, label = 1, exceptRe.ReplaceAllString(label, "")
	if all, ok := pieceSays(label, want, f); ok && all.times > 1 && !all.maybe { // "$ in millions"
		return all
	}
	take := func(piece string) {
		got, ok := pieceSays(piece, want, f)
		if !ok {
			return
		}
		if got.times > 1 && h.times == 1 {
			h.times, h.maybe = got.times, got.maybe
		}
		if got.unit.known() && (!h.unit.known() || h.unit.of != want.of && got.unit.of == want.of) {
			h.unit = got.unit
		}
		h.per = firstOf(h.per, got.per)
	}
	for _, m := range headPartsRe.FindAllStringSubmatch(label, -1) {
		take(m[1])
	}
	bare := strings.TrimRight(strings.TrimSpace(headPartsRe.ReplaceAllString(label, " ")), ".:")
	if want.of == "a share" && !h.unit.known() && tail && headShareRe.MatchString(bare) {
		h.unit = tableSigns["%"]
	}
	if m := perTailRe.FindStringSubmatch(bare); m != nil { // "Price per million tokens"
		take(m[1])
	} else if m := inWordRe.FindStringSubmatch(bare); m != nil {
		take(m[1])
	} else if m, i := headTailRe.FindString(bare), strings.LastIndexByte(bare, '/'); tail && (i >= 0 || m != bare) {
		for _, piece := range []string{m, bare[max(i, 0):], bare[i+1:]} { // "Top speed km/h", "Density /km2", and "Result/m" is in meters
			if take(piece); i < 0 || h.unit.known() && (!want.known() || h.unit.of == want.of) {
				break
			}
		}
	}
	return h
}

// pieceSays reads a piece of a heading that says nothing but units and millions; ok is false when it says anything else.
func pieceSays(p string, want tableUnit, f tableForm) (h headSays, ok bool) {
	h.times = 1
	rest := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(p, "U.S.", "US"), "US $", "US$"))
	count := !want.known() || tableMoney[want.of]
	for turn := 0; rest != "" && turn < 8; turn++ {
		if m := headSkipRe.FindString(rest); m != "" {
			rest = strings.TrimSpace(rest[len(m):])
			continue
		}
		if m := thousandRe.FindString(rest); m != "" {
			h.times, ok, rest = h.times*1e3, true, strings.TrimSpace(rest[len(m):])
			continue
		}
		if m := tenToRe.FindStringSubmatch(rest); m != nil {
			h.times, ok, rest = h.times*math.Pow(10, float64(smallFigures(m[1]+m[2]))), true, strings.TrimSpace(rest[len(m[0]):])
			continue
		}
		if m := headMoneyRe.FindStringSubmatch(rest); m != nil { // $B, US$m, €bn, £
			sign := m[1]
			got, is := moneySign(sign, f)
			if by := timesWord(sign[:1], f); !is && by > 1 && lettersRe.FindString(sign) == sign[:1] { // M€, T€
				h.times, sign = h.times*map[bool]float64{true: by, false: 1e3}[sign[0] != 'T'], sign[1:]
				got, is = moneySign(sign, f)
			} else if !is && sign[0] == 'T' && f.lang == "de" {
				h.times, sign = h.times*1e3, sign[1:]
				got, is = moneySign(sign, f)
			}
			if !is {
				return headSays{times: 1}, false
			}
			h.unit, ok = got, true
			rest = strings.TrimSpace(rest[len(m[1]):])
			if w := lettersRe.FindString(rest); w == "T" {
				h.times, rest = h.times*1e12, strings.TrimSpace(rest[1:])
			} else if by := timesWord(w, f); by > 1 {
				h.times, rest = h.times*by, strings.TrimPrefix(strings.TrimSpace(rest[len(w):]), ".")
			}
			continue
		}
		if s := strings.TrimLeft(rest, ",;: "); s != rest { // "US$, millions"
			rest = s
			continue
		}
		w := lettersRe.FindString(rest)
		next := strings.TrimSpace(strings.TrimPrefix(rest[len(w):], "."))
		by := timesWord(w, f)
		if w == "T" && count {
			by = map[bool]float64{true: 1e3, false: 1e12}[f.lang == "de" && next != ""] // T€ are thousands
		}
		if one := utf8.RuneCountInString(w) == 1; by > 1 && (!one || count && (next == "" || headMoneyRe.MatchString(next) || tableMoney[tableSigns[next].of])) {
			h.times, h.maybe, ok, rest = h.times*by, one && next == "" && !h.unit.known(), true, next
			continue
		}
		got, for1, n := unitAhead(rest, want)
		if n == 0 { // alone in its brackets a sign is what it always is
			if x := tableSigns[plainSigns.Replace(rest)]; x.known() {
				got, n = x, len(rest)
			}
		}
		if n == 0 || !got.known() && for1 == "" {
			return headSays{times: 1}, false
		}
		if u, both := moneyPer(h.unit, got); both { // "$/million tokens"
			h.unit = u
		} else if got.known() {
			h.unit = got
		}
		h.per, ok = firstOf(h.per, for1), true
		rest = strings.TrimSpace(strings.TrimLeft(rest[n:], ".,; "))
	}
	if ok = ok && rest == ""; !ok {
		return headSays{times: 1}, false
	}
	return h, true
}

// captionOf is the caption of the table a row is from, which stands in front of it where it says what the figures are in:
// "GDP (million US$) by country | Country: Harland | 2026: 5,471,299".
func captionOf(row string) string {
	first, _, ok := strings.Cut(row, " | ")
	if h := labelSays(first, tableUnit{}, tableForm{lang: "en"}, true, false); !ok || strings.Contains(first, ": ") || h.nothing() || h.maybe {
		return ""
	}
	return first
}

// rowParts is each cell of a row, with the caption of its table.
func rowParts(row string) []string {
	parts := strings.Split(row, " | ")
	if caption := captionOf(row); caption != "" {
		for i := range parts[1:] {
			parts[i+1] = caption + " | " + parts[i+1]
		}
		return parts[1:]
	}
	return parts
}

var headMoneyRe = regexp.MustCompile(`^((?:U\.S\.|[A-Z]{1,3}|Mex)?[$€£¥￥₹₩₽₺₴₪₫₱฿₦₸₿৳])`)

// labelOf is the heading a figure stands under: "Area (km2)" in "Name: Zion | Area (km2): 593".
func labelOf(s string, at int) string {
	label := s[strings.LastIndex(s[:at], " | ")+1 : at]
	i := strings.LastIndex(label, ": ")
	if i < 0 {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(label[:i], "| "))
}

// rowSays is what a row's beginning says of its figures: the caption of its table, or what it's named, as in "Key figure:
// Revenue in Mio. € | 2024: 1.101,2 | 2025: 1.234,5". Of one without a heading (bare) only words that can mean nothing else
// do: "Golden Mile | 1,250" says no miles.
func rowSays(row string, want tableUnit, f tableForm, inside, bare bool) headSays {
	first, _, _ := strings.Cut(row, " | ")
	if c := captionOf(row); c != "" && !bare {
		return labelSays(c, want, f, true, inside)
	}
	if _, named, ok := strings.Cut(first, ": "); ok {
		first = named
	}
	if h := labelSays(first, want, f, false, inside); !h.maybe {
		return h
	}
	return headSays{times: 1}
}

// underHeadings gives each figure of a row what the heading over it says, or the row's beginning, where it doesn't say that
// itself.
func underHeadings(s string, all []tableAmount, want tableUnit, f tableForm) {
	var rows [4]*headSays // what the row's beginning says of a figure: in brackets or not, with a heading or without
	var cell *headSays    // and what a cell of its own says of those behind it
	cellEnd := 0
	over := "" // the caption, where it says more than what the figures are in: "Sales of cameras (in thousands)"
	for i := range all {
		a := &all[i]
		if a.unit.known() && !tableMoney[a.unit.of] {
			continue
		}
		label, row := labelOf(s, a.at), strings.Contains(s[:a.at], " | ")
		if label == "" { // a cell without a heading has to begin with it: not the 30 of "June 30", nor a sentence's, nor one of the heading itself, "Bank (2026): 5,471"
			before, rest := s[strings.LastIndex(s[:a.at], "|")+1:a.at], s[a.at:]
			if rest, _, _ = strings.Cut(rest, " | "); !row || a.yearLike() || !a.unit.known() && strings.ContainsFunc(before, unicode.IsLetter) || strings.Contains(rest, ": ") {
				continue
			}
		}
		inside := strings.LastIndexByte(s[:a.at], '(') > strings.LastIndexByte(s[:a.at], ')')
		h := labelSays(label, want, f, true, inside)
		if h.nothing() && row {
			if cell == nil {
				cell, cellEnd = unitCell(s, want, f)
			}
			if a.at > cellEnd && !a.unit.known() {
				if a.unit = cell.unit; cell.times > 1 && a.times == 1 {
					a.times, a.head = cell.times, true
				}
				if a.unit.known() && !tableMoney[a.unit.of] {
					continue
				}
			}
		}
		money := h.times == 1 && h.per == "" && tableMoney[h.unit.of] // "Revenue (US$)" says nothing of the "(in millions)" over all of them
		if (h.nothing() || money) && a.times == 1 && row {
			k := map[bool]int{true: 1}[inside] + map[bool]int{true: 2}[label == ""]
			if rows[k] == nil {
				says := rowSays(s, want, f, inside, label == "")
				if c := captionOf(s); says.times > 1 && !onlyMillions(c) {
					over = c
				}
				rows[k] = &says
			}
			of, unit := rows[k].unit.of, h.unit
			if money && rows[k].times > 1 && over == "" || !money && (of == want.of && of != "" || of == "" && (!want.known() || tableMoney[want.of]) || a.bare && anyDollars(of)) {
				if h = *rows[k]; money {
					h.unit = unit
				} else if h.times > 1 {
					a.over = over
				}
				if (a.unit.known() || tableMoney[want.of]) && a.digits > 1 && h.times > 1 { // money with cents may be a share's
					switch share := perShareRe.MatchString(s); {
					case h.times > 1e6: // "in billions, except per share data"
						h.maybe = share
					case share: // 13.64 "in millions, except per share amounts" is one of those
						h.times = 1
					default:
						h.maybe = true
					}
				}
			}
		}
		if h.unit.of == "a share" && a.digits == 3 && a.n <= 1 { // a player's .417 under "FG%" are 41.7
			h.unit = tableUnit{}
		}
		if h.times > 1 && a.times == 1 {
			a.times, a.head, a.maybe = h.times, true, h.maybe
		}
		if u, ok := moneyPer(a.unit, h.unit); ok {
			a.unit = u
		} else if !a.unit.known() || a.bare && anyDollars(h.unit.of) { // "Price (CAD): $1,299"
			a.unit = h.unit
		}
		a.per = firstOf(a.per, h.per)
	}
}

// unitCell is what a cell of its own says of the figures behind it, and where it ends: "Population | thousands | 652", "Net
// income | $ | 31,910", "Unit: Mio. €". A unit has to be the one that's looked for: in "Tower | Stone | 45" it's none, and
// "Currency: USD" says nothing of how many work there.
func unitCell(row string, want tableUnit, f tableForm) (h *headSays, end int) {
	for i, cell := range strings.Split(row, " | ") {
		end += len(cell)
		label, says, headed := strings.Cut(cell, ": ")
		if !headed {
			says = cell
		}
		if i > 0 && len(says) <= 30 && (!headed || unitHeadRe.MatchString(label)) {
			if got, ok := pieceSays(says, want, f); ok && !got.maybe && (got.times > 1 || got.unit.of == want.of && want.known()) {
				return &got, end
			}
		}
		end += len(" | ")
	}
	return &headSays{times: 1}, len(row)
}

// onlyMillions is whether some words say that figures are thousands or millions, and nothing else: "($ in millions, except
// per share amounts)". inMillions is whether they do, or what they have in brackets does: "Net income (in millions)". Of a
// caption or a title an "in millions" at the end counts as well, which in any other sentence may mean something else.
func onlyMillions(s string) bool {
	s = plainBrackets.Replace(exceptRe.ReplaceAllString(s, ""))
	h, ok := pieceSays(s, tableUnit{}, tableForm{lang: "en"})
	return ok && h.times > 1 && !h.maybe
}

var plainBrackets = strings.NewReplacer("(", " ", ")", " ", "[", " ", "]", " ", "#", " ")

func inMillions(s string) bool {
	return onlyMillions(s) || slices.ContainsFunc(headPartsRe.FindAllString(exceptRe.ReplaceAllString(s, ""), -1), onlyMillions)
}

func titleMillions(s string) bool {
	h := partSays(s, tableUnit{}, tableForm{lang: "en"}, false)
	return h.times > 1 && !h.maybe
}

// anyDollars is whether some kind of money is written with a $.
func anyDollars(of string) bool {
	return strings.HasSuffix(of, "dollars") || strings.HasSuffix(of, "pesos")
}

// moneyPer puts an amount of money together with what a heading says it's for each of: $3.00 under "per 1M tokens".
func moneyPer(money, heading tableUnit) (tableUnit, bool) {
	if !tableMoney[money.of] {
		return money, false
	}
	if strings.HasPrefix(heading.of, "per ") {
		return tableUnit{of: money.of + " " + heading.of, times: heading.times, vague: heading.vague}, true
	}
	return heading, strings.HasPrefix(heading.of, money.of+" per ")
}
