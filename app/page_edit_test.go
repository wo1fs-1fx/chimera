package main

import (
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// editTestPage is a page as the lab's templates write them: lines that repeat (</div>),
// a long line holding several elements, and a script with a wrong name in it.
const editTestPage = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Star Dodger</title>
  <style>
    :root { --accent: #9b8cff; }
    .card { padding: 12px; }
  </style>
</head>
<body>
  <nav class="bar"><a href="#">Home</a> <a href="#shop">Shop</a> <a href="#help">Help</a> <span class="ribbon">Free returns for 30 days</span></nav>
  <div class="rail">
    <div class="card">
      <h3>Free engraving</h3>
      <p>Your initials, laser-cut.</p>
    </div>
    <div class="card">
      <h3>Two-year warranty</h3>
      <p>Repairs on us.</p>
    </div>
  </div>
  <h1>Catch the stars</h1>
  <script>
    const COLORS = { hazard: "#f55", star: "#fc3" };
    function draw(ctx) {
      ctx.fillStyle = COLOURS.hazard;
    }
  </script>
</body>
</html>`

func TestPageEditsAreRead(t *testing.T) {
	reply := "Typo fixed, and an AFTER.\n\n```text\n<<<<<<< FIND\n      ctx.fillStyle = COLOURS.hazard;\n=======\n      ctx.fillStyle = COLORS.hazard;\n>>>>>>> END\n```\n\n<<<<<<< AFTER\n  <h1>Catch the stars</h1>\n=======\n  <p>Use the arrows.</p>\n>>>>>>> END\n"
	got, bad := parsePageEdits(reply)
	if bad != "" || len(got) != 2 || got[0].After || got[0].Find != "      ctx.fillStyle = COLOURS.hazard;" || !got[1].After || got[1].Replace != "  <p>Use the arrows.</p>" {
		t.Fatalf("%q %#v", bad, got)
	}
	if got, bad := parsePageEdits(strings.ReplaceAll(reply, "\n", "\r\n")); bad != "" || len(got) != 2 {
		t.Fatalf("Windows line ends: %q %#v", bad, got)
	}
	if got, _ := parsePageEdits("<<<<<<< find\na\n=======\nb\n>>>>>>> end"); len(got) != 1 {
		t.Fatalf("lowercase markers: %#v", got)
	}
	if got, _ := parsePageEdits("<<<<<<< FIND\na\n=======\nb\n>>>>>>> END\n<<<<<<< FIND\na\n=======\nb\n>>>>>>> END"); len(got) != 1 {
		t.Fatalf("a repeated edit counts once: %#v", got)
	}
	for why, r := range map[string]string{
		"isn't finished":           "<<<<<<< FIND\na\n=======\nb\n>>>>>>> END\n<<<<<<< FIND\nc\n=======\nd",  // the reply was cut off
		"runs into the next":       "<<<<<<< FIND\na\n>>>>>>> END\n<<<<<<< FIND\nb\n=======\nc\n>>>>>>> END", // no =======
		"nothing to FIND":          "<<<<<<< FIND\n\n=======\nb\n>>>>>>> END",
		"a line of backticks":      "<<<<<<< FIND\na\n=======\na\n```\n>>>>>>> END",
		"isn't finished\x00no END": "<<<<<<< FIND\na\n=======\nb",
		"no ======= line":          "<<<<<<< FIND\na\n>>>>>>> END\n<<<<<<< FIND\na\nb\n>>>>>>> END", // before and after as two FINDs (qwen3.8:27b, Dec 3)
	} {
		if got, bad := parsePageEdits(r); len(got) != 0 || !strings.Contains(bad, strings.Split(why, "\x00")[0]) {
			t.Errorf("%s: %q %#v", why, bad, got)
		}
	}
	if got, bad := parsePageEdits("Here's the whole page:\n\n```html\n" + editTestPage + "\n```"); len(got) != 0 || bad != "" {
		t.Fatalf("a whole page has no edits: %q %#v", bad, got)
	}
}

// An edit the parser can't read makes the whole reply unread, so it never goes in half: one
// whose opener comes after other text on its line, in a quote, or in another form (the review,
// Dec 3).
func TestAnEditItCantReadIsNoEdit(t *testing.T) {
	title := "<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END"
	headline := "<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END"
	for _, c := range []struct{ name, reply, line string }{
		{"numbered", "1. " + headline + "\n\n2.\n" + title, "1. <<<<<<< FIND"},
		{"a list item", "- " + headline + "\n- " + title, "- <<<<<<< FIND"},
		{"quoted", "> " + strings.ReplaceAll(headline, "\n", "\n> ") + "\n\n" + title, "> <<<<<<< FIND"},
		{"after it", title + "\n\nAnd the headline: " + headline, "And the headline: <<<<<<< FIND"},
		{"SEARCH after a word", "Now: <<<<<<< SEARCH\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> REPLACE\n\n" + title, "Now: <<<<<<< SEARCH"},
		{"a marker after END", title + " <<<<<<< FIND\n  <h1>Catch the stars</h1>", ">>>>>>> END <<<<<<< FIND"},
		{"a marker inside new lines", "<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title> 2. <<<<<<< FIND\n>>>>>>> END", "<title>Comet Catcher</title> 2. <<<<<<< FIND"},
		// Conflict markers with other words, or shorter ones, and a ======= that no edit read: the
		// headline went missing while the title went in.
		{"HEAD and updated", strings.NewReplacer("<<<<<<< FIND", "<<<<<<< HEAD", ">>>>>>> END", ">>>>>>> updated").Replace(headline) + "\n\n" + title, "<<<<<<< HEAD"},
		{"ORIGINAL and UPDATED", strings.NewReplacer("<<<<<<< FIND", "<<<<<<< ORIGINAL", ">>>>>>> END", ">>>>>>> UPDATED").Replace(headline) + "\n\n" + title, "<<<<<<< ORIGINAL"},
		{"OLD and NEW", title + "\n\n" + strings.NewReplacer("<<<<<<< FIND", "<<<<<<< OLD", ">>>>>>> END", ">>>>>>> NEW").Replace(headline), "<<<<<<< OLD"},
		{"four brackets", strings.NewReplacer("<<<<<<< FIND", "<<<< FIND", "=======", "====", ">>>>>>> END", ">>>> END").Replace(headline) + "\n\n" + title, "<<<< FIND"},
		{"a ======= of its own", "FIND:\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n\n" + title, "======="},
		// In an html block, an edit in another form to <body> or <html> isn't a page written whole
		// (Dec 4): the dark background went missing while the title went in.
		{"OLD in an html block, to <body>", "Done.\n\n```html\n<<<<<<< OLD\n<body>\n=======\n<body class=\"dark\">\n>>>>>>> NEW\n```\n\n" + title, "<<<<<<< OLD"},
		{"HEAD in an html block, to <html>", "```html\n<<<<<<< HEAD\n<html lang=\"en\">\n=======\n<html lang=\"fr\">\n>>>>>>> updated\n```\n\n" + title, "<<<<<<< HEAD"},
		{"four brackets in an html block, to <body>", "```html\n<<<< FIND\n<body>\n====\n<body class=\"dark\">\n>>>> END\n```\n\n" + title, "<<<< FIND"},
	} {
		got, bad := parsePageEdits(c.reply)
		if len(got) != 0 || bad != "one of its edits isn't in the form asked for: "+inlineCode(c.line) {
			t.Errorf("%s: %q %#v", c.name, bad, got)
		}
	}
	// Both openers at the start of their lines: both are read.
	if got, bad := parsePageEdits("1.\n" + headline + "\n\n2.\n" + title); bad != "" || len(got) != 2 {
		t.Fatalf("numbered on lines of their own: %q %#v", bad, got)
	}
	// Words that name the form, in a sentence, are no edit; nor is a page written whole that holds them.
	for _, reply := range []string{
		"I used one <<<<<<< FIND block per change, ending each with >>>>>>> END as asked.\n\n" + headline + "\n\n" + title,
		"Each edit is a `<<<<<<< FIND` block.\n\n" + headline + "\n\n" + title,
		headline + "\n\n" + title + "\n\nThe page as it is now:\n\n```html\n" + strings.Replace(editTestPage, "</h1>", "</h1>\n  <pre>\n<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> main\n  </pre>", 1) + "\n```",
	} {
		if got, bad := parsePageEdits(reply); bad != "" || len(got) != 2 {
			t.Errorf("words naming the form: %q %d edits\n%s", bad, len(got), reply)
		}
	}
	// A reply cut off in its last edit is still named so, its ======= read as that edit's.
	if _, bad := parsePageEdits(title + "\n\n<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch"); bad != "its last edit isn't finished" {
		t.Fatalf("cut off: %q", bad)
	}
}

// End to end: a reply with an edit Chimera can't read changes nothing, and the whole page is
// asked for, as for any edits that don't fit.
func TestAReplyWithAnEditItCantReadGoesInWhole(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", "/no/chrome/here")
	o := newEditOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	req := chatReq{Model: "qwen3:14b", Here: true, Message: "make a little game"}
	o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
	gen, err := a.gens.Start(req)
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	raw := "Renamed it.\n\n1. <<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch Comets</h1>\n>>>>>>> END\n\n2.\n<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END"
	renamed := strings.Replace(strings.Replace(editTestPage, "Star Dodger", "Comet Catcher", 1), "Catch the stars", "Catch Comets", 1)
	o.answer(raw, "Renamed.\n\n```html\n"+renamed+"\n```")
	before := o.count()
	req.SessionID, req.Message, req.Edits = gen.sessionID, "Rename it Comet Catcher", true
	gen, err = a.gens.Start(req)
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	user, reply := s.Messages[len(s.Messages)-2], s.Messages[len(s.Messages)-1]
	if o.count() != before+2 || reply.Edits != "" || reply.EditsFailed != raw || user.EditLine != pageWholeAsk ||
		!strings.Contains(reply.Note, "isn't in the form asked for: `1. <<<<<<< FIND`") {
		t.Fatalf("%d requests, edits %q, failed %v, %q", o.count()-before, reply.Edits, reply.EditsFailed == raw, reply.Note)
	}
	if p, _ := pageInReply(reply.Content); p != renamed {
		t.Fatalf("the whole page asked for isn't the reply's page: %s", reply.Content)
	}
	// So does one in an html block that edits <body>, beside an edit it reads: the title went in and
	// the dark background was lost (Dec 4).
	c := newEditChat(t)
	c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	raw = "Dark, and renamed.\n\n```html\n<<<<<<< OLD\n<body>\n=======\n<body class=\"dark\">\n>>>>>>> NEW\n```\n\n<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END"
	dark := strings.NewReplacer("<body>", "<body class=\"dark\">", "Star Dodger", "Comet Catcher").Replace(editTestPage)
	c.o.answer(raw, "Here it is.\n\n```html\n"+dark+"\n```")
	before = c.o.count()
	_, reply = c.ask(chatReq{Message: "make it dark and rename it Comet Catcher", Edits: true})
	if p, _ := pageInReply(reply.Content); p != dark || c.o.count() != before+2 || reply.EditsFailed != raw || !strings.Contains(reply.Note, "isn't in the form asked for: `<<<<<<< OLD`") {
		t.Fatalf("an edit to <body> in an html block: %d requests, failed %v, %q\n%s", c.o.count()-before, reply.EditsFailed == raw, reply.Note, reply.Content)
	}
}

// Under a reply, "What it wrote" counts every edit it wrote, also those in a form Chimera can't read,
// which kept them all out; not words naming the form in a sentence. app.js's fillEdits runs with Node.
func TestWhatItWroteCountsEveryEdit(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	title := "<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END"
	headline := "<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END"
	cases := []struct {
		raw  string
		want int
	}{
		{headline + "\n\n" + title, 2},
		{"1. " + headline + "\n\n2.\n" + title, 2},
		{"> " + strings.ReplaceAll(headline, "\n", "\n> ") + "\n\n" + title, 2},
		{strings.NewReplacer("FIND", "SEARCH", "END", "REPLACE").Replace(headline) + "\n\n" + title, 2},
		{strings.NewReplacer("<<<<<<< FIND", "<<<<<<< HEAD", ">>>>>>> END", ">>>>>>> updated").Replace(headline) + "\n\n" + title, 2},
		{strings.NewReplacer("<<<<<<< FIND", "<<<< FIND", "=======", "====", ">>>>>>> END", ">>>> END").Replace(headline) + "\n\n" + title, 2},
		{"I used one <<<<<<< FIND block per change.\n\n" + title, 1},
	}
	var raws []string
	for _, c := range cases {
		raws = append(raws, c.raw)
	}
	b, _ := json.Marshal(map[string]any{"edits": raws})
	file := filepath.Join(t.TempDir(), "cases.json")
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "testdata/web_change_test.js", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var got struct{ Counts []int }
	if err := json.Unmarshal(out, &got); err != nil || len(got.Counts) != len(cases) {
		t.Fatalf("%v\n%s", err, out)
	}
	for i, c := range cases {
		if got.Counts[i] != c.want {
			t.Errorf("%d edits, not %d:\n%s", got.Counts[i], c.want, c.raw)
		}
	}
}

// A Change it box with words typed in it waits, hidden, while a reply is on its way, and comes back
// under the same page after it: with an engine picked the box hides, and a message sent to the
// engine meanwhile took it away with what was typed (Dec 4). It goes once a newer page is the one
// a change goes into. app.js's syncChange runs with Node.
func TestAChangeItBoxWaitsWhileAReplyIsOnItsWay(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	page := func(h1 string) string {
		return "Here it is.\n\n```html\n<!doctype html>\n<html><head><title>Star Dodger</title></head>\n<body><h1>" + h1 + "</h1></body>\n</html>\n```"
	}
	words := []SessionMessage{{Role: "user", Content: "make a little game"}, {Role: "assistant", Content: page("Catch the stars")},
		{Role: "user", Content: "what does it draw with?"}, {Role: "assistant", Content: "A canvas."}}
	newer := slices.Clone(words)
	newer[3].Content = page("Catch them all")
	type chatJSON struct {
		Messages []SessionMessage `json:"messages"`
		Typed    int              `json:"typed"`
		Busy     bool             `json:"busy"`
	}
	b, _ := json.Marshal(map[string]any{"chats": []chatJSON{{words, 1, true}, {words, 1, false}, {newer, 1, false}}})
	file := filepath.Join(t.TempDir(), "cases.json")
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "testdata/web_change_test.js", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	type box struct{ Kept, Shown bool }
	var got struct{ Boxes []box }
	if err := json.Unmarshal(out, &got); err != nil || len(got.Boxes) != 3 {
		t.Fatalf("%v\n%s", err, out)
	}
	for i, want := range []box{{Kept: true}, {Kept: true, Shown: true}, {}} {
		if got.Boxes[i] != want {
			t.Errorf("chat %d: the box %+v, not %+v", i, got.Boxes[i], want)
		}
	}
}

// The context panel counts what a chat sends as it's sent: to a chat model, an edited reply as the
// model wrote it when its message asked for edits, and every line on the page; to an engine, with
// tools or not, each reply as the chat shows it, and no line asking for edits, as engineHistory
// sends them. It counted an engine without tools as a chat model, and left out an engine's line
// asking for the whole page when it had tools (Dec 4). app.js runs with Node.
func TestTheContextCountsWhatAnEngineIsSent(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	raw := "<<<<<<< FIND\na\n=======\nb\n>>>>>>> END"
	shown := "Fixed.\n\n```html\n" + editTestPage + "\n```"
	type m struct {
		Role     string `json:"role"`
		Content  string `json:"content,omitempty"`
		Edits    string `json:"edits,omitempty"`
		EditLine string `json:"edit_line,omitempty"`
	}
	cases := []struct {
		M      m      `json:"m"`
		Asked  string `json:"asked"`
		Engine bool   `json:"engine"`
		want   string
	}{
		{M: m{Role: "assistant", Content: shown, Edits: raw}, Asked: pageEditAsk, want: raw},
		{M: m{Role: "assistant", Content: shown, Edits: raw}, Asked: pageEditAsk, Engine: true, want: shown},
		{M: m{Role: "assistant", Content: shown, Edits: raw}, Asked: pageTypedAsk, want: shown},
		{M: m{Role: "user", Content: "Change the headline", EditLine: pageEditAsk}, want: pageEditAsk},
		{M: m{Role: "user", Content: "Change the headline", EditLine: pageEditAsk}, Engine: true, want: ""},
		{M: m{Role: "user", Content: "Fix that.", EditLine: pageWholeAsk}, Engine: true, want: pageWholeAsk},
		{M: m{Role: "user", Content: "thanks", EditLine: pageTypedAsk}, Engine: true, want: pageTypedAsk},
	}
	b, _ := json.Marshal(map[string]any{"sent": cases})
	file := filepath.Join(t.TempDir(), "cases.json")
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "testdata/web_change_test.js", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var got struct{ Sent []string }
	if err := json.Unmarshal(out, &got); err != nil || len(got.Sent) != len(cases) {
		t.Fatalf("%v\n%s", err, out)
	}
	for i, c := range cases {
		if got.Sent[i] != c.want {
			t.Errorf("%s (asked %.20q, engine %v) counted as sent:\n%.60q\nnot\n%.60q", c.M.Role, c.Asked, c.Engine, got.Sent[i], c.want)
		}
	}
}

// A whole page written instead of edits is taken as it is, also when its words name the form it was
// asked for. The mention was read as an edit it couldn't read, so the whole page was asked for again,
// and the first page kept as edits that didn't fit (Dec 4).
func TestAWholePageThatNamesTheEditFormIsTaken(t *testing.T) {
	renamed := strings.Replace(editTestPage, "Star Dodger", "Comet Catcher", 1)
	for _, words := range []string{
		"The rename touches several places, so rather than <<<<<<< FIND blocks here is the whole page:",
		// However the words name it, at the end of a line or at its start (Dec 4).
		"Here's the whole page instead of <<<<<<< FIND:", "I didn't use `<<<<<<< FIND`.", "I rewrote the page instead of using <<<<<<< FIND",
		"<<<<<<< FIND blocks weren't needed, so here is the whole page:",
	} {
		c := newEditChat(t)
		c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
		c.ask(chatReq{Message: "make a little game"})
		c.o.answer(words+"\n\n```html\n"+renamed+"\n```", "Renamed.\n\n```html\n"+renamed+"\n```")
		before := c.o.count()
		user, reply := c.ask(chatReq{Message: "Rename it Comet Catcher", Edits: true})
		if p, _ := pageInReply(reply.Content); p != renamed || c.o.count() != before+1 || reply.EditsFailed != "" || user.EditLine != pageWholeAsk ||
			!strings.Contains(reply.Note, "It wrote the whole page out instead of edits.") {
			t.Errorf("%q: %d requests, failed %q, edit line %q, %q", words, c.o.count()-before, reply.EditsFailed, user.EditLine, reply.Note)
		}
	}
	// Edits it can't read beside a page for another file aren't a whole page written instead.
	c := newEditChat(t)
	c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	about := strings.Replace(editTestPage, "<h1>Catch the stars</h1>", "<h1>About</h1>", 1)
	c.o.answer("<<<<<<< SEARCH\n<a href=\"#help\">Help</a>\n=======\n<a href=\"about.html\">About</a>\n>>>>>>> REPLACE\n\n**about.html**\n\n```html\n"+about+"\n```",
		"Added.\n\n```html\n"+renamed+"\n```")
	before := c.o.count()
	if _, reply := c.ask(chatReq{Message: "Add an about page", Edits: true}); c.o.count() != before+2 || !strings.Contains(reply.Note, "isn't in the form asked for") {
		t.Errorf("edits beside another file's page: %d requests, %q", c.o.count()-before, reply.Note)
	}
	// Nor is a page beside an edit in another form, whatever names it: a new page the edit links to,
	// or the page as it was, quoted before the change. Taken as the page, it dropped the change, and
	// the note said the page was written whole (Dec 4).
	search := "<<<<<<< SEARCH\n<a href=\"#help\">Help</a>\n=======\n<a href=\"about.html\">About</a>\n>>>>>>> REPLACE"
	for _, reply := range []string{
		search + "\n\nAnd here is the new about page:\n\n```html\n" + about + "\n```",
		search + "\n\nHere is about.html:\n\n```html\n" + about + "\n```",
		"Your page now:\n\n```html\n" + editTestPage + "\n```\n\nThe change:\n\n" + search,
		"1. " + search + "\n\n```html\n" + about + "\n```",
		"1. <<<<<<< SEARCH\n2. <a href=\"#help\">Help</a>\n3. =======\n4. <a href=\"about.html\">About</a>\n5. >>>>>>> REPLACE\n\n```html\n" + about + "\n```",
		"> <<<<<<< SEARCH\n> <a href=\"#help\">Help</a>\n> =======\n> <a href=\"about.html\">About</a>\n> >>>>>>> REPLACE\n\n```html\n" + about + "\n```",
	} {
		c := newEditChat(t)
		c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
		c.ask(chatReq{Message: "make a little game"})
		c.o.answer(reply, "Added.\n\n```html\n"+renamed+"\n```")
		before := c.o.count()
		if _, r := c.ask(chatReq{Message: "Add an about page and link it from the nav", Edits: true}); c.o.count() != before+2 ||
			!strings.Contains(r.Note, "isn't in the form asked for") || strings.Contains(r.Note, "It wrote the whole page out instead of edits.") {
			t.Errorf("a page beside an edit in another form: %d requests, %q\n%s", c.o.count()-before, r.Note, reply)
		}
	}
	// But a page that is the page with the edit's change in is taken: the edit only shows what
	// changed, before or after it, quoted or not.
	linked := strings.Replace(editTestPage, "<a href=\"#help\">Help</a>", "<a href=\"about.html\">About</a>", 1)
	quoted := "> " + strings.ReplaceAll(search, "\n", "\n> ")
	for _, reply := range []string{
		"Here's the whole page:\n\n```html\n" + linked + "\n```\n\nThe change:\n\n" + search,
		"The change:\n\n" + search + "\n\nAnd the whole page:\n\n```html\n" + linked + "\n```",
		quoted + "\n\n```html\n" + linked + "\n```",
	} {
		c := newEditChat(t)
		c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
		c.ask(chatReq{Message: "make a little game"})
		c.o.answer(reply, "Added.\n\n```html\n"+renamed+"\n```")
		before := c.o.count()
		if _, r := c.ask(chatReq{Message: "Link the help to an about page", Edits: true}); c.o.count() != before+1 ||
			!strings.Contains(r.Note, "It wrote the whole page out instead of edits.") {
			t.Errorf("a page that holds the edit beside it: %d requests, %q\n%s", c.o.count()-before, r.Note, reply)
		} else if p, _ := pageInReply(r.Content); p != linked {
			t.Errorf("a page that holds the edit beside it: not taken\n%s", reply)
		}
	}
}

