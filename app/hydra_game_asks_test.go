package main

import (
	"slices"
	"strings"
	"testing"
)

// What messages ask for, in many wordings: how many in all, and how many for each world. The second is the one of Dec 29 2026
// that got one boss for two worlds.
func TestWhatMessagesAskFor(t *testing.T) {
	for _, x := range []struct {
		more      bool // for a game that's there
		say, want string
	}{
		{false, "Make a big pixel art game about a small robot in a frozen world: four worlds, twelve monsters, five weapons to find and a boss at the end. The pixel art should be really detailed.", "worlds 4; monsters 12; weapons 5; bosses 1"},
		{true, "Add two more worlds after these, one deep under the ice and one high in the clouds, each with its own monsters and a boss at its end, and a shop between the worlds where I can buy things for what I collect.", "worlds 2; each: monsters -1, bosses 1; shop"},
		{true, "four more worlds, a boss at the end of each, and a shop", "worlds 4; each: bosses 1; shop"},
		{true, "more worlds after these, a smaller boss at the end of each world, and something to spend what I collect on between them", "worlds -1; every world: bosses 1; shop"},
		{true, "Two new levels please. Every world gets its own boss, three monsters and a weapon.", "worlds 2; every world: monsters 3, weapons 1, bosses 1"},
		{false, "A pixel game with three worlds, every one with four enemies and a boss.", "worlds 3; each: monsters 4, bosses 1"},
		{false, "I want a 2D pixel platformer: 5 levels, 3 enemies per level, 1 boss per level and 6 weapons in total", "worlds 5; weapons 6; every world: monsters 3, bosses 1"},
		{false, "two worlds with three monsters and a boss each", "worlds 2; each: monsters 3, bosses 1"},
		{false, "four worlds, each with a different look, ten monsters and a boss at the end", "worlds 4; monsters 10; bosses 1"},
		{false, "four worlds, each with a boss, twelve monsters, five weapons and a shop", "worlds 4; monsters 12; weapons 5; each: bosses 1; shop"},
		{false, "In every world there should be three monsters, and at the end a boss.", "bosses 1; every world: monsters 3"},
		{false, "three worlds with four monsters in every world and one boss at the end", "worlds 3; bosses 1; every world: monsters 4"},
		{true, "Put a boss at the end of all six worlds.", "every world: bosses 1"},
		{true, "Three more worlds, all of them with a boss, and two weapons in each one.", "worlds 3; each: weapons 2, bosses 1"},
		{true, "one more weapon in each of the new worlds, and harder monsters", "monsters -1; each: weapons 1"},
		{true, "I love it! Add a world in a volcano with three new monsters and its own boss", "worlds 1; monsters 3; bosses 1"},
		{true, "two more worlds, both ending with a boss fight", "worlds 2; each: bosses 1"},
		{true, "another two worlds without a boss", "worlds 2; bosses 0"},
		{true, "a boss for the first world and a bigger boss for the second", "bosses 2"},
		{true, "Every boss should have two attacks more, and add a boss for each of the four worlds", "every world: bosses 1"},
		{false, "Make it with 3 different snowy worlds, a dozen monsters, six cool new weapons and 2 bosses", "worlds 3; monsters 12; weapons 6; bosses 2"},
		{false, "Worlds: 4\nMonsters: 12\nWeapons: 5\nBosses: one per world", "worlds 4; monsters 12; weapons 5; every world: bosses 1"},
		{false, "four worlds and eight monsters, each monster with an attack of its own, and four bosses, one for each world", "worlds 4; monsters 8; every world: bosses 1"},
		{false, "three ice monsters and two fire monsters in two worlds", "worlds 2; monsters 5"},
		{false, "five different kinds of monsters, a couple of worlds, a new weapon every few seconds", "worlds 2; monsters 5; weapons 1"},
		{false, "a knight with a sword and a gun runs through a dark land and fights a dragon", ""},
		{false, "a lot of monsters, a few different worlds and one of the weapons is a net", "worlds -1; monsters -1"},
		{false, "a 16 bit world with a big scary boss at the end", "bosses 1"},
		{false, "Lots of different sea creatures, a few different places on the way, things to pick up and a giant boss at the end", "worlds -1; monsters -1; pickups -1; bosses 1"},
		{true, "make the monsters quicker and add weapons, and two dozen new enemies", "monsters 24; weapons -1"},
		{false, "three worlds without a shop, I don't want to spend long on it", "worlds 3"},
		{true, "I want upgrades I can buy", "wares -1; shop"},
		{true, "Make it deeper", ""},
		{false, "hey can you create a game that is like that one? It should have detailed pixel art", ""},
		{false, "Make me a big pixel art game about a monster hunter, with many worlds, weapons and bosses.", "worlds -1; weapons -1; bosses -1"},
		{false, "A pixel art action game set in a world of ruined castles, with lots of monsters, weapons and bosses.", "monsters -1; weapons -1; bosses -1"},
		{false, "A pixel art game where you play a small creature who fights monsters in four worlds.", "worlds 4; monsters -1"},
		{false, "A 2D pixel game: the hero starts with a gun and finds better weapons on the way through 3 levels", "worlds 3; weapons -1"},
		{false, "A pixel art game with 5 worlds and 4 monsters per world.", "worlds 5; every world: monsters 4"},
		{false, "A pixel art game with 5 worlds, 4 monsters in each, and 3 weapons.", "worlds 5; weapons 3; each: monsters 4"},
		{true, "Add 5 worlds with 3 monsters each.", "worlds 5; each: monsters 3"},
		{true, "Add three worlds, each with a boss and 4 monsters.", "worlds 3; each: monsters 4, bosses 1"},
		{true, "Add a monster hunter who sells three new weapons", "weapons 3"},
		// as people write in a chat
		{false, "make me a jump and shoot pls!! hero is a robot. 3 worlds is all I need. I want 10 enemy types and 5 bosses, one per world obviously", "worlds 3; monsters 10; every world: bosses 1"},
		{false, "I'd like 3 worlds. Monsters overall maybe 12 different ones. Bosses: one per world so 3 bosses.", "worlds 3; monsters 12; bosses 3; every world: bosses 1"},
		{false, "7 worlds. weapons I want 12 across the whole game. 5 unique types of monsters per world so like 35 total monster types", "worlds 7; monsters 35; weapons 12; every world: monsters 5"},
		{false, "Monsters... I think 6 types per world, 6 worlds. Weapons should be like 7 of them spread across the game.", "worlds 6; weapons 7; every world: monsters 6"},
		{true, "ok so right now the game is just the starting area, I need 8 more zones. each zone should have like 3-4 enemy types. bosses at the end of every single one of them", "worlds 8; every world: monsters 4, bosses 1"},
		{true, "world 1 is grass, 2 is cave. each world has 5 enemies. 30 enemies total across all 6 worlds. one boss per world. no shop", "monsters 30; every world: monsters 5, bosses 1"},
		{true, "4 worlds total. Each one has a unique enemy lineup of 6 monsters, a shop, and its own boss at the end.", "worlds 4; each: monsters 6, bosses 1; shop"},
		{true, "9 levels. each level has 3 enemies. a boss every 3 levels so 3 bosses total.", "worlds 9; bosses 3; every world: monsters 3"},
		{true, "my game has 5 weapons right now and I want to add 3 more.", "weapons 3"},
		{true, "So the game currently has 2 worlds and I want to expand. Three more, please, each with a boss.", "worlds 3; each: bosses 1"},
		{true, "I need more levels. just add 5. new enemies in each, maybe 4 or 5 per world.", "worlds 5; every world: monsters 5"},
		{true, "I want a dark world, a world made of music notes, and a world inside a computer. Each new world needs at least 4 enemies. One boss each.", "worlds 3; each: monsters 4, bosses 1"},
		{true, "I have ONE world. I want at least 6 worlds. Each world needs around 10 enemy types and I want 6 bosses, one per world.", "worlds 6; every world: monsters 10, bosses 1"},
		{true, "So the game currently has 2 worlds. Each of the 5 new worlds gets 3 monsters and a boss", "worlds 5; each: monsters 3, bosses 1"},
		{false, "a pixel game with a boss in all six levels", "worlds 6; every world: bosses 1"},
		// and in other languages
		{false, "muss mal so ein pixel jump and shoot bauen, 5 levels, jedes level hat 10 feinde und 2 waffen, pro level ein boss, und shop", "worlds 5; every world: monsters 10, weapons 2, bosses 1; shop"},
		{false, "Retro-Jump-And-Shoot, nur ein Level, aber da richtig viel los. 25 Monster, 3 Waffen, ein Mega-Boss am Ende.", "worlds 1; monsters 25; weapons 3; bosses 1"},
		{false, "ich hab eine Vision. 4 Worlds. Jeder World 6 Enemies, 3 Weapons und am Schluss ein Boss.", "worlds 4; every world: monsters 6, weapons 3, bosses 1"},
		{false, "Jump and Shoot im Pixelstil. Neun Levels. Monster immer sechs pro Level, also 54 insgesamt.", "worlds 9; every world: monsters 6"},
		{false, "un jeu pixel art. 4 mondes. 7 ennemis par monde. 6 armes. 4 boss, un par monde. pas de shop", "worlds 4; weapons 6; every world: monsters 7, bosses 1"},
		{false, "Mach mir ein großes Pixelspiel mit vier Welten, jede mit einem eigenen Boss und drei Monstern, und einem Laden dazwischen.", "worlds 4; each: monsters 3, bosses 1; shop"},
		{true, "Noch zwei Welten, am Ende jeder Welt ein Endgegner, und fünf neue Gegner", "worlds 2; monsters 5; every world: bosses 1"},
		{true, "Zwei neue Level mit je drei Monstern und einer neuen Waffe", "worlds 2; each: monsters 3, weapons 1"},
		{true, "Ajoute deux mondes, chacun avec ses propres monstres et un boss à la fin", "worlds 2; each: monsters -1, bosses 1"},
		{false, "un jeu en pixel art avec trois mondes, douze monstres et un boss à la fin de chaque monde", "worlds 3; monsters 12; every world: bosses 1"},
		{true, "Añade dos mundos más, cada uno con su propio jefe y tres monstruos", "worlds 2; each: monsters 3, bosses 1"},
		{false, "Un juego de píxeles con cuatro mundos, diez enemigos, cinco armas y un jefe al final de cada mundo", "worlds 4; monsters 10; weapons 5; every world: bosses 1"},
		{true, "Altri due mondi, ognuno con tre mostri e un boss, e un negozio", "worlds 2; each: monsters 3, bosses 1; shop"},
	} {
		if got := readAsks(x.say, x.more).inWords(); got != x.want {
			t.Errorf("%q\n  gave %q\n  not  %q", x.say, got, x.want)
		}
	}
}

