package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// A long job goes on by itself (ollama_goes_on.go), against a stand-in for Ollama.

// writesParts are n calls that each write a file of their own.
func writesParts(from, n int) (out []toolsReply) {
	for i := range n {
		out = append(out, callsTool("write_file", fmt.Sprintf(`{"path":"part-%03d.txt","content":"Part %d of the job."}`, from+i, from+i)))
	}
	return out
}

// toldToEnd says whether a request asks for the last word, and hasTools whether it has tools.
func toldToEnd(req map[string]any) bool { return strings.HasPrefix(lastOf(req), lastWordMark) }
func hasTools(req map[string]any) bool  { _, has := req["tools"]; return has }

// A reply that writes file after file goes on after 60 steps and after 120, with its limits anew, until it's done: no word is said to
// its model on the way, and nobody has to type "Go on.".
func TestALongJobGoesOnPastSixtySteps(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	folder := chatFolderWith(t, nil)
	o.next(append(writesParts(1, 130), toolsSay("All 130 parts are written."))...)
	sess, reply := sayAndKeep(t, a, chatReq{Message: "Write the 130 parts", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	reqs, _, left := o.got()
	if left != 0 || len(reqs) != 131 || len(sess.Messages) != 2 || len(reply.Rounds) != 130 || reply.Content != "All 130 parts are written." || reply.Status != "" {
		t.Fatalf("%d left, %d requests, %d messages, %d steps, %q, %q", left, len(reqs), len(sess.Messages), len(reply.Rounds), reply.Content, reply.Status)
	}
	for i, r := range reqs {
		if !hasTools(r) || strings.Contains(mustJSON(r["messages"]), "[Chimera: this reply can make") || toldToEnd(r) {
			t.Fatalf("request %d: tools %v, %.200q", i+1, hasTools(r), lastOf(r))
		}
	}
	for i, r := range reply.Rounds {
		if c := r.Calls; r.PickUp != "" || len(c) != 1 || c[0].Error {
			t.Errorf("step %d: %s", i+1, shortened1500(mustJSON(r)))
		}
	}
	for i := 1; i <= 130; i++ {
		if b, _ := os.ReadFile(filepath.Join(folder, fmt.Sprintf("part-%03d.txt", i))); string(b) != fmt.Sprintf("Part %d of the job.", i) {
			t.Errorf("part %d: %q", i, b)
		}
	}
	if reply.Note != "Chimera had it go on 2 times where it would have stopped: after 60 steps and after 120 steps." {
		t.Errorf("the note: %q", reply.Note)
	}
}

// What takes a reply nowhere still ends after 60 steps: reading, though each look gives something else, and a file that's only switched
// back and forth. So does one whose window has no working room left.
func TestALongJobThatGetsNowhereEnds(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	var lines strings.Builder
	for i := range 200 {
		fmt.Fprintf(&lines, "Line %d of the log.\n", i+1)
	}
	var reads, switches []toolsReply
	for i := range 60 {
		reads = append(reads, callsTool("read_file", fmt.Sprintf(`{"path":"log.txt","start_line":%d,"max_lines":3}`, 2*i+1)))
	}
	for i := range 120 {
		switches = append(switches, callsTool("write_file", fmt.Sprintf(`{"path":"light.txt","content":"%s"}`, []string{"on", "off"}[i%2])))
	}
	full := writesParts(1, 60)
	full[59].lines[1] = endLineOf("stop", 118000, 20) // so much Ollama counts in its window of 131,072, and it's all small steps that stay
	ends := toolsSay("That's what I have.")
	for name, c := range map[string]struct {
		next  []toolsReply
		steps int
		note  string
	}{
		"only reads":         {reads, 60, "tiny:4b had gone back to its tools 60 times, so Chimera had it stop and answer with what it had. Look at what it did before you count on it."},
		"a full window":      {full, 60, "tiny:4b had gone back to its tools 60 times, so Chimera had it stop and answer with what it had. Look at what it did before you count on it."},
		"on, off, on, off …": {switches, 120, "Chimera had it go on once where it would have stopped: after 60 steps. tiny:4b had gone back to its tools 120 times, so Chimera had it stop and answer with what it had. Look at what it did before you count on it."},
	} {
		folder := chatFolderWith(t, map[string]string{"log.txt": lines.String()})
		o.next(append(c.next, ends, toolsSay("not asked for"))...)
		_, reply := sayAndKeep(t, a, chatReq{Message: "Look after the light and the log", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
		reqs, _, left := o.got()
		if left != 1 || len(reqs) != c.steps+1 || reply.Content != "That's what I have." || reply.Note != c.note {
			t.Errorf("%s: %d left, %d requests, %q, note %q", name, left, len(reqs), reply.Content, reply.Note)
			continue
		}
		if last := reqs[len(reqs)-1]; hasTools(last) || !toldToEnd(last) || !strings.Contains(lastOf(last), fmt.Sprintf("you've gone back to them %d times", c.steps)) {
			t.Errorf("%s: its last request: tools %v, %.200q", name, hasTools(last), lastOf(last))
		}
	}
}

// A job with several calls in a step has used those up before its 60 steps. It gets them anew as they run out, and isn't told to finish. One that
// gets nowhere is, and ends where it did.
func TestALongJobWithSeveralCallsInAStepGoesOn(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	three := func(n int, tool string, args func(i int) string) (out []toolsReply) {
		for i := range n {
			out = append(out, callsTool(tool, args(3*i), tool, args(3*i+1), tool, args(3*i+2)))
		}
		return out
	}
	const few = "[Chimera: this reply can make 10 more tool calls."
	folder := chatFolderWith(t, map[string]string{"log.txt": strings.Repeat("A line of the log.\n", 400)})
	ask := chatReq{Message: "Write the 240 parts", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true}
	o.next(append(three(80, "write_file", func(i int) string { return fmt.Sprintf(`{"path":"part-%03d.txt","content":"Part %d."}`, i, i) }), toolsSay("All 240 are written."))...)
	_, reply := sayAndKeep(t, a, ask)
	reqs, bodies, left := o.got()
	written, _ := filepath.Glob(filepath.Join(folder, "part-*.txt"))
	if left != 0 || len(reqs) != 81 || len(written) != 240 || reply.Content != "All 240 are written." || strings.Contains(bodies[80], few) || slices.ContainsFunc(reqs, func(r map[string]any) bool { return !hasTools(r) }) {
		t.Errorf("%d left, %d requests, %d parts, told that few are left: %v, %q", left, len(reqs), len(written), strings.Contains(bodies[80], few), reply.Content)
	}
	if reply.Note != "Chimera had it go on 2 times where it would have stopped: after 37 steps and after 74 steps." {
		t.Errorf("the note: %q", reply.Note)
	}
	full := three(43, "write_file", func(i int) string { return fmt.Sprintf(`{"path":"more-%03d.txt","content":"More %d."}`, i, i) })
	for i := range full {
		full[i].lines[3] = endLineOf("stop", 100_000, 20) // so much of its window of 131,072 is taken, in small steps that stay
	}
	for name, next := range map[string][]toolsReply{
		"only reads":               three(43, "read_file", func(i int) string { return fmt.Sprintf(`{"path":"log.txt","start_line":%d,"max_lines":2}`, i+1) }),
		"no room for as many more": full,
	} {
		o.next(append(next, toolsSay("That's what I have."), toolsSay("not asked for"))...)
		_, reply = sayAndKeep(t, a, ask)
		if reqs, bodies, left = o.got(); left != 1 || len(reqs) != 44 || !strings.Contains(bodies[43], few) || !toldToEnd(reqs[43]) || reply.Content != "That's what I have." || strings.Contains(reply.Note, "had it go on") {
			t.Errorf("%s: %d left, %d requests, told that few are left: %v, note %q", name, left, len(reqs), strings.Contains(bodies[len(bodies)-1], few), reply.Note)
		}
	}
}

// callsForJugs is a call for pictures of jugs, one for each letter, and jugsApp an app with a computer beside it that paints them at once.
func callsForJugs(names string) toolsReply {
	var all []string
	for _, n := range names {
		all = append(all, mustJSON(map[string]string{"name": string(n), "kind": "picture", "look": "a jug, number " + string(n)}))
	}
	return callsTool("make_assets", `{"style":"Oils","assets":[`+strings.Join(all, ",")+`]}`)
}

func jugsApp(t *testing.T, o *toolsOllama) *App {
	t.Helper()
	a, _ := reachApp(t, o, func(context.Context, string) ([]byte, error) { return aPicture(64, 64), nil })
	was := othersFirst
	t.Cleanup(func() { othersFirst = was })
	othersFirst = 20 * time.Millisecond
	return a
}

// A script's step ends where its 60 steps do: whoever leads its run says how long that is, and may have given it a time. It isn't given another
// allowance either. A call that was cut off it makes again, with the steps it has left. What the person writes on in its chat goes on.
func TestAScriptsStepDoesntGoOnByItself(t *testing.T) {
	o := newToolsOllama(t)
	a := jugsApp(t, o)
	run := aRun(t, a, "", RunPhase{ID: "parts", Name: "Parts"})
	ask := chatReq{Message: "Write the parts", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true, Detail: "low", Step: &runStepReq{Run: run, Phase: "parts"}}
	o.next(append(append(append(writesParts(1, 20), cutCall("", "", 9000)), writesParts(21, 40)...), toolsSay("60 are written."), toolsSay("not asked for"))...)
	sess, reply := sayAndKeep(t, a, ask)
	reqs, _, left := o.got()
	if left != 1 || len(reqs) != 62 || !toldToEnd(reqs[61]) || reply.Content != "60 are written." || reply.Note != wentOnLost+" tiny:4b had gone back to its tools 60 times, so Chimera had it stop and answer with what it had. Look at what it did before you count on it." {
		t.Errorf("%d left, %d requests, %q, note %q", left, len(reqs), reply.Content, reply.Note)
	}
	o.next(callsForJugs("abcdef"), callsForJugs("gh"), toolsSay("Six are there."), toolsSay("not asked for"))
	_, reply = sayAndKeep(t, a, ask)
	if _, _, left = o.got(); left != 1 || reply.Content != "Six are there." || strings.Contains(reply.Note, "go on") {
		t.Errorf("its pictures: %d left, %q, note %q", left, reply.Content, reply.Note)
	}
	o.next(append(writesParts(61, 70), toolsSay("All are written."))...)
	_, reply = sayAndKeep(t, a, chatReq{SessionID: sess.ID, Message: "Write the other 70", Model: "tiny:4b", Here: true})
	if _, _, left = o.got(); left != 0 || reply.Content != "All are written." || reply.Note != "Chimera had it go on once where it would have stopped: after 60 steps." {
		t.Errorf("the person in its chat: %d left, %q, note %q", left, reply.Content, reply.Note)
	}
}

// With Hydra on a page is tried out once its answer is there, and what breaks goes back to the model. For that it has 60 steps, however many it
// took to build, and it doesn't go on after them: the person waits for an answer that's ready.
func TestAMendDoesntGoOnByItself(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", os.Args[0]) // there is one, and it's never started
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	was := triesPage
	defer func() { triesPage = was }()
	broke := &triedFault{Kind: "broke", Key: "broke x", What: "script error: x", Short: "a script error when “Buy” was pressed", Steps: []triedStep{{Do: "press", Css: "#buy", Words: "Buy"}}}
	triesPage = func(_ context.Context, p triedPage, _ *triedRound) *triedRound {
		return &triedRound{page: p, Used: map[string]bool{"button x|buy": true}, Faults: []*triedFault{broke},
			Walks: []*triedWalk{{Steps: broke.Steps, Marks: make([]triedMarks, 1), Broke: true, Found: []string{broke.Key}, FoundAt: []int{1}}}}
	}
	shop := func(n int) toolsReply {
		return callsTool("write_file", toolArgsOf(map[string]any{"path": "index.html", "content": strings.Replace(triedShop, "</body>", fmt.Sprintf("<!-- %d --></body>", n), 1)}))
	}
	for mends, ended := range map[int]bool{20: false, 60: true} {
		next := append(append([]toolsReply{shop(0)}, writesParts(1, 54)...), toolsSay("The shop is open."))
		for i := range mends {
			next = append(next, shop(i+1))
		}
		o.next(append(next, toolsSay("I changed the button."), toolsSay("not asked for"))...)
		_, reply := sayAndKeep(t, a, chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true, ToolsOn: true, Folder: triedFolderChat(t)})
		reqs, _, left := o.got()
		if left != 1 || toldToEnd(reqs[len(reqs)-1]) != ended || reply.Content != "The shop is open." || strings.Contains(reply.Note, "had it go on") || strings.Contains(reply.Note, "had gone back to its tools 115 times") != ended {
			t.Errorf("%d steps to mend it: %d left, asked for its last word %v, %q, note %q", mends, left, toldToEnd(reqs[len(reqs)-1]), reply.Content, reply.Note)
		}
	}
}

// Somebody who takes a model's tools away while it works (Let it use this computer) doesn't want it to go on by itself: it ends after its 60 steps.
func TestAJobWhoseToolsAreSwitchedOffDoesntGoOn(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	next := writesParts(1, 60)
	ids := make(chan string, 1)
	next[20].then = func(map[string]any) {
		if _, err := a.sessions.Edit(<-ids, func(s *Session) { s.ToolsOn = false; s.Start.dropTools() }); err != nil { // as the page has it done (api_chat.go)
			t.Error(err)
		}
	}
	o.next(append(next, toolsSay("60 are written."), toolsSay("not asked for"))...)
	gen, err := a.gens.Start(chatReq{Message: "Write the parts", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true})
	if err != nil {
		t.Fatal(err)
	}
	ids <- gen.sessionID
	_, reply := whenKept(t, a, gen)
	if reqs, _, left := o.got(); left != 1 || !toldToEnd(reqs[60]) || reply.Content != "60 are written." || strings.Contains(reply.Note, "had it go on") {
		t.Errorf("%d left, %q, note %q", left, reply.Content, reply.Note)
	}
}

// Who may go on by itself at all: a reply of the person's own, in a chat that still has the tools the reply began with.
func TestWhoMayGoOnByItself(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	for name, c := range map[string]struct {
		led, only, tools bool
		in               []string
		may              bool
	}{
		"with its tools":                       {tools: true, may: true},
		"a script's step":                      {led: true, tools: true},
		"its tools switched off":               {},
		"with a program alone":                 {only: true, in: []string{"blender"}, may: true},
		"the program taken away":               {only: true},
		"its tools switched off, in a program": {in: []string{"blender"}},
	} {
		s := a.sessions.New()
		s.ToolsOn, s.WorkIn = c.tools, c.in
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
		gen := &generation{sessionID: s.ID, led: c.led, tools: &toolJob{run: engineRun{OnlyPrograms: c.only}}}
		if got := a.gens.mayGoOn(gen); got != c.may {
			t.Errorf("%s: %v", name, got)
		}
		if gen.sessionID = "gone"; a.gens.mayGoOn(gen) {
			t.Errorf("%s: in a chat that was deleted", name)
		}
	}
}

// What counts as getting somewhere, and where it ends: by how often it went on, by the clock, and when its window has no working room.
func TestWhenAReplyGoesOn(t *testing.T) {
	loop := func() *ollamaLoop { return newOllamaLoop(EngineSpec{Name: "tiny:4b", Ollama: &ollamaChatRun{}}, "") }
	wrote := func(sum, from string) ToolCall {
		return ToolCall{Name: "write_file", Args: json.RawMessage(`{"path":"a.txt"}`), File: "a.txt", Sum: sum, from: from}
	}
	for name, c := range map[string]struct {
		call ToolCall
		is   bool
	}{
		"a file":                         {wrote("1", ""), true},
		"a file as it was at first":      {wrote("0", ""), false},
		"files moved":                    {ToolCall{Name: "organize_files", Undo: "u1"}, true},
		"files that were in place":       {ToolCall{Name: "organize_files", Result: "Nothing to do: everything is already where you want it."}, false},
		"a picture made":                 {ToolCall{Name: "make_assets"}, true},
		"a picture that wasn't":          {ToolCall{Name: "make_assets", Error: true}, false},
		"a script":                       {ToolCall{Name: "run_script", File: "runs/script-1.py", Sum: "2", Result: "It printed 3. " + scriptMadeFiles + " 1 file."}, false},
		"a command that built something": {ToolCall{Name: "run_command", Result: "It ended with exit status 0 (it worked) in 1 s.\nFiles: added `a.js`."}, true},
		"a command that looked":          {ToolCall{Name: "run_command", Result: "It ended with exit status 0 (it worked) in 1 s.\n" + noFilesChanged}, false},
		"a command in a big folder":      {ToolCall{Name: "run_command", Result: "It ended with exit status 0 (it worked) in 1 s.\nThe folder holds too much to say which files changed."}, false},
		"another computer asked":         {ToolCall{Name: "ask_computer"}, false},
		"a search":                       {ToolCall{Name: "web_search"}, false},
		"an app opened":                  {ToolCall{Name: "computer", Args: json.RawMessage(`{"do":"open","what":"Notes"}`)}, false},
		"a file read":                    {ToolCall{Name: "read_file", Args: json.RawMessage(`{"path":"a.txt"}`)}, false},
	} {
		l := loop()
		l.did(wrote("9", "0")) // what there was before is known by then
		l.newer = 0
		if l.did(c.call); (l.newer > 0) != c.is {
			t.Errorf("%s: %v", name, l.newer > 0)
		}
		if got := l.goesOn("why"); got != c.is {
			t.Errorf("%s: it goes on: %v", name, got)
		}
	}

	// steps has it write something new in each of so many steps, and gives what it's told at the end of them.
	n := 0
	steps := func(l *ollamaLoop, many int, roomy bool) (told string) {
		for range many {
			n++
			l.did(wrote(fmt.Sprint("sum", n), ""))
			told = l.after(roomy)
			if told != "" {
				return told
			}
		}
		return ""
	}
	l, anew := loop(), 0
	l.anew = func() { anew++ }
	if told := steps(l, 299, true); told != "" || anew != goesMost || len(l.on) != goesMost || l.on[3] != "after 240 steps" {
		t.Errorf("299 steps: %q, its limits anew %d times, %v", told, anew, l.on)
	}
	if told := steps(l, 1, true); !strings.Contains(told, "you've gone back to them 300 times") || !l.over() || l.says != "It's going in circles" {
		t.Errorf("the 300th step: %q, %q", told, l.says)
	}
	if l = loop(); steps(l, 60, false) == "" {
		t.Error("it goes on with no working room left in its window")
	}
	wasFor, wasEnd := goesFor, goesEnd
	defer func() { goesFor, goesEnd = wasFor, wasEnd }()
	l = loop()
	l.began = time.Now().Add(-goesFor)
	if told := steps(l, 59, true); told != "" || steps(l, 1, true) == "" || len(l.on) != 0 {
		t.Errorf("after an hour and a half: %q, %v", told, l.on)
	}
	// One that went on ends after two hours, in the middle of its steps too. One that never did has no clock.
	l = loop()
	steps(l, 60, true)
	l.began = time.Now().Add(-goesEnd)
	if told := steps(l, 1, true); !strings.HasPrefix(told, lastWordMark+": you've worked at it for two hours. ") || l.says != "It has worked at it for two hours" || !l.over() || !strings.HasPrefix(strings.Join(l.notes(enginePart{}, 0, 0), " "), "Chimera had it go on once where it would have stopped: after 60 steps. tiny:4b had worked at it for two hours, so Chimera had it stop") {
		t.Errorf("after two hours: %q, %q", told, l.notes(enginePart{}, 0, 0))
	}
	l = loop()
	l.began = time.Now().Add(-goesEnd)
	if told := steps(l, 59, true); told != "" {
		t.Errorf("a reply that never went on is ended by the clock: %q", told)
	}
	var none *ollamaLoop // an engine's reply
	if none.goesOn(onSteps) || none.after(true) != "" || none.notes(enginePart{}, 0, 0) != nil {
		t.Error("an engine's reply goes on")
	}
}

// What a reply has anew as it goes on, and what holds for all of it.
func TestWhatAReplyHasAnew(t *testing.T) {
	ts := &toolSet{calls: 9, writes: 9, webSearches: 9, webReads: 9, picSearches: 9, downloads: 9, coats: 9, messages: 9, reminded: 9, openings: 9, refused: []Grant{{}}}
	ts.calls = toolCallsMax - 1
	if res, _, _ := ts.run(t.Context(), "open_browser", json.RawMessage(`{}`)); ts.calls != toolCallsMax || strings.Contains(res, "can make") {
		t.Fatalf("%d calls: %s", ts.calls, res)
	}
	ts.calls = toolCallsMax - toolCallsNear - 1
	few := func() bool {
		res, _, _ := ts.run(t.Context(), "open_browser", json.RawMessage(`{}`))
		return strings.Contains(res, "[Chimera: this reply can make 10 more tool calls.")
	}
	if !few() {
		t.Error("it isn't told that few calls are left")
	}
	ts.limitsAnew()
	if ts.calls != 0 || ts.writes != 0 || ts.webSearches != 0 || ts.webReads != 0 || ts.picSearches != 0 {
		t.Errorf("anew: %d calls, %d writes, %d searches, %d pages, %d for pictures", ts.calls, ts.writes, ts.webSearches, ts.webReads, ts.picSearches)
	}
	if ts.downloads != 9 || ts.coats != 9 || ts.messages != 9 || ts.reminded != 9 || ts.openings != 9 || len(ts.refused) != 1 {
		t.Errorf("not anew: %d downloads, %d materials, %d messages, %d reminders, %d things opened, %d times no", ts.downloads, ts.coats, ts.messages, ts.reminded, ts.openings, len(ts.refused))
	}
	if ts.calls = toolCallsMax - toolCallsNear - 1; !few() {
		t.Error("it isn't told a second time")
	}
	var none *toolSet
	none.limitsAnew()
}

// cutCall is a reply that was cut off in the middle of a call: Ollama says how many tokens it wrote, and nobody has seen the call.
func cutCall(thought, words string, wrote int) toolsReply {
	r := toolsReply{lines: []map[string]any{endLineOf("length", 100, wrote)}}
	if thought+words != "" {
		r.lines = append([]map[string]any{{"message": map[string]any{"role": "assistant", "content": words, "thinking": thought}, "done": false}}, r.lines...)
	}
	return r
}

const wentOnLost = "Chimera had it go on once where it would have stopped: after a step that was too long for its window."

// A call that was longer than the room it had left is made again in the same reply, in parts: the model is told that it's lost and how to
// write a long file, with what it had thought on the way there, and doesn't think it through again.
func TestACallThatWasCutOffIsMadeInParts(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	folder := chatFolderWith(t, nil)
	o.next(cutCall("Plan: a page with a fox on it.", "Now I write the page.", 100_000),
		callsTool("write_file", `{"path":"fox.html","content":"<!doctype html>\n<h1>A fox</h1>\n"}`), callsTool("write_file", `{"path":"fox.html","content":"<p>It's red.</p>\n","mode":"append"}`), toolsSay("It's in fox.html."))
	sess, reply := sayAndKeep(t, a, chatReq{Message: "Write a page about a fox", Model: "eyes:12b", Here: true, Folder: folder, ToolsOn: true})
	reqs, _, left := o.got()
	if left != 0 || len(reqs) != 4 || reply.Content != "It's in fox.html." || reply.Status != "" || reply.Cut || reply.Note != wentOnLost {
		t.Fatalf("%d left, %d requests, %q, %q, cut %v, note %q", left, len(reqs), reply.Content, reply.Status, reply.Cut, reply.Note)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "fox.html")); string(b) != "<!doctype html>\n<h1>A fox</h1>\n<p>It's red.</p>\n" {
		t.Errorf("the page: %q", b)
	}
	told := lastOf(reqs[1])
	if !strings.HasPrefix(told, lostMark+": it was longer than the room") || !strings.Contains(told, "write_file with its first part, about ") || !strings.Contains(told, `write_file with mode "append" for each part after that, until all of it is there.`) ||
		!strings.HasSuffix(told, "]\n\nWhat you had thought:\n```\nPlan: a page with a fox on it.\n```") || !hasTools(reqs[1]) || toldToThink(reqs) != "<nil> false <nil> <nil>" {
		t.Errorf("what it's told, thinking %s: %s", toldToThink(reqs), told)
	}
	was, is, after := int(optNum(reqs[0], "num_predict")), int(optNum(reqs[1], "num_predict")), int(optNum(reqs[2], "num_predict"))
	if is != lostRoom || !strings.Contains(told, "about 650 lines at most") { // a part, and not its whole window once more
		t.Errorf("room for %d tokens to make the call again, and told %.400s", is, told)
	}
	if after < was-estimateTokens(told)-500 { // what was lost takes none of it
		t.Errorf("room for %d tokens, and for %d once the call was made", was, after)
	}
	if r := reply.Rounds[0]; len(reply.Rounds) != 3 || r.Text != "Now I write the page." || r.Thinking != "Plan: a page with a fox on it." || r.PickUp != told {
		t.Errorf("its steps: %s", shortened1500(mustJSON(reply.Rounds)))
	}
	// The next message is sent the line, without the thought that went with it.
	o.next(toolsSay("Yes."))
	sayAndKeep(t, a, chatReq{SessionID: sess.ID, Message: "Is it red?", Model: "eyes:12b", Here: true})
	if _, bodies, _ := o.got(); strings.Count(bodies[0], lostMark) != 1 || strings.Contains(bodies[0], "Plan: a page with a fox") || strings.Contains(bodies[0], "What you had thought") {
		t.Errorf("the next message: %s", shortened1500(bodies[0]))
	}
}

// Cut off twice in a row, room is made for it before it tries once more. The first time all it had looked up stays in view. A third time it's
// over, and the reply says so, with words before the call and without.
func TestACallThatIsCutOffAgainAndAgain(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	var facts strings.Builder
	for i := range 120 {
		fmt.Fprintf(&facts, "Fact %d of the foxes of the north.\n", i+1)
	}
	folder := chatFolderWith(t, map[string]string{"facts.txt": facts.String()})
	ask := chatReq{Message: "Write a page with these facts", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true}
	read, list, cut, page := callsTool("read_file", `{"path":"facts.txt"}`), callsTool("list_files", `{}`), cutCall("", "Now I write the page.", 9000), callsTool("write_file", `{"path":"foxes.html","content":"<h1>Foxes</h1>"}`)
	const out = "taken out of the chat to make room: read_file (facts.txt)"
	o.next(read, list, cut, cut, page, toolsSay("It's there."))
	_, reply := sayAndKeep(t, a, ask)
	reqs, bodies, left := o.got()
	if left != 0 || len(reqs) != 6 || reply.Content != "It's there." || reply.Cut || !strings.Contains(reply.Note, "Chimera had it go on 2 times where it would have stopped: after a step that was too long for its window.") {
		t.Fatalf("%d left, %d requests, %q, note %q", left, len(reqs), reply.Content, reply.Note)
	}
	if !strings.Contains(bodies[3], "Fact 120 of the foxes") || strings.Contains(bodies[3], out) || strings.Contains(bodies[4], "Fact 120 of the foxes") || !strings.Contains(bodies[4], out) {
		t.Error("room was made for it before its first try, or not before the second")
	}
	lost := "tiny:4b ran out of room while it was writing a call to one of its tools, so that call was lost. Ask it to go on, in smaller steps."
	for _, words := range []string{"", "Now I write the page."} {
		cut := cutCall("", words, 9000)
		o.next(cut, cut, cut, toolsSay("not asked for"))
		_, reply = sayAndKeep(t, a, ask)
		if _, _, left = o.got(); left != 1 || !reply.Cut || reply.Content != words || !strings.HasSuffix(reply.Note, "after a step that was too long for its window. "+lost) {
			t.Errorf("three in a row: %d left, cut %v, %q, note %q", left, reply.Cut, reply.Content, reply.Note)
		}
	}
	// With a file written in between it's no row any more.
	other := callsTool("write_file", `{"path":"foxes-2.html","content":"<h1>More foxes</h1>"}`)
	ask.Folder = chatFolderWith(t, nil)
	o.next(cut, cut, page, cut, cut, other, toolsSay("Both are there."))
	_, reply = sayAndKeep(t, a, ask)
	if _, _, left = o.got(); left != 0 || reply.Content != "Both are there." || reply.Cut {
		t.Errorf("two files: %d left, %q, note %q", left, reply.Content, reply.Note)
	}
}

// asOllamaSends is a text as Ollama 0.40.21 streams it, and how many tokens it has: every digit, blank and sign is one. But a blank is kept
// back until the next word is there, since a call may follow, and so is a < or a [ that may begin one.
func asOllamaSends(text string) (pieces []string, tokens int) {
	held := ""
	for _, tk := range regexp.MustCompile(`[\d\s<\[]|[^\d\s<\[]+`).FindAllString(text, -1) {
		tokens++
		if held += tk; strings.TrimSpace(tk) != "" && tk != "<" && tk != "[" {
			pieces, held = append(pieces, held), ""
		}
	}
	if held != "" {
		pieces = append(pieces, held)
	}
	return pieces, tokens
}

// An answer in words that fills the window is no lost call, and ends as it did: one of ordinary words, also when several tokens come in one
// piece, one full of figures, each digit of which is a token, and the blanks between them come with the next, one of letters that are several
// tokens each, one that goes on in blank lines, and thinking.
func TestAnAnswerThatFillsItsWindowIsNoLostCall(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	pieces := func(n int, word func(i int) string, thinks bool) toolsReply {
		r := toolsReply{}
		for i := range n {
			m := map[string]any{"role": "assistant", "content": word(i)}
			if thinks {
				m = map[string]any{"role": "assistant", "content": "", "thinking": word(i)}
			}
			r.lines = append(r.lines, map[string]any{"message": m, "done": false})
		}
		r.lines = append(r.lines, endLineOf("length", 100, n))
		return r
	}
	digit := func(i int) string { return fmt.Sprint(i * i % 1009 % 10) }
	word := func(i int) string { return fmt.Sprintf("w%d ", i) }
	big := pieces(900, func(i int) string { return fmt.Sprintf("w%d x%d y%d ", i, i, i) }, false)
	big.lines[900] = endLineOf("length", 100, 2700)
	faces := pieces(800, func(i int) string { return string(rune(0x1F600 + i*i%61)) }, false)
	faces.lines[800] = endLineOf("length", 100, 3200)
	rows := func(row func(i int) string) toolsReply {
		var all strings.Builder
		for i := range 400 {
			all.WriteString(row(i))
		}
		sent, n := asOllamaSends(all.String())
		r := pieces(len(sent), func(i int) string { return sent[i] }, false)
		r.lines[len(sent)] = endLineOf("length", 100, n)
		return r
	}
	const full = "It stopped where its window filled up. Ask it to go on."
	for name, c := range map[string]struct {
		next toolsReply
		note string
	}{
		"words":   {pieces(3000, word, false), full},
		"pieces":  {big, full},
		"letters": {faces, full},
		"figures": {pieces(3000, digit, false), full},
		"a table": {rows(func(i int) string { return fmt.Sprintf("| %d | %d | %.1f |\n", 1600+i, i*i%997, float64(i*7919%300)/7) }), full},
		"a drawing": {rows(func(i int) string {
			return fmt.Sprintf("<circle cx=\"%d\" cy=\"%d\" r=\"%d\"/>\n", i*i%797, i*7919%601, i%19)
		}), full},
		"rows of data": {rows(func(i int) string {
			return fmt.Sprintf("[%d, %.2f, %.2f],\n", i, float64(i*i%997)/9, float64(i*7919%601)/7)
		}), full},
		"blank lines": {rows(func(i int) string { return map[bool]string{true: "Here it is.\n\n", false: "\n"}[i == 0] }), full},
		"thinking":    {pieces(900, digit, true), "It was still thinking when its window filled up, so it never answered. Turn Thinking off for this model and send it again."},
	} {
		o.next(c.next, toolsSay("not asked for"))
		_, reply := sayAndKeep(t, a, chatReq{Message: "Write it all out", Model: "eyes:12b", Here: true, ToolsOn: true, Thinking: "high"})
		if _, _, left := o.got(); left != 1 || !reply.Cut || reply.Note != c.note || len(reply.Rounds) != 0 {
			t.Errorf("%s: %d left, cut %v, %d steps, note %q", name, left, reply.Cut, len(reply.Rounds), reply.Note)
		}
	}
	// A call that was cut off is known behind a long thought too, one full of code, with its blanks and brackets.
	plan := strings.Repeat("    if (rows[i] < most) {\n        sum += rows[i];\n    }\n", 130)
	for lost, is := range map[int]bool{6000: true, 200: false} {
		if p := (enginePart{finish: "length", thinking: plan, pieces: len(plan) / 4, completion: len(plan)/3 + lost}); p.lostCall() != is {
			t.Errorf("%d tokens of a call after a thought of %d characters: known %v", lost, len(plan), !is)
		}
	}
}

// Where the longest reply set in Settings ends it, it doesn't go on, and the note says that. Nor does it with no room left at all.
func TestALostCallWithNothingLeftToWriteItIn(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	var long strings.Builder
	for i := 0; long.Len() < 345_000; i++ {
		fmt.Fprintf(&long, "Line %d of a long letter, %d.\n", i, i*7919%10007)
	}
	folder := chatFolderWith(t, map[string]string{"letter.txt": long.String()})
	full := cutCall("", "", 900)
	full.lines[0] = endLineOf("length", 129_500, 900)
	o.next(full, toolsSay("not asked for"))
	_, reply := sayAndKeep(t, a, chatReq{Message: long.String(), Model: "tiny:4b", Here: true, ToolsOn: true})
	const lost = "tiny:4b ran out of room while it was writing a call to one of its tools, so that call was lost. Ask it to go on, in smaller steps."
	if _, _, left := o.got(); left != 1 || !reply.Cut || reply.Note != lost || len(reply.Rounds) != 0 {
		t.Errorf("no room: %d left, cut %v, %d steps, note %q", left, reply.Cut, len(reply.Rounds), reply.Note)
	}
	// Nor once its time to go on is up. What it had thought on the way to its call didn't fill its window, so it isn't asked to sum that up.
	was := goesFor
	goesFor = 0
	o.next(cutCall(strings.Repeat("A wall on the left, and a door in it. ", 120), "", 9000), toolsSay("not asked for"))
	_, reply = sayAndKeep(t, a, chatReq{Message: "Write a long file", Model: "tiny:4b", Here: true, ToolsOn: true})
	goesFor = was
	if _, _, left := o.got(); left != 1 || !reply.Cut || reply.Note != lost || len(reply.Rounds) != 0 {
		t.Errorf("no time: %d left, cut %v, %d steps, note %q", left, reply.Cut, len(reply.Rounds), reply.Note)
	}
	a.updateConfig(func(c *Config) { c.ReplyMax = 4096 })
	ends := func(r ...toolsReply) {
		t.Helper()
		o.next(append(r, toolsSay("not asked for"))...)
		_, reply := sayAndKeep(t, a, chatReq{Message: "Write a long file", Model: "tiny:4b", Here: true, ToolsOn: true, Folder: folder})
		if _, _, left := o.got(); left != 1 || !reply.Cut || len(reply.Rounds) != len(r)-1 || reply.Note != "It stopped at the longest reply set in Settings (4K tokens, thinking included). Ask it to go on, or allow a longer reply in Settings." {
			t.Errorf("at the longest reply: %d left, cut %v, %d steps, note %q", left, reply.Cut, len(reply.Rounds), reply.Note)
		}
	}
	ends(cutCall("", "", 4096))
	ends(cutCall("", "Now I write it.", 4096))
	ends(cutCall("Plan: a long one.", "", 4096))
	late := cutCall("", "", 4056) // with its window nearly full: no room is made for what won't come
	late.lines[0] = endLineOf("length", 118_000, 4056)
	ends(callsTool("read_file", `{"path":"letter.txt"}`), callsTool("list_files", `{}`), late)
}

// What all the steps of one reply may write together can run out in the middle of a call, with room left in its window. Then it's asked to finish,
// and told that nothing came of that call. It had ended there without an answer, and a note that blamed its window.
func TestACallThatIsMoreThanAReplyMayWrite(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	ask := chatReq{Message: "Write all the parts", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true}
	o.next(toolsSay("Which ones?"))
	sayAndKeep(t, a, ask)
	reqs, _, _ := o.got()
	var next []toolsReply
	for left := replyRooms*int(optNum(reqs[0], "num_predict")) - 3000; left > 0; left -= 40_000 {
		step := writesParts(len(next)+1, 1)[0]
		step.lines[1] = endLineOf("stop", 100, min(left, 40_000))
		next = append(next, step)
	}
	o.next(append(next, cutCall("", "Now the last part.", 3000), toolsSay("All but the last part are there."), toolsSay("not asked for"))...)
	_, reply := sayAndKeep(t, a, ask)
	reqs, _, left := o.got()
	last := reqs[len(reqs)-1]
	if line := lastOf(last); left != 1 || reply.Cut || reply.Content != "All but the last part are there." || !strings.HasPrefix(line, lastWordMark+": it has written as much as one reply can (") || !strings.Contains(line, " tokens), and your last call was cut off, so nothing of that one was done. Answer the person now") || optNum(last, "num_predict") != lastWordRoom || hasTools(last) {
		t.Errorf("%d left, cut %v, %q, told %q, with %v tokens", left, reply.Cut, reply.Content, line, optNum(last, "num_predict"))
	}
	if !strings.Contains(reply.Note, fmt.Sprintf("tiny:4b had written as much as one reply can (%s tokens in %d steps), so Chimera asked it to finish", fmtNum(reply.Tokens-20), len(next)+1)) || strings.Contains(reply.Note, "ran out of room") {
		t.Errorf("the note: %q", reply.Note)
	}
}

// Stop ends it as it writes the call again, and the next message doesn't ask for that call.
func TestStopAsACallIsMadeAgain(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	waits := toolsSay("It's there.")
	waits.lines = append([]map[string]any{{"message": map[string]any{"role": "assistant", "content": ""}, "done": false}}, waits.lines...)
	waits.wait = 20 * time.Second
	o.next(cutCall("Plan: a fox.", "Now I write it.", 9000), waits)
	gen, err := a.gens.Start(chatReq{Message: "Write a page about a fox", Model: "eyes:12b", Here: true, ToolsOn: true, Folder: chatFolderWith(t, nil)})
	if err != nil {
		t.Fatal(err)
	}
	past, ch := gen.Subscribe()
	says := func(ev genEvent) bool { return ev.Type == "status" && ev.Reason == lostSays }
	said, end := slices.ContainsFunc(past, says), time.After(20*time.Second)
	for !said {
		select {
		case ev := <-ch:
			said = says(ev)
		case <-end:
			t.Fatal("the status line never said that it goes on")
		}
	}
	gen.Unsubscribe(ch)
	at := time.Now()
	a.gens.Cancel(gen.id)
	sess, m := whenKept(t, a, gen)
	if time.Since(at) > 5*time.Second || m.Status != "cancelled" || m.Content != "" || len(m.Rounds) != 1 || !strings.HasPrefix(m.Rounds[0].PickUp, lostMark) {
		t.Fatalf("%s after Stop: %s, %q, %s", time.Since(at), m.Status, m.Content, shortened1500(mustJSON(m.Rounds)))
	}
	o.next(toolsSay("Yes."))
	sayAndKeep(t, a, chatReq{SessionID: sess.ID, Message: "Is a fox red?", Model: "eyes:12b", Here: true})
	if _, bodies, _ := o.got(); strings.Contains(bodies[0], lostMark) || strings.Contains(bodies[0], "Plan: a fox") {
		t.Errorf("the next message: %s", shortened1500(bodies[0]))
	}
}

// How many lines a part may have goes by the room there is, and a chat that writes no files is told nothing of any.
func TestTheLineOnALostCall(t *testing.T) {
	for room, lines := range map[int]string{20000: "about 400 lines at most", 9000: "about 150 lines at most", 1200: "about 50 lines at most"} {
		if got := lostLine("", deskShortNames, room); !strings.Contains(got, lines) || !strings.HasSuffix(got, "with edit_file.]") {
			t.Errorf("%d tokens of room: %s", room, got)
		}
	}
	thought := strings.Repeat("The wall goes on to the left, and then to the right. ", 900)
	got := lostLine(thought, deskShortNames, 20000)
	if n := estimateTokens(got); n > 20000/2+300 || !strings.Contains(got, "of this thinking left out here") || !strings.Contains(got, "about 200 lines at most") {
		t.Errorf("a long thought: %d tokens, %.700s", n, got)
	}
	if got = lostLine("Plan: a table.", blenderChatTools, 20000); got != lostMark+": it was longer than the room you had left in your window. Nothing of it was done. Make it again in smaller parts, one call after another.]\n\nWhat you had thought:\n```\nPlan: a table.\n```" {
		t.Errorf("in an open program: %s", got)
	}
	if enoughAlone(got) != strings.TrimSuffix(got, "\n\nWhat you had thought:\n```\nPlan: a table.\n```") {
		t.Errorf("without the thought: %s", enoughAlone(got))
	}
}

// A reply that ended because make_assets had nothing left for it goes on with as much again, its own answer before it, and the person gets
// the one it gives in the end. That happens once in a reply, and only where that was why it ended.
func TestWhatAMessageMayHaveMadeIsRenewedOnce(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := reachApp(t, o, func(_ context.Context, look string) ([]byte, error) {
		if strings.Contains(look, "broken") {
			return nil, errors.New("the tool ran out of memory")
		}
		return aPicture(64, 64), nil
	})
	first := othersFirst
	defer func() { othersFirst = first }()
	othersFirst = 20 * time.Millisecond
	makes := func(names string) toolsReply {
		var all []string
		for _, n := range names {
			look := "a jug, number "
			if n == 'x' {
				look = "a broken jug, number "
			}
			all = append(all, mustJSON(map[string]string{"name": string(n), "kind": "picture", "look": look + string(n)}))
		}
		return callsTool("make_assets", `{"style":"Oils","assets":[`+strings.Join(all, ",")+`]}`)
	}
	send := func(next ...toolsReply) ([]map[string]any, SessionMessage, string) {
		t.Helper()
		folder := chatFolderWith(t, nil)
		o.next(append(next, toolsSay("not asked for"))...)
		_, reply := sayAndKeep(t, a, chatReq{Message: "Make me pictures of jugs.", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true, Detail: "low"}) // six pictures a message
		reqs, _, left := o.got()
		if left != 1 || reply.Status != "" || reply.Cut {
			t.Fatalf("%d left: %s", left, shortened1500(mustJSON(reply)))
		}
		return reqs, reply, folder
	}
	there := func(folder, names string) bool {
		got, _ := os.ReadDir(filepath.Join(folder, "assets"))
		return len(got) == len(names) && !slices.ContainsFunc(strings.Split(names, ""), func(n string) bool { return !fileExists(filepath.Join(folder, "assets", n+".jpg")) })
	}
	const went = "Chimera had it go on once where it would have stopped: after it had used up the pictures or 3D models one message can have."

	reqs, reply, folder := send(makes("abcdef"), makes("gh"), toolsSay("Six are there. Say go on for the other two."), makes("gh"), toolsSay("All eight are there."))
	if len(reqs) != 5 || reply.Content != "All eight are there." || !there(folder, "abcdefgh") || !strings.Contains(reply.Note, went) {
		t.Errorf("%d requests, %q, note %q, %v", len(reqs), reply.Content, reply.Note, there(folder, "abcdefgh"))
	}
	if r := reply.Rounds; len(r) != 4 || !r[1].Calls[0].Error || r[2].Text != "Six are there. Say go on for the other two." || r[2].PickUp != againLine || !strings.Contains(againLine, "give your answer again, whole"+twinOnlyNew) || r[3].Calls[0].Error {
		t.Errorf("its steps: %s", shortened1500(mustJSON(r)))
	}
	if m := msgsOf(reqs[3]); m[len(m)-1]["content"] != againLine || m[len(m)-2]["role"] != "assistant" || m[len(m)-2]["content"] != "Six are there. Say go on for the other two." {
		t.Errorf("how it was told: %s", shortened1500(mustJSON(m[len(m)-2:])))
	}
	// Once: with the second six used up as well, it ends where it ends. And six it is: one that came to nothing before gives no place back.
	_, reply, folder = send(makes("abcdex"), makes("g"), makes("hi"), toolsSay("Six."), makes("hijklmn"), makes("op"), toolsSay("Twelve."))
	if reply.Content != "Twelve." || !there(folder, "abcdeghijklm") || !strings.Contains(reply.Note, went) {
		t.Errorf("a second time: %q, note %q, %v", reply.Content, reply.Note, there(folder, "abcdeghijklm"))
	}
	// It did something else after it was turned down, or what it wanted can't be made at all: then that isn't why it ended.
	for name, next := range map[string][]toolsReply{
		"went on without":           {makes("abcdef"), makes("gh"), callsTool("list_files", `{}`), toolsSay("Six are there.")},
		"none of the kind allowed":  {makes("abcdef"), callsTool("make_assets", `{"assets":[{"name":"meadow","kind":"ground","look":"A flowering meadow"}]}`), toolsSay("Six are there.")},
		"nobody can make that":      {makes("abcdef"), makes("gh"), callsTool("make_assets", `{"assets":[{"name":"cart","kind":"object","look":"a wooden cart"}]}`), toolsSay("Six are there.")},
		"left some out of the call": {makes("abcdefgh"), toolsSay("Six are there.")},
	} {
		if _, reply, _ = send(next...); reply.Content != "Six are there." || strings.Contains(reply.Note, "go on") {
			t.Errorf("%s: %q, note %q", name, reply.Content, reply.Note)
		}
	}
	// The longest reply set in Settings holds for all of it.
	a.updateConfig(func(c *Config) { c.ReplyMax = 1100 })
	said := toolsSay("Six are there.")
	said.lines[1] = endLineOf("stop", 100, 60)
	if _, reply, _ = send(makes("abcdef"), makes("gh"), said); reply.Content != "Six are there." || strings.Contains(reply.Note, "go on") {
		t.Errorf("at the longest reply: %q, note %q", reply.Content, reply.Note)
	}
}

// Stopped right after it was told that it may have more made, a reply leaves its answer behind for the messages that follow, and not the line.
func TestStopAsMoreIsMade(t *testing.T) {
	read := ToolRound{Calls: []ToolCall{{ID: "c1", Name: "read_file", Args: json.RawMessage(`{}`), Result: "x"}}}
	more := ToolRound{Thinking: "Hm.", Text: "Six are there.", PickUp: againLine}
	lost := ToolRound{Text: "Now I write it.", PickUp: lostLine("Plan: a fox.", deskShortNames, 9000)}
	enough := ToolRound{Thinking: "Plan: a fox.", PickUp: enoughLine("Plan: a fox.", true, false, 100)}
	left := ToolRound{PickUp: factsLeftMark + ". By then `facts.js` had parks: 5 rows.]"}
	for name, c := range map[string]struct {
		m    SessionMessage
		want []ToolRound
	}{
		"with an answer after it":  {SessionMessage{Content: "Eight.", Rounds: []ToolRound{read, more}}, []ToolRound{read, more}},
		"stopped right there":      {SessionMessage{Rounds: []ToolRound{read, more}}, []ToolRound{read, {Thinking: "Hm.", Text: "Six are there."}}},
		"stopped as it thought":    {SessionMessage{Rounds: []ToolRound{read, more, enough, lost}}, []ToolRound{read, {Thinking: "Hm.", Text: "Six are there."}}},
		"stopped after a call":     {SessionMessage{Rounds: []ToolRound{more, read}}, []ToolRound{more, read}},
		"stopped at its last word": {SessionMessage{Rounds: []ToolRound{read, {PickUp: lastWordLine(9000, false)}}}, []ToolRound{read}},
		"with its last word":       {SessionMessage{Content: "Half of it.", Rounds: []ToolRound{read, {PickUp: lastWordLine(9000, false)}}}, []ToolRound{read, {PickUp: lastWordLine(9000, false)}}},
		// What it says last of its facts asks for nothing, and stays (factsOver).
		"its facts to come":           {SessionMessage{Rounds: []ToolRound{read, enough, lost, left}}, []ToolRound{read, left}},
		"and with an answer":          {SessionMessage{Rounds: []ToolRound{read, more, lost, left}}, []ToolRound{read, {Thinking: "Hm.", Text: "Six are there."}, left}},
		"and none of them to be left": {SessionMessage{Rounds: []ToolRound{lost, left}}, []ToolRound{left}},
		"and with one after it":       {SessionMessage{Content: "Eight.", Rounds: []ToolRound{lost, left}}, []ToolRound{lost, left}},
	} {
		was := mustJSON(c.m.Rounds)
		if got := sentRounds(c.m); mustJSON(got) != mustJSON(c.want) || mustJSON(c.m.Rounds) != was {
			t.Errorf("%s: %s, and the chat has %s", name, shortened1500(mustJSON(got)), shortened1500(mustJSON(c.m.Rounds)))
		}
	}
	if more.PickUp != againLine {
		t.Error("the chat lost the line")
	}
	sent := ollamaMessages(engineMessages(withoutOldThinking(engineHistoryOf([]SessionMessage{{Role: "user", Content: "Make jugs"}, {Role: "assistant", Status: "cancelled", Rounds: []ToolRound{more}, Model: "tiny:4b", Local: true}, {Role: "user", Content: "Use those"}}, []string{"tiny:4b"}, time.Time{})), true, nil))
	if got := mustJSON(sent); got != `[{"content":"Make jugs","role":"user"},{"content":"Six are there.","role":"assistant"},{"content":"Use those","role":"user"}]` {
		t.Errorf("the next message: %s", got)
	}
}

// brokeIn is a reply whose model broke down in the middle of its words.
func brokeIn(words string) toolsReply {
	return toolsReply{lines: []map[string]any{toolsSay(words).lines[0], {"error": "model runner has unexpectedly stopped"}}}
}

// Before it went on with a new allowance a reply had given a whole answer. The person has that one where no other whole one came: they
// stopped it, it broke off, it ran out of room, or it came back empty. So has whoever is sent the chat next, and isn't asked for more.
func TestTheAnswerFromBeforeItWentOnStands(t *testing.T) {
	o := newToolsOllama(t)
	a := jugsApp(t, o)
	const answer = "Six of the eight are painted, and index.html shows them. Say go on for the other two."
	held := toolsSay("All eight a")
	held.lines, held.wait = append(held.lines[:1:1], toolsSay("re there.").lines...), 20*time.Second
	half := toolsSay("All eight a")
	half.lines[1] = endLineOf("length", 100, 20)
	lost := cutCall("", "", 9000)
	for name, c := range map[string]struct {
		next   []toolsReply
		status string
		cut    bool
	}{
		"stopped":            {[]toolsReply{held}, "cancelled", false},
		"it broke off":       {[]toolsReply{brokeIn("All eight a")}, "", false},
		"its window is full": {[]toolsReply{half}, "", true},
		"its call is lost":   {[]toolsReply{lost, lost, lost}, "", true},
		"nothing came":       {[]toolsReply{toolsSay(""), toolsSay("")}, "", false},
	} {
		o.next(append([]toolsReply{callsForJugs("abcdef"), callsForJugs("gh"), toolsSay(answer)}, c.next...)...)
		gen, err := a.gens.Start(chatReq{Message: "Make me pictures of eight jugs.", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true, Detail: "low"})
		if err != nil {
			t.Fatal(err)
		}
		if c.status == "cancelled" {
			waitFor(t, "its second answer", func() bool { words, _, _ := gen.Snapshot(); return words == "All eight a" })
			_ = a.gens.Cancel(gen.id)
		}
		sess, m := whenKept(t, a, gen)
		if _, _, left := o.got(); left != 0 || m.Content != answer || m.Status != c.status || m.Cut != c.cut || !strings.Contains(m.Note, "Chimera had it go on ") || strings.Contains(m.Note, "without an answer") {
			t.Errorf("%s: %d left, status %q, cut %v, %q, note %q", name, left, m.Status, m.Cut, m.Content, m.Note)
		}
		for _, model := range []string{"tiny:4b", "plain:30b"} { // the second has no tools, and is sent words alone
			o.next(toolsSay("Thanks."))
			sayAndKeep(t, a, chatReq{SessionID: sess.ID, Message: "Six will do.", Model: model, Here: true})
			reqs, _, _ := o.got()
			was, said := msgsOf(reqs[0]), ""
			for _, x := range was {
				if x["role"] == "assistant" && x["tool_calls"] == nil && x["content"] != "Thanks." {
					said, _ = x["content"].(string)
				}
			}
			if said != answer || was[len(was)-2]["role"] != "assistant" {
				t.Errorf("%s: %s is sent %q, and then %s", name, model, said, mustJSON(was[len(was)-2:]))
			}
		}
	}
}

// A reply that breaks off once it has gone on ends as done (TestAnErrorAfterItWentOn). Where it was writing its answer anew by then, since
// Remus had found something in it, its facts had come or its page broke, the person has the whole one from before all the same.
func TestAnAnswerStandsWhereItBrokeOffInTheNextOne(t *testing.T) {
	const answer = "It's all in there now."
	stands := func(what string, m SessionMessage, left int) {
		t.Helper()
		if left != 0 || m.Content != answer || m.Status != "" || !strings.HasPrefix(m.Note, "It broke off: model runner has unexpectedly stopped. ") && !strings.Contains(m.Note, " It broke off: model runner has unexpectedly stopped. ") {
			t.Errorf("%s: %d left, status %q, %q, note %q", what, left, m.Status, m.Content, m.Note)
		}
	}
	lost, code := cutCall("", "", 9000), twinAverage[strings.Index(twinAverage, "// the"):strings.Index(twinAverage, "\n```\n")]+strings.Repeat("\n// more of it, so that it's one to test", 20)+"\n"
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	o.next(lost, writesFile("average.js", code), toolsSay(answer), toolsSay(twinFinding), brokeIn("An empty list gi"))
	_, m := sayAndKeep(t, a, chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true, Twins: true})
	_, _, left := o.got()
	stands("Remus", m, left)

	b := newFactsChat(t)
	_, m = b.says(b.asks(parksPage), toolsSay(fromOneHand), toolsSay(parksAsked), lost, writesFile("index.html", parksOfMyOwn), toolsSay(answer), brokeIn("Now it ta"))
	_, _, left = b.o.got()
	stands("its facts", m, left)

	broke := &triedFault{Kind: "broke", Key: "broke x", What: "script error: x", Short: "a script error when “Buy” was pressed", Steps: []triedStep{{Do: "press", Css: "#buy", Words: "Buy"}}}
	triesPage = func(_ context.Context, p triedPage, _ *triedRound) *triedRound { // (newFactsChat puts it back)
		return &triedRound{page: p, Used: map[string]bool{"button x|buy": true}, Faults: []*triedFault{broke},
			Walks: []*triedWalk{{Steps: broke.Steps, Marks: make([]triedMarks, 1), Broke: true, Found: []string{broke.Key}, FoundAt: []int{1}}}}
	}
	o.next(lost, writesFile("index.html", triedShop), toolsSay(answer), writesFile("index.html", strings.Replace(triedShop, "<body", "<body class=\"new\"", 1)), brokeIn("I changed the bu"))
	_, m = sayAndKeep(t, a, chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true, ToolsOn: true, Folder: triedFolderChat(t)})
	_, _, left = o.got()
	stands("its page", m, left)
}

