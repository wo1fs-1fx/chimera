package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What one computer built is tried out (hydra_tried.go): what breaks goes back to its model once, and the page is held against
// how it was before a change stays.

// triedShop is a small page the way a model writes one: a share is opened with a click, a number typed in, and Buy breaks,
// since it goes by a name that's only set by "Sell". One of its lists is filled by a line of its own.
const triedShop = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Little exchange</title>
<style>
body { margin: 0; padding: 16px; font: 16px system-ui; }
.card { padding: 10px; border: 1px solid #999; margin: 6px 0; cursor: pointer; }
#one[hidden] { display: none; }
</style>
</head>
<body>
<h1>Little exchange</h1>
<p>Cash: <b id="cash"></b></p>
<label>City <select id="city"></select></label>
<label>Second city <select id="second"></select></label>
<div id="list"></div>
<section id="one" hidden>
  <h2 id="name"></h2>
  <label>How many <input id="many" type="number" min="1"></label>
  <button id="buy">Buy</button>
  <p id="said"></p>
</section>
<script>
const SHARES = { ACME: 20, BOLT: 45, CORK: 8 }, CITIES = ["Lisbon", "Oslo", "Quito", "Perth"];
let cash = 1000, open = null, trade = null;
const $ = (id) => document.getElementById(id);
const options = CITIES.map((c) => "<option>" + c + "</option>").join("");
$("city").innerHTML = options;
$("second").innerHTML = options;
function price(name) { return SHARES[name].toFixed(2); }
function show() {
  $("cash").textContent = "$" + cash.toFixed(2);
  $("list").innerHTML = Object.keys(SHARES).map((s) => "<div class='card' data-s='" + s + "'>" + s + " $" + price(s) + "</div>").join("");
  for (const c of document.querySelectorAll(".card")) c.onclick = () => { open = c.dataset.s; $("one").hidden = false; $("name").textContent = open; };
}
$("buy").onclick = () => {
  const n = +$("many").value;
  if (!n) { $("said").textContent = "Say how many."; return; }
  cash -= n * price(trade);
  $("said").textContent = "Bought " + n + " of " + open + ".";
  show();
};
show();
</script>
</body>
</html>`

const (
	triedAskShop = "Build me a small stock exchange with made-up prices."
	triedSaysIt  = "Here's your little exchange: open a share, say how many, and buy.\n\n```html\n" + triedShop + "\n```\n\nHave fun with it."
	triedMend    = "Buy goes by the share that's open now.\n\n<<<<<<< FIND\n  cash -= n * price(trade);\n=======\n  cash -= n * price(open);\n>>>>>>> END"
	// the same, with the line gone that fills the second list
	triedBadMend = triedMend + "\n\n<<<<<<< FIND\n$(\"second\").innerHTML = options;\n=======\n>>>>>>> END"
)

var triedMended = strings.Replace(triedShop, "price(trade)", "price(open)", 1)

func triedOf(t *testing.T, m SessionMessage) *PageTried {
	t.Helper()
	if m.PageCheck == nil || m.PageCheck.Tried == nil {
		t.Fatalf("nothing says how the page was tried out: %s", mustJSON(m.PageCheck))
	}
	return m.PageCheck.Tried
}

// Buy breaks, and the model that wrote the page hears of exactly that: what was done, what happened, and the line. Its edit
// goes in, the page is tried out again, and the reply holds the page as it is then, with the words it had.
func TestWhatOneComputerBuiltIsTriedOut(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	o.next(toolsSay(triedSaysIt), toolsSay(triedMend))
	s, m := send(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true, Thinking: "off"})
	reqs, _, left := o.got()
	if len(reqs) != 2 || left != 0 {
		t.Fatalf("%d requests, %d answers left: %s", len(reqs), left, mustJSON(m.PageCheck))
	}
	told := lastOf(reqs[1])
	for _, want := range []string{"Your page was tried out in a hidden browser", "This broke:\n\n1. The page was opened, then “", "“3” was typed in “How many”, then “Buy” was pressed. What happened: script error: Uncaught TypeError: Cannot read properties of undefined (reading 'toFixed') (the page, line 32",
		"Line 32 is `function price(name) { return SHARES[name].toFixed(2); }`", "`cash -= n * price(trade);`", "Change nothing else.", "<<<<<<< FIND"} {
		if !strings.Contains(told, want) {
			t.Errorf("it isn't told %q:\n%s", want, told)
		}
	}
	// It thinks over a mend, also where the chat has it write at once.
	if msgs := msgsOf(reqs[1]); len(msgs) < 3 || msgs[len(msgs)-2]["content"] != triedSaysIt || ctxOf(reqs[1]) != ctxOf(reqs[0]) || reqs[0]["think"] != false || reqs[1]["think"] == false {
		t.Errorf("it's asked with %d messages, window %v (%v), think %v", len(msgs), ctxOf(reqs[1]), ctxOf(reqs[0]), reqs[1]["think"])
	}
	if want := strings.Replace(triedSaysIt, triedShop, triedMended, 1); m.Content != want || m.Status != "" {
		t.Errorf("the reply: %s", m.Content)
	}
	got := triedOf(t, m)
	if len(got.Mended) != 1 || got.Mended[0] != "a script error when “Buy” was pressed" || len(got.Broke) > 0 || got.Back != "" || got.Used < 5 || !m.PageCheck.OK || len(m.PageCheck.Problems) > 0 {
		t.Errorf("how it went: %s", mustJSON(m.PageCheck))
	}
	if len(s.Messages) != 2 {
		t.Errorf("the chat has %d messages", len(s.Messages))
	}
	// The next message sends the page as it is now, and not a word of this.
	o.next(toolsSay("Yes."))
	send(chatReq{SessionID: s.ID, Message: "Thank you.", Model: "eyes:12b", Here: true, Hydra: true})
	reqs, _, _ = o.got()
	if b := mustJSON(reqs[0]["messages"]); len(reqs) != 1 || !strings.Contains(b, "price(open)") || strings.Contains(b, "tried out") {
		t.Errorf("the next turn: %s", b)
	}
	// Without Hydra nothing of it happens: the page is only played.
	o.next(toolsSay(triedSaysIt), toolsSay(triedMend))
	_, m = send(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true})
	if _, _, left = o.got(); left != 1 || m.Content != triedSaysIt || m.PageCheck == nil || m.PageCheck.Tried != nil {
		t.Errorf("without Hydra: %d left, %s", left, mustJSON(m.PageCheck))
	}
	_ = a
}

// A mend that takes something else away is taken back, whatever it mended. The reply says so, and what still breaks can be
// sent on by hand, as ever.
func TestAMendThatLosesSomethingIsTakenBack(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	o.next(toolsSay(triedSaysIt), toolsSay(triedBadMend))
	_, m := send(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true})
	got := triedOf(t, m)
	if m.Content != triedSaysIt || len(got.Mended) > 0 || len(got.Broke) != 1 || got.Back != "“Second city” had fewer choices" || m.PageCheck.OK ||
		len(m.PageCheck.Problems) != 1 || !strings.Contains(m.PageCheck.Problems[0], "“Buy” was pressed") {
		t.Errorf("%s\n%s", mustJSON(m.PageCheck), m.Content)
	}
	if reqs, _, left := o.got(); len(reqs) != 2 || left != 0 {
		t.Errorf("it goes back once: %d requests, %d left", len(reqs), left)
	}

	// With Keep improving it goes back again, and hears why its change was taken back.
	o.next(toolsSay(triedSaysIt), toolsSay(triedBadMend), toolsSay(triedMend), toolsSay("Nothing more."))
	_, m = send(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true, Better: true})
	reqs, _, left := o.got()
	if len(reqs) != 3 || left != 1 {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(m.PageCheck))
	}
	told := lastOf(reqs[2])
	for _, want := range []string{"Your change was tried out as well, and it's taken back: the page is as before it. It did this besides:\n- The list `#second` has 0 choices, where it had 4.\n\nSo this is still to be put right, without that:\n\n1. The page was opened"} {
		if !strings.Contains(told, want) {
			t.Errorf("it isn't told %q:\n%s", want, told)
		}
	}
	if got = triedOf(t, m); !strings.Contains(m.Content, triedMended) || len(got.Mended) != 1 || len(got.Broke) > 0 || got.Back != "" {
		t.Errorf("%s", mustJSON(m.PageCheck))
	}
}

