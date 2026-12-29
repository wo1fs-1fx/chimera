package main

// The Blenders of chats' own while they run (programs_own.go has what a chat does in one). Each is the Blender that's installed
// here, started without a window, with the person's own MCP add-on copied beside it and programs_own.py in it. It listens on a port
// of its own, where Blender's MCP server finds it.
//
// It stands behind the fence that scripts have (macScriptProfile): no internet and none of this computer's servers, no other
// programs, nothing of the person's files. What's open to it is the chat's folder, and in there what was in it before stays as it
// is: a script may read that and write beside it, but not change it (keep), nor see what's hidden or holds keys. The fence is made as
// it starts, so when something else has come there since, a picture the person attached say, it's started again before the next
// script (ownFencedAnew).
//
//   - One for a chat, and ownMost at a time. A chat that comes later takes the place of one no reply uses, or waits.
//   - One thing is done in it at a time (programLive.turn), whoever asks.
//   - A script can hang it, end it, or fill the memory or the drive: then it's ended, and the next call starts it again with the
//     scene as it was saved last.
//   - It ends with Chimera, however that ends (startWatchdog), after ten idle minutes, when the switch goes off and when the chat goes.

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed programs_own.py
var ownBlenderPy string

const (
	ownMost      = 2     // Blenders of chats' own at a time
	ownThere     = 1000  // things in a chat's folder: with more, which of them were there before can't be kept apart
	ownNamesMost = 50000 // and how long their names may be together: macOS takes no fence with more than 65,535 bytes of them
	ownMadeKept  = 200   // names a chat keeps of what its scripts made there
)

// ownAddOnFrom is the oldest Blender the MCP add-on works in, by its own word.
var ownAddOnFrom = [2]int{5, 1}

// (Tests set their own.)
var (
	ownStartMost = 90 * time.Second // the first start of a Blender reads it all from the disk
	ownCallMost  = 2 * time.Minute  // what a script may take, as run_script's in Blender
	ownAsideMost = time.Minute      // what Chimera's own do after it, and a picture
	ownIdleMost  = 10 * time.Minute
	ownEndWait   = 2 * time.Second
	ownEndMost   = 15 * time.Second // and until nobody waits for it any more
	ownLooks     = time.Second      // how often the drive is looked at
	ownDriveMost = int64(20 << 30)  // what one may write,
	ownDriveFree = int64(2 << 30)   // and what it leaves free
)

var (
	errOwnGone  = errors.New("its Blender ended")
	errOwnDrive = errors.New("it was filling the drive")
	errOwnOff   = errors.New("switched off")
)

// errOwnSlow is a call that took longer than it may.
type errOwnSlow struct{ most time.Duration }

func (e errOwnSlow) Error() string { return "it was still running after " + durWords(e.most) }

// OwnScene is what a chat keeps of the Blender of its own: what its scene is called in the folder, without the ending, and what
// else its scripts made there, which they may change again. Folder is where that was.
type OwnScene struct {
	Name   string   `json:"name"`
	Folder string   `json:"folder"`
	Made   []string `json:"made,omitempty"`
	// Left is how the files among those were once the last script had run (leftAs): one that's another since is the person's, who
	// drew on it, say.
	Left map[string]string `json:"left,omitempty"`

	known bool // it was the chat's before (sceneIn): what has its name in the folder is that scene
}

// leftAs is how a file in a folder is now, to tell later whether it's still the same: "" when it isn't there, and for a folder.
func leftAs(folder, name string) string {
	st, err := os.Lstat(filepath.Join(folder, name))
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return fmt.Sprint(st.Size(), " ", st.ModTime().UnixNano())
}

// ownBlenders are those that run, by their chats.
type ownBlenders struct {
	app *App

	mu      sync.Mutex
	by      map[string]*ownBlender
	replies map[string]int    // how many of a chat's replies use its Blender now
	names   map[string]string // each scene's path without its ending, and the chat that writes there
	freed   chan struct{}     // closed, and made anew, when one may be to be had
	stopped bool
	asks    atomic.Bool // its server is being asked which tools it has (view)
}

