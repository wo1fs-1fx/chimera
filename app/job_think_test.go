package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// thinkers is a job bench whose computers think: run is what each request does, given how many came
// before it (0 for the first). It sends what it writes with emit, as a computer's reply streams in.
func thinkers(t *testing.T, run func(r submitReq, n int, ctx context.Context, emit func(genEvent)) genEvent, ds ...DeviceView) (*toolSet, *jobBench) {
	t.Helper()
	ts, b := newJobBench(t, ds...)
	askRunPrompt = func(_ *App, ctx context.Context, r submitReq, emit func(genEvent)) genEvent {
		b.mu.Lock()
		n := len(b.got)
		b.got = append(b.got, r)
		b.mu.Unlock()
		emit(genEvent{Type: "assigned", Model: firstOf(r.Model, "qwen4"), Device: r.Target})
		return run(r, n, ctx, emit)
	}
	return ts, b
}

func (b *jobBench) requests() []submitReq {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]submitReq(nil), b.got...)
}

var jQwen = ModelInfo{Name: "qwen4", ParamsB: 35, CtxMax: 131072, Engine: true, Caps: []string{"completion", "thinking"},
	ThinkLevels: []string{"off", "low", "medium", "high"}, ThinkDefault: "high", TokS: 59}

const jobMusing = "The fog hides the temple, so its far plane is wrong. The stairs float. "

// A review that fills its room while it's still thinking isn't made again from nothing: the same
// computer's model is asked, with its thinking off, to answer from the thinking it had done, after
// the very words it was first sent; its line says so, and the time is counted as the job's. (Dec 21
// 2026: eight of eight reviews that ran to their end thinking came back empty and were made again,
// 125 minutes of them, and nothing said so.)
func TestAJobThatOnlyThoughtAnswersFromIt(t *testing.T) {
	ts, b := thinkers(t, func(r submitReq, n int, _ context.Context, emit func(genEvent)) genEvent {
		if r.Think != "off" {
			for range 40 {
				emit(genEvent{Type: "delta", Thinking: jobMusing})
			}
			return genEvent{Type: "done", Tokens: 20535, TokPerSec: 59, DoneReason: "length"}
		}
		emit(genEvent{Type: "delta", Content: "1. The fog hides the temple."})
		return genEvent{Type: "done", Tokens: 900, TokPerSec: 58}
	}, pc("a", "FX1", jQwen))
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"critic","task":"Find what's wrong with the page.","think":"high"}]}`); bad {
		t.Fatal(res)
	}
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	if !strings.Contains(res, "critic: done by qwen4 on FX1 in 0 s (900 tokens at 58.0 a second, thinking high); on the way, its thinking filled the room it had; it answered from that thinking\n") ||
		!strings.Contains(res, "1. The fog hides the temple.") {
		t.Fatal(res)
	}
	got := b.requests()
	if len(got) != 2 {
		t.Fatalf("asked %d times", len(got))
	}
	first, then := got[0], got[1]
	if first.Think != "high" || first.NeedCtx < jobRoom+jobThinkRoom || first.NeedCtx > jobRoom+jobThinkRoom+4096 {
		t.Fatalf("first asked at thinking %q with %d tokens", first.Think, first.NeedCtx)
	}
	words := then.Messages[1].Content
	if then.Target != "a" || then.Model != "qwen4" || then.Think != "off" || then.Messages[0] != first.Messages[0] ||
		!strings.HasPrefix(words, first.Messages[1].Content+"\n\n"+jobCarryMark+": your thinking filled the room you had.") || !strings.Contains(words, strings.TrimSpace(jobMusing)) {
		t.Fatalf("then asked %+v", then)
	}
	if r, ok := ts.app.jobPace.get("a", "qwen4"); !ok || r.Jobs != 1 || r.Secs >= jobWasted {
		t.Fatalf("its time there: %+v", r)
	}
}

// A job may only think so long: then it's stopped and answers from what it had thought, on the
// same computer; while it does, its line says so. A chat stopped meanwhile stops it for good.
func TestAJobMayOnlyThinkSoLong(t *testing.T) {
	was := jobThinkTime
	jobThinkTime = 150 * time.Millisecond
	t.Cleanup(func() { jobThinkTime = was })
	gate := make(chan struct{})
	thinks := func(ctx context.Context, emit func(genEvent)) genEvent {
		for {
			select {
			case <-ctx.Done():
				return genEvent{Type: "cancelled"}
			case <-time.After(5 * time.Millisecond):
				emit(genEvent{Type: "delta", Thinking: jobMusing})
			}
		}
	}
	ts, b := thinkers(t, func(r submitReq, n int, ctx context.Context, emit func(genEvent)) genEvent {
		if n == 0 {
			return thinks(ctx, emit)
		}
		select {
		case <-gate:
		case <-ctx.Done():
			return genEvent{Type: "cancelled"}
		}
		emit(genEvent{Type: "delta", Content: "1. The stairs float."})
		return genEvent{Type: "done", Tokens: 700, TokPerSec: 9}
	}, pc("a", "FX4", jQwen))
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"critic","task":"Review it.","think":"medium"}]}`)
	waitFor(t, "asked to answer", func() bool { return len(b.requests()) == 2 })
	res, _, _ := toolCall(t, ts, "job_results", `{}`)
	if !strings.Contains(res, "critic: qwen4 on FX4 is working on it (0 s so far, thinking medium); on the way, it had only thought for 0 seconds; it's answering from that thinking now") {
		t.Fatal(res)
	}
	close(gate)
	res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	if !strings.Contains(res, "critic: done by qwen4 on FX4") || !strings.Contains(res, "it answered from that thinking\n") || !strings.Contains(res, "1. The stairs float.") {
		t.Fatal(res)
	}
	if got := b.requests(); len(got) != 2 || got[1].Think != "off" || !strings.Contains(got[1].Messages[1].Content, "you had only thought for ") {
		t.Fatalf("%+v", got)
	}
}

