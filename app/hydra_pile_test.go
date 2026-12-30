package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// pileYes is what a model says of pileMails' request when all is well.
const pileYes = `{"why": "each mail gets a reply by the shop's rules", "pile": true, "list": "C", "first": 1, "after": "", "title": "Customer mails", "one": "mail", "many": "mails",
 "answer": "the decision and a reply", "form": "objects", "fields": ["mail", "order", "case", "refund", "reply"], "words": 60, "hard": true, "also": "", "where": "after",
 "checks": [{"field": "case", "one_of": ["return", "lost", "question"]}, {"field": "reply", "names": "order"}, {"field": "reply", "has": "Tern & Fell"}, {"field": "reply", "most_words": 80}]}`

// madePile is the pile that a request is when a model says so of it.
func madePile(t *testing.T, goal, says string) *pile {
	t.Helper()
	s, ok := readPileSays(says)
	if !ok {
		t.Fatalf("not read: %s", says)
	}
	n, _ := countAsked(goal)
	p, why := newPile("", goal, listsIn(goal), n, s)
	if p == nil {
		t.Fatalf("no pile: %s", why)
	}
	return p
}

// The things come out of the request word for word, and what's left of it goes to every part: the rules, the table and
// the form, with a line where the list stood.
func TestAPileIsCutOutOfItsRequest(t *testing.T) {
	goal := pileMails(20)
	p := madePile(t, goal, pileYes)
	if len(p.things) != 20 || p.things[16].text != "## Mail 17\n\nHello, my order A-017 isn't what I hoped for.\n\nCustomer 17" || p.things[16].n != 17 {
		t.Fatalf("%d things, the 17th is %+v", len(p.things), p.things[16])
	}
	for _, want := range []string{"9. **Rule I.**", "| A-024 | Customer 24 | $44.00 |", `{"mail": 1, "order"`, "# The mails\n\n[Here stand the 20 mails. Yours are below.]"} {
		if !strings.Contains(p.common, want) {
			t.Errorf("what every part gets has no %q:\n%s", want, p.common)
		}
	}
	if strings.Contains(p.common, "hoped for") {
		t.Error("a mail is still in what every part gets")
	}
	var kinds []string
	for _, f := range p.fields {
		kinds = append(kinds, f.name+":"+f.kind)
	}
	if got := strings.Join(kinds, " "); got != "mail:number order:words case:words refund:number reply:words" || p.number != "mail" || !p.shown {
		t.Errorf("the fields are %q, the number is in %q", got, p.number)
	}
	// Of the rules, the shop's name stands nowhere in the request, nor does an 80: they're made up, and nobody is held to them.
	if len(p.rules) != 2 || p.rules[0].OneOf == nil || p.rules[1].Names != "order" {
		t.Errorf("the rules are %+v", p.rules)
	}
	one, two := pileMessages(p, []int{0, 1, 2}), pileMessages(p, []int{3, 4, 5})
	same := 0
	for a, b := one[1].Content, two[1].Content; same < len(a) && a[same] == b[same]; same++ {
	}
	if one[0].Content != pilePartPrompt || !strings.Contains(one[1].Content[:same], p.common) {
		t.Error("two parts don't begin alike, so a computer reads the request again for each")
	}
	if !strings.Contains(one[1].Content, "Your part is 3 of the 20 mails: 1 to 3.") || !strings.HasSuffix(one[1].Content, "\"mail\" is its number: 1 to 3.\n\nWhat the request says of them:\n- \"case\": one of \"return\", \"lost\", \"question\"\n- \"refund\": the money that goes back") || strings.Contains(one[1].Content, "Mail 4") {
		t.Errorf("the first part is asked\n%s", one[1].Content)
	}
}

// The lines of a request that say what the fields of an answer are stand at the end of every part again: there a model
// has them before its eyes as it writes.
func TestWhatTheFieldsAreIsSaidOnceMore(t *testing.T) {
	var fields []pileField
	for _, f := range []string{"order", "Case", "refund", "reply"} {
		fields = append(fields, pileField{name: f})
	}
	for name, c := range map[string]struct{ common, want string }{
		"points":              {"Rules.\n- \"order\": its number\n- `case`: one of a, b,\n  or c\n- **Refund:** the money,\n  in dollars\nBe kind.\n- reply: to them", "- \"order\": its number\n- `case`: one of a, b,\nor c\n- **Refund:** the money,\nin dollars"},
		"lines with numbers":  {"1. Order: its number\n\n2. Case: what it is\n\n3. Total: a sum\n", "1. Order: its number\n2. Case: what it is"},
		"the place with most": {"order: by mail\nrefund: by bank\n\nOther things.\n\nOrder = its number\nRefund = the money\nReply = a text", "Order = its number\nRefund = the money\nReply = a text"},
		"only one of them":    {"- \"order\": its number\n- whatever: no field", ""},
		"an example":          {"```json\n{\n  \"order\": \"A-000\",\n  \"case\": \"a\",\n  \"refund\": 0.00\n}\n```", ""},
		"a table":             {"| Order | Case |\n|---|---|\n| a | b |", ""},
		"too much of it":      {"- order: " + strings.Repeat("its number ", 200) + "\n- case: " + strings.Repeat("what it is ", 200), ""},
	} {
		if got := fieldLines(c.common, fields); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, c.want)
		}
	}
}

// What a model says is held against the request: a list it doesn't have, a wish that no program can put together and
// anything but a clear yes leave the task as every long task was.
func TestOnlyAClearYesMakesAPile(t *testing.T) {
	goal := pileMails(20)
	yes := func(change ...string) string { return strings.NewReplacer(change...).Replace(pileYes) }
	for name, c := range map[string]struct{ goal, says, why string }{
		"no":                 {goal, `{"why": "the chapters belong together", "pile": false}`, "the chapters belong together"},
		"no such list":       {goal, yes(`"list": "C"`, `"list": "F"`, `"one": "mail"`, `"one": "letter"`), "it named no list"},
		"no list":            {goal, yes(`"list": "C"`, `"list": ""`, `"one": "mail"`, `"one": "letter"`), "it named no list"},
		"nothing asked for":  {goal, yes(`"list": "C"`, `"list": "new"`), "names no number"},
		"no fields":          {strings.ReplaceAll(goal, `{"mail": 1, "order": "A-000", "case": "return", "refund": 0.00, "reply": "…"}`, "as you like"), yes(`["mail", "order", "case", "refund", "reply"]`, "[]"), "the fields"},
		"more than the list": {strings.ReplaceAll(goal, `{"mail": 1,`, `{"total": 0, "replies": [{"mail": 1,`) + "", yes(), ""},
	} {
		if name == "more than the list" {
			c.goal = strings.Replace(goal, `"reply": "…"}`, `"reply": "…"}]}`, 1)
			c.goal, c.why = strings.Replace(c.goal, `{"mail": 1,`, `{"total": 0, "replies": [{"mail": 1,`, 1), "holds more than the list"
		}
		s, ok := readPileSays(c.says)
		if !ok {
			t.Fatalf("%s: not read", name)
		}
		p, why := newPile("", c.goal, listsIn(c.goal), 0, s)
		if p != nil || !strings.Contains(why, c.why) {
			t.Errorf("%s: %v %q, want %q", name, p != nil, why, c.why)
		}
	}
	for _, says := range []string{"I think so.", `{"why": "yes"}`, `{"pile": "perhaps"}`, ""} {
		if _, ok := readPileSays(says); ok {
			t.Errorf("%q was read", says)
		}
	}
	// One that says "mails" and names the rules, or no list at all, means the list whose things are called so.
	for _, list := range []string{"A", "B", "F", ""} {
		if p := madePile(t, goal, yes(`"list": "C"`, `"list": "`+list+`"`)); len(p.things) != 20 || !strings.HasPrefix(p.things[0].text, "## Mail 1\n") {
			t.Errorf("list %q: %d things, the first is %q", list, len(p.things), p.things[0].text)
		}
	}
	for list, want := range map[string]int{"C": 2, "c": 2, "List B": 1, "A (the rules)": 0, `"C"`: 2, "F": -1, "the mails": -1, "": -1} {
		if at, made := (pileSays{List: list}).which(3); at != want || made {
			t.Errorf("list %q is the one at %d, made up: %v", list, at, made)
		}
	}
	for list, want := range map[string]bool{"new": true, "New": true, "": true} {
		if _, made := (pileSays{List: list}).which(0); made != want {
			t.Errorf("list %q, where there is none: made up %v", list, made)
		}
	}
	// One that a model wrote a little oddly is read all the same, field by field.
	s, ok := readPileSays("Here it is:\n```json\n" + `{"pile": "yes", "list": "List C", "words": "about 60", "hard": "true", "fields": "mail", "checks": [{"field": "reply", "most_words": "80"},],}` + "\n```")
	if !ok || !s.Pile || !s.Hard || s.List != "List C" || s.Words != 0 || !slices.Equal(s.Fields, []string{"mail"}) || len(s.Rules) != 1 || s.Rules[0].Most != 80 {
		t.Errorf("%v %+v", ok, s)
	}
}

