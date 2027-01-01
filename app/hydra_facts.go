package main

import (
	"regexp"
	"slices"
	"strings"
)

// Facts by the others. When one computer builds a page, an app or a game about real things, the person's other computers look up the
// facts for it on the web meanwhile: the heights of ten mountains, the dates of sixteen earthquakes, each value with the page it stands
// on. (The user's yes to that, Dec 31 2026: "The Studio builds while the others look up facts on the web for it.") That day one model
// alone had built a globe of sixteen earthquakes and eruptions, and six of them had never happened. It had read the right lists. Then its
// window was full, all it had read was taken out, and it wrote the events from memory.
//
// The chat's own model gets one short question first: what should be looked up (hydraFactsWords)? Each list then is a table of Hydra's own
// (hydra_table.go), in a chat that shows only through this reply. Its rows go into facts.js beside the page, which reads them as it runs
// (hydra_facts_out.go): so nobody types them over, and none is lost when a window fills. With nobody else there, off the web, in a chat
// without tools or with Hydra off all is as it was before, and nobody is asked anything.
//
// Who calls what:
//
//	hydraTakes (hydra_lead.go)  looksUp, once it's clear that one computer writes the reply
//	a table (hydra_table.go)    plans with its columns, brings with its rows, time
//	the reply                   line with the message, back with a tool's result, before the person gets its page, left and note at its
//	                            end, ends whatever became of it; and now for the panel under it

// hydraFactsWords asks what to look up. It was tried with 115 real messages on Dec 31 2026: lists came for 19 of the 20 pages that needed some, and for
// none of 86 that didn't. That holds for these words and with the three things a program sees to: factsShownRe before it's asked, and
// factsIn with the answer.
const hydraFactsWords = `Somebody's request is below. When it asks for a web page, an app, a game or a 3D scene, one computer builds that, and several others can look up facts for it on the web meanwhile, each value with the page it stands on. Say what they should look up.

It's for lists of things that really exist, with the same few facts about each, which will be shown, drawn, sorted or compared in what's built: places, people, events, machines, buildings, works, animals, companies, and also the gods and creatures of old myths.

Answer with this JSON and nothing else, in this order:
{"builds": "a page with lighthouses to compare", "words": "the 12 tallest lighthouses in the world with their real heights", "lists": [{"name": "lighthouses", "ask": "A table of the 12 tallest lighthouses in the world: country, height in meters, the year it was first lit, what it's built of."}]}

- "builds" is what's to be built, in a few words. When the request wants something else than a page, an app, a game or a 3D scene, like an answer, a text, a table, a plan or a picture, it's "nothing", "words" is "" and "lists" is [].
- "words" are the words of the request that want real facts shown, copied exactly as they stand there. Real facts are what somebody could look up and find wrong: a figure, a date, a name, a result. Things that only have to look right, like the plants in a greenhouse, a gate in a garden or the machines in an old factory, are no such words, and neither is what the game or the page makes up. When there are no such words, it's "", and "lists" is [].
- "ask" is for somebody who doesn't know the request. It says which things, how many of them, and the three to eight facts about each that what's built needs most. Take the number from the request. If it gives none, take as many as it needs, 12 at most. Write it in the language of the request.
- If it's clear which things are meant, name every one of them in "ask". If that has to be found out first, like the newest, the largest or last year's, say how many there should be and what they have to be.
- Things that need different facts are two lists. Two is the most, and the one that's needed most comes first.
- "name" is one plain English word for the things, in small letters.
- Leave out what's made up for this request, like the price of a ticket to a festival that doesn't exist or how strong a card in a game is. Leave out links and places on a map as well: those come by themselves.
- "lists" is [] as well when fewer than five real things are in it.

The request:
%s`

const (
	factsTokens = 400 // its answer's
	factsLists  = 2   // at most: one answer had four
)

