package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSSD stands in for InferSSD (ssd_program.go): its engine is these tests' own server, under a name that begins as
// InferSSD's programs' do.
type fakeSSD struct {
	bin, log string

	mu       sync.Mutex
	why      string
	readied  int
	measured []string      // the files it measured for
	takes    time.Duration // how long a measuring takes
	speed    float64       // what it has measured, in GB a second (0: nothing yet)
	forgot   []string
	facts    map[string]ssdFacts // by a file's name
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

func (s *fakeSSD) Ready(ctx context.Context, say func(string)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readied++
	return ctx.Err()
}

func (s *fakeSSD) Facts(_ context.Context, first string) (ssdFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f, ok := s.facts[filepath.Base(first)]; ok {
		return f, nil
	}
	return ssdFacts{}, errors.New("InferSSD doesn't know this kind of model yet (made-up).")
}

func (s *fakeSSD) Measure(ctx context.Context, first string, say func(string)) error {
	s.mu.Lock()
	takes := s.takes
	s.mu.Unlock()
	if err := rest(ctx, takes); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.measured, s.speed = append(s.measured, first), 7
	return nil
}

func (s *fakeSSD) DriveSpeed(string) float64 { s.mu.Lock(); defer s.mu.Unlock(); return s.speed }
func (s *fakeSSD) Forget(first string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgot = append(s.forgot, first)
}

func (s *fakeSSD) Spec(m ssdModel) EngineSpec {
	return EngineSpec{ID: m.ID, Name: m.Name, Port: m.Port, Context: m.Context, MaxTokens: m.MaxTokens, ModelPaths: []string{m.First}, Vision: m.Vision,
		Command:  []string{s.bin, "-test.run=^TestFakeEngineServer$", "--", "fake-engine", "{port}", s.log},
		Thinking: m.Thinking, DefaultThinking: m.DefaultThinking, StartSeconds: 30}
}

// quickBig makes the waits of getting a model those of a test.
func quickBig(t *testing.T) {
	smallBigDownloads(t)
	begin, look, settle, glance, port := bigBegin, bigLookOut, bigSettle, bigGlance, bigFirstPort
	bigBegin, bigLookOut, bigSettle, bigGlance, bigFirstPort = time.Millisecond, 20*time.Millisecond, 20*time.Millisecond, 10*time.Millisecond, freePort(t)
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
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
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
		names = append(names, e.Name())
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
	var kept []string
	noBackup = func(d string) { kept = append(kept, d) }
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
	if !slices.Equal(kept, []string{filepath.Join(dir, "models")}) {
		t.Errorf("kept out of the backups: %q", kept)
	}
	spec, ok := a.engines.Spec("made-up-35b")
	if !ok || !spec.Installed || spec.Port < bigFirstPort || spec.Context != 32768 || spec.MaxContext != 131072 || spec.ParamsB != 35 || spec.DefaultThinking != "low" ||
		spec.Vision != filepath.Join(folder, "mmproj-made-up-35b.gguf") || !spec.Grows {
		t.Fatalf("its engine: %+v", spec)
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

// Quit in the middle, Chimera goes on from there when it's back; cut off without a word, too.
func TestABigDownloadGoesOnAfterARestart(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	o := h.offerOf("made-up-35b", "Made Up 35B", 30, 3_000_000, 500_000, 90_000)
	theseOffers(t, o)
	h.slow.Store(int64(2 * time.Millisecond))
	ssd := newFakeSSD(t, t.TempDir())
	a := bigApp(t, dir, ssd)
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "a third here", func(r BigRow) bool { return r.Done > r.Bytes/3 })
	// Its folder as a crash would leave it, with the download still going.
	crashed := t.TempDir()
	time.Sleep(2 * bigSaveEvery)
	if err := os.CopyFS(crashed, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	a.bigs.StopAll()
	if took := time.Since(began); took > time.Second {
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
	h.slow.Store(0)
	h.sent.Store(0)
	bigUntil(t, bigApp(t, dir, ssd), "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, filepath.Join(dir, "models", "Made Up 35B"))
	if sent := h.sent.Load(); sent > 3_590_000-had {
		t.Errorf("%d bytes were sent for the %d that were missing", sent, 3_590_000-had)
	}
	h.sent.Store(0)
	// The folder a model is in is written down whole: the copy of it goes on in the copy.
	raw, _ = os.ReadFile(filepath.Join(crashed, "big-models.json"))
	if err := os.WriteFile(filepath.Join(crashed, "big-models.json"), bytes.ReplaceAll(raw, []byte(dir), []byte(crashed)), 0o600); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, bigApp(t, crashed, ssd), "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, filepath.Join(crashed, "models", "Made Up 35B"))
	if sent := h.sent.Load(); sent > 2_800_000 {
		t.Errorf("after a crash %d bytes were sent of 3,590,000", sent)
	}
}

// Two at once come one after the other, in the order they were asked for. Stop keeps what came, and lets the next one go.
func TestBigModelsComeOneAfterTheOther(t *testing.T) {
	quickBig(t)
	h, dir := newBigHub(t), t.TempDir()
	first, second := h.offerOf("first-1b", "First 1B", 40, 2_000_000, 90_000), h.offerOf("second-2b", "Second 2B", 50, 600_000, 90_000)
	theseOffers(t, first, second)
	h.slow.Store(int64(2 * time.Millisecond))
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	for _, id := range []string{"first-1b", "second-2b", "first-1b"} { // the third is a second click
		if err := a.bigs.Download(id, ""); err != nil {
			t.Fatal(err)
		}
	}
	bigUntil(t, a, "first-1b", "on its way", func(r BigRow) bool { return r.State == "getting" && r.Done > 200_000 })
	if r := bigRow(a, "second-2b"); r.State != "waiting" || r.After != "First 1B" {
		t.Errorf("the second one: %+v", r)
	}
	a.bigs.StopGetting("first-1b")
	r := bigRow(a, "first-1b")
	if r.State != "stopped" || r.Done < 200_000 || r.Done >= r.Bytes {
		t.Fatalf("stopped: %+v", r)
	}
	bigUntil(t, a, "second-2b", "ready", isState("ready"))
	if r2 := bigRow(a, "first-1b"); !reflect.DeepEqual(r2, r) {
		t.Errorf("one that was stopped went on: %+v", r2)
	}
	h.sent.Store(0)
	if err := a.bigs.Download("first-1b", ""); err != nil { // Go on
		t.Fatal(err)
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	hasAll(t, h, first, filepath.Join(dir, "models", "First 1B"))
	if h.sent.Load() > r.Bytes-r.Done {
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
	if err := a.bigs.Download("made-up-35b", ""); err != nil {
		t.Fatal(err)
	}
	r := bigUntil(t, a, "made-up-35b", "failed", isState("failed"))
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

// aDrive is a folder that stands in for a drive plugged in at it: pull takes it away, and gives back what plugs it in.
func aDrive(t *testing.T, name string) (mount string, pull func() (plug func())) {
	t.Helper()
	top := t.TempDir()
	mount = filepath.Join(top, name)
	if err := os.Mkdir(mount, 0o755); err != nil {
		t.Fatal(err)
	}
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
		return []bigPlace{{To: mount, Name: name, Free: 5e12, Read: 6.1e9, Link: "Thunderbolt, 80 Gb/s"}}
	}
	t.Cleanup(func() { bigMounted, bigDrives, bigMountOf = was, wasDrives, wasOf })
	return mount, func() func() {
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
	h.slow.Store(int64(10 * time.Millisecond))
	mount, pull := aDrive(t, "Fast One")
	a := bigApp(t, dir, newFakeSSD(t, t.TempDir()))
	if err := a.bigs.Download("made-up-35b", mount); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "made-up-35b", "on its way", func(r BigRow) bool { return r.Done > 1_300_000 })
	plug := pull()
	r := bigUntil(t, a, "made-up-35b", "waiting for its drive", isState("drive"))
	if r.Say != "Waiting for Fast One: plug it in and this goes on." || r.Drive != "Fast One" || !r.Away {
		t.Errorf("its drive is away: %+v", r)
	}
	time.Sleep(5 * bigLookOut)
	if fileExists(mount) {
		t.Fatal("something was made where the drive was")
	}
	h.slow.Store(0)
	h.sent.Store(0)
	plug()
	bigUntil(t, a, "made-up-35b", "ready", isState("ready"))
	hasAll(t, h, o, filepath.Join(mount, "Made Up 35B"))
	if sent := h.sent.Load(); sent > 2_890_000-300_000 { // what came since it was last written down is fetched again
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
	h.sent.Store(0)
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
	h.slow.Store(int64(5 * time.Millisecond))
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
	if err := a.bigs.Download("first-1b", ""); err == nil {
		t.Error("it went on without room")
	}
	setFree(100e9)
	h.slow.Store(0)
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
	gone, err := a.bigs.Remove("first-1b")
	if err != nil || gone.Name != "First 1B" || gone.Freed < 2*490_000 || gone.Left != "" {
		t.Errorf("%+v, %v", gone, err)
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
	h.slow.Store(int64(2 * time.Millisecond))
	for _, id := range []string{"second-2b", "first-1b"} {
		if err := a.bigs.Download(id, ""); err != nil {
			t.Fatal(err)
		}
	}
	bigUntil(t, a, "second-2b", "on its way", func(r BigRow) bool { return r.Done > 300_000 })
	if gone, err := a.bigs.Remove("second-2b"); err != nil || gone.Freed < 300_000 {
		t.Errorf("%+v, %v", gone, err)
	}
	if fileExists(filepath.Join(dir, "models", "Second 2B")) {
		t.Errorf("left of it: %q", inFolder(t, filepath.Join(dir, "models", "Second 2B")))
	}
	bigUntil(t, a, "first-1b", "ready", isState("ready"))
	hasAll(t, h, first, filepath.Join(dir, "models", "First 1B 2")) // the folder of its name holds something of Alex's
	if b, err := os.ReadFile(filepath.Join(folder, "notes.txt")); err != nil || string(b) != "Alex's" {
		t.Errorf("Alex's file: %q, %v", b, err)
	}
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
	list := `[{"id":"second-2b","name":"Mine now","command":["/nowhere/run"],"port":8081,"model_paths":["/nowhere/mine.gguf"]}]`
	time.Sleep(20 * time.Millisecond) // so that the file's time is another one
	engines(list)
	if s, _ := a.engines.Spec("second-2b"); s.Name != "Mine now" || s.Installed || len(a.engines.Views()) != 1 {
		t.Errorf("their id: %+v", s)
	}
	if r := bigRow(a, "second-2b"); r.State != "ready" || r.Engine {
		t.Errorf("its row: %+v", r)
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
	ssd.mu.Lock()
	ssd.takes = 0
	ssd.mu.Unlock()
	var said []string
	if err := a.engines.Start(context.Background(), "first-1b", func(s string) { said = append(said, s) }); err != nil {
		t.Fatal(err)
	}
	if len(ssd.measured) != 1 || !slices.Contains(said, bigMeasuring) || !slices.Contains(said, "Starting First 1B from this computer's drive…") {
		t.Errorf("its first start: measured %q, said %q", ssd.measured, said)
	}
	// While an engine runs, the next one that comes isn't measured for at all.
	ssd.mu.Lock()
	ssd.speed = 0
	ssd.mu.Unlock()
	if err := a.bigs.Download("second-2b", ""); err != nil {
		t.Fatal(err)
	}
	bigUntil(t, a, "second-2b", "ready", isState("ready"))
	if len(ssd.measured) != 1 {
		t.Errorf("measured beside a running engine: %q", ssd.measured)
	}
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