// Stopped while its facts were being looked up, right after its thinking was ended or its call was cut off: the next message isn't sent
// the order to write that page. What there is of the facts it's told all the same.
func TestStopWhileItsFactsAreLookedUp(t *testing.T) {
	for name, first := range map[string]toolsReply{"its thinking was ended": mulls(toolsSay("Much later.")), "its call was cut off": cutCall("Plan: a map.", "Now I write the map.", 9000)} {
		b := newFactsChat(t)
		lets, ids := b.holdRows(), make(chan string, 1)
		gen := b.starts(b.asks(parksPage), toolsSay(fromOneHand), toolsSay(parksAsked), first, slowly(writesFile("index.html", parksOnMap), func() { _ = b.a.gens.Cancel(<-ids) }))
		ids <- gen.id
		s, m := whenKept(t, b.a, gen)
		lets()
		if n := len(m.Rounds); n != 2 || !asksOn(m.Rounds[0].PickUp) || !strings.HasPrefix(m.Rounds[1].PickUp, factsLeftMark) || m.Content != "" {
			t.Fatalf("%s: %s", name, shortened1500(mustJSON(m)))
		}
		b.says(chatReq{SessionID: s.ID, Message: "No, leave the map. How many parks are there?", Model: "eyes:12b", Here: true}, toolsSay("Five."))
		asked, bodies, _ := b.o.got()
		was := msgsOf(asked[len(asked)-1])
		if line, _ := was[len(was)-2]["content"].(string); !strings.HasPrefix(line, factsLeftMark) || strings.Contains(bodies[len(bodies)-1], enoughMark) || strings.Contains(bodies[len(bodies)-1], lostMark) {
			t.Errorf("%s: the next message is sent %s", name, shortened1500(mustJSON(was)))
		}
	}
}

