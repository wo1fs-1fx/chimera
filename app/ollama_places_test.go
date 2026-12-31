package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// No test reaches the Ollama, the apps or the session of whoever runs it: each stands in its own. One that forgot to ends here.
var seeWhoAnswers, reopenTheApp, tellTheSession = whoAnswers, reopenApp, sessionPlaces

func init() {
	launchctl = "/usr/bin/false"
	whoAnswers = func(int) ollamaStart { return ollamaStart{} }
	sessionPlaces = func(int, int) error { panic("a test was about to change its person's session") }
	reopenApp = func(int, string, int, bool) error { panic("a test was about to close its person's Ollama") }
	appWindow = func(int) (bool, time.Duration) { return false, 0 }
}

// theirMac is a Mac with Ollama's own app, as Chimera sees it. The app's server answers at the usual port, and as it's opened
// it takes the number of answers at once from what opens it, or from the session.
type theirMac struct {
	t *testing.T
	o *ownOllamaApp

	mu          sync.Mutex
	session     string // OLLAMA_NUM_PARALLEL there, "": none
	deaf        bool   // whatever it's told, it comes up without a number
	broken      string // why it isn't opened again after it was closed
	set         int
	app, server *exec.Cmd // programs that stand for the two
	http        *http.Server
	worked      float64 // how long its models' programs have worked, in seconds, as of
	workedAt    time.Time
	opened      int      // how often Chimera opened it anew
	told        []string // what Chimera did to the session

	loaded  atomic.Bool  // a model is in its memory
	tried   atomic.Int32 // models loaded to see whether it runs any
	clients atomic.Int32 // other programs that are connected to it
	works   atomic.Bool  // and it writes for one of them
	window  atomic.Bool  // its window is open
	since   atomic.Int64 // and so long it has been running, in nanoseconds
	shown   atomic.Int32 // how often Chimera opened it with its window
	at      atomic.Int32 // replies it's writing
	cut     atomic.Int32 // and how often it was closed in the middle of one
}

func newTheirMac(t *testing.T, set int, change ...func(*Config)) *theirMac {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("only on a Mac is Ollama's own app opened anew")
	}
	m := &theirMac{t: t, o: newOwnOllamaApp(t, append([]func(*Config){func(c *Config) { c.MaxSlots = 4 }}, change...)...)}
	m.o.sys = SysInfo{OS: "macOS", RAMGB: 96}
	m.stands(t)
	m.open(set)
	t.Cleanup(m.close)
	return m
}

// stands puts it in the place of the real thing.
func (m *theirMac) stands(t *testing.T) {
	who, session, reopen, window, clients, works, idle, look, tick := whoAnswers, sessionPlaces, reopenApp, appWindow, portClients, ollamaWorks, ownIdle, placesLook, placesTick
	t.Cleanup(func() {
		whoAnswers, sessionPlaces, reopenApp, appWindow, portClients, ollamaWorks, ownIdle, placesLook, placesTick = who, session, reopen, window, clients, works, idle, look, tick
	})
	ownIdle, placesLook, placesTick = 300*time.Millisecond, 20*time.Millisecond, 40*time.Millisecond
	ollamaWorks = func(int) float64 {
		m.mu.Lock()
		defer m.mu.Unlock()
		share, now := 0.004, time.Now() // of a core, at rest
		if m.works.Load() {
			share = 0.4
		}
		m.worked, m.workedAt = m.worked+share*now.Sub(m.workedAt).Seconds(), now
		return m.worked
	}
	whoAnswers = func(int) ollamaStart {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.http == nil {
			return ollamaStart{}
		}
		return ollamaStart{PID: m.server.Process.Pid, By: startedByApp, App: m.app.Process.Pid, At: "/Applications/Ollama.app", Set: m.set, Known: true}
	}
	sessionPlaces = func(n, was int) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.told = append(m.told, strconv.Itoa(n))
		if n > 0 {
			m.session = strconv.Itoa(n)
		} else if m.session == strconv.Itoa(was) {
			m.session = ""
		}
		return nil
	}
	reopenApp = func(app int, at string, n int, shown bool) error {
		if shown {
			m.shown.Add(1)
		}
		m.mu.Lock()
		if app != m.app.Process.Pid || at != "/Applications/Ollama.app" {
			m.t.Errorf("Chimera closes program %d and opens %s", app, at)
		}
		broken := m.broken
		m.opened++
		m.mu.Unlock()
		m.close()
		if broken != "" {
			return fmt.Errorf("%s", broken)
		}
		time.Sleep(50 * time.Millisecond)
		m.open(n)
		return nil
	}
	appWindow = func(int) (bool, time.Duration) { return m.window.Load(), time.Duration(m.since.Load()) }
	portClients = func(string, int) int { return int(m.clients.Load()) }
}

func (m *theirMac) open(n int) {
	m.t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.set = n; n == 0 {
		m.set, _ = strconv.Atoi(m.session)
	}
	if m.deaf {
		m.set = 0
	}
	m.app, m.server = exec.Command("/bin/sleep", "600"), exec.Command("/bin/sleep", "600")
	if m.app.Start() != nil || m.server.Start() != nil {
		m.t.Error("no programs to stand for Ollama's")
	}
	answers := fakeOllamaAnswers("0.40.21", "tiny:1b")
	m.http = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/ps" && m.loaded.Load() {
			writeJSON(w, 200, map[string]any{"models": []any{map[string]any{"name": "tiny:1b", "model": "tiny:1b", "digest": "d1"}}})
			return
		}
		switch r.URL.Path {
		case "/api/chat":
			m.at.Add(1)
			defer m.at.Add(-1)
		case "/api/generate":
			m.tried.Add(1)
			writeJSON(w, 200, map[string]any{"done": true})
			return
		}
		answers.ServeHTTP(w, r)
	})}
	ln, err := net.Listen("tcp", "127.0.0.1:"+m.o.port)
	if err != nil {
		m.t.Errorf("its port: %v", err)
		return
	}
	go m.http.Serve(ln)
}

func (m *theirMac) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.http == nil {
		return
	}
	if m.at.Load() > 0 {
		m.cut.Add(1)
	}
	m.http.Close()
	m.http = nil
	for _, c := range []*exec.Cmd{m.app, m.server} {
		_ = c.Process.Kill()
		_ = c.Wait()
	}
}

// watches has Chimera look at it as it does while it runs, until the test ends.
func (m *theirMac) watches() {
	over := make(chan struct{})
	go func() { defer close(over); m.o.ollama.loop() }()
	m.t.Cleanup(func() { m.o.Quit(); <-over })
}

// reopened is its person closing it and opening it with a number of their own, or with the session's (0).
func (m *theirMac) reopened(n int) {
	m.t.Helper()
	m.close()
	m.open(n)
	want := max(n, 1)
	if s := m.session; n == 0 && s != "" {
		want, _ = strconv.Atoi(s)
	}
	m.until("the new one to be looked at", func() bool { return m.gives() == want })
}

// did is how often it was opened anew, and what was done to the session.
func (m *theirMac) did() (opened int, told []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.opened, slices.Clone(m.told)
}

func (m *theirMac) gives() int { return m.o.ollama.places.now().gives(false) }

// looks has Chimera look at it a few times, long enough for whatever it would do.
func (m *theirMac) looks() {
	for range 8 {
		m.o.ollama.Kick()
		time.Sleep(80 * time.Millisecond)
	}
}

func (m *theirMac) until(what string, ok func() bool) {
	m.t.Helper()
	longWait(m.t, what, func() bool { m.o.ollama.Kick(); return ok() })
}

// press is the button on the page, or another request of its.
func (m *theirMac) press(path, body string) *httptest.ResponseRecorder {
	m.t.Helper()
	return askPage(m.o.App, path, body)
}

func askPage(a *App, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Host = "127.0.0.1"
	r.Header.Set("X-Chimera", "1")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	return w
}

func (m *theirMac) says() string {
	if v := m.o.ollama.places.view(); v != nil {
		return v.Say + " [" + v.Button + "]"
	}
	return ""
}

// The heart of it. A computer takes four steps at once, and its Ollama gives an answer at a time: the page says so, one press
// of the button has the app opened anew, once the reply that's being written is done, and it stays that way.
func TestOllamasAppGivesMoreAnswersAtOnceAfterOnePress(t *testing.T) {
	m := newTheirMac(t, 0)
	m.watches()
	m.until("Ollama to be looked at", func() bool { return m.gives() == 1 })
	m.looks()
	if opened, told := m.did(); opened != 0 || len(told) != 0 {
		t.Fatalf("before anybody pressed the button it was opened anew %d times, and the session was told %v", opened, told)
	}
	if s := m.says(); !strings.HasPrefix(s, "Ollama answers one at a time now, so the other steps would only wait.") || !strings.HasSuffix(s, " [Let Ollama answer 4 at once]") {
		t.Fatalf("the page says: %s", s)
	}

	// In the middle of a reply.
	m.loaded.Store(true)
	pressed := false
	ev := m.o.runLocalPrompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "slowly please"}}, NeedCtx: 100, Model: "tiny:1b"}, "", func(ev genEvent) {
		if ev.Type == "delta" && !pressed {
			pressed = true
			if w := m.press("/api/ollama/places", ""); w.Code != 200 {
				t.Errorf("the button: %d %s", w.Code, w.Body)
			}
			if !m.o.ollama.places.waits() || !strings.Contains(m.says(), "As soon as nothing uses it, Chimera opens it anew, and then it answers 4 at once. []") {
				t.Errorf("after it was pressed the page says: %s", m.says())
			}
			if n := m.o.config().OllamaPlaces; n != 4 {
				t.Errorf("kept in the settings: %d", n)
			}
		}
		m.o.ollama.Kick()
	})
	if opened, _ := m.did(); ev.Type != "done" || opened != 0 || m.cut.Load() != 0 {
		t.Fatalf("the reply was cut off: %+v", ev)
	}
	m.until("it to answer 4 at once", func() bool { return m.gives() == 4 && !m.o.ollama.places.waits() })
	m.looks()
	if opened, told := m.did(); opened != 1 || m.cut.Load() != 0 || !slices.Equal(slices.Compact(told), []string{"4"}) {
		t.Errorf("opened anew %d times, the session was told %v", opened, told)
	}
	if s := m.says(); s != "Ollama answers 4 at once. Chimera sees to that, also after a restart of this Mac. []" {
		t.Errorf("then the page says: %s", s)
	}
	if ms := m.o.annotate(m.o.ollama.State().Models); len(ms) != 1 || ms[0].Places != 4 {
		t.Errorf("the network hears %+v", ms)
	}
	if m.o.starts() != 0 || m.o.opened.Load() != 0 {
		t.Error("another Ollama was started in its place")
	}
}

