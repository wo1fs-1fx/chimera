package main

// Asking the person (Dec 22 2026). A model's tools stay in its chat's folder. For anything past it (another
// folder, a command, another app, something sent) Chimera asks first: a box on the reply being written, in
// every window that has the chat open and on a paired phone. The words are Chimera's own, made from the call;
// what the model says it's for may stand below them, in quotes. The call waits for the answer, ten minutes at
// most, and no answer is a no.
//
// A yes is for that one time, for the rest of the chat, or (a folder, an app) for every chat until it's taken
// back in Settings. What was said yes to is a Grant: kept with the chat (Session.Allowed) or in grants.json.
// With nobody to ask (a step for another computer, a job, a long task), there's no box and it's a no.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// askWait is how long a question waits for its answer (tests set their own).
var askWait = 10 * time.Minute

const (
	askLineMax = 400  // characters of a question's line
	askListMax = 1000 // lines of its list
)

// Ask is one question, as the page shows it.
type Ask struct {
	ID     string    `json:"id"`
	Title  string    `json:"title"`            // "Let Qwen look in Downloads?"
	Lines  []string  `json:"lines,omitempty"`  // what exactly would happen, a line each
	List   []string  `json:"list,omitempty"`   // all of it, one by one, to open: every change of a long list
	Code   string    `json:"code,omitempty"`   // a command or an address, as it is
	Why    string    `json:"why,omitempty"`    // what the model says it's for
	Yes    string    `json:"yes"`              // the button for this one time: "Allow once", "Run it", "Send it"
	Chat   string    `json:"chat,omitempty"`   // what a yes for the rest of the chat covers, in words; "": there's none
	Always string    `json:"always,omitempty"` // and what one for every chat does
	Ticks  []AskTick `json:"ticks,omitempty"`
	Until  time.Time `json:"until"` // when no answer becomes a no
	// Picture is one the model would get, shown under the title (ask_picture.go).
	Picture string `json:"picture,omitempty"`
	// Fresh: this chat has read the web, so a yes for every chat isn't enough here and isn't offered: only
	// one given in this chat counts.
	Fresh bool `json:"-"`
}

// AskTick is a box in a question: "Let it use the internet".
type AskTick struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	On    bool   `json:"on,omitempty"`
}

// AskAnswer is what the person said.
type AskAnswer struct {
	Yes   bool            `json:"yes"`
	For   string          `json:"for,omitempty"` // "" (this once), "chat" or "always"
	Ticks map[string]bool `json:"ticks,omitempty"`
}

// Grant is something the person said yes to for longer than once.
type Grant struct {
	Kind  string    `json:"kind"`            // read or change (a folder and what's in it), names (only the names there), or a tool's own kind: run, app, open
	What  string    `json:"what"`            // the folder's real path, or exactly what was allowed
	Words string    `json:"words,omitempty"` // for the list in Settings: "Look in ~/Downloads"
	At    time.Time `json:"at"`
}

// covers says whether this yes holds for need: the same thing, or something in the same folder (a folder that
// may be changed may be read). One for an open program from since the chat read the web holds as one from before does.
func (g Grant) covers(need Grant) bool {
	switch need.Kind {
	case "read", "change":
		return (g.Kind == need.Kind || g.Kind == "change") && inDir(g.What, need.What)
	case "names":
		return (g.Kind == "names" || g.Kind == "read" || g.Kind == "change") && inDir(g.What, need.What)
	}
	return g.Kind == need.Kind && (g.What == need.What || g.Kind == "program" && g.What == need.What+sinceTheWeb)
}

