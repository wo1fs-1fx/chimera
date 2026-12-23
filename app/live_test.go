package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type liveEvent struct {
	name string
	data string
}

// liveWindow is a window that listens, as web/live.js does: it keeps the state it was given and puts
// what changed into it.
type liveWindow struct {
	t      *testing.T
	events chan liveEvent // closed when the stream ends
	close  func()
	state  map[string]any
}

// serveFor is a server that closes after the windows that listen to it: it waits for their streams.
func serveFor(t *testing.T, h http.Handler) *httptest.Server {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func openLive(t *testing.T, c *http.Client, url string) *liveWindow {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if ct := res.Header.Get("Content-Type"); res.StatusCode != 200 || ct != "text/event-stream" {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("%s: %d %s %s", url, res.StatusCode, ct, b)
	}
	w := &liveWindow{t: t, events: make(chan liveEvent, 100), close: func() { cancel(); res.Body.Close() }}
	t.Cleanup(w.close)
	go func() {
		defer close(w.events)
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(nil, 16<<20)
		var ev liveEvent
		for sc.Scan() {
			switch line := sc.Text(); {
			case line == "":
				if ev.name != "" {
					w.events <- ev
				}
				ev = liveEvent{}
			case strings.HasPrefix(line, "event: "):
				ev.name = line[7:]
			case strings.HasPrefix(line, "data: "):
				ev.data = line[6:]
			}
		}
	}()
	return w
}

// next is the next event, taken in as the page would.
func (w *liveWindow) next(what string) liveEvent {
	w.t.Helper()
	select {
	case ev, ok := <-w.events:
		if !ok {
			w.t.Fatalf("%s: the stream ended", what)
		}
		w.take(ev)
		return ev
	case <-time.After(5 * time.Second):
		w.t.Fatalf("%s: nothing came", what)
	}
	return liveEvent{}
}

// nextPart is next, past what this computer's disk does meanwhile (the room it has for the tools).
func (w *liveWindow) nextPart(what string) liveEvent {
	w.t.Helper()
	for end := time.Now().Add(5 * time.Second); ; {
		if ev := w.next(what); !roomOnly(ev) {
			return ev
		} else if time.Now().After(end) {
			w.t.Fatalf("%s: only the disk's room came", what)
		}
	}
}

func roomOnly(ev liveEvent) bool {
	return strings.HasPrefix(ev.data, `{"set":{"asset_tools":`) && !strings.Contains(ev.data, `}],"`) && !strings.Contains(ev.data, `"network":`)
}

func (w *liveWindow) quiet(what string, d time.Duration) {
	w.t.Helper()
	end := time.After(d)
	for {
		select {
		case ev, ok := <-w.events:
			if !ok {
				w.t.Fatalf("%s: the stream ended", what)
			}
			if w.take(ev); !roomOnly(ev) {
				w.t.Fatalf("%s: %s %.200s", what, ev.name, ev.data)
			}
		case <-end:
			return
		}
	}
}

func (w *liveWindow) take(ev liveEvent) {
	w.t.Helper()
	read := func(v any) {
		w.t.Helper()
		if err := json.Unmarshal([]byte(ev.data), v); err != nil {
			w.t.Fatalf("%s: %v: %.200s", ev.name, err, ev.data)
		}
	}
	switch ev.name {
	case "state":
		w.state = nil
		read(&w.state)
	case "part":
		var p struct {
			Set, Network map[string]any
			Gone         []string
		}
		read(&p)
		network := w.state["network"].(map[string]any)
		maps.Copy(w.state, p.Set)
		maps.Copy(network, p.Network)
		for _, name := range p.Gone {
			if n, ok := strings.CutPrefix(name, "network."); ok {
				delete(network, n)
			} else {
				delete(w.state, name)
			}
		}
	case "load":
		var loads map[string]map[string]any
		read(&loads)
		for _, d := range w.state["network"].(map[string]any)["devices"].([]any) {
			dev := d.(map[string]any)
			if l := loads[dev["id"].(string)]; l != nil {
				delete(dev, "load")
				delete(dev, "elsewhere")
				maps.Copy(dev, l)
			}
		}
	}
}

// sameAs compares what the window has with the whole state, as Chimera gives it now. How long ago a
// computer was seen may lag, as long as it reads the same.
func (w *liveWindow) sameAs(a *App, what string) {
	w.t.Helper()
	b, _ := json.Marshal(a.buildState())
	var whole map[string]any
	_ = json.Unmarshal(b, &whole)
	round := func(st map[string]any) map[string]any {
		b, _ := json.Marshal(st)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		for _, d := range out["network"].(map[string]any)["devices"].([]any) {
			dev := d.(map[string]any)
			dev["last_seen_sec"] = seenStep(int(dev["last_seen_sec"].(float64)))
		}
		for _, x := range out["asset_tools"].([]any) {
			delete(x.(map[string]any), "free_gb") // the disk goes on meanwhile
		}
		return out
	}
	have, want := round(w.state), round(whole)
	if reflect.DeepEqual(have, want) {
		return
	}
	for k := range want {
		if !reflect.DeepEqual(have[k], want[k]) {
			w.t.Errorf("%s: %s is %.300s, want %.300s", what, k, fmt.Sprint(have[k]), fmt.Sprint(want[k]))
		}
	}
	for k := range have {
		if _, ok := want[k]; !ok {
			w.t.Errorf("%s: %s is still there", what, k)
		}
	}
}

// appInANetwork is an App in a made-up network of three computers, one of them off.
func appInANetwork(t *testing.T) (*App, func(func(*NetSnapshot))) {
	t.Helper()
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.NetworkName, c.Owner = "192.0.2.1:7480", "t", "Friends", "Alex"
	})
	models := []ModelInfo{}
	for i := range 40 { // a network's state is mostly its computers' models
		models = append(models, ModelInfo{Name: fmt.Sprintf("model-%d:14b", i), ParamsB: 14, Caps: []string{"completion", "thinking"}})
	}
	set := func(change func(*NetSnapshot)) {
		a.node.mu.Lock()
		old := a.node.snap
		snap := *old
		snap.Devices = append([]DeviceView(nil), old.Devices...) // each heartbeat brings a new one
		change(&snap)
		a.node.snap = &snap
		a.node.mu.Unlock()
		a.notify()
	}
	a.node.mu.Lock()
	a.node.snap = &NetSnapshot{Network: NetInfo{Name: "Friends", Owner: "Alex"}, Balances: map[string]float64{"Alex": 12}, Devices: []DeviceView{
		{ID: "d1", Name: "Studio", Owner: "Alex", Online: true, Lending: true, OllamaOK: true, Slots: 2, Models: models, Load: &Load{GPU: 3, CPU: 7, Mem: 40}},
		{ID: "d2", Name: "Laptop", Owner: "Alex", Online: true, Lending: true, OllamaOK: true, Slots: 1, Models: models},
		{ID: "d3", Name: "Old PC", Owner: "Alex", LastSeenSec: 3700},
	}}
	a.node.hubOK = true
	a.node.mu.Unlock()
	return a, set
}

