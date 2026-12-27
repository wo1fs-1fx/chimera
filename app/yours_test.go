package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// yoursPlay plays a computer whose other programs take what theirs says, second by second: working says what they get beside the
// model, wanted what they take while it stands still. What comes of it is a line of what the model did in each second (w works,
// . stands still) and of what whoever asked was told.
func yoursPlay(secs int, theirs func(sec float64) (working, wanted int), can bool) (did string, told []string, stops int) {
	at, still := time.Unix(1_000_000, 0), false
	start := at
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var line strings.Builder
	yoursWatch{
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
				} else {
					line.WriteByte('w')
					sum += working
				}
				n++
				at = at.Add(500 * time.Millisecond)
			}
			if at.Sub(start) >= time.Duration(secs)*time.Second {
				cancel()
			}
			return sum / n
		},
		hold: func(s bool) bool {
			if s && can && !still {
				stops++
			}
			still = s && can
			return still
		},
		tell: func(how string) { told = append(told, how) },
		now:  func() time.Time { return at },
	}.run(ctx)
	if still {
		line.WriteString(" and never goes on")
	}
	return line.String(), slices.Compact(told), stops
}

// A person's programs come first: what they take while the model stands still decides what it does.
func TestAPersonsOwnProgramsGoFirst(t *testing.T) {
	const minute = 60
	share := func(did string) int {
		return 100 * strings.Count(did, "w") / max(1, strings.Count(did, "w")+strings.Count(did, "."))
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
		theirs   func(float64) (int, int)
		cant     bool
		most     int // of the time the model works
		least    int
		told     string
		stops    int // how often it stood still, -1: not looked at
		begins   string
		endsWith string
	}{
		{what: "nobody else", secs: 10 * minute, theirs: between(0, 0, 0, 0), least: 100, most: 100, told: ""},
		{what: "a window opens", secs: minute, theirs: between(10, 10.9, 40, 90), least: 100, most: 100, told: ""},
		{what: "a desktop that shows beside the model and wants little", secs: 10 * minute, theirs: between(0, 1e9, 15, 20), least: 98, most: 99, told: "", stops: 7},
		{what: "a game that wants all of it", secs: 2 * minute, theirs: between(20, 80, 25, 95), least: 40, most: 60, told: "waits,turns,", stops: -1, endsWith: "wwwwwwwwww"},
		{what: "a render that never ends", secs: 20 * minute, theirs: between(0, 1e9, 20, 100), least: 7, most: 12, told: "waits,", stops: -1, begins: "wwww..."},
		{what: "a film cut beside it", secs: 10 * minute, theirs: between(0, 1e9, 20, 45), least: 45, most: 55, told: "turns,", stops: -1},
		{what: "a program that can't be made room for", secs: 10 * minute, theirs: between(0, 1e9, 30, 100), cant: true, least: 100, most: 100, told: ""},
		{what: "a card that doesn't say who uses it, free", secs: 10 * minute, theirs: between(0, 1e9, -1, 5), least: 96, most: 99, told: "", stops: 9},
		{what: "a card that doesn't say, and a game", secs: 10 * minute, theirs: between(90, 400, -1, 90), least: 40, most: 60, told: "waits,turns,", stops: -1, endsWith: "wwwwwwwwww"},
	} {
		did, told, stops := yoursPlay(c.secs, c.theirs, !c.cant)
		if n := share(did); n < c.least || n > c.most || strings.Join(told, ",") != c.told || strings.Contains(did, "?") || strings.Contains(did, "never") ||
			(c.stops >= 0 && stops != c.stops) || !strings.HasPrefix(did, c.begins) || !strings.HasSuffix(did, c.endsWith) {
			t.Errorf("%s: the model worked %d%% of the time (%d to %d), told %q (%q), stood still %d times (%d):\n%.400s", c.what, n, c.least, c.most, strings.Join(told, ","), c.told, stops, c.stops, did)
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
	if got := ollamaRunners(table); !slices.Equal(got, []int{911, 912, 921, 931}) {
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
