package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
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

// bagAnswers are answers to them with nothing wrong: each in its mail's language, to who wrote it, and with the number of the order where there's one.
var bagAnswers = strings.Split(`Hi Anna, thanks for writing about order #AB-4102! As long as the bag hasn't been used you can send it back for free.
Hola Carlos, sentimos mucho lo de su pedido #AB-4118. Mañana le enviamos una bolsa nueva, y no tiene que devolver la otra.
Hi Ben, yes, it will: there's room for a laptop with 16 inches, and for the charger as well.
Bonjour Sophie, merci pour votre message. Les 30 jours sont passés pour la commande #AB-4144, mais vous avez 15 % avec le code RIDE15.
Hallo Tobias, das tut uns leid! Für die Bestellung #AB-4172 schicken wir Ihnen gleich eine neue Tasche, und die alte können Sie behalten.
Hi Anna, we've changed the address of your order #AB-4185, and it will go out today.
Hi David, sorry about the zipper! We'll send you a new bag, and you don't have to look for that mail.
Bonjour Amélie, merci pour votre message. Vous pouvez nous renvoyer la sacoche de la commande #AB-4371, et c'est gratuit.
Hi Ida, we're sorry about the crack. Could you send us a photo of the bag from order #AB-4399? Then a new one is on its way.`, "\n")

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

// The answers are headed with who wrote, also where the model calls the mails otherwise than the message does. What stands in brackets in a list
// with nothing but numbers belongs to what the thing is about, "1. [bug] – Login fails".
func TestWhatTheAnswersAreHeadedWith(t *testing.T) {
	for _, c := range []struct{ goal, one, want string }{
		{"Answer each of these.\n\n" + strings.ReplaceAll(bagMails, "Email ", "Mail "), "email", "Email 1: Anna Keller|Email 2: Carlos Ruiz"}, {"Check each of these claims.\n\n" + ofEach("\n", "Claim @ (NN): a bill from CC over @0 euros, for a night and a meal."), "expense claim", "Expense claim 1: Anna Keller|Expense claim 2: Ben Lund"},
		{"Write a short reply to each ticket:\n\n" + ofEach("\n", "@. [bug] – UU"), "ticket", "[bug] – The kettle leaks since day one|[bug] – My parcel has not arrived"},
		{"A line for each town:\n\n" + strings.Replace(ofEach("\n", "@. CC"), "4. Ulm", "4. (optional): Ulm", 1), "town", "Bonn|Graz"},
	} {
		p, why := hydraPile(c.goal, "A", c.one, "", "")
		if p == nil {
			t.Fatal(why)
		}
		if got := p.heads(0, false) + "|" + p.heads(1, false); got != c.want {
			t.Errorf("%q: %q", c.goal[:40], got)
		}
	}
	// And a model that leaves out the marks, and heads its answers so itself: the name stays with the heading.
	p, _ := hydraPile(bagOrder+"\n"+bagMails, "A", "email", "", "")
	for _, form := range []string{"**Email @ (NN)**\n\nTT", "Email @ (NN):\nTT", "**Email @ (NN):** TT"} {
		var all []string
		for _, n := range []int{4, 5} {
			all = append(all, strings.NewReplacer("@", fmt.Sprint(n), "NN", p.things[n-1].by, "TT", bagAnswers[n-1]).Replace(form))
		}
		if got := p.read(strings.Join(all, "\n\n"), []int{3, 4}, false); got[3].text != bagAnswers[3] || got[4].text != bagAnswers[4] {
			t.Errorf("%q: %q and %q", form, got[3].text, got[4].text)
		}
	}
	if got := p.read("Email 4: (Yes) – we do, for the order #AB-4144.\n\nEmail 5: (No) – we don't.", []int{3, 4}, false); !strings.HasPrefix(got[3].text, "(Yes)") {
		t.Errorf("an answer that begins with a bracket: %q", got[3].text)
	}
}

// A heading says a mail's number once, however that's spelled: "E-Mail 3:" in the message, and "email" or "Mail" by the model, gave "### 3. E-Mail 3".
func TestAHeadingSaysTheNumberOnce(t *testing.T) {
	for _, c := range []struct{ word, one, want string }{{"E-Mail", "Mail", "### Mail 1"}, {"E-Mail", "email", "### Email 1"}, {"E-mail", "E-Mail", "### E-Mail 1"}, {"Mail", "email", "### Email 1"}, {"Email", "Mail", "### Mail 1"}, {"Ticket", "ticket", "### Ticket 1"}} {
		p, why := hydraPile("Beantworte jede dieser Nachrichten.\n\n"+ofEach("\n\n", c.word+" @:\nHallo, UU.\nNN"), "A", c.one, "", "")
		if p == nil {
			t.Fatal(why)
		}
		got := map[int]pileAnswer{}
		for i := range p.things {
			got[i] = pileAnswer{text: "Hallo,\n\nwir kümmern uns gleich darum."}
		}
		if text := p.join(got); !strings.HasPrefix(text, c.want+"\n\nHallo,") {
			t.Errorf("%s 1, which a model calls %s: %q", c.word, c.one, text[:40])
		}
	}
}

// A word about the letter doesn't take the letter's place, though the number is in it now: the customer would get that. A shorter letter does.
func TestAWordAboutTheLetterIsNoLetter(t *testing.T) {
	p, _ := hydraPile("Answer each of these emails in at most 60 words, and include the order number in each reply.\n\n"+bagMails, "A", "email", "", `, "checks": [{"most_words": 60}]`)
	of := func(n int, text string) pileAnswer {
		return pileAnswer{text: text, of: p.things[n-1].text, tongue: p.things[n-1].tongue}
	}
	without, with := strings.Replace(bagAnswers[5], " #AB-4185", "", 1), bagAnswers[5]
	for _, c := range []struct {
		what, was, now string
		better         bool
	}{
		{"put right", without, with, true}, {"only a word about it", without, "I've added the order number AB-4185.", false}, {"a word about a short one", "Hi Anna, we've changed that.", "I've added the number AB-4185.", false},
		{"a shorter letter", without, "Hi Anna, the address of order AB-4185 is right now.", true}, {"one that was too long", strings.Repeat(without+" ", 6), with, true},
		{"a word about it that greets", strings.Repeat(without+" ", 2), "Hi! I've added the order number AB-4185 now, as you asked.", false},
		{"with no name in its greeting", without, strings.Replace(with, "Hi Anna", "Hi there", 1), true}, {"not to somebody else any more", strings.Replace(with, "Hi Anna", "Hi Sophie", 1), strings.Replace(with, "Hi Anna", "Hello", 1), true},
		{"a word about the name", strings.Replace(with, "Hi Anna", "Hi Sophie", 1), "I've put the right name into the greeting of this one.", false},
		{"in English for one in Russian", "Здравствуйте, Анна! Мы изменили адрес вашего заказа, и он будет отправлен уже сегодня. Большое спасибо за ваше письмо!", with, true}, // which has twice as many bytes
	} {
		if got := better(of(6, c.now), of(6, c.was), true, p); got != c.better {
			t.Errorf("%s: it's taken: %v", c.what, got)
		}
	}
}

// greetFaults is what a program says of an answer to the n-th thing.
func greetFaults(p *pile, n int, said string) string {
	th := p.things[n-1]
	_, why := p.faults([]int{n - 1}, map[int]pileAnswer{n - 1: {text: said, of: th.text, tongue: th.tongue}}, &ruleWatch{})
	return strings.Join(why, " ")
}

