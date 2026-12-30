package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// What's in a chat's pixel game (hydra_game.go), for a model that's asked about it and can't open its files. "Which boss has
// the most health?" had got the name of the one with 20, where another has 36 (Dec 29 2026): nothing in the chat said it, so
// it was a guess. A question goes with a line now that says what the game is made of and with what numbers. It's kept with
// the message, so every later turn sends the same, and it comes again once something about the game has changed.

const gameToldMost = 6500 // characters: a game with eight worlds says less about each thing

// gameLineOf is that line for a message, "" when the chat has no game, or when it says so already.
func gameLineOf(s *Session, message string) string {
	dir := gameOfChat(s, message)
	if dir == "" {
		return ""
	}
	g, err := readGame(dir)
	if err != nil { // somebody is changing it just now
		return ""
	}
	line := g.told()
	for _, m := range slices.Backward(compactedMessages(s)) {
		if m.GameLine != "" {
			if m.GameLine == line {
				return ""
			}
			break
		}
	}
	return line
}

// told is the game in words. What of each thing's look is said gets shorter until all of it fits.
func (g *gameLaid) told() (says string) {
	for _, look := range []int{150, 70, 0} {
		if says = g.toldWith(look); len(says) <= gameToldMost {
			return says
		}
	}
	return says[:gameToldMost] + "…]"
}

var (
	gameHPRe   = regexp.MustCompile(`\bhp\s*:\s*(\d+(?:\.\d+)?)`)
	gameAmmoRe = regexp.MustCompile(`\bammo\s*:\s*(\d+)`)
)

func (g *gameLaid) toldWith(look int) string {
	p, t := g.plan, g.tune
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	what := func(s string) string { // how it looks, behind what it does
		if s = strings.TrimSpace(gameCutAt(s, look)); s == "" || look == 0 {
			return ""
		}
		return " " + sentence(s)
	}
	in := func(key string, re *regexp.Regexp) string { // a number out of a piece's own code
		if m := re.FindStringSubmatch(firstOf(g.pieces[key].js, string(g.pieces[key].file))); m != nil {
			return m[1]
		}
		return ""
	}
	number := func(v any) string {
		n, _ := gameNumber(v)
		return strconv.FormatFloat(round2(n), 'f', -1, 64)
	}
	line("[Chimera: this chat has a pixel game, whose files you can't open. This is what's in it now: answer what's asked about it from here, and when something isn't here, say that you can't see it instead of guessing.")
	line("“%s”. %s", p.Title, sentence(p.tale()))
	line("The hero is %s, who begins with %s.%s Space jumps, and once more in the air jumps higher. X shoots, P is a pause, M turns the sound off.", p.Hero.Name, countOf(gameWhole(t.values()["hearts"]), "heart", "hearts"), what(p.Hero.What))
	line("The worlds, one after another. How hard one is goes by a number: 1 is even, more is harder.")
	for i, w := range p.Worlds {
		s := fmt.Sprintf("%d. %s:", i+1, w.Name)
		if i < len(t.hard) {
			s += " how hard " + number(t.hard[i]) + "."
		}
		var there []string
		for _, m := range p.Monsters {
			if slices.Contains(m.Worlds, w.ID) || len(m.Worlds) == 0 {
				there = append(there, m.Name)
			}
		}
		if len(there) > 0 {
			s += " Its monsters: " + andList(there) + "."
		}
		line("%s%s", s, what(w.What))
	}
	if all := p.allBosses(); len(all) > 0 {
		line("The bosses. How quick one is goes by a number: 1 is even, more is quicker.")
		for _, x := range all {
			s := "- " + x.Name + ", at the end of " + p.worldName(firstOf(x.World, p.Worlds[len(p.Worlds)-1].ID)) + ":"
			if q, ok := t.boss[x.ID]; ok {
				s += " health " + number(q.HP) + ", how quick " + number(q.Ease) + "."
			}
			if len(x.Attacks) > 0 {
				s += " It " + andList(x.Attacks) + "."
			}
			line("%s%s", s, what(x.What))
		}
	}
	line("The monsters:")
	for _, x := range p.Monsters {
		s := "- " + x.Name + ":"
		if hp := in("monster-"+x.ID, gameHPRe); hp != "" {
			s += " health " + hp + "."
		}
		if q := t.slow[x.ID]; q != 0 && q != 1 {
			s += " It goes " + number(q) + " times as quick as it was made."
		}
		line("%s It %s, and as an attack it %s.%s", s, x.Moves, gameTouches(x.Attacks), what(x.What))
	}
	line("The weapons:")
	for i, x := range p.Weapons {
		s := "- " + x.Name + ":"
		switch ammo := in("weapon-"+x.ID, gameAmmoRe); {
		case i == 0:
			s += " the one the hero begins with, which never runs out."
		case ammo != "":
			s += " found on the way, good for " + ammo + " shots."
		}
		if q := t.power[x.ID]; q != 0 && q != 1 {
			s += " It hits " + number(q) + " times as hard as it was made."
		}
		line("%s How it shoots: %s.%s", s, x.Shoots, what(x.What))
	}
	if len(p.Pickups) > 0 {
		var all []string
		for _, x := range p.Pickups {
			all = append(all, x.Name+" ("+x.Does+")")
		}
		line("To pick up on the way: %s.", strings.Join(all, ", "))
	}
	if p.Money != nil {
		line("What the hero collects to pay with: %s.", p.Money.Name)
	}
	if p.Shop != nil && len(p.Wares) > 0 {
		var all []string
		for _, x := range p.Wares {
			all = append(all, fmt.Sprintf("%s (%s) for %d", x.Name, gameMeans(gameWares, x.Does), max(1, int(float64(x.Price)*t.price+.5))))
		}
		line("Between two worlds there's a shop, %s. It sells %s. The same thing again costs more.", p.Shop.Name, strings.Join(all, ", "))
	}
	return strings.TrimRight(b.String(), "\n") + "]"
}

func gameWhole(v any) int {
	if n, is := v.(int); is { // what a game without its own has (gameTuneLines)
		return n
	}
	n, _ := gameNumber(v)
	return int(n)
}

// gameTouches is an attack in a sentence.
func gameTouches(attacks string) string {
	if attacks == "touch" {
		return "only hurts whoever runs into it"
	}
	return attacks
}