// A window gets the whole state once and then only the parts that changed: what it has is the same
// as the state itself after each of them.
func TestAWindowHearsOnlyWhatChanged(t *testing.T) {
	a, set := appInANetwork(t)
	srv := serveFor(t, a.routes())
	w := openLive(t, http.DefaultClient, srv.URL+"/api/stream?live=1")
	first := w.next("the state")
	if first.name != "state" {
		t.Fatalf("first came %s", first.name)
	}
	w.sameAs(a, "at first")
	var says revSays
	if ev := w.next("the counts"); ev.name != "rev" || json.Unmarshal([]byte(ev.data), &says) != nil || !says.All || says.Boot == "" || says.Built != builtWords() {
		t.Fatalf("then came %s %s", ev.name, ev.data)
	}
	w.quiet("with nothing changed", 300*time.Millisecond)

	part := func(what string, set, network, gone []string) {
		t.Helper()
		ev := w.nextPart(what)
		var p livePartSays
		if ev.name != "part" || json.Unmarshal([]byte(ev.data), &p) != nil {
			t.Fatalf("%s: %s %.200s", what, ev.name, ev.data)
		}
		delete(p.Set, "asset_tools")
		have := [][]string{rawKeys(p.Set), rawKeys(p.Network), p.Gone}
		if want := [][]string{set, network, gone}; fmt.Sprint(have) != fmt.Sprint(want) {
			t.Errorf("%s: came %q, want %q", what, have, want)
		}
		if len(network) == 0 && len(ev.data) > len(first.data)/3 {
			t.Errorf("%s: %d characters of the state's %d", what, len(ev.data), len(first.data))
		}
		w.sameAs(a, what)
	}
	a.updateConfig(func(c *Config) { c.ReplyMax = 8192 })
	part("a setting", []string{"settings"}, nil, nil)
	a.drives.mu.Lock()
	a.drives.job = &DriveJob{Kind: "copy", Title: "Copying a model"}
	a.drives.mu.Unlock()
	a.notify()
	part("a drive at work", []string{"drive_job"}, nil, nil)
	a.drives.mu.Lock()
	a.drives.job = nil
	a.drives.mu.Unlock()
	a.notify()
	part("done with it", nil, nil, []string{"drive_job"})
	set(func(s *NetSnapshot) { s.Queue, s.Balances = 2, map[string]float64{"Alex": 11} })
	part("two waiting", nil, []string{"balance", "balances", "queue"}, nil)
	set(func(s *NetSnapshot) { s.Devices[1].Busy = 1; s.Devices[0].Load = &Load{GPU: 90, CPU: 20, Mem: 60} })
	part("a computer at work", nil, []string{"devices"}, nil)
	w.quiet("the load came with it", 300*time.Millisecond)
	a.updateConfig(func(c *Config) { c.HubAddress = "100.101.102.103:7480" })
	part("the hub over Tailscale", nil, []string{"address", "via"}, nil)
	a.updateConfig(func(c *Config) { c.HubAddress = "hub.example.com:7480" })
	part("and by its name", nil, []string{"address"}, []string{"network.via"})
	set(func(s *NetSnapshot) { s.Devices = s.Devices[:2] })
	part("a computer out of the network", nil, []string{"devices"}, nil)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token = "", "" })
	w.nextPart("out of the network")
	w.sameAs(a, "out of the network")
}

