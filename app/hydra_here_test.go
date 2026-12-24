package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// hereOllama stands in for one computer's Ollama in a network of two: its models, and what each was asked to be.
type hereOllama struct {
	mu    sync.Mutex
	srv   *httptest.Server
	asked []string // "plan big:40b", "work big:40b low", "combine mid:14b"
	slow  chan struct{}
	fails bool // a piece ends in an error, a word in
}

func newHereOllama(t *testing.T, models string) *hereOllama {
	o := &hereOllama{}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.21"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[` + models + `]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion","thinking"],"model_info":{"qwen3.context_length":131072}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Model    string        `json:"model"`
				Messages []ChatMessage `json:"messages"`
				Think    any           `json:"think"`
			}
			json.Unmarshal(body, &req)
			what, reply := "work", "A piece."
			switch system := req.Messages[0].Content; {
			case strings.HasPrefix(system, "You are Hydra, the planner"):
				what, reply = "plan", `{"title":"Mails","kind":"writing","summary":"Answers.","steps":[`+
					`{"id":"s1","title":"One","kind":"writing","instructions":"Answer mail one."},{"id":"s2","title":"Two","kind":"writing","instructions":"Answer mail two."}]}`
			case strings.HasPrefix(system, "You are Hydra's final editor"):
				what, reply = "combine", "All of it."
			}
			o.mu.Lock()
			o.asked = append(o.asked, strings.TrimSpace(what+" "+req.Model+" "+strings.TrimPrefix(fmt.Sprint(req.Think), "<nil>")))
			slow, fails := o.slow, o.fails
			o.mu.Unlock()
			if what == "work" && (slow != nil || fails) { // it begins, and then it takes its time, or breaks off
				b, _ := json.Marshal(map[string]any{"model": req.Model, "message": map[string]string{"role": "assistant", "content": "A "}})
				w.Write(append(b, '\n'))
				w.(http.Flusher).Flush()
				reply = strings.TrimPrefix(reply, "A ")
				if fails {
					w.Write([]byte(`{"error":"the model runner stopped"}` + "\n"))
					return
				}
				select {
				case <-slow:
				case <-r.Context().Done(): // called off
				case <-time.After(20 * time.Second):
				}
			}
			b, _ := json.Marshal(map[string]any{"model": req.Model, "message": map[string]string{"role": "assistant", "content": reply},
				"done": true, "done_reason": "stop", "eval_count": 9, "eval_duration": 1e8, "prompt_eval_count": 50})
			w.Write(append(b, '\n'))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *hereOllama) was() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.asked)
}

func hereModel(name, size string, gb int) string {
	return fmt.Sprintf(`{"name":%q,"model":%q,"size":%d,"digest":%q,"details":{"parameter_size":%q}}`, name, name, int64(gb)*1e9, name, size)
}

// hereNet is a network of two: Studio, whose big:40b is over what it lends, and Worker with a mid:14b. Both lend.
func hereNet(t *testing.T) (h *Hub, studio *App, own, others *hereOllama) {
	t.Helper()
	h = helperTestHub(t)
	hub := httptest.NewServer(h.routes())
	t.Cleanup(func() { hub.CloseClientConnections(); hub.Close() }) // a computer may be asking it for work
	own = newHereOllama(t, hereModel("big:40b", "40B", 40)+","+hereModel("small:8b", "8B", 5))
	others = newHereOllama(t, hereModel("mid:14b", "14B", 9))
	computer := func(id, name string, o *hereOllama, gb float64) *App {
		a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
		t.Cleanup(a.engines.StopAll)
		a.sysMu.Lock()
		a.sys = SysInfo{OS: "macOS", Arch: "arm64", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28}
		a.sysMu.Unlock()
		a.updateConfig(func(c *Config) {
			c.HubAddress, c.Token, c.DeviceID, c.DeviceName, c.Owner, c.MaxModelGB, c.AutoHelp = hub.URL, "tok-"+id, id, name, "Sam", gb, false
		})
		a.ollama.check()
		h.mu.Lock()
		h.st.Devices[id] = &hubDevice{ID: id, Name: name, Owner: "Sam", Token: "tok-" + id, lastSeen: time.Now()}
		h.tokens["tok-"+id] = id
		h.mu.Unlock()
		go a.node.membershipLoop()
		t.Cleanup(func() { a.quitOnce.Do(func() { close(a.quit) }) })
		if err := a.node.Connect(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.node.Disconnect("now") }) // or its last question to the hub keeps that open for half a minute
		return a
	}
	studio = computer("s", "Studio", own, 20)
	computer("w", "Worker", others, 0)
	hereUntil(t, "both lend, and Studio knows", func() bool { return len(studio.node.othersModels()) == 1 && hereLends(h, "s") })
	return h, studio, own, others
}

