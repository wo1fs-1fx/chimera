package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// orchTells sends one line to the command the programs in orchestrator/ use, and reads what comes back into to.
func orchTells(t *testing.T, line any, to any) {
	t.Helper()
	in, _ := json.Marshal(line)
	var out bytes.Buffer
	if code := runOrchestratorCLI(context.Background(), bytes.NewReader(in), &out, ""); code != 0 || strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("it ended with %d: %s", code, out.String())
	}
	if err := json.Unmarshal(out.Bytes(), to); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
}

// The programs that measure and train get the app's own words, its own reading of a plan and its own checks.
func TestTheOrchestratorCommand(t *testing.T) {
	kept, files := filepath.Join("..", "orchestrator", "catalogue.json"), filepath.Join("..", "orchestrator", "files")
	var ask struct {
		Words, Room, Tries int
		Talk               []ChatMessage
	}
	orchTells(t, map[string]any{"do": "ask", "catalogue": kept, "request": " Sum it up.", "files": []string{"harbor-minutes.md"}, "folder": files, "before": "The person: Hi."}, &ask)
	if ask.Words != orchPromptVersion || ask.Room != orchPlanRoom || ask.Tries != orchPlanTries || len(ask.Talk) != 2 || ask.Talk[0].Content != orchRules() ||
		!strings.Contains(ask.Talk[1].Content, "\n\n# The chat before\nThe person: Hi.\n\n# The person's files\n- harbor-minutes.md: text, Markdown, ") || !strings.HasSuffix(ask.Talk[1].Content, "\n\n# The request\nSum it up.") {
		t.Errorf("the ask: %d words, %d messages, ending in %q", ask.Words, len(ask.Talk), capTail(ask.Talk[len(ask.Talk)-1].Content, 200))
	}
	for _, x := range []struct {
		said   string
		cut    bool
		pieces int
		plan   bool
		wrong  string // in what keeps it from working
		judged string // in what it lacks for the request
		again  int    // messages to go on with
	}{
		{said: "<think>so</think>" + orchExample, pieces: 2, plan: true, judged: "2 pieces, where 1 do at most"},
		{said: `Sure: {"pieces": [{"id": "a", "by": "job", "prompt": "x", "makes": "a.md"}]}`, pieces: 1, plan: true, wrong: "it has no checks", again: 4},
		{said: `{"pieces": [`, cut: true, wrong: "cut off", again: 4},
		{said: "I'd rather not.", wrong: "there's no plan in that", again: 4},
	} {
		var got orchPlanTold
		orchTells(t, map[string]any{"do": "plan", "catalogue": kept, "said": x.said, "cut": x.cut, "talk": ask.Talk, "expect": map[string]any{"most": 1, "uses": []string{"gives:picture"}}}, &got)
		if got.Pieces != x.pieces || (got.Plan != "") != x.plan || (len(got.Wrong) > 0) != (x.wrong != "") || !strings.Contains(strings.Join(got.Wrong, " "), x.wrong) || !strings.Contains(strings.Join(got.Judged, " "), x.judged) || len(got.Again) != x.again {
			t.Errorf("%s: %+v", shortLine(x.said, 60), got)
		}
	}
	type found struct {
		Right, Wrong bool
		Unknown      int
		Found        []orchVerdict
		Error        string
	}
	for _, x := range []struct {
		line           map[string]any
		right, wrong   bool
		unknown, found int
		says           string
	}{
		{map[string]any{"answer": "It's 12, all told.", "result": []orchCheck{{Kind: "has", Words: orchList{"12"}}}}, true, false, 0, 1, ""},
		{map[string]any{"folder": files, "gives": []string{"recipe.md", "none.md"}, "result": []orchCheck{{Kind: "has", File: "recipe.md", Words: orchList{"no such words"}}}}, false, true, 0, 2, ""},
		{map[string]any{"folder": files, "gives": []string{"lighthouse.png"}, "result": []orchCheck{{Kind: "look", Ask: "Is it a lighthouse?"}}}, false, false, 1, 1, ""},
		{map[string]any{"folder": files, "gives": []string{"recipe.md"}, "result": []orchCheck{{Kind: "sound"}}}, false, false, 0, 0, "the check sound is for"},
		{map[string]any{"folder": filepath.Join(files, "nowhere"), "result": []orchCheck{}}, false, false, 0, 0, "there's no folder"},
	} {
		x.line["do"] = "check"
		var got found
		orchTells(t, x.line, &got)
		if got.Right != x.right || got.Wrong != x.wrong || got.Unknown != x.unknown || len(got.Found) != x.found || !strings.Contains(got.Error, x.says) || (got.Error != "") != (x.says != "") {
			t.Errorf("%v: %+v", x.line, got)
		}
	}
	for line, want := range map[string]string{`{"do": "sing"}`: `no "sing"`, `{"do": "ask", "requst": "x"}`: "unknown field", `{"do": "ask"`: "EOF", `{"do": "ask", "catalogue": "none.json"}`: "none.json", `{"do": "run", "file": "none.json"}`: "none.json"} {
		var got found
		if orchTells(t, json.RawMessage(line+strings.Repeat("}", 1-strings.Count(line, "}"))), &got); !strings.Contains(got.Error, want) && want != "EOF" {
			t.Errorf("%s: %+v", line, got)
		}
	}
	var set struct {
		Requests int
		Canary   string
		Wrong    []string
	}
	if orchTells(t, map[string]any{"do": "requests", "file": filepath.Join("..", "orchestrator", "requests.json")}, &set); set.Requests != 35 || !strings.HasPrefix(set.Canary, "CHIMERA-ORCHESTRATOR-") || len(set.Wrong) > 0 {
		t.Errorf("the requests: %+v", set)
	}
}

