package main

// cable_llama.go: llama.cpp for cable pairs, with one click. A pair runs llama.cpp's own programs: llama-server on the
// Mac that runs the model, its layer server (ggml-rpc-server) on the other. Someone had to build them with RPC, or have
// one of the two Macs send its own over the cable. llama.cpp's own build for Macs with Apple silicon holds both, so each
// Chimera names one release of it, by its size and SHA-256, and gets it when the person asks ("Get llama.cpp").
//
//   - It goes in a folder of its own, <data>/llama.cpp/<release>. What came from the other Mac over the cable, and what
//     the person picked with "Use a folder…", goes on being used before it, program by program: it may be the only build
//     that fits the other Mac's. Chimera's own takes their place once the person has asked for it to (cableSaved.OwnLlama).
//   - The two Macs' programs have to speak the same version of llama.cpp's protocol, which its releases change now and
//     then. llama.cpp says so in one line and goes on with the whole model on one Mac, which wouldn't hold it, so such a
//     pair isn't started, and both Macs say what to do (llamaDiffers).

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	llamaRelease   = "b13642"         // of Dec 23 2026: github.com/ggml-org/llama.cpp/releases (MIT licence)
	llamaRoom      = 46_400_000       // unpacked
	llamaStartTime = time.Minute      // for one of its programs to answer
	layersStart    = 75 * time.Second // for a layer server to take connections: macOS first compiles its GPU programs, which took 16 seconds on a busy M3 Ultra (the host waits 90)
)

// Its archive, as GitHub gives it (tests stand in their own).
var (
	llamaSize   int64 = 17904610
	llamaSHA256       = "cd5db71ee7df422755713c3d94a3efd8d4bc4c4f58b8ec16f9dc8df11273ebcc"
)

// llamaSpeaks is the version of llama.cpp's protocol that each release Chimera has named speaks, as its layer server says
// when it starts. A Chimera that names a newer one keeps the older ones' lines: they may still be in use.
var llamaSpeaks = map[string]string{"b13642": "12.0.0"}

// llamaHello is what a computer says of its llama.cpp over the cable, in pairHello. A Chimera older than this says nothing.
type llamaHello struct {
	Gets   string `json:"gets,omitempty"`   // the release its Get llama.cpp brings
	Server string `json:"server,omitempty"` // the release its llama-server is from, when it's Chimera's own
	Layers string `json:"layers,omitempty"` // and its layer server
	Speaks string `json:"speaks,omitempty"` // the version of the protocol that release speaks
	Sends  bool   `json:"sends,omitempty"`  // its programs can be sent over the cable (selfContained)
	Unfit  string `json:"unfit,omitempty"`  // device ids of the computers whose layer server its llama-server couldn't use
}

// ---------- which programs are used ----------

func ownLlamaDir(dataDir, release string) string { return filepath.Join(dataDir, "llama.cpp", release) }

var llamaReleaseRe = regexp.MustCompile(`^b(\d{4,8})$`)

// ownLlama is Chimera's own copy of llama.cpp and its release ("" when there's none): the one this Chimera names, else the
// newest another Chimera got, which goes on working with the other Mac's until the person gets the newer one.
func ownLlama(dataDir string) (llamaPrograms, string) {
	in := func(release string) (llamaPrograms, bool) {
		d := ownLlamaDir(dataDir, release)
		p := llamaPrograms{Server: filepath.Join(d, "llama-server"), Layers: filepath.Join(d, "ggml-rpc-server")}
		return p, isProgram(p.Server) && isProgram(p.Layers)
	}
	if p, ok := in(llamaRelease); ok {
		return p, llamaRelease
	}
	var best llamaPrograms
	release, newest := "", 0
	entries, _ := os.ReadDir(filepath.Join(dataDir, "llama.cpp"))
	for _, e := range entries {
		m := llamaReleaseRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		if n, _ := strconv.Atoi(m[1]); n > newest {
			if p, ok := in(e.Name()); ok {
				best, release, newest = p, e.Name(), n
			}
		}
	}
	return best, release
}

