package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const threeMenus = "Write a menu text for every dish.\n\nStarters:\n%s\nMains:\n%s\nDesserts:\n%s"

func menu() string {
	return fmt.Sprintf(threeMenus, lots(1, 12, "@. Soup @\n"), lots(1, 8, "@. Roast @\n"), lots(1, 3, "@. Tart @\n"))
}

// What looks like a list's things and isn't among them is found, however few there are: under the next heading, after an empty
// line, in a second table. A word more or a line that says what's to be done isn't.
func TestWhatStandsBesideAListIsFound(t *testing.T) {
	names := "Write a birthday letter for each of these people:\nAnna\nBen\nCarla\nDavid\nEva\nFinn\nGreta\nHannes\n\nIda\nJan\nKlara\n"
	table := "| No. | Name |\n|---|---|\n"
	for name, c := range map[string]struct {
		goal, want string
	}{
		"numbers under headings":       {menu(), "8 1. Roast 1, 3 1. Tart 1"},
		"the rules before the mails":   {"Rules:\n" + lots(1, 3, "@. Rule @ holds.\n") + "\nMails:\n" + lots(1, 12, "@. Where is order @?\n"), "3 1. Rule 1 holds."},
		"points under headings":        {"A line for each:\n\n## Fruit\n" + lots(1, 9, "- a@ pears\n") + "\n## Cheese\n- brie\n- feta\n", "2 - brie"},
		"points, some with numbers":    {"A line for each:\n\n" + lots(1, 9, "- Apple @\n") + "\nAnd these:\n- Brie\n- Feta\n", "2 - Brie"},
		"names after an empty line":    {names, "3 Ida"},
		"and a wish at the end":        {names + "\nKeep them short and friendly, and please don't mention anybody's age.\n", "3 Ida"},
		"nothing but a wish":           {strings.Replace(names, "\nIda\nJan\nKlara\n", "\nKeep them short and friendly, and please don't mention anybody's age.\n", 1), ""},
		"a second table":               {"Reply to each.\n\nBonn:\n\n" + table + lots(1, 9, "| @ | B@ |\n") + "\nGraz:\n\n" + table + lots(20, 24, "| @ | G@ |\n"), "5 | 20 | G20 |"},
		"a table of something else":    {"Reply to each.\n\n" + table + lots(1, 9, "| @ | B@ |\n") + "\nPrices:\n\n| Thing | Price |\n|---|---|\n| cup | 3 |\n| pan | 9 |\n", ""},
		"objects of a second list":     {"Tag them.\n[" + strings.TrimSuffix(lots(1, 9, "{\"id\": @, \"text\": \"t@\"},\n"), ",\n") + "]\nand\n[{\"id\": 20, \"text\": \"t20\"}, {\"id\": 21, \"text\": \"t21\"}]", `2 {"id": 20, "text": "t20"}`},
		"an example in another make":   {"Tag them like {\"id\": 1, \"tag\": \"a\"}.\n[" + strings.TrimSuffix(lots(1, 9, "{\"id\": @, \"text\": \"t@\"},\n"), ",\n") + "]", ""},
		"steps within each":            {"Shorten.\n\n" + lots(1, 9, "## Case @\n\n1. one\n2. two\n3. three\n\n"), ""},
		"mails without names":          {"Answer each.\n\nBonn:\n" + lots(1, 9, "Mail @ (Mia): Hi.\n") + "\nGraz:\n" + lots(1, 5, "Mail @: Hey.\n"), "5 Mail 1: Hey."},
		"mails that go on without":     {"Answer each.\n\nBonn:\n\n" + lots(1, 9, "Mail @ (Mia): Hi.\n") + "\nGraz:\n\n" + lots(10, 14, "E-Mail @: Hey.\n"), "5 E-Mail 10: Hey."},
		"one list, and words after it": {"Translate:\n" + lots(1, 9, "@. The cat has @ lives.\n") + "\nAll of them into German.", ""},
	} {
		lists := listsIn(c.goal)
		if len(lists) == 0 {
			t.Errorf("%s: no list", name)
			continue
		}
		l := slices.MaxFunc(lists, func(a, b textList) int { return len(a.Items) - len(b.Items) })
		var got []string
		for _, o := range listsBeside(c.goal, l) {
			line, _, _ := strings.Cut(c.goal[o.Items[0].From:o.Items[0].To], "\n")
			got = append(got, fmt.Sprintf("%d %s", len(o.Items), line))
		}
		if strings.Join(got, ", ") != c.want {
			t.Errorf("%s: beside the %d there's %q, want %q", name, len(l.Items), strings.Join(got, ", "), c.want)
		}
	}
}

