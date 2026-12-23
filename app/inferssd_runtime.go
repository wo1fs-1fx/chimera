package main

// inferssd_runtime.go: InferSSD as a part of Chimera (ssd_program.go says what the rest asks of it, and
// inferssd_engine.go how it's started and stopped as an engine).
//
// On a Mac the program comes inside the app, packed into one file (packaging/inferssd.sh makes that; which
// version it is and what's in it is pinned in inferssd_runtime.txt). It's unpacked the first time a big
// model needs it, the way Chimera's own Ollama is (ollama_runtime.go): into a folder beside its place first,
// every file held to the list, then it gets its name, and a file called .ok last of all. A folder without a
// right .ok is never used. On Linux an InferSSD that's installed is used. On Windows nothing comes with
// Chimera: the makers' package is downloaded once, when the first big model is asked for.
//
// Everything it writes stays in <data>/inferssd:
//
//	<version>/   the program
//	home/        what it measured of this computer, and the chats it has read: the same for all models
//	run/<id>/    a place for each model: the lock that has it run once at a time, and a folder for each of
//	             its last starts. Two models have two places, so they can run side by side.

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed inferssd_runtime.txt
var ssdRuntimeList string

// ssdPins is inferssd_runtime.txt, read.
type ssdPins struct {
	Version  string
	Releases map[string]pinnedFile // the makers' own files on GitHub, by system ("windows-amd64-cuda")
	MacOS    int                   // the oldest macOS it runs on
	Files    int                   // how many files the Mac's packed file holds, besides their list (FILES)
	Bytes    int64                 // and what they come to, unpacked
	List     string                // that list's SHA-256
}

var ssdVersionRe = regexp.MustCompile(`^\d+\.\d+$`)

// readSSDPins reads the list. A line it can't make sense of is an error, not skipped.
func readSSDPins(text string) (ssdPins, error) {
	p := ssdPins{Releases: map[string]pinnedFile{}}
	for i, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		bad := fmt.Errorf("inferssd_runtime.txt, line %d: %q", i+1, line)
		num := func(s string) int64 {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return -1
			}
			return n
		}
		switch {
		case f[0] == "version" && len(f) == 2 && ssdVersionRe.MatchString(f[1]):
			p.Version = f[1]
		case f[0] == "release" && len(f) == 5 && insideOnly(f[2]) && !strings.Contains(f[2], "/") && num(f[3]) > 0 && pinSumRe.MatchString(f[4]):
			p.Releases[f[1]] = pinnedFile{Path: f[2], Size: num(f[3]), SHA256: f[4], Mode: 0o644}
		case f[0] == "macos" && len(f) == 2:
			major, _, _ := strings.Cut(f[1], ".")
			if num(major) <= 0 {
				return p, bad
			}
			p.MacOS = int(num(major))
		case f[0] == "files" && len(f) == 4 && num(f[1]) > 0 && num(f[2]) > 0 && pinSumRe.MatchString(f[3]):
			p.Files, p.Bytes, p.List = int(num(f[1])), num(f[2]), f[3]
		default:
			return p, bad
		}
	}
	if p.Version == "" || p.MacOS == 0 || p.List == "" {
		return p, errors.New("inferssd_runtime.txt lacks its version, macos or files line")
	}
	return p, nil
}

// readSSDFiles reads FILES, the packed file's own list, which has to be the one that's pinned.
func readSSDFiles(text []byte, pins ssdPins) ([]pinnedFile, error) {
	if sum := sha256.Sum256(text); hex.EncodeToString(sum[:]) != pins.List {
		return nil, errors.New("its list of files isn't the one it should have")
	}
	out := []pinnedFile{{Path: ssdListName, Size: int64(len(text)), SHA256: pins.List, Mode: 0o644}}
	var bytes int64
	for _, line := range strings.Split(strings.TrimSpace(string(text)), "\n") {
		f := strings.SplitN(line, " ", 4)
		if len(f) != 4 {
			return nil, fmt.Errorf("its list of files has a line that isn't one: %q", line)
		}
		size, err := strconv.ParseInt(f[1], 10, 64)
		mode, merr := strconv.ParseUint(f[2], 8, 32)
		if err != nil || size < 0 || merr != nil || mode&^0o777 != 0 || !pinSumRe.MatchString(f[0]) || !insideOnly(f[3]) {
			return nil, fmt.Errorf("its list of files has a line that isn't one: %q", line)
		}
		bytes += size
		out = append(out, pinnedFile{Path: f[3], Size: size, SHA256: f[0], Mode: os.FileMode(mode)})
	}
	if len(out)-1 != pins.Files || bytes != pins.Bytes {
		return nil, errors.New("its list of files has another number of files, or another size")
	}
	return out, nil
}

