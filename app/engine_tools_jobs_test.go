package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Set 9 is set 8's fourteen, the same bytes, then start_jobs and job_results; its note counts
// sixteen in words no older note holds. Fixed from its first release, as the others are.
func TestToolSetNine(t *testing.T) {
	if !seeingSet(toolSetJobs) {
		t.Fatal("set 9 has no seeing twin")
	}
	for _, sees := range []bool{false, true} {
		eight, nine := string(toolDefsOf(toolSetPDF, sees)), string(toolDefsOf(toolSetJobs, sees))
		if !strings.HasPrefix(nine, strings.TrimSuffix(eight, "\n]")+",\n") {
			t.Errorf("set 9 doesn't start with set 8's bytes (sees %v)", sees)
		}
		var defs []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		}
		if err := json.Unmarshal([]byte(nine), &defs); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, d := range defs {
			names = append(names, d.Function.Name)
		}
		if !slices.Equal(names, toolSetNames[toolSetJobs]) || len(names) != 16 {
			t.Errorf("set 9 offers %v", names)
		}
	}
	s := EngineSpec{Name: "Fake Flash"}
	skills := []string{"- platformer: a side view platform game"}
	for _, sees := range []bool{false, true} {
		note, old := s.modelNoteSees(toolSetJobs, sees, skills, "notes"), s.modelNoteSees(toolSetPDF, sees, skills, "notes")
		if toolSetOfNote(note) != toolSetJobs || toolSetOfNote(old) != toolSetPDF || noteSees(note) != sees ||
			!strings.Contains(note, toolsSentenceJobs+": list_files") || !strings.Contains(note, "start_jobs gives jobs in words") || strings.Contains(old, "start_jobs") {
			t.Errorf("set 9's note (sees %v):\n%s", sees, note)
		}
	}
	sha := func(b string) string { x := sha256.Sum256([]byte(b)); return hex.EncodeToString(x[:]) }
	for name, c := range map[string][2]string{
		"definitions":        {sha(string(toolDefsFor(toolSetJobs))), "e6ff52309e737ba8a36de41cb488df8e2a2058f1a58e6772ee0ff9a96ae4e808"},
		"seeing definitions": {sha(string(toolDefsOf(toolSetJobs, true))), "01b8a39fee12c6acade7336f8599e34fce47e248a5275c82e69c2d4085fb8cd7"},
		"note":               {sha(s.modelNoteWith(toolSetJobs, skills, "notes")), "72262d94c581db181e4baa03b6eb3f68e9aab8fa01816e6d138932bac13ff725"},
		"seeing note":        {sha(s.modelNoteSees(toolSetJobs, true, skills, "notes")), "f7ee6f88cb23ce1846b6ecfa2f078526afcfdffffdcda6c656a24e533176ff6a"},
	} {
		if c[0] != c[1] {
			t.Errorf("set 9's %s changed: %s", name, c[0])
		}
	}
}

// jobBench is a reply's tools with stand-in computers: what each is given, and what it answers.
type jobBench struct {
	mu      sync.Mutex
	got     []submitReq
	ds      []DeviceView
	gate    map[string]chan struct{} // by device id: it answers once this is closed
	say     func(submitReq, int) genEvent
	stream  func(submitReq) []string // what it writes, piece by piece, in place of say
	n       map[string]int
	now     map[string]int // at work there now
	most    int            // the most any one had at once
	stopped int            // jobs stopped while they waited at their gate, or wrote
}

func pc(id, name string, ms ...ModelInfo) DeviceView {
	return DeviceView{ID: id, Name: name, Online: true, Lending: true, OllamaOK: true, Models: ms}
}

func newJobBench(t *testing.T, ds ...DeviceView) (*toolSet, *jobBench) {
	t.Helper()
	b := &jobBench{ds: ds, gate: map[string]chan struct{}{}, n: map[string]int{}, now: map[string]int{}}
	b.say = func(r submitReq, _ int) genEvent {
		return genEvent{Type: "done", Content: "from " + r.Target, Tokens: 5, TokPerSec: 10}
	}
	wasRun, wasLend, wasTick, wasNone := askRunPrompt, jobLenders, jobsTick, jobsNoneFor
	jobsTick, jobsNoneFor = 10*time.Millisecond, 80*time.Millisecond
	jobLenders = func(*App) []DeviceView { b.mu.Lock(); defer b.mu.Unlock(); return append([]DeviceView(nil), b.ds...) }
	askRunPrompt = func(_ *App, ctx context.Context, r submitReq, emit func(genEvent)) genEvent {
		b.mu.Lock()
		b.got = append(b.got, r)
		b.n[r.Messages[1].Content]++
		n := b.n[r.Messages[1].Content]
		b.now[r.Target]++
		b.most = max(b.most, b.now[r.Target])
		gate, say, stream := b.gate[r.Target], b.say, b.stream
		b.mu.Unlock()
		defer func() { b.mu.Lock(); b.now[r.Target]--; b.mu.Unlock() }()
		emit(genEvent{Type: "assigned", Model: "m-" + r.Target})
		if gate != nil {
			select {
			case <-gate:
			case <-ctx.Done():
				b.mu.Lock()
				b.stopped++
				b.mu.Unlock()
				return genEvent{Type: "cancelled"}
			}
		}
		if stream != nil {
			var all strings.Builder
			for _, piece := range stream(r) {
				if ctx.Err() != nil {
					b.mu.Lock()
					b.stopped++
					b.mu.Unlock()
					return genEvent{Type: "cancelled"}
				}
				all.WriteString(piece)
				emit(genEvent{Type: "delta", Content: piece})
			}
			return genEvent{Type: "done", Content: all.String(), Tokens: all.Len() / 3, TokPerSec: 50}
		}
		ev := say(r, n)
		if ev.Type == "done" {
			emit(genEvent{Type: "delta", Content: ev.Content})
			if ctx.Err() != nil { // called off by what it wrote
				return genEvent{Type: "cancelled"}
			}
		}
		return ev
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName = "http://127.0.0.1:1", "tok", "Studio" })
	ctx, cancel := context.WithCancel(context.Background())
	ts := &toolSet{app: a, engine: "Fake Flash", folder: t.TempDir(), set: toolSetJobs, jobs: &engineJobs{app: a, engine: "Fake Flash", ctx: ctx}}
	t.Cleanup(func() {
		cancel()
		ts.jobs.settle(ctx, genEvent{})
		askRunPrompt, jobLenders, jobsTick, jobsNoneFor = wasRun, wasLend, wasTick, wasNone
	})
	return ts, b
}

func (b *jobBench) targets() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, r := range b.got {
		out = append(out, r.Target)
	}
	slices.Sort(out)
	return out
}

var (
	j8  = ModelInfo{Name: "mid:8b", ParamsB: 8, CtxMax: 32768, Caps: []string{"completion"}}
	j14 = ModelInfo{Name: "good:14b", ParamsB: 14, CtxMax: 65536, Caps: []string{"completion"}}
	j27 = ModelInfo{Name: "big:27b", ParamsB: 27, CtxMax: 65536, Caps: []string{"completion"}}
	jEn = ModelInfo{Name: "qwen4", ParamsB: 35, CtxMax: 65536, Engine: true, ByNameOnly: true, Caps: []string{"completion"}}
)