// Several lists are one pile when a model names them all: each thing goes by its heading and the number it has there, whoever
// does it reads what it stands under, and the result has the same headings.
func TestSeveralListsAreOnePile(t *testing.T) {
	says := strings.Replace(saysText("dish"), `"A"`, `"A and B"`, 1)
	says = strings.Replace(says, "dishs", "dishes", 1)
	p := madePile(t, menu(), says)
	if len(p.things) != 20 || p.label(0) != "Starters 1" || p.label(12) != "Mains 1" || p.label(19) != "Mains 8" {
		t.Fatalf("%d things: %s", len(p.things), labelsOf(p))
	}
	if want := "Taken were the 20 dishes from Starters 1 to Mains 8. Not taken: 3 more that look like them, from “1. Tart 1” on."; p.took != want {
		t.Errorf("it says %q", p.took)
	}
	p, _ = p.with(p.beside, thingEnd{})
	if p == nil || len(p.things) != 23 || p.took != "" || p.label(22) != "Desserts 3" {
		t.Fatalf("with the desserts it's %+v", p)
	}
	part := []int{10, 11, 12, 13}
	for title, things := range map[string][]int{"Mains 1 and Mains 2": part[2:], "Mains 1 to 4": {12, 13, 14, 15}, "Mains 3: Roast 3": {14}} {
		if got := p.partTitle(things); got != title {
			t.Errorf("a part is called %q, want %q", got, title)
		}
	}
	ask := pileMessages(p, part)[1].Content
	for _, want := range []string{"Your part is 4 of the 23 dishes: Starters 11, Starters 12, Mains 1 and Mains 2.", "Under “Starters”:\n[Starters 11] 11. Soup 11\n[Starters 12] 12. Soup 12\nUnder “Mains”:\n[Mains 1] 1. Roast 1\n", "like [[Starters 11]]"} {
		if !strings.Contains(ask, want) {
			t.Errorf("a part doesn't have %q:\n%s", want, ask)
		}
	}
	if strings.Contains(ask, "Tart 1") {
		t.Errorf("another part's dish is in the request:\n%s", ask)
	}
	got := p.read("[[Starters 11]]\nEleven.\n\n[[Mains 1]]\nOne.\n\n[[Mains 2]]\nTwo.\n\n[[Starters 12]]\nTwelve.", part, false)
	if len(got) != 4 || got[10].text != "Eleven." || got[11].text != "Twelve." || got[12].text != "One." || got[13].text != "Two." {
		t.Errorf("read as %+v", got)
	}
	all := map[int]pileAnswer{}
	for i := range p.things {
		if i != 14 {
			all[i] = pileAnswer{text: "Good, " + p.label(i) + "."}
		}
	}
	out := p.join(all)
	if at := []int{strings.Index(out, "## Starters\n\n- **Soup 1:** Good, Starters 1."), strings.Index(out, "\n\n## Mains\n\n- **Roast 1:** Good, Mains 1."), strings.Index(out, "*Mains 3 has no answer.*"), strings.Index(out, "\n\n## Desserts\n\n- **Tart 1:** Good, Desserts 1.")}; at[0] != 0 || !slices.IsSorted(at) {
		t.Errorf("%v in\n%s", at, out)
	}
	// A model that finds no letter for "all of them" says "new", though nothing is to be made up: then it means them all.
	if p = madePile(t, menu(), strings.Replace(saysText("dish"), `"A"`, `"new"`, 1)); p.made || len(p.things) != 20 || p.label(12) != "Mains 1" || len(p.beside) != 1 {
		t.Errorf("with \"new\" it's %d things made up: %v, %s", len(p.things), p.made, labelsOf(p))
	}
	// Without headings a letter tells them apart, and where the numbers just go on nothing has to.
	plain := "Answer each.\n\n" + lots(1, 9, "@) Why is it @?\n") + "\nSo much for those, and now to the ones of last week, which are older.\n\n" + lots(1, 8, "@) Where is it, @?\n")
	if p = madePile(t, plain, strings.Replace(saysText("question"), `"A"`, `"A, B"`, 1)); labelsOf(p) != "A1 A2 A3 A4 A5 A6 A7 A8 A9 B1 B2 B3 B4 B5 B6 B7 B8" {
		t.Errorf("without headings they go by %s", labelsOf(p))
	}
	on := "Answer each.\n\nMonday:\n" + lots(1, 9, "@) Why is it @?\n") + "\nTuesday:\n" + lots(10, 18, "@) Where is it, @?\n")
	if p = madePile(t, on, saysText("question")); len(p.things) != 18 || p.label(17) != "18" || p.took != "" {
		t.Errorf("numbers that go on: %d things, %s, %q", len(p.things), labelsOf(p), p.took)
	}
	// A list of another make isn't taken along: nobody could cut the two alike.
	if p, why := newPile("", menu()+"\n"+lots(1, 9, "- side @\n"), listsIn(menu()+"\n"+lots(1, 9, "- side @\n")), 0, pileSays{Pile: true, List: "A and C", One: "dish", Many: "dishes", Form: "text"}); p != nil || !strings.Contains(why, "of different kinds") {
		t.Errorf("a list with points beside one with numbers: %v %q", p != nil, why)
	}
}

// Wherever a second count comes to something else than what was taken, the person is told what was: things that look alike and
// aren't among them, or another number in the request's own words.
func TestWhatWasTakenIsSaid(t *testing.T) {
	mails := func(n int) string { return lots(1, n, "## Mail @\n\nWhere is order @?\n\n") }
	for goal, want := range map[string]string{
		"Answer these 24 mails.\n\n" + mails(24):                                           "",
		"Answer these 25 mails.\n\n" + mails(24):                                           "Taken were the 24 mails from 1 to 24. Your message speaks of 25.",
		"Answer all twenty e-mails, please.\n\n" + mails(24):                               "Taken were the 24 mails from 1 to 24. Your message speaks of 20.",
		"Answer the 24 mails below, the 12 mails from abroad in English.\n\n" + mails(24):  "",
		"Answer these mails in 30 words each. We had 400 mails last year.\n\n" + mails(24): "",
	} {
		if p := madePile(t, goal, saysText("mail")); p.took != want {
			t.Errorf("%.60q: %q, want %q", goal, p.took, want)
		}
	}
	// It stands under the result as well, and only once.
	p := madePile(t, menu(), saysText("dish"))
	r := &pileRun{p: p, got: map[int]pileAnswer{}}
	if want := "Taken were the 12 dishs from 1 to 12. Not taken: 11 more that look like them, from “1. Roast 1” on."; p.took != want || r.p.took != want {
		t.Errorf("it says %q", p.took)
	}
}

// Hydra's second question asks about what a program can't place, and only when there's something: whether the job is wanted for
// the lists beside the one that was named, and whose the words after the last thing are. What it says is done.
func TestHydraAsksWhatElseBelongsToIt(t *testing.T) {
	mails := lots(1, 5, "## Mail @\n\nHello.\n\n") + lots(6, 11, "## Mail @\n\nHello.\n\nIt broke.\n\n") + "## Mail 12\n\nHello.\n\nIt broke.\n\nGive everybody the money back.\n\nMia"
	for name, c := range map[string]struct {
		goal, one, more string
		asked           []string
		things          int
		last, took      string
	}{
		"both others": {menu(), "dish", `{"checks": [], "needs": "nothing", "others": {"P1": "dishs", "P2": "Dish"}}`,
			[]string{"besides the 12 dishs from “1” to “12”, these stand in the request and look like them:\n   P1: under “Mains” 8 from “1. Roast 1” to “8. Roast 8”\n   P2: under “Desserts” 3 from “1. Tart 1” to “3. Tart 3”\n", `As an object: {"P1": …, "P2": …}}`}, 23, "3. Tart 3", ""},
		"one of them": {menu(), "dish", `{"checks": [], "needs": "nothing", "others": {"P2": "dishs", "P1": "other"}}`, nil, 15, "3. Tart 3", "Taken were the 15 dishs from Starters 1 to Desserts 3. Not taken: 8 more that look like them, from “1. Roast 1” on."},
		"none":        {menu(), "dish", `{"checks": [], "needs": "nothing", "others": {"P1": "rules", "P2": "example"}}`, nil, 12, "12. Soup 12", "The 8 from “1. Roast 1” on were taken for rules. The 3 from “1. Tart 1” on were taken for an example."},
		"no answer":   {menu(), "dish", `nothing I can say`, nil, 12, "12. Soup 12", "Taken were the 12 dishs from 1 to 12. Not taken: 11 more that look like them, from “1. Roast 1” on."},
		"the last one's words": {"Answer them.\n\n" + mails, "mail", `{"checks": [], "needs": "nothing", "ends": {"says": "Mia, about her money", "last": 4}}`,
			[]string{"\n   1) “## Mail 12\n\nHello.”\n   2) “It broke.”\n   3) “Give everybody the money back.”\n   4) “Mia”\n   The last of them may still be a piece of this mail,", "who says paragraph 4 and"}, 12, "## Mail 12\n\nHello.\n\nIt broke.\n\nGive everybody the money back.\n\nMia", ""},
		"words for all":  {"Answer them.\n\n" + strings.Replace(mails, "Give everybody the money back.\n\nMia", "All of it in French, please.", 1), "mail", `{"checks": [], "needs": "nothing", "ends": 2}`, nil, 12, "## Mail 12\n\nHello.\n\nIt broke.", ""},
		"nothing to ask": {"Answer them.\n\n" + lots(1, 12, "@. Where is order @?\n"), "mail", `{"checks": [], "needs": "nothing"}`, nil, 12, "12. Where is order 12?", ""},
	} {
		var asked string
		p, why := alikeOf(taskReq{Goal: c.goal}, longestLists(listsIn(c.goal)), false, func(q submitReq) (string, error) {
			if len(q.Messages) == 2 {
				return saysText(c.one), nil
			}
			asked = q.Messages[3].Content
			return c.more, nil
		})
		if p == nil {
			t.Errorf("%s: %s", name, why)
			continue
		}
		for _, w := range c.asked {
			if !strings.Contains(asked, w) {
				t.Errorf("%s: it's asked\n%s\nwithout %q", name, asked, w)
			}
		}
		if n := len(p.things); n != c.things || p.things[n-1].text != c.last || strings.TrimSpace(p.took+" "+p.held) != c.took || p.held != "" && p.took != "" {
			t.Errorf("%s: %d things, the last %q, and it says %q %q", name, n, p.things[n-1].text, p.took, p.held)
		}
		if name == "nothing to ask" && (asked != fmt.Sprintf(alikeMore, "", "") || strings.Contains(asked, "others") || strings.Contains(asked, "ends")) {
			t.Errorf("it's asked\n%s", asked)
		}
		if shown := pileMessages(p, []int{0, 1})[1].Content; strings.Contains(shown, "may still be a piece") || strings.Contains(shown, "Give everybody") || name == "words for all" && !strings.Contains(shown, "Yours are below.]\n\nAll of it in French, please.") {
			t.Errorf("%s: whoever does the first two reads\n%s", name, shown)
		}
	}
}

