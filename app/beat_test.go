package main

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fillAny puts something in every field a value can hold, different for each seed.
func fillAny(v reflect.Value, seed *int, deep int) {
	*seed++
	switch v.Kind() {
	case reflect.String:
		v.SetString(fmt.Sprintf("w%d", *seed))
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(int64(*seed%100 + 1))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(uint64(*seed%100 + 1))
	case reflect.Float32, reflect.Float64:
		v.SetFloat(float64(*seed) + .5)
	case reflect.Pointer:
		if deep > 0 {
			p := reflect.New(v.Type().Elem())
			fillAny(p.Elem(), seed, deep-1)
			v.Set(p)
		}
	case reflect.Slice:
		if v.Type() == reflect.TypeFor[json.RawMessage]() {
			v.Set(reflect.ValueOf(json.RawMessage(fmt.Sprintf(`{"n":%d}`, *seed))))
		} else if deep > 0 {
			s := reflect.MakeSlice(v.Type(), 2, 2)
			for i := range 2 {
				fillAny(s.Index(i), seed, deep-1)
			}
			v.Set(s)
		}
	case reflect.Map:
		if deep > 0 {
			m := reflect.MakeMap(v.Type())
			k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			fillAny(k, seed, 0)
			fillAny(e, seed, deep-1)
			m.SetMapIndex(k, e)
			v.Set(m)
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			v.Set(reflect.ValueOf(time.Unix(1_790_000_000+int64(*seed), 0).UTC()))
			return
		}
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() || f.Anonymous { // (an embedded struct's fields are written as its own)
				fillAny(v.Field(i), seed, deep)
			}
		}
	}
}

// travels checks that the short way brings every field of a kind of message over as the whole one does,
// whatever fields it has: one added later needs nothing here.
func travels[T any](t *testing.T) {
	t.Helper()
	seed := 0
	var none, one, two T
	fillAny(reflect.ValueOf(&one).Elem(), &seed, 4)
	fillAny(reflect.ValueOf(&two).Elem(), &seed, 4)
	seen := map[string]bool{}
	for _, f := range jsonFields(reflect.TypeFor[T]()) {
		if seen[f.name] {
			t.Errorf("%T has two fields called %q", none, f.name)
		}
		seen[f.name] = true
	}
	for what, c := range map[string][2]*T{"nothing to all": {&none, &one}, "all to nothing": {&one, &none}, "one to another": {&one, &two}, "the same": {&one, &one}} {
		set, err := changedFields(c[0], c[1], "")
		if err != nil {
			t.Fatal(err)
		}
		if what == "the same" && len(set) > 0 {
			t.Errorf("%T: %d fields told though nothing changed", none, len(set))
		}
		wire, err := json.Marshal(set)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(wire, &got); err != nil {
			t.Fatal(err)
		}
		short := *c[0]
		if err := setFields(&short, got); err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(short)
		b, _ := json.Marshal(*c[1])
		if string(a) != string(b) {
			t.Errorf("%T, %s: the short way gives\n%s\nthe whole one\n%s", none, what, a, b)
		}
	}
}

func TestEveryFieldTravelsTheShortWay(t *testing.T) {
	travels[heartbeatReq](t)
	travels[NetSnapshot](t)
	travels[DeviceView](t)
}

// beatRig is a hub with computers that send it heartbeats over HTTP.
type beatRig struct {
	hub  *Hub
	srv  *httptest.Server
	wrap atomic.Pointer[func(http.Handler) http.Handler] // what stands before the hub now
	mu   sync.Mutex
	reqs []beatSeen
}

// beatSeen is one exchange as it went over the wire.
type beatSeen struct {
	path     string
	up, down int
	body     string
}

type countingWriter struct {
	http.ResponseWriter
	n int
}

func (w *countingWriter) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	w.n += n
	return n, err
}

