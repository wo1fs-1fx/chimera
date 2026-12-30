package main

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// Where the last of some mails ends: what three reviewers found in one night's mends (Dec 30 2026).

// elevenAnd is a request with eleven mails that close with word and a name, and a twelfth.
func elevenAnd(order, hello, word, last string) string {
	var b strings.Builder
	b.WriteString(order + "\n\n")
	for i := range 11 {
		fmt.Fprintf(&b, "## Mail %d\n\n%s\n\n%s.\n\n%s%s\n\n", i+1, hello, someTrouble[i], word, somePeople[i])
	}
	return b.String() + "## Mail 12\n\n" + last
}

// lastEnds says what's wrong with where the last mail ends: it has to end with own, and everybody has to get exactly all, with a doubt or not.
func lastEnds(t *testing.T, name, goal, own, all, first, more string) {
	t.Helper()
	p, why := hydraPile(goal, "A", "mail", first, more)
	if p == nil {
		t.Errorf("%s: no pile, %s", name, why)
		return
	}
	_, after, _ := strings.Cut(p.common, "Yours are below.]")
	const doubt = "[What follows here may still be a piece of the last mail.]"
	said := strings.TrimSpace(strings.Replace(after, doubt, "", 1))
	if last := p.things[len(p.things)-1].text; !strings.HasSuffix(last, own) || said != all {
		t.Errorf("%s: the last mail is\n%s\nand all get, with a doubt: %v,\n%s\n", name, last, strings.Contains(after, doubt), said)
	}
}

// A line of the last mail that begins like a closing isn't one: "thanks for the quick delivery.", "Liebe Frau Keller,".
func TestAThankYouInTheMiddleOfAMail(t *testing.T) {
	const en, de = "Answer these mails.", "Beantworte diese Mails."
	lastEnds(t, "thanks for the quick delivery", elevenAnd(en, "Hello,", "Best, ", "Hello,\n\nthanks for the quick delivery.\n\nPlease send the invoice again, all of the pages.\n\nKind regards,\nNoah Finch"), "Kind regards,\nNoah Finch", "", "", "")
	lastEnds(t, "the same, and he closes as the others do", elevenAnd(en, "Hello,", "Best, ", "Hello,\n\nthanks for the quick delivery.\n\nPlease send the invoice again, all of the pages.\n\nBest, Noah Finch"), "Best, Noah Finch", "", "", "")
	lastEnds(t, "Liebe Frau Keller", elevenAnd(de, "Hallo,", "Viele Grüße\n", "Liebe Frau Keller,\n\nbitte senden Sie die Rechnung noch einmal an unsere Buchhaltung.\n\nMit freundlichen Grüßen\nNoah Finch"), "Mit freundlichen Grüßen\nNoah Finch", "", "", "")
	lastEnds(t, "vielen Dank für Ihre Nachricht", elevenAnd(de, "Hallo,", "Viele Grüße\n", "Hallo,\n\nvielen Dank für Ihre Nachricht.\n\nBitte schicken Sie das Paket an die Filiale in Linz.\n\nMit freundlichen Grüßen\nNoah Finch"), "Mit freundlichen Grüßen\nNoah Finch", "", "", "")
	lastEnds(t, "merci pour votre message", elevenAnd(en, "Bonjour,", "Cordialement,\n", "Bonjour,\n\nmerci pour votre message.\n\nTous les verres sont cassés, il faut les remplacer.\n\nBien à vous,\nNoah Finch"), "Bien à vous,\nNoah Finch", "", "", "")
	lastEnds(t, "gracias por su mensaje", elevenAnd(en, "Hola,", "Saludos,\n", "Hola,\n\ngracias por su mensaje.\n\nTodos los vasos llegaron rotos.\n\nAtentamente,\nNoah Finch"), "Atentamente,\nNoah Finch", "", "", "")
	lastEnds(t, "and a wish of the person's below", elevenAnd(en, "Hello,", "Best, ", "Hello,\n\nthanks for the quick delivery.\n\nPlease send the invoice again, all of the pages.\n\nKind regards,\nNoah Finch\n\nAll of them in French."), "Kind regards,\nNoah Finch", "All of them in French.", "", "")
}

