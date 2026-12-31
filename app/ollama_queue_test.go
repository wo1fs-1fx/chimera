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

// No computer stands still in Ollama's line (ollama_queue.go).

// lineOllama stands in for an Ollama as 0.40.21 is with what has to be loaded: it has one line for that. Whoever asks for a
// model in the window it's loaded with goes straight in, and sets its keep-alive. Anybody else waits in the line until what
// doesn't fit beside has been idle and is let go, and that's waited for even when whoever stands in front has been called off.
type lineOllama struct {
	srv *httptest.Server

	mu     sync.Mutex
	runs   map[string]*lineRunner
	line   chan *lineAsk
	gone   *sync.Cond               // a runner has gone
	loads  []string                 // "big:q4 131072", each time something is loaded,
	asked  []string                 // and each question, as it got its model
	holds  map[string]chan struct{} // a question with these words is written on until this is closed
	speeds map[string]int           // how many tokens a second it says it wrote for a question with these words
	mulls  string                   // its models think, about a question with these words on and on (thinks)
}

type lineRunner struct {
	name   string
	window int
	at     int // questions it's at
	keep   time.Duration
	timer  *time.Timer
}

type lineAsk struct {
	ctx    context.Context
	name   string
	window int
	keep   time.Duration
	got    chan *lineRunner
}

// Of the two big ones only one fits in this Mac's memory, the small one beside either. Sizes in GB.
var lineModels = []struct {
	name, params string
	gb           int
}{{"big:q4", "56.4B", 37}, {"big:q8", "56.4B", 61}, {"small:4b", "4.0B", 3}}

func newLineOllama(t *testing.T) (*lineOllama, *App) {
	t.Helper()
	o := &lineOllama{runs: map[string]*lineRunner{}, line: make(chan *lineAsk, 99), holds: map[string]chan struct{}{}, speeds: map[string]int{}}
	o.gone = sync.NewCond(&o.mu)
	go o.loading()
	o.srv = httptest.NewServer(http.HandlerFunc(o.serve))
	t.Cleanup(func() { o.srv.CloseClientConnections(); o.srv.Close(); close(o.line) })
	look, stands := queueLook, queueStands
	queueLook, queueStands = 20*time.Millisecond, 60*time.Millisecond
	t.Setenv("HOME", t.TempDir())
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	t.Cleanup(func() {
		o.free()
		waitFor(t, "every reply to be saved", func() bool { return len(a.gens.going(func(*generation) bool { return true })) == 0 })
		a.quitOnce.Do(func() { close(a.quit) })
		waitFor(t, "the line to be left alone", func() bool { a.ollama.queue.mu.Lock(); defer a.ollama.queue.mu.Unlock(); return !a.ollama.queue.tends })
		queueLook, queueStands = look, stands
	})
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", OSVersion: "26.2", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28}
	a.sysMu.Unlock()
	a.updateConfig(func(c *Config) { c.DeviceID, c.DeviceName, c.Owner, c.YoursLast = "me", "Studio", "Alex", true })
	a.ollama.check()
	return o, a
}

func (o *lineOllama) fits(name string) bool { // with o.mu held
	for _, r := range o.runs {
		if r.name != name && !strings.HasPrefix(r.name, "small") && !strings.HasPrefix(name, "small") {
			return false
		}
	}
	return true
}

func (o *lineOllama) goes(r *lineRunner) { // with o.mu held
	if o.runs[r.name] == r {
		delete(o.runs, r.name)
		o.gone.Broadcast()
	}
}

func (o *lineOllama) uses(r *lineRunner, keep time.Duration) { // with o.mu held
	if r.at++; r.timer != nil {
		r.timer.Stop()
	}
	r.keep = keep
}

func (o *lineOllama) lets(r *lineRunner) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if r.at--; r.at > 0 {
		return
	}
	if r.keep <= 0 {
		o.goes(r)
		return
	}
	r.timer = time.AfterFunc(r.keep, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		if r.at == 0 {
			o.goes(r)
		}
	})
}

// loading is the line: one after another.
func (o *lineOllama) loading() {
	for p := range o.line {
		if p.ctx.Err() != nil {
			continue
		}
		o.mu.Lock()
		for {
			r := o.runs[p.name]
			if r != nil && r.window == p.window {
				o.uses(r, p.keep)
				p.got <- r
				break
			}
			if r == nil && p.ctx.Err() != nil { // the real one begins to load it, and gives that up at once
				break
			}
			if r == nil && o.fits(p.name) {
				r = &lineRunner{name: p.name, window: p.window}
				o.runs[p.name] = r
				o.uses(r, p.keep)
				o.loads = append(o.loads, fmt.Sprintf("%s %d", p.name, p.window))
				o.mu.Unlock()
				time.Sleep(10 * time.Millisecond)
				o.mu.Lock()
				p.got <- r
				break
			}
			if r == nil {
				for _, x := range o.runs {
					if !strings.HasPrefix(x.name, "small") {
						r = x
					}
				}
			}
			if r.keep = 0; r.timer != nil {
				r.timer.Stop()
			}
			if r.at == 0 {
				o.goes(r)
			}
			for o.runs[r.name] == r { // it doesn't look whether anybody still waits for this
				o.gone.Wait()
			}
		}
		o.mu.Unlock()
	}
}

func (o *lineOllama) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/version":
		w.Write([]byte(`{"version":"0.40.21"}`))
	case "/api/tags":
		var all []string
		for _, m := range lineModels {
			all = append(all, fmt.Sprintf(`{"name":%q,"model":%q,"size":%d,"digest":%q,"details":{"parameter_size":%q}}`, m.name, m.name, int64(m.gb)*1e9, m.name, m.params))
		}
		w.Write([]byte(`{"models":[` + strings.Join(all, ",") + `]}`))
	case "/api/show":
		can := `"completion"]`
		if o.mu.Lock(); o.mulls != "" {
			can = `"completion","thinking"],"thinking":{"values":[false,"low","high"],"default":"low"}`
		}
		o.mu.Unlock()
		w.Write([]byte(`{"capabilities":[` + can + `,"model_info":{"general.architecture":"q","q.context_length":262144,"q.block_count":10,"q.attention.head_count":8,"q.attention.head_count_kv":8,"q.attention.key_length":64}}`))
	case "/api/ps":
		o.mu.Lock()
		defer o.mu.Unlock()
		all := []ollamaPS{}
		for _, x := range o.runs {
			gb := 0
			for _, m := range lineModels {
				if m.name == x.name {
					gb = m.gb
				}
			}
			all = append(all, ollamaPS{Name: x.name, Model: x.name, Size: int64(gb+2) * 1e9, SizeVRAM: int64(gb+2) * 1e9, Context: x.window})
		}
		writeJSON(w, 200, map[string]any{"models": all})
	case "/api/chat", "/api/generate":
		var q struct {
			Model    string        `json:"model"`
			Prompt   string        `json:"prompt"`
			Messages []ChatMessage `json:"messages"`
			Keep     any           `json:"keep_alive"`
			Think    any           `json:"think"`
			Options  struct {
				NumCtx int `json:"num_ctx"`
			} `json:"options"`
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		keep, _ := time.ParseDuration(fmt.Sprint(q.Keep))
		if q.Prompt == "" && len(q.Messages) == 0 { // it's to be let go
			o.mu.Lock()
			if x := o.runs[q.Model]; x != nil {
				if x.keep = 0; x.timer != nil {
					x.timer.Stop()
				}
				if x.at == 0 {
					o.goes(x)
				}
			}
			o.mu.Unlock()
			w.Write([]byte(`{"done":true}`))
			return
		}
		words := q.Prompt
		if len(q.Messages) > 0 {
			words, _, _ = strings.Cut(q.Messages[len(q.Messages)-1].Content, "\n") // (without Chimera's lines on the time and such)
		}
		o.answer(w, r, q.Model, q.Options.NumCtx, keep, words, q.Think != false)
	default:
		w.Write([]byte(`{}`))
	}
}

