package main

import (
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

// A picture is still made on a computer whose Ollama has no place left.
func TestAHeadStillRunsBesideAFullOllama(t *testing.T) {
	h, asker := testHubWithPlugins(t, shadowPlugin)
	w := h.st.Devices["w"]
	m := midM
	m.Places = 1
	w.slots, w.models = 2, []ModelInfo{m}
	h.steps["s"] = &hubStep{ID: "s", Status: "running", Assigned: "w", RunModel: "mid:8b", LastProgress: time.Now()}
	h.waiters["w"] = &waiter{deviceID: "w", ch: make(chan *hubStep, 1)}
	if st, rr := submitStep(t, h, asker, `{"kind":"run_plugin","plugin":"perspective-shadow","input":{}}`); st == nil || st.Status != "assigned" {
		t.Errorf("%+v %s", st, rr.Body)
	}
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
}
