package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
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

// hereOllama stands in for one computer's Ollama in a network of two: its models, and what each was asked to be.
type hereOllama struct {
	mu    sync.Mutex
	srv   *httptest.Server
	asked []string // "plan big:40b", "work big:40b low", "combine mid:14b"
	slow  chan struct{}
	fails string         // "work" or "combine": that ends in an error, a word in
	third bool           // its plan has a third step
	piece string         // what a worker of it answers, if not "A piece."
	mute  int            // the worker that has this one of its pieces says nothing
	rooms map[string]int // the window it was asked for as "plan", "work" or "combine"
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
				Options  struct {
					NumCtx int `json:"num_ctx"`
				} `json:"options"`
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
			if o.third {
				reply = strings.Replace(reply, `"}]}`, `"},{"id":"s3","title":"Three","kind":"writing","instructions":"Answer mail three."}]}`, 1)
			}
			o.asked = append(o.asked, strings.TrimSpace(what+" "+req.Model+" "+strings.TrimPrefix(fmt.Sprint(req.Think), "<nil>")))
			slow, fails := o.slow, o.fails
			if what == "work" && o.piece != "" {
				reply = o.piece
			}
			if n := len(slices.DeleteFunc(slices.Clone(o.asked), func(s string) bool { return !strings.HasPrefix(s, "work") })); what == "work" && o.mute == n {
				reply, slow = "", nil
			}
			if o.rooms == nil {
				o.rooms = map[string]int{}
			}
			o.rooms[what] = req.Options.NumCtx
			o.mu.Unlock()
			if what == "work" && slow != nil || what == fails { // it begins, and then it takes its time, or breaks off
				b, _ := json.Marshal(map[string]any{"model": req.Model, "message": map[string]string{"role": "assistant", "content": "A "}})
				w.Write(append(b, '\n'))
				w.(http.Flusher).Flush()
				reply = strings.TrimPrefix(reply, "A ")
				if what == fails {
					if slow != nil {
						<-slow
					}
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

// hereDeaf has the hub not do anything yet about a step that's called off, as one from before 1.3.2 while its computer
// is silent.
var hereDeaf bool

// hereNet is a network of two: Studio, which lends the model that plans while its big:40b is over what it lends, and
// Worker with a mid:14b. Both lend.
func hereNet(t *testing.T, more ...string) (h *Hub, studio *App, own, others *hereOllama) {
	t.Helper()
	quiet := filepath.Join(t.TempDir(), "sys.json") // or what else runs on the computer the tests are on would count
	if err := os.WriteFile(quiet, []byte(`{"os":"macOS","arch":"arm64","chip":"Apple M3 Ultra","ram_gb":96,"cores":28,"load":{"gpu":3,"cpu":3,"mem":30}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHIMERA_SYSINFO", quiet)
	h = helperTestHub(t)
	routes := h.routes()
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hereDeaf && strings.HasSuffix(r.URL.Path, "/cancel") {
			w.Write([]byte(`{"ok":true}`))
			return
		}
		routes.ServeHTTP(w, r)
		if strings.HasSuffix(r.URL.Path, "/complete") {
			time.Sleep(200 * time.Millisecond) // whoever asked has the answer before the one that gave it hears so
		}
	}))
	t.Cleanup(func() { hub.CloseClientConnections(); hub.Close() }) // a computer may be asking it for work
	own = newHereOllama(t, strings.Join(append([]string{hereModel("big:40b", "40B", 40), hereModel("hydra:1.0", "4B", 3)}, more...), ","))
	others = newHereOllama(t, hereModel("mid:14b", "14B", 9))
	studio = hereJoin(t, h, hub.URL, "s", "Studio", own, 20)
	hereJoin(t, h, hub.URL, "w", "Worker", others, 0)
	hereUntil(t, "both lend, and Studio knows", func() bool {
		signal1(studio.node.beatNow) // or it hears so with its next heartbeat, seconds later
		return len(studio.node.othersModels()) == 1 && hereLends(h, "s")
	})
	return h, studio, own, others
}

// hereJoin has a computer with that Ollama join the network and lend what's no bigger than gb (0: everything).
func hereJoin(t *testing.T, h *Hub, hub, id, name string, o *hereOllama, gb float64) *App {
	t.Helper()
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	t.Cleanup(a.engines.StopAll)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", Arch: "arm64", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28}
	a.sysMu.Unlock()
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceID, c.DeviceName, c.Owner, c.MaxModelGB, c.AutoHelp = hub, "tok-"+id, id, name, "Sam", gb, false
	})
	for model, toks := range map[string]int{"big:40b": 68, "mid:14b": 23} { // as these two have written so far
		a.perf.Record(model, ChatStats{EvalCount: 10 * toks, EvalDuration: 10e9})
	}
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

// hereLamp is a third computer, which lends nothing that could do a piece: three are begun at once then, as many as
// there are computers, and one of them waits.
func hereLamp(t *testing.T, h *Hub, studio *App) {
	t.Helper()
	hereJoin(t, h, studio.config().HubAddress, "l", "Lamp", newHereOllama(t, hereModel("hydra:0.1", "4B", 3)), 0)
	hereUntil(t, "Studio knows all three", func() bool {
		signal1(studio.node.beatNow)
		return hereLends(h, "l") && len(studio.node.othersModels()) == 2
	})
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
	rec := hereEnds(t, hereStart(t, a))
	if rec.Phase != "done" {
		t.Fatalf("the task ended as %q: %s", rec.Phase, rec.Error)
	}
	return rec
}

func hereStart(t *testing.T, a *App) *taskRun {
	t.Helper()
	s := a.sessions.New()
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	run, err := a.tasks.Start(taskReq{SessionID: s.ID, Goal: "Answer these mails." + strings.Repeat(" The rules are the rules.", 60)})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func hereEnds(t *testing.T, run *taskRun) (rec TaskRecord) {
	t.Helper()
	hereUntil(t, "the task is over", func() bool {
		run.mu.Lock()
		defer run.mu.Unlock()
		rec = run.snapshot()
		return run.finished
	})
	return rec
}

// The computer that asks for a long task does its share of it on its best model, also when that one is too big to
// lend: a piece while the other computer does the other, and the combine, which asks for the biggest model. The plan
// goes by the network, to the helper model, which is this computer's too: it's back a moment before that step is over
// here, and the first piece is this computer's all the same.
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
	if got := own.was(); !slices.Equal(got, []string{"plan hydra:1.0", "work big:40b low", "combine big:40b low"}) {
		t.Errorf("this computer's Ollama was asked %q", got)
	}
	if got := others.was(); !slices.Equal(got, []string{"work mid:14b low"}) {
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

// A piece that waits in the network, as every computer is at another, is taken back and done here as soon as this one
// is free, before the network gives it to a smaller model that this computer lends. One that a computer is at stays
// where it is.
func TestAPieceThatWaitsIsTakenBackHere(t *testing.T) {
	look := ownLook
	ownLook = time.Hour // nobody needs to look: whoever is done here says so
	t.Cleanup(func() { ownLook = look })
	h, studio, own, others := hereNet(t, hereModel("small:8b", "8B", 5))
	hereLamp(t, h, studio)
	own.third = true
	mine, theirs := make(chan struct{}), make(chan struct{}) // each has a piece, and Worker is at its until the two here are done
	own.slow, others.slow = mine, theirs
	go func() {
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end) && len(others.was()) < 1; time.Sleep(10 * time.Millisecond) {
		}
		time.Sleep(100 * time.Millisecond) // and Studio has heard so
		close(mine)
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end) && len(own.was()) < 3; time.Sleep(10 * time.Millisecond) {
		}
		time.Sleep(200 * time.Millisecond) // time enough to take the other computer's away from it too
		close(theirs)
	}()
	rec := hereTask(t, studio)
	if got := own.was(); !slices.Equal(got, []string{"plan hydra:1.0", "work big:40b low", "work big:40b low", "combine big:40b low"}) {
		t.Errorf("this computer's Ollama was asked %q", got)
	}
	if got := others.was(); !slices.Equal(got, []string{"work mid:14b low"}) {
		t.Errorf("the other computer's was asked %q", got)
	}
	at := map[string]int{}
	for _, s := range rec.Steps {
		at[s.Device]++
		if s.Status != "done" || s.Output != "A piece." {
			t.Errorf("step %s is %s, by %s: %q", s.ID, s.Status, s.Device, s.Output)
		}
	}
	if at["Studio"] != 2 || at["Worker"] != 1 {
		t.Errorf("who did how many: %v", at)
	}
	hereUntil(t, "nothing is left in the network", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, st := range h.steps {
			if !isTerminal(st.Status) {
				return false
			}
		}
		return true
	})
	if !studio.node.beginOwn() {
		t.Error("this computer still counts as at work")
	}
	studio.node.endOwn()
}

// While somebody uses this computer the network does it all. Once they're done, what still waits there comes here.
func TestAPieceComesHereOnceTheComputerIsFree(t *testing.T) {
	look := ownLook
	ownLook = 20 * time.Millisecond
	t.Cleanup(func() { ownLook = look })
	_, studio, own, others := hereNet(t)
	theirs := make(chan struct{})
	others.slow = theirs
	reply := func(on bool) {
		studio.gens.mu.Lock()
		defer studio.gens.mu.Unlock()
		if delete(studio.gens.gens, "g"); on {
			studio.gens.gens["g"] = &generation{id: "g", sessionID: "c", status: "running"}
		}
	}
	reply(true)
	go func() {
		wait := func(ok func() bool) {
			for end := time.Now().Add(15 * time.Second); time.Now().Before(end) && !ok(); time.Sleep(10 * time.Millisecond) {
			}
		}
		wait(func() bool { return len(others.was()) == 1 })
		time.Sleep(100 * time.Millisecond) // and the other piece waits
		if got := own.was(); !slices.Equal(got, []string{"plan hydra:1.0"}) {
			t.Errorf("a reply is being written here, and this computer's Ollama was asked %q", got)
		}
		reply(false)
		wait(func() bool { return len(own.was()) == 2 })
		time.Sleep(100 * time.Millisecond)
		close(theirs)
	}()
	hereTask(t, studio)
	if got := own.was(); !slices.Equal(got, []string{"plan hydra:1.0", "work big:40b low", "combine big:40b low"}) {
		t.Errorf("this computer's Ollama was asked %q", got)
	}
	if got := others.was(); !slices.Equal(got, []string{"work mid:14b low"}) {
		t.Errorf("the other computer's was asked %q", got)
	}
}

// What counts as at work elsewhere, and what still waits for whoever is free first.
func TestWhenAPieceHasBegunElsewhere(t *testing.T) {
	for _, c := range []struct {
		what  string
		heard []genEvent
		begun bool
	}{
		{"nothing yet", nil, false},
		{"another computer has it", []genEvent{{Type: "queued"}, {Type: "assigned", Device: "w"}, {Type: "delta"}}, true},
		{"a model this one lends was given it", []genEvent{{Type: "assigned", Device: "me"}}, false},
		{"the hub is out of reach, so it's being done here", []genEvent{{Type: "assigned", Device: "me", Local: true}}, true},
		{"its computer gave it back", []genEvent{{Type: "assigned", Device: "w"}, {Type: "requeued"}}, false},
		{"the line to the hub broke, and it waits again", []genEvent{{Type: "assigned", Device: "w"}, {Type: "queued"}}, false},
	} {
		p := &herePiece{}
		for _, ev := range c.heard {
			p.hears(ev, "me")
		}
		if p.begun != c.begun {
			t.Errorf("%s: begun is %v", c.what, p.begun)
		}
	}
}

// Stop ends all of it at once, here and elsewhere, and says so.
func TestALongTaskIsStoppedEverywhere(t *testing.T) {
	h, studio, own, others := hereNet(t)
	never := make(chan struct{})
	own.slow, others.slow = never, never
	run := hereStart(t, studio)
	hereUntil(t, "each has a piece", func() bool { return len(own.was()) == 2 && len(others.was()) == 1 })
	began := time.Now()
	studio.tasks.Cancel(run.id)
	rec := hereEnds(t, run)
	if took := time.Since(began); rec.Phase != "cancelled" || took > 5*time.Second {
		t.Errorf("the task is %q, %s after Stop", rec.Phase, took)
	}
	for _, s := range rec.Steps {
		if s.Status != "failed" || s.Error != "cancelled" {
			t.Errorf("step %s is %s: %q", s.ID, s.Status, s.Error)
		}
	}
	if got := append(own.was(), others.was()...); len(got) != 3 {
		t.Errorf("after Stop: %q", got)
	}
	hereUntil(t, "nothing is left in the network, and this computer is free", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, st := range h.steps {
			if !isTerminal(st.Status) {
				return false
			}
		}
		return !studio.node.own
	})
}

// Only for what it has just done for a task of its own does a piece wait a moment: not while it works for somebody else.
func TestWhoseStepsAreItsOwn(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) { c.DeviceName = "Studio" })
	for _, c := range []struct {
		from string
		want bool
	}{{"", false}, {"Studio", true}, {"Studio Laptop", false}, {"Laptop", false}} {
		a.node.running = map[string]*runningStep{}
		for i, from := range strings.Fields(c.from) {
			a.node.running[fmt.Sprint(i)] = &runningStep{RequesterDevice: from}
		}
		if got := a.node.onlyOwnSteps(); got != c.want {
			t.Errorf("steps from %q: %v", c.from, got)
		}
	}
}

// The combine isn't asked for twice, as a step is: one that comes to nothing here is the network's at once, or the whole
// task would end there.
func TestACombineThatFailsHereIsTheNetworks(t *testing.T) {
	_, studio, own, others := hereNet(t)
	own.fails = "combine"
	if rec := hereTask(t, studio); rec.SynthModel != "mid:14b" {
		t.Errorf("%q put it together", rec.SynthModel)
	}
	if mine, theirs := own.was(), others.was(); mine[len(mine)-1] != "combine big:40b low" || theirs[len(theirs)-1] != "combine mid:14b" {
		t.Errorf("this computer's Ollama was asked %q, the other's %q", mine, theirs)
	}
}

// The result holds what its pieces hold, so that's the room the combine gets: a hundred answered mails broke off in the
// 4,096 tokens it had whatever they came to.
func TestACombineHasRoomForAllOfTheResult(t *testing.T) {
	_, studio, _, others := hereNet(t)
	studio.node.Disconnect("now") // all of it is the other computer's then
	hereTask(t, studio)
	if n := others.rooms["combine"]; n != 8192 {
		t.Errorf("two short pieces are put together in a window of %d", n)
	}
	others.mu.Lock()
	others.piece = strings.Repeat("An answered mail. ", 1500) // 27,000 characters, twice: about 18,000 tokens
	others.mu.Unlock()
	hereTask(t, studio)
	if n := others.rooms["combine"]; n != 65536 {
		t.Errorf("two long ones are put together in a window of %d", n)
	}

	for _, c := range []struct {
		sizes       []int
		limit, want int
	}{{[]int{300, 300}, 60000, 4096}, {[]int{27000, 27000}, 60000, 22500}, {[]int{90000, 3000}, 57000, 25000}, {nil, 60000, 4096}} {
		if n := resultRoom(false, c.sizes, c.limit, 4096); n != c.want {
			t.Errorf("pieces of %v characters: %d tokens, want %d", c.sizes, n, c.want)
		}
		if n := resultRoom(true, c.sizes, c.limit, 4096); n != 4096 {
			t.Errorf("edits to pieces of %v characters: %d tokens", c.sizes, n)
		}
	}
	// By the models of a real network on Dec 24 2026: which has the room decides, and how much of it.
	for what, c := range map[string]struct {
		models string
		want   int
	}{
		"the biggest has it all":                               {`{"name":"a","params_b":56.4,"ctx_max":131072}`, 45000},
		"the biggest hasn't, one half as big has":              {`{"name":"a","params_b":56.4,"ctx_max":32768},{"name":"b","params_b":35,"ctx_max":262144}`, 45000},
		"only a small one has":                                 {`{"name":"a","params_b":56.4,"ctx_max":32768},{"name":"b","params_b":9,"ctx_max":262144}`, 32768},
		"one that's used only by its name doesn't count":       {`{"name":"a","params_b":56.4,"ctx_max":32768},{"name":"b","params_b":125,"ctx_max":65536,"by_name_only":true}`, 32768},
		"the biggest hasn't even the least, the next has more": {`{"name":"a","params_b":56.4,"ctx_max":16384},{"name":"b","params_b":35,"ctx_max":40960}`, 40960},
		"none has the least: it's asked for all the same":      {`{"name":"a","params_b":56.4,"ctx_max":16384}`, 45000},
		"the helper model, which plans, puts nothing together": {`{"name":"a","params_b":7,"ctx_max":32768},{"name":"hydra:1.0","params_b":4,"ctx_max":262144}`, 32768},
		"one that was too big for its computer isn't asked":    {`{"name":"a","params_b":56.4,"ctx_max":32768},{"name":"b","params_b":60,"ctx_max":262144,"fits":"too_big"}`, 32768},
		"nor one on somebody's server":                         {`{"name":"a","params_b":56.4,"ctx_max":32768},{"name":"b","params_b":60,"ctx_max":262144,"remote":"ollama.com"}`, 32768},
		"nor one that didn't work there":                       {`{"name":"a","params_b":56.4,"ctx_max":32768},{"name":"b","params_b":60,"ctx_max":262144,"fault":"It stopped."}`, 32768},
	} {
		a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
		var d DeviceView
		if err := json.Unmarshal([]byte(`{"id":"w","online":true,"lending":true,"models":[`+c.models+`]}`), &d); err != nil {
			t.Fatal(err)
		}
		a.node.mu.Lock()
		a.node.snap = &NetSnapshot{Devices: []DeviceView{d}}
		a.node.mu.Unlock()
		if n := a.roomOf(24000, 45000); n != c.want {
			t.Errorf("%s: %d, want %d", what, n, c.want)
		}
		// This computer's own, which it may not lend, is one of them.
		a.sys = SysInfo{OS: "macOS", RAMGB: 96, Chip: "Apple M3 Ultra"}
		a.ollama.mu.Lock()
		a.ollama.state = OllamaState{Status: "running", Models: []ModelInfo{{Name: "big:60b", ParamsB: 60, SizeBytes: 60e9, Context: 131072, KV: 20480, Caps: []string{"completion"}}}}
		a.ollama.mu.Unlock()
		if n := a.roomOf(24000, 45000); n != 45000 {
			t.Errorf("%s, and one here has it all: %d", what, n)
		}
	}
}

// As a piece begins here, this computer calls off its question for work. A piece the network gives it in that very
// moment never gets here, and the hub doesn't know: it isn't waited for, but done here next.
func TestAPieceLostOnItsWayHereIsDoneHere(t *testing.T) {
	hereDeaf = true
	t.Cleanup(func() { hereDeaf = false })
	h, studio, own, others := hereNet(t, hereModel("small:8b", "8B", 5))
	busy := make(chan struct{}) // the other computer is at something else
	others.slow = busy
	defer close(busy)
	go studio.runPrompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, Model: "mid:14b"}, func(genEvent) {}, nil)
	hereUntil(t, "Worker is at work", func() bool { return len(others.was()) == 1 })
	hereUntil(t, "Studio begins a piece", studio.node.beginOwn)
	h.mu.Lock()
	h.waiters["s"] = &waiter{deviceID: "s", ch: make(chan *hubStep, 1)} // the hub hasn't noticed that nobody listens there
	h.mu.Unlock()
	given := make(chan string, 9)
	over := make(chan genEvent, 1)
	go func() {
		over <- studio.tasks.prompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, Prefer: "worker", TaskWork: true, TaskID: "t", NeedCtx: 4096},
			func(ev genEvent) {
				if ev.Type == "assigned" {
					given <- ev.DeviceName + " " + ev.Model
				}
			})
	}()
	select {
	case to := <-given:
		if to != "Studio small:8b" {
			t.Fatalf("it was given to %s", to)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the hub gave it to nobody")
	}
	time.Sleep(50 * time.Millisecond)
	studio.tasks.endHere()
	select {
	case ev := <-over:
		if got := own.was(); ev.Type != "done" || !slices.Equal(got, []string{"work big:40b low"}) {
			t.Errorf("it ended as %q, and this computer's Ollama was asked %q", ev.Type, got)
		}
	case <-time.After(5 * time.Second):
		t.Error("nobody did it")
	}
}

// A step that's called off is over at once unless a computer is at it, also when it has just been given to one: that may
// never have got it, and its place is free again. One whose computer falls silent goes to no other after that.
func TestAStepCalledOffIsOver(t *testing.T) {
	h := helperTestHub(t)
	d := &hubDevice{ID: "d1", Name: "Laptop", Owner: "Sam"}
	h.st.Devices["d1"] = d
	step := func(status string) *hubStep {
		st := &hubStep{ID: status, Status: status, Assigned: "d1", RequesterID: "me", Attempts: 1, Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
		h.steps[status] = st
		return st
	}
	off := func(st *hubStep) {
		r := httptest.NewRequest("POST", "/v1/steps/"+st.ID+"/cancel", nil)
		r.SetPathValue("id", st.ID)
		h.handleCancel(httptest.NewRecorder(), r, &hubDevice{ID: "me"})
	}
	given := step("assigned")
	if off(given); given.Status != "cancelled" || h.activeLocked("d1") != 0 {
		t.Errorf("just given to a computer: it is %s, and that computer counts %d steps", given.Status, h.activeLocked("d1"))
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/steps/assigned/progress", strings.NewReader("{}"))
	r.SetPathValue("id", "assigned")
	if h.handleProgress(w, r, d); !strings.Contains(w.Body.String(), `"cancel":true`) {
		t.Errorf("its computer hears %s", w.Body)
	}
	at := step("running")
	if off(at); at.Status != "running" || !at.CancelReq {
		t.Errorf("a computer is at it: it is %s", at.Status)
	}
	if h.requeueLocked(at, "Laptop stopped responding", true); at.Status != "cancelled" || len(h.queue) != 0 {
		t.Errorf("its computer fell silent: it is %s, and %d wait", at.Status, len(h.queue))
	}
}

// A computer that does one step at a time and asks for work is at none: what it was given a moment ago never got there,
// and it's given that again. One that's still on its way, or whose computer does two at a time, stays given.
func TestAStepThatNeverGotThereIsGivenAgain(t *testing.T) {
	for _, c := range []struct {
		what  string
		ago   time.Duration
		slots int
		again bool
	}{
		{"it never got there", 2 * time.Second, 1, true},
		{"it's on its way", 0, 1, false},
		{"its computer does two at a time, and may be at it", 2 * time.Second, 2, false},
	} {
		h := helperTestHub(t)
		d := lender("d1", "Laptop", "Sam", midM)
		d.slots = c.slots
		h.st.Devices["d1"] = d
		st := &hubStep{ID: "x", Model: midM.Name, RequesterID: "me", RequesterOwner: "Sam", Status: "assigned", Assigned: "d1", Attempts: 1, Created: time.Now(),
			LastProgress: time.Now().Add(-c.ago), Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
		h.steps["x"] = st
		w := httptest.NewRecorder()
		h.handleWork(w, httptest.NewRequest("GET", "/v1/work?wait=0", nil), d)
		if again := w.Code == 200 && strings.Contains(w.Body.String(), `"step_id":"x"`); again != c.again || st.Status != "assigned" || st.Assigned != "d1" || len(st.Exclude) > 0 {
			t.Errorf("%s: %d %s; the step is %s, on %q", c.what, w.Code, w.Body, st.Status, st.Assigned)
		}
	}
}

// So is one that comes back to the network because its computer couldn't do it.
func TestAPieceThatFailsElsewhereIsDoneHere(t *testing.T) {
	look := ownLook
	ownLook = 20 * time.Millisecond
	t.Cleanup(func() { ownLook = look })
	_, studio, own, others := hereNet(t)
	others.fails = "work"
	rec := hereTask(t, studio)
	for _, s := range rec.Steps {
		if s.Status != "done" || s.Device != "Studio" || s.Output != "A piece." {
			t.Errorf("step %s is %s, by %s: %q (own %q, others %q)", s.ID, s.Status, s.Device, s.Output, own.was(), others.was())
		}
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
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && len(own.was()) < 2; time.Sleep(10 * time.Millisecond) {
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
	if got := own.was(); !slices.Equal(got, []string{"plan hydra:1.0", "work big:40b low"}) {
		t.Errorf("this computer's Ollama was asked %q", got)
	}
	if got := others.was(); !slices.Equal(got, []string{"work mid:14b low", "work mid:14b low", "combine mid:14b"}) {
		t.Errorf("the other computer's was asked %q", got)
	}
	for _, s := range rec.Steps {
		if s.Status != "done" || s.Device != "Worker" || s.Output != "A piece." {
			t.Errorf("step %s is %s, by %s: %q", s.ID, s.Status, s.Device, s.Output)
		}
	}
}

// A chat that has waited a while for its person's answer holds no long task up: this computer does its share meanwhile.
// With the answer the reply goes on, and the piece done here gives way to it.
func TestAQuestionNobodyAnswersHoldsNoTaskUp(t *testing.T) {
	look := ownLook
	ownLook = 20 * time.Millisecond
	t.Cleanup(func() { ownLook = look })
	_, studio, own, others := hereNet(t)
	own.slow = make(chan struct{}) // its piece takes for ever
	asks := &generation{id: "g", sessionID: "c", status: "running", meta: genEvent{Type: "assigned", Local: true},
		ask: &openAsk{ask: Ask{Until: time.Now().Add(askWait - askedLong - time.Second)}}}
	studio.gens.mu.Lock()
	studio.gens.gens["g"] = asks
	studio.gens.mu.Unlock()
	go func() {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && len(own.was()) < 2; time.Sleep(10 * time.Millisecond) {
		}
		asks.mu.Lock()
		asks.ask = nil // here's the answer
		asks.mu.Unlock()
	}()
	hereTask(t, studio)
	if got := own.was(); !slices.Equal(got, []string{"plan hydra:1.0", "work big:40b low"}) {
		t.Errorf("this computer's Ollama was asked %q", got)
	}
	if got := others.was(); !slices.Equal(got, []string{"work mid:14b low", "work mid:14b low", "combine mid:14b"}) {
		t.Errorf("the other computer's was asked %q", got)
	}
}

// A piece that comes to nothing here is the network's, like one that fails on any other computer. The one that waits
// for a computer doesn't come here next, nor does any for a while: it may take minutes until such a piece fails.
func TestAPieceThatFailsHereGoesToTheNetwork(t *testing.T) {
	h, studio, own, others := hereNet(t)
	hereLamp(t, h, studio)
	mine, theirs := make(chan struct{}), make(chan struct{})
	own.third, own.fails, own.slow, others.slow = true, "work", mine, theirs
	go func() {
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end) && (len(own.was()) < 2 || len(others.was()) < 1); time.Sleep(10 * time.Millisecond) {
		}
		time.Sleep(100 * time.Millisecond) // each has a piece, and the third waits
		close(mine)
		time.Sleep(300 * time.Millisecond)
		close(theirs)
	}()
	rec := hereTask(t, studio)
	if got := own.was(); !slices.Equal(got, []string{"plan hydra:1.0", "work big:40b low"}) {
		t.Errorf("this computer's Ollama was asked %q", got)
	}
	if got := others.was(); !slices.Equal(got, []string{"work mid:14b low", "work mid:14b low", "work mid:14b low", "combine mid:14b"}) {
		t.Errorf("the other computer's was asked %q", got)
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
	h, studio, own, _ := hereNet(t, hereModel("small:8b", "8B", 5))
	hereUntil(t, "Studio is asking the hub for work", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.waiters["s"] != nil
	})
	if !studio.node.beginOwn() {
		t.Fatal("it couldn't begin")
	}
	if studio.node.beginOwn() {
		t.Fatal("it began a second piece beside the first")
	}
	time.Sleep(100 * time.Millisecond) // the hub has noticed by then that it no longer asks for work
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
	studio.tasks.endHere()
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
	_, studio, _, _ := hereNet(t, hereModel("small:8b", "8B", 5))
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

// What goes to this computer's own model, and what doesn't: by the real models of a Mac Studio, a laptop and an old
// iMac on Dec 24 2026, where 1.3.2 as first built kept the Studio's out, the quickest of them all, since it had yet to
// be loaded and its memory was nearly full with it.
func TestWhenThisComputersOwnModelIsWorthIt(t *testing.T) {
	m := func(b, toks float64, ctx int) ModelInfo {
		return ModelInfo{Name: fmt.Sprintf("m:%vb", b), ParamsB: b, TokS: toks, CtxMax: ctx, Caps: []string{"completion"}, Fits: "comfortable", Loaded: true}
	}
	studio := m(56.4, 68.4, 524288)
	studio.Loaded, studio.Fits, studio.SizeBytes = false, "tight", 62.4e9
	byName := m(125, 9, 65536)
	byName.Engine, byName.ByNameOnly = true, true
	real := []ModelInfo{m(56.4, 21.4, 32768), m(39.8, 18.3, 16384), m(9, 21.4, 16384), m(1.9, 64.4, 262144), // the iMac's
		m(9, 51.9, 262144), m(4, 83.8, 65536), byName, m(35, 22.5, 262144)} // the laptop's
	for _, c := range []struct {
		what   string
		own    ModelInfo
		others []ModelInfo
		prefer string
		waits  bool
		want   bool
	}{
		{"the Studio's piece", studio, real, "worker", false, true},
		{"the Studio's combine", studio, real, "largest", false, true},
		{"a bigger one is lent", m(30, 68, 65536), []ModelInfo{m(35, 23, 65536)}, "largest", false, false},
		{"it's lent, and busy", m(30, 68, 65536), []ModelInfo{m(35, 23, 65536)}, "largest", true, false},
		{"the bigger one has no room for it", m(30, 68, 65536), []ModelInfo{m(35, 23, 8192)}, "largest", false, true},
		{"the bigger one is used only by name", m(57, 68, 65536), []ModelInfo{byName}, "largest", false, true},
		{"a piece, and it's about as quick", m(35, 16, 65536), []ModelInfo{m(35, 23, 65536)}, "worker", false, true},
		{"a piece, and the rest would wait for it", m(35, 14, 65536), []ModelInfo{m(35, 23, 65536)}, "worker", false, false},
		{"a piece that waits anyway", m(35, 14, 65536), []ModelInfo{m(35, 23, 65536)}, "worker", true, true},
		{"one that waits, but it would take for ever", m(35, 7, 65536), []ModelInfo{m(35, 23, 65536)}, "worker", true, false},
		{"only tiny ones are quicker", m(35, 14, 65536), []ModelInfo{m(4, 200, 65536)}, "worker", false, true},
		{"nobody else lends a chat model", m(35, 8, 65536), nil, "worker", false, true},
	} {
		if got := ownIsWorthIt(c.own, c.others, submitReq{Prefer: c.prefer, NeedCtx: 16384}, c.waits); got != c.want {
			t.Errorf("%s: %v", c.what, got)
		}
	}
}

// On a computer whose graphics card holds one thing at a time, an engine that a step for the network left idle stops
// before a piece is done here, as it does for any step (engine_giveway.go).
func TestAPieceHereHasTheCardToItself(t *testing.T) {
	a, _, o := cardApp(t)
	if ev, _ := asLent(a, "one", "echo hi"); ev.Type != "done" || engineStatus(a, "one") != "ready" {
		t.Fatalf("the engine's step ended as %+v, and it is %s", ev, engineStatus(a, "one"))
	}
	m, ok := a.ollamaModel("qwen3:14b")
	if !ok {
		t.Fatal("no such model")
	}
	ev := a.tasks.doHere(context.Background(), m, submitReq{Messages: []ChatMessage{{Role: "user", Content: "hello"}}, NeedCtx: 2048}, func(genEvent) {})
	if last, _ := o.sent(); ev.Type != "done" || engineStatus(a, "one") != "stopped" || last["model"] != "qwen3:14b" {
		t.Errorf("the piece ended as %+v with the engine %s, and Ollama was asked for %v", ev, engineStatus(a, "one"), last["model"])
	}
}

// A slower model of this computer's gets a piece that waits, not one the network has just been asked to do: that may be
// given to a quicker one the next moment.
func TestASlowerModelTakesOnlyWhatWaits(t *testing.T) {
	_, studio, _, _ := hereNet(t)
	for range 90 {
		studio.perf.Record("big:40b", ChatStats{EvalCount: 100, EvalDuration: 10e9}) // 10 tokens a second beside 23
	}
	for ago, want := range map[time.Duration]bool{0: false, 2 * time.Second: true} {
		off := false
		studio.tasks.waiting = []*herePiece{{req: submitReq{Prefer: "worker", NeedCtx: 8192}, asked: time.Now().Add(-ago), stop: func() { off = true }}}
		if got := studio.tasks.takeBack(); got != want || off != want {
			t.Errorf("asked for %s ago: taken back is %v, called off there is %v", ago, got, off)
		}
		studio.node.endOwn()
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
	busy := true // by another program, which asks the engine's own port
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[{"id":0,"is_processing":%v}]`, busy)
	}))
	defer srv.Close()
	a.engines.mu.Lock()
	port := a.engines.engines["fake"].spec.Port
	a.engines.engines["fake"].spec.Port = srv.Listener.Addr().(*net.TCPAddr).Port
	a.engines.mu.Unlock()
	if !a.usedHere(m) {
		t.Error("another program is using the engine, which won't stop then, and it would load beside it")
	}
	if room(80); a.usedHere(m) {
		t.Error("another program is using the engine, but there's room for both")
	}
	busy = false
	if room(20); a.usedHere(m) {
		t.Error("nobody is using the engine")
	}
	a.engines.mu.Lock()
	a.engines.engines["fake"].spec.Port = port
	a.engines.mu.Unlock()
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
		{"one that has just asked its person something", &generation{meta: genEvent{Type: "assigned", Local: true}, ask: &openAsk{ask: Ask{Until: time.Now().Add(askWait)}}}, true},
		{"one nobody has answered for a while", &generation{meta: genEvent{Type: "assigned", Local: true}, ask: &openAsk{ask: Ask{Until: time.Now().Add(askWait - askedLong - time.Second)}}}, false},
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

// secondGoes begins a long task of two pieces: this computer has done its own, and is at the other computer's too, which
// that never ends (until theirs is closed). A send on mine ends the piece this one is at.
func secondGoes(t *testing.T, own, others *hereOllama, studio *App) (run *taskRun, mine, theirs chan struct{}) {
	t.Helper()
	look, least := ownLook, secondLeast
	ownLook, secondLeast = 20*time.Millisecond, 0
	t.Cleanup(func() { ownLook, secondLeast = look, least })
	mine, theirs = make(chan struct{}, 9), make(chan struct{})
	own.slow, others.slow = mine, theirs
	run = hereStart(t, studio)
	hereUntil(t, "each has a piece", func() bool { return len(own.was()) == 2 && len(others.was()) == 1 })
	time.Sleep(100 * time.Millisecond) // and Studio has heard so
	mine <- struct{}{}
	hereUntil(t, "this computer is at the other piece too", func() bool { return len(own.was()) == 3 })
	return run, mine, theirs
}

// The last piece is at a computer that takes for ever over it, and the one that asked has done all it could take: it
// does that one too, and is done first. The slow one is told to stop.
func TestAPieceASlowComputerIsAtIsDoneHereToo(t *testing.T) {
	h, studio, own, others := hereNet(t)
	own.piece = "A Studio's piece."
	run, mine, theirs := secondGoes(t, own, others, studio)
	defer close(theirs)
	hereUntil(t, "the step says that both are at it", func() bool {
		run.mu.Lock()
		defer run.mu.Unlock()
		return slices.ContainsFunc(run.rec.Steps, func(s hydraStep) bool { return s.Too && s.Status == "running" && s.Device == "Worker" })
	})
	began := time.Now()
	mine <- struct{}{}
	rec := hereEnds(t, run)
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it took %s after this computer was done", took)
	}
	if got := own.was(); rec.Phase != "done" || !slices.Equal(got, []string{"plan hydra:1.0", "work big:40b low", "work big:40b low", "combine big:40b low"}) {
		t.Errorf("it ended as %q, and this computer's Ollama was asked %q", rec.Phase, got)
	}
	if got := others.was(); !slices.Equal(got, []string{"work mid:14b low"}) {
		t.Errorf("the other computer's was asked %q", got)
	}
	for _, s := range rec.Steps {
		if s.Status != "done" || s.Device != "Studio" || s.Model != "big:40b" || !s.Local || s.Output != "A Studio's piece." || s.Tokens != 9 || s.Too {
			t.Errorf("step %s: %+v", s.ID, s)
		}
	}
	hereUntil(t, "nothing is left in the network, and this computer is free", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, st := range h.steps {
			if !isTerminal(st.Status) {
				return false
			}
		}
		return !studio.node.busyWithOwn()
	})
}

