package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// /names as the server reads them (callsIn in app.js reads them the same way): a word of
// their own, outside code, exactly a skill's.
func TestNamesAreCalledFromAMessage(t *testing.T) {
	list := []Skill{{Name: "signal", Style: true}, {Name: "kanban-board"}, {Name: "charts"}, {Name: "club", Style: true}, {Name: "broken", Problem: "no SKILL.md"}}
	for _, c := range []struct {
		text string
		want []string
	}{
		{"/signal a page", []string{"signal"}},
		{"make a page /signal", []string{"signal"}},
		{"use /signal.", []string{"signal"}},
		{"/SIGNAL, please", []string{"signal"}},
		{"see /Users/alex/signal and /signal/x", nil},
		{"`/signal` in code", nil},
		{"```\n/club\n```", nil},
		{"~~~\n/club", nil},
		{"/signal /kanban-board /signal", []string{"signal", "kanban-board"}},
		{"and/or /signalx", nil},
		{"(/charts)", nil},
		{"a /charts) list", []string{"charts"}},
		{"line one\n/club line two", []string{"club"}},
		{"/broken", nil},
	} {
		var got []string
		for _, sk := range calledIn(c.text, list) {
			got = append(got, sk.Name)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q called %v, want %v", c.text, got, c.want)
		}
	}
	if got := withoutCalls("/signal a page for my farm /charts", calledIn("/signal /charts", list)); got != "a page for my farm" {
		t.Errorf("without its calls: %q", got)
	}
}

// Chimera's eight styles, one for each page of the style lab's third round: offered,
// titled and swatched, never picked by the words and not in an engine's list.
func TestStylesAreOnlyGivenWhenCalled(t *testing.T) {
	a, _ := engineApp(t, nil)
	a.skills.installBuiltins()
	var styles []string
	for _, sk := range a.skills.Offered() {
		if !sk.Style {
			continue
		}
		styles = append(styles, sk.Name)
		if sk.Title == "" || sk.About == "" || len(sk.Colors) != 3 || sk.From != "round-3/"+sk.Name {
			t.Errorf("%s: title %q, colours %v, from %q, about %q", sk.Name, sk.Title, sk.Colors, sk.From, sk.About)
		}
		if page, css := a.stylePage(sk); !strings.HasPrefix(page, "<!doctype html>") || !strings.Contains(css, ":root {") || !strings.Contains(css, "div.ph") {
			t.Errorf("%s: its page or style sheet", sk.Name)
		}
	}
	if want := []string{"acid", "blueprint", "club", "harbor", "lens", "mosaic", "race", "signal"}; !reflect.DeepEqual(styles, want) {
		t.Fatalf("styles offered: %v", styles)
	}
	for _, line := range a.skills.IndexLinesFor(toolSetEdit) {
		for _, s := range styles {
			if strings.HasPrefix(line, "- "+s+":") {
				t.Errorf("an engine is told of the style %s: %q", s, line)
			}
		}
	}
	if j := a.skillJobFor(&Session{}, "make a mosaic club page about the race signal", chatReq{}, false); j != nil {
		for _, sk := range j.cands {
			if sk.Style {
				t.Errorf("the words picked the style %s", sk.Name)
			}
		}
	}
	// Beside a called style, a skill that's mostly a look isn't picked.
	sig, _ := a.skills.Get("signal")
	if j := a.calledJob(&Session{}, "/signal a dark mode landing page", chatReq{}, []Skill{sig}); j.style == nil || len(j.cands) != 0 {
		t.Errorf("a look was offered beside the style: %+v", j.cands)
	}
}

