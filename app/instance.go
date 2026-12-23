package main

// One Chimera per data folder. Settings, chats and the network's ledger live in that folder, so
// two copies on it would write over each other. A running copy holds a lock in it (running.lock)
// for as long as it lives and says where it is in running.json; its /api/ping says which folder it
// runs on, so a copy started later finds it, whatever port it's on, and leaves a copy on another
// folder (a test's) alone. A newer build takes an older one's place: it notes whether that one was
// lending (resume.go), asks it to quit and waits until it's gone.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

const uiPortTries = 5 // the interface's port, else one of the next four

// takeOverWait is how long a copy that's quitting may take: an engine stopping has 20 seconds of its own, and
// Chimera gives itself less than this (hangs.go's stopLimit). (A variable, for tests.)
var takeOverWait = 60 * time.Second

// pingView is what a running Chimera says of itself at /api/ping. "app" comes first, right after
// the brace: older builds look for `"app":"chimera"` in the answer's first 512 bytes.
type pingView struct {
	App     string `json:"app"`
	Version string `json:"version"`
	Built   string `json:"built,omitempty"`
	PID     int    `json:"pid,omitempty"`
	Data    string `json:"data,omitempty"`  // which data folder it runs on (dataMark)
	Shell   string `json:"shell,omitempty"` // the window program that runs it: mac, linux, windows; "" is none
	// Alone: the window program that ran it has gone, and it's finishing up (shell.go's leftAlone).
	Alone  bool `json:"alone,omitempty"`
	Ending bool `json:"ending,omitempty"` // it's quitting
}

func (a *App) ping() pingView {
	p := pingView{App: "chimera", Version: Version, Built: builtWords(), PID: os.Getpid(), Data: dataMark(a.dataDir), Shell: a.shell.kindNow(), Alone: a.alone.Load()}
	select {
	case <-a.quit:
		p.Ending = true
	default:
	}
	return p
}

// dataMark names a data folder without giving its path away.
func dataMark(dir string) string {
	sum := sha256.Sum256([]byte("chimera data folder\n" + realDir(dir)))
	return hex.EncodeToString(sum[:8])
}

// realDir is a folder's full path with its links resolved.
func realDir(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return filepath.Clean(dir)
}

// runningCopy is a Chimera that answers on this computer.
type runningCopy struct {
	pingView
	Port int
}

// olderThan says whether the running copy is an older build than this one: by version, and by when
// each was made for the same version. One that doesn't say when it was made isn't replaced by a
// build of its own version.
func (c runningCopy) olderThan(version string, built time.Time) bool {
	switch {
	case c.Version == "" || versionLess(c.Version, version):
		return true
	case versionLess(version, c.Version) || c.Built == "" || built.IsZero():
		return false
	}
	theirs, err := time.Parse(time.RFC3339, c.Built)
	return err == nil && theirs.Before(built.UTC().Truncate(time.Second))
}

// name is how the log and the window call it.
func (c runningCopy) name() string {
	if c.Version == "" {
		return "an older Chimera"
	}
	if t, err := time.Parse(time.RFC3339, c.Built); err == nil {
		return "Chimera " + c.Version + " (built " + t.Local().Format("Jan 2, 3:04 PM") + ")"
	}
	return "Chimera " + c.Version
}

// pingPort asks what's on a local port; ok when it's a Chimera.
func pingPort(port int) (runningCopy, bool) {
	c := http.Client{Timeout: 700 * time.Millisecond, Transport: &http.Transport{DisableKeepAlives: true, Proxy: nil}}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping", port))
	if err != nil {
		return runningCopy{}, false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	out := runningCopy{Port: port}
	if json.Unmarshal(b, &out.pingView) != nil || out.App != "chimera" {
		return runningCopy{}, false
	}
	return out, true
}

// localCall asks a Chimera on this computer something, as its own window does.
func localCall(ctx context.Context, port int, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), body)
	if err != nil {
		return err
	}
	req.Header.Set("X-Chimera", "1")
	req.Header.Set("Content-Type", "application/json")
	c := http.Client{Transport: &http.Transport{DisableKeepAlives: true, Proxy: nil}}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		return errors.New(firstOf(e.Error, resp.Status))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// sameFolder says whether a running copy works on dir. One from before pings said so has its folder
