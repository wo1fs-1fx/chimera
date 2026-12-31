package main

import (
	"strings"
	"testing"
)

// What people ask for: the one kind of game that all computers can make together, and any other.
var (
	sideGames = []string{
		"Make a big pixel art game about a small robot in a frozen world: four worlds, twelve monsters, five weapons to find and a boss at the end. The pixel art should be really detailed.",
		"A pixel game with a card shark as the boss",
		"Make a pixel art game about a robot that survives in a frozen world, with a boss at the end",
		"Build a 2D platformer where a mouse fights its way through a haunted casino",
		"Make a pixel art game set in an old casino: four worlds, twelve monsters and a boss in each",
		"I want a side-scrolling pixel shooter in space with five planets, ten kinds of aliens and boss fights",
		"A retro game about a race of frogs that fights an evil wizard, as big as you can",
		"Make a pixel art game with three weapon slots, lots of monsters and a giant snake as the last boss",
		"Make me a 16-bit jump and run, not 8-bit, with a chess king as the boss",
		"An endless runner with a fox, many monsters and many weapons",
		"Code a run and gun from scratch: big bosses, lots of weapons, pixel graphics at 60 fps",
		"Make a 2D game, not 3D please: a knight, six worlds, twenty monsters",
		"A pixel art platformer with some RPG elements, four worlds and a boss in each",
		"An arcade game in 8 bits where a beetle shoots wasps, with many levels and many bosses",
		"A pixel game in which a soldier fights for survival in a burning city, with zombies, dogs and lots of guns",
		"A big pixel art action game: a diver in a sunken city, sharks, harpoons, and robots that run around",
		"No puzzles and no cards, just a big pixel shooter with bosses",
		"Not just a pixel platformer, but one with six worlds and a story",
		"Could you make something in pixel art: four worlds, twelve monsters, a boss in each?",
		"A pixel game with a casino level, an ice level and a lava level, and a boss in each", "Of course I want a pixel game: 4 worlds, no shop, no puzzles, no multiplayer", "Make a side-scroller like Zelda 2 with swords and monsters", "Can u make a 2d zombie game with lots of levels and guns",
		"Mach mir ein Pixelspiel, in dem ein Ritter durch vier Welten läuft, mit vielen Monstern, Waffen und einem Endgegner.",
		"Bau mir ein großes Jump and Run, kein 3D, mit vielen Gegnern und einem Drachen als Endgegner",
		"Ein Plattformspiel im Retro-Look, zum Beispiel mit einem Fuchs, vielen Gegnern und Waffen",
		"Fais-moi un jeu de plateforme avec beaucoup de monstres et un boss à la fin",
		"Un jeu rétro où un chevalier court de gauche à droite et tire sur des dragons",
		"Hazme un juego de plataformas con muchos enemigos y un jefe final",
		"Quiero un juego de 8 bits con un robot que sobrevive en un mundo helado",
		"Fammi un gioco a piattaforme con molti nemici e un boss finale",
		"Un gioco in pixel art con un robot, tante armi e un boss",
	}
	otherGames = []string{
		// nothing in it says that it's one of ours
		"Make me a zombie game", "Make a big game with five worlds and bosses", "Make a game with four worlds, twelve monsters and five weapons", "Mach mir ein Spiel mit vielen Welten, Monstern und Waffen",
		// or it says that it isn't
		"Make a zombie game with ten waves, but not a side-scroller", "An action game with four worlds and twelve monsters, no pixel art please", "Ein Actionspiel mit vielen Gegnern, aber bitte nicht in 2D",
		// in 3D, or nearly, through its own eyes, at a slant, from above
		"Can you make a retro game like the old moon base maps, but in threejs?", "A pixel zombie game in three js with many monsters", "A pixel art game with Three.js: 4 worlds, 12 monsters", "A retro shooter in WebGL with 5 levels and 8 enemies", "A pixel game in Babylon.js with ten monsters",
		"A 3D pixel game with four worlds and twelve monsters", "A 2.5D pixel platformer with five levels and ten enemies", "A pixel game in 2.5D where I fight monsters", "A first-person pixel shooter with 4 levels and 8 enemies", "A retro FPS with pixel sprites and lots of guns",
		"An isometric pixel game with 3 worlds and 9 monsters", "A top-down pixel shooter with 5 levels and 10 enemies", "A 2D game seen from above with 4 worlds and 12 monsters", "A pixel twin-stick shooter with many bosses",
		// where one goes wherever one likes
		"A pixel game where I can walk around a small town and talk to people", "A pixel art game in a museum where you walk around and look at things, with 3 worlds and 10 monsters", "A 2D game where the player can roam freely, with lots of monsters", "An open world pixel game with four regions and ten monsters", "A pixel metroidvania with 4 areas and 12 enemies",
		// a casino, cards, boards
		"Can you build a pixel casino game with a hall and a table for each game?", "A pixel art game with roulette, blackjack and slots", "A retro bingo game", "A 2D game where you play poker against robots", "A pixel art chess game with three levels", "A 2D card game with 40 cards and 5 bosses", "A pixel art board game for my kids",
		// something to think about
		"A pixel art puzzle game with 20 levels and 5 monsters", "A retro match-3 game with 30 levels", "A pixel game with a maze", "An 8-bit quiz game about the sea", "A retro text adventure with three worlds and four monsters", "A snake game in pixel style",
		// races and sports
		"A pixel racing game with 4 tracks and 6 cars", "A 2D racing game with 3 levels and 6 weapons", "An 8-bit football game with eight teams", "A retro tennis game",
		// building, running or planning something
		"A pixel city builder", "A pixel tycoon game about a zoo", "A 2D sandbox game with crafting, 4 worlds and 12 monsters", "A pixel survival crafting game with 4 biomes and 10 monsters", "A 2D tower defense with 10 levels and 8 enemies", "A pixel farming game with four seasons", "A pixel stealth game with 5 levels and 7 guards", "A pixel strategy game with two armies",
		"A pixel dungeon crawler with 5 floors and 12 monsters", "A pixel RPG with four worlds and twelve monsters", "A turn-based pixel game with ten monsters", "A pixel game like Stardew Valley",
		"A pixel art Zelda clone, a game with 4 dungeons and 8 monsters", "A retro pinball game", "A pixel fighting game with 6 fighters and 4 stages", "A pixel game where I run my own hotel", "A pixel art roguelike game with random rooms",
		"A pixel game with WASD movement where I fight monsters in rooms", "A 2D pixel game, not a runner, where I fight ten monsters", "A pixel art game where I can walk through a town and talk to people",
		// for another program, or for several people
		"A pixel platformer in Python with pygame: 3 levels, 5 enemies", "A 2D platformer in Godot with 4 worlds and 12 monsters", "A pixel platformer for two players with 3 worlds and 8 monsters",
		// and in the other languages
		"Ein 3D-Spiel in Pixeloptik mit vier Welten und acht Monstern", "Ein Pixelspiel von oben gesehen, mit vielen Gegnern", "Ein Pixelspiel, in dem man frei herumlaufen kann", "Ein Kartenspiel im Retro-Look", "Ein Pixel-Rennspiel mit vier Strecken", "Ein Casino-Spiel in Pixelgrafik mit Roulette und Spielautomaten", "Ein Aufbauspiel in Pixelgrafik",
		"Un jeu de course en pixel art", "Un jeu en pixel art vu du dessus avec beaucoup de monstres", "Un jeu rétro de cartes", "Un jeu en pixel art en monde ouvert", "Un jeu de casino en pixel art avec des machines à sous", "Un jeu en pixel art où je peux me promener dans une ville",
		"Un juego de carreras en pixel art", "Un juego retro de cartas", "Un juego de pixel art en 3D con cuatro mundos y ocho enemigos", "Un juego de mundo abierto en pixel art", "Un juego en pixel art visto desde arriba con muchos enemigos",
		"Un gioco di corse in pixel art", "Un gioco in pixel art visto dall'alto con molti nemici", "Un gioco di carte in pixel art", "Un gioco da casinò in pixel art",
	}
)

