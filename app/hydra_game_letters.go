package main

import (
	"fmt"
	"strings"
	"unicode"
)

// The frame of a pixel game draws its own letters, and it has A to Z, the digits and a few signs (F.text in frame.js; é and ü
// come out as E and U). A name in another script showed as nothing at all, and every one of them had the same file name. So
// Russian, Ukrainian and Greek names are written as they sound, which a program can do. The others go back to whoever
// planned them, and what still can't be drawn then gets a plain name.

var gameSounds = func() *strings.Replacer {
	var pairs []string
	add := func(from, to string) {
		pairs = append(pairs, from, to)
		if up := strings.ToUpper(from); up != from && len([]rune(up)) == len([]rune(from)) {
			pairs = append(pairs, up, upperFirst(to))
		}
	}
	for _, list := range []string{
		"а a б b в v г g ґ g д d е e ё yo є ye ж zh з z и i і i ї yi й y к k л l м m н n о o п p р r с s т t у u ў u ф f х kh ц ts ч ch ш sh щ shch ы y э e ю yu я ya",
		"α a β v γ g δ d ε e ζ z η i θ th ι i κ k λ l μ m ν n ξ x ο o π p ρ r σ s ς s τ t υ y φ f χ ch ψ ps ω o ά a έ e ή i ί i ό o ύ y ώ o ϊ i ϋ y ΐ i ΰ y",
		"æ ae ø o ł l đ d œ oe þ th ð d ı i",
	} {
		w := strings.Fields(list)
		for i := 0; i+1 < len(w); i += 2 {
			add(w[i], w[i+1])
		}
	}
	return strings.NewReplacer(append(pairs, "ъ", "", "Ъ", "", "ь", "", "Ь", "", "Αυ", "Af", "αυ", "af", "ου", "ou", "Ου", "Ou")...)
}()

// gameDrawn is a text as the game can draw it. drawn: enough of it can be.
func gameDrawn(text string) (s string, drawn bool) {
	s = strings.TrimSpace(gameSounds.Replace(text))
	can, all := 0, 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			if all++; r < 0x250 || r >= 0x1e00 && r < 0x1f00 { // Latin, with and without signs
				can++
			}
		} else if unicode.IsDigit(r) && r < 0x80 {
			can, all = can+1, all+1
		}
	}
	return s, all == 0 || can*4 >= all*3
}

// gameLettersRule goes to whoever plans a game for a message in another script.
func gameLettersRule(message string) string {
	n := 0
	for _, r := range message {
		if unicode.IsLetter(r) && (r >= 0x250 && r < 0x1e00 || r >= 0x1f00) {
			n++
		}
	}
	if n < 4 {
		return ""
	}
	return "\nThe game draws its own letters, and it has only A to Z and the digits. So the title and every \"name\" are written in Latin letters, as they sound, and \"story\" too, in English if need be."
}

// plainNames gives what still has a name nobody could read on the screen one that says what it is.
func (p *gamePlan) plainNames() {
	put := func(name *string, words string, args ...any) {
		if s, ok := gameDrawn(*name); ok && s != "" {
			*name = s
		} else {
			*name = fmt.Sprintf(words, args...)
		}
	}
	put(&p.Title, "The Run")
	if s, ok := gameDrawn(p.Story); ok {
		p.Story = s
	} else {
		p.Story = ""
	}
	if n := len(p.Later); n > 0 {
		if s, ok := gameDrawn(p.Later[n-1]); ok {
			p.Later[n-1] = s
		} else {
			p.Later = p.Later[:n-1]
		}
	}
	if p.Hero != nil {
		put(&p.Hero.Name, "The hero")
	}
	for i, x := range p.Worlds {
		put(&x.Name, "World %d", i+1)
	}
	for i, x := range p.Monsters {
		put(&x.Name, "Monster %d", i+1)
	}
	for i, x := range p.Weapons {
		put(&x.Name, "Weapon %d", i+1)
	}
	for i, x := range p.Pickups {
		put(&x.Name, "Find %d", i+1)
	}
	for i, x := range p.allBosses() {
		put(&x.Name, "Boss %d", i+1)
	}
	for _, x := range p.Wares {
		put(&x.Name, "%s", upperFirst(x.Does))
	}
	if p.Money != nil {
		put(&p.Money.Name, "coins")
	}
	if p.Shop != nil {
		put(&p.Shop.Name, "The shop")
	}
}