// The programs that find out whether a script a model wrote is right run in the sandbox beside a copy of it: one that's
// right passes, and one that isn't doesn't. Neither leaves anything in its folder.
func TestAResultIsTriedOut(t *testing.T) {
	if (runtime.GOOS != "darwin" && runtime.GOOS != "linux") || findPython() == "" || !canSandbox() {
		t.Skip("runs Python in the sandbox")
	}
	stock, err := os.ReadFile(filepath.Join("..", "orchestrator", "files", "stock.py"))
	if err != nil {
		t.Fatal(err)
	}
	const words = "import collections, re, sys\nfor w, n in collections.Counter(re.findall('[a-z]+', open(sys.argv[1]).read()%s)).most_common(10):\n    print(w, n)\n"
	const tests = "import unittest\nfrom stock import Stock\n\n\nclass T(unittest.TestCase):\n    def setUp(self):\n        self.s = Stock()\n        self.s.add('nut', 3, 2)\n\n    def test_value(self):\n        self.s.add('nut', 1, 2)\n        self.assertEqual(self.s.value(), 8)\n%s"
	const more = "\n    def test_take(self):\n        self.assertEqual(self.s.take('nut', 2), 4)\n        with self.assertRaises(ValueError):\n            self.s.take('nut', 9)\n\n    def test_below(self):\n        with self.assertRaises(ValueError):\n            self.s.add('nut', -1, 2)\n"
	for _, x := range []struct {
		script string
		files  map[string]string
		state  string
	}{
		{"words.py", map[string]string{"words.py": strings.Replace(words, "%s", ".lower()", 1)}, checkRight},
		{"words.py", map[string]string{"words.py": strings.Replace(words, "%s", "", 1)}, checkWrong},
		{"stock_tests.py", map[string]string{"stock.py": string(stock), "test_stock.py": strings.Replace(tests, "%s", more, 1)}, checkRight},
		{"stock_tests.py", map[string]string{"stock.py": string(stock), "test_stock.py": strings.Replace(tests, "%s", "", 1)}, checkWrong},
		{"roman.py", map[string]string{"roman.py": "def to_roman(n): return 'I' * n\ndef from_roman(s): return len(s)\n"}, checkWrong},
	} {
		folder := orchFolder(t, x.files)
		var got struct{ Found []orchVerdict }
		orchTells(t, map[string]any{"do": "check", "folder": folder, "script": filepath.Join("..", "orchestrator", "checks", x.script)}, &got)
		if len(got.Found) != 1 || got.Found[0].State != x.state {
			t.Errorf("%s: %+v, not %s", x.script, got.Found, x.state)
		}
		if left, _ := os.ReadDir(folder); len(left) != len(x.files) {
			t.Errorf("%s left something behind: %v", x.script, left)
		}
	}
}