// ownBlender is a chat's. With its turn (live.turn), but for what says otherwise.
type ownBlender struct {
	chat string
	live *programLive // its MCP server, and the turn on both
	idle time.Time    // since when nothing was done in it (ownBlenders.mu)

	folder  string       // the chat's, by its real path, and what the fence keeps to
	name    string       // its scene's name there
	began   string       // how its scene began: new, opened, or unreadable, with what that file is called now
	port    atomic.Int64 // where it listens (0: nowhere)
	top     string       // a folder for it alone, which goes with it, and
	run     string       // the one in there it may write to: its home and temporary files
	cmd     *exec.Cmd
	over    chan struct{} // closed once it has ended
	said    *tailBuffer
	big     atomic.Bool // ended for the memory it took
	full    atomic.Bool // or for what it wrote
	sleeper *time.Timer
	scene   OwnScene        // what the chat keeps of it (ownKeep)
	saved   bool            // it was in the chat's folder before, or was saved there since. Else a file that comes there with its name is somebody else's
	unsaved bool            // what's in it may be nowhere else: a script ran, and it wasn't saved after that
	kept    map[string]bool // what's in the folder that its fence keeps a script from, as that was made
}

// ---------- whether there can be one ----------

// why is why no chat can have a Blender of its own here ("": it can).
func (o *ownBlenders) why() string {
	if o.app == nil || o.app.tools == nil {
		return "Chimera isn't ready yet"
	}
	blender, info := o.app.tools.Path("blender"), o.app.tools.Info("blender")
	version := strings.TrimPrefix(info.Version, "Blender ")
	switch {
	case sandboxOS != "darwin" || !canSandbox():
		return "it takes a Mac, the only system where Chimera can hold a Blender to the chat's folder"
	case blender == "":
		return "Chimera hasn't found Blender on this computer"
	case version != "" && version != "Blender" && !blenderAtLeast(version, ownAddOnFrom):
		return fmt.Sprintf("it takes Blender %d.%d or newer, and this is %s", ownAddOnFrom[0], ownAddOnFrom[1], version)
	case blenderAddOn(version) == "":
		return "Blender's MCP add-on isn't installed on this computer"
	}
	return ""
}

var ownAddOnSays = regexp.MustCompile(`(?m)^id\s*=\s*"mcp"\s*$`)

// blenderAddOn is the folder of the MCP add-on that's installed in the person's Blender: in this version's folder, or the newest
// there is. CHIMERA_BLENDER_ADDON names one, for a test whose home folder is another.
func blenderAddOn(version string) string {
	is := func(dir string) bool {
		m, err := os.ReadFile(filepath.Join(dir, "blender_manifest.toml"))
		if err != nil || !ownAddOnSays.Match(m) {
			return false
		}
		b, _ := os.ReadFile(filepath.Join(dir, "__init__.py"))
		return strings.Contains(string(b), `"blender_mcp"`) // the command it's started with
	}
	if d := strings.TrimSpace(os.Getenv("CHIMERA_BLENDER_ADDON")); d != "" {
		if !is(d) {
			return ""
		}
		return d
	}
	all, _ := filepath.Glob(filepath.Join(homeDir(), "Library", "Application Support", "Blender", "*", "extensions", "*", "mcp"))
	of := func(dir string) string { return filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(dir)))) }
	slices.SortStableFunc(all, func(x, y string) int {
		a, b := of(x), of(y)
		switch mine := func(v string) bool { return v == version || strings.HasPrefix(version, v+".") }; {
		case mine(a) != mine(b):
			return map[bool]int{true: -1, false: 1}[mine(a)]
		case versionLess(a, b):
			return 1
		case versionLess(b, a):
			return -1
		}
		return 0
	})
	for _, d := range all {
		if blenderAtLeast(of(d), ownAddOnFrom) && is(d) {
			return d
		}
	}
	return ""
}

