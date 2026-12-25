package main

// inferssd_engine.go: a big model as an engine (engines.go) that runs on Chimera's own InferSSD
// (inferssd_runtime.go): the command its server is started with, what's seen to before that and after it
// has ended, and InferSSD's words in plain ones. engines.go asks for each of these in a line of its own,
// only for an engine whose spec has an SSD. The person's own engines (engines.json) have none, whether
// they run on an InferSSD of their own or not, and nothing here touches them.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ssdEngine marks an engine that runs on Chimera's own InferSSD (EngineSpec.SSD).
type ssdEngine struct {
	p    *InferSSD
	id   string
	chat int64 // bytes of memory a token of a chat takes (0: nobody knows)
}

const (
	ssdRoom     int64 = 1e9   // what the drive with Chimera's data needs free for a start: its logs, and the chats it has read
	ssdCacheMiB       = 4096  // the most it keeps there of the chats it has read, for each model, unless one needs more (saved)
	ssdPass           = 32768 // how much of a long text it reads at a time, in tokens: the reply after it has more of the memory then
	ssdRuns           = 20    // how many of a model's last starts keep their logs
)

// command is how its server is started for a model with a window. It gets half of the computer's memory: with
// no limit it takes nearly all of it. cache is how much it may keep on the drive of the chats it has read, in MiB.
func (p *InferSSD) command(window, cache int) []string {
	half := strconv.Itoa(max(int(p.ram()*1024/2), 4096)) // MiB
	cmd := []string{firstOf(p.program(), "inferssd"), "serve", "-m", "{model}", "--port", "{port}", "--context", "{context}"}
	if p.on("linux") { // there it's told what to leave free instead
		cmd = append(cmd, "--set", "host.headroom_mib="+half)
	} else {
		cmd = append(cmd, "--set", "host.budget_mib="+half)
	}
	if p.on("darwin") && window > ssdPass { // a smaller window is read in one go anyway
		cmd = append(cmd, "--prompt-pass", strconv.Itoa(ssdPass)) // Chimera's starter has that (packaging/inferssd)
	}
	return append(cmd, "--prompt-cache-mib", strconv.Itoa(cache))
}

// Spec is the engine Chimera runs for a model.
func (p *InferSSD) Spec(m ssdModel) EngineSpec {
	p.mu.Lock()
	p.ids[m.First] = m.ID
	p.mu.Unlock()
	spec := EngineSpec{ID: m.ID, Name: m.Name, Command: p.command(m.Context, ssdCacheMiB), Dir: p.home(), ModelPaths: []string{m.First}, Port: m.Port,
		Context: m.Context, MaxContext: max(m.MaxContext, m.Context), // the Context slider goes no further, whatever the model was made for
		MaxTokens: m.MaxTokens, Thinking: m.Thinking, DefaultThinking: m.DefaultThinking, ThinkingOff: m.ThinkingOff,
		IdleMinutes: 20, StartSeconds: 1800, FreeOllama: true, Vision: m.Vision,
		Env: p.env(m.ID), SSD: &ssdEngine{p: p, id: m.ID, chat: m.ChatToken}}
	return spec
}

// saved is how many MiB of the chats it has read InferSSD may keep on the drive for a model. One that's bigger than all of
// that isn't kept, so there's room for a chat that fills its longest window: when its server had been stopped, a chat of
// 255,000 tokens in Qwen3.8 Flash Next was there again in 6 seconds, where reading it takes 7 minutes (Dec 25 2026).
func (s *ssdEngine) saved(window int) int {
	return max(ssdCacheMiB, int(int64(window)*s.chat*5/4>>20))
}

// ---------- before its server starts ----------