// The other computer is done first after all: its piece counts, and this one drops its own at once, for the combine.
// So it is when this one's comes to nothing, and when somebody needs the computer meanwhile.
func TestThePieceThatIsDoneFirstCounts(t *testing.T) {
	for _, c := range []struct {
		what  string
		asked int // how many pieces this computer's Ollama is asked for in all
	}{{"the other is first", 2}, {"nothing comes of it here", 2}, {"somebody needs this computer", 3}} {
		t.Run(c.what, func(t *testing.T) {
			_, studio, own, others := hereNet(t)
			if c.what == "nothing comes of it here" {
				own.mute = 2
			}
			run, _, theirs := secondGoes(t, own, others, studio)
			tooIs := func(want bool) func() bool {
				return func() bool {
					run.mu.Lock()
					defer run.mu.Unlock()
					return want == slices.ContainsFunc(run.rec.Steps, func(s hydraStep) bool { return s.Too })
				}
			}
			switch reply := map[string]*generation{"g": {id: "g", sessionID: "c", status: "running"}}; c.what {
			case "nothing comes of it here":
				hereUntil(t, "it's given up here", func() bool { return !studio.node.busyWithOwn() && tooIs(false)() })
				time.Sleep(200 * time.Millisecond) // time enough to try it again
			case "somebody needs this computer":
				use := func(g map[string]*generation) {
					studio.gens.mu.Lock()
					defer studio.gens.mu.Unlock()
					studio.gens.gens = g
				}
				use(reply)
				hereUntil(t, "it's given up here", func() bool { return !studio.node.busyWithOwn() && tooIs(false)() })
				use(map[string]*generation{})
				hereUntil(t, "it's tried again", func() bool { return len(own.was()) == 4 })
			}
			began := time.Now()
			close(theirs)
			rec := hereEnds(t, run)
			if took := time.Since(began); rec.Phase != "done" || took > 5*time.Second {
				t.Fatalf("it ended as %q (%s), %s after the other was done", rec.Phase, rec.Error, took)
			}
			at := []string{rec.Steps[0].Device, rec.Steps[1].Device}
			slices.Sort(at)
			if !slices.Equal(at, []string{"Studio", "Worker"}) || rec.Steps[0].Output != "A piece." || rec.Steps[1].Output != "A piece." || !tooIs(false)() {
				t.Errorf("the steps: %+v", rec.Steps)
			}
			want := append([]string{"plan hydra:1.0"}, slices.Repeat([]string{"work big:40b low"}, c.asked)...)
			if got := own.was(); !slices.Equal(got, append(want, "combine big:40b low")) {
				t.Errorf("this computer's Ollama was asked %q", got)
			}
		})
	}
}

