package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A page in a chat has somewhere to keep things, for as long as it's shown (page_storage.go).

// storageDeeds are what pages do with a storage, one after the other. Each gives what came of it, or its error.
const storageDeeds = `(() => {
  const L = localStorage, S = sessionStorage, sorted = (o) => JSON.stringify(Object.entries(o).sort());
  const deeds = [
    () => [L.length, S.length, L.getItem("none"), L.none, typeof L.none, "none" in L],
    () => L.setItem("a", 1),
    () => [L.length, L.getItem("a"), L.a, L["a"], typeof L.a, "a" in L, L.hasOwnProperty("a")],
    () => { L.b = { x: 1 }; L["c d"] = null; L.setItem("t", true); return [L.b, L["c d"], L.t, L.length]; },
    () => { L.setItem("list", JSON.stringify([1, { two: "zwei €" }])); return JSON.parse(L.getItem("list")); },
    () => [Object.keys(L).sort(), Object.values(L).sort(), sorted(L), sorted({ ...L }), sorted(JSON.parse(JSON.stringify(L)))],
    () => { const k = []; for (const x in L) k.push(x); return k.sort(); },
    () => { const k = []; for (let i = 0; i < L.length; i++) k.push(L.key(i)); return k.sort(); },
    () => [L.key(99), L.key(-1), typeof L.key("0"), Reflect.ownKeys(L).sort()],
    () => [delete L.a, L.a, L.getItem("a"), delete L.never, L.length],
    () => [L.removeItem("b"), L.removeItem("never"), L.b, L.length],
    () => [L instanceof Storage, String(L), Object.prototype.toString.call(L), L.constructor === Storage, Object.getPrototypeOf(L) === Storage.prototype],
    () => [typeof L.getItem, L.getItem === Storage.prototype.getItem, L.getItem.name, L.setItem.length, L.getItem.length, L.key.length, L.clear.length, "getItem" in L, L.hasOwnProperty("getItem"), "length" in L],
    () => { Storage.prototype.setObject = function (k, v) { this.setItem(k, JSON.stringify(v)); }; Storage.prototype.getObject = function (k) { return JSON.parse(this.getItem(k)); }; L.setObject("o", { p: [1] }); const got = [L.o, L.getObject("o")]; delete Storage.prototype.setObject; delete Storage.prototype.getObject; return got; },
    () => { const get = L.getItem.bind(L), { setItem } = L; setItem.call(L, "bound", "1"); return [get("bound"), Storage.prototype.getItem.call(L, "list").length]; },
    () => { const { getItem } = L; return getItem("list"); },
    () => L.setItem("alone"),
    () => L.getItem(),
    () => L.key(),
    () => L.setItem("s", Symbol("q")),
    () => { L.getItem = 5; const was = [typeof L.getItem, L.length, Object.keys(L).includes("getItem")]; delete L.getItem; return [was, typeof L.getItem, L.length]; },
    () => { L.setItem("getItem", "kept"); L.setItem("length", "kept"); const got = [typeof L.getItem, L.getItem("getItem"), L.getItem("length"), typeof L.length, Object.keys(L).length === L.length]; L.removeItem("getItem"); L.removeItem("length"); return [got, L.length]; },
    () => { const n = L.length; L.length = 99; return [L.length === n, L.getItem("length")]; },
    () => { "use strict"; try { L.length = 99; return "set"; } catch (e) { return e.name; } },
    () => { L.toString = "words"; const was = [typeof L.toString, L.getItem("toString")]; delete L.toString; return [was, typeof L.toString]; },
    () => { const like = Object.create(L); like.own = 1; return [like.own, L.own, L.getItem("own"), like.list === L.list]; },
    () => Object.getOwnPropertyDescriptor(L, "list"),
    () => { const d = Object.getOwnPropertyDescriptor(window, "localStorage"); return [typeof d.get, typeof d.set, d.enumerable, d.configurable]; },
    () => { window.localStorage = { mine: 1 }; return [localStorage === L, localStorage.mine]; },
    () => { "use strict"; window.localStorage = 5; },
    () => { try { Object.freeze(L); return "frozen"; } catch (e) { return e.name; } },
    () => [Object.assign(L, { z: 9 }) === L, L.z, Object.defineProperty(L, "d", { value: 7, configurable: true, enumerable: true, writable: true }).d, L.getItem("d")],
    () => { L[12] = "n"; L[""] = "nothing"; L["ключ 😀"] = "значение"; return [L[12], L["12"], L.getItem(12), L.getItem(""), L[""], L["ключ 😀"], L.length]; },
    () => { const way = Symbol("way"); L[way] = 3; return [L[way], L.length, L[Symbol.iterator] === undefined]; },
    () => { S.setItem("a", "of the session"); return [S.a, L.a, S === L, sessionStorage === S, S.length]; },
    () => { L.a = "x"; L.a = "y"; L.a += "z"; L.n = 1; L.n++; L.n = +L.n + 1; return [L.a, L.n, typeof L.n]; },
    () => [L.clear(), L.length, Object.keys(L), S.length],
    () => { L.setItem("k", "x".repeat(5 * 1024 * 1024 - 1)); return L.k.length; },
    () => L.setItem("k", "x".repeat(5 * 1024 * 1024)),
    () => { try { L.setItem("more", "1"); return "there was room"; } catch (e) { return [e.name, e.code, e instanceof DOMException, L.k.length, L.more]; } },
    () => { L.k = "y"; L.more = "1"; return [L.k, L.more, L.length]; },
    () => { L.clear(); S.clear(); return [L.length, S.length]; },
  ];
  return JSON.stringify(deeds.map((d) => { try { const got = d(); return got === undefined ? "nothing" : got; } catch (e) { return e.name + ": " + e.message; } }));
})()`