// before sees to what a start needs, in the start's own time (launch): the program in its place, room on
// the drive, nothing left of the model's last run, nothing else measuring the computer, and a port. It may
// change spec, which is this start's alone.
func (s *ssdEngine) before(ctx context.Context, spec *EngineSpec, say func(string)) error {
	p := s.p
	if say == nil {
		say = func(string) {}
	}
	model, _ := spec.modelPath()
	if model == "" {
		return nil // launch says what's missing
	}
	p.callOff() // measuring ahead of time (Measure): a start beside it would go without what it measures
	if err := p.Ready(ctx, say); err != nil {
		if ctx.Err() != nil || errors.As(err, new(errSSDCant)) {
			return err
		}
		return fmt.Errorf("%s can't start: %w", spec.Name, err)
	}
	_ = os.MkdirAll(p.root, 0o755) // on Linux nothing was unpacked into it
	free := freeBytesAt(p.root)
	if free > 0 && free < ssdRoom {
		return fmt.Errorf("%s can't start: %s", spec.Name, fullDriveWords(free))
	}
	p.stopClearing(s.id) // before its folder is made: that may be going just now (Forget)
	for _, dir := range []string{p.home(), p.runHome(s.id)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("%s can't start: %w", spec.Name, err)
		}
	}
	if err := p.ended(ctx, s.id, say); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s can't start: %w", spec.Name, err)
	}
	// Another model's first start may be measuring the computer: one that starts meanwhile would go
	// without what that finds, and choose worse settings.
	for begun := time.Now(); lockedBy(p.profile() + ".lock"); {
		say(fmt.Sprintf("Waiting until this computer has been measured for another model… (%d s)", int(time.Since(begun).Seconds())))
		if err := pause(ctx, time.Second); err != nil {
			return err
		}
	}
	p.tidyRuns(s.id)
	dropDriveTests(filepath.Dir(model))
	cache := s.saved(spec.topWindow()) // the longest it may have, whatever this start is for: it lets go of what's over that
	if free > 0 {                      // half of what's left after 4 GB, if that's less
		cache = max(256, min(cache, int((free-4e9)/2>>20)))
	}
	for begun := time.Now(); p.ram() == 0 && time.Since(begun) < 15*time.Second; { // Windows is asked for it as Chimera starts
		if err := pause(ctx, 250*time.Millisecond); err != nil {
			return err
		}
	}
	spec.Command = p.command(spec.context(), cache)
	spec.Port = p.takePort(s.id, spec.Port)
	return nil
}

// port is where its server listens: the port the last start took, which is another than its spec's when
// something else had that one.
func (s *ssdEngine) port(spec int) int {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	if n := s.p.ports[s.id]; n > 0 {
		return n
	}
	return spec
}

// takePort gives a start its port: want, or another when something listens there or another big model has
// taken it. A server that's there already is never taken for the model's own, as one on the port of an engine
// in engines.json is.
func (p *InferSSD) takePort(id string, want int) int {
	listens := func(port int) int {
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			return 0
		}
		defer ln.Close()
		return ln.Addr().(*net.TCPAddr).Port
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	port := want
	for try := 0; try < 20; try++ {
		taken := port <= 0 || portBusy(port) || listens(port) == 0
		for other, n := range p.ports {
			taken = taken || other != id && n == port
		}
		if !taken {
			break
		}
		port = listens(0)
	}
	p.ports[id] = port
	return port
}

func fullDriveWords(free int64) string {
	return fmt.Sprintf("the drive Chimera keeps its data on is nearly full (%s left). It needs 1 GB there while it runs: make some room and try again", decimalBytes(free))
}

// pause waits a while, or until ctx ends.
func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// lockedBy says whether another program holds a lock file.
func lockedBy(lock string) bool {
	if !fileExists(lock) {
		return false
	}
	free, ok := lockTry(lock)
	if ok {
		free()
	}
	return !ok
}

// ---------- what's left of a run ----------

// How long is waited for what's left of a run: ssdEndWait in all (a server whose Chimera was killed goes on
// for about ten seconds, finishing up), ssdGuardWait when only its guardian is there. Variables, for tests.
var (
	ssdEndWait   = 35 * time.Second
	ssdGuardWait = 3 * time.Second
)

