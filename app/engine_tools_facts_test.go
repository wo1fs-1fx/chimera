package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Set 18's tools are set 17's. What's said of two of them, and the note, are its own, and the short note is no longer than
// the one before. Chats begin with these very bytes from the version on that has it, and those that began with set 17 go on
// with what they had.
func TestToolSetEighteen(t *testing.T) {
	if toolSetVersion != toolSetFacts || newChatSet != toolSetFacts {
		t.Fatal("new chats don't get set 18")
	}
	region := paperRegion
	defer func() { paperRegion = region }()
	paperRegion = func() string { return "US" }
	s := EngineSpec{Name: "Fake Flash"}
	note := func(set int, sees, short bool, names ...string) string {
		return s.noteFor(toolKit{set: set, sees: sees, short: short, names: names}, true, "FACTS", []string{"- platformer: a game"}, "NOTES")
	}
	for name, k := range map[string]toolKit{"full": {}, "seeing": {sees: true}, "short": {short: true}} {
		was, is := k, k
		was.set, is.set = toolSetReach, toolSetFacts
		if !slices.Equal(was.list(), is.list()) {
			t.Errorf("%s: its tools are %v", name, is.list())
		}
		var a, b []deskDef
		if json.Unmarshal(was.defs(), &a) != nil || json.Unmarshal(is.defs(), &b) != nil || len(a) != len(b) || len(b) != len(is.list()) {
			t.Fatalf("%s: %d definitions, %d before", name, len(b), len(a))
		}
		var others []string
		for i := range a {
			if mustJSON(a[i]) != mustJSON(b[i]) {
				others = append(others, b[i].Function.Name)
			}
		}
		if want := map[bool]string{true: "web_search look_up", false: "web_search"}[k.short]; strings.Join(others, " ") != want {
			t.Errorf("%s: what's said of %v is another", name, others)
		}
	}
	for name, c := range map[string][2]string{
		// what a chat on set 17 goes on with
		"17: definitions":        {string((toolKit{set: toolSetReach}).defs()), "2833f254664c6ee8e54541a036bd2d7553df9cf51fce97d07d81d3a78496c304"},
		"17: seeing definitions": {string((toolKit{set: toolSetReach, sees: true}).defs()), "7cbbfe8e12d60ab5c97ec107daf259cec4582151584915bbebf6c67bb47ad7e1"},
		"17: short definitions":  {string((toolKit{set: toolSetReach, short: true}).defs()), "768332765aacddfb975651a769173cb5c844db27eb97a9d282e6e29d260fa6db"},
		"17: note":               {note(toolSetReach, false, false), "027e4ede595ffbb0fd7541ba138e63c63afc4c4310804a3fb2270570452c57a5"},
		"17: seeing note":        {note(toolSetReach, true, false), "4343ce8e0ef18a1253f247bc677411b1faf263dcd38b19c84d9d512019bd1928"},
		"17: short note":         {note(toolSetReach, false, true), "a7d83897701d5163c1f367d1e897bc94763bd2fd5cfbf45c6975978d4d04decc"},
		"17: short, a few tools": {note(toolSetReach, false, true, "list_files", "read_file", "write_file", "check_page", "web_search"), "63128a11704e5f52a29464cd18aa0d455f092e4c0e7b8af2d59e18af419ceea3"},
		"18: definitions":        {string((toolKit{set: toolSetFacts}).defs()), "d6736c6ea82031dcc444bf32cde71d12a852a0a3c138e54974ed822c04039d96"},
		"18: seeing definitions": {string((toolKit{set: toolSetFacts, sees: true}).defs()), "72277bde980b96b42f95461558e9cadc16cb8002b1aeb9d747328b8de528e0c4"},
		"18: short definitions":  {string((toolKit{set: toolSetFacts, short: true}).defs()), "d06c016f62b6cd1bf4583964c7478bd40d7c0a56d2e001e0a6e1758cb5ad7079"},
		"18: note":               {note(toolSetFacts, false, false), "b115032f006c49e51c093bb6b22eef69f296d740e3ddc49f1dda051a49705bfa"},
		"18: seeing note":        {note(toolSetFacts, true, false), "7cf455a3a9d96b4cc832d37f9bf2d818b126d49c706b20075c5f3d0a32832122"},
		"18: short note":         {note(toolSetFacts, false, true), "f14d985e6652a2829acac846f2c36c562719db2d780bd09f5c83cb62a735cbd9"},
		"18: short, few tools":   {note(toolSetFacts, false, true, "list_files", "read_file", "write_file", "check_page", "web_search"), "65489f5ca9e628eaa5893f8f41f702ce2c2d93562b89d50206ec690317d97390"},
	} {
		if sha(c[0]) != c[1] {
			t.Errorf("%s changed: %s", name, sha(c[0]))
		}
	}

	// The short note: one way for a page, facts first, and no longer than it was, whatever tools the chat has.
	all := (toolKit{set: toolSetFacts, short: true}).list()
	for _, names := range [][]string{all, {"list_files", "read_file", "write_file", "web_search", "look_up", "read_url"}, {"list_files", "write_file", "check_page"}} {
		was, is := note(toolSetReach, false, true, names...), note(toolSetFacts, false, true, names...)
		if len(is) > len(was) {
			t.Errorf("with %d tools the note has %d characters, %d before", len(names), len(is), len(was))
		}
		if strings.Contains(is, "```html") || !strings.Contains(is, "goes whole into one .html file with write_file") || !strings.Contains(is, "never write its code in your reply") ||
			strings.Contains(is, "check_page") != slices.Contains(names, "check_page") || strings.Contains(is, "make_assets") != slices.Contains(names, "make_assets") {
			t.Errorf("a page, with %d tools:\n%s", len(names), is)
		}
		if web := slices.Contains(names, "web_search"); strings.Contains(is, "first call look_up or web_search, then think") != web || strings.Contains(is, "web_search") != web {
			t.Errorf("facts, with %d tools:\n%s", len(names), is)
		}
	}
	for _, sees := range []bool{false, true} {
		n := note(toolSetFacts, sees, false)
		if toolSetOfNote(n) != toolSetFacts || noteSees(n) != sees || toolSetOfNote(note(toolSetReach, sees, false)) != toolSetReach {
			t.Errorf("seeing %v: its note reads as set %d", sees, toolSetOfNote(n))
		}
		if strings.Contains(n, "An HTML page (or an SVG) in a code block can be shown") || !strings.Contains(n, "so its code never goes in the reply as well") {
			t.Errorf("seeing %v: the full note has two ways for a page", sees)
		}
		var st ChatStart // Chimera 1.2.0 has saved the chat since, and dropped what it doesn't know
		b, _ := json.Marshal(map[string]any{"note": n, "tools": toolSetSite})
		if err := json.Unmarshal(b, &st); err != nil || st.Tools != toolSetFacts || st.Short {
			t.Errorf("saved by 1.2.0: set %d, short %v, %v", st.Tools, st.Short, err)
		}
	}
}

