package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A step that would only wait in a computer's Ollama goes to another one, or waits at the hub until there's a place: then it's
// given at once. The computer still takes other work meanwhile.
func TestAStepThatWouldOnlyWaitIsGivenToSomebodyElse(t *testing.T) {
	one, other := midM, midM
	one.Places = 1
	setup := func(slots int, m ModelInfo) (*Hub, *hubDevice, *hubDevice) {
		h := helperTestHub(t)
		h.st.Devices["studio"] = lender("studio", "Studio", "Ana", m)
		h.st.Devices["studio"].slots = slots
		asker := &hubDevice{ID: "a", Name: "Asker", Owner: "Ana", online: true, lastSeen: time.Now()}
		h.st.Devices["a"] = asker
		return h, h.st.Devices["studio"], asker
	}
	waits := func(h *Hub, id string) *waiter {
		w := &waiter{deviceID: id, ch: make(chan *hubStep, 1)}
		h.waiters[id] = w
		return w
	}
	const hi = `{"model":"mid:8b","messages":[{"role":"user","content":"hi"}]}`
	end := func(h *Hub, d *hubDevice, st *hubStep, how, body string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/v1/steps/"+st.ID+"/"+how, strings.NewReader(body))
		r.SetPathValue("id", st.ID)
		w := httptest.NewRecorder()
		map[string]func(http.ResponseWriter, *http.Request, *hubDevice){"complete": h.handleComplete, "fail": h.handleFail}[how](w, r, d)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", how, w.Code, w.Body)
		}
	}

	h, studio, asker := setup(4, one)
	waits(h, "studio")
	first, _ := submitStep(t, h, asker, hi)
	if first.Status != "assigned" || first.Assigned != "studio" {
		t.Fatalf("the first: %+v", first)
	}
	w := waits(h, "studio") // it takes four at once, so it asks for more
	second, _ := submitStep(t, h, asker, hi)
	if second.Status != "queued" {
		t.Fatalf("the second is %s at %q, where it would only wait", second.Status, second.Assigned)
	}
	// Asked for work the other way round it isn't given either.
	rr := httptest.NewRecorder()
	h.handleWork(rr, httptest.NewRequest("GET", "/v1/work?wait=0", nil), studio)
	if rr.Code != 204 || second.Status != "queued" {
		t.Errorf("asked for work: %d %s", rr.Code, rr.Body)
	}
	// It waits as long as it takes, as it did in that computer's Ollama.
	second.Created = time.Now().Add(-2 * queueTimeout)
	h.mu.Lock()
	waiting := h.waitsForPlaceLocked(second)
	h.mu.Unlock()
	if !waiting {
		t.Error("it's given up after a while, though it's only waiting for a place")
	}
	end(h, studio, first, "complete", `{}`)
	if second.Status != "assigned" || second.Assigned != "studio" || len(w.ch) != 1 {
		t.Errorf("with the place free it's %s", second.Status)
	}
	// The same when the one before it fails.
	waits(h, "studio")
	third, _ := submitStep(t, h, asker, hi)
	end(h, studio, second, "fail", `{"error":"no","retryable":false}`)
	if third.Status != "assigned" {
		t.Errorf("after one that failed it's %s", third.Status)
	}

	// Another computer takes it, also one from before, which doesn't say how many it gives.
	h, _, asker = setup(4, one)
	h.st.Devices["mini"] = lender("mini", "Mini", "Ana", other)
	waits(h, "studio")
	first, _ = submitStep(t, h, asker, hi)
	at := map[string]string{"studio": "mini", "mini": "studio"}[first.Assigned]
	if at != "mini" {
		h.st.Devices["mini"].slots = 1
	}
	waits(h, "studio")
	waits(h, "mini")
	if second, _ = submitStep(t, h, asker, hi); second.Assigned != "mini" {
		t.Errorf("with another computer free it's %s at %q", second.Status, second.Assigned)
	}

	// As many as it says, and one that doesn't say gets as many as it takes steps.
	two := midM
	two.Places = 2
	for name, c := range map[string]struct {
		m    ModelInfo
		want int
	}{"two places": {two, 2}, "an older one": {other, 4}, "more places than steps": {func() ModelInfo { m := midM; m.Places = 8; return m }(), 4}} {
		h, _, asker := setup(4, c.m)
		given := 0
		for range 6 {
			waits(h, "studio")
			if st, _ := submitStep(t, h, asker, hi); st.Status == "assigned" {
				given++
			}
		}
		if given != c.want {
			t.Errorf("%s: given %d at once, want %d", name, given, c.want)
		}
	}
}

