package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Making way for a newer build, Chimera waits for the words of its own window, which closes with it, and for
// nothing else: not for a browser's window, not when it just quits, and not for long when nothing comes.
func TestChimeraWaitsForItsOwnWindowsWords(t *testing.T) {
	const long, moment = 5 * time.Second, 300 * time.Millisecond
	for _, c := range []struct {
		what, stream, why string
		leaves            bool
		wait              time.Duration
		least, most       time.Duration
	}{
		{"its own window, that takes its time", "?live=1&own=1", "update", true, long, moment, long - time.Second},
		{"its own window at rest", "?rest=1&own=1", "newer", true, long, moment, long - time.Second},
		{"its own window, that says nothing", "?live=1&own=1", "update", false, moment, moment, long - time.Second},
		{"a browser's window", "?live=1", "update", false, long, 0, moment},
		{"its own window, but it just quits", "?live=1&own=1", "asked", false, long, 0, moment},
	} {
		a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
		srv := serveFor(t, a.routes())
		w := openLive(t, http.DefaultClient, srv.URL+"/api/stream"+c.stream)
		w.next("something")
		start := time.Now()
		a.QuitFor(c.why)
		if c.leaves {
			go func() {
				time.Sleep(moment)
				req, _ := http.NewRequest("POST", srv.URL+"/api/live/leave", strings.NewReader(`{"text":"half a message"}`))
				req.Header.Set("X-Chimera", "1")
				if res, err := http.DefaultClient.Do(req); err == nil {
					res.Body.Close()
				}
			}()
		}
		a.waitWindowLeaves(c.wait)
		if took := time.Since(start); took < c.least || took > c.most || c.leaves != fileExists(a.windowLeftPath()) {
			t.Errorf("%s: waited %v, words there: %v", c.what, took, fileExists(a.windowLeftPath()))
		}
	}
}

// A window that closes with Chimera as it's brought up to date leaves what was typed in it, and the next
// one gets it, once. At any other time nothing is taken, and nothing old is given.
func TestAWindowLeavesItsWordsForTheNext(t *testing.T) {
	dir := t.TempDir()
	const words = `{"at":1,"text":"half a message","chat":{"id":"moons"}}`
	ask := func(a *App, what, body string) (int, string) {
		t.Helper()
		rec, req := httptest.NewRecorder(), httptest.NewRequest("POST", "http://127.0.0.1/api/live/"+what, strings.NewReader(body))
		req.Header.Set("X-Chimera", "1")
		a.routes().ServeHTTP(rec, req)
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}
	next := func() *App { return NewApp(dir, 0, 0, "http://127.0.0.1:1") }

	a := next()
	if st, got := ask(a, "take", ""); st != 200 || got != "null" {
		t.Errorf("before anything was left: %d %s", st, got)
	}
	if st, _ := ask(a, "leave", words); st != http.StatusConflict || fileExists(a.windowLeftPath()) {
		t.Errorf("taken though Chimera goes on: %d", st)
	}
	a.QuitFor("asked")
	if st, _ := ask(a, "leave", words); st != http.StatusConflict || fileExists(a.windowLeftPath()) {
		t.Errorf("taken though Chimera just quits: %d", st)
	}

	for _, why := range []string{"update", "newer"} {
		a = next()
		a.QuitFor(why)
		for _, bad := range []string{"", "null", "[1]", `{"text":`, `{"text":"` + strings.Repeat("a", windowLeftMax) + `"}`} {
			if st, _ := ask(a, "leave", bad); st != http.StatusBadRequest || fileExists(a.windowLeftPath()) {
				t.Errorf("%.20q was taken: %d", bad, st)
			}
		}
		if st, got := ask(a, "leave", words); st != 200 {
			t.Fatalf("%s: %d %s", why, st, got)
		}
		if fi, err := os.Stat(a.windowLeftPath()); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("anybody may read it: %v %v", fi, err)
		}
		a = next()
		if st, got := ask(a, "take", ""); st != 200 || got != words {
			t.Errorf("%s: the next window got %d %s", why, st, got)
		}
		if st, got := ask(a, "take", ""); st != 200 || got != "null" {
			t.Errorf("%s: and another one %d %s", why, st, got)
		}
	}

	// Left behind long ago, or cut short by a full disk: not given, and gone.
	for what, change := range map[string]func(string) error{
		"an old one": func(p string) error { return os.Chtimes(p, time.Time{}, time.Now().Add(-windowLeftFor-time.Minute)) },
		"half a one": func(p string) error { return os.Truncate(p, 10) },
	} {
		a = next()
		a.QuitFor("update")
		if st, got := ask(a, "leave", words); st != 200 {
			t.Fatalf("%s: %d %s", what, st, got)
		}
		if err := change(a.windowLeftPath()); err != nil {
			t.Fatal(err)
		}
		if st, got := ask(next(), "take", ""); st != 200 || got != "null" || fileExists(a.windowLeftPath()) {
			t.Errorf("%s: %d %s", what, st, got)
		}
	}
}
