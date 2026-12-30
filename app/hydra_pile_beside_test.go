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
	// It has ended before words that are no longer than the others' paragraphs, too, and a P.S. in its own voice leaves it open.
	threes := lots(1, 23, "## Mail @\n\nHello.\n\nMy cup @ is broken.\n\nBest, C@\n\n")
	p, got = last("Answer these mails.\n\n" + threes + "## Mail 24\n\nIt's gone.\n\nBest, C24\n\nAll of it in French.")
	if got != "## Mail 24\n\nIt's gone.\n\nBest, C24" || !strings.HasSuffix(p.common, "\n\nAll of it in French.") || strings.Contains(p.common, "may still be") {
		t.Errorf("the last is %q, and all get\n%s", got, p.common)
	}
	if p, got = last("Answer these mails.\n\n" + threes + "## Mail 24\n\nIt's gone.\n\nBest, C24\n\nP.S. My number is 555-0123."); len(p.ends) != 3 {
		t.Errorf("a P.S.: the last is %q, and its end is asked about as %+v", got, p.ends)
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