// What waits for a place isn't given up after a while, as what waits for a computer is: it has always waited in that computer's
// Ollama, for as long as it took. And nobody is waited for who has no place.
func TestAStepWaitsForAPlaceAsLongAsItTakes(t *testing.T) {
	m := midM
	m.Places = 1
	setup := func(slots int) (*Hub, *hubStep) {
		h := helperTestHub(t)
		d := lender("studio", "Studio", "Ana", m)
		d.slots = slots
		h.st.Devices["studio"] = d
		h.steps["first"] = &hubStep{ID: "first", Status: "running", Assigned: "studio", RunModel: m.Name, LastProgress: time.Now().Add(time.Hour), subs: map[chan hubEvent]struct{}{}}
		st := &hubStep{ID: "second", Status: "queued", Model: m.Name, RequesterID: "a", RequesterOwner: "Ana", Created: time.Now().Add(-2 * queueTimeout), Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
		h.steps["second"], h.queue = st, []*hubStep{st}
		return h, st
	}
	for slots, want := range map[int]string{4: "queued", 1: "failed"} { // with one step at a time it waits for the computer
		h, st := setup(slots)
		h.stop = make(chan struct{})
		over := make(chan struct{})
		go func() { defer close(over); h.monitor() }()
		time.Sleep(monitorEvery + 500*time.Millisecond)
		close(h.stop)
		<-over
		if st.Status != want {
			t.Errorf("%d steps at once: %s, want %s", slots, st.Status, want)
		}
	}
	h, st := setup(4)
	h.st.Devices["mini"] = lender("mini", "Mini", "Ana", bigM)
	h.mu.Lock()
	defer h.mu.Unlock()
	st.PreferModel, st.Prefer, st.Created = m.Name, "worker", time.Now()
	if h.helperFreeLocked(st, h.st.Devices["mini"]) || h.workerAboutToAskLocked(st, h.st.Devices["mini"], -1e9) {
		t.Error("a computer that has no place is taken for free")
	}
	st.stillAt, st.Assigned, st.Model = time.Now().Add(-2*yoursMovesOn), "mini", ""
	if h.movesOnLocked(st, time.Now()) {
		t.Error("what stands still elsewhere is moved to a computer that has no place")
	}
	delete(h.steps, "first")
	if !h.helperFreeLocked(st, h.st.Devices["mini"]) || !h.movesOnLocked(st, time.Now()) {
		t.Error("nor with its place free")
	}
}

// A computer has one place till somebody sets more. A message that waits outside of its Ollama, while a long reply of its own person's
// goes on, has that place, and whatever was sent there next was given up after 20 minutes. A message isn't, neither then nor as soon as
// the first one has its turn and is written: only from there on does its own time count.
func TestNothingIsGivenUpBehindAMessageThatWaits(t *testing.T) {
	o, studio := newLineOllama(t)
	h, laptop := lineNet(t, studio, "")
	studio.updateConfig(func(c *Config) { c.MaxSlots = 1 })
	is := func(what func() bool) func() bool {
		return func() bool { h.mu.Lock(); defer h.mu.Unlock(); return what() }
	}
	hereUntil(t, "it takes one step at a time", func() bool {
		signal1(studio.node.beatNow)
		return is(func() bool { return h.st.Devices["studio"].slots == 1 })()
	})
	sends := func(model, words string) (*generation, *hubStep) {
		gen, err := laptop.gens.Start(chatReq{Message: words, Model: model, Target: "studio", NoNotes: true, NoWeb: true})
		if err != nil {
			t.Fatal(err)
		}
		var st *hubStep
		waitWithin(t, "the hub has it", 5*time.Second, is(func() bool {
			for _, x := range h.steps {
				if strings.HasPrefix(x.Messages[len(x.Messages)-1].Content, words) {
					st = x
				}
			}
			return st != nil
		}))
		return gen, st
	}
	story, mine := o.hold("Tell me a story."), o.hold("What about mine?")
	o.chats(t, studio, "big:q4", "Tell me a story.") // its own person's, a long one
	o.written(t, "Tell me a story.")
	_, first := sends("big:q8", "What about mine?")
	waitWithin(t, "it waits outside", 5*time.Second, is(func() bool { return !first.stillAt.IsZero() }))
	gen, second := sends("big:q4", "And this one?")
	h.mu.Lock()
	second.Created = time.Now().Add(-queueTimeout - time.Minute)
	h.mu.Unlock()
	// looks waits for the hub's next look at them: that one is still there then, and another one of its age isn't.
	looks := func(when string, person bool, what string) {
		t.Helper()
		h.mu.Lock()
		x := &hubStep{ID: what, Status: "queued", Model: "big:q4", Target: "studio", Person: person, RequesterID: "laptop", RequesterOwner: "Alex", Created: second.Created, Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
		h.steps[what], h.queue = x, append(h.queue, x)
		h.mu.Unlock()
		waitWithin(t, when+" "+what+" is given up", 10*time.Second, is(func() bool { return x.Err == "Waited too long for a free device." }))
		h.mu.Lock()
		defer h.mu.Unlock()
		if second.Status != "queued" {
			t.Errorf("%s it's %s: %s", when, second.Status, second.Err)
		}
	}
	looks("21 minutes after it was sent", false, "a question that nobody sits in front of")
	story()
	o.written(t, "What about mine?")
	waitWithin(t, "the hub hears that it goes on", 5*time.Second, is(func() bool { return first.stillAt.IsZero() }))
	looks("while the first one is written", true, "a message that waited for this computer at work")
	mine()
	if _, m := whenKept(t, laptop, gen); m.Content != "So be it." {
		t.Errorf("then: %q, %q", m.Content, m.Error)
	}
}

// Nor is a message that goes to a Head given up behind it ("draw me a fox"), nor a script's step, which the run would have lost. One
// that says neither that somebody waits for it nor that it's a run's has its 20 minutes.
func TestAHeadsMessageAndAScriptsStepArentGivenUpEither(t *testing.T) {
	h, _ := testHubWithPlugins(t, shadowPlugin) // its computer takes one step at a time
	h.stop = make(chan struct{})
	later, over := time.Now().Add(time.Hour), make(chan struct{})
	h.st.Devices["w"].lastSeen, h.st.Devices["w"].models, h.tokens["tok-a"] = later, []ModelInfo{midM}, "a"
	h.steps["first"] = &hubStep{ID: "first", Status: "running", Assigned: "w", RunModel: "big:q8", Person: true, LastProgress: later, stillAt: time.Now(), subs: map[chan hubEvent]struct{}{}}
	srv := httptest.NewServer(h.routes())
	go func() { defer close(over); h.monitor() }()
	t.Cleanup(func() { close(h.stop); <-over; srv.CloseClientConnections(); srv.Close() })
	laptop := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(func() { laptop.quitOnce.Do(func() { close(laptop.quit) }) })
	laptop.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceID, c.DeviceName, c.Owner = srv.URL, "tok-a", "a", "Laptop", "Sam"
	})
	ctx, stop := context.WithCancel(context.Background())
	came := make(chan genEvent, 1)
	go func() {
		gen := &generation{id: "g", status: "running", subs: map[chan genEvent]struct{}{}}
		came <- laptop.runPluginChat(ctx, gen, chatReq{}, "Give it a soft studio shadow", nil, nil, &pluginChoice{PluginCandidate: PluginCandidate{ID: shadowPlugin.ID, Name: shadowPlugin.Name}})
	}()
	var message, script, asked *hubStep
	waitWithin(t, "the hub has it", 10*time.Second, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, st := range h.steps {
			if st.Kind == "run_plugin" {
				message = st
			}
		}
		if message == nil {
			return false
		}
		message.Created = time.Now().Add(-queueTimeout - time.Minute)
		script = &hubStep{ID: "script", Model: midM.Name, Target: "w", Led: true}
		asked = &hubStep{ID: "asked", Kind: "run_plugin", Plugin: message.Plugin, Input: message.Input}
		for _, st := range []*hubStep{script, asked} {
			st.Status, st.RequesterID, st.RequesterOwner, st.Created = "queued", "a", "Sam", message.Created
			st.Exclude, st.subs = map[string]bool{}, map[chan hubEvent]struct{}{}
			h.steps[st.ID], h.queue = st, append(h.queue, st)
		}
		return true
	})
	waitWithin(t, "what a reply asked for is given up", 10*time.Second, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		if asked.Err != "Waited too long for a free device." {
			return false
		}
		for what, st := range map[string]*hubStep{"the message": message, "the script's step": script} { // (they were looked at in the same round)
			if st.Status != "queued" {
				t.Errorf("21 minutes after it was sent %s is %s: %s", what, st.Status, st.Err)
			}
		}
		return true
	})
	stop()
	<-came
}

