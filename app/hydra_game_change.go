package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// A change to something that's in a pixel game already (hydra_game.go): "make the hero red", "the crab should be slower",
// "that boss is too hard". One computer that has to find its way through the folder for it often couldn't even open it. Here
// one of them says which pieces that is and what's to be different about each. Every piece goes to a computer by itself,
// with its own code and what's wanted of it, and is tried like a new one, held against how it was before. How hard and how
// quick something is are numbers: a program changes them, and has the robot play until it shows. A name and what's to be
// taken out are only in the plan. The game is then joined, played and opened as with any version, and the files as they
// were are kept beside it.

func hydraChangeGameWay(s *Session) *hydraWay {
	if len(gamesOfChat(s)) == 0 {
		return nil
	}
	return &hydraWay{id: "change", name: "A change to the game",
		when: `to change something that's in the pixel game that's here in this chat already: how the hero, a monster, a boss, a weapon or a world looks, moves, shoots or sounds, how hard or how fast it is, or what it's called. Not to put something new into it, for a question about it, or for another game`,
		phases: func(*hydraLead) []RunPhase {
			return []RunPhase{{ID: "plan", Name: "What it's about"}, {ID: "pieces", Name: "The changes"}, {ID: "play", Name: "Played through"}}
		},
		work: (*hydraLead).changeGame}
}

// ---------- known without a question ----------

