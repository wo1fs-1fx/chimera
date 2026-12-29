package main

// Programs the person has open that a model here can work in through an MCP server beside them (mcp.go; Dec 26 2026,
// the user's "Yes, add MCP"). Blender is the first. Its server is the one the Blender project makes; Chimera installs
// none, and finds one that's here already. A chat works in one once it's switched on there (programs_chat.go), and an
// orchestrator has their tools in its catalogue.
//
// Such a server runs outside Chimera's fence and does what it does with all the person may do, so:
//
//   - It's off until the person switches it on, and the yes is for the program at that place: another one needs a new yes.
//     Until then nothing of it is started.
//   - A tool is used without a question only when Chimera's own list says it just looks, and the server says so too. A
//     server's word alone isn't enough: Blender's calls its render "read only", which writes a file wherever it's told.
//     Everything else is asked about, with all of what would be done: each time, or in a chat once for the rest of it.
//   - It's for a reply of the person's own on this computer. Without one (a job for another computer, a long task) no tool
//     of it runs, not even one that only looks.
//   - What it says is data: it goes through the same guard as a page of the web.
//
// Its tools stand in a catalogue only when the program is open and the request is about such work, a few of them.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

const programToolsMost = 8 // of one program, in one catalogue

// (Tests set their own.)
var (
	programCallMost  = 5*time.Minute + 10*time.Second // Blender's own server gives up after five minutes
	programTurnMost  = 5 * time.Second                // how long a request's catalogue waits for one that's busy
	programIdleMost  = 10 * time.Minute               // then its server is stopped
	programListsLast = 5 * time.Minute                // how long a list of its tools is good for
	programTryAgain  = time.Minute                    // how long a server that failed isn't waited for again
)

var (
	errProgramBusy = errors.New("busy with something else")
	errBadPort     = errors.New("a port is a number from 1024 to 65535")
)

// outsideProgram is what Chimera knows of such a program.
type outsideProgram struct {
	ID, Name string
	Server   map[string][]string // system → where its server may be (appPlaces' words)
	Args     []string
	Port     int      // where the program itself listens for its server, on this computer: nothing there means it isn't open (0: not known)
	PortIn   string   // the variable its server reads that from ("": it can't be told another)
	About    []string // words of a request that's about such work
	First    []string // the tools that are offered first
	Then     []string // and those that fill up what a chat gets, when its first message asks for no others (programWords.For)
	Looks    []string // those that only look, and take no path of the person's
	Never    []string // those that aren't used
	Leaves   string   // the name of the folder it leaves files in that it hands on, wherever that is ("": none)
	GaveUp   string   // how its server begins when it has waited too long for the program, which works on ("": it never does)

	// For a second way to work in a program (programs_own.go): that program's ID, and the tools Chimera has there itself.
	Of   string
	Ours []mcpTool

	// For a chat that works in it (programs_chat.go): what Chimera says of its tools, by their names; the one that runs a
	// script, which stands in its argument "code", and a word every such script has; the things that are made in it; and what
	// the chat's model is told of the program, given what the chat calls a tool ("" for one it doesn't have).
	Tools  map[string]programWords
	Runs   string
	Script string
	Things *regexp.Regexp // what people have made in it, and
	InFile *regexp.Regexp // "in my Blender file": what's open there, not a file somewhere (programs_slips.go)
	Note   func(called func(tool string) string) string
}

// programWords is what Chimera says of one of a program's tools: its server's own words are for whoever programs with it.
type programWords struct {
	Name string            // what a chat's model calls it ("": its server's name; called)
	Also []string          // and what other servers for the same program call theirs, which a model may know
	What string            // for that model: what it does
	Args map[string]string // and its arguments: one that isn't here, and that isn't needed, the model isn't told of
	Fill orchArgs          // what a call gets that leaves one out
	Mute map[string]string // what goes without saying in its answer: a field, and the value it nearly always has ("*": any)
	Do   string            // for a question, "Let Qwen … in Blender?", and for what came to nothing, "Couldn't … in Blender"
	Now  string            // the reply's status while it runs
	Did  string            // the page's line once it has: {name} is what the call gave for name
	Does string            // for Session: what a model can do with it
	For  []string          // a chat gets it when its first message has these words, all of one of them ("missing files")
}

