package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// What reviewers found wrong with Hydra's common base (hydra_lead.go, hydra_way.go, hydra_pieces.go, long_run.go) on Dec 29
// 2026, a test for each that fails without its mend. Those that fit one of the tests in hydra_lead_test.go and
// hydra_life_test.go better are there.

// inThree answers Hydra's own questions as for three pieces, and all else with these words.
func inThree(words string) func(said string) string {
	return func(said string) string {
		switch {
		case strings.HasPrefix(said, "Several computers stand ready"):
			return inPieces
		case strings.Contains(said, "Cut it into pieces for them"):
			return threePieces
		}
		return words
	}
}

// inANetwork has an app know these computers of its network, whose host is at that address.
func inANetwork(a *App, host string, devices ...DeviceView) {
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceID, c.Owner = host, "t", "me", "Alex" })
	a.node.mu.Lock()
	a.node.snap, a.node.hubOK, a.node.downAt = &NetSnapshot{Devices: devices}, true, time.Time{}
	a.node.mu.Unlock()
}

func aLender(id, model string, params float64) DeviceView {
	return DeviceView{ID: id, Name: id, Owner: "Alex", Online: true, Lending: true, OllamaOK: true, Models: []ModelInfo{{Name: model, ParamsB: params, Caps: []string{"completion"}}}}
}

// askedAt is a network's host that takes no work, and what it was asked for.
func askedAt(t *testing.T) (url string, asked func() []submitReq) {
	var mu sync.Mutex
	var all []submitReq
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q submitReq
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/steps") && json.NewDecoder(r.Body).Decode(&q) == nil {
			mu.Lock()
			all = append(all, q)
			mu.Unlock()
		}
		http.Error(w, `{"error":"not now"}`, 409)
	}))
	t.Cleanup(hub.Close)
	return hub.URL, func() []submitReq { mu.Lock(); defer mu.Unlock(); return slices.Clone(all) }
}

// withEngine is an app with a stand-in for an engine of its own, and one for its Ollama.
func withEngine(t *testing.T, edit func(*EngineSpec)) (*App, *toolsOllama) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	a, _ := standInEngines(t, edit, "one", "Engine One")
	o := newToolsOllama(t)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", OSVersion: "26.2", Chip: "Apple M4 Max", RAMGB: 64, Cores: 16}
	a.sysMu.Unlock()
	a.ollama.check()
	return a, o
}

// ---------- how it's asked which way is best ----------

// A chat on an engine here: nothing of Hydra's loads a model of Ollama's beside it. The engine would have to stop for that, and
// then read the whole chat again.
func TestAChatsEngineIsLeftAlone(t *testing.T) {
	a, o := withEngine(t, nil)
	loaded := func() int { o.mu.Lock(); defer o.mu.Unlock(); return len(o.asked) + len(o.quick) }
	sends := func(id, words string) *Session {
		t.Helper()
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: words, Model: "engine:one", Thinking: "off", Hydra: true})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		return s
	}
	if lanes := a.newHydraLead("x", chatReq{Model: "engine:one"}, seasons).lanes(); len(lanes) > 0 {
		t.Errorf("the engine isn't up yet, and %s is to be loaded beside it", lanes[0].model)
	}
	s := sends("", "echo "+seasons)
	server := enginePID(a, "one")
	if s = sends(s.ID, "echo "+seasons); s.Messages[3].Content != seasons || server == 0 || enginePID(a, "one") != server || loaded() > 0 {
		t.Errorf("Ollama was asked %d times, the engine was started again: %v, and its reply is %q", loaded(), enginePID(a, "one") != server, s.Messages[3].Content)
	}
	for _, status := range []string{"starting", "ready", "stopping"} {
		setStatus(a, "one", status)
		if lanes := a.newHydraLead(s.ID, chatReq{Model: "engine:one"}, seasons).lanes(); len(lanes) > 0 {
			t.Errorf("the engine is %s, and %s is to be loaded beside it", status, lanes[0].model)
		}
	}
	setStatus(a, "one", "ready") // as it is
}

