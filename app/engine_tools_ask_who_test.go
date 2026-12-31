package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// askBench is a network of made-up computers that answer questions, each in its own way.
type askBench struct {
	mu      sync.Mutex
	ds      []DeviceView
	does    map[string]func(ctx context.Context, r submitReq, say func(genEvent)) genEvent // by a computer's id; none: it answers at once
	got     []askGot
	now     map[string]int // questions each has now, and the most it had at a time
	most    map[string]int
	stopped int
	run     map[string]time.Duration // a computer that's at somebody else's run is always seen busy: a question gets its turn after so long (none: never)
}

type askGot struct {
	submitReq
	at time.Time
}

// newAskBench has an app ask these computers, and the times it goes by be short: a second is a hundredth of one.
func newAskBench(t *testing.T, a *App, ds ...DeviceView) *askBench {
	t.Helper()
	b := &askBench{ds: ds, does: map[string]func(context.Context, submitReq, func(genEvent)) genEvent{}, now: map[string]int{}, most: map[string]int{}, run: map[string]time.Duration{}}
	run, lend, silent, rate, none := askRunPrompt, jobLenders, jobSilent, jobReadRate, jobsNoneFor
	was := []time.Duration{askTime, askTicks, askNet, askStands, askMulls, askLetsGo}
	askTime, askTicks, askNet, askStands, askMulls, askLetsGo = 6*time.Second, 10*time.Millisecond, 30*time.Millisecond, 200*time.Millisecond, 2400*time.Millisecond, 300*time.Millisecond
	jobSilent, jobReadRate, jobsNoneFor = time.Second, 100_000, 900*time.Millisecond
	jobLenders = func(*App) []DeviceView {
		b.mu.Lock()
		defer b.mu.Unlock()
		out := slices.Clone(b.ds)
		for i := range out {
			out[i].Busy += b.now[out[i].ID]
		}
		return out
	}
	askRunPrompt = func(_ *App, ctx context.Context, r submitReq, emit func(genEvent)) genEvent {
		b.mu.Lock()
		b.got = append(b.got, askGot{r, time.Now()})
		b.now[r.Target]++
		b.most[r.Target] = max(b.most[r.Target], b.now[r.Target])
		does := b.does[r.Target]
		on := slices.IndexFunc(b.ds, func(d DeviceView) bool { return d.ID == r.Target })
		var d DeviceView
		if on >= 0 {
			d = b.ds[on]
		}
		b.mu.Unlock()
		defer func() {
			b.mu.Lock()
			b.now[r.Target]--
			if ctx.Err() != nil {
				b.stopped++
			}
			b.mu.Unlock()
		}()
		if on < 0 {
			return genEvent{Type: "error", Error: "No device is lending a model right now."}
		}
		for came := time.Now(); !b.gives(r.Target, came); time.Sleep(2 * time.Millisecond) { // in line at the network's host
			if ctx.Err() != nil {
				return genEvent{Type: "cancelled"}
			}
		}
		emit(genEvent{Type: "assigned", DeviceName: d.Name, Owner: d.Owner, Model: r.Model})
		if does == nil {
			does = answersAfter(0)
		}
		return does(ctx, r, emit)
	}
	t.Cleanup(func() {
		askRunPrompt, jobLenders, jobSilent, jobReadRate, jobsNoneFor = run, lend, silent, rate, none
		askTime, askTicks, askNet, askStands, askMulls, askLetsGo = was[0], was[1], was[2], was[3], was[4], was[5]
	})
	return b
}

// gives is whether the network's host gives a question that came then to a computer: once somebody else's steps leave it a place, or
// after the step of a run that was there.
func (b *askBench) gives(id string, came time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := slices.IndexFunc(b.ds, func(d DeviceView) bool { return d.ID == id })
	turn, run := b.run[id]
	return i < 0 || b.ds[i].Busy < max(b.ds[i].Slots, 1) || run && time.Since(came) > turn
}

// benchAsker is an app in a network whose other computers a bench makes up.
type benchAsker struct {
	*App
	t *testing.T
}

func newBenchAsker(t *testing.T) benchAsker {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner = "http://127.0.0.1:1", "tok", "Studio", "Sam"
	})
	return benchAsker{a, t}
}

// asks has a model put questions to the others in one step, each as askTask gives it, after the person said this.
func (a benchAsker) asks(said string, tasks ...string) []ToolCall {
	a.t.Helper()
	var calls []string
	for _, task := range tasks {
		calls = append(calls, "ask_computer", task)
	}
	return runStep(&toolSet{app: a.App, engine: "x", set: toolSetVersion, short: true, asked: said}, stepCalls(calls...))
}

// answersAfter is a computer that answers after so long: what it was asked, and that it's done.
func answersAfter(d time.Duration) func(context.Context, submitReq, func(genEvent)) genEvent {
	return func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
		say(genEvent{Type: "delta", Content: "About "})
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return genEvent{Type: "cancelled"}
		}
		say(genEvent{Type: "delta", Content: r.Messages[1].Content + ": done."})
		return genEvent{Type: "done", Tokens: 9, TokPerSec: 30}
	}
}

// saysNothing is a computer that has a question and never says a word of it.
func saysNothing(ctx context.Context, _ submitReq, _ func(genEvent)) genEvent {
	<-ctx.Done()
	return genEvent{Type: "cancelled"}
}

func (b *askBench) asked() (out []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, g := range b.got {
		out = append(out, g.Messages[1].Content+" → "+g.Target+" "+g.Model)
	}
	return out
}

// readyModel is a model that's loaded and writes fast.
func readyModel(name string, params, speed float64) ModelInfo {
	return ModelInfo{Name: name, ParamsB: params, TokS: speed, Loaded: true, CtxMax: 65536, Caps: []string{"completion", "thinking"}}
}

// noSecs is a text without how many seconds something took, which goes by how busy this computer is.
func noSecs(s string) string { return secsRe.ReplaceAllString(s, "N s") }

var secsRe = regexp.MustCompile(`\b\d+ s\b`)

func askTask(task string, more ...string) string {
	return fmt.Sprintf(`{"task":%q%s}`, task, strings.Join(append([]string{""}, more...), ","))
}

// steps is a step's questions as a model writes them.
func askStep(calls ...string) toolsReply {
	var all []string
	for _, c := range calls {
		all = append(all, "ask_computer", c)
	}
	return callsTool(all...)
}

// toolsSaid is what the calls of the newest step gave, as the model gets it.
func toolsSaid(req map[string]any) (out []string) {
	msgs := msgsOf(req)
	for i := len(msgs) - 1; i >= 0 && msgs[i]["role"] == "tool"; i-- {
		out = append([]string{msgs[i]["content"].(string)}, out...)
	}
	return out
}

// Three questions of one step for three computers that take two seconds each are answered in a little over two. The model gets
// the answers in the order it asked, whoever was first, and the line under the reply names all that are at work.
func TestQuestionsOfOneStepGoAtTheSameTime(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := reachApp(t, o, nil)
	b := newAskBench(t, a, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)), pc("t", "Tower", readyModel("m:30b", 30, 30)))
	b.does["a"], b.does["l"], b.does["t"] = answersAfter(2*time.Second), answersAfter(1900*time.Millisecond), answersAfter(1800*time.Millisecond)
	o.next(askStep(askTask("the rules"), askTask("the story"), askTask("the names")), toolsSay("All three are in."))
	gen, err := a.gens.Start(chatReq{Message: "Have one agent do the rules, one the story and one the names.", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true})
	if err != nil {
		t.Fatal(err)
	}
	_, events := gen.Subscribe()
	var said []string
	open, most := map[int]bool{}, 0
	for ev := range events {
		switch ev.Type {
		case "status":
			said = append(said, ev.Reason)
		case "asking":
			open[ev.Asking.ID] = !ev.Asking.Over
			n := 0
			for _, is := range open {
				if is {
					n++
				}
			}
			most = max(most, n)
		}
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	m := s.Messages[len(s.Messages)-1]
	if len(m.Rounds) != 1 || len(m.Rounds[0].Calls) != 3 {
		t.Fatalf("%s", mustJSON(m.Rounds))
	}
	first, last := b.got[0].at, b.got[len(b.got)-1].at
	if len(b.got) != 3 || last.Sub(first) > 1500*time.Millisecond || len(b.most) != 3 || b.most["a"]+b.most["l"]+b.most["t"] != 3 {
		t.Errorf("asked %v, the last one %s after the first", b.asked(), last.Sub(first))
	}
	reqs, _, _ := o.got()
	got := toolsSaid(reqs[1])
	for i, task := range []string{"the rules", "the story", "the names"} {
		c := m.Rounds[0].Calls[i]
		if !strings.Contains(c.Result, "About "+task+": done.") || c.Error || c.Secs < 1.7 || c.Secs > 5 || !strings.HasSuffix(got[i], c.Result) {
			t.Errorf("answer %d (%.1f s): %s\nthe model got: %s", i+1, c.Secs, c.Result, got[i])
		}
	}
	if most != 3 || len(open) != 3 || slices.ContainsFunc([]int{1, 2, 3}, func(n int) bool { return open[n] }) {
		t.Errorf("the page heard of %d open at once, and at the end %v", most, open)
	}
	if !slices.Contains(said, "Waiting for three computers: Attic, Loft and Tower…") {
		t.Errorf("the line under the reply said %q", said)
	}
}

// The same question twice in a step, or once more in the next one, isn't asked again: what came of it is there. With another
// wording it is, and so is one that the person wants asked several times.
func TestTheSameQuestionIsAskedOnce(t *testing.T) {
	o := newToolsOllama(t)
	a, send := reachApp(t, o, nil)
	b := newAskBench(t, a, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)))
	o.next(askStep(askTask("the rules"), askTask("the rules"), askTask("the story")), askStep(askTask("the rules"), askTask("the rules, shorter")), toolsSay("Done."))
	_, m := send(chatReq{Message: "Have a team do it.", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true})
	asked := b.asked()
	for i := range asked {
		asked[i], _, _ = strings.Cut(asked[i], " →")
	}
	if slices.Sort(asked); !slices.Equal(asked, []string{"the rules", "the rules, shorter", "the story"}) {
		t.Errorf("asked %v", asked)
	}
	for _, c := range []ToolCall{m.Rounds[0].Calls[1], m.Rounds[1].Calls[0]} {
		if !c.Error || !strings.HasPrefix(c.Result, "Not run: you made this very call before in this reply, and it's done: what it gave is above.") {
			t.Errorf("the same once more: %s", c.Result)
		}
	}
	b.got = nil
	o.next(askStep(askTask("the rules")), askStep(askTask("the rules")), toolsSay("Done."))
	send(chatReq{Message: "Ask for the rules two times and compare what comes back.", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true})
	if len(b.got) != 2 {
		t.Errorf("two times wanted: asked %v", b.asked())
	}
}

