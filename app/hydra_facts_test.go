package main

import (
	"strings"
	"testing"
)

// Facts by the others (hydra_facts.go): one computer builds a page, and the others look up what it stands on.

// The question is the one that was tried with real messages, letter for letter.
func TestTheQuestionForFacts(t *testing.T) {
	if got := bytesSum([]byte(hydraFactsWords)); got != "907a00ab79790547cbcf9261066d323ebd0bdaf840916060386080239e795c7f" {
		t.Errorf("its words have changed (%s): what was measured with them doesn't hold any more", got)
	}
	// What's shown or played, in seven languages, and what isn't.
	for _, say := range []string{"Build a web page about bridges", "a 3-D view of the Alps", "a globe in three.js", "Make an Atlas.", "a dashboard for twelve cities", "an explorer of old towns", "a virtual museum",
		"Baue eine Webseite über Brücken", "Mach mir ein Spiel mit echten Burgen", "eine Weltkarte der Vulkane", "eine interaktive Übersicht", "ein 3D-Globus",
		"Fais une page sur les ponts", "un jeu sur les châteaux", "une carte des volcans", "une scène interactive", "Haz una página sobre puentes", "un juego de castillos", "un mapa de volcanes", "una escena",
		"Fai una pagina sui ponti", "un gioco sui castelli", "una mappa dei vulcani", "Faz uma página sobre pontes", "um jogo de castelos", "uma simulação", "Maak een pagina over bruggen", "een spel met kastelen", "een wereldkaart van vulkanen"} {
		if !factsShownRe.MatchString(say) {
			t.Errorf("%q shows nothing", say)
		}
	}
	for _, say := range []string{"Write a letter to Anna Keller about twelve old bridges", "Zum Beispiel zwölf Brücken mit ihrer Länge, als Aufsatz", "What are the ten largest cities in the world?", "Un essai sur douze ponts", "Una lista de doce puentes", "Un tema su dodici ponti", "Een brief over twaalf bruggen", "the rosette of a cathedral"} {
		if factsShownRe.MatchString(say) {
			t.Errorf("%q is asked about", say)
		}
	}
	// Its answer counts when the words it copied stand in the message, most of them, in one form or another.
	message := "Make an atlas of the 14 highest mountains: elevations, first ascents (2024–2026 too) and permit fees."
	for words, want := range map[string]bool{"the 14 highest mountains, elevation and first ascent years": true, "exact elevations, permit fees": true, "real mountain heights and volcanoes, fees": false, "": false, "of it": false, "15 volcanoes and their eruptions": false, "14": true} {
		if factsStand(words, message) != want {
			t.Errorf("%q stands in it: %v", words, !want)
		}
	}
	four := `Here: {"builds": "an atlas", "words": "the 14 highest mountains", "lists": [{"name": "Mountains ", "ask": " A table. "}, {"name": "", "ask": "Another."}, {"name": "c", "ask": "c"}, {"name": "d", "ask": "d"}]}`
	if got := factsIn(four, message); len(got) != 2 || got[0] != (factAsk{"mountains", "A table."}) || got[1] != (factAsk{"things", "Another."}) {
		t.Errorf("of four lists: %+v", got)
	}
	for _, bad := range []string{strings.Replace(four, "an atlas", " Nothing.", 1), strings.Replace(four, "an atlas", "", 1), strings.Replace(four, "the 14 highest mountains", "", 1), "{}", "no"} {
		if got := factsIn(bad, message); got != nil {
			t.Errorf("%s: %+v", bad, got)
		}
	}
}