// ownPrograms are the programs Chimera knows. Blender's tools as of its server 1.0.1 (Dec 26 2026).
var ownPrograms = []outsideProgram{{
	ID: "blender", Name: "Blender", Port: 9876, PortIn: "BLENDER_MCP_PORT",
	// Claude's app keeps the Blender project's server among its extensions. (A test whose home folder is another says where it is.)
	Server: map[string][]string{
		"mac":     {"$CHIMERA_BLENDER_MCP", "~/Library/Application Support/Claude/Claude Extensions/ant.dir.gh.blender.blender-mcp/.venv/bin/blender-mcp"},
		"windows": {"$APPDATA/Claude/Claude Extensions/ant.dir.gh.blender.blender-mcp/.venv/Scripts/blender-mcp.exe"},
	},
	About: []string{"blender", "blend", "3d", "render", "mesh", "viewport", "sculpt", "bpy"},
	First: []string{"get_objects_summary", "get_object_detail_summary", "execute_blender_code", "get_screenshot_of_area_as_image", "render_viewport_to_path"},
	Then:  []string{"render_thumbnail_to_path", "search_api_docs", "get_python_api_docs"},
	Looks: []string{"get_objects_summary", "get_object_detail_summary", "get_blendfile_summary_datablocks", "get_blendfile_summary_missing_files",
		"get_blendfile_summary_of_linked_libraries", "get_blendfile_summary_path_info", "get_blendfile_summary_usage_guess",
		"get_screenshot_of_area_as_image", "get_screenshot_of_window_as_image", "get_screenshot_of_window_as_json",
		"get_python_api_docs", "search_api_docs", "search_manual_docs"},
	Leaves: "blender_mcp", GaveUp: "Blender connection timed out",
	// These open a file in a second Blender, away from the one the person sees.
	Never: []string{"execute_blender_code_for_cli", "get_blendfile_summary_datablocks_for_cli", "get_blendfile_summary_missing_files_for_cli",
		"get_blendfile_summary_of_linked_libraries_for_cli", "get_blendfile_summary_path_info_for_cli", "get_blendfile_summary_usage_guess_for_cli"},
	Tools: blenderWords, Runs: "execute_blender_code", Script: "bpy", Things: blenderThings, InFile: blenderFile, Note: blenderNote,
}}

// ProgramStore is those programs on this computer, what the person switched on, and the servers that run.
type ProgramStore struct {
	path  string // <data>/programs.json
	knows []outsideProgram

	mu      sync.Mutex
	on      map[string]string // id → where its server was when the person said yes
	ports   map[string]int    // id → where the program listens, where that's another place than the usual one
	live    map[string]*programLive
	listed  map[string]programTools
	stopped bool

	own ownBlenders // the Blenders of chats' own (programs_own_run.go)
}

// programTools are a server's tools as it listed them last, and when it last failed to, if it did since.
type programTools struct {
	at     string // where the server was
	when   time.Time
	tools  []mcpTool
	failed time.Time
	why    error
}

// programLive is a program's server while it runs. turn is held by whoever uses it: such a program does one thing at a time.
type programLive struct {
	env  []string    // what its server is started with
	port int         // and where that finds the program (0: not known)
	busy atomic.Bool // the program works on a call
	turn chan struct{}
	off  context.Context // ends once it isn't to be used any more, and whatever is done with it ends too
	over context.CancelFunc

	server *mcpServer // with the turn, like the rest
	tools  []mcpTool
	listed time.Time
	idle   *time.Timer
}

func NewProgramStore(dataDir string) *ProgramStore {
	s := &ProgramStore{path: filepath.Join(dataDir, "programs.json"), knows: append(slices.Clip(ownPrograms), ownBlenderProgram), on: map[string]string{}, ports: map[string]int{},
		live: map[string]*programLive{}, listed: map[string]programTools{}}
	var kept programsKept
	readKept(s.path, &kept)
	if kept.On != nil {
		s.on = kept.On
	}
	for id, port := range kept.Ports {
		if programPort(port) {
			s.ports[id] = port
		}
	}
	return s
}

// programsKept is programs.json.
type programsKept struct {
	On    map[string]string `json:"on"`
	Ports map[string]int    `json:"ports,omitempty"`
}

func (s *ProgramStore) saveLocked() error {
	b, err := json.MarshalIndent(programsKept{s.on, s.ports}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, b)
}

// programPort says whether a program may be said to listen there: a port anybody's program can have.
func programPort(port int) bool { return port >= 1024 && port <= 65535 }

func (s *ProgramStore) program(id string) *outsideProgram {
	for i := range s.knows {
		if s.knows[i].ID == id {
			return &s.knows[i]
		}
	}
	return nil
}

