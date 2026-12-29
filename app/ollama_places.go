package main

// ollama_places.go: how many answers at once the Ollama on this computer gives. "Steps at once" (Settings, Lending) has a
// computer take that many steps from its network, but with a model in Ollama that helps only when Ollama itself answers
// several at once, and it does so only when it was started with OLLAMA_NUM_PARALLEL. Without that the others wait in it,
// one after another. On a Mac Studio four answers together came at 124 tokens a second, one alone at 64 (Dec 28 2026).
//
// Each answer has a place, and a model is loaded with a whole window for every place, whether anything is in it or not. So
// what a window takes of the memory counts once for each (kvBytes), and Ollama isn't given more places than this
// computer's memory holds (want, placesHeld). Where the network's work goes to an engine it's left at one (engineLeads).
//
// The Ollama that Chimera starts itself gets the number with its start, and when Steps at once changes it's started again
// as soon as nothing uses it (ollama_builtin.go). Of any other, Chimera looks once for each of its starts at how it was
// started (whoAnswers): at what its program has in its environment, or what it wrote in its log. Where neither can be
// read the number isn't known, and nothing is said of it.
//
// Ollama's own app on a Mac takes its environment from its person's session, which forgets it when the Mac restarts. With
// their yes, the button below Steps at once (let), Chimera puts the number there and opens the app anew as soon as nothing
// is being answered. That it was asked is kept (Config.OllamaPlaces): when the app comes up without a number, after a
// restart of the Mac, Chimera does it again by itself while no model is loaded. A number somebody else gave it is never
// changed without that button. Steps at once back at 1 takes it all back. On Linux an Ollama that runs as a service is the
// system's, and on Windows nobody has tried any of this, so there the page says what a person can set themselves.
//
// The network hears for each model how many answers at once it gives here (ModelInfo.Places), and its hub hands out no
// step that would only wait (Hub.fullLocked).

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// placesVar is what Ollama reads the number from as it starts.
const placesVar = "OLLAMA_NUM_PARALLEL"

// Tests shorten these.
var (
	placesWait = 45 * time.Second       // how long Ollama's app may take to answer once it's opened again
	placesLook = 200 * time.Millisecond // how often it's asked meanwhile
	placesHold = 10 * time.Minute       // how long this computer takes no new step at most, so that Ollama has a quiet moment
	placesTick = time.Second            // two looks at how much Ollama works are at least this far apart,
	placesGap  = 30 * time.Second       // and at most this, or what came between isn't known
	placesNew  = 3 * time.Minute        // an app that has run for less was opened with the computer, or just now
	placesRest = 5 * time.Minute        // opened anew by itself for nothing, it's tried again after this
)

// placesTries is how often in a row that may come to nothing before only the button does it again.
const placesTries = 3

// placesWorks is the share of its time from which on a program that Ollama runs a model in does something: at rest it had 0.4%
// of a processor's core on a Mac Studio, writing 40% and all of the graphics chip (Dec 29 2026).
const placesWorks = 0.03

// Who started the Ollama that answers.
const (
	startedHere      = "chimera" // this Chimera
	startedByApp     = "app"     // Ollama's own app
	startedAsService = "service" // Linux, with the service that Ollama's installer makes
)

// ollamaStart is an Ollama that answers, as it was started.
type ollamaStart struct {
	PID     int    // its program's number, 0 where that can't be told
	By      string // startedHere, startedByApp or startedAsService; "": somebody by hand, or nobody knows
	App     int    // on a Mac the number of Ollama's own app, and
	At      string // where that is: /Applications/Ollama.app
	Set     int    // the number it was started with, 0: none
	Known   bool   // whether that could be read
	Version string
	Log     int64 // how long its log was, where the number is from there: a shorter one is another start's
}

// gives is how many answers at once it gives of one model: 0 when that isn't known. With no number set that's one since
// 0.10; before, Ollama chose four or one by itself, as it still does for a model that runs on MLX.
func (s ollamaStart) gives(mlx bool) int {
	switch {
	case s.Known && s.Set > 0:
		return s.Set
	case !s.Known, mlx, s.Version == "", versionLess(s.Version, "0.10"):
		return 0
	}
	return 1
}

// ollamaPlaces is what Chimera knows of it, and does about it.
type ollamaPlaces struct {
	app *App
	mon *OllamaMonitor

	mu      sync.Mutex
	at      ollamaStart // the Ollama that answers, unless it's Chimera's own (now)
	seen    bool        // it has been looked at
	tries   int         // so many looks couldn't tell its number
	loaded  bool        // it has a model in its memory
	asked   time.Time   // the person wants another number soon: since then
	drop    bool        // they took it back: the app is opened anew without one
	others  bool        // another program uses Ollama, so that has to wait
	work    float64     // how long its models' programs had worked at the last look (rests), in seconds,
	workAt  time.Time   // when that was,
	still   time.Time   // and since when they have done nothing, as far as it was watched; zero: it isn't
	anew    bool        // the app is being opened anew now
	failed  int         // so often in a row that has come to nothing,
	failAt  time.Time   // the last time then,
	trouble string      // and why
}