const (
	ssdListName   = "FILES"
	ssdStarter    = "inferssd-chimera" // in the pack's bin/: packaging/inferssd
	ssdServerName = "inferssd-server"
)

// InferSSD is the program, as this Chimera has it.
type InferSSD struct {
	app    *App
	root   string // <data>/inferssd
	system string // "darwin-arm64"; tests try another system's way
	pins   ssdPins
	exe    string // this program: the packed file is found from it

	turn chan struct{} // held while it's put in its place: one at a time

	mu       sync.Mutex
	whole    bool                    // its files were read through since Chimera started, and since a start that failed
	ids      map[string]string       // the engine that runs each model's first file (Spec), for Forget
	ports    map[string]int          // where each engine's server listens (before)
	clearing map[string]ssdClearing  // what's left of a model's last run is being seen to (clear)
	measure  func()                  // calls off the measuring under way, and waits for it (nil: there's none)
	facts    map[string]ssdFactsSeen // of the model files looked at, by path
	speeds   map[string]ssdSpeed     // how fast each drive is (DriveSpeed)
	asking   map[string]bool         // and the drives it's being asked of
	ramGB    float64                 // this computer's memory, once read (ram)
}

var _ ssdProgram = (*InferSSD)(nil)

// NewInferSSD knows where everything is; nothing is unpacked, read or started by it.
func NewInferSSD(app *App, dataDir string) *InferSSD {
	p := &InferSSD{app: app, root: filepath.Join(dataDir, "inferssd"), system: runtime.GOOS + "-" + runtime.GOARCH,
		turn: make(chan struct{}, 1), ids: map[string]string{}, ports: map[string]int{}, clearing: map[string]ssdClearing{},
		facts: map[string]ssdFactsSeen{}, speeds: map[string]ssdSpeed{}, asking: map[string]bool{}}
	p.exe, _ = os.Executable()
	var err error
	if p.pins, err = readSSDPins(ssdRuntimeList); err != nil {
		log.Printf("inferssd: %v", err) // a test reads the list: it can't get this far
	}
	return p
}

func (p *InferSSD) on(system string) bool { return strings.HasPrefix(p.system, system) }

// ---------- whether, and where ----------

// WhyNot says why this computer can't run big models ("" when it can). It's asked all the time, so it only
// looks whether the program is there or came along, not whether it's whole.
func (p *InferSSD) WhyNot() string {
	switch {
	case p.on("darwin"):
		switch {
		case !strings.HasSuffix(p.system, "-arm64"):
			return "Needs a Mac with Apple silicon"
		case !macOSAtLeast(p.pins.MacOS):
			return fmt.Sprintf("Needs macOS %d or newer", p.pins.MacOS)
		case p.pack() == "" && !p.marked():
			return ssdNotHere
		}
	case p.on("linux"):
		if p.installed() == "" {
			return "On Linux, install InferSSD first (github.com/wici-ai/inferssd)"
		}
	case p.system == "windows-amd64":
	default:
		return "Needs a Mac with Apple silicon, or a PC"
	}
	return ""
}

// packName is the packed file's name for a Mac: it carries its version, so that an update can tell whether
// another computer has it already.
func (p ssdPins) packName() string { return "inferssd-" + p.Version + "-darwin-arm64.tar.xz" }

// pack is the packed file that came with this program, or "": in the Mac app's Resources, or beside the
// program (one built and run by hand).
func (p *InferSSD) pack() string {
	dir := filepath.Dir(realDir(p.exe))
	for _, f := range []string{filepath.Join(dir, "..", "Resources", p.pins.packName()), filepath.Join(dir, p.pins.packName())} {
		if st, err := os.Stat(f); err == nil && st.Mode().IsRegular() {
			return filepath.Clean(f)
		}
	}
	return ""
}