var (
	gameChangeRe    = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:make|makes|change|changes|turn|give|let|paint|recolou?r|rename|call|remove|delete|replace|take|put|slow|speed|fix|should|shouldn't|must|needs?|could|too|slower|faster|quicker|harder|easier|bigger|larger|smaller|darker|brighter|louder|quieter|stronger|weaker|instead|rather|mach|mache|ändere?|gib|färbe?|soll|sollen|sollte|sollten|muss|zu|langsamer|schneller|schwerer|leichter|größer|kleiner|heller|dunkler|statt|lieber|nimm|rends?|fais|change[rz]?|devrait|trop|plus|moins|haz|cambia|debería|demasiado|más|menos|rendi|cambia|dovrebbe|troppo|più|meno)(?:$|[^\pL])`)
	gameChangeNotRe = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:don't|dont|do not|never|leave|(?:not|n't) (?:too|so)|nicht (?:zu|so)|too (?:cool|cute|good|great|funny|nice|sweet|beautiful|pretty|few|short)|my boss|to (?:read|find|say|tell|see|understand|get)|explain|tell|describe|write|rewrite|translate|draw|suggest|recommend|remind|compare|summari[sz]e|tips?|hints?|poem|story|song|letter|e-?mail|poster|picture|website|page|quiz|list|table|text|essay|homework|zip|find|collect|buy|add|adds|adding|another|new|extra|additional|one more|two more|three more|an? (?:second|third|fourth)|more (?:worlds?|levels?|monsters?|enemies|weapons?|bosses|things|of)|füge|hinzu|neue[rsn]?|noch (?:ein|zwei|drei|mehr)\w*|weitere[rsn]?|ajoute[rz]?|nouve(?:au|lle)s?|encore|añade|agrega|nuev[oa]s?|aggiungi|nuov[oiae]|undo|back to|again)(?:$|[^\pL])`)
	// all of it: "make the game harder", "it's too fast"
	gameChangeAllRe = regexp.MustCompile(`(?i)^\W*(?:[\pL'’]+\W+){0,4}?(?:game|it|it's|its|spiel|es|jeu|juego|gioco)(?: (?:is|be|should|ist|goes|runs|a|bit|little|much|far|way|too|even|still|zu|viel|etwas|ein|bisschen|est|trop|es|demasiado|è|troppo|più|más|plus))* (?:hard|easy|difficult|fast|slow|quick|harder|easier|faster|slower|quicker|schwer|leicht|schnell|langsam|schwerer|leichter|schneller|langsamer|difficile|facile|rapide|lent|difícil|fácil|rápido|lento|veloce)(?:$|[^\pL])`)
	gameChangeAskRe = regexp.MustCompile(`(?i)[.,;:!?–-]\W*(?:how|what|why|which|where|who)\b|^\W*(?:how|what|why|which|when|where|who|is|are|was|were|do|does|did|has|have|wie|was|warum|welche[rs]?|wann|wo|wer|ist|sind|comment|pourquoi|cómo|por qué|come|perché)\b|\?\s*$`)
	gameChangeOfRe  = regexp.MustCompile(`(?i)(^|[^\pL])(?:the|this|that|these|those|my|his|her|its|their|all|every|first|second|third|last|final|end|der|die|das|den|dem|diese[rsnm]?|alle|erste[rsnm]?|zweite[rsnm]?|letzte[rsnm]?|le|la|les|ce|cette|ces|el|los|las|este|esta|il|lo|i|gli) (?:\pL+ ){0,2}?(?:hero|player|character|monsters?|enem(?:y|ies)|boss(?:es)?|weapons?|guns?|worlds?|levels?|sky|ground|music|sounds?|shop|coins?|hearts?|held(?:en)?|figur|gegner|monstern?|endgegner|waffen?|welt(?:en)?|musik|himmel|boden|laden|héros|monstres?|ennemis?|armes?|mondes?|musique|héroe|enemigos?|monstruos?|jefes?|armas?|mundos?|música|eroe|mostri|nemici|armi|mondi|musica)($|[^\pL])`)

	// The thing (@) has to stand right behind what's to be done with it, or right before what it's to be, or what's wrong with it:
	// "make the hero red", "the last boss should be slower", "the crab's jump is too high". In "make a poster with the hero" and
	// "give me tips for the last boss" both words are there as well.
	gameChangeNextRe = regexp.MustCompile(`(?i)(?:^|[^\pL@])(?:make|makes|change|changes|turn|give|let|paint|recolou?r|rename|call|remove|delete|replace|take|put|slow|speed|fix|mach|mache|ändere?|gib|färbe?|nimm|rends?|fais|change[rz]?|haz|cambia|rendi)` +
		`(?: (?:up|down|off|out|away|all|of|just|also|please|then|even|now|mir|mal|bitte|doch|auch|noch|jetzt))* @` +
		`|@(?:['’]s?(?: \pL+){1,2})?(?: (?:just|also|really|please|auch|bitte))? (?:should|shouldn't|must|needs?|could|soll|sollen|sollte|sollten|muss|müssen|devrait|debería|dovrebbe)(?:$|[^\pL])` +
		`|@(?:['’]s?)?(?: [\pL'’]+){1,4} (?:too|zu|trop|demasiado|troppo) \pL` +
		`|(?:^|[^\pL@])(?:put|setz|setze) (?:an?|some|eine?n?|einen) (?:\pL+ ){1,3}(?:on|onto|around|auf|um) @`) // "put a hat on the hero"
)

// gameChangeElseRe is what's for whoever writes, or is something by itself: a poster with the hero, a list of the monsters. A
// question, or what's only said, is no change either.
var gameChangeElseRe = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:(?:make|give|let|show|tell|send|write|draw|get|find|help|remind) (?:me|us)|(?:make|write|draw|build|create|design|take|i need|i want) (?:an?|some)` +
	`|put (?:an?|some|one|two|three|\d+) (?:\pL+ ){1,3}(?:in|into|at|between|before|after|behind)` +
	`|(?:what|how|why|where) (?:(?:\pL+ )?(?:should|shall|can|could|do|does|did|is|are|would|must)|to)` +
	`|(?:don't|do not|never) (?:make|change|touch|take|remove|give)|not too|too (?:cool|cute|good|great|funny|nice)|i could|easier to (?:read|understand)` +
	`|my boss|e-?mails?|letters?|poems?|texts?|websites?|web ?pages?|screenshots?|cop(?:y|ies)|tips?|hints?` +
	`|(?:mach|gib|zeig|sag|schreib|erklär)e? (?:mir|uns|eine?n?)|liste|gedicht` +
	`|(?:fais|donne|écris|dis)[- ](?:moi|nous|une?)|(?:haz|dame|dime|escribe)(?:me)? una?|(?:fammi|dammi|dimmi|fai|scrivi) una?)(?:$|[^\pL])` +
	`|^\W*leave |(?:too|auch|aussi|también|anche)\W*$`)

// changesGame is whether a message clearly wants something changed that's in this game: it speaks of one of its things, by its
// name or by what it is, and says what's to be different. One that wants something new in it isn't one, and all that isn't clear
// is asked about (askWay): this way only changes what's there, so a wish for a shop would come to nothing.
func changesGame(message string, p *gamePlan) bool {
	if len(message) > 400 || p == nil || !gameChangeRe.MatchString(message) || gameChangeNotRe.MatchString(message) || gameChangeAskRe.MatchString(message) {
		return false
	}
	if gameChangeElseRe.MatchString(message) || gameAboutRe.MatchString(message) || meansGame(message) { // somebody is asked about those
		return false
	}
	if a := p.asksNew(message); len(a.n)+len(a.each) > 0 || a.shop {
		return false
	}
	return gameChangeAllRe.MatchString(message) || gameChangeNextRe.MatchString(thingsMarked(message, p))
}

// changeIn is the part of a message that clearly wants something changed that's in the game, "" for none: the first half of
// "make the hero blue and add two more worlds".
func (g *gameLaid) changeIn(message string) string {
	if g != nil {
		for _, part := range gameClauseRe.Split(message, -1) {
			if part = strings.TrimSpace(part); changesGame(part, g.plan) {
				return part
			}
		}
	}
	return ""
}

var gameClauseRe = regexp.MustCompile(`(?i)[,.;:!?\n]| (?:and|then|but|und|dann|aber|et|puis|mais|y|luego|pero|e|poi|ma) `)

// asksNew is what a message asks for that isn't in the game yet: "give every world a boss at its end". All monsters, the two
// bosses, the shop where there's one, are those it has.
func (p *gamePlan) asksNew(message string) gameAsks {
	a := readAsks(gameThoseRe.ReplaceAllString(message, "${1}the "), true)
	a.shop = a.shop && p.Shop == nil
	return a
}

var gameThoseRe = regexp.MustCompile(`(?i)(^|[^\pL])(?:all|both|alle|beiden?|(?:the|these|those|my|die|diese|meine)(?: (?:first|last|other|ersten|letzten|anderen))? (?:\d+|two|three|four|five|six|seven|eight|zwei|drei|vier|fünf|sechs|sieben|acht)) `)

// saidIn is whether a message says itself what it's about: the game, or a thing in it. "Make it easier" doesn't.
func (p *gamePlan) saidIn(message string) bool {
	return gameNounRe.MatchString(message) || strings.Contains(thingsMarked(message, p), "@")
}

var (
	gameChangeWordRe = regexp.MustCompile(`[\pL\pN]+`)
	gameChangeTheRe  = regexp.MustCompile(`(?i)(?:(?:the|this|that|my|his|her|its|their|der|die|das|den|dem|le|la|les|el|los|las|il|lo|i|gli) )?@(?: @)*`)
)

// thingsMarked is a message with "@" for each of the game's things: "the last boss", or the name of one, or a word of a name that
// says who it is.
func thingsMarked(message string, p *gamePlan) string {
	s := gameChangeOfRe.ReplaceAllString(message, "$1@$2")
	at := gameChangeWordRe.FindAllStringIndex(s, -1)
	said, marked := make([]string, len(at)), make([]bool, len(at))
	for i, w := range at {
		said[i] = gameSlug(s[w[0]:w[1]])
	}
	for _, k := range p.keys() {
		_, id := gamePieceOf(k)
		if k == "hero" {
			id = p.Hero.ID
		}
		name := strings.Split(id, "-")
		for i := range said {
			if len(id) > 2 && i+len(name) <= len(said) && slices.Equal(said[i:i+len(name)], name) {
				for n := range name {
					marked[i+n] = true
				}
			}
			marked[i] = marked[i] || len(said[i]) > 3 && slices.Contains(name, said[i]) && !slices.Contains([]string{"with", "from", "that", "this", "over", "under", "game", "boss", "place", "back", "down", "last"}, said[i])
		}
	}
	for i := len(at) - 1; i >= 0; i-- {
		if marked[i] {
			s = s[:at[i][0]] + "@" + s[at[i][1]:]
		}
	}
	return gameChangeTheRe.ReplaceAllString(s, "@")
}

// ---------- which pieces, and what about them ----------

const gameWhichWords = `There is a pixel art game: the hero runs to the right by himself, jumps and shoots. The person who plays it says: "%s"

These are its parts, each with its key:
%s

Say what has to be different so that the person gets that, and nothing else. There are five lists, and each may be empty:
- "parts": what a part looks like, how it moves, shoots, hits or sounds. Give the key and, in one or two plain sentences, what is to be different about it. Name only parts the message is about, and leave out all others: what it says of the second world is not about the first. When it says "all monsters" or "the whole game", name each of them.
- "numbers": how hard or how quick something is. "of" is the key of a world, a monster, a boss or a weapon, or "game" for all of it, and "make it" is what it is to become, one of: easier, harder, slower, quicker, stronger, weaker. So what is "too hard" now becomes easier, "too easy" harder, "too fast" slower, "too weak" stronger. Whoever is only to be easier, harder, slower or quicker stands here and not under "parts". For the hero's hearts "of" is "hearts" and "make it" is the number he is to begin with; now it's %v.
- "names": a part that is to have another name: its key and the new name.
- "lives": a monster that is to live in other worlds than now: its key, and the keys of all worlds it lives in then.
- "out": the keys of what is to be taken out of the game. "Take it out" means out of all of it, unless the message names the world it has to leave: that goes into "lives".
If the message is about nothing that is in the game, or can't be done by changing these parts, all five lists are empty, and "why not" tells that person why in one short plain sentence, without a word about these lists.

Answer with this JSON and nothing else:
{"parts": [{"key": "…", "different": "…"}], "numbers": [{"of": "…", "make it": "…"}], "names": [{"key": "…", "name": "…"}], "lives": [{"key": "…", "in": ["…"]}], "out": ["…"], "why not": ""}`

const gameChangeWords = `This is a piece of a pixel art game that a ready frame joins with others. It works. The person who plays the game wants something about it changed.

HOW SUCH A PIECE IS MADE:
%s

THE PIECE AS IT IS:
` + "```" + `js
%s
` + "```" + `

THE PERSON SAID: "%s"

WHAT IS TO BE DIFFERENT ABOUT THIS PIECE: %s

Change exactly that, so that anybody sees it at the first glance, and keep everything else as it is, line for line. Send the whole piece again as one code block, and nothing after it.`

// gameWish is what's to be different, as somebody read it out of the message and a program held it against the game.
type gameWish struct {
	parts   []gamePartWish
	numbers []gameNumberWish
	names   map[string]string   // by their keys
	lives   map[string][]string // the worlds a monster lives in then
	out     []string
	whyNot  string
	over    []string // the parts there was no room for (gamePartsMost),
	other   []string // and what a program left out, since it's of worlds the message doesn't speak of (only)
}

type gamePartWish struct{ key, different string }

type gameNumberWish struct{ of, make string }

func (w *gameWish) nothing() bool {
	return len(w.parts)+len(w.numbers)+len(w.names)+len(w.lives)+len(w.out) == 0
}

var gameNumberWays = []string{"easier", "harder", "slower", "quicker", "stronger", "weaker"}

const gamePartsMost = 12 // of the pieces that are changed for one message

// gameMaps is the entries of a list, 40 at most.
func gameMaps(v any) (out []map[string]any) {
	for _, x := range gameList(v) {
		if m, ok := x.(map[string]any); ok && len(out) < 40 {
			out = append(out, m)
		}
	}
	return out
}

// readGameWish holds an answer against the game: what isn't in it is a fault.
func readGameWish(raw map[string]any, g *gameLaid) (w *gameWish, faults []string) {
	w = &gameWish{names: map[string]string{}, lives: map[string][]string{}, whyNot: gameText(raw["why not"], 200)}
	p := g.plan
	has := func(key string) bool { _, ok := g.pieces[key]; return ok && p.names(key) }
	bad := func(format string, args ...any) { faults = append(faults, "- "+fmt.Sprintf(format, args...)) }
	part := func(key, what string) {
		switch {
		case slices.ContainsFunc(w.parts, func(x gamePartWish) bool { return x.key == key }):
		case len(w.parts) < gamePartsMost:
			w.parts = append(w.parts, gamePartWish{key, what})
		case !slices.Contains(w.over, key):
			w.over = append(w.over, key)
		}
	}
	for _, m := range gameMaps(raw["parts"]) {
		key, what := gameText(m["key"], 80), gameText(m["different"], 500)
		switch {
		case !has(key):
			bad(`"%s" is none of the keys.`, key)
		case what == "":
			bad(`"different" of "%s" is empty.`, key)
		default:
			part(key, what)
		}
	}
	for _, m := range gameMaps(raw["numbers"]) {
		of, how := gameText(m["of"], 80), strings.ToLower(gameText(m["make it"], 40))
		kind, _ := gamePieceOf(of)
		switch {
		case of == "hearts":
			n, ok := gameNumber(m["make it"])
			if !ok {
				if n, ok = gameNumber(strings.TrimSpace(strings.TrimSuffix(how, "hearts"))); !ok {
					bad(`"make it" of "hearts" has to be a number.`)
					continue
				}
			}
			w.numbers = append(w.numbers, gameNumberWish{of, fmt.Sprint(clampInt(int(n), 1, 12))})
		case of != "game" && (!p.names(of) || !slices.Contains([]string{"world", "monster", "boss", "weapon"}, kind)):
			bad(`"of": "%s" is no key of a world, a monster, a boss or a weapon, and not "game" or "hearts".`, of)
		case !slices.Contains(gameNumberWays, how):
			bad(`"make it" of "%s" is "%s": it has to be one of %s.`, of, how, strings.Join(gameNumberWays, ", "))
		case kind == "weapon" && (how == "quicker" || how == "slower"): // that's in its piece: its only number is how hard it hits
			if !has(of) {
				bad(`"%s" is none of the keys.`, of)
				continue
			}
			part(of, "It shoots "+map[string]string{"quicker": "faster", "slower": "slower"}[how]+".")
		default:
			w.numbers = append(w.numbers, gameNumberWish{of, how})
		}
	}
	for _, m := range gameMaps(raw["names"]) {
		key, name := gameText(m["key"], 80), gameText(m["name"], 40)
		s, drawn := gameDrawn(name)
		switch {
		case !p.names(key):
			bad(`"%s" is none of the keys.`, key)
		case !drawn || s == "":
			bad(`The name "%s" can't be drawn: the game has only the letters A to Z.`, name)
		default:
			w.names[key] = s
		}
	}
	for _, m := range gameMaps(raw["lives"]) {
		key := gameText(m["key"], 80)
		kind, _ := gamePieceOf(key)
		var in []string
		for _, v := range gameList(m["in"]) {
			k, id := gamePieceOf(gameText(v, 80))
			if k != "world" || p.world(id) == nil {
				bad(`"%s" is no key of a world.`, gameText(v, 80))
			} else if !slices.Contains(in, id) {
				in = append(in, id)
			}
		}
		switch {
		case kind != "monster" || !p.names(key):
			bad(`"%s" is no key of a monster.`, key)
		case len(in) > 0:
			w.lives[key] = in
		}
	}
	for _, v := range gameList(raw["out"]) {
		key := gameText(v, 80)
		if kind, _ := gamePieceOf(key); !p.names(key) || slices.Contains([]string{"hero", "effects", "music", "coin"}, kind) {
			bad(`"%s" can't be taken out: it's none of the keys of a world, a monster, a weapon, a boss, a thing to pick up or to buy.`, key)
		} else if !slices.Contains(w.out, key) {
			w.out = append(w.out, key)
		}
	}
	w.parts = slices.DeleteFunc(w.parts, func(x gamePartWish) bool { return slices.Contains(w.out, x.key) })
	if w.nothing() && len(faults) == 0 && w.whyNot == "" {
		bad(`All five lists are empty, and "why not" doesn't say why. If the message is about a part of the game, name that part.`)
	}
	return w, faults
}

var (
	worldSaidRe  = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:(first|erste[nrsm]?|premi(?:er|ère)|primer|primo)|(second|zweite[nrsm]?|deuxième|segundo|secondo)|(third|dritte[nrsm]?|troisième|tercer|terzo)|(fourth|vierte[nrsm]?|quatrième|cuarto|quarto)|(fifth|fünfte[nrsm]?|cinquième|quinto)|(sixth|sechste[nrsm]?|sixième|sexto|sesto)|(last|final|letzte[nrsm]?|derni(?:er|ère)|último|ultimo)) (?:world|level|stage|zone|welt|ebene|monde|niveau|mundo|nivel|mondo|livello)(?:$|[^\pL])`)
	worldOrderRe = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:first|second|third|fourth|fifth|sixth|last|final|erste[nrsm]?|zweite[nrsm]?|dritte[nrsm]?|vierte[nrsm]?|letzte[nrsm]?|premi(?:er|ère)|deuxième|troisième|derni(?:er|ère)|primero?|segundo|tercero?|último|primo|secondo|terzo|ultimo)(?:$|[^\pL])`)
	lastBossRe   = regexp.MustCompile(`(?i)(?:last|final|letzte[nrsm]?|dernier|último|ultimo) (?:boss|endgegner|jefe)`)
	worldNoRe    = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:worlds?|levels?|stages?|welt(?:en)?|mondes?|mundos?|mond[oi]) (\d(?:(?: ?(?:[,&+–-]|and|to|und|bis|et|à|y|e|a))+ ?\d)*)(?:$|[^\pL\d])`)
	worldSpanRe  = regexp.MustCompile(`(?i)(?:[–-]|to|bis|à|a) ?$`)
	worldsAllRe  = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:(?:all|every|each|both|other|alle|jede[rsnm]?|beide|anderen?|tous|toutes|chaque|todos|cada|tutti|ogni) (?:\pL+ )?(?:worlds?|levels?|stages?|welt(?:en)?|mondes?|niveaux|mundos?|niveles|mondi|mondo)|everywhere|whole game|überall)(?:$|[^\pL])`)
)