// The mail that the last one answers, below its closing, has a "please" and a closing of its own, and is no order.
func TestTheMailThatTheLastOneAnswers(t *testing.T) {
	const older = "From: Support\nSent: Monday, March 2, 2026 9:10 AM\nTo: Noah Finch\nSubject: Your order\n\nHello Noah,\n\nplease send us a photo of all the pieces.\n\nKind regards,\nThe support team"
	const alt = "Von: Support\nGesendet: Montag, 2. März 2026 09:10\nAn: Noah Finch\nBetreff: Ihre Bestellung\n\nHallo Herr Finch,\n\nbitte senden Sie uns ein Foto aller Teile.\n\nMit freundlichen Grüßen\nIhr Support"
	lastEnds(t, "From, Sent, To, Subject", elevenAnd("Answer these mails.", "Hello,", "Best, ", "Hello,\n\nhere is the photo.\n\nBest, Noah Finch\n\n"+older), "The support team", "", "", "")
	lastEnds(t, "Von, Gesendet, An, Betreff", elevenAnd("Beantworte diese Mails.", "Hallo,", "Viele Grüße\n", "Hallo,\n\nanbei das Foto.\n\nViele Grüße\nNoah Finch\n\n"+alt), "Ihr Support", "", "", "")
	lastEnds(t, "and a wish of the person's below", elevenAnd("Answer these mails.", "Hello,", "Best, ", "Hello,\n\nhere is the photo.\n\nBest, Noah Finch\n\n"+older+"\n\nKeep each reply under 50 words."), "The support team", "Keep each reply under 50 words.", "", "")
}

// What the person says about all of them and closes with "Thanks!" is no piece of the last mail, also when they say "I" or "me".
func TestAWishInThePersonsOwnVoice(t *testing.T) {
	mail := "Hello,\n\nit's gone.\n\nBest, Noah Finch\n\n"
	for _, wish := range []string{"I'd like all of the answers in French.\n\nThanks!", "The tone should be friendly but firm, 50 words max.\n\nThanks!"} {
		goal := elevenAnd("Answer these mails.", "Hello,", "Best, ", mail+wish)
		lastEnds(t, "nobody says where it begins", goal, "Best, Noah Finch", wish, "", "")
		lastEnds(t, "a model says where it begins", goal, "Best, Noah Finch", wish, fmt.Sprintf(`, "after": %q`, strings.Join(strings.Fields(wish)[:5], " ")), "")
	}
	// The order stands only there.
	wish := "Can you write a reply to each of these for me? Keep them short.\n\nThanks!"
	goal := strings.TrimPrefix(elevenAnd("", "Hello,", "Best, ", mail+wish), "\n\n")
	lastEnds(t, "the only order", goal, "Best, Noah Finch", wish, "", "")
	lastEnds(t, "the only order, and a model says where it begins", goal, "Best, Noah Finch", wish, `, "after": "Can you write a reply"`, "")
}

// A P.S. of a customer's with "the letter" or "your reply" in it is theirs, and a line that goes on is no wish.
func TestAPostscriptStaysWhole(t *testing.T) {
	for _, ps := range []string{"P.S. The letter from the bank was in the parcel.", "P.S. Your reply can go to the office as well.", "PS: Everybody who got the letter was promised the full price back.",
		"P.S. The parcel was left with the neighbours, who were away on holiday,\nwith nobody to open the door."} {
		lastEnds(t, ps, elevenAnd("Answer these mails.", "Hello,", "Best, ", "Hello,\n\nit's gone.\n\nBest, Noah Finch\n\n"+ps), ps, "", "", "")
	}
	ps := "PS: Everybody who got the letter was promised the full price back."
	lastEnds(t, "and a model takes it for the person's", elevenAnd("Answer these mails.", "Hello,", "Best, ", "Hello,\n\nit's gone.\n\nBest, Noah Finch\n\n"+ps), ps, "", `, "after": "PS: Everybody who got the"`, "")
}

// A wish on the line right below the customer's P.S. is asked about by itself: the P.S. is the mail's last, says the model, and the wish is
// everybody's all the same.
func TestAWishRightBelowAPostscript(t *testing.T) {
	for _, wish := range []string{"Keep all of them under 50 words.", "All answers in French."} {
		lastEnds(t, wish, elevenAnd("Answer these mails.", "Hello,", "Best, ", "Hello,\n\nit's gone.\n\nBest, Noah Finch\n\nP.S. My number is 555-0123.\n"+wish), "P.S. My number is 555-0123.", wish, "", `, "ends": {"says": "Noah gives his number", "last": 4}`)
	}
}