func TestAJobStoppedWhileItThinksStaysStopped(t *testing.T) {
	stopped := func(t *testing.T, end func(ctx context.Context, emit func(genEvent)) genEvent, halted func(ej *engineJobs)) {
		thinking := make(chan struct{}, 2)
		ts, b := thinkers(t, func(r submitReq, n int, ctx context.Context, emit func(genEvent)) genEvent {
			for range 40 {
				emit(genEvent{Type: "delta", Thinking: jobMusing})
			}
			if n == 0 {
				defer func() { thinking <- struct{}{} }()
			}
			return end(ctx, emit)
		}, pc("a", "FX1", jQwen), pc("b", "FX2", jQwen))
		toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"critic","task":"Review it."}]}`)
		halted(ts.jobs)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		over := make(chan struct{})
		go func() {
			defer close(over)
			ts.jobs.settle(ctx, genEvent{Type: "done"})
		}()
		select {
		case <-over:
		case <-time.After(5 * time.Second):
			t.Fatal("the chat didn't stop")
		}
		<-thinking
		time.Sleep(100 * time.Millisecond)
		if got := b.requests(); len(got) != 1 {
			t.Fatalf("a stopped chat's job was asked %d times", len(got))
		}
	}
	t.Run("its last word comes as it's stopped", func(t *testing.T) {
		stopped(t, func(ctx context.Context, _ func(genEvent)) genEvent {
			<-ctx.Done()
			return genEvent{Type: "done", DoneReason: "length"}
		}, func(*engineJobs) {})
	})
	// Its time to think has just run out, and it's about to be asked to answer.
	t.Run("as its time to think runs out", func(t *testing.T) {
		was := jobThinkTime
		jobThinkTime = 30 * time.Millisecond
		t.Cleanup(func() { jobThinkTime = was })
		out, let := make(chan struct{}), make(chan struct{})
		once := false
		stopped(t, func(ctx context.Context, emit func(genEvent)) genEvent {
			for ctx.Err() == nil {
				time.Sleep(5 * time.Millisecond)
				emit(genEvent{Type: "delta", Thinking: jobMusing})
			}
			if !once { // the first request: its computer's word comes only once the chat was stopped too
				once = true
				close(out)
				<-let
			}
			return genEvent{Type: "cancelled"}
		}, func(ej *engineJobs) {
			<-out
			go func() {
				for halted := false; !halted; time.Sleep(time.Millisecond) {
					ej.mu.Lock()
					halted = len(ej.jobs) == 0 || ej.jobs[0].halted
					ej.mu.Unlock()
				}
				close(let)
			}()
		})
	})
}

// One that gives nothing from its thinking either goes to another computer, with that thinking;
// with none left it says all that became of it. A job that gave nothing at all, no thinking either,
// is asked once more with its thinking off, as before, and its line says that too.
func TestAJobThatNeverAnswersSaysWhy(t *testing.T) {
	ts, b := thinkers(t, func(r submitReq, n int, _ context.Context, emit func(genEvent)) genEvent {
		task, _, _ := strings.Cut(r.Messages[1].Content, "\n")
		switch {
		case task == "silent" && r.Think != "off":
			return genEvent{Type: "done"}
		case task == "silent":
			emit(genEvent{Type: "delta", Content: "Here."})
			return genEvent{Type: "done"}
		case r.Think != "off":
			for range 40 {
				emit(genEvent{Type: "delta", Thinking: jobMusing})
			}
			return genEvent{Type: "done", DoneReason: "stop"}
		case task == "elsewhere" && r.Target == "b":
			emit(genEvent{Type: "delta", Content: "From FX2."})
		}
		return genEvent{Type: "done"}
	}, pc("a", "FX1", jQwen), pc("b", "FX2", ModelInfo{Name: "big:27b", ParamsB: 27, CtxMax: 65536, Caps: []string{"completion", "thinking"}, TokS: 10}))
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"elsewhere","task":"elsewhere","think":"high"}]}`)
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	if !strings.Contains(res, "elsewhere: done by ") || !strings.Contains(res, " on FX2 in ") || !strings.Contains(res, "From FX2.") ||
		!strings.Contains(res, "; on the way, it stopped after its thinking, then FX1 answered with nothing; it answered from that thinking") {
		t.Fatal(res)
	}
	got := b.requests()
	if len(got) != 3 || got[2].Target != "b" || got[2].Think != "off" || !strings.Contains(got[2].Messages[1].Content, jobCarryMark+": you stopped after your thinking.") {
		t.Fatalf("%+v", got)
	}
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"never","task":"never","think":"high","computer":"FX1"},{"name":"silent","task":"silent","think":"low","computer":"FX2"}]}`)
	res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":10,"names":["never","silent"]}`)
	if !strings.Contains(res, "never: not done: FX1 answered with nothing; on the way, it stopped after its thinking, then FX1 answered with nothing, then FX1 answered with nothing") ||
		!strings.Contains(res, "silent: done by qwen4 on FX2 in 0 s; on the way, FX2 answered with nothing") {
		t.Fatal(res)
	}
}

