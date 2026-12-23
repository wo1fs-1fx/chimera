package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// What an open window hears (GET /api/stream?live=1; web/live.js), as server-sent events:
//
//	state  the whole state, once, as it starts to listen
//	part   the parts of it that changed since: {"set": {…}, "network": {…}, "gone": […]}
//	load   how hard the network's computers work, and when they were last seen: {"<id>": {…}}
//	rev    what changed of all that a window asks for by itself (revs.go)
//	ping   nothing new, every 15 s: a window that hears nothing for longer knows its connection is dead
//	bye    Chimera is quitting, and why (App.quitWhy)
//
// The state is about 135 KB on a network of five and used to go out whole every second and a half,
// mostly because a computer that's off had been off for a second longer. A window that nobody can see
// asks for ?rest=1 instead: that costs nothing, says only which build runs, and counts as an open
// window (App.windows). Without either (a page of 1.2.0, still open when Chimera is brought up to
// date), handleStream sends the whole state with every change, as it did.

// livePart is a part of the state, as it was sent last.
type livePart struct {
	raw json.RawMessage // nil: it's gone
	seq int64           // when it changed (liveFeed.seq)
}

// liveLoad is what changes on a computer of the network all the time.
type liveLoad struct {
	Load      *Load `json:"load,omitempty"`
	Elsewhere int   `json:"elsewhere,omitempty"`
	LastSeen  int   `json:"last_seen_sec"`

	seq int64
}

// same: the page would show the same for both. How long ago a computer was seen is shown in minutes,
// then hours, then days (agoSec in app.js).
func (l liveLoad) same(o liveLoad) bool {
	if (l.Load == nil) != (o.Load == nil) || l.Load != nil && *l.Load != *o.Load {
		return false
	}
	return l.Elsewhere == o.Elsewhere && seenStep(l.LastSeen) == seenStep(o.LastSeen)
}

func seenStep(sec int) int {
	switch {
	case sec < 0: // never
		return -1
	case sec < 60:
		return 0
	case sec < 3600:
		return sec / 60
	case sec < 86400:
		return 1000 + sec/3600
	}
	return 2000 + sec/86400
}

// liveFeed builds the state once for all the windows that listen, and counts which of its parts
// changed when. The zero one works.
type liveFeed struct {
	building sync.Mutex // one state at a time

	mu      sync.Mutex
	seq     int64
	last    []byte              // the state as built last, without its loads
	parts   map[string]livePart // by its name in the state, and "network.devices" and so on for the network's own
	loads   map[string]liveLoad // by computer
	devices []DeviceView        // as built last, with their loads
	subs    map[chan struct{}]struct{}
	stop    chan struct{} // closed when the last window stops listening
	poked   chan struct{}
	moved   time.Time // when something last changed, or someone last asked Chimera for something

	pace    livePace     // the usual one when it's empty
	watched atomic.Int32 // the windows that listen, a phone's too: somebody may be looking
	own     atomic.Int32 // the open windows of Chimera's own window program, which close with it (live_left.go)
	owed    atomic.Bool  // one of those has heard that it closes, and has what was typed in it to leave
	handed  atomic.Bool  // it has
	built   atomic.Int64 // how many states were made (the tests count them)
}

// livePace is how often the state is looked at for what changes without a word (engines.json edited by
// hand, a drive pulled out): every tick while things are going on, and only every calm once nothing
// has changed for as long as settled. ping is how often a window is told that there's nothing new.
type livePace struct{ tick, calm, settled, ping time.Duration }

var usualPace = livePace{tick: 1500 * time.Millisecond, calm: 5 * time.Second, settled: 15 * time.Second, ping: 15 * time.Second}

const (
	liveGather = 60 * time.Millisecond // how long changes are gathered before they're sent
	revGather  = 100 * time.Millisecond
)

// freeShown is a disk's free room (GB) as the page shows it: whole from 10 up, and finer near what an
// install needs. To the byte it changes all the time, and the whole state used to go out with it.
func freeShown(free, need float64) float64 {
	if free = round1(free); free >= 10 && free > need+5 {
		return math.Round(free)
	}
	return free
}

// watchedNow says whether a window that can be seen, or a phone, listens now. A window at rest
// (hidden) doesn't count: App.windows counts those too.
func (a *App) watchedNow() bool { return a.live.watched.Load() > 0 }

// poke is said of each request that may have changed something: the state is looked at right away.
func (f *liveFeed) poke() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.moved = time.Now()
	if f.poked != nil {
		select {
		case f.poked <- struct{}{}:
		default:
		}
	}
}

// pokes pokes the feed for every request that isn't only reading, as it comes in (a reply's lasts as
// long as the reply) and as it's done.
func (f *liveFeed) pokes(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && strings.HasPrefix(r.URL.Path, "/api/") {
			f.poke()
			defer f.poke()
		}
		next.ServeHTTP(w, r)
	})
}