// "Max" is a name.
func TestMaxIsAName(t *testing.T) {
	lastEnds(t, "Max Weber and his company", elevenAnd("Answer these mails.", "Hello,", "Best regards,\n", "Hello,\n\nit's gone.\n\nBest regards,\nMax Weber\nAcme Ltd."), "Max Weber\nAcme Ltd.", "", "", "")
	lastEnds(t, "Max Weber and a wish", elevenAnd("Answer these mails.", "Hello,", "Best regards,\n", "Hello,\n\nit's gone.\n\nBest regards,\nMax Weber\n\nAll of them in French."), "Best regards,\nMax Weber", "All of them in French.", "", "")
}

// "In der Au 5" is where somebody lives, and no order.
func TestAStreetIsNoWish(t *testing.T) {
	const mail = "Hallo,\n\nes ist weg.\n\nViele Grüße\nNoah Finch\nAcme GmbH\nIn der Au 5, 80331 München"
	lastEnds(t, "an address below the name", elevenAnd("Beantworte diese Mails.", "Hallo,", "Viele Grüße\n", mail), "80331 München", "", "", "")
	lastEnds(t, "and a wish below that", elevenAnd("Beantworte diese Mails.", "Hallo,", "Viele Grüße\n", mail+"\n\nIn höchstens 50 Wörtern, bitte."), "80331 München", "In höchstens 50 Wörtern, bitte.", "", "")
}

// "3. Oktober 14:30 Uhr" is the third one's day, and not its number with a day behind it.
func TestADayWithItsHour(t *testing.T) {
	p := madePile(t, "Beantworte jede Frage.\n\n"+lots(1, 12, "@. Wann ist das Treffen @?\n"), saysText("Frage"))
	got := map[int]pileAnswer{}
	for i, s := range strings.Split("17. September 9 Uhr|21. September 10 Uhr|3. Oktober 14:30 Uhr|12. Oktober 9 Uhr|5. November 10 Uhr", "|") {
		got[i] = pileAnswer{text: s}
	}
	if text := p.join(got); !strings.Contains(text, "3. 3. Oktober 14:30 Uhr\n") || !strings.Contains(text, "5. 5. November 10 Uhr") {
		t.Errorf("the third one's day is gone:\n%s", text)
	}
}

// Nothing breaks, whatever stands at the end, and it's quick.
func TestNothingBreaksAtTheEndOfAPile(t *testing.T) {
	bits := []string{"Best, ", "Best,\n", "Thanks!", "P.S.", "PS:", "PS", "\n", "\n\n", "\n---\n", "-- \n", "Noah Finch", "Max", "All of them in French.", "please", "> ", "On Mon, Mar 2 Support wrote:", "From: Support\nSent: now\n", "é", "–", "—", "😀", "\r\n", " ", "\t", "5", "[", "Viele Grüße", "Danke", "Keep it short.", "## ", "|", "```", "I ", "each"}
	r := rand.New(rand.NewPCG(1, 2))
	for range 400 {
		var b strings.Builder
		for range r.IntN(14) {
			b.WriteString(bits[r.IntN(len(bits))])
		}
		word := []string{"Best, ", "Thanks,\n", "", "Viele Grüße\n"}[r.IntN(4)]
		_, _ = hydraPile(elevenAnd("Answer these mails.", "Hello,", word, "It's gone."+b.String()), "A", "mail", "", "")
	}
	long := elevenAnd("Answer these mails.", "Hello,", "Best, ", "It's gone.\n\nBest, Noah Finch\n\n"+strings.Repeat("It was blue.\nNot red.\n\n", 1500)+"Thanks!")
	begun := time.Now()
	p, _ := hydraPile(long, "A", "mail", "", "")
	t.Logf("a last mail of %d characters takes %s, a pile: %v", len(long), time.Since(begun).Round(time.Millisecond), p != nil)
	if time.Since(begun) > 10*time.Second {
		t.Errorf("it takes %s", time.Since(begun))
	}
}

// What a company's mail program puts below every mail is no order of the person's.
func TestAFooterIsNoOrder(t *testing.T) {
	for _, foot := range []string{"This message is confidential. If you got it by mistake, please delete it and all of its attachments.", "Please consider the environment before printing this mail."} {
		p, _ := hydraPile(elevenAnd("Answer these mails.", "Hello,", "Best,\n", "Hello,\n\nit's gone.\n\nBest,\nNoah Finch\nAcme Ltd.\n\n"+foot), "A", "mail", "", "")
		if _, all, _ := strings.Cut(p.common, "Yours are below.]"); strings.Contains(all, foot) && !strings.Contains(all, "may still be a piece of the last mail") {
			t.Errorf("all are told, as the person's own words,\n%s", strings.TrimSpace(all))
		}
	}
}