// A message that counts the worlds and monsters of a pixel game means such a game, and no model is asked. All that's only
// near it is asked about as before.
func TestAMessageThatClearlyMeansAGame(t *testing.T) {
	for _, message := range []string{
		"A pixel game with two worlds, four monsters and two weapons",
		"A pixel game with two worlds, three monsters and one weapon.",
		"Make me a 2D game: 3 levels, 8 enemies.",
		"Could you build a small retro platformer with three worlds and five enemies?",
		"please make a pixel art jump and shoot game, 4 worlds, each with its own boss",
		"I want an 8-bit side-scroller with 2 levels and 6 different enemies, and a frog as the hero",
		"pixel game, 3 worlds. like 5 enemies per world, a shotgun and a rocket launcher. boss at the end of each one",
		"Ein Pixel-Spiel mit drei Welten, acht Gegnern und vier Waffen",
		"Un jeu pixel art avec trois mondes et six ennemis",
		"Un juego de pixel art con tres mundos y ocho enemigos",
		"A pixel art game with a boss in all six levels",
	} {
		if !meansGame(message) {
			t.Errorf("%q isn't taken for one: %s", message, readAsks(message, false).inWords())
		}
	}
	for _, message := range []string{
		"A pixel game", "A pixel game with a hero, a monster and a weapon", "A small pixel game with three monsters", "A pixel game with many worlds and lots of monsters",
		"A pixel art puzzle game with 20 levels and 5 monsters", "A 3D game with four worlds and ten monsters", "A 2D racing game with 3 levels and 6 weapons",
		"A pixel art card game with 20 monsters and 10 weapons", "A pixel RPG with four worlds and twelve monsters", "A 2D tower defense with 10 levels and 8 enemies",
		"A pixel game in Python with pygame: 3 levels, 5 enemies", "A text adventure with three worlds and four monsters",
		"How many worlds should a pixel game have? I have three worlds and ten monsters", "What makes a pixel game with 4 worlds and 12 monsters good?",
		"Write a story about a pixel game with three worlds and four monsters", "Ideas for a pixel game with 4 worlds and 12 monsters", "Names for four worlds and twelve monsters in my pixel game",
		"A table of 2D games with 8 worlds and 20 enemies", "Draw sprites for a pixel game: 4 monsters and 3 weapons", "Two worlds, four monsters and two weapons",
		"Wie viele Welten braucht ein Pixel-Spiel? Drei Welten und acht Gegner?", "A report on three worlds and four monsters in the game of politics",
	} {
		if meansGame(message) {
			t.Errorf("%q is taken for one: %s", message, readAsks(message, false).inWords())
		}
	}
}