func newBeatRig(t *testing.T) *beatRig {
	t.Helper()
	r := &beatRig{hub: helperTestHub(t)}
	r.hub.st.AutoJoin = true
	r.serve(t)
	return r
}

func (r *beatRig) serve(t *testing.T) {
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var h http.Handler = http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { r.hub.routes().ServeHTTP(w, q) })
		if f := r.wrap.Load(); f != nil {
			h = (*f)(h)
		}
		b, _ := io.ReadAll(q.Body)
		q.Body = io.NopCloser(strings.NewReader(string(b)))
		cw := &countingWriter{ResponseWriter: w}
		h.ServeHTTP(cw, q)
		r.mu.Lock()
		r.reqs = append(r.reqs, beatSeen{q.URL.Path, len(b), cw.n, string(b)})
		r.mu.Unlock()
	}))
	t.Cleanup(r.srv.Close)
}

func (r *beatRig) last() beatSeen {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.reqs) == 0 {
		return beatSeen{}
	}
	return r.reqs[len(r.reqs)-1]
}

// beater is a computer of the rig: what it says, and what it knows of the network.
type beater struct {
	id    string
	c     *HubClient
	hb    heartbeatReq
	beats beats
	watch bool
}

func (r *beatRig) join(t *testing.T, id, name string) *beater {
	t.Helper()
	c, err := NewHubClient(addrOf(r.srv), "")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Join(context.Background(), joinReq{DeviceID: id, DeviceName: name, Owner: "Alex", Proto: hubProto, AppVersion: Version})
	if err != nil {
		t.Fatal(err)
	}
	c.token = resp.Token
	return &beater{id: id, c: c, hb: heartbeatReq{Name: name, Slots: 1, AppVersion: Version, Can: chimeraCan, OllamaOK: true}}
}

func (b *beater) beat(t *testing.T) *NetSnapshot {
	t.Helper()
	net, err := b.beats.exchange(context.Background(), b.c, b.hb, b.watch)
	if err != nil {
		t.Fatalf("%s's heartbeat: %v", b.id, err)
	}
	return net
}

