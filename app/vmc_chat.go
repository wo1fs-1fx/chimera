package main

// A chat's visual memory (docs/vmc-plan.md, section 7; the chat parts of docs/vmc-build.md): with its
// switch on (Session → Visual memory), a chat keeps a ledger of what it's working on, round after round,
// without the person doing anything. After each reply that changed the subject, Chimera snaps it in the
// background: rendered the same way as every round before, what changed measured, what the person settled
// checked. vmc_chat_brief.go sends the brief with the next message; the page draws the rounds.
//
// Where: the ledger is the chat folder's .vmc (hidden, so a model's tools can neither read nor change it).
// The subject is a file in the folder (a .blend, a Blender script, a page, a 3D model, a picture), or
// "reply-page": the chat's newest whole page in a reply, which Chimera keeps as .vmc/reply-page/index.html
// with the folder's files it loads, the project of a ledger in .vmc/ledger, so the subject is never a
// hidden path inside its own project.
//
// One job at a time per chat, in the order they came (starting it, a snap after a reply, a snap by hand):
// vmcWaitSnap waits for them before the next message's brief is made. A snap after a reply is queued as
// the reply is saved (vmcSnapAfterReply, from saveResult), so nothing can see the reply finished before its
// snap is waited for. A reply that changed nothing makes no round. A job that fails says why on the
// reply's line and in chimera.log; the chat goes on.
//
// One chat to a folder's visual memory: .vmc/chat.json says whose it is (and what Chimera did to it that
// the next brief must know: what the ratchet put back, a snap that failed). Another chat on the same folder
// is refused with words saying so, rather than moving the first one's aside; the ledger stays where
// Claude Code's hook finds it (.vmc). Its subject, picked by Chimera when the person picks none, is never a
// picture they attached (a reference photo), is a file their own messages name before one of its kind they
// don't, and a script before a check the model wrote that runs it, and is picked again when the reply's work
// turns up elsewhere while it has only round 0.
//
// The ratchet in a chat undoes only what a reply's model wrote: the files of the subject its tools wrote
// in that reply (write_file, edit_file: ToolCall.File and Sum) that still hold what they wrote. Never a file
// the person changed, or one a renderer built, or anything on a snap asked for by hand.
//
// The page learns how a job went three ways: GET .../vmc ("snapping", the rounds), the reply's saved
// vmc_round, and GET .../vmc/events, a stream of the chat's "snapping" and "vmc" events (a reply's own
// stream ends with its final event, before its snap begins), whose first events replay the last minutes'.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	vmcChatReplyPage = "reply-page" // the subject that's the chat's newest page in a reply
	vmcChatSnapTime  = 10 * time.Minute
	vmcChatNoteMax   = 20_000          // characters of a reply's ```vmc note kept
	vmcChatTargetMax = 50 << 20        // a target picture sent to the chat
	vmcChatPageMax   = 50 << 20        // a reply page's files, all together (the page renderer keeps up to 50 MB)
	vmcChatAssetMax  = 500             // files a reply page loads, at most
	vmcChatRecent    = 2 * time.Minute // how long a stream that opens later is told what happened
	vmcChatScanTime  = 2 * time.Second // a folder's subjects are looked for again after this
	vmcChatScanMax   = 20_000          // entries of a folder looked at for subjects
	vmcChatListMax   = 300             // subjects listed
	vmcChatNoteLines = 20              // lines of a reply's ```vmc note kept (a note asks for five)
	vmcChatRecordMax = 40              // put-backs a chat's record keeps, the newest
)

// ---------- where it lives ----------

// vmcChatPlace is where a chat's visual memory of subject is in its folder: the project the subject is in
// and the ledger's folder (both full paths), the ledger's folder relative to the chat's (ChatVMC.Dir), and
// the subject as the ledger keeps it (relative to the project).
func vmcChatPlace(folder, subject string) (project, dir, rel, subj string) {
	if subject == vmcChatReplyPage {
		return filepath.Join(folder, ".vmc", "reply-page"), filepath.Join(folder, ".vmc", "ledger"), ".vmc/ledger", "index.html"
	}
	return folder, filepath.Join(folder, ".vmc"), ".vmc", subject
}

// vmcChatLedger opens a chat's visual memory: nil, with why, when there's none for its subject yet, or the
// one in its folder is another chat's.
func vmcChatLedger(sess *Session) (*VMCLedger, error) {
	if sess.VMC == nil || sess.VMC.Subject == "" {
		return nil, errors.New("this chat has no visual memory yet: turn it on in Session → Visual memory")
	}
	if sess.Folder == "" {
		return nil, errors.New("this chat has no folder, so it has no visual memory")
	}
	if rec := vmcChatReadRecord(sess.Folder); rec.Chat != "" && rec.Chat != sess.ID {
		return nil, errVMCChatNotOurs
	}
	project, dir, _, subj := vmcChatPlace(sess.Folder, sess.VMC.Subject)
	if !vmcHasLedger(project, dir) {
		return nil, errors.New("this chat's visual memory hasn't pictured anything yet")
	}
	l, err := OpenVMC(project, dir)
	if err != nil {
		return nil, err
	}
	if l.Rig.Subject != subj {
		return nil, fmt.Errorf("the visual memory in this chat's folder is of %s, not %s", l.Rig.Subject, subj)
	}
	return l, nil
}

// vmcChatLedgerSubject is the subject of a visual memory kept in a folder before ("" for none): a chat
// whose switch goes on again goes on from it.
func vmcChatLedgerSubject(folder string) string {
	var rig VMCRig
	if vmcReadJSON(filepath.Join(folder, ".vmc", "vmc.json"), &rig) == nil && rig.Subject != "" {
		return rig.Subject
	}
	if vmcReadJSON(filepath.Join(folder, ".vmc", "ledger", "vmc.json"), &rig) == nil && rig.Subject == "index.html" {
		return vmcChatReplyPage
	}
	return ""
}

// ---------- whose it is, and what Chimera did to it ----------

// vmcChatRecord is .vmc/chat.json, beside the ledger (in it, for a file subject's): which chat the folder's
// visual memory belongs to; whether Chimera picked its subject rather than the person (Auto); what the
// ratchet put back of each round it didn't keep (PutBacks, newest last); and why the snap of the last reply
// couldn't picture it (Failed). The next brief says the last two from it. Only this file writes it, from
// the chat's own jobs (one at a time).
type vmcChatRecord struct {
	Chat     string               `json:"chat"`
	Auto     bool                 `json:"auto,omitempty"`
	PutBacks []vmcChatPutBackNote `json:"put_backs,omitempty"`
	Failed   *vmcChatFailure      `json:"failed,omitempty"`
}

// vmcChatPutBackNote is what the ratchet's undo of a round did in the chat's folder: the files it put back
// as round Back had them, with the SHA-256 of what each holds since (so the brief can tell they still do),
// the subject's files it left as round Round made them and why, and, when nothing went back, why.
type vmcChatPutBackNote struct {
	Round int               `json:"round"`
	Back  int               `json:"back"`
	Files []vmcChatFileSum  `json:"files,omitempty"`
	Left  []vmcChatLeftFile `json:"left,omitempty"`
	Why   string            `json:"why,omitempty"`
	// Sum is the subject's as the undo left it (as a snap keeps it): where it stands until the next round.
	Sum string `json:"sum,omitempty"`
}

type vmcChatFileSum struct {
	Path string `json:"path"` // in the chat's folder, with slashes
	Sum  string `json:"sum"`
}

type vmcChatLeftFile struct {
	Path string `json:"path"`
	Why  string `json:"why"` // why it stayed: vmcChatLeft*
}

// Why a file of the subject stayed as a round Chimera didn't keep made it.
const (
	vmcChatLeftNotWritten = "not written" // the reply's tools didn't write it (the person did, say)
	vmcChatLeftChanged    = "changed"     // it changed after the reply's tools wrote it
	vmcChatLeftNew        = "new"         // the round made it: it wasn't there in the round put back to
	vmcChatLeftGone       = "gone"        // it isn't there any more
	vmcChatLeftLink       = "link"        // it's a link, or in a folder that leads out: never written through
)

// vmcChatFailure is a snap after a reply that couldn't picture it: the round the visual memory stood at
// then, and why.
type vmcChatFailure struct {
	Round int       `json:"round"`
	Why   string    `json:"why"`
	At    time.Time `json:"at"`
}

func vmcChatRecordPath(folder string) string { return filepath.Join(folder, ".vmc", "chat.json") }

// vmcChatReadRecord is a folder's record: empty when it has none (a visual memory made from a terminal, or
// none at all), or one that can't be read.
func vmcChatReadRecord(folder string) vmcChatRecord {
	var rec vmcChatRecord
	if folder == "" {
		return rec
	}
	if st, err := os.Lstat(vmcChatRecordPath(folder)); err != nil || !st.Mode().IsRegular() {
		return rec
	}
	if vmcReadJSON(vmcChatRecordPath(folder), &rec) != nil {
		return vmcChatRecord{}
	}
	return rec
}

// vmcChatEditRecord changes a folder's record (read, changed, written whole): only in a .vmc that's a
// folder of its own, never through a link.
func vmcChatEditRecord(folder string, edit func(*vmcChatRecord)) error {
	st, err := os.Lstat(filepath.Join(folder, ".vmc"))
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return errors.New("the folder's .vmc isn't a folder")
	}
	if st, err := os.Lstat(vmcChatRecordPath(folder)); err == nil && !st.Mode().IsRegular() {
		return errors.New("the folder's .vmc/chat.json isn't a file")
	}
	rec := vmcChatReadRecord(folder)
	edit(&rec)
	if len(rec.PutBacks) > vmcChatRecordMax {
		rec.PutBacks = rec.PutBacks[len(rec.PutBacks)-vmcChatRecordMax:]
	}
	return vmcWriteJSON(vmcChatRecordPath(folder), rec)
}

// putBack is what the ratchet put back of round n ("nil" when there's no record of it).
func (rec vmcChatRecord) putBack(n int) *vmcChatPutBackNote {
	for i := len(rec.PutBacks) - 1; i >= 0; i-- {
		if rec.PutBacks[i].Round == n {
			p := rec.PutBacks[i]
			return &p
		}
	}
	return nil
}

// errVMCChatNotOurs is a folder's visual memory that's another chat's, said without its name (vmcChatTaken
// says it with it).
var errVMCChatNotOurs = errors.New("the visual memory in this chat's folder is another chat's, and two chats can't share one: give this chat a folder of its own (Session → Folder) to keep one for it")

// vmcChatTakenError is a folder's visual memory that's another chat's, named.
type vmcChatTakenError struct{ title string }

func (e vmcChatTakenError) Error() string {
	name := "another chat's"
	if t := strings.TrimSpace(e.title); t != "" {
		name = "another chat's (“" + vmcChatShort(t, 60) + "”)"
	}
	return "the visual memory in this chat's folder is " + name + ", and two chats can't share one: give this chat a folder of its own (Session → Folder) to keep one for it"
}

// vmcChatTaken says, with words naming it, when the visual memory in a chat's folder is another chat's:
// one that's still there (a chat deleted since leaves its visual memory to the next chat on its folder).
func (a *App) vmcChatTaken(sess *Session) error {
	if sess == nil || sess.Folder == "" {
		return nil
	}
	rec := vmcChatReadRecord(sess.Folder)
	if rec.Chat == "" || rec.Chat == sess.ID {
		return nil
	}
	other, err := a.sessions.Get(rec.Chat)
	if err != nil {
		return nil
	}
	return vmcChatTakenError{title: other.Title}
}

// vmcChatFolderLocks keeps two chats from starting a visual memory in one folder at the same moment.
var vmcChatFolderLocks = struct {
	sync.Mutex
	m map[string]*sync.Mutex
}{m: map[string]*sync.Mutex{}}

func vmcChatFolderLock(folder string) func() {
	key := filepath.Clean(folder)
	vmcChatFolderLocks.Lock()
	mu := vmcChatFolderLocks.m[key]
	if mu == nil {
		mu = &sync.Mutex{}
		vmcChatFolderLocks.m[key] = mu
	}
	vmcChatFolderLocks.Unlock()
	mu.Lock()
	return mu.Unlock
}

// ---------- a message being started ----------

// vmcChatStarting is a message of the person's being started in a chat with its visual memory on
// (vmc_chat_brief.go's briefStart): one at a time, so two sent while a snap runs can't both be saved over
// each other, and one that's waiting for the snap of the last reply (up to a minute) ends when the person
// stops it (POST .../vmc/stop-waiting): it isn't sent at all. A nil one is a chat without it.
type vmcChatStarting struct {
	id   string
	stop chan struct{}
	once sync.Once
	late bool // the snap of the last reply was still running when it stopped waiting
}

var vmcChatStarts = struct {
	sync.Mutex
	m map[string]*vmcChatStarting
}{m: map[string]*vmcChatStarting{}}

// vmcChatStartMessage begins a message in chat id; false when another is being started there.
func vmcChatStartMessage(id string) (*vmcChatStarting, bool) {
	vmcChatStarts.Lock()
	defer vmcChatStarts.Unlock()
	if vmcChatStarts.m[id] != nil {
		return nil, false
	}
	s := &vmcChatStarting{id: id, stop: make(chan struct{})}
	vmcChatStarts.m[id] = s
	return s, true
}

// done lets the next message start: once Start returns.
func (s *vmcChatStarting) done() {
	if s == nil {
		return
	}
	vmcChatStarts.Lock()
	if vmcChatStarts.m[s.id] == s {
		delete(vmcChatStarts.m, s.id)
	}
	vmcChatStarts.Unlock()
}

// stopped says whether the person stopped it.
func (s *vmcChatStarting) stopped() bool {
	if s == nil {
		return false
	}
	select {
	case <-s.stop:
		return true
	default:
		return false
	}
}

// stopping is the channel closed when it's stopped (never, for a chat without it).
func (s *vmcChatStarting) stopping() <-chan struct{} {
	if s == nil {
		return nil
	}
	return s.stop
}

// vmcChatStopWaiting stops the message being started in chat id, if one is: it isn't sent.
func vmcChatStopWaiting(id string) bool {
	vmcChatStarts.Lock()
	s := vmcChatStarts.m[id]
	vmcChatStarts.Unlock()
	if s == nil {
		return false
	}
	s.once.Do(func() { close(s.stop) })
	return true
}

// ---------- one job at a time per chat ----------

// vmcChatJob is something to do to a chat's visual memory: start it ("start": round 0, or going on from
// the one in its folder), picture a reply's work ("reply"), or a snap asked for by hand ("hand").
type vmcChatJob struct {
	kind    string
	app     *App
	session string
	message int       // reply: the reply's index in the chat
	gen     string    // its generation
	reply   string    // its words as they were saved (the page in it, its ```vmc note)
	at      time.Time // and when: what tells this reply from another written in its place since
	words   string    // the person's message it answered
	force   bool      // hand: a round even when nothing changed
	chosen  bool      // start: the person chose the subject now (Chimera didn't pick it)
	done    chan vmcChatResult
}

type vmcChatResult struct {
	round VMCRound
	ok    bool // a round to give
	err   error
	ev    *vmcChatEvent // how the job ended, for the page (nil: nothing changed, or err)
}

// vmcChatQueue is a chat's jobs, run one at a time in the order they came, and what the page is told.
type vmcChatQueue struct {
	mu      sync.Mutex
	jobs    []*vmcChatJob
	running *vmcChatJob
	working bool
	idle    chan struct{} // nil while there's nothing to do, else closed when there's nothing left
	err     string        // why the last job couldn't do its work ("" once one could)
	marks   map[int]vmcChatMark
	recent  []vmcChatEvent
	subs    map[chan vmcChatEvent]struct{}
}

