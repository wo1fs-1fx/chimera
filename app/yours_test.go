package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// played is, in seconds, how long the model of yoursPlay stands still by now, and how long it worked before that; and how often it
// was asked to in all, which has a computer look through all its programs.
var played struct {
	worked, stood float64
	asks          int
}

// yoursPlay plays a computer whose other programs take what theirs says, second by second: working says what they get beside the
// model, wanted what they take while it stands still. The model has one step to do, or, where each isn't 0, one after the other
// that take it so many seconds; when one ends while it waits for them, the next begins once they're done (begin, heard). From
// cantFrom on, if it isn't 0, it can't be stopped. What comes of it is a line of what the model did in each half second (w works,
// . stands still, - has nothing to do) and of what whoever asked was told.
func yoursPlay(secs int, each float64, theirs func(sec float64) (working, wanted int), cantFrom float64) (did string, told []string, stops int) {
	at, still := time.Unix(1_000_000, 0), false
	played.worked, played.stood, played.asks = 0, 0, 0
	start := at
	knows, left, end, now, alone := yoursKnows{ask: at.Add(yoursBlind)}, each, func() {}, "", false
	over := func() bool { return at.Sub(start) >= time.Duration(secs)*time.Second }
	var line strings.Builder
	watch := yoursWatch{
		see: func(_ context.Context, d time.Duration, asked bool) int {
			if asked != still && asked {
				line.WriteString("?") // it's asked as if the model stood still, and it doesn't
			}
			sum, n := 0, 0
			for range int(d / (500 * time.Millisecond)) {
				working, wanted := theirs(at.Sub(start).Seconds())
				if still {
					line.WriteByte('.')
					sum += wanted
					played.stood += .5
				} else {
					line.WriteByte('w')
					sum += working
					played.worked += .5
					left -= .5
				}
				n++
				at = at.Add(500 * time.Millisecond)
				if each > 0 && left <= 0 {
					break
				}
			}
			if over() || each > 0 && left <= 0 {
				alone = now == yoursWaits
				end()
			}
			return sum / n
		},
		hold: func(s bool) bool {
			if s {
				played.asks++
			}
			s = s && (cantFrom == 0 || at.Sub(start).Seconds() < cantFrom)
			if s && !still {
				stops++
				played.stood = 0
			} else if !s && still {
				played.worked = 0
			}
			still = s
			return still
		},
		tell: func(how string) { told, now = append(told, how), how },
		now:  func() time.Time { return at },
		keep: func(k yoursKnows) { knows = k },
	}
	for !over() {
		var ctx context.Context
		ctx, end = context.WithCancel(context.Background())
		left = each
		watch.run(ctx, knows)
		end()
		for ; alone && !over(); at = at.Add(500 * time.Millisecond) {
			_, wanted := theirs(at.Sub(start).Seconds())
			alone = wanted >= yoursSome
			line.WriteByte('-')
		}
	}
	if still {
		line.WriteString(" and never goes on")
	}
	return line.String(), slices.Compact(told), stops
}