// ownBeside is the folder a chat's Blender finds its add-on and programs_own.py in, made when it isn't there: a copy in Chimera's
// data folder, which no script can change. The person's own Blender stays as it is.
func ownBeside(dataDir, addOn string) (string, error) {
	files := map[string][]byte{"chimera_own.py": []byte(ownBlenderPy)}
	entries, err := os.ReadDir(addOn)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") || filepath.Ext(e.Name()) != ".py" && filepath.Ext(e.Name()) != ".toml" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(addOn, e.Name()))
		if err != nil {
			return "", err
		}
		files[filepath.Join("extensions", "user_default", "mcp", e.Name())] = b
	}
	sum := sha256.New()
	for _, n := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(sum, "%s %d\n", n, len(files[n]))
		sum.Write(files[n])
	}
	top := filepath.Join(dataDir, "own-blender")
	dir := filepath.Join(top, hex.EncodeToString(sum.Sum(nil))[:16])
	if _, err := os.Stat(filepath.Join(dir, "chimera_own.py")); err == nil {
		return resolved(dir), nil
	}
	if err := os.MkdirAll(top, 0o700); err != nil {
		return "", err
	}
	made, err := os.MkdirTemp(top, "new-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(made)
	for n, b := range files {
		at := filepath.Join(made, n)
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(at, b, 0o600); err != nil {
			return "", err
		}
	}
	older, _ := os.ReadDir(top)
	if err := os.Rename(made, dir); err != nil {
		if _, there := os.Stat(filepath.Join(dir, "chimera_own.py")); there != nil { // another start made it meanwhile
			return "", err
		}
	}
	for _, e := range older {
		if at := filepath.Join(top, e.Name()); at != dir && at != made && !strings.HasPrefix(e.Name(), "new-") {
			_ = os.RemoveAll(at) // of an earlier add-on, or of another Chimera
		}
	}
	return resolved(dir), nil
}

// ---------- the fence ----------

// ownFence is what a chat's Blender may do.
type ownFence struct {
	program string
	folder  string   // the chat's, by its real path
	run     string   // its own home and temporary files
	beside  string   // its add-on, which it only reads
	keep    []string // in the chat's folder, and never changed
	shut    []string // there or anywhere, and never read
	port    int
}

// profile is the fence in sandbox-exec's words: that of a script, with a port to listen on. (Later rules win.)
func (f ownFence) profile() string {
	p := macScriptProfile(f.program, f.folder, f.run)
	// It listens there, and Blender's server comes to it: nothing goes out from here, not even to that port.
	p = strings.Replace(p, "\n(deny network*)", fmt.Sprintf("\n(deny network*)\n(allow network-bind network-inbound (local ip \"localhost:%d\"))", f.port), 1)
	var b strings.Builder
	rule := func(verb, kind string, paths []string) {
		if len(paths) == 0 {
			return // a rule with nothing to match would match everything
		}
		fmt.Fprintf(&b, "\n(%s", verb)
		for _, x := range paths {
			fmt.Fprintf(&b, " (%s %s)", kind, sbplQuote(x))
		}
		b.WriteString(")")
	}
	rule("allow file-read*", "subpath", uniquePaths([]string{f.beside}))
	rule("allow file-read-metadata", "literal", ancestors(uniquePaths([]string{f.folder, f.run, f.beside, toolHome(f.program)})))
	rule("deny file-write*", "subpath", f.keep)
	rule("deny file-read* file-write*", "subpath", f.shut)
	fmt.Fprintf(&b, "\n(deny file-read* file-write* (regex %s))", sbplQuote("^"+regexp.QuoteMeta(f.folder)+`/.+/\.[^/]`)) // and what's hidden further down
	// A link left where the chat's folder was would lead whatever is done there next to where the link leads.
	rule("deny file-write-unlink", "literal", uniquePaths([]string{f.folder, f.run}))
	// Nobody does anything for it: it may ask the system who the person is, say, and no program for a window, the screen, the
	// clipboard or a key. (The graphics chip can't be closed to it this way: Blender 5.2 crashes as it starts then, which puts a
	// window on the person's screen. That it renders on the processor is programs_own.py's to see to.)
	b.WriteString("\n(deny mach-lookup)\n(allow mach-lookup")
	for _, s := range macServices {
		fmt.Fprintf(&b, " (global-name %s)", sbplQuote(s))
	}
	b.WriteString(")")
	return p + b.String()
}