// inDir says whether path is dir or in it. Both are real paths (links followed).
func inDir(dir, path string) bool {
	if dir == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// What a model reads when it may not.
var (
	errSaidNo     = errors.New("The person said no, so nothing was done. Don't ask for this again in this reply: go on without it.")
	errNoAnswer   = errors.New("Nobody answered, so this counts as a no and nothing was done. Go on without it, and say at the end what you would have needed.")
	errNobodyHere = errors.New("This reaches past the chat's folder, and nobody is there to ask, so nothing was done. Go on without it.")
)

// ---------- the question on a reply ----------

type openAsk struct {
	ask Ask
	got chan AskAnswer
}

// askStatus is what a page from before 1.3.0, left open since, says of a question it can't show. One that can
// passes it over (app.js).
func askStatus(ask *Ask) genEvent {
	return genEvent{Type: "status", Reason: "Waiting for your answer. Open this page again to see the question.", Ask: ask}
}

// askPerson puts a question on the reply and waits for its answer. Questions come one at a time. Once one
// went unanswered, the reply's later ones aren't waited for: nobody is there.
func (gen *generation) askPerson(ctx context.Context, app *App, ask Ask) (AskAnswer, error) {
	gen.mu.Lock()
	if gen.askTurn == nil {
		gen.askTurn = make(chan struct{}, 1)
	}
	turn := gen.askTurn
	gen.mu.Unlock()
	select {
	case turn <- struct{}{}:
		defer func() { <-turn }()
	case <-ctx.Done():
		return AskAnswer{}, ctx.Err()
	}
	gen.mu.Lock()
	if gen.nobody {
		gen.mu.Unlock()
		return AskAnswer{}, errNoAnswer
	}
	ask.ID = randomID(6)
	ask.Until = time.Now().Add(askWait)
	q := &openAsk{ask: ask, got: make(chan AskAnswer, 1)}
	gen.ask = q
	was := genEvent{Type: "status", Reason: gen.statusMsg, Fraction: gen.fraction, Phase: gen.statusPh}
	gen.mu.Unlock()
	gen.emit(askStatus(&q.ask))
	gen.emit(genEvent{Type: "ask", Ask: &q.ask})
	app.askingChanged()
	defer func() {
		gen.mu.Lock()
		if gen.ask == q {
			gen.ask = nil
		}
		gen.mu.Unlock()
		if was.Reason != "" {
			gen.emit(was)
		}
		gen.emit(genEvent{Type: "ask"})
		app.askingChanged()
	}()
	t := time.NewTimer(time.Until(ask.Until))
	defer t.Stop()
	select {
	case ans := <-q.got:
		return ans, nil
	case <-ctx.Done():
		return AskAnswer{}, ctx.Err()
	case <-t.C:
		gen.mu.Lock()
		gen.nobody = true
		gen.mu.Unlock()
		return AskAnswer{}, errNoAnswer
	}
}

// answer hands the person's answer to the question it's for.
func (gen *generation) answer(id string, ans AskAnswer) error {
	gen.mu.Lock()
	defer gen.mu.Unlock()
	q := gen.ask
	if q == nil || q.ask.ID != id {
		return errors.New("that question isn't open any more")
	}
	if ans.Yes && (ans.For == "chat" && q.ask.Chat == "" || ans.For == "always" && q.ask.Always == "" || !slices.Contains([]string{"", "chat", "always"}, ans.For)) {
		return errors.New("this one can only be allowed once")
	}
	gen.ask = nil
	gen.nobody = false
	q.got <- ans
	return nil
}

// askRow is a chat that waits for an answer, for the chat list and the Dock.
type askRow struct {
	Session string `json:"session"`
	Gen     string `json:"gen"`
	Title   string `json:"title"`
}

// asking is every open question.
func (g *GenManager) asking() []askRow {
	g.mu.Lock()
	gens := make([]*generation, 0, len(g.gens))
	for _, gen := range g.gens {
		gens = append(gens, gen)
	}
	g.mu.Unlock()
	var out []askRow
	for _, gen := range gens {
		gen.mu.Lock()
		if gen.ask != nil {
			out = append(out, askRow{Session: gen.sessionID, Gen: gen.id, Title: gen.ask.ask.Title})
		}
		gen.mu.Unlock()
	}
	slices.SortFunc(out, func(a, b askRow) int { return strings.Compare(a.Session+a.Gen, b.Session+b.Gen) })
	return out
}

// askingChanged tells the windows, and the Dock through the window program, that a question came or went.
func (a *App) askingChanged() {
	if a == nil || a.gens == nil {
		return
	}
	rows := a.gens.asking()
	say := shellSays{Type: "asking", Count: len(rows)}
	if len(rows) > 0 {
		say.Text = rows[0].Title
	}
	a.shell.say(say)
	a.notify()
}

// ---------- what may be done without asking again ----------

// GrantStore keeps what was allowed for every chat (<data>/grants.json).
type GrantStore struct {
	path string
	mu   sync.Mutex
	list []Grant
}

func NewGrantStore(dataDir string) *GrantStore {
	s := &GrantStore{path: filepath.Join(dataDir, "grants.json")}
	readKept(s.path, &s.list)
	return s
}

func (s *GrantStore) List() []Grant {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.list)
}

func (s *GrantStore) Add(g Grant) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = addGrant(s.list, g)
	return s.saveLocked()
}

// Remove takes a yes back.
func (s *GrantStore) Remove(kind, what string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := slices.Clone(s.list)
	s.list = slices.DeleteFunc(s.list, func(g Grant) bool { return g.Kind == kind && g.What == what })
	if len(s.list) == len(was) {
		return errors.New("that isn't allowed any more already")
	}
	err := s.saveLocked()
	if err != nil {
		s.list = was // the file still has it, and it would be back with the next start
	}
	return err
}