// asJSON is a view of the network as the page would get it, without how long ago each was seen.
func asJSON(t *testing.T, n *NetSnapshot) string {
	t.Helper()
	c := *n
	c.Devices = append([]DeviceView(nil), n.Devices...)
	for i := range c.Devices {
		if c.Devices[i].LastSeenSec > 0 {
			c.Devices[i].LastSeenSec = 0
		}
	}
	b, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func firstDifference(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range x {
		if i >= len(y) || x[i] != y[i] {
			return fmt.Sprintf("line %d: %q, not %q", i, x[i], append(y, "(nothing)")[min(i, len(y))])
		}
	}
	return "one is longer"
}

// The first heartbeat is whole, and the next ones say only what changed: next to nothing when nothing did.
func TestAHeartbeatSaysOnlyWhatChanged(t *testing.T) {
	r := newBeatRig(t)
	a, b := r.join(t, "a", "Desk"), r.join(t, "b", "Laptop")
	for _, x := range []*beater{a, b} {
		x.hb.Models, x.hb.Lending = []ModelInfo{midM, bigM}, true
		for i := range 20 {
			x.hb.Profile.Plugins = append(x.hb.Profile.Plugins, PluginInfo{ID: fmt.Sprintf("head-%d", i), Name: "A Head", Summary: strings.Repeat("What it makes. ", 20), Have: true})
		}
	}
	a.beat(t)
	whole := r.last()
	if whole.path != "/v1/heartbeat" || whole.up < 5000 || whole.down < 5000 {
		t.Fatalf("the first: %s, %d bytes there and %d back", whole.path, whole.up, whole.down)
	}
	b.beat(t)
	net := a.beat(t) // b is new to it
	if len(net.Devices) != 2 {
		t.Fatalf("it knows %d computers", len(net.Devices))
	}
	if a.beat(t) != net {
		t.Error("a view of the network in which nothing changed is a new one: the page would be drawn again for it")
	}
	if s := r.last(); s.path != "/v1/beat" || s.up > 60 || s.down > 60 {
		t.Errorf("nothing changed, and still %s with %d bytes there and %d back: %s", s.path, s.up, s.down, s.body)
	}
	r.hub.mu.Lock()
	r.hub.st.Devices["b"].lastWork = time.Now().Add(-time.Hour) // so all its GPU does is its own
	r.hub.mu.Unlock()
	b.hb.Load = &Load{GPU: 71, CPU: 3, Mem: 40, Others: 65}
	b.beat(t)
	if s := r.last(); s.up > 150 || strings.Contains(s.body, "head-1") {
		t.Errorf("only its load changed, and it said %s", s.body)
	}
	now := a.beat(t)
	if now == net || now.Devices[0].Name != "Desk" || now.Devices[1].Elsewhere != 71 {
		t.Errorf("the other's work didn't come over: %s, %d", now.Devices[0].Name, now.Devices[1].Elsewhere)
	}
	if net.Devices[1].Elsewhere != 0 {
		t.Error("the view somebody may still hold was changed under them")
	}
}

// How hard each computer works comes over where somebody looks, and at once when they start looking;
// what steps are handed out by always does.
func TestLoadsGoWhereSomebodyLooks(t *testing.T) {
	r := newBeatRig(t)
	a, b := r.join(t, "a", "Desk"), r.join(t, "b", "Laptop")
	b.hb.Load = &Load{GPU: 5, CPU: 3, Mem: 40}
	b.beat(t)
	first := a.beat(t)
	if first.Devices[1].Load == nil || first.Devices[1].Load.GPU != 5 {
		t.Fatalf("%+v", first.Devices[1])
	}
	b.hb.Load = &Load{GPU: 9, CPU: 3, Mem: 41}
	b.beat(t)
	if a.beat(t) != first {
		t.Error("nobody looks, and it was told how hard the other works")
	}
	if b.beats.watched.Load() {
		t.Error("nobody looks, and the other was told somebody does")
	}
	a.watch = true
	if got := a.beat(t); got.Devices[1].Load.GPU != 9 {
		t.Errorf("somebody looks now: %+v", got.Devices[1].Load)
	}
	b.beat(t)
	if !b.beats.watched.Load() {
		t.Error("the other wasn't told that somebody looks")
	}
	a.watch = false
	a.beat(t)
	b.hb.Load = &Load{GPU: 90, CPU: 3, Mem: 41, Others: 88}
	b.beat(t)
	if got := a.beat(t); got.Devices[1].Elsewhere != 90 || got.Devices[1].Load.GPU != 9 {
		t.Errorf("busy with something else: %+v %d", got.Devices[1].Load, got.Devices[1].Elsewhere)
	}
	if b.beat(t); b.beats.watched.Load() {
		t.Error("nobody looks any more, and the other was told somebody does")
	}
}

// Whatever happens to the network, each computer knows it as the hub does: the same as if every answer
// had been whole.
func TestTheShortWayKeepsUpWithEverything(t *testing.T) {
	seed := time.Now().UnixNano()
	rnd := rand.New(rand.NewSource(seed))
	t.Logf("seed %d", seed)
	r := newBeatRig(t)
	names := []string{"Desk", "Laptop", "Shelf", "Attic"}
	var xs []*beater
	for i, n := range names {
		x := r.join(t, fmt.Sprintf("d%d", i), n)
		x.watch = true
		xs = append(xs, x)
	}
	models := []ModelInfo{hydraM, midM, bigM, {Name: "tiny:1b", SizeBytes: 1e9, ParamsB: 1}}
	fill := 1000
	for turn := range 400 {
		x := xs[rnd.Intn(len(xs))]
		switch rnd.Intn(16) {
		case 0:
			x.hb.Models = models[:rnd.Intn(len(models)+1)]
		case 1:
			x.hb.Models = append([]ModelInfo(nil), x.hb.Models...)
			for i := range x.hb.Models {
				x.hb.Models[i].Loaded = rnd.Intn(2) == 0
			}
		case 2:
			x.hb.Lending = !x.hb.Lending
		case 3:
			x.hb.Load = &Load{GPU: rnd.Intn(101), CPU: rnd.Intn(101), Mem: rnd.Intn(101), Others: rnd.Intn(101)}
		case 4:
			x.hb.Load = nil
		case 5:
			x.hb.Name = names[rnd.Intn(4)] + fmt.Sprint(rnd.Intn(3)) // the order changes with the name
		case 6:
			x.hb.Info = &SysInfo{OS: "macOS", Chip: fmt.Sprint("Chip ", rnd.Intn(3)), Cores: rnd.Intn(9)}
		case 7:
			x.hb.Profile = DeviceProfile{}
			fillAny(reflect.ValueOf(&x.hb.Profile).Elem(), &fill, 3)
			x.hb.Profile.Plugins = nil // their library entries are another test's
		case 8: // one goes off, or comes back
			r.hub.mu.Lock()
			d := r.hub.st.Devices[x.id]
			d.lastSeen = time.Now().Add(-time.Duration(rnd.Intn(4000)) * time.Second)
			r.hub.mu.Unlock()
			x = xs[(rnd.Intn(3)+1)%4]
		case 9:
			r.hub.mu.Lock()
			r.hub.st.Balances["alex"] = float64(rnd.Intn(5))
			r.hub.mu.Unlock()
		case 10:
			r.hub.mu.Lock()
			r.hub.st.Recent = append(r.hub.st.Recent, StepSummary{ID: fmt.Sprint("s", turn), Model: "mid:8b", Status: "done"})
			r.hub.mu.Unlock()
		case 11:
			r.hub.mu.Lock()
			r.hub.st.Name = fmt.Sprint("Net ", rnd.Intn(3))
			r.hub.mu.Unlock()
		case 12: // the hub loses track of it
			r.hub.mu.Lock()
			r.hub.st.Devices[x.id].beat = nil
			r.hub.mu.Unlock()
		case 13:
			x.watch = !x.watch
		case 14: // one leaves for good, and joins again
			if err := x.c.Leave(context.Background()); err != nil {
				t.Fatal(err)
			}
			x.beats = beats{}
			y := r.join(t, x.id, x.hb.Name)
			x.c = y.c
		case 15:
			x.hb.Cable = []CableLink{{IP: fmt.Sprint("169.254.0.", rnd.Intn(4)), Port: 1}}
			x.hb.Pairs = nil
		}
		got := x.beat(t)
		r.hub.mu.Lock()
		want := r.hub.snapshotLocked(r.hub.st.Devices[x.id])
		r.hub.mu.Unlock()
		if !x.watch { // loads aren't told then
			g := *got
			g.Devices = append([]DeviceView(nil), got.Devices...)
			for i := range g.Devices {
				if g.Devices[i].ID == want.Devices[i].ID {
					g.Devices[i].Load = want.Devices[i].Load
				}
			}
			got = &g
		}
		if a, b := asJSON(t, got), asJSON(t, &want); a != b {
			t.Fatalf("turn %d: %s knows the network otherwise than the hub does: %s", turn, x.id, firstDifference(a, b))
		}
		for i, d := range got.Devices { // how long each has been off, to the minute
			if !d.Online && (d.LastSeenSec-want.Devices[i].LastSeenSec > 61 || want.Devices[i].LastSeenSec-d.LastSeenSec > 61) {
				t.Fatalf("turn %d: %s has been off for %d s, not %d", turn, d.ID, want.Devices[i].LastSeenSec, d.LastSeenSec)
			}
		}
	}
}

// A computer that's off is told of once, and the time since then goes on by itself.
func TestTheTimeSinceAComputerWentGoesOnByItself(t *testing.T) {
	r := newBeatRig(t)
	a, b := r.join(t, "a", "Desk"), r.join(t, "b", "Laptop")
	b.beat(t)
	a.beat(t)
	r.hub.mu.Lock()
	r.hub.st.Devices["b"].lastSeen = time.Now().Add(-100 * time.Second)
	r.hub.mu.Unlock()
	net := a.beat(t)
	if d := net.Devices[1]; d.Online || d.LastSeenSec < 99 || d.LastSeenSec > 102 {
		t.Fatalf("%+v", d)
	}
	if a.beat(t) != net {
		t.Error("a second later is nothing to draw the page again for")
	}
	if s := r.last(); s.down > 60 {
		t.Errorf("it was told again: %d bytes", s.down)
	}
	r.hub.mu.Lock()
	r.hub.st.Devices["b"].lastSeen = r.hub.st.Devices["b"].lastSeen.Add(-2 * time.Second) // and two more
	r.hub.mu.Unlock()
	if a.beat(t) != net || r.last().down > 60 {
		t.Errorf("two seconds more were told: %s", r.last().path)
	}
	a.beats.off["b"] = a.beats.off["b"].Add(-3 * time.Minute) // three minutes later
	if d := a.beat(t).Devices[1]; d.LastSeenSec < 279 || d.LastSeenSec > 285 {
		t.Errorf("three minutes later it was seen %d s ago", d.LastSeenSec)
	}
	b.beat(t)
	if d := a.beat(t).Devices[1]; !d.Online || d.LastSeenSec != 0 {
		t.Errorf("it's back: %+v", d)
	}
}

// A hub started again, and an answer lost on the way: the same heartbeat goes again, whole, at once.
func TestAHeartbeatStartsOverWhenTheHubLostTrack(t *testing.T) {
	r := newBeatRig(t)
	a := r.join(t, "a", "Desk")
	a.hb.Models = []ModelInfo{midM}
	a.beat(t)
	a.beat(t)

	// The hub is started again: it has its computers from its file, and no exchange with them.
	again := NewHub(r.hub.path, 0)
	r.hub.mu.Lock()
	r.hub.saveLocked()
	r.hub.mu.Unlock()
	again = NewHub(r.hub.path, 0)
	again.lib = r.hub.lib
	r.hub = again
	a.hb.Lending = true
	if net := a.beat(t); len(net.Devices) != 1 || !net.Devices[0].Lending || len(net.Devices[0].Models) != 1 {
		t.Fatalf("after the hub started again: %+v", net.Devices)
	}
	if s := r.last(); s.path != "/v1/heartbeat" {
		t.Errorf("it wasn't said whole: %s", s.path)
	}

	// An answer that gets lost: the hub is a step ahead of what the computer knows.
	drop := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			h.ServeHTTP(httptest.NewRecorder(), q)
			panic(http.ErrAbortHandler)
		})
	}
	a.beat(t)
	r.wrap.Store(&drop)
	a.hb.Models = []ModelInfo{midM, bigM}
	if _, err := a.beats.exchange(context.Background(), a.c, a.hb, false); err == nil {
		t.Fatal("no answer, and no error")
	}
	r.wrap.Store(nil)
	if net := a.beat(t); len(net.Devices[0].Models) != 2 {
		t.Fatalf("after a lost answer: %+v", net.Devices)
	}
	r.hub.mu.Lock()
	n := len(r.hub.st.Devices["a"].models)
	r.hub.mu.Unlock()
	if n != 2 {
		t.Errorf("the hub knows %d of its models", n)
	}
}