// The applier: whole lines, then a piece of one line, then spacing, then line by line;
// one place only, all or nothing, and the guards the lab's README asks for.
func TestEditPage(t *testing.T) {
	one := func(find, repl string) []pageEdit { return []pageEdit{{Find: find, Replace: repl}} }
	for _, c := range []struct {
		name  string
		edits []pageEdit
		from  string // the change it makes: this text...
		to    string // ...becomes this, the rest of the page as it was
		miss  string // or the page stays as it was, and this is said of it
		eased int
		also  [2]string // and this text becomes this too
	}{
		{name: "whole lines", edits: one("      ctx.fillStyle = COLOURS.hazard;", "      ctx.fillStyle = COLORS.hazard;"),
			from: "COLOURS.hazard", to: "COLORS.hazard"},
		{name: "whole lines, indent left out", edits: one("ctx.fillStyle = COLOURS.hazard;\n", "ctx.fillStyle = COLORS.hazard;"),
			from: "      ctx.fillStyle = COLOURS.hazard;", to: "      ctx.fillStyle = COLORS.hazard;"},
		{name: "two places", edits: one("    </div>", "    </section>"), miss: "in 2 places (lines 17, 21)"},
		{name: "a piece of a long line", edits: one(`<span class="ribbon">Free returns for 30 days</span>`, `<span class="ribbon">Free delivery on every order</span>`),
			from: "Free returns for 30 days", to: "Free delivery on every order", eased: 1},
		{name: "a piece with an indent in front", edits: one(`    <a href="#shop">Shop</a>`, `    <a href="#shop">Store</a>`),
			from: `<a href="#shop">Shop</a>`, to: `<a href="#shop">Store</a>`, eased: 1},
		{name: "too short a piece", edits: one("Shop</a>", "Store</a>"), miss: "`Shop</a>` is only part of line 12"},
		{name: "a piece inside a name", edits: one("OLOURS.hazard;", "OLORS.hazard;"), miss: "only part of line"},
		{name: "spaced differently", edits: one("<h1 >Catch the stars</h1 >", "<h1>Catch every star</h1>"),
			from: "  <h1>Catch the stars</h1>", to: "  <h1>Catch every star</h1>", eased: 1},
		{name: "line by line", edits: one("      <h3>Free engraving</h3>\n  <h1>Catch the stars</h1>", "      <h3>Free gift wrap</h3>\n  <h1>Catch them all</h1>"),
			from: "Free engraving</h3>", to: "Free gift wrap</h3>", also: [2]string{"Catch the stars", "Catch them all"}, eased: 1},
		{name: "not on the page", edits: one("  <h2>Catch the stars</h2>", "  <h2>Stars</h2>"), miss: "`<h2>Catch the stars</h2>` isn't on the page"},
		{name: "all or nothing", edits: append(one("      ctx.fillStyle = COLOURS.hazard;", "      ctx.fillStyle = COLORS.hazard;"), one("  <h2>Nope</h2>", "")...),
			miss: "edit 2: `<h2>Nope</h2>` isn't on the page"},
		{name: "new lines that leave some out", edits: one("    function draw(ctx) {\n      ctx.fillStyle = COLOURS.hazard;\n    }", "    function draw(ctx) {\n      // ... rest unchanged\n      ctx.fillStyle = COLORS.hazard;\n    }"),
			miss: "leave some out (`// ... rest unchanged`)"},
		{name: "after the lines it finds", edits: []pageEdit{{Find: "      <p>Repairs on us.</p>\n    </div>", Replace: "    <div class=\"card\">\n      <h3>Trade in</h3>\n    </div>", After: true}},
			from: "      <p>Repairs on us.</p>\n    </div>\n", to: "      <p>Repairs on us.</p>\n    </div>\n    <div class=\"card\">\n      <h3>Trade in</h3>\n    </div>\n"},
		{name: "after the lines it finds, put back as FIND would", edits: []pageEdit{{Find: "      <p>Repairs on us.</p>\n    </div>", Replace: "      <p>Repairs on us.</p>\n    </div>\n    <div class=\"card\">\n      <h3>Trade in</h3>\n    </div>", After: true}},
			from: "      <p>Repairs on us.</p>\n    </div>\n", to: "      <p>Repairs on us.</p>\n    </div>\n    <div class=\"card\">\n      <h3>Trade in</h3>\n    </div>\n"},
		{name: "after a piece", edits: []pageEdit{{Find: `<a href="#help">Help</a>`, Replace: `<a href="#faq">FAQ</a>`, After: true}},
			from: `<a href="#help">Help</a> `, to: "<a href=\"#help\">Help</a>\n<a href=\"#faq\">FAQ</a> ", eased: 1},
		{name: "taken out, with no blank line left", edits: one("    <div class=\"card\">\n      <h3>Two-year warranty</h3>\n      <p>Repairs on us.</p>\n    </div>", ""),
			from: "    </div>\n    <div class=\"card\">\n      <h3>Two-year warranty</h3>\n      <p>Repairs on us.</p>\n    </div>\n  </div>", to: "    </div>\n  </div>"},
		{name: "a change that changes nothing, beside one that does", edits: append(one("  <h1>Catch the stars</h1>", "  <h1>Catch the stars</h1>"), one("<title>Star Dodger</title>", "<title>Comet Catcher</title>")...),
			from: "Star Dodger", to: "Comet Catcher"},
		{name: "only changes that change nothing", edits: one("  <h1>Catch the stars</h1>", "  <h1>Catch the stars</h1>"), miss: "-"},
	} {
		r := editPage(editTestPage, c.edits)
		if c.miss != "" {
			if r.Page != editTestPage || (c.miss != "-" && (len(r.Misses) != 1 || !strings.Contains(r.Misses[0], c.miss))) || c.miss == "-" && r.Applied != 0 {
				t.Errorf("%s: should have left the page as it was: %+v", c.name, r.Misses)
			}
			continue
		}
		want := strings.Replace(editTestPage, c.from, c.to, 1)
		if c.also[0] != "" {
			want = strings.Replace(want, c.also[0], c.also[1], 1)
		}
		if len(r.Misses) > 0 || r.Page != want || r.Eased != c.eased {
			t.Errorf("%s: %v, eased %d\n%s", c.name, r.Misses, r.Eased, r.Page)
		}
	}
	// A card put in place of the one it found (the lab's dropped anchor): its words are named.
	r := editPage(editTestPage, one("    <div class=\"card\">\n      <h3>Free engraving</h3>\n      <p>Your initials, laser-cut.</p>\n    </div>",
		"    <div class=\"card\">\n      <h3>Trade in</h3>\n      <p>Get credit.</p>\n    </div>"))
	if !slices.Equal(r.Removed, []string{"Free engraving", "Your initials, laser-cut."}) {
		t.Fatalf("the words it took off the page: %q", r.Removed)
	}
	if r := editPage(editTestPage, one("ctx.fillStyle = COLOURS.hazard;", "ctx.fillStyle = COLORS.hazard;")); len(r.Removed) > 0 {
		t.Fatalf("a change to the script takes no words off the page: %q", r.Removed)
	}
	if r := editPage(editTestPage, one("\n  \n", "x")); len(r.Misses) != 1 || r.Page != editTestPage {
		t.Fatalf("an edit with nothing to find: %+v", r.Misses)
	}
	// Blank lines don't pile up: taking out a line between two blank ones leaves one.
	if r := editPage("a\n\nX\n\nb", one("X", "")); r.Page != "a\n\nb" {
		t.Fatalf("%q", r.Page)
	}
	if r := editPage("a\nb\n", one("\n\nb\n\n", "\nc\n\n")); r.Page != "a\nc\n" {
		t.Fatalf("blank lines round an edit: %q", r.Page)
	}
	// A line that only looks like it leaves lines out is a line of the page when the edit finds it.
	page := "<p>\n...\n</p>"
	if r := editPage(page, one("<p>\n...\n</p>", "<p>\n...\n</p>\n<p>more</p>")); len(r.Misses) > 0 || r.Page != page+"\n<p>more</p>" {
		t.Fatalf("%v %q", r.Misses, r.Page)
	}
}

// A line of dots where the lines it finds were leaves them out, also on a page that has
// dots somewhere else: spread syntax ([...list]) or "Loading…" (the review, Dec 3).
func TestDotsLeaveLinesOutOnAnyPage(t *testing.T) {
	spread := strings.Replace(editTestPage, "    function draw(ctx) {", "    const out = [...list];\n    function draw(ctx) {", 1)
	loading := strings.Replace(editTestPage, "  <h1>Catch the stars</h1>", "  <h1>Catch the stars</h1>\n  <p>Loading…</p>\n  <p>\n    ...\n  </p>", 1)
	rail := "  <div class=\"rail\">\n    <div class=\"card\">\n      <h3>Free engraving</h3>\n      <p>Your initials, laser-cut.</p>\n    </div>\n    <div class=\"card\">\n      <h3>Two-year warranty</h3>\n      <p>Repairs on us.</p>\n    </div>\n  </div>"
	newCard := "\n    <div class=\"card\">\n      <h3>Trade in</h3>\n      <p>Get credit.</p>\n    </div>\n  </div>"
	draw := "    function draw(ctx) {\n      ctx.fillStyle = COLOURS.hazard;\n    }"
	for _, c := range []struct {
		name, page string
		e          pageEdit
		dots       string
	}{
		{"cards as ... on a page with [...list]", spread, pageEdit{Find: rail, Replace: "  <div class=\"rail\">\n    ..." + newCard}, "..."},
		{"cards as … on a page with Loading…", loading, pageEdit{Find: rail, Replace: "  <div class=\"rail\">\n    …" + newCard}, "…"},
		{"cards as ... on a page with a line of dots elsewhere", loading, pageEdit{Find: rail, Replace: "  <div class=\"rail\">\n    ..." + newCard}, "..."},
		{"a script's body as ... on a page with [...list]", spread, pageEdit{Find: draw, Replace: "    function draw(ctx) {\n      if (!ctx) return;\n      ...\n    }"}, "..."},
	} {
		r := editPage(c.page, []pageEdit{c.e})
		if r.Page != c.page || r.Applied != 0 || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "leave some out (`"+c.dots+"`)") {
			t.Errorf("%s: should have been refused: %d applied, %q", c.name, r.Applied, r.Misses)
		}
	}
	// A line of dots the edit finds is kept, not standing for lines: it goes in.
	if r := editPage(loading, []pageEdit{{Find: "  <p>\n    ...\n  </p>", Replace: "  <p>\n    ...\n  </p>\n  <p>more</p>"}}); len(r.Misses) > 0 || !strings.Contains(r.Page, "    ...\n  </p>\n  <p>more</p>") {
		t.Fatalf("a line of dots it finds: %v", r.Misses)
	}
	// Dots written another way, or with a word or a comment after them, on any page. A line that is
	// dots and a name was taken for script spreading a value wherever it stood, in a page's markup
	// or a function's body too, so "...rest" in place of the cards went in, and the cards were lost.
	for _, dots := range []string{"...rest", "...others", "...existing", "...unchanged", "...same", "...etc", "...cards", "...rest,",
		"... <!-- rest -->", "... (rest of the cards)", "{...}", ". . .", "...;", "...,", "… and the rest", "etc...", "...more cards"} {
		r := editPage(editTestPage, []pageEdit{{Find: rail, Replace: "  <div class=\"rail\">\n    " + dots + newCard}})
		if r.Applied != 0 || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "leave some out (`"+dots+"`)") {
			t.Errorf("cards as %s: should have been refused: %d applied, %q", dots, r.Applied, r.Misses)
		}
	}
	for _, dots := range []string{"...unchanged", "... // rest of draw", "...rest"} {
		r := editPage(editTestPage, []pageEdit{{Find: draw, Replace: "    function draw(ctx) {\n      if (!ctx) return;\n      " + dots + "\n    }"}})
		if r.Applied != 0 || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "leave some out (`"+dots+"`)") {
			t.Errorf("a script's body as %s: should have been refused: %d applied, %q", dots, r.Applied, r.Misses)
		}
	}
	// Script spreading a value, where a spread stands: in a list, a call or an object.
	for _, spread := range []string{
		"      const all = [\n        ...rest.slice(1),\n        ...others\n      ];",
		"      const top = Math.max(\n        ...scores\n      );",
		"      return {\n        ...state,\n        score: 0\n      };",
	} {
		if r := editPage(editTestPage, []pageEdit{{Find: "      ctx.fillStyle = COLOURS.hazard;", Replace: spread}}); len(r.Misses) > 0 || !strings.Contains(r.Page, spread) {
			t.Errorf("a spread: %q\n%s", r.Misses, spread)
		}
	}
}

// A comment where lines it finds were, saying they're still there without dots
// ("// existing drawing code", "<!-- other cards -->"), leaves them out too. A comment that
// says something else goes in, and so does any comment in an edit that drops no line.
func TestCommentsThatLeaveLinesOut(t *testing.T) {
	rail := "  <div class=\"rail\">\n    <div class=\"card\">\n      <h3>Free engraving</h3>\n      <p>Your initials, laser-cut.</p>\n    </div>\n    <div class=\"card\">\n      <h3>Two-year warranty</h3>\n      <p>Repairs on us.</p>\n    </div>\n  </div>"
	railWith := func(l string) pageEdit {
		return pageEdit{Find: rail, Replace: "  <div class=\"rail\">\n    " + l + "\n    <div class=\"card\">\n      <h3>Trade in</h3>\n    </div>\n  </div>"}
	}
	draw := "    function draw(ctx) {\n      ctx.fillStyle = COLOURS.hazard;\n    }"
	drawWith := func(l, then string) pageEdit {
		return pageEdit{Find: draw, Replace: "    function draw(ctx) {\n      " + l + "\n      " + then + "\n    }"}
	}
	refused := func(name string, e pageEdit, line string) {
		t.Helper()
		if r := editPage(editTestPage, []pageEdit{e}); r.Applied != 0 || r.Page != editTestPage || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "leave some out (`"+line+"`)") {
			t.Errorf("%s: should have been refused: %d applied, %q", name, r.Applied, r.Misses)
		}
	}
	for _, l := range []string{
		"<!-- existing cards -->", "<!-- existing content -->", "<!-- Existing cards stay here -->", "<!-- other cards -->",
		"<!-- (original cards) -->", "<!-- previous cards -->", "<!-- rest of your cards -->", "<!-- keep the rest as is -->",
		"<!-- keep existing cards -->", "<!-- cards unchanged -->", "<!-- cards 1-2 here -->", "<!-- the two cards from before -->",
		"<!-- … existing cards … -->", "<!-- same as before -->", "<!-- ... -->",
	} {
		refused("HTML "+l, railWith(l), l)
	}
	for _, l := range []string{
		"// existing drawing code", "// keep the existing logic", "// rest of your code", "// rest of your ...", "// rest of function",
		"// original code here", "// original ...", "// same as above", "// remaining code", "// other code", "// other draw calls",
		"// existing code", "// unchanged", "// (unchanged)", "// etc.", "/* ... */", "// …", "// [...]", "// ... draw the ship ...",
		"// ... (drawing code)", "// ...the rest", "// ... keep as is ...", "# rest of the code",
		// longer ones, and ones with code-like stops in them, which a whole-comment pattern of a few words let through
		"// rest of the code remains unchanged", "/* rest of the code remains the same */", "// The rest of the function stays the same",
		"// rest of the drawing code is unchanged", "// code omitted for brevity", "// (code omitted for brevity)", "// unchanged code below",
		"// the draw function is unchanged", "// draw code is unchanged", "// existing code for drawing the ship",
		"// existing code to draw the ship goes here", "// Existing event handlers stay as they are", "// existing code; unchanged",
		"// existing code -> unchanged", "// draw the rest ...", "// draw stars, ship, etc. ...", "// rest of draw() unchanged",
		"// lines 50-80 unchanged", "// nothing else changes", "// keep everything else the same", "// put your code here",
	} {
		refused("script "+l, drawWith(l, "ctx.strokeStyle = COLORS.hazard;"), l)
	}
	for _, l := range []string{
		"<!-- unchanged cards -->", "<!-- cards omitted for brevity -->", "<!-- the first two cards are unchanged -->",
		"<!-- cards 1 and 2 unchanged -->", "<!-- more cards -->", "<!-- the other two cards -->", "<!-- the existing two cards stay here -->",
		"<!-- existing cards: Free engraving and Two-year warranty -->", "<!-- Card 1 and 2 stay the same -->",
	} {
		refused("HTML "+l, railWith(l), l)
	}
	// What a comment says, not a word in it: these go in, beside the line they change, which gives a
	// new line for the one it drops.
	for _, l := range []string{
		"// Rest timer", "// Draw the ship here",
		"// Remaining lives", "// Previous position", "// Original speed", "// Other enemies move faster", "// Existing high score",
		"// The ship goes here", "// Score goes here", "// the rest", "// Untouched tiles stay grey", "// Original size was 20",
		"// The rest of the HUD reads this", "// existing listeners are removed first", "// Compute the rest pose first...",
	} {
		e := drawWith(l, "ctx.fillStyle = COLORS.hazard;")
		if r := editPage(editTestPage, []pageEdit{e}); len(r.Misses) > 0 || !strings.Contains(r.Page, "      "+l+"\n      ctx.fillStyle = COLORS.hazard;") {
			t.Errorf("%s: a comment of its own should go in: %q", l, r.Misses)
		}
	}
	// But one with the words the guard's first version read as lines left out costs a whole page
	// there, as it did at first: a line of the same kind put in place of another (the ground's
	// fillStyle for the ship's) reads just like one changed in place, and such a comment then stood
	// for the lines it took out (Dec 4).
	for _, l := range []string{
		"// Reset everything else", "// Keep the previous score...", "// Pause: leave the speed unchanged",
		"<!-- Same as before, but green -->", "// and so on for each level", "// Speed stays the same", "// Colors unchanged",
	} {
		refused("beside a changed line: "+l, drawWith(l, "ctx.fillStyle = COLORS.hazard;"), l)
	}
	// An edit that leaves lines it finds out with nothing in their place: any comment there that speaks
	// of lines still there or elsewhere stands for them, also one that would be a comment beside a
	// changed line. Its play wouldn't see the lines gone: the script still runs.
	update := "    function update(dt) {\n      player.x += player.vx * dt;\n      player.y += player.vy * dt;\n      if (hit(player, hazard)) lives -= 1;\n      if (lives <= 0) gameOver();\n    }"
	game := strings.Replace(editTestPage, draw, update, 1)
	for _, l := range []string{
		"// rest of the function remains unchanged", "/* rest of the code remains the same */", "// code omitted for brevity",
		"// remaining updates as before", "// TODO: keep the existing checks", "// Move the player here", "// Remaining lives", "// the rest",
	} {
		e := pageEdit{Find: update, Replace: "    function update(dt) {\n      player.x += player.vx * dt * 1.5;\n      " + l + "\n    }"}
		if r := editPage(game, []pageEdit{e}); r.Applied != 0 || r.Page != game || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "leave some out (`"+l+"`)") {
			t.Errorf("%s, in place of lines it left out: should have been refused: %d applied, %q", l, r.Applied, r.Misses)
		}
	}
	// "rest" in a thing's own name says nothing of lines, unless the comment says they stay all the same.
	for _, l := range []string{
		"/* the rest sphere is only a safety net; the first frame measures it for real */", "// Their rest positions", "// Rest length of a spring",
	} {
		e := pageEdit{Find: update, Replace: "    function update(dt) {\n      " + l + "\n    }"}
		if r := editPage(game, []pageEdit{e}); len(r.Misses) > 0 || r.Applied != 1 {
			t.Errorf("%s: a thing's name should go in: %q", l, r.Misses)
		}
	}
	for _, l := range []string{"// the rest sphere stays the same", "// the rest positions as before", "// rest pose and the rest"} {
		e := pageEdit{Find: update, Replace: "    function update(dt) {\n      " + l + "\n    }"}
		if r := editPage(game, []pageEdit{e}); r.Applied != 0 || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "leave some out (`"+l+"`)") {
			t.Errorf("%s: should have been refused: %d applied, %q", l, r.Applied, r.Misses)
		}
	}
	// A comment there that speaks of nothing still there goes in: the lines went on purpose.
	if r := editPage(game, []pageEdit{{Find: update, Replace: "    function update(dt) {\n      // The player can't move while paused\n    }"}}); len(r.Misses) > 0 || r.Applied != 1 {
		t.Errorf("a comment where lines were taken out: %q", r.Misses)
	}
	// Nor does the case a comment is about; what it says after that counts.
	for l, in := range map[string]bool{
		"/* fallback: if anything still refuses to merge, hand back the biggest piece */": true, "// When one is still open, close it": true, "// Nothing to do unless the old one is gone": true,
		"// If paused, keep the existing checks": false, "// when done, the rest as before": false, "// the rest (if any)": false, "// if paused: rest unchanged": false,
	} {
		e := pageEdit{Find: update, Replace: "    function update(dt) {\n      " + l + "\n    }"}
		if r := editPage(game, []pageEdit{e}); (r.Applied == 1) != in {
			t.Errorf("%s: %d applied, %q", l, r.Applied, r.Misses)
		}
	}
	// An edit that keeps every line it finds leaves none out, whatever its comment says.
	card := "    <div class=\"card\">\n      <h3>Two-year warranty</h3>\n      <p>Repairs on us.</p>\n    </div>"
	for _, e := range []pageEdit{
		{Find: card, Replace: card + "\n    <!-- other cards -->\n    <div class=\"card\">\n      <h3>Trade in</h3>\n    </div>"},
		{Find: card, Replace: "    <!-- existing cards -->\n    <div class=\"card\">\n      <h3>Trade in</h3>\n    </div>", After: true},
		{Find: "      ctx.fillStyle = COLOURS.hazard;", Replace: "      ctx.fillStyle = COLOURS.hazard;\n      // Keep the existing score\n      ctx.lineWidth = 2;"},
	} {
		if r := editPage(editTestPage, []pageEdit{e}); len(r.Misses) > 0 || r.Applied != 1 || !strings.Contains(r.Page, card) {
			t.Errorf("an edit that drops nothing: %q", r.Misses)
		}
	}
	// A line of dots is no comment: it would show on the page, or break its script.
	refused("dots, dropping nothing", pageEdit{Find: card, Replace: card + "\n    ...\n    <div class=\"card\">\n      <h3>Trade in</h3>\n    </div>"}, "...")
	refused("dotted words, dropping nothing", pageEdit{Find: card, Replace: card + "\n    ... rest of the cards ...\n    <div class=\"card\">\n      <h3>Trade in</h3>\n    </div>"}, "... rest of the cards ...")
	// Code isn't read as a comment: a CSS rule whose name starts like one, or a spread.
	css := "    .card { padding: 12px; }"
	if r := editPage(editTestPage, []pageEdit{{Find: css, Replace: "    #existing-cards { display: none; }"}}); len(r.Misses) > 0 || r.Applied != 1 {
		t.Errorf("a CSS rule: %q", r.Misses)
	}
	spread := "      const opts = {\n        ...defaults,\n        ...rest,\n        ...others\n      };\n      ctx.fillStyle = COLORS.hazard;"
	if r := editPage(editTestPage, []pageEdit{{Find: "      ctx.fillStyle = COLOURS.hazard;", Replace: spread}}); len(r.Misses) > 0 || !strings.Contains(r.Page, spread) {
		t.Errorf("a spread: %q", r.Misses)
	}
}