// gameReads holds what a program makes of messages against what they mean.
func gameReads(t *testing.T, more bool, list map[string]string) {
	t.Helper()
	for say, want := range list {
		if got := readAsks(say, more).inWords(); got != want {
			t.Errorf("%q\n  gave %q\n  not  %q", say, got, want)
		}
	}
}

// A number behind a colon is how many there are only where nobody has said it before the noun: "three worlds: one in the
// forest …" was a game with one world. And a list there is all that's in it.
func TestWhatStandsBehindAColon(t *testing.T) {
	gameReads(t, false, map[string]string{
		"Make a pixel art game with 3 worlds: one in the forest, one under water and one in space.":                 "worlds 3",
		"A pixel art game with 4 worlds, 8 monsters and 3 weapons: one shotgun, one laser and one bow.":             "worlds 4; monsters 8; weapons 3",
		"A pixel art game, 4 worlds, 2 bosses: one in the middle and one at the end.":                               "worlds 4; bosses 2",
		"Un juego de pixel art con 3 mundos: uno en el bosque, uno bajo el agua y uno en el espacio, y 6 enemigos.": "worlds 3; monsters 6",
		"Ein Pixel-Spiel mit 3 Welten: 1 im Wald, 1 unter Wasser und 1 im All":                                      "worlds 3",
		"A pixel game with many worlds: one in the forest, one under water and one in space":                        "worlds -1",
		"Worlds: 4 Monsters: 12 Weapons: 5, pixel game":                                                             "worlds 4; monsters 12; weapons 5",
		"Pixel game. Monsters: 12 different ones. Bosses: one per world. Worlds: 4":                                 "worlds 4; monsters 12; every world: bosses 1",
	})
	gameReads(t, true, map[string]string{"Add 2 more worlds: one in a jungle and one on the moon.": "worlds 2", "Add 3 more weapons: 1 bow and 2 lasers": "weapons 3"})
}