// asOlder stands before a hub as one of 1.2.0 answers: no short way, and no word of it.
func asOlder(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/v1/beat" {
			http.NotFound(w, q)
			return
		}
		q.Header.Del(beatHeader)
		h.ServeHTTP(w, q)
	})
}

// With an older hub everything is said whole, as before; one that becomes older between two heartbeats
// (the host went back to an earlier build) never hears half a computer.
func TestAnOlderHubHearsWholeHeartbeats(t *testing.T) {
	r := newBeatRig(t)
	a := r.join(t, "a", "Desk")
	a.hb.Models, a.hb.Lending = []ModelInfo{midM}, true
	older := asOlder
	r.wrap.Store(&older)
	for range 3 {
		if net := a.beat(t); len(net.Devices) != 1 || !net.Devices[0].Lending {
			t.Fatalf("%+v", net)
		}
		if s := r.last(); s.path != "/v1/heartbeat" || s.up < 200 {
			t.Fatalf("%s with %d bytes", s.path, s.up)
		}
	}
	if !a.beats.watched.Load() {
		t.Error("an older hub can't say whether anybody looks: as if somebody did")
	}
	r.wrap.Store(nil)
	a.beat(t)
	a.beat(t)
	if s := r.last(); s.path != "/v1/beat" {
		t.Fatalf("the hub is newer now, and still %s", s.path)
	}
	r.wrap.Store(&older)
	half := false
	watchFor := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			asOlder(h).ServeHTTP(w, q)
			r.hub.mu.Lock()
			half = half || !r.hub.st.Devices["a"].lending || len(r.hub.st.Devices["a"].models) != 1
			r.hub.mu.Unlock()
		})
	}
	r.wrap.Store(&watchFor)
	a.hb.Load = &Load{GPU: 1}
	if net := a.beat(t); !net.Devices[0].Lending || len(net.Devices[0].Models) != 1 {
		t.Errorf("%+v", net.Devices)
	}
	if half {
		t.Error("the older hub took this computer for one that lends nothing")
	}
}

