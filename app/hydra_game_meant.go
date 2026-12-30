package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// A message that counts the worlds and the monsters of a pixel game means one of this kind, and nobody has to be asked. "Two
// worlds, four monsters and two weapons" had gone to one computer, since the model that was asked took it for a small game
// (Dec 29 2026). It's only for the clear ones: all others are asked about as before (askWay).

var (
	gameKindRe = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(?:pixel(?:[- ]?(?:art|game|spiel|grafik|look|stil|style))?|2-?d|(?:8|16)[- ]?bit|retro|arcade|platformer|side[- ]?scroll(?:er|ing)|jump[- ]?(?:and|'?n'?|&|und)[- ]?(?:run|shoot)|run[- ]?(?:and|'?n'?|&)[- ]?gun)(?:$|[^\pL\pN])`)
	gameNounRe = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:pixel|jump|video|retro|arcade)?-?(?:games?|platformer|shooter|side[- ]?scroller|jump[- ]?(?:and|'?n'?|&|und)[- ]?(?:run|shoot)|run[- ]?(?:and|'?n'?|&)[- ]?gun|spiele?|jeu|juego|gioco)(?:$|[^\pL])`)

	// another kind of game, or one for another program: the model that's asked knows more about those
	gameOtherRe = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(?:3-?d|three\.?js|voxels?|first[- ]person|isometric|top[- ]down|puzzles?|match[- ]?(?:3|three)|tetris|sokoban|snake|pong|breakout|cards?|deck|solitaire|poker|chess|checkers|board ?games?|dice|quiz|trivia|word game|race|races|racing|racer|karts?|text[- ](?:based|adventure)|visual novel|point[- ]and[- ]click|rpg|jrpg|role[- ]playing|turn[- ]based|strategy|tower defen[cs]e|city[- ]?builders?|simulat(?:or|ion)|farming|idle|clicker|multiplayer|two[- ]player|online|godot|unity|unreal|gamemaker|pygame|python|phaser|c\+\+|c#|java|rust|scratch|roblox|minecraft|rätsel|kartenspiel|brettspiel|rennspiel|rennen|carreras?|cartes|cartas|rompecabezas|course|gara|carte)(?:$|[^\pL\pN])`)

	// words about a game, and not a game
	gameAboutRe = regexp.MustCompile(`(?i)^\W*(?:how|what|why|which|when|where|who|whose|is|are|was|were|do|does|did|should|has|have|explain|tell|compare|summari[sz]e|translate|review|list|name|wie|was|warum|welche[rs]?|wann|wo|wer|ist|sind|erkläre?|comment|pourquoi|quel(?:le)?s?|est-ce|cómo|por qué|cuál|qué|come|perché|quale)\b` +
		`|\b(?:ideas?|names|concept|design doc(?:ument)?|gdd|document|story|stories|poster|trailer|logo|cover|soundtrack|song|review|essay|article|blog|plot|script for|description|pitch|spreadsheet|table|list of|summary|sprites?|tilesets?|assets?|ideen|namen|konzept|geschichte|ask me|let's talk|don't (?:build|make|start)|frag mich)\b`)

	// a question is a wish only when somebody is asked to make it: "can you make me …?"
	gameQuestionRe = regexp.MustCompile(`[^.!?\n]*\?`)
	gamePoliteRe   = regexp.MustCompile(`(?i)^\W*(?:(?:hey|hi|hello|so|ok|okay|and|please)\W+)*(?:(?:can|could|would|will) (?:you|u|we)|kannst du|könntest du|würdest du|können sie|könnten sie|(?:tu )?(?:peux|pourrais)|(?:vous )?(?:pouvez|pourriez)|puedes|podrías|puoi|potresti)\b`)
)