// The other computer gives the piece back while this one is at it too, and nobody else can take it: it isn't begun here
// once more when this one is done, and the computer is free after that. When nothing has come of it here by then, it is.
func TestAPieceGivenBackMeanwhileIsDoneOnce(t *testing.T) {
	for _, comes := range []bool{true, false} {
		h, studio, own, others := hereNet(t)
		want := []string{"plan hydra:1.0", "work big:40b low", "work big:40b low", "combine big:40b low"}
		if !comes {
			own.mute = 2
			want = slices.Insert(want, 1, "work big:40b low")
		}
		run, mine, theirs := secondGoes(t, own, others, studio)
		if !comes {
			hereUntil(t, "it came to nothing here", func() bool { return !studio.node.busyWithOwn() })
			time.Sleep(100 * time.Millisecond)
		}
		h.mu.Lock()
		for _, st := range h.steps {
			if st.TaskID == run.id && !isTerminal(st.Status) {
				h.requeueLocked(st, "the model runner stopped", true)
			}
		}
		h.mu.Unlock()
		time.Sleep(200 * time.Millisecond) // and Studio has heard so
		mine <- struct{}{}
		rec := hereEnds(t, run)
		for _, s := range rec.Steps {
			if s.Device != "Studio" || s.Status != "done" || s.Output != "A piece." || s.Too {
				t.Errorf("comes %v: step %+v", comes, s)
			}
		}
		if got := own.was(); !slices.Equal(got, want) {
			t.Errorf("comes %v: this computer's Ollama was asked %q", comes, got)
		}
		hereUntil(t, "this computer is free", func() bool { return !studio.node.busyWithOwn() })
		close(theirs)
	}
}