func hereLends(h *Hub, id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	d := h.st.Devices[id]
	return d != nil && d.lending && len(d.models) > 0
}

func hereUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("never: %s", what)
		}
	}
}

// hereTask runs a long task about a text of its own on a and gives its record.
func hereTask(t *testing.T, a *App) TaskRecord {
	t.Helper()
	s := a.sessions.New()
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	run, err := a.tasks.Start(taskReq{SessionID: s.ID, Goal: "Answer these mails." + strings.Repeat(" The rules are the rules.", 60)})
	if err != nil {
		t.Fatal(err)
	}
	var rec TaskRecord
	hereUntil(t, "the task is over", func() bool {
		run.mu.Lock()
		defer run.mu.Unlock()
		rec = run.snapshot()
		return run.finished
	})
	if rec.Phase != "done" {
		t.Fatalf("the task ended as %q: %s", rec.Phase, rec.Error)
	}
	return rec
}

// The computer that asks for a long task does its share of it on its best model, also when that one is too big to
// lend: a piece while the other computer does the other, and the combine, which asks for the biggest model. The plan
// goes by the network, to the helper model where there's one.
func TestALongTasksOwnComputerDoesItsShare(t *testing.T) {
	_, studio, own, others := hereNet(t)
	free := make(chan struct{}) // so that neither has both pieces: each waits until the other is asked too
	own.slow, others.slow = free, free
	go func() {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if slices.ContainsFunc(own.was(), func(s string) bool { return strings.HasPrefix(s, "work") }) &&
				slices.ContainsFunc(others.was(), func(s string) bool { return strings.HasPrefix(s, "work") }) {
				break
			}
		}
		close(free)
	}()
	rec := hereTask(t, studio)
	if got := own.was(); !slices.Equal(got, []string{"work big:40b low", "combine big:40b low"}) {
		t.Errorf("this computer's Ollama was asked %q", got)
	}
	if got := others.was(); !slices.Equal(got, []string{"plan mid:14b", "work mid:14b low"}) {
		t.Errorf("the other computer's was asked %q", got)
	}
	on := []string{rec.Steps[0].Device, rec.Steps[1].Device}
	slices.Sort(on)
	if !slices.Equal(on, []string{"Studio", "Worker"}) || rec.SynthModel != "big:40b" {
		t.Errorf("the steps ran on %q, and %q put them together", on, rec.SynthModel)
	}
	if studio.node.own {
		t.Error("it still counts as at work on its own task")
	}
}

// Somebody who turns to this computer has it: the piece it was at is given up at once, and the network does it.
func TestAPieceIsGivenUpForWhoeverIsHere(t *testing.T) {
	look := ownLook
	ownLook = 20 * time.Millisecond
	t.Cleanup(func() { ownLook = look })
	_, studio, own, others := hereNet(t)
	own.slow = make(chan struct{}) // its piece takes for ever
	go func() {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && len(own.was()) == 0; time.Sleep(10 * time.Millisecond) {
		}
		studio.gens.mu.Lock()
		studio.gens.gens["g"] = &generation{id: "g", sessionID: "c", status: "running"}
		studio.gens.mu.Unlock()
	}()
	began := time.Now()
	rec := hereTask(t, studio)
	if took := time.Since(began); took > 15*time.Second {
		t.Errorf("it took %s", took)
	}
	if got := own.was(); !slices.Equal(got, []string{"work big:40b low"}) {
		t.Errorf("this computer's Ollama was asked %q", got)
	}
	if got := others.was(); !slices.Equal(got, []string{"plan mid:14b", "work mid:14b low", "work mid:14b low", "combine mid:14b"}) {
		t.Errorf("the other computer's was asked %q", got)
	}
	for _, s := range rec.Steps {
		if s.Status != "done" || s.Device != "Worker" || s.Output != "A piece." {
			t.Errorf("step %s is %s, by %s: %q", s.ID, s.Status, s.Device, s.Output)
		}
	}
}