// storageRig is a hidden Chrome with a page open, in a sandbox as a chat's pages are or not, and a way to ask it something.
func storageRig(t *testing.T, sandboxed bool, page string) (ask func(js string) string, again func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sandboxed {
			w.Header().Set("Content-Security-Policy", previewCSP)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(withStorage(page)))
	}))
	t.Cleanup(srv.Close)
	rig, why := startPageRig(ctx, false)
	if rig == nil {
		t.Fatal(why)
	}
	t.Cleanup(rig.stop)
	ask = func(js string) string {
		t.Helper()
		res, err := rig.cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": js, "returnByValue": true, "awaitPromise": true})
		var v struct {
			Result    struct{ Value any }
			Exception json.RawMessage `json:"exceptionDetails"`
		}
		if err != nil || json.Unmarshal(res, &v) != nil || v.Exception != nil {
			t.Fatalf("%.80s: %v %s", js, err, v.Exception)
		}
		return fmt.Sprint(v.Result.Value)
	}
	open := func(how string, params map[string]any) {
		t.Helper()
		if _, err := rig.cc.call(ctx, how, params); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(20 * time.Second); ask(`String(location.pathname === "/preview/x/" && document.readyState === "complete" && !window.wasHere)`) != "true"; time.Sleep(30 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the page never opened")
			}
		}
	}
	open("Page.navigate", map[string]any{"url": srv.URL + "/preview/x/"})
	return ask, func() { ask("window.wasHere = true"); open("Page.reload", nil) }
}

// The stand-in does what the browser's own does, thing for thing, down to what an error says.
func TestAStandInDoesWhatTheRealStorageDoes(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	const page = "<!doctype html>\n<html><head><title>x</title></head><body></body></html>"
	var got [2][]any
	for i, sandboxed := range []bool{false, true} {
		ask, _ := storageRig(t, sandboxed, page)
		own := `Function.prototype.toString.call(Object.getOwnPropertyDescriptor(window, "localStorage").get).includes("[native code]") && Function.prototype.toString.call(Storage.prototype.getItem).includes("[native code]")`
		if real := ask("String(" + own + ")"); real != fmt.Sprint(!sandboxed) {
			t.Fatalf("sandboxed %v: it has the browser's own: %s", sandboxed, real)
		}
		if err := json.Unmarshal([]byte(ask(storageDeeds)), &got[i]); err != nil {
			t.Fatal(err)
		}
	}
	if len(got[0]) < 35 || len(got[0]) != len(got[1]) {
		t.Fatalf("%d and %d answers", len(got[0]), len(got[1]))
	}
	for i := range got[0] {
		if real, ours := mustJSON(got[0][i]), mustJSON(got[1][i]); real != ours {
			t.Errorf("deed %d: the real one gives %.300s, ours %.300s", i, real, ours)
		}
	}
}