// withOwnLlama is the programs to use, found being the ones there without Chimera's own. What came over the cable or is in
// the folder the person picked stays in use, and Chimera's own gives the rest; it gives both when the person asked for
// that (own). Programs that only lie around here (Homebrew's, say) don't take its place.
func withOwnLlama(dataDir, picked string, own bool, found llamaPrograms) llamaPrograms {
	mine, release := ownLlama(dataDir)
	if release == "" {
		return found
	}
	if own {
		return mine
	}
	first := []string{filepath.Join(dataDir, "llama.cpp")}
	if picked != "" {
		first = append(first, picked, filepath.Join(picked, "bin"), filepath.Join(picked, "build", "bin"))
	}
	if d := filepath.Dir(found.Server); found.Server != "" && found.Layers != "" && d == filepath.Dir(found.Layers) && slices.Contains(first, d) {
		return found // both from one build
	}
	in := func(names ...string) string {
		for _, d := range first {
			for _, n := range names {
				if p := filepath.Join(d, n); isProgram(p) {
					return p
				}
			}
		}
		return ""
	}
	if p := in("llama-server"); p != "" {
		mine.Server = p
	}
	if p := in("ggml-rpc-server", "rpc-server"); p != "" {
		mine.Layers = p
	}
	return mine
}

// ownRelease is the release of Chimera's own copy a program is in ("" for any other program).
func ownRelease(dataDir, program string) string {
	d := filepath.Dir(program)
	if r := filepath.Base(d); llamaReleaseRe.MatchString(r) && d == ownLlamaDir(dataDir, r) {
		return r
	}
	return ""
}

// programsChanged has llama.cpp's programs looked for again, and the pairs' engines made again with what's there now.
func (c *CableManager) programsChanged() {
	c.mu.Lock()
	c.progsAt = time.Time{}
	c.ver++
	c.mu.Unlock()
	c.Kick()
	c.app.notify()
}

// ---------- do the two Macs' programs fit ----------

// llamaFits says whether a llama-server works with a layer server, by the versions they speak: the same first number, and
// a second no newer than its own, as llama.cpp itself checks. One that isn't known counts as fitting: the start tells.
func llamaFits(server, layers string) bool {
	parts := func(v string) (major, minor int, ok bool) {
		p := strings.Split(v, ".")
		if len(p) < 2 {
			return 0, 0, false
		}
		major, err := strconv.Atoi(p[0])
		minor, err2 := strconv.Atoi(p[1])
		return major, minor, err == nil && err2 == nil
	}
	sMajor, sMinor, ok := parts(server)
	lMajor, lMinor, ok2 := parts(layers)
	return !ok || !ok2 || sMajor == lMajor && lMinor <= sMinor
}

func programKey(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s|%d|%d", path, st.Size(), st.ModTime().UnixNano())
}

var sentAlone sync.Map // programKey → bool: whether the program runs on its own (selfContained reads the whole of its tables)

func llamaSends(pr llamaPrograms) bool {
	for _, p := range []string{pr.Server, pr.Layers} {
		if p == "" {
			continue
		}
		k := programKey(p)
		alone, ok := sentAlone.Load(k)
		if !ok {
			alone = selfContained(p)
			sentAlone.Store(k, alone)
		}
		if !alone.(bool) {
			return false
		}
	}
	return pr.Server != "" || pr.Layers != ""
}

// llamaSays is what this computer says of its llama.cpp.
func (c *CableManager) llamaSays(pr llamaPrograms) llamaHello {
	h := llamaHello{Sends: llamaSends(pr), Server: ownRelease(c.app.dataDir, pr.Server), Layers: ownRelease(c.app.dataDir, pr.Layers)}
	if cableSupported() {
		h.Gets = llamaRelease
	}
	if h.Speaks = llamaSpeaks[h.Server]; h.Speaks == "" {
		h.Speaks = llamaSpeaks[h.Layers]
	}
	server := programKey(pr.Server)
	var ids []string
	c.mu.Lock()
	for id, k := range c.unfit {
		if k == server && server != "" {
			ids = append(ids, id)
		}
	}
	c.mu.Unlock()
	slices.Sort(ids)
	h.Unfit = strings.Join(ids, " ")
	return h
}