// An older computer says nothing of the short way and gets the whole network, compressed when it asks
// for that over the network, as every build's program always has.
func TestAnOlderComputerGetsTheWholeNetwork(t *testing.T) {
	r := newBeatRig(t)
	a := r.join(t, "a", "Desk")
	a.hb.Models = []ModelInfo{midM, bigM, hydraM}
	body, _ := json.Marshal(a.hb)
	ask := func(from, encoding string) *httptest.ResponseRecorder {
		q := httptest.NewRequest("POST", "/v1/heartbeat", strings.NewReader(string(body)))
		q.RemoteAddr = from
		q.Header.Set("Authorization", "Bearer "+a.c.token)
		if encoding != "" {
			q.Header.Set("Accept-Encoding", encoding)
		}
		rr := httptest.NewRecorder()
		r.hub.routes().ServeHTTP(rr, q)
		return rr
	}
	for _, c := range []struct {
		from, encoding string
		packed         bool
	}{{"192.0.2.7:5000", "gzip", true}, {"192.0.2.7:5000", "", false}, {"127.0.0.1:5000", "gzip", false}} {
		rr := ask(c.from, c.encoding)
		if rr.Header().Get(beatHeader) != "" {
			t.Errorf("%+v: it was told of the short way", c)
		}
		if packed := rr.Header().Get("Content-Encoding") == "gzip"; packed != c.packed {
			t.Errorf("%+v: compressed %v", c, packed)
		}
		var from io.Reader = rr.Body
		if c.packed {
			n := rr.Body.Len()
			z, err := gzip.NewReader(rr.Body)
			if err != nil {
				t.Fatal(err)
			}
			from = z
			if n > 1500 {
				t.Errorf("compressed, it's still %d bytes", n)
			}
		}
		var net NetSnapshot
		if err := json.NewDecoder(from).Decode(&net); err != nil || len(net.Devices) != 1 || len(net.Devices[0].Models) != 3 {
			t.Errorf("%+v: %v %+v", c, err, net.Devices)
		}
	}
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	if r.hub.st.Devices["a"].beat != nil {
		t.Error("the hub keeps an exchange for a computer that can't go on from it")
	}
}

