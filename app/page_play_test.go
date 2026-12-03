package main

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The whole page in a reply: the biggest closed html block with a page in it.
func TestThePageInAReply(t *testing.T) {
	page := "<!doctype html>\n<html><body><canvas></canvas><script>1</script></body></html>"
	for _, c := range []struct{ reply, want string }{
		{"Here it is:\n\n```html\n" + page + "\n```\nHave fun.", page},
		{"```html\n<div>a part</div>\n```\n\n```html\n" + page + "\n```", page},
		{"```javascript\nconsole.log(1)\n```", ""},
		{"```html\n<div>only a part</div>\n```", ""},
		{"```html\n" + page + "\n", ""}, // cut off before its fence closes
		{"````html\n" + page + "\n```\nstill inside\n````", page + "\n```\nstill inside"},
		// Written out with no fence at all, as the chat shows it: to the first </html>.
		{"Here's your game, a whole page:\n\n" + page + "\n\nEnjoy it.", page},
		{"Here it is:\r\n" + strings.ReplaceAll(page, "\n", "\r\n") + "\r\n", page},
		{"Here it is:\n\n" + page[:len(page)-7], ""},                  // cut off before </html>
		{"Run this first:\n\n```bash\nnpm start\n```\n\n" + page, ""}, // a fence elsewhere: the chat doesn't show it as a page
		{"<!DOCTYPE HTML>\n<p>hi</p>\n</HTML>\nmore words", "<!DOCTYPE HTML>\n<p>hi</p>\n</HTML>"},
	} {
		got, ok := pageInReply(c.reply)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%q gave %q", c.reply, got)
		}
	}
}

// A page a model wrote from a skill is played in a real hidden Chrome before the reply is
// done, and how it went is kept with the reply; other replies' pages aren't played.
func TestAPageWrittenFromASkillIsPlayed(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	o := newSkillOllama(t)
	a, _ := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.SkillsAuto = true }) // skills picked by their words, as before Dec 2
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	writeTestSkill(t, a.skills.dir, "alpha", "Racing starter.", "racing, game", testSkillPage, "")
	trustSkill(t, a.skills, "alpha")
	reply := func(s string) {
		o.mu.Lock()
		o.reply = s
		o.mu.Unlock()
	}
	var sid string // the chat the last message went to
	askIn := func(chat, msg string) *SessionMessage {
		t.Helper()
		gen, err := a.gens.Start(chatReq{SessionID: chat, Message: msg, Model: "qwen3:14b", Here: true})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		sid = s.ID
		return &s.Messages[len(s.Messages)-1]
	}
	ask := func(msg string) *SessionMessage { t.Helper(); return askIn("", msg) }

	broken := strings.Replace(testSkillPage, `window.addEventListener("keydown", (e) => { if (e.code === "Space") window.started = true; });`,
		`window.addEventListener("keydown", (e) => { if (e.code === "ArrowRight") train.move(dx); });`, 1)
	reply("I started from the alpha skill.\n\n```html\n" + broken + "\n```")
	m := ask("make a racing game")
	pc := m.PageCheck
	if pc == nil || pc.OK || pc.Why != "" || !strings.Contains(strings.Join(pc.Problems, "\n"), "train is not defined") ||
		!reflect.DeepEqual(pc.Skills, []string{"alpha"}) || pc.Played == "" || pc.Chars != len(broken) {
		t.Fatalf("a page that breaks when it's played: %+v", pc)
	}
	// Asked to fix it, in the same chat: no skill is picked again, and the page it writes
	// again is played too, so the fix is checked like the first page.
	first := sid
	reply("Fixed: the train moves now.\n\n```html\n" + testSkillPage + "\n```")
	fix := askIn(first, "The page you wrote breaks when it runs. Fix that and send the whole page again, as one HTML file.")
	if pc := fix.PageCheck; pc == nil || !pc.OK || !reflect.DeepEqual(pc.Skills, []string{"alpha"}) {
		t.Fatalf("the fixed page in the same chat: %+v", pc)
	}
	if s, _ := a.sessions.Get(first); len(s.Messages) != 4 || len(s.Messages[2].Skills) > 0 || s.Messages[2].SkillLine != "" {
		t.Fatalf("the follow-up was given the skill again: %d messages, %+v", len(s.Messages), s.Messages[2].Skills)
	}
	reply("Here it is again.\n\n```html\n" + broken + "\n```")
	if pc := askIn(first, "make the train faster").PageCheck; pc == nil || pc.OK {
		t.Fatalf("a later change that breaks it: %+v", pc)
	}
	reply("```html\n" + testSkillPage + "\n```")
	if pc := ask("hello there, how are you").PageCheck; pc != nil {
		t.Fatalf("a reply to a message with no skill was played: %+v", pc)
	}
	if pc := askIn(sid, "now write me a page").PageCheck; pc != nil {
		t.Fatalf("a page in a chat that never had a skill was played: %+v", pc)
	}

	reply("```html\n" + testSkillPage + "\n```")
	if pc := ask("make a racing game").PageCheck; pc == nil || !pc.OK || len(pc.Problems) > 0 || pc.Secs <= 0 {
		t.Fatalf("a page that works: %+v", pc)
	}
	if pc := ask("hello there, how are you").PageCheck; pc != nil {
		t.Fatalf("a reply to a message with no skill was played: %+v", pc)
	}
	reply("```html\n" + testSkillPage)
	if pc := ask("make a racing game").PageCheck; pc != nil {
		t.Fatalf("a page cut off was played: %+v", pc)
	}
	// A line of three backticks inside the page ends its block early: said first.
	fenced := strings.Replace(testSkillPage, "</body>", "<pre>\n```\nnpm start\n```\n</pre>\n</body>", 1)
	reply("Here:\n\n```html\n" + fenced + "\n```")
	if pc := ask("make a racing game").PageCheck; pc == nil || pc.OK || len(pc.Problems) == 0 || !strings.HasPrefix(pc.Problems[0], "the page stops after its line ") {
		t.Fatalf("a page cut short by a line of backticks in it: %+v", pc)
	}
}

