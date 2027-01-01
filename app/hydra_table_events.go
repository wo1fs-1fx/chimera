package main

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Tables whose rows are events (hydra_table.go): earthquakes, eruptions, matches, launches, concerts, accidents. A page about the place tells of
// many of them, and a list may have one under its own name and the next list under its place's. On Jan 1 2027 a page on earthquakes and
// eruptions had "Krakatoa, 2026" with the 36,417 dead of 1883, and the quake of Kamchatka twice.
//
// So whoever reads about an event hears that only this one counts (a town's figure of an older year is still better than none), and two rows of
// one day with the same figures and the same place become one. That the rows are events the plan says by itself, nobody is asked.

// ---------- what an event is ----------

// eventWords are what one event is called in seven languages, as nameTokens writes them: small letters without marks.
var eventWords = eventSet(strings.Join(slices.Collect(maps.Keys(latinEvents)), " "),
	// English
	`earthquake quake aftershock tremor tsunami eruption landslide mudslide avalanche flood flooding hurricane typhoon cyclone tornado storm snowstorm thunderstorm blizzard wildfire bushfire fire heatwave drought famine epidemic pandemic outbreak
	disaster catastrophe accident crash collision collapse derailment sinking explosion spill blackout outage incident crisis attack cyberattack airstrike bombing shooting massacre assassination murder killing robbery heist theft breach kidnapping hijacking
	battle siege war invasion raid coup revolution uprising revolt riot protest demonstration strike election referendum
	launch liftoff landing spacewalk flyby eclipse gig match bout fight auction merger acquisition takeover bankruptcy transfer wedding funeral coronation expedition`,
	// German, also as the end of a longer word (eventTails)
	`erdbeben beben ausbruch eruption tsunami flutwelle uberschwemmung hochwasser sturmflut erdrutsch lawine sturm orkan hurrikan taifun zyklon tornado waldbrand grossbrand durre hungersnot hitzewelle kaltewelle seuche epidemie pandemie
	katastrophe ungluck unfall absturz einsturz zusammenstoss entgleisung explosion anschlag attentat angriff massaker mord uberfall schlacht krieg belagerung invasion putsch revolution aufstand protest demonstration streik
	wahl referendum volksabstimmung raketenstart landung finsternis begegnung auktion fusion ubernahme vorfall krise`,
	// Dutch
	`aardbeving beving uitbarsting overstroming orkaan tyfoon cycloon storm bosbrand natuurbrand aardverschuiving lawine droogte hongersnood epidemie ongeluk ongeval botsing ontsporing schipbreuk explosie aanslag aanval moord overval
	veldslag oorlog beleg invasie staatsgreep revolutie opstand protest staking verkiezing lancering landing verduistering wedstrijd veiling fusie overname incident`)

// latinEvents are those of them in French, Spanish, Portuguese and Italian, which have what kind it was behind them: "erupción volcánica". A war memorial is no
// war.
var latinEvents = eventSet(
	// French
	`seisme tremblement eruption inondation ouragan typhon cyclone tornade tempete incendie glissement avalanche secheresse famine epidemie pandemie catastrophe accident naufrage collision deraillement explosion
	attentat attaque massacre assassinat meurtre braquage bataille guerre invasion revolution soulevement emeute manifestation greve election referendum lancement atterrissage eclipse match rencontre enchere fusion acquisition incident crise`,
	// Spanish and Portuguese
	`terremoto sismo seismo temblor erupcion maremoto inundacion huracan tifon ciclon tornado tormenta incendio deslizamiento avalancha sequia hambruna epidemia pandemia catastrofe desastre accidente naufragio choque explosion
	atentado ataque masacre asesinato robo batalla guerra invasion golpe revolucion levantamiento disturbio protesta huelga eleccion referendum lanzamiento aterrizaje eclipse encuentro subasta adquisicion suceso incidente
	erupcao inundacao enchente furacao tufao ciclone tempestade deslizamento acidente colisao explosao massacre assassinato roubo batalha invasao revolucao protesto greve eleicao referendo lancamento pouso leilao`,
	// Italian
	`terremoto sisma scossa eruzione maremoto alluvione inondazione uragano tifone ciclone tempesta incendio frana valanga carestia epidemia catastrofe disastro incidente naufragio collisione deragliamento esplosione attentato attacco massacro
	omicidio rapina furto battaglia guerra assedio invasione colpo rivoluzione rivolta protesta sciopero elezione lancio atterraggio eclissi asta fusione acquisizione crisi`)