func TestAListBehindAColon(t *testing.T) {
	gameReads(t, false, map[string]string{
		"A pixel art game. Worlds: 3. Monsters: 2 slimes, 3 bats and a dragon. Weapons: 1 bow and 1 laser.":     "worlds 3; monsters 6; weapons 2",
		"Pixel game. Worlds: one in the forest, one under water and one in space. Monsters: 8":                  "worlds 3; monsters 8",
		"Pixel game, 2 worlds. Monsters: 4 in the first world, 6 in the second. Bosses: one at the end, a shop": "worlds 2; monsters 10; bosses 1; shop",
	})
}

// What there is in each world may be something else than the last thing that was counted: a shop after each world had made
// one monster for each world out of twelve.
func TestWhatElseIsInEachWorld(t *testing.T) {
	gameReads(t, false, map[string]string{
		"A pixel art game with 4 worlds, 5 weapons, 12 monsters and a shop after each world.":                                   "worlds 4; monsters 12; weapons 5; shop",
		"A pixel art game with 4 worlds, 12 monsters and 2 bosses, and a new song in every world.":                              "worlds 4; monsters 12; bosses 2",
		"A pixel art game with 4 worlds, 10 monsters, 3 lives and 100 coins per world":                                          "worlds 4; monsters 10",
		"A pixel art game with 4 worlds, 10 monsters, and a save point at the end of each world":                                "worlds 4; monsters 10",
		"A pixel art game with 4 worlds, 10 monsters, coins in every world, 3 weapons and a boss at the end":                    "worlds 4; monsters 10; weapons 3; bosses 1",
		"Pixel game: 4 worlds with 3 monsters and 1 boss each, 5 weapons in total, and a shop after every world":                "worlds 4; weapons 5; each: monsters 3, bosses 1; shop",
		"Pixel game with 4 worlds, 10 monsters and 2 bosses. The bosses have 3 attacks each.":                                   "worlds 4; monsters 10; bosses 2",
		"A pixel game with 3 worlds, 6 different monsters, 20 of them in each world":                                            "worlds 3; monsters 6",
		"Ein Pixelspiel mit vier Welten, zwölf Monstern und einem Laden nach jeder Welt.":                                       "worlds 4; monsters 12; shop",
		"Un jeu pixel art avec 4 mondes, 12 monstres et une boutique après chaque monde":                                        "worlds 4; monsters 12; shop",
		"Un juego de pixel art con cuatro mundos, doce monstruos y una tienda después de cada mundo":                            "worlds 4; monsters 12; shop",
		"Un gioco in pixel art con quattro mondi, dodici mostri e un negozio dopo ogni mondo":                                   "worlds 4; monsters 12; shop",
		"Pixel game, 3 worlds, 9 monsters (3 per world), 4 weapons, and 3 bosses, one for each world, and in each world a shop": "worlds 3; weapons 4; every world: monsters 3, bosses 1; shop",
	})
	gameReads(t, true, map[string]string{"Add two more worlds, 6 monsters and a shop after each world.": "worlds 2; monsters 6; shop"})
}

