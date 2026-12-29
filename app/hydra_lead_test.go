package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// Hydra, the switch (hydra_lead.go): a message is cut into pieces, whoever is free does them, and a program puts them together.

const threePieces = `{"title": "Three seasons", "how": "One piece for each season.", "keep": "Two sentences each, no headings.", "pieces": [{"title": "Spring", "ask": "Write about spring."}, {"title": "Summer", "ask": "Write about summer."}, {"title": "Autumn", "ask": "Write about autumn."}]}`

// hydraDone waits until nobody leads the chat's run any more.
func hydraDone(t *testing.T, a *App, chat string) (*Session, *LongRun) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); a.hydraLeads(chat); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it's still being led")
		}
	}
	s, err := a.sessions.Get(chat)
	if err != nil {
		t.Fatal(err)
	}
	return s, longRunOf(s)
}

func TestHydraCutsAMessageAndPutsItTogether(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	o.next(toolsSay(threePieces), toolsSay("Buds."), toolsSay(" "), toolsSay("Leaves."), toolsSay("Heat."))
	code, _, b := call(t, srv, "POST", "/api/hydra", map[string]any{"message": "Write about spring, summer and autumn.", "model": "eyes:12b", "here": true}, true)
	var made struct{ ID string }
	if json.Unmarshal(b, &made); code != 200 || made.ID == "" {
		t.Fatalf("%d %s", code, b)
	}
	id := made.ID
	s, r := hydraDone(t, a, id)
	if len(s.Messages) != 2 || s.Messages[0].Content != "Write about spring, summer and autumn." || s.Messages[1].Content != "Buds.\n\nHeat.\n\nLeaves." {
		t.Errorf("the chat: %+v", s.Messages) // the one that came back empty is asked for again, and stands in its place
	}
	if r.Title != "Three seasons" || !r.Hydra || r.State != "done" || len(r.Steps) != 5 || r.Says != "One piece for each season." || r.Steps[0].Says != "3 pieces" {
		t.Errorf("its run: %+v", r)
	}
	if j := r.phase("join"); j.Began == nil || j.Ended == nil {
		t.Errorf("it doesn't say that it was put together: %+v", j)
	}
	asked, _, _ := o.got()
	for i, req := range asked {
		if said := lastOf(req); req["model"] != "eyes:12b" || i > 0 && (!strings.Contains(said, "Two sentences each") || !strings.Contains(said, "spring, summer and autumn")) {
			t.Errorf("prompt %d, for %v: %s", i, req["model"], said)
		}
		if req["think"] != false {
			t.Errorf("prompt %d thinks: %v", i, req["think"])
		}
	}
	if l := a.sessions.List(); len(l) != 1 || !l[0].Run || !l[0].Hydra {
		t.Errorf("the list: %+v", l)
	}
	if _, err := a.unfoldRun(id); err == nil {
		t.Error("taken apart, the chat goes with what you wrote in it")
	}

	// The next message in the same chat is a run of its own, and knows what came before.
	o.next(toolsSay("Hm, no pieces."), toolsSay("Still none."), toolsSay("Snow."))
	if _, err := a.startHydra(hydraAsk{chatReq: chatReq{SessionID: id, Message: "And winter?", Model: "eyes:12b", Here: true}}); err != nil {
		t.Fatal(err)
	}
	if s, r = hydraDone(t, a, id); len(s.Messages) != 4 || s.Messages[3].Content != "Snow." || len(r.Steps) != 2 || r.State != "done" || r.Title != "Hydra" {
		t.Errorf("the second: %+v, %+v", s.Messages, r)
	}
	if first := s.Messages[1].LongRun; len(first.Steps) != 5 || first.State != "done" {
		t.Errorf("the first one changed: %+v", first)
	}
	if asked, _, _ = o.got(); !strings.Contains(lastOf(asked[0]), "Buds.") || !strings.Contains(lastOf(asked[2]), "\n\nAnd winter?\n\n[Chimera: ") || strings.Contains(lastOf(asked[2]), "pieces") {
		t.Errorf("without what came before, or in other words than yours: %q", lastOf(asked[2]))
	}
	n := len(a.sessions.ListAll())
	if err := a.deleteChat(id); err != nil || len(a.sessions.ListAll()) != 0 {
		t.Errorf("of %d chats these are left: %v (%v)", n, titlesOf(a.sessions.ListAll()), err)
	}
}

