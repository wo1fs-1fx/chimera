package main

// Chimera's own window on Linux: a small GTK program in Python (window/linux/chimera-window.py, embedded
// here) that shows the interface. On a Mac the window program is what's opened, and it starts this one
// (shell.go). Here it's the other way round: Chimera runs by itself, often as a service with no display,
// and whoever is clicked opens the window. It finds the running Chimera on its port and keeps a line
// open to it (GET /api/window/line). Through that line a second click brings the window forward, the
// page gets the desktop's own folder dialog, and the window hears that Chimera quits.
//
// It needs GTK and WebKitGTK from the system's own packages; Ubuntu 26.04's desktop has them. Without
// them, without a display, or when the window can't start, the interface opens in the browser, as before.
//
// What the desktop knows of Chimera (its entry among the apps, its icon) is in linux_desktop.go.

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed window/linux/chimera-window.py
var linuxWindowScript []byte

// Tests stand in for these.
var (
	onLinux     = runtime.GOOS == "linux"
	linuxPython = "/usr/bin/python3"      // the system's own: the packages are made for it
	openInWeb   = openURL                 // the browser window of before
	windowSlow  = 45 * time.Second        // a window that hasn't said how it's going by then is left to it
	windowStill = 15 * time.Second        // how often the line says it's still there
	windowReply = 2500 * time.Millisecond // how long the window may take to do what it's asked
	windowAgain = 5 * time.Second         // how soon what's missing is looked at again
	windowFine  = 10 * time.Minute        // and that nothing is
)

// ---------- opening it ----------

// openChimera shows the interface of the Chimera on a port of this computer: on Linux in a window of its
// own, if this computer can and its person wants one (own is Settings' "Open in its own window"), else in
// the browser.
func openChimera(dir string, port int, own bool) {
	if own && onLinux && hasDisplay() && openLinuxWindow(dir, port) {
		return
	}
	openInWeb(fmt.Sprintf("http://127.0.0.1:%d/", port), own)
}

// hasDisplay says whether someone may be looking at this program's desktop. A service has none.
func hasDisplay() bool {
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != ""
}

// clickToken is the desktop's word that this start is someone's click: the window that's open already may
// come forward with it.
func clickToken() string {
	return firstOf(os.Getenv("XDG_ACTIVATION_TOKEN"), os.Getenv("DESKTOP_STARTUP_ID"))
}

// windowWord is what the window program says to whoever starts it.
type windowWord struct {
	// Type: "starting" (it has all it needs), "up" (its page has been on the screen for a moment), "other"
	// (another window came forward instead), "cannot" (Why, and the packages it Needs).
	Type    string   `json:"type"`
	Careful int      `json:"careful"` // how much of the graphics driver it goes without: 0, 1 or 2
	Why     string   `json:"why"`
	Needs   []string `json:"needs"`
}

const windowMostCareful = 2

// openLinuxWindow starts the window program and returns once it's known how that went: false when there's
// no window, and none coming. One that ends as soon as it draws (a graphics driver that can't do what
// WebKitGTK asks of it) is started again, more careful each time.
func openLinuxWindow(dir string, port int) bool {
	script, err := writeWindowScript(dir)
	if err != nil {
		log.Printf("Chimera's own window: %v; opening the browser instead", err)
		return false
	}
	args := []string{"-I", script, "--port", strconv.Itoa(port), "--data", dir, "--version", Version}
	slow := time.After(windowSlow)
	for careful := 0; careful <= windowMostCareful; careful++ {
		now := args
		if careful > 0 {
			now = append(slices.Clone(args), "--careful", strconv.Itoa(careful))
		}
		line := staying(linuxPython, now...)
		cmd := exec.Command(line[0], line[1:]...)
		cmd.Dir = homeDir()
		detach(cmd)
		words, ended, err := startAndHear(cmd)
		if err != nil {
			log.Printf("Chimera's own window: %v; opening the browser instead", err)
			return false
		}
		started := false
	hear:
		for {
			select {
			case w, more := <-words:
				switch {
				case !more:
					break hear
				case w.Type == "starting":
					started, careful = true, max(careful, w.Careful) // it remembers how careful it had to be
				case w.Type == "up" || w.Type == "other":
					return true
				case w.Type == "cannot":
					log.Printf("Chimera's own window can't open here (%s); opening the browser instead", w.Why)
					return false
				}
			case <-slow:
				return true
			}
		}
		// It says nothing more: it has ended, or it's there and nobody can hear it.
		select {
		case err = <-ended:
		case <-time.After(2 * time.Second):
			return true
		}
		if err == nil {
			return true // closed again already, or told to end
		}
		log.Printf("Chimera's own window ended as it started (%v)", err)
		if !started {
			break // not a matter of graphics
		}
	}
	return false
}

