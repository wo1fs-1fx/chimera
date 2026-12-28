package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// pileMails is a request like the one this was made for: rules with numbers, a table, notes on the form, and n mails.
func pileMails(n int) string {
	var b strings.Builder
	b.WriteString("Answer these customer mails by the shop's rules. Give as the result one JSON list, one object per mail:\n" +
		"{\"mail\": 1, \"order\": \"A-000\", \"case\": \"return\", \"refund\": 0.00, \"reply\": \"…\"}\n" +
		"- \"case\": one of \"return\", \"lost\", \"question\"\n- \"refund\": the money that goes back\n\n# The rules\n\n")
	for i := 1; i <= 9; i++ {
		fmt.Fprintf(&b, "%d. **Rule %c.** What the shop does in case %d.\n", i, 'A'+i-1, i)
	}
	b.WriteString("\n# The orders\n\n| Order | Customer | Price |\n|---|---|---|\n")
	for i := 1; i <= n+4; i++ {
		fmt.Fprintf(&b, "| A-%03d | Customer %d | $%d.00 |\n", i, i, 20+i)
	}
	b.WriteString("\n# The mails\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "\n## Mail %d\n\nHello, my order A-%03d isn't what I hoped for.\n\nCustomer %d\n", i, i, i)
	}
	return b.String()
}

// listsSaid is what the lists of a text are, in short.
func listsSaid(s string) string {
	var out []string
	for _, l := range listsIn(s) {
		first, last := l.Items[0], l.Items[len(l.Items)-1]
		out = append(out, fmt.Sprintf("%s %d [%d %q %q] [%d %q %q]", l.Kind, len(l.Items), first.N, first.Name, s[first.From:first.To], last.N, last.Name, s[last.From:last.To]))
	}
	return strings.Join(out, "\n")
}

// lots is a line over and over, with each number in the place of @.
func lots(from, to int, line string) string {
	var b strings.Builder
	for i := from; i <= to; i++ {
		b.WriteString(strings.ReplaceAll(line, "@", fmt.Sprint(i)))
	}
	return b.String()
}