// The bench the user asked for: a body here, a head on each other computer. The jobs start at
// once, one a computer, with the brief in their words, and each file lands in the folder.
func TestJobsGoToEveryComputerAtOnce(t *testing.T) {
	ts, b := newJobBench(t, pc("a", "FX1", j8, jEn), pc("b", "FX2", j14), pc("c", "FX4", j8))
	for _, id := range []string{"a", "b", "c"} {
		b.gate[id] = make(chan struct{})
	}
	b.say = func(r submitReq, _ int) genEvent {
		return genEvent{Type: "done", Content: "Here it is.\n\n```python\nimport bpy\n# made by " + r.Target + "\n```\nThe neck is at z 0.", Tokens: 40, TokPerSec: 20}
	}
	os.WriteFile(filepath.Join(ts.folder, "brief.md"), []byte("Neck radius 0.2 m, facing +Y.\n"), 0o644)
	t0 := time.Now()
	res, shown, bad := toolCall(t, ts, "start_jobs", `{"jobs":[
		{"name":"lion","task":"Model a lion's head","files":["brief.md"],"save_as":"heads/lion.py"},
		{"name":"goat","task":"Model a goat's head","files":"brief.md","save_as":"heads/goat.py"},
		{"name":"snake","task":"Model a snake's head","files":["brief.md"],"save_as":"heads/snake.py"}]}`)
	if bad || time.Since(t0) > 2*time.Second || !strings.HasPrefix(res, "3 jobs are started.") || !strings.Contains(res, "Used only when a job names it (model): qwen4 on FX1.") || shown != "Handed 3 jobs to your other computers: lion, goat and snake" {
		t.Fatalf("(%s) %s", shown, res)
	}
	waitFor(t, "every computer at work", func() bool { return len(b.targets()) == 3 })
	if got := b.targets(); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("went to %v", got)
	}
	b.mu.Lock()
	r := b.got[0]
	b.mu.Unlock()
	if !strings.Contains(r.Messages[1].Content, "The file `brief.md`:\n```\nNeck radius 0.2 m, facing +Y.\n```") || !r.NotHere || !r.NoShift || r.NeedCtx < jobRoomLeast || r.NeedCtx > 32768 ||
		!strings.Contains(r.Messages[0].Content, "Your answer is one file, saved as `heads/") {
		t.Fatalf("sent %+v", r)
	}
	// It goes on meanwhile, and one that's back is given while the others work.
	if res, _, bad := toolCall(t, ts, "write_file", `{"path":"body.py","content":"import bpy\n"}`); bad {
		t.Fatal(res)
	}
	close(b.gate["b"])
	res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":10,"wait_for":"any"}`)
	if !strings.HasPrefix(res, "1 of 3 jobs are over.") || !strings.Contains(res, "done by m-b on FX2") || !strings.Contains(res, "The rest are still going") ||
		!strings.Contains(res, "Here it is.") || strings.Contains(res, "import bpy") {
		t.Fatalf("the first back: %s", res)
	}
	close(b.gate["a"])
	close(b.gate["c"])
	res, shown, _ = toolCall(t, ts, "job_results", `{"wait_seconds":"10"}`)
	if !strings.HasPrefix(res, "3 of 3 jobs are over.") || !strings.Contains(res, "you've had its answer") || strings.Count(res, "Here it is.") != 2 || !strings.HasSuffix(shown, "3 of 3 done") {
		t.Fatalf("(%s) %s", shown, res)
	}
	for _, n := range []string{"lion", "goat", "snake"} {
		data, err := os.ReadFile(filepath.Join(ts.folder, "heads", n+".py"))
		if err != nil || !strings.HasPrefix(string(data), "import bpy\n# made by ") || strings.Contains(string(data), "```") {
			t.Fatalf("%s: %q %v", n, data, err)
		}
	}
	// They're the model's own files now: kept on the call, for this reply and later ones.
	if _, _, bad := toolCall(t, ts, "write_file", `{"path":"heads/lion.py","content":"import bpy\n# mended\n"}`); bad || len(ts.lastSaved)+len(ts.wrote) < 4 {
		t.Fatalf("its own file refused; %v", ts.wrote)
	}
	if got := modelWrote([]SessionMessage{{Rounds: []ToolRound{{Calls: []ToolCall{{Saved: map[string]string{"heads/Goat.py": "x"}}}}}}}); got["heads/goat.py"] != "x" {
		t.Fatalf("a later reply knows %v", got)
	}
}

// More jobs than computers queue, one at a time each; named computers get theirs; an engine
// lent by name only takes only jobs that name it.
func TestJobsQueueAndKeepToTheirComputer(t *testing.T) {
	ts, b := newJobBench(t, pc("a", "FX1", j8, jEn), pc("b", "FX2", j27))
	res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"task":"one"},{"task":"two"},{"task":"three"},{"task":"four","computer":"fx1","model":"qwen4"},{"task":"five","computer":"FX1"}]}`)
	if bad {
		t.Fatal(res)
	}
	if res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":10}`); !strings.HasPrefix(res, "5 of 5 jobs are over.") || strings.Count(res, "from ") < 5 {
		t.Fatal(res)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.most != 1 {
		t.Errorf("a computer had %d at once", b.most)
	}
	for _, r := range b.got {
		c := r.Messages[1].Content
		if c == "four" && (r.Target != "a" || r.Model != "qwen4") || c == "five" && r.Target != "a" || c != "four" && r.Model != "" {
			t.Errorf("%q went to %s, model %q", c, r.Target, r.Model)
		}
	}
}

// A computer that fails a job gives it to another; one that answers with nothing is asked
// again with its thinking off; what can't be done says why.
func TestAJobThatFailsGoesElsewhere(t *testing.T) {
	ts, b := newJobBench(t, pc("a", "FX1", j8), pc("b", "FX2", j27))
	b.say = func(r submitReq, n int) genEvent {
		switch c := r.Messages[1].Content; {
		case c == "breaks" && r.Target == "b":
			return genEvent{Type: "error", Error: "FX2 went offline."}
		case c == "thinks" && r.Think != "off":
			return genEvent{Type: "done", Content: ""}
		case c == "never":
			return genEvent{Type: "error", Error: "no memory"}
		}
		return genEvent{Type: "done", Content: "ok from " + r.Target}
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"breaks","task":"breaks"}]}`); bad {
		t.Fatal(res)
	}
	if res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":10}`); !strings.Contains(res, "ok from a") {
		t.Fatal(res)
	}
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"thinks","task":"thinks"},{"name":"never","task":"never"}]}`)
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":10,"names":["thinks","never"]}`)
	if !strings.Contains(res, "thinks: done") || !strings.Contains(res, "ok from ") || !strings.Contains(res, "never: not done: no memory") {
		t.Fatal(res)
	}
	// Everything stops lending: a job waits a while, then says so.
	b.mu.Lock()
	b.gate["b"], b.gate["a"] = make(chan struct{}), make(chan struct{})
	b.mu.Unlock()
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"x","task":"x"},{"name":"y","task":"y"},{"name":"z","task":"z"}]}`)
	b.mu.Lock()
	b.ds = nil
	b.mu.Unlock()
	waitFor(t, "z given up", func() bool {
		res, _, _ := toolCall2(ts, "job_results", `{"names":"z"}`)
		return strings.Contains(res, "z: not done: no computer was lending")
	})
}

// A job that names its computer goes there again, but only a while after that computer gave it back: what kept
// it from the job (its person's own work, say) needs a moment to pass. One for any computer goes to the next at
// once. (Until Dec 22 2026 the hub held both back for 30 s, waiting for a computer that could take them.)
func TestAJobGoesBackToTheComputerItNamesLater(t *testing.T) {
	ts, b := newJobBench(t, pc("a", "FX1", j8), pc("b", "FX2", j27))
	was := jobAgainIn
	jobAgainIn = 400 * time.Millisecond
	t.Cleanup(func() { jobAgainIn = was })
	var mu sync.Mutex
	asked := map[string][]time.Time{}
	b.say = func(r submitReq, n int) genEvent {
		mu.Lock()
		asked[r.Messages[1].Content] = append(asked[r.Messages[1].Content], time.Now())
		mu.Unlock()
		if n == 1 {
			return genEvent{Type: "error", Error: "FX1 is running Engine One, which has its GPU."}
		}
		return genEvent{Type: "done", Content: "ok from " + r.Target}
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"mine","task":"mine","computer":"FX1"},{"name":"any","task":"any"}]}`); bad {
		t.Fatal(res)
	}
	if res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":10,"wait_for":"all"}`); strings.Count(res, "ok from ") != 2 || !strings.Contains(res, "ok from a") {
		t.Fatal(res)
	}
	mu.Lock()
	defer mu.Unlock()
	between := func(name string) time.Duration { return asked[name][1].Sub(asked[name][0]) }
	if len(asked["mine"]) != 2 || between("mine") < jobAgainIn {
		t.Errorf("the job for FX1 was asked %d times, %v apart", len(asked["mine"]), between("mine"))
	}
	if len(asked["any"]) != 2 || between("any") >= jobAgainIn {
		t.Errorf("the job for any computer was asked %d times, %v apart", len(asked["any"]), between("any"))
	}
}