// worldsSaid are the worlds a message speaks of, by their names or as the second one. nil: of none, or of all.
func worldsSaid(message string, p *gamePlan) (ids []string) {
	if worldsAllRe.MatchString(message) || len(worldOrderRe.FindAllString(lastBossRe.ReplaceAllString(message, "boss"), -1)) > len(worldSaidRe.FindAllString(message, -1)) { // "the first world is too hard, the second too easy", "the first and the last world"
		return nil
	}
	add := func(i int) {
		if i >= 0 && i < len(p.Worlds) && !slices.Contains(ids, p.Worlds[i].ID) {
			ids = append(ids, p.Worlds[i].ID)
		}
	}
	for _, m := range worldSaidRe.FindAllStringSubmatch(message, -1) {
		for i := 1; i <= 6; i++ {
			if m[i] != "" {
				add(i - 1)
			}
		}
		if m[7] != "" {
			add(len(p.Worlds) - 1)
		}
	}
	for _, m := range worldNoRe.FindAllStringSubmatch(message, -1) { // level 2 and 3, worlds 2 to 4
		last := 0
		for i, c := range m[1] {
			if n := int(c - '0'); c >= '0' && c <= '9' {
				for k := last + 1; worldSpanRe.MatchString(m[1][:i]) && k < n; k++ {
					add(k - 1)
				}
				add(n - 1)
				last = n
			}
		}
	}
	said := "-" + gameSlug(message) + "-"
	for i, w := range p.Worlds {
		if strings.Contains(said, "-"+gameSlug(w.Name)+"-") {
			add(i)
		}
	}
	return ids
}