// A last thing that ends as the others do is whole up to there, however long it is, and what nobody can place goes to everybody
// as just that: whoever answered the other mails read "Everybody gets all of the money back" as a rule.
func TestALastMailsWordsAreNoRule(t *testing.T) {
	mails := lots(1, 23, "## Mail @\n\nMy cup @ is broken.\n\nBest, C@\n\n")
	long := "## Mail 24\n\nHello,\n\nmy cup is broken.\n\nEverybody gets all of the money back, or I'll go to court.\n\n"
	last := func(goal string) (*pile, string) {
		p := madePile(t, goal, saysText("mail"))
		return p, p.things[len(p.things)-1].text
	}
	p, got := last("Answer these mails.\n\n" + mails + long + "Best, C24\n\nAll of it in French.")
	if got != strings.TrimSpace(long)+"\n\nBest, C24" || !strings.HasSuffix(p.common, "\n\nAll of it in French.") {
		t.Errorf("the last is %q, and all get\n%s", got, p.common)
	}
	names := strings.ReplaceAll(mails, "Best, C", "Best,\nC")
	if _, got = last("Answer these mails.\n\n" + names + long + "Best,\nC24\n\nAll of it in French."); got != strings.TrimSpace(long)+"\n\nBest,\nC24" {
		t.Errorf("with the name on a line of its own the last is %q", got)
	}
	if _, got = last("Answer these mails.\n\n" + mails + "## Mail 24\n\nIt's gone.\n\nBest, C24\n\nBest answer all of them in French."); strings.Contains(got, "French") {
		t.Errorf("it has ended, and yet the last is %q", got)
	}
	// It has ended before words that are no longer than the others' paragraphs, too, and a P.S. is its own.
	threes := lots(1, 23, "## Mail @\n\nHello.\n\nMy cup @ is broken.\n\nBest, C@\n\n")
	p, got = last("Answer these mails.\n\n" + threes + "## Mail 24\n\nIt's gone.\n\nBest, C24\n\nAll of it in French.")
	if got != "## Mail 24\n\nIt's gone.\n\nBest, C24" || !strings.HasSuffix(p.common, "\n\nAll of it in French.") || strings.Contains(p.common, "may still be") {
		t.Errorf("the last is %q, and all get\n%s", got, p.common)
	}
	if p, got = last("Answer these mails.\n\n" + threes + "## Mail 24\n\nIt's gone.\n\nBest, C24\n\nP.S. My number is 555-0123."); len(p.ends) > 0 || !strings.HasSuffix(got, "555-0123.") || strings.Contains(p.common, "555") {
		t.Errorf("a P.S.: the last is %q, its end is asked about as %+v, and all get\n%s", got, p.ends, p.common)
	}
	// Nothing shows where it ends, and nobody was asked: all are told so.
	loose := lots(1, 12, "## Mail @\n\nHello.\n\n") + lots(13, 23, "## Mail @\n\nHello, N@.\n\nIt broke.\n\n") + "## Mail 24\n\nHello.\n\nIt broke.\n\nEverybody gets all of the money back."
	p, _ = last("Answer these mails.\n\n" + loose)
	if ask := pileMessages(p, []int{0, 1})[1].Content; !strings.Contains(ask, "[What follows here may still be a piece of the last mail.]\n\nEverybody gets") {
		t.Errorf("whoever does the first two reads\n%s", ask)
	}
}

// Where a model says that the last thing ends, a program goes over it: a wish that isn't in its writer's voice may be meant for all,
// and one that is may not. Such words go to everybody with a doubt, whatever the model said, and to nobody as an order.
func TestAWishAtTheEndIsGoneOver(t *testing.T) {
	mails := lots(1, 5, "## Mail @\n\nHello.\n\n") + lots(6, 11, "## Mail @\n\nHello.\n\nIt broke.\n\n") + "## Mail 12\n\nHello, my cup is broken.\n\n"
	for _, c := range []struct {
		more   string
		says   int // the paragraph that a model takes for its last one
		own    int // and the last that's its own for sure
		unsure bool
	}{
		{"Please answer in Spanish, my English isn't good.", 2, 2, false},
		{"All of my friends got their money back, so give me mine.", 2, 2, false},
		{"It was a present.", 2, 2, false},
		{"Answer soon, please.\n\nGreta Hahn", 3, 3, false},
		{"Bitte antworten Sie bald, ich brauche sie.", 2, 2, false},
		{"In French, please.", 2, 1, true},
		{"Be friendly.\n\nDon't promise a date.", 3, 1, true},
		{"It was a present.\n\nKeep all of them short.", 3, 2, true},
		{"I want my money back, all of it.", 1, 1, true},
		{"Sign all of them with “Your team at Acme”.", 1, 1, false},
		{"It was a present.\n\nNo more than 50 words each.", 2, 2, false},
	} {
		goal := "Answer them.\n\n" + mails + c.more + "\n"
		p, why := alikeOf(taskReq{Goal: goal}, listsIn(goal), false, func(q submitReq) (string, error) {
			if len(q.Messages) == 2 {
				return saysText("mail"), nil
			}
			return fmt.Sprintf(`{"checks": [], "needs": "nothing", "ends": {"says": "somebody", "last": %d}}`, c.says), nil
		})
		if p == nil {
			t.Fatalf("%q: %s", c.more, why)
		}
		parts := strings.Split("## Mail 12\n\nHello, my cup is broken.\n\n"+c.more, "\n\n")
		own := strings.Join(parts[:c.own+1], "\n\n")
		rest := strings.Join(parts[c.own+1:], "\n\n")
		if got := p.things[11].text; got != own {
			t.Errorf("%q, and it says %d: the last is %q, want %q", c.more, c.says, got, own)
		}
		first, last := pileMessages(p, []int{0, 1})[1].Content, pileMessages(p, []int{11})[1].Content
		switch doubt := "[What follows here may still be a piece of the last mail.]\n\n" + rest; {
		case rest == "":
			if strings.Contains(first, "may still be a piece") || strings.Contains(first, c.more) {
				t.Errorf("%q is the last one's own, and whoever does the first two reads\n%s", c.more, first)
			}
		case c.unsure != strings.Contains(first, doubt) || !strings.Contains(first, rest) || c.unsure != strings.Contains(last, "(After it the request goes on: “"+rest+"”"):
			t.Errorf("%q: unsure should be %v, and whoever does the first two reads\n%s\nand the last one\n%s", c.more, c.unsure, first, last)
		}
	}
}

