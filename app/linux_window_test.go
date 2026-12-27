package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// windowRig stands in for a Linux desktop: a "python" that is a shell script, and a browser that only
// notes what it was asked to show. (Nothing here may open anything on the screen of whoever runs it.)
type windowRig struct {
	dir    string // Chimera's data folder
	runs   string // what the stand-in was started with, a line a time
	pids   string // and as which process
	opened []string
}

func newWindowRig(t *testing.T, program string) *windowRig {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	notes := t.TempDir()
	r := &windowRig{dir: filepath.Join(t.TempDir(), "Chimera"), runs: filepath.Join(notes, "runs"), pids: filepath.Join(notes, "pids")}
	t.Cleanup(func() {
		b, _ := os.ReadFile(r.pids)
		for _, pid := range strings.Fields(string(b)) {
			if n, _ := strconv.Atoi(pid); n > 1 {
				_ = killProgram(n)
			}
		}
	})
	was := []any{onLinux, linuxPython, openInWeb, windowSlow, windowReply, windowAgain, windowFine}
	t.Cleanup(func() {
		onLinux, linuxPython, openInWeb = was[0].(bool), was[1].(string), was[2].(func(string, bool))
		windowSlow, windowReply, windowAgain, windowFine = was[3].(time.Duration), was[4].(time.Duration), was[5].(time.Duration), was[6].(time.Duration)
	})
	onLinux = true
	openInWeb = func(u string, own bool) { r.opened = append(r.opened, fmt.Sprint(u, " ", own)) }
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	t.Setenv("DISPLAY", "")
	r.python(t, program)
	return r
}