// A piece that comes to nothing here is the network's, like one that fails on any other computer.
func TestAPieceThatFailsHereGoesToTheNetwork(t *testing.T) {
	_, studio, own, others := hereNet(t)
	own.fails = true
	rec := hereTask(t, studio)
	if got := others.was(); !slices.Equal(got, []string{"plan mid:14b", "work mid:14b low", "work mid:14b low", "combine mid:14b"}) {
		t.Errorf("the other computer's was asked %q", got)
	}
	big := 0
	for _, w := range own.was() {
		if strings.Contains(w, "big:40b") {
			big++
		}
	}
	if big != 1 { // and not once more for a while: such a piece may take minutes to fail
		t.Errorf("this computer's Ollama was asked %q", own.was())
	}
	studio.node.mu.Lock()
	studio.node.ownFail = time.Now().Add(-ownRest)
	studio.node.mu.Unlock()
	if !studio.node.beginOwn() {
		t.Error("ten minutes later it still takes none")
	}
	studio.node.endOwn()
	for _, s := range rec.Steps {
		if s.Status != "done" || s.Device != "Worker" || s.Output != "A piece." {
			t.Errorf("step %s is %s, by %s: %q", s.ID, s.Status, s.Device, s.Output)
		}
	}
}

// One that isn't lending stays out of it, as it always did.
func TestAComputerThatIsntLendingStaysOutOfItsLongTask(t *testing.T) {
	h, studio, own, others := hereNet(t)
	studio.node.Disconnect("now")
	hereUntil(t, "Studio stopped lending", func() bool { return !hereLends(h, "s") })
	hereTask(t, studio)
	if got := own.was(); len(got) > 0 {
		t.Errorf("its Ollama was asked %q", got)
	}
	if got := others.was(); len(got) != 4 {
		t.Errorf("the other computer's was asked %q", got)
	}
}

// While a piece of its own runs here, it takes no step from the hub, whose model would load beside; after it, it does.
func TestAComputerAtItsOwnPieceTakesNoStep(t *testing.T) {
	h, studio, own, _ := hereNet(t)
	if !studio.node.beginOwn() {
		t.Fatal("it couldn't begin")
	}
	if studio.node.beginOwn() {
		t.Fatal("it began a second piece beside the first")
	}
	done := make(chan genEvent, 1)
	go func() {
		done <- studio.runPrompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, Model: "small:8b", Target: "s"}, func(genEvent) {}, nil)
	}()
	hereUntil(t, "the hub has the step", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.steps) > 0
	})
	time.Sleep(500 * time.Millisecond)
	if got := own.was(); len(got) > 0 {
		t.Fatalf("it took a step meanwhile: %q", got)
	}
	studio.node.endOwn()
	select {
	case ev := <-done:
		if ev.Type != "done" {
			t.Errorf("the step ended as %q: %s", ev.Type, ev.Error)
		}
	case <-time.After(20 * time.Second):
		t.Error("it never took the step after its own piece")
	}
}

// Only a model the network doesn't get is this computer's own: over the lending limit, or not shared. What it lends
// goes by the hub, which knows what every computer does.
func TestWhichModelIsThisComputersOwn(t *testing.T) {
	_, studio, _, _ := hereNet(t)
	own := func(need int) string {
		m, _ := studio.ownModel(need, nil)
		return m.Name
	}
	if got := own(16384); got != "big:40b" {
		t.Errorf("over the limit: %q", got)
	}
	if got := own(1 << 20); got != "" {
		t.Errorf("a text no window here holds: %q", got)
	}
	studio.updateConfig(func(c *Config) { c.MaxModelGB = 0 })
	if got := own(16384); got != "" {
		t.Errorf("everything is lent: %q", got)
	}
	studio.updateConfig(func(c *Config) { c.Unshared = []string{"small:8b"} })
	if got := own(16384); got != "small:8b" {
		t.Errorf("one is kept back: %q", got)
	}
}

