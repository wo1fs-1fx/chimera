package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Hydra, the switch (hydra_lead.go, hydra_way.go): a message is looked at first; most go to one computer as ever, the
// others are cut up, and whoever is free takes the next piece (hydra_share.go).

const (
	inPieces    = `{"way": "pieces", "why": "Three separate texts."}`
	fromOneHand = `{"way": "one", "why": "It is one text."}`
	threePieces = `{"title": "Three seasons", "keep": "Two sentences each, no headings.", "pattern": "A …\n\nof it", "pieces": [{"title": "Spring", "ask": "Write about spring."}, {"title": "Summer", "ask": "Write about summer."}, {"title": "Autumn", "ask": "Write about autumn."}]}`
	seasons     = "Write three texts about spring, summer and autumn."
)

// switchApp is an app whose Ollama gives several answers at once, so that one computer is two lanes and more.
func switchApp(t *testing.T) (*App, *toolsOllama) {
	t.Helper()
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	look, rests := hydraLook, hydraRests
	hydraLook, hydraRests = 20*time.Millisecond, time.Millisecond
	t.Cleanup(func() { hydraLook, hydraRests = look, rests })
	a.hydraPlaces = func(ModelInfo) int { return 3 }
	return a, o
}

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

// hydraSends sends a message with Hydra on, and waits until its reply is written, or has become a run.
func hydraSends(t *testing.T, a *App, req chatReq) *generation {
	t.Helper()
	req.Hydra, req.Here = true, true
	req.Model = firstOf(req.Model, "eyes:12b")
	gen, err := a.gens.Start(req)
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); a.gens.writes(gen); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it's still being written")
		}
	}
	return gen
}

func TestHydraCutsAMessageAndPutsItTogether(t *testing.T) {
	a, o := switchApp(t)
	a.hydraPlaces = func(ModelInfo) int { return 2 }
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	o.answers = func(said string) string {
		for _, x := range []string{"spring", "summer", "autumn"} {
			if strings.Contains(said, "Write about "+x) {
				return strings.ToUpper(x[:1]) + x[1:] + "."
			}
		}
		return ""
	}
	gen := hydraSends(t, a, chatReq{Message: seasons})
	if gen.final == nil || !gen.final.Hydra {
		t.Fatalf("the reply didn't become a run: %+v", gen.final)
	}
	id := gen.sessionID
	s, r := hydraDone(t, a, id)
	if len(s.Messages) != 2 || s.Messages[0].Content != seasons || s.Messages[1].Content != "Spring.\n\nSummer.\n\nAutumn." || s.Messages[1].Status != "" || s.Messages[1].GenID != "" {
		t.Fatalf("the chat: %+v", s.Messages)
	}
	if r.Title != "Three seasons" || !r.Hydra || r.Kind != "hydra-pieces" || r.State != "done" || len(r.Steps) != 4 || r.Says != "Cut into 3 pieces. Whoever is free takes the next one." || r.Steps[0].Says != "3 pieces" {
		t.Errorf("its run: %+v", r)
	}
	if j := r.phase("join"); j.Began == nil || j.Ended == nil {
		t.Errorf("it doesn't say that it was put together: %+v", j)
	}
	asked, _, _ := o.got()
	for i, req := range asked[2:] {
		if said := lastOf(req); !strings.Contains(said, "Two sentences each") || !strings.Contains(said, "with your words for the …:\nA …\n\nof it\n\nYour piece is number") || !strings.Contains(said, "spring, summer and autumn") || req["think"] != false {
			t.Errorf("piece %d: %v %s", i, req["think"], said)
		}
	}
	if l := a.sessions.List(); len(l) != 1 || !l[0].Run || !l[0].Hydra {
		t.Errorf("the list: %+v", l)
	}
	if _, err := a.unfoldRun(id); err == nil {
		t.Error("taken apart, the chat goes with what you wrote in it")
	}

	// The next message in the same chat knows what came before, and may be one computer's.
	o.answers = nil
	o.next(toolsSay(fromOneHand), toolsSay("Snow."))
	hydraSends(t, a, chatReq{SessionID: id, Message: "And write two about winter?"})
	if s, _ = a.sessions.Get(id); len(s.Messages) != 4 || s.Messages[3].Content != "Snow." || s.Messages[3].Hydra != "It is one text." || s.Messages[3].LongRun != nil {
		t.Errorf("the second: %+v", s.Messages[len(s.Messages)-1])
	}
	if asked, _, _ = o.got(); !strings.Contains(lastOf(asked[0]), "Summer.") || !strings.Contains(lastOf(asked[1]), "And write two about winter?") || strings.Contains(lastOf(asked[1]), "pieces") {
		t.Errorf("without what came before, or in other words than yours: %q", lastOf(asked[len(asked)-1]))
	}
	if err := a.deleteChat(id); err != nil || len(a.sessions.ListAll()) != 0 {
		t.Errorf("these are left: %v (%v)", titlesOf(a.sessions.ListAll()), err)
	}
}

func numCtx(req map[string]any) float64 {
	o, _ := req["options"].(map[string]any)
	n, _ := o["num_ctx"].(float64)
	return n
}

// What one computer does is written as without Hydra, word for word, and most of it without asking anybody.
func TestHydraLeavesOneThingToOneComputer(t *testing.T) {
	a, o := switchApp(t)
	o.next(toolsSay("Hello."))
	gen := hydraSends(t, a, chatReq{Message: "Say hello."})
	s, _ := a.sessions.Get(gen.sessionID)
	if m := s.Messages[1]; m.Content != "Hello." || m.LongRun != nil || m.Hydra == "" {
		t.Errorf("%+v", m)
	}
	with, _, _ := o.got()
	o.next(toolsSay("Hello."))
	plain, err := a.gens.Start(chatReq{Message: "Say hello.", Model: "eyes:12b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, plain)
	without, _, _ := o.got()
	if len(with) != 1 || len(without) != 1 || numCtx(with[0]) != numCtx(without[0]) || strings.SplitN(lastOf(with[0]), "[Chimera", 2)[0] != strings.SplitN(lastOf(without[0]), "[Chimera", 2)[0] {
		t.Errorf("with Hydra on %v, without %v", with, without)
	}
	// What takes all computers a good while is asked about twice, and only one answer begins it.
	for _, x := range []string{"Board.", "Hm"} {
		o.next(toolsSay(`{"way": "game", "why": "It's a game."}`), toolsSay(x), toolsSay("Chess it is."))
		gen = hydraSends(t, a, chatReq{Message: "Make a pixel art game with three levels."})
		if s, _ = a.sessions.Get(gen.sessionID); s.Messages[1].Content != "Chess it is." || s.Messages[1].LongRun != nil {
			t.Errorf("%s: %+v", x, s.Messages[1])
		}
	}
	if asked, _, _ := o.got(); !strings.Contains(lastOf(asked[1]), "three levels.\n\n---\nWhich kind of game") {
		t.Errorf("the second question: %s", lastOf(asked[1]))
	}
	// Nothing that can be read, and a way there isn't: one computer.
	for _, x := range []string{"Hm.", `{"way": "circus"}`} {
		o.next(toolsSay(x), toolsSay("Done."))
		gen = hydraSends(t, a, chatReq{Message: seasons})
		if s, _ = a.sessions.Get(gen.sessionID); s.Messages[1].Content != "Done." || s.Messages[1].LongRun != nil {
			t.Errorf("%s: %+v", x, s.Messages[1])
		}
		if asked, _, _ := o.got(); len(asked) != 2 || numCtx(asked[0]) == 0 || numCtx(asked[0]) != numCtx(asked[1]) || asked[0]["think"] != false {
			t.Errorf("%s: the question goes with another window than the reply, so the model is loaded twice: %v and %v", x, asked[0]["options"], asked[1]["options"])
		}
	}
}

func TestHydraStoppedKeepsWhatIsDone(t *testing.T) {
	a, o := switchApp(t)
	a.hydraPlaces = func(ModelInfo) int { return 2 }
	begun := make(chan bool, 3)
	waits, _ := heldUp(t)
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	o.answers = func(said string) string {
		if strings.Contains(said, "Write about spring") {
			return "Buds."
		}
		begun <- true
		waits()
		return "Heat."
	}
	gen := hydraSends(t, a, chatReq{Message: seasons})
	<-begun
	<-begun // both places have one that takes its time: the first is done
	if _, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "Another.", Model: "eyes:12b", Here: true}); err == nil || !strings.Contains(err.Error(), "still at work") {
		t.Errorf("a second one beside it: %v", err)
	}
	if err := a.stopRun(gen.sessionID); err != nil {
		t.Fatal(err)
	}
	s, r := hydraDone(t, a, gen.sessionID)
	if r.State != "stopped" || s.Messages[1].Content != "Buds." || r.phase("join").Began != nil || len(r.Steps) != 4 {
		t.Errorf("stopped: %q, %+v", s.Messages[1].Content, r)
	}
}