// at is where a program's server is on this computer ("": it isn't here).
func (p *outsideProgram) at() string {
	for _, f := range appPlaces(p.Server[thisSystem()]) {
		if fi, err := os.Stat(f); err == nil && fi.Mode().IsRegular() && (runtime.GOOS == "windows" || fi.Mode()&0o111 != 0) {
			return f
		}
	}
	return ""
}

// port is where a program listens for its server (0: not known).
func (s *ProgramStore) port(p *outsideProgram) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.portLocked(p)
}

func (s *ProgramStore) portLocked(p *outsideProgram) int { return cmp.Or(s.ports[p.ID], p.Port) }

// open says whether a program is open and listens. One that works on a call of Chimera's is, and isn't knocked at: Blender's
// add-on picks nobody up while a script runs and lets five callers wait, so a few knocks later it would look closed.
func (s *ProgramStore) open(p *outsideProgram) bool {
	s.mu.Lock()
	port, l := s.portLocked(p), s.live[p.ID]
	s.mu.Unlock()
	return port == 0 || l != nil && l.busy.Load() || programListens(port)
}

// programListens says whether something listens at a port of this computer, also when it's too busy to pick up: with its
// line of callers full, as somebody else's script runs or one that a reply no longer waits for, a knock isn't answered in
// time. Where nobody listens it's refused at once (but on Windows, where neither is).
func programListens(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 500*time.Millisecond)
	if err == nil {
		c.Close()
		return true
	}
	var late net.Error
	return runtime.GOOS != "windows" && errors.As(err, &late) && late.Timeout()
}

// use is where the server of a program that's switched on is ("": it's off, or it's another one than was said yes to).
func (s *ProgramStore) use(p *outsideProgram) string {
	at := p.at()
	s.mu.Lock()
	defer s.mu.Unlock()
	if at == "" || s.stopped || s.on[p.ID] != at {
		return ""
	}
	return at
}

// programRow is a program as the page shows it (web/programs.js).
type programRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Server string `json:"server,omitempty"` // where its server is; "": there's none here
	On     bool   `json:"on"`
	Open   bool   `json:"open"`
	Port   int    `json:"port,omitempty"`       // where it listens for its server
	Usual  int    `json:"usual_port,omitempty"` // and where it does, unless its own settings say another place
	// Of is the program this is a second way to work in: one of the chat's own (programs_own.go). Why: that can't be had here.
	Of  string `json:"of,omitempty"`
	Why string `json:"why,omitempty"`
	// Tools are those a chat that begins to work in it now gets, and Tokens about what they and what's said of it add to each
	// of the chat's requests, once its server has said which it has; Does is what a model can do with each tool.
	Tools  []string          `json:"tools,omitempty"`
	Tokens int               `json:"tokens,omitempty"`
	Does   map[string]string `json:"does,omitempty"`
}

func (s *ProgramStore) View() []programRow {
	out := []programRow{}
	for i := range s.knows {
		p := &s.knows[i]
		r := programRow{ID: p.ID, Name: p.Name, Server: p.at(), On: s.use(p) != "", Port: s.port(p), Usual: p.Port}
		r.Open = r.Server != "" && s.open(p)
		s.own.view(s, p, &r)
		r.Tools, r.Tokens = s.adds(p)
		for tool, w := range p.Tools {
			if w.Does != "" {
				if r.Does == nil {
					r.Does = map[string]string{}
				}
				r.Does[p.called(tool)] = w.Does
			}
		}
		out = append(out, r)
	}
	return out
}

// Switch is the person's yes to a program's server as it is here, or their no.
func (s *ProgramStore) Switch(id string, on bool) error {
	p := s.program(id)
	if p == nil {
		return errors.New("Chimera doesn't know that program")
	}
	at := p.at()
	if on && at == "" {
		return errors.New(p.Name + "'s server isn't on this computer")
	}
	s.mu.Lock()
	was, had := s.on[id]
	if on {
		s.on[id] = at
	} else {
		delete(s.on, id)
	}
	err := s.saveLocked()
	if err != nil && on { // the file doesn't have it; a no holds for now all the same
		if delete(s.on, id); had {
			s.on[id] = was
		}
	}
	l := s.live[id]
	if !on || was != at {
		delete(s.live, id)
		delete(s.listed, id) // the next one may have others
	} else {
		l = nil
	}
	s.mu.Unlock()
	l.endSoon()
	if !on && p.Of != "" {
		go s.own.endAll(false)
	}
	return err
}