func (s *GrantStore) saveLocked() error {
	b, err := json.MarshalIndent(s.list, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, b)
}

// addGrant adds g, in place of what it covers.
func addGrant(list []Grant, g Grant) []Grant {
	if slices.ContainsFunc(list, func(o Grant) bool { return o.covers(g) }) {
		return list
	}
	return append(slices.DeleteFunc(slices.Clone(list), func(o Grant) bool { return g.covers(o) }), g)
}

// permits is what a reply's tools ask through: which chat, and the reply the question goes on. A nil one, or
// one without a reply, has nobody to ask.
type permits struct {
	app  *App
	gen  *generation
	chat string

	// What an open program was to do in this reply and they said no to (eachTime). asking is held while one of those is
	// asked, so a no counts for whoever waits behind it.
	asking    sync.Mutex
	mu        sync.Mutex
	no        []string
	elsewhere int // and how often they said no to its other tools (toolSet.refused), as far as it's known here
}

// noes is how often the person said no to a program in this reply.
func (p *permits) noes() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.no)
}

func (p *permits) saidNoElsewhere(n int) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.elsewhere = max(p.elsewhere, n)
}

// eachTime asks for something that's asked about each time it's done, whatever was said before. what names it: a no to it
// holds for the rest of the reply, and after noMax of them nothing more is asked, as in allow. asked says whether they were.
func (p *permits) eachTime(ctx context.Context, what string, ask Ask) (asked bool, err error) {
	_, asked, err = p.askOnce(ctx, what, func() bool { return false }, Grant{}, ask)
	return asked, err
}

// sinceTheWeb marks a yes for the rest of a chat that was given once the chat had read the web.
const sinceTheWeb = ", since it read the web"

// forChat is eachTime for what a yes may cover for the rest of the chat (need), and never for every one. In a chat that has
// read the web (web) only a yes from since then does: what a page said may have steered the model. how is what allowed it.
func (p *permits) forChat(ctx context.Context, what string, need Grant, web bool, ask Ask) (how string, asked bool, err error) {
	if web {
		need.What += sinceTheWeb // it takes the place of the one from before (covers): one row in Session, one to take back
	}
	ask.Fresh = true // which offers none for every chat
	return p.askOnce(ctx, what, func() bool { return p.allowedHere(need) }, need, ask)
}

// askOnce asks what eachTime and forChat do, unless a yes from before covers it.
func (p *permits) askOnce(ctx context.Context, what string, covered func() bool, need Grant, ask Ask) (how string, asked bool, err error) {
	if p == nil || p.gen == nil {
		return "", false, errNobodyHere
	}
	p.asking.Lock()
	defer p.asking.Unlock()
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if covered() {
		return permitWords(AskAnswer{}, true), false, nil
	}
	p.mu.Lock()
	again, many := slices.Contains(p.no, what), len(p.no)+p.elsewhere >= noMax
	p.mu.Unlock()
	switch {
	case again:
		return "", false, errSaidNo
	case many:
		return "", false, errors.New(notAskedAnyMore)
	}
	ans, err := p.permit(ctx, need, ask)
	if errors.Is(err, errSaidNo) {
		p.mu.Lock()
		p.no = append(p.no, what)
		p.mu.Unlock()
	}
	return permitWords(ans, false), true, err
}

// did keeps what was done past the chat's folder by a tool that has no tool set, or what was refused (actions.jsonl).
func (p *permits) did(tool, what, answer string, failed bool) {
	x := action{Tool: tool, What: what, Answer: answer, Failed: failed, Chat: p.chat}
	if p.gen != nil {
		p.gen.mu.Lock()
		x.Model = p.gen.meta.Model
		p.gen.mu.Unlock()
	}
	p.app.logAction(x)
}

// allowed says whether need was said yes to before, for this chat or for every one.
func (p *permits) allowed(need Grant) bool {
	if p == nil || p.app == nil {
		return false
	}
	if p.app.grants != nil && slices.ContainsFunc(p.app.grants.List(), func(g Grant) bool { return g.covers(need) }) {
		return true
	}
	return p.allowedHere(need)
}

// allowedHere says whether need was said yes to in this chat.
func (p *permits) allowedHere(need Grant) bool {
	if p == nil || p.app == nil || p.chat == "" || p.app.sessions == nil {
		return false
	}
	sess, err := p.app.sessions.Get(p.chat)
	return err == nil && slices.ContainsFunc(sess.Allowed, func(g Grant) bool { return g.covers(need) })
}