// gameAskers are the words that may stand before the game's name when it's the game that's wanted: who wants it, and what it's
// like. "Make a landing page for my pixel game" and "homework: in a pixel game" have others.
var gameAskers = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`a an another one new next big small little large huge giant tiny long short cool nice fun funny great good real complete whole full detailed rich deep colorful colourful beautiful pretty cute scary dark classic old school fashioned styled action adventure
 pixel pixelated art style look 2d 8 16 8bit 16bit bit retro arcade platform side scrolling scroller jump run n gun shoot spiel grafik stil
 hey hi hello ok okay so well and now then please pls plz thanks thank just maybe really let's lets can could would will you u we we'd we'll i i'd i'll us me want wanna need like love to have make makes build create write code program design develop give do it
 ein eine einen großes grosses kleines neues schönes cooles tolles lustiges buntes und jetzt noch mal hallo ich wir du mir uns möchte möchten will wollen hätte hätten gern gerne brauche bitte kannst könntest mach mache macht bau baue bastel bastle programmier programmiere erstell erstelle entwickle schreib
 un une grand petit nouveau joli beau bon salut bonjour et maintenant je j'aimerais on nous moi voudrais veux aimerais s'il te vous plaît peux pourrais fais fait faire crée créer
 una gran grande pequeño nuevo hola y ahora yo quiero quisiera necesito me nos puedes podrías por favor haz hazme crea créame hacer
 uno piccolo nuovo bel ciao e adesso ora voglio vorrei mi ci puoi potresti per favore fai fammi creami creare fare`) {
		m[w] = true
	}
	return m
}()

// gameHalves make the word "game" the first half of another one: a game design isn't a game.
var gameHalves = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("s design designer dev developer developers development studio studios night nights plan planner idea ideas jam engine engines show store website webpage site page landing trailer tester title manual guide wiki menu club magazine blog event party boy map maps character characters level levels webseite seite abend entwickler") {
		m[w] = true
	}
	return m
}()

// meansGame is whether a message asks for a new game of this kind so clearly that a program can say so: it names a pixel or
// 2D game, and at least two of worlds, monsters, weapons and bosses by a number above one.
func meansGame(message string) bool {
	if len(message) > 4000 || !gameKindRe.MatchString(message) || !gameNounRe.MatchString(message) || gameOtherRe.MatchString(message) || gameAboutRe.MatchString(message) {
		return false
	}
	return gameWished(message) && readAsks(message, false).numbered() > 1
}

// gameWished is whether the game itself is what's wanted, and not something about one: before its name there's nothing but who
// wants it and what it's like, and nothing is asked about it.
func gameWished(message string) bool {
	s := strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(message), "’", "'"), "2-d", "2d")
	at := gameNounRe.FindStringIndex(s)
	if at == nil || slices.ContainsFunc(gameQuestionRe.FindAllString(s, -1), func(q string) bool { return !gamePoliteRe.MatchString(q) }) {
		return false
	}
	words := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' })
	}
	if behind := words(s[at[1]:]); len(behind) > 0 && gameHalves[strings.Trim(behind[0], "'")] {
		return false
	}
	return !slices.ContainsFunc(words(s[:at[0]]), func(w string) bool { return !gameAskers[strings.Trim(w, "'")] })
}

// numbered is of how many kinds it wants more than one, by a number.
func (a gameAsks) numbered() (n int) {
	for _, what := range []string{"worlds", "monsters", "weapons", "bosses"} {
		if a.n[what] > 1 || a.each[what] > 0 && a.n["worlds"] > 1 {
			n++
		}
	}
	return n
}

// gameMeant is the way for a pixel game when the message clearly means one, nil when somebody has to be asked. In a chat that
// has one it may be more for it that's meant; only a clear change to what's in it is known here (hydra_game_change.go). Behind
// another reply "make it a bit easier" is about that one.
func (l *hydraLead) gameMeant(s *Session) (*hydraWay, string) {
	if len(gamesOfChat(s)) > 0 {
		if g, err := readGame(gameOfChat(s, l.goal)); err == nil && changesGame(l.goal, g.plan) && (g.plan.saidIn(l.goal) || gameWasLast(s)) {
			return hydraChangeGameWay(s), "It's a change to the game that's here, so only that is made anew."
		}
		return nil, ""
	}
	if !meansGame(l.goal) {
		return nil, ""
	}
	for _, w := range l.hydraWays(s) {
		if w.id == "game" {
			worlds := ""
			if n := readAsks(l.goal, false).n["worlds"]; n > 1 {
				worlds = fmt.Sprintf(" with %s worlds", numberWord(n))
			}
			return w, "It's a game" + worlds + " whose parts are made one by one, so all your computers take part."
		}
	}
	return nil, ""
}

// gameWasLast is whether the last reply before this message was the chat's game, or something done to it. The message, and its
// own reply that's still empty, are the last two.
func gameWasLast(s *Session) bool {
	for i := len(s.Messages) - 3; i >= 0; i-- {
		if m := &s.Messages[i]; m.Role == "assistant" {
			return m.LongRun != nil && (m.LongRun.Kind == "hydra-game" || m.LongRun.Kind == "hydra-more" || m.LongRun.Kind == "hydra-change")
		}
	}
	return false
}