// installed is the InferSSD installed on a Linux computer: on the PATH, or where its own installer puts it.
func (p *InferSSD) installed() string {
	if f, err := exec.LookPath("inferssd"); err == nil {
		if abs, err := filepath.Abs(f); err == nil {
			return abs
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if st, err := os.Stat(filepath.Join(home, ".local", "bin", "inferssd")); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
			return filepath.Join(home, ".local", "bin", "inferssd")
		}
	}
	return ""
}

// dir is where the program of the pinned version is, or will be.
func (p *InferSSD) dir() string { return filepath.Join(p.root, p.pins.Version) }

// program is what's started. Its name starts with "inferssd" on every system, which is how Chimera knows
// an engine that reads its model from a drive (isInferSSD).
func (p *InferSSD) program() string {
	switch {
	case p.on("linux"):
		return p.installed()
	case p.on("windows"):
		return filepath.Join(p.dir(), "bin", "inferssd.exe")
	}
	return filepath.Join(p.dir(), "bin", ssdStarter)
}

// home is what all its models share, runHome a model's own place.
func (p *InferSSD) home() string             { return filepath.Join(p.root, "home") }
func (p *InferSSD) runHome(id string) string { return filepath.Join(p.root, "run", id) }

// env is what InferSSD is told besides Chimera's plain environment (engineEnv): to keep what it writes in
// Chimera's own folder. id names the model it runs ("" when it runs none).
func (p *InferSSD) env(id string) []string {
	home, run := p.home(), p.home()
	if id != "" {
		run = p.runHome(id)
	}
	env := []string{"INFERSSD_HOME=" + run}
	switch {
	case p.on("darwin"): // its programs, and the system's it asks about this Mac
		env = append(env, "HOME="+home, "PATH=/usr/bin:/bin:/usr/sbin:/sbin")
	case p.on("windows"):
		env = append(env, "LOCALAPPDATA="+home)
	default: // its programs are the person's own, found from their home folder
		env = append(env, "XDG_STATE_HOME="+filepath.Join(home, "state"), "XDG_CACHE_HOME="+filepath.Join(home, "cache"))
	}
	if !p.on("darwin") { // Vulkan's shortcut loses the start of long texts (seen on an AMD card); other cards don't know the word
		env = append(env, "GGML_VK_DISABLE_GRAPH_OPTIMIZE=1")
	}
	return env
}

// caches is where it keeps the chats it has read, and profile what it measured of this computer.
func (p *InferSSD) caches() string {
	switch {
	case p.on("darwin"):
		return filepath.Join(p.home(), "Library", "Caches", "inferssd")
	case p.on("windows"):
		return filepath.Join(p.home(), "inferssd")
	}
	return filepath.Join(p.home(), "cache", "inferssd")
}

func (p *InferSSD) profile() string {
	switch {
	case p.on("darwin"):
		return filepath.Join(p.home(), "Library", "Application Support", "inferssd", "machine.json")
	case p.on("windows"):
		return filepath.Join(p.home(), "inferssd", "machine.json")
	}
	return filepath.Join(p.home(), "state", "inferssd", "machine.json")
}

// ---------- putting it in its place ----------

// errSSDCant is what's asked of it where it can't run.
type errSSDCant struct{ why string }

func (e errSSDCant) Error() string {
	if e.why == ssdNotHere {
		return "This Chimera came without the program that runs big models (InferSSD)"
	}
	return "This computer can't run big models: " + lowerFirst(e.why)
}

const ssdNotHere = "This Chimera came without InferSSD, the program that runs them"