// Lines left out at one place of an edit are left out, however many new lines it puts in at
// another: four lines of a gradient at the top of draw() let a comment stand for the two calls at
// its end, and the page drew neither the ship nor the stars, with nothing said (Dec 4). So is a
// comment saying lines it took out stay, where other lines took their place, and words in brackets
// or code with such a comment after it. A comment that explains the line beside it goes in.
func TestLinesLeftOutAtOnePlaceOfAnEdit(t *testing.T) {
	draw := "function draw() {\n  ctx.fillStyle = \"red\";\n  ctx.fillRect(0, 0, 10, 10);\n  drawShip();\n  drawStars();\n}"
	game := strings.Replace(editTestPage, "    function draw(ctx) {\n      ctx.fillStyle = COLOURS.hazard;\n    }", draw+
		"\nfunction drawShip() { ctx.fillRect(5, 5, 2, 2); }\nfunction drawStars() { ctx.fillRect(1, 1, 1, 1); }", 1)
	gradient := "function draw() {\n  const g = ctx.createLinearGradient(0, 0, 0, 10);\n  g.addColorStop(0, \"#001\");\n  g.addColorStop(1, \"#113\");\n  ctx.fillStyle = g;\n  ctx.fillRect(0, 0, 10, 10);\n  %s\n}"
	alpha := "function draw() {\n  ctx.fillStyle = \"blue\";\n  ctx.globalAlpha = 0.5;\n  ctx.fillRect(0, 0, 20, 20);\n  ctx.globalAlpha = 1;\n  %s\n}"
	short := "function draw() {\n  ctx.fillStyle = \"blue\";\n  %s\n}"
	swapped := "function draw() {\n  ctx.fillStyle = \"red\";\n  ctx.fillRect(0, 0, 10, 10);\n  ctx.save();\n  %s\n  ctx.restore();\n}"
	refused := func(name, page string, e pageEdit, line string) {
		t.Helper()
		if r := editPage(page, []pageEdit{e}); r.Applied != 0 || r.Page != page || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "leave some out (`"+line+"`)") {
			t.Errorf("%s: should have been refused: %d applied, %q", name, r.Applied, r.Misses)
		}
	}
	for _, l := range []string{
		"// then draw the ship and stars as before", "// Rest of the function is the same as before", "// Everything below stays the same",
		"// the remaining drawing is unchanged", "// ship and stars drawn as before", "// unchanged from the original",
		"// draw everything else", "// unchanged: drawShip, drawStars", "// TODO: existing code",
	} {
		refused("after a gradient: "+l, game, pageEdit{Find: draw, Replace: fmt.Sprintf(gradient, l)}, l)
	}
	for _, l := range []string{
		"// do the rest as before", "// call drawShip() and drawStars() as before", "// continue with the existing draw calls",
		"// keep the existing drawShip() and drawStars() calls", "// ship & stars unchanged", "// draw the ship and the stars (unchanged)",
	} {
		refused("after lines changed and added: "+l, game, pageEdit{Find: draw, Replace: fmt.Sprintf(alpha, l)}, l)
	}
	// Words in brackets aren't code, and code commented out can say it's still there.
	for _, l := range []string{"// <existing code>", "// {existing code}", "// drawShip(); drawStars(); // unchanged"} {
		refused("in place of lines: "+l, game, pageEdit{Find: draw, Replace: fmt.Sprintf(short, l)}, l)
		refused("after lines changed and added: "+l, game, pageEdit{Find: draw, Replace: fmt.Sprintf(alpha, l)}, l)
	}
	// Lines it took out, other lines in their place, and a comment saying they stay.
	refused("calls swapped for others", game, pageEdit{Find: draw, Replace: fmt.Sprintf(swapped, "// ship and stars drawn as before")}, "// ship and stars drawn as before")
	rail := "  <div class=\"rail\">\n    <div class=\"card\">\n      <h3>Free engraving</h3>\n      <p>Your initials, laser-cut.</p>\n    </div>\n    <div class=\"card\">\n      <h3>Two-year warranty</h3>\n      <p>Repairs on us.</p>\n    </div>\n  </div>"
	for _, l := range []string{"<!-- engraving and warranty cards as before -->", "<!-- Free engraving / Two-year warranty unchanged -->",
		"<!-- Free engraving and Two-year warranty cards stay here -->"} {
		refused("new cards in place of the two: "+l, editTestPage, pageEdit{Find: rail, Replace: "  <div class=\"rail\">\n    " + l +
			"\n    <div class=\"card\">\n      <h3>Trade in</h3>\n      <p>Old for new.</p>\n    </div>\n    <div class=\"card\">\n      <h3>Gift wrap</h3>\n      <p>For free.</p>\n    </div>\n  </div>"}, l)
	}
	// A comment that explains the line beside it, which it changes, goes in; so does one beside a
	// heading changed in place. One with the first version's words ("existing code") doesn't (above).
	for _, l := range []string{
		"// Original code used COLOURS, which isn't defined", "// The original code had a typo here", "// Previous code drew the ship twice",
		"// Other functions still read COLORS", "// Old code referenced COLOURS", "// Other code paths use COLORS too",
		"// More lines may need this later", "// Same function, faster now", "// Remaining code relies on COLORS",
	} {
		if r := editPage(editTestPage, []pageEdit{{Find: "      ctx.fillStyle = COLOURS.hazard;", Replace: "      " + l + "\n      ctx.fillStyle = COLORS.hazard;"}}); len(r.Misses) > 0 || !strings.Contains(r.Page, l) {
			t.Errorf("%s, beside the line it fixes: %q", l, r.Misses)
		}
	}
	refused("existing code for what calls swapped for others did", game, pageEdit{Find: draw, Replace: fmt.Sprintf(swapped, "// existing calls for the ship and stars")},
		"// existing calls for the ship and stars")
	// New lines of the same kind in place of the ones it drops read like lines changed in place: the
	// ground's fillStyle and fillRect for the ship's. A comment saying the ship is still there stands
	// for the ship's lines all the same, and so does one saying what lines are for, whatever names it
	// gives, or after code it comments out (Dec 4).
	scene := "function drawScene() {\n  ctx.fillStyle = \"#000\";\n  ctx.fillRect(0, 0, 400, 300);\n  ctx.fillStyle = \"#fff\";\n  ctx.fillRect(ship.x, ship.y, 10, 10);\n}"
	sceneGame := strings.Replace(game, draw, scene, 1)
	ground := "function drawScene() {\n  ctx.fillStyle = \"#000\";\n  ctx.fillRect(0, 0, 400, 300);\n  ctx.fillStyle = \"#3a3\";\n  ctx.fillRect(0, 280, 400, 20);\n  %s\n}"
	for _, l := range []string{
		"// existing code for drawing the ship", "// Everything below stays the same", "// original code for the ship",
		"// the ship is drawn as before", "// ship unchanged",
	} {
		refused("ground lines in place of the ship's: "+l, sceneGame, pageEdit{Find: scene, Replace: fmt.Sprintf(ground, l)}, l)
	}
	move := "function update() {\n  x += vx;\n  y += vy;\n  paint();\n}"
	moveGame := strings.Replace(game, draw, move, 1)
	for _, l := range []string{"// existing logic for movement", "// previous logic to update positions", "// other code to move things"} {
		refused("wrapping in place of moving: "+l, moveGame, pageEdit{Find: move, Replace: "function update() {\n  " + l + "\n  if (x > 400) x = 0;\n  if (y > 300) y = 0;\n  paint();\n}"}, l)
	}
	refused("calls commented out, saying what they're for", game, pageEdit{Find: draw, Replace: fmt.Sprintf(short, "// drawShip(); drawStars(); // existing calls for the ship and stars")},
		"// drawShip(); drawStars(); // existing calls for the ship and stars")
	// A comment saying the lines it left out stay costs a whole page, also when it says something else
	// was taken out or replaced: "kept as they are; drawBorder() removed" stood for the two calls.
	border := "function draw() {\n  ctx.fillStyle = \"#111\";\n  drawBorder();\n  drawShip();\n  drawStars();\n}"
	borderGame := strings.Replace(game, draw, border, 1)
	for _, l := range []string{
		"// drawShip() and drawStars() kept as they are; drawBorder() removed", "// ship and stars still drawn, border dropped",
		"// glow instead of the border; ship and stars kept", "// keep drawing the ship and stars; the border was removed",
	} {
		refused("a glow for the border: "+l, borderGame, pageEdit{Find: border, Replace: "function draw() {\n  ctx.fillStyle = \"#111\";\n  ctx.shadowBlur = 8;\n  " + l + "\n}"}, l)
	}
	// CSS rules for ids dropped behind a comment, on a line of its own or after the rule it keeps.
	styles := "    #score { color: #fff; }\n    #lives { color: #f55; }\n    #timer { color: #fc3; }"
	styled := strings.Replace(editTestPage, "    .card { padding: 12px; }", "    .card { padding: 12px; }\n"+styles, 1)
	for _, l := range []string{"/* lives and timer unchanged */", "/* Everything below stays the same */"} {
		refused("id rules left out: "+l, styled, pageEdit{Find: styles, Replace: "    #score { color: #fff; font-size: 20px; }\n    " + l}, l)
	}
	for _, l := range []string{"#score { color: #fff; font-size: 20px; } /* rest unchanged */", "#score { color: #fff; font-size: 20px; } /* other rules unchanged */"} {
		refused("id rules left out after the one kept: "+l, styled, pageEdit{Find: styles, Replace: "    " + l}, l)
	}
	for _, e := range []pageEdit{
		{Find: "    #score { color: #fff; }", Replace: "    #score { color: #fff; font-size: 20px; }"},
		{Find: "    #score { color: #fff; }", Replace: "    * { box-sizing: border-box; }\n    #score { color: #fff; }"},
	} {
		if r := editPage(styled, []pageEdit{e}); len(r.Misses) > 0 || r.Applied != 1 {
			t.Errorf("a rule changed or added: %q", r.Misses)
		}
	}
	for _, l := range []string{"<!-- More cards coming soon -->", "<!-- Same card, new heading -->"} {
		if r := editPage(editTestPage, []pageEdit{{Find: "      <h3>Free engraving</h3>", Replace: "      " + l + "\n      <h3>Free engraving, now in gold</h3>"}}); len(r.Misses) > 0 || !strings.Contains(r.Page, l) {
			t.Errorf("%s, beside the heading it changes: %q", l, r.Misses)
		}
	}
	// Where new lines of code took the place of the lines it drops, a comment the guard's first
	// version read as standing for lines still does, whatever else it says: here the two calls were
	// lost with nothing said (Dec 4). Where no line it drops comes back changed in place, so do more
	// words, which the first version let through. A comment beside a line drawn another way costs a
	// whole page, as it did at first.
	outline := "function draw() {\n  ctx.fillStyle = \"red\";\n  ctx.fillRect(0, 0, 10, 10);\n  ctx.strokeStyle = \"#fff\";\n  ctx.strokeRect(0, 0, 10, 10);\n  %s\n}"
	changed := "function draw() {\n  ctx.fillStyle = \"navy\";\n  ctx.fillRect(0, 0, 10, 10);\n  ctx.strokeStyle = \"#fff\";\n  ctx.lineWidth = 2;\n  ctx.strokeRect(0, 0, 10, 10);\n  %s\n}"
	first := "function draw() {\n  %s\n  ctx.fillStyle = \"red\";\n  ctx.fillRect(0, 0, 10, 10);\n  ctx.strokeStyle = \"#fff\";\n  ctx.strokeRect(0, 0, 10, 10);\n}"
	for _, l := range []string{
		"// Everything below stays the same", "// Rest of the function is the same as before", "// the remaining drawing is unchanged",
		"// unchanged from the original", "// do the rest as before", "// TODO: existing code", "// draw everything else",
		"// keep the rest", "// and the rest", "// draw the rest", "// Nothing below this line changes",
		// and ones the first version let through too
		"// same", "// identical", "// existing", "// ditto", "// as is", "// (same as original)", "// as in the original",
		"// identical to before", "// everything after this is the same", "// Keep everything below as-is", "// no other changes needed",
		"// (no other changes)", "// existing ship and star drawing", "// call the existing draw helpers", "// draw the ship, the stars, etc.",
	} {
		for _, shape := range []string{outline, changed, first} {
			refused("new lines where the calls were: "+l, game, pageEdit{Find: draw, Replace: fmt.Sprintf(shape, l)}, l)
		}
	}
	calls := "<script>\nfunction draw() {\n  drawShip(ctx);\n  drawStars(ctx);\n}\n</script>"
	for _, l := range []string{"// Everything below stays the same", "// ship and stars unchanged"} {
		e := pageEdit{Find: "  drawShip(ctx);\n  drawStars(ctx);", Replace: "  drawBorder(ctx);\n  drawGrid(ctx);\n  " + l}
		if r := editPage(calls, []pageEdit{e}); r.Applied != 0 || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "leave some out (`"+l+"`)") {
			t.Errorf("calls like the ones they replace, then %s: should have been refused: %q", l, r.Misses)
		}
	}
	triangle := "  ctx.beginPath();\n  ctx.moveTo(5, 0);\n  ctx.lineTo(10, 10);\n  ctx.lineTo(0, 10);\n  ctx.fill();"
	refused("a comment beside a line drawn another way", game, pageEdit{Find: "  ctx.fillRect(0, 0, 10, 10);", Replace: "  // A triangle instead of a square, the same size as before\n" + triangle},
		"// A triangle instead of a square, the same size as before")
	// End to end: Change it answered with the gradient's edit asks for the whole page, and says why.
	c := newEditChat(t)
	c.o.answer("Here it is.\n\n```html\n" + game + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	whole := strings.Replace(game, draw, fmt.Sprintf(gradient, "drawShip();\n  drawStars();"), 1)
	c.o.answer("Gradient background.\n\n<<<<<<< FIND\n"+draw+"\n=======\n"+fmt.Sprintf(gradient, "// then draw the ship and stars as before")+"\n>>>>>>> END",
		"Here it is.\n\n```html\n"+whole+"\n```")
	before := c.o.count()
	_, reply := c.ask(chatReq{Message: "make the background a gradient", Edits: true})
	if p, _ := pageInReply(reply.Content); p != whole || c.o.count() != before+2 || reply.Edits != "" || !strings.Contains(reply.Note, "leave some out (`// then draw the ship and stars as before`)") {
		t.Fatalf("%d requests, edits %q, %q\n%s", c.o.count()-before, reply.Edits, reply.Note, reply.Content)
	}
}

// The rest of a page line goes on after a piece's new text: a comment at its end would comment it
// out, so the edit is refused (Dec 4). Without one, or with one that's closed, it goes in.
// A page that gives something its name twice breaks ("Identifier 'mask' has already been
// declared"). Taking the second copy out is the repair, whatever the comment beside it says.
func TestASecondCopyTakenOutLeavesNothingOut(t *testing.T) {
	draw := "    function draw(ctx) {\n      ctx.fillStyle = COLOURS.hazard;\n    }"
	mask := "    const mask = document.createElement('canvas');\n    mask.width = 32;\n    mask.getContext('2d').fillRect(0, 0, 32, 32);\n"
	twice := mask + "    // The mask\n" + mask
	page := strings.Replace(editTestPage, draw, twice+draw, 1)
	once := "    // The mask (made here once)\n" + mask
	r := editPage(page, []pageEdit{{Find: strings.TrimSuffix(twice, "\n"), Replace: strings.TrimSuffix(once, "\n")}})
	if len(r.Misses) > 0 || r.Applied != 1 || strings.Count(r.Page, "const mask") != 1 || !strings.Contains(r.Page, once+draw) {
		t.Errorf("a second copy taken out: %d applied, %q", r.Applied, r.Misses)
	}
	for _, c := range []struct{ name, find, repl string }{
		// One of the lines taken out stands nowhere else.
		{"a copy with a line of its own", "    mask.id = 'face';\n" + twice, once},
		// Nothing gets its name twice: a call that stands there twice may be meant.
		{"a call made twice", "    drawStar(ctx);\n    drawStar(ctx);\n", "    drawStar(ctx);\n    // the star here\n"},
	} {
		page := strings.Replace(editTestPage, draw, c.find+draw, 1)
		if r := editPage(page, []pageEdit{{Find: strings.TrimSuffix(c.find, "\n"), Replace: strings.TrimSuffix(c.repl, "\n")}}); r.Applied != 0 || r.Page != page || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "leave some out") {
			t.Errorf("%s: should have been refused: %d applied, %q", c.name, r.Applied, r.Misses)
		}
	}
}

// An edit that takes a line out and says where what it did is done now has given its reason, and goes in. FX4's Qwen 4
// took out the second of two step sounds with "(steps handled above)" and lost all six of its edits by it (Dec 26 2026).
func TestALineTakenOutWithItsReasonGoesOut(t *testing.T) {
	draw := "    function draw(ctx) {\n      ctx.fillStyle = COLOURS.hazard;\n    }"
	step := "    if (p.onGround && this.stepT <= 0) { this.stepT = 0.3; play(\"steps\"); }"
	page := strings.Replace(editTestPage, draw, step+"\n"+draw, 1)
	for _, l := range []string{"// (steps handled above)", "// step sounds are played above now", "// steps already above", "// steps: counted once above",
		"/* the footsteps are handled below */"} {
		if r := editPage(page, []pageEdit{{Find: step, Replace: "    " + l}}); len(r.Misses) > 0 || r.Applied != 1 || strings.Contains(r.Page, "this.stepT") || !strings.Contains(r.Page, l) {
			t.Errorf("%s: %d applied, %q", l, r.Applied, r.Misses)
		}
	}
	for _, l := range []string{"// steps as handled above", "// step sounds unchanged, defined above", "// existing steps handled above", "// the rest is done above", "// steps above", "// step code here"} {
		if r := editPage(page, []pageEdit{{Find: step, Replace: "    " + l}}); r.Applied != 0 || r.Page != page || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "leave some out") {
			t.Errorf("%s: should have been refused: %d applied, %q", l, r.Applied, r.Misses)
		}
	}
	// A function's own lines aren't taken out by such words: they may as well stand for it.
	if r := editPage(page, []pageEdit{{Find: draw, Replace: "    // draw() is defined above"}}); r.Applied != 0 || r.Page != page || len(r.Misses) != 1 {
		t.Errorf("a function taken out as defined above: %d applied, %q", r.Applied, r.Misses)
	}
}

func TestACommentEndingAPieceKeepsTheRestOfItsLine(t *testing.T) {
	page := "<script>\nfunction frame() { drawShip(); drawRocks(); drawHUD(); }\n</script>"
	for _, e := range []pageEdit{
		{Find: "drawShip(); drawRocks();", Replace: "drawShip(); drawRocks();\ndrawMoon(); // the moon, too"},
		{Find: "drawShip(); drawRocks();", Replace: "drawShip(); drawRocks(); drawMoon(); // existing code"},
		{Find: "drawShip(); drawRocks();", Replace: "drawShip(); drawRocks(); /* and the moon"},
		{Find: "drawShip(); drawRocks();", Replace: "drawMoon(); // the moon", After: true},
	} {
		if r := editPage(page, []pageEdit{e}); r.Applied != 0 || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "comment out the rest of its line (`drawHUD(); }`)") {
			t.Errorf("%q: should have been refused: %q\n%s", e.Replace, r.Misses, r.Page)
		}
	}
	for _, e := range []pageEdit{
		{Find: "drawShip(); drawRocks();", Replace: "drawShip(); drawRocks(); drawMoon();"},
		{Find: "drawShip(); drawRocks();", Replace: "drawShip(); drawRocks(); /* moon */ drawMoon();"},
		{Find: "drawShip(); drawRocks();", Replace: "drawShip(); drawRocks(); load(\"https://example.test/moon.png\");"},
		{Find: "drawShip(); drawRocks(); drawHUD(); }", Replace: "drawShip(); drawRocks(); drawHUD(); } // all of it"},
	} {
		if r := editPage(page, []pageEdit{e}); len(r.Misses) > 0 || r.Applied != 1 || !strings.Contains(r.Page, "drawHUD();") {
			t.Errorf("%q: should have gone in: %q\n%s", e.Replace, r.Misses, r.Page)
		}
	}
}

// A FIND that's a line of its own in one place and part of a longer line in another matches
// twice: it's refused, also line by line, and not put in at the line of its own.
func TestAFindThatIsAlsoPartOfALine(t *testing.T) {
	game := "<!doctype html>\n<html>\n<body>\n<h1>Stars</h1>\n<canvas id=\"c\"></canvas>\n<script>\n" +
		"  function drawShip(x, y) {\n    ctx.fillStyle = \"#ffffff\";\n    ctx.fillRect(x, y, 10, 10);\n  }\n" +
		"  function drawStar(x, y) { ctx.fillStyle = \"#ffffff\"; ctx.fillRect(x, y, 2, 2); }\n</script>\n</body>\n</html>"
	footer := strings.Replace(editTestPage, "  <h1>Catch the stars</h1>", "  <h1>Catch the stars</h1>\n  <footer>\n    <a href=\"#shop\">Shop</a>\n  </footer>", 1)
	lives := "<!doctype html>\n<html>\n<body>\n<h1>Stars</h1>\n<canvas id=\"c\"></canvas>\n<script>\n" +
		"  function reset() {\n    lives = 3;\n    speed = 2;\n  }\n" +
		"  function die() { if (lives <= 0) { lives = 3; } }\n</script>\n</body>\n</html>"
	for _, c := range []struct {
		name, page string
		e          pageEdit
		lines      string
	}{
		{"a statement, also in a one-line function", game, pageEdit{Find: `ctx.fillStyle = "#ffffff";`, Replace: `ctx.fillStyle = "#ffd400";`}, "lines 8, 11"},
		{"with its indent", game, pageEdit{Find: `    ctx.fillStyle = "#ffffff";`, Replace: `    ctx.fillStyle = "#ffd400";`}, "lines 8, 11"},
		{"a link, also in the nav's line", footer, pageEdit{Find: `<a href="#shop">Shop</a>`, Replace: `<a href="#shop">Store</a>`}, "lines 12, 25"},
		{"line by line", game, pageEdit{Find: "<h1>Stars</h1>\nctx.fillStyle = \"#ffffff\";", Replace: "<h1>Yellow stars</h1>\nctx.fillStyle = \"#ffd400\";"}, ""},
		// Shorter than a piece found on its own (12 characters), it's still part of the other line.
		{"a short statement, also in a one-line function", lives, pageEdit{Find: "lives = 3;", Replace: "lives = 5;"}, "lines 8, 11"},
		{"a short statement with its indent", lives, pageEdit{Find: "    lives = 3;", Replace: "    lives = 5;"}, "lines 8, 11"},
		{"a short statement, line by line", lives, pageEdit{Find: "<h1>Stars</h1>\nlives = 3;", Replace: "<h1>Lives</h1>\nlives = 5;"}, ""},
		// Spaced differently, it's still both (Dec 4).
		{"a short statement with two spaces", lives, pageEdit{Find: "lives  =  3;", Replace: "lives = 5;"}, "lines 8, 11"},
		{"a short statement with no spaces", lives, pageEdit{Find: "lives=3;", Replace: "lives=5;"}, "lines 8, 11"},
		{"a short statement with tabs", lives, pageEdit{Find: "\tlives =\t3;", Replace: "\tlives = 5;"}, "lines 8, 11"},
		{"after a short statement spaced differently", lives, pageEdit{Find: "lives  =  3;", Replace: "speed = 1;", After: true}, "lines 8, 11"},
		{"a statement spaced differently", game, pageEdit{Find: `ctx.fillStyle  =  "#ffffff";`, Replace: `ctx.fillStyle = "#ffd400";`}, "lines 8, 11"},
		{"spaced differently, line by line", lives, pageEdit{Find: "<h1>Stars</h1>\nlives  =  3;", Replace: "<h1>Lives</h1>\nlives = 5;"}, ""},
	} {
		r := editPage(c.page, []pageEdit{c.e})
		if r.Page != c.page || r.Applied != 0 || len(r.Misses) != 1 || c.lines != "" && !strings.Contains(r.Misses[0], "in 2 places ("+c.lines+")") {
			t.Errorf("%s: should have been refused: %d applied, %q", c.name, r.Applied, r.Misses)
		}
	}
	// Part of two longer lines is two places, even with a line of its own spaced differently.
	spaced := strings.Replace(footer, "    <a href=\"#shop\">Shop</a>", "    <a href=\"#shop\" >Shop</a>\n    <p><a href=\"#shop\">Shop</a> or <a href=\"#help\">Help</a></p>", 1)
	if r := editPage(spaced, []pageEdit{{Find: `<a href="#shop">Shop</a>`, Replace: `<a href="#shop">Store</a>`}}); r.Applied != 0 || len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "is on the page 2 times") {
		t.Errorf("part of two lines, and spaced differently: %d applied, %q", r.Applied, r.Misses)
	}
	// Once on the page, whole or in part, it goes in as before.
	alone := strings.Replace(game, "{ ctx.fillStyle = \"#ffffff\"; ctx.fillRect", "{ ctx.fillStyle = \"#fff\"; ctx.fillRect", 1)
	if r := editPage(alone, []pageEdit{{Find: `ctx.fillStyle = "#ffffff";`, Replace: `ctx.fillStyle = "#ffd400";`}}); len(r.Misses) > 0 || !strings.Contains(r.Page, "    ctx.fillStyle = \"#ffd400\";\n") {
		t.Errorf("a line once on the page: %q", r.Misses)
	}
	if r := editPage(alone, []pageEdit{{Find: "<h1>Stars</h1>\nctx.fillStyle = \"#ffffff\";", Replace: "<h1>Yellow stars</h1>\nctx.fillStyle = \"#ffd400\";"}}); len(r.Misses) > 0 || r.Eased != 1 || !strings.Contains(r.Page, "    ctx.fillStyle = \"#ffd400\";\n") {
		t.Errorf("line by line, once on the page: %q", r.Misses)
	}
	if r := editPage(lives, []pageEdit{{Find: "speed = 2;", Replace: "speed = 4;"}}); len(r.Misses) > 0 || !strings.Contains(r.Page, "    speed = 4;\n") {
		t.Errorf("a short line once on the page: %q", r.Misses)
	}
}

// The note names text whose words left the page, not text a change only added to, bolded or
// linked, and never a piece of code in an attribute.
func TestTheWordsAnEditTookOff(t *testing.T) {
	more := strings.Replace(editTestPage, "  <h1>Catch the stars</h1>", "  <h1>Catch the stars</h1>\n  <p>Only $5 today</p>\n"+
		"  <button onclick=\"cards.forEach(c => c.flip())\">Flip all</button>\n  <p>Tom &amp; Jerry</p>", 1)
	one := func(find, repl string) []pageEdit { return []pageEdit{{Find: find, Replace: repl}} }
	for _, c := range []struct {
		name  string
		edits []pageEdit
		gone  []string
	}{
		{"a word added to the headline", one("  <h1>Catch the stars</h1>", "  <h1>Catch the stars tonight</h1>"), nil},
		{"a sentence added to a card", one("      <p>Repairs on us.</p>", "      <p>Repairs on us. Parts too.</p>"), nil},
		{"a word made bold", one("      <p>Your initials, laser-cut.</p>", "      <p>Your initials, <b>laser-cut</b>.</p>"), nil},
		{"a price made bold", one("  <p>Only $5 today</p>", "  <p>Only <b>$5</b> today</p>"), nil},
		{"a word linked", one("  <p>Only $5 today</p>", "  <p>Only $5 <a href=\"#buy\">today</a></p>"), nil},
		{"a typo fixed", one("      <p>Your initials, laser-cut.</p>", "      <p>Your initials, laser cut.</p>"), nil},
		{"the case of a headline", one("  <h1>Catch the stars</h1>", "  <h1>CATCH THE STARS</h1>"), nil},
		{"an entity written plainly", one("  <p>Tom &amp; Jerry</p>", "  <p>Tom & Jerry</p>"), nil},
		{"a fix to a handler with > in it", one(`  <button onclick="cards.forEach(c => c.flip())">Flip all</button>`, `  <button onclick="cards.forEach(c => c.flip(true))">Flip all</button>`), nil},
		{"a comment and a style", append(one("  <h1>Catch the stars</h1>", "  <!-- the stars -->\n  <h1>Catch the stars</h1>"), one(".card { padding: 12px; }", ".card { padding: 16px; }")...), nil},
		{"the card it found, dropped for a new one", one("    <div class=\"card\">\n      <h3>Free engraving</h3>\n      <p>Your initials, laser-cut.</p>\n    </div>",
			"    <div class=\"card\">\n      <h3>Trade in</h3>\n      <p>Get credit.</p>\n    </div>"), []string{"Free engraving", "Your initials, laser-cut."}},
		{"a headline reworded", one("  <h1>Catch the stars</h1>", "  <h1>Catch them all</h1>"), []string{"Catch the stars"}},
		{"a button dropped", one(`  <button onclick="cards.forEach(c => c.flip())">Flip all</button>`, ""), []string{"Flip all"}},
	} {
		r := editPage(more, c.edits)
		if len(r.Misses) > 0 || r.Applied == 0 || !slices.Equal(r.Removed, c.gone) {
			t.Errorf("%s: %v, took off %q, want %q", c.name, r.Misses, r.Removed, c.gone)
		}
	}
	// A tag with a stray quote in it is still a tag: the note names its words, not its markup.
	typo := strings.NewReplacer(`<a href="#shop">Shop</a>`, `<a href="#shop" target="_blank"">Shop</a>`,
		"  <h1>Catch the stars</h1>", "  <h1 title='Don't stop'>Catch the stars</h1>").Replace(editTestPage)
	nav := `  <nav class="bar"><a href="#">Home</a> <a href="#shop" target="_blank"">Shop</a> <a href="#help">Help</a> <span class="ribbon">Free returns for 30 days</span></nav>`
	for _, c := range []struct {
		e    pageEdit
		gone []string
	}{
		{pageEdit{Find: nav, Replace: strings.Replace(nav, ` <a href="#shop" target="_blank"">Shop</a>`, "", 1)}, []string{"Shop"}},
		{pageEdit{Find: "  <h1 title='Don't stop'>Catch the stars</h1>", Replace: ""}, []string{"Catch the stars"}},
	} {
		if r := editPage(typo, []pageEdit{c.e}); len(r.Misses) > 0 || !slices.Equal(r.Removed, c.gone) {
			t.Errorf("a tag with a stray quote: %v, took off %q, want %q", r.Misses, r.Removed, c.gone)
		}
	}
}

