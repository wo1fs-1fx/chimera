package main

import (
	"fmt"
	"regexp"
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
		`|\b(?:ideas?|names|concept|design doc(?:ument)?|gdd|document|story|stories|poster|trailer|logo|cover|soundtrack|song|review|essay|article|blog|plot|script for|description|pitch|spreadsheet|table|list of|summary|sprites?|tilesets?|assets?|ideen|namen|konzept|geschichte)\b`)
)

// meansGame is whether a message asks for a new game of this kind so clearly that a program can say so: it names a pixel or
// 2D game, and at least two of worlds, monsters, weapons and bosses by a number above one.
func meansGame(message string) bool {
	if len(message) > 4000 || !gameKindRe.MatchString(message) || !gameNounRe.MatchString(message) || gameOtherRe.MatchString(message) || gameAboutRe.MatchString(message) {
		return false
	}
	return readAsks(message, false).numbered() > 1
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
// has one it may be more for it that's meant; only a clear change to what's in it is known here (hydra_game_change.go).
func (l *hydraLead) gameMeant(s *Session) (*hydraWay, string) {
	if len(gamesOfChat(s)) > 0 {
		if g, err := readGame(gameOfChat(s, l.goal)); err == nil && changesGame(l.goal, g.plan) {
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
