package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// vmcSnapEnv is a chat for the visual memory's chat tests: a stand-in Ollama (the chat tests' own, answering
// o.reply), a chat with a start and a folder holding art/poster.png (1500 × 1000, a red box on grey), and
// the app's routes served. Its cleanup waits for the chat's jobs, so none writes into a test's folders as
// they're taken away.
type vmcSnapEnv struct {
	t      *testing.T
	a      *App
	o      *skillOllama
	srv    *httptest.Server
	id     string
	folder string
}

func newVMCSnapEnv(t *testing.T) *vmcSnapEnv {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "Documents"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	o := newSkillOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	folder := t.TempDir()
	vmcTestPicture(t, filepath.Join(folder, "art", "poster.png"), 1500, 1000, vmcRed, 100, 100)
	gen, err := a.gens.Start(chatReq{Message: "hello", Model: "qwen3:14b", Here: true, Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	e := &vmcSnapEnv{t: t, a: a, o: o, srv: httptest.NewServer(a.routes()), id: gen.sessionID, folder: folder}
	t.Cleanup(func() {
		e.srv.CloseClientConnections()
		e.srv.Close()
		if !vmcWaitSnap(e.id, time.Minute) {
			t.Error("the chat's visual memory was still busy a minute after the test")
		}
	})
	return e
}

// call asks the app's routes (with X-Chimera, as the page does).
func (e *vmcSnapEnv) call(method, path string, body any) (int, []byte) {
	e.t.Helper()
	return notesCall(e.t, e.srv, method, path, body)
}

// view is GET .../vmc.
func (e *vmcSnapEnv) view() vmcChatView {
	e.t.Helper()
	code, b := e.call("GET", "/api/sessions/"+e.id+"/vmc", nil)
	if code != 200 {
		e.t.Fatalf("GET vmc: %d %s", code, b)
	}
	var v vmcChatView
	if err := json.Unmarshal(b, &v); err != nil {
		e.t.Fatal(err)
	}
	return v
}

// set is POST .../vmc.
func (e *vmcSnapEnv) set(body map[string]any) vmcChatView {
	e.t.Helper()
	code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc", body)
	if code != 200 {
		e.t.Fatalf("POST vmc %v: %d %s", body, code, b)
	}
	var v vmcChatView
	if err := json.Unmarshal(b, &v); err != nil {
		e.t.Fatal(err)
	}
	return v
}

// wait waits for what the chat's visual memory is doing.
func (e *vmcSnapEnv) wait() {
	e.t.Helper()
	if !vmcWaitSnap(e.id, 30*time.Second) {
		e.t.Fatal("the chat's visual memory was still busy after 30 s")
	}
}

// send sends a message, waits for its reply and its snap, and gives the chat as it's saved then.
func (e *vmcSnapEnv) send(words, reply string) *Session {
	e.t.Helper()
	e.o.mu.Lock()
	e.o.reply = reply
	e.o.mu.Unlock()
	gen, err := e.a.gens.Start(chatReq{SessionID: e.id, Message: words, Model: "qwen3:14b", Here: true})
	if err != nil {
		e.t.Fatal(err)
	}
	waitSaved(e.t, e.a, gen)
	e.wait()
	return e.chat()
}

func (e *vmcSnapEnv) chat() *Session {
	e.t.Helper()
	s, err := e.a.sessions.Get(e.id)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

// ledger opens the chat folder's visual memory (a picture's: .vmc).
func (e *vmcSnapEnv) ledger() *VMCLedger {
	e.t.Helper()
	l, err := OpenVMC(e.folder, "")
	if err != nil {
		e.t.Fatal(err)
	}
	return l
}

func (e *vmcSnapEnv) rounds() []int { return e.ledger().Rounds() }

// vmcEventLog is a stream of a chat's visual memory events, read as they come.
type vmcEventLog struct {
	mu  sync.Mutex
	evs []vmcChatEvent
}

// events opens GET .../vmc/events.
func (e *vmcSnapEnv) events() *vmcEventLog {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	e.t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", e.srv.URL+"/api/sessions/"+e.id+"/vmc/events", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
		e.t.Fatalf("the events stream answered %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	log := &vmcEventLog{}
	go func() {
		defer res.Body.Close()
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			line := sc.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var ev vmcChatEvent
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev) == nil {
				log.mu.Lock()
				log.evs = append(log.evs, ev)
				log.mu.Unlock()
			}
		}
	}()
	return log
}

// until waits for an event the test is looking for, from the nth on.
func (l *vmcEventLog) until(t *testing.T, from int, what string, ok func(vmcChatEvent) bool) (vmcChatEvent, int) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		l.mu.Lock()
		for i := from; i < len(l.evs); i++ {
			if ok(l.evs[i]) {
				ev := l.evs[i]
				l.mu.Unlock()
				return ev, i + 1
			}
		}
		l.mu.Unlock()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	t.Fatalf("no event: %s; the stream had %+v", what, l.evs)
	return vmcChatEvent{}, 0
}

func (l *vmcEventLog) all() []vmcChatEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]vmcChatEvent(nil), l.evs...)
}

// After each reply that changed the subject, a round; after one that didn't, none. Switched on with no
// subject named, a chat's visual memory takes its picture and makes round 0 in the background (snapping
// meanwhile); each round carries the person's words and the reply's ```vmc note, sits on its reply
// (vmc_round) and on the chat, and is told to the page as a "vmc" event, which a window that opens the
// chat later hears too.
func TestAChatsVisualMemoryPicturesWhatItsRepliesChange(t *testing.T) {
	e := newVMCSnapEnv(t)
	v := e.view()
	if v.On || v.Subject != "" || v.Round != -1 || !slices.Contains(v.Subjects, "art/poster.png") || v.SubjectKinds["art/poster.png"] != "picture" {
		t.Fatalf("a chat with its visual memory off: %+v", v)
	}
	if fileExists(filepath.Join(e.folder, ".vmc")) {
		t.Fatal("a chat with its visual memory off has a .vmc in its folder")
	}

	// Round 0 is made in the background: while it waits (here for the ledger's lock, held as a snap from a
	// terminal would hold it), the state says so.
	if err := os.MkdirAll(filepath.Join(e.folder, ".vmc"), 0o755); err != nil {
		t.Fatal(err)
	}
	unlock, err := vmcLock(context.Background(), filepath.Join(e.folder, ".vmc"))
	if err != nil {
		t.Fatal(err)
	}
	v = e.set(map[string]any{"on": true})
	if !v.On || !v.Snapping || v.Round != -1 {
		t.Fatalf("switched on, the state was %+v", v)
	}
	time.Sleep(300 * time.Millisecond)
	if v = e.view(); !v.Snapping || v.Round != -1 || v.Waiting {
		t.Fatalf("while round 0 was being made, the state was %+v", v)
	}
	if vmcWaitSnap(e.id, 100*time.Millisecond) {
		t.Fatal("vmcWaitSnap didn't wait for round 0")
	}
	evs := e.events()
	unlock()
	e.wait()
	v = e.view()
	if v.Subject != "art/poster.png" || v.Kind != "picture" || v.Round != 0 || v.Snapping || v.Waiting || v.Error != "" ||
		len(v.Rounds) != 1 || v.Main != "picture" || !slices.Equal(v.Views, []string{"picture"}) || v.Rounds[0].Views["picture"] == "" ||
		v.Rounds[0].Message != -1 || v.Rig == nil || v.Dir != ".vmc" {
		t.Fatalf("once round 0 was made: %+v", v)
	}
	if s := e.chat(); s.VMC == nil || s.VMC.Kind != "picture" || s.VMC.Dir != ".vmc" || s.VMC.Round != 0 {
		t.Fatalf("the chat keeps %+v", s.VMC)
	}
	ev0, at := evs.until(t, 0, "round 0", func(ev vmcChatEvent) bool { return ev.Type == "vmc" })
	if ev0.Round != 0 || !ev0.Fresh || ev0.Message != -1 || ev0.Views["picture"] == "" {
		t.Fatalf("round 0's event: %+v", ev0)
	}

	// A reply that changed the picture: round 1, asked in the person's words, with the reply's note.
	vmcRepaint(t, e.folder, vmcBlue, 300)
	s := e.send("make the box blue and move it right", "Done: the box is blue now.\n\n```vmc\nbox: blue, moved right\n```")
	ri := len(s.Messages) - 1
	if r := s.Messages[ri]; r.Role != "assistant" || r.VMCRound != 1 || s.VMC.Round != 1 {
		t.Fatalf("the reply keeps round %d, the chat %d", r.VMCRound, s.VMC.Round)
	}
	r1, err := e.ledger().Round(1)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Asked.Words != "make the box blue and move it right" || r1.Note != "box: blue, moved right" || r1.Base != 0 {
		t.Fatalf("round 1 asked %+v, noted %q, compared with round %d", r1.Asked, r1.Note, r1.Base)
	}
	snapping, at := evs.until(t, at, "the reply's snap beginning", func(ev vmcChatEvent) bool { return ev.Type == "snapping" && ev.Message == ri })
	if snapping.SessionID != e.id {
		t.Fatalf("the snapping event: %+v", snapping)
	}
	ev1, at := evs.until(t, at, "round 1", func(ev vmcChatEvent) bool { return ev.Type == "vmc" && ev.Message == ri })
	if ev1.Round != 1 || !ev1.Fresh || ev1.Unchanged || ev1.Error != "" || ev1.Views["picture"] == "" {
		t.Fatalf("round 1's event: %+v", ev1)
	}
	res, err := http.Get(e.srv.URL + ev1.Views["picture"])
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") ||
		!bytes.HasPrefix(body, []byte("\x89PNG")) {
		t.Fatalf("round 1's picture: %d %v", res.StatusCode, res.Header)
	}

	// A reply that changed nothing makes no round.
	s = e.send("thanks, that's right", "Glad it works.")
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 0 || s.VMC.Round != 1 || !slices.Equal(e.rounds(), []int{0, 1}) {
		t.Fatalf("a reply that changed nothing: round %d, rounds %v", r.VMCRound, e.rounds())
	}
	quiet, _ := evs.until(t, at, "the quiet reply's event", func(ev vmcChatEvent) bool { return ev.Type == "vmc" && ev.Message == len(s.Messages)-1 })
	if quiet.Round != 0 || quiet.Fresh || !quiet.Unchanged || len(quiet.Views) != 0 {
		t.Fatalf("a reply that changed nothing was told as %+v", quiet)
	}

	// A window that opens the chat later hears what happened (and the state first), and GET says which
	// reply each round pictures.
	later := e.events()
	first, _ := later.until(t, 0, "the state", func(vmcChatEvent) bool { return true })
	if first.Type != "state" || first.Snapping || first.Round != 1 {
		t.Fatalf("a stream opened later begins with %+v", first)
	}
	later.until(t, 0, "round 1 again", func(ev vmcChatEvent) bool { return ev.Type == "vmc" && ev.Round == 1 && ev.Message == ri })
	v = e.view()
	if len(v.Rounds) != 2 || v.Rounds[1].Message != ri || v.Rounds[1].Asked.Words != "make the box blue and move it right" || v.Round != 1 {
		t.Fatalf("GET after two rounds: %+v", v.Rounds)
	}
}

