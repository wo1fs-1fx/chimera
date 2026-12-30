package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A number of words is a limit only when the request makes it one. "At least 100 words" isn't, however a model has read it, nor is
// "about 100". Where it says no more than "100 words", a few more are no fault.
func TestAFewestOrAboutIsNoLimit(t *testing.T) {
	for say, most := range map[string]int{ // the longest text that's let through, 0 for any
		"at least 100 words":                        0,
		"100 words or more":                         0,
		"a minimum of 100 words":                    0,
		"min. 100 words":                            0,
		"100 words at least":                        0,
		"about 100 words":                           0,
		"around 100 words":                          0,
		"more than 100 words":                       0,
		"no fewer than 100 words":                   0,
		"not under 100 words":                       0,
		"mindestens 100 Wörter":                     0,
		"ungefähr 100 Wörter":                       0,
		"at most 100 words":                         105,
		"no more than 100 words":                    105,
		"not more than a hundred, so 100 words max": 105,
		"not over 100 words":                        105,
		"up to 100 words":                           105,
		"at most about 100 words":                   105,
		"80 to 100 words":                           105,
		"80-100 words":                              105,
		"100 words at most":                         105,
		"höchstens 100 Wörter":                      105,
		"nicht mehr als 100 Wörter":                 105,
		"100 words":                                 125,
		"100 words, and at least one joke":          125,
	} {
		p := madePile(t, "Write a text for each of these. Each has "+say+".\n\n"+lots(1, 9, "@. Product @\n"),
			`{"pile": true, "list": "A", "one": "product", "many": "products", "form": "text", "words": 100, "checks": [{"field": "", "most_words": 100}]}`)
		for _, n := range []int{105, 106, 125, 126, 300} {
			_, said := p.faults([]int{0}, map[int]pileAnswer{0: {text: strings.TrimSpace(strings.Repeat("word ", n))}}, &ruleWatch{})
			if goes := most > 0 && n > most; (len(said) > 0) != goes {
				t.Errorf("%q, and it has %d words: %q", say, n, said)
			}
		}
	}
	// The one who has to write "don't write more than" can say more between.
	for say, limit := range map[string]bool{"Don't make any of them longer than 100 words.": true, "They can't be more than 100 words.": true, "I got more than 100 words last time. Keep it short.": false} {
		if got, _ := saysWords(alikeText(say), 100); got != limit {
			t.Errorf("%q is a limit: %v", say, got)
		}
	}
}

// A field may hold several of the values that a request lists: "gluten, milk" is right in a table and in JSON, and so is none of
// them in a list. "Gluten, love" isn't.
func TestSeveralAllowedValuesAreRight(t *testing.T) {
	const more = `, "one": "dish", "many": "dishes", "words": 9, "fields": ["dish", "allergens"], "checks": [{"field": "allergens", "one_of": ["gluten", "milk", "eggs", "nuts", "on demand and paid"]}]}`
	dishes := " The allergens are those of gluten, milk, eggs, nuts, on demand and paid that it has.\n\n" + lots(1, 9, "@. Dish @ with flour and cream\n")
	for name, p := range map[string]*pile{
		"JSON":    madePile(t, `For each dish JSON like {"dish": 1, "allergens": ["milk"]}.`+dishes, `{"pile": true, "list": "A", "form": "objects"`+more),
		"a table": madePile(t, "A table with dish and allergens."+dishes, `{"pile": true, "list": "A", "form": "table"`+more),
	} {
		if len(p.rules) != 1 {
			t.Fatalf("%s: the rules are %+v", name, p.rules)
		}
		for value, right := range map[string]bool{`["gluten", "milk"]`: true, `"gluten, milk"`: true, `"Gluten and nuts"`: true, `"gluten / nuts"`: true, `"gluten<br>nuts"`: true, `"milk"`: true, `["milk"]`: true, `[]`: true, `"on demand and paid"`: true,
			`["gluten", "love"]`: false, `"gluten, love"`: false, `"flour"`: false, `""`: false} {
			got := p.read(`[{"#": 1, "dish": 1, "allergens": `+value+`}]`, []int{0}, false)
			if _, said := p.faults([]int{0}, got, &ruleWatch{}); (len(said) == 0) != right {
				t.Errorf("%s: of %s it says %q", name, value, said)
			}
		}
	}
}