func TestHydraKeepsImproving(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	o.next(toolsSay(threePieces), toolsSay("Buds."), toolsSay("Heat."), toolsSay("Leaves."),
		toolsSay(`{"fix": [{"piece": 2, "what": "It says nothing of the sea."}, {"piece": 9, "what": "There's no such piece."}]}`), toolsSay("Heat, and the sea."), toolsSay(`{"fix": []}`))
	s, err := a.startHydra(hydraAsk{chatReq: chatReq{Message: "Write about spring, summer and autumn.", Model: "eyes:12b", Here: true}, Better: true})
	if err != nil {
		t.Fatal(err)
	}
	s, r := hydraDone(t, a, s.ID)
	if s.Messages[1].Content != "Buds.\n\nHeat, and the sea.\n\nLeaves." || len(r.Steps) != 7 {
		t.Errorf("%q in %+v", s.Messages[1].Content, r.Steps)
	}
	if was, now := r.Steps[2], r.Steps[5]; was.Chat != now.Chat || now.From != 2 || now.Phase != "improve 1" {
		t.Errorf("it isn't mended where it was written: %+v, then %+v", was, now)
	}
	if r.phase("improve 1").Ended == nil || r.phase("improve 2").Began == nil || r.phase("improve 3").Began != nil {
		t.Errorf("the rounds: %+v", r.Phases)
	}
}

func TestHydraStoppedKeepsWhatIsDone(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	slow := toolsSay("Heat.")
	slow.wait = 5 * time.Second
	begun := make(chan bool, 1)
	slow.then = func(map[string]any) { begun <- true }
	o.next(toolsSay(threePieces), toolsSay("Buds."), slow)
	s, err := a.startHydra(hydraAsk{chatReq: chatReq{Message: "Write about spring, summer and autumn.", Model: "eyes:12b", Here: true}})
	if err != nil {
		t.Fatal(err)
	}
	<-begun
	if _, err := a.startHydra(hydraAsk{chatReq: chatReq{SessionID: s.ID, Message: "Another.", Model: "eyes:12b", Here: true}}); err == nil || !strings.Contains(err.Error(), "still at work") {
		t.Errorf("a second one beside it: %v", err)
	}
	if err := a.stopRun(s.ID); err != nil {
		t.Fatal(err)
	}
	s, r := hydraDone(t, a, s.ID)
	if r.State != "stopped" || s.Messages[1].Content != "Buds." || r.phase("join").Began != nil {
		t.Errorf("stopped: %q, %+v", s.Messages[1].Content, r)
	}
	if len(r.Steps) != 3 {
		t.Errorf("something was begun after the stop: %+v", r.Steps)
	}
}

// A run nobody leads any more, because Chimera was closed, doesn't read as if it went on.
func TestHydraAfterChimeraWasClosed(t *testing.T) {
	a, _ := toolsApp(t, newToolsOllama(t))
	r := &LongRun{Hydra: true, State: "working", Began: time.Now().Add(-time.Hour)}
	a.hydraGoing.Store("led", true)
	if a.settleRun("led", r); r.State != "working" {
		t.Errorf("led, and %q", r.State)
	}
	if a.settleRun("x", r); r.State != "stopped" || r.Ended == nil || !strings.HasPrefix(r.Says, "Interrupted") {
		t.Errorf("%+v", r)
	}
	script := &LongRun{State: "working", Began: time.Now()}
	if a.settleRun("x", script); script.State != "working" {
		t.Error("a script's run is led from outside: Chimera can't know")
	}
}

