package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// What worked in 1.2.0 and is done another way since goes on working.

// A model's list as a file's content: its lines, or a JSON file's own list. A list of anything but words had come out
// as blank lines, written over a good file and said to be done.
func TestAListAsAFilesContent(t *testing.T) {
	for _, c := range []struct{ path, content, want string }{
		{"data.json", `[{"name":"a"},{"name":"b"}]`, "[\n  {\n    \"name\": \"a\"\n  },\n  {\n    \"name\": \"b\"\n  }\n]\n"},
		{"n.json", `[1,2,3]`, "[\n  1,\n  2,\n  3\n]\n"},
		{"n.json", `["a",2,"c"]`, "[\n  \"a\",\n  2,\n  \"c\"\n]\n"},
		{"colours.json", `["red","blue"]`, "[\n  \"red\",\n  \"blue\"\n]\n"},
		{"lines.JSON", `["{","  \"a\": 1","}"]`, "{\n  \"a\": 1\n}"},
		{"a.txt", `["one","two"]`, "one\ntwo"},
		{"a.txt", `["one"]`, "one"},
		{"a.txt", `[1,2]`, "[\n  1,\n  2\n]\n"},
		{"zero.txt", `0`, "0"},
	} {
		a, wrong := readArgs("write_file", json.RawMessage(`{"path":"`+c.path+`","content":`+c.content+`}`))
		if wrong != "" || a.Content != c.want {
			t.Errorf("%s from %s: %q, want %q (%s)", c.path, c.content, a.Content, c.want, wrong)
		}
	}
	if a, wrong := readArgs("edit_file", json.RawMessage(`{"path":"x.txt","old_string":"5","new_string":0}`)); wrong != "" || a.NewString != "0" {
		t.Errorf("a 0 in place of a 5: %q (%s)", a.NewString, wrong)
	}
}

// Text is text whatever its name ends in: a certificate's key isn't a Keynote presentation, nor a table of text an
// Excel file. A PDF's own source, written by hand, is a PDF.
func TestTextUnderADocumentsName(t *testing.T) {
	key := "-----BEGIN PRIVATE KEY-----\nMIIB\n-----END PRIVATE KEY-----\n"
	if why := falseDocument("certs/server.key", key); why != "" {
		t.Errorf("a key: %s", why)
	}
	if why := falseDocument("talk.key", "# Our plans\n\n- one\n"); !strings.Contains(why, "a Keynote presentation") {
		t.Errorf("slides: %q", why)
	}
	ts := &toolSet{folder: realDir(t.TempDir()), set: toolSetVersion}
	d, tell, _, bad := ts.documentFrom(context.Background(), writeTo{name: "hello.pdf"}, "%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n", false)
	if d != nil || bad || tell != "" {
		t.Errorf("a PDF's source made into a document: %+v %q", d, tell)
	}
	for _, c := range []struct {
		name string
		text bool
		says string
	}{{"dev.key", true, ""}, {"dev.key", false, "a Keynote presentation"}, {"table.xls", true, ""}, {"table.xls", false, "an older Excel file"}, {"letter.docx", true, "Word"}, {"a.txt", true, ""}} {
		if why := documentEdit(c.name, c.text); (why == "") != (c.says == "") || !strings.Contains(why, c.says) {
			t.Errorf("edit_file on %s (text: %v): %q", c.name, c.text, why)
		}
	}
}

// One downloader at a time, whatever is asked for just as another download ends. Two of them ended the whole program.
func TestDownloadsAskedForAsOthersEnd(t *testing.T) {
	var at, most atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/pull":
			n := at.Add(1)
			for {
				if m := most.Load(); n <= m || most.CompareAndSwap(m, n) {
					break
				}
			}
			fmt.Fprintln(w, `{"status":"success"}`)
			at.Add(-1)
		case "/api/version":
			fmt.Fprint(w, `{"version":"0.40.21"}`)
		default:
			fmt.Fprint(w, `{"models":[]}`)
		}
	}))
	defer srv.Close()
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	defer a.Quit()
	a.ollama.check()
	const askers, each = 6, 250
	var done sync.WaitGroup
	for g := range askers {
		done.Add(1)
		go func() {
			defer done.Done()
			for i := range each { // asked for the moment the list is empty
				for left := 1; left > 0; runtime.Gosched() {
					a.pulls.mu.Lock()
					left = len(a.pulls.list)
					a.pulls.mu.Unlock()
				}
				a.pulls.Add(fmt.Sprintf("m%d-%d:1b", g, i))
			}
		}()
	}
	done.Wait()
	for by := time.Now().Add(time.Minute); len(a.pulls.View().Now) > 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(by) {
			t.Fatal("they never end")
		}
	}
	time.Sleep(20 * time.Millisecond)
	if n := len(a.pulls.View().Ended); most.Load() != 1 || n != askers*each {
		t.Errorf("%d downloads at once, %d of %d ended", most.Load(), n, askers*each)
	}
}