func (o *lineOllama) answer(w http.ResponseWriter, r *http.Request, name string, window int, keep time.Duration, words string, thinks bool) {
	o.mu.Lock()
	x := o.runs[name]
	loaded := int64(1e8)
	if x != nil && x.window == window {
		o.uses(x, keep)
		o.mu.Unlock()
	} else {
		o.mu.Unlock()
		p := &lineAsk{ctx: r.Context(), name: name, window: window, keep: keep, got: make(chan *lineRunner, 1)}
		o.line <- p
		select {
		case x = <-p.got:
			loaded = 5e9
		case <-r.Context().Done():
			go func() { // (it gets it all the same when it was just being loaded)
				select {
				case x := <-p.got:
					o.lets(x)
				case <-time.After(5 * time.Second):
				}
			}()
			return
		}
	}
	defer o.lets(x)
	o.mu.Lock()
	o.asked = append(o.asked, fmt.Sprintf("%s %d %s", name, window, words))
	hold, speed := o.holds[words], max(o.speeds[words], 40)
	thinks = thinks && words == o.mulls
	o.mu.Unlock()
	for i := 0; thinks && i < onAndOn && r.Context().Err() == nil; i++ {
		fmt.Fprintf(w, `{"message":{"role":"assistant","content":"","thinking":%q}}`+"\n", mullsOver(i))
		if w.(http.Flusher).Flush(); i%100 == 99 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	fmt.Fprintf(w, `{"message":{"role":"assistant","content":"So "}}`+"\n")
	w.(http.Flusher).Flush()
	if hold != nil {
		select {
		case <-hold:
		case <-r.Context().Done():
			return
		}
	}
	fmt.Fprintf(w, `{"message":{"role":"assistant","content":"be it."},"done":true,"done_reason":"stop","eval_count":%d,"eval_duration":1000000000,"load_duration":%d}`+"\n", speed, loaded)
}

// hold has a question with these words be written on until what it gives is called.
func (o *lineOllama) hold(words string) (ends func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	c := make(chan struct{})
	o.holds[words] = c
	return sync.OnceFunc(func() { close(c) })
}

// free has everything that's still held come to its end.
func (o *lineOllama) free() {
	o.mu.Lock()
	defer o.mu.Unlock()
	for k, c := range o.holds {
		select {
		case <-c:
		default:
			close(c)
		}
		delete(o.holds, k)
	}
}

// thinks has its models think, about a question with these words on and on unless they're told not to.
func (o *lineOllama) thinks(a *App, words string) {
	o.mu.Lock()
	o.mulls = words
	o.mu.Unlock()
	clear(a.ollama.cache) // it has looked already what they can
	a.ollama.lastTags = time.Time{}
	a.ollama.check()
}

// got is whether a question with these words has its model, and in which window.
func (o *lineOllama) got(words string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, a := range o.asked {
		if rest, ok := strings.CutSuffix(a, " "+words); ok {
			return rest
		}
	}
	return ""
}

func (o *lineOllama) loadedNow() (all []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, r := range o.runs {
		all = append(all, fmt.Sprintf("%s %d", r.name, r.window))
	}
	slices.Sort(all)
	return all
}

// asks is another program's question, straight to it. It ends with ctx.
func (o *lineOllama) asks(ctx context.Context, model string, window int, words string) {
	b, _ := json.Marshal(map[string]any{"model": model, "keep_alive": "15m", "options": map[string]any{"num_ctx": window}, "messages": []ChatMessage{{Role: "user", Content: words}}})
	req, _ := http.NewRequestWithContext(ctx, "POST", o.srv.URL+"/api/chat", strings.NewReader(string(b)))
	if res, err := http.DefaultClient.Do(req); err == nil {
		_ = json.NewDecoder(res.Body).Decode(&map[string]any{})
		res.Body.Close()
	}
}

// chats has this computer's person get a reply from a model here, and says when it's being written.
func (o *lineOllama) chats(t *testing.T, a *App, model, words string) *generation {
	t.Helper()
	gen, err := a.gens.Start(chatReq{Message: words, Model: model, Here: true, NoNotes: true, NoWeb: true})
	if err != nil {
		t.Fatal(err)
	}
	return gen
}

func (o *lineOllama) written(t *testing.T, words string) string {
	t.Helper()
	waitWithin(t, "“"+words+"” gets its model", 10*time.Second, func() bool { return o.got(words) != "" })
	return o.got(words)
}

// lineNet puts Studio (newLineOllama) into a network with Laptop, which only asks. drops is a word that their host doesn't know, as
// one with an older Chimera doesn't, and so doesn't hand on ("": it knows them all).
func lineNet(t *testing.T, studio *App, drops string) (h *Hub, laptop *App) {
	t.Helper()
	h = helperTestHub(t)
	h.stop = make(chan struct{})
	routes, over := h.routes(), make(chan struct{})
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/steps" && drops != "" {
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			delete(req, drops)
			r.Body = io.NopCloser(strings.NewReader(mustJSON(req)))
		}
		routes.ServeHTTP(w, r)
	}))
	go func() { defer close(over); h.monitor() }()
	t.Cleanup(func() { close(h.stop); <-over; hub.CloseClientConnections(); hub.Close() })
	laptop = NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	for name, a := range map[string]*App{"Studio": studio, "Laptop": laptop} {
		id := strings.ToLower(name)
		h.mu.Lock()
		h.st.Devices[id], h.tokens["tok-"+id] = &hubDevice{ID: id, Name: name, Owner: "Alex", Token: "tok-" + id, lastSeen: time.Now()}, id
		h.mu.Unlock()
		a.updateConfig(func(c *Config) {
			c.HubAddress, c.Token, c.DeviceID, c.DeviceName, c.Owner, c.AutoHelp, c.MaxSlots = hub.URL, "tok-"+id, id, name, "Alex", false, 4
		})
		go a.node.membershipLoop()
	}
	t.Cleanup(func() { laptop.quitOnce.Do(func() { close(laptop.quit) }) })
	if err := studio.node.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { studio.node.Disconnect("now") })
	hereUntil(t, "Studio lends, and Laptop knows", func() bool {
		signal1(studio.node.beatNow)
		signal1(laptop.node.beatNow)
		return hereLends(h, "studio") && len(laptop.node.othersModels()) == len(studio.node.lentModels())
	})
	return h, laptop
}

