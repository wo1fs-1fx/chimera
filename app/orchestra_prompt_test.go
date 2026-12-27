package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// orchWordsKept are the words of each version, by their sums. A new version adds a line, and no line changes: runs that
// were kept, examples and trained models name the version they had.
var orchWordsKept = map[int]string{
	1: "b1f798914b7a3b9aca6f23cbec608ae8b67b63d0c83cac48fa2d338051451b9a",
	2: "873a5a01f936f43f4af47a68b5350bced2dc23423887394ff70acac931c70522", // what a picture comes from (Dec 27 2026)
	3: "a3763f2d026785084a1073ce6eafd29eb942455194f1b8eb8c52408241a06102", // a program is tried, not read
}

// orchSmall is a catalogue with one of everything, written out here, so that a new tool or Head changes no word of it.
func orchSmall() *orchCatalogue {
	eye := ModelInfo{Name: "scout:9b", ParamsB: 9, TokS: 48, ReadS: 2400, CtxMax: 65536, Caps: []string{"completion", "vision"}}
	return &orchCatalogue{Here: "Workshop", Lending: []DeviceView{canSee(pc("laptop", "Laptop", eye))}, NotNow: []string{"Attic (asleep)"}, JobTools: []string{"web_search", "look_at", "run_script"},
		Heads: []orchHead{{PluginInfo: PluginInfo{ID: "songs", Name: "Songs", Summary: "Writes a song. It sings.", Have: true, Accepts: []string{"audio/mpeg"}, OptionalInput: true, Produces: []string{"audio/mpeg"},
			Options: json.RawMessage(`{"properties": {"seconds": {"type": "integer", "minimum": 10, "maximum": 240}, "mood": {"type": "string", "enum": ["calm", "wild"]}, "loop": {"type": "boolean"}}}`)}, On: []string{"Workshop", "Laptop"}, Waits: []string{"Laptop"}}},
		Tools: []ToolCard{{ID: "read_file", Def: `{"type":"function","function":{"name":"read_file","description":"Read a file's words. A page at a time.","parameters":{"type":"object","properties":{"path":{"type":"string"},"start_line":{"type":"integer"}},"required":["path"]}}}`},
			{ID: "make_assets", Def: `{"type":"function","function":{"name":"make_assets","description":"Make pictures and models.","parameters":{"type":"object","properties":{"assets":{"type":"array","items":{"type":"object","properties":{"kind":{"type":"string"},"name":{"type":"string"},"size":{"type":"number"}}}}},"required":["assets"]}}}`}},
		Assets: []string{"picture", "object"},
		Apps: []orchApp{{ToolCard: ToolCard{ID: "looper"}, Name: "Looper", What: "makes loops", Params: []appParam{{Name: "song", Type: "file"}, {Name: "bars", Type: "number"}},
			Actions: []appAction{{Name: "cut", What: "Cuts a loop out of a song", Effect: appMakes, Needs: []string{"song"}, May: []string{"bars"}}, {Name: "open", What: "Opens it", Effect: appChanges, OneOf: []string{"song"}}}}},
		Outside: []orchOutside{{From: "modeler", Name: "run_code", Computer: "Workshop", What: "Runs code.", Schema: json.RawMessage(`{"type": "object", "properties": {"code": {"type": "string"}}, "required": ["code"]}`)}}}
}

// What the model that leads is sent stays as it is for a version, word for word: a model trained on it is asked in the
// same words later.
func TestTheOrchestratorsWordsAreKept(t *testing.T) {
	r := orchRequest{Text: " Make a page about boats, boats.html. ", Files: []orchFile{{Path: "mine.md", What: "text, Markdown, 2 KB"}, {Path: "sail.jpg"}}, Made: []orchFile{{Path: "old.html", What: "page"}}, Before: "The person: Hi.\n\nYou: Hello."}
	talk := orchAskPlan(orchSmall(), r)
	talk = orchAskAgain(talk, "{}", orchWrong{"it has no pieces"}.words())
	talk = orchAskBuild(talk[:2], orchExample, "- photo: made `a.jpg` (picture)")
	var all strings.Builder
	for _, m := range append(orchAskAgain(orchAskPlan(orchSmall(), r), "{}", orchWrong{"it has no pieces"}.words()), talk...) {
		all.WriteString(m.Role + "\n" + m.Content + "\n\n")
	}
	if os.Getenv("SHOW_ORCH_WORDS") != "" {
		t.Log(all.String())
	}
	if got, want := bytesSum([]byte(all.String())), orchWordsKept[orchPromptVersion]; got != want {
		t.Errorf("version %d of what an orchestrator is told reads otherwise now (%s, not %s). If that's meant, it's a new version: raise orchPromptVersion and add its line to orchWordsKept. A model trained on the old one then says so in its replies.", orchPromptVersion, got, firstOf(want, "none"))
	}
	if len(orchWordsKept) != orchPromptVersion {
		t.Errorf("%d versions are kept, and this is number %d", len(orchWordsKept), orchPromptVersion)
	}
	// What there is comes first and the request last, so the beginning is the same from one request to the next.
	at := -1
	for _, part := range []string{"# What there is now\n", "## Computers", "## What a job's model can use", "## Heads", "## Tools on Workshop", "## The person's apps", "# The chat before\nThe person: Hi.", "# The person's files\n- mine.md: text, Markdown, 2 KB\n- sail.jpg", "# Files your earlier replies made, which may be changed or made anew\n- old.html: page", "\n\n# The request\nMake a page about boats, boats.html."} {
		i := strings.Index(talk[1].Content, part)
		if i <= at {
			t.Errorf("%q is at %d, after %d", part, i, at)
		}
		at = i
	}
	if n := estimateTokens(orchRules()); n > 3000 {
		t.Errorf("the rules are %d tokens", n)
	}
}

// The example in the rules is a plan that works, and it has nothing of the test requests: a model that's measured with
// them mustn't have seen them.
func TestTheOrchestratorsExample(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "orchestrator", "catalogue.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c orchCatalogue
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	p, err := readOrchPlan(orchExample)
	if err != nil {
		t.Fatal(err)
	}
	if wrong := c.check(&p, nil); len(wrong) > 0 {
		t.Error(wrong.words())
	}
	if got := p.text(); got != orchExample {
		t.Errorf("a plan is written otherwise than the example:\n%s", got)
	}
	alone, err := readOrchPlan(`{"title": "...", "alone": true, "why": "..."}`)
	if err != nil || len(c.check(&alone, nil)) > 0 {
		t.Errorf("the other form: %v", err)
	}
	for _, k := range orchCheckKinds { // the example of each kind of check is one that can be read
		var x orchCheck
		if k.like != "" && (json.Unmarshal([]byte(k.like), &x) != nil || x.Kind != k.kind) {
			t.Errorf("%s: %s", k.kind, k.like)
		}
	}
	runs := func(s string) (out []string) {
		w := regexp.MustCompile(`[\pL\pN]+`).FindAllString(strings.ToLower(s), -1)
		for i := 0; i+5 <= len(w); i++ {
			out = append(out, strings.Join(w[i:i+5], " "))
		}
		return out
	}
	ours := slices.Concat(runs(orchExampleAsk), runs(orchExample))
	for _, name := range []string{"requests.json", "held-out.json"} {
		for _, q := range orchSetFile(t, name).Requests {
			for _, five := range runs(q.Request) {
				if slices.Contains(ours, five) {
					t.Errorf("%s: %s and the example share %d words in a row", name, q.ID, 5)
					break
				}
			}
		}
	}
}