// llamaDiffers is what makes this Mac's llama.cpp and the one at the other end the same ("" when they fit, or when nothing
// says they don't). asHost: only for a pair that would run its model here.
func (c *CableManager) llamaDiffers(theirs pairHello, asHost bool) string {
	pr := c.programs()
	mine := c.llamaSays(pr)
	speaks := func(h llamaHello, release string) string {
		if release == "" {
			return "" // not Chimera's own: nothing is known of it
		}
		return h.Speaks
	}
	t := theirs.Llama
	if pr.Server != "" && theirs.Layers && (slices.Contains(strings.Fields(mine.Unfit), theirs.ID) || !llamaFits(speaks(mine, mine.Server), speaks(t, t.Layers))) {
		return llamaWords(mine.Server == llamaRelease, t.Layers != "" && t.Layers == t.Gets, theirs)
	}
	if asHost {
		return ""
	}
	c.mu.Lock()
	lends := c.st.LendMemory
	c.mu.Unlock()
	if lends && pr.Layers != "" && theirs.Server && (slices.Contains(strings.Fields(t.Unfit), c.app.config().DeviceID) || !llamaFits(speaks(t, t.Server), speaks(mine, mine.Layers))) {
		return llamaWords(mine.Layers == llamaRelease, t.Server != "" && t.Server == t.Gets, theirs)
	}
	return ""
}

const llamaDifferent = "The two Macs have different versions of llama.cpp. "

// llamaWords says so, and what to press where: here and there say whether that Mac's own Chimera has got it the newest it
// gives already.
func llamaWords(here, there bool, theirs pairHello) string {
	switch gets := theirs.Llama.Gets; {
	case gets == "" && here:
		return llamaDifferent + "Put this Chimera on " + theirs.Name + " too, then press Get llama.cpp there."
	case gets == "":
		return llamaDifferent + "Put this Chimera on " + theirs.Name + " too, then press Get llama.cpp on both."
	case gets != llamaRelease:
		return llamaDifferent + "Put the same Chimera on both, then press Get llama.cpp on both."
	case here && !there:
		return llamaDifferent + "Press Get llama.cpp on " + theirs.Name + " too."
	case there && !here:
		return llamaDifferent + "Press Get llama.cpp here too."
	}
	return llamaDifferent + "Press Get llama.cpp on both."
}

const llamaWhere = " It's in Models → Advanced → Cable pairs."

var llamaMismatchRe = regexp.MustCompile(`(?i)rpc.*version mismatch|rpc hello exchange|rpc handshake failed`)

// heardMismatch is told what a pair's server said as it couldn't reach its helper's layers. When it's that the two don't
// speak the same version, that's kept for this llama-server and the computer at the other end until there's another one
// here or "Check again" is pressed, and what to do about it comes back ("" for any other trouble).
func (c *CableManager) heardMismatch(spec EngineSpec, line string) string {
	if spec.Pair == nil || len(spec.Command) == 0 || !llamaMismatchRe.MatchString(line) {
		return ""
	}
	theirs := pairHello{ID: spec.Pair.Peer, Name: spec.Pair.PeerName}
	if p, ok := c.peer(spec.Pair.Peer); ok {
		theirs = p.hello
	}
	c.mu.Lock()
	if c.unfit == nil {
		c.unfit = map[string]string{}
	}
	c.unfit[spec.Pair.Peer] = programKey(spec.Command[0])
	c.mu.Unlock()
	log.Printf("cable: this computer's llama.cpp and %s's don't fit: %s", theirs.Name, line)
	c.Kick()
	return llamaWords(ownRelease(c.app.dataDir, spec.Command[0]) == llamaRelease, theirs.Llama.Layers != "" && theirs.Llama.Layers == theirs.Llama.Gets, theirs) + llamaWhere
}