// eventTails are those of them that end a longer word of German or Dutch: Vulkanausbruch, Flugzeugabsturz, vliegramp.
var eventTails = strings.Fields(`beben ausbruch uberschwemmung hochwasser flut erdrutsch lawine sturm orkan katastrophe ungluck unfall absturz einsturz zusammenstoss entgleisung explosion anschlag attentat angriff massaker uberfall schlacht krieg belagerung
	aufstand protest demonstration streik referendum abstimmung raketenstart landung finsternis auktion ubernahme epidemie krise
	beving uitbarsting overstroming orkaan storm ramp ongeluk ongeval botsing aanslag aanval overval oorlog opstand staking verkiezing lancering landing verduistering wedstrijd veiling`)

// eventsOfADay are what is as often a thing, like a Konzert by Mozart: only with a day of its own is it one event. What's held again and again under one name isn't among them, for of
// a festival or a marathon last year's visitors are better than none.
var eventsOfADay = eventSet(`game fixture race final concert premiere performance meeting visit trip flight mission sale debate trial hearing moment milestone hack shipwreck
	spiel rennen finale konzert auffuhrung vorstellung treffen besuch flug verkauf debatte prozess augenblick
	jeu spectacle reunion visite vol vente debat proces
	concerto concierto partido carrera estreno espectaculo visita vuelo mision venta juicio momento
	jogo partida corrida estreia espetaculo reuniao voo missao venda julgamento
	partita gara prima spettacolo riunione volo missione vendita dibattito processo
	race voorstelling bijeenkomst bezoek vlucht missie verkoop`)

// eventsOfAYear are what says only that something happened, and that may be every year: with its own day or year it's one of them.
var eventsOfAYear = eventSet(`event happening ereignis evenement evento acontecimiento acontecimento avvenimento gebeurtenis crue seca`)

func eventSet(words ...string) map[string]bool {
	all := map[string]bool{}
	for _, w := range strings.Fields(strings.Join(words, " ")) {
		all[w] = true
	}
	return all
}

var (
	// eventOfRe is where the word for what it is ends, and what stands behind it says of what: "accident d'avion", "battle of the Second World War".
	eventOfRe = regexp.MustCompile(`(?i)\s(?:(?:of|in|at|on|for|by|de|du|des|del|della|delle|dei|degli|di|da|do|dos|das|von|van|im|am|en)\s|(?:d|l|dell|dall|nell)['’])`)
	// eventAdjectiveRe is the end of a word that only says more of the one before it, as the languages from Latin have it: "erupción volcánica".
	eventAdjectiveRe = regexp.MustCompile(`(?:iques?|ic[oaie]s?|aires?|ar(?:es)?|ari[oae]s?|al(?:es|i|e)?|aux|ai[s]?|ifs?|ives?|iv[oaie]s?|ien(?:ne)?s?|e[oa]s?|istes?|istas?|euses?|eux|os[oaie]s?)$`)
	// heatWaveRe is one that's called by two words.
	heatWaveRe = regexp.MustCompile(`(?i)(?:^|\s)(?:heat|cold)[- ]waves?$|^(?:olas?|oleadas?) de (?:calor|frío)|^ondat[ae] di (?:caldo|calore|gelo|freddo)|^ondas? de (?:calor|frio)|^canicules?$|^vagues? de (?:chaleur|froid)`)
	// itHappenedRe says of a row that it took place once.
	itHappenedRe = regexp.MustCompile(`(?i)(?:^|\PL)(?:(?:it|they|the (?:event|game|match|fight|show)) (?:(?:was|were) (?:held|fought|played|staged)|happened|occurred|took place)|es (?:geschah|passierte|stattfand|sich ereignete)|(?:il|elle) (?:a eu|eut) lieu)(?:\PL|$)`)
	// boughtRe is what somebody can buy as well, cameOutRe says that they can since a day, and beganRe is a column that says since when there is one: a race of
	// every spring.
	boughtRe  = regexp.MustCompile(`^(?:games?|spiele?|jeux?|jogos?)$`)
	cameOutRe = regexp.MustCompile(`(?i)(?:^|\PL)(?:releas\pL*|publish\pL*|c[ao]mes? out|on sale|erschien\pL*|veröffentlich\pL*|sorti\pL*|parue?s?|lançad\pL*)(?:\PL|$)`)
	beganRe   = regexp.MustCompile(`(?i)(?:^|\PL)(?:founded|established|first (?:held|run|edition)|since|gegründet|gründung\pL*|fondée?|(?:année de )?(?:fondation|création)|fundad\pL*|fundaci\pL*|fundação|fondat\pL*|fondazione|opgericht\pL*)(?:\PL|$)`)
)

