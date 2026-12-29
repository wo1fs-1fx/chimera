package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Several replies side by side (engine_places.go), as other computers ask for them: a step that's written from its start again, whose
// words the host takes back, and the room that's kept for one.

// placesNetwork is a network of three: whoever asks, a host, and a computer that lends an engine whose server has so many places.
func placesNetwork(t *testing.T, places int, edit func(*EngineSpec)) (asks, lends *App, log string) {
	t.Helper()
	hub := helperTestHub(t)
	srv := httptest.NewServer(hub.routes())
	t.Cleanup(srv.Close)
	asks = NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	asks.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner = srv.URL, "tok-a", "Mac Studio", "Alex"
	})
	lends, log = placesApp(t, places, places, edit)
	lends.ollama = NewOllamaMonitor(lends, newThinkOllama(t).srv.URL)
	lends.sysMu.Lock()
	lends.sys = roomySys
	lends.sysMu.Unlock()
	lends.ollama.check()
	lends.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner = srv.URL, "tok-w", "a gaming laptop", "Alex"
	})
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Mac Studio", Owner: "Alex", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "a gaming laptop", Owner: "Alex", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go lends.node.membershipLoop()
	t.Cleanup(func() { lends.quitOnce.Do(func() { close(lends.quit) }) })
	if err := lends.node.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lends.node.Disconnect("now") })
	waitUntil(t, "the host to hear of the engine", func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		d := hub.st.Devices["w"]
		return d.lending && hasModel(d.models, "many") && d.slots == places
	})
	return asks, lends, log
}

