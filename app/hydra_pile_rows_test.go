package main

import (
	"fmt"
	"strings"
	"testing"
)

// The rows of a CSV are its things, however they're saved: a single column, a title above the columns, an empty line between two
// rows, tabs or semicolons, line breaks and commas within the cells. Every row is a thing once, the columns' names are none, and
// what stands above them isn't lost. One that can be read line by line stays as it is.
func TestEveryRowOfAFileIsAThing(t *testing.T) {
	text := "\"I bought it on day @, I think.\n\nIt broke, sadly, on day @.\nBest, Mia\""
	cell := "I bought it on day 2, I think.<br><br>It broke, sadly, on day 2.<br>Best, Mia"
	for name, c := range map[string]struct {
		file, begins, second string
		things               int
		labels               string
	}{
		"one column with its name":       {"review\n" + lots(1, 10, text+"\n"), "| review |\n|---|\n", "| " + cell + " |", 10, "1 2 3 4 5 6 7 8 9 10"},
		"one column without":             {lots(1, 10, text+"\n"), "| Column 1 |\n|---|\n", "| " + cell + " |", 10, ""},
		"one column, a line each":        {"review\n" + lots(1, 10, "\"It broke, on day @.\"\n"), "| review |\n", "| It broke, on day 2. |", 10, ""},
		"with semicolons":                {"id;review\n" + lots(11, 20, "@;"+text+"\n"), "| id | review |\n|---|---|\n", "| 12 | " + strings.ReplaceAll(cell, "day 2", "day 12") + " |", 10, "11 12 13 14 15 16 17 18 19 20"},
		"with tabs":                      {"id\treview\n" + lots(11, 20, "@\t"+text+"\n"), "| id | review |\n|---|---|\n", "| 12 | " + strings.ReplaceAll(cell, "day 2", "day 12") + " |", 10, ""},
		"a title above them":             {"Reviews of March\n\nid,review\n" + lots(1, 10, "@,"+text+"\n"), "Reviews of March\n\n| id | review |\n", "| 2 | " + cell + " |", 10, ""},
		"a title with a comma":           {"Reviews, March 2026\nid,review\n" + lots(1, 10, "@,"+text+"\n"), "Reviews March 2026\n\n| id | review |\n", "| 2 | " + cell + " |", 10, ""},
		"a title and one line each":      {"Customers\nid,name,city\n" + lots(1, 10, "@,Mia @,Bonn\n"), "Customers\n\n| id | name | city |\n", "| 2 | Mia 2 | Bonn |", 10, ""},
		"an empty line between":          {"id,name\n" + lots(1, 5, "@,Mia @\n") + "\n" + lots(6, 10, "@,Mia @\n"), "| id | name |\n", "| 2 | Mia 2 |", 10, ""},
		"one with a cell missing":        {"id,name,note\n" + lots(1, 9, "@,Mia @,\"a\nb\"\n") + "10,Mia 10\n", "| id | name | note |\n", "| 2 | Mia 2 | a<br>b |", 10, ""},
		"names without a number":         {"name,city\nMia,Bonn\nBen,Graz\nEva,Bern\nTom,Rom\nIda,Ulm\nJon,Linz\nKim,Wien\nLeo,Kiel\nPia,\"Bad\nEms\"\n", "| name | city |\n", "| Ben | Graz |", 9, ""},
		"no names, and no number either": {"Mia,Bonn\nBen,Graz\nEva,Bern\nTom,Rom\nIda,Ulm\nJon,Linz\nKim,Wien\nLeo,Kiel\nPia,\"Bad\nEms\"\n", "| Column 1 | Column 2 |\n", "| Ben | Graz |", 9, ""},
	} {
		got := longCells(c.file)
		if !strings.HasPrefix(got, c.begins) {
			t.Errorf("%s: it begins %q", name, got[:min(len(got), 120)])
			continue
		}
		lists := listsIn(got)
		if len(lists) != 1 || len(lists[0].Items) != c.things {
			t.Errorf("%s: %s", name, listsSaid(got))
			continue
		}
		if it := lists[0].Items[1]; got[it.From:it.To] != c.second {
			t.Errorf("%s: the second is\n%q, want\n%q", name, got[it.From:it.To], c.second)
		}
		if p := madePile(t, "Answer each.\n\n"+got, saysText("review")); c.labels != "" && labelsOf(p) != c.labels {
			t.Errorf("%s: they go by %s", name, labelsOf(p))
		}
	}
	// A last row that adds up the others is none of them, and everybody can read it.
	for name, goal := range map[string]string{
		"a table": "Write to each.\n\n| No. | Name | Owes |\n|---|---|---|\n" + lots(1, 9, "| @. | Mia | 3.00 |\n") + "| **Total** | | 27.00 |\n",
		"lines":   "Write to each.\n\nno,name,owes\n" + lots(1, 9, "@.,Mia,3.00\n") + ",Total,27.00\n",
	} {
		if p := madePile(t, goal, saysText("customer")); labelsOf(p) != "1 2 3 4 5 6 7 8 9" || !strings.Contains(p.common, "27.00") {
			t.Errorf("%s with a total: they go by %s, and every part gets\n%s", name, labelsOf(p), p.common)
		}
	}
	for name, file := range map[string]string{
		"a line each":              "id,name\n" + lots(1, 10, "@,Mia @\n"),
		"with commas in quotes":    "id,name\n" + lots(1, 10, "@,\"Berg, Mia @\"\n"),
		"one column with no quote": "name\n" + lots(1, 10, "Mia @\n"),
		"the first has no comma":   "Paris\nRome, Italy\nBern, Switzerland\nGraz, Austria\nGhent, Belgium\nPorto, Portugal\nTurku, Finland\nSplit, Croatia\nUlm, Germany\n",
	} {
		if got := longCells(file); got != "" {
			t.Errorf("%s: it was written again as\n%s", name, got)
		}
	}
}