// The switch off stops the snaps and keeps the ledger; on again goes on from it (no new round 0), and the
// next reply's round takes in what changed meanwhile. A new subject starts a new ledger, the old one kept,
// renamed with its date. A subject that can't be one is refused.
func TestAChatsVisualMemorySwitchedOffOnAndToAnotherSubject(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true, "subject": "art/poster.png"})
	e.wait()
	vmcRepaint(t, e.folder, vmcBlue, 300)
	e.send("make it blue", "ok")
	if got := e.rounds(); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("rounds %v", got)
	}

	if v := e.set(map[string]any{"on": false}); v.On || v.Snapping || v.Round != 1 {
		t.Fatalf("switched off: %+v", v)
	}
	vmcRepaint(t, e.folder, vmcRed, 900)
	s := e.send("now red, on the right", "ok")
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 0 || !slices.Equal(e.rounds(), []int{0, 1}) {
		t.Fatalf("a reply with the switch off made round %d (rounds %v)", r.VMCRound, e.rounds())
	}

	if v := e.set(map[string]any{"on": true}); !v.On {
		t.Fatalf("switched on again: %+v", v)
	}
	e.wait()
	if v := e.view(); v.Round != 1 || len(v.Rounds) != 2 || v.Subject != "art/poster.png" {
		t.Fatalf("on again it didn't go on from its ledger: %+v", v)
	}
	s = e.send("keep it like that", "ok")
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 2 || !slices.Equal(e.rounds(), []int{0, 1, 2}) {
		t.Fatalf("on again, a reply after a change made round %d (rounds %v)", r.VMCRound, e.rounds())
	}

	// Another subject: a new ledger, the old one moved aside.
	vmcTestPicture(t, filepath.Join(e.folder, "art", "sketch.png"), 600, 400, vmcBlue, 50, 50)
	if code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc", map[string]any{"subject": "art/nothing.png"}); code != 400 {
		t.Fatalf("a subject that isn't there: %d %s", code, b)
	}
	if err := os.WriteFile(filepath.Join(e.folder, "notes.txt"), []byte("plain words"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc", map[string]any{"subject": "notes.txt"}); code != 400 || !strings.Contains(string(b), "can't be kept") {
		t.Fatalf("a text file as the subject: %d %s", code, b)
	}
	if code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc", map[string]any{"subject": "../outside.png"}); code != 400 {
		t.Fatalf("a subject outside the folder: %d %s", code, b)
	}
	v := e.set(map[string]any{"subject": "art/sketch.png"})
	if v.Subject != "art/sketch.png" || v.Kind != "picture" {
		t.Fatalf("the new subject: %+v", v)
	}
	e.wait()
	v = e.view()
	if v.Subject != "art/sketch.png" || v.Round != 0 || len(v.Rounds) != 1 || v.Rig == nil || v.Rig.Subject != "art/sketch.png" {
		t.Fatalf("after a new subject: %+v", v)
	}
	// The old visual memory's replies keep their rounds (1, 2), which aren't the new one's: its round 1, made
	// by hand, pictures no reply.
	if code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc/snap", map[string]any{"force": true}); code != 200 {
		t.Fatalf("a snap by hand: %d %s", code, b)
	}
	v = e.view()
	if len(v.Rounds) != 2 || v.Rounds[1].Message != -1 {
		t.Fatalf("the new visual memory's rounds are given the old one's replies: %+v", v.Rounds)
	}
	aside, _ := filepath.Glob(filepath.Join(e.folder, ".vmc-before-*"))
	if len(aside) != 1 {
		t.Fatalf("the old visual memory wasn't kept aside: %v", aside)
	}
	var old VMCRig
	if err := vmcReadJSON(filepath.Join(aside[0], "vmc.json"), &old); err != nil || old.Subject != "art/poster.png" || !fileExists(filepath.Join(aside[0], "rounds", "0002", "entry.json")) {
		t.Fatalf("what was kept aside: %+v %v", old, err)
	}
}

// sendWrote sends a message whose reply wrote files with its tools, as an engine's write_file and edit_file
// do (ToolCall.File and Sum): the files are changed first, and the stand-in Ollama has no tools, so the
// reply's tool round is put on it as it's saved, while its snap is held as it begins (vmcSnapHook). It
// waits for the snap, and gives the chat then.
func (e *vmcSnapEnv) sendWrote(words string, files map[string][]byte) *Session {
	e.t.Helper()
	var calls []ToolCall
	for rel, data := range files {
		p := filepath.Join(e.folder, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			e.t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			e.t.Fatal(err)
		}
		calls = append(calls, ToolCall{Name: "write_file", File: rel, Sum: bytesSum(data), Result: "Wrote it."})
	}
	held, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	old := vmcSnapHook
	vmcSnapHook = func(stage string) {
		if stage == "locked" {
			once.Do(func() { close(held); <-release })
		}
	}
	defer func() { vmcSnapHook = old }()
	e.o.mu.Lock()
	e.o.reply = "ok"
	e.o.mu.Unlock()
	gen, err := e.a.gens.Start(chatReq{SessionID: e.id, Message: words, Model: "qwen3:14b", Here: true})
	if err != nil {
		e.t.Fatal(err)
	}
	waitSaved(e.t, e.a, gen)
	select {
	case <-held:
	case <-time.After(20 * time.Second):
		close(release)
		e.t.Fatal("the reply's snap never began")
	}
	if _, err := e.a.sessions.Update(e.id, func(s *Session) {
		s.Messages[len(s.Messages)-1].Rounds = []ToolRound{{Text: "Writing it.", Calls: calls}}
	}); err != nil {
		e.t.Fatal(err)
	}
	close(release)
	e.wait()
	return e.chat()
}

// With the ratchet on, a round it doesn't keep is undone: what the reply's tools wrote of the subject is put
// back as the round it was compared with kept it (the rejected version stays in its round's state), and the
// reply's line says what wasn't kept, why, and each file put back. The next reply that changes nothing makes
// no round; one that redoes it makes another, undone too. Without the ratchet nothing is put back.
func TestTheRatchetInAChatPutsBackWhatTheReplyWrote(t *testing.T) {
	old := vmcRatchetFor
	t.Cleanup(func() { vmcRatchetFor = old })
	vmcRatchetFor = func(rounds []VMCRound, cur *VMCRound) {
		cur.Rejected = strings.Contains(cur.Asked.Words, "worse")
		cur.Best = !cur.Rejected
	}
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true, "subject": "art/poster.png", "ratchet": true})
	e.wait()
	poster := filepath.Join(e.folder, "art", "poster.png")
	original, err := os.ReadFile(poster)
	if err != nil {
		t.Fatal(err)
	}
	if v := e.view(); !v.Ratchet {
		t.Fatalf("the ratchet wasn't kept: %+v", v)
	}

	worse := vmcPosterBytes(t, vmcBlue, 300)
	s := e.sendWrote("make it worse", map[string][]byte{"art/poster.png": worse})
	r := s.Messages[len(s.Messages)-1]
	l := e.ledger()
	r1, err := l.Round(1)
	if err != nil {
		t.Fatal(err)
	}
	if !r1.Rejected || r.VMCRound != 1 {
		t.Fatalf("round 1: rejected %v, on the reply %d", r1.Rejected, r.VMCRound)
	}
	now, _ := os.ReadFile(poster)
	kept, _ := os.ReadFile(filepath.Join(l.StateDir(1), "art", "poster.png"))
	if !bytes.Equal(now, original) || !bytes.Equal(kept, worse) {
		t.Fatal("the picture wasn't put back as round 0 kept it, or round 1's version wasn't kept")
	}
	if want := "The visual memory didn't keep round 1: it went backwards. Chimera put art/poster.png back as round 0 had it (round 1's versions are kept in the visual memory)."; r.Note != want {
		t.Fatalf("the reply's line:\n%q\nwant\n%q", r.Note, want)
	}
	v := e.view()
	if pb := v.Rounds[1].PutBack; pb == nil || len(pb.Files) != 1 || pb.Files[0].Path != "art/poster.png" || pb.Back != 0 {
		t.Fatalf("GET's round 1 says it put back %+v", pb)
	}
	s = e.send("hm", "ok")
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 0 || !slices.Equal(e.rounds(), []int{0, 1}) {
		t.Fatalf("a reply after the put-back made round %d (rounds %v)", r.VMCRound, e.rounds())
	}
	// A reply that redoes what wasn't kept has changed the picture again: a round, not kept either.
	s = e.sendWrote("make it worse, the same way", map[string][]byte{"art/poster.png": worse})
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 2 || !strings.Contains(r.Note, "didn't keep round 2") {
		t.Fatalf("a reply redoing what wasn't kept: round %d, %q", r.VMCRound, r.Note)
	}
	if now, _ := os.ReadFile(poster); !bytes.Equal(now, original) {
		t.Fatal("the redone change wasn't put back")
	}

	// Without the ratchet nothing is put back.
	e.set(map[string]any{"ratchet": false})
	changed := vmcPosterBytes(t, vmcBlue, 600)
	s = e.sendWrote("make it worse again", map[string][]byte{"art/poster.png": changed})
	now, _ = os.ReadFile(poster)
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 3 || !bytes.Equal(now, changed) || strings.Contains(r.Note, "didn't keep") {
		t.Fatalf("without the ratchet: round %d, note %q, put back %v", r.VMCRound, r.Note, !bytes.Equal(now, changed))
	}
}