// "/signal make a racing game" takes the style's style sheet and a skill picked to build
// with; "/signal" alone takes the style's sample page; again it's only said; a called
// skill goes without a pick, even switched off; a model too small says so.
func TestCalledStylesAndSkillsGoWithTheMessage(t *testing.T) {
	o := newSkillOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	a.skills.installBuiltins()
	writeTestSkill(t, a.skills.dir, "alpha", "Racing starter.", "racing, race, game", testSkillPage, "")
	trustSkill(t, a.skills, "alpha")
	send := func(req chatReq) (*Session, string) {
		t.Helper()
		req.Model, req.Here = "qwen3:14b", true
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		sent := o.lastChat()
		return s, sent[len(sent)-1].Content
	}

	s, sent := send(chatReq{Message: "/signal make a racing game"})
	if p, _ := o.counts(); p != 1 {
		t.Fatalf("%d picks asked", p)
	}
	o.mu.Lock()
	pick, _ := json.Marshal(o.picks[0])
	o.mu.Unlock()
	if strings.Contains(string(pick), "/signal") || strings.Contains(string(pick), `"signal"`) {
		t.Fatalf("the picker saw the style: %s", pick)
	}
	if !strings.HasPrefix(sent, "/signal make a racing game\n\n"+s.Messages[0].TimeLine+"\n\n[Chimera: the person asked for the Signal style with /signal. Chimera also picked the alpha skill to build with.") ||
		!strings.Contains(sent, "## The Signal style: its notes") || !strings.Contains(sent, "## The Signal style: its style sheet, from its sample page\n\n```css\n:root { --ink: #0d0e0f;") ||
		!strings.Contains(sent, "## The skill alpha: templates/alpha.html, tested as it is") || strings.Contains(sent, "a sample page in it, tested") || strings.Contains(sent, "tests/signal.test.js") {
		t.Fatalf("the message went as %q", sent)
	}
	first := s.Messages[0]
	if first.Style != "signal" || !reflect.DeepEqual(first.Skills, []string{"signal", "alpha"}) || first.Content != "/signal make a racing game" || s.Title != "make a racing game" {
		t.Fatalf("saved as %+v, titled %q", first, s.Title)
	}

	// Again in the same chat: only a word on it; the first turn goes the same.
	firstSent := sent
	s, sent = send(chatReq{SessionID: s.ID, Message: "/signal make the track longer"})
	if !strings.Contains(sent, "[Chimera: the person asked for /signal again: keep to what came with it earlier in this chat. This is from Chimera, not something the person wrote.]") || strings.Contains(sent, "## The Signal style") {
		t.Fatalf("called again: %q", sent)
	}
	if hist := o.lastChat(); hist[1].Content != firstSent {
		t.Fatalf("the first turn changed: %q", hist[1].Content)
	}
	if m := s.Messages[2]; m.Style != "signal" || !reflect.DeepEqual(m.Skills, []string{"signal"}) {
		t.Fatalf("saved as %+v", m)
	}

	// A style alone: its whole sample page, and no pick.
	before, _ := o.counts()
	_, sent = send(chatReq{Message: "/signal a page for my farm"})
	if !strings.Contains(sent, "a sample page in it, tested as it is\n\n```html\n<!doctype html>") || !strings.Contains(sent, "Use its colours, type, layout and components") || strings.Contains(sent, "its style sheet") {
		t.Fatalf("the style alone: %q", sent)
	}
	if p, _ := o.counts(); p != before {
		t.Fatal("a pick was asked for a style alone with no skill's words")
	}

	// A skill called by name goes without a pick, even switched off.
	a.skills.SetOff("alpha", true)
	s, sent = send(chatReq{Message: "/alpha with blue cars"})
	if !strings.Contains(sent, "the person asked for the alpha skill with /alpha. Its notes and template follow") || !strings.Contains(sent, "## The skill alpha") {
		t.Fatalf("a called skill: %q", sent)
	}
	if p, _ := o.counts(); p != before {
		t.Fatal("a pick was asked for a called skill")
	}
	a.skills.SetOff("alpha", false)
	_, again := send(chatReq{SessionID: s.ID, Regenerate: true})
	if again != sent {
		t.Fatalf("Write again sent %q", again)
	}

	// A name nobody has goes as written.
	s, sent = send(chatReq{Message: "/nosuchthing hello"})
	if sent != "/nosuchthing hello\n\n"+s.Messages[0].TimeLine || s.Messages[0].Style != "" || len(s.Messages[0].Skills) != 0 {
		t.Fatalf("an unknown name: %q %+v", sent, s.Messages[0])
	}

	// Without its page for a smaller model; left out, and said, for one too small at all.
	sig, _ := a.skills.Get("signal")
	j := a.calledJob(&Session{}, "/signal a page", chatReq{}, []Skill{sig})
	line, names, room := a.calledLine(j, nil, true)
	if !reflect.DeepEqual(names, []string{"signal"}) || strings.Contains(line, "sample page in it, tested") || strings.Contains(line, "<!doctype") ||
		!strings.Contains(line, "its notes follow, with the main parts of its CSS") || room < 3500 {
		t.Fatalf("the compact line (%v, room %d): %s", names, room, line)
	}
	s, sent = send(chatReq{Message: "/signal " + strings.Repeat("a very long brief ", 12000)})
	if strings.Contains(sent, "[Chimera: the person asked") || s.Messages[0].SkillLine != "" || !strings.Contains(s.Messages[1].Note, "/signal was left out") {
		t.Fatalf("a model too small: note %q", s.Messages[1].Note)
	}

	// A picture goes to a Head, which takes no /names.
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89"))
	if _, err := a.gens.Start(chatReq{Message: "/signal this", Images: []chatImage{{Name: "a.png", Data: png}}}); err == nil || !strings.Contains(err.Error(), "a picture goes to a Head") {
		t.Fatalf("a picture with a /name: %v", err)
	}
}