// One list right below another, with no empty line between, is found as those with one are: the last starter doesn't have all the main
// dishes in it. A line below a thing where the others are one each may be a thing as well, one that's made a little otherwise: a model
// is asked, and what it doesn't say the person is told. One whose number is just the missing one is that thing.
func TestListsRightBelowOneAnother(t *testing.T) {
	for _, head := range []string{"%s:", "**%s**"} {
		goal := "Write a menu text for every dish.\n\n"
		for k, name := range []string{"Starters", "Mains", "Desserts"} {
			goal += fmt.Sprintf(head, name) + "\n" + lots(1, []int{9, 8, 3}[k], []string{"@. Soup @\n", "@. Roast @\n", "@. Tart @\n"}[k])
		}
		p, why := hydraPile(goal, "A", "dish/dishes", "", `, "others": {"P1": "dishes", "P2": "dishes"}`)
		if p == nil || len(p.things) != 20 || p.things[8].text != "9. Soup 9" || p.label(9) != "Mains 1" || p.things[19].text != "3. Tart 3" {
			t.Errorf("%s all three as one: %s %+v", head, why, p)
		}
		if p, _ = hydraPile(goal, "A", "dish/dishes", "", ""); p == nil || p.things[8].text != "9. Soup 9" || p.took != "Taken were the 9 dishes from 1 to 9. Not taken: 11 more that look like them, from “1. Roast 1” on." {
			t.Errorf("%s nobody says what the others are: %+v", head, p)
		}
	}
	rooms := "Write a card for each of our rooms.\n\n" + lots(101, 110, "Room @: a bed\n") + lots(211, 214, "Suite @: a piano\n")
	for more, c := range map[string]struct {
		things     int // 0: one computer does it
		took, held string
	}{
		`, "others": {"P1": "rooms"}`: {},
		`, "others": {"P1": "other"}`: {things: 10},
		`, "others": {"P1": "rules"}`: {things: 10, held: "The 4 from “Suite 211: a piano” on were taken for rules."},
		"":                            {things: 10, took: "Taken were the 10 rooms from 101 to 110. Not taken: 4 more that look like them, from “Suite 211: a piano” on."},
	} {
		p, why := hydraPile(rooms, "A", "room", "", more)
		if (p == nil) != (c.things == 0) || p != nil && (len(p.things) != c.things || p.things[9].text != "Room 110: a bed" || p.took != c.took || p.held != c.held || !strings.Contains(p.common, "Suite 212: a piano")) {
			t.Errorf("suites, and it says %q: %s %+v", more, why, p)
		}
		if p != nil && strings.Contains(p.common, "may still be a piece of the last room") != (c.held == "") {
			t.Errorf("suites, and it says %q: all get\n%s", more, p.common)
		}
	}
	p := madePile(t, "A card for each.\n\n"+lots(101, 110, "Room @\n")+"Suite 211\n", saysText("room"))
	if ask := p.asksMore("A card for each.\n\n"+lots(101, 110, "Room @\n")+"Suite 211\n", false); !strings.Contains(ask, "\n   P1: “Suite 211”\n") {
		t.Errorf("it's asked\n%s", ask)
	}
	// One in the middle that's a rule is told of once, and cuts nothing off.
	middle := "Answer each question.\n\n" + strings.Replace(ofEach("\n", "@. Why is it that TT?"), "\n8. ", "\nTwo sentences each.\n8. ", 1)
	if p, why := hydraPile(middle, "A", "question", "", `, "others": {"P1": "rules"}`); p == nil || p.held != "The one from “Two sentences each.” on was taken for rules." || len(p.things) != 14 || p.things[13].text != "14. Why is it that the lamp hums all night?" {
		t.Errorf("a rule in the middle: %s %+v", why, p)
	}
	// Days of the next month, a paragraph each, are the same kind of thing, and each goes by its day.
	diary := "Shorten each day.\n\n" + lots(23, 31, "March @\nIt rained.\n\n") + lots(1, 5, "April @\nIt snowed.\n\n")
	if p, why := hydraPile(diary, "A", "day", "", `, "others": {"P1": "days"}`); p == nil || len(p.things) != 14 || p.label(8) != "March 31" || p.label(9) != "April 1" {
		t.Errorf("a diary over two months: %s %+v", why, p)
	}
	for name, c := range map[string]struct {
		goal, one string
		at        int
		text      string
	}{
		"a space is missing":  {strings.Replace(ofEach("\n", "@. Why is it that TT?"), "7. Why", "7.Why", 1), "question", 6, "7.Why is it that the manual is only in Dutch?"},
		"another mark":        {strings.Replace(ofEach("\n", "@. Why is it that TT?"), "7. Why", "7) Why", 1), "question", 6, "7) Why is it that the manual is only in Dutch?"},
		"another word":        {strings.Replace(ofEach("\n\n", "Mail @:\nUU.\nNN"), "Mail 6:", "SMS 6:", 1), "message", 5, "SMS 6:\nI want to change my address.\nFinn Park"},
		"a suite among rooms": {strings.Replace(ofEach("\n", "Room @: in CC"), "Room 5:", "Suite 5:", 1), "room", 4, "Suite 5: in Linz"},
	} {
		if p, why := hydraPile("Answer each.\n\n"+c.goal, "A", c.one, "", ""); p == nil || len(p.things) != 14 || p.things[c.at].text != c.text || p.took != "" {
			t.Errorf("%s: %s %+v", name, why, p)
		}
	}
	for _, make := range []string{"Mail @:\nNN", "## @. NN\nUU."} { // the sixth point in the fifth isn't the sixth that's missing, nor is one right below another line
		all := strings.Split(ofEach("\x00", make), "\x00")
		all[4] += "\n\n" + lots(1, 7, "@) one\n\n") + "He wrote:\n" + map[bool]string{true: "## 6) Hello", false: "SMS 6: Hello"}[make[0] == '#']
		if p, _ := hydraPile("Answer each.\n\n"+strings.Join(slices.Delete(all, 5, 6), "\n\n"), "A", "mail", "", ""); p == nil || len(p.things) != 13 || !strings.Contains(p.things[4].text, "7) one") {
			t.Errorf("%q, and the sixth is missing: %+v", make, p)
		}
	}
	for name, goal := range map[string]string{
		"a number is forgotten":  strings.Replace(ofEach("\n", "@. Why is it that TT?"), "7. Why", "Why", 1),
		"a dash is forgotten":    strings.Replace(ofEach("\n", "- Why is it that TT?"), "- Why is it that the manual", "Why is it that the manual", 1),
		"a longer dash":          strings.Replace(ofEach("\n", "- Why is it that TT?"), "- Why is it that the lamp", "– Why is it that the lamp", 1),
		"one more after the ten": ofEach("\n", "@. Why is it that TT?") + "\nBonus: Why is it so late?",
	} {
		if p, why := hydraPile("Answer each question.\n\n"+goal, "A", "question", "", ""); p == nil || !strings.Contains(p.took, "Not taken: 1 more that looks like them, from “") {
			t.Errorf("%s, and nobody is told: %s %+v", name, why, p)
		}
	}
	// A list in the last of them, under a heading of its own, isn't the next one.
	if p, _ := hydraPile("Answer each.\n\n"+ofEach("\n", "@. Hello, it's NN.\nMy order:\n1) cup\n2) pan"), "A", "mail", "", ""); p == nil || !strings.HasSuffix(p.things[13].text, "2) pan") {
		t.Errorf("a list in the last one: %+v", p)
	}
	// Headings that each of them has are their own.
	if p, _ := hydraPile("Write a line on each.\n\n"+ofEach("\n", "- CC\nOpen today:"), "A", "town", "", ""); p == nil || p.things[3].text != "- Ulm\nOpen today:" || strings.Contains(p.common, "Open") || len(p.things[5].over) > 0 {
		t.Errorf("each has a line with a colon: %+v", p)
	}
	// A line that goes on, or one that's indented, is a piece of its thing, and so is a day.
	if p, _ := hydraPile("Answer each.\n\n"+ofEach("\n", "@. UU, says NN")+", since\n24. Dezember.", "A", "mail", "", ""); p.took != "" || !strings.HasSuffix(p.things[13].text, "since\n24. Dezember.") {
		t.Errorf("a day in the last one: %q, and it says %q", p.things[13].text, p.took)
	}
	if p, _ := hydraPile("Describe each product.\n\n"+strings.NewReplacer("Bern", "Bern,\nthe green one\n  with poles", "Ulm", "Ulm,\nin three sizes:").Replace(ofEach("\n", "- Tent from CC")), "A", "product", "", ""); p.took != "" || p.things[2].text != "- Tent from Bern,\nthe green one\n  with poles" || p.things[3].text != "- Tent from Ulm,\nin three sizes:" {
		t.Errorf("a line that goes on: %q, %q, and it says %q", p.things[2].text, p.things[3].text, p.took)
	}
}