// A message waits at a computer for as long as it takes. When it comes back from there after 25 minutes, since that computer has gone,
// say, it has its time in the hub's line anew. It was given up two seconds later, unless somebody else was free in that very moment.
func TestAMessageThatComesBackIsntGivenUpAtOnce(t *testing.T) {
	h := helperTestHub(t)
	h.stop = make(chan struct{})
	later, long, over := time.Now().Add(time.Hour), time.Now().Add(-queueTimeout-5*time.Minute), make(chan struct{})
	for _, name := range []string{"Studio", "Attic"} {
		d := lender(strings.ToLower(name), name, "Alex", midM)
		d.lastSeen, h.st.Devices[d.ID] = later, d
	}
	step := func(id, status, at string) *hubStep {
		st := &hubStep{ID: id, Status: status, Assigned: at, RunModel: midM.Name, Person: true, RequesterID: "a", RequesterOwner: "Alex", Attempts: 1, Created: long, LastProgress: later, Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
		h.steps[id] = st
		return st
	}
	step("theirs", "running", "attic") // Attic is at work, and does one thing at a time
	message, never := step("message", "running", "studio"), step("never", "queued", "")
	h.queue = append(h.queue, never)
	r := httptest.NewRequest("POST", "/v1/steps/message/fail", strings.NewReader(`{"error":"Studio disconnected","retryable":true}`))
	r.SetPathValue("id", "message")
	h.handleFail(httptest.NewRecorder(), r, h.st.Devices["studio"])
	go func() { defer close(over); h.monitor() }()
	t.Cleanup(func() { close(h.stop); <-over })
	waitWithin(t, "one that nobody ever took is given up", 10*time.Second, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		if never.Err != "Waited too long for a free device." {
			return false
		}
		if message.Status != "queued" { // (it was looked at in the same round)
			t.Errorf("as soon as it's back it's %s: %s", message.Status, message.Err)
		}
		return true
	})
}