// vmcChatMark is a round saved on a reply (the reply known by when it was saved): a save of the chat made from
// a copy read before it (a message sent while the snap ran) would drop it, so the chat's next job puts it back.
type vmcChatMark struct {
	at    time.Time
	round int
}

var vmcChatQueues = struct {
	sync.Mutex
	m map[string]*vmcChatQueue
}{m: map[string]*vmcChatQueue{}}

// vmcChatQueueFor is a chat's queue (nil when it has none and create is false).
func vmcChatQueueFor(id string, create bool) *vmcChatQueue {
	vmcChatQueues.Lock()
	defer vmcChatQueues.Unlock()
	q := vmcChatQueues.m[id]
	if q == nil && create {
		q = &vmcChatQueue{marks: map[int]vmcChatMark{}, subs: map[chan vmcChatEvent]struct{}{}}
		vmcChatQueues.m[id] = q
	}
	return q
}

func (q *vmcChatQueue) add(job *vmcChatJob) {
	q.mu.Lock()
	q.jobs = append(q.jobs, job)
	if q.idle == nil {
		q.idle = make(chan struct{})
	}
	start := !q.working
	q.working = true
	q.mu.Unlock()
	if start {
		go q.work()
	}
}

func (q *vmcChatQueue) work() {
	for {
		q.mu.Lock()
		if len(q.jobs) == 0 {
			q.running, q.working = nil, false
			if q.idle != nil {
				close(q.idle)
				q.idle = nil
			}
			q.mu.Unlock()
			return
		}
		job := q.jobs[0]
		q.jobs = q.jobs[1:]
		q.running = job
		q.mu.Unlock()
		res := job.app.vmcChatDo(q, job)
		if job.done != nil {
			job.done <- res
		}
	}
}

// dropReplies drops the snaps after replies still waiting: the subject changed, and its start pictures it
// as it is now.
func (q *vmcChatQueue) dropReplies() {
	q.mu.Lock()
	defer q.mu.Unlock()
	kept := q.jobs[:0]
	for _, j := range q.jobs {
		if j.kind != "reply" {
			kept = append(kept, j)
		}
	}
	q.jobs = kept
}

// status is whether a job is queued or running, which reply's (-1: a start or a snap by hand), and why
// the last one couldn't do its work.
func (q *vmcChatQueue) status() (busy bool, message int, why string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	message = -1
	if q.running != nil && q.running.kind == "reply" {
		message = q.running.message
	}
	return q.working, message, q.err
}

func (q *vmcChatQueue) setErr(why string) {
	q.mu.Lock()
	q.err = why
	q.mu.Unlock()
}

// vmcWaitSnap waits, max at most, for what a chat's visual memory is doing (a snap after a reply, its
// start) to be done, and says whether it is: the next message's brief is made from the newest round
// (vmc_chat_brief.go). What a snap saves on the chat (the reply's round) is saved before it returns, so a
// caller reads the chat after it.
func vmcWaitSnap(sessionID string, max time.Duration) bool {
	done, _ := vmcWaitSnapOr(sessionID, max, nil)
	return done
}

// vmcWaitSnapOr is vmcWaitSnap that also ends when stop is closed (the person stopped the message that
// waits): stopped says so.
func vmcWaitSnapOr(sessionID string, max time.Duration, stop <-chan struct{}) (done, stopped bool) {
	q := vmcChatQueueFor(sessionID, false)
	if q == nil {
		return true, false
	}
	q.mu.Lock()
	idle := q.idle
	q.mu.Unlock()
	if idle == nil {
		return true, false
	}
	t := time.NewTimer(max)
	defer t.Stop()
	select {
	case <-idle:
		return true, false
	case <-stop:
		return false, true
	case <-t.C:
		return false, false
	}
}

// ---------- events ----------

// vmcChatEvent is what a chat's visual memory tells the page (GET .../vmc/events): "snapping" when a job
// begins, "vmc" when it's done (a round, nothing changed, or why not), "state" first on a stream.
type vmcChatEvent struct {
	Type      string             `json:"type"`
	SessionID string             `json:"session_id"`
	Message   int                `json:"message"`          // the reply it's about, -1 for none (a start, a snap by hand)
	GenID     string             `json:"gen_id,omitempty"` // that reply's generation, while it was being written
	Round     int                `json:"round"`            // the round made: 0 for round 0 of a start, or none
	Fresh     bool               `json:"fresh"`            // a round was made
	Unchanged bool               `json:"unchanged,omitempty"`
	Changes   []VMCChange        `json:"changes"`
	Broken    []VMCBroken        `json:"broken"`
	Rejected  bool               `json:"rejected,omitempty"`
	Score     map[string]float64 `json:"score,omitempty"`
	Views     map[string]string  `json:"views,omitempty"`    // a view's name to its clay picture's address
	Outlined  map[string]string  `json:"outlined,omitempty"` // a view's name to what changed, outlined
	Brief     string             `json:"brief,omitempty"`    // the brief's first picture
	Note      string             `json:"note,omitempty"`     // on the reply's line too: what was undone, or why nothing was pictured
	Error     string             `json:"error,omitempty"`
	Snapping  bool               `json:"snapping,omitempty"` // "state": a job is queued or running
	// PutBack is what the ratchet put back of a round it didn't keep (nothing, with why, when nothing went
	// back): the page says "Chimera put it back" only for what did.
	PutBack *vmcChatPutBackNote `json:"put_back,omitempty"`
	// BackAndForth is what the round put back in the cube grid as an earlier round had it.
	BackAndForth []VMCBackForth `json:"back_and_forth,omitempty"`
	At           time.Time      `json:"at"`
}

func (q *vmcChatQueue) emit(ev vmcChatEvent) {
	ev.At = time.Now().UTC()
	if ev.Changes == nil {
		ev.Changes = []VMCChange{}
	}
	if ev.Broken == nil {
		ev.Broken = []VMCBroken{}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	cut := 0
	for cut < len(q.recent) && time.Since(q.recent[cut].At) > vmcChatRecent {
		cut++
	}
	q.recent = append(q.recent[cut:], ev)
	if len(q.recent) > 40 {
		q.recent = q.recent[len(q.recent)-40:]
	}
	for ch := range q.subs {
		select {
		case ch <- ev:
		default: // a window that doesn't read loses it; GET .../vmc still says
		}
	}
}

func (q *vmcChatQueue) subscribe() (chan vmcChatEvent, []vmcChatEvent) {
	q.mu.Lock()
	defer q.mu.Unlock()
	ch := make(chan vmcChatEvent, 64)
	q.subs[ch] = struct{}{}
	var past []vmcChatEvent
	for _, ev := range q.recent {
		if time.Since(ev.At) <= vmcChatRecent {
			past = append(past, ev)
		}
	}
	return ch, past
}

func (q *vmcChatQueue) unsubscribe(ch chan vmcChatEvent) {
	q.mu.Lock()
	delete(q.subs, ch)
	q.mu.Unlock()
}

// ---------- after a reply ----------

// vmcSnapAfterReply is saveResult's hook, as reply i of s is saved (inside the chat store's update): in a
// chat with its visual memory on, what the reply changed is pictured in the background, after any snap
// still running. Queued here, under the store's lock, it's queued before anyone can see the reply finished,
// so vmcWaitSnap waits for it. In any other chat it does nothing at all.
func (g *GenManager) vmcSnapAfterReply(s *Session, i int) {
	if s == nil || s.VMC == nil || !s.VMC.On || s.Folder == "" || i < 0 || i >= len(s.Messages) {
		return
	}
	m := s.Messages[i]
	vmcChatQueueFor(s.ID, true).add(&vmcChatJob{kind: "reply", app: g.app, session: s.ID, message: i, gen: m.GenID,
		reply: m.Content, at: m.At, words: vmcChatAsked(s.Messages, i)})
}

// vmcChatAsked is the person's message reply i answered: its words alone (Chimera's lines are kept apart on
// the message), the nearest of theirs before it (a reply to Chimera's own message, after it made characters,
// answers the request before that).
func vmcChatAsked(msgs []SessionMessage, i int) string {
	for j := i - 1; j >= 0; j-- {
		if msgs[j].Role == "user" && msgs[j].By != byChimera {
			return msgs[j].Content
		}
	}
	return ""
}

// vmcNoteIn is a reply's note on what it changed: the last fenced block whose info string is vmc ("" for
// none). A block left open (the reply was cut off in it) isn't one. A line said again in it is kept once,
// and vmcChatNoteLines lines at most: in the regression study qwen3.8 wrote its note over and over, to the
// end of its room.
func vmcNoteIn(reply string) string {
	note := ""
	for _, f := range vmcChatFences(reply) {
		if f.lang == "vmc" {
			note = strings.TrimSpace(f.code)
		}
	}
	var lines []string
	seen := map[string]bool{}
	for _, line := range strings.Split(note, "\n") {
		key := strings.Join(strings.Fields(line), " ")
		if key != "" && seen[key] {
			continue
		}
		seen[key] = true
		lines = append(lines, strings.TrimRight(line, " \t\r"))
	}
	if len(lines) > vmcChatNoteLines {
		lines = append(lines[:vmcChatNoteLines], "…")
	}
	note = strings.TrimSpace(strings.Join(lines, "\n"))
	if r := []rune(note); len(r) > vmcChatNoteMax {
		note = string(r[:vmcChatNoteMax]) + "…"
	}
	return note
}

// ---------- doing the jobs ----------

// vmcChatDo does a job, one at a time for its chat, and tells the page it began ("snapping") and how it
// ended ("vmc": once for every job, whatever happened).
func (a *App) vmcChatDo(q *vmcChatQueue, job *vmcChatJob) (res vmcChatResult) {
	defer func() {
		if p := recover(); p != nil {
			// A fault in any part of the visual memory stops this job, never Chimera (nor a fault in
			// saying so).
			log.Printf("vmc: chat %s: the visual memory stopped with a fault: %v\n%s", job.session, p, debug.Stack())
			res = vmcChatResult{err: fmt.Errorf("it stopped with a fault (%v)", p)}
			func() {
				defer func() { _ = recover() }()
				res = a.vmcChatFailed(q, job, res.err)
			}()
		}
		ev := res.ev
		if ev == nil {
			ev = &vmcChatEvent{Unchanged: res.err == nil}
			if res.err != nil {
				ev.Error = res.err.Error()
			}
		}
		ev.Type, ev.SessionID, ev.Message, ev.GenID = "vmc", job.session, job.message, job.gen
		q.emit(*ev)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), vmcChatSnapTime)
	defer cancel()
	go func() { // quitting Chimera stops it
		select {
		case <-a.quit:
			cancel()
		case <-ctx.Done():
		}
	}()
	if a.vmcChatQuitting() {
		return vmcChatResult{err: errors.New("Chimera is quitting")}
	}
	a.vmcChatRepair(q, job.session)
	q.emit(vmcChatEvent{Type: "snapping", SessionID: job.session, Message: job.message, GenID: job.gen})
	switch job.kind {
	case "start":
		return a.vmcChatStart(ctx, q, job)
	case "reply":
		return a.vmcChatAfterReply(ctx, q, job)
	case "hand":
		return a.vmcChatByHand(ctx, q, job)
	}
	return vmcChatResult{}
}

// vmcChatFailed is a job that couldn't do its work: why goes in chimera.log, to the page, and, for a snap
// after a reply, on the reply's line. One stopped because Chimera is quitting is only logged.
func (a *App) vmcChatFailed(q *vmcChatQueue, job *vmcChatJob, err error) vmcChatResult {
	why := err.Error()
	log.Printf("vmc: chat %s: %s", job.session, why)
	if a.vmcChatQuitting() {
		return vmcChatResult{err: err}
	}
	q.setErr(why)
	note := ""
	if job.kind == "reply" {
		note = vmcChatFailNote + vmcChatSentence(why)
		a.vmcChatOnReply(q, job, 0, note)
		a.vmcChatNoteFailure(job.session, why)
	}
	return vmcChatResult{err: err, ev: &vmcChatEvent{Error: why, Note: note}}
}

// vmcChatFailNote begins the line on a reply whose work couldn't be pictured.
const vmcChatFailNote = "The visual memory couldn't picture what this reply changed: "

// vmcChatNoteFailure keeps on the chat's record that the snap of its last reply failed, and why, so the next
// brief says its record stops before that reply (a visual memory of its own only: another chat's is left
// alone, and so is a folder with none).
func (a *App) vmcChatNoteFailure(id, why string) {
	sess, err := a.sessions.Get(id)
	if err != nil || sess.Folder == "" || sess.VMC == nil || sess.VMC.Subject == "" {
		return
	}
	if rec := vmcChatReadRecord(sess.Folder); rec.Chat != "" && rec.Chat != sess.ID {
		return
	}
	l, err := vmcChatLedger(sess)
	if err != nil {
		return // no visual memory of its own to stop
	}
	n, _, _ := l.Last()
	_ = vmcChatEditRecord(sess.Folder, func(rec *vmcChatRecord) {
		rec.Chat = sess.ID // one made from a terminal, which this chat goes on from
		rec.Failed = &vmcChatFailure{Round: n, Why: why, At: time.Now().UTC().Truncate(time.Millisecond)}
	})
}

// vmcChatPictured clears a failure kept on the chat's record: its visual memory pictures the subject as it
// is again.
func vmcChatPictured(sess *Session) {
	if sess == nil || sess.Folder == "" {
		return
	}
	if rec := vmcChatReadRecord(sess.Folder); rec.Chat == sess.ID && rec.Failed != nil {
		_ = vmcChatEditRecord(sess.Folder, func(rec *vmcChatRecord) { rec.Failed = nil })
	}
}

// vmcChatMade is a job that has a round to give (round 0 of a start, or a snap's), and the event saying so.
func (a *App) vmcChatMade(q *vmcChatQueue, l *VMCLedger, job *vmcChatJob, r VMCRound, fresh bool, note string) vmcChatResult {
	q.setErr("")
	ev := a.vmcChatRoundEvent(l, job, r)
	ev.Fresh, ev.Note = fresh, note
	if !fresh { // nothing new: the page shows no round for it
		ev = vmcChatEvent{Unchanged: true, Note: note}
	}
	return vmcChatResult{round: r, ok: true, ev: &ev}
}

// vmcChatQuitting says Chimera is quitting (a job it stops isn't a failure to put on a reply).
func (a *App) vmcChatQuitting() bool {
	select {
	case <-a.quit:
		return true
	default:
		return false
	}
}