func toolCall2(ts *toolSet, name, args string) (string, string, bool) {
	ts.calls = 0
	return ts.run(context.Background(), name, json.RawMessage(args))
}

// A call half right starts nothing, and says everything that's wrong with it.
func TestJobsAreCheckedBeforeAnyStarts(t *testing.T) {
	ts, b := newJobBench(t, pc("a", "FX1", j8, jEn))
	os.WriteFile(filepath.Join(ts.folder, "mine.py"), []byte("x = 1\n"), 0o644)
	os.WriteFile(filepath.Join(ts.folder, "pic.png"), []byte("\x89PNG\r\n\x1a\n\x00\x00\x00"), 0o644)
	res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"good","task":"fine"},{"name":"empty"},{"name":"where","task":"t","computer":"FX9"},{"name":"which","task":"t","model":"nope:1b"},
		{"name":"helper","task":"t","model":"hydra:1.0"},{"name":"file","task":"t","files":["gone.md"]},{"name":"pic","task":"t","files":["pic.png"]},
		{"name":"out","task":"t","save_as":"../x.py"},{"name":"over","task":"t","save_as":"mine.py"},{"name":"glb","task":"t","save_as":"a.glb"},{"name":"notes","task":"t","save_as":"CLAUDE.md"},
		{"name":"one","task":"t","save_as":"same.py"},{"name":"two","task":"t","save_as":"Same.py"}]}`)
	for _, want := range []string{"Nothing was started", `"empty": it has no task`, `"where": FX9 isn't another computer`, `"which": no computer lending now has nope:1b`, `"helper": hydra:1.0 can't take jobs`,
		`"file": `, `"pic": ` + "`pic.png` isn't text", `"out": `, `"over": save_as ` + "`mine.py`: there's a file there already", `"glb": `, `"notes": `, `"two": another job is already writing`,
		"- FX1: mid:8b (8B, up to 32K of context, used when you name no model); qwen4 (35B, up to 64K of context, only when you name it)"} {
		if !strings.Contains(res, want) {
			t.Errorf("didn't say %q", want)
		}
	}
	if !bad || strings.Contains(res, `"good"`) || len(b.targets()) != 0 {
		t.Fatalf("%v %s", b.targets(), res)
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[]}`); bad || !strings.HasPrefix(res, "Computers that can take jobs now:\n- FX1") {
		t.Fatal(res)
	}
	if res, _, bad := toolCall(t, ts, "job_results", `{}`); !bad || !strings.Contains(res, "No jobs were started") {
		t.Fatal(res)
	}
	ts.offline = true
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"task":"x"}]}`); !bad || !strings.Contains(res, "Offline") {
		t.Fatal(res)
	}
}

// The file a job wrote never goes over one changed meanwhile, or half written.
func TestAJobsFileIsSavedSafely(t *testing.T) {
	ts, b := newJobBench(t, pc("a", "FX1", j8))
	gate := make(chan struct{})
	b.gate["a"] = gate
	b.say = func(r submitReq, _ int) genEvent {
		if strings.HasPrefix(r.Messages[1].Content, "cut") {
			return genEvent{Type: "done", Content: "```python\nimport bpy\n", DoneReason: "length"}
		}
		return genEvent{Type: "done", Content: "```python\na = 1\n```\nand\n```python\nb = 2\nc = 3\n```"}
	}
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"p","task":"p","save_as":"p.py"}]}`)
	waitFor(t, "it to begin", func() bool { return len(b.targets()) == 1 })
	os.WriteFile(filepath.Join(ts.folder, "p.py"), []byte("yours\n"), 0o644)
	close(gate)
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	if yours, _ := os.ReadFile(filepath.Join(ts.folder, "p.py")); string(yours) != "yours\n" {
		t.Fatalf("wrote over the person's file: %q", yours)
	}
	if got, _ := os.ReadFile(filepath.Join(ts.folder, "p-2.py")); string(got) != "b = 2\nc = 3\n" || !strings.Contains(res, "saved as `p-2.py`") || !strings.Contains(res, "had 2 code blocks") {
		t.Fatalf("%q %s", got, res)
	}
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"cut","task":"cut","save_as":"q.py"}]}`)
	res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":10,"names":["cut"]}`)
	if _, err := os.Stat(filepath.Join(ts.folder, "q.py")); err == nil || !strings.Contains(res, "`q.py` wasn't saved: the answer was cut off") {
		t.Fatal(res)
	}
	// Done again over its own: saved there, the version before kept.
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"again","task":"again","save_as":"p-2.py"}]}`); bad {
		t.Fatal(res)
	}
	toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	if kept, _ := filepath.Glob(filepath.Join(ts.app.dataDir, "write-history", "*", "*p-2.py")); len(kept) != 1 {
		t.Fatalf("kept %v", kept)
	}
}

// A whole reply: the engine hands out jobs, writes its own part, waits, answers; a reply over
// early waits for files and leaves the rest to go on (since Dec 21); Stop stops everything.
func TestAnEngineHandsOutJobsAndGoesOn(t *testing.T) {
	_, b := newJobBench(t, pc("a", "FX1", j8), pc("b", "FX2", j27))
	a, _ := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName = "http://127.0.0.1:1", "tok", "Studio" })
	b.say = func(r submitReq, _ int) genEvent {
		return genEvent{Type: "done", Content: "```python\nimport bpy\n```", Tokens: 3}
	}
	folder := t.TempDir()
	run := func(msg string) (*generation, *Session) {
		t.Helper()
		gen, err := a.gens.Start(chatReq{Message: msg, Model: "engine:fake", Thinking: "off", Folder: folder})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, err := a.sessions.Get(gen.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		return gen, s
	}
	_, s := run(`use jobs [{"name":"lion","task":"a head","save_as":"lion.py"},{"name":"goat","task":"a head","save_as":"goat.py"}]`)
	m := s.Messages[len(s.Messages)-1]
	var names []string
	saved := map[string]string{}
	for _, r := range m.Rounds {
		for _, c := range r.Calls {
			names = append(names, c.Name)
			for p, sum := range c.Saved {
				saved[p] = sum
			}
		}
	}
	if !reflect.DeepEqual(names, []string{"start_jobs", "write_file", "job_results"}) || !strings.Contains(m.Content, "2 of 2 jobs are over") {
		t.Fatalf("%v: %s", names, m.Content)
	}
	for _, n := range []string{"lion.py", "goat.py", "body.py"} {
		if _, err := os.Stat(filepath.Join(folder, n)); err != nil {
			t.Error(err)
		}
	}
	gate := make(chan struct{})
	b.mu.Lock()
	b.gate["a"], b.gate["b"] = gate, gate
	b.mu.Unlock()
	go func() { time.Sleep(300 * time.Millisecond); close(gate) }()
	_, s = run(`use onlyjobs [{"name":"late","task":"a head","save_as":"late.py"},{"name":"words","task":"say something"}]`)
	m = s.Messages[len(s.Messages)-1]
	if _, err := os.Stat(filepath.Join(folder, "late.py")); err != nil || !strings.Contains(m.Note, "it hasn't seen what came after: `late.py`") ||
		!strings.Contains(m.Note, "words") || !strings.Contains(m.Note, "this chat's next reply can have") || strings.Contains(m.Note, "stopped") {
		t.Fatalf("%v; %s", err, m.Note)
	}
	b.mu.Lock()
	b.gate["a"], b.gate["b"] = make(chan struct{}), make(chan struct{})
	b.mu.Unlock()
	gen, err := a.gens.Start(chatReq{Message: `use jobs [{"name":"never","task":"a head","save_as":"never.py"}]`, Model: "engine:fake", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the job to begin", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.now["a"]+b.now["b"] == 1 })
	a.gens.Cancel(gen.id)
	t0 := time.Now()
	waitSaved(t, a, gen)
	if b.mu.Lock(); time.Since(t0) > 5*time.Second || b.now["a"]+b.now["b"] != 0 {
		t.Errorf("after Stop: %v, %v at work", time.Since(t0), b.now)
	}
	b.mu.Unlock()
}

// A reply that outgrows its window goes on with a bigger one (engine_ladder.go) while its jobs run:
// they're the reply's, not its engine's, so the version it moved to gets what they gave back, and no
// job is handed out twice.
func TestJobsGoOnWhenTheirReplyMovesUpItsLadder(t *testing.T) {
	_, b := newJobBench(t, pc("a", "FX1", j8), pc("b", "FX2", j27))
	folder, _ := toolFolder(t)
	more := estimateTokens(withDiagrams(diagramNote, "")+changeSurfaceDef+surfaceNote) + 100 // what the note says goes by the long version's window
	a, logs := ladderApp(t, func(fast, _ *EngineSpec) { fast.Context += more; fast.MaxContext += more })
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName = "http://127.0.0.1:1", "tok", "Studio" })
	gate := make(chan struct{})
	b.mu.Lock()
	b.gate["a"], b.gate["b"] = gate, gate
	b.say = func(r submitReq, _ int) genEvent {
		if strings.HasPrefix(r.Messages[1].Content, "a head") {
			return genEvent{Type: "done", Content: "```python\nimport bpy\n```", Tokens: 3}
		}
		return genEvent{Type: "done", Content: "A goat's horns sweep back.", Tokens: 6}
	}
	b.mu.Unlock()
	gen, err := a.gens.Start(chatReq{Message: `use jobsgrow [{"name":"lion","task":"a head","save_as":"lion.py"},{"name":"facts","task":"say how a goat's horns go"}]`,
		Model: "engine:fast", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the chat to move to the long version", func() bool { return a.engines.Running("long") })
	close(gate) // only now do the other computers answer
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	m := sess.Messages[1]
	if m.Status != "" || m.Model != "Fake Long" || len(m.Rounds) != 3 || !strings.Contains(m.Content, "2 of 2 jobs are over") {
		t.Fatalf("the reply: %q by %q, %d rounds: %q (%s)", m.Status, m.Model, len(m.Rounds), m.Content, m.Note)
	}
	res := m.Rounds[2].Calls[0]
	if res.Name != "job_results" || !strings.Contains(res.Result, "A goat's horns sweep back.") || !strings.Contains(res.Result, "saved as `lion.py`") {
		t.Fatalf("what the long version was given: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(folder, "lion.py")); err != nil {
		t.Fatal(err)
	}
	if n := len(b.targets()); n != 2 {
		t.Fatalf("%d jobs were handed out, not 2", n)
	}
	if n := len(requestsIn(t, logs["fast"])); n != 2 {
		t.Fatalf("the fast version had %d requests, not the 2 before it was outgrown", n)
	}
}

// Once a reply's window is full its earlier rounds go made smaller (engine_compact.go). What the jobs
// are stays whole, since start_jobs again would start them again, and an answer taken out says how to
// have it back. An earlier reply's answers can't be had again: they go whole, and when a chat's middle
// is summed up, the summary is written from them too.
func TestJobAnswersAreNotLostWhenRoomIsMade(t *testing.T) {
	task := strings.Repeat("Model a lion's head in Blender. ", 60)
	started := "8 jobs are started. Each computer does one at a time:" + strings.Repeat("\n- lion: big:27b on FX2 is working on it, to be saved as `heads/lion.py`", 8)
	answers := "2 of 2 jobs are over.\n- facts: done by big:27b on FX2 in 40s\n```\n" + strings.Repeat("A lion's mane starts at its cheeks. ", 40) + "\n```"
	planned := "Making 6 assets:" + strings.Repeat("\n- lion: characters/lion.glb, 2 m tall, 20 animations", 12)
	r := ToolRound{Calls: []ToolCall{
		{ID: "a", Name: "start_jobs", Args: json.RawMessage(`{"jobs":[{"name":"lion","task":` + jsonQuote(task) + `,"save_as":"heads/lion.py"}]}`), Result: started, Saved: map[string]string{"heads/lion.py": "x"}},
		{ID: "b", Name: "job_results", Args: json.RawMessage(`{"wait_seconds":600}`), Result: answers, Shown: "Waited 40 s for the jobs: 2 of 2 done"},
		{ID: "c", Name: "make_assets", Args: json.RawMessage(`{"assets":[]}`), Result: planned},
		{ID: "d", Name: "asset_status", Args: json.RawMessage(`{}`), Result: planned},
		{ID: "e", Name: "start_jobs", Args: json.RawMessage(`{"jobs":[]}`), Result: "Nothing was started. Fix these" + started, Error: true},
	}}
	now, before := compactRound(r, false), compactRound(r, true)
	for who, small := range map[string]ToolRound{"this reply's": now, "an earlier reply's": before} {
		if c := small.Calls[0]; c.Result != started || c.Saved["heads/lion.py"] != "x" {
			t.Errorf("%s start_jobs: %+v", who, c)
		}
		if args := string(small.Calls[0].Args); !strings.Contains(args, `"name":"lion"`) || !strings.Contains(args, `"save_as":"heads/lion.py"`) ||
			strings.Count(args, "Model a lion") > 5 || !strings.Contains(args, `"task":"Model a lion's head in Blender. `) || !strings.Contains(args, "characters, the rest taken out of the chat to make room]") {
			t.Errorf("%s start_jobs, its jobs: %s", who, args)
		}
		if small.Calls[2].Result != planned {
			t.Errorf("%s make_assets: %s", who, small.Calls[2].Result)
		}
		if small.Calls[4].Result == r.Calls[4].Result {
			t.Errorf("%s start_jobs that started nothing stayed whole", who)
		}
	}
	if got := now.Calls[1].Result; !strings.HasPrefix(got, "[Chimera: taken out of the chat to make room: job_results gave back about") || !strings.Contains(got, "Call it again with names, the jobs' names") {
		t.Errorf("this reply's answers: %s", got)
	}
	if got := now.Calls[3].Result; !strings.Contains(got, "asset_status gave back about") || !strings.Contains(got, "Call it again if you need it.") {
		t.Errorf("this reply's asset_status: %s", got)
	}
	if before.Calls[1].Result != answers || before.Calls[3].Result != planned {
		t.Errorf("an earlier reply's answers: %s / %s", before.Calls[1].Result, before.Calls[3].Result)
	}
	if !strings.Contains(string(r.Calls[0].Args), "Model a lion") || r.Calls[1].Result != answers {
		t.Error("making a round smaller changed the one it was given")
	}
	sess := &Session{Messages: []SessionMessage{{Role: "user", Content: "make a chimera"}, {Role: "assistant", Content: "Here it is.", Rounds: []ToolRound{r}}}}
	if tr := compactTranscript(sess, 0, 2, compactReadMax); !strings.Contains(tr, "A lion's mane starts at its cheeks.") || !strings.Contains(tr, "Here it is.") || !strings.Contains(tr, "Waited 40 s for the jobs") {
		t.Errorf("what a summary is written from: %s", tr)
	}
}