// now is the Ollama here as it was started, Chimera's own already while it comes up.
func (p *ollamaPlaces) now() ollamaStart {
	if p == nil {
		return ollamaStart{}
	}
	if s, ours := p.mon.builtin.startedWith(); ours {
		return s
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.at
}

// ---------- how it was started ----------

// look finds out how the Ollama that answers was started, once for each start: when it begins to answer (began), and when
// the program that was looked at is gone, since one that's closed and opened again within seconds isn't missed otherwise.
func (p *ollamaPlaces) look(base, version string, began bool) {
	if _, ours := p.mon.builtin.startedWith(); ours || !usualOllama(base) {
		p.mu.Lock()
		p.at, p.seen, p.tries = ollamaStart{}, false, 0
		p.mu.Unlock()
		return
	}
	p.mu.Lock()
	at, tries := p.at, p.tries
	if began = began || !p.seen || at.Version != version || at.PID > 0 && !pidAlive(at.PID) || at.Log > 0 && fileSize(ollamaLogAt()) < at.Log; began {
		tries = 0
	}
	p.mu.Unlock()
	if !began && (at.Known || tries >= 3) {
		return
	}
	port, _ := strconv.Atoi(ollamaPort())
	at = whoAnswers(port)
	at.Version = version
	p.mu.Lock()
	changed := p.at != at
	p.at, p.seen, p.tries = at, true, tries+1
	p.mu.Unlock()
	if changed && at.Known {
		by := firstOf(map[string]string{startedByApp: "Ollama's own app", startedAsService: "the service here"}[at.By], "somebody by hand")
		log.Printf("ollama: %s was started by %s and gives %s", firstOf(version, "it"), by, answersAtOnce(at.gives(false)))
	}
}

// answersAtOnce is a number of them for the log.
func answersAtOnce(n int) string {
	switch n {
	case 0:
		return "nobody knows how many answers at once"
	case 1:
		return "one answer at a time"
	}
	return fmt.Sprintf("%d answers at once", n)
}

// gone is that none answers now that Chimera didn't start.
func (p *ollamaPlaces) gone() {
	p.mu.Lock()
	p.at, p.seen, p.tries, p.loaded = ollamaStart{}, false, 0, false
	p.mu.Unlock()
}

// holds is whether it has a model in its memory.
func (p *ollamaPlaces) holds(loaded bool) {
	p.mu.Lock()
	p.loaded = loaded
	p.mu.Unlock()
}

// whoAnswers finds the program that answers at a port of this computer, and how it was started. Nothing is asked of it.
// Tests stand in their own.
var whoAnswers = func(port int) (s ollamaStart) {
	switch runtime.GOOS {
	case "darwin":
		if s.PID = lsofListener(runOut(4*time.Second, "/usr/sbin/lsof", "-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fpn"), port); s.PID == 0 {
			return s // another person's
		}
		parent := 0
		parent, s.Set, s.Known = psPlaces(runOut(3*time.Second, "/bin/ps", "eww", "-o", "ppid=,command=", "-p", strconv.Itoa(s.PID)))
		if parent > 1 {
			if app, ok := strings.CutSuffix(runOut(3*time.Second, "/bin/ps", "-o", "comm=", "-p", strconv.Itoa(parent)), "/Contents/MacOS/Ollama"); ok && strings.HasSuffix(app, "/Ollama.app") {
				s.By, s.App, s.At = startedByApp, parent, app
			}
		}
	case "linux":
		if at, _ := ollamaUnit(); at == "active" {
			s.By = startedAsService
			s.PID, _ = strconv.Atoi(runOut(3*time.Second, "systemctl", "show", "ollama", "--property=MainPID", "--value"))
			s.Set, s.Known = journalPlaces(s.PID)
			return s
		}
		if s.PID = procListener(port); s.PID > 0 {
			if b, err := os.ReadFile(filepath.Join(procDir, strconv.Itoa(s.PID), "environ")); err == nil {
				s.Set, s.Known = placesOf(strings.Split(string(b), "\x00")), true
			}
		}
	case "windows":
		if ollamaAppRuns() {
			s.By = startedByApp
		}
	}
	if !s.Known && s.By == startedByApp {
		s.Set, s.Log, s.Known = logPlaces(ollamaLogAt(), time.Now())
	}
	return s
}

// lsofListener is the program that a connection from here to a port gets, from lsof's lines: one that listens at this
// computer's own address comes before one that listens at all of them.
func lsofListener(out string, port int) (pid int) {
	of := 0
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "p"):
			of, _ = strconv.Atoi(l[1:])
		case strings.HasPrefix(l, "n127.0.0.1:"+strconv.Itoa(port)):
			return of
		case strings.HasPrefix(l, "n") && pid == 0:
			pid = of
		}
	}
	return pid
}