// "In all" is all of them together, unless it's a boss in all.
func TestSixMonstersInAll(t *testing.T) {
	gameReads(t, false, map[string]string{
		"A pixel game with 3 worlds and 6 monsters in all.":            "worlds 3; monsters 6",
		"A pixel game, 6 monsters in all, 3 worlds, 2 weapons in all":  "worlds 3; monsters 6; weapons 2",
		"A pixel game with 5 worlds, 2 monsters per world, 10 in all":  "worlds 5; every world: monsters 2",
		"A pixel game with 3 worlds and with a boss in all, 6 enemies": "worlds 3; monsters 6; each: bosses 1",
		"A pixel game with 3 worlds, a boss in all of them, 6 enemies": "worlds 3; monsters 6; each: bosses 1",
		"A pixel game with 3 worlds, 6 enemies and one boss for all.":  "worlds 3; monsters 6; bosses 1",
	})
	gameReads(t, true, map[string]string{"Add 2 worlds and 6 monsters in all": "worlds 2; monsters 6", "3 more monsters in all worlds": "every world: monsters 3", "All in all I'd like 3 more monsters": "monsters 3"})
}

// Only a boss and a shop can be left out of a game, and people say that in many ways.
func TestWhatNobodyWantsInAGame(t *testing.T) {
	const game = "A pixel art game with 3 worlds, 6 monsters. "
	for say, want := range map[string]string{
		"I don't want bosses.": "bosses 0", "I hate bosses.": "bosses 0", "Don't add a boss.": "bosses 0", "No need for a boss.": "bosses 0", "Please leave out the boss.": "bosses 0", "But not a single boss.": "bosses 0",
		"There shouldn't be a boss or a shop.": "bosses 0", "We don't need a shop or a boss": "bosses 0", "No shop or bosses, please.": "bosses 0", "Bosses aren't needed.": "bosses 0", "Forget the shop.": "", "I do not want a shop.": "", "A shop isn't needed": "",
		"I don't want a boss that takes forever": "bosses 1", "There shouldn't be a boss in the first world": "bosses 1", "Don't make the monsters too hard.": "", "No boss and a shop": "bosses 0; shop",
	} {
		want = strings.TrimSuffix("worlds 3; monsters 6; "+want, "; ")
		if got := readAsks(game+say, false).inWords(); got != want {
			t.Errorf("%q gave %q, not %q", say, got, want)
		}
	}
	gameReads(t, false, map[string]string{
		"Ein Pixel-Spiel mit drei Welten und acht Monstern. Einen Boss brauche ich nicht.":            "worlds 3; monsters 8; bosses 0",
		"Un jeu pixel art avec trois mondes et huit monstres. Je ne veux pas de boss ni de boutique.": "worlds 3; monsters 8; bosses 0",
		"Un juego de pixel art con tres mundos y ocho monstruos. No quiero jefes ni tienda.":          "worlds 3; monsters 8; bosses 0",
		"Un gioco in pixel art con tre mondi e otto mostri. Non voglio boss.":                         "worlds 3; monsters 8; bosses 0",
		// and what isn't a shop
		"A pixel game with 4 worlds and 10 monsters that I can publish in an app store": "worlds 4; monsters 10",
		"Ein Pixelspiel mit 3 Welten und 8 Monstern. Es soll schnell laden.":            "worlds 3; monsters 8",
		"Ein Pixelspiel mit 3 Welten, 8 Monstern und einem kleinen laden":               "worlds 3; monsters 8; shop",
	})
	gameReads(t, true, map[string]string{"Forget the shop, just give me one more world.": "worlds 1", "Add two more worlds and leave out the shop.": "worlds 2", "Add 2 worlds but don't add a boss.": "worlds 2; bosses 0"})
}

