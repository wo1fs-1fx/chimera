package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// What the page remembers is kept in the data folder: another window, another port and the next version have it.
func TestWhatThePageRemembersIsKeptByChimera(t *testing.T) {
	a, _ := engineApp(t, nil)
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	get := func(want string) {
		t.Helper()
		if code, b := notesCall(t, srv, "GET", "/api/page-settings", nil); code != 200 || strings.TrimSpace(string(b)) != `{"settings":`+want+`}` {
			t.Fatalf("kept: %d %s, want %s", code, b, want)
		}
	}
	put := func(want int, body any) {
		t.Helper()
		if code, b := notesCall(t, srv, "PUT", "/api/page-settings", body); code != want {
			t.Fatalf("telling it %.200v: %d %s, want %d", body, code, b, want)
		}
	}
	type set = map[string]any
	get(`{}`)
	put(200, set{"settings": set{"chimera.view": "chat", "chimera.think.m:qwen3:32b": "off"}})
	put(200, set{"settings": set{"chimera.view": "library"}})
	put(200, set{"settings": set{"chimera.view": "models", "chimera.list": "0", "chimera.rail": nil}, "only_new": true}) // an old browser's
	get(`{"chimera.list":"0","chimera.rail":null,"chimera.think.m:qwen3:32b":"off","chimera.view":"library"}`)
	put(200, set{"settings": set{"chimera.list": nil}})
	put(200, set{"settings": set{"chimera.list": "0"}, "only_new": true}) // taken away stays away
	want := `{"chimera.list":null,"chimera.rail":null,"chimera.think.m:qwen3:32b":"off","chimera.view":"library"}`
	get(want)

	// What isn't the page's is refused, with the rest of what came with it.
	for _, bad := range []any{
		set{"settings": set{"chimera.view": "chat", "theme": "x"}},
		set{"settings": set{"chimera.": "x"}},
		set{"settings": set{"chimera.a\nb": "x"}},
		set{"settings": set{"chimera." + strings.Repeat("a", 300): "x"}},
		set{"settings": set{"chimera.view": 3}},
		set{"settings": set{"chimera.view": set{"a": "b"}}},
		set{"settings": set{"chimera.big": strings.Repeat("x", pageSettingsMax)}},
		set{"settings": set{"chimera.big": strings.Repeat("x", 3*pageSettingsMax)}},
		"nonsense",
	} {
		put(400, bad)
	}
	get(want)

	// The next Chimera on this data folder.
	path := filepath.Join(a.dataDir, "page-settings.json")
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("its file: %v %v", fi, err)
	}
	kept, ok := newPageSettings(a.dataDir, os.ReadFile).all()
	if !ok || len(kept) != 4 || kept["chimera.view"] == nil || *kept["chimera.view"] != "library" || kept["chimera.list"] != nil {
		t.Fatalf("read again: %v %v", kept, ok)
	}

	// A file that can't be read counts as none, and the next change writes a whole one.
	for _, broken := range []string{"", "{", `{"settings":{"chimera.view":1}}`, `[1]`} {
		if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		s, one := newPageSettings(a.dataDir, os.ReadFile), "1"
		if kept, ok := s.all(); !ok || len(kept) != 0 {
			t.Fatalf("a broken file %q: %v %v", broken, kept, ok)
		}
		if err := s.change(map[string]*string{"chimera.rail": &one}, false); err != nil {
			t.Fatal(err)
		}
		var f pageSettingsFile
		if b, _ := os.ReadFile(path); json.Unmarshal(b, &f) != nil || len(f.Settings) != 1 {
			t.Fatalf("after a broken file: %s", b)
		}
	}
}

// Two windows change things at the same moment: each change is kept.
func TestTwoWindowsTellingWhatChangedLoseNothing(t *testing.T) {
	dir := t.TempDir()
	s := newPageSettings(dir, os.ReadFile)
	want := map[string]*string{}
	var wg sync.WaitGroup
	for w := range 8 {
		for i := range 10 {
			k, v := fmt.Sprintf("chimera.w%d.%d", w, i), fmt.Sprint(i)
			want[k] = &v
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 10 {
				v := fmt.Sprint(i)
				if err := s.change(map[string]*string{fmt.Sprintf("chimera.w%d.%d", w, i): &v}, i%2 == 0); err != nil {
					t.Error(err)
				}
				s.all()
			}
		}()
	}
	wg.Wait()
	kept, _ := s.all()
	again, _ := newPageSettings(dir, os.ReadFile).all()
	if !reflect.DeepEqual(kept, want) || !reflect.DeepEqual(again, want) {
		t.Errorf("%d kept and %d in the file, want %d", len(kept), len(again), len(want))
	}
}

// A disk that hangs doesn't keep the page from opening, and a change that can't be saved isn't said to be.
func TestASlowDiskDoesntHoldUpThePage(t *testing.T) {
	dir, go_ := t.TempDir(), make(chan struct{})
	s := newPageSettings(dir, func(p string) ([]byte, error) { <-go_; return []byte(`{"settings":{"chimera.view":"chat"}}`), nil })
	start := time.Now()
	if _, ok := s.all(); ok || time.Since(start) > 3*pageSettingsWait {
		t.Errorf("said what it hadn't read after %v", time.Since(start))
	}
	v := "library"
	if err := s.change(map[string]*string{"chimera.view": &v}, false); err == nil {
		t.Error("a change was kept over a file not read yet")
	}
	close(go_)
	if kept, ok := s.all(); !ok || kept["chimera.view"] == nil || *kept["chimera.view"] != "chat" {
		t.Errorf("once it's read: %v %v", kept, ok)
	}
	if err := os.Mkdir(filepath.Join(dir, "page-settings.json.tmp"), 0o755); err != nil { // nothing can be written there
		t.Fatal(err)
	}
	if err := s.change(map[string]*string{"chimera.view": &v}, false); err == nil {
		t.Error("a change that couldn't be written was said to be kept")
	}
	if kept, _ := s.all(); *kept["chimera.view"] != "chat" {
		t.Error("what couldn't be written stands")
	}
}

// The page's side (web/page-settings.js), with Node.
func TestAWindowOpensOnWhatChimeraKeeps(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_page_settings_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