// ended waits until nothing is left of a model's last run, which holds that run's lock until then. When the
// drive was full, its guardian stays for good: it waits for a note that couldn't be written. That one, and
// what else is still there after all that time, is ended here, but only what's surely Chimera's: a program
// in its own folder, started for this model.
func (p *InferSSD) ended(ctx context.Context, id string, say func(string)) error {
	lock := filepath.Join(p.runHome(id), "state", "runtime.lock")
	var guarding time.Time
	for begun := time.Now(); lockedBy(lock); {
		if say != nil && time.Since(begun) > time.Second {
			say("Waiting for what's left of its last run to end…")
		}
		left, guards := p.leftOf(id)
		if len(left) == 0 || guards < len(left) {
			guarding = time.Time{}
		} else if guarding.IsZero() {
			guarding = time.Now()
		}
		waited := time.Since(begun)
		late := waited > ssdEndWait
		if late && (len(left) == 0 || waited > ssdEndWait+10*time.Second) {
			return errors.New("its last run hasn't ended yet. Try again in a moment")
		}
		if late || !guarding.IsZero() && time.Since(guarding) > ssdGuardWait {
			log.Printf("inferssd: ending what's left of %s's last run (%d programs)", id, len(left))
			for _, pid := range left {
				if pr, err := os.FindProcess(pid); err == nil {
					_ = pr.Kill()
				}
			}
		}
		if err := pause(ctx, 250*time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

// leftOf is the programs of a model's last run that are still there, and how many of them are its guardian:
// programs in Chimera's own InferSSD folder whose arguments name one of that model's runs.
func (p *InferSSD) leftOf(id string) (pids []int, guards int) {
	if p.on("linux") {
		return nil, 0 // the programs are the person's own there
	}
	roots, runs := []string{p.root, realDir(p.root)}, filepath.Join("run", id, "state", "runs")+string(filepath.Separator)
	for _, l := range strings.Split(programLines(), "\n") {
		num, line, _ := strings.Cut(strings.TrimSpace(l), " ")
		pid, err := strconv.Atoi(num)
		line = strings.TrimSpace(line)
		if err != nil || pid <= 1 || pid == os.Getpid() {
			continue
		}
		for _, root := range roots {
			root += string(filepath.Separator)
			if rest, ok := strings.CutPrefix(line, root); ok && strings.Contains(rest, " "+root+runs) {
				pids = append(pids, pid)
				if strings.Contains(rest, " --guardian ") {
					guards++
				}
				break
			}
		}
	}
	return pids, guards
}

// programLines is every running program's number and command line, a line each (none on Windows, where a job
// ends all of a model's programs with its first one).
func programLines() string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-axww", "-o", "pid=,command=")
	cmd.Env = psEnv()
	hideWindow(cmd)
	out, _ := cmd.Output()
	return string(out)
}

// ssdClearing is what's left of a model's run being seen to while nothing starts it.
type ssdClearing struct {
	stop func()
	done chan struct{}
}

// clear sees to what's left of a model's last run by itself (ended), and does what comes then; its next start
// calls all that off first (stopClearing) and sees to it in its own time, so that what it starts is never taken
// for something left.
func (p *InferSSD) clear(id string, then func()) chan struct{} {
	p.stopClearing(id)
	ctx, stop := context.WithCancel(context.Background())
	c := ssdClearing{stop, make(chan struct{})}
	p.mu.Lock()
	p.clearing[id] = c
	p.mu.Unlock()
	go func() {
		defer close(c.done)
		defer stop()
		if p.ended(ctx, id, nil) == nil && ctx.Err() == nil && then != nil {
			then()
		}
	}()
	return c.done
}

func (p *InferSSD) stopClearing(id string) {
	p.mu.Lock()
	c, ok := p.clearing[id]
	delete(p.clearing, id)
	p.mu.Unlock()
	if ok {
		c.stop()
		<-c.done
	}
}

// ssdStart is App.Start's, for the one Chimera that has this data folder: what one that was killed left of its
// models' runs is seen to.
func (a *App) ssdStart() {
	p, ok := a.ssd.(*InferSSD)
	if !ok {
		return
	}
	entries, _ := os.ReadDir(filepath.Join(p.root, "run"))
	for _, e := range entries {
		if e.IsDir() && validEngineID(e.Name()) && lockedBy(filepath.Join(p.runHome(e.Name()), "state", "runtime.lock")) {
			p.clear(e.Name(), nil)
		}
	}
}

// over is told that its server has ended. Nearly always nothing is left of it. What is (the drive was full,
// or it had to be killed) gets a few seconds; then, when Chimera is quitting, it's ended, and else seen to
// in the background.
func (s *ssdEngine) over() {
	p := s.p
	if !lockedBy(filepath.Join(p.runHome(s.id), "state", "runtime.lock")) {
		return
	}
	select {
	case <-p.clear(s.id, nil):
		return
	case <-time.After(ssdGuardWait + time.Second):
	}
	if p.app == nil {
		return
	}
	select {
	case <-p.app.quit:
		p.stopClearing(s.id)
		left, _ := p.leftOf(s.id)
		for _, pid := range left {
			if pr, err := os.FindProcess(pid); err == nil {
				_ = pr.Kill()
			}
		}
	default:
	}
}

var (
	ssdRunRe    = regexp.MustCompile(`^[0-9a-f]{32}$`)
	ssdPolicyRe = regexp.MustCompile(`^policy-[0-9a-f-]{32,36}\.json$`)
	ssdTestRe   = regexp.MustCompile(`^\.inferssd-drive-test-(\d+)-`)
)

// tidyRuns keeps the logs of a model's last starts and removes the older ones (about 2 MB each).
func (p *InferSSD) tidyRuns(id string) {
	state := filepath.Join(p.runHome(id), "state")
	for _, of := range []struct {
		dir  string
		name *regexp.Regexp
	}{{filepath.Join(state, "runs"), ssdRunRe}, {state, ssdPolicyRe}} {
		entries, _ := os.ReadDir(of.dir)
		var found []os.FileInfo
		for _, e := range entries {
			if of.name.MatchString(e.Name()) {
				if st, err := e.Info(); err == nil {
					found = append(found, st)
				}
			}
		}
		sort.Slice(found, func(i, j int) bool { return found[i].ModTime().After(found[j].ModTime()) })
		for i, st := range found {
			if i >= ssdRuns {
				_ = os.RemoveAll(filepath.Join(of.dir, st.Name()))
			}
		}
	}
}

// dropDriveTests removes the files InferSSD tried a drive's speed with (4 GB) from a model's folder, when
// the program that wrote them was killed before it could: their names say which that was.
func dropDriveTests(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		m := ssdTestRe.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		if pid, err := strconv.Atoi(m[1]); err == nil && !pidAlive(pid) {
			log.Printf("inferssd: removing %s, which a drive test left", e.Name())
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// Forget removes what it keeps of a model that's gone: the chats it had read, and its runs' logs.
func (p *InferSSD) Forget(first string) {
	stem := ssdStem(first)
	p.mu.Lock()
	id := p.ids[first]
	delete(p.ports, id)
	delete(p.facts, first)
	shared := false // another model whose first file has the same name keeps its chats in the same place
	for at, by := range p.ids {
		switch {
		case at == first || id != "" && by == id: // where it was before it was moved, too
			delete(p.ids, at)
			delete(p.facts, at)
		case ssdStem(at) == stem:
			shared = true
		}
	}
	p.mu.Unlock()
	if stem != "" && !shared {
		for _, what := range []string{"prompts", "prefix-cache"} {
			_ = os.RemoveAll(filepath.Join(p.caches(), what, stem))
		}
	}
	if validEngineID(id) {
		p.clear(id, func() { _ = os.RemoveAll(p.runHome(id)) }) // its server may be ending still
	}
}

var ssdPartRe = regexp.MustCompile(`-\d{5}-of-\d{5}$`)

// ssdStem is what InferSSD names a model's folders by: its first file's name, without the part's number.
func ssdStem(first string) string {
	name := filepath.Base(first)
	if ext := filepath.Ext(name); strings.EqualFold(ext, ".gguf") {
		name = strings.TrimSuffix(name, ext)
	}
	name = ssdPartRe.ReplaceAllString(name, "")
	if name == "." || name == ".." || name == string(filepath.Separator) {
		return ""
	}
	return name
}

// ---------- while it starts, and when it ends ----------

// ssdStages are the lines InferSSD writes when a start takes longer than loading the model, and what it's
// doing then in plain words.
var ssdStages = []struct{ line, says string }{
	{"measuring this machine before its first launch", "Getting it ready: measuring this computer, once (a few minutes)…"},
	{"measuring this machine again", "Getting it ready: measuring this computer again (a few minutes)…"},
	{"measuring what changed on this machine", "Getting it ready: measuring what's new on this computer (up to a minute or two)…"},
	{"measuring this machine's CPU on the model's weight formats", "Getting it ready: measuring this computer for this kind of model, once…"},
	{"measuring the model's decode steps with its draft head", "Getting it ready: trying how fast it writes here, once (a minute or two)…"},
}

// doing is what its server's start is busy with, from its log, when that isn't loading the model ("").
func (s *ssdEngine) doing(logPath string) string {
	lines, _ := logTail(logPath)
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], `{"settings":`) {
			return ""
		}
		for _, st := range ssdStages {
			if strings.HasPrefix(lines[i], "inferssd launch: ") && strings.Contains(lines[i], st.line) {
				return st.says
			}
		}
	}
	return ""
}

// ready is told that a model runs: the versions of the program before this one aren't needed any more.
func (s *ssdEngine) ready() { go s.p.dropOlder() }

// ssdEnds are InferSSD's words for why it ended, and what they mean to a person, with what to do about it.
// The first that's in its log counts. %s is what the brackets caught.
var ssdEnds = []struct {
	re   *regexp.Regexp
	says string
}{
	{regexp.MustCompile(`No space left on device`), "the drive Chimera keeps its data on is full. Make some room (1 GB or more) and try again"},
	{regexp.MustCompile(`failed to load GGUF split from (.+)$`), "a part of its model is missing or can't be read: %s. Put it beside the others, or download the model again"},
	{regexp.MustCompile(`model is corrupted or incomplete|not within the file bounds`), "its model's file isn't complete. Download it again"},
	{regexp.MustCompile(`unknown model architecture: '([^']*)'`), "InferSSD doesn't know this kind of model yet (%s)"},
	{regexp.MustCompile(`unknown pre-tokenizer type: '([^']*)'`), "InferSSD doesn't know this kind of model yet (%s)"},
	{regexp.MustCompile(`model file does not exist`), "its model's file isn't there (is the drive plugged in?)"},
	{regexp.MustCompile(`Insufficient Memory|OutOfMemory|out of memory|failed to allocate|unable to allocate`), "there wasn't enough memory for it. Close other apps, or give it a smaller window, and try again"},
	{regexp.MustCompile(`failed to load model from`), "InferSSD can't read its model's file. Download it again"},
	{regexp.MustCompile(`listener port is already in use`), "another program took its port as it started. Try again"},
	{regexp.MustCompile(`is held by another owned launch`), "its last run hasn't ended yet. Try again in a moment"},
}

// failed is why for a start that came to nothing. The program's own files are read through again before the next.
func (s *ssdEngine) failed(logPath string, since time.Time, line string) string {
	s.p.mu.Lock()
	s.p.whole = false
	s.p.mu.Unlock()
	return s.why(logPath, since, line)
}

// why says in plain words why its server ended, from its logs; what engines.go read there itself (line) when
// they hold none of the words it knows.
func (s *ssdEngine) why(logPath string, since time.Time, line string) string {
	lines, _ := logTail(logPath)
	if run := launcherRunLog(logPath, since); run != "" {
		more, _ := logTail(run)
		lines = append(lines, more...)
	}
	for _, e := range ssdEnds {
		for i := len(lines) - 1; i >= 0; i-- {
			m := e.re.FindStringSubmatch(lines[i])
			if m == nil || strings.HasPrefix(lines[i], "{") {
				continue
			}
			if len(m) > 1 {
				return fmt.Sprintf(e.says, cutLine(filepath.Base(strings.TrimSpace(m[1]))))
			}
			return e.says
		}
	}
	return line
}

// ssdRunning says whether a model runs on Chimera's own InferSSD.
func (m *EngineManager) ssdRunning() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.engines {
		if e.cmd != nil && e.spec.SSD != nil {
			return true
		}
	}
	return false
}
