package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// freePorts is the first of n free ports in a row.
func freePorts(t *testing.T, n int) int {
	t.Helper()
	for try := 0; try < 60; try++ {
		base := 21000 + randInt(20000)
		var held []net.Listener
		for p := base; p < base+n; p++ {
			ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
			if err != nil {
				break
			}
			held = append(held, ln)
		}
		for _, ln := range held {
			ln.Close()
		}
		if len(held) == n {
			return base
		}
	}
	t.Fatal("no free ports in a row")
	return 0
}

// oldCopy is a Chimera as it answers on this computer: 1.2.0 (its ping says only its version, its
// state the folder and what it does) or a newer one.
type oldCopy struct {
	srv    *http.Server
	port   int
	mu     sync.Mutex
	ping   string
	state  string
	chats  string
	work   string            // "" has no such route, as before 1.3.0
	more   map[string]string // other answers, by their path
	quits  []string
	slow   time.Duration // to quit
	killed chan struct{}
}

func startOldCopy(t *testing.T, port int, c *oldCopy) *oldCopy {
	t.Helper()
	c.port, c.killed = port, make(chan struct{})
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	c.srv = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		switch r.URL.Path {
		case "/api/ping":
			io.WriteString(w, c.ping)
		case "/api/state":
			io.WriteString(w, c.state)
		case "/api/sessions":
			io.WriteString(w, firstOf(c.chats, "[]"))
		case "/api/work":
			if c.work == "" {
				http.NotFound(w, r)
				return
			}
			io.WriteString(w, c.work)
		case "/api/quit":
			b, _ := io.ReadAll(r.Body)
			c.quits = append(c.quits, r.Header.Get("X-Chimera")+" "+string(b))
			io.WriteString(w, `{"ok":true}`)
			slow := c.slow
			go func() {
				time.Sleep(slow)
				c.srv.Close()
				close(c.killed)
			}()
		default:
			if b := c.more[r.URL.Path]; b != "" {
				io.WriteString(w, b)
				return
			}
			http.NotFound(w, r)
		}
	})}
	go func() { _ = c.srv.Serve(ln) }()
	t.Cleanup(func() { c.srv.Close() })
	return c
}

// asked is how it was asked to quit.
func (c *oldCopy) asked() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.quits)
}

func TestAFolderHasOneName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Moor Harbor") // the folder itself is called 001, and one mark in some 300 has that in it
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip(err)
	}
	if dataMark(dir) != dataMark(link) || dataMark(dir) != dataMark(dir+"/./") {
		t.Error("the same folder by another path reads as another folder")
	}
	if dataMark(dir) == dataMark(t.TempDir()) || strings.Contains(dataMark(dir), filepath.Base(dir)) {
		t.Error("another folder reads as the same, or the mark gives its path away")
	}
}

func TestWhichBuildIsOlder(t *testing.T) {
	built := time.Date(2026, 12, 23, 2, 0, 0, 500, time.UTC)
	for _, c := range []struct {
		version, built string
		older          bool
	}{
		{"", "", true},      // from before pings said a version
		{"1.2.0", "", true}, // an older version, whenever it was made
		{"1.2.0", "2026-12-30T00:00:00Z", true},
		{"1.3.0", "2026-12-23T01:59:59Z", true},  // the same version, made earlier
		{"1.3.0", "2026-12-23T02:00:00Z", false}, // this very build
		{"1.3.0", "2026-12-23T02:00:01Z", false}, // a newer one
		{"1.3.0", "", false},                     // it doesn't say: left alone
		{"1.4.0", "2026-01-01T00:00:00Z", false}, // a newer version, whenever it was made
	} {
		if got := (runningCopy{pingView: pingView{Version: c.version, Built: c.built}}).olderThan("1.3.0", built); got != c.older {
			t.Errorf("%q built %q older: %v, want %v", c.version, c.built, got, c.older)
		}
	}
}

