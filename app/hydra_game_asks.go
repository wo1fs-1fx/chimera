package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What a message says about how much there's to be in a pixel game (hydra_game_plan.go): "two more worlds, each with its own
// monsters and a boss at its end, and a shop". A program reads it, since the plans are held against it: on Dec 29 2026 two
// worlds with "a boss at its end" for each got one boss between them. It knows the words of five languages that count here
// and how they stand together, and passes over all the others. What it finds no number for, or several that don't go together,
// the models are asked (names, in hydra_game.go).

// gameAsks is what a message asks for. What isn't in a map isn't spoken of, or only in passing ("the monsters").
type gameAsks struct {
	n    map[string]int // worlds, monsters, weapons, pickups, wares, bosses: how many in all, -1 without a number
	each map[string]int // and how many for each world, -1 for "its own monsters"
	all  bool           // each world is every one, and not only those that are new
	shop bool
	open bool // there may be numbers in it that a program can't read: another language, or words of its own

	alone   map[string]bool // what's said of each world is said of every single one, and not at the head of a list
	several map[string]bool // there are numbers for it that don't go together, and n has the largest
	whole   map[string]bool // so many there are to be in the end, with those that are there: "four worlds in total"
	named   map[string]int  // named, and nobody can read how many are wanted
	upTo    int             // the last world it calls by its number: "add world 3"
	other   string          // what else is to be added, that isn't one of these kinds: "a double jump"
}

func (a gameAsks) nothing() bool { return len(a.n) == 0 && len(a.each) == 0 && !a.shop }

// spoken is whether it asks for some of a kind.
func (a gameAsks) spoken(what string) bool {
	_, some := a.n[what]
	_, each := a.each[what]
	return some || each
}

// wishClass is what a word does in such a sentence.
type wishClass int

const (
	wishOther   wishClass = iota // what a thing is like, or anything else
	wishNoun                     // a world, a monster …
	wishNumber                   // four, 12
	wishArticle                  // a, an: one, or only the name of a thing
	wishNo                       // no, without
	wishMany                     // few, several, lots
	wishMore                     // more, new, other
	wishThose                    // the, these, my: what's meant is there already
	wishOwn                      // own, in "its own"
	wishHis                      // its, their: only in what's said of each
	wishEach                     // each: also by itself ("each with a boss")
	wishEvery                    // every: only before a world, or as "every one"
	wishPer                      // per: only right before a world
	wishAll                      // all, both
	wishWith                     // with
	wishHas                      // has, gets: then the row after it goes on over the commas
	wishAnd                      // and
	wishEnd                      // the end, in "at the end of each"
	wishFor                      // for, in, at
	wishOf                       // of
	wishBreak                    // something else begins with it: a number before it isn't the number of what follows
	wishComma                    // a comma, an open bracket, a dash
	wishColon                    // a colon
	wishStop                     // the end of a sentence or a line
	wishTotal                    // in all
	wishRest                     // what makes "each" something else than each world: each time
)

// wishTongue is a language's words. A noun has its singular forms, then what may be a plural, as patterns.
type wishTongue struct {
	nouns   map[string][2]string
	numbers string // from zero up, several words for one with a bar between
	tens    string // thirty, forty, and so on to a hundred
	words   map[wishClass]string
	common  string // other words by which it's known
}

