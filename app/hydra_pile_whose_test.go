package main

import (
	"fmt"
	"strings"
	"testing"
)

// Mails as people put them into one message: right below a long order, with who wrote each in brackets behind its number.
const (
	bagOrder = "Can you draft replies to these 9 customer emails for my little shop, Acme Bike Bags? Keep each reply friendly and under 4 sentences, sign off as Mia, reply in whatever language the customer wrote in, and include their order number whenever they gave one. " +
		"Our rules: what hasn't been used can come back for free within 30 days, and after that we offer 15% off the next order with the code RIDE15. What was broken on its way is replaced right away under 80 euros, and from 80 euros on we ask for a photo first, please."
	bagMails = `Email 1 (Anna Keller): Hi, I ordered the small bag (#AB-4102, 65 euros) and it arrived 12 days ago. It's just a bit small, can I return it?
Email 2 (Carlos Ruiz): Hola, recibí ayer mi pedido #AB-4118 y llegó con una rasgadura muy grande. ¿Me pueden enviar un reemplazo, por favor?
Email 3 (Ben Lund): Hey there, quick question before I buy: will the big one hold a laptop with 16 inches? Thanks!
Email 4 (Sophie Moreau): Bonjour, j'ai reçu ma sacoche (commande #AB-4144) il y a 38 jours. Est-ce que je peux encore la renvoyer ?
Email 5 (Tobias Hahn): Hallo, ich habe die Tasche aus Bestellung #AB-4172 gerade ausgepackt und sie ist kaputt. Können Sie mir bitte eine neue schicken?
Email 6 (Anna Lake): Hi, my order #AB-4185 has the wrong address on it. Can you change it before it goes out?
Email 7 (David Reed): My frame bag arrived with a broken zipper. I can't find the mail with my order number, sorry.
Email 8 (Amélie Petit): Bonjour, j'ai reçu la sacoche #AB-4371 il y a 22 jours et elle ne passe pas sur mon vélo. Est-ce que je peux la renvoyer ?
Email 9 (Ida Berg): Hi Mia, the bag from order #AB-4399 came with a crack in it. How do we get a new one started?`
)

// eachBagMail is the nine mails, each written as make has it, below their order.
func eachBagMail(sep string, make func(n int, who, text string) string) string {
	var all []string
	for i, m := range strings.Split(bagMails, "\n") {
		_, m, _ = strings.Cut(m, "(")
		who, text, _ := strings.Cut(m, "): ")
		all = append(all, make(i+1, who, text))
	}
	return bagOrder + "\n" + strings.Join(all, sep)
}

