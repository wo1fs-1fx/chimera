package main

// Programs the person has open that an orchestrator can work in through an MCP server beside them (mcp.go; Dec 26 2026,
// the user's "Yes, add MCP"). Blender is the first. Its server is the one the Blender project makes; Chimera installs
// none, and finds one that's here already.
//
// Such a server runs outside Chimera's fence and does what it does with all the person may do, so:
//
//   - It's off until the person switches it on, and the yes is for the program at that place: another one needs a new yes.
//     Until then nothing of it is started.
//   - A tool is used without a question only when Chimera's own list says it just looks, and the server says so too. A
//     server's word alone isn't enough: Blender's calls its render "read only", which writes a file wherever it's told.
//     Everything else is asked about each time, with all of what would be done.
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
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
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
)

var errProgramBusy = errors.New("busy with something else")

// outsideProgram is what Chimera knows of such a program.
type outsideProgram struct {
	ID, Name string
	Server   map[string][]string // system → where its server may be (appPlaces' words)
	Args     []string
	Port     int      // where the program itself listens for its server, on this computer: nothing there means it isn't open (0: not known)
	About    []string // words of a request that's about such work
	First    []string // the tools that are offered first
	Looks    []string // those that only look, and take no path of the person's
	Never    []string // those that aren't used
	Leaves   string   // the name of the folder it leaves files in that it hands on, wherever that is ("": none)
}

// ownPrograms are the programs Chimera knows. Blender's tools as of its server 1.0.1 (Dec 26 2026).
var ownPrograms = []outsideProgram{{
	ID: "blender", Name: "Blender", Port: 9876,
	// Claude's app keeps the Blender project's server among its extensions.
	Server: map[string][]string{
		"mac":     {"~/Library/Application Support/Claude/Claude Extensions/ant.dir.gh.blender.blender-mcp/.venv/bin/blender-mcp"},
		"windows": {"$APPDATA/Claude/Claude Extensions/ant.dir.gh.blender.blender-mcp/.venv/Scripts/blender-mcp.exe"},
	},
	About: []string{"blender", "blend", "3d", "render", "mesh", "viewport", "sculpt", "bpy"},
	First: []string{"get_objects_summary", "get_object_detail_summary", "execute_blender_code", "get_screenshot_of_area_as_image", "render_viewport_to_path"},
	Looks: []string{"get_objects_summary", "get_object_detail_summary", "get_blendfile_summary_datablocks", "get_blendfile_summary_missing_files",
		"get_blendfile_summary_of_linked_libraries", "get_blendfile_summary_path_info", "get_blendfile_summary_usage_guess",
		"get_screenshot_of_area_as_image", "get_screenshot_of_window_as_image", "get_screenshot_of_window_as_json",
		"get_python_api_docs", "search_api_docs", "search_manual_docs"},
	Leaves: "blender_mcp",
	// These open a file in a second Blender, away from the one the person sees.
	Never: []string{"execute_blender_code_for_cli", "get_blendfile_summary_datablocks_for_cli", "get_blendfile_summary_missing_files_for_cli",
		"get_blendfile_summary_of_linked_libraries_for_cli", "get_blendfile_summary_path_info_for_cli", "get_blendfile_summary_usage_guess_for_cli"},
}}

// ProgramStore is those programs on this computer, what the person switched on, and the servers that run.
type ProgramStore struct {
	path  string // <data>/programs.json
	knows []outsideProgram

	mu      sync.Mutex
	on      map[string]string // id → where its server was when the person said yes
	live    map[string]*programLive
	stopped bool
}

// programLive is a program's server while it runs. turn is held by whoever uses it: such a program does one thing at a time.
type programLive struct {
	turn chan struct{}
	off  context.Context // ends once it isn't to be used any more, and whatever is done with it ends too
	over context.CancelFunc

	server *mcpServer // with the turn, like the rest
	tools  []mcpTool
	listed time.Time
	idle   *time.Timer
}

func NewProgramStore(dataDir string) *ProgramStore {
	s := &ProgramStore{path: filepath.Join(dataDir, "programs.json"), knows: ownPrograms, on: map[string]string{}, live: map[string]*programLive{}}
	var kept struct {
		On map[string]string `json:"on"`
	}
	readKept(s.path, &kept)
	if kept.On != nil {
		s.on = kept.On
	}
	return s
}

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

func (p *outsideProgram) open() bool { return p.Port == 0 || portBusy(p.Port) }

// use is where the server of a program that's switched on is ("": it's off, or it's another one than was said yes to).
func (s *ProgramStore) use(p *outsideProgram) string {
	at := p.at()
	s.mu.Lock()
	defer s.mu.Unlock()
	if at == "" || s.stopped || s.on[p.ID] != at || !orchestratorTried {
		return ""
	}
	return at
}

// programRow is a program as Settings may show it.
type programRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Server string `json:"server,omitempty"` // where its server is; "": there's none here
	On     bool   `json:"on"`
	Open   bool   `json:"open"`
}