var psPlacesRe = regexp.MustCompile(` ` + placesVar + `=(\S*)`)

// psPlaces reads a line of "ps eww": the number of who started a program, and its command line with its environment after
// it. ok is false where macOS doesn't show that: it has a HOME, or a PATH, in any case.
func psPlaces(line string) (parent, set int, ok bool) {
	first, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	parent, _ = strconv.Atoi(first)
	if !strings.Contains(rest, " HOME=") && !strings.Contains(rest, " PATH=") {
		return parent, 0, false
	}
	if m := psPlacesRe.FindStringSubmatch(rest); m != nil {
		set = placesOf([]string{placesVar + "=" + m[1]})
	}
	return parent, set, true
}

// placesOf is the number in an environment, 0 for none. What Ollama can't read as one it takes for none, too.
func placesOf(env []string) int {
	n := 0
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, placesVar+"="); ok {
			if n, _ = strconv.Atoi(strings.Trim(strings.TrimSpace(v), `"'`)); n < 0 {
				n = 0
			}
		}
	}
	return n
}

var logPlacesRe = regexp.MustCompile(`msg="server config" env="?map\[[^\n]*?\b` + placesVar + `:(\d+)`)

// configPlaces is the number in the last "server config" that's in a piece of Ollama's log, which it writes once as it
// starts.
func configPlaces(text []byte) (n int, ok bool) {
	all := logPlacesRe.FindAllSubmatch(text, -1)
	if len(all) == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(string(all[len(all)-1][1]))
	return n, err == nil
}

// ollamaLogAt is the log that the server of Ollama's own app writes.
func ollamaLogAt() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(ollamaAppFolder(), "server.log")
	}
	return filepath.Join(homeDir(), ".ollama", "logs", "server.log")
}

// logPlaces reads the number from the log of Ollama's own app, and how long that is. The app begins a new log with each of
// its starts, so its server's first line is at the beginning, however long the log has grown since; a server that the app
// had to start again writes another further on. Only those two ends are read. A log that nothing was written in just now
// isn't the log of the one that answers, which notes every question it's asked, and Chimera's own were a moment ago.
func logPlaces(path string, now time.Time) (n int, size int64, ok bool) {
	const end = 256 << 10
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || now.Sub(st.ModTime()) > time.Minute {
		return 0, 0, false
	}
	size = st.Size()
	for _, from := range []int64{max(0, size-end), 0} {
		text, _ := io.ReadAll(io.NewSectionReader(f, from, end))
		if n, ok = configPlaces(text); ok {
			return n, size, true
		}
	}
	return 0, 0, false
}

// journalPlaces is the same for the service on Linux, whose log the system keeps: what its program wrote first since this
// computer started. Not everybody may read that.
func journalPlaces(pid int) (n int, ok bool) {
	if pid <= 1 {
		return 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "journalctl", "-b", "-q", "-o", "cat", "--no-pager", "_PID="+strconv.Itoa(pid))
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return 0, false
	}
	lines := bufio.NewScanner(io.LimitReader(out, 1<<20))
	lines.Buffer(nil, 256<<10)
	for !ok && lines.Scan() {
		n, ok = configPlaces(lines.Bytes())
	}
	cancel()
	_ = cmd.Wait()
	return n, ok
}

// procListener is the program of this person's that listens at a port, on Linux, 0 when it's somebody else's.
func procListener(port int) int {
	for pid := range procStats() {
		if its := procSockets(strconv.Itoa(pid)); len(its) > 0 && slices.Contains(procPorts("self", its), port) {
			return pid
		}
	}
	return 0
}

func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

// ---------- how many it should give ----------

// want is how many answers at once Ollama should give here: Steps at once, or as many as this computer's memory holds, and
// then of which model. 0: that can't be said yet, since what this computer has isn't known.
func (p *ollamaPlaces) want() (n int, holds string) {
	_, ours := p.mon.builtin.startedWith()
	return p.wantOf(ours)
}

// wantOf is that for Chimera's own Ollama, or for another. Chimera's own gets its number with nobody asked, and every model's window
// counts that many times, so all the models here are weighed: one that its person keeps to themselves has room for their long chats too.
// For Ollama's own app they press a button that says so, and only what's shared counts.
func (p *ollamaPlaces) wantOf(ours bool) (n int, holds string) {
	sys := p.app.sysInfo()
	switch n = p.app.config().MaxSlots; {
	case sys.OS == "":
		return 0, ""
	case n <= 1:
		return 1, ""
	}
	alone := func(bool) int { return 1 } // whatever it gives now: what fits beside one place is the question
	all := p.app.annotateWith(p.mon.lastModels(), alone)
	shared := p.app.node.sharedOf(all)
	if p.engineLeads(shared) {
		return 1, ""
	}
	if !ours {
		all = shared
	}
	usable, _ := usableMemory(sys)
	for _, m := range all {
		if k := placesHeld(m, usable, n); k < n {
			n, holds = k, m.Name
		}
	}
	return n, holds
}