// After a reply of 300 steps, which take more than the whole window however small they're made, the chat is summed up before the next
// message, and that's answered. It had ended in "too long" there.
func TestAMessageAfterAVeryLongReply(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	ask := chatReq{Message: "Write the atlas", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true}
	o.next(toolsSay("All of it is written."))
	sess, _ := sayAndKeep(t, a, ask)
	if _, err := a.sessions.Update(sess.ID, func(s *Session) {
		for i := range 300 {
			s.Messages[1].Rounds = append(s.Messages[1].Rounds, ToolRound{Calls: []ToolCall{{ID: fmt.Sprint("c", i), Name: "write_file", File: fmt.Sprintf("page-%d.txt", i),
				Args:   json.RawMessage(mustJSON(map[string]string{"path": fmt.Sprintf("page-%d.txt", i), "content": strings.Repeat("A hill. ", 42)})),
				Result: fmt.Sprintf("Wrote page %d. ", i) + strings.Repeat("It's there. ", 30), Shown: fmt.Sprintf("Wrote `page-%d.txt`", i)}}})
		}
	}); err != nil {
		t.Fatal(err)
	}
	o.next(toolsSay("## Goal\nAn atlas of 300 pages.\n\n## Completed actions\n"+strings.Repeat("Each page was written into a file of its own. ", 8)), toolsSay("Page 300 is the last."))
	_, reply := sayAndKeep(t, a, chatReq{SessionID: sess.ID, Message: "Which page is the last?", Model: "tiny:4b", Here: true})
	reqs, bodies, left := o.got()
	if left != 0 || len(reqs) != 2 || reply.Status != "" || reply.Content != "Page 300 is the last." {
		t.Fatalf("%d left, %d requests, %q, %q", left, len(reqs), reply.Content, reply.Error)
	}
	if !strings.Contains(bodies[0], "You summarize the middle of a chat") || !strings.Contains(bodies[1], "An atlas of 300 pages.") || strings.Contains(bodies[1], "page-250.txt") {
		t.Errorf("what was sent: %s\n%s", shortened1500(bodies[0]), shortened1500(bodies[1]))
	}
	if sess, _ = a.sessions.Get(sess.ID); sess.Compact == nil || sess.Compact.Upto != 2 || sess.Compact.Before < 120_000 || !strings.Contains(reply.Note, "sum up message 2 (about 13") {
		t.Errorf("the summary: %+v, note %q", sess.Compact, reply.Note)
	}
}

