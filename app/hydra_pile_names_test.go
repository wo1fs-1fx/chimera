package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// saysText is what a model says of a request whose list A is a pile of texts.
func saysText(one string) string {
	return fmt.Sprintf(`{"pile": true, "list": "A", "one": "%s", "many": "%ss", "form": "text", "words": 20}`, one, one)
}

// labelsOf is what all things of a pile go by.
func labelsOf(p *pile) string {
	var out []string
	for i := range p.things {
		out = append(out, p.label(i))
	}
	return strings.Join(out, " ")
}

func tableOf(ids ...string) string {
	s, names := "Write to each:\n\n| No. | Name |\n|---|---|\n", strings.Fields("Mia Ben Eva Tom Ida Jon Kim Leo Pia Max")
	for k, id := range ids {
		s += "| " + id + " | " + names[k%len(names)] + " |\n"
	}
	return s
}

// The person's own number or code is what each thing goes by, wherever the list has one: with numbers missing, in no order, there
// twice, with letters in them or zeros before them. An answer that says so is that thing's, and it stands before it in the result.
// Counted by their places, the letter to customer 5 of 1, 2, 4, 5 came back as customer 4's (Dec 29 2026).
func TestThingsGoByThePersonsNumbers(t *testing.T) {
	for _, c := range []struct{ name, one, goal, labels, from3to5, said, first string }{
		{"one is missing", "customer", tableOf(strings.Fields("1 2 4 5 6 7 8 9 10")...), "1 2 4 5 6 7 8 9 10", "4 to 6", "5", "- **1, Mia:** A1.\n- **2, Ben:** A2.\n- **4, Eva:** A4."},
		{"in no order", "customer", tableOf(strings.Fields("4711 4713 4720 4702 4731 4740 4741 4750")...), "4711 4713 4720 4702 4731 4740 4741 4750", "4720, 4702 and 4731", "4702", "- **4711, Mia:** A4711."},
		{"codes", "customer", tableOf(strings.Fields("A-17 A-18 B-03 B-04 C-1 C-2 C-3 C-4")...), "A-17 A-18 B-03 B-04 C-1 C-2 C-3 C-4", "B-03, B-04 and C-1", "customer b-04", "- **A-17, Mia:** AA-17."},
		{"zeros before them", "customer", tableOf(strings.Fields("001 002 003 005 006 007 008 009")...), "001 002 003 005 006 007 008 009", "003, 005 and 006", "5", "- **001, Mia:** A001."},
		{"one there twice", "mail", "Answer:\n\n" + lots(17, 20, "## Mail @\n\nHello @.\n\n") + "## Mail 20\n\nAgain.\n\n" + lots(21, 25, "## Mail @\n\nHello @.\n\n"), "17 18 19 20a 20b 21 22 23 24 25", "19, 20a and 20b", "20a", "- **Mail 17:** A17."},
		{"rows with commas", "customer", "Write to each:\n\nid,name,city\n4711,Mia,Bonn\n4712,Ben,Graz\n4715,Eva,Bern\n4720,Tom,Rom\n4721,Ida,Ulm\n4730,Jon,Linz\n4731,Kim,Wien\n4740,Leo,Kiel\n", "4711 4712 4715 4720 4721 4730 4731 4740", "4715, 4720 and 4721", "4720", "- **4711, Mia:** A4711."},
		{"a row's own before one in its words", "order", "A line on each:\n\n| No. | What |\n|---|---|\n" + lots(31, 39, "| @ | like order 90@ |\n| 1@ | like order 80@ |\n"), "31 131 32 132 33 133 34 134 35 135 36 136 37 137 38 138 39 139", "32, 132 and 33", "132", "- **31, like order 9031:** A31."},
		{"a column further on", "customer", "Write to each:\n\n| Name | Customer no. |\n|---|---|\n| Mia | 31 |\n| Ben | 32 |\n| Eva | 35 |\n| Tom | 36 |\n| Ida | 37 |\n| Jon | 38 |\n| Kim | 39 |\n| Leo | 40 |\n", "31 32 35 36 37 38 39 40", "35 to 37", "36", "- **31, Mia:** A31."},
		{"their own, in a list that counts them", "order", "A line on each:\n\n" + lots(1, 9, "@. Order 47@0 from Customer @\n"), "4710 4720 4730 4740 4750 4760 4770 4780 4790", "4730, 4740 and 4750", "4740", "- **Order 4710 from Customer 1:** A4710."},
		{"after a word", "ticket", "Answer:\n\n" + lots(104, 112, "Ticket: @\nFrom: C@\nIt broke.\n\n"), "104 105 106 107 108 109 110 111 112", "106 to 108", "ticket 107", "104. A104."},
		{"a code at the beginning", "fault", "Answer:\n\n- A-17: It broke.\n- A-18: It leaks.\n- B-3: Late.\n- B-4: Lost.\n- C-1: Bent.\n- C-2: Wrong.\n- C-9: Old.\n- D-1: New.\n", "A-17 A-18 B-3 B-4 C-1 C-2 C-9 D-1", "B-3, B-4 and C-1", "B-4", "- **A-17: It broke.:** AA-17."},
		{"objects", "text", "Shorten each:\n[" + strings.TrimSuffix(lots(1, 9, "{\"id\": \"K-@\", \"text\": \"t@\"},\n"), ",\n") + "]", "K-1 K-2 K-3 K-4 K-5 K-6 K-7 K-8 K-9", "K-3, K-4 and K-5", "k-4", "- **Text K-1:** AK-1."},
		{"how many of each is no number of theirs", "product", "Describe each:\n\n| Qty | Thing |\n|---|---|\n| 5 | Mug |\n| 12 | Cup |\n| 7 | Pan |\n| 3 | Pot |\n| 9 | Jar |\n| 20 | Lid |\n| 1 | Tin |\n| 2 | Box |\n", "1 2 3 4 5 6 7 8", "3 to 5", "4", "- **Mug:** A1."},
		{"nor how much of each is needed", "ingredient", "Where do I get each of these:\n\n- 250 g butter\n- 700 g flour\n- 100 ml cream\n- 300 g sugar\n- 120 g almonds\n- 200 g raisins\n- 150 ml milk\n- 500 g apples\n", "1 2 3 4 5 6 7 8", "3 to 5", "4", "- **250 g butter:** A1."},
		{"a phone's number is none", "person", "Write to each:\n\n| Phone number | Name | No. |\n|---|---|---|\n" + lots(11, 19, "| 0151@@ | Mia @ | @ |\n"), "11 12 13 14 15 16 17 18 19", "13 to 15", "14", "- **Mia 11:** A11."},
		{"three of the same", "order", "A line on each:\n\n| Order | What |\n|---|---|\n| 4711 | cup |\n| 4712 | pan |\n| 4713 | pot |\n| 4713 | lid |\n| 4713 | jar |\n| 4714 | tin |\n| 4715 | box |\n| 4716 | mug |\n| 4717 | bag |\n| 4718 | hat |\n", "4711 4712 4713a 4713b 4713c 4714 4715 4716 4717 4718", "4713a, 4713b and 4713c", "4713b", "- **4711, cup:** A4711."},
		{"nor is a price", "thing", "Describe each:\n\n" + lots(3, 11, "Price: @\nColour: c@\n\n"), "1 2 3 4 5 6 7 8 9", "3 to 5", "4", "1. A1."},
		{"names have none", "town", "A line on each:\n\n- Bergen\n- Ghent\n- Porto\n- Graz\n- Turku\n- Tartu\n- Galway\n- Split\n", "1 2 3 4 5 6 7 8", "3 to 5", "4", "- **Bergen:** A1."},
		{"nor has a number that three share", "thing", "A line on each:\n\n| Id | What |\n|---|---|\n" + lots(1, 5, "| 1 | cup @ |\n| 2 | pan @ |\n"), "1 2 3 4 5 6 7 8 9 10", "3 to 5", "4", "- **cup 1:** A1."},
	} {
		p := madePile(t, c.goal, saysText(c.one))
		if got := labelsOf(p); got != c.labels {
			t.Errorf("%s: they go by %s, want %s", c.name, got, c.labels)
			continue
		}
		part := []int{2, 3, 4}
		if got := p.names(part); got != c.from3to5 {
			t.Errorf("%s: the third to the fifth are %q, want %q", c.name, got, c.from3to5)
		}
		if ask := pileMessages(p, part)[1].Content; !strings.Contains(ask, "Your part is 3 of the ") || !strings.Contains(ask, ": "+c.from3to5+". Do these") || !strings.Contains(ask, "like [["+p.label(2)+"]]") {
			t.Errorf("%s: a part is asked\n%s", c.name, ask)
		}
		// The fourth one's answer is the fourth one's, with its number, in whatever order they come, and one that nobody asked for is nobody's.
		reply := "[[" + p.label(4) + "]]\nFive.\n\n[[" + c.said + "]]\nFour.\n\n[[99999]]\nNobody.\n"
		if got := p.read(reply, part, false); len(got) != 2 || got[3].text != "Four." || got[4].text != "Five." {
			t.Errorf("%s: read as %+v", c.name, got)
		}
		all, back := map[int]pileAnswer{}, ""
		for i := range p.things {
			all[i] = pileAnswer{text: "A" + p.label(i) + "."}
			back += "[[" + p.label(i) + "]]\nA" + p.label(i) + ".\n\n"
		}
		every := make([]int, len(p.things))
		for i := range every {
			every[i] = i
		}
		if got := p.read(back, every, false); len(got) != len(all) || slices.ContainsFunc(every, func(i int) bool { return got[i].text != all[i].text }) {
			t.Errorf("%s: of all answers %d are read as %+v", c.name, len(got), got)
		}
		if got := p.join(all); !strings.HasPrefix(got, c.first+"\n") {
			t.Errorf("%s: the result begins\n%s\nwant\n%s", c.name, got[:min(len(got), 200)], c.first)
		}
	}
}