// A run that was stopped isn't over at once: what was finished of a pixel game goes into it first. A message sent meanwhile came
// back, with the advice to stop what had been stopped. It waits for that, and goes into the chat as the run's end left it.
func TestAMessageWaitsForWhatWasStopped(t *testing.T) {
	a, o := switchApp(t)
	s, now := a.sessions.New(), time.Now()
	s.Messages = []SessionMessage{{Role: "user", Content: "A game", At: now}, {Role: "assistant", At: now, LongRun: &LongRun{Hydra: true, Kind: "hydra-game", State: "working", Began: now}}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	l := a.newHydraLead(s.ID, chatReq{}, "A game")
	l.began = now
	a.hydraGoing.Store(s.ID, l)
	send := func() error {
		_, err := a.gens.Start(chatReq{SessionID: s.ID, Message: "Make the hero red.", Model: "eyes:12b", Here: true})
		return err
	}
	if err := send(); !errors.Is(err, errHydraAtWork) {
		t.Errorf("while they're at work: %v", err)
	}
	if err := a.stopRun(s.ID); err != nil {
		t.Fatal(err)
	}
	most := hydraEnds
	t.Cleanup(func() { hydraEnds = most })
	hydraEnds = 30 * time.Millisecond
	if err := send(); !errors.Is(err, errHydraEnds) {
		t.Errorf("when that takes too long: %v", err)
	}
	hydraEnds = most
	came := make(chan error, 1)
	waits := func() {
		t.Helper()
		go func() { came <- send() }()
		select {
		case err := <-came:
			t.Fatalf("it didn't wait: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
	}
	// Stop, while it waits: it isn't sent. When none waits there's nothing to stop.
	if a.hydraUnsends(s.ID) || a.hydraUnsends("another chat") {
		t.Error("a message was stopped, and none waits")
	}
	waits()
	if !a.hydraUnsends(s.ID) {
		t.Error("it can't be stopped while it waits")
	}
	if err := <-came; !errors.Is(err, errHydraUnsent) {
		t.Errorf("stopped while it waited: %v", err)
	}
	if s, _ = a.sessions.Get(s.ID); len(s.Messages) != 2 || a.hydraUnsends(s.ID) {
		t.Errorf("stopped while it waited, the chat has %d messages", len(s.Messages))
	}
	o.next(toolsSay("It's red."))
	waits() // the next one does, as if there had been none
	l.over(hydraEnd{Text: "The game, as far as it came.", Says: "2 worlds"})
	a.hydraGoing.Delete(s.ID)
	if err := <-came; err != nil {
		t.Fatal(err)
	}
	waitFor(t, "its reply", func() bool {
		s, _ = a.sessions.Get(s.ID)
		return len(s.Messages) == 4 && s.Messages[3].Status == ""
	})
	if m := s.Messages; m[1].Content != "The game, as far as it came." || m[1].LongRun.Says != "2 worlds" || m[2].Content != "Make the hero red." || m[3].Content != "It's red." {
		t.Errorf("the chat then: %s", mustJSON(m))
	}

	// Chimera is closed while a message waits: nothing begins any more.
	l = a.newHydraLead(s.ID, chatReq{}, "A game")
	a.hydraGoing.Store(s.ID, l)
	l.stop()
	go func() { came <- send() }()
	time.Sleep(50 * time.Millisecond)
	l.quits.Store(true)
	a.hydraGoing.Delete(s.ID)
	if err := <-came; !errors.Is(err, errHydraEnds) {
		t.Errorf("as Chimera quits: %v", err)
	}
	if s, _ = a.sessions.Get(s.ID); len(s.Messages) != 4 {
		t.Errorf("as Chimera quits the chat has %d messages", len(s.Messages))
	}
}

// What only the chat's own computer can do isn't cut up, however many things it is.
func TestHydraLeavesWhatBelongsToTheChat(t *testing.T) {
	a, _ := switchApp(t)
	for want, change := range map[string]func(s *Session, m *SessionMessage, l *hydraLead, gen *generation){
		"": func(*Session, *SessionMessage, *hydraLead, *generation) {},
		"goes with files": func(_ *Session, m *SessionMessage, _ *hydraLead, _ *generation) {
			m.Attached = []AttachedFile{{Path: "a.png"}}
		},
		"open program":             func(s *Session, _ *SessionMessage, _ *hydraLead, _ *generation) { s.WorkIn = []string{"blender"} },
		"from your documents":      func(s *Session, _ *SessionMessage, _ *hydraLead, _ *generation) { s.Docs = []string{"d"} },
		"visual memory":            func(s *Session, _ *SessionMessage, _ *hydraLead, _ *generation) { s.VMC = &ChatVMC{On: true} },
		"change to the page":       func(_ *Session, _ *SessionMessage, _ *hydraLead, gen *generation) { gen.edit = &pageEditJob{} },
		"which only its own model": func(s *Session, _ *SessionMessage, _ *hydraLead, _ *generation) { s.Folder = "/a/folder/of/yours" },
		"has files": func(s *Session, _ *SessionMessage, _ *hydraLead, _ *generation) {
			s.Messages = append([]SessionMessage{{Role: "user", Attached: []AttachedFile{{Path: "a.csv"}}}, {Role: "assistant"}}, s.Messages...)
		},
		"a script's run": func(s *Session, _ *SessionMessage, _ *hydraLead, _ *generation) {
			s.Messages = append([]SessionMessage{{Role: "user"}, {Role: "assistant", LongRun: &LongRun{State: "working"}}}, s.Messages...)
		},
		"it's about files": func(s *Session, _ *SessionMessage, l *hydraLead, _ *generation) {
			s.ToolsOn, l.goal = true, "Write ten texts and put them into a Word document."
		},
		"which this chat's own model can work with": func(s *Session, _ *SessionMessage, l *hydraLead, _ *generation) {
			s.ToolsOn, l.goal = true, "Write a text for each thing in ~/Papers/prices.csv, with its price."
		},
		"step of a run":    func(s *Session, _ *SessionMessage, _ *hydraLead, _ *generation) { s.StepOf = "r" },
		"of Chimera's own": func(_ *Session, m *SessionMessage, _ *hydraLead, _ *generation) { m.By = byChimera },
		"/parallax is made in": func(_ *Session, _ *SessionMessage, l *hydraLead, _ *generation) {
			l.called = []string{"pixel-art", "parallax"}
		},
	} {
		s, gen := &Session{Messages: []SessionMessage{{Role: "user", Content: seasons}, {Role: "assistant"}}}, &generation{}
		l := a.newHydraLead("x", chatReq{Here: true, Model: "eyes:12b"}, seasons)
		change(s, &s.Messages[0], l, gen)
		if got := l.fromOneHand(gen, s); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%q: %q", want, got)
		}
	}
}

// A question doesn't wait for a busy computer while another is idle: that one is asked as well, and the first answer counts.
func TestHydraAsksAFreeComputerToo(t *testing.T) {
	a, _ := switchApp(t)
	soon := hydraWaySoon
	hydraWaySoon = 30 * time.Millisecond
	t.Cleanup(func() { hydraWaySoon = soon })
	lead := func(answers map[string]time.Duration) (*hydraLead, *sync.Map) {
		l := a.newHydraLead("x", chatReq{Model: "chat:30b", Target: "studio"}, seasons)
		l.lanes = func() []hydraLane {
			return []hydraLane{{device: "studio", model: "chat:30b"}, {device: "small", model: "chat:30b", room: 100}, {device: "no", model: "chat:30b"}, {device: "attic", model: "mid:14b"}}
		}
		var asked sync.Map
		l.prompt = func(ctx context.Context, _ *generation, r hydraRoute, _ submitReq, hear func(genEvent)) genEvent {
			if asked.Store(r.target, r.beside); r.target == "no" {
				return genEvent{Type: "error", Error: "it has no room"}
			}
			if d := answers[r.target]; d == 0 || takes(ctx, d) != nil {
				<-ctx.Done()
				return genEvent{Type: "cancelled"}
			}
			hear(genEvent{Type: "delta", Content: "by " + r.target})
			return genEvent{Type: "done"}
		}
		return l, &asked
	}
	for _, x := range []struct {
		answers map[string]time.Duration
		said    string
		both    bool
	}{
		{map[string]time.Duration{"studio": time.Millisecond, "attic": time.Millisecond}, "by studio", false},
		{map[string]time.Duration{"attic": time.Millisecond}, "by attic", true},
		{map[string]time.Duration{"studio": 60 * time.Millisecond, "attic": 5 * time.Second}, "by studio", true},
	} {
		l, asked := lead(x.answers)
		ask, over := l.asking(t.Context(), &generation{}, hydraMessage{}, 5000)
		at := time.Now()
		said, ok := ask(submitReq{})
		over()
		_, both := asked.Load("attic")
		_, small := asked.Load("small")
		if !ok || said != x.said || both != x.both || small || time.Since(at) > 3*time.Second {
			t.Errorf("%v: %q (%v), the other one asked: %v", x.answers, said, ok, both)
		}
	}
}

// Stop while Hydra still looks at the message: nothing is begun.
func TestHydraStoppedWhileItLooks(t *testing.T) {
	a, o := switchApp(t)
	slow := toolsSay(inPieces)
	slow.wait = 5 * time.Second
	begun := make(chan bool, 1)
	slow.then = func(map[string]any) { begun <- true }
	o.next(slow)
	gen, err := a.gens.Start(chatReq{Message: seasons, Model: "eyes:12b", Here: true, Hydra: true})
	if err != nil {
		t.Fatal(err)
	}
	<-begun
	if err := a.gens.Cancel(gen.id); err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	if m := s.Messages[1]; m.Status != "cancelled" || m.LongRun != nil || m.Hydra != "" || a.hydraLeads(gen.sessionID) {
		t.Errorf("%+v", m)
	}
}

// The first pieces can be read while the others are written, and only those without a gap before them.
func TestHydraShowsWhatIsThere(t *testing.T) {
	a, o := switchApp(t)
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	summer, spring, rest := make(chan bool), make(chan bool), make(chan bool)
	o.answers = func(said string) string {
		switch {
		case strings.Contains(said, "Write about summer"):
			<-summer
			return "Heat."
		case strings.Contains(said, "Write about spring"):
			<-spring
			return "Buds."
		}
		<-rest
		return "Leaves."
	}
	gen := hydraSends(t, a, chatReq{Message: seasons})
	reads := func(want string, done int) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			s, _ := a.sessions.Get(gen.sessionID)
			n := 0
			for _, st := range longRunOf(s).Steps {
				if st.Phase == "pieces" && st.Status == "done" {
					n++
				}
			}
			if got := s.Messages[1].Content; n == done && got == want {
				return
			} else if time.Now().After(end) {
				t.Fatalf("with %d done it reads %q", n, got)
			}
		}
	}
	reads("", 0)
	close(summer)
	reads("", 1)
	time.Sleep(20 * time.Millisecond)
	reads("", 1)
	close(spring)
	reads("Buds.\n\nHeat.", 2)
	close(rest)
	if s, _ := hydraDone(t, a, gen.sessionID); s.Messages[1].Content != "Buds.\n\nHeat.\n\nLeaves." {
		t.Errorf("in the end: %q", s.Messages[1].Content)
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

// ---------- sharing out (hydra_share.go) ----------

// shareLead is a lead whose computers are only names.
func shareLead(t *testing.T, lanes ...hydraLane) *hydraLead {
	look, second, late, rests := hydraLook, hydraSecond, hydraLate, hydraRests
	hydraLook, hydraSecond, hydraLate, hydraRests = 5*time.Millisecond, 30*time.Millisecond, 40*time.Millisecond, 2*time.Millisecond
	t.Cleanup(func() { hydraLook, hydraSecond, hydraLate, hydraRests = look, second, late, rests })
	l := &hydraLead{lanes: func() []hydraLane { return lanes }}
	l.ctx, l.stop = context.WithCancel(context.Background())
	return l
}

type sharedOut struct {
	mu sync.Mutex
	by map[string][]string
}

func (s *sharedOut) job(key string, do func(ctx context.Context, on hydraLane, n int) (string, error)) hydraJob[string] {
	return hydraJob[string]{Key: key, Do: func(ctx context.Context, on hydraLane) (string, error) {
		s.mu.Lock()
		if s.by == nil {
			s.by = map[string][]string{}
		}
		s.by[key] = append(s.by[key], on.device)
		n := len(s.by[key])
		s.mu.Unlock()
		return do(ctx, on, n)
	}}
}

func takes(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func TestHydraSharesThePieces(t *testing.T) {
	l := shareLead(t, hydraLane{device: "quick", speed: 90}, hydraLane{device: "slow", speed: 20})
	var out sharedOut
	var jobs []hydraJob[string]
	for i := range 8 {
		key := fmt.Sprintf("P%d", i+1)
		jobs = append(jobs, out.job(key, func(ctx context.Context, on hydraLane, n int) (string, error) {
			d := 4 * time.Millisecond
			if on.device == "slow" {
				d = 20 * time.Millisecond
			}
			switch err := takes(ctx, d); {
			case err != nil:
				return "", err
			case key == "P3" && n == 1:
				return "", errors.New("out of memory")
			case key == "P5":
				return "", errors.New("gone")
			}
			return key + " by " + on.device, nil
		}))
	}
	told := 0
	got := hydraShare(l, hydraPool{Done: func(string) { told++ }}, jobs)
	if len(got) != 7 || told != 7 || got["P5"] != "" || !strings.HasPrefix(got["P3"], "P3") {
		t.Errorf("%v, told of %d", got, told)
	}
	if x := out.by["P3"]; len(x) < 2 || x[0] == x[1] {
		t.Errorf("P3 came to nothing and was with %v", x)
	}
	if x := out.by["P5"]; len(x) != hydraTries {
		t.Errorf("P5 was with %v", x)
	}
}

// Computers that refuse everything at once don't use up the tries of a job somebody else can do, and get little of it.
func TestHydraComputersThatRefuse(t *testing.T) {
	l := shareLead(t, hydraLane{device: "r1", speed: 90}, hydraLane{device: "r2", speed: 90}, hydraLane{device: "r3", speed: 90}, hydraLane{device: "r4", speed: 90}, hydraLane{device: "good", speed: 20})
	hydraRests = 40 * time.Millisecond
	var out sharedOut
	var jobs []hydraJob[string]
	for i := range 12 {
		jobs = append(jobs, out.job(fmt.Sprint(i), func(ctx context.Context, on hydraLane, _ int) (string, error) {
			if on.device != "good" {
				return "", errors.New("no room for this much text")
			}
			return "x", takes(ctx, 10*time.Millisecond)
		}))
	}
	got := hydraShare(l, hydraPool{}, jobs)
	refused := 0
	for _, by := range out.by {
		refused += len(slices.DeleteFunc(slices.Clone(by), func(d string) bool { return d == "good" }))
	}
	if len(got) != 12 || refused > 20 {
		t.Errorf("%d of 12 done, asked in vain %d times: %v", len(got), refused, out.by)
	}
	// One that somebody stopped by hand isn't begun again.
	var told sharedOut
	got = hydraShare(shareLead(t, hydraLane{device: "a"}, hydraLane{device: "b"}), hydraPool{}, []hydraJob[string]{told.job("x", func(context.Context, hydraLane, int) (string, error) { return "", errHydraTold })})
	if len(got) != 0 || len(told.by["x"]) != 1 {
		t.Errorf("stopped by hand, and begun %d times", len(told.by["x"]))
	}
}

// An engine that its person stops isn't started again for the next job: its computer goes on with the model it has then.
func TestHydraGoesOnWithTheModelThatsThere(t *testing.T) {
	var mu sync.Mutex
	model := "big"
	l := shareLead(t)
	l.lanes = func() []hydraLane {
		mu.Lock()
		defer mu.Unlock()
		return []hydraLane{{device: "me", model: model}, {device: "me", model: model, seat: 1}}
	}
	var jobs []hydraJob[string]
	for i := range 6 {
		jobs = append(jobs, hydraJob[string]{Key: fmt.Sprint(i), Do: func(ctx context.Context, on hydraLane) (string, error) {
			mu.Lock()
			now := model
			if model = "small"; on.model != now {
				defer mu.Unlock()
				return "", fmt.Errorf("%s was started again", on.model)
			}
			mu.Unlock()
			if on.model == "big" {
				return "", errors.New("it was stopped")
			}
			return on.model, takes(ctx, time.Millisecond)
		}})
	}
	got := hydraShare(l, hydraPool{Tries: 2}, jobs)
	if len(got) != 6 || slices.ContainsFunc(slices.Collect(maps.Values(got)), func(m string) bool { return m != "small" }) {
		t.Errorf("%v", got)
	}
}

// Refused with all places of a computer at once, or by all computers in the same moment, since the line to the network's host
// broke off, say, it was refused once: a single job isn't given up in that instant. What nobody can do for good comes to its
// end all the same.
func TestHydraRefusedByAllAtOnce(t *testing.T) {
	for _, computers := range []int{1, 3, 5} {
		var lanes []hydraLane
		for i := range 4 * computers {
			lanes = append(lanes, hydraLane{device: fmt.Sprint(i / 4), seat: i % 4})
		}
		l := shareLead(t, lanes...)
		hydraRests = 30 * time.Millisecond
		at := time.Now()
		got := hydraShare(l, hydraPool{}, []hydraJob[string]{{Key: "plan", Do: func(context.Context, hydraLane) (string, error) {
			if time.Since(at) < 20*time.Millisecond { // for a moment only
				return "", errors.New("not lending")
			}
			return "there", nil
		}}, {Key: "never", Do: func(context.Context, hydraLane) (string, error) { return "", errors.New("no room for this much text") }}})
		if got["plan"] != "there" || len(got) != 1 {
			t.Errorf("%d computers: %v after %v", computers, got, time.Since(at))
		}
	}
}

// Once nothing waits the quick one does over what the slow one is at, and that one is called off.
func TestHydraDoesOverWhatASlowOneIsAt(t *testing.T) {
	l := shareLead(t, hydraLane{device: "quick", speed: 90}, hydraLane{device: "slow", speed: 20})
	var out sharedOut
	off := make(chan error, 1)
	do := func(ctx context.Context, on hydraLane, _ int) (string, error) {
		if on.device == "slow" {
			err := takes(ctx, 10*time.Second)
			off <- err
			return "slow", err
		}
		return "quick", takes(ctx, 5*time.Millisecond)
	}
	at := time.Now()
	got := hydraShare(l, hydraPool{}, []hydraJob[string]{out.job("a", do), out.job("b", do)})
	if got["a"] != "quick" || got["b"] != "quick" || time.Since(at) > 5*time.Second || !errors.Is(<-off, context.Canceled) {
		t.Errorf("%v after %v: %v", got, time.Since(at), out.by)
	}
	// Two answers at one computer aren't two computers, and Alone means nobody helps.
	for _, how := range []hydraPool{{}, {Alone: true}} {
		one := shareLead(t, hydraLane{device: "a", speed: 90}, hydraLane{device: "a", seat: 1, speed: 90})
		if how.Alone {
			one = shareLead(t, hydraLane{device: "quick", speed: 90}, hydraLane{device: "slow", speed: 20})
		}
		var alone sharedOut
		hydraShare(one, how, []hydraJob[string]{alone.job("x", func(ctx context.Context, _ hydraLane, _ int) (string, error) {
			return "x", takes(ctx, 80*time.Millisecond)
		})})
		if len(alone.by["x"]) != 1 {
			t.Errorf("%+v: x was with %v", how, alone.by["x"])
		}
	}
}

// tell is what a job's prompt says of itself, as ask does.
func tell(ctx context.Context, what hydraTold) { ctx.Value(hydraEar{}).(func(hydraTold))(what) }

func silentSoon(t *testing.T, silent, loads time.Duration) {
	was, wasLoads := hydraSilent, hydraLoads
	hydraSilent, hydraLoads = silent, loads
	t.Cleanup(func() { hydraSilent, hydraLoads = was, wasLoads })
}

// A computer that says nothing holds nobody up: its job goes to another one as soon as that's free, though it's no quicker, and it
// gets nothing else until it has said something.
func TestHydraDoesNotWaitForASilentComputer(t *testing.T) {
	silentSoon(t, 60*time.Millisecond, time.Minute)
	l := shareLead(t, hydraLane{device: "mute", speed: 90, loaded: true}, hydraLane{device: "mute", seat: 1, speed: 90, loaded: true}, hydraLane{device: "talks", speed: 20, loaded: true})
	hydraSecond = time.Minute // nothing is done over for being slow
	var out sharedOut
	var jobs []hydraJob[string]
	at := time.Now()
	for i := range 40 {
		jobs = append(jobs, out.job(fmt.Sprint(i), func(ctx context.Context, on hydraLane, _ int) (string, error) {
			tell(ctx, hydraAsked)
			if on.device == "mute" {
				return "", takes(ctx, 20*time.Second)
			}
			tell(ctx, hydraSpoke)
			return on.device, takes(ctx, 15*time.Millisecond)
		}))
	}
	got := hydraShare(l, hydraPool{}, jobs)
	if len(got) != 40 || time.Since(at) > 10*time.Second {
		t.Fatalf("%d of 40 after %v", len(got), time.Since(at))
	}
	given := 0
	for _, by := range out.by {
		given += len(slices.DeleteFunc(slices.Clone(by), func(d string) bool { return d == "talks" }))
	}
	if given > 7 { // two at first, and one more try after each rest, which gets longer (16 when it gets one each time its last is done elsewhere)
		t.Errorf("it said nothing and was given %d jobs: %v", given, out.by)
	}
}

// One that says it has to wait isn't waited for at all, and one whose model still has to be loaded gets the time for that.
func TestHydraGivesTimeToLoadAndNoneToWait(t *testing.T) {
	first := func(l *hydraLead, begins func(ctx context.Context)) time.Duration {
		at := time.Now()
		var took time.Duration
		var out sharedOut
		hydraShare(l, hydraPool{}, []hydraJob[string]{out.job("x", func(ctx context.Context, on hydraLane, n int) (string, error) {
			tell(ctx, hydraAsked)
			if n == 1 {
				begins(ctx)
				return "first", takes(ctx, 400*time.Millisecond)
			}
			took = time.Since(at)
			return "second", nil
		})})
		return took
	}
	lanes := func(loaded bool) *hydraLead {
		l := shareLead(t, hydraLane{device: "a", loaded: loaded}, hydraLane{device: "b", loaded: loaded})
		hydraSecond = time.Minute
		return l
	}
	silentSoon(t, 20*time.Second, 20*time.Second)
	if d := first(lanes(true), func(ctx context.Context) { tell(ctx, hydraWaits) }); d == 0 || d > 200*time.Millisecond {
		t.Errorf("it says that it waits, and the other one began after %v", d)
	}
	silentSoon(t, 40*time.Millisecond, 10*time.Second)
	if d := first(lanes(false), func(context.Context) {}); d != 0 {
		t.Errorf("it's loading its model, and the other one began after %v", d)
	}
	if d := first(lanes(true), func(ctx context.Context) { tell(ctx, hydraSpoke) }); d != 0 {
		t.Errorf("it's writing, and the other one began after %v", d)
	}
	if d := first(lanes(true), func(context.Context) {}); d < 40*time.Millisecond {
		t.Errorf("the other one began after %v", d)
	}
	// Loaded meanwhile, it has a minute from then on.
	var mu sync.Mutex
	there := []hydraLane{{device: "a", model: "m"}, {device: "b", model: "m"}}
	l := shareLead(t)
	hydraSecond = time.Minute
	l.lanes = func() []hydraLane { mu.Lock(); defer mu.Unlock(); return slices.Clone(there) }
	time.AfterFunc(100*time.Millisecond, func() { mu.Lock(); defer mu.Unlock(); there[0].loaded, there[1].loaded = true, true })
	if d := first(l, func(context.Context) {}); d < 130*time.Millisecond {
		t.Errorf("loaded after a tenth of a second, and the other one began after %v", d)
	}
}

// A computer that was silent and then says something gets jobs again.
func TestHydraGoesOnWithAComputerThatSpeaksAgain(t *testing.T) {
	silentSoon(t, 30*time.Millisecond, time.Minute)
	l := shareLead(t, hydraLane{device: "late", speed: 90, loaded: true}, hydraLane{device: "steady", speed: 20, loaded: true})
	hydraSecond = time.Minute
	var out sharedOut
	var jobs []hydraJob[string]
	for i := range 30 {
		jobs = append(jobs, out.job(fmt.Sprint(i), func(ctx context.Context, on hydraLane, _ int) (string, error) {
			tell(ctx, hydraAsked)
			if on.device == "late" && i == 0 {
				if err := takes(ctx, 100*time.Millisecond); err != nil {
					return "", err
				}
			}
			tell(ctx, hydraSpoke)
			d := 5 * time.Millisecond
			if on.device == "steady" {
				d = 60 * time.Millisecond
			}
			return on.device, takes(ctx, d)
		}))
	}
	got, late := hydraShare(l, hydraPool{}, jobs), 0
	for _, by := range got {
		if by == "late" {
			late++
		}
	}
	if len(got) != 30 || late < 15 {
		t.Errorf("%d done, %d of them by the one that spoke again", len(got), late)
	}
}

// A computer that goes away gives its job back, at no cost; one that comes later joins in.
func TestHydraComputersComeAndGo(t *testing.T) {
	var mu sync.Mutex
	there := []hydraLane{{device: "a"}}
	l := shareLead(t)
	l.lanes = func() []hydraLane { mu.Lock(); defer mu.Unlock(); return slices.Clone(there) }
	var out sharedOut
	var jobs []hydraJob[string]
	for i := range 6 {
		jobs = append(jobs, out.job(fmt.Sprint(i), func(ctx context.Context, on hydraLane, _ int) (string, error) {
			mu.Lock()
			away := on.device == "a" && len(there) == 1 && len(out.by) >= 2
			if away {
				there = []hydraLane{{device: "b"}, {device: "c"}}
			}
			mu.Unlock()
			if away {
				return "", errHydraAway
			}
			return on.device, takes(ctx, 5*time.Millisecond)
		}))
	}
	got := hydraShare(l, hydraPool{Tries: 1}, jobs)
	if len(got) != 6 {
		t.Fatalf("%v: %v", got, out.by)
	}
	by := map[string]int{}
	for _, on := range got {
		by[on]++
	}
	if by["a"] != 1 || by["b"] == 0 || by["c"] == 0 {
		t.Errorf("who did them: %v", by)
	}
}

// Nobody is left who could do the rest: it ends with what there is, and doesn't wait for good.
func TestHydraEndsWhenNobodyIsLeft(t *testing.T) {
	was := hydraNobody
	hydraNobody = 60 * time.Millisecond
	t.Cleanup(func() { hydraNobody = was })
	l := shareLead(t, hydraLane{device: "a"})
	quick := func(context.Context, hydraLane) (string, error) { return "x", nil }
	at := time.Now()
	got := hydraShare(l, hydraPool{}, []hydraJob[string]{{Key: "words", Do: quick}, {Key: "a look", Do: quick, Fit: func(on hydraLane) bool { return on.sees }}})
	if len(got) != 1 || got["words"] != "x" || time.Since(at) > 5*time.Second {
		t.Errorf("%v after %v", got, time.Since(at))
	}
	l.lanes = func() []hydraLane { return nil }
	if got = hydraShare(l, hydraPool{}, []hydraJob[string]{{Key: "words", Do: quick}}); len(got) != 0 {
		t.Errorf("done by nobody: %v", got)
	}
}

// With most of them done, whoever is late is given up; and at the time that was set, everything is.
func TestHydraDoesNotWaitForTheLast(t *testing.T) {
	l := shareLead(t, hydraLane{device: "a"}, hydraLane{device: "b"}, hydraLane{device: "c"})
	var out sharedOut
	jobs := func() (all []hydraJob[string]) {
		for i := range 10 {
			all = append(all, out.job(fmt.Sprint(i), func(ctx context.Context, _ hydraLane, _ int) (string, error) {
				if i == 0 {
					return "", takes(ctx, 10*time.Second)
				}
				return "x", takes(ctx, 3*time.Millisecond)
			}))
		}
		return all
	}
	at := time.Now()
	if got := hydraShare(l, hydraPool{Enough: .9, Alone: true}, jobs()); len(got) != 9 || time.Since(at) > 5*time.Second {
		t.Errorf("%d after %v", len(got), time.Since(at))
	}
	at = time.Now()
	if got := hydraShare(l, hydraPool{Until: at.Add(100 * time.Millisecond), Alone: true}, jobs()); len(got) != 9 || time.Since(at) > 5*time.Second {
		t.Errorf("%d after %v", len(got), time.Since(at))
	}
}

// ---------- the pieces ----------

func TestWhatAProgramSeesOfAPiece(t *testing.T) {
	for text, want := range map[string]string{"Fine.": "", " \n": "empty", "```js\nlet a = 1;\n```": "", "```js\nlet a = 1;": "breaks off"} {
		if got := pieceFault(SessionMessage{Content: text}); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%q: %q", text, got)
		}
	}
	many := `{"pieces": [` + strings.Repeat(`{"title": "", "ask": "One mail."},`, 14) + `{"title": "x", "ask": ""}]}`
	if c, ok := readCut(many, 12); !ok || len(c.Pieces) != 12 || strings.Count(c.Pieces[11].Ask, "One mail.") != 3 || c.Pieces[1].Title != "Piece 2" {
		t.Errorf("more than 12 pieces: %+v", c)
	}
}

// What a program is sure of in a piece goes back to whoever wrote it, once, in the same chat; and only that.
func TestAPieceWithASlipGoesBack(t *testing.T) {
	c := &hydraCut{Pieces: []*hydraPiece{{Things: []string{"Old Town", "Loft"}}, {Things: []string{"Harbor", "Question 12"}}}}
	for text, want := range map[string]string{
		"## Old Town\n\na\n\n## Loft\n\nb":                         "",
		"## The Old Town apartment\n\na\n\n## Up high\n\nb":        "", // by other names
		"No titles at all.":                                        "",
		"## Old Town\n\na\n\n## Loft\n\nb\n\n## Old Town\n\nc":     "More than once in it: Old Town.",
		"## Old Town\n\n## Rooms\n\n2\n\n## Loft\n\n## Rooms\n\n3": "", // each has its own "Rooms"
		"**Loft**\n\nb": "Not in it: Old Town.",
		"## Old Town\n\n### Loft\n\n## Loft\n\n## Harbor": "In somebody else's piece, so it doesn't belong here: Harbor.",
	} {
		if got := strings.Join(c.slips(c.Pieces[0], text), " "); got != want {
			t.Errorf("%q: %q", text, got)
		}
	}

	a, o := switchApp(t)
	cut := `{"title": "Two", "keep": "k", "pieces": [{"title": "One", "things": ["Loft", "Harbor"], "ask": "Write both."}, {"title": "Other", "things": ["Barn"], "ask": "Write it."}]}`
	o.next(toolsSay(inPieces), toolsSay(cut))
	o.answers = func(said string) string {
		switch {
		case strings.Contains(said, "More than once in it: Loft. Not in it: Harbor."):
			return "## Loft\n\nHigh.\n\n## Harbor\n\nWet."
		case strings.Contains(said, "A program went over"):
			return "what for? " + said
		case strings.Contains(said, "Write both."):
			return "## Loft\n\nHigh.\n\n## Loft\n\nHigher."
		}
		return "## Barn\n\nWarm."
	}
	gen := hydraSends(t, a, chatReq{Message: seasons})
	s, r := hydraDone(t, a, gen.sessionID)
	if s.Messages[1].Content != "## Loft\n\nHigh.\n\n## Harbor\n\nWet.\n\n## Barn\n\nWarm." || len(r.Steps) != 3 || r.State != "done" {
		t.Errorf("%q in %+v", s.Messages[1].Content, r.Steps)
	}
	if i := slices.IndexFunc(r.Steps, func(st RunStep) bool { return st.Title == "One" }); r.Steps[i].Says != "mended" || r.Steps[i].Turns != 2 {
		t.Errorf("its row: %+v", r.Steps[i])
	}
}

// Stop is pressed while a program has the pieces gone over once more: what was written whole before that stays in the reply. Every letter lacked
// its number, so all of them were on their way back, and until Jan 1 2027 the person was left with an empty reply.
func TestStopWhilePiecesAreGoneOver(t *testing.T) {
	a, o := switchApp(t)
	cut := `{"title": "Three replies", "keep": "k", "pattern": "## Email 1 (…)", "pieces": [{"title": "Email 1", "things": ["Email 1 (Anna Keller)"], "ask": "Answer 1."}, {"title": "Email 2", "things": ["Email 2 (Carlos Ruiz)"], "ask": "Answer 2."}, {"title": "Email 4", "things": ["Email 4 (Sophie Moreau)"], "ask": "Answer 4."}]}`
	o.next(toolsSay(inPieces), toolsSay(cut))
	letters := map[int]string{1: "## Email 1 (Anna Keller)\n\nHi Anna, you can send it back for free.\n\nMia", 2: "## Email 2 (Carlos Ruiz)\n\nHola Carlos, mañana le enviamos una bolsa nueva.\n\nMia", 4: "## Email 4 (Sophie Moreau)\n\nBonjour Sophie, les 30 jours sont passés, mais vous avez un code.\n\nMia"}
	backs := make(chan bool, 9)
	o.reply = func(said string) toolsReply {
		if strings.HasPrefix(said, "A program went over your piece. ") {
			backs <- true
			r := toolsSay("## Email")
			r.lines, r.wait = append(r.lines[:1:1], r.lines...), 15*time.Second
			return r
		}
		for n, letter := range letters {
			if strings.Contains(said, fmt.Sprintf("Answer %d.", n)) {
				return toolsSay(letter)
			}
		}
		return toolsSay("ok")
	}
	mails := strings.Split(bagMails, "\n")
	gen := hydraSends(t, a, chatReq{Message: "Answer these emails for my shop, and include the order number in each reply.\n\n" + mails[0] + "\n" + mails[1] + "\n" + mails[3]})
	for range 3 {
		select {
		case <-backs:
		case <-time.After(10 * time.Second):
			t.Fatal("no piece went back")
		}
	}
	if err := a.stopRun(gen.sessionID); err != nil {
		t.Fatal(err)
	}
	s, r := hydraDone(t, a, gen.sessionID)
	if want := letters[1] + "\n\n" + letters[2] + "\n\n" + letters[4]; r.State != "stopped" || s.Messages[1].Content != want {
		t.Errorf("%s: the reply is %q", r.State, s.Messages[1].Content)
	}
}

// Mails that a model takes for no pile are answered in pieces, and a program goes over each piece as it does over a pile's answers: one goes back
// for an answer to somebody else, one for an answer in another language. What stays wrong is named under the reply.
func TestPiecesThatAnswerSomebodyAreGoneOver(t *testing.T) {
	a, o := switchApp(t)
	names := []string{"Anna Keller", "Carlos Ruiz", "Ben Lund", "Sophie Moreau", "Tobias Hahn", "Anna Lake", "David Reed", "Amélie Petit", "Ida Berg"}
	piece := func(from, to int, change ...string) string {
		var all []string
		for n := from; n <= to; n++ {
			all = append(all, fmt.Sprintf("## Email %d (%s)\n\n%s\n\nMia", n, names[n-1], bagAnswers[n-1]))
		}
		return strings.NewReplacer(change...).Replace(strings.Join(all, "\n\n"))
	}
	var things []string
	for i, who := range names {
		things = append(things, fmt.Sprintf(`"Email %d (%s)"`, i+1, who))
	}
	cut := fmt.Sprintf(`{"title": "Nine replies", "keep": "k", "pattern": "## Email 1 (…)", "pieces": [{"title": "Emails 1 to 3", "things": [%s], "ask": "Answer 1 to 3."}, {"title": "Emails 4 to 6", "things": [%s], "ask": "Answer 4 to 6."}, {"title": "Emails 7 to 9", "things": [%s], "ask": "Answer 7 to 9."}]}`,
		strings.Join(things[:3], ", "), strings.Join(things[3:6], ", "), strings.Join(things[6:], ", "))
	for _, stubborn := range []bool{false, true} {
		var mu sync.Mutex
		var told []string
		o.next(toolsSay(`{"why": "the rules are read for each", "pile": false}`), toolsSay(inPieces), toolsSay(cut))
		o.answers = func(said string) string {
			first := []string{"Hallo Tobias, das tut uns leid! Für die Bestellung #AB-4172 schicken wir Ihnen gleich eine neue Tasche, und die alte können Sie behalten.", "Hi Tobias, we're sorry about that! For order #AB-4172 we'll send you a new bag today, and you can keep the other one."}
			last := []string{"Bonjour Amélie", "Bonjour Sophie"}
			back := strings.HasPrefix(said, "A program went over your piece. ")
			if back {
				mu.Lock()
				told = append(told, said)
				mu.Unlock()
				if !stubborn {
					first, last = nil, nil
				}
			}
			switch {
			case strings.Contains(said, "Answer 1 to 3."):
				return piece(1, 3)
			case strings.Contains(said, "Answer 4 to 6.") || back && strings.Contains(said, "Email 5: "):
				return piece(4, 6, first...)
			}
			return piece(7, 9, last...)
		}
		gen := hydraSends(t, a, chatReq{Message: bagOrder + "\n" + bagMails})
		s, r := hydraDone(t, a, gen.sessionID)
		if r == nil || r.Kind != "hydra-pieces" || r.State != "done" || len(r.Steps) != 4 {
			t.Fatalf("%+v, %+v", r, s.Messages[1])
		}
		const sophie = "Email 8: it greets “Sophie”, a name from another email; the name in this one is Amélie Petit."
		const english = "Email 5: it is in English, and the email is in German: the request wants it in the email's own language."
		slices.Sort(told)
		if len(told) != 2 || !strings.HasPrefix(told[0], "A program went over your piece. "+strings.TrimSuffix(english, ".")+`. Write it in German, as the email is: "`) || !strings.HasPrefix(told[1], "A program went over your piece. "+sophie+"\n\nSend the whole piece again") {
			t.Errorf("stubborn %v: what went back is %q", stubborn, told)
		}
		rows := map[string]string{}
		for _, st := range r.Steps {
			rows[st.Title] = st.Says
		}
		want, note := map[string]string{"Emails 1 to 3": "", "Emails 4 to 6": "mended", "Emails 7 to 9": "mended"}, ""
		if stubborn {
			want["Emails 4 to 6"], want["Emails 7 to 9"] = strings.TrimSuffix(english, "."), strings.TrimSuffix(sophie, ".")
			note = "2 emails still break a rule: 5 and 8. The first: " + strings.TrimPrefix(english, "Email 5: ")
		}
		for title, says := range want {
			if rows[title] != says {
				t.Errorf("stubborn %v: the row of %s says %q", stubborn, title, rows[title])
			}
		}
		if m := s.Messages[1]; m.Note != note || !stubborn && m.Content != piece(1, 9) || stubborn && r.Says != note {
			t.Errorf("stubborn %v: the note is %q, the block says %q, and the reply is\n%s", stubborn, m.Note, r.Says, m.Content)
		}
	}
	// Somebody whom the chat has spoken of, or the notes, may be the one all of them are for, though one of the mails is from somebody called so.
	for i, earlier := range []chatReq{{Message: "Sophie answers the phone here. Say hello to her."}, {Message: "Say hello to everybody."}} {
		o.answers = nil
		o.next(toolsSay("Hello!"))
		gen := hydraSends(t, a, earlier)
		if i == 1 {
			if _, _, err := a.memory.Add("Sophie answers the phone in their shop.", "you", true); err != nil {
				t.Fatal(err)
			}
		}
		o.next(toolsSay(`{"why": "the rules are read for each", "pile": false}`), toolsSay(inPieces), toolsSay(cut))
		o.answers = func(said string) string {
			switch {
			case strings.Contains(said, "A program went over"):
				t.Errorf("it goes back:\n%s", said)
			case strings.Contains(said, "Answer 1 to 3."):
				return piece(1, 3)
			case strings.Contains(said, "Answer 4 to 6."):
				return piece(4, 6)
			}
			return piece(7, 9, "Bonjour Amélie", "Bonjour Sophie")
		}
		hydraSends(t, a, chatReq{SessionID: gen.sessionID, Message: bagOrder + "\n" + bagMails})
		if s, r := hydraDone(t, a, gen.sessionID); r == nil || r.State != "done" || s.Messages[3].Note != "" {
			t.Errorf("%q: %+v, %q", earlier.Message, r, s.Messages[len(s.Messages)-1].Note)
		}
	}
	asked, _, _ := o.got()
	for _, req := range asked[3:] {
		if said := lastOf(req); strings.Contains(said, "Your piece is number") && !strings.Contains(said, "no words to the person who asked, no word about pieces, nothing that belongs to another one. A letter or an email in it has its own greeting.") {
			t.Errorf("whoever writes a piece is told\n%s", said)
		}
	}
}

// Whoever rewrites something the chat has sees all of it, not its first lines.
func TestHydraRewritesWhatItHasSeenWhole(t *testing.T) {
	a, o := switchApp(t)
	o.next(toolsSay("## May\n\n" + strings.Repeat("Blossom. ", 900) + "\n\n## December\n\nThe last line of all."))
	gen := hydraSends(t, a, chatReq{Message: "Poems, please."})
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	o.answers = func(string) string { return "Funny." }
	hydraSends(t, a, chatReq{SessionID: gen.sessionID, Message: "Make all of them funnier."})
	hydraDone(t, a, gen.sessionID)
	asked, _, _ := o.got()
	if len(asked) != 5 || strings.Contains(lastOf(asked[0]), "The last line of all.") {
		t.Fatalf("%d prompts, and the question how it's done has more than it needs", len(asked))
	}
	for i, req := range asked[1:] {
		if !strings.Contains(lastOf(req), "The last line of all.") {
			t.Errorf("prompt %d doesn't have the end of what's to be changed", i+1)
		}
	}
}

func TestWhoIsTooSmallBesideAnother(t *testing.T) {
	for _, x := range []struct {
		params, top float64
		small       bool
	}{{4, 12, true}, {9, 35, false}, {9, 56, true}, {12, 200, false}, {4, 4, false}, {4, 8, false}, {1, 7, true}, {35, 400, false}} {
		if tooSmallBeside(x.params, x.top) != x.small {
			t.Errorf("%v beside %v", x.params, x.top)
		}
	}
}

// A piece that was cut off isn't done: somebody else writes it, and only when nobody does it all it stands as far as it
// goes, and the reply says so. So it does with one that isn't there at all.
func TestAPieceThatBreaksOff(t *testing.T) {
	a, o := switchApp(t)
	o.next(toolsSay(inPieces), toolsSay(threePieces))
	springs := 0
	o.reply = func(said string) toolsReply {
		cut := func(words string) toolsReply {
			r := toolsSay(words)
			r.lines[len(r.lines)-1] = endLineOf("length", 100, 20)
			return r
		}
		switch {
		case strings.Contains(said, "Write about spring"):
			if springs++; springs == 1 {
				return cut("The buds are")
			}
			return toolsSay("Buds.")
		case strings.Contains(said, "Write about summer"):
			return cut("The heat is so")
		}
		return toolsReply{status: 500, err: "out of memory"}
	}
	gen := hydraSends(t, a, chatReq{Message: seasons})
	s, r := hydraDone(t, a, gen.sessionID)
	m := s.Messages[1]
	if m.Content != "Buds.\n\nThe heat is so" || r.State != "done" || r.phase("join").Began == nil {
		t.Errorf("%q, %s", m.Content, r.State)
	}
	if want := "Not in it: Autumn. No computer got that done. Breaks off in the middle: Summer."; m.Note != want || r.Says != want {
		t.Errorf("it says %q and %q", m.Note, r.Says)
	}
}

// Each piece writes its titles its own way; put together they look alike.
func TestThePiecesTitlesLookAlike(t *testing.T) {
	pieces := func(texts ...string) (all []*hydraPiece) {
		for _, x := range texts {
			all = append(all, &hydraPiece{Things: []string{"Soda bread", "A", "B"}, text: x})
		}
		return all
	}
	code := "```sh\n# not a title\n```"
	got := alikeTitles(pieces("## Rye\n\nDark.\n\n### How\n\nSlowly.", "**Soda bread**\n\nIt has a **very** quick crumb.\n\n**Ingredients**\n\nSoda.\n\n"+code, "# Tart\n\n## With\n\nAlmonds.", "## Loaf\n\nWhite.", "No title."))
	want := []string{"## Rye\n\nDark.\n\n### How\n\nSlowly.", "## Soda bread\n\nIt has a **very** quick crumb.\n\n**Ingredients**\n\nSoda.\n\n" + code, "## Tart\n\n### With\n\nAlmonds.", "## Loaf\n\nWhite.", "No title."}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	for _, same := range [][]string{{"**A**\n\nx", "**B**\n\ny", "# C\n\nz"}, {"# A", "# B"}, {"one", "two"}, {"# A\n\n**b**"}, {"# Both\n\n## A\n\nx", "## B\n\ny"}} {
		if got := alikeTitles(pieces(same...)); !slices.Equal(got, same) {
			t.Errorf("%q became %q", same, got)
		}
	}
}

func TestWhichModelAComputerDoesPiecesWith(t *testing.T) {
	ms := []ModelInfo{{Name: "small:4b", ParamsB: 4}, {Name: "mid:14b", ParamsB: 14}, {Name: "mid:14b-quick", ParamsB: 14, TokS: 90}, {Name: "huge:200b", ParamsB: 200, Fits: "too_big"}, {Name: helperModel, ParamsB: 400},
		{Name: "own:90b", ParamsB: 90, Engine: true}, {Name: "asked:120b", ParamsB: 120, Engine: true, ByNameOnly: true}, {Name: "sick:70b", ParamsB: 70, Fault: "broken"}}
	for i := range ms {
		ms[i].Caps = []string{"completion"}
	}
	for want, name := range map[string]string{"": "mid:14b-quick", "small:4b": "small:4b", "elsewhere:7b": "mid:14b-quick", "huge:200b": "mid:14b-quick"} {
		if m, ok := hydraModel(ms, want, false, func(m ModelInfo) bool { return !m.Engine }); !ok || m.Name != name {
			t.Errorf("asked for %q: %q", want, m.Name)
		}
	}
	if m, _ := hydraModel(ms, "", false, func(ModelInfo) bool { return true }); m.Name != "own:90b" {
		t.Errorf("with engines: %q", m.Name)
	}
	// Two versions of one model: the one that's loaded, however fast they are; with neither or both, the quicker one.
	for _, x := range []struct {
		q4, q8 bool
		want   string
	}{{true, false, "twice:q4"}, {false, true, "twice:q8"}, {false, false, "twice:q8"}, {true, true, "twice:q8"}} {
		two := []ModelInfo{{Name: "twice:q8", ParamsB: 56.4, TokS: 68, Loaded: x.q8}, {Name: "twice:q4", ParamsB: 56.2, TokS: 58, Loaded: x.q4}, {Name: "other:40b", ParamsB: 40, TokS: 99, Loaded: true}}
		for range 2 {
			if m, _ := hydraModel(two, "", false, func(ModelInfo) bool { return true }); m.Name != x.want {
				t.Errorf("loaded %v and %v: %s, want %s", x.q4, x.q8, m.Name, x.want)
			}
			slices.Reverse(two)
		}
		if m, _ := hydraModel(two, "twice:q8", false, func(ModelInfo) bool { return true }); m.Name != "twice:q8" {
			t.Errorf("the other one was picked by its name, and it's %s", m.Name)
		}
	}
}

// On this computer one that somebody has just asked for counts as loaded, though Ollama hasn't been looked at since.
func TestAModelThatsBeingLoadedIsTheOneToTake(t *testing.T) {
	_, a := newLineOllama(t)
	a.perf.Record("big:q8", ChatStats{EvalCount: 700, EvalDuration: 10e9})
	a.perf.Record("big:q4", ChatStats{EvalCount: 600, EvalDuration: 10e9})
	model := func() string { return a.hydraLanes(hydraAsker{})[0].model }
	if m := model(); m != "big:q8" {
		t.Fatalf("with nothing going on it's %s", m)
	}
	ask := a.ollama.queue.begin(context.Background(), nil, "big:q4", nil)
	if m := model(); m != "big:q4" {
		t.Errorf("while the other is being loaded for somebody it's %s", m)
	}
	a.ollama.queue.over(context.Background(), ask, 0)
}

// Who takes part: whoever lends, with an engine as well. Here an engine only when it's up, and nothing beside the one that
// has the chat.
func TestWhoTakesPartInHydra(t *testing.T) {
	model := func(name string, size float64, change func(*ModelInfo)) ModelInfo {
		m := ModelInfo{Name: name, ParamsB: size, Caps: []string{"completion"}}
		if change != nil {
			change(&m)
		}
		return m
	}
	engine := func(m *ModelInfo) { m.Engine = true }
	named := func(m *ModelInfo) { m.Engine, m.ByNameOnly = true, true }
	chat := model("chat:30b", 30, func(m *ModelInfo) { m.Places = 3 })
	devices := func(change func(d []DeviceView)) []DeviceView {
		d := []DeviceView{
			{ID: "me", Name: "Studio", Owner: "Alex", Slots: 4, Models: []ModelInfo{chat, model("big:200b", 200, engine)}},
			{ID: "laptop", Name: "Laptop", Owner: "Alex", Slots: 2, Models: []ModelInfo{model("small:9b", 9, nil), model("own:35b", 35, engine), model("asked:120b", 120, named)}},
			{ID: "sam", Name: "Sam's", Owner: "Sam", Slots: 1, Models: []ModelInfo{model("theirs:20b", 20, engine)}},
			{ID: "old", Name: "Old", Owner: "Alex", Slots: 1, Models: []ModelInfo{model("little:4b", 4, nil)}},
			{ID: "off", Name: "Off", Owner: "Alex", Models: []ModelInfo{chat}},
			{ID: "game", Name: "Plays", Owner: "Alex", GivesWay: true, Models: []ModelInfo{chat}},
			{ID: "cable", Name: "Holds layers", Owner: "Alex", Models: []ModelInfo{chat}, Pairs: []PairView{{Role: "helper", State: "holding"}}},
			{ID: "mine", Name: "Doesn't lend", Owner: "Alex", Models: []ModelInfo{chat}},
		}
		for i := range d {
			d[i].Online, d[i].OllamaOK, d[i].Lending = d[i].ID != "off", d[i].ID != "sam", d[i].ID != "mine"
		}
		if change != nil {
			change(d)
		}
		return d
	}
	local := []ModelInfo{chat, model("mine:70b", 70, func(m *ModelInfo) { m.Places = 2 })} // the second isn't shared
	who := func(d []DeviceView, up string, q hydraAsker) string {
		here := hydraHere{up: up != "" && up != "layers", holds: up == "layers", runs: func(name string) bool { return name == up }, models: local}
		n, order := map[string]int{}, []string{}
		for _, l := range hydraLanesOf(d, Config{DeviceID: "me", DeviceName: "Studio", Owner: "Alex"}, here, q) {
			k := l.name + " " + l.model
			if l.here {
				k = "here " + l.model
			}
			if n[k]++; n[k] == 1 {
				order = append(order, k)
			}
		}
		for i, k := range order {
			order[i] = fmt.Sprintf("%s ×%d", k, n[k])
		}
		return strings.Join(order, ", ")
	}
	at := func(i int, change func(d *DeviceView)) func([]DeviceView) {
		return func(d []DeviceView) { change(&d[i]) }
	}
	const others = "Laptop own:35b ×2, Sam's theirs:20b ×1"
	for _, x := range []struct {
		what, up string
		change   func([]DeviceView)
		q        hydraAsker
		who      string
	}{
		{what: "the chat's model, picked here", q: hydraAsker{want: "chat:30b"}, who: "Studio chat:30b ×3, " + others}, // little:4b would write most of it
		{what: "one picked here that isn't shared", q: hydraAsker{want: "mine:70b"}, who: "here mine:70b ×2, Laptop own:35b ×2, Sam's theirs:20b ×1"},
		{what: "only my devices", q: hydraAsker{want: "chat:30b", private: true}, who: "Studio chat:30b ×3, Laptop own:35b ×2"},
		{what: "this one doesn't lend", q: hydraAsker{want: "chat:30b"}, change: at(0, func(d *DeviceView) { d.Lending = false }), who: "here chat:30b ×3, " + others},
		{what: "a lent engine is up here", up: "big:200b", q: hydraAsker{want: "chat:30b"}, who: "Studio big:200b ×4, Laptop own:35b ×2, Sam's theirs:20b ×1"},
		{what: "an engine that isn't lent is up here", up: "secret:300b", q: hydraAsker{want: "chat:30b"}, who: others},
		{what: "the chat is an engine's, up or not", q: hydraAsker{want: enginePrefix + "big:200b", engine: true}, who: others},
		{what: "and it's up", up: "big:200b", q: hydraAsker{want: enginePrefix + "big:200b", engine: true}, who: others},
		{what: "its person needs this one", q: hydraAsker{want: "chat:30b"}, change: at(0, func(d *DeviceView) { d.GivesWay = true }), who: others},
		{what: "a cable pair's layers fill this one", q: hydraAsker{want: "chat:30b"}, change: at(0, func(d *DeviceView) { d.Pairs = []PairView{{Role: "helper", State: "holding"}} }), who: others},
		{what: "and its host hasn't heard of that yet", up: "layers", q: hydraAsker{want: "chat:30b"}, who: others},
		{what: "one lent by name only, picked on its computer", q: hydraAsker{want: "asked:120b", target: "laptop"}, who: "here mine:70b ×2, Laptop asked:120b ×2, Sam's theirs:20b ×1"},
		{what: "and picked elsewhere", q: hydraAsker{want: "asked:120b"}, who: "here mine:70b ×2, Laptop own:35b ×2, Sam's theirs:20b ×1"},
	} {
		if got := who(devices(x.change), x.up, x.q); got != x.who {
			t.Errorf("%s: %s, want %s", x.what, got, x.who)
		}
	}
	alone := devices(nil)[:1]
	alone[0].GivesWay = true
	if got := who(alone, "", hydraAsker{want: "chat:30b"}); got != "here chat:30b ×3" {
		t.Errorf("its person needs it, and nobody else is there: %s", got)
	}
	if got := who([]DeviceView{{ID: "old", Name: "Old", Online: true, Lending: true, OllamaOK: true, Models: []ModelInfo{model("little:4b", 4, nil)}}}, "x", hydraAsker{}); got != "Old little:4b ×1" {
		t.Errorf("a small one is all there is: %s", got)
	}
}

func TestWhatMayBeMoreThanOneThing(t *testing.T) {
	for say, want := range map[string]bool{"What is the difference between a stock and a bond?": false, "Thanks, that's great!": false, "Make it blue": false,
		"Write 12 poems about cats": true, "A pixel art game with four worlds": true, "all national parks with their size": true, "Escribe quince cuentos cortos para niños sobre animales, cada uno de una página.": true} {
		if got := mayBeMore(say); got != want {
			t.Errorf("%q: %v", say, got)
		}
	}
	for say, want := range map[string]bool{"one for each thing in ~/Papers/prices.csv, please": true, "Read “prices.csv” first": true, `look into C:\Texts\old`: true, "ten texts about Node.js and/or Vue.js": false,
		"what stands on https://acme.example/shop.html": false, "Call /help. 24/7, that is, at Acme.com": false, "e.g. three of them...": false} {
		if namesAFile(say) != want {
			t.Errorf("%q names a file: %v", say, !want)
		}
	}
	for say, want := range map[string]bool{"action": true, " **Action**, a platformer": true, "Board, not action": false, "": false} {
		if beginsWith(say, "action") != want {
			t.Errorf("%q", say)
		}
	}
	if id, _ := readWay(`{"way": "pieces"}\nNo, better: {"way": "one"}`); id != "" {
		t.Errorf("it named two ways, and %q was taken", id)
	}
	for answer, want := range map[string]string{"```json\n{\"way\": \"Table\", \"why\": \"x\"}\n```": "table", `{"way": "game", "why": "It is a ga`: "game", "I'd say pieces": ""} {
		if got, _ := readWay(answer); got != want {
			t.Errorf("%q: %q", answer, got)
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
	if js, _ := os.ReadFile("web/hydra.js"); !strings.Contains(string(js), `HYDRA_ENDS = "`+gameEnds+`"`) {
		t.Error("the page looks for other words than a stopped game has while it's put together")
	}
}