// vmcChatStart starts a chat's visual memory: going on from the one in its folder for its subject, else
// round 0 (a visual memory of something else there is moved aside first, kept, renamed with its date). With
// no subject chosen it picks one: the one kept there before, else the likeliest in the folder (never a
// picture the person attached; a file their messages name first: vmcChatPickFor); with none, it waits, and
// the first a reply makes is picked. A folder whose visual memory is another chat's is left as it is, with
// words saying so.
func (a *App) vmcChatStart(ctx context.Context, q *vmcChatQueue, job *vmcChatJob) vmcChatResult {
	sess, err := a.sessions.Get(job.session)
	if err != nil || sess.VMC == nil || !sess.VMC.On {
		return vmcChatResult{} // gone, or switched off meanwhile
	}
	if sess.Folder == "" {
		return a.vmcChatFailed(q, job, errors.New("this chat has no folder to keep a visual memory in"))
	}
	if err := a.vmcChatTaken(sess); err != nil {
		return a.vmcChatFailed(q, job, err)
	}
	subject := sess.VMC.Subject
	var auto *bool // as the record has it, for a subject the chat had
	if job.chosen {
		auto = new(bool)
	}
	if subject == "" {
		if rec := vmcChatReadRecord(sess.Folder); rec.Chat == "" || rec.Chat == sess.ID {
			subject = vmcChatLedgerSubject(sess.Folder)
		}
	}
	if subject == "" {
		if subject = vmcChatPickFor(sess, time.Time{}); subject != "" {
			auto = new(bool)
			*auto = true
		}
	}
	if subject == "" { // nothing to picture yet: the first subject a reply makes is picked
		q.setErr("")
		return vmcChatResult{}
	}
	l, made, err := a.vmcChatBegin(ctx, sess, subject, true, auto)
	if err != nil {
		return a.vmcChatFailed(q, job, err)
	}
	if l == nil { // a reply page with no page yet
		q.setErr("")
		return vmcChatResult{}
	}
	_, r, err := l.Last()
	if err != nil {
		return a.vmcChatFailed(q, job, err)
	}
	return a.vmcChatMade(q, l, job, r, made, "")
}

// vmcChatBegin opens the visual memory of subject in a chat's folder, or starts it (round 0) when there's
// none (made: it was started now). A reply page is written first (none yet: no ledger, no error). Anything
// else in the folder's .vmc (a visual memory of another subject) is moved aside, kept with its date, when
// aside allows it (the person chose this now), else it's an error; one that's another chat's (that's still
// there) is never touched. The folder's record then says it's this chat's, and auto whether Chimera picked
// the subject (nil: as the record had it). The chat is told the subject, its kind, where its ledger is and
// its newest round.
func (a *App) vmcChatBegin(ctx context.Context, sess *Session, subject string, aside bool, auto *bool) (l *VMCLedger, made bool, err error) {
	folder := sess.Folder
	unlock := vmcChatFolderLock(folder)
	defer unlock()
	if err := a.vmcChatTaken(sess); err != nil {
		return nil, false, err
	}
	rec := vmcChatReadRecord(folder)
	own := func() error {
		picked := rec.Auto && rec.Chat == sess.ID
		if auto != nil {
			picked = *auto
		}
		if err := vmcChatEditRecord(folder, func(r *vmcChatRecord) {
			if r.Chat != sess.ID {
				*r = vmcChatRecord{} // another chat's that's gone, or none: what it said was of another visual memory
			}
			r.Chat, r.Auto = sess.ID, picked
		}); err != nil {
			return fmt.Errorf("couldn't keep which chat the visual memory is: %v", err)
		}
		return nil
	}
	project, dir, _, subj := vmcChatPlace(folder, subject)
	if vmcHasLedger(project, dir) {
		if l, err := OpenVMC(project, dir); err == nil && l.Rig.Subject == subj {
			if subject == vmcChatReplyPage {
				if page, _, ok := vmcChatPageNow(sess.Messages); ok {
					if err := vmcChatWritePage(folder, project, page); err != nil {
						return nil, false, err
					}
				}
			}
			if err := own(); err != nil {
				return nil, false, err
			}
			a.vmcChatTell(sess.ID, subject, l)
			return l, false, nil
		}
	}
	// Starting here: whatever is in .vmc now isn't this subject's visual memory. A record left with no
	// visual memory beside it vouches for nothing.
	vmcChatDropLoneRecord(folder)
	moved := ""
	if !vmcChatStartable(folder, subject) {
		if !aside {
			return nil, false, errors.New("the folder's .vmc holds a visual memory of something else: switch the visual memory off and on again to start it again")
		}
		if moved, err = vmcChatMoveAside(ctx, folder); err != nil {
			return nil, false, err
		}
		rec = vmcChatRecord{} // went aside with it
	}
	undo := func(e error) (*VMCLedger, bool, error) {
		if moved != "" {
			if back := vmcChatMoveBack(folder, moved); back != nil {
				return nil, false, fmt.Errorf("%v (the visual memory that was there is in %s)", e, filepath.Base(moved))
			}
		} else {
			vmcChatClearOwn(folder)
		}
		return nil, false, e
	}
	if subject == vmcChatReplyPage {
		page, _, ok := vmcChatPageNow(sess.Messages)
		if !ok {
			if moved != "" {
				_ = vmcChatMoveBack(folder, moved)
			}
			return nil, false, nil
		}
		if err := vmcChatWritePage(folder, project, page); err != nil {
			return undo(fmt.Errorf("couldn't keep the page: %v", err))
		}
	}
	l, err = InitVMC(ctx, project, dir, VMCRig{Subject: subj})
	if err != nil {
		return undo(err)
	}
	if moved != "" {
		log.Printf("vmc: chat %s: the visual memory that was in its folder is now in %s", sess.ID, moved)
	}
	if err := own(); err != nil {
		log.Printf("vmc: chat %s: %v", sess.ID, err)
	}
	a.vmcChatTell(sess.ID, subject, l)
	return l, true, nil
}

// vmcChatDropLoneRecord takes away a folder's record when there's no visual memory beside it (it went, or a
// start that failed left it): it vouches for nothing, and a ledger starting in .vmc needs it empty.
func vmcChatDropLoneRecord(folder string) {
	v := filepath.Join(folder, ".vmc")
	if fileExists(filepath.Join(v, "vmc.json")) || fileExists(filepath.Join(v, "ledger", "vmc.json")) {
		return
	}
	if st, err := os.Lstat(vmcChatRecordPath(folder)); err == nil && st.Mode().IsRegular() {
		os.Remove(vmcChatRecordPath(folder))
	}
}

// vmcChatTell keeps on the chat what its visual memory is of and where it stands.
func (a *App) vmcChatTell(id, subject string, l *VMCLedger) {
	n, _, _ := l.Last()
	_, _, rel, _ := vmcChatPlace("", subject)
	_, _ = a.sessions.Edit(id, func(s *Session) {
		if s.VMC == nil {
			return
		}
		s.VMC.Subject, s.VMC.Kind, s.VMC.Dir, s.VMC.Round = subject, l.Rig.Kind, rel, n
	})
}