// vmcPosterBytes is art/poster.png as vmcRepaint would paint it, as bytes.
func vmcPosterBytes(t *testing.T, c color.NRGBA, x int) []byte {
	t.Helper()
	p := filepath.Join(t.TempDir(), "art", "poster.png")
	vmcTestPicture(t, p, 1500, 1000, c, x, 500)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A reply with no tools (an Ollama model's) writes nothing itself: a round of its the ratchet doesn't keep
// is said as not kept, and nothing is put back (the change was made by someone else, the person saving the
// reply's code, say). The reply's line says why, and the next brief says it's still as that round left it.
func TestTheRatchetPutsBackNothingAReplyDidntWrite(t *testing.T) {
	old := vmcRatchetFor
	t.Cleanup(func() { vmcRatchetFor = old })
	vmcRatchetFor = func(rounds []VMCRound, cur *VMCRound) {
		cur.Rejected = strings.Contains(cur.Asked.Words, "worse")
		cur.Best = !cur.Rejected
	}
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true, "subject": "art/poster.png", "ratchet": true})
	e.wait()
	vmcRepaint(t, e.folder, vmcBlue, 300) // the person's own painting, between messages
	mine, _ := os.ReadFile(filepath.Join(e.folder, "art", "poster.png"))
	s := e.send("make it worse", "ok")
	r := s.Messages[len(s.Messages)-1]
	if r1, _ := e.ledger().Round(1); !r1.Rejected || r.VMCRound != 1 {
		t.Fatalf("round 1 rejected %v, on the reply %d", r1.Rejected, r.VMCRound)
	}
	if now, _ := os.ReadFile(filepath.Join(e.folder, "art", "poster.png")); !bytes.Equal(now, mine) {
		t.Fatal("the person's own painting was written over")
	}
	want := "Chimera put nothing back: it left art/poster.png as it is, since this reply didn't write it itself (Chimera puts back only what a reply wrote)."
	if !strings.HasSuffix(r.Note, want) {
		t.Fatalf("the reply's line:\n%q\nwant it to end\n%q", r.Note, want)
	}
	// Nothing changes after it: no round, and the record stands where it was left.
	if s := e.send("hm", "ok"); s.Messages[len(s.Messages)-1].VMCRound != 0 || !slices.Equal(e.rounds(), []int{0, 1}) {
		t.Fatalf("a reply after a round not put back made one (rounds %v)", e.rounds())
	}
}

// A put-back writes only a file of the subject's that the reply's tools wrote and that still holds what they
// wrote: a change made after it (the person's, or a later reply's) stays, and is said.
func TestAPutBackLeavesALaterChangeAlone(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	vmcRepaint(t, proj, vmcBlue, 300)
	blue, _ := os.ReadFile(filepath.Join(proj, "art", "poster.png"))
	r1, err := l.Snap(context.Background(), VMCSnapOpts{Asked: VMCAsked{Words: "blue"}})
	if err != nil {
		t.Fatal(err)
	}
	wrote := map[string]string{"art/poster.png": bytesSum(blue)}
	vmcRepaint(t, proj, color.NRGBA{R: 30, G: 160, B: 40, A: 255}, 600)
	later, _ := os.ReadFile(filepath.Join(proj, "art", "poster.png"))
	res, err := vmcChatPutBack(context.Background(), l, r1, 0, wrote)
	if err != nil || len(res.Written) != 0 || len(res.Left) != 1 || res.Left[0] != (vmcChatLeftFile{Path: "art/poster.png", Why: vmcChatLeftChanged}) {
		t.Fatalf("a put-back over a later change: %+v, %v", res, err)
	}
	if now, _ := os.ReadFile(filepath.Join(proj, "art", "poster.png")); !bytes.Equal(now, later) {
		t.Fatal("the later change was written over")
	}
	// Written by someone else than the reply: left, and said.
	if res, err := vmcChatPutBack(context.Background(), l, r1, 0, map[string]string{}); err != nil || len(res.Written) != 0 ||
		len(res.Left) != 1 || res.Left[0].Why != vmcChatLeftNotWritten {
		t.Fatalf("a put-back of what the reply didn't write: %+v, %v", res, err)
	}
	// Put back while it holds what the reply wrote: written, once.
	if err := os.WriteFile(filepath.Join(proj, "art", "poster.png"), blue, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = vmcChatPutBack(context.Background(), l, r1, 0, wrote)
	want, _ := os.ReadFile(filepath.Join(l.StateDir(0), "art", "poster.png"))
	if err != nil || len(res.Written) != 1 || res.Written[0] != (vmcChatFileSum{Path: "art/poster.png", Sum: bytesSum(want)}) || len(res.Left) != 0 {
		t.Fatalf("a put-back: %+v, %v", res, err)
	}
	if now, _ := os.ReadFile(filepath.Join(proj, "art", "poster.png")); !bytes.Equal(now, want) {
		t.Fatal("the picture wasn't put back")
	}
}

// Two replies in a row: the second's snap waits for the first's, and vmcWaitSnap waits for both; meanwhile
// the state says which reply's snap runs.
func TestTwoRepliesInARowSnapOneAfterTheOther(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true})
	e.wait()

	release := make(chan struct{})
	var mu sync.Mutex
	kept := 0
	old := vmcSnapHook
	t.Cleanup(func() { vmcSnapHook = old })
	vmcSnapHook = func(stage string) {
		if stage != "kept" {
			return
		}
		mu.Lock()
		kept++
		first := kept == 1
		mu.Unlock()
		if first {
			<-release
		}
	}
	keptNow := func() int { mu.Lock(); defer mu.Unlock(); return kept }

	vmcRepaint(t, e.folder, vmcBlue, 300)
	e.o.mu.Lock()
	e.o.reply = "first"
	e.o.mu.Unlock()
	g1, err := e.a.gens.Start(chatReq{SessionID: e.id, Message: "first change", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, e.a, g1)
	// Queued as the reply was saved: the moment anyone can see it finished, its snap is waited for.
	if vmcWaitSnap(e.id, 0) {
		t.Fatal("the reply was saved finished before its snap was queued")
	}
	for end := time.Now().Add(10 * time.Second); keptNow() == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
	}
	if keptNow() != 1 {
		t.Fatal("the first reply's snap never started")
	}
	first := len(e.chat().Messages) - 1
	if v := e.view(); !v.Snapping || v.SnapFor != first {
		t.Fatalf("while the first snap runs: snapping %v for %d (want %d)", v.Snapping, v.SnapFor, first)
	}

	vmcTestPicture(t, filepath.Join(e.folder, "art", "poster.png"), 1500, 1000, vmcRed, 1100, 700)
	e.o.mu.Lock()
	e.o.reply = "second"
	e.o.mu.Unlock()
	g2, err := e.a.gens.Start(chatReq{SessionID: e.id, Message: "second change", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, e.a, g2)
	time.Sleep(300 * time.Millisecond)
	if keptNow() != 1 || vmcWaitSnap(e.id, 100*time.Millisecond) {
		t.Fatalf("the second reply's snap didn't wait for the first's (%d kept)", keptNow())
	}
	close(release)
	e.wait()
	s := e.chat()
	l := e.ledger()
	r1, _ := l.Round(1)
	r2, _ := l.Round(2)
	if keptNow() != 2 || s.Messages[first].VMCRound != 1 || s.Messages[len(s.Messages)-1].VMCRound != 2 ||
		r1.Asked.Words != "first change" || r2.Asked.Words != "second change" || r2.Base != 1 {
		t.Fatalf("after both: kept %d, rounds on the replies %d and %d, asked %q and %q",
			keptNow(), s.Messages[first].VMCRound, s.Messages[len(s.Messages)-1].VMCRound, r1.Asked.Words, r2.Asked.Words)
	}
}

// A chat without the switch: nothing in its folder, no job, no event, and its saved messages hold nothing of
// the visual memory (the chat tests that pin what's sent pass untouched).
func TestAChatWithoutItsVisualMemoryIsLeftAlone(t *testing.T) {
	e := newVMCSnapEnv(t)
	vmcRepaint(t, e.folder, vmcBlue, 300)
	s := e.send("make it blue", "ok")
	if fileExists(filepath.Join(e.folder, ".vmc")) || vmcChatQueueFor(e.id, false) != nil || !vmcWaitSnap(e.id, 0) {
		t.Fatal("a chat with its visual memory off got one")
	}
	raw, err := os.ReadFile(e.a.sessions.path(e.id))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(`"vmc`)) || s.VMC != nil {
		t.Fatalf("the chat's file holds the visual memory:\n%s", raw)
	}
	// Switched on and off again, the chat keeps its switch (off) and still nothing happens.
	e.set(map[string]any{"on": false})
	vmcRepaint(t, e.folder, vmcRed, 600)
	e.send("and red", "ok")
	if fileExists(filepath.Join(e.folder, ".vmc")) || vmcChatQueueFor(e.id, false) != nil {
		t.Fatal("a switch never turned on made a visual memory, or queued a job")
	}
}