// Somebody who needs a shop wants one: only "no need for a shop" says the opposite.
func TestSomebodyNeedsAShop(t *testing.T) {
	gameReads(t, true, map[string]string{"I need a shop between the worlds": "shop", "We need a shop and two more worlds": "worlds 2; shop", "There's no shop. Add one!": "shop", "Es gibt noch keinen Laden, bau bitte einen ein": "shop", "I don't need a shop, but two more worlds": "worlds 2"})
	gameReads(t, false, map[string]string{"I need a pixel game with a shop and 3 worlds": "worlds 3; shop", "A pixel game with 3 worlds and 8 monsters, and I need a shop between them": "worlds 3; monsters 8; shop"})
}

func TestLargeNumbersInWords(t *testing.T) {
	gameReads(t, false, map[string]string{
		"A pixel art game with half a dozen worlds and a dozen monsters":                      "worlds 6; monsters 12",
		"A pixel game with a half dozen worlds, two dozen monsters and half a dozen weapons":  "worlds 6; monsters 24; weapons 6",
		"A pixel art game with three worlds and a hundred enemies":                            "worlds 3; monsters 100",
		"A pixel art game with three worlds and twenty four enemies":                          "worlds 3; monsters 24",
		"A pixel art game with three worlds and twenty-one enemies":                           "worlds 3; monsters 21",
		"A pixel art game with three worlds and thirty enemies":                               "worlds 3; monsters 30",
		"Ein Pixelspiel mit einem halben Dutzend Welten und vierundzwanzig Monstern":          "worlds 6; monsters 24",
		"Ein Pixelspiel mit drei Welten und dreißig Gegnern":                                  "worlds 3; monsters 30",
		"Un jeu pixel art avec une demi-douzaine de mondes et vingt-quatre monstres":          "worlds 6; monsters 24",
		"Un juego de pixel art con media docena de mundos y treinta monstruos":                "worlds 6; monsters 30",
		"Un gioco in pixel art con mezza dozzina di mondi e cento mostri":                     "worlds 6; monsters 100",
		"A pixel game with 3 worlds and twenty monsters, five of them can fly, and 2 weapons": "worlds 3; monsters 20; weapons 2",
	})
}

// A word that stood in two lists was read one way after one start of Chimera and the other way after the next.
func TestNoWordOfALanguageIsTwoThings(t *testing.T) {
	for i, x := range wishTongues {
		in := map[string][]wishClass{}
		for class, words := range x.words {
			for _, w := range strings.Fields(words) {
				if class != wishRest && !slices.Contains(in[w], class) {
					in[w] = append(in[w], class)
				}
			}
		}
		for w, classes := range in {
			if len(classes) > 1 {
				t.Errorf("in language %d %q is %d things", i, w, len(classes))
			}
		}
	}
}