// On a Mac where somebody has set it by hand already nothing is touched, whatever version of Chimera comes. It can be kept with
// one press, which opens nothing anew.
func TestAnOllamaThatGivesEnoughIsLeftAlone(t *testing.T) {
	m := newTheirMac(t, 4)
	m.session = "4"
	m.watches()
	m.until("Ollama to be looked at", func() bool { return m.gives() == 4 })
	m.looks()
	if opened, told := m.did(); opened != 0 || len(told) != 0 || m.o.config().OllamaPlaces != 0 {
		t.Fatalf("it was opened anew %d times, and the session was told %v", opened, told)
	}
	if s := m.says(); s != "Ollama answers 4 at once now. After a restart of this Mac that's usually over, unless Chimera sees to it. [Keep it that way]" {
		t.Errorf("the page says: %s", s)
	}
	if w := m.press("/api/ollama/places", ""); w.Code != 200 || m.o.config().OllamaPlaces != 4 {
		t.Errorf("the button: %d %s, kept %d", w.Code, w.Body, m.o.config().OllamaPlaces)
	}
	m.looks()
	if opened, told := m.did(); opened != 0 || len(told) != 0 {
		t.Errorf("pressed, it was opened anew %d times, and the session was told %v", opened, told)
	}
	if s := m.says(); !strings.HasSuffix(s, "also after a restart of this Mac. []") {
		t.Errorf("then the page says: %s", s)
	}
}

// After a restart of the Mac the app comes up without the number. Chimera sets it again by itself, when it may: while no model
// is loaded, with no window of the app's open, and never over a number that somebody else gave it.
func TestAfterARestartOfTheMacOllamaGetsItsNumberAgain(t *testing.T) {
	kept := func(c *Config) { c.OllamaPlaces = 4 }
	t.Run("by itself", func(t *testing.T) {
		m := newTheirMac(t, 0, kept)
		m.o.node.mu.Lock()
		m.o.node.lending = true
		m.o.node.mu.Unlock()
		m.o.ollama.check()
		if time.Sleep(200 * time.Millisecond); m.tried.Load() != 0 {
			t.Error("a model is loaded in it to see whether it runs any, just before it's closed")
		}
		m.watches()
		m.until("it to answer 4 at once", func() bool { return m.gives() == 4 })
		m.until("it to be tried then", func() bool { return m.tried.Load() == 1 })
		m.looks()
		if opened, told := m.did(); opened != 1 || m.session != "4" || len(told) != 1 {
			t.Errorf("opened anew %d times, the session was told %v and has %q", opened, told, m.session)
		}
	})
	t.Run("not with a model loaded", func(t *testing.T) {
		m := newTheirMac(t, 0, kept)
		m.loaded.Store(true)
		m.watches()
		m.until("Ollama to be looked at", func() bool { return m.gives() == 1 })
		m.looks()
		if opened, _ := m.did(); opened != 0 || m.o.ollama.places.waits() {
			t.Fatalf("opened anew %d times; it keeps steps away: %v", opened, m.o.ollama.places.waits())
		}
		m.loaded.Store(false)
		m.until("it to answer 4 at once, once that's gone", func() bool { return m.gives() == 4 })
	})
	t.Run("not under somebody's eyes", func(t *testing.T) {
		m := newTheirMac(t, 0, kept)
		m.window.Store(true)
		m.since.Store(int64(time.Hour))
		m.watches()
		m.until("Ollama to be looked at", func() bool { return m.gives() == 1 })
		m.looks()
		if opened, _ := m.did(); opened != 0 {
			t.Fatal("its window was closed")
		}
		m.press("/api/ollama/places", "") // asked for, it is, and is open again after that
		m.until("it to answer 4 at once", func() bool { return m.gives() == 4 })
		if m.shown.Load() != 1 {
			t.Error("its window stays away")
		}
	})
	t.Run("a window that came up with the computer", func(t *testing.T) {
		m := newTheirMac(t, 0, kept)
		m.window.Store(true)
		m.since.Store(int64(20 * time.Second))
		m.watches()
		m.until("it to answer 4 at once", func() bool { return m.gives() == 4 })
		if m.shown.Load() != 1 {
			t.Error("its window stays away")
		}
	})
	t.Run("not over a number of their own", func(t *testing.T) {
		m := newTheirMac(t, 2, kept)
		m.watches()
		m.until("Ollama to be looked at", func() bool { return m.gives() == 2 })
		m.looks()
		if opened, told := m.did(); opened != 0 || len(told) != 0 {
			t.Fatalf("opened anew %d times, the session was told %v", opened, told)
		}
		if s := m.says(); !strings.HasPrefix(s, "Ollama answers 2 at once now, so the other steps would only wait.") || !strings.HasSuffix(s, "[Let Ollama answer 4 at once]") {
			t.Errorf("the page says: %s", s)
		}
		m.press("/api/ollama/places", "")
		m.until("it to answer 4 at once, asked for", func() bool { return m.gives() == 4 })
	})
	t.Run("not again and again", func(t *testing.T) {
		m := newTheirMac(t, 0, kept)
		m.deaf = true
		m.watches()
		m.until("it to be opened anew", func() bool { opened, _ := m.did(); return opened == 1 && !m.o.ollama.places.opening() })
		m.looks()
		m.looks()
		if opened, _ := m.did(); opened != 1 {
			t.Fatalf("opened anew %d times", opened)
		}
		if s := m.says(); !strings.HasPrefix(s, "Ollama was opened anew and came up without it. Ollama answers one at a time now") || !strings.HasSuffix(s, "[Let Ollama answer 4 at once]") {
			t.Errorf("the page says: %s", s)
		}
		// The login may have opened another at the same time, so it's tried again later, but not for ever.
		later := func() {
			p := m.o.ollama.places
			p.mu.Lock()
			p.failAt = p.failAt.Add(-placesRest - time.Second)
			p.mu.Unlock()
			m.looks()
			m.looks()
		}
		for range 5 {
			later()
		}
		if opened, _ := m.did(); opened != placesTries {
			t.Fatalf("opened anew %d times in all", opened)
		}
		m.press("/api/ollama/places", "")
		m.until("it to be tried once more, asked for", func() bool {
			opened, _ := m.did()
			return opened == placesTries+1 && !m.o.ollama.places.opening()
		})
		m.looks()
		if opened, _ := m.did(); opened != placesTries+1 || m.o.ollama.places.waits() {
			t.Errorf("opened anew %d times; it keeps steps away: %v", opened, m.o.ollama.places.waits())
		}
	})
}