// What the model answers with may be of no use. Then the page stays as it was.
func TestAMendThatIsntOne(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	for _, c := range []struct {
		name    string
		answers []toolsReply
		not     string
	}{
		{"it says that all is well", []toolsReply{toolsSay("Buy works as it should.")}, "it changed nothing"},
		{"its edits fit nowhere, twice", []toolsReply{toolsSay(strings.ReplaceAll(triedMend, "price(trade)", "cost(trade)")), toolsSay("<<<<<<< FIND\nnothing like it\n=======\nx\n>>>>>>> END")}, "its changes didn't fit the page"},
		{"it breaks as before", []toolsReply{toolsSay(strings.ReplaceAll(triedMend, "price(open)", "price(trade || null)"))}, "its change didn't mend it"},
	} {
		o.next(append([]toolsReply{toolsSay(triedSaysIt)}, c.answers...)...)
		_, m := send(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true})
		got := triedOf(t, m)
		if _, _, left := o.got(); left != 0 || m.Content != triedSaysIt || got.Not != c.not || len(got.Broke) != 1 || len(got.Mended) > 0 || m.Status != "" {
			t.Errorf("%s: %d left, %s", c.name, left, mustJSON(m.PageCheck))
		}
	}
}

// A page that works, one that runs no code, and a reply without a page: nothing goes back.
func TestNothingGoesBackWithoutAFault(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	o.next(toolsSay(strings.Replace(triedSaysIt, triedShop, triedMended, 1)), toolsSay(triedMend))
	_, m := send(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true})
	got := triedOf(t, m)
	if _, _, left := o.got(); left != 1 || !m.PageCheck.OK || len(got.Broke)+len(got.Mended) > 0 || got.Not+got.Back != "" || got.Used < 5 {
		t.Errorf("%s", mustJSON(m.PageCheck))
	}
	for _, words := range []string{"A share is a part of a company.", "```html\n<!doctype html>\n<html><body><h1>undefined</h1><p>No script here.</p></body></html>\n```"} {
		o.next(toolsSay(words), toolsSay(triedMend))
		_, m := send(chatReq{Message: "What's a share?", Model: "eyes:12b", Here: true, Hydra: true})
		if _, _, left := o.got(); left != 1 || m.PageCheck != nil || m.Content != words {
			t.Errorf("%q: %d left, %s", words[:20], left, mustJSON(m.PageCheck))
		}
	}
	// No Chrome on this computer: the reply is as it always was.
	t.Setenv("CHIMERA_CHROME", "/no/chrome/here")
	o.next(toolsSay(triedSaysIt), toolsSay(triedMend))
	_, m = send(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true})
	if _, _, left := o.got(); left != 1 || m.Content != triedSaysIt || m.Status != "" || m.PageCheck == nil || m.PageCheck.Tried != nil {
		t.Errorf("with no Chrome: %d left, %s", left, mustJSON(m))
	}
}