// llamaView adds to the page's view what each computer at the other end needs, and the words on the button that gets
// llama.cpp here: where a program is missing, or where the two Macs' don't fit.
func (c *CableManager) llamaView(v *CableView) {
	differs := false
	for i := range v.Peers {
		v.Peers[i].Differs = c.llamaDiffers(v.Peers[i].pairHello, false)
		differs = differs || v.Peers[i].Differs != ""
	}
	for _, p := range v.Pairs {
		differs = differs || strings.HasPrefix(p.View.Why, llamaDifferent)
	}
	pr := v.Programs.llamaPrograms
	missing := pr.Server == "" || pr.Layers == ""
	mine, release := ownLlama(c.app.dataDir)
	switch {
	case !cableSupported() || !missing && !differs || release == llamaRelease && pr == mine:
	case release == llamaRelease: // it's here, and something else is used
		v.Programs.Get, v.Programs.GetNote = "Get llama.cpp", "Chimera's own llama.cpp is here already: Get llama.cpp puts it in place of the one used now."
	default:
		v.Programs.Get = "Get llama.cpp (" + gbWords(llamaSize) + ")"
		v.Programs.GetNote = "Get llama.cpp brings llama.cpp's own build for Macs from GitHub (MIT licence, " + gbWords(llamaRoom) + " here) into Chimera's own folder."
		if pr.Server == "" && pr.Layers == "" {
			v.Programs.GetNote += " Press it on both Macs: they need the same version."
		}
	}
}

// ---------- getting it ----------

func llamaArchive(dataDir string) string {
	return filepath.Join(dataDir, "llama.cpp", "llama-"+llamaRelease+"-bin-macos-arm64.tar.gz")
}

// GetLlama gets llama.cpp's own build into Chimera's llama.cpp folder: only when the person asks for it here. Asked for
// with nothing missing, or because the two Macs' don't fit, it takes the place of the programs used until then.
func (c *CableManager) GetLlama() (*CableJob, error) {
	if !cableSupported() {
		return nil, errors.New("Cable pairs run between Macs with Apple silicon for now.")
	}
	pr := c.programs()
	instead := pr.Server != "" && pr.Layers != "" || c.llamaSays(pr).Unfit != ""
	for _, p := range c.Peers() {
		instead = instead || c.llamaDiffers(p.hello, false) != ""
	}
	_, release := ownLlama(c.app.dataDir)
	archive := llamaArchive(c.app.dataDir)
	if release != llamaRelease {
		need := llamaRoom + llamaSize - partSize(archive+".incomplete", llamaSize) + assetToolsMargin
		if free := freeSpace(c.app.dataDir); free > 0 && free < need {
			return nil, fmt.Errorf("llama.cpp needs about %s free on %s, and it has %s. Make some room and try again.", gbWords(need), assetWhere(), gbWords(free))
		}
	}
	j, ctx, err := c.beginJob("programs", "Getting llama.cpp from GitHub", 0)
	if err != nil {
		return nil, err
	}
	go func() {
		var err error
		if release != llamaRelease {
			err = c.installLlama(ctx, j, archive)
		}
		if err == nil {
			c.mu.Lock()
			if instead {
				c.st.OwnLlama = true
				c.saveLocked()
			}
			c.mu.Unlock()
			c.programsChanged()
		}
		c.finishJob(j, ctx, "llama.cpp is here now, in Chimera's own folder.", "", err)
	}()
	return j, nil
}