// A file that lands while the reply waits for it, or after its last word, is the chat's own as much as
// one that came sooner: kept with a call, so it's among the chat's files and the model's next write over
// it isn't refused as someone else's. (Dec 20 2026: found in the page, where most files land that way.)
func TestFilesThatLandWhileItWaitsAreTheChatsOwn(t *testing.T) {
	_, b := newJobBench(t, pc("a", "FX1", j8))
	a, _ := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName = "http://127.0.0.1:1", "tok", "Studio" })
	b.say = func(r submitReq, _ int) genEvent {
		return genEvent{Type: "done", Content: "```python\nimport bpy\n```", Tokens: 3}
	}
	folder, id := t.TempDir(), ""
	shown := map[string]bool{} // the files the open page was told of, as each round came
	say := func(msg string, gated bool) SessionMessage {
		t.Helper()
		if gated {
			gate := make(chan struct{})
			b.mu.Lock()
			b.gate["a"] = gate
			b.mu.Unlock()
			go func() { // once the job is at work, and its engine has had the time to wait for it, or to be done
				for at := 0; at == 0; time.Sleep(20 * time.Millisecond) {
					b.mu.Lock()
					at = b.now["a"]
					b.mu.Unlock()
				}
				time.Sleep(700 * time.Millisecond)
				close(gate)
			}()
		}
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: msg, Model: "engine:fake", Thinking: "off", Folder: folder})
		if err != nil {
			t.Fatal(err)
		}
		_, events := gen.Subscribe()
		go func() {
			for ev := range events {
				if ev.Type == "round" && ev.Round != nil {
					b.mu.Lock()
					for _, c := range ev.Round.Calls {
						for p := range c.Saved {
							shown[p] = true
						}
					}
					b.mu.Unlock()
				}
			}
		}()
		waitSaved(t, a, gen)
		id = gen.sessionID
		s, err := a.sessions.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		return s.Messages[len(s.Messages)-1]
	}
	lastCall := func(m SessionMessage) ToolCall {
		t.Helper()
		r := m.Rounds[len(m.Rounds)-1]
		return r.Calls[len(r.Calls)-1]
	}
	if c := lastCall(say(`use jobs [{"name":"lion","task":"a head","save_as":"lion.py"}]`, true)); c.Name != "job_results" || c.Saved["lion.py"] == "" {
		t.Errorf("landed while it waited: %s, %v", c.Name, c.Saved)
	}
	if b.mu.Lock(); !shown["lion.py"] {
		t.Error("the page wasn't told of the file with the call that waited for it")
	}
	b.mu.Unlock()
	if c := lastCall(say(`use onlyjobs [{"name":"late","task":"a head","save_as":"late.py"}]`, true)); c.Name != "start_jobs" || c.Saved["late.py"] == "" {
		t.Errorf("landed after its last word: %s, %v", c.Name, c.Saved)
	}
	for _, f := range []string{"lion.py", "late.py"} {
		if c := lastCall(say("use write_file "+f+" print(1)", false)); c.Error || !strings.Contains(c.Result, "Wrote "+f) && !strings.Contains(c.Result, f) {
			t.Errorf("writing over %s: %s", f, c.Result)
		}
		if got, _ := os.ReadFile(filepath.Join(folder, f)); string(got) != "print(1)\n" {
			t.Errorf("%s holds %q", f, got)
		}
	}
}