// Hydra's question goes to the model that writes the reply, in the window the reply has. Another model or another window is
// loaded anew with each message, and the chat read from its start.
func TestTheQuestionGoesTheReplysWay(t *testing.T) {
	long := strings.Repeat("The sun rises over the hills. ", 4500)
	for _, x := range []struct {
		ram  float64
		said string
		req  chatReq
	}{
		{64, "", chatReq{}},
		{64, "", chatReq{ToolsOn: true}}, // the best one with tools isn't the best of all
		{24, "", chatReq{Model: "eyes:12b", Here: true, Thinking: "off"}},
		{24, "", chatReq{Model: "eyes:12b", Here: true, Thinking: "off", ToolsOn: true}}, // little room beside it, and a window that stays
		{16, long, chatReq{}},
	} {
		a, o := switchApp(t)
		a.sysMu.Lock()
		a.sys.RAMGB = x.ram
		a.sysMu.Unlock()
		if x.said != "" {
			s := a.sessions.New()
			s.Messages = []SessionMessage{{Role: "user", Content: "Tell me about the hills."}, {Role: "assistant", Content: x.said}}
			if err := a.sessions.Save(s); err != nil {
				t.Fatal(err)
			}
			x.req.SessionID = s.ID
		}
		o.next(toolsSay(fromOneHand), toolsSay("Buds."))
		x.req.Message, x.req.Hydra = seasons, true
		gen, err := a.gens.Start(x.req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		if asked, _, _ := o.got(); len(asked) != 2 || asked[0]["model"] != asked[1]["model"] || numCtx(asked[0]) == 0 || numCtx(asked[0]) != numCtx(asked[1]) {
			t.Errorf("%q picked, tools %v, %d characters before: %d prompts, first %v with %.0f tokens, then %v with %.0f", x.req.Model, x.req.ToolsOn, len(x.said), len(asked),
				asked[0]["model"], numCtx(asked[0]), asked[len(asked)-1]["model"], numCtx(asked[len(asked)-1]))
		}
	}
}

// A model that has to be loaded first gets the time for it: a load that's called off would begin anew for the reply.
func TestAModelThatLoadsHasTheTime(t *testing.T) {
	a, o := switchApp(t)
	heard, loads := hydraWayTime, hydraWayLoads
	hydraWayTime, hydraWayLoads = 100*time.Millisecond, 10*time.Second
	t.Cleanup(func() { hydraWayTime, hydraWayLoads = heard, loads })
	way := toolsSay(inPieces)
	way.then = func(map[string]any) { time.Sleep(400 * time.Millisecond) } // nothing is heard until it's there
	o.next(way, toolsSay(threePieces))
	gen := hydraSends(t, a, chatReq{Message: seasons})
	if s, r := hydraDone(t, a, gen.sessionID); r == nil {
		t.Errorf("the question was called off as its model was loaded: %q", s.Messages[1].Hydra)
	}
}

// The words of a chat stay where the chat is: nobody else is asked about it who has the same model, and a quicker computer.
func TestTheQuestionStaysWhereTheChatIs(t *testing.T) {
	a, o := switchApp(t)
	host, asked := askedAt(t)
	me, sams := aLender("me", "eyes:12b", 12), aLender("sams", "eyes:12b", 12)
	sams.Owner, sams.Models[0].TokS = "Sam", 90
	inANetwork(a, host, me, sams)
	o.next(toolsSay("All three."))
	hydraSends(t, a, chatReq{Message: seasons})
	if all := asked(); len(all) > 0 {
		t.Errorf("a chat on this computer's own model, and its question went to %q in the network", all[0].Target)
	}
}

// A long chat on an engine here: another computer's model is asked how it's done, in a window that model has, not in one as big
// as the chat.
func TestAnotherComputerIsAskedInAWindowItHas(t *testing.T) {
	a, _ := toolsApp(t, newToolsOllama(t))
	host, asked := askedAt(t)
	laptop := aLender("laptop", "mid:14b", 14)
	laptop.Models[0].CtxMax = 32768
	inANetwork(a, host, laptop)
	s := a.sessions.New()
	s.Messages = []SessionMessage{{Role: "user", Content: "Tell me about the hills."}, {Role: "assistant", Content: strings.Repeat("The sun rises over the hills. ", 6000)}, {Role: "user", Content: seasons}, {Role: "assistant", Status: "pending", GenID: "g"}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	l := a.newHydraLead(s.ID, chatReq{Model: "engine:one"}, seasons)
	_, _ = l.askWay(t.Context(), &generation{}, l.hydraWays(s), hydraMessage{text: seasons, history: buildHistory(s.Messages[:3])})
	if all := asked(); len(all) != 1 || all[0].Target != "laptop" || all[0].NeedCtx > 32768 {
		t.Errorf("a model with a window of 32768 was asked %d times: %+v", len(all), all)
	}
}

// The quickest computer is at something that takes long. Neither the question nor the cutting waits for it while another is
// free, and the run ends without it.
func TestNobodyWaitsForWhoIsBusy(t *testing.T) {
	look, second := hydraLook, hydraSecond
	hydraLook, hydraSecond = 20*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { hydraLook, hydraSecond = look, second })
	_, a, by := pileNet(t, "Studio", "Laptop") // both with the same model
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	for _, o := range by {
		answers := inThree("Text.")
		o.says = func(x pileAsked) string { return answers(x.msgs[len(x.msgs)-1].Content) }
		o.waits = func(x pileAsked) chan struct{} {
			if strings.Contains(x.msgs[len(x.msgs)-1].Content, "a very long story") {
				return hold
			}
			return nil
		}
	}
	by["Laptop"].app.perf.Record("mid:14b", ChatStats{EvalCount: 9000, EvalDuration: 10e9})
	hereUntil(t, "how quick the laptop is has got around", func() bool {
		by["Laptop"].app.node.heartbeat()
		a.node.heartbeat()
		return slices.ContainsFunc(a.newHydraLead("x", chatReq{}, "").lanes(), func(x hydraLane) bool { return x.name == "Laptop" && x.speed > 100 })
	})
	story, err := a.gens.Start(chatReq{Message: "Tell a very long story.", Model: "mid:14b", Target: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	hereUntil(t, "the laptop is at work", func() bool { return len(by["Laptop"].was()) > 0 })
	gen, err := a.gens.Start(chatReq{Message: seasons, Hydra: true})
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(8 * time.Second); a.gens.writes(gen) || a.hydraLeads(gen.sessionID); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			s, _ := a.sessions.Get(gen.sessionID)
			_, _ = a.gens.Cancel(gen.id), a.stopRun(gen.sessionID)
			t.Fatalf("8 seconds, and it still waits for the computer that's busy: %+v", longRunOf(s))
		}
	}
	s, _ := a.sessions.Get(gen.sessionID)
	if r := longRunOf(s); r == nil || r.Steps[0].Device != "Studio" || s.Messages[1].Content != "Text.\n\nText.\n\nText." {
		t.Errorf("%q in %+v", s.Messages[1].Content, r)
	}
	_ = a.gens.Cancel(story.id)
	waitSaved(t, a, story)
}

// When the chat's computer doesn't begin, a free one is asked as well: the person's own before somebody else's, only those
// where the chat is for no others, and none that would have to start an engine for it. A computer that just loads the model is
// waited for, since the reply needs that too, and a load that's called off begins anew.
func TestWhoIsAskedAsWell(t *testing.T) {
	soon, load := hydraWaySoon, hydraWayLoad
	hydraWaySoon = 20 * time.Millisecond
	t.Cleanup(func() { hydraWaySoon, hydraWayLoad = soon, load })
	a, _ := switchApp(t)
	for _, x := range []struct {
		what   string
		only   bool // only my devices
		has    bool // the studio has taken the question,
		writes bool // and begun to answer
		long   bool // it has loaded the model for a minute
		change func(studio, attic *DeviceView)
		later  func(studio, attic *DeviceView) // and after a while
		who    string
	}{
		{what: "an own one before somebody else's", who: "attic"},
		{what: "somebody else's, when no own one is free", change: func(_, attic *DeviceView) { attic.Busy = 1 }, who: "pats"},
		{what: "but not when it's only for my devices", only: true, change: func(_, attic *DeviceView) { attic.Busy = 1 }},
		{what: "nor when it would start an engine", only: true, change: func(_, attic *DeviceView) { attic.Models[0].Engine = true }},
		{what: "an engine that's up", only: true, change: func(_, attic *DeviceView) { attic.Models[0].Engine, attic.Models[0].Loaded = true, true }, who: "attic"},
		{what: "one that's free a little later", only: true, change: func(_, attic *DeviceView) { attic.Busy = 1 }, later: func(_, attic *DeviceView) { attic.Busy = 0 }, who: "attic"},
		{what: "it only loads its model", has: true},
		{what: "it loads that for very long", has: true, long: true, who: "attic"},
		{what: "it has loaded it, and takes long for the answer", has: true, writes: true, who: "attic"},
		{what: "it loads its model beside other work", has: true, change: func(studio, _ *DeviceView) { studio.Busy = 2 }, who: "attic"},
		{what: "its model is loaded, and it says nothing", has: true, change: func(studio, _ *DeviceView) { studio.Models[0].Loaded = true }, who: "attic"},
	} {
		network := func(changes ...func(studio, attic *DeviceView)) {
			studio, attic, pats := aLender("studio", "chat:30b", 30), aLender("attic", "mid:14b", 14), aLender("pats", "big:70b", 70)
			pats.Owner = "Pat"
			for _, change := range changes {
				if change != nil {
					change(&studio, &attic)
				}
			}
			inANetwork(a, "127.0.0.1:1", studio, attic, pats)
		}
		if hydraWayLoad = load; x.long {
			hydraWayLoad = 30 * time.Millisecond
		}
		network(x.change)
		if x.later != nil {
			time.AfterFunc(50*time.Millisecond, func() { network(x.later) })
		}
		l := a.newHydraLead("x", chatReq{Model: "chat:30b", Target: "studio", Private: x.only}, seasons)
		lanes := l.lanes
		l.lanes = func() []hydraLane { return slices.DeleteFunc(lanes(), func(on hydraLane) bool { return on.here }) } // but for this one
		var mu sync.Mutex
		var asked []string
		ended := 0
		l.prompt = func(ctx context.Context, _ *generation, r hydraRoute, _ submitReq, hear func(genEvent)) genEvent {
			mu.Lock()
			asked = append(asked, r.target)
			mu.Unlock()
			defer func() { mu.Lock(); ended++; mu.Unlock() }()
			if r.target == "studio" {
				if x.has {
					hear(genEvent{Type: "assigned", Device: "studio", Model: "chat:30b"})
				}
				if x.writes {
					hear(genEvent{Type: "delta", Thinking: "Well."})
				}
				answers := 100 * time.Millisecond
				if x.who != "" { // not before somebody else has
					answers = 5 * time.Second
				}
				if takes(ctx, answers) != nil {
					for range 9 { // it thinks aloud until it has heard that it's called off
						hear(genEvent{Type: "delta", Thinking: "Hm."})
					}
					return genEvent{Type: "cancelled"}
				}
			}
			hear(genEvent{Type: "delta", Content: "by " + r.target})
			return genEvent{Type: "done"}
		}
		ask, over := l.asking(t.Context(), &generation{}, hydraMessage{}, 0)
		said, ok := ask(submitReq{})
		over()
		all := func() (names string, left int) {
			mu.Lock()
			defer mu.Unlock()
			return strings.Join(asked, " "), len(asked) - ended
		}
		names, left := all()
		for end := time.Now().Add(2 * time.Second); left > 0 && time.Now().Before(end); names, left = all() {
			time.Sleep(5 * time.Millisecond)
		}
		if want := strings.TrimSpace("studio " + x.who); !ok || said != "by "+firstOf(x.who, "studio") || names != want || left > 0 {
			t.Errorf("%s: %q, and %s were asked, not %s; %d of them are still at it", x.what, said, names, want, left)
		}
	}
}

// twoAsked is a message in a chat on the laptop, which is at something long, so this computer is asked as well. It answers the
// question at once, or never. open is what the network's host still has to give out or to wait for.
func twoAsked(t *testing.T, answers bool) (a *App, by map[string]*pileOllama, gen, story *generation, letGo func(), open func() int) {
	t.Helper()
	soon := hydraWaySoon
	hydraWaySoon = 50 * time.Millisecond
	t.Cleanup(func() { hydraWaySoon = soon })
	h, a, by := pileNet(t, "Studio", "Laptop")
	hold, never := make(chan struct{}), make(chan struct{})
	letGo = sync.OnceFunc(func() { close(hold) })
	t.Cleanup(func() { close(never); letGo() })
	for _, o := range by {
		o.says = func(x pileAsked) string {
			if hydrasQuestion(x) {
				return fromOneHand
			}
			return "All three."
		}
		o.waits = func(x pileAsked) chan struct{} {
			switch {
			case strings.Contains(x.msgs[len(x.msgs)-1].Content, "a very long story"):
				return hold
			case hydrasQuestion(x) && !answers:
				return never
			}
			return nil
		}
	}
	var err error
	if story, err = a.gens.Start(chatReq{Message: "Tell a very long story.", Model: "mid:14b", Target: "laptop"}); err != nil {
		t.Fatal(err)
	}
	hereUntil(t, "the laptop is at work", func() bool { return len(by["Laptop"].was()) == 1 })
	if gen, err = a.gens.Start(chatReq{Message: seasons, Model: "mid:14b", Target: "laptop", Hydra: true}); err != nil {
		t.Fatal(err)
	}
	hereUntil(t, "this computer is asked as well", func() bool { return len(by["Studio"].was()) == 1 })
	return a, by, gen, story, letGo, func() (n int) {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, st := range h.steps {
			if !isTerminal(st.Status) {
				n++
			}
		}
		return n
	}
}

func hydrasQuestion(x pileAsked) bool {
	return strings.HasPrefix(x.msgs[len(x.msgs)-1].Content, "Several computers stand ready")
}

// Stop while two are asked ends both, also at the network's host.
func TestStopWhileTwoAreAsked(t *testing.T) {
	a, by, gen, story, letGo, open := twoAsked(t, false)
	if err := a.gens.Cancel(gen.id); err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if s, _ := a.sessions.Get(gen.sessionID); s.Messages[1].Status != "cancelled" || s.Messages[1].LongRun != nil {
		t.Errorf("stopped: %+v", s.Messages[1])
	}
	hereUntil(t, "both are called off, and only the story goes on", func() bool {
		by["Studio"].mu.Lock()
		defer by["Studio"].mu.Unlock()
		return open() == 1 && by["Studio"].off == 1
	})
	letGo()
	waitSaved(t, a, story)
	if n := len(by["Laptop"].was()); n != 1 {
		t.Errorf("the laptop was asked %d times", n)
	}
}

// Once one of two has answered, the question that still waits for the busy one is taken back: it never gets there.
func TestTheSlowerOneIsNotAskedAnyMore(t *testing.T) {
	a, by, gen, story, letGo, open := twoAsked(t, true)
	hereUntil(t, "the reply waits for the laptop, and nothing else does", func() bool {
		gen.mu.Lock()
		defer gen.mu.Unlock()
		return gen.hydra != "" && open() == 2
	})
	letGo()
	waitSaved(t, a, gen)
	waitSaved(t, a, story)
	if s, _ := a.sessions.Get(gen.sessionID); s.Messages[1].Content != "All three." || s.Messages[1].Device != "Laptop" || s.Messages[1].Hydra != "It is one text." {
		t.Errorf("the reply: %+v", s.Messages[1])
	}
	if was := by["Laptop"].was(); len(was) != 2 || slices.ContainsFunc(was, hydrasQuestion) {
		t.Errorf("the laptop was asked %d times, and the question came to it after all: %v", len(was), slices.ContainsFunc(was, hydrasQuestion))
	}
}

// Away from home the network's host is out of reach. What was last heard of the others is no use then, and nobody waits for
// it: this computer answers at once, as without Hydra.
func TestWhileTheHostIsOutOfReach(t *testing.T) {
	mute, err := net.Listen("tcp", "127.0.0.1:0") // it takes a connection and says nothing
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mute.Close() })
	a, o := switchApp(t)
	a.hydraPlaces = func(ModelInfo) int { return 1 }
	inANetwork(a, "http://"+mute.Addr().String(), aLender("desk", "big:70b", 70), aLender("tower", "big:70b", 70))
	l := a.newHydraLead("x", chatReq{Model: "eyes:12b", Here: true}, seasons)
	if n := len(l.lanes()); n != 3 {
		t.Fatalf("with the host there %d take part", n)
	}
	a.node.mu.Lock()
	a.node.hubOK, a.node.downAt = false, time.Now().Add(-10*time.Minute)
	a.node.mu.Unlock()
	if lanes := l.lanes(); len(lanes) != 1 || !lanes[0].here {
		t.Errorf("these are to take part: %v", lanes)
	}
	o.answers = inThree("All three.")
	at := time.Now()
	gen := hydraSends(t, a, chatReq{Message: seasons})
	if s, r := hydraDone(t, a, gen.sessionID); r != nil || s.Messages[1].Content != "All three." || time.Since(at) > 5*time.Second {
		t.Errorf("after %v the reply is %q, in a run: %v", time.Since(at), s.Messages[1].Content, r != nil)
	}
}

