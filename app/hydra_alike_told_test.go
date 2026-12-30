package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// What whoever does a part of a pile is told, and what's kept of what came back: as much as one computer would know, and all
// that was right (hydra_alike.go, hydra_pile_parts.go).

// Every part knows the day it was asked at, as any message of a chat does: "which of these are overdue today" can't be answered
// without. So does what goes back, and whoever writes about all of them.
func TestEveryPartKnowsTheDay(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop")
	for _, o := range by {
		o.says = func(q pileAsked) string {
			switch {
			case q.kind == "question":
				return strings.Replace(pileYes, `"also": ""`, `"also": "a line on what most of them want"`, 1)
			case q.kind == "part" && slices.Contains(q.things, 4):
				return mailsOf(slices.DeleteFunc(slices.Clone(q.things), func(n int) bool { return n == 4 }))
			}
			return ""
		}
	}
	gen := alikeSends(t, a, chatReq{Message: pileMails(18)})
	s, r := hydraDone(t, a, gen.sessionID)
	line := s.Messages[0].TimeLine
	if r == nil || !strings.Contains(line, time.Now().Format("2006")) {
		t.Fatalf("%+v, and the message has %q", r, line)
	}
	kinds := map[string]int{}
	for _, o := range by {
		for _, q := range o.was("part", "back", "more") {
			kinds[q.kind]++
			if said := q.msgs[1].Content; strings.Count(said, line) != 1 || !strings.Contains(said, "\n\n"+line+"\n=== END OF THE REQUEST ===") {
				t.Errorf("the %s with %v is asked\n%s", q.kind, q.things, middleOut(said, 1500, 1500))
			}
		}
	}
	if kinds["part"] < 6 || kinds["back"] == 0 || kinds["more"] == 0 {
		t.Errorf("%v", kinds)
	}
	seen := len(by["Studio"].was()) + len(by["Laptop"].was())
	pileEnds(t, a, pileTask(t, a, pileMails(12)))
	for _, o := range by { // an old long task is asked in the words it always was
		for _, q := range o.was("part")[min(3, len(o.was("part"))):] {
			if len(q.msgs) == 2 && len(q.things) == 6 && strings.Contains(q.msgs[1].Content, "[Chimera:") {
				t.Errorf("after %d questions a long task's part is asked\n%s", seen, q.msgs[1].Content[:800])
			}
		}
	}
}

// Your rules may stand anywhere in the chat before, in a long message or in the last reply: every part has all of them. Where
// that's more than can go with each, one computer does it, and has it all.
func TestRulesFromEarlierGoWithEveryPart(t *testing.T) {
	rules := lots(1, 60, "Rule @: in case @ we do what we always do, and "+strings.Repeat("that's how it is, ", 6)+"and we give @ dollars back.\n")
	for name, c := range map[string]struct {
		before []string
		run    bool
		why    string
	}{
		"four messages of yours ago": {[]string{"Our rules:\n" + rules, "Got it.", "Is that so?", "Yes.", "Really?", "Yes.", "All of them?", "Yes."}, true, ""},
		"in the last reply":          {[]string{"Write rules for our shop.", rules}, true, ""},
		"too much for every part":    {[]string{strings.Repeat("a rule ", 10_000) + rules, "Got it."}, false, alikeTooMuch},
	} {
		_, a, by := pileNet(t, "Studio", "Laptop")
		s := a.sessions.New()
		for i, words := range c.before {
			s.Messages = append(s.Messages, SessionMessage{Role: []string{"user", "assistant"}[i%2], Content: words, At: time.Now()})
		}
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
		gen := alikeSends(t, a, chatReq{SessionID: s.ID, Message: "Now by these rules. " + pileMails(24)})
		s, r := hydraDone(t, a, gen.sessionID)
		if (r != nil) != c.run {
			t.Errorf("%s: a run: %v", name, r != nil)
		}
		if last := s.Messages[len(s.Messages)-1]; !strings.Contains(fmt.Sprintf("%+v", last), c.why) {
			t.Errorf("%s: nobody is told why: %+v", name, last)
		}
		parts := 0
		for _, o := range by {
			for _, q := range o.was("part") {
				if parts++; !strings.Contains(q.msgs[1].Content, rules[:len(rules)-1]) {
					t.Errorf("%s: whoever does %v doesn't have all of the rules", name, q.things)
				}
			}
		}
		if (parts > 0) != c.run {
			t.Errorf("%s: %d parts", name, parts)
		}
	}
	// What was said in between comes in short, and the last reply whole.
	long := strings.Repeat("ä", 9000)
	got := earlierWhole([]ChatMessage{{Role: "user", Content: long}, {Role: "assistant", Content: long}, {Role: "user", Content: "Funnier."}, {Role: "assistant", Content: long}})
	if n := strings.Count(got, "ä"); n != 18_000+pileReplyMost*2/3+pileReplyMost/3 || !strings.HasPrefix(got, "Earlier in this chat (for context only):\n\n[user]\nä") || !strings.HasSuffix(got, "\n\n---\nThe task:\n") {
		t.Errorf("%d of 27,000 characters: %s", n, middleOut(got, 200, 200))
	}
}