// How long it has been stands behind that line, and whoever is done isn't in it any more.
func TestWhatTheLineSaysOfThoseAtWork(t *testing.T) {
	r := &askRound{me: "Sam", open: true, began: time.Now().Add(-43 * time.Second)}
	at := func(name, owner, ran string) *askOne {
		return &askOne{runs: true, ran: ran, at: askSeat{d: DeviceView{ID: name, Name: name, Owner: owner}}}
	}
	attic, loft, tower, waits := at("Attic", "Sam", "m:30b"), at("Loft", "Sam", ""), at("Tower", "Robin", "m:30b"), &askOne{waits: true}
	lines := at("Loft", "Sam", "")
	lines.at.starts = 60
	for _, c := range []struct {
		asks []*askOne
		want string
	}{
		{[]*askOne{attic, loft, tower}, "Waiting for three computers: Attic, Loft and Robin's Tower… 40 s"},
		{[]*askOne{attic, tower, {}}, "Waiting for two computers: Attic and Robin's Tower… 40 s"},
		{[]*askOne{attic, waits}, "Waiting for Attic's m:30b to answer, with one more to ask… 40 s"},
		{[]*askOne{attic, attic}, "Waiting for Attic to answer two questions… 40 s"},
		{[]*askOne{{}, loft}, "Handing the job to Loft… 40 s"},
		{[]*askOne{lines}, "Waiting for a turn at Loft… 40 s"},
		{[]*askOne{waits}, "Waiting for a computer that's free… 40 s"},
		{[]*askOne{{}}, ""},
	} {
		if r.asks = c.asks; r.lineLocked() != c.want {
			t.Errorf("it says %q, not %q", r.lineLocked(), c.want)
		}
	}
	r.asks, r.began = []*askOne{attic}, time.Now().Add(-119*time.Second)
	if got := r.lineLocked(); got != "Waiting for Attic's m:30b to answer… 1 min" {
		t.Errorf("after two minutes, nearly: %q", got)
	}
}

// One that never answers holds up nobody but itself: the others are asked and answer meanwhile. With another computer free the
// question goes there. With none the model is told who didn't answer, after how long, and what to do now.
func TestAComputerThatNeverAnswersHoldsUpOnlyItself(t *testing.T) {
	o := newToolsOllama(t)
	a, send := reachApp(t, o, nil)
	b := newAskBench(t, a, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)), pc("t", "Tower", readyModel("m:30b", 30, 30)))
	b.does["a"], b.does["l"], b.does["t"] = saysNothing, answersAfter(3*time.Second), answersAfter(300*time.Millisecond)
	o.next(askStep(askTask("the rules"), askTask("the story"), askTask("the names")), toolsSay("All three are in."))
	_, m := send(chatReq{Message: "Have a team do it.", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true})
	c := m.Rounds[0].Calls
	if c[1].Error || c[2].Error || c[2].Secs > 2.5 || c[0].Error || !strings.HasPrefix(noSecs(c[0].Result), "[Chimera: m:30b on Attic didn't say a word (N s). So it went to the one below.]\nThe answer from m:30b on Tower") {
		t.Errorf("with one free: %s", mustJSON(c))
	}
	asked := b.asked()
	if slices.Sort(asked[:3]); !slices.Equal(asked, []string{"the names → t m:30b", "the rules → a m:30b", "the story → l m:30b", "the rules → t m:30b"}) {
		t.Errorf("asked %v", asked)
	}

	// Alone, and for the rest of the reply it's the last to be asked.
	b.mu.Lock()
	b.ds, b.got = b.ds[:2], nil
	b.mu.Unlock()
	b.does["l"] = answersAfter(300 * time.Millisecond)
	o.next(askStep(askTask("the rules", `"computer":"Attic"`)), askStep(askTask("the story")), toolsSay("One is in."))
	_, m = send(chatReq{Message: "Ask Attic for the rules.", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true})
	r := m.Rounds[0].Calls[0]
	if want := "No answer. m:30b on Attic didn't say a word (N s). The person asked for it by name, so tell them it didn't answer. Another computer can still do this part: ask again and leave the name out."; !r.Error || noSecs(r.Result) != want {
		t.Errorf("the one asked for by name: %q", r.Result)
	}
	if noSecs(r.Shown) != "Asked Attic's m:30b: no answer in N s" {
		t.Errorf("the page says %q", r.Shown)
	}
	if want := []string{"the rules → a m:30b", "the story → l m:30b"}; !slices.Equal(b.asked(), want) {
		t.Errorf("then asked %v", b.asked())
	}
}

// What comes back from one that thought itself out, broke off, or was still writing when its time was up.
func TestWhatBecameOfAQuestionIsSaid(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner = "http://127.0.0.1:1", "tok", "Studio", "Sam"
	})
	b := newAskBench(t, a, pc("a", "Attic", readyModel("m:30b", 30, 50)))
	askTime = 1500 * time.Millisecond
	ts := func() *toolSet { return &toolSet{app: a, engine: "x", set: toolSetVersion, short: true} }
	thinks := func(ctx context.Context, _ submitReq, say func(genEvent)) genEvent {
		say(genEvent{Type: "delta", Thinking: strings.Repeat("Let me see. ", 40)})
		return genEvent{Type: "done", Tokens: 120, DoneReason: "length"}
	}
	for name, c := range map[string]struct {
		does func(context.Context, submitReq, func(genEvent)) genEvent
		want []string
		bad  bool
	}{
		"it only thought": {thinks, []string{"No answer. m:30b on Attic only thought, and wrote no answer (N s). No other computer is free to try it. Do this part yourself, and tell the person that you did."}, true},
		"it broke off": {func(context.Context, submitReq, func(genEvent)) genEvent {
			return genEvent{Type: "error", Error: "Attic: model requires more system memory."}
		}, []string{"No answer. m:30b on Attic couldn't do it: Attic: model requires more system memory (N s)."}, true},
		"it broke off halfway": {func(_ context.Context, _ submitReq, say func(genEvent)) genEvent {
			say(genEvent{Type: "delta", Content: strings.Repeat("A rule for every card, and a card for every rule.\n", 12) + "And th"})
			return genEvent{Type: "error", Error: "Attic went offline."}
		}, []string{"The answer from m:30b on Attic, cut off there: Attic went offline:\nA rule for every card", "a card for every rule." + askedSays}, false},
		"nothing at all": {func(context.Context, submitReq, func(genEvent)) genEvent { return genEvent{Type: "done"} }, []string{"m:30b on Attic ended without writing anything (N s)."}, true},
		"its time was up": {func(ctx context.Context, _ submitReq, say func(genEvent)) genEvent {
			say(genEvent{Type: "delta", Content: strings.Repeat("A rule for every card, and a card for every rule.\n", 12) + "And th"})
			return saysNothing(ctx, submitReq{}, nil)
		}, []string{"The answer from m:30b on Attic, cut off, since its 2 seconds were up:\nA rule for every card", "a card for every rule." + askedSays}, false},
		"its room was full": {func(_ context.Context, _ submitReq, say func(genEvent)) genEvent {
			say(genEvent{Type: "delta", Content: "One, two, th"})
			return genEvent{Type: "done", Tokens: 9, DoneReason: "length"}
		}, []string{"The answer from m:30b on Attic (9 tokens), cut off at its length limit:\nOne, two, th"}, false},
	} {
		b.does["a"] = c.does
		res, _, bad := toolCall(t, ts(), "ask_computer", askTask("the rules"))
		for _, want := range c.want {
			if bad != c.bad || !strings.Contains(noSecs(res), want) {
				t.Errorf("%s (%v): %s", name, bad, res)
			}
		}
	}
	// Asked with room for an answer, no more thinking than it can help, and an end where that's full.
	g := b.got[0]
	if g.Think != "off" || !g.NoShift || g.Answer != jobRoom || g.NeedCtx < jobRoom || g.Options["num_predict"] != jobRoom || g.Target != "a" || !g.NotHere {
		t.Errorf("asked with %+v", g.submitReq)
	}
	// Nobody free: said so, with nobody asked.
	b.ds[0].Busy = 1
	if res, shown, bad := toolCall(t, ts(), "ask_computer", askTask("the rules")); !bad || !strings.HasPrefix(res, "Nobody was asked: no other computer came free in 2 seconds.") || shown != "Couldn't ask another computer: none was free" {
		t.Errorf("busy all the time: %q, %q", res, shown)
	}
}

// A question goes on to another computer when its own can't begin, only thinks, or breaks off, and the model hears of it. When it's
// the way to the network that's broken nobody else is tried.
func TestAQuestionGoesOnToAnotherComputer(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner = "http://127.0.0.1:1", "tok", "Studio", "Sam"
	})
	b := newAskBench(t, a, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)))
	askMulls = 300 * time.Millisecond
	once := func(ev genEvent) func(context.Context, submitReq, func(genEvent)) genEvent {
		return func(context.Context, submitReq, func(genEvent)) genEvent { return ev }
	}
	const both = "the rules → a m:30b, the rules → l m:30b"
	for name, c := range map[string]struct {
		does func(context.Context, submitReq, func(genEvent)) genEvent
		want string
		who  string
	}{
		"its own person comes first": {func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
			say(genEvent{Type: "status", Reason: stepWaits + "a reply on Attic comes first"})
			return saysNothing(ctx, r, say)
		}, "[Chimera: m:30b on Attic couldn't begin: a reply on Attic comes first (N s). So it went to the one below.]\nThe answer from m:30b on Loft", both},
		"it only thinks": {func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
			say(genEvent{Type: "delta", Thinking: "Let me see."})
			return saysNothing(ctx, r, say)
		}, "[Chimera: m:30b on Attic only thought, and wrote no answer (N s). So it went to the one below.]\nThe answer from m:30b on Loft", both},
		"it breaks off":        {once(genEvent{Type: "error", Error: "Attic: out of memory"}), "[Chimera: m:30b on Attic couldn't do it: Attic: out of memory (N s). So it went to the one below.]\nThe answer from m:30b on Loft", both},
		"somebody stops it":    {once(genEvent{Type: "cancelled"}), "[Chimera: m:30b on Attic was stopped there (N s). So it went to the one below.]\nThe answer from m:30b on Loft", both},
		"it's lost on the way": {once(genEvent{Type: "error", Error: stepLost}), "No answer.", "the rules → a m:30b, the rules → a m:30b, the rules → a m:30b"},
	} {
		b.got, b.does["a"] = nil, c.does
		res, _, _ := toolCall(t, &toolSet{app: a, engine: "x", set: toolSetVersion, short: true}, "ask_computer", askTask("the rules"))
		if !strings.HasPrefix(noSecs(res), c.want) || strings.Join(b.asked(), ", ") != c.who {
			t.Errorf("%s: asked %v: %s", name, b.asked(), res)
		}
	}
	// What there was of an answer counts when the other one says nothing.
	b.does["a"], b.does["l"] = func(_ context.Context, _ submitReq, say func(genEvent)) genEvent {
		say(genEvent{Type: "delta", Content: strings.Repeat("A rule for every card, and a card for every rule.\n", 12)})
		return genEvent{Type: "error", Error: "Attic went offline."}
	}, once(genEvent{Type: "done"})
	if res, _, bad := toolCall(t, &toolSet{app: a, engine: "x", set: toolSetVersion, short: true}, "ask_computer", askTask("the rules")); bad ||
		!strings.HasPrefix(noSecs(res), "[Chimera: m:30b on Loft ended without writing anything (N s). So it went to the one below.]\nThe answer from m:30b on Attic, cut off there: Attic went offline:\nA rule for every card") {
		t.Errorf("half an answer and none: %s", res)
	}
	b.does["l"] = nil
	run := askRunPrompt
	askRunPrompt = func(_ *App, _ context.Context, r submitReq, _ func(genEvent)) genEvent {
		run(a, context.Background(), r, func(genEvent) {})
		return genEvent{Type: "error", Error: "Nothing is answering at the hub."}
	}
	b.got, b.does["a"] = nil, nil
	if res, shown, bad := toolCall(t, &toolSet{app: a, engine: "x", set: toolSetVersion, short: true}, "ask_computer", askTask("the rules")); !bad || res != "The job didn't get done: Nothing is answering at the hub." || shown != "Couldn't ask another computer" || len(b.got) != 1 {
		t.Errorf("with the network away: asked %v: %q, %q", b.asked(), res, shown)
	}
}