// SetPort keeps where a program listens for its server, for one whose own settings say another place than the usual one
// (0: the usual one again). Its server is told as it starts, so one that runs is ended.
func (s *ProgramStore) SetPort(id string, port int) error {
	p := s.program(id)
	switch {
	case p == nil:
		return errors.New("Chimera doesn't know that program")
	case p.PortIn == "" || p.Of != "": // (and one of a chat's own has none that anybody could say)
		return errors.New(p.Name + "'s server can't be told another port")
	case port != 0 && !programPort(port):
		return errBadPort
	}
	s.mu.Lock()
	was := s.portLocked(p)
	before := maps.Clone(s.ports)
	if delete(s.ports, id); port != 0 && port != p.Port {
		s.ports[id] = port
	}
	err := s.saveLocked()
	if err != nil {
		s.ports = before
	}
	var l *programLive
	if s.portLocked(p) != was {
		l = s.live[id]
		delete(s.live, id)
	}
	s.mu.Unlock()
	l.endSoon()
	return err
}

// endSoon is end, without keeping the page waiting for a server that takes its time.
func (l *programLive) endSoon() {
	if l == nil {
		return
	}
	ended := make(chan struct{})
	go func() { defer close(ended); l.end() }()
	select {
	case <-ended:
	case <-time.After(time.Second):
	}
}

// end stops a server that isn't to be used any more, also in the middle of a call.
func (l *programLive) end() {
	l.over() // who has the turn is called off by that, and gives it back
	l.turn <- struct{}{}
	l.close()
	<-l.turn
}

// while is ctx, which ends as well once the program isn't to be used any more.
func (l *programLive) while(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(l.off, cancel)
	return ctx, func() { stop(); cancel() }
}

// close stops the server. For who has the turn.
func (l *programLive) close() {
	if l.idle != nil {
		l.idle.Stop()
	}
	if l.server != nil {
		l.server.stop()
	}
	l.server, l.tools = nil, nil
}

// Stop ends all of them, as Chimera quits.
func (s *ProgramStore) Stop() {
	s.mu.Lock()
	s.stopped = true
	all := s.live
	s.live = map[string]*programLive{}
	s.mu.Unlock()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); s.own.endAll(true) }()
	for _, l := range all {
		wg.Add(1)
		go func() { defer wg.Done(); l.end() }()
	}
	wg.Wait()
}

// liveAt is a program's while the person's yes to its server at that place holds (nil: it doesn't).
func (s *ProgramStore) liveAt(id, at string) *programLive {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || at == "" || s.on[id] != at {
		return nil
	}
	l := s.live[id]
	if l == nil {
		l = &programLive{turn: make(chan struct{}, 1), env: programEnv()}
		if p := s.program(id); p != nil {
			if l.port = s.portLocked(p); p.PortIn != "" && l.port > 0 {
				l.env = append(l.env, fmt.Sprintf("%s=%d", p.PortIn, l.port))
			}
		}
		l.off, l.over = context.WithCancel(context.Background())
		s.live[id] = l
	}
	return l
}

// take has an open program's server ready, with its tools listed, for the caller alone until leave is called. most is how
// long it may wait while somebody else has it (0: until ctx ends).
func (s *ProgramStore) take(ctx context.Context, p *outsideProgram, most time.Duration) (l *programLive, leave func(), err error) {
	if s.use(p) != "" && !s.open(p) {
		return nil, nil, errNotOpen{p}
	}
	return s.takeServer(ctx, p, most)
}

// errNotOpen is a program that isn't open, or doesn't listen.
type errNotOpen struct{ p *outsideProgram }

func (e errNotOpen) Error() string { return e.p.notOpen() }