// What a pile is about goes with every part whole, or one computer does it: from the beginning and the end of a contract nobody can
// say what stands in its middle. A long task goes as it always did, and its card says what was left out.
func TestATextThatsTooLongForEveryPart(t *testing.T) {
	const says = `{"pile": true, "list": "A", "one": "question", "many": "questions", "form": "text", "words": 80, "needs": "nothing"}`
	for paragraphs, pile := range map[int]bool{100: true, 300: false} {
		goal := "Answer each of these questions about the contract below.\n\n" + lots(1, 20, "Question @: how many weeks is it by paragraph @0?\n") + "\nThe contract:\n\n" +
			lots(1, paragraphs, "§ @. The parties agree that number @ takes @ weeks. "+strings.Repeat("Nothing else is meant by it. ", 7)+"\n\n")
		p, why := alikeOf(taskReq{Goal: goal}, longestLists(listsIn(goal)), false, func(submitReq) (string, error) { return says, nil })
		if (p != nil) != pile || p == nil && why != alikeTooLong {
			t.Errorf("%d characters: a pile: %v, %q", len(goal), p != nil, why)
		}
		if p != nil && strings.Contains(pileMessages(p, []int{4})[1].Content, "characters left out") {
			t.Errorf("%d characters, and a part gets only some of them", len(goal))
		}
		old := madePile(t, goal, strings.Replace(says, `"A"`, `"`+string(rune('A'+slices.IndexFunc(listsIn(goal), func(l textList) bool { return len(l.Items) == 20 })))+`"`, 1))
		if told := strings.Contains(old.took, "characters from its middle were left out."); told == pile || old.short > 0 == pile {
			t.Errorf("%d characters: a long task's card says %q", len(goal), old.took)
		}
	}
	// With what was said before it, it can be too long as well.
	goal := "Answer each of these questions about the text.\n\n" + lots(1, 20, "Question @: is it so?\n") + "\nThe text:\n" + strings.Repeat("So it is. ", 5000)
	for before, pile := range map[int]bool{20_000: true, 40_000: false} {
		req := taskReq{Goal: goal, earlier: strings.Repeat("a", before)}
		if p, why := alikeOf(req, longestLists(listsIn(goal)), false, func(submitReq) (string, error) { return says, nil }); (p != nil) != pile {
			t.Errorf("with %d characters before it: a pile: %v, %q", before, p != nil, why)
		}
	}
}

