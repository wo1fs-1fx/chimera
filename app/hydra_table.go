package main

// Hydra's way with a table of many things, looked up on the web.

func hydraTableWay() *hydraWay {
	return &hydraWay{id: "table", name: "A table",
		when: `a table or list of many real things of one kind, a dozen or more, with several facts about each that have to be looked up on the web: forty cameras with price and weight, all national parks of a country with size and year, open AI models with their size and license. Not for a comparison of a few, and not for anything that's made up`,
		phases: func(*hydraLead) []RunPhase {
			return []RunPhase{{ID: "columns", Name: "What's in it"}, {ID: "find", Name: "What there is"}, {ID: "rows", Name: "A row for each"}, {ID: "page", Name: "The table"}}
		},
		work: (*hydraLead).aTable}
}

func (l *hydraLead) aTable() hydraEnd { return hydraEnd{Why: "that isn't there yet"} }