// The list that a model names is taken, also where the rules above it speak of the product in nearly every line. Another one is only when
// its things are called so, "Mail 17", and those of the one it named aren't.
func TestTheListAModelNamesIsTaken(t *testing.T) {
	rules := "- Name the product in the first sentence\n- Say who the product is for\n- No product is cheap, it's good value\n- Never compare a product with another shop's\n- End with why the product lasts\n- Give the product's weight if it's known\n- Two sentences for each product\n- Write product names in small letters\n"
	products := "\nThe products:\n" + ofEach("\n", "@. Tent from CC")
	for list, first := range map[string]string{"B": "1. Tent from Bonn", "A": "- Name the product in the first sentence"} {
		if p := madePile(t, "Write a text for each product.\n\nHow to write:\n"+rules+products, strings.Replace(saysText("product"), `"A"`, `"`+list+`"`, 1)); p.things[0].text != first {
			t.Errorf("a model named list %s, and it takes %d things: %q …", list, len(p.things), p.things[0].text)
		}
	}
}

// Words at the end of a list's last thing that are meant for all of them go to every part.
func TestWhatIsMeantForAllGoesToEveryPart(t *testing.T) {
	goal := "Answer these reviews.\n\n" + lots(1, 9, "Review @:\nI liked it.\n\nNot the box, though.\n\n") + "Review 10:\nIt broke.\n\nAnswer every one of them in French."
	says := `{"pile": true, "list": "A", "after": "Answer every one of them", "one": "review", "many": "reviews", "form": "text", "words": 30}`
	p := madePile(t, goal, says)
	if last := p.things[9].text; last != "Review 10:\nIt broke." {
		t.Errorf("the last is %q", last)
	}
	if !strings.HasSuffix(p.common, "\n\nAnswer every one of them in French.") {
		t.Errorf("every part gets\n%s", p.common)
	}
	p = madePile(t, goal, strings.Replace(says, "Answer every one of them", "These words aren't there", 1))
	if last := p.things[9].text; !strings.HasSuffix(last, "in French.") {
		t.Errorf("a quote that isn't there cut the last one: %q", last)
	}
	// When the others are longer and shorter, the last one may be the longest: whoever does it is shown what comes after
	// it, and nobody else is. Not so when the model has said where the words for all begin, or when all are alike.
	mails := lots(1, 5, "## Mail @\n\nHello.\n\n") + lots(6, 9, "## Mail @\n\nHello.\n\nIt broke.\n\n") + "## Mail 10\n\nHello.\n\nIt broke.\n\nMy number is 555-0123.\n\nMia"
	of := `{"pile": true, "list": "A", "one": "mail", "many": "mails", "form": "text", "words": 20, "after": "%s"}`
	shown := func(p *pile, things ...int) string { return pileMessages(p, things)[1].Content }
	const told = "It broke.\n\n(After it the request goes on: “My number is 555-0123.\n\nMia” If that's still a piece of number 10, it belongs to it. If it's said about all of them, it doesn't.)"
	p = madePile(t, "Answer them.\n\n"+mails, fmt.Sprintf(of, ""))
	if len(p.things) != 10 || !strings.Contains(shown(p, 8, 9), told) || strings.Contains(shown(p, 7, 8), "goes on") {
		t.Errorf("the last one's part is asked\n%s", shown(p, 8, 9))
	}
	if p = madePile(t, "Answer them.\n\n"+mails, fmt.Sprintf(of, "It broke.")); strings.Contains(shown(p, 9), "goes on") || strings.HasSuffix(p.things[9].text, "It broke.") {
		t.Errorf("with words for all in it, it's asked\n%s", shown(p, 9))
	}
	if p = madePile(t, "Answer them.\n\n"+lots(1, 9, "## Mail @\n\nHello.\n\n")+"In French, please.", fmt.Sprintf(of, "")); strings.Contains(shown(p, 8), "goes on") || !strings.HasSuffix(p.common, "\n\nIn French, please.") {
		t.Errorf("all alike, and it's asked\n%s", shown(p, 8))
	}
	// A heading halfway is in the thing before it, whose end nobody else could know, and whoever does those after it is told
	// of it, as what it may be: words for them, or a piece of that thing. The ones before it have nothing to do with it, and
	// it's never the request's own. When most things have one, it's only theirs.
	halfway := lots(1, 6, "## Mail @\n\nHello.\n\n") + "# From companies\n\nBe formal with these.\n\n" + lots(7, 12, "## Mail @\n\nHello.\n\n")
	p = madePile(t, "Answer them.\n\n"+halfway, fmt.Sprintf(of, ""))
	if p.things[5].text != "## Mail 6\n\nHello.\n\n# From companies\n\nBe formal with these." || p.common != "Answer them.\n\n[Here stand the 12 mails. Yours are below.]\n\n" {
		t.Errorf("the sixth is %q, and every part gets\n%s", p.things[5].text, p.common)
	}
	const itSays = "(After number 6 the request has these lines: “# From companies\n\nBe formal with these.” If they're said about the mails that come after them, they count for yours. If they're a piece of that one, they don't.)"
	for from, times := range map[int]int{0: 0, 3: 0, 5: 1, 6: 1, 9: 1} { // the part with the sixth and the seventh is told as well
		if got := strings.Count(shown(p, from, from+1, from+2), itSays); got != times {
			t.Errorf("whoever does mails %d to %d is told of the heading %d times", from+1, from+3, got)
		}
	}
	p = madePile(t, "Shorten them.\n\n"+lots(1, 9, "## Text @\n\n# Its title @\n\nWords.\n\n"), fmt.Sprintf(of, ""))
	if p.things[4].text != "## Text 5\n\n# Its title 5\n\nWords." || p.things[8].text != "## Text 9\n\n# Its title 9\n\nWords." || strings.Contains(p.common, "title") {
		t.Errorf("the fifth is %q, and every part gets\n%s", p.things[4].text, p.common)
	}
	// A first line that belongs to the instructions is none of the things, unless what's to be done was said before.
	p = madePile(t, "Say how each of these sounds\n\n"+lots(1, 9, "The blue one, bought in @.\nI liked it.\n\n"), `{"pile": true, "list": "A", "first": 2, "one": "review", "many": "reviews", "form": "text", "words": 1}`)
	if len(p.things) != 9 || p.things[0].n != 1 || !strings.HasPrefix(p.things[0].text, "The blue one, bought in 1.") || !strings.HasPrefix(p.common, "Say how each of these sounds\n\n[Here stand the 9 reviews.") {
		t.Errorf("%d things, the first is %+v, every part gets\n%s", len(p.things), p.things[0], p.common)
	}
	same := madePile(t, "Say how each of these sounds\n\n"+lots(1, 9, "The blue one, bought in @.\nI liked it.\n\n"), `{"pile": true, "list": "A", "first": 1, "one": "review", "many": "reviews", "form": "text", "words": 1}`)
	if len(same.things) != 9 || same.common != p.common {
		t.Errorf("a model that missed it has %d things, and every part gets\n%s", len(same.things), same.common)
	}
	only, _ := newPile(earlierWords([]ChatMessage{{Role: "user", Content: "I'll send you some reviews. Say how each sounds."}}), lots(1, 9, "The blue one, bought in @.\n\n"), listsIn(lots(1, 9, "The blue one, bought in @.\n\n")), 0,
		pileSays{Pile: true, List: "A", First: 1, One: "review", Many: "reviews", Form: "text"})
	if only == nil || len(only.things) != 9 || !strings.HasPrefix(only.common, "Earlier in this chat (for context only):\n\n[user]\nI'll send you some reviews.") {
		t.Errorf("after an instruction in the chat it's %+v", only)
	}
	made, _ := newPile("Earlier: only wooden things.\n", "Write 12 shops for a street.", nil, 12, pileSays{Pile: true, List: "new", One: "shop", Many: "shops", Form: "text"})
	if made == nil || made.common != "Earlier: only wooden things.\nWrite 12 shops for a street." {
		t.Errorf("things to make up after something in the chat: %+v", made)
	}
	if ask := pileMessages(p, []int{3, 4})[1].Content; !strings.Contains(ask, "[4] The blue one, bought in 4.") || !strings.Contains(ask, "like [[4]]") {
		t.Errorf("things without a number of their own aren't told apart:\n%s", ask)
	}
}