// A heading halfway that isn't marked with # is told to those after it as well: "Tuesday:" below the seventh appointment, "Kids:" among
// the points, a row of its own in a table or a sheet. All of Tuesday's reminders said Monday. The one above it hasn't got it, where the
// things are a line each.
func TestTheDayHalfwayIsToldToThoseAfterIt(t *testing.T) {
	list := func(from, to int, line string) (s string) {
		for i := from; i <= to; i++ {
			s += strings.NewReplacer("@", fmt.Sprint(i), "NN", somePeople[i-1]).Replace(line)
		}
		return s
	}
	const order = "Write a reminder for each of these appointments, with its day.\n\n"
	for name, c := range map[string]struct {
		goal string
		own  bool // the one above it has the line as well
	}{
		"numbers":           {order + "Monday:\n" + list(1, 7, "@. 9:00 NN\n") + "\nTuesday:\n" + list(8, 14, "@. 9:00 NN\n"), false},
		"in bold":           {order + "**Monday**\n" + list(1, 7, "@. 9:00 NN\n") + "\n**Tuesday**\n" + list(8, 14, "@. 9:00 NN\n"), false},
		"points":            {order + "Monday:\n" + list(1, 7, "- 9:00 NN\n") + "Tuesday:\n" + list(8, 14, "- 9:00 NN\n"), false},
		"names":             {order + "Monday:\n" + list(1, 7, "NN at the office\n") + "Tuesday:\n" + list(8, 14, "NN at the office\n"), false},
		"with a text each":  {order + "**Monday**\n\n" + list(1, 7, "Number @\nNN\n\n") + "**Tuesday**\n\n" + list(8, 14, "Number @\nNN\n\n"), true},
		"a table of names":  {order + "| Name | Where |\n|---|---|\n| **Monday** | |\n" + list(1, 7, "| NN | office |\n") + "| **Tuesday** | |\n" + list(8, 14, "| NN | office |\n"), false},
		"a table":           {order + "| Time | Name |\n|---|---|\n| **Monday** | |\n" + list(1, 7, "| 9:00 | NN |\n") + "| **Tuesday** | |\n" + list(8, 14, "| 9:00 | NN |\n"), false},
		"pasted from cells": {order + "Monday\t\t\n" + list(1, 7, "9:00\tNN\tBonn\n") + "Tuesday\t\t\n" + list(8, 14, "9:00\tNN\tBonn\n"), false},
	} {
		p, why := hydraPile(c.goal, "A", "appointment", "", `, "others": {"P1": "other"}`)
		if p == nil || eachHasItsOwn(p, somePeople) != "" {
			t.Errorf("%s: %s %+v", name, why, p)
			continue
		}
		for from, told := range map[int]bool{0: false, 4: false, 7: true, 11: true} {
			if ask := pileMessages(p, []int{from, from + 1, from + 2})[1].Content; strings.Contains(ask, "the request has these lines: “") != told || told && !strings.Contains(ask, "Tuesday") {
				t.Errorf("%s: whoever does those from %d on is told of the day: %v\n%s", name, from+1, !told, ask)
			}
		}
		if strings.Contains(p.things[6].text, "Tuesday") != c.own || p.took != "" {
			t.Errorf("%s: the seventh is %q, and it says %q", name, p.things[6].text, p.took)
		}
	}
	// One of the lines may only have a colon by mistake, so somebody is asked, and the person is told.
	places := "Write about each of these places.\n\n" + strings.Replace(ofEach("\n", "Harbor of CC"), "Harbor of Bern", "Harbor of Bern:", 1)
	if p, why := hydraPile(places, "A", "place", "", `, "others": {"P1": "places"}`); p != nil || why != "some of its things stand within others" {
		t.Errorf("a place with a colon is a heading: %+v", p)
	}
	if p, _ := hydraPile(places, "A", "place", "", ""); !strings.HasSuffix(p.took, "Not taken: 1 more that looks like them, from “Harbor of Bern:” on.") {
		t.Errorf("a place with a colon, and it says %q", p.took)
	}
}