// A page whose block a line of backticks inside it ended early is told from one that ends
// where it should, or one that isn't a whole page.
func TestAPageCutByABacktickLineInIt(t *testing.T) {
	page := "<!doctype html>\n<html><body>\n<script type=\"text/markdown\">\n## Install\n```\nnpm i\n```\n</script>\n</body></html>"
	reply := "Here it is:\n\n```html\n" + page + "\n```\nEnjoy."
	got, ok := pageInReply(reply)
	if !ok || got != "<!doctype html>\n<html><body>\n<script type=\"text/markdown\">\n## Install" || !fenceInPage(reply, got) {
		t.Fatalf("cut at the inner fence: %q, %v", got, fenceInPage(reply, got))
	}
	if !strings.HasPrefix(fenceInPageProblem(got), "the page stops after its line 4: ") {
		t.Fatal(fenceInPageProblem(got))
	}
	whole := strings.ReplaceAll(page, "```", "~~~")
	reply = "```html\n" + whole + "\n```"
	if got, ok := pageInReply(reply); !ok || got != whole || fenceInPage(reply, got) {
		t.Fatalf("fenced with ~~~ inside: %q", got)
	}
	if fenceInPage("```html\n<div>a part</div>\n```\nthen </html>", "<div>a part</div>") {
		t.Fatal("a part of a page isn't a page cut short")
	}
}