// listen starts the feed for one more window; the channel says that something changed, ping how often it
// hears that nothing did.
func (f *liveFeed) listen(a *App) (ch chan struct{}, ping time.Duration, done func()) {
	ch = make(chan struct{}, 1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subs == nil {
		f.subs = map[chan struct{}]struct{}{}
	}
	f.subs[ch] = struct{}{}
	f.watched.Add(1)
	if len(f.subs) == 1 {
		if f.pace == (livePace{}) {
			f.pace = usualPace
		}
		f.stop, f.poked, f.moved = make(chan struct{}), make(chan struct{}, 1), time.Now()
		go f.run(a, f.pace, a.subscribe(), f.poked, f.stop)
	}
	return ch, f.pace.ping, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, ok := f.subs[ch]; !ok {
			return
		}
		delete(f.subs, ch)
		f.watched.Add(-1)
		if len(f.subs) == 0 {
			close(f.stop)
			f.poked = nil
		}
	}
}

func (f *liveFeed) run(a *App, pace livePace, told, poked, stop chan struct{}) {
	defer a.unsubscribe(told)
	tick := time.NewTimer(pace.tick)
	defer tick.Stop()
	for {
		select {
		case <-told:
		case <-poked:
		case <-tick.C:
		case <-stop:
			return
		}
		time.Sleep(liveGather) // a burst of changes is one
		for _, ch := range []chan struct{}{told, poked} {
			select {
			case <-ch:
			default:
			}
		}
		select {
		case <-stop: // the last window has gone meanwhile
			return
		default:
		}
		if _, _, err := f.build(a, false); err != nil {
			log.Printf("interface: the state can't be read: %v", err)
		}
		f.mu.Lock()
		every := pace.tick
		if time.Since(f.moved) > pace.settled {
			every = pace.calm
		}
		f.mu.Unlock()
		tick.Reset(every)
	}
}