func (s *ProgramStore) View() []programRow {
	out := []programRow{}
	for i := range s.knows {
		p := &s.knows[i]
		r := programRow{ID: p.ID, Name: p.Name, Server: p.at(), On: s.use(p) != ""}
		r.Open = r.Server != "" && p.open()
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
	b, err := json.MarshalIndent(map[string]any{"on": s.on}, "", "  ")
	if err == nil {
		err = writeFileAtomic(s.path, b)
	}
	if err != nil && on { // the file doesn't have it; a no holds for now all the same
		if delete(s.on, id); had {
			s.on[id] = was
		}
	}
	l := s.live[id]
	if !on || was != at {
		delete(s.live, id)
	} else {
		l = nil
	}
	s.mu.Unlock()
	if l != nil {
		ended := make(chan struct{})
		go func() { defer close(ended); l.end() }()
		select {
		case <-ended:
		case <-time.After(time.Second): // the page isn't kept waiting for a server that takes its time
		}
	}
	return err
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
		l = &programLive{turn: make(chan struct{}, 1)}
		l.off, l.over = context.WithCancel(context.Background())
		s.live[id] = l
	}
	return l
}

// take has a program's server ready, with its tools listed, for the caller alone until leave is called. most is how long
// it may wait while somebody else has it (0: until ctx ends).
func (s *ProgramStore) take(ctx context.Context, p *outsideProgram, most time.Duration) (l *programLive, leave func(), err error) {
	off := errors.New(p.Name + " isn't switched on for models")
	at := s.use(p)
	if at == "" {
		return nil, nil, off
	}
	if !p.open() {
		return nil, nil, errors.New(p.notOpen())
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
	return l, leave, nil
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
		m, err := startMCP(ctx, argv, programEnv(), os.TempDir())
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
		if a.programs.use(p) == "" || !slices.ContainsFunc(p.About, func(w string) bool { return said[w] }) {
			continue
		}
		l, leave, err := a.programs.take(ctx, p, programTurnMost)
		if err != nil {
			log.Printf("programs: %s isn't offered: %v", p.Name, err)
			why := "it couldn't be reached"
			switch {
			case errors.Is(err, errProgramBusy):
				why = err.Error()
			case !p.open():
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
				if len(w) > 3 && said[w] && !slices.Contains(p.About, w) {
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

// looks says whether a tool may run without a question.
func (p *outsideProgram) looks(t mcpTool) bool {
	return t.Annotations.ReadOnly && slices.Contains(p.Looks, t.Name)
}

// ---------- a call ----------

// Call has a program's tool do something for the person's own reply, and asks them first unless it only looks. why is
// what the model says it's for. The error is what the model reads. Noes add up as for whatever else reaches past the chat's
// folder, and what was done after a yes stands in actions.jsonl.
func (s *ProgramStore) Call(ctx context.Context, ask *permits, id string, args orchArgs, why string) (said mcpSaid, err error) {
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
	args, err = programArgs(id, tool, args)
	looks := p.looks(tool)
	if err != nil || !looks {
		leave() // nobody waits for the program while the person thinks
	}
	if err != nil {
		return said, err
	}
	if !looks {
		b, _ := json.Marshal(args)
		what := p.Name + ", " + name + ": " + truncate(string(b), 2000)
		if asked, err := ask.eachTime(ctx, id+" "+string(b), programAsk(p, tool, args, why)); err != nil {
			switch {
			case !asked:
			case errors.Is(err, errSaidNo):
				ask.did(id, what, "no", false)
			case errors.Is(err, errNoAnswer):
				ask.did(id, what, "no answer", false)
			}
			return said, err
		}
		defer func() { ask.did(id, what, "yes, once", err != nil || said.Failed) }()
		now := tool
		if l, leave, now, err = find(); err != nil {
			return said, err
		}
		if string(now.Schema) != string(tool.Schema) || now.Description != tool.Description {
			leave()
			return said, fmt.Errorf("%s changed what %s does while the person was asked, so nothing was done", p.Name, name)
		}
	}
	defer leave()
	cctx, cancel := context.WithTimeout(ctx, programCallMost)
	defer cancel()
	cctx, done := l.while(cctx)
	defer done()
	start := time.Now()
	said, err = l.server.call(cctx, name, args)
	log.Printf("programs: %s: %.1fs, failed %v, error %v", id, time.Since(start).Seconds(), said.Failed, err != nil)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			err = errors.New("the person stopped it")
		case l.off.Err() != nil:
			err = errors.New("it was switched off for models meanwhile")
		case cctx.Err() != nil:
			err = fmt.Errorf("it took longer than %s, so Chimera gave up on it", fmtSecs(programCallMost.Seconds()))
		}
		var its *mcpError
		if !looks && !errors.As(err, &its) {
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
	said.Words, _ = guardWebText(said.Words)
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
	if len(args) == 1 {
		for k, v := range args {
			if s, ok := v.(string); ok {
				a.Lines = append(a.Lines, "Its "+k+":")
				a.Code = s
				return a
			}
		}
	}
	if len(args) > 0 {
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(args)
		a.Code = strings.TrimSpace(b.String())
	}
	return a
}

// ---------- routes ----------

func (a *App) programRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/programs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"programs": a.programs.View()})
	})
	mux.HandleFunc("POST /api/programs/{id}", func(w http.ResponseWriter, r *http.Request) { // on this computer only (phoneRefused)
		var req struct {
			On *bool `json:"on"`
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if req.On == nil {
			writeErr(w, 400, "say whether it's on")
			return
		}
		if *req.On && !orchestratorTried { // nothing else works in them
			writeErr(w, 409, errOrchestratorUntried.Error())
			return
		}
		if err := a.programs.Switch(r.PathValue("id"), *req.On); err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		a.changed(revApps)
		writeJSON(w, 200, map[string]any{"programs": a.programs.View()})
	})
}
