package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Jobs go by what they really took, not by the speed a computer lists (Dec 21 2026: FX2's Qwen4
// listed 52 tokens a second and wrote 4.7, and Chimera kept giving it jobs). A computer and model
// that wrote at a quarter of its listed speed or less gets no job that doesn't name it while another
// could do it; one named still gets it, with a word; the list of computers says so; what's learned
// is kept; and a change there (its window lowered) gives it jobs again. Of two that both do jobs
// well, the quicker gets the next.
func TestJobsGoWhereTheyAreQuickest(t *testing.T) {
	qwen := ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 1048576, Caps: []string{"completion"}, TokS: 52}
	fx1, fx2 := pc("a", "FX1", qwen), pc("b", "FX2", qwen)
	ts, b := newJobBench(t, fx1, fx2)
	b.say = func(r submitReq, _ int) genEvent {
		if r.Target == "b" {
			return genEvent{Type: "done", Content: "slow answer", Tokens: 900, TokPerSec: 4.7}
		}
		return genEvent{Type: "done", Content: "quick answer", Tokens: 900, TokPerSec: 50}
	}
	// Nothing known yet: one job each.
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"one","task":"one"},{"name":"two","task":"two"}]}`); bad {
		t.Fatal(res)
	}
	if res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":10}`); !strings.HasPrefix(res, "2 of 2 jobs are over.") {
		t.Fatal(res)
	}
	if got := b.targets(); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("went to %v", got)
	}
	pace := ts.app.jobPace
	if r, slow := pace.slowNow(fx2, qwen); !slow || r.SlowTokS != 4.7 || r.Listed != 52 {
		t.Fatalf("FX2 isn't held out: %+v", r)
	}
	if _, slow := pace.slowNow(fx1, qwen); slow {
		t.Fatal("FX1 is held out")
	}
	// Now FX1 does them all, one at a time, with FX2 free.
	b.mu.Lock()
	b.got = nil
	b.mu.Unlock()
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"three","task":"three"},{"name":"four","task":"four"},{"name":"five","task":"five"}]}`); bad {
		t.Fatal(res)
	}
	toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	if got := b.targets(); strings.Join(got, "") != "aaa" {
		t.Fatalf("went to %v", got)
	}
	// So does one that names FX2, and it says why.
	b.mu.Lock()
	b.got = nil
	b.mu.Unlock()
	res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"named","task":"named","computer":"FX2"}]}`)
	if bad || !strings.Contains(res, "- named: ") || strings.Contains(res, "as you asked") {
		t.Fatal(res)
	}
	if res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":10}`); !strings.Contains(res, "named: done by m-a on FX1") || !strings.Contains(res, "; on the way, FX2's last job wrote 4.7 tokens a second, against the 52 it lists, so it went to another computer") || strings.Join(b.targets(), "") != "a" {
		t.Fatalf("%v: %s", b.targets(), res)
	}
	// Some hours later it's asked again when it's named, with a word, and not otherwise.
	key := workerKey(fx2.ID, qwen.Name)
	pace.mu.Lock()
	old := pace.m[key]
	old.Slow = time.Now().Add(-jobSlowNamed - time.Minute)
	pace.m[key] = old
	pace.mu.Unlock()
	res, _, bad = toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"six","task":"six","computer":"FX2"}]}`)
	if bad || !strings.Contains(res, "six goes to FX2 as you asked, though a job here wrote 4.7 tokens a second, against the 52 it lists: expect it to take long.") {
		t.Fatal(res)
	}
	toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	// The list says so.
	if res, _, _ := toolCall(t, ts, "start_jobs", `{"jobs":[]}`); !strings.Contains(res, "- FX2: qwen4:35b (35B, writes 52 tokens a second, up to 1024K of context, used when you name no model, a job here wrote 4.7 tokens a second") ||
		!strings.Contains(res, "- FX1: qwen4:35b (35B, writes 52 tokens a second, up to 1024K of context, used when you name no model, jobs here took about 0 s, writing 50.0 tokens a second)") {
		t.Fatal(res)
	}
	// Kept: Chimera knows it after a restart.
	again := NewJobPaceStore(ts.app.dataDir)
	if _, slow := again.slowNow(fx2, qwen); !slow {
		t.Fatal("forgotten")
	}
	if r, _ := again.get("a", qwen.Name); r.Jobs != 5 || r.TokS != 50 || r.Device != "FX1" {
		t.Fatalf("FX1: %+v", r)
	}
	// Its person lowers the window it lends Qwen4 with: it's given jobs again, to find out.
	lower := qwen
	lower.CtxMax = 65536
	if _, slow := again.slowNow(pc("b", "FX2", lower), lower); slow {
		t.Fatal("still held out after its window changed")
	}

	// Of two that do jobs well, the one jobs took less time on goes first, whatever they list.
	fast := ModelInfo{Name: "qwen4-iq3", ParamsB: 35, CtxMax: 65536, Caps: []string{"completion"}, TokS: 30}
	listed := ModelInfo{Name: "qwen3.8-flash-next", ParamsB: 80, CtxMax: 65536, Caps: []string{"completion"}, TokS: 60}
	ts2, b2 := newJobBench(t, pc("c", "FX4", listed), pc("d", "FX1", fast))
	ts2.app.jobPace.learn(pc("c", "FX4", listed), listed, 780, 22, false) // 13 minutes a job
	ts2.app.jobPace.learn(pc("d", "FX1", fast), fast, 300, 29, false)     // 5
	toolCall(t, ts2, "start_jobs", `{"jobs":[{"name":"critic","task":"critic"}]}`)
	toolCall(t, ts2, "job_results", `{"wait_seconds":10}`)
	if got := b2.targets(); len(got) != 1 || got[0] != "d" {
		t.Fatalf("the critic went to %v", got)
	}
}

// A job that names a computer found far too slow goes there all the same while the others are at work: on Dec 24 2026 one
// waited for a busy computer with the one it named free.
func TestAJobForASlowComputerDoesntWaitForABusyOne(t *testing.T) {
	qwen := ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 65536, Caps: []string{"completion"}, TokS: 50}
	fx1, fx2 := pc("a", "FX1", qwen), pc("b", "FX2", qwen)
	ts, b := newJobBench(t, fx1, fx2)
	b.say = func(r submitReq, _ int) genEvent {
		return genEvent{Type: "done", Content: "from " + r.Target, Tokens: 500, TokPerSec: map[string]float64{"a": 48, "b": 6}[r.Target]}
	}
	ts.app.jobPace.markSlow(fx2, qwen, 0)
	hold := make(chan struct{})
	b.gate["a"] = hold
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"long","task":"one"}]}`); bad || !strings.Contains(res, "- long: FX1") {
		t.Fatal(res)
	}
	res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"named","task":"two","computer":"FX2"}]}`)
	if bad || !strings.Contains(res, "- named: FX2") || !strings.Contains(res, "named goes to FX2 as you asked, though a job here ran out of its 45 min: expect it to take long.") {
		t.Fatal(res)
	}
	if res, _, _ = toolCall(t, ts, "job_results", `{"names":["named"],"wait_seconds":10}`); !strings.Contains(res, "- named: done by m-b on FX2") {
		t.Fatal(res)
	}
	close(hold)
	toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	// With the other free again it goes there, as before.
	if res, _, bad = toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"again","task":"three","computer":"FX2"}]}`); bad || strings.Contains(res, "as you asked") {
		t.Fatal(res)
	}
	if res, _, _ = toolCall(t, ts, "job_results", `{"names":["again"],"wait_seconds":10}`); !strings.Contains(res, "- again: done by m-a on FX1") {
		t.Fatal(res)
	}
	// One that has gone from the computer it named waits for any that's free, and says so.
	for id, want := range map[string]string{"b": "x: waiting for FX2 to try again (it crawled)", "": "x: waiting for a free computer to try again (it crawled)"} {
		if got := (&remoteJob{Name: "x", state: "waiting", Computer: id, ComputerWas: "FX2", why: "it crawled"}).line(); got != want {
			t.Errorf("%q: %s", id, got)
		}
	}
}

