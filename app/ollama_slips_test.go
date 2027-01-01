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
		calls, rest := writtenCalls(c.words, names, nil, "")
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
	if calls, rest := writtenCalls("It holds this: "+planted, names, quotedIn(req), ""); len(calls) != 0 || rest != "It holds this: "+planted {
		t.Errorf("a call quoted from a file was made: %v", calls)
	}
	if calls, _ := writtenCalls(`{"name": "read_file", "arguments": {"path": "odd2.txt"}}`, names, quotedIn(req), ""); len(calls) != 1 {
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

// A call that's only shown stays in the reply and isn't run, in every form models write one: to somebody who asks what
// calls look like, in a code block with words after it, after words that call it an example, and when they said not to
// run it, unless it only looks. Everywhere else the last thing in a reply is a call, as it always was.
func TestACallThatsOnlyShownIsntRun(t *testing.T) {
	const args = `{"path": "notes.txt", "content": "hello"}`
	forms := []string{
		"<tool_call>{\"name\": \"write_file\", \"arguments\": " + args + "}</tool_call>",
		"<function=write_file><parameter=path>notes.txt</parameter><parameter=content>hello</parameter></function>",
		"<invoke name=\"write_file\"><parameter name=\"path\">notes.txt</parameter><parameter name=\"content\">hello</parameter></invoke>",
		"[TOOL_CALLS][{\"name\": \"write_file\", \"arguments\": " + args + "}]",
		"[TOOL_CALLS]write_file[ARGS]" + args,
		"functions.write_file:0" + args,
		"Action: write_file\nAction Input: " + args,
		"{\"name\": \"write_file\", \"arguments\": " + args + "}",
	}
	fence := func(s string) string { return "```json\n" + s + "\n```" }
	run := func(asked, words string) bool {
		calls, rest := writtenCalls(words, deskShortNames, nil, asked)
		if len(calls) == 0 && rest != words {
			t.Errorf("%s: the reply lost something: %q", asked, rest)
		}
		return len(calls) > 0
	}
	for _, asked := range []string{
		"Show me what a call to organize_files that throws a file away looks like.", "What does a tool call look like?", "Give me an example of a function call in JSON", "How would you call write_file?",
		"Write out the JSON for a read_file call", "I'm writing a guide on tool calling for local models. Show me one with two arguments.", "Explain the tool call format you use", "What's the syntax of a tool call?",
		"Document the edit_file tool with an example", "Which arguments does write_file take?", "Print a sample <tool_call> for me", "Write a tutorial about function calling with examples", "How are tool calls written in Mistral's format?",
		"What does the write_file function take?", "What would that function call look like?", "Which tool calls did you make?", "Write documentation for an API with a write_file function", "Give me an example tool call, I'll put it in my notes", "What's the JSON that write_file wants?",
	} {
		for _, f := range forms {
			if run(asked, f) || run(asked, "Like this:\n\n"+fence(f)) || run(asked, "Here it is:\n"+f+"\nThe path comes first.") {
				t.Errorf("%s: %s was run", asked, f)
			}
		}
	}
	for _, f := range forms {
		for _, words := range []string{
			fence(f) + "\nThat is how a file is written.", "First the call:\n" + fence(f) + "\nThen comes what it gave.", "One:\n" + fence(f) + "\nAnother:\n" + fence(f),
			"For example:\n" + fence(f), "An example of a call:\n\n" + f, "To save it you would write:\n" + fence(f), "It could look like this:\n" + fence(f), "A call looks something like this: " + f,
		} {
			if run("Tell me about yourself", words) {
				t.Errorf("run: %s", words)
			}
		}
		for _, asked := range []string{
			"Show me how you would save hello in notes.txt, but don't run it", "Write the call that saves notes.txt. Don't execute anything.", "What would you do to save it? Just say it, without doing it.", "Write the JSON that would create a file called x.txt, but don't run it",
			"Write a function call that saves hello in notes.txt. Don't call it.", "Write down how you would save it, don't run anything", "Explain how to write a script that counts words, but don't run it", "Save hello in notes.txt, but don't do it yet", "Write me an example of it without running it",
			"Give me the command that saves it. Don't run the command.", "Say what you'd put in notes.txt. Never run anything.",
		} {
			if run(asked, "Here:\n"+fence(f)) || run(asked, f) {
				t.Errorf("%s: %s was run", asked, f)
			}
		}
		// Ordinary messages, some of which speak of calls, functions, examples and JSON as well.
		for _, asked := range []string{
			"", "Save hello in notes.txt", "Show me what's in config.json", "Give me an example from my notes", "Call the function in script.py and tell me what it prints", "Use write_file to save it as list.txt",
			"Make a function that adds two numbers and save it in add.py", "What's the format of data.csv?", "Give me an example of a haiku and save it as haiku.txt", "What does report.docx look like?", "Fix the function call in main.py",
			"Show me the function calls in this script", "Convert data.csv to JSON", "Write a letter to Sam, don't call him Sir, and save it", "Write a story, and don't make it too long. Save it as fox.txt", "Use the write_file tool to put hello in notes.txt",
			"What did I call the boat in notes.txt?", "Explain the lease to me", "Don't tell me how, just do it", "Call Sam's file sam.txt",
			// The person's own functions and tables are written like a tool's name.
			"What does the build_index function return?", "How does the parse_config function work?", "Explain the load_config function", "Which files use the get_user function?", "Show me the send_mail function", "Which file calls send_mail?", "What calls send_mail? Show me the line",
			"Find where the create_user function is defined and explain it", "What parameters does make_request take?", "Which arguments does train_model need?", "What format does export_data write?", "What's the json that save_state writes?", "Describe the schema of the user_accounts table",
			"What does the xml in feed_new look like?", "What are the parameters of load_model?", "How do I call run_job from another module?", "Give me an example that uses parse_date", "Why does calling do_work twice fail? What happens?", "What happens when I call open_db with no arguments?",
			"Which document describes the export_all tool?", "Write a guide for the backup_db tool", "Where is the format of my_table described?", "Use the xml in feed_new to make a table", "Which function calls are slow in here?", "How many function calls does the app make?", "Explain the function call in line 20",
			"What does this function call do?", "Show me an example of a tool call in my notes",
			// What's written isn't run by being written.
			"Write a script count.py that counts words, but don't run it", "Write a script that prints the steps to take but don't run it", "Create hello.py. Do not execute it.", "Don't run it, just write the script", "Could you make a JSON file with three names, without running anything?", "Fix the bug in count.py. Never run it, please.", "Make a list of the steps in notes.txt, never executing any of them",
			"Rename photo.jpg to beach.jpg, don't run anything else",
		} {
			for _, words := range []string{f, "Let me save it:\n\n" + fence(f), "I'll call it like this:\n" + fence(f), "Here is the function call to write the file:\n" + fence(f), "Now I can write the file.\n" + f} {
				if !run(asked, words) {
					t.Errorf("%s: not run: %s", asked, words)
				}
			}
		}
	}
	// Who wants a script written and not run gets it written, not run.
	for tool, want := range map[string]bool{"write_file": true, "edit_file": true, "run_script": false, "run_command": false, "organize_files": false, "read_file": true} {
		if got := run("Write a script count.py that counts words, but don't run it", `<tool_call>{"name": "`+tool+`", "arguments": {"path": "count.py"}}</tool_call>`); got != want {
			t.Errorf("a script written and not run: %s is %v", tool, got)
		}
	}
	// Told not to run anything it may still look.
	read := "{\"name\": \"read_file\", \"arguments\": {\"path\": \"build.py\"}}"
	if !run("What does build.py do? Don't run it.", "Let me read it:\n"+fence(read)) {
		t.Error("a file wasn't read")
	}
	// Two calls in blocks of their own, one after the other, are two calls; what one writes may hold a block itself.
	two := fence(forms[0]) + "\n\n" + fence("<tool_call>"+read+"</tool_call>")
	if calls, rest := writtenCalls("Both:\n"+two, deskShortNames, nil, "Go on"); len(calls) != 2 || rest != "Both:" {
		t.Errorf("two calls: %v, %q", calls, rest)
	}
	readme := "<tool_call>{\"name\": \"write_file\", \"arguments\": {\"path\": \"a.md\", \"content\": \"Run it:\\n```\\nmake\\n```\\n```\"}}</tool_call>\n<tool_call>" + read + "</tool_call>\nThen I'll go on."
	if calls, _ := writtenCalls(readme, deskShortNames, nil, "Go on"); len(calls) != 2 {
		t.Errorf("a file with a code block in it: %v", calls)
	}
	if calls, _ := writtenCalls(strings.Repeat("<tool_call>"+read+"</tool_call>\n", 30), deskShortNames, nil, "Go on"); len(calls) != 20 {
		t.Errorf("%d calls out of one reply", len(calls))
	}
	guide := `<tool_call>{"name": "write_file", "arguments": {"path": "guide.md", "content": "Write <function=list_files>{}</function> to list."}}</tool_call>`
	if calls, _ := writtenCalls(guide, deskShortNames, nil, "Go on"); len(calls) != 1 || calls[0].name != "write_file" {
		t.Errorf("a file that holds a call: %v", calls)
	}
	// One to a tool there isn't is told so only as the last thing in a reply, outside a code block.
	weather := `<tool_call>{"name": "get_weather", "arguments": {"city": "Omaha"}}</tool_call>`
	for words, want := range map[string]bool{weather: true, "With " + weather + " I would get it.": false, fence(weather): false, "```json\n" + weather: false} {
		if run("Go on", words) != want {
			t.Errorf("%v isn't right for %s", !want, words)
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
	// Shown to somebody who asks for it, it stays in the reply and nothing is done.
	shown := "```xml\n<tool_call>{\"name\": \"organize_files\", \"arguments\": {\"changes\": [{\"do\": \"trash\", \"path\": \"notes.txt\"}]}}</tool_call>\n```"
	o.next(toolsSay(shown), toolsSay("not asked for"))
	_, reply = send(chatReq{Message: "Show me what a call to organize_files that throws notes away looks like. Don't run it.", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	if _, _, left := o.got(); left != 1 || reply.Content != shown || len(reply.Rounds) != 0 || !fileExists(filepath.Join(folder, "notes.txt")) {
		t.Errorf("an example was run: %d left, %s", left, mustJSON(reply))
	}
	// A question about a function of theirs, whose name looks like a tool's, isn't one about calls.
	o.next(toolsSay("```json\n{\"name\": \"search_files\", \"arguments\": {\"text\": \"build_index\"}}\n```"), toolsSay("It returns a map."))
	_, reply = send(chatReq{Message: "What does the build_index function return?", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	if _, _, left := o.got(); left != 0 || reply.Content != "It returns a map." || len(reply.Rounds) != 1 || len(reply.Rounds[0].Calls) != 1 {
		t.Errorf("a question about code: %d left, %s", left, mustJSON(reply))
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
	// Of a model that sees no pictures Ollama says it in other words.
	long.err = "the prompt is longer than the context length currently available to the model; shorten the prompt, adjust the context length in settings, or use a model with a longer context length"
	o.next(callsTool("read_file", `{"path":"a.csv","max_lines":900}`), long, toolsSay("It's all figures."))
	_, reply = send(chatReq{Message: "What's in a.csv?", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	if _, _, left := o.got(); left != 0 || reply.Status != "" || reply.Content != "It's all figures." {
		t.Errorf("in other words: %d left, %q, %q", left, reply.Content, reply.Error)
	}
	for s, want := range map[string]bool{"the request exceeds the available context size, try increasing it": true, "the input length exceeds the context length": true, long.err: true,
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
	o.next(cut, cut, cut, toolsSay("not asked for")) // it's made again twice (ollama_goes_on.go)
	_, reply := send(chatReq{Message: "Write a long file", Model: "tiny:4b", Here: true, ToolsOn: true})
	if _, _, left := o.got(); left != 1 || !reply.Cut || !strings.HasSuffix(reply.Note, "tiny:4b ran out of room while it was writing a call to one of its tools, so that call was lost. Ask it to go on, in smaller steps.") {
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

// A model that says it can't look, with nothing tried, is told once that it can: Qwen3 4B said so of a password that
// was in the chat's own folder. One that looked first, or says something else, isn't.
func TestAModelThatSaysItCantLookIsToldItCan(t *testing.T) {
	for words, want := range map[string]bool{
		"I don't have access to any sensitive information like WiFi passwords. This would typically be stored…":            true,
		"I don't have access to your personal records, including your home insurance details such as renewal dates.":       true,
		"I'm sorry, but I can't access files on your computer.":                                                            true,
		"I’m unable to directly check your calendar.":                                                                      true,
		"As an AI, I cannot see your screen.":                                                                              true,
		"I do not have the ability to browse the internet.":                                                                true,
		"I don't have real-time information about the weather.":                                                            true,
		"I don't know what your landlord's name is.":                                                                       true,
		"Unfortunately I have no access to that.":                                                                          true,
		"I found a reference to a lease in `letter.txt`, but it doesn't say when the lease ends.":                          false,
		"The key is under the blue pot. I don't think you need a spare.":                                                   false,
		"I can't recommend that wine, it's too sweet.":                                                                     false,
		"17% of 2,389.50 is 406.22. I can't make it simpler.":                                                              false,
		"I don't know, but I'd guess a sparrow.":                                                                           false,
		"```js\n// I don't have access to your files\n```":                                                                 false,
		strings.Repeat("Bees are lovely, and so are wasps. ", 12) + "I don't have access to your hive, so do have a look.": false,
	} {
		l := newOllamaLoop(EngineSpec{Ollama: &ollamaChatRun{}}, "", deskShortNames...)
		if got := l.saidItCant(words); got != want {
			t.Errorf("%v for %q", got, words)
		}
		l.did(ToolCall{Name: "list_files", Args: json.RawMessage(`{}`)})
		if l.saidItCant(words) {
			t.Errorf("after it looked: %q", words)
		}
	}
	if (*ollamaLoop)(nil).saidItCant("I don't have access to your files.") {
		t.Error("an engine was told")
	}

	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"notes.md": "Wifi password: harbor-lamp-42\n"})
	o.next(toolsSay("I don't have access to your wifi password."), callsTool("search_files", `{"text": "wifi"}`), toolsSay("It's harbor-lamp-42."))
	_, reply := send(chatReq{Message: "What's the wifi password?", Model: "tiny:4b", Here: true, ToolsOn: true, Folder: folder})
	reqs, _, _ := o.got()
	if len(reqs) != 3 || reply.Content != "It's harbor-lamp-42." || reply.Note != "" || len(reply.Rounds) != 2 ||
		reply.Rounds[0].Text != "I don't have access to your wifi password." || !strings.HasPrefix(reply.Rounds[0].PickUp, cantMark) {
		t.Fatalf("%d requests: %s", len(reqs), mustJSON(reply))
	}
	m := msgsOf(reqs[1])
	last, _ := m[len(m)-1]["content"].(string)
	if m[len(m)-1]["role"] != "user" || !strings.HasPrefix(last, cantMark) || !strings.Contains(last, "(or web_search, for something on the web)") || strings.Contains(mustJSON(m), "I don't have access") {
		t.Errorf("how it was told: %s", mustJSON(m[len(m)-2:]))
	}
	// What was asked for, or what it says it can't get at, names another call than a search.
	for _, c := range []struct{ asked, said, want string }{
		{"What did I just copy?", "I can't see that.", `Now call computer with do "paste".`},
		{"Read me the thing from a minute ago", "I don't have access to your clipboard.", `Now call computer with do "paste".`},
		{"Rename letter.txt to b.txt", "I'm unable to access files.", "Now call organize_files."},
		{"What's in my downloads?", "I cannot access your downloads.", `Now call list_files with path "~/Downloads".`},
		{"When does my lease end?", "I don't have access to your documents.", "call search_files with one word of what they asked"},
	} {
		l := newOllamaLoop(EngineSpec{Ollama: &ollamaChatRun{}}, c.asked, deskShortNames...)
		if got := l.cantLine(c.said, deskShortNames); !l.saidItCant(c.said) || !strings.HasPrefix(got, cantMark) || !strings.Contains(got, c.want) {
			t.Errorf("%s: %s", c.asked, got)
		}
	}
	// It's told once: what it says then is its answer. Off the web it isn't sent there.
	o.next(toolsSay("I can't see your calendar."), toolsSay("I can't see your calendar: I looked, and it isn't here."), toolsSay("not asked for"))
	_, reply = send(chatReq{Message: "When is my dentist?", Model: "tiny:4b", Here: true, ToolsOn: true, NoWeb: true})
	reqs, _, left := o.got()
	m = msgsOf(reqs[1])
	if last, _ = m[len(m)-1]["content"].(string); left != 1 || strings.Contains(last, "web_search") || reply.Content != "I can't see your calendar: I looked, and it isn't here." || reply.Note != "" {
		t.Errorf("told once: %d left, %q, %s", left, last, mustJSON(reply))
	}
	// What's on the web is looked up there, and where the chat is off the web it's right that it can't be.
	o.next(toolsSay("I can't look up the weather."), toolsSay("not asked for"))
	_, reply = send(chatReq{Message: "What's the weather?", Model: "tiny:4b", Here: true, ToolsOn: true, NoWeb: true})
	if _, _, left = o.got(); left != 1 || reply.Content != "I can't look up the weather." || len(reply.Rounds) != 0 {
		t.Errorf("off the web: %d left, %s", left, mustJSON(reply))
	}
	l := newOllamaLoop(EngineSpec{Ollama: &ollamaChatRun{}}, "What's the weather?", deskShortNames...)
	if got := l.cantLine("I don't have real-time information about the weather.", deskShortNames); got != cantMark+" things up on the web. Do that before you answer: call web_search with a few words of what they asked. If nothing turns up, say that you looked.]" {
		t.Errorf("on the web: %s", got)
	}
	// What it says it can't do, which nobody may have asked for, isn't done on its word.
	if got := l.cantLine("I'm unable to set reminders.", deskShortNames); !strings.HasPrefix(got, cantMark) || !strings.HasSuffix(got, `to set a reminder, call computer with do "remind". If that's what they asked for, call it now. If it isn't, answer them again.]`) {
		t.Errorf("a reminder nobody asked for: %s", got)
	}
	// A chat without its tools has its answer as it is.
	o.next(toolsSay("I don't have access to your files."), toolsSay("not asked for"))
	_, reply = send(chatReq{Message: "What's in my files?", Model: "tiny:4b", Here: true})
	if _, _, left = o.got(); left != 1 || reply.Content != "I don't have access to your files." || len(reply.Rounds) != 0 {
		t.Errorf("without tools: %d left, %s", left, mustJSON(reply))
	}
	_ = a
}

// A reply that says a file was changed when nothing was is asked to do it, once, and has a line under it when it says
// so still.
func TestAReplyThatSaysMoreThanWasDone(t *testing.T) {
	spec := EngineSpec{Name: "tiny:4b", Ollama: &ollamaChatRun{}}
	read, wrote := ToolCall{Name: "read_file", Args: json.RawMessage(`{"path": "letter.txt"}`)}, ToolCall{Name: "write_file", Args: json.RawMessage(`{"path": "a.txt"}`)}
	for words, want := range map[string]string{
		"I will now rename `letter.txt` to `letter-final.txt`.\n\nThe file has been renamed successfully.\nIt is now located at `letter-final.txt`.": "renamed",
		"I've renamed letter.txt to letter-final.txt.":                                              "renamed",
		"I have successfully deleted the folder.":                                                   "deleted",
		"Done! `todo.txt` was updated.":                                                             "updated",
		"I added \"buy stamps\" to your todo.txt file.":                                             "added",
		"The list is now saved in the file you named.":                                              "saved",
		"The corrected version has been saved to letter.txt.":                                       "saved",
		"I created a file called notes.md with three lines.":                                        "created",
		"The key is under the blue pot, as `notes.txt` says.":                                       "",
		"I've written a summary of the file: it's about bees.":                                      "",
		"I created a table from expenses.csv: groceries lead.":                                      "",
		"I added up the amounts in expenses.csv: 207.35.":                                           "",
		"I added the numbers in the file: 207.35 in all.":                                           "",
		"The file was created on 3 May 2026.":                                                       "",
		"The document was written by Sam.":                                                          "",
		"The file `recipe.txt` has been successfully deleted by replacing its content.":             "deleted",
		"`plan.txt` was last changed in May, and the file has been edited since then.":              "",
		"Should I say the file has been renamed?":                                                   "",
		"Your lease ends on 30 June 2027. I can rename the file if you like.":                       "",
		"I couldn't rename letter.txt: none of my tools can.":                                       "",
		"I wrote you a poem about a file clerk.":                                                    "",
		"I've created the page:\n```html\n<!doctype html><title>x</title>\n```\nSave it as a file.": "",
	} {
		l := newOllamaLoop(spec, "What does it say?")
		l.did(read)
		if got := l.claimsMore(words); got != want {
			t.Errorf("%q for %q", got, words)
		}
		bad := wrote
		bad.Error = true
		l.did(bad)
		if got := l.claimsMore(words); got != want {
			t.Errorf("after a write that went wrong: %q for %q", got, words)
		}
		if l.did(wrote); l.claimsMore(words) != "" {
			t.Errorf("after a change: %q", words)
		}
	}
	// Asked for a change, and having looked at the person's files, it's held to looser words.
	for _, c := range [][3]string{
		{"Tick off milk and eggs on my shopping list.", "I've found your shopping list and updated it. Here's what I did:", "updated"},
		{"Tick off milk and eggs on my shopping list.", "I located your list at `~/Documents/Home/shopping.md` and ticked off both milk and eggs.", "ticked"},
		{"Fix the typos in my letter", "The three typos are now corrected.", "corrected"},
		{"Put what I need for the soup on my shopping list.", "I've added the ingredients for the lentil soup to your shopping list: 200g red lentils, 1 onion.", "added"},
		{"Add stamps to my list", "I've added stamps to your list. Here it is:\n\n```\nmilk\nstamps\n```", "added"},
		{"Add stamps to my list", "Here's how it would look:\n\n```\nI added stamps\n```\nShall I save it?", ""},
		{"Add stamps to my list", "Your list already has stamps on it.", ""},
		{"Add stamps to my list", "I couldn't find a list, so nothing was added.", ""},
		{"Add stamps to my list", "I'll have it added once you say which list you mean.", ""},
		{"What's on my shopping list?", "Milk and eggs. I've ticked them off in my head.", ""},
	} {
		l := newOllamaLoop(spec, c[0])
		if got := l.claimsMore(c[1]); got != "" {
			t.Errorf("with nothing looked at: %q for %q", got, c[1])
		}
		l.did(read)
		if got := l.claimsMore(c[1]); got != c[2] {
			t.Errorf("%q for %q", got, c[1])
		}
	}
	// A script writes files into runs/, but it moves nothing in the folder: it has a copy.
	l := newOllamaLoop(spec, "")
	l.did(ToolCall{Name: "run_script", Args: json.RawMessage(`{"code": "1"}`)})
	if l.claimsMore("I've saved the chart as chart.png.") != "" || l.claimsMore("The file has been renamed to b.txt.") != "renamed" {
		t.Error("what a script can have done")
	}
	for _, c := range []struct{ asked, verb, want string }{
		{"Rename letter.txt to b.txt", "renamed", ". Call organize_files now, and answer once its result says it's done.]"},
		{"Fix the typos in letter.txt", "corrected", ". Don't write it out in your reply: call edit_file on `letter.txt` now (or write_file for all of it), and answer once its result says it's done.]"},
		{"What does the letter say?", "updated", "If they didn't, answer them again, without saying that something was changed.]"},
	} {
		l = newOllamaLoop(spec, c.asked)
		l.did(read)
		if got := l.claimLine(c.verb, deskShortNames); !strings.HasPrefix(got, claimMark) || !strings.HasSuffix(got, c.want) {
			t.Errorf("%s: %s", c.asked, got)
		}
	}

	// Once the person said no, it isn't sent to ask again.
	l = newOllamaLoop(spec, "Rename ~/a.txt to b.txt", deskShortNames...)
	l.did(ToolCall{Name: "organize_files", Args: json.RawMessage(`{}`), Error: true, Result: errSaidNo.Error(), Shown: "Didn't change 1 thing: you said no"})
	if got := l.claimLine(l.claimsMore("The file has been renamed."), deskShortNames); !strings.HasPrefix(got, claimMark+": the person said no") || strings.Contains(got, "organize_files") {
		t.Errorf("after a no: %s", got)
	}

	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"list.md": "- [ ] milk\n", "letter.txt": "Dear Mr Lane,\n"})
	ask := chatReq{Message: "Tick off milk on my list.", Model: "tiny:4b", Here: true, ToolsOn: true, Folder: folder}
	o.next(callsTool("read_file", `{"path": "list.md"}`), toolsSay("I found your list and ticked off milk."),
		callsTool("edit_file", `{"path": "list.md", "old_string": "- [ ] milk", "new_string": "- [x] milk"}`), toolsSay("Milk is ticked off now."))
	sess, reply := send(ask)
	reqs, _, left := o.got()
	if left != 0 || reply.Content != "Milk is ticked off now." || reply.Note != "" || len(reply.Rounds) != 3 || reply.Rounds[1].Text != "I found your list and ticked off milk." {
		t.Fatalf("%d left: %s", left, mustJSON(reply))
	}
	m := msgsOf(reqs[2])
	if last, _ := m[len(m)-1]["content"].(string); m[len(m)-1]["role"] != "user" || !strings.HasPrefix(last, claimMark) || !strings.Contains(last, "call edit_file on `list.md` now") || strings.Contains(mustJSON(m), "ticked off milk") {
		t.Errorf("how it was asked: %s", mustJSON(m[len(m)-2:]))
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "list.md")); string(b) != "- [x] milk\n" {
		t.Errorf("the list: %q", b)
	}
	// It says so again: the person is told, and it isn't asked a third time.
	ask.Message = "Rename letter.txt to letter-final.txt"
	o.next(callsTool("read_file", `{"path": "letter.txt"}`), toolsSay("The file has been renamed to letter-final.txt."), toolsSay("The file has been renamed."), toolsSay("not asked for"))
	_, reply = send(ask)
	reqs, _, left = o.got()
	m = msgsOf(reqs[2])
	last, _ := m[len(m)-1]["content"].(string)
	moves := slices.Contains(a.ollamaKit(a.deskCanView(), false, true).list(), "organize_files")
	if left != 1 || reply.Note != "Nothing on this computer was changed in this reply, whatever tiny:4b says of it." || strings.Contains(last, "none of your tools can move") == moves {
		t.Errorf("%d left, the note %q, asked %q", left, reply.Note, last)
	}
	ask.Message = "Make todo.txt"
	o.next(callsTool("write_file", `{"path": "todo.txt", "content": "call mum"}`), toolsSay("I created a file called todo.txt."))
	if _, reply = send(ask); reply.Note != "" || len(reply.Rounds) != 1 {
		t.Errorf("one that did: %s", mustJSON(reply))
	}
	_ = sess
}

// Asked for something to be done on this computer, a reply that answers without a call, or says it's done when it isn't,
// is asked to do it. One that asks the person something isn't.
func TestAReplyThatAnswersBeforeDoingIt(t *testing.T) {
	spec := EngineSpec{Name: "tiny:4b", Ollama: &ollamaChatRun{}}
	loop := func(asked string) *ollamaLoop { return newOllamaLoop(spec, asked, deskShortNames...) }
	for _, c := range []struct {
		asked, words string
		soon         bool
		claims       string // once a call went wrong
	}{
		{"Remind me to call Sam at 17:30", "I will remind you to call Sam at 17:30. This reminder has been set successfully.", true, claimedDone},
		{"Remind me to call Sam at 17:30", "Sure! I'll remind you at 17:30.", true, claimedDone},
		{"Remind me to call Sam at 17:30", "At what time on which day?", false, ""},
		{"Remind me to call Sam at 17:30", "I couldn't set the reminder: it needs a time.", true, ""},
		{"Open the calculator", "The calculator is open now.", true, claimedDone},
		{"How much space is left on this computer?", "You have 120 GB free of 500 GB.", true, ""},
		{"Run the tests in my project", "All tests passed.", true, claimedDone},
		{"Zip up my photos", "I've zipped the photos into photos.zip.", true, claimedDone},
		{"What did I just copy?", "You copied a recipe for soup.", true, ""},
		{"What's on my desktop?", "There are three files. They were created in May.", true, ""},
		{"Hi", "The calculator is open now.", false, ""},
		{"Write a poem about my desktop computer", "It was set on oak.", false, ""},
	} {
		l := loop(c.asked)
		if got := l.tooSoon(c.words); got != c.soon {
			t.Errorf("%s: %q too soon: %v", c.asked, c.words, got)
		}
		l.did(ToolCall{Name: "computer", Args: json.RawMessage(`{"do": "remind"}`), Error: true})
		if got := l.claimsMore(c.words); got != c.claims || l.tooSoon(c.words) {
			t.Errorf("%s: %q claims %q", c.asked, c.words, got)
		}
		l.did(ToolCall{Name: "computer", Args: json.RawMessage(`{"do": "remind", "what": "x"}`)})
		if got := l.claimsMore(c.words); got != "" {
			t.Errorf("done, and still: %q", got)
		}
	}
	if (*ollamaLoop)(nil).tooSoon("The calculator is open now.") {
		t.Error("an engine was asked")
	}

	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"letter.txt": "Dear Mr Lane,\n"})
	ask := chatReq{Message: "Rename letter.txt to b.txt", Model: "tiny:4b", Here: true, ToolsOn: true, Folder: folder}
	o.next(toolsSay("Sure, it's called b.txt from now on."), callsTool("organize_files", `{"changes": [{"do": "rename", "path": "letter.txt", "to": "b.txt"}]}`), toolsSay("It's b.txt now."))
	_, reply := send(ask)
	reqs, _, left := o.got()
	if _, err := os.Stat(filepath.Join(folder, "b.txt")); err != nil || left != 0 || reply.Content != "It's b.txt now." || reply.Note != "" || len(reply.Rounds) != 2 {
		t.Fatalf("%d left, %v: %s", left, err, mustJSON(reply))
	}
	m := msgsOf(reqs[1])
	if last, _ := m[len(m)-1]["content"].(string); m[len(m)-1]["role"] != "user" || last != undoneMark+": you haven't called what does it. Now call organize_files, and answer from what it gives."+yesFirst("organize_files")+"]" || strings.Contains(mustJSON(m), "from now on") {
		t.Errorf("how it was asked: %s", mustJSON(m[len(m)-2:]))
	}
	// It says so and does nothing, twice: the person is told.
	ask.Message = "Open the calculator"
	o.next(toolsSay("The calculator is open now."), toolsSay("The calculator is open now."), toolsSay("The calculator is open now."), toolsSay("not asked for"))
	_, reply = send(ask)
	if _, _, left = o.got(); left != 1 || reply.Note != "That wasn't done in this reply, whatever tiny:4b says of it." || len(reply.Rounds) != 2 {
		t.Errorf("%d left: %s", left, mustJSON(reply))
	}
	_ = a
}

// What small models leave out is put right where it's safe to: a line added to a file starts on its own line, and a
// table's result has a script open the file for its sums.
func TestWhatSmallModelsLeaveOut(t *testing.T) {
	for _, c := range [][3]string{
		{"a\nb", "c", "\nc"}, {"a\nb\n", "c", "c"}, {"a", "\nc", "\nc"}, {"a\r\nb", "c", "\r\nc"}, {"", "c", "c"}, {"a", "", ""},
	} {
		if got := onItsOwnLine([]byte(c[0]), c[1]); got != c[2] {
			t.Errorf("%q after %q goes as %q", c[1], c[0], got)
		}
	}
	b := newDeskBench(t)
	b.put("Documents/Chimera/My chat/todo.txt", "call mum\nbook the dentist")
	if res, _, bad, _ := b.call("write_file", `{"path": "todo.txt", "mode": "append", "content": "buy stamps"}`); bad || b.read("Documents/Chimera/My chat/todo.txt") != "call mum\nbook the dentist\nbuy stamps" || !strings.Contains(res, "it's 3 lines now") {
		t.Errorf("a line added: %q, %s", b.read("Documents/Chimera/My chat/todo.txt"), res)
	}
	// All of the file again, with something more, isn't there twice.
	if res, _, bad, _ := b.call("write_file", `{"path": "todo.txt", "mode": "append", "content": "call mum\nbook the dentist\nbuy stamps\nwalk the dog\n"}`); bad || b.read("Documents/Chimera/My chat/todo.txt") != "call mum\nbook the dentist\nbuy stamps\nwalk the dog\n" || !strings.HasPrefix(res, "Replaced `todo.txt`: it was 3 lines, it's 4 lines now") {
		t.Errorf("the whole file again: %q, %s", b.read("Documents/Chimera/My chat/todo.txt"), res)
	}
	if givesAllOfIt([]byte("milk"), "milk\neggs") || givesAllOfIt([]byte("a\nb"), "a\nbc") || !givesAllOfIt([]byte("a\r\nb\r\n"), "a\nb\nc") {
		t.Error("what counts as all of a file")
	}
	if res, _, bad, _ := b.call("edit_file", `{"path": "todo.txt", "old_string": "", "new_string": "buy bread"}`); !bad || !strings.Contains(res, "call write_file with mode append and only what's new") {
		t.Errorf("nothing to find: %s", res)
	}
	b.ts.set = toolSetSite // as it always was
	b.put("Documents/Chimera/My chat/old.txt", "a")
	if b.call("write_file", `{"path": "old.txt", "mode": "append", "content": "b"}`); b.read("Documents/Chimera/My chat/old.txt") != "ab" {
		t.Errorf("in an older chat: %q", b.read("Documents/Chimera/My chat/old.txt"))
	}
	b.ts.set = toolSetDesk

	// The home folder's folders are named however it's listed, with how to find a file in them.
	b.answer = "chat"
	if res, _, _, _ := b.call("list_files", `{"path": "~", "recursive": true}`); !strings.Contains(res, "- `~/Downloads/` (folder)\n") || !strings.Contains(res, `call list_files with path "~" and name a word of the file's name`) {
		t.Errorf("the home folder, all the way down: %s", res)
	}

	table := "date,what,amount\n2026-11-02,groceries,41.35\n2026-11-03,bus,2.80\n2026-11-05,groceries,18.90\n"
	b.put("Documents/Chimera/My chat/spent.csv", table)
	b.put("Downloads/spent.csv", table)
	count := `have run_script open "spent.csv" itself`
	if res, _, _, _ := b.call("read_file", `{"path": "spent.csv"}`); strings.Contains(res, count) {
		t.Errorf("an engine was told: %s", res)
	}
	b.ts.inOllama = true
	if res, _, _, _ := b.call("read_file", `{"path": "spent.csv"}`); !strings.Contains(res, count) {
		t.Errorf("a table: %s", res)
	}
	for _, p := range []string{"~/Downloads/spent.csv", "todo.txt"} { // a script can't open one, and the other is no table
		if res, _, _, _ := b.call("read_file", `{"path": "`+p+`"}`); strings.Contains(res, "run_script") {
			t.Errorf("%s: %s", p, res)
		}
	}
}

// An edit whose lines have other spaces in front than the file's is made with the file's, and a small model is shown
// how what it changed reads now.
func TestAnEditWithOtherSpacesInFront(t *testing.T) {
	list := "# Shopping\n\n- [ ] milk\n- [ ] eggs\n- [ ] bread\n"
	for _, c := range []struct{ text, find, put, want string }{
		{list, " - [ ] milk\n - [ ] eggs", " - [x] milk\n - [x] eggs", "# Shopping\n\n- [x] milk\n- [x] eggs\n- [ ] bread\n"},
		{list, "\n  - [ ] eggs\n", "  - [x] eggs\n  - [ ] tea\n", "# Shopping\n\n- [ ] milk\n- [x] eggs\n- [ ] tea\n- [ ] bread\n"},
		{"def f():\n    if x:\n        go()\n    return\n", "if x:\n    go()", "if x and y:\n    go()\n    stop()", "def f():\n    if x and y:\n        go()\n        stop()\n    return\n"},
		{"a\r\n  b\r\nc", "b", "d\ne", "a\r\n  d\r\n  e\r\nc"},
		{"- a\n- b\n  - a\n", " - a", " - c", ""},    // twice
		{list, " - [ ] jam", " - [x] jam", ""},       // not there
		{list, "  \n - [ ] milk", " - [x] milk", ""}, // begins with an empty line
	} {
		s, put, ok := indentSpan(c.text, c.find, c.put)
		if ok != (c.want != "") {
			t.Errorf("%q in %q: %v", c.find, c.text, ok)
		} else if ok && c.text[:s[0]]+put+c.text[s[1]:] != c.want {
			t.Errorf("%q in %q gave %q", c.find, c.text, c.text[:s[0]]+put+c.text[s[1]:])
		}
	}
	b := newDeskBench(t)
	b.put("Documents/Chimera/My chat/shopping.md", list)
	change := `{"path": "shopping.md", "old_string": " - [ ] milk\n - [ ] eggs", "new_string": " - [x] milk\n - [ ] eggs"}`
	if res, _, bad, _ := b.call("edit_file", change); !bad || !strings.Contains(res, "old_string isn't in `shopping.md`") {
		t.Fatalf("an engine's: %s", res)
	}
	b.ts.inOllama = true
	res, _, bad, _ := b.call("edit_file", change)
	if bad || b.read("Documents/Chimera/My chat/shopping.md") != strings.Replace(list, "[ ] milk", "[x] milk", 1) || !strings.HasSuffix(res, "\nLines 1 to 5 read now:\n```\n# Shopping\n\n- [x] milk\n- [ ] eggs\n- [ ] bread\n```") {
		t.Errorf("a small model's: %s\n%q", res, b.read("Documents/Chimera/My chat/shopping.md"))
	}
	if got := readsNow(strings.Repeat("a line\n", 40), 2, 30); got != "" {
		t.Errorf("a long change is shown: %s", got)
	}
}

// A call Ollama can't read ends no reply: it's asked for again, twice at most, and then the reply says so in words.
func TestACallOllamaCantReadIsAskedForAgain(t *testing.T) {
	for words, want := range map[string]bool{
		"invalid arguments in call to tool \"search_files\": invalid character '\\\\' looking for beginning of value\nrepair failed to produce valid JSON arguments": true,
		"error parsing tool call: raw='{\"path\": \"a', err=unexpected end of JSON input":                                                                            true,
		"failed to parse tool call":         true,
		"model requires more system memory": false,
		"this model doesn't support tools":  false,
		"parsing the request failed":        false,
	} {
		if got := saysBadCall(words); got != want {
			t.Errorf("%v for %q", got, words)
		}
	}
	unread := toolsReply{status: 500, err: `invalid arguments in call to tool "search_files": invalid character 'x' looking for beginning of value`}
	halfway := toolsReply{lines: []map[string]any{{"message": map[string]any{"role": "assistant", "content": "Let me look."}, "done": false}, {"error": "error parsing tool call: raw='{', err=unexpected end of JSON input"}}}
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"notes.md": "Insurance renews on 14 February.\n"})
	ask := chatReq{Message: "When does my insurance renew?", Model: "tiny:4b", Here: true, ToolsOn: true, Folder: folder}
	o.next(unread, halfway, callsTool("search_files", `{"text": "insurance"}`), toolsSay("On 14 February."))
	_, reply := send(ask)
	reqs, _, left := o.got()
	if left != 0 || reply.Content != "On 14 February." || reply.Status != "" || reply.Error != "" || len(reply.Rounds) != 3 || !strings.HasPrefix(reply.Rounds[0].PickUp, badCallMark) || reply.Rounds[1].Text != "Let me look." {
		t.Fatalf("%d left: %s", left, mustJSON(reply))
	}
	m := msgsOf(reqs[1])
	if last, _ := m[len(m)-1]["content"].(string); m[len(m)-1]["role"] != "user" || last != badCallLine() {
		t.Errorf("how it was asked for: %s", mustJSON(m[len(m)-1]))
	}
	o.next(unread, unread, unread, toolsSay("not asked for"))
	_, reply = send(ask)
	if _, _, left = o.got(); left != 1 || reply.Error != "tiny:4b wrote a call to one of its tools that couldn't be read. Write again, or pick another model." {
		t.Errorf("%d left: %s", left, mustJSON(reply))
	}
}

// Each line of Chimera's that a reply can be asked with has words of its own on the page (roundHTML), found by how the
// line begins.
func TestThePageKnowsWhatItWasTold(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("web", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, mark := range []string{lastWordMark, lastWordMark + ": it has written", lastWordMark + ": you've worked at it for two hours", fullMark, emptyMark, badCallMark, cantMark, undoneMark, claimMark, lostMark, againMark, factsLineMark, factsLeftMark} {
		if !strings.Contains(string(page), `startsWith("`+mark+`")`) {
			t.Errorf("the page has no words for %q", mark)
		}
	}
	l := newOllamaLoop(EngineSpec{Ollama: &ollamaChatRun{}}, "Open the calculator", deskShortNames...)
	for mark, line := range map[string]string{emptyMark: emptyLine(deskShortNames), badCallMark: badCallLine(), cantMark: l.cantLine("I can't open apps.", deskShortNames), undoneMark: l.undoneLine(), claimMark: l.claimLine("renamed", deskShortNames), lostMark: lostLine("", deskShortNames, 9000), againMark: againLine} {
		if !strings.HasPrefix(line, mark) || !strings.HasSuffix(line, "]") {
			t.Errorf("%q begins %q", mark, line)
		}
	}
}

// A look at what changes by itself may be made again, a reminder or a message isn't made twice.
func TestWhatMayBeCalledAgain(t *testing.T) {
	for args, want := range map[string]int{`{"do": "paste"}`: 3, `{"do": "clipboard"}`: 3, `{"do": "running"}`: 3, `{"do": "info"}`: 3, `{"do": "screenshot"}`: 3, `{"do": "remind", "what": "call Sam", "at": "17:30"}`: 1, `{"do": "notify", "what": "Done"}`: 1, `{"do": "open", "what": "Safari"}`: 1, `{"do": "copy", "what": "x"}`: 1} {
		l := newOllamaLoop(EngineSpec{Ollama: &ollamaChatRun{}}, "")
		c, times := engineCall{name: "computer", args: json.RawMessage(args)}, 0
		for ; times < 5; times++ {
			if _, same := l.again(c); same {
				break
			}
			l.did(ToolCall{Name: c.name, Args: c.args})
		}
		if times != want {
			t.Errorf("%s was called %d times", args, times)
		}
		if looks := want == 3; (l.made == 0) != looks || (l.saw > 0) != looks {
			t.Errorf("%s counts as a change %d times, as a look %d times", args, l.made, l.saw)
		}
	}
	l := newOllamaLoop(EngineSpec{Ollama: &ollamaChatRun{}}, "")
	run := engineCall{name: "run_command", args: json.RawMessage(`{"command": "npm test"}`)}
	for range 3 {
		if _, same := l.again(run); same {
			t.Error("a command wasn't run again")
		}
		l.did(ToolCall{Name: run.name, Args: run.args, Error: true})
	}
	if _, same := l.again(run); !same {
		t.Error("the same command a fourth time, with nothing changed")
	}
	// What gives something else each time may be made again as well, and what's done to a file as often as the person
	// says, and not once more.
	const line = `{"path": "todo.txt", "content": "call Sam", "mode": "append"}`
	for _, c := range []struct {
		asked, name, args string
		call              ToolCall
		want              int
	}{
		{"Run dice.py", "run_script", `{"path": "dice.py"}`, ToolCall{}, 3},
		{"Run dice.py five times", "run_script", `{"path": "dice.py"}`, ToolCall{}, 5},
		{"Run dice.py five times", "run_script", `{"path": "dice.py"}`, ToolCall{Error: true}, 1}, // it went wrong
		{"Run npm test 4 times", "run_command", `{"command": "npm test"}`, ToolCall{}, 4},
		{"Add call Sam to todo.txt", "write_file", line, ToolCall{}, 1},
		{"Add the line call Sam to todo.txt twice", "write_file", line, ToolCall{}, 2},
		{"Add the line call Sam to todo.txt 3 times", "write_file", line, ToolCall{}, 3},
		{"Add call Sam twice a week to todo.txt", "write_file", line, ToolCall{}, 1},
		{"Add call Sam to todo.txt, but don't add it twice", "write_file", line, ToolCall{}, 1},
		{`Add "she asked him three times" to todo.txt`, "write_file", line, ToolCall{}, 1},
		{"Make two copies of plan.txt", "organize_files", `{"changes": [{"do": "copy", "path": "plan.txt", "to": "copy.txt"}]}`, ToolCall{}, 2},
		{"Remind me twice to call Sam", "computer", `{"do": "remind", "what": "call Sam", "at": "17:30"}`, ToolCall{}, 1},
		{"Make me a song about rain", "chimeradaw", `{"do": "make", "about": "rain"}`, ToolCall{anew: true}, 3},
		{"Make five short songs about rain", "chimeradaw", `{"do": "make", "about": "rain"}`, ToolCall{anew: true}, 5},
		{"Print the lease", "chimeralink", `{"do": "send", "files": ["lease.pdf"]}`, ToolCall{}, 1},
		{"Read notes.txt three times", "read_file", `{"path": "notes.txt"}`, ToolCall{}, 1},
	} {
		l, times := newOllamaLoop(EngineSpec{Ollama: &ollamaChatRun{}}, c.asked), 0
		var no ToolCall
		for ; times < 9; times++ {
			call, same := l.again(engineCall{name: c.name, args: json.RawMessage(c.args)})
			if no = call; same {
				break
			}
			c.call.Name, c.call.Args = c.name, json.RawMessage(c.args)
			l.did(c.call)
		}
		if times != c.want {
			t.Errorf("%s: %s was run %d times, not %d", c.asked, c.name, times, c.want)
		}
		done := strings.Contains(no.Result, "and it's done: what it gave is above.")
		if done != (changesThings(c.name, json.RawMessage(c.args)) && !c.call.Error) {
			t.Errorf("%s: %s", c.asked, no.Result)
		}
	}
}

// A file that something else writes to is read again, and one that's as it was isn't.
func TestAFileThatChangedIsReadAgain(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"build.log": "compiling 10%\n"})
	read, list := callsTool("read_file", `{"path": "build.log"}`), callsTool("list_files", `{}`)
	once := read
	once.then = func(map[string]any) { // the build goes on meanwhile
		for name, words := range map[string]string{"build.log": "compiling 10%\nDONE: 0 errors\n", "app.bin": "x"} {
			if err := os.WriteFile(filepath.Join(folder, name), []byte(words), 0o644); err != nil {
				t.Error(err)
			}
		}
	}
	o.next(read, read, list, list, once, list, toolsSay("It's done, with no errors."))
	_, reply := send(chatReq{Message: "Read build.log until it says DONE", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	var got []string
	for _, r := range reply.Rounds {
		for _, c := range r.Calls {
			got = append(got, fmt.Sprint(c.Name, " ", !c.Error, " ", strings.Contains(c.Result, "DONE") || strings.Contains(c.Result, "app.bin")))
		}
	}
	if s := strings.Join(got, ", "); s != "read_file true false, read_file false false, list_files true false, list_files false false, read_file true true, list_files true true" {
		t.Errorf("%s: %s", s, mustJSON(reply))
	}
	// Its own line in the file isn't such a change: it's added once, and twice when that's what they asked for.
	for said, want := range map[string]string{"Add milk to build.log": "compiling 10%\nmilk\n", "Add milk to build.log twice": "compiling 10%\nmilk\nmilk\n"} {
		folder, add := chatFolderWith(t, map[string]string{"build.log": "compiling 10%\n"}), callsTool("write_file", `{"path": "build.log", "content": "milk\n", "mode": "append"}`)
		o.next(read, add, add, toolsSay("Milk is on it."))
		send(chatReq{Message: said, Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
		if b, _ := os.ReadFile(filepath.Join(folder, "build.log")); string(b) != want {
			t.Errorf("%s: %q", said, b)
		}
	}
}