// ownKeeps says what of a chat's folder its Blender leaves as it is, and what it doesn't see at all: everything that was there,
// but for the scene and what its scripts made. why: it can't be kept apart.
func ownKeeps(folder string, sc OwnScene) (keep, shut []string, why string) {
	entries, err := readDir(folder)
	if err != nil {
		return nil, nil, "the chat's folder can't be opened (" + osWords(err) + ")"
	}
	if len(entries) > ownThere {
		return nil, nil, fmt.Sprintf("this chat's folder holds over %s things, too many to keep a script away from: give the chat a folder of its own (Session → Files)", fmtNum(ownThere))
	}
	long := 0
	for _, e := range entries {
		n := e.Name()
		if long += len(n); long > ownNamesMost {
			return nil, nil, "the names of what's in this chat's folder are too long together to keep a script away from all of it: give the chat a folder of its own (Session → Files)"
		}
		at := filepath.Join(folder, n)
		switch {
		case sc.itsOwn(n):
		case strings.HasPrefix(n, ".") || keyName(n):
			shut = append(shut, at)
		default:
			keep = append(keep, at)
		}
	}
	return keep, shut, ""
}

// itsOwn says whether a name in the chat's folder is one that its scripts may change: the scene's, or what they made, unless somebody
// else has changed that since.
func (sc OwnScene) itsOwn(name string) bool {
	return sc.owns(name) || slices.Contains(sc.Made, name) && (sc.Left[name] == "" || sc.Left[name] == leftAs(sc.Folder, name))
}

// owns says whether a name in the chat's folder is the scene's, or a file Blender writes on the way to it.
func (sc OwnScene) owns(name string) bool {
	return slices.Contains([]string{sc.Name + ".blend", sc.Name + ".blend@", sc.Name + ".blend1"}, name)
}

// sceneIn is a chat's scene in the folder it has now. One that was moved with its folder is there; in another folder it's a new one,
// under a name nothing there has and no other chat is about to take.
func (sc *OwnScene) sceneIn(folder string, taken func(name string) bool) OwnScene {
	if sc != nil && sc.Name != "" {
		if sc.Folder == folder {
			its := *sc
			its.known = true
			return its
		}
		_, gone := os.Lstat(sc.Folder)
		if st, err := os.Lstat(filepath.Join(folder, sc.Name+".blend")); errors.Is(gone, fs.ErrNotExist) && err == nil && st.Mode().IsRegular() {
			return OwnScene{Name: sc.Name, Folder: folder, Made: sc.Made, Left: sc.Left, known: true}
		}
	}
	for n := 1; ; n++ {
		name := "scene"
		if n > 1 {
			name = fmt.Sprintf("scene-%d", n)
		}
		if !taken(name) && !fileOrDir(filepath.Join(folder, name+".blend")) && !fileOrDir(filepath.Join(folder, name+".glb")) {
			return OwnScene{Name: name, Folder: folder}
		}
	}
}

// ---------- a place ----------

// view is how the page shows the way into a chat's own Blender (programRow). Which tools there are its server says: it's asked the
// first time somebody wants to see them.
func (o *ownBlenders) view(s *ProgramStore, p *outsideProgram, r *programRow) {
	if p.Of == "" {
		return
	}
	r.Of, r.Why, r.Open, r.Port, r.Usual = p.Of, o.why(), true, 0, 0
	s.mu.Lock()
	known := len(s.listed[p.ID].tools) > 0
	s.mu.Unlock()
	if r.On && r.Why == "" && !known && o.asks.CompareAndSwap(false, true) {
		go func() {
			if _, err := s.toolsOf(p, mcpStartWait); err == nil {
				o.app.changed(revPrograms)
				o.asks.Store(false)
			} // else it isn't asked again and again by a page that looks every few seconds
		}()
	}
}

// ports are those the Blenders listen on, which no command may reach.
func (o *ownBlenders) ports() (out []int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, b := range o.by {
		if p := int(b.port.Load()); p > 0 {
			out = append(out, p)
		}
	}
	return out
}