// What goes to this computer's own model, and what doesn't.
func TestWhenThisComputersOwnModelIsWorthIt(t *testing.T) {
	m := func(b, toks float64, ctx int) ModelInfo {
		return ModelInfo{Name: fmt.Sprintf("m:%vb", b), ParamsB: b, TokS: toks, CtxMax: ctx, Caps: []string{"completion"}, Fits: "comfortable"}
	}
	byName := m(125, 9, 65536)
	byName.Engine, byName.ByNameOnly = true, true
	for _, c := range []struct {
		what   string
		own    ModelInfo
		others []ModelInfo
		prefer string
		want   bool
	}{
		{"the biggest is here", m(57, 68, 65536), []ModelInfo{m(35, 23, 65536), m(9, 54, 65536)}, "largest", true},
		{"a bigger one is lent", m(30, 68, 65536), []ModelInfo{m(35, 23, 65536)}, "largest", false},
		{"the bigger one has no room for it", m(30, 68, 65536), []ModelInfo{m(35, 23, 8192)}, "largest", true},
		{"the bigger one is used only by name", m(57, 68, 65536), []ModelInfo{byName}, "largest", true},
		{"a piece, and it's the quickest", m(57, 68, 65536), []ModelInfo{m(35, 23, 65536)}, "worker", true},
		{"a piece, and it's about as quick", m(35, 20, 65536), []ModelInfo{m(35, 23, 65536)}, "worker", true},
		{"a piece, and it would keep the rest waiting", m(35, 8, 65536), []ModelInfo{m(35, 23, 65536)}, "worker", false},
		{"nobody else lends a chat model", m(35, 8, 65536), nil, "worker", true},
	} {
		if got := ownIsWorthIt(c.own, c.others, c.prefer, 16384); got != c.want {
			t.Errorf("%s: %v", c.what, got)
		}
	}
}

// It keeps out of the way of whoever is at this computer: not while a reply is being written, nor while an engine that
// somebody here has just used holds the memory its model needs.
func TestALongTaskKeepsOutOfTheWayHere(t *testing.T) {
	a, _ := engineApp(t, nil)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", Arch: "arm64", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28}
	a.sysMu.Unlock()
	free := freeMemoryNow
	t.Cleanup(func() { freeMemoryNow = free })
	room := func(gb int64) { freeMemoryNow = func() (int64, bool) { return gb << 30, true } }
	room(20)
	m := ModelInfo{Name: "big:40b", SizeBytes: 40e9}
	if a.usedHere(m) {
		t.Error("nothing goes on here, and it says something does")
	}
	engine := func(status string, used time.Duration) {
		a.engines.mu.Lock()
		defer a.engines.mu.Unlock()
		e, _ := a.engines.getLocked("fake")
		e.status, e.hereAt = status, time.Now().Add(-used)
	}
	engine("ready", time.Minute)
	if !a.usedHere(m) {
		t.Error("an engine used a minute ago holds the memory, and it would load beside it")
	}
	loaded := m
	loaded.Loaded = true
	if a.usedHere(loaded) {
		t.Error("its model is in memory already: there's nothing to load")
	}
	room(80)
	if a.usedHere(m) {
		t.Error("there's room for both")
	}
	room(20)
	engine("ready", time.Hour)
	if a.usedHere(m) {
		t.Error("the engine has been left alone for an hour: it gives way")
	}
	if a.wantedHere() {
		t.Error("an idle engine wants nothing")
	}
	a.engines.mu.Lock()
	a.engines.engines["fake"].busy = 1
	a.engines.mu.Unlock()
	if !a.wantedHere() {
		t.Error("an engine is at work here")
	}
	a.engines.mu.Lock()
	a.engines.engines["fake"].busy = 0
	a.engines.mu.Unlock()
	engine("stopped", time.Minute)
	if a.usedHere(m) {
		t.Error("a stopped engine holds nothing")
	}
	for programs, busy := range map[int]bool{loadMinds: true, loadMinds - 1: false} {
		a.load.forget()
		a.load.add(Load{GPU: 90, Others: programs})
		if a.usedHere(m) != busy {
			t.Errorf("other programs are at %d%% of the graphics chip, and in use is %v", programs, !busy)
		}
	}
	a.load.forget()
	for _, w := range []struct {
		what  string
		reply *generation
		here  bool
	}{
		{"one that hasn't been sent anywhere yet", &generation{}, true},
		{"one written here", &generation{meta: genEvent{Type: "assigned", Local: true}}, true},
		{"one another computer writes", &generation{meta: genEvent{Type: "assigned"}}, false},
	} {
		w.reply.id, w.reply.sessionID, w.reply.status = "g", "c", "running"
		a.gens.mu.Lock()
		a.gens.gens["g"] = w.reply
		a.gens.mu.Unlock()
		if a.usedHere(m) != w.here || a.wantedHere() != w.here {
			t.Errorf("a reply is going on, %s: in use is %v, wanted is %v", w.what, a.usedHere(m), a.wantedHere())
		}
	}
}