// The file route serves a round's pictures (views/, changes/), the brief's and the targets', pictures
// only, sandboxed, and nothing else in the ledger: no state, no JSON, nothing hidden or through a link.
// A target is pinned from a picture sent as the body.
func TestAChatsVisualMemoryServesOnlyItsPictures(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true})
	e.wait()
	get := func(p string) (int, string) {
		t.Helper()
		res, err := http.Get(e.srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		return res.StatusCode, res.Header.Get("Content-Type")
	}
	base := "/api/sessions/" + e.id + "/vmc/file/"
	if code, ct := get(base + "0/views/picture.clay.png"); code != 200 || ct != "image/png" {
		t.Fatalf("round 0's picture: %d %s", code, ct)
	}
	l := e.ledger()
	// What isn't a picture of the ledger's, or isn't where pictures are, isn't served.
	os.WriteFile(filepath.Join(l.ViewsDir(0), "fake.clay.png"), []byte("not a picture at all"), 0o644)
	os.WriteFile(filepath.Join(l.ViewsDir(0), "x.blend"), []byte("BLENDER-v300"), 0o644)
	outside := filepath.Join(t.TempDir(), "outside.png")
	vmcTestPicture(t, outside, 40, 40, vmcBlue, 0, 0)
	if err := os.Symlink(outside, filepath.Join(l.ViewsDir(0), "linked.clay.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(l.ViewPath(0, "picture", "clay"), filepath.Join(l.ViewsDir(0), "inner.clay.png")); err != nil {
		t.Fatal(err) // a link that stays inside the ledger isn't followed either
	}
	for _, p := range []string{"0/state/art/poster.png", "0/views/x.blend", "0/views/fake.clay.png", "0/views/linked.clay.png", "0/views/inner.clay.png",
		"0/views/.hidden.png", "0/facts.json", "0/entry.json", "brief/brief.md", "brief/vmc.json", "0/views/%2e%2e%2f%2e%2e%2fvmc.json",
		"0/views/..%2f..%2fsettled.json", "targets/..%2fvmc.json", "x/views/picture.clay.png", "-1/views/picture.clay.png", "9/views/picture.clay.png"} {
		if code, _ := get(base + p); code == 200 {
			t.Errorf("%s was served", p)
		}
	}
	// The brief's pictures, once it has some.
	vmcTestPicture(t, l.BriefPicture(1), 64, 64, vmcRed, 0, 0)
	if code, ct := get(base + "brief/brief-1.png"); code != 200 || ct != "image/png" {
		t.Fatalf("the brief's picture: %d %s", code, ct)
	}
	if v := e.view(); v.Brief != base+"brief/brief-1.png" {
		t.Fatalf("GET's brief: %q", v.Brief)
	}

	// A target: the picture is the body.
	target := pngOf(t, cutout(120, 80))
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/sessions/"+e.id+"/vmc/target?view=picture&name=front%20photo.png", bytes.NewReader(target))
	req.Header.Set("X-Chimera", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	var v vmcChatView
	if res.StatusCode != 200 || json.Unmarshal(b, &v) != nil || len(v.Targets) != 1 || v.Targets[0].View != "picture" {
		t.Fatalf("a target sent: %d %s", res.StatusCode, b)
	}
	if code, ct := get(v.Targets[0].Image); code != 200 || ct != "image/png" || !strings.HasSuffix(v.Targets[0].Image, "/targets/front-photo.png") {
		t.Fatalf("the target's picture %s: %d %s", v.Targets[0].Image, code, ct)
	}
	if t0, ok := e.ledger().TargetFor("picture"); !ok || t0.Image != "targets/front-photo.png" {
		t.Fatalf("the ledger's target: %+v", t0)
	}
	req, _ = http.NewRequest("POST", e.srv.URL+"/api/sessions/"+e.id+"/vmc/target?view=nowhere", bytes.NewReader(target))
	req.Header.Set("X-Chimera", "1")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 400 {
		t.Fatalf("a target for a view there isn't: %v %v", res.StatusCode, err)
	}
	req, _ = http.NewRequest("POST", e.srv.URL+"/api/sessions/"+e.id+"/vmc/target?view=picture", strings.NewReader("<html>no picture</html>"))
	req.Header.Set("X-Chimera", "1")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 400 {
		t.Fatalf("a target that isn't a picture: %v %v", res.StatusCode, err)
	}
}

// The routes need their chat (404 otherwise) and, for a write, X-Chimera (the app's guard). A chat from
// before notes is updated before its visual memory is switched on. A snap asked for by hand makes a round
// even when nothing changed when forced, and none when not.
func TestAChatsVisualMemoryRoutes(t *testing.T) {
	e := newVMCSnapEnv(t)
	for _, p := range []string{"", "/snap", "/settle", "/unsettle", "/target"} {
		if code, _ := e.call("POST", "/api/sessions/nosuchchat/vmc"+p, map[string]any{"on": true, "part": "x"}); code != 404 && code != 409 {
			t.Errorf("POST vmc%s on a chat there isn't: %d", p, code)
		}
	}
	for _, p := range []string{"", "/events", "/file/0/views/picture.clay.png"} {
		if code, _ := e.call("GET", "/api/sessions/nosuchchat/vmc"+p, nil); code != 404 {
			t.Errorf("GET vmc%s on a chat there isn't: %d", p, code)
		}
	}
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/sessions/"+e.id+"/vmc", strings.NewReader(`{"on":true}`))
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 403 {
		t.Fatalf("a write without X-Chimera: %v %v", res.StatusCode, err)
	}
	phone := httptest.NewServer(e.a.phones.guard(e.a.handler())) // the phone listener: an unpaired phone gets nothing
	defer phone.Close()
	if res, err := http.Get(phone.URL + "/api/sessions/" + e.id + "/vmc"); err != nil || res.StatusCode != 401 {
		t.Fatalf("an unpaired phone asking for the visual memory: %v %v", res.StatusCode, err)
	}
	if code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc/snap", map[string]any{"force": true}); code != 409 || !strings.Contains(string(b), "turn it on first") {
		t.Fatalf("a snap by hand with the switch off: %d %s", code, b)
	}

	old := oldChat(t, e.a, "qwen3:14b")
	if code, b := e.call("POST", "/api/sessions/"+old+"/vmc", map[string]any{"on": true}); code != 409 || !strings.Contains(string(b), "Update this chat first") {
		t.Fatalf("a chat from before notes switched on: %d %s", code, b)
	}
	if code, b := e.call("GET", "/api/sessions/"+old+"/vmc", nil); code != 200 || !strings.Contains(string(b), `"old":true`) {
		t.Fatalf("GET of a chat from before notes: %d %s", code, b)
	}

	e.set(map[string]any{"on": true})
	e.wait()
	snap := func(force bool) vmcChatRound {
		t.Helper()
		code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc/snap", map[string]any{"force": force})
		var r vmcChatRound
		if code != 200 || json.Unmarshal(b, &r) != nil || r.Fresh == nil {
			t.Fatalf("a snap by hand: %d %s", code, b)
		}
		return r
	}
	if r := snap(false); *r.Fresh || r.Round != 0 {
		t.Fatalf("an unforced snap with nothing changed: %+v", r)
	}
	if r := snap(true); !*r.Fresh || r.Round != 1 || r.Views["picture"] == "" {
		t.Fatalf("a forced snap: %+v", r)
	}
	if got := e.rounds(); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("rounds %v", got)
	}
}

// A chat with no folder gets one when its switch goes on, as attachments make one; deleting a chat deletes
// nothing in its folder, its visual memory included.
func TestAChatsVisualMemoryFolderIsThePersons(t *testing.T) {
	e := newVMCSnapEnv(t)
	bare, err := e.a.gens.Start(chatReq{Message: "a chat with no folder", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, e.a, bare)
	code, b := e.call("POST", "/api/sessions/"+bare.sessionID+"/vmc", map[string]any{"on": true})
	var v vmcChatView
	if code != 200 || json.Unmarshal(b, &v) != nil || v.Folder == "" || !strings.Contains(v.Folder, filepath.Join("Documents", "Chimera")) {
		t.Fatalf("switched on with no folder: %d %s", code, b)
	}
	if !vmcWaitSnap(bare.sessionID, 30*time.Second) {
		t.Fatal("still busy")
	}
	if s, _ := e.a.sessions.Get(bare.sessionID); s.Folder != v.Folder || s.VMC == nil || !s.VMC.On {
		t.Fatalf("the chat keeps %q and %+v", s.Folder, s.VMC)
	}
	code, b = e.call("GET", "/api/sessions/"+bare.sessionID+"/vmc", nil)
	if code != 200 || json.Unmarshal(b, &v) != nil || !v.Waiting || v.Subject != "" {
		t.Fatalf("with nothing to picture it waits: %d %s", code, b)
	}
	// A reply that leaves something to picture in its folder (as an engine's write_file would): picked, and
	// round 0 made of it.
	vmcTestPicture(t, filepath.Join(v.Folder, "drawing.png"), 300, 200, vmcBlue, 10, 10)
	next, err := e.a.gens.Start(chatReq{SessionID: bare.sessionID, Message: "draw something", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, e.a, next)
	if !vmcWaitSnap(bare.sessionID, 30*time.Second) {
		t.Fatal("still busy")
	}
	code, b = e.call("GET", "/api/sessions/"+bare.sessionID+"/vmc", nil)
	if code != 200 || json.Unmarshal(b, &v) != nil || v.Waiting || v.Subject != "drawing.png" || v.Round != 0 || len(v.Rounds) != 1 {
		t.Fatalf("after a reply left a picture: %d %s", code, b)
	}

	e.set(map[string]any{"on": true})
	e.wait()
	if code, _ := e.call("DELETE", "/api/sessions/"+e.id, nil); code != 200 {
		t.Fatalf("deleting the chat: %d", code)
	}
	if !fileExists(filepath.Join(e.folder, ".vmc", "vmc.json")) || !fileExists(filepath.Join(e.folder, "art", "poster.png")) {
		t.Fatal("deleting a chat took something from its folder")
	}
}

// Settling and unsettling a part by hand through the routes (vmc_settle.go settles; a picture has no parts,
// so round 0's facts are given one here).
func TestAChatsVisualMemorySettlesAPartByHand(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true})
	e.wait()
	l := e.ledger()
	facts, err := l.Facts(0)
	if err != nil {
		t.Fatal(err)
	}
	facts.Parts = []VMCPart{{Name: "Poster_Frame", Type: "MESH", Rot: [4]float64{1, 0, 0, 0}, Scale: [3]float64{1, 1, 1},
		Box: [2][3]float64{{0, 0, 0}, {1, 0.1, 1.5}}, Dims: [3]float64{1, 0.1, 1.5}, Render: true}}
	if err := vmcWriteJSON(l.FactsPath(0), facts); err != nil {
		t.Fatal(err)
	}
	if v := e.view(); !slices.Equal(v.Parts, []string{"Poster_Frame"}) {
		t.Fatalf("GET's parts: %v", v.Parts)
	}
	code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc/settle", map[string]any{"part": "Poster_Frame", "why": "the frame is right"})
	if code != 200 && strings.Contains(string(b), "isn't built yet") {
		t.Skip("settling by hand isn't in this tree yet: " + string(b))
	}
	var v vmcChatView
	if code != 200 || json.Unmarshal(b, &v) != nil || len(v.Settled) != 1 || v.Settled[0].Part != "Poster_Frame" || v.Settled[0].By != "hand" {
		t.Fatalf("settled by hand: %d %s", code, b)
	}
	if code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc/settle", map[string]any{"part": "No_Such_Part"}); code != 400 {
		t.Fatalf("a part there isn't: %d %s", code, b)
	}
	if code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc/settle", map[string]any{}); code != 400 {
		t.Fatalf("no part: %d %s", code, b)
	}
	code, b = e.call("POST", "/api/sessions/"+e.id+"/vmc/unsettle", map[string]any{"part": "Poster_Frame"})
	if code != 200 || json.Unmarshal(b, &v) != nil || len(v.Settled) != 0 {
		t.Fatalf("unsettled: %d %s", code, b)
	}
}