func gameSlug(s string) string {
	return strings.Trim(pictureSlugRe.ReplaceAllString(plainLetters.Replace(strings.ToLower(s)), "-"), "-")
}

// only leaves out what belongs to other worlds than those the message speaks of: "everything in the second world darker" had
// come back with the first one as well, twice of two times. What it names by itself stays, and so does the boss, when it
// speaks of one and there's none in those worlds: "make the crab from the first world and the boss blue". Where nothing would
// be left, a world was only named beside it: "give the boss the colors of the first world".
func (w *gameWish) only(message string, p *gamePlan) {
	worlds := worldsSaid(message, p)
	if len(worlds) == 0 {
		return
	}
	said, here := "-"+gameSlug(message)+"-", func(world string) bool { return slices.Contains(worlds, world) }
	named := func(id string) bool { // by its whole name, or its last word: the crab
		last := id[strings.LastIndex(id, "-")+1:]
		return strings.Contains(said, "-"+id+"-") || len(last) > 2 && strings.Contains(said, "-"+last+"-")
	}
	boss := gameBossRe.MatchString(message) && !slices.ContainsFunc(p.allBosses(), func(b *gameBoss) bool { return here(b.World) })
	out := func(key string) bool {
		kind, id := gamePieceOf(key)
		switch kind {
		case "world", "music":
			return p.world(id) != nil && !here(id)
		case "monster":
			m := p.monster(id)
			return m != nil && len(m.Worlds) > 0 && !slices.ContainsFunc(m.Worlds, here) && !named(id)
		case "boss":
			b := p.bossOf(id)
			return b != nil && b.World != "" && !here(b.World) && !named(id) && !boss
		}
		return false
	}
	all := slices.Clone(w.out)
	for _, x := range w.parts {
		all = append(all, x.key)
	}
	for _, x := range w.numbers {
		all = append(all, x.of)
	}
	others := slices.DeleteFunc(slices.Clone(all), func(k string) bool { return !out(k) })
	if len(others) == len(all) {
		return
	}
	slices.Sort(others)
	w.other = slices.Compact(others)
	w.parts = slices.DeleteFunc(w.parts, func(x gamePartWish) bool { return out(x.key) })
	w.numbers = slices.DeleteFunc(w.numbers, func(x gameNumberWish) bool { return out(x.of) })
	w.out = slices.DeleteFunc(w.out, out)
}

var gameBossRe = regexp.MustCompile(`(?i)boss|endgegner|(?:^|[^\pL])jefes?(?:$|[^\pL])`)

// worldAt is the place of a world in the game, from 0. -1: it isn't in it.
func (p *gamePlan) worldAt(id string) int {
	return slices.IndexFunc(p.Worlds, func(w *gameWorld) bool { return w.ID == id })
}