// ---------- what stays with one computer ----------

// Somebody writes in the chat of a script's run while that works. One computer answers, and the script's steps still find
// their run, and its end does too.
func TestAScriptsRunGoesOnBesideAMessage(t *testing.T) {
	a, o := switchApp(t)
	o.answers = inThree("Text.")
	run := aRun(t, a, "", RunPhase{ID: "parts", Name: "Parts", Of: 2})
	step := func(title string) {
		t.Helper()
		gen, err := a.gens.Start(chatReq{Message: "Make " + title, Model: "eyes:12b", Here: true, Step: &runStepReq{Run: run, Phase: "parts", Title: title}})
		if err != nil {
			t.Fatalf("the script's step with %s: %v", title, err)
		}
		waitSaved(t, a, gen)
	}
	step("the boat")
	hydraSends(t, a, chatReq{SessionID: run, Message: seasons})
	hydraDone(t, a, run)
	step("the whale")
	err := a.endRun(run, "done")
	s, _ := a.sessions.Get(run)
	if r := s.Messages[1].LongRun; err != nil || r.State != "done" || len(r.Steps) != 2 || s.Messages[3].LongRun != nil || s.Messages[3].Content != "Text." {
		t.Errorf("its end: %v, its run %+v; the reply to the message: %+v", err, r, s.Messages[3])
	}
}