// engineLeads says whether an engine gets the work that the network gives this computer by itself: one is lent, not by name
// only, and none of the models it shares in Ollama is bigger. What more windows in Ollama took would be the engine's memory.
// It goes by what's set, not by which engine can run just now: with its drive unplugged, or the other computer of a cable pair
// asleep, Ollama isn't started again.
func (p *ollamaPlaces) engineLeads(shared []ModelInfo) bool {
	if p.app.engines == nil {
		return false
	}
	biggest := 0.0
	for _, m := range shared {
		if m.ForChat() && autoPick(m) {
			biggest = max(biggest, m.ParamsB)
		}
	}
	return slices.ContainsFunc(p.app.engines.lentSpecs(), func(s EngineSpec) bool {
		size := s.ParamsB
		if size <= 0 {
			at, missing := s.modelPath()
			size = sizeInName(filepath.Base(firstOf(at, missing, s.ID)))
		}
		return !s.ByNameOnly && (size <= 0 || size >= biggest) // one that nobody knows the size of is a big one, or it would be in Ollama
	})
}

// placesHeld is how many places of a model, most at the most, this computer's memory holds: each needs a window that a chat
// has room in, 32K or all that the model has if that's less, in half of the memory that's left beside the model, as a
// chat's own window does (roomyCtx). The helper's jobs have small ones (helperMaxCtx).
func placesHeld(m ModelInfo, usableGB float64, most int) int {
	window := roomyBuckets[len(roomyBuckets)-1]
	switch {
	case !m.CanChat() || m.Remote != "":
		return most // it has none, or none here
	case isHelperModel(m.Name):
		window = 8192
	case m.Context > 0:
		window = min(window, m.Context)
	}
	return clampInt(placesRoom(m, usableGB, window), 1, most)
}

// placesRoom is how many windows of a model fit in half of the memory that's left beside it.
func placesRoom(m ModelInfo, usableGB float64, window int) int {
	m.Places = 1
	size := m.SizeGB()
	return int((usableGB*maxShare - size - overheadGB(size)) / 2 * 1e9 / (kvBytes(m) * float64(window)))
}

// ---------- Ollama's own app, opened anew ----------

// may says whether Chimera may do anything about an Ollama: about Ollama's own app on a Mac, and never from a test's copy,
// which is told where its Ollama is.
func (p *ollamaPlaces) may(at ollamaStart) bool {
	return runtime.GOOS == "darwin" && at.By == startedByApp && at.App > 1 && at.At != "" &&
		p.app.ollamaOverride == "" && os.Getenv("CHIMERA_NO_BUILTIN_OLLAMA") == "" && usualOllama(p.mon.Client().Base)
}

// let is the person's yes: from now on Chimera sees to it that Ollama's own app gives as many answers at once as this
// computer takes steps.
func (p *ollamaPlaces) let() error {
	at := p.now()
	want, _ := p.want()
	switch {
	case !p.may(at):
		return errors.New("Chimera can only do that for Ollama's own app on a Mac")
	case want < 2:
		return errors.New("There's no need for more than one at a time here")
	}
	less := at.gives(false) < want
	if less {
		if err := sessionPlaces(want, 0); err != nil {
			return fmt.Errorf("macOS didn't take it: %w", err)
		}
	}
	p.app.updateConfig(func(c *Config) { c.OllamaPlaces = want })
	log.Printf("ollama: Chimera sees to it from now on that Ollama's own app gives %d answers at once", want)
	p.mu.Lock()
	p.drop, p.failed, p.trouble, p.asked = false, 0, "", time.Time{}
	if less {
		p.asked = time.Now()
	}
	p.mu.Unlock()
	p.stir()
	return nil
}

// stir has what waits for a change look at it now: the loop that opens the app anew, and the one that lends.
func (p *ollamaPlaces) stir() {
	p.mon.Kick()
	p.app.node.interruptPoll()
	p.app.notify()
}

// stepsSet is told that the person set Steps at once, which was another number before.
func (p *ollamaPlaces) stepsSet(was int) {
	cfg, at := p.app.config(), p.now()
	if cfg.MaxSlots == was {
		return
	}
	p.mu.Lock()
	p.failed, p.trouble, p.asked, p.drop = 0, "", time.Time{}, false
	p.mu.Unlock()
	want, _ := p.want()
	switch {
	case cfg.OllamaPlaces > 0 && cfg.MaxSlots <= 1:
		p.takeBack(at, cfg.OllamaPlaces)
	case want <= at.gives(false): // enough as it is
	case cfg.OllamaPlaces > 0 && p.may(at):
		if err := p.let(); err != nil {
			log.Printf("ollama: %v", err)
		}
	case at.By == startedHere && theirPlaces(p.app) == 0: // it's started again (mind), unless its person's own number stands
		p.mu.Lock()
		p.asked = time.Now()
		p.mu.Unlock()
	}
	p.stir()
}