// uses notes that a reply works in its chat's Blender, until done.
func (o *ownBlenders) uses(chat string) (done func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.replies == nil {
		o.replies = map[string]int{}
	}
	o.replies[chat]++
	return sync.OnceFunc(func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.replies[chat]--; o.replies[chat] <= 0 {
			delete(o.replies, chat)
		}
		o.freeLocked()
	})
}

func (o *ownBlenders) freeLocked() {
	if o.freed != nil {
		close(o.freed)
		o.freed = nil
	}
}

// place is the chat's, with a place kept for it: with the most there may be, one that no reply uses makes way, the one that has
// been idle longest, and with none it waits. say tells the person so.
func (o *ownBlenders) place(ctx context.Context, chat string, say func(string)) (*ownBlender, error) {
	told := false
	for {
		o.mu.Lock()
		if o.stopped {
			o.mu.Unlock()
			return nil, errOwnOff
		}
		if b := o.by[chat]; b != nil {
			o.mu.Unlock()
			return b, nil
		}
		if len(o.by) < ownMost {
			if o.by == nil {
				o.by = map[string]*ownBlender{}
			}
			b := &ownBlender{chat: chat, live: &programLive{turn: make(chan struct{}, 1)}, idle: time.Now()}
			b.live.off, b.live.over = context.WithCancel(context.Background())
			o.by[chat] = b
			o.mu.Unlock()
			return b, nil
		}
		var makesWay *ownBlender
		for c, b := range o.by {
			if o.replies[c] == 0 && len(b.live.turn) == 0 && (makesWay == nil || b.idle.Before(makesWay.idle)) {
				makesWay = b
			}
		}
		if makesWay != nil {
			delete(o.by, makesWay.chat)
			o.mu.Unlock()
			makesWay.end() // its scene is saved
			continue
		}
		if o.freed == nil {
			o.freed = make(chan struct{})
		}
		free := o.freed
		o.mu.Unlock()
		if !told {
			say(fmt.Sprintf("Waiting: %d other chats build in Blenders of their own now, and there are no more at a time…", ownMost))
			told = true
		}
		select {
		case <-free:
		case <-time.After(5 * time.Second): // (one that's never told of)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// endOf ends a chat's Blender, also in the middle of a script: its switch is off, or the chat is gone.
func (o *ownBlenders) endOf(chat string) {
	o.mu.Lock()
	b := o.by[chat]
	delete(o.by, chat)
	maps.DeleteFunc(o.names, func(_, whose string) bool { return whose == chat })
	o.mu.Unlock()
	if b != nil {
		b.end()
		o.mu.Lock()
		o.freeLocked()
		o.mu.Unlock()
	}
}

// keepTo ends a chat's Blender when the chat doesn't work in one any more, or has another folder: the next call starts one there.
func (o *ownBlenders) keepTo(sess *Session) {
	o.mu.Lock()
	b := o.by[sess.ID]
	o.mu.Unlock()
	if b == nil {
		return
	}
	if !slices.Contains(sess.WorkIn, ownBlenderID) || sess.OwnScene != nil && sess.OwnScene.Folder != "" && resolved(sess.Folder) != sess.OwnScene.Folder {
		go o.endOf(sess.ID)
	}
}

// endAll ends every one of them. for good: Chimera quits.
func (o *ownBlenders) endAll(forGood bool) {
	o.mu.Lock()
	o.stopped = o.stopped || forGood
	all := o.by
	o.by = nil
	o.freeLocked()
	o.mu.Unlock()
	var wg sync.WaitGroup
	for _, b := range all {
		wg.Add(1)
		go func() { defer wg.Done(); b.end() }()
	}
	wg.Wait()
}

// ---------- one of them ----------

// end ends it, whoever has the turn: they're called off by that, and give it back. One who's held up all the same, by a network drive that
// doesn't answer say, isn't waited for all day: it ends once they're back, or with Chimera (startWatchdog), which can quit meanwhile.
func (b *ownBlender) end() {
	b.live.over()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		b.live.turn <- struct{}{}
		b.close()
		<-b.live.turn
	}()
	select {
	case <-ended:
	case <-time.After(ownEndMost):
		log.Printf("programs: a chat's Blender is still held by a call that doesn't come back")
	}
}

// runs says whether its Blender does.
func (b *ownBlender) runs() bool {
	if b.cmd == nil {
		return false
	}
	select {
	case <-b.over:
		return false
	default:
		return true
	}
}

// close ends Blender and its server.
func (b *ownBlender) close() {
	if b.sleeper != nil {
		b.sleeper.Stop()
	}
	if b.cmd != nil {
		if b.runs() {
			_ = terminateGroup(b.cmd)
			select {
			case <-b.over:
			case <-time.After(ownEndWait):
				killGroup(b.cmd)
				<-b.over
			}
		}
		b.cmd = nil
	}
	b.live.close()                       // after it: a server whose Blender is gone doesn't wait for it any more
	if p := int(b.port.Swap(0)); p > 0 { // and the port last: no server is left that would find another Blender there
		releaseHeadPort(p)
	}
}

// start starts Blender in the chat's folder, with the scene that's there, and its server.
func (b *ownBlender) start(ctx context.Context, a *App, p *outsideProgram, sc OwnScene) error {
	at := a.programs.use(p)
	if at == "" {
		return errOwnOff
	}
	if why := a.programs.own.why(); why != "" {
		return errors.New(why)
	}
	program, version := a.tools.Path("blender"), strings.TrimPrefix(a.tools.Info("blender").Version, "Blender ")
	keep, shut, why := ownKeeps(sc.Folder, sc)
	if why != "" {
		return errors.New(why)
	}
	beside, err := ownBeside(a.dataDir, blenderAddOn(version))
	if err != nil {
		return fmt.Errorf("its add-on couldn't be copied (%s)", osWords(err))
	}
	top, err := os.MkdirTemp("", "chimera-blender-*")
	if err != nil {
		return fmt.Errorf("Chimera couldn't make a folder for it (%s)", osWords(err))
	}
	top = resolved(top)
	run := filepath.Join(top, "own")
	for _, d := range []string{run, filepath.Join(run, "home"), filepath.Join(run, "tmp")} {
		if err := os.Mkdir(d, 0o700); err != nil {
			os.RemoveAll(top)
			return fmt.Errorf("Chimera couldn't make a folder for it (%s)", osWords(err))
		}
	}
	port, err := takeHeadPort(a.closedPorts(true))
	if err != nil {
		os.RemoveAll(top)
		return fmt.Errorf("there's no port for it (%s)", osWords(err))
	}
	f := ownFence{program: program, folder: sc.Folder, run: run, beside: beside, keep: keep, shut: append(shut, savedPrograms(a.dataDir)...), port: port}
	begin := "import sys\nsys.path.insert(0, " + pyString(beside) + ")\nimport chimera_own\nchimera_own.begin(" + pyString(sc.Folder) + ", " + pyString(sc.Name) + ")"
	argv, err := ownArgv(f, []string{"--background", "--factory-startup", "--online-mode", "--threads", fmt.Sprint(max(2, runtime.NumCPU()*2/3)), "--python-exit-code", "3",
		"--addons", "bl_ext.user_default.mcp", "--python-expr", begin, "--command", "blender_mcp", "--port", fmt.Sprint(port)})
	if err != nil {
		releaseHeadPort(port)
		os.RemoveAll(top)
		return err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = sc.Folder
	home := filepath.Join(run, "home")
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + filepath.Join(run, "tmp"), "PATH=/usr/bin:/bin", "LANG=en_US.UTF-8", "BLENDER_USER_RESOURCES=" + beside,
		"PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1"}
	detach(cmd) // the leader of a session of its own: a script can't take it out of its group, and what's done to the group reaches it
	said := &tailBuffer{max: 6000}
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = said, said, 2*time.Second
	if err := cmd.Start(); err != nil {
		releaseHeadPort(port)
		os.RemoveAll(top)
		return fmt.Errorf("it couldn't be started (%s)", osWords(err))
	}
	b.folder, b.name, b.top, b.run, b.cmd, b.said, b.over = sc.Folder, sc.Name, top, run, cmd, said, make(chan struct{})
	b.scene, b.saved, b.unsaved, b.kept = sc, false, false, map[string]bool{}
	for _, at := range slices.Concat(keep, shut) {
		b.kept[filepath.Base(at)] = true
	}
	b.port.Store(int64(port))
	b.big.Store(false)
	b.full.Store(false)
	mem, watch, over := watchMemory(cmd), startWatchdog(cmd, top), b.over
	go b.watchDrive(cmd, over, sc.Folder, run)
	go func() {
		err := cmd.Wait()
		b.big.Store(mem.stop())
		killGroup(cmd)
		watch.stop()
		_ = os.RemoveAll(top)
		log.Printf("programs: a chat's Blender (pid %d) ended: %v", cmd.Process.Pid, err)
		close(over)
	}()

	// Its server beside it, meanwhile: it asks for Blender only once it's called.
	b.live.env = append(programEnv(), fmt.Sprintf("%s=%d", ownPortIn, port))
	ready := make(chan error, 1)
	go func() { ready <- b.live.ready(ctx, append([]string{at}, p.Args...), nil) }()
	err = b.listens(ctx)
	if serr := <-ready; err == nil {
		err = serr
	}
	if err != nil {
		b.close()
		return err
	}
	_, b.began, _ = strings.Cut(said.String(), ownReadySays)
	b.began, _, _ = strings.Cut(b.began, "\n")
	b.saved = sc.known || b.began == "opened"
	log.Printf("programs: a chat's own Blender (pid %d) listens on %d, its scene %s", cmd.Process.Pid, port, b.began)
	return nil
}

// ownPortIn is the variable Blender's server reads the port from.
const ownPortIn = "BLENDER_MCP_PORT"

// ownReadySays is how programs_own.py says that it's ready, before how its scene began.
const ownReadySays = "chimera: the chat's Blender is ready: "

// ownArgv is the command line that starts a program in the fence.
func ownArgv(f ownFence, args []string) ([]string, error) {
	sb, err := exec.LookPath("sandbox-exec")
	if err != nil {
		return nil, errors.New("this Mac has no sandbox-exec to hold it with")
	}
	profile := filepath.Join(filepath.Dir(f.run), "fence.sb") // many names in a folder are too long for a command line
	if err := os.WriteFile(profile, []byte(f.profile()), 0o600); err != nil {
		return nil, fmt.Errorf("its fence couldn't be written (%s)", osWords(err))
	}
	return append([]string{sb, "-f", profile, f.program}, args...), nil
}

// listens waits until Blender does.
func (b *ownBlender) listens(ctx context.Context) error {
	ctx, cancel := b.live.while(ctx)
	defer cancel()
	late := time.NewTimer(ownStartMost)
	defer late.Stop()
	for {
		if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", b.port.Load()), 200*time.Millisecond); err == nil {
			c.Close()
			if b.runs() && strings.Contains(b.said.String(), ownReadySays) {
				return nil
			}
		}
		select {
		case <-b.over:
			said := lastLines(b.said.String(), 3)
			log.Printf("programs: a chat's Blender didn't start: %s", b.said.String())
			if said != "" {
				said = ": " + shortLine(said, 300)
			}
			return errors.New("it ended as it started" + said)
		case <-late.C:
			return fmt.Errorf("it wasn't ready after %s", fmtSecs(ownStartMost.Seconds()))
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Millisecond):
		}
	}
}