// Whoever cuts a message looks up what's asked in it: nobody else can name this week's five biggest news stories. Whoever
// writes a piece looks up what that one asks, and the numbers it cites lead to their pages. What's to be looked for is decided by
// the person's own words and the piece's, not by Hydra's around them.
func TestWhatNeedsTheWebIsLookedUp(t *testing.T) {
	web := newWebStandIns(t)
	a, o := switchApp(t)
	const news = "Write a paragraph about each of this week's three biggest news stories, with the date of each."
	for _, x := range []struct {
		small string // what the small model says that decides about searches
		off   bool   // the chat keeps off the web
		looks bool
	}{
		{small: `{"searches": ["biggest news stories this week"]}`, looks: true},
		{small: `{"searches": ["biggest news stories this week"]}`, off: true},
		{small: `{"searches": []}`},
	} {
		o.next()
		o.mu.Lock()
		o.answers, o.summary = inThree("It rained [1]."), x.small
		o.mu.Unlock()
		before, _ := web.asked()
		gen := hydraSends(t, a, chatReq{Message: news, NoWeb: x.off})
		s, r := hydraDone(t, a, gen.sessionID)
		after, _ := web.asked()
		if r == nil || (len(after) > len(before)) != x.looks || r.Web != x.looks || strings.Contains(s.Messages[1].Content, "[1](http") != x.looks {
			t.Fatalf("%s, kept off the web %v: %d searches, and the reply is %q in %+v", x.small, x.off, len(after)-len(before), s.Messages[1].Content, r)
		}
		asked, _, _ := o.got()
		for i, req := range asked[1:] {
			if strings.Contains(lastOf(req), "results of a web search") != x.looks {
				t.Errorf("%s, kept off the web %v: prompt %d of 4 comes with what was found: %v", x.small, x.off, i+1, !x.looks)
			}
		}
		o.mu.Lock()
		var about []string
		for _, req := range o.quick {
			_, words, _ := strings.Cut(lastOf(req), "The message:\n")
			about = append(about, words)
		}
		o.mu.Unlock()
		slices.Sort(about)
		if want := []string{news, "Write about autumn.", "Write about spring.", "Write about summer."}; !x.off && !slices.Equal(about, want) || x.off && len(about) > 0 {
			t.Errorf("it's decided about searches by %q", about)
		}
	}
}