// A question waits for a quick computer that's at somebody else's work, but not till nobody is asked while a slow or a small one is
// free all the time. For one that's at this step's own questions it still waits.
func TestAFreeComputerIsAskedInTheEnd(t *testing.T) {
	a := newBenchAsker(t)
	slow := pc("c", "Cellar", readyModel("stone3:30b", 30, 9))
	for name, free := range map[string]DeviceView{"a small one": pc("l", "Loft", readyModel("reed:9b", 9, 80)), "a slow one": slow} {
		attic := pc("a", "Attic", readyModel("river4:35b", 35, 55))
		attic.Busy = 1 // a run's steps, one after the other
		b := newAskBench(t, a.App, attic, free)
		askTime = 1500 * time.Millisecond // as ten minutes
		if c := a.asks("", askTask("the rules"))[0]; c.Error || len(b.got) != 1 || b.got[0].Target != free.ID {
			t.Errorf("%s free all the time: asked %v, and the model gets: %s", name, b.asked(), c.Result)
		}
	}
	b := newAskBench(t, a.App, slow, pc("a", "Attic", readyModel("river4:35b", 35, 55)), pc("l", "Loft", readyModel("river4:35b", 35, 50)))
	askTime = 1500 * time.Millisecond
	b.does["a"], b.does["l"] = answersAfter(600*time.Millisecond), answersAfter(700*time.Millisecond)
	got := a.asks("", askTask("the rules"), askTask("the story"), askTask("the names"))
	if got[0].Error || got[1].Error || got[2].Error || b.most["a"]+b.most["l"] != 2 || b.most["c"] != 0 {
		t.Errorf("the quick ones at two of three questions: asked %v: %s", b.asked(), mustJSON(got))
	}
}

// Where every computer is at somebody else's run, which sends its next step the moment one ends, a question gets in line there after
// two minutes, and has its turn. How long it was in line doesn't count against its answer, nor against that computer.
func TestAQuestionHasItsTurnBesideARun(t *testing.T) {
	a := newBenchAsker(t)
	at := func(id, name string, speed float64) DeviceView {
		d := pc(id, name, readyModel("m:30b", 30, speed))
		d.Busy = 1
		return d
	}
	b := newAskBench(t, a.App, at("a", "Attic", 50))
	askTime = 2 * time.Second // as ten minutes: two of them are 400 ms
	b.run["a"], b.does["a"] = 1700*time.Millisecond, func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
		time.Sleep(500 * time.Millisecond) // it reads it: with its time in line that's longer than one may say nothing
		return answersAfter(400*time.Millisecond)(ctx, r, say)
	}
	if c := a.asks("", askTask("the rules"))[0]; !strings.HasPrefix(c.Result, "The answer from m:30b on Attic (9 tokens") || c.Secs < 2.9 {
		t.Errorf("a long step before it: after %.1f s the model gets: %s", c.Secs, c.Result)
	}
	b.does["a"] = func(context.Context, submitReq, func(genEvent)) genEvent {
		return genEvent{Type: "error", Error: "out of memory"}
	}
	if c := a.asks("", askTask("the rules"))[0]; !strings.HasPrefix(c.Result, "No answer. m:30b on Attic couldn't do it: out of memory (0 s).") || c.Secs < 1.7 {
		t.Errorf("it broke off after that: after %.1f s the model gets: %s", c.Secs, c.Result)
	}

	// Several questions: one in line at each computer, and the next where one has been answered.
	b = newAskBench(t, a.App, at("a", "Attic", 50), at("l", "Loft", 40))
	askTime = 2 * time.Second
	b.run["a"], b.run["l"] = 200*time.Millisecond, 300*time.Millisecond
	got := a.asks("", askTask("the rules"), askTask("the story"), askTask("the names"))
	if got[0].Error || got[1].Error || got[2].Error || b.most["a"] != 1 || b.most["l"] != 1 || len(b.got) != 3 {
		t.Errorf("three questions: asked %v: %s", b.asked(), mustJSON(got))
	}

	// One computer is long at a question of this step, and slow: the others don't wait for that one, but get in line at the run. The slow
	// one isn't lined up for either while a quick one is at a question of this step.
	slow := pc("s", "Shed", readyModel("m:30b", 30, 12))
	b = newAskBench(t, a.App, at("a", "Attic", 50), slow)
	askTime = 2 * time.Second
	b.run["a"], b.does["s"] = 100*time.Millisecond, answersAfter(1800*time.Millisecond)
	got = a.asks("", askTask("the rules"), askTask("the story"), askTask("the names"))
	if got[0].Error || got[1].Error || got[2].Error || b.most["s"] != 1 || len(b.got) != 3 || max(got[1].Secs, got[2].Secs) > 1.7 {
		t.Errorf("one is long at one of them: asked %v: %s", b.asked(), mustJSON(got))
	}
	b = newAskBench(t, a.App, pc("a", "Attic", readyModel("m:30b", 30, 50)), at("s", "Shed", 12))
	askTime = 2 * time.Second
	b.run["s"], b.does["a"] = 50*time.Millisecond, answersAfter(700*time.Millisecond)
	if got = a.asks("", askTask("the rules"), askTask("the story")); got[0].Error || got[1].Error || b.most["s"] != 0 {
		t.Errorf("a quick one is at one of them: asked %v: %s", b.asked(), mustJSON(got))
	}

	// It leaves the line for a computer that comes free, and nobody hears of the one that never had it: a small one after two more minutes.
	for name, c := range map[string]struct {
		m           ModelInfo
		least, most float64
	}{"a good one": {readyModel("m:30b", 30, 40), .9, 1.5}, "a small one": {readyModel("pebble:4b", 4, 90), 1.5, 3}} {
		loft := pc("l", "Loft", c.m)
		loft.Busy = 1
		b = newAskBench(t, a.App, at("a", "Attic", 50), loft)
		askTime = 4 * time.Second // two minutes of it are 800 ms
		time.AfterFunc(900*time.Millisecond, func() { b.mu.Lock(); b.ds[1].Busy = 0; b.mu.Unlock() })
		if got := a.asks("", askTask("the rules"))[0]; !strings.HasPrefix(got.Result, "The answer from "+c.m.Name+" on Loft (9 tokens") || got.Secs < c.least || got.Secs > c.most || strings.Join(b.asked(), ", ") != "the rules → a m:30b, the rules → l "+c.m.Name {
			t.Errorf("%s comes free: asked %v, and after %.1f s the model gets: %s", name, b.asked(), got.Secs, got.Result)
		}
	}

	// Its computer stops lending while it's in line: the network's host says so after a while, and another one has it.
	b = newAskBench(t, a.App, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)))
	run := askRunPrompt
	askRunPrompt = func(_ *App, ctx context.Context, r submitReq, emit func(genEvent)) genEvent {
		if r.Target == "a" {
			return genEvent{Type: "error", Error: "No device that can run this is lending right now."}
		}
		return run(a.App, ctx, r, emit)
	}
	if got := a.asks("", askTask("the rules"))[0]; !strings.HasPrefix(noSecs(got.Result), "[Chimera: m:30b on Attic stopped lending before it could begin (N s). So it went to the one below.]\nThe answer from m:30b on Loft") {
		t.Errorf("it stops lending: the model gets: %s", got.Result)
	}
}

// A question isn't taken from a big model that pauses for half a minute and given to a small one. That one gets it when the big one
// never says a word.
func TestASmallModelDoesntTakeOverForAPause(t *testing.T) {
	a := newBenchAsker(t)
	b := newAskBench(t, a.App, pc("a", "Attic", readyModel("river4:35b", 35, 50)), pc("l", "Loft", readyModel("pebble:4b", 4, 90)))
	b.does["a"] = func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
		say(genEvent{Type: "status", Reason: stepWaits + "a reply on Attic comes first"})
		select {
		case <-ctx.Done():
			return genEvent{Type: "cancelled"}
		case <-time.After(500 * time.Millisecond): // as fifty seconds
		}
		say(genEvent{Type: "status", Reason: "Goes on"})
		return answersAfter(0)(ctx, r, say)
	}
	if c := a.asks("", askTask("the proof"))[0]; !strings.HasPrefix(c.Result, "The answer from river4:35b on Attic") {
		t.Errorf("asked %v, and the model gets: %s", b.asked(), c.Result)
	}
	b.does["a"] = saysNothing
	if c := a.asks("", askTask("the proof"))[0]; !strings.Contains(c.Result, "didn't say a word") || !strings.Contains(c.Result, "The answer from pebble:4b on Loft") {
		t.Errorf("the big one says nothing: asked %v, and the model gets: %s", b.asked(), c.Result)
	}
}