// What a run teaches: its plan as plans are written, the same after what was wrong with the one before, and the prompt it
// built from. The computers in it are others, everywhere, and one that didn't work teaches nothing.
func TestWhatARunTeaches(t *testing.T) {
	home, _ := os.UserHomeDir()
	bad := `{"title": "Harbor", "pieces": [{"id": "facts", "by": "job", "computer": "Cellar", "prompt": "x", "checks": {"kind": "length", "min": 1}}]}`
	r, b, _ := orchRunBench(t, "<think>who has time?</think>"+bad, "Here:\n"+`{"title": "Harbor", "pieces": [{"id": "facts", "by": "job", "computer": "ATTIC", "prompt": "Write three facts about harbors. Attic windows are not harbors.", "makes": "facts.md", "checks": {"kind": "length", "min": 2}}],
	 "build": {"makes": "harbor.html", "checks": {"kind": "has", "words": "pier"}}}`, "Build harbor.html from `facts.md`.")
	b.say = func(submitReq, int) genEvent {
		return genEvent{Type: "done", Content: "```markdown\nPiers are long.\n```\nKept in " + home + "/notes, not in Atticus.", Tokens: 9}
	}
	r.cat.NotNow = []string{"Cellar2 and Porthole (off)"}
	if _, err := r.before(t.Context()); err != nil {
		t.Fatal(err, r.rec.Tries)
	}
	if _, err := r.rec.examples(0); err == nil {
		t.Error("one that isn't over teaches something")
	}
	if err := os.WriteFile(filepath.Join(r.ts.folder, "harbor.html"), []byte("<p>pier"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.checkBuild(t.Context(), "", "done")
	r.rec.Built.Ended, r.rec.ID = "done", "20261226-120000-0a1b" // whose id gives each variant's computers another name than the first's
	r.rec.keep(r.app.dataDir)
	file := filepath.Join(orchRunsOf(r.app.dataDir, r.rec.Chat), r.rec.ID+".json")
	var got struct {
		Examples []orchLesson
		Why      string
		Words    int
	}
	orchTells(t, map[string]any{"do": "example", "file": file}, &got)
	if len(got.Examples) != 3 || got.Words != orchPromptVersion {
		t.Fatalf("%d examples: %s", len(got.Examples), got.Why)
	}
	var kinds []string
	var all strings.Builder
	for _, x := range got.Examples {
		kinds = append(kinds, x.Kind)
		if last := x.Messages[len(x.Messages)-1]; last.Role != "assistant" || strings.Contains(last.Content, "think") || x.Tokens < 1000 {
			t.Errorf("%s: %d tokens, ending in %+v", x.Kind, x.Tokens, last)
		}
		for i, m := range x.Messages {
			if want := map[bool]string{true: "user", false: "assistant"}[i%2 == 1]; i > 0 && m.Role != want {
				t.Errorf("%s: message %d is %s", x.Kind, i, m.Role)
			}
			all.WriteString(m.Content + "\n")
		}
	}
	if !slices.Equal(kinds, []string{"plan", "again", "build"}) {
		t.Errorf("kinds: %v", kinds)
	}
	for _, was := range []string{"Studio", "Laptop", "Desk ", "Porthole", "Cellar2", home, "ATTIC", "on Attic"} {
		if strings.Contains(all.String(), was) {
			t.Errorf("%q is in it still", was)
		}
	}
	plan := got.Examples[0].Messages[2].Content
	p, err := readOrchPlan(plan)
	if err != nil || p.text() != plan || got.Examples[1].Messages[4].Content != plan || got.Examples[2].Messages[2].Content != plan {
		t.Fatalf("the plan: %v\n%s", err, plan)
	}
	on := p.Pieces[0].Computer
	if !slices.Contains(orchOtherNames, on) || !strings.Contains(got.Examples[0].Messages[1].Content, "- "+on+": ") || !strings.Contains(p.Pieces[0].Prompt, on+" windows are not harbors") || !strings.Contains(all.String(), "not in Atticus") {
		t.Errorf("it goes to %q:\n%s", on, plan)
	}
	if got.Examples[2].Messages[4].Content != "Build harbor.html from `facts.md`." || !strings.Contains(got.Examples[2].Messages[3].Content, "facts (m-attic on "+on) {
		t.Errorf("the build: %+v", got.Examples[2].Messages[3:])
	}
	var again struct{ Examples []orchLesson }
	if orchTells(t, map[string]any{"do": "example", "file": file}, &again); again.Examples[0].Messages[2] != got.Examples[0].Messages[2] {
		t.Error("the same run gives other names the second time")
	}
	// told in another way, some of what it had no use for isn't there, and what it's about is the same
	fewer, lending := 0, len(r.cat.Lending)
	for v := 1; v <= 8; v++ {
		x, err := r.rec.examples(v)
		if err != nil || len(x) != 3 {
			t.Fatalf("variant %d: %v, %d examples", v, err, len(x))
		}
		p2, err := readOrchPlan(x[0].Messages[2].Content)
		if err != nil || p2.Pieces[0].Prompt == p.Pieces[0].Prompt || len(p2.Pieces) != 1 || !strings.Contains(x[0].Messages[1].Content, "- "+p2.Pieces[0].Computer+": ") {
			t.Errorf("variant %d: %v %+v", v, err, p2)
		}
		if n := strings.Count(x[0].Messages[1].Content, "\n- "); n < strings.Count(got.Examples[0].Messages[1].Content, "\n- ") || !strings.Contains(x[0].Messages[1].Content, "Not now: ") {
			fewer++
		}
	}
	if fewer == 0 || len(r.rec.Catalogue.Lending) != lending || len(r.rec.Catalogue.NotNow) != 1 {
		t.Errorf("%d variants have less in them, and the run itself has %d computers", fewer, len(r.rec.Catalogue.Lending))
	}
	var told orchRunTold
	if orchTells(t, map[string]any{"do": "run", "file": file, "expect": map[string]any{"uses": []string{"gives:picture"}}}, &told); !told.Worked || told.Plans != 2 || told.Pieces != 1 || told.Done != 1 || told.Rounds != 1 || len(told.Judged) != 1 || told.Model != "Fake Flash" || told.Tokens == 0 {
		t.Errorf("how it went: %+v", told)
	}
	for s, want := range map[string]string{"PC4's card, on PC4, not PC42 or aPC4 or _PC4": "Den's card, on Den, not PC42 or aPC4 or _PC4", "PC4": "Den", "": ""} {
		if got := replaceWord(s, "PC4", "Den"); got != want {
			t.Errorf("%q", got)
		}
	}
}