// In a chat on an engine, what needs the web is the engine's, which searches with its own tools. Whether it does is asked where
// the other question went, and nothing is looked up for a piece there: this computer's Ollama would load a model beside the
// engine for that.
func TestAnEngineSearchesTheWebItself(t *testing.T) {
	a, o := switchApp(t)
	s := a.sessions.New()
	s.Messages = []SessionMessage{{Role: "user", Content: "Hello."}, {Role: "assistant", Content: "Hello."}, {Role: "user", Content: seasons}, {Role: "assistant", Status: "pending", GenID: "g"}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	for searches, way := range map[string]string{`{"searches": ["seasons 2027"]}`: "", `{"searches": []}`: "pieces"} {
		l := a.newHydraLead(s.ID, chatReq{Model: "engine:one"}, seasons)
		l.lanes = func() []hydraLane {
			return []hydraLane{{device: "attic", model: "mid:14b"}, {device: "tower", model: "mid:14b"}}
		}
		var asked []submitReq
		l.prompt = func(_ context.Context, _ *generation, _ hydraRoute, q submitReq, hear func(genEvent)) genEvent {
			if asked = append(asked, q); len(asked) == 1 {
				hear(genEvent{Type: "delta", Content: inPieces})
			} else {
				hear(genEvent{Type: "delta", Content: searches})
			}
			return genEvent{Type: "done"}
		}
		w, why := l.askWay(t.Context(), &generation{}, l.hydraWays(s), hydraMessage{text: seasons})
		if (w == nil) != (way == "") || w == nil && !strings.Contains(why, "searches itself") || len(asked) != 2 || asked[1].Messages[0].Content != webQueriesPrompt ||
			!strings.Contains(asked[1].Messages[1].Content, "The message before it:\nHello.\n\nThe message:\n"+seasons) {
			t.Errorf("%s: %v, %q after %d questions", searches, w, why, len(asked))
		}
		l.send = func(_ context.Context, _ hydraLane, q hydraPrompt) (hydraSaid, error) {
			if q.Web {
				t.Errorf("something is looked up for %q", q.Title)
			}
			said := "Text."
			if q.Phase == "cut" {
				said = threePieces
			}
			return hydraSaid{Text: said, Msg: SessionMessage{Content: said}}, nil
		}
		if end := l.inPieces(); end.Text != "Text.\n\nText.\n\nText." {
			t.Errorf("%+v", end)
		}
	}
	if o.mu.Lock(); len(o.asked)+len(o.quick) > 0 {
		t.Errorf("Ollama here was asked %d times", len(o.asked)+len(o.quick))
	}
	o.mu.Unlock()
}

// A message that calls a skill is made in one go, also in a chat on a model in Ollama, which gets the skill only as its reply
// begins.
func TestACalledSkillStaysWithOneComputer(t *testing.T) {
	a, o := switchApp(t)
	a.skills.installBuiltins()
	o.answers = inThree("A board.")
	gen := hydraSends(t, a, chatReq{Message: "/kanban-board Three boards for our teams, each with ten cards: sales, service and parts."})
	if s, r := hydraDone(t, a, gen.sessionID); r != nil || s.Messages[1].Content != "A board." || !strings.HasPrefix(s.Messages[1].Hydra, "/kanban-board is made in one go") {
		t.Errorf("a run: %v, the reply %q, and why one computer did it: %q", r != nil, s.Messages[1].Content, s.Messages[1].Hydra)
	}
}

// "Only my devices" goes with a message to an engine too while Hydra is on, since others may do pieces of it then.
func TestOnlyMyDevicesHoldsForAnEngineToo(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	const page = `const app = require("fs").readFileSync("web/app.js", "utf8"), at = app.indexOf("\nfunction chatBody("), body = app.slice(at, app.indexOf("\n}\n", at) + 2);
const box = (only) => (q) => ({ "#chk-private": { checked: only }, "#think-wrap": { hidden: true }, "#sel-think": { value: "" } })[q] || { value: "", checked: false };
for (const [hydra, only, want] of [[true, true, true], [true, false, false], [false, true, false]]) {
  const env = { $: box(only), chat: { current: "c" }, pickedModel: () => ({ model: "engine:one" }), engineFor: () => ({ id: "one" }), offline: () => false, twinsOn: () => false, hydraOn: () => hydra, hydraBetter: () => false };
  const b = new Function(...Object.keys(env), body + "\nreturn chatBody({ message: 'x' });")(...Object.values(env));
  if (b.private !== want) { console.log("Hydra " + hydra + ", only my devices " + only + ": private is " + b.private); process.exitCode = 1; }
}`
	if out, err := exec.Command(node, "-e", page).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// ---------- the pieces ----------

// Whoever plans and writes has all that was said before, also a while ago: a list of somebody's products, and one that a reply
// had. In a chat that's too long for that the last reply comes first, which "make them funnier" is about.
func TestWhoWritesHasWhatWasSaid(t *testing.T) {
	list := "Here they are:\n"
	for i := range 40 {
		list += fmt.Sprintf("%d. Tool no. %d: weighs %d grams, made of beech and steel, comes in a grey box with a strap.\n", i+1, i+1, 300+7*i)
	}
	talk := func(first ...string) (h []ChatMessage) {
		for i, x := range append(first, "Which is right for a child?", "The third.", "And for me?", "The ninth.", "Is beech hard?", "It is.", "Do they rust?", "Not soon.", "Thanks.", "Any time.") {
			h = append(h, ChatMessage{Role: []string{"user", "assistant"}[i%2], Content: x})
		}
		return h
	}
	for what, h := range map[string][]ChatMessage{"a list of yours": talk(list, "Fine."), "a reply's list": talk("List 40 tools.", list)} {
		if got := lastWhole(h); !strings.Contains(got, "weighs 573 grams") || !strings.Contains(got, "[assistant]\nNot soon.") {
			t.Errorf("%s isn't there whole five questions later: %d characters", what, len(got))
		}
	}
	poems := strings.Repeat("Blossom falls on the river. ", 1500) + "The very last line."
	h := talk(strings.Repeat("An old letter. ", 9000), strings.Repeat("An old answer. ", 9000))
	h[len(h)-1].Content = poems
	if got := lastWhole(h); !strings.Contains(got, poems) || !strings.Contains(got, "An old letter.") || strings.Contains(got, "An old answer.") || len(got) > hydraLately+(hydraNewest+1)*hydraShort {
		t.Errorf("a long chat comes as %d characters, with the last reply whole: %v", len(got), strings.Contains(got, poems))
	}
}

// What the person keeps about themselves, and for the chat's group, goes with the cutting and with every piece, as with any
// message, unless the chat goes without.
func TestYourNotesGoWithEveryPiece(t *testing.T) {
	a, o := switchApp(t)
	if _, _, err := a.memory.Add("My daughter is allergic to nuts.", "", false); err != nil {
		t.Fatal(err)
	}
	g, err := a.sessions.AddGroup("Cookbook")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.sessions.SetGroupNotes(g.ID, "Amounts are in grams."); err != nil {
		t.Fatal(err)
	}
	for _, off := range []bool{false, true} {
		o.next(toolsSay(inPieces), toolsSay(threePieces))
		o.answers = func(string) string { return "Granola." }
		gen := hydraSends(t, a, chatReq{Message: seasons, Group: g.ID, NoNotes: off})
		_, r := hydraDone(t, a, gen.sessionID)
		_, sent, _ := o.got()
		if len(sent) != 5 {
			t.Fatalf("%d prompts", len(sent))
		}
		for i, body := range sent[1:] {
			for _, note := range []string{"allergic to nuts", "Amounts are in grams"} {
				if strings.Contains(body, note) == off {
					t.Errorf("your notes are off %v, and prompt %d of 4 has %q: %v", off, i+1, note, off)
				}
			}
		}
		// Whoever writes on in a step's chat isn't told that the group's notes are gone.
		o.next(toolsSay("Fine."))
		gen, err := a.gens.Start(chatReq{SessionID: r.Steps[1].Chat, Message: "Shorter, please.", Model: "eyes:12b", Here: true})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		if s, _ := a.sessions.Get(r.Steps[1].Chat); s.Messages[2].NotesLine != "" {
			t.Errorf("the step's chat is told %q", s.Messages[2].NotesLine)
		}
	}
}

// So they do with the parts of a pile.
func TestYourNotesGoWithAPile(t *testing.T) {
	quickPile(t)
	o := newPileOllama(t)
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	t.Cleanup(a.engines.StopAll)
	a.hydraPlaces = func(ModelInfo) int { return 2 }
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", Arch: "arm64", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28}
	a.sysMu.Unlock()
	a.ollama.check()
	if _, _, err := a.memory.Add("My shop is called Tern & Fell.", "", false); err != nil {
		t.Fatal(err)
	}
	for _, off := range []bool{false, true} {
		before := len(o.was("part"))
		gen := alikeSends(t, a, chatReq{Message: pileMails(24), Model: "mid:14b", Here: true, NoNotes: off})
		hydraDone(t, a, gen.sessionID)
		parts := o.was("part")[before:]
		if len(parts) == 0 {
			t.Fatal("nobody did a part")
		}
		for _, x := range parts {
			if strings.Contains(x.msgs[0].Content, "My shop is called Tern & Fell.") == off {
				t.Errorf("your notes are off %v, and %s was told %q", off, x, x.msgs[0].Content)
			}
		}
	}
}

// Nothing is wrong with these pieces, so none goes back: each recipe has its Ingredients, two questions have the same right
// answer, a title stands over the things, or they have none.
func TestNothingIsWrongWithThesePieces(t *testing.T) {
	slips := func(text string, things ...string) string {
		c := &hydraCut{Pieces: []*hydraPiece{{Things: things}, {Things: []string{"Something else"}}}}
		return strings.Join(c.slips(c.Pieces[0], text), " ")
	}
	for _, x := range []struct {
		text   string
		things []string
	}{
		{"### Recipe 1: Tacos\n\n### Ingredients\n\n- fish\n\n### Steps\n\n1. Fry.\n\n### Recipe 2: Curry\n\n### Ingredients\n\n- rice\n\n### Steps\n\n1. Boil.", []string{"Recipe 1: Tacos", "Recipe 2: Curry"}},
		{"**Question 1**\n\nWhich river?\n\n**Right answer: C**\n\n**Question 2**\n\nWhich year?\n\n**Right answer: C**", []string{"Question 1", "Question 2"}},
		{"# Spring\n\n## March\n\nWind.\n\n## April\n\nRain.", []string{"March", "April"}},
		{"# Spring\n\nMarch is windy.\n\nApril is wet.", []string{"March", "April"}},
		{"# Loft\n\nHigh.\n\n**Harbor**\n\nWet.", []string{"Loft", "Harbor"}},
	} {
		if got := slips(x.text, x.things...); got != "" {
			t.Errorf("%q goes back with %q", x.text, got)
		}
	}
	for text, want := range map[string]string{
		"## April\n\n### Rain\n\nMuch.\n\n### Wind\n\nLittle.":               "Not in it: March.",
		"# Spring\n\n## March\n\nWind.\n\n## March\n\nWind.\n\n## April\n\n": "More than once in it: March.",
	} {
		if got := slips(text, "March", "April"); got != want {
			t.Errorf("%q: %q", text, got)
		}
	}
	if got := slips("## Question 1\n\nWho?", "Question 1", "Question 12"); got != "Not in it: Question 12." {
		t.Errorf("one of twelve questions is missing: %q", got)
	}
}

// A text that just stops in the middle of a sentence goes back to whoever wrote it. Where that doesn't help it stays as far as
// it goes, and the reply says so. What only has no full stop at its end is whole.
func TestAPieceThatStopsInTheMiddle(t *testing.T) {
	const torn = "The heat lies over the fields like a blanket that nobody can lift. In the evening the swallows fly so low that they nearly tou"
	const whole = torn + "ch the grass."
	for back, note := range map[string]string{whole: "", torn: "Breaks off in the middle: Summer."} {
		a, o := switchApp(t)
		o.next(toolsSay(inPieces), toolsSay(threePieces))
		o.answers = func(said string) string {
			switch {
			case strings.Contains(said, "It stops in the middle of a sentence: “In the evening the swallows fly so low that they nearly tou”."):
				return back
			case strings.Contains(said, "Write about summer"):
				return torn
			}
			return "Text."
		}
		gen := hydraSends(t, a, chatReq{Message: seasons})
		s, r := hydraDone(t, a, gen.sessionID)
		if m := s.Messages[1]; m.Content != "Text.\n\n"+back+"\n\nText." || m.Note != note || note != "" && r.Says != note {
			t.Errorf("%q, and it says %q and %q", m.Content, m.Note, r.Says)
		}
	}
	for _, text := range []string{
		"The hills are green and the river is wide.\nThe boats go home,\nand the light goes with them",
		"Bake it for an hour. Let it cool on a rack.\n\n- 300 g flour\n- a pinch of salt",
		"Bake it for an hour. Let it cool on a rack.\n\n## What goes with it",
		"Soft inside, crisp outside, and baked every morning. Come by today! #bread #bakery #morning #crust #warm",
		"Made of beech and steel, with a strap to hang it up. Price: 17 dollars",
		"Made of beech and steel, with a strap to hang it up. More at www.acme.example, open every day but Sunday",
		"Knead the dough for ten minutes and add approx. 300 grams of the flour from the bag",
		"The best bread in the whole of our little town. Anna",
		"Everybody should come and have a look at it! 🥐",
	} {
		if got := openEnd(text); got != "" {
			t.Errorf("%q is whole, and it's said to stop at %q", text, got)
		}
	}
}

// What comes back for a piece takes its place only when all is there that was: some models answer with a sentence about it, or
// with nothing but what was missing.
func TestAPieceIsOnlyReplacedByAllOfIt(t *testing.T) {
	cut := `{"title": "Two", "keep": "k", "pieces": [{"title": "One", "things": ["Loft", "Harbor"], "ask": "Write both."}, {"title": "Other", "things": ["Barn"], "ask": "Write it."}]}`
	first, whole := "## Loft\n\nHigh above the roofs.\n\n## Loft\n\nHigher still.", "## Loft\n\nHigh above the roofs.\n\n## Harbor\n\nWet."
	for back, want := range map[string]string{
		whole:                                  whole,
		"You're right, the second one is out.": first,
		"## Harbor\n\nWet, and loud from five in the morning.": first,
	} {
		a, o := switchApp(t)
		o.next(toolsSay(inPieces), toolsSay(cut))
		o.answers = func(said string) string {
			switch {
			case strings.Contains(said, "A program went over your piece"):
				return back
			case strings.Contains(said, "Write both."):
				return first
			}
			return "## Barn\n\nWarm."
		}
		gen := hydraSends(t, a, chatReq{Message: seasons})
		note := "" // what's still missing is said under the reply
		if want == first {
			note = "Not in it: Harbor. No computer got that done."
		}
		if s, _ := hydraDone(t, a, gen.sessionID); s.Messages[1].Content != want+"\n\n## Barn\n\nWarm." || s.Messages[1].Note != note {
			t.Errorf("sent back, it came as %q, and the reply is now %q, with %q under it", back, s.Messages[1].Content, s.Messages[1].Note)
		}
	}
	c := &hydraCut{Pieces: []*hydraPiece{{}}}
	torn := strings.Repeat("The first half of it stands here, as it was. ", 9) + "And then the swallows fly so low that they nearly tou"
	if c.mends(c.Pieces[0], torn, "And then the swallows fly so low that they nearly touch the grass.") || !c.mends(c.Pieces[0], torn, torn+"ch the grass.") {
		t.Error("only the end of a text took the place of all of it")
	}
}

// Whoever is to cut the message breaks off, or says nothing that can be read: the next one does it, and where there's no other
// one computer does all of it. There's an answer all the same.
func TestWhoeverCutsBreaksOff(t *testing.T) {
	a, o := switchApp(t)
	for _, breaks := range [][]toolsReply{
		{{status: 500, err: "the model runner stopped"}},
		{toolsSay("I'd rather not."), toolsSay("No, really.")},
	} {
		o.next(append(append([]toolsReply{toolsSay(inPieces)}, breaks...), toolsSay("All three seasons."))...)
		gen := hydraSends(t, a, chatReq{Message: seasons})
		if s, r := hydraDone(t, a, gen.sessionID); s.Messages[1].Content != "All three seasons." || r.State != "done" {
			t.Errorf("the reply is %q, and the run %s: %s", s.Messages[1].Content, r.State, r.Says)
		}
	}
	l := a.newHydraLead("x", chatReq{}, seasons)
	l.lanes = func() []hydraLane { return []hydraLane{{device: "quick", speed: 90}, {device: "slow", speed: 20}} }
	var asked []string
	l.send = func(_ context.Context, on hydraLane, _ hydraPrompt) (hydraSaid, error) {
		if asked = append(asked, on.device); on.device == "quick" {
			return hydraSaid{}, errHydraAway
		}
		return hydraSaid{Text: threePieces}, nil
	}
	if cut, err := l.cutUp(); err != nil || len(cut.Pieces) != 3 || !slices.Equal(asked, []string{"quick", "slow"}) {
		t.Errorf("%v were asked: %+v, %v", asked, cut, err)
	}
	// Stopped while it's being cut, nobody writes anything any more.
	slow, begun := toolsSay(threePieces), make(chan bool, 1)
	slow.wait, slow.then = 5*time.Second, func(map[string]any) { begun <- true }
	o.next(toolsSay(inPieces), slow, toolsSay("Too late."))
	gen := hydraSends(t, a, chatReq{Message: seasons})
	<-begun
	if err := a.stopRun(gen.sessionID); err != nil {
		t.Fatal(err)
	}
	s, r := hydraDone(t, a, gen.sessionID)
	if _, _, left := o.got(); s.Messages[1].Content != "" || r.State != "stopped" || left != 1 {
		t.Errorf("stopped: %q, %s, %d answers not asked for", s.Messages[1].Content, r.State, left)
	}
}

// A model that went round in circles was stopped where they began, so its piece isn't whole: somebody else writes it, and where
// nobody does better the reply says that it breaks off.
func TestAPieceThatWentInCircles(t *testing.T) {
	circles := toolsReply{}
	for range 2000 {
		circles.lines = append(circles.lines, map[string]any{"message": map[string]any{"role": "assistant", "content": "The lamp turns over the water, slowly.\nNobody has seen the boat come home.\nThe rain writes its name on the window.\n\n"}, "done": false})
	}
	circles.lines = append(circles.lines, endLineOf("stop", 100, 48000))
	a, o := switchApp(t)
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	var springs atomic.Int32
	o.reply = func(said string) toolsReply {
		if strings.Contains(said, "Write about summer") || strings.Contains(said, "Write about spring") && springs.Add(1) == 1 {
			return circles
		}
		return toolsSay("Text.")
	}
	gen := hydraSends(t, a, chatReq{Message: seasons})
	s, r := hydraDone(t, a, gen.sessionID)
	const want = "Breaks off in the middle: Summer."
	if m := s.Messages[1]; !strings.HasPrefix(m.Content, "Text.\n\nThe lamp turns") || !strings.HasSuffix(m.Content, "\n\nText.") || m.Note != want || r.Says != want {
		t.Errorf("under %q stands %q, and the run says %q", m.Content, m.Note, r.Says)
	}
}

// ---------- while a run works ----------

// Its person stops an engine here. While it still goes down it's no place for the next piece, which would wait for that and then
// start it again, and nothing is loaded beside it either.
func TestAnEngineThatsStoppedGetsNothingMore(t *testing.T) {
	a, _ := withEngine(t, func(s *EngineSpec) { s.Lend, s.ParamsB = true, 200 })
	me := aLender("me", "one", 200)
	me.Models[0].Engine, me.Models[0].Loaded = true, true // as last heard
	inANetwork(a, "127.0.0.1:1", me)
	l := a.newHydraLead("x", chatReq{}, seasons)
	for _, x := range []struct {
		status string
		off    bool // its person has just said so
		there  bool
	}{{status: "ready", there: true}, {status: "starting", there: true}, {status: "ready", off: true}, {status: "starting", off: true}, {status: "stopping"}} {
		a.engines.mu.Lock()
		e, _ := a.engines.getLocked("one")
		e.status, e.callingOff = x.status, x.off
		a.engines.mu.Unlock()
		if lanes := l.lanes(); (len(lanes) == 1) != x.there || len(lanes) > 0 && lanes[0].model != "one" {
			t.Errorf("it's %s, called off %v, and these take part: %+v", x.status, x.off, lanes)
		}
	}
	a.engines.mu.Lock()
	e, _ := a.engines.getLocked("one")
	e.status, e.callingOff = "stopped", false
	a.engines.mu.Unlock()
}

// Whoever still writes an answer isn't away: a computer that finishes what it's at before it stops lending, and this one, when
// its lending is switched on or off meanwhile. One that its person needs is, and one that nobody can reach.
func TestWhoStillWritesIsThere(t *testing.T) {
	a, o := switchApp(t)
	network := func(change func(me, b *DeviceView)) {
		me, b := aLender("me", "eyes:12b", 12), aLender("b", "eyes:12b", 12)
		if change != nil {
			change(&me, &b)
		}
		inANetwork(a, "127.0.0.1:1", me, b)
	}
	s, err := a.newRun(runReq{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	l := a.newHydraLead(s.ID, chatReq{Model: "eyes:12b"}, "x")
	defer l.stop()
	here, me, b := hydraLane{here: true, model: "eyes:12b"}, hydraLane{device: "me"}, hydraLane{device: "b"}
	for _, x := range []struct {
		what   string
		on     hydraLane
		change func(me, b *DeviceView)
		there  bool
	}{
		{"it lends", b, nil, true},
		{"it finishes what it's at, and then stops lending", b, func(_, b *DeviceView) { b.Draining = true }, true},
		{"it has stopped", b, func(_, b *DeviceView) { b.Lending = false }, false},
		{"nobody hears of it any more", b, func(_, b *DeviceView) { *b = DeviceView{ID: "b"} }, false},
		{"its person needs it", b, func(_, b *DeviceView) { b.GivesWay = true }, false},
		{"this one lends since it began", here, nil, true},
		{"this one finishes what it's at for the network", me, func(me, _ *DeviceView) { me.Draining = true }, true},
		{"its person needs this one, and there's another", here, func(me, _ *DeviceView) { me.GivesWay = true }, false},
	} {
		if network(x.change); l.there(x.on) != x.there {
			t.Errorf("%s: there %v", x.what, !x.there)
		}
	}
	// And so an answer of this computer's is whole, although its lending was switched on in the middle of it.
	gone := hydraGone
	hydraGone = 50 * time.Millisecond
	t.Cleanup(func() { hydraGone = gone })
	network(nil)
	o.answers = func(string) string { time.Sleep(300 * time.Millisecond); return "All of it." }
	if said, err := l.ask(l.ctx, here, hydraPrompt{Phase: "pieces", Title: "One", Words: "Write it."}); said.Text != "All of it." || err != nil {
		t.Errorf("it said %q (%v)", said.Text, err)
	}
}

// Stop comes just as answers do. Once a pile is over nobody is told of a job any more, and what came of it stays as it is.
func TestAPileIsOverWhenItEnds(t *testing.T) {
	shareLead(t)
	hydraLook = 200 * time.Microsecond
	var mu sync.Mutex
	late := 0
	for n := range 700 {
		l := &hydraLead{lanes: func() []hydraLane { return []hydraLane{{device: "a"}, {device: "b"}, {device: "c"}, {device: "d"}} }}
		l.ctx, l.stop = context.WithCancel(context.Background())
		over := false
		var jobs []hydraJob[string]
		for i := range 4 {
			jobs = append(jobs, hydraJob[string]{Key: fmt.Sprint(i), Do: func(ctx context.Context, _ hydraLane) (string, error) {
				if <-ctx.Done(); i%2 == 0 {
					return "", ctx.Err()
				}
				return "it had just come", nil
			}, Done: func(string) {
				mu.Lock()
				if over {
					late++
				}
				mu.Unlock()
			}})
		}
		time.AfterFunc(time.Duration(n*37%700)*time.Microsecond, l.stop)
		hydraShare(l, hydraPool{}, jobs)
		mu.Lock()
		over = true
		mu.Unlock()
	}
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if late > 0 {
		t.Errorf("after the end of 700 piles somebody was still told of %d jobs", late)
	}
}

// Once enough of a pile is done, a job that came to nothing still gets its second try: whoever can do it is about to be free.
func TestEnoughIsNotEnoughWhileOneWaits(t *testing.T) {
	l := shareLead(t, hydraLane{device: "a", speed: 50}, hydraLane{device: "b", speed: 50})
	hydraLate = 500 * time.Millisecond
	var out sharedOut
	var jobs []hydraJob[string]
	for i := range 10 {
		jobs = append(jobs, out.job(fmt.Sprint(i), func(ctx context.Context, _ hydraLane, n int) (string, error) {
			switch {
			case i == 0 && n == 1: // the other computer has taken 1 by then
				time.Sleep(3 * time.Millisecond)
				return "", errors.New("it came back empty")
			case i == 1:
				return "x", takes(ctx, 100*time.Millisecond)
			}
			return "x", takes(ctx, time.Millisecond)
		}))
	}
	if got := hydraShare(l, hydraPool{Enough: .8}, jobs); got["0"] == "" {
		t.Errorf("0 was with %v, had two tries left, and is given up; %d of 10 are done", out.by["0"], len(got))
	}
}

// Somebody types to an engine here, so it's up for them. A step of a run on another computer is no reason to stop it, and one
// on this computer is.
func TestAStepElsewhereLeavesTheEngineHere(t *testing.T) {
	a, _ := standInEngines(t, nil, "one", "Engine One")
	inANetwork(a, "127.0.0.1:1")
	s := a.sessions.New()
	s.Messages = []SessionMessage{{Role: "user", Content: seasons}, {Role: "assistant", LongRun: &LongRun{Hydra: true, State: "working", Began: time.Now(), Phases: []RunPhase{{ID: "pieces", Name: "The pieces"}}}}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	a.engines.mu.Lock()
	e, _ := a.engines.getLocked("one")
	e.status, e.typed = "ready", true
	a.engines.mu.Unlock()
	l := a.newHydraLead(s.ID, chatReq{}, seasons)
	step := func(on hydraLane) {
		_, _ = l.ask(t.Context(), on, hydraPrompt{Phase: "pieces", Title: "Spring", Doing: "writing", Words: "Write about spring."})
	}
	if step(hydraLane{device: "laptop", model: "mid:14b"}); !a.engines.TypedUnused("one") {
		t.Error("a step on the laptop stopped it")
	}
	if step(hydraLane{here: true, model: "mid:14b"}); a.engines.TypedUnused("one") {
		t.Error("a step here loads its model beside it")
	}
}

// Stop works at once while an engine here still gives way to Hydra's question, and no model of Ollama's is loaded before it has.
func TestStopWhileAnEngineGivesWay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in stops slowly through /bin/sh")
	}
	a, o := withEngine(t, func(s *EngineSpec) {
		s.Command = append([]string{"/bin/sh", "-c", `trap 'sleep .8; exit 0' INT; "$0" "$@"`}, s.Command...)
	})
	inANetwork(a, "127.0.0.1:1", aLender("laptop", "mid:14b", 14)) // with somebody else there, or it isn't asked
	if ok, why := a.engines.TypingStart("one"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "one", "ready")
	gen, err := a.gens.Start(chatReq{Message: seasons, Model: "eyes:12b", Here: true, Hydra: true})
	if err != nil {
		t.Fatal(err)
	}
	waitEngine(t, a, "one", "stopping")
	if err := a.gens.Cancel(gen.id); err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if asked, _, _ := o.got(); engineStatus(a, "one") != "stopping" || len(asked) > 0 || gen.final.Type != "cancelled" {
		t.Errorf("after Stop it ended %q only once the engine was %s, and Ollama was asked %d times", gen.final.Type, engineStatus(a, "one"), len(asked))
	}
}

// Whoever stops a step in its own chat doesn't want it: nobody begins it again, and the run says what's missing.
func TestAStepThatWasStoppedStaysSo(t *testing.T) {
	a, o := switchApp(t)
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	springs := make(chan bool, 10)
	waits, _ := heldUp(t)
	o.answers = func(said string) string {
		if strings.Contains(said, "Write about spring") {
			springs <- true
			waits()
		}
		return "Text."
	}
	gen := hydraSends(t, a, chatReq{Message: seasons})
	<-springs
	for _, step := range a.gens.ofRun(gen.sessionID) {
		if s, err := a.sessions.Get(step.sessionID); err == nil && s.Title == "Spring" {
			if err := a.gens.Cancel(step.id); err != nil {
				t.Fatal(err)
			}
		}
	}
	s, r := hydraDone(t, a, gen.sessionID)
	if len(springs) > 0 || r.State != "done" || !strings.Contains(s.Messages[1].Note, "Spring") || s.Messages[1].Content != "Text.\n\nText." {
		t.Errorf("begun again: %v; the run is %q, under the reply stands %q, and it is %q", len(springs) > 0, r.State, s.Messages[1].Note, s.Messages[1].Content)
	}
}

// While a run works its reply still grows, piece by piece. A change by hand would be gone with the next one, a summary would
// leave out all that comes after it, and a long task would write beside it.
func TestAReplyThatStillGrowsIsLeftAlone(t *testing.T) {
	a, o := switchApp(t)
	code, now := "```sql\nSELECT 1;\n```", time.Now()
	s := a.sessions.New()
	s.Title = "Seasons"
	s.Messages = []SessionMessage{{Role: "user", Content: "What is a season?", At: now}, {Role: "assistant", Content: strings.Repeat("Buds open along the river. ", 400), At: now}}
	a.startOlder(s, now)
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	waits, opens := heldUp(t)
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	o.answers = func(said string) string {
		if strings.Contains(said, "Write about spring") {
			return code
		}
		waits()
		return "Text."
	}
	hydraSends(t, a, chatReq{SessionID: s.ID, Message: seasons})
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) { // the first piece stands there, two are being written
		if s, _ = a.sessions.Get(s.ID); s.Messages[3].Content == code {
			break
		} else if time.Now().After(end) {
			t.Fatalf("the reply is %q", s.Messages[3].Content)
		}
	}
	change := func(was string) int {
		b, _ := json.Marshal(map[string]string{"before": was, "content": strings.Replace(was, "SELECT 1", "SELECT 2", 1)})
		w, r := httptest.NewRecorder(), httptest.NewRequest("PUT", "/api/sessions/"+s.ID+"/messages/3/content", strings.NewReader(string(b)))
		r.Host = "127.0.0.1:7470"
		r.Header.Set("X-Chimera", "1")
		a.routes().ServeHTTP(w, r)
		return w.Code
	}
	if got := change(code); got != 409 {
		t.Errorf("a change by hand while it's written is taken: %d", got)
	}
	if _, err := a.compactPartOf(s, 0, compactBy{asked: true, manual: true}); err == nil {
		t.Error("it's summed up while it's still written")
	}
	if _, err := a.tasks.Start(taskReq{SessionID: s.ID, Goal: "Write a book about all four."}); !errors.Is(err, errHydraAtWork) {
		t.Errorf("a long task begins beside it: %v", err)
	}
	opens()
	s, _ = hydraDone(t, a, s.ID)
	if got := change(s.Messages[3].Content); got != 200 {
		t.Errorf("a change once it's all there: %d", got)
	}
	if _, err := a.compactPartOf(s, 0, compactBy{asked: true, manual: true}); err != nil {
		t.Errorf("summed up once it's all there: %v", err)
	}
}

// With a full disk the end of a run waits until there's room, as a reply does. What was made isn't lost, and nobody is told
// that Chimera was closed.
func TestARunsEndWaitsForRoomOnTheDisk(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("a folder can't be closed to whoever runs this")
	}
	again := saveAgainIn
	saveAgainIn = 20 * time.Millisecond
	t.Cleanup(func() { saveAgainIn = again })
	a, _ := switchApp(t)
	room := func(yes bool) {
		t.Helper()
		if err := os.Chmod(a.sessions.dir, map[bool]os.FileMode{true: 0o755, false: 0o555}[yes]); err != nil {
			t.Error(err)
		}
	}
	defer room(true)
	for want, stop := range map[string]bool{"done": false, "stopped": true} {
		s := a.sessions.New()
		s.Title = "Seasons"
		s.Messages = []SessionMessage{{Role: "user", Content: seasons, At: time.Now()}, {Role: "assistant", At: time.Now(), LongRun: &LongRun{Hydra: true, State: "working", Began: time.Now()}}}
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
		l := a.newHydraLead(s.ID, chatReq{}, seasons)
		a.hydraGoing.Store(s.ID, l)
		room(false)
		if stop {
			_ = a.stopRun(s.ID)
		}
		go l.lead(&hydraWay{id: "pieces", work: func(*hydraLead) hydraEnd { return hydraEnd{Text: "Heat."} }})
		time.Sleep(100 * time.Millisecond)
		if !a.hydraLeads(s.ID) {
			t.Errorf("%s: it was given up", want)
		}
		room(true)
		if now, r := hydraDone(t, a, s.ID); now.Messages[1].Content != "Heat." || r.State != want {
			t.Errorf("once there was room again, the reply is %q and the run %q, not %q", now.Messages[1].Content, r.State, want)
		}
	}
}
