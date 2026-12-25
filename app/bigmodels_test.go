package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// fakeSSD stands in for InferSSD (ssd_program.go): its engine is these tests' own server, under a name that begins as
// InferSSD's programs' do.
type fakeSSD struct {
	bin, log string

	mu       sync.Mutex
	why      string
	measured []string      // the files it measured for
	takes    time.Duration // how long a measuring takes
	lingers  time.Duration // and how long it takes to end once it's told to
	fails    error         // and what comes of it
	tried    int
	speed    float64 // what it has measured, in GB a second (0: nothing yet)
	late     int     // so many times it's asked for that before it knows: it looks it up first
	forgot   []string
	forgets  func()                    // what else happens as it forgets one
	facts    map[string]ssdFacts       // by a file's name
	every    func(ggufLayout) ssdFacts // of any other file, from what it holds
	told     ssdModel                  // the model it was last asked an engine for
}

func newFakeSSD(t *testing.T, dir string) *fakeSSD {
	t.Helper()
	s := &fakeSSD{bin: filepath.Join(dir, "inferssd-stand-in"), log: filepath.Join(dir, "requests.jsonl"), facts: map[string]ssdFacts{}}
	if err := os.Symlink(os.Args[0], s.bin); err != nil {
		t.Skip("no links here: ", err)
	}
	return s
}

func (s *fakeSSD) WhyNot() string { s.mu.Lock(); defer s.mu.Unlock(); return s.why }

func (s *fakeSSD) Ready(ctx context.Context, say func(string)) error { return ctx.Err() }

func (s *fakeSSD) Facts(_ context.Context, first string) (ssdFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if parts, err := modelParts(first); err != nil {
		return ssdFacts{}, err
	} else if _, err := readGGUFFile(parts[len(parts)-1]); err != nil { // all of it is there to be read, as big as it says
		return ssdFacts{}, err
	}
	if f, ok := s.facts[filepath.Base(first)]; ok {
		return f, nil
	}
	if l, _, err := readGGUFModel(first); s.every != nil && err == nil {
		return s.every(l), nil
	}
	return ssdFacts{}, errors.New("InferSSD doesn't know this kind of model yet (made-up).")
}

func (s *fakeSSD) Measure(ctx context.Context, first string, say func(string)) error {
	s.mu.Lock()
	s.tried++
	takes, fails, lingers := s.takes, s.fails, s.lingers
	s.mu.Unlock()
	if err := cmp.Or(rest(ctx, takes), fails); err != nil {
		time.Sleep(lingers)
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.measured, s.speed = append(s.measured, first), 7
	return nil
}

func (s *fakeSSD) DriveSpeed(string) float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.late--; s.late >= 0 {
		return 0
	}
	return s.speed
}

func (s *fakeSSD) Forget(first string) {
	if s.forgets != nil {
		s.forgets()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgot = append(s.forgot, first)
}

func (s *fakeSSD) Spec(m ssdModel) EngineSpec {
	s.mu.Lock()
	s.told = m
	s.mu.Unlock()
	return EngineSpec{ID: m.ID, Name: m.Name, Port: m.Port, Context: m.Context, MaxTokens: m.MaxTokens, ModelPaths: []string{m.First}, Vision: m.Vision,
		Command:  []string{s.bin, "-test.run=^TestFakeEngineServer$", "--", "fake-engine", "{port}", s.log},
		Thinking: m.Thinking, DefaultThinking: m.DefaultThinking, ThinkingOff: m.ThinkingOff, StartSeconds: 30}
}

// quickBig makes the waits of getting a model those of a test.
func quickBig(t *testing.T) {
	smallBigDownloads(t)
	begin, look, settle, glance, port := bigBegin, bigLookOut, bigSettle, bigGlance, bigFirstPort
	bigBegin, bigLookOut, bigSettle, bigGlance, bigFirstPort = time.Millisecond, 20*time.Millisecond, 20*time.Millisecond, 10*time.Millisecond, min(freePort(t), 65_000) // (each model has the next free one after it)
	backup, drives := noBackup, bigDrives
	noBackup = func(string) {}
	bigDrives = func(context.Context, *DriveManager) []bigPlace { return nil } // never this computer's real ones
	t.Cleanup(func() {
		bigBegin, bigLookOut, bigSettle, bigGlance, bigFirstPort, noBackup, bigDrives = begin, look, settle, glance, port, backup, drives
	})
}

// offerOf is a made-up model of the list, whose files are on the stand-in page.
func (h *bigHub) offerOf(id, name string, seed uint64, sizes ...int) bigOffer {
	b := bigBuild{Build: "one", bigTraits: bigTraits{ParamsB: 35, Context: 262144, KVKB: 20, Thinking: []string{"off", "low", "high"}, Start: "low",
		Experts: 256, Uses: 8, AlwaysGB: 2, ExpertsGB: 12, TablesGB: 1}}
	for i, n := range sizes {
		file := fmt.Sprintf("Q4/%s-%05d-of-%05d.gguf", id, i+1, len(sizes)-1)
		if i == len(sizes)-1 {
			file = "mmproj-" + id + ".gguf"
		}
		f := h.add("acme/"+id, file, n, seed+uint64(i))
		if i == len(sizes)-1 {
			f.Role = "projector"
		}
		b.Files = append(b.Files, f)
	}
	return bigOffer{ID: id, Name: name, Released: "2026-12-01", Same: []string{lettersOf(name)}, About: "Made up.", Licence: "Apache 2.0", Builds: []bigBuild{b}}
}

func theseOffers(t *testing.T, offers ...bigOffer) {
	was := bigOffers
	bigOffers = func() []bigOffer { return offers }
	t.Cleanup(func() { bigOffers = was })
}

// bigApp is an app on a made-up Mac with 24 GB of memory and a stand-in InferSSD, whose downloads may begin.
func bigApp(t *testing.T, dir string, ssd *fakeSSD) *App {
	t.Helper()
	a := NewApp(dir, 0, 0, "http://127.0.0.1:1")
	a.sys = SysInfo{OS: "macOS", OSVersion: "26.2", Chip: "Apple M4 Pro", Arch: "arm64", RAMGB: 24}
	a.ssd = ssd
	t.Cleanup(func() { a.bigs.StopAll(); a.engines.StopAll() })
	a.bigs.Start()
	return a
}

func bigRow(a *App, id string) BigRow {
	for _, r := range a.bigs.Rows() {
		if r.ID == id {
			return r
		}
	}
	return BigRow{}
}

// bigUntil waits until a model's row is as wanted.
func bigUntil(t *testing.T, a *App, id, what string, ok func(BigRow) bool) BigRow {
	t.Helper()
	var r BigRow
	for end := time.Now().Add(bigTestMost); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if r = bigRow(a, id); ok(r) {
			return r
		}
	}
	t.Fatalf("%s isn't %s: %+v", id, what, r)
	return r
}

func isState(state string) func(BigRow) bool { return func(r BigRow) bool { return r.State == state } }

// hasAll checks that a model's files are all in a folder, and nothing else is.
func hasAll(t *testing.T, h *bigHub, o bigOffer, dir string) {
	t.Helper()
	var names []string
	for _, f := range o.Builds[0].Files {
		names = append(names, f.SaveAs)
		if got, err := os.ReadFile(filepath.Join(dir, f.SaveAs)); err != nil || !bytes.Equal(got, h.bytesOf(f)) {
			t.Errorf("%s isn't what the page has (%d bytes, %v)", f.SaveAs, len(got), err)
		}
	}
	slices.Sort(names)
	if got := inFolder(t, dir); !slices.Equal(got, names) {
		t.Errorf("%s holds %q, want %q", dir, got, names)
	}
}

func inFolder(t *testing.T, dir string) (names []string) {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, e := range list {
		if !strings.HasPrefix(e.Name(), "._") { // macOS puts one beside every file on a drive in exFAT
			names = append(names, e.Name())
		}
	}
	return names
}

// One click: its files come side by side into Chimera's folder, it's measured for, and it's an engine like any other,
// which answers a chat. engines.json isn't touched.
func TestOneClickGetsABigModel(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	o := h.offerOf("made-up-35b", "Made Up 35B", 20, 700_000, 400_000, 90_000)
	theseOffers(t, o)
	own := []byte(`[{"id":"mine","name":"Mine","command":["/nowhere/run"],"port":8080,"model_paths":["/nowhere/mine.gguf"]}]` + "\n")
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), own, 0o644); err != nil {
		t.Fatal(err)
	}
	kept, held := make(chan string, 9), make(chan struct{})
	noBackup = func(d string) { kept <- d; <-held } // macOS takes its time over this just after a restart
	defer close(held)
	ssd := newFakeSSD(t, t.TempDir())
	a := bigApp(t, dir, ssd)
	if v := a.bigs.View(); v.WhyNot != "" || len(v.Cards) != 1 || v.Cards[0].Here != "" || v.Cards[0].Fit != "comfortable" || v.Cards[0].Bytes != 1_190_000 ||
		v.Cards[0].About != "Made up. Takes 1 MB on your drive and up to 12 GB of memory while it runs, and writes about 37 words a second here." {
		t.Errorf("its card: %+v", v)
	}
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	r := bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	folder := filepath.Join(dir, "models", "Made Up 35B")
	hasAll(t, h, o, folder)
	if !r.Engine || r.Bytes != 1_190_000 || r.Offer != "made-up-35b" || r.Drive != "" {
		t.Errorf("its row: %+v", r)
	}
	if len(ssd.measured) != 1 || ssd.measured[0] != filepath.Join(folder, "made-up-35b-00001-of-00002.gguf") {
		t.Errorf("measured for %q", ssd.measured)
	}
	if d := <-kept; d != filepath.Join(dir, "models") || len(kept) > 0 {
		t.Errorf("kept out of the backups: %s and %d more", d, len(kept))
	}
	spec, ok := a.engines.Spec("made-up-35b")
	if !ok || !spec.Installed || spec.Port < bigFirstPort || spec.Context != 32768 || spec.MaxContext != 131072 || spec.ParamsB != 35 || spec.DefaultThinking != "low" ||
		spec.Vision != filepath.Join(folder, "mmproj-made-up-35b.gguf") || !spec.Grows {
		t.Fatalf("its engine: %+v", spec)
	}
	if want := (ssdModel{ID: "made-up-35b", Name: "Made Up 35B", First: filepath.Join(folder, "made-up-35b-00001-of-00002.gguf"), Vision: spec.Vision, Port: spec.Port,
		Context: 32768, MaxContext: 131072, MaxTokens: 16384, Thinking: []string{"off", "low", "high"}, DefaultThinking: "low", ChatToken: 20000}); !reflect.DeepEqual(ssd.told, want) {
		t.Errorf("InferSSD is told %+v, want %+v", ssd.told, want)
	}
	if f := a.engines.Run(context.Background(), "made-up-35b", []ChatMessage{{Role: "user", Content: "hi"}}, "low", func(genEvent) {}); f.Type != "done" {
		t.Fatalf("its first reply: %+v", f)
	}
	if v := a.engines.Views(); len(v) != 2 || v[0].ID != "mine" || v[1].Name != "Made Up 35B" || v[1].Status != "ready" {
		t.Errorf("the engines: %+v", v)
	}
	a.perf.Record(enginePrefix+"made-up-35b", ChatStats{EvalCount: 200, EvalDuration: 10e9})
	if v := a.bigs.View().Cards[0]; !strings.HasSuffix(v.About, "Here it has written about 15 words a second so far.") {
		t.Errorf("after its first reply: %s", v.About)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "engines.json")); err != nil || !bytes.Equal(b, own) {
		t.Errorf("engines.json was touched: %s (%v)", b, err)
	}
	// It's there again when Chimera is, with nothing asked for.
	a.engines.StopAll()
	h.asked = nil
	again := bigApp(t, dir, ssd)
	time.Sleep(50 * time.Millisecond)
	if s, ok := again.engines.Spec("made-up-35b"); !ok || s.Port != spec.Port || len(h.asked) != 0 {
		t.Errorf("after a restart: %v, %+v, asked for %q", ok, s, h.asked)
	}
}

