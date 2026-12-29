package main

// Hydra's way with a pixel game: worlds, monsters and weapons, each made by itself, and more of them later.

func hydraGameWay() *hydraWay {
	return &hydraWay{id: "game", name: "A pixel game",
		when: `a new 2D pixel art action game with several worlds, monsters and weapons, or one that's to be big and rich. Not for a puzzle, a card or board game, a race, a 3D game, or a game that's to be small and simple`,
		sure: `Which kind of game is asked for above? Answer with one word:
action (somebody runs, jumps, flies, swims or drives about and fights or dodges), puzzle, board, cards, race, quiz, story, other.`, saysSure: "action",
		phases: func(*hydraLead) []RunPhase {
			return []RunPhase{{ID: "plan", Name: "The plan"}, {ID: "pieces", Name: "The pieces"}, {ID: "pick", Name: "The better ones"}, {ID: "play", Name: "Played through"}, {ID: "mend", Name: "Mended"}}
		},
		work: (*hydraLead).aGame}
}

func (l *hydraLead) aGame() hydraEnd { return hydraEnd{Why: "that isn't there yet"} }

// hydraMoreGameWay is the way to add to the game a chat has, nil when it has none that Hydra made.
func hydraMoreGameWay(a *App, s *Session) *hydraWay { return nil }
