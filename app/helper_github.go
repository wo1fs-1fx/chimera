package main

// Hydra 1.0 from the page it's published on. A network's host hands out its own copy (helper_share.go), but
// somebody has to have it first, and a person new to Chimera knows nobody who does: for them the Models
// page's Helper row downloads it from Chimera's release on GitHub. It's two files there, since a release's
// file may be 2 GB at most, each checked by its SHA-256, and together by the digest Ollama knows the model
// by. Its template, parameters and licence are the release's Modelfile, which Chimera carries.
//
// The download is this computer's, not a window's: every window shows how far it is (HelperView.Get), and it
// goes on with none open. Stopped, by a click or because Chimera quits, it keeps what has come, and the next
// click goes on from there. So the quit question names it, and an update doesn't wait for it (workNow).

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

//go:embed helper_hydra.modelfile
var hydraModelfile string // of the release, byte for byte (TestHydrasModelfileIsTheReleases)

// hydraPart is one of the release's files that make the model.
type hydraPart struct {
	Name   string
	Size   int64
	SHA256 string
}

// hydraFiles is where Hydra 1.0 is on GitHub, and what it has to be.
type hydraFiles struct {
	Path   string // the folder of its files there
	Parts  []hydraPart
	Digest string // of the parts joined
}

// hydraRelease is the one there is (tests have a small one of their own).
var hydraRelease = hydraFiles{
	Path: "/wo1fs-1fx/chimera/releases/download/v0.7.0/",
	Parts: []hydraPart{
		{"hydra-1.0-q5_k_m.gguf.part-aa", 1572864000, "ee6dffbb6e443300901d128b21c95b2d9ef40fc6f67def2cc446d582e22f381e"},
		{"hydra-1.0-q5_k_m.gguf.part-ab", 1316648416, "e1fafa5848b296fbf9172b7a3bb07425da12240749eb8e2a6fd69c30341c70a5"},
	},
	Digest: "sha256:d2e366efe862ddea799db18e042add7162af388f48dfd7d7723d37e7c2e4fe81",
}

func (h hydraFiles) size() (n int64) {
	for _, p := range h.Parts {
		n += p.Size
	}
	return n
}

// have is how much of it a folder holds: whole parts, and what has come of the one being fetched.
func (h hydraFiles) have(dir string) (n int64) {
	for _, p := range h.Parts {
		f := filepath.Join(dir, p.Name)
		if sizeIs(f, p.Size) {
			n += p.Size
		} else {
			n += partSize(f+".incomplete", p.Size)
		}
	}
	return n
}

// drop removes what a folder holds of it, and the folder with it.
func (h hydraFiles) drop(dir string) {
	for _, p := range h.Parts {
		_ = os.Remove(filepath.Join(dir, p.Name))
		_ = os.Remove(filepath.Join(dir, p.Name+".incomplete"))
	}
	_ = os.Remove(dir)
}

func (a *App) hydraDir() string { return filepath.Join(a.dataDir, "hydra") }

// hydraOffer is the published Hydra 1.0 as a host's offer is: what Ollama needs to make it.
func hydraOffer() HelperOffer {
	off := readModelfile(hydraModelfile)
	off.Model, off.Size, off.Digest = helperModel, hydraRelease.size(), hydraRelease.Digest
	return off
}

// readModelfile reads a Modelfile's template, parameters, licence and system words. A line is a word and its
// value; a value in three quotes goes on over the lines after it.
func readModelfile(s string) HelperOffer {
	var off HelperOffer
	var params []string
	for s != "" {
		line, rest, _ := strings.Cut(s, "\n")
		word, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, `"""`) {
			_, value, _ = strings.Cut(s, `"""`)
			value, rest, _ = strings.Cut(value, `"""`)
			_, rest, _ = strings.Cut(rest, "\n")
		}
		switch strings.ToUpper(word) {
		case "TEMPLATE":
			off.Template = value
		case "LICENSE":
			off.License = value
		case "SYSTEM":
			off.System = value
		case "PARAMETER":
			params = append(params, value)
		}
		s = rest
	}
	off.Parameters = parseOllamaParameters(strings.Join(params, "\n"))
	return off
}