// What stands below the closing of the last mail is no order for the others: a P.S., the mail it answers, an address. Everybody has it with
// the doubt it's in, and a model is asked. "Everybody gets the full price back" went to all as the person's own words.
func TestAPostscriptIsNobodysOrder(t *testing.T) {
	mails := "Answer each of these mails by our rules: money only goes back within 30 days.\n\n" + ofEach("\n\n", "## Mail @\n\nHello,\n\nTT.\n\nBest, NN")
	const doubt = "[What follows here may still be a piece of the last mail.]\n\n"
	for _, more := range []string{
		"P.S. Sign them all with our name.",
		"On Mon, Mar 2, 2026 at 9:10 AM Support <support@example.com>\nwrote:\n> Everybody gets a new one, please be patient.",
		"-----Original Message-----\nEach of our lamps comes with a cup.",
		"Noah Finch, Head of Purchasing\nAcme Ltd., 4 Mill Lane, Rome",
	} {
		p, _ := hydraPile(mails+"\n\n"+more, "A", "mail", "", "")
		first, last := pileMessages(p, []int{0, 1})[1].Content, pileMessages(p, []int{13})[1].Content
		if !strings.Contains(first, doubt+more) || !strings.Contains(last, "(After it the request goes on: “"+more+"” If that's still a piece of number 14") {
			t.Errorf("%q: whoever does the first two reads\n%s\nand the last one\n%s", more, first, last)
		}
		if p, _ = hydraPile(mails+"\n\n"+more, "A", "mail", "", `, "ends": {"says": "Noah", "last": 4}`); !strings.HasSuffix(p.things[13].text, "Best, Noah Finch\n\n"+more) || strings.Contains(p.common, more) {
			t.Errorf("%q, and a model says that it's his: the last is\n%s\nand all get\n%s", more, p.things[13].text, p.common)
		}
	}
	// A P.S. in which nobody asks for anything about the answers is his, also when a model says that it's the person's (it did, Dec 30 2026:
	// seven others were promised "a free tea bag"). The note says so, in case it was meant for all.
	for _, ps := range []string{"PS: Everybody who has written to you today gets the full price back.", "P.S. All prices were promised to be cut in half."} {
		for _, says := range []string{"", `, "after": "` + strings.Join(strings.Fields(ps)[:4], " ") + `"`, `, "ends": {"says": "Noah", "last": 3}`} {
			ends := ""
			if strings.Contains(says, "ends") {
				says, ends = "", says
			}
			p, _ := hydraPile(mails+"\n\n"+ps, "A", "mail", says, ends)
			first, last := pileMessages(p, []int{0, 1})[1].Content, pileMessages(p, []int{13})[1].Content
			if strings.Contains(first, ps[4:]) || !strings.HasSuffix(p.things[13].text, "Best, Noah Finch\n\n"+ps) || !strings.Contains(last, ps) || !strings.Contains(p.took, "“"+ps+"” at the end was read as a part of the last mail. If you meant it for all of them") {
				t.Errorf("%q, and a model says %q: whoever does the first two reads\n%s\nthe last is\n%s\nand it says %q", ps, says+ends, first, p.things[13].text, p.took)
			}
		}
	}
	for _, ps := range []string{"P.S. Everybody gets a free tea bag.", "PS:\n\nEverybody gets a free tea bag."} {
		if p, _ := hydraPile(mails+"\n\n"+ps+"\n\nAll of them in French, please.", "A", "mail", "", ""); !strings.HasSuffix(p.things[13].text, "a free tea bag.") || strings.Contains(p.common, "tea bag") || !strings.HasSuffix(p.common, "Yours are below.]\n\nAll of them in French, please.") || !strings.Contains(p.took, "a part of the last mail.") {
			t.Errorf("%q and then a wish for all: the last is\n%s\nand all get\n%s\n%s", ps, p.things[13].text, p.common, p.took)
		}
	}
	labels := "Answer each of these mails by our rules: money only goes back within 30 days.\n\n" + ofEach("\n\n\n", "From: NN\nSubject: A cup\n\nHello,\nTT.\nBest wishes\nNN") + "\n\nP.S. Everybody who has written today gets a free tea bag."
	if p, _ := hydraPile(labels, "A", "mail", `, "after": "P.S. Everybody who has"`, ""); !strings.HasSuffix(p.things[13].text, "a free tea bag.") || strings.Contains(p.common, "tea bag") || !strings.Contains(p.took, "was read as a part of the last mail.") {
		t.Errorf("mails by their heads: the last is\n%s\nand all get\n%s\n%s", p.things[13].text, p.common, p.took)
	}
	if p, _ := hydraPile(mails+"\n\nP.S. I'm away in May.\n\nAll of them in French, please.", "A", "mail", "", ""); !strings.HasSuffix(p.things[13].text, "away in May.") || !strings.HasSuffix(p.common, "Yours are below.]\n\nAll of them in French, please.") || p.took != "" {
		t.Errorf("a P.S. and then a wish for all: the last is\n%s\nand all get\n%s\n%s", p.things[13].text, p.common, p.took)
	}
	// An address right below the name is his without a question, and a wish below that is everybody's, also with no empty line.
	for _, c := range []struct{ below, own, all string }{
		{"\nHead of Purchasing at Acme\nPhone: 555-0123\n\nAll of them in French, please.", "\nHead of Purchasing at Acme\nPhone: 555-0123", "Yours are below.]\n\nAll of them in French, please."},
		{"\nAll of them in French", "", "Yours are below.]\nAll of them in French"},
		{"\nFriendly, and with our address below.", "", doubt + "Friendly, and with our address below."},
	} {
		if p, _ := hydraPile(mails+c.below, "A", "mail", "", ""); !strings.HasSuffix(p.things[13].text, "Best, Noah Finch"+c.own) || !strings.HasSuffix(strings.Replace(p.common, doubt[:len(doubt)-1], doubt, 1), c.all) && !strings.HasSuffix(p.common, c.all) {
			t.Errorf("%q: the last is\n%s\nand all get\n%s", c.below, p.things[13].text, p.common)
		}
	}
	// In his own voice it's his where it isn't longer than the others are.
	longer := strings.Replace(mails, "the lid does not fit.", "the lid does not fit.\n\nIt was new.\n\nIt's red.", 1)
	if p, _ := hydraPile(longer+"\n\nP.S. My number is 555-0123.", "A", "mail", "", ""); !strings.HasSuffix(p.things[13].text, "P.S. My number is 555-0123.") || strings.Contains(p.common, "555") {
		t.Errorf("in his own voice: the last is\n%s\nand all get\n%s", p.things[13].text, p.common)
	}
}