// A person's programs come first: what they take while the model stands still decides what it does.
func TestAPersonsOwnProgramsGoFirst(t *testing.T) {
	const minute = 60
	share := func(did string) int {
		return 100 * strings.Count(did, "w") / max(1, strings.Count(did, "w")+strings.Count(did, ".")+strings.Count(did, "-"))
	}
	between := func(from, to float64, working, wanted int) func(float64) (int, int) {
		return func(sec float64) (int, int) {
			if sec >= from && sec < to {
				return working, wanted
			}
			return 3, 3
		}
	}
	for _, c := range []struct {
		what     string
		secs     int
		each     float64 // how long a step takes it, 0: there's only one
		theirs   func(float64) (int, int)
		cantFrom float64
		most     int // of the time the model works
		least    int
		told     string
		stops    int // how often it stood still, -1: not looked at
		asks     int // and was asked to, 0: not looked at
		begins   string
		endsWith string
	}{
		{what: "nobody else", secs: 10 * minute, theirs: between(0, 0, 0, 0), least: 100, most: 100, told: ""},
		{what: "a window opens", secs: minute, theirs: between(10, 10.9, 40, 90), least: 100, most: 100, told: ""},
		{what: "two windows open, a while apart", secs: minute, theirs: func(sec float64) (int, int) {
			if sec >= 10 && sec < 10.9 || sec >= 30 && sec < 30.9 {
				return 40, 90
			}
			return 3, 3
		}, least: 100, most: 100, told: ""},
		{what: "a game that pauses to load", secs: 2 * minute, theirs: func(sec float64) (int, int) {
			if sec > 80 || int(sec)%10 >= 7 { // three seconds in ten, until it's closed
				return 3, 3
			}
			return 25, 95
		}, least: 38, most: 56, told: "waits,", stops: -1, begins: "wwww...", endsWith: strings.Repeat("w", 50)},
		{what: "a desktop that shows beside the model and wants little", secs: 10 * minute, theirs: between(0, 1e9, 15, 20), least: 98, most: 99, told: "", stops: 7},
		{what: "a game that wants all of it", secs: 2 * minute, theirs: between(20, 80, 25, 95), least: 40, most: 60, told: "waits,", stops: -1, endsWith: "wwwwwwwwww"},
		{what: "a render that never ends", secs: 20 * minute, theirs: between(0, 1e9, 20, 100), least: 7, most: 12, told: "waits,", stops: -1, begins: "wwww..."},
		{what: "a render that ends in lighter work", secs: 2 * minute, theirs: func(sec float64) (int, int) {
			if sec < 30 {
				return 20, 100
			}
			return 20, 45
		}, least: 30, most: 45, told: "waits,turns,", stops: -1},
		{what: "a desktop that takes much for a moment once it has room", secs: 10 * minute, theirs: func(float64) (int, int) {
			if played.worked >= 3 && played.stood < 1.5 {
				return 20, 50
			}
			return 20, 5
		}, least: 92, most: 97, told: "", stops: -1},
		{what: "a film cut beside it", secs: 10 * minute, theirs: between(0, 1e9, 20, 45), least: 45, most: 55, told: "turns,", stops: -1},
		{what: "a program that can't be made room for", secs: 10 * minute, theirs: between(0, 1e9, 30, 100), cantFrom: 0.1, least: 100, most: 100, told: "", asks: 86},
		{what: "a chat here that begins meanwhile", secs: minute, theirs: between(0, 1e9, 30, 100), cantFrom: 12, least: 80, most: 90, told: "waits,", stops: 1, begins: "wwww...", endsWith: strings.Repeat("w", 90)},
		{what: "a card that doesn't say who uses it, free", secs: 10 * minute, theirs: between(0, 1e9, -1, 5), least: 96, most: 99, told: "", stops: 9},
		{what: "a card that doesn't say, and a game", secs: 10 * minute, theirs: between(90, 400, -1, 90), least: 40, most: 60, told: "waits,", stops: -1, endsWith: "wwwwwwwwww"},
		{what: "a card that can't be read", secs: 10 * minute, theirs: between(0, 1e9, -1, -1), least: 99, most: 99, told: "", stops: 1},
		// Many steps are over in seconds, and what a look-out has found out holds for the next one's as well.
		{what: "short steps, and a card that doesn't say, free", secs: 10 * minute, each: 4, theirs: between(0, 1e9, -1, 5), least: 96, most: 99, told: "", stops: 9},
		{what: "short steps, a card that doesn't say, and a game", secs: 10 * minute, each: 4, theirs: between(90, 400, -1, 90), least: 40, most: 60, told: "waits,", stops: -1, endsWith: "wwwwwwwwww"},
		{what: "short steps, a card that doesn't say, and a model that can't be stopped", secs: 10 * minute, each: 4, theirs: between(0, 1e9, -1, 90), cantFrom: 0.1, least: 100, most: 100, told: "", asks: 9},
		{what: "short steps beside a video", secs: 10 * minute, each: 4, theirs: between(0, 1e9, 15, 20), least: 98, most: 99, told: "", stops: 7},
		{what: "short steps, and a game that begins after quiet looks", secs: 10 * minute, each: 4, theirs: func(sec float64) (int, int) {
			if sec < 300 {
				return 15, 20
			}
			return 25, 95
		}, least: 60, most: 70, told: "waits,", stops: -1, endsWith: "----------"},
	} {
		did, told, stops := yoursPlay(c.secs, c.each, c.theirs, c.cantFrom)
		if n := share(did); n < c.least || n > c.most || strings.Join(told, ",") != c.told || strings.Contains(did, "?") || strings.Contains(did, "never") ||
			(c.stops >= 0 && stops != c.stops) || c.asks > 0 && played.asks != c.asks || !strings.HasPrefix(did, c.begins) || !strings.HasSuffix(did, c.endsWith) {
			t.Errorf("%s: the model worked %d%% of the time (%d to %d), told %q (%q), stood still %d times (%d), asked to %d times (%d):\n%.400s", c.what, n, c.least, c.most, strings.Join(told, ","), c.told, stops, c.stops, played.asks, c.asks, did)
		}
	}
}

