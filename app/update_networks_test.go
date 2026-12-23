package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strconv"
	"testing"
)

// another is a second network, whose host knows the same key.
func (r *updateRig) another(t *testing.T) *updateRig {
	t.Helper()
	o := newUpdateRig(t)
	o.key, o.host.updates.store.keys = r.key, onlyKey(r.key)
	return o
}

func TestWhatAHostAsksForEndsWithItsNetwork(t *testing.T) {
	r := newWaitRig(t)
	next := r.another(t)
	job := func() *updateJob {
		r.u.mu.Lock()
		defer r.u.mu.Unlock()
		return r.u.job
	}
	asked := func(on *updateRig) {
		t.Helper()
		on.join(t, r.a, "FX2")
		eventually(t, "the host has the update", func() bool { on.beat(r.a); return on.host.updates.store.madeAt(stampB) != nil })
		if n, err := on.host.updates.Send([]string{r.a.config().DeviceID}, false); n != 1 {
			t.Fatal(err)
		}
		on.beat(r.a)
		r.waits(t, "a model is being downloaded")
	}
	done := r.a.underWay("a model is being downloaded")
	asked(r.updateRig)

	// Its hub had forgotten this computer, which joins it again: that's the same network.
	was := job()
	if err := r.a.joinNetwork(addrOf(r.srv), r.hub.Invite(), "Alex", "FX2"); err != nil {
		t.Fatal(err)
	}
	if job() != was {
		t.Error("it was called off, and the network is the same one")
	}

	r.a.node.mu.Lock()
	late := r.a.node.snap // an answer that's still on its way
	r.a.node.mu.Unlock()
	if late.Update == nil {
		t.Fatal("there's no order in it")
	}
	r.a.leaveNetwork()
	if job() != nil || r.status(r.a).State != "" {
		t.Errorf("it has left the network, and the update goes on: %+v", r.status(r.a))
	}
	r.u.heard(late)
	if job() != nil {
		t.Error("an answer that was on its way began it again")
	}

	asked(next)
	if err := r.a.joinNetwork(addrOf(r.srv), r.hub.Invite(), "Alex", "FX2"); err != nil { // without leaving that one
		t.Fatal(err)
	}
	if job() != nil {
		t.Error("it's in another network, and the update goes on")
	}
	done()
	r.stays(t)

	// What its own person asked for goes on.
	done = r.a.underWay("a chat is being compacted")
	r.press(t)
	r.waits(t, "a chat is being compacted")
	r.a.leaveNetwork()
	r.waits(t, "a chat is being compacted")
	done()
	r.quits(t)
}

// "Update all" has the host wait for the others, and then it has none any more.
func TestTheHostsTurnEndsWithItsNetwork(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	defer fx2.underWay("something")()
	r.put(t, r.host, stampB)
	if n, err := r.host.updates.Send(nil, true); n != 2 {
		t.Fatalf("asked %d: %v", n, err)
	}
	r.beat(fx2)
	state := func() (note updateNote, words string) {
		b, _ := os.ReadFile(r.host.updates.notePath())
		_ = json.Unmarshal(b, &note)
		if row := r.host.updates.view(nil).Mine; row != nil {
			words = row.Words
		}
		return note, words
	}
	if note, words := state(); note.HostTurn != stampB || words != "Waiting: the other computers go first" {
		t.Fatalf("it doesn't wait for its turn: %+v, %q", note, words)
	}
	_, port, _ := net.SplitHostPort(addrOf(r.srv))
	r.hub.mu.Lock()
	r.hub.port, _ = strconv.Atoi(port)
	r.hub.mu.Unlock()
	r.host.stopHosting()
	if note, words := state(); note.HostTurn != "" || words == "Waiting: the other computers go first" || r.status(r.host).State != "" {
		t.Errorf("it hosts nothing any more: %+v, %q, %+v", note, words, r.status(r.host))
	}
}

func TestAnUpdatePutHereIsOfferedInTheNextNetworkToo(t *testing.T) {
	r := newUpdateRig(t)
	second, third := r.another(t), r.another(t)
	fx2 := r.app(t, stampA)
	r.put(t, fx2, stampB)
	in := func(o *updateRig) {
		t.Helper()
		o.join(t, fx2, "FX2")
		eventually(t, "the network's host to have it", func() bool { o.beat(fx2); return o.host.updates.store.madeAt(stampB) != nil })
	}
	in(r)
	fx2.leaveNetwork()
	in(second)
	in(third) // without leaving that one
	for i, o := range []*updateRig{r, second, third} {
		if n := o.seen.count("POST /v1/update/offer"); n != 1 {
			t.Errorf("offered %d times in network %d", n, i+1)
		}
	}
}

// Lending that an update has stopped was for the network the computer is in.
func TestLendingEndsWithTheNetwork(t *testing.T) {
	r := newWaitRig(t)
	next := r.another(t)
	r.join(t, r.a, "FX2")
	stopped := func() (lends func() bool) {
		t.Helper()
		lends = r.lends(t, r.a)
		r.u.windDown()
		eventually(t, "it has stopped", func() bool { return !lends() })
		if !r.u.lendsAfter() {
			t.Fatal("it wouldn't lend again")
		}
		return lends
	}
	lends := stopped()
	next.join(t, r.a, "FX2")
	if r.u.lendsAfter() || r.a.workNow().Lending {
		t.Error("the next Chimera would lend in the other network")
	}
	r.u.takeUp()
	if lends() {
		t.Error("it lends in the other network")
	}

	lends = stopped()
	slow := func(w http.ResponseWriter, q *http.Request, hub http.Handler) {
		if q.URL.Path == "/v1/leave" {
			r.u.takeUp() // the update waits for something else just then
		}
		hub.ServeHTTP(w, q)
	}
	next.between.Store(&slow)
	r.a.leaveNetwork()
	if lends() || r.u.lendsAfter() {
		t.Error("it lends, and is in no network")
	}
}
