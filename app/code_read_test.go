package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A small game that's mostly script, big enough to have its code read through.
func readableGame(rule string) string {
	var b strings.Builder
	b.WriteString("<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><title>Statues</title><link rel=\"stylesheet\" href=\"game.css\"><script type=\"importmap\">{\"imports\":{\"far\":\"https://cdn.example/far.js\"}}</script></head><body><canvas id=\"c\" width=\"300\" height=\"200\"></canvas>\n<script type=\"module\">\nimport { turn } from './turn.js';\nconst g = document.getElementById('c').getContext('2d');\ng.fillStyle = '#264'; g.fillRect(0, 0, 300, 200);\n")
	for i := range 150 {
		b.WriteString("function step" + string(rune('a'+i%26)) + strings.Repeat("x", i/26) + "(t) { return Math.sin(t * " + string(rune('1'+i%9)) + ") + turn(t); }\n")
	}
	b.WriteString(rule + "\n</script></body></html>")
	return b.String()
}

func TestCheckPageHasTheCodeReadThrough(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	thinks := ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 65536, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "low", "high"}, ThinkDefault: "high"}
	mute := ModelInfo{Name: "plain:30b", ParamsB: 30, CtxMax: 65536, Caps: []string{"completion"}}
	ts, b := newJobBench(t, pc("m", "FX2", mute), pc("a", "FX1", thinks))
	ts.set, ts.asked = toolSetSite, "Make a game where the statues only move while nobody looks at them."
	put := func(name, text string) { os.WriteFile(filepath.Join(ts.folder, name), []byte(text), 0o644) }
	const rule = "function face(s, p) { s.rotation.y += p - s.rotation.y; } // every frame, seen or not"
	put("index.html", readableGame(rule))
	put("turn.js", "export function turn(t) {\n  return t % 6;\n}\n")
	put("game.css", "canvas { display: block }\n")
	b.say = func(submitReq, int) genEvent {
		return genEvent{Type: "done", Tokens: 9000, TokPerSec: 40, Content: "I read it [twice].\n```json\n" + `[{"code":"s.rotation.y += p-s.rotation.y;","happens":"A statue turns to you while you look at it.","fix":"Turn it only while it's unseen."},
{"code":"return t % 6;","happens":"It jumps back every 6 seconds.","fix":""},
{"code":"player.position.add(velocity.multiplyScalar(dt))","happens":"You walk through walls.","fix":"Collide."}]` + "\n```"}
	}
	first := make(chan struct{})
	b.gate["a"] = first
	res, shown, bad := toolCall(t, ts, "check_page", `{"path":"index.html"}`)
	if bad || !strings.HasSuffix(shown, ": no errors; another computer reads its code through") || !strings.Contains(res, "\n- code-read: ") || !strings.Contains(res, "In ten minutes or so what it finds comes at the end of one of your tools' results") {
		t.Fatalf("(%s) %s", shown, res)
	}
	put("index.html", strings.Replace(readableGame(rule), "<canvas", "<!-- a line more -->\n<canvas", 1)) // changed since: the lines are those of now
	put("turn.js", "export function turn(t) {\n  return t;\n}\n")
	close(first)
	res, _, bad = toolCall(t, ts, "job_results", `{"wait_seconds":20}`)
	for _, w := range []string{"- code-read: done by m-a on FX1", "What breaks it, the worst first.",
		"1. line 157 of `index.html`, `s.rotation.y += p-s.rotation.y;`: A statue turns to you while you look at it. What it would change: Turn it only while it's unseen.",
		"2. line 2 of `turn.js` as it was read, changed since, `return t % 6;`: It jumps back every 6 seconds.",
		"(1 more was left out: the code quoted isn't in the page.)"} {
		if bad || !strings.Contains(res, w) {
			t.Errorf("%q isn't in:\n%s", w, res)
		}
	}
	b.mu.Lock()
	r, n := b.got[0], len(b.got)
	b.mu.Unlock()
	said := r.Messages[1].Content
	if n != 1 || r.Target != "a" || r.Think != "low" {
		t.Fatalf("%d requests: to %s, thinking %s", n, r.Target, r.Think)
	}
	for _, w := range []string{"\"\"\"\nMake a game where the statues only move while nobody looks at them.\n\"\"\"", "The file `index.html`:\n```\n<!doctype html>", rule, "The file `turn.js`:\n```\nexport function turn(t) {\n  return t % 6;\n}\n```", "The file `game.css`:"} {
		if !strings.Contains(said, w) {
			t.Errorf("%q isn't in:\n%.3000s", w, said)
		}
	}
	// Not again by itself for a small change; asked, it is, but not when nothing has changed.
	if res, _, _ = toolCall(t, ts, "check_page", `{"path":"index.html"}`); strings.Contains(res, "code-read") {
		t.Errorf("read again by itself:\n%s", res)
	}
	if res, _, _ = toolCall(t, ts, "check_page", `{"path":"index.html","read_code":true}`); !strings.Contains(res, "\n- code-read 2: ") {
		t.Errorf("not read again when asked:\n%s", res)
	}
	toolCall(t, ts, "job_results", `{"wait_seconds":20}`)
	if res, _, _ = toolCall(t, ts, "check_page", `{"path":"index.html","read_code":true}`); !strings.Contains(res, "Its code wasn't given to a reader: it hasn't changed since it was read.") {
		t.Errorf("read again unchanged:\n%s", res)
	}
	// Mostly new, it's read again by itself, but not while something is wrong with it, nor when it's not to be.
	fresh := strings.ReplaceAll(readableGame(rule), "Math.sin", "Math.cos")
	put("index.html", strings.Replace(fresh, "const g =", "nothing.here();\nconst g =", 1))
	if res, _, _ = toolCall(t, ts, "check_page", `{"path":"index.html"}`); !strings.Contains(res, "nothing is not defined") || strings.Contains(res, "code-read") {
		t.Errorf("read while it breaks:\n%s", res)
	}
	put("index.html", fresh)
	if res, _, _ = toolCall(t, ts, "check_page", `{"path":"index.html","read_code":false}`); strings.Contains(res, "code-read") {
		t.Errorf("read when it wasn't to be:\n%s", res)
	}
	gate := make(chan struct{})
	b.mu.Lock()
	b.gate["a"] = gate
	b.mu.Unlock()
	if res, _, _ = toolCall(t, ts, "check_page", `{"path":"index.html"}`); !strings.Contains(res, "\n- code-read 3: ") {
		t.Errorf("not read again when it's mostly new:\n%s", res)
	}
	if res, _, _ = toolCall(t, ts, "check_page", `{"path":"index.html"}`); !strings.Contains(res, "A reader has its code already:\n- code-read 3: ") {
		t.Errorf("handed over twice:\n%s", res)
	}
	close(gate)
	toolCall(t, ts, "job_results", `{"wait_seconds":20}`)
	// A page with little script is left alone; asked for one with none, it says so.
	put("words.html", "<!doctype html><html><head><title>W</title></head><body><h1>Words</h1><p>Only words.</p><script>document.title += '!'</script></body></html>")
	if res, _, _ = toolCall(t, ts, "check_page", `{"path":"words.html"}`); strings.Contains(res, "code-read") {
		t.Errorf("a page of words:\n%s", res)
	}
	// Nor is one with more words and markup than script: a site's page.
	put("site.html", strings.Replace(readableGame(rule), "<canvas", "<p>"+strings.Repeat("Many words of a site. ", 1200)+"</p><canvas", 1))
	if res, _, _ = toolCall(t, ts, "check_page", `{"path":"site.html"}`); strings.Contains(res, "code-read") {
		t.Errorf("a site's page:\n%s", res)
	}
	put("bare.html", "<!doctype html><html><head><title>B</title></head><body><h1>Bare</h1></body></html>")
	if res, _, _ = toolCall(t, ts, "check_page", `{"path":"bare.html","read_code":true}`); !strings.Contains(res, "it has no script of its own") {
		t.Errorf("a page with no script:\n%s", res)
	}
	// Older tool sets never do it.
	ts.set = toolSetSteps
	put("index.html", strings.ReplaceAll(fresh, "Math.cos", "Math.tan"))
	if res, _, _ = toolCall(t, ts, "check_page", `{"path":"index.html"}`); strings.Contains(res, "code-read") {
		t.Errorf("set 11:\n%s", res)
	}
}