// Ollama's programs that run a model, whichever way it was started, and never its server: that one stands for all.
func TestOllamasRunnersAreFound(t *testing.T) {
	const table = `
  1     0     1 /sbin/launchd
900     1   900 /Applications/Ollama.app/Contents/MacOS/Ollama hidden
910   900   900 /Applications/Ollama.app/Contents/Resources/ollama serve
911   910   900 /Applications/Ollama.app/Contents/Resources/llama-server --model /Users/alex/.ollama/models/blobs/sha256-1 --port 50001
912   910   900 /Applications/Ollama.app/Contents/Resources/ollama runner --ollama-engine --model /Users/alex/.ollama/models/blobs/sha256-2 --port 50002
920     1   920 /Users/alex/Library/Application Support/Chimera/ollama/ollama serve
921   920   920 /Users/alex/Library/Application Support/Chimera/ollama/ollama runner --model /x --port 50003
930     1   930 /usr/local/bin/ollama serve
931   930   930 /usr/local/bin/ollama runner --model /usr/share/ollama/.ollama/models/blobs/sha256-3 --port 50004
940   700   940 /opt/llama.cpp/llama-server --model /models/a.gguf
950   930   930 /usr/local/bin/ollama show --modelfile x
bad line
`
	got := map[int][]int{}
	for server, runners := range ollamaRunners(table) {
		for _, r := range runners {
			if got[server] = append(got[server], r.pid); !strings.Contains(r.command, " --model /") {
				t.Errorf("%d is %q", r.pid, r.command)
			}
		}
	}
	if want := map[int][]int{910: {911, 912}, 920: {921}, 930: {931}}; !maps.EqualFunc(got, want, slices.Equal[[]int]) {
		t.Errorf("the runners: %v", got)
	}
}