// A computer that says that its own person comes first is alive, however long that takes: a question that nobody else can have stays there
// for its ten minutes. When it goes on it has as long for its first word as one that has just got a question.
func TestOneThatWaitsForItsPersonIsntGivenUp(t *testing.T) {
	a := newBenchAsker(t)
	attic, loft := pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40))
	for name, c := range map[string]struct {
		ds         []DeviceView
		said, task string
	}{
		"it was asked for by name": {[]DeviceView{attic, loft}, "Ask Attic for the rules.", askTask("the rules", `"computer":"Attic"`)},
		"there's no other":         {[]DeviceView{attic}, "", askTask("the rules")},
	} {
		b := newAskBench(t, a.App, c.ds...)
		b.does["a"] = func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
			say(genEvent{Type: "status", Reason: stepWaits + "a reply on Attic comes first"})
			if rest(ctx, 2700*time.Millisecond) != nil { // four and a half minutes
				return genEvent{Type: "cancelled"}
			}
			say(genEvent{Type: "status", Reason: "Goes on"})
			if rest(ctx, 600*time.Millisecond) != nil { // a minute, in which it reads it
				return genEvent{Type: "cancelled"}
			}
			return answersAfter(0)(ctx, r, say)
		}
		if got := a.asks(c.said, c.task)[0]; !strings.HasPrefix(got.Result, "The answer from m:30b on Attic") || len(b.got) != 1 {
			t.Errorf("%s: asked %v, and after %.1f s the model gets: %s", name, b.asked(), got.Secs, got.Result)
		}
	}
}

// thinksFor is a computer whose model only thinks for so long, and then answers.
func thinksFor(d time.Duration) func(context.Context, submitReq, func(genEvent)) genEvent {
	return func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
		say(genEvent{Type: "delta", Thinking: "Let me see."})
		select {
		case <-ctx.Done():
			return genEvent{Type: "cancelled"}
		case <-time.After(d):
		}
		return answersAfter(0)(ctx, r, say)
	}
}

// One that only thinks is called off for another computer, and only while that one may still have the question: not once half of its
// time is gone, nor on its last computer. Whoever it was called off for gets it, however long the first one takes to hear of it.
func TestNobodyIsCalledOffForNobody(t *testing.T) {
	a := newBenchAsker(t)
	attic, loft := pc("a", "Attic", readyModel("m:30b", 30, 60)), pc("l", "Loft", readyModel("m:30b", 30, 50))
	b := newAskBench(t, a.App, attic, loft)
	askTime, askMulls = 2*time.Second, 800*time.Millisecond // as ten minutes and four
	b.does["a"] = func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
		time.Sleep(300 * time.Millisecond) // its model is loaded: a minute and a half
		return thinksFor(1100*time.Millisecond)(ctx, r, say)
	}
	if c := a.asks("", askTask("the rules"))[0]; !strings.HasPrefix(c.Result, "The answer from m:30b on Attic") || len(b.got) != 1 {
		t.Errorf("late: asked %v, and the model gets: %s", b.asked(), c.Result)
	}

	b = newAskBench(t, a.App, attic, loft, pc("t", "Tower", readyModel("m:30b", 30, 40)), pc("s", "Shed", readyModel("m:30b", 30, 30)))
	askMulls = 300 * time.Millisecond
	broke := func(context.Context, submitReq, func(genEvent)) genEvent {
		return genEvent{Type: "error", Error: "out of memory"}
	}
	b.does["a"], b.does["l"], b.does["t"] = broke, broke, thinksFor(700*time.Millisecond)
	if c := a.asks("", askTask("the rules"))[0]; !strings.Contains(c.Result, "The answer from m:30b on Tower") || len(b.got) != 3 {
		t.Errorf("the last one: asked %v, and the model gets: %s", b.asked(), c.Result)
	}

	b = newAskBench(t, a.App, attic, loft)
	askTime, askMulls, askLetsGo = 4*time.Second, 1500*time.Millisecond, 900*time.Millisecond
	deaf := make(chan struct{})
	defer close(deaf)
	b.does["a"] = func(_ context.Context, _ submitReq, say func(genEvent)) genEvent {
		say(genEvent{Type: "delta", Thinking: "Let me see."})
		<-deaf
		return genEvent{Type: "cancelled"}
	}
	if c := a.asks("", askTask("the rules"))[0]; !strings.Contains(c.Result, "The answer from m:30b on Loft") {
		t.Errorf("one that hears of it late: asked %v, and the model gets: %s", b.asked(), c.Result)
	}
}

// One that hasn't said a word yet, silent or since its own person comes first, isn't called off either for a computer that can't have
// the question any more.
func TestASilentOneIsntCalledOffForNobody(t *testing.T) {
	a := newBenchAsker(t)
	for name, why := range map[string]string{"its person comes first": stepWaits + "a reply on Loft comes first", "it reads for long": ""} {
		b := newAskBench(t, a.App, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)), pc("s", "Shed", readyModel("pebble:4b", 4, 90)))
		b.does["a"] = func(_ context.Context, _ submitReq, say func(genEvent)) genEvent {
			say(genEvent{Type: "delta", Content: "About "})
			time.Sleep(2 * time.Second) // it breaks off after more than three minutes
			return genEvent{Type: "error", Error: "out of memory"}
		}
		b.does["l"] = func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
			if why != "" {
				say(genEvent{Type: "status", Reason: why})
			}
			select {
			case <-ctx.Done():
				return genEvent{Type: "cancelled"}
			case <-time.After(1500 * time.Millisecond): // two and a half minutes: by then more than half of its time is gone
			}
			return answersAfter(0)(ctx, r, say)
		}
		if c := a.asks("", askTask("the rules"))[0]; !strings.Contains(c.Result, "The answer from m:30b on Loft") || len(b.got) != 2 {
			t.Errorf("%s: asked %v, and after %.1f s the model gets: %s", name, b.asked(), c.Secs, c.Result)
		}
	}
}

// pausesFor is a computer that writes for so long and then stands still for its own person's program, for as long as stands says. Its
// model writes a line now and then meanwhile, as one does (yoursBreath). After that it writes to its end.
func pausesFor(writes, stands time.Duration) func(context.Context, submitReq, func(genEvent)) genEvent {
	return func(ctx context.Context, _ submitReq, say func(genEvent)) genEvent {
		n := 0
		for _, d := range []time.Duration{writes, stands} {
			for end := time.Now().Add(d); time.Now().Before(end); {
				n++
				say(genEvent{Type: "delta", Content: fmt.Sprintf("Rule %d: a card for every rule, and a rule for every card.\n", n)})
				select {
				case <-ctx.Done():
					return genEvent{Type: "cancelled"}
				case <-time.After(50 * time.Millisecond):
				}
			}
			say(genEvent{Type: "status", Reason: map[bool]string{true: stepWaits + "other programs on Attic need its graphics chip", false: "Goes on"}[d == writes]})
		}
		say(genEvent{Type: "delta", Content: "Those are the rules."})
		return genEvent{Type: "done", Tokens: 9, TokPerSec: 30}
	}
}

// With nobody else free a small model has the question in the end, before it comes to nothing: when a big one has been held up for two
// minutes, and as soon as one that never says a word counts as dead. So has a computer that gave nothing earlier in the reply.
func TestWhoeverIsFreeTakesOverInTheEnd(t *testing.T) {
	a := newBenchAsker(t)
	big := readyModel("river4:35b", 35, 50)
	cold := big
	cold.Loaded, cold.StartSecs = false, .6 // it has nine tenths of a second more for its first word
	const forGood = time.Minute
	for name, c := range map[string]struct {
		m     ModelInfo
		does  func(context.Context, submitReq, func(genEvent)) genEvent
		why   string
		least float64 // seconds the big one has it
	}{
		"it stands still":            {big, pausesFor(time.Millisecond, forGood), "stood still: other programs on Attic need its graphics chip", 1.2},
		"it only thinks":             {big, thinksFor(forGood), "only thought, and wrote no answer", 2.4},
		"it loads, and says no word": {cold, saysNothing, "didn't say a word", 1.9},
	} {
		b := newAskBench(t, a.App, pc("a", "Attic", c.m), pc("l", "Loft", readyModel("pebble:4b", 4, 90)))
		b.does["a"] = c.does
		if got := a.asks("", askTask("the rules"))[0]; !strings.HasPrefix(noSecs(got.Result), "[Chimera: river4:35b on Attic "+c.why+" (N s). So it went to the one below.]\nThe answer from pebble:4b on Loft") || got.Secs < c.least {
			t.Errorf("%s: asked %v, and after %.1f s the model gets: %s", name, b.asked(), got.Secs, shortLine(got.Result, 400))
		}
	}

	b := newAskBench(t, a.App, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)))
	b.does["a"] = func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
		say(genEvent{Type: "status", Reason: stepWaits + "a reply on Attic comes first"})
		return saysNothing(ctx, r, say)
	}
	ts := &toolSet{app: a.App, engine: "x", set: toolSetVersion, short: true}
	runStep(ts, stepCalls("ask_computer", askTask("the rules"))) // after twenty seconds Loft has it
	b.does["a"], b.does["l"] = nil, pausesFor(time.Millisecond, forGood)
	if c := runStep(ts, stepCalls("ask_computer", askTask("the story")))[0]; !strings.Contains(c.Result, "The answer from m:30b on Attic") || c.Secs < 1.2 {
		t.Errorf("Attic is free again: asked %v, and after %.1f s the model gets: %s", b.asked(), c.Secs, shortLine(c.Result, 400))
	}
}

