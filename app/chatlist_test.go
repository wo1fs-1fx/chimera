package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func saveChat(t *testing.T, st *SessionStore, title string, msgs ...string) *Session {
	t.Helper()
	s := st.New()
	s.Title = title
	for i, m := range msgs {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		s.Messages = append(s.Messages, SessionMessage{Role: role, Content: m, At: time.Now()})
	}
	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	return s
}

// The list's light stands for a reply that's being written now, not for one that was cut off as Chimera was killed.
func TestTheListKnowsAReplyThatWasCutOff(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	for title, reply := range map[string]SessionMessage{"tea, cut off": {GenID: "g1"}, "tea": {GenID: "g2"}, "a tea guide": {TaskID: "t1"}, "a tea guide, cut off": {TaskID: "t2"}} {
		c := saveChat(t, a.sessions, title, "hi", "half of")
		if _, err := a.sessions.Edit(c.ID, func(s *Session) {
			s.Messages[1].Status, s.Messages[1].GenID, s.Messages[1].TaskID = "pending", reply.GenID, reply.TaskID
		}); err != nil {
			t.Fatal(err)
		}
		switch title {
		case "tea":
			a.gens.gens["g2"] = &generation{id: "g2", sessionID: c.ID, status: "running"}
		case "a tea guide":
			a.tasks.runs["t1"] = &taskRun{id: "t1", sessionID: c.ID}
		}
	}
	for _, path := range []string{"/api/sessions", "/api/sessions/search?q=tea"} {
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1"+path, nil))
		var list []SessionSummary
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 4 {
			t.Fatalf("%s: %v %s", path, err, w.Body)
		}
		for _, c := range list {
			if c.Pending == strings.Contains(c.Title, "cut off") {
				t.Errorf("%s: %q being written: %v", path, c.Title, c.Pending)
			}
		}
	}
}

func TestGroupsHoldChatsAndDeletingOneKeepsThem(t *testing.T) {
	st := NewSessionStore(t.TempDir())
	a, _ := st.AddGroup("  Acme   website ")
	b, _ := st.AddGroup("Blender")
	if a.Name != "Acme website" || !st.HasGroup(a.ID) {
		t.Fatalf("%+v", a)
	}
	if _, err := st.AddGroup("   "); err == nil {
		t.Fatal("a group with no name")
	}
	c := saveChat(t, st, "site", "make a site")
	if _, err := st.Edit(c.ID, func(s *Session) { s.Group = a.ID }); err != nil {
		t.Fatal(err)
	}
	name, folded, at := "Acme", true, 0
	if _, err := st.UpdateGroup(b.ID, nil, nil, &at); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateGroup(a.ID, &name, &folded, nil); err != nil {
		t.Fatal(err)
	}
	gs := st.Groups()
	if len(gs) != 2 || gs[0].ID != b.ID || gs[1].Name != "Acme" || !gs[1].Collapsed {
		t.Fatalf("%+v", gs)
	}
	if n := len(st.List()); n != 1 || len(st.cache) != 1 {
		t.Fatalf("the groups' own file was taken for a chat: %d in the list, %v", n, st.cache)
	}
	if err := st.DeleteGroup(a.ID); err != nil {
		t.Fatal(err)
	}
	s, err := st.Get(c.ID)
	if err != nil || s.Group != "" {
		t.Fatalf("the chat should stay, out of the group: %+v %v", s, err)
	}
	if st.HasGroup(a.ID) {
		t.Fatal("the group is still there")
	}
}

