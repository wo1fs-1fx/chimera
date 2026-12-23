package main

import (
	"slices"
	"strings"
	"testing"
)

// A search that finds nothing gives a model in Ollama what comes closest, by the words without their endings and by
// files' names, and says how to look past the chat's folder. An engine's says what it always said.
func TestASearchThatFindsNothingSaysWhatComesClosest(t *testing.T) {
	for in, want := range map[string]string{
		"grocery": "grocer", "Groceries": "grocer", "grocery spending in November": "grocer spend november", "the wifi password": "wifi password",
		"insurance": "insuranc", "to be": "", "bees": "bees", "2,389.50": "389",
	} {
		if got := strings.Join(nearWords(in), " "); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}

	b := newDeskBench(t)
	b.answer = "chat"
	b.put("Documents/Chimera/My chat/expenses.csv", "date,what,amount\n2026-11-02,groceries,41.35\n2026-11-03,bus,2.80\n2026-11-05,groceries,18.90\n")
	b.put("Documents/Chimera/My chat/insurance.txt", "Renews on 14 February.\n")
	b.put("Documents/Chimera/My chat/plan.md", "Buy bread in November.\nGroceries on Friday, in November.\n")
	b.put("Documents/Bills/november.txt", "Groceries: 60.\n")
	search := func(args string) string {
		t.Helper()
		res, _, bad, _ := b.call("search_files", args)
		if bad {
			t.Fatalf("%s: %s", args, res)
		}
		return res
	}
	if res := search(`{"text": "grocery"}`); res != `No line in this chat's folder has "grocery" (4 text files searched).` {
		t.Errorf("an engine's: %s", res)
	}
	b.ts.inOllama = true
	res := search(`{"text": "grocery"}`)
	for _, want := range []string{`No line in this chat's folder has "grocery" (4 text files searched). These lines come closest:`, "\nexpenses.csv:2: 2026-11-02,groceries,41.35\nexpenses.csv:4: 2026-11-05,groceries,18.90\nplan.md:2: ",
		`look in their other folders next: call search_files with path "~/Documents" and text "grocery". Don't ask the person first: Chimera does.]`} {
		if !strings.Contains(res, want) {
			t.Errorf("nothing of %q in: %s", want, res)
		}
	}
	// The lines with the most of its words, and no others.
	if res = search(`{"text": "grocery list for November"}`); !strings.Contains(res, "come closest:\nplan.md:2: Groceries on Friday, in November.\n[Chimera:") {
		t.Errorf("several words: %s", res)
	}
	if res = search(`{"text": "insurance"}`); !strings.HasSuffix(res, " In a file's name: `insurance.txt`.\n[Chimera: next, call read_file with path \"insurance.txt\".]") {
		t.Errorf("by name: %s", res)
	}
	if res = search(`{"text": "zebra"}`); strings.Contains(res, "closest") || strings.Contains(res, "In a file's name") || !strings.Contains(res, "(4 text files searched). The folder holds `expenses.csv`, `insurance.txt`, `notes.md`, `plan.md`.\n[Chimera: ") {
		t.Errorf("nothing close: %s", res)
	}
	if res = search(`{"text": "Plan.md"}`); res != "No line in this chat's folder has \"Plan.md\" (4 text files searched). It's the name of a file there: call read_file with path \"plan.md\"." {
		t.Errorf("a file's name: %s", res)
	}
	if res = search(`{"text": "groc.ry", "regex": true}`); strings.Contains(res, "closest") {
		t.Errorf("a pattern: %s", res)
	}
	if res = search(`{"text": "grocery", "path": "plan.md"}`); strings.Contains(res, "closest") {
		t.Errorf("one file: %s", res)
	}
	// Past the chat's folder too, with the one question a search asks. Nothing closed is named.
	b.put("Documents/Bills/.env", "GROCERY=1\n")
	b.asks = nil
	if res = search(`{"text": "grocery", "path": "~/Documents/Bills"}`); !strings.Contains(res, "closest:\n~/Documents/Bills/november.txt:1: Groceries: 60.") || strings.Contains(res, ".env") || strings.Contains(res, "[Chimera:") || len(b.asks) != 1 {
		t.Errorf("elsewhere (%d questions): %s", len(b.asks), res)
	}
	if res = search(`{"text": "zebra", "path": "~/Documents/Bills"}`); strings.Contains(res, "The folder holds") || !strings.Contains(res, `call list_files with path "~" and name "zebra".]`) {
		t.Errorf("nothing close elsewhere: %s", res)
	}
	// What it finds is given as it always was.
	if res = search(`{"text": "groceries,41"}`); !strings.HasPrefix(res, `1 match for "groceries,41" in 1 file:`) {
		t.Errorf("a match: %s", res)
	}

	// The whole home folder is too much at once: Documents are searched, once the person says so.
	b.asks = nil
	for _, p := range []string{"~", "~/", b.home, "/Users"} {
		if res = search(`{"text": "groceries", "path": "` + p + `"}`); !strings.HasPrefix(res, "The whole home folder is too much at once, so `~/Documents` was searched. 4 matches") || len(b.asks) != 1 || b.asks[0].Title != "Let Fake Flash look in Documents?" {
			t.Errorf("%s (%d questions): %s", p, len(b.asks), res)
		}
	}
	b.ts.inOllama = false
	if res, _, bad, _ := b.call("search_files", `{"text": "groceries", "path": "~"}`); !bad || !strings.Contains(res, "is too much at once") {
		t.Errorf("an engine's: %s", res)
	}
	if slices.Contains(nearWords("where is my lease"), "where") {
		t.Error("small words are looked for")
	}
}