// A computer whose person's own program needs its graphics chip keeps a question for as long as it has been at the answer. Then
// another one has it, and what's written by then counts when that one gives nothing.
func TestHalfAnAnswerIsWaitedForAndKept(t *testing.T) {
	a := newBenchAsker(t)
	const forGood = time.Minute
	nothing := func(context.Context, submitReq, func(genEvent)) genEvent { return genEvent{Type: "done"} }
	for name, c := range map[string]struct {
		writes, stands time.Duration
		loft           func(context.Context, submitReq, func(genEvent)) genEvent
		time           time.Duration // askTime
		want, has      string
		asked          int
		most           float64 // seconds it may take
	}{
		"a short pause":                    {900 * time.Millisecond, 400 * time.Millisecond, nil, 0, "The answer from m:30b on Attic (9 tokens at 30.0 a second):\nRule 1:", "Those are the rules.", 1, 3},
		"a long one":                       {500 * time.Millisecond, forGood, nil, 0, "[Chimera: m:30b on Attic stood still: other programs on Attic need its graphics chip (N s). So it went to the one below.]\nThe answer from m:30b on Loft", "About the rules: done.", 2, 3},
		"a long one, and nobody else can":  {500 * time.Millisecond, forGood, nothing, 0, "[Chimera: m:30b on Loft ended without writing anything (N s). So it went to the one below.]\nThe answer from m:30b on Attic, cut off there: other programs on Attic need its graphics chip:\nRule 1:", "Rule 10:", 2, 3},
		"one that had hardly begun":        {time.Millisecond, forGood, nil, 0, "[Chimera: m:30b on Attic stood still: other programs on Attic need its graphics chip (N s). So it went to the one below.]\nThe answer from m:30b on Loft", "", 2, 1.5},
		"one that begins after 3 minutes":  {1800 * time.Millisecond, forGood, nil, 0, "[Chimera: m:30b on Attic stood still: other programs on Attic need its graphics chip (N s). So it went to the one below.]\nThe answer from m:30b on Loft", "About the rules: done.", 2, 4},
		"one with more than half its time": {1300 * time.Millisecond, forGood, nil, 2 * time.Second, "The answer from m:30b on Attic, cut off, since its 2 seconds were up:\nRule 1:", "Rule 20:", 1, 4},
	} {
		b := newAskBench(t, a.App, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)))
		if c.time > 0 {
			askTime = c.time
		}
		b.does["a"], b.does["l"] = pausesFor(c.writes, c.stands), c.loft
		got := a.asks("", askTask("the rules"))[0]
		if got.Error || !strings.HasPrefix(noSecs(got.Result), c.want) || !strings.Contains(got.Result, c.has) || len(b.got) != c.asked || got.Secs > c.most {
			t.Errorf("%s: asked %v in %.1f s, and the model gets: %s", name, b.asked(), got.Secs, shortLine(got.Result, 400))
		}
	}
	// What it has only thought isn't waited for like that: nothing of it would be left.
	b := newAskBench(t, a.App, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)))
	b.does["a"] = func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
		say(genEvent{Type: "delta", Thinking: "Let me see."})
		time.Sleep(1200 * time.Millisecond)
		say(genEvent{Type: "status", Reason: stepWaits + "other programs on Attic need its graphics chip"})
		return saysNothing(ctx, r, say)
	}
	if got := a.asks("", askTask("the rules"))[0]; !strings.Contains(got.Result, "The answer from m:30b on Loft") || got.Secs > 2 {
		t.Errorf("it had only thought: asked %v, and after %.1f s the model gets: %s", b.asked(), got.Secs, shortLine(got.Result, 400))
	}
	// It has only thought, and begins to answer in the moment in which it's called off for that.
	b = newAskBench(t, a.App, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)))
	askMulls = 300 * time.Millisecond
	b.does["a"], b.does["l"] = func(ctx context.Context, _ submitReq, say func(genEvent)) genEvent {
		say(genEvent{Type: "delta", Thinking: "Let me see."})
		<-ctx.Done()
		for i := range 5 {
			say(genEvent{Type: "delta", Content: fmt.Sprintf("Rule %d: a card for every rule, and a rule for every card.\n", i+1)})
		}
		return genEvent{Type: "cancelled"}
	}, nothing
	if got := a.asks("", askTask("the rules"))[0]; got.Error || !strings.HasPrefix(noSecs(got.Result), "[Chimera: m:30b on Loft ended without writing anything (N s). So it went to the one below.]\nThe answer from m:30b on Attic, cut off there:\nRule 1:") {
		t.Errorf("words that come late: asked %v, and the model gets: %s", b.asked(), shortLine(got.Result, 400))
	}
	// The network's host gives it to another computer while the first one stands still (yoursMovesOn): that pause is over then.
	b = newAskBench(t, a.App, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)))
	b.does["a"] = func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
		say(genEvent{Type: "status", Reason: stepWaits + "other programs on Attic need its graphics chip"})
		say(genEvent{Type: "requeued"})
		say(genEvent{Type: "assigned", DeviceName: "Tower", Model: "m:30b"})
		return pausesFor(900*time.Millisecond, 0)(ctx, r, say)
	}
	if got := a.asks("", askTask("the rules"))[0]; got.Error || !strings.HasPrefix(got.Result, "The answer from m:30b on Tower (9 tokens") || len(b.got) != 1 {
		t.Errorf("given to another one: asked %v, and the model gets: %s", b.asked(), shortLine(got.Result, 400))
	}
}

// Of two halves of an answer the longer one counts, by the name of whoever wrote it.
func TestTheLongerHalfCounts(t *testing.T) {
	a := newBenchAsker(t)
	breaksOff := func(lines int) func(context.Context, submitReq, func(genEvent)) genEvent {
		return func(_ context.Context, _ submitReq, say func(genEvent)) genEvent {
			for i := range lines {
				say(genEvent{Type: "delta", Content: fmt.Sprintf("Attic's rule %d: a card for every rule, and a rule for every card.\n", i+1)})
			}
			return genEvent{Type: "error", Error: "Attic went offline."}
		}
	}
	for lines, want := range map[int]string{
		90: "[Chimera: m:30b on Loft wasn't done when the 2 seconds were up (N s). So it went to the one below.]\nThe answer from m:30b on Attic, cut off there: Attic went offline:\nAttic's rule 1:",
		4:  "[Chimera: m:30b on Attic couldn't do it: Attic went offline (N s). So it went to the one below.]\nThe answer from m:30b on Loft, cut off, since its 2 seconds were up:\nRule 1:",
	} {
		b := newAskBench(t, a.App, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)))
		askTime = 1500 * time.Millisecond
		b.does["a"], b.does["l"] = breaksOff(lines), pausesFor(time.Minute, 0) // (a line every 50 ms: 30 at most)
		got := a.asks("", askTask("the rules"))[0]
		if got.Error || !strings.HasPrefix(noSecs(got.Result), want) || !strings.HasPrefix(got.Shown, map[bool]string{true: "Asked Attic's m:30b: the rules", false: "Asked Loft's m:30b: the rules"}[lines > 30]) {
			t.Errorf("%d lines of the first one's: asked %v (%s), and the model gets: %s", lines, b.asked(), got.Shown, shortLine(got.Result, 400))
		}
	}
}

// A computer that has just come free is the next question's that waits: another one isn't called off for it.
func TestAComputerThatsTakenNextIsntFree(t *testing.T) {
	a := newBenchAsker(t)
	attic, loft, tower := pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)), pc("t", "Tower", readyModel("m:30b", 30, 30))
	b := newAskBench(t, a.App, attic, loft)
	r := (&toolSet{app: a.App}).newAskRound(nil)
	r.began = time.Now()
	at := &askOne{n: 1, task: "the rules", est: 100, runs: true, since: time.Now(), at: askSeat{d: attic, m: attic.Models[0]}}
	r.asks = []*askOne{at}
	if !r.elsewhere(at, 0) {
		t.Error("with nobody waiting, Loft isn't free")
	}
	r.asks = append(r.asks, &askOne{n: 2, task: "the story", est: 100, waits: true})
	if r.elsewhere(at, 0) {
		t.Error("with one that waits, Loft is free for another")
	}
	b.ds = append(b.ds, tower)
	if !r.elsewhere(at, 0) {
		t.Error("with one that waits and two free, none is")
	}
	// Of two that are in line somewhere only the first leaves it for one that comes free, and none that's at work is called off for that.
	attic.Busy, tower.Busy = 1, 1
	b.ds = []DeviceView{attic, loft, tower}
	first := &askOne{n: 3, task: "the names", est: 100, runs: true, since: time.Now(), at: askSeat{d: attic, m: attic.Models[0]}}
	second := &askOne{n: 4, task: "the rest", est: 100, runs: true, since: time.Now(), at: askSeat{d: tower, m: tower.Models[0]}}
	at.whom = "Attic"
	r.asks = []*askOne{first, second}
	if !r.elsewhere(first, 0) || r.elsewhere(second, 0) {
		t.Errorf("two in line: the first may leave it %v, the second %v", r.elsewhere(first, 0), r.elsewhere(second, 0))
	}
	if r.asks = []*askOne{at, first}; r.elsewhere(at, 0) {
		t.Error("one that's at work is called off for a computer that one in line gets")
	}
	// Whoever a question is called off for is its own from then on, also before it's there: not another one's that is held up beside it,
	// nor one's that begins to wait.
	beside := &askOne{n: 5, task: "the end", est: 100, runs: true, whom: "Attic", since: time.Now(), at: at.at}
	if r.asks = []*askOne{at, beside}; !r.elsewhere(beside, 0) || !r.leaves(at, 0) || r.leaves(beside, 0) {
		t.Errorf("one was called off for %q, and one beside it for %q", at.next.d.Name, beside.next.d.Name)
	}
	r.open = true
	r.add(&askOne{n: 6, task: "the beginning", est: 100})
	r.mu.Lock()
	r.handOutLocked()
	r.mu.Unlock()
	if q := r.asks[2]; q.runs {
		t.Errorf("one that waits is given %s, which another one is on its way to", q.at.d.Name)
	}
	if r.freed(context.Background(), at, true); !at.runs || at.at.d.ID != "l" { // Attic has let go of it
		t.Errorf("it has %q in the end", at.at.d.Name)
	}
}

// Two that stand still at one computer, for the same program of its person's, with one other computer free: only one of them is called
// off for that one. The other has its whole answer when the program is done.
func TestTwoThatPauseTogetherArentBothCalledOff(t *testing.T) {
	a := newBenchAsker(t)
	attic := pc("a", "Attic", readyModel("river4:35b", 35, 60))
	attic.Slots = 2
	b := newAskBench(t, a.App, attic, pc("l", "Loft", readyModel("pebble:4b", 4, 90)))
	pauses := pausesFor(100*time.Millisecond, 1500*time.Millisecond) // for two and a half minutes
	b.does["a"], b.does["l"] = func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
		ev := pauses(ctx, r, say)
		if ctx.Err() != nil {
			time.Sleep(200 * time.Millisecond) // that it's called off reaches it through the network
		}
		return ev
	}, answersAfter(2*time.Second)
	for i, c := range a.asks("", askTask("the rules"), askTask("the story")) {
		if !strings.Contains(c.Result, "Those are the rules.") && !strings.Contains(c.Result, ": done.") {
			t.Errorf("question %d, asked %v: after %.1f s the model gets: %s", i+1, b.asked(), c.Secs, shortLine(c.Result, 200))
		}
	}
	if len(b.got) != 3 {
		t.Errorf("asked %v", b.asked())
	}
}

