package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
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

// A small number in the request's example may be a house's, or how many come: it's the thing's own only in the first field and with the
// number of the first thing. Everybody lived at number 1, 2, 3, and the right houses were sent back as missing (Dec 29 2026).
func TestAHousesNumberIsTheModels(t *testing.T) {
	const ask = "Take each of these apart and give me JSON, each like this:\n"
	address := `{"name": "Alex Berg", "street": "Main Street", "number": 7, "city": "Berlin"}`
	lines := func(make string) string { return ofEach("\n", make) }
	table := "| Name | Address |\n|---|---|\n" + lines("| NN | Mill Lane 2@, CC |")
	for name, c := range map[string]struct{ example, list, field, number string }{
		"a house's number":          {address, lines("NN, Mill Lane 2@, CC"), "number", ""},
		"in a list with numbers":    {address, lines("@. NN, Mill Lane 2@, CC"), "number", ""},
		"in a table":                {address, table, "number", ""},
		"how many come":             {`{"name": "Alex", "number": 4}`, lines("NN and 2@ more"), "number", ""},
		"how many of each":          {`{"item": "Mug", "n": 1}`, lines("2@ mugs for NN"), "n", ""},
		"the first one's":           {`{"number": 1, "name": "Alex"}`, lines("@. NN"), "number", "number"},
		"their place":               {`{"id": 1, "name": "Alex"}`, lines("NN from CC"), "id", "id"},
		"what they are, unnumbered": {`{"name": "Alex", "line": 3}`, lines("@. NN"), "line", "line"},
		"what the things are":       {`{"name": "Alex", "line": 3}`, lines("Line @: NN"), "line", "line"},
		"the first of their orders": {`{"no": 4711, "name": "Alex"}`, "no,name\n" + lines("QQ,NN"), "no", "no"},
		"another one's":             {`{"no": 4713, "name": "Alex"}`, "no,name\n" + lines("QQ,NN"), "no", ""},
	} {
		keys, _ := objectKeys(c.example)
		p := madePile(t, ask+c.example+"\n\n"+c.list, `{"pile": true, "list": "A", "one": "line", "many": "lines", "form": "objects", "fields": ["`+strings.Join(keys, `", "`)+`"], "words": 9}`)
		if p.number != c.number || len(p.things) != 14 {
			t.Errorf("%s: the number of the %d is in %q, want %q", name, len(p.things), p.number, c.number)
		}
		if c.number != "" {
			continue
		}
		// What a model writes there stays, and nothing goes back.
		part, reply := []int{3, 4, 5}, ""
		for _, i := range part {
			o := strings.NewReplacer(`"`+c.field+`": `, fmt.Sprintf(`"#": %s, "%s": 9`, p.label(i), c.field)).Replace(c.example)
			reply += o + ",\n"
		}
		got := p.read("["+strings.TrimSuffix(reply, ",\n")+"]", part, false)
		if _, said := p.faults(part, got, &ruleWatch{}); len(said) > 0 || !strings.Contains(got[4].text, `"`+c.field+`": 9`) || strings.Contains(pileMessages(p, part)[1].Content, `"`+c.field+`" is its number`) {
			t.Errorf("%s: the fifth is %q, and back goes %q", name, got[4].text, said)
		}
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

// numberedTowns is a list of twelve, and townPile a pile of texts on them.
var twelveTowns = strings.Fields("Bergen Ghent Porto Graz Turku Tartu Galway Aarhus Split Lyon Trieste Utrecht")

func townPile(t *testing.T, ask, before string) *pile {
	t.Helper()
	list := ""
	for i, town := range twelveTowns {
		list += strings.ReplaceAll(before, "@", fmt.Sprint(i+1)) + town + "\n"
	}
	return madePile(t, ask+"\n\n"+list, saysText("town"))
}

// A line that's only nearly the next one's mark is that one's all the same where it says so, and else the answer it stands in goes
// back: with "[[T-2927 Ulla Berg]]" for T-2927 Mia's letter had Ulla's in it, whole, and "all 12 orders" were done (Dec 29 2026).
func TestTheNextOnesLetterIsInNobodyElses(t *testing.T) {
	goal, names := "Write a letter of 90 words to each of these customers: the order is ready.\n\n| Order | Customer | Item |\n|---|---|---|\n", strings.Fields("Mia Ulla Ben Zoe Tom Ida Jon Lea Max Ana Kim Sam")
	for i, n := range names {
		goal += fmt.Sprintf("| T-%d | %s Berg | kettle |\n", 2848+79*i, n)
	}
	row := regexp.MustCompile(`(?m)^(?:\[[^\]]+\] )?\| (T-\d+) \| (\w+) Berg \| kettle \|$`)
	_, a, by := pileNet(t, "Studio", "Laptop")
	for slip, back := range map[string]bool{"T-2927 Ulla Berg": false, "T-2972": true, "Ulla Berg": true} {
		for _, o := range by {
			o.says = func(q pileAsked) string {
				if q.kind == "question" {
					return `{"pile": true, "list": "A", "one": "order", "many": "orders", "form": "text", "words": 300, "checks": [], "needs": "nothing"}`
				}
				_, things, _ := strings.Cut(q.msgs[1].Content, "=== END OF THE REQUEST ===")
				again, reply := q.msgs[len(q.msgs)-1].Content, ""
				for _, m := range row.FindAllStringSubmatch(things, -1) {
					mark := m[1]
					if q.kind == "part" && mark == "T-2927" {
						mark = slip
					} else if q.kind == "back" && !regexp.MustCompile(`again: [^\n]*\b`+mark+`\b`).MatchString(again) {
						continue
					}
					reply += "[[" + mark + "]]\nDear " + m[2] + ",\n\nyour order " + m[1] + " is ready.\n\n"
				}
				return reply
			}
		}
		s, r := hydraDone(t, a, alikeSends(t, a, chatReq{Message: goal}).sessionID)
		if r == nil {
			t.Fatalf("%q: it became no run: %+v", slip, s.Messages[1])
		}
		for i, letter := range strings.Split(s.Messages[1].Content, "### ")[1:] {
			if strings.Count(letter, "Dear ") != 1 || !strings.Contains(letter, "Dear "+names[i]) || !strings.Contains(letter, fmt.Sprintf("T-%d is ready", 2848+79*i)) || strings.Contains(letter, "[[") {
				t.Errorf("%q: %s's letter is\n%s", slip, names[i], letter)
			}
		}
		if n := strings.Count(s.Messages[1].Content, "### "); n != 12 || s.Messages[1].Note != "" || strings.Contains(r.Says, "after a program had sent them back") != back {
			t.Errorf("%q: %d letters, note %q, block %q", slip, n, s.Messages[1].Note, r.Says)
		}
	}
	p := townPile(t, "A text on each of these towns.", "@. ")
	for reply, want := range map[string]string{
		"[[4]]\nGraz is red.\n\n[[5. Turku]]\nTurku is blue.\n\n[[6]]\nTartu is white.":                                             `Graz is red.|Turku is blue.|Tartu is white.`,
		"[[4]]\nGraz is red.\n\n[[5 Turku]]\nTurku is blue.\n\n[[6]]\nTartu is white.":                                              `Graz is red.|Turku is blue.|Tartu is white.`,
		"[[4]]\nGraz is red.\n\n[[Turku]]\nTurku is blue.\n\n[[6]]\nTartu is white.":                                                `Town 4: another one's answer may stand in it.|Town 5 is missing.`,
		"[[4]]\nGraz is red. [[5]]\nTurku is blue.\n\n[[6]]\nTartu is white.":                                                       `Town 4: another one's answer may stand in it.|Town 5 is missing.`,
		"[[4]]\nGraz is red.\n\n[[2026 plans]]\nTurku is blue.\n\n[[6]]\nTartu is white.":                                           `Town 4: another one's answer may stand in it.|Town 5 is missing.`,
		"[[4]]\nGraz is red.\n[[Category: Towns]]\n\n[[5]]\nTurku is blue.\n[[Category: Tow":                                        `Town 5 is missing.|Town 6 is missing.`, // it broke off, and nothing speaks for more
		"[[4]]\nGraz is red.\n[[Porto]]\nIt has a hill.\n\n[[6]]\nTartu is white.\n\n[[7]]\nGal":                                    `Town 4: another one's answer may stand in it.|Town 5 is missing.`,
		"[[4]]\nGraz is red.\n\n[[5]] Turku is blue.\n\n[[Town 6 (late)]]\nTartu is white.":                                         `Graz is red.|Turku is blue.|Tartu is white.`,
		"[[4]]\nGraz is red.\n\n[[Turku]]\nTurku is blue.\n[[Town 6]]\nSee there.\n\n[[Town 6]]\nTartu is white.\n[[Town 6]]\nBye.": `Town 4: another one's answer may stand in it.|Town 5 is missing.|Town 6 is missing.`,
	} {
		things := []int{3, 4, 5}
		got := p.read(reply, things, strings.HasSuffix(reply, "Tow") || strings.HasSuffix(reply, "Gal"))
		_, said := p.faults(things, got, &ruleWatch{})
		if len(said) == 0 {
			for _, i := range things {
				said = append(said, got[i].text)
			}
		}
		if strings.Join(said, "|") != want {
			t.Errorf("%q: %q", reply, said)
		}
	}
}

// An answer may have lines of its own in two brackets: its sources, "[[1]](https://…)", a wiki's links to the lessons beside it. It
// isn't cut off there, and what stands behind one is no answer for number 1 (Dec 29 2026).
func TestLinesInTwoBracketsStayInTheirAnswer(t *testing.T) {
	texts := madePile(t, "Translate these texts into German, with their sources.\n\n"+lots(1, 12, "## Text @\n\nThe mill at Bergen @ is old [1][2].\n\nSources:\n[[1]](https://a.example/@) Acme News\n[[2]](https://b.example/@) Zeta Daily\n\n"), saysText("text"))
	lessons := madePile(t, "Make a note for my wiki from each of these lessons, and below it links to the lessons before and after it, like [[Lesson 4]], each on its own line.\n\n"+lots(1, 30, "Lesson @: what happens in chapter @\n"), saysText("lesson"))
	for name, c := range map[string]struct {
		p    *pile
		text func(n int) string
	}{
		"links as sources": {texts, func(n int) string {
			return fmt.Sprintf("Die Mühle %d [1].\n\nQuellen:\n[[1]](https://a.example/%d) Acme News\n[[2]](https://b.example/%d) Zeta Daily", n, n, n)
		}},
		"sources without links": {texts, func(n int) string {
			return fmt.Sprintf("Die Mühle %d [1].\n\nQuellen:\n[[1]] Acme News\n[[2]] Zeta Daily\n[[3]]: https://c.example", n)
		}},
		"links to the ones beside it": {lessons, func(n int) string {
			return fmt.Sprintf("What happens in chapter %d.\n\n[[Lesson %d]]\n[[Lesson %d]]", n, n-1, n+1)
		}},
		"links by name": {lessons, func(n int) string {
			return fmt.Sprintf("What happens in chapter %d.\n[[Category: Lessons]]\n[[%d plans]]", n, n)
		}},
	} {
		for _, things := range [][]int{{0, 1, 2}, {3, 4, 5}, {4}} {
			for _, marked := range []bool{true, false} {
				if !marked && len(things) > 1 {
					continue // then nobody can tell them apart
				}
				reply := ""
				for _, i := range things {
					if marked {
						reply += fmt.Sprintf("[[%d]]\n", i+1)
					}
					reply += c.text(i+1) + "\n\n"
				}
				got := c.p.read(reply, things, false)
				for _, i := range things {
					if a := got[i]; a.text != c.text(i+1) || !a.whole() {
						t.Errorf("%s, marked: %v: the answer for %d is %q %q", name, marked, i+1, a.text, a.broken)
					}
				}
			}
		}
	}
}

// Numbers that count from 1 where one is left out, and lists within the answers, say nothing of whose an answer is: it goes back. Three
// mails got the replies to the next ones, and the three steps of one walk stood as three walks (Dec 29 2026).
func TestNobodyGuessesWhoseAnAnswerIs(t *testing.T) {
	mails := madePile(t, "Answer the rest of these mails.\n\n"+lots(3, 40, "Mail @\nWhere's my parcel number @?\n\n"), saysText("mail")) // 3 to 40
	parcel := func(marks ...int) (s string) {                                                                                            // the k-th number stands before the answer for the k-th mail, 0 for one that's left out
		for k, n := range marks {
			if n > 0 {
				s += fmt.Sprintf("[[%d]]\nAbout parcel %d.\n\n", n, 3+k)
			}
		}
		return s
	}
	read := func(p *pile, reply string, things ...int) string {
		got, said := p.read(reply, things, false), []string{}
		for _, i := range things {
			said = append(said, strings.ReplaceAll(firstOf(got[i].text, "-"), "\n", "/"))
		}
		return strings.Join(said, "|")
	}
	for name, c := range map[string]struct{ got, want string }{
		"counted from 1":                  {read(mails, parcel(1, 2, 3, 4), 0, 1, 2, 3), "About parcel 3.|About parcel 4.|About parcel 5.|About parcel 6."},
		"and the last left out":           {read(mails, parcel(1, 2, 3, 4, 5), 0, 1, 2, 3, 4, 5), "-|-|-|-|-|-"},
		"and one in the middle":           {read(mails, parcel(1, 2, 0, 4, 5), 0, 1, 2, 3, 4), "-|-|-|-|-"},
		"by their own, and one left out":  {read(mails, parcel(3, 4, 0, 6), 0, 1, 2, 3), "About parcel 3.|About parcel 4.|-|About parcel 6."},
		"right both ways":                 {read(madePile(t, tableOf(strings.Fields("1 2 4 5 6 7 8 9")...), saysText("customer")), "[[1]]\nMia.\n[[2]]\nBen.\n[[3]]\nEva.\n[[4]]\nTom.", 0, 1, 2, 3, 4), "Mia.|Ben.|-|-|-"},
		"in JSON, and one left out":       {read(madePile(t, strings.Replace(pileMails(20), lots(1, 2, "## Mail @\n\nHello, my order A-00@ isn't what I hoped for.\n\nCustomer @\n\n"), "", 1), pileYes), "["+mail(4, `"mail": 4`, `"mail": 1`)+","+mail(6, `"mail": 6`, `"mail": 3`)+"]", 0, 1, 2, 3), "-|-|-|-"},
		"walks in three steps, by name":   {read(townPile(t, "A walk through each in three numbered steps.", "- "), walks("### %s\n\n", 3, 3, 3), 3, 4, 5), "### Graz//1. a Graz/2. b Graz/3. c Graz|### Turku//1. a Turku/2. b Turku/3. c Turku|### Tartu//1. a Tartu/2. b Tartu/3. c Tartu"},
		"walks with bold names":           {read(townPile(t, "A walk through each in three numbered steps.", "- "), walks("**%s**\n\n", 3, 3, 3), 3, 4, 5), "-|-|-"},
		"walks of the first three":        {read(townPile(t, "A walk through each in three numbered steps.", "@. "), walks("**%s**\n\n", 3, 3, 3), 0, 1, 2), "-|-|-"},
		"only one of them in three steps": {read(townPile(t, "A walk through each in a few numbered steps.", "- "), walks("**%s**\n\n", 3, 2, 4), 3, 4, 5), "-|-|-"},
		"by name, in another order":       {read(townPile(t, "A line on each.", "@. "), "### Turku\n\nBlue.\n\n### Graz\n\nRed.\n\n### Tartu\n\nWhite.", 3, 4, 5), "-|-|-"},
		"by code, in another order":       {read(madePile(t, tableOf(strings.Fields("A-17 A-18 B-03 B-04 C-1 C-2 C-3 C-4")...), saysText("customer")), "### A-18, Ben\n\nBlue.\n\n### A-17, Mia\n\nRed.", 0, 1), "-|-"},
		"numbered, in another order":      {read(townPile(t, "A line on each.", "- "), "1. Turku: blue.\n2. Graz: red.\n3. Tartu: white.", 3, 4, 5), "-|-|-"},
		"a list of its own":               {read(townPile(t, "A line on each.", "@. "), "Here they are:\n\n4. Red.\n5. Blue.\n6. White.", 3, 4, 5), "Red.|Blue.|White."},
	} {
		if c.got != c.want {
			t.Errorf("%s: %s", name, c.got)
		}
	}
}

// Without marks, under headings or numbers, the last answer goes to its end like the others: with more paragraphs than they had it lost
// what was over (Dec 29 2026).
func TestTheLastAnswerWithoutAMarkIsWhole(t *testing.T) {
	p := townPile(t, "A text on each.", "@. ")
	got := p.read("Here they are:\n\n### Graz\n\nRed.\n\n### Turku\n\nBlue.\n\nIt rains.\n\nCome soon.", []int{3, 4}, false)
	if got[3].text != "### Graz\n\nRed." || got[4].text != "### Turku\n\nBlue.\n\nIt rains.\n\nCome soon." {
		t.Errorf("under headings: %q, %q", got[3].text, got[4].text)
	}
	got = p.read("4. Red.\n\n5. Blue.\n\n6. White.\n\nCome soon.", []int{3, 4, 5}, false)
	if got[5].text != "White.\n\nCome soon." {
		t.Errorf("with numbers: %q", got[5].text)
	}
	if got = p.read("4. Red.\n\n5. Blue.\n\n6. White.\n\nCome soon.\n\nOr stay.", []int{3, 4, 5}, false); len(got) > 0 && !strings.Contains(got[5].text, "Or stay.") {
		t.Errorf("with numbers, and more behind them: %q", got[5].text)
	}
}

// walks is a walk through each of three towns, with so many steps.
func walks(head string, steps ...int) (s string) {
	towns := twelveTowns[3:6]
	for k, n := range steps {
		s += fmt.Sprintf(head, towns[k])
		for i := range n {
			s += fmt.Sprintf("%d. %c %s\n", i+1, 'a'+i, towns[k])
		}
		s += "\n"
	}
	return s
}

// Where the job is about the ids themselves, what the models write counts, in whatever words it's asked for: sixty products came back
// without the prefix that all answers had, and "All 60 products are done" (Dec 29 2026). A slip in one of them is still put right,
// and so is a list's own number, or an id that has lost its letters without anybody having asked for that.
func TestIDsThatAreToBeOthers(t *testing.T) {
	goal := func(ask string) string {
		return ask + "\n[" + strings.TrimSuffix(lots(101, 109, "{\"sku\": \"ab-@\", \"name\": \"Mug @\"},\n"), ",\n") + "]"
	}
	of := func(ask string, wrote func(n, nth int) string) string { // three parts of four, four and one, as the network has them
		p, all := madePile(t, goal(ask), `{"pile": true, "list": "A", "one": "product", "many": "products", "form": "objects", "fields": ["sku", "name"], "words": 9}`), map[int]pileAnswer{}
		for _, things := range [][]int{{0, 1, 2, 3}, {4, 5, 6, 7}, {8}} {
			reply := []string{}
			for k, i := range things {
				reply = append(reply, fmt.Sprintf(`{"#": "ab-%d", "sku": %s, "name": "Mug %d"}`, 101+i, plainJSON(wrote(101+i, k+1)), 101+i))
			}
			maps.Copy(all, p.read("["+strings.Join(reply, ",\n")+"]", things, false))
		}
		var skus []string
		for _, m := range regexp.MustCompile(`"sku": ("?[^",]*"?), "name": "Mug`).FindAllStringSubmatch(p.join(all), -1) {
			skus = append(skus, m[1])
		}
		return strings.Join(skus, " ")
	}
	row := func(form string) string {
		return strings.TrimSpace(lots(101, 109, `"`+form+`" `))
	}
	for _, ask := range []string{"Bring all SKUs into the form AC-101 and give me the JSON back:", "Add the prefix AC- to every sku and give me the JSON back:", "Prefix each sku with AC- and give me the JSON back:", "Set the sku to AC- and the number, and give me the JSON back:",
		"Rename the SKUs to AC-101, AC-102 and so on, as JSON again:", "Replace ab in every sku by AC and give me the JSON back:", "The SKUs are wrong: they begin with ab and it has to be AC. The same JSON again, please:", "Same JSON, but each one begins with AC:"} {
		if got := of(ask, func(n, _ int) string { return fmt.Sprintf("AC-%d", n) }); got != row("AC-@") {
			t.Errorf("%q: %s", ask, got)
		}
	}
	for name, c := range map[string]struct {
		ask   string
		wrote func(n, nth int) string
		want  string
	}{
		"in capitals":                  {"I need every sku in capital letters, as JSON again:", func(n, _ int) string { return fmt.Sprintf("AB-%d", n) }, "AB-@"},
		"without the letters":          {"Remove the ab- from every sku and give me the JSON back:", func(n, _ int) string { return fmt.Sprint(n) }, "@"},
		"kept":                         {"Translate the names and give me the JSON back:", func(n, _ int) string { return fmt.Sprintf("ab-%d", n) }, "ab-@"},
		"one that went wrong":          {"Translate the names and give me the JSON back:", func(n, _ int) string { return strings.Replace(fmt.Sprintf("ab-%d", n), "105", "150", 1) }, "ab-@"},
		"numbers of the reply":         {"Translate the names and give me JSON with sku and name:", func(_, nth int) string { return fmt.Sprint(nth) }, "ab-@"},
		"letters that nobody took off": {"Translate the names and give me JSON with sku and name:", func(n, _ int) string { return fmt.Sprint(n) }, "ab-@"},
	} {
		if got := of(c.ask, c.wrote); got != row(c.want) {
			t.Errorf("%s: %s", name, got)
		}
	}
}