// What a request wants about all of its things together is no part's to write, and each is told so: the model of the last
// one wrote it below its answers otherwise, and it stood there twice.
func TestNoPartWritesWhatsWantedAboutAll(t *testing.T) {
	says := `{"pile": true, "list": "A", "one": "question", "many": "questions", "form": "text", "words": 20, "also": %q}`
	goal := "Answer these.\n\n" + lots(1, 9, "@. What is @?\n") + "\nAt the end say in a line which was hardest."
	with, without := madePile(t, goal, fmt.Sprintf(says, "a line that says which was hardest")), madePile(t, goal, fmt.Sprintf(says, ""))
	if ask := pileMessages(with, []int{0, 1})[1].Content; !strings.HasSuffix(ask, "\n\nLeave out what's wanted about all of them together. It's written when all parts are there: a line that says which was hardest") {
		t.Errorf("a part is asked\n%s", ask)
	}
	if ask := pileMessages(without, []int{0, 1})[1].Content; strings.Contains(ask, "Leave out") {
		t.Errorf("nothing is wanted about all, and a part is asked\n%s", ask)
	}
}

// Of the chat before a request come the last six messages, the person's own with more room than the replies, and not more
// than a part can read beside its things.
func TestWhatWasSaidBeforeIsKeptShort(t *testing.T) {
	var chat []ChatMessage
	for i := 1; i <= 9; i++ {
		chat = append(chat, ChatMessage{Role: map[bool]string{true: "user", false: "assistant"}[i%2 == 1], Content: fmt.Sprintf("Message %d.", i)})
	}
	if got := earlierWords(chat); strings.Contains(got, "Message 3.") || !strings.Contains(got, "for context only):\n\n[assistant]\nMessage 4.\n\n[user]\nMessage 5.") || !strings.HasSuffix(got, "[user]\nMessage 9.\n\n---\nThe task:\n") {
		t.Errorf("of nine messages there's\n%s", got)
	}
	for i := range chat {
		chat[i].Content = strings.Repeat("ä", 20_000)
	}
	if got := earlierWords(chat); strings.Count(got, "ä") < 15_000 || strings.Count(got, "ä") > pileEarlier || strings.Count(got, "[user]") != 2 {
		t.Errorf("of nine long ones there are %d characters in %d of the person's", strings.Count(got, "ä"), strings.Count(got, "[user]"))
	}
	if earlierWords(nil) != "" {
		t.Error("a chat that begins with the request has something before it")
	}
}

// How a pile is shared out: 96 mails for five computers in twelve parts of eight, as in the night it was tried; small
// ones not in crumbs, long ones one by one, and never more in one part than a model can count.
func TestAPileIsSharedOutInSmallParts(t *testing.T) {
	for _, c := range []struct {
		name                         string
		things, words, fields, chars int
		hard                         bool
		form                         string
		places, parts, most          int
	}{
		{"96 mails, five computers", 96, 70, 7, 120, true, pileObjects, 5, 12, 8},
		{"96 mails, one computer", 96, 70, 7, 120, true, pileObjects, 1, 12, 8},
		{"24 shops as programs", 24, 900, 0, 200, false, pileCode, 5, 24, 1},
		{"40 sentences", 40, 12, 0, 60, false, pileText, 5, 2, 20},
		{"600 lines into kinds", 600, 1, 2, 60, false, pileTable, 5, 20, 30},
		{"10 long texts", 10, 400, 0, 20_000, false, pileText, 2, 10, 1},
	} {
		p := &pile{words: c.words, hard: c.hard, form: c.form, fields: make([]pileField, c.fields), things: make([]pileThing, c.things)}
		for i := range p.things {
			p.things[i].text = strings.Repeat("x", c.chars)
		}
		cut := p.cut(c.places)
		most, next := 0, 0
		for _, part := range cut {
			most = max(most, len(part))
			for _, i := range part {
				if i != next {
					t.Fatalf("%s: thing %d comes where %d should", c.name, i, next)
				}
				next++
			}
			if len(part) == 0 || len(part) < len(cut[0])-1 {
				t.Errorf("%s: a part of %d beside one of %d", c.name, len(part), len(cut[0]))
			}
		}
		if next != c.things || len(cut) != c.parts || most != c.most {
			t.Errorf("%s: %d things in %d parts of %d at most, want %d parts of %d", c.name, next, len(cut), most, c.parts, c.most)
		}
	}
}

func mail(n int, more ...string) string {
	o := fmt.Sprintf(`{"mail": %d, "order": "A-%03d", "case": "return", "refund": 97.00, "reply": "About A-%03d: yes."}`, n, n, n)
	return strings.NewReplacer(more...).Replace(o)
}

// A part's answers are read however a model wrote them, each to its thing, and nothing is taken for an answer that
// isn't one.
func TestAPartsAnswersAreRead(t *testing.T) {
	p := madePile(t, pileMails(20), pileYes)
	things := []int{4, 5, 6} // mails 5 to 7
	list := "[" + mail(5) + ",\n" + mail(6) + ",\n" + mail(7) + "]"
	for name, reply := range map[string]string{
		"a list in a block":         "```json\n" + list + "\n```",
		"a list and some words":     "Here are they:\n" + list + "\nAll done!",
		"one after the other":       mail(5) + "\n" + mail(6) + "\n" + mail(7),
		"a block each":              "```json\n" + mail(5) + "\n```\n```json\n" + mail(6) + "\n```\n```json\n" + mail(7) + "\n```",
		"in another order":          "[" + mail(7) + "," + mail(5) + "," + mail(6) + "]",
		"in an object":              `{"replies": ` + list + "}",
		"commas too many":           "[" + mail(5, "}", ",}") + "," + mail(6) + "," + mail(7) + ",]",
		"counted from 1":            "[" + mail(5, `"mail": 5`, `"mail": 1`) + "," + mail(6, `"mail": 6`, `"mail": 2`) + "," + mail(7, `"mail": 7`, `"mail": 3`) + "]",
		"the number as words":       "[" + mail(5, `"mail": 5`, `"mail": "Mail 5"`) + "," + mail(6, `"mail": 6`, `"mail": "6"`) + "," + mail(7) + "]",
		"an amount as words":        "[" + mail(5, "97.00", `"$97.00"`) + "," + mail(6) + "," + mail(7) + "]",
		"another writing of a name": "[" + mail(5, `"refund"`, `"Refund"`) + "," + mail(6) + "," + mail(7) + "]",
		"a field too many":          "[" + mail(5, `"reply"`, `"note": "x", "reply"`) + "," + mail(6) + "," + mail(7) + "]",
		"one that nobody asked for": "[" + mail(5) + "," + mail(6) + "," + mail(7) + "," + mail(8) + "]",
		"one twice":                 "[" + mail(5) + "," + mail(5) + "," + mail(6) + "," + mail(7) + "]",
	} {
		got := p.read(reply, things, false)
		if len(got) != 3 {
			t.Errorf("%s: %d answers", name, len(got))
			continue
		}
		if bad, said := p.faults(things, got, &ruleWatch{}); len(bad) > 0 {
			t.Errorf("%s: %q", name, said)
		}
		var o struct {
			Mail   int
			Order  string
			Refund float64
		}
		if err := json.Unmarshal([]byte(got[4].text), &o); err != nil || o.Mail != 5 || o.Order != "A-005" || o.Refund != 97 || strings.Contains(got[4].text, "note") {
			t.Errorf("%s: mail 5 is %s (%v)", name, got[4].text, err)
		}
	}
	// A line break within its words, as models write them, stays one.
	if got := p.read("["+mail(5, ": yes.", ":\nyes.")+"]", things[:1], false); !strings.Contains(got[4].text, `About A-005:\nyes.`) {
		t.Errorf("mail 5 is %q", got[4].text)
	}
	// Broken off: what's whole counts, the rest is missing.
	got := p.read("```json\n["+mail(5)+","+mail(6)+`,{"mail": 7, "order": "A-0`, things, true)
	if bad, said := p.faults(things, got, &ruleWatch{}); !slices.Equal(bad, []int{6}) || said[0] != "Mail 7 is missing." {
		t.Errorf("broken off: %v %q", bad, said)
	}
}