// ---------- a page in the chat's folder ----------

// toolArgsOf is a call's arguments.
func toolArgsOf(v map[string]any) string { b, _ := json.Marshal(v); return string(b) }

// triedFolderChat is a chat with tools and a folder of its own.
func triedFolderChat(t *testing.T) string {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func fileIn(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		return "(" + err.Error() + ")"
	}
	return string(b)
}

// A model with tools leaves its page in the chat's folder. What breaks in it goes back to it before the person gets its
// answer, it mends its files, and the person gets the answer it had given, not what it says of the mend.
func TestAPageInTheFolderIsTriedOut(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	page, script, _ := strings.Cut(triedShop, "<script>\n")
	script, rest, _ := strings.Cut(script, "</script>")
	page += "<script src=\"shop.js\"></script>" + rest
	const said = "Your little exchange is in `index.html`: open a share, say how many, and buy."
	dir := triedFolderChat(t)
	o.next(callsTool("write_file", toolArgsOf(map[string]any{"path": "index.html", "content": page}), "write_file", toolArgsOf(map[string]any{"path": "shop.js", "content": script})), toolsSay(said),
		callsTool("edit_file", toolArgsOf(map[string]any{"path": "shop.js", "old_string": "price(trade)", "new_string": "price(open)"})), toolsSay("Buy goes by the open share now."))
	s, m := send(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true, ToolsOn: true, Folder: dir})
	reqs, _, left := o.got()
	if len(reqs) != 4 || left != 0 {
		t.Fatalf("%d requests, %d answers left: %s", len(reqs), left, mustJSON(m))
	}
	told := lastOf(reqs[2])
	for _, want := range []string{"[Chimera: before the person gets this, your page was tried out", "“Buy” was pressed. What happened: script error: Uncaught TypeError", "(`shop.js`, line 7, column ", "Line 7 of `shop.js` is `function price(name)", "with your tools"} {
		if !strings.Contains(told, want) {
			t.Errorf("it isn't told %q:\n%s", want, told)
		}
	}
	if m.Content != said || m.Status != "" || fileIn(t, dir, "shop.js") != strings.Replace(script, "price(trade)", "price(open)", 1) || fileIn(t, dir, "index.html") != page {
		t.Errorf("the reply: %q\n%s", m.Content, fileIn(t, dir, "shop.js"))
	}
	if got := triedOf(t, m); got.File != "index.html" || len(got.Mended) != 1 || len(got.Broke) > 0 || !m.PageCheck.OK {
		t.Errorf("%s", mustJSON(m.PageCheck))
	}
	// The next turn knows what it did.
	o.next(toolsSay("Yes."))
	send(chatReq{SessionID: s.ID, Message: "Thank you.", Model: "eyes:12b", Here: true, Hydra: true})
	if reqs, _, _ = o.got(); len(reqs) != 1 || !strings.Contains(mustJSON(reqs[0]["messages"]), "price(open)") {
		t.Errorf("the next turn: %s", mustJSON(reqs))
	}
}