// Ready puts the program in its place when it isn't there yet, and checks it.
func (p *InferSSD) Ready(ctx context.Context, say func(string)) error {
	if why := p.WhyNot(); why != "" {
		return errSSDCant{why}
	}
	if p.on("linux") {
		return nil // the person's own
	}
	select {
	case p.turn <- struct{}{}:
		defer func() { <-p.turn }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if p.ready(ctx) || ctx.Err() != nil {
		return ctx.Err()
	}
	if p.app != nil {
		if p.app.engines.ssdRunning() { // it can't be put right under a model that runs from it
			return errors.New("the program that runs big models isn't whole any more. Stop the big model that's running, and try again")
		}
		defer p.app.underWay("the program for big models is being made ready")()
	}
	if say == nil {
		say = func(string) {}
	}
	say("Getting it ready: unpacking the program that runs it, once…")
	var err error
	if p.on("windows") {
		err = p.fetch(ctx, say)
	} else {
		err = p.unpack(ctx)
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		log.Printf("inferssd: %v", err)
		return fmt.Errorf("the program that runs big models couldn't be made ready: %w", err)
	}
	p.mu.Lock()
	p.whole = true
	p.mu.Unlock()
	return nil
}

// marked says whether the program was unpacked: its .ok starts as it should.
func (p *InferSSD) marked() bool {
	f, err := os.Open(filepath.Join(p.dir(), ".ok"))
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, len(p.mark())+1)
	n, _ := io.ReadFull(f, b)
	return string(b[:n]) == p.mark()+"\n"
}

// there says whether the program is unpacked: .ok is right, and every file it lists has its size.
func (p *InferSSD) there() bool {
	text, err := os.ReadFile(filepath.Join(p.dir(), ".ok"))
	if err != nil {
		return false
	}
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	if lines[0] != p.mark() || len(lines) < 2 {
		return false
	}
	for _, l := range lines[1:] {
		size, name, ok := strings.Cut(l, " ")
		n, err := strconv.ParseInt(size, 10, 64)
		if !ok || err != nil || !insideOnly(name) || !sizeIs(filepath.Join(p.dir(), filepath.FromSlash(name)), n) {
			return false
		}
	}
	return sizeIsMore(p.program())
}

// ready is there, and on a Mac each file is read and held to its hash too, the first time Chimera runs it
// and after a start that failed (a tenth of a second on the Studio). Not while a model runs from it: then
// nothing in it can be put right anyway.
func (p *InferSSD) ready(ctx context.Context) bool {
	if !p.there() {
		return false
	}
	p.mu.Lock()
	whole := p.whole
	p.mu.Unlock()
	if whole || !p.on("darwin") || p.app != nil && p.app.engines.ssdRunning() {
		return true
	}
	files, err := p.filesIn(p.dir())
	if err == nil {
		err = checkPinned(ctx, p.dir(), files, true)
	}
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("inferssd: Chimera's own isn't whole any more (%v), so it's unpacked again", err)
		}
		return false
	}
	p.mu.Lock()
	p.whole = true
	p.mu.Unlock()
	return true
}

// filesIn is the list of files that came with a folder, which has to be the pinned one.
func (p *InferSSD) filesIn(dir string) ([]pinnedFile, error) {
	name := filepath.Join(dir, ssdListName)
	if st, err := os.Lstat(name); err != nil || !st.Mode().IsRegular() || st.Size() > 4<<20 {
		return nil, errors.New("its list of files isn't there")
	}
	text, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return readSSDFiles(text, p.pins)
}

// mark is what .ok starts with: the version, and the hash of what it was unpacked from, so that a folder
// made from something else is made again.
func (p *InferSSD) mark() string {
	sum := p.pins.List
	if p.on("windows") {
		sum = p.pins.Releases[p.windowsRelease()].SHA256
	}
	return p.pins.Version + " " + sum
}

// unpack unpacks the Mac app's packed file.
func (p *InferSSD) unpack(ctx context.Context) error {
	f, err := os.Open(p.pack())
	if err != nil {
		return errors.New("the file it's packed in isn't in Chimera's app any more")
	}
	defer f.Close()
	if err := os.MkdirAll(p.root, 0o755); err != nil {
		return err
	}
	go outOfBackups(p.root)
	if free, need := freeBytesAt(p.root), p.pins.Bytes+p.pins.Bytes/10; free > 0 && free < need {
		return fmt.Errorf("it needs %s of free space, and this Mac has %s", decimalBytes(need), decimalBytes(free))
	}
	started := time.Now()
	return p.place(ctx, func(tmp string) error {
		// Read from here rather than by its path: what macOS marks the app's files with (that they were
		// downloaded) isn't passed on to the programs in it, which are checked below.
		cmd := exec.CommandContext(ctx, "/usr/bin/tar", "-xJf", "-", "-C", tmp)
		cmd.Stdin = f
		cmd.Env = engineEnv()
		cmd.WaitDelay = 5 * time.Second
		newProcessGroup(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("it couldn't be unpacked: %s", firstOf(lastLines(string(out), 2), err.Error()))
		}
		files, err := p.filesIn(tmp)
		if err == nil {
			err = checkPinned(ctx, tmp, files, false)
		}
		if err != nil {
			return fmt.Errorf("what came with Chimera isn't whole: %w", err)
		}
		for _, f := range files {
			if err := os.Chmod(filepath.Join(tmp, filepath.FromSlash(f.Path)), f.Mode); err != nil {
				return err
			}
		}
		log.Printf("inferssd: unpacked InferSSD %s in %.1f s", p.pins.Version, time.Since(started).Seconds())
		return nil
	})
}