// Three difficulty levels are no worlds.
func TestDifficultyLevelsAreNoWorlds(t *testing.T) {
	gameReads(t, false, map[string]string{"A pixel game with 2 worlds, 8 monsters and 3 difficulty levels": "worlds 2; monsters 8"})
	gameReads(t, true, map[string]string{"Add three difficulty levels: easy, normal and hard": ""})
}

// What's only about a pixel game isn't one: a letter, a translation, homework. All of these had become a game of half an
// hour, and no model was asked. The three at the end go the whole way, as the app does it.
func TestWhatIsOnlyAboutAPixelGame(t *testing.T) {
	for _, message := range []string{
		"Write a letter to a game studio: I love their pixel game with its 4 worlds and 20 monsters and would like to work there.",
		"Homework: In a pixel game there are 4 worlds. In each world there are 12 monsters. How many monsters are there in all?",
		"In a pixel game there are 4 worlds with 12 monsters each. Work out how many monsters there are in all.",
		"Make a pixel art landing page for my game with 5 worlds and 20 monsters", "Make a game design for a pixel game with 4 worlds and 12 monsters", "Compose music for my pixel game: 4 worlds and 2 bosses, one track each.",
		"My pixel game has 4 worlds and 12 monsters but it runs slowly, what could be the reason?", "Improve my pixel game, it has 4 worlds and 12 monsters", "I've finished my pixel game with 3 worlds and 10 monsters! So happy :)",
		"Pixel game with 4 worlds and 12 monsters: which engine would you use?", "Could a pixel game with 4 worlds and 12 monsters run on a phone?", "I want a pixel game with 4 worlds and 12 monsters. What do I need for that?",
		"Don't build it yet: I want a pixel game with 4 worlds and 12 monsters. First ask me questions.", "Give me ten tips for making a pixel game with 4 worlds and 12 monsters", "Find me pixel art games with at least 4 worlds and 12 monsters",
		"Schreib bitte eine E-Mail an meinen Bruder, dass mein Pixel-Spiel jetzt vier Welten und zwölf Monster hat.", "Traduis en anglais : « un jeu pixel art avec quatre mondes et douze monstres »", "Haz una página web para mi juego de pixel art con 4 mundos y 12 enemigos",
	} {
		if meansGame(message) {
			t.Errorf("%q is taken for a game", message)
		}
	}
	for _, message := range []string{ // and the game itself, in the ways it's asked for
		"Can you please make a pixel art platformer with 3 worlds, 9 monsters and 3 bosses?", "Hi! I'd like a big pixel art game with four worlds, twelve monsters, five weapons and a boss at the end.", "ok so now make a pixel game, 3 worlds, 10 monsters",
		"Build me a game in 8-bit style with 3 worlds. World one is a city, world two is a jungle, world three is the moon. 9 monsters and one boss.", "Write me a pixel art game with 3 worlds and 8 enemies in JavaScript", "Let's make a 2-D pixel game with 3 worlds and 9 monsters!",
		"Kannst du mir ein Pixelspiel mit 3 Welten und 9 Monstern bauen?", "Je voudrais un jeu de plateforme en pixel art avec 3 mondes et 8 ennemis", "Hazme un juego de pixel art con 4 mundos y 12 enemigos", "Fammi un gioco in pixel art con 3 mondi e 8 nemici",
	} {
		if !meansGame(message) {
			t.Errorf("%q isn't taken for a game", message)
		}
	}
	noChrome(t)
	for _, message := range []string{
		`Please translate into German: "A pixel game with two worlds and three monsters."`,
		"Please write an e-mail to my friend and tell him that I finished a retro game with 2 worlds and 3 enemies.",
		"Make a landing page for my pixel art game. It has 2 worlds, 3 monsters and 2 weapons.",
	} {
		a, o := switchApp(t)
		o.next(toolsSay(`{"way": "one", "why": "It's one text."}`), toolsSay("Here it is."))
		gen := hydraSends(t, a, chatReq{Message: message})
		if s, r := gameDone(t, a, gen.sessionID); r != nil || gameReply(s) != "Here it is." {
			t.Errorf("%q: %q, %+v", message, gameReply(s), r)
		}
	}
}