// listed is the game's parts for whoever is to say which of them is meant.
func (g *gameLaid) listed() string {
	p := g.plan
	ranks := []string{"first", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth"}
	which := func(world string) string { // "the second world" is said more often than its name
		s := p.worldName(world)
		if i := p.worldAt(world); i >= 0 && i < len(ranks) {
			s += ", the " + ranks[i] + " world"
		}
		return s
	}
	var out []string
	for _, k := range p.keys() {
		if _, ok := g.pieces[k]; !ok {
			continue
		}
		kind, id := gamePieceOf(k)
		s := "- " + k + ": " + p.titleOf(k)
		if kind == "world" {
			s = "- " + k + ": " + which(id)
		}
		if what := p.whatOf(k); what != "" {
			s += ". " + gameCutAt(what, 170)
		}
		switch kind {
		case "monster":
			m := p.monster(id)
			var in []string
			for _, w := range m.Worlds {
				in = append(in, which(w))
			}
			s += fmt.Sprintf(" (%s, %s; lives in %s)", m.Moves, m.Attacks, andList(in))
		case "boss":
			s += " (at the end of " + which(p.bossOf(id).World) + ")"
		case "weapon":
			s += " (" + p.weapon(id).Shoots + ")"
		case "pickup":
			s += " (" + p.pickup(id).Does + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

// ---------- the way ----------

func (l *hydraLead) changeGame() hydraEnd {
	g := newGameWork(l)
	defer g.close()
	if why := g.goesOn(); why != "" {
		return hydraEnd{Why: why}
	}
	return g.change()
}

func (g *gameWork) change() hydraEnd {
	l := g.l
	if !g.moves {
		_ = l.app.changeRun(l.run, func(r *LongRun, _ *SessionMessage) error { r.Folder = g.old.from; return nil })
	}
	if why := g.cannotWrite(); why != "" {
		return hydraEnd{Why: why}
	}
	if why := g.opensNow(); why != "" {
		return hydraEnd{Why: why}
	}
	g.plan, g.asWas = g.old.plan.clone(), true
	l.named(g.plan.Title + ", changed")
	l.phase("plan", 0, "It's looked up which parts of the game that is")
	wish := g.whichParts()
	l.phaseOver("plan")
	switch {
	case l.stopped():
		return g.changed(nil)
	case wish == nil:
		return hydraEnd{Text: "The game stays as it was: it didn't get clear which part of it you mean. Say it by its name, as in \"make " + g.old.plan.Hero.Name + "'s coat red\".", Says: "Nothing was changed"}
	case wish.nothing():
		return hydraEnd{Text: "The game stays as it was: " + strings.TrimSuffix(firstOf(lowerFirst(wish.whyNot), "nothing in it is what that's about"), ".") + ".", Says: "Nothing was changed"}
	}
	g.wish = wish
	g.renamed(wish)
	g.changeParts(wish)
	if !l.stopped() {
		l.phase("play", 0, "")
		g.changeNumbers(wish)
		if g.altered() {
			g.join(2, "The changed game")
		}
		l.phaseOver("play")
	}
	return g.changed(wish)
}

// whichParts asks which parts of the game a message is about, and what's to be different about them. nil when nobody could say.
func (g *gameWork) whichParts() *gameWish {
	q := fmt.Sprintf(gameWhichWords, g.goal, g.old.listed(), g.old.tune.values()["hearts"]) // "one more heart"
	if g.pointsBack() && g.l.before != "" {
		q = g.l.before + "\n" + q
	}
	job := hydraJob[*gameWish]{Key: "which", Fit: g.quickFirst(), Do: func(ctx context.Context, on hydraLane) (*gameWish, error) {
		p := hydraPrompt{Phase: "plan", Title: "Which parts that is", Doing: "thinking", Words: q, Most: g.most(on, 1500)}
		said, err := g.l.send(ctx, on, p)
		for k := 0; err == nil; k++ {
			raw := gameJSON(said.Text)
			var w *gameWish
			faults := []string{"- " + gameNoJSON()[0].text}
			if raw != nil {
				w, faults = readGameWish(raw, g.old)
				w.only(g.goal, g.old.plan)
			}
			if len(faults) == 0 || k == 2 && w != nil && !w.nothing() { // what's right of it counts
				g.l.says(said.Chat, w.says(g.old.plan))
				return w, nil
			}
			if k == 2 {
				break
			}
			g.l.says(said.Chat, "sent back")
			p.Chat, p.Words = said.Chat, "A program read your answer. What it found:\n"+strings.Join(faults[:min(8, len(faults))], "\n")+"\n\nSend the whole JSON again with that put right."
			said, err = g.l.send(ctx, on, p)
		}
		return nil, firstError(err, errors.New("it can't be read"))
	}}
	return hydraShare(g.l, hydraPool{Tries: 2, Until: gameUntil(2*g.longest(3000), 2*time.Minute, 10*time.Minute)}, []hydraJob[*gameWish]{job})["which"]
}

// pointsBack is whether the message can't be understood without what was said before it: "undo that", "a bit darker still",
// "the crab the same way". Of a clear one nobody needs more than its own words.
func (g *gameWork) pointsBack() bool {
	return gameSameRe.MatchString(g.goal) || !changesGame(g.goal, g.old.plan) || !g.old.plan.saidIn(g.goal)
}

var gameSameRe = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:same|gleiche[nrs]?|genauso|même|mism[oa]|stess[oa])(?:$|[^\pL])`)

// says is what the answer comes to, for its row.
func (w *gameWish) says(p *gamePlan) string {
	var out []string
	for _, x := range w.parts {
		out = append(out, p.titleOf(x.key))
	}
	for _, x := range w.numbers {
		if x.of == "hearts" {
			out = append(out, x.make+" hearts")
		} else if x.of == "game" {
			out = append(out, "all of it "+x.make)
		} else {
			out = append(out, p.titleOf(x.of)+" "+x.make)
		}
	}
	for k := range w.names {
		out = append(out, p.titleOf(k)+": another name")
	}
	for k := range w.lives {
		out = append(out, p.titleOf(k)+": other worlds")
	}
	for _, k := range w.out {
		out = append(out, p.titleOf(k)+": taken out")
	}
	if len(out) == 0 {
		return "nothing in the game"
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// renamed does what's only in the plan: other names, and what's taken out, as long as there's a game without it.
func (g *gameWork) renamed(w *gameWish) {
	p := g.plan
	for _, k := range w.out {
		_, monsters, weapons, _, _ := p.counts(false)
		kind, id := gamePieceOf(k)
		rest := slices.DeleteFunc(slices.Clone(p.Worlds), func(x *gameWorld) bool { return x.ID == id })
		switch {
		case kind == "world" && len(rest) == 0, kind == "monster" && monsters < 2, kind == "weapon" && weapons < 2:
			g.told = append(g.told, p.titleOf(k)+" is still there: without it there would be no game.")
			continue
		case kind == "world":
			ended := p.Worlds[len(p.Worlds)-1].ID == id
			p.Worlds = rest
			if end := rest[len(rest)-1].ID; ended && !slices.ContainsFunc(p.allBosses(), func(x *gameBoss) bool { return x.World == end }) { // who ends the game still does
				for _, x := range p.allBosses() {
					if x.World == id && !slices.Contains(w.out, "boss-"+x.ID) {
						x.World = end
					}
				}
			}
			p.Bosses = slices.DeleteFunc(p.Bosses, func(x *gameBoss) bool { return x.World == id })
			for _, m := range p.Monsters {
				if m.Worlds = slices.DeleteFunc(m.Worlds, func(w string) bool { return w == id }); len(m.Worlds) == 0 {
					m.Worlds = []string{p.Worlds[0].ID}
				}
			}
		case kind == "monster":
			p.Monsters = slices.DeleteFunc(p.Monsters, func(x *gameMonster) bool { return x.ID == id })
		case kind == "weapon":
			p.Weapons = slices.DeleteFunc(p.Weapons, func(x *gameWeapon) bool { return x.ID == id })
		case kind == "pickup":
			p.Pickups = slices.DeleteFunc(p.Pickups, func(x *gamePickup) bool { return x.ID == id })
		case kind == "ware":
			p.Wares = slices.DeleteFunc(p.Wares, func(x *gameWare) bool { return x.ID == id })
		case kind == "boss":
			if p.deep() {
				p.Bosses = slices.DeleteFunc(p.Bosses, func(x *gameBoss) bool { return x.ID == id })
			} else {
				p.Boss = nil
			}
		case kind == "shop":
			p.Shop, p.Wares = nil, nil
		}
		g.told, g.replans = append(g.told, g.old.plan.titleOf(k)+" is out of the game."), true
	}
	if p.deep() {
		p.sortBosses()
	}
	gone := func(world string) bool { return g.old.plan.world(world) != nil && p.world(world) == nil }
	for _, was := range g.old.plan.allBosses() { // who went with a world, or stands and lives somewhere else now
		switch b := p.bossOf(was.ID); {
		case !gone(was.World) || slices.Contains(w.out, "boss-"+was.ID):
		case b == nil || gone(b.World):
			g.told = append(g.told, "The boss "+was.Name+" is out as well, with its world.")
		default:
			g.told = append(g.told, b.Name+" stands at the end of "+p.worldName(b.World)+" now.")
		}
	}
	for _, m := range p.Monsters {
		if was := g.old.plan.monster(m.ID); was != nil && len(was.Worlds) > 0 && !slices.ContainsFunc(was.Worlds, func(x string) bool { return !gone(x) }) && w.lives["monster-"+m.ID] == nil {
			g.told = append(g.told, m.Name+" lives in "+p.worldName(m.Worlds[0])+" now.")
		}
	}
	w.parts = slices.DeleteFunc(w.parts, func(x gamePartWish) bool { return !p.names(x.key) })
	w.numbers = slices.DeleteFunc(w.numbers, func(x gameNumberWish) bool { return g.old.plan.names(x.of) && !p.names(x.of) })
	for k, in := range w.lives {
		_, id := gamePieceOf(k)
		m := p.monster(id)
		in = slices.DeleteFunc(slices.Clone(in), func(w string) bool { return p.world(w) == nil })
		if m == nil || len(in) == 0 || slices.Equal(in, m.Worlds) {
			continue
		}
		var names []string
		for _, w := range in {
			names = append(names, p.worldName(w))
		}
		m.Worlds = in
		g.told, g.replans = append(g.told, m.Name+" lives in "+andList(names)+" now."), true
	}
	for k, name := range w.names {
		n := p.nameOf(k)
		if n == nil || n.Name == name {
			continue
		}
		g.told, g.replans = append(g.told, n.Name+" is called "+name+" now."), true
		n.Name = name
	}
	slices.Sort(g.told)
}

// nameOf is where a piece has its name, nil for one that has none.
func (p *gamePlan) nameOf(key string) *gameNamed {
	kind, id := gamePieceOf(key)
	switch {
	case !p.names(key):
	case kind == "hero":
		return &p.Hero.gameNamed
	case kind == "world":
		return &p.world(id).gameNamed
	case kind == "monster":
		return &p.monster(id).gameNamed
	case kind == "weapon":
		return &p.weapon(id).gameNamed
	case kind == "pickup":
		return &p.pickup(id).gameNamed
	case kind == "boss":
		return &p.bossOf(id).gameNamed
	case kind == "ware":
		return &p.ware(id).gameNamed
	case kind == "shop":
		return &p.Shop.gameNamed
	case kind == "coin":
		return &p.Money.gameNamed
	}
	return nil
}

// altered is whether there's anything to put into the chat.
func (g *gameWork) altered() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.changes)+len(g.tuned) > 0 || g.replans
}

// ---------- a piece ----------

// gameAsPlanned are the faults of a piece that isn't as the plan has it, or that's dark. What somebody wants different may be
// just that, and who's hard to see gets a light line around by the frame.
var gameAsPlanned = []string{"moves", "attacks", "shoots", "sample", "drowns", "dark"}

// codeIn is the code in a piece's file, without the line Hydra puts around it (gamePieceFile). One that somebody wrote by
// themselves is all of it.
func codeIn(file []byte) string {
	s := string(file)
	if m := gameAround.FindStringSubmatch(s); m != nil {
		return strings.TrimSpace(m[1])
	}
	return strings.TrimSpace(s)
}

var gameAround = regexp.MustCompile(`(?s)^/\*.*?\*/ \(\(setTimeout\) => \{ (.*)\n\}\)\(FRAME\.soon\);\s*$`)

func (g *gameWork) changeParts(w *gameWish) {
	defer g.l.phaseOver("pieces")
	if len(w.parts) == 0 { // it's only about numbers, or names
		g.l.phase("pieces", 0, "")
		return
	}
	g.l.phase("pieces", len(w.parts), "")
	until := gameUntil(4*g.longest(9000), 5*time.Minute, time.Hour)
	var jobs []hydraJob[*gameMade]
	fit := g.quickFirst()
	for _, x := range w.parts {
		kind, _ := gamePieceOf(x.key)
		jobs = append(jobs, hydraJob[*gameMade]{Key: x.key,
			Fit:  func(on hydraLane) bool { return kind != "world" && kind != "boss" && kind != "hero" || fit(on) },
			Done: g.keep,
			Do:   func(ctx context.Context, on hydraLane) (*gameMade, error) { return g.changedPiece(ctx, on, x, until) }})
	}
	got := hydraShare(g.l, hydraPool{Tries: 2, Until: until}, jobs)
	for _, x := range w.parts {
		if got[x.key] != nil {
			g.changes = append(g.changes, x.key)
		}
	}
}

// asChanged is the plan with what's different now about the pieces that were changed: whoever adds more later knows it.
func (g *gameWork) asChanged(p *gamePlan, best map[string]*gameMade) *gamePlan {
	if g.wish == nil {
		return p
	}
	p = p.clone()
	for _, x := range g.wish.parts {
		if n := p.nameOf(x.key); n != nil && best[x.key] != nil {
			n.What = gameCutAt(strings.TrimSuffix(n.What, ".")+". "+upperFirst(x.different), 600)
		}
	}
	return p
}

// changedPiece has one piece changed. It's tried as it was too: what was wrong with it before isn't the change's fault.
func (g *gameWork) changedPiece(ctx context.Context, on hydraLane, x gamePartWish, until time.Time) (*gameMade, error) {
	kind, id := gamePieceOf(x.key)
	old := codeIn(g.old.pieces[x.key].file)
	general := func(r gameTried) gameTried {
		r.faults = slices.DeleteFunc(slices.Clone(r.faults), func(f gameFault) bool {
			first, _, _ := strings.Cut(f.key, " ")
			return slices.Contains(gameAsPlanned, first)
		})
		return r
	}
	was := general(g.tried(ctx, gameJob{x.key, 0}, old, 0).gameTried)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	how := g.old.plan.contract(x.key)
	if kind != "music" && kind != "effects" {
		how = gameShapes + "\n\n" + how
	}
	if id != "" {
		how += fmt.Sprintf("\nThe id in the first line stays %q.", id)
	}
	title := g.old.plan.titleOf(x.key)
	look := 2
	if kind == "music" || kind == "effects" {
		look = 0
	}
	q := hydraPrompt{Phase: "pieces", Title: title, Doing: "writing", Words: fmt.Sprintf(gameChangeWords, how, old, g.goal, x.different), Most: g.most(on, 4000)}
	said, err := g.l.send(ctx, on, q)
	var best *gameMade // what can be used, with the fewest faults it didn't have before
	fewest := 0
	for k := 0; err == nil; k++ {
		m := g.tried(ctx, gameJob{x.key, 1}, gameCodeOf(said.Text), look)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		m.gameTried = general(m.gameTried)
		if strings.Join(strings.Fields(m.js), " ") == strings.Join(strings.Fields(old), " ") {
			m.faults = append(m.faults, gameFault{key: "same", text: "It is the same as before, word for word: nothing about it was changed."})
		}
		had := faultKeys(was.faults)
		fresh := slices.DeleteFunc(slices.Clone(m.faults), func(f gameFault) bool { return slices.Contains(had, f.key) })
		if (usable(m.gameTried) || !usable(was)) && !slices.ContainsFunc(fresh, func(f gameFault) bool { return f.key == "same" || slices.Contains(gameFatal, f.key) }) && (best == nil || len(fresh) < fewest) {
			best, fewest = m, len(fresh)
		}
		if best != nil {
			g.l.says(said.Chat, map[bool]string{true: "changed, and works", false: "changed, " + best.says(k)}[fewest == 0 && !best.read])
		} else {
			g.l.says(said.Chat, m.says(k))
		}
		if len(fresh) == 0 || k == 3 || best != nil && k == 2 || time.Until(until) < 40*time.Second {
			break
		}
		q.Chat, q.Words = said.Chat, fmt.Sprintf(gameBack, faultLines(fresh, 6))
		said, err = g.l.send(ctx, on, q)
	}
	if best != nil {
		if best.at != "" {
			g.shows(said.Chat, title, best.at)
		}
		return best, nil
	}
	return nil, firstError(err, errors.New("it isn't as it should be"))
}

// ---------- how hard, and how quick ----------

// changeNumbers changes what's only a number, and has the robot play until it shows: of so many tries one more in seven gets
// past, or one less.
func (g *gameWork) changeNumbers(w *gameWish) {
	if len(w.numbers) == 0 {
		return
	}
	p, tune := g.thePlan(), g.old.begins()
	raw := func(name string, v any) { g.hand[name], g.tuned = v, append(g.tuned, name) }
	var worlds, bosses []int
	harder := map[int]bool{}
	numbers, first := slices.Clone(w.numbers), func(x gameNumberWish) int { return map[bool]int{true: 0, false: 1}[x.of == "game"] }
	slices.SortStableFunc(numbers, func(a, b gameNumberWish) int { return first(a) - first(b) }) // what's named by itself has the last word
	for _, x := range numbers {
		kind, id := gamePieceOf(x.of)
		more := x.make == "harder" || x.make == "quicker" || x.make == "stronger"
		title := strings.TrimPrefix(g.old.plan.titleOf(x.of), "The weapon ")
		switch {
		case x.of == "hearts":
			n, _ := gameNumber(x.make)
			raw("hearts", n)
			g.told = append(g.told, fmt.Sprintf("The hero begins with %s now.", countOf(int(n), "heart", "hearts")))
		case x.of == "game" && (x.make == "slower" || x.make == "quicker"):
			was, _ := gameNumber(tune.values()["speed"])
			raw("speed", math.Round(min(max(was*map[bool]float64{true: 1.2, false: .82}[more], 60), 220)))
			g.told = append(g.told, "The game goes "+map[bool]string{true: "faster", false: "slower"}[more]+" now.")
		case kind == "monster" && (x.make == "slower" || x.make == "quicker"):
			was := tune.slow[id]
			if was == 0 {
				was = 1
			}
			raw("slow:"+id, round2(min(max(was*map[bool]float64{true: 1.4, false: .65}[more], .2), 3)))
			g.told = append(g.told, title+" is "+x.make+" now.")
		case kind == "monster": // stronger or weaker: how quick it is, and with it how often it hits
			was := tune.slow[id]
			if was == 0 {
				was = 1
			}
			raw("slow:"+id, round2(min(max(was*map[bool]float64{true: 1.25, false: .75}[more], .2), 3)))
			g.told = append(g.told, title+" is "+x.make+" now.")
		case kind == "weapon":
			was := tune.power[id]
			if was == 0 {
				was = 1
			}
			raw("power:"+id, math.Round(min(max(was*map[bool]float64{true: 1.45, false: .65}[more], .05), 20)*1000)/1000)
			g.told = append(g.told, title+" is "+map[bool]string{true: "stronger", false: "weaker"}[more]+" now.")
		case kind == "boss":
			if i := g.bossAt(id); i >= 0 {
				bosses, harder[-1-i] = append(bosses, i), more
			}
		case kind == "world":
			if i := p.worldAt(id); i >= 0 {
				worlds, harder[i] = append(worlds, i), more
			}
		case x.of == "game":
			for i := range p.Worlds {
				worlds, harder[i] = append(worlds, i), more
				if g.bossOfWorld(i) != nil {
					bosses, harder[-1-i] = append(bosses, i), more
				}
			}
		}
	}
	if len(worlds)+len(bosses) > 0 {
		slices.Sort(worlds)
		slices.Sort(bosses)
		g.playNumbers(slices.Compact(worlds), slices.Compact(bosses), harder)
	}
}

// bossOfWorld is the boss at the end of the world with that number, nil for none.
func (g *gameWork) bossOfWorld(i int) *gameBoss {
	p := g.thePlan()
	for _, b := range p.allBosses() {
		if b.World == p.Worlds[i].ID || b.World == "" && i == len(p.Worlds)-1 {
			return b
		}
	}
	return nil
}

func (g *gameWork) bossAt(id string) int {
	for i := range g.thePlan().Worlds {
		if b := g.bossOfWorld(i); b != nil && b.ID == id {
			return i
		}
	}
	return -1
}

// playNumbers makes worlds and bosses easier or harder until the robot feels it.
func (g *gameWork) playNumbers(worlds, bosses []int, harder map[int]bool) {
	p := g.thePlan()
	laid := *g.old
	laid.plan, laid.hand = p, g.hand
	step := func(more bool) float64 { return map[bool]float64{true: 1.18, false: .82}[more] }
	set := func(i int, boss bool, t *gameTune, share string) {
		w := p.Worlds[i]
		g.mu.Lock()
		defer g.mu.Unlock()
		if boss {
			b := g.bossOfWorld(i)
			g.hand["boss:"+b.ID] = map[string]any{"hp": t.boss[b.ID].HP, "ease": t.boss[b.ID].Ease}
			g.tuned = append(g.tuned, "boss:"+b.ID)
			g.told = append(g.told, fmt.Sprintf("%s is %s now%s.", b.Name, map[bool]string{true: "harder", false: "easier"}[harder[-1-i]], share))
			return
		}
		g.hand["hard:"+w.ID] = t.hard[i]
		g.tuned = append(g.tuned, "hard:"+w.ID)
		g.told = append(g.told, fmt.Sprintf("%s is %s now%s.", w.Name, map[bool]string{true: "harder", false: "easier"}[harder[i]], share))
	}
	more := func(t *gameTune, i int, boss, more bool) {
		k := step(more)
		if boss {
			b := g.bossOfWorld(i)
			q, ok := t.boss[b.ID]
			if !ok {
				q = gameBossTune{HP: 34, Ease: 1}
			}
			t.boss[b.ID] = gameBossTune{HP: math.Round(min(max(q.HP*k, 5), 900)), Ease: round2(min(max(q.Ease*(1+(k-1)/2), .3), 2.2))}
			return
		}
		t.hard[i] = round2(min(max(t.hard[i]*k, .2), 4))
	}
	blind := func() { // nobody can play here: two steps
		t := laid.begins()
		for _, i := range worlds {
			more(t, i, false, harder[i])
			more(t, i, false, harder[i])
			set(i, false, t, "")
		}
		for _, i := range bosses {
			more(t, i, true, harder[-1-i])
			more(t, i, true, harder[-1-i])
			set(i, true, t, "")
		}
	}
	if g.blind.Load() {
		blind()
		return
	}
	err := laid.robot(g.l.ctx, gameChromes, time.Now().Add(80*time.Second), func(r *gameRobot) error {
		if err := r.income(nil); err != nil { // what somebody has bought who comes there
			return err
		}
		var mu sync.Mutex
		type one struct {
			i    int
			boss bool
		}
		var all []one
		for _, i := range worlds {
			all = append(all, one{i, false})
		}
		for _, i := range bosses {
			all = append(all, one{i, true})
		}
		return r.crew.each(len(all), func(t *gameTab, k int) error {
			x := all[k]
			up := harder[x.i]
			if x.boss {
				up = harder[-1-x.i]
			}
			measure := func() (float64, error) {
				if x.boss {
					var m fightPlayed
					err := t.ask(r.with(nil)+fmt.Sprintf("TRY.bossfight(%d, %d, %s, 1)", x.i, gameFights, jsArg(r.kits[x.i])), gamePlayTime, &m)
					return m.Won / float64(gameFights), err
				}
				var m levelPlayed
				err := t.ask(r.with(nil)+fmt.Sprintf("TRY.level(%d, %d, 0, %s)", x.i, gameLevels, jsArg(r.kits[x.i])), gamePlayTime, &m)
				return m.Past / max(m.Of, 1), err
			}
			first, err := measure()
			if err != nil {
				return err
			}
			now := first
			for n := 1; n <= 8; n++ {
				r.mu.Lock()
				more(r.tune, x.i, x.boss, up)
				r.mu.Unlock()
				if now, err = measure(); err != nil {
					return err
				}
				if n >= 2 && (up && (now <= first-.14 || now < .55) || !up && (now >= max(first+.14, .7) || now > .97)) || r.late() {
					break
				}
			}
			mu.Lock()
			defer mu.Unlock()
			r.mu.Lock()
			defer r.mu.Unlock()
			share := fmt.Sprintf(": of 100 tries a program with a person's hands gets past in %.0f, and before it did in %.0f", 100*now, 100*first)
			if math.Abs(now-first) < .02 {
				share = ""
			}
			set(x.i, x.boss, r.tune, share)
			return nil
		})
	})
	if err != nil && g.l.ctx.Err() == nil {
		log.Printf("hydra: the robot couldn't try how hard it is: %v", err)
		blind()
	}
}

// ---------- the end ----------

// notDone is what the message may have asked for as well, and why it's as it was: more parts than are changed in one go,
// parts of worlds it doesn't speak of, and what's to be new.
func (w *gameWish) notDone(p *gamePlan, message string) (out []string) {
	names := func(keys []string) string {
		var l []string
		for _, k := range keys {
			l = append(l, lowerFirst(p.titleOf(k)))
		}
		return andList(l)
	}
	if len(w.over) > 0 {
		out = append(out, fmt.Sprintf("Not changed yet: %s. In one go it's %s parts at most, so ask for these once more", names(w.over), numberWord(gamePartsMost)))
	}
	if len(w.other) > 0 {
		var worlds []string
		for _, id := range worldsSaid(message, p) {
			worlds = append(worlds, p.worldName(id))
		}
		out = append(out, fmt.Sprintf("Not touched, since you speak of %s: %s", andList(worlds), names(w.other)))
	}
	var fresh []string
	a := p.asksNew(message)
	for _, x := range [][2]string{{"worlds", "worlds"}, {"monsters", "monsters"}, {"weapons", "weapons"}, {"pickups", "things to pick up"}, {"bosses", "bosses"}, {"wares", "things to buy"}} {
		if a.n[x[0]] > 0 || a.each[x[0]] > 0 {
			fresh = append(fresh, "more "+x[1])
		}
	}
	if a.shop {
		fresh = append(fresh, "a shop")
	}
	if len(fresh) > 0 {
		out = append(out, fmt.Sprintf("Not added yet: %s. That's a message of its own", andList(fresh)))
	}
	return out
}

// changed is the reply: what's different now, as far as it's in the game that's shown.
func (g *gameWork) changed(w *gameWish) hydraEnd {
	v := g.shown
	if v == nil {
		why := firstOf(g.last, "no change came that works in it")
		if len(g.told) > 0 && !g.altered() { // the only weapon was to be taken out
			why = lowerFirst(strings.Join(g.told, " "))
		}
		if g.l.stopped() {
			why = "it was stopped before anything was changed"
		}
		return hydraEnd{Text: "The game stays as it was: " + strings.TrimSuffix(why, ".") + "." + g.asBefore(), Says: "Nothing was changed"}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "**%s** is changed.\n", v.plan.Title)
	var changes, told []string
	for _, x := range w.parts {
		title := g.old.plan.titleOf(x.key)
		if c := v.pieces[x.key]; c.js == "" || !slices.Contains(g.changes, x.key) {
			told = append(told, title+" is as it was: no change to it came that works.")
			continue
		}
		told, changes = append(told, title+": "+sentence(lowerFirst(x.different))), append(changes, x.key)
	}
	for _, s := range slices.Concat(told, g.told, w.notDone(g.old.plan, g.goal)) {
		b.WriteString("\n- " + sentence(upperFirst(s)))
	}
	b.WriteString("\n\nEverything else in it is as it was.")
	if s := g.keptWords(); s != "" {
		b.WriteString(s)
	}
	b.WriteString("\n\n" + g.triedOut(v))
	if n := len(changes); n > 0 {
		var files []string
		for _, k := range changes[:min(n, 4)] {
			files = append(files, "`"+path.Join(g.old.in, k+".js")+"`")
		}
		s := fmt.Sprintf("\n\n%s %s new.", andList(files), map[bool]string{true: "is", false: "are"}[len(files) == 1])
		if len(g.kept) > 0 {
			s += fmt.Sprintf(" As %s before, %s in `%s/%s`: put %s back, and load the page again, if you liked that better.", map[bool]string{true: "it was", false: "they were"}[n == 1], map[bool]string{true: "it's", false: "they're"}[n == 1], gameBefore, g.kept[len(g.kept)-1], map[bool]string{true: "it", false: "them"}[n == 1])
		}
		b.WriteString(s)
	}
	return hydraEnd{Text: b.String(), Says: shortLine("What was to change: "+w.says(g.old.plan), 200)}
}
