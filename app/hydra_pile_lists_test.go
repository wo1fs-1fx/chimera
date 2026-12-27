package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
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
		{"two lists one after the other", "Rules:\n" + lots(1, 10, "@. rule\n") + "\nTexts:\n" + lots(1, 12, "@. text\n"), `numbers 10 [1 "1" "1. rule"] [10 "10" "10. rule"]
numbers 12 [1 "1" "1. text"] [12 "12" "12. text"]`},
		{"sections with names", "Write a text for each shop.\n\n" + lots(1, 9, "### The Shop of N@\nIt sells @ things.\n\n"), `headings 9 [1 "The Shop of N1" "### The Shop of N1\nIt sells 1 things."] [9 "The Shop of N9" "### The Shop of N9\nIt sells 9 things."]`},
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
	if l := listsIn(pileMails(20)); !strings.HasPrefix(l[1].Head, "| Order | Customer | Price |\n|---") {
		t.Errorf("a table's head isn't with it: %q", l[1].Head)
	}
}

// What only looks like a list of equal things isn't one, so that nobody is asked about it.
func TestARequestWithoutAListHasNone(t *testing.T) {
	for name, text := range map[string]string{
		"an order":            "Build a one-page website for a neighbourhood bakery: a header with its name, a menu with six items and prices, and the opening hours.",
		"seven points":        "Build it with:\n" + lots(1, 7, "- feature @\n"),
		"a program":           "Mend this:\n```python\n" + lots(1, 30, "x@ = @\n") + "```",
		"a text with breaks":  "Shorten this.\n\nIt was a bright cold day in April, and the clocks were striking\nthirteen, and a man went up the stairs with his chin on his chest\nin an effort to get out of the wind, which had been blowing since\nthe early morning over the roofs and the empty yards of the town,\nand nobody in the street had seen him come in or would have been\nable to say what he looked like, had anybody asked them about it\nlater on, when it was all over and the doors were shut again, and\nthe lamps were lit.",
		"dates and amounts":   "On these days we met:\n2026-03-01 at noon, all of us\n12:30 lunch\n3 eggs and 2 cups\n1.4.7 came out\n$12 million went out",
		"the same over again": "Answer them." + strings.Repeat("\nRule: money goes back within 45 days of delivery.", 20) + "\nMail ALPHA: too big\nMail BRAVO: it leaks",
		"sections of a paper": "Shorten this paper.\n\n" + lots(1, 8, "## Part @\n\nShort.\n\n") + "## Part 9\n\n" + strings.Repeat("Most of it is in here. ", 200),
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
			p, why := newPile(goal, lists, 0, pileSays{Pile: true, List: string(rune('A' + at)), One: "zebra", Many: "zebras", Form: "text", First: 1 + r.IntN(3)})
			if p == nil {
				t.Fatalf("%s:\n%s", why, goal)
			}
			cuts++
			there := map[string]int{}
			for _, w := range word.FindAllString(p.common, -1) {
				there[w]++
			}
			for _, th := range p.things {
				for _, w := range word.FindAllString(th.text, -1) {
					there[w]++
				}
			}
			for _, w := range word.FindAllString(goal, -1) {
				if there[w] != 1 {
					t.Fatalf("%s is there %d times; list %d, %s, of\n%s\nevery part gets\n%s", w, there[w], at+1, l.Kind, goal, p.common)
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