// Through a real hub, with two computers lending a stand-in Ollama each.
func TestJobsThroughARealNetwork(t *testing.T) {
	h := helperTestHub(t)
	srv := httptest.NewServer(h.routes())
	defer srv.Close()
	asker := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	asker.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceID, c.DeviceName, c.Owner = srv.URL, "tok-me", "me", "Studio", "Sam"
	})
	h.mu.Lock()
	h.st.Devices["me"] = &hubDevice{ID: "me", Name: "Studio", Owner: "Sam", Token: "tok-me", online: true, lastSeen: time.Now()}
	h.tokens["tok-me"] = "me"
	h.mu.Unlock()
	go asker.node.membershipLoop()
	t.Cleanup(func() { asker.quitOnce.Do(func() { close(asker.quit) }) })
	olls := map[string]*answerOllama{}
	for _, id := range []string{"one", "two"} {
		o := newAnswerOllama(t, "```python\nname = '"+id+"'\n```")
		olls[id] = o
		w := NewApp(t.TempDir(), 0, 0, o.srv.URL)
		w.sysMu.Lock()
		w.sys = detectSysInfo()
		w.sysMu.Unlock()
		w.ollama.check()
		w.updateConfig(func(c *Config) {
			c.HubAddress, c.Token, c.DeviceID, c.DeviceName, c.Owner = srv.URL, "tok-"+id, id, "PC "+id, "Sam"
		})
		h.mu.Lock()
		h.st.Devices[id] = &hubDevice{ID: id, Name: "PC " + id, Owner: "Sam", Token: "tok-" + id, lastSeen: time.Now()}
		h.tokens["tok-"+id] = id
		h.mu.Unlock()
		go w.node.membershipLoop()
		t.Cleanup(func() { w.node.Disconnect("now"); w.quitOnce.Do(func() { close(w.quit) }) })
		if err := w.node.Connect(); err != nil {
			t.Fatal(err)
		}
	}
	for end := time.Now().Add(20 * time.Second); len(jobLenders(asker)) < 2; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the asker sees %+v", jobLenders(asker))
		}
	}
	ts := &toolSet{app: asker, engine: "Fake Flash", folder: t.TempDir(), set: toolSetJobs, jobs: &engineJobs{app: asker, engine: "Fake Flash", ctx: context.Background()}}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"a","task":"first","save_as":"a.py"},{"name":"b","task":"second","save_as":"b.py"}]}`); bad {
		t.Fatal(res)
	}
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":30}`)
	x, _ := os.ReadFile(filepath.Join(ts.folder, "a.py"))
	y, _ := os.ReadFile(filepath.Join(ts.folder, "b.py"))
	if !strings.HasPrefix(res, "2 of 2 jobs are over.") || string(x) == string(y) || !strings.HasPrefix(string(x), "name = ") || !strings.HasPrefix(string(y), "name = ") {
		t.Fatalf("%q %q\n%s", x, y, res)
	}
	for id, o := range olls {
		o.mu.Lock()
		if len(o.got) != 1 {
			t.Errorf("%s was asked %d times", id, len(o.got))
		}
		o.mu.Unlock()
	}
}