// An amount as most of Europe writes it stays what it is, in the answers and in the sum, with its currency's name as well as its
// sign. Nothing is a 0, unless the request wants to tell the two apart.
func TestAmountsAreReadAsTheyAreMeant(t *testing.T) {
	for v, want := range map[string]string{`"12,50 €"`: "12.5", `"1.240,50"`: "1240.5", `"-3,5"`: "-3.5", `"−3,5"`: "-3.5", `"$1,240.50"`: "1240.5", `"1,240"`: "1240", `"12.50"`: "12.5", `"1,240,000"`: "1240000", `"1.240.000 €"`: "1240000",
		`"1 240,50 €"`: "1240.5", `"1'240.50 CHF"`: "1240.5", `"EUR 12,50"`: "12.5", `"15 %"`: "15", `"0,125"`: "0.125", `null`: "0", `""`: "0", `12.5`: "12.5", `"about 12"`: "", `"n/a"`: "", `"12 kg"`: "", `true`: ""} {
		if got, ok := asNumber(json.RawMessage(v)); string(got) != want || ok != (want != "") {
			t.Errorf("%s is %s, %v", v, got, ok)
		}
	}
	const says = `{"pile": true, "list": "A", "one": "bill", "many": "bills", "form": "%s", "fields": ["name", "amount"], "words": 9}`
	bills := madePile(t, "A table of these with name and amount:\n\n"+lots(1, 9, "- K@ owes us 12,50 €\n"), fmt.Sprintf(says, "table"))
	got := bills.read("["+strings.TrimSuffix(lots(1, 8, `{"#": @, "name": "K@", "amount": "12,50 €"},`), ",")+`,{"#": 9, "name": "K9", "amount": "1.240 €"}]`, []int{0, 1, 2, 3, 4, 5, 6, 7, 8}, false)
	if said := bills.counted(got); !strings.Contains(said, "amount: 9 of them above 0, 1,340 all together, the most 1,240 (Bill K9)") {
		t.Errorf("whoever writes the sum is told\n%s", said)
	}
	for ask, want := range map[string][3]string{
		"": {"0", "0", ""}, " The amount is null when nobody says it.": {"null", "null", ""}, " Leave the amount empty when nobody says it.": {"null", `""`, ""}, " When nobody says it, the amount is unknown.": {"0", "0", `"unknown"`},
	} {
		p := madePile(t, `JSON for each, like {"name": "Mia", "amount": 19.99}.`+ask+"\n\n"+lots(1, 9, "- K@ owes us money\n"), fmt.Sprintf(says, "objects"))
		for k, value := range []string{"null", `""`, `"unknown"`} {
			a := p.read(`[{"#": 1, "name": "K1", "amount": `+value+`}]`, []int{0}, false)[0]
			if text := `{"name": "K1", "amount": ` + want[k] + `}`; a.whole() != (want[k] != "") || a.whole() && a.text != text {
				t.Errorf("%q: %s is %s, %q", ask, value, a.text, a.broken)
			}
		}
	}
}

// What a text has to name it may name in any of the ways people write it, and what it would say in its own words, a date or a
// whole phrase, nobody holds it to.
func TestWhatATextNamesInItsOwnWay(t *testing.T) {
	p := madePile(t, "JSON for each, like {\"nr\": \"A-1\", \"what\": \"x\", \"reply\": \"y\"}. The reply names the what.\n\n"+lots(1, 9, "- Mail N@\n"),
		`{"pile": true, "list": "A", "one": "mail", "many": "mails", "form": "objects", "fields": ["nr", "what", "reply"], "words": 9, "checks": [{"field": "reply", "names": "what"}]}`)
	if len(p.rules) != 1 {
		t.Fatalf("the rules are %+v", p.rules)
	}
	for _, c := range []struct {
		what, reply string
		right       bool
	}{
		{`"A-17"`, "About A-17: yes.", true},
		{`"A-17"`, "About A-1: yes.", false},
		{`1240.5`, "You get $1,240.50.", true},
		{`1240.5`, "Sie bekommen 1.240,50 €.", true},
		{`1240.5`, "Vous recevrez 1 240,50 €.", true},
		{`"12,50 €"`, "You get €12.50 back.", true},
		{`"12,50 €"`, "You get €12.05 back.", false},
		{`12`, "You get 12 dollars.", true},
		{`"2026-03-14"`, "It comes on March 14.", true},
		{`"14.03.2026"`, "Es kommt am 14. März.", true},
		{`"the handle broke off after two days"`, "Sorry that its handle broke.", true},
		{`"Bergen"`, "We ship to Bergen.", true},
		{`"Bergen"`, "We ship to Oslo.", false},
		{`0`, "Sorry, no money.", true},
	} {
		got := p.read(`[{"#": 1, "nr": "N1", "what": `+c.what+`, "reply": `+plainJSON(c.reply)+`}]`, []int{0}, false)
		if _, said := p.faults([]int{0}, got, &ruleWatch{}); (len(said) == 0) != c.right {
			t.Errorf("%s in %q: %q", c.what, c.reply, said)
		}
	}
}

