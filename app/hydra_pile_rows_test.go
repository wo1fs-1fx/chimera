package main

import (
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