func rawKeys(m map[string]json.RawMessage) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// How hard the computers work changes all the time: it goes by itself, a few words of it, and only
// when it would read differently on the page.
func TestTheComputersLoadsGoByThemselves(t *testing.T) {
	a, set := appInANetwork(t)
	srv := serveFor(t, a.routes())
	w := openLive(t, http.DefaultClient, srv.URL+"/api/stream?live=1")
	w.next("the state")
	w.next("the counts")
	load := func(what string, ids ...string) {
		t.Helper()
		ev := w.nextPart(what)
		var loads map[string]json.RawMessage
		if ev.name != "load" || json.Unmarshal([]byte(ev.data), &loads) != nil || len(ev.data) > 400 {
			t.Fatalf("%s: %s %.300s", what, ev.name, ev.data)
		}
		if have := rawKeys(loads); fmt.Sprint(have) != fmt.Sprint(ids) {
			t.Errorf("%s: %q, want %q", what, have, ids)
		}
		w.sameAs(a, what)
	}
	set(func(s *NetSnapshot) { s.Devices[0].Load = &Load{GPU: 4, CPU: 7, Mem: 40} })
	load("one works a little harder", "d1")
	set(func(s *NetSnapshot) {
		s.Devices[0].Load = &Load{GPU: 4, CPU: 7, Mem: 40}
		s.Devices[2].LastSeenSec = 3760
	})
	w.quiet("the same load again, and off for another minute of its first hour", 300*time.Millisecond)
	set(func(s *NetSnapshot) { s.Devices[2].LastSeenSec = 7201 })
	load("off for two hours now", "d3")
	set(func(s *NetSnapshot) { s.Devices[0].Elsewhere = 80; s.Devices[1].Load = &Load{GPU: 1, CPU: 1, Mem: 1} })
	load("busy with its own work, and one that starts to say", "d1", "d2")
	set(func(s *NetSnapshot) { s.Devices[0].Elsewhere = 0; s.Devices[1].Load = nil })
	load("and stops", "d1", "d2")

	for _, c := range []struct{ free, need, shown float64 }{{339.181350912, 35.3, 339}, {38.64, 35.3, 38.6}, {9.96, 1.6, 10}, {8.449, 1.6, 8.4}, {0, 1.6, 0}} {
		if got := freeShown(c.free, c.need); got != c.shown {
			t.Errorf("%v GB free, %v needed: %v, want %v", c.free, c.need, got, c.shown)
		}
	}
	for _, c := range []struct{ a, b int }{{-1, -1}, {0, 59}, {60, 119}, {3599, 3540}, {3600, 7199}, {86399, 82800}, {86400, 172799}} {
		if seenStep(c.a) != seenStep(c.b) {
			t.Errorf("%d and %d seconds read the same", c.a, c.b)
		}
	}
	for _, c := range []struct{ a, b int }{{-1, 0}, {59, 60}, {119, 120}, {3599, 3600}, {7199, 7200}, {86399, 86400}, {172799, 172800}} {
		if seenStep(c.a) == seenStep(c.b) {
			t.Errorf("%d and %d seconds read differently", c.a, c.b)
		}
	}
}