// Set 10 (Dec 21) is set 9's sixteen, the same bytes but for start_jobs' (a thinking level for each
// job, and jobs that outlive their reply), job_results' (an earlier reply's jobs too) and
// check_page's (a query on the page's path); its note counts the sixteen in words no older note
// holds, and says the two. Fixed from its first release, as the others are.
func TestToolSetTen(t *testing.T) {
	if !seeingSet(toolSetThink) || !slices.Equal(toolSetNames[toolSetThink], toolSetNames[toolSetJobs]) {
		t.Fatalf("set 10's tools: %s", toolList(toolSetThink))
	}
	lines := func(b json.RawMessage) []string { return strings.Split(string(b), "\n") }
	for _, sees := range []bool{false, true} {
		nine, ten := lines(toolDefsOf(toolSetJobs, sees)), lines(toolDefsOf(toolSetThink, sees))
		if len(ten) != len(nine) {
			t.Fatalf("set 10 has %d lines, set 9 %d", len(ten), len(nine))
		}
		for i := range nine {
			changed := strings.Contains(nine[i], `"name":"start_jobs"`) || strings.Contains(nine[i], `"name":"job_results"`) || strings.Contains(nine[i], `"name":"check_page"`)
			if (nine[i] == ten[i]) == changed {
				t.Errorf("line %d (sees %v): set 10 should differ from set 9 only in start_jobs', job_results' and check_page's: %.80s", i, sees, ten[i])
			}
		}
		var defs []map[string]any
		if err := json.Unmarshal([]byte(strings.Join(ten, "\n")), &defs); err != nil {
			t.Fatal(err)
		}
		at := func(v any, keys ...string) any {
			for _, k := range keys {
				m, _ := v.(map[string]any)
				v = m[k]
			}
			return v
		}
		for _, d := range defs {
			name, _ := at(d, "function", "name").(string)
			desc, _ := at(d, "function", "description").(string)
			switch name {
			case "start_jobs":
				think, _ := at(d, "function", "parameters", "properties", "jobs", "items", "properties", "think", "description").(string)
				if !strings.Contains(think, `"off", or a level such as \"low\"`) && !strings.Contains(think, `"off", or a level such as "low"`) || !strings.Contains(desc, "Jobs still going when your reply ends go on") {
					t.Errorf("set 10's start_jobs (sees %v): %q / %q", sees, desc, think)
				}
			case "job_results":
				if !strings.Contains(desc, "those your earlier replies left going") {
					t.Errorf("set 10's job_results: %q", desc)
				}
			case "check_page":
				p, _ := at(d, "function", "parameters", "properties", "path", "description").(string)
				if !strings.Contains(p, `"game.html?level=2"`) || at(d, "function", "parameters", "properties", "scroll_to") == nil {
					t.Errorf("set 10's check_page (sees %v): %q", sees, p)
				}
			}
		}
	}
	s := EngineSpec{Name: "Fake Flash"}
	skills := []string{"- platformer: a side view platform game"}
	for _, sees := range []bool{false, true} {
		note, old := s.modelNoteSees(toolSetThink, sees, skills, "notes"), s.modelNoteSees(toolSetJobs, sees, skills, "notes")
		if toolSetOfNote(note) != toolSetThink || toolSetOfNote(old) != toolSetJobs || noteSees(note) != sees || !strings.Contains(note, toolsSentenceThink+": list_files") ||
			!strings.Contains(note, "start_jobs gives jobs in words") || !strings.Contains(note, "A job's think says how much its model thinks") ||
			!strings.Contains(note, "Jobs still going when your reply ends go on") || strings.Contains(old, "think says") || strings.Contains(old, toolsSentenceThink) {
			t.Errorf("set 10's note (sees %v):\n%s", sees, note)
		}
	}
	sha := func(b string) string { x := sha256.Sum256([]byte(b)); return hex.EncodeToString(x[:]) }
	for name, c := range map[string][2]string{
		"definitions":        {sha(string(toolDefsFor(toolSetThink))), "39861ace58a359a079b460a619c4465f2a1f615cf2e87a18607e1728597265c8"},
		"seeing definitions": {sha(string(toolDefsOf(toolSetThink, true))), "4e5b1d8014b38936e5dbf61dd34c2e8785a24a2d81a364e1fdb292aa94fb3a21"},
		"note":               {sha(s.modelNoteWith(toolSetThink, skills, "notes")), "fdbd4e3234f5deb53bb1a98b68d9d40eab3d8c7274f28ee272281c71c0aa4598"},
		"seeing note":        {sha(s.modelNoteSees(toolSetThink, true, skills, "notes")), "3743e2d56c5e76cb202665bc1a933ce492ab58f21b3d846b43777e1163fa3fbd"},
	} {
		if c[0] != c[1] {
			t.Errorf("set 10's %s changed: %s", name, c[0])
		}
	}
}

// Set 11 (Dec 21, later) is set 10's sixteen, the same bytes but for check_page's (a phone's size, and
// steps that use the page), job_results' (each answer as it lands) and start_jobs' (what thinking is
// worth its time for); its note counts the sixteen in words no older note holds, and says all three.
// Fixed from its first release, as the others are.
func TestToolSetEleven(t *testing.T) {
	if !seeingSet(toolSetSteps) ||
		!slices.Equal(toolSetNames[toolSetSteps], toolSetNames[toolSetThink]) {
		t.Fatalf("new chats: set %d", toolSetVersion)
	}
	type schema struct {
		Description string            `json:"description"`
		Enum        []string          `json:"enum"`
		Properties  map[string]schema `json:"properties"`
		Items       *schema           `json:"items"`
	}
	lines := func(b json.RawMessage) []string { return strings.Split(string(b), "\n") }
	for _, sees := range []bool{false, true} {
		ten, eleven := lines(toolDefsOf(toolSetThink, sees)), lines(toolDefsOf(toolSetSteps, sees))
		if len(ten) != len(eleven) {
			t.Fatalf("set 11 has %d lines, set 10 %d", len(eleven), len(ten))
		}
		for i := range ten {
			changed := strings.Contains(ten[i], `"name":"start_jobs"`) || strings.Contains(ten[i], `"name":"job_results"`) || strings.Contains(ten[i], `"name":"check_page"`)
			if (ten[i] == eleven[i]) == changed {
				t.Errorf("line %d (sees %v): set 11 should differ from set 10 only in start_jobs', job_results' and check_page's: %.80s", i, sees, eleven[i])
			}
		}
		var defs []struct {
			Function struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Parameters  schema `json:"parameters"`
			} `json:"function"`
		}
		if err := json.Unmarshal([]byte(strings.Join(eleven, "\n")), &defs); err != nil {
			t.Fatal(err)
		}
		for _, d := range defs {
			p := d.Function.Parameters.Properties
			switch d.Function.Name {
			case "start_jobs":
				if think := p["jobs"].Items.Properties["think"].Description; !strings.Contains(think, "takes a job several times as long: ask for it where the work has to be reasoned out") || !strings.Contains(d.Function.Description, "job_results gives each answer as soon as it's there") {
					t.Errorf("set 11's start_jobs (sees %v): %q", sees, think)
				}
			case "job_results":
				if w := p["wait_for"]; !slices.Equal(w.Enum, []string{"any", "all"}) || !strings.Contains(w.Description, "(any, the default)") || !strings.Contains(d.Function.Description, "it waits until one more is over") {
					t.Errorf("set 11's job_results: %q %+v", d.Function.Description, w)
				}
			case "check_page":
				if _, asks := p["question"]; asks == sees || !strings.Contains(p["screen"].Description, `"phone" (390 × 844, touch)`) || p["scroll_to"].Description == "" || p["full_page"].Description == "" ||
					strings.Contains(d.Function.Description, "shown to you") != sees {
					t.Errorf("set 11's check_page (sees %v): %q", sees, d.Function.Description)
				}
				st := p["steps"].Items
				if st == nil || !slices.Equal(st.Properties["do"].Enum, []string{"click", "type", "press", "drag", "move", "scroll", "wait", "read"}) {
					t.Fatalf("set 11's steps: %+v", p["steps"])
				}
				for _, do := range st.Properties["do"].Enum { // what it offers, it does
					if stepVerb(do) != do {
						t.Errorf("a step can't %s", do)
					}
				}
				for _, f := range []string{"on", "to", "key", "seconds", "text", "js"} {
					if st.Properties[f].Description == "" || stepFields[f][0] != f {
						t.Errorf("a step's %s: %+v", f, st.Properties[f])
					}
				}
				if !strings.Contains(p["steps"].Description, fmt.Sprintf("up to %d steps taking %g seconds in all", stepsMax, stepsTime.Seconds())) || !strings.Contains(st.Properties["seconds"].Description, fmt.Sprintf("up to %g", stepHoldMax.Seconds())) {
					t.Errorf("set 11's steps don't say how many: %q", p["steps"].Description)
				}
			}
		}
	}
	s := EngineSpec{Name: "Fake Flash"}
	skills := []string{"- platformer: a side view platform game"}
	for _, sees := range []bool{false, true} {
		note, old := s.modelNoteSees(toolSetSteps, sees, skills, "notes"), s.modelNoteSees(toolSetThink, sees, skills, "notes")
		if toolSetOfNote(note) != toolSetSteps || toolSetOfNote(old) != toolSetThink || noteSees(note) != sees || !strings.Contains(note, toolsSentenceSteps+": list_files") || strings.Contains(old, toolsSentenceSteps) ||
			!strings.Contains(note, "job_results gives what came back, each answer as soon as it's there: work with it, then ask for the next.") || !strings.Contains(note, "It can open the page at a phone's size too, and use it before it looks") ||
			!strings.Contains(note, "ask for it where the work has to be reasoned out") || !strings.Contains(note, "Jobs still going when your reply ends go on") || strings.Contains(old, "phone's size") || strings.Contains(note, "job_results waits for them") {
			t.Errorf("set 11's note (sees %v):\n%s", sees, note)
		}
	}
	sha := func(b string) string { x := sha256.Sum256([]byte(b)); return hex.EncodeToString(x[:]) }
	for name, c := range map[string][2]string{
		"definitions":        {sha(string(toolDefsFor(toolSetSteps))), "5be184cd2580bfe7cc9d4c1b32b8a30acbb6c87a6b14339178bac96bdf5614c0"},
		"seeing definitions": {sha(string(toolDefsOf(toolSetSteps, true))), "d4011933525db9db8e81ff51854a17fefac86ea1bc68df3422bfed3113f35beb"},
		"note":               {sha(s.modelNoteWith(toolSetSteps, skills, "notes")), "c7c88a962708b16a90483dfa083bda7bea927ebb6e4df615a608973387ee9748"},
		"seeing note":        {sha(s.modelNoteSees(toolSetSteps, true, skills, "notes")), "321414913344a98416094fbb55147551168f0ee90a6bb5e054dc92836ab5a8dc"},
	} {
		if c[0] != c[1] {
			t.Errorf("set 11's %s changed: %s", name, c[0])
		}
	}
}