// A quote in the middle of an answer's words, as German is often typed, „ja", or in She said "yes", breaks its JSON and is a piece of
// the words all the same, and so is the apostrophe in "We\'re": such an answer was written six times and lost (Dec 29 2026). The others
// beside it stay what they are, and where nobody can say what belongs to the words nothing is made up.
func TestQuotesInTheWordsOfAnAnswer(t *testing.T) {
	p := madePile(t, pileMails(20), pileYes)
	things := []int{4, 5, 6} // mails 5 to 7
	for words, want := range map[string]string{
		`We\'re sorry about @.`:                  `We're sorry about @.`,
		`She said "yes" to @.`:                   `She said "yes" to @.`,
		`Er sagte „ja" zu @.`:                    `Er sagte „ja" zu @.`,
		`Er sagte „ja", und @ kommt.`:            `Er sagte „ja", und @ kommt.`,
		`"@" is on its way.`:                     `"@" is on its way.`,
		`It's "@"`:                               `It's "@"`,
		`@ is 5" wide {see "below"}`:             `@ is 5" wide {see "below"}`,
		`The "yes": really, for @`:               `The "yes": really, for @`,
		"@:\nshe said \"no\"\nand \\\"yes\\\".":  "@:\nshe said \"no\"\nand \"yes\".",
		`Er sagte „ja", "nein", "@", "so", "x".`: "", // it reads like a list
	} {
		one := func(n int) string {
			return mail(n, fmt.Sprintf("About A-%03d: yes.", n), strings.ReplaceAll(words, "@", fmt.Sprintf("A-%03d", n)))
		}
		for name, reply := range map[string]string{
			"all three": "```json\n[" + one(5) + ",\n" + one(6) + ",\n" + one(7) + "]\n```",
			"the first": "[" + one(5) + ",\n" + mail(6) + ",\n" + mail(7) + "]",
			"the last":  `{"replies": [` + mail(5) + ",\n" + mail(6) + ",\n" + one(7) + "]}",
		} {
			got := p.read(reply, things, false)
			for k, i := range things {
				has := map[string][]bool{"all three": {true, true, true}, "the first": {true, false, false}, "the last": {false, false, true}}[name][k]
				var o struct {
					Mail         int
					Order, Reply string
				}
				_ = json.Unmarshal([]byte(got[i].text), &o)
				order := fmt.Sprintf("A-%03d", i+1)
				reply := map[bool]string{true: strings.ReplaceAll(want, "@", order), false: "About " + order + ": yes."}[has]
				if has && want == "" {
					if len(got[i].fields) > 0 {
						t.Errorf("%s, %s: mail %d is %s", words, name, i+1, got[i].text)
					}
				} else if o.Mail != i+1 || o.Order != order || o.Reply != reply {
					t.Errorf("%s, %s: mail %d is %q", words, name, i+1, got[i].text)
				}
			}
		}
	}
}

// What a program can test is tested: what's missing, a field that isn't there or holds no number, and the rules the
// request itself gives. The words that go back name each by its number.
func TestAPartsAnswersAreGoneOver(t *testing.T) {
	goal := strings.Replace(pileMails(20), "# The rules", "At most 80 words a reply. Sign with “Tern & Fell”.\n\n# The rules", 1)
	p := madePile(t, goal, pileYes)
	if len(p.rules) != 4 {
		t.Fatalf("the rules are %+v", p.rules)
	}
	good := func(n int, more ...string) string {
		return mail(n, append([]string{": yes.", ": yes. Tern and Fell"}, more...)...)
	}
	long := strings.Repeat("word ", 90)
	things := []int{0, 1, 2, 3, 4, 5}
	got := p.read("["+strings.Join([]string{good(1), good(2, `"case": "return", `, ""), good(3, "97.00", `"n/a"`), good(4, `"return"`, `"refund"`), good(5, "About A-005", long)}, ",")+"]", things, false)
	bad, said := p.faults(things, got, &ruleWatch{})
	want := []string{
		`Mail 2 has no "case".`,
		`Mail 3: "refund" has to be a number, and it's "n/a".`,
		`Mail 4: "case" is "refund", and it has to be one of return, lost, question.`,
		`Mail 5: "reply" doesn't name the order, A-005.`,
		`Mail 5: "reply" has 94 words, and 80 are the most.`, // the & in the signature is none
		"Mail 6 is missing.",
	}
	if !slices.Equal(bad, []int{1, 2, 3, 4, 5}) || !slices.Equal(said, want) {
		t.Errorf("%v\n%s\nwant\n%s", bad, strings.Join(said, "\n"), strings.Join(want, "\n"))
	}
	back := p.backWords(bad, said, got)
	if !strings.Contains(back, "- Mail 6 is missing.") || !strings.Contains(back, "Send only these 5 again: 2 to 6, whole") || !strings.Contains(back, "Where the program is wrong about one, send that one as it was") {
		t.Errorf("its model is told\n%s", back)
	}
	// An order that isn't there needs no naming, and a few words over the limit are a matter of how one counts.
	if n := len(strings.Fields("About A-002: " + strings.Repeat("w ", 79) + "Tern and Fell")); n != 84 {
		t.Fatalf("the long one has %d words", n)
	}
	fine := p.read("["+mail(1, `"A-001"`, `""`, "About A-001: yes.", "About it: yes. Tern and Fell")+","+mail(2, "yes.", strings.Repeat("w ", 79)+"Tern and Fell")+"]", things[:2], false)
	if _, said := p.faults(things[:2], fine, &ruleWatch{}); len(said) > 0 {
		t.Errorf("good ones went back: %q", said)
	}
}

// With a few words one more is seen at once: 3 of 15 headlines of "at most 8 words" had nine and passed (Dec 27 2026). A
// dash is no word, and what a hyphen joins is one. Of a long text one or two more are let go.
func TestAShortLimitIsHeldToTheWord(t *testing.T) {
	for _, c := range []struct {
		most int
		text string
		goes bool
	}{
		{8, "Trains between two coasts every half hour now", false},
		{8, "Trains between two coasts every half hour from now", true},
		{8, "Trains – two coasts, every half-hour – all year now", false},
		{19, strings.Repeat("word ", 20), true},
		{40, strings.Repeat("word ", 42), false},
		{40, strings.Repeat("word ", 43), true},
	} {
		p := madePile(t, fmt.Sprintf("Shorten each to at most %d words.\n\n", c.most)+lots(1, 8, "@. A long headline, number @\n"),
			fmt.Sprintf(`{"pile": true, "list": "A", "one": "headline", "many": "headlines", "form": "text", "words": %d, "checks": [{"field": "", "most_words": %d}]}`, c.most, c.most))
		if len(p.rules) != 1 {
			t.Fatalf("the rules are %+v", p.rules)
		}
		if _, said := p.faults([]int{0}, map[int]pileAnswer{0: {text: strings.TrimSpace(c.text)}}, &ruleWatch{}); (len(said) > 0) != c.goes {
			t.Errorf("at most %d, and it's %q: %q", c.most, c.text, said)
		}
	}
}