// call has the server call one of its tools for this Blender. An error that isn't the server's own ends it: what it's at can't be
// called off, and the next call starts it again with the scene as it was saved last.
func (b *ownBlender) call(ctx context.Context, tool string, args orchArgs, most time.Duration) (said mcpSaid, err error) {
	cctx, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	cctx, done := b.live.while(cctx)
	defer done()
	start := time.Now()
	said, err = b.live.server.call(cctx, tool, args)
	log.Printf("programs: %s/%s: %.1fs, failed %v, error %v", ownBlenderID, tool, time.Since(start).Seconds(), said.Failed, err != nil)
	// Its server has ended, by too much that a script gave back, or for the memory with it; or Blender doesn't answer any more: it has
	// ended, is about to, or something else runs in its place.
	gone := errors.Is(err, errMCPEnded) || said.Failed && ownCutOff.MatchString(said.Words)
	if gone {
		select {
		case <-b.over: // and why is known now
		case <-time.After(ownEndWait):
		}
	}
	var its *mcpError
	switch {
	case !b.runs() && b.big.Load():
		err = errTooBig
	case !b.runs() && b.full.Load():
		err = errOwnDrive
	case b.live.off.Err() != nil:
		err = errOwnOff
	case ctx.Err() != nil:
		err = ctx.Err()
	case gone || !b.runs():
		err = errOwnGone
	case cctx.Err() != nil:
		err = errOwnSlow{most}
	case err == nil || errors.As(err, &its):
		return said, err
	}
	b.close()
	return said, err
}