// ---------- the room it takes ----------

// hydraSpare is room it leaves free besides.
const hydraSpare = 1_000_000_000

// hydraNeeds is the room it takes while it's set up: what's still to come, and the whole of it again where
// Ollama here keeps its models. What came goes once the model is made. short says when there's less.
func (a *App) hydraNeeds() (need int64, short error) {
	dir, all := a.hydraDir(), hydraRelease.size()
	here, store := all-hydraRelease.have(dir), ""
	if s := storeDirs(); len(s) > 0 && !sameDrive(dir, s[0]) {
		store = s[0]
	} else {
		here += all
	}
	room := func(at string, n int64) error {
		if free := freeSpace(nearestThere(at)); free > 0 && free < n {
			return fmt.Errorf("Hydra 1.0 needs about %s free while it's set up, and there's %s. Make some room and try again.", gbWords(n), gbWords(free))
		}
		return nil
	}
	if store == "" {
		return here + hydraSpare, room(dir, here+hydraSpare)
	}
	short = room(dir, here+hydraSpare)
	if short == nil {
		short = room(store, all+hydraSpare)
	}
	return here + all + hydraSpare, short
}

// ---------- getting it ----------

// hydraGet is one download of it, under way or over.
type hydraGet struct {
	state  string // running, stopped, failed
	doing  string // running: ollama (it's being started), download, setup
	why    string // failed
	prog   dlProgress
	cancel context.CancelFunc
}

// HelperGet is what the Models page shows of it, while the model isn't here.
type HelperGet struct {
	State  string  `json:"state,omitempty"` // running, stopped, failed; "": not begun since Chimera started
	Doing  string  `json:"doing,omitempty"`
	Error  string  `json:"error,omitempty"`
	Done   int64   `json:"done,omitempty"` // bytes here, an earlier try's too
	Total  int64   `json:"total"`
	Rate   float64 `json:"rate,omitempty"` // bytes a second, lately
	NeedGB float64 `json:"need_gb"`        // the room it takes while it's set up
	Try    int     `json:"try,omitempty"`  // which one since Chimera started: one that ends at once as the one before did is news too
}

func (a *App) helperGetView() *HelperGet {
	s := &a.helper
	s.mu.Lock()
	g := s.get
	v := HelperGet{Total: hydraRelease.size()}
	if g != nil {
		v.State, v.Error, v.Try = g.state, g.why, s.tries
	}
	if v.State == "running" {
		v.Doing = g.doing
	}
	s.mu.Unlock()
	if v.Doing == "download" {
		v.Done, _, v.Rate = g.prog.get()
	} else {
		v.Done = hydraRelease.have(a.hydraDir())
	}
	need, _ := a.hydraNeeds()
	v.NeedGB = round1(float64(need) / 1e9)
	return &v
}

// getHydra begins its download, or goes on with one that was stopped.
func (a *App) getHydra() error {
	for _, m := range a.ollama.Offered() {
		if normModel(m.Name) == helperModel {
			return errors.New("Hydra 1.0 is on this computer already.")
		}
	}
	if _, err := a.hydraNeeds(); err != nil {
		return err
	}
	s := &a.helper
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.installing || s.get != nil && s.get.state == "running" {
		return errors.New("Hydra 1.0 is already being set up on this computer.")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.get = &hydraGet{state: "running", doing: "ollama", cancel: cancel}
	s.tries++
	go a.runHydraGet(ctx, s.get)
	return nil
}

// stopHydra stops it: what has come is kept. false when it isn't running.
func (a *App) stopHydra() bool {
	s := &a.helper
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.get == nil || s.get.state != "running" {
		return false
	}
	s.get.cancel()
	return true
}

func (a *App) runHydraGet(ctx context.Context, g *hydraGet) {
	defer g.cancel()
	a.notify()
	told := make(chan struct{})
	go func() { // the pages' figures, while it runs
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				a.notifyPages()
			case <-told:
				return
			}
		}
	}()
	err := a.fetchHydra(ctx, g)
	close(told)
	s := &a.helper
	s.mu.Lock()
	switch {
	case err == nil:
		s.get = nil
	case ctx.Err() != nil:
		g.state = "stopped"
		log.Printf("helper: getting %s was stopped; what has come is kept", helperModel)
	default:
		g.state, g.why = "failed", hydraWords(err)
		log.Printf("helper: getting %s: %v", helperModel, err)
	}
	s.mu.Unlock()
	a.notify()
}