// What a model writes before an answer in its own way still says whose it is, and what only looks like such a mark is a piece of
// the answer.
func TestAMarkSaysWhoseAnAnswerIs(t *testing.T) {
	codes := madePile(t, tableOf(strings.Fields("A-17 A-18 B-03 B-04 C-1 C-2 C-3 C-4")...), saysText("customer"))
	twice := madePile(t, "Answer:\n\n"+lots(17, 20, "## Mail @\n\nHello @.\n\n")+"## Mail 20\n\nAgain.\n\n"+lots(21, 25, "## Mail @\n\nHello @.\n\n"), saysText("mail"))
	counted := madePile(t, "Answer:\n\n"+lots(1, 20, "@. Where is order @?\n"), saysText("mail"))
	for _, c := range []struct {
		name, reply string
		p           *pile
		things      []int
		want        map[int]string
	}{
		{"with the word, in bold, as a heading", "**[[Customer A-17]]**\none\n\n### [[customer a-18]]:\ntwo\n\n[[ B-03 ]] three", codes, []int{0, 1, 2}, map[int]string{0: "one", 1: "two", 2: "three"}},
		{"a wiki's links aren't marks", "[[A-17]]\none\n[[Category: Towns]]\n[[Bonn]]\n\n[[A-18]]\ntwo", codes, []int{0, 1}, map[int]string{0: "one\n[[Category: Towns]]\n[[Bonn]]", 1: "two"}},
		{"two with the same number, called by it", "[[20]]\nfirst\n\n[[20]]\nsecond\n\n[[21]]\nthird", twice, []int{3, 4, 5}, map[int]string{3: "first", 4: "second", 5: "third"}},
		{"two with the same number, and one answer that says only that", "[[20]]\nwhose?\n\n[[21]]\nthird", twice, []int{3, 4, 5}, map[int]string{5: "third"}},
		{"with the name behind it", "[[4: Eva]]\nfour\n\n[[Mail 5 (late)]]\nfive", counted, []int{3, 4}, map[int]string{3: "four", 4: "five"}},
		{"zeros left out", "[[7]]\nseven", madePile(t, tableOf(strings.Fields("001 002 003 005 006 007 008 009")...), saysText("customer")), []int{4, 5}, map[int]string{5: "seven"}},
		{"two with the same number, one named", "[[20b]]\nsecond\n\n[[20a]]\nfirst", twice, []int{3, 4}, map[int]string{3: "first", 4: "second"}},
		{"counted from 1", "[[1]]\nfive\n\n[[2]]\nsix\n\n[[3]]\nseven", counted, []int{4, 5, 6}, map[int]string{4: "five", 5: "six", 6: "seven"}},
		{"not counted from 1 where one is its own", "[[2]]\ntwo\n\n[[3]]\nthree\n\n[[4]]\nfour", counted, []int{1, 2, 4}, map[int]string{1: "two", 2: "three"}},
		{"another part's", "[[7]]\nseven\n\n[[12]]\ntwelve", counted, []int{5, 6}, map[int]string{6: "seven"}},
	} {
		got := c.p.read(c.reply, c.things, false)
		if len(got) != len(c.want) {
			t.Errorf("%s: %d answers, %+v", c.name, len(got), got)
		}
		for i, want := range c.want {
			if got[i].text != want {
				t.Errorf("%s: %s's is %q, want %q", c.name, c.p.call(i), got[i].text, want)
			}
		}
	}
}