// However the name or a note stands behind a thing's number, each is found with all of its own words, also right below an order that's too long
// for a thing itself, and its answer is headed with it. Until Dec 31 2026 thirty such mails were no list, and three with a note in brackets among
// others were swallowed by the ones above them: nobody would have answered those.
func TestANameInBracketsBehindTheNumber(t *testing.T) {
	as := func(form string) string {
		return eachBagMail("\n", func(n int, who, text string) string {
			return strings.NewReplacer("@", fmt.Sprint(n), "WHO", who, "TEXT", text).Replace(form)
		})
	}
	some := func(with, without string, every int) string { // every so many are made otherwise
		return eachBagMail("\n", func(n int, who, text string) string {
			form := with
			if n%every == 0 {
				form = without
			}
			return strings.NewReplacer("@", fmt.Sprint(n), "WHO", who, "TEXT", text).Replace(form)
		})
	}
	for name, goal := range map[string]string{
		"with a colon": bagOrder + "\n" + bagMails, "in bold": as("**Email @ (WHO):** TEXT"), "with a dash": as("Email @ (WHO) – TEXT"), "above the mail": as("Email @ (WHO)\nTEXT"),
		"square ones": as("Email @ [WHO]: TEXT"), "as Germans write it": as("E-Mail @ (WHO): TEXT"), "nothing but the number": as("@ (WHO): TEXT"),
		"a long note":     as("Email @ (WHO, who has written to us twice already and would like to have an answer by the end of the week): TEXT"),
		"brackets within": as("Email @ (WHO (Ulm)): TEXT"),
		"some have none":  some("Email @ (WHO): TEXT", "Email @: TEXT", 4), "half of them have none": some("Email @ (WHO): TEXT", "Email @: TEXT", 2), "only some have one": some("Email @: TEXT", "Email @ (urgent): TEXT", 4),
		"some have one, with a hyphen":    some("E-Mail @:\nTEXT", "E-Mail @ (urgent):\nTEXT", 4),
		"some have none, above the mails": some("Email @ (WHO)\nTEXT", "Email @\nTEXT", 4), "only some have one, in lines of their own": some("Email @:\nTEXT", "Email @ (urgent):\nTEXT", 4),
		"no number": as("WHO: TEXT"), "a code": as("T-10@: TEXT"), "no mark behind the name": as("Email @ (WHO) TEXT"), "in words": as("Email @ from WHO: TEXT"),
	} {
		p, why := hydraPile(goal, "A", "email", "", "")
		if p == nil || len(p.things) != 9 {
			t.Errorf("%s: %s %+v\n%s", name, why, p, listsSaid(goal))
			continue
		}
		for i, m := range strings.Split(bagMails, "\n") {
			if _, text, _ := strings.Cut(m, "): "); !strings.HasSuffix(p.things[i].text, text) || strings.Count(p.things[i].text, "Email")+strings.Count(p.things[i].text, "E-Mail") > 1 {
				t.Errorf("%s: number %d is %q", name, i+1, p.things[i].text)
			}
		}
		if strings.Contains(p.common, "Carlos") || !strings.Contains(p.common, "RIDE15") {
			t.Errorf("%s: every part gets\n%s", name, p.common)
		}
	}
	// The one with a note is a thing of its own among others that have none, and not a piece of the one above it.
	mails := strings.Replace(lots(1, 12, "Email @: Hi, my bag @ broke, can I get a new one?\n"), "Email 5:", "Email 5 (urgent):", 1)
	if p, why := hydraPile("Answer each of these.\n\n"+mails, "A", "email", "", ""); p == nil || len(p.things) != 12 || strings.Contains(p.things[3].text, "bag 5") {
		t.Errorf("twelve of which the fifth has a note: %s %s", why, listsSaid(mails))
	}
	// Each answer stands under its name, also where the mails are as short as a name; in a table the number says more.
	for _, goal := range []string{bagOrder + "\n" + bagMails, "Answer each of these.\n\n" + ofEach("\n", "Email @ (NN): UU.")} {
		p, why := hydraPile(goal, "A", "email", "", "")
		if p == nil {
			t.Fatal(why)
		}
		want := fmt.Sprintf("### Email 1: %s\n\nHi Anna,\n\nYes.\n\n### Email 8: %s\n\nBonjour,\n\nOui.", p.things[0].by, p.things[7].by)
		if said := p.join(map[int]pileAnswer{0: {text: "Hi Anna,\n\nYes."}, 7: {text: "Bonjour,\n\nOui."}}); said != want || p.things[0].by != "Anna Keller" || p.heads(0, true) != "Email 1" {
			t.Errorf("the answers stand as\n%s", said)
		}
	}
	// A sentence that goes on behind its bracket is none.
	for name, text := range map[string]string{
		"years in sentences": "My diary.\n" + lots(2015, 2024, "In @ (the first good year) we sold bags.\n"), "how many": lots(1, 9, "I bought @ apples (red) today.\n"), "chapters": lots(1, 9, "Chapter @ (see below) tells how it goes on.\n"),
	} {
		for _, l := range listsIn(text) {
			if l.Kind == "numbers" {
				t.Errorf("%s: %s", name, listsSaid(text))
			}
		}
	}
}

// Mails come first now and then, and what's to be done with them stands at the end, in whatever words. A first one that's longer than a line
// of a list isn't taken for the order then: nobody would answer it, and the run would say that all are done.
func TestALongFirstMailIsNotTheOrder(t *testing.T) {
	first := "Hi, I've got two of these bags of yours and both of them leak at the seam. " + strings.Repeat("It rained, and all of my things got wet, and that's a pity. ", 6) + "Could you replace all of them?\n"
	for _, mails := range []string{first + lots(1, 9, "Hi, bag @ broke, can I get a new one?\n"), "Mia Berg: " + first + ofEach("\n", "NN: UU.") + "\n"} {
		for _, order := range []string{"\nReply to each of these.", "\nAnswer in a friendly tone.", "\nBitte freundlich beantworten.", "Friendly answers please, two sentences.", "\n## What to do\n\nReply to each of these."} {
			for _, l := range listsIn(mails + order) {
				if l.from() > 0 {
					t.Errorf("%q: %s", order, listsSaid(mails+order))
				}
			}
		}
	}
}

// The mails are there, so the question whether they're a pile says nothing of mails to make up.
func TestMailsThatAreThereAreNotMadeUp(t *testing.T) {
	goal := bagOrder + "\n" + bagMails
	for goal, want := range map[string]string{goal: "List A has 9 things.", strings.Replace(goal, "these 9", "these 12", 1): "List A has 9 things. The request asks for 12 customer emails."} {
		asked := ""
		if _, why := alikeOf(taskReq{Goal: goal}, listsIn(goal), false, func(q submitReq) (string, error) {
			asked = q.Messages[len(q.Messages)-1].Content
			return `{"why": "no", "pile": false}`, nil
		}); why != "no" || !strings.Contains(asked, want) || strings.Contains(asked, "made up") != strings.Contains(want, "asks for") {
			t.Errorf("%s: it's asked\n%s", why, asked)
		}
	}
}
