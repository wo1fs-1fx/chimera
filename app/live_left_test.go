package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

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