// vmcChatStartable says whether a subject's visual memory can be started in a folder's .vmc as it is: none
// there, or what an init that didn't finish left (InitVMC clears that), and for a reply page this file's
// copy of it beside its ledger's folder.
func vmcChatStartable(folder, subject string) bool {
	v := filepath.Join(folder, ".vmc")
	if _, err := os.Lstat(v); errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if subject != vmcChatReplyPage {
		return vmcCanStart(v) == nil
	}
	ents, err := os.ReadDir(v)
	if err != nil {
		return false
	}
	for _, e := range ents {
		switch e.Name() {
		case "reply-page", ".DS_Store", "chat.json":
		case "ledger":
			if vmcCanStart(filepath.Join(v, "ledger")) != nil {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// vmcChatMoveAside moves a folder's .vmc aside, beside it as .vmc-before-<date>-<time>: nothing is deleted.
// A visual memory being written (its lock held by a snap from a terminal, say) is waited for.
func vmcChatMoveAside(ctx context.Context, folder string) (string, error) {
	from := filepath.Join(folder, ".vmc")
	if st, err := os.Lstat(from); err != nil || !st.IsDir() {
		return "", fmt.Errorf("the folder's .vmc isn't a folder")
	}
	var unlock func()
	for _, d := range []string{from, filepath.Join(from, "ledger")} {
		if fileExists(filepath.Join(d, "vmc.json")) {
			u, err := vmcLock(ctx, d)
			if err != nil {
				return "", err
			}
			unlock = u
			break
		}
	}
	stamp := time.Now().Format("20060102-150405")
	to := filepath.Join(folder, ".vmc-before-"+stamp)
	for i := 2; fileExists(to); i++ {
		to = filepath.Join(folder, fmt.Sprintf(".vmc-before-%s-%d", stamp, i))
	}
	err := os.Rename(from, to)
	if unlock != nil {
		unlock()
	}
	if err != nil {
		// Windows can't move a folder with a file open in it: the lock was just let go.
		if err = os.Rename(from, to); err != nil {
			return "", fmt.Errorf("couldn't move the visual memory that was there aside: %v", err)
		}
	}
	return to, nil
}

// vmcChatMoveBack puts a visual memory moved aside back, once nothing but what this file wrote for a start
// that failed (a reply page's copy) is in its place.
func vmcChatMoveBack(folder, moved string) error {
	vmcChatClearOwn(folder)
	if _, err := os.Lstat(filepath.Join(folder, ".vmc")); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("its place isn't free")
	}
	return os.Rename(moved, filepath.Join(folder, ".vmc"))
}

// vmcChatClearOwn takes away what a start that failed left in a folder's .vmc: a reply page's copy, and
// the ledger's folder when there's nothing in it (InitVMC takes away its own). Anything else stays.
func vmcChatClearOwn(folder string) {
	v := filepath.Join(folder, ".vmc")
	if fileExists(filepath.Join(v, "vmc.json")) || fileExists(filepath.Join(v, "ledger", "vmc.json")) {
		return
	}
	os.RemoveAll(filepath.Join(v, "reply-page"))
	os.Remove(filepath.Join(v, "ledger"))
	os.Remove(filepath.Join(v, ".DS_Store"))
	vmcChatDropLoneRecord(folder)
	os.Remove(v) // only an empty folder goes
}

// vmcChatAfterReply pictures what a reply changed: a round when its subject changed (with the person's
// words as what was asked, and the reply's ```vmc note), nothing when it didn't. A chat waiting for a
// subject picks the first there is now and starts with it (round 0, what this reply made); so does one
// whose visual memory isn't in its folder (the folder changed, say), and one whose subject Chimera picked,
// with nothing but round 0, when this reply left work elsewhere (vmcChatRepick). The switch and the ratchet
// are read again just before the snap and before anything is put back: the person may have changed them
// while it was pictured.
func (a *App) vmcChatAfterReply(ctx context.Context, q *vmcChatQueue, job *vmcChatJob) vmcChatResult {
	sess, err := a.sessions.Get(job.session)
	if err != nil || sess.VMC == nil || !sess.VMC.On || sess.Folder == "" {
		return vmcChatResult{} // gone, or switched off meanwhile
	}
	if job.message < len(sess.Messages) && sess.Messages[job.message].Status == "pending" {
		return vmcChatResult{} // the reply wasn't saved after all
	}
	if err := a.vmcChatTaken(sess); err != nil {
		return a.vmcChatFailed(q, job, err)
	}
	subject := sess.VMC.Subject
	var auto *bool
	if subject == "" {
		if subject = vmcChatPickFor(sess, time.Time{}); subject == "" {
			return vmcChatResult{} // still nothing to picture
		}
		auto = new(bool)
		*auto = true
	}
	project, dir, _, _ := vmcChatPlace(sess.Folder, subject)
	if sess.VMC.Subject == "" || !vmcHasLedger(project, dir) {
		l, made, err := a.vmcChatBegin(ctx, sess, subject, false, auto)
		if err != nil {
			return a.vmcChatFailed(q, job, err)
		}
		if l == nil {
			return vmcChatResult{}
		}
		_, r, err := l.Last()
		if err != nil {
			return a.vmcChatFailed(q, job, err)
		}
		vmcChatPictured(sess)
		return a.vmcChatMade(q, l, job, r, made, "")
	}
	l, err := vmcChatLedger(sess)
	if err != nil {
		return a.vmcChatFailed(q, job, err)
	}
	if subject == vmcChatReplyPage {
		if page, _, ok := vmcChatPageNow(sess.Messages); ok {
			if err := vmcChatWritePage(sess.Folder, project, page); err != nil {
				return a.vmcChatFailed(q, job, fmt.Errorf("couldn't keep the page: %v", err))
			}
		}
	}
	changed, err := vmcChatChanged(ctx, l, vmcChatReadRecord(sess.Folder))
	if err != nil {
		return a.vmcChatFailed(q, job, err)
	}
	if !changed {
		if res, ok := a.vmcChatRepick(ctx, q, job, sess, l); ok {
			return res
		}
		vmcChatPictured(sess)
		q.setErr("")
		return vmcChatResult{}
	}
	now, err := a.sessions.Get(job.session)
	if err != nil || now.VMC == nil || !now.VMC.On || now.VMC.Subject != sess.VMC.Subject {
		return vmcChatResult{} // gone, switched off, or another subject chosen while it was looked at
	}
	// The ratchet as it is when the round is decided, not as it was when the snap began: switched off while
	// the round renders, the round is kept.
	ratchetNow := func() bool {
		s, err := a.sessions.Get(job.session)
		return err == nil && s.VMC != nil && s.VMC.On && s.VMC.Ratchet
	}
	round, err := l.Snap(ctx, VMCSnapOpts{Asked: VMCAsked{Words: job.words}, Note: vmcNoteIn(job.reply), Ratchet: now.VMC.Ratchet, RatchetNow: ratchetNow})
	if err != nil {
		return a.vmcChatFailed(q, job, err)
	}
	if !round.Fresh {
		vmcChatPictured(sess)
		q.setErr("")
		return vmcChatResult{}
	}
	vmcChatPictured(sess)
	note := ""
	var put *vmcChatPutBackNote
	if round.Rejected {
		note, put = a.vmcChatUndo(ctx, l, job, round)
	}
	a.vmcChatOnReply(q, job, round.N, note)
	res := a.vmcChatMade(q, l, job, round, true, note)
	if res.ev != nil {
		res.ev.PutBack = put
	}
	return res
}

// vmcChatRepick moves the visual memory of a subject Chimera picked (not the person) aside for the work a
// reply made elsewhere in the folder: it has nothing but round 0, this reply didn't change it, and the folder
// now has work made since round 0 that's at least as likely (vmcChatRepickTo), a page beside a photo, say (a
// picture picked before the work existed), or the file the person's messages name beside one they don't.
// The work is round 0 of a new one. ok: it did.
func (a *App) vmcChatRepick(ctx context.Context, q *vmcChatQueue, job *vmcChatJob, sess *Session, l *VMCLedger) (vmcChatResult, bool) {
	rec := vmcChatReadRecord(sess.Folder)
	if !rec.Auto || rec.Chat != sess.ID {
		return vmcChatResult{}, false
	}
	rs := l.Rounds()
	if len(rs) != 1 || rs[0] != 0 {
		return vmcChatResult{}, false
	}
	r0, err := l.Round(0)
	if err != nil {
		return vmcChatResult{}, false
	}
	pick := vmcChatRepickTo(sess, sess.VMC.Subject, l.Rig.Kind, r0.At)
	if pick == "" {
		return vmcChatResult{}, false
	}
	auto := true
	nl, made, err := a.vmcChatBegin(ctx, sess, pick, true, &auto)
	if err != nil {
		log.Printf("vmc: chat %s: picking %s instead of %s: %v", sess.ID, pick, sess.VMC.Subject, err)
		return vmcChatResult{}, false
	}
	if nl == nil {
		return vmcChatResult{}, false
	}
	_, r, err := nl.Last()
	if err != nil {
		return a.vmcChatFailed(q, job, err), true
	}
	log.Printf("vmc: chat %s: its visual memory pictures %s now, not %s, which it had picked before the work was there", sess.ID, pick, sess.VMC.Subject)
	vmcChatPictured(sess)
	return a.vmcChatMade(q, nl, job, r, made, ""), true
}

// vmcChatByHand is a snap asked for by hand (POST .../vmc/snap): force makes a round even when nothing
// changed. A chat whose visual memory hasn't started starts it. It's for changes the person made
// themselves, so the ratchet never judges it, and nothing is put back.
func (a *App) vmcChatByHand(ctx context.Context, q *vmcChatQueue, job *vmcChatJob) vmcChatResult {
	sess, err := a.sessions.Get(job.session)
	switch {
	case err != nil:
		return vmcChatResult{err: errors.New("there's no such chat")}
	case sess.VMC == nil || !sess.VMC.On:
		return vmcChatResult{err: errors.New("the visual memory is off in this chat: turn it on first")}
	case sess.VMC.Subject == "":
		return vmcChatResult{err: errors.New("there's nothing to picture yet: pick what the visual memory keeps first")}
	}
	if err := a.vmcChatTaken(sess); err != nil {
		return a.vmcChatFailed(q, job, err)
	}
	subject := sess.VMC.Subject
	project, dir, _, _ := vmcChatPlace(sess.Folder, subject)
	if sess.Folder == "" || !vmcHasLedger(project, dir) {
		return a.vmcChatStart(ctx, q, job)
	}
	l, err := vmcChatLedger(sess)
	if err != nil {
		return a.vmcChatFailed(q, job, err)
	}
	if subject == vmcChatReplyPage {
		if page, _, ok := vmcChatPageNow(sess.Messages); ok {
			if err := vmcChatWritePage(sess.Folder, project, page); err != nil {
				return a.vmcChatFailed(q, job, fmt.Errorf("couldn't keep the page: %v", err))
			}
		}
	}
	round, err := l.Snap(ctx, VMCSnapOpts{Force: job.force})
	if err != nil {
		return a.vmcChatFailed(q, job, err)
	}
	vmcChatPictured(sess)
	if round.Fresh {
		_, _ = a.sessions.Edit(job.session, func(s *Session) {
			if s.VMC != nil && round.N > s.VMC.Round {
				s.VMC.Round = round.N
			}
		})
	}
	return a.vmcChatMade(q, l, job, round, round.Fresh, "")
}

// vmcChatOnReply keeps a round on the reply it pictures (vmc_round) and on the chat (its newest round), and
// a line on the reply's line: only on the reply it was queued for, unless the chat was written again
// meanwhile (Write again of it, or a message changed before it).
func (a *App) vmcChatOnReply(q *vmcChatQueue, job *vmcChatJob, round int, note string) {
	saved := false
	_, _ = a.sessions.Edit(job.session, func(s *Session) {
		if round > 0 && s.VMC != nil && round > s.VMC.Round {
			s.VMC.Round = round
		}
		i := job.message
		if i < 0 || i >= len(s.Messages) {
			return
		}
		m := &s.Messages[i]
		if m.Role != "assistant" || m.Status == "pending" || !m.At.Equal(job.at) || (m.Content != job.reply && m.AsWritten != job.reply) {
			return
		}
		if round > 0 {
			m.VMCRound = round
			saved = true
		}
		if note != "" && !strings.Contains(m.Note, note) {
			m.Note = strings.TrimSpace(m.Note + " " + note)
		}
	})
	if saved {
		q.mu.Lock()
		q.marks[job.message] = vmcChatMark{at: job.at, round: round}
		q.mu.Unlock()
	}
}

// vmcChatRepair puts back the rounds this chat's jobs saved on its replies that a save of the chat from an
// older copy dropped since (a message started while a snap ran, say, saved with what it read before).
func (a *App) vmcChatRepair(q *vmcChatQueue, id string) {
	q.mu.Lock()
	marks := make(map[int]vmcChatMark, len(q.marks))
	for i, m := range q.marks {
		marks[i] = m
	}
	q.mu.Unlock()
	if len(marks) == 0 {
		return
	}
	lost := func(s *Session) bool {
		for i, mk := range marks {
			if i < len(s.Messages) {
				m := s.Messages[i]
				if m.Role == "assistant" && m.VMCRound == 0 && m.At.Equal(mk.at) {
					return true
				}
			}
		}
		return false
	}
	sess, err := a.sessions.Get(id)
	if err != nil || !lost(sess) {
		return
	}
	_, _ = a.sessions.Edit(id, func(s *Session) {
		for i, mk := range marks {
			if i < len(s.Messages) {
				m := &s.Messages[i]
				if m.Role == "assistant" && m.VMCRound == 0 && m.At.Equal(mk.at) {
					m.VMCRound = mk.round
					if s.VMC != nil && mk.round > s.VMC.Round {
						s.VMC.Round = mk.round
					}
				}
			}
		}
	})
}

// vmcChatChanged says whether the subject changed since the chat's visual memory last left it
// (vmcChatStandsAt): a reply that redoes what wasn't kept has changed it, and one that changes nothing after a
// round the ratchet couldn't put back hasn't. The subject is kept as a snap keeps it, into a folder of its
// own, and the sums compared.
func vmcChatChanged(ctx context.Context, l *VMCLedger, rec vmcChatRecord) (bool, error) {
	sum, err := vmcChatSumNow(ctx, l)
	if err != nil {
		return false, err
	}
	at, err := vmcChatStandsAt(l, rec)
	if err != nil {
		return false, err
	}
	return sum != at, nil
}

// vmcChatStandsAt is the sum of the subject as the chat's visual memory last left it: the last round's, or,
// for a round the ratchet didn't keep, as the chat's undo left it (vmcChatPutBackNote.Sum: the round kept,
// when everything went back); the round itself when nothing went back, or nothing was recorded (a page in a
// reply, a snap from a terminal).
func vmcChatStandsAt(l *VMCLedger, rec vmcChatRecord) (string, error) {
	_, last, err := l.Last()
	if err != nil {
		return "", err
	}
	if !last.Rejected {
		return last.StateSum, nil
	}
	if pb := rec.putBack(last.N); pb != nil && len(pb.Files) > 0 {
		if pb.Sum != "" {
			return pb.Sum, nil
		}
		if len(pb.Left) == 0 {
			if kept, err := l.Round(last.Base); err == nil {
				return kept.StateSum, nil
			}
		}
	}
	return last.StateSum, nil
}

// vmcChatSumNow is the sum of the subject as it is now, as a snap would keep it.
func vmcChatSumNow(ctx context.Context, l *VMCLedger) (string, error) {
	return l.SumNow(ctx) // summed where the files are, with no copy (a page: the page and what it names)
}

// ---------- the ratchet in a chat ----------

// vmcChatUndo puts back, after the ratchet didn't keep a reply's round, what that reply's model wrote of the
// subject (vmcChatPutBack), and says so for the reply's line: what wasn't kept and why, each file put back
// and each left as it is, and why. Back is the round the rejected one was compared with: the last round the
// ratchet kept, which the next round is compared with too. The switch and the ratchet are read again first:
// switched off while the round was pictured, nothing goes back. A reply's page isn't written back (it's in
// the reply): the next round goes on from the round kept. What was done is kept on the chat's record, for the
// next brief to say (put: nil for a reply's page).
func (a *App) vmcChatUndo(ctx context.Context, l *VMCLedger, job *vmcChatJob, rejected VMCRound) (string, *vmcChatPutBackNote) {
	head := fmt.Sprintf("The visual memory didn't keep round %d: %s.", rejected.N, vmcChatWhyRejected(rejected))
	sess, err := a.sessions.Get(job.session)
	if err != nil {
		return head, nil
	}
	if sess.VMC != nil && sess.VMC.Subject == vmcChatReplyPage {
		return head + fmt.Sprintf(" Its next round is compared with round %d's page.", rejected.Base), nil
	}
	note := &vmcChatPutBackNote{Round: rejected.N, Back: rejected.Base}
	switch reply, ok := vmcChatReplyOf(sess, job); {
	case sess.VMC == nil || !sess.VMC.On:
		note.Why = "the visual memory was switched off while round " + strconv.Itoa(rejected.N) + " was pictured"
	case !sess.VMC.Ratchet:
		note.Why = "the ratchet was switched off while round " + strconv.Itoa(rejected.N) + " was pictured"
	case !ok:
		note.Why = "the reply was written again since"
	default:
		if n, _, err := l.Last(); err != nil || n != rejected.N {
			note.Why = "a later round was made meanwhile"
			break
		}
		res, err := vmcChatPutBack(ctx, l, rejected, rejected.Base, vmcChatWrote(reply))
		note.Files, note.Left = res.Written, res.Left
		if err != nil {
			log.Printf("vmc: chat %s: putting %s back: %v", sess.ID, l.Rig.Subject, err)
			note.Why = "it couldn't: " + strings.TrimSuffix(strings.TrimSpace(err.Error()), ".")
		}
		if len(note.Files) > 0 {
			if sum, err := vmcChatSumNow(ctx, l); err == nil {
				note.Sum = sum // where the subject stands now: the next reply that changes nothing makes no round
			}
		}
	}
	if err := vmcChatEditRecord(sess.Folder, func(rec *vmcChatRecord) {
		if rec.Chat == "" {
			rec.Chat = sess.ID
		}
		rec.PutBacks = append(slices.DeleteFunc(rec.PutBacks, func(p vmcChatPutBackNote) bool { return p.Round == rejected.N }), *note)
	}); err != nil {
		log.Printf("vmc: chat %s: keeping what was put back: %v", sess.ID, err)
	}
	return head + " " + vmcChatPutBackWords(*note), note
}

// vmcChatReplyOf is the reply a job was queued for, as the chat has it now: still there, saved, the same
// reply (not one written in its place since).
func vmcChatReplyOf(sess *Session, job *vmcChatJob) (SessionMessage, bool) {
	i := job.message
	if i < 0 || i >= len(sess.Messages) {
		return SessionMessage{}, false
	}
	m := sess.Messages[i]
	if m.Role != "assistant" || m.Status == "pending" || !m.At.Equal(job.at) || (m.Content != job.reply && m.AsWritten != job.reply) {
		return SessionMessage{}, false
	}
	return m, true
}

// vmcChatWrote is what a reply's own tools left in its chat's folder: each file's path there (lower case,
// with slashes) and the SHA-256 of what the last write_file or edit_file of it in the reply left
// (ToolCall.File and Sum). A model with no tools (an Ollama chat) writes nothing itself.
func vmcChatWrote(m SessionMessage) map[string]string {
	out := map[string]string{}
	for _, r := range m.Rounds {
		for _, c := range r.Calls {
			if c.File != "" && c.Sum != "" && !c.Error {
				out[vmcChatFileKey(c.File)] = c.Sum
			}
		}
	}
	return out
}

func vmcChatFileKey(p string) string {
	return strings.ToLower(path.Clean(strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")))
}

// vmcChatWhyRejected says why the ratchet didn't keep a round, in its own words (the round's note "Not kept
// by the ratchet: …"), else what settled it changed, else plainly.
func vmcChatWhyRejected(r VMCRound) string {
	for _, n := range r.Notes {
		if why, ok := strings.CutPrefix(n, "Not kept by the ratchet: "); ok && strings.TrimSpace(why) != "" {
			return strings.TrimSuffix(strings.TrimSpace(why), ".")
		}
	}
	if len(r.Broken) > 0 {
		var parts []string
		for i, b := range r.Broken {
			if i == 3 {
				parts = append(parts, fmt.Sprintf("and %d more", len(r.Broken)-3))
				break
			}
			parts = append(parts, fmt.Sprintf("%s, settled in round %d", b.Part, b.Since))
		}
		return "it changed what was settled (" + strings.Join(parts, "; ") + ")"
	}
	return "it went backwards"
}

// vmcChatPutBackWords says on a reply's line what the ratchet's undo did: every file put back, every one
// left as it is and why, or why nothing went back.
func vmcChatPutBackWords(n vmcChatPutBackNote) string {
	var s strings.Builder
	if len(n.Files) > 0 {
		var paths []string
		for _, f := range n.Files {
			paths = append(paths, f.Path)
		}
		it := "it"
		if len(paths) > 1 {
			it = "them"
		}
		fmt.Fprintf(&s, "Chimera put %s back as round %d had %s (round %d's versions are kept in the visual memory).", vmcChatAnd(paths), n.Back, it, n.Round)
	}
	if left := vmcChatLeftWords(n.Left, n.Round, n.Back); left != "" {
		if s.Len() == 0 {
			s.WriteString("Chimera put nothing back: ")
			s.WriteString(left)
		} else {
			s.WriteString(" It left ")
			s.WriteString(strings.TrimPrefix(left, "it left "))
		}
	} else if s.Len() == 0 {
		why := n.Why
		if why == "" {
			why = "this reply didn't write any of the subject's files itself"
		}
		s.WriteString("Chimera put nothing back: " + why + ".")
		return s.String()
	}
	if n.Why != "" && len(n.Files) > 0 {
		s.WriteString(" It stopped there: " + n.Why + ".") // it couldn't write the next one
	}
	return s.String()
}

// vmcChatLeftWords says why files were left as they are, a sentence each kind of why: "it left a.png as it
// is, since this reply didn't write it itself (Chimera puts back only what a reply wrote)."
func vmcChatLeftWords(left []vmcChatLeftFile, round, back int) string {
	return vmcChatLeftWordsFor(left, round, back, "this reply")
}

// vmcChatLeftWordsFor is vmcChatLeftWords for the reply called who ("this reply", "round 3's reply").
func vmcChatLeftWordsFor(left []vmcChatLeftFile, round, back int, who string) string {
	by := map[string][]string{}
	var order []string
	for _, f := range left {
		if by[f.Why] == nil {
			order = append(order, f.Why)
		}
		by[f.Why] = append(by[f.Why], f.Path)
	}
	var out []string
	for _, why := range order {
		paths, one := by[why], len(by[why]) == 1
		pick := func(a, b string) string {
			if one {
				return a
			}
			return b
		}
		what := vmcChatAnd(paths)
		switch why {
		case vmcChatLeftNotWritten:
			out = append(out, fmt.Sprintf("%s as %s, since %s didn't write %s itself (Chimera puts back only what a reply wrote)", what, pick("it is", "they are"), who, pick("it", "them")))
		case vmcChatLeftChanged:
			out = append(out, fmt.Sprintf("%s as %s, since %s changed after %s wrote %s", what, pick("it is", "they are"), pick("it", "they"), who, pick("it", "them")))
		case vmcChatLeftNew:
			out = append(out, fmt.Sprintf("%s, which round %d made (%s wasn't there in round %d)", what, round, pick("it", "they"), back))
		case vmcChatLeftGone:
			out = append(out, fmt.Sprintf("%s out, since %s gone", what, pick("it's", "they're")))
		default:
			out = append(out, fmt.Sprintf("%s as %s, since Chimera never writes through a link", what, pick("it is", "they are")))
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "it left " + strings.Join(out, "; and ") + "."
}

// vmcChatAnd is names in a list: "a", "a and b", "a, b and c".
func vmcChatAnd(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// vmcChatPutBackResult is what vmcChatPutBack did: the files it put back, with the SHA-256 of what each
// holds now, and the subject's files a round changed that it left as they are, and why.
type vmcChatPutBackResult struct {
	Written []vmcChatFileSum
	Left    []vmcChatLeftFile
}

// vmcChatPutBack writes back, as round back kept them, the subject's own files (vmcChatOwnFiles) that the
// rejected round's reply wrote with its tools (wrote: vmcChatWrote) and that still hold what it wrote: never
// a file someone else changed (the person between messages, say: it isn't the reply's to undo), never one a
// renderer built, never one the round made that wasn't there before (it stays), never through a link or out
// of the project. Each file is checked again just before it's written. The rejected version stays in its
// round's state/. The subject's other files the round changed are left as they are, and said.
func vmcChatPutBack(ctx context.Context, l *VMCLedger, rejected VMCRound, back int, wrote map[string]string) (vmcChatPutBackResult, error) {
	var res vmcChatPutBackResult
	root, err := filepath.EvalSymlinks(l.Project)
	if err != nil {
		return res, err
	}
	for _, rel := range vmcChatOwnFiles(l, rejected.N, back) {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		if !vmcChatPlainRel(rel) {
			continue
		}
		was, wasErr := os.ReadFile(filepath.Join(l.StateDir(back), filepath.FromSlash(rel)))
		then, thenErr := os.ReadFile(filepath.Join(l.StateDir(rejected.N), filepath.FromSlash(rel)))
		if wasErr == nil && thenErr == nil && bytes.Equal(was, then) || wasErr != nil && thenErr != nil {
			continue // the round didn't change it
		}
		sum, wroteIt := wrote[vmcChatFileKey(rel)]
		if !wroteIt {
			res.Left = append(res.Left, vmcChatLeftFile{Path: rel, Why: vmcChatLeftNotWritten})
			continue
		}
		dst := filepath.Join(root, filepath.FromSlash(rel))
		parent, err := filepath.EvalSymlinks(filepath.Dir(dst))
		if err != nil || !vmcInside(root, parent) {
			res.Left = append(res.Left, vmcChatLeftFile{Path: rel, Why: vmcChatLeftLink})
			continue
		}
		st, err := os.Lstat(dst)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			res.Left = append(res.Left, vmcChatLeftFile{Path: rel, Why: vmcChatLeftGone})
			continue
		case err != nil:
			return res, err
		case !st.Mode().IsRegular():
			res.Left = append(res.Left, vmcChatLeftFile{Path: rel, Why: vmcChatLeftLink})
			continue
		}
		if wasErr != nil {
			res.Left = append(res.Left, vmcChatLeftFile{Path: rel, Why: vmcChatLeftNew})
			continue
		}
		cur, err := os.ReadFile(dst)
		if err != nil {
			return res, err
		}
		if vmcChatSum(cur) != sum {
			res.Left = append(res.Left, vmcChatLeftFile{Path: rel, Why: vmcChatLeftChanged})
			continue
		}
		if bytes.Equal(cur, was) {
			continue // as round back had it already
		}
		if err := vmcAtomicWrite(dst, was); err != nil {
			return res, err
		}
		_ = os.Chmod(dst, st.Mode().Perm()) // as it was (a script that runs stays one)
		res.Written = append(res.Written, vmcChatFileSum{Path: rel, Sum: vmcChatSum(was)})
	}
	return res, nil
}

func vmcChatSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// vmcChatOwnFiles are the subject's own files as two rounds kept them (paths in the project, with slashes,
// sorted): the subject itself; for a page, the files it loads (vmcChatAssetsFrom: its tags', its styles' and
// its scripts' addresses), not the rest of its folder; for a script, its Python sources, never the scene
// built from them (state.blend), nor data files beside it; for a 3D model, what it loads. The person's
// other files in the folder are never the subject's.
func vmcChatOwnFiles(l *VMCLedger, rounds ...int) []string {
	subject := path.Clean(strings.ReplaceAll(l.Rig.Subject, "\\", "/"))
	set := map[string]bool{subject: true}
	for _, n := range rounds {
		state := l.StateDir(n)
		switch l.Rig.Kind {
		case "page":
			if page, err := os.ReadFile(filepath.Join(state, filepath.FromSlash(subject))); err == nil {
				for _, a := range vmcChatAssetsFrom(state, path.Dir(subject), string(page)) {
					set[a.rel] = true
				}
			}
		case "script":
			for _, rel := range vmcChatFilesIn(state) {
				if strings.EqualFold(path.Ext(rel), ".py") {
					set[rel] = true
				}
			}
		case "glb":
			for _, rel := range vmcChatFilesIn(state) {
				if rel != "state.blend" {
					set[rel] = true
				}
			}
		}
	}
	out := make([]string, 0, len(set))
	for rel := range set {
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}

// vmcChatFilesIn are the plain files under a kept state, by their paths there (with slashes): not Chimera's
// own notes beside them (hidden names).
func vmcChatFilesIn(state string) []string {
	var out []string
	_ = filepath.WalkDir(state, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p != state && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if rel, err := filepath.Rel(state, p); err == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	return out
}

// vmcChatPlainRel says whether a path (with slashes) climbs out of nothing and names nothing hidden.
func vmcChatPlainRel(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return false
		}
	}
	return true
}

// vmcChatShort is s on one line, at most n characters, cut between words with "…".
func vmcChatShort(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n-1])
	if i := strings.LastIndex(cut, " "); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:") + "…"
}

// vmcChatSentence ends a reason with a full stop (an error's words don't).
func vmcChatSentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if r := []rune(s); r[0] >= 'a' && r[0] <= 'z' {
		s = strings.ToUpper(s[:1]) + s[1:]
	}
	if !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, "?") && !strings.HasSuffix(s, ")") {
		s += "."
	}
	return s
}

// ---------- what can be the subject ----------

// vmcChatSubject is something in a chat that its visual memory can keep: a file in its folder (path, with
// slashes) or its newest page in a reply ("reply-page"), its kind, and when it last changed. Named and Runs
// are for Chimera's own pick (vmcChatCandidates): the person's own messages name it, and it's a script that
// runs another of them (vmcChatMarkRunners).
type vmcChatSubject struct {
	Path  string    `json:"path"`
	Kind  string    `json:"kind"`
	At    time.Time `json:"at"`
	Named bool      `json:"-"`
	Runs  bool      `json:"-"`
}

// vmcChatSubjects is what in a chat can be its visual memory's subject, newest first: the files of its
// folder that can be (vmcDetectKind: .blend files, Blender scripts, pages, 3D models, pictures), and
// "reply-page" when a reply holds a whole page. Hidden folders, script runs (runs/) and turntables are
// left out. fresh looks at the folder now (a job, after a reply that may have just made the file); else a
// look a moment old will do (the page asks often).
func vmcChatSubjects(sess *Session, fresh bool) []vmcChatSubject {
	var out []vmcChatSubject
	if at, ok := vmcChatPageAt(sess.Messages); ok {
		out = append(out, vmcChatSubject{Path: vmcChatReplyPage, Kind: "page", At: sess.Messages[at].At})
	}
	if sess.Folder != "" {
		out = append(out, vmcChatFolderSubjects(sess.Folder, fresh)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if len(out) > vmcChatListMax {
		out = out[:vmcChatListMax]
	}
	return out
}

var vmcChatScanned = struct {
	sync.Mutex
	m map[string]vmcChatScan
}{m: map[string]vmcChatScan{}}

type vmcChatScan struct {
	at       time.Time
	subjects []vmcChatSubject
}

var vmcChatSubjectExts = map[string]bool{".blend": true, ".py": true, ".html": true, ".htm": true, ".glb": true, ".gltf": true,
	".obj": true, ".fbx": true, ".stl": true, ".ply": true, ".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".heic": true,
	".tif": true, ".tiff": true}

// vmcChatFolderSubjects is the files of a folder that can be a subject: as they are now when fresh, else as
// a look less than vmcChatScanTime old found them.
func vmcChatFolderSubjects(folder string, fresh bool) []vmcChatSubject {
	vmcChatScanned.Lock()
	if c, ok := vmcChatScanned.m[folder]; ok && !fresh && time.Since(c.at) < vmcChatScanTime {
		vmcChatScanned.Unlock()
		return append([]vmcChatSubject(nil), c.subjects...)
	}
	vmcChatScanned.Unlock()
	var out []vmcChatSubject
	root, err := filepath.EvalSymlinks(folder)
	if err == nil {
		seen := 0
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if seen++; seen > vmcChatScanMax || len(out) >= vmcChatListMax {
				return filepath.SkipAll
			}
			if p == root {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			name := d.Name()
			if strings.HasPrefix(name, ".") || d.Type()&fs.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if rel == "runs" || strings.HasSuffix(name, "-turntable") || strings.Count(rel, "/") >= 6 {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || !vmcChatSubjectExts[strings.ToLower(filepath.Ext(name))] {
				return nil
			}
			kind, err := vmcDetectKind(p)
			if err != nil {
				return nil
			}
			at := time.Time{}
			if info, err := d.Info(); err == nil {
				at = info.ModTime()
			}
			out = append(out, vmcChatSubject{Path: rel, Kind: kind, At: at})
			return nil
		})
	}
	vmcChatScanned.Lock()
	vmcChatScanned.m[folder] = vmcChatScan{at: time.Now(), subjects: out}
	vmcChatScanned.Unlock()
	return append([]vmcChatSubject(nil), out...)
}

// vmcChatPick is the subject a chat's visual memory takes when none was chosen: of the folder's files the
// likeliest by vmcChatCompare, and of those alike the newest; then the page in a reply, when there's one,
// weighed against that file as before: it goes when it's of a likelier kind, or of the same and newer.
func vmcChatPick(subjects []vmcChatSubject) string {
	best := -1
	for _, page := range []bool{false, true} {
		for i, s := range subjects {
			if (s.Path == vmcChatReplyPage) != page {
				continue
			}
			if best < 0 {
				best = i
			} else if c := vmcChatCompare(s, subjects[best]); c < 0 || c == 0 && s.At.After(subjects[best].At) {
				best = i
			}
		}
	}
	if best < 0 {
		return ""
	}
	return subjects[best].Path
}

// vmcChatCompare orders two subjects by how likely each is to be what a chat works on, recency aside: below
// 0 when a is likelier, 0 when they're alike. The likelier kind first: what a chat works on (a .blend, a
// Blender script, a page, a reply's page) before a 3D model, and a 3D model before a picture (a folder's
// newest file is often a reference photo, or a model a game loads, named or not). Of one kind, a file the
// person named in their own messages ("a script called excavator.py") before one they didn't; then a script
// that runs another of them (a check a model wrote that runs its work and renders it) after the rest. The page
// in a reply is weighed by its kind alone, as before: it has no name, and it's the newest work of a chat whose
// page went into the file it named once and has changed in the replies since.
func vmcChatCompare(a, b vmcChatSubject) int {
	if d := vmcChatRank(a.Kind) - vmcChatRank(b.Kind); d != 0 || a.Path == vmcChatReplyPage || b.Path == vmcChatReplyPage {
		return d
	}
	switch {
	case a.Named != b.Named:
		if a.Named {
			return -1
		}
		return 1
	case a.Runs != b.Runs:
		if b.Runs {
			return -1
		}
		return 1
	}
	return 0
}

// vmcChatRank is how likely a kind of subject is to be what a chat works on: lower is likelier.
func vmcChatRank(kind string) int {
	switch kind {
	case "blend", "script", "page":
		return 0
	case "glb":
		return 1
	}
	return 2
}

// vmcChatPickFor is the subject Chimera picks for a chat by itself (vmcChatPick), among what can be one now
// (vmcChatCandidates) that changed after since (all of them, for a zero time).
func vmcChatPickFor(sess *Session, since time.Time) string {
	return vmcChatPick(vmcChatSince(vmcChatCandidates(sess), since))
}

// vmcChatRepickTo is what the visual memory of a subject Chimera picked (kind: its ledger's) gives way to
// (vmcChatRepick): the pick among what changed after since, when it's no less likely to be the work than the
// subject is (vmcChatCompare: never from a file the person named to another file they didn't, nor to a script
// that runs it); "" for none.
func vmcChatRepickTo(sess *Session, subject, kind string, since time.Time) string {
	all := vmcChatCandidates(sess)
	pick := vmcChatPick(vmcChatSince(all, since))
	if pick == "" || pick == subject {
		return ""
	}
	to, now := vmcChatSubject{Path: pick, Kind: vmcChatKindOf(sess, pick)}, vmcChatSubject{Path: subject, Kind: kind}
	for _, s := range all {
		switch s.Path {
		case pick:
			to.Named, to.Runs = s.Named, s.Runs
		case subject:
			now.Named, now.Runs = s.Named, s.Runs
		}
	}
	if vmcChatCompare(to, now) > 0 {
		return ""
	}
	return pick
}

// vmcChatSince is those of subjects that changed after since (all of them, for a zero time).
func vmcChatSince(subjects []vmcChatSubject, since time.Time) []vmcChatSubject {
	if since.IsZero() {
		return subjects
	}
	var out []vmcChatSubject
	for _, s := range subjects {
		if s.At.After(since) {
			out = append(out, s)
		}
	}
	return out
}

// vmcChatCandidates is what Chimera may picture in a chat by itself: what can be its subject (vmcChatSubjects)
// but the pictures the person attached to a message (a reference photo, a target they mean to show), which is
// the subject only when they choose it. Each is marked Named when the person's own messages name it, and Runs
// when it's a script that runs another of them (vmcChatMarkRunners).
func vmcChatCandidates(sess *Session) []vmcChatSubject {
	attached := vmcChatAttachedPictures(sess)
	words, folders := vmcChatPersonsWords(sess.Messages), vmcChatFolderNames(sess.Folder)
	var out []vmcChatSubject
	for _, s := range vmcChatSubjects(sess, true) {
		if s.Kind == "picture" && attached[strings.ToLower(s.Path)] {
			continue
		}
		s.Named = s.Path != vmcChatReplyPage && vmcChatNamed(words, folders, s.Path)
		out = append(out, s)
	}
	vmcChatMarkRunners(sess.Folder, out)
	return out
}

// ---------- the files the person names ----------

// vmcChatPersonsWords is what the person wrote in a chat, their own messages' words alone: not Chimera's own
// messages (after it made characters) or its lines on theirs, nor the model's replies, which name the files a
// model made for itself ("I wrote check_framing.py to render it"). Lower case, a backslash as a slash.
func vmcChatPersonsWords(msgs []SessionMessage) string {
	var b strings.Builder
	for _, m := range msgs {
		if m.Role == "user" && m.By != byChimera {
			b.WriteString(m.Content)
			b.WriteByte('\n')
		}
	}
	return strings.ReplaceAll(strings.ToLower(b.String()), "\\", "/")
}

// vmcChatNamed says whether words (vmcChatPersonsWords) name a file of the chat's folder, rel there: by its
// path there ("site/index.html", "./site/index.html", or after the folder's own path, folders), or by its
// own name ("index.html"); never as part of a longer name ("my_excavator.py", "excavator.py.bak") or of a path
// to another folder ("old/excavator.py").
func vmcChatNamed(words string, folders []string, rel string) bool {
	rel = strings.ToLower(rel)
	names := []string{rel}
	if base := path.Base(rel); base != rel {
		names = append(names, base)
	}
	for _, name := range names {
		for from := 0; from < len(words); {
			i := strings.Index(words[from:], name)
			if i < 0 {
				break
			}
			i += from
			if vmcChatNameStarts(words, i, name == rel, folders) && vmcChatNameEnds(words, i+len(name)) {
				return true
			}
			from = i + 1
		}
	}
	return false
}

// vmcChatNameStarts says whether a name found at i in words begins there: not after a letter, digit, "_",
// "-" or "." of a longer name. After a slash it's a file in some folder: only the file's whole path in the
// chat's folder (whole) names it there, after "./" or the folder's own path.
func vmcChatNameStarts(words string, i int, whole bool, folders []string) bool {
	if i == 0 {
		return true
	}
	before := words[:i]
	r, _ := utf8.DecodeLastRuneInString(before)
	if r != '/' {
		return !vmcChatNameRune(r) && r != '.'
	}
	if !whole {
		return false
	}
	if rest, ok := strings.CutSuffix(before, "./"); ok {
		p, _ := utf8.DecodeLastRuneInString(rest)
		return rest == "" || !vmcChatNameRune(p) && p != '.' && p != '/'
	}
	for _, f := range folders {
		if strings.HasSuffix(before, f+"/") {
			return true
		}
	}
	return false
}

// vmcChatNameEnds says whether a name found in words ends at j: not before a letter, digit, "_", "-" or "/",
// nor a "." that goes on ("excavator.py.bak"; a full stop ends it).
func vmcChatNameEnds(words string, j int) bool {
	r, n := utf8.DecodeRuneInString(words[j:])
	if r == '.' {
		next, _ := utf8.DecodeRuneInString(words[j+n:])
		return !vmcChatNameRune(next)
	}
	return !vmcChatNameRune(r) && r != '/'
}

func vmcChatNameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-'
}

// vmcChatFolderNames are the ways the chat folder's own path may be written before a file's path in it, lower
// case with slashes: as the chat keeps it, as the disk has it (links followed), and from ~ in the home folder.
func vmcChatFolderNames(folder string) []string {
	if folder == "" {
		return nil
	}
	var out []string
	add := func(p string) {
		if p = strings.TrimRight(strings.ToLower(filepath.ToSlash(p)), "/"); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	add(folder)
	if real, err := filepath.EvalSymlinks(folder); err == nil {
		add(real)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		h := strings.ToLower(filepath.ToSlash(home)) + "/"
		for _, p := range slices.Clone(out) {
			if rest, ok := strings.CutPrefix(p, h); ok {
				add("~/" + rest)
			}
		}
	}
	return out
}

// ---------- a script that runs another ----------

var (
	vmcChatRunPathRe = regexp.MustCompile(`\brun_path\s*\(`)
	vmcChatRunMainRe = regexp.MustCompile(`\brun_name\s*=\s*["']__main__["']`)
	vmcChatQuotedRe  = regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'`)
)

// vmcChatMarkRunners marks the Blender scripts among subjects that run another of them (Runs): a check a
// model wrote for itself that runs its work and renders it pictures the same scene under another name, or
// nothing at all once it stops running it. Only runpy's run_path counts, as a statement of its own or run as
// __main__, with the other's file named in a string; and only a script that runs exactly one of them and is
// smaller than it: one that runs several is putting a scene together from its parts, and one bigger than what
// it runs is the work, running a helper. exec(open(…).read()) doesn't count: it's as often how a script loads
// another's functions.
func vmcChatMarkRunners(folder string, subjects []vmcChatSubject) {
	var scripts []string
	for _, s := range subjects {
		if s.Kind == "script" {
			scripts = append(scripts, s.Path)
		}
	}
	if len(scripts) < 2 || folder == "" {
		return
	}
	for i, s := range subjects {
		if s.Kind != "script" {
			continue
		}
		full, err := vmcSafeRel(folder, s.Path)
		if err != nil {
			continue
		}
		runs := vmcChatRunsWhat(string(readHead(full, 1<<20)), scripts)
		if len(runs) != 1 {
			continue
		}
		other, err := vmcSafeRel(folder, runs[0])
		if err != nil {
			continue
		}
		mine, err1 := os.Stat(full)
		theirs, err2 := os.Stat(other)
		subjects[i].Runs = err1 == nil && err2 == nil && mine.Size() < theirs.Size()
	}
}

// vmcChatRunsWhat is which of scripts (paths in the chat's folder) a script's code src runs with run_path, as
// vmcChatMarkRunners counts it. A call whose result is kept (ns = runpy.run_path("kit.py")) loads another
// script's functions rather than running it, unless it runs it as __main__.
func vmcChatRunsWhat(src string, scripts []string) []string {
	var out []string
	for _, m := range vmcChatRunPathRe.FindAllStringIndex(src, -1) {
		lead := src[strings.LastIndexByte(src[:m[0]], '\n')+1 : m[0]]
		if strings.Contains(lead, "#") {
			continue // in a comment
		}
		args, ok := vmcChatCallArgs(src, m[1])
		if !ok {
			continue
		}
		if l := strings.TrimSpace(lead); l != "" && l != "runpy." && !vmcChatRunMainRe.MatchString(args) {
			continue
		}
		for _, q := range vmcChatQuotedRe.FindAllString(args, -1) {
			lit := strings.ToLower(strings.ReplaceAll(q[1:len(q)-1], "\\", "/"))
			if p := vmcChatScriptNamed(lit, scripts); p != "" && !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// vmcChatCallArgs is a call's arguments in Python code: from just after its "(" to the ")" that closes it,
// strings and comments passed over (ok false when it isn't closed within 4,000 characters).
func vmcChatCallArgs(src string, from int) (string, bool) {
	depth := 1
	for i := from; i < len(src) && i-from < 4000; i++ {
		switch c := src[i]; c {
		case '"', '\'':
			for i++; i < len(src) && src[i] != c && src[i] != '\n'; i++ {
				if src[i] == '\\' {
					i++
				}
			}
		case '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth == 0 {
				return src[from:i], true
			}
		}
	}
	return "", false
}

// vmcChatScriptNamed is the script of scripts that a string in a script's code (lower case, slashes) names:
// its path in the chat's folder, or a path that ends in it ("…/excavator.py"); the longest that fits, "" for
// none.
func vmcChatScriptNamed(lit string, scripts []string) string {
	best := ""
	for _, p := range scripts {
		if lp := strings.ToLower(p); (lit == lp || strings.HasSuffix(lit, "/"+lp)) && len(p) > len(best) {
			best = p
		}
	}
	return best
}

// vmcChatAttachedPictures are the pictures the person attached to the chat's messages, by their paths in its
// folder (lower case): those copied into the folder it has now.
func vmcChatAttachedPictures(sess *Session) map[string]bool {
	out := map[string]bool{}
	for _, m := range sess.Messages {
		if m.Role != "user" || m.AttachedIn != "" && filepath.Clean(m.AttachedIn) != filepath.Clean(sess.Folder) {
			continue
		}
		for _, f := range m.Attached {
			if f.Made == "" && (f.Kind == "picture" || vmcChatPictureExt(path.Ext(f.Path))) {
				out[strings.ToLower(path.Clean(f.Path))] = true
			}
		}
	}
	return out
}

// vmcChatKindOf is the kind of subject a chat's subject is: "page" for a reply's page, else the file's.
func vmcChatKindOf(sess *Session, subject string) string {
	if subject == vmcChatReplyPage {
		return "page"
	}
	if sess.Folder == "" {
		return ""
	}
	full, err := vmcSafeRel(sess.Folder, subject)
	if err != nil {
		return ""
	}
	kind, _ := vmcDetectKind(full)
	return kind
}

// vmcChatCheckSubject is a subject asked for (POST .../vmc), as the chat keeps it: "reply-page", or a file
// of its folder that can be one, by its path there (a full path inside the folder is taken too).
func vmcChatCheckSubject(sess *Session, subject string) (string, error) {
	subject = strings.TrimSpace(subject)
	if subject == "" || subject == vmcChatReplyPage {
		return subject, nil
	}
	if sess.Folder == "" {
		return "", errors.New("this chat has no folder: a file can be its visual memory's subject once it has one")
	}
	rel, err := cleanToolPath(sess.Folder, subject)
	if err != nil || rel == "" {
		return "", fmt.Errorf("%s isn't a file in this chat's folder", subject)
	}
	full, err := vmcSafeRel(sess.Folder, rel)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(full); err != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("%s isn't a file", rel)
	}
	if _, err := vmcDetectKind(full); err != nil {
		return "", err
	}
	return path.Clean(strings.ReplaceAll(rel, "\\", "/")), nil
}

// ---------- the reply's page ----------

// vmcChatPageAt is the reply holding the chat's newest whole page (newestPage: as the chat keeps it, your
// changes to its code in).
func vmcChatPageAt(msgs []SessionMessage) (int, bool) {
	now := newestPage(msgs)
	if now.Page == "" || now.At < 0 || now.At >= len(msgs) {
		return -1, false
	}
	return now.At, true
}

// vmcChatPageNow is the chat's newest page, put together with its reply's own scripts and styles as the
// chat's preview shows it (vmcChatBundled), and the reply it's in.
func vmcChatPageNow(msgs []SessionMessage) (string, int, bool) {
	now := newestPage(msgs)
	if now.Page == "" || now.At < 0 || now.At >= len(msgs) {
		return "", -1, false
	}
	return vmcChatBundled(msgs[now.At].Content, now.Page), now.At, true
}

// vmcChatFence is a fenced code block of a reply: its info string's first word (lower case), its code,
// and the nearest line above it that isn't blank.
type vmcChatFence struct {
	lang, code, above string
}

// vmcChatFences are a reply's closed fenced code blocks (``` or ~~~, indented three spaces at most, as
// md() in app.js reads them).
func vmcChatFences(content string) []vmcChatFence {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var out []vmcChatFence
	for i := 0; i < len(lines); i++ {
		if leadSpace(lines[i]) > 3 {
			continue
		}
		l := strings.TrimFunc(lines[i], mdSpace)
		var ch string
		switch {
		case strings.HasPrefix(l, "```"):
			ch = "`"
		case strings.HasPrefix(l, "~~~"):
			ch = "~"
		default:
			continue
		}
		fence := l[:len(l)-len(strings.TrimLeft(l, ch))]
		info := strings.TrimFunc(l[len(fence):], mdSpace)
		if ch == "`" && strings.Contains(info, "`") {
			continue // inline code, not a fence
		}
		j := i + 1
		for ; j < len(lines); j++ {
			t := strings.TrimFunc(lines[j], mdSpace)
			if leadSpace(lines[j]) <= 3 && strings.HasPrefix(t, fence) && strings.Trim(t, ch) == "" {
				break
			}
		}
		if j >= len(lines) {
			break // never closed: the reply was cut off in it
		}
		lang := ""
		if f := strings.Fields(info); len(f) > 0 {
			lang = strings.ToLower(f[0])
		}
		above := ""
		for k := i - 1; k >= 0 && k >= i-3; k-- {
			if t := strings.TrimSpace(lines[k]); t != "" {
				if !strings.HasPrefix(t, "```") && !strings.HasPrefix(t, "~~~") {
					above = t
				}
				break
			}
		}
		out = append(out, vmcChatFence{lang: lang, code: strings.Join(lines[i+1:j], "\n"), above: above})
		i = j
	}
	return out
}

var (
	vmcChatLoadsRe     = regexp.MustCompile(`(?i)<script[^>]*\bsrc=|<link[^>]*\bstylesheet`)
	vmcChatScriptSrcRe = regexp.MustCompile(`(?i)<script\b([^>]*)\bsrc=["']([^"']+)["']([^>]*)>\s*</script>`)
	vmcChatLinkRe      = regexp.MustCompile(`(?i)<link\b[^>]*\brel=["']?stylesheet["']?[^>]*>`)
	vmcChatHrefRe      = regexp.MustCompile(`(?i)\bhref=["']([^"']+)["']`)
	vmcChatModuleRe    = regexp.MustCompile(`(?i)\btype=["']module["']`)
	vmcChatFirstNameRe = regexp.MustCompile(`(?i)^\s*(?://|/\*|#|<!--)\s*([\w./-]+\.(?:m?js|css))\b`)
	vmcChatLabelRe     = regexp.MustCompile(`(?i)([\w./-]+\.(?:m?js|css))\b`)
	vmcChatSchemeRe    = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:|^//`)
	vmcChatScriptEndRe = regexp.MustCompile(`(?i)</script`)
	vmcChatStyleEndRe  = regexp.MustCompile(`(?i)</style`)
)

// vmcChatBundled is a reply's page with the reply's own scripts and styles put in, as the chat's preview
// shows it (bundledPage in app.js): a <script src> or stylesheet <link> naming a block of the same reply
// (by the file named above it, else by a first line naming it, else, when the page loads one script and
// the reply has one, that one) gets that block in its place.
func vmcChatBundled(reply, page string) string {
	if !vmcChatLoadsRe.MatchString(page) {
		return page
	}
	type block struct {
		code, name, kind string
		used             bool
	}
	var blocks []*block
	for _, f := range vmcChatFences(reply) {
		if strings.TrimSpace(f.code) == strings.TrimSpace(page) {
			continue
		}
		name := ""
		if len(f.above) < 120 {
			if m := vmcChatLabelRe.FindStringSubmatch(f.above); m != nil {
				name = m[1]
			}
		}
		if name == "" {
			first, _, _ := strings.Cut(f.code, "\n")
			if m := vmcChatFirstNameRe.FindStringSubmatch(first); m != nil {
				name = m[1]
			}
		}
		lowName := strings.ToLower(name)
		kind := ""
		switch {
		case strings.HasSuffix(lowName, ".css") || f.lang == "css":
			kind = "css"
		case strings.HasSuffix(lowName, ".js") || strings.HasSuffix(lowName, ".mjs") || f.lang == "js" || f.lang == "javascript" || f.lang == "mjs":
			kind = "js"
		}
		if kind == "" {
			continue
		}
		blocks = append(blocks, &block{code: f.code, name: path.Base(lowName), kind: kind})
		if name == "" {
			blocks[len(blocks)-1].name = ""
		}
	}
	count := func(kind string) int {
		n := 0
		for _, b := range blocks {
			if b.kind == kind {
				n++
			}
		}
		return n
	}
	local := func(u string) bool { return u != "" && !vmcChatSchemeRe.MatchString(u) }
	pick := func(kind, u string, alone bool) *block {
		base := u
		if i := strings.IndexAny(base, "?#"); i >= 0 {
			base = base[:i]
		}
		base = strings.ToLower(path.Base(base))
		for _, b := range blocks {
			if b.kind == kind && !b.used && b.name == base {
				return b
			}
		}
		if !alone {
			return nil
		}
		for _, b := range blocks {
			if b.kind == kind && !b.used && b.name == "" {
				return b
			}
		}
		for _, b := range blocks {
			if b.kind == kind && !b.used {
				return b
			}
		}
		return nil
	}
	var scripts [][]string
	for _, m := range vmcChatScriptSrcRe.FindAllStringSubmatch(page, -1) {
		if local(m[2]) {
			scripts = append(scripts, m)
		}
	}
	for _, m := range scripts {
		b := pick("js", m[2], len(scripts) == 1 && count("js") == 1)
		if b == nil {
			continue
		}
		b.used = true
		typ := ""
		if vmcChatModuleRe.MatchString(m[1] + m[3]) {
			typ = ` type="module"`
		}
		page = strings.Replace(page, m[0], "<script"+typ+">\n"+vmcChatScriptEndRe.ReplaceAllString(b.code, `<\/script`)+"\n</script>", 1)
	}
	type link struct{ tag, href string }
	var links []link
	for _, tag := range vmcChatLinkRe.FindAllString(page, -1) {
		if m := vmcChatHrefRe.FindStringSubmatch(tag); m != nil && local(m[1]) {
			links = append(links, link{tag, m[1]})
		}
	}
	for _, l := range links {
		b := pick("css", l.href, len(links) == 1 && count("css") == 1)
		if b == nil {
			continue
		}
		b.used = true
		page = strings.Replace(page, l.tag, "<style>\n"+vmcChatStyleEndRe.ReplaceAllString(b.code, `<\/style`)+"\n</style>", 1)
	}
	return page
}

var (
	vmcChatAttrRe = regexp.MustCompile(`(?i)\b(?:src|href|poster|data|data-src)\s*=\s*["']([^"'<>]+)["']`)
	vmcChatURLRe  = regexp.MustCompile(`(?i)url\(\s*["']?([^"')]+?)["']?\s*\)`)
	vmcChatStrRe  = regexp.MustCompile("[\"'`]([^\"'`\\s<>()]+\\.(?:png|jpe?g|gif|webp|avif|svg|glb|gltf|bin|obj|mtl|fbx|stl|ply|hdr|exr|ktx2|mp3|wav|ogg|m4a|mp4|webm|json|css|m?js|woff2?|ttf|otf|txt|csv))(?:[?#][^\"'`]*)?[\"'`]")
)

// vmcChatAsset is a file of the chat's folder that its page loads, by its path there (with slashes) and in
// full (links resolved, inside the folder).
type vmcChatAsset struct {
	rel, full string
}

// vmcChatAssets are the files of a chat's folder its page loads by a relative address: in its tags'
// src, href, poster and data, its CSS's url(), and the strings of its scripts that name a file (a game's
// "characters/knight.glb"), and what those name in turn (a stylesheet's pictures, a .gltf's buffers and
// textures). Only plain files inside the folder, nothing hidden, no link out; 50 MB and 500 files at most.
func vmcChatAssets(folder, page string) []vmcChatAsset {
	return vmcChatAssetsFrom(folder, ".", page)
}

// vmcChatAssetsFrom is vmcChatAssets for a page in a folder of root (pageDir, with slashes: "." at its top):
// the files its addresses name, by their paths in root.
func vmcChatAssetsFrom(folder, pageDir, page string) []vmcChatAsset {
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil
	}
	var out []vmcChatAsset
	seen := map[string]bool{path.Join(pageDir, "index.html"): true}
	var total int64
	// look reads text for addresses, each relative to base (a folder of the chat's, with slashes).
	var look func(text, base string, depth int)
	look = func(text, base string, depth int) {
		var refs []string
		for _, re := range []*regexp.Regexp{vmcChatAttrRe, vmcChatURLRe, vmcChatStrRe} {
			for _, m := range re.FindAllStringSubmatch(text, -1) {
				refs = append(refs, m[1])
			}
		}
		for _, ref := range refs {
			rel, ok := vmcChatAssetRel(base, ref)
			if !ok || seen[rel] || len(out) >= vmcChatAssetMax {
				continue
			}
			seen[rel] = true
			full, err := insideFolder(root, rel)
			if err != nil {
				continue
			}
			st, err := os.Stat(full)
			if err != nil || !st.Mode().IsRegular() || total+st.Size() > vmcChatPageMax {
				continue
			}
			total += st.Size()
			out = append(out, vmcChatAsset{rel: rel, full: full})
			if depth >= 2 {
				continue
			}
			switch ext := strings.ToLower(path.Ext(rel)); ext {
			case ".css", ".gltf", ".mtl":
				if b, err := os.ReadFile(full); err == nil && len(b) < 8<<20 {
					look(string(b), path.Dir(rel), depth+1) // their addresses are their own folder's
				}
			case ".js", ".mjs", ".json":
				if b, err := os.ReadFile(full); err == nil && len(b) < 8<<20 {
					look(string(b), pageDir, depth+1) // a script's are the page's
				}
			}
		}
	}
	look(page, pageDir, 0)
	return out
}

// vmcChatAssetRel is an address a page names as a path in the chat's folder, from base: none for another
// site's, an absolute one, data or blob, or one that climbs out or names something hidden.
func vmcChatAssetRel(base, ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	if i := strings.IndexAny(ref, "?#"); i >= 0 {
		ref = ref[:i]
	}
	if ref == "" || vmcChatSchemeRe.MatchString(ref) || strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "\\") {
		return "", false
	}
	if u, err := url.PathUnescape(ref); err == nil {
		ref = u
	}
	rel := path.Clean(path.Join(base, strings.ReplaceAll(ref, "\\", "/")))
	if !vmcChatPlainRel(rel) {
		return "", false
	}
	return rel, true
}

// vmcChatWritePage writes a chat's page where its visual memory keeps it, project (the folder's
// .vmc/reply-page): index.html, and the folder's files it loads beside it, laid out as in the folder, so it
// pictures as the chat shows it. Files there it no longer loads go. Nothing is written through a link.
func vmcChatWritePage(folder, project, page string) error {
	for _, d := range []string{filepath.Join(folder, ".vmc"), project} {
		if st, err := os.Lstat(d); err == nil && st.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s is a link", filepath.Base(d))
		}
	}
	if err := os.MkdirAll(project, 0o755); err != nil {
		return err
	}
	index := filepath.Join(project, "index.html")
	if b, err := os.ReadFile(index); err != nil || string(b) != page {
		if err := vmcAtomicWrite(index, []byte(page)); err != nil {
			return err
		}
	}
	keep := map[string]bool{"index.html": true}
	for _, a := range vmcChatAssets(folder, page) {
		dst := filepath.Join(project, filepath.FromSlash(a.rel))
		if st, err := os.Lstat(dst); err == nil && !st.Mode().IsRegular() {
			continue
		}
		keep[a.rel] = true
		if !vmcSameBytes(a.full, dst) {
			if err := vmcCopyFile(a.full, dst); err != nil {
				return err
			}
		}
	}
	// What the page no longer loads goes, and the folders left empty.
	var dirs []string
	_ = filepath.WalkDir(project, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == project {
			return nil
		}
		rel, _ := filepath.Rel(project, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		if !keep[rel] {
			os.Remove(p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		os.Remove(dirs[i]) // only an empty one goes
	}
	return nil
}

// ---------- what the page is given ----------

// vmcChatRound is a round as the page gets it: the contract's fields, and the addresses of its pictures.
type vmcChatRound struct {
	Round     int                `json:"round"`
	At        time.Time          `json:"at"`
	Asked     VMCAsked           `json:"asked"`
	Changes   []VMCChange        `json:"changes"`
	Broken    []VMCBroken        `json:"broken"`
	Score     map[string]float64 `json:"score,omitempty"`
	Rejected  bool               `json:"rejected"`
	Best      bool               `json:"best"`
	Views     map[string]string  `json:"views"`              // a view's name to its clay picture's address
	Outlined  map[string]string  `json:"outlined,omitempty"` // a view's name to what changed, outlined
	Message   int                `json:"message"`            // the reply it pictures, -1 for none (round 0, a snap by hand)
	Base      int                `json:"base"`
	Settled   []string           `json:"settled,omitempty"`
	Unsettled []string           `json:"unsettled,omitempty"`
	Open      []string           `json:"open,omitempty"`
	Claims    []VMCClaim         `json:"claims,omitempty"`
	Note      string             `json:"note,omitempty"`
	Notes     []string           `json:"notes,omitempty"`
	Fresh     *bool              `json:"fresh,omitempty"` // a snap by hand's answer: whether it made the round
	// PutBack is what the chat's ratchet put back of a round it didn't keep (its files, those it left and why,
	// or why nothing went back): only what's listed went back.
	PutBack *vmcChatPutBackNote `json:"put_back,omitempty"`
	// BackAndForth is what the round put back in the cube grid as an earlier round had it (vmc_grid.go).
	BackAndForth []VMCBackForth `json:"back_and_forth,omitempty"`
}

// vmcChatView is GET /api/sessions/{id}/vmc: the switch, what it's of, what's going on, and the ledger.
type vmcChatView struct {
	On           bool              `json:"on"`
	Subject      string            `json:"subject"`
	Kind         string            `json:"kind"`
	Dir          string            `json:"dir,omitempty"`
	Ratchet      bool              `json:"ratchet"`
	Round        int               `json:"round"` // the newest round, -1 for none
	Snapping     bool              `json:"snapping"`
	SnapFor      int               `json:"snapping_message"` // the reply whose snap runs, -1 for none
	Waiting      bool              `json:"waiting"`          // on, with nothing pictured yet
	Error        string            `json:"error,omitempty"`  // why the last start or snap couldn't do its work
	Old          bool              `json:"old,omitempty"`    // a chat from before notes: update it first
	Folder       string            `json:"folder,omitempty"`
	Subjects     []string          `json:"subjects"`      // what can be the subject, newest first
	SubjectKinds map[string]string `json:"subject_kinds"` // and each one's kind
	Rig          *VMCRig           `json:"rig"`
	Main         string            `json:"main"`
	Views        []string          `json:"views"`
	Passes       []string          `json:"passes"`
	Parts        []string          `json:"parts"` // the newest round's parts, to settle one by hand
	Rounds       []vmcChatRound    `json:"rounds"`
	Settled      []VMCSettled      `json:"settled"`
	Candidates   []VMCCandidate    `json:"candidates"`
	Targets      []vmcChatTarget   `json:"targets"`
	Brief        string            `json:"brief,omitempty"` // the brief's first picture
}

type vmcChatTarget struct {
	View    string `json:"view"`
	Image   string `json:"image"`
	Outline string `json:"outline,omitempty"`
	Note    string `json:"note,omitempty"`
}

func vmcChatFileURL(id, round, rel string) string {
	return "/api/sessions/" + id + "/vmc/file/" + round + "/" + rel
}

// vmcChatRoundView is a round of l as the page gets it.
func vmcChatRoundView(l *VMCLedger, id string, r VMCRound, message int) vmcChatRound {
	v := vmcChatRound{Round: r.N, At: r.At, Asked: r.Asked, Changes: r.Changes, Broken: r.Broken, Score: r.Score,
		Rejected: r.Rejected, Best: r.Best, Views: map[string]string{}, Message: message, Base: r.Base,
		Settled: r.Settled, Unsettled: r.Unsettled, Open: r.Open, Claims: r.Claims, Note: r.Note, Notes: r.Notes,
		BackAndForth: r.BackAndForth}
	if v.Changes == nil {
		v.Changes = []VMCChange{}
	}
	if v.Broken == nil {
		v.Broken = []VMCBroken{}
	}
	n := strconv.Itoa(r.N)
	for _, view := range l.Rig.Views {
		if fileExists(l.ViewPath(r.N, view.Name, "clay")) {
			v.Views[view.Name] = vmcChatFileURL(id, n, "views/"+view.Name+".clay.png")
		}
		if fileExists(filepath.Join(l.ChangesDir(r.N), view.Name+".png")) {
			if v.Outlined == nil {
				v.Outlined = map[string]string{}
			}
			v.Outlined[view.Name] = vmcChatFileURL(id, n, "changes/"+view.Name+".png")
		}
	}
	return v
}

// vmcChatRoundEvent is the "vmc" event of a round a job made or found.
func (a *App) vmcChatRoundEvent(l *VMCLedger, job *vmcChatJob, r VMCRound) vmcChatEvent {
	rv := vmcChatRoundView(l, job.session, r, job.message)
	ev := vmcChatEvent{Type: "vmc", SessionID: job.session, Message: job.message, GenID: job.gen, Round: r.N, Changes: rv.Changes,
		Broken: rv.Broken, Rejected: r.Rejected, Score: r.Score, Views: rv.Views, Outlined: rv.Outlined, BackAndForth: rv.BackAndForth}
	if fileExists(l.BriefPicture(1)) {
		ev.Brief = vmcChatFileURL(job.session, "brief", "brief-1.png")
	}
	return ev
}

// vmcChatView is what GET .../vmc gives for a chat (and the answer to a change: fresh looks at its folder
// now, else a look a moment old will do).
func (a *App) vmcChatView(sess *Session, fresh bool) vmcChatView {
	v := vmcChatView{Round: -1, SnapFor: -1, Subjects: []string{}, SubjectKinds: map[string]string{}, Views: []string{}, Passes: []string{},
		Parts: []string{}, Rounds: []vmcChatRound{}, Settled: []VMCSettled{}, Candidates: []VMCCandidate{}, Targets: []vmcChatTarget{},
		Old: sess.Start == nil, Folder: sess.Folder}
	if c := sess.VMC; c != nil {
		v.On, v.Subject, v.Kind, v.Dir, v.Ratchet = c.On, c.Subject, c.Kind, c.Dir, c.Ratchet
	}
	if q := vmcChatQueueFor(sess.ID, false); q != nil {
		v.Snapping, v.SnapFor, v.Error = q.status()
	}
	for _, s := range vmcChatSubjects(sess, fresh) {
		v.Subjects = append(v.Subjects, s.Path)
		v.SubjectKinds[s.Path] = s.Kind
	}
	if v.Kind == "" && v.Subject != "" { // chosen, not pictured yet
		if v.Kind = v.SubjectKinds[v.Subject]; v.Kind == "" && sess.Folder != "" {
			if full, err := vmcSafeRel(sess.Folder, v.Subject); err == nil {
				v.Kind, _ = vmcDetectKind(full)
			}
		}
	}
	l, err := vmcChatLedger(sess)
	if err != nil {
		if taken := a.vmcChatTaken(sess); taken != nil && v.On && !v.Snapping && v.Error == "" {
			v.Error = vmcChatSentence(taken.Error()) // another chat's, on the same folder
		} else if v.Subject != "" && sess.Folder != "" && !v.Snapping && v.Error == "" {
			if project, dir, _, _ := vmcChatPlace(sess.Folder, v.Subject); vmcHasLedger(project, dir) {
				v.Error = vmcChatSentence(err.Error()) // a visual memory of something else there
			}
		}
		v.Waiting = v.On && !v.Snapping && v.Error == ""
		return v
	}
	rig := l.Rig
	v.Rig, v.Kind, v.Main = &rig, rig.Kind, rig.Main
	for _, view := range rig.Views {
		v.Views = append(v.Views, view.Name)
	}
	v.Passes = append(v.Passes, rig.Passes...)
	for _, t := range rig.Targets {
		ct := vmcChatTarget{View: t.View, Image: vmcChatFileURL(sess.ID, "targets", path.Base(t.Image)), Note: t.Note}
		if t.Outline != "" {
			ct.Outline = vmcChatFileURL(sess.ID, "targets", path.Base(t.Outline))
		}
		v.Targets = append(v.Targets, ct)
	}
	if l.Settled.Settled != nil {
		v.Settled = l.Settled.Settled
	}
	if l.Settled.Candidates != nil {
		v.Candidates = l.Settled.Candidates
	}
	rounds, _ := l.AllRounds()
	replyOf := vmcChatReplies(sess.Messages, rounds)
	rec := vmcChatReadRecord(sess.Folder)
	for _, r := range rounds {
		msg, ok := replyOf[r.N]
		if !ok {
			msg = -1
		}
		rv := vmcChatRoundView(l, sess.ID, r, msg)
		if r.Rejected {
			rv.PutBack = rec.putBack(r.N)
		}
		v.Rounds = append(v.Rounds, rv)
	}
	if len(rounds) > 0 {
		last := rounds[len(rounds)-1].N
		v.Round = last
		if f, err := l.Facts(last); err == nil {
			for _, p := range f.Parts {
				v.Parts = append(v.Parts, p.Name)
			}
		}
	}
	if fileExists(l.BriefPicture(1)) {
		v.Brief = vmcChatFileURL(sess.ID, "brief", "brief-1.png")
	}
	return v
}

// vmcChatReplies is which reply each round pictures: the reply that keeps its number (vmc_round), saved
// before the round was made, whose person's words are what the round was asked. A visual memory started
// again (another subject) numbers its rounds from 0 again: its rounds aren't the old one's replies'.
func vmcChatReplies(msgs []SessionMessage, rounds []VMCRound) map[int]int {
	byN := map[int]VMCRound{}
	for _, r := range rounds {
		byN[r.N] = r
	}
	out := map[int]int{}
	for i, m := range msgs {
		r, ok := byN[m.VMCRound]
		if m.Role != "assistant" || m.VMCRound <= 0 || !ok || r.At.Before(m.At.Truncate(time.Millisecond)) {
			continue
		}
		if asked, err := vmcCleanAsked(VMCAsked{Words: vmcChatAsked(msgs, i)}); err == nil && asked.Words == r.Asked.Words {
			out[r.N] = i
		}
	}
	return out
}

// ---------- routes ----------

// vmcRoutes are a chat's visual memory's routes (the chat parts of docs/vmc-build.md). Writes need
// X-Chimera: 1 (the app's guard, and the phone listener's).
func (a *App) vmcRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sessions/{id}/vmc", a.handleChatVMCGet)
	mux.HandleFunc("POST /api/sessions/{id}/vmc", a.handleChatVMCSet)
	mux.HandleFunc("POST /api/sessions/{id}/vmc/snap", a.handleChatVMCSnap)
	mux.HandleFunc("POST /api/sessions/{id}/vmc/settle", a.handleChatVMCSettle)
	mux.HandleFunc("POST /api/sessions/{id}/vmc/unsettle", a.handleChatVMCSettle)
	mux.HandleFunc("POST /api/sessions/{id}/vmc/keep-empty", a.handleChatVMCKeepEmpty)
	mux.HandleFunc("POST /api/sessions/{id}/vmc/target", a.handleChatVMCTarget)
	mux.HandleFunc("GET /api/sessions/{id}/vmc/file/{round}/{rel...}", a.handleChatVMCFile)
	mux.HandleFunc("GET /api/sessions/{id}/vmc/events", a.handleChatVMCEvents)
	mux.HandleFunc("POST /api/sessions/{id}/vmc/stop-waiting", a.handleChatVMCStopWaiting)
}

func (a *App) handleChatVMCGet(w http.ResponseWriter, r *http.Request) {
	sess, err := a.sessions.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	writeJSON(w, 200, a.vmcChatView(sess, false))
}

// handleChatVMCSet turns the switch on or off, picks the subject and sets the ratchet: {"on", "subject",
// "ratchet"}, each only when given. On starts it in the background (round 0, or going on from the one in
// the folder); a new subject starts a new one, the old one kept, renamed with its date. A chat with no
// folder gets one, as attachments make one. A chat from before notes is updated first.
func (a *App) handleChatVMCSet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		On      *bool   `json:"on"`
		Subject *string `json:"subject"`
		Ratchet *bool   `json:"ratchet"`
	}
	if err := readJSON(r, &req, 1<<14); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	sess, err := a.sessions.Get(id)
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	on := req.On != nil && *req.On
	if on && sess.Start == nil {
		writeErr(w, 409, "Update this chat first (its menu → Update this chat): the visual memory goes to the model with what a chat starts with now.")
		return
	}
	subject := ""
	if req.Subject != nil {
		if subject, err = vmcChatCheckSubject(sess, *req.Subject); err != nil {
			writeErr(w, 400, vmcChatSentence(err.Error()))
			return
		}
	}
	// A folder whose visual memory is another chat's stays that chat's: this one isn't switched on to it.
	if on || req.Subject != nil && subject != "" {
		if err := a.vmcChatTaken(sess); err != nil {
			writeErr(w, 409, vmcChatSentence(err.Error()))
			return
		}
	}
	folder := ""
	if on && sess.Folder == "" {
		if folder, err = a.sessions.NewFolder(sess.Title); err != nil {
			writeErr(w, 500, "Couldn't make a folder for this chat: "+err.Error())
			return
		}
	}
	// The person naming the subject Chimera had picked makes it theirs: it's never picked again.
	chosen := req.Subject != nil && subject != ""
	mine := chosen && sess.VMC != nil && subject == sess.VMC.Subject && vmcChatReadRecord(sess.Folder).Auto
	changed, start := false, false
	sess, err = a.sessions.Edit(id, func(s *Session) {
		if s.Folder == "" && folder != "" {
			s.Folder = folder
		}
		if s.VMC == nil {
			s.VMC = &ChatVMC{}
		}
		v := s.VMC
		if req.On != nil {
			v.On = *req.On
		}
		if req.Ratchet != nil {
			v.Ratchet = *req.Ratchet
		}
		if req.Subject != nil && subject != v.Subject {
			v.Subject, v.Kind, v.Dir, v.Round = subject, "", "", 0
			changed = true
		}
		start = v.On && (on || changed || mine)
	})
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	if start {
		q := vmcChatQueueFor(id, true)
		if changed {
			q.dropReplies()
		}
		q.setErr("")
		q.add(&vmcChatJob{kind: "start", app: a, session: id, message: -1, chosen: chosen})
	}
	writeJSON(w, 200, a.vmcChatView(sess, true))
}

// handleChatVMCStopWaiting stops a message of the person's still being readied in a chat with its visual
// memory on (waiting for the snap of the last reply, or for its brief): it isn't sent, and its POST
// /api/chat answers with why. {"stopped": false} when none was.
func (a *App) handleChatVMCStopWaiting(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := a.sessions.Get(id); err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	writeJSON(w, 200, map[string]bool{"stopped": vmcChatStopWaiting(id)})
}

// handleChatVMCSnap is a snap by hand ({"force": true} makes a round even when nothing changed): the round
// once it's made, after any job before it.
func (a *App) handleChatVMCSnap(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Force bool `json:"force"`
	}
	if err := readJSON(r, &req, 1<<12); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	sess, err := a.sessions.Get(id)
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	if sess.VMC == nil || !sess.VMC.On {
		writeErr(w, 409, "The visual memory is off in this chat: turn it on first.")
		return
	}
	job := &vmcChatJob{kind: "hand", app: a, session: id, message: -1, force: req.Force, done: make(chan vmcChatResult, 1)}
	vmcChatQueueFor(id, true).add(job)
	var res vmcChatResult
	select {
	case res = <-job.done:
	case <-r.Context().Done():
		return // it goes on; the page hears of it as any snap
	}
	if res.err != nil {
		writeErr(w, 409, vmcChatSentence(res.err.Error()))
		return
	}
	if !res.ok {
		writeErr(w, 409, "There's nothing to picture yet.")
		return
	}
	if sess, err = a.sessions.Get(id); err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	l, err := vmcChatLedger(sess)
	if err != nil {
		writeErr(w, 409, vmcChatSentence(err.Error()))
		return
	}
	fresh := res.ev != nil && res.ev.Fresh
	v := vmcChatRoundView(l, id, res.round, -1)
	v.Fresh = &fresh
	writeJSON(w, 200, v)
}

// handleChatVMCSettle settles a part by hand ({"part"}, or a value: {"part", "key", "want", "tol"}, with
// the person's "why"), or unsettles one ({"part"}).
func (a *App) handleChatVMCSettle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Part string  `json:"part"`
		Key  string  `json:"key"`
		Want float64 `json:"want"`
		Tol  float64 `json:"tol"`
		Why  string  `json:"why"`
	}
	if err := readJSON(r, &req, 1<<14); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	sess, err := a.sessions.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	if strings.TrimSpace(req.Part) == "" {
		writeErr(w, 400, "Which part?")
		return
	}
	l, err := vmcChatLedger(sess)
	if err != nil {
		writeErr(w, 409, vmcChatSentence(err.Error()))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute) // waits for a snap holding the ledger
	defer cancel()
	if strings.HasSuffix(r.URL.Path, "/unsettle") {
		err = l.Unsettle(ctx, req.Part)
	} else {
		err = l.SettleByHand(ctx, req.Part, req.Key, req.Want, req.Tol, req.Why)
	}
	if err != nil {
		writeErr(w, 400, vmcChatSentence(err.Error()))
		return
	}
	writeJSON(w, 200, a.vmcChatView(sess, true))
}