var wishTongues = []wishTongue{{ // the first is taken when it isn't clear
	nouns: map[string][2]string{
		"worlds":   {`world|level|stage|land|zone|realm|biome|area|floor|planet|dungeon|chapter|region`, `worlds|levels|stages|lands|zones|realms|biomes|areas|floors|planets|dungeons|chapters|regions|places on the way`},
		"monsters": {`monster|enemy|creature|foe|beast|bad guy|villain`, `monsters|enemies|creatures|foes|beasts|bad guys|baddies|villains|mobs|(?:monster|enemy|creature|mob)s? (?:types?|kinds?|varieties|variants|species|designs)`},
		"weapons":  {`weapon|gun`, `weapons|guns|(?:weapon|gun) (?:types|kinds|variants)`},
		"pickups":  {`pick-?up|power-?up`, `things? (?:to|you can|one can|i can) (?:pick up|collect)|items (?:to|you can|i can) (?:pick up|collect)|pick-?ups|power-?ups|collectibles`},
		"wares":    {`upgrade`, `things? (?:to|you can|one can|i can) buy|(?:shop )?items? (?:to|you can|i can) buy|upgrades`},
		"bosses":   {`(?:final |end |last )?boss(?: fight| battle)?`, `(?:final |end )?bosses|boss fights|boss battles`},
	},
	numbers: `zero one|single two|couple|pair three four five six|half-dozen seven eight nine ten eleven twelve|dozen thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty`,
	tens:    `thirty forty fifty sixty seventy eighty ninety hundred`,
	words: map[wishClass]string{
		wishArticle: "a an another", wishNo: "no without", wishMany: "few several many some lots lot plenty bunch various multiple loads tons", wishMore: "more new extra additional other different further add adding",
		wishThose: "the this these those my your our first second third last next", wishOwn: "own", wishHis: "its their his her", wishEach: "each", wishEvery: "every", wishPer: "per /", wishAll: "all both",
		wishWith: "with having including", wishHas: "has have gets get getting needs need got contains features includes include brings", wishAnd: "and & + plus", wishEnd: "end ends ending finish", wishFor: "for in at inside within to into on under behind", wishOf: "of",
		wishBreak: "or where that which who from about by x game games platformer bit bits pixel pixels point points percent minute minutes seconds hour hours years year player players people art are is like but then than as",
		wishTotal: "total overall altogether together there", wishRest: "time times turn hit shot jump step few second seconds minute minutes day night"},
	common: "i you me it he they we be should would could want can please make give put let create build of so also too buy one's hey this do does not",
}, {
	nouns: map[string][2]string{
		"worlds":   {`welt|gebiet|zone|ebene|stufe|bereich`, `welten|gebiete|gebieten|zonen|level|levels|leveln|ebenen|stufen|bereiche|bereichen|biome|biomen`},
		"monsters": {`kreatur|viech|feind|ungeheuer`, `(?:gegner|monster)(?:typen|arten)|monstern?|monsters|gegnern?|feinden?|kreaturen|viecher|viechern|bestien`},
		"weapons":  {`waffe`, `waffen(?:arten|typen)?`},
		"pickups":  {`extra`, `(?:dinge|dingen|sachen) zum (?:auf|ein)?(?:sammeln|heben)|power-?ups|extras`},
		"wares":    {`verbesserung`, `(?:dinge|dingen|sachen) zum kaufen|upgrades|verbesserungen`},
		"bosses":   {`(?:end|ober)?boss|(?:end|boss)gegner|bosskampf`, `(?:end)?bosse|(?:end)?bossen|(?:end|boss)gegnern|bosskämpfe|bosskämpfen`},
	},
	numbers: `null eins zwei|zwo|beiden drei vier fünf|fuenf sechs sieben acht neun zehn elf zwölf|zwoelf|dutzend dreizehn vierzehn fünfzehn sechzehn siebzehn achtzehn neunzehn zwanzig einundzwanzig zweiundzwanzig dreiundzwanzig vierundzwanzig`,
	tens:    `dreißig|dreissig vierzig fünfzig|fuenfzig sechzig siebzig achtzig neunzig hundert|einhundert`,
	words: map[wishClass]string{
		wishArticle: "ein eine einen einem einer eines", wishNo: "kein keine keinen keiner ohne", wishMany: "paar einige einigen mehrere mehreren viele vielen etliche", wishMore: "mehr neue neuen neuer neues neuem weitere weiteren weiterer weiteres noch zusätzliche zusätzlichen andere anderen verschiedene verschiedenen unterschiedliche dazu",
		wishThose: "der die das den dem des diese dieser dieses diesen diesem erste ersten letzte letzten nächste nächsten zweite zweiten meine mein meinen unsere unser", wishOwn: "eigene eigenen eigener eigenes eigenem", wishHis: "sein seine seinen seinem ihr ihre ihren ihrem", wishEach: "jede jeder jedes jedem jeden je jeweils",
		wishPer: "pro /", wishAll: "alle allen beide", wishWith: "mit", wishHas: "hat haben bekommt bekommen kriegt kriegen braucht", wishAnd: "und & + sowie", wishEnd: "ende schluss", wishFor: "für in im am an ans zu zum bei auf unter hinter", wishOf: "von",
		wishBreak: "oder wo dass aus über spiel spiele spiels jump bit pixel pixeln punkte prozent minuten sekunden stunden jahre spieler leute ist sind wie aber dann als", wishTotal: "insgesamt zusammen gibt", wishRest: "mal sekunde sekunden minute minuten tag"},
	common: "ich du mir mich es er sie wir soll sollen sollte will möchte bitte mach mache macht gib bau baue füge hinzu auch nicht so",
}, {
	nouns: map[string][2]string{
		"worlds":   {`monde|niveau|zone|univers`, `mondes|niveaux|zones`},
		"monsters": {`monstre|ennemi|créature|bête|méchant`, `monstres|ennemis|créatures|bêtes|méchants`},
		"weapons":  {`arme`, `armes`},
		"pickups":  {`objet à ramasser`, `(?:objets|choses) à (?:ramasser|collecter|récolter)|bonus|power-?ups`},
		"wares":    {`amélioration`, `(?:objets|choses|articles) à acheter|améliorations`},
		"bosses":   {`boss(?: final| de fin)?`, `boss finaux|bosses`},
	},
	numbers: `zéro un|une deux trois quatre cinq six|demi-douzaine sept huit neuf dix onze douze|douzaine treize quatorze quinze seize dix-sept dix-huit dix-neuf vingt vingt-et-un`,
	tens:    `trente quarante cinquante soixante soixante-dix quatre-vingts|quatre-vingt quatre-vingt-dix cent`,
	words: map[wishClass]string{
		wishArticle: "un une", wishNo: "sans aucun aucune pas", wishMany: "quelques plusieurs beaucoup", wishMore: "plus nouveau nouveaux nouvelle nouvelles autre autres encore supplémentaire supplémentaires différents différentes ajoute ajouter",
		wishThose: "le la les l ce cet cette ces premier première dernier dernière second deuxième mon ma mes notre nos prochain", wishOwn: "propre propres", wishHis: "son sa ses leur leurs", wishEach: "chacun chacune", wishEvery: "chaque", wishPer: "par /", wishAll: "tous toutes",
		wishWith: "avec", wishHas: "a ont ait aient possède", wishAnd: "et & + ainsi", wishEnd: "fin bout", wishFor: "pour dans à au aux en sous sur", wishOf: "de d du des",
		wishBreak: "ou où qui que jeu jeux pixel pixels bit points minutes secondes heures ans joueurs est sont comme mais", wishTotal: "tout total", wishRest: "fois seconde secondes minute jour"},
	common: "je tu moi me il elle nous vous veux voudrais fais fait faire mets crée créer stp svp aussi ne y s'il plaît",
}, {
	nouns: map[string][2]string{
		"worlds":   {`mundo|nivel|zona|fase`, `mundos|niveles|zonas|fases`},
		"monsters": {`monstruo|enemigo|criatura|bicho|bestia`, `monstruos|enemigos|criaturas|bichos|bestias`},
		"weapons":  {`arma`, `armas`},
		"pickups":  {`potenciador`, `(?:cosas|objetos) (?:para|que) (?:recoger|coleccionar)|potenciadores|power-?ups`},
		"wares":    {`mejora`, `(?:cosas|objetos|artículos) (?:para|que) comprar|mejoras`},
		"bosses":   {`(?:jefe|boss)(?: final)?|jefazo`, `jefes(?: finales)?|bosses`},
	},
	numbers: `cero uno|un|una dos tres cuatro cinco seis siete ocho nueve diez once doce|docena trece catorce quince dieciséis|dieciseis diecisiete dieciocho diecinueve veinte veintiuno|veintiún veintidós|veintidos veintitrés|veintitres veinticuatro`,
	tens:    `treinta cuarenta cincuenta sesenta setenta ochenta noventa cien|ciento`,
	words: map[wishClass]string{
		wishArticle: "un una otro otra", wishNo: "sin ningún ningun ninguna", wishMany: "unos unas algunos algunas varios varias muchos muchas", wishMore: "más mas nuevo nuevos nueva nuevas otros otras diferentes distintos distintas adicionales añade agrega",
		wishThose: "el la los las este esta estos estas ese esa esos esas primer primero primera segundo segunda último última mi mis nuestro nuestra", wishOwn: "propio propia propios propias", wishHis: "su sus", wishEvery: "cada", wishPer: "por /", wishAll: "todos todas ambos ambas",
		wishWith: "con", wishHas: "tiene tienen tenga tengan", wishAnd: "y e & +", wishEnd: "final fin", wishFor: "para en al a bajo", wishOf: "de del",
		wishBreak: "o donde que sobre juego juegos pixel píxeles pixeles bits puntos minutos segundos horas años jugadores es son como pero", wishTotal: "total hay", wishRest: "vez segundo segundos minuto día"},
	common: "yo tú me lo nos quiero quisiera haz hazme pon crea crear favor también se",
}, {
	nouns: map[string][2]string{
		"worlds":   {`mondo|livello|zona`, `mondi|livelli|zone`},
		"monsters": {`mostro|nemico|creatura|bestia`, `mostri|nemici|creature|bestie`},
		"weapons":  {`arma`, `armi`},
		"pickups":  {`potenziamento`, `(?:cose|oggetti) da (?:raccogliere|prendere)|potenziamenti|power-?ups`},
		"wares":    {`miglioramento`, `(?:cose|oggetti) da comprare|miglioramenti`},
		"bosses":   {`boss(?: finale)?`, `boss finali|bosses`},
	},
	numbers: `zero uno|un|una due tre quattro cinque sei sette otto nove dieci undici dodici|dozzina tredici quattordici quindici sedici diciassette diciotto diciannove venti ventuno ventidue ventitré|ventitre ventiquattro`,
	tens:    `trenta quaranta cinquanta sessanta settanta ottanta novanta cento`,
	words: map[wishClass]string{
		wishArticle: "un uno una", wishNo: "senza nessun nessuna", wishMany: "alcuni alcune molti molte parecchi", wishMore: "più nuovo nuovi nuova nuove altro altri altra altre diversi diverse aggiungi",
		wishThose: "il lo la i gli le l questo questa questi queste primo prima secondo seconda ultimo ultima mio mia miei nostro nostra", wishOwn: "proprio propria propri proprie", wishHis: "suo sua suoi sue loro", wishEach: "ognuno ognuna ciascuno ciascuna", wishEvery: "ogni", wishPer: "per /", wishAll: "tutti tutte entrambi entrambe",
		wishWith: "con", wishHas: "ha hanno abbia abbiano", wishAnd: "e ed & +", wishEnd: "fine", wishFor: "in nel nella alla al a sotto su", wishOf: "di del della",
		wishBreak: "o dove che gioco giochi pixel bit punti minuti secondi ore anni giocatori è sono come ma", wishTotal: "totale tutto", wishRest: "volta secondo secondi minuto giorno"},
	common: "io tu mi ci voglio vorrei fai fammi metti crea creare favore anche si",
}}

// wishPlayers are English words that people who play use in any language.
var wishPlayers = map[string][2]string{
	"worlds":   {`world|level|stage`, `worlds|levels|stages`},
	"monsters": {`monster|enemy|mob`, `monsters|enemies|mobs`},
	"weapons":  {`weapon|gun`, `weapons|guns|weapon types`},
}

