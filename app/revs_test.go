package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// counted gives what was counted since the last call: the kinds, and the chats.
func toldParts(a *App) func() (kinds, chats []string) {
	_, seq := a.revs.since(-1)
	return func() (kinds, chats []string) {
		var says revSays
		says, seq = a.revs.since(seq)
		for k := range says.N {
			kinds = append(kinds, k)
		}
		for id := range says.Chats {
			chats = append(chats, id)
		}
		slices.Sort(kinds)
		slices.Sort(chats)
		return kinds, chats
	}
}

// A window told of a change asks for the chat at once. The reply, or the long task, has to be known
// as being written by then: one nobody writes reads as "Interrupted", and was saved that way.
func TestAReplyIsKnownBeforeItsChatIsSaved(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	defer func() { a.gens.StopAll(2 * time.Second); a.tasks.CancelAll(); a.tasks.waitKept(2 * time.Second) }()
	sess := saveChat(t, a.sessions, "game", "make a game")
	var mu sync.Mutex
	pending, unknown := 0, 0
	a.revs.heard = func(kind, chat string) { // under the store's lock: the chat is read from its file
		if kind != revChats {
			return
		}
		b, err := os.ReadFile(filepath.Join(a.dataDir, "sessions", chat+".json"))
		if err != nil {
			t.Error(err)
			return
		}
		var s Session
		if err := json.Unmarshal(b, &s); err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, m := range s.Messages {
			if m.Status != "pending" {
				continue
			}
			pending++
			if (m.GenID == "" || a.gens.Get(m.GenID) == nil) && (m.TaskID == "" || a.tasks.Get(m.TaskID) == nil) {
				unknown++
			}
		}
	}
	seen := func(what string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if pending == 0 || unknown > 0 {
			t.Errorf("%s: saved pending %d times, %d of them with nobody writing it", what, pending, unknown)
		}
		pending, unknown = 0, 0
	}
	gen, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "make it faster", Model: "nobody", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	seen("a reply in a chat")
	waitFinal(t, gen)
	if _, err := a.gens.Start(chatReq{Message: "a new chat", Model: "nobody", Here: true}); err != nil {
		t.Fatal(err)
	}
	seen("a new chat's reply")
	if _, err := a.tasks.Start(taskReq{Goal: "write three functions"}); err != nil {
		t.Fatal(err)
	}
	seen("a long task")
	a.revs.mu.Lock()
	a.revs.heard = nil
	a.revs.mu.Unlock()

	// One whose chat can't be saved doesn't stay in the list of what's being written.
	a.gens.StopAll(2 * time.Second)
	a.tasks.CancelAll()
	a.tasks.waitKept(2 * time.Second)
	under := func() (gens, runs int) {
		a.gens.mu.Lock()
		defer a.gens.mu.Unlock()
		a.tasks.mu.Lock()
		defer a.tasks.mu.Unlock()
		return len(a.gens.gens), len(a.tasks.runs)
	}
	gens, runs := under()
	dir := filepath.Join(a.dataDir, "sessions")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if _, err := a.gens.Start(chatReq{Message: "a new chat", Model: "nobody", Here: true}); err == nil {
		t.Error("a chat was saved in a folder nothing can be written to")
	}
	if _, err := a.tasks.Start(taskReq{Goal: "write three functions"}); err == nil {
		t.Error("a task's chat was saved in a folder nothing can be written to")
	}
	if g, r := under(); g != gens || r != runs {
		t.Errorf("what couldn't be saved is still counted as being written: %d and %d, then %d and %d", gens, runs, g, r)
	}
}