// Its change takes something away, and it had left a file of its own for testing: all of it goes back, what it had is kept
// with the old versions, and the chat's later turns know.
func TestTheFolderGoesBackToHowItWas(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	dir := triedFolderChat(t)
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("Mine."), 0o644); err != nil {
		t.Fatal(err)
	}
	const said = "It's in `index.html`."
	bad := strings.Replace(triedMended, "$(\"second\").innerHTML = options;\n", "", 1)
	o.next(callsTool("write_file", toolArgsOf(map[string]any{"path": "index.html", "content": triedShop})), toolsSay(said),
		callsTool("write_file", toolArgsOf(map[string]any{"path": "index.html", "content": bad, "mode": "replace"}), "write_file", toolArgsOf(map[string]any{"path": "probe.html", "content": "<p>a try</p>"})), toolsSay("Done."))
	s, m := send(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true, ToolsOn: true, Folder: dir})
	if m.Content != said || fileIn(t, dir, "index.html") != triedShop || !strings.HasPrefix(fileIn(t, dir, "probe.html"), "(") || fileIn(t, dir, "notes.txt") != "Mine." {
		t.Errorf("%q, %s, %s", m.Content, fileIn(t, dir, "probe.html"), fileIn(t, dir, "index.html"))
	}
	if got := triedOf(t, m); got.Back != "“Second city” had fewer choices" || len(got.Broke) != 1 || m.PageCheck.OK {
		t.Errorf("%s", mustJSON(m.PageCheck))
	}
	kept := 0
	_ = filepath.Walk(filepath.Join(a.dataDir, "write-history"), func(p string, st os.FileInfo, err error) error {
		if b, err := os.ReadFile(p); err == nil && (string(b) == bad || string(b) == "<p>a try</p>") {
			kept++
		}
		return nil
	})
	if kept != 2 {
		t.Errorf("%d of the two files it had are kept", kept)
	}
	o.next(toolsSay("Yes."))
	send(chatReq{SessionID: s.ID, Message: "Thank you.", Model: "eyes:12b", Here: true, Hydra: true})
	if reqs, _, _ := o.got(); !strings.Contains(mustJSON(reqs[0]["messages"]), "your change was tried out as well, and it's taken back, since “Second city” had fewer choices. The files are as they were before it.") {
		t.Errorf("the next turn doesn't know: %s", mustJSON(reqs[0]["messages"]))
	}
}

// While it mends the page, the person isn't asked for anything: a command to test it with waited for a yes, and the reply with
// it (Dec 29 2026). It goes on without, and can ask again in its next reply.
func TestNobodyIsAskedWhileItMends(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	dir := triedFolderChat(t)
	const said = "It's in `index.html`."
	o.next(callsTool("write_file", toolArgsOf(map[string]any{"path": "index.html", "content": triedShop})), toolsSay(said),
		callsTool("write_file", toolArgsOf(map[string]any{"path": "index.html", "content": triedMended, "mode": "replace"})), callsTool("run_command", toolArgsOf(map[string]any{"command": "touch made.txt"})), toolsSay("Done."))
	gen, err := a.gens.Start(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true, ToolsOn: true, Folder: dir})
	if err != nil {
		t.Fatal(err)
	}
	_, ch := gen.Subscribe()
	asked := ""
	for ev := range ch {
		if ev.Type == "ask" && ev.Ask != nil {
			asked = ev.Ask.Title
			_ = gen.answer(ev.Ask.ID, AskAnswer{})
		}
		if ev.Type == "done" || ev.Type == "error" || ev.Type == "cancelled" {
			break
		}
	}
	gen.Unsubscribe(ch)
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	m := s.Messages[1]
	if got := triedOf(t, m); asked != "" || len(got.Mended) != 1 || m.Content != said || fileIn(t, dir, "index.html") != triedMended || !strings.HasPrefix(fileIn(t, dir, "made.txt"), "(") {
		t.Errorf("asked %q; %q %s", asked, m.Content, mustJSON(m.PageCheck))
	}
	if gen.mu.Lock(); gen.nobody {
		t.Error("nobody is there any more")
	}
	gen.mu.Unlock()
	if reqs, _, left := o.got(); left != 0 || !strings.Contains(mustJSON(reqs[4]["messages"]), "Go on without it") {
		t.Errorf("%d left: %s", left, lastOf(reqs[len(reqs)-1]))
	}
}