// Stop stops them all, and at once, also one that doesn't hear of it. What had come back by then stays with the reply.
func TestStopStopsAllQuestions(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := reachApp(t, o, nil)
	b := newAskBench(t, a, pc("a", "Attic", readyModel("m:30b", 30, 50)), pc("l", "Loft", readyModel("m:30b", 30, 40)), pc("t", "Tower", readyModel("m:30b", 30, 30)))
	deaf := make(chan struct{})
	defer close(deaf)
	b.does["a"], b.does["l"] = answersAfter(time.Minute), answersAfter(100*time.Millisecond)
	b.does["t"] = func(context.Context, submitReq, func(genEvent)) genEvent { <-deaf; return genEvent{Type: "done"} }
	o.next(askStep(askTask("the rules"), askTask("the story"), askTask("the names"), askTask("the rest")), toolsSay("Never said."))
	gen, err := a.gens.Start(chatReq{Message: "Have a team do it.", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "two at work and two answers", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.now["a"] == 1 && b.now["t"] == 1 && b.now["l"] == 0 && len(b.got) == 4
	})
	time.Sleep(100 * time.Millisecond)
	t0 := time.Now()
	a.gens.Cancel(gen.id)
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	m := s.Messages[len(s.Messages)-1]
	if m.Status != "cancelled" || time.Since(t0) > 5*time.Second || len(b.got) != 4 {
		t.Errorf("%s after %s, asked %v", m.Status, time.Since(t0), b.asked())
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped != 1 {
		t.Errorf("%d of them heard of it", b.stopped)
	}
	if len(m.Rounds) != 1 || len(m.Rounds[0].Calls) != 2 || !strings.Contains(m.Rounds[0].Calls[0].Result, "the story: done.") || !strings.Contains(m.Rounds[0].Calls[1].Result, "the rest: done.") {
		t.Errorf("kept: %s", mustJSON(m.Rounds))
	}
}

// Two questions for one computer go one after the other, or beside each other where it answers as many at once.
func TestTwoQuestionsForOneComputer(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner = "http://127.0.0.1:1", "tok", "Studio", "Sam"
	})
	one := readyModel("m:30b", 30, 50)
	two := one
	two.Places = 2
	for name, c := range map[string]struct {
		slots, busy int
		m           ModelInfo
		most        int
	}{
		"one step at a time": {1, 0, two, 1}, "two, and two answers": {2, 0, two, 2}, "three steps, two answers": {3, 0, two, 2},
		"somebody else is at it too": {2, 1, two, 1}, "it doesn't say how many answers": {2, 0, one, 2},
	} {
		d := pc("a", "Attic", c.m)
		d.Slots, d.Busy = c.slots, c.busy
		b := newAskBench(t, a, d)
		b.does["a"] = answersAfter(150 * time.Millisecond)
		ts := &toolSet{app: a, engine: "x", set: toolSetVersion, short: true}
		calls := []engineCall{{id: "1", name: "ask_computer", args: []byte(askTask("the rules"))}, {id: "2", name: "ask_computer", args: []byte(askTask("the story"))}, {id: "3", name: "ask_computer", args: []byte(askTask("the names"))}}
		got := ts.atOnce(calls, []int{0, 1, 2}, func(c engineCall) (ToolCall, bool) {
			res, _, bad := ts.run(context.Background(), c.name, c.args)
			return ToolCall{Result: res, Error: bad}, true
		})
		if len(got) != 3 || got[0].Error || got[1].Error || got[2].Error || b.most["a"] != c.most {
			t.Errorf("%s: %d at a time: %s", name, b.most["a"], mustJSON(got))
		}
	}
}

// A question in line isn't given up because the computer it waits for pauses for a moment (yours.go): not one for a model that only
// that one has, nor one that anybody could have where there's no other computer. When that computer stays away it's said so. One that
// has come to nothing there isn't kept waiting for it.
func TestAPauseDoesntEndAQuestionInLine(t *testing.T) {
	a := newBenchAsker(t)
	attic, loft := pc("a", "Attic", readyModel("gemma4:26b", 26, 50)), pc("l", "Loft", readyModel("river4:35b", 35, 40))
	const person = "Ask Gemma for two poems, on rain and on snow."
	both := []string{askTask("rain", `"model":"gemma4:26b"`), askTask("snow", `"model":"gemma4:26b"`)}
	pausesAs := func(b *askBench, back time.Duration) { // as the first question is there it takes nothing new, for so long (0: for good)
		var once sync.Once
		b.does["a"] = func(ctx context.Context, r submitReq, say func(genEvent)) genEvent {
			once.Do(func() {
				b.mu.Lock()
				defer b.mu.Unlock()
				all := b.ds
				if b.ds = b.ds[1:]; back > 0 {
					time.AfterFunc(back, func() { b.mu.Lock(); b.ds = all; b.mu.Unlock() })
				}
			})
			return answersAfter(200*time.Millisecond)(ctx, r, say)
		}
	}
	for name, c := range map[string]struct {
		ds    []DeviceView
		tasks []string
	}{"only it has the model": {[]DeviceView{attic, loft}, both}, "there's no other": {[]DeviceView{attic}, []string{askTask("rain"), askTask("snow")}}} {
		b := newAskBench(t, a.App, c.ds...)
		pausesAs(b, 500*time.Millisecond)
		for _, got := range a.asks(person, c.tasks...) {
			if got.Error || !strings.Contains(got.Result, "gemma4:26b on Attic") {
				t.Errorf("%s: asked %v, and the model gets: %s", name, b.asked(), got.Result)
			}
		}
	}

	b := newAskBench(t, a.App, attic, loft)
	pausesAs(b, 0)
	got := a.asks(person, both...)
	if want := "Nobody was asked: whom the person asked for by name has stopped lending. Tell them so. Ask again and leave the name out, or do this part yourself. Lending now: Loft (river4:35b)."; got[0].Error || got[1].Result != want || got[1].Secs > 3 {
		t.Errorf("it stays away: after %.1f s the model gets: %s", got[1].Secs, mustJSON(got))
	}

	b = newAskBench(t, a.App, attic, loft)
	b.does["a"] = func(context.Context, submitReq, func(genEvent)) genEvent {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.ds = b.ds[1:]
		return genEvent{Type: "error", Error: "out of memory"}
	}
	if got := a.asks(person, both[0])[0]; !strings.HasPrefix(noSecs(got.Result), "No answer. gemma4:26b on Attic couldn't do it: out of memory (N s). The person asked for it by name") || got.Secs > .7 {
		t.Errorf("it broke off there: after %.1f s the model gets: %s", got.Secs, got.Result)
	}
}

// Who's asked: a free computer with a quick, able model that's loaded before one that has to load a small or a slow one. A name
// the model has chosen is gone by where that costs little, one that the person asked for always.
func TestWhoIsAsked(t *testing.T) {
	big, slow, small := readyModel("river4:35b", 35, 55), readyModel("stone3:30b", 30, 9), readyModel("pebble:4b", 4, 90)
	cold := readyModel("cedar4:26b", 26, 25)
	cold.Loaded, cold.StartSecs = false, 70
	attic, loft, cellar := pc("a", "Attic", big, small), pc("l", "Loft", readyModel("river4:35b", 35, 45), readyModel("reed:9b", 9, 80)), pc("c", "Cellar", slow, cold)
	busy := attic
	busy.Busy = 1
	theirs := attic
	theirs.Elsewhere = 90
	away := attic
	away.GivesWay = true
	type want struct{ on, model string }
	for name, c := range map[string]struct {
		ds              []DeviceView
		model, computer string
		said            string // the person's own words
		want            want
		why             string // what the model hears of another one than it named
	}{
		"nobody, in so many words":           {[]DeviceView{attic, loft, cellar}, "any", "Another computer", "", want{"a", "river4:35b"}, ""},
		"nobody named":                       {[]DeviceView{attic, loft, cellar}, "", "", "", want{"a", "river4:35b"}, ""},
		"the quickest is busy":               {[]DeviceView{busy, loft, cellar}, "", "", "", want{"l", "river4:35b"}, ""},
		"its person is at work there":        {[]DeviceView{theirs, loft, cellar}, "", "", "", want{"l", "river4:35b"}, ""},
		"its person needs it":                {[]DeviceView{away, loft, cellar}, "", "", "", want{"l", "river4:35b"}, ""},
		"only slow and cold ones":            {[]DeviceView{cellar}, "", "", "", want{"c", "cedar4:26b"}, ""},
		"it named one that has to be loaded": {[]DeviceView{attic, loft, cellar}, "cedar4:26b", "", "Have agents do it.", want{"a", "river4:35b"}, "you named cedar4:26b. It has to be loaded first, so"},
		"a slow one":                         {[]DeviceView{attic, loft, cellar}, "stone3:30b", "", "", want{"a", "river4:35b"}, "you named stone3:30b. It writes slowly, so"},
		"a computer with only such":          {[]DeviceView{attic, loft, cellar}, "", "Cellar", "", want{"a", "river4:35b"}, "you named Cellar. Its cedar4:26b has to be loaded first, so"},
		"a busy one":                         {[]DeviceView{busy, loft, cellar}, "river4:35b", "Attic", "", want{"l", "river4:35b"}, "you named river4:35b on Attic. It is at something else now, so"},
		"one that's nearly as good":          {[]DeviceView{attic, loft, cellar}, "", "Loft", "", want{"l", "river4:35b"}, ""},
		"a small one by its name":            {[]DeviceView{attic, loft, cellar}, "reed:9b", "", "", want{"l", "reed:9b"}, ""},
		"the bigger of two that are quick":   {[]DeviceView{pc("s", "Shed", readyModel("moss:14b", 14, 90), readyModel("river4:35b", 35, 40))}, "", "", "", want{"s", "river4:35b"}, ""},
		"unless that's slow":                 {[]DeviceView{pc("s", "Shed", readyModel("moss:14b", 14, 60), readyModel("river4:35b", 35, 8))}, "", "", "", want{"s", "moss:14b"}, ""},
		"the person named it":                {[]DeviceView{attic, loft, cellar}, "cedar4:26b", "", "Ask Cedar for the rules.", want{"c", "cedar4:26b"}, ""},
		"with its number":                    {[]DeviceView{attic, loft, cellar}, "stone3:30b", "", "What does stone 3 say?", want{"c", "stone3:30b"}, ""},
		"the person named another":           {[]DeviceView{attic, loft, cellar}, "stone3:30b", "", "What does stone 2 say?", want{"a", "river4:35b"}, "you named stone3:30b. "},
		"the person named the computer":      {[]DeviceView{attic, loft, cellar}, "", "Cellar", "Let the cellar do the rules.", want{"c", "cedar4:26b"}, ""},
		"they want several models":           {[]DeviceView{attic, loft, cellar}, "stone3:30b", "", "Have three different models write it, then compare them.", want{"c", "stone3:30b"}, ""},
		"they want several 3D models":        {[]DeviceView{attic, loft, cellar}, "stone3:30b", "", "Make three different models of a ship in 3D.", want{"a", "river4:35b"}, "you named stone3:30b. "},
		"a model of its on another computer": {[]DeviceView{attic, loft, cellar}, "reed:9b", "Attic", "", want{"l", "reed:9b"}, "Attic doesn't have reed:9b, so a computer that has it was asked."},
		"and the person named the computer":  {[]DeviceView{attic, loft, cellar}, "reed:9b", "Attic", "Ask Attic.", want{"a", "river4:35b"}, "Attic doesn't have reed:9b, so another model there was asked."},
		"written short":                      {[]DeviceView{attic, loft, cellar}, "reed", "", "", want{"l", "reed:9b"}, ""},
		"as the person wrote it":             {[]DeviceView{attic, loft, cellar}, "cedar4", "", "Ask cedar4 for the rules.", want{"c", "cedar4:26b"}, ""},
		"shorter still, both of them":        {[]DeviceView{attic, loft, cellar}, "cedar", "", "Ask Cedar for the rules.", want{"c", "cedar4:26b"}, ""},
		"with a tag that only it wrote":      {[]DeviceView{attic, loft, cellar}, "cedar4:120b", "", "Ask Cedar for the rules.", want{"c", "cedar4:26b"}, ""},
		"short, and a small one fits too":    {[]DeviceView{attic, pc("s", "Shed", readyModel("cedar4:4b", 4, 90), readyModel("cedar4:26b", 26, 40))}, "cedar4", "", "Ask cedar4 for the rules.", want{"s", "cedar4:26b"}, ""},
		"or another one that's called alike": {[]DeviceView{attic, pc("s", "Shed", readyModel("cedar4-wild:26b", 26, 60), readyModel("cedar4.5:27b", 27, 60)), cellar}, "cedar4", "", "Ask cedar4 for the rules.", want{"c", "cedar4:26b"}, ""},
		"with nobody that's called just so":  {[]DeviceView{attic, pc("s", "Shed", readyModel("cedar4-wild:26b", 26, 60))}, "cedar4", "", "Ask cedar4 for the rules.", want{"s", "cedar4-wild:26b"}, ""},
		"the person wrote out that other":    {[]DeviceView{attic, pc("s", "Shed", readyModel("cedar4-wild:26b", 26, 60)), cellar}, "cedar4", "", "Ask cedar4-wild:26b for the rules.", want{"s", "cedar4-wild:26b"}, ""},
		"short, and a big one is far slower": {[]DeviceView{pc("s", "Shed", readyModel("cedar4:120b", 120, 5), readyModel("cedar4:26b", 26, 40))}, "cedar4", "", "Ask cedar4 for the rules.", want{"s", "cedar4:26b"}, ""},
		"short, on one with a small one":     {[]DeviceView{pc("s", "Shed", readyModel("cedar4:4b", 4, 90)), pc("t", "Tower", readyModel("cedar4:26b", 26, 40))}, "cedar4", "Shed", "", want{"s", "cedar4:4b"}, ""},
		"shorter than the person wrote it":   {[]DeviceView{attic, pc("s", "Shed", readyModel("cedar4:12b", 12, 90), readyModel("cedar4:26b", 26, 25))}, "cedar4", "", "Ask cedar4:26b for the rules.", want{"s", "cedar4:26b"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
			a.updateConfig(func(c *Config) {
				c.HubAddress, c.Token, c.DeviceName, c.Owner = "http://127.0.0.1:1", "tok", "Studio", "Sam"
			})
			b := newAskBench(t, a, c.ds...)
			ts := &toolSet{app: a, engine: "x", set: toolSetVersion, short: true, asked: c.said}
			res, _, bad := toolCall(t, ts, "ask_computer", askTask("the rules", fmt.Sprintf(`"model":%q,"computer":%q`, c.model, c.computer)))
			if len(b.got) != 1 || b.got[0].Target != c.want.on || b.got[0].Model != c.want.model || bad {
				t.Fatalf("asked %v: %s", b.asked(), res)
			}
			if note, _, _ := strings.Cut(res, "The answer from "); (note == "") != (c.why == "") || !strings.Contains(note, c.why) {
				t.Errorf("it's told %q", note)
			}
		})
	}
}