// A 1.2.0 on this data folder is found by the folder its state names, asked to quit once, waited for, and
// what it was lending goes on; one on another folder is left alone and the next port is used.
func TestANewerBuildTakesAnOlderOnesPlace(t *testing.T) {
	dir := t.TempDir()
	base := freePorts(t, uiPortTries)
	other := startOldCopy(t, base, &oldCopy{ping: `{"app":"chimera","version":"1.2.0"}`, state: `{"data_dir":"/somewhere/else","lending":{"state":"connected"}}`})
	mine := startOldCopy(t, base+1, &oldCopy{ping: `{"app":"chimera","version":"1.2.0"}`, slow: 700 * time.Millisecond,
		state: fmt.Sprintf(`{"data_dir":%q,"built":"2026-12-23T00:56:39Z","lending":{"state":"connected","running":[]}}`, dir)})
	t0 := time.Now()
	place, still, err := claimFolder(dir, base, nil)
	if err != nil || still != nil || place == nil {
		t.Fatalf("claimed %v, still running %v: %v", place, still, err)
	}
	defer place.unlock()
	defer place.ln.Close()
	if time.Since(t0) < 700*time.Millisecond {
		t.Error("it didn't wait for the old copy to be gone")
	}
	if len(mine.asked()) != 1 || mine.asked()[0] != `1 {"why":"newer"}` || len(other.asked()) != 0 {
		t.Errorf("quits asked: %q of the one on this folder, %q of the other", mine.asked(), other.asked())
	}
	if place.port != base+1 || place.took == "" {
		t.Errorf("on port %d, having taken over from %q", place.port, place.took)
	}
	if r := takeResume(dir); r == nil || !r.Lending || r.Why != "newer" {
		t.Errorf("it was lending, and the note says %+v", r)
	}
	if r := takeResume(dir); r != nil {
		t.Error("the note counts twice")
	}
}

// This build, or a newer one, that runs here already is shown rather than replaced; one whose window has
// gone is replaced.
func TestARunningCopyIsShownNotReplaced(t *testing.T) {
	dir := t.TempDir()
	base := freePorts(t, uiPortTries)
	c := startOldCopy(t, base+2, &oldCopy{ping: fmt.Sprintf(`{"app":"chimera","version":%q,"built":%q,"data":%q,"shell":"mac"}`, Version, builtWords(), dataMark(dir)), work: `{"items":[],"lending":true}`})
	place, still, err := claimFolder(dir, base, nil)
	if err != nil || place != nil || still == nil || still.Port != base+2 || still.Shell != "mac" || len(c.asked()) != 0 {
		t.Fatalf("claimed %v, still running %+v, quits %q: %v", place, still, c.asked(), err)
	}
	c.mu.Lock()
	c.ping = strings.Replace(c.ping, `"shell":"mac"`, `"alone":true`, 1)
	c.mu.Unlock()
	place, still, err = claimFolder(dir, base, nil)
	if err != nil || place == nil || still != nil || len(c.asked()) != 1 {
		t.Fatalf("claimed %v, still running %+v, quits %q: %v", place, still, c.asked(), err)
	}
	defer place.unlock()
	defer place.ln.Close()
	if r := takeResume(dir); r == nil || !r.Lending {
		t.Errorf("it was lending before its window went, and the note says %+v", r)
	}
}