// A rule that's easily read into a request, like what a text has to name, counts only while most answers keep it: so one
// part that forgot it goes back, and a rule that nobody keeps is none. How long a text may be counts from the start, and
// any rule goes when what went back for it stays as it was.
func TestARuleThatIsntTheRequestsIsLetGo(t *testing.T) {
	goal := strings.Replace(pileMails(40), "# The rules", "At most 80 words a reply.\n\n# The rules", 1)
	p := madePile(t, goal, pileYes)
	names := slices.IndexFunc(p.rules, func(r pileRule) bool { return r.Names != "" })
	most := slices.IndexFunc(p.rules, func(r pileRule) bool { return r.Most > 0 })
	if names < 0 || most < 0 {
		t.Fatalf("the rules are %+v", p.rules)
	}
	part := func(from, wrong int, how ...string) map[int]pileAnswer {
		var all []string
		var things []int
		for n := from; n < from+4; n++ {
			o := mail(n)
			if n < from+wrong {
				o = mail(n, how...)
			}
			all, things = append(all, o), append(things, n-1)
		}
		return p.read("["+strings.Join(all, ",")+"]", things, false)
	}
	forgot, long := []string{"About A", "About B"}, []string{"yes", strings.Repeat("yes ", 100)}
	w := &ruleWatch{}
	w.saw(p, part(1, 4, forgot...))
	if w.holds(p, names) {
		t.Error("the first four answers all break it, and nothing says that it's a rule")
	}
	w = &ruleWatch{}
	w.saw(p, part(1, 0))
	w.saw(p, part(5, 4, forgot...))
	if !w.holds(p, names) {
		t.Error("one part forgot what the other had, and isn't told so")
	}
	w.saw(p, part(9, 4, forgot...))
	if w.holds(p, names) {
		t.Error("8 of 12 answers break it, and it still counts")
	}
	w = &ruleWatch{}
	first := part(1, 4, long...)
	w.saw(p, first)
	if !w.holds(p, most) {
		t.Error("the request says how long they may be, and it doesn't count since all are longer")
	}
	for i := range 3 {
		w.cameBack(p, first[i], first[i])
	}
	if !w.holds(p, most) {
		t.Error("three that stay as they were let it go")
	}
	w.cameBack(p, first[3], first[3])
	if w.holds(p, most) {
		t.Error("four came back as they were, and it still counts")
	}
	good := part(1, 0)
	for i := range 2 {
		w.cameBack(p, first[i], good[i])
	}
	if !w.holds(p, most) {
		t.Error("two of six came back right, so it can be kept")
	}
}

// What isn't in the request is no rule of it, and a number is one of words only where it says so.
func TestARuleHasToStandInTheRequest(t *testing.T) {
	fields := []pileField{{name: "kind"}, {name: "note", kind: "words"}, {name: "price", kind: "number"}, {name: "nr", kind: "number"}}
	common := "Sort these 40 notes: each is a wish, a bug or praise. A note has max. 60 words, or eighty words if needed, and ends with “Best wishes, Alex”. Name the price in it."
	for _, c := range []struct {
		rule pileRule
		ok   bool
	}{
		{pileRule{Field: "kind", OneOf: []string{"wish", "bug", "praise"}}, true},
		{pileRule{Field: "Kind", OneOf: []string{"Wish", "Bug"}}, true},
		{pileRule{Field: "kind", OneOf: []string{"wish", "bug", "question"}}, false},
		{pileRule{Field: "kind", OneOf: []string{"wish"}}, false},
		{pileRule{Field: "sort", OneOf: []string{"wish", "bug"}}, false},
		{pileRule{Field: "note", Most: 60}, true},
		{pileRule{Field: "note", Most: 80}, true},
		{pileRule{Field: "note", Most: 40}, false}, // that's how many notes there are
		{pileRule{Field: "price", Most: 60}, false},
		{pileRule{Field: "note", Has: "best wishes, Alex"}, true},
		{pileRule{Field: "note", Has: "Kind regards"}, false},
		{pileRule{Field: "note", Names: "price"}, true},
		{pileRule{Field: "price", Names: "note"}, false},
		{pileRule{Field: "note", Names: "nr"}, false},
		{pileRule{Field: "note", Names: "size"}, false},
	} {
		if got := pileRules([]pileRule{c.rule}, common, fields, "nr"); (len(got) == 1) != c.ok {
			t.Errorf("%+v: %+v", c.rule, got)
		}
	}
}

// A model's answer with a slip in it is read up to there, and what the request itself says settles what a model mixes up:
// a table that it calls objects, things to make up that stand in a list.
func TestASlipInTheAnswerCostsOnlyItself(t *testing.T) {
	towns := "Give me a table of these towns with the country:\n" + strings.Join(strings.Fields("Paris Rome Oslo Bern Prague Vienna Lisbon Madrid"), "\n")
	says := `{"pile": true, "list": "new", "one": "town", "many": "towns", "form": "objects", "fields": ["Town", "Country"], "words": 4, "checks": [{"field": "Town", "has": '"""'}]}`
	p := madePile(t, towns, says)
	if len(p.things) != 8 || p.made || p.form != pileTable || len(p.rules) != 0 {
		t.Errorf("%d things, made up: %v, %s, %+v", len(p.things), p.made, p.form, p.rules)
	}
	if p := madePile(t, strings.Replace(towns, "a table", "CSV", 1), says); p.form != pileCSV {
		t.Errorf("CSV came as %s", p.form)
	}
	if p := madePile(t, strings.Replace(towns, "a table", "JSON", 1), says); p.form != pileObjects {
		t.Errorf("JSON came as %s", p.form)
	}
	if p := madePile(t, strings.Replace(towns, "a table", "a JSON file", 1), strings.Replace(says, `"objects"`, `"code"`, 1)); p.form != pileObjects {
		t.Errorf("a file of JSON came as %s", p.form)
	}
}

// Texts are told apart by the line with their number, and by their own numbers where a model left that out.
func TestAPartsTextsAreRead(t *testing.T) {
	p := madePile(t, "Translate each into German:\n\n"+lots(1, 20, "@. The cat has @ lives.\n"), `{"pile": true, "list": "A", "one": "sentence", "many": "sentences", "form": "text", "words": 6}`)
	things := []int{4, 5, 6}
	for name, reply := range map[string]string{
		"as asked":              "[[5]]\nDie Katze 5.\n\n[[6]]\nDie Katze 6.\n[[7]]\nDie Katze 7.",
		"on one line":           "[[5]] Die Katze 5.\n[[6]] Die Katze 6.\n[[7]] Die Katze 7.",
		"with marks of its own": "Sure!\n\n**[[5]]**\nDie Katze 5.\n\n---\n\n### [[6]]\nDie Katze 6.\n\n[[sentence 7]]:\nDie Katze 7.\n",
		"counted from 1":        "[[1]]\nDie Katze 5.\n[[2]]\nDie Katze 6.\n[[3]]\nDie Katze 7.",
		"a list of its own":     "5. Die Katze 5.\n6. Die Katze 6.\n7. Die Katze 7.",
	} {
		got := p.read(reply, things, false)
		for _, i := range things {
			if want := fmt.Sprintf("Die Katze %d.", i+1); got[i].text != want {
				t.Errorf("%s: sentence %d is %q", name, i+1, got[i].text)
			}
		}
	}
	if got := p.read("[[5]]\nDie Katze 5.\n[[6]]\nDie Kat", things, true); len(got) != 1 || got[4].text != "Die Katze 5." {
		t.Errorf("broken off: %v", got)
	}
	if got := p.read("I can't do that.", things, false); len(got) != 0 {
		t.Errorf("words without an answer were taken for some: %v", got)
	}
}