// An answer that greets by another customer's name goes back, and nothing that could be right: two have the same first name, one is greeted by
// how they sign, the request or its notes name somebody, and a word that isn't a name.
func TestAnAnswerGreetsItsOwn(t *testing.T) {
	p, _ := hydraPile("Answer each of these emails to our shop. We're Mia and Jo.\n\n"+strings.Replace(bagMails, "Ben Lund", "Dr. Amelie Lund", 1), "A", "email", "", "")
	for _, c := range []struct {
		n          int
		said, want string
	}{
		{8, "Bonjour Sophie", "it greets “Sophie”, a name from another email; the name in this one is Amélie Petit."},
		{8, "## Email 8 (Sophie Moreau)\n\nBonjour Madame Moreau", "it greets “Madame Moreau”, a name from another email; the name in this one is Amélie Petit."},
		{2, "¡Buenas tardes, Ida", "it greets “Ida”, a name from another email; the name in this one is Carlos Ruiz."},
		{1, "Hi Anna Lake", "it greets “Anna Lake”, a name from another email; the name in this one is Anna Keller."},
		{1, "Hi Anna", ""}, {6, "Hi Anna", ""}, {8, "Bonjour Amélie", ""}, {8, "Bonjour Amelie", ""}, {3, "Hi Amélie", ""}, {9, "Hi Mia", ""}, {3, "Hi Mia", ""}, {3, "Hi Jo", ""},
		{5, "Hallo zusammen", ""}, {5, "Guten Tag Herr Hahn", ""}, {7, "Hi there", ""}, {7, "Dear customer", ""}, {7, "Hi Dave", ""}, {7, "Hi Dr. Reed", ""},
		{7, "Thanks, and tell Ida", ""}, {7, "Sorry about that", ""}, {7, "We've asked Carlos Ruiz", ""},
	} {
		if c.want != "" {
			c.want = fmt.Sprintf("Email %d: %s", c.n, c.want)
		}
		if got := greetFaults(p, c.n, c.said+", thanks for your message! We'll see to it today. Mia"); got != c.want {
			t.Errorf("%d, %q: %q", c.n, c.said, got)
		}
	}
	// Nor does the request have to speak of answers, where people write themselves.
	if p, _ := hydraPile("Please take care of these emails for my shop.\n\n"+bagMails, "A", "email", "", ""); greetFaults(p, 8, "Bonjour Sophie, oui.") == "" {
		t.Error("where nothing speaks of answers, another one's name isn't seen")
	}
	p.notes = "Every answer goes to our colleague Ida."
	if got := greetFaults(p, 2, "Hi Ida, a customer needs a new bag."); got != "" {
		t.Errorf("the notes name whom they're all for: %q", got)
	}
	p.notes = ""
	right, wrong := pileAnswer{text: "Bonjour Amélie, oui.", of: p.things[7].text}, pileAnswer{text: "Bonjour Sophie, oui.", of: p.things[7].text}
	if !better(right, wrong, true, p) || better(wrong, right, true, p) {
		t.Error("the one to somebody else counts as no worse")
	}
	// Who writes with other letters may be greeted with ours, and two names of two people are nobody else's.
	p, _ = hydraPile("Answer each of these emails to our shop.\n\n"+strings.NewReplacer("Ben Lund", "Анна Келлер", "Tobias Hahn", "Carlos Lake").Replace(bagMails), "A", "email", "", "")
	if got := greetFaults(p, 3, "Hello Anna,\n\nyes, it will.") + greetFaults(p, 1, "Hi Sophie Hill,\n\nyes, you can.") + greetFaults(p, 6, "Hi Carlos,\n\nyes."); got != "Email 6: it greets “Carlos”, a name from another email; the name in this one is Anna Lake." {
		t.Errorf("somebody with other letters, and a name that's nobody's: %q", got)
	}
	// Where a note stands in place of a name, nobody is told that it's the name; and in a table the reply is looked at.
	p, _ = hydraPile("Answer each of these.\n\n"+strings.Replace(bagMails, "Tobias Hahn", "VIP", 1), "A", "email", `, "form": "table", "fields": ["what they want", "reply"]`, "")
	got := p.read(`[{"#": 5, "what they want": "a new bag", "reply": "Hallo Anna, wir schicken eine neue."}, {"#": 6, "what they want": "Ida Berg's order", "reply": "Hi Anna, we've changed it."}]`, []int{4, 5}, false)
	if _, said := p.faults([]int{4, 5}, got, &ruleWatch{}); strings.Join(said, " ") != "Email 5: it greets “Anna”, a name from another email." {
		t.Errorf("in a table: %q", said)
	}
	// From whom it is stands at the end, in a mail program's lines, or in a row of a table.
	for name, goal := range map[string]string{
		"signed": potAsk + potMails, "a mail program": "Answer each of these.\n\n" + ofEach("\n\n", "From: NN <n@@example.com>\nSubject: Order QQ\n\nHello,\n\nTT."),
		"a mail program without names": "Answer each of these.\n\n" + ofEach("\n\n", "From: n@@example.com\nSubject: Order QQ\n\nHello,\n\nTT.\n\nNN"), "in German, without names": "Beantworte jede dieser Mails.\n\n" + ofEach("\n\n", "Von: n@@example.com\nBetreff: Bestellung QQ\n\nHallo,\n\nTT.\n\nNN"), "with a von in it": strings.ReplaceAll("Answer each of these.\n\n"+ofEach("\n", "Mail @ (NN): UU."), "David Reed", "David von Reed"),
		"a mail program below a number": "Answer each of these.\n\n" + ofEach("\n\n", "Mail @\nSubject: Order QQ\nFrom: NN <n@@example.com>\n\nHello,\n\nTT."), "above the mail": "Answer each of these.\n\n" + ofEach("\n\n", "Mail @ – NN\nHello, TT."),
		"with a town below the name": "Answer each of these.\n\n" + ofEach("\n\n", "Mail @\nHello,\n\nTT.\n\nBest regards,\nNN\nSalt Lake City\n+49 151 234567"), "from a phone": "Answer each of these.\n\n" + ofEach("\n\n", "Mail @\nHello,\n\nTT.\n\nThanks\nNN\n\nSent from my phone"),
		"with who wrote":                "Answer each of these.\n\n" + ofEach("\n", "@. NN wrote: UU."),
		"a name with small words in it": strings.ReplaceAll("Answer each of these.\n\n"+ofEach("\n", "Mail @ (NN): UU."), "David Reed", "David van der Reed"),
		"with a closing":                "Answer each of these.\n\n" + ofEach("\n\n", "Mail @\nHello,\n\nTT.\n\nBest regards,\nNN"),
		"in front":                      "Answer each of these.\n\n" + ofEach("\n", "@. NN – UU."), "in words": "Answer each of these.\n\n" + ofEach("\n", "Mail @ from NN: UU."), "a table": "Answer each of these.\n\n| Name | Mail |\n|---|---|\n" + ofEach("\n", "| NN | UU. |"),
	} {
		p, why := hydraPile(goal, "A", "mail", "", "")
		if p == nil {
			t.Fatal(why)
		}
		other := firstOf(p.things[3].author, p.things[3].name)
		if got := greetFaults(p, 2, "Hi "+other+", yes."); other == "" || !strings.Contains(got, "it greets “"+other+"”") {
			t.Errorf("%s: %q greeted in another one's answer: %q", name, other, got)
		} else if atEnd := strings.HasPrefix(name, "signed") || strings.Contains(name, "without names") || strings.HasPrefix(name, "with a closing") || strings.HasPrefix(name, "with a town") || name == "from a phone"; atEnd && strings.Contains(got, "the name in this one") {
			t.Errorf("%s: what stands at the end may be a town: %q", name, got)
		}
		if got := greetFaults(p, 4, "Hi "+other+", yes."); got != "" {
			t.Errorf("%s: %q greeted in the own one: %q", name, other, got)
		}
	}
}

