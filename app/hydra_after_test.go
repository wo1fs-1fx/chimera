package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// What comes with a run and after it (hydra_lead.go, hydra_pieces.go): your notes, what was read on the web, the next message.

// The notes of the chat's group count for everybody who writes, and so does your memory.
func TestAGroupsNotesReachEveryPiece(t *testing.T) {
	a, o := switchApp(t)
	g, err := a.sessions.AddGroup("Support")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.sessions.SetGroupNotes(g.ID, "Sign as Team Acme."); err != nil {
		t.Fatal(err)
	}
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	o.answers = func(string) string { return "Fine." }
	gen := hydraSends(t, a, chatReq{Message: seasons, Group: g.ID})
	hydraDone(t, a, gen.sessionID)
	_, asked, _ := o.got()
	if len(asked) != 5 {
		t.Fatalf("%d prompts", len(asked))
	}
	for i, body := range asked[1:] { // the first is the question how it's done
		if !strings.Contains(body, "Sign as Team Acme.") {
			t.Errorf("prompt %d doesn't know the notes", i+1)
		}
		if strings.Contains(body, "](picture)") {
			t.Errorf("prompt %d is told to show pictures, which stay behind with its own chat", i+1)
		}
	}
}

// The numbers a writer cites lead to their pages: put together, each text's own list would be missing.
func TestCitesLeadToTheirPages(t *testing.T) {
	hits := []DocHit{{N: 1, Path: "https://a.example/x"}, {N: 2, Path: "https://b.example/y"}, {N: 3, Path: "notes.txt"}}
	for text, want := range map[string]string{
		"It rains [1]. Often [1, 2].":              "It rains [1](https://a.example/x). Often [1](https://a.example/x) [2](https://b.example/y).",
		"A [1](https://c.example) and [4] and [3]": "A [1](https://c.example) and [4] and [3]",
		"`a[1]` is code":                           "`a[1]` is code",
		"```js\na[1]\n```":                         "```js\na[1]\n```",
	} {
		if got := linkCites(text, hits); got != want {
			t.Errorf("%q", got)
		}
	}
	if got := linkCites("a [1]", nil); got != "a [1]" {
		t.Errorf("without a search: %q", got)
	}
}

