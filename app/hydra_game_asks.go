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
// and how they stand together, and passes over all the others. What it finds no number for, the models are asked (asked, in
// hydra_game.go).

// gameAsks is what a message asks for. What isn't in a map isn't spoken of, or only in passing ("the monsters").
type gameAsks struct {
	n    map[string]int // worlds, monsters, weapons, pickups, wares, bosses: how many in all, -1 without a number
	each map[string]int // and how many for each world, -1 for "its own monsters"
	all  bool           // each world is every one, and not only those that are new
	shop bool
	open bool // there may be numbers in it that a program can't read: another language, or words of its own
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
	numbers: `zero one|single two|couple|pair three four five six seven eight nine ten eleven twelve|dozen thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty`,
	words: map[wishClass]string{
		wishArticle: "a an another", wishNo: "no without", wishMany: "few several many some lots lot plenty bunch various multiple loads tons", wishMore: "more new extra additional other different further add adding",
		wishThose: "the this that these those my your our first second third last next", wishOwn: "own", wishHis: "its their his her", wishEach: "each", wishEvery: "every", wishPer: "per /", wishAll: "all both",
		wishWith: "with having including", wishHas: "has have gets get getting needs need got contains features includes include brings", wishAnd: "and & + plus", wishEnd: "end ends ending finish", wishFor: "for in at inside within to into on under behind", wishOf: "of",
		wishBreak: "or where that which who from about by x game games platformer bit bits pixel pixels point points percent minute minutes second seconds hour hours years year player players people art are is like but then than as",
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
	numbers: `null eins zwei|zwo|beiden drei vier fünf|fuenf sechs sieben acht neun zehn elf zwölf|zwoelf|dutzend dreizehn vierzehn fünfzehn sechzehn siebzehn achtzehn neunzehn zwanzig`,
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
	numbers: `zéro un|une deux trois quatre cinq six sept huit neuf dix onze douze|douzaine treize quatorze quinze seize dix-sept dix-huit dix-neuf vingt`,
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
	numbers: `cero uno|un|una dos tres cuatro cinco seis siete ocho nueve diez once doce|docena trece catorce quince dieciséis|dieciseis diecisiete dieciocho diecinueve veinte`,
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
	numbers: `zero uno|un|una due tre quattro cinque sei sette otto nove dieci undici dodici|dozzina tredici quattordici quindici sedici diciassette diciotto diciannove venti`,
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
var (
	gameShopRe = regexp.MustCompile(`(?i)\b(?:shops?|an? (?:\w+ )?store|merchants?|to buy|can buy|buy (?:things|stuff|upgrades)|spend (?:them|it|my|the|coins?|money|gold|points|what)` +
		`|laden|geschäft|händler|zum kaufen|kaufen kann|boutique|magasin|marchand|acheter|tienda|mercader|comerciante|comprar|negozio|bottega|mercante|comprare)(?:$|[^\pL])`)
	gameNoShopRe = regexp.MustCompile(`(?i)\b(?:no|without|not|need|kein(?:en)?|ohne|sans|pas de|sin|senza) (?:an? |any |the |einen? |une? |una? )?(?:shops?|stores?|merchants?|laden|geschäft|boutique|magasin|tienda|negozio)\b`)
)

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

// words takes a message apart, and says how many of its words the language knows.
func (x *wishLexicon) words(message string) (out []wishWord, known int) {
	s := strings.ToLower(strings.NewReplacer("’", "'", "...", ",", "…", ",").Replace(message))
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
				if c, ok := x.class[w]; ok {
					t.is, t.n = c, x.n[w]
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
	own      bool
	asked    bool // it's wanted, not only spoken of
	taken    bool // it was said of each world
}

// wishReader reads one message.
type wishReader struct {
	w     []wishWord
	items []*wishItem
	of    map[int]*wishItem // by its noun's place
}

// behind is a number that stands behind its noun, as people write in a chat: "weapons, like 25 of them", "Monsters should be 12
// different ones". It has to end there: "monsters that take 3 hits" says nothing of how many.
func (r *wishReader) behind(at int) (int, bool) {
	if !r.w[at].many || slices.Contains([]wishClass{wishNumber, wishArticle, wishNo, wishPer, wishEach, wishEvery}, r.at(at-1).is) {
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
	a = gameAsks{n: map[string]int{}, each: map[string]int{}, shop: gameShopRe.MatchString(message) && !gameNoShopRe.MatchString(message)}
	r := &wishReader{of: map[int]*wishItem{}}
	message = truncate(message, 20000)
	most := -1
	for _, x := range wishLexicons {
		if w, known := x.words(message); known > most {
			most, r.w = known, w
		}
	}
	a.open = r.strange(most)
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
	a.open = a.open || r.left()
	var last *wishItem
	row := 0 // how many more of the last kind stand in the row it ends: a dark world, a world of notes and a world of ice
	for _, t := range r.items {
		if t.taken || !t.asked || more && (t.there || r.has(t)) || t.article && !more && t.what != "bosses" && !r.counted(t) { // "a hero with a gun in a frozen world"
			continue
		}
		if last != nil && last.what == t.what && last.n > 0 && t.n > 0 && r.joined(last, t, wishAnd) { // three of ice and two of fire
			t.n += last.n + row
			row = 0
		} else if last != nil && last.what == t.what && last.n == 1 && t.n == 1 && r.joined(last, t, wishComma) {
			row++
		} else {
			row = 0
		}
		if t.n < 0 && t.own && !t.many { // its own boss
			t.n = 1
		}
		if was, ok := a.n[t.what]; !ok || t.n > was {
			a.n[t.what] = t.n
		}
		last = t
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

// left is whether a number in digits was read by nobody, and may have been meant.
func (r *wishReader) left() bool {
	for i, w := range r.w {
		if n, err := strconv.Atoi(w.word); err != nil || n < 2 || n > 60 || slices.ContainsFunc(r.items, func(t *wishItem) bool { return t.from <= i && i <= t.at+8 && t.n == n }) {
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
		if a.n[what] > 0 || a.each[what] > 0 {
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

// lone finds the numbers that stand by themselves for what was named last: "I have three worlds. Add 4 more."
func (r *wishReader) lone() {
	for i, w := range r.w {
		if w.is != wishNumber || slices.ContainsFunc(r.items, func(t *wishItem) bool { return t.from <= i && i <= t.at+8 && t.n == w.n }) {
			continue
		}
		k := i + 1
		for r.at(k).is == wishMore || slices.Contains([]string{"de", "in", "of", "them", "please", "bitte"}, r.at(k).word) {
			k++
		}
		b := i - 1
		for slices.Contains([]string{"like", "maybe", "just", "about", "me", "noch", "encore", "ancora"}, r.at(b).word) {
			b--
		}
		who := r.whose(i)
		if ends := r.at(k).is; who == "" || ends != wishStop && ends != wishComma && ends != wishAnd || r.at(i+1).is != wishMore && r.at(b).word != "add" && r.at(b).word != "adding" {
			continue
		}
		t := &wishItem{at: i, from: i, what: who, n: w.n, asked: true}
		at := slices.IndexFunc(r.items, func(x *wishItem) bool { return x.at > i })
		if at < 0 {
			at = len(r.items)
		}
		r.items = slices.Insert(r.items, at, t)
	}
}

// Said of the game that's there, and what makes a wish of it after all.
var (
	wishHasRe  = regexp.MustCompile(`(?:^| )(?:(?:i|we|it|game|there|one) (?:now |already |currently |only |just )?(?:have|has|had|are|is|got)|i ve|already|right now|currently|so far|at the moment|until now|schon|bereits|bisher|momentan|aktuell|(?:ich|wir) haben?|spiel hat|déjà|actuellement|il y a|j ai|jeu a|tengo|tenemos|juego tiene|ya hay|actualmente|ho|abbiamo|gioco ha|già|attualmente)(?: |$)`)
	wishWantRe = regexp.MustCompile(`(?:^| )(?:want|wants|need|needs|add|adding|should|would|make|give|put|must|let|please|pls|plz|more|new|will|möchte|soll|sollen|brauche|füge|mach|gib|bau|bitte|noch|weitere|neue|veux|voudrais|ajoute|ajouter|faut|encore|quiero|quisiera|añade|agrega|pon|más|voglio|vorrei|aggiungi|metti|ancora)(?: |$)`)
)

// has is whether it's only said that the game has it: "my game has five weapons right now".
func (r *wishReader) has(t *wishItem) bool {
	ends := func(i int) bool {
		return slices.Contains([]wishClass{wishStop, wishComma, wishColon, wishAnd}, r.at(i).is) || r.at(i).word == "but" || r.at(i).word == "aber"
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
		s = append(s, strings.ReplaceAll(w.word, "'", " "))
	}
	said := strings.Join(s, " ")
	return wishHasRe.MatchString(said) && !wishWantRe.MatchString(said)
}

// joined is whether two things of a kind stand in one row: "a boss at the end of the first and a larger boss for the last".
func (r *wishReader) joined(a, b *wishItem, by wishClass) bool {
	return b.from > a.at+1 && r.w[b.from-1].is == by && !slices.ContainsFunc(r.w[a.at:b.at], func(w wishWord) bool { return w.is == wishStop || w.is == wishColon })
}

// count reads backwards from a noun: how many of it, and whether they're wanted at all.
func (r *wishReader) count(at int) *wishItem {
	t := &wishItem{at: at, from: at, what: r.w[at].what, n: -1, many: r.w[at].many}
	if r.at(at+1).is == wishColon && r.at(at+2).is == wishNumber { // Monsters: 12
		t.n, t.asked = r.at(at+2).n, true
		return t
	}
	if n, ok := r.behind(at); ok { // weapons: like 25 of them
		t.n, t.asked = n, true
		return t
	}
	if r.at(at+1).is == wishNumber || !t.many && wishFirstHalf[strings.TrimSuffix(r.at(at+1).word, "s")] { // worlds 2 and 3, a monster hunter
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
			if b := r.at(i - 1); slices.Contains([]string{"dozen", "dutzend", "douzaine", "docena", "dozzina"}, w.word) && b.is == wishNumber && b.n > 1 { // two dozen
				w.n, i = 12*b.n, i-1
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
			// "a boss for the four worlds", "all six levels"; but "add these two worlds"
			k, those := i-1, false
			for ; r.at(k).is == wishMore || r.at(k).is == wishThose; k-- {
				those = those || r.at(k).is == wishThose
			}
			t.there = r.at(k).is == wishAll || those && slices.Contains([]wishClass{wishOf, wishFor, wishEnd}, r.at(k).is)
			return t
		case wishNo:
			t.n, t.asked, t.from = 0, true, i
			return t
		case wishMany:
			few, some, t.from = true, true, i
		case wishMore:
			some, t.from = true, i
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
		case wishThose: // the new worlds
			return t
		default: // something else began before it
			return over(true)
		}
	}
	return over(true)
}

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
			if w.what != "worlds" && !some || is == wishEvery && r.at(i-1).is == wishNumber && r.at(i-1).n > 1 { // each monster; a boss every 3 levels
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
		}
	}
	var items []*wishItem
	if is == wishPer && !slices.Contains([]wishClass{wishStop, wishComma, wishAnd, wishColon}, r.at(e-1).is) { // "one per world so 3 bosses": it's about what's before it
		items = r.before(e, world)
	}
	if len(items) == 0 {
		items = r.after(e, end, world, false)
	}
	if len(items) == 0 {
		items = r.before(e, world)
	}
	if len(items) == 0 && world {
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
		a.all = a.all || world && !fresh
	}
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
