package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const aBrowser = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36"
const theWindow = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.2 Safari/605.1.15 Chimera/1.3.0"

// folderOf12 is a data folder as Chimera 1.2.0 leaves it: settings, and nothing about what runs or what the page keeps.
func folderOf12(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	c := loadConfig(dir)
	c.SetupDone = true
	if err := saveConfig(dir, c); err != nil {
		t.Fatal(err)
	}
	return dir
}

// started is a Chimera that starts on a data folder, with a window of a kind ("" for none), and what its page asks of it.
func started(t *testing.T, dir, kind string) (a *App, ask func(method, path, agent, body string) (int, string)) {
	t.Helper()
	a = NewApp(dir, 7999, 0, "http://127.0.0.1:1")
	if kind != "" {
		in, w := io.Pipe()
		t.Cleanup(func() { w.Close() })
		a.shell = newShellLine(kind, in, io.Discard)
	}
	mux := http.NewServeMux()
	a.pageSettingsRoutes(mux)
	a.holdsFolder = true
	a.noteRunning() // as main does right after
	return a, func(method, path, agent, body string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("User-Agent", agent)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
}

func picksNow(t *testing.T, ask func(method, path, agent, body string) (int, string)) string {
	t.Helper()
	var f pageSettingsFile
	if code, b := ask("GET", "/api/page-settings", theWindow, ""); code != 200 || json.Unmarshal([]byte(b), &f) != nil {
		t.Fatalf("%d %s", code, b)
	}
	if v := f.Settings[picksName]; v != nil {
		return *v
	}
	return ""
}

// The first time Chimera's window opens on a data folder of 1.2.0's, it offers to bring what was picked in the browser,
// until that has come or was turned down.
func TestThePicksOfAnOlderChimerasPage(t *testing.T) {
	var opened []string
	old := openInWeb
	openInWeb = func(u string, own bool) { opened = append(opened, u) }
	t.Cleanup(func() { openInWeb = old })

	dir := folderOf12(t)
	_, ask := started(t, dir, "mac")
	offer := picksNow(t, ask)
	if from, ok := strings.CutPrefix(offer, "offer "); !ok || from == "" {
		t.Fatalf("a window on a folder of 1.2.0's has %q", offer)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "page-settings.json")); err != nil || !strings.Contains(string(b), offer) {
		t.Errorf("it isn't kept: %s %v", b, err)
	}
	// It stands when Chimera is started again, though 1.3.0 has run on the folder now.
	_, ask = started(t, dir, "mac")
	if again := picksNow(t, ask); again != offer {
		t.Fatalf("the second start has %q", again)
	}
	// Its button opens the page in the browser of before.
	if code, b := ask("POST", "/api/page-settings/bring", theWindow, "{}"); code != 200 || len(opened) != 1 || opened[0] != "http://127.0.0.1:7999/" {
		t.Errorf("%d %s, opened %q", code, b, opened)
	}
	// What the window itself hands over, or changes, isn't what it waits for.
	for _, body := range []string{`{"settings":{"chimera.view":"library"},"only_new":true}`, `{"settings":{"chimera.mode":"offline"}}`} {
		if code, b := ask("PUT", "/api/page-settings", theWindow, body); code != 200 || picksNow(t, ask) != offer {
			t.Errorf("after %s of the window's own: %d %s, %q", body, code, b, picksNow(t, ask))
		}
	}
	// Nor is what another page changes, or a browser that has nothing.
	for _, body := range []string{`{"settings":{"chimera.mode":"hydra"}}`, `{"settings":{},"only_new":true}`} {
		if code, b := ask("PUT", "/api/page-settings", aBrowser, body); code != 200 || picksNow(t, ask) != offer {
			t.Errorf("after %s: %d %s, %q", body, code, b, picksNow(t, ask))
		}
	}
	// The browser hands over what only it had: they've come, and what was picked in the window since stands.
	if code, b := ask("PUT", "/api/page-settings", aBrowser, `{"settings":{"chimera.view":"chat","chimera.model":"here:qwen3:32b"},"only_new":true}`); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	if got := picksNow(t, ask); got != "came" {
		t.Errorf("once they've come: %q", got)
	}
	if _, b := ask("GET", "/api/page-settings", theWindow, ""); !strings.Contains(b, `"chimera.model":"here:qwen3:32b"`) || !strings.Contains(b, `"chimera.view":"library"`) {
		t.Errorf("kept now: %s", b)
	}
	if code, _ := ask("POST", "/api/page-settings/bring", theWindow, "{}"); code != 409 || len(opened) != 1 {
		t.Errorf("there's nothing left to bring, and it answered %d and opened %q", code, opened)
	}
	_, ask = started(t, dir, "mac")
	if got := picksNow(t, ask); got != "came" {
		t.Errorf("the next start: %q", got)
	}
}

// Nobody else is offered anything.
func TestNoPicksToBring(t *testing.T) {
	for what, c := range map[string]struct {
		kind   string
		change func(dir string)
	}{
		"no window of its own":        {"", nil},
		"a window on Linux":           {"linux", nil},
		"a folder nobody has used":    {"mac", func(dir string) { c := loadConfig(dir); c.SetupDone = false; _ = saveConfig(dir, c) }},
		"1.3.0 has run there already": {"mac", func(dir string) { writeRunFile(dir, runFile{PID: 1, Ended: "asked"}) }},
		"the page keeps things there": {"mac", func(dir string) {
			_ = os.WriteFile(filepath.Join(dir, "page-settings.json"), []byte(`{"settings":{"chimera.view":"chat"}}`), 0o600)
		}},
	} {
		dir := folderOf12(t)
		if c.change != nil {
			c.change(dir)
		}
		_, ask := started(t, dir, c.kind)
		if got := picksNow(t, ask); got != "" {
			t.Errorf("%s: %q", what, got)
		}
		if code, b := ask("PUT", "/api/page-settings", aBrowser, `{"settings":{"chimera.model":"x"},"only_new":true}`); code != 200 || picksNow(t, ask) != "" {
			t.Errorf("%s, and a browser hands something over: %d %s, %q", what, code, b, picksNow(t, ask))
		}
	}
	// One that was turned down stays so.
	dir := folderOf12(t)
	_, ask := started(t, dir, "mac")
	if code, b := ask("PUT", "/api/page-settings", theWindow, `{"settings":{"chimera.picks":"no"}}`); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	_, _ = ask("PUT", "/api/page-settings", aBrowser, `{"settings":{"chimera.model":"x"},"only_new":true}`)
	_, ask = started(t, dir, "mac")
	if got := picksNow(t, ask); got != "no" {
		t.Errorf("turned down, and now %q", got)
	}
}

func TestThePageOffersToBringThePicks(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_bring_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Logf("%s", out)
}
