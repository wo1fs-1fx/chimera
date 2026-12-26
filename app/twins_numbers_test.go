package main

import (
	"context"
	"strings"
	"testing"
)

func TestNumbersThatTookThePlaceOfOthers(t *testing.T) {
	before := "const R = 0.5, CATCH = 12;\n  if (!door.opening && p.z < -(HALL - 0.6) && door.open > 0.9) win();\nlet lives = 3;\n  vy -= 6.5 * dt;\nconst c = 0x2b3550, h2 = 4;\n  a(1); a(1);\n  row1.x = near(1);\n  row1.x = near(2);\n"
	for after, want := range map[string]string{
		strings.Replace(before, "!door.opening && p.z < -(HALL - 0.6)", "p.z < -(HALL - 0.3)", 1):     "0.3 was 0.6",
		strings.Replace(before, "CATCH = 12", "CATCH = 400", 1):                                       "400 was 12",
		strings.Replace(before, "vy -= 6.5 * dt", "vy -= 20 * dt", 1):                                 "20 was 6.5",
		strings.Replace(before, "win();", "win(2);", 1):                                               "", // it's new
		strings.Replace(before, "0x2b3550, h2 = 4", "0x2b3551, h3 = 4", 1):                            "",
		strings.Replace(before, "let lives = 3;", "let lives = 3; // three", 1):                       "",
		strings.Replace(before, "let lives = 3;\n", "", 1):                                            "",
		strings.Replace(before, "a(1); a(1);", "a(2); a(1);", 1):                                      "",
		strings.Replace(strings.Replace(before, "lives = 3", "lives = 5", 1), "0.9", "0.5", 1):        "0.5 was 0.9, 5 was 3",
		strings.ReplaceAll(before, "row1.x", "row2.x"):                                                "",
		strings.Replace(before, "  row1.x = near(1);\n  row1.x = near(2);", "  row1.x = near(3);", 1): "", // which of the two was it?
		strings.Replace(before, "near(1)", "near(3)", 1):                                              "3 was 1",
		before: "",
	} {
		all := newNumbers(before, after)
		var got []string
		for _, n := range all {
			got = append(got, n.is+" was "+n.was)
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("%q: %q, not %q", after, got, want)
		}
		if back := withOld(after, all); want != "" && !strings.Contains(back, strings.Split(want, " was ")[1][:1]) || len(all) == 2 && back != before {
			t.Errorf("%q: %q", after, back)
		}
	}
	// All of them at once when nothing needs them; else each alone.
	after := strings.NewReplacer("CATCH = 12", "CATCH = 400", "lives = 3", "lives = 5", "0.9", "0.5", "6.5", "20").Replace(before)
	for need, want := range map[string][2]string{
		"":          {before, "What he changed along with it and nothing needed, Chimera took back: 400 is 12 again, 0.5 is 0.9 again, 5 is 3 again, 20 is 6.5 again."},
		"lives = 5": {strings.Replace(before, "lives = 3", "lives = 5", 1), "What he changed along with it and nothing needed, Chimera took back: 400 is 12 again, 0.5 is 0.9 again, 20 is 6.5 again."},
		"nothing":   {after, ""},
	} {
		asked := 0
		next, said := unneeded(context.Background(), before, after, func(s string) bool { asked++; return strings.Contains(s, need) })
		if next != want[0] || said != want[1] || asked > 5 {
			t.Errorf("%s, asked %d: %s\n%s", need, asked, said, next)
		}
	}
	// Whoever changed very many has written it anew.
	was, is := "", ""
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		was += "const many" + n + " = 1;\n"
		is += "const many" + n + " = 2;\n"
	}
	if next, said := unneeded(context.Background(), was, is, func(string) bool { return true }); next != is || said != "" || len(newNumbers(was, is)) != 7 {
		t.Errorf("seven of them: %q %q", next, said)
	}
}

// The whole way: he puts right what's wrong and changes a number beside it. The checks come out right without that too.
func TestANumberChangedWithoutNeedGoesBack(t *testing.T) {
	page, fixed, ask, o, send := forksGame(t)
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), allWork, toolsSay("They land on the forks now, and they begin further out.\n\n<<<<<<< FIND\n  caught++;\n=======\n  caught++;\n  forks.push(crate);\n>>>>>>> END\n<<<<<<< FIND\nlet caught = 0, lives = 3, paused = false, x = 10;\n=======\nlet caught = 0, lives = 3, paused = false, x = 90;\n>>>>>>> END"), toolsSay("never asked"))
	_, m := send(ask)
	if w := m.Twins; m.Content != inHTML(fixed) || w == nil || w.Over != "clean" || len(w.Turns) != 3 || w.Turns[1].Fixed != "They land on the forks now, and they begin further out. What he changed along with it and nothing needed, Chimera took back: 90 is 10 again." {
		t.Fatalf("%s\n%s", mustJSON(w), m.Content[:400])
	}
}

// One that a check needs stays: here it's what was wrong.
func TestANumberThatWasWrongStays(t *testing.T) {
	page, _, ask, o, send := forksGame(t)
	page = strings.Replace(strings.Replace(page, "  caught++;", "  caught++;\n  forks.push(crate);", 1), "lives--;", "lives -= 0;", 1)
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), allWork, editing("One costs a life now.", "function missed() { lives -= 0; }", "function missed() { lives -= 1; }"), toolsSay("never asked"))
	_, m := send(ask)
	if w := m.Twins; m.Content != inHTML(strings.Replace(page, "lives -= 0", "lives -= 1", 1)) || w == nil || w.Over != "clean" || len(w.Turns) != 3 || w.Turns[1].Fixed != "One costs a life now." {
		t.Fatalf("%s\n%s", mustJSON(w), m.Content[:500])
	}
}