// A fence indented four spaces or more is a line of text to the chat's readers, as it is to md() in
// app.js: inside a page (a code sample in a <pre>) it doesn't end the page's block, and round a page
// it doesn't make one. pageBlock ended the page there, so Change it edited a page cut short, which
// the chat showed whole, and the reply lost the page's end; and a page indented as code, which the
// chat shows as words, was the page a change went into (Dec 4).
func TestAFenceIndentedAsCodeIsText(t *testing.T) {
	docs := "<!doctype html>\n<html><head><title>Docs</title></head>\n<body>\n  <h1>Install</h1>\n  <main>\n    <pre><code>\n    ```bash\n    npm install star-dodger\n    ```\n    </code></pre>\n    <h2>Play</h2>\n    <p>Use the arrow keys.</p>\n  </main>\n</body>\n</html>"
	reply := "Here are the docs.\n\n```html\n" + docs + "\n```"
	if p, ok := pageInReply(reply); !ok || p != docs || fenceInPage(reply, p) {
		t.Fatalf("the page with a fence indented inside it: %v, whole %v", ok, p == docs)
	}
	small := "<!doctype html>\n<html><body><h1>Small</h1></body></html>"
	big := "    <!doctype html>\n    <html><body><h1>Big</h1><p>" + strings.Repeat("x", 200) + "</p></body></html>"
	if p, _ := pageInReply("Here.\n\n```html\n" + small + "\n```\n\nOr this one:\n\n    ```html\n" + big + "\n    ```"); p != small {
		t.Fatalf("the page indented as code was taken: %q", p)
	}
	// Three spaces or fewer are a fence, as before: a line of backticks inside a page ends its block.
	cut := strings.Replace(docs, "    ```bash\n    npm install star-dodger\n    ```", "   ```bash\n   npm install star-dodger\n   ```", 1)
	if p, _ := pageInReply("```html\n" + cut + "\n```"); strings.Contains(p, "<h2>Play") || !fenceInPage("```html\n"+cut+"\n```", p) {
		t.Fatalf("a fence indented three spaces didn't end the block: %q", p)
	}
	// So the spaces before a fence are those md() takes: after U+0085, a space to Go only, it's text,
	// and the page goes on; after U+FEFF, one to JavaScript only, it ends the page, as the chat shows
	// it. The server ended the page at the first and the chat at the second (Dec 4).
	for _, sp := range []string{"\u0085", "\ufeff", "\u00a0\u00a0\u00a0\u00a0", "\u3000"} {
		odd := strings.Replace(docs, "    ```bash\n    npm install star-dodger\n    ```", sp+"```bash\nnpm install star-dodger\n"+sp+"```", 1)
		reply := "Here are the docs.\n\n```html\n" + odd + "\n```"
		p, _ := pageInReply(reply)
		var shown []string
		blocks, _ := mdRead(reply)
		for _, b := range blocks {
			if b.closed && mdPageLangRe.MatchString(b.lang) && mdPageRe.MatchString(b.code) {
				shown = append(shown, b.code)
			}
		}
		if len(shown) != 1 || p != shown[0] || strings.Contains(p, "<h2>Play") != (sp == "\u0085" || sp == "\u00a0\u00a0\u00a0\u00a0") {
			t.Errorf("a fence after %+q: the page %q, shown %q", sp, p, shown)
		}
	}

	// End to end: a change near the page's top keeps the page's end, also after U+0085.
	for _, docs := range []string{docs, strings.Replace(docs, "    ```bash\n    npm install star-dodger\n    ```", "\u0085```bash\nnpm install star-dodger\n\u0085```", 1)} {
		c := newEditChat(t)
		c.o.answer("Here are the docs.\n\n```html\n" + docs + "\n```")
		c.ask(chatReq{Message: "make a docs page for star dodger"})
		c.o.answer("<<<<<<< FIND\n  <h1>Install</h1>\n=======\n  <h1>Install it</h1>\n>>>>>>> END")
		_, edited := c.ask(chatReq{Message: "Change the heading to Install it", Edits: true})
		if p, _ := pageInReply(edited.Content); p != strings.Replace(docs, "<h1>Install</h1>", "<h1>Install it</h1>", 1) {
			t.Fatalf("the edited page lost its end:\n%s", edited.Content)
		}
	}
}

// A code block of edits isn't a page, even with <body> in what it finds.
func TestEditsAreNoPage(t *testing.T) {
	for _, reply := range []string{
		"```html\n<<<<<<< FIND\n<body>\n=======\n<body class=\"dark\">\n>>>>>>> END\n```",
		"<<<<<<< FIND\n<!doctype html>\n<html>\n=======\n<!doctype html>\n<html lang=\"en\">\n</html>\n>>>>>>> END",
	} {
		if p, ok := pageInReply(reply); ok {
			t.Errorf("%q was taken for a page: %q", reply, p)
		}
	}
}

func TestEditedReplyShowsTheWholePage(t *testing.T) {
	reply := "Typo: `COLOURS` → `COLORS`.\n\n```text\n<<<<<<< FIND\na\n=======\nb\n>>>>>>> END\n\n<<<<<<< FIND\nc\n=======\nd\n>>>>>>> END\n```\n\nIt runs now."
	got := editedReply(reply, editTestPage, "")
	if got != "Typo: `COLOURS` → `COLORS`.\n\n```html\n"+editTestPage+"\n```\n\nIt runs now." {
		t.Fatalf("%q", got)
	}
	if p, ok := pageInReply(got); !ok || p != editTestPage || fenceInPage(got, p) {
		t.Fatalf("the page in it: %v", ok)
	}
	// A page with a line of backticks in it gets a fence it can't close, and its file's label.
	fenced := strings.Replace(editTestPage, "</body>", "<pre>\n```\nnpm start\n```\n</pre>\n</body>", 1)
	got = editedReply("<<<<<<< FIND\na\n=======\nb\n>>>>>>> END", fenced, "**game.html**")
	if !strings.HasPrefix(got, "**game.html**\n\n````html\n") {
		t.Fatalf("%q", got[:40])
	}
	if p, ok := pageInReply(got); !ok || p != fenced {
		t.Fatalf("the page with backticks in it: %v", ok)
	}
	if l := pageLabel("Here:\n\n**game.html**\n\n```html\n" + editTestPage + "\n```"); l != "**game.html**" {
		t.Fatalf("label %q", l)
	}
	if l := pageLabel("Here is the updated game.html\n\n```html\n" + editTestPage + "\n```"); l != "" {
		t.Fatalf("a sentence isn't a label: %q", l)
	}
}

// Whatever fences a reply puts round its edits or near them, the reply as kept holds the page its
// edits made, and only that page, in a block every reader of the chat closes where it ends: a
// fence left open swallowed the page, and the next change went into the page from before (the
// review, Dec 3). The readers are pageInReply and newestPage (and holdsPage in app.js, which reads
// as they do), and md and showsPage in app.js, read here by mdRead.
func TestAnEditedReplyHoldsItsPageWhateverItsFences(t *testing.T) {
	typo := "<<<<<<< FIND\n      ctx.fillStyle = COLOURS.hazard;\n=======\n      ctx.fillStyle = COLORS.hazard;\n>>>>>>> END"
	title := "<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END"
	fixed := strings.Replace(editTestPage, "COLOURS.hazard", "COLORS.hazard", 1)
	dragon := "```chimera-assets\n[{\"name\":\"dragon\",\"kind\":\"character\",\"look\":\"a red dragon\"}]\n```"
	// The reply's shapes: words and code blocks before its edits, the fences round them, and after.
	befores := []string{
		"",
		"Fixed the typo.",
		"**game.html**",
		"The bug is in this line:\n\n```js\nctx.fillStyle = COLOURS.hazard;\n```", // a closed block right before
		"The rule:\n\n~~~css\n.card { padding: 12px; }\n~~~",
		"Its notes:\n\n~~~md\n```js\nstart()\n```\n~~~",        // pageBlock takes ``` in a ~~~ block for a block
		"1. The script:\n\n    ```js\n    draw(ctx);\n    ```", // app.js takes a fence indented as code for words
		"The page as it was:\n\n```html\n" + editTestPage + "\n```",
		// spaces before a fence that Go and JavaScript read differently (U+0085 is one to Go only,
		// U+FEFF to JavaScript only), and ones both read as spaces
		"Look:\n\u0085```js\nfoo()\n```", "Look:\n\ufeff```js\nfoo()\n```", "Look:\n```js\nfoo()\n\ufeff```\nbar()\n```",
		"Look:\n```js\nfoo()\n```\ufeff", "Look:\n```js\nfoo()\n```\u0085",
		"Look:\n\u00a0```js\nfoo()\n```", "Look:\n\u3000```js\nfoo()\n```",
		// a carriage return of its own, a line end to md() (Dec 4)
		"Look:\r```js\nfoo()\n```", "Look:\r```js\rfoo()\r```",
	}
	opens := []string{"```", "```html", "```text", "````", "````text", "``` html", "```html:index.html", "~~~", "~~~html", "```diff"}
	insides := [][2]string{{"", ""}, {"// Edit 1: the typo\n", ""}, {"<!-- the typo -->\n", ""}, {"Edit 1:\n", ""}, {"", "\n// that's all"}}
	afters := []string{"", "It runs now.", "```js\nctx.fillStyle = COLORS.hazard;\n```\n\nIt runs now.", "Try it:\n\n```js\nstart()", "~~~\nnpm start"}
	// The edits (\x00), fenced: in one block, with a line before the first or after the last; each in
	// a block of its own (\x01); in a block never closed; in none.
	var edits []string
	for _, open := range opens {
		end := open[:len(open)-len(strings.TrimLeft(open, open[:1]))]
		for _, in := range insides {
			edits = append(edits, open+"\n"+in[0]+"\x00"+in[1]+"\n"+end)
		}
		edits = append(edits, "\x01"+open+"\n\x00\n"+end, open+"\n\x00")
	}
	edits = append(edits, "\x00")
	n := 0
	for _, before := range befores {
		for _, shape := range edits {
			for _, after := range afters {
				for _, two := range []bool{false, true} {
					n++
					body := typo
					if two {
						body = typo + []string{"\n\n", "\n\nAnd the title:\n\n"}[n%2] + title
					}
					fenced := strings.Replace(strings.TrimPrefix(shape, "\x01"), "\x00", body, 1)
					if each, ok := strings.CutPrefix(shape, "\x01"); ok && two {
						fenced = strings.Replace(each, "\x00", typo, 1) + "\n\n" + strings.Replace(each, "\x00", title, 1)
					}
					reply := strings.TrimLeft(before+"\n\n"+fenced+"\n\n"+after, "\n")
					if n%3 == 0 {
						reply = strings.ReplaceAll(reply, "\n", "\r\n")
					}
					checkEditedReply(t, reply, []string{"", "**game.html**"}[n%2])
				}
			}
		}
	}
	if n != 12070 {
		t.Fatalf("%d replies", n)
	}
	// What it keeps: the words and other blocks round the edits, a block never closed closed.
	for _, c := range []struct{ reply, want string }{
		{"The bug is in this line:\n\n```js\nctx.fillStyle = COLOURS.hazard;\n```\n\n" + typo + "\n\nIt runs now.",
			"The bug is in this line:\n\n```js\nctx.fillStyle = COLOURS.hazard;\n```\n\n```html\n" + fixed + "\n```\n\nIt runs now."},
		{"Fixed the typo.\n\n```html\n<!-- the typo -->\n" + typo + "\n```", "Fixed the typo.\n\n```html\n" + fixed + "\n```"},
		{"Fixed the typo.\n\n````text\n" + typo + "\n````\n\nIt runs now.", "Fixed the typo.\n\n```html\n" + fixed + "\n```\n\nIt runs now."},
		{"Fixed the typo.\n\n``` html\n" + typo + "\n```", "Fixed the typo.\n\n```html\n" + fixed + "\n```"},
		{"Fixed the typo.\n\n```html\n" + typo, "Fixed the typo.\n\n```html\n" + fixed + "\n```"},
		{typo + "\n\nTry it:\n\n```js\nstart()", "```html\n" + fixed + "\n```\n\nTry it:\n\n```js\nstart()\n```"},
		{"Its notes:\n\n~~~md\n```js\nstart()\n```\n~~~\n\n" + typo, "Its notes:\n\n```html\n" + fixed + "\n```"},
		// a request for things to be made, between two edits, stays, after the page: it went with them
		{"A dragon.\n\n" + typo + "\n\n" + dragon + "\n\n" + title, "A dragon.\n\n```html\n" + fixed + "\n```\n\n" + dragon},
	} {
		if got := editedReply(c.reply, fixed, ""); got != c.want {
			t.Errorf("%q\nkept as\n%q\nnot\n%q", c.reply, got, c.want)
		}
	}
}

// A whole page for another file, written beside the edits, stays in the reply as kept, with its
// label, before the edits, after them or between them: Preview, Download and Save files offer it.
// It went with the blocks that could be taken for the page, so a nav linked to a file the chat
// never offered to save (Dec 4). The edited page is still the reply's page, for readers that take
// a reply's biggest; a bigger page, or one for the same file, goes as before.
func TestAnotherPageBesideTheEditsStays(t *testing.T) {
	about := "<!doctype html>\n<html><head><title>About</title></head><body><h1>About us</h1><p>We make games.</p></body></html>"
	nav := `  <nav class="bar"><a href="#">Home</a> <a href="#shop">Shop</a> <a href="#help">Help</a> <span class="ribbon">Free returns for 30 days</span></nav>`
	withAbout := strings.Replace(nav, `<a href="#shop">`, `<a href="about.html">About</a> <a href="#shop">`, 1)
	link := "<<<<<<< FIND\n" + nav + "\n=======\n" + withAbout + "\n>>>>>>> END"
	title := "<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END"
	block := "**about.html**\n\n```html\n" + about + "\n```"
	for _, reply := range []string{
		"Added an about page:\n\n" + block + "\n\nAnd linked it from the nav:\n\n" + link,
		"Linked an about page from the nav:\n\n" + link + "\n\nThe new page:\n\n" + block,
		"Linked it:\n\n" + link + "\n\n" + block + "\n\nAnd renamed it:\n\n" + title,
	} {
		edits, bad := parsePageEdits(reply)
		r := editPage(editTestPage, edits)
		if bad != "" || len(r.Misses) > 0 || r.Applied != len(edits) {
			t.Fatalf("the edits: %q %v", bad, r.Misses)
		}
		got := editedReply(reply, r.Page, "**index.html**")
		if p, _ := pageInReply(got); p != r.Page || !strings.Contains(got, block) || pageLabel(got) != "**index.html**" || pageMarkAnyRe.MatchString(got) {
			t.Errorf("kept as:\n%s", got)
		}
		blocks, _ := mdRead(got)
		for _, b := range blocks {
			if !b.closed {
				t.Errorf("app.js reads a block left open: %q", b.code)
			}
		}
		if len(blocks) != 2 {
			t.Errorf("%d code blocks:\n%s", len(blocks), got)
		}
	}
	linked := strings.Replace(editTestPage, nav, withAbout, 1)
	big := strings.Replace(about, "<p>We make games.</p>", "<p>"+strings.Repeat("We make games. ", 200)+"</p>", 1)
	for what, reply := range map[string]string{
		"bigger":        "**about.html**\n\n```html\n" + big + "\n```\n\n" + link,
		"the same file": "**index.html**\n\n```html\n" + about + "\n```\n\n" + link,
		"no label":      "```html\n" + about + "\n```\n\n" + link,
	} {
		if got := editedReply(reply, linked, "**index.html**"); strings.Contains(got, "About us") {
			t.Errorf("%s: kept as:\n%s", what, got)
		}
	}
	// A block of the edits under another file's label isn't a page for that file, though it holds
	// <body> or <html>: it stayed as raw edits, and Save files saved them as game.html (Dec 4).
	dark := "<<<<<<< FIND\n<body>\n=======\n<body class=\"dark\">\n>>>>>>> END"
	lang := "<<<<<<< FIND\n<html lang=\"en\">\n=======\n<html lang=\"fr\">\n>>>>>>> END"
	for _, c := range []struct{ reply, label string }{
		{"**game.html**\n\n```html\n" + dark + "\n```", ""},
		{"Done.\n\n`game.html`\n\n```html\n" + lang + "\n```", "**index.html**"},
		{"Dark now.\n\n**game.html**\n\n```html\n" + dark + "\n```\n\n" + title, ""},
	} {
		edits, _ := parsePageEdits(c.reply)
		r := editPage(editTestPage, edits)
		got := editedReply(c.reply, r.Page, c.label)
		blocks, _ := mdRead(got)
		if p, _ := pageInReply(got); r.Applied != len(edits) || p != r.Page || pageMarkAnyRe.MatchString(got) || editMarksRe.MatchString(got) || len(blocks) != 1 {
			t.Errorf("an edit under another file's label: %d applied, %d code blocks, kept as:\n%s", r.Applied, len(blocks), got)
		}
	}
}

// checkEditedReply checks that a reply whose edits fit the page is kept holding the page they
// made, and only that, as every reader of the chat reads it.
func checkEditedReply(t *testing.T, reply, label string) {
	t.Helper()
	edits, bad := parsePageEdits(reply)
	r := editPage(editTestPage, edits)
	if bad != "" || len(r.Misses) > 0 || r.Applied != len(edits) || !strings.Contains(r.Page, "ctx.fillStyle = COLORS.hazard;") {
		t.Fatalf("the edits of %q: %q %v", reply, bad, r.Misses)
	}
	got := editedReply(reply, r.Page, label)
	fail := func(why string, args ...any) {
		t.Helper()
		t.Fatalf("%s\nreply %q\nkept as %q", fmt.Sprintf(why, args...), reply, got)
	}
	if p, ok := pageInReply(got); !ok || p != r.Page {
		fail("pageInReply found the page: %v; it's the edited page: %v", ok, p == r.Page)
	}
	msgs := []SessionMessage{{Role: "user", Content: "make a game"}, {Role: "assistant", Content: "```html\n" + editTestPage + "\n```"},
		{Role: "user", Content: "Fix that.", EditLine: pageEditAsk}, {Role: "assistant", Content: got, Edits: reply}}
	if now := newestPage(msgs); now.At != 3 || now.Page != r.Page {
		fail("the next change goes into message %d's page", now.At)
	}
	if label != "" && pageLabel(got) != label {
		fail("its label is %q", pageLabel(got))
	}
	if pageMarkAnyRe.MatchString(got) {
		fail("an edit's marker is left in it")
	}
	blocks, words := mdRead(got)
	var pages []string
	for _, b := range blocks {
		if !b.closed {
			fail("app.js reads a block left open: %q", b.code)
		}
		if mdPageLangRe.MatchString(b.lang) && mdPageRe.MatchString(b.code) && !editMarksRe.MatchString(b.code) { // as showsPage takes one
			pages = append(pages, b.code)
		}
		for _, l := range strings.Split(b.code, "\n") { // what pageBlock would read otherwise
			s := strings.TrimFunc(l, isAnySpace)
			if b.fence[0] == '~' && strings.HasPrefix(s, "```") || b.fence[0] == '`' && strings.HasPrefix(s, b.fence) && strings.Trim(s, "`") == "" {
				fail("pageBlock reads the block %q otherwise", b.code)
			}
		}
	}
	if len(pages) != 1 || pages[0] != r.Page {
		fail("showsPage finds %d pages, the edited one first: %v", len(pages), len(pages) > 0 && pages[0] == r.Page)
	}
	for _, l := range words {
		if s := strings.TrimFunc(l, isAnySpace); strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~") {
			fail("a fence is left in its words: %q", l)
		}
	}
}