// What a message asks for decides whether a model may pick the way for a pixel game: that one makes only games that are seen from the
// side, in which the hero runs to the right by himself. On Dec 30 2026 a zombie game "in threejs" had become one, too.
func TestOnlyOneKindOfGameIsSharedOut(t *testing.T) {
	if len(sideGames) < 20 || len(otherGames) < 40 {
		t.Fatalf("only %d and %d messages", len(sideGames), len(otherGames))
	}
	for _, message := range sideGames {
		if !sideGameAsked(message) {
			t.Errorf("%q isn't even asked about: %+v", message, gameSortOf(message))
		}
		if why := gameAlone(message); why != "" {
			t.Errorf("%q goes to one computer: %s", message, why)
		}
	}
	for _, message := range append([]string{"Make me five small pixel games", "Make 3 different retro arcade games", "Draw a pixel art knight", "Make a table that reads from left to right"}, otherGames...) {
		if sideGameAsked(message) || meansGame(message) {
			t.Errorf("%q may become a pixel game that runs from left to right: %+v", message, gameSortOf(message))
		}
	}
	// these go there without a question, the second is the guide's
	for _, message := range []string{sideGames[0], "a pixel game about a lighthouse keeper who flees the rising sea, two worlds, four monsters, two weapons and a boss, really detailed"} {
		if !meansGame(message) {
			t.Errorf("somebody is asked about %q", message)
		}
	}
	// and what kind it is may stand at the end of a long one, or at its beginning
	for _, message := range []string{"A pixel game with four worlds and twelve monsters. " + strings.Repeat("It has a story about a fox who looks for his brother. ", 400) + "Make it in three.js.", "Make it top-down. " + strings.Repeat("It has a story about a fox who looks for his brother. ", 400) + "It's a pixel game."} {
		if sideGameAsked(message) {
			t.Errorf("%d characters, and what else it says isn't seen", len(message))
		}
	}
}