// The network gives the piece up while this computer is at it too: what's being written here isn't thrown away for that.
// Only when nothing comes of it here either is it asked for once more.
func TestAPieceTheNetworkGivesUpGoesOnHere(t *testing.T) {
	for _, needed := range []bool{false, true} {
		h, studio, own, others := hereNet(t)
		run, mine, theirs := secondGoes(t, own, others, studio)
		h.mu.Lock()
		for _, st := range h.steps {
			if st.TaskID == run.id && !isTerminal(st.Status) {
				h.finishLocked(st, nil, "failed", "No device that can run this is lending right now.")
			}
		}
		h.mu.Unlock()
		close(theirs)
		time.Sleep(300 * time.Millisecond) // time enough to begin anew
		if got := append(own.was(), others.was()...); len(got) != 4 {
			t.Errorf("needed %v: it was asked for at once more: %q", needed, got)
		}
		by, there := []string{"Studio", "Studio"}, 1
		if needed { // somebody turns to this computer, so nothing comes of it here
			by, there = []string{"Studio", "Worker"}, 2
			studio.gens.mu.Lock()
			studio.gens.gens["g"] = &generation{id: "g", sessionID: "c", status: "running"}
			studio.gens.mu.Unlock()
		} else {
			mine <- struct{}{}
		}
		rec := hereEnds(t, run)
		at := []string{rec.Steps[0].Device, rec.Steps[1].Device}
		if slices.Sort(at); rec.Phase != "done" || !slices.Equal(at, by) || rec.Steps[0].Output != "A piece." || rec.Steps[1].Output != "A piece." {
			t.Errorf("needed %v: it ended as %q, %+v", needed, rec.Phase, rec.Steps)
		}
		if got := others.was(); len(slices.DeleteFunc(got, func(s string) bool { return !strings.HasPrefix(s, "work") })) != there {
			t.Errorf("needed %v: the other computer's Ollama was asked %q", needed, others.was())
		}
	}
	_, studio, _, _ := hereNet(t) // with this one not at it, that's the end of it at once
	over := make(chan genEvent, 1)
	go func() {
		ev, _, _ := studio.tasks.doElsewhere(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, Target: "gone", TaskWork: true, TaskID: "t"}, func(genEvent) {})
		over <- ev
	}()
	select {
	case ev := <-over:
		if ev.Type != "error" {
			t.Errorf("for a computer that's gone: %+v", ev)
		}
	case <-time.After(5 * time.Second):
		t.Error("for a computer that's gone: it waits for ever")
	}
}