// startAndHear starts a program and gives what it says, a line of JSON at a time, and how it ended.
func startAndHear(cmd *exec.Cmd) (<-chan windowWord, <-chan error, error) {
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	words, ended := make(chan windowWord, 8), make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			var w windowWord
			if json.Unmarshal(sc.Bytes(), &w) == nil && w.Type != "" {
				select {
				case words <- w:
				default: // nobody listens any more
				}
			}
		}
		close(words)
		ended <- cmd.Wait()
	}()
	return words, ended, nil
}

// writeWindowScript puts the window program into the data folder, when it isn't there as it is now.
func writeWindowScript(dir string) (string, error) {
	folder := filepath.Join(dir, "window")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(folder, "chimera-window.py")
	if b, err := os.ReadFile(path); err == nil && bytes.Equal(b, linuxWindowScript) {
		return path, nil
	}
	return path, writeFileAtomic(path, linuxWindowScript)
}

// ---------- the line to it ----------

// ownWindow is what the running Chimera knows of its window on Linux.
type ownWindow struct {
	mu    sync.Mutex
	lines []*windowLine
	asked map[int]chan string // what the window was asked, by number, until it answers
	next  int

	canMu sync.Mutex // one look at what's installed at a time
	seen  time.Time
	can   bool
	needs []string
}

// windowLine is one window's line. (There's one window per data folder; a second line is a window that
// came just as another went.)
type windowLine struct {
	say  chan ownWindowSays
	gone chan struct{}
}

// ownWindowSays is a line to the window: "hello", "show" (come forward, with the click's Token), "pick" (a
// folder, with the desktop's dialog: Text is what it's for), "open" (Path, on the window's desktop),
// "still" (the line is there), or "quitting" (Why). The ones with an ID are answered.
type ownWindowSays struct {
	Type    string `json:"type"`
	ID      int    `json:"id,omitempty"`
	PID     int    `json:"pid,omitempty"`
	Version string `json:"version,omitempty"`
	Built   string `json:"built,omitempty"`
	Token   string `json:"token,omitempty"`
	Text    string `json:"text,omitempty"`
	File    bool   `json:"file,omitempty"` // "pick": a file, not a folder
	Path    string `json:"path,omitempty"`
	Why     string `json:"why,omitempty"`
}

// open says whether a window listens.
func (o *ownWindow) open() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.lines) > 0
}

func (o *ownWindow) join() *windowLine {
	l := &windowLine{say: make(chan ownWindowSays, 8), gone: make(chan struct{})}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.lines = append(o.lines, l)
	return l
}

func (o *ownWindow) part(l *windowLine) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.lines = slices.DeleteFunc(o.lines, func(x *windowLine) bool { return x == l })
	close(l.gone)
}

// ask has the window do something and waits until it has: its answer, and false when there's no window or it
// doesn't answer.
func (o *ownWindow) ask(ctx context.Context, m ownWindowSays) (string, bool) {
	o.mu.Lock()
	if len(o.lines) == 0 {
		o.mu.Unlock()
		return "", false
	}
	l := o.lines[len(o.lines)-1]
	o.next++
	m.ID = o.next
	answer := make(chan string, 1)
	if o.asked == nil {
		o.asked = map[int]chan string{}
	}
	o.asked[m.ID] = answer
	o.mu.Unlock()
	defer func() {
		o.mu.Lock()
		delete(o.asked, m.ID)
		o.mu.Unlock()
	}()
	select {
	case l.say <- m:
	case <-l.gone:
		return "", false
	case <-ctx.Done():
		return "", false
	}
	select {
	case a := <-answer:
		return a, true
	case <-l.gone:
	case <-ctx.Done():
	}
	return "", false
}

// answered is the window's answer to something it was asked.
func (o *ownWindow) answered(id int, answer string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if ch := o.asked[id]; ch != nil {
		ch <- answer
		delete(o.asked, id)
	}
}

// show brings the window forward: false when there's none, or it doesn't come.
func (o *ownWindow) show(ctx context.Context, token string) bool {
	ctx, cancel := context.WithTimeout(ctx, windowReply)
	defer cancel()
	_, ok := o.ask(ctx, ownWindowSays{Type: "show", Token: token})
	return ok
}

// pickInWindow shows the system's own folder dialog on Chimera's own window: "" when it's cancelled, ok false
// when there's no such window.
func (a *App) pickInWindow(ctx context.Context, what string) (path string, ok bool) {
	if path, ok = a.shell.pickFolder(ctx, what); ok {
		return path, true
	}
	return a.own.ask(ctx, ownWindowSays{Type: "pick", Text: what})
}

// pickFileInWindow is pickInWindow for a file.
func (a *App) pickFileInWindow(ctx context.Context, what string) (path string, ok bool) {
	if path, ok = a.shell.pick(ctx, what, true); ok {
		return path, true
	}
	return a.own.ask(ctx, ownWindowSays{Type: "pick", Text: what, File: true})
}