// takeServer is take, whether or not the program itself is open: its server is a program of its own, and says which tools
// it has all the same.
func (s *ProgramStore) takeServer(ctx context.Context, p *outsideProgram, most time.Duration) (l *programLive, leave func(), err error) {
	off := errors.New(p.Name + " isn't switched on for models")
	at := s.use(p)
	if at == "" {
		return nil, nil, off
	}
	if l = s.liveAt(p.ID, at); l == nil {
		return nil, nil, off
	}
	var late <-chan time.Time
	if most > 0 {
		t := time.NewTimer(most)
		defer t.Stop()
		late = t.C
	}
	select {
	case l.turn <- struct{}{}:
	case <-l.off.Done():
		return nil, nil, off
	case <-late:
		return nil, nil, errProgramBusy
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	if l.idle != nil {
		l.idle.Stop()
	}
	leave = func() {
		if l.off.Err() != nil { // switched off meanwhile
			l.close()
		} else if l.server != nil {
			l.idle = time.AfterFunc(programIdleMost, func() {
				select {
				case l.turn <- struct{}{}:
					l.close()
					<-l.turn
				default: // it's in use again
				}
			})
		}
		<-l.turn
	}
	if err = l.ready(ctx, append([]string{at}, p.Args...), p.Never); err != nil {
		leave()
		if err = fmt.Errorf("%s: %w", p.Name, err); l.off.Err() != nil {
			err = off
		}
		return nil, nil, err
	}
	s.mu.Lock()
	s.listed[p.ID] = programTools{at: at, when: l.listed, tools: slices.Clone(l.tools)}
	s.mu.Unlock()
	return l, leave, nil
}

// toolsOf are a program's tools, whether or not it's open, waited for no longer than most. While somebody else works in it,
// or when its server fails now, those it had last will do. A server that failed isn't waited for again at once: every
// message of a chat would wait for it.
func (s *ProgramStore) toolsOf(p *outsideProgram, most time.Duration) ([]mcpTool, error) {
	at := s.use(p)
	s.mu.Lock()
	last := s.listed[p.ID]
	s.mu.Unlock()
	if at == "" || last.at != at {
		last = programTools{}
	}
	had, turn := len(last.tools) > 0, time.Duration(0) // with none yet, whoever has it now asks for them too
	if had {
		turn = programTurnMost
	}
	switch lately := time.Since(last.failed) < programTryAgain; {
	case had && (lately || time.Since(last.when) < programListsLast):
		return last.tools, nil
	case lately:
		return nil, last.why
	}
	ctx, cancel := context.WithTimeout(context.Background(), most)
	defer cancel()
	l, leave, err := s.takeServer(ctx, p, turn)
	if err == nil {
		defer leave()
		return slices.Clone(l.tools), nil
	}
	if had && errors.Is(err, errProgramBusy) {
		return last.tools, nil
	}
	if ctx.Err() != nil {
		err = fmt.Errorf("its server hadn't answered after %s", fmtSecs(most.Seconds()))
	}
	s.mu.Lock()
	if now := s.listed[p.ID]; at != "" && s.on[p.ID] == at && (now.at != at || now.when.Equal(last.when)) { // and it hasn't answered somebody else meanwhile
		last.at, last.failed, last.why = at, time.Now(), err
		s.listed[p.ID] = last
	}
	s.mu.Unlock()
	if had {
		return last.tools, nil
	}
	return nil, err
}

// ready starts the server unless it runs, and lists its tools unless they were lately. For who has the turn.
func (l *programLive) ready(ctx context.Context, argv, never []string) error {
	if err := l.off.Err(); err != nil {
		return err
	}
	ctx, cancel := l.while(ctx)
	defer cancel()
	if l.server != nil && l.server.ended() {
		l.close()
	}
	if l.server == nil {
		m, err := startMCP(ctx, argv, l.env, os.TempDir())
		if err != nil {
			return err
		}
		l.server = m
	}
	if l.tools == nil || l.server.changedTools() || time.Since(l.listed) > programListsLast {
		tctx, cancel := context.WithTimeout(ctx, mcpStartWait)
		defer cancel()
		tools, err := l.server.tools(tctx)
		if err != nil {
			return err
		}
		l.tools, l.listed = slices.DeleteFunc(tools, func(t mcpTool) bool { return slices.Contains(never, t.Name) }), time.Now()
	}
	return l.off.Err()
}

func (p *outsideProgram) notOpen() string {
	return p.Name + " isn't open, or doesn't listen (its MCP add-on has to be on)"
}

// programEnv is a bare environment with the person's home folder: no key or token of Chimera's goes along.
func programEnv() []string {
	env := []string{"HOME=" + homeDir(), "TMPDIR=" + os.TempDir(), "TMP=" + os.TempDir(), "TEMP=" + os.TempDir(), "LANG=en_US.UTF-8",
		"PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1", "PYTHONIOENCODING=utf-8"}
	if runtime.GOOS != "windows" {
		return append(env, "PATH=/usr/bin:/bin:/usr/sbin:/sbin")
	}
	env = append(env, "USERPROFILE="+homeDir(), "PATH="+os.Getenv("PATH"))
	for _, k := range []string{"SystemRoot", "WINDIR", "COMSPEC", "APPDATA", "LOCALAPPDATA"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// ---------- in a catalogue ----------

// addPrograms puts the tools of open programs that fit a request into a catalogue: a few of each program the request is
// about, when it's switched on. It starts the program's server when that doesn't run, so it can take a moment.
func (a *App) addPrograms(ctx context.Context, c *orchCatalogue, scope pluginScope, request string) {
	if a.programs == nil || a.elsewhere(scope) {
		return
	}
	said := requestWords(request)
	for i := range a.programs.knows {
		p := &a.programs.knows[i]
		if p.Of != "" || a.programs.use(p) == "" || !slices.ContainsFunc(p.About, func(w string) bool { return said[w] }) {
			continue
		}
		l, leave, err := a.programs.take(ctx, p, programTurnMost)
		if err != nil {
			log.Printf("programs: %s isn't offered: %v", p.Name, err)
			why := "it couldn't be reached"
			switch {
			case errors.Is(err, errProgramBusy):
				why = err.Error()
			case !a.programs.open(p):
				why = "not open, or its MCP add-on is off"
			}
			c.NotNow = append(c.NotNow, p.Name+" ("+why+")")
			continue
		}
		tools := slices.Clone(l.tools)
		leave()
		for _, t := range p.fitting(tools, said) {
			if err := c.addOutside(orchOutside{From: p.ID, Name: t.Name, Computer: c.Here, Reads: p.looks(t), What: t.Description, Schema: t.Schema}); err != nil {
				log.Printf("programs: %s's tool isn't offered: %v", p.Name, err)
			}
		}
	}
}

// requestWords are the words of some text, in small letters.
func requestWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		out[w] = true
	}
	return out
}

// fitting are the tools offered for a request: the program's first ones, then those that speak of the same things.
func (p *outsideProgram) fitting(tools []mcpTool, said map[string]bool) []mcpTool {
	score := func(t mcpTool) (n int) {
		if i := slices.Index(p.First, t.Name); i >= 0 {
			return 1000 - i
		}
		in := func(words string) (n int) {
			for w := range requestWords(words) {
				if len(w) > 3 && said[w] && !slices.Contains(p.About, w) && !slices.Contains(programPlain, w) {
					n++
				}
			}
			return n
		}
		return 2*in(strings.ReplaceAll(t.Name, "_", " ")) + in(truncate(t.Description, 2000))
	}
	type scored struct {
		t mcpTool
		n int
	}
	var fit []scored
	for _, t := range tools {
		if n := score(t); n > 1 {
			fit = append(fit, scored{t, n})
		}
	}
	slices.SortStableFunc(fit, func(x, y scored) int { return cmp.Compare(y.n, x.n) })
	var out []mcpTool
	for _, f := range fit[:min(len(fit), programToolsMost)] {
		out = append(out, f.t)
	}
	return out
}

// programPlain are words that say nothing of what a request is about.
var programPlain = []string{"with", "that", "this", "these", "those", "from", "into", "then", "than", "them", "they", "their", "there", "each", "every", "have", "make", "made",
	"what", "when", "where", "which", "while", "will", "would", "your", "name", "names", "named", "only", "also", "like", "some", "more", "most", "other", "over", "such", "used", "using",
	"scene", "object", "objects", "code", "python", "data", "type", "return", "current", "main"}

// looks says whether a tool may run without a question.
func (p *outsideProgram) looks(t mcpTool) bool {
	return t.Annotations.ReadOnly && slices.Contains(p.Looks, t.Name)
}

// ---------- a call ----------

// Call has a program's tool do something for the person's own reply, and asks them first, each time, unless it only looks.
// why is what the model says it's for. The error is what the model reads. Noes add up as for whatever else reaches past the
// chat's folder, and what was done after a yes stands in actions.jsonl.
func (s *ProgramStore) Call(ctx context.Context, ask *permits, id string, args orchArgs, why string) (said mcpSaid, err error) {
	said, err = s.call(ctx, ask, id, id, args, func(p *outsideProgram, _ int, t mcpTool, args orchArgs, what string) (string, bool, error) {
		asked, err := ask.eachTime(ctx, what, programAsk(p, t, args, why))
		return permitWords(AskAnswer{Yes: true}, false), asked, err
	})
	said.Words, _ = guardWebText(said.Words)
	return said, err
}

// programPermit asks whether a program's tool may be called with these arguments, in the program that listens at port. It
// says how that was allowed, and whether the person was asked for it now. what is the call in words.
type programPermit func(p *outsideProgram, port int, t mcpTool, args orchArgs, what string) (how string, asked bool, err error)

// call is Call with whom to ask, and how. called is the tool's name in what the model reads. What it gives hasn't been
// through a guard yet (guardWebText).
func (s *ProgramStore) call(ctx context.Context, ask *permits, id, called string, args orchArgs, permit programPermit) (said mcpSaid, err error) {
	if ask == nil || ask.gen == nil {
		return said, errNobodyHere
	}
	from, name, _ := strings.Cut(id, "/")
	p := s.program(from)
	if p == nil {
		return said, fmt.Errorf("There's no program %q here.", shortLine(from, 60))
	}
	find := func() (l *programLive, leave func(), t mcpTool, err error) {
		if l, leave, err = s.take(ctx, p, 0); err != nil {
			return
		}
		i := slices.IndexFunc(l.tools, func(t mcpTool) bool { return t.Name == name })
		if i < 0 {
			leave()
			return nil, nil, t, fmt.Errorf("%s has no tool %q", p.Name, shortLine(name, 80))
		}
		return l, leave, l.tools[i], nil
	}
	l, leave, tool, err := find()
	if err != nil {
		return said, err
	}
	args, err = programArgs(called, tool, p.filled(tool, args))
	looks := p.looks(tool)
	if err != nil || !looks {
		leave() // nobody waits for the program while the person thinks
	}
	if err != nil {
		return said, err
	}
	if !looks {
		b, _ := json.Marshal(args)
		port := l.port
		what := p.Name + p.which(port) + ", " + name + ": " + truncate(string(b), 2000)
		var how string
		var asked bool
		if how, asked, err = permit(p, port, tool, args, id+" "+string(b)); err != nil {
			switch {
			case !asked:
			case errors.Is(err, errSaidNo):
				ask.did(id, what, "no", false)
			case errors.Is(err, errNoAnswer):
				ask.did(id, what, "no answer", false)
			}
			return said, err
		}
		defer func() { ask.did(id, what, how, err != nil || said.Failed) }()
		now := tool
		if l, leave, now, err = find(); err != nil {
			return said, err
		}
		if string(now.Schema) != string(tool.Schema) || now.Description != tool.Description {
			leave()
			return said, fmt.Errorf("%s changed what %s does while the person was asked, so nothing was done", p.Name, name)
		}
		if l.port != port { // another one: the yes wasn't for that
			leave()
			return said, fmt.Errorf("another %s was set in Chimera's settings while the person was asked, so nothing was done", p.Name)
		}
	}
	defer leave()
	return s.callNow(ctx, p, l, name, args, looks)
}

// callNow calls a tool of a program's server, for who has its turn.
func (s *ProgramStore) callNow(ctx context.Context, p *outsideProgram, l *programLive, name string, args orchArgs, looks bool) (said mcpSaid, err error) {
	cctx, cancel := context.WithTimeout(ctx, programCallMost)
	defer cancel()
	cctx, done := l.while(cctx)
	defer done()
	l.busy.Store(true)
	defer l.busy.Store(false)
	start := time.Now()
	said, err = l.server.call(cctx, name, args)
	said.took = time.Since(start)
	log.Printf("programs: %s/%s: %.1fs, failed %v, error %v", p.ID, name, said.took.Seconds(), said.Failed, err != nil)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			err = errors.New("the person stopped it")
		case l.off.Err() != nil:
			err = errors.New("it was switched off for models, or told another port, meanwhile")
		case cctx.Err() != nil:
			err = fmt.Errorf("it took longer than %s, so Chimera gave up on it", fmtSecs(programCallMost.Seconds()))
		}
		var its *mcpError
		if said.left = !looks && !errors.As(err, &its); said.left {
			err = fmt.Errorf("%s: %w. It may have been done, or part of it: look before you try again", p.Name, err)
		} else {
			words, _ := guardWebText(err.Error())
			err = fmt.Errorf("%s: %s", p.Name, words)
		}
		return said, err
	}
	if len(said.Pictures) == 0 && !said.Failed {
		said.Pictures = p.picturesLeft(said.Words, start)
	}
	return said, nil
}