// Where the last of some mails ends, and what of the words behind it everybody gets: as the person's own, with a doubt, or not at all.
func TestWhereTheLastMailEnds(t *testing.T) {
	mails := "Answer these mails.\n\n" + lots(1, 11, "## Mail @\n\nHello.\n\nMy cup @ is broken.\n\nBest, C@\n\n") + "## Mail 12\n\nIt's gone.\n\n"
	parted := "Answer these mails.\n\n" + lots(1, 11, "Mail @\nHello, my cup @ is broken.\nBest, C@\n---\n") + "Mail 12\nIt's gone.\n"
	mixed := "Answer these mails.\n\n"
	for i := range 11 {
		mixed += fmt.Sprintf("## Mail %d\n\nHello.\n\nMy cup %d is broken.\n\n%s\nC%d\n\n", i+1, i+1, []string{"Thanks,", "Best,", "Cheers,"}[i%3], i+1)
	}
	mixed += "## Mail 12\n\nIt's gone.\n\n"
	const doubt = "[What follows here may still be a piece of the last mail.]\n\n"
	for name, c := range map[string]struct{ goal, after, own, all string }{
		"a wish and then thanks":              {mails + "Best, C12\n\nAll of it in French.\n\nThanks!", "", "Best, C12", "All of it in French.\n\nThanks!"},
		"a wish and then danke":               {mails + "Best, C12\n\nBitte alle auf Deutsch, höchstens 50 Wörter.\n\nDanke!", "", "Best, C12", "Bitte alle auf Deutsch, höchstens 50 Wörter.\n\nDanke!"},
		"a wish and the person's own name":    {mails + "Best, C12\n\nKeep them under 50 words.\n\nThank you,\nAlex", "", "Best, C12", "Keep them under 50 words.\n\nThank you,\nAlex"},
		"others end with thanks as well":      {mixed + "Best,\nC12\n\nAll of it in French.\n\nThanks!", "", "Best,\nC12", doubt + "All of it in French.\n\nThanks!"},
		"thanks in the middle of the mail":    {mixed + "Many thanks in advance!\n\nPlease send it soon.\n\nBest,\nC12", "", "Best,\nC12", ""},
		"and a wish below that one":           {mixed + "Many thanks in advance!\n\nPlease send it soon.\n\nBest,\nC12\n\nAll of it in French.", "", "Best,\nC12", "All of it in French."},
		"a P.S. and a wish on the next line":  {mails + "Best, C12\n\nP.S. My number is 555-0123.\nKeep all of them under 50 words.", "", "555-0123.", doubt + "Keep all of them under 50 words."},
		"and a model says where that begins":  {mails + "Best, C12\n\nP.S. My number is 555-0123.\nKeep all of them under 50 words.", "Keep all of them", "555-0123.", "Keep all of them under 50 words."},
		"a P.S., a line of dashes and a wish": {mails + "Best, C12\n\nP.S. My number is 555-0123.\n---\nKeep all of them under 50 words.", "", "555-0123.", "---\nKeep all of them under 50 words."},
		"mails parted by lines of dashes":     {parted + "Best, C12\nPS: Call me on 555-0123.\n---\nKeep all of them under 50 words.", "", "555-0123.", "---\nKeep all of them under 50 words."},
		"a P.S., a wish and thanks":           {mails + "Best, C12\n\nP.S. My number is 555-0123.\n\nAll of it in French, please.\n\nThanks!", "", "555-0123.", "All of it in French, please.\n\nThanks!"},
		"a P.S. about the answers":            {mails + "Best, C12\n\nP.S. All answers in French.", "", "Best, C12", doubt + "P.S. All answers in French."},
		"and a model says it's the person's":  {mails + "Best, C12\n\nP.S. All answers in French.", "P.S. All answers in", "Best, C12", "P.S. All answers in French."},
		"a PS 5":                              {mails + "Best, C12\n\nPS 5 owners get 10 euros off, say so in each answer.", "", "Best, C12", doubt + "PS 5 owners get 10 euros off, say so in each answer."},
	} {
		says := ""
		if c.after != "" {
			says = `, "after": "` + c.after + `"`
		}
		p, why := hydraPile(c.goal, "A", "mail", says, "")
		if p == nil {
			t.Errorf("%s: no pile, %s", name, why)
			continue
		}
		_, all, _ := strings.Cut(p.common, "Yours are below.]")
		first := strings.ReplaceAll(pileMessages(p, []int{0, 1})[1].Content, doubt[:len(doubt)-1]+"Keep", doubt+"Keep") // right below it
		if last := p.things[len(p.things)-1].text; len(p.things) != 12 || !strings.HasSuffix(last, c.own) || !strings.Contains(first, "Yours are below.]") || strings.TrimSpace(all) != c.all && !strings.Contains(first, c.all) || c.all != "" && !strings.Contains(first, c.all) || strings.Contains(first, "may still be a piece") != strings.HasPrefix(c.all, doubt) {
			t.Errorf("%s: %d mails, the last ends %q, and all get %q\n%s", name, len(p.things), last[max(len(last)-60, 0):], strings.TrimSpace(all), first[strings.Index(first, "Yours are below.]"):][:min(len(first)-strings.Index(first, "Yours are below.]"), 260)])
		}
	}
}