// happen is whether each row is something that happened at a certain time. What one of them is called says so, or the sentence that says what a row
// is. Where the word alone may mean a thing as well, a day of its own among the columns does, and where no word is known, that and the plan's
// saying that it took place. A model "released since September" has a day, too, and is none.
//
// Where that's in doubt they're things, as every table was before: whoever reads about one is sent to what they passed over, and nobody looks for a
// museum with the year it opened in the search. Of 42 tables of things that a model planned on Jan 1 2027 a first version of this took 15 for
// events, like films about the Vietnam War, and this one none. Of 29 for events it misses five: World Cups, Olympic Games, and the like.
func (p *tablePlan) happen() bool {
	what := eventHead(p.One)
	if anEvent(what, eventWords) || endsAsEvent(what) || heatWaveRe.MatchString(p.One) || anEvent(eventHead(rowSubject(p.Row)), eventWords) {
		return true
	}
	if slices.ContainsFunc(p.Columns, func(c *tableColumn) bool {
		return beganRe.MatchString(c.Name) || yearlyRe.MatchString(c.Name+" "+c.Unit)
	}) { // it comes again and again
		return false
	}
	day := slices.IndexFunc(p.Columns, func(c *tableColumn) bool { return c.Kind == tableDate && p.ownTime(c) })
	if day < 0 {
		return anEvent(what, eventsOfAYear) && slices.ContainsFunc(p.Columns, func(c *tableColumn) bool { return c.Kind == tableYear && p.ownTime(c) })
	}
	says := p.Row + "\n" + p.Columns[day].Counts
	once := anEvent(what, eventsOfADay) && !(boughtRe.MatchString(what) && cameOutRe.MatchString(says))
	return once || strings.Contains(what, "konzert") || strings.HasSuffix(what, "concert") || anEvent(what, eventsOfAYear) || itHappenedRe.MatchString(says)
}

var (
	rowSubjectRe = regexp.MustCompile(`(?i)\bis (?:an?|one|a single)\b(?: of (?:the |these |those )?)?(.*)$`)
	rowSoManyRe  = regexp.MustCompile(`(?i)^(?:(?:the|\d+|` + strings.Join(slices.Sorted(maps.Keys(countNames)), "|") + `)\b\s*)+(?:of\b\s*(?:the\b\s*)?)?`)
	rowGoesOnRe  = regexp.MustCompile(`(?i)[,;:(]|\s[–—-]\s|\s(?:that|which|who|whose|with|from|to|during|since|between|before|after|and|or|as|given|held|played|about|around|against|near|under|over|without|into|among|inside|outside|behind|the|an?|its|their|his|her)\s`)
)

// rowSubject is what a row is by the sentence that says it: "most notable volcanic eruptions" of "Each row is one of eight of the most notable
// volcanic eruptions of 2025 and 2026".
func rowSubject(row string) string {
	m := rowSubjectRe.FindStringSubmatch(row)
	if m == nil {
		return ""
	}
	s := strings.TrimRight(m[1], ". ")
	for range 2 { // "the 8 most notable", "eight of the most notable"
		s = rowSoManyRe.ReplaceAllString(strings.TrimSpace(s), "")
	}
	for _, re := range []*regexp.Regexp{eventOfRe, rowGoesOnRe} { // a film about the war is no war
		if at := re.FindStringIndex(s); at != nil {
			s = s[:at[0]]
		}
	}
	ws := strings.Fields(s)
	for i, w := range ws[:max(len(ws)-1, 0)] { // nor is a film showing one
		if i > 0 && strings.HasSuffix(w, "ing") && !anEvent(w, eventWords) {
			return strings.Join(ws[:i], " ")
		}
	}
	return s
}