// An error takes nothing away of a reply that has gone on: later messages leave out one that ended in an error, with all it did. It stays as it
// is, and its note says what broke. One that hadn't gone on ends as it did, and so does a step of a run, which would count as done.
func TestAnErrorAfterItWentOn(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	page, broke := callsTool("write_file", `{"path":"fox.txt","content":"A fox."}`), toolsReply{status: 500, err: "model runner has unexpectedly stopped"}
	ask := func(next ...toolsReply) (chatReq, *Session, SessionMessage) {
		req := chatReq{Message: "Write about a fox", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true}
		o.next(next...)
		sess, reply := sayAndKeep(t, a, req)
		return req, sess, reply
	}
	_, sess, reply := ask(cutCall("", "", 9000), page, broke)
	if reply.Status != "" || reply.Error != "" || reply.Cut || len(reply.Rounds) != 2 || reply.Tokens < 9000 ||
		reply.Note != "It broke off: model runner has unexpectedly stopped. "+wentOnLost+" tiny:4b stopped without an answer. What it did with its tools is above." {
		t.Errorf("it went on before: %q, %q, %d steps, %d tokens, note %q", reply.Status, reply.Error, len(reply.Rounds), reply.Tokens, reply.Note)
	}
	o.next(toolsSay("Yes."))
	sayAndKeep(t, a, chatReq{SessionID: sess.ID, Message: "Is it written?", Model: "tiny:4b", Here: true})
	if _, bodies, _ := o.got(); !strings.Contains(bodies[0], `"path":"fox.txt"`) {
		t.Errorf("the next message: %s", shortened1500(bodies[0]))
	}
	if _, _, reply = ask(page, broke); reply.Status != "error" || reply.Error != "model runner has unexpectedly stopped" || strings.Contains(reply.Note, "broke off") {
		t.Errorf("it hadn't gone on: %q, %q, note %q", reply.Status, reply.Error, reply.Note)
	}
	run := aRun(t, a, "", RunPhase{ID: "parts", Name: "Parts"})
	o.next(cutCall("", "", 9000), page, broke)
	_, reply = sayAndKeep(t, a, chatReq{Message: "Write about a fox", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true, Step: &runStepReq{Run: run, Phase: "parts"}})
	if st := runNowIs(t, a, run).Steps[0]; reply.Status != "error" || st.Status != "failed" || st.Error == "" {
		t.Errorf("a step of a run: %q, %+v", reply.Status, st)
	}
}