// A field of the answers is the thing's own number only when the request shows it. An order's id, a phone's number and a zip code
// are the model's to write, and none is put right by a program: forty orders came back with 1, 2, 3 for their ids.
func TestAnIDInAnAnswerIsTheModels(t *testing.T) {
	orders := "Bring each order into this form: {\"id\": 4700, \"item\": \"cup\", \"count\": 2}\n\n" + lots(1, 9, "@. Order 470@: two cups for Customer @\n")
	says := `{"pile": true, "list": "A", "one": "line", "many": "lines", "form": "objects", "fields": ["id", "item", "count"], "words": 9}`
	p := madePile(t, orders, says)
	if p.number != "" {
		t.Errorf("the order's id is taken for the line's number: %q", p.number)
	}
	if ask := pileMessages(p, []int{2, 3})[1].Content; strings.Contains(ask, `"id" is its number`) || !strings.Contains(ask, `the field "#" with its number here, 3 and 4`) {
		t.Errorf("a part is asked\n%s", ask)
	}
	got := p.read(`[{"#": 3, "id": 4703, "item": "cup", "count": 2}, {"#": 4, "id": 4704, "item": "cup", "count": 2}]`, []int{2, 3}, false)
	if got[2].text != `{"id": 4703, "item": "cup", "count": 2}` || got[3].text != `{"id": 4704, "item": "cup", "count": 2}` {
		t.Errorf("read as %+v", got)
	}
	// {"mail": 1} shows the mails' own numbers, and so does an example with a number that one of them has.
	if p = madePile(t, pileMails(20), pileYes); p.number != "mail" {
		t.Errorf("the mails' number is in %q", p.number)
	}
	shown := strings.Replace(orders, `"id": 4700`, `"id": 1`, 1)
	if p = madePile(t, shown, says); p.number != "id" {
		t.Errorf("an example with the first one's number, and it's in %q", p.number)
	}
}

