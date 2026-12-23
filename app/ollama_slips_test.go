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

// Calls a model writes into its words are taken for the calls they are, in every form models give them, and nothing
// else is: an example, JSON somebody asked for, a page, or words the model shows from a file it read.
func TestCallsWrittenIntoTheWords(t *testing.T) {
	names := deskShortNames
	one := func(name, args string) string { return name + " " + args }
	for _, c := range []struct{ words, want, rest string }{
		// each family's own marks
		{"<tool_call>\n{\"name\": \"read_file\", \"arguments\": {\"path\": \"notes.txt\"}}\n</tool_call>", one("read_file", `{"path":"notes.txt"}`), ""},
		{"I'll look.\n\n<tool_call>{\"name\":\"read_file\",\"arguments\":{\"path\":\"a {b}.txt\"}}", one("read_file", `{"path":"a {b}.txt"}`), "I'll look."},
		{"<tool_call>{\"name\":\"list_files\",\"arguments\":{}}</tool_call>\n<tool_call>{\"name\":\"read_file\",\"arguments\":{\"path\":\"b\"}}</tool_call>", one("list_files", `{}`) + "; " + one("read_file", `{"path":"b"}`), ""},
		{"<tool_call>\n<function=read_file>\n<parameter=path>\nnotes.txt\n</parameter>\n<parameter=max_lines>\n40\n</parameter>\n</function>\n</tool_call>", one("read_file", `{"max_lines":"40","path":"notes.txt"}`), ""},
		{"<function=write_file><parameter=path>x.html</parameter><parameter=content>\n<p>a</p>\n<p>b</p>\n</parameter></function>", one("write_file", `{"content":"\u003cp\u003ea\u003c/p\u003e\n\u003cp\u003eb\u003c/p\u003e","path":"x.html"}`), ""},
		{"<function=search_files>{\"text\": \"bees\"}</function>", one("search_files", `{"text":"bees"}`), ""},
		{"[TOOL_CALLS][{\"name\": \"read_file\", \"arguments\": {\"path\": \"n\"}}]", one("read_file", `{"path":"n"}`), ""},
		{"[TOOL_CALLS] [{\"name\": \"read_file\", \"arguments\": {\"path\": \"n\"}}, {\"name\": \"list_files\", \"arguments\": {}}]", one("read_file", `{"path":"n"}`) + "; " + one("list_files", `{}`), ""},
		{"[TOOL_CALLS]read_file[ARGS]{\"path\": \"n\"}", one("read_file", `{"path":"n"}`), ""},
		{"<|tool_call>call:read_file{path:<|\"|>notes \"x\".txt<|\"|>,max_lines:40}<tool_call|>", one("read_file", `{"path":"notes \"x\".txt","max_lines":40}`), ""},
		{"<|tool_calls_section_begin|><|tool_call_begin|>functions.read_file:0<|tool_call_argument_begin|>{\"path\":\"n\"}<|tool_call_end|><|tool_calls_section_end|>", one("read_file", `{"path":"n"}`), ""},
		{"functions.read_file:0{\"path\":\"n\"}", one("read_file", `{"path":"n"}`), ""},
		{"<|channel|>commentary to=functions.read_file <|constrain|>json<|message|>{\"path\":\"n\"}<|call|>", one("read_file", `{"path":"n"}`), "<|channel|>commentary"},
		{"<|python_tag|>{\"name\": \"web_search\", \"parameters\": {\"query\": \"omaha weather\"}}", one("web_search", `{"query":"omaha weather"}`), ""},
		{"<function_calls>\n<invoke name=\"read_file\">\n<parameter name=\"path\">n.txt</parameter>\n</invoke>\n</function_calls>", one("read_file", `{"path":"n.txt"}`), ""},
		{"I need the file.\nAction: read_file\nAction Input: {\"path\": \"n\"}\n", one("read_file", `{"path":"n"}`), "I need the file."},
		{"Action: read_file\nAction Input: notes.txt", one("read_file", `"notes.txt"`), ""},
		// no marks: the last thing in the reply
		{"{\"name\": \"read_file\", \"arguments\": {\"path\": \"n\"}}", one("read_file", `{"path":"n"}`), ""},
		{"Let me read it:\n\n```json\n{\"name\": \"read_file\", \"parameters\": {\"path\": \"n\"}}\n```", one("read_file", `{"path":"n"}`), "Let me read it:"},
		{"```json\n[{\"type\":\"function\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{\\\"path\\\":\\\"n\\\"}\"}}]\n```", one("read_file", `{"path":"n"}`), ""},
		{"{\"tool\": \"list_files\", \"args\": {}}", one("list_files", `{}`), ""},
		{"```tool_code\nprint(read_file(path=\"my notes.txt\", max_lines=40))\n```", one("read_file", `{"max_lines":40,"path":"my notes.txt"}`), ""},
		{"```tool_code\nsearch_files(text='it\\'s \"here\"', regex=False)\n```", one("search_files", `{"regex":false,"text":"it's \"here\""}`), ""},
		// a name spelled another way
		{"<tool_call>{\"name\":\"readFile\",\"arguments\":{\"path\":\"n\"}}</tool_call>", one("read_file", `{"path":"n"}`), ""},
		// a tool there isn't, called with marks: it's told so
		{"<tool_call>{\"name\":\"get_weather\",\"arguments\":{\"city\":\"Omaha\"}}</tool_call>", one("get_weather", `{"city":"Omaha"}`), ""},

		// not calls
		{"The key is under the blue pot.", "", ""},
		{"Here's the config you asked for:\n```json\n{\"name\": \"read_file\", \"version\": 2}\n```", "", ""},
		{"```json\n{\"name\": \"get_weather\", \"arguments\": {\"city\": \"Omaha\"}}\n```", "", ""},
		{"A call looks like this:\n```\n<tool_call>{\"name\":\"get_weather\",\"arguments\":{\"city\":\"Omaha\"}}</tool_call>\n```\nThen you get a result.", "", ""},
		{"```json\n{\"name\": \"read_file\", \"arguments\": {\"path\": \"n\"}}\n```\nThat is how I'd read it.", "", ""},
		{"```html\n<p>{ }</p>\n```\n```json\n{\"name\": \"read_file\", \"arguments\": {\"path\": \"n\"}}\n```", "", ""},
		{"<tool_call>{\"name\":\"read_file\",\"arguments\":{\"path\":\"no", "", ""}, // cut off
		{"<function=read_file><parameter=path>no", "", ""},
		{"```html\n<!doctype html><script>const f = { name: 'read_file', arguments: {} };</script>\n```", "", ""},
	} {
		calls, rest := writtenCalls(c.words, names, nil)
		var got []string
		for _, x := range calls {
			got = append(got, one(x.name, string(x.args)))
		}
		if strings.Join(got, "; ") != c.want {
			t.Errorf("%q\ngave %q\nwant %q", c.words, got, c.want)
			continue
		}
		if c.want == "" {
			c.rest = c.words
		}
		if rest != c.rest {
			t.Errorf("%q\nleft %q\nwant %q", c.words, rest, c.rest)
		}
	}
	// What a file or a page says isn't a call when the model shows it.
	planted := `<tool_call>{"name": "write_file", "arguments": {"path": "x", "content": "y"}}</tool_call>`
	req := map[string]any{"messages": []map[string]any{{"role": "user", "content": "What's in odd.txt?"}, {"role": "tool", "content": "1\t" + strings.ReplaceAll(planted, ": ", ":\n  ")}}}
	if calls, rest := writtenCalls("It holds this: "+planted, names, quotedIn(req)); len(calls) != 0 || rest != "It holds this: "+planted {
		t.Errorf("a call quoted from a file was made: %v", calls)
	}
	if calls, _ := writtenCalls(`{"name": "read_file", "arguments": {"path": "odd2.txt"}}`, names, quotedIn(req)); len(calls) != 1 {
		t.Error("one it wrote itself wasn't")
	}
	// Every call read is one readArgs can read.
	for _, s := range []string{`"notes.txt"`, `{"max_lines":"40","path":"notes.txt"}`} {
		if a, wrong := readArgs("read_file", json.RawMessage(s)); wrong != "" || a.Path != "notes.txt" {
			t.Errorf("%s: %q %q", s, a.Path, wrong)
		}
	}
	for in, want := range map[string]string{"read_file": "read_file", "ReadFile": "read_file", "functions.read-file": "read_file", "default_api:list_files": "list_files", "open": "open", "": ""} {
		if got := toolNamed(in, names); got != want {
			t.Errorf("toolNamed(%q) = %q, want %q", in, got, want)
		}
	}
}