// What a reader found comes with whatever tool the lead calls next, once, and of another job that it's back: on
// Dec 22 2026 a game's finds lay unread for the rest of its run.
func TestWhatComesBackGoesWithTheNextTool(t *testing.T) {
	thinks := ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 65536, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "low", "high"}, ThinkDefault: "high"}
	ts, b := newJobBench(t, pc("a", "FX1", thinks), pc("b", "FX2", thinks))
	ts.set = toolSetSite
	b.say = func(r submitReq, _ int) genEvent {
		if strings.Contains(r.Messages[len(r.Messages)-1].Content, "Fail") {
			return genEvent{Type: "error", Reason: "it broke"}
		}
		return genEvent{Type: "done", Tokens: 900, TokPerSec: 40, Content: "The hall is dark."}
	}
	gate := map[string]chan struct{}{"a": make(chan struct{}), "b": make(chan struct{})}
	b.mu.Lock()
	b.gate["a"], b.gate["b"] = gate["a"], gate["b"]
	b.mu.Unlock()
	read := func(task string) string {
		return ts.handReader(&remoteJob{Name: codeReadName, reads: "code of " + task, Task: task, found: func(a string) string { return "What breaks it:\n1. " + a }}, 4000, 1000, nil)
	}
	over := func() {
		t.Helper()
		for i := 0; ts.jobs.going() > 0; i++ {
			if i > 400 {
				t.Fatal("it never ended")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if l := read("Read this."); !strings.HasPrefix(l, "code-read: ") {
		t.Fatal(l)
	}
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"critic","task":"Say what's wrong."}]}`)
	if res, _, _ := toolCall(t, ts, "list_files", `{}`); strings.Contains(res, "Meanwhile") {
		t.Errorf("before either was over: %s", res)
	}
	close(gate["a"])
	close(gate["b"])
	over()
	res, shown, bad := toolCall(t, ts, "list_files", `{}`)
	own, back, _ := strings.Cut(res, jobsBackHead)
	if bad || own == "" || !strings.HasSuffix(shown, "; what code-read found came with it") || !strings.Contains(back, "\n- code-read: done by ") ||
		!strings.Contains(back, "\n```\nWhat breaks it:\n1. The hall is dark.\n```") || !strings.Contains(back, "\n- critic: done by ") || !strings.HasSuffix(back, "\njob_results gives what it gave back.") {
		t.Errorf("(%s) %s", shown, res)
	}
	if res, shown, _ := toolCall(t, ts, "list_files", `{}`); strings.Contains(res, "Meanwhile") || strings.Contains(shown, "came with it") {
		t.Errorf("told again (%s): %s", shown, res)
	}
	if res, _, _ := toolCall(t, ts, "job_results", `{}`); strings.Count(res, "The hall is dark.") != 1 || !strings.Contains(res, "(you've had its answer; ask for it by name to have it again)") {
		t.Errorf("job_results after it: %s", res)
	}
	// One that failed is said to have, and nothing more of it.
	read("Fail at this.")
	over()
	if res, shown, _ := toolCall(t, ts, "list_files", `{}`); !strings.Contains(res, jobsBackHead+"\n- code-read 2: not done: ") || strings.Contains(shown, "came with it") || strings.Contains(res, "job_results gives") {
		t.Errorf("one that failed (%s): %s", shown, res)
	}
	// job_results says it itself, and what it wasn't asked about comes after it.
	read("Read that too.")
	over()
	if res, _, _ := toolCall(t, ts, "job_results", `{}`); strings.Contains(res, "Meanwhile") || !strings.Contains(res, "- code-read 3: done by ") {
		t.Errorf("job_results: %s", res)
	}
	read("And that one.")
	over()
	if res, _, _ := toolCall(t, ts, "job_results", `{"names":["critic"]}`); !strings.Contains(res, jobsBackHead+"\n- code-read 4: done by ") || strings.Count(res, "critic: done by") != 1 {
		t.Errorf("job_results of another: %s", res)
	}
	// One an earlier reply handed over comes too when it ends in this one, but not when the message said it was back.
	for as, want := range map[string]bool{"going": true, "back": false} {
		read("Kept from before, " + as)
		ts.jobs.mu.Lock()
		j := ts.jobs.jobs[len(ts.jobs.jobs)-1]
		j.reply, j.toldAs, j.toldIn = "an earlier one", as, ts.jobs.reply
		ts.jobs.mu.Unlock()
		over()
		if res, _, _ := toolCall(t, ts, "list_files", `{}`); strings.Contains(res, "Meanwhile") != want {
			t.Errorf("told as %s: %s", as, res)
		}
	}
	read("And this.")
	over()
	ts.set = toolSetSteps
	if res, _, _ := toolCall(t, ts, "list_files", `{}`); strings.Contains(res, "Meanwhile") {
		t.Errorf("tool set 11: %s", res)
	}
	// It stays when room is made, and in what a summary is written from.
	long := ToolRound{Calls: []ToolCall{{Name: "read_file", Result: strings.Repeat("a line of code\n", 200) + jobsBackHead + back, Shown: "Read it"}}}
	small := compactRound(long, true).Calls[0].Result
	if !strings.HasPrefix(small, "[Chimera: taken out of the chat to make room: ") || !strings.HasSuffix(small, jobsBackHead+back) || strings.Contains(small, "a line of code") {
		t.Errorf("made smaller: %s", small)
	}
	sess := &Session{Start: &ChatStart{Engine: "x", Tools: toolSetSite}, Messages: []SessionMessage{{Role: "user", Content: "make a game"}, {Role: "assistant", Content: "Here it is.", Rounds: []ToolRound{long}}, {Role: "user", Content: "thanks"}}}
	if tr := compactTranscript(sess, 0, 2, compactReadMax); !strings.Contains(tr, "gave back: - code-read: done by ") || strings.Contains(tr, "a line of code") {
		t.Errorf("what a summary is written from: %s", tr)
	}
	if n := sentWhole(sess, 2); n != estimateTokens(back) {
		t.Errorf("%d tokens go whole, not %d", n, estimateTokens(back))
	}
}

func TestThePagesOwnCode(t *testing.T) {
	dir := t.TempDir()
	put := func(name, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	}
	put("game/index.html", `<link href="../look.css" rel="stylesheet"><script type="x-shader/x-vertex">void main(){}</script><script src="https://cdn.example/three.js"></script><script src="lib/three.min.js"></script><script src='js/main.js' type="module"></script><script>let a = "data:image/png;base64,`+strings.Repeat("QUJD", 60)+`"</script><script src="../../out.js"></script>`)
	put("look.css", "a{}")
	put("game/lib/three.min.js", strings.Repeat("function(){return 1};", 400))
	put("game/js/main.js", "import * as THREE from 'three';\nimport { a } from './a.js'\nconst b = await import(\"../b.js\");\nimport './a.js';\n")
	put("game/js/a.js", "import './main.js'; export const a = 1;\n")
	put("game/b.js", "export default 2;\n")
	files, script, rest := pageCode(dir, "game/index.html")
	var names []string
	for _, f := range files {
		names = append(names, f.Name)
	}
	if got := strings.Join(names, " "); got != "game/index.html game/js/main.js game/js/a.js game/b.js look.css" {
		t.Errorf("its files: %s", got)
	}
	if want := len(`let a = "data:…"`) + len("import * as THREE from 'three';\nimport { a } from './a.js'\nconst b = await import(\"../b.js\");\nimport './a.js';\n") + len("import './main.js'; export const a = 1;\n") + len("export default 2;\n"); script != want || rest < 100 {
		t.Errorf("%d characters of script (want %d), %d of the rest", script, want, rest)
	}
	if files, script, _ := pageCode(dir, "none.html"); files != nil || script != 0 {
		t.Errorf("a page that isn't there: %v", files)
	}
}

func TestWhatACodeReaderFound(t *testing.T) {
	read := []codeFile{{"a.html", "<script>\nlet speed = 4;\nfunction go(dt) {\n  me.x += speed * dt;   // on and on\n}\n</script>"}}
	same := func(string) string { return read[0].Text }
	for _, c := range [][2]string{
		{`[{"code":"me.x += speed*dt;","happens":"It goes on past the wall.","fix":"Stop at 10."}]`, "1. line 4 of `a.html`, `me.x += speed*dt;`: It goes on past the wall. What it would change: Stop at 10."},
		{`[{"code":"function go(dt) { … // on and on","happens":"Never ends."}]`, "1. line 3 of `a.html`"},
		{`[{"code":"me.x … += speed * dt;","happens":"Past the wall."}]`, "1. line 4 of `a.html`"},
		{`[{"code":"speed","happens":"Too short to say."}]`, "It found nothing that breaks it.\n(1 more was left out"},
		{`[]`, "It found nothing that breaks it."},
		{`[{"code":"me.x += speed * dt;","happens":""}]`, "It found nothing that breaks it."},
		{"The code is fine as it is.", "The code is fine as it is."},
		{"```\n{\"code\": \"me.x += speed * dt;\", \"happens\": \"Past the wall.\", \"fix\": \"\"}\n{\"code\": \"let speed = 4;\", \"happens\": \"Too fast.\"}\n```", "2. line 2 of `a.html`, `let speed = 4;`: Too fast."},
	} {
		if got := codeFound(c[0], read, same); !strings.Contains(got, c[1]) {
			t.Errorf("%s gives\n%s\nwant %q in it", c[0], got, c[1])
		}
	}
	if got := codeFound(`[{"code":"me.x += speed * dt;","happens":"Past the wall."}]`, read, func(string) string { return "" }); !strings.Contains(got, "1. line 4 of `a.html` as it was read, changed since, ") {
		t.Errorf("a file that's gone:\n%s", got)
	}
}