// Stop keeps what was there: the right answers of a part whose third was being put right, and those that a computer had written
// when it was stopped in the middle of the next.
func TestStopKeepsWhatThereWas(t *testing.T) {
	for _, how := range []string{"the step", "the run", "the run, while it writes", "the run, once one of two is right"} {
		_, a, by := pileNet(t, "Studio", "Laptop")
		pileSecond = time.Hour // nobody does it over beside it
		never := make(chan struct{})
		t.Cleanup(func() { close(never) })
		writes, second := how == "the run, while it writes", how == "the run, once one of two is right"
		for _, o := range by {
			o.waits = func(q pileAsked) chan struct{} {
				if q.kind == "back" && (!second || !slices.Contains(q.things, 5)) || writes && q.kind == "part" && slices.Contains(q.things, 5) {
					return never
				}
				return nil
			}
			o.begins = func(q pileAsked) string {
				if writes && q.kind == "part" && slices.Contains(q.things, 5) {
					return "```json\n[" + mail(4) + ",\n" + mail(5) + ",\n" + mail(6)[:40]
				}
				return ""
			}
			o.says = func(q pileAsked) string {
				wrong := []string{`"mail": 5, "order": "A-005", "case": "return"`, `"mail": 5, "order": "A-005", "case": "refund"`, `"mail": 6, "order": "A-006", "case": "return"`, `"mail": 6, "order": "A-006", "case": "refund"`}
				switch {
				case second && q.kind == "part" && slices.Contains(q.things, 5): // in the 6th as well
					return mailsOf(q.things, wrong...)
				case second && q.kind == "back" && slices.Contains(q.things, 5): // and there it stays so
					return mailsOf(q.things, wrong[2:]...)
				case !writes && q.kind == "part" && slices.Contains(q.things, 5): // one word is wrong in the 5th
					return mailsOf(q.things, wrong[:2]...)
				}
				return ""
			}
		}
		gen := alikeSends(t, a, chatReq{Message: pileMails(18)})
		chat := ""
		hereUntil(t, "five parts are done, and one isn't", func() bool {
			s, _ := a.sessions.Get(gen.sessionID)
			done := 0
			for _, st := range longRunOf(s).Steps {
				if st.Turns == 2 && !second || st.Turns == 3 || writes && st.Title == "Mails 4 to 6" {
					chat = st.Chat
				} else if st.Says != "" {
					done++
				}
			}
			return chat != "" && done == 5
		})
		if writes {
			hereUntil(t, "two of its mails are written", func() bool {
				text, _, _ := a.gens.ofStep(chat).Snapshot()
				return strings.Contains(text, "A-006")
			})
		}
		err := error(nil)
		if how == "the step" {
			err = a.gens.Cancel(a.gens.ofStep(chat).id)
		} else {
			err = a.stopRun(gen.sessionID)
		}
		if err != nil {
			t.Fatal(err)
		}
		s, r := hydraDone(t, a, gen.sessionID)
		breaks := func(n int) string {
			return fmt.Sprintf(`Mail %d still breaks a rule: "case" is "refund", and it has to be one of return, lost, question.`, n)
		}
		want, note, says := upTo(18), "", "Stopped: 18 of the 18 mails are here. "+breaks(map[bool]int{true: 6, false: 5}[second])
		switch how {
		case "the step":
			note = breaks(5)
			says = note
		case "the run, while it writes":
			want, says = slices.DeleteFunc(want, func(n int) bool { return n == 6 }), "Stopped: 17 of the 18 mails are here."
		}
		if m := s.Messages[1]; !slices.Equal(theMails(t, m.Content), want) || m.Note != note || r.Says != says {
			t.Errorf("Stop for %s: the reply has the mails %v, under it stands %q, and the block says %q", how, theMails(t, m.Content), m.Note, r.Says)
		} else if second && !strings.Contains(m.Content, `"mail": 5, "order": "A-005", "case": "return"`) {
			t.Errorf("Stop for %s: what was put right is gone:\n%s", how, m.Content)
		}
	}
}

// An answer that lacks a field however often it goes back is given in the end, with a word on what it lacks: all of it lost is
// worse. One with next to nothing in it is none.
func TestAnAnswerThatLacksAFieldIsGiven(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop")
	for _, o := range by {
		o.says = func(q pileAsked) string {
			if q.kind != "part" && q.kind != "back" {
				return ""
			}
			return mailsOf(q.things, `"mail": 5, "order": "A-005", "case": "return", `, `"mail": 5, "order": "A-005", `, mail(8), `{"mail": 8}`, `"mail": 11, "order": "A-011", "case": "return", "refund": 97.00`, `"mail": 11, "order": "A-011", "case": "return", "refund": "n/a"`)
		}
	}
	gen := alikeSends(t, a, chatReq{Message: pileMails(18)})
	s, r := hydraDone(t, a, gen.sessionID)
	m := s.Messages[1]
	want := `1 of the 18 mails has no answer: 8. The tries at it came to nothing. Mail 5 has no "case". Mail 11: "refund" has to be a number, and it's "n/a".`
	if r == nil || m.Note != want || r.Says != want {
		t.Errorf("under it stands %q, want %q", m.Note, want)
	}
	if ns := theMails(t, m.Content); !slices.Equal(ns, slices.DeleteFunc(upTo(18), func(n int) bool { return n == 8 })) {
		t.Errorf("the reply has the mails %v", ns)
	}
}