// What changes without a word is found by looking: right away after someone asked Chimera for
// something, and seldom once nothing has changed for a while. All the windows share one look, and
// with none listening there is none.
func TestTheStateIsLookedAtAsOftenAsItNeedsTo(t *testing.T) {
	a, _ := appInANetwork(t)
	pace := livePace{tick: 100 * time.Millisecond, calm: time.Hour, settled: 700 * time.Millisecond, ping: time.Hour}
	a.live.pace = pace
	srv := serveFor(t, a.routes())
	quietly := func(name string) { // as a drive pulled out, or engines.json changed by hand: nobody says so
		a.cfgMu.Lock()
		a.cfg.DeviceName = name
		a.cfgMu.Unlock()
	}
	w := openLive(t, http.DefaultClient, srv.URL+"/api/stream?live=1")
	w.next("the state")
	w.next("the counts")
	quietly("Studio 2")
	w.nextPart("found by looking")
	w.sameAs(a, "found by looking")
	time.Sleep(pace.settled + 300*time.Millisecond)
	was := a.live.built.Load()
	quietly("Studio 3")
	time.Sleep(500 * time.Millisecond)
	if n := a.live.built.Load() - was; n > 1 {
		t.Errorf("%d states were made in half a second at rest", n)
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/no-such-thing", nil)
	req.Header.Set("X-Chimera", "1")
	if res, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	} else {
		res.Body.Close()
	}
	w.nextPart("after a request")
	w.sameAs(a, "after a request")

	more := []*liveWindow{}
	for range 4 {
		m := openLive(t, http.DefaultClient, srv.URL+"/api/stream?live=1")
		m.next("the state")
		m.next("the counts")
		more = append(more, m)
	}
	time.Sleep(pace.settled + 300*time.Millisecond)
	was = a.live.built.Load()
	a.updateConfig(func(c *Config) { c.DeviceName = "Studio 4" })
	for _, m := range append(more, w) {
		m.nextPart("the same change")
		m.sameAs(a, "the same change")
	}
	if n := a.live.built.Load() - was; n > 3 {
		t.Errorf("five windows took %d states for one change", n)
	}
	for _, m := range append(more, w) {
		m.close()
	}
	waitFor(t, "the last window's end", func() bool { return a.windows.Load() == 0 && !a.watchedNow() })
	was = a.live.built.Load()
	a.notify()
	time.Sleep(300 * time.Millisecond)
	if n := a.live.built.Load() - was; n != 0 {
		t.Errorf("%d states were made with no window open", n)
	}
}