// build makes the state, and wakes the windows when a part of it changed. For a window that starts to
// listen it gives the whole of it too, and where the count stood.
func (f *liveFeed) build(a *App, whole bool) (all []byte, seq int64, err error) {
	f.building.Lock()
	defer f.building.Unlock()
	f.built.Add(1)
	st := a.buildState()
	if whole {
		if all, err = json.Marshal(st); err != nil {
			return nil, 0, err
		}
	}
	devices := st.Network.Devices
	loads := make(map[string]liveLoad, len(devices))
	bare := slices.Clone(devices) // the network's own list is everybody's
	for i := range bare {
		d := &bare[i]
		loads[d.ID] = liveLoad{Load: d.Load, Elsewhere: d.Elsewhere, LastSeen: d.LastSeenSec}
		d.Load, d.Elsewhere, d.LastSeenSec = nil, 0, 0
	}
	if bare != nil {
		st.Network.Devices = bare
	}
	b, err := json.Marshal(st)
	if err != nil {
		return nil, 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.devices = devices
	next, moved := f.seq+1, false
	if !bytes.Equal(b, f.last) {
		parts, err := stateParts(b)
		if err != nil {
			return nil, 0, err
		}
		if f.parts == nil {
			f.parts = map[string]livePart{}
		}
		for name, raw := range parts {
			if old, ok := f.parts[name]; !ok || !bytes.Equal(old.raw, raw) {
				f.parts[name], moved = livePart{raw: raw, seq: next}, true
			}
		}
		for name, old := range f.parts {
			if _, ok := parts[name]; !ok && old.raw != nil {
				f.parts[name], moved = livePart{seq: next}, true
			}
		}
		f.last = b
		f.moved = time.Now()
	}
	if f.loads == nil {
		f.loads = map[string]liveLoad{}
	}
	for id, l := range loads {
		if old, ok := f.loads[id]; !ok || !l.same(old) {
			l.seq = next
			f.loads[id], moved = l, true
		}
	}
	for id := range f.loads {
		if _, ok := loads[id]; !ok {
			delete(f.loads, id) // out of the network: "network.devices" says so
		}
	}
	if moved {
		f.seq = next
		for ch := range f.subs {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
	return all, f.seq, nil
}

// stateParts takes the state apart: each of its fields, and the network's own fields one by one.
func stateParts(b []byte) (map[string]json.RawMessage, error) {
	var parts, network map[string]json.RawMessage
	if err := json.Unmarshal(b, &parts); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(parts["network"], &network); err != nil {
		return nil, err
	}
	delete(parts, "network")
	for name, raw := range network {
		parts["network."+name] = raw
	}
	return parts, nil
}

// livePartSays is a "part" event.
type livePartSays struct {
	Set     map[string]json.RawMessage `json:"set,omitempty"`
	Network map[string]json.RawMessage `json:"network,omitempty"`
	Gone    []string                   `json:"gone,omitempty"` // "drive_job", "network.via"
}

// since is what changed after seq: the parts of the state, and the loads that changed by themselves.
func (f *liveFeed) since(seq int64) (part, load []byte, now int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.seq == seq {
		return nil, nil, seq
	}
	says := livePartSays{Set: map[string]json.RawMessage{}, Network: map[string]json.RawMessage{}}
	devices := false
	for name, p := range f.parts {
		in, short := says.Set, name
		if n, ok := strings.CutPrefix(name, "network."); ok {
			in, short = says.Network, n
		}
		switch {
		case p.seq <= seq:
		case p.raw == nil:
			says.Gone = append(says.Gone, name)
		case name == "network.devices": // whole, with their loads
			if raw, err := json.Marshal(f.devices); err == nil {
				in[short], devices = raw, true
			}
		default:
			in[short] = p.raw
		}
	}
	if len(says.Set)+len(says.Network)+len(says.Gone) > 0 {
		slices.Sort(says.Gone)
		part, _ = json.Marshal(says)
	}
	if !devices {
		loads := map[string]liveLoad{}
		for id, l := range f.loads {
			if l.seq > seq {
				loads[id] = l
			}
		}
		if len(loads) > 0 {
			load, _ = json.Marshal(loads)
		}
	}
	return part, load, f.seq
}

// handleLive is the stream of a window that's looked at, or, with ?rest=1, of one nobody can see.
func (a *App) handleLive(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(200)
	send := func(event string, data []byte) {
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
		fl.Flush()
	}
	bye := func() {
		b, _ := json.Marshal(map[string]string{"why": a.quitWhy})
		send("bye", b)
	}
	select {
	case <-a.quit: // still here, but not for long
		bye()
		return
	default:
	}
	rev := func(says revSays) {
		if b, err := json.Marshal(says); err == nil {
			send("rev", b)
		}
	}
	if phoneOf(r) == nil { // a window on this computer (leftAlone stays for one)
		a.windows.Add(1)
		defer a.windows.Add(-1)
		if r.URL.Query().Get("own") == "1" {
			defer a.ownWindow()()
		}
	}
	if r.URL.Query().Get("rest") == "1" {
		says, _ := a.revs.since(-1)
		rev(says)
		select {
		case <-r.Context().Done():
		case <-a.quit:
			bye()
		}
		return
	}
	// Listening before anything is read, so nothing that changes meanwhile is missed.
	revd := a.revs.subscribe()
	defer a.revs.unsubscribe(revd)
	told, every, done := a.live.listen(a)
	defer done()
	all, seq, err := a.live.build(a, true)
	if err != nil {
		log.Printf("interface: the state can't be sent: %v", err)
		return
	}
	send("state", all)
	defer a.watchFolders()()
	says, revSeq := a.revs.since(-1)
	rev(says)
	ping := time.NewTicker(every)
	defer ping.Stop()
	for {
		select {
		case <-told:
			var part, load []byte
			part, load, seq = a.live.since(seq)
			if part != nil {
				send("part", part)
			}
			if load != nil {
				send("load", load)
			}
		case <-revd:
			time.Sleep(revGather)
			select {
			case <-revd:
			default:
			}
			var says revSays
			if says, revSeq = a.revs.since(revSeq); len(says.N) > 0 {
				rev(says)
			}
			if d := phoneOf(r); d != nil && !a.phones.has(d.ID) {
				return // unpaired meanwhile: the page finds out as it asks again
			}
		case <-ping.C:
			send("ping", []byte("1"))
		case <-r.Context().Done():
			return
		case <-a.quit:
			bye()
			return
		}
	}
}

// has says whether a phone is (still) paired.
func (pm *PhoneManager) has(id string) bool {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	return slices.ContainsFunc(pm.devices, func(d PhoneDevice) bool { return d.ID == id })
}

// liveRoutes: the page itself, which carries the build it came with. A window sees another build in
// the stream after Chimera was brought up to date, and opens itself again (web/live.js); one that
// closes with Chimera leaves what was typed for the next (live_left.go).
func (a *App) liveRoutes(mux *http.ServeMux) {
	page := sync.OnceValue(func() []byte {
		b, err := fs.ReadFile(webFS, "web/index.html")
		if err != nil {
			return nil // never: it's in the program
		}
		return bytes.Replace(b, []byte(`<meta name="chimera-build" content="">`),
			[]byte(`<meta name="chimera-build" content="`+builtWords()+`">`), 1)
	})
	mux.HandleFunc("POST /api/live/leave", a.handleWindowLeaves)
	mux.HandleFunc("POST /api/live/take", a.handleWindowTakes)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(page())
	})
}