// When doing a piece too pays: it would be done here first, or it should have been done there by now. Not when the
// other is about to be done, writes quicker, has hardly begun, or isn't known.
func TestWhenASecondGoPays(t *testing.T) {
	m := ModelInfo{Name: "big:40b", TokS: 60}
	piece := func(ago time.Duration, speed float64) *herePiece {
		return &herePiece{req: submitReq{Prefer: "worker"}, begun: true, since: time.Now().Add(-ago), speed: speed}
	}
	const s = time.Second
	for _, c := range []struct {
		what string
		p    *herePiece
		took time.Duration
		pays bool
	}{
		{"it takes four times as long there, and is a third through", piece(120*s, 15), 90 * s, true},
		{"it takes four times as long there, and is nearly through", piece(300*s, 15), 90 * s, false},
		{"it should have been done long ago", piece(400*s, 15), 90 * s, true},
		{"as quick a computer has just begun", piece(40*s, 60), 90 * s, false},
		{"as quick a computer has been at it for much longer than this one would", piece(200*s, 60), 90 * s, true},
		{"a quicker one has", piece(200*s, 70), 90 * s, false},
		{"it has hardly begun there", piece(10*s, 15), 90 * s, false},
		{"how quick that one is isn't known, or it's this one", piece(400*s, 0), 90 * s, false},
		{"this one hasn't done any yet", piece(60*s, 15), 0, true},
		{"this one hasn't done any yet, and that one is nearly through", piece(170*s, 15), 0, false},
	} {
		if got := c.p.atStake(m, c.took); (got > 0) != c.pays {
			t.Errorf("%s: %s", c.what, got)
		}
	}
	for what, change := range map[string]func(p *herePiece){
		"it waits":                      func(p *herePiece) { p.begun = false },
		"it's done here too already":    func(p *herePiece) { p.again = true },
		"it's the combine, or a repair": func(p *herePiece) { p.req.Prefer = "largest" },
	} {
		p := piece(400*s, 15)
		if change(p); p.atStake(m, 90*s) != 0 {
			t.Errorf("%s: it pays", what)
		}
	}
}

