package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// askingReply is a reply being written in a chat of an app of its own, for the questions below.
func askingReply(t *testing.T) (*App, *generation, *permits) {
	t.Helper()
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	sess := a.sessions.New()
	sess.Title = "Sort my files"
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	gen := &generation{id: "g1", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	a.gens.mu.Lock()
	a.gens.gens[gen.id] = gen
	a.gens.mu.Unlock()
	return a, gen, &permits{app: a, gen: gen, chat: sess.ID}
}

// nextAsk waits for the question a window gets next.
func nextAsk(t *testing.T, ch chan genEvent) *Ask {
	t.Helper()
	for {
		select {
		case ev := <-ch:
			if ev.Type == "ask" && ev.Ask != nil {
				return ev.Ask
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no question came")
		}
	}
}

func answerIt(t *testing.T, a *App, body string, phone bool) (int, string) {
	t.Helper()
	r := httptest.NewRequest("POST", "/api/chat/g1/answer", strings.NewReader(body))
	if phone {
		r = r.WithContext(context.WithValue(r.Context(), phoneKey{}, &PhoneDevice{Name: "iPhone"}))
	}
	mux := http.NewServeMux()
	a.permitRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// A page from before there were questions (1.2.0's, left open while Chimera was brought up to date) says that one
// waits, and goes back to what the reply is doing once it's answered.
func TestAnOlderPageSaysAQuestionWaits(t *testing.T) {
	_, gen, p := askingReply(t)
	doing := "Reading ~/Downloads/list.txt…"
	gen.emit(genEvent{Type: "status", Reason: doing})
	shown := func(evs []genEvent) (s string) { // that page's status line
		for _, ev := range evs {
			if ev.Type == "status" {
				s = ev.Reason
			}
		}
		return s
	}
	_, ch := gen.Subscribe()
	done := make(chan error, 1)
	go func() {
		_, err := p.permit(context.Background(), Grant{Kind: "read", What: "/Users/alex/Downloads"}, Ask{Title: "Let Fake Flash look in Downloads?"})
		done <- err
	}()
	var got []genEvent
	for len(got) == 0 || got[len(got)-1].Type != "ask" {
		got = append(got, <-ch)
	}
	past, late := gen.Subscribe()
	gen.Unsubscribe(late)
	for what, evs := range map[string][]genEvent{"left open": got, "opened now": past} {
		if s := shown(evs); !strings.HasPrefix(s, "Waiting for your answer") {
			t.Errorf("a page %s says %q", what, s)
		}
	}
	for _, ev := range append(got, past...) { // a page that shows the question knows which status to pass over
		if ev.Type == "status" && (ev.Ask != nil) != (ev.Reason != doing) {
			t.Errorf("%q is about a question: %v", ev.Reason, ev.Ask != nil)
		}
	}
	if err := gen.answer(got[len(got)-1].Ask.ID, AskAnswer{Yes: true}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for got = nil; len(got) == 0 || got[len(got)-1].Type != "ask"; {
		got = append(got, <-ch)
	}
	if s := shown(got); s != doing {
		t.Errorf("once it's answered it says %q", s)
	}
}

func TestAModelAsksBeforeItLeavesItsFolder(t *testing.T) {
	a, gen, p := askingReply(t)
	_, ch := gen.Subscribe()
	need := Grant{Kind: "read", What: "/Users/alex/Downloads", Words: "Look in ~/Downloads"}
	ask := Ask{Title: "Let Fake Flash look in Downloads?", Lines: []string{"It can read the 12 files there."}, Chat: "reading Downloads", Always: "reading Downloads", Why: "to find the lease"}
	type res struct {
		ans AskAnswer
		err error
	}
	got := make(chan res, 1)
	put := func(need Grant) {
		go func() {
			ans, err := p.permit(context.Background(), need, ask)
			got <- res{ans, err}
		}()
	}
	said := func(why string) res {
		t.Helper()
		select {
		case r := <-got:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal(why + ": the tool is still waiting")
			return res{}
		}
	}

	// It's shown, to a window that opens later too, and the state says who waits.
	put(need)
	q := nextAsk(t, ch)
	if q.Title != ask.Title || q.Yes != "Allow once" || q.ID == "" || time.Until(q.Until) < 9*time.Minute {
		t.Fatalf("the question: %+v", q)
	}
	past, late := gen.Subscribe()
	gen.Unsubscribe(late)
	if last := past[len(past)-1]; last.Type != "ask" || last.Ask.ID != q.ID {
		t.Fatalf("a window that opens the chat now gets %+v", past)
	}
	if rows := a.gens.asking(); len(rows) != 1 || rows[0].Session != p.chat || rows[0].Title != ask.Title {
		t.Fatalf("who waits: %+v", rows)
	}
	// An answer to another question, and nonsense, change nothing.
	if code, _ := answerIt(t, a, `{"ask":"other","yes":true}`, false); code != 409 {
		t.Fatalf("an answer to a question that isn't open: %d", code)
	}
	if code, _ := answerIt(t, a, `{"ask":"`+q.ID+`","yes":true,"for":"ever"}`, false); code != 409 {
		t.Fatalf("a yes there isn't: %d", code)
	}
	if code, body := answerIt(t, a, `{"ask":"`+q.ID+`","yes":true,"for":"always"}`, true); code != 403 {
		t.Fatalf("a phone allows it for every chat: %d %s", code, body)
	}
	// Once is once.
	if code, body := answerIt(t, a, `{"ask":"`+q.ID+`","yes":true}`, true); code != 200 {
		t.Fatalf("yes: %d %s", code, body)
	}
	if r := said("yes"); r.err != nil || !r.ans.Yes {
		t.Fatalf("yes: %+v", r)
	}
	if len(a.gens.asking()) != 0 {
		t.Fatal("it's answered, and still waits")
	}
	// The next time it's asked again; no is a no, in words the model reads.
	put(need)
	q = nextAsk(t, ch)
	answerIt(t, a, `{"ask":"`+q.ID+`","yes":false}`, false)
	if r := said("no"); !errors.Is(r.err, errSaidNo) {
		t.Fatalf("no: %+v", r)
	}
	// For the chat: this folder and what's in it, kept with the chat, and not another's.
	put(need)
	q = nextAsk(t, ch)
	answerIt(t, a, `{"ask":"`+q.ID+`","yes":true,"for":"chat"}`, false)
	said("for the chat")
	inside := Grant{Kind: "read", What: "/Users/alex/Downloads/old/lease.pdf"}
	if ans, err := p.permit(context.Background(), inside, ask); err != nil || !ans.Yes {
		t.Fatalf("what's in the folder it may read: %v", err)
	}
	if p.allowed(Grant{Kind: "change", What: "/Users/alex/Downloads"}) || p.allowed(Grant{Kind: "read", What: "/Users/alex/Downloads2"}) || p.allowed(Grant{Kind: "read", What: "/Users/alex"}) {
		t.Fatal("a yes to reading one folder covers more than that")
	}
	if (&permits{app: a, chat: "another"}).allowed(need) {
		t.Fatal("another chat has it too")
	}
	if sess, err := a.sessions.Get(p.chat); err != nil || len(sess.Allowed) != 1 {
		t.Fatalf("kept with the chat: %v %+v", err, sess)
	}
	// For every chat: kept over a restart, until it's taken back.
	change := Grant{Kind: "change", What: "/Users/alex/Pictures"}
	put(change)
	q = nextAsk(t, ch)
	since := toldParts(a)
	answerIt(t, a, `{"ask":"`+q.ID+`","yes":true,"for":"always"}`, false)
	said("always")
	if k, _ := since(); len(k) != 1 || k[0] != revGrants {
		t.Errorf("a window that shows what's allowed hears %q", k)
	}
	again := &permits{app: &App{grants: NewGrantStore(a.dataDir)}}
	if !again.allowed(Grant{Kind: "read", What: "/Users/alex/Pictures/2019"}) || again.allowed(Grant{Kind: "run", What: "/Users/alex/Pictures"}) {
		t.Fatal("allowed for every chat: it isn't there after a restart, or covers something else")
	}
	if err := again.app.grants.Remove("change", "/Users/alex/Pictures"); err != nil || again.allowed(change) {
		t.Fatalf("taken back: %v", err)
	}
	// What has no kind is asked every time, and can't be allowed for longer.
	put(Grant{})
	if q = nextAsk(t, ch); q.Chat != "" || q.Always != "" {
		t.Fatalf("something asked each time offers more than once: %+v", q)
	}
	answerIt(t, a, `{"ask":"`+q.ID+`","yes":true}`, false)
	said("each time")
}

func TestAQuestionNobodyAnswersIsANo(t *testing.T) {
	old := askWait
	askWait = 60 * time.Millisecond
	t.Cleanup(func() { askWait = old })
	a, gen, p := askingReply(t)
	need := Grant{Kind: "run", What: "x"}
	if _, err := p.permit(context.Background(), need, Ask{Title: "Run it?"}); !errors.Is(err, errNoAnswer) {
		t.Fatalf("no answer: %v", err)
	}
	// The reply's next ones aren't waited for.
	askWait = time.Hour
	if _, err := p.permit(context.Background(), need, Ask{Title: "Run it?"}); !errors.Is(err, errNoAnswer) {
		t.Fatalf("the next one: %v", err)
	}
	// With no reply to put it on there's nobody to ask at all.
	if _, err := (&permits{app: a, chat: p.chat}).permit(context.Background(), need, Ask{Title: "Run it?"}); !errors.Is(err, errNobodyHere) {
		t.Fatalf("nobody there: %v", err)
	}
	if _, err := (*permits)(nil).permit(context.Background(), need, Ask{Title: "Run it?"}); !errors.Is(err, errNobodyHere) {
		t.Fatalf("no permits: %v", err)
	}
	// Stop ends it.
	gen.nobody = false
	ctx, stop := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, stop)
	if _, err := p.permit(ctx, need, Ask{Title: "Run it?"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped: %v", err)
	}
	if len(a.gens.asking()) != 0 {
		t.Fatal("it's over, and still waits")
	}
}

func TestAQuestionReadsAsWhatItIs(t *testing.T) {
	// A name that turns the writing round, characters that don't show, a line break that would add a line.
	a := cleanAsk(Ask{Title: "Open \u202Egpj.exe\u202C?\nIt's safe", Lines: []string{"a\u200Bb", " ", "c"}, Code: "rm\u00A0-rf \u202E/ # \u200Bok\nls", Why: strings.Repeat("because ", 100)})
	if a.Title != "Open gpj.exe? It's safe" || strings.Join(a.Lines, "|") != "ab|c" {
		t.Errorf("the words: %q %q", a.Title, a.Lines)
	}
	if !strings.Contains(a.Code, `\u{202E}/`) || !strings.Contains(a.Code, `\u{200B}ok`+"\nls") {
		t.Errorf("a command shows every character it has: %q", a.Code)
	}
	if len([]rune(a.Why)) > 310 {
		t.Errorf("the model's reason is %d characters", len([]rune(a.Why)))
	}
}

func TestThePageShowsAQuestion(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	out, err := exec.Command(node, filepath.Join("testdata", "web_ask_test.js"), filepath.Join("web", "ask.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

func TestGrantsAreForTheirOwnFile(t *testing.T) {
	dir := t.TempDir()
	s := NewGrantStore(dir)
	for _, g := range []Grant{{Kind: "read", What: "/a/b"}, {Kind: "read", What: "/a"}, {Kind: "read", What: "/a/c"}, {Kind: "change", What: "/a"}} {
		if err := s.Add(g); err != nil {
			t.Fatal(err)
		}
	}
	if l := s.List(); len(l) != 1 || l[0].Kind != "change" {
		t.Fatalf("one that covers the others takes their place: %+v", l)
	}
	st, err := os.Stat(filepath.Join(dir, "grants.json"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("the file: %v %v", st, err)
	}
	var back []Grant
	b, _ := os.ReadFile(filepath.Join(dir, "grants.json"))
	if json.Unmarshal(b, &back) != nil || len(back) != 1 {
		t.Fatalf("in the file: %s", b)
	}
	// One that can't be taken out of the file would be back with the next start, so it stays listed.
	os.Chmod(dir, 0o555)
	defer os.Chmod(dir, 0o755)
	if err := s.Remove("change", "/a"); !notWritten(err) || len(s.List()) != 1 {
		t.Fatalf("a disk that doesn't take it: %v, %+v", err, s.List())
	}
}