// isAnySpace is a space to Go (unicode.IsSpace) or to JavaScript (\s, jsSpace).
func isAnySpace(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' }

// jsSpace is what \s matches in JavaScript, as app.js's messageParts reads a line: U+FEFF, not U+0085.
const jsSpace = `[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

var (
	// a line opening a code block, as messageParts reads one: its indent, fence and language; and
	// what showsPage takes for a page in a closed block
	mdOpenRe     = regexp.MustCompile("^(" + jsSpace + "{0,3})(`{3,}|~{3,})" + jsSpace + "*([\\w+#.-]*)")
	mdPageLangRe = regexp.MustCompile(`^html?$`)
	mdPageRe     = regexp.MustCompile(`(?i)<html|<!doctype html|<body`)
)

// mdBlock is a code block as app.js's messageParts reads one.
type mdBlock struct {
	fence, lang, code string
	closed            bool
}

// mdRead is a message as app.js's messageParts reads it, line for line: its code blocks, and the
// lines of its words. (A message with no fence, a page written bare, isn't read here.)
func mdRead(src string) (blocks []mdBlock, words []string) {
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n"), "\n")
	for i := 0; i < len(lines); {
		f := mdOpenRe.FindStringSubmatch(lines[i])
		if f == nil {
			words = append(words, lines[i])
			i++
			continue
		}
		b, indent := mdBlock{fence: f[2], lang: strings.ToLower(f[3])}, utf8.RuneCountInString(f[1])
		end := regexp.MustCompile("^" + jsSpace + "{0,3}" + regexp.QuoteMeta(f[2][:1]) + "{" + fmt.Sprint(len(f[2])) + ",}" + jsSpace + "*$")
		var code []string
		for i++; i < len(lines); i++ {
			if end.MatchString(lines[i]) {
				b.closed = true
				i++
				break
			}
			l := lines[i]
			for k := 0; k < indent && strings.HasPrefix(l, " "); k++ {
				l = l[1:]
			}
			code = append(code, l)
		}
		b.code = strings.Join(code, "\n")
		blocks = append(blocks, b)
	}
	return blocks, words
}

// How a chat with edits in it goes to its model (the lab's S1b): edited replies as the
// model wrote them, one copy of the page, older ones as a line saying so.
func TestTheHistoryOfAChatWithEdits(t *testing.T) {
	v1 := editTestPage
	v2 := strings.Replace(v1, "COLOURS.hazard", "COLORS.hazard", 1)
	raw := "Typo fixed.\n\n<<<<<<< FIND\n      ctx.fillStyle = COLOURS.hazard;\n=======\n      ctx.fillStyle = COLORS.hazard;\n>>>>>>> END"
	msgs := []SessionMessage{
		{Role: "user", Content: "make a game", SkillLine: "[Chimera: a skill]"},
		{Role: "assistant", Content: "Here it is.\n\n```html\n" + v1 + "\n```\n\nHave fun."},
		{Role: "user", Content: "The page you wrote breaks when it runs.\n\nFix that.", EditLine: pageEditAsk},
		{Role: "assistant", Content: editedReply(raw, v2, ""), Edits: raw},
	}
	// A chat with no edits goes as it always has, also when the next message asks for none.
	plain, now := chatHistoryPage(msgs[:2], nil, false)
	if plain[1].Content != msgs[1].Content || plain[0].Content != "make a game\n\n[Chimera: a skill]" || now.Page != v1 || now.Attach {
		t.Fatalf("a chat without edits: %+v %+v", plain, now)
	}
	// The first request for edits: the page is in the reply, as the lab's main runs had it.
	h, now := chatHistoryPage(msgs[:2], nil, true)
	if h[1].Content != msgs[1].Content || now.Page != v1 || now.Attach || now.line() != "" {
		t.Fatalf("the first request for edits: %+v", now)
	}
	// After an edited reply: it goes as written, the page goes after the newest message.
	h, now = chatHistoryPage(msgs, nil, true)
	if h[1].Content != "Here it is.\n\n"+pageGone+"\n\nHave fun." || h[2].Content != msgs[2].Content+"\n\n"+pageEditAsk || h[3].Content != raw {
		t.Fatalf("%q\n%q\n%q", h[1].Content, h[2].Content, h[3].Content)
	}
	if !now.Attach || now.Page != v2 || now.line() != pageNowHead+"\n\n```html\n"+v2+"\n```" {
		t.Fatalf("the page as it stands now: %+v", now)
	}
	if h2, _ := chatHistoryPage(msgs, nil, false); !slices.Equal(h, h2) {
		t.Fatal("a chat with edits goes the same way whatever the next message asks")
	}
	// Your own change to its code is the page as it stands now.
	yours := slices.Clone(msgs)
	mine := strings.Replace(v2, "Catch the stars", "Catch them all", 1)
	yours[3].AsWritten, yours[3].Content = yours[3].Content, editedReply(raw, mine, "")
	if _, now := chatHistoryPage(yours, nil, true); now.Page != mine {
		t.Fatalf("your change isn't in the page sent: %+v", now.Page == v2)
	}
	// A whole page written after it is the page as it stands now, in its own reply.
	v3 := strings.Replace(v2, "Star Dodger", "Comet Catcher", 1)
	later := append(slices.Clone(msgs), SessionMessage{Role: "user", Content: "Rename it", EditLine: pageWholeAsk},
		SessionMessage{Role: "assistant", Content: "Renamed.\n\n```html\n" + v3 + "\n```"})
	h, now = chatHistoryPage(later, nil, true)
	if now.Attach || now.Page != v3 || h[5].Content != later[5].Content || h[1].Content != "Here it is.\n\n"+pageGoneLater+"\n\nHave fun." || h[3].Content != raw {
		t.Fatalf("a whole page after edits: %+v\n%q", now, h[1].Content)
	}
	// A compacted chat's summed-up part sends no page to put edits in.
	sess := &Session{Messages: msgs[:2], Compact: &Compaction{Upto: 2, Summary: "a game"}}
	sess.Messages = append(sess.Messages, SessionMessage{Role: "user", Content: "thanks"}, SessionMessage{Role: "assistant", Content: "You're welcome."})
	if _, now := chatHistoryPage(compactedMessages(sess), nil, true); now.Page != "" || now.At != -1 {
		t.Fatalf("a page that was compacted is no base: %+v", now)
	}
}

// Only earlier versions of the page as it stands now go as a line saying so: another page in the
// chat goes whole. Every page in a chat with edits went as a line, so after one edit to tetris.html
// the model got no snake.html, and was told it was an older tetris (the review, Dec 3).
func TestOnlyEarlierVersionsOfThePageGoAsALine(t *testing.T) {
	snake := strings.NewReplacer("Star Dodger", "Snake", "Catch the stars", "Eat the apples").Replace(editTestPage)
	tetris := strings.NewReplacer("Star Dodger", "Tetris", "Catch the stars", "Stack the blocks").Replace(editTestPage)
	raw := "Headline changed.\n\n<<<<<<< FIND\n  <h1>Stack the blocks</h1>\n=======\n  <h1>Stack them all</h1>\n>>>>>>> END"
	edited := strings.Replace(tetris, "Stack the blocks", "Stack them all", 1)
	chat := func(snakeLabel, tetrisLabel, snake, tetris, edited string) []SessionMessage {
		head := func(l string) string {
			if l == "" {
				return ""
			}
			return l + "\n\n"
		}
		return []SessionMessage{
			{Role: "user", Content: "make a snake game"},
			{Role: "assistant", Content: "Snake.\n\n" + head(snakeLabel) + "```html\n" + snake + "\n```"},
			{Role: "user", Content: "now a separate tetris game, in its own file"},
			{Role: "assistant", Content: "Tetris.\n\n" + head(tetrisLabel) + "```html\n" + tetris + "\n```"},
			{Role: "user", Content: "Change the headline", EditLine: pageEditAsk},
			{Role: "assistant", Content: editedReply(raw, edited, tetrisLabel), Edits: raw},
		}
	}
	check := func(what string, msgs []SessionMessage, snakeWhole bool) {
		t.Helper()
		for _, editing := range []bool{false, true} { // a typed message after it, and the next change
			h, now := chatHistoryPage(msgs, nil, editing)
			if now.At != 5 || !now.Attach || h[5].Content != raw || h[3].Content != "Tetris.\n\n"+strings.TrimPrefix(pageLabel(msgs[3].Content)+"\n\n", "\n\n")+pageGone {
				t.Fatalf("%s: the edited page's earlier version doesn't go as a line: %+v\n%q", what, now, h[3].Content)
			}
			if whole := h[1].Content == msgs[1].Content; whole != snakeWhole {
				t.Fatalf("%s: the snake page goes whole: %v\n%q", what, whole, h[1].Content)
			}
		}
	}
	// Named files: snake.html isn't a version of tetris.html.
	check("two files", chat("**snake.html**", "**tetris.html**", snake, tetris, edited), true)
	check("two files, with folders", chat("### File: games/snake.html", "`games/tetris.html`", snake, tetris, edited), true)
	// No names: their <title>s tell them apart.
	check("two titles", chat("", "", snake, tetris, edited), true)
	// A file named as before, whatever its title, is the same page; so is one with neither name nor
	// title, as all of a chat's pages were.
	check("one file", chat("**game.html**", "**game.html**", snake, tetris, edited), false)
	untitled := func(p string) string { return regexp.MustCompile(`\s*<title>.*</title>`).ReplaceAllString(p, "") }
	check("no titles", chat("", "", untitled(snake), untitled(tetris), untitled(edited)), false)
	// A file in another folder is another file; and a page told by its file from one told by its
	// title, or from one with neither, is another page: they counted as one, and the snake page
	// went as a line (Dec 4).
	check("two folders", chat("**snake/index.html**", "**tetris/index.html**", snake, tetris, edited), true)
	check("a file and a title", chat("**snake.html**", "", untitled(snake), tetris, edited), true)
	check("a title and neither", chat("", "", snake, untitled(tetris), untitled(edited)), true)

	// A page made from the one before it, by edits or for a change asked for to it, is a version
	// of it whatever its title says: a rename asked for as a change goes as a line too.
	renamed := strings.Replace(editTestPage, "Star Dodger", "Comet Catcher", 1)
	msgs := []SessionMessage{
		{Role: "user", Content: "make a game"},
		{Role: "assistant", Content: "Here.\n\n```html\n" + editTestPage + "\n```"},
		{Role: "user", Content: "Rename it Comet Catcher", EditLine: pageWholeAsk},
		{Role: "assistant", Content: "Renamed.\n\n```html\n" + renamed + "\n```"},
		{Role: "user", Content: "Change the headline", EditLine: pageEditAsk},
		{Role: "assistant", Content: editedReply(raw, renamed, ""), Edits: raw},
	}
	if h, _ := chatHistoryPage(msgs, nil, false); h[1].Content != "Here.\n\n"+pageGone || h[3].Content != "Renamed.\n\n"+pageGone {
		t.Fatalf("a rename asked for as a change:\n%q\n%q", h[1].Content, h[3].Content)
	}
	// Renamed in a message typed as usual, it can't be told from a new page, and goes whole.
	msgs[2].EditLine = ""
	if h, _ := chatHistoryPage(msgs, nil, false); h[1].Content != msgs[1].Content || h[3].Content != "Renamed.\n\n"+pageGone {
		t.Fatalf("a rename typed as usual:\n%q\n%q", h[1].Content, h[3].Content)
	}
	// So does Ask it to fix that's message as the version before edits wrote it.
	msgs[2].Content = pageFixAsk + " Chimera played it in a hidden Chrome and found:\n- a problem\n\nFix that and send the whole page again, as one HTML file."
	if h, _ := chatHistoryPage(msgs, nil, false); h[1].Content != "Here.\n\n"+pageGone {
		t.Fatalf("an old fix's page:\n%q", h[1].Content)
	}
}

// editOllama is an Ollama for chats about a page: its replies in turn, and what each
// request was.
type editOllama struct {
	srv     *httptest.Server
	mu      sync.Mutex
	replies []editReply
	asked   []map[string]any
}

type editReply struct {
	content string
	length  bool // it stopped at its limit
}

func newEditOllama(t *testing.T) *editOllama {
	o := &editOllama{}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		defer o.mu.Unlock()
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.19"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}},` +
				`{"name":"tiny:4b","model":"tiny:4b","size":3000000000,"digest":"t","details":{"parameter_size":"4.0B"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion","thinking"],"model_info":{"qwen3.context_length":40960}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"context_length":32768}]}`))
		case "/api/chat":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			if req["format"] != nil { // whether the message needs the web (web_chat.go): it doesn't
				w.Write([]byte(`{"message":{"role":"assistant","content":"{\"queries\":[]}"},"done":true}` + "\n"))
				return
			}
			o.asked = append(o.asked, req)
			reply := editReply{content: "ok"}
			if len(o.replies) > 0 {
				reply, o.replies = o.replies[0], o.replies[1:]
			}
			end := map[string]any{"message": map[string]string{"role": "assistant", "content": reply.content}, "done": true, "eval_count": 100, "prompt_eval_count": 1000}
			if reply.length {
				end["done_reason"] = "length"
			}
			b, _ := json.Marshal(end)
			w.Write(append(b, '\n'))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *editOllama) answer(rs ...string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, r := range rs {
		o.replies = append(o.replies, editReply{content: r})
	}
}

// requests is what the last n requests sent: their messages, and their think.
func (o *editOllama) requests(n int) ([][]ChatMessage, []any) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var msgs [][]ChatMessage
	var think []any
	for _, req := range o.asked[len(o.asked)-n:] {
		b, _ := json.Marshal(req["messages"])
		var m []ChatMessage
		json.Unmarshal(b, &m)
		for i := range m {
			m[i].Content = noTimeLine(m[i].Content)
		}
		msgs, think = append(msgs, m), append(think, req["think"])
	}
	return msgs, think
}

func (o *editOllama) count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.asked)
}

// editChat is a chat with editOllama's models, end to end through GenManager.
type editChat struct {
	t   *testing.T
	a   *App
	o   *editOllama
	sid string
}

func newEditChat(t *testing.T) *editChat {
	t.Setenv("CHIMERA_CHROME", "/no/chrome/here") // the play is tried, and says why it couldn't
	o := newEditOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	return &editChat{t: t, a: a, o: o}
}

// ask sends a message in the chat, on this computer's qwen3:14b unless it names a model, and
// gives it and its reply as the chat keeps them.
func (c *editChat) ask(req chatReq) (SessionMessage, SessionMessage) {
	c.t.Helper()
	req.SessionID, req.Here = c.sid, true
	if req.Model == "" {
		req.Model = "qwen3:14b"
	}
	gen, err := c.a.gens.Start(req)
	if err != nil {
		c.t.Fatal(err)
	}
	waitSaved(c.t, c.a, gen)
	s, _ := c.a.sessions.Get(gen.sessionID)
	c.sid = s.ID
	return s.Messages[len(s.Messages)-2], s.Messages[len(s.Messages)-1]
}

// End to end: edits in a block that opens with a line of its own go into the page, which the
// reply holds and plays, and the next change goes into that page, not the one before (the
// review, Dec 3).
func TestTheNextChangeGoesIntoAPageEditedInAnyFence(t *testing.T) {
	c := newEditChat(t)
	c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	fixed := strings.Replace(editTestPage, "COLOURS.hazard", "COLORS.hazard", 1)
	c.o.answer("Fixed the typo.\n\n```\n// Edit 1: the typo\n<<<<<<< FIND\n      ctx.fillStyle = COLOURS.hazard;\n=======\n      ctx.fillStyle = COLORS.hazard;\n>>>>>>> END\n```")
	_, reply := c.ask(chatReq{Message: "Fix the colour name", Edits: true})
	if p, _ := pageInReply(reply.Content); p != fixed || reply.Content != "Fixed the typo.\n\n```html\n"+fixed+"\n```" || reply.PageCheck == nil {
		t.Fatalf("the fix isn't the reply's page, played: %v\n%s", reply.PageCheck != nil, reply.Content)
	}
	c.o.answer("<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END")
	_, reply = c.ask(chatReq{Message: "Change the headline", Edits: true})
	if p, _ := pageInReply(reply.Content); p != strings.Replace(fixed, "Catch the stars", "Catch them all", 1) {
		t.Fatalf("the next change lost the fix:\n%s", reply.Content)
	}
}

// Ask it to fix that and Change it, end to end on a chat's model: the edits go into the
// page and are kept as the model wrote them, later requests send the page once, edits
// that don't fit end in the whole page, and an edited page is always played.
func TestAChangeToThePageIsAnsweredWithEdits(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", "/no/chrome/here") // the play is tried, and says why it couldn't
	o := newEditOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	var sid string
	ask := func(req chatReq) (*Session, SessionMessage, SessionMessage) {
		t.Helper()
		req.SessionID, req.Here = sid, true
		if req.Model == "" {
			req.Model = "qwen3:14b"
		}
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		sid = s.ID
		n := len(s.Messages)
		return s, s.Messages[n-2], s.Messages[n-1]
	}
	last := func(msgs []ChatMessage) string { return msgs[len(msgs)-1].Content }

	o.answer("Here it is.\n\n**game.html**\n\n```html\n" + editTestPage + "\n```")
	ask(chatReq{Message: "make a little game"})

	// Ask it to fix that: no whole page asked for, edits with thinking off on a 14B.
	fixed := strings.Replace(editTestPage, "COLOURS.hazard", "COLORS.hazard", 1)
	raw := "Typo: `COLOURS` → `COLORS`.\n\n```text\n<<<<<<< FIND\n      ctx.fillStyle = COLOURS.hazard;\n=======\n      ctx.fillStyle = COLORS.hazard;\n>>>>>>> END\n```"
	o.answer(raw)
	fix := pageFixAsk + " Chimera played it in a hidden Chrome (pressed keys) and found:\n- script error: Uncaught ReferenceError: COLOURS is not defined (the page, line 27, column 23)\n\nFix that."
	_, user, reply := ask(chatReq{Message: fix})
	sent, think := o.requests(1)
	if !strings.HasSuffix(last(sent[0]), fix+"\n\n"+pageEditAsk) || think[0] != false || !strings.Contains(sent[0][len(sent[0])-2].Content, editTestPage) {
		t.Fatalf("the fix's request: think %v\n%s", think[0], last(sent[0]))
	}
	if user.EditLine != pageEditAsk || reply.Edits != raw || reply.EditsFailed != "" || reply.ThinkLevel != "off" ||
		reply.Content != "Typo: `COLOURS` → `COLORS`.\n\n**game.html**\n\n```html\n"+fixed+"\n```" {
		t.Fatalf("the fix as kept: %q %q\n%s", user.EditLine, reply.ThinkLevel, reply.Content)
	}
	if pc := reply.PageCheck; pc == nil || pc.Why == "" || !strings.Contains(reply.Note, "put its 1 edit into the page") {
		t.Fatalf("an edited page is played, and the note says what went in: %+v %q", pc, reply.Note)
	}

	// Change it: the page as it stands now goes after the message, older copies as a line.
	green := strings.Replace(fixed, `star: "#fc3"`, `star: "#3c6"`, 1)
	raw2 := "The stars are green now.\n\n<<<<<<< FIND\nstar: \"#fc3\" };\n=======\nstar: \"#3c6\" };\n>>>>>>> END"
	o.answer(raw2)
	_, user, reply = ask(chatReq{Message: "Make the stars green", Edits: true})
	sent, think = o.requests(1)
	h := sent[0]
	if think[0] != false || h[len(h)-2].Content != raw || !strings.Contains(h[len(h)-4].Content, pageGone) || strings.Contains(h[len(h)-4].Content, "<html") ||
		last(h) != "Make the stars green\n\n"+pageNowHead+"\n\n```html\n"+fixed+"\n```\n\n"+pageEditAsk {
		t.Fatalf("the second request for edits:\n%s\n---\n%s", h[len(h)-4].Content, last(h))
	}
	if reply.Edits != raw2 || !strings.Contains(reply.Content, green) || user.EditLine != pageEditAsk {
		t.Fatalf("the second edit as kept: %s", reply.Content)
	}
	if p, _ := pageInReply(reply.Content); p != green {
		t.Fatal("the page with both changes isn't the reply's page")
	}

	// Edits that don't fit: the page stays, the whole page is asked for in the same reply.
	renamed := strings.Replace(green, "Star Dodger", "Comet Catcher", 1)
	missed := "Renamed.\n\n<<<<<<< FIND\n<title>Star Hopper</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END"
	o.answer(missed, "Renamed.\n\n```html\n"+renamed+"\n```")
	before := o.count()
	_, user, reply = ask(chatReq{Message: "Rename it Comet Catcher", Edits: true})
	if o.count() != before+2 {
		t.Fatalf("%d requests for edits that didn't fit", o.count()-before)
	}
	sent, think = o.requests(2)
	if !strings.HasSuffix(last(sent[0]), pageEditAsk) || last(sent[1]) != strings.TrimSuffix(last(sent[0]), pageEditAsk)+pageWholeAsk ||
		!strings.Contains(last(sent[1]), green) || think[1] != false {
		t.Fatalf("the request for the whole page:\n%s", last(sent[1]))
	}
	if reply.Content != "Renamed.\n\n```html\n"+renamed+"\n```" || reply.Edits != "" || reply.EditsFailed != missed || user.EditLine != pageWholeAsk ||
		reply.Tokens != 200 || !strings.Contains(reply.Note, "didn't fit the page (`<title>Star Hopper</title>` isn't on the page") || reply.PageCheck == nil {
		t.Fatalf("the whole page asked for: %q %q %d %q", reply.Edits, user.EditLine, reply.Tokens, reply.Note)
	}

	// The next request for edits finds the page in that reply, as it is.
	o.answer("<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END")
	_, _, reply = ask(chatReq{Message: "Change the headline to Catch them all", Edits: true})
	sent, _ = o.requests(1)
	if strings.Contains(last(sent[0]), pageNowHead) || sent[0][len(sent[0])-2].Content != "Renamed.\n\n```html\n"+renamed+"\n```" ||
		!strings.Contains(sent[0][len(sent[0])-3].Content, pageWholeAsk) {
		t.Fatalf("after a whole page:\n%s", last(sent[0]))
	}
	if p, _ := pageInReply(reply.Content); p != strings.Replace(renamed, "Catch the stars", "Catch them all", 1) {
		t.Fatalf("edits into the whole page: %s", reply.Content)
	}

	// A whole page written instead of edits is taken, and kept as answering a request for one.
	o.answer("Here's the page.\n\n```html\n" + editTestPage + "\n```")
	_, user, reply = ask(chatReq{Message: "Make the title bigger", Edits: true})
	if user.EditLine != pageWholeAsk || reply.Edits != "" || !strings.Contains(reply.Note, "wrote the whole page out") || reply.PageCheck == nil {
		t.Fatalf("a whole page instead of edits: %q %q", user.EditLine, reply.Note)
	}

	// A reply cut off in its edits isn't used: the whole page is asked for.
	o.mu.Lock()
	o.replies = append(o.replies, editReply{content: "<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch", length: true}, editReply{content: "```html\n" + editTestPage + "\n```"})
	o.mu.Unlock()
	before = o.count()
	_, _, reply = ask(chatReq{Message: "Change the headline", Edits: true})
	if o.count() != before+2 || !strings.Contains(reply.Note, "stopped before its edits were finished") || reply.Cut {
		t.Fatalf("a cut-off edit reply: %d requests, %q", o.count()-before, reply.Note)
	}

	// Words alone aren't a request for edits, however small they sound: in a chat with edits they
	// ask for the whole page if the reply changes it.
	o.answer("```html\n" + editTestPage + "\n```")
	_, user, _ = ask(chatReq{Message: "make the stars blue"})
	sent, think = o.requests(1)
	if user.EditLine != pageTypedAsk || strings.Contains(last(sent[0]), "FIND") || !strings.HasSuffix(last(sent[0]), "\n\n"+pageTypedAsk) || think[0] != nil {
		t.Fatalf("a typed message asked for edits: %q %v", user.EditLine, think[0])
	}

	// Answered again, a request for edits asks for edits again.
	o.answer("<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch more stars</h1>\n>>>>>>> END")
	ask(chatReq{Message: "Change the headline to Catch more stars", Edits: true})
	o.answer("<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch every star</h1>\n>>>>>>> END")
	_, user, reply = ask(chatReq{Regenerate: true})
	if user.EditLine != pageEditAsk || reply.Edits == "" || !strings.Contains(reply.Content, "Catch every star") {
		t.Fatalf("answered again: %q %q", user.EditLine, reply.Content)
	}

	// A model under 12B keeps the thinking picked; edits still go into the page.
	o.answer("<<<<<<< FIND\n  <h1>Catch every star</h1>\n=======\n  <h1>Catch them</h1>\n>>>>>>> END")
	_, _, reply = ask(chatReq{Message: "Shorter headline", Edits: true, Model: "tiny:4b"})
	if _, think = o.requests(1); think[0] != nil || reply.Edits == "" {
		t.Fatalf("a small model: think %v, edits %q", think[0], reply.Edits)
	}

	// Ask it to fix that with no page sent to put edits in asks for the whole page, as before.
	o.answer("ok")
	sid = ""
	_, user, _ = ask(chatReq{Message: fix})
	if user.EditLine != pageWholeAsk {
		t.Fatalf("a fix with no page: %q", user.EditLine)
	}
}