// eventHead is the word that says what one of the rows is: "crash" of "plane crash", "accident" of "accident d'avion", and the hall of a concert hall.
func eventHead(one string) string {
	one = namesAsideRe.ReplaceAllString(one, " ")
	of := eventOfRe.FindStringIndex(one)
	if of != nil {
		one = one[:of[0]]
	}
	ws := nameTokens(one)
	if len(ws) == 0 {
		return ""
	}
	if last := ws[len(ws)-1]; len(ws) > 1 && (anEvent(ws[0], latinEvents) || anEvent(ws[0], eventsOfADay)) && !anEvent(last, eventWords) && !anEvent(last, eventsOfADay) && eventAdjectiveRe.MatchString(last) {
		return ws[0]
	}
	return ws[len(ws)-1]
}

// anEvent is whether a word is one of these, also where more of them are meant.
func anEvent(w string, words map[string]bool) bool {
	w = strings.ReplaceAll(w, "ß", "ss")
	return slices.ContainsFunc([]string{"", "s", "es", "e", "en", "n"}, func(end string) bool {
		s, ok := strings.CutSuffix(w, end)
		return ok && words[s] && (len(s) > 3 || len(end) == 0 || end == "s") // Waren are goods, and no wars
	})
}

// endsAsEvent is whether a longer word of German or Dutch ends with one. An Auswahl is no election.
func endsAsEvent(w string) bool {
	w = strings.ReplaceAll(w, "ß", "ss")
	return slices.ContainsFunc(eventTails, func(tail string) bool {
		return slices.ContainsFunc([]string{"", "e", "en", "n"}, func(end string) bool {
			s, ok := strings.CutSuffix(w, end)
			return ok && len(s) > len(tail)+2 && strings.HasSuffix(s, tail)
		})
	}) || strings.HasSuffix(w, "wahl") && len(w) > 7 && w != "auswahl" && w != "vorwahl"
}

// eventTimeWords are what a column is called that has the time something happened, and what may stand beside that.
var (
	eventTimeWords = eventSet(`date dates day days when kickoff year datum tag wann termin jahr jour quand annee fecha dia cuando ano data quando giorno anno dag wanneer jaar`)
	eventTimeMore  = eventSet(`exact full calendar local start begin time and of the it its was happened exaktes genaues exacte exacta esatta exata des der du de la le del della di il el do da van het`)
)

// ownTime is whether a column has the time something happened, and not when it came out or was built.
func (p *tablePlan) ownTime(c *tableColumn) bool {
	ws := nameTokens(c.Name)
	return slices.ContainsFunc(ws, func(w string) bool { return eventTimeWords[w] }) && !slices.ContainsFunc(ws, func(w string) bool {
		return !eventTimeWords[w] && !eventTimeMore[w] && !p.kind[w] && !anEvent(w, eventWords)
	})
}

// ---------- what its readers hear ----------

// What a reader is told of lines that have something a little differently than a column wants it. For a thing an older figure is better than
// none. An event's page tells of others as well, and their figures are none of it. On the 23 readings of two lists where it matters (Jan 1 2027,
// Qwen 4 at 8 bits, two or three times each) 12 of 46 answers had something of another eruption with the first of these, and 4 rows were
// turned away since most of their lines spoke of one. With the second, the day of the event in it and tableOneLine in front it was
// 1 of 69 and none. Without the day it was 6: the second reader has only a name, and that's as often the volcano's. Over all 46 readings of the
// two lists and 26 of them again it was 4 of 72 and 1, three of the four about one of 2024 that didn't belong there at all.
const (
	tableOffThing = `If the lines only have it a little differently than a column wants it (a weight with the battery where one without is asked for, the figure of an older year), take that: the table shows what the page says with it.`
	tableOffEvent = `If the lines only have it a little differently than a column wants it, like a rounded figure or a later count, take that: the table shows what the page says with it. But each row is one event%s, and a page often tells of several at the same place. Take only what a line says of this one. What it says of an earlier or later one, or of the place in general, isn't this one's: write NOT THERE.`

	// tableOneLine goes with whether it belongs: "it describes the famous 1883 eruption" had been the reason against one that a list had for 2026.
	tableOneLine    = ` One line that has it is enough, also where all the others tell of earlier or later ones at the same place.`
	tableThirdEvent = ` Each row is one event%s: what a line says of an earlier or later one at the same place isn't this one's.`
)