// All answers come in the order of their things in the form the request wants, with no model writing them again.
func TestAPilesAnswersArePutInARow(t *testing.T) {
	all := func(p *pile, reply string) map[int]pileAnswer {
		var things []int
		for i := range p.things {
			things = append(things, i)
		}
		return p.read(reply, things, false)
	}
	p := madePile(t, pileMails(9), pileYes)
	var mails []string
	for n := 9; n > 0; n-- {
		mails = append(mails, mail(n))
	}
	text := p.join(all(p, "["+strings.Join(mails, ",")+"]"))
	var list []struct{ Mail int }
	if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(text, "```json\n"), "\n```")), &list); err != nil || len(list) != 9 || list[0].Mail != 1 || list[8].Mail != 9 {
		t.Errorf("%v %v\n%s", err, list, text)
	}
	if !strings.Contains(text, "[\n"+mail(1)+",\n"+mail(2)+",\n") {
		t.Errorf("the answers aren't as they came:\n%s", text)
	}

	towns := "A table of these towns, with the country and how many live there:\n" + strings.Join(strings.Fields("Paris Rome Oslo Bern Prague Vienna Lisbon Madrid"), "\n")
	says := `{"pile": true, "list": "A", "one": "town", "many": "towns", "form": "table", "fields": ["Town", "Country", "People"], "words": 4}`
	p = madePile(t, towns, says)
	reply := "[" + strings.TrimSuffix(lots(1, 8, `{"#": @, "Town": "T@", "Country": "A|B", "People": @000},`), ",") + "]"
	if text := p.join(all(p, reply)); !strings.HasPrefix(text, "| Town | Country | People |\n|---|---|---|\n| T1 | A\\|B | 1000 |\n") || strings.Count(text, "\n") != 9 || strings.Contains(text, "#") {
		t.Errorf("the table is\n%s", text)
	}
	if said := p.counted(all(p, reply)); !strings.Contains(said, "- People: 8 of them above 0, 36,000 all together, the most 8,000 (Town 8).") {
		t.Errorf("counted: %s", said)
	}
	p = madePile(t, towns, strings.Replace(says, "table", "csv", 1))
	if text := p.join(all(p, strings.ReplaceAll(reply, "A|B", `A, \"B\"`))); !strings.HasPrefix(text, "```csv\nTown,Country,People\nT1,\"A, \"\"B\"\"\",1000\n") {
		t.Errorf("the columns are\n%s", text)
	}

	// What goes by a key of its own keeps it, whatever a model has made of that.
	var things []string
	for i := range 9 {
		things = append(things, fmt.Sprintf(`{"id": "a%d", "name": "Tent %d"}`, 7*i, i))
	}
	p = madePile(t, "Add the French name as \"fr\".\n["+strings.Join(things, ",\n")+"]", `{"pile": true, "list": "A", "one": "product", "many": "products", "form": "objects", "fields": ["id", "name", "fr"], "words": 4}`)
	if text := p.join(all(p, "["+strings.TrimSuffix(lots(1, 9, `{"#": @, "id": @, "name": "Tent", "fr": "Tente @"},`), ",")+"]")); !strings.HasPrefix(text, "```json\n[\n{\"id\": \"a0\", \"name\": \"Tent\", \"fr\": \"Tente 1\"},\n{\"id\": \"a7\",") {
		t.Errorf("the keys are\n%s", text)
	}

	marked := func(line string) string { return lots(1, 8, "[[@]]\n"+line+"\n") }
	for _, c := range []struct{ name, goal, says, reply, want string }{
		{"numbered lines", "Translate:\n" + lots(1, 8, "@. One @.\n"), `{"pile": true, "list": "A", "one": "line", "many": "lines", "form": "text", "words": 3}`, marked("Eins @."), "1. Eins 1.\n2. Eins 2.\n"},
		{"names", "A line for each:\n- " + strings.Join(strings.Fields("Tent Boots Lamp Rope Stove Cup Mat Bag"), "\n- "), `{"pile": true, "list": "A", "one": "product", "many": "products", "form": "text", "words": 9}`, marked("Keeps you dry @."), "- **Tent:** Keeps you dry 1.\n- **Boots:** Keeps you dry 2.\n"},
		{"questions", "Short, please.\n\n" + lots(1, 8, "Q: What is @ and @?\nA: @\n"), `{"pile": true, "list": "A", "one": "question", "many": "questions", "form": "text", "words": 9}`, marked("No, that's wrong."), "- **What is 1 and 1?** No, that's wrong.\n- **What is 2 and 2?** No, that's wrong.\n"},
		{"longer texts", pileMails(8), `{"pile": true, "list": "C", "one": "mail", "many": "mails", "form": "text", "words": 60}`, marked("Dear customer @,\n\nyes."), "### Mail 1\n\nDear customer 1,\n\nyes.\n\n### Mail 2\n\nDear customer 2,"},
		{"texts that say it themselves", pileMails(8), `{"pile": true, "list": "C", "one": "mail", "many": "mails", "form": "text", "words": 60}`, marked("## Mail @\n\nDear customer @"), "## Mail 1\n\nDear customer 1\n\n## Mail 2\n\nDear customer 2"},
		{"numbered names, longer texts", "A postcard from each:\n" + lots(1, 8, "@. Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("Port N@ swallows you.\n\nCome soon."), "### 1. Port N1\n\nPort N1 swallows you.\n\nCome soon.\n\n### 2. Port N2\n\n"},
		{"numbered names, and a title of their own", "A postcard from each:\n" + lots(1, 8, "@. Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("**Port N@**\n\nCome soon."), "**Port N1**\n\nCome soon.\n\n**Port N2**\n\n"},
		{"numbered names, short texts", "The weather in each:\n" + lots(1, 8, "@. Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("Port N@: rain"), "1. Port N1: rain\n2. Port N2: rain\n"},
		{"numbered headings with names", "A line on each:\n\n" + lots(1, 8, "## @. Port N@\nA bar on the quay.\n\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("Good beer.\n\nCome soon."), "### 1. Port N1\n\nGood beer."},
		{"numbered, and one is long", "A postcard from each:\n" + lots(1, 7, "@. Port N@\n") + "8. " + strings.Repeat("Port ", 20), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("Good beer.\n\nCome soon."), "### Place 1\n\nGood beer."},
		{"names at the beginning of a sentence", "A line on each:\n" + lots(1, 8, "- Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("Port N@ swallows you."), "- **Port N1:** Port N1 swallows you.\n- **Port N2:** Port N2 swallows you.\n"},
		{"names as a title of their own", "A line on each:\n" + lots(1, 8, "- Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("**Port N@** – swallows you."), "- **Port N1** – swallows you.\n- **Port N2** – swallows you.\n"},
		{"names in bold, and words after them", "A line on each:\n" + lots(1, 8, "- Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("**Port N@** Rain and beer."), "- **Port N1** Rain and beer.\n- **Port N2** Rain and beer.\n"},
		{"words that only begin like the names", "A line on each:\n" + lots(1, 8, "- Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("**Port N@s** are wet."), "- **Port N1:** **Port N1s** are wet.\n"},
		{"names that go on in a longer word", "A line on each:\n" + lots(1, 8, "- Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("Port N@-like places are wet."), "- **Port N1:** Port N1-like places are wet.\n"},
		{"numbers with a word before them", "Three tests for each.\n\n" + lots(1, 8, "Story @: A guest wants @\n"), `{"pile": true, "list": "A", "one": "story", "many": "stories", "form": "text", "words": 60}`, marked("It works.\n\nIt's quick."), "### Story 1: A guest wants 1\n\nIt works."},
		{"numbers with a word, and more in the heading", "Answer each.\n\n" + lots(1, 8, "## Story @ – order A-@, Friday\nIt's late.\n\n"), `{"pile": true, "list": "A", "one": "story", "many": "stories", "form": "text", "words": 60}`, marked("It works.\n\nIt's quick."), "### Story 1: order A-1, Friday\n\nIt works."},
		{"steps with numbers", "Three tests for each.\n\n" + lots(1, 8, "@. Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("1. It works.\n2. It's quick."), "### 1. Port N1\n\n1. It works.\n2. It's quick.\n\n### 2. Port N2\n\n1. It works."},
		{"numbers of their own, longer texts", "Three tests for each.\n\n" + lots(1, 8, "@. Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("@. It works.\n\nIt's quick."), "1. It works.\n\nIt's quick.\n\n2. It works."},
		{"numbered headings, and one has no name", "A line on each:\n\n" + lots(1, 7, "## @. Port N@\nA bar on the quay.\n\n") + "## 8.\nA bar.", `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("Good beer.\n\nCome soon."), "### Place 1\n\nGood beer."},
		{"numbered things of several lines", "A line on each:\n\n" + lots(1, 8, "@. Port N@\nA bar on the quay.\n\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("Good beer.\n\nCome soon."), "### Place 1\n\nGood beer."},
		{"numbers in the answers", "The weather in each:\n" + lots(1, 8, "@. Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("@. rain"), "1. rain\n2. rain\n"},
		{"what they are in the answers", "The weather in each:\n" + lots(1, 8, "@. Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`, marked("Place @: rain"), "Place 1: rain\n\nPlace 2: rain\n\n"},
		{"code", "Write a function for each:\n" + lots(1, 8, "- add @\n"), `{"pile": true, "list": "A", "one": "function", "many": "functions", "form": "code", "words": 9}`, marked("```js\nconst f@ = (x) => x + @;\n```"), "```js\nconst f1 = (x) => x + 1;\n\nconst f2 = (x) => x + 2;\n"},
	} {
		p := madePile(t, c.goal, c.says)
		if text := p.join(all(p, c.reply)); !strings.HasPrefix(text, c.want) {
			t.Errorf("%s:\n%s\nwant it to begin\n%s", c.name, text, c.want)
		}
	}
	// Several models have written these, each in its own way, and all get the same heading.
	ports := func(replies ...string) string {
		t.Helper()
		p := madePile(t, "A postcard from each:\n"+lots(1, 8, "@. Port N@\n"), `{"pile": true, "list": "A", "one": "place", "many": "places", "form": "text", "words": 60}`)
		var all strings.Builder
		for k, r := range replies {
			all.WriteString(lots(k+1, k+1, "[[@]]\n"+r+"\n"))
		}
		return p.join(p.read(all.String(), []int{0, 1, 2, 3, 4, 5, 6, 7}, false))
	}
	want := func(titles ...string) string {
		var all []string
		for _, title := range titles {
			all = append(all, "### "+title+"\n\nIt rains.\n\nCome soon.")
		}
		return strings.Join(all, "\n\n")
	}
	const rain = "It rains.\n\nCome soon."
	if text := ports(rain, "Port N@\n\n"+rain, "**Port N@**\n"+rain, "## Place @\n\n"+rain, "### @. Port N@\n"+rain, "Place @: Port N@\n"+rain, "@.\n"+rain, "PORT N@:\n"+rain); text != want("1. Port N1", "2. Port N2", "3. Port N3", "4. Port N4", "5. Port N5", "6. Port N6", "7. Port N7", "8. PORT N8") {
		t.Errorf("written in eight ways they're\n%s", text)
	}
	if text := ports("Port N@\n\n"+rain, "Port N@\n\n"+rain); text != want("1. Port N1", "2. Port N2") {
		t.Errorf("bare names on a line of their own are\n%s", text)
	}
	if text := ports("**Port N@**\n\n"+rain, "**Port N@**\n\n"+rain); strings.Contains(text, "#") || strings.Count(text, "**Port N") != 2 {
		t.Errorf("all of them marked the same way are\n%s", text)
	}
	if text := ports("**Port N@** in the rain.\n\nCome soon.", rain); text != "**Port N1** in the rain.\n\nCome soon.\n\n"+want("2. Port N2") {
		t.Errorf("one with its name in the first sentence and one without are\n%s", text)
	}
	if text := ports(rain, "Port N@"); text != want("1. Port N1")+"\n\nPort N2" {
		t.Errorf("one that's nothing but its name is\n%s", text)
	}
	// A gap in a list says what's missing there, and one that was in the request before stays one.
	p = madePile(t, "Translate:\n"+lots(1, 6, "@. One @.\n")+lots(9, 14, "@. One @.\n"), `{"pile": true, "list": "A", "one": "line", "many": "lines", "form": "text", "words": 3}`)
	some := all(p, lots(1, 14, "[[@]]\nEins @.\n"))
	delete(some, 2)
	delete(some, 9)
	delete(some, 10)
	if text := p.join(some); text != "1. Eins 1.\n2. Eins 2.\n\n*3 has no answer.*\n\n4. Eins 4.\n5. Eins 5.\n6. Eins 6.\n\n…\n\n9. Eins 9.\n10. Eins 10.\n11. Eins 11.\n\n*12 and 13 have no answer.*\n\n14. Eins 14." {
		t.Errorf("with gaps it's\n%s", text)
	}
	// A list that the request wants in an object of its own is put into it.
	goal := strings.Replace(strings.Replace(pileMails(9), `{"mail": 1,`, `{"replies": [{"mail": 1,`, 1), `"…"}`, `"…"}]}`, 1)
	p = madePile(t, goal, pileYes)
	if text := p.join(all(p, "["+strings.Join(mails, ",")+"]")); !strings.HasPrefix(text, "```json\n{\"replies\": [\n{\"mail\": 1,") || !strings.HasSuffix(text, "}\n]}\n```") {
		t.Errorf("in an object:\n%s", text)
	}
}

// An answer that begins with an amount or a time doesn't say its thing's number with that: "12.50 €" for the 12th stood without one,
// behind the 11th (Dec 29 2026).
func TestAPriceIsNoNumberOfItsThing(t *testing.T) {
	p := madePile(t, "Which price does each of these name?\n\n"+lots(1, 14, "@. A long review of a kettle with many words in it, which is no name of anything, and which speaks of what was paid for number @.\n"), `{"pile": true, "list": "A", "one": "review", "many": "reviews", "form": "text", "words": 2}`)
	if text := p.join(map[int]pileAnswer{9: {text: "10:30"}, 10: {text: "7.20 €"}, 11: {text: "12.50 €"}, 12: {text: "13. 3.10 €"}, 13: {text: "14"}}); text != "10. 10:30\n11. 7.20 €\n12. 12.50 €\n13. 3.10 €\n14. 14" {
		t.Errorf("the prices are\n%s", text)
	}
}

// A block of code that a model forgot to close ends with its answer, or all answers after it stand in it (Dec 29 2026).
func TestAnOpenBlockEndsWithItsAnswer(t *testing.T) {
	p := madePile(t, "An example for each.\n\n"+lots(1, 9, "@. Function f@\n"), `{"pile": true, "list": "A", "one": "function", "many": "functions", "form": "text", "words": 60}`)
	got := p.read("[[1]]\nLike this:\n```js\nlet a = 1;\n\n[[2]]\n~~~~md\n```\nb\n```\n~~~~\nTwo.\n\n[[3]]\nUse ```c``` there.\n```go\nd()\n```\n\n[[4]]\n````\n```\ne", []int{0, 1, 2, 3}, false)
	for i, want := range []string{"Like this:\n```js\nlet a = 1;\n```", "~~~~md\n```\nb\n```\n~~~~\nTwo.", "Use ```c``` there.\n```go\nd()\n```", "````\n```\ne\n````"} {
		if got[i].text != want {
			t.Errorf("the answer for %d is %q, want %q", i+1, got[i].text, want)
		}
	}
	if got = p.read("```\n[[1]]\nOne.\n\n[[2]]\nTwo.\n```", []int{0, 1}, false); got[0].text != "One." || got[1].text != "Two." { // all in one block
		t.Errorf("%q, %q", got[0].text, got[1].text)
	}
}

// An answer that is its thing's number, or begins with it, isn't taken for that: 4 as the result of the fourth problem, "9:00" for the ninth
// shop, "3. Oktober" for the third day. Only the explanation was left of the fourth.
func TestAResultThatIsItsNumber(t *testing.T) {
	p := madePile(t, "Solve each of these. The result first, and how you got it below.\n\n"+lots(1, 12, "@. A box holds 3 jars, and some more. How many?\n"), saysText("problem"))
	results := []int{9, 5, 7, 4, 11, 8, 2, 6, 3, 1, 12, 10}
	for _, form := range []string{"**%d**\n\nThree and the others make that.", "%d\n\nThree and the others make that."} {
		got := map[int]pileAnswer{}
		for i, n := range results {
			got[i] = p.textAnswer(fmt.Sprintf(form, n))
		}
		if text := p.join(got); !strings.Contains(text, "\n\n"+fmt.Sprintf(form, 4)) || strings.Count(text, "Three and the others") != 12 {
			t.Errorf("the fourth one's result is 4, and the reply has\n%s", text)
		}
	}
	// A quiz about days: the number before a whole day is the question's.
	days := madePile(t, "Answer each.\n\n"+lots(1, 9, "@. When was event @?\n"), saysText("question"))
	when := map[int]pileAnswer{}
	for i, s := range strings.Split("1. March 15, 44 BC|2. July 14, 1789|3. July 4, 1776|In 1492|5. May 8, 1945|6. Juni 1944|7. December 7th, 1941|8. October 1066|In 1989", "|") {
		when[i] = pileAnswer{text: s}
	}
	if want := "1. March 15, 44 BC\n2. July 14, 1789\n3. July 4, 1776\n4. In 1492\n5. May 8, 1945\n6. 6. Juni 1944\n7. December 7th, 1941\n8. 8. October 1066\n9. In 1989"; days.join(when) != want {
		t.Errorf("the days are\n%s\nwant\n%s", days.join(when), want)
	}
	shops := madePile(t, "When does each of these open?\n\n"+lots(1, 12, "@. The shop @\n"), saysText("shop"))
	got := map[int]pileAnswer{}
	for i, s := range strings.Split("9:00,9:30,3. Oktober,4.5 h,5. At five,6:30,[7] at seven,8.,9:00,10:00,12:00,**12.** at noon", ",") {
		got[i] = pileAnswer{text: s}
	}
	if want := "1. 9:00\n2. 9:30\n3. 3. Oktober\n4. 4.5 h\n5. At five\n6. 6:30\n[7] at seven\n8. 8.\n9. 9:00\n10. 10:00\n11. 12:00\n**12.** at noon"; shops.join(got) != want {
		t.Errorf("short ones are\n%s\nwant\n%s", shops.join(got), want)
	}
}

// The text about all the answers has none of them in it again, whatever its model has written there: it stood three times in
// a reply, all ten (Dec 27 2026). What somebody quotes stays, and so does what's new, above them or below.
func TestTheTextAboutAllHasNoAnswerAgain(t *testing.T) {
	line := `{"pile": true, "list": "A", "one": "question", "many": "questions", "form": "text", "words": 20, "also": "the hardest one", "where": %q}`
	goal := "Answer these.\n\n" + lots(1, 10, "@. What is @?\n") + "\nAt the end tell me in one line which was hardest."
	say := func(n int) string {
		return fmt.Sprintf("That's %d, as everybody knows who has counted to %d once.", n, n)
	}
	var got, short, long = map[int]pileAnswer{}, map[int]pileAnswer{}, map[int]pileAnswer{}
	for i := range 10 {
		got[i] = pileAnswer{text: say(i + 1)}
		short[i] = pileAnswer{text: fmt.Sprintf("kind %d", i%3)}
		long[i] = pileAnswer{text: fmt.Sprintf("No, not %d.", i)}
	}
	long[4] = pileAnswer{text: strings.TrimSpace(lots(1, 60, "word@ "))}
	below, above := madePile(t, goal, fmt.Sprintf(line, "after")), madePile(t, goal, fmt.Sprintf(line, "before"))
	mails := madePile(t, pileMails(9), strings.Replace(pileYes, `"also": ""`, `"also": "a total"`, 1))
	replies := mails.read(mailsOf(upTo(9)), []int{0, 1, 2, 3, 4, 5, 6, 7, 8}, false)
	all := func(p *pile, got map[int]pileAnswer) string { return p.join(got) }
	ten := all(below, got)
	for _, c := range []struct {
		name string
		p    *pile
		got  map[int]pileAnswer
		more string
		want string
	}{
		{"as it came that day", below, got, ten + "\n\n**The program has counted:**\n- 9 of the 10.\n\n**The answers:**\n\n" + ten + "\n\n---\n\n*At the end tell me in one line which was hardest.*\n\n**Number 6** was hardest.", "**Number 6** was hardest."},
		{"nothing else", below, got, "Here are the answers:\n\n" + ten, ""},
		{"nothing but the wish", below, got, ten + "\n\n*At the end tell me in one line which was hardest.*", ""},
		{"written another way", below, got, strings.ReplaceAll(strings.ReplaceAll(ten, "That's", "**That’s**"), ". **", ") **") + "\n\nNumber 6.", "Number 6."},
		{"broken off", below, got, "Number 6.\n\n" + ten[:len(ten)/2], "Number 6."},
		{"on top", above, got, "Ten answers for you.\n\n**The answers:**\n\n" + ten + "\n\nThat's all.", "Ten answers for you."},
		{"meant for the top, and below", above, got, ten + "\n\nTen answers for you.", "Ten answers for you."},
		{"in JSON", mails, replies, all(mails, replies) + "\n\nIn all: 5 euros.", "In all: 5 euros."},
		{"in JSON, with something in JSON after it", mails, replies, all(mails, replies) + "\n\n```json\n{\"total\": 5}\n```", "```json\n{\"total\": 5}\n```"},
		{"in JSON, with a program before it", mails, replies, "```py\nprint(5)\n```\n\n" + all(mails, replies), "```py\nprint(5)\n```"},
		{"short ones", below, short, all(below, short) + "\n\nThe most are of kind 0.", "The most are of kind 0."},
		{"the three best", below, got, "The best:\n1. " + say(1) + "\n2. " + say(2) + "\n3. " + say(3), "The best:\n1. " + say(1) + "\n2. " + say(2) + "\n3. " + say(3)},
		{"all of them, one much longer than the others", below, long, all(below, long) + "\n\nNumber 5.", "Number 5."},
		{"the longest once more", below, long, "The best is number 5:\n\n5. " + long[4].text, "The best is number 5:\n\n5. " + long[4].text},
		{"a few words of its own", below, got, "*At the end tell me in one line which was hardest.*\n\nNumber 6.", "*At the end tell me in one line which was hardest.*\n\nNumber 6."},
	} {
		if now := c.p.onlyNew(c.more, all(c.p, c.got), c.got); now != c.want {
			t.Errorf("%s: it's\n%s\nwant\n%s", c.name, now, c.want)
		}
	}
}

// A made-up thing is called what stands before the colon or the dash of its line in the list. When one of them has no such
// name, none has: some headings with a name and some with a number look like a mistake, as in the 24 shops of Dec 27 2026.
func TestWhatMadeUpThingsAreCalled(t *testing.T) {
	says := `{"pile": true, "list": "new", "one": "shop", "many": "shops", "form": "text", "words": 80}`
	for line, want := range map[string]string{
		"**The Salt Widow** — Maren Kolvig, keeper of harbour salts: black, pink and smoked": "The Salt Widow",
		"**Fen's Rope:** an old dockhand - he sells nothing but cordage":                     "Fen's Rope",
		"Auntie Pim's - seven steamer trays in a window":                                     "Auntie Pim's",
		"Half-Past: clocks that are wrong, 20:15 all day":                                    "Half-Past",
		"A stall for nets": "",
		"A stall that sells nets and ropes and everything else there is on a ship and has no name: nets": "",
	} {
		p := madePile(t, "Write 8 shops for a night market, about 80 words each.", says)
		if !p.takeList(lots(1, 8, "@. "+line+"\n"), 8) || p.things[2].name != want || p.things[2].text != "3. "+line {
			t.Errorf("%q is called %q, want %q", line, p.things[2].name, want)
		}
	}
	p := madePile(t, "Write 8 shops for a night market, about 80 words each.", says)
	if !p.takeList(lots(1, 7, "@. Shop N@: nets\n")+"8. A stall for nets\n", 8) || slices.ContainsFunc(p.things, func(th pileThing) bool { return th.name != "" }) {
		t.Errorf("some have names and one hasn't: %+v", p.things)
	}
	// A model that thinks aloud begins its list anew, and one leaves out the space after a number.
	p = madePile(t, "Write 8 shops for a night market, about 80 words each.", says)
	if !p.takeList(lots(1, 7, "@. Shop N@: nets\n")+"8. TBA, let me write them properly.\n\n"+lots(1, 8, "@.Stall N@: ropes\n"), 8) || p.things[7].name != "Stall N8" || strings.Contains(p.common, "TBA") {
		t.Errorf("of a list that was begun anew it takes %+v", p.things)
	}
}