// A chat whose replies hold a page keeps a visual memory of its newest page ("reply-page"): each reply's
// page is a round, rendered from the chat's own copy of it in .vmc/reply-page with the folder's files it
// loads. Needs real Chrome, and the page renderer.
func TestAReplyPageChatPicturesEachReplysPage(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	e := newVMCSnapEnv(t)
	logo := pngOf(t, cutout(80, 40))
	if err := os.MkdirAll(filepath.Join(e.folder, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.folder, "assets", "logo.png"), logo, 0o644); err != nil {
		t.Fatal(err)
	}
	page := func(title, colour string) string {
		return "Here's the page.\n\n```html\n<!doctype html><html><head><style>body{margin:0;background:" + colour + "}h1{font:48px sans-serif;margin:40px}</style></head>" +
			"<body><h1>" + title + "</h1><img src=\"assets/logo.png\" alt=\"logo\"></body></html>\n```"
	}
	s := e.send("make me a landing page for a bakery", page("Fresh bread", "#f4efe6"))
	if v := e.view(); !slices.Contains(v.Subjects, vmcChatReplyPage) || v.SubjectKinds[vmcChatReplyPage] != "page" {
		t.Fatalf("a chat with a page in a reply: %+v", v.Subjects)
	}
	code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc", map[string]any{"on": true, "subject": vmcChatReplyPage})
	if code != 200 {
		t.Fatalf("switched on for the reply's page: %d %s", code, b)
	}
	e.wait()
	v := e.view()
	if v.Error != "" && strings.Contains(v.Error, "aren't built yet") {
		t.Skip("the page renderer isn't in this tree yet: " + v.Error)
	}
	if v.Subject != vmcChatReplyPage || v.Kind != "page" || v.Dir != ".vmc/ledger" || v.Round != 0 || v.Error != "" {
		t.Fatalf("round 0 of the reply's page: %+v", v)
	}
	copyDir := filepath.Join(e.folder, ".vmc", "reply-page")
	if b, _ := os.ReadFile(filepath.Join(copyDir, "index.html")); !strings.Contains(string(b), "Fresh bread") {
		t.Fatalf("the page kept: %s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(copyDir, "assets", "logo.png")); !bytes.Equal(b, logo) {
		t.Fatal("the picture the page loads wasn't kept beside it")
	}
	s = e.send("make the heading say Warm bread", page("Warm bread", "#f4efe6"))
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 1 {
		t.Fatalf("the second page's round: %d", r.VMCRound)
	}
	l, err := OpenVMC(copyDir, filepath.Join(e.folder, ".vmc", "ledger"))
	if err != nil {
		t.Fatal(err)
	}
	r1, _ := l.Round(1)
	if r1.Asked.Words != "make the heading say Warm bread" || !fileExists(l.ViewPath(1, l.Rig.Main, "clay")) {
		t.Fatalf("round 1: %+v", r1)
	}
	s = e.send("thanks", "Glad you like it.")
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 0 || !slices.Equal(l.Rounds(), []int{0, 1}) {
		t.Fatalf("a reply with no page made round %d (rounds %v)", r.VMCRound, l.Rounds())
	}
}

// A reply's note is its last closed block fenced as vmc.
func TestAReplysVMCNoteIsItsLastVMCBlock(t *testing.T) {
	for _, c := range []struct{ reply, want string }{
		{"no note", ""},
		{"Done.\n\n```vmc\nBoom: shorter\n```", "Boom: shorter"},
		{"```vmc\nfirst\n```\n\ntext\n\n~~~vmc\nsecond\nand more\n~~~", "second\nand more"},
		{"```VMC  \nupper case\n```", "upper case"},
		{"```vmc\nclosed\n```\n\n```vmc\nleft open, cut off", "closed"},
		{"```python\nprint(1)\n```", ""},
		{"    ```vmc\n    indented four: text\n    ```", ""},
		{"````vmc\n```inner```\n````", "```inner```"},
	} {
		if got := vmcNoteIn(c.reply); got != c.want {
			t.Errorf("vmcNoteIn(%q) = %q, want %q", c.reply, got, c.want)
		}
	}
}

// A reply's page is put together with the reply's own scripts and styles as the chat's preview shows it
// (bundledPage): by the file named above a block, by a first line naming it, or the one script the page
// loads with the one the reply has. Another site's script stays as it is.
func TestAReplysPageIsPutTogetherAsThePreviewShowsIt(t *testing.T) {
	page := "<!doctype html><html><head><link rel=\"stylesheet\" href=\"css/style.css\">" +
		"<script src=\"https://cdn.example.com/three.js\"></script></head><body><canvas></canvas>" +
		"<script src=\"game.js?v=2\"></script><script type=\"module\" src=\"./ui.mjs\"></script></body></html>"
	reply := "Here's the game.\n\n```html\n" + page + "\n```\n\n**game.js**\n```js\nconst s = '</script>';\nstart();\n```\n\n" +
		"```css\n/* style.css */\nbody { margin: 0 }\n```\n\n```javascript\n// ui.mjs\nexport const ui = 1;\n```"
	got := vmcChatBundled(reply, page)
	for _, want := range []string{"<script>\nconst s = '<\\/script>';\nstart();\n</script>", "<style>\n/* style.css */\nbody { margin: 0 }\n</style>",
		"<script type=\"module\">\n// ui.mjs\nexport const ui = 1;\n</script>", "<script src=\"https://cdn.example.com/three.js\"></script>"} {
		if !strings.Contains(got, want) {
			t.Errorf("the page put together lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "game.js?v=2") || strings.Contains(got, "css/style.css") || strings.Contains(got, "ui.mjs\"") {
		t.Errorf("a script or style left loading from a file:\n%s", got)
	}
	// One script, one block of JavaScript with no name: that one.
	alone := "<!doctype html><html><body><script src=\"main.js\"></script></body></html>"
	if got := vmcChatBundled("```html\n"+alone+"\n```\n\n```js\nrun();\n```", alone); !strings.Contains(got, "<script>\nrun();\n</script>") {
		t.Errorf("the one script: %s", got)
	}
	// A page loading nothing is as it is.
	plain := "<!doctype html><html><body><h1>Hi</h1></body></html>"
	if got := vmcChatBundled("```html\n"+plain+"\n```", plain); got != plain {
		t.Errorf("a page loading nothing changed: %s", got)
	}
}

// A reply page's copy keeps the folder's files it loads, laid out as in the folder: its tags', its CSS's
// and its scripts' addresses, and what a stylesheet or a .gltf names in turn. Never another site's, an
// absolute address, anything hidden, outside the folder or through a link out; a file it no longer loads
// goes from the copy.
func TestAReplyPageKeepsTheFilesItLoads(t *testing.T) {
	folder := t.TempDir()
	write := func(rel, data string) {
		t.Helper()
		p := filepath.Join(folder, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("assets/logo.png", "logo")
	write("css/site.css", "body { background: url('../img/bg.png') }")
	write("img/bg.png", "bg")
	write("models/hero.gltf", `{"buffers":[{"uri":"hero.bin"}],"images":[{"uri":"tex/skin.png"}]}`)
	write("models/hero.bin", "bin")
	write("models/tex/skin.png", "skin")
	write("characters/knight.glb", "glb")
	write("sounds/hit one.mp3", "mp3")
	write(".secret/key.png", "hidden")
	write("unused.png", "unused")
	outside := filepath.Join(t.TempDir(), "outside.png")
	os.WriteFile(outside, []byte("outside"), 0o644)
	if err := os.Symlink(outside, filepath.Join(folder, "assets", "linked.png")); err != nil {
		t.Fatal(err)
	}
	page := `<!doctype html><html><head><link rel="stylesheet" href="css/site.css"></head><body>
<img src="assets/logo.png"><img src="assets/linked.png"><img src=".secret/key.png"><img src="/etc/passwd">
<img src="https://example.com/a.png"><img src="data:image/png;base64,AAAA"><img src="../outside.png">
<script>const hero = "models/hero.gltf", knight = 'characters/knight.glb?v=3', hit = "sounds/hit%20one.mp3", gone = "nothing/here.png";</script>
</body></html>`
	var got []string
	for _, a := range vmcChatAssets(folder, page) {
		got = append(got, a.rel)
	}
	want := []string{"css/site.css", "img/bg.png", "assets/logo.png", "models/hero.gltf", "models/hero.bin", "models/tex/skin.png", "characters/knight.glb", "sounds/hit one.mp3"}
	if !slices.Equal(got, want) {
		t.Fatalf("the files the page loads:\n got %v\nwant %v", got, want)
	}

	copyDir := filepath.Join(folder, ".vmc", "reply-page")
	if err := vmcChatWritePage(folder, copyDir, page); err != nil {
		t.Fatal(err)
	}
	for _, rel := range append(want, "index.html") {
		if !fileExists(filepath.Join(copyDir, filepath.FromSlash(rel))) {
			t.Errorf("%s wasn't kept", rel)
		}
	}
	for _, rel := range []string{"unused.png", "assets/linked.png", ".secret/key.png"} {
		if fileExists(filepath.Join(copyDir, filepath.FromSlash(rel))) {
			t.Errorf("%s was kept", rel)
		}
	}
	// The next page loads less: what it doesn't load goes, and the folders left empty.
	if err := vmcChatWritePage(folder, copyDir, `<!doctype html><html><body><img src="assets/logo.png"></body></html>`); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(copyDir, "models")) || fileExists(filepath.Join(copyDir, "css", "site.css")) || !fileExists(filepath.Join(copyDir, "assets", "logo.png")) {
		t.Fatal("the copy kept what the page no longer loads")
	}
}

// What can be a chat's subject: the files of its folder that can be one, newest first, and "reply-page"
// when a reply holds a whole page; hidden folders, script runs and turntables left out. With none chosen,
// the newest of the likeliest kind: what a chat works on before a 3D model, a 3D model before a picture.
func TestAChatsVisualMemoryListsAndPicksItsSubject(t *testing.T) {
	folder := t.TempDir()
	at := time.Now().Add(-time.Hour)
	write := func(rel, data string, age time.Duration) {
		t.Helper()
		p := filepath.Join(folder, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, at.Add(-age), at.Add(-age))
	}
	write("scene.blend", "BLENDER", 50*time.Minute)
	write("build.py", "import bpy\nbpy.ops.mesh.primitive_cube_add()\n", 40*time.Minute)
	write("notes.py", "print('no Blender here')\n", 30*time.Minute)
	write("site/index.html", "<!doctype html><title>x</title>", 20*time.Minute)
	write("assets/crate.glb", "glTF", 10*time.Minute)
	write("refs/photo.jpg", "jpeg", 5*time.Minute)
	write(".hidden/secret.png", "x", 0)
	write("runs/3/render.png", "x", 0)
	write("crate-turntable/f00.png", "x", 0)
	write(".vmc/rounds/0000/views/picture.clay.png", "x", 0)
	sess := &Session{Folder: folder, Messages: []SessionMessage{
		{Role: "user", Content: "a page", At: at.Add(-45 * time.Minute)},
		{Role: "assistant", Content: "```html\n<!doctype html><html><body>hi</body></html>\n```", At: at.Add(-45 * time.Minute)},
	}}
	var paths []string
	for _, s := range vmcChatSubjects(sess, true) {
		paths = append(paths, s.Path+":"+s.Kind)
	}
	want := []string{"refs/photo.jpg:picture", "assets/crate.glb:glb", "site/index.html:page", "build.py:script", vmcChatReplyPage + ":page", "scene.blend:blend"}
	if !slices.Equal(paths, want) {
		t.Fatalf("subjects:\n got %v\nwant %v", paths, want)
	}
	if got := vmcChatPick(vmcChatSubjects(sess, true)); got != "site/index.html" {
		t.Fatalf("picked %q", got)
	}
	for _, c := range []struct {
		subjects []vmcChatSubject
		want     string
	}{
		{nil, ""},
		{[]vmcChatSubject{{Path: "a.png", Kind: "picture", At: at}, {Path: "b.glb", Kind: "glb", At: at.Add(-time.Hour)}}, "b.glb"},
		{[]vmcChatSubject{{Path: "a.png", Kind: "picture", At: at}, {Path: "b.png", Kind: "picture", At: at.Add(time.Minute)}}, "b.png"},
		{[]vmcChatSubject{{Path: vmcChatReplyPage, Kind: "page", At: at}, {Path: "old.html", Kind: "page", At: at.Add(-time.Minute)}}, vmcChatReplyPage},
	} {
		if got := vmcChatPick(c.subjects); got != c.want {
			t.Errorf("vmcChatPick(%v) = %q, want %q", c.subjects, got, c.want)
		}
	}
}

// A reply's round answers the person's own message before it: their words alone, and past Chimera's own
// message (after it made characters) to the request before that.
func TestARoundIsAskedInThePersonsOwnWords(t *testing.T) {
	msgs := []SessionMessage{
		{Role: "user", Content: "make a duel game with a knight"},
		{Role: "assistant", Content: "```chimera-characters\n[]\n```"},
		{Role: "user", By: byChimera, Content: "Chimera made the characters."},
		{Role: "assistant", Content: "the game"},
	}
	if got := vmcChatAsked(msgs, 3); got != "make a duel game with a knight" {
		t.Fatalf("asked %q", got)
	}
	if got := vmcChatAsked(msgs, 1); got != "make a duel game with a knight" || vmcChatAsked(msgs, 0) != "" {
		t.Fatalf("asked %q", got)
	}
}

// A message sent while a snap ran, its chat saved from what was read before, drops the round the snap saved
// on its reply (vmc_round): the chat's next job puts it back.
func TestARoundDroppedByAnOlderSaveOfTheChatIsPutBack(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true})
	e.wait()
	stale := e.chat() // read before the snap, as a message started meanwhile reads it
	vmcRepaint(t, e.folder, vmcBlue, 300)
	s := e.send("make it blue", "ok")
	ri := len(s.Messages) - 1
	if s.Messages[ri].VMCRound != 1 {
		t.Fatalf("round %d", s.Messages[ri].VMCRound)
	}
	stale.Messages = append(stale.Messages, s.Messages[len(stale.Messages):]...)
	stale.Messages[ri].VMCRound = 0
	stale.VMC.Round = 0
	if err := e.a.sessions.Save(stale); err != nil {
		t.Fatal(err)
	}
	s = e.send("thanks", "ok") // a job, whatever it finds
	if s.Messages[ri].VMCRound != 1 || s.VMC.Round != 1 {
		t.Fatalf("after the next job the reply keeps round %d, the chat %d", s.Messages[ri].VMCRound, s.VMC.Round)
	}
}

// A snap that fails says why on the reply's line (and to the page); the chat goes on, and the next reply
// that can be pictured is.
func TestAFailedSnapSaysWhyOnTheReply(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true})
	e.wait()
	evs := e.events()
	picture := filepath.Join(e.folder, "art", "poster.png")
	saved, _ := os.ReadFile(picture)
	if err := os.Remove(picture); err != nil {
		t.Fatal(err)
	}
	s := e.send("tidy the folder", "I removed the picture.")
	r := s.Messages[len(s.Messages)-1]
	if r.VMCRound != 0 || !strings.Contains(r.Note, "The visual memory couldn't picture what this reply changed: Couldn't keep art/poster.png") {
		t.Fatalf("the reply's line: %q (round %d)", r.Note, r.VMCRound)
	}
	ev, _ := evs.until(t, 0, "the failure", func(ev vmcChatEvent) bool { return ev.Type == "vmc" && ev.Message == len(s.Messages)-1 })
	if ev.Error == "" || ev.Fresh || ev.Round != 0 || !strings.Contains(ev.Note, "couldn't picture") {
		t.Fatalf("the failure's event: %+v", ev)
	}
	if v := e.view(); !strings.Contains(v.Error, "couldn't keep art/poster.png") || v.Snapping {
		t.Fatalf("GET after a failed snap: %+v", v)
	}
	if err := os.WriteFile(picture, saved, 0o644); err != nil {
		t.Fatal(err)
	}
	vmcRepaint(t, e.folder, vmcBlue, 300)
	s = e.send("put it back, blue", "ok")
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 1 || e.view().Error != "" {
		t.Fatalf("the next reply: round %d, error %q", r.VMCRound, e.view().Error)
	}
}