// Steps at once back at 1 takes it all back, as soon as nothing uses Ollama; a number that isn't Chimera's stays.
func TestOneStepAtATimeTakesItBack(t *testing.T) {
	m := newTheirMac(t, 4, func(c *Config) { c.OllamaPlaces = 4 })
	m.session = "4"
	m.watches()
	m.until("Ollama to be looked at", func() bool { return m.gives() == 4 })
	m.at.Add(1) // while something uses it, it isn't closed
	ollamaUse.now.Add(1)
	if w := m.press("/api/settings", `{"max_slots": 1}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	m.looks()
	if opened, _ := m.did(); opened != 0 || m.session != "" || m.o.ollama.places.waits() {
		t.Errorf("opened anew %d times, the session has %q; it keeps steps away: %v", opened, m.session, m.o.ollama.places.waits())
	}
	m.at.Add(-1)
	ollamaUse.now.Add(-1)
	m.until("it to answer one at a time", func() bool { return m.gives() == 1 })
	m.looks()
	if opened, _ := m.did(); opened != 1 || m.session != "" || m.o.config().OllamaPlaces != 0 {
		t.Errorf("opened anew %d times, the session has %q, kept %d", opened, m.session, m.o.config().OllamaPlaces)
	}
	if s := m.says(); s != "" {
		t.Errorf("with one step at a time the page says: %s", s)
	}
	// Back at four before anything came of it: it isn't taken back any more.
	m.reopened(4)
	ollamaUse.now.Add(1)
	m.press("/api/settings", `{"max_slots": 4}`)
	m.press("/api/ollama/places", "")
	m.press("/api/settings", `{"max_slots": 1}`)
	m.press("/api/settings", `{"max_slots": 4}`)
	ollamaUse.now.Add(-1)
	m.looks()
	if opened, _ := m.did(); opened != 1 || m.gives() != 4 {
		t.Errorf("at four again it was opened anew %d times and gives %d", opened, m.gives())
	}
	m.press("/api/settings", `{"max_slots": 1}`)
	m.reopened(0)
	// Up again: nothing without another press.
	m.press("/api/settings", `{"max_slots": 3}`)
	m.looks()
	if opened, _ := m.did(); opened != 1 || !strings.HasSuffix(m.says(), "[Let Ollama answer 3 at once]") {
		t.Errorf("opened anew %d times; the page says: %s", opened, m.says())
	}

	t.Run("theirs stays", func(t *testing.T) {
		m := newTheirMac(t, 4)
		m.session = "4"
		m.watches()
		m.until("Ollama to be looked at", func() bool { return m.gives() == 4 })
		m.press("/api/settings", `{"max_slots": 1}`)
		m.looks()
		if opened, told := m.did(); opened != 0 || len(told) != 0 || m.session != "4" {
			t.Errorf("opened anew %d times, the session was told %v and has %q", opened, told, m.session)
		}
	})
	t.Run("theirs stays, though Chimera's was there before", func(t *testing.T) {
		m := newTheirMac(t, 2, func(c *Config) { c.OllamaPlaces = 4 }) // opened with a number of its person's since
		m.session = "4"
		m.watches()
		m.until("Ollama to be looked at", func() bool { return m.gives() == 2 })
		m.press("/api/settings", `{"max_slots": 1}`)
		m.looks()
		if opened, _ := m.did(); opened != 0 || m.session != "" || m.gives() != 2 {
			t.Errorf("opened anew %d times and gives %d, the session has %q", opened, m.gives(), m.session)
		}
	})
	t.Run("closed and opened by its person meanwhile", func(t *testing.T) {
		m := newTheirMac(t, 4, func(c *Config) { c.OllamaPlaces = 4 })
		m.session = "4"
		m.watches()
		m.until("Ollama to be looked at", func() bool { return m.gives() == 4 })
		ollamaUse.now.Add(1)
		m.press("/api/settings", `{"max_slots": 1}`)
		m.close()
		m.open(0)
		m.until("the new one to be looked at", func() bool { return m.gives() == 1 })
		ollamaUse.now.Add(-1)
		m.looks()
		if opened, _ := m.did(); opened != 0 {
			t.Errorf("it was opened anew %d times for nothing", opened)
		}
	})
	t.Run("raised, once Chimera sees to it", func(t *testing.T) {
		m := newTheirMac(t, 2, func(c *Config) { c.MaxSlots, c.OllamaPlaces = 2, 2 })
		m.session = "2"
		m.watches()
		m.until("Ollama to be looked at", func() bool { return m.gives() == 2 })
		m.press("/api/settings", `{"max_slots": 3}`)
		m.until("it to answer 3 at once", func() bool { return m.gives() == 3 })
		if m.o.config().OllamaPlaces != 3 || m.session != "3" {
			t.Errorf("kept %d, the session has %q", m.o.config().OllamaPlaces, m.session)
		}
		m.press("/api/settings", `{"max_slots": 2}`) // fewer than it gives needs nothing
		m.looks()
		if opened, _ := m.did(); opened != 1 {
			t.Errorf("opened anew %d times", opened)
		}
	})
}

// A reply that waits at the hub for a computer, which can be this one, isn't waited for: neither would ever come to an end. Nor
// is one that an engine writes. One with tools is, also between two of its rounds.
func TestWhichRepliesOllamaIsStartedAgainAfter(t *testing.T) {
	m := newTheirMac(t, 0)
	m.o.ollama.check()
	p := m.o.ollama.places
	for what, c := range map[string]struct {
		meta genEvent
		want string
	}{
		"waits at the hub":            {genEvent{}, ""},
		"written on another computer": {genEvent{Type: "assigned", Model: "tiny:1b"}, ""},
		"written by an engine":        {genEvent{Type: "assigned", Model: "Big Engine", Local: true}, ""},
		"with a model in this Ollama": {genEvent{Type: "assigned", Model: "tiny:1b", Local: true}, usedByUs},
	} {
		m.o.gens.mu.Lock()
		m.o.gens.gens["g"] = &generation{id: "g", status: "running", meta: c.meta, subs: map[chan genEvent]struct{}{}}
		m.o.gens.mu.Unlock()
		if got := p.inUse(p.now()); got != c.want {
			t.Errorf("a reply that %s: Ollama is used %q, want %q", what, got, c.want)
		}
	}
}

// Another program that works with Ollama isn't cut off either, and this computer goes on with its network's steps meanwhile: an
// editor can be at it all day. One that's only connected, as a second Chimera is, doesn't keep it.
func TestAnotherProgramsAnswerIsntCutOff(t *testing.T) {
	m := newTheirMac(t, 0)
	m.loaded.Store(true)
	m.clients.Store(1)
	m.works.Store(true)
	m.watches()
	m.until("Ollama to be looked at", func() bool { return m.gives() == 1 })
	m.press("/api/ollama/places", "")
	m.until("it to be seen that another program uses it", func() bool { return !m.o.ollama.places.waits() })
	m.looks()
	if opened, _ := m.did(); opened != 0 {
		t.Fatal("it was closed while it wrote for another program")
	}
	if s := m.says(); !strings.Contains(s, "As soon as nothing uses it") {
		t.Errorf("the page says: %s", s)
	}
	m.works.Store(false) // that's done; the model stays loaded, and the program connected
	since := time.Now()
	m.until("it to answer 4 at once", func() bool { return m.gives() == 4 })
	if took := time.Since(since); took < ownIdle/2 {
		t.Errorf("it was closed %s after that: the program may only have looked at what it got", took)
	}
	m.looks()
	if opened, _ := m.did(); opened != 1 {
		t.Errorf("opened anew %d times", opened)
	}

	t.Run("a model it downloads", func(t *testing.T) {
		m := newTheirMac(t, 0)
		blobs := filepath.Join(os.Getenv("HOME"), ".ollama", "models", "blobs")
		_ = os.MkdirAll(blobs, 0o755)
		part := filepath.Join(blobs, "sha256-"+strings.Repeat("a", 64)+"-partial-0")
		_ = os.WriteFile(part, []byte("half"), 0o644)
		m.watches()
		m.until("Ollama to be looked at", func() bool { return m.gives() == 1 })
		m.press("/api/ollama/places", "")
		m.looks()
		if opened, _ := m.did(); opened != 0 {
			t.Fatal("it was closed in the middle of a download")
		}
		_ = os.Remove(part)
		m.until("it to answer 4 at once", func() bool { return m.gives() == 4 })
	})
}

// Two Chimeras on one Mac: what one has done just now the other doesn't do again.
func TestTwoChimerasOpenOllamaAnewOnce(t *testing.T) {
	kept := func(c *Config) { c.OllamaPlaces = 4 }
	m := newTheirMac(t, 0, kept)
	other := NewApp(t.TempDir(), 0, 0, "")
	t.Cleanup(other.Quit)
	other.sys = m.o.sys
	other.updateConfig(func(c *Config) { c.MaxSlots, c.OllamaPlaces = 4, 4 })
	m.o.ollama.check()
	other.ollama.check()
	n, now := other.ollama.places.due()
	if !now || n != 4 {
		t.Fatalf("the other one: %d %v", n, now)
	}
	m.o.ollama.places.tend()
	if opened, _ := m.did(); opened != 1 || m.gives() != 4 {
		t.Fatalf("the first: opened anew %d times, gives %d", opened, m.gives())
	}
	other.ollama.places.openAnew(n) // it had just made up its mind
	other.ollama.check()
	other.ollama.places.tend()
	if opened, _ := m.did(); opened != 1 || other.ollama.places.now().gives(false) != 4 {
		t.Errorf("opened anew %d times; the other one sees %d", opened, other.ollama.places.now().gives(false))
	}
}

// Between the look that finds nothing at work and the closing something can begin: then it isn't closed after all.
func TestWhatBeginsAtTheLastMomentIsntCutOff(t *testing.T) {
	m := newTheirMac(t, 0, func(c *Config) { c.OllamaPlaces = 4 })
	m.o.ollama.check()
	p := m.o.ollama.places
	closes := func(what string, want int) {
		t.Helper()
		p.openAnew(4)
		if opened, _ := m.did(); opened != want {
			t.Fatalf("%s: opened anew %d times, want %d", what, opened, want)
		}
	}
	ollamaUse.now.Add(1)
	closes("a reply of this Chimera's", 0)
	ollamaUse.now.Add(-1)
	time.Sleep(ownIdle + 100*time.Millisecond)
	m.loaded.Store(true)
	m.clients.Store(1)
	closes("a model that another program has just had loaded", 0)
	m.clients.Store(0)
	closes("a model that nobody uses", 1)
}

// This computer keeps steps away for so long at most, whatever it is that Ollama never comes to rest for.
func TestStepsArentKeptAwayForEver(t *testing.T) {
	m := newTheirMac(t, 0)
	m.o.ollama.check()
	m.press("/api/ollama/places", "")
	p := m.o.ollama.places
	if !p.waits() {
		t.Fatal("it doesn't keep any away")
	}
	p.mu.Lock()
	p.asked = p.asked.Add(-placesHold)
	p.mu.Unlock()
	if p.waits() {
		t.Error("after ten minutes it still does")
	}
	// Nor when somebody has started another Ollama by then, in which Chimera has no hand.
	p.mu.Lock()
	p.asked = time.Now()
	p.mu.Unlock()
	was := whoAnswers
	whoAnswers = func(int) ollamaStart { s := was(0); s.By, s.App, s.At = "", 0, ""; return s }
	p.gone()
	m.o.ollama.check()
	p.tend()
	if p.waits() {
		t.Error("it waits to open an app anew that doesn't run")
	}
}

// What Chimera tells the Mac's session, and sees that it was told: no more than its own number is taken away again.
func TestTheSessionIsToldTheNumber(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	dir, was := t.TempDir(), launchctl
	t.Cleanup(func() { launchctl = was })
	launchctl = filepath.Join(dir, "launchctl")
	kept := filepath.Join(dir, "kept")
	put := func(set string) {
		script := "#!/bin/sh\n[ \"$2\" = " + placesVar + " ] || exit 9\ncase $1 in\nsetenv) " + set + ";;\nunsetenv) rm -f '" + kept + "';;\ngetenv) cat '" + kept + "' 2>/dev/null;;\nesac\ntrue\n"
		if err := os.WriteFile(launchctl, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	has := func() string { b, _ := os.ReadFile(kept); return strings.TrimSpace(string(b)) }
	t.Setenv("CHIMERA_TEST_OLLAMA_PORT", "")
	t.Setenv(placesVar, "2")
	put(`echo "$3" > '` + kept + `'`)
	if err := tellTheSession(4, 0); err != nil || has() != "4" || os.Getenv(placesVar) != "4" {
		t.Errorf("told 4: %v, it has %q, and Chimera itself %q", err, has(), os.Getenv(placesVar))
	}
	if err := tellTheSession(0, 3); err != nil || has() != "4" {
		t.Errorf("another number than Chimera's was taken away: %v, it has %q", err, has())
	}
	if err := tellTheSession(0, 4); err != nil || has() != "" {
		t.Errorf("taken back: %v, it has %q", err, has())
	} else if v, set := os.LookupEnv(placesVar); set {
		t.Errorf("Chimera itself still has %q, and an Ollama that it starts would have it too", v)
	}
	put("true") // a session that doesn't take it
	if err := tellTheSession(4, 0); err == nil || has() != "" {
		t.Errorf("a session that didn't take it: %v", err)
	}
	t.Setenv("CHIMERA_TEST_OLLAMA_PORT", "18510") // a test's copy tells it nothing
	launchctl = "/no/such/program"
	if err := tellTheSession(4, 0); err != nil {
		t.Errorf("a test's copy: %v", err)
	}
}

// An app that doesn't come back is said plainly, and what would use Ollama meanwhile isn't held up for ever.
func TestAnOllamaThatDoesntComeBackIsSaid(t *testing.T) {
	m := newTheirMac(t, 0)
	m.broken = "Ollama was closed and macOS didn't open it again. Open it yourself"
	m.watches()
	m.until("Ollama to be looked at", func() bool { return m.gives() == 1 })
	m.press("/api/ollama/places", "")
	m.until("it to be tried", func() bool { opened, _ := m.did(); return opened == 1 && !m.o.ollama.places.opening() })
	if m.o.ollama.places.waits() || !ollamaUse.gate.TryRLock() {
		t.Fatal("everything waits for it")
	}
	ollamaUse.gate.RUnlock()
	m.open(0) // its person opens it: the session has the number, so it's right from here on
	m.until("it to answer 4 at once", func() bool { return m.gives() == 4 })
	if s := m.says(); strings.Contains(s, "Open it yourself") {
		t.Errorf("the page still says: %s", s)
	}
}

// While Ollama's own app is being opened anew nothing starts another one in its place, though none answers.
func TestNoOtherOllamaTakesThePortMeanwhile(t *testing.T) {
	m := newTheirMac(t, 0)
	m.o.packed(t, "99.0.1", nil) // Chimera has one of its own to start
	plain := reopenApp
	wanted := make(chan error, 1)
	reopenApp = func(app int, at string, n int, _ bool) error {
		m.close()
		m.o.ollama.check() // something looks just now, and finds none
		if st := m.o.ollama.State(); st.Status != "starting" {
			t.Errorf("the page is told %+v", st)
		}
		go func() { wanted <- m.o.ollama.Start(20*time.Second, true) }() // the button that starts Ollama, or Connect
		time.Sleep(700 * time.Millisecond)
		m.open(n)
		return nil
	}
	defer func() { reopenApp = plain }()
	m.watches()
	m.until("Ollama to be looked at", func() bool { return m.gives() == 1 })
	m.press("/api/ollama/places", "")
	m.until("it to answer 4 at once", func() bool { return m.gives() == 4 })
	if err := <-wanted; err != nil {
		t.Errorf("who needed one meanwhile hears: %v", err)
	}
	if m.o.starts() != 0 {
		t.Error("Chimera started its own")
	}
}

// Closing and opening the app is done by a program that Chimera's own end doesn't end: quit in between, or killed, it leaves no
// Mac without its Ollama.
func TestOllamasAppIsOpenedAgainEvenIfChimeraIsKilled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a Mac's shell script")
	}
	dir := t.TempDir()
	wrote := filepath.Join(dir, "opened")
	if err := os.WriteFile(filepath.Join(dir, "open"), []byte("#!/bin/sh\necho \"$@ with $"+placesVar+", secret $MY_SECRET_TOKEN\" >> '"+wrote+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// An app that takes a second to close, and says when it begins to.
	app := exec.Command("/bin/sh", "-c", `trap 'touch "$0/closing"; sleep 1; exit 0' TERM; touch "$0/up"; while :; do sleep 0.1; done`, dir)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	over := make(chan struct{})
	go func() { _ = app.Wait(); close(over) }()
	t.Cleanup(func() { _ = app.Process.Kill(); <-over })
	waitFor(t, "the app", func() bool { return fileExists(filepath.Join(dir, "up")) })

	self, _ := os.Executable()
	chimera := exec.Command(self, "-test.run", "^TestFakeChimeraThatOpensOllamaAnew$")
	chimera.Env = append(os.Environ(), "CHIMERA_FAKE_ANEW="+strconv.Itoa(app.Process.Pid), "CHIMERA_FAKE_OPENER="+dir, "MY_SECRET_TOKEN=not for Ollama")
	if err := chimera.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the app to be asked to close", func() bool { return fileExists(filepath.Join(dir, "closing")) })
	if fileExists(wrote) {
		t.Error("it was opened before it had closed")
	}
	_ = chimera.Process.Kill()
	_ = chimera.Wait()
	select {
	case <-over:
	case <-time.After(20 * time.Second):
		t.Fatal("the app doesn't close")
	}
	waitFor(t, "it to be opened again", func() bool { b, _ := os.ReadFile(wrote); return bytes.HasSuffix(b, []byte("\n")) })
	if b, _ := os.ReadFile(wrote); string(b) != "-g -j -a /Applications/Ollama.app with 4, secret \n" {
		t.Errorf("opened with: %s", b)
	}
}

// TestFakeChimeraThatOpensOllamaAnew is no test: it's the Chimera that the one above kills.
func TestFakeChimeraThatOpensOllamaAnew(t *testing.T) {
	app, _ := strconv.Atoi(os.Getenv("CHIMERA_FAKE_ANEW"))
	if app == 0 {
		t.Skip("the Chimera that another test kills")
	}
	t.Setenv("CHIMERA_DESK_PROGRAMS", os.Getenv("CHIMERA_FAKE_OPENER")) // (no test has any of its own accord)
	fmt.Println(reopenTheApp(app, "/Applications/Ollama.app", 4, false))
}

// What can go wrong with it is said in words: an app that's gone already, and one that macOS doesn't open.
func TestWhyOllamasAppDidntOpenAgain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a Mac's shell script")
	}
	dir := t.TempDir()
	t.Setenv("CHIMERA_DESK_PROGRAMS", dir)
	if err := reopenTheApp(os.Getpid(), "/Applications/Ollama.app", 4, false); err == nil || !strings.Contains(err.Error(), "left as it is") {
		t.Fatalf("where nothing opens it again: %v", err) // and this test isn't closed
	}
	if err := os.WriteFile(filepath.Join(dir, "open"), []byte("#!/bin/sh\necho \"$@\" >> '"+dir+"/asked'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := reopenTheApp(99999999, "/Applications/Ollama.app", 4, false); err == nil || !strings.Contains(err.Error(), "had just been closed") {
		t.Errorf("one that's gone: %v", err)
	}
	app := exec.Command("/bin/sleep", "600")
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Wait() }()
	if err := reopenTheApp(app.Process.Pid, "/Applications/Ollama.app", 0, true); err == nil || !strings.Contains(err.Error(), "didn't open it again") {
		t.Errorf("one that doesn't open: %v", err)
	}
	if asked, _ := os.ReadFile(filepath.Join(dir, "asked")); string(asked) != strings.Repeat("-g -a /Applications/Ollama.app\n", 5) { // with its window, which was open
		t.Errorf("macOS was asked %q", asked)
	}
}

// ---------- how it was started ----------

// TestFakeOllamasApp is no test: it's Ollama's own app, which starts its server from its own folder and ends with it.
func TestFakeOllamasApp(t *testing.T) {
	server := os.Getenv("OLLAMA_FAKE_SERVER")
	if server == "" {
		t.Skip("the stand-in app that another test starts")
	}
	cmd := exec.Command(server, "-test.run", "^TestFakeOllamaProgram$", "--", "serve")
	if err := cmd.Start(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM)
	<-sig
	_ = cmd.Process.Signal(syscall.SIGTERM)
	_ = cmd.Wait()
	os.Exit(0)
}

// Who answers at Ollama's port, and with which number it was started, is read from the program itself: the app's server, or one
// that somebody started in a terminal.
func TestHowAnOllamaWasStartedIsReadFromIt(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("read with a Mac's own programs")
	}
	o := newOwnOllamaApp(t)
	port, _ := strconv.Atoi(o.port)
	self, _ := os.Executable()
	at := filepath.Join(realDir(t.TempDir()), "My Apps", "Ollama.app")
	main, server := filepath.Join(at, "Contents", "MacOS", "Ollama"), filepath.Join(at, "Contents", "Resources", "ollama")
	for _, p := range []string{main, server} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.Link(self, p); err != nil {
			if out, err := exec.Command("/bin/cp", self, p).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}
	}
	up := func(cmd *exec.Cmd, env ...string) (stop func()) {
		t.Helper()
		cmd.Env = append(append(os.Environ(), "OLLAMA_HOST=127.0.0.1:"+o.port, "OLLAMA_FAKE_SERVER="+server), env...)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		longWait(t, "it to answer", func() bool { return portOpen("127.0.0.1:" + o.port) })
		return func() { _ = cmd.Process.Signal(syscall.SIGTERM); _ = cmd.Wait() }
	}
	app := exec.Command(main, "-test.run", "^TestFakeOllamasApp$")
	stop := up(app, placesVar+"=3")
	s := seeWhoAnswers(port)
	if pid, _ := o.lastPID(t); s.PID != pid || s.By != startedByApp || s.App != app.Process.Pid || s.At != at || s.Set != 3 || !s.Known {
		t.Errorf("the app's: %+v, want program %d of %d at %s with 3", s, pid, app.Process.Pid, at)
	}
	stop()
	byHand := exec.Command(server, "-test.run", "^TestFakeOllamaProgram$", "--", "serve")
	stop = up(byHand)
	if s := seeWhoAnswers(port); s != (ollamaStart{PID: byHand.Process.Pid, Known: true}) {
		t.Errorf("one started by hand: %+v", s)
	}
	stop()
	if s := seeWhoAnswers(port); s != (ollamaStart{}) {
		t.Errorf("none: %+v", s)
	}
}

// What the system's own programs write, as it is on a Mac.
func TestReadingWhoAnswers(t *testing.T) {
	for want, out := range map[int]string{
		812:  "p812\nf4\nn127.0.0.1:11434",
		4242: "p99\nf4\nn*:11434\np4242\nf4\nn127.0.0.1:11434\nf5\nn[::1]:11434",
		99:   "p99\nf4\nn*:11434\nf5\nn*:11434\np812\nf4\nn[::1]:11434",
		0:    "",
	} {
		if got := lsofListener(out, 11434); got != want {
			t.Errorf("lsof's %q gives %d, want %d", out, got, want)
		}
	}
	for _, c := range []struct {
		line        string
		parent, set int
		ok          bool
	}{
		{"21602 /Applications/Ollama.app/Contents/Resources/ollama serve HOME=/Users/alex OLLAMA_MODELS=/Volumes/Big Drive/models OLLAMA_NUM_PARALLEL=4 USER=alex", 21602, 4, true},
		{"    1 /opt/homebrew/opt/ollama/bin/ollama serve PATH=/usr/bin:/bin OLLAMA_NUM_PARALLEL=", 1, 0, true},
		{"  300 ollama serve HOME=/Users/alex MY_OLLAMA_NUM_PARALLEL=9", 300, 0, true},
		{"  300 ollama serve HOME=/Users/alex OLLAMA_NUM_PARALLEL=many", 300, 0, true},
		{"  300 ollama serve", 300, 0, false}, // macOS doesn't show it
		{"", 0, 0, false},
	} {
		if parent, set, ok := psPlaces(c.line); parent != c.parent || set != c.set || ok != c.ok {
			t.Errorf("%q: %d %d %v", c.line, parent, set, ok)
		}
	}
}

// Whether Ollama works for somebody else shows in what its models' programs do between two looks. The first look says nothing, nor
// does one a long time after the last.
func TestWhetherOllamaWorksForAnother(t *testing.T) {
	m := newTheirMac(t, 0)
	p, secs := m.o.ollama.places, 100.0
	ollamaWorks = func(int) float64 { return secs }
	at := ollamaStart{PID: 812}
	look := func(after time.Duration, did float64) (time.Duration, bool) {
		p.mu.Lock()
		p.workAt, p.still = p.workAt.Add(-after), p.still.Add(-after)
		p.mu.Unlock()
		secs += did
		return p.rests(at)
	}
	if rests, worked := p.rests(at); worked || rests > time.Second {
		t.Errorf("the first look: %s, %v", rests, worked)
	}
	if rests, worked := look(3*time.Second, 0.012); worked || rests < 3*time.Second { // 0.4% is what it has at rest
		t.Errorf("at rest: %s, %v", rests, worked)
	}
	if rests, worked := look(3*time.Second, 1.1); !worked || rests > time.Second {
		t.Errorf("at work: %s, %v", rests, worked)
	}
	if rests, worked := look(3*time.Second, 0.012); worked || rests < 3*time.Second || rests > 5*time.Second {
		t.Errorf("at rest again: %s, %v", rests, worked)
	}
	if rests, worked := look(placesGap, 5); worked || rests > time.Second { // some time in between, and it may still be at it
		t.Errorf("after a long time without a look: %s, %v", rests, worked)
	}
	// What it has done for this Chimera isn't taken for another's, with that one connected all the while.
	m.loaded.Store(true)
	m.clients.Store(1)
	m.o.ollama.check()
	ollamaUse.now.Add(1)
	if use := p.inUse(at); use != usedByUs {
		t.Errorf("in a reply of this Chimera's it's used %q", use)
	}
	secs += 60
	ollamaUse.now.Add(-1)
	time.Sleep(2 * placesTick)
	if use := p.inUse(at); use != usedByUs {
		t.Errorf("just after that it's used %q", use)
	}
}

func TestReadingHowMuchOllamaWorks(t *testing.T) {
	list := "    1   2:03.50\n21614  37:42.54\n21614   0:10.01\n  300 100:00.00\n2161  1:00.00\n21614"
	if got := psWorked(list, 21614); got < 2272.54 || got > 2272.56 {
		t.Errorf("a Mac's: %v seconds", got)
	}
	if got := psWorked("812 01:02:03\n812 00:00:07", 812); got != 3730 {
		t.Errorf("Linux's: %v seconds", got)
	}
	if got := psWorked("", 812); got != 0 {
		t.Errorf("none: %v", got)
	}
	if got := psSecs(" 4-01:02:03"); got != 4*86400+3723 {
		t.Errorf("an app that has run for days: %v seconds", got)
	}
}

// With no number set it's one answer at a time, but not with an older Ollama, nor with a model on MLX: they choose themselves.
func TestHowManyAnswersAnOllamaGives(t *testing.T) {
	for _, c := range []struct {
		s         ollamaStart
		gguf, mlx int
	}{
		{ollamaStart{Known: true, Set: 4, Version: "0.40.21"}, 4, 4},
		{ollamaStart{Known: true, Version: "0.40.21"}, 1, 0},
		{ollamaStart{Known: true, Version: "0.10.0"}, 1, 0},
		{ollamaStart{Known: true, Version: "0.9.6"}, 0, 0},
		{ollamaStart{Known: true, Set: 2, Version: "0.5.7"}, 2, 2},
		{ollamaStart{Known: true}, 0, 0},
		{ollamaStart{Set: 4, Version: "0.40.21"}, 0, 0},
	} {
		if a, b := c.s.gives(false), c.s.gives(true); a != c.gguf || b != c.mlx {
			t.Errorf("%+v gives %d, and %d on MLX", c.s, a, b)
		}
	}
}

// Ollama's first line, as its app's server writes it.
func configLine(n string) string {
	return `time=2026-12-28T19:08:39.402-06:00 level=INFO source=routes.go:2514 msg="server config" env="map[HTTPS_PROXY: OLLAMA_CONTEXT_LENGTH:131072 OLLAMA_HOST:http://127.0.0.1:11434 OLLAMA_MAX_QUEUE:512 OLLAMA_NO_CLOUD:true` + n + ` OLLAMA_ORIGINS:[http://localhost app://*] OLLAMA_REMOTES:[ollama.com] http_proxy: no_proxy:]"` + "\n"
}

// Where a program's environment can't be read its log is: only that log's two ends, and only one that is being written.
func TestTheNumberFromOllamasLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	asked := `[GIN] 2026/12/28 - 19:09:12 | 200 |      24.708µs |       127.0.0.1 | GET      "/api/version"` + "\n"
	many := strings.Repeat(asked, 6000) // half a megabyte
	for name, c := range map[string]struct {
		log  string
		want int
		ok   bool
	}{
		"just started":                       {configLine(" OLLAMA_NUM_PARALLEL:4"), 4, true},
		"long ago":                           {configLine(" OLLAMA_NUM_PARALLEL:4") + many, 4, true},
		"started again since":                {configLine(" OLLAMA_NUM_PARALLEL:4") + many + configLine(" OLLAMA_NUM_PARALLEL:0") + asked, 0, true},
		"twice in a short one":               {configLine(" OLLAMA_NUM_PARALLEL:1") + asked + configLine(" OLLAMA_NUM_PARALLEL:3") + asked, 3, true},
		"an old one that doesn't say":        {configLine("") + asked, 0, false},
		"none of Ollama's":                   {many, 0, false},
		"empty":                              {"", 0, false},
		"a model that writes about the line": {asked + `msg="chat" text="OLLAMA_NUM_PARALLEL:8"` + "\n", 0, false},
	} {
		if err := os.WriteFile(path, []byte(c.log), 0o644); err != nil {
			t.Fatal(err)
		}
		if n, size, ok := logPlaces(path, time.Now()); n != c.want || ok != c.ok || ok && size != int64(len(c.log)) {
			t.Errorf("%s: %d %v, %d bytes", name, n, ok, size)
		}
	}
	// A log of six gigabytes, which nobody reads through.
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(configLine(" OLLAMA_NUM_PARALLEL:2"))
	_ = f.Truncate(6 << 30)
	_, _ = f.WriteAt([]byte(asked), 6<<30)
	f.Close()
	if began := time.Now(); true {
		if n, _, ok := logPlaces(path, time.Now()); n != 2 || !ok || time.Since(began) > 2*time.Second {
			t.Errorf("the long one: %d %v after %s", n, ok, time.Since(began))
		}
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(path, old, old)
	if _, _, ok := logPlaces(path, time.Now()); ok {
		t.Error("a log that nobody writes in is taken for the one that answers")
	}
	if _, _, ok := logPlaces(filepath.Join(t.TempDir(), "none.log"), time.Now()); ok {
		t.Error("no log at all")
	}
}

// On Linux it's the system that keeps a service's log, and not everybody may read that.
func TestTheNumberFromLinuxsJournal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	put := func(does string) {
		if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte("#!/bin/sh\n"+does+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put(`[ "$*" = "-b -q -o cat --no-pager _PID=812" ] || exit 1
echo "time=2026-12-28 level=INFO msg=starting"
cat <<'EOF'
` + configLine(" OLLAMA_NUM_PARALLEL:3") + `EOF
while :; do echo "[GIN] 200"; done`) // it would go on for ever: nothing after the line is waited for
	began := time.Now()
	if n, ok := journalPlaces(812); n != 3 || !ok || time.Since(began) > 3*time.Second {
		t.Errorf("%d %v after %s", n, ok, time.Since(began))
	}
	put(`echo "No journal files were opened due to insufficient permissions." >&2; exit 1`)
	if _, ok := journalPlaces(812); ok {
		t.Error("one that may not be read")
	}
	if _, ok := journalPlaces(0); ok {
		t.Error("no program")
	}
}

// Whose program listens at a port, on Linux.
func TestWhoListensAtAPortOnLinux(t *testing.T) {
	was := procDir
	t.Cleanup(func() { procDir = was })
	procDir = t.TempDir()
	put := func(path, text string) {
		p := filepath.Join(procDir, path)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("self/net/tcp", "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"+
		"   0: 0100007F:2CAA 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 31230 1 0000000000000000 100 0 0 10 0\n")
	for pid, socket := range map[string]string{"300": "socket:[999]", "301": "socket:[31230]"} {
		put(pid+"/stat", pid+" (ollama) S 1 "+pid+" "+pid+" 0 -1 4194304 0 0 0 0 0 0 0 0 20 0 1 0 100 0 0")
		_ = os.MkdirAll(filepath.Join(procDir, pid, "fd"), 0o755)
		if err := os.Symlink(socket, filepath.Join(procDir, pid, "fd", "3")); err != nil {
			t.Fatal(err)
		}
	}
	if got := procListener(11434); got != 301 {
		t.Errorf("11434 is %d's", got)
	}
	if got := procListener(80); got != 0 {
		t.Errorf("80 is %d's", got)
	}
}

// It's looked at once for each start of Ollama, also for one that was closed and opened again between two looks.
func TestAnOllamaIsLookedAtOncePerStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("its program here is /bin/sleep")
	}
	o := newOwnOllamaApp(t)
	p, base := o.ollama.places, "http://127.0.0.1:"+o.port
	looks, now := 0, ollamaStart{}
	was := whoAnswers
	t.Cleanup(func() { whoAnswers = was })
	whoAnswers = func(int) ollamaStart { looks++; return now }
	program := func() *exec.Cmd {
		c := exec.Command("/bin/sleep", "600")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
		return c
	}
	first := program()
	now = ollamaStart{PID: first.Process.Pid, Set: 4, Known: true}
	p.look(base, "0.40.21", true)
	for range 5 {
		p.look(base, "0.40.21", false)
	}
	if looks != 1 || p.now().gives(false) != 4 {
		t.Errorf("looked %d times: %+v", looks, p.now())
	}
	_ = first.Process.Kill()
	_ = first.Wait()
	now = ollamaStart{PID: program().Process.Pid, Known: true}
	p.look(base, "0.40.21", false)
	p.look(base, "0.40.21", false)
	if looks != 2 || p.now().gives(false) != 1 {
		t.Errorf("another program: looked %d times in all: %+v", looks, p.now())
	}
	// Its number can't be read: that stays unknown, and isn't tried for ever.
	looks, now = 0, ollamaStart{}
	p.look(base, "0.40.21", true)
	for range 9 {
		p.look(base, "0.40.21", false)
	}
	if looks != 3 || p.now().gives(false) != 0 {
		t.Errorf("one that can't be read: looked %d times: %+v", looks, p.now())
	}
	// One at another address isn't looked for on this computer.
	looks, now = 0, ollamaStart{Set: 4, Known: true}
	p.look("http://192.0.2.7:11434", "0.40.21", true)
	if looks != 0 || p.now().gives(false) != 0 {
		t.Errorf("another computer's: looked %d times: %+v", looks, p.now())
	}
}

// ---------- Chimera's own ----------

// The Ollama that Chimera starts gets the number of Steps at once, unless its person set one, or an engine is lent, or the
// memory holds fewer.
func TestChimerasOwnOllamaGivesAsManyAnswersAsItTakesSteps(t *testing.T) {
	big := []ModelInfo{{Name: "big:20b", SizeBytes: 20_000_000_000, KV: 81920, Context: 262144, ParamsB: 30, Caps: []string{"completion"}}}
	small := []ModelInfo{{Name: "small:8b", SizeBytes: 5_000_000_000, KV: 20480, Context: 262144, ParamsB: 8, Caps: []string{"completion"}}}
	helped := append([]ModelInfo{{Name: "hydra:1.0", SizeBytes: 2_900_000_000, KV: 147456, Context: 262144, ParamsB: 4, Caps: []string{"completion"}}}, small...)
	for _, c := range []struct {
		name         string
		steps        int
		ram          float64
		known        []ModelInfo
		theirs       string
		lent         string // an engine
		want, window string
	}{
		{name: "one step at a time, as ever", steps: 1, ram: 96, known: small, window: "32768"},
		{name: "three", steps: 3, ram: 96, known: small, want: "3", window: "32768"},
		{name: "nothing known of the models yet", steps: 3, ram: 96, want: "3", window: "32768"},
		{name: "their own number", steps: 4, ram: 96, known: small, theirs: "2", want: "2", window: "32768"},
		{name: "an engine gets the work", steps: 4, ram: 96, known: small, lent: `"params_b": 35`, window: "32768"},
		{name: "one of an unknown size too, though its file isn't there now", steps: 4, ram: 96, known: small, lent: `"model_paths": ["/Volumes/Gone/some-model.gguf"]`, window: "32768"},
		{name: "one that's lent by name only doesn't", steps: 4, ram: 96, known: small, lent: `"params_b": 125, "by_name_only": true`, want: "4", window: "32768"},
		{name: "nor does a small one", steps: 4, ram: 96, known: small, lent: `"model_paths": ["/Volumes/Gone/Tiny-4B-Q4_K_M.gguf"]`, want: "4", window: "32768"},
		{name: "the memory holds fewer", steps: 4, ram: 48, known: big, want: "3", window: "32768"},
		{name: "or only one", steps: 4, ram: 36, known: big, window: "32768"},
		{name: "four, but not with the usual window", steps: 4, ram: 36, known: helped, want: "4", window: "16384"},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := newOwnOllamaApp(t, func(cfg *Config) { cfg.MaxSlots = c.steps })
			o.sys = SysInfo{OS: "macOS", RAMGB: c.ram}
			o.b.system = "darwin-arm64"
			o.ollama.known = c.known
			if c.theirs != "" {
				t.Setenv(placesVar, c.theirs)
			}
			if c.lent != "" {
				spec := `[{"id": "mine", "name": "Mine", "command": ["/nowhere/run"], "port": 59991, "lend": true, ` + c.lent + `}]`
				if err := os.WriteFile(filepath.Join(o.dataDir, "engines.json"), []byte(spec), 0o644); err != nil {
					t.Fatal(err)
				}
				if !o.node.lendsEngines() {
					t.Fatal("no engine is lent")
				}
			}
			env := map[string]string{}
			for _, kv := range o.b.env() {
				k, v, _ := strings.Cut(kv, "=")
				env[k] = v
			}
			if env[placesVar] != c.want || env["OLLAMA_CONTEXT_LENGTH"] != c.window {
				t.Errorf("started with %q answers at once and a window of %s, want %q and %s", env[placesVar], env["OLLAMA_CONTEXT_LENGTH"], c.want, c.window)
			}
		})
	}
}

// The window that a request gets which names none is made for each answer at once: it's shorter where that takes too much.
func TestTheUsualWindowIsShorterWithMorePlaces(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.sys = SysInfo{OS: "macOS", RAMGB: 96}
	helper := ModelInfo{Name: "hydra:1.0", SizeBytes: 2_900_000_000, KV: 147456, Context: 262144, Caps: []string{"completion"}}
	light := ModelInfo{Name: "light:8b", SizeBytes: 5_000_000_000, KV: 20480, Context: 262144, Caps: []string{"completion"}}
	for _, c := range []struct {
		models         []ModelInfo
		window, places int
		want           int
	}{
		{[]ModelInfo{helper, light}, 131072, 1, 131072},
		{[]ModelInfo{light}, 131072, 4, 131072},
		{[]ModelInfo{helper, light}, 131072, 4, 32768}, // 4 of 128K would take 77 GB
		{[]ModelInfo{{Name: "wide:70b", SizeBytes: 60_000_000_000, KV: 900_000, Caps: []string{"completion"}}}, 32768, 4, lookWindow},
		{[]ModelInfo{helper}, 0, 4, 0}, // Ollama's own choice, on a small graphics card
	} {
		o.ollama.known = c.models
		if got := o.b.windowFor(c.window, c.places); got != c.want {
			t.Errorf("%s, %d of %d: %d, want %d", c.models[0].Name, c.places, c.window, got, c.want)
		}
	}
}

// When Steps at once changes, Chimera's own Ollama is started again for it, after the reply that's being written, and only once.
func TestChimerasOwnOllamaFollowsStepsAtOnce(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.sys = SysInfo{OS: "macOS", RAMGB: 96}
	o.packed(t, "99.0.1", nil)
	idle := ownIdle
	t.Cleanup(func() { ownIdle = idle })
	ownIdle = 300 * time.Millisecond
	go o.ollama.loop()
	longWait(t, "Chimera's own Ollama", o.ours)
	if env := o.env(t); env[placesVar] != "" || o.ollama.places.now().gives(false) != 1 || o.ollama.places.view() != nil {
		t.Fatalf("with one step at a time it was started with %q, and the page says %+v", env[placesVar], o.ollama.places.view())
	}
	asked := false
	ev := o.runLocalPrompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "slowly please"}}, NeedCtx: 100, Model: "tiny:1b"}, "", func(ev genEvent) {
		if ev.Type == "delta" && !asked {
			asked = true
			if w := askPage(o.App, "/api/settings", `{"max_slots": 3}`); w.Code != 200 {
				t.Errorf("%d %s", w.Code, w.Body)
			}
			if v := o.ollama.places.view(); v == nil || v.Say != "Ollama answers one at a time now. Chimera starts it again as soon as nothing uses it, and then it answers 3 at once." || v.Button != "" || !o.ollama.places.waits() {
				t.Errorf("the page says %+v", v)
			}
		}
		o.ollama.Kick()
	})
	if ev.Type != "done" || o.starts() != 1 {
		t.Fatalf("the reply was cut off: %+v", ev)
	}
	three := func() bool { return o.ours() && o.ollama.places.now().gives(false) == 3 && !o.ollama.places.waits() }
	longWait(t, "it to give 3 answers at once", func() bool { o.ollama.Kick(); return three() })
	for range 6 {
		o.ollama.Kick()
		time.Sleep(80 * time.Millisecond)
	}
	if env := o.env(t); o.starts() != 2 || env[placesVar] != "3" || !three() {
		t.Fatalf("started %d times, the last time with %q", o.starts(), env[placesVar])
	}
	if v := o.ollama.places.view(); v == nil || v.Say != "Ollama answers 3 at once here." || v.Button != "" {
		t.Errorf("then the page says %+v", v)
	}
	if ms := o.annotate(o.ollama.State().Models); len(ms) != 1 || ms[0].Places != 3 {
		t.Errorf("the network hears %+v", ms)
	}
	askPage(o.App, "/api/settings", `{"max_slots": 1}`)
	longWait(t, "it to give one at a time again", func() bool {
		o.ollama.Kick()
		return o.ours() && o.starts() == 3 && o.ollama.places.now().gives(false) == 1
	})
	if env := o.env(t); env[placesVar] != "" {
		t.Errorf("back at one it was started with %q", env[placesVar])
	}
}

// ownWithTools is an app whose own Ollama has a model with tools, and a chat in it that asks its person whether a command may run.
func ownWithTools(t *testing.T) (o *ownOllamaApp, gen *generation, yes func()) {
	t.Helper()
	o = newOwnOllamaApp(t)
	o.sys = SysInfo{OS: "macOS", RAMGB: 96}
	o.packed(t, "99.0.1", nil)
	t.Setenv("OLLAMA_FAKE_TOOLS", "1")
	t.Setenv("OLLAMA_FAKE_DO", "slow") // a start takes about what a real one does
	idle := ownIdle
	t.Cleanup(func() { ownIdle = idle })
	ownIdle = 300 * time.Millisecond
	go o.ollama.loop()
	longWait(t, "Chimera's own Ollama", o.ours)
	folder := chatFolderWith(t, nil)
	gen, err := o.gens.Start(chatReq{Message: "Try it with a command and tell me.", Model: "tiny:1b", Here: true, Folder: folder, ToolsOn: true, NoWeb: true, NoNotes: true})
	if err != nil {
		t.Fatal(err)
	}
	var q *openAsk
	longWait(t, "its question", func() bool { gen.mu.Lock(); defer gen.mu.Unlock(); q = gen.ask; return q != nil })
	time.Sleep(2 * ownIdle) // they read it: Ollama has nothing to do meanwhile
	return o, gen, func() {
		t.Helper()
		if err := gen.answer(q.ask.ID, AskAnswer{Yes: true}); err != nil {
			t.Fatal(err)
		}
		waitSaved(t, o.App, gen)
		s, _ := o.sessions.Get(gen.sessionID)
		if r := s.Messages[len(s.Messages)-1]; r.Status != "" || r.Content != "hello " || len(r.Rounds) != 1 || r.Rounds[0].Calls[0].Error {
			t.Errorf("the reply: status %q, %q, error %q, %s", r.Status, r.Content, r.Error, mustJSON(r.Rounds))
		}
	}
}

// A reply that's at its tools, or asks its person something, isn't cut off by another number: Chimera's own Ollama is started again
// once that reply is done. When it has ended for another reason meanwhile, the reply's next step waits until there's one again.
func TestAReplyAtItsToolsKeepsChimerasOwnOllama(t *testing.T) {
	t.Run("another number", func(t *testing.T) {
		o, _, yes := ownWithTools(t)
		askPage(o.App, "/api/settings", `{"max_slots": 3}`)
		for range 10 {
			o.ollama.Kick()
			time.Sleep(80 * time.Millisecond)
		}
		if o.starts() != 1 {
			t.Errorf("it was started again under a reply that waits for its person")
		}
		yes()
		longWait(t, "it to give 3 answers at once", func() bool {
			o.ollama.Kick()
			return o.ours() && o.starts() == 2 && o.ollama.places.now().gives(false) == 3
		})
	})
	t.Run("one that ended", func(t *testing.T) {
		o, _, yes := ownWithTools(t)
		server, _ := o.lastPID(t)
		_ = killProgram(server)
		gone(t, "the server", server)
		yes()
	})
}

// Nor does it cut another program off: an editor's assistant that Chimera's own Ollama writes a long answer for has it to its end.
func TestAnotherProgramsAnswerFromChimerasOwnIsntCutOff(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.sys = SysInfo{OS: "macOS", RAMGB: 96}
	o.packed(t, "99.0.1", nil)
	idle, tick, wait, clients, works := ownIdle, placesTick, ownOthersWait, portClients, ollamaWorks
	t.Cleanup(func() {
		ownIdle, placesTick, ownOthersWait, portClients, ollamaWorks = idle, tick, wait, clients, works
	})
	ownIdle, placesTick, ownOthersWait = 300*time.Millisecond, 40*time.Millisecond, 500*time.Millisecond
	var writes atomic.Bool
	began := time.Now()
	portClients = func(string, int) int { return 1 } // the editor stays connected
	ollamaWorks = func(int) float64 {
		if writes.Load() {
			return time.Since(began).Seconds()
		}
		return 1e6
	}
	loaded := filepath.Join(t.TempDir(), "loaded")
	if err := os.WriteFile(loaded, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OLLAMA_FAKE_LOADED", loaded)
	go o.ollama.loop()
	longWait(t, "Chimera's own Ollama", o.ours)
	writes.Store(true)
	time.Sleep(2 * ownIdle)
	p := o.ollama.places
	p.look(o.ollama.Client().Base, "0.40.21", false) // as somebody looks at it, what it has loaded isn't forgotten in between
	if p.mu.Lock(); !p.loaded {
		t.Error("a look forgets that a model is loaded")
	}
	p.mu.Unlock()
	askPage(o.App, "/api/settings", `{"max_slots": 3}`)
	longWait(t, "it to be seen that another program uses it", func() bool { o.ollama.Kick(); return !o.ollama.places.waits() })
	for range 15 { // longer than Ollama's own app would wait for it at the door
		o.ollama.Kick()
		time.Sleep(80 * time.Millisecond)
	}
	if o.starts() != 1 {
		t.Fatal("it was started again while it wrote for another program")
	}
	writes.Store(false)
	longWait(t, "it to give 3 answers at once", func() bool {
		o.ollama.Kick()
		return o.ours() && o.starts() == 2 && o.ollama.places.now().gives(false) == 3
	})
}

// What another program has begun since the last look, seconds ago, isn't cut off either.
func TestWhatBeginsWithChimerasOwnAtTheLastMomentIsntCutOff(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.sys = SysInfo{OS: "macOS", RAMGB: 96}
	o.packed(t, "99.0.1", nil)
	idle, clients := ownIdle, portClients
	t.Cleanup(func() { ownIdle, portClients = idle, clients })
	ownIdle = 100 * time.Millisecond
	portClients = func(string, int) int { return 1 }
	loaded := filepath.Join(t.TempDir(), "loaded")
	t.Setenv("OLLAMA_FAKE_LOADED", loaded)
	if err := o.ollama.Start(time.Minute, true); err != nil {
		t.Fatal(err)
	}
	server, _ := o.lastPID(t)
	minds := func() {
		time.Sleep(3 * ownIdle)
		o.b.mu.Lock()
		p := o.b.proc
		o.b.mu.Unlock()
		o.b.mind(p)
	}
	o.updateConfig(func(c *Config) { c.MaxSlots = 3 })
	o.ollama.check() // nothing is loaded yet
	if err := os.WriteFile(loaded, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if minds(); !alive(server) {
		t.Fatal("it was stopped as another program had just begun")
	}
	_ = os.Remove(loaded)
	o.ollama.check()
	minds()
	gone(t, "the server, once nobody uses it", server)
}

// Chimera's own gets its number with nobody asked. So a big model that its person keeps to themselves is weighed as well: with more
// windows than one its longest chat would be half as long, and its tools might be gone. A person's own number stands, and keeps no step
// of the network away.
func TestAModelTheyDontShareKeepsItsWindow(t *testing.T) {
	small := ModelInfo{Name: "small:2b", SizeBytes: 3_100_000_000, KV: 12288, Context: 262144, ParamsB: 2.2, Caps: []string{"completion", "tools"}}
	mine := ModelInfo{Name: "mine:24b", SizeBytes: 14_300_000_000, KV: 40960, Context: 131072, ParamsB: 24, Caps: []string{"completion", "tools"}}
	for _, steps := range []int{1, 2, 3} {
		o := newOwnOllamaApp(t, func(c *Config) { c.MaxSlots, c.Unshared = steps, []string{mine.Name} })
		o.sys = SysInfo{OS: "macOS", RAMGB: 24}
		o.b.system = "darwin-arm64"
		o.ollama.known = []ModelInfo{small, mine}
		at := ollamaStart{Known: true, By: startedHere, Version: "0.40.21", Set: placesOf(o.b.env())}
		if m := o.annotateWith([]ModelInfo{mine}, at.gives)[0]; m.CtxMax < 32768 || noTools(m) != "" {
			t.Errorf("%d steps at once: started with %d places its longest chat is %d tokens, and with tools it %q", steps, at.Set, m.CtxMax, noTools(m))
		}
		o.ollama.known = []ModelInfo{small} // without it
		if n, _ := o.ollama.places.wantOf(true); n != steps {
			t.Errorf("%d steps at once, with the small one alone: %d", steps, n)
		}
	}
}

func TestAPersonsOwnNumberKeepsNoStepAway(t *testing.T) {
	o := newOwnOllamaApp(t, func(c *Config) { c.MaxSlots = 2 })
	t.Setenv(placesVar, "2")
	o.sys = SysInfo{OS: "macOS", RAMGB: 96}
	o.packed(t, "99.0.1", nil)
	go o.ollama.loop()
	longWait(t, "Chimera's own Ollama", o.ours)
	askPage(o.App, "/api/settings", `{"max_slots": 4}`)
	if p := o.ollama.places; p.waits() || !strings.Contains(p.view().Say, "since "+placesVar+" is set to that on this computer") {
		t.Errorf("it takes no new step: %v, and the page says: %+v", p.waits(), p.view())
	}
}

// Should a start not give what it was for, it isn't tried again and again.
func TestChimerasOwnOllamaIsntStartedForTheSameNumberTwice(t *testing.T) {
	o := newOwnOllamaApp(t, func(c *Config) { c.MaxSlots = 3 })
	o.sys = SysInfo{OS: "macOS", RAMGB: 96}
	one, three := &ownServer{}, &ownServer{places: 3}
	if n := o.b.otherPlaces(one); n != 3 {
		t.Errorf("started with none it should give %d", n)
	}
	o.b.placesFor = 3 // it has just been started again for that
	if n := o.b.otherPlaces(one); n != 0 {
		t.Errorf("and is started for %d again", n)
	}
	if n := o.b.otherPlaces(three); n != 0 || o.b.placesFor != 0 {
		t.Errorf("once it has them: %d, %d", n, o.b.placesFor)
	}
	t.Setenv(placesVar, "2")
	if n := o.b.otherPlaces(one); n != 0 {
		t.Errorf("over its person's own number: %d", n)
	}
}

// ---------- what it takes of the memory ----------

// Ollama makes a window for each of the answers it gives at once, so with four places a model holds a window of a quarter.
func TestAWindowCountsForEveryPlace(t *testing.T) {
	usable := 77.3
	m := ModelInfo{Name: "qwen4:35b", SizeBytes: 60_900_000_000, KV: 20480, Context: 1048576, ParamsB: 56, Caps: []string{"completion"}}
	one, _ := fitModel(m, usable)
	if got := roomyCtx(m, usable, one); one != 524288 || got != 131072 {
		t.Errorf("one place: %d at the most, a chat gets %d", one, got)
	}
	m.Places = 4
	four, _ := fitModel(m, usable)
	if got := roomyCtx(m, usable, four); four != 131072 || got != 65536 {
		t.Errorf("four places: %d at the most, a chat gets %d", four, got)
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.sys = SysInfo{OS: "macOS", RAMGB: 96}
	list := []ModelInfo{m, {Name: "far:120b", Remote: "ollama.com", Caps: []string{"completion"}}, {Name: "vectors:1b", Caps: []string{"embedding"}}, {Name: "apple:27b", SizeBytes: 19_400_000_000, KV: 65536, Context: 262144, Caps: []string{"completion"}, mlx: true}}
	got := a.annotateWith(list, ollamaStart{Known: true, Version: "0.40.21"}.gives)
	if got[0].Places != 1 || got[1].Places != 0 || got[2].Places != 0 || got[3].Places != 0 {
		t.Errorf("with no number set: %d, %d, %d, %d", got[0].Places, got[1].Places, got[2].Places, got[3].Places)
	}
	if got = a.annotateWith(list, ollamaStart{Known: true, Set: 4, Version: "0.40.21"}.gives); got[0].Places != 4 || got[1].Places != 0 || got[2].Places != 0 || got[3].Places != 4 || got[0].CtxRoomy != 65536 || got[3].CtxRoomy != 131072 {
		t.Errorf("with four: %d, %d, %d, %d, a chat gets %d, and %d on MLX", got[0].Places, got[1].Places, got[2].Places, got[3].Places, got[0].CtxRoomy, got[3].CtxRoomy)
	}
	if got = a.annotate(list); got[0].Places != 0 || got[0].CtxRoomy != 131072 {
		t.Errorf("with an Ollama nobody can say it of: %d, a chat gets %d", got[0].Places, got[0].CtxRoomy)
	}
}

func TestHowManyPlacesTheMemoryHolds(t *testing.T) {
	for _, c := range []struct {
		name   string
		m      ModelInfo
		usable float64
		want   int
	}{
		{"a big Mac", ModelInfo{Name: "qwen4:35b", SizeBytes: 37_000_000_000, KV: 20480, Context: 1048576}, 77.3, 4},
		{"a laptop with the same in 4 bits", ModelInfo{Name: "qwen4:35b", SizeBytes: 20_000_000_000, KV: 20480, Context: 1048576}, 25.9, 3},
		{"a small laptop", ModelInfo{Name: "qwen4:35b", SizeBytes: 15_000_000_000, KV: 20480, Context: 1048576}, 17.3, 1},
		{"a small model on a graphics card", ModelInfo{Name: "small:9b", SizeBytes: 6_600_000_000, KV: 32768, Context: 262144}, 16.7, 4},
		{"one that's bigger than the card", ModelInfo{Name: "qwen4:35b", SizeBytes: 37_000_000_000, KV: 20480, Context: 1048576}, 8.1, 1},
		{"a window of its own that's short", ModelInfo{Name: "old:7b", SizeBytes: 4_000_000_000, KV: 262144, Context: 8192}, 17.3, 2},
		{"the helper, whose jobs are short", ModelInfo{Name: "hydra:1.0", SizeBytes: 2_900_000_000, KV: 147456, Context: 262144}, 16.7, 4},
		{"one that makes pictures", ModelInfo{Name: "paint:21b", SizeBytes: 12_800_000_000, Caps: []string{"image"}}, 16.7, 4},
		{"one that runs elsewhere", ModelInfo{Name: "far:120b", Remote: "ollama.com"}, 16.7, 4},
	} {
		if c.m.Caps == nil {
			c.m.Caps = []string{"completion"}
		}
		if got := placesHeld(c.m, c.usable, 4); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

// The page names the model that leaves room for no more, and the button offers no more than that.
func TestNoMorePlacesThanTheMemoryHolds(t *testing.T) {
	m := newTheirMac(t, 0)
	m.o.sys = SysInfo{OS: "macOS", RAMGB: 48}
	m.o.ollama.check()
	m.o.ollama.mu.Lock()
	m.o.ollama.state.Models = []ModelInfo{{Name: "big:20b", SizeBytes: 20_000_000_000, KV: 122880, Context: 262144, ParamsB: 30, Caps: []string{"completion"}}}
	m.o.ollama.mu.Unlock()
	if s := m.says(); !strings.HasSuffix(s, "Every answer then takes memory of its own. This computer's memory holds 2 answers of big:20b at once, each with room for a long chat. [Let Ollama answer 2 at once]") {
		t.Errorf("the page says: %s", s)
	}
	m.o.updateConfig(func(c *Config) { c.Unshared = []string{"big:20b"} }) // it isn't lent any more, so it's in nobody's way
	if s := m.says(); !strings.HasSuffix(s, "[Let Ollama answer 4 at once]") {
		t.Errorf("without that one the page says: %s", s)
	}
	m.o.updateConfig(func(c *Config) { c.Unshared = nil })
	m.o.sys = SysInfo{OS: "macOS", RAMGB: 36}
	if s := m.says(); s != "This computer's memory holds one answer of big:20b at a time, so Ollama is left at that. []" {
		t.Errorf("with room for one the page says: %s", s)
	}
	if w := m.press("/api/ollama/places", ""); w.Code != 409 {
		t.Errorf("a press all the same: %d %s", w.Code, w.Body)
	}
}

// A look at a picture names the window that the model's chats have once Ollama gives several answers at once, and nothing before.
func TestALookAtAPictureNamesItsWindowWithMorePlaces(t *testing.T) {
	m := newTheirMac(t, 0)
	windows := make(chan any, 9)
	m.mu.Lock()
	plain := m.http.Handler
	m.mu.Unlock()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			plain.ServeHTTP(w, r)
			return
		}
		var asked struct {
			Options map[string]any `json:"options"`
		}
		_ = json.NewDecoder(r.Body).Decode(&asked)
		windows <- asked.Options["num_ctx"]
		writeJSON(w, 200, map[string]any{"message": map[string]any{"content": "a cat"}})
	}))
	defer srv.Close()
	m.o.ollama.check()
	m.o.ollama.mu.Lock()
	m.o.ollama.state.Models = []ModelInfo{{Name: "sees:9b", SizeBytes: 6_600_000_000, KV: 20480, Context: 262144, Caps: []string{"completion", "vision"}}}
	m.o.ollama.mu.Unlock()
	c := NewOllamaClient(srv.URL)
	c.window = m.o.ollama.lookIn
	look := func() any {
		if _, err := c.ChatImage(context.Background(), "sees:9b", "", "What is it?", []byte("a picture"), nil); err != nil {
			t.Fatal(err)
		}
		return <-windows
	}
	if n := look(); n != nil {
		t.Errorf("with an answer at a time it asks for a window of %v", n)
	}
	m.o.ollama.places.mu.Lock()
	m.o.ollama.places.at.Set = 4
	m.o.ollama.places.mu.Unlock()
	if n := look(); n != float64(131072) {
		t.Errorf("with four it asks for a window of %v", n)
	}
}

// ---------- the network ----------

// Beside others a model writes slower than it does. That isn't taken for its speed, by which the network picks a computer.
func TestSeveralAtOnceSayNothingOfAModelsSpeed(t *testing.T) {
	var together sync.WaitGroup // those that are to be written at the same time
	alone := atomic.Bool{}
	alone.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			w.Write([]byte(`{}`))
			return
		}
		speed := 40
		if !alone.Load() {
			together.Done()
			together.Wait()
			speed = 10
		}
		fmt.Fprintf(w, `{"message":{"role":"assistant","content":"hello"},"done":true,"done_reason":"stop","eval_count":%d,"eval_duration":1000000000}`+"\n", speed)
	}))
	defer srv.Close()
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	a.sys = roomySys
	a.updateConfig(func(c *Config) { c.MaxSlots, c.YoursLast = 2, true })
	a.ollama.state = OllamaState{Status: "running", Models: []ModelInfo{midM}}
	h := newHandedBack(t)
	step := func(id string) *Assignment {
		return &Assignment{StepID: id, Model: "mid:8b", Messages: []ChatMessage{{Role: "user", Content: "hi"}}, NumCtx: 4096}
	}
	if f := h.run(t, a, step("one")); f.Error != "" || a.perf.Get("mid:8b").TokS != 40 {
		t.Fatalf("alone: %+v, %v tokens a second", f, a.perf.Get("mid:8b").TokS)
	}
	alone.Store(false)
	together.Add(2)
	a.node.runStep(h.c, step("two"))
	if f := h.run(t, a, step("three")); f.Error != "" {
		t.Fatalf("beside another: %+v", f)
	}
	waitFor(t, "both to be done", func() bool { return a.node.ollamaSteps() == 0 })
	if got := a.perf.Get("mid:8b"); got.TokS != 40 || got.Runs != 1 {
		t.Errorf("after two at once it's taken for %v tokens a second", got.TokS)
	}
}

// While Ollama waits for a quiet moment to be started again in, its computer asks for no new work, and it does again after that.
func TestNoNewStepWhileOllamaWaitsToBeStartedAgain(t *testing.T) {
	n, asked := lendingTo(t)
	p := n.app.ollama.places
	p.mu.Lock()
	p.asked = time.Now()
	p.mu.Unlock()
	n.ensureLoop()
	time.Sleep(1200 * time.Millisecond)
	if got := asked.Load(); got > 0 {
		t.Errorf("asked %d times", got)
	}
	if hb := n.says(n.app.config()); !hb.Lending {
		t.Error("the network is told that it doesn't lend, so steps meant for it would be refused")
	}
	p.mu.Lock()
	p.others = true // it's another program that it waits for
	p.mu.Unlock()
	n.interruptPoll()
	waitWithin(t, "work to be asked for again", 5*time.Second, func() bool { return asked.Load() > 0 })
}

// A copy of Chimera that's being tested, and one that's told where its Ollama is, never has a hand in the app.
func TestATestsCopyHasNoHandInOllamasApp(t *testing.T) {
	for name, set := range map[string]func(t *testing.T, m *theirMac){
		"--ollama given":   func(t *testing.T, m *theirMac) { m.o.ollamaOverride = "http://127.0.0.1:" + m.o.port },
		"the variable set": func(t *testing.T, m *theirMac) { t.Setenv("CHIMERA_NO_BUILTIN_OLLAMA", "1") },
	} {
		t.Run(name, func(t *testing.T) {
			m := newTheirMac(t, 0, func(c *Config) { c.OllamaPlaces = 4 })
			set(t, m)
			m.watches()
			m.until("Ollama to be looked at", func() bool { return m.gives() == 1 })
			if w := m.press("/api/ollama/places", ""); w.Code != 409 || strings.Contains(m.says(), "[Let") {
				t.Errorf("the button: %d; the page says %s", w.Code, m.says())
			}
			m.looks()
			if opened, told := m.did(); opened != 0 || len(told) != 0 {
				t.Errorf("opened anew %d times, the session was told %v", opened, told)
			}
		})
	}
}

// Where Chimera has no hand in it, the page says what a person can do.
func TestWhatToDoWhereChimeraCant(t *testing.T) {
	if s := placesHint(ollamaStart{By: startedAsService}, 4); !strings.Contains(s, "sudo systemctl edit ollama") || !strings.Contains(s, `Environment="OLLAMA_NUM_PARALLEL=4"`) || !strings.Contains(s, "sudo systemctl restart ollama") {
		t.Errorf("a service: %s", s)
	}
	if s := placesHint(ollamaStart{}, 3); runtime.GOOS != "windows" && s != "It was started outside its app, so Chimera can't change that. Started with OLLAMA_NUM_PARALLEL=3, it answers 3 at once." {
		t.Errorf("one started by hand: %s", s)
	}
}