// What an object goes by stays as it was, unless it's empty, may be what the job is about, or the request speaks of it.
func TestAnObjectKeepsWhatItGoesBy(t *testing.T) {
	for _, c := range []struct{ name, ask, one, reply, want string }{
		{"an id that a model got wrong", "Translate the names.", `{"id": 107, "name": "cup"}`, `{"id": 7, "name": "Tasse"}`, `107`},
		{"an sku to be filled in", "Give each a name.", `{"id": 107, "sku": "", "name": "cup"}`, `{"id": 107, "sku": "CUP-7", "name": "cup"}`, `CUP-7`},
		{"an sku that's to be brought into a form", "Write the SKUs like ABC-123.", `{"sku": "abc 123", "name": "cup"}`, `{"sku": "ABC-123", "name": "cup"}`, `ABC-123`},
		{"an id that's to be kept", "Translate the names, write them in small letters, and keep the ids.", `{"id": 107, "name": "cup"}`, `{"id": 7, "name": "tasse"}`, `107`},
		{"an id that's only wanted with it", "Write a text for each and give me JSON with id and name.", `{"id": 107, "name": "cup"}`, `{"id": 7, "name": "a cup"}`, `107`},
		{"ids that should look otherwise", "The ids should look like P-001.", `{"id": "p1", "name": "cup"}`, `{"id": "P-001", "name": "cup"}`, `P-001`},
		{"a phone's number", "Bring all of them into the form +49 170 1234567.", `{"name": "Mia", "number": "0170/1234567"}`, `{"name": "Mia", "number": "+49 170 1234567"}`, `+49 170 1234567`},
		{"a country's code", "Correct what's wrong.", `{"country": "Austria", "code": "AU"}`, `{"country": "Austria", "code": "AT"}`, `AT`},
	} {
		goal := c.ask + " Send JSON back.\n[" + c.one
		for n := range 8 {
			goal += ",\n" + strings.Replace(c.one, `{`, fmt.Sprintf(`{"row": %d, `, n), 1)
		}
		goal += "]"
		var o map[string]any
		if err := json.Unmarshal([]byte(c.one), &o); err != nil {
			t.Fatal(err)
		}
		fields := `"name"`
		for k := range o {
			if k != "name" {
				fields += `, "` + k + `"`
			}
		}
		p := madePile(t, goal, `{"pile": true, "list": "A", "one": "thing", "many": "things", "form": "objects", "fields": [`+fields+`], "words": 5}`)
		if got := p.read("["+c.reply+"]", []int{0}, false); !strings.Contains(got[0].text, c.want) {
			t.Errorf("%s: %s", c.name, got[0].text)
		}
	}
}