// A page from before 1.3.0, left open, reads the answer to its end: it says how the download goes, and how it ended.
func TestAnOlderPageFollowsItsDownload(t *testing.T) {
	go1 := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/pull":
			var req struct{ Model, Name string }
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Model+req.Name == "bad:1b" {
				fmt.Fprintln(w, `{"error":"pull model manifest: file does not exist"}`)
				return
			}
			fmt.Fprintln(w, `{"status":"pulling abc","digest":"sha256:abc","total":4000,"completed":1000}`)
			w.(http.Flusher).Flush()
			<-go1
			fmt.Fprintln(w, `{"status":"success"}`)
		case "/api/version":
			fmt.Fprint(w, `{"version":"0.40.21"}`)
		default:
			fmt.Fprint(w, `{"models":[]}`)
		}
	}))
	defer srv.Close()
	pace := pullsPace
	pullsPace = 5 * time.Millisecond
	defer func() { pullsPace = pace }()
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	defer a.Quit()
	a.ollama.check()
	page := httptest.NewServer(a.handler())
	defer page.Close()
	ask := func(model string) *http.Response {
		req, _ := http.NewRequest("POST", page.URL+"/api/ollama/pull", strings.NewReader(`{"model":"`+model+`"}`))
		req.Header.Set("X-Chimera", "1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%v %v", resp, err)
		}
		return resp
	}
	events := func(resp *http.Response, until string) (all []string) {
		defer resp.Body.Close()
		b := make([]byte, 4096)
		got := ""
		for !strings.Contains(got, until) {
			n, err := resp.Body.Read(b)
			got += string(b[:n])
			if err != nil {
				break
			}
			if strings.Contains(got, `"completed":1000`) {
				select {
				case <-go1:
				default:
					close(go1)
				}
			}
		}
		for _, l := range strings.Split(got, "\n") {
			if d, ok := strings.CutPrefix(l, "data: "); ok {
				all = append(all, d)
			}
		}
		return all
	}
	got := events(ask("good:1b"), `"type":"done"`)
	if last := got[len(got)-1]; last != `{"type":"done"}` || !slices.ContainsFunc(got, func(s string) bool {
		return strings.Contains(s, `"completed":1000`) && strings.Contains(s, `"total":4000`)
	}) {
		t.Errorf("a good one: %q", got)
	}
	if got = events(ask("bad:1b"), `"type":"error"`); !strings.Contains(got[len(got)-1], "no model of that name") {
		t.Errorf("a bad one: %q", got)
	}
}

// Started with nohup, Chimera goes on when its terminal closes.
func TestNohupKeepsChimeraRunning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no nohup")
	}
	if os.Getenv("CHIMERA_TEST_HUP") != "" { // what's started below
		os.Args = append(os.Args[:1], flag.Args()...)
		main()
		os.Exit(0)
	}
	if testing.Short() {
		t.Skip("starts a Chimera twice")
	}
	port := freePorts(t, 2)
	for _, ignored := range []bool{true, false} {
		dir := t.TempDir()
		sh := "exec \"$0\" \"$@\""
		if ignored {
			sh = "trap '' HUP; " + sh
		}
		cmd := exec.Command("/bin/sh", "-c", sh, os.Args[0], "-test.run=^TestNohupKeepsChimeraRunning$", "--", "--no-open", "--ui-port", fmt.Sprint(port), "--hub-port", fmt.Sprint(port+1), "--data-dir", dir, "--ollama", "http://127.0.0.1:1")
		cmd.Env = append(os.Environ(), "CHIMERA_TEST_HUP=1", "CHIMERA_NO_AUTOPOOL=1", "CHIMERA_NO_BUILTIN_OLLAMA=1", "CHIMERA_NO_DAEMON=1", "CHIMERA_TEST_QUIET=1", "HOME="+dir)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		ended := make(chan struct{})
		var how error
		go func() { how = cmd.Wait(); close(ended) }()
		for end := time.Now().Add(60 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping", port))
			if err == nil {
				resp.Body.Close()
				break
			}
			if time.Now().After(end) {
				t.Fatal("no Chimera after a minute")
			}
		}
		_ = cmd.Process.Signal(syscall.SIGHUP)
		select {
		case <-ended:
			if ignored {
				t.Error("it ended with its terminal, though started with nohup")
			} else if how != nil {
				t.Errorf("its terminal's end ended it at once, with nothing put in order: %v", how)
			}
		case <-time.After(map[bool]time.Duration{true: 1500 * time.Millisecond, false: 30 * time.Second}[ignored]):
			if !ignored {
				t.Error("without nohup it went on")
			}
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-ended:
		case <-time.After(20 * time.Second):
			_ = cmd.Process.Kill()
			t.Error("it didn't quit")
		}
	}
}

// Where $OLLAMA_HOST has the person's Ollama at a port of its own, the button still opens it: it answers there.
func TestAnOllamaAtItsOwnPortIsOpened(t *testing.T) {
	t.Setenv("OLLAMA_HOST", "127.0.0.1:1")
	var opened atomic.Int32
	old := openInstalledOllama
	openInstalledOllama = func() error { opened.Add(1); return nil }
	defer func() { openInstalledOllama = old }()
	for where, want := range map[string]int32{"": 1, "http://127.0.0.1:2": 0} { // in Settings
		opened.Store(0)
		a := NewApp(t.TempDir(), 0, 0, "")
		a.updateConfig(func(c *Config) { c.OllamaURL = where })
		if where != "" {
			a.ollama.SetURL(where)
		}
		a.ollama.builtin.anyInstalled = func() bool { return true }
		err := a.ollama.open(time.Millisecond)
		if err == nil || opened.Load() != want {
			t.Errorf("Settings say %q: opened %d times, %v", where, opened.Load(), err)
		}
		a.Quit()
	}
}