// A picture is still made on a computer whose Ollama has no place left, and what else is at work there takes no model's place.
func TestAHeadStillRunsBesideAFullOllama(t *testing.T) {
	h, asker := testHubWithPlugins(t, shadowPlugin)
	w := h.st.Devices["w"]
	m, other := midM, midM
	m.Places, other.Places, other.Name = 1, 1, "other:8b"
	w.slots, w.models = 4, []ModelInfo{m, other}
	given := func(what, body string) {
		t.Helper()
		h.waiters["w"] = &waiter{deviceID: "w", ch: make(chan *hubStep, 1)}
		if st, rr := submitStep(t, h, asker, body); st == nil || st.Status != "assigned" {
			t.Errorf("%s: %+v %s", what, st, rr.Body)
		}
	}
	given("a chat", `{"model":"mid:8b","messages":[{"role":"user","content":"hi"}]}`)
	given("a picture beside it", `{"kind":"run_plugin","plugin":"perspective-shadow","input":{}}`)
	given("another model beside both", `{"model":"other:8b","messages":[{"role":"user","content":"hi"}]}`)
}

// A pile is cut for as many answers as its computers really give at once.
func TestHowManyAnswersAComputerGivesAtOnce(t *testing.T) {
	m := func(name string, places int) ModelInfo {
		return ModelInfo{Name: name, Places: places, ParamsB: 8, Caps: []string{"completion"}}
	}
	for _, c := range []struct {
		slots  int
		models []ModelInfo
		want   int
	}{
		{4, []ModelInfo{m("a:8b", 1)}, 1},
		{4, []ModelInfo{m("a:8b", 1), m("b:8b", 3)}, 3},
		{2, []ModelInfo{m("a:8b", 4)}, 2},
		{4, []ModelInfo{m("a:8b", 1), m("engine", 0)}, 4},
		{4, []ModelInfo{m("hydra:1.0", 1)}, 4}, // the helper isn't for that
		{0, nil, 1},
	} {
		if got := (DeviceView{Slots: c.slots, Models: c.models}).atOnce(); got != c.want {
			t.Errorf("%d steps, %+v: %d, want %d", c.slots, c.models, got, c.want)
		}
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token = "127.0.0.1:1", "tok" })
	a.node.snap = &NetSnapshot{Devices: []DeviceView{{Lending: true, OllamaOK: true, Slots: 4, Models: []ModelInfo{m("a:8b", 1)}}, {Lending: true, OllamaOK: true, Slots: 3, Models: []ModelInfo{m("b:8b", 4)}}}}
	if got := a.places(false); got != 4 {
		t.Errorf("a pile is cut for %d, want 4", got)
	}
}