// Stop while it's at the files: they're whole again, and the answer it had given is there.
func TestStopWhileItMendsTheFiles(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	dir := triedFolderChat(t)
	const said = "It's in `index.html`."
	half := strings.Replace(triedShop, "show();\n</script>", "</script>", 1)
	begun := make(chan bool, 1)
	slow := toolsSay("Nearly done.")
	slow.wait, slow.then = 20*time.Second, func(map[string]any) { begun <- true }
	o.next(callsTool("write_file", toolArgsOf(map[string]any{"path": "index.html", "content": triedShop})), toolsSay(said),
		callsTool("write_file", toolArgsOf(map[string]any{"path": "index.html", "content": half, "mode": "replace"})), slow)
	gen, err := a.gens.Start(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true, ToolsOn: true, Folder: dir})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-begun:
	case <-time.After(90 * time.Second):
		t.Fatal("it was never asked to go on")
	}
	if fileIn(t, dir, "index.html") != half {
		t.Fatal("it hasn't changed the file yet")
	}
	t0 := time.Now()
	if err := a.gens.Cancel(gen.id); err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	m := s.Messages[1]
	if fileIn(t, dir, "index.html") != triedShop || m.Content != said || m.Status != "" || time.Since(t0) > 8*time.Second {
		t.Errorf("after %v: %q %q, the file is whole: %v", time.Since(t0), m.Status, m.Content, fileIn(t, dir, "index.html") == triedShop)
	}
	if got := triedOf(t, m); got.Not != "it was stopped" || len(got.Broke) != 1 {
		t.Errorf("%s", mustJSON(m.PageCheck))
	}
}

// Stop while the page is tried out, or while its mend is written: the reply is done, with the page it had.
func TestStopWhileItIsTriedOut(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	slow := toolsSay(triedMend)
	begun := make(chan bool, 4)
	slow.wait, slow.then = 20*time.Second, func(map[string]any) { begun <- true }
	for _, during := range []string{"Trying out", "Having it mended"} {
		o.next(toolsSay(triedSaysIt), slow)
		gen, err := a.gens.Start(chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true})
		if err != nil {
			t.Fatal(err)
		}
		_, ch := gen.Subscribe()
		for ev := range ch {
			if ev.Type == "status" && strings.HasPrefix(ev.Reason, during) {
				if during != "Trying out" {
					<-begun
				}
				break
			}
		}
		t0 := time.Now()
		if err := a.gens.Cancel(gen.id); err != nil {
			t.Fatal(err)
		}
		gen.Unsubscribe(ch)
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		if m := s.Messages[1]; m.Content != triedSaysIt || m.Status != "" || time.Since(t0) > 8*time.Second {
			t.Errorf("stopped at %q, after %v: %q %s", during, time.Since(t0), m.Status, mustJSON(m.PageCheck))
		}
	}
}