// A change to a chat reaches every window that listens, with the chat it was; the windows ask for
// what they show.
func TestTheWindowsHearWhichChatChanged(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := serveFor(t, a.routes())
	sess := saveChat(t, a.sessions, "game", "make a game")
	w := openLive(t, http.DefaultClient, srv.URL+"/api/stream?live=1")
	w.next("the state")
	var first, says revSays
	_ = json.Unmarshal([]byte(w.next("the counts").data), &first)
	if len(first.Chats) != 0 || first.N[revChats] == 0 {
		t.Errorf("the first counts: %+v", first)
	}
	for i := range 20 { // a burst is one
		if _, err := a.sessions.Edit(sess.ID, func(s *Session) { s.Title = fmt.Sprint("Game ", i) }); err != nil {
			t.Fatal(err)
		}
	}
	other := saveChat(t, a.sessions, "site", "make a site")
	times, chats := 0, map[string]bool{} // on a busy computer the burst may take longer than a window waits, and come in a few pieces
	for says.N[revChats] < first.N[revChats]+21 {
		ev := w.next("the change")
		was := says.N[revChats]
		says = revSays{}
		if times++; ev.name != "rev" || json.Unmarshal([]byte(ev.data), &says) != nil {
			t.Fatalf("came %s %s", ev.name, ev.data)
		}
		if says.All || says.Boot != first.Boot || len(says.N) != 1 || says.N[revChats] <= max(was, first.N[revChats]) || len(says.Chats) == 0 {
			t.Fatalf("came %+v after %+v", says, first)
		}
		for id := range says.Chats {
			chats[id] = true
		}
	}
	if len(chats) != 2 || !chats[sess.ID] || !chats[other.ID] || times > 7 {
		t.Errorf("%d times, of the chats %v", times, chats)
	}
	w.quiet("after it", 300*time.Millisecond)
	if NewApp(t.TempDir(), 0, 0, "").revs.bootLockedForTest() == first.Boot {
		t.Error("two runs of Chimera have the same id")
	}
}

func (r *revs) bootLockedForTest() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.bootLocked()
}

// A window nobody can see rests: it hears which build runs and why Chimera quits, costs nothing, and
// is still an open window to a Chimera that wonders whether anyone has it open.
func TestAWindowAtRestIsStillAnOpenOne(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := serveFor(t, a.routes())
	w := openLive(t, http.DefaultClient, srv.URL+"/api/stream?rest=1")
	var says revSays
	if ev := w.next("its build"); ev.name != "rev" || json.Unmarshal([]byte(ev.data), &says) != nil || says.Built != builtWords() || says.Boot == "" {
		t.Fatalf("came %s %s", ev.name, ev.data)
	}
	if a.windows.Load() != 1 || a.watchedNow() {
		t.Errorf("%d windows open, looked at: %v", a.windows.Load(), a.watchedNow())
	}
	a.updateConfig(func(c *Config) { c.DeviceName = "Studio" })
	a.changed(revSkills)
	w.quiet("while it rests", 400*time.Millisecond)
	if n := a.live.built.Load(); n != 0 {
		t.Errorf("%d states were made for a window nobody sees", n)
	}
	a.QuitFor("update")
	if ev := w.next("the end"); ev.name != "bye" || ev.data != `{"why":"update"}` {
		t.Errorf("came %s %s", ev.name, ev.data)
	}
	waitFor(t, "the window to be gone", func() bool { return a.windows.Load() == 0 })
}

// A window hears something now and then though nothing changes: a connection that has died without a word
// (a phone's, when Wi-Fi drops) shows by its silence.
func TestAWindowHearsThatNothingIsNew(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.live.pace = livePace{tick: time.Hour, calm: time.Hour, settled: time.Hour, ping: 50 * time.Millisecond}
	srv := serveFor(t, a.routes())
	w := openLive(t, http.DefaultClient, srv.URL+"/api/stream?live=1")
	w.next("the state")
	w.next("the counts")
	for range 3 {
		if ev := w.next("a word"); ev.name != "ping" || !json.Valid([]byte(ev.data)) {
			t.Fatalf("came %s %s", ev.name, ev.data)
		}
	}
}