func (a *App) hydraDoing(g *hydraGet, what string) {
	a.helper.mu.Lock()
	g.doing = what
	a.helper.mu.Unlock()
	a.notifyPages()
}

// fetchHydra downloads what isn't here yet and has Ollama make the model.
func (a *App) fetchHydra(ctx context.Context, g *hydraGet) error {
	off, dir := hydraOffer(), a.hydraDir()
	// First of all an Ollama to put it into: a computer that can't have one needn't download it.
	oc, have, err := a.hydraOllama(ctx, off)
	if err != nil {
		return err
	}
	if !have {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		g.prog.reset(off.Size)
		a.hydraDoing(g, "download")
		for _, p := range hydraRelease.Parts {
			if err := fetchHydraPart(ctx, dir, p, &g.prog); err != nil {
				return err
			}
		}
	}
	a.hydraDoing(g, "setup")
	if !have { // the download took its time: Ollama may have been stopped meanwhile
		if oc, have, err = a.hydraOllama(ctx, off); err != nil {
			return err
		}
	}
	if !have {
		if err := pushHydra(ctx, oc, dir, off); err != nil {
			return err
		}
	}
	if err := a.makeHelper(ctx, oc, off, nil); err != nil {
		return ofOllama(err)
	}
	a.ollama.check() // it's in the list before the page hears that this is over
	return nil
}