// An older program's own client reads the compressed answer without knowing.
func TestTheHTTPClientOfEveryBuildReadsACompressedAnswer(t *testing.T) {
	big := map[string]string{"words": strings.Repeat("The same again. ", 500)}
	var packed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		q.RemoteAddr = "192.0.2.7:5000"
		writeBig(w, q, big)
		packed.Store(w.Header().Get("Content-Encoding") == "gzip")
	}))
	defer srv.Close()
	c, _ := NewHubClient(addrOf(srv), "")
	var got map[string]string
	if _, err := c.call(context.Background(), "POST", "/v1/heartbeat", map[string]any{}, &got); err != nil || got["words"] != big["words"] {
		t.Fatalf("%v, %d letters", err, len(got["words"]))
	}
	if !packed.Load() {
		t.Error("it wasn't compressed")
	}
}

// A computer the hub doesn't know hears so, by the short way too.
func TestAComputerTheHubForgotHearsSo(t *testing.T) {
	r := newBeatRig(t)
	a := r.join(t, "a", "Desk")
	a.beat(t)
	r.hub.mu.Lock()
	r.hub.tokens = map[string]string{}
	r.hub.mu.Unlock()
	_, err := a.beats.exchange(context.Background(), a.c, a.hb, false)
	if ae, ok := err.(*apiError); !ok || ae.Status != 401 {
		t.Errorf("%v", err)
	}
}