// Asked for the whole page after its edits didn't fit, a model may send edits again: they go into
// the same page, all or none, and the reply is kept as a request for edits answered with them.
// They were kept as written: not put in, not played, the next change went into the page from
// before, and later turns showed a request for the whole page answered with edits (the review,
// Dec 3).
func TestEditsSentForTheWholePageGoIn(t *testing.T) {
	c := newEditChat(t)
	c.o.answer("Here it is.\n\n**game.html**\n\n```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	missed := "<<<<<<< FIND\n  <h2>Nope</h2>\n=======\n  <h2>Yes</h2>\n>>>>>>> END"
	headline := "Changed the headline.\n\n<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END"
	changed := strings.Replace(editTestPage, "Catch the stars", "Catch them all", 1)
	c.o.answer(missed, headline)
	before := c.o.count()
	user, reply := c.ask(chatReq{Message: "Change the headline to Catch them all", Edits: true})
	sent, _ := c.o.requests(1)
	if c.o.count() != before+2 || !strings.HasSuffix(sent[0][len(sent[0])-1].Content, pageWholeAsk) {
		t.Fatalf("%d requests; the second didn't ask for the whole page", c.o.count()-before)
	}
	if reply.Content != "Changed the headline.\n\n**game.html**\n\n```html\n"+changed+"\n```" || reply.Edits != headline || reply.EditsFailed != missed ||
		user.EditLine != pageEditAsk || reply.PageCheck == nil || reply.Tokens != 200 ||
		!strings.Contains(reply.Note, "asked for the whole page. It sent edits again, and these fit: Chimera put its 1 edit into the page") {
		t.Fatalf("edits sent for the whole page: edits %v, failed %v, %q, played %v, %d tokens, %q\n%s",
			reply.Edits == headline, reply.EditsFailed == missed, user.EditLine, reply.PageCheck != nil, reply.Tokens, reply.Note, reply.Content)
	}
	// Later turns: a request for edits, answered with them; the next change goes into that page.
	c.o.answer("<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END")
	_, reply = c.ask(chatReq{Message: "Rename it Comet Catcher", Edits: true})
	sent, _ = c.o.requests(1)
	h := sent[0]
	if h[len(h)-3].Content != "Change the headline to Catch them all\n\n"+pageEditAsk || h[len(h)-2].Content != headline ||
		h[len(h)-1].Content != "Rename it Comet Catcher\n\n"+pageNowHead+"\n\n```html\n"+changed+"\n```\n\n"+pageEditAsk {
		t.Fatalf("the next request:\n%s\n---\n%s\n---\n%s", h[len(h)-3].Content, h[len(h)-2].Content, h[len(h)-1].Content)
	}
	renamed := strings.Replace(changed, "Star Dodger", "Comet Catcher", 1)
	if p, _ := pageInReply(reply.Content); p != renamed {
		t.Fatalf("the next change: %s", reply.Content)
	}
	// Edits sent again that don't fit either, nor once more (TestAModelIsAskedWithOnlyThePage): the
	// page stays as it was, and the note says so.
	c.o.answer(missed, missed, missed)
	before = c.o.count()
	user, reply = c.ask(chatReq{Message: "Add a subheading", Edits: true})
	s, _ := c.a.sessions.Get(c.sid)
	if c.o.count() != before+3 || reply.Content != missed || reply.Edits != "" || reply.EditsFailed != missed || user.EditLine != pageEditAsk || reply.PageCheck != nil ||
		!strings.Contains(reply.Note, "The whole page didn't come (`<h2>Nope</h2>` isn't on the page), so the page stays as it was.") {
		t.Fatalf("edits that didn't fit either: %q %q %v\n%s", user.EditLine, reply.Note, reply.PageCheck != nil, reply.Content)
	}
	if now := newestPage(s.Messages); now.Page != renamed {
		t.Fatalf("the page isn't as it was: message %d", now.At)
	}
}

// A model whose edits don't fit, and that sends no page when it's asked for it whole, is asked once
// more with nothing before it but the page and the message. On Dec 25 small models answered such a
// request with Chimera's own line for an earlier page, which was all their own earlier replies said
// in what they were sent; that line stood in the chat as the reply, and the page stayed broken.
func TestAModelIsAskedWithOnlyThePage(t *testing.T) {
	missed := "<<<<<<< FIND\n  <h2>Nope</h2>\n=======\n  <h2>Yes</h2>\n>>>>>>> END"
	headline := "<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END"
	fixed := strings.Replace(editTestPage, "COLOURS.hazard", "COLORS.hazard", 1)
	whole := "Here it is.\n\n```html\n" + fixed + "\n```"
	fix := pageFixAsk + " (pressed Space) and found:\n- script error: Uncaught ReferenceError: COLOURS is not defined\n\nFix that."
	alone := func(t *testing.T, c *editChat, words string) {
		t.Helper()
		sent, _ := c.o.requests(1)
		h := sent[0]
		for len(h) > 0 && h[0].Role == "system" {
			h = h[1:]
		}
		want := "The page as it stands now:\n\n```html\n" + editTestPage + "\n```\n\n" + words + "\n\n" + pageWholeAsk
		if len(h) != 1 || h[0].Role != "user" || h[0].Content != want || len(sent[0]) != 2 {
			t.Fatalf("the last request holds more than the page and the message: %d messages\n%s", len(sent[0]), h[len(h)-1].Content)
		}
	}
	for _, x := range []struct {
		name          string
		answers       []string
		req           chatReq
		content, note string
		edits, line   string
		played        bool
	}{
		{"its line", []string{missed, pageGoneLater, whole}, chatReq{Message: fix, Edits: true}, whole, "asked for the whole page.", "", pageWholeAsk, true},
		{"its line at once", []string{pageGone, whole}, chatReq{Message: fix, Edits: true}, whole, "Its reply was only a line of Chimera's that stands for an earlier page, so Chimera asked for the whole page.", "", pageWholeAsk, true},
		{"it says all is well", []string{missed, "The page runs correctly.", whole}, chatReq{Message: fix, Edits: true}, whole, "asked for the whole page.", "", pageWholeAsk, true},
		{"edits that fit at last", []string{missed, missed, headline}, chatReq{Message: "Change the headline", Edits: true}, "```html\n" + strings.Replace(editTestPage, "Catch the stars", "Catch them all", 1) + "\n```", "Asked once more, it sent edits, and these fit: Chimera put its 1 edit into the page", headline, pageEditAsk, true},
		{"its line, twice", []string{missed, pageGoneLater, pageGoneLater}, chatReq{Message: "Change the headline", Edits: true}, "I didn't change the page.", "The whole page didn't come (its answer held no page), so the page stays as it was.", "", pageWholeAsk, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			c := newEditChat(t)
			c.o.answer("```html\n" + editTestPage + "\n```")
			c.ask(chatReq{Message: "make a little game"})
			c.o.answer(x.answers...)
			before := c.o.count()
			user, reply := c.ask(x.req)
			if n := c.o.count() - before; n != len(x.answers) {
				t.Fatalf("asked %d times, not %d: %q", n, len(x.answers), reply.Note)
			}
			alone(t, c, x.req.Message)
			if reply.Content != x.content || !strings.Contains(reply.Note, x.note) || reply.Edits != x.edits || user.EditLine != x.line || (reply.PageCheck != nil) != x.played || reply.Tokens != 100*len(x.answers) {
				t.Fatalf("%q, note %q, edits %q, its message asked %q, played %v, %d tokens", reply.Content, reply.Note, reply.Edits, user.EditLine, reply.PageCheck != nil, reply.Tokens)
			}
			if x.answers[0] == missed && reply.EditsFailed != missed {
				t.Fatalf("the edits that didn't fit aren't kept: %q", reply.EditsFailed)
			}
		})
	}
	// Words answer a change that needs none, as before; and what's cut off isn't asked for again.
	c := newEditChat(t)
	c.o.answer("```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	c.o.answer("It's blue already.", "The sky is blue already, so nothing needs to change.")
	before := c.o.count()
	if _, reply := c.ask(chatReq{Message: "Make the sky blue", Edits: true}); c.o.count() != before+2 || reply.Content != "The sky is blue already, so nothing needs to change." || strings.Contains(reply.Note, "didn't come") {
		t.Fatalf("%d requests, %q, %q", c.o.count()-before, reply.Content, reply.Note)
	}
	c.o.answer(missed)
	c.o.mu.Lock()
	c.o.replies = append(c.o.replies, editReply{content: "```html\n" + editTestPage[:200], length: true})
	c.o.mu.Unlock()
	before = c.o.count()
	if _, reply := c.ask(chatReq{Message: fix, Edits: true}); c.o.count() != before+2 || !reply.Cut {
		t.Fatalf("cut off, it was asked %d times: %q", c.o.count()-before, reply.Note)
	}
	// Chimera's line as the answer to a message typed as usual asks for the page, too.
	c = newEditChat(t)
	c.o.answer("```html\n"+editTestPage+"\n```", headline)
	c.ask(chatReq{Message: "make a little game"})
	c.ask(chatReq{Message: "Change the headline", Edits: true})
	c.o.answer(pageGoneLater, whole)
	before = c.o.count()
	if user, reply := c.ask(chatReq{Message: "now make the stars red"}); c.o.count() != before+2 || reply.Content != whole || user.EditLine != pageTypedAsk {
		t.Fatalf("typed as usual: %d requests, %q, %q", c.o.count()-before, user.EditLine, reply.Content)
	}
	// With another page in the chat, nothing says which one it's about: asked as before, not alone.
	c = newEditChat(t)
	other := strings.Replace(editTestPage, "Star Dodger", "Tetris", 1)
	c.o.answer("```html\n"+other+"\n```", "```html\n"+editTestPage+"\n```", headline)
	c.ask(chatReq{Message: "make tetris"})
	c.ask(chatReq{Message: "make a star game too"})
	c.ask(chatReq{Message: "Change the headline", Edits: true})
	c.o.answer(pageGoneLater, "Which of the two pages?")
	before = c.o.count()
	if _, reply := c.ask(chatReq{Message: "now make it red"}); c.o.count() != before+2 || reply.Content != "Which of the two pages?" {
		t.Fatalf("two pages: %d requests, %q", c.o.count()-before, reply.Content)
	}
	if sent, _ := c.o.requests(1); len(sent[0]) < 8 {
		t.Fatalf("two pages: asked with %d messages, without the chat before", len(sent[0]))
	}
	c.o.answer(pageGoneLater, pageGoneLater)
	before = c.o.count()
	if _, reply := c.ask(chatReq{Message: "now make it green"}); c.o.count() != before+2 || reply.Content != "I didn't change the page." || !strings.Contains(reply.Note, "The whole page didn't come") {
		t.Fatalf("two pages, and its line twice: %d requests, %q, %q", c.o.count()-before, reply.Content, reply.Note)
	}
}

// Edits in a reply that also asks for things to be made go into the page, whether or not anything
// is made. With nothing made they were kept as written, and nothing said so (the review, Dec 3).
// When something is made, Chimera's next message asks for the whole game with it, from that page;
// so edits that don't fit don't ask for the whole page in this reply as well. A reply that asks
// for things isn't played, as before: its page needs them.
func TestEditsGoInBesideARequestForAssets(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // the chat's folder, for what's made
	c := newEditChat(t)
	dir := writeTestSkill(t, c.a.skills.dir, "duel", "Duel starter.", "duel, fight", testSkillPage, "")
	md, _ := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(strings.Replace(string(md), "metadata:\n", "metadata:\n  assets: \"true\"\n", 1)), 0o644)
	trustSkill(t, c.a.skills, "duel")
	s := c.a.sessions.New()
	s.Messages = []SessionMessage{{Role: "user", Content: "make a duel game", Skills: []string{"duel"}, SkillLine: "[Chimera: a tested skill went with this]"},
		{Role: "assistant", Content: "Here it is.\n\n```html\n" + editTestPage + "\n```"}}
	if err := c.a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	c.sid = s.ID
	headline := "<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Fight the dragon</h1>\n>>>>>>> END"
	dragon := "```chimera-assets\n[{\"name\":\"dragon\",\"kind\":\"character\",\"look\":\"a red dragon\"}]\n```"
	changed := strings.Replace(editTestPage, "Catch the stars", "Fight the dragon", 1)

	// Detail off: nothing is made, and the edits go in.
	c.o.answer("Added a dragon.\n\n" + headline + "\n\n" + dragon)
	before := c.o.count()
	user, reply := c.ask(chatReq{Message: "Add a dragon to fight", Edits: true, Detail: "off"})
	if p, _ := pageInReply(reply.Content); p != changed || reply.Content != "Added a dragon.\n\n```html\n"+changed+"\n```\n\n"+dragon || c.o.count() != before+1 ||
		reply.Edits == "" || user.EditLine != pageEditAsk || reply.PageCheck != nil ||
		!strings.Contains(reply.Note, "Nothing was made: this one was to be all in code.") || !strings.Contains(reply.Note, "Chimera put its 1 edit into the page") {
		t.Fatalf("with nothing made: %d requests, played %v, %q\n%s", c.o.count()-before, reply.PageCheck != nil, reply.Note, reply.Content)
	}

	// Something made (here from the shelf): the edits go in, and the next reply writes the whole
	// game from the page they made.
	sword, err := c.a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "sword", Kind: kindWeapon, Look: "a sword"}, Data: []byte("glTF"), MIME: "model/gltf-binary"})
	if err != nil {
		t.Fatal(err)
	}
	fromShelf := "```chimera-assets\n[{\"name\":\"sword\",\"kind\":\"weapon\",\"shelf\":\"" + sword.ID + "\"}]\n```"
	title := "<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Sword Duel</title>\n>>>>>>> END"
	titled := strings.Replace(changed, "Star Dodger", "Sword Duel", 1)
	game := strings.Replace(titled, "</h1>", "</h1>\n  <p>Now with a sword.</p>", 1)
	c.o.answer("Gave it a sword.\n\n"+title+"\n\n"+fromShelf, "Here's the game.\n\n```html\n"+game+"\n```")
	before = c.o.count()
	c.ask(chatReq{Message: "Give the knight a sword", Edits: true, Detail: "low"})
	s, _ = c.a.sessions.Get(c.sid)
	n := len(s.Messages)
	reply, by, next := s.Messages[n-3], s.Messages[n-2], s.Messages[n-1]
	sent, _ := c.o.requests(1)
	if p, _ := pageInReply(reply.Content); p != titled || reply.Edits == "" || c.o.count() != before+2 || reply.PageCheck != nil ||
		!strings.Contains(reply.Note, "took sword from the shelf") || !strings.Contains(reply.Note, "Chimera put its 1 edit into the page") {
		t.Fatalf("with something made: %d requests, %q\n%s", c.o.count()-before, reply.Note, reply.Content)
	}
	if h := sent[0]; by.By != byChimera || !strings.Contains(by.Content, "Now write the whole game") ||
		!strings.HasSuffix(h[len(h)-1].Content, pageNowHead+"\n\n```html\n"+titled+"\n```") || h[len(h)-2].Content != reply.Edits {
		t.Fatalf("the next reply's request:\n%s", h[len(h)-1].Content)
	}
	if p, _ := pageInReply(next.Content); p != game || next.PageCheck == nil {
		t.Fatalf("the next reply: %s", next.Content)
	}

	// Edits that don't fit, beside something made: the page stays, and the next reply writes the game.
	missed := "<<<<<<< FIND\n  <h2>Nope</h2>\n=======\n  <h2>Yes</h2>\n>>>>>>> END"
	c.o.answer("Another sword.\n\n"+missed+"\n\n"+fromShelf, "Here's the game.\n\n```html\n"+game+"\n```")
	before = c.o.count()
	c.ask(chatReq{Message: "Give the enemy a sword too", Edits: true, Detail: "low"})
	s, _ = c.a.sessions.Get(c.sid)
	reply = s.Messages[len(s.Messages)-3]
	if c.o.count() != before+2 || reply.Content != "Another sword.\n\n"+missed+"\n\n"+fromShelf || reply.Edits != "" ||
		!strings.Contains(reply.Note, "Its edits didn't fit the page (`<h2>Nope</h2>` isn't on the page), so the page stays as it was, and the next reply writes the whole game with what was made.") {
		t.Fatalf("edits that don't fit, beside something made: %d requests, %q", c.o.count()-before, reply.Note)
	}

	// The chat's first change, whose edits don't fit beside something made: the next reply, answered
	// with edits, has them put into the page, as after edits that went in. They were kept as written.
	s = c.a.sessions.New()
	s.Messages = []SessionMessage{{Role: "user", Content: "make a duel game", Skills: []string{"duel"}, SkillLine: "[Chimera: a tested skill went with this]"},
		{Role: "assistant", Content: "Here it is.\n\n```html\n" + editTestPage + "\n```"}}
	if err := c.a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	c.sid = s.ID
	c.o.answer("Gave it a sword.\n\n"+missed+"\n\n"+fromShelf, "Added the sword.\n\n"+headline)
	c.ask(chatReq{Message: "Give the knight a sword", Edits: true, Detail: "low"})
	s, _ = c.a.sessions.Get(c.sid)
	next = s.Messages[len(s.Messages)-1]
	if p, _ := pageInReply(next.Content); p != changed || next.Edits == "" || next.PageCheck == nil || !strings.Contains(next.Note, "Chimera put its 1 edit into the page") {
		t.Fatalf("the next reply's edits, after the first change didn't fit: played %v, %q\n%s", next.PageCheck != nil, next.Note, next.Content)
	}
}

// stepHub is a hub for a chat's steps: each answers with the next reply, and a cancel is noted
// and answered as the hub answers it, also for a step that's finished. With hold set, a step
// answers only once a cancel has come: it finished as Stop reached the hub.
type stepHub struct {
	srv     *httptest.Server
	mu      sync.Mutex
	replies []string
	steps   []string
	cancels []string
	hold    chan struct{}
}