// Where a game stays with one computer the line under it says why in plain words, and only there: not under an answer, a text or a
// picture for a game, nor under a change to one.
func TestWhyOneComputerMakesAGame(t *testing.T) {
	for _, message := range otherGames {
		if gameAlone(message) == "" {
			t.Errorf("%q: nothing says why one computer makes it", message)
		}
	}
	for message, want := range map[string]string{
		"Make me a zombie game": gameAloneKind, "make a tower defense in three.js": gameAloneKind, "Hey, can you build me a cool, scary zombie shooter?": gameAloneKind, "I'd really like a farming game with cows": gameAloneKind,
		"I like zombie games. Make me one: a game with ten waves": gameAloneKind, "Create a custom three.js game here with two knights": gameAloneKind, "Kannst du mir ein Rennspiel bauen?": gameAloneKind, "Peux-tu me créer un jeu de course ?": gameAloneKind,
		"Something for my two kids. A racing game with three cars, please": gameAloneKind, "I want something for a rainy day. A memory game with cats": gameAloneKind, "Make a 16 bit, scary zombie game in three.js": gameAloneKind, "A zombie game should be built in three.js": gameAloneKind,
		"A racing game would be great for my son": gameAloneKind, "A zombie game would be cool, in three.js": gameAloneKind, "Hi there! A racing game would be a really nice surprise for my son": gameAloneKind,
		"I want some action tonight. A zombie shooter in three.js": gameAloneKind, "I need some help. A racing game for my son, in one file": gameAloneKind, "Make me some cool, scary zombie game": gameAloneKind,
		"¿Puedes hacerme un juego de carreras?": gameAloneKind, "Vorrei un gioco di corse": gameAloneKind, "Make a pixel platformer in Godot": gameAloneWhere, "Make a 3D game in Unity": gameAloneKind, "A 2D platformer for two players": gameAlonePlayers,
	} {
		if got := gameAlone(message); got != want {
			t.Errorf("%q: %q", message, got)
		}
	}
	for _, message := range []string{
		"What are three good board games for all of us?", "How do I make a zombie game?", "Recommend two card games for three players", "Which engine is best for a 3D game?", "Is it hard to make a racing game?",
		"Write 24 items for a dark fantasy game, each with two sentences of lore", "Make a website for my chess game", "Make a seamless game texture of wet stones", "Write a story about a boy who is caught in a game", "Make a poster for a game night",
		"Plan a birthday party for 20 people: food, drinks, music, games and a timetable", "Make my game harder", "Make the game harder and give the hero a double jump", "The game breaks when I shoot", "I want to play a game with you", "Make a table of all racing games since 1990",
		"Make a portfolio for a game programmer", "Schreib mir eine Geschichte über ein Spiel", "Mach das Spiel schwerer", "Écris une histoire sur un jeu", "Escribe un cuento sobre un juego", "Scrivi una storia su un gioco", "Zum Beispiel ein Gedicht",
		"Make me five small racing games", "Make a list of games for a long car ride", "Draw a pixel art knight",
		"Write 20 different ads for things a toy shop sells. A board game has to be among them.", "Write 20 different ads for a toy shop, each with a joke. One board game, two kites and a doll have to be among them.", "Write 20 ads: a board game, a kite, a doll and so on",
		"Make a list of presents for a boy of nine. A video game should be on it.", "Build me a page about my dog. A memory game has to be on it.", "Schreib 20 verschiedene Anzeigen. Ein Brettspiel muss dabei sein.", "Écris 20 annonces différentes. Un jeu doit être parmi elles.",
		"Write many different ads for a toy shop. One board game, two kites and a doll have to be among them.", "Make some posters: a board game, a kite, a doll", "Make a list of presents for a boy of nine. A video game would be good.", "Suggest some gifts. A video game would be fine too.",
	} {
		if why := gameAlone(message); why != "" {
			t.Errorf("%q: %s", message, why)
		}
	}
}