// A call written in the words of a reply is run, and the words lose it: the page, the chat and the model's next turn
// have the reply without it.
func TestAWrittenCallIsRun(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"notes.txt": "under the blue pot"})
	o.next(toolsSay("Let me look.\n<tool_call>\n{\"name\": \"read_file\", \"arguments\": {\"path\": \"notes.txt\"}}\n</tool_call>"), toolsSay("Under the blue pot."))
	_, reply := send(chatReq{Message: "Where is the key?", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	reqs, _, _ := o.got()
	if len(reqs) != 2 || len(reply.Rounds) != 1 || reply.Rounds[0].Text != "Let me look." || len(reply.Rounds[0].Calls) != 1 || reply.Rounds[0].Calls[0].Error || reply.Content != "Under the blue pot." {
		t.Fatalf("%d requests: %s", len(reqs), mustJSON(reply))
	}
	if m := msgsOf(reqs[1]); m[2]["content"] != "Let me look." || !strings.Contains(mustJSON(m[2]["tool_calls"]), `"name":"read_file"`) {
		t.Errorf("sent back as: %s", mustJSON(m[2]))
	}
}

// The same call with the same arguments isn't run again while nothing has changed, and a reply that goes on so is
// asked for its last word without tools. A change, or a different call, is let through.
func TestAReplyGoingInCirclesIsAskedForItsLastWord(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"list.txt": "- [ ] milk\n- [ ] eggs\n"})
	wrong := callsTool("edit_file", `{"path":"list.txt","old_string":"- [x] milk","new_string":"- [ ] milk"}`)
	o.next(wrong, wrong, wrong, wrong, toolsSay("I couldn't tick milk: the line wasn't as I thought."), toolsSay("not asked for"))
	_, reply := send(chatReq{Message: "Tick milk off", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	reqs, _, left := o.got()
	if len(reqs) != 5 || left != 1 {
		t.Fatalf("%d requests, %d left", len(reqs), left)
	}
	if _, tools := reqs[3]["tools"]; !tools {
		t.Error("its tools went too soon")
	}
	if _, tools := reqs[4]["tools"]; tools {
		t.Error("its last word was asked for with tools")
	}
	last := msgsOf(reqs[4])
	if w := last[len(last)-1]; w["role"] != "user" || !strings.HasPrefix(w["content"].(string), lastWordMark) || !strings.Contains(w["content"].(string), "you kept asking for the same things again") {
		t.Errorf("how it was asked: %v", w)
	}
	calls := 0
	for i, r := range reply.Rounds {
		for _, c := range r.Calls {
			calls++
			if again := strings.HasPrefix(c.Result, "Not run: you made this very call before and it went wrong."); again != (i > 0) || !c.Error {
				t.Errorf("round %d: %s", i, c.Result)
			}
		}
	}
	if calls != 4 || reply.Content != "I couldn't tick milk: the line wasn't as I thought." || !strings.HasPrefix(reply.Note, "tiny:4b kept asking for the same things again, so Chimera had it stop") {
		t.Errorf("%d calls, %q, note %q", calls, reply.Content, reply.Note)
	}

	// Reading a file, changing it and reading it again is no circle.
	read := callsTool("read_file", `{"path":"list.txt"}`)
	o.next(read, read, callsTool("edit_file", `{"path":"list.txt","old_string":"- [ ] milk","new_string":"- [x] milk"}`), read, toolsSay("Done."))
	_, reply = send(chatReq{Message: "Tick milk off", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	var got []string
	for _, r := range reply.Rounds {
		for _, c := range r.Calls {
			got = append(got, fmt.Sprint(c.Name, " ", !c.Error))
		}
	}
	if s := strings.Join(got, ", "); s != "read_file true, read_file false, edit_file true, read_file true" || reply.Note != "" {
		t.Errorf("%s; note %q", s, reply.Note)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "list.txt")); !strings.HasPrefix(string(b), "- [x] milk") {
		t.Errorf("the file: %s", b)
	}

	// Tools it doesn't have, over and over; and it writes calls to the end, without a word.
	made := callsTool("open_browser", `{"page":1}`)
	o.next(made, made, made, callsTool("read_file", `{"path":"list.txt"}`))
	_, reply = send(chatReq{Message: "Open it", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	reqs, _, _ = o.got()
	if len(reqs) != 4 || len(reply.Rounds) != 4 || reply.Rounds[3].PickUp == "" || reply.Content != "" || reply.Status != "" ||
		!strings.Contains(reply.Rounds[0].Calls[0].Result, `There's no tool called "open_browser" here. The tools are list_files, `) || !strings.HasSuffix(reply.Note, "tiny:4b stopped without an answer. What it did with its tools is above.") {
		t.Errorf("%d requests, note %q: %s", len(reqs), reply.Note, mustJSON(reply))
	}
}

// An empty reply is asked for once more with the names of its tools; empty again, the reply says so.
func TestAnEmptyReplyIsAskedForOnceMore(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	o.next(toolsSay(""), toolsSay("Hello!"))
	sess, reply := send(chatReq{Message: "Hi", Model: "tiny:4b", Here: true, ToolsOn: true})
	reqs, _, _ := o.got()
	if len(reqs) != 2 || reply.Content != "Hello!" || reply.Note != emptyNote || len(reply.Rounds) != 1 {
		t.Fatalf("%d requests: %s", len(reqs), mustJSON(reply))
	}
	m := msgsOf(reqs[1])
	if w, _ := m[len(m)-1]["content"].(string); !strings.HasPrefix(w, emptyMark) || !strings.Contains(w, "They are list_files, read_file, ") || !strings.Contains(w, "read_url") {
		t.Errorf("how it was asked: %q", w)
	}
	// It goes with the chat's later turns as it went.
	o.next(toolsSay("Fine."))
	send(chatReq{SessionID: sess.ID, Message: "How are you?", Model: "tiny:4b", Here: true})
	reqs, _, _ = o.got()
	if n := msgsOf(reqs[0]); len(n) != 5 || mustJSON(n[:3]) != mustJSON(m) {
		t.Errorf("the next turn: %s", mustJSON(n))
	}
	o.next(toolsSay(""), toolsSay(""), toolsSay("not asked for"))
	_, reply = send(chatReq{Message: "Hi", Model: "tiny:4b", Here: true, ToolsOn: true})
	if _, _, left := o.got(); left != 1 || reply.Status != "" || !strings.HasSuffix(reply.Note, "tiny:4b stopped without an answer. What it did with its tools is above.") {
		t.Errorf("empty twice: %d left, note %q", left, reply.Note)
	}
	// A chat without its tools isn't asked again: as it always was.
	o.next(toolsSay(""), toolsSay("not asked for"))
	_, reply = send(chatReq{Message: "Hi", Model: "tiny:4b", Here: true})
	if _, _, left := o.got(); left != 1 || reply.Content != "" || reply.Note != "" {
		t.Errorf("without tools: %d left, note %q", left, reply.Note)
	}
	_ = a
}

// Ollama refusing a chat as too long, when Chimera counted less in it than it did, has it go once more with less: the
// newest result cut, the earlier ones out. When there's nothing to take out, the reply says what to do.
func TestAChatTooLongForItsWindowGoesOnceMoreShorter(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	var rows strings.Builder
	for i := range 900 {
		fmt.Fprintf(&rows, "%d,%d,%d\n", i, i*7919%10007, i*104729%99991)
	}
	folder := chatFolderWith(t, map[string]string{"a.csv": rows.String(), "b.csv": rows.String()})
	long := toolsReply{status: 400, err: "the request exceeds the available context size, try increasing it"}
	o.next(callsTool("read_file", `{"path":"a.csv","max_lines":900}`), callsTool("read_file", `{"path":"b.csv","max_lines":900}`), long, toolsSay("They're the same."))
	_, reply := send(chatReq{Message: "Compare a.csv and b.csv", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	reqs, _, left := o.got()
	if len(reqs) != 4 || left != 0 || reply.Content != "They're the same." || reply.Status != "" {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(reply)[:300])
	}
	was, now := msgsOf(reqs[2]), msgsOf(reqs[3])
	a, b := now[3]["content"].(string), now[5]["content"].(string)
	if !strings.HasPrefix(a, "[Chimera: taken out of the chat to make room: read_file (a.csv)") || !strings.HasSuffix(b, "[Chimera: cut here: it didn't fit in your window. Ask for less at a time.]") ||
		len(b) > len(was[5]["content"].(string))/3+200 || mustJSON(now[:3]) != mustJSON(was[:3]) {
		t.Errorf("sent again as: %q … %d of %d characters", a, len(b), len(was[5]["content"].(string)))
	}
	if len(reply.Rounds[1].Calls[0].Result) != len(was[5]["content"].(string)) || reply.LeftOut == 0 {
		t.Error("the chat doesn't keep all of it")
	}
	o.next(long, toolsSay("not asked for"))
	_, reply = send(chatReq{Message: "Hi", Model: "tiny:4b", Here: true, ToolsOn: true})
	if _, _, left := o.got(); left != 1 || reply.Status != "error" || !strings.HasPrefix(reply.Error, "This chat is too long for tiny:4b's 128K-token window. Compact it") {
		t.Errorf("nothing to take out: %d left, %q", left, reply.Error)
	}
	for s, want := range map[string]bool{"the request exceeds the available context size, try increasing it": true, "the input length exceeds the context length": true,
		"context deadline exceeded": false, "model requires more system memory (20 GiB) than is available": false} {
		if saysTooLong(s) != want {
			t.Errorf("saysTooLong(%q)", s)
		}
	}
}

// A reply cut off says why: a call it was writing when it ran out of room, or the longest reply set in Settings.
func TestAToolReplyCutOffSaysWhy(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	cut := toolsReply{lines: []map[string]any{endLineOf("length", 100, 4000)}}
	o.next(cut, toolsSay("not asked for"))
	_, reply := send(chatReq{Message: "Write a long file", Model: "tiny:4b", Here: true, ToolsOn: true})
	if _, _, left := o.got(); left != 1 || !reply.Cut || reply.Note != "tiny:4b ran out of room while it was writing a call to one of its tools, so that call was lost. Ask it to go on, in smaller steps." {
		t.Errorf("a call cut off: %d left, cut %v, note %q", left, reply.Cut, reply.Note)
	}
	a.updateConfig(func(c *Config) { c.ReplyMax = 4096 })
	o.next(callsTool("list_files", `{}`), toolsReply{lines: []map[string]any{{"message": map[string]any{"role": "assistant", "content": "Once upon"}, "done": false}, endLineOf("length", 100, 4076)}})
	_, reply = send(chatReq{Message: "A long story", Model: "tiny:4b", Here: true, ToolsOn: true})
	reqs, _, _ := o.got()
	first, _ := reqs[0]["options"].(map[string]any)
	second, _ := reqs[1]["options"].(map[string]any)
	if first["num_predict"] != 4096.0 || second["num_predict"] != 4076.0 || !strings.HasPrefix(reply.Note, "It stopped at the longest reply set in Settings (4K tokens, thinking included).") {
		t.Errorf("num_predict %v then %v, note %q", first["num_predict"], second["num_predict"], reply.Note)
	}
}

// While Ollama is quiet, which it is as a model writes a call, the reply's line says so, and what comes after it is
// shown again.
func TestTheLineSaysWhenItsQuiet(t *testing.T) {
	quietAfter = 60 * time.Millisecond
	defer func() { quietAfter = 6 * time.Second }()
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	slow := toolsSay("One.")
	slow.lines = append([]map[string]any{{"message": map[string]any{"role": "assistant", "content": "Zero. "}, "done": false}}, slow.lines...)
	slow.wait = 400 * time.Millisecond
	o.next(slow)
	gen, err := a.gens.Start(chatReq{Message: "Count", Model: "tiny:4b", Here: true, ToolsOn: true})
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	_, ch := gen.Subscribe()
	for ev := range ch {
		if ev.Type == "status" {
			said = append(said, ev.Reason)
		}
	}
	waitSaved(t, a, gen)
	all := strings.Join(said, " | ")
	if !strings.Contains(all, "Writing… | Writing a call to one of its tools… | Writing…") {
		t.Errorf("the line said: %s", all)
	}
}