// takeBack has Ollama's own app started as it would be without Chimera: from its next start on, and that comes as soon as
// nothing uses it, since every model it loads takes room for all its places. A number of somebody else's stays.
func (p *ollamaPlaces) takeBack(at ollamaStart, kept int) {
	if err := sessionPlaces(0, kept); err != nil {
		log.Printf("ollama: how many answers at once it gives couldn't be taken back: %v", err)
	}
	p.app.updateConfig(func(c *Config) { c.OllamaPlaces = 0 })
	p.mu.Lock()
	p.drop = p.may(at) && at.Set == kept
	p.mu.Unlock()
	log.Printf("ollama: Chimera doesn't see to it any more how many answers at once Ollama's own app gives")
}

// due says whether Ollama's own app is to be opened anew now, and with which number (0: none).
func (p *ollamaPlaces) due() (n int, now bool) {
	at, kept := p.now(), p.app.config().OllamaPlaces
	if !at.Known || !p.may(at) {
		return 0, false
	}
	want, _ := p.want()
	enough := want < 2 || at.gives(false) >= want || kept == 0
	p.mu.Lock()
	p.drop = p.drop && at.Set > 0 // else it has been opened anew already, by its person
	if enough {
		p.asked = time.Time{}
	}
	drop, asked := p.drop, !p.asked.IsZero()
	again := at.Set == 0 && !p.loaded && (p.failed == 0 || p.failed < placesTries && time.Since(p.failAt) > placesRest)
	p.mu.Unlock()
	switch {
	case drop:
	case enough || !asked && !again:
		return 0, false
	case !asked:
		// Nobody's window is closed unasked, but for one that came up with the computer: macOS opens it again if it was open.
		if open, since := appWindow(at.App); open && since > placesNew {
			return 0, false
		}
		n = want
	default:
		n = want
	}
	return n, p.free(at)
}

// appWindow says whether an app shows more than its icon in the menu bar, as Ollama's does while its window is open, and how
// long it has been running. Tests stand in their own answer.
var appWindow = func(app int) (open bool, since time.Duration) {
	pid := strconv.Itoa(app)
	open = strings.Contains(runOut(3*time.Second, "/usr/bin/lsappinfo", "info", "-only", "ApplicationType", "-app", pid), `"Foreground"`)
	return open, time.Duration(psSecs(runOut(3*time.Second, "/bin/ps", "-o", "etime=", "-p", pid)) * float64(time.Second))
}

const (
	usedByUs     = "here"
	usedByOthers = "elsewhere"
)

// free says whether nobody uses Ollama now, so that it can be started again for another number.
func (p *ollamaPlaces) free(at ollamaStart) bool {
	use := p.inUse(at)
	p.mu.Lock()
	p.others = use == usedByOthers
	p.mu.Unlock()
	return use == ""
}

// inUse is who uses Ollama, so that it can't be closed now: this Chimera, for a reply, also between two of its rounds, or for a step,
// or another program. One that's only connected to it doesn't, as another Chimera is all day: an answer needs a model, and that
// one's at work then.
func (p *ollamaPlaces) inUse(at ollamaStart) string {
	idle := ollamaIdleFor()
	if idle == 0 || p.app.node.ollamaSteps() > 0 || p.app.gens.anyLocalBut(p.notOnIt) {
		p.mu.Lock()
		p.still = time.Time{} // what it does now is this Chimera's
		p.mu.Unlock()
		return usedByUs
	}
	p.mu.Lock()
	loaded := p.loaded
	p.mu.Unlock()
	if loaded && portClients(ollamaPort(), at.PID) > 0 {
		switch rests, worked := p.rests(at); {
		case worked:
			return usedByOthers
		case rests <= ownIdle:
			return usedByUs // it's watched for a while first
		}
	}
	if idle <= ownIdle {
		return usedByUs
	}
	dirs := storeDirs()
	if d := readOllamaAppSettings().Models; d != "" {
		dirs = append(dirs, d)
	}
	loading, known := inTime(ownStoreWait, func() bool {
		return slices.ContainsFunc(dirs, func(d string) bool { return pullUnderWay(d, time.Now()) })
	})
	if loading && known {
		return usedByOthers
	}
	return ""
}

// rests is for how long Ollama's models have done nothing, as far as that was watched, and whether they did something since the
// last look. It's asked while this Chimera has nothing to do with them.
func (p *ollamaPlaces) rests(at ollamaStart) (rests time.Duration, worked bool) {
	p.mu.Lock()
	still, was, wasAt, others := p.still, p.work, p.workAt, p.others
	p.mu.Unlock()
	now := time.Now()
	since := now.Sub(wasAt)
	if !still.IsZero() && since < placesTick { // it was looked at a moment ago
		return now.Sub(still), others
	}
	secs := ollamaWorks(at.PID)
	worked = !still.IsZero() && since < placesGap && secs-was > placesWorks*since.Seconds()
	if worked || still.IsZero() || since >= placesGap {
		still = now
	}
	p.mu.Lock()
	p.still, p.work, p.workAt = still, secs, now
	p.mu.Unlock()
	return now.Sub(still), worked
}