// A target sent to the chat keeps its own name when it has a picture's, else is named after its view with
// its kind: by its bytes, else by the type it was sent as (a HEIC or a TIFF isn't told by its bytes).
func TestATargetSentToAChatIsNamedByWhatItIs(t *testing.T) {
	png := pngOf(t, cutout(8, 8))
	for _, c := range []struct {
		name, sentAs string
		data         []byte
		want         string
	}{
		{"front photo.png", "", png, "front-photo.png"},
		{"", "image/png", png, "target-front.png"},
		{"", "image/heic", []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c', 0, 0, 0, 0}, "target-front.heic"},
		{"", "image/tiff; charset=binary", []byte("II*\x00...."), "target-front.tif"},
		{"notes.txt", "", []byte{0xff, 0xd8, 0xff, 0xe0, 0, 0x10, 'J', 'F', 'I', 'F'}, "target-front.jpg"},
		{"../../etc/x.webp", "", png, "x.webp"},
	} {
		if got := vmcChatTargetName("front", c.name, c.sentAs, c.data); got != c.want {
			t.Errorf("vmcChatTargetName(%q, %q) = %q, want %q", c.name, c.sentAs, got, c.want)
		}
	}
}

// A round stays with the reply that made it: a reply written in its place since (its message changed), even in
// the same words, isn't given it.
func TestARoundStaysWithTheReplyThatMadeIt(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true})
	e.wait()
	vmcRepaint(t, e.folder, vmcBlue, 300)
	s := e.send("make it blue", "ok")
	ri := len(s.Messages) - 1
	if s.Messages[ri].VMCRound != 1 {
		t.Fatalf("round %d", s.Messages[ri].VMCRound)
	}
	two := ri - 1
	gen, err := e.a.gens.Start(chatReq{SessionID: e.id, Message: "make it green", Model: "qwen3:14b", Here: true, EditAt: &two})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, e.a, gen)
	e.wait()
	s = e.send("thanks", "ok") // another job, which puts back rounds an older save dropped
	if s.Messages[ri].Content != "ok" || s.Messages[ri].VMCRound != 0 {
		t.Fatalf("the reply written in place of round 1's keeps round %d", s.Messages[ri].VMCRound)
	}
}

// A snap stopped because Chimera is quitting isn't a failure to put on the reply, and a reply that ends after
// it's begun quitting isn't pictured.
func TestQuittingChimeraIsntAFailedSnap(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true})
	e.wait()
	unlock, err := vmcLock(context.Background(), filepath.Join(e.folder, ".vmc")) // a snap from a terminal, say
	if err != nil {
		t.Fatal(err)
	}
	vmcRepaint(t, e.folder, vmcBlue, 300)
	e.o.mu.Lock()
	e.o.reply = "ok"
	e.o.mu.Unlock()
	gen, err := e.a.gens.Start(chatReq{SessionID: e.id, Message: "make it blue", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, e.a, gen)
	time.Sleep(300 * time.Millisecond) // its snap waits for the lock
	e.a.Quit()
	e.wait()
	unlock()
	s := e.chat()
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 0 || strings.Contains(r.Note, "couldn't picture") {
		t.Fatalf("a snap stopped by quitting: round %d, %q", r.VMCRound, r.Note)
	}
	vmcRepaint(t, e.folder, vmcRed, 900)
	s = e.send("make it red", "ok")
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 0 || r.Note != "" || !slices.Equal(e.rounds(), []int{0}) {
		t.Fatalf("a reply after quitting: round %d, %q, rounds %v", r.VMCRound, r.Note, e.rounds())
	}
}