func TestHydraSaysWhatItCannotDo(t *testing.T) {
	a, _ := toolsApp(t, newToolsOllama(t))
	for want, req := range map[string]chatReq{"type a message": {}, "Offline leaves them out": {Message: "x", Offline: true}, "is an engine": {Message: "x", Model: enginePrefix + "big"},
		"pictures and files": {Message: "x", Attachments: []chatAttachment{{Path: "a.png"}}}, "can't find that chat": {Message: "x", SessionID: "0123456789"}} {
		if _, err := a.startHydra(hydraAsk{chatReq: req}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
	}
	if l := a.sessions.ListAll(); len(l) != 0 {
		t.Errorf("chats of messages that weren't sent: %v", titlesOf(l))
	}
}

// Whoever is free takes the next piece, and one that came to nothing goes to another computer.
func TestHydraSharesThePieces(t *testing.T) {
	a, _ := toolsApp(t, newToolsOllama(t))
	var mu sync.Mutex
	by := map[string][]string{}
	l := &hydraLead{app: a, lanes: []hydraLane{{device: "quick"}, {device: "slow"}}}
	l.send = func(on hydraLane, _, title, _, _, _ string) (SessionMessage, string, error) {
		mu.Lock()
		by[title] = append(by[title], on.device)
		n := len(by[title])
		mu.Unlock()
		if on.device == "slow" {
			time.Sleep(150 * time.Millisecond)
		} else {
			time.Sleep(10 * time.Millisecond)
		}
		switch {
		case title == "P3" && n == 1:
			return SessionMessage{Status: "error", Error: "out of memory"}, "", nil
		case title == "P5":
			return SessionMessage{}, "", errors.New("gone")
		}
		return SessionMessage{Content: title}, "", nil
	}
	var pieces []*hydraPiece
	for i := range 8 {
		pieces = append(pieces, &hydraPiece{Title: fmt.Sprintf("P%d", i+1)})
	}
	l.share("pieces", pieces, func(*hydraPiece) string { return "" })
	if text, lost := joinPieces(pieces); text != "P1\n\nP2\n\nP3\n\nP4\n\nP6\n\nP7\n\nP8" || strings.Join(lost, " ") != "P5" {
		t.Errorf("%q without %v", text, lost)
	}
	for _, p := range []string{"P3", "P5"} {
		if x := by[p]; len(x) != hydraTries || x[0] == x[1] {
			t.Errorf("%s was with %v", p, x)
		}
	}
	quick := 0
	for _, x := range by {
		if x[0] == "quick" {
			quick++
		}
	}
	if quick < 5 {
		t.Errorf("the quick one had %d of 8: %v", quick, by)
	}
}

func TestWhatAProgramSeesOfAPiece(t *testing.T) {
	for text, want := range map[string]string{"Fine.": "", " \n": "empty", "```js\nlet a = 1;\n```": "", "```js\nlet a = 1;": "breaks off"} {
		if got := pieceFault(SessionMessage{Content: text}); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%q: %q", text, got)
		}
	}
	var c hydraCut
	many := `{"pieces": [` + strings.Repeat(`{"title": "", "ask": "One mail."},`, 14) + `{"title": "x", "ask": ""}]}`
	if !readCut(many, &c) || len(c.Pieces) != hydraPieces || strings.Count(c.Pieces[hydraPieces-1].Ask, "One mail.") != 3 || c.Pieces[1].Title != "Piece 2" {
		t.Errorf("more than %d pieces: %+v", hydraPieces, c.Pieces)
	}
}

func TestWhichModelAComputerDoesPiecesWith(t *testing.T) {
	ms := []ModelInfo{{Name: "small:4b", ParamsB: 4}, {Name: "mid:14b", ParamsB: 14}, {Name: "huge:200b", ParamsB: 200, Fits: "too_big"}, {Name: helperModel, ParamsB: 400}, {Name: "own:90b", ParamsB: 90, ByNameOnly: true}, {Name: "fast:80b", ParamsB: 80, Engine: true}}
	for i := range ms {
		ms[i].Caps = []string{"completion"}
	}
	for want, name := range map[string]string{"": "mid:14b", "small:4b": "small:4b", "elsewhere:7b": "mid:14b", "huge:200b": "mid:14b"} {
		if m, ok := hydraModel(ms, want); !ok || m.Name != name {
			t.Errorf("asked for %q: %q", want, m.Name)
		}
	}
}

// The switch on the page (testdata/web_hydra_switch_test.js, web/hydra.js).
func TestTheHydraSwitch(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	if out, err := exec.Command(node, "testdata/web_hydra_switch_test.js").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
