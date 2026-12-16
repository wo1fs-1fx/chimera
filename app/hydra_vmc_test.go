package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------- stand-ins for a whole long task ----------

// hydraVMCOllama stands in for Ollama for a whole long task in looping mode: the planner plans one step (a
// Blender one unless kind says otherwise), the worker writes round 1's script, the combine edits it on each
// later round as edits says, the reviewer says what reviews says ("" or none: done), and a repair changes
// nothing. It keeps every request as it came, in order.
type hydraVMCOllama struct {
	mu      sync.Mutex
	srv     *httptest.Server
	round   int // the planner's calls so far: the round being worked on
	asked   []hydraVMCAsk
	kind    string // the plan's kind: blender, unless a test says otherwise
	script  string
	edits   map[int]string
	reviews map[int]string
	onAsk   func(kind string, round int) // told of each request before it's answered (tests that change things mid-task)
}

// hydraVMCAsk is one request to the stand-in: what it was (planner, worker, combine, review, repair), in which
// round, its system and user words, and its body as sent.
type hydraVMCAsk struct {
	Kind, System, User, Body string
	Round                    int
}

func newHydraVMCOllama(t *testing.T, script string, edits, reviews map[int]string) *hydraVMCOllama {
	o := &hydraVMCOllama{kind: "blender", script: script, edits: edits, reviews: reviews}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.21"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion"],"model_info":{"qwen3.context_length":40960}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Messages []ChatMessage `json:"messages"`
			}
			json.Unmarshal(body, &req)
			system, user := "", ""
			if len(req.Messages) > 0 {
				system = req.Messages[0].Content
			}
			if len(req.Messages) > 1 {
				user = req.Messages[len(req.Messages)-1].Content
			}
			w.Write(append(o.answer(system, user, string(body)), '\n'))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *hydraVMCOllama) answer(system, user, body string) []byte {
	o.mu.Lock()
	defer o.mu.Unlock()
	kind, reply := "worker", "Nothing to add for this step."
	switch {
	case strings.HasPrefix(system, "You are Hydra, the planner"):
		o.round++
		kind, reply = "planner", `{"title":"Cup scene","kind":"`+o.kind+`","summary":"A red cup on a wooden table.","steps":[{"id":"s1","title":"Build the scene","kind":"`+o.kind+`","instructions":"Write the script.","depends_on":[]}]}`
	case strings.HasPrefix(system, "You are Hydra's reviewer"):
		kind, reply = "review", `{"done":true,"score":95,"critique":""}`
		if c := o.reviews[o.round]; c != "" {
			b, _ := json.Marshal(c)
			reply = `{"done":false,"score":60,"critique":` + string(b) + `}`
		}
	case strings.HasPrefix(system, "You are Hydra's final editor"):
		kind, reply = "combine", o.edits[o.round]
	case strings.HasPrefix(system, "You repair one script"):
		kind, reply = "repair", "No changes are needed."
	case o.round == 1:
		reply = o.script
	}
	o.asked = append(o.asked, hydraVMCAsk{Kind: kind, Round: o.round, System: system, User: user, Body: body})
	if o.onAsk != nil {
		o.onAsk(kind, o.round)
	}
	b, _ := json.Marshal(map[string]any{"model": "qwen3:14b", "message": map[string]string{"role": "assistant", "content": reply},
		"done": true, "done_reason": "stop", "eval_count": 50, "prompt_eval_count": 500})
	return b
}

// requests are the requests of one kind, in order ("" for all of them).
func (o *hydraVMCOllama) requests(kind string) []hydraVMCAsk {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []hydraVMCAsk
	for _, a := range o.asked {
		if kind == "" || a.Kind == kind {
			out = append(out, a)
		}
	}
	return out
}