// picturesLeft are the pictures a call made that its answer only names: Blender's renders into a folder of its own for such
// things, and says where. Only a picture made since then is taken, from that folder or the system's own for things in
// passing: what a server says can't have any other file of the person's brought into a chat.
func (p *outsideProgram) picturesLeft(words string, since time.Time) (out []mcpPicture) {
	var said any
	if json.Unmarshal([]byte(words), &said) != nil {
		said = words
	}
	temp, _ := filepath.EvalSymlinks(os.TempDir())
	for _, s := range stringsIn(said) {
		s = strings.TrimSpace(s)
		if len(out) == mcpPicsMost || !filepath.IsAbs(s) || !slices.Contains([]string{".png", ".jpg", ".jpeg", ".webp"}, fileExt(s)) {
			continue
		}
		full, err := filepath.EvalSymlinks(s)
		if err != nil || !(inDir(temp, full) || p.Leaves != "" && filepath.Base(filepath.Dir(full)) == p.Leaves) {
			continue
		}
		st, err := os.Lstat(full)
		if err != nil || !st.Mode().IsRegular() || st.Size() > mcpLineMax || st.ModTime().Before(since.Add(-2*time.Second)) {
			continue
		}
		if b, err := readFile(full); err == nil {
			if kind := sniffMIME(full, b); strings.HasPrefix(kind, "image/") {
				out = append(out, mcpPicture{kind, b})
			}
		}
	}
	return out
}