func newStepHub(t *testing.T) *stepHub {
	h := &stepHub{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/steps":
			reply := "ok"
			if len(h.replies) > 0 {
				reply, h.replies = h.replies[0], h.replies[1:]
			}
			h.steps = append(h.steps, reply)
			json.NewEncoder(w).Encode(map[string]string{"id": fmt.Sprint("s", len(h.steps))})
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/events"):
			var n int
			fmt.Sscanf(r.URL.Path, "/v1/steps/s%d/events", &n)
			if hold := h.hold; hold != nil {
				h.mu.Unlock()
				<-hold
				h.mu.Lock()
			}
			w.Header().Set("Content-Type", "text/event-stream")
			d, _ := json.Marshal(hubEvent{Type: "delta", Content: h.steps[n-1]})
			e, _ := json.Marshal(hubEvent{Type: "done", Stats: &ChatStats{EvalCount: 50, PromptEvalCount: 500}})
			fmt.Fprintf(w, "data: %s\n\ndata: %s\n\n", d, e)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/cancel"):
			h.cancels = append(h.cancels, r.URL.Path)
			if h.hold != nil {
				close(h.hold)
				h.hold = nil
			}
			w.Write([]byte(`{"ok":true}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(h.srv.Close)
	return h
}

// Stop ends the play of a page that came back whole after edits that didn't fit, on a model
// reached through the network. Stop went to the step that wrote the page, which the hub had
// finished, and the play ran on for up to a minute (the review, Dec 3). And Stop sent to a step
// as it finishes stops what Chimera does with its reply too.
func TestStopEndsThePlayAfterAWholePageOverTheNetwork(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in Chrome is a shell script")
	}
	chrome := filepath.Join(t.TempDir(), "chrome")
	if err := os.WriteFile(chrome, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newStepHub(t)
	a, _ := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token = h.srv.URL, "tok" })
	var sid string
	start := func(msg string, replies ...string) *generation {
		t.Helper()
		h.mu.Lock()
		h.replies = replies
		h.mu.Unlock()
		gen, err := a.gens.Start(chatReq{SessionID: sid, Message: msg, Model: "qwen3:14b", Edits: sid != ""})
		if err != nil {
			t.Fatal(err)
		}
		sid = gen.sessionID
		return gen
	}
	until := func(what string, ok func(*generation) bool, gen *generation) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			gen.mu.Lock()
			yes := ok(gen)
			gen.mu.Unlock()
			if yes {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("waited 10 s for %s", what)
			}
		}
	}
	// The first page is played too (every page is, since Dec 9): here with no Chrome, so its play
	// says so at once.
	t.Setenv("CHIMERA_CHROME", "/no/chrome/here")
	waitSaved(t, a, start("make a little game", "Here it is.\n\n```html\n"+editTestPage+"\n```"))
	t.Setenv("CHIMERA_CHROME", chrome) // a Chrome that never comes up: the play waits for it, up to pagePlayTime

	missed := "<<<<<<< FIND\n  <h2>Nope</h2>\n=======\n  <h2>Yes</h2>\n>>>>>>> END"
	gen := start("Change the heading", missed, "Here.\n\n```html\n"+editTestPage+"\n```")
	until("the play", func(g *generation) bool { return strings.HasPrefix(g.statusMsg, "Playing the page") }, gen)
	if err := a.gens.Cancel(gen.id); err != nil {
		t.Fatal(err)
	}
	until("Stop to end the play", func(g *generation) bool { return g.final != nil }, gen)
	waitSaved(t, a, gen)
	h.mu.Lock()
	steps, cancels := len(h.steps), slices.Clone(h.cancels)
	h.hold = make(chan struct{})
	h.mu.Unlock()
	if steps != 3 || len(cancels) != 0 {
		t.Fatalf("%d steps, and Stop went to the hub: %v", steps, cancels)
	}

	// Stop as the step finishes: the hub has it done, and the edits and the play don't follow.
	headline := "<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END"
	gen = start("Change the headline", headline)
	until("the step", func(g *generation) bool { return g.stepID != "" }, gen)
	if err := a.gens.Cancel(gen.id); err != nil {
		t.Fatal(err)
	}
	until("Stop to end the reply", func(g *generation) bool { return g.final != nil }, gen)
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(sid)
	reply := s.Messages[len(s.Messages)-1]
	h.mu.Lock()
	cancels = slices.Clone(h.cancels)
	h.mu.Unlock()
	// The reply is kept as stopped, saying its edits didn't go in: it was kept as a finished reply of
	// raw edits, with no note, as if they had (Dec 4).
	if len(cancels) != 1 || reply.Content != headline || reply.PageCheck != nil || reply.Status != "cancelled" ||
		!strings.Contains(reply.Note, "Stopped before its edits went into the page, so the page stays as it was.") {
		t.Fatalf("Stop as the step finished: cancels %v, played %v, status %q, %q\n%s", cancels, reply.PageCheck != nil, reply.Status, reply.Note, reply.Content)
	}
}

// Edits that don't fit, in a chat whose model can't hold a whole page: asking for one would
// only be cut off too, so the page stays as it was and the note says why.
func TestNoWholePageWhenTheWindowCantHoldOne(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", "/no/chrome/here")
	o := newEditOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	req := chatReq{Model: "qwen3:14b", Here: true}
	w, _ := a.chatWindow(req)
	if w == 0 {
		t.Skip("no window known for the model")
	}
	big := strings.Replace(editTestPage, "</head>", "<!-- "+strings.Repeat("notes on the game ", w/5)+"-->\n</head>", 1)
	o.answer("Here it is.\n\n```html\n" + big + "\n```")
	req.Message = "make a little game"
	gen, err := a.gens.Start(req)
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	missed := "<<<<<<< FIND\n<h2>Nope</h2>\n=======\n<h2>Yes</h2>\n>>>>>>> END"
	o.answer(missed, "```html\n"+big+"\n```")
	before := o.count()
	req.SessionID, req.Message, req.Edits = gen.sessionID, "Change the heading", true
	gen, err = a.gens.Start(req)
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	user, reply := s.Messages[len(s.Messages)-2], s.Messages[len(s.Messages)-1]
	if o.count() != before+1 || reply.Content != missed || reply.Edits != "" || user.EditLine != pageEditAsk ||
		!strings.Contains(reply.Note, "A whole page wouldn't fit either") || strings.Contains(reply.Note, "Ask it to go on") {
		t.Fatalf("%d requests, %q, %q", o.count()-before, reply.Note, user.EditLine)
	}
	// A page beside an edit in another form is taken there, as it was before such edits asked for
	// the whole page: with none to ask for, it was kept as edits that didn't fit, under a note saying
	// the page stayed as it was, and became the page all the same (Dec 4).
	about := strings.Replace(big, "<h1>Catch the stars</h1>", "<h1>About</h1>", 1)
	o.answer("<<<<<<< SEARCH\n<a href=\"#help\">Help</a>\n=======\n<a href=\"about.html\">About</a>\n>>>>>>> REPLACE\n\n```html\n" + about + "\n```")
	before = o.count()
	req.Message = "Add an about page"
	if gen, err = a.gens.Start(req); err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ = a.sessions.Get(gen.sessionID)
	if reply = s.Messages[len(s.Messages)-1]; o.count() != before+1 || !strings.Contains(reply.Note, "It wrote the whole page out instead of edits.") || strings.Contains(reply.Note, "stays as it was") {
		t.Fatalf("a page beside another form, with no room for a whole page: %d requests, %q", o.count()-before, reply.Note)
	}
}

// A change to a page whose chat, with room for writing the page again, is more than its model's window
// holds: the chat goes with room for edits, or, when that's too much too, only the page and the
// message; and the whole page, when it's needed, is asked for with only the page. A computer of the
// network turned such a repair down (Dec 25), though the edits it was to give are short.
func TestABigPageIsChangedInASmallWindow(t *testing.T) {
	c := newEditChat(t)
	w, _ := c.a.chatWindow(chatReq{Model: "qwen3:14b", Here: true})
	if w < 16384 {
		t.Skip("no window known for the model, or a small one:", w)
	}
	filler := func(share float64) string { return strings.Repeat("notes on the game ", int(share*float64(w))/6) } // that much of the window
	page := func(share float64) string {
		return strings.Replace(editTestPage, "</head>", "<!-- "+filler(share)+"-->\n</head>", 1)
	}
	missed := "<<<<<<< FIND\n  <h2>Nope</h2>\n=======\n  <h2>Yes</h2>\n>>>>>>> END"
	headline := "<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END"
	const little = "too few for this whole chat, so only the page and this message went to it."
	for _, x := range []struct {
		name        string
		page, words float64 // how much of the window the page takes, and the words before it
		answers     []string
		chat        []bool // which of the requests hold the chat
		note        string
	}{
		{"all of it fits", .3, .1, []string{missed, "page"}, []bool{true, true}, "asked for the whole page."},
		{"room for edits, not for the page", .6, 0, []string{headline}, []bool{true}, "Chimera put its 1 edit into the page"},
		{"nor for the page alone", .6, 0, []string{missed}, []bool{true}, "A whole page wouldn't fit either: it would need about"},
		{"the page fits alone", .4, .3, []string{missed, "page"}, []bool{true, false}, "asked for the whole page."},
		{"the chat is too long", .3, .65, []string{headline}, []bool{false}, little},
		{"the chat is too long, and the edits miss", .3, .65, []string{missed, "page"}, []bool{false, false}, little},
	} {
		t.Run(x.name, func(t *testing.T) {
			c := newEditChat(t)
			was := page(x.page)
			now := strings.Replace(was, "Catch the stars", "Catch them all", 1)
			c.o.answer(filler(x.words) + "\n\n```html\n" + was + "\n```")
			c.ask(chatReq{Message: "make a little game"})
			for _, a := range x.answers {
				if a == "page" {
					a = "```html\n" + now + "\n```"
				}
				c.o.answer(a)
			}
			before := c.o.count()
			_, reply := c.ask(chatReq{Message: "Change the headline", Edits: true})
			if n := c.o.count() - before; n != len(x.chat) {
				t.Fatalf("asked %d times, not %d: %q", n, len(x.chat), reply.Note)
			}
			sent, _ := c.o.requests(len(x.chat))
			for i, chat := range x.chat {
				last := sent[i][len(sent[i])-1].Content
				if (len(sent[i]) == 4) != chat || !chat && len(sent[i]) != 2 || strings.Count(last, "<h1>Catch the stars</h1>") != map[bool]int{false: 1}[chat] || !strings.Contains(last, "Change the headline") {
					t.Fatalf("request %d: %d messages, the last of %d characters", i+1, len(sent[i]), len(last))
				}
			}
			if p, _ := pageInReply(reply.Content); !strings.Contains(reply.Note, x.note) || (strings.Contains(reply.Note, little) != (x.note == little)) || (p == now) == strings.Contains(x.note, "wouldn't fit") {
				t.Fatalf("%q\nthe page changed: %v", reply.Note, p == now)
			}
		})
	}
	// What a computer of the network is asked for: never more than its model holds, if edits fit.
	for _, x := range []struct {
		page, words, need float64 // of the window, but for the few tokens around them
		alone             bool
	}{{.3, .1, .7, false}, {.6, 0, 1, false}, {.4, .3, 1, false}, {.3, .65, .6, true}, {.45, .5, .9, true}, {.55, .45, 1, true}, {1.1, 0, 2.2, false}} {
		p := page(x.page)
		h := []ChatMessage{{Role: "user", Content: "make a little game"}, {Role: "assistant", Content: filler(x.words) + "\n\n```html\n" + p + "\n```"}, {Role: "user", Content: "Change the headline"}}
		gen := &generation{edit: &pageEditJob{base: p, alone: historyTokens(pageAlone(h, p)) + 2048 + estimateTokens(p)}}
		got, need := c.a.gens.fitEdits(gen, chatReq{Model: "qwen3:14b", Here: true}, h, historyTokens(h)+2048+estimateTokens(p), 0)
		if most := int(x.need*float64(w)) + 4096; need > most || need < most-4096 && need != w || x.need <= 1 && need > w || (len(got) == 1) != x.alone {
			t.Errorf("page %.2f, words %.2f: %d messages, room for %d of %d", x.page, x.words, len(got), need, w)
		}
	}
}

// End to end, the review's chat: snake.html, then tetris.html in a file of its own, a change to
// tetris that goes in as edits, then a message about the snake game. The snake page goes whole
// with it, as it did before edits; the older tetris goes as a line, and the edited one after it.
func TestAChangeToOnePageLeavesTheOtherWhole(t *testing.T) {
	c := newEditChat(t)
	snake := strings.NewReplacer("Star Dodger", "Snake", "Catch the stars", "Eat the apples").Replace(editTestPage)
	tetris := strings.NewReplacer("Star Dodger", "Tetris", "Catch the stars", "Stack the blocks").Replace(editTestPage)
	c.o.answer("Snake.\n\n**snake.html**\n\n```html\n" + snake + "\n```")
	c.ask(chatReq{Message: "make a snake game"})
	c.o.answer("Tetris.\n\n**tetris.html**\n\n```html\n" + tetris + "\n```")
	c.ask(chatReq{Message: "now make a separate tetris game in its own file"})
	c.o.answer("Headline changed.\n\n<<<<<<< FIND\n  <h1>Stack the blocks</h1>\n=======\n  <h1>Stack them all</h1>\n>>>>>>> END")
	_, reply := c.ask(chatReq{Message: "Change the headline to Stack them all", Edits: true})
	edited := strings.Replace(tetris, "Stack the blocks", "Stack them all", 1)
	if p, _ := pageInReply(reply.Content); p != edited || reply.Edits == "" {
		t.Fatalf("the change to tetris: %q\n%s", reply.Note, reply.Content)
	}
	sent, _ := c.o.requests(1)
	if h := sent[0]; h[len(h)-2].Content != "Tetris.\n\n**tetris.html**\n\n```html\n"+tetris+"\n```" || h[len(h)-4].Content != "Snake.\n\n**snake.html**\n\n```html\n"+snake+"\n```" {
		t.Fatalf("the request for edits to tetris:\n%s\n---\n%s", h[len(h)-4].Content, h[len(h)-2].Content)
	}
	c.o.answer("ok")
	c.ask(chatReq{Message: "now add a high score to the snake game and send snake.html again"})
	sent, _ = c.o.requests(1)
	h := sent[0]
	if h[len(h)-6].Content != "Snake.\n\n**snake.html**\n\n```html\n"+snake+"\n```" || h[len(h)-4].Content != "Tetris.\n\n**tetris.html**\n\n"+pageGone ||
		!strings.Contains(h[len(h)-1].Content, pageNowHead+"\n\n```html\n"+edited+"\n```") {
		t.Fatalf("the message about the snake game:\n%s\n---\n%s\n---\n%s", h[len(h)-6].Content, h[len(h)-4].Content, h[len(h)-1].Content)
	}
}

// In a chat with another page sent whole, edits sent all the same for a message typed as usual
// don't say which page they're for, and the message isn't read: they're kept out, and the whole
// page is asked for. A change typed about snake.html, after one to tetris.html, went into tetris,
// which was played and became the page as it stands now, and snake stayed as it was (Dec 4).
func TestEditsSentAnywayInAChatWithAnotherPageAskForTheWholePage(t *testing.T) {
	c := newEditChat(t)
	snake := strings.NewReplacer("Star Dodger", "Snake", "Catch the stars", "Eat the apples").Replace(editTestPage)
	tetris := strings.NewReplacer("Star Dodger", "Tetris", "Catch the stars", "Stack the blocks").Replace(editTestPage)
	c.o.answer("Snake.\n\n**snake.html**\n\n```html\n" + snake + "\n```")
	c.ask(chatReq{Message: "make a snake game"})
	c.o.answer("Tetris.\n\n**tetris.html**\n\n```html\n" + tetris + "\n```")
	c.ask(chatReq{Message: "now make a separate tetris game in its own file"})
	c.o.answer("Headline.\n\n<<<<<<< FIND\n  <h1>Stack the blocks</h1>\n=======\n  <h1>Stack them all</h1>\n>>>>>>> END")
	if _, r := c.ask(chatReq{Message: "Change the headline to Stack them all", Edits: true}); r.Edits == "" {
		t.Fatalf("the change to tetris didn't go in: %q", r.Note)
	}
	blue := "Snake hazards are blue now.\n\n<<<<<<< FIND\n    const COLORS = { hazard: \"#f55\", star: \"#fc3\" };\n=======\n    const COLORS = { hazard: \"#36f\", star: \"#fc3\" };\n>>>>>>> END"
	blueSnake := strings.Replace(snake, `hazard: "#f55"`, `hazard: "#36f"`, 1)
	c.o.answer(blue, "Blue.\n\n**snake.html**\n\n```html\n"+blueSnake+"\n```")
	before := c.o.count()
	_, reply := c.ask(chatReq{Message: "in the snake game, make the hazards blue"})
	sent, _ := c.o.requests(1)
	if p, _ := pageInReply(reply.Content); p != blueSnake || c.o.count() != before+2 || reply.EditsFailed != blue || reply.Edits != "" ||
		!strings.HasSuffix(sent[0][len(sent[0])-1].Content, pageWholeAsk) || !strings.Contains(reply.Note, "another page") {
		t.Fatalf("%d requests, failed %v, %q\n%s", c.o.count()-before, reply.EditsFailed == blue, reply.Note, reply.Content)
	}
}

// Ask it to fix that's message, sent from wherever, is about the page whose play found the problems it
// lists. When that isn't the page a change goes into, it asks for the whole page, as before edits:
// its edits went into the newest page, which was played and shown as fixed, and the page that broke
// stayed as it was (Dec 4). So it does when no kept play found them and the chat has another page.
func TestAFixForAnOlderPageAsksForTheWholePage(t *testing.T) {
	snake := strings.NewReplacer("Star Dodger", "Snake", "Catch the stars", "Eat the apples").Replace(editTestPage)
	tetris := strings.NewReplacer("Star Dodger", "Tetris", "Catch the stars", "Stack the blocks").Replace(editTestPage)
	problem := "script error: Uncaught ReferenceError: COLOURS is not defined (the page, line 27, column 23)"
	fix := pageFixAsk + " Chimera played it in a hidden Chrome (pressed keys) and found:\n- " + problem + "\n\nFix that."
	broke := &PageCheck{Problems: []string{problem}, Played: "pressed keys"}
	ran := &PageCheck{OK: true, Played: "pressed keys"}
	for _, c := range []struct {
		name              string
		snakePC, tetrisPC *PageCheck
		pages             int // 1: tetris alone
		edits             bool
	}{
		{"under the older page", broke, ran, 2, false},
		{"under the newest page", ran, broke, 2, true},
		{"no kept play, another page", nil, nil, 2, false},
		{"no kept play, one page", nil, nil, 1, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			cc := newEditChat(t)
			s := cc.a.sessions.New()
			s.Messages = []SessionMessage{{Role: "user", Content: "make a snake game"},
				{Role: "assistant", Content: "Snake.\n\n**snake.html**\n\n```html\n" + snake + "\n```", PageCheck: c.snakePC},
				{Role: "user", Content: "now a separate tetris game"},
				{Role: "assistant", Content: "Tetris.\n\n**tetris.html**\n\n```html\n" + tetris + "\n```", PageCheck: c.tetrisPC}}
			if c.pages == 1 {
				s.Messages = s.Messages[2:]
			}
			if err := cc.a.sessions.Save(s); err != nil {
				t.Fatal(err)
			}
			cc.sid = s.ID
			cc.o.answer("Fixed.\n\n<<<<<<< FIND\n      ctx.fillStyle = COLOURS.hazard;\n=======\n      ctx.fillStyle = COLORS.hazard;\n>>>>>>> END")
			user, reply := cc.ask(chatReq{Message: fix})
			sent, _ := cc.o.requests(1)
			last := sent[0][len(sent[0])-1].Content
			if c.edits && (user.EditLine != pageEditAsk || reply.Edits == "") {
				t.Fatalf("asks for edits to the newest page: %q, %q", user.EditLine, reply.Note)
			}
			if !c.edits && (user.EditLine != pageWholeAsk || !strings.HasSuffix(last, "Fix that.\n\n"+pageWholeAsk) || reply.Edits != "") {
				t.Fatalf("asks for the whole page: %q, edits %v\n%s", user.EditLine, reply.Edits != "", last)
			}
		})
	}
}

// Ask it to fix that's message as the version before edits wrote it asks for the whole page in
// its own words: from a chat saved then, or a tab not reloaded since, it goes as it is, with the
// thinking picked. It went as a request for edits too, after its own "send the whole page again",
// with thinking off; the whole page that came back was kept asking for the whole page twice, and
// said to be written "instead of edits" (the review, Dec 3).
func TestAFixAskingForTheWholePageGoesAsItIs(t *testing.T) {
	found := pageFixAsk + " Chimera played it in a hidden Chrome (pressed keys) and found:\n- console error: the whole page failed to send its score\n\n"
	// A sentence that asks for the whole page to be sent, in other words too. Any line that named the
	// whole page after send, give or show counted, so these went with no line at all, and those that
	// asked in other words went asking for edits after them (Dec 4).
	for text, want := range map[string]bool{
		found + fixWholeAsk: true,
		found + "Fix that and send the whole page again, as one HTML file.\n":                 true,
		found + "Fix that and send the whole page again, as one HTML file. Keep the colours.": true,
		found + "Fix that.\n\nThen rewrite the whole page.":                                   true,
		found + "Fix that.\n\nSend the whole page again.":                                     true,
		found + "Fix that and send the whole fixed page again.":                               true,
		found + "Fix that and send the full page again.":                                      true,
		found + "Fix that and send the entire page again, as one HTML file.":                  true,
		found + "Fix that, and send me the whole page, not edits.":                            true,
		found + "Fix that.": false, // a problem that says "whole page" isn't asking
		found + "Fix that, and keep the whole page dark.":                 false,
		found + "Fix that, and give the whole page a dark background.":    false,
		found + "Fix that, and make the menu show on the whole page.":     false,
		found + "Fix that and return the score to the whole page header.": false,
		found + "Fix that. Don't send the whole page, just the edits.":    false,
		found + "Fix that, and don't send the whole page.":                false,
		"Send the whole page again.":                                      false, // not Ask it to fix that's
		// Asked as people ask, and not to when it says so (Dec 4).
		found + "Fix that. Can you send the whole page again?":                    true,
		found + "Fix that. Could you rewrite the full page?":                      true,
		found + "Fix that. Please rewrite the entire page from scratch.":          true,
		found + "Fix that. Send the whole page again with the fix.":               true,
		found + "Fix that. Send the whole page, please.":                          true,
		found + "Fix that. I need the whole page back.":                           true,
		found + "Fix that. Rewrite the whole thing.":                              true,
		found + "Fix that. Don't worry about the style, send the whole page.":     true,
		found + "Fix that. Do not, under any circumstances, send the whole page.": false,
		found + "Fix that. And whatever you do, never send the whole page.":       false,
		found + "Fix that. Make the canvas fill the whole page.":                  false,
		found + "Fix that. Also, show the whole page in dark mode.":               false,
		found + "Fix that. Then show the full page title in the header.":          false,
	} {
		if fixAsksWholePage(text) != want {
			t.Errorf("asks for the whole page: %v\n%s", !want, text)
		}
	}
	c := newEditChat(t)
	oldFix := pageFixAsk + " Chimera played it in a hidden Chrome (pressed keys) and found:\n- script error: Uncaught ReferenceError: COLOURS is not defined (the page, line 27, column 23)\n\nFix that and send the whole page again, as one HTML file."
	fixed := strings.Replace(editTestPage, "COLOURS.hazard", "COLORS.hazard", 1)
	s := c.a.sessions.New()
	s.Messages = []SessionMessage{{Role: "user", Content: "make a little game"}, {Role: "assistant", Content: "Here it is.\n\n```html\n" + editTestPage + "\n```"},
		{Role: "user", Content: oldFix}, {Role: "assistant", Content: "Fixed.\n\n```html\n" + fixed + "\n```"}}
	if err := c.a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	c.sid = s.ID
	asItIs := func(what string, user, reply SessionMessage) {
		t.Helper()
		sent, think := c.o.requests(1)
		if last := sent[0][len(sent[0])-1].Content; last != oldFix || think[0] != nil || user.EditLine != "" || reply.ThinkLevel != "" || reply.Edits != "" ||
			strings.Contains(reply.Note, "instead of edits") {
			t.Fatalf("%s: think %v, edit line %q, %q\n%s", what, think[0], user.EditLine, reply.Note, last)
		}
	}
	// Written again, with Thinking on, as a chat saved before edits has it.
	c.o.answer("Fixed again.\n\n```html\n" + fixed + "\n```")
	user, reply := c.ask(chatReq{Regenerate: true, Thinking: "on"})
	asItIs("written again", user, reply)
	// Sent from a tab not reloaded since edits came in.
	c.o.answer("Fixed.\n\n```html\n" + fixed + "\n```")
	user, reply = c.ask(chatReq{Message: oldFix, Thinking: "on"})
	asItIs("from an old tab", user, reply)
	// One that an earlier build of edits kept as a request for edits is written again as it is too.
	s, _ = c.a.sessions.Get(c.sid)
	s.Messages[len(s.Messages)-2].EditLine = pageEditAsk
	if err := c.a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	c.o.answer("Fixed.\n\n```html\n" + fixed + "\n```")
	user, reply = c.ask(chatReq{Regenerate: true, Thinking: "on"})
	asItIs("kept asking for edits", user, reply)
	// Later turns send it once, as it was written.
	c.o.answer("You're welcome.")
	c.ask(chatReq{Message: "thanks"})
	sent, _ := c.o.requests(1)
	if h := sent[0]; h[len(h)-3].Content != oldFix {
		t.Fatalf("later turns send the old fix as:\n%s", h[len(h)-3].Content)
	}
	// Ask it to fix that's own words now still ask for edits.
	c.o.answer("<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END")
	user, _ = c.ask(chatReq{Message: strings.TrimSuffix(oldFix, " and send the whole page again, as one HTML file.") + "."})
	if user.EditLine != pageEditAsk {
		t.Fatalf("Ask it to fix that's own words: %q", user.EditLine)
	}
}

// Ask it to fix that's message asks an engine and a long task for the whole page: neither answers
// with edits, and their replies aren't put into the page. Its words leave that to Chimera now
// ("Fix that."), and only a chat model was sent the line, so an engine or a long task was asked for
// no page at all (the review, Dec 3). Later turns send an engine the line as it went, and never one
// asking for edits: an engine is sent each reply as the chat shows it, with the whole page.
func TestAFixAsksAnEngineAndALongTaskForTheWholePage(t *testing.T) {
	c := newEditChat(t)
	logPath := filepath.Join(c.a.dataDir, "requests.jsonl")
	c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	c.o.answer("<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END")
	if _, reply := c.ask(chatReq{Message: "Change the headline", Edits: true}); reply.Edits == "" {
		t.Fatalf("the change didn't go in: %q", reply.Note)
	}
	fix := pageFixAsk + " Chimera played it in a hidden Chrome (pressed keys) and found:\n- script error: Uncaught ReferenceError: COLOURS is not defined (the page, line 27, column 23)\n\nFix that."
	oldFix := strings.TrimSuffix(fix, ".") + " and send the whole page again, as one HTML file."
	toEngine := func(req chatReq) (SessionMessage, []string) {
		t.Helper()
		req.SessionID, req.Model = c.sid, "engine:fake"
		gen, err := c.a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, c.a, gen)
		s, _ := c.a.sessions.Get(c.sid)
		var sent []string
		for _, m := range lastRequest(t, logPath)["messages"].([]any) {
			if mm := m.(map[string]any); mm["role"] == "user" {
				sent = append(sent, asSent(mm["content"].(string)))
			}
		}
		return s.Messages[len(s.Messages)-2], sent
	}
	user, sent := toEngine(chatReq{Message: fix})
	if user.EditLine != pageWholeAsk || sent[len(sent)-1] != fix+"\n\n"+pageWholeAsk {
		t.Fatalf("the fix sent to an engine: %q\n%s", user.EditLine, sent[len(sent)-1])
	}
	_, sent = toEngine(chatReq{Message: "thanks"})
	if sent[len(sent)-2] != fix+"\n\n"+pageWholeAsk || sent[len(sent)-3] != "Change the headline" {
		t.Fatalf("an engine's later turn sends:\n%s\n---\n%s", sent[len(sent)-3], sent[len(sent)-2])
	}
	// Change it sent to an engine asks for the whole page too; old words go as they are.
	if user, sent = toEngine(chatReq{Message: "Make the stars green", Edits: true}); user.EditLine != pageWholeAsk || sent[len(sent)-1] != "Make the stars green\n\n"+pageWholeAsk {
		t.Fatalf("Change it sent to an engine: %q\n%s", user.EditLine, sent[len(sent)-1])
	}
	if user, sent = toEngine(chatReq{Message: oldFix}); user.EditLine != "" || sent[len(sent)-1] != oldFix {
		t.Fatalf("the fix in old words sent to an engine: %q\n%s", user.EditLine, sent[len(sent)-1])
	}

	// A long task: the message keeps its words, and the task is asked for the whole page.
	task := func(goal string) (SessionMessage, string) {
		t.Helper()
		run, err := c.a.tasks.Start(taskReq{SessionID: c.sid, Goal: goal})
		if err != nil {
			t.Fatal(err)
		}
		run.cancel() // what it's asked is all this needs
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			run.mu.Lock()
			done, asked := run.finished, run.rec.Goal
			run.mu.Unlock()
			s, _ := c.a.sessions.Get(c.sid)
			if n := len(s.Messages); done && s.Messages[n-1].Status != "pending" {
				return s.Messages[n-2], asked
			}
			if time.Now().After(end) {
				t.Fatal("the task never finished")
			}
		}
	}
	if user, asked := task(fix); user.Content != fix || user.EditLine != pageWholeAsk || asked != fix+"\n\n"+pageWholeAsk {
		t.Fatalf("the fix as a long task: %q\n%s", user.EditLine, asked)
	}
	if user, asked := task(oldFix); user.EditLine != "" || asked != oldFix {
		t.Fatalf("the fix in old words as a long task: %q\n%s", user.EditLine, asked)
	}
	if user, asked := task("make a racing game"); user.EditLine != "" || asked != "make a racing game" {
		t.Fatalf("a long task: %q\n%s", user.EditLine, asked)
	}
}

// Its files looked at first, Ask it to fix that's message still asks an engine for the whole page:
// the message is put together again with what they show, and the line went missing there.
func TestAFixWithFilesAsksAnEngineForTheWholePage(t *testing.T) {
	a, logPath, _, up := prepApp(t)
	fix := pageFixAsk + " Chimera played it in a hidden Chrome (pressed keys) and found:\n- the logo doesn't show\n\nFix that."
	gen, err := a.gens.Start(chatReq{Message: fix, Model: "engine:fake", Thinking: "off", Turntables: new(bool), WebGLB: new(bool),
		Attachments: []chatAttachment{up("logo.png", pngOf(t, logoOn(60, 30, color.NRGBA{255, 255, 255, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	m := s.Messages[0]
	msgs := lastRequest(t, logPath)["messages"].([]any)
	if got := asSent(msgs[len(msgs)-1].(map[string]any)["content"].(string)); m.EditLine != pageWholeAsk || len(m.Attached) != 1 || m.Attached[0].Shows == "" ||
		got != withFilesNote(fix, m.FilesNote)+"\n\n"+pageWholeAsk {
		t.Fatalf("the engine got (edit line %q):\n%s", m.EditLine, got)
	}
}

// A message typed as usual after edits asks for the whole page if its reply changes the page, and
// edits it sends all the same go into the page, as Change it's do. It went with the model's own
// edits before it and the page after it, and nothing asking for the whole page; a model that copied
// their form had its edits kept as written: the page didn't change, nothing was played or said, and
// the next change went into the page without them (the review, Dec 3). Its words are never taken
// for a request for edits: it keeps the thinking picked, and so does Write again.
func TestAMessageTypedAfterEditsAsksForTheWholePage(t *testing.T) {
	c := newEditChat(t)
	c.o.answer("Here it is.\n\n**game.html**\n\n```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	green := "The stars are green now.\n\n<<<<<<< FIND\n    const COLORS = { hazard: \"#f55\", star: \"#fc3\" };\n=======\n    const COLORS = { hazard: \"#f55\", star: \"#3c6\" };\n>>>>>>> END"
	c.o.answer(green)
	c.ask(chatReq{Message: "make the stars green", Edits: true})
	greened := strings.Replace(editTestPage, `star: "#fc3"`, `star: "#3c6"`, 1)

	// Typed, and answered with edits, as the model's own last reply was.
	typed := "add a line under the headline saying press P to pause"
	pause := "Added the line.\n\n<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch the stars</h1>\n  <p>Press P to pause</p>\n>>>>>>> END"
	paused := strings.Replace(greened, "<h1>Catch the stars</h1>", "<h1>Catch the stars</h1>\n  <p>Press P to pause</p>", 1)
	c.o.answer(pause)
	before := c.o.count()
	user, reply := c.ask(chatReq{Message: typed, Thinking: "on"})
	sent, think := c.o.requests(1)
	if last := sent[0][len(sent[0])-1].Content; user.EditLine != pageTypedAsk || think[0] != nil ||
		last != typed+"\n\n"+pageNowHead+"\n\n```html\n"+greened+"\n```\n\n"+pageTypedAsk {
		t.Fatalf("the typed message: %q, think %v\n%s", user.EditLine, think[0], last)
	}
	if p, _ := pageInReply(reply.Content); p != paused || reply.Content != "Added the line.\n\n**game.html**\n\n```html\n"+paused+"\n```" ||
		reply.Edits != pause || reply.PageCheck == nil || reply.ThinkLevel != "" || c.o.count() != before+1 || !strings.Contains(reply.Note, "Chimera put its 1 edit into the page") {
		t.Fatalf("its edits: %d requests, played %v, %q\n%s", c.o.count()-before, reply.PageCheck != nil, reply.Note, reply.Content)
	}

	// Later turns send that reply as the chat shows it, with the whole page, as its message asked,
	// and the page isn't sent again after the newest message. Words alone are kept as they are.
	c.o.answer("You're welcome.")
	before = c.o.count()
	user, reply = c.ask(chatReq{Message: "thanks"})
	sent, _ = c.o.requests(1)
	h := sent[0]
	if h[len(h)-1].Content != "thanks\n\n"+pageTypedAsk || h[len(h)-2].Content != "Added the line.\n\n**game.html**\n\n```html\n"+paused+"\n```" ||
		h[len(h)-3].Content != typed+"\n\n"+pageTypedAsk || h[len(h)-4].Content != green || !strings.HasSuffix(h[len(h)-6].Content, pageGoneLater) {
		t.Fatalf("the next request:\n%s\n---\n%s\n---\n%s\n---\n%s", h[len(h)-4].Content, h[len(h)-3].Content, h[len(h)-2].Content, h[len(h)-1].Content)
	}
	if reply.Content != "You're welcome." || reply.Edits != "" || reply.PageCheck != nil || reply.Note != "" || c.o.count() != before+1 {
		t.Fatalf("words alone: %d requests, %q\n%s", c.o.count()-before, reply.Note, reply.Content)
	}
	// Written again, it's still a message typed as usual.
	c.o.answer("Glad to help.")
	if user, reply = c.ask(chatReq{Regenerate: true, Thinking: "on"}); user.EditLine != pageTypedAsk || reply.ThinkLevel != "" {
		t.Fatalf("written again: %q %q", user.EditLine, reply.ThinkLevel)
	}
	if _, think = c.o.requests(1); think[0] != nil {
		t.Fatalf("written again, think %v", think[0])
	}

	// The next change goes into the page with the line.
	c.o.answer("<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END")
	_, reply = c.ask(chatReq{Message: "Rename the title", Edits: true})
	titled := strings.Replace(paused, "Star Dodger", "Comet Catcher", 1)
	if p, _ := pageInReply(reply.Content); p != titled {
		t.Fatalf("the next change: %s", reply.Content)
	}

	// Typed edits that don't fit: the page stays, and the whole page is asked for in the same reply.
	missed := "<<<<<<< FIND\n  <h2>Nope</h2>\n=======\n  <h2>Yes</h2>\n>>>>>>> END"
	blue := strings.Replace(titled, `star: "#3c6"`, `star: "#36f"`, 1)
	c.o.answer(missed, "Blue.\n\n```html\n"+blue+"\n```")
	before = c.o.count()
	user, reply = c.ask(chatReq{Message: "make the stars blue"})
	sent, _ = c.o.requests(2)
	if c.o.count() != before+2 || !strings.HasSuffix(sent[0][len(sent[0])-1].Content, pageTypedAsk) ||
		sent[1][len(sent[1])-1].Content != strings.TrimSuffix(sent[0][len(sent[0])-1].Content, pageTypedAsk)+pageWholeAsk {
		t.Fatalf("%d requests; the second:\n%s", c.o.count()-before, sent[1][len(sent[1])-1].Content)
	}
	if p, _ := pageInReply(reply.Content); p != blue || reply.EditsFailed != missed || reply.Edits != "" || user.EditLine != pageTypedAsk ||
		!strings.Contains(reply.Note, "Its edits didn't fit the page") {
		t.Fatalf("typed edits that didn't fit: %q %q\n%s", user.EditLine, reply.Note, reply.Content)
	}
	// A whole page, as asked, is taken as it is.
	c.o.answer("Bigger.\n\n```html\n" + blue + "\n```")
	before = c.o.count()
	if _, reply = c.ask(chatReq{Message: "make the title bigger"}); reply.Edits != "" || reply.Note != "" || c.o.count() != before+1 || reply.Content != "Bigger.\n\n```html\n"+blue+"\n```" {
		t.Fatalf("a whole page: %q\n%s", reply.Note, reply.Content)
	}
}

// A chat whose model was shown its own edits, though none of them went in, is a chat with edits: a
// message typed after it asks for the whole page, and edits sent for it all the same go in. Only a
// reply whose edits went in counted, so after a change whose edits didn't fit, and whose edits
// sent for the whole page didn't fit either, the next typed message went with no line, and edits
// sent for it were kept as written (Dec 4).
func TestATypedMessageAfterEditsThatNeverWentIn(t *testing.T) {
	c := newEditChat(t)
	c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	missed := "<<<<<<< FIND\n  <h2>Nope</h2>\n=======\n  <h2>Yes</h2>\n>>>>>>> END"
	c.o.answer(missed, missed, missed) // for the edits, the whole page, and the page once more with nothing around it
	if _, reply := c.ask(chatReq{Message: "Add a subheading", Edits: true}); reply.Content != missed || reply.Edits != "" {
		t.Fatalf("the edits that never went in: %q\n%s", reply.Note, reply.Content)
	}
	headline := "Done.\n\n<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END"
	c.o.answer(headline)
	user, reply := c.ask(chatReq{Message: "make the headline Catch them all"})
	sent, _ := c.o.requests(1)
	if last := sent[0][len(sent[0])-1].Content; user.EditLine != pageTypedAsk || !strings.HasSuffix(last, pageTypedAsk) {
		t.Fatalf("the typed message went with %q:\n%s", user.EditLine, last)
	}
	if p, _ := pageInReply(reply.Content); p != strings.Replace(editTestPage, "Catch the stars", "Catch them all", 1) || reply.Edits != headline || reply.PageCheck == nil {
		t.Fatalf("its edits: played %v, %q\n%s", reply.PageCheck != nil, reply.Note, reply.Content)
	}
}

// A message typed as usual after edits, answered with a page for another file and edits to the
// page as it stands now: the edits go in, and the other page stays beside it. The edits were left
// out, as the reply held a page, and the next change went into the other page (Dec 4).
func TestATypedMessageAnsweredWithAnotherPageAndEdits(t *testing.T) {
	about := "<!doctype html>\n<html><head><title>About</title></head><body><h1>About us</h1><p>We make games.</p></body></html>"
	c := newEditChat(t)
	c.o.answer("Here it is.\n\n**index.html**\n\n```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	c.o.answer("<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END")
	c.ask(chatReq{Message: "Rename it Comet Catcher", Edits: true})
	link := "<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch the stars</h1>\n  <a href=\"about.html\">About</a>\n>>>>>>> END"
	raw := "Added an about page:\n\n**about.html**\n\n```html\n" + about + "\n```\n\nAnd a link to it:\n\n" + link
	c.o.answer(raw)
	_, reply := c.ask(chatReq{Message: "add an about page and link it under the headline"})
	want := strings.Replace(strings.Replace(editTestPage, "Star Dodger", "Comet Catcher", 1), "  <h1>Catch the stars</h1>", "  <h1>Catch the stars</h1>\n  <a href=\"about.html\">About</a>", 1)
	s, _ := c.a.sessions.Get(c.sid)
	if now := newestPage(s.Messages); now.Page != want || reply.Edits != raw || !strings.Contains(reply.Content, "**about.html**\n\n```html\n"+about+"\n```") ||
		!strings.Contains(reply.Note, "Chimera put its 1 edit into the page") {
		t.Fatalf("the newest page is the edited one: %v; %q\n%s", now.Page == want, reply.Note, reply.Content)
	}
}

// Edits in a form Chimera can't read, sent for a message typed as usual after edits, are no page
// either: as for Change it, the page stays as it was and the whole page is asked for. A reply in
// another form was kept as written, with no page and nothing said (Dec 4).
func TestEditsInAnotherFormForATypedMessageAskForTheWholePage(t *testing.T) {
	headline := "  <h1>Catch the stars</h1>\n=======\n  <h1>Catch the stars</h1>\n  <p>Press P to pause</p>\n"
	for _, c := range []struct{ name, reply, line string }{
		{"OLD and NEW", "Added the line.\n\n<<<<<<< OLD\n" + headline + ">>>>>>> NEW", "<<<<<<< OLD"},
		{"HEAD and updated", "Added the line.\n\n<<<<<<< HEAD\n" + headline + ">>>>>>> updated", "<<<<<<< HEAD"},
		{"quoted", "Added the line.\n\n> <<<<<<< FIND\n> " + strings.ReplaceAll(strings.TrimSuffix(headline, "\n"), "\n", "\n> ") + "\n> >>>>>>> END", "> <<<<<<< FIND"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cc := newEditChat(t)
			cc.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
			cc.ask(chatReq{Message: "make a little game"})
			cc.o.answer("<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END")
			cc.ask(chatReq{Message: "Rename it Comet Catcher", Edits: true})
			paused := strings.Replace(strings.Replace(editTestPage, "Star Dodger", "Comet Catcher", 1), "<h1>Catch the stars</h1>", "<h1>Catch the stars</h1>\n  <p>Press P to pause</p>", 1)
			cc.o.answer(c.reply, "Added.\n\n```html\n"+paused+"\n```")
			before := cc.o.count()
			_, reply := cc.ask(chatReq{Message: "add a line under the headline saying press P to pause"})
			if p, _ := pageInReply(reply.Content); p != paused || cc.o.count() != before+2 || reply.EditsFailed != c.reply ||
				!strings.Contains(reply.Note, "isn't in the form asked for: "+inlineCode(c.line)) {
				t.Fatalf("%d requests, failed %v, %q\n%s", cc.o.count()-before, reply.EditsFailed == c.reply, reply.Note, reply.Content)
			}
		})
	}
}

// Chimera's own message after things a reply asked for were made asks for the whole game; edits
// sent for it all the same go into the page as it stands now, and it's played, instead of being kept
// as written (the review, Dec 3).
func TestEditsForChimerasOwnMessageGoIn(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // the chat's folder, for what's made
	c := newEditChat(t)
	dir := writeTestSkill(t, c.a.skills.dir, "duel", "Duel starter.", "duel, fight", testSkillPage, "")
	md, _ := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(strings.Replace(string(md), "metadata:\n", "metadata:\n  assets: \"true\"\n", 1)), 0o644)
	trustSkill(t, c.a.skills, "duel")
	s := c.a.sessions.New()
	s.Messages = []SessionMessage{{Role: "user", Content: "make a duel game", Skills: []string{"duel"}, SkillLine: "[Chimera: a tested skill went with this]"},
		{Role: "assistant", Content: "Here it is.\n\n```html\n" + editTestPage + "\n```"}}
	if err := c.a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	c.sid = s.ID
	sword, err := c.a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "sword", Kind: kindWeapon, Look: "a sword"}, Data: []byte("glTF"), MIME: "model/gltf-binary"})
	if err != nil {
		t.Fatal(err)
	}
	fromShelf := "```chimera-assets\n[{\"name\":\"sword\",\"kind\":\"weapon\",\"shelf\":\"" + sword.ID + "\"}]\n```"
	title := "<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Sword Duel</title>\n>>>>>>> END"
	titled := strings.Replace(editTestPage, "Star Dodger", "Sword Duel", 1)
	sworded := "Gave the knight the sword.\n\n<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch the stars</h1>\n  <p>Now with a sword.</p>\n>>>>>>> END"
	game := strings.Replace(titled, "</h1>", "</h1>\n  <p>Now with a sword.</p>", 1)
	c.o.answer("Gave it a sword.\n\n"+title+"\n\n"+fromShelf, sworded)
	before := c.o.count()
	c.ask(chatReq{Message: "Give the knight a sword", Edits: true, Detail: "low"})
	s, _ = c.a.sessions.Get(c.sid)
	n := len(s.Messages)
	by, next := s.Messages[n-2], s.Messages[n-1]
	if p, _ := pageInReply(next.Content); by.By != byChimera || p != game || next.Edits != sworded || next.PageCheck == nil || c.o.count() != before+2 ||
		!strings.Contains(next.Note, "Chimera put its 1 edit into the page") {
		t.Fatalf("the next reply: %d requests, played %v, %q\n%s", c.o.count()-before, next.PageCheck != nil, next.Note, next.Content)
	}
}

