package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// "At least" has many ways to be said, also with the most right behind it, or a letter with dots at its beginning.
func TestAFewestInOtherWords(t *testing.T) {
	for say, is := range map[string][2]bool{ // of the 100: a limit, and outright
		"minimum length 100 words": {}, "≥ 100 words": {}, ">= 100 words": {}, "> 100 words": {}, "from 100 words": {}, "100 words long at least": {}, "über 100 Wörter": {}, "ab 100 Wörter": {}, "minimum 100 words, maximum 180 words": {}, "100 words at least, 180 at most": {},
		"nicht über 100 Wörter": {true, true}, "100 words long at most": {true, true}, "maximum 100 words, minimum 50 words": {true, true}, "100 words max.": {true, true}, "≤ 100 words": {true, true}, "80 to 100 words": {true, true}, "a text of 100 words": {true, false},
	} {
		if limit, outright := saysWords(alikeText(say), 100); limit != is[0] || outright != is[1] {
			t.Errorf("%q is a limit: %v, outright: %v", say, limit, outright)
		}
	}
	if limit, outright := saysWords(alikeText("minimum 100 words, maximum 180 words"), 180); !limit || !outright {
		t.Error("the most of the two is none")
	}
}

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

// None of the values is right as well where a field holds several: plain rice has no allergens, and a model that was told to name one
// gave in (Dec 29 2026). A cell that's empty may only have been forgotten, so that's asked about, and a decision has to be one of them.
func TestNoneOfTheValuesIsRightWhereSeveralAre(t *testing.T) {
	for _, form := range []string{"table", "objects"} {
		for field, c := range map[string]struct {
			values string
			none   bool
		}{"allergens": {"gluten, milk, eggs, nuts", true}, "Tags": {"new, sale, last one", true}, "Themen": {"Preis, Versand", true}, "decision": {"refund, replace, reject", false}, "status": {"open, closed", false}} {
			var values []string
			for _, v := range strings.Split(c.values, ", ") {
				values = append(values, plainJSON(v))
			}
			p := madePile(t, "Make a "+map[string]string{"table": "table", "objects": "JSON list"}[form]+" of these with the columns name and "+field+" ("+c.values+").\n\n"+lots(1, 9, "@. Plain rice @\n"),
				fmt.Sprintf(`{"pile": true, "list": "A", "one": "dish", "many": "dishes", "form": %q, "fields": ["name", %q], "words": 5, "checks": [{"field": %q, "one_of": [%s]}]}`, form, field, field, strings.Join(values, ", ")))
			if len(p.rules) != 1 {
				t.Fatalf("%s: the rules are %+v", field, p.rules)
			}
			for value, right := range map[string]bool{`"none"`: c.none, `"None"`: c.none, `["none"]`: c.none, `"-"`: c.none, `"n/a"`: c.none, `"none of them"`: c.none, `"keine"`: c.none, `"no ` + field + `"`: c.none, `""`: false, `"no idea"`: false, values[0]: true} {
				_, said := p.faults([]int{0}, p.read(fmt.Sprintf(`[{"#": 1, "name": "Plain rice", %q: %s}]`, field, value), []int{0}, false), &ruleWatch{})
				if (len(said) == 0) != right {
					t.Errorf("%s, %s: of %s it says %q", form, field, value, said)
				}
				if len(said) > 0 && strings.HasSuffix(said[0], c.values+", or none of them.") != c.none {
					t.Errorf("%s, %s: its model is told %q", form, field, said)
				}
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

// Three digits behind a comma are no thousands where the request's amounts have commas before their cents: 41,250 liters at 1,759 €, in
// whatever way their currency is said. The total was a thousand times too big (Dec 29 2026). Elsewhere they are.
func TestThreeDigitsBehindAComma(t *testing.T) {
	const says = `{"pile": true, "list": "A", "one": "bill", "many": "bills", "form": "table", "fields": ["name", "liters", "price"], "words": 9}`
	german := madePile(t, "Eine Tabelle mit Name, Litern und Preis.\n\n"+lots(1, 9, "- Acme @: 41,250 Liter zu 1,759 €, zusammen 72,56 €\n"), says)
	english := madePile(t, "A table with name, liters and price.\n\n"+lots(1, 9, "- Acme @: 41,250 liters, $72,559.50 all together\n"), says)
	for v, want := range map[string][2]string{`"1,759 €"`: {"1.759", "1759"}, `"1,759 EUR"`: {"1.759", "1759"}, `"41,250"`: {"41.25", "41250"}, `"1.041,250"`: {"1041.25", ""}, `"0,375"`: {"0.375", "0.375"}, `"72,56 €"`: {"72.56", "72.56"},
		`"1.240,50 €"`: {"1240.5", "1240.5"}, `1.759`: {"1.759", "1.759"}, `"-1,759"`: {"-1.759", "-1759"}} {
		for k, p := range []*pile{german, english} {
			if got, _ := p.asNumber(json.RawMessage(v)); string(got) != want[k] && want[k] != "" {
				t.Errorf("%s is %s, want %s", v, got, want[k])
			}
		}
	}
	got := german.read("["+strings.TrimSuffix(lots(1, 9, `{"#": @, "name": "Acme @", "liters": "41,250", "price": "1,759 €"},`), ",")+"]", []int{0, 1, 2, 3, 4, 5, 6, 7, 8}, false)
	if said := german.counted(got); !strings.Contains(said, "- liters: 9 of them above 0, 371.25 all together, the most 41.25 (") {
		t.Errorf("whoever writes the sum is told\n%s", said)
	}
}

// "1.240 EUR" is as much as "1.240 €": with its currency's name behind it, it was a dollar and a quarter (Dec 29 2026).
func TestAmountsWithTheirCurrencysName(t *testing.T) {
	p := madePile(t, "A table of these with name and amount:\n\n"+lots(1, 9, "- K@ owes us 12,50 EUR\n"), `{"pile": true, "list": "A", "one": "bill", "many": "bills", "form": "table", "fields": ["name", "amount"], "words": 9}`)
	for v, want := range map[string]string{"1.240 €": "1240", "1.240 EUR": "1240", "1.240 Euro": "1240", "EUR 1.240": "1240", "€ 1.240": "1240", "12,50 EUR": "12.5", "1.240,50 Euro": "1240.5", "1.24 EUR": "1.24"} {
		if got, _ := p.asNumber(json.RawMessage(plainJSON(v))); string(got) != want {
			t.Errorf("%s is %s, want %s", v, got, want)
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

// What a request lets one field be, missing, empty or null, it doesn't let the others be, and a shop's "Money goes back only if they ask
// for it" says nothing of a field. Replies that were gone stood in the result without a word (Dec 29 2026). What's said of all fields,
// or of the one before, holds for those.
func TestWhatOneFieldMayBeTheOthersMayNot(t *testing.T) {
	const (
		form = `JSON for each, like {"name": "Mia", "phone": "0151 1", "price": 12.50, "reply": "…"}, with at most 4 words for the phone and at most 40 words for the reply.` + "\n"
		says = `{"pile": true, "list": "A", "one": "note", "many": "notes", "form": "objects", "fields": ["name", "phone", "price", "reply"], "words": 30, "checks": [{"field": "reply", "most_words": 40}, {"field": "phone", "most_words": 4}]}`
	)
	with := func(ask string) *pile {
		return madePile(t, form+ask+"\n\n"+lots(1, 9, "## Note @\n\nN@ called about the lamp.\n\n"), says)
	}
	faults := func(p *pile, field, value string) []string {
		var all []string
		for _, f := range [][2]string{{"name", `"N1"`}, {"phone", `"0151 1"`}, {"price", "12.5"}, {"reply", `"It's on its way."`}} {
			if f[0] == field {
				f[1] = value
			}
			if f[1] != "" {
				all = append(all, plainJSON(f[0])+": "+f[1])
			}
		}
		_, said := p.faults([]int{0}, p.read(`[{"#": 1, `+strings.Join(all, ", ")+"}]", []int{0}, false), &ruleWatch{})
		return said
	}
	type may struct{ phoneMissing, replyMissing, phoneEmpty, replyEmpty bool }
	for ask, c := range map[string]may{
		"": {},
		"Money goes back only if they ask for it.":                         {},
		"Never omit a field.":                                              {},
		"Don't leave any field out.":                                       {},
		"Shipping insurance is optional.":                                  {},
		"If the box was empty, we send a new one.":                         {},
		"The reply must not be empty.":                                     {},
		"Name the price in the reply only if there is one.":                {},
		"Omit their address in the reply.":                                 {},
		"In the reply, leave out what isn't known.":                        {},
		"In the reply, put a blank line between the paragraphs.":           {},
		`- "phone": the number; "" when there's none`:                      {phoneEmpty: true},
		`- "phone": the number that the reply names; "" when there's none`: {phoneEmpty: true},
		"- phone: the number\n  Leave it empty when there's none.":         {phoneEmpty: true},
		"- phone: only if they gave one":                                   {phoneMissing: true},
		"The phone is optional.":                                           {phoneMissing: true},
		"The phone is their number. Leave it out when there's none.":       {phoneMissing: true},
		"Leave out what isn't known.":                                      {phoneMissing: true, replyMissing: true},
		"Omit fields that nobody says.":                                    {phoneMissing: true, replyMissing: true},
		`Use "" where nobody says it.`:                                     {phoneEmpty: true, replyEmpty: true},
		"Leave unknown fields empty.":                                      {phoneEmpty: true, replyEmpty: true},
	} {
		p := with(ask)
		if len(p.rules) != 2 {
			t.Fatalf("%q: the rules are %+v", ask, p.rules)
		}
		if got := (may{len(faults(p, "phone", "")) == 0, len(faults(p, "reply", "")) == 0, len(faults(p, "phone", `""`)) == 0, len(faults(p, "reply", `""`)) == 0}); got != c {
			t.Errorf("%q: %+v, want %+v", ask, got, c)
		}
	}
	for ask, want := range map[string]string{ // what a price is that's null, "", "none" or "unknown"; "-" goes back
		"": "0 0 - -", `- "price": what they pay; 0 when none`: "0 0 0 -", `- "phone": the number; "" when none`: "0 0 - -", "Use null where nobody says it.": "null null - -",
		"The price is null when nobody says it.": "null null - -", "The price is unknown when nobody says it.": `0 0 - "unknown"`, `The price is "" when nobody says it.`: `null "" - -`,
	} {
		p, got := with(ask), []string{}
		for _, v := range []string{"null", `""`, `"none"`, `"unknown"`} {
			a := p.read(`[{"#": 1, "name": "N1", "phone": "0151 1", "price": `+v+`, "reply": "Yes."}]`, []int{0}, false)[0]
			got = append(got, map[bool]string{true: string(a.fields["price"]), false: "-"}[a.whole()])
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: %s, want %s", ask, strings.Join(got, " "), want)
		}
	}
	// What was said before in the chat counts for an empty one, too.
	p, _ := newPile("Earlier: leave the phone empty when there's none.\n", form+"\n"+lots(1, 9, "## Note @\n\nN@ called.\n\n"), listsIn(form+"\n"+lots(1, 9, "## Note @\n\nN@ called.\n\n")), 0, func() pileSays { s, _ := readPileSays(says); return s }())
	if len(faults(p, "phone", `""`)) > 0 || len(faults(p, "reply", `""`)) == 0 {
		t.Errorf("said before: %q, %q", faults(p, "phone", `""`), faults(p, "reply", `""`))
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

// A reply that's nothing but the "…" of the request's own example is none (Dec 29 2026: it stood in the result as if it were).
func TestThreeDotsAreNoReply(t *testing.T) {
	p := madePile(t, "At most 80 words a reply.\n"+pileMails(20), `{"pile": true, "list": "C", "one": "mail", "many": "mails", "form": "objects", "fields": ["mail", "order", "case", "refund", "reply"], "words": 60, "checks": [{"field": "reply", "most_words": 80}]}`)
	for reply, right := range map[string]bool{"…": false, "...": false, "": false, " - ": false, "Yes.": true, "OK…": true} {
		_, said := p.faults([]int{4}, p.read("["+mail(5, "About A-005: yes.", reply)+"]", []int{4}, false), &ruleWatch{})
		if (len(said) == 0) != right || !right && said[0] != `Mail 5: "reply" is empty.` {
			t.Errorf("%q: %q", reply, said)
		}
	}
}

// What stands between the columns is said in more ways than "separated by semicolons", and a wish about the texts in them says nothing
// of it.
func TestSemicolonsInOtherWords(t *testing.T) {
	for ask, want := range map[string]string{"Use ; as the separator.": ";", `Put ";" between the columns.`: ";", "Trennzeichen: ;": ";", "No semicolons in the notes, please.": ",", "Don't use semicolons in the texts.": ",", "Keine Strichpunkte in den Texten.": ",", "Keep it short; no jokes.": ","} {
		p := madePile(t, "Make a CSV of these with town and note. "+ask+"\n\n"+lots(1, 9, "Town @\n"), `{"pile": true, "list": "A", "one": "town", "many": "towns", "form": "csv", "fields": ["town", "note"], "words": 9}`)
		if got := p.csvMark(); got != want {
			t.Errorf("%q: the columns have %q between them", ask, got)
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

// A wish with "each" or "every" in it is one for all of them when it stands once, at the end or as a list of its own: with nobody asked to
// write it, a table with each mail's topic was lost without a word (Dec 29 2026). The person's own sentence says so as well as the
// model's.
func TestAWishForAllOfThemWithEachInIt(t *testing.T) {
	for also, about := range map[string]bool{
		"a table at the end with each mail's number and its topic":            true,
		"a list for the manager of the mails that need a call, each with why": true,
		"at the end, one line for each mail":                                  true,
		"a table with a row for every mail":                                   true,
		"at the top a table of contents with a link to each reply":            true,
		"am Ende eine Tabelle mit jeder Mail und ihrem Thema":                 true,
		"à la fin, un tableau avec chaque message et son sujet":               true,
		"at the end of each reply, the order number":                          false,
		"the order number at the end of every letter":                         false,
		"a list of the next steps in each reply":                              false,
		"each reply ends with a list of links":                                false,
		"am Ende jeder Antwort die Kundennummer":                              false,
		"a title for each text":                                               false,
	} {
		p := madePile(t, "Answer these.\n\n"+lots(1, 9, "@. What is @?\n")+"\nKeep it short.\n", `{"pile": true, "list": "A", "one": "question", "many": "questions", "form": "text", "words": 20, "also": `+plainJSON(also)+`}`)
		if (p.also != "") != about {
			t.Errorf("%q is about all: %v", also, p.also != "")
		}
	}
	for asked, about := range map[string]bool{"At the end give me one line for each question with its topic.": true, "Give me one line for each question with its topic.": false, "At the end of the letter, one line for each question with its topic.": false} {
		p := madePile(t, "Answer these. "+asked+"\n\n"+lots(1, 9, "@. What is @?\n"), `{"pile": true, "list": "A", "one": "question", "many": "questions", "form": "text", "words": 20, "also": "one line for each question with its topic"}`)
		if (p.also != "") != about {
			t.Errorf("%q is about all: %v", asked, p.also != "")
		}
	}
}