// ownCutOff is how Blender's server says that Blender didn't answer.
var ownCutOff = regexp.MustCompile(`^Error executing tool \w+: (?:Empty response from Blender|Cannot connect to Blender|Socket error communicating|Invalid response from Blender|Blender connection timed out)`)

// watchDrive ends a Blender that fills the drive its chat's folder or its own temporary files are on, also when what a script left
// running does it between two calls. Others use the drive too, so what counts is what this one wrote (programWrote). With next to
// nothing left there it ends whoever took it: a script can take room without writing.
func (b *ownBlender) watchDrive(cmd *exec.Cmd, over <-chan struct{}, places ...string) {
	had, wrote := make([]int64, len(places)), make([]int64, len(places))
	for i, p := range places {
		had[i] = diskFreeBytes(p)
	}
	t := time.NewTicker(ownLooks)
	defer t.Stop()
	for {
		select {
		case <-over:
			return
		case <-t.C:
		}
		now := programWrote(cmd.Process.Pid)
		for i, p := range places {
			free := diskFreeBytes(p)
			if free == 0 && !fileOrDir(p) {
				continue // the drive was taken out: the next call says so
			}
			fills, theirs := fillsDrive(had[i], free, now-wrote[i])
			if fills {
				b.full.Store(true)
				killGroup(cmd)
				return
			}
			if theirs {
				had[i], wrote[i] = free, now
			}
		}
	}
}