// Two lists in one message come back as one reply with their headings, when the model says that the job is wanted for the second
// as well; when it says nothing of it, the reply's note names what was taken.
func TestTwoListsThroughTheNetwork(t *testing.T) {
	goal := "Write a menu text of 80 words for every dish.\n\nStarters:\n" + lots(1, 12, "@. Soup @\n") + "\nMains:\n" + lots(1, 11, "@. Roast @\n")
	for others, want := range map[string]int{`{"P1": "dishes"}`: 23, `{"P1": "other"}`: 12} {
		_, a, by := pileNet(t, "Studio", "Laptop")
		for _, o := range by {
			o.says = func(q pileAsked) string {
				last := q.msgs[len(q.msgs)-1].Content
				switch {
				case q.kind == "question" && len(q.msgs) == 2:
					return `{"pile": true, "list": "A", "one": "dish", "many": "dishes", "form": "text", "words": 300}`
				case q.kind == "question":
					return `{"checks": [], "needs": "nothing", "others": ` + others + `}`
				}
				reply, under := "", ""
				_, things, _ := strings.Cut(last, "=== END OF THE REQUEST ===")
				for _, l := range strings.Split(things, "\n") {
					if s, ok := strings.CutPrefix(l, "Under “"); ok {
						under = strings.TrimSuffix(s, "”:") + " "
					}
					if m := regexp.MustCompile(`^(?:\[[^\]]+\] )?(\d+)\. ((?:Soup|Roast) \d+)$`).FindStringSubmatch(l); m != nil {
						reply += "[[" + under + m[1] + "]]\nA plate of " + m[2] + ".\n\n"
					}
				}
				return reply
			}
		}
		gen := alikeSends(t, a, chatReq{Message: goal})
		s, r := hydraDone(t, a, gen.sessionID)
		if r == nil {
			t.Fatalf("others %s: no run: %+v", others, s.Messages[1])
		}
		m := s.Messages[1]
		if n := strings.Count(m.Content, "A plate of "); n != want || strings.Contains(m.Content, "\n\n## Mains\n\n- **Roast 1:** A plate of Roast 1.\n") != (want == 23) {
			t.Errorf("others %s: %d dishes in\n%s", others, n, m.Content)
		}
		note := ""
		if want == 12 {
			note = "Taken were the 12 dishes from 1 to 12. Not taken: 11 more that look like them, from “1. Roast 1” on."
		}
		if m.Note != note || want == 23 && r.Says != "All 23 dishes are done." {
			t.Errorf("others %s: under it stands %q, and the block says %q", others, m.Note, r.Says)
		}
	}
}

// Rows with line breaks in them, pasted into the message, are as many things as there are rows, with Hydra and in a long task.
func TestPastedRowsBecomeAPile(t *testing.T) {
	goal := "Answer each of these reviews in 90 words.\n\nid,name,review\n" + lots(31, 44, "@,Ana,\"I bought it on day @.\n\nIt broke, on day @.\"\n")
	row := regexp.MustCompile(`(?m)^\| (\d+) \| Ana \| I bought it on day (\d+)\.<br><br>It broke, on day (\d+)\. \|$`)
	_, a, by := pileNet(t, "Studio", "Laptop")
	for _, o := range by {
		o.says = func(q pileAsked) string {
			last := q.msgs[len(q.msgs)-1].Content
			if q.kind == "question" {
				return `{"pile": true, "list": "A", "one": "review", "many": "reviews", "form": "text", "words": 300}`
			}
			reply := ""
			for _, m := range row.FindAllStringSubmatch(last, -1) {
				if m[1] == m[2] && m[2] == m[3] {
					reply += "[[" + m[1] + "]]\nSorry for day " + m[1] + ".\n\n"
				}
			}
			return reply
		}
	}
	good := func(text string) bool {
		for n := 31; n <= 44; n++ {
			if !strings.Contains(text, fmt.Sprintf("%d. Sorry for day %d.", n, n)) {
				return false
			}
		}
		return strings.Count(text, "Sorry for day") == 14
	}
	gen := alikeSends(t, a, chatReq{Message: goal})
	if s, r := hydraDone(t, a, gen.sessionID); r == nil || !good(s.Messages[1].Content) {
		t.Errorf("with Hydra: %+v\n%s", r, s.Messages[1].Content)
	}
	run := pileTask(t, a, goal)
	if rec := pileEnds(t, a, run); rec.Pile == nil || rec.Pile.Count != 14 || !good(replyOf(t, a, run).Content) {
		t.Errorf("a long task: %+v\n%s", rec.Pile, replyOf(t, a, run).Content)
	}
}
