package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// The windows open beside Chimera's as it's brought up to date are kept for the new build, the pages in them
// too, which are there only in memory: it has them once, and only after an update.
func TestWindowsBesideAreThereAfterAnUpdate(t *testing.T) {
	dir := t.TempDir()
	next := func() *App { return NewApp(dir, 0, 0, "http://127.0.0.1:1") }
	page := func(a *App, at string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		a.routes().ServeHTTP(rec, httptest.NewRequest("GET", "http://127.0.0.1"+at, nil))
		return rec.Code, rec.Body.String()
	}
	folder := t.TempDir()
	if err := os.WriteFile(folder+"/index.html", []byte("<h1>Pears</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := next()
	reply, file, gone := "/preview/"+a.previews.add("<h1>Quinces</h1>", "")+"/?a=1#top", "/preview/"+a.previews.addFile("index.html", folder)+"/index.html", "/preview/"+strings.Repeat("0", 32)+"/"
	var says closeSays
	if err := json.Unmarshal([]byte(`{"lost":"","front":false,"idle":900,"beside":[{"at":"/icon-192.png","x":-4.5,"y":20,"w":640,"h":480,"dock":true,"zoom":1.25},{"at":"`+reply+`"},{"at":"`+file+`"},{"at":"`+gone+`"},{"at":"https://example.com/"},{"at":"//example.com/"},{"at":""}]}`), &says); err != nil {
		t.Fatal(err)
	}
	a.leaveBeside(says.Beside)
	if fi, err := os.Stat(besideLeftIn(dir)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("anybody may read them: %v %v", fi, err)
	}
	a = next()
	got := a.takeBeside(true)
	if len(got) != 3 || got[0] != says.Beside[0] || got[1].At != reply || got[2].At != file {
		t.Fatalf("the new build opens %+v", got)
	}
	if code, body := page(a, strings.TrimSuffix(reply, "?a=1#top")); code != http.StatusOK || !strings.Contains(body, "Quinces") {
		t.Errorf("the page from a reply: %d %s", code, body)
	}
	if code, body := page(a, file); code != http.StatusOK || !strings.Contains(body, "Pears") {
		t.Errorf("the page in a chat's folder: %d %s", code, body)
	}
	if fileExists(besideLeftIn(dir)) || len(next().takeBeside(true)) != 0 {
		t.Error("they're opened once")
	}

	// Not when Chimera was just quit, nor a while later; and none that were open the time before.
	a.leaveBeside(says.Beside)
	if got := next().takeBeside(false); len(got) != 0 || fileExists(besideLeftIn(dir)) {
		t.Errorf("after a plain start: %+v", got)
	}
	a.leaveBeside(says.Beside)
	old := time.Now().Add(-windowLeftFor - time.Minute)
	if err := os.Chtimes(besideLeftIn(dir), old, old); err != nil {
		t.Fatal(err)
	}
	if got := next().takeBeside(true); len(got) != 0 || fileExists(besideLeftIn(dir)) {
		t.Errorf("much later: %+v", got)
	}
	a.leaveBeside(says.Beside)
	defer func(n int) { besidePreviewsMax = n }(besidePreviewsMax)
	besidePreviewsMax = 9 // too many big pages: the others come back all the same
	a.leaveBeside(says.Beside)
	if got := next().takeBeside(true); len(got) != 2 || got[1].At != file {
		t.Errorf("without the page that's too much: %+v", got)
	}
	a.leaveBeside(says.Beside)
	a.leaveBeside(nil)
	if fileExists(besideLeftIn(dir)) {
		t.Error("none is open now, and the last ones are still kept")
	}
	if err := os.WriteFile(besideLeftIn(dir), []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := next().takeBeside(true); len(got) != 0 || fileExists(besideLeftIn(dir)) {
		t.Errorf("a broken file: %+v", got)
	}
}