// The shop has words of its own, and may be said of what one does there.
const wishShops = `shops?|stores?|merchants?|laden|läden|geschäfte?|boutiques?|magasins?|tiendas?|negozio|negozi`

var (
	gameShopRe = regexp.MustCompile(`(?i)\b(?:shops?|an? (?:\w+ )?store|merchants?|to buy|can buy|buy (?:things|stuff|upgrades)|spend (?:them|it|my|the|coins?|money|gold|points|what)` +
		`|(?-i:Laden)|(?:ein(?:en|em)?|de[nmr]) (?:\pL+ )?laden|geschäft|händler|zum kaufen|kaufen kann|boutique|magasin|marchand|acheter|tienda|mercader|comerciante|comprar|negozio|bottega|mercante|comprare)(?:$|[^\pL])`)
	gameAppStoreRe = regexp.MustCompile(`(?i)\b(?:app|play|web|steam) stores?\b`) // where games are sold, and not one in a game
	gameNoShopRe   = regexp.MustCompile(`\b(?:no|kein|sans|sin|senza) (?:` + wishShops + `)\b`)
	// in a game that's there it's what's missing: "there's no shop, add one"
	gameLacksShopRe = regexp.MustCompile(`(?:^|[^\pL])(?:there's|there is|is there|has|have|got|gibt(?: es)?|haben|hat|y a)(?: (?:still|yet|noch|bisher|encore|toujours))? (?:no|kein|sans) (?:` + wishShops + `)\b`)
)

// wishNot is how a language says that a game is to have no boss or no shop, with its word for "no" that the lexicon knows. Of
// all else a game has some in any case, and "I don't want monsters that shoot" says nothing of how many.
type wishNot struct {
	re *regexp.Regexp
	no string
}

var wishNots = func() (out []wishNot) {
	const what = `((?:(?:final|end|last|big|mini) )?boss(?:es|e|en)?(?: fights?| battles?| final)?|endgegner|jefes?(?: finales)?|` + wishShops + `)\b`
	for _, x := range [][4]string{ // who says so, the small words behind it, and what a second one is joined with
		{"no", `(?:(?:i|we) (?:really )?)?(?:don't|dont|do not) (?:really )?(?:want|need|like|add|put in|include)|(?:i|we) hate|there (?:shouldn't|should not|mustn't|must not|needn't) be|(?:there's |there is )?no need (?:for|of)|not (?:even )?(?:a|one) single|(?:leave out|leave away|forget|forget about)(?: the)?|without|no`, `an?|any|another|more|new`, `(?:or|nor)(?: an?| any)?`},
		{"kein", `kein(?:e|en|er)?|ohne`, `eine?n?|die|den`, `(?:oder|und)`},
		{"sans", `(?:(?:je|on|nous) )?(?:(?:ne |n')(?:\pL+ )?)?pas(?: besoin)?|sans|aucune?`, `de|des|une?|le|la|les`, `(?:ou|ni)(?: de| une?)?`},
		{"sin", `no (?:quiero|queremos|necesito|necesitamos|pongas|añadas|hacen? falta|me gustan?)|sin`, `una?|ningún|ninguna|el|la|los|las|más`, `(?:o|ni)(?: una?)?`},
		{"senza", `non (?:voglio|vogliamo|servono|serve|mettere|aggiungere|mi piacciono)|senza|nessun`, `uno?|un'|una|il|la|i|le|alcun`, `(?:o|né)(?: una?)?`},
	} {
		// "I don't want a boss that takes an hour", "… a boss in the first world": then there's to be another one
		out = append(out, wishNot{regexp.MustCompile(`\b(?:` + x[1] + `)(?: (?:` + x[2] + `))* ` + what + `(?: ` + x[3] + ` ` + what + `)?( (?:that|who|which|with|to|like|too|so|until|before|(?:in|for|after|at the end of) (?:the|every|each|all|world|level)|qui|que|che|der|die|das|mit|avec|con)\b)?`), x[0]})
	}
	return append(out, wishNot{regexp.MustCompile(`\b(?:an? |the )?` + what + `() (?:isn't|aren't|is not|are not)(?: really)? (?:needed|necessary|required|important|wanted)()`), "no"},
		wishNot{regexp.MustCompile(`\b(?:eine?n? )?` + what + `() (?:(?:ist|sind) nicht (?:nötig|notwendig|wichtig)|brauche?n? (?:ich|wir|es) nicht|will ich nicht|wollen wir nicht)()`), "kein"})
}()

// wishPlain is a message in small letters, with what nobody wants in words the lexicons know.
func wishPlain(message string) string {
	s := strings.ToLower(strings.NewReplacer("’", "'", "...", ",", "…", ",").Replace(message))
	for _, x := range wishNots {
		s = x.re.ReplaceAllStringFunc(s, func(said string) string {
			m := x.re.FindStringSubmatch(said)
			switch {
			case m == nil || m[3] != "":
				return said
			case m[2] != "":
				return x.no + " " + m[1] + " " + x.no + " " + m[2]
			}
			return x.no + " " + m[1]
		})
	}
	return s
}

// ---------- its words, one after another ----------

// wishWord is one word of the message, or a noun of several.
type wishWord struct {
	is   wishClass
	word string
	what string // of a noun
	n    int    // of a number
	many bool   // a noun that may be a plural
}

var wishWordRe = regexp.MustCompile(`[\pL\pN]+(?:-[\pL\pN]+)*|[,.;:!?()&+/\n]| [-–—] `)

// wishLexicon is a language's words, ready to be looked up.
type wishLexicon struct {
	nouns map[string][2]*regexp.Regexp
	any   *regexp.Regexp // any of the nouns
	class map[string]wishClass
	n     map[string]int
	rest  map[string]bool
	known map[string]bool // the common ones
}

var wishLexicons = func() (out []*wishLexicon) {
	for _, t := range wishTongues {
		x := &wishLexicon{nouns: map[string][2]*regexp.Regexp{}, class: map[string]wishClass{}, n: map[string]int{}, rest: map[string]bool{}, known: map[string]bool{}}
		for _, w := range strings.Fields(t.common) {
			x.known[w] = true
		}
		var all []string
		for what, forms := range t.nouns {
			if e := wishPlayers[what]; e[0] != "" {
				forms[0], forms[1] = forms[0]+"|"+e[0], forms[1]+"|"+e[1]
			}
			x.nouns[what] = [2]*regexp.Regexp{regexp.MustCompile(`^(?:` + forms[0] + `)$`), regexp.MustCompile(`^(?:` + forms[1] + `)$`)}
			all = append(all, forms[0], forms[1])
		}
		x.any = regexp.MustCompile(strings.Join(all, "|"))
		x.any.Longest() // "boss fights" isn't a boss
		for i, words := range strings.Fields(t.numbers) {
			for _, w := range strings.Split(words, "|") {
				x.class[w], x.n[w] = wishNumber, i
			}
		}
		for i, words := range strings.Fields(t.tens) {
			for _, w := range strings.Split(words, "|") {
				x.class[w], x.n[w] = wishNumber, 30+10*i
			}
		}
		for class, words := range t.words {
			for _, w := range strings.Fields(words) {
				switch {
				case class == wishRest:
					x.rest[w] = true
				case class == wishArticle || x.class[w] != wishNumber:
					x.class[w] = class
				}
			}
		}
		out = append(out, x)
	}
	return out
}()