// A page that has the browser's own storage keeps it, and what it holds is there when it's loaded again. In a chat it isn't.
func TestAPageWithARealStorageKeepsIt(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	const page = `<!doctype html><html><head><title>x</title></head><body><script>window.first = localStorage.getItem("visits"); localStorage.visits = +(first || 0) + 1; sessionStorage.setItem("now", "yes");</script></body></html>`
	for _, sandboxed := range []bool{false, true} {
		ask, again := storageRig(t, sandboxed, page)
		is := func() string {
			return ask(`JSON.stringify([window.first, localStorage.visits, sessionStorage.now, document.scripts.length, document.documentElement.outerHTML === ` + jsArg(strings.TrimPrefix(page, "<!doctype html>")) + `])`)
		}
		if got := is(); got != `[null,"1","yes",1,true]` {
			t.Errorf("sandboxed %v: %s", sandboxed, got)
		}
		again()
		if got, want := is(), map[bool]string{true: `[null,"1","yes",1,true]`, false: `["1","2","yes",1,true]`}[sandboxed]; got != want {
			t.Errorf("sandboxed %v, loaded again: %s", sandboxed, got)
		}
	}
}

func TestOnOneLine(t *testing.T) {
	if strings.Contains(pageStorageJS, "\n") || strings.Contains(pageStorageJS, "//") || strings.Contains(strings.ToLower(pageStorageJS), "</script") || !strings.HasPrefix(pageStorageJS, "(() => {") {
		t.Errorf("%.200s", pageStorageJS)
	}
	for _, l := range strings.Split(pageStorageSource, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "//") && !strings.ContainsAny(l[len(l)-1:], ";{},[(") && !strings.HasSuffix(l, "}") {
			t.Errorf("a line that mustn't end there: %s", l)
		}
	}
}