// Numbers may jump, and after a word they may stand in any order: every line of the list's make is a thing of its own. Only what
// the list goes on after stays where it is: a year at the beginning of a line in a mail.
func TestNumbersMayJump(t *testing.T) {
	count := func(goal string) (n, longest int) {
		lists := listsIn(goal)
		if len(lists) == 0 {
			return 0, 0
		}
		for _, it := range lists[0].Items {
			longest = max(longest, strings.Count(goal[it.From:it.To], "\n")+1)
		}
		return len(lists[0].Items), longest
	}
	blocks := func(word string) string {
		s := ""
		for _, n := range strings.Fields("1230 1199 1231 1260 1204 1240 1202 1301 1233") {
			s += word + n + "\n\nIt broke, " + n + ".\n\n"
		}
		return s
	}
	for name, c := range map[string]struct {
		goal       string
		n, longest int
	}{
		"rooms on three floors":               {"A card each:\n\n" + lots(101, 116, "Room @: two beds\n") + lots(201, 216, "Room @: one bed\n") + lots(301, 316, "Room @: a suite\n"), 48, 1},
		"years":                               {"A line on each:\n- 1896 Athens\n- 1900 Paris\n- 1904 St. Louis\n- 1908 London\n- 1912 Stockholm\n- 1920 Antwerp\n- 1948 London\n- 1952 Helsinki\n- 1956 Melbourne\n- 1972 Munich\n", 10, 1},
		"tickets in no order":                 {"Answer:\n\n" + blocks("## Ticket "), 9, 3},
		"the same with nothing but a word":    {"Answer:\n\n" + strings.ReplaceAll(blocks("Ticket "), "\n\nIt broke", ": It broke"), 9, 1},
		"a line each, with nothing but them":  {"Answer:\n\n1230. It broke.\n1199. It leaks.\n1231. It hums.\n1260. It stinks.\n1204. Late.\n1240. Lost.\n1202. Wrong.\n1301. Bent.\n1233. Broke.\n", 9, 1},
		"blocks that nobody can tell from it": {"Answer:\n\n1230. It broke.\nMia\n\n1199. It leaks.\nBen\n\n1231. It hums.\nEva\n\n1260. Old.\nTom\n\n1204. Late.\nIda\n\n1240. Lost.\nJon\n\n1202. Wrong.\nKim\n\n1301. Bent.\nLeo\n", 0, 0},
		"one out of order":                    {"Answer:\n\n" + lots(1201, 1210, "@. text\n") + "1199. late\n" + lots(1211, 1215, "@. text\n"), 16, 1},
		"days with some missing":              {"Shorten:\n\n" + lots(1, 9, "@ March: it rained.\nThen we ate.\n\n") + "20 March: it snowed.\nThen we slept.\n\n21 March: sun.\nThen we left.\n", 11, 2},
		"rooms and others":                    {"A card each:\n\n" + lots(1, 9, "- Room @\n") + "- Kitchen\n- Cellar\n", 11, 1},
		"cases with a point each":             {"A card each:\n\n" + lots(1, 9, "- Case @\n- it broke\n"), 9, 2},
		"a year in a mail":                    {"Answer:\n\n" + lots(1, 5, "@. Hello, it broke.\n\n") + "6. Hello.\n\n2019. That was a good year.\n\nMia\n\n" + lots(7, 12, "@. Hello, it broke.\n\n"), 12, 5},
		"a year in the last mail":             {"Answer:\n\n" + lots(1, 11, "@. Hello, it broke.\n\n") + "12. Hello.\n2019. That was a good year.\nMia\n", 12, 3},
	} {
		if n, longest := count(c.goal); n != c.n || longest != c.longest {
			t.Errorf("%s: %d things, the longest of %d lines, want %d and %d\n%s", name, n, longest, c.n, c.longest, listsSaid(c.goal))
		}
	}
}