func TestTheListSeesChangesAndRenamesDontReorderIt(t *testing.T) {
	st := NewSessionStore(t.TempDir())
	older := saveChat(t, st, "older", "q")
	time.Sleep(20 * time.Millisecond)
	newer := saveChat(t, st, "newer", "q")
	l := st.List()
	if len(l) != 2 || l[0].ID != newer.ID {
		t.Fatalf("%+v", l)
	}
	time.Sleep(20 * time.Millisecond)
	if _, err := st.Edit(older.ID, func(s *Session) { s.Title = "older, renamed" }); err != nil {
		t.Fatal(err)
	}
	l = st.List()
	if l[0].ID != newer.ID || l[1].Title != "older, renamed" {
		t.Fatalf("a rename moved the chat or wasn't seen: %+v", l)
	}
	if err := st.Delete(newer.ID); err != nil {
		t.Fatal(err)
	}
	if l = st.List(); len(l) != 1 {
		t.Fatalf("%+v", l)
	}
	// groups.json sits in the same folder: it's not a chat.
	st.AddGroup("g")
	if l = st.List(); len(l) != 1 {
		t.Fatalf("groups.json listed as a chat: %+v", l)
	}
}

func TestSearchFindsTitlesAndWhatWasSaid(t *testing.T) {
	st := NewSessionStore(t.TempDir())
	saveChat(t, st, "Lift quote", "How tall is the JLG 600S?", "It reaches about sixty feet of platform height.")
	saveChat(t, st, "Other", "nothing here")
	r := st.Search("SIXTY feet")
	if len(r) != 1 || r[0].Title != "Lift quote" || !strings.Contains(r[0].Snippet, "sixty feet") {
		t.Fatalf("%+v", r)
	}
	if r = st.Search("other"); len(r) != 1 || r[0].Snippet != "" {
		t.Fatalf("title match: %+v", r)
	}
	if r = st.Search("   "); len(r) != 0 {
		t.Fatal("an empty search finds nothing")
	}
}

// chatServer is the app's API for these tests, with a chat that has a folder.
func chatServer(t *testing.T) (*App, *httptest.Server, *Session, string) {
	t.Helper()
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	folder := t.TempDir()
	os.MkdirAll(filepath.Join(folder, "assets"), 0o755)
	os.WriteFile(filepath.Join(folder, "assets", "logo.svg"), []byte("<svg/>"), 0o644)
	os.WriteFile(filepath.Join(folder, ".secret"), []byte("hidden"), 0o644)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	os.WriteFile(outside, []byte("not yours"), 0o644)
	os.Symlink(outside, filepath.Join(folder, "assets", "link.txt"))
	sess := saveChat(t, a.sessions, "site", "make a site")
	sess.Folder = folder
	a.sessions.Save(sess)
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	return a, srv, sess, folder
}

func call(t *testing.T, srv *httptest.Server, method, path string, body any, chimera bool) (int, http.Header, []byte) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, srv.URL+path, rd)
	if chimera {
		req.Header.Set("X-Chimera", "1")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, b
}

func TestAPreviewRunsSandboxedAndOnlySeesItsChatsFolder(t *testing.T) {
	_, srv, sess, _ := chatServer(t)
	page := `<!doctype html><html><body><img src="assets/logo.svg"></body></html>`
	if code, _, _ := call(t, srv, "POST", "/api/preview", map[string]string{"session_id": sess.ID, "html": page}, false); code != 403 {
		t.Fatalf("a preview without the X-Chimera header: %d", code)
	}
	code, _, b := call(t, srv, "POST", "/api/preview", map[string]string{"session_id": sess.ID, "html": page}, true)
	var r struct {
		URL    string `json:"url"`
		Folder bool   `json:"folder"`
	}
	json.Unmarshal(b, &r)
	if code != 200 || !strings.HasPrefix(r.URL, "/preview/") || !r.Folder {
		t.Fatalf("%d %s", code, b)
	}
	code, h, b := call(t, srv, "GET", r.URL, nil, false)
	csp := h.Get("Content-Security-Policy")
	if code != 200 || string(b) != page || !strings.HasPrefix(csp, "sandbox") || strings.Contains(csp, "allow-same-origin") || h.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("page: %d %q %q", code, csp, b)
	}
	if code, h, b = call(t, srv, "GET", r.URL+"assets/logo.svg", nil, false); code != 200 || string(b) != "<svg/>" || h.Get("Access-Control-Allow-Origin") != "*" || !strings.HasPrefix(h.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("asset: %d %q", code, b)
	}
	for _, p := range []string{".secret", "assets/link.txt", "assets/%2e%2e/.secret", "assets/..%2f..%2fx", "nope.png"} {
		if code, _, _ := call(t, srv, "GET", r.URL+p, nil, false); code != 404 {
			t.Errorf("%s: %d, want 404", p, code)
		}
	}
	if code, _, _ := call(t, srv, "GET", "/preview/0123456789abcdef0123456789abcdef/", nil, false); code != 404 {
		t.Errorf("an unknown preview: %d", code)
	}
}