// A job a computer writes far slower than it lists goes on the way to another that could do it, one that
// named that computer too, unless it named a model no other has.
func TestACrawlingJobGoesToAnotherComputer(t *testing.T) {
	qwen := ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 65536, Caps: []string{"completion"}, TokS: 400}
	wasLook := jobSlowLook // first, so it's put back only once the bench's jobs are over
	jobSlowLook = 150 * time.Millisecond
	t.Cleanup(func() { jobSlowLook = wasLook })
	ts, b := newJobBench(t, pc("a", "FX2", qwen), pc("b", "FX1", qwen))
	ts.app.jobPace.learn(pc("b", "FX1", qwen), qwen, 900, 380, false) // FX1 has been slower to finish: FX2 goes first
	b.say = func(submitReq, int) genEvent {
		return genEvent{Type: "done", Content: "Reviewed.", Tokens: 50, TokPerSec: 380}
	}
	inner := askRunPrompt
	askRunPrompt = func(a *App, ctx context.Context, r submitReq, emit func(genEvent)) genEvent {
		if r.Target != "a" {
			return inner(a, ctx, r, emit)
		}
		// FX2 thinks at about 50 tokens a second, an eighth of the 400 it lists.
		b.mu.Lock()
		b.got = append(b.got, r)
		b.now["a"]++
		b.mu.Unlock()
		defer func() { b.mu.Lock(); b.now["a"]--; b.mu.Unlock() }()
		emit(genEvent{Type: "assigned", Model: "m-a"})
		for {
			select {
			case <-ctx.Done():
				return genEvent{Type: "cancelled"}
			case <-time.After(20 * time.Millisecond):
				emit(genEvent{Type: "delta", Thinking: "abc"})
			}
		}
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"critic","task":"Review it."}]}`); bad {
		t.Fatal(res)
	}
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	if !strings.Contains(res, "critic: done by m-b on FX1") || strings.Count(strings.Join(b.targets(), ""), "a") != 1 {
		t.Fatalf("%v: %s", b.targets(), res)
	}
	if r, slow := ts.app.jobPace.slowNow(pc("a", "FX2", qwen), qwen); !slow || r.SlowTokS <= 0 || r.SlowTokS > 100 {
		t.Fatalf("FX2: %+v", r)
	}
	// Named, before it was known to be slow: the same.
	forget := func() {
		ts.app.jobPace.mu.Lock()
		delete(ts.app.jobPace.m, workerKey("a", qwen.Name))
		ts.app.jobPace.mu.Unlock()
	}
	forget()
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"mine","task":"Mine.","computer":"FX2"}]}`)
	if res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":10}`); !strings.Contains(res, "mine: done by m-b on FX1") || !strings.Contains(res, "on the way, FX2 wrote ") || !strings.Contains(res, " tokens a second, against the 400 it lists, so it went to another computer") {
		t.Fatal(res)
	}
	// With a model only FX2 has, it stays, crawling.
	forget()
	own := qwen
	own.Name = "own:35b"
	b.mu.Lock()
	b.ds = []DeviceView{pc("a", "FX2", own), pc("b", "FX1", qwen)}
	b.mu.Unlock()
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"only","task":"Only.","computer":"FX2","model":"own:35b"}]}`)
	time.Sleep(600 * time.Millisecond)
	res, _, _ = toolCall(t, ts, "job_results", `{"names":["only"]}`)
	if !strings.Contains(res, "only: m-a on FX2 is working on it (") || !strings.Contains(res, " tokens a second)") {
		t.Fatal(res)
	}
}

// A job whose computer hasn't written a word of it long after it should have goes to another once one is free,
// and an engine that asks for all its jobs gets the ones that are done without waiting for the last.
func TestASilentJobGoesToAFreeComputer(t *testing.T) {
	qwen := ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 65536, Caps: []string{"completion"}, TokS: 40}
	wasSilent, wasRate, wasMore := jobSilent, jobReadRate, jobsAllMore
	jobSilent, jobReadRate, jobsAllMore = 200*time.Millisecond, 1_000_000, 300*time.Millisecond
	t.Cleanup(func() { jobSilent, jobReadRate, jobsAllMore = wasSilent, wasRate, wasMore })
	ts, b := newJobBench(t, pc("a", "FX2", qwen), pc("b", "FX1", qwen))
	ts.set = toolSetSite
	never, later := make(chan struct{}), make(chan struct{})
	defer close(never)
	b.gate["a"], b.gate["b"] = never, later
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"stuck","task":"One.","computer":"FX2"},{"name":"long","task":"Two.","computer":"FX1"}]}`)
	time.Sleep(700 * time.Millisecond)
	if res, _, _ := toolCall(t, ts, "job_results", `{"names":["stuck"]}`); !strings.Contains(res, "- stuck: m-a on FX2 is working on it") {
		t.Fatalf("moved with nothing free: %s", res)
	}
	close(later) // FX1 is done with its own, and free
	res, _, _ := toolCall(t, ts, "job_results", `{"names":["stuck"],"wait_seconds":20}`)
	res, _, _ = toolCall(t, ts, "job_results", `{"names":["stuck","long"]}`)
	if !strings.Contains(res, "2 of 2 jobs are over.") || !strings.Contains(res, "- stuck: done by m-b on FX1") || !strings.Contains(res, "; on the way, FX2 hadn't written a word of it after ") || !strings.Contains(res, ", so it went to another computer") {
		t.Fatalf("%v: %s", b.targets(), res)
	}
	if _, slow := ts.app.jobPace.slowNow(pc("a", "FX2", qwen), qwen); slow {
		t.Error("a computer that was only busy is held out as slow")
	}
	// All of them, with one that never ends (it names a model only its computer has).
	own := qwen
	own.Name = "own:35b"
	b.mu.Lock()
	b.ds = []DeviceView{pc("a", "FX2", own), pc("b", "FX1", qwen)}
	b.mu.Unlock()
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"endless","task":"Three.","model":"own:35b"},{"name":"quick","task":"Four.","computer":"FX1"}]}`)
	t0 := time.Now()
	res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":20,"wait_for":"all"}`)
	if took := time.Since(t0); took < 250*time.Millisecond || took > 5*time.Second || !strings.Contains(res, "- quick: done by m-b on FX1") || !strings.Contains(res, "- endless: ") || !strings.Contains(res, "is working on it") {
		t.Fatalf("after %s: %s", took, res)
	}
	// With nothing new, it waits as long as it was asked to.
	t0 = time.Now()
	toolCall(t, ts, "job_results", `{"wait_seconds":1,"wait_for":"all"}`)
	if took := time.Since(t0); took < 900*time.Millisecond {
		t.Errorf("came back after %s with nothing new", took)
	}
	// It stays where it is when the only other computer has a small model, and once it's being written.
	tiny := ModelInfo{Name: "tiny:2b", ParamsB: 2, CtxMax: 65536, Caps: []string{"completion"}, TokS: 100}
	b.mu.Lock()
	b.ds = []DeviceView{pc("c", "FX3", qwen), pc("d", "FX5", tiny)}
	b.gate["c"] = never
	b.mu.Unlock()
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"big","task":"Six."}]}`)
	time.Sleep(500 * time.Millisecond)
	if res, _, _ = toolCall(t, ts, "job_results", `{"names":["big"]}`); !strings.Contains(res, "- big: m-c on FX3 is working on it") {
		t.Errorf("moved to a small model: %s", res)
	}
	slow := pc("f", "FX7", qwen) // nor does it go to one found far too slow
	ts.app.jobPace.markSlow(slow, qwen, 1)
	b.mu.Lock()
	b.ds = []DeviceView{pc("c", "FX3", qwen), slow}
	b.mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	if res, _, _ = toolCall(t, ts, "job_results", `{"names":["big"]}`); !strings.Contains(res, "- big: m-c on FX3 is working on it") {
		t.Errorf("moved to a slow one: %s", res)
	}
	inner := askRunPrompt
	askRunPrompt = func(a *App, ctx context.Context, r submitReq, emit func(genEvent)) genEvent {
		if r.Target != "e" {
			return inner(a, ctx, r, emit)
		}
		emit(genEvent{Type: "assigned", Model: "m-e"})
		for range 25 {
			select {
			case <-ctx.Done():
				return genEvent{Type: "cancelled"}
			case <-time.After(20 * time.Millisecond):
				emit(genEvent{Type: "delta", Content: "words "})
			}
		}
		return genEvent{Type: "done", Content: "words", Tokens: 50, TokPerSec: 40}
	}
	b.mu.Lock()
	b.ds = []DeviceView{pc("e", "FX6", qwen), pc("b", "FX1", qwen)}
	b.mu.Unlock()
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"steady","task":"Seven.","computer":"FX6"}]}`)
	if res, _, _ = toolCall(t, ts, "job_results", `{"names":["steady"],"wait_seconds":20}`); !strings.Contains(res, "- steady: done by m-e on FX6 in 1 s (50 tokens at 40.0 a second)\n") {
		t.Errorf("one being written was moved: %s", res)
	}
	// Set 11 waits for all of them, as its words say.
	ts.set = toolSetSteps
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"five","task":"Five.","computer":"FX1"}]}`)
	t0 = time.Now()
	toolCall(t, ts, "job_results", `{"wait_seconds":1,"wait_for":"all"}`)
	if took := time.Since(t0); took < 900*time.Millisecond {
		t.Errorf("set 11 came back after %s", took)
	}
}