// The ratchet's put-back in a chat whose subject is a page writes back only the page's own files that the
// reply's tools wrote: the page and the stylesheet it loads, as the round kept had them. Not a data file the
// reply wrote that the page doesn't load (the person asked for it), not the person's own notes they changed
// meanwhile, and never deletes a file the round added (a picture the rejected page loads): it stays, and the
// reply's line names every file put back and every one left. Needs real Chrome.
func TestTheRatchetPutsBackOnlyThePagesOwnFiles(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	old := vmcRatchetFor
	t.Cleanup(func() { vmcRatchetFor = old })
	vmcRatchetFor = func(rounds []VMCRound, cur *VMCRound) {
		cur.Rejected = strings.Contains(cur.Asked.Words, "worse")
		cur.Best = !cur.Rejected
	}
	e := newVMCSnapEnv(t)
	write := func(rel, data string) {
		t.Helper()
		p := filepath.Join(e.folder, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(e.folder, filepath.FromSlash(rel)))
		return string(b)
	}
	page1 := `<!doctype html><html><head><link rel="stylesheet" href="style.css"></head><body><h1>Shop</h1></body></html>`
	write("index.html", page1)
	write("style.css", "h1 { color: #222 }")
	write("CHIMERA.md", "My notes, version 1.\n")
	write("prices.json", `{"price": 10}`)
	e.set(map[string]any{"on": true, "subject": "index.html", "ratchet": true})
	e.wait()
	if v := e.view(); v.Round != 0 || v.Kind != "page" {
		t.Fatalf("round 0: %+v", v)
	}
	// Meanwhile the person changes their own notes; the reply writes the page (now with a picture of its
	// own), its stylesheet, the picture, and the price the person asked for.
	write("CHIMERA.md", "My notes, version 2: mine.\n")
	page2 := `<!doctype html><html><head><link rel="stylesheet" href="style.css"></head><body style="background:#000"><h1>Shop</h1><img src="img/new.png"></body></html>`
	s := e.sendWrote("make it worse, and set the price to 12", map[string][]byte{
		"index.html": []byte(page2), "style.css": []byte("h1 { color: #f00 }"), "prices.json": []byte(`{"price": 12}`),
		"img/new.png": pngOf(t, flat(40, 40, color.NRGBA{200, 30, 30, 255})),
	})
	r := s.Messages[len(s.Messages)-1]
	if r1, _ := OpenVMC(e.folder, ""); !slices.Equal(r1.Rounds(), []int{0, 1}) {
		t.Fatalf("rounds %v", r1.Rounds())
	}
	if got := read("index.html"); got != page1 {
		t.Errorf("the page wasn't put back: %s", got)
	}
	if got := read("style.css"); got != "h1 { color: #222 }" {
		t.Errorf("the stylesheet it loads wasn't put back: %s", got)
	}
	if got := read("prices.json"); got != `{"price": 12}` {
		t.Errorf("a data file the page doesn't load was put back: %s", got)
	}
	if got := read("CHIMERA.md"); got != "My notes, version 2: mine.\n" {
		t.Errorf("the person's own notes were put back: %q", got)
	}
	if !fileExists(filepath.Join(e.folder, "img", "new.png")) {
		t.Error("a picture the round added was taken away")
	}
	want := "Chimera put index.html and style.css back as round 0 had them (round 1's versions are kept in the visual memory). It left img/new.png, which round 1 made (it wasn't there in round 0)."
	if !strings.HasSuffix(r.Note, want) {
		t.Fatalf("the reply's line:\n%q\nwant it to end\n%q", r.Note, want)
	}
}

// A script's put-back writes only its Python sources the reply wrote: never the scene built from them
// (state.blend, which a person's own file of that name beside the script must not be written over with),
// nor a data file beside it, even one the reply's tools wrote.
func TestAScriptsPutBackWritesOnlyItsPythonSources(t *testing.T) {
	proj, ldir := t.TempDir(), t.TempDir()
	l := &VMCLedger{Project: proj, Dir: ldir, Rig: VMCRig{Kind: "script", Subject: "build.py"}}
	put := func(dir, rel, data string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for n, v := range []string{"1", "2"} {
		for _, f := range []string{"build.py", "lib/parts.py", "state.blend", "todo.txt"} {
			put(l.StateDir(n), f, f+" v"+v)
		}
	}
	for _, f := range []string{"build.py", "lib/parts.py", "todo.txt"} {
		put(proj, f, f+" v2")
	}
	put(proj, "state.blend", "the person's own scene")
	wrote := map[string]string{}
	for _, f := range []string{"build.py", "lib/parts.py", "todo.txt", "state.blend"} {
		b, _ := os.ReadFile(filepath.Join(proj, filepath.FromSlash(f)))
		wrote[f] = bytesSum(b)
	}
	res, err := vmcChatPutBack(context.Background(), l, VMCRound{N: 1, Base: 0, Rejected: true}, 0, wrote)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range res.Written {
		paths = append(paths, f.Path)
	}
	if !slices.Equal(paths, []string{"build.py", "lib/parts.py"}) || len(res.Left) != 0 {
		t.Fatalf("put back %v, left %+v", paths, res.Left)
	}
	for f, want := range map[string]string{"build.py": "build.py v1", "lib/parts.py": "lib/parts.py v1", "todo.txt": "todo.txt v2", "state.blend": "the person's own scene"} {
		if b, _ := os.ReadFile(filepath.Join(proj, filepath.FromSlash(f))); string(b) != want {
			t.Errorf("%s holds %q, want %q", f, b, want)
		}
	}
}

// "Picture it now" (a snap by hand, for changes the person made themselves) with the ratchet on: the round
// isn't judged by the ratchet, and nothing is put back, though it looks less like the target than the best.
func TestASnapByHandIsNeverPutBack(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true, "subject": "art/poster.png", "ratchet": true})
	e.wait()
	poster := filepath.Join(e.folder, "art", "poster.png")
	orig, _ := os.ReadFile(poster)
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/sessions/"+e.id+"/vmc/target?view=picture", bytes.NewReader(orig))
	req.Header.Set("X-Chimera", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("target: %v %v", err, res)
	}
	res.Body.Close()
	snap := func() vmcChatRound {
		t.Helper()
		code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc/snap", map[string]any{"force": true})
		var r vmcChatRound
		if code != 200 || json.Unmarshal(b, &r) != nil {
			t.Fatalf("snap: %d %s", code, b)
		}
		return r
	}
	snap()
	vmcRepaint(t, e.folder, vmcBlue, 900) // the person's own painting: further from the target
	mine, _ := os.ReadFile(poster)
	r2 := snap()
	if now, _ := os.ReadFile(poster); !bytes.Equal(now, mine) || r2.Rejected || r2.PutBack != nil {
		t.Fatalf("a snap by hand: rejected %v, put back %+v, the person's painting kept %v", r2.Rejected, r2.PutBack, bytes.Equal(now, mine))
	}
}

// The ratchet switched off while a reply's round is pictured: the round is judged by the switch as it is when
// the ratchet decides (VMCSnapOpts.RatchetNow), so it's kept, nothing is put back, and the reply's line says
// nothing of a round not kept.
func TestTheRatchetSwitchedOffAsARoundIsPicturedPutsNothingBack(t *testing.T) {
	old := vmcRatchetFor
	t.Cleanup(func() { vmcRatchetFor = old })
	vmcRatchetFor = func(rounds []VMCRound, cur *VMCRound) {
		cur.Rejected = strings.Contains(cur.Asked.Words, "worse")
		cur.Best = !cur.Rejected
	}
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true, "subject": "art/poster.png", "ratchet": true})
	e.wait()
	poster := filepath.Join(e.folder, "art", "poster.png")
	worse := vmcPosterBytes(t, vmcBlue, 300)
	if err := os.WriteFile(poster, worse, 0o644); err != nil {
		t.Fatal(err)
	}
	locked, rendered := make(chan struct{}), make(chan struct{})
	goOn, finish := make(chan struct{}), make(chan struct{})
	var once1, once2 sync.Once
	oldHook := vmcSnapHook
	t.Cleanup(func() { vmcSnapHook = oldHook })
	vmcSnapHook = func(stage string) {
		switch stage {
		case "locked":
			once1.Do(func() { close(locked); <-goOn })
		case "rendered":
			once2.Do(func() { close(rendered); <-finish })
		}
	}
	e.send0("make it worse", "ok")
	<-locked
	e.a.sessions.Update(e.id, func(s *Session) {
		s.Messages[len(s.Messages)-1].Rounds = []ToolRound{{Calls: []ToolCall{{Name: "write_file", File: "art/poster.png", Sum: bytesSum(worse)}}}}
	})
	close(goOn)
	<-rendered
	if v := e.set(map[string]any{"ratchet": false}); v.Ratchet {
		t.Fatal("the ratchet didn't go off")
	}
	close(finish)
	e.wait()
	s := e.chat()
	r := s.Messages[len(s.Messages)-1]
	if now, _ := os.ReadFile(poster); !bytes.Equal(now, worse) {
		t.Fatal("the change was put back after the ratchet was switched off")
	}
	if strings.Contains(r.Note, "put ") || strings.Contains(r.Note, "wasn't kept") {
		t.Fatalf("the reply's line: %q", r.Note)
	}
	l, err := OpenVMC(e.folder, ".vmc")
	if err != nil {
		t.Fatal(err)
	}
	if _, last, err := l.Last(); err != nil || last.N != 1 || last.Rejected {
		t.Fatalf("round %d, rejected %v (%v): the ratchet was off when the round was decided", last.N, last.Rejected, err)
	}
}

// send0 sends a message and waits for its reply to be saved, not for its snap.
func (e *vmcSnapEnv) send0(words, reply string) *generation {
	e.t.Helper()
	e.o.mu.Lock()
	e.o.reply = reply
	e.o.mu.Unlock()
	gen, err := e.a.gens.Start(chatReq{SessionID: e.id, Message: words, Model: "qwen3:14b", Here: true})
	if err != nil {
		e.t.Fatal(err)
	}
	waitSaved(e.t, e.a, gen)
	return gen
}

// holdSnap holds the chat's next snap as it begins (after it has kept the subject) until the release it gives
// is called, and gives a channel closed once it's held.
func holdSnap(t *testing.T) (held chan struct{}, release func()) {
	held = make(chan struct{})
	gate := make(chan struct{})
	var once, rel sync.Once
	old := vmcSnapHook
	vmcSnapHook = func(stage string) {
		if stage == "kept" {
			once.Do(func() { close(held); <-gate })
		}
	}
	release = func() { rel.Do(func() { close(gate) }) }
	t.Cleanup(func() { release(); vmcSnapHook = old })
	return held, release
}

// Two messages sent while the last reply's snap runs (from two windows, or one reopened): one is started,
// and waits for the snap; the other is refused at once, saying why, rather than both saved over each other.
func TestTwoMessagesSentWhileASnapRunsAreNeverSavedOverEachOther(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true, "subject": "art/poster.png"})
	e.wait()
	held, release := holdSnap(t)
	vmcRepaint(t, e.folder, vmcBlue, 300)
	e.send0("make it blue", "first")
	<-held
	type res struct {
		gen *generation
		err error
	}
	out := make(chan res, 2)
	for _, words := range []string{"from the phone", "from the Mac"} {
		go func(w string) {
			g, err := e.a.gens.Start(chatReq{SessionID: e.id, Message: w, Model: "qwen3:14b", Here: true})
			out <- res{g, err}
		}(words)
	}
	first := <-out // the one refused comes back at once, while the other waits for the snap
	if !errors.Is(first.err, errBriefBusy) {
		t.Fatalf("a second message while one waits: %v", first.err)
	}
	release()
	second := <-out
	if second.err != nil {
		t.Fatal(second.err)
	}
	waitSaved(t, e.a, second.gen)
	e.wait()
	n := 0
	for _, m := range e.chat().Messages {
		if m.Content == "from the phone" || m.Content == "from the Mac" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d of the two messages are in the chat, want the one started", n)
	}
}