// With Hydra on, the page of a job that went on past its 60 steps is tried out at the end, as any other reply's is. One that was asked for its
// last word there wasn't.
func TestThePageOfALongJobIsTriedOut(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", os.Args[0]) // there is one, and it's never started
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	was := triesPage
	defer func() { triesPage = was }()
	var tried []string
	triesPage = func(_ context.Context, p triedPage, _ *triedRound) *triedRound {
		tried = append(tried, p.rel)
		return &triedRound{page: p, Used: map[string]bool{"button x|buy": true}}
	}
	o.next(append(append([]toolsReply{callsTool("write_file", toolArgsOf(map[string]any{"path": "index.html", "content": triedShop}))}, writesParts(1, 70)...), toolsSay("The shop is open."))...)
	_, reply := sayAndKeep(t, a, chatReq{Message: triedAskShop, Model: "eyes:12b", Here: true, Hydra: true, ToolsOn: true, Folder: triedFolderChat(t)})
	if _, _, left := o.got(); left != 0 || reply.Content != "The shop is open." || !strings.HasPrefix(reply.Note, "Chimera had it go on once where it would have stopped: after 60 steps.") {
		t.Fatalf("%d left, %q, note %q", left, reply.Content, reply.Note)
	}
	if !slices.Equal(tried, []string{"index.html"}) || reply.PageCheck == nil || reply.PageCheck.Tried == nil || reply.PageCheck.Tried.File != "index.html" {
		t.Errorf("tried out: %v, %s", tried, mustJSON(reply.PageCheck))
	}
}