// littleOff is that for a reader of this thing.
func (r *tableRun) littleOff(t *tableThing) string {
	if r.p.events {
		return fmt.Sprintf(tableOffEvent, r.thisOne(t))
	}
	return tableOffThing
}

// ofThisOne is what whoever decides between two readers of an event hears besides.
func (r *tableRun) ofThisOne(t *tableThing) string {
	if r.p.events {
		return fmt.Sprintf(tableThirdEvent, r.thisOne(t))
	}
	return ""
}

// thisOne is which event a row is, by its time: whoever reads about it a second time has only its name, and that's often its place's.
func (r *tableRun) thisOne(t *tableThing) string {
	if s := r.when(t); s != "" {
		return ", this one of " + s
	}
	return ""
}

var eventDayHeadRe = regexp.MustCompile(`(?i)(?:^|\PL)(?:dates?|day|years?|when|start(?:ed|s)?|began|begins?|onset|datum|tag|jahr|beginn|année|jour|début|fecha|año|inicio|data|anno|giorno|inizio|ano|início|jaar|dag)(?:\PL|$)`)

// when is the time of an event, "July 16, 2025" or "2026": as its row has it, else as a list does. "" where nothing says it, where a list has several, or
// where it lies outside what the message asks for.
func (r *tableRun) when(t *tableThing) string {
	k := slices.IndexFunc(r.p.Columns, func(c *tableColumn) bool { return c.Kind == tableDate })
	if k < 0 {
		k = slices.IndexFunc(r.p.Columns, func(c *tableColumn) bool { return c.Kind == tableYear })
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	days := map[string]bool{}
	if k >= 0 && k < len(t.cells) && !t.cells[k].empty() {
		days[t.cells[k].Value] = true
	}
	for _, f := range t.facts {
		if len(days) > 0 {
			break
		}
		for _, part := range strings.Split(f.text, " | ") {
			label, says, ok := strings.Cut(part, ": ")
			if d := datesIn(says); ok && len(days) == 0 && eventDayHeadRe.MatchString(label) {
				for _, s := range d {
					days[s] = true
				}
			}
		}
	}
	if len(days) != 1 {
		return ""
	}
	day := slices.Collect(maps.Keys(days))[0]
	for _, x := range r.p.Limits {
		for i, limit := range []string{x.least, x.most} {
			if d := datesIn(limit); k >= 0 && x.col == k && len(d) > 0 {
				n := min(len(day), len(d[0]))
				if c := strings.Compare(day[:n], d[0][:n]); i == 0 && c < 0 || i == 1 && c > 0 {
					return ""
				}
			}
		}
	}
	for _, as := range [][2]string{{"2006-01-02", "January 2, 2006"}, {"2006-01", "January 2006"}} {
		if at, err := time.Parse(as[0], day); err == nil {
			return at.Format(as[1])
		}
	}
	return day
}

// itsYear is what a search for an event has behind its name, " July 2025": for "Krakatoa" alone the web has pages on 1883. Nothing for a thing, or where the
// name says it.
func (r *tableRun) itsYear(t *tableThing) string {
	if !r.p.events {
		return ""
	}
	f := strings.Fields(r.when(t))
	if len(f) == 0 || strings.Contains(t.name, f[len(f)-1]) {
		return ""
	}
	if len(f) > 1 {
		return " " + f[0] + " " + f[len(f)-1]
	}
	return " " + f[0]
}

// ---------- one event twice ----------

// oneEvent puts together the rows that are one event under two names: "2025 Kamchatka earthquake" and "Kamchatka Peninsula", both of July 30, 2025,
// with magnitude 8.8. It needs no model for that: the same full day, the same figures wherever both have one, and a name of the place in
// common. Two matches of one day share no name, and a foreshock has another magnitude.
func (r *tableRun) oneEvent() {
	if !r.p.events || r.own {
		return
	}
	in, _ := r.rows()
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, b := range in {
		for _, a := range in[:i] {
			if a.orig.sameAs+b.orig.sameAs == "" && r.p.sameEvent(a, b) {
				r.becomeOne(a.orig, b.orig)
				break
			}
		}
	}
}

// sameEvent is whether two rows are surely one event.
func (p *tablePlan) sameEvent(a, b *tableThing) bool {
	if a.twoOf(b) || a.aside != "" && b.aside != "" && a.aside != b.aside || p.otherFigures(a.name, b.name) {
		return false
	}
	days, figures, telling := 0, 0, false
	for k, c := range p.Columns {
		x, y := a.cells[k], b.cells[k]
		if x.empty() || y.empty() {
			continue
		}
		switch c.Kind {
		case tableDate:
			if len(x.Value) < len("2006-01-02") || x.Value != y.Value {
				return false
			}
			days++
		case tableNumber:
			if c.axis() != 0 { // one may have its place's, and not its own
				continue
			}
			if math.Abs(x.Num-y.Num) > 1e-6*math.Abs(x.Num) {
				return false
			}
			figures, telling = figures+1, telling || len(strings.Trim(squashed(x.Value), "0")) > 1
		case tableYear, tableOne, tableYesNo:
			if x.Value != y.Value {
				return false
			}
		case tableWords: // two launch sites, or two who won that day's elections
			if namedLike(x.Value) && namedLike(y.Value) && !shareAWord(x.Value, y.Value) {
				return false
			}
		}
	}
	return days > 0 && (telling || figures > 1) && p.onePlace(a, b) && !p.farApart(a, b) // two volcanoes of one land may both have had a 2 that day
}

// shareAWord is whether some words have one of some others in them, besides the small ones.
func shareAWord(a, b string) bool {
	in := squashed(b)
	return slices.ContainsFunc(nameTokens(a), func(w string) bool { return len(w) > 2 && !docStop[w] && strings.Contains(in, squashed(w)) })
}

// onePlace is whether two events have a name in common that says where: of one of them it may stand in what the row says, "Ambae, Vanuatu".
func (p *tablePlan) onePlace(a, b *tableThing) bool {
	if a.article != "" && a.article == b.article {
		return true
	}
	names := func(t *tableThing, all bool) map[string]bool {
		says := t.name
		if all {
			for k, c := range p.Columns {
				if c.Kind == tableWords && startsUpper(t.cells[k].Value) && len(strings.Fields(t.cells[k].Value)) < 8 {
					says += " " + t.cells[k].Value
				}
			}
		}
		out := map[string]bool{}
		for _, w := range nameTokens(says) {
			if len(w) > 3 && !hasDigit(w) && !p.kind[w] && !docStop[w] && !eventAnyPlace[w] && !anEvent(w, eventWords) {
				out[w] = true
			}
		}
		return out
	}
	in := func(x, y map[string]bool) bool {
		for w := range x {
			if y[w] {
				return true
			}
		}
		return false
	}
	return in(names(a, false), names(b, true)) || in(names(b, false), names(a, true))
}

// eventAnyPlace are words in the names of places that say nothing of where: two quakes may both be off a coast.
var eventAnyPlace = eventSet(`north south east west northern southern eastern western central coast coastal offshore near region area island islands peninsula mount mountain volcano city town lake river valley province district sea ocean gulf strait ridge state county
	great greater upper lower saint santa`)

// farApart is whether the rows' own places lie too far from each other for one event.
func (p *tablePlan) farApart(a, b *tableThing) bool {
	x, y := p.placeOf(a), p.placeOf(b)
	return x != nil && y != nil && x.kmTo(y) > eventApart
}

const eventApart = 1500 // km: one of them may have the middle of a region where the other has the place itself

// nextDay is whether two full dates lie a day apart.
func nextDay(a, b string) bool {
	x, err := time.Parse("2006-01-02", a)
	y, bad := time.Parse("2006-01-02", b)
	return err == nil && bad == nil && x.Sub(y).Abs() == 24*time.Hour
}

// becomeOne puts a row into another one of the same thing: the fuller one stays, else the one with the word that the message has for it, and
// gets what only the other has.
func (r *tableRun) becomeOne(a, b *tableThing) {
	weigh := func(t *tableThing) (n int) {
		for _, c := range t.cells {
			if !c.empty() {
				n += 3
			}
		}
		if slices.ContainsFunc(nameTokens(strings.ReplaceAll(t.name, "-", " ")), func(w string) bool { return r.p.kind[w] }) {
			n += 2
		}
		return n + min(len(t.by), 1)
	}
	if weigh(b) > weigh(a) {
		a, b = b, a
	}
	for k := range a.cells {
		if a.cells[k].empty() {
			a.cells[k] = b.cells[k]
		}
	}
	b.sameAs = a.name
}