// Studio's own person has a long reply, and a message for another model waits there. A run's steps that only let it go first keep the
// other places for as long as that takes, so a message for the model that's loaded doesn't get there. 1.6.2 answered it at once.
func TestStepsThatStandBackKeepNoMessageOut(t *testing.T) {
	most := queueMost
	t.Cleanup(func() { queueMost = most })
	o, studio := newLineOllama(t)
	queueMost = 15 * queueLook
	_, laptop := lineNet(t, studio, "") // Studio takes four at once
	ends := o.hold("Tell me a story.")
	o.chats(t, studio, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	send := func(words, model string, step *runStepReq) *generation {
		gen, err := laptop.gens.Start(chatReq{Message: words, Model: model, Target: "studio", NoNotes: true, NoWeb: true, Step: step})
		if err != nil {
			t.Fatal(err)
		}
		return gen
	}
	first := send("What about mine?", "big:q8", nil)
	waitWithin(t, "the first message says that it waits", 5*time.Second, func() bool {
		first.mu.Lock()
		defer first.mu.Unlock()
		return first.statusMsg == "Waits: a reply on Studio comes first"
	})
	run, err := laptop.newRun(runReq{Title: "A night's run", Phases: []RunPhase{{ID: "pieces", Name: "Pieces"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, words := range []string{"Step 1.", "Step 2.", "Step 3."} {
		send(words, "big:q4", &runStepReq{Run: run.ID, Phase: "pieces", Title: words})
	}
	time.Sleep(20 * queueLook) // they have the places they can have
	second := send("And this one?", "big:q4", nil)
	for at := time.Now(); time.Since(at) < 4*queueMost && o.got("And this one?") == ""; {
		time.Sleep(queueLook)
	}
	if o.got("And this one?") == "" {
		t.Error("a message for the model that's loaded, and that the story keeps loaded anyway, doesn't get there")
	}
	ends()
	waitSaved(t, laptop, second)
	waitSaved(t, laptop, first)
	waitFor(t, "the run's steps", func() bool { return len(laptop.gens.ofRun(run.ID)) == 0 })
}

// A script's step that goes to a Head ("paint me a fox") is given up after 20 minutes while a message has its computer's only place and
// waits there: unlike one for a model it doesn't say that it's a run's.
func TestAScriptsPictureIsntGivenUpBehindAMessage(t *testing.T) {
	h, _ := testHubWithPlugins(t, shadowPlugin) // its computer takes one step at a time
	h.stop = make(chan struct{})
	later, over := time.Now().Add(time.Hour), make(chan struct{})
	h.st.Devices["w"].lastSeen, h.tokens["tok-a"] = later, "a"
	h.steps["first"] = &hubStep{ID: "first", Status: "running", Assigned: "w", RunModel: "big:q8", Person: true, LastProgress: later, stillAt: time.Now(), subs: map[chan hubEvent]struct{}{}}
	srv := httptest.NewServer(h.routes())
	go func() { defer close(over); h.monitor() }()
	t.Cleanup(func() { close(h.stop); <-over; srv.CloseClientConnections(); srv.Close() })
	laptop := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(func() { laptop.quitOnce.Do(func() { close(laptop.quit) }) })
	laptop.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceID, c.DeviceName, c.Owner = srv.URL, "tok-a", "a", "Laptop", "Sam"
	})
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	came := make(chan genEvent, 1)
	go func() {
		gen := &generation{id: "g", status: "running", run: "r", led: true, subs: map[chan genEvent]struct{}{}} // a run's step
		came <- laptop.runPluginChat(ctx, gen, chatReq{}, "Give it a soft studio shadow", nil, nil, &pluginChoice{PluginCandidate: PluginCandidate{ID: shadowPlugin.ID, Name: shadowPlugin.Name}})
	}()
	waitWithin(t, "the hub has it", 10*time.Second, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, st := range h.steps {
			if st.Kind == "run_plugin" {
				st.Created = time.Now().Add(-queueTimeout - time.Minute)
				return true
			}
		}
		return false
	})
	select {
	case ev := <-came:
		t.Errorf("21 minutes after it was sent the run has lost it: %s, %q", ev.Type, ev.Error)
	case <-time.After(3 * monitorEvery):
	}
}