// From set 11 job_results gives each answer as it lands: asked to wait, it comes back with the first
// that's over while another goes on, and again with the next, unless all of them are asked for. The
// sets before wait for all unless one is asked for, as they did. (Overnight on Dec 21 2026 Qwen3.8 Flash
// Next waited 41 minutes in all with one critic's answer already here.)
func TestEachAnswerComesAsItLands(t *testing.T) {
	for _, c := range []struct {
		name, args string
		set        int
		first      string // how the first call begins
	}{
		{"set 11", `{"wait_seconds":20}`, toolSetSteps, "1 of 2 jobs are over."},
		{"set 11, all asked for", `{"wait_seconds":20,"wait_for":"all"}`, toolSetSteps, "2 of 2 jobs are over."},
		{"set 10", `{"wait_seconds":20}`, toolSetThink, "2 of 2 jobs are over."},
		{"set 10, one asked for", `{"wait_seconds":20,"wait_for":"any"}`, toolSetThink, "1 of 2 jobs are over."},
	} {
		t.Run(c.name, func(t *testing.T) {
			ts, b := newJobBench(t, pc("a", "FX1", j8), pc("b", "FX2", j8))
			ts.set = c.set
			slow := make(chan struct{})
			b.mu.Lock()
			b.gate["b"] = slow
			b.say = func(r submitReq, _ int) genEvent {
				return genEvent{Type: "done", Content: "seen by " + r.Target, Tokens: 9, TokPerSec: 20}
			}
			b.mu.Unlock()
			res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"one","task":"look","computer":"FX1"},{"name":"two","task":"look","computer":"FX2"}]}`)
			if bad || strings.Contains(res, "it gives each answer as soon as it's there") != (c.set == toolSetSteps) {
				t.Fatal(res)
			}
			time.AfterFunc(700*time.Millisecond, func() { close(slow) })
			t0 := time.Now()
			res, _, _ = toolCall(t, ts, "job_results", c.args)
			took := time.Since(t0)
			one := strings.HasPrefix(c.first, "1")
			if !strings.HasPrefix(res, c.first) || !strings.Contains(res, "seen by a") || strings.Contains(res, "seen by b") == one || one != (took < 600*time.Millisecond) {
				t.Fatalf("after %v:\n%s", took, res)
			}
			if !one {
				return
			}
			if strings.Contains(res, "Work with what's here first") != (c.set == toolSetSteps) || !strings.Contains(res, "The rest are still going") {
				t.Errorf("what it says of the rest:\n%s", res)
			}
			if res, _, _ = toolCall(t, ts, "job_results", c.args); !strings.HasPrefix(res, "2 of 2 jobs are over.") || !strings.Contains(res, "seen by b") || strings.Contains(res, "seen by a") {
				t.Errorf("the next:\n%s", res)
			}
		})
	}
}

// chatJobsOf is a chat's jobs as the app keeps them between its replies (nil: none).
func chatJobsOf(a *App, chat string) *engineJobs {
	a.gens.jobsMu.Lock()
	defer a.gens.jobsMu.Unlock()
	return a.gens.chatJobs[chat]
}

// jobsAllOver says whether every job a chat has is over.
func jobsAllOver(a *App, chat string) bool {
	ej := chatJobsOf(a, chat)
	if ej == nil {
		return false
	}
	ej.mu.Lock()
	defer ej.mu.Unlock()
	return len(ej.jobs) > 0 && !slices.ContainsFunc(ej.jobs, func(j *remoteJob) bool { return !j.over() })
}

// A reply that ends (out of its calls, or answered too soon) leaves the jobs it handed over to go on:
// the chat's next message is told of them in a line after it, kept with the message, once while they
// go and once when they're back, and a reply has what they gave back with job_results; after that
// they're the chat's no more. (Dec 21 2026: in the overnight orchestration test the critics were
// stopped with their reply, and the next one started them again.)
func TestJobsGoOnAfterTheirReplyEnds(t *testing.T) {
	_, b := newJobBench(t, pc("a", "FX1", j8))
	a, logPath := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName = "http://127.0.0.1:1", "tok", "Studio" })
	gate := make(chan struct{})
	b.mu.Lock()
	b.gate["a"] = gate
	b.say = func(r submitReq, _ int) genEvent {
		return genEvent{Type: "done", Content: "The fog hides the far columns.", Tokens: 9, TokPerSec: 20}
	}
	b.mu.Unlock()
	folder, id := t.TempDir(), ""
	say := func(msg string) (SessionMessage, SessionMessage) {
		t.Helper()
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: msg, Model: "engine:fake", Thinking: "off", Folder: folder})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		id = gen.sessionID
		s, _ := a.sessions.Get(id)
		return s.Messages[len(s.Messages)-2], s.Messages[len(s.Messages)-1]
	}
	_, m := say(`use onlyjobs [{"name":"critic","task":"Review index.html line by line."}]`)
	if b.mu.Lock(); b.now["a"] != 1 || b.stopped != 0 {
		t.Fatalf("the job went with its reply: %d at work, %d stopped", b.now["a"], b.stopped)
	}
	b.mu.Unlock()
	if !strings.Contains(m.Note, "It answered while 1 job on your other computers was still going: critic. It goes on, and this chat's next reply can have what it gives back for 2 hours after this one.") {
		t.Fatalf("its note: %s", m.Note)
	}
	// The next message is told it's still going; the one after isn't told again while it still is.
	if you, _ := say("echo one"); you.JobsLine != "[Chimera: jobs your earlier replies handed to the other computers went on after them: critic is still going. They're this chat's: job_results gives you what they gave back, so don't start them again.]" {
		t.Fatalf("what the next message was told: %q", you.JobsLine)
	}
	if you, _ := say("echo two"); you.JobsLine != "" {
		t.Fatalf("told again: %q", you.JobsLine)
	}
	close(gate)
	waitFor(t, "the job to be done", func() bool { return jobsAllOver(a, id) })
	you, m := say("use results")
	want := "[Chimera: jobs your earlier replies handed to the other computers went on after them: critic is back. They're this chat's: job_results gives you what they gave back, so don't start them again.]"
	if you.JobsLine != want {
		t.Fatalf("what it was told once it was back: %q", you.JobsLine)
	}
	req := lastRequest(t, logPath)
	msgs := req["messages"].([]any)
	var lastYours string
	for _, x := range msgs {
		if mm := x.(map[string]any); mm["role"] == "user" {
			lastYours, _ = mm["content"].(string)
		}
	}
	if !strings.Contains(lastYours, "\n\n"+want) {
		t.Fatalf("it wasn't sent the line: %q", lastYours)
	}
	if len(m.Rounds) != 1 || m.Rounds[0].Calls[0].Name != "job_results" || !strings.Contains(m.Rounds[0].Calls[0].Result, "critic: done by m-a on FX1") ||
		!strings.Contains(m.Rounds[0].Calls[0].Result, "The fog hides the far columns.") {
		t.Fatalf("the next reply had: %+v", m.Rounds)
	}
	// Had: the next message isn't told again, and the chat lets go of the job.
	you, _ = say("echo thanks")
	if you.JobsLine != "" || chatJobsOf(a, id) != nil {
		t.Fatalf("told again: %q", you.JobsLine)
	}
	if n := len(b.targets()); n != 1 {
		t.Fatalf("handed out %d times", n)
	}
}

// A reply written again takes the jobs it handed over with it: they're stopped, the new one isn't told
// of them, and their names are free. Stop stops what earlier replies left going too.
func TestAReplyWrittenAgainTakesItsJobsWithIt(t *testing.T) {
	_, b := newJobBench(t, pc("a", "FX1", j8))
	a, _ := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName = "http://127.0.0.1:1", "tok", "Studio" })
	b.mu.Lock()
	b.gate["a"] = make(chan struct{})
	b.mu.Unlock()
	folder := t.TempDir()
	gen, err := a.gens.Start(chatReq{Message: `use onlyjobs [{"name":"critic","task":"Review it."}]`, Model: "engine:fake", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	waitFor(t, "the job at work", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.now["a"] == 1 })
	again, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Regenerate: true, Model: "engine:fake", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, again)
	s, _ := a.sessions.Get(gen.sessionID)
	you, m := s.Messages[len(s.Messages)-2], s.Messages[len(s.Messages)-1]
	if b.mu.Lock(); b.stopped != 1 {
		t.Errorf("the first reply's job wasn't stopped: %d stopped", b.stopped)
	}
	b.mu.Unlock()
	if you.JobsLine != "" || !strings.Contains(m.Rounds[0].Calls[0].Result, "- critic: ") || strings.Contains(m.Rounds[0].Calls[0].Result, "critic 2") {
		t.Fatalf("written again: %q / %s", you.JobsLine, m.Rounds[0].Calls[0].Result)
	}
	// Stop, in a reply after it, stops the job it left going.
	waitFor(t, "the new job at work", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.now["a"] == 1 })
	next, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "use results", Model: "engine:fake", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond) // it's waiting for the job (job_results)
	a.gens.Cancel(next.id)
	waitSaved(t, a, next)
	waitFor(t, "the job stopped", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.now["a"] == 0 && b.stopped == 2 })
	if chatJobsOf(a, gen.sessionID) != nil {
		t.Error("Stop left the chat's jobs")
	}
}

// What no reply has had is let go jobsKeep after the last reply ended.
func TestWhatNoReplyHadIsLetGo(t *testing.T) {
	_, b := newJobBench(t, pc("a", "FX1", j8))
	was := jobsKeep
	jobsKeep = 400 * time.Millisecond
	t.Cleanup(func() { jobsKeep = was })
	a, _ := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName = "http://127.0.0.1:1", "tok", "Studio" })
	gate := make(chan struct{})
	b.mu.Lock()
	b.gate["a"] = gate
	b.mu.Unlock()
	folder := t.TempDir()
	gen, err := a.gens.Start(chatReq{Message: `use onlyjobs [{"name":"critic","task":"Review it."}]`, Model: "engine:fake", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	close(gate)
	waitFor(t, "the job to be done", func() bool { return jobsAllOver(a, gen.sessionID) })
	if chatJobsOf(a, gen.sessionID) == nil {
		t.Fatal("let go at once")
	}
	waitFor(t, "what it gave back to be let go", func() bool { return chatJobsOf(a, gen.sessionID) == nil })
	next, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "use results", Model: "engine:fake", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, next)
	s, _ := a.sessions.Get(gen.sessionID)
	if you, m := s.Messages[len(s.Messages)-2], s.Messages[len(s.Messages)-1]; you.JobsLine != "" || !strings.Contains(m.Rounds[0].Calls[0].Result, "No jobs were started") {
		t.Fatalf("%q / %s", you.JobsLine, m.Rounds[0].Calls[0].Result)
	}
}

// A job asks for a thinking level (think): a level its model has, or the nearest one it has (the
// lower of two as near). One that asks for none thinks as little as it can on an engine another
// computer lends, and as it would on any other model. A word that isn't a level of the model a job
// is for is refused, with the levels it has. (Dec 21 2026: FX4's lent Flash Next spent most of a
// 13-minute critic's job thinking at medium.)
func TestAJobThinksAsAsked(t *testing.T) {
	qwen4 := ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 65536, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "low", "medium", "high", "xhigh", "max"}, ThinkDefault: "high"}
	flash := ModelInfo{Name: "qwen3.8-flash-next", ParamsB: 80, CtxMax: 65536, Engine: true, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "low", "medium", "xhigh"}, ThinkDefault: "medium"}
	mistral := ModelInfo{Name: "mistral-5-flash", ParamsB: 30, CtxMax: 65536, Engine: true, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"low", "high", "max"}, ThinkDefault: "low"}
	older := ModelInfo{Name: "qwen4-35b-a3b-q4", ParamsB: 35, CtxMax: 65536, Engine: true, Caps: []string{"completion", "thinking"}} // its computer doesn't say its levels
	ts, b := newJobBench(t, pc("a", "FX1", qwen4), pc("b", "FX4", flash, mistral, older))
	res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[
		{"name":"odd","task":"x","computer":"FX4","model":"qwen3.8-flash-next","think":"turbo"},
		{"name":"num","task":"y","think":3}]}`)
	if !bad || !strings.Contains(res, `"odd": FX4's qwen3.8-flash-next doesn't think at "turbo": its levels are off, low, medium, xhigh`) || !strings.Contains(res, `"num": think is off, or a level such as low, medium or high`) {
		t.Fatalf("a word that isn't a level: %s", res)
	}
	if !strings.Contains(res, "qwen3.8-flash-next (80B, up to 64K of context, thinking off/low/medium/xhigh, off unless a job asks") ||
		!strings.Contains(res, "qwen4:35b (35B, up to 64K of context, thinking off/low/medium/high/xhigh/max, high unless a job asks") ||
		!strings.Contains(res, "qwen4-35b-a3b-q4 (35B, up to 64K of context, thinks as little as it can unless a job asks") {
		t.Fatalf("how each thinks: %s", res)
	}
	res, _, bad = toolCall(t, ts, "start_jobs", `{"jobs":[
		{"name":"plain","task":"plain","computer":"FX1"},
		{"name":"low","task":"low","computer":"FX1","think":"low"},
		{"name":"none","task":"none","computer":"FX1","think":false},
		{"name":"lean","task":"lean","computer":"FX4","model":"qwen3.8-flash-next"},
		{"name":"deep","task":"deep","computer":"FX4","model":"qwen3.8-flash-next","thinking":"High"},
		{"name":"mis","task":"mis","computer":"FX4","model":"mistral-5-flash"},
		{"name":"old","task":"old","computer":"FX4","model":"qwen4-35b-a3b-q4"}]}`)
	if bad {
		t.Fatal(res)
	}
	res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
	if !strings.HasPrefix(res, "7 of 7 jobs are over.") || !strings.Contains(res, "lean: done by m-b on FX4 in 0 s (5 tokens at 10.0 a second, thinking off)") ||
		!strings.Contains(res, "plain: done by m-a on FX1 in 0 s (5 tokens at 10.0 a second)\n") {
		t.Fatal(res)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	want := map[string]string{"plain": "", "low": "low", "none": "off", "lean": "off", "deep": "medium", "mis": "low", "old": "off"}
	for _, r := range b.got {
		if task := r.Messages[1].Content; r.Think != want[task] {
			t.Errorf("%s asked its computer for thinking %q, not %q", task, r.Think, want[task])
		}
	}
}

// A computer that lends an engine says how it thinks, as Ollama's models are said to, so a job
// another computer hands it can ask for one of its levels, or its least.
func TestLentEnginesSayHowTheyThink(t *testing.T) {
	a, _ := engineApp(t, func(s *EngineSpec) { s.Lend = true })
	lent := a.engines.Lent()
	if len(lent) != 1 || !slices.Equal(lent[0].ThinkLevels, []string{"off", "low", "medium", "high", "max"}) || lent[0].ThinkDefault != "high" || !lent[0].HasCap("thinking") {
		t.Fatalf("%+v", lent)
	}
	if got := jobThinkFor(lent[0], ""); got != "off" {
		t.Fatalf("a job that asks nothing of it: %q", got)
	}
}