// Two chats of another computer's go side by side on an engine, and one writes more than there's room for. It's written anew once the
// other is done, and its chat has it whole. With an older host, which can't take back words, it ends where its room did.
func TestAChatForAnotherComputersEngineIsWrittenAnew(t *testing.T) {
	for _, older := range []bool{false, true} {
		t.Run(fmt.Sprintf("an older host: %v", older), func(t *testing.T) {
			if older {
				was := chimeraCan
				chimeraCan = slices.DeleteFunc(slices.Clone(was), func(s string) bool { return s == canAnew })
				t.Cleanup(func() { chimeraCan = was })
			}
			asks, _, log := placesNetwork(t, 2, func(s *EngineSpec) { s.Context = 65536 })
			chat := func(words string) *generation {
				t.Helper()
				gen, err := asks.gens.Start(chatReq{Message: words, Model: "many", Target: "w", Thinking: "off"})
				if err != nil {
					t.Fatal(err)
				}
				return gen
			}
			end := filepath.Join(t.TempDir(), "end")
			// The first has 44,000 tokens kept: two thirds of that is there to read.
			first := chat(strings.Repeat("All work and no play makes a long chat. ", 2000) + "until " + end)
			waitUntil(t, "the first to write", func() bool { return countEvents(placesLog(t, log), "begin") == 1 })
			long := chat("write 30000 every 0 slowly 100") // so that its words have gone out
			var mu sync.Mutex
			var again []genEvent // begun anew, and who has it
			_, ch := long.Subscribe()
			go func() {
				for ev := range ch {
					if mu.Lock(); ev.Type == "requeued" || ev.Type == "assigned" {
						again = append(again, ev)
					}
					mu.Unlock()
				}
			}()
			said := statusesOf(long)
			waitUntil(t, "the second to come to the end of its room", func() bool {
				long.mu.Lock()
				defer long.mu.Unlock()
				return long.final != nil || strings.Contains(said(), "Waiting for the other replies on Many, which have the rest of its window: this step is written anew after them…")
			})
			os.WriteFile(end, nil, 0o644)
			if r := savedReply(t, asks, first); r.Status != "" || r.Cut {
				t.Errorf("the first: %q %q, cut %v", r.Status, r.Error, r.Cut)
			}
			r := savedReply(t, asks, long)
			pieces := strings.Fields(r.Content)
			for i, p := range pieces {
				if p != fmt.Sprint("w", i) {
					t.Fatalf("its %dth piece is %q", i, p)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if older {
				if !r.Cut || len(pieces) < 10000 || len(pieces) >= 30000 || strings.Contains(said(), "anew") {
					t.Errorf("with an older host: cut %v, %d pieces, note %q; it said %s", r.Cut, len(pieces), r.Note, said())
				}
				return
			}
			if r.Status != "" || r.Cut || len(pieces) != 30000 || r.Note != "" || r.Device != "a gaming laptop" {
				t.Errorf("written anew: %q %q, cut %v, %d pieces on %q, note %q; it said %s", r.Status, r.Error, r.Cut, len(pieces), r.Device, r.Note, said())
			}
			n := len(again)
			if n < 2 || again[n-2].Type != "requeued" || again[n-2].Device != "w" || again[n-1].Type != "assigned" || again[n-1].Device != "w" || again[n-1].Model != "many" {
				t.Errorf("its chat heard %+v; it said %s", again, said())
			}
			if l := placesLog(t, log); countEvents(l, "begin") != 3 || countEvents(l, "start") != 1 || mostAtOnce(l) != 2 {
				t.Errorf("%d began, %d starts, %d at once", countEvents(l, "begin"), countEvents(l, "start"), mostAtOnce(l))
			}
		})
	}
}

// Words that are taken back stay gone, and those that come instead stand there once, whatever the line does meanwhile.
func TestWordsTakenBackStayGone(t *testing.T) {
	r := newHandInRig(t)
	sub := make(chan hubEvent, 200)
	r.step.subs = map[chan hubEvent]struct{}{sub: {}}
	r.step.RunModel = "many"
	var n atomic.Int32
	r.line = func(w http.ResponseWriter, req *http.Request, on http.Handler) {
		if n.Add(1)%3 != 0 { // two in three reach the hub, and nothing comes back
			on.ServeHTTP(httptest.NewRecorder(), req)
			dropLine(w)
			return
		}
		on.ServeHTTP(w, req)
	}
	r.out.startOver() // nothing has been said yet
	r.out.post()
	for i, w := range strings.SplitAfter("This is the first try, and nobody is to read it. ", " ") {
		r.out.add(w, "hm ")
		if i%2 == 0 {
			r.out.post()
		}
	}
	r.out.startOver()
	if !r.out.waiting() {
		t.Error("the hub isn't to hear of it")
	}
	want, wantT := "", ""
	for i, w := range strings.SplitAfter("This is the second, a word longer than the first, and it's what counts. ", " ") {
		if want, wantT = want+w, wantT+"so "; i == 0 {
			r.out.add(w, "so ")
		} else {
			r.out.add(w, "so ")
			r.out.post()
		}
	}
	if err := r.c.handIn("s1", ChatStats{EvalCount: 12}, nil, r.out); err != nil {
		if _, _, status := r.has(); status != "done" {
			t.Errorf("handing it in: %v", err)
		}
	}
	if got, gotT, status := r.has(); got != want || gotT != wantT || status != "done" {
		t.Errorf("the hub has\n%q\n%q (%s), want\n%q\n%q", got, gotT, status, want, wantT)
	}
	// Whoever asked has the same, going by what they were told.
	got, gotT, anew := "", "", 0
	for len(sub) > 0 {
		switch ev := <-sub; ev.Type {
		case "delta":
			got, gotT = got+ev.Content, gotT+ev.Thinking
		case "requeued":
			if got+gotT == "" || ev.Device != "dev2" {
				t.Errorf("with %q: %+v", got, ev)
			}
			got, gotT = "", ""
			anew++
			if next := <-sub; next.Type != "assigned" || next.Device != "dev2" || next.Model != "many" {
				t.Errorf("after that they hear %+v", next)
			}
		}
	}
	if got != want || gotT != wantT || anew < 1 {
		t.Errorf("they have\n%q\n%q, begun anew %d times", got, gotT, anew)
	}

	// Words that were on their way as the step was begun anew aren't its any more, whether they came or not.
	for _, comes := range []bool{true, false} {
		r := newHandInRig(t)
		r.out.add("Half of the first try", "")
		r.line = func(w http.ResponseWriter, req *http.Request, on http.Handler) {
			r.mu.Lock()
			r.line = nil
			r.mu.Unlock()
			on.ServeHTTP(httptest.NewRecorder(), req)
			r.out.startOver()
			r.out.add("The second try", "")
			if !comes {
				dropLine(w)
				return
			}
			fmt.Fprint(w, `{"cancel":false}`)
		}
		r.out.post()
		r.out.add(", whole.", "")
		if err := r.c.handIn("s1", ChatStats{}, nil, r.out); err != nil {
			t.Error(err)
		}
		if got, _, _ := r.has(); got != "The second try, whole." {
			t.Errorf("its answer came %v: the hub has %q", comes, got)
		}
	}
}

// What's kept for a step's answer is what its asker counted on: the window it asked for, less what there is to read, or what a job
// with tools says, whose window has room for its next turns as well. An older host says only how big the window is, and can't take
// back a word: there it's all of that.
func TestWhatIsKeptForAStep(t *testing.T) {
	h, d := helperTestHub(t), &hubDevice{ID: "w", Name: "a gaming laptop", models: []ModelInfo{{Name: "many", CtxMax: 131072, Engine: true}}}
	words := []ChatMessage{{Role: "user", Content: strings.Repeat("a", 6000-3*64)}} // 2,000 tokens
	for _, c := range []struct{ need, says, want, window int }{{20432, 0, 18432, 32768}, {90000, 16384, 16384, 131072}, {1500, 0, 0, 8192}, {0, 0, 0, 8192}} {
		if a := h.assignmentFor(&hubStep{ID: "s", RunModel: "many", NeedCtx: c.need, Answer: c.says, Messages: words}, d); a.Answer != c.want || a.NumCtx != c.window {
			t.Errorf("a window of %d, %d for the answer: it's told %d of %d", c.need, c.says, a.Answer, a.NumCtx)
		}
	}
	h.st.Devices["w"] = lender("w", "a gaming laptop", "Alex", ModelInfo{Name: "many", CtxMax: 131072, Engine: true, Caps: []string{"completion"}})
	if st, rr := submitStep(t, h, &hubDevice{ID: "a", Name: "Mac Studio", Owner: "Alex"}, `{"model":"many","messages":[{"role":"user","content":"hi"}],"need_ctx":90000,"answer":16384}`); rr.Code != 200 || st.Answer != 16384 {
		t.Errorf("the host took it as %+v (%d %s)", st, rr.Code, rr.Body)
	}

	a, _ := placesApp(t, 2, 2, nil)
	step := &Assignment{Messages: words, NumCtx: 32768, Answer: 18432, Options: map[string]any{"num_predict": 40000.0}}
	if run, _ := a.node.engineRunFor("many", step); !run.Stays || run.Answer != 40000 || run.MaxTokens != 40000 {
		t.Errorf("a host nobody has heard of yet: %+v", run)
	}
	step.Options = nil
	if run, _ := a.node.engineRunFor("many", step); !run.Stays || run.Answer != 32768-2000 {
		t.Errorf("an older host: %+v", run)
	}
	a.node.snap = &NetSnapshot{Network: NetInfo{Can: chimeraCan}}
	if run, _ := a.node.engineRunFor("many", step); run.Stays || run.Answer != 18432 || run.Window != 32768 {
		t.Errorf("a host of today: %+v", run)
	}
}