// Whoever opens a page gets it with that first, on the line that's there, and not a byte of it changed; whoever reads it gets
// it as it's written.
func TestWhoGetsAPageWithSomewhereToKeepThings(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	here := httptest.NewServer(a.routes())
	defer here.Close()
	phone := httptest.NewServer(a.phones.guard(a.handler()))
	defer phone.Close()
	played := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.SetPathValue("token", strings.Split(r.URL.Path, "/")[2])
		r.SetPathValue("path", strings.Join(strings.Split(r.URL.Path, "/")[3:], "/"))
		a.servePlayed(w, r)
	}))
	defer played.Close()
	dir := t.TempDir()
	page := "<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<title>Habits</title>\n<script>\nconst had = localStorage.getItem('habits');\n</script>\n</head><body></body></html>\n"
	for rel, text := range map[string]string{"index.html": page, "about.htm": "<p>About</p><script>const other = '<html><head></head></html>';</script>", "part.html": "<li>One</li>", "app.js": "1;"} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reply, file := "/preview/"+a.previews.add(page, dir)+"/", "/preview/"+a.previews.addFile("index.html", dir)+"/"
	const inside = "<script>" // where the page's own comes
	window, frame, script, old := []string{"Sec-Fetch-Dest", "document"}, []string{"Sec-Fetch-Dest", "iframe"}, []string{"Sec-Fetch-Dest", "empty", "Accept", "*/*"}, []string{"Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"}
	for _, c := range []struct {
		what, base, path string
		by               []string
		gets             bool
	}{
		{"a reply's page in a window of its own", here.URL, reply, window, true},
		{"a reply's page in the chat", here.URL, reply + "?in=chat", frame, true},
		{"a page in the folder, in a window of its own", here.URL, file, window, true},
		{"a page in the folder, in the chat", here.URL, file + "index.html?in=chat", frame, true},
		{"a page it leads to", here.URL, file + "about.htm", window, true},
		{"a page in a frame of its own", here.URL, reply + "about.htm", frame, true},
		{"on a phone, whose browser says nothing of it", phone.URL, reply + "?in=chat", old, true},
		{"on a phone, from the folder", phone.URL, file + "about.htm", old, true},
		{"read by its own script", here.URL, file + "part.html", script, false},
		{"itself, read by its own script", here.URL, reply, script, false},
		{"read by a program", here.URL, file, nil, false},
		{"its script", here.URL, file + "app.js", []string{"Sec-Fetch-Dest", "script"}, false},
		{"opened by a hidden Chrome", played.URL, reply, window, false},
		{"from the folder, by a hidden Chrome", played.URL, file + "about.htm", window, false},
	} {
		req, _ := http.NewRequest("GET", c.base+c.path, nil)
		for i := 0; i+1 < len(c.by); i += 2 {
			req.Header.Set(c.by[i], c.by[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		got, rel := string(b), strings.Trim(strings.Split(c.path, "?")[0][len(reply):], "/")
		want := page
		if rel != "" && rel != "index.html" {
			w, _ := os.ReadFile(filepath.Join(dir, rel))
			want = string(w)
		}
		at := strings.Index(got, "<script>"+pageStorageJS+"</script>")
		if (at >= 0) != c.gets || res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox allow-scripts") || strings.Contains(res.Header.Get("Content-Security-Policy"), "same-origin") {
			t.Errorf("%s: %d, gets it: %v, %q", c.what, res.StatusCode, at >= 0, res.Header.Get("Content-Security-Policy"))
			continue
		}
		if own := strings.Index(got, "const had"); at >= 0 && own >= 0 && own < at {
			t.Errorf("%s: it comes after a script of the page's", c.what)
		}
		if own := strings.Index(got, "const other"); at >= 0 && own >= 0 && (own < at || !strings.HasSuffix(got, want[strings.Index(want, "<script>"):])) {
			t.Errorf("%s: it stands in a script of the page's: %q", c.what, got[own:])
		}
		if bare := strings.Replace(got, "<script>"+pageStorageJS+"</script>", "", 1); !strings.Contains(c.path, "in=chat") && c.base != phone.URL && bare != want {
			t.Errorf("%s: the rest of it has changed: %q", c.what, bare)
		}
		if at >= 0 && !strings.Contains(c.path, "in=chat") && c.base != phone.URL && strings.Count(got[:strings.LastIndex(got, inside)], "\n") != strings.Count(want[:strings.LastIndex(want, inside)], "\n") {
			t.Errorf("%s: its lines have moved", c.what)
		}
	}
}

// storedPage is a page that lives on what it keeps, the way models write them: nothing of it works where that throws.
const storedPage = `<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Habits</title></head>
<body><h1>Habits</h1><input id="name" placeholder="New habit"><button id="add">Add</button><ul id="list"></ul>
<script>
let habits = JSON.parse(localStorage.getItem("habits") || '["Read"]');
const save = () => { localStorage.setItem("habits", JSON.stringify(habits)); localStorage.visits = +(localStorage.visits || 0) + 1; };
const tell = () => parent.postMessage({ habits: habits.length, kept: JSON.parse(localStorage.habits).length, visits: localStorage.visits }, "*");
function draw() { document.getElementById("list").innerHTML = habits.map((h) => "<li>" + h + "</li>").join(""); save(); tell(); }
document.getElementById("add").onclick = () => { habits.push(document.getElementById("name").value || "Run"); draw(); };
addEventListener("message", (e) => { if (e.data === "add") document.getElementById("add").click(); });
draw();
</script></body></html>`

// Whatever plays a page lets it keep things as well: what's tried is what's shown.
func TestWhateverPlaysAPageLetsItKeepThings(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ctx := context.Background()
	a, folder := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1"), t.TempDir()
	for rel, text := range map[string]string{"index.html": storedPage, "broken.html": strings.Replace(storedPage, "\ndraw();\n", "\ndraw(); nothing.here();\n", 1)} {
		if err := os.WriteFile(filepath.Join(folder, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if pc := playPage(ctx, storedPage, "", false); !pc.OK || pc.Why != "" {
		t.Errorf("the play: %+v", pc)
	}
	if r := triedAlone(triedPage{html: storedPage}); len(r.Faults) > 0 || r.Why != "" || r.used() < 2 {
		t.Errorf("the round: %s", faultsSaid(r))
	}
	for _, set := range []int{toolSetVersion, 7} {
		ts := &toolSet{app: a, folder: folder, set: set}
		if got, _, bad := toolCall(t, ts, "check_page", `{"path":"index.html"}`); bad || !strings.Contains(got, "No script errors") || strings.Contains(got, "sandboxed") {
			t.Errorf("check_page of set %d: %s", set, got)
		}
		// What's given to a page there leaves its errors where they are.
		if got, _, _ := toolCall(t, ts, "check_page", `{"path":"broken.html"}`); !strings.Contains(got, "nothing is not defined") || !strings.Contains(got, "(`broken.html`, line 11, column 9)") {
			t.Errorf("where an error is, by check_page of set %d: %s", set, got)
		}
	}
	if s := walkSite(ctx, folder, []string{"index.html"}, false, nil); len(s.Pages) != 1 || s.Why != "" || strings.Contains(mustJSON(s), "rror") {
		t.Errorf("check_site: %s", mustJSON(s))
	}
	root := t.TempDir()
	dir := writeTestSkill(t, root, "habits", "Habits.", "", storedPage, `T.assert(JSON.parse(localStorage.getItem("habits")).length === 1 && localStorage.length === 2 && document.querySelectorAll("li").length === 1, "it keeps what it has"); return "ok";`)
	if c := checkSkillDir(nil, dir); c.Status != "passed" {
		t.Errorf("a skill's test: %s", mustJSON(c))
	}
}

// In a chat, in a real (hidden) browser: a page in a reply and one in the folder run and keep things, and it's said once how
// long. Loaded again they begin with nothing. In a window of its own a page runs just so.
func TestAPageInAChatKeepsThingsUntilItsLoadedAgain(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a, srv, sess, folder := chatServer(t)
	if err := os.WriteFile(filepath.Join(folder, "habits.html"), []byte(storedPage), 0o644); err != nil {
		t.Fatal(err)
	}
	reply := "Here it is.\n\n```html\n" + storedPage + "\n```"
	if _, err := a.sessions.Edit(sess.ID, func(s *Session) {
		s.Folder = folder
		s.Messages = []SessionMessage{{Role: "user", Content: "a habit tracker"}, {Role: "assistant", Content: reply},
			{Role: "user", Content: "as a file"}, {Role: "assistant", Content: "It's in habits.html.", Rounds: []ToolRound{{Calls: []ToolCall{{Name: "write_file", File: "habits.html", Sum: "x", Result: "Saved."}}}}}}
	}); err != nil {
		t.Fatal(err)
	}
	p := openPage(t, srv.URL)
	p.eval(`document.querySelector("#setup").hidden = true; window.told = new Map(); addEventListener("message", (e) => { if (e.data && e.data.habits) told.set(e.source, e.data); }); window.frames_ = () => [...document.querySelectorAll("#messages .preview iframe")]; window.says = (i) => { const f = frames_()[i], d = f && told.get(f.contentWindow); return d ? [d.habits, d.kept, d.visits].join() : ""; }; 1`)
	p.press(`.modes [data-view="chat"]`)
	p.eval(`openSession("` + sess.ID + `").then(() => { for (const b of document.querySelectorAll('#messages [data-code-act="preview"]')) if (!b.closest(".previewing")) b.click(); return 1; })`)
	p.untilTrue(`says(0) === "1,1,1"`, "showing the reply's page, with what it keeps")
	p.eval(`document.querySelector("#messages .pagefile").scrollIntoView(); 1`) // it's shown once it's in view
	p.untilTrue(`says(0) === "1,1,1" && says(1) === "1,1,1"`, "showing the one in the folder too")
	p.eval(`for (const f of frames_()) f.contentWindow.postMessage("add", "*"); 1`)
	p.untilTrue(`says(0) === "2,2,2" && says(1) === "2,2,2"`, "keeping one more in each")
	const line = "What this page saves is gone once it's loaded again here. Opened as a file in a browser, it keeps it."
	p.untilTrue(`document.querySelectorAll(".preview-keeps").length === 1`, "saying how long that lasts")
	if got := p.eval(`document.querySelector("#messages .code .preview + .preview-keeps").textContent`); got != line {
		t.Errorf("it says %q", got)
	}
	p.eval(`told.clear(); for (const b of document.querySelectorAll('#messages [data-code-act="reload"]')) b.click(); 1`)
	p.untilTrue(`says(0) === "1,1,1" && says(1) === "1,1,1"`, "beginning anew")
	time.Sleep(700 * time.Millisecond)
	if n := p.eval(`document.querySelectorAll(".preview-keeps").length`); n != "1" {
		t.Errorf("it's said %s times", n)
	}
	if got := p.eval(`const n = document.querySelector(".preview-keeps"), b = n.closest(".code"), seen = () => getComputedStyle(n).display; const was = seen(); b.classList.remove("previewing"); const code = seen(); b.classList.add("previewing"); [was, code, seen()].join()`); got != "block,none,block" {
		t.Errorf("it shows with the page, and not with its code: %s", got)
	}
	links := p.eval(`[...document.querySelectorAll("#messages .preview-bar a[href*='/preview/']")].map((a) => a.href).join(" ")`)
	if errs := p.errors(); errs != "" {
		t.Errorf("the page's own errors: %s", errs)
	}
	for _, u := range strings.Fields(links) {
		p.call("Page.navigate", map[string]any{"url": u})
		p.untilTrue(`location.pathname.startsWith("/preview/") && document.querySelectorAll("li").length === 1`, "open in a window of its own")
		if got := p.eval(`document.querySelector("#add").click(); [document.querySelectorAll("li").length, JSON.parse(localStorage.habits).length, localStorage instanceof Storage, document.scripts.length].join()`); got != "2,2,true,1" {
			t.Errorf("in a window of its own: %s", got)
		}
	}
	if n := len(strings.Fields(links)); n != 2 {
		t.Errorf("%d links to a window of its own", n)
	}
	if s, _ := a.sessions.Get(sess.ID); s.Messages[1].Content != reply {
		t.Error("the reply has changed")
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "habits.html")); string(b) != storedPage {
		t.Error("the file has changed")
	}
}