// What this computer did too stands for the other's only when all of it is there.
func TestWhatCanStandForTheOthersPiece(t *testing.T) {
	for _, c := range []struct {
		what string
		g    secondGo
		done bool
	}{
		{"all of it", secondGo{ev: genEvent{Type: "done", DoneReason: "stop"}, text: "A piece."}, true},
		{"it thought and said nothing", secondGo{ev: genEvent{Type: "done", DoneReason: "stop"}, text: " \n"}, false},
		{"it was cut off", secondGo{ev: genEvent{Type: "done", DoneReason: "length"}, text: "A pie"}, false},
		{"it failed", secondGo{ev: genEvent{Type: "error"}, text: "A pie"}, false},
		{"it was given up", secondGo{ev: genEvent{Type: "cancelled"}, text: "A pie"}, false},
	} {
		if c.g.done() != c.done {
			t.Errorf("%s: done is %v", c.what, !c.done)
		}
	}
}

// Of the pieces that others are at, this computer does the one too for which that's worth most, going by how long its
// last piece of the same task took.
func TestWhichPieceIsDoneHereToo(t *testing.T) {
	_, studio, _, _ := hereNet(t)
	tm := studio.tasks
	piece := func(ago time.Duration) *herePiece {
		return &herePiece{req: submitReq{Prefer: "worker", TaskID: "t"}, begun: true, since: time.Now().Add(-ago), speed: 23, too: make(chan ModelInfo, 1)}
	}
	for _, c := range []struct {
		what string
		last string // the task of this computer's last piece, which took 100 s; the others need three times as long
		ago  []time.Duration
		want int
	}{
		{"the one with most to do", "t", []time.Duration{150 * time.Second, 40 * time.Second, 100 * time.Second}, 1},
		{"the one that should have been done long ago", "t", []time.Duration{250 * time.Second, 900 * time.Second, 40 * time.Second}, 1},
		{"none, when it's nearly done", "t", []time.Duration{250 * time.Second}, -1},
		{"it goes by what's likely when its last piece was another task's", "another", []time.Duration{250 * time.Second}, 0},
		{"none that has hardly begun", "t", []time.Duration{10 * time.Second}, -1},
	} {
		var ps []*herePiece
		for _, ago := range c.ago {
			ps = append(ps, piece(ago))
		}
		tm.hereMu.Lock()
		tm.waiting, tm.last.task, tm.last.took = ps, c.last, 100*time.Second
		tm.hereMu.Unlock()
		took, got := tm.takeBack(), -1
		for i, p := range ps {
			select {
			case m := <-p.too:
				if got = i; m.Name != "big:40b" || !p.again {
					t.Errorf("%s: with %s, again %v", c.what, m.Name, p.again)
				}
			default:
			}
		}
		if got != c.want || took != (c.want >= 0) || studio.node.busyWithOwn() != took {
			t.Errorf("%s: %d (%v), at work: %v", c.what, got, took, studio.node.busyWithOwn())
		}
		tm.hereMu.Lock()
		tm.waiting = nil
		tm.hereMu.Unlock()
		studio.node.endOwn()
	}
}