// The page (testdata/web_goes_on_test.js): once a reply has gone on, a link beside the status line opens its page as it is by then.
func TestThePageOnALongJob(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs Node")
	}
	out, err := exec.Command(node, "testdata/web_goes_on_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// A reply whose window fills up before it has answered says what there is, once its steps have done something: it's asked for its last word,
// without tools and without thinking. On Jan 1 2027 a game of 80 KB was there after 26 steps and an hour, Ollama took no more of that chat, not
// even the request to sum up its thinking, and the reply ended without a word, with a note to turn Thinking off and send it all again.
func TestAReplyWhoseWindowIsFullSaysWhatThereIs(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	page := func(n int) toolsReply {
		return callsTool("write_file", toolArgsOf(map[string]any{"path": "zombies.html", "content": fmt.Sprintf("<!-- %d -->\n", n) + strings.Repeat("<p>A zombie walks to the door, and it's hungry.</p>\n", 400)}))
	}
	thinks := func(prompt int) toolsReply {
		r := thinksThenSays(strings.Repeat("Then the door opens, and a zombie comes in. ", 120), "")
		r.lines[1] = endLineOf("length", prompt, 2000)
		return r
	}
	var long strings.Builder
	for i := 0; long.Len() < 345_000; i++ {
		fmt.Fprintf(&long, "Line %d of a long letter, %d.\n", i, i*7919%10007)
	}
	refuses := toolsReply{status: 400, err: "request (65714 tokens) exceeds the available context size (65536 tokens), try increasing it"}
	cut, list := cutCall("", "Now I write the sound.", 9000), callsTool("list_files", `{}`)
	notes := toolsSay("The page is there, with a door and its zombies. Still to do: the sound.") // it writes those before room is made
	const answer, again = "The game is in zombies.html. It has no sound yet.", "Turn Thinking off for this model and send it again."
	for name, c := range map[string]struct {
		says string
		next []toolsReply
		line string // what it's asked at the end ("": nothing)
		note string
	}{
		"Ollama takes no more of it":  {"Write a zombie game", []toolsReply{page(1), page(2), thinks(63_441), refuses, refuses}, whenFullLine(false), fullNote("eyes:12b", false)},
		"its summary came back empty": {"Write a zombie game", []toolsReply{page(1), thinks(20_000), toolsSay("")}, whenFullLine(false), fullNote("eyes:12b", false)},
		"full by Chimera's own count": {"Write a zombie game", []toolsReply{page(1), page(2), thinks(128_000), notes}, whenFullLine(false), fullNote("eyes:12b", false)},
		"its calls are all too long":  {"Write a zombie game", []toolsReply{page(1), page(2), cut, cut, notes, cut}, whenFullLine(true), fullNote("eyes:12b", true)},
		"no room can be made":         {long.String(), []toolsReply{list, thinks(129_500)}, "", "It was still thinking when its window filled up, so it never answered. What it did with its tools is above: ask it to go on, and it carries on from there."},
		"with nothing done yet":       {"Write a zombie game", []toolsReply{thinks(128_000)}, "", again},
	} {
		next := c.next
		if c.line != "" {
			next = append(next, toolsSay(answer))
		}
		o.next(append(next, toolsSay("not asked for"))...)
		sess, reply := sayAndKeep(t, a, chatReq{Message: c.says, Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true, Thinking: "high"})
		reqs, bodies, left := o.got()
		if left != 1 || reply.Status != "" || !strings.Contains(reply.Note, c.note) || strings.Contains(reply.Note, again) != (c.note == again) {
			t.Errorf("%s: %d left, %q, note %q", name, left, reply.Status, reply.Note)
			continue
		}
		if c.line == "" {
			if !reply.Cut || reply.Content != "" {
				t.Errorf("%s: cut %v, %q", name, reply.Cut, reply.Content)
			}
			continue
		}
		last := reqs[len(reqs)-1]
		if reply.Cut || reply.Content != answer || lastOf(last) != c.line || hasTools(last) || last["think"] != false || optNum(last, "num_predict") < 1024 || optNum(last, "num_predict") > lastWordRoom {
			t.Errorf("%s: cut %v, %q, asked %q, with tools %v, thinking %v, room for %v", name, reply.Cut, reply.Content, lastOf(last), hasTools(last), last["think"], optNum(last, "num_predict"))
		}
		if b := bodies[len(bodies)-1]; (name != "its summary came back empty") != strings.Contains(b, "taken out of the chat to make room]") && !strings.HasPrefix(name, "its") {
			t.Errorf("%s: room was made: %v", name, strings.Contains(b, "taken out of the chat to make room]"))
		}
		// And it goes on from there.
		o.next(toolsSay("The sound is in."))
		sayAndKeep(t, a, chatReq{SessionID: sess.ID, Message: "Go on.", Model: "eyes:12b", Here: true})
		if _, bodies, _ = o.got(); !strings.Contains(bodies[0], answer) || !strings.Contains(bodies[0], `"path":"zombies.html"`) {
			t.Errorf("%s: the next message is sent %s", name, shortened1500(bodies[0]))
		}
	}
	// Where Ollama won't take even that, it ends there all the same and keeps what it did: later messages leave out a reply that's an error.
	o.next(page(1), page(2), thinks(63_441), refuses, refuses, refuses, toolsSay("not asked for"))
	sess, reply := sayAndKeep(t, a, chatReq{Message: "Write a zombie game", Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true, Thinking: "high"})
	if _, _, left := o.got(); left != 1 || reply.Status != "" || reply.Error != "" || !strings.Contains(reply.Note, "It broke off: This chat is too long for eyes:12b's 128K-token window.") {
		t.Errorf("refused once more: %d left, %q, %q, note %q", left, reply.Status, reply.Error, reply.Note)
	}
	o.next(toolsSay("The sound is in."))
	sayAndKeep(t, a, chatReq{SessionID: sess.ID, Message: "Go on.", Model: "eyes:12b", Here: true})
	if _, bodies, _ := o.got(); !strings.Contains(bodies[0], `"path":"zombies.html"`) {
		t.Errorf("refused once more: the next message is sent %s", shortened1500(bodies[0]))
	}
	// Where it was only going over its answer by then, the person has that one, and the note doesn't say that it never answered.
	o.next(writesFile("average.js", twinAverage[strings.Index(twinAverage, "// the"):strings.Index(twinAverage, "\n```\n")]+strings.Repeat("\n// more of it, so that it's one to test", 20)+"\n"), toolsSay("It's there."), toolsSay(twinFinding), thinks(128_000), toolsSay("not asked for"))
	_, reply = sayAndKeep(t, a, chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true, Twins: true})
	if _, _, left := o.got(); left != 1 || reply.Content != "It's there." || reply.Note != "Its window filled up while it was still going over its answer, so you have the one it had given before that." {
		t.Errorf("as it went over its answer: %d left, %q, note %q", left, reply.Content, reply.Note)
	}
}