// A reader goes to a computer quick enough to be through before it has to stop thinking, when there is one,
// and may think a third longer than other jobs.
func TestAReaderGoesWhereItCanFinish(t *testing.T) {
	thinks := func(tokS float64) ModelInfo {
		return ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 65536, TokS: tokS, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "low", "high"}, ThinkDefault: "high"}
	}
	ts, b := newJobBench(t, pc("slow", "FX4", thinks(25)), pc("quick", "FX1", thinks(40)))
	ts.set = toolSetSite
	hold := make(chan struct{})
	b.gate["quick"], b.gate["slow"] = hold, hold
	b.say = func(submitReq, int) genEvent { return genEvent{Type: "done", Content: "[]"} }
	give := func(wrote float64) *remoteJob {
		j := &remoteJob{Name: "read", reads: "something", Task: "Read it.", found: func(s string) string { return s }}
		if line := ts.handReader(j, 1000, wrote, nil); line == "" {
			t.Fatal("nobody could")
		}
		return j
	}
	one, two := give(codeReadWrote), give(codeReadWrote) // the second waits for the quick one, with the slow one free
	time.Sleep(50 * time.Millisecond)
	ts.jobs.mu.Lock()
	if one.not["quick"] || !one.not["slow"] || one.state != "running" || two.state != "waiting" {
		t.Errorf("a long read: %v %s, then %v %s", one.not, one.state, two.not, two.state)
	}
	ts.jobs.mu.Unlock()
	three := give(proofWrote) // short enough for both
	time.Sleep(50 * time.Millisecond)
	ts.jobs.mu.Lock()
	if len(three.not) != 0 || three.state != "running" {
		t.Errorf("a short read: %v %s", three.not, three.state)
	}
	ts.jobs.mu.Unlock()
	close(hold)
	toolCall(t, ts, "job_results", `{"wait_seconds":20,"wait_for":"all"}`)
	b.mu.Lock()
	b.ds = []DeviceView{pc("slow", "FX4", thinks(25))}
	b.mu.Unlock()
	if j := give(codeReadWrote); len(j.not) != 0 { // the only one there is gets it all the same
		t.Errorf("the slow one alone: %v", j.not)
	}
	if got := (&remoteJob{reads: "words"}).thinkTime(); got != jobThinkTime*4/3 || (&remoteJob{}).thinkTime() != jobThinkTime {
		t.Errorf("a reader may think for %s, another job for %s", got, (&remoteJob{}).thinkTime())
	}
}

// What a computer takes for a job is learned as for one of the usual length, or a critic's long thinking there
// would send every page to a slower one.
func TestALongJobDoesntMakeItsComputerSlow(t *testing.T) {
	for _, c := range [][4]float64{{120, 2500, 50, 120}, {660, 26000, 40, 85}, {600, 4000, 0, 600}, {100, 9000, 50, 60}, {900, 3000, 20, 900}} {
		if got := usualSecs(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%v s, %v tokens at %v a second: %v, want %v", c[0], c[1], c[2], got, c[3])
		}
	}
}
