package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A run's life in its chat (hydra_lead.go, long_run.go): stopped at the last moment, deleted, cut short as Chimera quits, and
// beside other runs of the same chat.

// atWork is a chat whose run has one piece done ("Buds.") and two that take their time.
func atWork(t *testing.T, a *App, o *toolsOllama) *generation {
	t.Helper()
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	begun := make(chan bool, 4)
	waits, _ := heldUp(t)
	o.answers = func(said string) string {
		if strings.Contains(said, "Write about spring") {
			return "Buds."
		}
		begun <- true
		waits()
		return "Late."
	}
	gen := hydraSends(t, a, chatReq{Message: seasons})
	for range 2 {
		select {
		case <-begun:
		case <-time.After(10 * time.Second):
			t.Fatal("its pieces aren't begun")
		}
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if s, err := a.sessions.Get(gen.sessionID); err == nil && s.Messages[1].Content == "Buds." {
			return gen
		} else if time.Now().After(end) {
			t.Fatal("the first piece isn't there")
		}
	}
}

func TestHydraRunEndsWithItsChat(t *testing.T) {
	a, o := switchApp(t)
	gen := atWork(t, a, o)
	if err := a.deleteChat(gen.sessionID); err != nil {
		t.Fatal(err)
	}
	if a.hydraLeads(gen.sessionID) {
		t.Error("it goes on for a chat that's gone")
	}
	time.Sleep(50 * time.Millisecond)
	if l := a.sessions.ListAll(); len(l) != 0 {
		t.Errorf("left on the disk: %v", titlesOf(l))
	}
}

func TestHydraRunAsChimeraQuits(t *testing.T) {
	a, o := switchApp(t)
	gen := atWork(t, a, o)
	a.Shutdown()
	s, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	r := longRunOf(s)
	if a.hydraLeads(gen.sessionID) || r.State != "stopped" || r.Ended == nil || s.Messages[1].Content != "Buds." || !strings.Contains(r.Says, "What was done by then is here.") {
		t.Errorf("%q in %+v", s.Messages[1].Content, r)
	}
	asked, _, _ := o.got()
	time.Sleep(50 * time.Millisecond)
	if again, _, _ := o.got(); len(again) != len(asked) || len(r.Steps) != 4 {
		t.Errorf("something was begun after it: %d prompts, then %d", len(asked), len(again))
	}
}

// Stop that comes just as the reply has become a run stops the run.
func TestStopAtTheLastMoment(t *testing.T) {
	a, o := switchApp(t)
	gen := atWork(t, a, o)
	if err := a.gens.Cancel(gen.id); err != nil {
		t.Fatal(err)
	}
	if s, r := hydraDone(t, a, gen.sessionID); r.State != "stopped" || s.Messages[1].Content != "Buds." {
		t.Errorf("%s with %q", r.State, s.Messages[1].Content)
	}
	// And after the look Stop is the reply's own again: whatever comes then (an engine that gives way) sets what it stops.
	o.answers = nil
	o.next(toolsSay(fromOneHand))
	s := a.sessions.New()
	s.Messages = []SessionMessage{{Role: "user", Content: seasons}, {Role: "assistant", Status: "pending", GenID: "g"}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	one := &generation{id: "g", sessionID: s.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	if a.gens.hydraTakes(one, chatReq{Model: "eyes:12b", Here: true, Hydra: true}, hydraMessage{text: seasons}) || one.cancelFn != nil || one.hydra != "It is one text." {
		t.Errorf("%v, %q", one.cancelFn != nil, one.hydra)
	}
}

// Stopped before anything had come of it, a run leaves its message as any reply does: it can be answered again, or changed, and
// the chats of its steps go with it. A run that has something in it stays.
func TestARunThatNothingCameOf(t *testing.T) {
	a, o := switchApp(t)
	for _, again := range []chatReq{{Regenerate: true}, {Message: "Write two texts about winter.", EditAt: new(int)}} {
		slow, begun := toolsSay(threePieces), make(chan bool, 1)
		slow.wait, slow.then = 5*time.Second, func(map[string]any) { begun <- true }
		o.next(toolsSay(inPieces), slow, toolsSay("Snow."))
		gen := hydraSends(t, a, chatReq{Message: seasons})
		<-begun
		if err := a.stopRun(gen.sessionID); err != nil {
			t.Fatal(err)
		}
		_, r := hydraDone(t, a, gen.sessionID)
		again.SessionID, again.Model, again.Here = gen.sessionID, "eyes:12b", true
		next, err := a.gens.Start(again)
		if err != nil {
			t.Fatalf("%+v: %v", again, err)
		}
		waitSaved(t, a, next)
		s, _ := a.sessions.Get(gen.sessionID)
		if len(s.Messages) != 2 || s.Messages[0].Content != firstOf(again.Message, seasons) || s.Messages[1].Content != "Snow." || len(r.Steps) != 1 {
			t.Errorf("%+v after %+v", s.Messages, r)
		}
		if _, err := a.sessions.Get(r.Steps[0].Chat); err == nil {
			t.Error("the chat of its step is left, and in no list")
		}
	}
	gen := atWork(t, a, o)
	if err := a.stopRun(gen.sessionID); err != nil {
		t.Fatal(err)
	}
	hydraDone(t, a, gen.sessionID)
	if _, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Regenerate: true, Model: "eyes:12b", Here: true}); err == nil {
		t.Error("what a run had done went for another reply")
	}
}