// What's written down of them may be damaged, or changed by hand: what makes no sense is left out, above all names that lead
// out of a model's folder, and a file that can't be read at all is put aside. A second click at the same moment adds nothing.
func TestBigModelsWrittenDownBadly(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	theseOffers(t, h.offerOf("first-1b", "First 1B", 90, 300_000, 90_000))
	good := `{"id":"good-1b","name":"Good 1B","dir":"/data/Good 1B","files":[{"path":"a.gguf","size":5,"save_as":"a.gguf"}],"state":"stopped","asked":"2026-12-01T00:00:00Z"}`
	list := []string{"null", good, good}
	for i, c := range [][2]string{{`"id":"good-1b"`, `"id":"../x"`}, {`"name":"Good 1B"`, `"name":""`}, {`"dir":"/data/Good 1B"`, `"dir":"data"`}, {`"save_as":"a.gguf"`, `"save_as":"../../a.gguf"`},
		{`"save_as":"a.gguf"`, `"save_as":"a.sh"`}, {`"size":5`, `"size":0`}, {`"state":"stopped"`, `"state":"odd"`}, {`[{"path":"a.gguf","size":5,"save_as":"a.gguf"}]`, `[]`}} {
		bad := strings.Replace(good, c[0], c[1], 1)
		if bad == good {
			t.Fatal(c[0])
		}
		list = append(list, strings.Replace(bad, `"id":"good-1b"`, fmt.Sprintf(`"id":"bad-%d"`, i), 1))
	}
	note := filepath.Join(dir, "big-models.json")
	if err := os.WriteFile(note, []byte(`{"models":[`+strings.Join(list, ",")+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	if rows := a.bigs.Rows(); len(rows) != 1 || rows[0].ID != "good-1b" {
		t.Errorf("%+v", rows)
	}
	x, _ := a.bigs.planned("first-1b")
	y, _ := a.bigs.planned("first-1b")
	if err := errors.Join(a.bigs.add(x, ""), a.bigs.add(y, "")); err != nil || len(a.bigs.Rows()) != 2 {
		t.Errorf("two clicks at once: %v, %+v", err, a.bigs.Rows())
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	a.bigs.StopAll()
	if err := os.WriteFile(note, []byte(`{"models":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	if rows := bigApp(t, dir, newFakeSSD(t, t.TempDir())).bigs.Rows(); len(rows) != 0 {
		t.Errorf("%+v", rows)
	}
	if b, err := os.ReadFile(note + ".unreadable"); err != nil || string(b) != `{"models":[` {
		t.Errorf("put aside: %q, %v", b, err)
	}
}

// asACrashLeaves copies a data folder that's in use: what's written down first and the rest after, since a drive has
// everything before it's written down.
func asACrashLeaves(t *testing.T, dir string) string {
	t.Helper()
	to := t.TempDir()
	for _, notes := range []bool{true, false} {
		if err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) || strings.HasSuffix(p, ".tmp") { // just being written
				return nil
			}
			note := strings.HasSuffix(p, ".incomplete")
			if err != nil || !e.IsDir() && !(notes && note) && strings.HasSuffix(p, ".json") != notes {
				return err
			}
			rel, _ := filepath.Rel(dir, p)
			if e.IsDir() {
				return os.MkdirAll(filepath.Join(to, rel), 0o755)
			}
			if notes && note { // by its name: a list of the folder may lack a file that's just being replaced
				p, rel = p+".json", rel+".json"
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(to, rel), b, 0o644)
		}); err != nil {
			t.Fatal(err)
		}
	}
	return to
}

// Quit in the middle, Chimera goes on from there when it's back; cut off without a word, too.
func TestABigDownloadGoesOnAfterARestart(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	o := h.offerOf("made-up-35b", "Made Up 35B", 30, 3_000_000, 500_000, 90_000)
	theseOffers(t, o)
	h.hold.Store(2_000_000)
	ssd := newFakeSSD(t, t.TempDir())
	a := bigApp(t, dir, ssd)
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "a third here, and written down", func(BigRow) bool { return a.bigs.find("made-up-35b").onDisk() > 1_200_000 })
	if w := a.workNow().words(); !slices.Equal(w, []string{"Made Up 35B is being downloaded (what has come is kept for next time)"}) || len(a.inTheWay()) != 0 {
		t.Errorf("the quit question names it, and no update waits for it: %q, %+v", w, a.inTheWay())
	}
	// Its folder as a crash would leave it, with the download still going.
	crashed := asACrashLeaves(t, dir)
	began := time.Now()
	a.bigs.StopAll()
	if took := time.Since(began); took >= bigQuit {
		t.Errorf("quitting took %s", took)
	}
	if words := a.inTheWay(); len(words) != 0 {
		t.Errorf("a download is in the way of quitting: %+v", words)
	}
	var s bigSaved
	raw, _ := os.ReadFile(filepath.Join(dir, "big-models.json"))
	if err := json.Unmarshal(raw, &s); err != nil || len(s.Models) != 1 || s.Models[0].State != bigGetting || s.Models[0].Have < 1_000_000 {
		t.Fatalf("written down: %s", raw)
	}
	had := s.Models[0].Have
	if r := bigRow(a, "made-up-35b"); r.State != "waiting" || r.Done != had {
		t.Errorf("after quitting: %+v", r)
	}
	h.hold.Store(0)
	h.anew()
	bigUntil(t, bigApp(t, dir, ssd), "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, filepath.Join(dir, "models", "Made Up 35B"))
	if sent := h.sent.Load(); sent > 3_590_000-had/2 {
		t.Errorf("%d bytes were sent for the %d that were missing", sent, 3_590_000-had)
	}
	h.anew()
	// The folder a model is in is written down whole: the copy of it goes on in the copy.
	raw, _ = os.ReadFile(filepath.Join(crashed, "big-models.json"))
	if err := os.WriteFile(filepath.Join(crashed, "big-models.json"), bytes.ReplaceAll(raw, []byte(dir), []byte(crashed)), 0o600); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, bigApp(t, crashed, ssd), "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, filepath.Join(crashed, "models", "Made Up 35B"))
	if sent := h.sent.Load(); sent > 3_590_000-1_200_000/2 {
		t.Errorf("after a crash %d bytes were sent of 3,590,000", sent)
	}
}

// Two at once come one after the other, in the order they were asked for. Stop keeps what came, and lets the next one go.
func TestBigModelsComeOneAfterTheOther(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	first, second := h.offerOf("first-1b", "First 1B", 40, 2_000_000, 90_000), h.offerOf("second-2b", "Second 2B", 50, 600_000, 90_000)
	theseOffers(t, first, second)
	h.hold.Store(1_200_000)
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	for _, id := range []string{"first-1b", "second-2b", "first-1b"} { // the third is a second click
		if err := a.bigs.Download(id, ""); err != nil {
			t.Fatal(err)
		}
	}
	bigUntil(t, a, "first-1b", "on its way", func(r BigRow) bool { return r.State == "getting" && r.Done > 900_000 })
	if r := bigRow(a, "second-2b"); r.State != "waiting" || r.After != "First 1B" {
		t.Errorf("the second one: %+v", r)
	}
	a.bigs.StopGetting("first-1b")
	r := bigRow(a, "first-1b")
	if r.State != "stopped" || r.Done < 900_000 || r.Done >= r.Bytes {
		t.Fatalf("stopped: %+v", r)
	}
	h.hold.Store(0)
	bigUntil(t, a, "second-2b", "ready", isState("ready"))
	if r2 := bigRow(a, "first-1b"); !reflect.DeepEqual(r2, r) {
		t.Errorf("one that was stopped went on: %+v", r2)
	}
	h.anew()
	if err := a.bigs.Download("first-1b", ""); err != nil { // Go on
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	hasAll(t, h, first, filepath.Join(dir, "models", "First 1B"))
	if h.sent.Load() > r.Bytes-r.Done/2 {
		t.Errorf("%d bytes sent for the %d that were missing", h.sent.Load(), r.Bytes-r.Done)
	}
	// Two engines, each with a port of its own; InferSSD runs one model at a time, so the one that's idle makes way.
	x, _ := a.engines.Spec("first-1b")
	y, _ := a.engines.Spec("second-2b")
	if x.Port == y.Port || familyKey(x) == familyKey(y) {
		t.Errorf("the two share a port or a name: %d %q, %d %q", x.Port, familyKey(x), y.Port, familyKey(y))
	}
	for _, id := range []string{"first-1b", "second-2b", "first-1b"} {
		if f := a.engines.Run(context.Background(), id, []ChatMessage{{Role: "user", Content: "hi"}}, "low", func(genEvent) {}); f.Type != "done" {
			t.Fatalf("%s: %+v", id, f)
		}
		other := map[string]string{"first-1b": "second-2b", "second-2b": "first-1b"}[id]
		if s, _ := a.engines.StatusOf(other); s != "stopped" {
			t.Errorf("beside %s, %s is %s", id, other, s)
		}
	}
}

// What came out wrong is fetched once more; wrong twice, the person is told, and Go on fetches it again.
func TestABigModelsWrongFileIsFetchedAgain(t *testing.T) {
	quickBig(t)
	countEveryByte()
	h, dir := newBigHub(t), t.TempDir()
	o := h.offerOf("made-up-35b", "Made Up 35B", 60, 300_000, 200_000, 90_000)
	theseOffers(t, o)
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	h.wrong.Store(1)
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, filepath.Join(dir, "models", "Made Up 35B"))
	if again := h.sent.Load() - 590_000; again < 90_000 || again > 300_100 { // the one file, not all three
		t.Errorf("%d bytes were fetched again", again)
	}
	if _, err := a.bigs.Remove("made-up-35b"); err != nil {
		t.Fatal(err)
	}
	h.wrong.Store(1 << 20)
	h.anew()
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	r := bigUntil(t, a, "made-up-35b", "failed", isState("failed"))
	if sent := h.sent.Load(); sent > 2*590_000+10 {
		t.Errorf("it was fetched more often than twice: %d bytes", sent)
	}
	if r.Say != "A part of it came out wrong twice. Press Go on to fetch that part again. If it happens once more, try another drive." {
		t.Errorf("wrong twice: %q", r.Say)
	}
	h.wrong.Store(0)
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, filepath.Join(dir, "models", "Made Up 35B"))
}

// Nothing is left beside a file that was checked: no note of one that's right, and nothing at all of one that isn't.
func TestWhatTheCheckLeaves(t *testing.T) {
	quickBig(t)
	h := newBigHub(t)
	theseOffers(t, h.offerOf("made-up-35b", "Made Up 35B", 65, 300_000, 90_000))
	a := bigApp(t, t.TempDir(), newFakeSSD(t, t.TempDir()))
	m, err := a.bigs.planned("made-up-35b")
	if err != nil {
		t.Fatal(err)
	}
	m.State, m.Dir, m.Made = bigStopped, t.TempDir(), true
	for i, f := range m.Files {
		b := bytes.Clone(h.bytesOf(f.bigFileSpec))
		b[7] ^= byte(i) // the second one has a wrong bit
		part := bigPartName(m.path(f))
		said, _ := json.Marshal(bigPartFile{Size: f.Size, SHA256: f.SHA256, Missing: spans{}})
		if err := errors.Join(os.WriteFile(part, b, 0o644), os.WriteFile(part+".json", said, 0o644), os.WriteFile(part+".json.tmp", said, 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	a.bigs.mu.Lock()
	a.bigs.models = append(a.bigs.models, m)
	a.bigs.mu.Unlock()
	if wrong, err := a.bigs.checkAll(context.Background(), &bigRun{id: m.ID}); !wrong || err != nil {
		t.Errorf("wrong: %t, %v", wrong, err)
	}
	if got := inFolder(t, m.Dir); !slices.Equal(got, []string{m.Files[0].SaveAs}) {
		t.Errorf("left: %q", got)
	}

	// What Chimera didn't fetch stays as it is, under whichever of their names: a file that isn't the right one and was
	// there before, and one that's put there while the one that came is read back.
	eyes := m.Files[1]
	at, right := m.path(eyes), h.bytesOf(eyes.bigFileSpec)
	theirs := bytes.Repeat([]byte("x"), len(right))
	for _, c := range []struct {
		dst, part []byte
		ctx       context.Context
	}{
		{dst: theirs, ctx: context.Background()},
		{part: right, ctx: asItsRead{context.Background(), func() { _ = os.WriteFile(at, theirs, 0o644) }}},
	} {
		_ = os.Remove(at)
		for p, b := range map[string][]byte{at: c.dst, bigPartName(at): c.part} {
			if b != nil {
				if err := os.WriteFile(p, b, 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := a.bigs.checkAll(c.ctx, &bigRun{id: m.ID}); err == nil || err.Error() != "Another file called mmproj-made-up-35b.gguf is in "+m.Dir+". Move it away, then press Go on." {
			t.Errorf("beside another file: %v", err)
		}
		if b, _ := os.ReadFile(at); !bytes.Equal(b, theirs) || fileExists(bigPartName(at)) != (c.part != nil) {
			t.Errorf("it was touched, or what came is gone: %q", inFolder(t, m.Dir))
		}
	}
}

// asItsRead has something happen each time a check looks whether it's to stop.
type asItsRead struct {
	context.Context
	do func()
}

func (c asItsRead) Err() error { c.do(); return nil }

// What's written down outlasts a crash: the drive is to keep a file, then the note about it before that gets its name,
// and the list of the models each time it changes.
func TestWhatsWrittenDownIsKept(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	theseOffers(t, h.offerOf("made-up-35b", "Made Up 35B", 67, 300_000, 90_000))
	type kept struct{ name, text string }
	var mu sync.Mutex
	var seen []kept
	was := bigKeep
	bigKeep = func(f *os.File) error {
		k := kept{name: filepath.Base(f.Name())}
		if !strings.HasSuffix(k.name, ".incomplete") {
			b, _ := os.ReadFile(f.Name())
			k.text = string(b)
		}
		mu.Lock()
		seen = append(seen, k)
		mu.Unlock()
		return was(f)
	}
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	t.Cleanup(func() { a.bigs.StopAll(); bigKeep = was })
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	mu.Lock()
	defer mu.Unlock()
	part := "made-up-35b-00001-of-00001.gguf.incomplete"
	file := slices.IndexFunc(seen, func(k kept) bool { return k.name == part })
	note := slices.IndexFunc(seen, func(k kept) bool { return k.name == part+".json.tmp" && json.Valid([]byte(k.text)) })
	if file < 0 || note != file+1 {
		t.Errorf("the file was kept as number %d, its note as number %d of %d", file, note, len(seen))
	}
	list := ""
	for _, k := range seen {
		if k.name == "big-models.json" {
			list = k.text
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "big-models.json")); list == "" || list != string(b) || !strings.Contains(list, `"state": "ready"`) {
		t.Errorf("the list as it was kept last: %q", list)
	}
}

// aDrive is a folder that stands in for a drive plugged in at it: pull takes it away, and gives back what plugs it in.
func aDrive(t *testing.T, name string) (mount string, pull func() (plug func())) {
	t.Helper()
	mount = filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(mount, 0o755); err != nil {
		t.Fatal(err)
	}
	return mount, asDrive(t, mount)
}

// asDrive has a folder that's there count as a drive plugged in at it.
func asDrive(t *testing.T, mount string) (pull func() (plug func())) {
	t.Helper()
	was, wasDrives, wasOf := bigMounted, bigDrives, bigMountOf
	bigMountOf = func(p string) string {
		if inside(p, mount) {
			return mount
		}
		return wasOf(p)
	}
	bigMounted = func(m string) bool { return m == mount && fileExists(mount) || m != mount && was(m) }
	bigDrives = func(context.Context, *DriveManager) []bigPlace {
		if !fileExists(mount) {
			return nil
		}
		return []bigPlace{{To: mount, Name: filepath.Base(mount), Free: 5e12, Read: 6.1e9, Link: "Thunderbolt, 80 Gb/s"}}
	}
	t.Cleanup(func() { bigMounted, bigDrives, bigMountOf = was, wasDrives, wasOf })
	return func() func() {
		away := mount + " away"
		if err := os.Rename(mount, away); err != nil {
			t.Fatal(err)
		}
		return func() {
			if err := os.Rename(away, mount); err != nil {
				t.Error(err)
			}
		}
	}
}

// A drive pulled out in the middle is waited for, and nothing is written where it was; back again, the download goes on
// from where it was. Afterwards the engine says which drive it's missing.
func TestABigDownloadWaitsForItsDrive(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	o := h.offerOf("made-up-35b", "Made Up 35B", 70, 2_500_000, 300_000, 90_000)
	theseOffers(t, o)
	h.hold.Store(2_000_000)
	mount, pull := aDrive(t, "Fast One")
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	if err := a.bigs.Download("made-up-35b", mount); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "on its way, and written down", func(BigRow) bool { return a.bigs.find("made-up-35b").onDisk() > 1_200_000 })
	plug := pull()
	h.hold.Store(0) // it hears of that with the next bytes there are to write down
	r := bigUntil(t, a, "made-up-35b", "waiting for its drive", isState("drive"))
	if r.Say != "Waiting for Fast One: plug it in and this goes on." || r.Drive != "Fast One" || !r.Away {
		t.Errorf("its drive is away: %+v", r)
	}
	time.Sleep(5 * bigLookOut)
	if fileExists(mount) {
		t.Fatal("something was made where the drive was")
	}
	h.anew()
	plug()
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, filepath.Join(mount, "Made Up 35B"))
	if sent := h.sent.Load(); sent > 2_890_000-1_200_000/2 { // what came since it was last written down is fetched again
		t.Errorf("%d bytes were sent once it was back", sent)
	}
	plug = pull()
	if v := engineView(t, a, "made-up-35b"); v.Status != "missing" || v.Error != "Made Up 35B is on Fast One, which isn't plugged in" {
		t.Errorf("its engine without the drive: %s, %q", v.Status, v.Error)
	}
	if gone, err := a.bigs.Remove("made-up-35b"); err != nil || gone.Left != "Fast One" || gone.Freed != 0 {
		t.Errorf("removed without its drive: %+v, %v", gone, err)
	}
	plug()
	if got := inFolder(t, filepath.Join(mount, "Made Up 35B")); len(got) != 3 {
		t.Errorf("on the drive: %q", got)
	}
	// Its files are there when it's downloaded to that drive again: they're checked, not fetched.
	h.anew()
	h.asked = nil
	if err := a.bigs.Download("made-up-35b", mount); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, filepath.Join(mount, "Made Up 35B"))
	if h.sent.Load() != 0 {
		t.Errorf("files that were there were fetched: %d bytes", h.sent.Load())
	}
}

// Somebody deleted its folder, and its drive is plugged in: nobody is asked to plug that in, and Go on begins again.
func TestABigModelsFolderIsGoneFromItsDrive(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	o := h.offerOf("made-up-35b", "Made Up 35B", 75, 2_500_000, 300_000, 90_000)
	theseOffers(t, o)
	h.hold.Store(1_500_000)
	mount, _ := aDrive(t, "Fast One")
	folder := filepath.Join(mount, "Made Up 35B")
	toTrash := func() { // in one go, as the Finder does it: the download is writing into it
		t.Helper()
		if err := os.Rename(folder, filepath.Join(t.TempDir(), "Trash")); err != nil {
			t.Fatal(err)
		}
	}
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	if err := a.bigs.Download("made-up-35b", mount); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "on its way", func(r BigRow) bool { return r.Done > 1_000_000 })
	toTrash()
	h.hold.Store(0) // it hears of that with the next bytes there are to write down
	r := bigUntil(t, a, "made-up-35b", "without its folder", isState("failed"))
	if r.Say != "Its folder isn't on Fast One any more. Press Go on to download it again from the start." || r.Away || r.Done != 0 {
		t.Errorf("its folder is gone: %+v", r)
	}
	if err := a.bigs.Download("made-up-35b", ""); err != nil { // Go on
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, folder)
	toTrash()
	if r := bigRow(a, "made-up-35b"); r.State != "ready" || r.Away {
		t.Errorf("ready, and its folder is gone: %+v", r)
	}
	if v := engineView(t, a, "made-up-35b"); v.Status != "missing" || strings.Contains(v.Error, "isn't plugged in") {
		t.Errorf("its engine: %s, %q", v.Status, v.Error)
	}
}

// Room is counted for all that's on its way, with 20 GB to spare on this computer's own drive; when it runs full all the
// same, the download stops and says how much it needs.
func TestABigDownloadNeedsRoom(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	first, second := h.offerOf("first-1b", "First 1B", 80, 1_500_000, 90_000), h.offerOf("second-2b", "Second 2B", 90, 600_000, 90_000)
	theseOffers(t, first, second)
	mount, _ := aDrive(t, "Fast One")
	was, free := freeSpace, int64(20e9)+1_590_000+100
	var mu sync.Mutex
	freeSpace = func(string) int64 { mu.Lock(); defer mu.Unlock(); return free }
	setFree := func(n int64) { mu.Lock(); free = n; mu.Unlock() }
	t.Cleanup(func() { freeSpace = was })
	h.hold.Store(500_000)
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	if err := a.bigs.Download("first-1b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "on its way", isState("getting"))
	err := a.bigs.Download("second-2b", "")
	if err == nil || !strings.HasPrefix(err.Error(), "This computer's drive hasn't room for it: it needs ") || !strings.HasSuffix(err.Error(), ", with the other downloads and 20 GB kept free for everything else.") {
		t.Errorf("no room for the second: %v", err)
	}
	need, places, err := a.bigs.places(context.Background(), "second-2b")
	if err != nil || need != 690_000 || len(places) != 2 || places[0].To != "" || places[0].Why == "" || !places[0].Last || places[1].To != mount || places[1].Why != "" || places[1].Name != "Fast One" {
		t.Errorf("where it could go: %d, %+v, %v", need, places, err)
	}
	setFree(2e9)
	r := bigUntil(t, a, "first-1b", "stopped by a full drive", isState("failed"))
	if !strings.HasPrefix(r.Say, "This computer's drive is full: it needs 18 GB more. Make some room, then press Go on.") {
		t.Errorf("full: %q", r.Say)
	}
	setFree(12e9)
	if err := a.bigs.Download("first-1b", ""); err == nil || !strings.Contains(err.Error(), "it needs 8.0 GB more") || bigRow(a, "first-1b").Say != err.Error() {
		t.Errorf("Go on with some room, not enough: %v; its card: %q", err, bigRow(a, "first-1b").Say)
	}
	setFree(100e9)
	h.hold.Store(0)
	for _, id := range []string{"first-1b", "second-2b"} {
		if err := a.bigs.Download(id, ""); err != nil {
			t.Fatal(err)
		}
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	bigUntil(t, a, "second-2b", "ready", isState("ready"))
	hasAll(t, h, first, filepath.Join(dir, "models", "First 1B"))
}

// Remove stops the server first and gives back the room, whatever else lies in the folder; it works in the middle of a
// download too, and the next one goes on.
func TestRemovingABigModel(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	first, second := h.offerOf("first-1b", "First 1B", 100, 400_000, 90_000), h.offerOf("second-2b", "Second 2B", 110, 3_000_000, 90_000)
	theseOffers(t, first, second)
	ssd := newFakeSSD(t, t.TempDir())
	a := bigApp(t, dir, ssd)
	if err := a.bigs.Download("first-1b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	folder := filepath.Join(dir, "models", "First 1B")
	copied := filepath.Join(t.TempDir(), "First 1B") // as Drives copies it to a faster drive
	if err := os.CopyFS(copied, os.DirFS(folder)); err != nil {
		t.Fatal(err)
	}
	if err := a.engines.AddCopy("first-1b", filepath.Join(copied, "first-1b-00001-of-00001.gguf")); err != nil {
		t.Fatal(err)
	}
	if err := a.engines.Start(context.Background(), "first-1b", nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("Alex's"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec, _ := a.engines.Spec("first-1b")
	a.perf.Record(enginePrefix+"first-1b", ChatStats{EvalCount: 200, EvalDuration: 10e9})
	release := make(chan struct{}) // while the drives have something to do, it may be just this one that's copied
	j, err := a.drives.begin("copy", "Copying", false, func(context.Context, *jobCtl) (string, error) { <-release; return "", nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.bigs.Remove("first-1b"); err != errBigBusy {
		t.Errorf("removed while the drives are busy: %v", err)
	}
	if _, err := a.bigs.RemoveCopy("first-1b", filepath.Join(copied, "first-1b-00001-of-00001.gguf")); err != errBigBusy {
		t.Errorf("a copy, while the drives are busy: %v", err)
	}
	close(release)
	waitJob(t, a.drives, j.ID)
	gone, err := a.bigs.Remove("first-1b")
	if err != nil || gone.Name != "First 1B" || gone.Freed < 2*490_000 || gone.Left != "" {
		t.Errorf("%+v, %v", gone, err)
	}
	if p := a.perf.Get(enginePrefix + "first-1b"); p.Runs != 0 {
		t.Errorf("how fast it was is still known: %+v", p)
	}
	if portBusy(spec.Port) {
		t.Error("its server still runs")
	}
	if got := inFolder(t, folder); !slices.Equal(got, []string{"notes.txt"}) {
		t.Errorf("left in its folder: %q", got)
	}
	if fileExists(copied) {
		t.Errorf("its copy is still there: %q", inFolder(t, copied))
	}
	if _, ok := a.engines.Spec("first-1b"); ok || len(a.bigs.Rows()) != 0 {
		t.Error("it's still an engine")
	}
	if !slices.Equal(ssd.forgot, []string{filepath.Join(folder, "first-1b-00001-of-00001.gguf")}) {
		t.Errorf("forgot %q", ssd.forgot)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "engine-settings.json")); strings.Contains(string(b), "first-1b") {
		t.Errorf("its settings are still there: %s", b)
	}
	if _, err := a.bigs.Remove("first-1b"); err == nil {
		t.Error("removed twice")
	}
	// In the middle of its download, with another one waiting.
	h.anew()
	h.hold.Store(1_000_000)
	for _, id := range []string{"second-2b", "first-1b"} {
		if err := a.bigs.Download(id, ""); err != nil {
			t.Fatal(err)
		}
	}
	bigUntil(t, a, "second-2b", "on its way", func(r BigRow) bool { return r.Done > 300_000 })
	if gone, err := a.bigs.Remove("second-2b"); err != nil || gone.Freed < 300_000 {
		t.Errorf("%+v, %v", gone, err)
	}
	a.bigs.mu.Lock()
	if run := a.bigs.run; run != nil && run.id == "second-2b" {
		t.Error("it's removed, and its download goes on")
	}
	a.bigs.mu.Unlock()
	if fileExists(filepath.Join(dir, "models", "Second 2B")) {
		t.Errorf("left of it: %q", inFolder(t, filepath.Join(dir, "models", "Second 2B")))
	}
	h.hold.Store(0)
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	hasAll(t, h, first, filepath.Join(dir, "models", "First 1B 2")) // the folder of its name holds something of Alex's
	if b, err := os.ReadFile(filepath.Join(folder, "notes.txt")); err != nil || string(b) != "Alex's" {
		t.Errorf("Alex's file: %q, %v", b, err)
	}
}

// What stays of a model is said, by the drive it's on, and never counted as room that's free again: a copy on a drive that
// isn't plugged in, files that Chimera may not delete, and those under its files' names that aren't its own.
func TestRemovingABigModelSaysWhatStays(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	o := h.offerOf("first-1b", "First 1B", 140, 400_000, 300_000, 90_000)
	theseOffers(t, o)
	mount, pull := aDrive(t, "T7")
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	home, there := filepath.Join(dir, "models", "First 1B"), filepath.Join(mount, "First 1B")
	firstIn := func(dir string) string { return filepath.Join(dir, "first-1b-00001-of-00002.gguf") }
	get := func(to string) {
		t.Helper()
		if err := a.bigs.Download("first-1b", to); err != nil {
			t.Fatal(err)
		}
		bigUntil(t, a, "first-1b", "ready", isState("ready"))
	}
	removed := func(left string, least, most int64) {
		t.Helper()
		if gone, err := a.bigs.Remove("first-1b"); err != nil || gone.Left != left || gone.Freed < least || gone.Freed > most || len(a.bigs.Rows()) != 0 {
			t.Errorf("%+v, %v; want it left on %q", gone, err, left)
		}
	}
	get("")
	if err := errors.Join(os.CopyFS(there, os.DirFS(home)), a.engines.AddCopy("first-1b", firstIn(there))); err != nil {
		t.Fatal(err)
	}
	if r := bigRow(a, "first-1b"); !slices.Equal(r.Copies, []string{"T7"}) || r.CopiesAway != nil {
		t.Errorf("with its copy there: %+v", r)
	}
	plug := pull()
	if r := bigRow(a, "first-1b"); !slices.Equal(r.Copies, []string{"T7"}) || !slices.Equal(r.CopiesAway, []string{"T7"}) {
		t.Errorf("its copy is away: %+v", r)
	}
	removed("T7", 790_000, 900_000)
	plug()
	hasAll(t, h, o, there)

	get(mount) // they're found there
	if err := os.Chmod(there, 0o555); err != nil {
		t.Fatal(err)
	}
	removed("T7", 0, 0)
	if err := os.Chmod(there, 0o755); err != nil {
		t.Fatal(err)
	}
	hasAll(t, h, o, there)

	get(mount) // and pulled out just as they're to go
	mounted := bigMounted
	plug = nil
	bigMounted = func(m string) bool {
		if m == mount && plug == nil {
			plug = pull()
			return true
		}
		return mounted(m)
	}
	removed("T7", 0, 0)
	bigMounted = mounted
	plug()
	hasAll(t, h, o, there)

	get(mount)
	eyes := filepath.Join(there, "mmproj-first-1b.gguf")
	if err := os.WriteFile(eyes, []byte("another"), 0o644); err != nil {
		t.Fatal(err)
	}
	removed("T7", 700_000, 750_000)
	if b, _ := os.ReadFile(eyes); string(b) != "another" || !slices.Equal(inFolder(t, there), []string{"mmproj-first-1b.gguf"}) {
		t.Errorf("there now: %q, and it says %q", inFolder(t, there), b)
	}

	// In the middle of a download: a file of the right size that wasn't checked yet was there before it.
	h.anew()
	h.hold.Store(100_000)
	theirs := bytes.Repeat([]byte("x"), 90_000)
	if err := errors.Join(os.Mkdir(home, 0o755), os.WriteFile(filepath.Join(home, "mmproj-first-1b.gguf"), theirs, 0o644), a.bigs.Download("first-1b", "")); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "on its way", func(r BigRow) bool { return r.Done > 100_000 })
	removed("this computer's drive", 1, 900_000)
	if got := inFolder(t, home); !slices.Equal(got, []string{"mmproj-first-1b.gguf"}) {
		t.Errorf("there now: %q", got)
	}
}

// "Remove this copy" says so when the copy stays, or a part of it, and the model goes by what's there.
func TestRemovingACopySaysWhatStays(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	o := h.offerOf("first-1b", "First 1B", 145, 400_000, 300_000, 90_000)
	theseOffers(t, o)
	mount, pull := aDrive(t, "T7")
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	if err := a.bigs.Download("first-1b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	home, there := filepath.Join(dir, "models", "First 1B"), filepath.Join(mount, "First 1B")
	copied := filepath.Join(there, "first-1b-00001-of-00002.gguf")
	if err := errors.Join(os.CopyFS(there, os.DirFS(home)), a.engines.AddCopy("first-1b", copied)); err != nil {
		t.Fatal(err)
	}
	refused := func(want string, copies ...string) {
		t.Helper()
		if freed, err := a.bigs.RemoveCopy("first-1b", copied); err == nil || err.Error() != want || freed != 0 {
			t.Errorf("%d, %v; want %q", freed, err, want)
		}
		if got := a.engines.copiesOf("first-1b"); !slices.Equal(got, copies) {
			t.Errorf("its copies now: %q", got)
		}
		if err := a.engines.Start(context.Background(), "first-1b", nil); err != nil {
			t.Error(err)
		}
	}
	plug := pull()
	refused("T7 isn't plugged in any more.", copied)
	plug()
	if err := os.Chmod(there, 0o555); err != nil {
		t.Fatal(err)
	}
	refused("Chimera couldn't delete First 1B on T7, so it stays there.", copied)
	if err := errors.Join(os.Chmod(there, 0o755), os.WriteFile(filepath.Join(there, "mmproj-first-1b.gguf"), []byte("another"), 0o644)); err != nil {
		t.Fatal(err)
	}
	refused("Chimera couldn't delete all of First 1B on T7. What's left of it is in " + there + ".")
	if got := inFolder(t, there); !slices.Equal(got, []string{"mmproj-first-1b.gguf"}) {
		t.Errorf("there now: %q", got)
	}
	hasAll(t, h, o, home)
}

// Somebody may write to a model just as it's removed. Once its server is stopped for that nobody can start it again: that
// server would be left, with nothing to stop it any more.
func TestABigModelStartedAsItsRemoved(t *testing.T) {
	quickBig(t)
	ssd := newFakeSSD(t, t.TempDir())
	a := bigApp(t, t.TempDir(), ssd)
	at := filepath.Join(t.TempDir(), "Mine-9B.gguf") // it stays where it is, so it could be started
	testGGUF(t, at, "qwen4exp", "", "", 4096, 0, 0, []testTensor{{"blk.0.ffn_up_exps.weight", 64}})
	ssd.facts[filepath.Base(at)] = ssdFacts{Kind: "qwen4exp", Name: "Mine 9B", Context: 131072, Always: 2e9, Experts: 4e9, PerToken: 5e8}
	got, err := a.bigs.AddFile(context.Background(), at, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.engines.Start(context.Background(), got.ID, nil); err != nil {
		t.Fatal(err)
	}
	spec, _ := a.engines.Spec(got.ID)
	var again error
	ssd.forgets = func() { again = a.engines.Start(context.Background(), got.ID, nil) }
	if _, err := a.bigs.Remove(got.ID); err != nil {
		t.Fatal(err)
	}
	if again == nil || a.engines.up(got.ID) || portBusy(spec.Port) {
		t.Errorf("it was started once more (%v)", again)
	}
}

// One that waits for its turn has no folder yet. A folder of its name may be somebody's all the same: another Chimera's,
// on a drive that came from another computer. It stays when the one that never began is taken off again.
func TestRemovingOneThatNeverBeganTouchesNothing(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	first, second := h.offerOf("first-1b", "First 1B", 120, 3_000_000, 90_000), h.offerOf("second-2b", "Second 2B", 130, 400_000, 90_000)
	theseOffers(t, first, second)
	h.hold.Store(1_000_000) // the first one is on its way for as long as it's needed
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	theirs := filepath.Join(dir, "models", "Second 2B")
	if err := os.MkdirAll(theirs, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range second.Builds[0].Files {
		if err := os.WriteFile(filepath.Join(theirs, f.SaveAs), h.bytesOf(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"first-1b", "second-2b"} {
		if err := a.bigs.Download(id, ""); err != nil {
			t.Fatal(err)
		}
	}
	bigUntil(t, a, "second-2b", "waiting for the first", func(r BigRow) bool { return r.State == "waiting" && r.After == "First 1B" })
	a.bigs.StopGetting("second-2b")
	if r := bigRow(a, "second-2b"); r.State != "stopped" || r.Done != 0 { // the page says nothing of it is here yet
		t.Errorf("%+v", r)
	}
	if gone, err := a.bigs.Remove("second-2b"); err != nil || gone.Freed != 0 {
		t.Errorf("%+v, %v", gone, err)
	}
	hasAll(t, h, second, theirs)
}

// What the person set up themselves stays theirs: a model of the list that's in engines.json already isn't offered again,
// and an id of theirs counts over one of Chimera's.
func TestTheirOwnEnginesComeFirst(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	first, second := h.offerOf("first-1b", "First 1B", 120, 300_000, 90_000), h.offerOf("second-2b", "Second 2B", 130, 300_000, 90_000)
	theseOffers(t, first, second)
	engines := func(list string) {
		if err := os.WriteFile(filepath.Join(dir, "engines.json"), []byte(list), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	engines(`[{"id":"theirs","name":"The quick one","command":["/nowhere/run"],"port":8080,"model_paths":["/Volumes/Nowhere/Models/First-1B-Q8/model-00001-of-00004.gguf"]}]`)
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	cards := a.bigs.View().Cards
	if cards[0].Here != "engines.json" || cards[0].HereAs != "The quick one" || cards[1].Here != "" {
		t.Errorf("%+v", cards)
	}
	if err := a.bigs.Download("first-1b", ""); err == nil || err.Error() != "The quick one is set up on this computer already, in engines.json." {
		t.Errorf("downloaded beside theirs: %v", err)
	}
	if err := a.bigs.Download("second-2b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "second-2b", "ready", isState("ready"))
	list := `[{"id":"second-2b","name":"Mine now","command":["/nowhere/run"],"port":8081,"model_paths":[` + strconv.Quote(a.bigs.find("second-2b").first()) + `]}]`
	time.Sleep(20 * time.Millisecond) // so that the file's time is another one
	engines(list)
	if s, _ := a.engines.Spec("second-2b"); s.Name != "Mine now" || s.Installed || s.Grows || len(a.engines.Views()) != 1 { // it grows with two versions of a model
		t.Errorf("their id: %+v", s)
	}
	if r := bigRow(a, "second-2b"); r.State != "ready" || r.Engine || !slices.Equal(r.Runs, []string{"Mine now"}) { // from the file that goes with it
		t.Errorf("its row: %+v", r)
	}
	if p := a.bigs.freePort(""); p == a.bigs.find("second-2b").Port {
		t.Errorf("its port, %d, is given to another one", p)
	}
	// It can still be removed, and theirs stays.
	if _, err := a.bigs.Remove("second-2b"); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "engines.json")); string(b) != list {
		t.Errorf("engines.json: %s", b)
	}
	if s, ok := a.engines.Spec("second-2b"); !ok || s.Name != "Mine now" {
		t.Errorf("theirs went with it: %+v", s)
	}
}

// Whatever sits on its port isn't its server: it starts on another one, and its replies come from there.
func TestABigModelTakesAnotherPort(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	theseOffers(t, h.offerOf("made-up-35b", "Made Up 35B", 140, 300_000, 90_000))
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	spec, _ := a.engines.Spec("made-up-35b")
	other := &http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", spec.Port), Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "I'm healthy too") })}
	go func() { _ = other.ListenAndServe() }()
	defer other.Close()
	for !portBusy(spec.Port) {
		time.Sleep(time.Millisecond)
	}
	if f := a.engines.Run(context.Background(), "made-up-35b", []ChatMessage{{Role: "user", Content: "hi"}}, "low", func(genEvent) {}); f.Type != "done" {
		t.Fatalf("its reply: %+v", f)
	}
	now, _ := a.engines.Spec("made-up-35b")
	if v := engineView(t, a, "made-up-35b"); now.Port == spec.Port || v.External || v.Status != "ready" {
		t.Errorf("port %d, then %d; %+v", spec.Port, now.Port, v)
	}
}

// It's measured only while nothing else wants the computer: an engine that starts ends that, and then the first start
// does it.
func TestABigModelIsMeasuredInPeace(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	first, second := h.offerOf("first-1b", "First 1B", 150, 300_000, 90_000), h.offerOf("second-2b", "Second 2B", 160, 300_000, 90_000)
	theseOffers(t, first, second)
	ssd := newFakeSSD(t, t.TempDir())
	ssd.takes = time.Minute
	a := bigApp(t, dir, ssd)
	if err := a.bigs.Download("first-1b", ""); err != nil {
		t.Fatal(err)
	}
	r := bigUntil(t, a, "first-1b", "being measured for", func(r BigRow) bool { return r.State == "readying" && strings.Contains(r.Say, "measuring") })
	if r.Say != bigMeasuring {
		t.Errorf("%q", r.Say)
	}
	ended := make(chan struct{})
	go func() { a.bigs.stepAside(); close(ended) }() // an engine is about to start
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("it went on measuring")
	}
	if r := bigRow(a, "first-1b"); r.State != "ready" || !r.Engine || len(ssd.measured) != 0 {
		t.Errorf("without its measuring: %+v, %q", r, ssd.measured)
	}
	if a.bigs.wantedElsewhere()() {
		t.Error("the computer is wanted for something, says the check of what came")
	}
	ssd.mu.Lock()
	ssd.takes = 0
	ssd.mu.Unlock()
	var said []string
	if err := a.engines.Start(context.Background(), "first-1b", func(s string) { said = append(said, s) }); err != nil {
		t.Fatal(err)
	}
	if ssd.tried != 1 || !slices.Contains(said, "Starting First 1B from this computer's drive…") { // InferSSD sees to it itself then
		t.Errorf("its first start: measured %d times, said %q", ssd.tried, said)
	}
	if !a.bigs.wantedElsewhere()() {
		t.Error("an engine runs, and the check of what came takes no notice")
	}
	// While an engine runs, the next one that comes isn't measured for at all.
	if err := a.bigs.Download("second-2b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "second-2b", "ready", isState("ready"))
	if ssd.tried != 1 {
		t.Errorf("measured beside a running engine: %d times", ssd.tried)
	}
	a.engines.StopAll()
	// Nor is it measured twice, though InferSSD has to look up first that it was.
	if _, err := a.bigs.Remove("second-2b"); err != nil {
		t.Fatal(err)
	}
	ssd.mu.Lock()
	ssd.speed, ssd.late = 7, 0
	ssd.mu.Unlock()
	if err := a.bigs.Download("second-2b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "second-2b", "on its way", func(r BigRow) bool { return r.State != "" })
	ssd.mu.Lock()
	ssd.late = 3
	ssd.mu.Unlock()
	bigUntil(t, a, "second-2b", "ready", isState("ready"))
	if ssd.tried != 1 {
		t.Errorf("measured though it was before: %d times", ssd.tried)
	}
}

// Ejecting a drive holds what's on its way there, and lets it go on at once when the drive stays after all; erasing it
// takes that off the list.
func TestADownloadOntoADriveInChimerasHands(t *testing.T) {
	quickBig(t)
	bigLookOut = time.Hour
	h := newBigHub(t)
	theseOffers(t, h.offerOf("first-1b", "First 1B", 540, 1_500_000, 90_000), h.offerOf("second-2b", "Second 2B", 550, 1_500_000, 90_000))
	mount, _ := aDrive(t, "Fast One")
	a := bigApp(t, t.TempDir(), newFakeSSD(t, t.TempDir()))
	onIt := func(id string) {
		t.Helper()
		h.anew()
		h.hold.Store(500_000)
		if err := a.bigs.Download(id, mount); err != nil {
			t.Fatal(err)
		}
		bigUntil(t, a, id, "on its way", func(r BigRow) bool { return r.Done > 0 })
	}
	onIt("first-1b")
	release := a.bigs.hold([]string{mount})
	if r := bigRow(a, "first-1b"); r.State != "drive" {
		t.Errorf("while its drive is ejected: %+v", r)
	}
	h.hold.Store(0)
	release()
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	onIt("second-2b")
	marked := false
	a.bigs.mu.Lock()
	m, run := a.bigs.findLocked("second-2b"), a.bigs.run
	stop := run.stop
	run.stop = func(why error) {
		a.bigs.mu.Lock()
		marked = m.removing // or it could begin again before it's off the list
		a.bigs.mu.Unlock()
		stop(why)
	}
	a.bigs.mu.Unlock()
	a.bigs.erased([]string{mount})
	a.bigs.mu.Lock()
	run = a.bigs.run
	a.bigs.mu.Unlock()
	if len(a.bigs.Rows()) != 0 || run != nil || !marked {
		t.Errorf("once it's erased: %+v, still at it: %t, marked: %t", a.bigs.Rows(), run != nil, marked)
	}
}

// Whatever begins while it's measured ends that, not just an engine: models being made for a chat, here.
func TestWhatBeginsEndsTheMeasuring(t *testing.T) {
	quickBig(t)
	h := newBigHub(t)
	theseOffers(t, h.offerOf("made-up-35b", "Made Up 35B", 165, 300_000, 90_000))
	ssd := newFakeSSD(t, t.TempDir())
	ssd.takes = time.Hour
	a := bigApp(t, t.TempDir(), ssd)
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "being measured for", func(r BigRow) bool { return r.Say == bigMeasuring })
	a.charactersTurn <- struct{}{}
	defer func() { <-a.charactersTurn }()
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
}

// An engine's start waits until that has ended, however far apart the looks are: nothing is measured right beside a model.
func TestAnEngineStartsOnceTheMeasuringHasEnded(t *testing.T) {
	quickBig(t)
	bigGlance = 400 * time.Millisecond
	h := newBigHub(t)
	theseOffers(t, h.offerOf("first-1b", "First 1B", 520, 300_000, 90_000), h.offerOf("second-2b", "Second 2B", 530, 300_000, 90_000))
	ssd := newFakeSSD(t, t.TempDir())
	ssd.speed = 7
	a := bigApp(t, t.TempDir(), ssd)
	if err := a.bigs.Download("first-1b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	ssd.mu.Lock()
	ssd.speed, ssd.takes = 0, time.Hour
	ssd.mu.Unlock()
	if err := a.bigs.Download("second-2b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "second-2b", "being measured for", func(r BigRow) bool { return r.Say == bigMeasuring })
	state := ""
	if err := a.engines.Start(context.Background(), "first-1b", func(s string) {
		if state == "" && strings.HasPrefix(s, "Starting ") {
			state = bigRow(a, "second-2b").State
		}
	}); err != nil || state != "ready" {
		t.Errorf("as the first one started the second was %q (%v)", state, err)
	}
}

// Quit while it's got ready, it's put among the engines when Chimera is back, and nothing of it is fetched again.
func TestQuittingWhileABigModelIsGotReady(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	theseOffers(t, h.offerOf("made-up-35b", "Made Up 35B", 167, 300_000, 90_000))
	ssd := newFakeSSD(t, t.TempDir())
	ssd.takes = time.Hour
	a := bigApp(t, dir, ssd)
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "being measured for", func(r BigRow) bool { return r.Say == bigMeasuring })
	a.bigs.StopAll()
	a.bigs.mu.Lock()
	if a.bigs.run != nil {
		t.Error("quitting didn't wait until it had let go")
	}
	a.bigs.mu.Unlock()
	if m := a.bigs.find("made-up-35b"); m.State != bigGetting || m.Port != 0 {
		t.Errorf("as Chimera quits: %+v", m)
	}
	ssd.mu.Lock()
	ssd.takes = 0
	ssd.mu.Unlock()
	h.anew()
	again := bigApp(t, dir, ssd)
	if r := bigUntil(t, again, "made-up-35b", "ready", isState("ready")); !r.Engine || h.sent.Load() != 0 {
		t.Errorf("when it's back: %+v, %d bytes fetched", r, h.sent.Load())
	}
}

// They come in the order they were asked for, and one that was stopped is asked for anew with Go on. One that waits for
// its drive holds nobody up.
func TestTheOrderOfBigModels(t *testing.T) {
	quickBig(t)
	h := newBigHub(t)
	theseOffers(t, h.offerOf("first-1b", "First 1B", 400, 1_500_000, 90_000), h.offerOf("second-2b", "Second 2B", 410, 300_000, 90_000), h.offerOf("third-3b", "Third 3B", 420, 300_000, 90_000))
	mount, pull := aDrive(t, "Fast One")
	h.hold.Store(500_000)
	a := bigApp(t, t.TempDir(), newFakeSSD(t, t.TempDir()))
	get := func(id, to string) {
		t.Helper()
		if err := a.bigs.Download(id, to); err != nil {
			t.Fatal(err)
		}
	}
	get("first-1b", mount)
	bigUntil(t, a, "first-1b", "on its way", func(r BigRow) bool { return r.Done > 0 })
	get("second-2b", "")
	get("third-3b", "")
	a.bigs.StopGetting("second-2b")
	get("second-2b", "")
	plug := pull()
	h.hold.Store(0)
	bigUntil(t, a, "second-2b", "ready", isState("ready"))
	asked := func(id string) int {
		h.mu.Lock()
		defer h.mu.Unlock()
		return slices.IndexFunc(h.asked, func(s string) bool { return strings.Contains(s, id) })
	}
	if third, second := asked("third-3b"), asked("second-2b"); third < 0 || third > second {
		t.Errorf("the third was asked for at %d, the second at %d", third, second)
	}
	if r := bigRow(a, "first-1b"); r.State != "drive" {
		t.Errorf("the one whose drive is away: %+v", r)
	}
	if _, ok := a.engines.Spec("first-1b"); ok {
		t.Error("it's an engine before it's here")
	}
	plug()
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
}

// What was set for one of that id before is gone when one comes. What the person set for an engine of their own is kept
// under its plain id, and neither touched nor used for one of Chimera's, whether that engine is still in engines.json or not.
func TestABigModelBeginsWithItsOwnSettings(t *testing.T) {
	for _, own := range []bool{false, true} {
		quickBig(t)
		h, dir := newBigHub(t), t.TempDir()
		o := h.offerOf("made-up-35b", "Made Up 35B", 430, 300_000, 90_000)
		o.Same = []string{"somethingelse"}
		theseOffers(t, o)
		files := map[string]string{"engine-settings.json": `{"big:made-up-35b":{"context":16384,"limit":40960,"lend":true},"made-up-35b":{"context":8192,"limit":49152,"lend":true}}`}
		if own {
			files["engines.json"] = `[{"id":"made-up-35b","name":"Mine","command":["/nowhere/run"],"port":8080,"model_paths":["/nowhere/mine.gguf"],"context":32768}]`
		}
		for name, text := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		kept := func(when string) {
			t.Helper()
			var set map[string]engineSetting
			readKept(filepath.Join(dir, "engine-settings.json"), &set)
			if mine := set["made-up-35b"]; len(set) != 1 || mine.Context != 8192 || mine.Limit != 49152 || mine.Lend == nil || !*mine.Lend {
				t.Errorf("their own has that id (%t), and %s this is set: %+v", own, when, set)
			}
		}
		a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
		if err := a.bigs.Download("made-up-35b", ""); err != nil {
			t.Fatal(err)
		}
		if r := bigUntil(t, a, "made-up-35b", "ready", isState("ready")); r.Engine == own {
			t.Errorf("their own has that id (%t): %+v", own, r)
		}
		if v := engineView(t, a, "made-up-35b"); (v.Context == 8192) != own || v.Context == 16384 || v.Lend != own || v.Limit == 40960 || v.Limit == 49152 {
			t.Errorf("their own has that id (%t), and it's set to %d and %d, shared: %t", own, v.Context, v.Limit, v.Lend)
		}
		kept("once Chimera's is here")
		if _, err := a.bigs.Remove("made-up-35b"); err != nil {
			t.Fatal(err)
		}
		kept("once Chimera's is removed")
	}
}

// An engine that the person writes into engines.json with the id of a model that's here is theirs: it loads the file they
// wrote, with nothing that was set for Chimera's. Remove takes Chimera's off with its copies and settings all the same, and
// its server when that's still up under the id; theirs goes on.
func TestTheirEngineWithABigModelsID(t *testing.T) {
	for _, theirsRuns := range []bool{false, true} {
		quickBig(t)
		h, dir := newBigHub(t), t.TempDir()
		theseOffers(t, h.offerOf("second-2b", "Second 2B", 435, 300_000, 90_000))
		ssd := newFakeSSD(t, t.TempDir())
		a := bigApp(t, dir, ssd)
		if err := a.bigs.Download("second-2b", ""); err != nil {
			t.Fatal(err)
		}
		bigUntil(t, a, "second-2b", "ready", isState("ready"))
		folder := filepath.Join(dir, "models", "Second 2B")
		copied, mine := filepath.Join(t.TempDir(), "Second 2B"), filepath.Join(t.TempDir(), "Second-2B-Q8.gguf")
		if err := errors.Join(os.CopyFS(copied, os.DirFS(folder)), a.engines.AddCopy("second-2b", filepath.Join(copied, "second-2b-00001-of-00001.gguf")), os.WriteFile(mine, []byte("GGUF, a build of my own"), 0o644)); err != nil {
			t.Fatal(err)
		}
		yes := true
		if _, err := a.engines.SetLend("second-2b", &yes, nil); err != nil {
			t.Fatal(err)
		}
		if err := a.engines.Start(context.Background(), "second-2b", nil); err != nil {
			t.Fatal(err)
		}
		chimeras, _ := a.engines.Spec("second-2b")
		port := freePort(t)
		list, _ := json.Marshal([]map[string]any{{"id": "second-2b", "name": "Mine", "command": append(slices.Clone(chimeras.Command), "{model}"), "port": port, "model_paths": []string{mine}, "context": 32768}})
		time.Sleep(20 * time.Millisecond) // so that the file's time is another one
		if err := os.WriteFile(filepath.Join(dir, "engines.json"), list, 0o644); err != nil {
			t.Fatal(err)
		}
		s, _ := a.engines.Spec("second-2b")
		if loads, _ := s.modelPath(); s.Name != "Mine" || loads != mine || s.Lend || s.context() != 32768 {
			t.Errorf("theirs, %s, loads %s with %d tokens, shared: %t", s.Name, loads, s.context(), s.Lend)
		}
		if _, err := a.engines.SetContext("second-2b", 8192); err != nil {
			t.Fatal(err)
		}
		if theirsRuns {
			a.engines.Stop("second-2b")
			if err := a.engines.Start(context.Background(), "second-2b", nil); err != nil {
				t.Fatal(err)
			}
		}
		a.perf.Record(enginePrefix+"second-2b", ChatStats{EvalCount: 200, EvalDuration: 10e9})
		if r := bigRow(a, "second-2b"); r.Engine || !slices.Equal(r.Copies, []string{"this computer's drive"}) { // the page says what goes
			t.Errorf("its row: %+v", r)
		}
		if gone, err := a.bigs.Remove("second-2b"); err != nil || gone.Freed < 2*390_000 || gone.Left != "" || fileExists(folder) || fileExists(copied) {
			t.Errorf("%+v, %v; its copy is there: %t", gone, err, fileExists(copied))
		}
		if portBusy(chimeras.Port) || portBusy(port) != theirsRuns {
			t.Errorf("theirs ran (%t). Now Chimera's runs: %t, theirs: %t", theirsRuns, portBusy(chimeras.Port), portBusy(port))
		}
		var set map[string]engineSetting
		readKept(filepath.Join(dir, "engine-settings.json"), &set)
		if len(set) != 1 || set["second-2b"].Context != 8192 || a.perf.Get(enginePrefix+"second-2b").Runs != 1 {
			t.Errorf("what's kept of theirs: %+v, and %+v", set, a.perf.Get(enginePrefix+"second-2b"))
		}
		if !slices.Equal(ssd.forgot, []string{filepath.Join(folder, "second-2b-00001-of-00001.gguf")}) || !fileExists(mine) {
			t.Errorf("forgot %q; their file is there: %t", ssd.forgot, fileExists(mine))
		}
		a.engines.StopAll()
	}
}

// Why a download can't go on, in words that say what to do.
func TestWhyABigDownloadCantGoOn(t *testing.T) {
	quickBig(t)
	was := freeSpace
	freeSpace = func(string) int64 { return 5e9 }
	t.Cleanup(func() { freeSpace = was })
	a := bigApp(t, t.TempDir(), newFakeSSD(t, t.TempDir()))
	here := &bigModel{Name: "X", Dir: "/data/models/X", Files: []bigFile{{bigFileSpec: bigFileSpec{SaveAs: "x.gguf", Size: 40e9}}}}
	there := here.copy()
	there.Drive, there.Dir = "/Volumes/Fast One", "/Volumes/Fast One/X"
	trouble := func(err error) error {
		return fmt.Errorf("%w (%w)", errBigDrive, &fs.PathError{Op: "write", Path: "/data/models/X/x.gguf.incomplete", Err: err})
	}
	for _, c := range []struct {
		m    *bigModel
		err  error
		want string
	}{
		{here, errBigStop, ""}, {here, errBigQuit, ""}, {there, errBigGone, ""},
		{here, errBigFull, "This computer's drive is full: it needs 55 GB more. Make some room, then press Go on."},
		{there, errBigFormat, "Fast One's format can't hold files over 4 GB. Remove it here, then download it to another drive."},
		{here, errBigWrong, "A part of it came out wrong twice. Press Go on to fetch that part again. If it happens once more, try another drive."},
		{here, errBigOther, "Hugging Face has another file there now than the one Chimera knows."},
		{there, trouble(syscall.EACCES), "macOS doesn't let Chimera write on Fast One. Allow it in System Settings, under Privacy & Security, Files and Folders, then press Go on."},
		{here, trouble(syscall.EACCES), "Chimera isn't allowed to write in /data/models."},
		{there, trouble(syscall.EIO), "Fast One has trouble: " + syscall.EIO.Error() + ". Look after it, then press Go on."},
	} {
		if got := a.bigs.words(c.m, c.err); got != c.want {
			t.Errorf("%v: %q", c.err, got)
		}
	}
}

// A folder of its name that holds something else isn't touched, nor one that another of them has: it's "<name> 2" then.
func TestABigModelsFolderIsItsOwn(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	theseOffers(t, h.offerOf("first-1b", "A/B", 440, 300_000, 90_000), h.offerOf("second-2b", "A:B", 450, 300_000, 90_000), h.offerOf("third-3b", "Holiday", 460, 300_000, 90_000))
	models := filepath.Join(dir, "models")
	photo := filepath.Join(models, "Holiday", "beach.jpg")
	for _, f := range []string{photo, filepath.Join(models, "A-B", ".DS_Store")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	for _, id := range []string{"first-1b", "second-2b", "third-3b"} {
		if err := a.bigs.Download(id, ""); err != nil {
			t.Fatal(err)
		}
		if id == "first-1b" {
			a.bigs.StopGetting(id) // before anything came
		}
	}
	for id, want := range map[string]string{"second-2b": "A-B 2", "third-3b": "Holiday 2"} {
		bigUntil(t, a, id, "ready", isState("ready"))
		if m := a.bigs.find(id); m.Dir != filepath.Join(models, want) {
			t.Errorf("%s is in %s", id, m.Dir)
		}
	}
	if err := a.bigs.Download("first-1b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	if m := a.bigs.find("first-1b"); m.Dir != filepath.Join(models, "A-B") {
		t.Errorf("the first is in %s", m.Dir)
	}
	if got := inFolder(t, filepath.Dir(photo)); !slices.Equal(got, []string{"beach.jpg"}) {
		t.Errorf("beside the photo: %q", got)
	}
}

// A file that's gone from its page is said before the first byte of the others is fetched; a page that can't be reached
// just then is waited for. A file of another kind under one of the names isn't touched, and one that was taken away is
// fetched and checked again.
func TestWhatABigModelsFilesMeetOnTheirWay(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	o := h.offerOf("made-up-35b", "Made Up 35B", 470, 1_500_000, 90_000)
	theseOffers(t, o)
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	get := func() {
		t.Helper()
		if err := a.bigs.Download("made-up-35b", ""); err != nil {
			t.Fatal(err)
		}
	}
	h.gone.Store("mmproj-made-up")
	get()
	if r := bigUntil(t, a, "made-up-35b", "refused", isState("failed")); r.Say != "Hugging Face doesn't have this file any more." || h.sent.Load() > 2 {
		t.Errorf("%q after %d bytes", r.Say, h.sent.Load())
	}
	h.gone.Store("")
	h.down.Store(true)
	h.hold.Store(800_000)
	get()
	bigUntil(t, a, "made-up-35b", "waiting for the internet", func(r BigRow) bool { return r.Say == "Waiting for the internet…" })
	h.down.Store(false)
	bigUntil(t, a, "made-up-35b", "on its way", func(r BigRow) bool { return r.Done > 200_000 })
	a.bigs.StopGetting("made-up-35b")
	folder := filepath.Join(dir, "models", "Made Up 35B")
	eyes := filepath.Join(folder, "mmproj-made-up-35b.gguf")
	if err := os.WriteFile(eyes, []byte("another"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.hold.Store(0)
	get()
	r := bigUntil(t, a, "made-up-35b", "in trouble", isState("failed"))
	if b, _ := os.ReadFile(eyes); r.Say != "Another file called mmproj-made-up-35b.gguf is in "+folder+". Move it away, then press Go on." || string(b) != "another" {
		t.Errorf("%q, and the file says %q", r.Say, b)
	}
	if err := os.Remove(eyes); err != nil {
		t.Fatal(err)
	}
	get()
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, folder)
	a.bigs.change("made-up-35b", func(m *bigModel) { m.State = bigStopped }) // as it is when it was stopped once the first was checked
	if err := os.Remove(filepath.Join(folder, o.Builds[0].Files[0].SaveAs)); err != nil {
		t.Fatal(err)
	}
	get()
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, folder)
}

// Where one can't go, said before anything is set up; and the quick drives stand first, those with the most room before
// the others.
func TestWhereABigModelCantGo(t *testing.T) {
	quickBig(t)
	theseOffers(t, newBigHub(t).offerOf("made-up-35b", "Made Up 35B", 485, 300_000, 90_000))
	mount, _ := aDrive(t, "Fast One")
	a := bigApp(t, t.TempDir(), newFakeSSD(t, t.TempDir()))
	for to, want := range map[string]string{filepath.Join(filepath.Dir(mount), "Away"): "Away isn't plugged in any more.", mount: "Fast One can't be written to."} {
		if to == mount {
			if runtime.GOOS != "darwin" {
				continue
			}
			if err := os.Chmod(mount, 0o555); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.bigs.Download("made-up-35b", to); err == nil || err.Error() != want {
			t.Errorf("onto %s: %v", to, err)
		}
	}
	if err := os.Chmod(mount, 0o755); err != nil {
		t.Fatal(err)
	}
	bigDrives = func(context.Context, *DriveManager) []bigPlace {
		return []bigPlace{{To: mount + "1", Name: "Slow", Free: 9e12, Read: 1e9}, {To: mount + "2", Name: "Small", Free: 1e12}, {To: mount + "3", Name: "Big", Free: 3e12}, {To: mount, Name: "Quick", Free: 2e12, Read: 6e9}}
	}
	a.bigs.drive = mount
	_, places, err := a.bigs.places(context.Background(), "made-up-35b")
	var names []string
	for _, p := range places {
		if names = append(names, p.Name); p.Last != (p.To == mount) {
			t.Errorf("the last one went to Quick: %+v", p)
		}
	}
	if want := []string{"This computer's drive", "Quick", "Slow", "Big", "Small"}; err != nil || !slices.Equal(names, want) {
		t.Errorf("%q, want %q (%v)", names, want, err)
	}
}

// What the page may ask for: a drive that's offered and no other place, and models there are.
func TestTheBigModelsRoutes(t *testing.T) {
	quickBig(t)
	theseOffers(t, newBigHub(t).offerOf("made-up-35b", "Made Up 35B", 487, 300_000, 90_000))
	mount, _ := aDrive(t, "Fast One")
	offered := bigDrives
	a := bigApp(t, t.TempDir(), newFakeSSD(t, t.TempDir()))
	for _, c := range []struct {
		ask, body string
		drives    bool // Fast One is among those that are offered, not only there
		code      int
		says      string
	}{
		{"POST /api/big-models/made-up-35b/download", `{"to":` + strconv.Quote(mount) + `}`, false, 409, "That drive isn't plugged in any more."},
		{"POST /api/big-models/made-up-35b/download", `{"to":"/"}`, true, 409, "That drive isn't plugged in any more."},
		{"POST /api/big-models/made-up-35b/download", `{"to":`, true, 400, "bad request"},
		{"POST /api/big-models/nothing/download", `{}`, true, 409, "Chimera has forgotten that one. Press Add to look at its page again."},
		{"GET /api/big-models/nothing/places", "", true, 404, "Chimera has forgotten that one. Press Add to look at its page again."},
		{"GET /api/big-models/made-up-35b/places", "", true, 200, `"name":"Fast One"`},
		{"DELETE /api/big-models/made-up-35b", "", true, 404, "It's gone already."},
		{"POST /api/big-models/made-up-35b/uncopy", `{"path":"/nowhere/a.gguf"}`, true, 409, "It's gone already."},
		{"POST /api/big-models/add", `{"path":"notes.txt"}`, true, 409, "Give the file's whole path, from the top of the drive on."},
		{"POST /api/big-models/made-up-35b/download", `{"to":` + strconv.Quote(mount) + `}`, true, 200, `"ok":true`},
	} {
		bigDrives = func(context.Context, *DriveManager) []bigPlace { return nil }
		if c.drives {
			bigDrives = offered
		}
		method, path, _ := strings.Cut(c.ask, " ")
		rec, req := httptest.NewRecorder(), httptest.NewRequest(method, path, strings.NewReader(c.body))
		req.Host = "127.0.0.1"
		req.Header.Set("X-Chimera", "1")
		a.routes().ServeHTTP(rec, req)
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.says) {
			t.Errorf("%s %s: %d %s", c.ask, c.body, rec.Code, rec.Body)
		}
		if here := len(a.bigs.Rows()) > 0; here != (c.code == 200 && method == "POST") {
			t.Errorf("after %s %s: %+v", c.ask, c.body, a.bigs.Rows())
		}
	}
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	if m := a.bigs.find("made-up-35b"); m.Drive != mount {
		t.Errorf("it went to %s", m.Dir)
	}
}

// A drive that has trouble is looked at again a moment later: it may be over, or the drive was on its way out.
func TestADrivesTroubleIsLookedAtAgain(t *testing.T) {
	quickBig(t)
	bigSettle = 200 * time.Millisecond
	h := newBigHub(t)
	f := h.add("acme/Big-GGUF", "Big.gguf", 100_000, 480)
	a := bigApp(t, t.TempDir(), newFakeSSD(t, t.TempDir()))
	var away atomic.Bool
	was := bigMounted
	bigMounted = func(string) bool { return !away.Load() }
	t.Cleanup(func() { bigMounted = was })
	inTheWay := func() (*bigModel, *bigGet) { // something else than a folder is where its folder should be
		m := &bigModel{ID: "x", Drive: filepath.Join(t.TempDir(), "Fast One")}
		m.Dir = m.Drive + " X"
		if err := os.WriteFile(m.Dir, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return m, &bigGet{url: f.url(), part: filepath.Join(m.Dir, "Big.gguf.incomplete"), size: f.Size, sum: f.SHA256, line: newBigLine(), there: m.there}
	}
	m, g := inTheWay()
	soon := m.Dir
	time.AfterFunc(50*time.Millisecond, func() { _ = os.Remove(soon); _ = os.Mkdir(soon, 0o755) })
	if err := a.bigs.fetchOne(context.Background(), m, g); err != nil {
		t.Errorf("trouble that was over soon: %v", err)
	}
	m, g = inTheWay()
	time.AfterFunc(50*time.Millisecond, func() { away.Store(true) })
	if err := a.bigs.fetchOne(context.Background(), m, g); !errors.Is(err, errBigGone) {
		t.Errorf("a drive on its way out: %v", err)
	}
	m, _ = inTheWay() // it went while macOS asked the person about it
	m.Name, m.State = "X", bigGetting
	a.bigs.mu.Lock()
	a.bigs.models = append(a.bigs.models, m)
	a.bigs.mu.Unlock()
	m.Dir = filepath.Join(m.Drive, "X")
	if err := a.bigs.place(context.Background(), &bigRun{id: "x"}); !errors.Is(err, errBigGone) {
		t.Errorf("a drive that went before anything came: %v", err)
	}
	away.Store(false)
	bigSettle = time.Millisecond
	m, g = inTheWay()
	if err := a.bigs.fetchOne(context.Background(), m, g); !errors.Is(err, errBigDrive) {
		t.Errorf("trouble that stays: %v", err)
	}
	// One that stumbles now and then gets the file all the same, as long as something comes between.
	keep := bigKeep
	t.Cleanup(func() { bigKeep = keep })
	var asked, stumbled atomic.Int32
	bigKeep = func(f *os.File) error {
		if asked.Add(1)%4 == 0 {
			stumbled.Add(1)
			return &fs.PathError{Op: "sync", Path: f.Name(), Err: syscall.EIO}
		}
		return keep(f)
	}
	h.slow.Store(int64(20 * time.Millisecond))
	long, dir := h.add("acme/Big-GGUF", "Long.gguf", 1_000_000, 481), t.TempDir()
	if err := a.bigs.fetchOne(context.Background(), &bigModel{ID: "y", Dir: dir}, newBigGet(long, dir)); err != nil || stumbled.Load() < 3 {
		t.Errorf("a drive that stumbled %d times: %v", stumbled.Load(), err)
	}
	bigKeep = keep
	arrived(t, h, long, dir)
}

// On a computer that can't run them, the cards say why once and nothing is downloaded; what's here already can be removed.
func TestWhereBigModelsCantRun(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	theseOffers(t, h.offerOf("made-up-35b", "Made Up 35B", 170, 300_000, 90_000))
	ssd := newFakeSSD(t, t.TempDir())
	a := bigApp(t, dir, ssd)
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	ssd.mu.Lock()
	ssd.why = "Needs macOS 15 or newer"
	ssd.mu.Unlock()
	if v := a.bigs.View(); v.WhyNot != "Needs macOS 15 or newer" || len(v.Cards) != 1 {
		t.Errorf("%+v", v)
	}
	if len(a.engines.Views()) != 0 {
		t.Error("it's still an engine")
	}
	if r := bigRow(a, "made-up-35b"); r.State != "ready" || r.Engine {
		t.Errorf("its row: %+v", r)
	}
	if err := a.bigs.Download("other", ""); err == nil || err.Error() != "Needs macOS 15 or newer" {
		t.Error(err)
	}
	a.ssd = nil
	if v := a.bigs.View(); v.WhyNot != "This build of Chimera came without InferSSD, the program that runs these models." {
		t.Errorf("%q", v.WhyNot)
	}
	if gone, err := a.bigs.Remove("made-up-35b"); err != nil || gone.Freed < 390_000 {
		t.Errorf("%+v, %v", gone, err)
	}
}

// withDraft gives a made-up model a small one that writes ahead, as the pinned ones have it: found by its name beside
// the others.
func (h *bigHub) withDraft(o bigOffer, size int) bigOffer {
	f := h.add("acme/"+o.ID, "mtp-"+o.ID+".gguf", size, 999)
	f.Role = "draft"
	o.Builds[0].Files = append(o.Builds[0].Files, f)
	return o
}

// Drives' copy to a faster drive takes everything the model needs beside its parts, and it runs from there with its
// eyes, also once the drive it came to isn't there any more.
func TestABigModelIsCopiedWhole(t *testing.T) {
	quickBig(t)
	root, h := t.TempDir(), newBigHub(t)
	o := h.withDraft(h.offerOf("first-1b", "First 1B", 200, 400_000, 300_000, 90_000), 50_000)
	theseOffers(t, o)
	dir := filepath.Join(root, "Volumes", "Work", "Chimera")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	studioDisks(root, dir).install(t)
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	if err := a.bigs.Download("first-1b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	here, t7 := filepath.Join(dir, "models", "First 1B"), filepath.Join(root, "Volumes", "T7")
	asDrive(t, t7)
	hasAll(t, h, o, here)
	if n := len(a.bigs.find("first-1b").besides(filepath.Join(here, "first-1b-00001-of-00002.gguf"))); n != 2 {
		t.Fatalf("%d files go with it", n)
	}
	j, err := a.drives.CopyModel(context.Background(), "first-1b", t7)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJob(t, a.drives, j.ID); done.State != "done" || done.Total != 840_000 {
		t.Fatalf("%+v", done)
	}
	there := filepath.Join(t7, "First 1B")
	hasAll(t, h, o, there)
	loads := func(from string) {
		t.Helper()
		spec, _ := a.engines.Spec("first-1b")
		if p, _ := spec.modelPath(); filepath.Dir(p) != from {
			t.Errorf("it loads from %s", p)
		}
		if p, why := spec.visionPath(); p != filepath.Join(from, "mmproj-first-1b.gguf") || why != "" {
			t.Errorf("its eyes: %s, %q", p, why)
		}
	}
	loads(there)
	if r := bigRow(a, "first-1b"); !slices.Equal(r.Copies, []string{"T7"}) || r.State != "ready" {
		t.Errorf("its row: %+v", r)
	}
	if err := os.Rename(here, here+" away"); err != nil { // as if it had come to a drive that's away
		t.Fatal(err)
	}
	loads(there)
	if err := a.engines.Start(context.Background(), "first-1b", nil); err != nil {
		t.Fatal(err)
	}
	a.engines.Stop("first-1b")
	if err := errors.Join(os.Rename(here+" away", here), os.RemoveAll(there)); err != nil { // and the copy's drive
		t.Fatal(err)
	}
	loads(here)

	// Moved: copied there once more, then removed here.
	if j, err = a.drives.CopyModel(context.Background(), "first-1b", t7); err != nil {
		t.Fatal(err)
	}
	if done := waitJob(t, a.drives, j.ID); done.State != "done" {
		t.Fatalf("%+v", done)
	}
	firstIn := func(dir string) string { return filepath.Join(dir, "first-1b-00001-of-00002.gguf") }
	if _, err := a.bigs.RemoveCopy("first-1b", filepath.Join(root, "x.gguf")); err == nil {
		t.Error("a place it isn't in")
	}
	part2 := filepath.Join(there, "first-1b-00002-of-00002.gguf")
	if err := os.Rename(part2, part2+".x"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.bigs.RemoveCopy("first-1b", firstIn(here)); err == nil || err.Error() != "First 1B is nowhere else that Chimera can reach now, so this one stays." {
		t.Errorf("the copy isn't whole: %v", err)
	}
	if err := os.Rename(part2+".x", part2); err != nil {
		t.Fatal(err)
	}
	if err := a.engines.Start(context.Background(), "first-1b", nil); err != nil {
		t.Fatal(err)
	}
	if freed, err := a.bigs.RemoveCopy("first-1b", firstIn(here)); err != nil || freed < 840_000 {
		t.Errorf("%d, %v", freed, err)
	}
	if fileExists(here) {
		t.Errorf("left here: %q", inFolder(t, here))
	}
	loads(there)
	if r := bigRow(a, "first-1b"); r.Drive != "T7" || len(r.Copies) != 0 || !r.Engine || r.State != "ready" {
		t.Errorf("it moved: %+v", r)
	}
	if err := a.engines.Start(context.Background(), "first-1b", nil); err != nil {
		t.Error(err)
	}
	// And a copy of it goes without its first place noticing.
	if err := os.CopyFS(here, os.DirFS(there)); err != nil {
		t.Fatal(err)
	}
	if err := a.engines.AddCopy("first-1b", firstIn(here)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.bigs.RemoveCopy("first-1b", firstIn(here)); err != nil || fileExists(here) {
		t.Errorf("a copy: %v", err)
	}
	loads(there)
	hasAll(t, h, o, there)
}

// A copy has a folder of its own on the drive: not one that's there under its name, nor one that another model is to have,
// nor one beside another of theirs whose projector has the same name. So taking it off again deletes nothing but the copy.
func TestABigModelsCopyHasItsOwnFolder(t *testing.T) {
	quickBig(t)
	root := t.TempDir()
	theseOffers(t, newBigHub(t).offerOf("next", "Foo 35B 2", 205, 1000, 1000))
	dir, home, t7 := filepath.Join(root, "Volumes", "Work", "Chimera"), filepath.Join(root, "home", "Qwen"), filepath.Join(root, "Volumes", "T7")
	studioDisks(root, dir).install(t)
	asDrive(t, t7)
	put := func(at, name, words string) {
		t.Helper()
		testGGUF(t, filepath.Join(at, name), "qwen4exp", "", "", 4096, 0, 0, []testTensor{{"blk.0.ffn_up_exps.weight", 64}})
		if err := os.WriteFile(filepath.Join(at, "mmproj-F16.gguf"), []byte(words), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(home, "Foo-35B-Q4.gguf", "Foo's eyes")
	put(filepath.Join(t7, "Qwen"), "Bar-30B-Q4.gguf", "Bar's eyes")
	put(filepath.Join(t7, "Foo 35B"), "Foo-35B-Q4.gguf", "Foo's eyes") // the person's own copy
	theirs := os.DirFS(t7)
	was := map[string]string{}
	each := func(fn func(path, holds string)) {
		if err := fs.WalkDir(theirs, ".", func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := fs.ReadFile(theirs, p)
				fn(p, string(b))
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	each(func(p, holds string) { was[p] = holds })
	ssd := newFakeSSD(t, t.TempDir())
	ssd.facts["Foo-35B-Q4.gguf"] = ssdFacts{Kind: "qwen4exp", Name: "Foo 35B", Context: 131072, Always: 2e9, Experts: 24e9, PerToken: 5e8}
	a := bigApp(t, dir, ssd)
	got, err := a.bigs.AddFile(context.Background(), filepath.Join(home, "Foo-35B-Q4.gguf"), false)
	if err != nil {
		t.Fatal(err)
	}
	a.bigs.hold([]string{t7}) // the other one waits for its drive, and has no folder yet
	if err := a.bigs.Download("next", t7); err != nil {
		t.Fatal(err)
	}
	copied := func(id string) {
		t.Helper()
		j, err := a.drives.CopyModel(context.Background(), id, t7)
		if err != nil {
			t.Fatal(err)
		}
		if done := waitJob(t, a.drives, j.ID); done.State != "done" {
			t.Fatalf("%+v", done)
		}
	}
	copied(got.ID)
	there := filepath.Join(t7, "Foo 35B 3")
	if names := inFolder(t, there); !slices.Equal(names, []string{"Foo-35B-Q4.gguf", "mmproj-F16.gguf"}) {
		t.Errorf("copied: %q beside %q", names, inFolder(t, t7))
	}
	// Once more, where what's left of it is. The person gives an engine of theirs its id meanwhile: it isn't that one's copy.
	theirEngine := func(id string) {
		if err := os.WriteFile(filepath.Join(dir, "engines.json"), []byte(`[{"id":"`+id+`","name":"Mine","command":["/nowhere/run"],"port":8080,"model_paths":[`+strconv.Quote(filepath.Join(home, "Foo-35B-Q4.gguf"))+`]}]`), 0o644); err != nil {
			t.Error(err)
		}
	}
	if err := os.Remove(filepath.Join(there, "Foo-35B-Q4.gguf")); err != nil {
		t.Fatal(err)
	}
	copyHook = func(string, *copyItem) { theirEngine(got.ID) }
	t.Cleanup(func() { copyHook = nil })
	copied(got.ID)
	copyHook = nil
	if names := inFolder(t, t7); !slices.Equal(names, []string{"Foo 35B", "Foo 35B 3", "Qwen"}) {
		t.Errorf("copied again: %q", names)
	}
	if s, _ := a.engines.Spec(got.ID); s.Name != "Mine" || len(s.Copies) != 0 {
		t.Errorf("theirs has a copy: %+v", s)
	}
	if gone, err := a.bigs.Remove(got.ID); err != nil || gone.Left != "" || gone.Freed == 0 {
		t.Errorf("%+v, %v", gone, err)
	}
	now := map[string]string{}
	each(func(p, holds string) { now[p] = holds })
	if !reflect.DeepEqual(now, was) {
		t.Errorf("what was theirs on T7 isn't as it was: %d files, of %d", len(now), len(was))
	}

	// An engine of their own whose file has such a name takes its own file, and nothing that lies beside it.
	theirEngine("mine")
	copied("mine")
	if names := inFolder(t, filepath.Join(t7, "Qwen")); !slices.Equal(names, []string{"Bar-30B-Q4.gguf", "Foo-35B-Q4.gguf", "mmproj-F16.gguf"}) {
		t.Errorf("their own engine's copy: %q", names)
	}
	each(func(p, holds string) { now[p] = holds })
	if now["Qwen/mmproj-F16.gguf"] != "Bar's eyes" {
		t.Error("Bar's eyes went")
	}
}

// Ejecting a drive in Chimera first ends a download onto it, so that no file on it is open; the download waits, and goes
// on when the drive is back. Taking a stripe apart takes the models on it off Chimera, unless there's a copy elsewhere.
func TestDrivesTellTheBigModels(t *testing.T) {
	quickBig(t)
	root, h := t.TempDir(), newBigHub(t)
	first, second := h.offerOf("first-1b", "First 1B", 210, 2_500_000, 90_000), h.offerOf("second-2b", "Second 2B", 220, 300_000, 90_000)
	theseOffers(t, first, second)
	dir := filepath.Join(root, "Volumes", "Work", "Chimera")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := studioDisks(root, dir)
	f.install(t)
	stripe := filepath.Join(root, "Volumes", "EnvoyStripe")
	pull := asDrive(t, stripe)
	h.hold.Store(1_000_000)
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	if err := a.bigs.Download("first-1b", stripe); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "on its way", func(r BigRow) bool { return r.State == "getting" && r.Done > 300_000 })
	es := a.drives.List(context.Background(), true).Stripes[0]
	var state string
	var plug func()
	f.mu.Lock()
	f.do = func(args []string) error {
		if state == "" { // the first command: everything on it is closed by now
			state = bigRow(a, "first-1b").State
			a.bigs.mu.Lock()
			if a.bigs.run != nil {
				state += ", and still at it"
			}
			a.bigs.mu.Unlock()
			plug = pull()
		}
		return nil
	}
	f.mu.Unlock()
	j, err := a.drives.Eject(context.Background(), es.UUID, "", es.Key, false)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJob(t, a.drives, j.ID); done.State != "done" || state != "drive" {
		t.Fatalf("%+v; as it was ejected the download was %q", done, state)
	}
	bigUntil(t, a, "first-1b", "waiting for its drive", isState("drive"))
	h.hold.Store(0)
	plug()
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	hasAll(t, h, first, filepath.Join(stripe, "First 1B"))
	if err := a.bigs.Download("second-2b", stripe); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "second-2b", "ready", isState("ready"))

	// One of the two was copied to this computer's own drive before the stripe is taken apart.
	copied := filepath.Join(dir, "copies", "Second 2B")
	if err := os.CopyFS(copied, os.DirFS(filepath.Join(stripe, "Second 2B"))); err != nil {
		t.Fatal(err)
	}
	if err := a.engines.AddCopy("second-2b", filepath.Join(copied, "second-2b-00001-of-00001.gguf")); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.do = func(args []string) error {
		if strings.Join(args[:2], " ") == "appleRAID delete" {
			f.raid.Sets = f.raid.Sets[1:]
			f.drop("disk6", "disk7")
			f.disk("disk4").Partitions[1].Content = "Apple_RAID_Offline"
			f.disk("disk5").Partitions[1].Content = "Apple_RAID_Offline"
			return os.RemoveAll(stripe)
		}
		return nil
	}
	f.mu.Unlock()
	es = a.drives.List(context.Background(), true).Stripes[0]
	if j, err = a.drives.Split(context.Background(), es.UUID, es.Key, true); err != nil {
		t.Fatal(err)
	}
	if done := waitJob(t, a.drives, j.ID); done.State != "done" {
		t.Fatalf("%+v", done)
	}
	if rows := a.bigs.Rows(); len(rows) != 1 || rows[0].ID != "second-2b" || rows[0].State != "ready" || rows[0].Drive != "" || len(rows[0].Copies) != 0 {
		t.Errorf("after it was taken apart: %+v", rows)
	}
	if s, ok := a.engines.Spec("second-2b"); !ok || len(s.ModelPaths) != 1 || filepath.Dir(s.ModelPaths[0]) != copied {
		t.Errorf("the one with a copy: %+v", s)
	}
	if _, ok := a.engines.Spec("first-1b"); ok {
		t.Error("the one that was only there is still an engine")
	}
}

// When macOS can't take a stripe apart, or make one, the models on its drives stay, with what was set for them, and so do
// the copies of the person's own engines: but for those on a drive that it had erased by then. A download onto one of them
// has let go of its files before macOS tries, and goes on afterwards.
func TestDrivesThatWerentErasedKeepTheirModels(t *testing.T) {
	quickBig(t)
	root, h := t.TempDir(), newBigHub(t)
	first, second, third := h.offerOf("first-1b", "First 1B", 230, 2_500_000, 90_000), h.offerOf("second-2b", "Second 2B", 240, 300_000, 90_000), h.offerOf("third-3b", "Third 3B", 250, 300_000, 90_000)
	theseOffers(t, first, second, third)
	dir := filepath.Join(root, "Volumes", "Work", "Chimera")
	f := studioDisks(root, dir)
	f.install(t)
	stripe, t7, camera := filepath.Join(root, "Volumes", "EnvoyStripe"), filepath.Join(root, "Volumes", "T7"), filepath.Join(root, "Volumes", "CAMERA")
	for _, mount := range []string{stripe, t7, camera} {
		asDrive(t, mount)
	}
	theirs := map[string]string{} // copies of an engine of their own, by drive
	for _, mount := range []string{stripe, t7, camera} {
		theirs[mount] = filepath.Join(mount, "mine.gguf")
		if err := os.WriteFile(theirs[mount], []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, "engines.json"), []byte(`[{"id":"mine","name":"Mine","command":["/nowhere/run"],"port":8080,"model_paths":["/nowhere/mine.gguf"]}]`), 0o644)); err != nil {
		t.Fatal(err)
	}
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	get := func(id, to string) {
		t.Helper()
		if err := a.bigs.Download(id, to); err != nil {
			t.Fatal(err)
		}
		bigUntil(t, a, id, "ready", isState("ready"))
	}
	get("second-2b", stripe)
	get("third-3b", t7)
	yes := true
	for _, id := range []string{"second-2b", "third-3b"} {
		if _, err := a.engines.SetLend(id, &yes, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range theirs {
		if err := a.engines.AddCopy("mine", p); err != nil {
			t.Fatal(err)
		}
	}
	onIt := func(mount string) {
		t.Helper()
		h.anew()
		h.hold.Store(1_000_000)
		if err := a.bigs.Download("first-1b", mount); err != nil {
			t.Fatal(err)
		}
		bigUntil(t, a, "first-1b", "on its way", func(r BigRow) bool { return r.State == "getting" && r.Done > 300_000 })
	}
	// fails has diskutil do no more than that, and then give up; whatever it does, nothing is being written there.
	fails := func(done func()) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.do = func(args []string) error {
			a.bigs.mu.Lock()
			if a.bigs.run != nil {
				t.Errorf("%s is still written to as diskutil %s", a.bigs.run.id, args[1])
			}
			a.bigs.mu.Unlock()
			if done != nil {
				done()
			}
			h.hold.Store(0)
			return errors.New("The disk could not be unmounted")
		}
	}
	failed := func(j *DriveJob, err error, want string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if done := waitJob(t, a.drives, j.ID); done.State != "failed" || done.Error != want+": The disk could not be unmounted" {
			t.Fatalf("%+v", done)
		}
	}
	are := func(when string, copies []string, ids ...string) {
		t.Helper()
		var got []string
		for _, r := range a.bigs.Rows() {
			got = append(got, r.ID)
			if s, ok := a.engines.Spec(r.ID); r.ID != "first-1b" && (!ok || !s.Lend) {
				t.Errorf("%s: %s is an engine (%t), shared (%t)", when, r.ID, ok, s.Lend)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, ids) {
			t.Errorf("%s, Chimera has %q, want %q", when, got, ids)
		}
		s, _ := a.engines.Spec("mine")
		slices.Sort(s.Copies)
		slices.Sort(copies)
		if !slices.Equal(s.Copies, copies) {
			t.Errorf("%s, copies of theirs: %q, want %q", when, s.Copies, copies)
		}
	}
	split := func() (*DriveJob, error) {
		es := a.drives.List(context.Background(), true).Stripes[0]
		return a.drives.Split(context.Background(), es.UUID, es.Key, true)
	}

	onIt(stripe)
	fails(nil)
	j, err := split()
	failed(j, err, "macOS couldn't take EnvoyStripe apart")
	bigUntil(t, a, "first-1b", "ready after all", isState("ready"))
	are("with the stripe as it was", []string{theirs[stripe], theirs[t7], theirs[camera]}, "first-1b", "second-2b", "third-3b")
	if _, err := a.bigs.Remove("first-1b"); err != nil {
		t.Fatal(err)
	}

	onIt(camera)
	fails(func() { // T7 is erased, and the camera's drive isn't
		d := f.disk("disk8")
		d.Partitions = []duPart{{DeviceIdentifier: "disk8s1", Content: "Apple_RAID", DiskUUID: "N1", Size: d.Size}}
		f.drop("disk9")
	})
	v := a.drives.List(context.Background(), true)
	var picks []drivePick
	for _, id := range []string{"disk8", "disk11"} {
		dv, _ := findAnyDrive(v, id)
		picks = append(picks, drivePick{id, dv.Key})
	}
	j, err = a.drives.MakeStripe(context.Background(), "Fast", picks)
	failed(j, err, "macOS couldn't make the stripe")
	bigUntil(t, a, "first-1b", "ready after all", isState("ready"))
	are("with T7 erased", []string{theirs[stripe], theirs[camera]}, "first-1b", "second-2b")

	// The stripe is gone when it gives up, and another drive has the number one of its drives had: that one isn't erased.
	fails(func() {
		f.raid.Sets = f.raid.Sets[1:]
		f.drop("disk4", "disk5", "disk6", "disk7")
		f.disk("disk13").DeviceIdentifier = "disk4"
		f.ext = []string{"disk4", "disk8", "disk11", "disk12"}
		f.infos["disk4"] = duInfo{DeviceIdentifier: "disk4", MediaName: "Another", BusProtocol: "USB", VirtualOrPhysical: "Physical"}
	})
	j, err = split()
	failed(j, err, "macOS couldn't take EnvoyStripe apart")
	are("with the stripe's drives unplugged", []string{theirs[stripe], theirs[camera]}, "first-1b", "second-2b")
}

// The drive with a model's other copy isn't plugged in as the one it was on is erased: it waits for that drive then, with
// what was set for it, also when the person has given an engine of their own its id meanwhile.
func TestAStripeIsTakenApartWhileTheCopyIsAway(t *testing.T) {
	for _, theirs := range []bool{false, true} {
		quickBig(t)
		root, h := t.TempDir(), newBigHub(t)
		o := h.offerOf("second-2b", "Second 2B", 260, 300_000, 90_000)
		theseOffers(t, o)
		dir := filepath.Join(root, "Volumes", "Work", "Chimera")
		f := studioDisks(root, dir)
		f.install(t)
		stripe, t7 := filepath.Join(root, "Volumes", "EnvoyStripe"), filepath.Join(root, "Volumes", "T7")
		asDrive(t, stripe)
		pull := asDrive(t, t7)
		ssd := newFakeSSD(t, t.TempDir())
		a := bigApp(t, dir, ssd)
		if err := a.bigs.Download("second-2b", stripe); err != nil {
			t.Fatal(err)
		}
		bigUntil(t, a, "second-2b", "ready", isState("ready"))
		j, err := a.drives.CopyModel(context.Background(), "second-2b", t7)
		if err != nil {
			t.Fatal(err)
		}
		if done := waitJob(t, a.drives, j.ID); done.State != "done" {
			t.Fatalf("%+v", done)
		}
		yes := true
		if _, err := a.engines.SetLend("second-2b", &yes, nil); err != nil {
			t.Fatal(err)
		}
		engines := filepath.Join(dir, "engines.json")
		taken := func() { // its id
			if theirs {
				if err := os.WriteFile(engines, []byte(`[{"id":"second-2b","name":"Mine","command":["/nowhere/run"],"port":8080,"model_paths":["/nowhere/mine.gguf"]}]`), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		taken()
		plug := pull()
		f.mu.Lock()
		f.do = func(args []string) error {
			if strings.Join(args[:2], " ") == "appleRAID delete" {
				f.raid.Sets = f.raid.Sets[1:]
				f.drop("disk6", "disk7")
				return os.RemoveAll(stripe)
			}
			return nil
		}
		f.mu.Unlock()
		es := a.drives.List(context.Background(), true).Stripes[0]
		if j, err = a.drives.Split(context.Background(), es.UUID, es.Key, true); err != nil {
			t.Fatal(err)
		}
		if done := waitJob(t, a.drives, j.ID); done.State != "done" {
			t.Fatalf("%+v", done)
		}
		if r := bigRow(a, "second-2b"); r.State != "ready" || r.Drive != "T7" || !r.Away || r.Engine == theirs || r.Copies != nil {
			t.Errorf("theirs has its id (%t); with its copy away: %+v", theirs, r)
		}
		plug()
		if theirs {
			if err := os.Remove(engines); err != nil {
				t.Fatal(err)
			}
		}
		hasAll(t, h, o, filepath.Join(t7, "Second 2B"))
		s, _ := a.engines.Spec("second-2b")
		if loads, _ := s.modelPath(); filepath.Dir(loads) != filepath.Join(t7, "Second 2B") || !s.Lend || len(s.Copies) != 0 {
			t.Errorf("once that's back: %s, shared: %t, copies %q", loads, s.Lend, s.Copies)
		}
		// And T7 erased too: there's nothing left of it, nor of what was set.
		taken()
		a.bigs.erased([]string{t7})
		set := map[string]engineSetting{}
		readKept(filepath.Join(dir, "engine-settings.json"), &set)
		if len(set) != 0 || len(a.bigs.Rows()) != 0 || !slices.Equal(ssd.forgot, []string{filepath.Join(t7, "Second 2B", "second-2b-00001-of-00001.gguf")}) {
			t.Errorf("theirs has its id (%t); erased for good: %+v, %+v, forgot %q", theirs, set, a.bigs.Rows(), ssd.forgot)
		}
	}
}

// A model's file that the person has is used where it is, with what lies beside it, once it's sure that it can work;
// one that can't is refused in words that say what to do. Taking it off Chimera leaves it alone.
func TestAModelFileTheyHave(t *testing.T) {
	quickBig(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	theseOffers(t, newBigHub(t).offerOf("first-1b", "First 1B", 400, 1000, 1000))
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), []byte(`[{"id":"mine","name":"Mine","command":["/nowhere/run"],"port":8080,"model_paths":["`+filepath.Join(home, "used.gguf")+`"]}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	ssd := newFakeSSD(t, t.TempDir())
	a := bigApp(t, dir, ssd)
	gguf := func(name, arch string, facts ssdFacts) string {
		p := filepath.Join(home, name)
		testGGUF(t, p, arch, "", "", 4096, 0, 0, []testTensor{{"blk.0.ffn_up_exps.weight", 64}})
		if facts.Kind != "" {
			ssd.facts[filepath.Base(p)] = facts
		}
		return p
	}
	good := ssdFacts{Kind: "qwen4exp", Name: "Kolibri 90B", Context: 131072, Always: 2e9, Experts: 40e9, PerToken: 8e8, Thinking: []string{"off", "low", "medium", "high"}, ThinkingOff: "no_think"}
	plain, slow := good, good
	plain.Name, plain.Experts, plain.PerToken = "Solid 70B", 0, 0
	slow.Name, slow.Experts, slow.PerToken = "Giant", 900e9, 40e9
	gguf("used.gguf", "qwen4exp", good)
	gguf("Parts/m-00001-of-00003.gguf", "qwen4exp", good)
	gguf("Parts/m-00002-of-00003.gguf", "qwen4exp", good)
	gguf("Two/a.gguf", "qwen4exp", good)
	gguf("Two/b.gguf", "qwen4exp", good)
	gguf("eyes.gguf", "clip", good)
	gguf("odd.gguf", "made-up", ssdFacts{})
	gguf("solid.gguf", "llama", plain)
	gguf("giant.gguf", "qwen4exp", slow)
	gguf("mmproj-x.gguf", "clip", good)
	gguf("mtp-x.gguf", "qwen4exp", good)
	if err := errors.Join(os.WriteFile(filepath.Join(home, "apart.gguf"), ggufBytes(t, "qwen4exp", 0, 0, map[string]any{"qwen4exp.ple.layers": 2}, testTensor{"blk.0.ffn_up_exps.weight", 64}), 0o644), os.Mkdir(filepath.Join(home, "Empty"), 0o755), os.WriteFile(filepath.Join(home, "notes.txt"), []byte("x"), 0o644),
		os.WriteFile(filepath.Join(home, "torn.gguf"), []byte("GGUF\x03\x00"), 0o644), os.WriteFile(filepath.Join(home, "other.gguf"), []byte("PK\x03\x04 something else altogether"), 0o644)); err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"":                               "Pick a model's file first.",
		"models/a.gguf":                  "Give the file's whole path, from the top of the drive on.",
		"~/nothing.gguf":                 "There's no file at that place.",
		"/Volumes/Nowhere At All/a.gguf": "Nowhere At All isn't plugged in.",
		"~/notes.txt":                    "This isn't a model file Chimera can run. It needs a file that ends in .gguf.",
		"~/torn.gguf":                    "InferSSD can't read this file. It may be made for another program, or cut short.",
		"~/other.gguf":                   "InferSSD can't read this file. It may be made for another program, or cut short.",
		"~/Parts/m-00002-of-00003.gguf":  "This is part 2 of 3. Pick part 1, with the others beside it.",
		"~/Parts/m-00001-of-00003.gguf":  "Part 3 of 3 is missing: m-00003-of-00003.gguf.",
		"~/Two":                          "There are several models in that folder. Pick the file of the one you want.",
		"~/Empty":                        "There's no model file in that folder. It needs one that ends in .gguf.",
		"~/mmproj-x.gguf":                "This is only a helper file of a model. Pick the model's own file.",
		"~/mtp-x.gguf":                   "This is only a helper file of a model. Pick the model's own file.",
		"~/eyes.gguf":                    "This is only a helper file of a model. Pick the model's own file.",
		"~/apart.gguf":                   errBigTable.Error(),
		"~/odd.gguf":                     "InferSSD doesn't know this kind of model yet (made-up).",
		"~/solid.gguf":                   "This model needs all of itself for every word, so the SSD can't help. It needs 2.5 GB of memory: try it in Ollama.",
		"~/used.gguf":                    "Mine uses that file already.",
		" \"~/used.gguf\" ":              "Mine uses that file already.",
	} {
		if got, err := a.bigs.AddFile(context.Background(), in, false); err == nil || err.Error() != want {
			t.Errorf("%q: %+v, %v; want %q", in, got, err, want)
		}
	}
	if len(a.bigs.Rows()) != 0 || fileExists(filepath.Join(dir, "big-models.json")) {
		t.Errorf("something was set up: %+v", a.bigs.Rows())
	}

	// One that would be too slow is asked about, not refused.
	got, err := a.bigs.AddFile(context.Background(), "~/giant.gguf", false)
	if err != nil || got.ID != "" || !regexp.MustCompile(`^Giant would write only (less than a word|about \w+ words?) a second here\. Use it anyway\?$`).MatchString(got.Ask) {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err = a.bigs.AddFile(context.Background(), "~/giant.gguf", true); err != nil || got.ID != "giant" {
		t.Errorf("anyway: %+v, %v", got, err)
	}

	// The real thing: a folder with its parts, its eyes and its draft head, given as a file dragged into the field is.
	parts := []string{gguf("My Models/Kolibri-90B-Q4_K_M-00001-of-00002.gguf", "qwen4exp", good), gguf("My Models/Kolibri-90B-Q4_K_M-00002-of-00002.gguf", "qwen4exp", good),
		gguf("My Models/mmproj-Kolibri-90B.gguf", "clip", good), gguf("My Models/mmproj-Other.gguf", "clip", good), gguf("My Models/mtp-Kolibri-90B.gguf", "qwen4exp", good)}
	got, err = a.bigs.AddFile(context.Background(), "file://"+strings.ReplaceAll(filepath.Dir(parts[0]), " ", "%20"), false)
	if err != nil || got.ID != "kolibri-90b" || got.Name != "Kolibri 90B" {
		t.Fatalf("%+v, %v", got, err)
	}
	s, _ := a.engines.Spec("kolibri-90b")
	if !s.Installed || s.ModelPaths[0] != parts[0] || s.Vision != parts[2] || s.ParamsB != 90 || !slices.Equal(s.Thinking, good.Thinking) || s.DefaultThinking != "medium" || s.ThinkingOff != "no_think" {
		t.Errorf("its engine: %+v", s)
	}
	r := bigRow(a, "kolibri-90b")
	if !r.Own || !r.Engine || r.State != "ready" || r.Bytes == 0 || len(a.bigs.find("kolibri-90b").besides(parts[0])) != 2 {
		t.Errorf("its row: %+v", r)
	}
	if f := a.engines.Run(context.Background(), "kolibri-90b", []ChatMessage{{Role: "user", Content: "hi"}}, "low", func(genEvent) {}); f.Type != "done" {
		t.Errorf("its answer: %+v", f)
	}
	if _, err := a.bigs.AddFile(context.Background(), parts[0], false); err == nil || err.Error() != "Kolibri 90B uses that file already." {
		t.Errorf("twice: %v", err)
	}
	// Copied to another drive, the copy can go and the person's own can't.
	copied := filepath.Join(t.TempDir(), "Kolibri 90B")
	if err := errors.Join(os.CopyFS(copied, os.DirFS(filepath.Dir(parts[0]))), a.engines.AddCopy("kolibri-90b", filepath.Join(copied, filepath.Base(parts[0])))); err != nil {
		t.Fatal(err)
	}
	if r := bigRow(a, "kolibri-90b"); r.Runs != nil {
		t.Errorf("nobody else runs from it: %+v", r)
	}
	engines := filepath.Join(dir, "engines.json")
	was, _ := os.ReadFile(engines)
	theirs, _ := json.Marshal([]EngineSpec{{ID: "mine", Name: "Mine", Command: []string{"/nowhere/run"}, Port: 8080, ModelPaths: parts[:1]},
		{ID: "fast", Name: "Fast", Command: []string{"/nowhere/run"}, Port: 8081, ModelPaths: []string{filepath.Join(copied, filepath.Base(parts[0]))}}})
	for i, list := range [][]byte{theirs, was} { // engines of theirs that run from their own file, and from the copy, which goes with it
		at := time.Now().Add(time.Duration(i+1) * time.Second)
		if err := errors.Join(os.WriteFile(engines, list, 0o644), os.Chtimes(engines, at, at)); err != nil {
			t.Fatal(err)
		}
		if r := bigRow(a, "kolibri-90b"); i == 0 && !slices.Equal(r.Runs, []string{"Fast"}) || i == 1 && r.Runs != nil {
			t.Errorf("who runs from what goes with it: %+v", r)
		}
	}
	for at, want := range map[string]string{parts[0]: "That's your own file: it stays where it is.", "/nowhere/a.gguf": "There's no copy of it in that place any more."} {
		if _, err := a.bigs.RemoveCopy("kolibri-90b", at); err == nil || err.Error() != want {
			t.Errorf("a copy at %s: %v", at, err)
		}
	}
	if freed, err := a.bigs.RemoveCopy("kolibri-90b", filepath.Join(copied, filepath.Base(parts[0]))); err != nil || freed == 0 || fileExists(filepath.Join(copied, filepath.Base(parts[0]))) || !fileExists(parts[0]) {
		t.Errorf("its copy: %d, %v", freed, err)
	}
	// Another build of it has a name of its own.
	again := gguf("Kolibri-90B-Q8_0.gguf", "qwen4exp", good)
	if got, err = a.bigs.AddFile(context.Background(), again, false); err != nil || got.Name != "Kolibri-90B-Q8_0" || got.ID != "kolibri-90b-q8-0" {
		t.Errorf("another build: %+v, %v", got, err)
	}
	// It's there after a restart, and gone without a trace on the drive but its own files.
	a.bigs.StopAll()
	a.engines.StopAll()
	b := bigApp(t, dir, ssd)
	if len(b.bigs.Rows()) != 3 || !bigRow(b, "kolibri-90b").Engine {
		t.Fatalf("after a restart: %+v", b.bigs.Rows())
	}
	for _, id := range []string{"kolibri-90b", "kolibri-90b-q8-0", "giant"} {
		if gone, err := b.bigs.Remove(id); err != nil || !gone.Own || gone.Freed != 0 {
			t.Errorf("%s: %+v, %v", id, gone, err)
		}
	}
	for _, p := range append(parts, again) {
		if !fileExists(p) {
			t.Errorf("%s is gone", p)
		}
	}
	if len(b.engines.Views()) != 1 {
		t.Errorf("%+v", b.engines.Views())
	}
}

// A file of theirs that is one of the list says so on its card, and no two have one name.
func TestAFileOfTheirsThatsInTheList(t *testing.T) {
	quickBig(t)
	o := newBigHub(t).offerOf("made-up-35b", "Made Up 35B", 495, 300_000, 90_000)
	theseOffers(t, o)
	ssd := newFakeSSD(t, t.TempDir())
	a := bigApp(t, t.TempDir(), ssd)
	for i, want := range []string{"My own", "made-up-35B-Q4_0", "made-up-35B-Q4_0 2"} { // as it calls itself, else as it's called, else with a number
		at := filepath.Join(t.TempDir(), "made-up-35B-Q4_0.gguf")
		testGGUF(t, at, "qwen4exp", "", "", 4096, 0, 0, []testTensor{{"blk.0.ffn_up_exps.weight", 64 + i}})
		ssd.facts[filepath.Base(at)] = ssdFacts{Kind: "qwen4exp", Name: "My own", Context: 131072, Always: 2e9, Experts: 24e9, PerToken: 5e8}
		if got, err := a.bigs.AddFile(context.Background(), at, false); err != nil || got.Name != want {
			t.Errorf("%+v, %v; want %s", got, err, want)
		}
	}
	if c := a.bigs.View().Cards[0]; c.Here != "yours" || c.HereAs != "made-up-35B-Q4_0 2" {
		t.Errorf("its card: %+v", c)
	}
	// How fast this computer's own drive was when it was tested counts until InferSSD has measured it, for that drive only.
	a.drives.mu.Lock()
	a.drives.speeds = map[string]SpeedResult{"internal": {Read: 4.5e9}}
	a.drives.mu.Unlock()
	if v, w := a.bigs.driveSpeed("", a.sys), a.bigs.driveSpeed("/Volumes/Fast One/x.gguf", a.sys); v != 4.5 || w != 6 {
		t.Errorf("its own drive reads %v GB a second, another %v", v, w)
	}
	ssd.speed = 7
	if v := a.bigs.driveSpeed("", a.sys); v != 7 {
		t.Errorf("measured: %v GB a second", v)
	}
}

// What the row of a download says while it waits, and for whom.
func TestWhatADownloadWaitsFor(t *testing.T) {
	row := func(r *bigRun) BigRow {
		v := BigRow{Drive: "Fast One", Bytes: 1000}
		r.row(&v)
		return v
	}
	r := &bigRun{phase: "place", since: time.Now(), line: newBigLine()}
	if v := row(r); v.State != "getting" || v.Say != "" {
		t.Errorf("just begun: %+v", v)
	}
	r.since = time.Now().Add(-4 * time.Second)
	if v := row(r); v.Say != "Waiting for Fast One. If macOS asks whether Chimera may use it, click Allow." {
		t.Errorf("%q", v.Say)
	}
	r.phase, r.there, r.get = "get", 100, &bigGet{}
	r.get.have.Store(300)
	for _, c := range []struct {
		err  error
		want string
	}{
		{errors.New("cut off"), `^Waiting for the internet…$`},
		{errBigLater{msg: "503"}, `^Waiting for Hugging Face…$`},
		{errBigLater{msg: "429", after: 2 * time.Second, slow: true}, `^Waiting for Hugging Face…$`},
		{errBigLater{msg: "429", after: 10 * time.Minute, slow: true}, `^Hugging Face asked for a pause\. It goes on at \d{1,2}:\d\d [AP]M\.$`},
	} {
		r.line = newBigLine()
		r.line.bad(0, c.err)
		if v := row(r); !regexp.MustCompile(c.want).MatchString(v.Say) || v.Done != 400 || v.Rate != 0 {
			t.Errorf("%v: %+v", c.err, v)
		}
	}
	r.line = newBigLine()
	at := time.Now()
	r.line.look(at.Add(-10 * time.Second))
	r.line.came.Store(200)
	r.line.look(at)
	if v := row(r); v.Rate != 20 || v.Left != 30 || v.Say != "" { // 600 to go at 20 a second
		t.Errorf("under way: %+v", v)
	}
}

// What a person sets for one of these is kept as for their own engines: in engine-settings.json, never in engines.json.
func TestABigModelsSettings(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	theseOffers(t, h.offerOf("made-up-35b", "Made Up 35B", 500, 300_000, 90_000))
	ssd := newFakeSSD(t, t.TempDir())
	a := bigApp(t, dir, ssd)
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	v := engineView(t, a, "made-up-35b")
	if v.Context != 32768 || v.MaxContext != 131072 || v.Lend || !slices.Equal(v.Thinking, []string{"off", "low", "high"}) || v.DefaultThinking != "low" {
		t.Errorf("on a Mac with 24 GB: %+v", v)
	}
	if _, err := a.engines.SetContext("made-up-35b", 65536); err != nil {
		t.Error(err)
	}
	if _, err := a.engines.SetContext("made-up-35b", 262144); err == nil || strings.Contains(err.Error(), "engines.json") {
		t.Errorf("a window it can't have here: %v", err)
	}
	yes := true
	if _, err := a.engines.SetLend("made-up-35b", &yes, nil); err != nil {
		t.Error(err)
	}
	if ms := a.engines.Lent(); len(ms) != 1 || ms[0].Name != "made-up-35b" || !ms[0].ByNameOnly || ms[0].ParamsB != 35 {
		t.Errorf("what the network is offered: %+v", ms)
	}
	b := bigApp(t, dir, ssd)
	if v = engineView(t, b, "made-up-35b"); v.Context != 32768 || v.Limit != 65536 || !v.Lend { // chats start small and grow to that (engine_ladder.go)
		t.Errorf("after a restart: %+v", v)
	}
	if fileExists(filepath.Join(dir, "engines.json")) {
		t.Error("engines.json was written")
	}
	// Where its chats can't grow either, it says so in the same words, not with a file the person never wrote.
	o := h.offerOf("small-9b", "Small 9B", 505, 300_000, 90_000)
	o.Builds[0].KVKB = 64
	theseOffers(t, o)
	c := bigApp(t, t.TempDir(), newFakeSSD(t, t.TempDir()))
	c.sys.RAMGB = 16
	if err := c.bigs.Download("small-9b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, c, "small-9b", "ready", isState("ready"))
	if _, err := c.engines.SetContext("small-9b", 65536); err == nil || err.Error() != "Small 9B holds at most 32K tokens on this computer." {
		t.Errorf("a window it can't have on a small Mac: %v", err)
	}
}

// Skip this: everything is here, so it's ready at once, and its first start measures instead.
func TestSkippingTheMeasuring(t *testing.T) {
	quickBig(t)
	h := newBigHub(t)
	theseOffers(t, h.offerOf("made-up-35b", "Made Up 35B", 510, 300_000, 90_000))
	ssd := newFakeSSD(t, t.TempDir())
	ssd.takes, ssd.lingers = time.Minute, 100*time.Millisecond
	a := bigApp(t, t.TempDir(), ssd)
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "being measured for", func(r BigRow) bool { return r.Say == bigMeasuring })
	skipped := make(chan struct{})
	go func() { defer close(skipped); a.bigs.StopGetting("made-up-35b") }()
	if r := bigUntil(t, a, "made-up-35b", "ready", func(r BigRow) bool {
		if r.State == "stopped" { // that's said of one that isn't all here
			t.Error("skipping this stopped it")
		}
		return r.State == "ready"
	}); !r.Engine {
		t.Errorf("%+v", r)
	}
	<-skipped
	// One that can't be measured is here all the same.
	if _, err := a.bigs.Remove("made-up-35b"); err != nil {
		t.Fatal(err)
	}
	ssd.mu.Lock()
	ssd.takes, ssd.fails, ssd.tried = 0, errors.New("made up"), 0
	ssd.mu.Unlock()
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	if r := bigUntil(t, a, "made-up-35b", "ready", isState("ready")); !r.Engine || ssd.tried != 1 {
		t.Errorf("tried %d times: %+v", ssd.tried, r)
	}
}

// realDrive is a small disk image in that format, mounted as a drive of that name in a folder of the test's own
// (CHIMERA_TEST_DISK=1). pull takes it away as somebody who pulls out its cable, plug brings it back.
func realDrive(t *testing.T, format, name string, mb int) (mount string, pull, plug func()) {
	t.Helper()
	if os.Getenv("CHIMERA_TEST_DISK") != "1" {
		t.Skip("set CHIMERA_TEST_DISK=1 to try it on a disk image")
	}
	dir := t.TempDir()
	mount, image := filepath.Join(dir, name), filepath.Join(dir, "image.dmg")
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("/usr/bin/hdiutil", args...).CombinedOutput(); err != nil {
			t.Fatalf("hdiutil %q: %v\n%s", args, err, out)
		}
	}
	there := false
	plug = func() { run("attach", image, "-nobrowse", "-noautoopen", "-mountpoint", mount); there = true }
	pull = func() { there = false; run("detach", mount, "-force") }
	run("create", "-size", fmt.Sprintf("%dm", mb), "-fs", format, "-volname", strings.ToUpper(strings.ReplaceAll(name, " ", "")), image)
	plug()
	t.Cleanup(func() {
		if there {
			pull()
		}
	})
	real := bigMounted
	asDrive(t, mount)
	bigMounted = real // this one is a drive
	if !bigMounted(mount) {
		t.Fatal("it doesn't count as a drive")
	}
	bigSaveEvery = 500 * time.Millisecond // a drive that has to keep everything twenty times a second does nothing else
	return mount, pull, plug
}

// For real, in the formats portable drives come in: pulled out in the middle and plugged in again, the download goes on
// from where it was, and nothing was written where the drive had been.
func TestABigModelsDriveIsPulledOutForReal(t *testing.T) {
	for _, format := range []string{"ExFAT", "APFS"} {
		t.Run(format, func(t *testing.T) {
			quickBig(t)
			mount, pull, plug := realDrive(t, format, "Fast One", 200)
			h := newBigHub(t)
			o := h.offerOf("made-up-35b", "Made Up 35B", 650, 8_000_000, 300_000, 90_000)
			theseOffers(t, o)
			h.hold.Store(4_000_000)
			a := bigApp(t, t.TempDir(), newFakeSSD(t, t.TempDir()))
			if err := a.bigs.Download("made-up-35b", mount); err != nil {
				t.Fatal(err)
			}
			bigUntil(t, a, "made-up-35b", "on its way, and written down", func(BigRow) bool { return a.bigs.find("made-up-35b").onDisk() > 2_000_000 })
			pull()
			h.hold.Store(0)
			if r := bigUntil(t, a, "made-up-35b", "waiting for its drive", isState("drive")); r.Say != "Waiting for Fast One: plug it in and this goes on." {
				t.Errorf("its drive is away: %+v", r)
			}
			time.Sleep(10 * bigLookOut)
			if left, err := os.ReadDir(mount); err == nil && len(left) > 0 {
				t.Errorf("written where the drive was: %v", left)
			}
			h.anew()
			plug()
			bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
			hasAll(t, h, o, filepath.Join(mount, "Made Up 35B"))
			if sent := h.sent.Load(); sent > 8_390_000-2_000_000/2 {
				t.Errorf("%d bytes were sent once it was back", sent)
			}
			if gone, err := a.bigs.Remove("made-up-35b"); err != nil || gone.Left != "" {
				t.Errorf("removed: %+v, %v", gone, err)
			}
			left, err := os.ReadDir(mount)
			for _, f := range left {
				if strings.Contains(f.Name(), "Made Up") {
					t.Errorf("left on the drive: %s", f.Name())
				}
			}
			if err != nil {
				t.Error(err)
			}
			a.bigs.StopAll()
			a.engines.StopAll()
		})
	}
}

// For real, in the format old USB sticks have: it's said before a model with a file over 4 GB is sent there, and one with
// small files may go.
func TestABigModelOntoAnOldStick(t *testing.T) {
	quickBig(t)
	mount, _, _ := realDrive(t, "MS-DOS FAT32", "Old Stick", 200)
	h := newBigHub(t)
	small, big := h.offerOf("first-1b", "First 1B", 630, 1_000_000, 90_000), h.offerOf("second-2b", "Second 2B", 640, 1000, 1000)
	big.Builds[0].Files[0].Size = 5e9
	theseOffers(t, small, big)
	a := bigApp(t, t.TempDir(), newFakeSSD(t, t.TempDir()))
	if err := a.bigs.Download("second-2b", mount); err == nil || err.Error() != "Old Stick's format can't hold files over 4 GB. Pick another drive." {
		t.Errorf("a file over 4 GB: %v", err)
	}
	if err := a.bigs.Download("first-1b", mount); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	for _, f := range small.Builds[0].Files {
		if b, err := os.ReadFile(filepath.Join(mount, "First 1B", f.SaveAs)); err != nil || !bytes.Equal(b, h.bytesOf(f)) {
			t.Errorf("%s: %d bytes, %v", f.SaveAs, len(b), err)
		}
	}
	a.bigs.StopAll()
}

// For real, on a small drive that runs full in the middle.
func TestABigDownloadOnAFullDrive(t *testing.T) {
	quickBig(t)
	mount, _, _ := realDrive(t, "HFS+", "Small One", 120)
	h := newBigHub(t)
	big, more := h.offerOf("first-1b", "First 1B", 600, 24_000_000, 90_000), h.offerOf("second-2b", "Second 2B", 610, 60_000_000, 90_000)
	theseOffers(t, big, more)
	h.hold.Store(6_000_000)
	a := bigApp(t, t.TempDir(), newFakeSSD(t, t.TempDir()))
	if err := a.bigs.Download("second-2b", mount); err == nil || !strings.HasPrefix(err.Error(), "Small One hasn't room for it: it needs ") {
		t.Errorf("a model bigger than the drive: %v", err)
	}
	if err := a.bigs.Download("first-1b", mount); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "on its way, and written down", func(BigRow) bool { return a.bigs.find("first-1b").onDisk() > 4_000_000 })
	filler := filepath.Join(mount, "something else")
	f, err := os.Create(filler) // somebody fills the drive meanwhile
	for err == nil {
		_, err = f.Write(make([]byte, 1<<20))
	}
	f.Close()
	if !driveFull(err) {
		t.Fatal(err)
	}
	h.hold.Store(0)
	r := bigUntil(t, a, "first-1b", "stopped by the full drive", isState("failed"))
	if !regexp.MustCompile(`^Small One is full: it needs [0-9.]+ [GM]B more\. Make some room, then press Go on\.$`).MatchString(r.Say) {
		t.Errorf("it says %q", r.Say)
	}
	if err := a.bigs.Download("first-1b", ""); err == nil {
		t.Error("it went on without room")
	}
	if err := os.Remove(filler); err != nil {
		t.Fatal(err)
	}
	h.anew()
	if err := a.bigs.Download("first-1b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	hasAll(t, h, big, filepath.Join(mount, "First 1B"))
	if n := h.sent.Load(); n >= 24_090_000-4_000_000/2 {
		t.Errorf("it began again: %d bytes", n)
	}
	a.bigs.StopAll()
	a.engines.StopAll()
}