// Once the other computer is done this one is free again before anybody hears of it: what comes next may be the
// combine, which is for its model. How long a piece took here is kept for the next look.
func TestAfterASecondGoThisComputerIsFree(t *testing.T) {
	look, least := ownLook, secondLeast
	ownLook, secondLeast = 20*time.Millisecond, 0
	t.Cleanup(func() { ownLook, secondLeast = look, least })
	_, studio, own, others := hereNet(t)
	theirs := make(chan struct{})
	own.slow, others.slow = make(chan struct{}), theirs
	hereUntil(t, "Studio begins a piece", studio.node.beginOwn)
	over := make(chan bool, 1)
	go func() {
		ev := studio.tasks.prompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, Prefer: "worker", TaskWork: true, TaskID: "t", NeedCtx: 4096}, func(genEvent) {})
		over <- ev.Type == "done" && !studio.node.busyWithOwn()
	}()
	hereUntil(t, "Worker is at it", func() bool { return len(others.was()) == 1 })
	time.Sleep(100 * time.Millisecond) // and Studio has heard so
	studio.tasks.endHere()
	hereUntil(t, "so is Studio", func() bool { return len(own.was()) == 1 })
	close(theirs)
	if !<-over {
		t.Error("it ended otherwise, or this computer was still at it")
	}
	if studio.tasks.last.took != 0 {
		t.Error("what was given up counts as done")
	}
	own.mu.Lock()
	own.slow = nil
	own.mu.Unlock()
	if ev := studio.tasks.prompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, Prefer: "worker", TaskWork: true, TaskID: "t", NeedCtx: 4096}, func(genEvent) {}); ev.Type != "done" || !ev.Local {
		t.Errorf("the next: %+v", ev)
	}
	if l := studio.tasks.last; l.task != "t" || l.took <= 0 || l.took > 5*time.Second {
		t.Errorf("the last piece here: %+v", l)
	}
}