// Asked, a copy in the middle of something isn't cut off: it's looked at again until it's free, unless the
// person says to replace it now, or to leave it.
func TestABusyCopyIsAskedAbout(t *testing.T) {
	busyState := func(dir string) string {
		return fmt.Sprintf(`{"data_dir":%q,"lending":{"state":"disconnected","running":[{"model":"m"}]},"engines":[{"name":"Qwen","busy":true}],
			"drive_job":{"state":"running","title":"Copying"},"asset_tools":[{"name":"Blender","job":{"state":"running"}}]}`, dir)
	}
	t.Run("until it's free", func(t *testing.T) {
		dir, base := t.TempDir(), freePorts(t, uiPortTries)
		c := startOldCopy(t, base, &oldCopy{ping: `{"app":"chimera","version":"1.2.0"}`, state: busyState(dir),
			chats: fmt.Sprintf(`[{"title":"A game","pending":true,"updated":%q},{"title":"Long ago","pending":true,"updated":"2026-01-01T00:00:00Z"}]`, time.Now().Format(time.RFC3339))})
		asked := 0
		place, still, err := claimFolder(dir, base, func(r runningCopy, work []string) string {
			asked++
			want := []string{"it's working for another computer", "Qwen is writing", "Copying", "Blender is being installed", "a reply is being written in “A game”"}
			if !slices.Equal(work, want) {
				t.Errorf("in the middle of %q", work)
			}
			if asked == 2 {
				c.mu.Lock()
				c.state, c.chats = fmt.Sprintf(`{"data_dir":%q,"lending":{"state":"disconnected","running":[]}}`, dir), "[]"
				c.mu.Unlock()
			}
			return ""
		})
		if err != nil || place == nil || still != nil || asked != 2 || len(c.asked()) != 1 {
			t.Fatalf("claimed %v, still running %+v, asked %d times, quits %q: %v", place, still, asked, c.asked(), err)
		}
		place.unlock()
		place.ln.Close()
		if r := takeResume(dir); r == nil || r.Lending {
			t.Errorf("it wasn't lending, and the note says %+v", r)
		}
	})
	t.Run("a reply that was cut off", func(t *testing.T) { // as that copy was killed: its chat still says pending
		dir, base := t.TempDir(), freePorts(t, uiPortTries)
		now, rows := time.Now().Format(time.RFC3339), []string{}
		if err := os.Mkdir(filepath.Join(dir, "sessions"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, r := range []struct{ id, title, reply string }{{"aa", "Cut off", `"gen_id":"g1"`}, {"bb", "A game", `"gen_id":"g2"`}, {"cc", "A guide", `"task_id":"t1"`}, {"dd", "A guide cut off", `"task_id":"t2"`}} {
			rows = append(rows, fmt.Sprintf(`{"id":%q,"title":%q,"pending":true,"updated":%q}`, r.id, r.title, now))
			if err := os.WriteFile(filepath.Join(dir, "sessions", r.id+".json"), []byte(`{"messages":[{"role":"user"},{"role":"assistant","status":"pending",`+r.reply+`}]}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		c := startOldCopy(t, base, &oldCopy{ping: `{"app":"chimera","version":"1.2.0"}`, state: fmt.Sprintf(`{"data_dir":%q,"lending":{"state":"disconnected","running":[]}}`, dir),
			chats: "[" + strings.Join(rows, ",") + "]", more: map[string]string{"/api/chat/g2/stream": "data: {}\n\n", "/api/task/t1/stream": "data: {}\n\n"}})
		var said [][]string
		place, _, err := claimFolder(dir, base, func(r runningCopy, work []string) string {
			said = append(said, work)
			return "replace"
		})
		want := []string{"a reply is being written in “A game”", "a reply is being written in “A guide”"}
		if err != nil || place == nil || len(c.asked()) != 1 || len(said) != 1 || !slices.Equal(said[0], want) {
			t.Fatalf("claimed %v (%v), and said it was in the middle of %q", place, err, said)
		}
		place.unlock()
		place.ln.Close()
	})
	t.Run("left", func(t *testing.T) {
		dir, base := t.TempDir(), freePorts(t, uiPortTries)
		c := startOldCopy(t, base, &oldCopy{ping: `{"app":"chimera","version":"1.2.0"}`, state: busyState(dir)})
		place, still, err := claimFolder(dir, base, func(runningCopy, []string) string { return "leave" })
		if err != nil || place != nil || still == nil || len(c.asked()) != 0 {
			t.Fatalf("claimed %v, still running %+v, quits %q: %v", place, still, c.asked(), err)
		}
	})
}

// Two copies of this build on one folder: the second waits for the first to answer, then shows it.
func TestTheFolderIsHeldByOneCopy(t *testing.T) {
	dir := t.TempDir()
	base := freePorts(t, uiPortTries)
	first, _, err := claimFolder(dir, base, nil)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(600*time.Millisecond, func() { // it starts answering a little later
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, pingView{App: "chimera", Version: Version, Built: builtWords(), PID: os.Getpid(), Data: dataMark(dir)})
		})}
		t.Cleanup(func() { srv.Close() })
		_ = srv.Serve(first.ln)
	})
	place, still, err := claimFolder(dir, base, nil)
	if err != nil || place != nil || still == nil || still.PID != os.Getpid() {
		t.Fatalf("claimed %v beside it, still running %+v: %v", place, still, err)
	}
	first.unlock()
}

func TestTheNoteOfWhatRuns(t *testing.T) {
	a := NewApp(t.TempDir(), 7999, 0, "http://127.0.0.1:1")
	a.noteRunning()
	if fileExists(runFilePath(a.dataDir)) {
		t.Fatal("an App that doesn't hold its folder wrote running.json")
	}
	a.holdsFolder = true
	a.noteRunning()
	r, ok := readRunFile(a.dataDir)
	if !ok || r.PID != os.Getpid() || r.Port != 7999 || r.Lending || r.Ended != "" || r.Version != Version {
		t.Fatalf("%+v", r)
	}
	a.node.mu.Lock()
	a.node.lending = true
	a.node.mu.Unlock()
	a.noteRunning()
	if r := resumeAfterCrash(a.dataDir); r == nil || !r.Lending || r.Why != "crash" {
		t.Errorf("after a crash: %+v", r)
	}
	// Quitting keeps what it was lending, whatever stopping it does.
	a.noteEnded("asked")
	a.node.Disconnect("now")
	if r, _ := readRunFile(a.dataDir); r.Ended != "asked" || !r.Lending {
		t.Errorf("%+v", r)
	}
	if resumeAfterCrash(a.dataDir) != nil {
		t.Error("one that quit properly reads as a crash")
	}
}

func TestAnOldNoteCountsForNothing(t *testing.T) {
	dir := t.TempDir()
	b, _ := json.Marshal(resumeState{At: time.Now().Add(-resumeLife - time.Minute), Lending: true})
	_ = os.WriteFile(resumePath(dir), b, 0o600)
	if r := takeResume(dir); r != nil || fileExists(resumePath(dir)) {
		t.Errorf("%+v, still there: %v", r, fileExists(resumePath(dir)))
	}
}

// ---------- the line to the window program ----------

type lineRig struct {
	*shellLine
	in    *io.PipeWriter
	lines chan shellSays
}

func newLineRig(t *testing.T) *lineRig {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	r := &lineRig{in: inW, lines: make(chan shellSays, 20)}
	r.shellLine = newShellLine("mac", inR, outW)
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			if rest, ok := strings.CutPrefix(sc.Text(), "CHIMERA "); ok {
				var m shellSays
				if json.Unmarshal([]byte(rest), &m) == nil {
					r.lines <- m
				}
			}
		}
	}()
	t.Cleanup(func() { inW.Close(); outR.Close() })
	return r
}

func (r *lineRig) next(t *testing.T) shellSays {
	t.Helper()
	select {
	case m := <-r.lines:
		return m
	case <-time.After(3 * time.Second):
		t.Fatal("the window program heard nothing")
		return shellSays{}
	}
}

func TestTheLineToTheWindow(t *testing.T) {
	var none *shellLine
	if none.say(shellSays{Type: "show"}) || none.kindNow() != "" || none.hidden() {
		t.Error("a Chimera without a window program thinks it has one")
	}
	r := newLineRig(t)
	go r.say(shellSays{Type: "ready", Port: 7470})
	if m := r.next(t); m.Type != "ready" || m.Port != 7470 {
		t.Errorf("%+v", m)
	}
	fmt.Fprintln(r.in, "hidden")
	waitFor(t, "the window put away", r.hidden)
	fmt.Fprintln(r.in, "shown")
	waitFor(t, "the window back", func() bool { return !r.hidden() })
	fmt.Fprintln(r.in, "replace")
	if a := r.askReplace(runningCopy{Port: 1, pingView: pingView{Version: "1.2.0"}}, []string{"a reply"}); a != "replace" {
		t.Errorf("answered %q", a)
	}
	if m := r.next(t); m.Type != "busy" || !slices.Equal(m.Work, []string{"a reply"}) || m.Name != "Chimera 1.2.0" {
		t.Errorf("%+v", m)
	}

	// What the window asks of a running Chimera.
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.shell = r.shellLine
	if p := a.ping(); p.Shell != "mac" || p.App != "chimera" || p.Data != dataMark(a.dataDir) || p.Ending {
		t.Errorf("ping: %+v", p)
	}
	go a.followShell()
	go a.showWindow()
	if m := r.next(t); m.Type != "show" {
		t.Errorf("%+v", m)
	}
	// The folder dialog, on the window: the page waits for its answer.
	if _, ok := none.pickFolder(context.Background(), "x"); ok {
		t.Error("a folder picked with no window program")
	}
	picked := make(chan string, 1)
	pick := func(what string) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/"+what, strings.NewReader(`{"for":"docs"}`))
		req.Header.Set("X-Chimera", "1")
		a.handler().ServeHTTP(w, req)
		picked <- w.Body.String()
	}
	go pick("pick-folder")
	if runtime.GOOS == "darwin" {
		m := r.next(t)
		if m.Type != "pick" || m.ID == 0 || m.File || !strings.Contains(m.Text, "documents") {
			t.Errorf("%+v", m)
		}
		fmt.Fprintf(r.in, `picked {"id":%d,"path":"/Users/sam/Manuals for \"it\"/"}`+"\n", m.ID)
		if got := <-picked; !strings.Contains(got, `/Users/sam/Manuals for \"it\""`) {
			t.Errorf("picked: %s", got)
		}
		// And the same dialog for a file (a big model's: bigmodels_api.go).
		go pick("pick-file")
		if m = r.next(t); m.Type != "pick" || !m.File || !strings.Contains(m.Text, ".gguf") {
			t.Errorf("%+v", m)
		}
		fmt.Fprintf(r.in, `picked {"id":%d,"path":"/Users/sam/a model.gguf"}`+"\n", m.ID)
		if got := strings.TrimSpace(<-picked); got != `{"path":"/Users/sam/a model.gguf"}` {
			t.Errorf("picked: %s", got)
		}
	}
	fmt.Fprintln(r.in, "quit")
	select {
	case <-a.quit:
	case <-time.After(3 * time.Second):
		t.Fatal("asked to quit, it didn't")
	}
	if a.quitWhy != "asked" || !a.ping().Ending {
		t.Errorf("why: %q", a.quitWhy)
	}
}

// A window program that ends without a word leaves Chimera to finish what it's in the middle of, then to quit;
// it stays as long as a window here shows it.
func TestLeftAloneItFinishesAndQuits(t *testing.T) {
	g, f, l := aloneGrace, aloneFree, aloneLook
	aloneGrace, aloneFree, aloneLook = 200*time.Millisecond, 100*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { aloneGrace, aloneFree, aloneLook = g, f, l })
	r := newLineRig(t)
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.shell, a.holdsFolder = r.shellLine, true
	a.node.lending = true
	done := a.underWay("a model is being downloaded")
	go a.followShell()
	r.in.Close()
	waitFor(t, "noticing the window has gone", func() bool { return a.alone.Load() })
	if p := a.ping(); !p.Alone || p.Shell != "" {
		t.Errorf("ping: %+v", p)
	}
	waitFor(t, "no more work taken for the network", func() bool { l, _ := a.node.Lending(); return !l })
	if w := a.workNow(); !w.Lending || len(w.Items) != 1 || w.Items[0].What != "a model is being downloaded" {
		t.Errorf("work: %+v", w)
	}
	quit := func() bool {
		select {
		case <-a.quit:
			return true
		default:
			return false
		}
	}
	time.Sleep(300 * time.Millisecond)
	if quit() {
		t.Fatal("it quit in the middle of a download")
	}
	a.windows.Add(1) // someone looks at it in a browser
	done()
	time.Sleep(300 * time.Millisecond)
	if quit() {
		t.Fatal("it quit with a window open")
	}
	a.windows.Add(-1)
	waitFor(t, "quitting", quit)
	if a.quitWhy != "alone" {
		t.Errorf("why: %q", a.quitWhy)
	}
}

// ---------- what's under way, and quitting ----------

// slowOllama writes a reply a word at a time, for ever.
func slowOllama(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"0.40.21"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":900000000,"digest":"q","details":{"parameter_size":"1.8B"}}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion"],"model_info":{"general.architecture":"x","x.context_length":40960}}`)
		case "/api/ps":
			io.WriteString(w, `{"models":[]}`)
		case "/api/chat":
			for i := 0; ; i++ {
				if _, err := fmt.Fprintf(w, `{"message":{"role":"assistant","content":"word%d "},"done":false}`+"\n", i); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					return
				case <-time.After(20 * time.Millisecond):
				}
			}
		default:
			io.WriteString(w, `{}`)
		}
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	return srv
}

func TestQuittingKeepsAReplyBeingWritten(t *testing.T) {
	srv := slowOllama(t)
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", Chip: "Apple M3 Ultra", RAMGB: 96}
	a.sysMu.Unlock()
	a.ollama.check()
	gen, err := a.gens.Start(chatReq{Message: "write on and on", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "some words", func() bool { c, _, _ := gen.Snapshot(); return strings.Contains(c, "word5 ") })
	work := a.workNow()
	if len(work.Items) != 1 || work.Items[0].What != "a reply is being written in “write on and on”" || work.Items[0].Others {
		t.Errorf("under way: %+v", work.Items)
	}
	t0 := time.Now()
	a.Shutdown()
	if took := time.Since(t0); took > 6*time.Second {
		t.Errorf("quitting took %s", took)
	}
	s, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	m := s.Messages[len(s.Messages)-1]
	if m.Status != "cancelled" || !strings.HasPrefix(m.Content, "word0 word1 ") || !strings.Contains(m.Content, "word5 ") {
		t.Errorf("kept as %q: %q", m.Status, m.Content)
	}
	if left := a.inTheWay(); len(left) != 0 {
		t.Errorf("still under way: %+v", left)
	}
}

func TestWhatsUnderWayIsAllCounted(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	if w := a.inTheWay(); w == nil || len(w) != 0 {
		t.Fatalf("a new Chimera is in the middle of %+v", w)
	}
	// each part's own way of saying it's at work
	a.charactersTurn <- struct{}{}
	a.node.running["s1"] = &runningStep{ID: "s1", Model: "m", RequesterDevice: "FX2"}
	a.node.running["s2"] = &runningStep{ID: "s2", Model: "m", RequesterDevice: a.config().DeviceName}
	a.drives.job = &DriveJob{ID: 1, State: "running", Title: "Making a stripe", started: time.Now()}
	a.docs.job = &DocJob{Name: "Manuals", Started: time.Now()}
	a.assetTools.run = "zimage"
	run := &taskRun{id: "t1", sessionID: "none", rec: TaskRecord{Phase: "working"}}
	a.tasks.runs["t1"] = run
	ej := &engineJobs{app: a, reg: a.gens, chat: "c1", jobs: []*remoteJob{{Name: "one", state: "running"}, {Name: "two", state: "done"}}}
	a.gens.chatJobs["c1"] = ej
	h := NewHub(filepath.Join(t.TempDir(), "hub.json"), 0)
	h.steps["x"] = &hubStep{ID: "x", Status: "running"}
	h.steps["lib"] = &hubStep{ID: "lib", Status: "queued", Internal: true}
	h.steps["over"] = &hubStep{ID: "over", Status: "done"}
	a.hub = h
	done := a.underWay("llama is being downloaded")
	got := strings.Join(a.workNow().words(), "; ")
	for _, want := range []string{"a long task is running", "1 job on other computers is still going", "models and pictures are being made", "it's working for FX2", "it's working for " + a.config().DeviceName,
		"the network it hosts is working on 1 step", "a drive job is running: Making a stripe", "Z-Image Turbo pictures is being installed", "documents are being indexed: Manuals", "llama is being downloaded"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q isn't in: %s", want, got)
		}
	}
	for _, it := range a.inTheWay() {
		if it.Never != strings.HasPrefix(it.What, "a drive job") || it.Others != (it.What == "it's working for FX2" || strings.HasPrefix(it.What, "the network it hosts")) {
			t.Errorf("%+v", it)
		}
	}
	// and each is gone from the list once it's over
	done()
	<-a.charactersTurn
	a.node.running = map[string]*runningStep{}
	a.drives.job.State, a.docs.job.Ended, a.assetTools.run = "done", time.Now(), ""
	run.finished = true
	if got := a.workNow().words(); !slices.Contains(got, "a long task is running") {
		t.Error("a task that isn't in its chat yet isn't in the way")
	}
	run.kept, ej.jobs[0].state, h.steps["x"].Status = true, "done", "done"
	if left := a.inTheWay(); len(left) != 0 {
		t.Errorf("still in the way: %+v", left)
	}
}