// The room a job has goes by how much its model will think.
func TestAJobsRoomFollowsItsThinking(t *testing.T) {
	plain := ModelInfo{Name: "mid:8b", Caps: []string{"completion"}}
	quiet := ModelInfo{Name: "m", Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "high"}, ThinkDefault: "off"}
	unsaid := ModelInfo{Name: "m", Caps: []string{"completion", "thinking"}} // its computer doesn't say its levels
	for _, c := range []struct {
		m     ModelInfo
		think string
		want  int
	}{
		{plain, "", jobRoom}, {jQwen, "off", jobRoom}, {jQwen, "low", jobRoom + jobThinkRoomLow}, {jQwen, "medium", jobRoom + jobThinkRoom},
		{jQwen, "", jobRoom + jobThinkRoom}, {jQwen, "xhigh", jobRoom + jobThinkRoomMax}, {quiet, "", jobRoom}, {quiet, "high", jobRoom + jobThinkRoom}, {unsaid, "", jobRoom + jobThinkRoom},
	} {
		if got := jobRoomFor(c.m, c.think); got != c.want {
			t.Errorf("%s thinking %q: %d, not %d", c.m.Name, c.think, got, c.want)
		}
	}
	// Never more than its window leaves: a small one is filled, and the request says so.
	small := jQwen
	small.CtxMax = 32768
	ts, b := thinkers(t, func(submitReq, int, context.Context, func(genEvent)) genEvent {
		return genEvent{Type: "error", Error: "enough"}
	}, pc("a", "FX1", small))
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"critic","task":"Review it.","think":"high"}]}`)
	toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	if got := b.requests(); len(got) == 0 || got[0].NeedCtx != 32768 {
		t.Fatalf("%+v", got)
	}
}

// A computer that lends an engine gives a step the window its asker says it needs, when the
// engine's ladder has one: a review with room to think starts at the long version, a short job at
// the fast one. (FX1's Qwen4 had 128K and gave every review 32K, which it filled thinking.)
func TestALentEngineStartsWithTheWindowAStepNeeds(t *testing.T) {
	a, logs := ladderApp(t, func(fast, long *EngineSpec) { fast.Lend, long.Lend = true, true })
	ask := func(numCtx int) genEvent {
		run, why := a.node.engineRunFor("fast", &Assignment{Think: "high", NumCtx: numCtx})
		if why != "" || run.Window != numCtx {
			t.Fatalf("%q %+v", why, run)
		}
		return a.engines.RunWith(context.Background(), "fast", []ChatMessage{{Role: "user", Content: "Review it."}}, run, func(genEvent) {})
	}
	if ev := ask(8192); ev.Type != "done" || len(requestsIn(t, logs["fast"])) != 1 || len(requestsIn(t, logs["long"])) != 0 {
		t.Fatalf("a short job: %+v", ev)
	}
	if ev := ask(65536); ev.Type != "done" || len(requestsIn(t, logs["long"])) != 1 {
		t.Fatalf("a review: %+v, the long version asked %d times", ev, len(requestsIn(t, logs["long"])))
	}
	if r := requestsIn(t, logs["long"])[0]; r["_context"] != "65536" {
		t.Fatalf("its window: %v", r["_context"])
	}
}

// A job whose one request came to nothing says why once, not again as something on the way.
func TestAJobsLineSaysWhyOnce(t *testing.T) {
	j := &remoteJob{Name: "poem", state: "failed", why: "FX2 went offline"}
	j.tell("FX2 went offline", 12*time.Minute)
	if got := j.line(); got != "poem: not done: FX2 went offline" {
		t.Error(got)
	}
	j.tell("FX1 answered with nothing", 0)
	if got := j.line(); got != "poem: not done: FX2 went offline; on the way, FX2 went offline (12 min), then FX1 answered with nothing" {
		t.Error(got)
	}
}

// A job with tools whose message is all thinking isn't sent on again and again, each time to think anew (ten minutes a
// time on Dec 24 2026): with nothing written yet it answers from its thinking, with all it has read still there, and with
// some of its answer written it goes on with the rest. Without thinking, both.
func TestAJobWithToolsThatOnlyThoughtGoesOnWithout(t *testing.T) {
	newWebStandIns(t)
	for name, c := range map[string]struct {
		says []string // THINKS: a message of thinking alone, cut off at its length limit
		met  string   // what the last request ends with
		want string
	}{
		"nothing written yet": {[]string{jobCall("web_search", `{"query": "one"}`), "THINKS", "1. The fog hides the temple."}, jobCarryMark, "1. The fog hides the temple."},
		"a part written": {[]string{"<part>\n## One\nIt's right.\n</part>\n" + jobCall("web_search", `{"query": "two"}`), "THINKS", "<part>\n## Two\nToo.\n</part>"},
			"[Chimera: that message was cut off there", "## One\nIt's right.\n\n## Two\nToo."},
	} {
		t.Run(name, func(t *testing.T) {
			turn := 0
			ts, b := handsBench(t, nil, pc("a", "FX1", jQwen))
			b.say = func(r submitReq, _ int) genEvent {
				say := "done"
				if turn < len(c.says) {
					say = c.says[turn]
				}
				turn++
				if say == "THINKS" {
					return genEvent{Type: "done", Tokens: 10820, TokPerSec: 21, DoneReason: "length"}
				}
				return genEvent{Type: "done", Content: say, Tokens: 50, TokPerSec: 25}
			}
			was := askRunPrompt
			askRunPrompt = func(a *App, ctx context.Context, r submitReq, emit func(genEvent)) genEvent {
				if turn < len(c.says) && c.says[turn] == "THINKS" {
					for range 40 {
						emit(genEvent{Type: "delta", Thinking: jobMusing})
					}
				}
				return was(a, ctx, r, emit)
			}
			t.Cleanup(func() { askRunPrompt = was })
			if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"critic","task":"Find what's wrong with the page.","think":"high","web":true}]}`); bad {
				t.Fatal(res)
			}
			waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
			res, _, _ := toolCall(t, ts, "job_results", `{}`)
			got := b.requests()
			if !strings.Contains(res, c.want) || len(got) < 3 || len(got) > 4 {
				t.Fatalf("%d turns: %s", len(got), res)
			}
			before, after := got[1], got[2]
			last, talk := after.Messages[len(after.Messages)-1], fmt.Sprint(after.Messages)
			if before.Think != "high" || after.Think != "off" || !strings.Contains(last.Content, c.met) || strings.Contains(talk, "cut off there, at") && c.met == jobCarryMark {
				t.Errorf("asked at %q, then at %q with:\n%s", before.Think, after.Think, last.Content)
			}
			if !strings.Contains(talk, "Web results for") {
				t.Errorf("what it had read is gone:\n%s", talk)
			}
		})
	}
}