// factsShownRe is a word for something that's shown or played, in the seven languages that Chimera knows by their words (hydra_pile_tongue.go).
// Without one nobody is asked, so a letter or a report doesn't wait for one more question.
var factsShownRe = gameWords(
	// in several of them
	`3[- ]?d|(?:three|3)[- ]dimensional|three[-. ]?js|web-?gl|html5?|(?:web[- ]?)?apps?|browsers?|dashboards?|globes?|atlas(?:es)?|simulators?|viewers?|showrooms?|museums?|web[- ]?sites?|sites?|scenes?|interacti(?:ve|ves|f|fs)|interaktiv\pL*|interactiv[oa]s?|interattiv[oaei]|interativ[oa]s?`,
	// English
	`(?:(?:web|home|landing|start)[- ]?)?pages?|games?|maps?|explorers?|simulations?|visuali[sz](?:ations?|ers?)|exhibitions?|exhibits?`,
	// German
	`(?:(?:web|internet|start)[- ]?)?seiten?|homepages?|(?:(?:browser|video|computer|lern|quiz|karten|brett|strategie|rate)[- ]?)?spiele?n?|(?:(?:welt|land|stadt|stern|sternen|see)[- ]?)?karten?|(?:welt|erd)kugel|glob(?:us|en)|szenen?|simulation(?:en)?|simulatoren|betrachter|muse(?:um|en)|ausstellung(?:en)?|visualisierung(?:en)?`,
	// French
	`applis?|applications?|jeux?|cartes?|mappemondes?|planisphères?|tableaux? de bord|explorateurs?|simulateurs?|musées?|visionneuses?|scènes?|navigateurs?|expositions?|visualisations?`,
	// Spanish and Portuguese
	`p[aá]ginas?|webs?|s[ií]tios?|aplicaci[oó]n(?:es)?|aplicativos?|aplica(?:ção|ções)|(?:v[ií]deo)?(?:juego|jogo)s?|globos?|mapas?|mapamundis?|mapa-?m[uú]ndi|paneles|panel|pain[eé](?:l|is)|explorador(?:es)?|simulador(?:es)?|simulaci[oó]n(?:es)?|simula(?:ção|ções)|museos?|museus?|visor(?:es)?|visualizador(?:es)?|escenas?|cenas?|navegador(?:es)?|exposici[oó]n(?:es)?|exposi(?:ção|ções)`,
	// Italian
	`pagin[ae]|sit[oi]|applicazion[ei]|(?:video)?gioc(?:o|hi)|mapp[ae]|mappamond[oi]|cruscott[oi]|esplorator[ei]|simulator[ei]|simulazion[ei]|atlant[ei]|muse[oi]|visualizzator[ei]|scen[ae]`,
	// Dutch
	`(?:(?:web|home)[- ]?)?pagina(?:['’]s)?|spel(?:len|letjes?)?|(?:(?:wereld|land)[- ]?)?kaart(?:en)?|wereldbol(?:len)?|verkenners?|simulaties?|musea|sc[eè]nes?|tentoonstelling(?:en)?`)

// factsFileRe is a wish for all in one file, which a page with its facts beside it isn't. (What's said of files in English fromOneHand knows.)
var factsFileRe = gameWords(`self[- ]?contained`, `datei(?:en)?|fichiers?|archivos?|ficheros?|arquivos?|ficheiros?|bestand(?:en)?`)

// factAsk is one list to look up, in the model's words.
type factAsk struct{ name, ask string }

// factsIn reads what should be looked up. None, when it isn't a page or the like that's built, or the words that are said to want facts aren't the
// message's: a model that makes those up makes up the things as well.
func factsIn(answer, message string) (asks []factAsk) {
	var a struct {
		Builds, Words string
		Lists         []struct{ Name, Ask string }
	}
	if !readJSONOf(answer, &a) || !factsStand(a.Words, message) {
		return nil
	}
	if b := strings.Trim(a.Builds, " .\"'"); b == "" || strings.EqualFold(b, "nothing") {
		return nil
	}
	for _, x := range a.Lists[:min(len(a.Lists), factsLists)] {
		if ask := strings.TrimSpace(x.Ask); ask != "" {
			asks = append(asks, factAsk{firstOf(shortLine(strings.ToLower(strings.TrimSpace(x.Name)), 40), "things"), ask})
		}
	}
	return asks
}

var factsWordRe = regexp.MustCompile(`\pL+|\pN+`)

// factsStand is whether six in ten of the words that were copied out of a message stand in it, or more: those of four letters or more, and the
// numbers. One that begins as a word of the message does counts as there.
func factsStand(words, message string) bool {
	has, n, all := factsWordRe.FindAllString(strings.ToLower(message), -1), 0, 0
	for _, w := range factsWordRe.FindAllString(strings.ToLower(words), -1) {
		r := []rune(w)
		if len(r) < 4 && (w[0] < '0' || w[0] > '9') {
			continue
		}
		all++
		begins := string(r[:min(len(r), 5)])
		if slices.ContainsFunc(has, func(h string) bool { return strings.HasPrefix(h, begins) }) {
			n++
		}
	}
	return all > 0 && 10*n >= 6*all
}