// hydraVMCBlender stands in for Blender under the real sandbox. The check's run passes, unless the script
// says "# no camera", which it measures as a scene without one. The visual memory's run saves the scene as
// an 8 × 8 picture of the colour on the script's "# colour: R G B" line (the tests keep a picture subject),
// or, when the script says "# vmc fails", stops on the script's line 3, reporting it as Blender 3.6 does; "# slow
// vmc" makes it take 30 seconds first.
func hydraVMCBlender(t *testing.T) string {
	t.Helper()
	py := findPython()
	if py == "" {
		t.Skip("no Python here")
	}
	if !checkSandboxOK() {
		t.Skip("no sandbox here")
	}
	p := filepath.Join(t.TempDir(), "blender")
	code := `#!` + py + ` -I
import os, struct, sys, zlib
args = sys.argv[1:]
exprs, script, i = [], None, 0
while i < len(args):
    a = args[i]
    if a == "--":
        break
    if a in ("--python-expr", "--python", "--python-exit-code"):
        if a == "--python-expr":
            exprs.append(args[i + 1])
        elif a == "--python":
            script = args[i + 1]
        i += 2
        continue
    i += 1
code = open(script).read() if script else ""
def png(rgb):
    raw = b"".join(b"\x00" + bytes(rgb) * 8 for _ in range(8))
    def chunk(t, d):
        return struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xffffffff)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 8, 8, 8, 2, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b"")
if any("chimera-vmc-scene.blend" in e for e in exprs):
    if "# slow vmc" in code:
        import time
        time.sleep(30)
    if "# vmc fails" in code:  # as Blender 3.6 reports it: the traceback on stdout, only Blender's own line on stderr
        sys.stdout.write('Error: Python: Traceback (most recent call last):\n  File "%s", line 3, in <module>\n    boom()\nNameError: name \'boom\' is not defined\n\nBlender quit\n' % script)
        sys.stderr.write("\nError: script failed, file: '%s', exiting.\n" % script)
        sys.exit(1)
    rgb = [128, 128, 128]
    for line in code.splitlines():
        if line.startswith("# colour: "):
            rgb = [int(x) for x in line.split(":", 1)[1].split()]
    open("chimera-vmc-scene.blend", "wb").write(png(rgb))
    sys.exit(0)
if any("chimera-check: measuring the scene" in e for e in exprs) and "# no camera" in code:
    sys.stderr.write("\nchimera-check: measuring the scene\n")
    sys.stderr.write('chimera-check: scene {"camera": null, "objects": [], "total": 1, "seen": 0, "out": 0, "cut": 0, "cameras": 0, "filled": 0, "cube": false, "empty": [], "blank": 0, "animated": false, "unseen": false}\n')
sys.exit(0)
`
	if err := os.WriteFile(p, []byte(code), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// hydraVMCApp is an app with the stand-in Ollama and Blender, checking its long tasks' scripts.
func hydraVMCApp(t *testing.T, o *hydraVMCOllama, blender string) *App {
	t.Helper()
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	t.Cleanup(a.engines.StopAll)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	a.updateConfig(func(c *Config) { c.CheckResults = true })
	a.tools.ext["blender"] = ToolInfo{ID: "blender", Have: true, Path: blender, Version: "Blender 5.2.2"}
	return a
}

// runHydraVMCTask runs a long task in a new chat with that visual memory (nil: none) and a folder of its own, and
// gives the task's message as the chat keeps it once it's done, the run, and the chat's folder.
func runHydraVMCTask(t *testing.T, a *App, vmc *ChatVMC, goal string, loop bool) (SessionMessage, *taskRun, string) {
	t.Helper()
	run, chat, folder := startHydraVMCTask(t, a, vmc, goal, loop)
	return waitHydraVMCTask(t, a, run, chat), run, folder
}

// startHydraVMCTask starts a long task in a new chat with that visual memory and a folder of its own.
func startHydraVMCTask(t *testing.T, a *App, vmc *ChatVMC, goal string, loop bool) (*taskRun, string, string) {
	t.Helper()
	s := a.sessions.New()
	s.Folder = t.TempDir()
	s.VMC = vmc
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	run, err := a.tasks.Start(taskReq{SessionID: s.ID, Goal: goal, Loop: loop})
	if err != nil {
		t.Fatal(err)
	}
	return run, s.ID, s.Folder
}

// waitHydraVMCTask is the task's message once the task is done and saved.
func waitHydraVMCTask(t *testing.T, a *App, run *taskRun, chat string) SessionMessage {
	t.Helper()
	for end := time.Now().Add(2 * time.Minute); ; time.Sleep(20 * time.Millisecond) {
		run.mu.Lock()
		done := run.finished
		run.mu.Unlock()
		got, _ := a.sessions.Get(chat)
		if m := got.Messages[len(got.Messages)-1]; done && m.Status != "pending" {
			return m
		}
		if time.Now().After(end) {
			run.cancel()
			t.Fatal("the task never finished")
		}
	}
}

const hydraVMCCupGoal = "Create a blender scene of a red cup on a wooden table"

// hydraVMCCupScript is round 1's script: a cup and a table, red, and whatever extra lines say.
func hydraVMCCupScript(extra string) string {
	return "Here is the scene.\n\n```python\nimport bpy\n# colour: 200 40 40\n" + extra +
		"bpy.ops.mesh.primitive_cylinder_add(radius=0.2, depth=0.3, location=(0, 0, 0.9))\ncup = bpy.context.object\ncup.name = \"chimera_Cup\"\n" +
		"bpy.ops.mesh.primitive_cube_add(size=1, location=(0, 0, 0.4))\ntable = bpy.context.object\ntable.name = \"chimera_Table\"\nprint(\"built\")\n```\n"
}

// hydraVMCColour is a combine's edit from one colour to another.
func hydraVMCColour(from, to string) string {
	return "<<<<<<< FIND\n# colour: " + from + "\n=======\n# colour: " + to + "\n>>>>>>> END\n"
}

// TestDumpALongTasksRequestsWithoutAVisualMemory writes what long tasks send, and what they come to, with no
// visual memory to $HYDRA_VMC_DUMP, and does nothing without it. This section of the file (the stand-ins and
// this test) uses nothing the visual memory added, so it also runs in a copy of the tree from before it: the
// two files must be the same, byte for byte.
func TestDumpALongTasksRequestsWithoutAVisualMemory(t *testing.T) {
	out := os.Getenv("HYDRA_VMC_DUMP")
	if out == "" {
		t.Skip("set HYDRA_VMC_DUMP to the file to write")
	}
	edits := map[int]string{2: hydraVMCColour("200 40 40", "40 200 40") + "<<<<<<< FIND\n# no camera\n=======\n# a camera now\n>>>>>>> END\n",
		3: hydraVMCColour("40 200 40", "40 40 200")}
	reviews := map[int]string{1: "Make the cup green.", 2: "Make the cup blue."}
	var b strings.Builder
	for _, c := range []struct {
		name, extra string
		loop        bool
		vmc         *ChatVMC
	}{
		{"looping", "", true, nil},
		{"looping, the switch there but off", "", true, &ChatVMC{On: false, Ratchet: true}},
		{"looping, a wrong scene and repairs", "# no camera\n", true, nil},
		{"once", "", false, nil},
		{"once, the switch on", "", false, &ChatVMC{On: true}},
	} {
		o := newHydraVMCOllama(t, hydraVMCCupScript(c.extra), edits, reviews)
		a := hydraVMCApp(t, o, hydraVMCBlender(t))
		m, _, _ := runHydraVMCTask(t, a, c.vmc, hydraVMCCupGoal, c.loop)
		b.WriteString("=== " + c.name + "\n")
		for _, q := range o.requests("") {
			b.WriteString("--- " + q.Kind + "\n" + q.Body + "\n")
		}
		kept := 0
		if m.Task != nil {
			kept = m.Task.Kept
		}
		fmt.Fprintf(&b, "--- the reply: status %q, note %q, kept %d\n%s\n", m.Status, m.Note, kept, m.Content)
	}
	if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ---------- end of the stand-ins: what follows is this change's ----------

// ---------- the whole loop ----------

// hydraVMCBreakAt makes the visual memory's round n break a settlement of part (its own settling and ratchet stand
// in for the real ones: a rejected round is one that broke something), and puts back the real ones after.
func hydraVMCBreakAt(t *testing.T, n int, part string) {
	settle, ratchet := vmcSettleFor, vmcRatchetFor
	t.Cleanup(func() { vmcSettleFor, vmcRatchetFor = settle, ratchet })
	vmcSettleFor = func(s *VMCSettledFile, round *VMCRound, cur VMCFacts) {
		settle(s, round, cur)
		if round.N == n {
			round.Broken = append(round.Broken, VMCBroken{Part: part, Since: 1, Request: "make it red", Change: "repainted"})
			s.Settled = append(s.Settled, VMCSettled{Part: part, Since: 1, Request: "make it red", By: "accepted", State: "broken", BrokenIn: n})
		}
	}
	vmcRatchetFor = func(rounds []VMCRound, cur *VMCRound) { cur.Rejected = len(cur.Broken) > 0 }
}

// hydraVMCPictureSubject keeps each round's scene as a picture, where Blender's renderer isn't the point.
func hydraVMCPictureSubject(t *testing.T) {
	was := hydraVMCSubject
	t.Cleanup(func() { hydraVMCSubject = was })
	hydraVMCSubject = struct{ Name, Kind string }{"scene.png", "picture"}
}

// hydraVMCWordsByRound keeps the record's words each round made, for the round after to be checked against.
func hydraVMCWordsByRound(t *testing.T) func(round int) string {
	var mu sync.Mutex
	words := map[int]string{}
	t.Cleanup(func() { hydraVMCBriefHook = nil })
	hydraVMCBriefHook = func(round int, w string) {
		mu.Lock()
		words[round] = w
		mu.Unlock()
	}
	return func(round int) string {
		mu.Lock()
		defer mu.Unlock()
		return words[round]
	}
}

// hydraVMCRoundsOf is every finished round of the visual memory in dir/.vmc.
func hydraVMCRoundsOf(t *testing.T, dir string) []VMCRound {
	t.Helper()
	l, err := OpenVMC(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	rs, err := l.AllRounds()
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

// Each round's check makes a round of the task's visual memory, asked what the round was asked; the next
// round's planner, workers and combine get the record after the critique, the reviewer doesn't; a round that
// changed a settled part ranks below an equal one that didn't, and the round after it is told which result it
// improves.
func TestALongTasksRoundsAreKeptInItsVisualMemory(t *testing.T) {
	hydraVMCPictureSubject(t)
	words := hydraVMCWordsByRound(t)
	hydraVMCBreakAt(t, 2, "chimera_Cup") // round 3's picture
	o := newHydraVMCOllama(t, hydraVMCCupScript(""),
		map[int]string{2: hydraVMCColour("200 40 40", "40 200 40"), 3: hydraVMCColour("40 200 40", "40 40 200"), 4: hydraVMCColour("40 200 40", "40 40 200")},
		map[int]string{1: "Make the cup green.", 2: "Make the cup blue."})
	a := hydraVMCApp(t, o, hydraVMCBlender(t))
	m, run, folder := runHydraVMCTask(t, a, &ChatVMC{On: true}, hydraVMCCupGoal, true)

	// Round 3 broke a settlement and round 2 didn't, at the same grade: round 2 is kept; round 4 tried the
	// same as round 3 and was the same picture, so Hydra stopped there.
	if m.Status != "" || !strings.Contains(m.Content, "# colour: 40 200 40") || m.Task.Kept != 2 || m.Task.Round != 4 {
		t.Fatalf("the result isn't round 2's (kept %d, round %d, status %q):\n%s", m.Task.Kept, m.Task.Round, m.Status, m.Content)
	}
	project := filepath.Join(folder, hydraVMCFolder, run.id)
	if m.Task.VMCDir != filepath.Join(hydraVMCRealPath(t, project), ".vmc") {
		t.Fatalf("its visual memory is in %q, not beside its scene in %s", m.Task.VMCDir, project)
	}
	rs := hydraVMCRoundsOf(t, project)
	if len(rs) != 3 {
		t.Fatalf("its visual memory has %d rounds, not 3 (round 4 was round 3's picture again)", len(rs))
	}
	for i, want := range []VMCAsked{{Words: hydraVMCCupGoal, By: "words"}, {Words: "Make the cup green.", By: "model"}, {Words: "Make the cup blue.", By: "model"}} {
		if rs[i].Asked.Words != want.Words || rs[i].Asked.By != want.By {
			t.Errorf("round %d was asked %+v, not %+v", i, rs[i].Asked, want)
		}
	}
	if len(rs[2].Broken) != 1 || len(rs[1].Broken) != 0 {
		t.Fatalf("the broken settlement isn't round 2's in the ledger: %+v %+v", rs[1].Broken, rs[2].Broken)
	}

	// The record goes after the critique for the next round's planner, workers and combine.
	plans := o.requests("planner")
	if len(plans) != 4 {
		t.Fatalf("%d plans, not 4", len(plans))
	}
	if strings.Contains(plans[0].User, hydraVMCHead) {
		t.Fatalf("round 1's planner got a record before there was one:\n%s", plans[0].User)
	}
	for _, r := range []int{2, 3} {
		rec := "\n\n" + hydraVMCHead + words(r-1)
		if words(r-1) == "" || !strings.Contains(plans[r-1].User, "What still needs work:\n"+o.reviews[r-1]+rec+"\n\nPlan the steps") {
			t.Errorf("round %d's planner didn't get round %d's record after the critique:\n%s", r, r-1, plans[r-1].User)
		}
		for _, k := range []string{"worker", "combine"} {
			if !slices.ContainsFunc(o.requests(k), func(q hydraVMCAsk) bool { return q.Round == r && strings.Contains(q.User, rec) }) {
				t.Errorf("round %d's %s didn't get round %d's record", r, k, r-1)
			}
		}
	}
	// Round 4 improves round 2's result, not the newest picture: it's told so before the record.
	if want := hydraVMCHead + "This round improves the result pictured as round 1 in this record. Round 2 after it wasn't kept.\n" + words(3); !strings.Contains(plans[3].User, want) {
		t.Errorf("round 4's planner wasn't told which result it improves:\n%s", plans[3].User)
	}
	for _, q := range o.requests("review") {
		if strings.Contains(q.User, hydraVMCHead) {
			t.Fatalf("a reviewer got the record (its critique would name the settled parts): %s", q.User)
		}
	}

	// The card's lines.
	lines := map[int]string{}
	for _, c := range m.Task.VMC {
		lines[c.Round] = c.Line
	}
	want := map[int]string{1: "Round 1 · first picture", 2: "Round 2 · nothing settled yet", 3: "Round 3 · 1 settled · 1 broken",
		4: "Round 4 · the same as the last picture · 1 settled · 1 broken"}
	for r, w := range want {
		if lines[r] != w {
			t.Errorf("round %d's line is %q, not %q", r, lines[r], w)
		}
	}
	if len(m.Task.VMC) != 4 || m.Task.VMC[2].Ledger != 2 || !slices.Equal(m.Task.VMC[2].Broken, []string{"chimera_Cup"}) || m.Task.VMC[2].Refused {
		t.Fatalf("the card's rounds: %+v", m.Task.VMC)
	}
	// Without the ratchet a broken round that isn't the result says nothing in the note.
	if strings.Contains(m.Note, "visual memory") {
		t.Fatalf("the note: %q", m.Note)
	}
}

// With the chat's "keep only rounds that don't go backwards" on, a round that broke what was settled isn't kept
// even when it got further: the person gets the earlier best, and the note says why. Off, it's kept, and the note
// says what it changed.
func TestTheChatsRatchetKeepsALongTasksEarlierBest(t *testing.T) {
	hydraVMCPictureSubject(t)
	hydraVMCBreakAt(t, 1, "chimera_Cup") // round 2's picture
	fix := "<<<<<<< FIND\n# no camera\n=======\n# a camera now\n>>>>>>> END\n" + hydraVMCColour("200 40 40", "40 200 40")
	for _, ratchet := range []bool{true, false} {
		t.Run(fmt.Sprint("ratchet ", ratchet), func(t *testing.T) {
			// Round 1's scene has no camera (a wrong scene, nearly as good as a pass); round 2 puts one in and
			// passes, but breaks a settlement.
			o := newHydraVMCOllama(t, hydraVMCCupScript("# no camera\n"), map[int]string{2: fix, 3: fix}, nil)
			a := hydraVMCApp(t, o, hydraVMCBlender(t))
			m, run, folder := runHydraVMCTask(t, a, &ChatVMC{On: true, Ratchet: ratchet}, hydraVMCCupGoal, true)
			if len(m.Task.Checks) == 0 || m.Task.Checks[0].Outcome != "wrong_scene" {
				t.Fatalf("round 1's check: %+v", m.Task.Checks)
			}
			rs := hydraVMCRoundsOf(t, filepath.Join(folder, hydraVMCFolder, run.id))
			if len(rs) != 2 || rs[1].Rejected != ratchet || len(rs[1].Broken) != 1 {
				t.Fatalf("the visual memory's rounds (%d): %+v", len(rs), rs)
			}
			if ratchet {
				if !strings.Contains(m.Content, "# no camera") || m.Task.Kept != 1 {
					t.Fatalf("the ratchet didn't keep round 1 (kept %d):\n%s", m.Task.Kept, m.Content)
				}
				if !strings.Contains(m.Note, "Round 2 wasn't kept: it changed chimera_Cup, which its visual memory had settled.") ||
					!strings.Contains(m.Note, "Round 3 wasn't kept") {
					t.Fatalf("the note: %q", m.Note)
				}
				if c := m.Task.VMC[1]; !c.Refused || c.Line != "Round 2 · nothing settled yet · 1 broken · not kept" {
					t.Fatalf("round 2's card: %+v", c)
				}
				return
			}
			if strings.Contains(m.Content, "# no camera") || m.Task.Kept != 0 || m.Task.Round != 2 {
				t.Fatalf("without the ratchet round 2 got further and is kept (kept %d, round %d):\n%s", m.Task.Kept, m.Task.Round, m.Content)
			}
			if !strings.Contains(m.Note, "This result changes chimera_Cup, which its visual memory had settled in an earlier round.") {
				t.Fatalf("the note: %q", m.Note)
			}
		})
	}
}

// Without the switch a long task sends exactly what it sent before, and nothing goes in the chat's folder or on
// its card; nor does a chat whose switch is on but whose task doesn't loop (only a looping task's script runs).
func TestALongTaskWithoutAVisualMemorySendsWhatItAlwaysSent(t *testing.T) {
	run := func(vmc *ChatVMC, loop bool) ([]hydraVMCAsk, SessionMessage, string) {
		o := newHydraVMCOllama(t, hydraVMCCupScript(""),
			map[int]string{2: hydraVMCColour("200 40 40", "40 200 40"), 3: hydraVMCColour("40 200 40", "40 40 200")},
			map[int]string{1: "Make the cup green.", 2: "Make the cup blue."})
		a := hydraVMCApp(t, o, hydraVMCBlender(t))
		m, _, folder := runHydraVMCTask(t, a, vmc, hydraVMCCupGoal, loop)
		return o.requests(""), m, folder
	}
	for _, loop := range []bool{true, false} {
		before, m0, _ := run(nil, loop) // a chat from before the switch
		for _, vmc := range []*ChatVMC{{On: false}, {On: false, Ratchet: true}, {On: !loop, Ratchet: true}} {
			after, m, folder := run(vmc, loop)
			if len(after) != len(before) {
				t.Fatalf("loop %v, %+v: %d requests, not %d", loop, *vmc, len(after), len(before))
			}
			for i := range before {
				if after[i].Body != before[i].Body {
					t.Fatalf("loop %v, %+v: request %d (%s) differs:\n%s\n---\n%s", loop, *vmc, i, before[i].Kind, before[i].Body, after[i].Body)
				}
			}
			if _, err := os.Stat(filepath.Join(folder, hydraVMCFolder)); err == nil || m.Content != m0.Content || m.Note != m0.Note {
				t.Fatalf("loop %v, %+v: something changed (a folder: %v)", loop, *vmc, err == nil)
			}
			b, _ := json.Marshal(m.Task)
			if strings.Contains(string(b), `"vmc`) {
				t.Fatalf("loop %v, %+v: the task's card has a visual memory: %s", loop, *vmc, b)
			}
		}
	}
}

// A round that couldn't be pictured changes nothing but its line on the card: the task sends what it sends
// without a visual memory and comes out the same.
func TestARoundThatCouldntBePicturedChangesNothing(t *testing.T) {
	hydraVMCPictureSubject(t)
	run := func(vmc *ChatVMC) ([]hydraVMCAsk, SessionMessage) {
		o := newHydraVMCOllama(t, hydraVMCCupScript("# vmc fails\n"),
			map[int]string{2: hydraVMCColour("200 40 40", "40 200 40"), 3: hydraVMCColour("40 200 40", "40 40 200")},
			map[int]string{1: "Make the cup green.", 2: "Make the cup blue."})
		a := hydraVMCApp(t, o, hydraVMCBlender(t))
		m, _, _ := runHydraVMCCupTask(t, a, vmc)
		return o.requests(""), m
	}
	off, m0 := run(nil)
	on, m := run(&ChatVMC{On: true, Ratchet: true})
	if len(on) != len(off) || m.Content != m0.Content || m.Note != m0.Note || m.Task.Kept != m0.Task.Kept {
		t.Fatalf("a round that couldn't be pictured changed the task: %d requests against %d, kept %d against %d", len(on), len(off), m.Task.Kept, m0.Task.Kept)
	}
	for i := range off {
		if on[i].Body != off[i].Body {
			t.Fatalf("request %d (%s) differs:\n%s\n---\n%s", i, off[i].Kind, off[i].Body, on[i].Body)
		}
	}
	if len(m.Task.VMC) != 3 {
		t.Fatalf("the card: %+v", m.Task.VMC)
	}
	for _, c := range m.Task.VMC {
		if c.Line != fmt.Sprintf("Round %d · not pictured: Blender couldn't build the scene again to picture it", c.Round) ||
			c.Error != "It stopped at line 3: NameError: name 'boom' is not defined." || c.Ledger != -1 {
			t.Fatalf("round %d's card: %+v", c.Round, c)
		}
	}
}

// A round whose edits changed nothing is the round it came from: it isn't pictured again (it isn't kept either),
// and the round after it is.
func TestARoundWhoseEditsChangedNothingIsntPicturedAgain(t *testing.T) {
	hydraVMCPictureSubject(t)
	o := newHydraVMCOllama(t, hydraVMCCupScript(""), map[int]string{2: "I'd keep it as it is.", 3: hydraVMCColour("200 40 40", "40 200 40")},
		map[int]string{1: "Make the cup green."})
	a := hydraVMCApp(t, o, hydraVMCBlender(t))
	m, run, folder := runHydraVMCCupTask(t, a, &ChatVMC{On: true})
	if m.Task.Round != 3 || !strings.Contains(m.Content, "# colour: 40 200 40") {
		t.Fatalf("round %d:\n%s", m.Task.Round, m.Content)
	}
	if len(m.Task.VMC) != 2 || m.Task.VMC[0].Round != 1 || m.Task.VMC[1].Round != 3 || m.Task.VMC[1].Ledger != 1 {
		t.Fatalf("the card: %+v", m.Task.VMC)
	}
	if rs := hydraVMCRoundsOf(t, filepath.Join(folder, hydraVMCFolder, run.id)); len(rs) != 2 || rs[1].Asked.Words != "Make the cup green." {
		t.Fatalf("its visual memory: %+v", rs)
	}
}

// A long task whose result isn't a Blender scene isn't pictured: nothing on its card, nothing in the chat's folder.
func TestALongTaskThatIsntABlenderSceneIsntPictured(t *testing.T) {
	hydraVMCPictureSubject(t)
	o := newHydraVMCOllama(t, "Here it is.\n\n```python\ndef area(w, h):\n    return w * h\n\nprint(area(2, 3))\nprint(area(4, 5))\nprint(area(6, 7))\nprint(area(8, 9))\n```\n", nil, nil)
	o.mu.Lock()
	o.kind = "code"
	o.mu.Unlock()
	a := hydraVMCApp(t, o, hydraVMCBlender(t))
	m, _, folder := runHydraVMCCupTask(t, a, &ChatVMC{On: true, Ratchet: true})
	if len(m.Task.Checks) != 1 || m.Task.Checks[0].Outcome != "skipped" {
		t.Fatalf("the check: %+v", m.Task.Checks)
	}
	if _, err := os.Stat(filepath.Join(folder, hydraVMCFolder)); err == nil || len(m.Task.VMC) != 0 || m.Task.VMCDir != "" {
		t.Fatalf("a Python task was pictured: %+v", m.Task.VMC)
	}
}

// The switch turned off while the task runs: no more pictures, and the record stops going out.
func TestTurningTheVisualMemoryOffStopsItMidTask(t *testing.T) {
	hydraVMCPictureSubject(t)
	o := newHydraVMCOllama(t, hydraVMCCupScript(""), map[int]string{2: hydraVMCColour("200 40 40", "40 200 40"), 3: hydraVMCColour("40 200 40", "40 40 200")},
		map[int]string{1: "Make the cup green.", 2: "Make the cup blue."})
	a := hydraVMCApp(t, o, hydraVMCBlender(t))
	o.mu.Lock()
	o.onAsk = func(kind string, round int) {
		if kind == "review" && round == 1 { // round 1 was pictured: the person turns it off
			for _, s := range a.sessions.List() {
				a.sessions.Update(s.ID, func(s *Session) { s.VMC.On = false })
			}
		}
	}
	o.mu.Unlock()
	m, run, folder := runHydraVMCCupTask(t, a, &ChatVMC{On: true})
	if m.Task.Round != 3 || len(m.Task.VMC) != 1 || m.Task.VMC[0].Round != 1 {
		t.Fatalf("round %d, the card: %+v", m.Task.Round, m.Task.VMC)
	}
	for _, q := range o.requests("") {
		if strings.Contains(q.User, hydraVMCHead) {
			t.Fatalf("round %d's %s got the record after the switch went off", q.Round, q.Kind)
		}
	}
	if rs := hydraVMCRoundsOf(t, filepath.Join(folder, hydraVMCFolder, run.id)); len(rs) != 1 {
		t.Fatalf("%d rounds pictured", len(rs))
	}
}

// A visual memory's part that panics doesn't end the task: the round isn't pictured, and the task goes on as it
// would without one.
func TestAPanicInTheVisualMemoryDoesntEndTheTask(t *testing.T) {
	hydraVMCPictureSubject(t)
	settle := vmcSettleFor
	t.Cleanup(func() { vmcSettleFor = settle })
	vmcSettleFor = func(*VMCSettledFile, *VMCRound, VMCFacts) { panic("settling went wrong") }
	o := newHydraVMCOllama(t, hydraVMCCupScript(""), map[int]string{2: hydraVMCColour("200 40 40", "40 200 40")}, map[int]string{1: "Make the cup green."})
	a := hydraVMCApp(t, o, hydraVMCBlender(t))
	m, _, _ := runHydraVMCCupTask(t, a, &ChatVMC{On: true})
	if m.Status != "" || m.Task.Round != 2 || !strings.Contains(m.Content, "# colour: 40 200 40") {
		t.Fatalf("status %q, round %d:\n%s", m.Status, m.Task.Round, m.Content)
	}
	if len(m.Task.VMC) != 2 || m.Task.VMC[1].Line != "Round 2 · not pictured: the visual memory failed" || m.Task.VMC[1].Error != "settling went wrong" {
		t.Fatalf("the card: %+v", m.Task.VMC)
	}
}

// Stopped while its round is being pictured: the scene's run stops with it, and the card says so.
func TestStoppingALongTaskWhileItsRoundIsPicturedSaysSo(t *testing.T) {
	hydraVMCPictureSubject(t)
	o := newHydraVMCOllama(t, hydraVMCCupScript("# slow vmc\n"), nil, nil)
	blender := hydraVMCBlender(t)
	a := hydraVMCApp(t, o, blender)
	run, chat, _ := startHydraVMCTask(t, a, &ChatVMC{On: true}, hydraVMCCupGoal, true)
	for end := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		run.mu.Lock()
		picturing := len(run.rec.VMC) > 0 && run.rec.VMC[0].Snapping
		run.mu.Unlock()
		if picturing {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the round was never pictured")
		}
	}
	time.Sleep(300 * time.Millisecond) // the scene's run has started
	start := time.Now()
	run.cancel()
	m := waitHydraVMCTask(t, a, run, chat)
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("stopping took %s", took)
	}
	if m.Status != "cancelled" || len(m.Task.VMC) != 1 || m.Task.VMC[0].Line != "Round 1 · not pictured: stopped" || m.Task.VMC[0].Error != "" {
		t.Fatalf("status %q, the card: %+v", m.Status, m.Task.VMC)
	}
	if out, _ := exec.Command("pgrep", "-f", blender).Output(); len(out) > 0 {
		t.Fatalf("the scene's run is still going: %s", out)
	}
}

// A round whose picture takes longer than the time it's given isn't pictured, and the task goes on.
func TestARoundsPictureThatTakesTooLongIsLeftOut(t *testing.T) {
	hydraVMCPictureSubject(t)
	was := hydraVMCTime
	t.Cleanup(func() { hydraVMCTime = was })
	hydraVMCTime = 2 * time.Second
	o := newHydraVMCOllama(t, hydraVMCCupScript("# slow vmc\n"), nil, nil)
	a := hydraVMCApp(t, o, hydraVMCBlender(t))
	m, _, _ := runHydraVMCCupTask(t, a, &ChatVMC{On: true})
	if m.Status != "" || len(m.Task.VMC) != 1 || m.Task.VMC[0].Line != "Round 1 · not pictured: it took longer than 2 seconds" {
		t.Fatalf("status %q, the card: %+v", m.Status, m.Task.VMC)
	}
}

// runHydraVMCCupTask is runHydraVMCTask with the cup's goal in looping mode.
func runHydraVMCCupTask(t *testing.T, a *App, vmc *ChatVMC) (SessionMessage, *taskRun, string) {
	t.Helper()
	return runHydraVMCTask(t, a, vmc, hydraVMCCupGoal, true)
}

func hydraVMCRealPath(t *testing.T, p string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// ---------- choosing a round ----------

// Rounds are chosen by how far they got as before; at the same grade the one that broke nothing settled wins,
// then the higher score, then the later round; a round the ratchet refused is never kept.
func TestARoundThatBrokeASettlementRanksBelowAnEqualOne(t *testing.T) {
	passed := resultCheck{Outcome: "passed"}
	wrong := resultCheck{Outcome: "wrong_scene", Faults: 1, Seen: 1}
	round := func(c resultCheck, v *hydraVMCRound) roundResult {
		return roundResult{Round: 2, Text: "x", Check: c, vmc: v}
	}
	broken := &hydraVMCRound{Broken: []string{"Bucket"}}
	clean := &hydraVMCRound{}
	scored := func(s float64) *hydraVMCRound { return &hydraVMCRound{Score: s, Scored: true} }
	for _, c := range []struct {
		name       string
		this, best roundResult
		kept       bool
	}{
		{"no visual memory: a tie goes to the later round", round(passed, nil), round(passed, nil), true},
		{"no visual memory: further wins", round(passed, nil), round(wrong, nil), true},
		{"no visual memory: not as far loses", round(wrong, nil), round(passed, nil), false},
		{"a tie: it broke a settlement, the best didn't", round(passed, broken), round(passed, clean), false},
		{"a tie: the best broke one, it didn't", round(passed, clean), round(passed, broken), true},
		{"a tie: both broke one, the later round", round(passed, broken), round(passed, broken), true},
		{"a tie: the best wasn't pictured", round(passed, broken), round(passed, nil), false},
		{"a tie: the higher score", round(passed, scored(0.9)), round(passed, scored(0.8)), true},
		{"a tie: the lower score", round(passed, scored(0.7)), round(passed, scored(0.8)), false},
		{"a tie: no score to compare, the later round", round(passed, scored(0.7)), round(passed, clean), true},
		{"further, but it broke a settlement: without the ratchet it's kept", round(passed, broken), round(wrong, clean), true},
		{"further, but the ratchet refused it", round(passed, &hydraVMCRound{Broken: []string{"Bucket"}, Refused: true}), round(wrong, clean), false},
		{"not as far, though the best broke one", round(wrong, clean), round(passed, broken), false},
	} {
		if got := c.this.keptOver(c.best); got != c.kept {
			t.Errorf("%s: kept %v", c.name, got)
		}
	}
}

// What a round was asked, as its visual memory keeps it: the task, a review's critique, or a check's own fault
// without the measurements that name every object.
func TestWhatEachRoundOfALongTaskWasAsked(t *testing.T) {
	req := taskReq{Goal: "a cup on a table"}
	scene := resultCheck{Outcome: "wrong_scene", Error: "Cup is out of frame.", Measured: "Cup at (0, 0, 1), size (1, 1, 1): out of frame.\nTable at (0, 0, 0)…",
		Summary: "Ran the script, but the scene is wrong. Cup is out of frame."}
	scene.Critique = sceneCritique("Blender 5.2.2", scene)
	look := resultCheck{Outcome: "wrong_scene", Look: true, Error: "In a render from the camera, qwen3.8:27b can't make out Cup. It can make out Table, Floor."}
	look.Critique = sceneCritique("Blender 5.2.2", look)
	crash := resultCheck{Outcome: "failed", Line: 4, Error: "NameError: name 'cup' is not defined", Summary: "The script crashed in Blender 5.2.2 here at line 4: NameError: name 'cup' is not defined."}
	crash.Critique = crashCritique("run_blender", "Blender 5.2.2", crash)
	for _, c := range []struct {
		name      string
		base      roundResult
		words, by string
	}{
		{"the first round", roundResult{}, "a cup on a table", "words"},
		{"after a review", roundResult{Round: 1, Text: "x", Check: resultCheck{Outcome: "passed"}, Critique: "The cup should be red."}, "The cup should be red.", "model"},
		{"after a wrong scene", roundResult{Round: 1, Text: "x", Check: scene, Critique: scene.Critique}, "Cup is out of frame.", "model"},
		{"after a look", roundResult{Round: 1, Text: "x", Check: look, Critique: look.Critique}, "In a render from the camera, qwen3.8:27b can't make out Cup.", "model"},
		{"after a crash", roundResult{Round: 1, Text: "x", Check: crash, Critique: crash.Critique}, crash.Summary, "model"},
		{"a review after a wrong scene", roundResult{Round: 1, Text: "x", Check: scene, Critique: "Move the cup in."}, "Move the cup in.", "model"},
	} {
		if words, by := hydraVMCAsked(req, c.base); words != c.words || by != c.by {
			t.Errorf("%s: %q by %s", c.name, words, by)
		}
	}
}

// The record goes after the critique, only for a round that improves a result, only when there is one; the
// critique itself is untouched.
func TestTheRecordGoesAfterTheCritique(t *testing.T) {
	a := &App{sessions: NewSessionStore(t.TempDir())}
	chat := a.sessions.New()
	chat.VMC = &ChatVMC{On: true}
	if err := a.sessions.Save(chat); err != nil {
		t.Fatal(err)
	}
	record := "[Chimera VMC: round 3.]\nSettled: Bucket."
	v := &hydraVMC{app: a, session: chat.ID, words: record, last: 3, refused: map[int][]string{}}
	base := roundResult{Round: 4, Text: "```python\nimport bpy\n```", Critique: "Make it red.\n", vmc: &hydraVMCRound{Ledger: 3}}
	if got := v.withBrief(base).Critique; got != "Make it red.\n\n"+hydraVMCHead+record {
		t.Fatalf("%q", got)
	}
	if base.Critique != "Make it red.\n" {
		t.Fatal("the round's own critique changed")
	}
	for ledger, where := range map[int]string{
		2: "This round improves the result pictured as round 2 in this record. Round 3 after it wasn't kept.\n",
		0: "This round improves the result pictured as round 0 in this record. Rounds 1 to 3 after it weren't kept.\n",
	} {
		older := base
		older.vmc = &hydraVMCRound{Ledger: ledger}
		if got := v.withBrief(older).Critique; got != "Make it red.\n\n"+hydraVMCHead+where+record {
			t.Errorf("improving round %d: %q", ledger, got)
		}
	}
	unpictured := base
	unpictured.vmc = nil
	if got := v.withBrief(unpictured).Critique; got != "Make it red.\n\n"+hydraVMCHead+"The result this round improves wasn't pictured, so it isn't in this record.\n"+record {
		t.Fatalf("%q", got)
	}
	noCritique := base
	noCritique.Critique = ""
	if got := v.withBrief(noCritique).Critique; got != hydraVMCHead+record {
		t.Fatalf("%q", got)
	}
	for name, b := range map[string]roundResult{"the first round": {}, "an empty result": {Round: 2, Critique: "It stopped."}} {
		if got := v.withBrief(b); got.Critique != b.Critique {
			t.Errorf("%s got a record: %q", name, got.Critique)
		}
	}
	if got := (&hydraVMC{app: a, session: chat.ID, last: 1}).withBrief(base); got.Critique != base.Critique {
		t.Errorf("no words, yet a record: %q", got.Critique)
	}
	if got := (*hydraVMC)(nil).withBrief(base); got.Critique != base.Critique {
		t.Errorf("no visual memory, yet a record: %q", got.Critique)
	}
	// Switched off since: nothing goes out, now or later.
	chat.VMC.On = false
	if err := a.sessions.Save(chat); err != nil {
		t.Fatal(err)
	}
	if got := v.withBrief(base); got.Critique != base.Critique || v.words != "" {
		t.Errorf("switched off, yet a record: %q", got.Critique)
	}
}

// The card's line says what the round's picture found, in the order the screens show it.
func TestALongTasksRoundLines(t *testing.T) {
	for _, c := range []struct {
		card TaskVMC
		same bool
		want string
	}{
		{TaskVMC{Round: 1, Ledger: 0}, false, "Round 1 · first picture"},
		{TaskVMC{Round: 2, Ledger: 1}, false, "Round 2 · nothing settled yet"},
		{TaskVMC{Round: 3, Ledger: 2, Settled: 2, Broken: []string{"Bucket"}}, false, "Round 3 · 2 settled · 1 broken"},
		{TaskVMC{Round: 4, Ledger: 2, Settled: 2, Broken: []string{"Bucket"}, Refused: true}, true, "Round 4 · the same as the last picture · 2 settled · 1 broken · not kept"},
	} {
		if got := hydraVMCLine(c.card, c.same); got != c.want {
			t.Errorf("%q, not %q", got, c.want)
		}
	}
	for d, want := range map[time.Duration]string{10 * time.Minute: "10 minutes", time.Minute: "1 minute", 2 * time.Second: "2 seconds", time.Second: "1 second"} {
		if got := hydraVMCDuration(d); got != want {
			t.Errorf("%s: %q", d, got)
		}
	}
	for parts, want := range map[string]string{"Bucket": "Bucket", "Bucket,Boom": "Bucket and Boom", "A,B,C": "A, B and C", "A,B,C,D,E,F": "A, B, C, D and 2 more"} {
		if got := hydraVMCParts(strings.Split(parts, ",")); got != want {
			t.Errorf("%s: %q", parts, got)
		}
	}
	for c, want := range map[resultCheck]string{
		{Outcome: "passed"}:                "",
		{Outcome: "wrong_scene"}:           "",
		{Outcome: "unsure"}:                "",
		{Outcome: "unsure", Partway: true}: "the script stopped before its end",
		{Outcome: "failed"}:                "the script crashed before it finished the scene",
		{Outcome: "skipped", Summary: "Didn't run the script: Blender isn't installed on this computer."}: "the script didn't run here (Blender isn't installed on this computer)",
	} {
		if got := hydraVMCUnpictured(c); got != want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

// A round still being pictured when Chimera closed says so when the chat opens again.
func TestARoundBeingPicturedWhenChimeraClosed(t *testing.T) {
	rec := &TaskRecord{VMC: []TaskVMC{{Round: 1, Ledger: 0, Line: "Round 1 · first picture"}, {Round: 2, Ledger: -1, Snapping: true, Line: "Round 2 · picturing the scene…"}}}
	interruptChecks(rec)
	if rec.VMC[0].Line != "Round 1 · first picture" || rec.VMC[1].Snapping || rec.VMC[1].Line != "Round 2 · not pictured: Chimera was closed" {
		t.Fatalf("%+v", rec.VMC)
	}
}

// ---------- the scene, with real Blender ----------

// The visual memory's own run of a script: seeded, so a scene with random parts and a set's order comes out
// the same each time; stopped at its render with the scene saved; a scene with no camera saved too; and a
// script that crashes says where.
func TestTheVisualMemoryBuildsALongTasksSceneTheSameEachTime(t *testing.T) {
	path := testBlender(t)
	if !checkSandboxOK() {
		t.Skip("needs a sandbox")
	}
	a := &App{dataDir: t.TempDir()}
	a.tools = NewToolScanner(a)
	a.tools.ext["blender"] = ToolInfo{ID: "blender", Have: true, Path: path, Version: "Blender 5.2.2"}
	const scene = `import bpy, random
for o in list(bpy.data.objects):
    bpy.data.objects.remove(o)
for i in range(3):
    bpy.ops.mesh.primitive_cube_add(size=0.5, location=(random.uniform(-3, 3), random.uniform(-3, 3), 0))
    bpy.context.object.name = "Rock%d" % i
for i, name in enumerate({"Ash", "Birch", "Cedar", "Dogwood", "Elm"}):  # a set's order is a hash's
    bpy.ops.mesh.primitive_cylinder_add(radius=0.1, location=(i, 5, 0))
    bpy.context.object.name = name
`
	const render = `bpy.ops.object.camera_add(location=(0, -10, 4))
bpy.context.scene.camera = bpy.context.object
bpy.context.scene.render.engine = "CYCLES"
bpy.context.scene.cycles.samples = 4096
bpy.context.scene.render.resolution_x, bpy.context.scene.render.resolution_y = 3840, 2160
bpy.context.scene.render.filepath = "//never.png"
bpy.ops.render.render(write_still=True)
bpy.ops.mesh.primitive_monkey_add()  # never reached: the render stops the run
bpy.context.object.name = "AfterTheRender"
`
	objects := func(blend string) string {
		t.Helper()
		out, err := exec.Command(path, "-b", "--factory-startup", "--disable-autoexec", blend, "--python-expr",
			"import bpy, json\nprint('OBJECTS ' + json.dumps(sorted([o.name, [round(x, 4) for x in o.location]] for o in bpy.data.objects)))").CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		for _, l := range strings.Split(string(out), "\n") {
			if s, ok := strings.CutPrefix(l, "OBJECTS "); ok {
				return s
			}
		}
		t.Fatalf("no objects in %s:\n%s", blend, out)
		return ""
	}
	dir := t.TempDir()
	start := time.Now()
	var seen []string
	for i, script := range []string{scene + render, scene + render, scene} {
		out := filepath.Join(dir, fmt.Sprintf("scene-%d.blend", i))
		if err := a.hydraVMCScene(context.Background(), script, out); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		seen = append(seen, objects(out))
	}
	t.Logf("three runs in %.1f s", time.Since(start).Seconds())
	// The third has no camera and no render: saved when the script ended, the same scene but the camera.
	if seen[0] != seen[1] || strings.Replace(seen[0], `["Camera", [0.0, -10.0, 4.0]], `, "", 1) != seen[2] {
		t.Fatalf("the same script made different scenes:\n%s\n%s\n%s", seen[0], seen[1], seen[2])
	}
	if !strings.Contains(seen[0], `"Rock2"`) || !strings.Contains(seen[0], `"Elm"`) || strings.Contains(seen[0], "AfterTheRender") {
		t.Fatalf("the scene isn't the one at the render: %s", seen[0])
	}
	if strings.Contains(seen[0], `["Rock0", [0.0, 0.0, 0.0]]`) {
		t.Fatalf("the rocks weren't placed at random: %s", seen[0])
	}
	err := a.hydraVMCScene(context.Background(), "import bpy\nbpy.ops.mesh.primitive_cube_add()\nbpy.context.object.no_such_call()\n", filepath.Join(dir, "crash.blend"))
	if err == nil || !strings.Contains(err.Error(), "it stopped at line 3: AttributeError") {
		t.Fatalf("a crash: %v", err)
	}
	if fileExists(filepath.Join(dir, "crash.blend")) {
		t.Fatal("a crashed script left a scene")
	}
}