// With passages from the chat's docs, a message typed after edits keeps its line asking for the whole
// page last, after them, as later turns send it, so it's the line the whole page asked for replaces.
func TestTheLineAskingForThePageGoesAfterTheDocs(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", "/no/chrome/here")
	o := newDocsOllama(t)
	a := docsApp(t, o)
	dir := filepath.Join(t.TempDir(), "Machines")
	writeFiles(t, dir, map[string]string{"kx033.md": kxDoc})
	c, _ := a.docs.Add("Machines", []string{dir})
	waitIndexed(t, a)
	raw := "<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>The KX033</h1>\n>>>>>>> END"
	s := a.sessions.New()
	s.Docs = []string{c.ID}
	s.Messages = []SessionMessage{{Role: "user", Content: "make a page about my digger"}, {Role: "assistant", Content: "```html\n" + editTestPage + "\n```"},
		{Role: "user", Content: "Change the headline", EditLine: pageEditAsk},
		{Role: "assistant", Content: editedReply(raw, strings.Replace(editTestPage, "Catch the stars", "The KX033", 1), ""), Edits: raw}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	o.reply = "It's 450 mm wide [1]."
	gen, err := a.gens.Start(chatReq{SessionID: s.ID, Message: "How wide is the KX033's bucket?", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ = a.sessions.Get(s.ID)
	u := s.Messages[len(s.Messages)-2]
	o.mu.Lock()
	sent := o.chats[len(o.chats)-1]
	o.mu.Unlock()
	if last := sent[len(sent)-1].Content; u.DocsLine == "" || u.EditLine != pageTypedAsk || !strings.HasSuffix(last, "```\n\n"+u.DocsLine+"\n\n"+pageTypedAsk) {
		t.Fatalf("the message went as (docs %v, edit line %q):\n%s", u.DocsLine != "", u.EditLine, last)
	}
}

// So does a skill called by name with such a message.
func TestTheLineAskingForThePageGoesAfterASkill(t *testing.T) {
	c := newEditChat(t)
	writeTestSkill(t, c.a.skills.dir, "duel", "Duel starter.", "duel, fight", testSkillPage, "")
	trustSkill(t, c.a.skills, "duel")
	c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	c.o.answer("<<<<<<< FIND\n  <h1>Catch the stars</h1>\n=======\n  <h1>Catch them all</h1>\n>>>>>>> END")
	c.ask(chatReq{Message: "Change the headline", Edits: true})
	c.o.answer("A duel.\n\n```html\n" + testSkillPage + "\n```")
	user, _ := c.ask(chatReq{Message: "/duel make it a duel"})
	sent, _ := c.o.requests(1)
	if last := sent[0][len(sent[0])-1].Content; user.SkillLine == "" || user.EditLine != pageTypedAsk || !strings.HasSuffix(last, "\n\n"+user.SkillLine+"\n\n"+pageTypedAsk) {
		t.Fatalf("the message went as (skill %v, edit line %q):\n%s", user.SkillLine != "", user.EditLine, last)
	}
}

// Change it sits under the reply whose page a change goes into, or under none (the review, Dec 3).
// app.js read a page as the chat shows one and put Change it under the newest such reply, while the
// server puts a change into newestPage of what the chat sends. So a page in a ~~~html or
// ```html:index.html block got Change it although the change went into an older page, one a
// compaction sums up got it although no page was sent, and a long task's page got none, the
// change going into it from under an older reply. Here app.js's own holdsPage and syncChange run
// with Node (testdata/web_change_test.js) on replies of every shape and on chats.
func TestChangeItSitsUnderThePageAChangeGoesInto(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	page := "<!doctype html>\n<html><head><title>Star Dodger</title></head>\n<body><h1>Catch the stars</h1></body>\n</html>"
	// Replies of every shape: the fence round a page, what closes it, what's in it, what's round it,
	// and the line ends and spaces Go and JavaScript read differently.
	opens := []string{"```html", "```HTML", "``` html", "```htm", "````html", "```html:index.html", "```html title=\"index.html\"", "```html\ttitle",
		"~~~html", "```", "```xhtml", "```html5", " ```html", "   ```html", "    ```html", "\t```html", "\u00a0```html", "\u0085```html", "\u2028```html",
		"\ufeff```html", "```html\u00a0", "```html\u0085", "```html\u3000", "\v```html", "\f```html"}
	closes := []string{"```", "````", "``", " ```", "    ```", "\t```", "```\u00a0", "\u0085```", "\u2028```", "\ufeff```", "``` x", "~~~", ""}
	bodies := []string{page, "<body><h1>Hi</h1></body>", "<p>Hi</p>", "<!DOCTYPE HTML>\n<HTML><BODY>Hi</BODY></HTML>",
		"<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet</title>\n>>>>>>> END\n" + page, page + "\n  >>>>>>> end",
		strings.Replace(page, "<h1>", "<pre>\n```\ncode\n```\n</pre><h1>", 1),
		"<<<<<<< SEARCH\n<body>\n=======\n<body class=\"dark\">\n>>>>>>> REPLACE", "1. <<<< HEAD\n<html lang=\"en\">\n====\n<html lang=\"fr\">\n>>>> updated",
		strings.Replace(page, "<h1>", "<pre>\n<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> main\n</pre><h1>", 1),
		strings.Replace(page, "<h1>", "<pre>\n\u0085```\ncode\n\u0085```\n</pre><h1>", 1), strings.Replace(page, "<h1>", "<pre>\n\ufeff```\ncode\n\ufeff```\n</pre><h1>", 1)}
	befores := []string{"", "Here it is.", "```js\nstart()\n```", "~~~md\n```js\nstart()\n```\n~~~", "    ```js\n    start()\n    ```", "~~~\nnpm start\n~~~",
		"<<<<<<< FIND\na\n=======\nb\n>>>>>>> END"}
	afters := []string{"", "It runs now.", "```css\n.a { }\n```", "```js\nstart()", "~~~\nnpm start"}
	eols := []string{"\n", "\r\n", "\r", "\u2028"}
	join := func(eol string, parts ...string) string {
		var keep []string
		for _, p := range parts {
			if p != "" {
				keep = append(keep, strings.ReplaceAll(p, "\n", eol))
			}
		}
		return strings.Join(keep, eol+eol)
	}
	var replies []string
	n := 0
	for _, open := range opens {
		for _, close := range closes {
			for _, body := range bodies {
				for _, eol := range eols {
					n++
					replies = append(replies, join(eol, befores[n%len(befores)], open+"\n"+body+"\n"+close, afters[n%len(afters)]))
				}
			}
		}
	}
	for _, before := range befores {
		for _, after := range afters {
			for _, open := range []string{"```html", "~~~html", "    ```html", "```html:index.html"} {
				for _, eol := range eols {
					replies = append(replies, join(eol, before, open+"\n"+page+"\n"+open[:strings.LastIndexAny(open, "`~")+1], after))
				}
			}
		}
	}
	// Pages written bare, with no fence, or with a fence or an edit somewhere else in the reply.
	for _, around := range [][2]string{{"Here it is.", "Done."}, {"", ""}, {"<<<<<<< FIND\na\n=======\nb\n>>>>>>> END", ""}, {"~~~", ""}, {"    ```js", "    ```"},
		{"   ```", ""}, {"\u2028```", ""}, {"Notes:", "  >>>>>>> END"}} {
		for _, bare := range []string{page, strings.ToUpper(page), strings.TrimSuffix(page, "</html>"), "<html><body>Hi</body></html>"} {
			for _, eol := range eols {
				replies = append(replies, join(eol, around[0], bare, around[1]))
			}
		}
	}

	// Chats: Change it shows under (under) the reply whose page a change goes into, or none.
	pg := func(h1 string) string { return strings.Replace(page, "Catch the stars", h1, 1) }
	fenced := func(open, h1, close string) string { return "Here it is.\n\n" + open + "\n" + pg(h1) + "\n" + close }
	u := func(s string) SessionMessage { return SessionMessage{Role: "user", Content: s} }
	r := func(s string) SessionMessage { return SessionMessage{Role: "assistant", Content: s} }
	first := []SessionMessage{u("make a little game"), r(fenced("```html", "Page one", "```")), u("change it")}
	then := func(m SessionMessage) []SessionMessage { return append(slices.Clone(first), m) }
	two := r(fenced("```html", "Page two", "```"))
	task, head, broke, stopped := two, two, two, two
	task.TaskID, task.Task = "t1", &TaskRecord{Phase: "done"}
	head.Plugin = "p1"
	broke.Status, broke.Error = "error", "Lost the connection."
	stopped.Status = "cancelled"
	words := []SessionMessage{u("how do I play?"), r("Use the arrow keys."), u("which stars count?"), r("The yellow ones.")}
	summed := &Compaction{Upto: 2, Summary: "A star game was made.", Model: "x", At: time.Now()}
	holding := &Compaction{Upto: 2, Summary: "A star game:\n\n```html\n" + pg("The summary's") + "\n```", Model: "x", At: time.Now()}
	type chatCase struct {
		name    string
		msgs    []SessionMessage
		compact *Compaction
		under   int
	}
	chats := []chatCase{
		{"a page, then words", append(slices.Clone(first[:2]), words...), nil, 1},
		{"a newer page", then(two), nil, 3},
		{"the page summed up by a compaction", append(slices.Clone(first[:2]), words...), summed, -1},
		{"a page after the part a compaction sums up", append(append(slices.Clone(first[:2]), words...), u("make it blue"), two), summed, 7},
		{"a summary that holds a page", append(slices.Clone(first[:2]), words...), holding, -1},
		{"a long task's page, the newest", then(task), nil, 3},
		{"a long task's reply with no page", then(func() SessionMessage { m := task; m.Content = "Done: it's in the folder."; return m }()), nil, 1},
		{"a Head's reply with a page", then(head), nil, 3},
		{"a reply that broke, with a page", then(broke), nil, 1},
		{"a reply stopped, with a page", then(stopped), nil, 3},
		{"a newer page in ~~~html", then(r(fenced("~~~html", "Page two", "~~~"))), nil, -1},
		{"a newer page in ```html:index.html", then(r(fenced("```html:index.html", "Page two", "```"))), nil, -1},
		{"a newer page in ``` html", then(r(fenced("``` html", "Page two", "```"))), nil, 3},
		{"a newer page in ````html", then(r(fenced("````html", "Page two", "````"))), nil, 3},
		{"a newer page written bare", then(r("Here it is.\n\n" + pg("Page two"))), nil, 3},
		{"a newer reply of edits with <body> in what they find", then(r("```html\n<<<<<<< FIND\n<body><h1>Page one</h1>\n=======\n<body><h1>Two</h1>\n>>>>>>> END\n```")), nil, 1},
		{"a newer reply of edits in another form with <body> in what they find", then(r("```html\n<<<<<<< SEARCH\n<body><h1>Page one</h1>\n=======\n<body><h1>Two</h1>\n>>>>>>> REPLACE\n```")), nil, 1},
		// a fence indented as code is words to every reader: the newest page is message 1's
		{"a newer page indented as code, which the chat shows as words", then(r("```js\nstart()\n```\n\n    ```html\n" + pg("Page two") + "\n    ```")), nil, 1},
		{"a newer page cut by a sample's fence indented as code", then(r("Here it is.\n\n```html\n" + strings.Replace(pg("Page two"), "<h1>", "<pre>\n    ```bash\n    npm start\n    ```\n</pre><h1>", 1) + "\n```")), nil, 3},
		{"no page", []SessionMessage{u("hi"), r("Hello."), u("how are you?"), r("Fine.")}, nil, -1},
		// The newest page the chat shows is the one an engine wrote into the chat's folder, which no
		// reply holds: a change went into the older reply's page, dropping the engine's (Dec 4).
		{"a newer page an engine wrote into the chat's folder", then(func() SessionMessage {
			m := r("I rewrote index.html: the stars twinkle now.")
			m.Rounds = []ToolRound{{Calls: []ToolCall{{Name: "write_file", Args: json.RawMessage(`{"path":"index.html","content":"<!doctype html>"}`), File: "index.html"}}}}
			return m
		}()), nil, -1},
		{"an engine's reply that wrote a script, not a page", then(func() SessionMessage {
			m := r("I added game.js.")
			m.Rounds = []ToolRound{{Calls: []ToolCall{{Name: "write_file", Args: json.RawMessage(`{"path":"game.js","content":"start()"}`), File: "game.js"}}}}
			return m
		}()), nil, 1},
	}
	type chatJSON struct {
		Messages []SessionMessage `json:"messages"`
		Compact  *Compaction      `json:"compact"`
	}
	in := struct {
		Replies []string   `json:"replies"`
		Chats   []chatJSON `json:"chats"`
	}{Replies: replies}
	for _, c := range chats {
		in.Chats = append(in.Chats, chatJSON{c.msgs, c.compact})
	}
	b, _ := json.Marshal(in)
	file := filepath.Join(t.TempDir(), "cases.json")
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.Command(node, "testdata/web_change_test.js", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	var got struct {
		Holds []bool     `json:"holds"`
		Under [][]int    `json:"under"`
		Tools [][]string `json:"tools"`
		Fix   [][]int    `json:"fix"`
		Ms    int        `json:"ms"`
	}
	if err := json.Unmarshal(raw, &got); err != nil || len(got.Holds) != len(replies) || len(got.Under) != len(chats) {
		t.Fatalf("%v\n%.2000s", err, raw)
	}
	if got.Ms > 3000 {
		t.Errorf("holdsPage took %d ms on a line of 200,000 spaces", got.Ms)
	}
	bad := 0
	for i, content := range replies {
		if _, ok := pageInReply(content); ok != got.Holds[i] {
			if bad++; bad <= 12 {
				t.Errorf("pageInReply %v, holdsPage %v: %q", ok, got.Holds[i], content)
			}
		}
	}
	if bad > 0 {
		t.Errorf("holdsPage reads %d of %d replies otherwise than pageInReply", bad, len(replies))
	}
	for i, c := range chats {
		sess := &Session{Messages: c.msgs, Compact: c.compact}
		server := newestPage(compactedMessages(sess)).At
		if k := c.compact; server >= 0 && k != nil && k.Upto >= 2 && k.Upto <= len(c.msgs) { // compactedMessages' index, back in the chat
			server = map[bool]int{true: -1, false: server + k.Upto - 2}[server == 1]
		}
		want := []int{}
		if c.under >= 0 {
			want = []int{c.under}
			if c.under != server {
				t.Errorf("%s: the test wants Change it under %d, but a change goes into %d", c.name, c.under, server)
			}
		}
		if !slices.Equal(got.Under[i], want) {
			t.Errorf("%s: Change it shows under %v, not %v (a change goes into %d)", c.name, got.Under[i], want, server)
		}
		if c.under >= 0 && c.msgs[c.under].Task != nil && !slices.Equal(got.Tools[i], []string{"change"}) {
			t.Errorf("%s: the long task's reply shows %v", c.name, got.Tools[i])
		}
		// Ask it to fix that asks for edits only under the page a change goes into; under another, its
		// words ask for the whole page. It asked for edits under any, which went into the newest page.
		if fix := []int{}; server >= 0 && !slices.Equal(got.Fix[i], append(fix, server)) || server < 0 && len(got.Fix[i]) > 0 {
			t.Errorf("%s: Ask it to fix that asks for edits under %v, but a change goes into %d", c.name, got.Fix[i], server)
		}
	}

	// End to end: a change sent from where Change it shows goes into that reply's page.
	for _, cc := range chats {
		if cc.under < 0 {
			continue
		}
		t.Run(cc.name, func(t *testing.T) {
			c := newEditChat(t)
			s := c.a.sessions.New()
			s.Messages, s.Compact = slices.Clone(cc.msgs), cc.compact
			if err := c.a.sessions.Save(s); err != nil {
				t.Fatal(err)
			}
			c.sid = s.ID
			c.o.answer("Renamed it.\n\n<<<<<<< FIND\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> END")
			user, reply := c.ask(chatReq{Message: "Rename it Comet Catcher", Edits: true})
			base, _ := pageInReply(cc.msgs[cc.under].Content)
			if p, _ := pageInReply(reply.Content); user.EditLine != pageEditAsk || p != strings.Replace(base, "Star Dodger", "Comet Catcher", 1) {
				t.Fatalf("edit line %q; the page it made:\n%s", user.EditLine, p)
			}
		})
	}
}

// timeLineRe is the date and time line every message of a chat with a start is sent with
// (timeLine, chat_notes.go), wherever it is, in a message or in a request's JSON: these tests compare what's
// sent without it, or they'd fail whenever the minute turns while they run.
var timeLineRe = regexp.MustCompile(`(?:\n\n|\\n\\n)\[Chimera: on the person's computer it's [^\]\n]*\]`)

func noTimeLine(s string) string { return timeLineRe.ReplaceAllString(s, "") }

// asSent is what an engine was sent of a message, as typed and without its time line.
func asSent(s string) string { return noTimeLine(asTyped(s)) }