// Two windows send in one chat at the same moment, as messages or as a long task: one is started and is in
// the chat with its reply, and the others are refused, never saved over each other. A new chat's messages
// have nobody to wait for, and the chat takes the next message as ever.
func TestTwoWindowsSendingAtOnceNeverSaveOverEachOther(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	defer func() { a.gens.StopAll(2 * time.Second); a.tasks.CancelAll(); a.tasks.waitKept(2 * time.Second) }()
	last := ""
	for round := range 12 {
		was := saveChat(t, a.sessions, "game", strings.Repeat("a long message about nothing much ", 2000))
		id := was.ID
		last = id
		type res struct {
			words string
			err   error
		}
		go1, out := make(chan struct{}), make(chan res, 4)
		for i := range 4 {
			words := fmt.Sprintf("words %d", i)
			go func() {
				<-go1
				var err error
				if i == round%4 && round%2 == 0 {
					_, err = a.tasks.Start(taskReq{SessionID: id, Goal: words})
				} else {
					_, err = a.gens.Start(chatReq{SessionID: id, Message: words, Model: "nobody", Here: true})
				}
				out <- res{words, err}
			}()
		}
		close(go1)
		taken := ""
		for range 4 {
			switch r := <-out; {
			case r.err == nil && taken != "":
				t.Errorf("round %d: both %q and %q were started", round, taken, r.words)
			case r.err == nil:
				taken = r.words
			case !strings.Contains(r.err.Error(), "still being written in this chat"):
				t.Errorf("round %d: refused with %v", round, r.err)
			}
		}
		now, err := a.sessions.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(was.Messages); len(now.Messages) != n+2 || now.Messages[n].Content != taken {
			t.Errorf("round %d: %q was started, and the chat has %d messages, ending with %.40q", round, taken, len(now.Messages), now.Messages[len(now.Messages)-2].Content)
		}
		if t.Failed() {
			return
		}
	}
	// Once that reply is over, the chat takes the next message.
	a.gens.StopAll(2 * time.Second)
	a.tasks.CancelAll()
	a.tasks.waitKept(2 * time.Second)
	gen, err := a.gens.Start(chatReq{SessionID: last, Message: "and one more", Model: "nobody", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitFinal(t, gen)
}

// Whatever a person changes in one window is counted, so the others ask for it.
func TestEveryChangeAWindowAsksForIsCounted(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	do := func(method, path, body string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("X-Chimera", "1")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
		}
		var v map[string]any
		_ = json.Unmarshal(b, &v)
		return v
	}
	sess := saveChat(t, a.sessions, "game", "make a game")
	other := saveChat(t, a.sessions, "site", "make a site")
	folder := t.TempDir()
	since := toldParts(a)
	check := func(what string, kinds, chats []string) {
		t.Helper()
		k, c := since()
		if !slices.Equal(k, kinds) || !slices.Equal(c, chats) {
			t.Errorf("%s: counted %q and the chats %q, want %q and %q", what, k, c, kinds, chats)
		}
	}
	check("nothing", nil, nil)

	do("PATCH", "/api/sessions/"+sess.ID, `{"title":"Better game"}`)
	check("a chat renamed", []string{revChats}, []string{sess.ID})
	do("PATCH", "/api/sessions/"+sess.ID, `{"folder":`+quotedJSON(folder)+`}`)
	check("a chat given a folder", []string{revChats}, []string{sess.ID})
	do("PUT", "/api/sessions/"+sess.ID+"/notes-file", `{"text":"Metres, please."}`)
	check("the folder's notes", []string{revNotes}, nil)
	g := do("POST", "/api/chat-groups", `{"name":"Tests"}`)
	check("a group made", []string{revGroups}, nil)
	id, _ := g["id"].(string)
	do("PATCH", "/api/sessions/"+other.ID, `{"group":"`+id+`"}`)
	check("a chat moved into it", []string{revChats}, []string{other.ID})
	do("PATCH", "/api/chat-groups/"+id, `{"name":"Test runs"}`)
	check("a group renamed", []string{revGroups}, nil)
	do("DELETE", "/api/chat-groups/"+id, "")
	check("a group deleted, its chat out of it", []string{revChats, revGroups}, []string{other.ID})
	do("DELETE", "/api/sessions/"+other.ID, "")
	check("a chat deleted", []string{revChats}, []string{other.ID})

	do("POST", "/api/skills/all/off", `{"off":true}`)
	check("the skills switched off", []string{revSkills}, nil)
	a.skills.QueueCheck("platformer")
	check("a skill waiting for its test", []string{revSkills}, nil)

	round := filepath.Join(a.dataDir, "styles", "round-1")
	if err := os.MkdirAll(round, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(round, "round.json"), []byte(`{"name":"One","styles":[{"id":"slate","name":"Slate","file":"slate.html"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	do("PUT", "/api/styles/round-1/slate", `{"stars":4}`)
	check("a style graded", []string{revStyles}, nil)

	if _, err := a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "crate", Kind: "object", Look: "a wooden crate"}, MIME: "model/gltf-binary", Data: []byte("glb")}); err != nil {
		t.Fatal(err)
	}
	check("something put on the shelf", []string{revShelf}, nil)

	docs := t.TempDir()
	if err := os.WriteFile(filepath.Join(docs, "a.md"), []byte("# Notes\n\nA bucket holds 0.3 cubic metres.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	do("POST", "/api/docs", `{"name":"Manuals","sources":[`+quotedJSON(docs)+`]}`)
	waitFor(t, "the documents to be read", func() bool {
		_, job := a.docs.Collections()
		return job != nil && !job.Ended.IsZero()
	})
	check("a collection made and read", []string{revDocs}, nil)
	cols, _ := a.docs.Collections()
	do("PATCH", "/api/docs/"+cols[0].ID, `{"name":"Handbooks"}`)
	check("a collection renamed", []string{revDocs}, nil)

	do("POST", "/api/phone/code", "")
	check("a code for a phone", []string{revPhones}, nil)

	if err := a.grants.Add(Grant{Kind: "folder", What: "/tmp/papers"}); err != nil {
		t.Fatal(err)
	}
	do("POST", "/api/grants/remove", `{"kind":"folder","what":"/tmp/papers"}`)
	check("a yes for every chat taken back", []string{revGrants}, nil)
	a.apps.mu.Lock()
	a.apps.here = []appHere{{card: ownCards()[0], path: "/Applications/Made up.app"}}
	a.apps.mu.Unlock()
	do("POST", "/api/apps/"+ownCards()[0].ID, `{"on":true}`)
	check("an app switched on for models", []string{revApps}, nil)
	if err := a.undos().keep(fileUndo{ID: "u1", Chat: sess.ID}); err != nil {
		t.Fatal(err)
	}
	do("POST", "/api/files-undo", `{"id":"u1"}`)
	check("what a model did to files put back", []string{revUndos}, nil)
}

func quotedJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// What a reply has so far is saved every half a minute: the window that shows it has it already, and
// the others show it as being written.
func TestWhatAReplyHasSoFarIsSavedWithoutAWord(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	s := a.sessions.New()
	gen := &generation{id: "g1", sessionID: s.ID, subs: map[chan genEvent]struct{}{}}
	s.Messages = []SessionMessage{{Role: "user", Content: "hi"}, {Role: "assistant", Status: "pending", GenID: gen.id}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	since := toldParts(a)
	gen.emit(genEvent{Type: "delta", Content: "Hello there"})
	if n := a.gens.savePartial(gen, 0); n == 0 {
		t.Fatal("nothing was saved")
	}
	if got, _ := a.sessions.Get(s.ID); got.Messages[1].Content != "Hello there" {
		t.Fatalf("saved %q", got.Messages[1].Content)
	}
	if k, c := since(); len(k)+len(c) > 0 {
		t.Errorf("the windows heard of it: %q %q", k, c)
	}
	run := &taskRun{id: "t1", sessionID: s.ID, subs: map[chan taskEvent]struct{}{}}
	a.tasks.save(run, false)
	if k, c := since(); len(k)+len(c) > 0 {
		t.Errorf("the windows heard of a task's progress: %q %q", k, c)
	}
	a.tasks.save(run, true)
	if _, c := since(); !slices.Equal(c, []string{s.ID}) {
		t.Errorf("a task that's done wasn't counted: %q", c)
	}
}

// Chats are copied into the folder by other programs (test runs of another copy, a backup put back):
// they're found while a window is open, and what Chimera writes itself isn't taken for one of those.
func TestChatsPutIntoTheFolderFromOutsideAreFound(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	dir := filepath.Join(a.dataDir, "sessions")
	mine := saveChat(t, a.sessions, "mine", "hello")
	since := toldParts(a)
	check := func(what string, kinds, chats []string) {
		t.Helper()
		k, c := since()
		if !slices.Equal(k, kinds) || !slices.Equal(c, chats) {
			t.Errorf("%s: counted %q and the chats %q, want %q and %q", what, k, c, kinds, chats)
		}
	}
	put := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := func(name string) { // as if it had been there a while
		t.Helper()
		at := time.Now().Add(-time.Hour)
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	a.sessions.look(true)
	check("the first look", nil, nil)
	a.sessions.look(false)
	check("nothing new", nil, nil)

	put("abc123.json", `{"id":"abc123","title":"From another copy","messages":[]}`)
	old("abc123.json")
	put("notes.txt", "not a chat")
	a.sessions.look(false)
	check("a chat copied in", []string{revChats}, []string{"abc123"})
	a.sessions.look(false)
	check("the same again", nil, nil)

	// Chimera's own writing, quiet or not, is counted once at most: when it's done.
	if _, err := a.sessions.Edit(mine.ID, func(s *Session) { s.Title = "Mine, renamed" }); err != nil {
		t.Fatal(err)
	}
	check("a chat renamed here", []string{revChats}, []string{mine.ID})
	if _, err := a.sessions.UpdateQuietly(mine.ID, func(s *Session) { s.Title = "Quietly" }); err != nil {
		t.Fatal(err)
	}
	if err := a.sessions.Delete("abc123"); err != nil {
		t.Fatal(err)
	}
	check("a chat deleted here", []string{revChats}, []string{"abc123"})
	if _, err := a.sessions.AddGroup("Tests"); err != nil {
		t.Fatal(err)
	}
	check("a group made here", []string{revGroups}, nil)
	a.sessions.look(true)
	check("a look after all that", nil, nil)

	// A copy that takes its time: its first half is found, and the rest when it's there.
	put("def456.json", `{"id":"def456","title":"Half`)
	a.sessions.look(false)
	check("half a chat", []string{revChats}, []string{"def456"})
	put("def456.json", `{"id":"def456","title":"Half a chat","messages":[]}`)
	a.sessions.look(false)
	check("the rest of it", []string{revChats}, []string{"def456"})
	old("def456.json")
	a.sessions.look(false)
	check("its time set as in the original", []string{revChats}, []string{"def456"})

	// Written over where it is, the folder's own time stays: only a whole look finds it.
	put("def456.json", `{"id":"def456","title":"Another title","messages":[]}`)
	old("def456.json")
	a.sessions.look(false)
	check("written over in place, a short look", nil, nil)
	a.sessions.look(true)
	check("and a whole one", []string{revChats}, []string{"def456"})

	put("groups.json", `[{"id":"g1","name":"From a backup"}]`)
	if err := os.Remove(filepath.Join(dir, "def456.json")); err != nil {
		t.Fatal(err)
	}
	a.sessions.look(false)
	check("the groups put back, a chat taken out", []string{revChats, revGroups}, []string{"def456"})

	if err := os.Rename(dir, dir+".away"); err != nil { // the disk is away for a moment
		t.Fatal(err)
	}
	a.sessions.look(false)
	if err := os.Rename(dir+".away", dir); err != nil {
		t.Fatal(err)
	}
	a.sessions.look(true)
	check("the folder away and back", nil, nil)
}

// The watch runs while a window listens, however many there are, and ends with the last of them.
func TestTheFoldersAreWatchedWhileAWindowListens(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.revs.pace = watchPace{every: 20 * time.Millisecond, whole: 3}
	since := toldParts(a)
	one, two := a.watchFolders(), a.watchFolders()
	write := func(path, text string) {
		t.Helper()
		full := filepath.Join(a.dataDir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found := func(what, kind string) {
		t.Helper()
		waitFor(t, what, func() bool { k, _ := since(); return slices.Contains(k, kind) })
	}
	write("sessions/abc123.json", `{"id":"abc123","title":"From another copy","messages":[]}`)
	found("a chat copied in", revChats)
	write("styles/round-4/slate.html", "<!doctype html>")
	found("a round of styles copied in", revStyles)
	time.Sleep(50 * time.Millisecond)
	since()
	write("styles/round-4/round.json", `{"name":"Four"}`) // the last file of it
	found("the round's last file", revStyles)
	write("skills/bends/SKILL.md", "---\nname: bends\n---\n")
	found("the first skill", revSkills)
	if n := len(a.skills.List()); n != 1 { // and the list is kept for a while
		t.Fatalf("%d skills, want the one", n)
	}
	time.Sleep(50 * time.Millisecond)
	since()
	write("skills/knots/SKILL.md", "---\nname: knots\n---\n")
	found("a skill copied in", revSkills)
	if !slices.ContainsFunc(a.skills.List(), func(sk Skill) bool { return sk.Name == "knots" }) {
		t.Error("the windows are told of a skill, and get the list without it")
	}
	time.Sleep(50 * time.Millisecond)
	since()
	one()
	one() // twice is once
	write("skills/knots/templates/knots.html", "<!doctype html>")
	found("a skill given a page, with one window left", revSkills)
	two()
	time.Sleep(150 * time.Millisecond)
	since()
	write("sessions/def456.json", `{"id":"def456","title":"Nobody looks","messages":[]}`)
	write("styles/round-5/round.json", `{"name":"Five"}`)
	write("skills/knots/templates/knots.html", "<!doctype html><title>Knots</title>")
	time.Sleep(100 * time.Millisecond)
	if k, _ := since(); len(k) > 0 {
		t.Errorf("counted with no window open: %q", k)
	}
	defer a.watchFolders()() // the next window hears of what came meanwhile
	kinds, chats := since()
	for _, k := range []string{revChats, revStyles, revSkills} {
		if !slices.Contains(kinds, k) {
			t.Errorf("%s: put there while nobody looked, and not counted as a window opened (%q)", k, kinds)
		}
	}
	if !slices.Contains(chats, "def456") {
		t.Errorf("the chat put there while nobody looked: %q", chats)
	}
}

// The library's counts can stay the same when an entry is changed: its Rev goes up all the same, and
// a host that starts again doesn't go back to one a window has seen.
func TestTheLibrarySaysItChangedWhenItsCountsDont(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.json")
	l := loadLibrary(path)
	l.Entries["a"] = &LibEntry{ID: "a", Status: "verified", Title: "Arrays"}
	l.save()
	was := l.stats()
	l.Entries["a"].Title = "Arrays, better"
	l.save()
	now := l.stats()
	if now.Rev <= was.Rev {
		t.Errorf("Rev %d, then %d", was.Rev, now.Rev)
	}
	was.Rev, now.Rev = 0, 0
	if was != now {
		t.Errorf("the counts: %+v, then %+v", was, now)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), `"rev"`) {
		t.Error("Rev was written into the library's file")
	}
	if again := loadLibrary(path).stats().Rev; again < time.Now().Add(-time.Minute).Unix() {
		t.Errorf("a host that starts again counts from %d", again)
	}
}