// handleChatVMCKeepEmpty keeps a space empty by hand ({"name", "box": [x0, y0, z0, x1, y1, z1]} in metres, or
// {"name", "between": [A, B]}, with the person's "why"): vmc_grid.go. Unsettle frees it ({"part": "empty:NAME"}).
func (a *App) handleChatVMCKeepEmpty(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name    string    `json:"name"`
		Box     []float64 `json:"box"`
		Between []string  `json:"between"`
		Why     string    `json:"why"`
	}
	if err := readJSON(r, &req, 1<<14); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	sess, err := a.sessions.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	var box *[2][3]float64
	if req.Box != nil {
		if len(req.Box) != 6 {
			writeErr(w, 400, "A box is six numbers in metres: x0, y0, z0, x1, y1, z1.")
			return
		}
		var b [2][3]float64
		for i, v := range req.Box {
			b[i/3][i%3] = v
		}
		box = &b
	}
	l, err := vmcChatLedger(sess)
	if err != nil {
		writeErr(w, 409, vmcChatSentence(err.Error()))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute) // waits for a snap holding the ledger
	defer cancel()
	if err := l.KeepEmpty(ctx, req.Name, box, req.Between, req.Why); err != nil {
		writeErr(w, 400, vmcChatSentence(err.Error()))
		return
	}
	writeJSON(w, 200, a.vmcChatView(sess, true))
}

