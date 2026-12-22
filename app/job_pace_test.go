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
	// One that names FX2 goes there, with a word.
	res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"six","task":"six","computer":"FX2"}]}`)
	if bad || !strings.Contains(res, "six goes to FX2 as you asked, though a job here wrote 4.7 tokens a second, against the 52 it lists, so it gets no job that doesn't name it until ") {
		t.Fatal(res)
	}
	toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	// The list says so.
	if res, _, _ := toolCall(t, ts, "start_jobs", `{"jobs":[]}`); !strings.Contains(res, "- FX2: qwen4:35b (35B, about 52 tokens a second, up to 1024K of context, used when you name no model, a job here wrote 4.7 tokens a second") ||
		!strings.Contains(res, "- FX1: qwen4:35b (35B, about 52 tokens a second, up to 1024K of context, used when you name no model, jobs here took about 0 s, writing 50.0 tokens a second)") {
		t.Fatal(res)
	}
	// Kept: Chimera knows it after a restart.
	again := NewJobPaceStore(ts.app.dataDir)
	if _, slow := again.slowNow(fx2, qwen); !slow {
		t.Fatal("forgotten")
	}
	if r, _ := again.get("a", qwen.Name); r.Jobs != 4 || r.TokS != 50 || r.Device != "FX1" {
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

// A job a computer writes far slower than it lists goes on the way to another that could do it, if
// it named none; one that named that computer stays there.
func TestACrawlingJobGoesToAnotherComputer(t *testing.T) {
	qwen := ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 65536, Caps: []string{"completion"}, TokS: 400}
	wasLook := jobSlowLook // first, so it's put back only once the bench's jobs are over
	jobSlowLook = 150 * time.Millisecond
	t.Cleanup(func() { jobSlowLook = wasLook })
	ts, b := newJobBench(t, pc("a", "FX2", qwen), pc("b", "FX1", qwen))
	ts.app.jobPace.learn(pc("b", "FX1", qwen), qwen, 900, 380, false) // FX1 has been slower to finish: FX2 goes first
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
	// Named, it stays, crawling.
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"mine","task":"Mine.","computer":"FX2"}]}`)
	time.Sleep(600 * time.Millisecond)
	res, _, _ = toolCall(t, ts, "job_results", `{"names":["mine"]}`)
	if !strings.Contains(res, "mine: m-a on FX2 is working on it (") || !strings.Contains(res, " tokens a second)") {
		t.Fatal(res)
	}
}