// python puts a stand-in in Python's place: a shell script that notes what it was started with first.
func (r *windowRig) python(t *testing.T, program string) {
	t.Helper()
	linuxPython = filepath.Join(t.TempDir(), "python3")
	if program == "" {
		return // none on this computer
	}
	script := "#!/bin/sh\necho $$ >> '" + r.pids + "'\nprintf '%s\\n' \"$*\" >> '" + r.runs + "'\nN=$(wc -l < '" + r.runs + "')\n" + program + "\n"
	if err := os.WriteFile(linuxPython, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (r *windowRig) started() []string {
	b, _ := os.ReadFile(r.runs)
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")[:bytes.Count(b, []byte("\n"))]
}

const (
	saysStarting = `echo '{"type":"starting","careful":0}'`
	saysUp       = `echo '{"type":"up"}'`
)

func TestLinuxOpensChimeraInAWindowOfItsOwn(t *testing.T) {
	r := newWindowRig(t, saysStarting+"\n"+saysUp+"\nexec sleep 60")
	began := time.Now()
	openChimera(r.dir, 7470, true)
	if len(r.opened) > 0 || time.Since(began) > 40*time.Second {
		t.Fatalf("the window was up, and after %s the browser was asked to show %v", time.Since(began), r.opened)
	}
	script := filepath.Join(r.dir, "window", "chimera-window.py")
	if want := []string{"-I " + script + " --port 7470 --data " + r.dir + " --version " + Version}; !slices.Equal(r.started(), want) {
		t.Errorf("started with %q, want %q", r.started(), want)
	}
	if b, err := os.ReadFile(script); err != nil || !bytes.Equal(b, linuxWindowScript) {
		t.Errorf("the window program isn't in the data folder as it's embedded: %v", err)
	}
	if fi, err := os.Stat(filepath.Dir(script)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the window's folder can be read by others: %v %v", fi.Mode(), err)
	}
}

func TestTheBrowserOpensWhereTheWindowCant(t *testing.T) {
	const web = "http://127.0.0.1:7470/ true"
	dies := saysStarting + "\nkill -9 $$"
	for _, c := range []struct {
		name, program string
		careful       []string // how careful each start was
		web           bool
	}{
		{"another window came forward", saysStarting + "\n" + `echo '{"type":"other"}'`, []string{""}, false},
		{"packages are missing", `echo '{"type":"cannot","why":"missing gir1.2-webkit-6.0","needs":["gir1.2-webkit-6.0"]}'; exit 3`, []string{""}, true},
		{"no Python", "", nil, true},
		{"a fault in the program", "exit 1", []string{""}, true},
		{"the graphics driver ends it each time", dies, []string{"", "1", "2"}, true},
		{"it's fine without the driver's sharing", `[ $N = 2 ] || { ` + saysStarting + `; kill -9 $$; }; echo '{"type":"starting","careful":1}'; ` + saysUp, []string{"", "1"}, false},
		{"it had to be careful the last time already", `echo '{"type":"starting","careful":1}'; kill -9 $$`, []string{"", "2"}, true},
		{"closed again at once", saysStarting + "; exit 0", []string{""}, false},
		{"other words on the way", "echo hello; echo '{}'; echo '[1]'; " + saysUp, []string{""}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newWindowRig(t, c.program)
			openChimera(r.dir, 7470, true)
			if got := slices.Equal(r.opened, []string{web}); got != c.web || !c.web && len(r.opened) > 0 {
				t.Errorf("the browser was asked to show %v, want it: %v", r.opened, c.web)
			}
			var careful []string
			for _, s := range r.started() {
				_, n, _ := strings.Cut(s, " --careful ")
				careful = append(careful, n)
			}
			if !slices.Equal(careful, c.careful) {
				t.Errorf("starts with careful %q, want %q", careful, c.careful)
			}
		})
	}

	t.Run("nobody is at a display", func(t *testing.T) {
		r := newWindowRig(t, saysUp)
		t.Setenv("WAYLAND_DISPLAY", "")
		openChimera(r.dir, 7470, true)
		if len(r.started()) > 0 || !slices.Equal(r.opened, []string{web}) {
			t.Errorf("started %v, opened %v", r.started(), r.opened)
		}
		t.Setenv("DISPLAY", ":0")
		if openChimera(r.dir, 7470, true); len(r.started()) != 1 {
			t.Error("an X display is one, too")
		}
	})
	t.Run("its person wants the browser", func(t *testing.T) {
		r := newWindowRig(t, saysUp)
		openChimera(r.dir, 7471, false)
		if len(r.started()) > 0 || !slices.Equal(r.opened, []string{"http://127.0.0.1:7471/ false"}) {
			t.Errorf("started %v, opened %v", r.started(), r.opened)
		}
	})
	t.Run("on Windows and Macs nothing changes", func(t *testing.T) {
		r := newWindowRig(t, saysUp)
		onLinux = false
		openChimera(r.dir, 7470, true)
		if len(r.started()) > 0 || !slices.Equal(r.opened, []string{web}) {
			t.Errorf("started %v, opened %v", r.started(), r.opened)
		}
	})
	t.Run("the data folder can't be written", func(t *testing.T) {
		r := newWindowRig(t, saysUp)
		if err := os.WriteFile(r.dir, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		openChimera(r.dir, 7470, true)
		if len(r.started()) > 0 || !slices.Equal(r.opened, []string{web}) {
			t.Errorf("started %v, opened %v", r.started(), r.opened)
		}
	})
}

func TestASlowWindowIsLeftToIt(t *testing.T) {
	r := newWindowRig(t, saysStarting+"\nexec sleep 60")
	windowSlow = 300 * time.Millisecond
	began := time.Now()
	openChimera(r.dir, 7470, true)
	if len(r.opened) > 0 || time.Since(began) > 40*time.Second {
		t.Errorf("after %s: %v", time.Since(began), r.opened)
	}
	// One that's there and says nothing more is left alone as well: a second one in the browser would only confuse.
	r = newWindowRig(t, saysStarting+"\nexec sleep 60 >/dev/null")
	windowSlow = 40 * time.Second
	if openChimera(r.dir, 7470, true); len(r.opened) > 0 || len(r.started()) != 1 || time.Since(began) > 40*time.Second {
		t.Errorf("%v, started %v", r.opened, r.started())
	}
}

func TestTheWindowProgramIsKeptUpToDate(t *testing.T) {
	dir := t.TempDir()
	path, err := writeWindowScript(dir)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := writeWindowScript(dir); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); !fi.ModTime().Equal(old) {
		t.Error("the same program was written again")
	}
	if err := os.WriteFile(path, []byte("print('an older one')"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := writeWindowScript(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, linuxWindowScript) {
		t.Error("an older program stayed")
	}
}

// ---------- the line ----------

// lineTo is a window's end of the line.
type lineTo struct {
	body io.ReadCloser
	r    *bufio.Reader
	stop context.CancelFunc
}

func listenAsWindow(t *testing.T, base string, header bool) (*lineTo, int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/api/window/line", nil)
	if header {
		req.Header.Set("X-Chimera", "1")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return &lineTo{resp.Body, bufio.NewReader(resp.Body), cancel}, resp.StatusCode
}

func (l *lineTo) next(t *testing.T) ownWindowSays {
	t.Helper()
	line, err := l.r.ReadString('\n')
	if err != nil {
		return ownWindowSays{Type: "(" + err.Error() + ")"}
	}
	var m ownWindowSays
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	return m
}

func postAsWindow(t *testing.T, base, path, body string) string {
	t.Helper()
	req, _ := http.NewRequest("POST", base+path, strings.NewReader(body))
	req.Header.Set("X-Chimera", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return strings.TrimSpace(string(b))
}

func waitUntil(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited too long for ", what)
		}
	}
}

func TestTheWindowOnLinuxListens(t *testing.T) {
	newWindowRig(t, "")
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	if got := postAsWindow(t, srv.URL, "/api/show", `{"token":"x"}`); got != `{"shown":false}` {
		t.Errorf("with no window: %s", got)
	}
	// A page of another site can open the address, but can't send the header.
	if _, code := listenAsWindow(t, srv.URL, false); code != 403 || a.own.open() {
		t.Errorf("a line without the header: %d, and it counts as a window: %v", code, a.own.open())
	}
	l, code := listenAsWindow(t, srv.URL, true)
	if m := l.next(t); code != 200 || m.Type != "hello" || m.PID != os.Getpid() || m.Version != Version {
		t.Fatalf("%d, %+v", code, m)
	}
	waitUntil(t, "the window to count", a.own.open)

	// Opening Chimera again: the window comes forward with that click's token, and says so.
	shown := make(chan string, 1)
	show := func(body string) { shown <- postAsWindow(t, srv.URL, "/api/show", body) }
	go show(`{"token":"gnome-shell/Chimera/1234-5-alex_TIME678"}`)
	m := l.next(t)
	if m.Type != "show" || m.Token != "gnome-shell/Chimera/1234-5-alex_TIME678" || m.ID == 0 {
		t.Fatalf("%+v", m)
	}
	select {
	case s := <-shown:
		t.Fatalf("said %s before the window had come", s)
	case <-time.After(100 * time.Millisecond):
	}
	postAsWindow(t, srv.URL, "/api/window/answer", fmt.Sprintf(`{"id":%d}`, m.ID))
	if s := <-shown; s != `{"shown":true}` {
		t.Error(s)
	}
	for _, body := range []string{`{"token":"two words"}`, `{"token":"a\nb"}`, `{"token":"` + strings.Repeat("x", 1100) + `"}`, ``, `{`} {
		go show(body)
		if m = l.next(t); m.Type != "show" || m.Token != "" {
			t.Errorf("%.40q: %+v", body, m)
		}
		postAsWindow(t, srv.URL, "/api/window/answer", fmt.Sprintf(`{"id":%d}`, m.ID))
		<-shown
	}

	// A window that hangs doesn't come: whoever was clicked opens the browser then.
	windowReply = 200 * time.Millisecond
	go show(`{}`)
	l.next(t)
	if s := <-shown; s != `{"shown":false}` {
		t.Error("a window that never answered: ", s)
	}
	windowReply = 20 * time.Second

	// The page's folder button gets the desktop's own dialog.
	picked := make(chan string, 1)
	go func() { picked <- postAsWindow(t, srv.URL, "/api/pick-folder", `{"for":"docs"}`) }()
	if m = l.next(t); m.Type != "pick" || !strings.Contains(m.Text, "documents") {
		t.Fatalf("%+v", m)
	}
	postAsWindow(t, srv.URL, "/api/window/answer", fmt.Sprintf(`{"id":%d,"path":"/home/alex/Manuals/"}`, m.ID+100)) // somebody else's answer
	postAsWindow(t, srv.URL, "/api/window/answer", fmt.Sprintf(`{"id":%d,"path":"/home/alex/Manuals/"}`, m.ID))
	postAsWindow(t, srv.URL, "/api/window/answer", fmt.Sprintf(`{"id":%d,"path":"/twice"}`, m.ID))
	if s := <-picked; s != `{"path":"/home/alex/Manuals"}` {
		t.Error(s)
	}
	// And the same dialog for a model's file.
	go func() { picked <- postAsWindow(t, srv.URL, "/api/pick-file", `{}`) }()
	if m = l.next(t); m.Type != "pick" || !m.File || !strings.Contains(m.Text, ".gguf") {
		t.Fatalf("%+v", m)
	}
	postAsWindow(t, srv.URL, "/api/window/answer", fmt.Sprintf(`{"id":%d,"path":"/home/alex/a model.gguf"}`, m.ID))
	if s := <-picked; s != `{"path":"/home/alex/a model.gguf"}` {
		t.Error(s)
	}
	// So does Show the data folder: a service has no desktop to open it on.
	go func() { picked <- postAsWindow(t, srv.URL, "/api/open-folder", `{}`) }()
	if m = l.next(t); m.Type != "open" || m.Path != a.dataDir {
		t.Fatalf("%+v", m)
	}
	postAsWindow(t, srv.URL, "/api/window/answer", fmt.Sprintf(`{"id":%d}`, m.ID))
	if s := <-picked; s != `{"ok":true}` {
		t.Error(s)
	}

	// The window goes while it's being asked.
	go func() {
		_, ok := a.own.ask(context.Background(), ownWindowSays{Type: "pick"})
		picked <- fmt.Sprint(ok)
	}()
	l.next(t)
	l.stop()
	if s := <-picked; s != "false" {
		t.Error("a window that had gone answered")
	}
	waitUntil(t, "the window to be forgotten", func() bool { return !a.own.open() })

	// Quitting says why, and lets the line end.
	l, _ = listenAsWindow(t, srv.URL, true)
	l.next(t)
	a.QuitFor("update")
	if m = l.next(t); m.Type != "quitting" || m.Why != "update" {
		t.Errorf("%+v", m)
	}
	if m = l.next(t); m.Type != "(EOF)" {
		t.Errorf("the line goes on: %+v", m)
	}
}

func TestTheLineSaysItsStillThere(t *testing.T) {
	newWindowRig(t, "")
	was := windowStill
	windowStill = 30 * time.Millisecond
	t.Cleanup(func() { windowStill = was })
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	l, _ := listenAsWindow(t, srv.URL, true)
	l.next(t)
	for range 3 {
		if m := l.next(t); m.Type != "still" {
			t.Fatalf("%+v", m)
		}
	}
	l.stop()
	waitUntil(t, "the window to be forgotten", func() bool { return !a.own.open() })
}

func TestSettingsHearsWhatTheWindowNeeds(t *testing.T) {
	r := newWindowRig(t, `echo '{"ok": false, "needs": ["gir1.2-webkit-6.0"]}'`)
	a := NewApp(r.dir, 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	ask := func() string {
		resp, err := http.Get(srv.URL + "/api/window")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return strings.TrimSpace(string(b))
	}
	for range 3 {
		if got := ask(); got != `{"os":"linux","own":false,"needs":["gir1.2-webkit-6.0"],"open":false}` {
			t.Fatal(got)
		}
	}
	if n := r.started(); len(n) != 1 || !strings.HasSuffix(n[0], "chimera-window.py --check") {
		t.Errorf("looked %d times: %q", len(n), n)
	}
	// The person installs it, and looks again.
	windowAgain = 0
	r.python(t, `echo '{"ok": true, "webkit": "6.0"}'`)
	for range 3 {
		if got := ask(); got != `{"os":"linux","own":true,"open":false}` {
			t.Fatal(got)
		}
	}
	if n := r.started(); len(n) != 2 {
		t.Errorf("looked %d times", len(n))
	}
	windowFine = 0
	for program, want := range map[string]string{"": `"needs":["python3-gi","gir1.2-webkit-6.0"]`, "exit 1": `"own":false,"open"`, "echo nonsense": `"own":false,"open"`} {
		r.python(t, program)
		if got := ask(); !strings.Contains(got, want) {
			t.Errorf("%q: %s, want %s in it", program, got, want)
		}
	}
	onLinux = false
	if got := ask(); got != fmt.Sprintf(`{"os":%q,"own":false,"open":false}`, runtime.GOOS) {
		t.Error(got)
	}
}

// TestSettingsSaysWhatTheWindowNeeds runs the page's part with Node (testdata/web_window_test.js).
func TestSettingsSaysWhatTheWindowNeeds(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	if out, err := exec.Command(node, "testdata/web_window_test.js").CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// ---------- the window program itself, with stand-ins for GTK and WebKitGTK ----------

func python3Here(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no Python here")
	}
	return p
}

// TestTheLinuxWindowsOwnTests runs the window program's tests, which are in Python as it is.
func TestTheLinuxWindowsOwnTests(t *testing.T) {
	cmd := exec.Command(python3Here(t), filepath.Join("..", "tests", "window", "linux", "window_test.py"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if !regexp.MustCompile(`(?m)^(\d+) of (\d+) passed$`).Match(out) {
		t.Errorf("it didn't say how it went:\n%s", out)
	}
}

// TestChimeraAndItsLinuxWindow has the real window program (on the stand-ins of its own tests) and the real
// routes talk to each other.
func TestChimeraAndItsLinuxWindow(t *testing.T) {
	r := newWindowRig(t, "")
	standin, _ := filepath.Abs(filepath.Join("..", "tests", "window", "linux", "standin"))
	folder := t.TempDir()
	// (Without -I, which would keep it from finding the stand-ins.)
	r.python(t, "shift\nPYTHONPATH='"+standin+"' PYTHONDONTWRITEBYTECODE=1 STANDIN_SPEED=0.05 STANDIN_FOLDER='"+folder+"' exec '"+python3Here(t)+"' \"$@\"")
	windowReply = 20 * time.Second
	a := NewApp(r.dir, 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	_, p, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	port, _ := strconv.Atoi(p)
	logged := func() string {
		b, _ := os.ReadFile(filepath.Join(r.dir, "window.log"))
		return string(b)
	}
	alive := func() bool {
		m := regexp.MustCompile(`started \(pid (\d+)`).FindStringSubmatch(logged())
		if m == nil {
			return false
		}
		pid, _ := strconv.Atoi(m[1])
		return programRuns(pid)
	}
	t.Cleanup(func() {
		if m := regexp.MustCompile(`started \(pid (\d+)`).FindStringSubmatch(logged()); m != nil && alive() {
			pid, _ := strconv.Atoi(m[1])
			_ = killProgram(pid)
		}
	})

	openChimera(r.dir, port, true)
	if len(r.opened) > 0 {
		t.Fatalf("the browser opened (%v)\n%s", r.opened, logged())
	}
	waitUntil(t, "the window's line", a.own.open)
	if got := postAsWindow(t, srv.URL, "/api/show", `{"token":"a-token"}`); got != `{"shown":true}` {
		t.Errorf("opening it again: %s", got)
	}
	// A second one started all the same finds the first.
	openChimera(r.dir, port, true)
	if len(r.opened) > 0 || len(r.started()) != 2 || strings.Count(logged(), "window started") != 1 {
		t.Errorf("two windows on one folder: %v, starts %d\n%s", r.opened, len(r.started()), logged())
	}
	if got := postAsWindow(t, srv.URL, "/api/pick-folder", `{}`); got != `{"path":"`+folder+`"}` {
		t.Errorf("picked %s, want %s", got, folder)
	}
	if !alive() {
		t.Fatal("the window has gone\n" + logged())
	}
	a.QuitFor("asked")
	waitUntil(t, "the window to close with Chimera", func() bool { return !alive() })
	if !strings.Contains(logged(), "Chimera was quit") {
		t.Error(logged())
	}
}

// In the window on Linux what breathes for as long as a step runs does so in steps: evenly, it had the whole desktop drawn again
// at the screen's full rate.
func TestTheLinuxWindowBreathesInSteps(t *testing.T) {
	css, err := os.ReadFile("web/app.css")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile("web/window.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), `classList.add("on-linux")`) {
		t.Error("the page doesn't say that it's in that window")
	}
	for _, line := range strings.Split(string(css), "\n") {
		if !strings.Contains(line, "infinite") || !strings.Contains(line, "ease") || strings.Contains(line, ".mark2d") { // (.mark2d is the logo beside a reply that's being thought about)
			continue
		}
		if !strings.Contains(line, ".mark-switch") {
			t.Errorf("this moves evenly in the Linux window: %s", line)
		}
	}
	if !strings.Contains(string(css), ".on-linux .mark-switch .ring::before, .on-linux .mark-switch .ring::after { animation-timing-function: steps(") {
		t.Error("the ring breathes evenly there")
	}
}