// hydraOllama is an Ollama that answers here, and whether it has the model's file already. On a PC that has none
// yet, Ollama's own download comes first and this waits for it.
func (a *App) hydraOllama(ctx context.Context, off HelperOffer) (oc *OllamaClient, have bool, err error) {
	for {
		err := a.ollama.wake(ctx)
		if err == nil {
			break
		}
		if !errors.As(err, new(stillGetting)) {
			return nil, false, errors.New(offWords(err, "Ollama isn't running on this computer."))
		}
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	oc = a.ollama.Client()
	have, err = oc.HasBlob(ctx, off.Digest)
	return oc, have, ofOllama(err)
}

// fetchHydraFile tries for a file for a while (six times in about half a minute, when nothing answers). Tests
// stand in one whose line is bad.
var fetchHydraFile = fetchChecked

// fetchHydraPart fetches one of its files, unless it's here whole. A line that breaks now and then doesn't end
// it: only tries that brought nothing at all do.
func fetchHydraPart(ctx context.Context, dir string, p hydraPart, prog *dlProgress) error {
	dst := filepath.Join(dir, p.Name)
	if sizeIs(dst, p.Size) { // checked before it got its name
		prog.add(p.Size)
		return nil
	}
	part := dst + ".incomplete"
	for {
		had := partSize(part, p.Size)
		err := fetchHydraFile(ctx, githubBase+hydraRelease.Path+p.Name, dst, p.Size, p.SHA256, false, prog)
		if err == nil || ctx.Err() != nil || errors.Is(err, syscall.ENOSPC) {
			return err
		}
		var bad errBadDownload
		switch {
		case errors.As(err, &bad) && !fileExists(part):
			return errBadDownload{"What came isn't Hydra 1.0 as it was published, so it was thrown away. Try again."}
		case errors.As(err, &bad):
			return errBadDownload{"GitHub didn't give it: " + sentence(bad.msg)}
		}
		has := partSize(part, p.Size)
		if has <= had {
			return err
		}
		prog.add(-has) // the next try counts what it finds here
	}
}

// pushHydra gives Ollama the parts as the one file they make.
func pushHydra(ctx context.Context, oc *OllamaClient, dir string, off HelperOffer) error {
	var parts []io.Reader
	var files []*os.File
	shut := func() {
		for _, f := range files {
			f.Close()
		}
	}
	defer shut()
	for _, p := range hydraRelease.Parts {
		f, err := os.Open(filepath.Join(dir, p.Name))
		if err != nil {
			return err
		}
		files, parts = append(files, f), append(parts, f)
	}
	sum := &hashReader{r: io.MultiReader(parts...), h: sha256.New(), left: off.Size}
	err := oc.PushBlob(ctx, off.Digest, sum, off.Size)
	if got, whole := sum.sum.Load().(string); whole && "sha256:"+got != off.Digest {
		shut() // Windows removes no open file
		hydraRelease.drop(dir)
		return errBadDownload{"Its two files don't make Hydra 1.0 as it was published, so they were thrown away. Try again."}
	}
	return ofOllama(err)
}

// hashReader hashes what's read through it. The request that reads it may still do so after it has its answer
// (Ollama can give one early), so only sum is for anybody else: there once all of it was read.
type hashReader struct {
	r    io.Reader
	h    hash.Hash
	left int64
	sum  atomic.Value
}

func (r *hashReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.h.Write(p[:n])
	if r.left -= int64(n); n > 0 && r.left == 0 {
		r.sum.Store(hex.EncodeToString(r.h.Sum(nil)))
	}
	return n, err
}

// errOllamaSaid is an error in what Ollama did, not in the download.
type errOllamaSaid struct{ err error }

func (e errOllamaSaid) Error() string { return "Ollama couldn't take it in: " + e.err.Error() }
func (e errOllamaSaid) Unwrap() error { return e.err }

func ofOllama(err error) error {
	if err == nil {
		return nil
	}
	return errOllamaSaid{err}
}

// hydraWords is why it ended, for the Models page.
func hydraWords(err error) string {
	var bad errBadDownload
	var ne net.Error
	noWay := errors.As(err, new(*url.Error)) || errors.As(err, new(*net.OpError)) || errors.Is(err, io.ErrUnexpectedEOF) // (net.Error would be a permission denied, too)
	switch {
	case errors.As(err, &bad):
		return bad.msg
	case errors.As(err, new(errOllamaSaid)):
		if errors.As(err, &ne) || errors.Is(err, io.ErrUnexpectedEOF) { // it said nothing: it went away
			return "Ollama stopped while it was taking it in. Try again once Ollama runs: what was downloaded is still here."
		}
	case errors.Is(err, syscall.ENOSPC):
		return "The disk is full. Make some room and try again: it goes on from what it has."
	case noWay:
		return "GitHub can't be reached from this computer now. Try again once it's on the internet: it goes on from what it has."
	}
	return sentence(err.Error())
}

// goesOnLater is what stops with Chimera and goes on from there another time. The quit question names it like
// the rest; an update doesn't wait for it, since nothing is lost.
func (a *App) goesOnLater() (out []workItem) {
	coming := func(name string) {
		out = append(out, workItem{What: name + " is being downloaded (what has come is kept for next time)"})
	}
	a.helper.mu.Lock()
	hydra := a.helper.get != nil && a.helper.get.state == "running"
	a.helper.mu.Unlock()
	if hydra {
		coming("Hydra 1.0")
	}
	if name := a.bigs.coming(); name != "" {
		coming(name)
	}
	return out
}

func (a *App) hydraRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/helper/get", func(w http.ResponseWriter, r *http.Request) {
		if err := a.getHydra(); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/helper/stop", func(w http.ResponseWriter, r *http.Request) {
		if !a.stopHydra() {
			writeErr(w, 409, "Hydra 1.0 isn't being downloaded now.")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