// The person's switches changed while a message is being readied (its brief takes a while) stand: the
// message is saved over the chat as it is then, not over a copy read before.
func TestSwitchesChangedWhileAMessageIsReadiedStand(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true, "subject": "art/poster.png", "ratchet": true})
	e.wait()
	inBrief, release := make(chan struct{}), make(chan struct{})
	old := vmcBriefMake
	t.Cleanup(func() { vmcBriefMake = old })
	vmcBriefMake = func(l *VMCLedger, budget VMCBudget) (VMCBriefOut, error) {
		close(inBrief)
		<-release
		return old(l, budget)
	}
	e.o.mu.Lock()
	e.o.reply = "ok"
	e.o.mu.Unlock()
	type started struct {
		gen *generation
		err error
	}
	done := make(chan started, 1)
	go func() {
		g, err := e.a.gens.Start(chatReq{SessionID: e.id, Message: "make the box bigger", Model: "qwen3:14b", Here: true})
		done <- started{g, err}
	}()
	<-inBrief
	if v := e.set(map[string]any{"ratchet": false}); v.Ratchet {
		t.Fatal("the ratchet didn't go off")
	}
	if v := e.set(map[string]any{"on": false}); v.On {
		t.Fatal("the switch didn't go off")
	}
	close(release)
	st := <-done
	if st.err != nil {
		t.Fatal(st.err)
	}
	waitSaved(t, e.a, st.gen)
	e.wait()
	if s := e.chat(); s.VMC.On || s.VMC.Ratchet || s.Messages[len(s.Messages)-2].Content != "make the box bigger" {
		t.Fatalf("after the message: on %v, ratchet %v", s.VMC.On, s.VMC.Ratchet)
	}
}

// Stop while a message waits for the visual memory (up to a minute) ends it: it isn't sent, nothing of it is
// saved, and the next message can be sent.
func TestStopEndsAMessageWaitingForTheVisualMemory(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true, "subject": "art/poster.png"})
	e.wait()
	held, release := holdSnap(t)
	vmcRepaint(t, e.folder, vmcBlue, 300)
	e.send0("make it blue", "first")
	<-held
	before := len(e.chat().Messages)
	done := make(chan error, 1)
	go func() {
		_, err := e.a.gens.Start(chatReq{SessionID: e.id, Message: "never mind", Model: "qwen3:14b", Here: true})
		done <- err
	}()
	var code int
	var b []byte
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if code, b = e.call("POST", "/api/sessions/"+e.id+"/vmc/stop-waiting", map[string]any{}); code == 200 && strings.Contains(string(b), `"stopped":true`) {
			break
		}
	}
	if code != 200 || !strings.Contains(string(b), `"stopped":true`) {
		t.Fatalf("stop-waiting: %d %s", code, b)
	}
	select {
	case err := <-done:
		if !errors.Is(err, errBriefStopped) {
			t.Fatalf("the stopped message: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the message went on waiting after Stop")
	}
	if n := len(e.chat().Messages); n != before {
		t.Fatalf("the stopped message was saved: %d messages, %d before", n, before)
	}
	release()
	e.wait()
	if s := e.send("and now?", "ok"); s.Messages[len(s.Messages)-2].Content != "and now?" {
		t.Fatal("the next message wasn't sent")
	}
	if code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc/stop-waiting", map[string]any{}); code != 200 || !strings.Contains(string(b), `"stopped":false`) {
		t.Fatalf("stop-waiting with nothing waiting: %d %s", code, b)
	}
}

// A second chat on the same folder (the person points another chat at the same project) can't take the first
// one's visual memory: switched on, it's refused with words naming the chat it is; the first's goes on as it
// was. Once that chat is gone, the second can take it over.
func TestASecondChatOnTheSameFolderIsTurnedAway(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true, "subject": "art/poster.png"})
	e.wait()
	gen, err := e.a.gens.Start(chatReq{Message: "hello again", Model: "qwen3:14b", Here: true, Folder: e.folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, e.a, gen)
	b := gen.sessionID
	title := e.chat().Title
	for _, body := range []map[string]any{{"on": true}, {"on": true, "subject": "art/poster.png"}} {
		code, out := e.call("POST", "/api/sessions/"+b+"/vmc", body)
		if code != 409 || !strings.Contains(string(out), "another chat's") || !strings.Contains(string(out), title) {
			t.Fatalf("the second chat switched on %v: %d %s", body, code, out)
		}
	}
	if s, _ := e.a.sessions.Get(b); s.VMC != nil && s.VMC.On {
		t.Fatal("the second chat's switch went on")
	}
	if rec := vmcChatReadRecord(e.folder); rec.Chat != e.id {
		t.Fatalf("the folder's visual memory is %q's", rec.Chat)
	}
	vmcRepaint(t, e.folder, vmcBlue, 300)
	s := e.send("make it blue", "ok")
	if r := s.Messages[len(s.Messages)-1]; r.VMCRound != 1 || e.view().Error != "" {
		t.Fatalf("the first chat's reply: round %d, %q", r.VMCRound, r.Note)
	}
	// The first chat goes: the second takes its visual memory over, and goes on from it.
	if code, _ := e.call("DELETE", "/api/sessions/"+e.id, nil); code != 200 {
		t.Fatal("couldn't delete the first chat")
	}
	code, out := e.call("POST", "/api/sessions/"+b+"/vmc", map[string]any{"on": true, "subject": "art/poster.png"})
	if code != 200 {
		t.Fatalf("the second chat after the first went: %d %s", code, out)
	}
	if !vmcWaitSnap(b, 30*time.Second) {
		t.Fatal("still busy")
	}
	var v vmcChatView
	_, out = e.call("GET", "/api/sessions/"+b+"/vmc", nil)
	if json.Unmarshal(out, &v) != nil || v.Round != 1 || v.Error != "" || vmcChatReadRecord(e.folder).Chat != b {
		t.Fatalf("taken over: %s", out)
	}
}

// Switched on before the work exists, a chat's visual memory never picks a picture the person attached (a
// reference photo) by itself: it waits, and pictures the first work a reply leaves.
func TestAPictureThePersonAttachedIsntPickedByItself(t *testing.T) {
	e := newVMCSnapEnv(t)
	gen, err := e.a.gens.Start(chatReq{Message: "make me a poster like this", Model: "qwen3.8:27b", Here: true,
		Attachments: []chatAttachment{uploader(t, e.a)("reference.png", pngOf(t, flat(64, 48, color.NRGBA{30, 90, 200, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, e.a, gen)
	id := gen.sessionID
	s, _ := e.a.sessions.Get(id)
	if s.Folder == "" || !fileExists(filepath.Join(s.Folder, "reference.png")) {
		t.Fatalf("the attachment isn't in the chat's folder %q", s.Folder)
	}
	code, out := e.call("POST", "/api/sessions/"+id+"/vmc", map[string]any{"on": true})
	if code != 200 || !vmcWaitSnap(id, 30*time.Second) {
		t.Fatalf("switched on: %d %s", code, out)
	}
	var v vmcChatView
	if _, out = e.call("GET", "/api/sessions/"+id+"/vmc", nil); json.Unmarshal(out, &v) != nil || !v.Waiting || v.Subject != "" {
		t.Fatalf("with only a reference picture it waits: %s", out)
	}
	vmcTestPicture(t, filepath.Join(s.Folder, "poster.png"), 300, 200, vmcRed, 10, 10)
	next, err := e.a.gens.Start(chatReq{SessionID: id, Message: "go on", Model: "qwen3.8:27b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, e.a, next)
	if !vmcWaitSnap(id, 30*time.Second) {
		t.Fatal("still busy")
	}
	if _, out = e.call("GET", "/api/sessions/"+id+"/vmc", nil); json.Unmarshal(out, &v) != nil || v.Subject != "poster.png" || v.Round != 0 {
		t.Fatalf("the work a reply left: %s", out)
	}
}

// A subject Chimera picked by itself, with nothing but round 0, gives way to the work a reply leaves elsewhere
// in the folder (it was picked before the work was there): that's round 0 of a new visual memory, the old one
// kept aside. One the person chose stays.
func TestAPickedSubjectGivesWayToTheWorkARepliesLeave(t *testing.T) {
	e := newVMCSnapEnv(t)
	e.set(map[string]any{"on": true}) // picks art/poster.png: the only thing there
	e.wait()
	if v := e.view(); v.Subject != "art/poster.png" || !vmcChatReadRecord(e.folder).Auto {
		t.Fatalf("picked %q", v.Subject)
	}
	time.Sleep(20 * time.Millisecond)
	vmcTestPicture(t, filepath.Join(e.folder, "art", "drawing.png"), 400, 300, vmcBlue, 20, 20)
	e.send("draw the shop's sign", "Here it is: art/drawing.png.")
	v := e.view()
	if v.Subject != "art/drawing.png" || v.Round != 0 || len(v.Rounds) != 1 {
		t.Fatalf("after the reply left its work: %+v", v)
	}
	if aside, _ := filepath.Glob(filepath.Join(e.folder, ".vmc-before-*")); len(aside) != 1 {
		t.Fatalf("the old visual memory wasn't kept aside: %v", aside)
	}
	// Chosen by the person, it stays whatever else turns up.
	e.set(map[string]any{"subject": "art/drawing.png"})
	e.wait()
	time.Sleep(20 * time.Millisecond)
	vmcTestPicture(t, filepath.Join(e.folder, "art", "other.png"), 400, 300, vmcRed, 20, 20)
	e.send("and another", "ok")
	if v := e.view(); v.Subject != "art/drawing.png" {
		t.Fatalf("a subject the person chose was picked again: %q", v.Subject)
	}
}

// A reply's note is kept short: a line said again in it once, and 20 lines at most (a model wrote its note
// over and over to the end of its room); the brief asks for five lines at most.
func TestAReplysNoteIsKeptShort(t *testing.T) {
	var b strings.Builder
	b.WriteString("Done.\n\n```vmc\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "Boom: shorter\nline %d\n", i)
	}
	b.WriteString("```")
	note := vmcNoteIn(b.String())
	lines := strings.Split(note, "\n")
	if len(lines) != 21 || lines[0] != "Boom: shorter" || lines[1] != "line 0" || lines[20] != "…" || strings.Count(note, "Boom: shorter") != 1 {
		t.Fatalf("the note kept: %q", note)
	}
	if !strings.Contains(vmcBriefClosing, "five lines at most") || !strings.Contains(vmcBriefClosing, "```vmc") {
		t.Fatalf("the brief's closing sentence: %q", vmcBriefClosing)
	}
}