// wishLetter is whether a letter or a digit stands before a place, or at it: then a match there is only a part of a word.
func wishLetter(s string, at int, before bool) bool {
	r, _ := utf8.DecodeRuneInString(s[at:])
	if before {
		r, _ = utf8.DecodeLastRuneInString(s[:at])
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// words takes a message apart (wishPlain), and says how many of its words the language knows.
func (x *wishLexicon) words(s string) (out []wishWord, known int) {
	plain := func(part string) {
		for _, w := range wishWordRe.FindAllString(part, -1) {
			t := wishWord{word: w}
			switch w {
			case ",", "(", " - ", " – ", " — ":
				t.is = wishComma
			case ":":
				t.is = wishColon
			case ".", ";", "!", "?", ")", "\n":
				t.is = wishStop
			default:
				tens, ones, _ := strings.Cut(w, "-") // twenty-four
				if c, ok := x.class[w]; ok {
					t.is, t.n = c, x.n[w]
					known++
				} else if wishTens(x.n[tens]) && x.n[ones] > 0 && x.n[ones] < 10 {
					t.is, t.n = wishNumber, x.n[tens]+x.n[ones]
					known++
				} else if v, ok := wishDigits(w); ok {
					t.is, t.n = wishNumber, v
				} else if x.known[w] {
					known++
				}
			}
			out = append(out, t)
		}
	}
	from := 0
	for from < len(s) {
		at := x.any.FindStringIndex(s[from:])
		if at == nil {
			break
		}
		a, b := from+at[0], from+at[1]
		if wishLetter(s, a, true) || wishLetter(s, b, false) { // inside another word, like the land in island
			for b < len(s) && wishLetter(s, b, false) {
				_, n := utf8.DecodeRuneInString(s[b:])
				b += n
			}
			plain(s[from:b])
			from = b
			continue
		}
		plain(s[from:a])
		t := wishWord{is: wishNoun, word: s[a:b]}
		for what, forms := range x.nouns {
			if one, many := forms[0].MatchString(t.word), forms[1].MatchString(t.word); one || many {
				t.what, t.many = what, many
			}
		}
		out = append(out, t)
		known++
		from = b
	}
	plain(s[from:])
	return out, known
}

// wishTens is whether a number may have another one behind it that belongs to it: twenty, thirty …
func wishTens(n int) bool { return n >= 20 && n < 100 && n%10 == 0 }

// wishTimes are the numbers that others count: two dozen, half a dozen.
var (
	wishTimes = map[string]int{"dozen": 12, "dutzend": 12, "douzaine": 12, "docena": 12, "dozzina": 12, "hundred": 100, "hundert": 100, "cent": 100}
	wishHalf  = map[string]bool{"half": true, "halbes": true, "halben": true, "halb": true, "demi": true, "media": true, "mezza": true}
)

// wishDigits is a number in digits. Of "3-4" it's the larger.
func wishDigits(w string) (int, bool) {
	if a, b, ok := strings.Cut(w, "-"); ok {
		if _, err := strconv.Atoi(a); err != nil {
			return 0, false
		}
		w = b
	}
	n, err := strconv.Atoi(w)
	return n, err == nil && n < 1000
}

// ---------- what they say ----------

// wishItem is a noun with what's said about how many of it.
type wishItem struct {
	at, from int // the noun's place, and where what belongs to it begins
	what     string
	n        int // -1: no number
	many     bool
	article  bool
	there    bool // "for the four worlds": they're there already
	known    bool // so it may be: "the two worlds", "world 2", or it's something else: a world map
	own      bool
	asked    bool // it's wanted, not only spoken of
	taken    bool // it was said of each world
}

// wishReader reads one message.
type wishReader struct {
	x     *wishLexicon
	w     []wishWord
	items []*wishItem
	of    map[int]*wishItem // by its noun's place
}

// behind is a number that stands behind its noun, as people write in a chat: "weapons, like 25 of them", "Monsters should be 12
// different ones". It has to end there: "monsters that take 3 hits" says nothing of how many.
func (r *wishReader) behind(at int) (int, bool) {
	if !r.w[at].many || slices.Contains([]wishClass{wishNumber, wishArticle, wishNo, wishPer, wishEach, wishEvery}, r.at(at-1).is) || r.at(at+1).is == wishNumber && r.goesOn(at+1) { // (levels 3 and 4)
		return 0, false
	}
	for i := at + 1; i <= at+8; i++ {
		w := r.at(i)
		switch w.is {
		case wishNoun, wishStop, wishAnd, wishEach, wishEvery, wishPer:
			return 0, false
		case wishNumber:
			for k := i + 1; ; k++ {
				switch c := r.at(k); {
				case slices.Contains([]wishClass{wishStop, wishComma, wishTotal, wishPer, wishAnd}, c.is), wishAcross[c.word]:
					return w.n, r.plainUntil(at, k)
				case c.is == wishMore, c.is == wishOf, slices.Contains([]string{"them", "those", "types", "kinds", "ones", "varieties", "or", "so", "max", "tops", "maybe", "unique", "sein", "geben"}, c.word):
				default:
					return 0, false
				}
			}
		}
	}
	return 0, false
}

// goesOn is whether another number stands behind one: "3 and 4", "3 to 5".
func (r *wishReader) goesOn(i int) bool {
	c := r.at(i + 1)
	return (c.is == wishAnd || c.is == wishComma || c.word == "to" || c.word == "bis") && r.at(i+2).is == wishNumber && r.at(i+3).is != wishNoun
}

// wishAcross is said of all the worlds together: "30 monsters across all six levels".
var wishAcross = map[string]bool{"across": true, "over": true, "spread": true, "scattered": true, "throughout": true, "verteilt": true, "über": true, "réparties": true, "répartis": true, "repartidos": true, "repartidas": true, "distribuiti": true}

// plainUntil is whether nobody else is named between two places.
func (r *wishReader) plainUntil(from, to int) bool {
	return !slices.ContainsFunc(r.w[from+1:to], func(w wishWord) bool { return w.is == wishNoun })
}

// wishFirstHalf is what makes the noun before it only the first half of a word: a monster hunter isn't a monster.
var wishFirstHalf = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("hunter slayer truck map music select design designer editor traveler traveller trainer tamer catcher killer builder maker name war tour record hunt trap cage egg party hub screen shop smith seller dealer upgrade lineup line-up roster crew team") {
		m[w] = true
	}
	return m
}()

// at is the word at a place, and the end of a sentence beyond both ends.
func (r *wishReader) at(i int) wishWord {
	if i < 0 || i >= len(r.w) {
		return wishWord{is: wishStop}
	}
	return r.w[i]
}

// readAsks reads what a message asks for. more: for a game that's there, where "a world" is one more. In a new one "a robot in
// a frozen world" says where it plays, and not that there's to be one.
func readAsks(message string, more bool) (a gameAsks) {
	message = truncate(message, 20000)
	plain := wishPlain(message)
	a = gameAsks{n: map[string]int{}, each: map[string]int{}, alone: map[string]bool{}, several: map[string]bool{}, whole: map[string]bool{}, named: map[string]int{},
		shop: gameShopRe.MatchString(gameAppStoreRe.ReplaceAllString(message, "")) && (!gameNoShopRe.MatchString(plain) || more && gameLacksShopRe.MatchString(plain))}
	r := &wishReader{of: map[int]*wishItem{}}
	most := -1
	for _, x := range wishLexicons {
		if w, known := x.words(plain); known > most {
			most, r.w, r.x = known, w, x
		}
	}
	strange := r.strange(most)
	for i, w := range r.w {
		if w.is == wishNoun && r.at(i+1).is != wishNoun { // the world of "world bosses" isn't one
			t := r.count(i)
			r.items, r.of[i] = append(r.items, t), t
		}
	}
	if more {
		r.lone()
	}
	for i := range r.w {
		r.eachAt(i, &a, more)
	}
	a.open = strange || r.left()
	var last *wishItem
	row := 0                // how many more of the last kind stand in the row it ends: a dark world, a world of notes and a world of ice
	was := map[string]int{} // the number before, of each kind
	has := map[string]bool{}
	for _, t := range r.items {
		for k := t.at + 1; more && t.what == "worlds" && r.at(k).is == wishNumber && r.at(k+1).is != wishNoun; k += 2 { // add worlds 3 and 4
			if a.upTo = max(a.upTo, r.at(k).n); !r.goesOn(k) {
				break
			}
		}
		tells := more && r.has(t)
		there := more && (t.there || t.known && !r.adds(t)) || tells
		if has[t.what] = has[t.what] || there && t.n > 0; more && !t.known && !t.there && !t.taken && (!tells || t.n <= 0) { // boss for world 1 please
			a.named[t.what] = map[bool]int{true: -1, false: 1}[t.many]
		}
		if t.taken || !t.asked || there || t.article && !more && t.what != "bosses" && !r.counted(t) { // "a hero with a gun in a frozen world"
			continue
		}
		joined := false
		if last != nil && last.what == t.what && last.n > 0 && t.n > 0 && r.joined(last, t, wishAnd) { // three of ice and two of fire
			t.n += last.n + row
			row, joined = 0, true
		} else if last != nil && last.what == t.what && last.n == 1 && t.n == 1 && r.joined(last, t, wishComma) {
			row++
		} else {
			row = 0
		}
		if t.n < 0 && t.own && !t.many { // its own boss
			t.n = 1
		}
		if n, ok := a.n[t.what]; !ok || t.n > n {
			a.n[t.what] = t.n
		}
		if n := was[t.what]; n > 1 && t.n > 1 && n != t.n && !joined { // three monsters here, five there; or twenty to be killed
			a.several[t.what], a.open = true, true
		}
		if was[t.what] = max(t.n, 0); more && t.n > 0 {
			a.whole[t.what] = r.whole(t, has[t.what])
		}
		last = t
	}
	for i, w := range r.w { // five monsters in the first world, and six in the second
		if w.is != wishNumber || w.n < 2 || r.read(i) || r.at(i-1).is == wishNoun || !slices.Contains([]wishClass{wishStop, wishComma, wishAnd, wishFor}, r.at(i+1).is) {
			continue
		}
		if who := r.whose(i); a.n[who] > 1 {
			a.several[who], a.open = true, true
		}
	}
	if a.n["worlds"] > 0 && !a.whole["worlds"] { // three more worlds, with nine monsters in total: that's for the new ones
		clear(a.whole)
	}
	if more && a.nothing() { // "put three dragons into the second world": somebody else may know what that is
		if a.open = true; !strange {
			a.other = r.other()
		}
	}
	return a
}

// counted is whether something with "a" stands in a row with something that has a number: "three monsters and a weapon".
func (r *wishReader) counted(t *wishItem) bool {
	beside := func(a, b *wishItem) bool {
		return b.from > a.at+1 && !slices.ContainsFunc(r.w[a.at+1:b.from], func(w wishWord) bool { return w.is != wishAnd && w.is != wishComma })
	}
	i := slices.Index(r.items, t)
	for k := i; k > 0 && beside(r.items[k-1], r.items[k]); k-- {
		if x := r.items[k-1]; x.n >= 0 && !x.article {
			return true
		}
	}
	for k := i; k+1 < len(r.items) && beside(r.items[k], r.items[k+1]); k++ {
		if x := r.items[k+1]; x.n >= 0 && !x.article {
			return true
		}
	}
	return false
}

// strange is whether it's in a language the program doesn't know, by how many of its words it does.
func (r *wishReader) strange(known int) bool {
	words := 0
	for _, w := range r.w {
		if c, _ := utf8.DecodeRuneInString(w.word); !unicode.IsLetter(c) {
			continue
		}
		if words++; slices.Contains([]string{"pixel", "art", "game", "boss", "bit", "shop", "level", "retro"}, w.word) { // people say that everywhere
			words, known = words-1, known-map[bool]int{true: 1}[w.is != wishOther]
		}
	}
	return words >= 3 && known*5 < words*2
}

// read is whether a number belongs to one of the things.
func (r *wishReader) read(i int) bool {
	return slices.ContainsFunc(r.items, func(t *wishItem) bool { return t.from <= i && i <= t.at+8 && t.n == r.w[i].n })
}

// left is whether a number in digits was read by nobody, and may have been meant.
func (r *wishReader) left() bool {
	for i, w := range r.w {
		if n, err := strconv.Atoi(w.word); err != nil || n < 2 || n > 60 || r.read(i) {
			continue
		}
		if c := r.at(i + 1); c.is == wishBreak || slices.Contains([]string{"-", "fps", "frames", "px", "hp", "colors", "colours", "min", "%"}, c.word) || r.at(i-1).is == wishNoun || strings.HasPrefix(c.word, "bit") {
			continue
		}
		return true
	}
	return false
}

// gameCountsOf is what a model read out of a message (gameCountForm).
func gameCountsOf(v any) gameAsks {
	a := gameAsks{n: map[string]int{}, each: map[string]int{}}
	m, _ := v.(map[string]any)
	one, _ := m["in each world"].(map[string]any)
	for _, what := range []string{"worlds", "monsters", "weapons", "bosses"} {
		if n, ok := gameNumber(m[what]); ok && n >= 1 && n < 1000 {
			a.n[what] = int(n)
		}
		if n, ok := gameNumber(one[what]); ok && n >= 1 && n < 100 && what != "worlds" {
			a.each[what] = int(n)
		}
	}
	return a
}

// heard takes the numbers that models read out of it, where the program found none and those who were asked agree. Whether
// there's anything new.
func (a *gameAsks) heard(said []gameAsks) (news bool) {
	agreed := func(of func(gameAsks) map[string]int, what string) int {
		n := 0
		for i, s := range said {
			if x := of(s)[what]; i > 0 && x != n {
				return 0
			} else {
				n = x
			}
		}
		return n
	}
	for _, what := range []string{"worlds", "monsters", "weapons", "bosses"} {
		if (a.n[what] > 0 || a.each[what] > 0) && !a.several[what] {
			continue
		}
		if n := agreed(func(s gameAsks) map[string]int { return s.each }, what); n > 0 {
			a.each[what], news = n, true
			delete(a.n, what)
		} else if n := agreed(func(s gameAsks) map[string]int { return s.n }, what); n > 0 {
			a.n[what], news = n, true
		}
	}
	return news
}

// lone finds what stands by itself for what was named last: "I have three worlds. Add 4 more", "add another one with five
// monsters", "add a third", "give me two new ones", "more of them".
func (r *wishReader) lone() {
	for i, w := range r.w {
		n, one := max(1, w.n), w.is == wishNumber && r.at(i-1).word == "another" // what it stands for by itself, whatever is before it
		switch {
		case w.is == wishNumber:
		case w.is == wishArticle && (w.word == "another" || r.at(i-1).is == wishMore || wishOrdinals[r.at(i+1).word]):
			one = true
		case w.word == "more" && r.at(i+1).is == wishOf && r.at(i+2).word == "them" && r.at(i-1).is != wishNumber:
			n, one = -1, true
		default:
			continue
		}
		if slices.ContainsFunc(r.items, func(t *wishItem) bool { return !t.known && t.from <= i && i <= t.at+8 && t.n == w.n }) {
			continue
		}
		k, them := i+1, false
		for x := r.at(k); x.is == wishMore || one && wishOrdinals[x.word] || r.at(k+1).word == "ones" || slices.Contains([]string{"de", "in", "of", "them", "one", "ones", "it", "just", "like", "please", "bitte"}, x.word); x = r.at(k) {
			them = them || x.word == "them" || x.word == "ones"
			k++
		}
		b := i - 1
		for slices.Contains([]string{"like", "maybe", "just", "about", "me", "noch", "encore", "ancora"}, r.at(b).word) {
			b--
		}
		who, ends := r.whose(i), slices.Contains([]wishClass{wishStop, wishComma, wishAnd}, r.at(k).is) || them || one && r.at(k).is == wishWith
		if who == "" || !ends || !one && r.at(i+1).is != wishMore && r.at(b).word != "add" && r.at(b).word != "adding" {
			continue
		}
		t := &wishItem{at: i, from: i, what: who, n: n, asked: true}
		at := slices.IndexFunc(r.items, func(x *wishItem) bool { return x.at > i })
		if at < 0 {
			at = len(r.items)
		}
		r.items = slices.Insert(r.items, at, t)
	}
}

// wishOrdinals make "a" one more ("a second weapon"), and "every world" one of so many ("in every second world").
var wishOrdinals = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("second third fourth fifth zweite zweiten zweites dritte dritten drittes vierte vierten deuxième troisième quatrième segundo segunda tercer tercero tercera secondo seconda terzo terza quarto quarta") {
		m[w] = true
	}
	return m
}()