// With nothing of the network's running, a person's program at work keeps new steps away, and one that's done lets them come.
func TestNothingNewBeginsWhileAPersonWorks(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	load := func(gpu, others int) *Load {
		if runtime.GOOS != "darwin" {
			others = -1
		}
		return &Load{GPU: gpu, CPU: 20, Others: others}
	}
	a.node.ranAt = time.Now().Add(-time.Minute)
	for _, c := range []struct {
		l     *Load
		waits bool
	}{{load(20, 20), false}, {load(54, 54), false}, {load(55, 55), true}, {load(40, 40), true}, {nil, true}, {load(34, 34), false}, {load(54, 54), false}, {&Load{GPU: 99, Others: 99, Timing: true}, false}, {load(99, 99), true}} {
		if a.yours.heard(c.l); (a.yours.waits() != "") != c.waits {
			t.Errorf("at %+v it waits: %v", c.l, !c.waits)
		}
	}
	hb := a.node.says(a.config())
	if hb.GivesWay || hb.LendsSoon {
		t.Error("a computer that doesn't lend gives way to nobody")
	}
	a.node.lending = true
	if hb = a.node.says(a.config()); !hb.GivesWay || !hb.LendsSoon {
		t.Error("the host doesn't hear of it")
	}
	// Its person can have it otherwise, in Settings.
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	set := func(on bool) {
		t.Helper()
		if code, _, b := call(t, srv, "POST", "/api/settings", map[string]any{"yours_first": on}, true); code != 200 {
			t.Fatalf("%d %s", code, b)
		}
		var st struct {
			Settings struct {
				YoursFirst bool `json:"yours_first"`
			} `json:"settings"`
		}
		if _, _, b := call(t, srv, "GET", "/api/state", nil, true); json.Unmarshal(b, &st) != nil || st.Settings.YoursFirst != on || a.config().YoursLast == on {
			t.Errorf("set to %v, the page is told %v", on, st.Settings.YoursFirst)
		}
	}
	set(false)
	if hb = a.node.says(a.config()); hb.GivesWay || hb.LendsSoon || a.yours.waits() != "" {
		t.Error("it gives way though it isn't to")
	}
	if a.yours.heard(load(99, 99)); a.yours.waits() != "" {
		t.Error("and again")
	}
	set(true)
	// Just after a step of the network's the chip still shows that one.
	a.node.ranAt = time.Now()
	if a.yours.heard(load(99, 99)); a.yours.waits() != "" {
		t.Error("the end of a step counts as its person's work")
	}
	// Nor is it what a Head does there for the network, however long.
	a.node.ranAt = time.Now().Add(-time.Hour)
	a.node.running["head"] = &runningStep{ID: "head"}
	if a.yours.heard(load(99, 99)); a.yours.waits() != "" {
		t.Error("a Head's work for the network counts as its person's")
	}
}

// Where a model can't stand still for a look, one is taken between two steps, and what it finds decides whether the next begins.
func TestALookBetweenTwoSteps(t *testing.T) {
	load := filepath.Join(t.TempDir(), "sys.json")
	t.Setenv("CHIMERA_SYSINFO", load)
	for _, c := range []struct {
		what   string
		gpu    int // what the card does with nothing of the network's at work, -1: it can't be read
		change func(a *App)
		looks  bool
		waits  bool
		asks   time.Duration // when the next step's look-out may ask, where nobody can say who uses the card
		rests  time.Duration // and when it may where they can
	}{
		{what: "a game", gpu: 90, looks: true, waits: true, asks: yoursBlind},
		{what: "just enough", gpu: yoursMuch, looks: true, waits: true, asks: yoursBlind},
		{what: "a film cut", gpu: yoursMuch - 1, looks: true, asks: yoursBlind, rests: yoursRest},
		{what: "nobody", gpu: 2, looks: true, asks: yoursBlind, rests: yoursRest},
		{what: "a card that can't be read", gpu: -1, looks: true, asks: yoursDeaf, rests: yoursRest},
		{what: "switched off meanwhile", gpu: 90, change: func(a *App) { a.updateConfig(func(c *Config) { c.YoursLast = true }) }},
		{what: "a chat here", gpu: 90, change: func(a *App) {
			a.gens.mu.Lock()
			a.gens.gens["own"] = &generation{id: "own", status: "running", meta: genEvent{Type: "assigned", Local: true}}
			a.gens.mu.Unlock()
		}},
	} {
		if err := os.WriteFile(load, []byte(fmt.Sprintf(`{"load":{"gpu":%d,"cpu":5,"mem":40,"others":-1}}`, c.gpu)), 0o644); err != nil {
			t.Fatal(err)
		}
		a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1") // nothing runs a model there, so nothing can be stopped
		if a.yours.hold(true) || a.yours.look(0) {
			t.Errorf("%s: a look though nothing of the network's has run", c.what)
		}
		done := a.yours.begin(&runningStep{ID: "s1"}, (&relay{}).waits)
		if a.yours.hold(true) {
			t.Fatalf("%s: something stands still", c.what)
		}
		done()
		if a.yours.look(1) {
			t.Errorf("%s: a look while a Head still works", c.what)
		}
		if c.change != nil {
			c.change(a)
		}
		from := time.Now()
		if got := a.yours.look(0); got != c.looks || (a.yours.waits() != "") != c.waits {
			t.Errorf("%s: looked %v, want %v; new work waits %v, want %v", c.what, got, c.looks, !c.waits, c.waits)
		}
		if took := time.Since(from); c.looks != (took >= yoursListen) {
			t.Errorf("%s: it took %v: a card shows the last step for a second", c.what, took)
		}
		if !c.looks {
			continue
		}
		if a.yours.look(0) {
			t.Errorf("%s: one look after the other", c.what)
		}
		a.yours.mu.Lock()
		k := a.yours.knows
		a.yours.mu.Unlock()
		if c.waits { // until they're done, and that shows only once the load's average has none of the last step in it
			a.node.mu.Lock()
			a.node.ranAt = time.Now()
			a.node.mu.Unlock()
			if a.yours.heard(&Load{GPU: 20, Others: 20}); a.yours.waits() == "" {
				t.Errorf("%s: the load from before the look ends it", c.what)
			}
			a.yours.mu.Lock()
			a.yours.saw = a.yours.saw.Add(-loadSmooth * loadEvery)
			a.yours.mu.Unlock()
			if a.yours.heard(&Load{GPU: 90, Others: 90}); a.yours.waits() == "" {
				t.Errorf("%s: they're still at it", c.what)
			}
			if a.yours.heard(&Load{GPU: 20, Others: 20}); a.yours.waits() != "" {
				t.Errorf("%s: they're done, and nothing new begins", c.what)
			}
		}
		for _, w := range []struct {
			at   time.Time
			want time.Duration
		}{{k.ask, c.asks}, {k.next, c.rests}} {
			if in := time.Until(w.at); in > w.want || in < w.want-5*time.Second {
				t.Errorf("%s: the next look-out may ask in %v, want %v", c.what, in, w.want)
			}
		}
	}
}