// How somebody is greeted whose name nobody knows is no name, though a message has that word with a capital; nor is one teacher whom all notes
// are for, though only one of them names her. Every answer would go back for it.
func TestAGreetingWithoutAName(t *testing.T) {
	for _, c := range []struct{ ask, mails, one, hello string }{
		{"Beantworte jede dieser Nachrichten freundlich.", "Meine Tasche ist kaputt, was nun?|Wann kommt mein Paket an?|Ich bin seit Jahren Kundin bei Ihnen und warte noch immer.|Gibt es die Tasche auch in Blau?|Der Reißverschluss klemmt.|Kann ich die Farbe tauschen?|Wie wasche ich die Tasche?|Passt ein Laptop hinein?|Ich habe die falsche bekommen. Ihre Kundin", "Nachricht", "Liebe Kundin"},
		{"Write a friendly reply to each of these messages.", "My bag broke, what now?|When will my parcel arrive?|I've been a Valued Customer for years.|Does it come in blue?|The zipper is stuck. Valued Customer|Can I swap the color?|How do I wash the bag?|Will a laptop fit in it?|I got the wrong one.", "message", "Dear Valued Customer"},
		{"Responde con amabilidad a cada uno de estos mensajes.", "Mi bolsa se rompió, ¿qué hago?|¿Cuándo llega mi paquete?|Soy Cliente desde hace años y sigo esperando.|¿La hay en azul?|La cremallera se atasca.|¿Puedo cambiar el color?|¿Cómo lavo la bolsa?|¿Cabe un portátil?|Me llegó la equivocada.", "mensaje", "Estimado Cliente"},
		{"Réponds gentiment à chacun de ces messages.", "Mon sac est cassé, que faire ?|Quand arrive mon colis ?|Je suis Client depuis des années et j'attends toujours.|Existe-t-il en bleu ?|La fermeture est coincée.|Puis-je changer la couleur ?|Comment laver le sac ?|Un ordinateur rentre-t-il dedans ?|J'ai reçu le mauvais.", "message", "Cher Client"},
		{"Beantworte jede dieser Zuschriften freundlich.", "Der Artikel war gut.|Wann kommt das nächste Heft?|Ich bin seit Jahren Leserin.|Warum wird es teurer?|Mir fehlt das Rätsel.|Darf ich etwas schreiben?|Mein Heft war nass.|Gibt es das auch im Netz?|Ich kündige.", "Zuschrift", "Liebe Leserin"},
	} {
		mails := strings.Split(c.mails, "|")
		for _, marks := range []string{"- ", "@. ", ""} {
			var all []string
			for i, m := range mails {
				all = append(all, strings.Replace(marks, "@", fmt.Sprint(i+1), 1)+m)
			}
			p, why := hydraPile(c.ask+"\n\n"+strings.Join(all, "\n"), "A", c.one, "", "")
			if p == nil {
				t.Fatal(why)
			}
			if got := greetFaults(p, 1, c.hello+",\n\nthank you for your message. We'll see to it right away."); got != "" {
				t.Errorf("%q, marked %q: %q", c.hello, marks, got)
			}
		}
	}
	// Nor is what a poem is about, though another one is about that.
	for _, c := range []struct{ ask, things, hello, want string }{
		{"Write a poem for each of these.", "Spring|Summer|Autumn|Winter|Morning|Evening|Rain|Snow|Wind", "Hello Autumn", ""},
		{"Write a poem for each of these.", "Spring: eight lines|Summer: six lines|Autumn: ten lines|Winter: four lines|Morning: no rhymes|Evening: short lines|Rain: slow|Snow: quiet|Wind: fast", "Hello Autumn", ""},
		// Where nobody is answered, a list has no names at all, also where the jobs, the events or the products look like some. Seven of ten right
		// letters to a "Hiring Manager" went back since one of the jobs was that of a marketing manager (Jan 1 2027).
		{"Write a short cover letter for each of these jobs. I've been responsible for a warehouse for ten years.", "Software Engineer|Marketing Manager|Data Analyst|Project Manager|Office Assistant|Warehouse Lead|Sales Representative|Night Nurse", "Dear Hiring Manager", ""},
		{"Write a cover letter for each of these jobs.", "Software Engineer: apps for farms|Marketing Manager: plans campaigns|Data Analyst: reads numbers|Project Manager: builds homes|Office Assistant: mail and calls|Warehouse Lead: two shifts|Store Manager: opens at 7|Night Nurse: nights", "Dear Manager", ""},
		{"Write a short letter home about each of these for our primary school.", "School Trip|Parents Evening|Sports Day|New Lunch Menu|Book Fair|Head Lice|Summer Concert|Lost Property", "Dear Parents", ""},
		{"Write a short promo email for each of these products.", "Milk Frother|Coffee Grinder|Tea Kettle|Travel Mug|Cold Brew Kit|Espresso Cups|Dog Bowl|Cat Bed", "Hey Coffee Lovers", ""},
		{"Write a bedtime story for each of these.", "The Sleepy Bear|The Brave Fox|The Lost Star|The Little Boat|The Green Hat|The Kind Wolf|The Loud Owl|The Last Apple", "“Hello, Fox", ""},
		// Nor is a letter that's only put right from somebody else, or one that's passed on, to who wrote it.
		{"Correct each of these letters by my pupils.", "Mia: Dear Toom, how are you? I has a dog.|Tom: I likes football.|Lena: We was at the sea.|Ben: I am ten yers old.|Ida: What is you hobby?|Max: I goes by bus.|Eva: My name are Eva.|Jo: I have two cat.", "Dear Tom", ""},
		{"Forward each of these mails to whoever of the others can help.", "Ben Lund: My bike is broken, who can help?|Anna Keller: I can repair bikes.|Carla Moss: I have flour left.|David Reed: Who has flour?|Eva Hill: I need a tent.|Finn Park: I have two tents.|Greta Hahn: Who can drive me?|Ida Berg: I drive to town on Monday.", "Hi Anna", ""},
		{"Write a birthday card for each of these people.", "Anna Keller|Ben Lund|Carla Moss|David Reed|Eva Hill|Finn Park|Greta Hahn|Ida Berg", "Dear Ida", ""},
		{"Write a reply to each of these people.", "Anna Keller|Ben Lund|Carla Moss|David Reed|Eva Hill|Finn Park|Greta Hahn|Ida Berg", "Dear Ida", "Entry 1: it greets “Ida”, a name from another entry."},
		// And where somebody is, a name is one person's: a job ad that says "we" is from no Hiring Manager, nor is a parent or a neighbor one.
		{"Answer each of these job ads.", "Software Engineer: We build apps for farms.|Marketing Manager: We need somebody who plans.|Data Analyst: We have a lot of numbers.|Project Manager: We build homes.|Office Assistant: We need help.|Hiring Lead: We grow.|Store Manager: We open in May.|Night Nurse: We need you at night.", "Dear Hiring Manager", ""},
		{"Answer each of these emails to our school.", "Mother of Mia: Can she leave early?|Father of Tom: Who won the game?|Parent: When is the next holiday?|Teacher: I need more chalk.|Neighbor: Your bell is too loud, can you turn it down?|Student: I lost my key.|Coach: We need the gym.|Anna Keller: What now?", "Dear Parent", ""},
	} {
		p, why := hydraPile(c.ask+"\n\n- "+strings.ReplaceAll(c.things, "|", "\n- "), "A", "entry/entries", "", "")
		if p == nil {
			t.Fatal(why)
		}
		if got := greetFaults(p, 1, c.hello+",\nhow are you today, and what will you bring us?"); got != c.want {
			t.Errorf("%q: %q", c.things, got)
		}
	}
	p, _ := hydraPile("Parents have sent us these emails. For each, write a short note to the class teacher that says what the parent wants.\n\n"+strings.Replace(ofEach("\n", "Email @ (NN): UU."), ": ", ": Ms. Weber never answers. ", 1), "A", "email", "", "")
	for i := range p.things {
		if got := greetFaults(p, i+1, "Dear Ms. Weber,\n\na parent has written to us and would like to have an answer soon."); got != "" {
			t.Errorf("one teacher for all: %q", got)
		}
	}
}