// Which page of a folder a reply is about.
func TestWhichPageIsTriedOut(t *testing.T) {
	dir := triedFolderChat(t)
	began := time.Now()
	write := func(rel, text string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code := func(js string) string {
		return "<!doctype html><html><body><h1>x</h1><script>" + js + "</script></body></html>"
	}
	write("index.html", "<!doctype html><html><body><h1>x</h1><script src=\"app.js\"></script></body></html>")
	write("app.js", "document.title = 'x';")
	write("about.html", code("1"))
	write("plain.html", "<!doctype html><html><body><p>No script.</p></body></html>")
	write("games/snake.html", code("2"))
	write("runs/1/index.html", code("3"))
	old := time.Now().Add(-time.Hour)
	for _, rel := range []string{"index.html", "app.js", "about.html", "plain.html", "games/snake.html", "runs/1/index.html"} {
		if err := os.Chtimes(filepath.Join(dir, rel), old, old); err != nil {
			t.Fatal(err)
		}
	}
	wrote := func(rels ...string) (r []ToolRound) {
		for _, rel := range rels {
			r = append(r, ToolRound{Calls: []ToolCall{{Name: "write_file", File: rel, Sum: "x"}}})
		}
		return r
	}
	for _, c := range []struct {
		rounds []ToolRound
		want   string
	}{
		{wrote("index.html"), "index.html"}, {wrote("app.js"), "index.html"}, {wrote("about.html"), "about.html"}, {wrote("about.html", "app.js"), "index.html"},
		{wrote("games/snake.html"), "games/snake.html"}, {wrote("plain.html"), ""}, {wrote("notes.txt"), ""}, {nil, ""},
		{[]ToolRound{{Calls: []ToolCall{{Name: "read_file"}}}}, ""}, {[]ToolRound{{Calls: []ToolCall{{Name: "run_command"}}}}, ""},
	} {
		if got := triedPageIn(dir, c.rounds, began); got != c.want {
			t.Errorf("%s: %q, not %q", mustJSON(c.rounds), got, c.want)
		}
	}
	write("app.js", "document.title = 'y';") // by a script it ran
	if got := triedPageIn(dir, []ToolRound{{Calls: []ToolCall{{Name: "run_command"}}}}, began.Add(-time.Second)); got != "index.html" {
		t.Errorf("made by a script: %q", got)
	}
	if got := triedPageIn("", wrote("index.html"), began); got != "" {
		t.Errorf("no folder: %q", got)
	}
}

// What's put back, and what somebody else has changed meanwhile.
func TestPuttingAFolderBack(t *testing.T) {
	a, _ := engineApp(t, nil)
	dir := triedFolderChat(t)
	put := func(rel, text string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("a.js", "one")
	put("b.js", "one")
	put("photo.png", "not really")
	was := folderNow(dir)
	if !was.same(folderNow(dir)) {
		t.Fatal("it isn't the same as itself")
	}
	put("a.js", "by the model")
	put("b.js", "by the person")
	put("new.js", "by the model")
	put("mine.js", "by the person")
	os.Remove(filepath.Join(dir, "photo.png")) // what isn't words isn't kept, so it can't come back
	if was.same(folderNow(dir)) {
		t.Error("four changes, and it's the same")
	}
	not := was.putBack(a, dir, func(_ string, data []byte, _ bool) bool { return string(data) == "by the model" })
	if !slices.Equal(not, []string{"`b.js`"}) || fileIn(t, dir, "a.js") != "one" || fileIn(t, dir, "b.js") != "by the person" || !strings.HasPrefix(fileIn(t, dir, "new.js"), "(") || fileIn(t, dir, "mine.js") != "by the person" {
		t.Errorf("not %v; a %q, b %q, new %q, mine %q", not, fileIn(t, dir, "a.js"), fileIn(t, dir, "b.js"), fileIn(t, dir, "new.js"), fileIn(t, dir, "mine.js"))
	}
}

// What the person sees of it: one line under the reply, in plain words, and the button that sends on what still breaks. In a
// real (hidden) browser.
func TestTheLineOnAPageThatWasTriedOut(t *testing.T) {
	triedChrome(t)
	a, srv, sess, _ := chatServer(t)
	const broke = "The page was opened, then “Buy” was pressed. What happened: script error: Uncaught ReferenceError: x is not defined (the page, line 12, column 4). Line 12 is `x.go();`"
	lines := []struct {
		check             PageCheck
		says, more, sends string
	}{
		{PageCheck{OK: true, Tried: &PageTried{Used: 14}}, "Tried out at two sizes: 14 buttons and fields, nothing broke.", "", ""},
		{PageCheck{OK: true, Tried: &PageTried{Bare: true}}, "Opened at two sizes, and nothing broke. There was nothing on it to press or fill in.", "", ""},
		{PageCheck{OK: true, Tried: &PageTried{Used: 1, Mended: []string{"a script error when “Buy” was pressed", "a script error when “Buy” was pressed"}}}, "Tried out at two sizes: 1 button or field. 1 thing broke and is mended: a script error when “Buy” was pressed.", "", ""},
		{PageCheck{Problems: []string{broke}, Tried: &PageTried{Used: 14, Mended: []string{"it was too wide for a narrow window"}, Broke: []string{"a script error when “Buy” was pressed"}, Back: "“Second city” had fewer choices"}},
			"Tried out at two sizes: 14 buttons and fields. 1 thing broke and is mended: it was too wide for a narrow window. 1 more broke: a script error when “Buy” was pressed. Its mend was taken back, since with it “Second city” had fewer choices. So the page is as it was before that.", "", pageFixAsk},
		{PageCheck{Problems: []string{broke}, Tried: &PageTried{Used: 14, File: "index.html", Broke: []string{"a script error when “Buy” was pressed"}, Not: "it changed nothing"}},
			"Tried out at two sizes: 14 buttons and fields. 1 thing broke: a script error when “Buy” was pressed. That isn't mended: it changed nothing.", "", "Chimera tried out `index.html` the way somebody would who has just got it, and this broke:"},
		{PageCheck{Problems: []string{"script error: Uncaught Error: late (the page, line 3, column 1)"}, Tried: &PageTried{Used: 2}}, "Tried out at two sizes: 2 buttons and fields, nothing broke. But when it was played for a few seconds, something did:", "script error: Uncaught Error: late (the page, line 3, column 1)", pageFixAsk},
	}
	if _, err := a.sessions.Edit(sess.ID, func(s *Session) {
		s.Messages = nil
		for i, l := range lines {
			s.Messages = append(s.Messages, SessionMessage{Role: "user", Content: triedAskShop}, SessionMessage{Role: "assistant", Content: "It's done.", PageCheck: &lines[i].check})
			_ = l
		}
	}); err != nil {
		t.Fatal(err)
	}
	p := openPage(t, srv.URL)
	p.eval(`document.querySelector("#setup").hidden = true; 1`)
	p.press(`.modes [data-view="chat"]`)
	p.eval(`openSession("` + sess.ID + `").then(() => 1)`)
	p.untilTrue(`document.querySelectorAll("#messages .page-told:not([hidden])").length === `+strconv.Itoa(len(lines)), "showing the lines")
	for i, l := range lines {
		var got struct {
			Says, More, Kind string
			Button           bool
		}
		_ = json.Unmarshal([]byte(p.eval(`(() => { const b = document.querySelectorAll("#messages .page-told:not([hidden])")[`+strconv.Itoa(i)+`], m = b.querySelector(".pt-more"), f = b.querySelector("[data-msg-act=fixpage]");
  return JSON.stringify({ says: b.lastElementChild.firstChild.data, more: m ? m.innerText : "", kind: b.className, button: !!f }); })()`)), &got)
		if got.Says != l.says || got.More != l.more || got.Button != (l.sends != "") || strings.Contains(got.Kind, "ok") != l.check.OK {
			t.Errorf("%d: %+v", i, got)
		}
		if l.sends == "" {
			continue
		}
		asks := p.eval(`(() => { const b = document.querySelectorAll("#messages .page-told:not([hidden])")[` + strconv.Itoa(i) + `], p = document.querySelector("#prompt"); p.value = ""; b.querySelector("[data-msg-act=fixpage]").click(); const v = p.value; p.value = ""; return v; })()`)
		if !strings.HasPrefix(asks, l.sends) || !strings.Contains(asks, "\n- "+l.check.Problems[0]) {
			t.Errorf("%d sends %q", i, asks)
		}
	}
	if file := os.Getenv("CHIMERA_TRIED_PICTURE"); file != "" { // to look at them
		p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1000, "height": 1500, "deviceScaleFactor": 2, "mobile": false})
		var shot struct{ Data []byte }
		_ = json.Unmarshal(p.call("Page.captureScreenshot", map[string]any{"format": "png"}), &shot)
		_ = os.WriteFile(file, shot.Data, 0o644)
	}
	if errs := p.errors(); errs != "" {
		t.Errorf("the page's own errors: %s", errs)
	}
}