// programArgs checks a call's arguments against the tool's own words for them. The caller's stay as they are.
func programArgs(id string, t mcpTool, args orchArgs) (orchArgs, error) {
	b, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	own := orchArgs{}
	if err := json.Unmarshal(b, &own); err != nil {
		return nil, err
	}
	if own == nil {
		own = orchArgs{}
	}
	props, need, others, err := orchOutside{Schema: t.Schema}.args()
	if err != nil {
		return nil, fmt.Errorf("%s can't be used: %w", id, err)
	}
	if others {
		for k := range own {
			if _, ok := props[k]; !ok {
				props[k] = optionSchema{}
			}
		}
	}
	var wrong []string
	orchArgsOK(id, own, props, need, func(f string, a ...any) { wrong = append(wrong, fmt.Sprintf(f, a...)) })
	if len(wrong) > 0 {
		return nil, errors.New(strings.Join(wrong, ". ") + ".")
	}
	return own, nil
}

// programAsk is the question before a tool changes anything. It shows every argument whole. There's no yes for longer:
// one for code would be a yes to whatever comes next.
func programAsk(p *outsideProgram, t mcpTool, args orchArgs, why string) Ask {
	a := Ask{Title: fmt.Sprintf("Use %s in %s?", t.Name, p.Name), Why: why, Yes: "Allow once",
		Lines: []string{"It can change what you have open in " + p.Name + ", and files on this computer. It runs in " + p.Name + " itself, outside Chimera's fence."}}
	k := ""
	if k, a.Code = programAskArgs(args); k != "" {
		a.Lines = append(a.Lines, "Its "+k+":")
	}
	return a
}