// Who wants the number of the order in each reply gets it, where a mail gives one: a program reads the wish in the request and the number in
// the mail, and no model has to think of it.
func TestTheNumberThatAMailGives(t *testing.T) {
	p, _ := hydraPile(bagOrder+"\n"+bagMails, "A", "email", "", "")
	got, all := map[int]pileAnswer{}, []int{}
	for i, th := range p.things {
		got[i], all = pileAnswer{text: "Thanks, we'll see to it.", of: th.text}, append(all, i)
	}
	got[3], got[4], got[7] = pileAnswer{text: "Oui, la commande AB4144.", of: p.things[3].text}, pileAnswer{text: "Ja, #AB-4172.", of: p.things[4].text}, pileAnswer{text: "Bonjour Sophie, oui.", of: p.things[7].text}
	w := &ruleWatch{}
	w.saw(p, got)
	bad, said := p.faults(all, got, w)
	if fmt.Sprint(bad) != "[0 1 5 7 8]" || said[0] != "Email 1: it doesn't name the order number, AB-4102." {
		t.Errorf("%v go back: %q", bad, said)
	}
	const greets = "Email 8 still breaks a rule: it greets “Sophie”, a name from another email; the name in this one is Amélie Petit. "
	if note, want := p.stillWrong(got, w), greets+"5 emails don't name the order number, though the customer gave it: 1, 2, 6, 8 and 9."; note != want {
		t.Errorf("the note says %q", note)
	}
	if p := madePile(t, bagOrder+"\n"+bagMails, `{"pile": true, "list": "A", "one": "email", "many": "emails", "form": "text", "words": 60}`); len(p.rules) != 2 || p.rules[1].Number != "order number" { // a long task has it too
		t.Errorf("the rules are %+v", p.rules)
	}
	if p, _ := hydraPile(bagOrder+"\n"+bagMails, "A", "email", "", `, "checks": [{"has": "Mia"}, {"has": "RIDE15"}]`); len(p.rules) != 4 || p.rules[3].Number != "order number" { // and beside what a model names
		t.Errorf("with a model's own the rules are %+v", p.rules)
	}
	// Where models stand by their answers nobody is sent back for it any more, as with any rule: it may be a wish that was misread. But that the
	// number isn't there anybody can see, so the person hears of it.
	for range pileStands {
		w.cameBack(p, got[0], got[0])
	}
	if bad, said := p.faults(all, got, w); fmt.Sprint(bad) != "[7]" || len(said) != 1 {
		t.Errorf("after four that stood as they were %v go back: %q", bad, said)
	}
	if note := p.stillWrong(got, w); !strings.Contains(note, " 5 emails don't name the order number, though the customer gave it: ") {
		t.Errorf("and the note says %q", note)
	}
	if note := p.stillWrong(map[int]pileAnswer{0: got[0], 3: got[3]}, w); note != "Email 1 doesn't name the order number, AB-4102, though the customer gave it." {
		t.Errorf("of one it says %q", note)
	}
	// In other words, in other languages, and with what a mail may have beside it: a product's code, an invoice's number, how many somebody wants.
	for _, c := range []struct{ ask, mails, called, gives string }{
		{"Beantworte jede dieser Mails, und nenne die Bestellnummer.", "Mail @: Wo bleibt meine Bestellung Nr. 471@?|Mail 3: Meine Rechnung 4712 ist falsch.|Mail 5: Ich möchte 1500 davon.", "Bestellnummer", "1 2 4 6 7 8 9"},
		{"Answer each of these and include the order number.", "Email @: My order 471@ is late.|Email 2: I'd like to order 4712 mugs.|Email 4: The invoice #4714 is wrong.|Email 7: Order #4717 and order #4718 came together.", "order number", "1 3 5 6 7 8 9"},
		{"Answer each of these and include the order number.", "Email @: My order #AB-410@ is late.|Email 5: Order 4715 was quicker than #AB-4105.|Email 6: My order 4716 at another shop came at once.", "order number", "1 2 3 4 5 7 8 9"},
		{"Answer each of these and include the order number.", "Email @: The RB-20@ is broken.|Email 2: The RB-202 of order #4712 is broken.|Email 7: The RB-207 of order #4717 is broken.", "order number", "2 7"},
		{"Reply to each of these, and mention the ticket number.", "Ticket #204@: it leaks.|Ticket #2043: order 4711 leaks.", "ticket number", "1 2 3 4 5 6 7 8 9"},
		// What's made like the orders' numbers and is none: a product by itself, an amount, how many, a year, a flat, a customer's number, a store.
		{"Answer each of these and include the order number.", "Email @: My order #AB-410@ is late.|Email 5: Is the AB-2000 in stock?|Email 7: I got AB-4107 yesterday.", "order number", "1 2 3 4 6 8 9"},
		{"Answer each of these and include the order number.", "Email @: My order #104@ is late.|Email 2: My order was 1299 € and I need an invoice.|Email 3: New order: 1200 flyers in A5, please.|Email 4: We've moved to Apt #412.|Email 5: My customer number is #20417.|Email 6: Is store #2041 open on Sunday?|Email 7: I still have the form of order 2019.|Email 8: Order 1048 arrived broken.", "order number", "1 8 9"},
		{"Answer each of these and include the order number.", "Email @: Does the RB-20@ fit a frame of 26 inches? I'd like 150 of them for 1299 euros.", "", ""},
		{"Answer each of these and include the order number.", "Email @: Is the bag with 2@ liters in stock?|Email 4: Where's my order 4711?", "", ""},
	} {
		makes := strings.Split(c.mails, "|")
		var mails []string
		for n := 1; n <= 9; n++ {
			m := strings.ReplaceAll(makes[0], "@", fmt.Sprint(n))
			for _, other := range makes[1:] {
				if head, _, _ := strings.Cut(m, ": "); strings.HasPrefix(other, head+": ") {
					m = other
				}
			}
			mails = append(mails, m)
		}
		p, why := hydraPile(c.ask+"\n\n"+strings.Join(mails, "\n"), "A", "mail", "", "")
		if p == nil {
			t.Fatal(why)
		}
		called, gives := "", []string{}
		for _, r := range p.rules {
			if r.Number == "" {
				continue
			}
			called = r.Number
			for i, th := range p.things {
				if r.breaks(p, pileAnswer{text: "Yes.", of: th.text}) != "" {
					gives = append(gives, fmt.Sprint(i+1))
				}
			}
		}
		if got := strings.Join(gives, " "); called != c.called || got != c.gives {
			t.Errorf("%q: it's called %q, and %q give one, in\n%s", c.ask, called, got, strings.Join(mails, "\n"))
		}
	}
}