// ollamaWorks is how long the programs that an Ollama runs its models in have worked so far, in seconds: on the processor, which
// they need to load a model too, and on a Mac's graphics chip. Tests stand in their own.
var ollamaWorks = func(server int) (secs float64) {
	secs = psWorked(runOut(5*time.Second, "/bin/ps", "-axo", "ppid=,time="), server)
	if by, ok := macGPUTimes(); ok {
		of := procs()
		for pid, used := range by {
			if parent, _, known := of(pid); known && parent == server {
				secs += float64(used) / 1e9
			}
		}
	}
	return secs
}

// psWorked adds up the time of a program's children, from ps's list: "21614  37:42.54", or "21614 01:02:03" on Linux.
func psWorked(list string, parent int) (secs float64) {
	for _, l := range strings.Split(list, "\n") {
		f := strings.Fields(l)
		if len(f) != 2 || f[0] != strconv.Itoa(parent) {
			continue
		}
		secs += psSecs(f[1])
	}
	return secs
}

// psSecs is a time as ps writes it, in seconds: 37:42.54, 01:02:03, or 4-01:02:03 with days.
func psSecs(t string) (secs float64) {
	days, rest, ok := strings.Cut(strings.TrimSpace(t), "-")
	if !ok {
		days, rest = "0", days
	}
	for _, part := range strings.Split(rest, ":") {
		n, _ := strconv.ParseFloat(part, 64)
		secs = secs*60 + n
	}
	n, _ := strconv.ParseFloat(days, 64)
	return secs + n*24*3600
}

// notOnIt says whether a reply that's being written here has nothing to do with Ollama: an engine writes it, or it waits at the
// network's hub for a computer. That may be this one, and it waited for ever for an Ollama that waited for it.
func (p *ollamaPlaces) notOnIt(gen *generation) bool {
	return !gen.meta.Local || !slices.ContainsFunc(p.mon.lastModels(), func(m ModelInfo) bool { return normModel(m.Name) == normModel(gen.meta.Model) })
}

// waits says whether this computer takes no new step now, so that Ollama has a quiet moment in which it can be started
// again: the person asked for that. Not while it's another program that uses Ollama, which may do that all day.
func (p *ollamaPlaces) waits() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.anew || !p.asked.IsZero() && !p.others && time.Since(p.asked) < placesHold
}

// opening says whether Ollama's own app is being opened anew just now: no other Ollama is started in its place.
func (p *ollamaPlaces) opening() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.anew
}

// tend is called after each of the monitor's looks.
func (p *ollamaPlaces) tend() {
	if !p.mon.Running() {
		return
	}
	if n, now := p.due(); now {
		p.openAnew(n)
		return
	}
	// Chimera's own is started again where that's seen to (mind), and nothing comes of what was asked for about one that
	// Chimera has no hand in: somebody has started that since.
	at := p.now()
	want, _ := p.want()
	if at.By == startedHere && want > 0 && at.gives(false) >= want || at.By != startedHere && !p.may(at) {
		p.mu.Lock()
		p.asked, p.drop = time.Time{}, false
		p.mu.Unlock()
	}
}

// openAnew closes Ollama's own app and opens it again with another number (0: none), unless something has just begun to use it.
func (p *ollamaPlaces) openAnew(n int) {
	at, began := p.now(), time.Now()
	did, err := p.anewWhileIdle(at, n)
	if !did {
		return
	}
	p.mon.check() // which looks at the new one
	s := p.now()
	p.mu.Lock()
	p.anew, p.drop, p.asked, p.trouble = false, false, time.Time{}, ""
	switch {
	case err != nil:
		p.trouble = sentence(err.Error())
	case s.Known && s.gives(false) < n:
		p.trouble = "Ollama was opened anew and came up without it."
	}
	if p.failed++; p.trouble == "" {
		p.failed = 0
	}
	p.failAt = time.Now()
	trouble := p.trouble
	p.mu.Unlock()
	if trouble == "" && n > 0 {
		p.app.updateConfig(func(c *Config) { c.OllamaPlaces = n })
	}
	log.Printf("ollama: %s", firstOf(trouble, fmt.Sprintf("Ollama's own app answers again after %.1f s and gives %s", time.Since(began).Seconds(), answersAtOnce(s.gives(false)))))
	p.stir()
}