// A chat here is the other reason why a model can't stand still. That one is no reason to look: its person waits for the model.
func TestNoLookBetweenStepsForAChatHere(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	done := a.yours.begin(&runningStep{ID: "s1"}, (&relay{}).waits)
	a.gens.mu.Lock()
	a.gens.gens["own"] = &generation{id: "own", status: "running", meta: genEvent{Type: "assigned", Local: true}}
	a.gens.mu.Unlock()
	if a.yours.hold(true) {
		t.Fatal("it stands still")
	}
	a.gens.mu.Lock()
	delete(a.gens.gens, "own")
	a.gens.mu.Unlock()
	done()
	if a.yours.look(0) {
		t.Error("it looks between two steps, though the model could have stood still")
	}
}

// A step that ends in the middle of a look says nothing about its computer's person: the next look-out goes by what was known before.
func TestALookCutShortSaysNothing(t *testing.T) {
	for _, c := range []struct{ ends, wanted, stops int }{ // in which look it ends, what they want then, how often the model stood still
		{2, 0, 0}, {3, 0, 1}, {3, 100, 1},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		looks, kept, stops, still := 0, 0, 0, false
		yoursWatch{
			see: func(_ context.Context, _ time.Duration, asked bool) int {
				if looks++; looks == c.ends {
					cancel()
				}
				if asked {
					return c.wanted
				}
				return 50
			},
			hold: func(s bool) bool {
				if still = s; s {
					stops++
				}
				return s
			},
			tell: func(string) {},
			now:  time.Now,
			keep: func(yoursKnows) { kept++ },
		}.run(ctx, yoursKnows{})
		if looks != c.ends || stops != c.stops || kept != 0 || still {
			t.Errorf("%+v: %d looks, stood still %d times, kept %d times, left standing still: %v", c, looks, stops, kept, still)
		}
	}
}