// A help desk's own number on each mail is none of an order's: no right answer goes back for it, and nobody is told to write it to a customer as
// the order's. What a mail calls its order is still asked for, also where both have four digits (Jan 1 2027).
func TestAHelpDesksNumberIsNotTheOrders(t *testing.T) {
	const order = "Answer each of these emails for our shop, and include the order number in each reply.\n\n"
	texts := []string{"Hi, my order 4102 came with a broken lamp in it. Can I have a new one?", "I bought the lamp from you (order 4118) and it's too bright. Can I send it back?", "Is the small lamp in stock?", "Where is order number 4121? I've waited for two weeks.",
		"Order 4130 is the wrong color, and I don't like it.", "Do you ship to Spain?", "I'd like to cancel order 4144, please.", "My order #4159 has no manual in it.", "Can I get an invoice for order 4163?", "My lamp flickers (order 4172). What should I do?"}
	gives := []string{"4102", "4118", "", "4121", "4130", "", "4144", "4159", "4163", "4172"}
	for name, c := range map[string]struct {
		make  string // # is the desk's number, and TT what the mail says
		first int    // of those numbers
		says  bool   // the mails say their order's
	}{
		"above each":                 {"#NN A question\nTT", 48213, true},
		"in each subject":            {"Subject: [#NN] A question\nFrom: someone@example.com\n\nTT", 48213, true},
		"behind it":                  {"From: someone@example.com\nSubject: Re: A question (#NN)\n\nTT", 48213, true},
		"as a heading":               {"## #NN\n\nTT", 48213, true},
		"behind what one cancels":    {"Subject: SS (#NN)\n\nTT", 48213, true},
		"with a name":                {"Email @ (Mia Berg, #NN): TT", 48213, true},
		"with four digits":           {"Subject: [#NN] A question\nFrom: someone@example.com\n\nTT", 7213, true},
		"and nobody says an order's": {"Subject: [#NN] A question\nFrom: someone@example.com\n\nTT", 48213, false},
	} {
		var mails []string
		for i, text := range texts {
			subject := "A question"
			if i == 6 {
				subject = "Cancel order" // and the desk's number right behind that
			}
			if !c.says {
				text = "Is the small lamp in stock, in green?"
			}
			mails = append(mails, strings.NewReplacer("NN", fmt.Sprint(c.first+3*i), "SS", subject, "TT", text, "@", fmt.Sprint(i+1)).Replace(c.make))
		}
		p, why := hydraPile(order+strings.Join(mails, "\n\n---\n\n"), "A", "email", "", "")
		if p == nil || len(p.things) != len(texts) {
			t.Fatalf("%s: %s, %+v", name, why, p)
		}
		for i := range p.things {
			want := ""
			if c.says && gives[i] != "" {
				want = "it doesn't name the order number, " + gives[i]
			}
			if said := greetFaults(p, i+1, "Thanks for your mail, we'll see to it today."); !strings.Contains(said, want) || want == "" && said != "" {
				t.Errorf("%s: of an answer without a number to the %d. it says %q", name, i+1, said)
			}
			if said := greetFaults(p, i+1, "Thanks for your mail about order "+gives[i]+", we'll see to it today."); said != "" {
				t.Errorf("%s: a right answer to the %d. goes back: %q", name, i+1, said)
			}
		}
	}
	// Who wants the help desk's own number gets that one, without a word for it on the mails.
	var mails []string
	for i, text := range texts {
		mails = append(mails, fmt.Sprintf("#%d A question\n%s", 48213+3*i, text))
	}
	p, why := hydraPile("Answer each of these emails, and include the ticket number in each reply.\n\n"+strings.Join(mails, "\n\n---\n\n"), "A", "email", "", "")
	if p == nil {
		t.Fatal(why)
	}
	if said := greetFaults(p, 1, "We'll see to it."); said != "Email 48213: it doesn't name the ticket number, 48213." {
		t.Errorf("the ticket's own: %q", said)
	}
}

// How people write such a number, and what's none of an order's.
func TestANumberInAMail(t *testing.T) {
	for text, want := range map[string]string{
		"I ordered the bag (#AB-4102, $65) 12 days ago": "AB-4102", "Order 1042 still says packed": "1042", "my order number is 20417": "20417", "Order No. 20417": "20417", "Order-ID: 20417": "20417", "order id AB4102": "AB4102", "about order #8841—I need": "8841",
		"meine Bestellnummer 20417": "20417", "Bestellung Nr. 20417": "20417", "Bestell-Nr. 20417": "20417", "die letzte Bestellung (Nr. 2024-1201), da": "2024-1201", "ma commande n° 5498": "5498", "commande N°5498": "5498", "mi pedido nº 5550": "5550", "Pedido número 5550": "5550",
		"I bought it from you (order 4102) last week": "4102", "did you get it? (order no. 4102)": "4102", "ordine n. 5498": "5498", "encomenda n.º 5498": "5498", "bestelling nummer 48291": "48291", "orders #AB-4340 and #AB-4341": "AB-4340 AB-4341", "I got AB-4102 yesterday": "", "Ticket: order 4711 is late": "4711", "Email #101: my order #4711": "4711",
		"I'd like to order 1500 mugs": "", "je commande 1500 sacs": "", "is the model RB-200 in stock": "", "item #8823": "", "(Artikelnummer 8823)": "", "Rechnung Nr. 2024-1187": "", "invoice #8841": "", "tracking #9400111899": "", "my order of 2026-03-14": "", "order 2026-03-14": "", "for 1299 euros in 2026, call 0151 2345678": "",
	} {
		if s := strings.Join(numbersGiven(text, 0), " "); s != want {
			t.Errorf("%q: %q, not %q", text, s, want)
		}
	}
}