// A chat's runs don't get in each other's way: one that was cut off long ago stays so while another works, and a step you
// write on in belongs to its own run, whose Stop isn't yours.
func TestSeveralRunsInOneChat(t *testing.T) {
	a, _ := toolsApp(t, newToolsOllama(t))
	long, now := time.Now().Add(-48*time.Hour), time.Now()
	step := a.sessions.New()
	s := a.sessions.New()
	step.StepOf = s.ID
	s.Messages = []SessionMessage{{Role: "user", Content: "one"}, {Role: "assistant", LongRun: &LongRun{Hydra: true, State: "working", Began: long, Phases: []RunPhase{{ID: "pieces"}}, Steps: []RunStep{{Chat: step.ID, Phase: "pieces", Status: "done"}}}},
		{Role: "user", Content: "two"}, {Role: "assistant", LongRun: &LongRun{Hydra: true, State: "working", Began: now}}}
	for _, x := range []*Session{step, s} {
		if err := a.sessions.Save(x); err != nil {
			t.Fatal(err)
		}
	}
	a.hydraGoing.Store(s.ID, &hydraLead{app: a, run: s.ID, began: now, stop: func() {}})
	runs := longRunsOf(s)
	a.settleRun(s.ID, runs[0])
	if a.settleRun(s.ID, runs[1]); runs[0].State != "stopped" || runs[1].State != "working" {
		t.Errorf("the old one %s, the new one %s", runs[0].State, runs[1].State)
	}
	a.stepBegins(s.ID, step.ID, nil, "On", 2)
	a.stepEnds(s.ID, step.ID, SessionMessage{Role: "assistant", Tokens: 7})
	got, _ := a.sessions.Get(s.ID)
	if runs = longRunsOf(got); len(runs[1].Steps) != 0 || len(runs[0].Steps) != 1 || runs[0].Steps[0].Tokens != 7 {
		t.Errorf("it went to the wrong run: %+v and %+v", runs[0].Steps, runs[1].Steps)
	}
	yours, led := &generation{id: "y", sessionID: step.ID, run: s.ID, status: "running"}, &generation{id: "l", sessionID: step.ID, run: s.ID, led: true, status: "running"}
	a.gens.mu.Lock()
	a.gens.gens["y"], a.gens.gens["l"] = yours, led
	a.gens.mu.Unlock()
	if err := a.stopRun(s.ID); err != nil {
		t.Fatal(err)
	}
	if yours.cancelled || !led.cancelled {
		t.Errorf("Stop: yours %v, the run's %v", yours.cancelled, led.cancelled)
	}
}

// What a run makes goes into a folder of its own in the one you picked: never into an earlier run's, nor into one of yours
// that happens to be called like the chat.
func TestARunsFolderIsNobodyElses(t *testing.T) {
	a, _ := toolsApp(t, newToolsOllama(t))
	mine := chatFolderWith(t, map[string]string{"Fox/diary.txt": "mine"})
	s := a.sessions.New()
	s.Title, s.Named, s.Folder = "Fox", true, mine
	var were []string
	for i := range 3 {
		s.Messages = append(s.Messages, SessionMessage{Role: "user", Content: "x"}, SessionMessage{Role: "assistant", LongRun: &LongRun{State: "working", Began: time.Now()}})
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
		from := chatFolderWith(t, map[string]string{"index.html": strings.Repeat("v", i+1)})
		for range 2 { // each version into the same one
			if err := a.runBrings(t.Context(), s.ID, runBrought{Folder: from, Show: []string{"index.html"}}); err != nil {
				t.Fatal(err)
			}
		}
		s, _ = a.sessions.Get(s.ID)
		were = append(were, longRunOf(s).Folder)
	}
	if were[0] == were[1] || were[1] == were[2] || were[0] == were[2] || filepath.Base(were[0]) == "Fox" {
		t.Errorf("%v", were)
	}
	for i, at := range were {
		if b, _ := os.ReadFile(filepath.Join(at, "index.html")); len(b) != i+1 {
			t.Errorf("run %d has %q", i+1, b)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(mine, "Fox", "diary.txt")); string(b) != "mine" {
		t.Errorf("a file of yours: %q", b)
	}
}

// A /name earlier in the chat is only quoted to whoever writes a piece: it calls nothing there.
func TestPiecesCallNoSkills(t *testing.T) {
	a, o := switchApp(t)
	a.skills.installBuiltins()
	a.updateConfig(func(c *Config) { c.SkillsAuto = true }) // nor do its words pick one, where Settings lets them
	o.summary = "kanban-board"
	o.next(toolsSay("A page."))
	gen := hydraSends(t, a, chatReq{Message: "/signal a page for my farm"})
	if s, _ := a.sessions.Get(gen.sessionID); len(s.Messages[0].Skills) == 0 && s.Messages[0].SkillLine == "" {
		t.Fatal("/signal isn't called in the first place")
	}
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	o.answers = func(string) string { return "Fine." }
	hydraSends(t, a, chatReq{SessionID: gen.sessionID, Message: seasons})
	_, r := hydraDone(t, a, gen.sessionID)
	if r == nil || r.State != "done" {
		t.Fatalf("%+v", r)
	}
	for _, st := range r.Steps {
		s, err := a.sessions.Get(st.Chat)
		if err != nil {
			t.Fatal(err)
		}
		if m := s.Messages[0]; len(m.Skills) > 0 || m.SkillLine != "" || !strings.Contains(m.Content, "/signal a page for my farm") {
			t.Errorf("%s: %v", st.Title, m.Skills)
		}
	}
}