// in its state.
func (c runningCopy) sameFolder(dir string) bool {
	if c.Data != "" {
		return c.Data == dataMark(dir)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var st struct {
		DataDir string `json:"data_dir"`
	}
	if err := localCall(ctx, c.Port, http.MethodGet, "/api/state", nil, &st); err != nil || st.DataDir == "" {
		return true // too old to say: one Chimera ran per computer then
	}
	return realDir(st.DataDir) == realDir(dir)
}

// ---------- the lock and running.json ----------

func runLockPath(dir string) string { return filepath.Join(dir, "running.lock") }
func runFilePath(dir string) string { return filepath.Join(dir, "running.json") }

// runFile is running.json: the copy that holds the folder, or how the last one ended. The window
// program and the updater read it.
type runFile struct {
	PID     int       `json:"pid"`
	Port    int       `json:"port"`
	Version string    `json:"version"`
	Built   string    `json:"built,omitempty"`
	Shell   string    `json:"shell,omitempty"`
	Started time.Time `json:"started"`
	// Lending is whether it was lending: a copy started again after a crash goes on as this one was.
	Lending bool `json:"lending"`
	// Ended is why it quit: "asked" (its person did), "newer" (a newer build took its place), "update"
	// (an update is being put in), "signal", "alone" (its window's program had gone). "" while it runs,
	// or after a crash.
	Ended string `json:"ended,omitempty"`
}

func readRunFile(dir string) (runFile, bool) {
	var r runFile
	b, err := os.ReadFile(runFilePath(dir))
	if err != nil || json.Unmarshal(b, &r) != nil {
		return runFile{}, false
	}
	return r, true
}

func writeRunFile(dir string, r runFile) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err == nil {
		err = writeFileAtomic(runFilePath(dir), b)
	}
	if err != nil {
		log.Printf("running.json: %v", err)
	}
}

// noteRunning keeps running.json up to date: at the start, and as lending goes on and off.
func (a *App) noteRunning() {
	if !a.holdsFolder {
		return // a test's App, or one of the command-line tools
	}
	lending, draining := a.node.Lending()
	a.runMu.Lock()
	defer a.runMu.Unlock()
	if a.runNote.Ended != "" {
		return
	}
	r := a.runNote
	r.PID, r.Port, r.Version, r.Built, r.Shell = os.Getpid(), a.uiPort, Version, builtWords(), a.shell.kindNow()
	r.Lending = lending && !draining || a.lendSoon.Load()
	if r.Started.IsZero() {
		r.Started = time.Now()
	}
	if r == a.runNote {
		return
	}
	a.runNote = r
	writeRunFile(a.dataDir, r)
}

// noteEnded writes why this copy quits. What it was lending stays as it was before quitting stopped it.
func (a *App) noteEnded(why string) {
	if !a.holdsFolder {
		return
	}
	a.runMu.Lock()
	defer a.runMu.Unlock()
	if a.runNote.Ended != "" {
		return
	}
	a.runNote.Ended = firstOf(why, "asked")
	writeRunFile(a.dataDir, a.runNote)
}

// ---------- finding a running copy, and taking its place ----------

// findRunning is the copy that runs on dir, if any: where running.json says, else on one of the
// interface's ports.
func findRunning(dir string, start int) (runningCopy, bool) {
	tried := map[int]bool{}
	look := func(port int) (runningCopy, bool) {
		if port <= 0 || tried[port] {
			return runningCopy{}, false
		}
		tried[port] = true
		c, ok := pingPort(port)
		return c, ok && c.sameFolder(dir)
	}
	if r, ok := readRunFile(dir); ok && r.Ended == "" {
		if c, ok := look(r.Port); ok {
			return c, true
		}
	}
	for p := start; p < start+uiPortTries; p++ {
		if c, ok := look(p); ok {
			return c, true
		}
	}
	return runningCopy{}, false
}

