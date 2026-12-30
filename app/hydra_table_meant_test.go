package main

import (
	"context"
	"strings"
	"testing"
)

// The most expensive paintings ever sold came without eight of the ten, since the plan had "sold at a public sale" in it, which nobody had
// said. What's needed stays: without "a building" a television mast is among the tallest.
func TestWhatSomebodyAddedToTheMessage(t *testing.T) {
	a, s, m := "ADDED", "SAID", "MEANT"
	for _, x := range []struct {
		name, message string
		belongs, out  []string
		said          []map[int]string
		stay, leave   string
		row           string
	}{
		{"most say that it was added", "The ten most expensive paintings ever sold", []string{"it is a painting", "it was sold at a public sale"}, []string{"private sales", "drawings"},
			[]map[int]string{{1: a, 2: s, 3: a, 4: a, 5: a}, {1: m, 2: s, 3: m, 4: a, 5: s}, {1: a, 2: s, 3: a, 4: a, 5: s}}, "it is a painting", "drawings", "Each row is one painting."},
		{"most say that whoever asks means it, so they see it", "The ten most expensive paintings ever sold", []string{"it is a painting", "it was sold at a public sale"}, nil,
			[]map[int]string{{1: a, 2: s, 3: a}, {1: m, 2: s, 3: m}, {1: m, 2: s, 3: m}}, "it is a painting; it was sold at a public sale", "", ""},
		{"one finds it in the message", "The largest lakes in the United States", []string{"a lake", "in the United States, counted wholly", "a natural lake"}, nil,
			[]map[int]string{{1: s, 2: s, 3: a, 4: a}, {1: s, 2: s, 3: s, 4: a}, {1: s, 2: s, 3: a, 4: a}}, "a lake; in the United States, counted wholly", "", ""},
		{"it has a name of the message in it", "The oldest universities in Europe", []string{"a university", "in Europe: a new version counts by its own day", "teaches today"}, nil,
			[]map[int]string{{2: s, 3: a, 4: a}, {2: s, 3: a, 4: a}}, "a university; in Europe: a new version counts by its own day", "", ""},
		{"and another has that too", "The oldest universities in Europe", []string{"a university in Europe", "in Europe: a new version counts by its own day"}, nil,
			[]map[int]string{{2: s, 3: a}, {2: s, 3: a}, {2: s, 3: a}}, "a university in Europe", "", ""},
		{"one alone says so", "The oldest universities in Europe", []string{"a university", "teaches today"}, []string{"colleges"}, []map[int]string{{2: s, 3: a, 4: a}}, "a university; teaches today", "colleges", ""},
		{"nobody answers", "The oldest universities in Europe", []string{"a university"}, []string{"colleges"}, nil, "a university", "colleges", ""},
	} {
		p := &tablePlan{message: x.message, One: "painting", Row: "Each row is one painting, the one that sold for the most at auction.", Belongs: x.belongs, Out: x.out}
		p.asSaid(x.said)
		row := x.row
		if row == "" {
			row = "Each row is one painting, the one that sold for the most at auction."
		}
		if got := strings.Join(p.Belongs, "; "); got != x.stay || strings.Join(p.Out, "; ") != x.leave || p.Row != row {
			t.Errorf("%s: it belongs when %q, and doesn't: %q. %s", x.name, got, p.Out, p.Row)
		}
	}
	if got := strings.Join(namesSaid("The oldest universities in Europe. Show the Elk Prize too, with Alex's year"), " "); got != "europe elk prize alexs" {
		t.Errorf("names: %s", got)
	}

	// Three are asked, with the message and each line beside its number.
	newTableWorld(t)
	l, models := tableLead(t)
	l.goal = "The ten most expensive paintings ever sold"
	p := &tablePlan{message: l.goal, One: "painting", Row: "Each row is one painting.", Belongs: []string{"it is a painting", "it was sold at a public sale"}, Out: []string{"private sales"}}
	asked := make(chan string, 9)
	models.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		asked <- q.Words
		return "1: it says no more than that - SAID\n2. the message says \"paintings\" - **SAID**\n3: \"ever sold\" is open - ADDED\n**4:** the same – ADDED.", nil, true
	}
	l.asMeant(p)
	if len(asked) != 3 || strings.Join(p.Belongs, "; ") != "it is a painting" || len(p.Out) != 0 {
		t.Errorf("%d were asked, and it belongs when %q, and doesn't: %q", len(asked), p.Belongs, p.Out)
	}
	if w := <-asked; !strings.Contains(w, "The ten most expensive paintings ever sold") || !strings.Contains(w, "\n1. Each row is one painting.\n2. it is a painting\n3. it was sold at a public sale\n4. not: private sales\n") {
		t.Errorf("asked with: %s", w)
	}
	// What the message lists itself needs none of it.
	p.Listed = []string{"Elk", "Fern"}
	if l.asMeant(p); len(asked) != 2 {
		t.Error("asked about a list of the person's own")
	}
}