// The windows hear why Chimera quits, so they know whether it's coming back; one that asks again
// before it has gone hears the same, and no state that would make it look alive.
func TestTheWindowsHearWhyChimeraQuits(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := serveFor(t, a.routes())
	w := openLive(t, http.DefaultClient, srv.URL+"/api/stream?live=1")
	w.next("the state")
	w.next("the counts")
	a.QuitFor("asked")
	for _, w := range []*liveWindow{w, openLive(t, http.DefaultClient, srv.URL+"/api/stream?live=1")} {
		if ev := w.next("the end"); ev.name != "bye" || ev.data != `{"why":"asked"}` {
			t.Errorf("came %s %s", ev.name, ev.data)
		}
		if ev, ok := <-w.events; ok {
			t.Errorf("after the end came %s", ev.name)
		}
	}
}

// A phone listens like a window, and isn't one: a Chimera whose window has gone doesn't stay for it.
// One that's taken off the list hears nothing more.
func TestAPhoneListensAndIsntAWindow(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := serveFor(t, a.phones.guard(a.handler()))
	a.phones.newCode()
	p := newPhoneClient(t, srv.URL, iPhoneUA)
	if st, body, _ := p.do("POST", "/api/phone/pair", `{"code":"`+a.phones.view().Code+`"}`, false); st != 200 {
		t.Fatalf("pairing: %d %s", st, body)
	}
	c := &http.Client{Jar: p.c.Jar}
	for _, old := range []string{"", "?live=1"} {
		w := openLive(t, c, srv.URL+"/api/stream"+old)
		w.next("the state")
		if n := a.windows.Load(); n != 0 {
			t.Errorf("a phone counts as a window on this computer (%s): %d", old, n)
		}
		if old == "" {
			w.close()
			continue
		}
		w.next("the counts")
		if !a.watchedNow() {
			t.Error("nobody looks, with a phone listening")
		}
		if !a.phones.remove(a.phones.view().Devices[0].ID) {
			t.Fatal("no phone to remove")
		}
		if ev := w.next("its own end"); ev.name != "rev" || !strings.Contains(ev.data, revPhones) {
			t.Errorf("came %s %s", ev.name, ev.data)
		}
		select {
		case ev, ok := <-w.events:
			if ok {
				t.Errorf("a phone that was removed still hears %s", ev.name)
			}
		case <-time.After(3 * time.Second):
			t.Error("a phone that was removed still listens")
		}
	}
	if st, _, _ := p.do("GET", "/api/stream?live=1", "", false); st != http.StatusUnauthorized {
		t.Errorf("and may listen again: %d", st)
	}
}

// A page of an older build, still open when Chimera is brought up to date, gets what it always got.
func TestAnOlderPageStillGetsTheWholeState(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := serveFor(t, a.routes())
	w := openLive(t, http.DefaultClient, srv.URL+"/api/stream")
	first := w.next("the state")
	if a.windows.Load() != 1 {
		t.Errorf("%d windows open", a.windows.Load())
	}
	a.updateConfig(func(c *Config) { c.DeviceName = "Studio" })
	again := w.next("the change")
	if first.name != "state" || again.name != "state" || !strings.Contains(again.data, `"device_name":"Studio"`) || len(again.data) < len(first.data)*9/10 {
		t.Errorf("came %s (%d characters), then %s (%d)", first.name, len(first.data), again.name, len(again.data))
	}
}

// The page carries the build it came with, so a window left open knows when another one runs.
func TestThePageCarriesItsBuild(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := serveFor(t, a.routes())
	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if builtWords() == "" || strings.Count(string(b), `<meta name="chimera-build" content="`+builtWords()+`">`) != 1 {
		t.Errorf("the page doesn't say it's build %q: %.300s", builtWords(), b)
	}
	if ct, cc := res.Header.Get("Content-Type"), res.Header.Get("Cache-Control"); res.StatusCode != 200 || ct != "text/html; charset=utf-8" || cc != "no-cache" {
		t.Errorf("%d %q %q", res.StatusCode, ct, cc)
	}
	if !strings.Contains(string(b), `<script src="live.js"></script>`) {
		t.Error("the page doesn't load live.js")
	}
}