// Every list of a request is found with its things cut out word for word, whatever shows that they're things: numbers in
// many ways, headings, a table's rows, JSON, points, lines, paragraphs.
func TestTheListsOfARequestAreFound(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"96 mails beside rules and orders", pileMails(96), `numbers 9 [1 "1" "1. **Rule A.** What the shop does in case 1."] [9 "9" "9. **Rule I.** What the shop does in case 9."]
rows 100 [1 "A-001" "| A-001 | Customer 1 | $21.00 |"] [100 "A-100" "| A-100 | Customer 100 | $120.00 |"]
numbers 96 [1 "Mail 1" "## Mail 1\n\nHello, my order A-001 isn't what I hoped for.\n\nCustomer 1"] [96 "Mail 96" "## Mail 96\n\nHello, my order A-096 isn't what I hoped for.\n\nCustomer 96"]`},
		{"numbered texts", "Translate each of these into German:\n\n" + lots(1, 40, "@. The cat has @ lives.\n"), `numbers 40 [1 "1" "1. The cat has 1 lives."] [40 "40" "40. The cat has 40 lives."]`},
		{"a line at the end is for all of them", "Answer these.\n\n" + lots(1, 9, "Question @:\nWhat is @?\n\n") + "Answer in French, in a sentence each.", `numbers 9 [1 "Question 1" "Question 1:\nWhat is 1?"] [9 "Question 9" "Question 9:\nWhat is 9?"]`},
		{"marks around the number", lots(1, 8, "=== Text @ ===\nLine a@\nLine b@\n"), `numbers 8 [1 "Text 1" "=== Text 1 ===\nLine a1\nLine b1"] [8 "Text 8" "=== Text 8 ===\nLine a8\nLine b8"]`},
		{"bold ones", lots(1, 8, "**@. Shop @** sells things.\n\n"), `numbers 8 [1 "1" "**1. Shop 1** sells things."] [8 "8" "**8. Shop 8** sells things."]`},
		{"from 17 on, one missing, one there twice", lots(17, 20, "[@] a\n") + lots(22, 25, "[@] b\n") + "[25] c\n", `numbers 9 [1 "17" "[17] a"] [9 "25" "[25] c"]`},
		{"one missing keeps the others' numbers", lots(17, 20, "[@] a\n") + lots(22, 25, "[@] b\n"), `numbers 8 [17 "17" "[17] a"] [25 "25" "[25] b"]`},
		{"a numbered list within each", lots(1, 9, "## Case @\n\n1. one\n2. two\n3. three\n\n"), `numbers 9 [1 "Case 1" "## Case 1\n\n1. one\n2. two\n3. three"] [9 "Case 9" "## Case 9\n\n1. one\n2. two\n3. three"]`},
		{"a list within one of them, and later a number missing", lots(1, 5, "@. text\n") + "1. one\n2. two\n" + lots(6, 7, "@. text\n") + lots(9, 12, "@. more\n"), `numbers 11 [1 "1" "1. text"] [12 "12" "12. more"]`},
		{"a table and lists within one of them", lots(1, 5, "## Mail @\n\nHello @.\n\n") + "## Mail 6\n\nMy orders:\n\n| A | B |\n|---|---|\n" + lots(1, 9, "| r@ | x |\n") + "\n" + lots(1, 9, "@. point\n") + "\n" + lots(7, 12, "## Mail @\n\nHello @.\n\n"), `numbers 12 [1 "Mail 1" "## Mail 1\n\nHello 1."] [12 "Mail 12" "## Mail 12\n\nHello 12."]`},
		{"a heading after the last of them", lots(1, 8, "[@] A.\n\nB.\n\nC.\n\n") + "[9] A.\n\n# The form\n\nIn French.", `numbers 9 [1 "1" "[1] A.\n\nB.\n\nC."] [9 "9" "[9] A."]`},
		{"a heading above after the last section", lots(1, 9, "## Shop N@\n\nA.\n\n### Its door\n\nBlue.\n\n") + "# The form\n\nIn French.", `headings 9 [1 "Shop N1" "## Shop N1\n\nA.\n\n### Its door\n\nBlue."] [9 "Shop N9" "## Shop N9\n\nA.\n\n### Its door\n\nBlue."]`},
		{"texts with a title each", lots(1, 9, "=== Text @ ===\n# Title @\n\nWords @.\n\n"), `numbers 9 [1 "Text 1" "=== Text 1 ===\n# Title 1\n\nWords 1."] [9 "Text 9" "=== Text 9 ===\n# Title 9\n\nWords 9."]`},
		{"nine sections, and forty texts in the last", lots(1, 8, "# Rule R@\n\nKeep to it.\n\n") + "# The texts\n\n" + lots(1, 40, "@. The cat has @ lives.\n"), `numbers 40 [1 "1" "1. The cat has 1 lives."] [40 "40" "40. The cat has 40 lives."]`},
		{"nine orders, and forty texts in the last", lots(1, 8, "@. Keep to rule @.\n") + "9. Here they are:\n" + lots(1, 40, "(@) The cat has @ lives.\n"), `numbers 40 [1 "1" "(1) The cat has 1 lives."] [40 "40" "(40) The cat has 40 lives."]`},
		{"a longer list within one of them", lots(1, 4, "Question @\nWhy?\n") + "Question 5\n" + lots(1, 20, "(@) this\n") + lots(6, 9, "Question @\nWhy?\n"), `numbers 9 [1 "Question 1" "Question 1\nWhy?"] [9 "Question 9" "Question 9\nWhy?"]`},
		{"titles in the shops, above the shops' own", "## How\n\nBriefly.\n\n" + lots(1, 6, "### Shop N@\n\n### Shop M@\n\n# Story S@\n\nLong.\n\n") + lots(1, 9, "(@) a door\n"), `numbers 9 [1 "1" "(1) a door"] [9 "9" "(9) a door"]`},
		{"a list within a list numbered alike, beside one that isn't", "Rules:\n" + lots(1, 9, "(@) rule\n") + "\n" + lots(1, 12, "@. Recipe @\n1. Mix @\n2. Stir @\n3. Bake @\n"), `numbers 9 [1 "1" "(1) rule"] [9 "9" "(9) rule"]`},
		{"two lists one after the other", "Rules:\n" + lots(1, 10, "@. rule\n") + "\nTexts:\n" + lots(1, 12, "@. text\n"), `numbers 10 [1 "1" "1. rule"] [10 "10" "10. rule"]
numbers 12 [1 "1" "1. text"] [12 "12" "12. text"]`},
		{"sections with names", "Write a text for each shop.\n\n" + lots(1, 9, "### The Shop of N@\nIt sells @ things.\n\n"), `headings 9 [1 "The Shop of N1" "### The Shop of N1\nIt sells 1 things."] [9 "The Shop of N9" "### The Shop of N9\nIt sells 9 things."]`},
		{"mails from a mail program", "Answer them.\n\n" + lots(1, 9, "From: c@@example.com\nSubject: Order @\n\nHello,\n\nit broke.\n\nBest, C@\n\n") + "Be friendly.", `labels 9 [1 "c11example.com" "From: c11example.com\nSubject: Order 1\n\nHello,\n\nit broke.\n\nBest, C1"] [9 "c99example.com" "From: c99example.com\nSubject: Order 9\n\nHello,\n\nit broke.\n\nBest, C9"]`},
		{"questions with their answers", "Is each right?\n\n" + lots(1, 9, "**Q:** What is @ and @?\n**A:** @\n"), `labels 9 [1 "What is 1 and 1?" "**Q:** What is 1 and 1?\n**A:** 1"] [9 "What is 9 and 9?" "**Q:** What is 9 and 9?\n**A:** 9"]`},
		{"prices are no numbers of theirs", lots(3, 10, "Price: @\nColour: c@\n\n"), `labels 8 [1 "3" "Price: 3\nColour: c3"] [8 "10" "Price: 10\nColour: c10"]`},
		{"numbers before labels", "Describe them.\n\n" + lots(1, 9, "@. Thing T@\nPrice: p@\nColour: c@\n"), `numbers 9 [1 "1" "1. Thing T1\nPrice: p1\nColour: c1"] [9 "9" "9. Thing T9\nPrice: p9\nColour: c9"]`},
		{"what was said at a meeting", "Write the minutes.\n\n" + lots(1, 4, "Nora: So, @?\nTom: Yes, @.\nNora: When, @?\nAda: Soon, @.\nTom: Good, @.\n"), `lines 20 [1 "Nora: So, 1?" "Nora: So, 1?"] [20 "Tom: Good, 4." "Tom: Good, 4."]`},
		{"reviews, some of a word", "Good or bad?\n\n" + lots(1, 7, "It came on time and does what it should, number @.\n\n") + "Great!\n\nLove it!\n\nReally?", `paragraphs 11 [1 "" "Good or bad?"] [11 "" "Really?"]`},
		{"reviews, one of a word without its point", "Good or bad?\n\n" + lots(1, 18, "It came on time and does what it should, number @.\n\n") + "Lovely", `paragraphs 20 [1 "" "Good or bad?"] [20 "" "Lovely"]`},
		{"words with empty lines between", "In which country is each of these:\n\n" + strings.Join(strings.Fields("Rome Paris Oslo Bern Prague Vienna Lisbon Madrid"), "\n\n"), `paragraphs 8 [1 "" "Rome"] [8 "" "Madrid"]`},
		{"texts in the second of three orders", "1. Keep the names.\n2. These are the texts:\n" + lots(1, 40, "@. The cat has @ lives.\n") + "3. Answer in German.", `numbers 40 [1 "1" "1. The cat has 1 lives."] [40 "40" "40. The cat has 40 lives."]`},
		{"texts in the second of three orders, numbered otherwise", "1) Keep the names.\n2) These are the texts:\n" + lots(1, 40, "@. The cat has @ lives.\n") + "3) Answer in German.", `numbers 40 [1 "1" "1. The cat has 1 lives."] [40 "40" "40. The cat has 40 lives."]`},
		{"a shorter list in the last one", lots(1, 11, "Question @\nWhy?\n") + "Question 12\nWhich of them?\n" + lots(1, 8, "(@) This one, which is said in many more words than the questions are\n"), `numbers 12 [1 "Question 1" "Question 1\nWhy?"] [12 "Question 12" "Question 12\nWhich of them?\n` + strings.ReplaceAll(strings.TrimSpace(lots(1, 8, "(@) This one, which is said in many more words than the questions are\n")), "\n", `\n`) + `"]`},
		{"points", "A line for each product:\n\n" + lots(1, 8, "- Product a@\n  with a note\n") + "\nFriendly, please.", `points 8 [1 "Product a1" "- Product a1\n  with a note"] [8 "Product a8" "- Product a8\n  with a note"]`},
		{"lines", "Give the capital of each of these countries:\n" + strings.Join(strings.Fields("France Spain Italy Peru Chad Cuba Iran Iraq Mali"), "\n"), `lines 9 [1 "France" "France"] [9 "Mali" "Mali"]`},
		{"columns with commas", "Sort each into a kind.\n\nname,price\n" + lots(1, 9, "thing @,@0\n"), `lines 9 [1 "thing 1,10" "thing 1,10"] [9 "thing 9,90" "thing 9,90"]`},
		{"paragraphs", "Say in a word how each of these reviews sounds:\n\n" + lots(1, 9, "The blue one, bought in @.\nI liked it.\n\n"), `paragraphs 9 [1 "" "The blue one, bought in 1.\nI liked it."] [9 "" "The blue one, bought in 9.\nI liked it."]`},
		{"parted by dashes", "Shorten each text.\n\nHere they are:\n---\n" + strings.TrimSuffix(lots(1, 9, "The one with a @.\n\nMore of @.\n---\n"), "---\n"), `paragraphs 9 [1 "" "The one with a 1.\n\nMore of 1."] [9 "" "The one with a 9.\n\nMore of 9."]`},
		{"parted by dashes, with words before and after", "Good or bad? For each review below.\n\n" + strings.TrimSuffix(lots(1, 9, "The one with a @.\n---\n"), "---\n") + "\nIn French, please.", `paragraphs 9 [1 "" "The one with a 1."] [9 "" "The one with a 9."]`},
		{"JSON", "Translate the names:\n```json\n[" + strings.TrimSuffix(lots(1, 9, "{\"id\": @, \"name\": \"n@\"},\n "), ",\n ") + "]\n```\nKeep the ids.", `objects 9 [1 "1" "{\"id\": 1, \"name\": \"n1\"}"] [9 "9" "{\"id\": 9, \"name\": \"n9\"}"]`},
		{"a line of JSON each", "Tag them.\n" + lots(1, 8, "{\"text\": \"t@\"}\n"), `objects 8 [1 "" "{\"text\": \"t1\"}"] [8 "" "{\"text\": \"t8\"}"]`},
		{"data in a block", "Tag them.\n```\n" + lots(1, 8, "@. a line\n") + "```\nThanks.", `numbers 8 [1 "1" "1. a line"] [8 "8" "8. a line"]`},
	} {
		if got := listsSaid(c.text); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
	if l := listsIn("Sort each into a kind.\n\nname,price\n" + lots(1, 9, "thing @,@0\n")); l[0].Head != "name,price" {
		t.Errorf("the columns' names aren't with it: %q", l[0].Head)
	}
	if l := listsIn(lots(3, 10, "Price: @\nColour: c@\n\n")); l[0].Numbered {
		t.Error("prices are taken for the things' numbers")
	}
	if l := listsIn(pileMails(20)); !strings.HasPrefix(l[1].Head, "| Order | Customer | Price |\n|---") {
		t.Errorf("a table's head isn't with it: %q", l[1].Head)
	}
}