// A problem that names a line of the page gets that line, and a reassigned constant the
// line that declared it (a model given only "line 414" sent the same page back, Nov 29).
// The columns are the ones Chrome gave for each kind of assignment.
func TestAProblemQuotesThePagesLine(t *testing.T) {
	assign := "script error: Uncaught TypeError: Assignment to constant variable. (the page, line %d, column %d)"
	page := strings.Join([]string{
		"<!doctype html><script>",                          // 1
		"const packs = [];",                                // 2
		"function f() { const packs = 1; return packs; }",  // 3: shut off, not in reach
		"let zombies = [];",                                // 4
		"function start() {",                               // 5
		"  zombies = []; packs = [];",                      // 6
		"}",                                                // 7
		"const lives = 3, kills = 0;",                      // 8
		"function hit() { if (lives === 3) ++kills; }",     // 9
		"const [a, b] = [1, 2]; const s = '`x` {';",        // 10
		"function g() { [b] = [3]; s += '`'; }",            // 11
		"{ const n = 0; n++; }",                            // 12
		"x = 1; // " + strings.Repeat("long ", 60) + "end", // 13
	}, "\n")
	for _, c := range []struct {
		line, col int
		want      string
	}{
		{6, 23, ". Line 6 is `zombies = []; packs = [];`. `packs` is a const, declared on line 2: `const packs = [];`"},
		{9, 37, ". `kills` is a const, declared on line 8: `const lives = 3, kills = 0;`"},
		{11, 17, ". `b` is a const, declared on line 10: "},
		{11, 29, ". `s` is a const, declared on line 10: ``const [a, b] = [1, 2]; const s = '`x` {';``"},
		{12, 17, ". Line 12 is `{ const n = 0; n++; }`"}, // declared on the same line: said once
		{13, 3, ". Line 13 is `x = 1; // long long"},
	} {
		p := fmt.Sprintf(assign, c.line, c.col)
		got := quoteLines([]string{p}, page)[0]
		if !strings.HasPrefix(got, p) || !strings.Contains(got, c.want) {
			t.Errorf("line %d column %d: %q", c.line, c.col, got)
		}
	}
	if got := quoteLines([]string{fmt.Sprintf(assign, 12, 17)}, page)[0]; strings.Contains(got, "declared on") {
		t.Errorf("the same line twice: %q", got)
	}
	if got := quoteLines([]string{fmt.Sprintf(assign, 13, 3)}, page)[0]; len([]rune(got)) > 300 || !strings.HasSuffix(got, "…`") {
		t.Errorf("a long line: %q", got)
	}
	untouched := []string{"script error: boom (https://cdn.jsdelivr.net/npm/three.js, line 3, column 2)", "it hadn't finished loading after 20 s",
		"script error: boom (the page, line 99, column 1)"}
	if got := quoteLines(untouched, page); !slices.Equal(got, untouched) {
		t.Errorf("changed %q", got)
	}
	if got := quoteLines([]string{"console error: bad (the page, line 4)"}, page)[0]; got != "console error: bad (the page, line 4)" {
		t.Errorf("a console error, whose line is where it was logged: %q", got)
	}
	if got := quoteLines([]string{"script error: Uncaught ReferenceError: dx is not defined (the page, line 4, column 1)"}, page)[0]; !strings.HasSuffix(got, ". Line 4 is `let zombies = [];`") {
		t.Errorf("another script error: %q", got)
	}
}

func TestThePlayQuotesTheBrokenLine(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page := "<!doctype html><html><body><p>a game</p><script>\nconst packs = [];\naddEventListener(\"keydown\", () => {\n  packs = [];\n});\n</script></body></html>"
	pc := playPage(context.Background(), page, "", false)
	if got := strings.Join(pc.Problems, "\n"); pc.OK || !strings.Contains(got, "Line 4 is `packs = [];`. `packs` is a const, declared on line 2: `const packs = [];`") {
		t.Fatalf("%v %q %s", pc.OK, got, pc.Why)
	}
}

// Ask it to fix that's message begins as pageFixAsk says, so no skill is picked for it.
func TestAskItToFixThatsWordsAreKnown(t *testing.T) {
	js, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "p.value = `"+pageFixAsk+" ") {
		t.Fatalf("web/app.js's fixpage no longer begins %q", pageFixAsk)
	}
}
