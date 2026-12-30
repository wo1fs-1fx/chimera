package main

import "testing"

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