// A field that the request lets an answer go without isn't missed, and one that may be empty is right when it is.
func TestAFieldThatMayBeMissing(t *testing.T) {
	const says = `{"pile": true, "list": "A", "one": "note", "many": "notes", "form": "objects", "fields": ["name", "phone"], "words": 9, "checks": [{"field": "phone", "most_words": 3}]}`
	for ask, c := range map[string]struct{ missing, empty bool }{
		"":                                      {false, false},
		"Leave phone out when there's none.":    {false, false}, // it isn't said of a field in a way a program can be sure of
		"Leave it out when there's none.":       {true, false},
		"The phone is optional.":                {true, false},
		"The phone is empty when there's none.": {false, true},
	} {
		p := madePile(t, `JSON for each, like {"name": "Mia", "phone": "0151 1"}, with at most 3 words for the phone. `+ask+"\n\n"+lots(1, 9, "- N@ called\n"), says)
		for reply, right := range map[string]bool{`{"#": 1, "name": "N1"}`: c.missing, `{"#": 1, "name": "N1", "phone": ""}`: c.empty} {
			if _, said := p.faults([]int{0}, p.read("["+reply+"]", []int{0}, false), &ruleWatch{}); (len(said) == 0) != right {
				t.Errorf("%q: of %s it says %q", ask, reply, said)
			}
		}
	}
}

// Columns that are wanted with semicolons between them have some, whether the request says so or shows it.
func TestColumnsWithSemicolons(t *testing.T) {
	for ask, semicolons := range map[string]bool{
		"Make a CSV of these, separated by semicolons, with town and note.": true,
		"Make a CSV of these with ; between town and note, delimiter \";\"": true,
		"Make a CSV of these with the columns town;note.":                   true,
		"Eine CSV mit Strichpunkten, bitte: town und note.":                 true,
		"Make a CSV of these with town and note.":                           false,
		"Make a CSV of these with town and note; keep it short.":            false,
	} {
		want := "```csv\ntown,note\nTown 1,wet; cold\nTown 2,\"a, b\"\n```"
		if semicolons {
			want = "```csv\ntown;note\nTown 1;\"wet; cold\"\nTown 2;a, b\n```"
		}
		p := madePile(t, ask+"\n\n"+lots(1, 9, "Town @\n"), `{"pile": true, "list": "A", "one": "town", "many": "towns", "form": "csv", "fields": ["town", "note"], "words": 9}`)
		if s := p.join(p.read(`[{"#": 1, "town": "Town 1", "note": "wet; cold"}, {"#": 2, "town": "Town 2", "note": "a, b"}]`, []int{0, 1}, false)); s != want {
			t.Errorf("%s\n%s", ask, s)
		}
	}
}

// What's wanted for each of them is no part's to leave out, nor somebody's to write a second time about all: every part has it in
// the request. A total of each kind is about all.
func TestAWishForEachIsntAboutAll(t *testing.T) {
	for also, about := range map[string]bool{
		"Under each reply's heading put the customer's number.": false,
		"a signature under every answer":                        false,
		"unter jede Antwort die Kundennummer":                   false,
		"a line with the total of each kind":                    true,
		"how many there are of every kind":                      true,
		"a line that says which was hardest":                    true,
		"die Summe aller Beträge":                               true,
		"an introduction of two sentences":                      true,
	} {
		p := madePile(t, "Answer these.\n\n"+lots(1, 9, "@. What is @?\n")+"\n"+also+"\n", `{"pile": true, "list": "A", "one": "question", "many": "questions", "form": "text", "words": 20, "also": `+plainJSON(also)+`}`)
		if ask := pileMessages(p, []int{0, 1})[1].Content; (p.also != "") != about || strings.Contains(ask, "Leave out what's wanted about all") != about || !strings.Contains(ask, also) {
			t.Errorf("%q is about all: %v, and a part is asked\n%s", also, p.also != "", ask)
		}
	}
}