// place has fill put the program into a folder beside its place, then gives that its name and writes .ok
// last. What an earlier try left goes first: nothing else makes folders of that name, and one Chimera at a
// time uses this data folder.
func (p *InferSSD) place(ctx context.Context, fill func(tmp string) error) error {
	if err := os.MkdirAll(p.root, 0o755); err != nil {
		return err
	}
	entries, _ := os.ReadDir(p.root)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ownTempPrefix) {
			_ = os.RemoveAll(filepath.Join(p.root, e.Name()))
		}
	}
	tmp, err := os.MkdirTemp(p.root, ownTempPrefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	in := filepath.Join(tmp, "in")
	if err := os.Mkdir(in, 0o755); err != nil {
		return err
	}
	if err := fill(in); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ok := []string{p.mark()}
	err = filepath.WalkDir(in, func(name string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(in, name)
		ok = append(ok, fmt.Sprintf("%d %s", st.Size(), filepath.ToSlash(rel)))
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := os.Lstat(p.dir()); err == nil { // one that isn't whole
		if err := stubborn(func() error { return os.Rename(p.dir(), filepath.Join(tmp, "old")) }); err != nil {
			return err
		}
	}
	if err := stubborn(func() error { return os.Rename(in, p.dir()) }); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(p.dir(), ".ok"), []byte(strings.Join(ok, "\n")+"\n"), 0o644)
}

// dropOlder removes the versions before this one, once this one has run a model: until then they're kept.
// Nothing runs from them: a Chimera that takes another's place starts after that one's engines have ended.
func (p *InferSSD) dropOlder() {
	if p.on("linux") {
		return
	}
	entries, _ := os.ReadDir(p.root)
	for _, e := range entries {
		dir := filepath.Join(p.root, e.Name())
		if e.IsDir() && ssdVersionRe.MatchString(e.Name()) && e.Name() != p.pins.Version && fileExists(filepath.Join(dir, ".ok")) {
			log.Printf("inferssd: InferSSD %s runs, so Chimera's %s goes", p.pins.Version, e.Name())
			_ = os.RemoveAll(dir)
		}
	}
}

// ram is this computer's memory in GB, which may be asked for before Chimera has looked at the computer.
func (p *InferSSD) ram() float64 {
	if p.app != nil {
		if gb := p.app.sysInfo().RAMGB; gb > 0 {
			return gb
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ramGB == 0 {
		p.ramGB = quickRAM()
	}
	return p.ramGB
}

// quickRAM reads how much memory a Mac or a Linux computer has, in GB (0: not known).
func quickRAM() float64 {
	switch runtime.GOOS {
	case "darwin":
		n, _ := strconv.ParseFloat(runOut(3*time.Second, "/usr/sbin/sysctl", "-n", "hw.memsize"), 64)
		return round1(n / (1 << 30))
	case "linux":
		b, _ := os.ReadFile("/proc/meminfo")
		if m := regexp.MustCompile(`(?m)^MemTotal:\s+(\d+) kB`).FindSubmatch(b); m != nil {
			n, _ := strconv.ParseFloat(string(m[1]), 64)
			return round1(n / (1 << 20))
		}
	}
	return 0
}

// outOfBackups keeps a folder out of Time Machine: all that's in InferSSD's is made again when it's needed,
// and what it keeps of the chats it has read changes with every chat. It can take ten seconds and more while
// Spotlight is busy, as after a restart, so nothing waits for it. A variable, for tests.
var outOfBackups = func(dir string) {
	if runtime.GOOS == "darwin" {
		runOut(time.Minute, "/usr/bin/tmutil", "addexclusion", dir)
	}
}
