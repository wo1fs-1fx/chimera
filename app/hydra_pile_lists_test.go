package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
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
		{"rooms with a note, and those of another house", lots(1, 8, "Room @ (north): a bed\n") + "\nAnd in the other house:\n" + lots(1, 12, "Room @: two beds\n"), `numbers 8 [1 "Room 1" "Room 1 (north): a bed"] [8 "Room 8" "Room 8 (north): a bed"]
numbers 12 [1 "Room 1" "Room 1: two beds"] [12 "Room 12" "Room 12: two beds"]`},
		{"rooms of two houses, made alike", lots(1, 8, "Room @: a bed\n") + "\nAnd in the other house:\n" + lots(1, 12, "Room @: two beds\n"), `numbers 8 [1 "Room 1" "Room 1: a bed"] [8 "Room 8" "Room 8: a bed"]
numbers 12 [1 "Room 1" "Room 1: two beds"] [12 "Room 12" "Room 12: two beds"]`},
		{"only the first has a note", "Write it like this:\nMail 1 (Mia): yes\n\nMail 1 (late): a\n" + lots(2, 12, "Mail @: a\n"), `numbers 12 [1 "Mail 1" "Mail 1 (late): a"] [12 "Mail 12" "Mail 12: a"]`},
		{"only the last has none", lots(1, 11, "Mail @ (Mia): a\n") + "Mail 12: a\n\nIn French, please.", `numbers 12 [1 "Mail 1" "Mail 1 (Mia): a"] [12 "Mail 12" "Mail 12: a"]`},
		{"the last two have a note, and the first", "Mail 1 (late): a\n" + lots(2, 9, "Mail @: a\n") + "Mail 10 (again): a\nMail 11 (again): a\n", `numbers 11 [1 "Mail 1" "Mail 1 (late): a"] [11 "Mail 11" "Mail 11 (again): a"]`},
		{"one is named in the middle of another", lots(1, 5, "Mail @ (Mia):\na\nMail 6: is what I mean\n\n") + lots(7, 12, "Mail @ (Mia):\nb\n\n"), `numbers 11 [1 "Mail 1" "Mail 1 (Mia):\na\nMail 6: is what I mean"] [12 "Mail 12" "Mail 12 (Mia):\nb"]`},
		{"one with a note holds days, and the sixth has none", lots(1, 5, "Mail @ (Mia):\nDay 5: a\nDay 6: b\nDay 7: c\n") + "Mail 6: d\n" + lots(7, 9, "Mail @ (Mia): e\n"), `numbers 9 [1 "Mail 1" "Mail 1 (Mia):\nDay 5: a\nDay 6: b\nDay 7: c"] [9 "Mail 9" "Mail 9 (Mia): e"]`},
		{"which is the sixth nobody can tell", lots(1, 5, "Mail @ (Mia):\nMail 5: a\nMail 6: b\n") + lots(7, 12, "Mail @ (Mia): e\n"), ""},
		{"nor here", lots(1, 5, "Mail @ (Mia):\nMail 6: a\nMail 7: b\n") + lots(7, 12, "Mail @ (Mia): e\n"), ""},
		{"a quote of another one begins a paragraph", lots(1, 6, "Mail @ (Mia):\nhi\n\n") + "Mail 7 (Mia):\nhi\n\nMail 3, as I said: no\n\n" + lots(8, 12, "Mail @ (Mia):\nhi\n\n"), ""},
		{"a sentence about the next", lots(1, 11, "Mail @ (Mia):\na\n\n") + "Mail 12 is done already.", `numbers 11 [1 "Mail 1" "Mail 1 (Mia):\na"] [11 "Mail 11" "Mail 11 (Mia):\na"]`},
		{"one is missing, and the one before it has its number", lots(1, 5, "Mail @: a\n\n") + "We met 6 times: at noon.\n\n" + lots(7, 12, "Mail @: b\n\n"), `numbers 11 [1 "Mail 1" "Mail 1: a"] [12 "Mail 12" "Mail 12: b"]`},
		{"one without its space below some steps", lots(1, 2, "@. a\n(1) x\n(2) y\n\n") + "3.b\n\n" + lots(4, 9, "@. c\n(1) x\n\n"), `numbers 9 [1 "1" "1. a\n(1) x\n(2) y"] [9 "9" "9. c\n(1) x"]`},
		{"mails of their own in each e-mail, and one is missing", lots(1, 2, "E-Mail @: x\nMail 1: a\nMail 2: b\nMail 3: c\n") + lots(4, 9, "E-Mail @: x\n"), ""},
		{"numbers that stand in a column", lots(1, 9, " @. a\n") + lots(10, 12, "@. a\n"), `numbers 12 [1 "1" " 1. a"] [12 "12" "12. a"]`},
		{"rules, and recipes with a step of that number", "Rules:\n" + lots(1, 7, "(@) rule\n") + "\n" + lots(1, 12, "@. Recipe @\n1. Mix @\n2. Stir @\n3. Bake @\n"), ""},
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
	makes := []string{"# head @", "## head @", "### Mail % @", "%. thing @", "%) thing @", "Mail %: @", "Mail % (Mia): @", "Mail % (@)", "[%] @", "**%.** @", "- point @", "  - deeper @", "* star @", "| cell @ | b |", "|---|---|",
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
	heads := []string{"From: w\nSubject: w", "Q: w", "@. Thing w", "@) w", "[@] w", "Mail @: w", "## Mail @", "## @. Shop w", "**Text @**", "=== Text @ ===", "#@ w", "Question @", "- @. w", "### Shop w",
		"Mail @ (w): w", "**Mail @ (w):** w", "Mail @ (w)", "Mail @ (w): w|Mail @: w", "Mail @: w|Mail @ (w): w"} // behind a |: how some of them are made
	inner := []string{"@. step w", "@) step w", "- point w", "  @. step w", "(@) w", "| w | @ |", "@ w", "* w", "Mail @: w", "# w", "**@.** w", "Day @ (w): w"}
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
		if strings.Contains(head, "|") && in == "Mail @: w" {
			continue // nor here which of them are made otherwise, and which are lines in one
		}
		if r.IntN(3) == 0 { // rules before them
			kind := inner[r.IntN(len(inner))]
			if strings.Contains(head, "|") && kind == "Mail @: w" {
				kind = "Rule @: w"
			}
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
			its, other, _ := strings.Cut(head, "|")
			if other != "" && r.IntN(4) == 0 {
				its = other
			}
			b.WriteString(fill(its, k+1))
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

// People, towns and what went wrong, for lists whose things are known.
var (
	somePeople  = strings.Split("Anna Keller,Ben Lund,Carla Moss,David Reed,Eva Hill,Finn Park,Greta Hahn,Hannes Wolf,Ida Berg,Jon Lake,Kim Wood,Leo Brandt,Mia Stone,Noah Finch", ",")
	someTowns   = strings.Fields("Bonn Graz Bern Ulm Linz Kiel Porto Ghent Turku Split Lyon Tartu Oslo Rome")
	someTrouble = strings.Split("the kettle leaks since day one;my parcel has not arrived;the lid does not fit;you charged me twice;the mug came broken;I want to change my address;the manual is only in Dutch;the blue one turned out to be green;I sent it back and got no money;the handle came off;I never ordered this;it smells of plastic;the box was empty;the lamp hums all night", ";")
)

// ofEach is a thing for each of them: in what's written N is a person's name, C a town and T what went wrong, @ its number and QQ one that jumps.
func ofEach(sep, make string) string {
	var all []string
	for i, who := range somePeople {
		all = append(all, strings.NewReplacer("@", fmt.Sprint(i+1), "QQ", fmt.Sprint(4711+2*i), "NN", who, "CC", someTowns[i], "TT", someTrouble[i], "UU", upperFirst(someTrouble[i])).Replace(make))
	}
	return strings.Join(all, sep)
}

// hydraPile is what Hydra makes of a message when its model says yes to a list, "A", and calls its things so, "dish/dishes". It sees whether
// the first one is still the order. first and more are what else it says to its two questions. nil: one computer does all of it, and why.
func hydraPile(goal, list, called, first, more string) (*pile, string) {
	goal = rowsOnLines(goal)
	lists := longestLists(listsIn(goal))
	if len(lists) == 0 {
		return nil, "no list"
	}
	one, many, ok := strings.Cut(called, "/")
	if !ok {
		many = one + "s"
	}
	if at, _ := (pileSays{List: list}).which(len(lists)); at >= 0 && !strings.Contains(first, `"first"`) && isTheOrder.MatchString(goal[lists[at].from():lists[at].Items[0].To]) {
		first += `, "first": 2`
	}
	return alikeOf(taskReq{Goal: goal}, lists, false, func(q submitReq) (string, error) {
		if len(q.Messages) == 2 {
			return fmt.Sprintf(`{"pile": true, "list": %q, "one": %q, "many": %q, "form": "text", "words": 120%s}`, list, one, many, first), nil
		}
		return `{"checks": [], "needs": "nothing"` + more + `}`, nil
	})
}

// isTheOrder is how the messages here say what's to be done.
var isTheOrder = regexp.MustCompile(`^(?:Write|Answer|Reply|Shorten|Do|Describe|Translate)\b.*\b(?:each|every|these)\b`)

// eachHasItsOwn says what's wrong with a pile of all fourteen: a thing without its own words, or with somebody else's.
func eachHasItsOwn(p *pile, own []string) string {
	if len(p.things) != len(own) {
		return fmt.Sprintf("it's %d things, from %q to %q, and it says %q", len(p.things), p.things[0].text, p.things[len(p.things)-1].text, p.took)
	}
	for i, th := range p.things {
		for k, w := range own {
			if has := strings.Contains(th.text, w); has != (i == k) {
				return fmt.Sprintf("the %d. has %q: %v, in %q", i+1, w, has, th.text)
			}
		}
	}
	return ""
}

// A name, a title or a text above the word or the number by which the things of a list are known is the beginning of the thing, and not
// the end of the one before: "Tent" above "Price: 10", "Jazz night" above "March 3, 7 pm". Fourteen colleagues each got the welcome
// text for the next one's job, and the run said that all were done (Dec 29 2026). Such a list is cut right, or one computer does it.
// What stands right below an order, with no empty line anywhere, stays the list it was.
func TestNoThingHasTheNextOnesName(t *testing.T) {
	const order = "Write about 120 words for each of these.\n\n"
	half := strings.NewReplacer("Place 2 (of 31)", "Place 2: of 31", "Place 4 (of 31)", "Place 4: of 31", "Place 6 (of 31)", "Place 6: of 31", "Place 8 (of 31)", "Place 8: of 31", "Place 10 (of 31)", "Place 10: of 31", "Place 12 (of 31)", "Place 12: of 31", "Place 14 (of 31)", "Place 14: of 31")
	anyRoom := strings.NewReplacer("Room 1 ", "Room 12 ", "Room 2 ", "Room 7 ", "Room 5 ", "Room 21 ", "Room 9 ", "Room 3 ", "Room 11 ", "Room 3 ")
	for name, c := range map[string]struct {
		goal string
		own  []string
		pile bool // else one computer does it
	}{
		"people with their job below":            {order + ofEach("\n\n", "NN\nRole: r@\nCity: CC"), somePeople, true},
		"right below the order":                  {"Write a text for each of these:\n" + ofEach("\n\n", "NN\nRole: r@\nCity: CC"), somePeople, true},
		"and a wish at the end":                  {order + ofEach("\n\n", "NN\nRole: r@\nCity: CC") + "\n\nKeep it friendly.", somePeople, true},
		"with no empty line":                     {order + ofEach("\n", "NN\nRole: r@\nCity: CC"), somePeople, false},
		"with one below each name":               {order + ofEach("\n\n", "NN\n\nRole: r@\nCity: CC"), somePeople, false},
		"and a wish below those":                 {order + ofEach("\n\n", "NN\n\nRole: r@\nCity: CC") + "\n\nKeep it friendly.", somePeople, false},
		"tickets with their code above":          {order + ofEach("\n\n", "SUP-QQ\nName: NN\nProblem: TT"), somePeople, true},
		"mails as a page shows them":             {order + ofEach("\n\n", "NN <n@@example.com>\nMon, Mar @, 2026 at 9:10 AM\nTo: support@example.com\n\nHi there,\n\nTT.\n\nThanks"), somePeople, false},
		"mails with a customer's number":         {order + ofEach("\n\n", "Hello,\nTT.\nKind regards\nNN\nCustomer number: QQ"), somePeople, true},
		"mails with their order's":               {order + ofEach("\n\n", "Hello,\nTT.\nThanks, NN\nOrder QQ"), somePeople, true},
		"reviews with their stars below":         {order + ofEach("\n\n", "UU, and NN is angry.\nStars: @"), somePeople, true},
		"and a wish that may be one more":        {order + ofEach("\n\n", "UU, and NN is angry.\nStars: @") + "\n\nBe friendly, please.", somePeople, false},
		"evenings with their day below":          {order + ofEach("\n\n", "CC night\nMarch @, 7 pm\nTown hall"), someTowns, true},
		"the same in German":                     {order + ofEach("\n\n", "Abend in CC\n@. März, 19 Uhr\nRathaus"), someTowns, true},
		"quotes and who said it":                 {order + ofEach("\n", "UU.\n- NN"), somePeople, false},
		"towns with points below them":           {order + ofEach("\n", "CC\n- the harbor\n- the hall of NN"), someTowns, false},
		"points with their fields":               {order + ofEach("\n", "- NN\n  Role: r@\n  City: CC"), somePeople, true},
		"points with fields, not indented":       {order + ofEach("\n", "- NN\nRole: r@\nCity: CC"), somePeople, true},
		"titles that are underlined":             {order + ofEach("\n\n", "CC\n-----\nUU, and that's all there is to it."), someTowns, false},
		"the order at the end":                   {ofEach("\n\n", "NN\nRole: r@\nCity: CC") + "\n\nWrite a text for each of these.", somePeople, false},
		"numbers right below an order":           {"Shorten each of these.\n" + ofEach("\n", "@. UU, says NN.\n\nI've written twice."), somePeople, true},
		"and the last one is the shortest":       {"Shorten each of these.\n" + strings.Replace(ofEach("\n", "@. UU, says NN,\nand that's all."), "Noah Finch,\nand that's all.", "Noah Finch.", 1), somePeople, true},
		"mails with their number":                {"Answer each of these mails.\n" + ofEach("\n", "Mail @\nHello,\n\nTT.\n\nBest, NN"), somePeople, true},
		"mails with a head":                      {"Answer each of these mails.\n" + ofEach("\n", "From: NN\nSubject: Order QQ\n\nHello,\n\nTT."), somePeople, true},
		"orders, and what's wrong below":         {"Answer each.\n" + ofEach("\n", "Order QQ\nUU.\n\nBest, NN"), somePeople, true},
		"questions with their answers":           {"Is each of these right?\n" + ofEach("\n", "Q: Who lives in CC?\nA: NN"), somePeople, true},
		"texts parted by dashes, a title above":  {order + ofEach("\n-----\n", "CC\nUU."), someTowns, true},
		"names parted by dashes below them":      {order + ofEach("\n---\n\n", "NN"), somePeople, true},
		"dashes, and other ones within":          {order + strings.Replace(ofEach("\n\n---\n\n", "UU.\n\nNN"), "Eva Hill", "Eva Hill\n\n--------\nAcme Export", 1), somePeople, true},
		"titles that are underlined, and a wish": {order + ofEach("\n\n", "CC\n-----\nUU, and that's all there is to it.") + "\n\nKeep it short.", someTowns, false},
		"titles underlined, no empty line":       {order + ofEach("\n", "CC\n-----\nUU, and that's all."), someTowns, false},
		"longer entries with a name above":       {order + ofEach("\n\n", "NN\nRole: r\nCity: c\nAge: 1\nPhone: 2\nRoom: 3\nFloor: 4\nDesk: 5"), somePeople, false},
		// A number with a note behind it, or with a hyphen in its word, begins a thing only where nothing stands right above each: until 1.6.4 that was no
		// number at all, and then everybody had the next one's name.
		"rooms between fields, in order": {order + ofEach("\n\n", "Guest: NN\nRoom @ (sea view)\nNote: TT") + "\n\nKeep it friendly.", somePeople, true}, "in points that end in any way, and a wish": {order + strings.NewReplacer("Ben Lund\n", "Ben Lund!\n", "David Reed\n", "David Reed?\n", "Ida Berg\n", "Ida Berg:\n").Replace(ofEach("\n", "- NN\n  Place @ (of 31)\n  UU")) + "\nKeep it friendly.", somePeople, true},
		"numbers and names, the last the shortest": {"Shorten each of these\n" + strings.Replace(ofEach("\n", "@ (NN):\nUU\nThanks"), "The lamp hums all night\nThanks", "The lamp hums all night", 1), somePeople, true},
		"places with a note":                       {order + ofEach("\n\n", "NN\nPlace @ (of 31)\nUU."), somePeople, true},
		"places, half of them with a note":         {order + half.Replace(ofEach("\n\n", "NN\nPlace @ (of 31)\nUU.")) + "\n\nKeep it friendly.", somePeople, true},
		"places with a note, and a wish":           {order + ofEach("\n\n", "NN\nPlace @ (of 31)\nUU.") + "\n\nKeep it friendly.", somePeople, true},
		"below headings, and a wish":               {order + ofEach("\n\n", "### NN\nPlace @ (of 31)\nUU.") + "\n\nKeep it friendly.", somePeople, true},
		"below headings with an empty line":        {order + ofEach("\n\n", "### NN\n\nPlace @ (of 31)\nUU.") + "\n\nKeep it friendly.", somePeople, true},
		"below names in bold, and a wish":          {order + ofEach("\n\n", "**NN**\n**Room @ (sea view)**\nUU.") + "\n\nKeep it friendly.", somePeople, true},
		"in points, and a wish":                    {order + ofEach("\n\n", "- NN\n  Place @ (of 31)\n  UU.") + "\n\nKeep it friendly.", somePeople, true},
		"weeks with their day, and a wish":         {order + ofEach("\n\n", "CC\nWeek @ (Jan 5)\nUU.") + "\n\nKeep it friendly.", someTowns, true},
		"a word with a hyphen, and a wish":         {order + ofEach("\n\n", "NN\nE-bike @: blue\nUU.") + "\n\nKeep it friendly.", somePeople, true},
		"nothing but a number with a note":         {order + ofEach("\n\n", "NN\n@ (of 31)\nUU.") + "\n\nKeep it friendly.", somePeople, true},
		"places with no empty line":                {order + ofEach("\n", "NN\nPlace @ (of 31)\nUU.") + "\nKeep it friendly.", somePeople, false},
		"pictures with their text above":           {order + ofEach("\n", "UU, says NN.\nFigure @ (colour)") + "\nKeep it friendly.", somePeople, false},
		"rooms in no order, and some twice":        {order + anyRoom.Replace(ofEach("\n\n", "NN\nRoom @ (sea view)\nUU.")) + "\n\nKeep it friendly.", somePeople, true},
		"such rooms in points":                     {order + anyRoom.Replace(ofEach("\n", "- NN\n  Room @ (sea view)\n  UU.")), somePeople, true},
		"such rooms between fields":                {order + anyRoom.Replace(ofEach("\n\n", "Guest: NN\nRoom @ (sea view)\nNote: TT")), somePeople, true},
		"clauses with a title":                     {order + ofEach("\n\n", "Clause @ (CC)\nUU."), someTowns, true},
		"mails with a name, below some":            {"I've got some mails.\n" + ofEach("\n", "Mail @ (NN):\nHello,\n\nTT.\n\nBest"), somePeople, true},
		"such mails with no empty line":            {"Please help me with these\n" + ofEach("\n", "Mail @ (NN):\nHello,\nTT.\nBest from CC"), somePeople, true},
		"such mails below what they are":           {"Mails of this week\n" + ofEach("\n", "Mail @ (NN):\nHello,\nTT.\nBest from CC"), somePeople, true},
		"the days of two months with a note":       {"Name each of these days.\n\n" + strings.NewReplacer("March 10 ", "April 1 ", "March 11 ", "April 2 ", "March 12 ", "April 3 ", "March 13 ", "April 4 ", "March 14 ", "April 5 ").Replace(ofEach("\n", "March @ (Mon): NN came.")), somePeople, true},
		// Nothing says that the line above the first is an order, and still it's right.
		"numbers below some words":       {"My notes of today.\n" + ofEach("\n", "@. UU, says NN.\n\nI've written twice."), somePeople, true},
		"numbered mails below some":      {"I've got some mails.\n" + ofEach("\n", "Mail @\nHello,\n\nTT.\n\nBest from NN."), somePeople, true},
		"numbered questions below some":  {"Hello there.\n\nMy questions\n" + ofEach("\n", "Question @\nWhere is CC\nWho is NN"), somePeople, true},
		"questions, and who asked them":  {"Hello there.\n\nMy questions\n\n" + ofEach("\n\n", "Question @\nWhere is CC?\n\nBy NN"), somePeople, true},
		"a list in each of the mails":    {order + ofEach("\n", "@. Hello, it's NN.\nMy order:\n1) cup\n2) pan"), somePeople, true},
		"numbers in headings below some": {"My orders, all of this week.\n" + ofEach("\n", "## Order QQ\nUU.\n\nBest from NN."), somePeople, true},
		"mails below some":               {"Here are my mails.\n" + ofEach("\n", "From: NN\nSubject: Order QQ\n\nHello,\n\nTT.\n\nBest,\nC@"), somePeople, true},
		"mails below a heading":          {"# My mails\n" + ofEach("\n", "From: NN\nSubject: Order QQ\n\nHello,\n\nTT.\n\nBest from C@"), somePeople, true},
		"mails in a block":               {order + "```\n" + ofEach("\n", "From: NN\nSubject: Order QQ\n\nHello,\n\nTT.\n\nBest from C@") + "\n```", somePeople, true},
	} {
		after := ""
		if strings.HasSuffix(c.goal, "Keep it friendly.") {
			after = `, "after": "Keep it friendly."`
		}
		p, why := hydraPile(c.goal, "A", "thing", after, "")
		if (p != nil) != c.pile {
			t.Errorf("%s: a pile: %v, %s\n%s", name, p != nil, why, listsSaid(c.goal))
			continue
		}
		if p == nil {
			continue
		}
		if wrong := eachHasItsOwn(p, c.own); wrong != "" {
			t.Errorf("%s: %s", name, wrong)
		}
	}
}

// One of them is headed a little otherwise, as it happens by hand, or has no name, or a number is missing before it: it's a thing like the others,
// wherever it stands. Else it would be a piece of the one above it, or of what's to be done when it's the first. Nobody would answer it, the
// run would say that all are done, and whoever answers the one above would read its words (Jan 1 2027).
func TestAThingHeadedOtherwise(t *testing.T) {
	layouts := map[string][2]string{"a line each": {"HEAD TT, what now?", "\n"}, "with empty lines between": {"HEAD\nHello,\nTT, what now?\nBest from CC", "\n\n"},
		"with empty lines within": {"HEAD\nHello, TT.\n\nWhat now?\n\nBest from CC", "\n\n"}, "with none": {"HEAD\nHello,\nTT, what now?", "\n"}}
	for name, l := range layouts {
		for _, usual := range []string{"Email @ (NN):", "Email @:"} {
			for _, head := range []string{"Email @, NN:", "Email @ from NN:", "Email @ (NN) (urgent):", "Email @ (NN), Dec 30:", "Email @(NN):", "Email @ (NN:", "Email @ (NN).", "Email @; NN:", "Mail @, NN:", "Email @ - NN:", "Email @:", "Email @ (NN):", "Email #@ (NN):", "**Email @ (NN):**"} {
				for _, odd := range []int{1, 2, 7, 14} {
					all := strings.Split(ofEach("|", strings.Replace(l[0], "HEAD", usual, 1)), "|")
					all[odd-1] = strings.Split(ofEach("|", strings.Replace(l[0], "HEAD", head, 1)), "|")[odd-1]
					goal := "Please answer each of these emails for my shop, friendly and short. Sign as Mia.\n\n" + strings.Join(all, l[1])
					if p, why := hydraPile(goal, "A", "email", "", ""); p == nil {
						t.Errorf("%s, %q and number %d as %q: %s", name, usual, odd, head, why)
					} else if wrong := eachHasItsOwn(p, someTrouble); wrong != "" {
						t.Errorf("%s, %q and number %d as %q: %s", name, usual, odd, head, wrong)
					}
				}
			}
		}
	}
	// The same where they have nothing but numbers, and where the last is called otherwise: as a mail among e-mails.
	for name, x := range map[string][3]string{"the first has no name": {"@ (NN): ", "@: ", "1"}, "the last has no name": {"@ (NN): ", "@: ", "14"}, "the last is a mail": {"E-Mail @ (NN): ", "Mail @ (NN): ", "14"}, "the first is one": {"Email @ (NN): ", "Mail @ (NN): ", "1"}} {
		for _, l := range []string{"TT, what now?|\n", "\nHello,\nTT, what now?|\n\n"} {
			text, sep, _ := strings.Cut(l, "|")
			all, odd := strings.Split(ofEach("|", x[0]+text), "|"), strings.Split(ofEach("|", x[1]+text), "|")
			k, _ := strconv.Atoi(x[2])
			all[k-1] = odd[k-1]
			if p, why := hydraPile("Answer each of these.\n\n"+strings.Join(all, sep), "A", "mail", "", ""); p == nil {
				t.Errorf("%s: %s", name, why)
			} else if wrong := eachHasItsOwn(p, someTrouble); wrong != "" {
				t.Errorf("%s, parted by %q: %s", name, sep, wrong)
			}
		}
	}
	// What else may be odd: numbers that are missing right before it, also at either end, one that's there twice, and tickets in no order.
	for name, x := range map[string]struct{ usual, other, numbers string }{
		"behind missing numbers":    {"Mail @ (NN):", "Mail @:", "3 4 7* 8 9 12 13 14 15* 18 19 20 21 24*"},
		"the first, and then a gap": {"Mail @ (NN):", "Mail @, NN:", "1* 3 4 5 6 7 8 9 10 11 12 13 14 15"},
		"there twice":               {"Mail @ (NN):", "Mail @:", "1 2 3 4 5 5* 6 7 8 9 10 11 12 13"},
		"the last there twice":      {"Mail @ (NN):", "Mail @:", "1 2 3 4 5 6 7 8 9 10 11 12 13 13*"},
		"in no order":               {"Ticket @ (NN):", "Ticket @:", "4711 4702 4725* 4719 4730 4701 4744 4750 4703* 4760 4704 4718 4721 4705"},
	} {
		for layout, l := range layouts {
			var all []string
			for i, n := range strings.Fields(x.numbers) {
				head := x.usual
				if strings.HasSuffix(n, "*") {
					head = x.other
				}
				all = append(all, strings.Split(ofEach("|", strings.ReplaceAll(strings.Replace(l[0], "HEAD", head, 1), "@", strings.Trim(n, "*"))), "|")[i])
			}
			if p, why := hydraPile("Please answer each of these for my shop.\n\n"+strings.Join(all, l[1]), "A", "mail", "", ""); p == nil {
				t.Errorf("%s, %s: %s", name, layout, why)
			} else if wrong := eachHasItsOwn(p, someTrouble); wrong != "" {
				t.Errorf("%s, %s: %s", name, layout, wrong)
			}
		}
	}
	// One whose header nobody can tell from its words isn't swallowed: then the empty lines part them, as before.
	all := strings.Split(ofEach("|", "Mail @ (NN):\nHello, TT."), "|")
	for name, head := range map[string]string{"a name alone": "Eva Hill:", "the name first": "Eva Hill (Mail 5):", "a sentence": "Mail 5 is from Eva Hill.", "the first": "Anna Keller (Mail 1):"} {
		odd := slices.Clone(all)
		odd[4] = strings.Replace(odd[4], "Mail 5 (Eva Hill):", head, 1)
		if name == "the first" {
			odd = append([]string{strings.Replace(all[0], "Mail 1 (Anna Keller):", head, 1)}, all[1:]...)
		}
		if p, why := hydraPile("Answer each of these.\n\n"+strings.Join(odd, "\n\n"), "A", "mail", "", ""); p == nil {
			t.Errorf("%s: %s", name, why)
		} else if wrong := eachHasItsOwn(p, someTrouble); wrong != "" {
			t.Errorf("%s: %s", name, wrong)
		}
	}
	// And questions with nothing but numbers, typed unevenly.
	for _, odd := range []string{"1 4 7", "4 7 10", "4 9 10"} {
		for _, form := range []string{"@.UU?", "@) UU?"} {
			for _, sep := range []string{"\n", "\n\n"} {
				all := strings.Split(ofEach("|", "@. UU?"), "|")[:10]
				for _, n := range strings.Fields(odd) {
					k, _ := strconv.Atoi(n)
					all[k-1] = strings.Split(ofEach("|", form), "|")[k-1]
				}
				p, why := hydraPile("Answer each of these questions:\n\n"+strings.Join(all, sep), "A", "question", "", "")
				if p == nil {
					t.Errorf("%s as %q: %s", odd, form, why)
					continue
				}
				if wrong := eachHasItsOwn(p, strings.Split(ofEach("|", "UU?"), "|")[:10]); wrong != "" {
					t.Errorf("%s as %q: %s", odd, form, wrong)
				}
			}
		}
	}
}

// Below what's to be done with them stands a word on one of them: it's no thing of its own, and the first one isn't taken for the order.
func TestAWordOnOneOfThem(t *testing.T) {
	for _, head := range []string{"Mail @ (NN)", "Mail @"} {
		for _, sep := range []string{"\n", "\n\n"} {
			goal := ofEach(sep, head+": Hi, TT.") + "\n\nAnswer each of them in one sentence, please.\n" + strings.NewReplacer("@", "3", "NN", "Carla Moss").Replace(head) + ": she's a friend of mine, call her by her first name."
			p, why := hydraPile(goal, "A", "mail", "", "")
			if p == nil {
				t.Errorf("%q: %s", head, why)
				continue
			}
			if wrong := eachHasItsOwn(p, someTrouble); wrong != "" || !strings.Contains(p.common, "a friend of mine") || !strings.Contains(p.common, "in one sentence") {
				t.Errorf("%q: %s, and every part gets\n%s", head, wrong, p.common)
			}
		}
	}
	// Where nothing says that it's over, each that has a number is a thing, also the first.
	goal := ofEach("\n", "Mail @ (NN): Hi, TT.") + "\nMail 3 (Carla Moss): and another thing, my bell is broken as well."
	if p, _ := newPile("", goal, listsIn(goal), 0, pileSays{Pile: true, List: "A", One: "mail", Many: "mails", Form: "text", First: 2}); p == nil || len(p.things) != 15 || !strings.Contains(p.things[0].text, "Anna Keller") {
		t.Errorf("a second one by the third: %+v", p)
	}
}

// A mail that stands below another one as what that answers is none of them, whether a mail program has put a mark above it, a line, or
// nothing: then it goes the other way. In a conversation each is one of them, and so is each trip there and back. Fourteen mails with two
// quoted ones were sixteen, and from the first of those on every answer stood under another customer's number.
func TestAQuotedMailIsNoneOfThem(t *testing.T) {
	const ours = "From: Support <support@example.com>\nSent: Friday, February 27, 2026 4:00 PM\nTo: NN <n@@example.com>\nSubject: Order QQ\n\nDear customer,\n\nyour parcel is on its way.\n\nYour team"
	mail := "From: NN <n@@example.com>\nSent: Monday, March 2, 2026 9:10 AM\nTo: Support <support@example.com>\nSubject: RE: Order QQ\n\nHello,\n\nTT.\n\nBest regards,\nNN"
	some := func(quoted string) string { // three of them have one below
		var all []string
		for i, s := range strings.Split(ofEach("\x00", mail+"\n\n"+quoted), "\x00") {
			if i%5 != 2 {
				s = s[:strings.Index(s, "Best regards,\n")+len("Best regards,\n")+len(somePeople[i])]
			}
			all = append(all, s)
		}
		return strings.Join(all, "\n\n")
	}
	german := strings.NewReplacer("From:", "Von:", "Sent:", "Gesendet:", "To:", "An:", "Subject:", "Betreff:")
	for name, c := range map[string]struct {
		mails string
		n     int
	}{
		"below a mark":                   {some("-----Original Message-----\n" + ours), 14},
		"below a German one":             {german.Replace(some("-----Ursprüngliche Nachricht-----\n" + ours)), 14},
		"below a line":                   {some("________________________________\n" + ours), 14},
		"with no line that says to whom": {some("-----Original Message-----\n" + strings.Replace(ours, "To: NN <n@@example.com>\n", "", 1)), 14},
		"a word with a colon, twice":     {strings.Replace(ofEach("\n\n", mail), "the lid does not fit.", "the lid does not fit.\n\nNote: it's red.\n\nNote: it's old.", 1), 14},
		"with nothing above":             {some(ours), 14},
		"each has one":                   {ofEach("\n\n", mail+"\n\n"+ours), 14},
		"sent on, with a mark on each":   {ofEach("\n\n", "---------- Forwarded message ---------\n"+mail), 14},
		"a conversation of two":          {lots(1, 7, "From: Alex\nTo: Mia\nSubject: The tent\n\nIs it @?\n\nFrom: Mia\nTo: Alex\nSubject: The tent\n\nNo, not @.\n\n"), 14},
		"there and back":                 {lots(1, 7, "From: Bonn\nTo: Graz\nDate: March @\n\nFrom: Graz\nTo: Bonn\nDate: April @\n\n"), 14},
		"forms parted by lines":          {ofEach("\n________________\n", "Name: NN\nCity: CC"), 14},
		"ours, and one more of theirs":   {some(ours + "\n\nFrom: NN <n@@example.com>\nTo: Support <support@example.com>\nSubject: And another thing\n\nWhere's my invoice?"), 0},
	} {
		p, _ := hydraPile("Answer each of these mails.\n\n"+c.mails, "A", "mail", "", "")
		switch {
		case p == nil || c.n == 0:
			if (p == nil) != (c.n == 0) {
				t.Errorf("%s: a pile: %v", name, p != nil)
			}
		case len(p.things) != c.n:
			t.Errorf("%s: %d mails, the third to the fifth are\n%s\n---\n%s\n---\n%s", name, len(p.things), p.things[2].text, p.things[3].text, p.things[4].text)
		case strings.Contains(c.mails, "Your team") && (!strings.Contains(p.things[2].text, "Your team") || !strings.Contains(p.things[3].text, somePeople[3])):
			t.Errorf("%s: the third is\n%s\nand the fourth\n%s", name, p.things[2].text, p.things[3].text)
		}
	}
	// An entry whose first field is empty isn't a piece of the one above it, either. Where empty lines stand within them nobody can cut them.
	form := strings.Replace(ofEach("\n\n", "Company: CC Ltd.\nName: NN\nMessage: TT"), "\n\nCompany: Linz Ltd.\n", "\n\n", 1)
	if p, why := hydraPile("Answer each of these entries.\n\n"+form, "A", "entry/entries", "", ""); p == nil || eachHasItsOwn(p, somePeople) != "" {
		t.Errorf("an entry without its company: %s %+v", why, p)
	}
	if p, _ := hydraPile("Answer each of these entries.\n\n"+strings.ReplaceAll(form, "\nMessage: ", "\n\nMessage: "), "A", "entry/entries", "", ""); p != nil {
		t.Errorf("an entry of two paragraphs without its company: it's %d, the fourth is\n%s", len(p.things), p.things[3].text)
	}
}

// Mails and tickets that only empty lines part are no pile when their paragraphs are pieces of them: a greeting or a closing of more than
// three words, a title above each text. Fourteen formal mails were forty-two, and nobody saw a mail's text together with its name. A day at
// the beginning of a line is a piece of its mail, too, and so are the points below a point, as a word processor writes them.
func TestPiecesOfMailsAreNoMails(t *testing.T) {
	for name, c := range map[string]struct {
		things string
		n      int // 0: one computer does it
	}{
		"formal mails":              {ofEach("\n\n", "Dear Sir or Madam,\n\nTT, and I'd like to hear from you soon.\n\nKind regards,\nNN"), 0},
		"formal mails, some longer": {strings.ReplaceAll(ofEach("\n\n", "Dear Sir or Madam,\n\nTT, and I'd like to hear from you soon.\n\nKind regards from @ of us,\nNN"), "from you soon.\n\nKind regards from 1", "from you soon.\n\nIt was a present, and it's a pity.\n\nKind regards from 1"), 0},
		"formal mails in German":    {ofEach("\n\n", "Sehr geehrte Damen und Herren,\n\nmeine Bestellung QQ ist nicht angekommen, und am Telefon hat mir niemand geholfen.\n\nMit freundlichen Grüßen\nNN"), 0},
		"tickets with a title":      {ofEach("\n\n", "Ticket 482QQ: TT\n\nI've written to you twice already, and nobody has answered me."), 0},
		"with words around them":    {"Some more work, sorry for that.\n\n" + strings.Join(strings.Split(ofEach("\n\n", "Ticket 482QQ: TT\n\nI've written to you twice already, and nobody has answered me."), "\n\n")[:20], "\n\n") + "\n\nBe friendly to all of them, please.", 0},
		"title, text and name":      {ofEach("\n\n", "Good value (@ stars)\n\nUU, and that's a pity.\n\nby NN"), 0},
		"names in bold above":       {ofEach("\n\n", "**CC**\n\nLight, for @ people"), 0},
		"a short mail each":         {ofEach("\n\n", "Hello,\nTT.\nThanks, NN"), 14},
		"reviews that begin kindly": {ofEach("\n\n", "Best tent in CC, and I've had some.") + "\n\nLove it!\n\nThanks for the quick delivery\n\nBest wishes from CC to all of you", 17},
		"a day in the sixth mail":   {strings.Replace(ofEach("\n\n", "@. Guten Tag, hier ist NN.\nBis bald."), "Finn Park.\n", "Finn Park. Bestellt habe ich am\n15. März, und nichts ist da.\n", 1), 14},
		"a number in the sixth":     {strings.Replace(ofEach("\n\n", "@. Hello, this is NN.\nBye."), "Finn Park.\n", "Finn Park. I'd like to have number\n12. It's the best one.\n", 1), 14},
		"a day in the last mail":    {ofEach("\n\n", "@. Guten Tag,\n\nhier ist NN.") + "\n\n24. Dezember ist mir zu spät.", 14},
		"points with a tab":         {ofEach("\n", "•\tNN\no\tfrom CC\no\tmember @"), 14},
	} {
		p, why := hydraPile("Answer each of these in 120 words.\n\n"+c.things, "A", "mail", "", "")
		if n := 0; p != nil || c.n > 0 {
			if p != nil {
				n = len(p.things)
			}
			if n != c.n {
				t.Errorf("%s: %d things, want %d (%s)\n%s", name, n, c.n, why, listsSaid("Answer each of these in 120 words.\n\n"+c.things))
			}
		}
	}
}

// Things of several lines with no empty line between are no pile of lines: a dish and its price below it, a name and a phone, a chat in which
// some messages go on. Lines that only have a time or a price in them stay a thing each.
func TestLinesThatTakeTurnsAreNoThings(t *testing.T) {
	for name, c := range map[string]struct {
		lines string
		n     int
	}{
		"dishes and prices":       {ofEach("\n", "Soup from CC\n@,50 €"), 0},
		"names and phones":        {ofEach("\n", "NN\n0151 23456QQ"), 0},
		"names and what's wrong":  {ofEach("\n", "NN\nUU."), 0},
		"a chat, some go on":      {ofEach("\n", "[0@.03.26, 09:10:00] NN: UU.") + "\nCan you help?\nIt's urgent.\nPlease.", 0},
		"a chat with names above": {ofEach("\n", "NN  9:1@ AM\nUU."), 0},
		"some of them go on":      {strings.ReplaceAll(ofEach("\n", "NN  9:1@ AM\nUU."), "e.\n", "e.\nCan you help?\n"), 0},
		"a chat, a line each":     {ofEach("\n", "[0@.03.26, 09:10:00] NN: UU."), 14},
		"dates with a time":       {ofEach("\n", "NN 9:30"), 14},
		"a few with a time":       {"Dentist 9:30\nBuy bread\nCall Ida\nSwimming 18:00\nPay the rent\nMia 14:30\nWater the plants\nBank", 8},
		"some dates with a time":  {"Dentist 9:30\nLunch with Tom 12:00\nBuy bread\nCall Ida\nSwimming 18:00\nLibrary 10:15\nPay the rent\nMia 14:30\nBank 9:00\nWater the plants", 10},
	} {
		n := 0
		for _, l := range listsIn("Do this for each:\n\n" + c.lines) {
			n = max(n, len(l.Items))
		}
		if n != c.n {
			t.Errorf("%s: %d things, want %d\n%s", name, n, c.n, listsSaid("Do this for each:\n\n"+c.lines))
		}
	}
}

// A long file with many fields of which most stand there once is looked through in no time: the order of all of them was written down for each,
// which took twenty seconds for 290 KB, twice, with nobody asked yet.
func TestALongFileOfFieldsIsQuick(t *testing.T) {
	var b strings.Builder
	for i := range 150 {
		fmt.Fprintf(&b, "Key %c%c: once\n", 'A'+i%26, 'a'+i/26)
	}
	for i := 0; b.Len() < 150<<10; i++ {
		fmt.Fprintf(&b, "Size: %d\nColor: %d\n", i, i)
	}
	began := time.Now()
	listsIn(b.String())
	if d := time.Since(began); d > 2*time.Second {
		t.Errorf("it took %s", d)
	}
}

// However the things of a message are made, and wherever it says what's to be done, each has its own words and nobody else's, and whoever
// does them has the order and the wish; or one computer does all of it. Three thousand messages put together by chance from what people
// paste, whose things are known, and a model that says the right things. A thousand of them were wrong on Dec 29 2026.
func TestEveryThingKeepsItsOwnWords(t *testing.T) {
	makes := []struct{ sep, above, make string }{ // sep: what stands between two of them, "" for an empty line or none. w is a word of its own, @ its number, # one that jumps
		{"", "", "@. Is it w w?"}, {"", "", "@. The w broke, and I want w.\nIt was new."}, {"", "", "Mail @\nHello,\nmy w broke.\nBest, W"}, {"", "", "Mail @ (W): my w broke, and I want w."}, {"", "", "Mail @ (W)\nHello,\nmy w broke.\nBest, W"}, {"", "", "**Mail @ (W):** my w broke."}, {"", "", "Order #: a w and a w."},
		{"", "", "From: W\nSubject: w\nMy w broke.\nBest, W"}, {"", "", "Name: W\nPrice: 3 €\nColor: w"}, {"", "", "- W w"}, {"", "", "- W w\n  it's w"}, {"\n", "", "- W w\n  Price: 3 €\n  Color: w"}, {"", "", "### W w\nIt sells w."},
		{"", "", "W w\nPrice: 3 €\nColor: w"}, {"", "", "W night\nMarch @, 7 pm\nTown hall w"}, {"", "", "W w\nRooms: @\nIt's w."}, {"", "", "My w broke, and nobody answers w.\nStars: 4"},
		{"", "", "Hello,\nmy w broke.\nThanks, W\nOrder #"}, {"", "", "A w is better than a w.\n- W W"}, {"", "", "W w\nMy w broke, and I want w."}, {"", "", "W w\n@,50 €"},
		{"\n\n", "", "My w broke, and nobody answers the phone when I ask for w."}, {"\n\n", "", "Dear Sir or Madam,\n\nmy w broke, and I'd like to have w.\n\nKind regards,\nW"}, {"\n\n", "", "W w\n\nMy w broke, and I'd like to have w."},
		{"\n\n", "", "From: W <w@example.com>\nTo: Support <support@example.com>\nSubject: w\n\nHello,\n\nmy w broke.\n\nBest regards,\nW"}, {"\n\n", "", "Ticket 48#: W w\n\nMy w broke, and I'd like to have w."},
		{"\n", "", "W W"}, {"\n", "", "W W, Customer Support"}, {"\n", "", "W: my w broke, and w too"}, {"\n", "", "{\"name\": \"W\", \"text\": \"my w broke\"}"}, {"\n", "", "[03.03.26, 09:10:00] W: my w broke"},
		{"\n", "Nr.;Name;Ort;Betrag\n", "#;W W;w;3,50"}, {"\n", "Name;Ort;Artikel\n", "W W;w;w"}, {"\n", "| Name | City |\n|---|---|\n", "| W W | w |"},
	}
	orders := []string{"Do it for each of these, about o1o.", "Reply to each of these o1o.", "Write a text for each of them o1o", "These need a o1o each:"}
	wishes := []string{"", "", "All of them in French, please, o2o.", "Keep it short, o2o words are fine."}
	r := rand.New(rand.NewPCG(29, 12))
	words, placeholder, made := regexp.MustCompile(`(?i)\bw\d+x`), regexp.MustCompile(`\b[wW]\b`), 0
	wordsOf := func(s string) string { return strings.ToLower(strings.Join(words.FindAllString(s, -1), " ")) }
	right, none := 0, 0
	var wrong []string
	for range 3000 {
		m, n := makes[r.IntN(len(makes))], 8+r.IntN(8)
		var things []string
		for k := range n {
			things = append(things, placeholder.ReplaceAllStringFunc(strings.NewReplacer("@", fmt.Sprint(k+1), "#", fmt.Sprint(211+2*k)).Replace(m.make), func(w string) string {
				made++
				return w + fmt.Sprint(made) + "x"
			}))
		}
		sep, order, wish, end := m.sep, orders[r.IntN(len(orders))], wishes[r.IntN(len(wishes))], ""
		if sep == "" {
			sep = []string{"\n\n", "\n\n", "\n"}[r.IntN(3)]
		}
		goal := m.above + strings.Join(things, sep)
		switch r.IntN(5) {
		case 0:
			goal, end = goal+"\n\n"+order, order
		case 1:
			goal = order + "\n" + goal
		case 2:
			goal = "Hello, I have some work.\n\n" + order + "\n\n" + goal
		default:
			goal = order + "\n\n" + goal
		}
		if end == "" && wish != "" {
			goal, end = goal+[]string{"\n\n", "\n\n", "\n"}[r.IntN(3)]+wish, wish
		}
		lists := listsIn(goal)
		if len(lists) == 0 {
			none++
			continue
		}
		at := slices.IndexFunc(lists, func(l textList) bool {
			return !slices.ContainsFunc(lists, func(o textList) bool { return len(o.Items) > len(l.Items) })
		})
		says, items := pileSays{Pile: true, List: string(rune('A' + at)), One: "zebra", Many: "zebras", Form: "text", First: 1}, lists[at].Items
		for says.First < 3 && wordsOf(goal[items[says.First-1].From:items[says.First-1].To]) == "" {
			says.First++
		}
		if end != "" && strings.Contains(goal[items[len(items)-1].From:items[len(items)-1].To], end) {
			says.After = strings.Join(strings.Fields(end)[:5], " ")
		}
		p, _ := newPile("", goal, lists, 0, says)
		if p == nil {
			none++
			continue
		}
		fault := ""
		if len(p.things) != n {
			fault = fmt.Sprintf("it's %d things for %d", len(p.things), n)
		}
		for k := range min(n, len(p.things)) {
			if got, want := wordsOf(p.things[k].text), wordsOf(things[k]); got != want {
				fault = firstOf(fault, fmt.Sprintf("the %d. has %q for %q", k+1, got, want))
			}
		}
		for _, part := range p.cut(3) {
			for _, w := range []string{"o1o", "o2o"} {
				if strings.Contains(goal, w) && !strings.Contains(pileMessages(p, part)[1].Content, w) {
					fault = firstOf(fault, w+" isn't told to "+p.names(part))
				}
			}
		}
		if fault != "" {
			wrong = append(wrong, fault+" in\n"+goal)
			continue
		}
		right++
	}
	if len(wrong) > 3 {
		t.Errorf("%d are wrong, like the one where %s", len(wrong), strings.Join(wrong[:3], "\n\nand where "))
	}
	if right < 1900 {
		t.Errorf("%d are right, and %d are left to one computer", right, none)
	}
	t.Logf("%d right, %d left to one computer, %d wrong", right, none, len(wrong))
}