// Once nothing of the network's has run for a while, the load by itself says what a person's programs take: what a look-out knew
// is over, and the next one begins afresh.
func TestALookOutBeginsAfreshAfterAPause(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	far := time.Now().Add(time.Hour)
	set := func(ranAt time.Time) {
		a.node.mu.Lock()
		a.node.ranAt = ranAt
		a.node.mu.Unlock()
		a.yours.mu.Lock()
		a.yours.cant, a.yours.knows = true, yoursKnows{ask: far, next: far, rest: time.Hour}
		a.yours.mu.Unlock()
	}
	afresh := func() bool {
		a.yours.mu.Lock()
		defer a.yours.mu.Unlock()
		in := time.Until(a.yours.knows.ask)
		return !a.yours.cant && a.yours.knows.next.IsZero() && a.yours.knows.rest == 0 && in > yoursBlind-5*time.Second && in <= yoursBlind
	}
	set(time.Now())
	if a.yours.heard(&Load{GPU: 3, Others: 3}); afresh() {
		t.Error("a second after a step it's all forgotten")
	}
	set(time.Now().Add(-time.Minute))
	if a.yours.heard(&Load{GPU: -1, Others: -1}); afresh() {
		t.Error("a card that can't be read says nothing")
	}
	if a.yours.heard(&Load{GPU: 3, Others: 3}); !afresh() {
		t.Errorf("after a pause it still goes by %+v", a.yours.knows)
	}
}

// The host waits for a computer that gives way, also with a step that's for it alone, and hands on what has stood still for long.
func TestTheHostWaitsForAComputerThatGivesWay(t *testing.T) {
	h := &Hub{steps: map[string]*hubStep{}, st: hubState{Devices: map[string]*hubDevice{}}}
	model := []ModelInfo{{Name: "qwen4:q4", SizeBytes: 1 << 30}}
	dev := func(id string, more func(*hubDevice)) *hubDevice {
		d := &hubDevice{ID: id, Name: id, online: true, lending: true, ollamaOK: true, slots: 1, lastSeen: time.Now(), models: model}
		if more != nil {
			more(d)
		}
		h.st.Devices[id] = d
		return d
	}
	busy, free := dev("busy", nil), dev("free", nil)
	now := time.Now()
	st := &hubStep{ID: "1", Status: "running", Assigned: "busy", Model: "qwen4:q4", Exclude: map[string]bool{}, LastProgress: now}
	h.steps["1"] = st
	for _, c := range []struct {
		what  string
		do    func()
		moves bool
	}{
		{"it works", func() {}, false},
		{"it has stood still for a moment", func() { st.stillAt = now.Add(-yoursMovesOn + time.Second) }, false},
		{"it has stood still for long", func() { st.stillAt = now.Add(-yoursMovesOn - time.Second) }, true},
		{"the other one is busy with something of its own", func() { free.load = &Load{GPU: 90, Others: 90} }, false},
		{"the other one is free again", func() { free.load = nil }, true},
		{"the other one has work", func() { h.steps["2"] = &hubStep{ID: "2", Status: "running", Assigned: "free"} }, false},
		{"and is done with it", func() { delete(h.steps, "2") }, true},
		{"it was told that it can't", func() { st.Exclude["free"] = true }, false},
		{"it can", func() { delete(st.Exclude, "free") }, true},
		{"it's for the first alone", func() { st.Target = "busy" }, false},
		{"it's for any, and was tried often", func() { st.Target, st.Attempts = "", maxAttempts }, false},
	} {
		c.do()
		if got := h.movesOnLocked(st, now); got != c.moves {
			t.Errorf("%s: it moves on: %v", c.what, got)
		}
	}
	// A new step for that computer alone, while another waits there.
	busy.lending, busy.lendsSoon = false, true
	alone := &hubStep{ID: "3", Status: "queued", Target: "busy", Model: "qwen4:q4", Exclude: map[string]bool{}}
	if h.awayLocked(alone) {
		t.Error("one that restarts with a step still at work is waited for")
	}
	if busy.givesWay = true; !h.awayLocked(alone) || !h.backSoonLocked(alone) {
		t.Error("one that gives way isn't waited for")
	}
}