// A chat whose run brought words from the web has read the web: a yes for every chat isn't enough there any more, and a page
// written later waits for a click. The table's own page doesn't.
func TestARunFromTheWebCountsAsTheWeb(t *testing.T) {
	web := SessionMessage{Role: "assistant", LongRun: &LongRun{Hydra: true, Web: true}}
	if !readTheWeb([]SessionMessage{web}) || readTheWeb([]SessionMessage{{LongRun: &LongRun{Hydra: true}}}) {
		t.Error("a run's words from the web aren't told from others")
	}
	if !hydraTableWay().web || hydraPiecesWay().web || hydraGameWay().web {
		t.Error("only a table comes from the web in any case")
	}
	a, o := switchApp(t)
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	o.answers = func(string) string { return "Fine." }
	gen := hydraSends(t, a, chatReq{Message: seasons})
	if _, r := hydraDone(t, a, gen.sessionID); r.Web {
		t.Error("nobody looked anything up")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	const js = `const app = require("fs").readFileSync("web/app.js", "utf8"), cut = (name) => { const at = app.search(new RegExp("^function " + name + "\\(", "m")); return app.slice(at, app.indexOf("\n}\n", at) + 3); };
const markHeldPages = new Function(app.match(/^const ownPage = .*$/m)[0] + "\n" + cut("readsWeb") + cut("markHeldPages") + "return markHeldPages;")();
const run = (web) => ({ role: "assistant", long_run: { hydra: true, kind: "hydra-table", web } }), msgs = [{ role: "assistant" }, run(false), run(true), { role: "assistant" }];
markHeldPages(msgs);
console.log(msgs.map((m) => m._held || "-").join(" "));`
	if out, err := exec.Command(node, "-e", js).CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "- - - web" {
		t.Errorf("%v: %s", err, out)
	}
}

// After a run a short message may be about all of it, so it's asked how it's done best; and nobody sees pictures of its own.
func TestAShortMessageAfterARun(t *testing.T) {
	a, o := switchApp(t)
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	o.answers = func(string) string { return "Fine." }
	gen := hydraSends(t, a, chatReq{Message: seasons})
	hydraDone(t, a, gen.sessionID)
	o.next(toolsSay(fromOneHand), toolsSay("Here."))
	o.answers = nil
	hydraSends(t, a, chatReq{SessionID: gen.sessionID, Message: "Now with Nevada as well"})
	if asked, _, _ := o.got(); len(asked) != 2 || !strings.Contains(lastOf(asked[0]), "Several computers stand ready") {
		t.Errorf("%d prompts: nobody was asked how it's done", len(asked))
	}
}

// Where windows are small, whoever writes gets the chat so far in short, and doesn't wait for a computer with room for all of it.
func TestPiecesWhereWindowsAreSmall(t *testing.T) {
	l := &hydraLead{goal: seasons, before: "SHORT", lately: "LONG " + strings.Repeat("word ", 8000), ctx: context.Background()}
	l.lanes = func() []hydraLane { return []hydraLane{{device: "a", room: 16000}} }
	if l.anyHolds(estimateTokens(l.lately)+pieceRoom) || !l.anyHolds(pieceRoom) {
		t.Fatal("the case isn't what it's meant to be")
	}
	a, o := switchApp(t)
	o.next(toolsSay("## May\n\n" + strings.Repeat("Blossom and more. ", 2600) + "\n\nThe end."))
	gen := hydraSends(t, a, chatReq{Message: "Poems, please.", Model: "small:8k"})
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	o.answers = func(string) string { return "Funny." }
	at := time.Now()
	hydraSends(t, a, chatReq{SessionID: gen.sessionID, Message: "Write three texts like these about spring, summer and autumn.", Model: "small:8k"})
	s, r := hydraDone(t, a, gen.sessionID)
	if r == nil || r.State != "done" || s.Messages[3].Content != "Funny.\n\nFunny.\n\nFunny." || time.Since(at) > 15*time.Second {
		t.Errorf("%q in %+v after %v", s.Messages[3].Content, r, time.Since(at))
	}
}

// A reply whose thinking was ended has a step without a tool in it: the chat isn't about files for that, and what comes next may
// still go to all computers.
func TestAThoughtThatWasEndedIsNoWorkOnFiles(t *testing.T) {
	s := &Session{Messages: []SessionMessage{{Role: "user", Content: "Why is the sky blue?"}, {Role: "assistant", Content: "Because of the air.", Rounds: []ToolRound{{Thinking: "Light, air …", PickUp: enoughLine("Light, air …", false, false, carryOnRead)}}}}}
	if worksOnFiles(s) {
		t.Error("a thought that was ended counts as work on files")
	}
	s.Messages[1].Rounds[0].Calls = []ToolCall{{Name: "read_file"}}
	if !worksOnFiles(s) {
		t.Error("a file that was read doesn't")
	}
}

// Whoever was silent rests, but never for so long that a run would end without it meanwhile.
func TestNobodyRestsLongerThanARunWaits(t *testing.T) {
	was := hydraNobody
	hydraNobody = 600 * time.Millisecond
	t.Cleanup(func() { hydraNobody = was })
	silentSoon(t, 5*time.Second, 5*time.Second) // a rest would be that long
	l := shareLead(t, hydraLane{device: "used", loaded: true}, hydraLane{device: "free", loaded: true})
	hydraSecond = time.Minute // nothing is done over for being slow
	var out sharedOut
	var waits, done atomic.Bool
	first := out.job("first", func(ctx context.Context, on hydraLane, _ int) (string, error) {
		if on.device == "used" { // by its person: it waits, until somebody else has done it
			waits.Store(true)
			tell(ctx, hydraWaits)
			return "", takes(ctx, 4*time.Second)
		}
		tell(ctx, hydraSpoke)
		err := takes(ctx, 80*time.Millisecond)
		done.Store(true)
		return on.device, err
	})
	last := out.job("last", func(ctx context.Context, on hydraLane, _ int) (string, error) { // and only the one that rests by now can do it
		tell(ctx, hydraSpoke)
		if on.device == "free" {
			return "", errors.New("it broke")
		}
		return on.device, nil
	})
	first.Fit = func(on hydraLane) bool { return on.device == "used" || waits.Load() }
	last.Fit = func(hydraLane) bool { return done.Load() }
	if got := hydraShare(l, hydraPool{}, []hydraJob[string]{first, last}); got["first"] != "free" || got["last"] != "used" {
		t.Errorf("%v, tried by %v", got, out.by)
	}
}

// A run that ends by itself with nothing says so: nobody stopped it.
func TestARunThatCameToNothing(t *testing.T) {
	a, o := switchApp(t)
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	o.reply = func(string) toolsReply { return toolsReply{status: 500, err: "out of memory"} }
	gen := hydraSends(t, a, chatReq{Message: seasons})
	if _, r := hydraDone(t, a, gen.sessionID); r.State != "stopped" || !r.Naught || !strings.Contains(r.Says, "None of the pieces came back") {
		t.Errorf("%+v", r)
	}
	a, o = switchApp(t)
	gen = atWork(t, a, o)
	if err := a.stopRun(gen.sessionID); err != nil {
		t.Fatal(err)
	}
	if _, r := hydraDone(t, a, gen.sessionID); r.State != "stopped" || r.Naught {
		t.Errorf("somebody stopped it: %+v", r)
	}
}

// The steps of a big job have the owner's other computers connect for it, as those of a long task do.
func TestABigJobCallsYourOtherComputers(t *testing.T) {
	hub := helperTestHub(t)
	srv := httptest.NewServer(hub.routes())
	t.Cleanup(srv.Close)
	a, _ := switchApp(t)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = srv.URL, "tok-a", "Studio", "Alex" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Alex", Token: "tok-a", online: true, lending: true, lastSeen: time.Now(), slots: 1, ollamaOK: true,
		models: []ModelInfo{{Name: "eyes:12b", ParamsB: 12, Caps: []string{"completion"}, CtxMax: 32768, Context: 32768, Fits: "comfortable"}}}
	hub.tokens["tok-a"] = "a"
	hub.mu.Unlock()
	busy := func() bool { hub.mu.Lock(); defer hub.mu.Unlock(); return hub.ownerTaskActiveLocked("Alex") }
	s := a.sessions.New()
	s.Messages = []SessionMessage{{Role: "user", Content: "x"}, {Role: "assistant", LongRun: &LongRun{Hydra: true, State: "working", Began: time.Now()}}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	l := a.newHydraLead(s.ID, chatReq{Model: "eyes:12b"}, "x")
	over := make(chan struct{})
	go func() {
		defer close(over)
		_, _ = l.ask(l.ctx, hydraLane{device: "a", model: "eyes:12b"}, hydraPrompt{Phase: "pieces", Title: "One", Words: "Write."})
	}()
	waitUntil(t, "the host to hear that a big job is on", busy)
	l.stop()
	<-over
	waitUntil(t, "the host to hear that it's over", func() bool { return !busy() })
}

// Stop, or a run that needs a step no more, may come while the step is being handed in. Whoever stopped it doesn't wait for the host, and
// what the host has taken by then is called off: it ran to its end for nobody, in ten of 600 runs of the test above.
func TestAStepCalledOffAsItsHandedIn(t *testing.T) {
	hub := helperTestHub(t)
	taken, answer := make(chan struct{}), make(chan struct{})
	routes := hub.routes()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method != "POST" || q.URL.Path != "/v1/steps" {
			routes.ServeHTTP(w, q)
			return
		}
		rr := httptest.NewRecorder()
		routes.ServeHTTP(rr, q) // the host has it, and its answer is still on its way
		close(taken)
		<-answer
		maps.Copy(w.Header(), rr.Header())
		w.WriteHeader(rr.Code)
		_, _ = w.Write(rr.Body.Bytes())
	}))
	t.Cleanup(srv.Close)
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Alex", Token: "tok-a", online: true, lending: true, lastSeen: time.Now(), slots: 1, ollamaOK: true,
		models: []ModelInfo{{Name: "eyes:12b", ParamsB: 12, Caps: []string{"completion"}, CtxMax: 32768, Context: 32768, Fits: "comfortable"}}}
	hub.tokens["tok-a"] = "a"
	hub.mu.Unlock()
	a, _ := switchApp(t)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = srv.URL, "tok-a", "Studio", "Alex" })
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan genEvent, 1)
	go func() {
		over <- a.runPrompt(ctx, submitReq{Model: "eyes:12b", Target: "a", Messages: []ChatMessage{{Role: "user", Content: "Write."}}}, func(genEvent) {}, nil)
	}()
	<-taken
	stop()
	select {
	case ev := <-over:
		if ev.Type != "cancelled" {
			t.Errorf("it ended with %+v", ev)
		}
	case <-time.After(5 * time.Second):
		t.Error("whoever stopped it waits for the host")
	}
	// And one that's called off before the host needn't hear of.
	if _, err := (&HubClient{}).HandIn(ctx, submitReq{}, time.Second); err != context.Canceled {
		t.Errorf("called off before: %v", err)
	}
	close(answer)
	waitUntil(t, "the host to hear that nobody wants it", func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		for _, st := range hub.steps {
			return st.Status == "cancelled"
		}
		return false
	})
}