// What only looks like a list of equal things isn't one, so that nobody is asked about it.
func TestARequestWithoutAListHasNone(t *testing.T) {
	for name, text := range map[string]string{
		"an order":                          "Build a one-page website for a neighbourhood bakery: a header with its name, a menu with six items and prices, and the opening hours.",
		"seven points":                      "Build it with:\n" + lots(1, 7, "- feature @\n"),
		"a program":                         "Mend this:\n```python\n" + lots(1, 30, "x@ = @\n") + "```",
		"a text with breaks":                "Shorten this.\n\nIt was a bright cold day in April, and the clocks were striking\nthirteen, and a man went up the stairs with his chin on his chest\nin an effort to get out of the wind, which had been blowing since\nthe early morning over the roofs and the empty yards of the town,\nand nobody in the street had seen him come in or would have been\nable to say what he looked like, had anybody asked them about it\nlater on, when it was all over and the doors were shut again, and\nthe lamps were lit.",
		"dates and amounts":                 "On these days we met:\n2026-03-01 at noon, all of us\n12:30 lunch\n3 eggs and 2 cups\n1.4.7 came out\n$12 million went out",
		"the same over again":               "Answer them." + strings.Repeat("\nRule: money goes back within 45 days of delivery.", 20) + "\nMail ALPHA: too big\nMail BRAVO: it leaks",
		"steps numbered like their recipes": "Translate them.\n\n" + lots(1, 12, "@. Recipe @\n1. Mix @\n2. Stir @\n3. Bake @\n\n"),
		"recipes with a step each":          "Translate them.\n\n" + lots(1, 12, "@. Recipe @\n1. Mix it all @\n\n"),
		"recipes with a list of nine in the last one": lots(1, 7, "@. Recipe @\n1. Mix @\n2. Stir @\n3. Bake @\n") + "8. Recipe 8\n" + lots(1, 9, "@. do @\n"),
		"a step in the first, nine in the ninth":      "Translate them.\n\n1. Recipe 1\n1. Mix it all\n" + lots(2, 9, "@. Recipe @\n") + lots(1, 9, "@. do @\n") + lots(10, 12, "@. Recipe @\n"),
		"titles above the shops' own":                 "## How\n\nBriefly.\n\n" + lots(1, 9, "### Shop N@\n\n### Shop M@\n\n# Story S@\n\nLong.\n\n"),
		"nine of nineteen shops in a row":             "Shorten them.\n\n" + lots(1, 9, "### Shop N@\n\n") + lots(1, 5, "# Story S@\n\nLong.\n\n### Shop M@\n\n### Shop O@\n\n"),
		"some mails with a line before the others'":   "Answer them.\n\n" + lots(1, 8, "Priority: high\nFrom: p@x\nSubject: s@\n\nHello,\n\nit broke.\n\nBest, Mia\n\n") + lots(9, 20, "From: p@x\nSubject: s@\n\nHello,\n\nit broke.\n\nBest, Mia\n\n"),
		"mails that nothing parts":                    "Answer them.\n\n" + lots(1, 9, "Hello,\n\nmy order @ came broken, and I'd like a new one.\n\nBest,\nMia M@\n\n"),
		"sections of a paper":                         "Shorten this paper.\n\n" + lots(1, 8, "## Part @\n\nShort.\n\n") + "## Part 9\n\n" + strings.Repeat("Most of it is in here. ", 200),
	} {
		if got := listsSaid(text); got != "" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// The number of things a request asks to be made up, and what isn't one.
func TestANumberOfThingsAskedFor(t *testing.T) {
	for text, want := range map[string]string{
		"Write 24 shops for a night market, each a paragraph.":           "24 shops",
		"I'd like you to come up with thirty quiz questions about space": "thirty quiz questions",
		"Make a dozen little stories for children.":                      "a dozen little stories",
		"Create 16 small Python programs, by these descriptions":         "16 small Python programs",
		"Write a 500-word essay about the 12 labours of Hercules":        "",
		"Make a game with 5 levels and 3 lives":                          "",
		"Write 200 words about cats":                                     "",
		"Invent 18 characters for a role-playing game":                   "18 characters",
		"Write 140 characters about our summer party":                    "",
		"Make a clock that runs for 24 hours":                            "",
		"Draw 12 frames of a walk":                                       "",
		"```\nwrite 20 things\n```":                                      "",
	} {
		if n, said := countAsked(text); said != want || (n > 0) != (want != "") {
			t.Errorf("%q: %d %q, want %q", text, n, said, want)
		}
	}
}

// The real request, where it is (CHIMERA_TEST_PILE_REQUEST names the file): its 96 mails among three other lists.
func TestTheRealRequestsLists(t *testing.T) {
	p := os.Getenv("CHIMERA_TEST_PILE_REQUEST")
	if p == "" {
		t.Skip("CHIMERA_TEST_PILE_REQUEST names no file")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + listsSaid(string(b)))
}

// Whatever a request is made of, every word of it goes to all parts or stands in one thing, and never in two: nothing is
// lost when the lists are cut out. Three thousand requests put together by chance, each line with a word of its own.
func TestNoWordOfARequestGetsLost(t *testing.T) {
	r := rand.New(rand.NewPCG(27, 12))
	makes := []string{"# head @", "## head @", "### Mail % @", "%. thing @", "%) thing @", "Mail %: @", "[%] @", "**%.** @", "- point @", "  - deeper @", "* star @", "| cell @ | b |", "|---|---|",
		"---", "", "", "", "plain @", "Text @ goes on, and", "@ has % legs", "a line @:", "{\"id\": %, \"k\": \"@\"}", "[{\"id\": 1, \"k\": \"@\"},", "```", "```json", "```python", "@,b,c", "    code @", "%", "Übung % – @", "1. @"}
	word := regexp.MustCompile(`w\d+x`)
	cuts := 0
	for range 3000 {
		var b strings.Builder
		k, n := 0, 0
		for range 2 + r.IntN(5) { // a few runs of lines alike, with others between
			kind, alone := makes[r.IntN(len(makes))], makes[r.IntN(len(makes))]
			for i := range r.IntN(16) {
				for _, m := range []string{kind, alone}[:1+r.IntN(5)/4] {
					k++
					if n = i + 1; r.IntN(40) == 0 {
						n += 2
					}
					b.WriteString(strings.NewReplacer("%", fmt.Sprint(n), "@", fmt.Sprintf("w%dx", k)).Replace(m) + "\n")
				}
			}
		}
		goal := b.String()
		lists := listsIn(goal)
		for at, l := range lists {
			for i, it := range l.Items {
				if it.From < 0 || it.To > len(goal) || it.From >= it.To || i > 0 && it.From < l.Items[i-1].To {
					t.Fatalf("thing %d stands at %d to %d in\n%s", i+1, it.From, it.To, goal)
				}
			}
			p, why := newPile("", goal, lists, 0, pileSays{Pile: true, List: string(rune('A' + at)), One: "zebra", Many: "zebras", Form: "text", First: 1 + r.IntN(3)})
			if p == nil {
				t.Fatalf("%s:\n%s", why, goal)
			}
			cuts++
			there, all := map[string]int{}, map[string]int{}
			for _, w := range word.FindAllString(p.common, -1) {
				all[w]++
			}
			under := map[string]bool{} // a heading in a thing, and what's under it, may be meant for those after it as well
			for _, th := range p.things {
				after := false
				for _, line := range strings.Split(th.text, "\n")[1:] {
					after = after || strings.HasPrefix(line, "#")
					for _, w := range word.FindAllString(line, -1) {
						under[w] = after
					}
				}
				for _, w := range word.FindAllString(th.text, -1) {
					there[w]++
				}
			}
			for _, w := range word.FindAllString(goal, -1) {
				if there[w]+all[w] != 1 && (there[w] != 1 || all[w] != 1 || !under[w]) {
					t.Fatalf("%s is in %d things, and %d times in what every part gets; list %d, %s, of\n%s\nevery part gets\n%s", w, there[w], all[w], at+1, l.Kind, goal, p.common)
				}
			}
			for _, part := range p.cut(1 + r.IntN(6)) {
				p.read(goal, part, r.IntN(2) == 0) // whatever comes back, it's read
			}
		}
	}
	if cuts < 1000 {
		t.Errorf("only %d lists were cut out, so this shows little", cuts)
	}
}

// A list is cut right or isn't found at all, whatever its things hold: lists of their own, numbered alike or not, tables,
// titles, several paragraphs. Six thousand requests put together by chance, whose things are known; in one of a thousand
// chance makes something nobody could tell, like nine shops of which only the first says anything, a list of eleven. Of
// the last thing, where nothing shows its end, what isn't in it is noted as what may belong to it.
func TestAListIsCutRightOrNotAtAll(t *testing.T) {
	r := rand.New(rand.NewPCG(12, 27))
	heads := []string{"From: w\nSubject: w", "Q: w", "@. Thing w", "@) w", "[@] w", "Mail @: w", "## Mail @", "## @. Shop w", "**Text @**", "=== Text @ ===", "#@ w", "Question @", "- @. w", "### Shop w"}
	inner := []string{"@. step w", "@) step w", "- point w", "  @. step w", "(@) w", "| w | @ |", "@ w", "* w", "Mail @: w", "# w", "**@.** w"}
	made := 0
	word := func() string { made++; return fmt.Sprintf("w%dx", made) }
	fill := func(s string, n int) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "@", fmt.Sprint(n)), "w", word())
	}
	right, none, noted := 0, 0, 0
	var wrong []string
	for range 6000 {
		var b strings.Builder
		b.WriteString("Do this for each of them, please.\n\n")
		head, in := heads[r.IntN(len(heads))], inner[r.IntN(len(inner))]
		if head == "### Shop w" && in == "# w" {
			continue // sections with names under titles above them: nobody could tell
		}
		if r.IntN(3) == 0 { // rules before them
			kind := inner[r.IntN(len(inner))]
			for k := range 1 + r.IntN(12) {
				b.WriteString(fill(kind, k+1) + "\n")
			}
			b.WriteString("\nHere they are:\n\n")
		}
		n, gap, often, parts := 8+r.IntN(20), r.IntN(3) > 0, r.IntN(4), r.IntN(3)
		var from, to []int
		long := map[int]bool{} // how many paragraphs the things before the last have
		for k := range n {
			from = append(from, b.Len())
			b.WriteString(fill(head, k+1))
			has, more := 1, r.IntN(parts+1)
			if k == n-1 && r.IntN(5) == 0 {
				more += 3 // the last one is the longest
			}
			for range more {
				if gap {
					b.WriteString("\n")
					has++
				}
				b.WriteString("\nSome more, " + word())
			}
			if r.IntN(4) < often {
				if in == "# w" { // a title, and what's under it
					b.WriteString("\n" + fill(in, 1) + "\n\nSo it is, " + word())
					has++
				} else {
					for j := range 1 + r.IntN(11) {
						b.WriteString("\n" + fill(in, j+1))
					}
				}
			}
			if to = append(to, b.Len()); k < n-1 {
				long[has] = true
			}
			b.WriteString("\n")
			if gap {
				b.WriteString("\n")
			}
		}
		if gap && r.IntN(2) == 0 {
			b.WriteString("Answer in French, please.")
		}
		goal := b.String()
		var after []textList
		for _, l := range listsIn(goal) {
			if l.to() > from[0] { // the others are the rules
				after = append(after, l)
			}
		}
		if len(after) == 0 {
			none++
			continue
		}
		if !slices.ContainsFunc(after, func(l textList) bool {
			if len(l.Items) != n {
				return false
			}
			for k, it := range l.Items[:n-1] {
				if it.From != from[k] || it.To != to[k] {
					return false
				}
			}
			end := l.Items[n-1]
			if end.To < to[n-1] && end.More > 0 {
				noted++
			}
			return end.From == from[n-1] && (end.To >= to[n-1] || end.More >= to[n-1] || len(long) == 1 || in == "# w")
		}) {
			wrong = append(wrong, fmt.Sprintf("%q with %q within:\n%s\n%s", head, in, goal, listsSaid(goal)))
			continue
		}
		right++
	}
	if len(wrong) > 6 {
		t.Errorf("%d are cut wrong, like\n%s", len(wrong), strings.Join(wrong[:3], "\n\n"))
	}
	if right < 5700 || noted < 100 {
		t.Errorf("%d are right, %d have none, %d are wrong, and in %d the last one's end was noted", right, none, len(wrong), noted)
	}
}