// Lines that are rows go by what stands in their cells: the columns' names are none of the things, also when a cell has commas or
// nobody has a number, a title above them isn't one either, and the ids are the rows' own.
func TestLinesThatAreRows(t *testing.T) {
	for name, c := range map[string]struct {
		goal, head, labels string
	}{
		"cells with commas":   {"Write to each:\n\nid,name\n" + lots(31, 40, "@,\"Berg, Mia\"\n"), "id,name", "31 32 33 34 35 36 37 38 39 40"},
		"nobody has a number": {"Write to each:\n\nname;city\nMia;Bonn\nBen;Graz\nEva;Bern\nTom;Rom\nIda;Ulm\nJon;Linz\nKim;Wien\nLeo;Kiel\n", "name;city", "1 2 3 4 5 6 7 8"},
		"a title above them":  {"Write to each.\n\nCustomers of March\nid;name\n" + lots(31, 40, "@;Mia\n"), "id;name", "31 32 33 34 35 36 37 38 39 40"},
		"no names of columns": {"Write to each:\n\nMia, Bonn\nBen, Graz\nEva, Bern\nTom, Rom\nIda, Ulm\nJon, Linz\nKim, Wien\nLeo, Kiel\n", "", "1 2 3 4 5 6 7 8"},
	} {
		p := madePile(t, c.goal, saysText("customer"))
		if p.head != c.head || labelsOf(p) != c.labels {
			t.Errorf("%s: above them %q, and they go by %s", name, p.head, labelsOf(p))
		}
		if c.head != "" && strings.Contains(pileMessages(p, []int{0})[1].Content, "\n["+p.label(0)+"] "+c.head) {
			t.Errorf("%s: the columns' names are the first of them", name)
		}
	}
}

// Rows with line breaks that are pasted into the message stand in a table before anybody counts them, and what's around them
// stays as it was. Where a quote is never closed nobody can cut them, so there's no list.
func TestRowsPastedIntoTheMessage(t *testing.T) {
	text := "\"I bought it on day @.\n\nIt broke, on day @.\"\n"
	row := "| 2 | Ana | I bought it on day 2.<br><br>It broke, on day 2. |"
	for name, c := range map[string]struct{ goal, begins, ends string }{
		"below a line":    {"Answer each review.\n\nid,name,review\n" + lots(1, 10, "@,Ana,"+text) + "\nIn French, please.", "Answer each review.\n\n| id | name | review |\n", "\n\nIn French, please."},
		"below its order": {"Answer each of these reviews:\nid,name,review\n" + lots(1, 10, "@,Ana,"+text), "Answer each of these reviews:\n| id | name | review |\n", "day 10. |\n"},
		"in a block":      {"Answer each.\n```csv\nid,name,review\n" + lots(1, 10, "@,Ana,"+text) + "```\nIn French.", "Answer each.\n```csv\n| id | name | review |\n", "\n```\nIn French."},
	} {
		got := rowsOnLines(c.goal)
		lists := listsIn(got)
		if !strings.HasPrefix(got, c.begins) || !strings.HasSuffix(got, c.ends) || len(lists) != 1 || len(lists[0].Items) != 10 {
			t.Errorf("%s: %s\n%s", name, listsSaid(got), got)
			continue
		}
		if it := lists[0].Items[1]; got[it.From:it.To] != row {
			t.Errorf("%s: the second is %q", name, got[it.From:it.To])
		}
	}
	for name, goal := range map[string]string{
		"a mail with a quote": "Answer them.\n\n" + lots(1, 9, "Mail @\nHe said:\n\"It's broken,\nand I don't care.\"\n\n"),
		"inches":              "A line for each:\n\n" + lots(1, 9, "- Acme @, 24\" wide\n"),
		"a list":              pileMails(12),
		"a text":              "Answer them.\n\n" + lots(1, 9, "Mail @\nWe went there in May,\nall of us, and it was fine,\nuntil he said, \"it's closed,\nand it stays closed\" and left.\nThat was the first day,\nand on the second one,\nwhen it rained, we came again,\nand nobody was there,\nso we went home.\n\n"),
	} {
		if got := rowsOnLines(goal); got != goal {
			t.Errorf("%s: it was changed to\n%s", name, got)
		}
		if len(listsIn(goal)) == 0 {
			t.Errorf("%s: it has no list any more", name)
		}
	}
	open := "Answer each review.\n\nid,name,review\n" + lots(1, 10, "@,Ana,"+text) + "11,Ana,\"I bought it, and"
	if got := rowsOnLines(open); got != open || len(listsIn(open)) > 0 {
		t.Errorf("a quote that's never closed: %s", listsSaid(got))
	}
}