// programAskArgs is all of what a call would hand over, as a question shows it: the words themselves when it's one text,
// with what it's called, else everything by its name.
func programAskArgs(args orchArgs) (of, code string) {
	if len(args) == 1 {
		for k, v := range args {
			if s, ok := v.(string); ok {
				return k, s
			}
		}
	}
	if len(args) == 0 {
		return "", ""
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(args)
	return "", strings.TrimSpace(b.String())
}

// ---------- routes ----------

func (a *App) programRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/programs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"programs": a.programs.View()})
	})
	mux.HandleFunc("POST /api/programs/{id}", func(w http.ResponseWriter, r *http.Request) { // on this computer only (phoneRefused)
		var req struct {
			On   *bool `json:"on"`
			Port *int  `json:"port"` // where it listens, when its own settings say another place than the usual one; 0: the usual one
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if req.On == nil && req.Port == nil {
			writeErr(w, 400, "say whether it's on, or its port")
			return
		}
		id := r.PathValue("id")
		if req.Port != nil {
			if slices.Contains(a.closedPorts(false), *req.Port) {
				writeErr(w, 400, fmt.Sprintf("Chimera itself uses %d: pick another port, in the program's own settings too", *req.Port))
				return
			}
			if err := a.programs.SetPort(id, *req.Port); err != nil {
				writeProgramErr(w, err)
				return
			}
		}
		if req.On != nil {
			if err := a.programs.Switch(id, *req.On); err != nil {
				writeProgramErr(w, err)
				return
			}
		}
		a.changed(revPrograms)
		writeJSON(w, 200, map[string]any{"programs": a.programs.View()})
	})
}

// writeProgramErr says why a program can't be switched on or given its port.
func writeProgramErr(w http.ResponseWriter, err error) {
	switch {
	case notWritten(err):
		writeErr(w, 500, "That couldn't be saved: "+osWords(err)+".")
	case errors.Is(err, errBadPort):
		writeErr(w, 400, err.Error())
	default:
		writeErr(w, 404, err.Error())
	}
}