// anewWhileIdle does it while nothing here can begin to use Ollama: what would waits until it answers again, so nothing is
// asked of a server on its way out (as in mind). did is false when it's in use after all.
func (p *ollamaPlaces) anewWhileIdle(at ollamaStart, n int) (did bool, err error) {
	ollamaUse.gate.Lock()
	defer ollamaUse.gate.Unlock()
	port, _ := strconv.Atoi(ollamaPort())
	if ollamaIdleFor() <= ownIdle || p.usedNow(at) {
		return false, nil
	}
	if s := whoAnswers(port); s.PID != at.PID || s.App != at.App || s.Set != at.Set {
		p.gone() // another Chimera has just done it, say: it's looked at afresh
		return false, nil
	}
	defer p.app.underWay("opening Ollama anew")()
	p.mu.Lock()
	p.anew = true
	p.mu.Unlock()
	p.mon.comesBack(placesWait)
	defer p.mon.comesBack(0)
	p.app.notify()
	log.Printf("ollama: Ollama's own app gives %s: it's closed and opened anew for %s", answersAtOnce(at.gives(false)), answersAtOnce(max(n, 1)))
	if err := sessionPlaces(n, at.Set); err != nil {
		return true, fmt.Errorf("macOS didn't take the number for Ollama: %w", err)
	}
	shown, _ := appWindow(at.App)
	if err := reopenApp(at.App, at.At, n, shown); err != nil {
		return true, err
	}
	// (Asked for no more than its version: check has questions that wait for the gate.)
	for end := time.Now().Add(placesWait); time.Now().Before(end); time.Sleep(placesLook) {
		if !pidAlive(at.PID) && p.mon.builtin.answers(context.Background(), 2*time.Second) {
			return true, nil
		}
	}
	return true, errors.New("Ollama was closed and doesn't answer again. Open it yourself")
}

// usedNow asks once more, just before it's closed or stopped, whether another program has begun to use it since the last look.
func (p *ollamaPlaces) usedNow(at ollamaStart) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	loaded, err := p.mon.Client().PS(ctx)
	p.mu.Lock()
	before := p.loaded
	p.mu.Unlock()
	return err != nil || len(loaded) > 0 && !before && portClients(ollamaPort(), at.PID) > 0
}

// launchctl keeps a Mac's session; tests stand in their own.
var launchctl = "/bin/launchctl"

// sessionPlaces sets how many answers at once an Ollama gives that's opened in this person's session from now on, and sees
// that macOS took it. 0 takes that away again, if it's still was: a number of somebody else's stays. It's all forgotten
// when the Mac restarts. Tests stand in their own, and a copy of Chimera that's being tested changes nothing.
var sessionPlaces = func(n, was int) error {
	if ollamaPort() != "11434" {
		return nil
	}
	has := func() string { return runOut(5*time.Second, launchctl, "getenv", placesVar) }
	args, want := []string{"setenv", placesVar, strconv.Itoa(n)}, strconv.Itoa(n)
	if n <= 0 {
		if has() != strconv.Itoa(was) {
			return nil
		}
		args, want = []string{"unsetenv", placesVar}, ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, launchctl, args...).CombinedOutput(); err != nil {
		return errors.New(firstOf(lastLines(string(out), 1), err.Error()))
	}
	if got := has(); got != want {
		return fmt.Errorf("%s is %q after it was set to %q", placesVar, got, want)
	}
	// What Chimera was opened with goes along, or an Ollama that it starts itself would still go by that.
	if want == "" {
		return os.Unsetenv(placesVar)
	}
	return os.Setenv(placesVar, want)
}

// reopenScript asks Ollama's app ($1, its number) to end and opens it again ($2, where it is, with $3 and how, from $4 on). It's
// a program of its own that nothing of Chimera's ends: closed, and then not opened since Chimera was quit in that very moment,
// is what mustn't happen. (By AppleScript the app isn't closed, only hidden. macOS may refuse to open an app that has only
// just ended.)
const reopenScript = `kill -s TERM "$1" || exit 3
i=0
while kill -s 0 "$1" 2>/dev/null; do i=$((i+1)); [ $i -lt 150 ] || exit 4; sleep 0.2; done
i=0
at=$2 open=$3
shift 3
until "$open" "$@" -a "$at"; do i=$((i+1)); [ $i -lt 5 ] || exit 5; sleep 1; done`

// reopenApp closes Ollama's own app and opens it again, with n answers at once (0: with no number), and with its window when that
// was open (shown). The keyboard stays where it is. Tests stand in their own.
var reopenApp = func(app int, at string, n int, shown bool) error {
	opener := deskProgram("darwin", "open")
	if opener == "" {
		return errors.New("Nothing here opens an app, so Ollama is left as it is")
	}
	// open passes on all of its own environment, over what the session has: Chimera's isn't Ollama's.
	env := engineEnv()
	if n > 0 {
		env = append(env, placesVar+"="+strconv.Itoa(n))
	}
	args := []string{"-c", reopenScript, "chimera-opens-ollama", strconv.Itoa(app), at, opener, "-g"}
	if !shown {
		args = append(args, "-j")
	}
	cmd := exec.Command("/bin/sh", args...)
	cmd.Env = env
	detach(cmd)
	err := cmd.Run()
	var ended *exec.ExitError
	if errors.As(err, &ended) {
		switch ended.ExitCode() {
		case 3:
			return errors.New("Ollama had just been closed. Open it yourself")
		case 4:
			return errors.New("Ollama doesn't close. Quit it by its icon in the menu bar and open it again")
		case 5:
			return errors.New("Ollama was closed and macOS didn't open it again. Open it yourself")
		}
	}
	return err
}