// Somebody whose job has a word in it that columns are called by, "David Reed, Customer Support", names no columns, and those above him are
// no title: four of fourteen colleagues got no text, and nobody was told. A row does when its first cell and more than half of them are such words.
// The labels of a form have a colon each and are things all the same.
func TestAColleagueNamesNoColumns(t *testing.T) {
	jobs := strings.Split("Designer,Developer,Nurse,Customer Support,Driver,Product Manager,Teacher,Baker,Lawyer,Pilot,Farmer,Tailor,Painter,Clerk", ",")
	people := func(mark string) string {
		var all []string
		for i, who := range somePeople {
			all = append(all, who+mark+jobs[i])
		}
		return strings.Join(all, "\n") + "\n"
	}
	inFile := func(name, words string) string {
		return "Write a text for each of these.\n\nThe attached file " + name + ":\n~~~csv\n" + strings.TrimRight(firstOf(longCells(words), words), "\n") + "\n~~~"
	}
	for name, c := range map[string]struct {
		goal, head string
		n          int
		first      string
	}{
		"names and jobs":               {"Write a text for each of these:\n\n" + people(", "), "", 14, "Anna Keller, Designer"},
		"the first with two words":     {"Write a text for each of these:\n\nMia Berg, Product Manager, Customer Support\n" + ofEach("\n", "NN, Baker, CC"), "", 15, "Mia Berg, Product Manager, Customer Support"},
		"in a file":                    {inFile("people.csv", people(";")), "", 14, "Anna Keller;Designer"},
		"with three columns":           {"Write a text for each of these:\n\n" + ofEach("\n", "NN, Product Manager, Customer Support"), "", 14, "Anna Keller, Product Manager, Customer Support"},
		"with their columns":           {inFile("people.csv", "Name;Job\n"+people(";")), "Name;Job", 14, "Anna Keller;Designer"},
		"with their columns twice":     {inFile("people.csv", "Name;Job\n"+strings.Replace(people(";"), "Finn Park", "Name;Job\nFinn Park", 1)), "Name;Job", 15, "Anna Keller;Designer"},
		"in other words":               {inFile("people.csv", "Mitarbeiter;Einsatzort\n"+people(";")), "", 15, "Mitarbeiter;Einsatzort"},
		"a title above the columns":    {"Write a text for each of these:\n\nCustomers, new ones\nname,city\n" + ofEach("\n", "NN,CC"), "name,city", 14, "Anna Keller,Bonn"},
		"two lines of columns":         {inFile("open.csv", "Kunde;;Rechnung;\nNr.;Name;Betrag;Fällig\n"+ofEach("\n", "QQ;NN;12,50;@.3.")), "", 14, "4711"},
		"empty columns at the end":     {"Write a text for each of these:\n\nname;city;;\n" + ofEach("\n", "NN;CC;;"), "name;city;;", 14, "Anna Keller;Bonn;;"},
		"towns and what they're known": {"Write a text for each of these.\n\nParis, city of light\nRome, eternal\nBern, bears\nGraz, clock tower\nGhent, canals\nPorto, wine\nTurku, castle\nUlm, minster\nSplit, palace", "", 9, "Paris, city of light"},
		"books":                        {"Write a text for each of these.\n\nWinter Light, Anna Keller\nThe Longest Day, Ben Lund\nStones, Carla Moss\nThe Mill, David Reed\nHarbor, Eva Hill\nSalt, Finn Park\nThe Clock, Greta Hahn\nRain, Hannes Wolf", "", 8, "Winter Light, Anna Keller"},
		"pairs of words":               {"Write a sentence with each of these.\n\nStadt; city\nPreis; price\nHaus; house\nBaum; tree\nBrot; bread\nFluss; river\nMilch; milk\nVogel; bird", "", 8, "Stadt; city"},
		"labels of a form":             {"Translate each of these labels.\n\nFirst name:\nLast name:\nStreet:\nTown:\nPhone:\nSize:\nPassword:\nComment:\nSave\nCancel", "", 10, "First name:"},
		"labels right below the order": {"Translate each of these labels:\nFirst name:\nLast name:\nStreet:\nTown:\nPhone:\nSize:\nPassword:\nComment:\nSave\nCancel", "", 10, "First name:"},
		"two lines of an order":        {"Write a card to each of these.\nMind the names.\nThe guests:\n" + ofEach("\n", "NN"), "", 14, "Anna Keller"},
	} {
		p, why := hydraPile(c.goal, "A", "thing", "", "")
		if p == nil {
			t.Errorf("%s: %s", name, why)
			continue
		}
		if len(p.things) != c.n || !strings.Contains(p.things[0].text, c.first) || c.head != "" && p.head != c.head || p.took != "" {
			t.Errorf("%s: %d things, the first %q, above them %q, and it says %q", name, len(p.things), p.things[0].text, p.head, p.took)
		}
	}
}