// The whole way, as the app does it.
func TestAnotherKindOfGameGoesToOneComputer(t *testing.T) {
	const picks = `{"way": "game", "why": "It has worlds, monsters and weapons."}`
	for _, x := range []struct {
		say    string
		models []string // what they answer when they're asked how it's done
		offers bool     // whether the question had the way for a pixel game in it
		why    string
	}{
		{"Make a zombie game in threejs with four worlds, twelve monsters and five weapons.", nil, false, gameAloneKind},
		{"Can you make a pixel casino game with a hall I can walk around in, and three tables?", nil, false, gameAloneKind},
		{"Zombies in three.js: four worlds, twelve monsters, five weapons and a boss in each world.", []string{picks}, false, gameAloneKind},
		{"Make a pixel art action game with many worlds and lots of monsters.", []string{picks, "Walking."}, true, gameAloneKind},
		{"Make a simple pixel art game where a cat catches fish.", []string{`{"way": "one", "why": "It's a small game."}`}, true, "It's a small game."},
	} {
		a, o := switchApp(t)
		var says []toolsReply
		for _, m := range x.models {
			says = append(says, toolsSay(m))
		}
		o.next(append(says, toolsSay("Here it is."))...)
		gen := hydraSends(t, a, chatReq{Message: x.say})
		s, _ := a.sessions.Get(gen.sessionID)
		asked, _, _ := o.got()
		if m := s.Messages[1]; m.Content != "Here it is." || m.LongRun != nil || m.Hydra != x.why || len(asked) != len(x.models)+1 {
			t.Errorf("%q: asked %d times, %q, %+v", x.say, len(asked)-1, m.Hydra, m)
		}
		if len(x.models) == 0 {
			continue
		}
		if q := lastOf(asked[0]); strings.Contains(q, `"game": `) != x.offers || strings.Contains(q, "a dashboard, a small game, a picture") != x.offers || !strings.Contains(q, `"pieces": `) {
			t.Errorf("%q: the question was\n%s", x.say, q)
		}
	}
}

// What the way says of itself is what it builds.
func TestTheWayForAGameSaysWhatItBuilds(t *testing.T) {
	w := hydraGameWay()
	for _, want := range []string{"seen from the side", "from left to right by himself", "walks about freely", "seen from above", "3D", "casino"} {
		if !strings.Contains(w.when, want) {
			t.Errorf("it doesn't say %q", want)
		}
	}
	if !strings.Contains(w.sure, "\n"+w.saysSure+" (seen from the side") || w.notSure != gameAloneKind {
		t.Errorf("its second question: %s", w.sure)
	}
}