func queueStep(id, model string, window int, words string) *Assignment {
	msgs := []ChatMessage{{Role: "user", Content: words}}
	return &Assignment{StepID: id, Model: model, Messages: msgs, NumCtx: window, Answer: 1000, TaskWork: true, Requester: "Alex", RequesterDevice: "Laptop"}
}

// outsideOf is the models that messages from other computers wait for outside of a computer's Ollama.
func outsideOf(a *App) (models []string) {
	q := a.ollama.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, x := range q.outside {
		models = append(models, x.model)
	}
	return models
}

func stepsOver(t *testing.T, a *App) {
	t.Helper()
	waitWithin(t, "the steps are done", 10*time.Second, func() bool { return a.node.ollamaSteps() == 0 })
}

// A chat has a roomy window, a step a small one, and for another window Ollama loads the model anew once nobody is at it. So a
// step takes the window that's there: from the network or this computer's own, beside a reply that's still being written.
func TestAStepTakesTheWindowItsModelIsLoadedWith(t *testing.T) {
	o, a := newLineOllama(t)
	ends := o.hold("Tell me a story.")
	o.chats(t, a, "big:q4", "Tell me a story.")
	if got := o.written(t, "Tell me a story."); got != "big:q4 131072" {
		t.Fatalf("the chat has %s", got)
	}
	h := newHandedBack(t)
	if f := h.run(t, a, queueStep("one", "big:q4", 32768, "One piece.")); f.Error != "" || o.got("One piece.") != "big:q4 131072" {
		t.Errorf("a step for the network has %q, %+v", o.got("One piece."), f)
	}
	final := a.runLocalPrompt(context.Background(), submitReq{Model: "big:q4", Messages: []ChatMessage{{Role: "user", Content: "Another."}}, NeedCtx: 9000, TaskWork: true}, "", func(genEvent) {})
	if final.Type != "done" || o.got("Another.") != "big:q4 131072" {
		t.Errorf("one of its own has %q: %+v", o.got("Another."), final)
	}
	ends()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.loads) != 1 {
		t.Errorf("loaded %q", o.loads)
	}
}

// Which window that is: the loaded one only when it's big enough, and for a step that writes until it's done never a tiny one.
// A person's chat keeps the roomy one it's to have.
func TestWhichWindowAStepAsksFor(t *testing.T) {
	_, a := newLineOllama(t)
	q := a.ollama.queue
	h := &relay{}
	for _, x := range []struct {
		what   string
		loaded int
		step   Assignment
		want   int
	}{
		{"nothing loaded", 0, Assignment{NumCtx: 32768, TaskWork: true, Answer: 1000}, 32768},
		{"a bigger one", 131072, Assignment{NumCtx: 32768, TaskWork: true, Answer: 1000}, 131072},
		{"a smaller one that does", 32768, Assignment{NumCtx: 131072, NoShift: true, TaskWork: true, Answer: 9000}, 32768},
		{"a smaller one that doesn't", 32768, Assignment{NumCtx: 131072, NoShift: true, TaskWork: true, Answer: 40000}, 131072},
		{"a tiny one for one that may write long", 8192, Assignment{NumCtx: 131072, NoShift: true, TaskWork: true, Answer: 3000}, 131072},
		{"a tiny one that is its own", 8192, Assignment{NumCtx: 8192, TaskWork: true, Answer: 3000}, 8192},
		{"a smaller one, and it's somebody's chat", 32768, Assignment{NumCtx: 131072, NoShift: true, Answer: 9000}, 131072},
		{"a bigger one, and it's somebody's chat", 262144, Assignment{NumCtx: 131072, NoShift: true, Answer: 9000}, 262144},
	} {
		x.step.Model = "big:q4"
		turn := a.node.stepTurn(&x.step, h)
		if turn.enough == 0 {
			turn.enough = turn.window
		}
		got := q.windowFor([]ollamaPS{{Name: "small:4b", Context: 4096}, {Name: "big:q4", Context: x.loaded}}, turn)
		if got != x.want {
			t.Errorf("%s: %d, want %d", x.what, got, x.want)
		}
		if o := stepOptions(&x.step, got); o["num_ctx"] != got || x.step.NoShift && o["num_predict"] != min(got, x.step.NumCtx) {
			t.Errorf("%s: it's asked with %v", x.what, o)
		}
	}
	// The hub's cap was for the window it gave.
	if o := stepOptions(&Assignment{NumCtx: 131072, NoShift: true, Options: map[string]any{"num_predict": 130000.0}}, 32768); o["num_predict"] != 32768 {
		t.Errorf("in a smaller window it may write %v", o["num_predict"])
	}
}