// planMend is an edit to triedPlanner, as a model gives it.
func planMend(from, to string) string {
	return "Mended.\n\n<<<<<<< FIND\n" + from + "\n=======\n" + to + "\n>>>>>>> END"
}

const (
	planBest  = `$("best").onclick = () => { $("found").textContent = "Best: day " + result.day; };`
	planWorst = `$("worst").onclick = () => { $("found").textContent = "Worst: day " + days.slice().sort((x, y) => x.high - y.high)[0].day; };`
)

// Once a mend stays and something still breaks, the page goes back a second time, and no more: often that lay behind what's
// mended now. To the person all of it is one story.
func TestAPageGoesBackASecondTime(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	reply := func(page string) string { return "Here it is.\n\n```html\n" + page + "\n```" }
	good := strings.Replace(planBest, "result.day", "top1().day", 1)
	further := strings.Replace(planBest, "result.day; }", "top1().day; mark(top1()); }", 1)
	badWorst := strings.Replace(planWorst, "days.slice()", "daily.slice()", 1)
	both := strings.Replace(triedPlanner, planWorst, badWorst, 1)
	const best, worst = "a script error when “Best day” was pressed", "a script error when “Worst day” was pressed"
	for _, c := range []struct {
		name          string
		page          string
		answers       []string // to the page's going back, one after the other
		left          int      // of them that weren't asked for
		is            string   // the page the person gets
		mended, broke []string
		back, not     string
	}{
		{"the next lay behind the first", triedPlanner, []string{planMend(planBest, further), planMend(further, good), planMend("x", "y")}, 1, strings.Replace(triedPlanner, planBest, good, 1), []string{best, best}, nil, "", ""},
		{"it mends one, then the other", both, []string{planMend(planBest, good), planMend(badWorst, planWorst), planMend("x", "y")}, 1, strings.Replace(triedPlanner, planBest, good, 1), []string{best, worst}, nil, "", ""},
		{"the second loses something", both, []string{planMend(planBest, good), planMend(badWorst, planWorst) + "\n\n<<<<<<< FIND\n[\"May\", \"June\", \"July\"]\n=======\n[\"May\"]\n>>>>>>> END"}, 0, strings.Replace(both, planBest, good, 1), []string{best}, []string{worst}, "“Month” had fewer choices", ""},
		{"the second only gets further", triedPlanner, []string{planMend(planBest, further), planMend(further, strings.Replace(further, "mark(", "note(", 1)), planMend("x", "y")}, 1, triedPlanner, nil, []string{best}, "", triedNoMend},
		{"the first mends nothing", both, []string{planMend("[\"May\", \"June\", \"July\"]", "[\"May\", \"June\", \"July\", \"August\"]"), planMend(planBest, good)}, 1, both, nil, []string{best, worst}, "", triedNoMend},
	} {
		say := []toolsReply{toolsSay(reply(c.page))}
		for _, a := range c.answers {
			say = append(say, toolsSay(a))
		}
		o.next(say...)
		_, m := send(chatReq{Message: "A weather planner, please.", Model: "eyes:12b", Here: true, Hydra: true})
		reqs, _, left := o.got()
		if got := triedOf(t, m); left != c.left || m.Content != reply(c.is) || !slices.Equal(got.Mended, c.mended) || !slices.Equal(got.Broke, c.broke) || got.Back != c.back || got.Not != c.not {
			t.Errorf("%s: %d answers left, the page is as wanted: %v; %s", c.name, left, m.Content == reply(c.is), mustJSON(m.PageCheck))
		}
		if c.name == "the next lay behind the first" {
			if told := lastOf(reqs[2]); !strings.Contains(told, "mark is not defined") || !strings.Contains(told, "Your page was tried out") || strings.Contains(told, "Your change was") {
				t.Errorf("what it's told the second time: %s", told)
			}
		}
	}
}