// Said of the game that's there, and what makes a wish of it after all.
var (
	wishHasRe  = regexp.MustCompile(`(?:^| )(?:(?:i|we|it|game|there|one) (?:now |already |currently |only |just )?(?:have|has|had|are|is|got)|i ve|already|right now|currently|so far|at the moment|until now|schon|bereits|bisher|momentan|aktuell|(?:ich|wir) haben?|spiel hat|déjà|actuellement|il y a|j ai|jeu a|tengo|tenemos|juego tiene|ya hay|actualmente|ho|abbiamo|gioco ha|già|attualmente)(?: |$)`)
	wishWantRe = regexp.MustCompile(`(?:^| )(?:(?:can|could|may) (?:i|we)|want|wants|need|needs|add|adding|should|would|make|give|put|must|let|please|pls|plz|more|new|will|möchte|soll|sollen|brauche|füge|mach|gib|bau|bitte|noch|weitere|neue|veux|voudrais|ajoute|ajouter|faut|encore|quiero|quisiera|añade|agrega|pon|más|voglio|vorrei|aggiungi|metti|ancora)(?: |$)`)
)

// clause is what's said around a thing, up to the next comma or "and". wide: also over the "and".
func (r *wishReader) clause(t *wishItem, wide bool) string {
	ends := func(i int) bool {
		c := r.at(i)
		return slices.Contains([]wishClass{wishStop, wishComma, wishColon}, c.is) || !wide && c.is == wishAnd || c.word == "but" || c.word == "aber"
	}
	a, b := t.from-1, t.at+1
	for !ends(a) {
		a--
	}
	for !ends(b) {
		b++
	}
	var s []string
	for _, w := range r.w[a+1 : b] {
		s = append(s, w.word)
	}
	return strings.Join(s, " ")
}

