package main

import (
	"bytes"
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
	hears := func(on *updateRig) {
		t.Helper()
		c, err := r.a.node.client()
		if err != nil {
			t.Fatal(err)
		}
		r.a.node.tell(r.a.config(), c, on.says(r.a))
	}
	asked := func(on *updateRig) {
		t.Helper()
		on.join(t, r.a, "FX2")
		eventually(t, "the host has the update", func() bool { on.beat(r.a); return on.host.updates.store.madeAt(stampB) != nil })
		if n, err := on.host.updates.Send([]string{r.a.config().DeviceID}, false); n != 1 {
			t.Fatal(err)
		}
		hears(on)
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

	// It leaves the network while an answer of the host's is on its way.
	leaves := func(w http.ResponseWriter, q *http.Request, hub http.Handler) {
		hub.ServeHTTP(w, q)
		if q.URL.Path == "/v1/heartbeat" {
			r.a.leaveNetwork()
			if job() != nil || r.status(r.a).State != "" {
				t.Errorf("it has left the network, and the update goes on: %+v", r.status(r.a))
			}
		}
	}
	r.between.Store(&leaves)
	hears(r.updateRig)
	if r.between.Store(nil); r.a.config().Joined() || job() != nil {
		t.Errorf("the answer began it again: %+v", r.status(r.a))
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

// An update that came from a network's host is that one's to give on. Put here by hand, it's this computer's too.
func TestAnUpdateThatCameFromAHostAndIsThenPutHere(t *testing.T) {
	r := newUpdateRig(t)
	next := r.another(t)
	fx2 := r.app(t, stampA)
	defer fx2.underWay("something")()
	r.join(t, fx2, "FX2")
	prog := r.put(t, r.host, stampB)
	r.host.updates.Send([]string{fx2.config().DeviceID}, false)
	r.beat(fx2)
	eventually(t, "it has the update", func() bool { return r.status(fx2).State == updWaiting })
	next.join(t, fx2, "FX2")
	next.beat(fx2)
	if n := next.seen.count("POST /v1/update/offer"); n != 0 || fx2.updates.store.madeAt(stampB).from == "" {
		t.Errorf("what came from a host was offered (%d times)", n)
	}
	store := fx2.updates.store
	had := store.madeAt(stampB)
	in, err := store.begin(had.raw, had.sig, nil, "a host", "getting") // it comes from there once more
	if err == nil {
		err = in.take(in.files[0], bytes.NewReader(prog))
	}
	if err == nil {
		err = in.keep()
	}
	if err != nil || store.madeAt(stampB).from == "" {
		t.Errorf("it isn't from a host any more: %v", err)
	}
	from := writeUpdate(t, r.key, testManifest(stampB, map[string]updatePlatform{updateHere: oneProgram("chimera", prog)}), prog)
	if _, err := store.add(from, "1.3.0", stampA); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the next network's host to have it", func() bool { next.beat(fx2); return next.host.updates.store.madeAt(stampB) != nil })
}

// The host's Chimera ended just as the last file of an update had come.
func TestTheHostGoesOnWithAnUpdateThatWasAllThere(t *testing.T) {
	for name, c := range map[string]struct {
		end    string // of the file's name
		spoilt bool
		puts   int
	}{
		"not looked over yet": {".part", false, 1},
		"not kept yet":        {"", false, 0},
		"and it's spoilt":     {".part", true, 2},
	} {
		t.Run(name, func(t *testing.T) {
			r := newUpdateRig(t)
			fx2 := r.app(t, stampA)
			prog := r.put(t, fx2, stampB)
			p, sum := fx2.updates.store.madeAt(stampB), sumOf(prog)
			in, err := r.host.updates.store.begin(p.raw, p.sig, nil, "FX2", "offered")
			if err != nil {
				t.Fatal(err)
			}
			if c.spoilt {
				prog[len(prog)-2] = '!'
			}
			if err := os.WriteFile(in.blob(sum)+c.end, prog, 0o600); err != nil {
				t.Fatal(err)
			}
			r.join(t, fx2, "FX2")
			eventually(t, "the host to have it", func() bool { return r.host.updates.store.madeAt(stampB) != nil })
			if got := r.host.updates.store.madeAt(stampB); !got.whole() || got.from != "FX2" || fileSum(got.blob(sum)) != sum {
				t.Errorf("what it has: %+v", got)
			}
			if n := r.seen.count("PUT /v1/update/files/"); n != c.puts {
				t.Errorf("sent %d times, want %d", n, c.puts)
			}
		})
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
