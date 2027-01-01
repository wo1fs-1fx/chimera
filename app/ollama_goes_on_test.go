package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