// permit asks the person for need, unless a yes they gave before covers it, and keeps a yes that's for longer
// than once. An empty need.Kind is asked every time. The error is what the model reads.
func (p *permits) permit(ctx context.Context, need Grant, ask Ask) (AskAnswer, error) {
	if need.Kind != "" && (p.allowedHere(need) || !ask.Fresh && p.allowed(need)) {
		return AskAnswer{Yes: true, For: "chat"}, nil
	}
	if p == nil || p.gen == nil {
		return AskAnswer{}, errNobodyHere
	}
	if need.Kind == "" {
		ask.Chat, ask.Always = "", ""
	}
	if ask.Fresh {
		ask.Always = ""
	}
	ans, err := p.gen.askPerson(ctx, p.app, cleanAsk(ask))
	if err != nil {
		return ans, err
	}
	if !ans.Yes {
		return ans, errSaidNo
	}
	need.At = time.Now()
	switch ans.For {
	case "chat":
		_, err = p.app.sessions.Edit(p.chat, func(s *Session) { s.Allowed = addGrant(s.Allowed, need) })
	case "always":
		err = p.app.grants.Add(need)
		p.app.changed(revGrants)
	}
	if err != nil { // it's still a yes for now
		return ans, nil
	}
	return ans, nil
}

// cleanAsk takes characters that would make a question read as something else out of it (hidden ones, ones that
// turn the writing's direction round), and keeps it short enough to read.
func cleanAsk(a Ask) Ask {
	one := func(s string, max int) string { return truncate(cleanNoteText(s, true), max) }
	a.Title = one(a.Title, 300)
	a.Why = one(a.Why, 300)
	a.Chat, a.Always, a.Yes = one(a.Chat, 200), one(a.Always, 200), one(a.Yes, 60)
	if a.Yes == "" {
		a.Yes = "Allow once"
	}
	a.Code = visibleCode(a.Code)
	lines := make([]string, 0, len(a.Lines))
	for _, l := range a.Lines {
		if l = one(l, askLineMax); l != "" {
			lines = append(lines, l)
		}
	}
	a.Lines = lines
	list := make([]string, 0, min(len(a.List), askListMax)+1)
	for _, l := range a.List[:min(len(a.List), askListMax)] {
		list = append(list, one(l, 600))
	}
	if more := len(a.List) - len(list); more > 0 {
		list = append(list, fmt.Sprintf("And %s more, which this list has no room for.", fmtNum(more)))
	}
	a.List = list
	for i := range a.Ticks {
		a.Ticks[i].Label = one(a.Ticks[i].Label, 200)
	}
	return a
}

// visibleCode is a command or an address as it would run, with every character that doesn't show written out,
// so what's read is what's done. A long one is shown whole: the box scrolls.
func visibleCode(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' || r == ' ' || strings.ContainsRune(cleanNoteText(string(r), false), r) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "\\u{%04X}", r)
		}
	}
	return b.String()
}

// ---------- routes ----------

func (a *App) permitRoutes(mux *http.ServeMux) {
	// The person's answer to a question on a reply. A phone may say yes for once or for the chat; a yes for
	// every chat is given at the computer.
	mux.HandleFunc("POST /api/chat/{gen}/answer", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Ask string `json:"ask"`
			AskAnswer
		}
		if err := readJSON(r, &req, 1<<16); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if req.Yes && req.For == "always" && phoneOf(r) != nil {
			writeErr(w, 403, "allowing something for every chat is done on the computer itself")
			return
		}
		gen := a.gens.Get(r.PathValue("gen"))
		if gen == nil {
			writeErr(w, 404, "that reply already finished")
			return
		}
		if err := gen.answer(req.Ask, req.AskAnswer); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	// Settings → what models may do without asking: the list, and taking one back. In a chat, its own.
	mux.HandleFunc("GET /api/grants", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"grants": a.grants.List()})
	})
	mux.HandleFunc("POST /api/grants/remove", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Kind, What, Session string }
		if err := readJSON(r, &req, 1<<16); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		var err error
		if req.Session != "" {
			_, err = a.sessions.Edit(req.Session, func(s *Session) {
				s.Allowed = slices.DeleteFunc(s.Allowed, func(g Grant) bool { return g.Kind == req.Kind && g.What == req.What })
			})
		} else {
			err = a.grants.Remove(req.Kind, req.What)
			a.changed(revGrants)
		}
		if err != nil && req.Session != "" {
			writeNotKept(w, err)
			return
		} else if notWritten(err) {
			writeErr(w, 500, "That couldn't be saved: "+osWords(err)+".")
			return
		} else if err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
