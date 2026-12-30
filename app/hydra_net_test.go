package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A slip in a step costs that step, and one in a run the run, whose reply says so. Chimera goes on: these would end the test
// program with every other test in it.
func TestASlipInARunCostsTheRun(t *testing.T) {
	a, _ := switchApp(t)
	begin := func(way *hydraWay) *Session {
		s := a.sessions.New()
		l := a.newHydraLead(s.ID, chatReq{}, "make it")
		l.lanes = func() []hydraLane { return []hydraLane{{device: "a", name: "Desk"}, {device: "b", name: "Attic"}} }
		now := time.Now()
		s.Messages = append(s.Messages, SessionMessage{Role: "user", Content: "make it", At: now}, SessionMessage{Role: "assistant", At: now, LongRun: &LongRun{Hydra: true, Kind: "hydra-" + way.id, State: "working", Began: now, Phases: []RunPhase{{ID: "x"}}}})
		must(t, a.sessions.Save(s))
		a.hydraGoing.Store(s.ID, l)
		l.lead(way)
		s, err := a.sessions.Get(s.ID)
		must(t, err)
		return s
	}
	var nobody *gamePlan
	s := begin(&hydraWay{id: "slip", work: func(*hydraLead) hydraEnd { return hydraEnd{Text: nobody.Title} }})
	if m := s.Messages[1]; m.LongRun.State == "working" || !m.LongRun.Naught || !strings.Contains(mustJSON(m), "Something in it broke off") {
		t.Errorf("the run says: %s", mustJSON(m))
	}
	told := 0
	s = begin(&hydraWay{id: "steps", work: func(l *hydraLead) hydraEnd {
		got := hydraShare(l, hydraPool{Tries: 2, Until: time.Now().Add(20 * time.Second)}, []hydraJob[string]{
			{Key: "well", Do: func(context.Context, hydraLane) (string, error) { return "fine", nil }, Done: func(string) { told++; panic("told of it badly") }},
			{Key: "slip", Do: func(context.Context, hydraLane) (string, error) { return nobody.Title, nil }},
		})
		if _, there := got["slip"]; got["well"] != "fine" || there {
			t.Errorf("the steps gave %v", got)
		}
		return hydraEnd{Text: "One of two."}
	}})
	if m := s.Messages[1]; m.LongRun.State != "done" || m.Content != "One of two." || told != 1 {
		t.Errorf("told %d times: %s", told, mustJSON(m))
	}
}