// fillsDrive says whether a Blender has to end for what has gone from a drive: so much was free there, so much is now, and so much it
// wrote itself meanwhile. theirs: much has gone, and to somebody else.
func fillsDrive(had, free, wrote int64) (fills, theirs bool) {
	gone := had - free
	switch {
	case free < ownDriveFree && gone > ownDriveFree/4:
		return true, false
	case gone > ownDriveMost:
		return wrote > gone/2, wrote <= gone/2
	}
	return false, false
}

// lets gives up a chat's place when nothing runs there after all. For who has the turn, which goes with it.
func (o *ownBlenders) lets(b *ownBlender) {
	o.mu.Lock()
	if o.by[b.chat] == b {
		delete(o.by, b.chat)
		o.freeLocked()
	}
	o.mu.Unlock()
	b.live.over() // whoever waits for the turn looks for another
	<-b.live.turn
}

// sleeps has it end once nothing was done in it for a while, and no reply is about to: a model can take its time between two calls.
func (o *ownBlenders) sleeps(b *ownBlender) {
	o.mu.Lock()
	defer o.mu.Unlock()
	b.idle = time.Now()
	b.sleeper = time.AfterFunc(ownIdleMost, func() {
		o.mu.Lock()
		switch {
		case o.by[b.chat] != b || len(b.live.turn) > 0 || time.Since(b.idle) < ownIdleMost: // it's gone, or was used since
			o.mu.Unlock()
			return
		case o.replies[b.chat] > 0:
			b.sleeper.Reset(ownIdleMost)
			o.mu.Unlock()
			return
		}
		delete(o.by, b.chat)
		o.freeLocked()
		o.mu.Unlock()
		b.end()
	})
}