// That somebody else was asked than whom it named, a model hears only when that's so in the end: not when that one came free while the
// question was in line elsewhere, nor when the other one gave nothing. When the one it named has gone, it still hears so.
func TestTheOneItNamedAfterAll(t *testing.T) {
	a := newBenchAsker(t)
	const other = "[Chimera: you named Cellar. Its stone3:30b is at something else now and writes slowly, so the quickest computer was asked. If you say who wrote this, name the one below.]\n"
	attic, loft, cellar := pc("a", "Attic", readyModel("river4:35b", 35, 55)), pc("l", "Loft", readyModel("river4:35b", 35, 45)), pc("c", "Cellar", readyModel("stone3:30b", 30, 9))
	b := newAskBench(t, a.App, attic, cellar)
	b.does["a"] = func(context.Context, submitReq, func(genEvent)) genEvent {
		return genEvent{Type: "error", Error: "out of memory"}
	}
	if c := a.asks("", askTask("the rules", `"computer":"Cellar"`))[0]; !strings.HasPrefix(noSecs(c.Result), "[Chimera: river4:35b on Attic couldn't do it: out of memory (N s). So it went to the one below.]\nThe answer from stone3:30b on Cellar") {
		t.Errorf("the quick one breaks off: asked %v, and the model gets: %s", b.asked(), c.Result)
	}
	attic.Busy, loft.Busy, cellar.Busy = 1, 1, 1
	for want, then := range map[string]func(*askBench){ // while it's in line at Attic
		"The answer from stone3:30b on Cellar":       func(b *askBench) { b.ds[2].Busy = 0 },
		other + "The answer from river4:35b on Loft": func(b *askBench) { b.ds = b.ds[:2]; b.ds[1].Busy = 0 },
	} {
		b := newAskBench(t, a.App, attic, loft, cellar)
		askTime = 2 * time.Second // as ten minutes: two of them are 400 ms
		time.AfterFunc(700*time.Millisecond, func() { b.mu.Lock(); then(b); b.mu.Unlock() })
		if c := a.asks("", askTask("the rules", `"computer":"Cellar"`))[0]; !strings.HasPrefix(c.Result, want) || len(b.got) != 2 || b.got[0].Target != "a" {
			t.Errorf("asked %v, and the model gets: %s\nnot: %s", b.asked(), c.Result, want)
		}
	}
}

// When nobody has the model whose name the person wrote out in full, the model is told so, and who can be asked. Its little sister
// doesn't answer in its place.
func TestAWholeNameThatNobodyHas(t *testing.T) {
	a := newBenchAsker(t)
	b := newAskBench(t, a.App, pc("a", "Attic", readyModel("cedar4:4b", 4, 90)))
	c := a.asks("Ask cedar4:120b for the rules.", askTask("the rules", `"model":"cedar4:120b"`))[0]
	if len(b.got) > 0 || !c.Error || c.Result != "No computer lending now has cedar4:120b. Lending now: Attic (cedar4:4b)." || c.Shown != "Couldn't ask for cedar4:120b" {
		t.Errorf("asked %v, and the model gets: %s (%s)", b.asked(), c.Result, c.Shown)
	}
}

// "Ask each of my computers" is the person's own wish for each of them: the slow one is asked too, and so is one with only a small
// model that has to be loaded. No quick one answers twice instead.
func TestEachOfMyComputersIsAsked(t *testing.T) {
	a := newBenchAsker(t)
	cold := readyModel("pebble:4b", 4, 30)
	cold.Loaded, cold.StartSecs = false, 40
	b := newAskBench(t, a.App, pc("a", "Attic", readyModel("river4:35b", 35, 55)), pc("c", "Cellar", readyModel("stone3:30b", 30, 9)), pc("s", "Shed", cold))
	a.asks("Ask each of my computers for a haiku, and tell me what each one wrote.",
		askTask("a haiku on rain", `"computer":"Cellar"`), askTask("a haiku on snow", `"computer":"Attic"`), askTask("a haiku on fog", `"computer":"Shed"`))
	got := b.asked()
	if slices.Sort(got); !slices.Equal(got, []string{"a haiku on fog → s pebble:4b", "a haiku on rain → c stone3:30b", "a haiku on snow → a river4:35b"}) {
		t.Errorf("asked %v", got)
	}
	// Whoever only speaks of computers has asked for none: the slow one is a pick of the model's own then, and a quick one is asked.
	b.got = nil
	if a.asks("Make a page about our harbor. It has to look right on every computer.", askTask("the rules", `"computer":"Cellar"`)); strings.Join(b.asked(), ", ") != "the rules → a river4:35b" {
		t.Errorf("a page for every computer: asked %v", b.asked())
	}
	for words, want := range map[string]bool{
		"ask each of my computers for a haiku": true, "ask each one of my computers": true, "ask every computer": true, "have every single one of my five computers write one": true,
		"ask all my computers": true, "ask all five computers what they think": true, "use all of the other computers": true, "ask my 5 computers": true, "let both computers write it": true,
		"have three different computers write it": true, "ask each of my machines": true, "ask all of our macs": true, "ask both of my other laptops": true, "ask all my pcs": true,
		"ask the other two computers": true, "tell every computer the same": true, "give each computer one chapter": true, "a haiku from each of my computers": true, "i want my five computers to write one each": true,
		"a poem\nhave both computers translate it": true, "write a poem, then have all computers judge it": true, "can you have each computer write one": true, "i want you to use all five computers": true,
		"frag jeden meiner rechner": true, "frag alle meine computer": true, "lass alle fünf computer antworten": true, "frag jeden einzelnen meiner fünf rechner": true, "mit beiden rechnern": true,
		"demande à chacun de mes ordinateurs": true, "demande à tous mes ordinateurs": true, "chaque ordinateur écrit un poème": true, "pregunta a cada uno de mis ordenadores": true, "pregunta a todas mis computadoras": true,
		"chiedi a ognuno dei miei computer": true, "chiedi a tutti i miei computer": true,
		"render each machine": false, "a page that works on all devices": false, "draw all the machines of a harbor": false, "ask another computer": false, "ask a different computer": false, "have one computer do it": false,
		"it has to look right on every computer": false, "use only letters that all computers know": false, "a story about two computers that fall in love": false, "one line for each computer": false, "a network where each computer runs a model": false,
		"five computers will build it": false, "i have five computers at home": false, "the desk should have two computers on it": false, "we use two computers at work": false, "tell me how two computers talk": false,
		"write two poems on my computer": false, "how do i clean my computer": false, "compare all laptops under 900 dollars": false, "ask one of my computers": false, "is it faster on 1 computer?": false, "a museum of old dos computers": false,
		"alle sprachen, die mein rechner kennt": false, "ein gedicht über meinen computer": false,
	} {
		if askWantsComputers.MatchString(words) != want {
			t.Errorf("each computer wanted in %q: %v", words, !want)
		}
	}
}