// claimUIPort returns a listener on the first free port of the interface's.
func claimUIPort(start int) (net.Listener, int) {
	for p := start; p < start+uiPortTries; p++ {
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			return ln, p
		}
	}
	return nil, 0
}

// claimed is this process's place: the data folder's lock and the interface's port.
type claimed struct {
	ln     net.Listener
	port   int
	unlock func()
	took   string // the build it took over from, by name ("" when nothing was running)
}

var errFolderHeld = errors.New("another copy of Chimera has this data folder open and isn't answering")

// claimFolder makes this process the Chimera of dir. It returns the copy that's running instead when
// that one is this build or a newer one (unless its window has gone and it's only finishing up). ask,
// when there is one, is asked before a copy that's in the middle of something is cut off: "replace"
// cuts it off, "leave" leaves it running, and "" has claimFolder look again, until the copy is free.
// With no ask it's replaced at once, as always.
func claimFolder(dir string, uiPort int, ask func(runningCopy, []string) string) (*claimed, *runningCopy, error) {
	took, takenBack := "", false
	deadline := time.Now().Add(takeOverWait)
	for {
		if c, ok := findRunning(dir, uiPort); ok && !c.Ending {
			if takenBack || !c.olderThan(Version, builtAt()) && !c.Alone {
				return nil, &c, nil
			}
			if ask != nil {
				if work := c.work(dir); len(work) > 0 {
					switch ask(c, work) {
					case "replace":
					case "leave":
						return nil, &c, nil
					default:
						continue
					}
				}
			}
			if err := takeOver(dir, c); err != nil {
				return nil, &c, err
			}
			took = c.name()
			deadline = time.Now().Add(takeOverWait)
		}
		waits, back := swapHere(dir) // an update is putting another build in place: that one is shown
		takenBack = takenBack || back
		if waits && time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		if back {
			return nil, nil, errFolderHeld
		}
		unlock, ok := lockFolder(runLockPath(dir))
		if ok {
			if ln, port := claimUIPort(uiPort); ln != nil {
				return &claimed{ln: ln, port: port, unlock: unlock, took: took}, nil, nil
			}
			unlock()
			return nil, nil, fmt.Errorf("couldn't open a local port for the interface (tried %d-%d)", uiPort, uiPort+uiPortTries-1)
		}
		// Another copy holds the folder and doesn't answer yet, or any more: it's starting or quitting.
		if time.Now().After(deadline) {
			return nil, nil, errFolderHeld
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// work is what a running copy is in the middle of, in words; an older build's is read from its state.
func (c runningCopy) work(dir string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	var now workView
	if err := localCall(ctx, c.Port, http.MethodGet, "/api/work", nil, &now); err == nil {
		return now.words()
	}
	var st struct {
		Lending struct {
			Running []struct {
				Model string `json:"model"`
			} `json:"running"`
		} `json:"lending"`
		Engines []struct {
			Name string `json:"name"`
			Busy bool   `json:"busy"`
		} `json:"engines"`
		DriveJob *struct {
			State, Title string
		} `json:"drive_job"`
		CableJob *struct {
			State, Title string
		} `json:"cable_job"`
		AssetTools []struct {
			Name string `json:"name"`
			Job  *struct {
				State string `json:"state"`
			} `json:"job"`
		} `json:"asset_tools"`
	}
	if localCall(ctx, c.Port, http.MethodGet, "/api/state", nil, &st) != nil {
		return nil
	}
	var out []string
	if n := len(st.Lending.Running); n > 0 {
		out = append(out, "it's working for another computer")
	}
	for _, e := range st.Engines {
		if e.Busy {
			out = append(out, e.Name+" is writing")
		}
	}
	if j := st.DriveJob; j != nil && j.State == "running" {
		out = append(out, j.Title)
	}
	if j := st.CableJob; j != nil && j.State == "running" {
		out = append(out, j.Title)
	}
	for _, t := range st.AssetTools {
		if t.Job != nil && t.Job.State == "running" {
			out = append(out, t.Name+" is being installed")
		}
	}
	// A reply being written: a chat whose last message is pending and that has changed lately (one a
	// restart cut off long ago says pending too, until it's opened).
	var chats []struct {
		ID      string    `json:"id"`
		Title   string    `json:"title"`
		Pending bool      `json:"pending"`
		Updated time.Time `json:"updated"`
	}
	if localCall(ctx, c.Port, http.MethodGet, "/api/sessions", nil, &chats) == nil {
		for _, s := range chats {
			if s.Pending && time.Since(s.Updated) < 2*time.Hour && c.writes(ctx, dir, s.ID) {
				out = append(out, "a reply is being written in “"+s.Title+"”")
			}
		}
	}
	return out
}

// writes says whether an older copy is writing a chat's reply. One that was cut off when that copy crashed or was
// killed says pending for as long as nobody opens the chat, so the copy is asked for the reply itself, by the name
// it has in the chat's file. (Asked for the chat, it would mark it and move it to the top of the list.)
func (c runningCopy) writes(ctx context.Context, dir, chat string) bool {
	sess, err := (&SessionStore{dir: filepath.Join(dir, "sessions")}).Get(chat)
	if err != nil {
		return true
	}
	for _, m := range sess.Messages {
		if m.Status == "pending" && (m.GenID != "" && c.has(ctx, "/api/chat/"+url.PathEscape(m.GenID)+"/stream") ||
			m.TaskID != "" && c.has(ctx, "/api/task/"+url.PathEscape(m.TaskID)+"/stream")) {
			return true
		}
	}
	return false
}

// has says whether a running copy knows what's at path, without waiting for all of it: a reply's stream goes on
// for as long as the reply does.
func (c runningCopy) has(ctx context.Context, path string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", c.Port, path), nil)
	if err != nil {
		return false
	}
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return true
	}
	resp.Body.Close()
	return resp.StatusCode != http.StatusNotFound
}

// takeOver has an older copy quit, so this build can start in its place, and returns once it has.
// Whether it was lending is kept for this build's start (resume.go).
func takeOver(dir string, c runningCopy) error {
	log.Printf("%s is running on port %d; asking it to quit so this build (%s) can take over", c.name(), c.Port, Version)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var now workView
	if err := localCall(ctx, c.Port, http.MethodGet, "/api/work", nil, &now); err == nil {
		saveResume(dir, resumeState{Why: "newer", From: c.name(), Lending: now.Lending})
	} else {
		var st struct {
			Lending struct {
				State string `json:"state"`
			} `json:"lending"`
		}
		if err := localCall(ctx, c.Port, http.MethodGet, "/api/state", nil, &st); err == nil {
			saveResume(dir, resumeState{Why: "newer", From: c.name(), Lending: st.Lending.State == "connected" || st.Lending.State == "paused" || st.Lending.State == "connecting"})
		}
	}
	if err := localCall(ctx, c.Port, http.MethodPost, "/api/quit", map[string]string{"why": "newer"}, nil); err != nil {
		if _, there := pingPort(c.Port); there { // (one that quit before its answer was out did as it was asked)
			return fmt.Errorf("couldn't ask %s to quit: %w", c.name(), err)
		}
	}
	for end := time.Now().Add(takeOverWait); time.Now().Before(end); time.Sleep(150 * time.Millisecond) {
		if c.PID > 0 {
			if !pidAlive(c.PID) {
				log.Printf("It quit; taking over")
				return nil
			}
			continue
		}
		// An older build doesn't say its pid. Its port is the last thing it lets go of, once its engines
		// have stopped and its hub's port is free.
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", c.Port))
		if err != nil {
			continue
		}
		ln.Close()
		time.Sleep(300 * time.Millisecond) // and it exits right after
		log.Printf("It quit; taking over")
		return nil
	}
	return fmt.Errorf("%s was asked to quit and is still running after %s", c.name(), takeOverWait)
}