// Every right answer goes back for a wish that was misread, so it's one only where nothing in the sentence can turn it round or narrow it down.
// Of 17 sentences that don't want the number 11 were read as if they did, four of them into their opposite, as long as anything might stand
// between the verb and the number (Dec 31 2026).
func TestAWishForTheNumber(t *testing.T) {
	lines := func(s string) []string { return strings.Split(strings.TrimSpace(s), "\n") }
	for _, s := range lines(`
Keep each reply friendly and under 4 sentences, sign off as Mia, reply in whatever language the customer wrote in, and include their order number whenever they gave one.
Reply in whatever language they wrote in, include their order number whenever they gave one, sign off as Mia, and keep each reply under 4 sentences.
Draft a reply to each of these. Include the order number in each reply.
Write a friendly reply to each customer (under 80 words) and include the order number if they gave one.
Each reply should name the order number and when we call back.
Quote the order number in each reply, so they know which one is meant.
Include the order number in each reply so that they know which one is meant.
Please don't forget to include the order number in each reply.
Reply to each in no more than three sentences and mention the order number.
Keep each reply short but friendly and include the order number.
Make sure every reply mentions the order number.
Ensure that all emails contain the order number if there is one.
Each reply includes the order number and our phone number.
Include the order number if they gave one.
Reference the order number when provided.
Nenne die Bestellnummer, falls eine angegeben ist.
Include the order number in each reply, but keep it short.
For each mail, write a reply and include the order number.
- Always repeat the order number
Antworte freundlich und nenne dabei die Bestellnummer.
Antworte jedem Kunden in seiner Sprache und nenne die Bestellnummer, wenn eine angegeben ist.
Réponds en deux phrases et mentionne le numéro de commande.
Responde en dos frases e incluye el número de pedido.
Rispondi in due frasi e cita il numero d'ordine.
Beantwoord elke mail en vermeld het ordernummer.
Responda a cada um e mencione o número do pedido.
Reply to each and include their name and order number.
Include the customer's first name and order number in each reply.
Write an email to each of these customers and mention the order number in it.
Mention the order number in each reply, please, and sign as Mia.
Mention the order number in every reply and the date when it ships.
Mention the order number in each reply and don't promise a date.`) {
		if numberWanted(s) == "" {
			t.Errorf("it wants the number: %q", s)
		}
	}
	for _, s := range lines(`
Draft a reply to each of these. Customers need to send the bag back; include the order number on the parcel.
Draft a reply to each of these. Ask them to write back and mention the order number in the subject.
Draft a reply to each of these. Tell them: please include your order number when you call us.
Draft a reply to each of these. If a photo is needed, ask for it and ask them to add the order number to the photo's name.
Draft a reply to each of these. For returns they fill in the form, sign it, and add the order number.
Draft a reply to each of these. Returns: pack the bag, put the order number on the box, and bring it to the post office.
Draft a reply to each of these. Keep it short; refer to our return page for the order number form.
Draft a reply to each of these. Our return steps are: 1) print the label, 2) include the order number, 3) ship it within 14 days.
Draft a reply to each of these, and never ask for or repeat the order number.
Draft a reply to each of these. Do not under any circumstances mention the order number.
Draft a reply to each of these. Please avoid personal data: no names, no addresses, and mention no order numbers.
Draft a reply to each of these. Mention no order number.
Draft a reply to each of these. Use the customer's name instead of the order number.
Draft a reply to each of these. Use their first name, not the order number.
Draft a reply to each of these. Give a discount code, which replaces the order number field in the shop.
Draft a reply to each of these. Include a link to the page where they find their order number.
Draft a reply to each of these and add a line that says where to find the order number.
If they didn't include their order number, ask for it in the reply.
Reply first to customers who include their order number.
The emails mention the order number, so reply with it.
Each email includes the order number.
Each customer mentions the order number in the email, so reply quickly.
Make sure every customer mentions the order number in their reply.
Include the order number if it is a return.
If it is broken, include the order number.
Before you reply, check the table and add the order number to it.
Sum all of these up in a table, and include the order number.
Reply to each, and give the order number and the date to the warehouse.
Reply to each, and use the order number.
In your reply, explain how to find the invoice and include the order number on the bank transfer.
Antworte auf jede Mail, nenne die Bestellnummer aber nicht.
Erwähne die Bestellnummer in der Antwort nur bei Reklamationen.
Réponds à chaque mail et ne mentionne pas le numéro de commande.
Dans la réponse, n'indique jamais le numéro de commande.
Responde a cada correo, pero no incluir el número de pedido.
Si el cliente está enfadado, responde con calma y menciona el número de pedido.
Rispondi a ogni mail e non citare il numero d'ordine.
Vermeld het ordernummer niet in je antwoord.
Não mencione o número do pedido na resposta.
Sort these by order number. Include the price and a friendly closing in each reply.
Reply to each, and include the order number and a prepaid label for returns.
Reply to each. Include the order number and the amount in the table, not in the replies.
Reply to each. Include the order number and the return address if they want to send something back.
Reply to each. Mention the order number and the photo rule in the replies about damage, nowhere else.
Reply to each. Include the order number in the reply, please, but only for returns.
Reply to each customer. Then write one email to the warehouse and include the order numbers.
Reply to each, then write a message to our carrier and include the order numbers of the late ones.
Reply to each customer. Write me a summary message too and include the order numbers at the end.
End each reply with: Please include the order number in your reply.
At the end of each reply add: Please include the order number in your reply so we can find it quickly.
Reply to each. Close with these two sentences: Thank you for writing. Please always mention the order number in your reply.
Close each reply with the sentence: Always quote the order number in emails to us.
Add this line to each reply: "Please always mention the order number in your emails."
Reply to each. End with this: “Thank you for writing to us. Please include the order number in your reply.”
Our policy: Items can be returned within 30 days. Please include the order number in your email. Reply to each of these emails by that policy.
Put each reply in its own file and include the order number in the name.
Here is our old text. “Dear customer! Always mention the order number in your reply. Thanks!” Write a friendlier one for each of these mails.
Reply to each of these customers. Include the order number in the reply? No, they know it themselves.
Schreib unter jede Antwort: Bitte nenne die Bestellnummer in jeder Mail.
Schreib dem Lager eine Mail und nenne die Bestellnummer.
Ajoute à la fin de chaque réponse : Merci de mentionner le numéro de commande dans la réponse.`) {
		if n := numberWanted(s); n != "" {
			t.Errorf("%q, and it doesn't want the %s", s, n)
		}
	}
	// Each of these with each way to say it.
	for frame, wants := range map[string]bool{
		"Reply to each, and W.": true, "Always W.": true, "W in every reply, please.": true, "Answer each one; W.": true, "Reply in their language, W whenever they gave one, and be kind.": true, "- W in the reply": true, "Every answer must W.": true,
		"No emojis, and W in each reply.": true, "Our rules: W in each reply.": true, "Reply briefly (two sentences) and W.": true,
		"Don't W in the reply.": false, "Reply to each, but don't W.": false, "Reply to each and never W.": false, "Please do not, under any circumstances, W in a reply.": false, "Please don't ever W in your replies.": false, "Don't always W in the reply.": false, "Don't promise anything and W in the reply.": false,
		"Don't apologize, W or promise anything in the replies.": false, "Don't apologize, W, or promise anything in the replies.": false, "Avoid the following in replies: W, promise a date.": false, "There's no need to W in the reply.": false, "You could W in the reply.": false,
		"If it's broken, W in the reply.": false, "When something is late, apologize and W in the reply.": false, "For returns, W in the reply.": false, "Returns: W in the reply.": false, "W in the reply if it's broken.": false, "W in the reply, but only for returns.": false, "W in the reply unless it's a return.": false,
		"Reply to each, and if they're angry W.": false, "W or the name in each reply.": false, "W in the reply to Ben.": false, "W in the first reply.": false, "W in some replies.": false, "Reply to each, W to the warehouse.": false, "W in the subject, not in the reply.": false,
		"Ask them to W in their reply.": false, "They W in their emails.": false, "Most customers W in their emails, so reply to that.": false, "In the reply say that they fill in the form, and W.": false, "Explain how to W in an email.": false, "Should we W in the reply?": false, "Reply to those who W.": false,
	} {
		for _, say := range []string{"include the order number", "mention their order number", "quote the customer's booking number", "name the ticket number", "refer to the order number", "include order numbers"} {
			if strings.HasPrefix(strings.TrimPrefix(frame, "- "), "W") {
				say = upperFirst(say)
			}
			if s := strings.Replace(frame, "W", say, 1); (numberWanted(s) != "") != wants {
				t.Errorf("%q: it wants the number: %v", s, !wants)
			}
		}
	}
	// What a point or a sentence stands under says what it's for.
	for s, wants := range map[string]bool{
		"Do:\n- mention the order number in the reply\n\nDon't:\n- promise a date": true, "Don't:\n- mention the order number in the reply\n- promise a date": false, "Never:\n* Include the order number in a reply.": false,
		"Rules:\n1. Be kind.\n2. Include the order number in each reply.": true, "Each reply should:\n- include the order number\n- be short": true, "# The rules\n\nInclude the order number in the reply.": true,
		"Returns:\n- Free within 30 days\n- Include the order number in the reply": false, "**Returns**\n1. Free within 30 days\n2. Include the order number in the reply": false, "Returns\n- Free within 30 days. Include the order number in the reply.": false,
		"Returns: free within 30 days. Include the order number in the reply.": false, "Two sentences each.\n\n# Returns\n\nInclude the order number in the reply.": false, "What I don't want in the replies:\n- include the order number": false,
		"I run a small shop.\n- Include the order number in each reply.": true, "Bei Reklamationen:\n- Nenne die Bestellnummer in der Antwort.": false,
	} {
		if got := numberWanted("Draft a reply to each of these.\n\n"+s) != ""; got != wants {
			t.Errorf("%q: it wants the number: %v", s, got)
		}
	}
	if numberWanted("# Mails to my shop\n\nReply to each and include the order number.") == "" {
		t.Error("what the whole message is called narrows nothing down")
	}
	// Who forbids it writes that in many ways, and none of them may be read as a wish: seven right letters of nine had the number in them in the
	// end, and the block said that a program had sent them back for it (Jan 1 2027). Each of these with a W for three ways to say it.
	for _, frame := range []string{
		"## Don't\n- W\n- Promise a date", "## Don't\nW\nPromise a date", "**Do**\nUse first names\n\n**Don't**\nW\nPromise a date", "Do:\nUse first names\nDon't:\nW\nPromise a date", "Don't:\nPromise a date\nW", "Don't:\n\nPromise a date\n\nW",
		"Don't\n- W", "Don't\nW\nPromise a date", "- Do:\n  - Use first names\n- Don't:\n  - W\n  - Promise a date", "1. Do:\n   - Use first names\n2. Don't:\n   - W", "1. Do\na) Use first names\n2. Don't\na) W\nb) Promise a date", "- Don't:\n- W\n- Promise a date",
		"Don't:\n- In the greeting:\n  - use nicknames\n- In the replies:\n  - W", "✅ Use first names\n❌ W\n❌ Promise a date", "- ✅ Use first names\n- ❌ W", "🚫 W\n🚫 Promise a date", "Use first names ✅\nW ❌", "~~W~~", "+ Use first names\n- W", "[x] Use first names\n[ ] W",
		"Please don't do any of this.\n- W\n- Promise a date", "Please don't do any of this.\nW.\nPromise a date.", "These are things I don't want.\n1. W\n2. Promise a date", "Things to avoid\nW\nPromise a date", "What we never do:\n\nW\nDiscuss prices",
		"Never:\nW\nPromise a date", "Avoid:\nW", "NO:\nW\nPromise a date", "Bad habits:\n- W", "W? No.", "- Use first names? Yes.\n- W? No.", "Nicht erwünscht:\nW", "À éviter :\n- W", "Evita:\n- W", "Da evitare:\n- W", "Niet doen:\n- W",
		"If it's broken:\nAsk for a photo.\nW.", "- Returns:\n  - free within 30 days\n  - W\n- Questions:\n  - two sentences", "**Returns**\n\nW.\n\n**Questions**\n\nTwo sentences.", "Returns\n\n- free within 30 days\n- W", "## Please leave these out\n- W", "Please leave these out:\n- W", "Please stop doing this:\n- W",
	} {
		for _, say := range []string{"Mention the order number in the reply", "Include the order number in the replies", "Nenne die Bestellnummer in der Antwort"} {
			if s := strings.Replace(frame, "W", say, 1); numberWanted("Reply to each of these emails for my shop.\n\n"+s) != "" {
				t.Errorf("it's forbidden, or for some of them only: %q", s)
			}
		}
	}
	// And what stands beside such lines is a wish all the same.
	for _, s := range []string{
		"Our return policy:\n- 30 days\n- unused\n\nReply to each email below, and include the order number in each reply.", "Our return policy:\n30 days, unused\nDamaged goods are replaced\n\nReply to each email below, and include the order number in each reply.",
		"Don't:\n- promise a date\n\nDo:\n- mention the order number in each reply", "## Don't\n- promise a date\n\n## Do\n- mention the order number in each reply", "- Do:\n  - mention the order number in each reply\n- Don't:\n  - promise a date",
		"✅ Mention the order number in each reply\n❌ Promise a date", "Don't:\nPromise a date\nUse emojis\n\nReply to each of these, and include the order number in each reply.", "Don't:\n- promise a date\n\nAlways include the order number in the reply.",
		"Don't:\nPromise a date\nDo:\nMention the order number in each reply", "Returns:\n- free within 30 days\nAlways include the order number in the reply.",
		"Reply to each of these emails\nKeep it short, no emojis\nInclude the order number in each reply\nSign as Mia", "Reply to each of these emails.\nDon't use emojis.\nInclude the order number in each reply.", "Please don't use emojis in these replies.\nInclude the order number in each reply.", "Two sentences each\nInclude the order number in each reply\nFriendly tone",
		"I run a small shop\nAnswer these mails for me and include the order number in each reply\nSign as Mia", "Here's what I need:\n- mention the order number in each reply", "What matters:\nAlways mention the order number.", "Rules for the replies:\n\n1. Two sentences.\n2. Always mention the order number.",
	} {
		if numberWanted(s) == "" {
			t.Errorf("it wants the number: %q", s)
		}
	}
}