// While a reply here uses one big model a step for another one doesn't stand in Ollama's line: it waits outside and says so,
// everything small gets through meanwhile, and it goes on by itself.
func TestAStepForAnotherModelWaitsOutside(t *testing.T) {
	o, a := newLineOllama(t)
	ends := o.hold("Tell me a story.")
	o.chats(t, a, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	h := newHandedBack(t)
	a.node.runStep(h.c, queueStep("one", "big:q8", 32768, "One piece."))
	said := func() []string { h.mu.Lock(); defer h.mu.Unlock(); return slices.Clone(h.lines) }
	waitWithin(t, "it says that it waits", 5*time.Second, func() bool { return slices.Contains(said(), "Waits: a reply on Studio comes first") })
	small := make(chan string, 1)
	go func() {
		s, err := a.ollama.Client().ChatPlain(context.Background(), "small:4b", []ChatMessage{{Role: "user", Content: "Is it a picture?"}}, map[string]any{"num_ctx": 8192})
		small <- fmt.Sprint(s, err)
	}()
	select {
	case <-small:
	case <-time.After(5 * time.Second):
		t.Fatal("the small helper stands behind it")
	}
	if got := o.got("One piece."); got != "" {
		t.Errorf("it has %s beside the chat", got)
	}
	ends()
	if got := o.written(t, "One piece."); got != "big:q8 32768" {
		t.Errorf("then it has %s", got)
	}
	stepsOver(t, a)
	if l := said(); l[len(l)-1] != "Goes on" {
		t.Errorf("it said %q", l)
	}
	// How long it waited is time stood still for whoever weighs how long a step takes there, and none where it didn't wait.
	if p := a.ollama.queue.turn(context.Background(), queueTurn{model: "big:q8", window: 32768, step: true}); p.outside != 0 {
		t.Errorf("one that goes straight in has waited for %v", p.outside)
	} else {
		a.ollama.queue.over(context.Background(), p, 0)
	}
}

// Called off while it waits outside, it leaves nothing behind.
func TestAStepCalledOffOutside(t *testing.T) {
	o, a := newLineOllama(t)
	defer o.hold("Tell me a story.")()
	o.chats(t, a, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	ctx, stop := context.WithCancel(context.Background())
	over := make(chan genEvent, 1)
	var heard []string
	go func() {
		over <- a.runLocalPrompt(ctx, submitReq{Model: "big:q8", Messages: []ChatMessage{{Role: "user", Content: "One piece."}}, NeedCtx: 9000, TaskWork: true}, "", func(ev genEvent) {
			if ev.Type == "status" {
				heard = append(heard, ev.Reason)
				stop()
			}
		})
	}()
	select {
	case ev := <-over:
		if ev.Type != "cancelled" || heard[0] != "Waits: a reply on Studio comes first" {
			t.Errorf("%+v after %q", ev, heard)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it waits on")
	}
	time.Sleep(3 * queueStands)
	if q := a.ollama.queue; len(q.asks) != 1 || len(q.owes) > 0 || !slices.Equal(o.loadedNow(), []string{"big:q4 131072"}) {
		t.Errorf("left behind: %d questions, owed %v, loaded %q", len(q.asks), q.owes, o.loadedNow())
	}
}

// One that was called off in the line still has it stand, until what it waited for is let go: 15 minutes after its last use.
// Chimera does that itself as soon as nothing here uses that any more.
func TestTheLineMovesOnceOneInItIsCalledOff(t *testing.T) {
	o, a := newLineOllama(t)
	story, more := o.hold("Tell me a story."), o.hold("And another.")
	first := o.chats(t, a, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	ctx, stop := context.WithCancel(context.Background())
	over := make(chan error, 1)
	go func() { // (as one that got there before the chat did)
		_, err := a.ollama.Client().ChatStreamTurn(ctx, "big:q8", []ChatMessage{{Role: "user", Content: "One piece."}}, chatTurn{Options: map[string]any{"num_ctx": 32768}, KeepAlive: "15m"}, func(string, string) {})
		over <- err
	}()
	waitWithin(t, "it stands in the line", 5*time.Second, func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.runs["big:q4"].keep == 0
	})
	second := o.chats(t, a, "big:q4", "And another.") // which goes straight in, and sets the keep-alive anew
	o.written(t, "And another.")
	stop()
	if err := <-over; err == nil {
		t.Fatal("it wasn't called off")
	}
	owed := func() bool { q := a.ollama.queue; q.mu.Lock(); defer q.mu.Unlock(); return len(q.owes) > 0 }
	waitWithin(t, "it's kept that the line stands", 5*time.Second, owed)
	story() // the first one had its model loaded, but before that
	waitSaved(t, a, first)
	time.Sleep(5 * queueLook)
	if got := o.loadedNow(); !slices.Equal(got, []string{"big:q4 131072"}) {
		t.Fatalf("under a reply that's being written: %q", got)
	}
	more()
	waitSaved(t, a, second)
	waitWithin(t, "it's let go", 5*time.Second, func() bool { return len(o.loadedNow()) == 0 })
	small, end := context.WithTimeout(context.Background(), 5*time.Second)
	defer end()
	if _, err := a.ollama.Client().ChatPlain(small, "small:4b", []ChatMessage{{Role: "user", Content: "Is it a picture?"}}, map[string]any{"num_ctx": 8192}); err != nil {
		t.Errorf("the line still stands: %v", err)
	}
	waitWithin(t, "nothing is owed", 5*time.Second, func() bool {
		q := a.ollama.queue
		q.mu.Lock()
		defer q.mu.Unlock()
		return len(q.owes) == 0 && !q.tends
	})
}

// One that's called off while its model reads, or in a model that's there, has nobody lose anything.
func TestAnAnswerCalledOffInALoadedModelLeavesItLoaded(t *testing.T) {
	o, a := newLineOllama(t)
	first := o.chats(t, a, "big:q4", "Tell me a story.")
	waitSaved(t, a, first)
	ask := a.ollama.queue.begin(context.Background(), nil, "big:q4", map[string]any{"num_ctx": 131072})
	off, stop := context.WithCancel(context.Background())
	stop()
	a.ollama.queue.over(off, ask, 0)
	time.Sleep(4 * queueStands)
	if got := o.loadedNow(); !slices.Equal(got, []string{"big:q4 131072"}) {
		t.Errorf("loaded: %q", got)
	}
}

// A person's chat that needs its roomy window doesn't wait for a keep-alive that somebody else set anew: once nobody is at the
// small one any more, Chimera lets go of it, and until then no new step goes in there.
func TestAChatGetsItsWindowAsSoonAsNobodyIsAtTheOther(t *testing.T) {
	o, a := newLineOllama(t)
	h := newHandedBack(t)
	ends, others := o.hold("One piece."), o.hold("What time is it?")
	a.node.runStep(h.c, queueStep("one", "big:q4", 32768, "One piece."))
	if got := o.written(t, "One piece."); got != "big:q4 32768" {
		t.Fatalf("the step has %s", got)
	}
	gen := o.chats(t, a, "big:q4", "Tell me a story.")
	waitWithin(t, "the chat stands in the line", 5*time.Second, func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.runs["big:q4"].keep == 0
	})
	go o.asks(context.Background(), "big:q4", 32768, "What time is it?") // another program's
	o.written(t, "What time is it?")
	a.node.runStep(h.c, queueStep("two", "big:q4", 32768, "The next piece."))
	time.Sleep(4 * queueLook)
	if got := o.got("The next piece."); got != "" {
		t.Errorf("a new step went before the chat, with %s", got)
	}
	ends()
	others()
	if got := o.written(t, "Tell me a story."); got != "big:q4 131072" {
		t.Errorf("the chat has %s", got)
	}
	waitSaved(t, a, gen)
	if got := o.written(t, "The next piece."); got != "big:q4 131072" {
		t.Errorf("and the step then has %s", got)
	}
	stepsOver(t, a)
}

// Two that want the same thing loaded don't wait for each other.
func TestStepsForOneModelGoTogether(t *testing.T) {
	o, a := newLineOllama(t)
	h := newHandedBack(t)
	defer o.hold("Piece 1.")()
	for i := range 3 {
		a.node.runStep(h.c, queueStep(fmt.Sprint(i), "big:q4", 32768, fmt.Sprintf("Piece %d.", i)))
	}
	for i := range 3 {
		o.written(t, fmt.Sprintf("Piece %d.", i))
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.loads) != 1 {
		t.Errorf("loaded %q", o.loads)
	}
}

// A chat of this computer's own person goes to Ollama whatever is being used, also when the network's host gave it to this
// computer. One of somebody else's waits like any step, but until its turn comes when it says that they wait for it. And a run's steps
// let what waits like that go first, wherever they come from.
func TestWhoWaitsOutside(t *testing.T) {
	_, a := newLineOllama(t)
	for _, x := range []struct {
		step               Assignment
		waits, person, led bool
	}{
		{Assignment{RequesterDevice: "Studio", Person: true}, false, true, false},
		{Assignment{RequesterDevice: "Studio"}, false, false, false}, // an older host has dropped the word
		{Assignment{RequesterDevice: "Studio", Led: true}, false, false, true},
		{Assignment{RequesterDevice: "Studio", TaskWork: true}, true, false, true},
		{Assignment{RequesterDevice: "Laptop", Person: true}, true, true, false},
		{Assignment{RequesterDevice: "Laptop"}, true, false, false}, // a question of Remus's, or somebody's message from an older Chimera
		{Assignment{RequesterDevice: "Laptop", Led: true}, true, false, true},
		{Assignment{RequesterDevice: "Laptop", TaskWork: true}, true, false, true},
	} {
		if got := a.node.stepTurn(&x.step, &relay{}); got.step != x.waits || got.person != x.person || got.led != x.led {
			t.Errorf("%+v: waits %v, somebody for it %v, lets others go first %v", x.step, got.step, got.person, got.led)
		}
	}
}

// fromElsewhere is a message that somebody sent from another computer to a model picked on this one.
func fromElsewhere(id, model string, window int, words string) *Assignment {
	s := queueStep(id, model, window, words)
	s.TaskWork, s.NoShift, s.Person = false, true, true
	return s
}

// What somebody sends from another computer waits outside as a step does, and a run has the next step for the loaded model at
// once, each time: so it would never have its turn. While it waits no step goes in that it would have to wait for, neither
// from the network nor one of this computer's own, also not beside a reply that keeps its model loaded anyway: it would still be
// at it when that's over. What fits beside the message does.
func TestNoStepPassesAMessageThatWaitsOutside(t *testing.T) {
	o, a := newLineOllama(t)
	h := newHandedBack(t)
	ends, answer := o.hold("Tell me a story."), o.hold("What about mine?")
	o.chats(t, a, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	a.node.runStep(h.c, fromElsewhere("message", "big:q8", 32768, "What about mine?"))
	waitWithin(t, "it says that it waits", 5*time.Second, func() bool { return slices.Contains(h.said(), "Waits: a reply on Studio comes first") })

	a.node.runStep(h.c, queueStep("one", "big:q4", 32768, "One piece."))
	own := make(chan genEvent, 1)
	go func() {
		own <- a.runLocalPrompt(context.Background(), submitReq{Model: "big:q4", Messages: []ChatMessage{{Role: "user", Content: "One of its own."}}, NeedCtx: 9000, TaskWork: true}, "", func(genEvent) {})
	}()
	run, err := a.newRun(runReq{Title: "A script's", Phases: []RunPhase{{ID: "pieces", Name: "Pieces"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.gens.Start(chatReq{Message: "One of a script's.", Model: "big:q4", Here: true, NoNotes: true, NoWeb: true, Step: &runStepReq{Run: run.ID, Phase: "pieces", Title: "One"}}); err != nil {
		t.Fatal(err)
	}
	a.node.runStep(h.c, queueStep("small", "small:4b", 8192, "A small piece."))
	o.written(t, "A small piece.")
	time.Sleep(5 * queueLook)
	none := func(when string) {
		t.Helper()
		for _, words := range []string{"One piece.", "One of its own.", "One of a script's."} {
			if got := o.got(words); got != "" {
				t.Errorf("%s: “%s” went in ahead of the message, with %s", when, words, got)
			}
		}
	}
	none("while the chat is written")
	ends()
	if got := o.written(t, "What about mine?"); got != "big:q8 32768" {
		t.Errorf("the message has %s", got)
	}
	none("as the message got its turn")
	answer()
	o.written(t, "One piece.")
	o.written(t, "One of a script's.")
	if ev := <-own; ev.Type != "done" {
		t.Errorf("its own step: %+v", ev)
	}
	stepsOver(t, a)
}

// heldUp has a long reply of Studio's own person go on with one of the big models, and a message that somebody sent from Laptop wait
// outside there for the other.
func (o *lineOllama) heldUp(t *testing.T, studio, laptop *App) {
	t.Helper()
	o.hold("Tell me a story.")
	o.chats(t, studio, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	if _, err := laptop.gens.Start(chatReq{Message: "What about mine?", Model: "big:q8", Target: "studio", NoNotes: true, NoWeb: true}); err != nil {
		t.Fatal(err)
	}
	waitWithin(t, "the message waits outside", 5*time.Second, func() bool { return len(outsideOf(studio)) == 1 })
}

// Only a run's steps stand back for a message that waits outside. What comes once goes into a model that's loaded there, and that a
// long reply keeps loaded anyway: Hydra's look at another message, and that one's answer once its thinking was ended. They stood there
// for up to 15 minutes, though the message they were for goes straight in itself.
func TestWhatComesOnceDoesntStandBackForAMessage(t *testing.T) {
	o, studio := newLineOllama(t)
	o.thinks(studio, "Write about a fox")
	_, laptop := lineNet(t, studio, "")
	hereUntil(t, "Laptop knows that they think", func() bool {
		signal1(laptop.node.beatNow)
		return laptop.canStopThinking("big:q4", "studio", false)
	})
	o.heldUp(t, studio, laptop)
	for what, req := range map[string]chatReq{
		"a message that Hydra looks at":             {Message: seasons, Model: "big:q4", Target: "studio", Hydra: true},
		"the answer after a thought that was ended": {Message: "Write about a fox"}, // with Best available
	} {
		t.Run(what, func(t *testing.T) {
			req.NoNotes, req.NoWeb = true, true
			gen, err := laptop.gens.Start(req)
			if err != nil {
				t.Fatal(err)
			}
			waitWithin(t, "it's written", 10*time.Second, func() bool { return !laptop.gens.writes(gen) })
			if _, m := whenKept(t, laptop, gen); m.Content != "So be it." || m.Device != "Studio" || req.Hydra == (len(m.Rounds) > 0) {
				t.Errorf("%q on %s after %d thoughts that were ended, %q", m.Content, m.Device, len(m.Rounds), m.Error)
			}
		})
	}
	if len(outsideOf(studio)) != 1 {
		t.Error("the message doesn't wait any more, so nothing was tried")
	}
}

// Nobody else can answer what was sent to a model picked here, so it isn't given back after a while either, as a step is: that
// was an error for whoever had waited longest. It has its answer as soon as the model is free.
func TestAMessageFromElsewhereWaitsForAsLongAsItTakes(t *testing.T) {
	o, a := newLineOllama(t)
	most := queueMost
	queueMost = 5 * queueLook
	t.Cleanup(func() { queueMost = most })
	h := newHandedBack(t)
	ends := o.hold("Tell me a story.")
	o.chats(t, a, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	a.node.runStep(h.c, fromElsewhere("message", "big:q8", 131072, "What about mine?"))
	if f := h.run(t, a, queueStep("one", "big:q8", 32768, "One piece.")); !f.Retryable || f.Error != "Studio has been busy with replies of its own for too long" {
		t.Errorf("a step that nothing came of for so long: %+v", f)
	}
	time.Sleep(2 * queueMost)
	if a.node.ollamaSteps() != 1 || o.got("What about mine?") != "" {
		t.Error("the message doesn't wait any more")
	}
	ends()
	o.written(t, "What about mine?")
	stepsOver(t, a)
	h.mu.Lock()
	defer h.mu.Unlock()
	if f, back := h.fails["message"]; back {
		t.Errorf("the message came back: %+v", f)
	}
}

// Whoever sends something says that somebody waits for it, and the network's host hands that on. The computer they sit at may have an
// older Chimera, or the host, and then the word doesn't come: all is as it was before, their message comes back after a while and no
// step stands back for it. And what Studio's own person sends round by such a host goes straight to its Ollama all the same.
func TestAMessageByWayOfAnOlderChimera(t *testing.T) {
	most := queueMost
	t.Cleanup(func() { queueMost = most })
	for _, older := range []bool{false, true} {
		t.Run(fmt.Sprint("older: ", older), func(t *testing.T) {
			o, studio := newLineOllama(t)
			queueMost = 15 * queueLook
			_, laptop := lineNet(t, studio, map[bool]string{true: "person"}[older])
			ends := o.hold("Tell me a story.")
			o.chats(t, studio, "big:q4", "Tell me a story.")
			o.written(t, "Tell me a story.")
			gen, err := laptop.gens.Start(chatReq{Message: "What about mine?", Model: "big:q8", Target: "studio", NoNotes: true, NoWeb: true})
			if err != nil {
				t.Fatal(err)
			}
			waitWithin(t, "it says that it waits", 5*time.Second, func() bool {
				gen.mu.Lock()
				defer gen.mu.Unlock()
				return gen.statusMsg == "Waits: a reply on Studio comes first" || older && gen.final != nil // (it's back already)
			})
			if kept := len(outsideOf(studio)) == 1; kept == older {
				t.Errorf("no step goes in ahead of it: %v", kept)
			}
			if older {
				if _, m := whenKept(t, laptop, gen); m.Error != "Studio has been busy with replies of its own for too long." {
					t.Errorf("after a while: %q, %q", m.Content, m.Error)
				}
				own, err := studio.gens.Start(chatReq{Message: "And mine?", Model: "big:q8", NoNotes: true, NoWeb: true})
				if err != nil {
					t.Fatal(err)
				}
				waitWithin(t, "Studio's own is in Ollama's line at once", 5*time.Second, func() bool { return studio.ollama.queue.uses("big:q8") })
				ends()
				if _, m := whenKept(t, studio, own); m.Content != "So be it." {
					t.Errorf("Studio's own: %q, %q", m.Content, m.Error)
				}
				return
			}
			time.Sleep(3 * queueMost)
			ends()
			if _, m := whenKept(t, laptop, gen); m.Content != "So be it." || m.Device != "Studio" {
				t.Errorf("it waited for three times as long as a step does: %q on %s, %q", m.Content, m.Device, m.Error)
			}
		})
	}
}

// The network's library has its entries checked when a computer has nothing to do. Nobody waits for that: a check that finds the model
// it wants in nobody's memory comes back after a while, and no step stands back for it.
func TestALibraryCheckIsNobodysMessage(t *testing.T) {
	most := queueMost
	t.Cleanup(func() { queueMost = most })
	o, studio := newLineOllama(t)
	queueMost = 15 * queueLook
	studio.updateConfig(func(c *Config) { c.Unshared = []string{"big:q4", "small:4b"} })
	h, _ := lineNet(t, studio, "")
	defer o.hold("Tell me a story.")()
	o.chats(t, studio, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	check := &hubStep{Prefer: "largest", HostOnly: true, Purpose: "Library: checking “A rule”", NeedCtx: 2000, Messages: []ChatMessage{{Role: "user", Content: "Is this one right?"}}}
	h.mu.Lock()
	h.st.Devices["studio"].Local = true // it's the one that hosts the network
	took := h.submitInternalLocked(check)
	h.mu.Unlock()
	if !took {
		t.Fatal("nobody can do the check")
	}
	is := func(what func() bool) func() bool {
		return func() bool { h.mu.Lock(); defer h.mu.Unlock(); return what() }
	}
	waitWithin(t, "it waits outside", 5*time.Second, is(func() bool { return !check.stillAt.IsZero() || check.gaveUp != "" }))
	if ev := studio.runLocalPrompt(context.Background(), submitReq{Model: "big:q4", Messages: []ChatMessage{{Role: "user", Content: "One piece."}}, NeedCtx: 9000, TaskWork: true}, "", func(genEvent) {}); ev.Type != "done" {
		t.Errorf("a run's step stands back for it: %+v", ev)
	}
	waitWithin(t, "it comes back", 5*time.Second, is(func() bool { return check.gaveUp == "Studio has been busy with replies of its own for too long." }))
}

// Two that wait for different models don't wait for each other as well, and one that's called off holds nobody up.
func TestMessagesFromElsewhereDontHoldEachOtherUp(t *testing.T) {
	o, a := newLineOllama(t)
	h := newHandedBack(t)
	ends := o.hold("Tell me a story.")
	o.chats(t, a, "small:4b", "Tell me a story.")
	o.written(t, "Tell me a story.")
	first := o.hold("One piece.")
	a.node.runStep(h.c, queueStep("one", "big:q4", 32768, "One piece."))
	o.written(t, "One piece.")
	a.node.runStep(h.c, fromElsewhere("wider", "big:q4", 131072, "What about mine?"))
	a.node.runStep(h.c, fromElsewhere("other", "big:q8", 32768, "And mine?"))
	a.node.runStep(h.c, fromElsewhere("never mind", "big:q8", 131072, "Never mind."))
	waiting := func() int { q := a.ollama.queue; q.mu.Lock(); defer q.mu.Unlock(); return len(q.outside) }
	waitWithin(t, "all three wait", 5*time.Second, func() bool { return waiting() == 3 })
	a.node.mu.Lock()
	a.node.running["never mind"].stopReason = "requester"
	a.node.running["never mind"].cancel()
	a.node.mu.Unlock()
	waitWithin(t, "one is called off", 5*time.Second, func() bool { return waiting() == 2 })
	first()
	o.written(t, "What about mine?")
	o.written(t, "And mine?")
	ends()
	stepsOver(t, a)
	if n := waiting(); n != 0 || o.got("Never mind.") != "" {
		t.Errorf("%d still wait, and the one that was called off has %q", n, o.got("Never mind."))
	}
}

// How fast a model writes counts only when nothing else was written there: not beside a step, a chat, or a question of
// Chimera's own. A slower figure had the version of a model that's loaded lose against the other one (hydraModel).
func TestASpeedBesideOthersIsntTheModelsOwn(t *testing.T) {
	o, a := newLineOllama(t)
	o.speeds["Alone."], o.speeds["Beside."], o.speeds["Tell me a story."] = 60, 41, 42
	ask := func(words string) {
		t.Helper()
		if ev := a.runLocalPrompt(context.Background(), submitReq{Model: "big:q4", Messages: []ChatMessage{{Role: "user", Content: words}}, NeedCtx: 9000, NoShift: true}, "", func(genEvent) {}); ev.Type != "done" {
			t.Fatalf("%s: %+v", words, ev)
		}
	}
	ask("Alone.")
	if p := a.perf.Get("big:q4"); p.TokS != 60 || p.Runs != 1 {
		t.Fatalf("alone: %+v", p)
	}
	ends := o.hold("Tell me a story.")
	gen := o.chats(t, a, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	ask("Beside.")
	h := newHandedBack(t)
	o.speeds["One piece."] = 43
	if f := h.run(t, a, queueStep("one", "big:q4", 32768, "One piece.")); f.Error != "" {
		t.Fatalf("%+v", f)
	}
	ends()
	waitSaved(t, a, gen)
	if p := a.perf.Get("big:q4"); p.TokS != 60 || p.Runs != 1 {
		t.Errorf("after three at the same time it's taken for %v tokens a second", p.TokS)
	}
	ask("Alone.")
	if p := a.perf.Get("big:q4"); p.Runs != 2 {
		t.Errorf("alone again: %+v", p)
	}
}

// With tools a reply goes to Ollama in rounds (askOllama): there it's the same, and between two of them its model is in use.
func TestAReplyAtItsToolsKeepsItsModel(t *testing.T) {
	o, a := newLineOllama(t)
	q := a.ollama.queue
	loaded := []ollamaPS{{Name: "big:q4", Context: 131072, Size: 39e9}}
	gen := &generation{id: "g", status: "running", meta: genEvent{Local: true, Model: "big:q4"}}
	a.gens.mu.Lock()
	a.gens.gens["g"] = gen
	a.gens.mu.Unlock()
	at := func() (used, reply bool) {
		at := q.replies(loaded)
		q.mu.Lock()
		defer q.mu.Unlock()
		return q.atItLocked(loaded[0], at)
	}
	if used, reply := at(); !used || !reply {
		t.Error("between two rounds nobody seems to use it")
	}
	round := q.begin(context.Background(), &queuedAsk{model: "big:q4", window: 262144, reply: true}, "big:q4", nil)
	if used, _ := at(); used {
		t.Error("it stands in the line itself, and is taken for one that uses what's loaded")
	}
	q.over(context.Background(), round, 0)
	gen.standBy(true) // it waits for another computer
	if used, _ := at(); used {
		t.Error("it waits for something to be made, and holds the model")
	}
	gen.standBy(false)
	asked := func(ago time.Duration) {
		gen.mu.Lock()
		defer gen.mu.Unlock()
		if gen.ask = nil; ago > 0 {
			gen.ask = &openAsk{ask: Ask{Until: time.Now().Add(askWait - ago)}}
		}
	}
	asked(askedLong - 5*time.Second) // whoever is there answers in a moment, and the model is needed again
	if used, reply := at(); !used || !reply {
		t.Error("it has just asked its person something, and nobody seems to use the model")
	}
	asked(askedLong + time.Second)
	if used, _ := at(); used {
		t.Error("nobody has answered its question for a while, and it holds the model all the same")
	}
	asked(0)
	if used, reply := at(); !used || !reply {
		t.Error("it has its answer, and nobody seems to use the model")
	}
	gen.led = true // a run's own step
	if used, _ := at(); used {
		t.Error("a step is taken for a person's reply")
	}
	a.gens.mu.Lock()
	delete(a.gens.gens, "g")
	a.gens.mu.Unlock()

	spec := EngineSpec{ID: ollamaEngine + "big:q4", Name: "big:q4", Context: 131072, Ollama: &ollamaChatRun{Model: "big:q4"}}
	body := func(words string) map[string]any {
		return map[string]any{"messages": []map[string]any{{"role": "user", "content": words}}}
	}
	part, failed := a.engines.askOllama(context.Background(), spec, body("Alone."), func(string) {}, func(genEvent) {})
	if failed != nil || part.shared {
		t.Errorf("alone: %+v, %v", part, failed)
	}
	defer o.hold("Tell me a story.")()
	o.chats(t, a, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	if part, failed = a.engines.askOllama(context.Background(), spec, body("Beside."), func(string) {}, func(genEvent) {}); failed != nil || !part.shared {
		t.Errorf("beside another: %+v, %v", part, failed)
	}
}

// A reply whose answer is written, and that only waits till its pictures and 3D models are made, doesn't keep its model: a message for
// another one gets its turn meanwhile. (With the short wording the call itself waits for the first 15 minutes, and stands by as well.)
func TestAReplyThatWaitsForItsPicturesHoldsNoModel(t *testing.T) {
	o, a := newLineOllama(t)
	waitSaved(t, a, o.chats(t, a, "big:q4", "Tell me a story.")) // its model is loaded
	gen := &generation{id: "g", status: "running", meta: genEvent{Local: true, Model: "big:q4"}, subs: map[chan genEvent]struct{}{}}
	a.gens.mu.Lock()
	a.gens.gens["g"] = gen
	a.gens.mu.Unlock()
	defer func() { a.gens.mu.Lock(); delete(a.gens.gens, "g"); a.gens.mu.Unlock() }()
	h := newHandedBack(t)
	a.node.runStep(h.c, fromElsewhere("message", "big:q8", 32768, "What about mine?"))
	waitWithin(t, "it says that it waits", 5*time.Second, func() bool { return slices.Contains(h.said(), "Waits: a reply on Studio comes first") })
	job, over := &engineAssetJob{over: make(chan struct{})}, make(chan genEvent, 1)
	ea := &engineAssets{gen: gen, g: a.gens, jobs: []*engineAssetJob{job}}
	go func() { over <- ea.settle(context.Background(), genEvent{Type: "done"}) }()
	o.written(t, "What about mine?")
	if len(over) > 0 {
		t.Error("the reply was over before its pictures were made")
	}
	close(job.over)
	if <-over; a.gens.repliesWith("big:q4") != 1 {
		t.Error("they're made, and what came of it may still be mended, but nobody seems to use its model")
	}
	stepsOver(t, a)
}

// A run's step on this computer tells whoever shares the jobs out that it waits, and then that it has its first word.
func TestAStepOfARunSaysThatItWaits(t *testing.T) {
	o, a := newLineOllama(t)
	ends := o.hold("Tell me a story.")
	o.chats(t, a, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	run, err := a.newRun(runReq{Title: "A run", Phases: []RunPhase{{ID: "pieces", Name: "Pieces"}}})
	if err != nil {
		t.Fatal(err)
	}
	l := a.newHydraLead(run.ID, chatReq{}, "")
	var mu sync.Mutex
	var told []hydraTold
	ctx := context.WithValue(context.Background(), hydraEar{}, func(what hydraTold) {
		mu.Lock()
		defer mu.Unlock()
		if len(told) == 0 || told[len(told)-1] != what {
			told = append(told, what)
		}
		if what == hydraWaits {
			go ends()
		}
	})
	said, err := l.ask(ctx, hydraLane{model: "big:q8", here: true}, hydraPrompt{Phase: "pieces", Title: "One", Doing: "writing", Words: "One piece."})
	if err != nil || said.Text != "So be it." {
		t.Fatalf("%q, %v", said.Text, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []hydraTold{hydraAsked, hydraMoves, hydraWaits, hydraMoves, hydraSpoke}; !slices.Equal(told[:min(len(told), 5)], want) || told[len(told)-1] != hydraBack {
		t.Errorf("told %v, want %v and at the end %d", told, want, hydraBack)
	}
}

// A script's run (POST /api/runs) has the next step ready as well, and more than one under way, so the model they use was never
// free: a message for another one waited until the whole run was over. A step of one comes as a chat does, on its own computer
// straight to the Ollama there or round by the network's host, and it came as somebody's message from any other.
func TestNoStepOfAScriptsRunPassesAMessage(t *testing.T) {
	most := queueMost
	t.Cleanup(func() { queueMost = most })
	for _, way := range []string{"on this computer", "round by the host", "from another computer"} {
		t.Run(way, func(t *testing.T) {
			o, studio := newLineOllama(t)
			_, laptop := lineNet(t, studio, "")
			theirs := laptop
			if queueMost = most; way != "from another computer" { // its own steps are never given back, however long they wait
				theirs, queueMost = studio, 10*queueLook
			}
			run, err := theirs.newRun(runReq{Title: "A night's run", Phases: []RunPhase{{ID: "pieces", Name: "Pieces"}}})
			if err != nil {
				t.Fatal(err)
			}
			step := func(i int) (words string, ends func()) {
				words = fmt.Sprintf("Step %d.", i)
				ends = o.hold(words)
				if _, err := theirs.gens.Start(chatReq{Message: words, Model: "big:q4", Here: way == "on this computer", NoNotes: true, NoWeb: true, Step: &runStepReq{Run: run.ID, Phase: "pieces", Title: words}}); err != nil {
					t.Fatal(err)
				}
				return words, ends
			}
			words, ends := step(0)
			o.written(t, words)
			gen, err := laptop.gens.Start(chatReq{Message: "What about mine?", Model: "big:q8", Target: "studio", NoNotes: true, NoWeb: true})
			if err != nil {
				t.Fatal(err)
			}
			waitWithin(t, "the message waits outside", 5*time.Second, func() bool { return len(outsideOf(studio)) == 1 })
			passed := 0
			for i := 1; i <= 4 && o.got("What about mine?") == ""; i++ { // two at a time: the next one begins before the one before it is done
				words, next := step(i)
				time.Sleep(15 * queueLook)
				if o.got(words) != "" {
					passed++
				}
				ends()
				ends = next
				time.Sleep(15 * queueLook)
			}
			if passed > 0 {
				t.Errorf("%d steps of the run went in ahead of the message", passed)
			}
			o.free()
			waitSaved(t, laptop, gen)
			waitFor(t, "the run's steps", func() bool { return len(theirs.gens.ofRun(run.ID)) == 0 })
			s, err := theirs.sessions.Get(run.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, st := range longRunOf(s).Steps { // they waited, and that's all
				if st.Status != "done" {
					t.Errorf("%s is %s: %s", st.Title, st.Status, st.Error)
				}
			}
		})
	}
}

// A script's step that lets a message go first isn't given back for that, however long the one before it takes, or the message's answer.
// It was sent to that computer alone, so nobody else got it, and the run had lost it after 15 minutes.
func TestAScriptsStepThatStandsBackIsntLost(t *testing.T) {
	most := queueMost
	t.Cleanup(func() { queueMost = most })
	o, studio := newLineOllama(t)
	queueMost = 15 * queueLook
	_, laptop := lineNet(t, studio, "")
	run, err := laptop.newRun(runReq{Title: "A night's run", Phases: []RunPhase{{ID: "pieces", Name: "Pieces"}}})
	if err != nil {
		t.Fatal(err)
	}
	step := func(words string) *generation {
		gen, err := laptop.gens.Start(chatReq{Message: words, Model: "big:q4", Target: "studio", NoNotes: true, NoWeb: true, Step: &runStepReq{Run: run.ID, Phase: "pieces", Title: words}})
		if err != nil {
			t.Fatal(err)
		}
		return gen
	}
	ends, answer := o.hold("Step 1."), o.hold("What about mine?")
	step("Step 1.")
	o.written(t, "Step 1.")
	message, err := laptop.gens.Start(chatReq{Message: "What about mine?", Model: "big:q8", Target: "studio", NoNotes: true, NoWeb: true})
	if err != nil {
		t.Fatal(err)
	}
	waitWithin(t, "the message waits outside", 5*time.Second, func() bool { return len(outsideOf(studio)) == 1 })
	second := step("Step 2.") // two at a time
	waitWithin(t, "the second step lets it go first", 5*time.Second, func() bool {
		second.mu.Lock()
		defer second.mu.Unlock()
		return second.statusMsg == "Waits: a reply on Studio comes first"
	})
	time.Sleep(2 * queueMost)
	ends()
	o.written(t, "What about mine?")
	time.Sleep(2 * queueMost)
	answer()
	for what, gen := range map[string]*generation{"the message": message, "the second step": second} {
		if _, m := whenKept(t, laptop, gen); m.Content != "So be it." {
			t.Errorf("%s: %q, %q", what, m.Content, m.Error)
		}
	}
}

// The 15 minutes of a run's step are those in which something else than a message shuts it out. What it waited before that isn't
// among them.
func TestHowLongAStepMayBeShutOut(t *testing.T) {
	most := queueMost
	t.Cleanup(func() { queueMost = most })
	o, a := newLineOllama(t)
	queueMost = 40 * queueLook
	waitSaved(t, a, o.chats(t, a, "big:q4", "Tell me a story.")) // it's loaded, and nobody is at it any more
	q, ctx := a.ollama.queue, context.Background()
	q.mu.Lock()
	q.outside = append(q.outside, &queuedAsk{model: "big:q8", window: 32768, person: true})
	q.mu.Unlock()
	back := make(chan *queuedAsk, 1)
	go func() {
		back <- q.turn(ctx, queueTurn{model: "big:q4", window: 131072, step: true, led: true, says: func(bool) {}})
	}()
	time.Sleep(queueMost + 10*queueLook)
	own := q.begin(ctx, &queuedAsk{model: "big:q8", window: 32768, reply: true}, "big:q8", nil) // somebody here asks for the other one, and stands in the line
	select {
	case <-back:
		t.Error("it's back as soon as somebody else shuts it out")
	case <-time.After(5 * queueLook):
		select {
		case place := <-back:
			if place != nil {
				t.Error("it went in ahead of somebody who stands in the line")
			}
		case <-time.After(10 * time.Second):
			t.Error("it's never given back")
		}
	}
	q.over(ctx, own, 0)
}

// Nor does one slip in as the message goes to Ollama, where it still has to get its model: that one would stand in the line for as long
// as steps go straight into the model that's there.
func TestNoStepSlipsInAsAMessageGoesToOllama(t *testing.T) {
	o, a := newLineOllama(t)
	waitSaved(t, a, o.chats(t, a, "big:q4", "Tell me a story.")) // it's loaded, and nobody is at it any more
	q, ctx := a.ollama.queue, context.Background()
	message := q.begin(ctx, q.turn(ctx, queueTurn{model: "big:q8", window: 32768, step: true, person: true}), "big:q8", nil)
	for _, x := range []queueTurn{{led: true}, {led: true, step: true}} {
		x.model, x.window = "big:q4", 131072
		said, in := make(chan bool, 9), make(chan *queuedAsk, 1)
		x.says = func(waits bool) { said <- waits }
		go func() { in <- q.turn(ctx, x) }()
		select {
		case <-in:
			t.Errorf("one went in ahead of it (a script's: %v)", !x.step)
			continue
		case <-said:
		}
		q.answers(message) // it has its model
		select {
		case step := <-in:
			q.over(ctx, step, 0)
		case <-time.After(5 * time.Second):
			t.Fatalf("one waits on (a script's: %v)", !x.step)
		}
		q.mu.Lock()
		message.got = false
		q.mu.Unlock()
	}
	q.answers(message)
	q.over(ctx, message, 0)
}