// has is whether it's only said that the game has it: "my game has five weapons right now".
func (r *wishReader) has(t *wishItem) bool {
	said := r.clause(t, false)
	return wishHasRe.MatchString(said) && !wishWantRe.MatchString(said)
}

var (
	wishAddRe  = regexp.MustCompile(`(?:^| )(?:add|adding|füge|hinzu|dazu|ajoute[rz]?|añade|agrega|aggiungi)(?: |$)`)
	wishMoreRe = regexp.MustCompile(`(?:^| )(?:add|adding|more|new|another|longer|extra|additional|further|füge|hinzu|dazu|noch|mehr|neue[nrs]?|weitere[nrs]?|ajoute[rz]?|plus|encore|nouve(?:au|aux|lles?)|añade|agrega|más|otr[oa]s?|nuev[oa]s?|aggiungi|più|ancora|altr[oaie]|nuov[oaie])(?: |$)`)
	wishAllRe  = regexp.MustCompile(`(?:^| )(?:in total|in all|total|altogether|all together|overall|(?:it|game) (?:to|should|must) have|make it(?: at least)? (?:\d+|two|three|four|five|six|seven|eight|nine|ten|twelve)|instead of (?:only |just )?(?:\d+|one|two|three|four|five|six)|insgesamt|statt (?:nur )?(?:\d+|einer?|zwei|drei|vier|fünf)|en tout|au total|au lieu de (?:\d+|une?|deux|trois|quatre)|en total|en vez de (?:\d+|una?|dos|tres|cuatro)|in totale|in tutto|invece di (?:\d+|una?|due|tre|quattro))(?: |$)`)
)

// adds is whether something is to be added where a thing is named.
func (r *wishReader) adds(t *wishItem) bool { return wishAddRe.MatchString(r.clause(t, false)) }

// whole is whether a number is how many there are to be in the end: "four worlds in total", "five worlds instead of two", or
// "I want five worlds" once it was said how many there are.
func (r *wishReader) whole(t *wishItem, told bool) bool {
	if not := r.at(t.at + 2).word; r.at(t.at+1).is == wishComma && r.at(t.at+3).is == wishNumber && slices.Contains([]string{"not", "nicht", "pas", "no", "non"}, not) { // five worlds, not two
		return true
	}
	for _, wide := range []bool{false, true} {
		if said := r.clause(t, wide); (told || wishAllRe.MatchString(said)) && !wishMoreRe.MatchString(said) {
			return true
		}
	}
	return false
}

// wishAny is what somebody says who wants more of all, or all of it larger.
var wishAny = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`stuff thing things content something anything everything whatever fun life variety action adventure adventures ideas places surprise surprises depth gameplay bigger larger longer deeper richer better exciting interesting
 sachen dinge zeug inhalt etwas irgendwas alles davon drin rein abwechslung ideen größer länger tiefer besser umfangreicher spannender
 choses contenu tout idées grand grande long longue profond riche cosas contenido algo todo ideas grande largo larga profundo rico cose contenuti tutto idee lungo lunga profondo ricco`) {
		m[w] = true
	}
	return m
}()

// other is what a message wants that isn't one of the kinds there can be more of: "add a double jump", "I'd like more music". ""
// when it names nothing, or all of it is to grow: "add more stuff", "make it deeper".
func (r *wishReader) other() string {
	for i, w := range r.w {
		if w.is != wishMore && !slices.Contains([]string{"want", "need", "put", "give", "möchte", "hätte", "brauche", "veux", "voudrais", "quiero", "quisiera", "voglio", "vorrei"}, w.word) && !(w.word == "like" && slices.Contains([]string{"d", "would"}, r.at(i-1).word)) {
			continue
		}
		k := i + 1
		for slices.Contains([]wishClass{wishMore, wishMany, wishNumber, wishArticle, wishThose, wishHis, wishOwn}, r.at(k).is) {
			k++
		}
		if x := r.at(k); x.is == wishOther && !r.x.known[x.word] && !wishAny[x.word] || x.is == wishNoun && r.of[k] != nil && r.of[k].known && r.at(k+1).is != wishNumber { // a world map
			return x.word
		}
	}
	return ""
}

// joined is whether two things of a kind stand in one row: "a boss at the end of the first and a larger boss for the last".
func (r *wishReader) joined(a, b *wishItem, by wishClass) bool {
	return b.from > a.at+1 && r.w[b.from-1].is == by && !slices.ContainsFunc(r.w[a.at:b.at], func(w wishWord) bool { return w.is == wishStop || w.is == wishColon })
}