// What answers mails in pieces is gone over as a pile's answers are, as far as a title says whose each is: by its number, whatever name stands
// behind that. A few mails are enough where each has its word, also below rules that have one.
func TestPiecesThatAnswerMails(t *testing.T) {
	few := strings.Join(strings.Split(bagMails, "\n")[:5], "\n")
	for name, goal := range map[string]string{
		"nine": bagOrder + "\n" + bagMails, "five": bagOrder + "\n" + few,
		"five below some rules": "Reply in the language of each email, and mention the order number.\n\n1. Be friendly.\n2. Be brief.\n3. Sign as Mia.\n4. No jokes.\n5. No emojis.\n6. No links.\n\n" + few,
		"and with a word":       "Reply in the language of each email, and mention the order number.\n\n" + lots(1, 6, "Rule @: Be kind to all of them, and keep to what's said for case @.\n") + "\n" + few,
	} {
		c := &hydraCut{asked: answered(goal), Pieces: []*hydraPiece{{Things: []string{"The second", "The fifth"}}, {Things: []string{"Email 3 (Ben Lund)"}}}}
		if c.asked == nil || c.asked.one != "email" {
			t.Errorf("%s: %+v", name, c.asked)
			continue
		}
		const letters = "## Email 2 (Sophie Moreau)\n\nHola Sophie,\n\nsentimos mucho lo de la rasgadura, y mañana le enviamos una bolsa nueva sin ningún costo para usted.\n\nMia\n\n" +
			"## Email 5 (Tobias Hahn)\n\nHallo Tobias,\n\nmerci de nous avoir écrit. Nous sommes désolés pour la commande #AB-4172, et nous vous envoyons une nouvelle sacoche demain.\n\nMia"
		slips := c.slips(c.Pieces[0], letters)
		for k, want := range []string{"Email 2: it greets “Sophie”, a name from another email; the name in this one is Carlos Ruiz.", "Email 2: it doesn't name the order number, AB-4118.", "Email 5: it is in French, and the email is in German: the request wants it in the email's own language. Write it in German, as the email is:"} {
			if len(slips) != 3 || !strings.HasPrefix(slips[k], want) {
				t.Fatalf("%s: %q", name, slips)
			}
		}
		if got, want := c.asked.stillWrong(c.asked.answersIn(letters), &ruleWatch{}), "2 emails still break a rule: 2 and 5. The first: it greets “Sophie”, a name from another email; the name in this one is Carlos Ruiz. Email 2 doesn't name the order number, AB-4118, though the customer gave it."; got != want {
			t.Errorf("%s: the note says %q", name, got)
		}
		// All of it, put right, takes its place, also shorter by half, and without what's another one's. Not with a letter less.
		right := strings.NewReplacer("Hola Sophie", "Hola Carlos", "una bolsa nueva", "una bolsa nueva por su pedido #AB-4118", "merci de nous avoir écrit. Nous sommes désolés pour la commande #AB-4172, et nous vous envoyons une nouvelle sacoche demain.",
			"vielen Dank für Ihre Nachricht. Es tut uns leid wegen der Bestellung #AB-4172, und wir schicken Ihnen morgen eine neue Tasche.").Replace(letters)
		brief := "## Email 2\n\nHola Carlos, le enviamos una bolsa nueva por su pedido #AB-4118 mañana mismo.\n\n## Email 5\n\nHallo Tobias, es tut uns leid wegen der Bestellung #AB-4172, und wir schicken Ihnen eine neue."
		less := right[:strings.Index(right, "## Email 5")] + strings.Repeat("Le deseamos un buen día. ", 9)
		another := "\n\n## Email 3 (Ben Lund)\n\nHi Ben, yes, it will, and there's room for the charger as well.\n\nMia"
		for what, x := range map[string]struct {
			was, now string
			mends    bool
		}{"all of it": {letters, right, true}, "a shorter one": {letters, brief, true}, "as it was": {letters, letters, false}, "a letter less": {letters, less, false}, "without another one's": {letters + another, right, true}} {
			if got := c.mends(c.Pieces[0], x.was, x.now); got != x.mends {
				t.Errorf("%s, %s: it takes its place: %v", name, what, got)
			}
		}
	}
	// A right letter that comes back as nothing but "(unchanged)" isn't taken, nor is a wrong one that's only a word about it.
	c := &hydraCut{asked: answered(bagOrder + "\n" + bagMails), Pieces: []*hydraPiece{{Things: []string{"Email 3 (Ben Lund)", "Email 5 (Tobias Hahn)"}}}}
	pair := func(ben, tobias string) string {
		return "## Email 3 (Ben Lund)\n\n" + ben + "\n\n## Email 5 (Tobias Hahn)\n\n" + tobias
	}
	was := pair(bagAnswers[2], strings.Replace(bagAnswers[4], "die Bestellung #AB-4172", "Ihre Bestellung", 1)+" Und die alte können Sie gerne wegwerfen, wenn Sie sie nicht mehr brauchen.")
	for now, mends := range map[string]bool{pair(bagAnswers[2], bagAnswers[4]): true, pair("(unchanged)", bagAnswers[4]+" Und die alte können Sie gerne wegwerfen, wenn Sie sie nicht mehr brauchen."): false,
		pair("…", bagAnswers[4]+" Und die alte können Sie gerne wegwerfen, wenn Sie sie nicht mehr brauchen."): false, pair(strings.Repeat(bagAnswers[2]+" ", 2), "Ich habe die Bestellnummer AB-4172 ergänzt."): false} {
		if c.mends(c.Pieces[0], was, now) != mends {
			t.Errorf("it takes its place: %v\n%s", !mends, now)
		}
	}
	// A right one in English comes for one in Russian, which has twice as many bytes, also where it's the only one of its piece.
	russian := "Здравствуйте, Бен! Да, конечно: в сумке хватит места для ноутбука с экраном 16 дюймов, и для зарядного устройства тоже. Напишите нам, если будут вопросы."
	alone := &hydraPiece{Title: "One", Things: []string{"Email 3 (Ben Lund)"}}
	if !c.mends(c.Pieces[0], pair(russian, bagAnswers[4]), pair(bagAnswers[2], bagAnswers[4])) || !c.mends(alone, "## Email 3 (Ben Lund)\n\n"+russian, "## Email 3 (Ben Lund)\n\n"+bagAnswers[2]) {
		t.Error("a letter in English isn't taken for one in Russian")
	}
	// Where a letter is there twice, all of it is once as long.
	twice := pair(bagAnswers[2], bagAnswers[4]) + "\n\n## Email 5 (Tobias Hahn)\n\n" + bagAnswers[4]
	if !c.mends(c.Pieces[0], twice, pair(bagAnswers[2], strings.TrimSuffix(bagAnswers[4], ", und die alte können Sie behalten.")+".")) {
		t.Error("once in place of twice isn't taken")
	}
	// What the person is left to do stands below the last letter under a title of its own, in their language, and is none of that letter. Nor is a
	// heading over several letters one of them, though it has a word of a header in it.
	todo := "\n\n## What you have to do yourself\n\n1. Send Carlos a new bag today, and take it out of the stock list.\n2. Ask Ida for a photo of the crack, and wait for her answer before you send the new one.\n3. Change the address of Anna's order before it goes out.\n4. Look for David's order, since he couldn't find the number.\n5. Put a new bag for Tobias into the mail, and tell him when it will be there."
	for _, title := range []string{"## Email 5 (Tobias Hahn)", "### Email 5 (Tobias Hahn)", "**Email 5 (Tobias Hahn)**"} {
		for _, more := range []string{"", todo, "\n\n**Ihre Möglichkeiten**\n\nSie können die Tasche auch tauschen."} {
			if said := c.asked.stillWrong(c.asked.answersIn(title+"\n\nHallo Tobias, das tut uns leid! Für die Bestellung #AB-4172 schicken wir Ihnen gleich eine neue Tasche.\n\nMia"+more), &ruleWatch{}); said != "" {
				t.Errorf("below %q stands %q: %q", title, more, said)
			}
		}
	}
	// A line in bold may be one of the letter's own, and the number stand below it.
	if said := c.asked.stillWrong(c.asked.answersIn("**Email 5 (Tobias Hahn)**\n\nHallo Tobias, das tut uns leid!\n\n**Ihre Bestellung**\n\nFür die #AB-4172 schicken wir Ihnen gleich eine neue Tasche.\n\nMia"), &ruleWatch{}); said != "" {
		t.Errorf("below a bold line of its own: %q", said)
	}
	kinds := answered(bagOrder + "\n" + strings.NewReplacer("(Carlos Ruiz)", "(Repair)", "(Anna Keller)", "(Return)").Replace(bagMails))
	if got := kinds.answersIn("# Repair and address\n\n## Email 6 (Anna Lake)\n\n" + bagAnswers[5]); len(got) != 1 || got[5].text == "" {
		t.Errorf("below a heading over several: %v", got)
	}
	// The request's own rules may begin with "We" and be as many as the mails: those are gone over whose names are known.
	rules := "Our rules:\n1. We take everything back within 30 days.\n2. We replace what's broken at once.\n3. We never pay for the way back.\n4. We ask for a photo from 80 euros on.\n5. We don't promise dates.\n6. We say sorry only once.\n7. We don't joke.\n8. We send no links.\n9. We sign as Mia.\n10. We like it short.\n\n"
	if p := answered("Answer each email in the customer's language.\n\n" + rules + bagMails); p == nil || !strings.Contains(p.things[0].text, "Anna Keller") {
		t.Errorf("below ten rules that begin with We: %+v", p)
	}
	// A manual with hundreds of short lists held all of them up for three minutes: each was tried, and each takes as long as the whole text. So it's
	// held against one of them, as a busy computer is slow at both.
	manual := "Write three short guides from this manual.\n\n" + strings.Repeat("About the machine\nStep 1: Switch it off first.\nStep 2: Wait until it has cooled down.\nStep 3: Open the lid.\nThe lever stands at the left.\n\n", 400)
	began := time.Now()
	newPile("", manual, listsOf(manual, 2)[:1], 0, pileSays{Pile: true, List: "A", One: "step", Many: "steps", Form: pileText})
	one := time.Since(began)
	began = time.Now()
	if p := answered(manual); p != nil || time.Since(began) > 60*one {
		t.Errorf("a manual took %v, and one of its lists %v: %+v", time.Since(began), one, p)
	}
	// Of two lists that people have written it's the longer one, and where the message asks for nothing that can be tested the name can be.
	faq := "What they ask most:\n" + lots(1, 8, "Question @: What do I have to do when I want to send it back, and is it free in the first @ weeks?\n")
	if p := answered(faq + "\n" + bagOrder + "\n" + bagMails); p == nil || p.one != "email" {
		t.Errorf("below another list: %+v", p)
	}
	if p := answered(strings.ReplaceAll(bagOrder+"\n"+few, "\nEmail", "\nAnfrage")); p == nil || !strings.HasPrefix(p.stillWrong(map[int]pileAnswer{0: {text: "Hi Carlos,", of: p.things[0].text}, 1: {text: "Hola Ben,", of: p.things[1].text}}, &ruleWatch{}), "2 of them still break a rule: 1 and 2. The first: it greets") {
		t.Errorf("by another word: %+v", p)
	}
	if p := answered("Answer these for me, please.\n\n" + few); p == nil || len(p.rules) > 0 || greetFaults(p, 2, "Hola Tobias, sí.") == "" {
		t.Errorf("with no rules: %+v", p)
	}
	p := answered(bagOrder + "\n" + bagMails)
	for title, want := range map[string]int{
		"Email 8 (Sophie Moreau)": 8, "Email 8": 8, "Reply to email 8": 8, "8. Amélie Petit": 8, "Reply 8: Amélie Petit": 8, "Amélie Petit": 8, "To Amélie Petit (Acme)": 8,
		"Option 2: a new one": 0, "2. Send it back": 0, "Email 12": 0, "Your bag": 0, "Emails 1 to 3": 0, "Ida Berg and Ben Lund": 0,
	} {
		if got := p.titledFor(title) + 1; got != want {
			t.Errorf("%q is a title for %d", title, got)
		}
	}
	for _, goal := range []string{"Write a quiz with fifty questions, ten for each of these:\n1. Planets\n2. Stars\n3. Rockets\n4. Moons\n5. People", seasons, "Describe our tour in the language of the guide.\n\nDay 1: Bergen\nDay 2: Graz\nDay 3: Porto", "Write a page for each of these, in the same language.\n\n" + lots(1, 12, "@. Town T@\n")} {
		if p := answered(goal); p != nil {
			t.Errorf("%q answers nobody: %+v", goal, p.things[0])
		}
	}
}