// An engine gets what was called with the message, its own way.
func TestEnginesGetWhatsCalled(t *testing.T) {
	a, logPath := engineApp(t, nil)
	a.skills.installBuiltins()
	gen, err := a.gens.Start(chatReq{Message: "/signal a page for my farm", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	msgs := lastRequest(t, logPath)["messages"].([]any)
	_, last := msgText(msgs[len(msgs)-1])
	last = asTyped(last)
	s, _ := a.sessions.Get(gen.sessionID)
	if !strings.HasPrefix(last, "/signal a page for my farm\n\n"+s.Messages[0].TimeLine+"\n\n[Chimera: the person asked for the Signal style with /signal.") || !strings.Contains(last, "a sample page in it, tested as it is") {
		t.Fatalf("the engine got %q", last)
	}
	if s.Messages[0].Style != "signal" || s.Title != "a page for my farm" {
		t.Fatalf("saved as %+v, titled %q", s.Messages[0], s.Title)
	}
	g2, _ := a.gens.Start(chatReq{SessionID: s.ID, Message: "now add prices", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g2)
	msgs = lastRequest(t, logPath)["messages"].([]any)
	if _, earlier := msgText(msgs[1]); asTyped(earlier) != last {
		t.Fatalf("the first message changed: %q", earlier)
	}
}

// A skill that asks for models, called by /name in an engine's chat, comes with what an
// engine is told when it reads that skill (engineAssetsWords): its own notes say to write a
// block and stop, which only a model with no tools does. In the Souls game test (Dec 4
// 2026) Qwen3.8 Flash Next did that, Chimera made no characters and no game was written.
func TestAnEngineCallingAModelSkillIsToldToCallMakeAssets(t *testing.T) {
	a, logPath := engineApp(t, nil)
	a.skills.installBuiltins()
	dir := writeTestSkill(t, a.skills.dir, "yard", "A yard game whose models Chimera makes.", "", testSkillPage, "")
	md := "---\nname: yard\ndescription: A yard game whose models Chimera makes.\nmetadata:\n  game: \"true\"\n  assets: \"true\"\n---\n\n# yard\n\n" +
		"## Models: ask Chimera for them first\nReply with one sentence and a ```chimera-assets block, then STOP.\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	trustSkill(t, a.skills, "yard")
	gen, err := a.gens.Start(chatReq{Message: "/yard a knight against skeletons", Model: "engine:fake", Thinking: "off", Detail: "high"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	msgs := lastRequest(t, logPath)["messages"].([]any)
	_, last := msgText(msgs[len(msgs)-1])
	s, _ := a.sessions.Get(gen.sessionID)
	for _, want := range []string{"```chimera-assets block, then STOP", "You don't: call make_assets with that list", "This chat's Detail is high",
		"Only make_assets makes models, pictures and textures"} {
		if !strings.Contains(last, want) || !strings.Contains(s.Messages[0].SkillLine, want) {
			t.Errorf("the engine wasn't told %q", want)
		}
	}
	// The person hears that it can't be asked for only where it can't: in a chat from before make_assets.
	if n := s.Messages[1].Note; strings.Contains(n, "can't ask") {
		t.Errorf("a chat with make_assets: %q", n)
	}
	spec, _ := a.engines.Spec("fake")
	at := time.Now().Add(-time.Hour)
	older := &Session{ID: randomID(6), Title: "Set four", Created: at,
		Start:    &ChatStart{Version: noteVersion, At: at, Engine: "fake", Note: spec.modelNoteFor(toolSetEdit, ""), Tools: toolSetEdit, ToolsSince: at},
		Messages: []SessionMessage{{Role: "user", Content: "first", At: at}, {Role: "assistant", Content: "an answer", Model: "Fake Flash", At: at.Add(time.Minute)}}}
	if err := a.sessions.Save(older); err != nil {
		t.Fatal(err)
	}
	g0, err := a.gens.Start(chatReq{SessionID: older.ID, Message: "/yard a knight against skeletons", Model: "engine:fake", Thinking: "off", Detail: "high"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g0)
	if o, _ := a.sessions.Get(older.ID); !strings.Contains(o.Messages[3].Note, "this chat can't ask for: start a new chat for it, or pick an Ollama model.") || !strings.Contains(o.Messages[2].SkillLine, "so build the models in code") {
		t.Errorf("a chat from before make_assets: %q\n%s", o.Messages[3].Note, o.Messages[2].SkillLine)
	}
	// A skill that makes nothing comes without them.
	g2, err := a.gens.Start(chatReq{Message: "/platformer a fox game", Model: "engine:fake", Thinking: "off", Detail: "high"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g2)
	if s2, _ := a.sessions.Get(g2.sessionID); s2.Messages[0].SkillLine == "" || strings.Contains(s2.Messages[0].SkillLine, "make_assets") {
		t.Fatalf("a skill that makes nothing: %q", s2.Messages[0].SkillLine)
	}
}

// A skill that adds to a page (/fx) goes onto the one a chat has: its notes go without its sample page, the answer is a small
// change to that page, and what it brings lies beside it. In a new chat it's a skill as any other, and beside one that a page
// is built from its sample page stays out.
func TestASkillThatAddsGoesOntoTheChatsPage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	c := newEditChat(t)
	dir := writeTestSkill(t, c.a.skills.dir, "veil", "A veil over a picture.", "veil", testSkillPage, "")
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "assets", "veil.js"), []byte("// veil.js: don't change it.\nwindow.veil = () => {};\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "assets", "colours.js"), []byte("// colours.js: yours to change.\nwindow.veilColours = { red: 1 };\n"), 0o644)
	md := func(text string) {
		os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: veil\ndescription: A veil over a picture.\nmetadata:\n  adds: \"true\"\n  beside: veil.js, colours.js\n  yours: colours.js\n  keywords: veil\n---\n\n# veil\n\n"+text+"\n"), 0o644)
		trustSkill(t, c.a.skills, "veil")
	}
	md("Put the veil's two lines before </body>.")
	writeTestSkill(t, c.a.skills.dir, "alpha", "Racing starter.", "racing, race, game", testSkillPage, "")
	trustSkill(t, c.a.skills, "alpha")
	sent := func() string {
		msgs, _ := c.o.requests(1)
		return msgs[0][len(msgs[0])-1].Content
	}
	const sample = "## The skill veil: templates/veil.html"

	// In a new chat, alone and beside one to build from.
	c.ask(chatReq{Message: "/veil a foggy lake"})
	if s := sent(); !strings.Contains(s, "the person asked for the veil skill with /veil. Its notes and template follow") || !strings.Contains(s, sample) || strings.Contains(s, pageEditAsk) {
		t.Fatalf("alone in a new chat: %s", s)
	}
	c.sid = ""
	c.ask(chatReq{Message: "/alpha /veil make a racing game in the fog"})
	if s := sent(); !strings.Contains(s, "the alpha skill and the veil skill with /alpha /veil. Its notes and template follow") || !strings.Contains(s, "## The skill alpha: templates/alpha.html") ||
		!strings.Contains(s, "Put the veil's two lines") || strings.Contains(s, sample) || strings.Contains(s, pageEditAsk) {
		t.Fatalf("beside one to build from: %s", s)
	}

	// In a chat with a page.
	c.sid = ""
	c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	veiled := strings.Replace(editTestPage, "</body>", "<script src=\"colours.js\"></script>\n<script src=\"veil.js\"></script>\n<script>veil();</script>\n</body>", 1)
	raw := "A veil lies over the game now.\n\n<<<<<<< FIND\n</body>\n=======\n<script src=\"colours.js\"></script>\n<script src=\"veil.js\"></script>\n<script>veil();</script>\n</body>\n>>>>>>> END"
	c.o.answer(raw)
	user, reply := c.ask(chatReq{Message: "/veil put some fog over it"})
	s := sent()
	if !strings.HasSuffix(s, pageEditAsk) || user.EditLine != pageEditAsk || !strings.Contains(s, "with /veil. Its notes follow. It goes onto the page this chat has already: put in the lines its notes give with a small change") ||
		!strings.Contains(s, "Put the veil's two lines") || strings.Contains(s, sample) || strings.Contains(s, "one complete HTML file") {
		t.Fatalf("onto the chat's page: %s", s)
	}
	if p, _ := pageInReply(reply.Content); p != veiled || reply.Edits != raw || reply.PageCheck == nil {
		t.Fatalf("the reply holds\n%s", reply.Content)
	}
	sess, _ := c.a.sessions.Get(c.sid)
	own := filepath.Join(sess.Folder, "colours.js")
	if b, err := os.ReadFile(own); err != nil || !asItWasPut(b) || !strings.HasPrefix(string(b), "// colours.js: yours to change.\nwindow.veilColours = { red: 1 };\n") {
		t.Fatalf("colours.js beside the page: %v\n%s", err, b)
	}

	// Again: a sentence and the change. What nobody changed by hand gets the skill's newest, what somebody did stays.
	os.WriteFile(filepath.Join(dir, "assets", "colours.js"), []byte("// colours.js: yours to change.\nwindow.veilColours = { red: 1, blue: 2 };\n"), 0o644)
	md("Put the veil's two lines before </body>, once.")
	c.o.answer("Thicker.\n\n<<<<<<< FIND\n<script>veil();</script>\n=======\n<script>veil(2);</script>\n>>>>>>> END")
	user, reply = c.ask(chatReq{Message: "/veil thicker"})
	if s := sent(); !strings.Contains(s, "asked for /veil again: keep to what came with it") || !strings.HasSuffix(s, pageEditAsk) || !strings.Contains(reply.Content, "<script>veil(2);</script>") {
		t.Fatalf("again: %s\n---\n%s", s, reply.Content)
	}
	if b, _ := os.ReadFile(own); !strings.Contains(string(b), "blue: 2") || !asItWasPut(b) || strings.Contains(reply.Note, "changes of your own") {
		t.Fatalf("colours.js nobody changed isn't the newest: %s\n%s", b, reply.Note)
	}
	b, _ := os.ReadFile(own)
	mine := strings.Replace(string(b), "red: 1", "rust: 9", 1)
	os.WriteFile(own, []byte(mine), 0o644)
	c.o.answer("Thinner.\n\n<<<<<<< FIND\n<script>veil(2);</script>\n=======\n<script>veil(1);</script>\n>>>>>>> END")
	_, reply = c.ask(chatReq{Message: "/veil thinner"})
	if b, _ := os.ReadFile(own); string(b) != mine || !strings.Contains(reply.Note, "This chat's colours.js has changes of your own, so it stays as you left it.") {
		t.Fatalf("colours.js changed by hand: %s\n%s", b, reply.Note)
	}

	// An engine that wrote its page into the folder is told the same, and changes it with its tools.
	veil, _ := c.a.skills.Get("veil")
	wrote := &Session{Messages: []SessionMessage{{Role: "user", Content: "a game"}, {Role: "assistant", Content: "Done.", Rounds: []ToolRound{{Calls: []ToolCall{{Name: "write_file", File: "game.html"}}}}}}}
	if line, _, room := c.a.calledLine(c.a.calledJob(wrote, "/veil fog", chatReq{}, []Skill{veil}), nil, false); !strings.Contains(line, "It goes onto the page this chat has already") || !strings.Contains(line, "never write that page out again") || strings.Contains(line, sample) || room > 1000 {
		t.Fatalf("for an engine (room %d): %s", room, line)
	}
	// One whose page stands in its reply can't change it there: it sends it again.
	said := &Session{Messages: []SessionMessage{{Role: "user", Content: "a game"}, {Role: "assistant", Content: "Here it is.\n\n```html\n" + editTestPage + "\n```"}}}
	if line, _, _ := c.a.calledLine(c.a.calledJob(said, "/veil fog", chatReq{}, []Skill{veil}), nil, false); !strings.Contains(line, "so send it again as one HTML file, with the lines its notes give put in") || strings.Contains(line, "never write") || strings.Contains(line, sample) {
		t.Fatalf("for an engine that answered with its page: %s", line)
	}
	alpha, _ := c.a.skills.Get("alpha")
	if j := c.a.calledJob(wrote, "/veil /alpha fog", chatReq{}, []Skill{veil, alpha}); j.onto {
		t.Fatal("beside one to build from it isn't only added")
	}
}