// Rows that are none of the things are left out wherever they stand, and the others keep their own numbers: sums, a date below them, groups
// between them. "As of Dec 29" and "Total" got a letter each, and customer 4711 was "Customer 1". Those after a group's row are told of
// it. A row with only a name may be somebody, and a text that goes on is no heading.
func TestARowThatIsNoThing(t *testing.T) {
	rows := func(from, to int) (s string) {
		for i := from; i <= to; i++ {
			s += fmt.Sprintf("%d;%s;%s;%d,50\n", 4711+i, somePeople[i], someTowns[i], 12+i)
		}
		return s
	}
	const head = "Nr.;Name;Ort;Betrag\n"
	for name, c := range map[string]struct {
		file   string
		n      int
		labels string // of the first and the last
		told   string // to whoever does the tenth
	}{
		"a sum and a date below":    {"Offene Posten;;;\n;;;\n" + head + rows(0, 13) + ";;Summe;259,00\n;;;\nStand: 29.12.2026;;;\n", 14, "4711 4724", ""},
		"only a date below":         {head + rows(0, 13) + ";;;\n29.12.2026;;;\n", 14, "4711 4724", ""},
		"sums between":              {head + rows(0, 6) + ";Zwischensumme;;1.362,60\n" + rows(7, 13) + ";Summe;;2.000,00\n", 14, "4711 4724", "Zwischensumme"},
		"groups":                    {head + "Deutschland;;;\n" + rows(0, 6) + "Österreich;;;\n" + rows(7, 13), 14, "4711 4724", "Österreich"},
		"names above their rows":    {"Ware;Preis\n" + ofEach("\n", "**CC**;\ngreen;@"), 28, "1 28", ""},
		"only a name":               {"Name;Ort;Telefon\n" + strings.Replace(ofEach("\n", "NN;CC;0151 @"), "Eva Hill;Linz;0151 5", "Eva Hill;;", 1), 14, "1 14", ""},
		"only a number":             {head + strings.Replace(rows(0, 13), "4715;Eva Hill;Linz;16,50", "4715;;;", 1), 14, "4711 4724", ""},
		"a sentence of its own":     {"id,note\n" + strings.Replace(ofEach("\n", "QQ,\"TT, and it's CC\""), "4719,", "Nobody answers me.\n4719,", 1), 15, "4711 4737", ""},
		"a text goes on in the row": {"id,note\n" + strings.Replace(ofEach("\n", "QQ,\"TT, and it's CC\""), "4719,", "and nobody answers me\n4719,", 1), 15, "4711 4737", ""},
	} {
		goal := "Write to each of these customers.\n\nThe attached file open.csv:\n~~~csv\n" + strings.TrimRight(c.file, "\n") + "\n~~~"
		if table := longCells(c.file); table != "" {
			goal = "Write to each of these customers.\n\nThe attached file open.csv:\n~~~markdown\n" + strings.TrimRight(table, "\n") + "\n~~~"
		}
		p, why := hydraPile(goal, "A", "customer", "", "")
		if p == nil {
			t.Errorf("%s: %s", name, why)
			continue
		}
		last := len(p.things) - 1
		if ask := pileMessages(p, []int{9})[1].Content; len(p.things) != c.n || p.label(0)+" "+p.label(last) != c.labels || strings.Contains(ask, "the request has these lines") != (c.told != "") || !strings.Contains(ask, c.told) {
			t.Errorf("%s: %d things, from %s to %s, the last %q. The tenth is asked\n%s", name, len(p.things), p.label(0), p.label(last), p.things[last].text, ask)
		}
	}
}
