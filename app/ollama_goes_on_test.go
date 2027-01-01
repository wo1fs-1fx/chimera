package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	if told := steps(l, 1, true); !strings.Contains(told, "you've gone back to them 300 times") || !l.over() {
		t.Errorf("the 300th step: %q", told)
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
	if told := steps(l, 1, true); !strings.Contains(told, "you've worked at it for two hours") || !l.over() || !strings.HasPrefix(strings.Join(l.notes(enginePart{}, 0, 0), " "), "Chimera had it go on once where it would have stopped: after 60 steps. tiny:4b had worked at it for two hours, so Chimera had it stop") {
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

const wentOnLost = "Chimera had it go on once where it would have stopped: after a call that was too long for its window."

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
	if was, is := int(optNum(reqs[0], "num_predict")), int(optNum(reqs[1], "num_predict")); is != was-estimateTokens(told) { // what was lost takes none of it
		t.Errorf("room for %d tokens, and then for %d", was, is)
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
	if left != 0 || len(reqs) != 6 || reply.Content != "It's there." || reply.Cut || !strings.Contains(reply.Note, "Chimera had it go on 2 times where it would have stopped: after a call that was too long for its window.") {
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
		if _, _, left = o.got(); left != 1 || !reply.Cut || reply.Content != words || !strings.HasSuffix(reply.Note, "after a call that was too long for its window. "+lost) {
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

// An answer in words that fills the window is no lost call, and ends as it did: one of ordinary words, also when several tokens come in one
// piece, one full of figures, each digit of which is a token, and thinking.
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
	for name, c := range map[string]struct {
		next toolsReply
		note string
	}{
		"words":    {pieces(3000, word, false), "It stopped where its window filled up. Ask it to go on."},
		"pieces":   {big, "It stopped where its window filled up. Ask it to go on."},
		"figures":  {pieces(3000, digit, false), "It stopped where its window filled up. Ask it to go on."},
		"thinking": {pieces(900, digit, true), "It was still thinking when its window filled up, so it never answered. Turn Thinking off for this model and send it again."},
	} {
		o.next(c.next, toolsSay("not asked for"))
		_, reply := sayAndKeep(t, a, chatReq{Message: "Write it all out", Model: "eyes:12b", Here: true, ToolsOn: true, Thinking: "high"})
		if _, _, left := o.got(); left != 1 || !reply.Cut || reply.Note != c.note || len(reply.Rounds) != 0 {
			t.Errorf("%s: %d left, cut %v, %d steps, note %q", name, left, reply.Cut, len(reply.Rounds), reply.Note)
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