// handleChatVMCTarget pins a target for a view: the picture is the body (?view=NAME, the main view when
// none; ?name= its file's name, ?note= what it is).
func (a *App) handleChatVMCTarget(w http.ResponseWriter, r *http.Request) {
	sess, err := a.sessions.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	l, err := vmcChatLedger(sess)
	if err != nil {
		writeErr(w, 409, vmcChatSentence(err.Error()))
		return
	}
	q := r.URL.Query()
	view := strings.TrimSpace(q.Get("view"))
	if view == "" {
		view = l.Rig.Main
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, vmcChatTargetMax))
	if err != nil {
		writeErr(w, 413, fmt.Sprintf("A target can be up to %d MB.", vmcChatTargetMax>>20))
		return
	}
	if len(data) == 0 {
		writeErr(w, 400, "Send the target picture.")
		return
	}
	tmp, err := os.MkdirTemp("", "chimera-vmc-target-*")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, vmcChatTargetName(view, q.Get("name"), r.Header.Get("Content-Type"), data))
	if err := os.WriteFile(file, data, 0o600); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	if err := l.AddTarget(ctx, view, file, "", q.Get("note")); err != nil {
		writeErr(w, 400, vmcChatSentence(err.Error()))
		return
	}
	writeJSON(w, 200, a.vmcChatView(sess, true))
}