// A team's questions are spread by what each would take: one for each computer that's quick enough, whatever they name, and none
// for a slow one that would still be at it when a quick one has done two.
func TestATeamsQuestionsAreSpread(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner = "http://127.0.0.1:1", "tok", "Studio", "Sam"
	})
	old := readyModel("stone3:30b", 30, 9)
	cold := readyModel("cedar4:26b", 26, 25)
	old.Loaded, cold.Loaded, old.StartSecs, cold.StartSecs = false, false, 90, 70
	b := newAskBench(t, a, pc("c", "Cellar", old, cold), pc("a", "Attic", readyModel("river4:35b", 35, 55)), pc("l", "Loft", readyModel("river4:35b", 35, 50)), pc("t", "Tower", readyModel("river4:35b", 35, 40)))
	for _, id := range []string{"a", "l", "t"} {
		b.does[id] = answersAfter(200 * time.Millisecond)
	}
	ts := &toolSet{app: a, engine: "x", set: toolSetVersion, short: true}
	var calls []engineCall
	for i, c := range []string{askTask("the research", `"model":"cedar4:26b"`), askTask("the rules", `"model":"river4:35b","computer":"Attic"`), askTask("the drawings", `"model":"stone3:30b"`), askTask("the game")} {
		calls = append(calls, engineCall{id: fmt.Sprint(i), name: "ask_computer", args: []byte(c)})
	}
	got := ts.atOnce(calls, []int{0, 1, 2, 3}, func(c engineCall) (ToolCall, bool) {
		res, _, bad := ts.run(context.Background(), c.name, c.args)
		return ToolCall{Result: res, Error: bad}, true
	})
	if len(got) != 4 || b.now["c"]+b.most["c"] != 0 || b.most["a"] != 1 || b.most["l"] != 1 || b.most["t"] != 1 || !slices.Contains(b.asked(), "the rules → a river4:35b") {
		t.Errorf("asked %v\n%s", b.asked(), mustJSON(got))
	}
	for i := range 4 {
		if got[i].Error {
			t.Errorf("answer %d: %s", i, got[i].Result)
		}
	}
}

// What a person calls a model by, and what only sounds like it.
func TestTheNamesAPersonGivesAModel(t *testing.T) {
	for _, c := range []struct {
		words, model string
		said         bool
		also, not    string
	}{
		{"ask cedar4:26b and stone", "cedar4:26b", true, "cedar4:26b", "cedar4:12b"},
		{"what does cedar think?", "cedar4:26b", true, "cedar4:12b", "stone3:30b"},
		{"what does cedar 4 think?", "cedar4:26b", true, "cedar4:12b", "cedar3:12b"},
		{"what does cedar 3 think?", "cedar4:26b", false, "", ""},
		{"a page on cedars", "cedar4:26b", false, "", ""},
		{"ask maple-labs-9", "hf.co/somebody/Maple-Labs-9-30B-GGUF:Q4", true, "hf.co/somebody/Maple-Labs-9-30B-GGUF:Q4", "cedar4:26b"},
		{"have agents do it", "river4:35b", false, "", ""},
	} {
		is := saidModel(c.words, c.model)
		if (is != nil) != c.said || c.said && (!is(c.also) || is(c.not)) {
			t.Errorf("%q of %s: %v", c.words, c.model, is != nil)
		}
	}
	for words, want := range map[string]bool{
		"have three different models write it": true, "ask another model": true, "get a second opinion from two other local models": true, "frag zwei andere modelle": true, "demande à deux autres modèles": true,
		"have one agent do the rules, another the story": false, "write a page about cars": false, "which model are you?": false,
	} {
		if askWantsModels.MatchString(words) != want {
			t.Errorf("several models wanted in %q: %v", words, !want)
		}
	}
}

// askNetwork is a network with a real host, a computer that asks in it, and others that lend a model in a made-up Ollama.
type askNetwork struct {
	hub   *Hub
	asker *App

	mu        sync.Mutex
	got       []map[string]any // what those Ollamas were asked
	now, most int              // how many of them are at an answer, and were at a time
}

// newAskNetwork has these computers lend, each known by its small first letter. An answer takes one of them so long.
func newAskNetwork(t *testing.T, takes time.Duration, names ...string) *askNetwork {
	t.Helper()
	h := helperTestHub(t)
	hubSrv := httptest.NewServer(h.routes())
	t.Cleanup(func() {
		hubSrv.CloseClientConnections() // one that still asks for work would hold this up for 25 seconds
		hubSrv.Close()
	})
	joined := func(id, name, ollama string) *App {
		a := NewApp(t.TempDir(), 0, 0, ollama)
		a.sysMu.Lock()
		a.sys = SysInfo{OS: "macOS", OSVersion: "26.2", Chip: "Apple M4 Max", RAMGB: 64, Cores: 16}
		a.sysMu.Unlock()
		a.updateConfig(func(c *Config) {
			c.HubAddress, c.Token, c.DeviceName, c.Owner, c.DeviceID, c.YoursLast = hubSrv.URL, "tok-"+id, name, "Sam", id, true
		})
		h.mu.Lock()
		h.st.Devices[id] = &hubDevice{ID: id, Name: name, Owner: "Sam", Token: "tok-" + id, lastSeen: time.Now()}
		h.tokens["tok-"+id] = id
		h.mu.Unlock()
		return a
	}
	n := &askNetwork{hub: h, asker: joined("me", "Studio", "http://127.0.0.1:1")}
	var ids []string
	for _, name := range names {
		id := strings.ToLower(name[:1])
		ids = append(ids, id)
		o := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/version":
				w.Write([]byte(`{"version":"0.40.21"}`))
			case "/api/tags":
				w.Write([]byte(`{"models":[{"name":"mid:14b","model":"mid:14b","size":9000000000,"digest":"abc","details":{"parameter_size":"14B"}}]}`))
			case "/api/show":
				w.Write([]byte(`{"capabilities":["completion","thinking"],"model_info":{"general.architecture":"x","x.context_length":131072}}`))
			case "/api/ps":
				w.Write([]byte(`{"models":[]}`))
			case "/api/chat":
				var req map[string]any
				json.NewDecoder(r.Body).Decode(&req)
				if req["stream"] == false { // Chimera times its models by itself
					w.Write([]byte(`{"done":true}`))
					return
				}
				n.mu.Lock()
				n.got = append(n.got, req)
				n.now++
				n.most = max(n.most, n.now)
				n.mu.Unlock()
				time.Sleep(takes)
				n.mu.Lock()
				n.now--
				n.mu.Unlock()
				fmt.Fprintf(w, "%s\n", mustJSON(map[string]any{"message": map[string]string{"role": "assistant", "content": "From " + name + "."}, "done": true, "done_reason": "stop", "eval_count": 9, "eval_duration": 1e9, "prompt_eval_count": 40}))
			default:
				w.Write([]byte(`{}`))
			}
		}))
		t.Cleanup(o.Close)
		w := joined(id, name, o.URL)
		w.ollama.check()
		go w.node.membershipLoop()
		t.Cleanup(func() { w.quitOnce.Do(func() { close(w.quit) }) })
		if err := w.node.Connect(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { w.node.Disconnect("now") })
	}
	waitFor(t, "all of them to lend", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return !slices.ContainsFunc(ids, func(id string) bool { return !h.st.Devices[id].lending || len(h.st.Devices[id].models) == 0 })
	})
	return n
}

// Through a real network's host: two questions of one step for two computers that lend are written at the same time, without
// thinking, in a window with room for a whole answer that ends when it's full.
func TestQuestionsReachTwoComputersOfANetwork(t *testing.T) {
	n := newAskNetwork(t, time.Second, "Attic", "Loft")
	ts := &toolSet{app: n.asker, engine: "x", set: toolSetVersion, short: true}
	res := runStep(ts, stepCalls("ask_computer", askTask("the rules"), "ask_computer", askTask("the story")))
	both := res[0].Result + res[1].Result
	n.mu.Lock()
	defer n.mu.Unlock()
	if res[0].Error || res[1].Error || !strings.Contains(both, "The answer from mid:14b on Attic") || !strings.Contains(both, "From Loft.") || n.most != 2 || len(n.got) != 2 {
		t.Fatalf("%d at a time, %d asked: %s", n.most, len(n.got), mustJSON(res))
	}
	for _, r := range n.got {
		o, _ := r["options"].(map[string]any)
		if r["think"] != false || r["shift"] != false || o["num_predict"] != float64(jobRoom) || o["num_ctx"].(float64) < jobRoom {
			t.Errorf("asked with think %v, shift %v, %v", r["think"], r["shift"], o)
		}
	}
}

// Through one too: the only computer that lends is at a run that always has its next step at the host. Both questions of a step have
// their turn there, one after the other, and Stop takes one out of that line.
func TestQuestionsHaveTheirTurnBesideARealRun(t *testing.T) {
	n := newAskNetwork(t, 150*time.Millisecond, "Attic")
	was := []time.Duration{askTime, askTicks, askNet, askStands}
	askTime, askTicks, askNet, askStands = 5*time.Second, 20*time.Millisecond, 100*time.Millisecond, 200*time.Millisecond // two minutes are a second
	ctx, stop := context.WithCancel(context.Background())
	var run sync.WaitGroup
	defer func() {
		stop()
		run.Wait()
		askTime, askTicks, askNet, askStands = was[0], was[1], was[2], was[3]
	}()
	for range 2 {
		run.Add(1)
		go func() {
			defer run.Done()
			for ctx.Err() == nil {
				n.asker.runPrompt(ctx, submitReq{Model: "mid:14b", Target: "a", NotHere: true, Messages: []ChatMessage{{Role: "user", Content: "The run's next step."}}}, func(genEvent) {}, nil)
			}
		}()
	}
	waitFor(t, "the run to be at work", func() bool { n.mu.Lock(); defer n.mu.Unlock(); return len(n.got) > 2 })
	ts := &toolSet{app: n.asker, engine: "x", set: toolSetVersion, short: true}
	for i, c := range runStep(ts, stepCalls("ask_computer", askTask("the rules"), "ask_computer", askTask("the story"))) {
		if c.Error || !strings.HasPrefix(c.Result, "The answer from mid:14b on Attic") || c.Secs > 5 {
			t.Errorf("question %d, after %.1f s: %s", i+1, c.Secs, c.Result)
		}
	}

	asked, call := context.WithCancel(context.Background())
	defer call()
	said := make(chan string, 1)
	go func() {
		res, _, _ := ts.run(asked, "ask_computer", json.RawMessage(askTask("the names")))
		said <- res
	}()
	var step *hubStep
	waitFor(t, "a question to be in line", func() bool {
		n.hub.mu.Lock()
		defer n.hub.mu.Unlock()
		if i := slices.IndexFunc(n.hub.queue, func(st *hubStep) bool { return st.Messages[len(st.Messages)-1].Content == "the names" }); i >= 0 {
			step = n.hub.queue[i]
		}
		return step != nil
	})
	call()
	select {
	case res := <-said:
		if !strings.HasPrefix(res, "Stopped: the person stopped the reply") {
			t.Errorf("stopped in line: %s", res)
		}
	case <-time.After(3 * time.Second):
		t.Error("one in line doesn't hear of Stop")
	}
	waitFor(t, "the line to be without it", func() bool {
		n.hub.mu.Lock()
		defer n.hub.mu.Unlock()
		return step.Status == "cancelled" && !slices.Contains(n.hub.queue, step)
	})
}