// What has stood still for long goes to another computer, by the host's own look-round, and begins there as any other.
func TestWhatStandsStillGoesToAnotherComputer(t *testing.T) {
	h := helperTestHub(t)
	h.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", online: true, lastSeen: time.Now()}
	h.st.Devices["x"], h.st.Devices["y"] = lender("x", "Laptop", "Sam", midM), lender("y", "Mini", "Sam", midM)
	step := func(id string, still time.Duration) *hubStep {
		st := &hubStep{ID: id, Model: midM.Name, RequesterID: "a", RequesterOwner: "Sam", Status: "running", Assigned: "x", Attempts: 1,
			Created: time.Now(), LastProgress: time.Now(), Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}, stillAt: time.Now().Add(-still)}
		h.steps[id] = st
		return st
	}
	long, short := step("long", 3*time.Minute), step("short", time.Minute)
	ch := make(chan hubEvent, 8)
	long.subs[ch] = struct{}{}
	h.stop = make(chan struct{})
	over := make(chan struct{})
	go func() { defer close(over); h.monitor() }()
	waitFor(t, "the step to leave", func() bool { h.mu.Lock(); defer h.mu.Unlock(); return long.Exclude["x"] })
	close(h.stop)
	<-over
	h.mu.Lock()
	defer h.mu.Unlock()
	if long.Status == "failed" || long.Assigned == "x" || !long.stillAt.IsZero() {
		t.Errorf("it's %s on %q, still since %v (%s)", long.Status, long.Assigned, long.stillAt, long.Err)
	}
	if ev := <-ch; ev.Type != "requeued" || ev.Reason != "Laptop's own programs need it" {
		t.Errorf("its asker hears %s, %q", ev.Type, ev.Reason)
	}
	if short.Status != "running" || short.Assigned != "x" {
		t.Errorf("one that has only just stopped goes too: %s on %q", short.Status, short.Assigned)
	}
}

// How long a computer takes for a step, which later ones are given out by, leaves out what it stood still for.
func TestStandingStillDoesntMakeAComputerSlow(t *testing.T) {
	secs := func(held int64) float64 {
		h, asker := fleetHub(t)
		for _, id := range []string{"fx2", "fx3", "fx4"} {
			h.waiters[id] = &waiter{deviceID: id, ch: make(chan *hubStep, 1)}
		}
		st, rr := submitStep(t, h, asker, workerBody("t"))
		if rr.Code != 200 || st == nil || st.Assigned == "" {
			t.Fatalf("submit: %d %s", rr.Code, rr.Body)
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		st.Text.WriteString("a piece of the work")
		st.Stats.HeldMS = held
		st.AssignedAt = time.Now().Add(-100 * time.Second)
		h.finishLocked(st, h.st.Devices[st.Assigned], "done", "")
		return h.st.WorkerSecs[workerKey(st.Assigned, st.RunModel)]
	}
	if all, less := secs(0), secs(60_000); all < 99 || all > 101 || less < 39 || less > 41 {
		t.Errorf("a step of 100 s counts as %.0f, and as %.0f when it stood still for 60 of them", all, less)
	}
}

// Whoever asked reads each change once, however often it's looked at.
func TestAChangeIsToldOnce(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	var told []string
	a.yours.works = map[*runningStep]func(how, words string){{ID: "1"}: func(how, words string) { told = append(told, how+": "+words) }}
	for _, how := range []string{"", yoursWaits, yoursWaits, yoursWaits, "", ""} {
		a.yours.tell(how)
	}
	if len(told) != 2 || !strings.HasPrefix(told[0], "waits: Waits: ") || told[1] != ": Goes on" {
		t.Errorf("told %q", told)
	}
}

// A model that's asked about now and then says how fast it is, one that waited doesn't.
func TestASpeedCountsWhenItHardlyStoodStill(t *testing.T) {
	for _, c := range []struct {
		held, took time.Duration
		counts     bool
	}{{0, 0, true}, {0, time.Second, true}, {yoursListen, time.Minute, true}, {2 * yoursListen, 2 * time.Minute, true}, {yoursListen, 10 * time.Second, false}, {30 * time.Second, time.Minute, false}} {
		if hardlyHeld(c.held, c.took) != c.counts {
			t.Errorf("%v of %v: counts %v", c.held, c.took, !c.counts)
		}
	}
}