// count reads backwards from a noun: how many of it, and whether they're wanted at all.
func (r *wishReader) count(at int) *wishItem {
	t := &wishItem{at: at, from: at, what: r.w[at].what, n: -1, many: r.w[at].many}
	if n, ok := r.listed(at); ok { // Monsters: 12
		t.n, t.asked = n, true
		return t
	}
	if n, ok := r.behind(at); ok { // weapons: like 25 of them
		t.n, t.asked = n, true
		return t
	}
	if r.at(at+1).is == wishNumber || !t.many && wishFirstHalf[strings.TrimSuffix(r.at(at+1).word, "s")] || strings.HasPrefix(r.w[at].word, "level") && r.at(at-1).word == "difficulty" { // worlds 2 and 3, a monster hunter
		t.known = true
		return t
	}
	some, few := false, false
	over := func(plural bool) *wishItem {
		t.asked = t.asked || some || plural && t.many && !t.own
		return t
	}
	for i := at - 1; i >= 0 && i >= at-7; i-- {
		w := r.w[i]
		switch w.is {
		case wishNumber, wishArticle:
			if times, b := wishTimes[w.word], r.at(i-1); times > 0 && b.is == wishNumber && b.n > 1 { // two dozen
				w.n, i = times*b.n, i-1
			} else if times > 0 && (wishHalf[b.word] || b.is == wishArticle && wishHalf[r.at(i-2).word]) { // half a dozen
				w.n, i = times/2, i-1-map[bool]int{true: 1}[b.is == wishArticle]
			} else if w.is == wishNumber && w.n > 0 && w.n < 10 && b.is == wishNumber && wishTens(b.n) && b.word > "9" { // twenty four
				w.n, i = b.n+w.n, i-1
			}
			t.from = i
			if w.is == wishArticle {
				if few || some && t.many && !strings.Contains(r.w[at].word, " ") { // a few monsters
					t.asked = true
					return t
				}
				if r.at(i-1).is == wishNo { // without a boss
					t.n, t.asked, t.from = 0, true, i-1
					return t
				}
				w.n = 1
				t.article = !some && !slices.Contains([]string{"another", "otro", "otra"}, w.word) && !slices.Contains([]string{"nur", "bloß", "just", "only", "seulement", "solo", "sólo", "soltanto"}, r.at(i-1).word)
			}
			t.n, t.asked = w.n, true
			// "a boss for the four worlds", "all six levels"; but "add these two worlds", and "the two new ones"
			k, those, fresh := i-1, false, some
			for ; r.at(k).is == wishMore || r.at(k).is == wishThose; k-- {
				those, fresh = those || r.at(k).is == wishThose, fresh || r.at(k).is == wishMore
			}
			t.there = r.at(k).is == wishAll || those && slices.Contains([]wishClass{wishOf, wishFor, wishEnd}, r.at(k).is)
			t.known = those && !fresh
			return t
		case wishNo:
			t.n, t.asked, t.from = 0, true, i
			return t
		case wishMany:
			few, some, t.from = true, true, i
		case wishMore:
			if some, t.from = true, i; w.word == "other" && r.at(i-1).is == wishEvery {
				t.known = true
				return t
			}
		case wishOwn:
			t.own, t.asked, t.from = true, true, i
		case wishHis:
			t.own, t.from = true, i
		case wishOf: // "five kinds of monsters", "a couple of", "lots of": what's before it counts
			b := r.at(i - 1)
			if slices.Contains([]string{"kinds", "types", "sorts", "arten", "sorten", "tipos", "tipi"}, b.word) {
				i--
			} else if b.is != wishNumber && b.is != wishMany {
				return over(false)
			}
		case wishNoun: // three world bosses
			if i != at-1 {
				return over(true)
			}
			t.from = i
		case wishOther, wishTotal: // (36 total enemies)
			t.from = i
		case wishThose: // the new worlds; but a second weapon is one more
			if t.known = r.at(i-1).is != wishArticle; !t.known {
				t.n, t.asked, t.article, t.from = 1, true, true, i-1
			}
			return t
		case wishAll: // all monsters
			t.there = i == at-1
			return over(true)
		default: // something else began before it
			return over(true)
		}
	}
	return over(true)
}

// numbered is whether it stands before a noun already how many there are, and not of the noun before it: "Worlds: 4 Monsters: 12".
func (r *wishReader) numbered(at int) bool {
	for i := at - 1; i >= at-7; i-- {
		switch r.at(i).is {
		case wishNumber:
			return r.at(i-1).is != wishColon
		case wishArticle, wishMany, wishNo:
			return true
		case wishOther, wishMore, wishOf, wishOwn, wishHis:
		default:
			return false
		}
	}
	return false
}

// listed is how many stand behind a noun's colon: "Monsters: 12", or as many as a list there has: "Monsters: two slimes, three
// bats and a dragon", "Worlds: one in the forest and one in space". Of "3 worlds: one in the forest …" it's said already.
func (r *wishReader) listed(at int) (n int, ok bool) {
	if r.at(at+1).is != wishColon || r.at(at+2).is != wishNumber || r.numbered(at) {
		return 0, false
	}
	of := r.at(at + 3).is // what the first one is followed by: a thing, or where it is
	if n = r.at(at + 2).n; of != wishOther && of != wishFor || wishKinds[r.at(at+3).word] || wishKinds[r.at(at+4).word] {
		return n, true
	}
	for i := at + 3; r.at(i).is != wishStop && r.at(i).is != wishColon && (r.at(i).is != wishNoun || r.at(i).what == "worlds"); i++ {
		if w, b := r.at(i), r.at(i-1).is; (w.is == wishNumber || w.is == wishArticle && of == wishOther) && (b == wishComma || b == wishAnd) && r.at(i+1).is == of {
			n += max(1, w.n)
		}
	}
	return n, true
}

// wishKinds are the words that only say again what a number counts.
var wishKinds = map[string]bool{"type": true, "types": true, "kind": true, "kinds": true, "sort": true, "sorts": true, "one": true, "ones": true, "them": true, "varieties": true, "unique": true, "max": true, "tops": true, "maybe": true,
	"arten": true, "sorten": true, "typen": true, "stück": true, "davon": true, "sortes": true, "tipos": true, "tipi": true}

// eachAt reads what's said of each world where such a word stands.
func (r *wishReader) eachAt(e int, a *gameAsks, more bool) {
	is := r.w[e].is
	if is != wishEach && is != wishEvery && is != wishPer && is != wishAll || slices.Contains([]string{"not", "nicht", "pas", "non"}, r.at(e-1).word) {
		return
	}
	// each world, each of the new worlds, all six levels; or each by itself, each one, each of them
	end, world, fresh, some := e, false, false, false
	for i := e + 1; i <= e+5; i++ {
		w := r.at(i)
		if w.is == wishNoun {
			if w.what != "worlds" && !some || is == wishEvery && r.at(i-1).is == wishNumber && r.at(i-1).n > 1 || wishOrdinals[r.at(i-1).word] || r.at(i-1).word == "other" { // each monster; a boss every 3 levels, or in every second one
				return
			}
			if w.what == "worlds" { // (else: each a boss, je drei Monster)
				end, world = i, true
				k := i - 1
				for r.at(k).is == wishMore {
					k--
				}
				if b := r.at(k); b.is == wishNumber && b.n > 1 && is != wishPer && (fresh || !more) { // a boss in all six levels
					a.n["worlds"] = max(a.n["worlds"], b.n)
				}
			}
			break
		}
		fresh, some = fresh || w.is == wishMore, some || w.is == wishNumber || w.is == wishArticle
		if is == wishPer || !slices.Contains([]wishClass{wishOther, wishMore, wishOf, wishThose, wishNumber, wishArticle}, w.is) {
			break
		}
	}
	if !world {
		one := false
		for i := e + 1; slices.Contains([]string{"one", "single", "of", "them", "these", "those", "davon", "uno", "una", "d", "eux", "elles", "de", "ellos", "ellas", "di", "loro"}, r.at(i).word); i++ {
			end, one = i, true
		}
		next, before := r.at(end+1), r.at(e-1)
		switch {
		case is == wishPer, is == wishEvery && !one, slices.ContainsFunc(wishLexicons, func(x *wishLexicon) bool { return x.rest[next.word] }):
			return
		case is == wishAll && next.is != wishWith && next.is != wishHas && next.is != wishEnd && before.is != wishOf && before.is != wishFor: // all in pixel art
			return
		case !one && r.w[e].word == "all" && before.is == wishFor && (r.of[e-2] == nil || !r.of[e-2].article): // six monsters in all; but "with a boss in all"
			return
		}
	}
	var items []*wishItem
	if is == wishPer && !slices.Contains([]wishClass{wishStop, wishComma, wishAnd, wishColon}, r.at(e-1).is) { // "one per world so 3 bosses": it's about what's before it
		items = r.before(e, world)
	}
	alone := true // else it heads a list that may go on with what's for all worlds together
	if len(items) == 0 {
		items = r.after(e, end, world, false)
		alone = world || len(items) < 2
	}
	if len(items) == 0 {
		items = r.before(e, world)
	}
	if len(items) == 0 && world && r.begins(e) {
		items = r.after(e, end, world, true)
	}
	for _, t := range items {
		n := t.n
		if n < 0 && (t.what == "bosses" || t.own && !t.many) {
			n = 1
		}
		if n == 0 {
			continue
		}
		t.taken = true
		if was, ok := a.each[t.what]; !ok || n > was {
			a.each[t.what] = n
		}
		a.all, a.alone[t.what] = a.all || world && !fresh, a.alone[t.what] || alone
	}
}