// Over a line, or with a hub, whose answers take longer than a short heartbeat waits, the whole ones go on: the
// computer had been out of its network for as long as that lasted.
func TestAnswersSlowerThanAShortHeartbeatWaits(t *testing.T) {
	was := beatShortWait
	beatShortWait = 300 * time.Millisecond
	defer func() { beatShortWait = was }()
	r := newBeatRig(t)
	x := r.join(t, "dev1", "FX1")
	x.beat(t)
	x.beat(t)
	if r.last().path != "/v1/beat" {
		t.Fatalf("a quick line's second heartbeat went to %s", r.last().path)
	}
	slow := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			a := httptest.NewRecorder()
			h.ServeHTTP(a, q) // the hub has taken it
			time.Sleep(beatShortWait * 5 / 4)
			for k, v := range a.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(a.Code)
			_, _ = w.Write(a.Body.Bytes())
		})
	}
	r.wrap.Store(&slow)
	ok := 0
	for range 6 {
		if _, err := x.beats.exchange(context.Background(), x.c, x.hb, false); err == nil {
			ok++
		}
	}
	if ok != 5 { // the first short one is given up
		t.Errorf("%d of 6 got their answer", ok)
	}
	quick := func(h http.Handler) http.Handler { return h }
	r.wrap.Store(&quick)
	x.beat(t)
	x.beat(t)
	if r.last().path != "/v1/beat" {
		t.Error("a line that's quick again doesn't go back to short ones")
	}
}

// A line on which a whole heartbeat takes long because of its size (a phone's hotspot out of data): what follows is
// short, quick there, and stays so.
func TestAWholeHeartbeatThatTakesLongIsFollowedByShortOnes(t *testing.T) {
	was := beatShortWait
	beatShortWait = 300 * time.Millisecond
	defer func() { beatShortWait = was }()
	r := newBeatRig(t)
	x := r.join(t, "dev1", "FX1")
	thin := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			if q.URL.Path == "/v1/heartbeat" {
				time.Sleep(beatShortWait * 9 / 10)
			}
			h.ServeHTTP(w, q)
		})
	}
	r.wrap.Store(&thin)
	whole := 0
	for range 8 {
		x.beat(t)
		if r.last().path == "/v1/heartbeat" {
			whole++
		}
	}
	if whole > 1 {
		t.Errorf("%d of 8 heartbeats were whole", whole)
	}
}