// A wish right below the last name, row or number is none of the things, and all of them have it, when a model says how it begins, or what
// that line is. One that a model has quoted by mistake is asked about, and the person is told of it.
func TestAWishRightBelowTheLast(t *testing.T) {
	const wish = "All of them in French, please."
	after := `, "after": "All of them in French,"`
	for name, c := range map[string]struct{ list, first, more, took string }{
		"names":                 {ofEach("\n", "NN"), after, `, "others": {"P1": "rules"}`, ""},
		"rows":                  {"id,name,city\n" + ofEach("\n", "QQ,NN,CC"), after, `, "others": {"P1": "rules"}`, ""},
		"rows with line breaks": {"id,name,note\n" + ofEach("\n", "QQ,NN,\"Hello,\nit's me\""), after, `, "others": {"P1": "rules"}`, ""},
		"paragraphs":            {ofEach("\n\n", "It broke, and NN is angry.") + "\n", after, `, "others": {"P1": "rules"}`, ""},
		"numbers":               {ofEach("\n", "@. NN"), after, "", ""},
		"numbers, asked about":  {ofEach("\n", "@. NN"), "", `, "others": {"P1": "rules"}`, ""},
		"numbers, nobody says":  {ofEach("\n", "@. NN"), "", "", "Taken were the 14 people from 1 to 14. Not taken: 1 more that looks like them, from “All of them in French, please.” on."},
		"names, asked in vain":  {ofEach("\n", "NN"), after, "", "Taken were the 14 people from Anna Keller to Noah Finch. Not taken: 1 more that looks like them, from “All of them in French, please.” on."},
	} {
		p, why := hydraPile("Write a letter to each of these people.\n\n"+c.list+"\n"+wish, "A", "person/people", c.first, c.more)
		if p == nil || eachHasItsOwn(p, somePeople) != "" || p.took != c.took {
			t.Errorf("%s: %s %+v", name, why, p)
			continue
		}
		for _, part := range [][]int{{0, 1}, {12, 13}} {
			if ask := pileMessages(p, part)[1].Content; !strings.Contains(ask[:strings.Index(ask, "=== END")], "All of them in French") || strings.Contains(p.things[13].text, "French") {
				t.Errorf("%s: %s are asked\n%s", name, p.names(part), ask)
			}
		}
	}
	mistake := "Shorten each of these texts.\n\n" + ofEach("\n", "UU, and that's all NN says")
	quoted := `, "after": "The lamp hums all night,"`
	if p, _ := hydraPile(mistake, "A", "text", quoted, `, "others": {"P1": "texts"}`); eachHasItsOwn(p, somePeople) != "" {
		t.Errorf("the last text is quoted by mistake, and it's %d", len(p.things))
	}
	if p, _ := hydraPile(mistake, "A", "text", quoted, ""); !strings.Contains(p.took, "Not taken: 1 more that looks like them, from “The lamp hums all night,") {
		t.Errorf("the last text is quoted by mistake, and it says %q", p.took)
	}
	if p, _ := hydraPile("A card for each:\n"+ofEach("\n", "NN")+"\n\nIda\n", "A", "person/people", `, "after": "Ida"`, `, "others": {"P1": "people"}`); len(p.things) != 15 || p.things[14].text != "Ida" {
		t.Errorf("one more after an empty line, and it's %d", len(p.things))
	}
	if p, _ := hydraPile(mistake, "A", "text", `, "after": "The lamp"`, ""); len(p.things) != 14 || p.took != "" {
		t.Errorf("two words of the last text, and it's %d, and it says %q", len(p.things), p.took)
	}
}

// What's to be done may stand right above the first paragraph, with no empty line, or below the last thing. The first review got no answer
// then, and with the order at the end nobody knew what to do. Where the order and the first one can't be told apart, one computer does it.
func TestTheOrderMayStandRightAboveOrBelow(t *testing.T) {
	reviews, names := ofEach("\n\n", "UU, and NN is angry."), ofEach("\n", "NN")
	for name, c := range map[string]struct {
		goal, first, order string
		pile               bool
	}{
		"right above, with a colon":     {"Reply to each of these reviews:\n" + reviews, "", "Reply to each", true},
		"after a line, with a colon":    {"I've got some reviews.\n\nReply to each of these:\n" + reviews, "", "Reply to each", true},
		"right above, with a point":     {"Reply to each of these reviews.\n" + reviews, "", "", false},
		"and a wish at the end":         {"Reply to each of these reviews.\n" + reviews + "\n\nBe friendly.", `, "after": "Be friendly."`, "", false},
		"with no order at all":          {ofEach("\n\n", "From: NN\nSubject: Order QQ\n\nHello, TT."), "", "", true},
		"a line with a colon in each":   {ofEach("\n\n", "From CC\nIn 3 words:\nUU, says NN.") + "\n\nReply to each of these reviews.", "", "Reply to each", true},
		"a colon in the first of them":  {"# My reviews\n\nNice, says Anna Keller.\nPros:\nlight and green\n\n" + strings.SplitN(reviews, "\n\n", 2)[1], "", "# My reviews", true},
		"two words at the end":          {"Reply to each of these.\n\n" + reviews + "\n\nBe friendly.", `, "after": "Be friendly."`, "Be friendly.", true},
		"an order of two lines":         {"Reply to each of these reviews.\nBe friendly, and keep it short.\n\n" + reviews, "", "Be friendly", true},
		"in a language it doesn't know": {"Vastaa arvosteluihin.\n" + reviews, "", "", false},
		"at the end":                    {reviews + "\n\nReply to each of these reviews.", `, "after": "Reply to each of these"`, "Reply to each", true},
		"at the end, and nobody says":   {reviews + "\n\nReply to each of these reviews.", "", "Reply to each", true},
		"below an empty line":           {"\n\n" + names + "\nWrite a letter to each of them.\n", "", "Write a letter", true},
		"at the end of names":           {names + "\nWrite a letter to each of them.", "", "Write a letter", true},
		"at the end of sections":        {ofEach("\n\n", "## NN\n\nTT.") + "\n\nReply to each of these reviews.", "", "Reply to each", true},
		"in the last of the sections":   {strings.Replace(ofEach("\n\n", "## NN\n\nTT."), "## Eva Hill\n", "## Eva Hill\n\nHello.\n", 1) + "\n\nReply to each of these reviews.", "", "Reply to each", true},
		"above, and a wish like it":     {"Reply to each of these reviews.\n\n" + reviews + "\n\nWrite all of them in French.", `, "first": 1`, "Write all of them", true},
		"below, and nobody knows it":    {reviews + "\n\nVastaa kaikkiin arvosteluihin.", `, "after": "Vastaa kaikkiin arvosteluihin."`, "", false},
		"at the end of numbers":         {ofEach("\n", "@. NN") + "\nWrite a letter to each of them.", "", "Write a letter", true},
	} {
		p, why := hydraPile(c.goal, "A", "review", c.first, "")
		if (p != nil) != c.pile {
			t.Errorf("%s: a pile: %v, %s", name, p != nil, why)
			continue
		}
		if p == nil {
			continue
		}
		if wrong := eachHasItsOwn(p, somePeople); wrong != "" || !strings.Contains(p.common, c.order) {
			t.Errorf("%s: %s, and all get\n%s", name, wrong, p.common)
		}
	}
}

// A heading with square brackets doesn't break the marks before the answers, which stand in those: the answers to the wishes stood below the
// ninth bug.
func TestAHeadingWithBrackets(t *testing.T) {
	goal := "Answer each point.\n\nBugs:\n" + lots(1, 9, "@. It broke, @.\n") + "\nWishes [later]:\n" + lots(1, 8, "@. A button, @.\n")
	p, why := hydraPile(goal, "A and B", "point", "", "")
	if p == nil {
		t.Fatal(why)
	}
	part, reply := []int{7, 8, 9, 10}, ""
	for _, i := range part {
		reply += "[[" + p.label(i) + "]]\nYes, " + p.things[i].text + "\n\n"
	}
	got := p.read(reply, part, false)
	for _, i := range part {
		if got[i].text != "Yes, "+p.things[i].text {
			t.Errorf("%s: %q", p.call(i), got[i].text)
		}
	}
}