// vmcChatTargetName is the file name a target sent to the chat is kept under: its own name, when it's given
// one with a picture's extension, else the view's with the picture's kind, told by its bytes or else by the
// type it was sent as (Go doesn't tell a HEIC or a TIFF by its bytes).
func vmcChatTargetName(view, name, sentAs string, data []byte) string {
	if n := vmcPlainName(path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))); vmcChatPictureExt(path.Ext(n)) {
		return n
	}
	kind := http.DetectContentType(data)
	if !strings.HasPrefix(kind, "image/") {
		kind, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(sentAs)), ";")
	}
	ext := ".png"
	switch kind {
	case "image/jpeg":
		ext = ".jpg"
	case "image/webp":
		ext = ".webp"
	case "image/gif":
		ext = ".gif"
	case "image/heic", "image/heif":
		ext = ".heic"
	case "image/tiff":
		ext = ".tif"
	case "image/bmp":
		ext = ".bmp"
	}
	return vmcPlainName("target-" + view + ext)
}

func vmcChatPictureExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".heic", ".heif", ".tif", ".tiff", ".bmp":
		return true
	}
	return false
}

var (
	vmcChatBriefRe    = regexp.MustCompile(`^brief-[1-9][0-9]?\.png$`)
	vmcChatRoundRe    = regexp.MustCompile(`^[0-9]{1,6}$`)
	vmcChatRoundRelRe = regexp.MustCompile(`^(views|changes)/([A-Za-z0-9][A-Za-z0-9._-]{0,120})\.png$`)
	vmcChatTargetRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}$`)
)

// handleChatVMCFile serves a picture of a chat's visual memory: a round's views/ and changes/ ("{round}/
// views/<view>.<pass>.png"), the brief's ("brief/brief-N.png") and the targets ("targets/<name>"). Pictures
// only, never through a link, sandboxed as the chat's other files are.
func (a *App) handleChatVMCFile(w http.ResponseWriter, r *http.Request) {
	sess, err := a.sessions.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	l, err := vmcChatLedger(sess)
	if err != nil {
		writeErr(w, 404, "no such picture")
		return
	}
	round, rel := r.PathValue("round"), r.PathValue("rel")
	var p string
	png := true
	switch {
	case round == "brief" && vmcChatBriefRe.MatchString(rel):
		p = filepath.Join(l.Dir, rel)
	case round == "targets" && vmcChatTargetRe.MatchString(rel):
		p, png = filepath.Join(l.Dir, "targets", rel), false
	case vmcChatRoundRe.MatchString(round) && vmcChatRoundRelRe.MatchString(rel):
		n, _ := strconv.Atoi(round)
		m := vmcChatRoundRelRe.FindStringSubmatch(rel)
		p = filepath.Join(l.RoundDir(n), m[1], m[2]+".png")
	default:
		writeErr(w, 404, "no such picture")
		return
	}
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() {
		writeErr(w, 404, "no such picture")
		return
	}
	if real, err := filepath.EvalSymlinks(p); err != nil || !vmcInside(l.Dir, real) {
		writeErr(w, 404, "no such picture")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeErr(w, 404, "no such picture")
		return
	}
	defer f.Close()
	head := make([]byte, 512)
	k, _ := io.ReadFull(f, head)
	kind := http.DetectContentType(head[:k])
	switch {
	case png && kind == "image/png":
	case !png && (kind == "image/png" || kind == "image/jpeg" || kind == "image/webp" || kind == "image/gif"):
	default:
		writeErr(w, 404, "only pictures are shown here")
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// A round's pictures never change, but a visual memory started again numbers its rounds from 0 again:
	// asked again each time (a 304 while it's the same file).
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}

// handleChatVMCEvents streams what a chat's visual memory does (vmcChatEvent): first how it stands
// ("state") and what it did in the last minutes, then each "snapping" and "vmc" as they come. A reply's
// own stream ends with its final event, before its snap begins.
func (a *App) handleChatVMCEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := a.sessions.Get(id)
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(200)
	q := vmcChatQueueFor(id, true)
	ch, past := q.subscribe()
	defer q.unsubscribe(ch)
	busy, message, why := q.status()
	round := -1
	if sess.VMC != nil && sess.VMC.Subject != "" {
		round = sess.VMC.Round
	}
	writeSSE(w, "", vmcChatEvent{Type: "state", SessionID: id, Message: message, Round: round, Snapping: busy, Error: why,
		Changes: []VMCChange{}, Broken: []VMCBroken{}, At: time.Now().UTC()})
	for _, ev := range past {
		writeSSE(w, "", ev)
	}
	fl.Flush()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case ev := <-ch:
			writeSSE(w, "", ev)
			fl.Flush()
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		case <-r.Context().Done():
			return
		case <-a.quit:
			return
		}
	}
}
