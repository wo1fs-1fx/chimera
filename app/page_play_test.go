package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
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

// brokenTestPage is testSkillPage with a right arrow that calls what isn't there (train is
// not defined), as a game a model wrote crashed as soon as it moved (Nov 28).
func brokenTestPage() string {
	return strings.Replace(testSkillPage, `window.addEventListener("keydown", (e) => { if (e.code === "Space") window.started = true; });`,
		`window.addEventListener("keydown", (e) => { if (e.code === "ArrowRight") train.move(dx); });`, 1)
}

// The whole page in an Ollama chat's reply is played in a real hidden Chrome before the reply
// is done, and how it went is kept with the reply: one written from a skill, the pages written
// again later in its chat, and since Dec 9 one in a chat that never had a skill (on Dec 8 a
// game written from scratch died as it started, and nothing said so). Not a page that runs no
// code, one cut off, a reply with no page, or a page an engine wrote (engines have check_page).
func TestAPageInAReplyIsPlayed(t *testing.T) {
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
	problems := func(pc *PageCheck) string { return strings.Join(pc.Problems, "\n") }

	broken := brokenTestPage()
	reply("I started from the alpha skill.\n\n```html\n" + broken + "\n```")
	m := ask("make a racing game")
	pc := m.PageCheck
	if pc == nil || pc.OK || pc.Why != "" || !strings.Contains(problems(pc), "train is not defined") ||
		!reflect.DeepEqual(pc.Skills, []string{"alpha"}) || !strings.Contains(pc.Played, "tapped the middle of its canvas") || pc.Chars != len(broken) {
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
	if pc := ask("make a racing game").PageCheck; pc == nil || !pc.OK || len(pc.Problems) > 0 || pc.Secs <= 0 {
		t.Fatalf("a page that works: %+v", pc)
	}
	reply("```html\n" + testSkillPage)
	if pc := ask("make a racing game").PageCheck; pc != nil {
		t.Fatalf("a page cut off was played: %+v", pc)
	}
	// A line of three backticks inside the page ends its block early: said first, also when
	// what's left of the page runs no code.
	fenced := strings.Replace(testSkillPage, "</body>", "<pre>\n```\nnpm start\n```\n</pre>\n</body>", 1)
	early := strings.Replace(testSkillPage, "<canvas", "<pre>\n```\nnpm start\n```\n</pre>\n<canvas", 1)
	for _, page := range []string{fenced, early} {
		reply("Here:\n\n```html\n" + page + "\n```")
		if pc := ask("make a racing game").PageCheck; pc == nil || pc.OK || len(pc.Problems) == 0 || !strings.HasPrefix(pc.Problems[0], "the page stops after its line ") {
			t.Fatalf("a page cut short by a line of backticks in it: %+v", pc)
		}
	}

	// A chat that never had a skill: its page is played all the same, and names no skill. As
	// people chat since Dec 2 (skills only by /name), a game asked for in words is written from
	// scratch.
	reply("```html\n" + testSkillPage + "\n```")
	if pc := ask("hello there, how are you").PageCheck; pc == nil || !pc.OK || len(pc.Skills) > 0 {
		t.Fatalf("a page in a reply to a message with no skill: %+v", pc)
	}
	if pc := askIn(sid, "now write me a page").PageCheck; pc == nil || !pc.OK || len(pc.Skills) > 0 {
		t.Fatalf("a page in a chat that never had a skill: %+v", pc)
	}
	a.updateConfig(func(c *Config) { c.SkillsAuto = false })
	reply("Here's your racing game, written from scratch.\n\n```html\n" + broken + "\n```")
	pc = ask("make a racing game").PageCheck
	if pc == nil || pc.OK || pc.Why != "" || !strings.Contains(problems(pc), "train is not defined") || len(pc.Skills) > 0 ||
		!strings.Contains(pc.Played, "tapped the middle of its canvas") || pc.Chars != len(broken) || pc.Held {
		t.Fatalf("a broken page in a chat with no skill: %+v", pc)
	}
	scratch := sid
	if s, _ := a.sessions.Get(scratch); len(s.Messages[0].Skills) > 0 || s.Messages[0].SkillLine != "" {
		t.Fatalf("the chat had a skill: %+v", s.Messages[0].Skills)
	}
	reply("Fixed.\n\n```html\n" + testSkillPage + "\n```")
	if pc := askIn(scratch, pageFixAsk+" Fix that and send the whole page again, as one HTML file.").PageCheck; pc == nil || !pc.OK || len(pc.Problems) > 0 || len(pc.Skills) > 0 {
		t.Fatalf("its fix: %+v", pc)
	}
	// Once the chat has read the web, its page is played kept to its folder and code libraries.
	if _, err := a.sessions.Update(scratch, func(s *Session) {
		s.Messages[0].DocHits = []DocHit{{N: 1, Collection: "web", Path: "https://example.org/", Text: "Racing rules."}}
	}); err != nil {
		t.Fatal(err)
	}
	if pc := askIn(scratch, "make the cars faster").PageCheck; pc == nil || !pc.OK || !pc.Held {
		t.Fatalf("a page after the chat read the web: %+v", pc)
	}
	// A page whose only code is in its tags' handlers is played: this one calls a function it
	// never defined, and has no canvas to tap.
	reply("```html\n<!doctype html><html><body onload=\"startRace()\"><h1>Race</h1></body></html>\n```")
	if pc := ask("a page that starts a race").PageCheck; pc == nil || pc.OK || !strings.Contains(problems(pc), "startRace is not defined") ||
		!strings.Contains(pc.Played, "tapped the middle of the page") {
		t.Fatalf("a page with code only in a handler: %+v", pc)
	}
	// One that runs no code isn't: its missing photo shows in the chat's own preview.
	reply("Your résumé:\n\n```html\n<!doctype html><html><body><h1>Sam Example</h1><img src=\"photo.jpg\" alt=\"\"><p>Gardener.</p></body></html>\n```")
	if pc := ask("write my résumé as a page").PageCheck; pc != nil {
		t.Fatalf("a page that runs no code was played: %+v", pc)
	}
	reply("I'm well, thanks.")
	if pc := ask("hello there, how are you").PageCheck; pc != nil {
		t.Fatalf("a reply with no page was played: %+v", pc)
	}
	// An engine's page isn't played: it has check_page.
	g, err := a.gens.Start(chatReq{Message: "echo Here it is.\n\n```html\n" + broken + "\n```", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g)
	if s, _ := a.sessions.Get(g.sessionID); !strings.Contains(s.Messages[len(s.Messages)-1].Content, "train.move(dx)") || s.Messages[len(s.Messages)-1].PageCheck != nil {
		last := s.Messages[len(s.Messages)-1]
		t.Fatalf("an engine's page: %q, %+v", last.Content, last.PageCheck)
	}
}

// The chat page, in a real hidden Chrome, draws how the play went under a reply in a chat that
// never had a skill: what broke, with Ask it to fix that, which puts it in the message box; and
// for a page that works, that it ran with no errors.
func TestThePlaysLineUnderAReplyInTheChat(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	o := newSkillOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	chatWith := func(reply string) string {
		t.Helper()
		o.mu.Lock()
		o.reply = reply
		o.mu.Unlock()
		gen, err := a.gens.Start(chatReq{Message: "make a racing game", Model: "qwen3:14b", Here: true})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		if m := s.Messages; len(m) != 2 || len(m[0].Skills) > 0 || m[1].PageCheck == nil {
			t.Fatalf("the chat had a skill, or its page wasn't played: %+v", m)
		}
		return s.ID
	}
	bad := chatWith("Here's your racing game.\n\n```html\n" + brokenTestPage() + "\n```")
	good := chatWith("```html\n" + testSkillPage + "\n```")

	srv := httptest.NewServer(a.routes())
	defer func() { srv.CloseClientConnections(); srv.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	h, err := startHeadless(ctx, chromePath(), 1280, 900)
	if err != nil {
		t.Fatal(err)
	}
	defer h.stop()
	ws, err := h.pageSocket(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cc, err := cdpDial(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	defer cc.close()
	var mu sync.Mutex
	var thrown []string // the chat page's own errors, said if it fails
	go func() {
		for m := range cc.events {
			if m.Method == "Runtime.exceptionThrown" {
				mu.Lock()
				thrown = append(thrown, string(m.Params))
				mu.Unlock()
			}
		}
	}()
	errs := func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(thrown, "\n") }
	eval := func(expr string) string {
		t.Helper()
		res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true})
		if err != nil {
			t.Fatalf("%v\nthe page's errors: %s", err, errs())
		}
		var v struct {
			Result struct {
				Value any `json:"value"`
			} `json:"result"`
		}
		_ = json.Unmarshal(res, &v)
		s, _ := v.Result.Value.(string)
		return s
	}
	until := func(expr, what string) string {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if s := eval(expr); s != "" {
				return s
			}
		}
		t.Fatalf("%s never showed\nthe page's errors: %s", what, errs())
		return ""
	}
	if _, err := cc.call(ctx, "Runtime.enable", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := cc.call(ctx, "Page.navigate", map[string]any{"url": srv.URL + "/"}); err != nil {
		t.Fatal(err)
	}
	until(`typeof openSession === "function" && document.readyState === "complete" ? "ready" : ""`, "the chat page")
	// told opens a chat and gives the line under its reply, of a kind: its words and its button.
	told := func(id, kind string) (text, button string) {
		t.Helper()
		eval(`openSession(` + strconv.Quote(id) + `).then(() => "")`)
		var v struct{ Text, Button string }
		_ = json.Unmarshal([]byte(until(`(() => { const b = document.querySelector("#messages .page-told.`+kind+`:not([hidden])"); if (!b) return "";
  const f = b.querySelector('[data-msg-act="fixpage"]'); return JSON.stringify({ text: b.textContent, button: f ? f.textContent : "" }); })()`,
			"the line under the reply ("+kind+")")), &v)
		return v.Text, v.Button
	}
	broke, button := told(bad, "bad")
	if !strings.HasPrefix(broke, "Chimera played the page it wrote in a hidden Chrome") ||
		!strings.Contains(broke, "and it broke: script error: Uncaught ReferenceError: train is not defined") ||
		!strings.Contains(broke, "tapped the middle of its canvas") || button != "Ask it to fix that" {
		t.Fatalf("the line under a broken page: %q, its button %q", broke, button)
	}
	asked := eval(`(() => { document.querySelector('#messages .page-told.bad [data-msg-act="fixpage"]').click(); return document.querySelector("#prompt").value; })()`)
	if !strings.HasPrefix(asked, pageFixAsk+" Chimera played it in a hidden Chrome (pressed Space and Enter, tapped the middle of its canvas") ||
		!strings.Contains(asked, "\n- script error: Uncaught ReferenceError: train is not defined") || !strings.Contains(asked, "Fix that") {
		t.Fatalf("what Ask it to fix that put in the message box: %q", asked)
	}
	ran, button := told(good, "ok")
	if !strings.HasPrefix(ran, "Chimera played the page it wrote in a hidden Chrome") || !strings.Contains(ran, ": it ran with no errors.") || button != "" {
		t.Fatalf("the line under a page that works: %q, its button %q", ran, button)
	}
	t.Logf("broken: %s\nasked: %s\nworks: %s", broke, asked, ran)
}

// The play keeps a page where it is: a dialog it opens is answered, and a link its tap
// follows, a form it sends or a reload it asks for is called off, so none of them reads as the
// page breaking (each did, Dec 9: "Inspected target navigated or closed", and an alert held
// the play for its minute). A frame inside the page still loads, an error after a dialog still
// counts, and what was kept is said after what was played.
func TestThePlayKeepsThePageWhereItIs(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	folder := t.TempDir()
	if err := os.WriteFile(folder+"/inner.html", []byte(`<!doctype html><script>parent.postMessage("inner here", "*");</script>`), 0o644); err != nil {
		t.Fatal(err)
	}
	// A link over the whole page, a frame that must say it loaded, and a game over on Enter
	// that a later Space restarts with a reload.
	shop := `<!doctype html><html><head><meta charset="utf-8"><title>Shop</title>
<style>body { margin: 0 } a.cta { position: fixed; inset: 0; display: block; background: #234 }</style></head>
<body><a class="cta" href="signup.html">Order now</a>
<iframe src="inner.html" style="position: fixed; left: 0; top: 0; width: 8px; height: 8px; border: 0"></iframe>
<script>
let over = false, framed = false;
addEventListener("message", (e) => { if (e.data === "inner here") framed = true; });
setTimeout(() => { if (!framed) throw new Error("the frame inside it never loaded"); }, 2500);
addEventListener("keydown", (e) => {
  if (e.code === "Enter") { alert("Game over"); over = true; }
  if (e.code === "Space" && over) location.reload();
});
</script></body></html>`
	// A form over the whole page, and a dialog whose OK runs a function that isn't there.
	contact := `<!doctype html><html><head><meta charset="utf-8"><title>Contact</title>
<style>body { margin: 0 } button { position: fixed; inset: 0; width: 100%; height: 100% }</style></head>
<body><form method="post" action="thanks.html"><button>Send</button></form>
<script>addEventListener("keydown", (e) => { if (e.code === "Enter" && confirm("Start over?")) startOver(); });</script>
</body></html>`
	for _, held := range []bool{false, true} {
		pc := playPage(context.Background(), shop, folder, held)
		if !pc.OK || pc.Why != "" || pc.Secs > 20 || !strings.Contains(pc.Played, "tapped the middle of the page") ||
			!strings.Contains(pc.Played, `; answered OK to the page's dialog "Game over"; kept the page from going to `+"`signup.html`"+` and reloading`) {
			t.Fatalf("held %v: a page that would have left: %+v", held, pc)
		}
	}
	pc := playPage(context.Background(), contact, folder, false)
	if pc.OK || len(pc.Problems) != 1 || !strings.Contains(pc.Problems[0], "startOver is not defined") ||
		!strings.Contains(pc.Played, `; answered OK to the page's dialog "Start over?"; kept the page from sending a form to `+"`thanks.html`") {
		t.Fatalf("a form and a dialog: %+v", pc)
	}
}

// The play's keys and tap count as a person's, and what a hidden Chrome can't give is given as
// the chat's preview gives it after a click: a game's music, sounds, vibration, a copy, full
// screen and pointer lock don't read as the page breaking (each did, Dec 9), and a game that
// starts only once it has the mouse starts, so a fault in its loop is found. A download link
// the tap clicks doesn't put a file in the person's Downloads folder (it did).
func TestThePlayGivesAPageWhatAClickWould(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	// 0.1 s of a quiet tone, as a game's music would loop it.
	wav := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x40\x1f\x00\x00\x01\x00\x08\x00data")
	samples := make([]byte, 800)
	for i := range samples {
		samples[i] = byte(128 + i%8)
	}
	wav = binary.LittleEndian.AppendUint32(wav, uint32(len(samples)))
	wav = append(wav, samples...)
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	tone := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(wav)
	game := func(loop string) string {
		return `<!doctype html><html><head><meta charset="utf-8"><title>Run</title>
<style>body { margin: 0 } canvas { display: block; width: 100vw; height: 100vh } #go { position: fixed; inset: 0; background: #0008; color: #fff }</style></head>
<body><canvas id="c"></canvas><div id="go">Click to play</div>
<script>
const c = document.getElementById("c"), x = c.getContext("2d"), keys = {};
const music = new Audio("` + tone + `"); music.loop = true; music.play();
const beep = new Audio("` + tone + `");
document.getElementById("go").addEventListener("click", () => { c.requestPointerLock(); document.documentElement.requestFullscreen(); });
document.addEventListener("pointerlockchange", () => {
  if (document.pointerLockElement === c && document.fullscreenElement !== undefined) { document.getElementById("go").remove(); requestAnimationFrame(loop); }
});
addEventListener("keydown", (e) => {
  keys[e.code] = true; beep.currentTime = 0; beep.play(); navigator.vibrate(20);
  if (e.code === "Enter") navigator.clipboard.writeText("score 10");
});
addEventListener("keyup", (e) => { keys[e.code] = false; });
function loop() { ` + loop + ` x.fillRect(0, 0, 10, 10); requestAnimationFrame(loop); }
</script></body></html>`
	}
	given := "; gave it pointer lock and full screen when it asked, as the chat's preview does; a hidden Chrome can't"
	pc := playPage(context.Background(), game("let z = 0; if (keys.KeyW) z += 1;"), "", false)
	if !pc.OK || pc.Why != "" || !strings.HasSuffix(pc.Played, given) {
		t.Fatalf("a game with sound that wants the mouse and the screen: %+v", pc)
	}
	pc = playPage(context.Background(), game("if (keys.KeyW) player.z += 1;"), "", false)
	if pc.OK || len(pc.Problems) != 1 || !strings.Contains(pc.Problems[0], "player is not defined") || !strings.HasSuffix(pc.Played, given) {
		t.Fatalf("a fault in the loop the mouse starts: %+v", pc)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder to look for a download in")
	}
	name := fmt.Sprintf("chimera-play-test-%d.txt", time.Now().UnixNano())
	got := filepath.Join(home, "Downloads", name)
	link := `<!doctype html><html><head><meta charset="utf-8"><title>Get it</title>
<style>body { margin: 0 } a { position: fixed; inset: 0; display: block }</style></head>
<body><a download="` + name + `" href="data:text/plain,hello">Download</a><script>console.log("ready")</script></body></html>`
	pc = playPage(context.Background(), link, "", false)
	time.Sleep(time.Second)
	if _, err := os.Stat(got); err == nil {
		os.Remove(got)
		t.Fatalf("the play's tap downloaded %s into the Downloads folder", name)
	}
	if !pc.OK {
		t.Fatalf("a download link: %+v", pc)
	}
}

// Which pages run code, and so are played: a script, a canvas or a handler in a tag.
func TestWhichPagesRunCode(t *testing.T) {
	for page, want := range map[string]bool{
		"<!doctype html><body><script>go()</script>":                               true,
		"<html><body><SCRIPT src=\"game.js\"></SCRIPT>":                            true,
		"<body><script type=\"module\">import * as THREE from \"three\";</script>": true,
		"<body><svg><script>1</script></svg>":                                      true,
		"<body><canvas id=\"c\"></canvas>":                                         true,
		"<body\nonload=\"init()\"><h1>Hi</h1>":                                     true,
		"<body><button class=\"b\" onclick=\"go()\">Go</button>":                   true,
		"<!doctype html><body><h1>Sam Example</h1><img src=\"photo.jpg\">":         false,
		"<body><noscript>Turn on JavaScript</noscript><p>Turn on=off</p>":          false,
		"<body><a href=\"x\" data-onclick=\"y\">x</a><p>&lt;script&gt;</p>":        false,
		"<body><style>.scripts { color: red }</style><div class=\"canvas-wrap\">":  false,
	} {
		if runsCode(page) != want {
			t.Errorf("%q runs code: %v", page, !want)
		}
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
	if got := quoteLines([]string{"console error: The scene can't be drawn: Pixel.lien is not a function (the page, line 4, column 5) (`pixel.js`, line 172)"}, page)[0]; !strings.HasSuffix(got, "(`pixel.js`, line 172). Line 4 is `let zombies = [];`") {
		t.Errorf("a console error that names the place itself: %q", got)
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
	const begins = "The page you wrote "
	broke, off := strings.TrimSuffix(strings.TrimPrefix(pageFixAsk, begins), "."), strings.TrimSuffix(strings.TrimPrefix(pageOffAsk, begins), ".")
	if !strings.Contains(string(js), "p.value = `"+begins+"${(pc.problems || []).length ? \""+broke+"\" : \""+off+"\"}. ") {
		t.Fatalf("web/app.js's fixpage no longer begins %q, or %q", pageFixAsk, pageOffAsk)
	}
	if !asksForFix(pageFixAsk+" x") || !asksForFix(" "+pageOffAsk+" x") || asksForFix("The page you wrote runs fine.") {
		t.Error("asksForFix knows other words")
	}
}

// A script error that stopped a page is told before what its 3D scene lacks, which comes of it.
func TestAScriptErrorIsToldBeforeWhatComesOfIt(t *testing.T) {
	blank, wide, dark, script, second, console := "it looks blank", inScene+"Everything is drawn 60% too wide", inScene+"There's no light", "script error: a is not defined", "script error: b is not defined", "console error: x"
	for _, c := range []struct{ in, want []string }{
		{[]string{blank, wide, dark, script, console}, []string{blank, script, wide, dark, console}},
		{[]string{wide, script, second}, []string{script, second, wide}},
		{[]string{wide, console}, []string{wide, console}},
		{[]string{script, wide}, []string{script, wide}},
		{nil, nil},
	} {
		if got := causeFirst(slices.Clone(c.in)); !slices.Equal(got, c.want) {
			t.Errorf("%q\nbecomes %q\nwant    %q", c.in, got, c.want)
		}
	}
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	pc := playPage(context.Background(), groundPage("0, 1, 2, 1, 3, 2", "setTimeout(() => lamp.on(), 300);"), "", false)
	if len(pc.Problems) != 2 || !strings.HasPrefix(pc.Problems[0], "script error: ") || !strings.HasPrefix(pc.Problems[1], inScene+"Nothing of `earth`") {
		t.Errorf("a page with both: %q", pc.Problems)
	}
}

// A start screen whose button isn't in the middle of the window kept the play from the game behind it (Dec 26): its
// button is pressed, whatever word it has, and nothing else is.
func TestThePlayPressesAStartButton(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page := func(body, script string) string {
		return `<!DOCTYPE html><html><head><style>html,body{margin:0;height:100%}canvas{display:block;width:100%;height:100%}
.over{position:fixed;inset:0;background:#0008;color:#fff;padding-top:55vh;text-align:center}.hidden{display:none}</style></head><body><canvas id="c" width="640" height="400"></canvas>` + body + `<script>
const c = document.getElementById("c").getContext("2d"); let on = false, x = 0;
(function draw() { x += on ? 3 : 1; c.fillStyle = "#245"; c.fillRect(0, 0, 640, 400); c.fillStyle = "#fc6"; c.fillRect(x % 600, 100 + 40 * Math.sin(x / 20), 60, 60); requestAnimationFrame(draw); })();
` + script + `</script></body></html>`
	}
	const breaks = `document.querySelectorAll("button, a").forEach((b) => b.onclick = () => { document.querySelector(".over")?.remove(); throw new Error(b.id + " was pressed"); });`
	const over = `<div class="over"><h1>The voyage</h1>`
	for name, c := range map[string]struct{ page, pressed, broke string }{
		"a word of its own":        {page(over+`<button id="b1">Cast off</button></div>`, breaks), "“Cast off”", "b1 was pressed"},
		"after what only explains": {page(over+`<button id="b1">How to play</button><button id="b2">Options</button><button id="b3">Down into the deep</button></div>`, breaks), "“Down into the deep”", "b3 was pressed"},
		"start among several":      {page(over+`<button id="b1">Easy</button><button id="b2">▶ Start game</button></div>`, breaks), "“▶ Start game”", "b2 was pressed"},
		"beside the canvas":        {page(`<div style="position:absolute;bottom:0"><button id="b1">Reset</button><button id="b2">Start</button></div>`, breaks), "“Start”", "b2 was pressed"},
		"two screens":              {page(over+`<button id="b1">Continue</button></div>`, `b1.onclick = () => { document.querySelector(".over").innerHTML = '<button id="b2">The red ship</button>'; b2.onclick = () => { throw new Error("aboard"); }; };`), "“Continue”, pressed “The red ship”", "aboard"},
		"nothing that starts":      {page(`<div style="position:absolute;bottom:0"><button id="b1">Reset</button><button id="b2">Start over from the saved game</button></div>`, breaks), "", ""},
		"only what takes away":     {page(over+`<button id="b1">Clear all</button></div>`, breaks), "", ""},
		"started by a key":         {page(over+`<button id="b1">Cast off</button></div>`, breaks+`addEventListener("keydown", () => document.querySelector(".over")?.remove());`), "", ""},
		"a hidden one, and greyed": {page(over+`<button id="b1" style="opacity:0">Go</button><button id="b2" disabled>Go</button></div>`, breaks), "", ""},
		"the game's own display":   {page(`<div style="position:fixed;inset:0"><span>Score 0</span><button id="b1">Inventory</button></div>`, breaks), "", ""},
		"and one under its start": {page(`<div style="position:fixed;inset:0"><span>Score 0</span><button id="b1">New game</button></div>`+over+`<button id="b2">Cast off</button></div>`,
			`b1.onclick = () => { throw new Error("b1 was pressed"); }; b2.onclick = () => document.querySelector(".over").remove();`), "“Cast off”", ""},
		"a frame that holds the canvas": {strings.Replace(page(`<button id="b1" style="position:absolute;top:0;left:0">Inventory</button></div>`, breaks), "<canvas", `<div style="position:absolute;inset:0;background:#123"><canvas`, 1), "", ""},
		"a shade over the game":         {page(`<div style="position:fixed;inset:0;pointer-events:none;background:linear-gradient(#0000,#0008)"><button id="b1" style="pointer-events:auto">Inventory</button></div>`, breaks), "", ""},
		"a panel in the middle":         {page(`<div class="over" style="inset:auto;left:35%;top:40%;width:30%;padding:9vh 0"><h1>The voyage</h1><button id="b1">Down we go</button></div>`, breaks), "“Down we go”", "b1 was pressed"},
		"a page that isn't a game": {`<!DOCTYPE html><html><body style="margin:0"><section style="min-height:100vh;background:#234;color:#fff"><h1>Firewood, dry and split</h1><button id="b1">Get a quote</button></section>
<script>b1.onclick = () => { throw new Error("b1 was pressed"); };</script></body></html>`, "", ""},
		"one that stays where it is": {page(over+`<button id="b1">Go on</button></div>`, `let n = 0; b1.onclick = () => { if (n++) throw new Error("pressed twice"); };`), "“Go on”", ""},
		"a title without a backdrop": {page(`<div class="over" style="background:none"><h2>The voyage</h2><button id="b1">Down we go</button></div>`, breaks), "“Down we go”", "b1 was pressed"},
		"a button under the canvas":  {page(`<button id="b1" style="position:absolute;top:0;z-index:-1">Start</button>`, breaks), "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pc := playPage(context.Background(), c.page, t.TempDir(), false)
			said := "tapped the middle of its canvas"
			if !strings.Contains(c.page, "<canvas") {
				said = "tapped the middle of the page"
			}
			if c.pressed != "" {
				said += ", pressed " + c.pressed
			}
			said += ", then held the arrow keys"
			if !strings.Contains(pc.Played, said) || pc.OK != (c.broke == "") || c.broke != "" && !strings.Contains(strings.Join(pc.Problems, "\n"), c.broke) {
				t.Errorf("%q: %v (%s)", pc.Played, pc.Problems, pc.Why)
			}
		})
	}
}

// A library that takes its time isn't the page's fault (Dec 26, a Wi-Fi that stood still for half a minute): the page gets
// as long again, and when even that isn't enough, it couldn't be played now. Nobody is told that it broke.
func TestAPageWaitsForItsLibrary(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	const wait = 2 * time.Second
	gone := make(chan struct{})
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		switch {
		case strings.HasPrefix(r.URL.Path, "/slow"):
			select {
			case <-time.After(wait * 3 / 2):
			case <-gone:
			}
		case strings.HasPrefix(r.URL.Path, "/never"):
			<-gone
		}
		if strings.HasSuffix(r.URL.Path, ".js") {
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, "export const far = 3;")
		}
	}))
	t.Cleanup(func() { close(gone); far.Close() })
	page := func(what string) string {
		return `<!DOCTYPE html><html><body><h1>The lighthouse</h1><p>A light over the bay, all night long.</p><canvas id="c" width="300" height="200"></canvas>` + strings.ReplaceAll(what, "FAR", far.URL) + `</body></html>`
	}
	const drawn = `const g = document.getElementById("c").getContext("2d"); g.fillStyle = "#fc6"; g.fillRect(0, 0, 100 * far, 80);`
	for name, c := range map[string]struct {
		page    string
		offline bool
		says    string
	}{
		"slow":              {page(`<script type="module">import { far } from "FAR/slow.js"; ` + drawn + `</script>`), false, ""},
		"slow, and broken":  {page(`<script type="module">import { far } from "FAR/slow.js"; ` + drawn + ` nothing.there();</script>`), false, "nothing is not defined"},
		"never":             {page(`<script type="module">import { far } from "FAR/never.js"; ` + drawn + `</script>`), true, ""},
		"never, a picture":  {page(`<script type="module">import { far } from "FAR/quick.js"; ` + drawn + `</script><img src="FAR/never.png">`), false, "it hadn't finished loading after 2 seconds"},
		"a loop of its own": {page(`<script type="module" src="FAR/never.js"></script><script>const far = 2; ` + drawn + ` for (;;) far.toString();</script>`), false, "a script on it runs without end"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), pagePlayTime)
			defer cancel()
			rig, why := startPageRig(ctx, false, playSwitches...)
			if rig == nil {
				t.Fatal(why)
			}
			defer rig.stop()
			rig.loads = wait
			rig.asPlay(ctx)
			dir := t.TempDir()
			run := rig.run(ctx, c.page, dir, dir, pagePlayScript, "the play")
			got := strings.Join(run.Problems, "\n")
			if run.Offline != c.offline || (c.says == "") != (got == "") || !strings.Contains(got, c.says) {
				t.Errorf("offline %v, %q", run.Offline, got)
			}
		})
	}
}

// The play sends its keys where a person's go, to an element: a page asks its keys e.target.matches("input"), which the
// document itself can't answer, and was told that it breaks (Dec 29 2026).
func TestThePlaysKeysGoToAnElement(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page := "<!doctype html>\n<html><body><input id=q><p id=o></p><script>document.addEventListener('keydown', (e) => { if (!e.target.matches('input') && e.key === ' ') document.getElementById('o').textContent = 'Paused.'; });</script></body></html>"
	if pc := playPage(context.Background(), page, "", false); !pc.OK || pc.Why != "" {
		t.Errorf("%+v", pc)
	}
}