// installLlama downloads it, unpacks it out of the way, starts both its programs once, and only then puts it where
// Chimera looks for it.
func (c *CableManager) installLlama(ctx context.Context, j *CableJob, archive string) error {
	say := func(line string, done, total int64, rate float64) {
		c.mu.Lock()
		j.Line, j.Done, j.Total, j.Rate = line, done, total, rate
		c.mu.Unlock()
		c.app.notify()
	}
	dir := filepath.Dir(archive)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if !sizeIs(archive, llamaSize) || checkSum(archive, llamaSize, llamaSHA256, false) != nil {
		var prog dlProgress
		prog.reset(llamaSize)
		stop, stopped := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(stopped)
			t := time.NewTicker(500 * time.Millisecond)
			defer t.Stop()
			for {
				done, total, rate := prog.get()
				say("downloading it", done, total, rate)
				select {
				case <-stop:
					return
				case <-t.C:
				}
			}
		}()
		err := fetchChecked(ctx, githubBase+"/ggml-org/llama.cpp/releases/download/"+llamaRelease+"/"+filepath.Base(archive), archive, llamaSize, llamaSHA256, false, &prog)
		close(stop)
		<-stopped
		if err != nil {
			return fmt.Errorf("It couldn't be downloaded: %w", err)
		}
	}
	say("Unpacking it…", 0, 0, 0)
	next := filepath.Join(dir, ".next")
	if err := os.RemoveAll(next); err != nil {
		return err
	}
	defer os.RemoveAll(next)
	if err := os.MkdirAll(next, 0o755); err != nil {
		return err
	}
	if out, err := exec.CommandContext(ctx, "/usr/bin/tar", "-xzf", archive, "-C", next, "--strip-components", "1").CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("It couldn't be unpacked: %v: %s", err, lastLines(string(out), 3))
	}
	say("Starting it once to check it…", 0, 0, 0)
	if err := llamaStarts(ctx, next); err != nil {
		return err
	}
	place := ownLlamaDir(c.app.dataDir, llamaRelease)
	if err := os.RemoveAll(place); err != nil {
		return err
	}
	if err := os.Rename(next, place); err != nil {
		return err
	}
	_ = os.Remove(archive)
	c.dropOldLlamas()
	return nil
}

// llamaStarts has both of a build's programs start once and say something. The layer server has no --version.
func llamaStarts(ctx context.Context, dir string) error {
	for _, run := range [][2]string{{"llama-server", "--version"}, {"ggml-rpc-server", "--help"}} {
		prog := filepath.Join(dir, run[0])
		if !isProgram(prog) {
			return errors.New(run[0] + " isn't in what was downloaded.")
		}
		one, cancel := context.WithTimeout(ctx, llamaStartTime)
		cmd := exec.CommandContext(one, prog, run[1])
		cmd.Dir, cmd.Env = dir, engineEnv()
		out, err := cmd.CombinedOutput()
		slow := one.Err() != nil
		cancel()
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case slow:
			return errors.New("It's downloaded, but its " + run[0] + " doesn't answer here.")
		case err != nil:
			return fmt.Errorf("It's downloaded, but its %s doesn't start here (%v): %s", run[0], err, lastLines(string(out), 2))
		}
	}
	return nil
}

// dropOldLlamas removes the releases that the one in place takes the place of, unless a pair may be running with one now.
func (c *CableManager) dropOldLlamas() {
	c.mu.Lock()
	inUse := c.layers.running() || len(c.hosting) > 0
	c.mu.Unlock()
	if inUse {
		return
	}
	entries, _ := os.ReadDir(filepath.Join(c.app.dataDir, "llama.cpp"))
	for _, e := range entries {
		if r := e.Name(); r != llamaRelease && llamaReleaseRe.MatchString(r) {
			if err := os.RemoveAll(ownLlamaDir(c.app.dataDir, r)); err == nil {
				log.Printf("cable: removed an older llama.cpp of Chimera's (%s)", r)
			}
		}
	}
}

func (c *CableManager) llamaRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/cable/get-llama", func(w http.ResponseWriter, r *http.Request) {
		j, err := c.GetLlama()
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, j)
	})
}