// With "Keep improving" it goes back three times, and a fourth when the third change stayed.
func TestAPageGoesBackAFourthTime(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	var buttons, js []string
	for i := range 5 {
		buttons = append(buttons, fmt.Sprintf("<button id=b%d>Do %c</button>", i, 'A'+i))
		js = append(js, fmt.Sprintf("document.getElementById('b%d').onclick = () => { thing%d.run(); };", i, i))
	}
	page := triedHTML(strings.Join(buttons, " ")+"<p id=o></p>", strings.Join(js, "\n"))
	say := []toolsReply{toolsSay("Here.\n\n```html\n" + page + "\n```")}
	for i := range 5 {
		say = append(say, toolsSay(planMend(js[i], fmt.Sprintf("document.getElementById('b%d').onclick = () => { document.getElementById('o').textContent = 'Done %d.'; };", i, i))))
	}
	o.next(say...)
	_, m := send(chatReq{Message: "A page with buttons, please.", Model: "eyes:12b", Here: true, Hydra: true, Better: true})
	_, _, left := o.got()
	if got := triedOf(t, m); len(got.Mended) != 4 || len(got.Broke) != 1 || got.Broke[0] != "a script error when “Do E” was pressed" || left != 1 {
		t.Errorf("%d answers left: %s", left, mustJSON(m.PageCheck))
	}
}

// In the chat's folder the model knows what it did: it's told that its change stays, and what still breaks.
func TestAPageInTheFolderGoesBackASecondTime(t *testing.T) {
	triedChrome(t)
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	dir := triedFolderChat(t)
	const said = "It's in `index.html`."
	badWorst := strings.Replace(planWorst, "days.slice()", "daily.slice()", 1)
	good := strings.Replace(planBest, "result.day", "top1().day", 1)
	o.next(callsTool("write_file", toolArgsOf(map[string]any{"path": "index.html", "content": strings.Replace(triedPlanner, planWorst, badWorst, 1)})), toolsSay(said),
		callsTool("edit_file", toolArgsOf(map[string]any{"path": "index.html", "old_string": planBest, "new_string": good})), toolsSay("The best day is found now."),
		callsTool("edit_file", toolArgsOf(map[string]any{"path": "index.html", "old_string": "daily.slice()", "new_string": "days.slice()"})), toolsSay("And the worst."))
	_, m := send(chatReq{Message: "A weather planner, please.", Model: "eyes:12b", Here: true, Hydra: true, ToolsOn: true, Folder: dir})
	reqs, _, left := o.got()
	if got := triedOf(t, m); left != 0 || len(got.Mended) != 2 || len(got.Broke) > 0 || m.Content != said || fileIn(t, dir, "index.html") != strings.Replace(triedPlanner, planBest, good, 1) {
		t.Fatalf("%d answers left; %q; %s", left, m.Content, mustJSON(m.PageCheck))
	}
	if told := lastOf(reqs[4]); !strings.HasPrefix(told, "[Chimera: before the person gets this, your page was tried out again the same way, with your change in it, which stays. This still breaks:") || !strings.Contains(told, "daily is not defined") {
		t.Errorf("the second time it's told %s", told)
	}
}