// begins is whether that "each world" begins a part of the sentence: "in every world, three monsters". In "coins in every world,
// three weapons" it's said of the coins.
func (r *wishReader) begins(e int) bool {
	i := e - 1
	for slices.Contains([]wishClass{wishFor, wishOf, wishEnd, wishThose}, r.at(i).is) {
		i--
	}
	return slices.Contains([]wishClass{wishStop, wishComma, wishColon, wishAnd}, r.at(i).is)
}

// whose is the last thing that was named before a place: whom "each" is about.
func (r *wishReader) whose(at int) string {
	who := ""
	for _, t := range r.items {
		if t.at < at {
			who = t.what
		}
	}
	return who
}

// after is what follows: "each with three monsters, a weapon and a boss". The row ends with what comes after its "and".
// wide: also behind a comma, as in "In every world, three monsters".
func (r *wishReader) after(e, end int, world, wide bool) (items []*wishItem) {
	and, comma, has, closed := false, false, false, false
	defer func() { // "two worlds, each with a boss, six monsters, three weapons and a shop": six are for both
		if !closed && len(items) > 1 {
			items = append(items[:1:1], slices.DeleteFunc(slices.Clone(items[1:]), func(t *wishItem) bool { return t.n > 1 })...)
		}
	}()
	for i := end + 1; i < len(r.w); i++ {
		w := r.w[i]
		switch w.is {
		case wishNoun:
			t := r.of[i]
			switch {
			case t == nil: // the first half of "world bosses"
				continue
			case w.what == "worlds", len(items) > 0 && !and && !comma, len(items) == 0 && comma && !wide && !t.own && !has:
				return items
			case !world && w.what != "bosses" && r.whose(e) != "worlds" && r.whose(e) != "": // twelve monsters, each with its own weapon
				return items
			}
			for k := i + 1; k < i+4; k++ { // and ten monsters in all
				if c := r.at(k).is; c == wishTotal || c == wishAll {
					return items
				} else if c != wishFor {
					break
				}
			}
			if t.what != "wares" && (t.asked || t.own || t.what == "bosses") && (t.what != "pickups" || t.n > 0) {
				if items = append(items, t); and && len(items) > 1 {
					closed = true
					return items
				}
			}
			and, comma = false, false
		case wishAnd:
			if i == end+1 || r.w[i-1].is == wishComma && len(items) == 1 && !r.itsAhead(i, true) { // a boss at the end of each, and ten monsters
				return items
			}
			if wishNewClause[r.at(i+1).word] { // and I want six bosses
				return items
			}
			and = true
		case wishComma:
			if len(items) == 0 && !wide && (i == end+1 || !has && !r.itsAhead(i, false)) {
				return items
			}
			comma = true
		case wishTotal:
			if i > end+1 { // (in every world there are three)
				return items
			}
		case wishStop, wishEach, wishEvery, wishPer:
			return items
		case wishHas: // every world gets a look of its own, three monsters and a boss
			has = has || len(items) == 0 && !comma
		}
	}
	return items
}

// wishNewClause is who begins another sentence behind an "and".
var wishNewClause = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("i we you it they there then ich wir du man es sie dann je on nous vous yo quiero queremos io voglio vorrei") {
		m[w] = true
	}
	return m
}()

// itsAhead is whether the next part of the sentence goes on with what's each world's own: "its own monsters", and with far
// also "a boss at its end".
func (r *wishReader) itsAhead(at int, far bool) bool {
	for i := at + 1; ; i++ {
		switch c := r.at(i).is; {
		case c == wishOwn, c == wishHis:
			return true
		case c == wishComma, c == wishStop, c == wishNoun && !far:
			return false
		}
	}
}

// before is what went before: "a boss at the end of each", "three monsters and a boss in every world", "with three monsters,
// a weapon and a boss each".
func (r *wishReader) before(e int, world bool) (items []*wishItem) {
	at, ends := e-1, false
	for ; r.at(at).is != wishNoun; at-- {
		if c := r.at(at); c.is == wishStop || r.w[e].is == wishAll && (c.is == wishTotal || wishAcross[c.word]) { // 30 across all six worlds
			return nil
		}
		ends = ends || r.at(at).is == wishEnd
	}
	t, close := r.of[at], at == e-1
	if t == nil || t.what == "worlds" || t.what == "wares" || !t.asked && t.what != "bosses" {
		return nil
	}
	for i := e - 1; i > at; i-- { // what stands nearer to it counts: "four bosses, one for each world"
		if c := r.w[i].is; c == wishNumber || c == wishArticle {
			if t.n > 0 && !t.article && r.w[i].n > t.n { // six monsters, twenty of them in each world: there are six kinds
				return nil
			}
			for _, w := range r.w[i+1 : e] {
				if !wishKinds[w.word] && !slices.Contains([]wishClass{wishFor, wishOf, wishEnd, wishThose, wishMore}, w.is) { // twelve monsters and a shop after each world
					return nil
				}
			}
			t.n = max(1, r.w[i].n)
			return append(items, t)
		}
	}
	if !ends && slices.ContainsFunc(r.w[at+1:e], func(w wishWord) bool { return w.is == wishComma }) { // six bosses in all, and per world …
		return nil
	}
	items = append(items, t)
	// the row it stands in: all of it when "each" stands right behind it, else what an "and" joins
	for first := t.from - 1; !ends && (r.at(first).is == wishAnd || close && r.at(first).is == wishComma); {
		k := first - 1
		if close && r.at(k).is == wishComma {
			k--
		}
		o := r.of[k]
		if o == nil || o.what == "worlds" || !o.asked {
			break
		}
		items, first = append(items, o), o.from-1
	}
	if first := items[len(items)-1].from; close && !world && r.at(first-1).is == wishWith { // two worlds with three monsters each; but not three monsters with two weapons each
		if who := r.whose(first); who != "worlds" && who != "" {
			return nil
		}
	}
	return items
}

// inWords is for the tests and the log.
func (a gameAsks) inWords() string {
	var all, each []string
	for _, what := range []string{"worlds", "monsters", "weapons", "pickups", "wares", "bosses"} {
		if n, ok := a.n[what]; ok {
			all = append(all, fmt.Sprintf("%s %d", what, n))
		}
		if n, ok := a.each[what]; ok {
			each = append(each, fmt.Sprintf("%s %d", what, n))
		}
	}
	if len(each) > 0 {
		all = append(all, map[bool]string{true: "every world: ", false: "each: "}[a.all]+strings.Join(each, ", "))
	}
	if a.shop {
		all = append(all, "shop")
	}
	return strings.Join(all, "; ")
}