// Asked for a page, a model in Ollama writes it as a file and says a few words. The result says that the chat shows it, once
// a reply, and the chat does: under the reply, by itself. Until set 17 the note had the page written in the reply, and one
// did both: 277 lines as a file, and all of them once more.
func TestAPageIsAFileAndTheChatShowsIt(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	page := func(name string) string {
		return mustJSON(map[string]string{"path": name, "content": "<!doctype html>\n<title>Tips</title>\n<h1>Tips</h1>\n"})
	}
	o.next(callsTool("write_file", page("tips.html")), callsTool("write_file", page("more/about.html"), "write_file", `{"path":"notes.txt","content":"x"}`), toolsSay("A tip calculator."))
	sess, reply := send(chatReq{Message: "Make a page with a tip calculator.", Model: "tiny:4b", Here: true, ToolsOn: true})
	reqs, _, _ := o.got()
	if n := msgsOf(reqs[0])[0]["content"].(string); strings.Contains(n, "```html") || !strings.Contains(n, "goes whole into one .html file with write_file") {
		t.Errorf("it's told:\n%s", n)
	}
	const shows = " The chat shows this page under your reply by itself, so its code doesn't go in your reply."
	first, second, third := reply.Rounds[0].Calls[0], reply.Rounds[1].Calls[0], reply.Rounds[1].Calls[1]
	if want := "Wrote `tips.html` in this chat's folder: a new file, 3 lines (50 bytes)." + shows + " This chat had no folder, so Chimera made one, and everything you write by its name alone goes there: `" + tellPath(sess.Folder) + "`."; first.Error || first.Result != want {
		t.Errorf("the page: %q\nwant %q", first.Result, want)
	}
	if strings.Contains(second.Result, shows) || strings.Contains(third.Result, "shows") {
		t.Errorf("said again: %q, %q", second.Result, third.Result)
	}
	one := sess.Messages[len(sess.Messages)-1]
	one.Rounds = one.Rounds[:1]
	pageAgrees(t, "web_file_page_test.js", map[string]any{"messages": []SessionMessage{sess.Messages[0], one}, "page": "tips.html"})

	// A skill's template goes the same way, and a chat from before is told as its note has it.
	if got := (&toolSet{short: true, set: toolSetFacts}).planLine(); !strings.HasSuffix(got, "into one .html file with write_file.") {
		t.Errorf("a skill, now: %s", got)
	}
	if got := (&toolSet{short: true, set: toolSetReach}).planLine(); !strings.HasSuffix(got, "in your reply, in one ```html block.") {
		t.Errorf("a skill, in a chat from before: %s", got)
	}
}

// In what a tool says, a path stands in backticks and ends its part of the sentence. "Chimera made one for it, /…/make a
// page, where its pages run from" was read as a folder named "make a page, where its pages run from", and the model looked
// through the whole home folder for it.
func TestAPathEndsWhereItEnds(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	folder := filepath.Join(chatFolderWith(t, map[string]string{"make a page, now/plan.txt": "one\ntwo\n", "make a page, now/old name, too.txt": "x", "make a page, now/b.txt": "y"}), "make a page, now")
	o.next(callsTool("list_files", `{}`, "write_file", `{"path":"plan.txt","content":"three\n","mode":"replace"}`, "edit_file", `{"path":"plan.txt","old_string":"three","new_string":"four"}`,
		"organize_files", `{"changes":[{"do":"move","path":"*.txt","to":"kept, for later"}]}`), toolsSay("Done."))
	_, reply := send(chatReq{Message: "Tidy up.", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	for _, c := range reply.Rounds[0].Calls {
		if c.Error {
			t.Fatalf("%s: %s", c.Name, c.Result)
		}
		outside := ""
		for i, part := range strings.Split(c.Result, "`") {
			if i%2 == 0 {
				outside += part
			}
		}
		for _, bare := range []string{folder, tellPath(folder), a.dataDir, "write-history", "old name", "kept, for later"} {
			if strings.Contains(outside, bare) {
				t.Errorf("%s: %q stands outside of backticks: %s", c.Name, bare, c.Result)
			}
		}
	}
	if res := reply.Rounds[0].Calls[3].Result; !strings.Contains(res, "moved `old name, too.txt` to `kept, for later/old name, too.txt`") {
		t.Errorf("files that were moved: %s", res)
	}
}