// A page an engine wrote with its tools is shown from the chat's folder as it is there
// now (previewFile): sandboxed, its own folder's files beside it, a change on disk shown
// on reload, and nothing outside the folder or that isn't a page.
func TestAPageInTheChatsFolderIsShownAsItIsNow(t *testing.T) {
	a, srv, sess, folder := chatServer(t)
	os.MkdirAll(filepath.Join(folder, "game", "art"), 0o755)
	os.WriteFile(filepath.Join(folder, "game", "art", "fox.svg"), []byte("<svg id=fox/>"), 0o644)
	os.WriteFile(filepath.Join(folder, "game", "main.js"), []byte("let v = 1;"), 0o644)
	page := filepath.Join(folder, "game", "Fox Game.html")
	first := `<!doctype html><script src="main.js"></script><img src="art/fox.svg">`
	os.WriteFile(page, []byte(first), 0o644)
	show := func(sid, p string) (int, string, []byte) {
		t.Helper()
		code, _, b := call(t, srv, "POST", "/api/preview", map[string]string{"session_id": sid, "path": p}, true)
		var r struct {
			URL string `json:"url"`
		}
		json.Unmarshal(b, &r)
		return code, r.URL, b
	}
	code, u, b := show(sess.ID, "./game/Fox Game.html")
	if code != 200 || !strings.HasPrefix(u, "/preview/") || !strings.HasSuffix(u, "/game/Fox%20Game.html") {
		t.Fatalf("%d %s", code, b)
	}
	code, h, body := call(t, srv, "GET", u, nil, false)
	csp := h.Get("Content-Security-Policy")
	if code != 200 || string(body) != first || !strings.HasPrefix(csp, "sandbox") || strings.Contains(csp, "allow-same-origin") ||
		h.Get("Cache-Control") != "no-store" || !strings.HasPrefix(h.Get("Content-Type"), "text/html") {
		t.Fatalf("the page: %d %q %q %q", code, csp, h.Get("Cache-Control"), body)
	}
	base := u[:strings.LastIndex(u, "/")+1] // what its own links resolve against: its folder
	if code, h, body = call(t, srv, "GET", base+"art/fox.svg", nil, false); code != 200 || string(body) != "<svg id=fox/>" || !strings.HasPrefix(h.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("its picture: %d %q", code, body)
	}
	if code, h, _ = call(t, srv, "GET", base+"main.js", nil, false); code != 200 || h.Get("Cache-Control") != "no-store" {
		t.Fatalf("its script: %d %q", code, h.Get("Cache-Control"))
	}
	if _, h, _ = call(t, srv, "GET", base+"art/fox.svg", nil, false); h.Get("Cache-Control") != "private, max-age=300" {
		t.Fatalf("a picture is kept a while: %q", h.Get("Cache-Control"))
	}
	// Changed on disk (the model's edit_file, say): Reload shows it, as does the bare address.
	os.WriteFile(page, []byte("<!doctype html><p>changed</p>"), 0o644)
	if _, _, body = call(t, srv, "GET", u, nil, false); string(body) != "<!doctype html><p>changed</p>" {
		t.Fatalf("after a change: %q", body)
	}
	tok := strings.Split(strings.TrimPrefix(u, "/preview/"), "/")[0]
	if _, _, body = call(t, srv, "GET", "/preview/"+tok+"/", nil, false); string(body) != "<!doctype html><p>changed</p>" {
		t.Fatalf("the preview's own address: %q", body)
	}
	// An index.html is read from the folder too, not kept from when it was shown.
	os.WriteFile(filepath.Join(folder, "index.html"), []byte("<p>one</p>"), 0o644)
	_, u, _ = show(sess.ID, "index.html")
	os.WriteFile(filepath.Join(folder, "index.html"), []byte("<p>two</p>"), 0o644)
	if _, _, body = call(t, srv, "GET", u, nil, false); string(body) != "<p>two</p>" {
		t.Fatalf("index.html: %q", body)
	}
	// The path as the model's tools take it: its full path, backslashes.
	if code, _, b = show(sess.ID, filepath.Join(folder, "game", "Fox Game.html")); code != 200 {
		t.Fatalf("its full path: %d %s", code, b)
	}
	if code, _, b = show(sess.ID, `game\Fox Game.html`); code != 200 {
		t.Fatalf("backslashes: %d %s", code, b)
	}
	outside := filepath.Join(t.TempDir(), "elsewhere.html")
	os.WriteFile(outside, []byte("<p>not yours</p>"), 0o644)
	os.Symlink(outside, filepath.Join(folder, "link.html"))
	os.WriteFile(filepath.Join(folder, ".hidden.html"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(folder, "dir.html"), 0o755)
	big := filepath.Join(folder, "big.html")
	os.WriteFile(big, nil, 0o644)
	os.Truncate(big, previewMax+1)
	for p, want := range map[string]int{
		"../elsewhere.html": 403, "link.html": 403, ".hidden.html": 403, outside: 400,
		"assets/logo.svg": 400, "game": 400, "missing.html": 404, "dir.html": 404, "big.html": 413,
	} {
		if code, _, b := show(sess.ID, p); code != want {
			t.Errorf("%s: %d %s, want %d", p, code, b, want)
		}
	}
	other := saveChat(t, a.sessions, "no folder", "q")
	if code, _, _ := show(other.ID, "game/Fox Game.html"); code != 404 {
		t.Errorf("a chat with no folder: %d", code)
	}
	if code, _, _ := show("nosuchchat", "game/Fox Game.html"); code != 404 {
		t.Errorf("no such chat: %d", code)
	}
	if code, _, _ := call(t, srv, "POST", "/api/preview", map[string]string{"session_id": sess.ID, "path": "game/Fox Game.html"}, false); code != 403 {
		t.Errorf("without the X-Chimera header: %d", code)
	}
}

// Which pages the chat page offers under a reply (testdata/web_pages_test.js, with Node).
func TestThePageOffersThePagesAReplyWrote(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_pages_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

func TestSavingAPageNeedsAFolderAndAsksBeforeReplacing(t *testing.T) {
	a, srv, sess, folder := chatServer(t)
	path := "/api/sessions/" + sess.ID + "/save-page"
	if code, _, b := call(t, srv, "POST", path, map[string]any{"html": "<p>one</p>"}, true); code != 200 || !strings.Contains(string(b), "index.html") {
		t.Fatalf("%d %s", code, b)
	}
	code, _, b := call(t, srv, "POST", path, map[string]any{"html": "<p>two</p>"}, true)
	if code != 409 || !strings.Contains(string(b), `"exists":true`) {
		t.Fatalf("replacing without asking: %d %s", code, b)
	}
	if got, _ := os.ReadFile(filepath.Join(folder, "index.html")); string(got) != "<p>one</p>" {
		t.Fatalf("%q", got)
	}
	call(t, srv, "POST", path, map[string]any{"html": "<p>two</p>", "overwrite": true}, true)
	if got, _ := os.ReadFile(filepath.Join(folder, "index.html")); string(got) != "<p>two</p>" {
		t.Fatalf("%q", got)
	}
	if code, _, _ := call(t, srv, "POST", path, map[string]any{"html": "x", "name": "../../evil"}, true); code != 200 {
		t.Fatalf("a name with a path: %d", code)
	}
	if fileExists(filepath.Join(filepath.Dir(filepath.Dir(folder)), "evil.html")) || !fileExists(filepath.Join(folder, "evil.html")) {
		t.Fatal("the page was saved outside the chat's folder")
	}
	// A link that something left where Chimera writes first isn't written through.
	theirs := filepath.Join(t.TempDir(), "theirs.txt")
	if err := errors.Join(os.WriteFile(theirs, []byte("theirs"), 0o600), os.Symlink(theirs, filepath.Join(folder, "index.html.tmp"))); err != nil {
		t.Fatal(err)
	}
	if code, _, b := call(t, srv, "POST", path, map[string]any{"html": "<p>three</p>", "overwrite": true}, true); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	if b, _ := os.ReadFile(theirs); string(b) != "theirs" || fileOrDir(filepath.Join(folder, "index.html.tmp")) {
		t.Fatalf("written through a link: %q", b)
	}
	if st, err := os.Lstat(filepath.Join(folder, "index.html")); err != nil || !st.Mode().IsRegular() || st.Size() != int64(len("<p>three</p>")) {
		t.Fatalf("the page: %v %v", st, err)
	}
	other := saveChat(t, a.sessions, "no folder", "q")
	if code, _, _ := call(t, srv, "POST", "/api/sessions/"+other.ID+"/save-page", map[string]any{"html": "x"}, true); code != 409 {
		t.Fatalf("a chat with no folder: %d", code)
	}
}

func TestTheSidebarAPIRenamesMovesAndDeletes(t *testing.T) {
	a, srv, sess, _ := chatServer(t)
	code, _, b := call(t, srv, "POST", "/api/chat-groups", map[string]any{"name": "Acme", "move": []string{sess.ID}}, true)
	var g ChatGroup
	json.Unmarshal(b, &g)
	if code != 200 || g.ID == "" {
		t.Fatalf("%d %s", code, b)
	}
	if s, _ := a.sessions.Get(sess.ID); s.Group != g.ID {
		t.Fatal("the chat wasn't moved into the new group")
	}
	if code, _, _ := call(t, srv, "PATCH", "/api/sessions/"+sess.ID, map[string]any{"title": "  New   name "}, true); code != 200 {
		t.Fatal(code)
	}
	if s, _ := a.sessions.Get(sess.ID); s.Title != "New name" || !s.Named {
		t.Fatalf("%+v", s)
	}
	if code, _, _ := call(t, srv, "PATCH", "/api/sessions/"+sess.ID, map[string]any{"folder": "/no/such/folder"}, true); code != 400 {
		t.Fatalf("a missing folder: %d", code)
	}
	if code, _, _ := call(t, srv, "PATCH", "/api/sessions/"+sess.ID, map[string]any{"group": "nosuchgroup"}, true); code != 404 {
		t.Fatalf("a missing group: %d", code)
	}
	two := saveChat(t, a.sessions, "two", "q")
	code, _, b = call(t, srv, "POST", "/api/sessions/delete", map[string]any{"ids": []string{sess.ID, two.ID, "bad!id"}}, true)
	if code != 200 || !strings.Contains(string(b), `"deleted":2`) {
		t.Fatalf("%d %s", code, b)
	}
	if len(a.sessions.List()) != 0 {
		t.Fatal("chats left after deleting them")
	}
	if code, _, _ := call(t, srv, "DELETE", "/api/chat-groups/"+g.ID, nil, true); code != 200 {
		t.Fatal(code)
	}
}