// openFolder opens a folder (or a page in one) in the desktop's own programs: through Chimera's own window when
// one is open on Linux, since a Chimera that runs as a service has no desktop to open it on.
func (a *App) openFolder(path string) {
	ctx, cancel := context.WithTimeout(context.Background(), windowReply)
	defer cancel()
	if abs, err := filepath.Abs(path); err == nil {
		if _, ok := a.own.ask(ctx, ownWindowSays{Type: "open", Path: abs}); ok {
			return
		}
	}
	openFolder(path)
}

// ---------- whether it can run ----------

// check says whether the window can run on this computer, and which packages are missing when it can't.
func (o *ownWindow) check(ctx context.Context, dir string) (bool, []string) {
	o.canMu.Lock()
	defer o.canMu.Unlock()
	if since := time.Since(o.seen); !o.seen.IsZero() && (o.can && since < windowFine || since < windowAgain) {
		return o.can, o.needs
	}
	can, needs, err := lookForWindowParts(ctx, dir)
	if err != nil {
		log.Printf("Chimera's own window: %v", err)
	}
	o.seen, o.can, o.needs = time.Now(), can, needs
	return can, needs
}

func lookForWindowParts(ctx context.Context, dir string) (bool, []string, error) {
	if !fileExists(linuxPython) {
		return false, []string{"python3-gi", "gir1.2-webkit-6.0"}, nil
	}
	script, err := writeWindowScript(dir)
	if err != nil {
		return false, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, linuxPython, "-I", script, "--check")
	cmd.Dir = homeDir()
	out, err := cmd.Output()
	if err != nil {
		return false, nil, fmt.Errorf("looking for what it needs: %w", err)
	}
	var said struct {
		OK    bool     `json:"ok"`
		Needs []string `json:"needs"`
	}
	if err := json.Unmarshal(out, &said); err != nil {
		return false, nil, fmt.Errorf("looking for what it needs: %w", err)
	}
	return said.OK, said.Needs, nil
}

// ---------- the routes ----------

func (a *App) windowRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/window/line", a.handleWindowLine)
	mux.HandleFunc("POST /api/window/answer", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID   int    `json:"id"`
			Path string `json:"path"`
		}
		if err := readJSON(r, &in, 1<<16); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		a.own.answered(in.ID, in.Path)
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	// What Settings says of it, in a browser on this computer (web/window.js).
	mux.HandleFunc("GET /api/window", func(w http.ResponseWriter, r *http.Request) {
		v := struct {
			OS    string   `json:"os"`
			Own   bool     `json:"own"`             // Chimera's own window can run here
			Needs []string `json:"needs,omitempty"` // or could, with these packages
			Open  bool     `json:"open"`            // it's there
		}{OS: runtime.GOOS, Open: a.own.open()}
		if onLinux {
			v.OS = "linux"
			v.Own, v.Needs = a.own.check(r.Context(), a.dataDir)
		}
		writeJSON(w, 200, v)
	})
}

// handleShow brings Chimera's own window forward, for another Chimera that was started while this one runs, or
// for a second window program. With no such window, whoever asked opens one.
func (a *App) handleShow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	_ = readJSON(r, &in, 1<<12)
	if len(in.Token) > 1024 || strings.ContainsFunc(in.Token, func(c rune) bool { return c <= ' ' || c > '~' }) {
		in.Token = ""
	}
	writeJSON(w, 200, map[string]bool{"shown": a.showWindow() || a.own.show(r.Context(), in.Token)})
}

// handleWindowLine is the line to the window program: a line of JSON whenever there's something to say.
// (With the header, as only a program on this computer sends it: a page of another site can open the
// address, and mustn't pass for a window.)
func (a *App) handleWindowLine(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Chimera") != "1" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	out := http.NewResponseController(w)
	say := func(m ownWindowSays) bool {
		b, err := json.Marshal(m)
		if err == nil {
			_, err = w.Write(append(b, '\n'))
		}
		return err == nil && out.Flush() == nil
	}
	if !say(ownWindowSays{Type: "hello", PID: os.Getpid(), Version: Version, Built: builtWords()}) {
		return
	}
	entry := make(chan struct{})
	go func() {
		a.putDesktopEntry(true)
		close(entry)
	}()
	defer func() { <-entry }()
	l := a.own.join()
	defer a.own.part(l)
	still := time.NewTicker(windowStill)
	defer still.Stop()
	for {
		m := ownWindowSays{Type: "still"}
		select {
		case m = <-l.say:
		case <-still.C:
		case <-r.Context().Done():
			return
		case <-a.quit:
			say(ownWindowSays{Type: "quitting", Why: a.quitWhy})
			return
		}
		if !say(m) {
			return
		}
	}
}
