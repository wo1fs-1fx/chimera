package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A step for one computer that comes back ends at once, with that computer's own reason: nobody else may take
// it. (Dec 22 2026: a picture FX1 had no memory for waited 30 s for nobody, then failed with "No device that can
// run this is lending right now.", so neither the game's maker nor its model heard why.) A step for any computer
// goes on to the next one, as before.
func TestAStepForOneComputerEndsWhenItComesBack(t *testing.T) {
	h := helperTestHub(t)
	h.mu.Lock()
	h.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", online: true, lastSeen: time.Now()}
	h.st.Devices["x"], h.st.Devices["y"] = lender("x", "FX1", "Sam", midM), lender("y", "FX2", "Sam", midM)
	h.mu.Unlock()
	onIt := func(id, target string) (*hubStep, chan hubEvent) {
		ch := make(chan hubEvent, 8)
		st := &hubStep{ID: id, Model: midM.Name, Target: target, RequesterID: "a", RequesterOwner: "Sam", Status: "running", Assigned: "x", Attempts: 1,
			Created: time.Now(), LastProgress: time.Now(), Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{ch: {}}}
		h.mu.Lock()
		h.steps[id] = st
		h.mu.Unlock()
		return st, ch
	}
	back := func(id, body string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/v1/steps/"+id+"/fail", strings.NewReader(body))
		r.SetPathValue("id", id)
		rr := httptest.NewRecorder()
		h.handleFail(rr, r, h.st.Devices["x"])
		if rr.Code != 200 {
			t.Fatalf("%s: %d %s", id, rr.Code, rr.Body)
		}
	}
	heard := func(ch chan hubEvent) string { // each event it was told of, with its words
		var out []string
		for {
			select {
			case ev, ok := <-ch:
				if !ok {
					return strings.Join(out, " | ")
				}
				out = append(out, strings.TrimSpace(ev.Type+" "+ev.Reason+ev.Error))
			default:
				return strings.Join(out, " | ")
			}
		}
	}

	for _, c := range []struct{ id, reason, want string }{
		{"s1", "There's only 5 GB of memory free, too little to load Z-Image", "FX1: There's only 5 GB of memory free, too little to load Z-Image."},
		{"s2", "FX1 is running Engine One, which has its GPU", "FX1 is running Engine One, which has its GPU."},
		{"s3", "", "FX1 gave it back."},
		{"s4", "Unload big models and ask again.", "FX1: Unload big models and ask again."},
	} {
		st, ch := onIt(c.id, "x")
		back(c.id, `{"error":"`+c.reason+`","retryable":true}`)
		if st.Status != "failed" || st.Err != c.want {
			t.Errorf("%s: it's %s, %q; want failed, %q", c.id, st.Status, st.Err, c.want)
		}
		if got := heard(ch); got != "error "+c.want {
			t.Errorf("%s: its asker heard %q", c.id, got)
		}
	}

	// Any computer may do this one: it waits for the next, and FX1 isn't asked again.
	st, ch := onIt("s5", "")
	back("s5", `{"error":"no memory","retryable":true}`)
	if st.Status != "queued" || !st.Exclude["x"] || heard(ch) != "requeued no memory" {
		t.Errorf("a step for any computer: %s, %v", st.Status, st.Exclude)
	}

	// FX1 called its waiting request off in the moment a step went into it: it's handed that once more, since it's for
	// FX1 alone, and then its asker hears of it. One that any computer may do goes to another.
	for _, c := range []struct {
		id, target string
		tries      int
		want       string
	}{{"p1", "x", 1, "queued"}, {"p2", "x", 2, "failed"}, {"p3", "", 1, "queued"}} {
		st, ch := onIt(c.id, c.target)
		h.mu.Lock()
		st.Status, st.Attempts = "assigned", c.tries
		h.notPickedUpLocked(st, h.st.Devices["x"])
		h.mu.Unlock()
		if st.Status != c.want || st.Exclude["x"] != (c.id != "p1") || !strings.Contains(heard(ch), "FX1 didn't pick it up") {
			t.Errorf("%s: %s %q, not to FX1 again: %v", c.id, st.Status, st.Err, st.Exclude["x"])
		}
	}

	// FX1 goes away while it does one.
	gone, ch := onIt("s6", "x")
	h.mu.Lock()
	h.st.Devices["x"].lastSeen = time.Now().Add(-2 * offlineAfter)
	h.stop = make(chan struct{})
	h.mu.Unlock()
	over := make(chan struct{})
	go func() { defer close(over); h.monitor() }()
	defer func() { close(h.stop); <-over }()
	waitFor(t, "the step to end", func() bool { h.mu.Lock(); defer h.mu.Unlock(); return isTerminal(gone.Status) })
	h.mu.Lock()
	status, why := gone.Status, gone.Err
	h.mu.Unlock()
	if status != "failed" || why != "FX1 went offline." || heard(ch) != "error FX1 went offline." {
		t.Errorf("FX1 went away: %s, %q", status, why)
	}
}

// A step that no other computer can take says which had it and what became of that one, not only that none can.
func TestAStepNobodyElseCanTakeSaysWhoHadIt(t *testing.T) {
	h := helperTestHub(t)
	h.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", online: true, lastSeen: time.Now()}
	h.st.Devices["x"], h.st.Devices["y"] = lender("x", "Laptop", "Sam", midM), lender("y", "Mini", "Sam", bigM)
	step := func(id, on string) *hubStep {
		return &hubStep{ID: id, Model: midM.Name, RequesterID: "a", RequesterOwner: "Sam", Status: "running", Assigned: on, Attempts: 1,
			Created: time.Now(), LastProgress: time.Now(), Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
	}
	had, stopped, never := step("had", "x"), step("stopped", "x"), step("never", "")
	h.steps["had"], h.steps["stopped"], h.steps["never"] = had, stopped, never
	h.requeueLocked(had, "Laptop went offline", true)
	h.requeueLocked(stopped, "device stopped listening", false) // that one may take it again
	never.Status, h.queue = "queued", append(h.queue, never)
	h.st.Devices["x"].lending = false
	long := time.Now().Add(-time.Minute)
	had.unrunnable, stopped.unrunnable, never.unrunnable = long, long, long
	h.stop = make(chan struct{})
	over := make(chan struct{})
	go func() { defer close(over); h.monitor() }()
	defer func() { close(h.stop); <-over }()
	waitFor(t, "the steps to end", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return isTerminal(had.Status) && isTerminal(stopped.Status) && isTerminal(never.Status)
	})
	h.mu.Lock()
	defer h.mu.Unlock()
	none := "No device that can run this is lending right now."
	if had.Err != "Laptop went offline. No other device that can run this is lending right now." || stopped.Err != none || never.Err != none {
		t.Errorf("they say %q, %q and %q", had.Err, stopped.Err, never.Err)
	}
}

// The page says that a reply moved to another device once one has it, not while it looks for one
// (testdata/web_moved_test.js).
func TestThePageSaysAReplyMovedOnceItHas(t *testing.T) {
	pageAgrees(t, "web_moved_test.js", nil)
}