// ---------- for the page ----------

// placesView is the line below Steps at once, and what its button says ("": there's none).
type placesView struct {
	Say    string `json:"say"`
	Button string `json:"button,omitempty"`
}

// view is what the page says of it, nil when there's nothing to say: with one step at a time, with no Ollama, with one
// whose number isn't known, or where the network's work goes to an engine.
func (p *ollamaPlaces) view() *placesView {
	at, cfg := p.now(), p.app.config()
	p.mu.Lock()
	anew, asked, trouble := p.anew, !p.asked.IsZero(), p.trouble
	p.mu.Unlock()
	if anew {
		return &placesView{Say: "Opening Ollama anew…"}
	}
	want, holds := p.want()
	gives := at.gives(false)
	if cfg.MaxSlots < 2 || want == 0 || want == 1 && holds == "" || gives == 0 || !p.mon.Running() {
		return nil
	}
	n, now := fmt.Sprintf("%d at once", want), fmt.Sprintf("%d at once", gives)
	if gives == 1 {
		now = "one at a time"
	}
	few := "" // why it isn't as many as the person set
	if holds != "" {
		few = fmt.Sprintf("This computer's memory holds %s of %s at once, each with room for a long chat.", countOf(want, "answer", "answers"), holds)
	}
	v := &placesView{}
	switch {
	case want == 1:
		few = fmt.Sprintf("This computer's memory holds one answer of %s at a time, so Ollama is left at that.", holds)
	case gives >= want && at.By == startedByApp && cfg.OllamaPlaces > 0 && p.may(at):
		v.Say = fmt.Sprintf("Ollama answers %s. Chimera sees to that, also after a restart of this Mac.", now)
	case gives >= want && p.may(at):
		v.Say, v.Button = fmt.Sprintf("Ollama answers %s now. After a restart of this Mac that's usually over, unless Chimera sees to it.", now), "Keep it that way"
	case gives >= want:
		v.Say = fmt.Sprintf("Ollama answers %s here.", now)
	case at.By == startedHere && theirPlaces(p.app) > 0:
		v.Say = fmt.Sprintf("Ollama answers %s, since %s is set to that on this computer. The other steps only wait.", now, placesVar)
	case at.By == startedHere:
		v.Say = fmt.Sprintf("Ollama answers %s now. Chimera starts it again as soon as nothing uses it, and then it answers %s.", now, n)
	case asked:
		v.Say = fmt.Sprintf("Ollama answers %s now. As soon as nothing uses it, Chimera opens it anew, and then it answers %s.", now, n)
	case p.may(at):
		v.Say = fmt.Sprintf("Ollama answers %s now, so the other steps would only wait. Chimera can open it anew, as soon as nothing uses it, so that it answers %s, and sees to that again after a restart of this Mac. Every answer then takes memory of its own.", now, n)
		v.Button = "Let Ollama answer " + n
	default:
		v.Say = fmt.Sprintf("Ollama answers %s now, so the other steps would only wait. %s", now, placesHint(at, want))
	}
	if trouble != "" && gives < want {
		v.Say = trouble + " " + v.Say
	}
	v.Say = strings.TrimSpace(v.Say + " " + few)
	return v
}

// placesHint is what a person can do themselves where Chimera can't.
func placesHint(at ollamaStart, n int) string {
	switch {
	case at.By == startedAsService:
		return fmt.Sprintf(`It runs as a service of this computer, which Chimera can't change. For %d at once: sudo systemctl edit ollama in a terminal, there the two lines [Service] and Environment="%s=%d", and then sudo systemctl restart ollama.`, n, placesVar, n)
	case runtime.GOOS == "windows":
		return fmt.Sprintf("Chimera can't change that on Windows. For %d at once: search the Start menu for “environment variables for your account”, set %s to %d there, quit Ollama by its icon beside the clock and open it again.", n, placesVar, n)
	}
	return fmt.Sprintf("It was started outside its app, so Chimera can't change that. Started with %s=%d, it answers %d at once.", placesVar, n, n)
}

// placesRoutes are the page's: the button.
func (a *App) placesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/ollama/places", func(w http.ResponseWriter, r *http.Request) {
		if err := a.ollama.places.let(); err != nil {
			writeErr(w, 409, sentence(err.Error()))
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
